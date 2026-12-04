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
				return &paypalClient{clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), allowExternalRequests: true}, "", nil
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
	linker.newClient = func() (*paypalClient, string, error) {
		return &paypalClient{clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), allowExternalRequests: true}, "", nil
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
	assertDraftState(t, ledger, reserved.OperationID, "verified")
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
		httpClient: &http.Client{Transport: server.Client().Transport, Timeout: 750 * time.Millisecond}, allowExternalRequests: true,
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
		httpClient: &http.Client{Transport: server.Client().Transport, Timeout: 750 * time.Millisecond}, allowExternalRequests: true,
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
		return &paypalClient{clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), allowExternalRequests: true}, "", nil
	}
	if _, err := linker.ReconcileUnknownPayPalDraft(context.Background(), reserved.OperationID); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("ReconcileUnknownPayPalDraft(different account) error = %v, want ErrDraftNotReady", err)
	}
	if providerCalls != 0 {
		t.Fatalf("provider calls for different linked account = %d, want 0", providerCalls)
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
