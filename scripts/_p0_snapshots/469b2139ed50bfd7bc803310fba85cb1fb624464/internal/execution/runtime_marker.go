package execution

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const runtimeMarkerVersion = 1

type executionRuntimeMarker struct {
	Version          int    `json:"version"`
	LedgerPathSHA256 string `json:"ledger_path_sha256"`
	LastStartupEpoch int64  `json:"last_startup_epoch"`
}

// runtimeMarkerPath keeps the rollback high-water mark outside the database
// directory, so restoring only the SQLite files cannot silently restore the
// marker along with them.
func runtimeMarkerPath(ledgerPath string) (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find user config directory: %w", err)
	}
	if strings.TrimSpace(configDir) == "" {
		return "", errors.New("user config directory is empty")
	}
	markerDir := filepath.Join(configDir, "BHG", "execution-runtime")
	if err := os.MkdirAll(markerDir, 0o700); err != nil {
		return "", fmt.Errorf("create execution runtime marker directory: %w", err)
	}
	pathDigest := executionLedgerPathDigest(ledgerPath)
	return filepath.Join(markerDir, pathDigest+".json"), nil
}

func executionLedgerPathDigest(ledgerPath string) string {
	canonicalPath := filepath.Clean(ledgerPath)
	if runtime.GOOS == "windows" {
		canonicalPath = strings.ToLower(canonicalPath)
	}
	digest := sha256.Sum256([]byte(canonicalPath))
	return hex.EncodeToString(digest[:])
}

// runtimeRestoreReason returns a fail-closed reason when the SQLite startup
// epoch cannot be reconciled with the independently stored high-water mark.
func runtimeRestoreReason(markerPath, ledgerPath string, startupEpoch int64, fresh bool) (string, error) {
	markerBytes, err := os.ReadFile(markerPath)
	if errors.Is(err, os.ErrNotExist) {
		if fresh {
			return "", nil
		}
		return "runtime marker missing; restore state cannot be established", nil
	}
	if err != nil {
		return "", fmt.Errorf("read execution runtime marker: %w", err)
	}
	var marker executionRuntimeMarker
	decoder := json.NewDecoder(bytes.NewReader(markerBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&marker); err != nil {
		return "runtime marker is invalid; restore state cannot be established", nil
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return "runtime marker is invalid; restore state cannot be established", nil
	}
	if marker.Version != runtimeMarkerVersion || marker.LedgerPathSHA256 != executionLedgerPathDigest(ledgerPath) || marker.LastStartupEpoch < 0 {
		return "runtime marker identity is invalid; restore state cannot be established", nil
	}
	if fresh {
		return "runtime marker exists for a newly initialized ledger", nil
	}
	if marker.LastStartupEpoch != startupEpoch {
		return "database startup epoch differs from runtime high-water mark", nil
	}
	return "", nil
}

func writeRuntimeMarker(markerPath, ledgerPath string, startupEpoch int64) error {
	if startupEpoch < 0 {
		return errors.New("execution startup epoch is negative")
	}
	markerDir := filepath.Dir(markerPath)
	if err := os.MkdirAll(markerDir, 0o700); err != nil {
		return fmt.Errorf("create runtime marker directory: %w", err)
	}
	markerBytes, err := json.Marshal(executionRuntimeMarker{
		Version:          runtimeMarkerVersion,
		LedgerPathSHA256: executionLedgerPathDigest(ledgerPath),
		LastStartupEpoch: startupEpoch,
	})
	if err != nil {
		return fmt.Errorf("encode runtime marker: %w", err)
	}
	markerBytes = append(markerBytes, '\n')
	temporaryFile, err := os.CreateTemp(markerDir, ".execution-runtime-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary runtime marker: %w", err)
	}
	temporaryPath := temporaryFile.Name()
	defer func() { _ = os.Remove(temporaryPath) }()
	if err := temporaryFile.Chmod(0o600); err != nil {
		_ = temporaryFile.Close()
		return fmt.Errorf("restrict runtime marker permissions: %w", err)
	}
	if _, err := temporaryFile.Write(markerBytes); err != nil {
		_ = temporaryFile.Close()
		return fmt.Errorf("write runtime marker: %w", err)
	}
	if err := temporaryFile.Sync(); err != nil {
		_ = temporaryFile.Close()
		return fmt.Errorf("flush runtime marker: %w", err)
	}
	if err := temporaryFile.Close(); err != nil {
		return fmt.Errorf("close runtime marker: %w", err)
	}
	if err := os.Rename(temporaryPath, markerPath); err != nil {
		return fmt.Errorf("replace runtime marker: %w", err)
	}
	return nil
}
