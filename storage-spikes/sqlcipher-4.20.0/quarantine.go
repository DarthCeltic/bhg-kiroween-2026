package sqlcipher

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxCandidateSnapshotBytes int64 = 64 << 20

// QuarantineSnapshot copies one encrypted SQLCipher online-backup snapshot to a fresh path
// beneath root, opens the copy read-only, and verifies the candidate
// privatepersonal schema. It is an isolated synthetic spike, not an archive
// importer, managed-backup feature, product restore path, or activation API.
func QuarantineSnapshot(root, sourcePath, quarantinePath string, key []byte) (report QuarantineReport, resultErr error) {
	report = QuarantineReport{
		State:                   "quarantined-unverified",
		RecoveryComplete:        false,
		DeletionCheckpointState: "unavailable",
		ActivationAllowed:       false,
		ActivationBlockers: []string{
			"authenticated versioned backup manifest is not implemented in this spike",
			"independent rollback-resistant deletion checkpoint is not qualified",
			"crash-safe Windows activation and owner approval are not implemented",
		},
	}
	_, source, destination, err := resolveQuarantinePaths(root, sourcePath, quarantinePath)
	if err != nil {
		return report, err
	}
	sourceInfo, err := os.Lstat(source)
	if err != nil {
		return report, fmt.Errorf("inspect encrypted snapshot: %w", err)
	}
	if !sourceInfo.Mode().IsRegular() || sourceInfo.Size() <= 0 || sourceInfo.Size() > maxCandidateSnapshotBytes {
		return report, fmt.Errorf("snapshot must be a nonempty regular file no larger than %d bytes", maxCandidateSnapshotBytes)
	}
	report.SourceSnapshotSHA256, err = copyCandidateSnapshot(source, destination, sourceInfo)
	if err != nil {
		return report, err
	}
	report.QuarantineSHA256, err = hashCandidateFile(destination)
	if err != nil {
		return report, fmt.Errorf("hash quarantine copy: %w", err)
	}
	if report.SourceSnapshotSHA256 != report.QuarantineSHA256 {
		return report, errors.New("quarantine copy digest differs from source snapshot")
	}
	database, err := OpenReadOnly(destination, key)
	if err != nil {
		return report, fmt.Errorf("open encrypted quarantine read-only: %w", err)
	}
	defer func() {
		if err := database.Close(); err != nil {
			report.State = "quarantined-unverified"
			resultErr = errors.Join(resultErr, fmt.Errorf("close read-only quarantine: %w", err))
		}
	}()
	issues, err := database.CountRows("PRAGMA cipher_integrity_check")
	if err != nil {
		return report, fmt.Errorf("check quarantined cipher integrity: %w", err)
	}
	if issues != 0 {
		return report, fmt.Errorf("quarantined cipher integrity returned %d issue row(s)", issues)
	}
	report.CipherIntegrityPassed = true
	report.ReadOnly = true
	report.SchemaVersion, err = database.Int("SELECT schema_version FROM bhg_private_personal_meta WHERE singleton = 1")
	if err != nil {
		return report, fmt.Errorf("read quarantined schema version: %w", err)
	}
	if report.SchemaVersion != 1 {
		return report, fmt.Errorf("unsupported privatepersonal schema version %d", report.SchemaVersion)
	}
	report.StoreID, err = database.Text("SELECT store_id FROM bhg_private_personal_meta WHERE singleton = 1")
	if err != nil {
		return report, fmt.Errorf("read quarantined store identity: %w", err)
	}
	if !validCandidateStoreID(report.StoreID) {
		return report, errors.New("quarantined store identity is malformed")
	}
	report.Revision, err = database.Int("SELECT revision FROM bhg_private_personal_meta WHERE singleton = 1")
	if err != nil || report.Revision < 0 {
		return report, fmt.Errorf("read quarantined store revision: %w", err)
	}
	report.GmailSourceCount, err = database.Int("SELECT count(*) FROM bhg_private_personal_gmail_sources")
	if err != nil || report.GmailSourceCount < 0 {
		return report, fmt.Errorf("read quarantined Gmail source count: %w", err)
	}
	report.ContinuityItemCount, err = database.Int("SELECT count(*) FROM bhg_private_personal_continuity")
	if err != nil || report.ContinuityItemCount < 0 {
		return report, fmt.Errorf("read quarantined Continuity item count: %w", err)
	}
	report.State = "verified-quarantined"
	return report, nil
}

func resolveQuarantinePaths(root, sourcePath, quarantinePath string) (string, string, string, error) {
	if root == "" || sourcePath == "" || quarantinePath == "" {
		return "", "", "", errors.New("quarantine root, source, and destination are required")
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve quarantine root: %w", err)
	}
	rootReal, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve quarantine root links: %w", err)
	}
	rootInfo, err := os.Lstat(rootReal)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return "", "", "", errors.New("quarantine root must be an existing real directory")
	}
	sourceAbs, err := filepath.Abs(sourcePath)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve source snapshot: %w", err)
	}
	sourceInfo, err := os.Lstat(sourceAbs)
	if err != nil || sourceInfo.Mode()&os.ModeSymlink != 0 {
		return "", "", "", errors.New("source snapshot must be an existing non-symlink file")
	}
	sourceReal, err := filepath.EvalSymlinks(sourceAbs)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve source snapshot links: %w", err)
	}
	destinationAbs, err := filepath.Abs(quarantinePath)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve quarantine destination: %w", err)
	}
	parentReal, err := filepath.EvalSymlinks(filepath.Dir(destinationAbs))
	if err != nil {
		return "", "", "", fmt.Errorf("resolve quarantine destination parent: %w", err)
	}
	destination := filepath.Join(parentReal, filepath.Base(destinationAbs))
	if !candidateChildPath(rootReal, sourceReal) || !candidateChildPath(rootReal, destination) {
		return "", "", "", errors.New("source and quarantine destination must be strict descendants of the supplied root")
	}
	if strings.EqualFold(filepath.Clean(sourceReal), filepath.Clean(destination)) {
		return "", "", "", errors.New("quarantine destination must differ from the source snapshot")
	}
	if _, err := os.Lstat(destination); err == nil {
		return "", "", "", errors.New("quarantine destination already exists")
	} else if !os.IsNotExist(err) {
		return "", "", "", fmt.Errorf("inspect quarantine destination: %w", err)
	}
	return rootReal, sourceReal, destination, nil
}

func candidateChildPath(root, candidate string) bool {
	relative, err := filepath.Rel(root, candidate)
	if err != nil || relative == "." || relative == ".." || filepath.IsAbs(relative) {
		return false
	}
	return !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func copyCandidateSnapshot(source, destination string, sourceInfo os.FileInfo) (string, error) {
	input, err := os.Open(source)
	if err != nil {
		return "", fmt.Errorf("open source snapshot: %w", err)
	}
	defer input.Close()
	openedInfo, err := input.Stat()
	if err != nil || !os.SameFile(sourceInfo, openedInfo) || openedInfo.Size() != sourceInfo.Size() || !openedInfo.ModTime().Equal(sourceInfo.ModTime()) {
		return "", errors.New("source snapshot changed while preparing quarantine copy")
	}
	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("create new quarantine file: %w", err)
	}
	digest := sha256.New()
	var copied int64
	copyErr := func() error {
		var err error
		copied, err = io.Copy(io.MultiWriter(output, digest), io.LimitReader(input, maxCandidateSnapshotBytes+1))
		if err != nil {
			return fmt.Errorf("copy encrypted snapshot to quarantine: %w", err)
		}
		if copied != sourceInfo.Size() || copied > maxCandidateSnapshotBytes {
			return errors.New("source snapshot size changed or exceeded the quarantine limit while copying")
		}
		afterCopy, err := input.Stat()
		if err != nil || !os.SameFile(sourceInfo, afterCopy) || afterCopy.Size() != sourceInfo.Size() || !afterCopy.ModTime().Equal(sourceInfo.ModTime()) {
			return errors.New("source snapshot changed during quarantine copy")
		}
		if err := output.Sync(); err != nil {
			return fmt.Errorf("flush quarantine snapshot: %w", err)
		}
		return nil
	}()
	closeErr := output.Close()
	if copyErr != nil || closeErr != nil {
		removeErr := os.Remove(destination)
		return "", errors.Join(copyErr, closeErr, wrapCandidateError("remove partial quarantine copy", removeErr))
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func hashCandidateFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func wrapCandidateError(operation string, err error) error {
	if err == nil || os.IsNotExist(err) {
		return nil
	}
	return fmt.Errorf("%s: %w", operation, err)
}
