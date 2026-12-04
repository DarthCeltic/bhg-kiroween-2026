//go:build windows && cgo && bhg_sqlcipher

// Package sqlcipher is the Windows SQLCipher 4.20.0 database/sql adapter
// candidate. It is compiled only by the explicitly tagged qualification build.
package sqlcipher

/*
#cgo CFLAGS: -DSQLITE_HAS_CODEC
#include <sqlite3.h>
#include <stdlib.h>
#include <string.h>

static int bhg_driver_open(const char *path, sqlite3 **db, int create, int read_only) {
	int flags = SQLITE_OPEN_FULLMUTEX;
	if (read_only) {
		flags |= SQLITE_OPEN_READONLY;
	} else {
		flags |= SQLITE_OPEN_READWRITE;
		if (create) {
			flags |= SQLITE_OPEN_CREATE;
		}
	}
	return sqlite3_open_v2(path, db, flags, NULL);
}

static void bhg_driver_wipe_free(void *memory, size_t length) {
	volatile unsigned char *cursor = (volatile unsigned char *)memory;
	while (length > 0) {
		*cursor++ = 0;
		length--;
	}
	free(memory);
}

static void *bhg_driver_copy_buffer(const void *source, size_t length) {
	void *copy = malloc(length == 0 ? 1 : length);
	if (copy != NULL && length > 0) {
		memcpy(copy, source, length);
	}
	return copy;
}

static int bhg_driver_bind_text(sqlite3_stmt *statement, int index, const char *value, int length) {
	return sqlite3_bind_text(statement, index, value, length, SQLITE_TRANSIENT);
}

static int bhg_driver_bind_blob(sqlite3_stmt *statement, int index, const void *value, int length) {
	return sqlite3_bind_blob(statement, index, value, length, SQLITE_TRANSIENT);
}

static int bhg_driver_bind_empty_blob(sqlite3_stmt *statement, int index) {
	return sqlite3_bind_zeroblob(statement, index, 0);
}
*/
import "C"

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"math"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"
)

const (
	// RequiredKeyBytes is the exact key length accepted by this isolated driver.
	RequiredKeyBytes = 32
	busyTimeoutMS    = 5000
	maxCInt          = int(^uint32(0) >> 1)
)

var (
	ErrConnectorClosed = errors.New("SQLCipher connector is closed")
	ErrDSNDisabled     = errors.New("SQLCipher DSN connections are disabled; use an explicit key-bearing Connector")
	ErrConnBusy        = errors.New("SQLCipher connection already has active rows")
)

// Connector opens each database/sql connection with the same explicit key.
// NewConnector copies key; callers must close the sql.DB and then call Close
// on the Connector to wipe its retained Go key copy on a best-effort basis.
// The key is never encoded into a DSN, file, environment variable, or command
// line. This adapter remains a qualification candidate and does not select the
// production storage engine or qualify the BHG vault.
type Connector struct {
	mu       sync.Mutex
	path     string
	key      []byte
	create   bool
	readOnly bool
	closed   bool
}

// NewConnector creates an explicit SQLCipher connector from a path and an
// owner-supplied 32-byte key. The connector owns a private copy; the caller
// remains responsible for wiping the original key slice.
func NewConnector(path string, key []byte) (*Connector, error) {
	return newConnector(path, key, true, false)
}

// OpenExistingConnector creates a DSN-disabled connector that refuses to
// create a missing database. Product reopen paths must use this constructor so
// a missing or renamed vault cannot be silently replaced with an empty one.
func OpenExistingConnector(path string, key []byte) (*Connector, error) {
	return newConnector(path, key, false, false)
}

// OpenReadOnlyConnector creates a connector that opens only an existing
// encrypted database with SQLite's read-only file access flag. It never
// creates or modifies the database.
func OpenReadOnlyConnector(path string, key []byte) (*Connector, error) {
	return newConnector(path, key, false, true)
}

func newConnector(path string, key []byte, create, readOnly bool) (*Connector, error) {
	if path == "" || strings.IndexByte(path, 0) >= 0 {
		return nil, errors.New("SQLCipher database path is invalid")
	}
	if len(key) != RequiredKeyBytes {
		return nil, fmt.Errorf("SQLCipher key must be %d bytes", RequiredKeyBytes)
	}
	return &Connector{path: path, key: append([]byte(nil), key...), create: create, readOnly: readOnly}, nil
}

// Close wipes the connector's retained key copy and prevents new connections.
// It must be called after the associated sql.DB is closed.
func (connector *Connector) Close() error {
	if connector == nil {
		return nil
	}
	connector.mu.Lock()
	defer connector.mu.Unlock()
	if connector.closed {
		return nil
	}
	wipeKey(connector.key)
	connector.key = nil
	connector.closed = true
	return nil
}

// Connect implements driver.Connector. Every call creates and keys a distinct
// SQLite handle and sets the busy timeout before returning it. This method
// does not read a database page; the consumer performs its schema/key check
// after it receives the keyed connection.
func (connector *Connector) Connect(ctx context.Context) (driver.Conn, error) {
	if connector == nil {
		return nil, ErrConnectorClosed
	}
	if ctx == nil {
		return nil, errors.New("SQLCipher connection context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	connector.mu.Lock()
	defer connector.mu.Unlock()
	if connector.closed || len(connector.key) != RequiredKeyBytes {
		return nil, ErrConnectorClosed
	}
	connection, err := openSQLCipherConnection(connector.path, connector.key, connector.create, connector.readOnly)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		_ = connection.Close()
		return nil, err
	}
	return connection, nil
}

// Driver returns a DSN-disabled driver object for database/sql.OpenDB.
func (connector *Connector) Driver() driver.Driver { return sqlCipherDriver{} }

// OpenDB returns a database/sql handle that borrows this connector. Closing
// the returned DB does not close or wipe the connector, so callers can use
// short-lived DB handles for verification while retaining the connector for
// later snapshot or reopen work. Call connector.Close after every borrowed DB
// has closed. Use sql.OpenDB(connector) when one DB exclusively owns it.
func (connector *Connector) OpenDB() *sql.DB {
	return sql.OpenDB(borrowedConnector{connector: connector})
}

type borrowedConnector struct {
	connector *Connector
}

func (connector borrowedConnector) Connect(ctx context.Context) (driver.Conn, error) {
	if connector.connector == nil {
		return nil, ErrConnectorClosed
	}
	return connector.connector.Connect(ctx)
}

func (connector borrowedConnector) Driver() driver.Driver {
	return sqlCipherDriver{}
}

type sqlCipherDriver struct{}

func (sqlCipherDriver) Open(string) (driver.Conn, error) { return nil, ErrDSNDisabled }

func (sqlCipherDriver) OpenConnector(string) (driver.Connector, error) {
	return nil, ErrDSNDisabled
}

type sqlCipherConnection struct {
	mu         sync.Mutex
	handle     *C.sqlite3
	closed     bool
	broken     bool
	inTx       bool
	queryOnly  bool
	activeRows *sqlCipherRows
}

func openSQLCipherConnection(path string, key []byte, create, readOnly bool) (*sqlCipherConnection, error) {
	cPath := C.CString(path)
	defer C.bhg_driver_wipe_free(unsafe.Pointer(cPath), C.size_t(len(path)+1))

	var handle *C.sqlite3
	createFlag := C.int(0)
	if create {
		createFlag = 1
	}
	readOnlyFlag := C.int(0)
	if readOnly {
		readOnlyFlag = 1
	}
	result := C.bhg_driver_open(cPath, &handle, createFlag, readOnlyFlag)
	if result != C.SQLITE_OK {
		if handle != nil {
			C.sqlite3_close_v2(handle)
		}
		return nil, sqliteError("open database", int(result), int(result))
	}

	cKey := C.CBytes(key)
	if cKey == nil {
		C.sqlite3_close_v2(handle)
		return nil, errors.New("allocate temporary SQLCipher key buffer failed")
	}
	result = C.sqlite3_key(handle, cKey, C.int(len(key)))
	C.bhg_driver_wipe_free(cKey, C.size_t(len(key)))
	runtime.KeepAlive(key)
	if result != C.SQLITE_OK {
		err := sqliteErrorForHandle("set database key", handle, int(result))
		C.sqlite3_close_v2(handle)
		return nil, err
	}

	// Install bounded lock waiting before any operation that could read a page.
	result = C.sqlite3_busy_timeout(handle, C.int(busyTimeoutMS))
	if result != C.SQLITE_OK {
		err := sqliteErrorForHandle("set busy timeout", handle, int(result))
		C.sqlite3_close_v2(handle)
		return nil, err
	}
	return &sqlCipherConnection{handle: handle}, nil
}

func (connection *sqlCipherConnection) Prepare(query string) (driver.Stmt, error) {
	return connection.PrepareContext(context.Background(), query)
}

func (connection *sqlCipherConnection) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if err := connection.ensureUsableLocked(); err != nil {
		return nil, err
	}
	statement, err := connection.prepareLocked(query)
	if err != nil {
		return nil, err
	}
	parameters := int(C.sqlite3_bind_parameter_count(statement))
	result := C.sqlite3_finalize(statement)
	if result != C.SQLITE_OK {
		return nil, sqliteErrorForHandle("finalize prepared statement", connection.handle, int(result))
	}
	return &sqlCipherStatement{connection: connection, query: query, numInput: parameters}, nil
}

func (connection *sqlCipherConnection) Close() error {
	if connection == nil {
		return nil
	}
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if connection.closed || connection.handle == nil {
		return nil
	}
	var rowsErr error
	if connection.activeRows != nil {
		rowsErr = connection.activeRows.closeLocked()
	}
	if connection.inTx {
		_ = connection.execLocked("ROLLBACK")
		if connection.queryOnly {
			_ = connection.execLocked("PRAGMA query_only=OFF")
		}
		connection.inTx = false
		connection.queryOnly = false
	}
	result := C.sqlite3_close_v2(connection.handle)
	if result != C.SQLITE_OK {
		return errors.Join(rowsErr, sqliteErrorForHandle("close database", connection.handle, int(result)))
	}
	connection.handle = nil
	connection.closed = true
	return rowsErr
}

func (connection *sqlCipherConnection) Begin() (driver.Tx, error) {
	return connection.BeginTx(context.Background(), driver.TxOptions{})
}

func (connection *sqlCipherConnection) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if options.Isolation != driver.IsolationLevel(sql.LevelDefault) {
		return nil, fmt.Errorf("SQLCipher transaction isolation level %d is unsupported", options.Isolation)
	}
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if err := connection.ensureUsableLocked(); err != nil {
		return nil, err
	}
	if connection.inTx {
		return nil, errors.New("SQLCipher connection already has a transaction")
	}
	if options.ReadOnly {
		if err := connection.execLocked("PRAGMA query_only=ON"); err != nil {
			return nil, fmt.Errorf("enable read-only transaction guard: %w", err)
		}
		connection.queryOnly = true
	}
	statement := "BEGIN IMMEDIATE"
	if options.ReadOnly {
		statement = "BEGIN"
	}
	if err := connection.execLocked(statement); err != nil {
		if connection.queryOnly {
			resetErr := connection.execLocked("PRAGMA query_only=OFF")
			connection.queryOnly = false
			if resetErr != nil {
				connection.broken = true
				return nil, errors.Join(err, fmt.Errorf("disable read-only transaction guard after begin failure: %w", resetErr))
			}
		}
		return nil, err
	}
	connection.inTx = true
	return &sqlCipherTransaction{connection: connection, readOnly: options.ReadOnly}, nil
}

func (connection *sqlCipherConnection) Ping(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	rows, err := connection.QueryContext(ctx, "SELECT 1", nil)
	if err != nil {
		return err
	}
	destination := make([]driver.Value, len(rows.Columns()))
	nextErr := rows.Next(destination)
	closeErr := rows.Close()
	if errors.Is(nextErr, io.EOF) {
		nextErr = errors.New("SQLCipher ping returned no row")
	}
	return errors.Join(nextErr, closeErr)
}

func (connection *sqlCipherConnection) ResetSession(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if connection.inTx || connection.activeRows != nil {
		return errors.New("SQLCipher connection has unfinished work")
	}
	return connection.ensureUsableLocked()
}

func (connection *sqlCipherConnection) IsValid() bool {
	connection.mu.Lock()
	defer connection.mu.Unlock()
	return !connection.closed && !connection.broken && connection.handle != nil
}

func (connection *sqlCipherConnection) ExecContext(ctx context.Context, query string, arguments []driver.NamedValue) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if err := connection.ensureUsableLocked(); err != nil {
		return nil, err
	}
	statement, err := connection.prepareLocked(query)
	if err != nil {
		return nil, err
	}
	defer C.sqlite3_finalize(statement)
	if err := bindArguments(connection, statement, arguments); err != nil {
		return nil, err
	}
	return executeStatementLocked(ctx, connection, statement)
}

func (connection *sqlCipherConnection) QueryContext(ctx context.Context, query string, arguments []driver.NamedValue) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if err := connection.ensureUsableLocked(); err != nil {
		return nil, err
	}
	if connection.activeRows != nil {
		return nil, ErrConnBusy
	}
	statement, err := connection.prepareLocked(query)
	if err != nil {
		return nil, err
	}
	if err := bindArguments(connection, statement, arguments); err != nil {
		C.sqlite3_finalize(statement)
		return nil, err
	}
	columns, err := statementColumns(statement)
	if err != nil {
		C.sqlite3_finalize(statement)
		return nil, err
	}
	rows := &sqlCipherRows{connection: connection, statement: statement, columns: columns, context: ctx}
	connection.activeRows = rows
	return rows, nil
}

func (connection *sqlCipherConnection) CheckNamedValue(argument *driver.NamedValue) error {
	if argument.Name != "" {
		return fmt.Errorf("named SQLCipher parameters are unsupported")
	}
	value, err := driver.DefaultParameterConverter.ConvertValue(argument.Value)
	if err != nil {
		return err
	}
	argument.Value = value
	return nil
}

func (connection *sqlCipherConnection) ensureUsableLocked() error {
	if connection.closed || connection.broken || connection.handle == nil {
		return driver.ErrBadConn
	}
	if connection.activeRows != nil {
		return ErrConnBusy
	}
	return nil
}

func (connection *sqlCipherConnection) prepareLocked(query string) (*C.sqlite3_stmt, error) {
	if query == "" || len(query) > maxCInt || strings.IndexByte(query, 0) >= 0 {
		return nil, errors.New("SQLCipher statement is empty or contains NUL")
	}
	cQuery := C.CString(query)
	defer C.bhg_driver_wipe_free(unsafe.Pointer(cQuery), C.size_t(len(query)+1))
	var statement *C.sqlite3_stmt
	var tail *C.char
	result := C.sqlite3_prepare_v2(connection.handle, cQuery, C.int(len(query)), &statement, &tail)
	if result != C.SQLITE_OK {
		return nil, sqliteErrorForHandle("prepare statement", connection.handle, int(result))
	}
	if statement == nil {
		return nil, errors.New("SQLCipher statement contains no executable statement")
	}
	if tail != nil && strings.TrimSpace(C.GoString(tail)) != "" {
		C.sqlite3_finalize(statement)
		return nil, errors.New("multiple SQLCipher statements are disabled")
	}
	return statement, nil
}

func bindArguments(connection *sqlCipherConnection, statement *C.sqlite3_stmt, arguments []driver.NamedValue) error {
	parameterCount := int(C.sqlite3_bind_parameter_count(statement))
	if len(arguments) != parameterCount {
		return fmt.Errorf("SQLCipher statement expects %d parameters; got %d", parameterCount, len(arguments))
	}
	for index, argument := range arguments {
		if argument.Name != "" {
			return errors.New("named SQLCipher parameters are unsupported")
		}
		value, err := driver.DefaultParameterConverter.ConvertValue(argument.Value)
		if err != nil {
			return fmt.Errorf("convert SQLCipher parameter %d: %w", index+1, err)
		}
		if err := bindValue(connection, statement, index+1, value); err != nil {
			return fmt.Errorf("bind SQLCipher parameter %d: %w", index+1, err)
		}
	}
	return nil
}

func bindValue(connection *sqlCipherConnection, statement *C.sqlite3_stmt, index int, value driver.Value) error {
	var result C.int
	switch typed := value.(type) {
	case nil:
		result = C.sqlite3_bind_null(statement, C.int(index))
	case int64:
		result = C.sqlite3_bind_int64(statement, C.int(index), C.sqlite3_int64(typed))
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return errors.New("non-finite SQLCipher float parameter is unsupported")
		}
		result = C.sqlite3_bind_double(statement, C.int(index), C.double(typed))
	case bool:
		if typed {
			result = C.sqlite3_bind_int64(statement, C.int(index), 1)
		} else {
			result = C.sqlite3_bind_int64(statement, C.int(index), 0)
		}
	case string:
		if len(typed) > maxCInt {
			return errors.New("SQLCipher text parameter exceeds SQLite's limit")
		}
		buffer := copyStringToCBuffer(typed)
		if buffer == nil {
			return errors.New("allocate SQLCipher text parameter failed")
		}
		result = C.bhg_driver_bind_text(statement, C.int(index), (*C.char)(buffer), C.int(len(typed)))
		C.bhg_driver_wipe_free(buffer, C.size_t(max(len(typed), 1)))
	case []byte:
		if typed == nil {
			result = C.sqlite3_bind_null(statement, C.int(index))
		} else if len(typed) == 0 {
			result = C.bhg_driver_bind_empty_blob(statement, C.int(index))
		} else {
			if len(typed) > maxCInt {
				return errors.New("SQLCipher blob parameter exceeds SQLite's limit")
			}
			buffer := copyToCBuffer(typed)
			if buffer == nil {
				return errors.New("allocate SQLCipher blob parameter failed")
			}
			result = C.bhg_driver_bind_blob(statement, C.int(index), buffer, C.int(len(typed)))
			C.bhg_driver_wipe_free(buffer, C.size_t(len(typed)))
		}
	case time.Time:
		text := typed.UTC().Format(time.RFC3339Nano)
		data := []byte(text)
		buffer := copyToCBuffer(data)
		if buffer == nil {
			return errors.New("allocate SQLCipher time parameter failed")
		}
		result = C.bhg_driver_bind_text(statement, C.int(index), (*C.char)(buffer), C.int(len(data)))
		C.bhg_driver_wipe_free(buffer, C.size_t(len(data)))
	default:
		return fmt.Errorf("unsupported SQLCipher parameter type %T", value)
	}
	if result != C.SQLITE_OK {
		return sqliteErrorForHandle("bind parameter", connection.handle, int(result))
	}
	return nil
}

func executeStatementLocked(ctx context.Context, connection *sqlCipherConnection, statement *C.sqlite3_stmt) (driver.Result, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result := C.sqlite3_step(statement)
		if result == C.SQLITE_ROW {
			continue
		}
		if result != C.SQLITE_DONE {
			return nil, sqliteErrorForHandle("execute statement", connection.handle, int(result))
		}
		return sqlCipherResult{
			lastInsertID: int64(C.sqlite3_last_insert_rowid(connection.handle)),
			rowsAffected: int64(C.sqlite3_changes64(connection.handle)),
		}, nil
	}
}

func copyToCBuffer(value []byte) unsafe.Pointer {
	var source unsafe.Pointer
	if len(value) > 0 {
		source = unsafe.Pointer(&value[0])
	}
	buffer := C.bhg_driver_copy_buffer(source, C.size_t(len(value)))
	runtime.KeepAlive(value)
	return buffer
}

func copyStringToCBuffer(value string) unsafe.Pointer {
	var source unsafe.Pointer
	if len(value) > 0 {
		source = unsafe.Pointer(unsafe.StringData(value))
	}
	buffer := C.bhg_driver_copy_buffer(source, C.size_t(len(value)))
	runtime.KeepAlive(value)
	return buffer
}

func statementColumns(statement *C.sqlite3_stmt) ([]string, error) {
	count := int(C.sqlite3_column_count(statement))
	columns := make([]string, count)
	for index := 0; index < count; index++ {
		name := C.sqlite3_column_name(statement, C.int(index))
		if name == nil {
			return nil, errors.New("SQLCipher returned an unnamed result column")
		}
		columns[index] = C.GoString(name)
	}
	return columns, nil
}

type sqlCipherRows struct {
	connection *sqlCipherConnection
	statement  *C.sqlite3_stmt
	columns    []string
	context    context.Context
	closed     bool
}

func (rows *sqlCipherRows) Columns() []string { return append([]string(nil), rows.columns...) }

func (rows *sqlCipherRows) Close() error {
	if rows == nil {
		return nil
	}
	connection := rows.connection
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if rows.closed {
		return nil
	}
	return rows.closeLocked()
}

func (rows *sqlCipherRows) Next(destination []driver.Value) error {
	if rows == nil {
		return io.EOF
	}
	connection := rows.connection
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if rows.closed {
		return io.EOF
	}
	if err := rows.context.Err(); err != nil {
		_ = rows.closeLocked()
		return err
	}
	if rows.statement == nil || connection.closed {
		return io.EOF
	}
	result := C.sqlite3_step(rows.statement)
	switch result {
	case C.SQLITE_ROW:
		if len(destination) < len(rows.columns) {
			_ = rows.closeLocked()
			return errors.New("SQLCipher destination row is too small")
		}
		for index := range rows.columns {
			value, err := columnValue(rows.statement, index)
			if err != nil {
				_ = rows.closeLocked()
				return err
			}
			destination[index] = value
		}
		return nil
	case C.SQLITE_DONE:
		if err := rows.closeLocked(); err != nil {
			return err
		}
		return io.EOF
	default:
		err := sqliteErrorForHandle("read query row", connection.handle, int(result))
		_ = rows.closeLocked()
		return err
	}
}

func (rows *sqlCipherRows) closeLocked() error {
	if rows.closed {
		return nil
	}
	rows.closed = true
	var err error
	if rows.statement != nil {
		result := C.sqlite3_finalize(rows.statement)
		rows.statement = nil
		if result != C.SQLITE_OK && rows.connection.handle != nil {
			err = sqliteErrorForHandle("finalize query", rows.connection.handle, int(result))
		}
	}
	if rows.connection.activeRows == rows {
		rows.connection.activeRows = nil
	}
	return err
}

func columnValue(statement *C.sqlite3_stmt, index int) (driver.Value, error) {
	column := C.int(index)
	switch C.sqlite3_column_type(statement, column) {
	case C.SQLITE_INTEGER:
		return int64(C.sqlite3_column_int64(statement, column)), nil
	case C.SQLITE_FLOAT:
		return float64(C.sqlite3_column_double(statement, column)), nil
	case C.SQLITE_TEXT:
		length := int(C.sqlite3_column_bytes(statement, column))
		pointer := C.sqlite3_column_text(statement, column)
		if pointer == nil {
			return "", nil
		}
		return string(C.GoBytes(unsafe.Pointer(pointer), C.int(length))), nil
	case C.SQLITE_BLOB:
		length := int(C.sqlite3_column_bytes(statement, column))
		if length == 0 {
			return []byte{}, nil
		}
		pointer := C.sqlite3_column_blob(statement, column)
		if pointer == nil {
			return nil, errors.New("SQLCipher returned a missing blob buffer")
		}
		return C.GoBytes(pointer, C.int(length)), nil
	case C.SQLITE_NULL:
		return nil, nil
	default:
		return nil, errors.New("SQLCipher returned an unsupported result type")
	}
}

type sqlCipherStatement struct {
	connection *sqlCipherConnection
	query      string
	numInput   int
	closed     bool
}

func (statement *sqlCipherStatement) Close() error {
	if statement == nil {
		return nil
	}
	statement.connection.mu.Lock()
	defer statement.connection.mu.Unlock()
	statement.closed = true
	statement.query = ""
	return nil
}

func (statement *sqlCipherStatement) NumInput() int { return statement.numInput }

func (statement *sqlCipherStatement) Exec(arguments []driver.Value) (driver.Result, error) {
	return statement.ExecContext(context.Background(), namedValues(arguments))
}

func (statement *sqlCipherStatement) Query(arguments []driver.Value) (driver.Rows, error) {
	return statement.QueryContext(context.Background(), namedValues(arguments))
}

func (statement *sqlCipherStatement) ExecContext(ctx context.Context, arguments []driver.NamedValue) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	connection := statement.connection
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if statement.closed {
		return nil, errors.New("SQLCipher statement is closed")
	}
	if err := connection.ensureUsableLocked(); err != nil {
		return nil, err
	}
	native, err := connection.prepareLocked(statement.query)
	if err != nil {
		return nil, err
	}
	defer C.sqlite3_finalize(native)
	if err := bindArguments(connection, native, arguments); err != nil {
		return nil, err
	}
	return executeStatementLocked(ctx, connection, native)
}

func (statement *sqlCipherStatement) QueryContext(ctx context.Context, arguments []driver.NamedValue) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	connection := statement.connection
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if statement.closed {
		return nil, errors.New("SQLCipher statement is closed")
	}
	if err := connection.ensureUsableLocked(); err != nil {
		return nil, err
	}
	native, err := connection.prepareLocked(statement.query)
	if err != nil {
		return nil, err
	}
	if err := bindArguments(connection, native, arguments); err != nil {
		C.sqlite3_finalize(native)
		return nil, err
	}
	columns, err := statementColumns(native)
	if err != nil {
		C.sqlite3_finalize(native)
		return nil, err
	}
	rows := &sqlCipherRows{connection: connection, statement: native, columns: columns, context: ctx}
	connection.activeRows = rows
	return rows, nil
}

func namedValues(arguments []driver.Value) []driver.NamedValue {
	values := make([]driver.NamedValue, len(arguments))
	for index, argument := range arguments {
		values[index] = driver.NamedValue{Ordinal: index + 1, Value: argument}
	}
	return values
}

type sqlCipherTransaction struct {
	connection *sqlCipherConnection
	readOnly   bool
	done       bool
}

func (transaction *sqlCipherTransaction) Commit() error {
	return transaction.finish("COMMIT")
}

func (transaction *sqlCipherTransaction) Rollback() error {
	return transaction.finish("ROLLBACK")
}

func (transaction *sqlCipherTransaction) finish(statement string) error {
	if transaction == nil || transaction.done {
		return errors.New("SQLCipher transaction is already complete")
	}
	connection := transaction.connection
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if connection.closed || connection.broken || connection.handle == nil || !connection.inTx {
		transaction.done = true
		return driver.ErrBadConn
	}
	if connection.activeRows != nil {
		return ErrConnBusy
	}
	finishErr := connection.execLocked(statement)
	transactionEnded := finishErr == nil
	if finishErr != nil && statement == "COMMIT" {
		rollbackErr := connection.execLocked("ROLLBACK")
		finishErr = errors.Join(finishErr, wrapDriverError("rollback after failed commit", rollbackErr))
		transactionEnded = rollbackErr == nil || C.sqlite3_get_autocommit(connection.handle) != 0
	}
	if !transactionEnded {
		connection.broken = true
		transaction.done = true
		return finishErr
	}
	connection.inTx = false
	var resetErr error
	if transaction.readOnly || connection.queryOnly {
		resetErr = connection.execLocked("PRAGMA query_only=OFF")
		connection.queryOnly = false
	}
	transaction.done = true
	if resetErr != nil {
		connection.broken = true
	}
	return errors.Join(finishErr, resetErr)
}

func wrapDriverError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", operation, err)
}

func (connection *sqlCipherConnection) execLocked(statement string) error {
	native, err := connection.prepareLocked(statement)
	if err != nil {
		return err
	}
	defer C.sqlite3_finalize(native)
	for {
		result := C.sqlite3_step(native)
		if result == C.SQLITE_ROW {
			continue
		}
		if result != C.SQLITE_DONE {
			return sqliteErrorForHandle("execute connection control", connection.handle, int(result))
		}
		return nil
	}
}

type sqlCipherResult struct {
	lastInsertID int64
	rowsAffected int64
}

func (result sqlCipherResult) LastInsertId() (int64, error) { return result.lastInsertID, nil }
func (result sqlCipherResult) RowsAffected() (int64, error) { return result.rowsAffected, nil }

type sqlCipherError struct {
	operation string
	code      int
	extended  int
}

func (err *sqlCipherError) Error() string {
	return fmt.Sprintf("SQLCipher %s failed (code %d, extended code %d)", err.operation, err.code, err.extended)
}

// Code exposes SQLite's primary result code for fail-closed classification.
func (err *sqlCipherError) Code() int { return err.code }

// ExtendedCode exposes SQLite's extended result code for diagnostics.
func (err *sqlCipherError) ExtendedCode() int { return err.extended }

func sqliteError(operation string, code, extended int) error {
	return &sqlCipherError{operation: operation, code: code & 0xff, extended: extended}
}

func sqliteErrorForHandle(operation string, handle *C.sqlite3, result int) error {
	if handle == nil {
		return sqliteError(operation, result, result)
	}
	primary := int(C.sqlite3_errcode(handle))
	extended := int(C.sqlite3_extended_errcode(handle))
	if primary == int(C.SQLITE_OK) && result != int(C.SQLITE_OK) {
		primary = result
	}
	if extended == int(C.SQLITE_OK) && result != int(C.SQLITE_OK) {
		extended = result
	}
	return sqliteError(operation, primary, extended)
}

func wipeKey(key []byte) {
	clear(key)
	runtime.KeepAlive(key)
}

var (
	_ driver.Connector          = (*Connector)(nil)
	_ driver.Driver             = sqlCipherDriver{}
	_ driver.DriverContext      = sqlCipherDriver{}
	_ driver.Conn               = (*sqlCipherConnection)(nil)
	_ driver.ConnPrepareContext = (*sqlCipherConnection)(nil)
	_ driver.ConnBeginTx        = (*sqlCipherConnection)(nil)
	_ driver.ExecerContext      = (*sqlCipherConnection)(nil)
	_ driver.QueryerContext     = (*sqlCipherConnection)(nil)
	_ driver.Pinger             = (*sqlCipherConnection)(nil)
	_ driver.SessionResetter    = (*sqlCipherConnection)(nil)
	_ driver.Validator          = (*sqlCipherConnection)(nil)
	_ driver.NamedValueChecker  = (*sqlCipherConnection)(nil)
	_ driver.Stmt               = (*sqlCipherStatement)(nil)
	_ driver.StmtExecContext    = (*sqlCipherStatement)(nil)
	_ driver.StmtQueryContext   = (*sqlCipherStatement)(nil)
	_ driver.Rows               = (*sqlCipherRows)(nil)
	_ driver.Tx                 = (*sqlCipherTransaction)(nil)
	_ driver.Result             = sqlCipherResult{}
)
