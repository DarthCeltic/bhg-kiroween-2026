package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

var errGmailSourceReadbackMismatch = errors.New("Gmail stored source summary and readback do not match")

// GmailConnectService is the small OAuth-flow contract consumed by the API.
type GmailConnectService interface {
	StartConnect(context.Context, gmail.OwnerSession) (gmail.OAuthFlow, error)
	WaitConnect(context.Context, gmail.OwnerSession, string) (gmail.AccountView, error)
	CancelConnect(context.Context, gmail.OwnerSession, string) error
}

// GmailAccountService exposes only owner-scoped connection state and disconnect.
type GmailAccountService interface {
	Account(context.Context, gmail.OwnerSession) (gmail.AccountView, error)
	Disconnect(context.Context, gmail.OwnerSession) error
}

// GmailSourceService exposes bounded message selection, capture, sync, and
// source recovery. It deliberately has no write-to-mailbox operations.
type GmailSourceService interface {
	ListThreads(context.Context, gmail.OwnerSession, gmail.Selection) (gmail.ThreadPage, error)
	NextThreadPage(context.Context, gmail.OwnerSession, string) (gmail.ThreadPage, error)
	CaptureThread(context.Context, gmail.OwnerSession, string) (gmail.CapturedThread, error)
	SyncHistory(context.Context, gmail.OwnerSession, gmail.Selection) (gmail.HistoryReceipt, error)
	ListSources(context.Context, gmail.OwnerSession, int) ([]gmail.StoredSourceSummary, error)
	ReadSource(context.Context, gmail.OwnerSession, string, string) (gmail.CapturedThread, error)
}

// GmailService is the consumer-owned API dependency. Its operations remain
// unusable unless the execution host supplies qualified protected stores.
type GmailService interface {
	GmailConnectService
	GmailAccountService
	GmailSourceService
}

// GmailOwnerSessionResolver returns an owner/session established by the trusted
// host. It must ignore renderer-supplied owner IDs and session IDs.
type GmailOwnerSessionResolver interface {
	ResolveGmailOwnerSession(context.Context, *http.Request) (gmail.OwnerSession, error)
}

type gmailAccountResponse struct {
	Connected bool              `json:"connected"`
	Account   *gmailAccountView `json:"account,omitempty"`
}

// gmailAccountView contains only account metadata that the owner needs to
// review in the renderer. The keyed account fingerprint and credential-store
// status are service internals and stay inside the broker.
type gmailAccountView struct {
	Email       string                `json:"email"`
	Scope       string                `json:"scope"`
	Permission  gmail.PermissionState `json:"permission"`
	ConnectedAt string                `json:"connected_at"`
}

type gmailSourceSummary struct {
	SourceRef   string `json:"source_ref"`
	SHA256      string `json:"sha256"`
	RetrievedAt string `json:"retrieved_at"`
	ByteLength  int64  `json:"byte_length"`
	Messages    int    `json:"message_count"`
}

type gmailSourceListResponse struct {
	Sources []gmailSourceSummary `json:"sources"`
	Limit   int                  `json:"limit"`
}

type gmailSourceDetailResponse struct {
	Source gmailSourceSummary   `json:"source"`
	Thread gmail.CapturedThread `json:"thread"`
}

type gmailDisconnectResponse struct {
	Disconnected        bool `json:"disconnected"`
	RetainedSourceCount int  `json:"retained_source_count"`
	// At the index limit, the count is a lower bound even if the store holds
	// exactly that many sources. The consumer must present it as "at least".
	RetainedSourceCountCapped bool `json:"retained_source_count_capped"`
	ImportedSourcesRemain     bool `json:"imported_sources_remain"`
}

type gmailSourceWakeRequest struct {
	ConfirmReferenceOnly bool `json:"confirm_reference_only"`
}

type gmailSourceWakeResponse struct {
	SourceRef         string `json:"source_ref"`
	SourceSHA256      string `json:"source_sha256"`
	EventID           string `json:"event_id"`
	WakePayloadSHA256 string `json:"wake_payload_sha256"`
	WakeCount         int    `json:"wake_count"`
	Duplicate         bool   `json:"duplicate"`
	SessionOnly       bool   `json:"session_only"`
}

// ConfigureGmailAPI attaches the execution-plane Gmail client and trusted
// owner-session resolver before the HTTP handler starts serving requests.
// This does not qualify either dependency or open Gmail access by itself.
func ConfigureGmailAPI(handler http.Handler, client GmailService, sessions GmailOwnerSessionResolver) error {
	wrapped, ok := handler.(*closeableHandler)
	if !ok || wrapped.api == nil || client == nil || sessions == nil {
		return errors.New("BHG Gmail API requires its local closeable handler, protected client, and trusted owner-session resolver")
	}
	wrapped.api.gmail = client
	wrapped.api.gmailSessions = sessions
	wrapped.api.gmailUnavailableMessage = ""
	return nil
}

// ConfigureGmailUnavailable records an explicit capability-configuration
// state while leaving every Gmail operation unavailable. It is used when a
// protected store is available but the owner has not configured Google's
// public Desktop OAuth client ID. It does not configure a client or grant
// mailbox access.
func ConfigureGmailUnavailable(handler http.Handler, sessions GmailOwnerSessionResolver, message string) error {
	wrapped, ok := handler.(*closeableHandler)
	message = strings.TrimSpace(message)
	if !ok || wrapped.api == nil || wrapped.api.gmail != nil || sessions == nil || message == "" || len(message) > 512 || strings.ContainsAny(message, "\r\n\x00") {
		return errors.New("BHG Gmail unavailable status requires a trusted owner-session resolver and a bounded message")
	}
	wrapped.api.gmailSessions = sessions
	wrapped.api.gmailUnavailableMessage = message
	return nil
}

func (h *Handler) withGmailOwner(w http.ResponseWriter, r *http.Request, next func(gmail.OwnerSession)) {
	w.Header().Set("Cache-Control", "no-store")
	if h.gmail == nil || h.gmailSessions == nil {
		message := h.gmailUnavailableMessage
		if message == "" {
			message = "Gmail is unavailable until the protected connector and trusted owner session are configured"
		}
		writeError(w, http.StatusServiceUnavailable, message)
		return
	}
	owner, err := h.gmailSessions.ResolveGmailOwnerSession(r.Context(), r)
	if err != nil || strings.TrimSpace(owner.OwnerID) == "" || strings.TrimSpace(owner.SessionID) == "" {
		writeError(w, http.StatusUnauthorized, "verify the BHG owner session before using Gmail")
		return
	}
	next(owner)
}

func (h *Handler) gmailAccount(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		account, err := h.gmail.Account(r.Context(), owner)
		if errors.Is(err, gmail.ErrNotConnected) {
			writeJSON(w, http.StatusOK, gmailAccountResponse{Connected: false})
			return
		}
		if err != nil {
			writeGmailError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, gmailAccountResponse{Connected: true, Account: visibleGmailAccount(account)})
	})
}

func (h *Handler) gmailStartConnect(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		flow, err := h.gmail.StartConnect(r.Context(), owner)
		if err != nil {
			writeGmailError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, flow)
	})
}

func (h *Handler) gmailWaitConnect(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		account, err := h.gmail.WaitConnect(r.Context(), owner, r.PathValue("flowID"))
		if err != nil {
			writeGmailError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, gmailAccountResponse{Connected: true, Account: visibleGmailAccount(account)})
	})
}

func visibleGmailAccount(account gmail.AccountView) *gmailAccountView {
	return &gmailAccountView{
		Email: account.Email, Scope: account.Scope, Permission: account.Permission,
		ConnectedAt: account.ConnectedAt.UTC().Format("2006-01-02T15:04:05.999999999Z"),
	}
}

func (h *Handler) gmailCancelConnect(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		if err := h.gmail.CancelConnect(r.Context(), owner, r.PathValue("flowID")); err != nil {
			writeGmailError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func (h *Handler) gmailDisconnect(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		// DELETE is repeatable after a prior disconnect whose source-readback
		// response was lost. Still verify the retained BHG sources below.
		if err := h.gmail.Disconnect(r.Context(), owner); err != nil && !errors.Is(err, gmail.ErrNotConnected) {
			writeGmailError(w, err)
			return
		}
		sources, err := h.gmail.ListSources(r.Context(), owner, gmail.MaxSelection)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "Gmail was disconnected, but retained-source readback is unavailable; refresh the data area before retrying")
			return
		}
		writeJSON(w, http.StatusOK, gmailDisconnectResponse{
			Disconnected: true, RetainedSourceCount: len(sources),
			RetainedSourceCountCapped: len(sources) >= gmail.MaxSelection,
			ImportedSourcesRemain:     len(sources) > 0,
		})
	})
}

func (h *Handler) gmailListThreads(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		var selection gmail.Selection
		if !decodeStrictJSON(w, r, &selection) {
			return
		}
		page, err := h.gmail.ListThreads(r.Context(), owner, selection)
		if err != nil {
			writeGmailError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, page)
	})
}

func (h *Handler) gmailNextThreadPage(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		page, err := h.gmail.NextThreadPage(r.Context(), owner, r.PathValue("pageHandle"))
		if err != nil {
			writeGmailError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, page)
	})
}

func (h *Handler) gmailCaptureThread(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		thread, err := h.gmail.CaptureThread(r.Context(), owner, r.PathValue("threadHandle"))
		if err != nil {
			writeGmailError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, thread)
	})
}

func (h *Handler) gmailSyncHistory(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		var selection gmail.Selection
		if !decodeStrictJSON(w, r, &selection) {
			return
		}
		receipt, err := h.gmail.SyncHistory(r.Context(), owner, selection)
		if err != nil {
			writeGmailError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, receipt)
	})
}

func (h *Handler) gmailListSources(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		limit := 20
		if raw := r.URL.Query().Get("limit"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > gmail.MaxSelection {
				writeError(w, http.StatusBadRequest, "source list limit must be between 1 and 100")
				return
			}
			limit = parsed
		}
		sources, err := h.gmail.ListSources(r.Context(), owner, limit)
		if err != nil {
			writeGmailError(w, err)
			return
		}
		response := gmailSourceListResponse{Sources: make([]gmailSourceSummary, 0, len(sources)), Limit: limit}
		for _, source := range sources {
			response.Sources = append(response.Sources, sourceSummary(source))
		}
		writeJSON(w, http.StatusOK, response)
	})
}

func (h *Handler) gmailReadSource(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		source, thread, err := h.loadGmailStoredSource(r.Context(), owner, r.PathValue("sourceRef"))
		if err != nil {
			writeGmailSourceReadError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, gmailSourceDetailResponse{Source: sourceSummary(source), Thread: thread})
	})
}

func (h *Handler) gmailWakeSource(w http.ResponseWriter, r *http.Request) {
	h.withGmailOwner(w, r, func(owner gmail.OwnerSession) {
		var request gmailSourceWakeRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if !request.ConfirmReferenceOnly {
			writeError(w, http.StatusBadRequest, "explicit confirmation is required to queue metadata-only agent review")
			return
		}
		if h.wakes == nil {
			writeError(w, http.StatusServiceUnavailable, "the session wake queue is unavailable")
			return
		}

		sourceRef := r.PathValue("sourceRef")
		sources, err := h.gmail.ListSources(r.Context(), owner, gmail.MaxSelection)
		if err != nil {
			writeGmailError(w, err)
			return
		}
		for _, source := range sources {
			if source.SourceRef != sourceRef {
				continue
			}
			receipt, err := h.wakes.ReceiveSourceReference(agentcontext.SourceReferenceInput{
				SourceRef: source.SourceRef, SourceSHA256: source.SHA256,
			})
			if err != nil {
				if errors.Is(err, agentcontext.ErrEventConflict) {
					writeError(w, http.StatusConflict, "the saved source reference is already bound to a different digest; review the protected source before retrying")
					return
				}
				writeError(w, http.StatusServiceUnavailable, "the protected source reference could not be queued; no message text was added to the wake queue")
				return
			}
			response := gmailSourceWakeResponse{
				SourceRef: source.SourceRef, SourceSHA256: source.SHA256,
				EventID: receipt.Event.ID, WakePayloadSHA256: receipt.Event.PayloadHash,
				WakeCount: len(receipt.WakeRequests),
				Duplicate: receipt.Duplicate, SessionOnly: true,
			}
			status := http.StatusCreated
			if receipt.Duplicate {
				status = http.StatusOK
			}
			writeJSON(w, status, response)
			return
		}
		writeGmailSourceReadError(w, gmail.ErrSourceNotFound)
	})
}

func writeGmailSourceReadError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, gmail.ErrSourceNotFound):
		writeError(w, http.StatusNotFound, "the selected Gmail source is not available to this owner")
	case errors.Is(err, errGmailSourceReadbackMismatch):
		writeError(w, http.StatusServiceUnavailable, "protected Gmail source integrity could not be verified; BHG did not expose or analyze the message")
	default:
		writeGmailError(w, err)
	}
}

func (h *Handler) loadGmailStoredSource(ctx context.Context, owner gmail.OwnerSession, sourceRef string) (gmail.StoredSourceSummary, gmail.CapturedThread, error) {
	sources, err := h.gmail.ListSources(ctx, owner, gmail.MaxSelection)
	if err != nil {
		return gmail.StoredSourceSummary{}, gmail.CapturedThread{}, err
	}
	for _, source := range sources {
		if source.SourceRef != sourceRef {
			continue
		}
		thread, err := h.gmail.ReadSource(ctx, owner, source.AccountFingerprint, sourceRef)
		if err != nil {
			return gmail.StoredSourceSummary{}, gmail.CapturedThread{}, err
		}
		if thread.SourceRef != source.SourceRef || thread.SHA256 != source.SHA256 || len(thread.Messages) != source.MessageCount {
			return gmail.StoredSourceSummary{}, gmail.CapturedThread{}, errGmailSourceReadbackMismatch
		}
		return source, thread, nil
	}
	return gmail.StoredSourceSummary{}, gmail.CapturedThread{}, gmail.ErrSourceNotFound
}

func sourceSummary(source gmail.StoredSourceSummary) gmailSourceSummary {
	return gmailSourceSummary{
		SourceRef: source.SourceRef, SHA256: source.SHA256, RetrievedAt: source.RetrievedAt.UTC().Format("2006-01-02T15:04:05.999999999Z"),
		ByteLength: source.ByteLength, Messages: source.MessageCount,
	}
}

func writeGmailError(w http.ResponseWriter, err error) {
	status := http.StatusServiceUnavailable
	message := "the protected Gmail operation could not complete; no mailbox write was attempted"
	errorCode := ""
	switch {
	case errors.Is(err, gmail.ErrOwnerSessionInvalid):
		status, message = http.StatusUnauthorized, "verify the BHG owner session again before using Gmail"
	case errors.Is(err, gmail.ErrNotConnected):
		status, message = http.StatusConflict, "connect the intended Google account before reading Gmail"
		errorCode = "gmail_not_connected"
	case errors.Is(err, gmail.ErrConsentRequired), errors.Is(err, gmail.ErrPermissionDenied), errors.Is(err, gmail.ErrScopeMismatch), errors.Is(err, gmail.ErrRefreshTokenMissing):
		status, message = http.StatusConflict, "Google read consent is missing, expired, or broader than the approved read-only scope; reconnect through Google consent"
		errorCode = "google_read_consent_required"
	case errors.Is(err, gmail.ErrConnectInProgress):
		status, message = http.StatusConflict, "an owner-bound Google consent flow is still starting or belongs to another session; no new flow was opened"
		errorCode = "google_consent_flow_in_progress"
	case errors.Is(err, gmail.ErrConnectFlowExpired), errors.Is(err, gmail.ErrConnectFlowCancelled), errors.Is(err, gmail.ErrConnectFlowNotFound), errors.Is(err, gmail.ErrConsentDenied):
		status, message = http.StatusConflict, "the Google consent flow ended without a connection; start a new owner-approved flow"
		errorCode = "google_consent_flow_ended"
	case errors.Is(err, gmail.ErrDisconnectRequired):
		status, message = http.StatusConflict, "Gmail is already connected; disconnect it before connecting a different Google account"
		errorCode = "gmail_disconnect_required"
	case errors.Is(err, gmail.ErrCallbackRejected):
		status, message = http.StatusBadRequest, "Google returned an invalid or replayed authorization callback; start a new flow"
	case errors.Is(err, gmail.ErrSelectionInvalid), errors.Is(err, gmail.ErrHistorySelectionUnsupported):
		status, message = http.StatusBadRequest, "choose a bounded Gmail selection with valid dates and supported labels"
	case errors.Is(err, gmail.ErrSelectionHandleInvalid):
		status, message = http.StatusConflict, "the selected Gmail page or thread expired; review the current selection again"
		errorCode = "gmail_selection_expired"
	case errors.Is(err, gmail.ErrHistoryCursorMissing), errors.Is(err, gmail.ErrHistoryCursorExpired):
		status, message = http.StatusConflict, "Gmail history needs a new bounded selection sync; review the date and label scope before continuing"
		errorCode = "gmail_history_cursor_expired"
	case errors.Is(err, gmail.ErrAttachmentsUnsupported):
		status, message = http.StatusUnprocessableEntity, "this thread contains an attachment; BHG did not retain it"
	case errors.Is(err, gmail.ErrSourceTooLarge):
		status, message = http.StatusRequestEntityTooLarge, "this Gmail source exceeds the supported size limit and was not retained"
	case errors.Is(err, gmail.ErrSourceNotFound):
		status, message = http.StatusNotFound, "the selected Gmail source is not available to this owner"
	case errors.Is(err, gmail.ErrProtectedCredentialUnavailable), errors.Is(err, gmail.ErrProtectedMailboxUnavailable):
		status, message = http.StatusServiceUnavailable, "protected Gmail credentials or source storage are unavailable; BHG did not use a fallback"
	case errors.Is(err, gmail.ErrProviderUnavailable):
		status, message = http.StatusBadGateway, "Google Gmail is temporarily unavailable; review the connection and retry the read"
	case errors.Is(err, gmail.ErrProviderResponseInvalid):
		status, message = http.StatusBadGateway, "Google returned data outside the supported Gmail format; BHG did not retain the source"
	}
	if errorCode == "" {
		writeError(w, status, message)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, map[string]string{"error": message, "error_code": errorCode})
}

var _ GmailService = (*gmail.Client)(nil)
