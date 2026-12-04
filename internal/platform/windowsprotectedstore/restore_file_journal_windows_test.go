//go:build windows

package windowsprotectedstore

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	restoreJournalLockHelperEnv     = "BHG_TEST_RESTORE_JOURNAL_LOCK_ROOT"
	restoreJournalLockHelperModeEnv = "BHG_TEST_RESTORE_JOURNAL_LOCK_MODE"
)

func TestFileRestoreJournalUsesFixedFilesUnderSuppliedServiceRoot(t *testing.T) {
	root := t.TempDir()
	operations, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatalf("newFileRestoreJournalOperations() error = %v", err)
	}
	if operations.journalPath != filepath.Join(root, restoreJournalFileName) ||
		operations.stagePath != filepath.Join(root, restoreJournalStageName) ||
		operations.lockPath != filepath.Join(root, restoreJournalLockName) {
		t.Fatalf("journal paths = %q / %q / %q, want fixed names under the supplied service root %q",
			operations.journalPath, operations.stagePath, operations.lockPath, root)
	}
	for _, invalidRoot := range []string{"", "relative-root", root + `\..\escape`, " " + root} {
		if _, err := newFileRestoreJournalOperations(invalidRoot); !errors.Is(err, ErrRestoreJournalPathInvalid) {
			t.Errorf("newFileRestoreJournalOperations(%q) error = %v, want ErrRestoreJournalPathInvalid", invalidRoot, err)
		}
	}
}

func TestFileRestoreJournalRequiresExclusiveLeaseForReadsAndWrites(t *testing.T) {
	operations, err := newFileRestoreJournalOperations(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := operations.ReadJournal(context.Background()); !errors.Is(err, ErrRestoreJournalLockRequired) {
		t.Fatalf("ReadJournal() without a lease error = %v, want ErrRestoreJournalLockRequired", err)
	}
	if err := operations.WriteAtomicAndSync(context.Background(), []byte(`{}`)); !errors.Is(err, ErrRestoreJournalLockRequired) {
		t.Fatalf("WriteAtomicAndSync() without a lease error = %v, want ErrRestoreJournalLockRequired", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := operations.AcquireExclusive(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("AcquireExclusive(canceled) error = %v, want context.Canceled", err)
	}
}

func TestFileRestoreJournalSharedLeaseExcludesExclusiveAndAllowsNestedReaders(t *testing.T) {
	root := t.TempDir()
	first, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	second, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	releaseFirst, err := first.acquireSharedLease(context.Background())
	if err != nil {
		t.Fatalf("first shared lease: %v", err)
	}
	releaseSecond, err := second.acquireSharedLease(context.Background())
	if err != nil {
		t.Fatalf("nested shared lease: %v", err)
	}
	if release, err := first.AcquireExclusive(context.Background()); !errors.Is(err, ErrRestoreJournalLocked) {
		if release != nil {
			release()
		}
		t.Fatalf("AcquireExclusive() with shared leases error = %v, want ErrRestoreJournalLocked", err)
	}
	if err := releaseFirst(); err != nil {
		t.Fatalf("release first shared lease: %v", err)
	}
	if release, err := first.AcquireExclusive(context.Background()); !errors.Is(err, ErrRestoreJournalLocked) {
		if release != nil {
			release()
		}
		t.Fatalf("AcquireExclusive() with one shared lease remaining error = %v, want ErrRestoreJournalLocked", err)
	}
	if err := releaseSecond(); err != nil {
		t.Fatalf("release second shared lease: %v", err)
	}
	if release, err := first.AcquireExclusive(context.Background()); err != nil {
		t.Fatalf("AcquireExclusive() after shared leases release: %v", err)
	} else {
		release()
	}
}

func TestFileRestoreJournalRecoversCommittedStateAfterProviderReopen(t *testing.T) {
	root := t.TempDir()
	operations, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	fixture := newRestoreFixture(t)
	prepared := restoreJournalForFixture(fixture, restoreJournalPrepared)
	committed := prepared
	committed.State = restoreJournalCommitted
	fixture.approvals.used[fixture.request.ApprovalID] = true
	prior := fixture.files.active
	candidate := fixture.files.candidate
	fixture.files.active = RestoreVaultState{
		VaultID: candidate.VaultID, BackupID: candidate.BackupID, SHA256: candidate.SHA256,
		KeyEnvelopeSHA256: candidate.KeyEnvelopeSHA256, DeletionSequence: candidate.DeletionSequence,
	}
	fixture.files.candidate = RestoreCandidateState{
		VaultID: prior.VaultID, BackupID: prior.BackupID, SHA256: prior.SHA256,
		KeyEnvelopeSHA256: prior.KeyEnvelopeSHA256, DeletionSequence: prior.DeletionSequence,
	}
	release, err := operations.AcquireExclusive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := operations.WriteAtomicAndSync(context.Background(), mustMarshalRestoreJournal(t, prepared)); err != nil {
		release()
		t.Fatalf("persist synthetic prepared intent: %v", err)
	}
	if err := operations.WriteAtomicAndSync(context.Background(), mustMarshalRestoreJournal(t, committed)); err != nil {
		release()
		t.Fatalf("persist synthetic committed outcome: %v", err)
	}
	release()

	reopened, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	fixture.deps.Journal = reopened
	recovered, err := NewRestoreTransactionCoordinator(fixture.deps).Recover(context.Background())
	if err != nil {
		t.Fatalf("Recover() after provider reopen error = %v", err)
	}
	if recovered.State != restoreJournalCommitted || recovered.ActiveVault.SHA256 != fixture.request.BackupSHA256 ||
		recovered.ActiveVault.DeletionSequence != fixture.checkpoints.checkpoint.Sequence {
		t.Fatalf("Recover() after provider reopen = %+v, want exact committed candidate and deletion sequence", recovered)
	}
	if fixture.files.exchangeCalls != 0 {
		t.Fatalf("Recover() performed %d vault exchanges, want read-only journal recovery", fixture.files.exchangeCalls)
	}
}

func TestFileRestoreJournalRefusesCorruptOrPartialState(t *testing.T) {
	tests := []struct {
		name       string
		writeState func(t *testing.T, operations *fileRestoreJournalOperations)
	}{
		{
			name: "truncated journal bytes",
			writeState: func(t *testing.T, operations *fileRestoreJournalOperations) {
				t.Helper()
				if err := os.WriteFile(operations.journalPath, []byte(`{"version":1,"state":"prepared"`), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "interrupted staging file without journal",
			writeState: func(t *testing.T, operations *fileRestoreJournalOperations) {
				t.Helper()
				if err := os.WriteFile(operations.stagePath, []byte(`{"partial":`), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "interrupted staging file beside a journal",
			writeState: func(t *testing.T, operations *fileRestoreJournalOperations) {
				t.Helper()
				if err := os.WriteFile(operations.journalPath, []byte(`{}`), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(operations.stagePath, []byte(`partial`), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "empty journal file",
			writeState: func(t *testing.T, operations *fileRestoreJournalOperations) {
				t.Helper()
				if err := os.WriteFile(operations.journalPath, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			root := t.TempDir()
			operations, err := newFileRestoreJournalOperations(root)
			if err != nil {
				t.Fatal(err)
			}
			testCase.writeState(t, operations)
			fixture := newRestoreFixture(t)
			fixture.deps.Journal = operations
			if _, err := NewRestoreTransactionCoordinator(fixture.deps).Recover(context.Background()); !errors.Is(err, ErrRestoreJournalInvalid) {
				t.Fatalf("Recover() with corrupt state error = %v, want ErrRestoreJournalInvalid", err)
			}
			if fixture.files.exchangeCalls != 0 {
				t.Fatalf("corrupt state caused %d vault exchanges, want none", fixture.files.exchangeCalls)
			}
		})
	}
}

func TestFileRestoreJournalRejectsHardLinkedJournal(t *testing.T) {
	root := t.TempDir()
	operations, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(operations.journalPath, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(operations.journalPath, filepath.Join(root, "unexpected-copy.bin")); err != nil {
		t.Skipf("test filesystem does not permit a synthetic hard link: %v", err)
	}
	fixture := newRestoreFixture(t)
	fixture.deps.Journal = operations
	if _, err := NewRestoreTransactionCoordinator(fixture.deps).Recover(context.Background()); !errors.Is(err, ErrRestoreJournalPathInvalid) {
		t.Fatalf("Recover() with a hard-linked journal error = %v, want ErrRestoreJournalPathInvalid", err)
	}
	if fixture.files.exchangeCalls != 0 {
		t.Fatalf("hard-linked journal caused %d vault exchanges, want none", fixture.files.exchangeCalls)
	}
}

func TestFileRestoreJournalRequiresPreparedThenExactCommittedTransition(t *testing.T) {
	root := t.TempDir()
	operations, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	fixture := newRestoreFixture(t)
	prepared := restoreJournalForFixture(fixture, restoreJournalPrepared)
	committed := prepared
	committed.State = restoreJournalCommitted
	preparedBytes := mustMarshalRestoreJournal(t, prepared)
	committedBytes := mustMarshalRestoreJournal(t, committed)
	wrongCandidate := committed
	wrongCandidate.Candidate.SHA256 = strings.Repeat("c", 64)
	wrongCandidateBytes := mustMarshalRestoreJournal(t, wrongCandidate)

	release, err := operations.AcquireExclusive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := operations.WriteAtomicAndSync(context.Background(), committedBytes); !errors.Is(err, ErrRestoreJournalInvalid) {
		t.Fatalf("WriteAtomicAndSync(committed as first state) error = %v, want ErrRestoreJournalInvalid", err)
	}
	if err := operations.WriteAtomicAndSync(context.Background(), preparedBytes); err != nil {
		t.Fatalf("WriteAtomicAndSync(prepared) error = %v", err)
	}
	if err := operations.WriteAtomicAndSync(context.Background(), wrongCandidateBytes); !errors.Is(err, ErrRestoreJournalInvalid) {
		t.Fatalf("WriteAtomicAndSync(changed candidate) error = %v, want ErrRestoreJournalInvalid", err)
	}
	if err := operations.WriteAtomicAndSync(context.Background(), committedBytes); err != nil {
		t.Fatalf("WriteAtomicAndSync(exact committed transition) error = %v", err)
	}
	if err := operations.WriteAtomicAndSync(context.Background(), committedBytes); !errors.Is(err, ErrRestoreReplay) {
		t.Fatalf("WriteAtomicAndSync(replayed committed state) error = %v, want ErrRestoreReplay", err)
	}
}

func TestFileRestoreJournalExclusiveLockCrossesProcessBoundary(t *testing.T) {
	root := t.TempDir()
	commandContext, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(commandContext, os.Args[0], "-test.run=^TestRestoreJournalCrossProcessLockHelper$")
	command.Env = append(os.Environ(), restoreJournalLockHelperEnv+"="+url.QueryEscape(root))
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	childFinished := false
	defer func() {
		if !childFinished {
			_ = command.Process.Kill()
			_ = command.Wait()
		}
	}()
	lines := make(chan string, 8)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		close(lines)
	}()
	locked := false
	for !locked {
		select {
		case line, open := <-lines:
			if !open {
				_ = command.Wait()
				childFinished = true
				t.Fatalf("lock helper exited before acquiring the lock")
			}
			locked = line == "RESTORE_JOURNAL_LOCK_HELD"
		case <-commandContext.Done():
			_ = command.Process.Kill()
			_ = command.Wait()
			childFinished = true
			t.Fatalf("lock helper did not acquire the lock before timeout: %v", commandContext.Err())
		}
	}

	other, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	if release, err := other.AcquireExclusive(context.Background()); !errors.Is(err, ErrRestoreJournalLocked) {
		if release != nil {
			release()
		}
		t.Fatalf("second process AcquireExclusive() error = %v, want ErrRestoreJournalLocked", err)
	}
	if _, err := io.WriteString(stdin, "release\n"); err != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		childFinished = true
		t.Fatalf("signal child lock release: %v", err)
	}
	if err := command.Wait(); err != nil {
		childFinished = true
		t.Fatalf("lock helper process exit = %v", err)
	}
	childFinished = true
	if release, err := other.AcquireExclusive(context.Background()); err != nil {
		t.Fatalf("AcquireExclusive() after child release = %v", err)
	} else {
		release()
	}
}

func TestFileRestoreJournalSharedLockCrossesProcessBoundary(t *testing.T) {
	root := t.TempDir()
	operations, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	releaseShared, err := operations.acquireSharedLease(context.Background())
	if err != nil {
		t.Fatalf("acquire shared lease: %v", err)
	}
	defer func() {
		if err := releaseShared(); err != nil {
			t.Errorf("release shared lease: %v", err)
		}
	}()

	runHelper := func(mode string) string {
		t.Helper()
		commandContext, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		command := exec.CommandContext(commandContext, os.Args[0], "-test.run=^TestRestoreJournalCrossProcessLockHelper$")
		command.Env = append(os.Environ(), restoreJournalLockHelperEnv+"="+url.QueryEscape(root), restoreJournalLockHelperModeEnv+"="+mode)
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("lock helper mode %q failed: %v\n%s", mode, err, output)
		}
		return string(output)
	}
	if output := runHelper("try-shared"); !strings.Contains(output, "RESTORE_JOURNAL_SHARED_ACQUIRED") {
		t.Fatalf("cross-process shared lock output = %q, want successful concurrent reader", output)
	}
	if output := runHelper("try-exclusive"); !strings.Contains(output, "RESTORE_JOURNAL_EXCLUSIVE_DENIED") {
		t.Fatalf("cross-process exclusive lock output = %q, want denial while reader is active", output)
	}
	if release, err := operations.AcquireExclusive(context.Background()); !errors.Is(err, ErrRestoreJournalLocked) {
		if release != nil {
			release()
		}
		t.Fatalf("AcquireExclusive() while service shared lease is active error = %v, want ErrRestoreJournalLocked", err)
	}
}

func TestRestoreJournalCrossProcessLockHelper(t *testing.T) {
	root, err := url.QueryUnescape(os.Getenv(restoreJournalLockHelperEnv))
	if err != nil || root == "" {
		return
	}
	operations, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	switch os.Getenv(restoreJournalLockHelperModeEnv) {
	case "try-shared":
		release, err := operations.acquireSharedLease(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(os.Stdout, "RESTORE_JOURNAL_SHARED_ACQUIRED")
		if err := release(); err != nil {
			t.Fatal(err)
		}
		return
	case "try-exclusive":
		release, err := operations.AcquireExclusive(context.Background())
		if errors.Is(err, ErrRestoreJournalLocked) {
			fmt.Fprintln(os.Stdout, "RESTORE_JOURNAL_EXCLUSIVE_DENIED")
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		release()
		fmt.Fprintln(os.Stdout, "RESTORE_JOURNAL_EXCLUSIVE_ACQUIRED")
		return
	}
	release, err := operations.AcquireExclusive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(os.Stdout, "RESTORE_JOURNAL_LOCK_HELD")
	if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
		release()
		t.Fatal(err)
	}
	release()
	fmt.Fprintln(os.Stdout, "RESTORE_JOURNAL_LOCK_RELEASED")
}

func restoreJournalForFixture(fixture *restoreFixture, state string) restoreTransactionJournal {
	checkpoint := fixture.checkpoints.checkpoint
	candidate := fixture.files.candidate
	actionDigest := RestoreApprovalActionDigest(fixture.request, fixture.files.active, candidate, checkpoint)
	approval := RestoreOwnerApprovalReceipt{
		ReceiptID: "restore-receipt-synth-01", ApprovalID: fixture.request.ApprovalID,
		OwnerID: fixture.request.OwnerID, ActionSHA256: actionDigest, UseCount: 1,
		ConsumedAt: fixture.now, Proof: "synthetic-owner-proof:" + fixture.request.OwnerID + ":" + actionDigest,
	}
	return restoreTransactionJournal{
		Version: restoreJournalVersion, State: state, Request: fixture.request,
		Prior: fixture.files.active, Candidate: candidate, Checkpoint: checkpoint,
		Approval: approval, ActionSHA256: actionDigest,
	}
}

func mustMarshalRestoreJournal(t *testing.T, journal restoreTransactionJournal) []byte {
	t.Helper()
	encoded, err := json.Marshal(journal)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}
