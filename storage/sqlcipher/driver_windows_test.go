//go:build windows && cgo && bhg_sqlcipher

package sqlcipher

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenExistingConnectorDoesNotCreateMissingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")
	connector, err := OpenExistingConnector(path, make([]byte, RequiredKeyBytes))
	if err != nil {
		t.Fatalf("OpenExistingConnector(): %v", err)
	}
	db := sql.OpenDB(connector)
	err = db.PingContext(context.Background())
	if err == nil {
		t.Fatal("PingContext(missing database) succeeded; expected open-existing failure")
	}
	if _, statErr := os.Lstat(path); !os.IsNotExist(statErr) {
		t.Fatalf("database path after failed open = %v; expected no file", statErr)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("db.Close(): %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(): %v", err)
	}
}

func TestConnectorRejectsDSNAndClosedConnections(t *testing.T) {
	connector, err := NewConnector(filepath.Join(t.TempDir(), "synthetic.db"), make([]byte, RequiredKeyBytes))
	if err != nil {
		t.Fatalf("NewConnector(): %v", err)
	}
	if _, err := connector.Driver().Open("file:synthetic.db?key=secret"); err != ErrDSNDisabled {
		t.Fatalf("Driver.Open() error = %v, want ErrDSNDisabled", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(): %v", err)
	}
	if _, err := connector.Connect(context.Background()); err != ErrConnectorClosed {
		t.Fatalf("Connect(after close) error = %v, want ErrConnectorClosed", err)
	}
}

func TestOpenDBCloseDoesNotCloseBorrowedConnector(t *testing.T) {
	connector, err := NewConnector(filepath.Join(t.TempDir(), "synthetic-borrowed.db"), make([]byte, RequiredKeyBytes))
	if err != nil {
		t.Fatalf("NewConnector(): %v", err)
	}
	defer connector.Close()

	database := connector.OpenDB()
	if err := database.PingContext(context.Background()); err != nil {
		t.Fatalf("borrowed database PingContext() = %v, want success", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("borrowed database Close() = %v, want success", err)
	}

	connection, err := connector.Connect(context.Background())
	if err != nil {
		t.Fatalf("Connector.Connect() after borrowed DB close = %v, want success", err)
	}
	if err := connection.Close(); err != nil {
		t.Fatalf("driver connection Close() = %v, want success", err)
	}
}

func TestOpenReadOnlyConnectorCannotCreateOrModifyDatabase(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	path := filepath.Join(directory, "synthetic-read-only.db")
	key := bytes.Repeat([]byte{0x2d}, RequiredKeyBytes)
	defer wipeKey(key)

	missing, err := OpenReadOnlyConnector(path, key)
	if err != nil {
		t.Fatalf("OpenReadOnlyConnector(missing) = %v, want a connector", err)
	}
	missingDB := sql.OpenDB(missing)
	if err := missingDB.PingContext(ctx); err == nil {
		t.Fatal("OpenReadOnlyConnector(missing).PingContext() succeeded, want missing-file failure")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("database path after read-only missing-file open = %v, want absent", err)
	}
	_ = missingDB.Close()
	_ = missing.Close()

	writer, err := NewConnector(path, key)
	if err != nil {
		t.Fatalf("NewConnector() = %v, want a writer connector", err)
	}
	writerDB := sql.OpenDB(writer)
	if _, err := writerDB.ExecContext(ctx, "CREATE TABLE synthetic_read_only_probe (value TEXT NOT NULL)"); err != nil {
		t.Fatalf("create synthetic read-only probe table = %v, want success", err)
	}
	if err := writerDB.Close(); err != nil {
		t.Fatalf("writer database Close() = %v, want success", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("writer connector Close() = %v, want success", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read encrypted database before read-only open = %v, want success", err)
	}

	reader, err := OpenReadOnlyConnector(path, key)
	if err != nil {
		t.Fatalf("OpenReadOnlyConnector(existing) = %v, want a connector", err)
	}
	readerDB := reader.OpenDB()
	readerDB.SetMaxOpenConns(1)
	readerDB.SetMaxIdleConns(1)
	if err := readerDB.PingContext(ctx); err != nil {
		t.Fatalf("read-only database PingContext() = %v, want success", err)
	}
	if _, err := readerDB.ExecContext(ctx, "INSERT INTO synthetic_read_only_probe(value) VALUES (?)", "must not persist"); err == nil {
		t.Fatal("read-only database INSERT succeeded, want SQLite read-only error")
	}
	if err := readerDB.Close(); err != nil {
		t.Fatalf("read-only database Close() = %v, want success", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("read-only connector Close() = %v, want success", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, before) {
		t.Errorf("encrypted database bytes after read-only open = %d bytes, error %v, unchanged=%t; want the original bytes unchanged", len(after), err, bytes.Equal(after, before))
	}
}
