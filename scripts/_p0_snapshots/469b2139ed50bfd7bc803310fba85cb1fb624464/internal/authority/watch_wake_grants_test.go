package authority

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/outbox"
)

func TestWatchWakeGrantAllowsExactEventEnqueueAndDeliveryReplay(t *testing.T) {
	t.Parallel()
	ownerID, evaluator, now := newWatchWakeGrantEvaluator(t)
	eventID, digest := validWatchWakeGrantBinding()
	grantID, err := evaluator.Grant(ownerID, eventID, digest)
	if err != nil {
		t.Fatalf("WatchWakeGrantEvaluator.Grant() error = %v, want nil", err)
	}

	callbackCalls := 0
	for range 3 {
		if err := evaluator.WithActiveWatchWakeGrant(context.Background(), grantID, eventID, digest, func() error {
			callbackCalls++
			return nil
		}); err != nil {
			t.Fatalf("WithActiveWatchWakeGrant(exact replay) error = %v, want nil", err)
		}
	}
	if callbackCalls != 3 {
		t.Errorf("exact callback count = %d, want three enqueue/delivery/reconciliation retries", callbackCalls)
	}
	if !now.Equal(time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)) {
		t.Errorf("injected grant clock changed unexpectedly: %s", now)
	}
}

func TestWatchWakeGrantRejectsOwnerEventAndDigestMismatch(t *testing.T) {
	t.Parallel()
	ownerID, evaluator, _ := newWatchWakeGrantEvaluator(t)
	otherOwnerID := "bhg-owner:" + strings.Repeat("b", 64)
	eventID, digest := validWatchWakeGrantBinding()
	grantID, err := evaluator.Grant(ownerID, eventID, digest)
	if err != nil {
		t.Fatalf("WatchWakeGrantEvaluator.Grant() error = %v, want nil", err)
	}
	if _, err := evaluator.Grant(otherOwnerID, eventID, digest); !errors.Is(err, ErrWatchWakeGrantOwnerMismatch) {
		t.Errorf("Grant(other owner) error = %v, want ErrWatchWakeGrantOwnerMismatch", err)
	}
	if err := evaluator.Revoke(otherOwnerID, grantID); !errors.Is(err, ErrWatchWakeGrantOwnerMismatch) {
		t.Errorf("Revoke(other owner) error = %v, want ErrWatchWakeGrantOwnerMismatch", err)
	}
	otherEvaluator, err := NewWatchWakeGrantEvaluatorWithClock(otherOwnerID, func() time.Time { return time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC) })
	if err != nil {
		t.Fatalf("NewWatchWakeGrantEvaluatorWithClock(other owner) error = %v, want nil", err)
	}
	callbackCalls := 0
	if err := otherEvaluator.WithActiveWatchWakeGrant(context.Background(), grantID, eventID, digest, func() error {
		callbackCalls++
		return nil
	}); !errors.Is(err, outbox.ErrGrantDenied) || !errors.Is(err, ErrWatchWakeGrantNotFound) {
		t.Errorf("other owner's evaluator error = %v, want grant denial and not found", err)
	}

	for _, test := range []struct {
		name    string
		eventID string
		digest  string
	}{
		{name: "event mismatch", eventID: "watch-event:" + strings.Repeat("c", 64), digest: digest},
		{name: "digest mismatch", eventID: eventID, digest: strings.Repeat("d", 64)},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := evaluator.WithActiveWatchWakeGrant(context.Background(), grantID, test.eventID, test.digest, func() error {
				callbackCalls++
				return nil
			})
			if !errors.Is(err, outbox.ErrGrantDenied) || !errors.Is(err, outbox.ErrEventConflict) {
				t.Errorf("WithActiveWatchWakeGrant(%s) error = %v, want grant denial and event conflict", test.name, err)
			}
		})
	}
	if callbackCalls != 0 {
		t.Errorf("callback calls after owner/event/digest mismatch = %d, want zero", callbackCalls)
	}
}

func TestWatchWakeGrantRejectsExpiryAndRevocation(t *testing.T) {
	t.Parallel()
	ownerID, evaluator, now := newWatchWakeGrantEvaluator(t)
	eventID, digest := validWatchWakeGrantBinding()
	expiringGrantID, err := evaluator.Grant(ownerID, eventID, digest)
	if err != nil {
		t.Fatalf("WatchWakeGrantEvaluator.Grant(expiring) error = %v, want nil", err)
	}
	*now = now.Add(WatchWakeGrantLifetime)
	callbackCalls := 0
	if err := evaluator.WithActiveWatchWakeGrant(context.Background(), expiringGrantID, eventID, digest, func() error {
		callbackCalls++
		return nil
	}); !errors.Is(err, outbox.ErrGrantDenied) || !errors.Is(err, outbox.ErrGrantExpired) {
		t.Errorf("WithActiveWatchWakeGrant(expired) error = %v, want grant denial and expiry", err)
	}
	if callbackCalls != 0 {
		t.Fatalf("callback calls for expired grant = %d, want zero", callbackCalls)
	}

	*now = time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	activeGrantID, err := evaluator.Grant(ownerID, eventID, digest)
	if err != nil {
		t.Fatalf("WatchWakeGrantEvaluator.Grant(active) error = %v, want nil", err)
	}
	if err := evaluator.Revoke(ownerID, activeGrantID); err != nil {
		t.Fatalf("WatchWakeGrantEvaluator.Revoke(active) error = %v, want nil", err)
	}
	if err := evaluator.Revoke(ownerID, activeGrantID); err != nil {
		t.Errorf("WatchWakeGrantEvaluator.Revoke(replay) error = %v, want idempotent nil", err)
	}
	if err := evaluator.WithActiveWatchWakeGrant(context.Background(), activeGrantID, eventID, digest, func() error {
		callbackCalls++
		return nil
	}); !errors.Is(err, outbox.ErrGrantDenied) || !errors.Is(err, outbox.ErrGrantRevoked) {
		t.Errorf("WithActiveWatchWakeGrant(revoked) error = %v, want grant denial and revocation", err)
	}
	if callbackCalls != 0 {
		t.Errorf("callback calls for revoked grant = %d, want zero", callbackCalls)
	}
}

func TestWatchWakeGrantAllowsExactRetryAfterCallbackFailure(t *testing.T) {
	t.Parallel()
	ownerID, evaluator, _ := newWatchWakeGrantEvaluator(t)
	eventID, digest := validWatchWakeGrantBinding()
	grantID, err := evaluator.Grant(ownerID, eventID, digest)
	if err != nil {
		t.Fatalf("WatchWakeGrantEvaluator.Grant() error = %v, want nil", err)
	}
	callbackErr := errors.New("synthetic delivery failure")
	callbackCalls := 0
	if err := evaluator.WithActiveWatchWakeGrant(context.Background(), grantID, eventID, digest, func() error {
		callbackCalls++
		return callbackErr
	}); !errors.Is(err, callbackErr) {
		t.Fatalf("WithActiveWatchWakeGrant(failing callback) error = %v, want callback error", err)
	}
	if err := evaluator.WithActiveWatchWakeGrant(context.Background(), grantID, eventID, digest, func() error {
		callbackCalls++
		return nil
	}); err != nil {
		t.Errorf("WithActiveWatchWakeGrant(exact retry after failure) error = %v, want nil", err)
	}
	if callbackCalls != 2 {
		t.Errorf("callback calls after exact retry = %d, want two", callbackCalls)
	}
}

func TestWatchWakeGrantHonorsCancellationWithoutInvokingCallback(t *testing.T) {
	t.Parallel()
	ownerID, evaluator, _ := newWatchWakeGrantEvaluator(t)
	eventID, digest := validWatchWakeGrantBinding()
	grantID, err := evaluator.Grant(ownerID, eventID, digest)
	if err != nil {
		t.Fatalf("WatchWakeGrantEvaluator.Grant() error = %v, want nil", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	callbackCalls := 0
	if err := evaluator.WithActiveWatchWakeGrant(ctx, grantID, eventID, digest, func() error {
		callbackCalls++
		return nil
	}); !errors.Is(err, context.Canceled) {
		t.Errorf("WithActiveWatchWakeGrant(cancelled) error = %v, want context.Canceled", err)
	}
	if err := evaluator.WithActiveWatchWakeGrant(context.Background(), grantID, eventID, digest, func() error {
		callbackCalls++
		return nil
	}); err != nil {
		t.Errorf("WithActiveWatchWakeGrant(after cancellation) error = %v, want exact retry to remain active", err)
	}
	if callbackCalls != 1 {
		t.Errorf("callback calls after cancelled authorization = %d, want one", callbackCalls)
	}
}

func TestWatchWakeGrantRevocationWaitsForActiveCallback(t *testing.T) {
	t.Parallel()
	ownerID, evaluator, _ := newWatchWakeGrantEvaluator(t)
	eventID, digest := validWatchWakeGrantBinding()
	grantID, err := evaluator.Grant(ownerID, eventID, digest)
	if err != nil {
		t.Fatalf("WatchWakeGrantEvaluator.Grant() error = %v, want nil", err)
	}
	callbackStarted := make(chan struct{})
	callbackRelease := make(chan struct{})
	verifyDone := make(chan error, 1)
	go func() {
		verifyDone <- evaluator.WithActiveWatchWakeGrant(context.Background(), grantID, eventID, digest, func() error {
			close(callbackStarted)
			<-callbackRelease
			return nil
		})
	}()
	select {
	case <-callbackStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("authorization callback did not start")
	}

	revokeStarted := make(chan struct{})
	revokeDone := make(chan error, 1)
	go func() {
		close(revokeStarted)
		revokeDone <- evaluator.Revoke(ownerID, grantID)
	}()
	<-revokeStarted
	select {
	case err := <-revokeDone:
		t.Fatalf("Revoke returned while delivery callback was active: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(callbackRelease)
	if err := <-verifyDone; err != nil {
		t.Errorf("WithActiveWatchWakeGrant(active callback) error = %v, want nil", err)
	}
	if err := <-revokeDone; err != nil {
		t.Errorf("WatchWakeGrantEvaluator.Revoke(after callback) error = %v, want nil", err)
	}
	if err := evaluator.WithActiveWatchWakeGrant(context.Background(), grantID, eventID, digest, func() error { return nil }); !errors.Is(err, outbox.ErrGrantRevoked) {
		t.Errorf("WithActiveWatchWakeGrant(after serialized revoke) error = %v, want ErrGrantRevoked", err)
	}
}

func TestWatchWakeGrantEvaluatorRedactsStateFromJSONAndFormatting(t *testing.T) {
	t.Parallel()
	ownerID, evaluator, _ := newWatchWakeGrantEvaluator(t)
	eventID, digest := validWatchWakeGrantBinding()
	grantID, err := evaluator.Grant(ownerID, eventID, digest)
	if err != nil {
		t.Fatalf("WatchWakeGrantEvaluator.Grant() error = %v, want nil", err)
	}
	encoded, err := json.Marshal(evaluator)
	if err != nil {
		t.Fatalf("json.Marshal(evaluator) error = %v, want nil", err)
	}
	formatted := fmt.Sprintf("%+v %#v", evaluator, evaluator)
	for _, value := range []string{ownerID, grantID, eventID, digest} {
		if strings.Contains(string(encoded), value) || strings.Contains(formatted, value) {
			t.Errorf("evaluator serialization or formatting exposed bound grant data")
		}
	}
}

func newWatchWakeGrantEvaluator(t *testing.T) (string, *WatchWakeGrantEvaluator, *time.Time) {
	t.Helper()
	ownerID := "bhg-owner:" + strings.Repeat("a", 64)
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	evaluator, err := NewWatchWakeGrantEvaluatorWithClock(ownerID, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewWatchWakeGrantEvaluatorWithClock() error = %v, want nil", err)
	}
	return ownerID, evaluator, &now
}

func validWatchWakeGrantBinding() (string, string) {
	return "watch-event:" + strings.Repeat("1", 64), strings.Repeat("2", 64)
}
