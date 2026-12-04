// Package googlecalendar implements a bounded, read-only Google Calendar
// adapter. OAuth credentials must remain in the protected credential store.
package googlecalendar

import (
	"context"
	"errors"
	"time"
)

const (
	ProviderID                = "google_calendar"
	ScopeCalendarListReadOnly = "https://www.googleapis.com/auth/calendar.calendarlist.readonly"
	ScopeEventsReadOnly       = "https://www.googleapis.com/auth/calendar.events.readonly"
	DefaultWindow             = 14 * 24 * time.Hour
	MaxWindow                 = 31 * 24 * time.Hour
	MaxCalendarOptions        = 100
	MaxEvents                 = 400
)

const OAuthScope = ScopeCalendarListReadOnly + " " + ScopeEventsReadOnly

var (
	ErrUnavailable                       = errors.New("Google Calendar is unavailable")
	ErrProtectedCredentialUnavailable    = errors.New("protected Google Calendar credential storage is unavailable")
	ErrOwnerSessionInvalid               = errors.New("the initiating BHG owner session is no longer valid")
	ErrConnectInProgress                 = errors.New("a Google Calendar connection flow is already in progress")
	ErrConnectFlowNotFound               = errors.New("Google Calendar connection flow was not found")
	ErrConnectFlowExpired                = errors.New("Google Calendar connection flow expired; start a new connection")
	ErrConnectFlowCancelled              = errors.New("Google Calendar connection flow was cancelled")
	ErrDisconnectRequired                = errors.New("disconnect Google Calendar before switching accounts")
	ErrCallbackRejected                  = errors.New("Google Calendar authorization callback was rejected")
	ErrConsentDenied                     = errors.New("Google Calendar consent was cancelled or denied")
	ErrScopeMismatch                     = errors.New("Google granted permissions outside the requested Calendar read-only scopes")
	ErrRefreshTokenMissing               = errors.New("Google did not provide an offline refresh token; reconnect with owner consent")
	ErrConsentRequired                   = errors.New("Google Calendar authorization expired or was revoked; owner consent is required")
	ErrNotConnected                      = errors.New("Google Calendar is not connected for this owner")
	ErrCalendarNotSelected               = errors.New("choose one Google Calendar before refreshing events")
	ErrCalendarUnavailable               = errors.New("the selected Google Calendar is no longer available")
	ErrCalendarListIncomplete            = errors.New("Google returned an incomplete Calendar list beyond the supported limit")
	ErrSelectionInvalid                  = errors.New("the selected Google Calendar is invalid or outside the supported bounds")
	ErrWindowInvalid                     = errors.New("the Google Calendar event window is invalid or outside the supported bounds")
	ErrProviderResponseInvalid           = errors.New("Google returned an invalid Calendar response")
	ErrProviderUnavailable               = errors.New("Google Calendar is temporarily unavailable")
	ErrAuthorizationURLHandoffInProgress = errors.New("Google consent browser handoff is already in progress")
	ErrAuthorizationURLAlreadyOpened     = errors.New("Google consent browser handoff was already opened")
	ErrAuthorizationURLHandoffFailed     = errors.New("Google consent browser handoff failed")
)

// BrowserOpener launches only the system browser. Implementations must not log
// the OAuth URL because it contains short-lived authorization state.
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

type OwnerSession struct {
	OwnerID   string
	SessionID string
}

type OwnerSessionValidator interface {
	ValidateOwnerSession(context.Context, OwnerSession) error
}

type OwnerSessionCommitLease interface {
	WithValidOwnerSession(context.Context, OwnerSession, func() error) error
}

type OAuthFlow struct {
	ID        string    `json:"flow_id"`
	Scope     string    `json:"scope"`
	ExpiresAt time.Time `json:"expires_at"`
}

type PermissionState string

const (
	PermissionConnected         PermissionState = "connected"
	PermissionReconsentRequired PermissionState = "reconsent_required"
)

type AccountView struct {
	Connected               bool            `json:"connected"`
	Scope                   string          `json:"scope,omitempty"`
	Permission              PermissionState `json:"permission,omitempty"`
	ConnectedAt             time.Time       `json:"connected_at,omitempty"`
	SelectedCalendarHandle  string          `json:"selected_calendar_handle,omitempty"`
	SelectedCalendarSummary string          `json:"selected_calendar_summary,omitempty"`
}

type CalendarOption struct {
	Handle   string `json:"handle"`
	Summary  string `json:"summary"`
	Primary  bool   `json:"primary"`
	ReadOnly bool   `json:"read_only"`
}

type CalendarSelection struct {
	Handle  string `json:"handle"`
	Summary string `json:"summary"`
}

// Event is the privacy-bounded projection consumed by Life Pulse. It omits
// descriptions, attendees, organizers, HTML, links, and raw Google IDs.
type Event struct {
	ID                    string `json:"id"`
	Title                 string `json:"title"`
	Location              string `json:"location"`
	StartsAt              string `json:"startsAt"`
	EndsAt                string `json:"endsAt"`
	SourceDigest          string `json:"sourceDigest"`
	UIDFingerprint        string `json:"uidFingerprint"`
	Sequence              *int64 `json:"sequence"`
	Status                string `json:"status"`
	Recurring             bool   `json:"recurring"`
	Transparent           bool   `json:"transparent"`
	StartDate             string `json:"startDate"`
	StartTime             string `json:"startTime"`
	TimeZone              string `json:"timeZone"`
	DurationMinutes       *int   `json:"durationMinutes"`
	EligibleForPlan       bool   `json:"eligibleForPlan"`
	PlanEligibilityReason string `json:"planEligibilityReason"`
}

type EventPage struct {
	Events        []Event           `json:"events"`
	Calendar      CalendarSelection `json:"calendar"`
	TimeMin       time.Time         `json:"time_min"`
	TimeMax       time.Time         `json:"time_max"`
	FetchedAt     time.Time         `json:"fetched_at"`
	MoreAvailable bool              `json:"more_available"`
}

type DisconnectResult struct {
	Disconnected    bool   `json:"disconnected"`
	ProviderRevoked bool   `json:"provider_revoked"`
	RevokeFollowUp  string `json:"revoke_follow_up,omitempty"`
}
