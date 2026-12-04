package execution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSourceAmendmentStalesPendingApprovalButPreservesUnknownReadOnlyRecovery(t *testing.T) {
	ctx := context.Background()
	const clientID = "synthetic-amendment-client"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	accountFingerprint := payPalAccountFingerprint("synthetic-amendment-account", credentialFingerprint)
	accountIdentity := payPalOperationAccountIdentity(accountFingerprint)
	ledger, unknown, consumedApproval := prepareApprovedSyntheticDraftForAccount(t, accountIdentity)
	ledgerPath := ledger.path
	seedPayPalReconciliationReceipts(t, ledger, credentialFingerprint, accountFingerprint, true, true, true)

	creator := &amendmentUnknownDraftCreator{
		t: t, expected: unknown, accountReference: payPalAccountReference(accountFingerprint),
	}
	// Create the independent pending approval while the ledger is clean. After
	// the other operation becomes UNKNOWN, the amendment must still stale only
	// this exact pending action while preserving UNKNOWN without replay.
	input := testDraftInput()
	input.OperationID = "op_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	pending, err := ledger.reserveDraft(ctx, draftReservation{
		Input: input, AccountIdentity: accountIdentity,
		PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve pending synthetic draft from original source: %v", err)
	}
	proof, err := syntheticDraftOwnerProof(ctx, ledger, pending.OperationID)
	if err != nil {
		t.Fatalf("prepare test-only owner proof for pending draft: %v", err)
	}
	pendingApproval, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, pending.OperationID,
		time.Now().UTC().Add(5*time.Minute), proof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("approve pending synthetic draft: %v", err)
	}
	if err := seedSyntheticDispatchGateFixtures(ctx, ledger.db, pending.OperationID); err != nil {
		t.Fatalf("seed synthetic pending gate receipts: %v", err)
	}
	if readiness, err := ledger.ReadExactActionApprovalReadiness(ctx, pending.OperationID); err != nil || !readiness.Current {
		t.Fatalf("pending approval before amendment = %+v, %v, want current", readiness, err)
	}
	if _, err := ledger.dispatchDraft(ctx, creator, consumedApproval.ApprovalID, consumedApproval.Nonce, accountIdentity); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("single ambiguous synthetic create = %v, want UNKNOWN", err)
	}
	if creator.calls != 1 {
		t.Fatalf("synthetic draft create calls = %d, want one", creator.calls)
	}
	assertDraftState(t, ledger, unknown.OperationID, "unknown")

	amendment, successor := syntheticDraftAmendmentFixture()
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, amendment, []SyntheticSessionAssertion{successor}, "extracted", true); err != nil {
		t.Fatalf("import owner-accepted synthetic source amendment: %v", err)
	}
	assertStaleDraftApprovalRevoked(t, ledger, pending.OperationID, pendingApproval.ApprovalID, "supersession")
	assertDraftState(t, ledger, unknown.OperationID, "unknown")
	if _, err := ledger.dispatchDraft(ctx, creator, pendingApproval.ApprovalID, pendingApproval.Nonce, accountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatch stale pending approval = %v, want denial before fake create", err)
	}
	if creator.calls != 1 {
		t.Fatalf("create calls after stale approval denial = %d, want only original create", creator.calls)
	}

	if err := ledger.Close(); err != nil {
		t.Fatalf("close amended ledger with UNKNOWN attempt: %v", err)
	}
	reopened, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("reopen amended ledger with UNKNOWN attempt: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	assertStaleDraftApprovalRevoked(t, reopened, pending.OperationID, pendingApproval.ApprovalID, "supersession")
	stale, err := reopened.ReadExactActionApprovalReadiness(ctx, pending.OperationID)
	if err != nil || stale.Status != "stale" || stale.Current || stale.ProviderWritesEnabled ||
		len(stale.Blockers) != 1 || !strings.Contains(strings.ToLower(stale.Blockers[0]), "superseded") {
		t.Fatalf("reopened pending approval = %+v, %v; want reviewable stale source reason", stale, err)
	}
	assertDraftState(t, reopened, unknown.OperationID, "unknown")
	if _, err := reopened.dispatchDraft(ctx, creator, pendingApproval.ApprovalID, pendingApproval.Nonce, accountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("replay stale pending approval after reopen = %v, want denial", err)
	}
	if _, err := reopened.dispatchDraft(ctx, creator, consumedApproval.ApprovalID, consumedApproval.Nonce, accountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("replay consumed UNKNOWN approval after reopen = %v, want denial", err)
	}
	if creator.calls != 1 {
		t.Fatalf("create calls after reopened UNKNOWN replay = %d, want only original create", creator.calls)
	}

	readback, err := (&recordingDraftCreator{}).showInvoice(ctx, "INV2-SYNTHETIC-001")
	if err != nil {
		t.Fatalf("prepare exact synthetic invoice readback: %v", err)
	}
	var routes []string
	var routesMu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routesMu.Lock()
		routes = append(routes, r.Method+" "+r.URL.Path)
		routesMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST " + paypalTokenPath:
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{
				AccessToken: "synthetic-access-token", ExpiresIn: 3600, Scope: paypalInvoiceRead,
			})
		case "POST " + paypalSearchInvoicesPath:
			var search paypalInvoiceSearchBody
			if err := json.NewDecoder(r.Body).Decode(&search); err != nil ||
				search.InvoiceNumber != unknown.InvoiceNumber || search.RecipientEmail != "jamie@example.test" ||
				search.CurrencyCode != "USD" || search.TotalAmountRange.LowerAmount.Value != "150.00" ||
				search.TotalAmountRange.UpperAmount.Value != "150.00" {
				t.Errorf("read-only search did not use the frozen UNKNOWN payload: %+v, %v", search, err)
			}
			_ = json.NewEncoder(w).Encode(syntheticSearchResponse(unknown, readback.ID))
		case "GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001":
			_ = json.NewEncoder(w).Encode(readback)
		default:
			t.Errorf("unexpected fake provider route after amendment: %s %s", r.Method, r.URL.Path)
			http.Error(w, "provider write is forbidden", http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	linker := NewPayPalSandboxIdentityLinker(reopened)
	linker.newClient = func() (*paypalClient, string, error) {
		return &paypalClient{clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL,
			httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true}, "", nil
	}
	status, err := linker.ReconcileUnknownPayPalDraft(ctx, unknown.OperationID)
	if err != nil || status != PayPalDraftReconciliationVerified {
		t.Fatalf("read-only UNKNOWN reconciliation after amendment = %q, %v, want verified", status, err)
	}
	wantRoutes := []string{"POST " + paypalTokenPath, "POST " + paypalSearchInvoicesPath,
		"GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001"}
	routesMu.Lock()
	gotRoutes := append([]string(nil), routes...)
	routesMu.Unlock()
	if !reflect.DeepEqual(gotRoutes, wantRoutes) || creator.calls != 1 {
		t.Fatalf("fake provider routes/create calls = %v/%d, want exact read-only routes and one prior create", gotRoutes, creator.calls)
	}
	assertDraftState(t, reopened, unknown.OperationID, "verified")
	result, err := reopened.LoadSyntheticPayPalVerifiedResultReview(ctx, unknown.OperationID)
	originalSource := []byte("Synthetic agreement evidence supports the draft.")
	originalDigest := sha256.Sum256(originalSource)
	if err != nil || !result.ReceiptChainVerified || result.ReceiptID == "" || !isSHA256(result.ReceiptSHA256) ||
		result.OperationID != unknown.OperationID || result.PayloadSHA256 != unknown.PayloadSHA256 ||
		result.EvidenceSHA256 != unknown.EvidenceSHA256 || result.AccountReference != payPalAccountReference(accountFingerprint) ||
		!result.HistoricalSnapshot || !result.ReadOnly || result.ProviderWritesEnabled || len(result.Evidence) != 1 ||
		result.Evidence[0].AssertionID != "ast_synthetic" || result.Evidence[0].Version != 1 ||
		result.Evidence[0].SourceID != "src_synthetic" || result.Evidence[0].SourceSHA256 != hex.EncodeToString(originalDigest[:]) ||
		result.Evidence[0].Quote != string(originalSource) {
		t.Fatalf("verified historical UNKNOWN receipt = %+v, %v; want original exact source citation", result, err)
	}
	if _, err := linker.ReconcileUnknownPayPalDraft(ctx, unknown.OperationID); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("replay reconciliation after verified receipt = %v, want local denial", err)
	}
	routesMu.Lock()
	gotRoutes = append([]string(nil), routes...)
	routesMu.Unlock()
	if !reflect.DeepEqual(gotRoutes, wantRoutes) || creator.calls != 1 {
		t.Fatalf("provider routes/create calls after terminal replay = %v/%d, want no extra request", gotRoutes, creator.calls)
	}
}

// This fake observes the one exact frozen draft at the provider boundary and
// loses the response. A repeated entry increments calls even if the ledger
// later rejects or mishandles the result.
type amendmentUnknownDraftCreator struct {
	t                *testing.T
	expected         reservedDraft
	accountReference string
	calls            int
}

func (fake *amendmentUnknownDraftCreator) createDraftPayload(_ context.Context, dispatch frozenDraftDispatch) (paypalInvoice, error) {
	fake.calls++
	if dispatch.OperationID != fake.expected.OperationID ||
		dispatch.ProviderRequestID != fake.expected.OperationID ||
		dispatch.InvoiceNumber != fake.expected.InvoiceNumber ||
		dispatch.PayloadSHA256 != fake.expected.PayloadSHA256 ||
		dispatch.AccountReference != fake.accountReference ||
		!bytes.Equal(dispatch.Payload, fake.expected.Payload) {
		fake.t.Errorf("fake create received a draft outside the frozen exact account/payload binding: %+v", dispatch)
	}
	return paypalInvoice{}, &paypalRequestError{operation: "draft creation", outcomeUnknown: true}
}

func (fake *amendmentUnknownDraftCreator) showInvoice(_ context.Context, _ string) (paypalInvoice, error) {
	fake.t.Error("ambiguous fake create must not enter immediate invoice readback")
	return paypalInvoice{}, ErrPayPalOutcomeUnknown
}
