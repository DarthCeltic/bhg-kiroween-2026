package sqlcipher

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	markerWAL       = "BHG-SYNTH-SQLCIPHER-WAL-6F7A91C4"
	markerJournal   = "BHG-SYNTH-SQLCIPHER-JOURNAL-8B2E45D1"
	markerTemporary = "BHG-SYNTH-SQLCIPHER-TEMP-2A5D90E7"
	markerBackup    = "BHG-SYNTH-SQLCIPHER-BACKUP-3C8F16A2"
	reopenHelperEnv = "BHG_SQLCIPHER_REOPEN_HELPER"
	reopenPathEnv   = "BHG_SQLCIPHER_REOPEN_PATH"
)

func TestPinnedEngineRuntimeIdentity(t *testing.T) {
	key := randomTestKey(t)
	defer wipe(key)

	root := t.TempDir()
	db, err := Open(filepath.Join(root, "runtime.db"), key)
	if err != nil {
		t.Fatal("open pinned SQLCipher database failed")
	}
	defer closeTestDB(t, db)

	cipherVersion, err := db.Text("PRAGMA cipher_version")
	if err != nil {
		t.Fatal("read cipher version failed")
	}
	if cipherVersion != "4.20.0 community" {
		t.Fatalf("unexpected SQLCipher runtime version %q", cipherVersion)
	}

	sqliteVersion, err := db.Text("SELECT sqlite_version()")
	if err != nil {
		t.Fatal("read SQLite version failed")
	}
	if sqliteVersion != "3.54.1" {
		t.Fatalf("unexpected SQLite runtime version %q", sqliteVersion)
	}
	if !CompileOptionUsed("SQLITE_TEMP_STORE=3") {
		t.Fatal("SQLITE_TEMP_STORE=3 compile option is missing")
	}

	t.Logf("runtime identity: SQLCipher=%s SQLite=%s SQLITE_TEMP_STORE=3", cipherVersion, sqliteVersion)
}

func TestWALWrongKeyBackupAndRestartRecovery(t *testing.T) {
	root := t.TempDir()
	tempRoot := filepath.Join(root, "sqlite-temp")
	if err := os.MkdirAll(tempRoot, 0o700); err != nil {
		t.Fatal("create isolated SQLite temp directory failed")
	}
	t.Setenv("TMP", tempRoot)
	t.Setenv("TEMP", tempRoot)
	t.Setenv("TMPDIR", tempRoot)
	t.Setenv("SQLITE_TMPDIR", tempRoot)

	key := randomTestKey(t)
	defer wipe(key)

	databasePath := filepath.Join(root, "wal.db")
	backupPath := filepath.Join(root, "backup.db")
	restorePath := filepath.Join(root, "restored.db")
	tamperedPath := filepath.Join(root, "tampered.db")
	db, err := Open(databasePath, key)
	if err != nil {
		t.Fatal("open WAL database failed")
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close WAL database during test cleanup: %v", err)
		}
	})

	if err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		t.Fatal("enable WAL mode failed")
	}
	if err := db.Exec("PRAGMA wal_autocheckpoint=0"); err != nil {
		t.Fatal("disable WAL autocheckpoint failed")
	}
	if err := db.Exec("CREATE TABLE synthetic_records (id INTEGER PRIMARY KEY, value TEXT NOT NULL)"); err != nil {
		t.Fatal("create synthetic record table failed")
	}
	if err := db.Exec("CREATE INDEX synthetic_records_value_idx ON synthetic_records(value)"); err != nil {
		t.Fatal("create synthetic lookup index failed")
	}
	if err := db.Exec("INSERT INTO synthetic_records(value) VALUES ('" + markerWAL + "')"); err != nil {
		t.Fatal("write synthetic WAL record failed")
	}
	if err := db.Exec("INSERT INTO synthetic_records(value) VALUES ('" + markerBackup + "')"); err != nil {
		t.Fatal("write synthetic backup record failed")
	}

	walPath := databasePath + "-wal"
	if info, statErr := os.Stat(walPath); statErr != nil || info.Size() == 0 {
		t.Fatal("live uncheckpointed WAL was not retained for inspection")
	}
	if err := db.BackupTo(backupPath, key); err != nil {
		t.Fatal("create SQLCipher online backup failed")
	}
	assertNoPlaintextMarkers(t, []string{root, tempRoot}, markerWAL, markerJournal, markerTemporary, markerBackup)
	backupFilesBeforeWrongKey := snapshotSQLiteFiles(t, backupPath)

	originalHash := fileSHA256(t, databasePath)
	originalWALHash := fileSHA256(t, walPath)
	wrongKey := randomTestKey(t)
	defer wipe(wrongKey)
	if bytes.Equal(key, wrongKey) {
		t.Fatal("random wrong-key fixture unexpectedly equaled the database key")
	}
	wrongSource, wrongErr := Open(databasePath, wrongKey)
	if wrongErr == nil {
		closeTestDB(t, wrongSource)
		t.Fatal("SQLCipher accepted a wrong key")
	}
	if got := fileSHA256(t, databasePath); got != originalHash {
		t.Fatal("wrong-key attempt changed the existing database bytes")
	}
	if got := fileSHA256(t, walPath); got != originalWALHash {
		t.Fatal("wrong-key attempt changed the live WAL bytes")
	}
	wrongBackup, wrongBackupErr := Open(backupPath, wrongKey)
	if wrongBackupErr == nil {
		closeTestDB(t, wrongBackup)
		t.Fatal("SQLCipher accepted a wrong key for its encrypted backup")
	}
	assertSQLiteFilesUnchanged(t, backupPath, backupFilesBeforeWrongKey)
	t.Log("wrong-key refusal: source database, live WAL, encrypted backup, and backup sidecars unchanged")

	closeTestDB(t, db)
	if err := copyFile(backupPath, restorePath); err != nil {
		t.Fatal("copy closed encrypted backup into restore fixture failed")
	}
	runRestartReopen(t, restorePath, key)

	if err := copyFile(backupPath, tamperedPath); err != nil {
		t.Fatal("copy encrypted backup into tamper fixture failed")
	}
	tampered, err := os.ReadFile(tamperedPath)
	if err != nil {
		t.Fatal("read tamper fixture failed")
	}
	if len(tampered) < 128 {
		t.Fatal("encrypted backup is too small for a ciphertext tamper test")
	}
	tampered[100] ^= 0x01
	if err := os.WriteFile(tamperedPath, tampered, 0o600); err != nil {
		t.Fatal("write modified ciphertext fixture failed")
	}
	wipe(tampered)
	tamperedHash := fileSHA256(t, tamperedPath)
	if _, err := Open(tamperedPath, key); err == nil {
		t.Fatal("SQLCipher accepted a modified encrypted page")
	}
	if got := fileSHA256(t, tamperedPath); got != tamperedHash {
		t.Fatal("tamper refusal changed the existing encrypted fixture")
	}
	if got := fileSHA256(t, backupPath); got == fileSHA256(t, tamperedPath) {
		t.Fatal("tamper fixture did not differ from the original backup")
	}
	t.Log("ciphertext tamper refusal: authenticated page modification rejected")

	restored, err := Open(restorePath, key)
	if err != nil {
		t.Fatal("reopen restored encrypted snapshot failed")
	}
	defer closeTestDB(t, restored)
	value, err := restored.Text("SELECT value FROM synthetic_records WHERE id=1")
	if err != nil || value != markerWAL {
		t.Fatal("restored backup did not recover the committed synthetic record")
	}
	backupValue, err := restored.Text("SELECT value FROM synthetic_records WHERE id=2")
	if err != nil || backupValue != markerBackup {
		t.Fatal("restored backup did not recover the second synthetic backup marker")
	}
	integrityIssues, err := restored.CountRows("PRAGMA cipher_integrity_check")
	if err != nil || integrityIssues != 0 {
		t.Fatalf("cipher integrity check reported %d issue row(s) on the restored snapshot: %v", integrityIssues, err)
	}
	closeTestDB(t, restored)
	assertNoPlaintextMarkers(t, []string{root, tempRoot}, markerWAL, markerJournal, markerTemporary, markerBackup)
	t.Log("encrypted backup copy, fresh-process reopen, exact synthetic readback, and cipher integrity check passed")
}

func TestRollbackJournalPlaintextScan(t *testing.T) {
	root := t.TempDir()
	tempRoot := filepath.Join(root, "sqlite-temp")
	if err := os.MkdirAll(tempRoot, 0o700); err != nil {
		t.Fatal("create isolated SQLite temp directory failed")
	}
	t.Setenv("TMP", tempRoot)
	t.Setenv("TEMP", tempRoot)
	t.Setenv("TMPDIR", tempRoot)
	t.Setenv("SQLITE_TMPDIR", tempRoot)

	key := randomTestKey(t)
	defer wipe(key)
	databasePath := filepath.Join(root, "journal.db")
	db, err := Open(databasePath, key)
	if err != nil {
		t.Fatal("open rollback-journal database failed")
	}
	defer closeTestDB(t, db)

	mode, err := db.Text("PRAGMA journal_mode=DELETE")
	if err != nil || !strings.EqualFold(mode, "delete") {
		t.Fatal("select DELETE rollback-journal mode failed")
	}
	if err := db.Exec("PRAGMA synchronous=FULL"); err != nil {
		t.Fatal("set rollback-journal synchronization failed")
	}
	if err := db.Exec("PRAGMA cache_size=1"); err != nil {
		t.Fatal("set bounded page cache failed")
	}
	if err := db.Exec("CREATE TABLE journal_records (id INTEGER PRIMARY KEY, value TEXT NOT NULL)"); err != nil {
		t.Fatal("create synthetic journal table failed")
	}
	if err := db.Exec("INSERT INTO journal_records(value) VALUES ('" + markerJournal + "')"); err != nil {
		t.Fatal("seed synthetic rollback-journal marker failed")
	}
	if err := db.Exec("BEGIN IMMEDIATE"); err != nil {
		t.Fatal("begin synthetic journal transaction failed")
	}
	if err := db.Exec("UPDATE journal_records SET value='rolled-back-value' WHERE id=1"); err != nil {
		t.Fatal("modify synthetic rollback-journal marker failed")
	}
	for i := 0; i < 96; i++ {
		value := fmt.Sprintf("%08d-%s-%s", i, markerJournal, strings.Repeat("J", 2048))
		statement := "INSERT INTO journal_records(value) VALUES ('" + value + "')"
		if err := db.Exec(statement); err != nil {
			t.Fatal("write synthetic journal transaction failed")
		}
	}
	journalPath := databasePath + "-journal"
	if info, statErr := os.Stat(journalPath); statErr != nil || info.Size() == 0 {
		t.Fatal("active rollback journal was not retained for inspection")
	}
	assertNoPlaintextMarkers(t, []string{root, tempRoot}, markerWAL, markerJournal, markerTemporary, markerBackup)
	if err := db.Exec("ROLLBACK"); err != nil {
		t.Fatal("rollback synthetic journal transaction failed")
	}
	t.Log("active rollback journal and database scanned with no synthetic plaintext marker found")
}

func TestForcedMemoryTemporaryStorageAndSpillScan(t *testing.T) {
	root := t.TempDir()
	tempRoot := filepath.Join(root, "sqlite-temp")
	dataRoot := filepath.Join(root, "database")
	if err := os.MkdirAll(tempRoot, 0o700); err != nil {
		t.Fatal("create isolated temp-spill directory failed")
	}
	if err := os.MkdirAll(dataRoot, 0o700); err != nil {
		t.Fatal("create isolated temp database directory failed")
	}
	t.Setenv("TMP", tempRoot)
	t.Setenv("TEMP", tempRoot)
	t.Setenv("TMPDIR", tempRoot)
	t.Setenv("SQLITE_TMPDIR", tempRoot)

	key := randomTestKey(t)
	defer wipe(key)
	db, err := Open(filepath.Join(dataRoot, "temp.db"), key)
	if err != nil {
		t.Fatal("open temp-storage database failed")
	}
	defer closeTestDB(t, db)
	if !CompileOptionUsed("SQLITE_TEMP_STORE=3") {
		t.Fatal("build does not force all SQLite temp storage to memory")
	}
	if err := db.Exec("PRAGMA temp_store=FILE"); err != nil {
		t.Fatal("attempt to request file-based temporary storage failed")
	}
	// PRAGMA temp_store reports the per-connection request. The pinned source
	// still forces memory at sqlite3TempInMemory when SQLITE_TEMP_STORE=3.
	requestedMode, err := db.Int("PRAGMA temp_store")
	if err != nil || requestedMode != 1 {
		t.Fatal("SQLite temp_store pragma did not report the requested FILE mode")
	}
	if err := db.Exec("CREATE TEMP TABLE synthetic_sort (value TEXT NOT NULL)"); err != nil {
		t.Fatal("create temporary sort table failed")
	}
	payload := strings.Repeat("S", 4096) + markerTemporary
	for i := 0; i < 2048; i++ {
		value := fmt.Sprintf("%08d-%s", i, payload)
		if err := db.Exec("INSERT INTO synthetic_sort(value) VALUES ('" + value + "')"); err != nil {
			t.Fatal("populate synthetic temp sort table failed")
		}
	}
	rows, err := db.CountRows("SELECT value FROM synthetic_sort ORDER BY value DESC")
	if err != nil || rows != 2048 {
		t.Fatal("full synthetic temporary sort did not read the expected rows")
	}
	assertNoPlaintextMarkers(t, []string{dataRoot, tempRoot}, markerWAL, markerJournal, markerTemporary, markerBackup)
	t.Logf("SQLITE_TEMP_STORE=3 overrode PRAGMA temp_store=FILE; sorted %d synthetic rows; database and redirected temp paths contained no marker", rows)
}

// TestReopenSubprocess is invoked as a fresh test process by
// runRestartReopen. The random test key enters through stdin, never argv/env.
func TestReopenSubprocess(t *testing.T) {
	if os.Getenv(reopenHelperEnv) != "1" {
		return
	}
	path := os.Getenv(reopenPathEnv)
	if path == "" {
		t.Fatal("reopen helper path is missing")
	}
	key := make([]byte, testKeyBytes)
	if _, err := io.ReadFull(os.Stdin, key); err != nil {
		t.Fatal("read in-memory key pipe failed")
	}
	defer wipe(key)
	db, err := Open(path, key)
	if err != nil {
		t.Fatal("fresh process could not reopen encrypted backup")
	}
	defer closeTestDB(t, db)
	value, err := db.Text("SELECT value FROM synthetic_records WHERE id=1")
	if err != nil || value != markerWAL {
		t.Fatal("fresh process did not recover the exact committed synthetic record")
	}
	backupValue, err := db.Text("SELECT value FROM synthetic_records WHERE id=2")
	if err != nil || backupValue != markerBackup {
		t.Fatal("fresh process did not recover the second synthetic backup marker")
	}
	t.Log("fresh-process encrypted state recovery passed")
}

func runRestartReopen(t *testing.T, path string, key []byte) {
	t.Helper()
	command := exec.Command(os.Args[0], "-test.run=^TestReopenSubprocess$", "-test.v")
	command.Env = append(os.Environ(), reopenHelperEnv+"=1", reopenPathEnv+"="+path)
	command.Stdin = bytes.NewReader(key)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatal("fresh-process restore reopen failed; child output omitted to avoid leaking test content")
	}
	if !bytes.Contains(output, []byte("fresh-process encrypted state recovery passed")) {
		t.Fatal("fresh process did not report its encrypted-state readback")
	}
	t.Log("fresh-process restart recovery passed for the closed encrypted backup copy")
}

func randomTestKey(t *testing.T) []byte {
	t.Helper()
	key := make([]byte, testKeyBytes)
	if _, err := rand.Read(key); err != nil {
		t.Fatal("generate synthetic in-memory test key failed")
	}
	return key
}

func wipe(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

func closeTestDB(t *testing.T, db *DB) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatal("close SQLCipher handle failed")
	}
}

func assertNoPlaintextMarkers(t *testing.T, roots []string, markers ...string) {
	t.Helper()
	seen := make(map[string]struct{})
	filesScanned := 0
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if _, duplicate := seen[path]; duplicate {
				return nil
			}
			seen[path] = struct{}{}
			for _, marker := range markers {
				if bytes.Contains([]byte(filepath.Base(path)), []byte(marker)) {
					return fmt.Errorf("synthetic plaintext marker found in a managed test filename")
				}
			}
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			filesScanned++
			for _, marker := range markers {
				if bytes.Contains(content, []byte(marker)) {
					return fmt.Errorf("synthetic plaintext marker found in managed test file %s", filepath.Base(path))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal("scan managed database, WAL, journal, temp, and backup files failed")
		}
	}
	if filesScanned == 0 {
		t.Fatal("plaintext scan inspected no files")
	}
	t.Logf("plaintext scan passed: files=%d markers=%d", filesScanned, len(markers))
}

func fileSHA256(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("read encrypted test file for digest failed")
	}
	digest := sha256.Sum256(content)
	wipe(content)
	return hex.EncodeToString(digest[:])
}

func snapshotSQLiteFiles(t *testing.T, databasePath string) map[string]string {
	t.Helper()
	paths := []string{databasePath, databasePath + "-wal", databasePath + "-shm", databasePath + "-journal"}
	snapshot := make(map[string]string, len(paths))
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatalf("stat SQLite file %q before wrong-key attempt: %v", filepath.Base(path), err)
		}
		snapshot[path] = fileSHA256(t, path)
	}
	if _, exists := snapshot[databasePath]; !exists {
		t.Fatalf("snapshotSQLiteFiles(%q) did not include the main database", filepath.Base(databasePath))
	}
	return snapshot
}

func assertSQLiteFilesUnchanged(t *testing.T, databasePath string, before map[string]string) {
	t.Helper()
	after := snapshotSQLiteFiles(t, databasePath)
	if len(after) != len(before) {
		t.Fatalf("failed Open(%q, wrongKey) left %d SQLite file/sidecar(s), want original set of %d", filepath.Base(databasePath), len(after), len(before))
	}
	for path, wantHash := range before {
		gotHash, exists := after[path]
		if !exists || gotHash != wantHash {
			t.Fatalf("failed Open(%q, wrongKey) changed or removed SQLite file %q", filepath.Base(databasePath), filepath.Base(path))
		}
	}
}

func copyFile(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(output, input); err != nil {
		output.Close()
		return err
	}
	return output.Close()
}
