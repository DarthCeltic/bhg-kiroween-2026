package windowsprotectedstore

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestCopyRestoreQuarantineStageFailureCleansOwnedPartialAndRetryMatchesDigest(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	stagePath := filepath.Join(root, ".bhg-restore-pending-synthetic.db")
	otherCandidatePath := filepath.Join(root, "restore-other-synthetic.db")
	otherCandidate := []byte("unrelated quarantined candidate bytes")
	source := []byte("synthetic encrypted backup bytes for retry")
	if err := os.WriteFile(otherCandidatePath, otherCandidate, 0o600); err != nil {
		t.Fatalf("write unrelated quarantine candidate: %v", err)
	}

	injectedFailure := errors.New("synthetic copy interruption")
	copyCalls := 0
	err := copyRestoreQuarantineStage(stagePath, bytes.NewReader(source), int64(len(source)), func(destination io.Writer, selected io.Reader, _ int64) (int64, error) {
		copyCalls++
		copied, copyErr := io.CopyN(destination, selected, 7)
		if copyErr != nil {
			return copied, copyErr
		}
		return copied, injectedFailure
	}, verifyRestoreQuarantineTestFile)
	if !errors.Is(err, injectedFailure) || copyCalls != 1 {
		t.Fatalf("copyRestoreQuarantineStage(injected partial copy) = %v with %d copy calls, want injected failure after one copy", err, copyCalls)
	}
	if _, err := os.Lstat(stagePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed generated restore stage remains: Lstat(%q) = %v, want not-exist", stagePath, err)
	}

	if err := copyRestoreQuarantineStage(stagePath, bytes.NewReader(source), int64(len(source)), io.CopyN, verifyRestoreQuarantineTestFile); err != nil {
		t.Fatalf("copyRestoreQuarantineStage(retry after interruption) = %v, want fresh copy", err)
	}
	got, err := os.ReadFile(stagePath)
	if err != nil || !bytes.Equal(got, source) {
		t.Fatalf("restored quarantine stage bytes = %q, %v, want source bytes %q", got, err, source)
	}
	gotDigest := sha256.Sum256(got)
	wantDigest := sha256.Sum256(source)
	if hex.EncodeToString(gotDigest[:]) != hex.EncodeToString(wantDigest[:]) {
		t.Fatalf("restored quarantine stage digest = %q, want %q", hex.EncodeToString(gotDigest[:]), hex.EncodeToString(wantDigest[:]))
	}
	if err := verifyRestoreQuarantineTestFile(stagePath, false); err != nil {
		t.Fatalf("verifyRestoreQuarantineTestFile(retried stage) = %v, want regular nonempty candidate", err)
	}
	gotOtherCandidate, err := os.ReadFile(otherCandidatePath)
	if err != nil || !bytes.Equal(gotOtherCandidate, otherCandidate) {
		t.Fatalf("unrelated quarantine candidate after failed copy/retry = %q, %v, want %q unchanged", gotOtherCandidate, err, otherCandidate)
	}
}

func TestCopyRestoreQuarantineStageRefusesExistingStateWithoutOverwrite(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	stagePath := filepath.Join(root, ".bhg-restore-pending-synthetic.db")
	source := []byte("synthetic selected backup")
	priorStage := []byte("prior quarantine state")
	if err := os.WriteFile(stagePath, priorStage, 0o600); err != nil {
		t.Fatalf("write prior quarantine stage: %v", err)
	}
	copyCalls := 0
	err := copyRestoreQuarantineStage(stagePath, bytes.NewReader(source), int64(len(source)), func(destination io.Writer, selected io.Reader, size int64) (int64, error) {
		copyCalls++
		return io.CopyN(destination, selected, size)
	}, verifyRestoreQuarantineTestFile)
	if err == nil || copyCalls != 0 {
		t.Fatalf("copyRestoreQuarantineStage(existing target) = %v with %d copy calls, want create-new refusal before copy", err, copyCalls)
	}
	got, err := os.ReadFile(stagePath)
	if err != nil || !bytes.Equal(got, priorStage) {
		t.Fatalf("existing restore stage after create-new refusal = %q, %v, want %q unchanged", got, err, priorStage)
	}
}

func TestRemoveOwnedRestoreQuarantineStagePreservesReplacementAndEvidence(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	stagePath := filepath.Join(root, ".bhg-restore-pending-synthetic.db")
	evidencePath := filepath.Join(root, "preserved-partial-evidence.db")
	partial := []byte("owned partial stage")
	replacement := []byte("unrelated replacement state")
	if err := os.WriteFile(stagePath, partial, 0o600); err != nil {
		t.Fatalf("write generated stage: %v", err)
	}
	createdFile, err := os.Open(stagePath)
	if err != nil {
		t.Fatalf("open generated stage to record its identity: %v", err)
	}
	createdInfo, err := createdFile.Stat()
	closeErr := createdFile.Close()
	if err := errors.Join(err, closeErr); err != nil {
		t.Fatalf("stat and close generated stage: %v", err)
	}
	if err := os.Rename(stagePath, evidencePath); err != nil {
		t.Fatalf("preserve generated partial evidence: %v", err)
	}
	if err := os.WriteFile(stagePath, replacement, 0o600); err != nil {
		t.Fatalf("write unrelated replacement state: %v", err)
	}

	if err := removeOwnedRestoreQuarantineStage(stagePath, createdInfo, verifyRestoreQuarantineTestFile); !errors.Is(err, errRestoreQuarantineStageOwnership) {
		t.Fatalf("removeOwnedRestoreQuarantineStage(replaced path) = %v, want ownership refusal", err)
	}
	gotReplacement, err := os.ReadFile(stagePath)
	if err != nil || !bytes.Equal(gotReplacement, replacement) {
		t.Fatalf("replacement quarantine state after ownership refusal = %q, %v, want %q unchanged", gotReplacement, err, replacement)
	}
	gotEvidence, err := os.ReadFile(evidencePath)
	if err != nil || !bytes.Equal(gotEvidence, partial) {
		t.Fatalf("partial evidence after ownership refusal = %q, %v, want %q preserved", gotEvidence, err, partial)
	}
}

func verifyRestoreQuarantineTestFile(path string, allowEmpty bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || (!allowEmpty && info.Size() == 0) {
		return errors.New("restore-stage test file is not an allowed regular file")
	}
	return nil
}
