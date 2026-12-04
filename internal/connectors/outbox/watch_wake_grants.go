package outbox

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

var (
	ErrInvalidGrant       = errors.New("Watch wake grant record is invalid")
	ErrGrantNotFound      = errors.New("Watch wake grant was not found")
	ErrGrantOwnerMismatch = errors.New("Watch wake grant owner does not match")
	ErrGrantConflict      = errors.New("Watch wake grant reference is bound to different data")
)

// WatchWakeGrantCallbackError marks an error returned by an authorized local
// operation so evaluators do not misclassify it as an authorization failure.
// Its displayed text is redacted; errors.Is and errors.As can still inspect
// the underlying cause.
type WatchWakeGrantCallbackError struct {
	cause error
}

func (err *WatchWakeGrantCallbackError) Error() string {
	return "Watch wake grant callback failed"
}

func (err *WatchWakeGrantCallbackError) Unwrap() error {
	if err == nil {
		return nil
	}
	return err.cause
}

// WrapWatchWakeGrantCallbackError distinguishes an operation failure from a
// grant lookup or policy failure. A nil cause stays nil.
func WrapWatchWakeGrantCallbackError(cause error) error {
	if cause == nil {
		return nil
	}
	return &WatchWakeGrantCallbackError{cause: cause}
}

// WatchWakeGrant stores only an opaque grant ID, owner ID, canonical event
// identity, expiry, and revocation state. The fields are omitted from JSON to
// avoid accidental disclosure of bearer references or owner metadata.
type WatchWakeGrant struct {
	GrantID       string    `json:"-"`
	OwnerID       string    `json:"-"`
	EventID       string    `json:"-"`
	ContentSHA256 string    `json:"-"`
	ExpiresAt     time.Time `json:"-"`
	Revoked       bool      `json:"-"`
}

// Validate checks the stable opaque ID formats and required expiry. It does
// not infer an owner identity; callers must supply the service-derived value.
func (grant WatchWakeGrant) Validate() error {
	if !validGrantID(grant.GrantID) || !ValidWatchWakeOwnerID(grant.OwnerID) ||
		!validWatchWakeEventID(grant.EventID) || !validDigest(grant.ContentSHA256) || grant.ExpiresAt.IsZero() {
		return ErrInvalidGrant
	}
	return nil
}

func (WatchWakeGrant) String() string {
	return "WatchWakeGrant{state:[redacted]}"
}

func (grant WatchWakeGrant) GoString() string {
	return grant.String()
}

// ValidWatchWakeOwnerID reports whether ownerID uses the opaque ID form
// produced by the service-owned owner manager.
func ValidWatchWakeOwnerID(ownerID string) bool {
	const prefix = "bhg-owner:"
	if !strings.HasPrefix(ownerID, prefix) || len(ownerID) != len(prefix)+64 || ownerID != strings.ToLower(ownerID) {
		return false
	}
	decoded, err := hex.DecodeString(ownerID[len(prefix):])
	return err == nil && len(decoded) == 32
}

// ValidWatchWakeGrantID reports whether grantID is a canonical opaque grant
// reference accepted by the outbox grant contract.
func ValidWatchWakeGrantID(grantID string) bool {
	return validGrantID(grantID)
}

// ValidWatchWakeEventID reports whether eventID is a canonical Watch event
// reference accepted by the outbox contract.
func ValidWatchWakeEventID(eventID string) bool {
	return validWatchWakeEventID(eventID)
}

// ValidWatchWakeDigest reports whether digest is a canonical SHA-256 digest.
func ValidWatchWakeDigest(digest string) bool {
	return validDigest(digest)
}

func validWatchWakeEventID(value string) bool {
	const prefix = "watch-event:"
	if !strings.HasPrefix(value, prefix) || len(value) != len(prefix)+64 {
		return false
	}
	return validDigest(value[len(prefix):])
}

// WatchWakeGrantStore persists owner-bound grant state. WithActive must
// serialize revocation against operation and invoke operation only for the
// exact active owner/event/digest tuple before expiry. operation must be local,
// bounded work; it may not call a provider or re-enter this grant store.
type WatchWakeGrantStore interface {
	CreateWatchWakeGrant(context.Context, WatchWakeGrant) error
	WithActiveWatchWakeGrant(context.Context, string, string, string, string, time.Time, func() error) error
	RevokeWatchWakeGrant(context.Context, string, string) error
}
