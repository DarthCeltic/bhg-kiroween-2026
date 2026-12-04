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

func TestReconcileUnknownDraftAfterReopenRejectsAmbiguousSearchJSON(t *testing.T) {
	tests := []struct {
		name         string
		beforeNumber string
		afterNumber  string
		wantStatus   PayPalDraftReconciliationStatus
		wantState    string
		wantReceipts int
		wantGET      bool
	}{
		{
			name: "duplicate selected invoice number", beforeNumber: `"invoice_number":"BHG-wrong",`,
			wantStatus: PayPalDraftReconciliationUnknown, wantState: "unknown",
		},
		{
			name: "duplicate key inside unmodeled nested field", afterNumber: `,"provider_extension":{"marker":"first","marker":"second"}`,
			wantStatus: PayPalDraftReconciliationUnknown, wantState: "unknown",
		},
		{
			name: "unique unmodeled nested field remains compatible", afterNumber: `,"provider_extension":{"marker":"first"}`,
			wantStatus: PayPalDraftReconciliationVerified, wantState: "verified", wantReceipts: 1, wantGET: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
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
			searchBody, err := json.Marshal(syntheticSearchResponse(reserved, readback.ID))
			if err != nil {
				t.Fatalf("encode synthetic search response: %v", err)
			}
			invoiceNumber := []byte(`"invoice_number":"` + reserved.InvoiceNumber + `"`)
			if bytes.Count(searchBody, invoiceNumber) != 1 {
				t.Fatal("synthetic search response lacks one exact invoice number field")
			}
			searchBody = bytes.Replace(searchBody, invoiceNumber, []byte(test.beforeNumber+string(invoiceNumber)+test.afterNumber), 1)

			var routes []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				routes = append(routes, r.Method+" "+r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "POST " + paypalTokenPath:
					_ = json.NewEncoder(w).Encode(paypalTokenResponse{AccessToken: "synthetic-access-token", ExpiresIn: 3600, Scope: paypalInvoiceRead})
				case "POST " + paypalSearchInvoicesPath:
					_, _ = w.Write(searchBody)
				case "GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001":
					_ = json.NewEncoder(w).Encode(readback)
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
			if err != nil || status != test.wantStatus {
				t.Fatalf("search JSON reconciliation = %q, %v; want %q, nil", status, err, test.wantStatus)
			}
			wantRoutes := []string{"POST " + paypalTokenPath, "POST " + paypalSearchInvoicesPath}
			if test.wantGET {
				wantRoutes = append(wantRoutes, "GET "+paypalInvoicesPath+"/INV2-SYNTHETIC-001")
			}
			if !reflect.DeepEqual(routes, wantRoutes) || creator.calls != 1 {
				t.Fatalf("provider routes/prior create count = %v/%d; want %v after one ambiguous create", routes, creator.calls, wantRoutes)
			}
			assertDraftState(t, reopened, reserved.OperationID, test.wantState)
			var receipts int
			if err := reopened.db.QueryRow(`SELECT count(*) FROM receipts WHERE attempt_id=?`, attemptID).Scan(&receipts); err != nil {
				t.Fatalf("count terminal receipts: %v", err)
			}
			if receipts != test.wantReceipts {
				t.Fatalf("terminal receipts = %d, want %d", receipts, test.wantReceipts)
			}
		})
	}
}
