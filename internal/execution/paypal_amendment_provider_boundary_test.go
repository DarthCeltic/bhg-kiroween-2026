package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDispatchAfterLinkedAmendmentMakesNoProviderRequests(t *testing.T) {
	ctx := context.Background()
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	source, successor := syntheticDraftAmendmentFixture()
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, source, []SyntheticSessionAssertion{successor}, "extracted", true); err != nil {
		t.Fatalf("ImportSyntheticSessionSourceWithAssertions(linked amendment): %v", err)
	}
	assertStaleDraftApprovalRevoked(t, ledger, reserved.OperationID, approval.ApprovalID, "supersession")
	readiness, err := ledger.ReadExactActionApprovalReadiness(ctx, reserved.OperationID)
	if err != nil || readiness.Status != "stale" || readiness.Current || readiness.ApprovalID != approval.ApprovalID || readiness.ProviderWritesEnabled {
		t.Fatalf("ReadExactActionApprovalReadiness(after amendment) = %+v, %v; want exact approval stale before dispatch", readiness, err)
	}

	var mu sync.Mutex
	var routes []string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		mu.Lock()
		routes = append(routes, request.Method+" "+request.URL.Path)
		mu.Unlock()
		http.Error(writer, "unexpected provider request after stale approval", http.StatusInternalServerError)
	}))
	defer server.Close()

	assessor := &countingPayPalQualificationAssessor{assessment: PayPalQualificationEvidenceAssessment{
		Status: paypalQualificationEvidenceUnknown, Reason: "synthetic qualification blocker",
	}}
	client := &paypalClient{
		clientID: "synthetic-client", clientSecret: "synthetic-secret", baseURL: server.URL,
		httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true,
		requireQualificationEvidence: true, qualificationEvidence: assessor,
	}
	if _, err := ledger.dispatchDraft(ctx, client, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatchDraft(after linked amendment) error = %v, want ErrApprovalRejected", err)
	}
	mu.Lock()
	gotRoutes := append([]string(nil), routes...)
	mu.Unlock()
	if len(gotRoutes) != 0 {
		t.Fatalf("provider requests after linked amendment invalidated approval = %v, want none", gotRoutes)
	}
	if assessor.calls != 0 {
		t.Fatalf("qualification checks after stale amendment refusal = %d, want zero so the specific amendment refusal stays first", assessor.calls)
	}

	var attempts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count attempts after stale-amendment dispatch rejection: %v", err)
	}
	if attempts != 0 {
		t.Fatalf("attempt rows after stale-amendment dispatch rejection = %d, want 0", attempts)
	}
	var decisions, consumptions int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM dispatch_decisions WHERE operation_id=?`, reserved.OperationID).Scan(&decisions); err != nil {
		t.Fatalf("count dispatch decisions after stale-amendment rejection: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, approval.ApprovalID).Scan(&consumptions); err != nil {
		t.Fatalf("count approval consumptions after stale-amendment rejection: %v", err)
	}
	if decisions != 0 || consumptions != 0 {
		t.Fatalf("dispatch decisions/approval consumptions after stale-amendment rejection = %d/%d, want 0/0", decisions, consumptions)
	}
}

type qualifiedRecordingDraftCreator struct{ *recordingDraftCreator }

func (*qualifiedRecordingDraftCreator) checkDraftQualificationEvidence(_ context.Context, accountReference, operationID, payloadSHA256 string) error {
	if accountReference != payPalOperationAccountReference("paypal-sandbox:synthetic-merchant") {
		return ErrDraftNotReady
	}
	if !operationIDPattern.MatchString(operationID) || !isSHA256Hex(payloadSHA256) {
		return ErrDraftNotReady
	}
	return nil
}

func TestApproveAndCreateCommitsExactOwnerProofAndAttemptBeforeOneFakeCreate(t *testing.T) {
	ctx := context.Background()
	ledger := seedSyntheticExecutionLedger(t, "", "")
	input := testDraftInput()
	reserved, err := ledger.reserveDraft(ctx, draftReservation{
		Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve synthetic exact draft: %v", err)
	}
	proof, err := syntheticDraftOwnerProof(ctx, ledger, reserved.OperationID)
	if err != nil {
		t.Fatalf("mint test-only exact owner proof: %v", err)
	}
	if err := seedSyntheticDispatchGateFixtures(ctx, ledger.db, reserved.OperationID); err != nil {
		t.Fatalf("seed synthetic-only six-gate receipts: %v", err)
	}
	creator := &qualifiedRecordingDraftCreator{&recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}}
	_, approvalID, err := ledger.approveAndDispatchDraftWithVerifiedOwnerAction(ctx, creator, reserved.OperationID,
		time.Now().UTC().Add(5*time.Minute), proof, syntheticDraftApprovalBindingValidator, reserved.AccountIdentity)
	if err != nil {
		t.Fatalf("atomic synthetic approve-and-create: %v", err)
	}
	if approvalID == "" || creator.calls != 1 || creator.readbackCalls != 1 || !creator.sawCommittedEntry {
		t.Fatalf("combined route receipt/calls/entry = %q/%d/%d/%t; want one exact approval, one fake create, exact readback, and committed may_have_sent before transport", approvalID, creator.calls, creator.readbackCalls, creator.sawCommittedEntry)
	}
	var status, nonceSHA256 string
	if err := ledger.db.QueryRowContext(ctx, `SELECT operation.execution_status, approval.nonce_sha256
		FROM operations AS operation JOIN approvals AS approval ON approval.operation_id=operation.operation_id
		WHERE approval.approval_id=?`, approvalID).Scan(&status, &nonceSHA256); err != nil || status != "verified" || !isSHA256Hex(nonceSHA256) {
		t.Fatalf("persisted combined outcome/hash-only nonce = %q/%q, %v; want verified and only a SHA-256 nonce digest", status, nonceSHA256, err)
	}
}

// TestSyntheticV1FourHundredApprovalIsRefusedBeforeTransportAfterV2NinetyRateAmendment
// binds an approved USD 400 V1 invoice (four hours at USD 100/hour) to its
// exact V1 source, then accepts a V2 amendment to USD 90/hour (USD 360 for the
// same four hours). The old one-use approval must be stale before any fake
// PayPal HTTP request. A corrected USD 360 operation receives a new exact
// approval and only its own operation-bound synthetic gate receipts. All
// owner proofs, gate receipts, and transport are synthetic; this does not
// qualify the live PayPal gates.
func TestSyntheticV1FourHundredApprovalIsRefusedBeforeTransportAfterV2NinetyRateAmendment(t *testing.T) {
	ctx := context.Background()
	ledger := seedSyntheticExecutionLedger(t, "", "")

	const projectID = "project_rate_amendment_f06"
	const agreementID = "agreement_rate_amendment_f06"
	const originalAssertionID = "ast_rate_v1_f06"
	originalText := []byte("Synthetic V1 agreement: USD 100.00 per hour; this invoice covers four hours for USD 400.00.")
	originalDigest := sha256.Sum256(originalText)
	originalSHA := hex.EncodeToString(originalDigest[:])
	now := time.Now().UTC().Format(time.RFC3339Nano)
	originalSource := SyntheticSessionSource{
		SourceID: "src_rate_v1_f06", Filename: "synthetic-rate-v1.txt", ContentType: "text/plain; charset=utf-8",
		Content: originalText, ByteLength: len(originalText), SHA256: originalSHA,
		ProjectID: projectID, AgreementID: agreementID, CreatedAt: now,
	}
	originalAssertion := SyntheticSessionAssertion{
		AssertionID: originalAssertionID, Version: 1, ProjectID: projectID, AgreementID: agreementID,
		Predicate: "Hourly rate", Value: "100 USD per hour", ValidFrom: "2026-11-01",
		OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_rate_v1_f06", SpanStartByte: 0,
		SpanEndByte: len(originalText), SpanQuote: string(originalText), SpanCreatedAt: now,
		SourceID: originalSource.SourceID, SourceSHA256: originalSHA, RecordedAt: now,
	}
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, originalSource,
		[]SyntheticSessionAssertion{originalAssertion}, "extracted", true); err != nil {
		t.Fatalf("import synthetic V1 rate evidence: %v", err)
	}

	input := testDraftInput()
	operationID, err := newExecutionID("op")
	if err != nil {
		t.Fatalf("allocate synthetic V1 operation ID: %v", err)
	}
	input.OperationID = operationID
	input.InvoiceDate = "2026-11-02"
	input.Items[0].Name = "Four consulting hours at the V1 rate"
	input.Items[0].Description = "4 hours x USD 100.00/hour"
	input.Items[0].Quantity = 4
	input.Items[0].UnitAmountMinor = 10_000
	totalMinor, err := draftTotalMinor(input.Items)
	if err != nil || totalMinor != 40_000 {
		t.Fatalf("synthetic V1 total = %d minor units, %v; want USD 400.00", totalMinor, err)
	}
	reserved, err := ledger.reserveDraft(ctx, draftReservation{
		Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: originalAssertionID, Version: 1}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve exact synthetic V1 USD 400 draft: %v", err)
	}
	var storedTotal int64
	if err := ledger.db.QueryRowContext(ctx, `SELECT total_minor FROM operations WHERE operation_id=?`, reserved.OperationID).Scan(&storedTotal); err != nil || storedTotal != 40_000 {
		t.Fatalf("stored V1 total = %d minor units, %v; want USD 400.00", storedTotal, err)
	}
	proof, err := syntheticDraftOwnerProof(ctx, ledger, reserved.OperationID)
	if err != nil {
		t.Fatalf("create test-only exact V1 owner proof: %v", err)
	}
	approval, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, reserved.OperationID,
		time.Now().UTC().Add(5*time.Minute), proof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("approve exact synthetic V1 USD 400 draft: %v", err)
	}
	if err := seedSyntheticDispatchGateFixtures(ctx, ledger.db, reserved.OperationID); err != nil {
		t.Fatalf("seed synthetic-only gate receipts: %v", err)
	}

	mileageText := []byte("Synthetic mileage schedule: reimburse one business trip at USD 25.00 per trip.")
	mileageDigest := sha256.Sum256(mileageText)
	mileageSHA := hex.EncodeToString(mileageDigest[:])
	mileageSource := SyntheticSessionSource{
		SourceID: "src_rate_v1_mileage_f06", Filename: "synthetic-mileage-v1.txt", ContentType: "text/plain; charset=utf-8",
		Content: mileageText, ByteLength: len(mileageText), SHA256: mileageSHA,
		ProjectID: projectID, AgreementID: agreementID, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	mileageAssertion := SyntheticSessionAssertion{
		AssertionID: "ast_rate_v1_mileage_f06", Version: 1, ProjectID: projectID, AgreementID: agreementID,
		Predicate: "Mileage reimbursement", Value: "25 USD per trip", ValidFrom: "2026-11-01",
		OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_rate_v1_mileage_f06", SpanStartByte: 0,
		SpanEndByte: len(mileageText), SpanQuote: string(mileageText), SpanCreatedAt: mileageSource.CreatedAt,
		SourceID: mileageSource.SourceID, SourceSHA256: mileageSHA, RecordedAt: mileageSource.CreatedAt,
	}
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, mileageSource,
		[]SyntheticSessionAssertion{mileageAssertion}, "extracted", true); err != nil {
		t.Fatalf("import unrelated synthetic mileage assertion: %v", err)
	}
	mileageInput := testDraftInput()
	mileageOperationID, err := newExecutionID("op")
	if err != nil {
		t.Fatalf("allocate synthetic mileage operation ID: %v", err)
	}
	mileageInput.OperationID = mileageOperationID
	mileageInput.Items[0].Name = "Synthetic mileage reimbursement"
	mileageInput.Items[0].Description = "one business trip at USD 25.00"
	mileageInput.Items[0].Quantity = 1
	mileageInput.Items[0].UnitAmountMinor = 2_500
	mileage, err := ledger.reserveDraft(ctx, draftReservation{
		Input: mileageInput, AccountIdentity: reserved.AccountIdentity, PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: mileageAssertion.AssertionID, Version: mileageAssertion.Version}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve separate synthetic mileage draft: %v", err)
	}
	mileageProof, err := syntheticDraftOwnerProof(ctx, ledger, mileage.OperationID)
	if err != nil {
		t.Fatalf("create synthetic mileage exact-action proof: %v", err)
	}
	mileageApproval, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, mileage.OperationID,
		time.Now().UTC().Add(5*time.Minute), mileageProof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("approve separate synthetic mileage draft: %v", err)
	}
	if err := seedSyntheticDispatchGateFixtures(ctx, ledger.db, mileage.OperationID); err != nil {
		t.Fatalf("seed synthetic mileage gate receipts: %v", err)
	}

	amendmentText := []byte("Synthetic V2 amendment effective 2026-11-01: USD 90.00 per hour; four hours now total USD 360.00.")
	amendmentDigest := sha256.Sum256(amendmentText)
	amendmentSHA := hex.EncodeToString(amendmentDigest[:])
	amendmentSource := SyntheticSessionSource{
		SourceID: "src_rate_v2_f06", Filename: "synthetic-rate-v2-amendment.txt", ContentType: "text/plain; charset=utf-8",
		Content: amendmentText, ByteLength: len(amendmentText), SHA256: amendmentSHA,
		ProjectID: projectID, AgreementID: agreementID, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	amendment := SyntheticSessionAssertion{
		AssertionID: "ast_rate_v2_f06", Version: 2, ProjectID: projectID, AgreementID: agreementID,
		Predicate: "Hourly rate", Value: "90 USD per hour", ValidFrom: "2026-11-01",
		SupersedesAssertionID: originalAssertionID, OwnerValidation: "accepted_by_owner",
		EvidenceSpanID: "spn_rate_v2_f06", SpanStartByte: 0, SpanEndByte: len(amendmentText),
		SpanQuote: string(amendmentText), SpanCreatedAt: amendmentSource.CreatedAt,
		SourceID: amendmentSource.SourceID, SourceSHA256: amendmentSHA, RecordedAt: amendmentSource.CreatedAt,
	}
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, amendmentSource,
		[]SyntheticSessionAssertion{amendment}, "extracted", true); err != nil {
		t.Fatalf("accept synthetic V2 USD 90/hour amendment: %v", err)
	}
	assertStaleDraftApprovalRevoked(t, ledger, reserved.OperationID, approval.ApprovalID, "supersession")
	var staleExactReceiptID, staleExactApprovalFingerprint string
	if err := ledger.db.QueryRowContext(ctx, `SELECT gate_receipt_id, evidence_receipt_sha256
		FROM dispatch_gate_receipts WHERE operation_id=? AND gate_code=? ORDER BY history_sequence DESC LIMIT 1`,
		reserved.OperationID, gateExactActionApproved).Scan(&staleExactReceiptID, &staleExactApprovalFingerprint); err != nil {
		t.Fatalf("read revoked synthetic V1 exact-action receipt: %v", err)
	}
	oldApprovalFingerprint := sha256.Sum256([]byte(approval.ApprovalID))
	var staleReceiptRevocations int
	if err := ledger.db.QueryRowContext(ctx, `SELECT count(*) FROM dispatch_gate_receipt_revocations
		WHERE gate_receipt_id=? AND reason='stale_approval'`, staleExactReceiptID).Scan(&staleReceiptRevocations); err != nil {
		t.Fatalf("read V1 exact-action receipt revocation: %v", err)
	}
	if staleExactApprovalFingerprint != hex.EncodeToString(oldApprovalFingerprint[:]) || staleReceiptRevocations != 1 {
		t.Fatalf("V1 exact-action receipt approval fingerprint/revocations = %s/%d; want the USD 400 approval fingerprint and one stale revocation", staleExactApprovalFingerprint, staleReceiptRevocations)
	}
	oldOperationTx, err := ledger.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin stale V1 receipt consumption check: %v", err)
	}
	oldOperation, err := loadOperation(ctx, oldOperationTx, reserved.OperationID)
	if err != nil {
		_ = oldOperationTx.Rollback()
		t.Fatalf("reload blocked synthetic V1 operation: %v", err)
	}
	if _, err := loadCurrentDispatchGateReceiptsTx(ctx, oldOperationTx, oldOperation, approval.ApprovalID); !errors.Is(err, ErrDraftNotReady) {
		_ = oldOperationTx.Rollback()
		t.Fatalf("loadCurrentDispatchGateReceiptsTx(stale USD 400 approval) error = %v; want revoked exact-action receipt refusal", err)
	}
	_ = oldOperationTx.Rollback()
	readiness, err := ledger.ReadExactActionApprovalReadiness(ctx, reserved.OperationID)
	if err != nil || readiness.Status != "stale" || readiness.Current || readiness.ApprovalID != approval.ApprovalID ||
		readiness.ProviderWritesEnabled || len(readiness.Blockers) != 1 ||
		!strings.Contains(strings.ToLower(readiness.Blockers[0]), "supersed") {
		t.Fatalf("V1 USD 400 approval after accepted V2 amendment = %+v, %v; want stale exact approval", readiness, err)
	}
	readinessByID, err := ledger.ReadExactActionApprovalReadinessByID(ctx, approval.ApprovalID)
	if err != nil || readinessByID.ApprovalID != approval.ApprovalID || readinessByID.Status != "stale" || readinessByID.Current ||
		len(readinessByID.Blockers) != 1 || !strings.Contains(strings.ToLower(readinessByID.Blockers[0]), "supersed") {
		t.Fatalf("approval-ID currentness precheck for stale USD 400 = %+v, %v; want the specific supersession blocker before any transport", readinessByID, err)
	}
	mileageReadiness, err := ledger.ReadExactActionApprovalReadiness(ctx, mileage.OperationID)
	if err != nil || mileageReadiness.Status != "current" || !mileageReadiness.Current || mileageReadiness.ApprovalID != mileageApproval.ApprovalID || mileageReadiness.ProviderWritesEnabled {
		t.Fatalf("unrelated mileage approval after rate amendment = %+v, %v; want the same approval current", mileageReadiness, err)
	}
	mileageTx, err := ledger.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin unrelated mileage gate receipt check: %v", err)
	}
	mileageOperation, err := loadOperation(ctx, mileageTx, mileage.OperationID)
	if err != nil {
		_ = mileageTx.Rollback()
		t.Fatalf("load unrelated mileage operation: %v", err)
	}
	mileageReceipts, err := loadCurrentDispatchGateReceiptsTx(ctx, mileageTx, mileageOperation, mileageApproval.ApprovalID)
	_ = mileageTx.Rollback()
	if err != nil || len(mileageReceipts) != len(requiredDispatchGates) {
		t.Fatalf("unrelated mileage current receipts = %d, %v; want all six receipts still current", len(mileageReceipts), err)
	}

	var mu sync.Mutex
	var routes []string
	var expectedCreatePayload []byte
	var expectedRequestID string
	var readbackBody []byte
	const providerInvoiceID = "INV2-SYNTHETIC-USD360"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		mu.Lock()
		routes = append(routes, request.Method+" "+request.URL.Path)
		mu.Unlock()

		switch {
		case request.Method == http.MethodPost && request.URL.Path == paypalTokenPath:
			writer.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(writer, `{"access_token":"synthetic-access-token","token_type":"Bearer","expires_in":3600,"scope":"https://uri.paypal.com/services/invoicing/invoices/readwrite https://uri.paypal.com/services/invoicing/invoices/read","app_id":"APP-SYNTHETIC"}`)
		case request.Method == http.MethodPost && request.URL.Path == paypalInvoicesPath:
			body, err := io.ReadAll(request.Body)
			if err != nil {
				t.Errorf("read synthetic draft POST body: %v", err)
				http.Error(writer, "bad synthetic request", http.StatusBadRequest)
				return
			}
			if len(expectedCreatePayload) == 0 || string(body) != string(expectedCreatePayload) {
				t.Errorf("Sandbox Create payload = %s, want the exact fresh USD 360 approval payload", body)
			}
			if expectedRequestID == "" || request.Header.Get("PayPal-Request-Id") != expectedRequestID {
				t.Errorf("Sandbox Create request ID = %q, want corrected operation %q", request.Header.Get("PayPal-Request-Id"), expectedRequestID)
			}
			var draft paypalDraftPayload
			if err := json.Unmarshal(body, &draft); err != nil {
				t.Errorf("decode synthetic USD 360 draft POST: %v", err)
				http.Error(writer, "bad synthetic request", http.StatusBadRequest)
				return
			}
			responseFields := make(map[string]json.RawMessage)
			if err := json.Unmarshal(body, &responseFields); err != nil {
				t.Errorf("decode synthetic draft response fields: %v", err)
				http.Error(writer, "bad synthetic request", http.StatusBadRequest)
				return
			}
			responseFields["id"], _ = json.Marshal(providerInvoiceID)
			responseFields["status"], _ = json.Marshal("DRAFT")
			responseFields["amount"], _ = json.Marshal(paypalMoney{CurrencyCode: draft.Detail.CurrencyCode, Value: "360.00"})
			readbackBody, err = json.Marshal(responseFields)
			if err != nil {
				t.Errorf("marshal synthetic USD 360 response: %v", err)
				http.Error(writer, "bad synthetic response", http.StatusInternalServerError)
				return
			}
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(http.StatusCreated)
			_, _ = writer.Write(readbackBody)
		case request.Method == http.MethodGet && request.URL.Path == paypalInvoicesPath+"/"+providerInvoiceID:
			if len(readbackBody) == 0 {
				t.Error("synthetic exact GET occurred before a draft response was recorded")
				http.Error(writer, "missing synthetic draft", http.StatusNotFound)
				return
			}
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write(readbackBody)
		default:
			t.Errorf("unexpected synthetic Sandbox route %s %s", request.Method, request.URL.Path)
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	client := &paypalClient{
		clientID: "synthetic-client", clientSecret: "synthetic-secret", baseURL: server.URL,
		httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true,
	}
	if _, err := ledger.dispatchDraft(ctx, client, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatch old V1 USD 400 approval after V2 amendment = %v; want rejection before fake transport", err)
	}
	mu.Lock()
	gotRoutes := append([]string(nil), routes...)
	mu.Unlock()
	if len(gotRoutes) != 0 {
		t.Fatalf("fake PayPal routes after stale V1 approval = %v; want zero OAuth/create/read calls", gotRoutes)
	}
	assertStaleDraftApprovalRevoked(t, ledger, reserved.OperationID, approval.ApprovalID, "supersession")

	correctedInput := input
	correctedOperationID, err := newExecutionID("op")
	if err != nil {
		t.Fatalf("allocate corrected synthetic V2 operation ID: %v", err)
	}
	correctedInput.OperationID = correctedOperationID
	correctedInput.Items = append([]paypalDraftItem(nil), input.Items...)
	correctedInput.Items[0].Name = "Four consulting hours at the amended V2 rate"
	correctedInput.Items[0].Description = "4 hours x USD 90.00/hour"
	correctedInput.Items[0].UnitAmountMinor = 9_000
	correctedTotalMinor, err := draftTotalMinor(correctedInput.Items)
	if err != nil || correctedTotalMinor != 36_000 {
		t.Fatalf("synthetic corrected V2 total = %d minor units, %v; want USD 360.00", correctedTotalMinor, err)
	}
	corrected, err := ledger.reserveDraft(ctx, draftReservation{
		Input: correctedInput, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_rate_v2_f06", Version: 2}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve corrected synthetic USD 360 V2 draft: %v", err)
	}
	if corrected.PayloadSHA256 == reserved.PayloadSHA256 || corrected.EvidenceSHA256 == reserved.EvidenceSHA256 {
		t.Fatalf("corrected V2 payload/evidence digests match the stale V1 draft: payload=%t evidence=%t; want both changed",
			corrected.PayloadSHA256 == reserved.PayloadSHA256, corrected.EvidenceSHA256 == reserved.EvidenceSHA256)
	}
	var correctedStoredTotal int64
	if err := ledger.db.QueryRowContext(ctx, `SELECT total_minor FROM operations WHERE operation_id=?`, corrected.OperationID).Scan(&correctedStoredTotal); err != nil || correctedStoredTotal != 36_000 {
		t.Fatalf("stored corrected V2 total = %d minor units, %v; want USD 360.00", correctedStoredTotal, err)
	}
	beforeFreshApproval, err := ledger.ReadExactActionApprovalReadiness(ctx, corrected.OperationID)
	if err != nil || beforeFreshApproval.Current || beforeFreshApproval.ApprovalID != "" || beforeFreshApproval.ProviderWritesEnabled {
		t.Fatalf("corrected V2 draft before fresh approval = %+v, %v; want no current approval", beforeFreshApproval, err)
	}
	if _, err := ledger.dispatchDraft(ctx, client, approval.ApprovalID, approval.Nonce, corrected.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatch corrected USD 360 draft with stale V1 approval = %v, want ErrApprovalRejected before transport", err)
	}
	mu.Lock()
	requestsBeforeFreshApproval := append([]string(nil), routes...)
	mu.Unlock()
	if len(requestsBeforeFreshApproval) != 0 {
		t.Fatalf("Sandbox requests before fresh corrected-draft approval = %v, want none", requestsBeforeFreshApproval)
	}
	correctedProof, err := syntheticDraftOwnerProof(ctx, ledger, corrected.OperationID)
	if err != nil {
		t.Fatalf("create new synthetic owner proof for corrected V2 terms: %v", err)
	}
	if err := seedSyntheticDispatchGateFixtures(ctx, ledger.db, corrected.OperationID); err != nil {
		t.Fatalf("seed only corrected-operation synthetic gate fixtures: %v", err)
	}
	correctedTx, err := ledger.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin corrected V2 gate receipt binding check: %v", err)
	}
	correctedOperation, err := loadOperation(ctx, correctedTx, corrected.OperationID)
	if err != nil {
		_ = correctedTx.Rollback()
		t.Fatalf("load corrected V2 operation: %v", err)
	}
	wantPreApprovalGateCodes := map[string]struct{}{
		gateAdapterQualified:   {},
		gateProviderPermission: {},
		gateUserCapability:     {},
	}
	rows, err := correctedTx.QueryContext(ctx, `SELECT gate_code, outcome FROM dispatch_gate_receipts WHERE operation_id=? ORDER BY gate_code`, corrected.OperationID)
	if err != nil {
		_ = correctedTx.Rollback()
		t.Fatalf("query corrected V2 pre-approval gate receipts: %v", err)
	}
	gotPreApprovalGateCodes := make(map[string]struct{}, len(wantPreApprovalGateCodes))
	for rows.Next() {
		var gateCode, outcome string
		if err := rows.Scan(&gateCode, &outcome); err != nil {
			_ = rows.Close()
			_ = correctedTx.Rollback()
			t.Fatalf("scan corrected V2 pre-approval gate receipt: %v", err)
		}
		if _, expected := wantPreApprovalGateCodes[gateCode]; !expected || outcome != string(DispatchGateEvaluationQualified) {
			_ = rows.Close()
			_ = correctedTx.Rollback()
			t.Fatalf("corrected V2 pre-approval gate receipt = %q/%q; want one of the three external prerequisite receipts", gateCode, outcome)
		}
		if _, duplicate := gotPreApprovalGateCodes[gateCode]; duplicate {
			_ = rows.Close()
			_ = correctedTx.Rollback()
			t.Fatalf("corrected V2 pre-approval gate receipt code %q appears more than once", gateCode)
		}
		gotPreApprovalGateCodes[gateCode] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		_ = correctedTx.Rollback()
		t.Fatalf("read corrected V2 pre-approval gate receipts: %v", err)
	}
	if err := rows.Close(); err != nil {
		_ = correctedTx.Rollback()
		t.Fatalf("close corrected V2 pre-approval gate receipts: %v", err)
	}
	if len(gotPreApprovalGateCodes) != len(wantPreApprovalGateCodes) {
		_ = correctedTx.Rollback()
		t.Fatalf("corrected V2 pre-approval gate receipt codes = %v, want exactly the three external prerequisite codes %v", gotPreApprovalGateCodes, wantPreApprovalGateCodes)
	}
	var exactActionReceiptCount int
	if err := correctedTx.QueryRowContext(ctx, `SELECT count(*) FROM dispatch_gate_receipts WHERE operation_id=? AND gate_code=?`,
		corrected.OperationID, gateExactActionApproved).Scan(&exactActionReceiptCount); err != nil {
		_ = correctedTx.Rollback()
		t.Fatalf("count corrected V2 pre-approval exact-action receipts: %v", err)
	}
	if exactActionReceiptCount != 0 {
		_ = correctedTx.Rollback()
		t.Fatalf("corrected V2 pre-approval exact-action receipt count = %d, want zero before fresh owner approval", exactActionReceiptCount)
	}
	_ = correctedTx.Rollback()

	expectedCreatePayload = append([]byte(nil), corrected.Payload...)
	expectedRequestID = corrected.OperationID
	createdInvoice, correctedApprovalID, err := ledger.approveAndDispatchDraftWithVerifiedOwnerAction(ctx, client,
		corrected.OperationID, time.Now().UTC().Add(5*time.Minute), correctedProof,
		syntheticDraftApprovalBindingValidator, corrected.AccountIdentity)
	if err != nil {
		t.Fatalf("atomic fresh-approval and corrected USD 360 Create through synthetic Sandbox boundary: %v", err)
	}
	if correctedApprovalID == "" || correctedApprovalID == approval.ApprovalID {
		t.Fatalf("corrected V2 approval ID = %q; want a fresh approval distinct from stale USD 400 %q", correctedApprovalID, approval.ApprovalID)
	}
	correctedTx, err = ledger.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin corrected V2 post-create receipt check: %v", err)
	}
	correctedOperation, err = loadOperation(ctx, correctedTx, corrected.OperationID)
	if err != nil {
		_ = correctedTx.Rollback()
		t.Fatalf("reload corrected V2 operation after fake create: %v", err)
	}
	correctedGateReceipts, err := loadCurrentDispatchGateReceiptsTx(ctx, correctedTx, correctedOperation, correctedApprovalID)
	_ = correctedTx.Rollback()
	if err != nil || len(correctedGateReceipts) != len(requiredDispatchGates) {
		t.Fatalf("corrected V2 post-create operation-bound receipts = %d, %v; want all six bound to the fresh approval", len(correctedGateReceipts), err)
	}
	var correctedExactReceiptFingerprint string
	if err := ledger.db.QueryRowContext(ctx, `SELECT evidence_receipt_sha256 FROM dispatch_gate_receipts
		WHERE operation_id=? AND gate_code=? ORDER BY history_sequence DESC LIMIT 1`,
		corrected.OperationID, gateExactActionApproved).Scan(&correctedExactReceiptFingerprint); err != nil {
		t.Fatalf("read corrected V2 exact-action receipt fingerprint: %v", err)
	}
	correctedApprovalFingerprint := sha256.Sum256([]byte(correctedApprovalID))
	if correctedExactReceiptFingerprint != hex.EncodeToString(correctedApprovalFingerprint[:]) || correctedExactReceiptFingerprint == hex.EncodeToString(oldApprovalFingerprint[:]) {
		t.Fatalf("corrected V2 exact-action receipt fingerprint = %s; want fresh approval %s and not stale USD 400 approval %s", correctedExactReceiptFingerprint, correctedApprovalID, approval.ApprovalID)
	}
	if createdInvoice.ID != providerInvoiceID || createdInvoice.Status != "DRAFT" || createdInvoice.Amount.Value != "360.00" || createdInvoice.Amount.CurrencyCode != "USD" {
		t.Fatalf("synthetic corrected provider readback = ID %q status %q amount %s %s; want %s DRAFT USD 360.00", createdInvoice.ID, createdInvoice.Status, createdInvoice.Amount.CurrencyCode, createdInvoice.Amount.Value, providerInvoiceID)
	}
	mu.Lock()
	gotRoutes = append([]string(nil), routes...)
	mu.Unlock()
	wantRoutes := []string{"POST " + paypalTokenPath, "POST " + paypalInvoicesPath, "GET " + paypalInvoicesPath + "/" + providerInvoiceID}
	if len(gotRoutes) != len(wantRoutes) {
		t.Fatalf("corrected USD 360 Sandbox routes = %v, want exactly %v", gotRoutes, wantRoutes)
	}
	for index, route := range wantRoutes {
		if gotRoutes[index] != route {
			t.Fatalf("corrected USD 360 Sandbox route[%d] = %q, want %q", index, gotRoutes[index], route)
		}
	}
	var attemptStatus, operationStatus string
	if err := ledger.db.QueryRowContext(ctx, `SELECT status FROM execution_attempts WHERE operation_id=?`, corrected.OperationID).Scan(&attemptStatus); err != nil {
		t.Fatalf("read corrected USD 360 attempt status: %v", err)
	}
	if err := ledger.db.QueryRowContext(ctx, `SELECT execution_status FROM operations WHERE operation_id=?`, corrected.OperationID).Scan(&operationStatus); err != nil {
		t.Fatalf("read corrected USD 360 operation status: %v", err)
	}
	if attemptStatus != "verified" || operationStatus != "verified" {
		t.Fatalf("corrected USD 360 synthetic status = attempt %q operation %q; want verified/verified", attemptStatus, operationStatus)
	}
}
