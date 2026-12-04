// Package gmail implements a bounded, read-only Google Gmail adapter. It is
// deliberately separate from the synthetic connector, wake, and execution
// paths. Callers must provide protected credential and mailbox stores.
package gmail

import (
	"context"
	"errors"
	"time"
)

const (
	ProviderID        = "google_gmail"
	ScopeReadOnly     = "https://www.googleapis.com/auth/gmail.readonly"
	DefaultPageSize   = 20
	MaxPageSize       = 20
	MaxSelection      = 100
	MaxSelectionDays  = 365
	MaxQueryBytes     = 1024
	MaxLabelIDs       = 20
	MaxHistoryPages   = 10
	MaxHistoryThreads = 100
	MaxThreadMessages = 100
	MaxThreadBytes    = 2 << 20
)

const (
	HistoryResyncSelectionChanged = "selection_changed"
	HistoryResyncSelectionUnbound = "selection_unbound"
	HistoryResyncCursorExpired    = "cursor_expired"
)

var (
	ErrUnavailable                       = errors.New("Gmail connector is unavailable")
	ErrProtectedCredentialUnavailable    = errors.New("protected Gmail credential storage is unavailable")
	ErrProtectedMailboxUnavailable       = errors.New("protected Gmail mailbox storage is unavailable")
	ErrOwnerSessionInvalid               = errors.New("the initiating BHG owner session is no longer valid")
	ErrConnectInProgress                 = errors.New("a Gmail connection flow is already in progress")
	ErrConnectFlowNotFound               = errors.New("Gmail connection flow was not found")
	ErrConnectFlowExpired                = errors.New("Gmail connection flow expired; start a new connection")
	ErrConnectFlowCancelled              = errors.New("Gmail connection flow was cancelled")
	ErrDisconnectRequired                = errors.New("disconnect Gmail before switching accounts")
	ErrCallbackRejected                  = errors.New("Gmail authorization callback was rejected")
	ErrConsentDenied                     = errors.New("Google consent was cancelled or denied")
	ErrScopeMismatch                     = errors.New("Google granted a scope outside the requested Gmail read-only permission")
	ErrRefreshTokenMissing               = errors.New("Google did not provide an offline refresh token; reconnect with owner consent")
	ErrConsentRequired                   = errors.New("Google authorization expired or was revoked; owner consent is required")
	ErrPermissionDenied                  = errors.New("Gmail read permission is no longer available")
	ErrNotConnected                      = errors.New("Gmail is not connected for this owner")
	ErrSelectionInvalid                  = errors.New("Gmail selection is invalid or outside the supported bounds")
	ErrSelectionHandleInvalid            = errors.New("Gmail selection handle is invalid, stale, or belongs to another owner session")
	ErrHistoryCursorMissing              = errors.New("Gmail history cursor is unavailable; complete a bounded selection sync first")
	ErrHistoryCursorExpired              = errors.New("Gmail history cursor expired; a bounded resync under the current owner selection is required")
	ErrHistorySelectionUnsupported       = errors.New("incremental Gmail sync requires an explicit date and label selection without a free-form search query")
	ErrProviderResponseInvalid           = errors.New("Google returned an invalid Gmail response")
	ErrProviderUnavailable               = errors.New("Google Gmail service is temporarily unavailable")
	ErrThreadNoLongerAvailable           = errors.New("the selected Gmail thread is no longer available")
	ErrAttachmentsUnsupported            = errors.New("this Gmail thread includes attachments; BHG did not retain it")
	ErrSourceTooLarge                    = errors.New("selected Gmail source exceeds the supported size bound")
	ErrSourceNotFound                    = errors.New("the selected Gmail source is unavailable to this owner")
	ErrAuthorizationURLHandoffInProgress = errors.New("Google consent browser handoff is already in progress")
	ErrAuthorizationURLAlreadyOpened     = errors.New("Google consent browser handoff was already opened")
	ErrAuthorizationURLHandoffFailed     = errors.New("Google consent browser handoff failed")
)

// BrowserOpener delegates system-browser launching to the installed host.
// Implementations must not log the authorization URL.
type BrowserOpener interface {
	OpenURL(context.Context, string) error
}

// BrokeredAuthorizationURLHandoff marks a service-side opener that validates
// an authorization URL without launching it. The installed interactive broker
// later takes the URL from the exact owner-bound flow and launches it.
type BrokeredAuthorizationURLHandoff interface {
	BrowserOpener
	BrokeredAuthorizationURLHandoff()
}

// OwnerSessionValidator checks a service-created owner/session binding. The
// renderer must never be allowed to choose these values directly.
type OwnerSessionValidator interface {
	ValidateOwnerSession(context.Context, OwnerSession) error
}

// OwnerSessionCommitLease serializes final local OAuth credential/account and
// captured-source commits with owner-session revocation. The callback must
// contain only bounded protected-store writes; provider requests must finish
// before acquiring it.
type OwnerSessionCommitLease interface {
	WithValidOwnerSession(context.Context, OwnerSession, func() error) error
}

// OwnerSession identifies the authenticated owner session that initiated an
// operation. The exact session is revalidated during callback and at use time.
type OwnerSession struct {
	OwnerID   string
	SessionID string
}

type PermissionState string

const (
	PermissionConnected         PermissionState = "connected"
	PermissionReconsentRequired PermissionState = "reconsent_required"
	PermissionDisconnected      PermissionState = "disconnected"
)

// AccountView contains owner-visible connection metadata only; it never
// contains access or refresh tokens, OAuth state, or PKCE material.
type AccountView struct {
	Email         string          `json:"email"`
	Scope         string          `json:"scope"`
	Permission    PermissionState `json:"permission"`
	ConnectedAt   time.Time       `json:"connected_at"`
	Fingerprint   string          `json:"fingerprint"`
	RefreshStored bool            `json:"refresh_stored"`
}

// StoredAccount is sensitive and may only be read/written by a protected
// mailbox store. Fingerprint is a keyed, non-identifying digest of the Gmail
// account address; Email remains protected store data.
type StoredAccount struct {
	Email       string          `json:"email"`
	Fingerprint string          `json:"fingerprint"`
	History     HistoryState    `json:"history"`
	Permission  PermissionState `json:"permission"`
	ConnectedAt time.Time       `json:"connected_at"`
}

// OAuthFlow is safe to return to an owner-gated UI. It intentionally excludes
// the authorization URL, state, verifier, and callback address.
type OAuthFlow struct {
	ID        string    `json:"flow_id"`
	Scope     string    `json:"scope"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Selection is an exact owner-reviewed mailbox query. AttachmentPolicy is
// fixed by the adapter and attachments are never fetched.
type Selection struct {
	Query            string    `json:"query,omitempty"`
	LabelIDs         []string  `json:"label_ids,omitempty"`
	After            time.Time `json:"after"`
	Before           time.Time `json:"before"`
	MaxThreads       int       `json:"max_threads"`
	AttachmentPolicy string    `json:"attachment_policy"`
}

// DefaultSelection returns the required small initial review window.
func DefaultSelection(now time.Time) Selection {
	before := now.UTC()
	return Selection{
		After:            before.Add(-7 * 24 * time.Hour),
		Before:           before,
		MaxThreads:       DefaultPageSize,
		AttachmentPolicy: "excluded",
	}
}

type ThreadOption struct {
	Handle  string    `json:"thread_handle"`
	Subject string    `json:"subject"`
	From    string    `json:"from"`
	Date    time.Time `json:"date"`
	Snippet string    `json:"snippet"`
}

type ThreadPage struct {
	Threads          []ThreadOption `json:"threads"`
	NextPageHandle   string         `json:"next_page_handle,omitempty"`
	Selection        Selection      `json:"selection"`
	ListedTotal      int            `json:"listed_total"`
	SelectionLimit   int            `json:"selection_limit"`
	AttachmentPolicy string         `json:"attachment_policy"`
}

type MessageView struct {
	From       string    `json:"from"`
	Subject    string    `json:"subject"`
	Date       time.Time `json:"date"`
	BodyText   string    `json:"body_text"`
	MessageRef string    `json:"message_ref"`
}

type CapturedThread struct {
	SourceRef   string        `json:"source_ref"`
	SHA256      string        `json:"sha256"`
	RetrievedAt time.Time     `json:"retrieved_at"`
	Messages    []MessageView `json:"messages"`
	Duplicate   bool          `json:"duplicate"`
}

// StoredSourceSummary is a bounded, text-free index entry for an imported
// source. AccountFingerprint is a keyed pseudonymous account binding; it is
// needed for an exact subsequent read and is not a provider identifier.
type StoredSourceSummary struct {
	SourceRef          string    `json:"source_ref"`
	AccountFingerprint string    `json:"account_fingerprint"`
	SHA256             string    `json:"sha256"`
	RetrievedAt        time.Time `json:"retrieved_at"`
	ByteLength         int64     `json:"byte_length"`
	MessageCount       int       `json:"message_count"`
}

// SourceRecord is passed only from the adapter to a protected source store.
// RawResponse must be persisted byte-for-byte; DisplayMessages are inert text
// projections and remain untrusted imported content.
type SourceRecord struct {
	ProviderID         string        `json:"provider_id"`
	AccountFingerprint string        `json:"account_fingerprint"`
	ProviderThreadID   string        `json:"provider_thread_id"`
	ProviderMessageIDs []string      `json:"provider_message_ids"`
	RetrievedAt        time.Time     `json:"retrieved_at"`
	SHA256             string        `json:"sha256"`
	RawResponse        []byte        `json:"raw_response"`
	DisplayMessages    []MessageView `json:"display_messages"`
}

// ThreadCandidate is an internal provider ID paired with safe display fields.
// It must be written only to the protected selection store.
type ThreadCandidate struct {
	ProviderThreadID string
	Option           ThreadOption
}

// PageCursor contains Google's private pagination token and must remain in the
// protected mailbox store. Handle is an opaque value returned to the UI.
type PageCursor struct {
	Handle             string
	OwnerSessionID     string
	AccountFingerprint string
	Selection          Selection
	ProviderPageToken  string
	ListedTotal        int
	ExpiresAt          time.Time
}

// SelectedThread maps an opaque UI handle to an exact selected provider thread.
type SelectedThread struct {
	OwnerSessionID     string
	AccountFingerprint string
	ProviderThreadID   string
	Selection          Selection
	ExpiresAt          time.Time
}

// HistoryState keeps Google's history ID and pagination token in protected
// storage. PageToken must never be returned to the renderer.
type HistoryState struct {
	StartHistoryID   string   `json:"start_history_id"`
	PageToken        string   `json:"page_token,omitempty"`
	NextPageToken    string   `json:"next_page_token,omitempty"`
	TargetHistoryID  string   `json:"target_history_id,omitempty"`
	PendingThreadIDs []string `json:"pending_thread_ids,omitempty"`
	SelectionSHA256  string   `json:"selection_sha256,omitempty"`
}

type HistoryReceipt struct {
	Captured     int       `json:"captured"`
	Duplicates   int       `json:"duplicates"`
	More         bool      `json:"more_available"`
	FullResync   bool      `json:"full_resync"`
	ResyncReason string    `json:"resync_reason,omitempty"`
	SyncedAt     time.Time `json:"synced_at"`
}

// AccountStore stores connection metadata and clears only connector state on
// disconnect. Imported source records are deliberately retained.
type AccountStore interface {
	SaveConnectedAccount(context.Context, string, StoredAccount) error
	LoadConnectedAccount(context.Context, string) (StoredAccount, error)
	SetAccountPermission(context.Context, string, string, PermissionState) error
	ClearConnectionState(context.Context, string, string) error
}

// SelectionStore keeps provider IDs, exact selections, and Gmail page tokens
// inside the protected mailbox store. Handles are owner/session/account scoped.
type SelectionStore interface {
	SavePageCursor(context.Context, string, PageCursor) error
	LoadPageCursor(context.Context, string, string, string, string) (PageCursor, error)
	SaveThreadSelection(context.Context, string, string, string, string, SelectedThread) error
	LoadThreadSelection(context.Context, string, string, string, string) (SelectedThread, error)
	ClearSelections(context.Context, string, string) error
}

// SourceStore atomically deduplicates an immutable exact Gmail response by
// account, provider thread, and digest. The returned reference may be rendered
// only after owner/session authorization by the caller.
type SourceStore interface {
	SaveCapturedSource(context.Context, string, SourceRecord) (sourceRef string, duplicate bool, err error)
	ListCapturedSources(context.Context, string, int) ([]StoredSourceSummary, error)
	LoadCapturedSource(context.Context, string, string, string) (SourceRecord, error)
}

// HistoryStore atomically checkpoints a Gmail history page with its source
// captures. This lets process restarts resume without losing page tokens or
// advancing beyond uncommitted content.
type HistoryStore interface {
	LoadHistoryState(context.Context, string, string) (HistoryState, error)
	CommitHistoryPage(context.Context, string, string, HistoryState, HistoryState, []SourceRecord) (duplicates int, err error)
}

// ProtectedMailboxStore composes the product persistence boundaries required
// for real mailbox use. No memory or plaintext implementation is provided.
type ProtectedMailboxStore interface {
	AccountStore
	SelectionStore
	SourceStore
	HistoryStore
}
