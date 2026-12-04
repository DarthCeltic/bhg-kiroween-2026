//go:build windows && cgo && bhg_sqlcipher

package sqlcipher

/*
#cgo CFLAGS: -DSQLITE_HAS_CODEC
#include <sqlite3.h>

static sqlite3_backup *bhg_backup_start(sqlite3 *destination, sqlite3 *source) {
	return sqlite3_backup_init(destination, "main", source, "main");
}

static int bhg_backup_step(sqlite3_backup *backup, int pages) {
	return sqlite3_backup_step(backup, pages);
}

static int bhg_backup_page_count(sqlite3_backup *backup) {
	return sqlite3_backup_pagecount(backup);
}

static int bhg_backup_finish(sqlite3_backup *backup) {
	return sqlite3_backup_finish(backup);
}
*/
import "C"

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

var (
	ErrSnapshotPath   = errors.New("SQLCipher snapshot path is invalid")
	ErrSnapshotExists = errors.New("SQLCipher snapshot destination already exists")
	ErrSnapshotLimit  = errors.New("SQLCipher snapshot exceeds its configured byte limit")
)

// WriteEncryptedSnapshot creates a transactionally consistent encrypted SQLCipher
// snapshot with sqlite3_backup. It writes a verified adjacent staging file and
// publishes it without replacement. This candidate API does not add a backup
// inventory, deletion checkpoint, recovery key, or product restore workflow.
func (connector *Connector) WriteEncryptedSnapshot(ctx context.Context, destinationPath string) (resultErr error) {
	return connector.writeEncryptedSnapshot(ctx, "", destinationPath, 0)
}

// WriteEncryptedSnapshotInSameDirectoryWithLimit writes a bounded snapshot
// beside its source database. It retains the writer's same-directory path
// checks, no-replacement publication, integrity readback, and size cap.
func (connector *Connector) WriteEncryptedSnapshotInSameDirectoryWithLimit(
	ctx context.Context,
	destinationPath string,
	maxBytes int64,
) error {
	if maxBytes <= 0 {
		return ErrSnapshotLimit
	}
	return connector.writeEncryptedSnapshot(ctx, "", destinationPath, maxBytes)
}

// WriteEncryptedSnapshotInChildDirectory writes a snapshot into one normal
// direct child directory of the source database directory. The caller owns
// validating that fixed child directory as part of its storage boundary.
func (connector *Connector) WriteEncryptedSnapshotInChildDirectory(
	ctx context.Context,
	destinationDirectory string,
	destinationPath string,
) error {
	return connector.writeEncryptedSnapshot(ctx, destinationDirectory, destinationPath, 0)
}

// WriteEncryptedSnapshotInChildDirectoryWithLimit is the bounded variant used
// by the protected-store backup candidate. It refuses to publish a snapshot
// larger than maxBytes and cleans only its own incomplete staging file.
func (connector *Connector) WriteEncryptedSnapshotInChildDirectoryWithLimit(
	ctx context.Context,
	destinationDirectory string,
	destinationPath string,
	maxBytes int64,
) error {
	if maxBytes <= 0 {
		return ErrSnapshotLimit
	}
	return connector.writeEncryptedSnapshot(ctx, destinationDirectory, destinationPath, maxBytes)
}

// WriteEncryptedSnapshotInDirectoryWithLimit is the explicit directory-named
// alias used by the protected portable-export workflow. It preserves the same
// direct-child path checks and no-replacement publication guarantees.
func (connector *Connector) WriteEncryptedSnapshotInDirectoryWithLimit(
	ctx context.Context,
	destinationDirectory string,
	destinationPath string,
	maxBytes int64,
) error {
	return connector.WriteEncryptedSnapshotInChildDirectoryWithLimit(ctx, destinationDirectory, destinationPath, maxBytes)
}

// OpenEncryptedSnapshot opens an existing snapshot with this connector's key.
// It never creates a file. Callers must still run integrity and application
// schema checks before treating the snapshot as usable.
func (connector *Connector) OpenEncryptedSnapshot(snapshotPath string) (*Connector, error) {
	if connector == nil || snapshotPath == "" || strings.IndexByte(snapshotPath, 0) >= 0 ||
		!filepath.IsAbs(snapshotPath) || filepath.Clean(snapshotPath) != snapshotPath {
		return nil, ErrSnapshotPath
	}
	connector.mu.Lock()
	if connector.closed || len(connector.key) != RequiredKeyBytes {
		connector.mu.Unlock()
		return nil, ErrConnectorClosed
	}
	sourcePath, err := filepath.Abs(connector.path)
	if err != nil {
		connector.mu.Unlock()
		return nil, fmt.Errorf("resolve SQLCipher source path for snapshot readback: %w", err)
	}
	key := append([]byte(nil), connector.key...)
	connector.mu.Unlock()
	defer wipeKey(key)

	if strings.EqualFold(sourcePath, snapshotPath) {
		return nil, ErrSnapshotPath
	}
	sourceDirectory := filepath.Dir(sourcePath)
	snapshotDirectory := filepath.Dir(snapshotPath)
	if !strings.EqualFold(snapshotDirectory, sourceDirectory) &&
		!strings.EqualFold(filepath.Dir(snapshotDirectory), sourceDirectory) {
		return nil, ErrSnapshotPath
	}
	if err := requireNormalSnapshotDirectory(sourceDirectory); err != nil {
		return nil, err
	}
	if err := requireNormalSnapshotDirectory(snapshotDirectory); err != nil {
		return nil, err
	}
	return OpenReadOnlyConnector(snapshotPath, key)
}

func (connector *Connector) writeEncryptedSnapshot(
	ctx context.Context,
	destinationDirectory string,
	destinationPath string,
	maxBytes int64,
) (resultErr error) {
	if connector == nil || ctx == nil {
		return errors.New("SQLCipher connector and snapshot context are required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	connector.mu.Lock()
	defer connector.mu.Unlock()
	if connector.closed || len(connector.key) != RequiredKeyBytes {
		return ErrConnectorClosed
	}
	sourcePath, err := filepath.Abs(connector.path)
	if err != nil {
		return fmt.Errorf("resolve SQLCipher source path: %w", err)
	}
	if destinationPath == "" || strings.IndexByte(destinationPath, 0) >= 0 || !filepath.IsAbs(destinationPath) || filepath.Clean(destinationPath) != destinationPath {
		return ErrSnapshotPath
	}
	destinationPath = filepath.Clean(destinationPath)
	sourceDirectory := filepath.Dir(sourcePath)
	targetDirectory := filepath.Dir(destinationPath)
	if strings.EqualFold(sourcePath, destinationPath) {
		return ErrSnapshotPath
	}
	if destinationDirectory == "" {
		if !strings.EqualFold(sourceDirectory, targetDirectory) {
			return ErrSnapshotPath
		}
	} else {
		if strings.TrimSpace(destinationDirectory) != destinationDirectory || !filepath.IsAbs(destinationDirectory) ||
			filepath.Clean(destinationDirectory) != destinationDirectory ||
			!strings.EqualFold(targetDirectory, destinationDirectory) ||
			!strings.EqualFold(filepath.Dir(destinationDirectory), sourceDirectory) ||
			filepath.Base(destinationDirectory) == "." || filepath.Base(destinationDirectory) == ".." {
			return ErrSnapshotPath
		}
		if err := requireNormalSnapshotDirectory(destinationDirectory); err != nil {
			return err
		}
	}
	if err := requireNormalSnapshotDirectory(sourceDirectory); err != nil {
		return err
	}
	if _, err := os.Lstat(destinationPath); err == nil {
		return ErrSnapshotExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect SQLCipher snapshot destination: %w", err)
	}

	staging, err := os.CreateTemp(targetDirectory, ".bhg-sqlcipher-snapshot-")
	if err != nil {
		return fmt.Errorf("create SQLCipher snapshot staging file: %w", err)
	}
	stagingPath := staging.Name()
	if err := staging.Close(); err != nil {
		_ = os.Remove(stagingPath)
		return fmt.Errorf("close SQLCipher snapshot staging file: %w", err)
	}
	published := false
	defer func() {
		if !published {
			if cleanupErr := os.Remove(stagingPath); cleanupErr != nil && !errors.Is(cleanupErr, os.ErrNotExist) {
				resultErr = errors.Join(resultErr, fmt.Errorf("remove incomplete SQLCipher snapshot staging file: %w", cleanupErr))
			}
		}
	}()

	source, err := openSQLCipherConnection(sourcePath, connector.key, false, connector.readOnly)
	if err != nil {
		return fmt.Errorf("open SQLCipher source for consistent backup: %w", err)
	}
	destination, err := openSQLCipherConnection(stagingPath, connector.key, false, false)
	if err != nil {
		return errors.Join(fmt.Errorf("open encrypted SQLCipher snapshot staging database: %w", err), source.Close())
	}
	backupErr := source.backupTo(ctx, destination, maxBytes)
	if backupErr == nil {
		backupErr = setSnapshotJournalMode(ctx, destination)
	}
	destinationCloseErr := destination.Close()
	sourceCloseErr := source.Close()
	if err := errors.Join(backupErr, destinationCloseErr, sourceCloseErr); err != nil {
		return err
	}
	if maxBytes > 0 {
		info, err := os.Stat(stagingPath)
		if err != nil {
			return fmt.Errorf("inspect bounded SQLCipher snapshot staging file: %w", err)
		}
		if info.Size() > maxBytes {
			return ErrSnapshotLimit
		}
	}

	verification, err := openSQLCipherConnection(stagingPath, connector.key, false, true)
	if err != nil {
		return fmt.Errorf("reopen SQLCipher snapshot for integrity verification: %w", err)
	}
	verifyErr := verifySnapshotIntegrity(ctx, verification)
	closeErr := verification.Close()
	if err := errors.Join(verifyErr, closeErr); err != nil {
		return err
	}
	if err := syncSnapshotFile(stagingPath); err != nil {
		return err
	}
	stagingPointer, err := windows.UTF16PtrFromString(stagingPath)
	if err != nil {
		return fmt.Errorf("encode SQLCipher snapshot staging path: %w", ErrSnapshotPath)
	}
	destinationPointer, err := windows.UTF16PtrFromString(destinationPath)
	if err != nil {
		return fmt.Errorf("encode SQLCipher snapshot destination path: %w", ErrSnapshotPath)
	}
	if err := windows.MoveFileEx(stagingPointer, destinationPointer, windows.MOVEFILE_WRITE_THROUGH); err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_FILE_EXISTS) {
			return ErrSnapshotExists
		}
		return fmt.Errorf("publish verified SQLCipher snapshot without replacement: %w", err)
	}
	published = true
	return nil
}

func setSnapshotJournalMode(ctx context.Context, connection *sqlCipherConnection) error {
	if ctx == nil || connection == nil {
		return errors.New("SQLCipher snapshot journal-mode context and connection are required")
	}
	rows, err := connection.QueryContext(ctx, "PRAGMA journal_mode=DELETE", nil)
	if err != nil {
		return fmt.Errorf("set SQLCipher snapshot rollback-journal mode: %w", err)
	}
	columns := rows.Columns()
	if len(columns) != 1 {
		return errors.Join(errors.New("SQLCipher snapshot journal-mode result had an unexpected shape"), rows.Close())
	}
	values := make([]driver.Value, 1)
	if err := rows.Next(values); err != nil {
		return errors.Join(fmt.Errorf("read SQLCipher snapshot journal mode: %w", err), rows.Close())
	}
	mode, ok := values[0].(string)
	if !ok || !strings.EqualFold(mode, "delete") {
		return errors.Join(fmt.Errorf("SQLCipher snapshot journal mode is %q, want delete", mode), rows.Close())
	}
	if err := rows.Next(values); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("SQLCipher snapshot journal-mode result had multiple rows")
		}
		return errors.Join(fmt.Errorf("verify SQLCipher snapshot journal mode: %w", err), rows.Close())
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close SQLCipher snapshot journal-mode result: %w", err)
	}
	return nil
}

func (source *sqlCipherConnection) backupTo(ctx context.Context, destination *sqlCipherConnection, maxBytes int64) error {
	if source == nil || destination == nil || source == destination || ctx == nil {
		return errors.New("SQLCipher backup requires distinct source and destination connections")
	}
	var pageSize int64
	if maxBytes > 0 {
		var err error
		pageSize, err = sqlCipherPageSize(ctx, source)
		if err != nil {
			return err
		}
	}
	source.mu.Lock()
	defer source.mu.Unlock()
	destination.mu.Lock()
	defer destination.mu.Unlock()
	if err := source.ensureUsableLocked(); err != nil {
		return fmt.Errorf("SQLCipher snapshot source is unavailable: %w", err)
	}
	if err := destination.ensureUsableLocked(); err != nil {
		return fmt.Errorf("SQLCipher snapshot destination is unavailable: %w", err)
	}
	if source.inTx || destination.inTx {
		return errors.New("SQLCipher snapshot requires connections without active transactions")
	}
	backup := C.bhg_backup_start(destination.handle, source.handle)
	if backup == nil {
		return fmt.Errorf("initialize SQLCipher online backup: %w", sqliteErrorForHandle("initialize backup", destination.handle, int(C.sqlite3_errcode(destination.handle))))
	}
	finished := false
	finish := func() error {
		if finished {
			return nil
		}
		finished = true
		code := int(C.bhg_backup_finish(backup))
		if code != int(C.SQLITE_OK) {
			return sqliteErrorForHandle("finish online backup", destination.handle, code)
		}
		return nil
	}
	defer func() { _ = finish() }()

	for {
		if err := ctx.Err(); err != nil {
			return errors.Join(err, finish())
		}
		if maxBytes > 0 && int64(C.bhg_backup_page_count(backup))*pageSize > maxBytes {
			return errors.Join(ErrSnapshotLimit, finish())
		}
		pagesPerStep := C.int(-1)
		if maxBytes > 0 {
			pagesPerStep = 1
		}
		code := int(C.bhg_backup_step(backup, pagesPerStep))
		if maxBytes > 0 && int64(C.bhg_backup_page_count(backup))*pageSize > maxBytes {
			return errors.Join(ErrSnapshotLimit, finish())
		}
		switch code {
		case int(C.SQLITE_DONE):
			return finish()
		case int(C.SQLITE_OK):
			continue
		case int(C.SQLITE_BUSY), int(C.SQLITE_LOCKED):
			timer := time.NewTimer(20 * time.Millisecond)
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					<-timer.C
				}
				return errors.Join(ctx.Err(), finish())
			case <-timer.C:
			}
		default:
			return errors.Join(sqliteErrorForHandle("step online backup", destination.handle, code), finish())
		}
	}
}

func sqlCipherPageSize(ctx context.Context, connection *sqlCipherConnection) (int64, error) {
	rows, err := connection.QueryContext(ctx, "PRAGMA page_size", nil)
	if err != nil {
		return 0, fmt.Errorf("read SQLCipher snapshot page size: %w", err)
	}
	columns := rows.Columns()
	if len(columns) != 1 {
		return 0, errors.Join(errors.New("SQLCipher page-size result had an unexpected shape"), rows.Close())
	}
	values := make([]driver.Value, 1)
	if err := rows.Next(values); err != nil {
		return 0, errors.Join(fmt.Errorf("read SQLCipher snapshot page size: %w", err), rows.Close())
	}
	pageSize, ok := values[0].(int64)
	if !ok {
		if text, textOK := values[0].(string); textOK {
			pageSize, err = strconv.ParseInt(text, 10, 64)
			ok = err == nil
		}
	}
	if !ok || pageSize <= 0 {
		return 0, errors.Join(fmt.Errorf("SQLCipher page size is invalid: got type %T, want a positive integer", values[0]), rows.Close())
	}
	if err := rows.Next(values); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("SQLCipher page-size result had multiple rows")
		}
		return 0, errors.Join(fmt.Errorf("verify SQLCipher snapshot page size: %w", err), rows.Close())
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("close SQLCipher snapshot page-size result: %w", err)
	}
	return pageSize, nil
}

func verifySnapshotIntegrity(ctx context.Context, connection *sqlCipherConnection) error {
	if ctx == nil {
		return errors.New("SQLCipher snapshot verification context is required")
	}
	rows, err := connection.QueryContext(ctx, "PRAGMA integrity_check", nil)
	if err != nil {
		return fmt.Errorf("run SQLCipher snapshot integrity check: %w", err)
	}
	columns := rows.Columns()
	if len(columns) != 1 {
		return errors.Join(errors.New("SQLCipher snapshot integrity check returned an unexpected result shape"), rows.Close())
	}
	count := 0
	for {
		values := make([]driver.Value, 1)
		err := rows.Next(values)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return errors.Join(fmt.Errorf("read SQLCipher snapshot integrity result: %w", err), rows.Close())
		}
		result, ok := values[0].(string)
		if !ok || result != "ok" {
			return errors.Join(errors.New("SQLCipher snapshot integrity check did not return ok"), rows.Close())
		}
		count++
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close SQLCipher snapshot integrity result: %w", err)
	}
	if count != 1 {
		return errors.New("SQLCipher snapshot integrity check returned no result")
	}
	return nil
}

func requireNormalSnapshotDirectory(path string) error {
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ErrSnapshotPath
	}
	attributes, err := windows.GetFileAttributes(pointer)
	if err != nil {
		return fmt.Errorf("inspect SQLCipher snapshot directory: %w", err)
	}
	if attributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return ErrSnapshotPath
	}
	return nil
}

func syncSnapshotFile(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("open SQLCipher snapshot for durable flush: %w", err)
	}
	if err := file.Sync(); err != nil {
		return errors.Join(fmt.Errorf("flush SQLCipher snapshot bytes: %w", err), file.Close())
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close flushed SQLCipher snapshot: %w", err)
	}
	return nil
}
