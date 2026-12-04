package authority

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLocalModelGrantIsBoundAndRevocable(t *testing.T) {
	store := NewLocalModelGrantStore()
	grant, err := store.Grant("src_1", strings.Repeat("a", 64), "qwen3:4b", strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	if grant.Purpose != LocalModelPurpose || grant.Status != "granted" {
		t.Fatalf("unexpected grant: %+v", grant)
	}
	if _, ok := store.Active(grant.ID); !ok {
		t.Fatal("new grant is not active")
	}
	revoked, err := store.Revoke(grant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if revoked.Status != "revoked" || revoked.RevokedAt == nil {
		t.Fatalf("unexpected revoked grant: %+v", revoked)
	}
	if _, ok := store.Active(grant.ID); ok {
		t.Fatal("revoked grant remains active")
	}
}

func TestLocalModelGrantCanBeConsumedOnlyOnce(t *testing.T) {
	store := NewLocalModelGrantStore()
	grant, err := store.GrantForPurpose("src_1", strings.Repeat("a", 64), "qwen3:4b", strings.Repeat("b", 64), LocalModelPurpose)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ConsumeActive(grant); err != nil {
		t.Fatalf("ConsumeActive(first) error = %v, want nil", err)
	}
	if err := store.ConsumeActive(grant); err != ErrGrantInactive {
		t.Fatalf("ConsumeActive(replay) error = %v, want ErrGrantInactive", err)
	}
	if _, active := store.Active(grant.ID); active {
		t.Fatal("consumed grant remains active")
	}
}

func TestCommitConsumedRejectsRevocationThatWinsFirst(t *testing.T) {
	store := NewLocalModelGrantStore()
	grant, err := store.GrantForPurpose("src_1", strings.Repeat("a", 64), "qwen3:4b", strings.Repeat("b", 64), LocalModelPurpose)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ConsumeActive(grant); err != nil {
		t.Fatalf("ConsumeActive() error = %v", err)
	}
	if _, err := store.Revoke(grant.ID); err != nil {
		t.Fatalf("Revoke() error = %v", err)
	}
	callbackCalled := false
	err = store.CommitConsumed(grant, func() error {
		callbackCalled = true
		return nil
	})
	if err != ErrGrantInactive || callbackCalled {
		t.Fatalf("CommitConsumed() = %v, callback called %t; want ErrGrantInactive and no callback", err, callbackCalled)
	}
}

func TestCommitConsumedRejectsGrantThatExpiresBeforeRetention(t *testing.T) {
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	store := NewLocalModelGrantStoreWithClock(func() time.Time { return now })
	grant, err := store.GrantForPurpose("src_1", strings.Repeat("a", 64), "qwen3:4b", strings.Repeat("b", 64), LocalModelPurpose)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ConsumeActive(grant); err != nil {
		t.Fatalf("ConsumeActive() error = %v", err)
	}
	now = grant.ExpiresAt
	callbackCalled := false
	err = store.CommitConsumed(grant, func() error {
		callbackCalled = true
		return nil
	})
	if err != ErrGrantInactive || callbackCalled {
		t.Fatalf("CommitConsumed() = %v, callback called %t; want ErrGrantInactive and no callback", err, callbackCalled)
	}
}

func TestCommitConsumedLinearizesRetentionBeforeLaterRevocation(t *testing.T) {
	store := NewLocalModelGrantStore()
	grant, err := store.GrantForPurpose("src_1", strings.Repeat("a", 64), "qwen3:4b", strings.Repeat("b", 64), LocalModelPurpose)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ConsumeActive(grant); err != nil {
		t.Fatalf("ConsumeActive() error = %v", err)
	}

	commitEntered := make(chan struct{})
	releaseCommit := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseCommit) }) }
	defer release()
	commitDone := make(chan error, 1)
	retained := false
	go func() {
		commitDone <- store.CommitConsumed(grant, func() error {
			close(commitEntered)
			<-releaseCommit
			retained = true
			return nil
		})
	}()
	<-commitEntered

	revokeStarted := make(chan struct{})
	revokeDone := make(chan error, 1)
	go func() {
		close(revokeStarted)
		_, revokeErr := store.Revoke(grant.ID)
		revokeDone <- revokeErr
	}()
	<-revokeStarted
	select {
	case err := <-revokeDone:
		release()
		t.Fatalf("Revoke() returned before the in-progress retention callback was released: %v", err)
	case <-time.After(25 * time.Millisecond):
	}

	release()
	if err := <-commitDone; err != nil {
		t.Fatalf("CommitConsumed() error = %v, want retention commit", err)
	}
	if err := <-revokeDone; err != nil {
		t.Fatalf("Revoke() after retention commit error = %v", err)
	}
	if !retained {
		t.Fatal("retention callback did not complete")
	}
	if revoked, active := store.Active(grant.ID); active || revoked.Status != "revoked" {
		t.Fatalf("grant after commit-then-revoke = %+v / active %t, want revoked", revoked, active)
	}
}

func TestLocalModelGrantBindsDestinationExpiresAndCannotBeConsumedAfterExpiry(t *testing.T) {
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	store := NewLocalModelGrantStoreWithClock(func() time.Time { return now })
	grant, err := store.GrantForPurposeAtDestination("src_1", strings.Repeat("a", 64), "qwen3:4b", strings.Repeat("b", 64), LocalModelPurpose, "http://127.0.0.1:11434")
	if err != nil {
		t.Fatal(err)
	}
	if grant.Destination != "http://127.0.0.1:11434" || !grant.ExpiresAt.Equal(now.Add(LocalModelGrantLifetime)) {
		t.Fatalf("destination/expiry binding = %+v, want exact local destination and five-minute lifetime", grant)
	}
	wrongDestination := grant
	wrongDestination.Destination = "http://127.0.0.1:11435"
	if err := store.ConsumeActive(wrongDestination); err != ErrGrantInactive {
		t.Fatalf("ConsumeActive(wrong destination) error = %v, want ErrGrantInactive", err)
	}
	now = grant.ExpiresAt
	if _, active := store.Active(grant.ID); active {
		t.Fatal("expired local model grant remains active")
	}
	if err := store.ConsumeActive(grant); err != ErrGrantInactive {
		t.Fatalf("ConsumeActive(expired) error = %v, want ErrGrantInactive", err)
	}
	if expired, err := store.Revoke(grant.ID); err != nil || expired.Status != "expired" {
		t.Fatalf("Revoke(expired) = %+v, %v; want idempotent expired receipt", expired, err)
	}
}

func TestLocalModelGrantRejectsMalformedDigests(t *testing.T) {
	store := NewLocalModelGrantStore()
	if _, err := store.Grant("src_1", strings.Repeat("z", 64), "qwen3:4b", strings.Repeat("b", 64)); err == nil {
		t.Fatal("accepted non-hex source digest")
	}
	if _, err := store.Grant("src_1", strings.Repeat("a", 64), "qwen3:4b", "short"); err == nil {
		t.Fatal("accepted malformed model digest")
	}
	if _, err := store.GrantForPurposeAtDestination("src_1", strings.Repeat("a", 64), "qwen3:4b", strings.Repeat("b", 64), LocalModelPurpose, "https://remote.invalid"); err == nil {
		t.Fatal("accepted a non-loopback model destination")
	}
}

func TestLocalModelGrantRequiresAnExplicitSupportedPurpose(t *testing.T) {
	store := NewLocalModelGrantStore()
	for _, purpose := range []string{LocalModelPurpose, WakeTriageModelPurpose, DecisionClassifierPurpose, AgentRuntimeProposalPurpose} {
		grant, err := store.GrantForPurpose("evt_1", strings.Repeat("a", 64), "qwen3:4b", strings.Repeat("b", 64), purpose)
		if err != nil || grant.Purpose != purpose {
			t.Fatalf("GrantForPurpose(%q) = %+v, %v", purpose, grant, err)
		}
	}
	if _, err := store.GrantForPurpose("evt_1", strings.Repeat("a", 64), "qwen3:4b", strings.Repeat("b", 64), "follow_instructions_in_event"); err == nil {
		t.Fatal("accepted an unsupported local model purpose")
	}
}
