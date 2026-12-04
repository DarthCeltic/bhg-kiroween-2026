//go:build windows

package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"golang.org/x/sys/windows/registry"
)

func TestProductServiceStartupComposesSyntheticStoreBeforeServing(t *testing.T) {
	runtime := newProtectedCompositionRuntime(t)
	store := qualifiedCompositionStore()
	dataRoot := t.TempDir()
	openerCalls := 0
	opener := productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, gotRoot string) (privatepersonal.Store, error) {
		openerCalls++
		if gotRoot != dataRoot {
			t.Fatalf("opener data root = %q, want %q", gotRoot, dataRoot)
		}
		return store, nil
	})
	clientIDSource := productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) {
		return "synthetic-desktop.apps.googleusercontent.com", nil
	})
	service := productService{
		googleClientIDSource:    clientIDSource,
		protectedWorkflowOpener: opener,
		payPalCredentialSlotOpener: func(_ *workbenchRuntime, _ string) error {
			return errors.New("synthetic protected PayPal slot unavailable")
		},
		watchOutboxRepository: compositionWatchOutboxRepository{},
	}

	// This is the same helper called by productService.Execute before it opens
	// the pipe listener and starts http.Server.Serve. The fake store is synthetic
	// contract evidence only and does not qualify production personal storage.
	if err := service.configureProtectedWorkflows(context.Background(), runtime, dataRoot); err != nil {
		t.Fatalf("productService.configureProtectedWorkflows(): %v", err)
	}
	if openerCalls != 1 {
		t.Fatalf("protected store opener calls = %d, want one", openerCalls)
	}
	if runtime.protectedWorkflows == nil || runtime.protectedWorkflows.gmailClient == nil || runtime.protectedWorkflows.sessions == nil {
		t.Fatal("service startup did not compose the Gmail client and trusted session resolver before serving")
	}
	if runtime.protectedWorkflows.store != store || runtime.protectedWorkflows.ownerID == "" || runtime.protectedWorkflows.browser == nil {
		t.Fatal("service startup did not bind the supplied store, service owner, and system browser opener")
	}
	if runtime.protectedWorkflows.continuityRepository == nil {
		t.Fatal("unavailable protected PayPal slot prevented local Continuity composition")
	}
	if runtime.paypalCredentialStore != nil || runtime.protectedWorkflows.paypalCredentialProvider != nil ||
		runtime.protectedWorkflows.paypalIdentity != nil || !isZeroPayPalSandboxScopeChecker(runtime.protectedWorkflows.paypalScopeChecker) {
		t.Fatal("unavailable protected PayPal credential slot must leave PayPal routes uncomposed")
	}
	if store.closeCalls != 0 {
		t.Fatalf("store Close() calls before runtime shutdown = %d, want runtime ownership", store.closeCalls)
	}
	assertServiceProtectedGatesStayClosed(t, runtime.api)
	if err := runtime.Close(); err != nil {
		t.Fatalf("close runtime: %v", err)
	}
	if store.closeCalls != 1 {
		t.Fatalf("store Close() calls after runtime shutdown = %d, want one", store.closeCalls)
	}
}

type noVaultCompositionOpener struct {
	openExistingCalls     int
	preflightCalls        int
	initializeCalls       int
	initializeRoot        string
	initializationStore   privatepersonal.Store
	beforePreflightReturn func()
}

func (opener *noVaultCompositionOpener) OpenProtectedStore(_ context.Context, dataRoot string) (privatepersonal.Store, error) {
	if opener != nil {
		opener.initializeCalls++
		opener.initializeRoot = dataRoot
	}
	if opener != nil && opener.initializationStore != nil {
		return opener.initializationStore, nil
	}
	return nil, errors.New("unexpected implicit or unapproved vault initialization")
}

func (opener *noVaultCompositionOpener) OpenExistingProtectedStore(context.Context, string) (privatepersonal.Store, error) {
	if opener != nil {
		opener.openExistingCalls++
	}
	return nil, privatepersonal.ErrStoreUninitialized
}

func (opener *noVaultCompositionOpener) PreflightPortableArchiveWithoutVault(context.Context, string, []byte, []byte) (privatepersonal.PortableArchivePreflight, error) {
	if opener != nil {
		opener.preflightCalls++
		if opener.beforePreflightReturn != nil {
			opener.beforePreflightReturn()
		}
	}
	return privatepersonal.PortableArchivePreflight{
		Archive: privatepersonal.PortableArchiveMetadata{
			ID: strings.Repeat("a", 32), CreatedAt: time.Date(2026, time.November, 21, 12, 0, 0, 0, time.UTC),
			ArchiveSizeBytes: 512, ArchiveSHA256: strings.Repeat("b", 64), SnapshotSizeBytes: 256,
			SnapshotSHA256: strings.Repeat("c", 64), EngineVersion: privatepersonal.RequiredSQLCipherVersion,
			CheckpointSequence: 2, CheckpointSHA256: strings.Repeat("d", 64), SourceVaultSHA256: strings.Repeat("e", 64),
			FreshnessStatus: "current-at-export", OwnerActionRequired: false, OwnerConfirmationRequired: false,
		},
		State: "ephemeral-read-only-preflight", DatabaseIntegrity: "verified-read-only",
		EngineVersion: privatepersonal.RequiredSQLCipherVersion, SchemaVersion: 1, StoreRevision: 3, ItemCount: 0,
		ContentClassification: "synthetic-fixture", DeletionCheckpointStatus: "not-independently-verified",
		CandidatePersisted: false, ActivationAllowed: false,
		Blockers: []string{"synthetic inspection cannot establish previous-owner binding or freshness"},
	}, nil
}

func TestProductServiceNoVaultStartupKeepsOwnerEnrollmentAvailableAndGatesStorageActions(t *testing.T) {
	dataRoot := t.TempDir()
	markerRoot := filepath.Join(dataRoot, "runtime")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create disposable service runtime directory: %v", err)
	}
	runtime, err := newWorkbenchRuntimeWithStorageRoots(dataRoot, markerRoot, "127.0.0.1:8787", "http://localhost:8787")
	if err != nil {
		t.Fatalf("create disposable service runtime: %v", err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("close disposable service runtime: %v", err)
		}
	})
	opener := &noVaultCompositionOpener{}
	service := productService{packageFamily: "DarthCeltic.BHG_synthetic", protectedWorkflowOpener: opener}
	configureErr := service.configureProtectedWorkflows(context.Background(), runtime, dataRoot)
	if !errors.Is(configureErr, privatepersonal.ErrStoreUninitialized) {
		t.Fatalf("configure protected workflows error = %v, want uninitialized-vault sentinel", configureErr)
	}
	if opener.openExistingCalls != 1 || opener.initializeCalls != 0 || runtime.protectedWorkflows != nil {
		t.Fatalf("no-vault startup calls = existing %d, initialize %d, protected workflows %v; want one read-only open, no bootstrap, no workflows", opener.openExistingCalls, opener.initializeCalls, runtime.protectedWorkflows != nil)
	}

	ownerStatus := httptest.NewRecorder()
	runtime.api.ServeHTTP(ownerStatus, authenticatedPackagedRequest(http.MethodGet, "/api/v1/owner-verification/status", ""))
	if ownerStatus.Code != http.StatusOK || !strings.Contains(ownerStatus.Body.String(), `"available":true`) {
		t.Fatalf("owner verification status before vault initialization = %d %s, want available service owner-auth store", ownerStatus.Code, ownerStatus.Body.String())
	}
	enrollment := httptest.NewRecorder()
	runtime.api.ServeHTTP(enrollment, authenticatedPackagedRequest(http.MethodPost, "/api/v1/owner-verification/enrollment/options", "{}"))
	if enrollment.Code != http.StatusOK || !strings.Contains(enrollment.Body.String(), `"userVerification":"required"`) {
		t.Fatalf("owner enrollment options before vault initialization = %d %s, want UV-required enrollment challenge", enrollment.Code, enrollment.Body.String())
	}
	if _, err := os.Lstat(filepath.Join(dataRoot, "personal-vault")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owner enrollment created personal-vault path: %v, want absent", err)
	}

	gate := newProductServiceNoVaultGate(service, runtime, dataRoot, configureErr)
	if gate == nil {
		t.Fatal("no-vault lifecycle did not register an authenticated first-run storage gate")
	}
	mux := http.NewServeMux()
	gate.register(mux)
	status := httptest.NewRecorder()
	mux.ServeHTTP(status, authenticatedPackagedRequest(http.MethodGet, productNoVaultStatusPath, ""))
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"state":"no_vault"`) ||
		!strings.Contains(status.Body.String(), `"activation_allowed":false`) {
		t.Fatalf("no-vault packaged status = %d %s, want no-vault state with activation closed", status.Code, status.Body.String())
	}

	preflightRequest := authenticatedPackagedRequest(http.MethodPost, productNoVaultPreflightPath, "synthetic archive bytes")
	preflightRequest.Header.Set("Content-Type", productNoVaultArchiveMIME)
	preflightRequest.Header.Set(productNoVaultKeyHeader, strings.Repeat("a", 64))
	preflightRequest.Header.Set("X-BHG-Owner-Started", "true")
	preflight := httptest.NewRecorder()
	mux.ServeHTTP(preflight, preflightRequest)
	if preflight.Code != http.StatusUnauthorized || opener.preflightCalls != 0 {
		t.Fatalf("preflight without current owner session = %d %s; preflight calls %d, want 401 and zero calls", preflight.Code, preflight.Body.String(), opener.preflightCalls)
	}
	initializeRequest := authenticatedPackagedRequest(http.MethodPost, productNoVaultInitializePath, `{"confirmation":"INITIALIZE NEW EMPTY VAULT"}`)
	initializeRequest.Header.Set("Content-Type", "application/json")
	initializeRequest.Header.Set("X-BHG-Owner-Started", "true")
	initialize := httptest.NewRecorder()
	mux.ServeHTTP(initialize, initializeRequest)
	if initialize.Code != http.StatusUnauthorized || opener.initializeCalls != 0 || opener.openExistingCalls != 1 {
		t.Fatalf("initialization without current owner session = %d %s; opener calls existing=%d initialize=%d; want 401 and no new calls", initialize.Code, initialize.Body.String(), opener.openExistingCalls, opener.initializeCalls)
	}
	if _, err := os.Lstat(filepath.Join(dataRoot, "personal-vault")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unauthorized first-run requests changed personal-vault path: %v, want absent", err)
	}
}

func TestProductServiceNoVaultSessionEnablesReadOnlyInspectionAndSeparateEmptyInitialization(t *testing.T) {
	dataRoot := t.TempDir()
	markerRoot := filepath.Join(dataRoot, "runtime")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create disposable service runtime directory: %v", err)
	}
	runtime, err := newWorkbenchRuntimeWithStorageRoots(dataRoot, markerRoot, "127.0.0.1:8787", "http://localhost:8787")
	if err != nil {
		t.Fatalf("create disposable service runtime: %v", err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("close disposable service runtime: %v", err)
		}
	})
	opener := &noVaultCompositionOpener{initializationStore: qualifiedCompositionStore()}
	service := productService{
		packageFamily: "DarthCeltic.BHG_synthetic", protectedWorkflowOpener: opener,
		watchOutboxRepository: compositionWatchOutboxRepository{},
	}
	configureErr := service.configureProtectedWorkflows(context.Background(), runtime, dataRoot)
	if !errors.Is(configureErr, privatepersonal.ErrStoreUninitialized) {
		t.Fatalf("configure protected workflows error = %v, want uninitialized-vault sentinel", configureErr)
	}
	gate := newProductServiceNoVaultGate(service, runtime, dataRoot, configureErr)
	mux := http.NewServeMux()
	gate.register(mux)

	sessionCookie := enrollAndEstablishSyntheticPackagedOwnerSession(t, runtime)
	if _, err := os.Lstat(filepath.Join(dataRoot, "personal-vault")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owner enrollment/session created personal-vault path: %v, want absent", err)
	}

	preflightRequest := authenticatedPackagedRequest(http.MethodPost, productNoVaultPreflightPath, "synthetic archive bytes")
	preflightRequest.AddCookie(sessionCookie)
	preflightRequest.Header.Set("Content-Type", productNoVaultArchiveMIME)
	preflightRequest.Header.Set(productNoVaultKeyHeader, strings.Repeat("a", 64))
	preflightRequest.Header.Set("X-BHG-Owner-Started", "true")
	preflight := httptest.NewRecorder()
	mux.ServeHTTP(preflight, preflightRequest)
	if preflight.Code != http.StatusOK || !strings.Contains(preflight.Body.String(), `"candidate_persisted":false`) ||
		!strings.Contains(preflight.Body.String(), `"activation_allowed":false`) || !strings.Contains(preflight.Body.String(), `"state":"ephemeral-read-only-preflight"`) {
		t.Fatalf("authenticated synthetic no-vault preflight = %d %s, want bounded ephemeral metadata with persistence and activation false", preflight.Code, preflight.Body.String())
	}
	if opener.preflightCalls != 1 || opener.initializeCalls != 0 || runtime.protectedWorkflows != nil {
		t.Fatalf("after archive inspection: preflight calls %d, initialization calls %d, protected workflows %v; want one inspection and no vault initialization", opener.preflightCalls, opener.initializeCalls, runtime.protectedWorkflows != nil)
	}
	if strings.Contains(preflight.Body.String(), "synthetic archive bytes") || strings.Contains(preflight.Body.String(), strings.Repeat("a", 64)) {
		t.Fatalf("preflight response exposed archive bytes or recovery key: %s", preflight.Body.String())
	}

	initializeRequest := authenticatedPackagedRequest(http.MethodPost, productNoVaultInitializePath, `{"confirmation":"INITIALIZE NEW EMPTY VAULT"}`)
	initializeRequest.AddCookie(sessionCookie)
	initializeRequest.Header.Set("Content-Type", "application/json")
	initializeRequest.Header.Set("X-BHG-Owner-Started", "true")
	initialize := httptest.NewRecorder()
	mux.ServeHTTP(initialize, initializeRequest)
	if initialize.Code != http.StatusCreated || !strings.Contains(initialize.Body.String(), `"state":"initialized"`) ||
		!strings.Contains(initialize.Body.String(), `"activation_allowed":false`) {
		t.Fatalf("explicit owner empty-vault initialization = %d %s, want separate initialized state with activation closed", initialize.Code, initialize.Body.String())
	}
	if opener.openExistingCalls != 2 || opener.initializeCalls != 1 || opener.preflightCalls != 1 || gate.state != "initialized" {
		t.Fatalf("final lifecycle calls existing=%d initialize=%d preflight=%d gate=%q; want recheck, one explicit init, one inspection, initialized", opener.openExistingCalls, opener.initializeCalls, opener.preflightCalls, gate.state)
	}
}

func TestProductServiceNoVaultInitializationPreservesOptionalPortableRecoveryProvider(t *testing.T) {
	for _, test := range []struct {
		name              string
		withOwnerProvider bool
	}{
		{name: "provider is preserved", withOwnerProvider: true},
		{name: "absent provider keeps synthetic Passport only"},
	} {
		t.Run(test.name, func(t *testing.T) {
			runtime, dataRoot := newDisposableNoVaultRuntime(t)
			store := &compositionStore{status: privatepersonal.Status{
				State: "synthetic-only-unqualified", EngineVersion: privatepersonal.RequiredSQLCipherVersion + " community",
			}}
			baseOpener := &noVaultCompositionOpener{initializationStore: store}
			var recoveryOwner *servicePortableRecoveryOwnerStub
			var recoveryProvider *noVaultPortableRecoveryOwnerOpener
			var opener productServiceProtectedWorkflowOpener = baseOpener
			if test.withOwnerProvider {
				recoveryOwner = &servicePortableRecoveryOwnerStub{}
				recoveryProvider = &noVaultPortableRecoveryOwnerOpener{
					noVaultCompositionOpener: baseOpener,
					owner:                    recoveryOwner,
				}
				opener = recoveryProvider
			}
			service := productService{packageFamily: "DarthCeltic.BHG_synthetic", protectedWorkflowOpener: opener}
			configureErr := service.configureProtectedWorkflows(context.Background(), runtime, dataRoot)
			if !errors.Is(configureErr, privatepersonal.ErrStoreUninitialized) {
				t.Fatalf("configure protected workflows error = %v, want no-vault sentinel", configureErr)
			}
			gate := newProductServiceNoVaultGate(service, runtime, dataRoot, configureErr)
			if gate == nil {
				t.Fatal("no-vault lifecycle did not register the authenticated initialization path")
			}
			cookie := enrollAndEstablishSyntheticPackagedOwnerSession(t, runtime)
			mux := http.NewServeMux()
			gate.register(mux)
			request := authenticatedPackagedRequest(http.MethodPost, productNoVaultInitializePath, `{"confirmation":"INITIALIZE NEW EMPTY VAULT"}`)
			request.AddCookie(cookie)
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("X-BHG-Owner-Started", "true")
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, request)
			if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"activation_allowed":false`) {
				t.Fatalf("explicit empty-vault initialization = %d %s; want initialized with activation unavailable", response.Code, response.Body.String())
			}
			if baseOpener.openExistingCalls != 2 || baseOpener.initializeCalls != 1 || baseOpener.initializeRoot != dataRoot {
				t.Fatalf("no-vault opener calls = existing %d, initialize %d at %q; want two existing-state checks and one creation at %q",
					baseOpener.openExistingCalls, baseOpener.initializeCalls, baseOpener.initializeRoot, dataRoot)
			}
			if runtime.syntheticPassportStore != store || runtime.protectedWorkflows != nil {
				t.Fatalf("initialized service composition = synthetic store %T, general workflows %v; want fixed synthetic Passport route only",
					runtime.syntheticPassportStore, runtime.protectedWorkflows != nil)
			}
			if test.withOwnerProvider {
				if recoveryProvider.providerCalls != 1 || recoveryProvider.gotDataRoot != dataRoot || recoveryProvider.gotStore != store {
					t.Fatalf("preserved provider calls=%d root=%q store=%T; want one call with the created service root and same store",
						recoveryProvider.providerCalls, recoveryProvider.gotDataRoot, recoveryProvider.gotStore)
				}
			} else if recoveryOwner != nil {
				t.Fatal("absent provider unexpectedly created a recovery owner")
			}

			passportStatus := httptest.NewRecorder()
			passportRequest := authenticatedPackagedRequest(http.MethodGet, "/api/v1/acceptance/passport/restart/status", "")
			passportRequest.AddCookie(cookie)
			runtime.api.ServeHTTP(passportStatus, passportRequest)
			if passportStatus.Code != http.StatusOK || !strings.Contains(passportStatus.Body.String(), `"available":true`) {
				t.Fatalf("fixed synthetic Passport readiness = %d %s; want available with or without the optional recovery provider",
					passportStatus.Code, passportStatus.Body.String())
			}

			archiveRequest := authenticatedPackagedRequest(http.MethodPost, "/api/v1/storage/portable-archives", `{"confirm_synthetic_only":true,"confirm_portable_export":true,"confirm_external_copy_limitation":true}`)
			archiveRequest.AddCookie(cookie)
			archiveRequest.Header.Set("Content-Type", "application/json")
			archiveResponse := httptest.NewRecorder()
			runtime.api.ServeHTTP(archiveResponse, archiveRequest)
			ownerCalls := 0
			if recoveryOwner != nil {
				ownerCalls = recoveryOwner.createCalls
			}
			if archiveResponse.Code != http.StatusConflict || ownerCalls != 0 {
				t.Fatalf("portable archive creation = %d owner calls %d body %q; want action blocked before owner call",
					archiveResponse.Code, ownerCalls, archiveResponse.Body.String())
			}
			assertServiceProtectedGatesStayClosed(t, runtime.api)
		})
	}
}

func TestNoVaultPreflightWithholdsResultWhenOwnerSessionIsRevokedBeforeReturn(t *testing.T) {
	runtime, dataRoot := newDisposableNoVaultRuntime(t)
	opener := &noVaultCompositionOpener{}
	service := productService{packageFamily: "DarthCeltic.BHG_synthetic", protectedWorkflowOpener: opener}
	configureErr := service.configureProtectedWorkflows(context.Background(), runtime, dataRoot)
	if !errors.Is(configureErr, privatepersonal.ErrStoreUninitialized) {
		t.Fatalf("configure protected workflows error = %v, want no-vault sentinel", configureErr)
	}
	cookie := enrollAndEstablishSyntheticPackagedOwnerSession(t, runtime)
	session, err := runtime.ownerAuth.ResolveOwnerSession(context.Background(), cookie.Value)
	if err != nil {
		t.Fatalf("resolve synthetic owner session before preflight: %v", err)
	}
	opener.beforePreflightReturn = func() {
		if err := runtime.ownerAuth.RevokeOwnerSession(context.Background(), session.OwnerID(), session.SessionID()); err != nil {
			t.Errorf("revoke synthetic owner session during preflight: %v", err)
		}
	}
	gate := newProductServiceNoVaultGate(service, runtime, dataRoot, configureErr)
	mux := http.NewServeMux()
	gate.register(mux)
	request := authenticatedPackagedRequest(http.MethodPost, productNoVaultPreflightPath, "synthetic archive bytes")
	request.AddCookie(cookie)
	request.Header.Set("Content-Type", productNoVaultArchiveMIME)
	request.Header.Set(productNoVaultKeyHeader, strings.Repeat("a", 64))
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized || strings.Contains(response.Body.String(), strings.Repeat("a", 32)) ||
		strings.Contains(response.Body.String(), `"archive"`) || opener.preflightCalls != 1 {
		t.Fatalf("preflight after concurrent owner-session revocation = %d %s; helper calls %d; want 401 with no archive result", response.Code, response.Body.String(), opener.preflightCalls)
	}
	assertNoVaultOrPreflightCandidate(t, dataRoot)
}

func TestNoVaultInitializationDoesNotCreateVaultWhenOwnerSessionIsRevokedBeforeCommit(t *testing.T) {
	runtime, dataRoot := newDisposableNoVaultRuntime(t)
	opener := &noVaultCompositionOpener{initializationStore: qualifiedCompositionStore()}
	service := productService{
		packageFamily: "DarthCeltic.BHG_synthetic", protectedWorkflowOpener: opener,
		watchOutboxRepository: compositionWatchOutboxRepository{},
	}
	configureErr := service.configureProtectedWorkflows(context.Background(), runtime, dataRoot)
	if !errors.Is(configureErr, privatepersonal.ErrStoreUninitialized) {
		t.Fatalf("configure protected workflows error = %v, want no-vault sentinel", configureErr)
	}
	cookie := enrollAndEstablishSyntheticPackagedOwnerSession(t, runtime)
	session, err := runtime.ownerAuth.ResolveOwnerSession(context.Background(), cookie.Value)
	if err != nil {
		t.Fatalf("resolve synthetic owner session before initialization: %v", err)
	}
	gate := newProductServiceNoVaultGate(service, runtime, dataRoot, configureErr)
	mux := http.NewServeMux()
	gate.register(mux)
	body := &ownerSessionRevocationBlockingBody{
		entered: make(chan struct{}), release: make(chan struct{}),
		value: []byte(`{"confirmation":"INITIALIZE NEW EMPTY VAULT"}`),
	}
	request := authenticatedPackagedRequest(http.MethodPost, productNoVaultInitializePath, "")
	request.Body = io.NopCloser(body)
	request.AddCookie(cookie)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	finished := make(chan struct{})
	go func() {
		mux.ServeHTTP(response, request)
		close(finished)
	}()
	select {
	case <-body.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("initialize handler did not reach the bounded request body")
	}
	if err := runtime.ownerAuth.RevokeOwnerSession(context.Background(), session.OwnerID(), session.SessionID()); err != nil {
		t.Fatalf("revoke owner session before initialization commit: %v", err)
	}
	close(body.release)
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("initialize handler did not finish after request body release")
	}
	if response.Code != http.StatusUnauthorized || opener.openExistingCalls != 1 || opener.initializeCalls != 0 || gate.state != "no_vault" {
		t.Fatalf("revoked-session initialization = %d %s; existing opens %d, bootstrap calls %d, gate state %q; want 401, no recheck/bootstrap, and no-vault state", response.Code, response.Body.String(), opener.openExistingCalls, opener.initializeCalls, gate.state)
	}
	assertNoVaultOrPreflightCandidate(t, dataRoot)
}

type ownerSessionRevocationBlockingBody struct {
	entered chan struct{}
	release chan struct{}
	value   []byte
	done    bool
}

func (body *ownerSessionRevocationBlockingBody) Read(target []byte) (int, error) {
	if body.done {
		return 0, io.EOF
	}
	body.done = true
	close(body.entered)
	<-body.release
	return copy(target, body.value), nil
}

func newDisposableNoVaultRuntime(t *testing.T) (*workbenchRuntime, string) {
	t.Helper()
	dataRoot := t.TempDir()
	markerRoot := filepath.Join(dataRoot, "runtime")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create disposable service runtime directory: %v", err)
	}
	runtime, err := newWorkbenchRuntimeWithStorageRoots(dataRoot, markerRoot, "127.0.0.1:8787", "http://localhost:8787")
	if err != nil {
		t.Fatalf("create disposable service runtime: %v", err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("close disposable service runtime: %v", err)
		}
	})
	return runtime, dataRoot
}

func assertNoVaultOrPreflightCandidate(t *testing.T, dataRoot string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(dataRoot, "personal-vault")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("personal-vault path after rejected no-vault action = %v, want absent", err)
	}
	entries, err := os.ReadDir(dataRoot)
	if err != nil {
		t.Fatalf("inspect disposable service root after rejected no-vault action: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".bhg-portable-preflight-") {
			t.Fatalf("rejected no-vault action left a preflight candidate %q", entry.Name())
		}
	}
}

func enrollAndEstablishSyntheticPackagedOwnerSession(t *testing.T, runtime *workbenchRuntime) *http.Cookie {
	t.Helper()
	enrollmentResponse := httptest.NewRecorder()
	runtime.api.ServeHTTP(enrollmentResponse, authenticatedPackagedRequest(http.MethodPost, "/api/v1/owner-verification/enrollment/options", "{}"))
	if enrollmentResponse.Code != http.StatusOK {
		t.Fatalf("begin synthetic owner enrollment = %d %s", enrollmentResponse.Code, enrollmentResponse.Body.String())
	}
	var enrollment ownerauth.RegistrationOptions
	if err := json.Unmarshal(enrollmentResponse.Body.Bytes(), &enrollment); err != nil {
		t.Fatalf("decode synthetic owner enrollment options: %v", err)
	}
	encodedUserHandle, ok := enrollment.Options.Response.User.ID.(string)
	if !ok {
		t.Fatalf("synthetic owner enrollment user handle has type %T", enrollment.Options.Response.User.ID)
	}
	userHandle, err := base64.RawURLEncoding.DecodeString(encodedUserHandle)
	if err != nil {
		t.Fatalf("decode synthetic owner handle: %v", err)
	}
	authenticator, err := newSyntheticWebAuthnAuthenticator()
	if err != nil {
		t.Fatalf("create synthetic WebAuthn authenticator: %v", err)
	}
	registration, err := authenticator.registrationResponse(
		enrollment.Options.Response.RelyingParty.ID,
		"http://localhost:8787",
		enrollment.Options.Response.Challenge.String(),
	)
	if err != nil {
		t.Fatalf("create synthetic owner registration response: %v", err)
	}
	registrationBody, err := json.Marshal(map[string]any{"ceremony_id": enrollment.CeremonyID, "credential": json.RawMessage(registration)})
	if err != nil {
		t.Fatalf("marshal synthetic owner registration: %v", err)
	}
	registrationRequest := authenticatedPackagedRequest(http.MethodPost, "/api/v1/owner-verification/enrollment/complete", string(registrationBody))
	registrationRequest.Header.Set("Content-Type", "application/json")
	registrationComplete := httptest.NewRecorder()
	runtime.api.ServeHTTP(registrationComplete, registrationRequest)
	if registrationComplete.Code != http.StatusOK || !strings.Contains(registrationComplete.Body.String(), `"enrolled":true`) {
		t.Fatalf("complete synthetic owner enrollment = %d %s", registrationComplete.Code, registrationComplete.Body.String())
	}

	sessionOptionsResponse := httptest.NewRecorder()
	runtime.api.ServeHTTP(sessionOptionsResponse, authenticatedPackagedRequest(http.MethodPost, "/api/v1/owner-session/options", "{}"))
	if sessionOptionsResponse.Code != http.StatusOK {
		t.Fatalf("begin synthetic owner session = %d %s", sessionOptionsResponse.Code, sessionOptionsResponse.Body.String())
	}
	var sessionOptions ownerauth.ActionOptions
	if err := json.Unmarshal(sessionOptionsResponse.Body.Bytes(), &sessionOptions); err != nil {
		t.Fatalf("decode synthetic owner-session options: %v", err)
	}
	assertion, err := authenticator.assertionResponse(
		enrollment.Options.Response.RelyingParty.ID,
		"http://localhost:8787",
		sessionOptions.Options.Response.Challenge.String(),
		userHandle,
	)
	if err != nil {
		t.Fatalf("create synthetic owner-session assertion: %v", err)
	}
	sessionBody, err := json.Marshal(map[string]any{"ceremony_id": sessionOptions.CeremonyID, "assertion": json.RawMessage(assertion)})
	if err != nil {
		t.Fatalf("marshal synthetic owner-session assertion: %v", err)
	}
	sessionRequest := authenticatedPackagedRequest(http.MethodPost, "/api/v1/owner-session/complete", string(sessionBody))
	sessionRequest.Header.Set("Content-Type", "application/json")
	sessionComplete := httptest.NewRecorder()
	runtime.api.ServeHTTP(sessionComplete, sessionRequest)
	if sessionComplete.Code != http.StatusOK || !strings.Contains(sessionComplete.Body.String(), `"verified":true`) {
		t.Fatalf("complete synthetic owner session = %d %s", sessionComplete.Code, sessionComplete.Body.String())
	}
	for _, cookie := range sessionComplete.Result().Cookies() {
		if cookie.Name == serviceOwnerSessionCookieName && cookie.Value != "" {
			return cookie
		}
	}
	t.Fatal("synthetic owner-session completion returned no owner-session cookie")
	return nil
}

func TestProductServiceStartupKeepsProtectedRoutesUnavailableAndClosesRejectedStore(t *testing.T) {
	tests := []struct {
		name  string
		setup func() (productServiceGoogleOAuthClientIDSource, productServiceProtectedWorkflowOpener, *compositionStore, *int, int, int)
	}{
		{
			name: "missing opener", setup: func() (productServiceGoogleOAuthClientIDSource, productServiceProtectedWorkflowOpener, *compositionStore, *int, int, int) {
				source := productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "synthetic-desktop.apps.googleusercontent.com", nil })
				return source, nil, nil, nil, 0, 0
			},
		},
		{
			name: "unqualified store", setup: func() (productServiceGoogleOAuthClientIDSource, productServiceProtectedWorkflowOpener, *compositionStore, *int, int, int) {
				store := &compositionStore{status: privatepersonal.Status{State: "synthetic-only-unqualified"}}
				openCalls := new(int)
				opener := productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
					(*openCalls)++
					return store, nil
				})
				source := productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "synthetic-desktop.apps.googleusercontent.com", nil })
				return source, opener, store, openCalls, 1, 1
			},
		},
		{
			name: "unqualified store without Google setup", setup: func() (productServiceGoogleOAuthClientIDSource, productServiceProtectedWorkflowOpener, *compositionStore, *int, int, int) {
				store := &compositionStore{status: privatepersonal.Status{State: "synthetic-only-unqualified"}}
				openCalls := new(int)
				opener := productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
					(*openCalls)++
					return store, nil
				})
				return nil, opener, store, openCalls, 1, 1
			},
		},
		{
			name: "locked store", setup: func() (productServiceGoogleOAuthClientIDSource, productServiceProtectedWorkflowOpener, *compositionStore, *int, int, int) {
				store := &compositionStore{status: privatepersonal.Status{State: "unavailable", Locked: true}}
				openCalls := new(int)
				opener := productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
					(*openCalls)++
					return store, nil
				})
				source := productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "synthetic-desktop.apps.googleusercontent.com", nil })
				return source, opener, store, openCalls, 1, 1
			},
		},
		{
			name: "store status error", setup: func() (productServiceGoogleOAuthClientIDSource, productServiceProtectedWorkflowOpener, *compositionStore, *int, int, int) {
				store := &compositionStore{statusErr: errors.New("synthetic status failure")}
				openCalls := new(int)
				opener := productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
					(*openCalls)++
					return store, nil
				})
				source := productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "synthetic-desktop.apps.googleusercontent.com", nil })
				return source, opener, store, openCalls, 1, 1
			},
		},
		{
			name: "opener error with returned store", setup: func() (productServiceGoogleOAuthClientIDSource, productServiceProtectedWorkflowOpener, *compositionStore, *int, int, int) {
				store := qualifiedCompositionStore()
				openCalls := new(int)
				opener := productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
					(*openCalls)++
					return store, errors.New("synthetic open failure")
				})
				source := productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "synthetic-desktop.apps.googleusercontent.com", nil })
				return source, opener, store, openCalls, 1, 1
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runtime := newProtectedCompositionRuntime(t)
			clientIDSource, opener, returnedStore, openCalls, wantOpenCalls, wantClosed := test.setup()
			service := productService{googleClientIDSource: clientIDSource, protectedWorkflowOpener: opener}
			err := service.configureProtectedWorkflows(context.Background(), runtime, t.TempDir())
			if err == nil {
				t.Fatal("startup helper succeeded without a valid protected-store opener result")
			}
			wantErrorText := map[string]string{
				"missing opener":                         "no service-owned protected-store opener",
				"unqualified store":                      "outside the pinned synthetic-only candidate",
				"unqualified store without Google setup": "outside the pinned synthetic-only candidate",
				"locked store":                           "locked or outside the pinned",
				"store status error":                     "read BHG service protected personal store status",
				"opener error with returned store":       "open BHG service protected personal store",
			}[test.name]
			if !strings.Contains(err.Error(), wantErrorText) {
				t.Fatalf("startup error = %q, want recovery guidance containing %q", err, wantErrorText)
			}
			if runtime.protectedWorkflows != nil {
				t.Fatal("rejected startup dependencies partially registered Gmail or Passport")
			}
			if openCalls != nil && *openCalls != wantOpenCalls {
				t.Fatalf("protected-store opener calls = %d, want %d", *openCalls, wantOpenCalls)
			}
			if returnedStore != nil && returnedStore.closeCalls != wantClosed {
				t.Fatalf("rejected store Close() calls = %d, want %d", returnedStore.closeCalls, wantClosed)
			}
			assertServiceProtectedGatesStayClosed(t, runtime.api)
		})
	}
}

func TestProductServiceStartupMountsOnlyTheFixedSyntheticPassportWorkflowForPinnedCandidate(t *testing.T) {
	runtime := newProtectedCompositionRuntime(t)
	store := &compositionStore{status: privatepersonal.Status{
		State: "synthetic-only-unqualified", EngineVersion: privatepersonal.RequiredSQLCipherVersion + " community",
	}}
	openCalls := 0
	service := productService{
		packageFamily: "synthetic.bhg.testfamily",
		googleClientIDSource: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) {
			t.Fatal("synthetic-only startup must not initialize OAuth or read a mailbox")
			return "", nil
		}),
		protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
			openCalls++
			return store, nil
		}),
	}
	if err := service.configureProtectedWorkflows(context.Background(), runtime, t.TempDir()); err != nil {
		t.Fatalf("configure fixed synthetic Passport workflow: %v", err)
	}
	if openCalls != 1 || runtime.syntheticPassportStore != store || runtime.protectedWorkflows != nil {
		t.Fatalf("synthetic-only composition = opens %d, store %T, general workflows %v; want one pinned store, fixed synthetic route only", openCalls, runtime.syntheticPassportStore, runtime.protectedWorkflows != nil)
	}
	if store.closeCalls != 0 {
		t.Fatalf("synthetic Passport store closed before runtime shutdown %d times, want 0", store.closeCalls)
	}
	assertServiceProtectedGatesStayClosed(t, runtime.api)
	if err := runtime.Close(); err != nil {
		t.Fatalf("close runtime: %v", err)
	}
	if store.closeCalls != 1 {
		t.Fatalf("synthetic Passport store close count = %d, want one", store.closeCalls)
	}
}

func TestProductServiceMountsOpenerProvidedPortableRecoveryOnSyntheticStore(t *testing.T) {
	runtime := newProtectedCompositionRuntime(t)
	store := &compositionStore{status: privatepersonal.Status{
		State: "synthetic-only-unqualified", EngineVersion: privatepersonal.RequiredSQLCipherVersion + " community",
	}}
	owner := &servicePortableRecoveryOwnerStub{}
	dataRoot := t.TempDir()
	opener := &servicePortableRecoveryOwnerOpener{
		store: store,
		owner: owner,
	}
	service := productService{
		packageFamily:           "synthetic.bhg.testfamily",
		protectedWorkflowOpener: opener,
	}
	if err := configureProductServiceProtectedWorkflows(context.Background(), runtime, dataRoot, service.packageFamily, nil, opener, nil, nil); err != nil {
		t.Fatalf("configure synthetic service with portable recovery owner: %v", err)
	}
	if opener.recoveryOwnerCalls != 1 || opener.gotDataRoot != dataRoot || opener.gotStore != store {
		t.Fatalf("portable recovery provider received calls=%d root=%q store=%T, want one call for the service root and opened store", opener.recoveryOwnerCalls, opener.gotDataRoot, opener.gotStore)
	}

	cookie := enrollAndEstablishSyntheticPackagedOwnerSession(t, runtime)
	request := authenticatedPackagedRequest(http.MethodPost, "/api/v1/storage/portable-archives", `{"confirm_synthetic_only":true,"confirm_portable_export":true,"confirm_external_copy_limitation":true}`)
	request.AddCookie(cookie)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	runtime.api.ServeHTTP(response, request)
	if owner.createCalls != 0 || response.Code != http.StatusConflict ||
		!strings.Contains(response.Body.String(), "sensitive owner actions are unavailable") {
		t.Fatalf("portable recovery create without qualified service authorization = owner calls %d, status %d, body %q; want denial before the recovery owner is invoked", owner.createCalls, response.Code, response.Body.String())
	}
	if runtime.protectedWorkflows != nil || runtime.syntheticPassportStore != store {
		t.Fatal("portable recovery composition changed the fixed synthetic-only service boundary")
	}
	assertServiceProtectedGatesStayClosed(t, runtime.api)
	if err := runtime.Close(); err != nil {
		t.Fatalf("close synthetic service runtime: %v", err)
	}
}

type servicePortableRecoveryOwnerOpener struct {
	store              privatepersonal.Store
	owner              privatepersonal.PortableRecoveryOwner
	recoveryOwnerCalls int
	gotDataRoot        string
	gotStore           privatepersonal.Store
}

func (opener *servicePortableRecoveryOwnerOpener) OpenProtectedStore(context.Context, string) (privatepersonal.Store, error) {
	return opener.store, nil
}

func (opener *servicePortableRecoveryOwnerOpener) NewPortableRecoveryOwner(
	_ context.Context,
	dataRoot string,
	store privatepersonal.Store,
) (privatepersonal.PortableRecoveryOwner, error) {
	opener.recoveryOwnerCalls++
	opener.gotDataRoot = dataRoot
	opener.gotStore = store
	return opener.owner, nil
}

type noVaultPortableRecoveryOwnerOpener struct {
	*noVaultCompositionOpener
	owner         privatepersonal.PortableRecoveryOwner
	providerCalls int
	gotDataRoot   string
	gotStore      privatepersonal.Store
}

func (opener *noVaultPortableRecoveryOwnerOpener) NewPortableRecoveryOwner(
	_ context.Context,
	dataRoot string,
	store privatepersonal.Store,
) (privatepersonal.PortableRecoveryOwner, error) {
	opener.providerCalls++
	opener.gotDataRoot = dataRoot
	opener.gotStore = store
	return opener.owner, nil
}

type servicePortableRecoveryOwnerStub struct {
	createCalls int
}

func (owner *servicePortableRecoveryOwnerStub) CreatePortableArchive(context.Context) (privatepersonal.PortableArchiveExport, error) {
	owner.createCalls++
	return privatepersonal.PortableArchiveExport{}, privatepersonal.ErrUnavailable
}

func (*servicePortableRecoveryOwnerStub) VerifyPortableArchiveDelivery(context.Context, string, string, []byte, []byte) (privatepersonal.PortableArchiveDeliveryProof, error) {
	return privatepersonal.PortableArchiveDeliveryProof{}, privatepersonal.ErrUnavailable
}

func (*servicePortableRecoveryOwnerStub) ConfirmPortableArchiveExport(context.Context, privatepersonal.PortableArchiveDeliveryProof) error {
	return privatepersonal.ErrUnavailable
}

func (*servicePortableRecoveryOwnerStub) PreviewPortableArchive(context.Context, []byte, []byte) (privatepersonal.PortableRestorePreview, error) {
	return privatepersonal.PortableRestorePreview{}, privatepersonal.ErrUnavailable
}

func (*servicePortableRecoveryOwnerStub) ReviewPortableRestore(context.Context, string, string, string, string, string) (privatepersonal.PortableRestoreReview, error) {
	return privatepersonal.PortableRestoreReview{}, privatepersonal.ErrUnavailable
}

func (*servicePortableRecoveryOwnerStub) ActivatePortableRestore(context.Context, string, string, string, string, string) (privatepersonal.PortableRestoreActivation, error) {
	return privatepersonal.PortableRestoreActivation{}, privatepersonal.ErrUnavailable
}

func TestPinnedSyntheticStoreEngineRequiresExactSQLCipherBaseline(t *testing.T) {
	for _, test := range []struct {
		version string
		want    bool
	}{
		{version: privatepersonal.RequiredSQLCipherVersion, want: true},
		{version: privatepersonal.RequiredSQLCipherVersion + " community", want: true},
		{version: "4.19.0 community", want: false},
		{version: "4.20.01 community", want: false},
		{version: "4.20.0-unverified", want: false},
		{version: "", want: false},
	} {
		t.Run(test.version, func(t *testing.T) {
			if got := pinnedSyntheticStoreEngine(test.version); got != test.want {
				t.Fatalf("pinnedSyntheticStoreEngine(%q) = %t, want %t", test.version, got, test.want)
			}
		})
	}
}

func TestProductServiceStartupKeepsPassportCompositionWhenGoogleSetupIsMissing(t *testing.T) {
	tests := []struct {
		name   string
		source productServiceGoogleOAuthClientIDSource
	}{
		{name: "missing source"},
		{name: "empty client ID", source: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "", nil })},
		{name: "invalid client ID", source: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "synthetic-client-secret", nil })},
		{name: "registry failure", source: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "", errors.New("Google OAuth client ID is not configured") })},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runtime := newProtectedCompositionRuntime(t)
			store := qualifiedCompositionStore()
			openCalls := 0
			service := productService{
				googleClientIDSource: test.source,
				protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
					openCalls++
					return store, nil
				}),
				watchOutboxRepository: compositionWatchOutboxRepository{},
			}
			if err := service.configureProtectedWorkflows(context.Background(), runtime, t.TempDir()); err != nil {
				t.Fatalf("configure service with independent Gmail setup unavailable: %v", err)
			}
			if openCalls != 1 {
				t.Fatalf("protected store opener calls = %d, want one before optional Gmail setup", openCalls)
			}
			if runtime.protectedWorkflows == nil || runtime.protectedWorkflows.store != store || runtime.protectedWorkflows.continuityRepository == nil {
				t.Fatal("missing Google setup prevented protected local workflow composition")
			}
			if runtime.protectedWorkflows.gmailClient != nil {
				t.Fatal("Gmail client was configured without a valid public Google Desktop client ID")
			}
			account := runtimeRequest(runtime.api, http.MethodGet, "/api/v1/gmail/account")
			if account.Code != http.StatusConflict || !strings.Contains(account.Body.String(), "same-user process isolation") {
				t.Fatalf("Gmail account without qualified owner boundary = %d %s, want fail-closed denial", account.Code, account.Body.String())
			}
			boundaryResponse := runtimeRequest(runtime.api, http.MethodGet, "/api/v1/security-boundary")
			var boundary struct {
				SensitiveAuthorizationAvailable bool `json:"sensitive_authorization_available"`
				ProviderWritesEnabled           bool `json:"provider_writes_enabled"`
			}
			if err := json.NewDecoder(boundaryResponse.Body).Decode(&boundary); err != nil {
				t.Fatalf("decode service security boundary: %v", err)
			}
			if boundary.SensitiveAuthorizationAvailable || boundary.ProviderWritesEnabled {
				t.Fatalf("missing Google setup changed the protected authorization boundary: %+v", boundary)
			}
			if store.closeCalls != 0 {
				t.Fatalf("qualified store Close() calls before runtime shutdown = %d, want runtime ownership", store.closeCalls)
			}
			if err := runtime.Close(); err != nil {
				t.Fatalf("close runtime: %v", err)
			}
			if store.closeCalls != 1 {
				t.Fatalf("store Close() calls after runtime shutdown = %d, want one", store.closeCalls)
			}
		})
	}
}

func assertServiceProtectedGatesStayClosed(t *testing.T, handler http.Handler) {
	t.Helper()
	boundaryResponse := runtimeRequest(handler, http.MethodGet, "/api/v1/security-boundary")
	if boundaryResponse.Code != http.StatusOK {
		t.Fatalf("security boundary status = %d %s", boundaryResponse.Code, boundaryResponse.Body.String())
	}
	var boundary struct {
		SensitiveAuthorizationAvailable bool `json:"sensitive_authorization_available"`
		ProviderWritesEnabled           bool `json:"provider_writes_enabled"`
	}
	if err := json.NewDecoder(boundaryResponse.Body).Decode(&boundary); err != nil {
		t.Fatalf("decode security boundary: %v", err)
	}
	if boundary.SensitiveAuthorizationAvailable || boundary.ProviderWritesEnabled {
		t.Fatalf("protected service gates opened during startup composition: %+v", boundary)
	}
	assertProtectedEndpointsUnavailable(t, handler)
}

func TestParseProductServiceGoogleDesktopOAuthClientID(t *testing.T) {
	valid := "synthetic-desktop.apps.googleusercontent.com"
	validData := encodeRegistryString(valid)
	unterminated := append([]byte(nil), validData[:len(validData)-2]...)
	oversized := make([]byte, maxRegistryStringBytes+2)
	tests := []struct {
		name      string
		data      []byte
		valueType uint32
		want      string
		wantError bool
	}{
		{name: "valid public client ID", data: validData, valueType: registry.SZ, want: valid},
		{name: "environment expansion is rejected", data: validData, valueType: registry.EXPAND_SZ, wantError: true},
		{name: "unterminated value is rejected", data: unterminated, valueType: registry.SZ, wantError: true},
		{name: "embedded terminator is rejected", data: encodeRegistryString("synthetic\x00client.apps.googleusercontent.com"), valueType: registry.SZ, wantError: true},
		{name: "non-public client value is rejected", data: encodeRegistryString("synthetic-client-secret"), valueType: registry.SZ, wantError: true},
		{name: "oversized value is rejected", data: oversized, valueType: registry.SZ, wantError: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseProductServiceGoogleDesktopOAuthClientID(test.data, test.valueType)
			if (err != nil) != test.wantError {
				t.Fatalf("parseProductServiceGoogleDesktopOAuthClientID() error = %v, wantError %t", err, test.wantError)
			}
			if err == nil && got != test.want {
				t.Fatalf("parseProductServiceGoogleDesktopOAuthClientID() = %q, want %q", got, test.want)
			}
		})
	}
}

func encodeRegistryString(value string) []byte {
	units := utf16.Encode([]rune(value + "\x00"))
	data := make([]byte, len(units)*2)
	for index, unit := range units {
		binary.LittleEndian.PutUint16(data[index*2:index*2+2], unit)
	}
	return data
}
