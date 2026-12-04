package authority

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type ownerAssertionVerifierFunc func(context.Context, string, []byte) ([]byte, error)

func (f ownerAssertionVerifierFunc) VerifyOwnerAssertion(ctx context.Context, challenge string, assertion []byte) ([]byte, error) {
	return f(ctx, challenge, assertion)
}

func TestOwnerChallengeBindsExactActionAndConsumesAssertion(t *testing.T) {
	now := time.Date(2026, time.November, 2, 15, 0, 0, 0, time.UTC)
	store := NewOwnerChallengeStore()
	store.now = func() time.Time { return now }
	action := testOwnerAction()
	challenge, err := store.Issue(action, time.Minute)
	if err != nil {
		t.Fatalf("Issue() error = %v, want a bounded challenge", err)
	}
	if challenge.ID == "" || challenge.Challenge == "" || challenge.ActionSHA256 == "" || !challenge.ExpiresAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("Issue() = %+v, want id, challenge, action digest, and requested expiry", challenge)
	}
	if challenge.Action != action {
		t.Fatalf("display action = %+v, want exact action %+v", challenge.Action, action)
	}

	var verifierCalls int
	verifier := ownerAssertionVerifierFunc(func(_ context.Context, gotChallenge string, gotAssertion []byte) ([]byte, error) {
		verifierCalls++
		if gotChallenge != challenge.Challenge {
			t.Errorf("verifier challenge = %q, want issued challenge %q", gotChallenge, challenge.Challenge)
		}
		if string(gotAssertion) != "synthetic-authenticator-response" {
			t.Errorf("verifier assertion = %q, want supplied synthetic response", gotAssertion)
		}
		return []byte("synthetic-credential-id"), nil
	})
	proof, err := store.VerifyAndConsume(context.Background(), challenge.ID, action, []byte("synthetic-authenticator-response"), verifier)
	if err != nil {
		t.Fatalf("VerifyAndConsume() error = %v, want verified action", err)
	}
	if proof.ActionSHA256() != challenge.ActionSHA256 || proof.ChallengeID() != challenge.ID || proof.CredentialSHA256() == "" || !proof.VerifiedAt().Equal(now) || !proof.ExpiresAt().Equal(challenge.ExpiresAt) || !proof.Matches(action) {
		t.Fatalf("verified proof = action %q, challenge %q, credential fingerprint %q, verified %s, expires %s; want exact issued binding", proof.ActionSHA256(), proof.ChallengeID(), proof.CredentialSHA256(), proof.VerifiedAt(), proof.ExpiresAt())
	}
	if verifierCalls != 1 {
		t.Fatalf("verifier calls = %d, want one", verifierCalls)
	}
	if _, err := store.VerifyAndConsume(context.Background(), challenge.ID, action, []byte("synthetic-authenticator-response"), verifier); !errors.Is(err, ErrOwnerChallengeRejected) {
		t.Fatalf("VerifyAndConsume(replay) error = %v, want challenge rejection", err)
	}
	if verifierCalls != 1 {
		t.Fatalf("verifier calls after replay = %d, want no additional verification", verifierCalls)
	}
}

func TestOwnerChallengeInvalidatesOnAnyActionChange(t *testing.T) {
	baseNow := time.Date(2026, time.November, 2, 15, 0, 0, 0, time.UTC)
	mutations := []struct {
		name   string
		change func(*OwnerAction)
	}{
		{name: "action id", change: func(action *OwnerAction) { action.ActionID += "-changed" }},
		{name: "operation", change: func(action *OwnerAction) { action.Operation = "invoice.send" }},
		{name: "account", change: func(action *OwnerAction) { action.AccountIdentity = "paypal-sandbox:other-merchant" }},
		{name: "payload digest", change: func(action *OwnerAction) { action.PayloadSHA256 = strings.Repeat("c", 64) }},
		{name: "evidence digest", change: func(action *OwnerAction) { action.EvidenceSHA256 = strings.Repeat("d", 64) }},
		{name: "policy id", change: func(action *OwnerAction) { action.PolicyID = "policy-next" }},
		{name: "policy version", change: func(action *OwnerAction) { action.PolicyVersion++ }},
	}
	for _, test := range mutations {
		t.Run(test.name, func(t *testing.T) {
			now := baseNow
			store := NewOwnerChallengeStore()
			store.now = func() time.Time { return now }
			challenge, err := store.Issue(testOwnerAction(), time.Minute)
			if err != nil {
				t.Fatalf("Issue() error = %v", err)
			}
			changed := testOwnerAction()
			test.change(&changed)
			var verifierCalls int
			verifier := ownerAssertionVerifierFunc(func(context.Context, string, []byte) ([]byte, error) {
				verifierCalls++
				return []byte("synthetic-credential-id"), nil
			})
			if _, err := store.VerifyAndConsume(context.Background(), challenge.ID, changed, []byte("synthetic-response"), verifier); !errors.Is(err, ErrOwnerChallengeRejected) {
				t.Fatalf("VerifyAndConsume(changed action) error = %v, want rejection", err)
			}
			if verifierCalls != 0 {
				t.Fatalf("verifier calls = %d, want zero for changed action", verifierCalls)
			}
			if _, err := store.VerifyAndConsume(context.Background(), challenge.ID, testOwnerAction(), []byte("synthetic-response"), verifier); !errors.Is(err, ErrOwnerChallengeRejected) {
				t.Fatalf("VerifyAndConsume(after changed action attempt) error = %v, want invalidated challenge", err)
			}
		})
	}
}

func TestOwnerChallengeExpiresAndRejectsInvalidLifetime(t *testing.T) {
	now := time.Date(2026, time.November, 2, 15, 0, 0, 0, time.UTC)
	store := NewOwnerChallengeStore()
	store.now = func() time.Time { return now }
	for _, lifetime := range []time.Duration{0, -time.Nanosecond, maxOwnerChallengeLifetime + time.Nanosecond} {
		if _, err := store.Issue(testOwnerAction(), lifetime); !errors.Is(err, ErrOwnerChallengeRejected) {
			t.Fatalf("Issue(lifetime %s) error = %v, want invalid-lifetime rejection", lifetime, err)
		}
	}
	challenge, err := store.Issue(testOwnerAction(), time.Second)
	if err != nil {
		t.Fatalf("Issue(valid expiry) error = %v", err)
	}
	now = challenge.ExpiresAt
	var verifierCalls int
	verifier := ownerAssertionVerifierFunc(func(context.Context, string, []byte) ([]byte, error) {
		verifierCalls++
		return []byte("synthetic-credential-id"), nil
	})
	if _, err := store.VerifyAndConsume(context.Background(), challenge.ID, testOwnerAction(), []byte("synthetic-response"), verifier); !errors.Is(err, ErrOwnerChallengeRejected) {
		t.Fatalf("VerifyAndConsume(expired) error = %v, want rejection", err)
	}
	if verifierCalls != 0 {
		t.Fatalf("verifier calls = %d, want zero for expired challenge", verifierCalls)
	}
}

func TestOwnerChallengeExpiresDuringVerification(t *testing.T) {
	now := time.Date(2026, time.November, 2, 15, 0, 0, 0, time.UTC)
	store := NewOwnerChallengeStore()
	store.now = func() time.Time { return now }
	challenge, err := store.Issue(testOwnerAction(), time.Second)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	verifier := ownerAssertionVerifierFunc(func(context.Context, string, []byte) ([]byte, error) {
		now = challenge.ExpiresAt
		return []byte("synthetic-credential-id"), nil
	})
	if _, err := store.VerifyAndConsume(context.Background(), challenge.ID, testOwnerAction(), []byte("synthetic-response"), verifier); !errors.Is(err, ErrOwnerChallengeRejected) {
		t.Fatalf("VerifyAndConsume(after expiry) error = %v, want challenge rejection", err)
	}
}

func TestOwnerChallengeBoundsPendingCapacityAndRejectsMalformedActions(t *testing.T) {
	now := time.Date(2026, time.November, 2, 15, 0, 0, 0, time.UTC)
	store := NewOwnerChallengeStore()
	store.now = func() time.Time { return now }
	for index := 0; index < maxPendingOwnerChallenges; index++ {
		if _, err := store.Issue(testOwnerAction(), time.Minute); err != nil {
			t.Fatalf("Issue(challenge %d of %d) error = %v", index+1, maxPendingOwnerChallenges, err)
		}
	}
	if _, err := store.Issue(testOwnerAction(), time.Minute); !errors.Is(err, ErrOwnerChallengeCapacity) {
		t.Fatalf("Issue(over capacity) error = %v, want capacity refusal", err)
	}
	now = now.Add(time.Minute)
	if _, err := store.Issue(testOwnerAction(), time.Minute); err != nil {
		t.Fatalf("Issue(after expired entries are pruned) error = %v", err)
	}

	badActions := []struct {
		name   string
		change func(*OwnerAction)
	}{
		{name: "missing action id", change: func(action *OwnerAction) { action.ActionID = " " }},
		{name: "invalid digest", change: func(action *OwnerAction) { action.PayloadSHA256 = strings.Repeat("g", 64) }},
		{name: "uppercase digest", change: func(action *OwnerAction) { action.EvidenceSHA256 = strings.Repeat("B", 64) }},
		{name: "control character", change: func(action *OwnerAction) { action.PolicyID = "policy\tbad" }},
		{name: "invalid UTF-8", change: func(action *OwnerAction) { action.AccountIdentity = string([]byte{0xff}) }},
	}
	for _, test := range badActions {
		t.Run(test.name, func(t *testing.T) {
			action := testOwnerAction()
			test.change(&action)
			if _, err := store.Issue(action, time.Minute); err == nil {
				t.Fatalf("Issue(%s) error = nil, want invalid-action rejection", test.name)
			}
		})
	}
}

func TestOwnerChallengeConsumesFailedVerification(t *testing.T) {
	now := time.Date(2026, time.November, 2, 15, 0, 0, 0, time.UTC)
	store := NewOwnerChallengeStore()
	store.now = func() time.Time { return now }
	challenge, err := store.Issue(testOwnerAction(), time.Minute)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	verifier := ownerAssertionVerifierFunc(func(context.Context, string, []byte) ([]byte, error) {
		return nil, errors.New("synthetic assertion rejected")
	})
	if _, err := store.VerifyAndConsume(context.Background(), challenge.ID, testOwnerAction(), []byte("synthetic-response"), verifier); !errors.Is(err, ErrOwnerChallengeRejected) {
		t.Fatalf("VerifyAndConsume(failed verification) error = %v, want rejection", err)
	}
	if _, err := store.VerifyAndConsume(context.Background(), challenge.ID, testOwnerAction(), []byte("synthetic-response"), ownerAssertionVerifierFunc(func(context.Context, string, []byte) ([]byte, error) { return []byte("synthetic-credential-id"), nil })); !errors.Is(err, ErrOwnerChallengeRejected) {
		t.Fatalf("VerifyAndConsume(replay after failure) error = %v, want rejection", err)
	}
}

func TestOwnerChallengeCancelConsumesOnlyTheExactPendingAction(t *testing.T) {
	now := time.Date(2026, time.November, 2, 15, 0, 0, 0, time.UTC)
	store := NewOwnerChallengeStore()
	store.now = func() time.Time { return now }
	action := testOwnerAction()
	challenge, err := store.Issue(action, time.Minute)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	changed := action
	changed.Operation = "invoice.send"
	if err := store.Cancel(challenge.ID, changed); !errors.Is(err, ErrOwnerChallengeRejected) {
		t.Fatalf("Cancel(changed action) error = %v, want rejection", err)
	}
	proof, err := store.VerifyAndConsume(context.Background(), challenge.ID, action, []byte("synthetic-response"), ownerAssertionVerifierFunc(func(context.Context, string, []byte) ([]byte, error) {
		return []byte("synthetic-credential-id"), nil
	}))
	if err != nil || !proof.Matches(action) {
		t.Fatalf("VerifyAndConsume(after mismatched cancel) = (%+v, %v), want unchanged challenge", proof, err)
	}
	if err := store.Cancel(challenge.ID, action); err != nil {
		t.Fatalf("Cancel(consumed challenge) error = %v, want idempotent success", err)
	}

	pending, err := store.Issue(action, time.Minute)
	if err != nil {
		t.Fatalf("Issue(cancel target) error = %v", err)
	}
	if err := store.Cancel(pending.ID, action); err != nil {
		t.Fatalf("Cancel(pending challenge) error = %v, want success", err)
	}
	if err := store.Cancel(pending.ID, action); err != nil {
		t.Fatalf("Cancel(repeated request) error = %v, want idempotent success", err)
	}
	var verifierCalls int
	verifier := ownerAssertionVerifierFunc(func(context.Context, string, []byte) ([]byte, error) {
		verifierCalls++
		return []byte("synthetic-credential-id"), nil
	})
	if _, err := store.VerifyAndConsume(context.Background(), pending.ID, action, []byte("synthetic-response"), verifier); !errors.Is(err, ErrOwnerChallengeRejected) {
		t.Fatalf("VerifyAndConsume(after cancel) error = %v, want rejection", err)
	}
	if verifierCalls != 0 {
		t.Fatalf("verifier calls after canceled challenge = %d, want zero", verifierCalls)
	}
	if err := store.Cancel("unknown-ceremony", action); !errors.Is(err, ErrOwnerChallengeRejected) {
		t.Fatalf("Cancel(unknown ceremony) error = %v, want rejection", err)
	}
}

func TestOwnerChallengeCancelIsIdempotentAfterExpiryWithinRetention(t *testing.T) {
	issuedAt := time.Date(2026, time.November, 2, 15, 0, 0, 0, time.UTC)
	now := issuedAt
	store := NewOwnerChallengeStore()
	store.now = func() time.Time { return now }
	challenge, err := store.Issue(testOwnerAction(), time.Minute)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	now = challenge.ExpiresAt
	if err := store.Cancel(challenge.ID, testOwnerAction()); err != nil {
		t.Fatalf("Cancel(expired challenge) error = %v, want idempotent success", err)
	}
	if _, err := store.VerifyAndConsume(context.Background(), challenge.ID, testOwnerAction(), []byte("synthetic-response"), ownerAssertionVerifierFunc(func(context.Context, string, []byte) ([]byte, error) {
		return []byte("synthetic-credential-id"), nil
	})); !errors.Is(err, ErrOwnerChallengeRejected) {
		t.Fatalf("VerifyAndConsume(after expiry cancellation) error = %v, want rejection", err)
	}

	now = issuedAt.Add(knownOwnerChallengeLifetime)
	if err := store.Cancel(challenge.ID, testOwnerAction()); !errors.Is(err, ErrOwnerChallengeRejected) {
		t.Fatalf("Cancel(unknown after bounded idempotence window) error = %v, want rejection", err)
	}
}

func TestOwnerChallengeRejectsVerificationWithoutCredentialIdentity(t *testing.T) {
	store := NewOwnerChallengeStore()
	challenge, err := store.Issue(testOwnerAction(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	verifier := ownerAssertionVerifierFunc(func(context.Context, string, []byte) ([]byte, error) {
		return nil, nil
	})
	if _, err := store.VerifyAndConsume(context.Background(), challenge.ID, testOwnerAction(), []byte("synthetic-response"), verifier); !errors.Is(err, ErrOwnerChallengeRejected) {
		t.Fatalf("VerifyAndConsume(without credential identity) error = %v, want rejection", err)
	}
	if _, err := store.VerifyAndConsume(context.Background(), challenge.ID, testOwnerAction(), []byte("synthetic-response"), ownerAssertionVerifierFunc(func(context.Context, string, []byte) ([]byte, error) {
		return []byte("synthetic-credential-id"), nil
	})); !errors.Is(err, ErrOwnerChallengeRejected) {
		t.Fatalf("VerifyAndConsume(replay after empty identity) error = %v, want challenge rejection", err)
	}
}

func TestOwnerChallengeConsumesCancellationDuringVerification(t *testing.T) {
	now := time.Date(2026, time.November, 2, 15, 0, 0, 0, time.UTC)
	store := NewOwnerChallengeStore()
	store.now = func() time.Time { return now }
	challenge, err := store.Issue(testOwnerAction(), time.Minute)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	verifier := ownerAssertionVerifierFunc(func(ctx context.Context, _ string, _ []byte) ([]byte, error) {
		cancel()
		return nil, ctx.Err()
	})
	if _, err := store.VerifyAndConsume(ctx, challenge.ID, testOwnerAction(), []byte("synthetic-response"), verifier); !errors.Is(err, context.Canceled) {
		t.Fatalf("VerifyAndConsume(cancelled) error = %v, want context cancellation", err)
	}
	if _, err := store.VerifyAndConsume(context.Background(), challenge.ID, testOwnerAction(), []byte("synthetic-response"), ownerAssertionVerifierFunc(func(context.Context, string, []byte) ([]byte, error) { return []byte("synthetic-credential-id"), nil })); !errors.Is(err, ErrOwnerChallengeRejected) {
		t.Fatalf("VerifyAndConsume(replay after cancellation) error = %v, want rejection", err)
	}
}

func TestOwnerChallengeAllowsOnlyOneConcurrentVerifier(t *testing.T) {
	now := time.Date(2026, time.November, 2, 15, 0, 0, 0, time.UTC)
	store := NewOwnerChallengeStore()
	store.now = func() time.Time { return now }
	challenge, err := store.Issue(testOwnerAction(), time.Minute)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	var verifierStarted sync.Once
	verifier := ownerAssertionVerifierFunc(func(context.Context, string, []byte) ([]byte, error) {
		verifierStarted.Do(func() { close(entered) })
		<-release
		return []byte("synthetic-credential-id"), nil
	})
	type result struct {
		proof VerifiedOwnerAction
		err   error
	}
	results := make(chan result, 2)
	var start sync.WaitGroup
	start.Add(1)
	for range 2 {
		go func() {
			start.Wait()
			proof, err := store.VerifyAndConsume(context.Background(), challenge.ID, testOwnerAction(), []byte("synthetic-response"), verifier)
			results <- result{proof: proof, err: err}
		}()
	}
	start.Done()
	<-entered
	close(release)
	first, second := <-results, <-results
	successes := 0
	for _, got := range []result{first, second} {
		if got.err == nil && got.proof.ActionSHA256() == challenge.ActionSHA256 {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent verifier successes = %d (results: %+v, %+v), want exactly one", successes, first, second)
	}
}

func testOwnerAction() OwnerAction {
	return OwnerAction{
		ActionID: "op_synthetic_001", Operation: "invoice.draft.create", AccountIdentity: "paypal-sandbox:synthetic-merchant",
		PayloadSHA256: strings.Repeat("a", 64), EvidenceSHA256: strings.Repeat("b", 64), PolicyID: "policy-draft-create", PolicyVersion: 3,
	}
}
