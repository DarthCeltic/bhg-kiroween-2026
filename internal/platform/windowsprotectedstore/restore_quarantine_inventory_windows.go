//go:build windows

package windowsprotectedstore

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	restoreCandidatePrefix = "restore-"
	restoreStagePrefix     = ".bhg-restore-pending-"
)

var (
	ErrBackupInventoryLimit = errors.New("protected local backup inventory exceeds its bounded limit")
	ErrUnsafePath           = errors.New("protected personal store path is unsafe")
	ErrPartialState         = errors.New("protected personal store is incomplete; BHG refused to replace it")
)

func validateRestoreQuarantineInventory(directory string) error {
	return validateRestoreQuarantineInventoryForDiscard(directory, nil)
}

// validateRestoreQuarantineStateInventory ensures that every persisted
// quarantine file is represented by the durable exchange pointer. Import
// staging files and fully published files left before candidate registration
// are not authoritative candidates; keep the inventory unavailable until an
// explicit recovery path handles them.
func validateRestoreQuarantineStateInventory(directory string, state restoreExchangeState) error {
	if err := validateRestoreExchangeState(state); err != nil {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	if _, err := os.Lstat(directory); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return errors.Join(ErrUnsafePath, err)
	}
	if err := validateRestoreQuarantineInventory(directory); err != nil {
		return err
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return fmt.Errorf("read protected restore quarantine state inventory: %w", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, restoreStagePrefix) {
			return fmt.Errorf("%w: restore quarantine contains an unfinished import stage", ErrPartialState)
		}
		if !strings.HasPrefix(name, restoreCandidatePrefix) {
			return fmt.Errorf("%w: restore quarantine contains an unrecognized entry", ErrUnsafePath)
		}
		suffix := ".db"
		if strings.HasSuffix(name, restoreExchangeCandidateKeySuffix) {
			suffix = restoreExchangeCandidateKeySuffix
		}
		candidateID := strings.TrimSuffix(strings.TrimPrefix(name, restoreCandidatePrefix), suffix)
		if _, registered := state.CandidateGeneration[candidateID]; !registered {
			return fmt.Errorf("%w: restore quarantine file has no registered candidate", ErrPartialState)
		}
	}
	return nil
}

// validateRestoreQuarantineInventoryForDiscard allows only the expected
// candidate files from a durable discard intent to be absent or already
// removed. Every remaining entry is still checked for path type, size, name,
// uniqueness, and candidate/stage consistency.
func validateRestoreQuarantineInventoryForDiscard(directory string, discard *restoreCandidateDiscardIntent) error {
	if err := verifyRestoreJournalDirectory(directory); err != nil {
		return errors.Join(ErrUnsafePath, err)
	}
	root, err := os.Open(directory)
	if err != nil {
		return fmt.Errorf("open protected restore quarantine inventory: %w", err)
	}
	entries, readErr := root.ReadDir(maxRestoreExchangeCandidates*2 + 1)
	closeErr := root.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return errors.Join(fmt.Errorf("read protected restore quarantine inventory: %w", readErr), closeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close protected restore quarantine inventory: %w", closeErr)
	}
	if len(entries) > maxRestoreExchangeCandidates*2 {
		return ErrBackupInventoryLimit
	}
	seen := make(map[string]map[string]bool)
	var inventoryBytes int64
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: restore quarantine contains a directory or reparse entry", ErrUnsafePath)
		}
		name := entry.Name()
		prefix := restoreCandidatePrefix
		state := "candidate-db"
		suffix := ".db"
		if strings.HasPrefix(name, restoreStagePrefix) {
			prefix = restoreStagePrefix
			state = "stage-db"
		} else if !strings.HasPrefix(name, restoreCandidatePrefix) {
			return fmt.Errorf("%w: restore quarantine contains an unknown entry", ErrUnsafePath)
		}
		if strings.HasSuffix(name, restoreExchangeCandidateKeySuffix) {
			suffix = restoreExchangeCandidateKeySuffix
			if strings.HasPrefix(name, restoreStagePrefix) {
				state = "stage-key"
			} else {
				state = "candidate-key"
			}
		}
		id := strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix)
		if !strings.HasSuffix(name, suffix) || !restoreBackupIDPattern.MatchString(id) {
			return fmt.Errorf("%w: restore quarantine entry name is invalid", ErrUnsafePath)
		}
		if seen[id] == nil {
			seen[id] = make(map[string]bool)
			if len(seen) > maxRestoreExchangeCandidates {
				return ErrBackupInventoryLimit
			}
		}
		if seen[id][state] {
			return fmt.Errorf("%w: restore quarantine contains duplicate candidate state", ErrPartialState)
		}
		seen[id][state] = true
		path := filepath.Join(directory, name)
		if err := verifyRestoreJournalPath(path, false); err != nil {
			return errors.Join(ErrUnsafePath, err)
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return errors.Join(ErrUnsafePath, err)
		}
		size := info.Size()
		limit := int64(maxRestoreExchangeFileBytes)
		if strings.HasSuffix(name, restoreExchangeCandidateKeySuffix) {
			limit = int64(restoreExchangeKeyEnvelopeLimit)
		}
		if size < 0 || size > limit {
			return ErrBackupInventoryLimit
		}
		if discard != nil && id == discard.CandidateID {
			switch state {
			case "candidate-db":
				digest, actualSize, err := hashRestoreExchangeFile(path, maxRestoreExchangeFileBytes)
				if err != nil || digest != discard.QuarantineDatabaseSHA256 || actualSize != discard.QuarantineDatabaseBytes {
					return errors.Join(ErrRestoreDigestMismatch, err)
				}
			case "candidate-key":
				if !discard.QuarantineKeyPresent {
					return ErrRestoreExchangeStateInvalid
				}
				digest, actualSize, err := hashRestoreExchangeFile(path, restoreExchangeKeyEnvelopeLimit)
				if err != nil || digest != discard.QuarantineKeySHA256 || actualSize != discard.QuarantineKeyBytes {
					return errors.Join(ErrRestoreDigestMismatch, err)
				}
			default:
				return ErrRestoreExchangeStateInvalid
			}
		}
		inventoryBytes += size
		if inventoryBytes > maxRestoreQuarantineInventorySize {
			return ErrBackupInventoryLimit
		}
	}
	for id, states := range seen {
		// A durable discard may have removed the database before the key. The
		// intent binds both exact entries, so this one temporary mismatch is
		// safe to resume. Staged entries for the target remain prohibited.
		targetDiscard := discard != nil && id == discard.CandidateID
		if targetDiscard && (states["stage-db"] || states["stage-key"]) {
			return fmt.Errorf("%w: restore discard target also has staged state", ErrPartialState)
		}
		if states["candidate-db"] && (states["stage-db"] || states["stage-key"]) ||
			states["candidate-key"] && (states["stage-db"] || states["stage-key"]) ||
			states["stage-key"] && !states["stage-db"] ||
			states["candidate-key"] && !states["candidate-db"] && !targetDiscard {
			return fmt.Errorf("%w: restore quarantine contains both staged and published state", ErrPartialState)
		}
	}
	return nil
}
