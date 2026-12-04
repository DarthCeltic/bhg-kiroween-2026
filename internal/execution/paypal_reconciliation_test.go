package execution

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestReconcileUnknownPayPalDraftRequiresCurrentIdentityAndInvoiceReadReceipt(t *testing.T) {
	tests := []struct {
		name         string
		seedIdentity bool
		seedScope    bool
		wantErr      error
	}{
		{name: "missing identity", seedScope: true, wantErr: ErrPayPalAccountIdentityNotFound},
		{name: "missing scope receipt", seedIdentity: true, wantErr: ErrPayPalScopeCheckNotFound},
		{name: "scope lacks invoice read", seedIdentity: true, seedScope: true, wantErr: ErrPayPalPermissionMissing},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ledger, reserved, _, _ := prepareUnknownSyntheticDraft(t)
			clientID := "synthetic-client"
			credentialFingerprint := paypalCredentialFingerprint(clientID)
			accountFingerprint := payPalAccountFingerprint("synthetic-account", credentialFingerprint)
			seedPayPalReconciliationReceipts(t, ledger, credentialFingerprint, accountFingerprint, test.seedIdentity, test.seedScope, false)

			providerCalls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				providerCalls++
				http.Error(w, "unexpected request", http.StatusInternalServerError)
			}))
			defer server.Close()
			linker := NewPayPalSandboxIdentityLinker(ledger)
			linker.newClient = func() (*paypalClient, string, error) {
				return &paypalClient{clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true}, "", nil
			}
			_, err := linker.ReconcileUnknownPayPalDraft(context.Background(), reserved.OperationID)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("ReconcileUnknownPayPalDraft() error = %v, want %v", err, test.wantErr)
			}
			if providerCalls != 0 {
				t.Fatalf("provider calls before identity and invoice-read gates qualify = %d, want 0", providerCalls)
			}
		})
	}
}

func TestReconcileUnknownPayPalDraftUsesOnlyReadRoutesForMatchingSandboxIdentity(t *testing.T) {
	clientID := "synthetic-client"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	accountFingerprint := payPalAccountFingerprint("synthetic-account", credentialFingerprint)
	accountIdentity := payPalOperationAccountIdentity(accountFingerprint)
	ledger, reserved, creator, _ := prepareUnknownSyntheticDraftForAccount(t, accountIdentity)
	seedPayPalReconciliationReceipts(t, ledger, credentialFingerprint, accountFingerprint, true, true, true)

	readback, err := (&recordingDraftCreator{}).showInvoice(context.Background(), "INV2-SYNTHETIC-001")
	if err != nil {
		t.Fatalf("prepare synthetic readback: %v", err)
	}
	var routes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes = append(routes, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case paypalTokenPath:
			if r.Method != http.MethodPost {
				t.Errorf("OAuth method = %s, want POST", r.Method)
			}
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{AccessToken: "synthetic-access-token", ExpiresIn: 3600, Scope: paypalInvoiceRead})
		case paypalSearchInvoicesPath:
			if r.Method != http.MethodPost {
				t.Errorf("invoice search method = %s, want POST", r.Method)
			}
			_ = json.NewEncoder(w).Encode(paypalInvoiceSearchResponse{
				TotalItems: 1, TotalPages: 1,
				Items: []paypalInvoiceSearchItem{{ID: "INV2-SYNTHETIC-001", Status: "DRAFT", Detail: struct {
					InvoiceNumber string `json:"invoice_number"`
				}{InvoiceNumber: "BHG-aaaaaaaaaaaaaaaaaaaa"}}},
			})
		case paypalInvoicesPath + "/INV2-SYNTHETIC-001":
			if r.Method != http.MethodGet {
				t.Errorf("invoice readback method = %s, want GET", r.Method)
			}
			_ = json.NewEncoder(w).Encode(readback)
		default:
			t.Errorf("unexpected PayPal route %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected route", http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()

	linker := NewPayPalSandboxIdentityLinker(ledger)
	client := &paypalClient{clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true}
	linker.newClient = func() (*paypalClient, string, error) {
		return client, "", nil
	}
	status, err := linker.ReconcileUnknownPayPalDraft(context.Background(), reserved.OperationID)
	if err != nil {
		t.Fatalf("ReconcileUnknownPayPalDraft() error = %v, want nil", err)
	}
	if status != PayPalDraftReconciliationVerified {
		t.Fatalf("ReconcileUnknownPayPalDraft() status = %q, want verified", status)
	}
	wantRoutes := []string{"POST " + paypalTokenPath, "POST " + paypalSearchInvoicesPath, "GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001"}
	if !reflect.DeepEqual(routes, wantRoutes) {
		t.Fatalf("provider routes = %v, want OAuth plus read-only search and readback %v", routes, wantRoutes)
	}
	if creator.calls != 1 {
		t.Fatalf("initial synthetic create calls = %d, want 1; reconciliation must not repeat create", creator.calls)
	}
	if client.accessToken != "" || client.accessScope != "" || !client.tokenExpiry.IsZero() {
		t.Fatal("read-only reconciliation retained its transient OAuth token, scope, or expiry")
	}
	assertDraftState(t, ledger, reserved.OperationID, "verified")
}

func TestReconcileUnknownPayPalDraftUsesProtectedCredentialFingerprint(t *testing.T) {
	clientID := "synthetic-protected-client"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	accountFingerprint := payPalAccountFingerprint("synthetic-account", credentialFingerprint)
	accountIdentity := payPalOperationAccountIdentity(accountFingerprint)
	ledger, reserved, creator, _ := prepareUnknownSyntheticDraftForAccount(t, accountIdentity)
	seedPayPalReconciliationReceipts(t, ledger, credentialFingerprint, accountFingerprint, true, true, true)
	readback, err := (&recordingDraftCreator{}).showInvoice(context.Background(), "INV2-SYNTHETIC-001")
	if err != nil {
		t.Fatalf("prepare synthetic readback: %v", err)
	}
	var routes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes = append(routes, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST " + paypalSearchInvoicesPath:
			_ = json.NewEncoder(w).Encode(syntheticSearchResponse(reserved, readback.ID))
		case "GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001":
			_ = json.NewEncoder(w).Encode(readback)
		default:
			t.Errorf("unexpected fake PayPal request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	// Protected credential-provider clients retain the fingerprint rather than
	// the raw client ID. A preloaded synthetic token avoids an OAuth request.
	client := &paypalClient{
		credentialFingerprint: credentialFingerprint, accessToken: "synthetic-access-token",
		accessScope: paypalInvoiceRead, tokenExpiry: time.Now().Add(time.Hour),
		baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true,
	}
	linker := NewPayPalSandboxIdentityLinker(ledger)
	linker.newClient = func() (*paypalClient, string, error) { return client, "", nil }
	status, err := linker.ReconcileUnknownPayPalDraft(context.Background(), reserved.OperationID)
	if err != nil || status != PayPalDraftReconciliationVerified {
		t.Fatalf("protected-shape reconciliation = %q, %v; want verified", status, err)
	}
	wantRoutes := []string{"POST " + paypalSearchInvoicesPath, "GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001"}
	if !reflect.DeepEqual(routes, wantRoutes) || creator.calls != 1 {
		t.Fatalf("protected-shape routes/create count = %v/%d, want read-only %v and one prior create", routes, creator.calls, wantRoutes)
	}
	if client.accessToken != "" || client.accessScope != "" || !client.tokenExpiry.IsZero() {
		t.Fatal("protected-shape reconciliation retained its transient OAuth state")
	}
	assertDraftState(t, ledger, reserved.OperationID, "verified")
}

func TestReconcileUnknownPayPalDraftClearsTokenAfterMismatchedReadback(t *testing.T) {
	clientID := "synthetic-client"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	accountFingerprint := payPalAccountFingerprint("synthetic-account", credentialFingerprint)
	accountIdentity := payPalOperationAccountIdentity(accountFingerprint)
	ledger, reserved, creator, _ := prepareUnknownSyntheticDraftForAccount(t, accountIdentity)
	seedPayPalReconciliationReceipts(t, ledger, credentialFingerprint, accountFingerprint, true, true, true)
	readback, err := (&recordingDraftCreator{}).showInvoice(context.Background(), "INV2-SYNTHETIC-001")
	if err != nil {
		t.Fatalf("prepare synthetic readback: %v", err)
	}
	readback.Status = "SENT"
	var routes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes = append(routes, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST " + paypalTokenPath:
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{AccessToken: "synthetic-access-token", ExpiresIn: 3600, Scope: paypalInvoiceRead})
		case "POST " + paypalSearchInvoicesPath:
			_ = json.NewEncoder(w).Encode(syntheticSearchResponse(reserved, readback.ID))
		case "GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001":
			_ = json.NewEncoder(w).Encode(readback)
		default:
			t.Errorf("unexpected fake PayPal request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := &paypalClient{
		clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL,
		httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true,
	}
	linker := NewPayPalSandboxIdentityLinker(ledger)
	linker.newClient = func() (*paypalClient, string, error) { return client, "", nil }
	status, err := linker.ReconcileUnknownPayPalDraft(context.Background(), reserved.OperationID)
	if err != nil || status != PayPalDraftReconciliationReviewNeeded {
		t.Fatalf("mismatched DRAFT readback = %q, %v; want review needed", status, err)
	}
	wantRoutes := []string{"POST " + paypalTokenPath, "POST " + paypalSearchInvoicesPath, "GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001"}
	if !reflect.DeepEqual(routes, wantRoutes) || creator.calls != 1 {
		t.Fatalf("mismatch routes/create count = %v/%d, want read-only %v and one prior create", routes, creator.calls, wantRoutes)
	}
	if client.accessToken != "" || client.accessScope != "" || !client.tokenExpiry.IsZero() {
		t.Fatal("mismatched readback retained its transient OAuth token, scope, or expiry")
	}
	assertDraftState(t, ledger, reserved.OperationID, "mismatch")
}

type reconciliationContextKey struct{}

type reconciliationContextCredentialProvider struct {
	calls int
	value any
}

func (provider *reconciliationContextCredentialProvider) LoadPayPalSandboxCredentials(ctx context.Context, _ string) (PayPalSandboxCredentialMaterial, error) {
	provider.calls++
	provider.value = ctx.Value(reconciliationContextKey{})
	return NewPayPalSandboxCredentialMaterial(
		syntheticPayPalOwnerID, []byte(syntheticPayPalClientID),
		[]byte(syntheticPayPalClientSecret), syntheticPayPalRedirect,
	), nil
}

func TestReconcileUnknownPayPalDraftPassesCallerContextToCredentialStore(t *testing.T) {
	ledger, reserved, _, _ := prepareUnknownSyntheticDraft(t)
	provider := &reconciliationContextCredentialProvider{}
	linker := &PayPalSandboxIdentityLinker{
		Ledger: ledger, ownerID: syntheticPayPalOwnerID,
		credentialProvider: provider, redirectURI: syntheticPayPalRedirect,
	}
	ctx := context.WithValue(context.Background(), reconciliationContextKey{}, "synthetic-owner-request")
	if _, err := linker.ReconcileUnknownPayPalDraft(ctx, reserved.OperationID); !errors.Is(err, ErrPayPalAccountIdentityNotFound) {
		t.Fatalf("reconciliation without linked identity error = %v, want no-provider-read identity denial", err)
	}
	if provider.calls != 1 || provider.value != "synthetic-owner-request" {
		t.Fatalf("credential provider calls/request context = %d/%v, want one call with the owner request context", provider.calls, provider.value)
	}
}

func TestReconcileObservedSearchAfterReopenUsesOnlyReadRoutes(t *testing.T) {
	clientID := "synthetic-client"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	accountFingerprint := payPalAccountFingerprint("synthetic-account", credentialFingerprint)
	accountIdentity := payPalOperationAccountIdentity(accountFingerprint)
	ledger, reserved, approval := prepareApprovedSyntheticDraftForAccount(t, accountIdentity)
	ledgerPath := ledger.path
	seedPayPalReconciliationReceipts(t, ledger, credentialFingerprint, accountFingerprint, true, true, true)

	creator := &recordingDraftCreator{
		ledger: ledger, expectedPayload: reserved.Payload,
		createError: &paypalRequestError{operation: "draft creation", outcomeUnknown: true},
	}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, accountIdentity); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("dispatchDraft(ambiguous create) error = %v, want ErrPayPalOutcomeUnknown", err)
	}
	if creator.calls != 1 {
		t.Fatalf("initial synthetic create calls = %d, want one", creator.calls)
	}
	var attemptID string
	if err := ledger.db.QueryRow(`SELECT attempt_id FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attemptID); err != nil {
		t.Fatalf("load ambiguous attempt ID: %v", err)
	}
	// Model interruption after the unique read-only search observation commits,
	// before the provider GET and its terminal receipt can be recorded.
	response := syntheticSearchResponse(reserved, "INV2-SYNTHETIC-001")
	if err := ledger.recordSearchObservation(context.Background(), frozenDraftDispatch{
		OperationID: reserved.OperationID, AttemptID: attemptID,
	}, response, "single_match", "INV2-SYNTHETIC-001", "DRAFT"); err != nil {
		t.Fatalf("record unique search observation: %v", err)
	}
	assertDraftState(t, ledger, reserved.OperationID, "observed")
	if err := ledger.Close(); err != nil {
		t.Fatalf("close ledger after interrupted search: %v", err)
	}
	reopened, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("reopen ledger after interrupted search: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	assertDraftState(t, reopened, reserved.OperationID, "unknown")
	var recoveredEvents, searchObservations int
	if err := reopened.db.QueryRow(`SELECT count(*) FROM history_events WHERE event_kind='attempt.recovered_observed_unknown' AND entity_id=?`, attemptID).Scan(&recoveredEvents); err != nil {
		t.Fatalf("count observed recovery events: %v", err)
	}
	if err := reopened.db.QueryRow(`SELECT count(*) FROM provider_observations WHERE attempt_id=? AND observation_kind='search_result'`, attemptID).Scan(&searchObservations); err != nil {
		t.Fatalf("count preserved search observations: %v", err)
	}
	if recoveredEvents != 1 || searchObservations != 1 {
		t.Fatalf("recovered events/search observations = %d/%d, want 1/1", recoveredEvents, searchObservations)
	}
	verifyHistoryChain(t, reopened.db)
	creator.ledger = reopened
	if _, err := reopened.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, accountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatchDraft(replay while unknown) error = %v, want ErrApprovalRejected", err)
	}
	if creator.calls != 1 {
		t.Fatalf("create calls after unknown replay = %d, want only the original create", creator.calls)
	}

	readback, err := (&recordingDraftCreator{}).showInvoice(context.Background(), "INV2-SYNTHETIC-001")
	if err != nil {
		t.Fatalf("prepare synthetic exact readback: %v", err)
	}
	var routes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes = append(routes, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST " + paypalTokenPath:
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{AccessToken: "synthetic-access-token", ExpiresIn: 3600, Scope: paypalInvoiceRead})
		case "POST " + paypalSearchInvoicesPath:
			_ = json.NewEncoder(w).Encode(response)
		case "GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001":
			_ = json.NewEncoder(w).Encode(readback)
		default:
			t.Errorf("unexpected fake PayPal request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected route", http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	linker := NewPayPalSandboxIdentityLinker(reopened)
	linker.newClient = func() (*paypalClient, string, error) {
		return &paypalClient{clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true}, "", nil
	}
	status, err := linker.ReconcileUnknownPayPalDraft(context.Background(), reserved.OperationID)
	if err != nil || status != PayPalDraftReconciliationVerified {
		t.Fatalf("ReconcileUnknownPayPalDraft(observed recovery) = %q, %v; want verified, nil", status, err)
	}
	wantRoutes := []string{"POST " + paypalTokenPath, "POST " + paypalSearchInvoicesPath, "GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001"}
	if !reflect.DeepEqual(routes, wantRoutes) {
		t.Fatalf("provider routes after reopen = %v, want only OAuth and read routes %v", routes, wantRoutes)
	}
	assertDraftState(t, reopened, reserved.OperationID, "verified")
	if creator.calls != 1 {
		t.Fatalf("create calls after read-only reconciliation = %d, want only the original create", creator.calls)
	}
	verification, err := reopened.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified {
		t.Fatalf("VerifyExecutionReceiptChain(observed recovery) = %#v, %v; want verified", verification, err)
	}
}

func TestPayPalCreateTimeoutBecomesUnknownAndReconcilesWithoutAnotherCreate(t *testing.T) {
	clientID := "sandbox-client"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	accountFingerprint := payPalAccountFingerprint("synthetic-account", credentialFingerprint)
	accountIdentity := payPalOperationAccountIdentity(accountFingerprint)
	ledger, reserved, approval := prepareApprovedSyntheticDraftForAccount(t, accountIdentity)
	ledgerPath := ledger.path
	seedPayPalReconciliationReceipts(t, ledger, credentialFingerprint, accountFingerprint, true, true, true)
	readback, err := (&recordingDraftCreator{}).showInvoice(context.Background(), "INV2-SYNTHETIC-001")
	if err != nil {
		t.Fatalf("prepare synthetic exact readback: %v", err)
	}

	var mu sync.Mutex
	var routes []string
	createCalls := 0
	providerInvoiceExists := false
	createObserved := make(chan struct{}, 1)
	createFinished := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		routes = append(routes, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case paypalTokenPath:
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{
				AccessToken: "synthetic-access-token", ExpiresIn: 3600,
				Scope: paypalInvoiceRead + " " + paypalInvoiceReadWrite,
			})
		case paypalInvoicesPath:
			if r.Method != http.MethodPost {
				t.Errorf("invoice create method = %s, want one POST", r.Method)
			}
			if got := r.Header.Get("PayPal-Request-Id"); got != reserved.OperationID {
				t.Errorf("PayPal-Request-Id = %q, want frozen operation ID %q", got, reserved.OperationID)
			}
			body, readErr := io.ReadAll(r.Body)
			if readErr != nil || !bytes.Equal(body, reserved.Payload) {
				t.Errorf("create request payload = %q, read error %v; want exact frozen payload %q", body, readErr, reserved.Payload)
			}
			mu.Lock()
			createCalls++
			providerInvoiceExists = true
			mu.Unlock()
			select {
			case createObserved <- struct{}{}:
			default:
			}
			// Simulate PayPal accepting the exact draft while its response is lost.
			<-r.Context().Done()
			select {
			case createFinished <- struct{}{}:
			default:
			}
		case paypalSearchInvoicesPath:
			if r.Method != http.MethodPost {
				t.Errorf("invoice search method = %s, want read-only search POST", r.Method)
			}
			mu.Lock()
			exists := providerInvoiceExists
			mu.Unlock()
			if exists {
				_ = json.NewEncoder(w).Encode(paypalInvoiceSearchResponse{
					TotalItems: 1, TotalPages: 1,
					Items: []paypalInvoiceSearchItem{{ID: readback.ID, Status: "DRAFT", Detail: struct {
						InvoiceNumber string `json:"invoice_number"`
					}{InvoiceNumber: reserved.InvoiceNumber}}},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(paypalInvoiceSearchResponse{})
		case paypalInvoicesPath + "/INV2-SYNTHETIC-001":
			if r.Method != http.MethodGet {
				t.Errorf("readback method = %s, want GET", r.Method)
			}
			_ = json.NewEncoder(w).Encode(readback)
		default:
			t.Errorf("unexpected fake PayPal request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := &paypalClient{
		clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL,
		httpClient: &http.Client{Transport: server.Client().Transport, Timeout: 750 * time.Millisecond}, testOnlyProviderTransport: true, allowExternalRequests: true,
	}
	linker := NewPayPalSandboxIdentityLinker(ledger)
	linker.newClient = func() (*paypalClient, string, error) { return client, "", nil }

	_, createErr := ledger.dispatchDraft(context.Background(), client, approval.ApprovalID, approval.Nonce, accountIdentity)
	if !errors.Is(createErr, ErrPayPalOutcomeUnknown) {
		t.Fatalf("Ledger.dispatchDraft(create response lost after acceptance) error = %v, want ErrPayPalOutcomeUnknown", createErr)
	}
	select {
	case <-createObserved:
	default:
		t.Fatal("fake PayPal did not observe the single create before timeout")
	}
	select {
	case <-createFinished:
	case <-time.After(2 * time.Second):
		t.Fatal("fake PayPal create handler did not observe client cancellation after response loss")
	}
	assertDraftState(t, ledger, reserved.OperationID, "unknown")

	if err := ledger.Close(); err != nil {
		t.Fatalf("close ledger after ambiguous create: %v", err)
	}
	restartedLedger, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("reopen ledger after ambiguous create: %v", err)
	}
	t.Cleanup(func() {
		if err := restartedLedger.Close(); err != nil {
			t.Errorf("close reopened synthetic execution ledger: %v", err)
		}
	})
	ledger = restartedLedger
	assertDraftState(t, ledger, reserved.OperationID, "unknown")
	mu.Lock()
	routesAfterRestart := append([]string(nil), routes...)
	mu.Unlock()
	if want := []string{"POST " + paypalTokenPath, "POST " + paypalInvoicesPath}; !reflect.DeepEqual(routesAfterRestart, want) {
		t.Fatalf("provider routes during uncertain-draft restart = %v, want only original token + single create routes %v", routesAfterRestart, want)
	}

	// A new runtime client models a cold application restart. Recovery must use
	// only user-confirmed read routes and must not repeat the draft-create POST.
	client = &paypalClient{
		clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL,
		httpClient: &http.Client{Transport: server.Client().Transport, Timeout: 750 * time.Millisecond}, testOnlyProviderTransport: true, allowExternalRequests: true,
	}
	linker = NewPayPalSandboxIdentityLinker(ledger)
	linker.newClient = func() (*paypalClient, string, error) { return client, "", nil }

	status, reconcileErr := linker.ReconcileUnknownPayPalDraft(context.Background(), reserved.OperationID)
	if reconcileErr != nil || status != PayPalDraftReconciliationVerified {
		t.Fatalf("ReconcileUnknownPayPalDraft(lost create response) = %q, %v; want verified, nil", status, reconcileErr)
	}
	mu.Lock()
	gotRoutes := append([]string(nil), routes...)
	gotCreateCalls := createCalls
	mu.Unlock()
	wantRoutes := []string{
		"POST " + paypalTokenPath,
		"POST " + paypalInvoicesPath,
		"POST " + paypalTokenPath,
		"POST " + paypalSearchInvoicesPath,
		"GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001",
	}
	if !reflect.DeepEqual(gotRoutes, wantRoutes) || gotCreateCalls != 1 {
		t.Fatalf("provider routes/create count after timeout recovery = %v/%d, want one create followed by read-only search and GET: %v", gotRoutes, gotCreateCalls, wantRoutes)
	}
	assertDraftState(t, ledger, reserved.OperationID, "verified")
	var receipts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM receipts WHERE attempt_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?)`, reserved.OperationID).Scan(&receipts); err != nil {
		t.Fatalf("count verified timeout-recovery receipts: %v", err)
	}
	if receipts != 1 {
		t.Fatalf("verified timeout-recovery receipts = %d, want one durable receipt", receipts)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified {
		t.Fatalf("VerifyExecutionReceiptChain(timeout recovery) = %#v, %v; want verified chain", verification, err)
	}
}

func TestReconcileUnknownPayPalDraftRejectsDifferentLinkedAccountBeforeProviderRead(t *testing.T) {
	clientID := "synthetic-client"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	currentAccountFingerprint := payPalAccountFingerprint("current-synthetic-account", credentialFingerprint)
	ledger, reserved, _, _ := prepareUnknownSyntheticDraft(t)
	seedPayPalReconciliationReceipts(t, ledger, credentialFingerprint, currentAccountFingerprint, true, true, true)
	providerCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		providerCalls++
		http.Error(w, "unexpected request", http.StatusInternalServerError)
	}))
	defer server.Close()
	linker := NewPayPalSandboxIdentityLinker(ledger)
	linker.newClient = func() (*paypalClient, string, error) {
		return &paypalClient{clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true}, "", nil
	}
	if _, err := linker.ReconcileUnknownPayPalDraft(context.Background(), reserved.OperationID); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("ReconcileUnknownPayPalDraft(different account) error = %v, want ErrDraftNotReady", err)
	}
	if providerCalls != 0 {
		t.Fatalf("provider calls for different linked account = %d, want 0", providerCalls)
	}
}

func TestReconcileUnknownPayPalDraftRejectsCorruptHistoryBeforeProviderRead(t *testing.T) {
	clientID := "synthetic-client"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	accountFingerprint := payPalAccountFingerprint("synthetic-account", credentialFingerprint)
	accountIdentity := payPalOperationAccountIdentity(accountFingerprint)
	ledger, reserved, creator, attemptID := prepareUnknownSyntheticDraftForAccount(t, accountIdentity)
	seedPayPalReconciliationReceipts(t, ledger, credentialFingerprint, accountFingerprint, true, true, true)
	if _, err := ledger.db.Exec(`DROP TRIGGER history_events_no_update`); err != nil {
		t.Fatalf("disable append-only guard for isolated corruption fixture: %v", err)
	}
	if _, err := ledger.db.Exec(`UPDATE history_events SET hash=lower(hex(randomblob(32))) WHERE sequence=1`); err != nil {
		t.Fatalf("corrupt isolated execution history: %v", err)
	}

	var mu sync.Mutex
	var routes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		routes = append(routes, r.Method+" "+r.URL.Path)
		mu.Unlock()
		http.Error(w, "unexpected provider request", http.StatusInternalServerError)
	}))
	defer server.Close()
	linker := NewPayPalSandboxIdentityLinker(ledger)
	linker.newClient = func() (*paypalClient, string, error) {
		return &paypalClient{clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true}, "", nil
	}
	if _, err := linker.ReconcileUnknownPayPalDraft(context.Background(), reserved.OperationID); !errors.Is(err, ErrExecutionReceiptIntegrity) {
		t.Fatalf("ReconcileUnknownPayPalDraft(corrupt history) error = %v, want ErrExecutionReceiptIntegrity", err)
	}
	mu.Lock()
	gotRoutes := append([]string(nil), routes...)
	mu.Unlock()
	if len(gotRoutes) != 0 {
		t.Fatalf("provider routes after corrupt history = %v, want zero OAuth, search, and GET requests", gotRoutes)
	}
	if creator.calls != 1 {
		t.Fatalf("synthetic create count after denied reconciliation = %d, want only original create", creator.calls)
	}
	assertDraftState(t, ledger, reserved.OperationID, "unknown")
	var observations, receipts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM provider_observations WHERE attempt_id=?`, attemptID).Scan(&observations); err != nil {
		t.Fatalf("count observations after denied reconciliation: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM receipts WHERE attempt_id=?`, attemptID).Scan(&receipts); err != nil {
		t.Fatalf("count receipts after denied reconciliation: %v", err)
	}
	if observations != 0 || receipts != 0 {
		t.Fatalf("observations/receipts after corrupt-history denial = %d/%d, want 0/0", observations, receipts)
	}
}

func seedPayPalReconciliationReceipts(t *testing.T, ledger *Ledger, credentialFingerprint, accountFingerprint string, seedIdentity, seedScope, invoiceRead bool) {
	t.Helper()
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	if seedIdentity {
		identity := PayPalSandboxAccountIdentityStatus{
			CheckID: "pai_00000000000000000000000000000000", CheckedAt: now,
			AccountReference: payPalAccountReference(accountFingerprint), AccountType: "BUSINESS", VerifiedAccount: true,
			accountFingerprintSHA256: accountFingerprint,
		}
		identity.EvidenceSHA256 = payPalIdentityEvidenceDigest(identity, credentialFingerprint)
		if err := ledger.recordPayPalSandboxAccountIdentity(context.Background(), identity, credentialFingerprint); err != nil {
			t.Fatalf("record synthetic Sandbox identity receipt: %v", err)
		}
	}
	if seedScope {
		scope := PayPalSandboxScopeStatus{
			CheckID: "psc_00000000000000000000000000000000", CheckedAt: now,
			InvoiceRead: invoiceRead, InvoiceManage: false, credentialFingerprintSHA256: credentialFingerprint,
		}
		scope.EvidenceSHA256 = payPalScopeEvidenceDigest(scope, credentialFingerprint)
		if err := ledger.recordPayPalSandboxScopeCheck(context.Background(), scope); err != nil {
			t.Fatalf("record synthetic Sandbox scope receipt: %v", err)
		}
	}
}
