package execution

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestReconcileUnknownDraftAfterReopenRejectsDuplicateReadbackKey(t *testing.T) {
	clientID := "synthetic-client"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	accountFingerprint := payPalAccountFingerprint("synthetic-account", credentialFingerprint)
	accountIdentity := payPalOperationAccountIdentity(accountFingerprint)
	ledger, reserved, creator, attemptID := prepareUnknownSyntheticDraftForAccount(t, accountIdentity)
	seedPayPalReconciliationReceipts(t, ledger, credentialFingerprint, accountFingerprint, true, true, true)
	ledgerPath := ledger.path
	if err := ledger.Close(); err != nil {
		t.Fatalf("close unknown draft ledger: %v", err)
	}
	reopened, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("reopen unknown draft ledger: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	assertDraftState(t, reopened, reserved.OperationID, "unknown")

	readback, err := (&recordingDraftCreator{}).showInvoice(context.Background(), "INV2-SYNTHETIC-001")
	if err != nil {
		t.Fatalf("prepare synthetic readback: %v", err)
	}
	responseBody, err := json.Marshal(readback)
	if err != nil {
		t.Fatalf("encode synthetic readback: %v", err)
	}
	invoiceNumber := []byte(`"invoice_number":"` + readback.Detail.InvoiceNumber + `"`)
	duplicateNumber := []byte(`"invoice_number":"BHG-wrong","invoice_number":"` + readback.Detail.InvoiceNumber + `"`)
	if bytes.Count(responseBody, invoiceNumber) != 1 {
		t.Fatal("synthetic readback lacks one exact invoice number field")
	}
	responseBody = bytes.Replace(responseBody, invoiceNumber, duplicateNumber, 1)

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
			_, _ = w.Write(responseBody)
		default:
			t.Errorf("unexpected fake PayPal route %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	linker := NewPayPalSandboxIdentityLinker(reopened)
	linker.newClient = func() (*paypalClient, string, error) {
		return &paypalClient{clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true}, "", nil
	}
	status, err := linker.ReconcileUnknownPayPalDraft(context.Background(), reserved.OperationID)
	if err != nil || status != PayPalDraftReconciliationUnknown {
		t.Fatalf("duplicate-key readback reconciliation = %q, %v; want unknown, nil", status, err)
	}
	wantRoutes := []string{"POST " + paypalTokenPath, "POST " + paypalSearchInvoicesPath, "GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001"}
	if !reflect.DeepEqual(routes, wantRoutes) || creator.calls != 1 {
		t.Fatalf("provider routes/prior create count = %v/%d; want read-only %v after one ambiguous create", routes, creator.calls, wantRoutes)
	}
	assertDraftState(t, reopened, reserved.OperationID, "unknown")
	var receipts int
	if err := reopened.db.QueryRow(`SELECT count(*) FROM receipts WHERE attempt_id=?`, attemptID).Scan(&receipts); err != nil {
		t.Fatalf("count terminal receipts: %v", err)
	}
	if receipts != 0 {
		t.Fatalf("terminal receipts after ambiguous readback = %d, want none", receipts)
	}
}
