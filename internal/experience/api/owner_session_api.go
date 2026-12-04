package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
)

const ownerSessionCookieName = "bhg_owner_session"

type activeOwnerSessionContextKey struct{}
type activeOwnerSessionIDContextKey struct{}

// ownerSessionWorkflow is deliberately separate from the broader owner
// verification interface: only the service Manager can create or resolve an
// owner session, and a session never substitutes for exact-action approval.
type ownerSessionWorkflow interface {
	BeginOwnerSession(context.Context) (ownerauth.ActionOptions, error)
	CompleteOwnerSession(context.Context, string, []byte) (ownerauth.OwnerSession, error)
	ResolveOwnerSession(context.Context, string) (ownerauth.OwnerSession, error)
	RevokeOwnerSession(context.Context, string, string) error
}

type ownerSessionCompleteRequest struct {
	CeremonyID string          `json:"ceremony_id"`
	Assertion  json.RawMessage `json:"assertion"`
}

type ownerSessionStatusResponse struct {
	Verified  bool      `json:"verified"`
	ExpiresAt time.Time `json:"expires_at,omitempty"`
}

func (h *Handler) ownerSessionStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	workflow, ok := h.ownerSessions.(ownerSessionWorkflow)
	if !ok || workflow == nil {
		writeError(w, http.StatusServiceUnavailable, "service-owned owner sessions are unavailable in this runtime")
		return
	}
	cookie, err := r.Cookie(ownerSessionCookieName)
	if err != nil || cookie.Value == "" {
		writeJSON(w, http.StatusOK, ownerSessionStatusResponse{Verified: false})
		return
	}
	session, err := workflow.ResolveOwnerSession(r.Context(), cookie.Value)
	if err != nil {
		clearOwnerSessionCookie(w)
		writeJSON(w, http.StatusOK, ownerSessionStatusResponse{Verified: false})
		return
	}
	writeJSON(w, http.StatusOK, ownerSessionStatusResponse{Verified: true, ExpiresAt: session.ExpiresAt().UTC()})
}

func (h *Handler) ownerSessionOptions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	workflow, ok := h.ownerSessions.(ownerSessionWorkflow)
	if !ok || workflow == nil {
		writeError(w, http.StatusServiceUnavailable, "service-owned owner verification is unavailable in this runtime")
		return
	}
	options, err := workflow.BeginOwnerSession(r.Context())
	if err != nil {
		if errors.Is(err, ownerauth.ErrCredentialNotEnrolled) {
			writeError(w, http.StatusConflict, "enroll the owner authenticator before starting a BHG owner session")
			return
		}
		writeError(w, http.StatusConflict, "a fresh BHG owner verification could not start")
		return
	}
	writeJSON(w, http.StatusOK, options)
}

func (h *Handler) completeOwnerSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	workflow, ok := h.ownerSessions.(ownerSessionWorkflow)
	if !ok || workflow == nil {
		writeError(w, http.StatusServiceUnavailable, "service-owned owner verification is unavailable in this runtime")
		return
	}
	var request ownerSessionCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if strings.TrimSpace(request.CeremonyID) == "" || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "a current BHG owner-session ceremony and WebAuthn assertion are required")
		return
	}
	session, err := workflow.CompleteOwnerSession(r.Context(), request.CeremonyID, request.Assertion)
	if err != nil {
		writeError(w, http.StatusConflict, "owner verification did not establish the BHG owner session; start a fresh ceremony")
		return
	}
	if session.SessionID() == "" || session.OwnerID() == "" || !time.Now().Before(session.ExpiresAt()) {
		writeError(w, http.StatusServiceUnavailable, "owner verification returned an invalid or expired session")
		return
	}
	setOwnerSessionCookie(w, session.SessionID(), session.ExpiresAt())
	writeJSON(w, http.StatusOK, ownerSessionStatusResponse{Verified: true, ExpiresAt: session.ExpiresAt().UTC()})
}

func (h *Handler) revokeOwnerSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	workflow, ok := h.ownerSessions.(ownerSessionWorkflow)
	if !ok || workflow == nil {
		writeError(w, http.StatusServiceUnavailable, "service-owned owner sessions are unavailable in this runtime")
		return
	}
	cookie, err := r.Cookie(ownerSessionCookieName)
	if err != nil || cookie.Value == "" {
		clearOwnerSessionCookie(w)
		writeJSON(w, http.StatusOK, ownerSessionStatusResponse{Verified: false})
		return
	}
	session, err := workflow.ResolveOwnerSession(r.Context(), cookie.Value)
	if err != nil {
		clearOwnerSessionCookie(w)
		writeJSON(w, http.StatusOK, ownerSessionStatusResponse{Verified: false})
		return
	}
	if err := workflow.RevokeOwnerSession(r.Context(), session.OwnerID(), session.SessionID()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "the current owner session could not be revoked; retry or close BHG to invalidate it")
		return
	}
	clearOwnerSessionCookie(w)
	writeJSON(w, http.StatusOK, ownerSessionStatusResponse{Verified: false})
}

func setOwnerSessionCookie(w http.ResponseWriter, sessionID string, expiresAt time.Time) {
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge < 1 {
		maxAge = 1
	}
	http.SetCookie(w, &http.Cookie{
		Name: ownerSessionCookieName, Value: sessionID, Path: "/api/v1",
		Expires: expiresAt.UTC(), MaxAge: maxAge, HttpOnly: true, Secure: true,
		SameSite: http.SameSiteStrictMode,
	})
}

func clearOwnerSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: ownerSessionCookieName, Value: "", Path: "/api/v1",
		Expires: time.Unix(1, 0).UTC(), MaxAge: -1, HttpOnly: true, Secure: true,
		SameSite: http.SameSiteStrictMode,
	})
}

func (h *Handler) currentOwnerSessionID(ctx context.Context, r *http.Request) (string, error) {
	session, err := h.currentOwnerSession(ctx, r)
	if err != nil {
		return "", err
	}
	return session.SessionID(), nil
}

func (h *Handler) currentOwnerSession(ctx context.Context, r *http.Request) (ownerauth.OwnerSession, error) {
	if h == nil || r == nil || h.ownerSessions == nil {
		return ownerauth.OwnerSession{}, ownerauth.ErrOwnerSessionRejected
	}
	cookie, err := r.Cookie(ownerSessionCookieName)
	if err != nil || cookie.Value == "" {
		return ownerauth.OwnerSession{}, ownerauth.ErrOwnerSessionRejected
	}
	session, err := h.ownerSessions.ResolveOwnerSession(ctx, cookie.Value)
	if err != nil || session.OwnerID() == "" || session.SessionID() == "" ||
		session.SessionID() != cookie.Value || !time.Now().Before(session.ExpiresAt()) {
		return ownerauth.OwnerSession{}, ownerauth.ErrOwnerSessionRejected
	}
	return session, nil
}

// requirePackagedOwnerSessionReadFor is a narrow read-only route policy. It
// requires both the verified product-service pipe peer and a current HttpOnly
// owner session resolved by the protected runtime; renderer fields cannot
// supply either identity.
func (h *Handler) requirePackagedOwnerSessionReadFor(next http.HandlerFunc) http.HandlerFunc {
	return h.requirePackagedOwnerSessionFor(next, "this protected read")
}

func (h *Handler) requirePackagedOwnerSessionWriteFor(next http.HandlerFunc) http.HandlerFunc {
	return h.requirePackagedOwnerSessionFor(h.requireSensitiveAuthorizationFor(next), "this household plan write")
}

func (h *Handler) requirePackagedOwnerSessionFor(next http.HandlerFunc, actionDescription string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if _, ok := verifiedtransport.PackagedBrokerPipeClientFromContext(r.Context()); !ok {
			writeError(w, http.StatusForbidden, actionDescription+" is available only through the verified packaged broker")
			return
		}
		session, err := h.currentOwnerSession(r.Context(), r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "a current BHG owner session is required for "+actionDescription)
			return
		}
		ctx := context.WithValue(r.Context(), activeOwnerSessionContextKey{}, session)
		ctx = context.WithValue(ctx, activeOwnerSessionIDContextKey{}, session.SessionID())
		next.ServeHTTP(w, r.WithContext(ctx))
	}
}

func (h *Handler) pendingPayPalIdentityOwnerSessionID(ctx context.Context, state string) (string, bool) {
	if h == nil || h.ownerSessions == nil || h.paypalIdentity == nil {
		return "", false
	}
	binder, ok := h.paypalIdentity.(PayPalIdentityOwnerSessionBinder)
	if !ok {
		return "", false
	}
	sessionID, ok := binder.PendingOwnerSessionID(state)
	if !ok || sessionID == "" {
		return "", false
	}
	session, err := h.ownerSessions.ResolveOwnerSession(ctx, sessionID)
	if err != nil || session.SessionID() != sessionID || session.OwnerID() == "" || !time.Now().Before(session.ExpiresAt()) {
		return "", false
	}
	return sessionID, true
}

// ResolveGmailOwnerSession extracts only the service-created HttpOnly cookie.
// It never accepts an owner or session ID from renderer-controlled URL/body
// parameters.
func (h *Handler) ResolveGmailOwnerSession(ctx context.Context, r *http.Request) (gmail.OwnerSession, error) {
	if h == nil || r == nil || h.ownerSessions == nil {
		return gmail.OwnerSession{}, ownerauth.ErrOwnerSessionRejected
	}
	cookie, err := r.Cookie(ownerSessionCookieName)
	if err != nil || cookie.Value == "" {
		return gmail.OwnerSession{}, ownerauth.ErrOwnerSessionRejected
	}
	session, err := h.ownerSessions.ResolveOwnerSession(ctx, cookie.Value)
	if err != nil {
		return gmail.OwnerSession{}, err
	}
	if session.OwnerID() == "" || session.SessionID() == "" {
		return gmail.OwnerSession{}, ownerauth.ErrOwnerSessionRejected
	}
	return gmail.OwnerSession{OwnerID: session.OwnerID(), SessionID: session.SessionID()}, nil
}

// ValidateOwnerSession lets the Gmail adapter re-check the exact service-side
// session during OAuth callback handling and before every connector operation.
func (h *Handler) ValidateOwnerSession(ctx context.Context, owner gmail.OwnerSession) error {
	if h == nil || h.ownerSessions == nil || owner.OwnerID == "" || owner.SessionID == "" {
		return ownerauth.ErrOwnerSessionRejected
	}
	session, err := h.ownerSessions.ResolveOwnerSession(ctx, owner.SessionID)
	if err != nil || session.OwnerID() != owner.OwnerID {
		return ownerauth.ErrOwnerSessionRejected
	}
	return nil
}

var _ GmailOwnerSessionResolver = (*Handler)(nil)
