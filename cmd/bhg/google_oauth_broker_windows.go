//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/googlecalendar"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
	"golang.org/x/sys/windows"
)

const (
	bhgGoogleOAuthBrowserRoute = "/api/v1/_broker/google/system-browser"
	bhgGoogleOAuthBrokerPath   = "/internal/google/oauth/authorization-url"
	bhgGoogleOAuthOpenedPath   = "/internal/google/oauth/handoff-opened"
	bhgGoogleOAuthFailedPath   = "/internal/google/oauth/handoff-failed"
	bhgGoogleOAuthMaxBody      = 2 << 10
	bhgGoogleOAuthMaxURLBytes  = 12 << 10
)

var bhgGoogleOAuthFlowIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32}$`)

type googleOAuthBrowserRequest struct {
	Provider string `json:"provider"`
	FlowID   string `json:"flow_id"`
}

type googleOAuthAuthorizationURLResponse struct {
	AuthorizationURL string `json:"authorization_url"`
	HandoffState     string `json:"handoff_state"`
}

type googleOAuthBrowserResult struct {
	Opened         bool `json:"opened"`
	AlreadyOpened  bool `json:"already_opened,omitempty"`
	HandoffPending bool `json:"handoff_pending,omitempty"`
}

type packagedGoogleOAuthSystemBrowser struct {
	transport http.RoundTripper
	launchURL func(string) error
}

func (browser *packagedGoogleOAuthSystemBrowser) startAndOpen(ctx context.Context, provider, flowID string, ownerCookie *http.Cookie) (googleOAuthBrowserResult, error) {
	if browser == nil || browser.transport == nil || ctx == nil || ctx.Err() != nil ||
		!validGoogleOAuthProvider(provider) || !bhgGoogleOAuthFlowIDPattern.MatchString(flowID) ||
		ownerCookie == nil || ownerCookie.Name != "bhg_owner_session" || !validGoogleOAuthOwnerCookie(ownerCookie.Value) {
		return googleOAuthBrowserResult{}, errors.New("the protected Google consent handoff is unavailable")
	}
	body, err := json.Marshal(googleOAuthBrowserRequest{Provider: provider, FlowID: flowID})
	if err != nil {
		return googleOAuthBrowserResult{}, errors.New("could not prepare the protected Google consent handoff")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:8787"+bhgGoogleOAuthBrokerPath, bytes.NewReader(body))
	if err != nil {
		return googleOAuthBrowserResult{}, errors.New("could not prepare the protected Google consent handoff")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:8787")
	request.AddCookie(&http.Cookie{Name: ownerCookie.Name, Value: ownerCookie.Value})
	response, err := browser.transport.RoundTrip(request)
	if err != nil {
		return googleOAuthBrowserResult{}, errors.New("the protected service could not prepare the Google consent handoff")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return googleOAuthBrowserResult{}, errors.New("the protected service rejected the Google consent handoff")
	}
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, bhgGoogleOAuthMaxURLBytes+1))
	if err != nil || len(responseBody) > bhgGoogleOAuthMaxURLBytes {
		return googleOAuthBrowserResult{}, errors.New("the protected Google consent handoff response was invalid")
	}
	var result googleOAuthAuthorizationURLResponse
	if err := strictjson.Decode(responseBody, &result); err != nil {
		return googleOAuthBrowserResult{}, errors.New("the protected Google consent handoff response was invalid")
	}
	switch result.HandoffState {
	case "opened":
		if result.AuthorizationURL != "" {
			return googleOAuthBrowserResult{}, errors.New("the protected Google consent handoff response was invalid")
		}
		return googleOAuthBrowserResult{Opened: true, AlreadyOpened: true}, nil
	case "launching":
		if result.AuthorizationURL != "" {
			return googleOAuthBrowserResult{}, errors.New("the protected Google consent handoff response was invalid")
		}
		return googleOAuthBrowserResult{HandoffPending: true}, nil
	case "ready":
		if result.AuthorizationURL == "" || validateGoogleOAuthAuthorizationURL(provider, result.AuthorizationURL) != nil {
			return googleOAuthBrowserResult{}, errors.New("the protected service returned a Google URL outside the selected read-only scope")
		}
	default:
		return googleOAuthBrowserResult{}, errors.New("the protected Google consent handoff response was invalid")
	}
	if browser.launchURL != nil {
		if err := browser.launchURL(result.AuthorizationURL); err != nil {
			_ = browser.finishHandoff(ctx, bhgGoogleOAuthFailedPath, provider, flowID, ownerCookie)
			return googleOAuthBrowserResult{}, errors.New("the interactive broker could not launch the Google consent page")
		}
	} else if err := launchGoogleSystemBrowser(result.AuthorizationURL); err != nil {
		_ = browser.finishHandoff(ctx, bhgGoogleOAuthFailedPath, provider, flowID, ownerCookie)
		return googleOAuthBrowserResult{}, err
	}
	if err := browser.finishHandoff(ctx, bhgGoogleOAuthOpenedPath, provider, flowID, ownerCookie); err != nil {
		return googleOAuthBrowserResult{HandoffPending: true}, nil
	}
	return googleOAuthBrowserResult{Opened: true}, nil
}

func (browser *packagedGoogleOAuthSystemBrowser) finishHandoff(ctx context.Context, path, provider, flowID string, ownerCookie *http.Cookie) error {
	body, err := json.Marshal(googleOAuthBrowserRequest{Provider: provider, FlowID: flowID})
	if err != nil {
		return errors.New("could not prepare Google consent handoff status")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:8787"+path, bytes.NewReader(body))
	if err != nil {
		return errors.New("could not prepare Google consent handoff status")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:8787")
	request.AddCookie(&http.Cookie{Name: ownerCookie.Name, Value: ownerCookie.Value})
	response, err := browser.transport.RoundTrip(request)
	if err != nil {
		return errors.New("the protected service could not record Google consent handoff status")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return errors.New("the protected service rejected Google consent handoff status")
	}
	return nil
}

func validateGoogleOAuthAuthorizationURL(provider, rawURL string) error {
	switch provider {
	case "gmail":
		return gmail.ValidateAuthorizationURL(rawURL)
	case "google_calendar":
		return googlecalendar.ValidateAuthorizationURL(rawURL)
	default:
		return errors.New("unsupported Google OAuth provider")
	}
}

func validGoogleOAuthProvider(provider string) bool {
	return provider == "gmail" || provider == "google_calendar"
}

func validGoogleOAuthOwnerCookie(value string) bool {
	return value != "" && len(value) <= 512 && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\r\n\x00; ,")
}

func launchGoogleSystemBrowser(authorizationURL string) error {
	systemDirectory, err := windows.GetSystemDirectory()
	if err != nil || !filepath.IsAbs(systemDirectory) {
		return errors.New("the interactive Google consent broker could not resolve the Windows system browser launcher")
	}
	launcher := filepath.Join(systemDirectory, "rundll32.exe")
	command := exec.CommandContext(context.Background(), launcher, "url.dll,FileProtocolHandler", authorizationURL)
	if err := command.Start(); err != nil {
		return errors.New("the interactive Google consent broker could not launch the system browser")
	}
	if err := command.Process.Release(); err != nil {
		return errors.New("the interactive Google consent broker could not release the system-browser launcher")
	}
	return nil
}

// googleOAuthAuthorizationURLFromService is the service-only endpoint. The
// UI broker supplies a verified pipe identity and the current HttpOnly owner
// cookie; this handler consumes the URL from the exact connector flow.
func googleOAuthAuthorizationURLFromService(w http.ResponseWriter, r *http.Request, runtime *workbenchRuntime, packageFamily string) {
	googleOAuthFlowHandoffFromService(w, r, runtime, packageFamily, "url")
}

func googleOAuthHandoffOpenedFromService(w http.ResponseWriter, r *http.Request, runtime *workbenchRuntime, packageFamily string) {
	googleOAuthFlowHandoffFromService(w, r, runtime, packageFamily, "opened")
}

func googleOAuthHandoffFailedFromService(w http.ResponseWriter, r *http.Request, runtime *workbenchRuntime, packageFamily string) {
	googleOAuthFlowHandoffFromService(w, r, runtime, packageFamily, "failed")
}

func googleOAuthFlowHandoffFromService(w http.ResponseWriter, r *http.Request, runtime *workbenchRuntime, packageFamily, action string) {
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
	if r.Method != http.MethodPost || r.URL.RawQuery != "" || r.Header.Get("Origin") != "http://127.0.0.1:8787" {
		http.Error(w, "BHG Google consent handoff request is not allowed", http.StatusForbidden)
		return
	}
	peer, ok := verifiedtransport.PackagedBrokerPipeClientFromContext(r.Context())
	if !ok || runtime == nil || runtime.protectedWorkflows == nil || !strings.EqualFold(peer.PackageFamily, packageFamily) {
		http.Error(w, "BHG packaged broker identity is not verified", http.StatusForbidden)
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		http.Error(w, "BHG Google consent handoff request is invalid", http.StatusUnsupportedMediaType)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, bhgGoogleOAuthMaxBody))
	if err != nil {
		http.Error(w, "BHG Google consent handoff request is invalid or too large", http.StatusBadRequest)
		return
	}
	var handoff googleOAuthBrowserRequest
	if err := strictjson.Decode(body, &handoff); err != nil || !validGoogleOAuthProvider(handoff.Provider) || !bhgGoogleOAuthFlowIDPattern.MatchString(handoff.FlowID) {
		http.Error(w, "BHG Google consent handoff request is invalid", http.StatusBadRequest)
		return
	}
	cookie, err := r.Cookie("bhg_owner_session")
	if err != nil || !validGoogleOAuthOwnerCookie(cookie.Value) {
		http.Error(w, "a current BHG owner session is required for Google consent", http.StatusUnauthorized)
		return
	}
	var authorizationURL string
	handoffState := ""
	var flowErr error
	switch handoff.Provider {
	case "gmail":
		source := runtime.protectedWorkflows.gmailAuthorizationURLs
		sessions := runtime.protectedWorkflows.gmailOAuthSessions
		if source == nil || sessions == nil {
			http.Error(w, "BHG Gmail consent is unavailable", http.StatusServiceUnavailable)
			return
		}
		owner, resolveErr := sessions.ResolveGmailOwnerSession(r.Context(), r)
		if resolveErr != nil {
			http.Error(w, "a current BHG owner session is required for Google consent", http.StatusUnauthorized)
			return
		}
		authorizationURL, handoffState, flowErr = gmailAuthorizationURLForBrokerAction(r.Context(), source, owner, handoff.FlowID, action)
	case "google_calendar":
		source := runtime.protectedWorkflows.calendarAuthorizationURLs
		sessions := runtime.protectedWorkflows.calendarOAuthSessions
		if source == nil || sessions == nil {
			http.Error(w, "BHG Google Calendar consent is unavailable", http.StatusServiceUnavailable)
			return
		}
		owner, resolveErr := sessions.ResolveGoogleCalendarOwnerSession(r.Context(), r)
		if resolveErr != nil {
			http.Error(w, "a current BHG owner session is required for Google consent", http.StatusUnauthorized)
			return
		}
		authorizationURL, handoffState, flowErr = calendarAuthorizationURLForBrokerAction(r.Context(), source, owner, handoff.FlowID, action)
	}
	if flowErr != nil {
		http.Error(w, "BHG rejected the missing, expired, or mismatched Google consent flow", http.StatusConflict)
		return
	}
	if action == "url" {
		if handoffState == "ready" && validateGoogleOAuthAuthorizationURL(handoff.Provider, authorizationURL) != nil {
			http.Error(w, "BHG rejected the missing, expired, or mismatched Google consent flow", http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(googleOAuthAuthorizationURLResponse{AuthorizationURL: authorizationURL, HandoffState: handoffState})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func gmailAuthorizationURLForBrokerAction(ctx context.Context, source gmailAuthorizationURLSource, owner gmail.OwnerSession, flowID, action string) (string, string, error) {
	switch action {
	case "url":
		authorizationURL, err := source.TakeAuthorizationURLForBroker(ctx, owner, flowID)
		if errors.Is(err, gmail.ErrAuthorizationURLHandoffInProgress) {
			return "", "launching", nil
		}
		if errors.Is(err, gmail.ErrAuthorizationURLAlreadyOpened) {
			return "", "opened", nil
		}
		return authorizationURL, "ready", err
	case "opened":
		return "", "", source.AcknowledgeAuthorizationURLBrokerLaunch(ctx, owner, flowID)
	case "failed":
		return "", "", source.RejectAuthorizationURLBrokerLaunch(ctx, owner, flowID)
	default:
		return "", "", errors.New("invalid Google OAuth broker action")
	}
}

func calendarAuthorizationURLForBrokerAction(ctx context.Context, source googleCalendarAuthorizationURLSource, owner googlecalendar.OwnerSession, flowID, action string) (string, string, error) {
	switch action {
	case "url":
		authorizationURL, err := source.TakeAuthorizationURLForBroker(ctx, owner, flowID)
		if errors.Is(err, googlecalendar.ErrAuthorizationURLHandoffInProgress) {
			return "", "launching", nil
		}
		if errors.Is(err, googlecalendar.ErrAuthorizationURLAlreadyOpened) {
			return "", "opened", nil
		}
		return authorizationURL, "ready", err
	case "opened":
		return "", "", source.AcknowledgeAuthorizationURLBrokerLaunch(ctx, owner, flowID)
	case "failed":
		return "", "", source.RejectAuthorizationURLBrokerLaunch(ctx, owner, flowID)
	default:
		return "", "", errors.New("invalid Google OAuth broker action")
	}
}
