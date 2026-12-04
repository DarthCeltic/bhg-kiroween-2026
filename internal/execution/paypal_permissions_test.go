package execution

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheckPayPalSandboxScopesUsesOAuthOnlyAndReturnsPermissionBooleans(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger(synthetic scope probe) error = %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	var invoiceRequests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != paypalTokenPath {
			invoiceRequests++
			http.Error(w, "unexpected request", http.StatusNotFound)
			return
		}
		username, password, ok := r.BasicAuth()
		if !ok || username != "synthetic-client" || password != "synthetic-secret" {
			t.Errorf("OAuth BasicAuth = %q/%q valid=%t, want synthetic test credentials", username, password, ok)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"synthetic-access-token","expires_in":3600,"scope":"https://uri.paypal.com/services/invoicing/invoices/read https://uri.paypal.com/services/invoicing/invoices/readwrite"}`))
	}))
	defer server.Close()

	client := &paypalClient{clientID: "synthetic-client", clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true}
	status, err := (PayPalSandboxScopeChecker{Ledger: ledger}).checkAndRecord(context.Background(), client)
	if err != nil {
		t.Fatalf("PayPalSandboxScopeChecker.checkAndRecord(synthetic OAuth response) error = %v, want nil", err)
	}
	if !status.InvoiceRead || !status.InvoiceManage || status.CheckedAt.IsZero() || status.CheckID == "" || status.EvidenceSHA256 == "" {
		t.Errorf("PayPalSandboxScopeChecker.checkAndRecord(synthetic OAuth response) = %#v, want both scope booleans, timestamp, and receipt identity", status)
	}
	if invoiceRequests != 0 {
		t.Errorf("PayPalSandboxScopeChecker.checkAndRecord(synthetic OAuth response) made %d non-OAuth requests, want 0", invoiceRequests)
	}
	encoded, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("json.Marshal(scope status) error = %v, want nil", err)
	}
	if strings.Contains(string(encoded), "synthetic-access-token") || strings.Contains(string(encoded), paypalInvoiceReadWrite) {
		t.Errorf("json.Marshal(scope status) = %s, want no token or raw OAuth scope", encoded)
	}
	latest, err := ledger.latestPayPalSandboxScopeCheck(context.Background(), status.credentialFingerprintSHA256)
	if err != nil {
		t.Fatalf("latestPayPalSandboxScopeCheck(after explicit check) error = %v, want nil", err)
	}
	if latest.CheckID != status.CheckID || latest.EvidenceSHA256 != status.EvidenceSHA256 {
		t.Errorf("latestPayPalSandboxScopeCheck(after explicit check) = %#v, want recorded check %q/%q", latest, status.CheckID, status.EvidenceSHA256)
	}
}

func TestPayPalSandboxScopeReceiptIsAppendOnlyAndBoundToCurrentClientID(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger(synthetic scope receipt) error = %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	status := PayPalSandboxScopeStatus{
		CheckID:       "psc_00000000000000000000000000000001",
		CheckedAt:     time.Date(2026, time.November, 1, 4, 0, 0, 0, time.UTC),
		InvoiceRead:   true,
		InvoiceManage: true,
	}
	fingerprint := paypalCredentialFingerprint("synthetic-client-id")
	status.credentialFingerprintSHA256 = fingerprint
	status.EvidenceSHA256 = payPalScopeEvidenceDigest(status, fingerprint)
	if err := ledger.recordPayPalSandboxScopeCheck(context.Background(), status); err != nil {
		t.Fatalf("recordPayPalSandboxScopeCheck(synthetic result) error = %v, want nil", err)
	}

	got, err := ledger.latestPayPalSandboxScopeCheck(context.Background(), fingerprint)
	if err != nil {
		t.Fatalf("latestPayPalSandboxScopeCheck(current app) error = %v, want nil", err)
	}
	if got.CheckID != status.CheckID || !got.CheckedAt.Equal(status.CheckedAt) || !got.InvoiceRead || !got.InvoiceManage || got.EvidenceSHA256 != status.EvidenceSHA256 {
		t.Errorf("latestPayPalSandboxScopeCheck(current app) = %#v, want the retained booleans, timestamp, and receipt digest", got)
	}
	if _, err := ledger.latestPayPalSandboxScopeCheck(context.Background(), paypalCredentialFingerprint("different-client-id")); !errors.Is(err, ErrPayPalScopeCheckNotFound) {
		t.Errorf("latestPayPalSandboxScopeCheck(different app) error = %v, want ErrPayPalScopeCheckNotFound", err)
	}
	if _, err := ledger.db.Exec(`UPDATE paypal_scope_checks SET invoice_read=0 WHERE check_id=?`, status.CheckID); err == nil {
		t.Error("UPDATE paypal_scope_checks unexpectedly changed the immutable observation")
	}
	if _, err := ledger.db.Exec(`DELETE FROM paypal_scope_checks WHERE check_id=?`, status.CheckID); err == nil {
		t.Error("DELETE paypal_scope_checks unexpectedly removed the immutable observation")
	}
	if _, err := ledger.db.Exec(`UPDATE paypal_scope_checks SET credential_fingerprint_sha256=? WHERE check_id=?`, fingerprint, status.CheckID); err == nil {
		t.Error("scope receipt unexpectedly accepted a client-id fingerprint update")
	}
	encoded, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("json.Marshal(scope status) error = %v, want nil", err)
	}
	if strings.Contains(string(encoded), fingerprint) || strings.Contains(string(encoded), "synthetic-client-id") {
		t.Errorf("json.Marshal(scope status) = %s, want no client credential identity", encoded)
	}
	verifyHistoryChain(t, ledger.db)
}

func TestPayPalSandboxScopeReceiptRejectsForgedDigestAndQuarantinedLedger(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger(synthetic scope receipt) error = %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	fingerprint := paypalCredentialFingerprint("synthetic-client-id")
	status := PayPalSandboxScopeStatus{
		CheckID: "psc_00000000000000000000000000000002", CheckedAt: time.Now().UTC(), InvoiceRead: true,
		credentialFingerprintSHA256: fingerprint,
	}
	status.EvidenceSHA256 = payPalScopeEvidenceDigest(status, fingerprint)
	status.InvoiceRead = false
	if err := ledger.recordPayPalSandboxScopeCheck(context.Background(), status); !errors.Is(err, ErrPayPalUnavailable) {
		t.Errorf("recordPayPalSandboxScopeCheck(forged result) error = %v, want ErrPayPalUnavailable", err)
	}
	if _, err := ledger.db.Exec(`UPDATE runtime_state SET restore_quarantined=1 WHERE id=1`); err != nil {
		t.Fatalf("set synthetic restore quarantine: %v", err)
	}
	quarantinedStatus := PayPalSandboxScopeStatus{
		CheckID: "psc_00000000000000000000000000000003", CheckedAt: time.Now().UTC(), credentialFingerprintSHA256: fingerprint,
	}
	quarantinedStatus.EvidenceSHA256 = payPalScopeEvidenceDigest(quarantinedStatus, fingerprint)
	if err := ledger.recordPayPalSandboxScopeCheck(context.Background(), quarantinedStatus); !errors.Is(err, ErrLedgerQuarantined) {
		t.Errorf("recordPayPalSandboxScopeCheck(quarantined ledger) error = %v, want ErrLedgerQuarantined", err)
	}
	if _, err := ledger.latestPayPalSandboxScopeCheck(context.Background(), fingerprint); !errors.Is(err, ErrLedgerQuarantined) {
		t.Errorf("latestPayPalSandboxScopeCheck(quarantined ledger) error = %v, want ErrLedgerQuarantined", err)
	}
}
