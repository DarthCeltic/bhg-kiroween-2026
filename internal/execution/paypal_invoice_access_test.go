package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCheckAndRecordInvoiceReadEndpointUsesOnlySyntheticSearchAndStoresRedactedReceipt(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger(synthetic invoice-read check) error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	var routes []string
	var invoiceNumber string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes = append(routes, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case paypalTokenPath:
			if r.Method != http.MethodPost {
				t.Errorf("PayPal OAuth method = %s, want POST", r.Method)
			}
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{AccessToken: "synthetic-access-token", ExpiresIn: 3600, Scope: paypalInvoiceRead})
		case paypalSearchInvoicesPath:
			if r.Method != http.MethodPost {
				t.Errorf("PayPal synthetic search method = %s, want POST", r.Method)
			}
			if got := r.URL.Query(); got.Get("page") != "1" || got.Get("page_size") != "1" || got.Get("total_required") != "true" || len(got) != 3 {
				t.Errorf("PayPal synthetic search query = %v, want page=1&page_size=1&total_required=true", got)
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read PayPal search body: %v", err)
			}
			var search struct {
				InvoiceNumber string `json:"invoice_number"`
			}
			if err := json.Unmarshal(body, &search); err != nil {
				t.Errorf("decode PayPal synthetic search body: %v", err)
			}
			invoiceNumber = search.InvoiceNumber
			if !paypalInvoiceReadProbePattern.MatchString(invoiceNumber) {
				t.Errorf("PayPal search invoice number = %q, want a generated BHGQ synthetic number", invoiceNumber)
			}
			if strings.Contains(string(body), "recipient") || strings.Contains(string(body), "customer") || strings.Contains(string(body), "@") {
				t.Errorf("PayPal synthetic search body = %s, want no customer criteria", body)
			}
			_, _ = io.WriteString(w, `{"total_items":1,"total_pages":1,"items":[{"id":"private-provider-id","primary_recipients":[{"billing_info":{"email_address":"private@example.test"}}]}]}`)
		default:
			t.Errorf("unexpected PayPal route %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected route", http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()

	client := &paypalClient{clientID: "synthetic-client", clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true}
	checker := PayPalSandboxScopeChecker{Ledger: ledger}
	status, err := checker.checkAndRecordInvoiceReadEndpoint(context.Background(), client)
	if err != nil {
		t.Fatalf("checkAndRecordInvoiceReadEndpoint(synthetic search) error = %v, want nil", err)
	}
	if !status.EndpointAccessible || !status.ProbeMatchedExistingInvoice || status.CheckID == "" || status.EvidenceSHA256 == "" {
		t.Errorf("checkAndRecordInvoiceReadEndpoint(synthetic search) = %#v, want read access, collision flag, and immutable receipt", status)
	}
	if !reflect.DeepEqual(routes, []string{"POST " + paypalTokenPath, "POST " + paypalSearchInvoicesPath}) {
		t.Errorf("PayPal routes = %v, want OAuth plus exactly one read-only search", routes)
	}
	encoded, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("json.Marshal(redacted invoice-read status) error = %v, want nil", err)
	}
	for _, privateValue := range []string{"synthetic-access-token", "synthetic-client", "private-provider-id", "private@example.test", invoiceNumber, paypalInvoiceRead} {
		if strings.Contains(string(encoded), privateValue) {
			t.Errorf("json.Marshal(redacted invoice-read status) = %s, exposed %q", encoded, privateValue)
		}
	}

	var probeDigest string
	var accessible, matched int
	if err := ledger.db.QueryRow(`SELECT probe_number_sha256, endpoint_accessible, probe_matched_existing_invoice FROM paypal_invoice_read_checks WHERE check_id=?`, status.CheckID).
		Scan(&probeDigest, &accessible, &matched); err != nil {
		t.Fatalf("read retained synthetic invoice-read receipt: %v", err)
	}
	digest := sha256.Sum256([]byte(invoiceNumber))
	if probeDigest != hex.EncodeToString(digest[:]) || accessible != 1 || matched != 1 {
		t.Errorf("retained invoice-read metadata = %s/%d/%d, want only probe digest and true/true", probeDigest, accessible, matched)
	}
	if probeDigest == invoiceNumber {
		t.Errorf("retained invoice-read probe digest = %q, want no raw probe number", probeDigest)
	}
	if _, err := ledger.db.Exec(`INSERT INTO paypal_invoice_read_checks(
		check_id, environment, credential_fingerprint_sha256, probe_number_sha256,
		endpoint_accessible, probe_matched_existing_invoice, evidence_sha256, checked_at
	) VALUES (?, 'sandbox', ?, ?, 0, 1, ?, ?)`, "pir_00000000000000000000000000000002", strings.Repeat("b", 64),
		strings.Repeat("c", 64), strings.Repeat("d", 64), time.Now().UTC().Format(time.RFC3339Nano)); err == nil {
		t.Error("SQLite accepted a collision result for an inaccessible invoice-read endpoint")
	}
	if _, err := ledger.db.Exec(`UPDATE paypal_invoice_read_checks SET endpoint_accessible=0 WHERE check_id=?`, status.CheckID); err == nil {
		t.Error("UPDATE paypal_invoice_read_checks unexpectedly changed the immutable receipt")
	}
	if _, err := ledger.db.Exec(`DELETE FROM paypal_invoice_read_checks WHERE check_id=?`, status.CheckID); err == nil {
		t.Error("DELETE paypal_invoice_read_checks unexpectedly removed the immutable receipt")
	}

	latest, err := ledger.latestPayPalSandboxInvoiceReadCheck(context.Background(), paypalCredentialFingerprint(client.clientID))
	if err != nil {
		t.Fatalf("latestPayPalSandboxInvoiceReadCheck(after explicit probe) error = %v, want nil", err)
	}
	if latest.CheckID != status.CheckID || latest.EvidenceSHA256 != status.EvidenceSHA256 || !latest.CheckedAt.Equal(status.CheckedAt) || !latest.EndpointAccessible || !latest.ProbeMatchedExistingInvoice {
		t.Errorf("latestPayPalSandboxInvoiceReadCheck() = %#v, want the recorded redacted receipt", latest)
	}
	verifyHistoryChain(t, ledger.db)
}

func TestCheckAndRecordInvoiceReadEndpointRecordsProviderForbiddenWithoutReturningProviderDetails(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger(synthetic denied invoice-read check) error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == paypalTokenPath {
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{AccessToken: "synthetic-access-token", ExpiresIn: 3600, Scope: paypalInvoiceRead})
			return
		}
		http.Error(w, `{"debug_id":"private-debug-id","message":"private provider detail"}`, http.StatusForbidden)
	}))
	defer server.Close()

	client := &paypalClient{clientID: "synthetic-client", clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true}
	status, err := (PayPalSandboxScopeChecker{Ledger: ledger}).checkAndRecordInvoiceReadEndpoint(context.Background(), client)
	if err != nil {
		t.Fatalf("checkAndRecordInvoiceReadEndpoint(HTTP 403) error = %v, want a retained denied result", err)
	}
	if status.EndpointAccessible || status.ProbeMatchedExistingInvoice {
		t.Errorf("checkAndRecordInvoiceReadEndpoint(HTTP 403) = %#v, want false/false and no provider details", status)
	}
	encoded, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("json.Marshal(denied invoice-read status) error = %v, want nil", err)
	}
	for _, privateValue := range []string{"private-debug-id", "private provider detail", "synthetic-access-token"} {
		if strings.Contains(string(encoded), privateValue) {
			t.Errorf("json.Marshal(denied invoice-read status) = %s, exposed %q", encoded, privateValue)
		}
	}
	if _, err := ledger.latestPayPalSandboxInvoiceReadCheck(context.Background(), status.credentialFingerprintSHA256); err != nil {
		t.Errorf("latestPayPalSandboxInvoiceReadCheck(denied receipt) error = %v, want nil", err)
	}
}

func TestCheckAndRecordInvoiceReadEndpointAcceptsNoMatchesWithoutItemsField(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger(synthetic empty invoice-read search) error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == paypalTokenPath {
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{AccessToken: "synthetic-access-token", ExpiresIn: 3600, Scope: paypalInvoiceRead})
			return
		}
		if r.URL.Path != paypalSearchInvoicesPath {
			t.Errorf("unexpected PayPal route %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected route", http.StatusMethodNotAllowed)
			return
		}
		_, _ = io.WriteString(w, `{"total_items":0}`)
	}))
	defer server.Close()

	client := &paypalClient{clientID: "synthetic-client", clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true}
	status, err := (PayPalSandboxScopeChecker{Ledger: ledger}).checkAndRecordInvoiceReadEndpoint(context.Background(), client)
	if err != nil {
		t.Fatalf("checkAndRecordInvoiceReadEndpoint(empty results without items) error = %v, want nil", err)
	}
	if !status.EndpointAccessible || status.ProbeMatchedExistingInvoice {
		t.Errorf("checkAndRecordInvoiceReadEndpoint(empty results without items) = %#v, want accessible with no collision", status)
	}
}

func TestCheckInvoiceReadEndpointRequiresQualifiedIsolationBeforeReadingCredentials(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger(synthetic preflight) error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	envPath := filepath.Join(t.TempDir(), ".env.synthetic")
	if err := os.WriteFile(envPath, []byte("BHG_PAYPAL_ENV=sandbox\nBHG_PAYPAL_CLIENT_ID=synthetic-client\nBHG_PAYPAL_CLIENT_SECRET=synthetic-secret\n"), 0o600); err != nil {
		t.Fatalf("write synthetic PayPal config: %v", err)
	}
	t.Setenv("BHG_PAYPAL_ENV_FILE", envPath)

	_, err = (PayPalSandboxScopeChecker{Ledger: ledger}).CheckInvoiceReadEndpoint(context.Background())
	if !errors.Is(err, ErrPayPalLocalIsolationNotQualified) {
		t.Fatalf("CheckInvoiceReadEndpoint(unpackaged process) error = %v, want ErrPayPalLocalIsolationNotQualified before config or provider access", err)
	}
	var receiptCount int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM paypal_invoice_read_checks`).Scan(&receiptCount); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("count invoice-read receipts after blocked preflight: %v", err)
	}
	if receiptCount != 0 {
		t.Errorf("invoice-read receipts after scope preflight failure = %d, want 0", receiptCount)
	}
}

func TestCheckInvoiceReadEndpointRejectsMissingFirstPartyBindingBeforeTransport(t *testing.T) {
	for _, tc := range []struct {
		name         string
		seedIdentity bool
	}{
		{name: "binding absent"},
		{name: "identity and scopes present but dashboard and exact GET are absent", seedIdentity: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			ledger, _, _, target := newPayPalPermissionAssessmentServiceFixture(t)
			now := time.Now().UTC().Add(-time.Minute)
			if tc.seedIdentity {
				if _, err := persistSyntheticPermissionIdentity(ctx, ledger, target, now); err != nil {
					t.Fatalf("persist synthetic identity receipt: %v", err)
				}
			}
			if _, err := persistSyntheticPermissionScopes(ctx, ledger, target, now.Add(time.Second)); err != nil {
				t.Fatalf("persist synthetic scope receipt: %v", err)
			}

			var transportRequests int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				transportRequests++
				http.Error(w, "unexpected local fake transport request", http.StatusInternalServerError)
			}))
			defer server.Close()

			checker := PayPalSandboxScopeChecker{
				Ledger: ledger,
				testClientFactory: func(context.Context) (*paypalClient, error) {
					return &paypalClient{
						clientID: syntheticPayPalClientID, clientSecret: syntheticPayPalClientSecret,
						baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true,
					}, nil
				},
			}
			_, err := checker.CheckInvoiceReadEndpoint(ctx)
			if !errors.Is(err, ErrPayPalFirstPartyReadBindingIncomplete) {
				t.Fatalf("CheckInvoiceReadEndpoint(incomplete composite) error = %v, want ErrPayPalFirstPartyReadBindingIncomplete", err)
			}
			if transportRequests != 0 {
				t.Errorf("local fake provider transport requests = %d, want zero before first-party binding is complete", transportRequests)
			}
			var receipts int
			if err := ledger.db.QueryRowContext(ctx, `SELECT count(*) FROM paypal_invoice_read_checks`).Scan(&receipts); err != nil {
				t.Fatalf("count invoice-read receipts after blocked preflight: %v", err)
			}
			if receipts != 0 {
				t.Errorf("invoice-read receipts after blocked preflight = %d, want zero", receipts)
			}
		})
	}
}

func TestProtectedInvoiceReadReceiptUsesConfiguredCredentialProviderWithoutOpeningNetwork(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger(synthetic protected invoice-read receipt) error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	// A conflicting environment credential proves this protected checker uses
	// the injected service-owned provider, not a process environment fallback.
	envPath := filepath.Join(t.TempDir(), ".env.conflicting")
	if err := os.WriteFile(envPath, []byte("BHG_PAYPAL_ENV=sandbox\nBHG_PAYPAL_CLIENT_ID=environment-only-client\nBHG_PAYPAL_CLIENT_SECRET=environment-only-secret\n"), 0o600); err != nil {
		t.Fatalf("write conflicting synthetic environment config: %v", err)
	}
	t.Setenv("BHG_PAYPAL_ENV_FILE", envPath)
	provider := newSyntheticPayPalCredentialProvider()
	checker := PayPalSandboxScopeChecker{
		Ledger: ledger, OwnerID: syntheticPayPalOwnerID, CredentialProvider: provider, RedirectURI: syntheticPayPalRedirect,
	}
	ctx := context.Background()
	client, err := checker.client(ctx)
	if err != nil {
		t.Fatalf("load protected synthetic credential: %v", err)
	}
	credentialFingerprint := client.credentialFingerprintValue()
	client.clearTransientState()
	now := time.Now().UTC().Add(-time.Minute)
	scope := PayPalSandboxScopeStatus{
		CheckID: "psc_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", CheckedAt: now, InvoiceRead: true,
		credentialFingerprintSHA256: credentialFingerprint,
	}
	scope.EvidenceSHA256 = payPalScopeEvidenceDigest(scope, credentialFingerprint)
	if err := ledger.recordPayPalSandboxScopeCheck(ctx, scope); err != nil {
		t.Fatalf("record protected synthetic scope receipt: %v", err)
	}
	invoiceRead := PayPalSandboxInvoiceReadCheckStatus{
		CheckID: "pir_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", CheckedAt: now, EndpointAccessible: true,
		credentialFingerprintSHA256: credentialFingerprint, probeNumberSHA256: strings.Repeat("c", 64),
	}
	invoiceRead.EvidenceSHA256 = payPalInvoiceReadCheckEvidenceDigest(invoiceRead)
	if err := ledger.recordPayPalSandboxInvoiceReadCheck(ctx, invoiceRead); err != nil {
		t.Fatalf("record protected synthetic invoice-read receipt: %v", err)
	}

	latest, err := checker.LatestInvoiceReadEndpoint(ctx)
	if err != nil || latest.CheckID != invoiceRead.CheckID {
		t.Fatalf("latest protected invoice-read receipt = %#v, %v; want exact service-provider receipt %q", latest, err, invoiceRead.CheckID)
	}
	if _, err := checker.CheckInvoiceReadEndpoint(ctx); !errors.Is(err, ErrPayPalFirstPartyReadBindingIncomplete) {
		t.Fatalf("protected owner-triggered invoice read error = %v, want closed seller/app evidence binding before network access", err)
	}
	if provider.calls != 3 {
		t.Fatalf("service-owned protected credential reads = %d, want seed/latest/check reads only", provider.calls)
	}
	if _, err := ledger.latestPayPalSandboxInvoiceReadCheck(ctx, paypalCredentialFingerprint("environment-only-client")); !errors.Is(err, ErrPayPalInvoiceReadCheckNotFound) {
		t.Fatal("environment-only client unexpectedly acquired the protected invoice-read receipt")
	}
}

func TestLatestInvoiceReadCheckRejectsInvalidReceiptDigestAndQuarantinedLedger(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger(synthetic invoice-read receipt) error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	fingerprint := paypalCredentialFingerprint("synthetic-client")
	status := PayPalSandboxInvoiceReadCheckStatus{
		CheckID:                     "pir_00000000000000000000000000000001",
		CheckedAt:                   time.Date(2026, time.November, 1, 14, 0, 0, 0, time.UTC),
		EndpointAccessible:          true,
		credentialFingerprintSHA256: fingerprint,
		probeNumberSHA256:           strings.Repeat("a", 64),
	}
	status.EvidenceSHA256 = payPalInvoiceReadCheckEvidenceDigest(status)
	if err := ledger.recordPayPalSandboxInvoiceReadCheck(context.Background(), status); err != nil {
		t.Fatalf("recordPayPalSandboxInvoiceReadCheck(synthetic receipt) error = %v, want nil", err)
	}
	if _, err := ledger.latestPayPalSandboxInvoiceReadCheck(context.Background(), fingerprint); err != nil {
		t.Fatalf("latestPayPalSandboxInvoiceReadCheck(valid receipt) error = %v, want nil", err)
	}
	if _, err := ledger.latestPayPalSandboxInvoiceReadCheck(context.Background(), paypalCredentialFingerprint("other-client")); !errors.Is(err, ErrPayPalInvoiceReadCheckNotFound) {
		t.Errorf("latestPayPalSandboxInvoiceReadCheck(other app) error = %v, want ErrPayPalInvoiceReadCheckNotFound", err)
	}
	if _, err := ledger.db.Exec(`UPDATE paypal_invoice_read_checks SET evidence_sha256=? WHERE check_id=?`, strings.Repeat("0", 64), status.CheckID); err == nil {
		t.Fatal("UPDATE immutable invoice-read receipt unexpectedly succeeded")
	}
	if _, err := ledger.db.Exec(`DROP TRIGGER paypal_invoice_read_checks_no_update`); err != nil {
		t.Fatalf("drop synthetic trigger for corruption test: %v", err)
	}
	if _, err := ledger.db.Exec(`UPDATE paypal_invoice_read_checks SET evidence_sha256=? WHERE check_id=?`, strings.Repeat("0", 64), status.CheckID); err != nil {
		t.Fatalf("inject synthetic receipt corruption: %v", err)
	}
	if _, err := ledger.latestPayPalSandboxInvoiceReadCheck(context.Background(), fingerprint); !errors.Is(err, ErrLedgerUnavailable) {
		t.Errorf("latestPayPalSandboxInvoiceReadCheck(forged digest) error = %v, want ErrLedgerUnavailable", err)
	}
	if _, err := ledger.db.Exec(`UPDATE runtime_state SET restore_quarantined=1 WHERE id=1`); err != nil {
		t.Fatalf("set synthetic ledger quarantine: %v", err)
	}
	if _, err := ledger.latestPayPalSandboxInvoiceReadCheck(context.Background(), fingerprint); !errors.Is(err, ErrLedgerQuarantined) {
		t.Errorf("latestPayPalSandboxInvoiceReadCheck(quarantined ledger) error = %v, want ErrLedgerQuarantined", err)
	}
}
