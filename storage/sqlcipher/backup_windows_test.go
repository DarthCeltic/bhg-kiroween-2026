//go:build windows && cgo && bhg_sqlcipher

package sqlcipher

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

func TestWriteEncryptedSnapshotIncludesWALAndRejectsOverwrite(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	databasePath := filepath.Join(directory, "source.db")
	snapshotPath := filepath.Join(directory, "snapshot.db")
	key := bytes.Repeat([]byte{0x3c}, RequiredKeyBytes)
	defer wipeKey(key)

	connector, err := NewConnector(databasePath, key)
	if err != nil {
		t.Fatalf("NewConnector(): %v", err)
	}
	database := sql.OpenDB(connector)
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	t.Cleanup(func() {
		_ = database.Close()
		_ = connector.Close()
	})
	if err := database.PingContext(ctx); err != nil {
		t.Fatalf("PingContext(): %v", err)
	}
	if _, err := database.ExecContext(ctx, "CREATE TABLE synthetic_snapshot_probe (id INTEGER PRIMARY KEY, body TEXT NOT NULL)"); err != nil {
		t.Fatalf("CREATE TABLE: %v", err)
	}
	var journalMode string
	if err := database.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&journalMode); err != nil || !strings.EqualFold(journalMode, "wal") {
		t.Fatalf("PRAGMA journal_mode=WAL = %q, error %v", journalMode, err)
	}
	if _, err := database.ExecContext(ctx, "PRAGMA wal_autocheckpoint=0"); err != nil {
		t.Fatalf("PRAGMA wal_autocheckpoint=0: %v", err)
	}
	const marker = "synthetic snapshot marker 7df1f09c"
	if _, err := database.ExecContext(ctx, "INSERT INTO synthetic_snapshot_probe (body) VALUES (?)", marker); err != nil {
		t.Fatalf("INSERT synthetic marker: %v", err)
	}
	if _, err := os.Stat(databasePath + "-wal"); err != nil {
		t.Fatalf("expected source WAL to remain active before snapshot: %v", err)
	}

	if err := connector.WriteEncryptedSnapshot(ctx, snapshotPath); err != nil {
		t.Fatalf("WriteEncryptedSnapshot(): %v", err)
	}
	snapshotConnector, err := OpenExistingConnector(snapshotPath, key)
	if err != nil {
		t.Fatalf("OpenExistingConnector(snapshot): %v", err)
	}
	snapshotDB := sql.OpenDB(snapshotConnector)
	snapshotDB.SetMaxOpenConns(1)
	t.Cleanup(func() {
		_ = snapshotDB.Close()
		_ = snapshotConnector.Close()
	})
	var recovered string
	if err := snapshotDB.QueryRowContext(ctx, "SELECT body FROM synthetic_snapshot_probe WHERE id = 1").Scan(&recovered); err != nil || recovered != marker {
		t.Fatalf("snapshot read = %q, error %v; want WAL-resident marker %q", recovered, err, marker)
	}
	var snapshotJournalMode string
	if err := snapshotDB.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&snapshotJournalMode); err != nil || !strings.EqualFold(snapshotJournalMode, "delete") {
		t.Fatalf("snapshot PRAGMA journal_mode = %q, error %v; want delete after consistent WAL backup", snapshotJournalMode, err)
	}

	for _, path := range []string{databasePath, databasePath + "-wal", databasePath + "-shm", snapshotPath} {
		content, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) && strings.HasSuffix(path, "-shm") {
			continue
		}
		if err != nil {
			t.Fatalf("read encrypted file %q: %v", filepath.Base(path), err)
		}
		if bytes.Contains(content, []byte(marker)) {
			t.Errorf("synthetic marker appears in plaintext in %q", filepath.Base(path))
		}
	}
	if err := connector.WriteEncryptedSnapshot(ctx, snapshotPath); !errors.Is(err, ErrSnapshotExists) {
		t.Fatalf("WriteEncryptedSnapshot(existing): %v; want ErrSnapshotExists", err)
	}
}

func TestWriteEncryptedSnapshotInChildDirectoryAndOpenReadback(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	databasePath := filepath.Join(root, "source.db")
	backupDirectory := filepath.Join(root, "backups")
	if err := os.Mkdir(backupDirectory, 0o700); err != nil {
		t.Fatalf("create child backup directory: %v", err)
	}
	key := bytes.Repeat([]byte{0x6a}, RequiredKeyBytes)
	defer wipeKey(key)
	connector, err := NewConnector(databasePath, key)
	if err != nil {
		t.Fatalf("NewConnector(): %v", err)
	}
	database := sql.OpenDB(connector)
	database.SetMaxOpenConns(1)
	t.Cleanup(func() {
		_ = database.Close()
		_ = connector.Close()
	})
	if _, err := database.ExecContext(ctx, "CREATE TABLE synthetic_child_backup (value TEXT NOT NULL)"); err != nil {
		t.Fatalf("CREATE TABLE: %v", err)
	}
	const marker = "synthetic child backup readback marker"
	if _, err := database.ExecContext(ctx, "INSERT INTO synthetic_child_backup(value) VALUES (?)", marker); err != nil {
		t.Fatalf("INSERT synthetic marker: %v", err)
	}
	snapshotPath := filepath.Join(backupDirectory, "snapshot.db")
	if err := connector.WriteEncryptedSnapshotInChildDirectory(ctx, backupDirectory, snapshotPath); err != nil {
		t.Fatalf("WriteEncryptedSnapshotInChildDirectory(): %v", err)
	}
	readback, err := connector.OpenEncryptedSnapshot(snapshotPath)
	if err != nil {
		t.Fatalf("OpenEncryptedSnapshot(): %v", err)
	}
	readbackDB := sql.OpenDB(readback)
	readbackDB.SetMaxOpenConns(1)
	var recovered string
	if err := readbackDB.QueryRowContext(ctx, "SELECT value FROM synthetic_child_backup").Scan(&recovered); err != nil || recovered != marker {
		t.Fatalf("snapshot readback = %q, error %v; want marker %q", recovered, err, marker)
	}
	if _, err := readbackDB.ExecContext(ctx, "INSERT INTO synthetic_child_backup(value) VALUES (?)", "must not persist"); err == nil {
		t.Fatal("OpenEncryptedSnapshot() allowed a write, want SQLite read-only denial")
	}
	var snapshotJournalMode string
	if err := readbackDB.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&snapshotJournalMode); err != nil || !strings.EqualFold(snapshotJournalMode, "delete") {
		t.Fatalf("snapshot PRAGMA journal_mode = %q, error %v; want delete", snapshotJournalMode, err)
	}
	if err := readbackDB.Close(); err != nil {
		t.Fatalf("close snapshot readback database: %v", err)
	}
	if err := readback.Close(); err != nil {
		t.Fatalf("close snapshot readback connector: %v", err)
	}
	if err := connector.WriteEncryptedSnapshotInChildDirectory(ctx, backupDirectory, snapshotPath); !errors.Is(err, ErrSnapshotExists) {
		t.Fatalf("WriteEncryptedSnapshotInChildDirectory(existing) = %v; want ErrSnapshotExists", err)
	}
	if err := connector.WriteEncryptedSnapshotInChildDirectory(ctx, filepath.Join(backupDirectory, "nested"), filepath.Join(backupDirectory, "nested", "bad.db")); !errors.Is(err, ErrSnapshotPath) {
		t.Fatalf("WriteEncryptedSnapshotInChildDirectory(grandchild) = %v; want ErrSnapshotPath", err)
	}
	if err := connector.WriteEncryptedSnapshotInChildDirectory(ctx, root, filepath.Join(root, "sibling.db")); !errors.Is(err, ErrSnapshotPath) {
		t.Fatalf("WriteEncryptedSnapshotInChildDirectory(source directory) = %v; want ErrSnapshotPath", err)
	}
}

func TestWriteEncryptedSnapshotWithLimitDoesNotPublishOrLeaveStage(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	databasePath := filepath.Join(root, "source.db")
	backupDirectory := filepath.Join(root, "backups")
	if err := os.Mkdir(backupDirectory, 0o700); err != nil {
		t.Fatalf("create child backup directory: %v", err)
	}
	key := bytes.Repeat([]byte{0x72}, RequiredKeyBytes)
	defer wipeKey(key)
	connector, err := NewConnector(databasePath, key)
	if err != nil {
		t.Fatalf("NewConnector(): %v", err)
	}
	database := sql.OpenDB(connector)
	database.SetMaxOpenConns(1)
	t.Cleanup(func() {
		_ = database.Close()
		_ = connector.Close()
	})
	if _, err := database.ExecContext(ctx, "CREATE TABLE synthetic_bounded_backup (value TEXT NOT NULL)"); err != nil {
		t.Fatalf("CREATE TABLE: %v", err)
	}
	snapshotPath := filepath.Join(backupDirectory, "too-large.db")
	if err := connector.WriteEncryptedSnapshotInChildDirectoryWithLimit(ctx, backupDirectory, snapshotPath, 1); !errors.Is(err, ErrSnapshotLimit) {
		t.Fatalf("WriteEncryptedSnapshotInChildDirectoryWithLimit() = %v; want ErrSnapshotLimit", err)
	}
	if _, err := os.Lstat(snapshotPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("over-limit snapshot destination exists: %v", err)
	}
	entries, err := os.ReadDir(backupDirectory)
	if err != nil {
		t.Fatalf("read child backup directory: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("over-limit snapshot left staging entries: %+v", entries)
	}
}

func TestWriteEncryptedSnapshotCancellationAndWrongKeyFailClosed(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	databasePath := filepath.Join(directory, "source.db")
	snapshotPath := filepath.Join(directory, "cancelled.db")
	key := bytes.Repeat([]byte{0x51}, RequiredKeyBytes)
	defer wipeKey(key)
	connector, err := NewConnector(databasePath, key)
	if err != nil {
		t.Fatalf("NewConnector(): %v", err)
	}
	database := sql.OpenDB(connector)
	database.SetMaxOpenConns(1)
	if _, err := database.ExecContext(ctx, "CREATE TABLE synthetic_snapshot_probe (body TEXT NOT NULL)"); err != nil {
		t.Fatalf("CREATE TABLE: %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("database.Close(): %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(): %v", err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := connector.WriteEncryptedSnapshot(cancelled, snapshotPath); !errors.Is(err, context.Canceled) {
		t.Fatalf("WriteEncryptedSnapshot(cancelled): %v; want context.Canceled", err)
	}
	if _, err := os.Lstat(snapshotPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled snapshot destination exists: %v", err)
	}

	wrongKey := append([]byte(nil), key...)
	wrongKey[0] ^= 0xff
	wrongConnector, err := OpenExistingConnector(databasePath, wrongKey)
	wipeKey(wrongKey)
	if err != nil {
		t.Fatalf("OpenExistingConnector(wrong key): %v", err)
	}
	wrongDB := sql.OpenDB(wrongConnector)
	wrongDB.SetMaxOpenConns(1)
	if err := wrongDB.PingContext(ctx); err == nil {
		t.Fatal("PingContext(wrong key) succeeded; expected encrypted-page failure")
	}
	_ = wrongDB.Close()
	_ = wrongConnector.Close()
}

func TestPrivatePersonalContinuitySQLCipherBackupRoundTrip(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	databasePath := filepath.Join(directory, "synthetic-private-personal.db")
	backupPath := filepath.Join(directory, "synthetic-private-personal-backup.db")
	key := bytes.Repeat([]byte{0x4d}, RequiredKeyBytes)
	defer wipeKey(key)

	store, connector := openSyntheticPrivatePersonalSQLCipher(t, ctx, databasePath, key, false)
	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed ||
		!strings.HasPrefix(status.EngineVersion, privatepersonal.RequiredSQLCipherVersion) {
		t.Fatalf("source Status() = %+v, error %v; want SQLCipher-backed synthetic-only store with real-data import disabled", status, err)
	}
	initial, err := store.Snapshot(ctx)
	if err != nil || initial.StoreID == "" || initial.Revision != 0 || len(initial.Items) != 0 {
		t.Fatalf("source Snapshot(initial) = %+v, error %v; want identified empty store", initial, err)
	}

	source := []byte("Synthetic source fixture linked to one reviewed Passport note.")
	message := []byte("Before: synthetic quote. The exact selected passage is here. After.")
	quote := []byte("The exact selected passage is here.")
	start := bytes.Index(message, quote)
	if start < 0 {
		t.Fatal("synthetic quote is absent from its source message")
	}
	sourceDigest := sha256.Sum256(source)
	messageDigest := sha256.Sum256(message)
	quoteDigest := sha256.Sum256(quote)
	provenance := &agentcontext.ContinuityProvenance{
		SourceID: "synth-sqlcipher-backup-source-001", SourceKind: "synthetic",
		SourceRef: "synth-sqlcipher-backup-source-ref-001", MessageRef: "synth-sqlcipher-backup-message-ref-001",
		SourceSHA256: hex.EncodeToString(sourceDigest[:]), MessageSHA256: hex.EncodeToString(messageDigest[:]),
		StartByte: start, EndByte: start + len(quote), QuoteSHA256: hex.EncodeToString(quoteDigest[:]),
		CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
	}
	const (
		noteTitle = "Synthetic backup-linked Passport note"
		noteBody  = "Owner-reviewed synthetic wording for SQLCipher backup recovery."
	)
	item, revision, err := store.CreateBound(ctx, initial.StoreID, initial.Revision, agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title:      noteTitle,
			Body:       noteBody,
			Provenance: provenance,
		},
	})
	if err != nil || revision != 1 {
		t.Fatalf("CreateBound(source-linked note) = revision %d, error %v; want revision 1", revision, err)
	}
	beforeBackup, err := store.Snapshot(ctx)
	if err != nil || beforeBackup.StoreID != initial.StoreID || beforeBackup.Revision != 1 || len(beforeBackup.Items) != 1 || beforeBackup.Items[0].ID != item.ID {
		t.Fatalf("source Snapshot(before backup) = %+v, error %v; want the synthetic note at revision 1", beforeBackup, err)
	}

	if err := connector.WriteEncryptedSnapshot(ctx, backupPath); err != nil {
		t.Fatalf("WriteEncryptedSnapshot(privatepersonal store): %v", err)
	}
	backupBytes, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("read encrypted synthetic backup: %v", err)
	}
	for _, marker := range []string{noteTitle, noteBody, provenance.SourceRef, provenance.MessageRef, provenance.SourceSHA256, provenance.MessageSHA256, provenance.QuoteSHA256} {
		if bytes.Contains(backupBytes, []byte(marker)) {
			t.Fatalf("synthetic private marker %q appears in plaintext in the SQLCipher backup", marker)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatalf("source Store.Close(after backup) = %v, want nil", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("source Connector.Close(after backup) = %v, want nil", err)
	}

	// Open the backup with an independent key byte slice, connector, database/sql
	// handle, and privatepersonal.Store. OpenExistingConnector must not create a
	// replacement if the snapshot path is missing.
	backupKey := append([]byte(nil), key...)
	backupStore, backupConnector := openSyntheticPrivatePersonalSQLCipher(t, ctx, backupPath, backupKey, true)
	wipeKey(backupKey)
	backupStatus, err := backupStore.Status(ctx)
	if err != nil || backupStatus.State != "synthetic-only-unqualified" || backupStatus.RealDataImportAllowed ||
		!strings.HasPrefix(backupStatus.EngineVersion, privatepersonal.RequiredSQLCipherVersion) {
		t.Fatalf("backup Status() = %+v, error %v; want SQLCipher-backed synthetic-only store with real-data import disabled", backupStatus, err)
	}
	recovered, err := backupStore.Snapshot(ctx)
	if err != nil || recovered.StoreID != beforeBackup.StoreID || recovered.Revision != beforeBackup.Revision ||
		len(recovered.Items) != 1 || recovered.Items[0].ID != item.ID || recovered.Items[0].Kind != "note" ||
		len(recovered.Items[0].Versions) != 1 {
		t.Fatalf("backup Snapshot() = %+v, error %v; want exact source identity, revision, and one item", recovered, err)
	}
	version := recovered.Items[0].Versions[0]
	if version.Number != 1 || version.Title != noteTitle || version.Body != noteBody ||
		version.Provenance == nil || *version.Provenance != *provenance {
		t.Fatalf("backup item version = %+v; want exact wording and source/message digest, byte range, quote digest, and review state", version)
	}
	if err := backupStore.Close(); err != nil {
		t.Fatalf("backup Store.Close() = %v, want nil", err)
	}
	if err := backupConnector.Close(); err != nil {
		t.Fatalf("backup Connector.Close() = %v, want nil", err)
	}
}
