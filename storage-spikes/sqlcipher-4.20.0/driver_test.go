package sqlcipher

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"path/filepath"
	"testing"
)

func TestConnectorRequiresAnExplicitKeyAndDisablesDSNs(t *testing.T) {
	if _, err := NewConnector("", make([]byte, RequiredKeyBytes)); err == nil {
		t.Fatal("NewConnector accepted an empty path")
	}
	if _, err := NewConnector("synthetic.db", make([]byte, RequiredKeyBytes-1)); err == nil {
		t.Fatal("NewConnector accepted a key with the wrong size")
	}

	connector, err := NewConnector(filepath.Join(t.TempDir(), "synthetic-explicit.db"), make([]byte, RequiredKeyBytes))
	if err != nil {
		t.Fatalf("NewConnector(synthetic): %v", err)
	}
	t.Cleanup(func() {
		if err := connector.Close(); err != nil {
			t.Errorf("close explicit synthetic connector: %v", err)
		}
	})
	if len(connector.key) != RequiredKeyBytes {
		t.Fatalf("connector retained key length = %d, want %d", len(connector.key), RequiredKeyBytes)
	}
	if _, err := connector.Driver().Open("file:synthetic.db?key=forbidden"); !errors.Is(err, ErrDSNDisabled) {
		t.Fatalf("Driver.Open(DSN) error = %v, want ErrDSNDisabled", err)
	}
	if _, err := connector.Driver().(driver.DriverContext).OpenConnector("key=forbidden"); !errors.Is(err, ErrDSNDisabled) {
		t.Fatalf("Driver.OpenConnector(DSN) error = %v, want ErrDSNDisabled", err)
	}
}

func TestConnectorSetsBusyTimeoutForEachDatabaseSQLConnection(t *testing.T) {
	key := randomTestKey(t)
	defer wipe(key)
	connector, err := NewConnector(filepath.Join(t.TempDir(), "synthetic-timeout.db"), key)
	if err != nil {
		t.Fatalf("NewConnector(synthetic): %v", err)
	}
	retainedKey := connector.key
	originalFirstByte := retainedKey[0]
	key[0] ^= 0xff
	if connector.key[0] != originalFirstByte {
		t.Fatal("connector key aliases the caller's byte slice")
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(2)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close synthetic SQLCipher database during cleanup: %v", err)
		}
		if err := connector.Close(); err != nil {
			t.Errorf("close synthetic SQLCipher connector during cleanup: %v", err)
		}
	})
	if err := db.PingContext(context.Background()); err != nil {
		t.Fatalf("PingContext(synthetic SQLCipher): %v", err)
	}
	firstConnection, err := db.Conn(context.Background())
	if err != nil {
		t.Fatalf("reserve first SQLCipher connection: %v", err)
	}
	t.Cleanup(func() { _ = firstConnection.Close() })
	secondConnection, err := db.Conn(context.Background())
	if err != nil {
		t.Fatalf("reserve second SQLCipher connection: %v", err)
	}
	t.Cleanup(func() { _ = secondConnection.Close() })
	for index, connection := range []*sql.Conn{firstConnection, secondConnection} {
		var timeout int
		if err := connection.QueryRowContext(context.Background(), "PRAGMA busy_timeout").Scan(&timeout); err != nil {
			t.Fatalf("connection %d busy-timeout readback error = %v", index+1, err)
		}
		if timeout != busyTimeoutMS {
			t.Fatalf("connection %d initial busy timeout = %d ms, want %d ms", index+1, timeout, busyTimeoutMS)
		}
	}
	if err := firstConnection.Close(); err != nil {
		t.Fatalf("close first SQLCipher connection: %v", err)
	}
	if err := secondConnection.Close(); err != nil {
		t.Fatalf("close second SQLCipher connection: %v", err)
	}
	if _, err := db.ExecContext(context.Background(), `CREATE TABLE synthetic_driver_values (
		id INTEGER PRIMARY KEY, text_value TEXT NOT NULL, blob_value BLOB NOT NULL, nullable_value TEXT)`); err != nil {
		t.Fatalf("create synthetic database/sql table: %v", err)
	}
	if _, err := db.ExecContext(context.Background(), "INSERT INTO synthetic_driver_values(text_value, blob_value, nullable_value) VALUES (?, ?, ?)", "", []byte{}, nil); err != nil {
		t.Fatalf("insert synthetic empty and null values: %v", err)
	}
	var textValue string
	var blobValue []byte
	var nullableValue sql.NullString
	if err := db.QueryRowContext(context.Background(), "SELECT text_value, blob_value, nullable_value FROM synthetic_driver_values WHERE id = ?", 1).Scan(&textValue, &blobValue, &nullableValue); err != nil {
		t.Fatalf("read synthetic empty and null values: %v", err)
	}
	if textValue != "" || blobValue == nil || len(blobValue) != 0 || nullableValue.Valid {
		t.Fatalf("read values = text %q blob %#v nullable %+v; want empty TEXT, empty BLOB, and SQL NULL", textValue, blobValue, nullableValue)
	}
	readOnly, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("begin read-only SQLCipher transaction: %v", err)
	}
	if _, err := readOnly.ExecContext(context.Background(), "INSERT INTO synthetic_driver_values(text_value, blob_value) VALUES (?, ?)", "blocked", []byte("blocked")); err == nil {
		_ = readOnly.Rollback()
		t.Fatal("read-only transaction permitted a write")
	}
	if err := readOnly.Rollback(); err != nil {
		t.Fatalf("rollback read-only synthetic transaction: %v", err)
	}
	if _, err := db.ExecContext(context.Background(), "INSERT INTO synthetic_driver_values(text_value, blob_value) VALUES (?, ?)", "after-read-only", []byte("writable")); err != nil {
		t.Fatalf("write after read-only transaction: %v", err)
	}
	var second string
	if err := db.QueryRowContext(context.Background(), "SELECT text_value FROM synthetic_driver_values WHERE id = ?", 2).Scan(&second); err != nil || second != "after-read-only" {
		t.Fatalf("value after read-only transaction = %q, error %v; want normal writes restored", second, err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close synthetic SQLCipher database: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close synthetic SQLCipher connector: %v", err)
	}
	if _, err := connector.Connect(context.Background()); !errors.Is(err, ErrConnectorClosed) {
		t.Fatalf("Connect(after Close) error = %v, want ErrConnectorClosed", err)
	}
	if len(connector.key) != 0 {
		t.Fatalf("connector retained key length after Close = %d, want 0", len(connector.key))
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("repeated connector Close: %v", err)
	}
	for index, value := range retainedKey {
		if value != 0 {
			t.Fatalf("connector key byte %d was not cleared", index)
		}
	}
}

func TestConnectionRejectsOperationsUntilActiveRowsAreClosed(t *testing.T) {
	key := randomTestKey(t)
	defer wipe(key)
	connector, err := NewConnector(filepath.Join(t.TempDir(), "synthetic-active-rows.db"), key)
	if err != nil {
		t.Fatalf("NewConnector(synthetic): %v", err)
	}
	driverConnection, err := connector.Connect(context.Background())
	if err != nil {
		_ = connector.Close()
		t.Fatalf("Connect(synthetic): %v", err)
	}
	connection, ok := driverConnection.(*sqlCipherConnection)
	if !ok {
		_ = driverConnection.Close()
		_ = connector.Close()
		t.Fatalf("Connector.Connect returned %T; want *sqlCipherConnection", driverConnection)
	}
	t.Cleanup(func() {
		if err := connection.Close(); err != nil {
			t.Errorf("close synthetic connection: %v", err)
		}
		if err := connector.Close(); err != nil {
			t.Errorf("close synthetic connector: %v", err)
		}
	})

	rows, err := connection.QueryContext(context.Background(), "SELECT 1", nil)
	if err != nil {
		t.Fatalf("QueryContext(synthetic): %v", err)
	}
	if _, err := connection.ExecContext(context.Background(), "CREATE TABLE should_wait_for_rows(value INTEGER)", nil); !errors.Is(err, ErrConnBusy) {
		t.Fatalf("ExecContext with active rows error = %v, want ErrConnBusy", err)
	}
	if _, err := connection.QueryContext(context.Background(), "SELECT 2", nil); !errors.Is(err, ErrConnBusy) {
		t.Fatalf("second QueryContext with active rows error = %v, want ErrConnBusy", err)
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("close synthetic rows: %v", err)
	}
	if _, err := connection.ExecContext(context.Background(), "CREATE TABLE rows_closed(value INTEGER)", nil); err != nil {
		t.Fatalf("ExecContext after rows close: %v", err)
	}
}
