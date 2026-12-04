package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/googlecalendar"
)

// GoogleCalendarService exposes a bounded read-only Google Calendar surface.
// It deliberately has no provider write or event mutation methods.
type GoogleCalendarService interface {
	StartConnect(context.Context, googlecalendar.OwnerSession) (googlecalendar.OAuthFlow, error)
	WaitConnect(context.Context, googlecalendar.OwnerSession, string) (googlecalendar.AccountView, error)
	CancelConnect(context.Context, googlecalendar.OwnerSession, string) error
	Account(context.Context, googlecalendar.OwnerSession) (googlecalendar.AccountView, error)
	Disconnect(context.Context, googlecalendar.OwnerSession) (googlecalendar.DisconnectResult, error)
	Calendars(context.Context, googlecalendar.OwnerSession) ([]googlecalendar.CalendarOption, error)
	SelectCalendar(context.Context, googlecalendar.OwnerSession, string) (googlecalendar.CalendarSelection, error)
	Events(context.Context, googlecalendar.OwnerSession, time.Time, time.Time) (googlecalendar.EventPage, error)
}

// GoogleCalendarOwnerSessionResolver derives owner identity from the trusted
// service session. Renderer-supplied owner identifiers are never accepted.
type GoogleCalendarOwnerSessionResolver interface {
	ResolveGoogleCalendarOwnerSession(context.Context, *http.Request) (googlecalendar.OwnerSession, error)
}

type googleCalendarAccountResponse struct {
	Connected bool                        `json:"connected"`
	Account   *googlecalendar.AccountView `json:"account,omitempty"`
}

type googleCalendarSelectionRequest struct {
	Handle string `json:"handle"`
}

type googleCalendarListResponse struct {
	Calendars []googlecalendar.CalendarOption `json:"calendars"`
}

// GoogleCalendarReadiness reports only capability-level setup state. It never
// exposes the configured OAuth client ID, registry path, account data, or
// provider credentials.
type GoogleCalendarReadiness struct {
	State          string                         `json:"state"`
	ReadyToConnect bool                           `json:"ready_to_connect"`
	FirstBlocker   string                         `json:"first_blocker,omitempty"`
	Steps          []GoogleCalendarReadinessStep `json:"steps"`
}

type GoogleCalendarReadinessStep struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Detail string `json:"detail"`
}

func blockedGoogleCalendarReadiness(blocker string) *GoogleCalendarReadiness {
	storageState, oauthState := "blocked", "not_started"
	firstBlocker := "protected_storage_qualification"
	if blocker == "desktop_oauth_client" {
		storageState, oauthState = "qualified", "blocked"
		firstBlocker = blocker
	}
	return &GoogleCalendarReadiness{
		State: "blocked", ReadyToConnect: false, FirstBlocker: firstBlocker,
		Steps: []GoogleCalendarReadinessStep{
			{ID: "protected_storage", State: storageState, Detail: "BHG must qualify the protected owner store, service identity, same-user isolation, recovery, and installed owner workflow before it can hold real calendar credentials."},
			{ID: "desktop_oauth_client", State: oauthState, Detail: "After protected storage qualifies, the service owner must configure an approved public Google OAuth Desktop client ID in the BHG service setup. BHG does not store a client secret."},
			{ID: "owner_consent", State: "not_started", Detail: "Then the owner can review and explicitly approve Google Calendar read-only access before any provider read."},
		},
	}
}

func readyGoogleCalendarReadiness() *GoogleCalendarReadiness {
	return &GoogleCalendarReadiness{
		State: "ready_for_owner_consent", ReadyToConnect: true,
		Steps: []GoogleCalendarReadinessStep{
			{ID: "protected_storage", State: "qualified", Detail: "Protected owner storage and service composition are available for this capability."},
			{ID: "desktop_oauth_client", State: "configured", Detail: "The service has an approved public Google OAuth Desktop client configured."},
			{ID: "owner_consent", State: "required", Detail: "Review and explicitly approve Google Calendar read-only access before any provider read."},
		},
	}
}

// ConfigureGoogleCalendarAPI attaches the protected execution-plane client
// and the service-owned owner-session resolver before requests are served.
func ConfigureGoogleCalendarAPI(handler http.Handler, service GoogleCalendarService, sessions GoogleCalendarOwnerSessionResolver) error {
	wrapped, ok := handler.(*closeableHandler)
	if !ok || wrapped.api == nil || service == nil || sessions == nil {
		return errors.New("BHG Google Calendar API requires its local handler, protected connector, and trusted owner-session resolver")
	}
	wrapped.api.googleCalendar = service
	wrapped.api.googleCalendarSessions = sessions
	wrapped.api.googleCalendarUnavailableMessage = ""
	wrapped.api.googleCalendarReadiness = readyGoogleCalendarReadiness()
	return nil
}

// ConfigureGoogleCalendarUnavailable records a bounded status when the
// protected store exists but the public Desktop OAuth client ID is absent.
func ConfigureGoogleCalendarUnavailable(handler http.Handler, sessions GoogleCalendarOwnerSessionResolver, message string) error {
	wrapped, ok := handler.(*closeableHandler)
	message = strings.TrimSpace(message)
	if !ok || wrapped.api == nil || wrapped.api.googleCalendar != nil || sessions == nil || message == "" || len(message) > 512 || strings.ContainsAny(message, "\r\n\x00") {
		return errors.New("BHG Google Calendar unavailable status requires a trusted owner-session resolver and bounded message")
	}
	wrapped.api.googleCalendarSessions = sessions
	wrapped.api.googleCalendarUnavailableMessage = message
	wrapped.api.googleCalendarReadiness = blockedGoogleCalendarReadiness("desktop_oauth_client")
	return nil
}

func (h *Handler) googleCalendarReadinessStatus(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	readiness := h.googleCalendarReadiness
	if readiness == nil {
		readiness = blockedGoogleCalendarReadiness("protected_storage_qualification")
	}
	steps := append([]GoogleCalendarReadinessStep(nil), readiness.Steps...)
	writeJSON(w, http.StatusOK, GoogleCalendarReadiness{
		State: readiness.State, ReadyToConnect: readiness.ReadyToConnect,
		FirstBlocker: readiness.FirstBlocker, Steps: steps,
	})
}

func (h *Handler) withGoogleCalendarOwner(w http.ResponseWriter, r *http.Request, next func(googlecalendar.OwnerSession)) {
	w.Header().Set("Cache-Control", "no-store")
	if h.googleCalendar == nil || h.googleCalendarSessions == nil {
		message := h.googleCalendarUnavailableMessage
		if message == "" {
			message = "Google Calendar is unavailable until its protected connector and trusted owner session are configured"
		}
		writeError(w, http.StatusServiceUnavailable, message)
		return
	}
	owner, err := h.googleCalendarSessions.ResolveGoogleCalendarOwnerSession(r.Context(), r)
	if err != nil || strings.TrimSpace(owner.OwnerID) == "" || strings.TrimSpace(owner.SessionID) == "" {
		writeError(w, http.StatusUnauthorized, "verify the BHG owner session before using Google Calendar")
		return
	}
	next(owner)
}

func (h *Handler) googleCalendarAccount(w http.ResponseWriter, r *http.Request) {
	h.withGoogleCalendarOwner(w, r, func(owner googlecalendar.OwnerSession) {
		account, err := h.googleCalendar.Account(r.Context(), owner)
		if err != nil {
			writeGoogleCalendarError(w, err)
			return
		}
		response := googleCalendarAccountResponse{Connected: account.Connected}
		if account.Connected {
			response.Account = &account
		}
		writeJSON(w, http.StatusOK, response)
	})
}

func (h *Handler) googleCalendarStartConnect(w http.ResponseWriter, r *http.Request) {
	h.withGoogleCalendarOwner(w, r, func(owner googlecalendar.OwnerSession) {
		flow, err := h.googleCalendar.StartConnect(r.Context(), owner)
		if err != nil {
			writeGoogleCalendarError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, flow)
	})
}

func (h *Handler) googleCalendarWaitConnect(w http.ResponseWriter, r *http.Request) {
	h.withGoogleCalendarOwner(w, r, func(owner googlecalendar.OwnerSession) {
		account, err := h.googleCalendar.WaitConnect(r.Context(), owner, r.PathValue("flowID"))
		if err != nil {
			writeGoogleCalendarError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, googleCalendarAccountResponse{Connected: true, Account: &account})
	})
}

func (h *Handler) googleCalendarCancelConnect(w http.ResponseWriter, r *http.Request) {
	h.withGoogleCalendarOwner(w, r, func(owner googlecalendar.OwnerSession) {
		if err := h.googleCalendar.CancelConnect(r.Context(), owner, r.PathValue("flowID")); err != nil {
			writeGoogleCalendarError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func (h *Handler) googleCalendarDisconnect(w http.ResponseWriter, r *http.Request) {
	h.withGoogleCalendarOwner(w, r, func(owner googlecalendar.OwnerSession) {
		result, err := h.googleCalendar.Disconnect(r.Context(), owner)
		if err != nil {
			writeGoogleCalendarError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
}

func (h *Handler) googleCalendarListCalendars(w http.ResponseWriter, r *http.Request) {
	h.withGoogleCalendarOwner(w, r, func(owner googlecalendar.OwnerSession) {
		calendars, err := h.googleCalendar.Calendars(r.Context(), owner)
		if err != nil {
			writeGoogleCalendarError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, googleCalendarListResponse{Calendars: calendars})
	})
}

func (h *Handler) googleCalendarSelectCalendar(w http.ResponseWriter, r *http.Request) {
	h.withGoogleCalendarOwner(w, r, func(owner googlecalendar.OwnerSession) {
		var body googleCalendarSelectionRequest
		if !decodeStrictJSON(w, r, &body) {
			return
		}
		selection, err := h.googleCalendar.SelectCalendar(r.Context(), owner, body.Handle)
		if err != nil {
			writeGoogleCalendarError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, selection)
	})
}

func (h *Handler) googleCalendarEvents(w http.ResponseWriter, r *http.Request) {
	h.withGoogleCalendarOwner(w, r, func(owner googlecalendar.OwnerSession) {
		query := r.URL.Query()
		if len(query) != 2 || len(query["time_min"]) != 1 || len(query["time_max"]) != 1 {
			writeError(w, http.StatusBadRequest, "provide one RFC3339 time_min and time_max within the supported window")
			return
		}
		start, startErr := time.Parse(time.RFC3339, query.Get("time_min"))
		end, endErr := time.Parse(time.RFC3339, query.Get("time_max"))
		if startErr != nil || endErr != nil {
			writeError(w, http.StatusBadRequest, "provide RFC3339 time_min and time_max within the supported window")
			return
		}
		page, err := h.googleCalendar.Events(r.Context(), owner, start, end)
		if err != nil {
			writeGoogleCalendarError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, page)
	})
}

func writeGoogleCalendarError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, googlecalendar.ErrOwnerSessionInvalid):
		writeError(w, http.StatusUnauthorized, "verify the BHG owner session before using Google Calendar")
	case errors.Is(err, googlecalendar.ErrSelectionInvalid), errors.Is(err, googlecalendar.ErrWindowInvalid), errors.Is(err, googlecalendar.ErrCalendarNotSelected):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, googlecalendar.ErrConnectFlowNotFound), errors.Is(err, googlecalendar.ErrNotConnected), errors.Is(err, googlecalendar.ErrDisconnectRequired), errors.Is(err, googlecalendar.ErrCalendarUnavailable):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, googlecalendar.ErrConsentDenied):
		writeError(w, http.StatusForbidden, "Google Calendar consent was declined; no account was connected")
	case errors.Is(err, googlecalendar.ErrProviderUnavailable), errors.Is(err, googlecalendar.ErrCalendarListIncomplete):
		writeError(w, http.StatusBadGateway, err.Error())
	case errors.Is(err, googlecalendar.ErrUnavailable), errors.Is(err, googlecalendar.ErrProtectedCredentialUnavailable), errors.Is(err, googlecalendar.ErrConsentRequired):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	default:
		writeError(w, http.StatusBadGateway, "Google Calendar could not provide a valid bounded response")
	}
}
