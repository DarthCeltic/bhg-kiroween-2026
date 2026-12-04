//go:build bhg_synthetic_integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestClassifiedSourceFrontierFeedsExactDraftReservation(t *testing.T) {
	store := evidence.NewStore()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger(classified source reservation): %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	handler := newSyntheticSourceToResultHandler(store, ledger)

	const projectID = "project-classified-reservation"
	const agreementID = "agreement-classified-reservation"
	contractText := "Synthetic agreement: hourly rate is USD 75.25 per hour."
	contract := importWorkflowSource(t, handler, "synthetic-classified-contract.txt", "", "", contractText)
	span := createWorkflowSpan(t, handler, contract.ID, len(contractText))
	projectProof := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: projectID, Predicate: "Project classification scope",
		Value: "Synthetic project-wide scope", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: projectID, AgreementID: agreementID,
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	firstSync := syncWorkflowSource(t, handler, contract.ID, "pending")
	if firstSync.Source.SourceID != contract.ID ||
		firstSync.Source.ExtractionState != "pending" || firstSync.Source.ProjectID != "" || firstSync.Source.AgreementID != "" {
		t.Fatalf("initial classified-source sync = %+v; want exact unscoped pending source", firstSync.Source)
	}

	classified := classifyWorkflowSource(t, handler, contract.ID, assertion)
	if classified.SourceID != contract.ID || classified.ProjectID != projectID || classified.AgreementID != agreementID ||
		classified.ExtractionState != "pending" || classified.ClassificationVersion != 1 || classified.ClassificationEventID == "" {
		t.Fatalf("source classification = %+v; want exact pending source with accepted-assertion-proven scope v1", classified)
	}
	if classified.ExtractionState != "pending" {
		t.Fatal("classification changed extraction state; a scope declaration must not clear an unresolved source")
	}

	completed := completeWorkflowSourceExtraction(t, handler, contract.ID)
	if completed.SourceID != contract.ID || completed.ProjectID != projectID ||
		completed.AgreementID != agreementID || completed.ClassificationVersion != 1 || completed.ExtractionState != "extracted" {
		t.Fatalf("explicit extraction completion = %+v; want exact source digest and classified scope preserved", completed)
	}
	linked := syncWorkflowSource(t, handler, contract.ID, "extracted")
	if linked.Source.SourceID != contract.ID || linked.Source.ProjectID != projectID ||
		linked.Source.AgreementID != agreementID || linked.Source.ClassificationVersion != 1 ||
		linked.Source.ExtractionState != "extracted" || linked.AssertionVersionsLinked != 2 {
		t.Fatalf("source/assertion ledger link = %+v; want exact classified source and two accepted assertions", linked)
	}

	draft := validPreviewRequest(assertion)
	preview := previewWorkflowDraft(t, handler, draft)
	if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 ||
		preview.Preview.CandidateOperationID == "" || preview.Preview.PayloadSHA256 == "" || len(preview.Evidence) != 1 {
		t.Fatalf("draft preview for classified source = %+v; want one exact evidence row and clear frontier", preview)
	}
	previewEvidence := preview.Evidence[0]
	if previewEvidence.SourceID != contract.ID || previewEvidence.SourceSHA != contract.SHA256 ||
		previewEvidence.ProjectID != projectID || previewEvidence.AgreementID != agreementID ||
		previewEvidence.AssertionID != assertion.ID || previewEvidence.Version != assertion.Version {
		t.Fatalf("draft preview evidence = %+v; want exact source digest, declared scope, and assertion version", previewEvidence)
	}
	draft.OperationID = preview.Preview.CandidateOperationID

	// A second unresolved source has no scope, so it blocks every draft. A
	// project-only classification narrows the blocker but cannot clear this
	// operation because its agreement remains within that project.
	ambiguous := importWorkflowSource(t, handler, "synthetic-unclassified-attachment.txt", "", "", "Synthetic attachment awaiting extraction.")
	if got := syncWorkflowSource(t, handler, ambiguous.ID, "pending"); got.Source.SourceID != ambiguous.ID || got.Source.ExtractionState != "pending" {
		t.Fatalf("pending ambiguous-source sync = %+v; want exact unresolved source", got.Source)
	}
	blocked := previewWorkflowDraft(t, handler, draft)
	if blocked.Preview.CandidateOperationID != draft.OperationID || blocked.Preview.PayloadSHA256 != preview.Preview.PayloadSHA256 ||
		blocked.SourceFrontierStatus != "checked" || len(blocked.BlockingSources) != 1 ||
		blocked.BlockingSources[0].SourceID != ambiguous.ID || blocked.CanApprove {
		t.Fatalf("unscoped-source preview = %+v; want same operation blocked by the exact ambiguous source", blocked)
	}

	projectClass := classifyWorkflowSource(t, handler, ambiguous.ID, projectProof)
	if projectClass.ProjectID != projectID || projectClass.AgreementID != "" || projectClass.ExtractionState != "pending" ||
		projectClass.ClassificationVersion != 1 {
		t.Fatalf("project-only source classification = %+v; want unresolved project-scoped v1", projectClass)
	}
	projectBlocked := previewWorkflowDraft(t, handler, draft)
	if projectBlocked.Preview.CandidateOperationID != draft.OperationID || projectBlocked.Preview.PayloadSHA256 != preview.Preview.PayloadSHA256 ||
		len(projectBlocked.BlockingSources) != 1 || projectBlocked.BlockingSources[0].SourceID != ambiguous.ID ||
		projectBlocked.BlockingSources[0].ScopeEffect != "This project-only unresolved source blocks every agreement in the selected project." ||
		projectBlocked.CanApprove {
		t.Fatalf("project-scoped unresolved preview = %+v; classification must preserve the target project's blocker", projectBlocked)
	}

	agreementClass := classifyWorkflowSource(t, handler, ambiguous.ID, assertion)
	if agreementClass.ProjectID != projectID || agreementClass.AgreementID != agreementID || agreementClass.ExtractionState != "pending" ||
		agreementClass.ClassificationVersion != 2 || agreementClass.SupersedesEventID != projectClass.ClassificationEventID {
		t.Fatalf("exact-scope source classification = %+v; want pending agreement scope v2 linked to v1", agreementClass)
	}
	exactBlocked := previewWorkflowDraft(t, handler, draft)
	if exactBlocked.Preview.CandidateOperationID != draft.OperationID || exactBlocked.Preview.PayloadSHA256 != preview.Preview.PayloadSHA256 ||
		len(exactBlocked.BlockingSources) != 1 || exactBlocked.BlockingSources[0].SourceID != ambiguous.ID ||
		exactBlocked.BlockingSources[0].ScopeEffect != "This unresolved source matches the selected project and agreement." || exactBlocked.CanApprove {
		t.Fatalf("exact-scope unresolved preview = %+v; scope classification must not impersonate successful extraction", exactBlocked)
	}

	reservationRequest := invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: exactBlocked.Preview.PayloadSHA256, ExpectedAccountReference: exactBlocked.Preview.AccountReference, ExpectedEvidenceSHA256: exactBlocked.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	blockedReservation := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reservationRequest))
	var frontierConflict draftReservationFrontierConflict
	if blockedReservation.Code != http.StatusConflict || json.Unmarshal(blockedReservation.Body.Bytes(), &frontierConflict) != nil ||
		frontierConflict.ErrorCode != "source_frontier_blocked" || len(frontierConflict.BlockingSources) != 1 ||
		frontierConflict.BlockingSources[0].SourceID != ambiguous.ID {
		t.Fatalf("reservation with pending exact-scope source = %d %s; want no reservation and exact blocker", blockedReservation.Code, blockedReservation.Body.String())
	}
	activity, err := ledger.ListOperationActivity(context.Background(), 10)
	if err != nil || len(activity) != 0 {
		t.Fatalf("operation activity after blocked reservation = %+v, %v; want no saved operation or provider attempt", activity, err)
	}

	if extracted := completeWorkflowSourceExtraction(t, handler, ambiguous.ID); extracted.ExtractionState != "extracted" ||
		extracted.SourceID != ambiguous.ID || extracted.ClassificationVersion != 2 || extracted.ProjectID != projectID || extracted.AgreementID != agreementID {
		t.Fatalf("ambiguous-source extraction completion = %+v; want exact classified scope retained", extracted)
	}
	refreshed := previewWorkflowDraft(t, handler, draft)
	if refreshed.Preview.CandidateOperationID != draft.OperationID || refreshed.Preview.PayloadSHA256 != preview.Preview.PayloadSHA256 ||
		refreshed.SourceFrontierStatus != "checked" || len(refreshed.BlockingSources) != 0 || refreshed.CanApprove {
		t.Fatalf("refreshed preview after explicit extraction = %+v; want same exact operation clear of unresolved-source blockers but still approval-gated", refreshed)
	}

	reservationRequest.ExpectedPayloadSHA256 = refreshed.Preview.PayloadSHA256
	reservationResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reservationRequest))
	if reservationResponse.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/execution/drafts/reserve(classified source) = %d %s; want exact local reservation", reservationResponse.Code, reservationResponse.Body.String())
	}
	var receipt execution.PayPalDraftReservationReceipt
	if err := json.Unmarshal(reservationResponse.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode classified-source reservation receipt: %v", err)
	}
	if receipt.OperationID != draft.OperationID || receipt.PayloadSHA256 != preview.Preview.PayloadSHA256 ||
		receipt.EvidenceSHA256 == "" || !receipt.SyntheticOnlyConfirmed || receipt.ApprovalCreated || receipt.ProviderContacted {
		t.Fatalf("classified-source reservation receipt = %+v; want same candidate/digest, evidence binding, and no approval/provider call", receipt)
	}

	reviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if reviewResponse.Code != http.StatusOK {
		t.Fatalf("read exact saved draft review = %d %s; want 200", reviewResponse.Code, reviewResponse.Body.String())
	}
	var review execution.PayPalDraftReview
	if err := json.Unmarshal(reviewResponse.Body.Bytes(), &review); err != nil {
		t.Fatalf("decode saved classified-source draft review: %v", err)
	}
	if review.OperationID != draft.OperationID || review.PayloadSHA256 != receipt.PayloadSHA256 ||
		review.EvidenceSHA256 != receipt.EvidenceSHA256 || len(review.Evidence) != 1 ||
		review.Evidence[0].SourceID != contract.ID || review.Evidence[0].SourceSHA256 != contract.SHA256 ||
		review.Evidence[0].ProjectID != projectID || review.Evidence[0].AgreementID != agreementID ||
		review.Evidence[0].AssertionID != assertion.ID || review.Evidence[0].Version != assertion.Version ||
		review.CanApprove || review.ProviderWritesEnabled || !review.ReadOnly {
		t.Fatalf("saved draft review = %+v; want exact source digest/scope and assertion preserved without approval or write capability", review)
	}

	activity, err = ledger.ListOperationActivity(context.Background(), 10)
	if err != nil || len(activity) != 1 || activity[0].OperationID != draft.OperationID ||
		activity[0].PayloadSHA256 != preview.Preview.PayloadSHA256 || activity[0].AuthorizationStatus != "pending" ||
		activity[0].ExecutionStatus != "draft" || activity[0].AttemptStatus != "" {
		t.Fatalf("activity after successful synthetic reservation = %+v, %v; want one local draft with no dispatch attempt", activity, err)
	}
}
