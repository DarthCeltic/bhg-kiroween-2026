//go:build windows

package windowsprotectedstore

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestRestoreCoordinatorFailsClosedWhenCheckpointLeaseIsNilWithoutError(t *testing.T) {
	t.Run("activation does not write journal or exchange vault", func(t *testing.T) {
		fixture := newRestoreFixture(t)
		leaseAuthority := &nilLeaseRestoreCheckpointAuthority{fakeRestoreCheckpointAuthority: fixture.checkpoints}
		fixture.deps.Checkpoints = leaseAuthority
		prior := fixture.files.active

		if _, err := fixture.coordinator().Activate(context.Background(), fixture.request); !errors.Is(err, ErrRestoreAuthorityUnavailable) {
			t.Fatalf("Activate(nil checkpoint lease) error = %v, want ErrRestoreAuthorityUnavailable", err)
		}
		if leaseAuthority.calls != 1 || fixture.journal.writeCalls != 0 || fixture.files.exchangeCalls != 0 || fixture.files.active != prior {
			t.Errorf("Activate(nil checkpoint lease) calls=%d journalWrites=%d exchanges=%d active=%+v; want one lease call, no durable write/exchange, and prior vault %+v",
				leaseAuthority.calls, fixture.journal.writeCalls, fixture.files.exchangeCalls, fixture.files.active, prior)
		}
	})

	t.Run("restart recovery retains prepared journal when lease unavailable", func(t *testing.T) {
		fixture := newRestoreFixture(t)
		fixture.journal.failWriteCall = 2
		fixture.journal.failWriteMode = "before"
		if _, err := fixture.coordinator().Activate(context.Background(), fixture.request); err == nil {
			t.Fatal("Activate(interrupted before committed journal durability) error = nil, want injected interruption")
		}
		if fixture.files.exchangeCalls != 1 || fixture.files.active.SHA256 != fixture.request.BackupSHA256 {
			t.Fatalf("state after injected interruption = active %+v, exchanges %d; want exact candidate active after one exchange", fixture.files.active, fixture.files.exchangeCalls)
		}
		beforeJournal := append([]byte(nil), fixture.journal.raw...)
		beforeWrites := fixture.journal.writeCalls
		leaseAuthority := &nilLeaseRestoreCheckpointAuthority{fakeRestoreCheckpointAuthority: fixture.checkpoints}
		fixture.deps.Checkpoints = leaseAuthority

		if _, err := fixture.coordinator().Recover(context.Background()); !errors.Is(err, ErrRestoreAuthorityUnavailable) {
			t.Fatalf("Recover(nil checkpoint lease) error = %v, want ErrRestoreAuthorityUnavailable", err)
		}
		if leaseAuthority.calls != 1 || fixture.journal.writeCalls != beforeWrites || !bytes.Equal(fixture.journal.raw, beforeJournal) {
			t.Errorf("Recover(nil checkpoint lease) calls=%d writes=%d journalChanged=%t; want one lease check and unchanged prepared journal",
				leaseAuthority.calls, fixture.journal.writeCalls, !bytes.Equal(fixture.journal.raw, beforeJournal))
		}
		if fixture.files.exchangeCalls != 1 || fixture.files.active.SHA256 != fixture.request.BackupSHA256 {
			t.Errorf("Recover(nil checkpoint lease) active=%+v exchanges=%d; want unchanged exact candidate and no second exchange", fixture.files.active, fixture.files.exchangeCalls)
		}
		journal, err := decodeRestoreJournal(fixture.journal.raw)
		if err != nil || journal.State != restoreJournalPrepared {
			t.Errorf("journal after blocked recovery = state %q, error %v; want unchanged prepared transaction", journal.State, err)
		}
	})
}

type nilLeaseRestoreCheckpointAuthority struct {
	*fakeRestoreCheckpointAuthority
	calls int
}

func (authority *nilLeaseRestoreCheckpointAuthority) AcquireActivationLease(context.Context, RestoreDeletionCheckpoint) (func(), error) {
	authority.calls++
	return nil, nil
}
