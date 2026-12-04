//go:build windows

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/ui"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsisolation"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
	"golang.org/x/sys/windows"
)

const (
	bhgPackageFamilyPrefix    = "DarthCeltic.BHG_"
	bhgPackagedHostAppID      = "Host"
	bhgOwnerWebAuthnRoute     = "/api/v1/_broker/owner-webauthn"
	bhgPayPalBrowserRoute     = "/api/v1/_broker/paypal/system-browser"
	bhgPayPalBrokerStartPath  = "/internal/paypal/sandbox-account-identity/start"
	bhgPayPalBrokerReadyPath  = "/internal/paypal/sandbox-account-identity/broker-ready"
	bhgPayPalBrokerReturnPath = "/internal/paypal/sandbox-account-identity/callback"
	bhgPayPalCallbackURL      = "http://127.0.0.1:8787/api/v1/execution/paypal/sandbox-account-identity/callback"
	bhgPayPalCallbackPath     = "/api/v1/execution/paypal/sandbox-account-identity/callback"
	bhgPayPalCallbackHost     = "127.0.0.1:8787"
	bhgPayPalScope            = "openid https://uri.paypal.com/services/paypalattributes"
	bhgPackagedUIOrigin       = api.PackagedUIOrigin
)

var bhgPayPalStatePattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

// runPackagedUIBrokerCommand starts the current packaged host when invoked
// without arguments. Explicit package arguments are retained for synthetic
// integration tests and do not qualify a publisher, storage, or owner.
func runPackagedUIBrokerCommand(arguments []string) error {
	if len(arguments) == 0 {
		familyName, err := currentPackageFamilyName()
		if err != nil {
			return fmt.Errorf("read the installed BHG package identity: %w", err)
		}
		if !strings.HasPrefix(strings.ToLower(familyName), strings.ToLower(bhgPackageFamilyPrefix)) {
			return errors.New("the packaged UI entry point must run from the installed BHG package")
		}
		return runPackagedUIBroker(familyName, bhgPackagedHostAppID)
	}

	flags := flag.NewFlagSet("packaged-ui", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	packageFamily := flags.String("package-family", "", "installed package family name")
	appID := flags.String("app-id", "", "application ID within that package family")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 || strings.TrimSpace(*packageFamily) == "" || strings.TrimSpace(*appID) == "" {
		return errors.New("usage: bhg packaged-ui --package-family <installed-family> --app-id <app-id>")
	}
	return runPackagedUIBroker(*packageFamily, *appID)
}

func runPackagedUIBroker(packageFamily, appID string) error {
	return runPackagedUIBrokerWithAcceptance(packageFamily, appID, "")
}

func runPackagedUIBrokerWithAcceptance(packageFamily, appID, acceptanceReportPath string) error {
	if strings.TrimSpace(packageFamily) == "" || strings.TrimSpace(appID) == "" || strings.ContainsAny(appID, "!/\\\x00") {
		return errors.New("application ID must be one package-local identifier")
	}

	identityCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	packageSID, err := windowsisolation.ProductServiceAppContainerSID(identityCtx, packageFamily)
	cancel()
	if err != nil {
		windowsisolation.RecordProductServicePipeDialDiagnostic(err)
		return fmt.Errorf("read BHG AppContainer identity from protected service: %w", err)
	}
	return runPackagedUIBrokerWithPackageSID(packageFamily, appID, acceptanceReportPath, packageSID)
}

func runPackagedUIBrokerWithPackageSID(packageFamily, appID, acceptanceReportPath, packageSID string) error {
	if strings.TrimSpace(packageFamily) == "" || strings.TrimSpace(appID) == "" || strings.ContainsAny(appID, "!/\\\x00") {
		return errors.New("application ID must be one package-local identifier")
	}
	pipe, err := windowsisolation.NewPackagePipe(packageSID)
	if err != nil {
		return fmt.Errorf("create package-scoped UI pipe: %w", err)
	}
	defer pipe.Close()

	handler, closeProxy, err := newPackagedBrokerHandler(packageFamily, packageSID)
	if err != nil {
		return fmt.Errorf("create packaged BHG service proxy: %w", err)
	}
	defer closeProxy()

	hostArguments, err := packagedUIHostArgumentsWithSID(pipe.Name(), packageFamily, acceptanceReportPath, packageSID)
	if err != nil {
		return fmt.Errorf("prepare the packaged BHG UI launch: %w", err)
	}
	process, err := windowsisolation.LaunchPackagedAppContainerWithSID(
		packageFamily,
		packageFamily+"!"+appID,
		hostArguments,
		packageSID,
	)
	if err != nil {
		return fmt.Errorf("activate the installed packaged BHG UI: %w", err)
	}
	defer process.Close()

	server := &http.Server{
		Addr:              "verified-package-pipe",
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Minute,
		WriteTimeout:      30 * time.Minute,
		IdleTimeout:       12 * time.Hour,
		MaxHeaderBytes:    64 * 1024,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serveResult := make(chan error, 1)
	go func() {
		serveResult <- pipe.ServeHTTP(ctx, process, server)
	}()
	processResult := make(chan packagedProcessResult, 1)
	go func() {
		exitCode, waitErr := process.Wait(context.Background())
		processResult <- packagedProcessResult{exitCode: exitCode, err: waitErr}
	}()

	select {
	case result := <-processResult:
		stop()
		if serveErr := <-serveResult; serveErr != nil && !errors.Is(serveErr, context.Canceled) {
			return errors.Join(result.err, fmt.Errorf("serve the verified packaged UI: %w", serveErr))
		}
		if result.err != nil {
			return fmt.Errorf("wait for packaged UI exit: %w", result.err)
		}
		if result.exitCode != 0 {
			return fmt.Errorf("packaged UI exited with code %d", result.exitCode)
		}
		return nil
	case serveErr := <-serveResult:
		if serveErr != nil && !errors.Is(serveErr, context.Canceled) {
			stopErr := terminatePackagedUI(process, 1)
			return errors.Join(fmt.Errorf("serve the verified packaged UI: %w", serveErr), stopErr)
		}
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		exitCode, waitErr := process.Wait(waitCtx)
		if waitErr != nil {
			stopErr := terminatePackagedUI(process, 1)
			return errors.Join(fmt.Errorf("packaged UI pipe closed while the app was still running: %w", waitErr), stopErr)
		}
		if exitCode != 0 {
			return fmt.Errorf("packaged UI exited with code %d", exitCode)
		}
		return nil
	case <-ctx.Done():
		terminateErr := process.Terminate(0xc000013a)
		waitCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, waitErr := process.Wait(waitCtx)
		serveErr := <-serveResult
		if serveErr != nil && !errors.Is(serveErr, context.Canceled) {
			serveErr = fmt.Errorf("stop verified UI pipe after broker cancellation: %w", serveErr)
		}
		return errors.Join(terminateErr, waitErr, serveErr)
	}
}

func newPackagedBrokerHandler(packageFamily, packageSID string) (http.Handler, func(), error) {
	if strings.TrimSpace(packageFamily) == "" || strings.TrimSpace(packageSID) == "" {
		return nil, nil, errors.New("verified package family and AppContainer SID are required for the packaged broker")
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return windowsisolation.DialProductServicePipe(ctx, packageFamily)
		},
		MaxIdleConns:          2,
		MaxIdleConnsPerHost:   1,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	}
	handler, closeHandler, err := newPackagedBrokerHandlerWithTransport(packageFamily, packageSID, transport, transport.CloseIdleConnections)
	if err != nil {
		transport.CloseIdleConnections()
		return nil, nil, err
	}
	return handler, closeHandler, nil
}

func newPackagedBrokerHandlerWithTransport(packageFamily, packageSID string, transport http.RoundTripper, closeTransport func()) (http.Handler, func(), error) {
	return newPackagedBrokerHandlerWithOptions(packageFamily, packageSID, transport, closeTransport, nil, nil)
}

func newPackagedBrokerHandlerWithOptions(packageFamily, packageSID string, transport http.RoundTripper, closeTransport func(), listenCallback func() (net.Listener, error), launchURL func(string) error) (http.Handler, func(), error) {
	if strings.TrimSpace(packageFamily) == "" || strings.TrimSpace(packageSID) == "" || transport == nil {
		return nil, nil, errors.New("verified package identity and service transport are required for the packaged broker")
	}
	serviceTarget, err := url.Parse("http://127.0.0.1:8787")
	if err != nil {
		return nil, nil, fmt.Errorf("parse protected service HTTP target: %w", err)
	}
	proxy := httputil.NewSingleHostReverseProxy(serviceTarget)
	proxy.Transport = transport
	defaultDirector := proxy.Director
	proxy.Director = func(request *http.Request) {
		defaultDirector(request)
		request.Host = "127.0.0.1:8787"
		request.RemoteAddr = "127.0.0.1:8787"
		request.Header.Del("X-Forwarded-For")
		request.Header.Del("X-Forwarded-Host")
		request.Header.Del("X-Forwarded-Proto")
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "BHG protected service is unavailable", http.StatusServiceUnavailable)
	}
	paypalBrowser := &packagedPayPalSystemBrowser{transport: transport, listenCallback: listenCallback, launchURL: launchURL}
	googleOAuthBrowser := &packagedGoogleOAuthSystemBrowser{transport: transport, launchURL: launchURL}
	ownerWebAuthn := newPackagedOwnerWebAuthnSystemBrowser(listenCallback, launchURL)
	uiHandler := ui.Handler()
	handler := http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path == bhgOwnerWebAuthnRoute+"/start" {
			if request.Method != http.MethodPost || request.Header.Get("Origin") != bhgPackagedUIOrigin {
				http.Error(w, "BHG owner verification request is not allowed", http.StatusForbidden)
				return
			}
			client, ok := verifiedtransport.PackagePipeClientFromContext(request.Context())
			if !ok || client.AppContainerSID != packageSID {
				http.Error(w, "BHG packaged UI identity is not verified", http.StatusForbidden)
				return
			}
			body, readErr := io.ReadAll(io.LimitReader(request.Body, ownerWebAuthnMaxOptions+(2<<10)+1))
			if readErr != nil || len(body) > ownerWebAuthnMaxOptions+(2<<10) {
				http.Error(w, "BHG owner verification request is invalid or too large", http.StatusBadRequest)
				return
			}
			var ownerRequest ownerWebAuthnRequest
			if err := strictjson.Decode(body, &ownerRequest); err != nil {
				http.Error(w, "BHG owner verification request is invalid", http.StatusBadRequest)
				return
			}
			ticket, err := ownerWebAuthn.start(ownerRequest, client.PID)
			if err != nil {
				w.Header().Set("Cache-Control", "no-store")
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]string{"handoff_id": ticket})
			return
		}
		if strings.HasPrefix(request.URL.Path, ownerWebAuthnResultPath) {
			if request.Method != http.MethodGet || request.Header.Get("Origin") != bhgPackagedUIOrigin || request.URL.RawQuery != "" {
				http.Error(w, "BHG owner verification result request is not allowed", http.StatusForbidden)
				return
			}
			client, ok := verifiedtransport.PackagePipeClientFromContext(request.Context())
			if !ok || client.AppContainerSID != packageSID {
				http.Error(w, "BHG packaged UI identity is not verified", http.StatusForbidden)
				return
			}
			ticket := strings.TrimPrefix(request.URL.Path, ownerWebAuthnResultPath)
			if ticket == "" || strings.Contains(ticket, "/") {
				http.Error(w, "BHG owner verification result is not available", http.StatusNotFound)
				return
			}
			result, status := ownerWebAuthn.readResult(ticket, client.PID)
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(result)
			return
		}
		if request.URL.Path == bhgPayPalBrowserRoute {
			if request.Method != http.MethodPost || request.Header.Get("Origin") != bhgPackagedUIOrigin {
				http.Error(w, "BHG system-browser request is not allowed", http.StatusForbidden)
				return
			}
			client, ok := verifiedtransport.PackagePipeClientFromContext(request.Context())
			if !ok || client.AppContainerSID != packageSID {
				http.Error(w, "BHG packaged UI identity is not verified", http.StatusForbidden)
				return
			}
			var openRequest struct {
				OwnerConsented bool `json:"owner_consented"`
			}
			body, readErr := io.ReadAll(io.LimitReader(request.Body, (12<<10)+1))
			if readErr != nil || len(body) > 12<<10 {
				http.Error(w, "BHG system-browser request is invalid", http.StatusBadRequest)
				return
			}
			decoder := json.NewDecoder(bytes.NewReader(body))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&openRequest); err != nil {
				http.Error(w, "BHG system-browser request is invalid", http.StatusBadRequest)
				return
			}
			var trailing any
			if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
				http.Error(w, "BHG system-browser request is invalid", http.StatusBadRequest)
				return
			}
			if !openRequest.OwnerConsented {
				http.Error(w, "explicit owner consent is required", http.StatusBadRequest)
				return
			}
			var ownerCookie *http.Cookie
			if cookie, err := request.Cookie("bhg_owner_session"); err == nil && cookie.Value != "" {
				ownerCookie = cookie
			}
			if err := paypalBrowser.startAndOpen(request.Context(), ownerCookie); err != nil {
				w.Header().Set("Cache-Control", "no-store")
				http.Error(w, "BHG could not open the one-use PayPal Sandbox sign-in", http.StatusConflict)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, "{\"opened\":true}")
			return
		}
		if request.URL.Path == bhgGoogleOAuthBrowserRoute {
			if request.Method != http.MethodPost || request.URL.RawQuery != "" || request.Header.Get("Origin") != bhgPackagedUIOrigin {
				http.Error(w, "BHG Google system-browser request is not allowed", http.StatusForbidden)
				return
			}
			client, ok := verifiedtransport.PackagePipeClientFromContext(request.Context())
			if !ok || client.AppContainerSID != packageSID {
				http.Error(w, "BHG packaged UI identity is not verified", http.StatusForbidden)
				return
			}
			mediaType, _, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
			if err != nil || mediaType != "application/json" {
				http.Error(w, "BHG Google system-browser request is invalid", http.StatusUnsupportedMediaType)
				return
			}
			body, readErr := io.ReadAll(http.MaxBytesReader(w, request.Body, bhgGoogleOAuthMaxBody))
			if readErr != nil {
				http.Error(w, "BHG Google system-browser request is invalid or too large", http.StatusBadRequest)
				return
			}
			var openRequest googleOAuthBrowserRequest
			if err := strictjson.Decode(body, &openRequest); err != nil || !validGoogleOAuthProvider(openRequest.Provider) || !bhgGoogleOAuthFlowIDPattern.MatchString(openRequest.FlowID) {
				http.Error(w, "BHG Google system-browser request is invalid", http.StatusBadRequest)
				return
			}
			ownerCookie, err := request.Cookie("bhg_owner_session")
			if err != nil || !validGoogleOAuthOwnerCookie(ownerCookie.Value) {
				http.Error(w, "verify the BHG owner session before opening Google consent", http.StatusUnauthorized)
				return
			}
			result, err := googleOAuthBrowser.startAndOpen(request.Context(), openRequest.Provider, openRequest.FlowID, ownerCookie)
			if err != nil {
				w.Header().Set("Cache-Control", "no-store")
				http.Error(w, "BHG could not open the exact Google read-only consent flow", http.StatusConflict)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(result)
			return
		}
		if strings.HasPrefix(request.URL.Path, "/internal/") {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "internal broker routes are not available to the WebView", http.StatusNotFound)
			return
		}
		if strings.HasPrefix(request.URL.Path, "/api/") || request.URL.Path == "/healthz" {
			if _, ok := verifiedtransport.PackagePipeClientFromContext(request.Context()); !ok {
				http.Error(w, "BHG UI client identity is not verified", http.StatusForbidden)
				return
			}
			proxy.ServeHTTP(w, request)
			return
		}
		uiHandler.ServeHTTP(w, request)
	})
	return handler, func() {
		paypalBrowser.close()
		ownerWebAuthn.close()
		if closeTransport != nil {
			closeTransport()
		}
	}, nil
}

type packagedPayPalSystemBrowser struct {
	mu             sync.Mutex
	pending        *packagedPayPalBrowserFlow
	transport      http.RoundTripper
	listenCallback func() (net.Listener, error)
	launchURL      func(string) error
}

type packagedPayPalBrowserFlow struct {
	stateDigest [sha256.Size]byte
	expiresAt   time.Time
	server      *http.Server
	listener    net.Listener
	consumed    bool
}

func (browser *packagedPayPalSystemBrowser) open(ctx context.Context, authorizationURL, callbackURL string) error {
	if ctx == nil || ctx.Err() != nil {
		return errors.New("the packaged browser request was canceled before launch")
	}
	state, err := validatePayPalSystemBrowserURL(authorizationURL, callbackURL)
	if err != nil || browser == nil || browser.transport == nil {
		return errors.New("invalid PayPal Sandbox system-browser request")
	}
	if err := browser.verifyPendingFlow(ctx, authorizationURL, callbackURL); err != nil {
		return errors.New("the protected service has no matching current PayPal sign-in flow")
	}
	var listener net.Listener
	if browser.listenCallback != nil {
		listener, err = browser.listenCallback()
	} else {
		listener, err = net.Listen("tcp4", "127.0.0.1:8787")
	}
	if err != nil {
		return errors.New("the fixed PayPal callback listener is unavailable")
	}
	digest := sha256.Sum256([]byte(state))
	flow := &packagedPayPalBrowserFlow{stateDigest: digest, expiresAt: time.Now().UTC().Add(10 * time.Minute), listener: listener}
	flow.server = &http.Server{
		Handler:           http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { browser.handleCallback(flow, w, r) }),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       2 * time.Second,
		MaxHeaderBytes:    8 << 10,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	browser.mu.Lock()
	if browser.pending != nil && time.Now().UTC().Before(browser.pending.expiresAt) && !browser.pending.consumed {
		browser.mu.Unlock()
		_ = listener.Close()
		return errors.New("a PayPal Sandbox sign-in is already pending")
	}
	previous := browser.pending
	browser.pending = flow
	browser.mu.Unlock()
	if previous != nil {
		_ = previous.server.Close()
		_ = previous.listener.Close()
	}
	go func() { _ = flow.server.Serve(listener) }()
	time.AfterFunc(10*time.Minute, func() { browser.finish(flow) })
	if err := browser.launchSystemBrowser(authorizationURL); err != nil {
		browser.finish(flow)
		return err
	}
	return nil
}

func (browser *packagedPayPalSystemBrowser) launchSystemBrowser(authorizationURL string) error {
	if browser.launchURL != nil {
		return browser.launchURL(authorizationURL)
	}
	systemDirectory, err := windows.GetSystemDirectory()
	if err != nil || !filepath.IsAbs(systemDirectory) {
		return errors.New("the interactive packaged broker could not resolve the Windows system browser launcher")
	}
	launcher := filepath.Join(systemDirectory, "rundll32.exe")
	command := exec.Command(launcher, "url.dll,FileProtocolHandler", authorizationURL)
	if err := command.Start(); err != nil {
		return errors.New("the interactive packaged broker could not launch the system browser")
	}
	if err := command.Process.Release(); err != nil {
		return errors.New("the interactive packaged broker could not release the system-browser launcher")
	}
	return nil
}

func (browser *packagedPayPalSystemBrowser) startAndOpen(ctx context.Context, ownerCookie *http.Cookie) error {
	if browser == nil || browser.transport == nil || ctx == nil || ctx.Err() != nil {
		return errors.New("the protected PayPal broker transport is unavailable")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:8787"+bhgPayPalBrokerStartPath,
		strings.NewReader(`{"owner_consented":true}`))
	if err != nil {
		return errors.New("could not prepare the protected PayPal handoff")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:8787")
	if ownerCookie != nil && ownerCookie.Name == "bhg_owner_session" && ownerCookie.Value != "" {
		request.AddCookie(ownerCookie)
	}
	response, err := browser.transport.RoundTrip(request)
	if err != nil {
		return errors.New("the protected service could not prepare the PayPal handoff")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New("the protected service rejected the PayPal handoff")
	}
	var start struct {
		AuthorizationURL string `json:"authorization_url"`
		CallbackURL      string `json:"callback_url"`
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, (12<<10)+1))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&start); err != nil || start.AuthorizationURL == "" || start.CallbackURL != bhgPayPalCallbackURL {
		return errors.New("the protected PayPal handoff was malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("the protected PayPal handoff was malformed")
	}
	return browser.open(ctx, start.AuthorizationURL, start.CallbackURL)
}

func (browser *packagedPayPalSystemBrowser) verifyPendingFlow(ctx context.Context, authorizationURL, callbackURL string) error {
	if ctx == nil || browser == nil || browser.transport == nil {
		return errors.New("protected broker transport is unavailable")
	}
	body, err := json.Marshal(struct {
		AuthorizationURL string `json:"authorization_url"`
		CallbackURL      string `json:"callback_url"`
	}{AuthorizationURL: authorizationURL, CallbackURL: callbackURL})
	if err != nil {
		return errors.New("could not encode the protected flow check")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://127.0.0.1:8787"+bhgPayPalBrokerReadyPath, bytes.NewReader(body))
	if err != nil {
		return errors.New("could not prepare the protected flow check")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:8787")
	response, err := browser.transport.RoundTrip(request)
	if err != nil {
		return errors.New("protected flow check failed")
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return errors.New("protected service rejected the pending flow")
	}
	return nil
}

func validatePayPalSystemBrowserURL(authorizationURL, callbackURL string) (string, error) {
	if callbackURL != bhgPayPalCallbackURL || len(authorizationURL) == 0 || len(authorizationURL) > 12<<10 || strings.ContainsAny(authorizationURL, "\r\n\t# ") {
		return "", errors.New("callback or authorization URL does not match the fixed Sandbox flow")
	}
	parsed, err := url.Parse(authorizationURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "www.sandbox.paypal.com" || parsed.User != nil || parsed.Opaque != "" || parsed.EscapedPath() != "/connect" || parsed.Fragment != "" {
		return "", errors.New("authorization URL is not the PayPal Sandbox sign-in endpoint")
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil || len(query) != 6 {
		return "", errors.New("authorization URL has unexpected parameters")
	}
	for _, key := range []string{"flowEntry", "client_id", "response_type", "scope", "redirect_uri", "state"} {
		if len(query[key]) != 1 || query.Get(key) == "" {
			return "", errors.New("authorization URL is missing a required parameter")
		}
	}
	if query.Get("flowEntry") != "static" || query.Get("response_type") != "code" || query.Get("scope") != bhgPayPalScope || query.Get("redirect_uri") != callbackURL || !bhgPayPalStatePattern.MatchString(query.Get("state")) {
		return "", errors.New("authorization URL does not match the one-use Sandbox identity flow")
	}
	clientID := query.Get("client_id")
	if len(clientID) > 255 || strings.ContainsAny(clientID, " \t\r\n\x00") {
		return "", errors.New("authorization URL has an invalid app identifier")
	}
	return query.Get("state"), nil
}

func (browser *packagedPayPalSystemBrowser) handleCallback(flow *packagedPayPalBrowserFlow, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.Host != bhgPayPalCallbackHost || r.URL.Path != bhgPayPalCallbackPath || r.URL.RawQuery == "" || len(r.URL.RawQuery) > 6<<10 {
		http.Error(w, "PayPal sign-in return was not accepted", http.StatusBadRequest)
		return
	}
	remoteHost, _, splitErr := net.SplitHostPort(r.RemoteAddr)
	remoteIP := net.ParseIP(remoteHost)
	if splitErr != nil || remoteIP == nil || !remoteIP.IsLoopback() {
		http.Error(w, "PayPal sign-in return was not accepted", http.StatusForbidden)
		return
	}
	state, code, providerError, err := parsePayPalIdentityCallbackQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "PayPal sign-in return was not accepted", http.StatusBadRequest)
		return
	}
	providedDigest := sha256.Sum256([]byte(state))
	browser.mu.Lock()
	current := browser.pending == flow && !flow.consumed && time.Now().UTC().Before(flow.expiresAt) && subtle.ConstantTimeCompare(providedDigest[:], flow.stateDigest[:]) == 1
	if current {
		flow.consumed = true
		browser.pending = nil
	}
	browser.mu.Unlock()
	if !current {
		http.Error(w, "PayPal sign-in return is expired or already used", http.StatusConflict)
		return
	}
	result := browser.forwardCallback(r.Context(), state, code, providerError)
	w.Header().Set("Cache-Control", "no-store, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if result == "complete" {
		_, _ = io.WriteString(w, "<!doctype html><meta charset=utf-8><title>BHG sign-in return</title><p>Sign-in return accepted. Go back to BHG and refresh the Sandbox identity status.</p>")
	} else if result == "denied" {
		_, _ = io.WriteString(w, "<!doctype html><meta charset=utf-8><title>BHG sign-in return</title><p>PayPal sign-in was canceled. Go back to BHG; no identity receipt was saved.</p>")
	} else {
		_, _ = io.WriteString(w, "<!doctype html><meta charset=utf-8><title>BHG sign-in return</title><p>BHG could not verify the sign-in return. Go back to BHG and refresh the Sandbox identity status.</p>")
	}
	go browser.finish(flow)
}

func parsePayPalIdentityCallbackQuery(rawQuery string) (state, code, providerError string, err error) {
	if rawQuery == "" || len(rawQuery) > 6<<10 {
		return "", "", "", errors.New("callback query is missing or too large")
	}
	query, err := url.ParseQuery(rawQuery)
	if err != nil || len(query["state"]) != 1 || !bhgPayPalStatePattern.MatchString(query.Get("state")) {
		return "", "", "", errors.New("callback state is invalid")
	}
	state = query.Get("state")
	if len(query["code"]) == 1 && len(query["scope"]) == 1 && len(query) == 3 {
		code = query.Get("code")
		if code == "" || len(code) > 4096 || !utf8.ValidString(code) || !hasSafeOAuthCode(code) || !hasExactPayPalIdentityScopes(query.Get("scope")) {
			return "", "", "", errors.New("callback code or returned scope is invalid")
		}
		return state, code, "", nil
	}
	if len(query["error"]) == 1 && len(query) >= 2 && len(query) <= 3 && len(query["code"]) == 0 && len(query["scope"]) == 0 &&
		query.Get("error") == "access_denied" {
		for key := range query {
			if key != "state" && key != "error" && key != "error_description" {
				return "", "", "", errors.New("callback error parameters are not supported")
			}
		}
		if len(query["error_description"]) > 1 || len(query["error_description"]) == 1 &&
			(len(query.Get("error_description")) > 512 || strings.ContainsAny(query.Get("error_description"), "\x00\r\n")) {
			return "", "", "", errors.New("callback error details are invalid")
		}
		return state, "", "access_denied", nil
	}
	return "", "", "", errors.New("callback parameters are not supported")
}

func hasExactPayPalIdentityScopes(value string) bool {
	if strings.ContainsAny(value, "\t\r\n\x00") {
		return false
	}
	fields := strings.Fields(value)
	if len(fields) != 2 {
		return false
	}
	seen := map[string]bool{}
	for _, field := range fields {
		if field != "openid" && field != "https://uri.paypal.com/services/paypalattributes" {
			return false
		}
		if seen[field] {
			return false
		}
		seen[field] = true
	}
	return seen["openid"] && seen["https://uri.paypal.com/services/paypalattributes"]
}

func hasSafeOAuthCode(value string) bool {
	for _, char := range value {
		if char < 0x21 || char == 0x7f {
			return false
		}
	}
	return true
}

func (browser *packagedPayPalSystemBrowser) forwardCallback(parent context.Context, state, code, providerError string) string {
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	body, err := json.Marshal(struct {
		State string `json:"state"`
		Code  string `json:"code,omitempty"`
		Error string `json:"error,omitempty"`
	}{State: state, Code: code, Error: providerError})
	if err != nil {
		return "failed"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:8787"+bhgPayPalBrokerReturnPath, bytes.NewReader(body))
	if err != nil {
		return "failed"
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:8787")
	response, err := browser.transport.RoundTrip(request)
	if err != nil {
		return "failed"
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "failed"
	}
	var result struct {
		Result string `json:"result"`
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return "failed"
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return "failed"
	}
	switch result.Result {
	case "complete":
		return "complete"
	case "denied":
		return "denied"
	default:
		return "failed"
	}
}

func (browser *packagedPayPalSystemBrowser) finish(flow *packagedPayPalBrowserFlow) {
	if browser == nil || flow == nil {
		return
	}
	browser.mu.Lock()
	if browser.pending == flow {
		browser.pending = nil
	}
	browser.mu.Unlock()
	_ = flow.server.Close()
	_ = flow.listener.Close()
}

func (browser *packagedPayPalSystemBrowser) close() {
	if browser == nil {
		return
	}
	browser.mu.Lock()
	flow := browser.pending
	browser.pending = nil
	browser.mu.Unlock()
	if flow != nil {
		_ = flow.server.Close()
		_ = flow.listener.Close()
	}
}

func terminatePackagedUI(process *windowsisolation.AppContainerProcess, exitCode uint32) error {
	terminateErr := process.Terminate(exitCode)
	waitCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, waitErr := process.Wait(waitCtx)
	return errors.Join(terminateErr, waitErr)
}

type packagedProcessResult struct {
	exitCode uint32
	err      error
}
