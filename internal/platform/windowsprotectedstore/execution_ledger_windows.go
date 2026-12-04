//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowscredentialstore"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

const (
	executionLedgerDirectoryName = "execution-ledger"
	executionLedgerDatabaseName  = "execution.db"
	executionLedgerKeyName       = "execution-key.dpapi"
	executionLedgerEnvelopeMagic = "BHGEK01\x00"
)

var (
	ErrLegacyExecutionLedger = errors.New("legacy execution ledger requires an explicit protected migration")
	ErrPlaintextExecutionDB  = errors.New("product execution ledger is plaintext; BHG refused to open it")
)

// ExecutionLedgerConfig identifies the fixed service-owned ledger locations.
// The owner SID is used only as DPAPI entropy; LocalService remains the key
// owner, and the data-root ACL remains the same-user process boundary.
type ExecutionLedgerConfig struct {
	OwnerSID   string
	DataRoot   string
	MarkerRoot string
}

// OpenExecutionLedger opens the packaged service's SQLCipher execution ledger.
// A fresh directory is created only when no legacy ledger exists. Partial or
// plaintext state is preserved and rejected for explicit recovery.
func OpenExecutionLedger(ctx context.Context, config ExecutionLedgerConfig) (_ *execution.Ledger, returnErr error) {
	if ctx == nil {
		return nil, windowscredentialstore.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := requireLocalServiceIdentity(); err != nil {
		return nil, err
	}
	root, err := validateDataRoot(config.DataRoot)
	if err != nil {
		return nil, err
	}
	markerRoot, err := validateDataRoot(config.MarkerRoot)
	if err != nil {
		return nil, fmt.Errorf("validate execution ledger rollback marker root: %w", err)
	}
	if err := rejectLegacyExecutionLedger(root); err != nil {
		return nil, err
	}

	ledgerDirectory := filepath.Join(root, executionLedgerDirectoryName)
	if _, err := os.Lstat(ledgerDirectory); errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(ledgerDirectory, 0o700); err != nil {
			return nil, fmt.Errorf("create service-owned execution ledger directory without replacement: %w", err)
		}
		if err := ensureNormalDirectory(ledgerDirectory); err != nil {
			return nil, err
		}
		return createExecutionLedger(ctx, config.OwnerSID, ledgerDirectory, markerRoot)
	} else if err != nil {
		return nil, fmt.Errorf("inspect service-owned execution ledger directory: %w", err)
	}
	if err := ensureNormalDirectory(ledgerDirectory); err != nil {
		return nil, err
	}
	if err := validateExecutionLedgerDirectoryContents(ledgerDirectory); err != nil {
		return nil, err
	}
	return openExistingExecutionLedger(ctx, config.OwnerSID, ledgerDirectory, markerRoot)
}

func rejectLegacyExecutionLedger(dataRoot string) error {
	legacyNames := []string{
		executionLedgerDatabaseName,
		executionLedgerDatabaseName + "-wal",
		executionLedgerDatabaseName + "-shm",
		executionLedgerDatabaseName + "-journal",
		executionLedgerDatabaseName + ".lock",
	}
	for _, name := range legacyNames {
		path := filepath.Join(dataRoot, name)
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("%w: found legacy file %q; BHG left it unchanged", ErrLegacyExecutionLedger, name)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect legacy execution ledger path %q: %w", name, err)
		}
	}
	return nil
}

func createExecutionLedger(ctx context.Context, ownerSID, ledgerDirectory, markerRoot string) (_ *execution.Ledger, returnErr error) {
	key := make([]byte, sqlcipher.RequiredKeyBytes)
	defer wipe(key)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate service-owned execution ledger key: %w", err)
	}
	protectedKey, err := windowscredentialstore.New().ProtectForOwner(ctx, ownerSID, key)
	if err != nil {
		return nil, fmt.Errorf("protect execution ledger key for the configured owner: %w", err)
	}
	defer wipe(protectedKey)
	keyPath := filepath.Join(ledgerDirectory, executionLedgerKeyName)
	if err := writeKeyEnvelopeWithMagic(keyPath, executionLedgerEnvelopeMagic, protectedKey); err != nil {
		return nil, fmt.Errorf("persist protected execution ledger key without replacement: %w", err)
	}
	ledger, err := openExecutionLedgerWithKey(ctx, filepath.Join(ledgerDirectory, executionLedgerDatabaseName), markerRoot, key, true)
	if err != nil {
		return nil, err
	}
	if err := validateExecutionLedgerDirectoryContents(ledgerDirectory); err != nil {
		return nil, errors.Join(fmt.Errorf("validate new protected execution ledger files: %w", err), ledger.Close())
	}
	return ledger, nil
}

func openExistingExecutionLedger(ctx context.Context, ownerSID, ledgerDirectory, markerRoot string) (*execution.Ledger, error) {
	keyPath := filepath.Join(ledgerDirectory, executionLedgerKeyName)
	protectedKey, err := readKeyEnvelopeWithMagic(keyPath, executionLedgerEnvelopeMagic)
	if err != nil {
		return nil, fmt.Errorf("read protected execution ledger key: %w", err)
	}
	defer wipe(protectedKey)
	key, err := windowscredentialstore.New().UnprotectForOwner(ctx, ownerSID, protectedKey)
	if err != nil {
		return nil, fmt.Errorf("unlock protected execution ledger key: %w", err)
	}
	defer wipe(key)
	return openExecutionLedgerWithKey(ctx, filepath.Join(ledgerDirectory, executionLedgerDatabaseName), markerRoot, key, false)
}

func openExecutionLedgerWithKey(ctx context.Context, databasePath, markerRoot string, key []byte, create bool) (*execution.Ledger, error) {
	if ctx == nil {
		return nil, windowscredentialstore.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !create {
		if err := rejectPlaintextSQLiteHeader(databasePath); err != nil {
			return nil, err
		}
	}
	var (
		connector *sqlcipher.Connector
		err       error
	)
	if create {
		connector, err = sqlcipher.NewConnector(databasePath, key)
	} else {
		connector, err = sqlcipher.OpenExistingConnector(databasePath, key)
	}
	if err != nil {
		return nil, fmt.Errorf("configure SQLCipher execution ledger connector: %w", err)
	}
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRootConnector(databasePath, markerRoot, connector)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open protected SQLCipher execution ledger: %w", err), connector.Close())
	}
	return ledger, nil
}

func validateExecutionLedgerDirectoryContents(directory string) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return fmt.Errorf("read protected execution ledger inventory: %w", err)
	}
	allowed := map[string]bool{
		executionLedgerDatabaseName:              true,
		executionLedgerKeyName:                   true,
		executionLedgerDatabaseName + "-wal":     true,
		executionLedgerDatabaseName + "-shm":     true,
		executionLedgerDatabaseName + "-journal": true,
		executionLedgerDatabaseName + ".lock":    true,
	}
	required := map[string]bool{
		executionLedgerDatabaseName: true,
		executionLedgerKeyName:      true,
	}
	for _, entry := range entries {
		name := entry.Name()
		if !allowed[name] {
			return fmt.Errorf("%w: unexpected execution ledger entry %q", ErrPartialState, name)
		}
		path := filepath.Join(directory, name)
		if err := verifyRegularSingleLink(
			path,
			name != executionLedgerDatabaseName && name != executionLedgerKeyName,
		); err != nil {
			return err
		}
		delete(required, name)
	}
	if len(required) != 0 {
		missing := make([]string, 0, len(required))
		for name := range required {
			missing = append(missing, name)
		}
		sort.Strings(missing)
		return fmt.Errorf("%w: protected execution ledger files are missing: %v", ErrPartialState, missing)
	}
	return rejectPlaintextSQLiteHeader(filepath.Join(directory, executionLedgerDatabaseName))
}

func rejectPlaintextSQLiteHeader(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open protected execution ledger header: %w", err)
	}
	defer file.Close()
	header := make([]byte, len("SQLite format 3\x00"))
	if _, err := io.ReadFull(file, header); err != nil {
		return fmt.Errorf("read protected execution ledger header: %w", err)
	}
	if bytes.Equal(header, []byte("SQLite format 3\x00")) {
		return ErrPlaintextExecutionDB
	}
	return nil
}
