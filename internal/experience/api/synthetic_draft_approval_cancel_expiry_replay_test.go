//go:build bhg_synthetic_integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

// This exercises the exact synthetic draft-approval API with an in-memory
// challenge store, ordinary SQLite execution-ledger fixture, and synthetic
// assertion adapter. It is not physical owner presence, Windows Hello
// qualification, SQLCipher/product-store recovery, or provider execution.
func TestSyntheticDraftApprovalCancelExpiryAndReplayFailClosed(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	markerRoot := filepath.Join(root, "runtime-marker")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create isolated runtime-marker root: %v", err)
	}
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRoot(filepath.Join(root, "database", "execution.db"), markerRoot)
	if err != nil {
		t.Fatalf("open synthetic execution ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	handler := newSyntheticSourceToResultHandler(evidence.NewStore(), ledger)
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatalf("synthetic handler type = %T; want closeable test handler", handler)
	}
	t.Cleanup(closeable.Close)
	identity := &countingSyntheticDraftApprovalIdentity{
		syntheticSourceToResultIdentity: &syntheticSourceToResultIdentity{ledger: ledger},
	}
	closeable.api.paypalIdentity = identity

	const projectID = "project-approval-challenge"
	const agreementID = "agreement-approval-challenge"
	contractText := "Synthetic agreement: USD 75.25 per hour for two service hours."
	source := importWorkflowSource(t, handler, "synthetic-approval-challenge.txt", projectID, agreementID, contractText)
	span := createWorkflowSpan(t, handler, source.ID, len(contractText))
	assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: projectID, AgreementID: agreementID,
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if imported := syncWorkflowSource(t, handler, source.ID, "pending"); imported.Source.SourceID != source.ID {
		t.Fatalf("import pending synthetic source into execution ledger = %+v; want exact source", imported)
	}
	if classified := classifyWorkflowSource(t, handler, source.ID, assertion); classified.SourceID != source.ID {
		t.Fatalf("classify synthetic agreement source = %+v; want exact source", classified)
	}
	if extracted := completeWorkflowSourceExtraction(t, handler, source.ID); extracted.ExtractionState != "extracted" {
		t.Fatalf("complete synthetic source extraction = %+v; want extracted", extracted)
	}
	if linked := syncWorkflowSource(t, handler, source.ID, "extracted"); linked.AssertionVersionsLinked != 1 {
		t.Fatalf("link exact source/assertion before draft preview = %+v; want one link", linked)
	}
	draft := validPreviewRequest(assertion)
	draft.InvoiceDate = "2026-11-15"
	preview := previewWorkflowDraft(t, handler, draft)
	if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 || preview.Preview.CandidateOperationID == "" {
		t.Fatalf("source-backed synthetic draft preview = %+v; want unblocked exact operation", preview)
	}
	draft.OperationID = preview.Preview.CandidateOperationID
	reserve := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}))
	if reserve.Code != http.StatusCreated {
		t.Fatalf("reserve synthetic approval-test draft = %d %s; want 201", reserve.Code, reserve.Body.String())
	}
	reviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if reviewResponse.Code != http.StatusOK {
		t.Fatalf("load synthetic approval-test draft review = %d %s; want 200", reviewResponse.Code, reviewResponse.Body.String())
	}

	ceremony := &controlledSyntheticDraftApprovalCeremony{
		challenges: authority.NewOwnerChallengeStore(), lifetime: 2 * time.Minute,
	}
	closeable.api.ownerVerification = ceremony
	approvalPath := "/api/v1/execution/operations/" + draft.OperationID + "/approval"

	cancelled := beginSyntheticDraftApprovalForBoundaryTest(t, handler, approvalPath)
	cancelResponse := apiJSON(t, handler, http.MethodPost, approvalPath+"/cancel", mustMarshalWorkflowJSON(t, map[string]string{
		"ceremony_id": cancelled.CeremonyID,
	}))
	if cancelResponse.Code != http.StatusNoContent || ceremony.cancelCalls != 1 {
		t.Fatalf("cancel exact draft challenge = %d/%d %s; want 204 and one cancellation", cancelResponse.Code, ceremony.cancelCalls, cancelResponse.Body.String())
	}
	assertDraftChallengeRejected(t, handler, approvalPath, cancelled.CeremonyID)
	assertDraftChallengeRejected(t, handler, approvalPath, cancelled.CeremonyID) // same canceled challenge cannot replay

	ceremony.lifetime = 250 * time.Millisecond
	expired := beginSyntheticDraftApprovalForBoundaryTest(t, handler, approvalPath)
	if !time.Now().After(expired.ExpiresAt) {
		time.Sleep(time.Until(expired.ExpiresAt) + time.Millisecond)
	}
	if !time.Now().After(expired.ExpiresAt) {
		t.Fatalf("test challenge expiry %s has not elapsed", expired.ExpiresAt)
	}
	assertDraftChallengeRejected(t, handler, approvalPath, expired.CeremonyID)
	assertDraftChallengeRejected(t, handler, approvalPath, expired.CeremonyID) // expired challenge remains unusable on replay

	if ceremony.completeCalls != 4 || identity.approvalCalls != 0 || identity.lastApprovalID != "" {
		t.Fatalf("challenge/approval calls = complete %d, approve %d, receipt %q; want four denials and no approval callback", ceremony.completeCalls, identity.approvalCalls, identity.lastApprovalID)
	}
	assertNoDraftApprovalOrProviderAttempt(t, ctx, ledger, draft.OperationID)
}

func TestSyntheticDraftApprovalChallengeIsBoundToExactOperation(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	markerRoot := filepath.Join(root, "runtime-marker")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create isolated runtime-marker root: %v", err)
	}
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRoot(filepath.Join(root, "database", "execution.db"), markerRoot)
	if err != nil {
		t.Fatalf("open synthetic execution ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	handler := newSyntheticSourceToResultHandler(evidence.NewStore(), ledger)
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatalf("synthetic handler type = %T; want closeable test handler", handler)
	}
	t.Cleanup(closeable.Close)
	identity := &countingSyntheticDraftApprovalIdentity{
		syntheticSourceToResultIdentity: &syntheticSourceToResultIdentity{ledger: ledger},
	}
	closeable.api.paypalIdentity = identity
	ceremony := &controlledSyntheticDraftApprovalCeremony{
		challenges: authority.NewOwnerChallengeStore(), lifetime: 2 * time.Minute,
	}
	closeable.api.ownerVerification = ceremony

	operationA := createSyntheticPendingDraftForApprovalChallenge(t, handler,
		"synthetic-mismatch-a.txt", "project-approval-a", "agreement-approval-a", "75.25")
	operationB := createSyntheticPendingDraftForApprovalChallenge(t, handler,
		"synthetic-mismatch-b.txt", "project-approval-b", "agreement-approval-b", "42.00")
	if operationA == operationB {
		t.Fatalf("distinct exact draft operations collapsed to %q", operationA)
	}
	pathA := "/api/v1/execution/operations/" + operationA + "/approval"
	pathB := "/api/v1/execution/operations/" + operationB + "/approval"
	optionsA := beginSyntheticDraftApprovalForBoundaryTest(t, handler, pathA)
	assertDraftChallengeRejected(t, handler, pathB, optionsA.CeremonyID)
	assertDraftChallengeRejected(t, handler, pathA, optionsA.CeremonyID) // path mismatch consumes the original challenge

	if ceremony.completeCalls != 2 || identity.approvalCalls != 0 || identity.lastApprovalID != "" {
		t.Fatalf("mismatched challenge calls = complete %d, approve %d, receipt %q; want two denials and no approval callback", ceremony.completeCalls, identity.approvalCalls, identity.lastApprovalID)
	}
	assertNoDraftApprovalOrProviderAttempt(t, ctx, ledger, operationA)
	assertNoDraftApprovalOrProviderAttempt(t, ctx, ledger, operationB)
}

func createSyntheticPendingDraftForApprovalChallenge(t *testing.T, handler http.Handler, filename, projectID, agreementID, amount string) string {
	t.Helper()
	contractText := "Synthetic agreement: USD " + amount + " per hour for two service hours."
	source := importWorkflowSource(t, handler, filename, projectID, agreementID, contractText)
	span := createWorkflowSpan(t, handler, source.ID, len(contractText))
	assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: projectID, AgreementID: agreementID,
		Predicate: "Hourly rate", Value: "USD " + amount + " per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if linked := syncWorkflowSource(t, handler, source.ID, "extracted"); linked.AssertionVersionsLinked != 1 {
		t.Fatalf("link source/assertion for %s = %+v; want one exact link", filename, linked)
	}
	draft := validPreviewRequest(assertion)
	draft.InvoiceDate = "2026-11-15"
	draft.Items[0].UnitAmount = amount
	preview := previewWorkflowDraft(t, handler, draft)
	if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 || preview.Preview.CandidateOperationID == "" {
		t.Fatalf("source-backed preview for %s = %+v; want unblocked exact draft", filename, preview)
	}
	draft.OperationID = preview.Preview.CandidateOperationID
	reserve := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}))
	if reserve.Code != http.StatusCreated {
		t.Fatalf("reserve draft %s = %d %s; want 201", filename, reserve.Code, reserve.Body.String())
	}
	review := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if review.Code != http.StatusOK {
		t.Fatalf("load draft review %s = %d %s; want 200", filename, review.Code, review.Body.String())
	}
	return draft.OperationID
}

func beginSyntheticDraftApprovalForBoundaryTest(t *testing.T, handler http.Handler, approvalPath string) ownerauth.ActionOptions {
	t.Helper()
	response := apiJSON(t, handler, http.MethodPost, approvalPath+"/options", `{"confirm_exact_action":true}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("begin synthetic exact draft challenge = %d %s; want 201", response.Code, response.Body.String())
	}
	var options ownerauth.ActionOptions
	if err := json.Unmarshal(response.Body.Bytes(), &options); err != nil {
		t.Fatalf("decode synthetic exact draft challenge: %v", err)
	}
	operationID := strings.TrimSuffix(strings.TrimPrefix(approvalPath, "/api/v1/execution/operations/"), "/approval")
	actionSHA, err := options.Action.DigestSHA256()
	if options.CeremonyID == "" || err != nil || actionSHA == "" || actionSHA != options.ActionSHA256 ||
		options.Action.ActionID != "paypal-draft-approval:"+operationID || options.Action.Operation != "invoice.draft.create" {
		t.Fatalf("server-issued challenge = %+v; want exact operation binding", options)
	}
	return options
}

func assertDraftChallengeRejected(t *testing.T, handler http.Handler, approvalPath, ceremonyID string) {
	t.Helper()
	response := apiJSON(t, handler, http.MethodPost, approvalPath+"/complete", mustMarshalWorkflowJSON(t, map[string]any{
		"ceremony_id": ceremonyID, "assertion": json.RawMessage(`{"test":"synthetic-owner-assertion"}`),
	}))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "challenge was canceled, expired, replayed, or did not match") ||
		!strings.Contains(response.Body.String(), "no approval or provider request was recorded") {
		t.Fatalf("complete canceled/expired/replayed synthetic challenge = %d %s; want actionable fail-closed 409", response.Code, response.Body.String())
	}
}

func TestWriteDraftApprovalErrorMapsOwnerCeremonyRejectionToConflict(t *testing.T) {
	for name, err := range map[string]error{
		"service owner authenticator": ownerauth.ErrOwnerActionRejected,
		"challenge store":             authority.ErrOwnerChallengeRejected,
	} {
		t.Run(name, func(t *testing.T) {
			response := httptest.NewRecorder()
			writeDraftApprovalError(response, err)
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "fresh owner challenge") ||
				!strings.Contains(response.Body.String(), "no approval or provider request was recorded") {
				t.Fatalf("writeDraftApprovalError(%v) = %d %s; want actionable 409 and no-write disclosure", err, response.Code, response.Body.String())
			}
		})
	}
}

func assertNoDraftApprovalOrProviderAttempt(t *testing.T, ctx context.Context, ledger *execution.Ledger, operationID string) {
	t.Helper()
	review, err := ledger.LoadSyntheticPayPalDraftReview(ctx, operationID)
	if err != nil || review.AuthorizationStatus != "pending" || review.ExecutionStatus != "draft" {
		t.Fatalf("draft state after denied challenges = (%+v, %v); want pending draft and no approval", review, err)
	}
	activity, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("read activity after denied challenges: %v", err)
	}
	for _, item := range activity {
		if item.OperationID == operationID && (item.AuthorizationStatus != "pending" || item.AttemptStatus != "" || item.ReceiptID != "") {
			t.Fatalf("operation activity after denied challenges = %+v; want pending with no attempt/receipt", item)
		}
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 0 || verification.ReceiptsChecked != 0 {
		t.Fatalf("receipt chain after denied challenges = %+v, %v; want verified empty approval/result chain", verification, err)
	}
}

type controlledSyntheticDraftApprovalCeremony struct {
	fixedOwnerVerificationWorkflow
	challenges    *authority.OwnerChallengeStore
	lifetime      time.Duration
	completeCalls int
	cancelCalls   int
}

func (ceremony *controlledSyntheticDraftApprovalCeremony) BeginOwnerAction(_ context.Context, action authority.OwnerAction) (ownerauth.ActionOptions, error) {
	challenge, err := ceremony.challenges.Issue(action, ceremony.lifetime)
	if err != nil {
		return ownerauth.ActionOptions{}, err
	}
	return ownerauth.ActionOptions{
		CeremonyID: challenge.ID, Action: challenge.Action, ActionSHA256: challenge.ActionSHA256, ExpiresAt: challenge.ExpiresAt,
	}, nil
}

func (ceremony *controlledSyntheticDraftApprovalCeremony) CompleteOwnerActionWithCommit(ctx context.Context, ceremonyID string, action authority.OwnerAction, assertion []byte, commit func(authority.VerifiedOwnerAction) error) (authority.VerifiedOwnerAction, error) {
	ceremony.completeCalls++
	proof, err := ceremony.challenges.VerifyAndConsume(ctx, ceremonyID, action, assertion, syntheticDraftApprovalAssertionVerifier{})
	if err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	if err := commit(proof); err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	return proof, nil
}

func (ceremony *controlledSyntheticDraftApprovalCeremony) CancelOwnerAction(_ context.Context, ceremonyID string, action authority.OwnerAction) error {
	ceremony.cancelCalls++
	return ceremony.challenges.Cancel(ceremonyID, action)
}

type countingSyntheticDraftApprovalIdentity struct {
	*syntheticSourceToResultIdentity
	approvalCalls         int
	createCalls           int
	fakeProviderCreates   int
	fakeProviderReadbacks int
}

func (identity *countingSyntheticDraftApprovalIdentity) ApproveSyntheticPayPalDraft(ctx context.Context, operationID string, proof authority.VerifiedOwnerAction) (execution.PayPalDraftApprovalReceipt, error) {
	identity.approvalCalls++
	return identity.syntheticSourceToResultIdentity.ApproveSyntheticPayPalDraft(ctx, operationID, proof)
}

// This API-only fake records the ordinary create workflow call. It does not
// contact PayPal; execution-boundary fake transport is covered separately.
func (identity *countingSyntheticDraftApprovalIdentity) ApproveAndCreateSyntheticPayPalDraft(ctx context.Context, operationID string, proof authority.VerifiedOwnerAction) (execution.PayPalDraftCreateReceipt, error) {
	identity.createCalls++
	receipt, creates, reads, err := execution.ApproveAndCreateSyntheticDraftForIntegrationTest(ctx, identity.ledger, operationID, proof)
	identity.fakeProviderCreates, identity.fakeProviderReadbacks = creates, reads
	return receipt, err
}

func TestSyntheticCreateCompleteUsesCreateWorkflowAndApprovalCompleteStaysApprovalOnly(t *testing.T) {
	root := t.TempDir()
	markerRoot := filepath.Join(root, "runtime-marker")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create test runtime-marker root: %v", err)
	}
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRoot(filepath.Join(root, "database", "execution.db"), markerRoot)
	if err != nil {
		t.Fatalf("open synthetic API ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	handler := newSyntheticSourceToResultHandler(evidence.NewStore(), ledger)
	closeable := handler.(*closeableHandler)
	t.Cleanup(closeable.Close)
	identity := &countingSyntheticDraftApprovalIdentity{syntheticSourceToResultIdentity: &syntheticSourceToResultIdentity{ledger: ledger}}
	closeable.api.paypalIdentity = identity
	ceremony := &controlledSyntheticDraftApprovalCeremony{challenges: authority.NewOwnerChallengeStore(), lifetime: 2 * time.Minute}
	closeable.api.ownerVerification = ceremony

	const projectID = "project-create-api-test"
	const agreementID = "agreement-create-api-test"
	contractText := "Synthetic agreement: USD 75.25 per hour for two service hours."
	source := importWorkflowSource(t, handler, "synthetic-create-api.txt", projectID, agreementID, contractText)
	span := createWorkflowSpan(t, handler, source.ID, len(contractText))
	assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: projectID, AgreementID: agreementID,
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if linked := syncWorkflowSource(t, handler, source.ID, "extracted"); linked.AssertionVersionsLinked != 1 {
		t.Fatalf("sync exact synthetic source into draft ledger = %+v; want one assertion", linked)
	}
	draft := validPreviewRequest(assertion)
	preview := previewWorkflowDraft(t, handler, draft)
	draft.OperationID = preview.Preview.CandidateOperationID
	reserved := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256,
		ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256,
		SyntheticOnlyConfirmed: true,
	}))
	if reserved.Code != http.StatusCreated {
		t.Fatalf("reserve API create-flow draft = %d %s; want 201", reserved.Code, reserved.Body.String())
	}
	basePath := "/api/v1/execution/operations/" + draft.OperationID
	approvalPath := basePath + "/approval"
	options := beginSyntheticDraftApprovalForBoundaryTest(t, handler, approvalPath)
	create := apiJSON(t, handler, http.MethodPost, basePath+"/create/complete", mustMarshalWorkflowJSON(t, map[string]any{
		"ceremony_id": options.CeremonyID, "assertion": json.RawMessage(`{"test":"synthetic-owner-assertion"}`),
	}))
	if create.Code != http.StatusCreated || identity.createCalls != 1 || identity.approvalCalls != 0 ||
		identity.fakeProviderCreates != 1 || identity.fakeProviderReadbacks != 1 || !strings.Contains(create.Body.String(), `"provider_status":"DRAFT"`) {
		t.Fatalf("POST /create/complete = %d workflow/provider/readback/approval calls %d/%d/%d/%d %s; want one fake DRAFT plus exact GET and no approval-only call", create.Code, identity.createCalls, identity.fakeProviderCreates, identity.fakeProviderReadbacks, identity.approvalCalls, create.Body.String())
	}
	approvalDraft := validPreviewRequest(assertion)
	approvalPreview := previewWorkflowDraft(t, handler, approvalDraft)
	approvalDraft.OperationID = approvalPreview.Preview.CandidateOperationID
	approvalReserved := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, invoiceDraftReservationRequest{
		Draft: approvalDraft, ExpectedPayloadSHA256: approvalPreview.Preview.PayloadSHA256,
		ExpectedAccountReference: approvalPreview.Preview.AccountReference, ExpectedEvidenceSHA256: approvalPreview.EvidenceSHA256,
		SyntheticOnlyConfirmed: true,
	}))
	if approvalReserved.Code != http.StatusCreated {
		t.Fatalf("reserve approval-only control draft = %d %s; want 201", approvalReserved.Code, approvalReserved.Body.String())
	}
	approvalPath = "/api/v1/execution/operations/" + approvalDraft.OperationID + "/approval"
	options = beginSyntheticDraftApprovalForBoundaryTest(t, handler, approvalPath)
	approval := apiJSON(t, handler, http.MethodPost, approvalPath+"/complete", mustMarshalWorkflowJSON(t, map[string]any{
		"ceremony_id": options.CeremonyID, "assertion": json.RawMessage(`{"test":"synthetic-owner-assertion"}`),
	}))
	if approval.Code != http.StatusCreated || identity.createCalls != 1 || identity.approvalCalls != 1 ||
		identity.fakeProviderCreates != 1 || identity.fakeProviderReadbacks != 1 || !strings.Contains(approval.Body.String(), `"provider_contacted":false`) {
		t.Fatalf("POST /approval/complete = %d create/approval/provider calls %d/%d/%d %s; want separate approval-only response", approval.Code, identity.createCalls, identity.approvalCalls, identity.fakeProviderCreates, approval.Body.String())
	}
}
