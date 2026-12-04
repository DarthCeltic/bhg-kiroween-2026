//go:build windows

package spike

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	markerID      = "SYNTHETIC-INDEXED-ID-91cc5a"
	markerValue   = "SYNTHETIC-CONTINUITY-VALUE-8f7b1c"
	markerFile    = "SYNTHETIC-FILENAME-3d08a2.txt"
	markerHistory = "SYNTHETIC-HISTORY-4a1d9e"
)

func TestWindowsProtectedSnapshotRoundTripAndMarkerScan(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "continuity.snapshot")
	store, err := Create(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO records(id, value, filename, history) VALUES(?, ?, ?, ?)`, markerID, markerValue, markerFile, markerHistory)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got, err := store.ReadValue(ctx, markerID)
	if err != nil || got != markerValue {
		t.Fatalf("pre-close read = %q, %v; want marker", got, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	got, err = store.ReadValue(ctx, markerID)
	if err != nil || got != markerValue {
		t.Fatalf("reopen read = %q, %v; want marker", got, err)
	}

	if err := assertNoMarkers(dir, markerID, markerValue, markerFile, markerHistory); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("persisted file count = %d, want one authenticated encrypted container: %v", len(entries), entryNames(entries))
	}
	for _, entry := range entries {
		if strings.Contains(strings.ToLower(entry.Name()), "-wal") || strings.Contains(strings.ToLower(entry.Name()), "-journal") || strings.Contains(strings.ToLower(entry.Name()), "-shm") {
			t.Fatalf("unexpected SQLite sidecar on disk: %q", entry.Name())
		}
	}
}

func TestCreateRefusesExistingStoreWithoutReplacingIt(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "continuity.snapshot")
	original := []byte("SYNTHETIC-EXISTING-STORE-SENTINEL")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if store, err := Create(ctx, path); err == nil {
		_ = store.Close()
		t.Fatal("Create(existing path) unexpectedly replaced an existing store")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, original) {
		t.Fatalf("Create(existing path) changed existing bytes: got %q, want %q", got, original)
	}
}

func TestWrongKeyAndTamperedSnapshotFailClosed(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "continuity.snapshot")
	store, err := Create(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO records(id, value, filename, history) VALUES(?, ?, ?, ?)`, markerID, markerValue, markerFile, markerHistory)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	hashBefore := sha256.Sum256(original)
	wrongKey := make([]byte, keySize)
	if _, err := rand.Read(wrongKey); err != nil {
		t.Fatal(err)
	}
	if _, err := openEnvelope(wrongKey, original); err == nil {
		t.Fatal("wrong key unexpectedly opened the snapshot")
	}
	zero(wrongKey)

	tampered := append([]byte(nil), original...)
	tampered[len(tampered)-1] ^= 0x80
	if err := os.WriteFile(path, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if opened, err := Open(ctx, path); err == nil {
		_ = opened.Close()
		t.Fatal("tampered snapshot unexpectedly opened")
	} else if !errors.Is(err, errUnreadableStore) {
		t.Fatalf("tampered open error = %v, want unreadable-store failure", err)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(current, original) {
		t.Fatal("tamper setup did not change the file")
	}
	if hashBefore == sha256.Sum256(current) {
		t.Fatal("tampered file unexpectedly retained the original digest")
	}
	if err := assertNoMarkers(dir, markerID, markerValue, markerFile, markerHistory); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("failed open removed or replaced unreadable store: %v", err)
	}
}

func TestFailedCandidateUpdateLeavesLastDurableSnapshot(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "continuity.snapshot")
	store, err := Create(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Update(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO records(id, value, filename, history) VALUES(?, ?, ?, ?)`, "stable", "prior", "prior.txt", "prior-history")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	err = store.Update(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE records SET value = ? WHERE id = ?`, "uncommitted", "stable"); err != nil {
			return err
		}
		return errors.New("synthetic pre-commit fault")
	})
	if err == nil {
		t.Fatal("faulted update unexpectedly succeeded")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("failed candidate update changed the durable snapshot")
	}
	got, err := store.ReadValue(ctx, "stable")
	if err != nil || got != "prior" {
		t.Fatalf("active DB value = %q, %v; want prior", got, err)
	}
}

func TestPersistFailureLeavesLastDurableSnapshot(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "continuity.snapshot")
	store, err := Create(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Update(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO records(id, value, filename, history) VALUES(?, ?, ?, ?)`, "stable", "prior", "prior.txt", "prior-history")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	parkedPath := path + ".parked"
	if err := os.Rename(path, parkedPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		_ = os.Rename(parkedPath, path)
		t.Fatal(err)
	}
	if err := store.Update(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE records SET value = ? WHERE id = ?`, "not-durable", "stable")
		return err
	}); err == nil {
		_ = os.Remove(path)
		_ = os.Rename(parkedPath, path)
		t.Fatal("Update succeeded while the destination path was blocked by a directory")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(parkedPath, path); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatal("failed snapshot replacement changed the last durable bytes")
	}
	got, err := store.ReadValue(ctx, "stable")
	if err != nil || got != "prior" {
		t.Fatalf("ReadValue(stable) after persistence failure = %q, %v; want prior", got, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err = reopened.ReadValue(ctx, "stable")
	if err != nil || got != "prior" {
		t.Fatalf("Open(path).ReadValue(stable) after persistence failure = %q, %v; want prior", got, err)
	}
}

func TestUpdateCannotAttachFileBackedDatabase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "continuity.snapshot")
	store, err := Create(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	outsidePath := filepath.Join(dir, "escaped-plaintext.db")
	err = store.Update(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `COMMIT`); err != nil {
			return fmt.Errorf("end candidate transaction before ATTACH test: %w", err)
		}
		_, err := tx.ExecContext(ctx, `ATTACH DATABASE ? AS escaped`, outsidePath)
		return err
	})
	assertSQLiteAuthorizationDenied(t, err)
	if _, err := os.Stat(outsidePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blocked ATTACH created an external database: %v", err)
	}
	err = store.Update(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `COMMIT`); err != nil {
			return fmt.Errorf("end candidate transaction before temp-store test: %w", err)
		}
		_, err := tx.ExecContext(ctx, `PRAGMA temp_store = FILE`)
		return err
	})
	assertSQLiteAuthorizationDenied(t, err)
	err = store.Update(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `COMMIT`); err != nil {
			return fmt.Errorf("end candidate transaction before journal-mode test: %w", err)
		}
		_, err := tx.ExecContext(ctx, `PRAGMA journal_mode = DELETE`)
		return err
	})
	assertSQLiteAuthorizationDenied(t, err)
	err = store.Update(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TEMP TABLE transient(value TEXT)`)
		return err
	})
	assertSQLiteAuthorizationDenied(t, err)
}

func TestUpdateCannotCreateVirtualTable(t *testing.T) {
	ctx := context.Background()
	store, err := Create(ctx, filepath.Join(t.TempDir(), "continuity.snapshot"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	err = store.Update(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `COMMIT`); err != nil {
			return fmt.Errorf("end candidate transaction before virtual-table test: %w", err)
		}
		_, err := tx.ExecContext(ctx, `CREATE VIRTUAL TABLE transient USING fts5(value)`)
		return err
	})
	assertSQLiteAuthorizationDenied(t, err)
}

func TestUpdateCannotVacuumIntoFileBackedDatabase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := Create(ctx, filepath.Join(dir, "continuity.snapshot"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	outsidePath := filepath.Join(dir, "escaped-vacuum.db")
	err = store.Update(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `COMMIT`); err != nil {
			return fmt.Errorf("end candidate transaction before VACUUM test: %w", err)
		}
		_, err := tx.ExecContext(ctx, `VACUUM INTO ?`, outsidePath)
		return err
	})
	assertSQLiteAuthorizationDenied(t, err)
	if _, err := os.Stat(outsidePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blocked VACUUM INTO created an external database: %v", err)
	}
}

func TestTempDatabaseUsesMemoryAndWritesNoTempFile(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("SQLITE_TMPDIR", dir)
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
	db, authorizerEnabled, err := newMemoryDB(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	escapedDB := filepath.Join(dir, "must-not-exist.db")
	if _, err := db.ExecContext(ctx, `CREATE TEMP TABLE temp_marker(v TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO temp_marker(v) VALUES(?)`, markerHistory); err != nil {
		t.Fatal(err)
	}
	insert, err := db.PrepareContext(ctx, `INSERT INTO temp_marker(v) VALUES(?)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10000; i++ {
		if _, err := insert.ExecContext(ctx, fmt.Sprintf("synthetic-sort-%08d", 9999-i)); err != nil {
			_ = insert.Close()
			t.Fatal(err)
		}
	}
	if err := insert.Close(); err != nil {
		t.Fatal(err)
	}
	if err := enableMemoryAuthorizer(ctx, db, authorizerEnabled); err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `ATTACH DATABASE ? AS escaped`, escapedDB)
	assertSQLiteAuthorizationDenied(t, err)
	if _, err := os.Stat(escapedDB); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blocked ATTACH created a file: %v", err)
	}
	_, err = db.ExecContext(ctx, `PRAGMA temp_store = FILE`)
	assertSQLiteAuthorizationDenied(t, err)
	_, err = db.ExecContext(ctx, `PRAGMA journal_mode = DELETE`)
	assertSQLiteAuthorizationDenied(t, err)
	_, err = db.ExecContext(ctx, `SELECT load_extension(?)`, filepath.Join(dir, "missing-extension.dll"))
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "not authorized") {
		t.Fatalf("load_extension error = %v, want authorizer denial", err)
	}
	var got string
	if err := db.QueryRowContext(ctx, `SELECT v FROM temp_marker`).Scan(&got); err != nil || got != markerHistory {
		t.Fatalf("temp-table read = %q, %v", got, err)
	}
	rows, err := db.QueryContext(ctx, `SELECT v FROM temp_marker ORDER BY v DESC`)
	if err != nil {
		t.Fatal(err)
	}
	ordered := 0
	for rows.Next() {
		if err := rows.Scan(&got); err != nil {
			_ = rows.Close()
			t.Fatal(err)
		}
		ordered++
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		t.Fatal(err)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if ordered != 10001 {
		t.Fatalf("sorted temporary row count = %d, want 10001", ordered)
	}
	if err := assertNoMarkers(dir, markerHistory); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("in-memory SQLite created filesystem artifacts: %v", entryNames(entries))
	}
}

func TestInterruptedPendingSnapshotLeavesPreviousVersion(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "continuity.snapshot")
	store, err := Create(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO records(id, value, filename, history) VALUES(?, ?, ?, ?)`, "stable", "prior", "prior.txt", "prior-history")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	newerPlaintext := []byte("SYNTHETIC-UNCOMMITTED-PENDING-SNAPSHOT-7ac4e9")
	pending, err := sealEnvelope(store.key, store.protectedKey, newerPlaintext)
	if err != nil {
		t.Fatal(err)
	}
	zero(newerPlaintext)
	if err := os.WriteFile(filepath.Join(dir, ".continuity.snapshot-simulated-crash.pending"), pending, 0o600); err != nil {
		zero(pending)
		t.Fatal(err)
	}
	zero(pending)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	got, err := store.ReadValue(ctx, "stable")
	if err != nil || got != "prior" {
		t.Fatalf("reopen after simulated pre-replace crash = %q, %v; want prior", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".continuity.snapshot-simulated-crash.pending")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale encrypted pending file was not removed: %v", err)
	}
	if err := assertNoMarkers(dir, "SYNTHETIC-UNCOMMITTED-PENDING-SNAPSHOT-7ac4e9"); err != nil {
		t.Fatal(err)
	}
}

func TestEncryptedSnapshotUpdateAtMaximumContinuitySize(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "continuity.snapshot")
	store, err := Create(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	payload := strings.Repeat("01234567", 8*1024*1024/8)
	start := time.Now()
	err = store.Update(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO records(id, value, filename, history) VALUES(?, ?, ?, ?)`, "max-size", payload, "synthetic.txt", "synthetic-history")
		return err
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed > 10*time.Second {
		t.Fatalf("8 MiB snapshot update took %s, exceeds the 10 second exploratory limit", elapsed)
	}
	if err := assertNoMarkers(filepath.Dir(path), payload[:64]); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() <= int64(len(payload)) {
		t.Fatalf("encrypted snapshot size = %d, unexpectedly smaller than test payload %d", info.Size(), len(payload))
	}
	fmt.Printf("EXPLORATORY_MAX_SIZE_SNAPSHOT_BYTES=%d\nEXPLORATORY_MAX_SIZE_UPDATE_MS=%d\n", info.Size(), elapsed.Milliseconds())
}

func assertNoMarkers(root string, markers ...string) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			for _, marker := range markers {
				if strings.Contains(entry.Name(), marker) {
					return fmt.Errorf("synthetic marker appeared in directory name %q", entry.Name())
				}
			}
			return nil
		}
		for _, marker := range markers {
			if strings.Contains(entry.Name(), marker) {
				return fmt.Errorf("synthetic marker appeared in filename %q", entry.Name())
			}
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, marker := range markers {
			if marker != "" && bytes.Contains(content, []byte(marker)) {
				return fmt.Errorf("synthetic marker %q appeared in file %q", marker, filepath.Base(path))
			}
		}
		return nil
	})
}

func entryNames(entries []os.DirEntry) []string {
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.Name())
	}
	return out
}

func assertSQLiteAuthorizationDenied(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("SQLite operation unexpectedly succeeded; want authorizer denial")
	}
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		t.Fatalf("SQLite authorization error = %v (%T), want *sqlite.Error", err, err)
	}
	if got := sqliteErr.Code(); got != sqlite3.SQLITE_AUTH {
		t.Fatalf("SQLite authorization error code = %d, want SQLITE_AUTH (%d): %v", got, sqlite3.SQLITE_AUTH, err)
	}
}
