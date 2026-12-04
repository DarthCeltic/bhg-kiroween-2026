package authority

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/outbox"
)

// WatchWakeGrantLifetime bounds the interval between grant creation and exact
// event use or replay.
const WatchWakeGrantLifetime = 2 * time.Minute

var (
	// ErrWatchWakeGrantInvalid reports malformed owner or event binding data.
	ErrWatchWakeGrantInvalid = errors.New("Watch wake grant request is invalid")
	// ErrWatchWakeGrantNotFound reports an unknown opaque outbox grant reference.
	ErrWatchWakeGrantNotFound = errors.New("Watch wake grant was not found")
	// ErrWatchWakeGrantOwnerMismatch reports cross-owner grant use or revocation.
	ErrWatchWakeGrantOwnerMismatch = errors.New("Watch wake grant owner does not match the service owner")
)

type watchWakeGrant struct {
	ownerID       string
	eventID       string
	contentSHA256 string
	expiresAt     time.Time
	revoked       bool
}

// WatchWakeGrantEvaluator authorizes one exact Watch event for one service
// owner. Exact retries remain valid until expiry or revocation so the outbox
// can enqueue, deliver, and reconcile the same logical event idempotently.
// Its state is session-memory only and is not a durable grant store.
type WatchWakeGrantEvaluator struct {
	mu         sync.Mutex
	ownerID    string
	now        func() time.Time
	grants     map[string]watchWakeGrant
	grantStore outbox.WatchWakeGrantStore
}

var _ outbox.GrantVerifier = (*WatchWakeGrantEvaluator)(nil)

// NewWatchWakeGrantEvaluator binds the evaluator to an opaque owner ID derived
// by the service, such as ownerauth.Manager.OwnerID(). The outbox grant ID is
// an opaque lookup reference; evaluator state is never serialized or logged.
func NewWatchWakeGrantEvaluator(serviceOwnerID string) (*WatchWakeGrantEvaluator, error) {
	return NewWatchWakeGrantEvaluatorWithClock(serviceOwnerID, time.Now)
}

// NewWatchWakeGrantEvaluatorWithClock accepts a trusted clock for tests and
// deterministic session-local expiry checks.
func NewWatchWakeGrantEvaluatorWithClock(serviceOwnerID string, now func() time.Time) (*WatchWakeGrantEvaluator, error) {
	if !validServiceOwnerID(serviceOwnerID) {
		return nil, ErrWatchWakeGrantInvalid
	}
	if now == nil {
		now = time.Now
	}
	return &WatchWakeGrantEvaluator{
		ownerID: serviceOwnerID,
		now:     now,
		grants:  make(map[string]watchWakeGrant),
	}, nil
}

// NewWatchWakeGrantEvaluatorWithStore binds exact Watch grants to a persisted
// synthetic store. The store serializes revocation against the active callback;
// product durability and multi-process coordination remain unqualified.
func NewWatchWakeGrantEvaluatorWithStore(serviceOwnerID string, grantStore outbox.WatchWakeGrantStore, now func() time.Time) (*WatchWakeGrantEvaluator, error) {
	if !validServiceOwnerID(serviceOwnerID) || grantStore == nil {
		return nil, ErrWatchWakeGrantInvalid
	}
	if now == nil {
		now = time.Now
	}
	return &WatchWakeGrantEvaluator{
		ownerID:    serviceOwnerID,
		now:        now,
		grants:     make(map[string]watchWakeGrant),
		grantStore: grantStore,
	}, nil
}

// Grant binds an opaque outbox grant ID to the service-derived owner and one
// exact event/digest pair. The owner argument must come from the service's
// owner identity source; caller-selected identities fail closed.
func (evaluator *WatchWakeGrantEvaluator) Grant(ownerID, eventID, contentSHA256 string) (string, error) {
	return evaluator.GrantWithContext(context.Background(), ownerID, eventID, contentSHA256)
}

// GrantWithContext creates an opaque capability for one exact event and
// persists it when the evaluator was constructed with a grant store.
func (evaluator *WatchWakeGrantEvaluator) GrantWithContext(ctx context.Context, ownerID, eventID, contentSHA256 string) (string, error) {
	if evaluator == nil || evaluator.now == nil || evaluator.grants == nil {
		return "", ErrWatchWakeGrantInvalid
	}
	if ctx == nil {
		return "", ErrWatchWakeGrantInvalid
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if ownerID != evaluator.ownerID {
		return "", ErrWatchWakeGrantOwnerMismatch
	}
	if !validWatchWakeEventID(eventID) || !validWatchWakeDigest(contentSHA256) {
		return "", ErrWatchWakeGrantInvalid
	}
	grantedAt := evaluator.now().UTC()
	if grantedAt.IsZero() {
		return "", ErrWatchWakeGrantInvalid
	}
	grantID, err := randomWatchWakeGrantID()
	if err != nil {
		return "", fmt.Errorf("create Watch wake grant reference: %w", err)
	}
	grant := watchWakeGrant{
		ownerID:       evaluator.ownerID,
		eventID:       eventID,
		contentSHA256: contentSHA256,
		expiresAt:     grantedAt.Add(WatchWakeGrantLifetime),
	}
	if evaluator.grantStore != nil {
		if err := evaluator.grantStore.CreateWatchWakeGrant(ctx, outbox.WatchWakeGrant{
			GrantID: grantID, OwnerID: grant.ownerID, EventID: grant.eventID,
			ContentSHA256: grant.contentSHA256, ExpiresAt: grant.expiresAt,
		}); err != nil {
			return "", mapWatchWakeGrantStoreError(err)
		}
		return grantID, nil
	}

	evaluator.mu.Lock()
	defer evaluator.mu.Unlock()
	if _, exists := evaluator.grants[grantID]; exists {
		return "", ErrWatchWakeGrantInvalid
	}
	evaluator.grants[grantID] = grant
	return grantID, nil
}

// Revoke invalidates one owner's exact grant. It shares the evaluator lock
// with WithActiveWatchWakeGrant, so revocation waits for an active callback and
// no later callback can start after revocation returns.
func (evaluator *WatchWakeGrantEvaluator) Revoke(ownerID, grantID string) error {
	return evaluator.RevokeWithContext(context.Background(), ownerID, grantID)
}

// RevokeWithContext persists revocation when the evaluator has a durable
// synthetic grant store.
func (evaluator *WatchWakeGrantEvaluator) RevokeWithContext(ctx context.Context, ownerID, grantID string) error {
	if evaluator == nil || evaluator.grants == nil {
		return ErrWatchWakeGrantNotFound
	}
	if ctx == nil {
		return ErrWatchWakeGrantInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if ownerID != evaluator.ownerID {
		return ErrWatchWakeGrantOwnerMismatch
	}
	if !validWatchWakeGrantID(grantID) {
		return ErrWatchWakeGrantNotFound
	}
	if evaluator.grantStore != nil {
		return mapWatchWakeGrantStoreError(evaluator.grantStore.RevokeWatchWakeGrant(ctx, ownerID, grantID))
	}
	evaluator.mu.Lock()
	defer evaluator.mu.Unlock()
	grant, ok := evaluator.grants[grantID]
	if !ok {
		return ErrWatchWakeGrantNotFound
	}
	if grant.ownerID != ownerID {
		return ErrWatchWakeGrantOwnerMismatch
	}
	grant.revoked = true
	evaluator.grants[grantID] = grant
	return nil
}

// WithActiveWatchWakeGrant serializes exact-event authorization and revocation
// against operation. The callback runs while the evaluator lock is held; exact
// retries for this same logical event are allowed after callback errors.
func (evaluator *WatchWakeGrantEvaluator) WithActiveWatchWakeGrant(ctx context.Context, grantID, eventID, contentSHA256 string, operation func() error) error {
	if evaluator == nil || evaluator.grants == nil || ctx == nil || operation == nil {
		return errors.Join(outbox.ErrGrantDenied, ErrWatchWakeGrantInvalid)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validWatchWakeGrantID(grantID) {
		return errors.Join(outbox.ErrGrantDenied, ErrWatchWakeGrantNotFound)
	}
	if !validWatchWakeEventID(eventID) || !validWatchWakeDigest(contentSHA256) {
		return errors.Join(outbox.ErrGrantDenied, ErrWatchWakeGrantInvalid)
	}
	if evaluator.grantStore != nil {
		return mapWatchWakeGrantStoreError(evaluator.grantStore.WithActiveWatchWakeGrant(ctx, grantID, evaluator.ownerID, eventID, contentSHA256, evaluator.now().UTC(), operation))
	}

	evaluator.mu.Lock()
	defer evaluator.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	grant, ok := evaluator.grants[grantID]
	if !ok {
		return errors.Join(outbox.ErrGrantDenied, ErrWatchWakeGrantNotFound)
	}
	if grant.ownerID != evaluator.ownerID {
		return errors.Join(outbox.ErrGrantDenied, ErrWatchWakeGrantOwnerMismatch)
	}
	if eventID != grant.eventID || contentSHA256 != grant.contentSHA256 {
		return errors.Join(outbox.ErrGrantDenied, outbox.ErrEventConflict)
	}
	if grant.revoked {
		return errors.Join(outbox.ErrGrantDenied, outbox.ErrGrantRevoked)
	}
	if !evaluator.now().Before(grant.expiresAt) {
		return errors.Join(outbox.ErrGrantDenied, outbox.ErrGrantExpired)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return operation()
}

func mapWatchWakeGrantStoreError(err error) error {
	var callbackError *outbox.WatchWakeGrantCallbackError
	if errors.As(err, &callbackError) {
		return errors.Unwrap(callbackError)
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, outbox.ErrGrantNotFound):
		return errors.Join(outbox.ErrGrantDenied, ErrWatchWakeGrantNotFound)
	case errors.Is(err, outbox.ErrGrantOwnerMismatch):
		return errors.Join(outbox.ErrGrantDenied, ErrWatchWakeGrantOwnerMismatch)
	case errors.Is(err, outbox.ErrGrantConflict):
		return errors.Join(outbox.ErrGrantDenied, outbox.ErrEventConflict)
	case errors.Is(err, outbox.ErrInvalidGrant):
		return errors.Join(outbox.ErrGrantDenied, ErrWatchWakeGrantInvalid)
	case errors.Is(err, outbox.ErrGrantExpired), errors.Is(err, outbox.ErrGrantRevoked), errors.Is(err, outbox.ErrEventConflict), errors.Is(err, outbox.ErrRepositoryCorrupt):
		return errors.Join(outbox.ErrGrantDenied, err)
	default:
		return err
	}
}

// String and GoString prevent accidental formatting of owner-bound grant state.
func (*WatchWakeGrantEvaluator) String() string {
	return "WatchWakeGrantEvaluator{state:[redacted]}"
}

func (evaluator *WatchWakeGrantEvaluator) GoString() string {
	return evaluator.String()
}

func validServiceOwnerID(value string) bool {
	return outbox.ValidWatchWakeOwnerID(value)
}

func validWatchWakeGrantID(value string) bool {
	return outbox.ValidWatchWakeGrantID(value)
}

func validWatchWakeEventID(value string) bool {
	return outbox.ValidWatchWakeEventID(value)
}

func validWatchWakeDigest(value string) bool {
	return outbox.ValidWatchWakeDigest(value)
}

func randomWatchWakeGrantID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return "grant_" + hex.EncodeToString(value[:]), nil
}
