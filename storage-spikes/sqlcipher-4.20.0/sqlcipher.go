package sqlcipher

/*
#cgo CFLAGS: -DSQLITE_HAS_CODEC
#include <sqlite3.h>
#include <stdlib.h>

static int bhg_open(const char *path, sqlite3 **db, int read_only) {
	int flags = SQLITE_OPEN_FULLMUTEX;
	if (read_only) {
		flags |= SQLITE_OPEN_READONLY;
	} else {
		flags |= SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE;
	}
	return sqlite3_open_v2(path, db, flags, NULL);
}

static void bhg_wipe_free(void *memory, size_t length) {
	volatile unsigned char *cursor = (volatile unsigned char *)memory;
	while (length > 0) {
		*cursor++ = 0;
		length--;
	}
	free(memory);
}

static int bhg_exec(sqlite3 *db, const char *sql, char **message) {
	return sqlite3_exec(db, sql, NULL, NULL, message);
}

static int bhg_scalar_text(sqlite3 *db, const char *sql, char **value) {
	sqlite3_stmt *statement = NULL;
	int result = sqlite3_prepare_v2(db, sql, -1, &statement, NULL);
	if (result != SQLITE_OK) {
		return result;
	}
	result = sqlite3_step(statement);
	if (result == SQLITE_ROW) {
		const unsigned char *column = sqlite3_column_text(statement, 0);
		*value = sqlite3_mprintf("%s", column == NULL ? "" : (const char *)column);
		result = *value == NULL ? SQLITE_NOMEM : SQLITE_OK;
	} else if (result == SQLITE_DONE) {
		result = SQLITE_NOTFOUND;
	}
	{
		int final_result = sqlite3_finalize(statement);
		if (result == SQLITE_OK && final_result != SQLITE_OK) {
			result = final_result;
		}
	}
	return result;
}

static int bhg_scalar_int64(sqlite3 *db, const char *sql, sqlite3_int64 *value) {
	sqlite3_stmt *statement = NULL;
	int result = sqlite3_prepare_v2(db, sql, -1, &statement, NULL);
	if (result != SQLITE_OK) {
		return result;
	}
	result = sqlite3_step(statement);
	if (result == SQLITE_ROW) {
		*value = sqlite3_column_int64(statement, 0);
		result = SQLITE_OK;
	} else if (result == SQLITE_DONE) {
		result = SQLITE_NOTFOUND;
	}
	{
		int final_result = sqlite3_finalize(statement);
		if (result == SQLITE_OK && final_result != SQLITE_OK) {
			result = final_result;
		}
	}
	return result;
}

static int bhg_count_rows(sqlite3 *db, const char *sql, sqlite3_int64 *count) {
	sqlite3_stmt *statement = NULL;
	int result = sqlite3_prepare_v2(db, sql, -1, &statement, NULL);
	if (result != SQLITE_OK) {
		return result;
	}
	*count = 0;
	while ((result = sqlite3_step(statement)) == SQLITE_ROW) {
		(*count)++;
	}
	if (result == SQLITE_DONE) {
		result = SQLITE_OK;
	}
	{
		int final_result = sqlite3_finalize(statement);
		if (result == SQLITE_OK && final_result != SQLITE_OK) {
			result = final_result;
		}
	}
	return result;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unsafe"
)

const testKeyBytes = 32

// DB is a deliberately small raw-C-API wrapper for the isolated feasibility
// spike. It is not a database/sql driver or a production storage abstraction.
type DB struct {
	handle *C.sqlite3
}

// Open opens a synthetic SQLCipher database with a random test-only key.
// SQLCipher keys the handle before the first page read and this function forces
// a schema read so a wrong key is rejected before the caller can use the DB.
func Open(path string, key []byte) (*DB, error) {
	return openWithAccess(path, key, false)
}

// OpenReadOnly opens an existing SQLCipher database without CREATE or write
// access. It is used only by the synthetic quarantine spike.
func OpenReadOnly(path string, key []byte) (*DB, error) {
	return openWithAccess(path, key, true)
}

func openWithAccess(path string, key []byte, readOnly bool) (*DB, error) {
	if path == "" {
		return nil, errors.New("database path is empty")
	}
	if strings.IndexByte(path, 0) >= 0 {
		return nil, errors.New("database path contains NUL")
	}
	if len(key) != testKeyBytes {
		return nil, fmt.Errorf("test key must be %d bytes", testKeyBytes)
	}
	if readOnly {
		info, err := os.Lstat(path)
		if err != nil {
			return nil, fmt.Errorf("inspect read-only database path: %w", err)
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, errors.New("read-only database must be a nonempty regular file")
		}
	}

	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))

	var handle *C.sqlite3
	readOnlyFlag := C.int(0)
	if readOnly {
		readOnlyFlag = C.int(1)
	}
	result := C.bhg_open(cPath, &handle, readOnlyFlag)
	if result != C.SQLITE_OK {
		message := "open failed"
		if handle != nil {
			message = C.GoString(C.sqlite3_errmsg(handle))
			C.sqlite3_close_v2(handle)
		}
		return nil, fmt.Errorf("open encrypted database: %s (code %d)", message, int(result))
	}

	cKey := C.CBytes(key)
	if cKey == nil {
		C.sqlite3_close_v2(handle)
		return nil, errors.New("allocate temporary key buffer failed")
	}
	result = C.sqlite3_key(handle, cKey, C.int(len(key)))
	C.bhg_wipe_free(cKey, C.size_t(len(key)))
	if result != C.SQLITE_OK {
		message := C.GoString(C.sqlite3_errmsg(handle))
		C.sqlite3_close_v2(handle)
		return nil, fmt.Errorf("set in-memory test key: %s (code %d)", message, int(result))
	}
	result = C.sqlite3_busy_timeout(handle, 5000)
	if result != C.SQLITE_OK {
		message := C.GoString(C.sqlite3_errmsg(handle))
		C.sqlite3_close_v2(handle)
		return nil, fmt.Errorf("set busy timeout: %s (code %d)", message, int(result))
	}

	db := &DB{handle: handle}
	if readOnly {
		if err := db.Exec("PRAGMA query_only=ON"); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("enable read-only quarantine connection: %w", err)
		}
		queryOnly, err := db.Int("PRAGMA query_only")
		if err != nil || queryOnly != 1 {
			_ = db.Close()
			return nil, fmt.Errorf("verify read-only quarantine connection: query_only=%d error=%v", queryOnly, err)
		}
	}
	if _, err := db.Int("SELECT count(*) FROM sqlite_master"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("verify encrypted database key: %w", err)
	}
	return db, nil
}

// Close closes the SQLite handle. Callers should close before wiping the key.
func (db *DB) Close() error {
	if db == nil || db.handle == nil {
		return nil
	}
	result := C.sqlite3_close_v2(db.handle)
	if result != C.SQLITE_OK {
		return fmt.Errorf("close encrypted database: %s (code %d)", C.GoString(C.sqlite3_errmsg(db.handle)), int(result))
	}
	db.handle = nil
	return nil
}

// Exec runs a single synthetic SQL statement.
func (db *DB) Exec(sql string) error {
	if db == nil || db.handle == nil {
		return errors.New("database is closed")
	}
	cSQL := C.CString(sql)
	defer C.free(unsafe.Pointer(cSQL))

	var cMessage *C.char
	result := C.bhg_exec(db.handle, cSQL, &cMessage)
	if result == C.SQLITE_OK {
		return nil
	}
	message := C.GoString(C.sqlite3_errmsg(db.handle))
	if cMessage != nil {
		message = C.GoString(cMessage)
		C.sqlite3_free(unsafe.Pointer(cMessage))
	}
	return fmt.Errorf("execute synthetic statement: %s (code %d)", message, int(result))
}

// Text returns the first column of the first row from a synthetic query.
func (db *DB) Text(sql string) (string, error) {
	if db == nil || db.handle == nil {
		return "", errors.New("database is closed")
	}
	cSQL := C.CString(sql)
	defer C.free(unsafe.Pointer(cSQL))

	var cValue *C.char
	result := C.bhg_scalar_text(db.handle, cSQL, &cValue)
	if result != C.SQLITE_OK {
		return "", db.queryError("read text", result)
	}
	defer C.sqlite3_free(unsafe.Pointer(cValue))
	return C.GoString(cValue), nil
}

// Int returns the first column of the first row from a synthetic query.
func (db *DB) Int(sql string) (int64, error) {
	if db == nil || db.handle == nil {
		return 0, errors.New("database is closed")
	}
	cSQL := C.CString(sql)
	defer C.free(unsafe.Pointer(cSQL))

	var value C.sqlite3_int64
	result := C.bhg_scalar_int64(db.handle, cSQL, &value)
	if result != C.SQLITE_OK {
		return 0, db.queryError("read integer", result)
	}
	return int64(value), nil
}

// CountRows executes the full result set. It is used to exercise a temporary
// sort without returning synthetic marker bytes to Go or a test log.
func (db *DB) CountRows(sql string) (int64, error) {
	if db == nil || db.handle == nil {
		return 0, errors.New("database is closed")
	}
	cSQL := C.CString(sql)
	defer C.free(unsafe.Pointer(cSQL))

	var count C.sqlite3_int64
	result := C.bhg_count_rows(db.handle, cSQL, &count)
	if result != C.SQLITE_OK {
		return 0, db.queryError("count query rows", result)
	}
	return int64(count), nil
}

// BackupTo writes a consistent encrypted SQLite online-backup snapshot into a
// new file. It refuses existing destinations and removes its partial output
// if the snapshot operation fails.
func (db *DB) BackupTo(path string, key []byte) (resultErr error) {
	if db == nil || db.handle == nil {
		return errors.New("source database is closed")
	}
	if path == "" || strings.IndexByte(path, 0) >= 0 {
		return errors.New("backup destination path is empty or contains NUL")
	}
	if len(key) != testKeyBytes {
		return fmt.Errorf("test key must be %d bytes", testKeyBytes)
	}
	reserved, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("reserve new encrypted backup destination: %w", err)
	}
	if err := reserved.Close(); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("close reserved encrypted backup destination: %w", err)
	}

	var destination *DB
	success := false
	defer func() {
		if destination != nil {
			resultErr = errors.Join(resultErr, destination.Close())
		}
		if !success {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				resultErr = errors.Join(resultErr, fmt.Errorf("remove incomplete encrypted backup destination: %w", err))
			}
		}
	}()
	destination, err = Open(path, key)
	if err != nil {
		return fmt.Errorf("open encrypted backup destination: %w", err)
	}

	cMain := C.CString("main")
	defer C.free(unsafe.Pointer(cMain))
	backup := C.sqlite3_backup_init(destination.handle, cMain, db.handle, cMain)
	if backup == nil {
		return fmt.Errorf("initialize encrypted backup: %s", C.GoString(C.sqlite3_errmsg(destination.handle)))
	}
	stepResult := C.sqlite3_backup_step(backup, -1)
	finishResult := C.sqlite3_backup_finish(backup)
	if stepResult != C.SQLITE_DONE || finishResult != C.SQLITE_OK {
		return fmt.Errorf("encrypted backup failed (step=%d finish=%d)", int(stepResult), int(finishResult))
	}
	journalMode, err := destination.Text("PRAGMA journal_mode=DELETE")
	if err != nil || !strings.EqualFold(journalMode, "delete") {
		return fmt.Errorf("prepare encrypted backup for offline read-only use: journal_mode=%q error=%v", journalMode, err)
	}
	if err := destination.Close(); err != nil {
		return fmt.Errorf("close encrypted backup destination: %w", err)
	}
	destination = nil
	success = true
	return nil
}

func (db *DB) queryError(operation string, result C.int) error {
	if db == nil || db.handle == nil {
		return fmt.Errorf("%s failed (code %d)", operation, int(result))
	}
	return fmt.Errorf("%s failed: %s (code %d)", operation, C.GoString(C.sqlite3_errmsg(db.handle)), int(result))
}

// CompileOptionUsed reports an exact SQLite compile-time feature.
func CompileOptionUsed(name string) bool {
	cName := C.CString(name)
	defer C.free(unsafe.Pointer(cName))
	return C.sqlite3_compileoption_used(cName) != 0
}
