package execution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// This joins the ledger source frontier and exact draft review to the real
// reconciliation service. PayPal and owner proof use test adapters; no
// external provider or physical authenticator is contacted.
func TestClassifiedSourceDraftApprovalUnknownReconcilesThroughPayPalService(t *testing.T) {
	ctx := context.Background()
	ledger := seedSyntheticExecutionLedger(t, "", "")
	ledgerPath := ledger.path
	request, preview := makeSyntheticDraftReservationRequest(t)
	target := makeSyntheticSessionSource("src_classified_paypal_journey")
	target.ProjectID, target.AgreementID = "", ""
	quote := "Synthetic agreement sets the draft rate at USD 150.00."
	target.Content = []byte(quote)
	target.ByteLength = len(target.Content)
	contentSHA := sha256.Sum256(target.Content)
	target.SHA256 = hex.EncodeToString(contentSHA[:])
	recordedAt := time.Now().UTC().Format(time.RFC3339Nano)
	assertion := SyntheticSessionAssertion{
		AssertionID: "ast_classified_paypal_journey", Version: 2,
		ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		Predicate: "Hourly rate", Value: "150 USD per hour", ValidFrom: "2026-01-01",
		SupersedesAssertionID: "ast_synthetic",
		OwnerValidation:       "accepted_by_owner", EvidenceSpanID: "spn_classified_paypal_journey",
		SpanStartByte: 0, SpanEndByte: len(target.Content), SpanQuote: quote, SpanCreatedAt: recordedAt,
		SourceID: target.SourceID, SourceSHA256: target.SHA256, RecordedAt: recordedAt,
	}
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, target, []SyntheticSessionAssertion{assertion}, "pending", true); err != nil {
		t.Fatalf("import pending synthetic source and accepted assertion: %v", err)
	}
	request.Evidence = []PayPalDraftEvidenceVersion{{AssertionID: assertion.AssertionID, Version: assertion.Version}}

	const clientID = "synthetic-journey-client"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	accountFingerprint := payPalAccountFingerprint("synthetic-journey-account", credentialFingerprint)
	accountIdentity := payPalOperationAccountIdentity(accountFingerprint)
	seedPayPalReconciliationReceipts(t, ledger, credentialFingerprint, accountFingerprint, true, true, true)
	identity, err := ledger.latestPayPalSandboxAccountIdentity(ctx, credentialFingerprint)
	if err != nil {
		t.Fatalf("load synthetic identity: %v", err)
	}
	if _, err := ledger.grantPayPalDraftCapability(ctx, credentialFingerprint, identity, true); err != nil {
		t.Fatalf("grant local synthetic draft capability: %v", err)
	}

	var mu sync.Mutex
	var routes []string
	createCalls := 0
	readback, err := (&recordingDraftCreator{}).showInvoice(ctx, "INV2-SYNTHETIC-001")
	if err != nil {
		t.Fatalf("prepare synthetic PayPal readback: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		routes = append(routes, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST " + paypalTokenPath:
			_ = json.NewEncoder(w).Encode(paypalTokenResponse{
				AccessToken: "synthetic-access-token", ExpiresIn: 3600,
				Scope: paypalInvoiceRead + " " + paypalInvoiceReadWrite,
			})
		case "POST " + paypalInvoicesPath:
			body, readErr := io.ReadAll(r.Body)
			if readErr != nil || !bytes.Equal(body, preview.Payload) || r.Header.Get("PayPal-Request-Id") != request.Input.OperationID {
				t.Errorf("draft create body/request ID = %s/%q, error %v; want exact preview and operation ID", body, r.Header.Get("PayPal-Request-Id"), readErr)
			}
			mu.Lock()
			createCalls++
			mu.Unlock()
			// The provider accepted a DRAFT, but the response was lost.
			http.Error(w, `{"message":"synthetic response loss"}`, http.StatusInternalServerError)
		case "POST " + paypalSearchInvoicesPath:
			mu.Lock()
			created := createCalls
			mu.Unlock()
			if created != 1 {
				t.Errorf("read-only search followed %d draft creates; want exactly one accepted DRAFT", created)
			}
			var search paypalInvoiceSearchBody
			if err := json.NewDecoder(r.Body).Decode(&search); err != nil || search.InvoiceNumber != preview.CandidateInvoiceNo ||
				search.RecipientEmail != request.Input.RecipientEmail || search.CurrencyCode != "USD" ||
				search.TotalAmountRange.LowerAmount.Value != preview.TotalAmount ||
				search.TotalAmountRange.UpperAmount.Value != preview.TotalAmount {
				t.Errorf("reconciliation search = %+v, %v; want exact frozen invoice, recipient, currency, and total", search, err)
			}
			_ = json.NewEncoder(w).Encode(paypalInvoiceSearchResponse{
				TotalItems: 1, TotalPages: 1,
				Items: []paypalInvoiceSearchItem{{ID: readback.ID, Status: "DRAFT", Detail: struct {
					InvoiceNumber string `json:"invoice_number"`
				}{InvoiceNumber: preview.CandidateInvoiceNo}}},
			})
		case "GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001":
			_ = json.NewEncoder(w).Encode(readback)
		default:
			t.Errorf("unexpected fake PayPal route %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	newLinker := func(current *Ledger) *PayPalSandboxIdentityLinker {
		linker := NewPayPalSandboxIdentityLinker(current)
		linker.newClient = func() (*paypalClient, string, error) {
			return &paypalClient{clientID: clientID, clientSecret: "synthetic-secret", baseURL: server.URL,
				httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true}, "", nil
		}
		return linker
	}
	linker := newLinker(ledger)
	selectedPreview, err := linker.PreviewSyntheticPayPalDraft(ctx, request.Input)
	if err != nil || selectedPreview.AccountReference != payPalOperationAccountReference(accountIdentity) ||
		selectedPreview.PayloadSHA256 != preview.PayloadSHA256 || !bytes.Equal(selectedPreview.Payload, preview.Payload) {
		t.Fatalf("selected-account preview = %+v, %v; want exact payload and linked account", selectedPreview, err)
	}
	if _, err := linker.ReserveSyntheticPayPalDraft(ctx, request); !errors.Is(err, ErrPayPalDraftReviewAccountSelection) {
		t.Fatalf("reservation without selected account = %v; want denial", err)
	}
	request.ExpectedAccountReference = "acct-0000000000000000"
	if _, err := linker.ReserveSyntheticPayPalDraft(ctx, request); !errors.Is(err, ErrPayPalDraftReviewAccountSelection) {
		t.Fatalf("reservation for changed account = %v; want denial", err)
	}
	var deniedOperations int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM operations WHERE operation_id=?`, request.Input.OperationID).Scan(&deniedOperations); err != nil || deniedOperations != 0 {
		t.Fatalf("unmatched account reservations = %d, %v; want zero operations", deniedOperations, err)
	}
	request.ExpectedAccountReference = selectedPreview.AccountReference
	if _, err := linker.ReserveSyntheticPayPalDraft(ctx, request); !errors.Is(err, ErrDraftNotReady) && !errors.Is(err, ErrDraftEvidenceStale) {
		t.Fatalf("reserve while source unscoped and pending = %v; want evidence or frontier blocker", err)
	}

	var spanSHA, sourceSHA, assertionRecordedAt string
	if err := ledger.db.QueryRow(`SELECT link.span_sha256, link.source_sha256, assertion.recorded_at
		FROM synthetic_session_assertion_links AS link JOIN assertions AS assertion
		ON assertion.assertion_id=link.assertion_id AND assertion.version=link.assertion_version
		WHERE link.assertion_id=? AND link.assertion_version=?`, assertion.AssertionID, assertion.Version).
		Scan(&spanSHA, &sourceSHA, &assertionRecordedAt); err != nil {
		t.Fatalf("load exact accepted assertion proof digests: %v", err)
	}
	assertionTime, err := time.Parse(time.RFC3339Nano, assertionRecordedAt)
	if err != nil {
		t.Fatalf("parse accepted assertion recorded time: %v", err)
	}
	assertionSHA, err := digestJSON(sourceScopeAssertionDigestMaterial{
		ID: assertion.AssertionID, ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID,
		Predicate: assertion.Predicate, Value: assertion.Value, Version: assertion.Version,
		ValidFrom: assertion.ValidFrom, SupersedesAssertion: assertion.SupersedesAssertionID,
		OwnerValidation: assertion.OwnerValidation, EvidenceSpanID: assertion.EvidenceSpanID,
		SourceID: target.SourceID, SourceSHA256: sourceSHA, RecordedAt: assertionTime,
	})
	if err != nil {
		t.Fatalf("digest exact accepted assertion scope proof: %v", err)
	}
	classified, err := ledger.ClassifyUnresolvedSourceScopeWithProof(ctx, target.SourceID, SourceScopeProof{
		ClassifiedSourceID: target.SourceID, ClassifiedSourceSHA256: target.SHA256,
		AssertionID: assertion.AssertionID, AssertionVersion: assertion.Version, AssertionSHA256: assertionSHA,
		ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		SourceID: target.SourceID, SourceSHA256: sourceSHA,
		SpanID: assertion.EvidenceSpanID, SpanStartByte: 0, SpanEndByte: len(quote), SpanSHA256: spanSHA,
		ValidFrom: "2026-01-01", CheckedAt: time.Now().UTC(),
	})
	if err != nil || classified.ScopeProofStatus != "recorded" || classified.ExtractionState != "pending" {
		t.Fatalf("proof-backed classification = %+v, %v; want recorded proof and pending extraction", classified, err)
	}
	if _, err := linker.ReserveSyntheticPayPalDraft(ctx, request); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("reserve after classification before extraction = %v; want pending source blocker", err)
	}
	if extracted, err := ledger.MarkSyntheticSessionSourceExtracted(ctx, target.SourceID, true); err != nil || extracted.ExtractionState != "extracted" {
		t.Fatalf("explicit source extraction completion = %+v, %v", extracted, err)
	}
	reservation, err := linker.ReserveSyntheticPayPalDraft(ctx, request)
	if err != nil || reservation.AccountReference != selectedPreview.AccountReference ||
		reservation.PayloadSHA256 != preview.PayloadSHA256 || reservation.ApprovalCreated || reservation.ProviderContacted {
		t.Fatalf("local draft reservation = %+v, %v; want exact preview and no provider contact", reservation, err)
	}
	review, err := ledger.LoadSyntheticPayPalDraftReview(ctx, reservation.OperationID)
	if err != nil || len(review.Evidence) != 1 || review.Evidence[0].SourceID != target.SourceID ||
		review.Evidence[0].SourceSHA256 != sourceSHA || review.Evidence[0].Quote != quote ||
		review.PayloadSHA256 != preview.PayloadSHA256 || review.AccountReference != selectedPreview.AccountReference {
		t.Fatalf("exact draft review = %+v, %v; want cited source, quote, and frozen preview", review, err)
	}
	action, err := linker.SyntheticPayPalDraftApprovalAction(ctx, reservation.OperationID)
	if err != nil || action.AccountIdentity != selectedPreview.AccountReference ||
		action.PayloadSHA256 != reservation.PayloadSHA256 || action.EvidenceSHA256 != reservation.EvidenceSHA256 {
		t.Fatalf("service exact approval action = %+v, %v", action, err)
	}
	proof, err := syntheticDraftOwnerProof(ctx, ledger, reservation.OperationID)
	if err != nil || !proof.Matches(action) {
		t.Fatalf("test authenticator exact owner proof = %v; want saved action match", err)
	}
	approval, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, reservation.OperationID, time.Now().UTC().Add(5*time.Minute), proof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("record exact one-use owner approval: %v", err)
	}
	if err := seedSyntheticDispatchGateFixtures(ctx, ledger.db, reservation.OperationID); err != nil {
		t.Fatalf("seed synthetic dispatch gate receipts: %v", err)
	}
	mu.Lock()
	preDispatchRoutes := append([]string(nil), routes...)
	mu.Unlock()
	if len(preDispatchRoutes) != 0 {
		t.Fatalf("source classification, preview, reservation, or approval contacted PayPal: %v", preDispatchRoutes)
	}
	client, _, err := linker.clientFromEnvironment()
	if err != nil {
		t.Fatalf("construct fake PayPal draft client: %v", err)
	}
	creator := &selectedAccountDraftCreator{client: client, expectedAccount: selectedPreview.AccountReference}
	if _, err := ledger.dispatchDraft(ctx, creator, approval.ApprovalID, approval.Nonce,
		"paypal-sandbox:"+strings.Repeat("0", 64)); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatch for changed account = %v; want denial before provider entry", err)
	}
	if creator.createCalls != 0 {
		t.Fatalf("changed-account fake create calls = %d; want zero", creator.createCalls)
	}
	if _, err := ledger.dispatchDraft(ctx, creator, approval.ApprovalID, approval.Nonce, accountIdentity); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("single accepted fake create with lost response = %v; want UNKNOWN", err)
	}
	if creator.createCalls != 1 {
		t.Fatalf("selected-account fake create calls = %d; want one exact bound request", creator.createCalls)
	}
	assertDraftState(t, ledger, reservation.OperationID, "unknown")
	if err := ledger.Close(); err != nil {
		t.Fatalf("close ledger after UNKNOWN create: %v", err)
	}
	ledger, err = openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("reopen UNKNOWN execution ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	mu.Lock()
	routesBeforeReplay := append([]string(nil), routes...)
	mu.Unlock()
	if _, err := ledger.dispatchDraft(ctx, creator, approval.ApprovalID, approval.Nonce, accountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("replay consumed approval before UNKNOWN reconciliation = %v; want denial before fake provider entry", err)
	}
	mu.Lock()
	routesAfterReplay := append([]string(nil), routes...)
	mu.Unlock()
	if creator.createCalls != 1 || !reflect.DeepEqual(routesAfterReplay, routesBeforeReplay) {
		t.Fatalf("restarted UNKNOWN replay reached fake provider: create calls %d, routes %v; want one prior create and no new OAuth/search/readback", creator.createCalls, routesAfterReplay)
	}
	assertDraftState(t, ledger, reservation.OperationID, "unknown")
	linker = newLinker(ledger)
	status, err := linker.ReconcileUnknownPayPalDraft(ctx, reservation.OperationID)
	if err != nil || status != PayPalDraftReconciliationVerified {
		t.Fatalf("service read-only reconciliation = %q, %v; want verified", status, err)
	}
	result, err := ledger.LoadSyntheticPayPalVerifiedResultReview(ctx, reservation.OperationID)
	if err != nil || !result.ReceiptChainVerified || result.ReceiptID == "" ||
		result.AccountReference != selectedPreview.AccountReference || len(result.Evidence) != 1 ||
		result.Evidence[0].SourceSHA256 != sourceSHA || result.Evidence[0].Quote != quote {
		t.Fatalf("saved source-to-result review = %+v, %v; want exact citation and verified receipt", result, err)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.SourceScopeProofReceiptsChecked != 1 ||
		verification.ApprovalsChecked != 1 || verification.ReceiptsChecked != 1 ||
		verification.TerminalAttemptsWithoutReceipts != 0 {
		t.Fatalf("classified source, approval, and result chain = %+v, %v; want one proof, approval, and receipt", verification, err)
	}
	if _, err := ledger.dispatchDraft(ctx, client, approval.ApprovalID, approval.Nonce, accountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("replay consumed exact approval = %v; want denial before another create", err)
	}
	mu.Lock()
	gotRoutes := append([]string(nil), routes...)
	gotCreates := createCalls
	mu.Unlock()
	wantRoutes := []string{
		"POST " + paypalTokenPath, "POST " + paypalInvoicesPath,
		"POST " + paypalTokenPath, "POST " + paypalSearchInvoicesPath,
		"GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001",
	}
	if !reflect.DeepEqual(gotRoutes, wantRoutes) || gotCreates != 1 {
		t.Fatalf("fake provider routes/create count = %v/%d; want exactly one DRAFT create then read-only recovery %v", gotRoutes, gotCreates, wantRoutes)
	}
}

type selectedAccountDraftCreator struct {
	client          *paypalClient
	expectedAccount string
	createCalls     int
}

func (creator *selectedAccountDraftCreator) createDraftPayload(ctx context.Context, draft frozenDraftDispatch) (paypalInvoice, error) {
	creator.createCalls++
	if draft.AccountReference != creator.expectedAccount {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	return creator.client.createDraftPayload(ctx, draft)
}

func (creator *selectedAccountDraftCreator) showInvoice(ctx context.Context, invoiceID string) (paypalInvoice, error) {
	return creator.client.showInvoice(ctx, invoiceID)
}
