//go:build bhg_synthetic_integration

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

// TestSyntheticApprovedDraftIsInvalidatedByAmendmentBeforeFreshResult exercises
// the connected API and ledger path when accepted evidence changes after exact
// approval but before execution. A separately approved unrelated operation is
// the negative control: the amendment must stale only its exact dependent.
// It uses only the tagged test authenticator and local fake provider; it is not
// owner or PayPal acceptance.
func TestSyntheticApprovedDraftIsInvalidatedByAmendmentBeforeFreshResult(t *testing.T) {
	ctx := context.Background()
	testRoot := t.TempDir()
	databasePath := filepath.Join(testRoot, "database", "execution.db")
	markerRoot := filepath.Join(testRoot, "runtime-marker")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create isolated runtime-marker root: %v", err)
	}
	store := evidence.NewStore()
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRoot(databasePath, markerRoot)
	if err != nil {
		t.Fatalf("open synthetic execution ledger: %v", err)
	}
	defer func() { _ = ledger.Close() }()
	handler := newSyntheticSourceToResultHandler(store, ledger)
	installSyntheticDispatchReadinessFixtureForTest(t, handler)

	initialText := "Synthetic agreement: four service hours at USD 100.00 per hour."
	initialSource := importWorkflowSource(t, handler, "synthetic-agreement-before-amendment.txt", "project-amendment", "agreement-amendment", initialText)
	initialSpan := createWorkflowSpan(t, handler, initialSource.ID, len(initialText))
	initialAssertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: initialSpan.ID, ProjectID: "project-amendment", AgreementID: "agreement-amendment",
		Predicate: "Hourly rate", Value: "USD 100.00 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if linked := syncWorkflowSource(t, handler, initialSource.ID, "extracted"); linked.AssertionVersionsLinked != 1 {
		t.Fatalf("link initial source and assertion = %+v; want one accepted assertion", linked)
	}

	initialDraft := validPreviewRequest(initialAssertion)
	initialDraft.InvoiceDate = "2026-11-15"
	initialDraft.Items[0].Name = "Synthetic service hours"
	initialDraft.Items[0].Description = "Four service hours"
	initialDraft.Items[0].Quantity = 4
	initialDraft.Items[0].UnitAmount = "100.00"
	if initialDraft.Items[0].Quantity*100 != 400 || initialDraft.CurrencyCode != "USD" {
		t.Fatalf("initial approved draft line = %d x %s %s; want 4 x USD 100 = USD 400", initialDraft.Items[0].Quantity, initialDraft.Items[0].UnitAmount, initialDraft.CurrencyCode)
	}
	initialPreview := previewWorkflowDraft(t, handler, initialDraft)
	if initialPreview.SourceFrontierStatus != "checked" || len(initialPreview.BlockingSources) != 0 {
		t.Fatalf("initial source-backed preview = %+v; want a checked clear frontier", initialPreview)
	}
	initialDraft.OperationID = initialPreview.Preview.CandidateOperationID
	initialReservation := invoiceDraftReservationRequest{
		Draft: initialDraft, ExpectedPayloadSHA256: initialPreview.Preview.PayloadSHA256, ExpectedAccountReference: initialPreview.Preview.AccountReference, ExpectedEvidenceSHA256: initialPreview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	reserveResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, initialReservation))
	if reserveResponse.Code != http.StatusCreated {
		t.Fatalf("reserve initial synthetic draft = %d %s; want 201", reserveResponse.Code, reserveResponse.Body.String())
	}
	initialReviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+initialDraft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if initialReviewResponse.Code != http.StatusOK {
		t.Fatalf("review initial synthetic draft = %d %s; want 200", initialReviewResponse.Code, initialReviewResponse.Body.String())
	}
	var initialReview execution.PayPalDraftReview
	if err := json.Unmarshal(initialReviewResponse.Body.Bytes(), &initialReview); err != nil {
		t.Fatalf("decode initial synthetic draft review: %v", err)
	}
	assertSyntheticReviewPayloadLine(t, initialReview, "4", "100.00", 400)
	initialApproval, initialNonce := verifySyntheticDraftApprovalAPI(t, handler, initialDraft.OperationID, initialReview)
	initialReadinessResponse := apiJSON(t, handler, http.MethodGet,
		"/api/v1/execution/operations/"+initialDraft.OperationID+"/approval-readiness", "")
	var initialReadiness execution.ExactActionApprovalReadiness
	if initialReadinessResponse.Code != http.StatusOK || json.Unmarshal(initialReadinessResponse.Body.Bytes(), &initialReadiness) != nil ||
		initialReadiness.Status != "current" || !initialReadiness.Current || !initialReadiness.OwnerProofVerified {
		t.Fatalf("initial approval readiness = %d %+v %s; want the exact owner proof current before amendment", initialReadinessResponse.Code, initialReadiness, initialReadinessResponse.Body.String())
	}

	unrelatedText := "Synthetic unrelated agreement: mileage reimbursement at USD 0.67 per mile."
	unrelatedSource := importWorkflowSource(t, handler, "synthetic-unrelated-agreement.txt", "project-unrelated", "agreement-unrelated", unrelatedText)
	unrelatedSpan := createWorkflowSpan(t, handler, unrelatedSource.ID, len(unrelatedText))
	unrelatedAssertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: unrelatedSpan.ID, ProjectID: "project-unrelated", AgreementID: "agreement-unrelated",
		Predicate: "Mileage rate", Value: "USD 0.67 per mile", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if linked := syncWorkflowSource(t, handler, unrelatedSource.ID, "extracted"); linked.AssertionVersionsLinked != 1 {
		t.Fatalf("link unrelated source/assertion = %+v; want one independent assertion", linked)
	}
	unrelatedDraft := validPreviewRequest(unrelatedAssertion)
	unrelatedDraft.InvoiceDate = "2026-11-15"
	unrelatedDraft.Items[0].Name = "Mileage reimbursement"
	unrelatedDraft.Items[0].Description = "Synthetic mileage reimbursement"
	unrelatedDraft.Items[0].UnitAmount = "0.67"
	unrelatedPreview := previewWorkflowDraft(t, handler, unrelatedDraft)
	if unrelatedPreview.SourceFrontierStatus != "checked" || len(unrelatedPreview.BlockingSources) != 0 {
		t.Fatalf("unrelated source-backed preview = %+v; want a checked clear frontier", unrelatedPreview)
	}
	unrelatedDraft.OperationID = unrelatedPreview.Preview.CandidateOperationID
	unrelatedReservation := invoiceDraftReservationRequest{
		Draft: unrelatedDraft, ExpectedPayloadSHA256: unrelatedPreview.Preview.PayloadSHA256, ExpectedAccountReference: unrelatedPreview.Preview.AccountReference, ExpectedEvidenceSHA256: unrelatedPreview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	unrelatedReserveResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, unrelatedReservation))
	if unrelatedReserveResponse.Code != http.StatusCreated {
		t.Fatalf("reserve unrelated synthetic draft = %d %s; want 201", unrelatedReserveResponse.Code, unrelatedReserveResponse.Body.String())
	}
	unrelatedReviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+unrelatedDraft.OperationID+"/draft-review", "{\"confirm_sensitive_review\":true}")
	if unrelatedReviewResponse.Code != http.StatusOK {
		t.Fatalf("review unrelated synthetic draft = %d %s; want 200", unrelatedReviewResponse.Code, unrelatedReviewResponse.Body.String())
	}
	var unrelatedReview execution.PayPalDraftReview
	if err := json.Unmarshal(unrelatedReviewResponse.Body.Bytes(), &unrelatedReview); err != nil {
		t.Fatalf("decode unrelated synthetic draft review: %v", err)
	}
	unrelatedApproval, _ := verifySyntheticDraftApprovalAPIWithApprovalCount(
		t, handler, unrelatedDraft.OperationID, unrelatedReview, 2)
	if unrelatedApproval.ApprovalID == initialApproval.ApprovalID {
		t.Fatal("unrelated draft received the dependent operation's approval identity")
	}

	amendmentText := "Synthetic amendment: four service hours at USD 90.00 per hour, effective October 1."
	amendmentSource := importWorkflowSource(t, handler, "synthetic-agreement-amendment.txt", "project-amendment", "agreement-amendment", amendmentText)
	amendmentSpan := createWorkflowSpan(t, handler, amendmentSource.ID, len(amendmentText))
	successorAssertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: amendmentSpan.ID, ProjectID: "project-amendment", AgreementID: "agreement-amendment",
		Predicate: "Hourly rate", Value: "USD 90.00 per hour", ValidFrom: "2026-10-01", ValidUntil: "2027-01-01",
		SupersedesAssertionID: initialAssertion.ID,
	})
	if linked := syncWorkflowSource(t, handler, amendmentSource.ID, "extracted"); linked.AssertionVersionsLinked != 1 || linked.Source.SourceID != amendmentSource.ID {
		t.Fatalf("link amendment source and successor assertion = %+v; want exact amended evidence", linked)
	}
	if _, err := store.DeclareSourcePredecessor(amendmentSource.ID, initialSource.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(amendment, baseline): %v", err)
	}
	impactResponse := apiJSON(t, handler, http.MethodGet,
		"/api/v1/sources/"+initialSource.ID+"/compare/"+amendmentSource.ID+"/impact", "")
	var impact sourceImpactPreview
	if impactResponse.Code != http.StatusOK || json.Unmarshal(impactResponse.Body.Bytes(), &impact) != nil {
		t.Fatalf("GET source impact after linked amendment = %d %s; want the exact operation dependency preview", impactResponse.Code, impactResponse.Body.String())
	}
	if !impact.Complete || impact.ContentStatus != "changed" || impact.ComparisonLineageStatus != "declared" ||
		!reflect.DeepEqual(impact.ComparisonPath, []string{initialSource.ID, amendmentSource.ID}) ||
		impact.LineageVerified || impact.SemanticImpactAssessed || impact.SourceTextIncluded || impact.ProviderWritesEnabled || !impact.ProposalOnly {
		t.Fatalf("source impact after amendment = %+v; want complete, exact owner-declared path and redacted proposal-only state", impact)
	}
	assertionsByID := make(map[string]sourceImpactAssertion, len(impact.AffectedAssertions))
	for _, assertion := range impact.AffectedAssertions {
		assertionsByID[assertion.AssertionID] = assertion
	}
	baselineImpact, baselineFound := assertionsByID[initialAssertion.ID]
	successorImpact, successorFound := assertionsByID[successorAssertion.ID]
	if !baselineFound || !successorFound || baselineImpact.SourceID != initialSource.ID || baselineImpact.SourceSHA256 != initialSource.SHA256 ||
		successorImpact.SourceID != amendmentSource.ID || successorImpact.SourceSHA256 != amendmentSource.SHA256 ||
		successorImpact.Version != successorAssertion.Version || !successorImpact.PotentiallyAffected {
		t.Fatalf("affected assertion lineage after amendment = %+v; want exact baseline and successor source/assertion bindings", impact.AffectedAssertions)
	}
	for _, affected := range impact.AffectedOperations {
		if affected.OperationID == unrelatedDraft.OperationID {
			t.Fatalf("source impact after amendment included unrelated operation %s: %+v", unrelatedDraft.OperationID, impact.AffectedOperations)
		}
	}
	if len(impact.AffectedOperations) != 1 {
		t.Fatalf("affected operations after amendment = %+v; want only dependent operation %s and not unrelated operation %s", impact.AffectedOperations, initialDraft.OperationID, unrelatedDraft.OperationID)
	}
	dependent := impact.AffectedOperations[0]
	if dependent.OperationID != initialDraft.OperationID || dependent.AuthorizationStatus != "revoked" || dependent.ExecutionStatus != "blocked" || len(dependent.Evidence) != 1 ||
		dependent.Evidence[0].AssertionID != initialAssertion.ID || dependent.Evidence[0].AssertionVersion != initialAssertion.Version ||
		dependent.Evidence[0].SourceID != initialSource.ID || dependent.Evidence[0].SourceSHA256 != initialSource.SHA256 {
		t.Fatalf("dependent operation after amendment = %+v; want exact old evidence binding and revoked/blocked state", dependent)
	}
	for _, private := range []string{initialText, amendmentText, unrelatedText, "USD 100.00 per hour", "USD 90.00 per hour", "USD 0.67 per mile"} {
		if strings.Contains(impactResponse.Body.String(), private) {
			t.Errorf("source impact response exposed source text or assertion value %q", private)
		}
	}

	// The same amended source pair can prepare a separate owner-authored
	// correction proposal. This does not revive the old approval or mutate the
	// accepted assertion/history; the new proposal remains explicitly pending
	// owner review and contains only digest-bound provenance in its response.
	lineage, err := store.PreviewSourceLineage(initialSource.ID)
	if err != nil {
		t.Fatalf("PreviewSourceLineage before correction proposal: %v", err)
	}
	var successorPath []string
	for _, reference := range lineage.Assertions {
		if reference.AssertionID == successorAssertion.ID {
			successorPath = append([]string(nil), reference.Path...)
			break
		}
	}
	if !reflect.DeepEqual(successorPath, impact.ComparisonPath) {
		t.Fatalf("successor assertion path = %v; want exact impacted path %v", successorPath, impact.ComparisonPath)
	}
	correctionQuote := "effective October 1"
	correctionStart := strings.Index(amendmentText, correctionQuote)
	if correctionStart < 0 {
		t.Fatal("synthetic amendment is missing its correction anchor")
	}
	watchRegisterResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/watch/session-sources",
		mustMarshalWorkflowJSON(t, watchSessionSourceRequest{
			Label: "Synthetic amendment", SourceID: initialSource.ID, ExpectedSHA256: initialSource.SHA256,
		}))
	var registeredWatch watchSessionRegistryResponse
	if watchRegisterResponse.Code != http.StatusCreated || json.Unmarshal(watchRegisterResponse.Body.Bytes(), &registeredWatch) != nil ||
		registeredWatch.Watch == nil || registeredWatch.Watch.State != "active" || registeredWatch.Watch.CurrentVersion != 1 ||
		len(registeredWatch.Watch.Versions) != 1 || registeredWatch.Watch.Versions[0].SourceID != initialSource.ID ||
		registeredWatch.Watch.Versions[0].SHA256 != initialSource.SHA256 {
		t.Fatalf("register synthetic Watch baseline = %d %s; want a session Watch bound to the exact original source", watchRegisterResponse.Code, watchRegisterResponse.Body.String())
	}
	watchVersionPath := "/api/v1/watch/session-sources/" + registeredWatch.Watch.ID + "/versions"
	watchAmendmentResponse := apiJSON(t, handler, http.MethodPost, watchVersionPath,
		mustMarshalWorkflowJSON(t, watchSessionSourceRequest{
			SourceID: amendmentSource.ID, ExpectedSHA256: amendmentSource.SHA256,
			ExpectedRevision: registeredWatch.Watch.Revision,
		}))
	var latestWatch watchSessionRegistryResponse
	if watchAmendmentResponse.Code != http.StatusOK || json.Unmarshal(watchAmendmentResponse.Body.Bytes(), &latestWatch) != nil ||
		latestWatch.Watch == nil || latestWatch.Watch.CurrentVersion != 2 || latestWatch.Watch.LastClassification != "changed" ||
		len(latestWatch.Watch.Versions) != 2 || latestWatch.Watch.Versions[0].SourceID != initialSource.ID ||
		latestWatch.Watch.Versions[0].SHA256 != initialSource.SHA256 || latestWatch.Watch.Versions[1].SourceID != amendmentSource.ID ||
		latestWatch.Watch.Versions[1].SHA256 != amendmentSource.SHA256 {
		t.Fatalf("record exact synthetic Watch amendment = %d %s; want changed v1-to-v2 from original to amendment source", watchAmendmentResponse.Code, watchAmendmentResponse.Body.String())
	}
	correctionRequest := sourceCorrectionDraftRequest{
		BaselineSHA256: initialSource.SHA256, ComparisonSHA256: amendmentSource.SHA256,
		AssertionVersion: successorAssertion.Version, AssertionSourceID: successorAssertion.SourceID,
		AssertionSourceSHA256: successorAssertion.SourceSHA256, AssertionPath: successorPath,
		EvidenceStartByte: correctionStart, EvidenceQuote: correctionQuote,
		ProposedWording: "Owner proposal: the revised hourly terms apply beginning October 1, 2026.",
		WatchPair:       correctionTestWatchPair(t, latestWatch.Watch.SessionWatch),
	}
	correctionPath := "/api/v1/sources/" + initialSource.ID + "/compare/" + amendmentSource.ID +
		"/assertions/" + successorAssertion.ID + "/correction-drafts"
	beforeCorrection := store.Overview()
	correctionResponse := apiJSON(t, handler, http.MethodPost, correctionPath, mustMarshalWorkflowJSON(t, correctionRequest))
	var correctionDraft sourceCorrectionDraft
	if correctionResponse.Code != http.StatusCreated || json.Unmarshal(correctionResponse.Body.Bytes(), &correctionDraft) != nil ||
		correctionDraft.ID == "" || correctionDraft.Status != "pending_owner_review" || !correctionDraft.SessionOnly || !correctionDraft.ProposalOnly ||
		correctionDraft.ProposedWording != correctionRequest.ProposedWording || correctionDraft.Baseline.ID != initialSource.ID ||
		correctionDraft.Baseline.SHA256 != initialSource.SHA256 || correctionDraft.Comparison.ID != amendmentSource.ID ||
		correctionDraft.Comparison.SHA256 != amendmentSource.SHA256 || correctionDraft.AssertionID != successorAssertion.ID ||
		correctionDraft.AssertionVersion != successorAssertion.Version || correctionDraft.AssertionSourceID != amendmentSource.ID ||
		correctionDraft.AssertionSourceSHA256 != amendmentSource.SHA256 || !reflect.DeepEqual(correctionDraft.AssertionPath, successorPath) ||
		!reflect.DeepEqual(correctionDraft.ComparisonPath, impact.ComparisonPath) || correctionDraft.LineageHistorySHA256 == "" ||
		correctionDraft.EvidenceAnchor.SourceID != amendmentSource.ID || correctionDraft.EvidenceAnchor.SourceSHA256 != amendmentSource.SHA256 ||
		correctionDraft.EvidenceAnchor.StartByte != correctionStart || correctionDraft.EvidenceAnchor.ByteLength != len(correctionQuote) ||
		correctionDraft.EvidenceAnchor.QuoteSHA256 == "" || correctionDraft.AcceptedAssertionChanged || correctionDraft.ApprovalsInvalidated ||
		correctionDraft.SendAuthorized || correctionDraft.ProviderWritesEnabled || correctionDraft.SourceTextIncluded || correctionDraft.EvidenceQuoteIncluded {
		t.Fatalf("amendment correction draft = %d %+v %s; want editable wording pending owner review, exact source/assertion/lineage/anchor provenance, and no authority changes", correctionResponse.Code, correctionDraft, correctionResponse.Body.String())
	}
	for _, private := range []string{amendmentText, correctionQuote, "USD 90.00 per hour"} {
		if strings.Contains(correctionResponse.Body.String(), private) {
			t.Errorf("correction draft response exposed source or accepted assertion text %q", private)
		}
	}
	correctionListResponse := apiJSON(t, handler, http.MethodGet, "/api/v1/watch/correction-drafts", "")
	var correctionDrafts []sourceCorrectionDraft
	if correctionListResponse.Code != http.StatusOK || json.Unmarshal(correctionListResponse.Body.Bytes(), &correctionDrafts) != nil ||
		len(correctionDrafts) != 1 || correctionDrafts[0].ID != correctionDraft.ID || correctionDrafts[0].Status != "pending_owner_review" {
		t.Fatalf("session correction review list = %d %s; want this exact draft still pending owner review", correctionListResponse.Code, correctionListResponse.Body.String())
	}
	for _, private := range []string{amendmentText, correctionQuote, "USD 90.00 per hour"} {
		if strings.Contains(correctionListResponse.Body.String(), private) {
			t.Errorf("correction review list exposed source or accepted assertion text %q", private)
		}
	}
	afterCorrection := store.Overview()
	if !reflect.DeepEqual(beforeCorrection.Assertions, afterCorrection.Assertions) ||
		!reflect.DeepEqual(beforeCorrection.AssertionRetractions, afterCorrection.AssertionRetractions) ||
		!reflect.DeepEqual(beforeCorrection.History, afterCorrection.History) {
		t.Fatal("creating an owner correction proposal changed accepted assertions, retractions, or evidence history")
	}

	staleReadinessResponse := apiJSON(t, handler, http.MethodGet,
		"/api/v1/execution/operations/"+initialDraft.OperationID+"/approval-readiness", "")
	var staleReadiness execution.ExactActionApprovalReadiness
	if staleReadinessResponse.Code != http.StatusOK || json.Unmarshal(staleReadinessResponse.Body.Bytes(), &staleReadiness) != nil ||
		staleReadiness.OperationID != initialDraft.OperationID || staleReadiness.Status != "stale" || staleReadiness.Current ||
		!staleReadiness.OwnerProofVerified || !staleReadiness.ReadOnly || staleReadiness.ProviderWritesEnabled || len(staleReadiness.Blockers) == 0 {
		t.Fatalf("stale approval readiness = %d %+v %s; want a read-only stale result with no write capability", staleReadinessResponse.Code, staleReadiness, staleReadinessResponse.Body.String())
	}
	staleApprovalResponse := apiJSON(t, handler, http.MethodGet,
		"/api/v1/execution/approvals/"+initialApproval.ApprovalID+"/readiness", "")
	var staleApproval execution.ExactActionApprovalReadiness
	if staleApprovalResponse.Code != http.StatusOK || json.Unmarshal(staleApprovalResponse.Body.Bytes(), &staleApproval) != nil ||
		staleApproval.ApprovalID != initialApproval.ApprovalID || staleApproval.OperationID != initialDraft.OperationID ||
		staleApproval.Status != "stale" || staleApproval.Current || !staleApproval.OwnerProofVerified ||
		!staleApproval.ReadOnly || staleApproval.ProviderWritesEnabled || len(staleApproval.Blockers) != 1 ||
		staleApproval.Blockers[0] != staleReadiness.Blockers[0] ||
		(!strings.Contains(strings.ToLower(staleApproval.Blockers[0]), "source") && !strings.Contains(strings.ToLower(staleApproval.Blockers[0]), "evidence")) {
		t.Fatalf("GET exact old approval readiness = %d %+v %s; want the old $400 approval's ledger reason for stale source evidence", staleApprovalResponse.Code, staleApproval, staleApprovalResponse.Body.String())
	}
	unrelatedReadinessResponse := apiJSON(t, handler, http.MethodGet,
		"/api/v1/execution/operations/"+unrelatedDraft.OperationID+"/approval-readiness", "")
	var unrelatedReadiness execution.ExactActionApprovalReadiness
	if unrelatedReadinessResponse.Code != http.StatusOK || json.Unmarshal(unrelatedReadinessResponse.Body.Bytes(), &unrelatedReadiness) != nil ||
		unrelatedReadiness.OperationID != unrelatedDraft.OperationID || unrelatedReadiness.Status != "current" ||
		!unrelatedReadiness.Current || !unrelatedReadiness.OwnerProofVerified || !unrelatedReadiness.ReadOnly ||
		unrelatedReadiness.ProviderWritesEnabled || len(unrelatedReadiness.Blockers) != 0 {
		t.Fatalf("unrelated approval readiness after amendment = %d %+v %s; want current and read-only", unrelatedReadinessResponse.Code, unrelatedReadiness, unrelatedReadinessResponse.Body.String())
	}
	staleReviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+initialDraft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	var staleReviewError map[string]string
	if staleReviewResponse.Code != http.StatusConflict || json.Unmarshal(staleReviewResponse.Body.Bytes(), &staleReviewError) != nil ||
		staleReviewError["error_code"] != "draft_approval_revoked_stale_evidence" ||
		!strings.Contains(staleReviewError["error"], "source evidence changed") ||
		!strings.Contains(staleReviewError["error"], "No PayPal request was made") {
		t.Fatalf("stale draft review = %d %s; want a clear 409 and no-provider-request explanation", staleReviewResponse.Code, staleReviewResponse.Body.String())
	}
	staleCreateCalls, staleReadbackCalls, staleAttemptErr := execution.AttemptApprovedSyntheticDraftWithCountedFakeAdapterForIntegrationTest(
		ctx, ledger, initialDraft.OperationID, initialApproval.ApprovalID, initialNonce, true)
	if !errors.Is(staleAttemptErr, execution.ErrApprovalRejected) || staleCreateCalls != 0 || staleReadbackCalls != 0 {
		t.Fatalf("old approval bound to assertion %s v%d after amendment = create %d/readback %d, %v; want stale rejection before the fake adapter",
			initialAssertion.ID, initialAssertion.Version, staleCreateCalls, staleReadbackCalls, staleAttemptErr)
	}
	if _, err := execution.CompleteApprovedSyntheticDraftForIntegrationTest(ctx, ledger, initialDraft.OperationID,
		initialApproval.ApprovalID, initialNonce, true); !errors.Is(err, execution.ErrDraftNotReady) {
		t.Fatalf("old exact approval after amendment = %v; want rejection before fake provider access", err)
	}
	activity, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("read activity after stale approval refusal: %v", err)
	}
	var staleOperation execution.OperationActivity
	for _, item := range activity {
		if item.OperationID == initialDraft.OperationID {
			staleOperation = item
			break
		}
	}
	if staleOperation.OperationID == "" || staleOperation.AuthorizationStatus != "revoked" ||
		staleOperation.ExecutionStatus != "blocked" || staleOperation.AttemptStatus != "" || staleOperation.ReceiptID != "" {
		t.Fatalf("stale operation after rejected execution = %+v; want revoked/blocked with no attempt or receipt", staleOperation)
	}
	freshDraft := validPreviewRequest(successorAssertion)
	freshDraft.InvoiceDate = "2026-11-15"
	freshDraft.Items[0].Name = "Synthetic service hours"
	freshDraft.Items[0].Description = "Four service hours"
	freshDraft.Items[0].Quantity = 4
	freshDraft.Items[0].UnitAmount = "90.00"
	freshPreview := previewWorkflowDraft(t, handler, freshDraft)
	if freshPreview.SourceFrontierStatus != "checked" || len(freshPreview.BlockingSources) != 0 ||
		freshPreview.Preview.PayloadSHA256 == initialPreview.Preview.PayloadSHA256 {
		t.Fatalf("fresh amendment preview = %+v; want a new payload with a clear frontier", freshPreview)
	}
	freshDraft.OperationID = freshPreview.Preview.CandidateOperationID
	freshReservation := invoiceDraftReservationRequest{
		Draft: freshDraft, ExpectedPayloadSHA256: freshPreview.Preview.PayloadSHA256, ExpectedAccountReference: freshPreview.Preview.AccountReference, ExpectedEvidenceSHA256: freshPreview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	freshReserveResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, freshReservation))
	if freshReserveResponse.Code != http.StatusCreated {
		t.Fatalf("reserve fresh amendment draft = %d %s; want 201", freshReserveResponse.Code, freshReserveResponse.Body.String())
	}
	freshReviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+freshDraft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if freshReviewResponse.Code != http.StatusOK {
		t.Fatalf("review fresh amendment draft = %d %s; want 200", freshReviewResponse.Code, freshReviewResponse.Body.String())
	}
	var freshReview execution.PayPalDraftReview
	if err := json.Unmarshal(freshReviewResponse.Body.Bytes(), &freshReview); err != nil {
		t.Fatalf("decode fresh amendment draft review: %v", err)
	}
	assertSyntheticReviewPayloadLine(t, freshReview, "4", "90.00", 360)
	if freshDraft.Items[0].Quantity*90 != 360 || freshDraft.CurrencyCode != "USD" {
		t.Fatalf("fresh amended draft line = %d x %s %s; want 4 x USD 90 = USD 360", freshDraft.Items[0].Quantity, freshDraft.Items[0].UnitAmount, freshDraft.CurrencyCode)
	}
	createdReceipt := createSyntheticDraftThroughAPI(t, handler, freshDraft.OperationID, freshReview.PayloadSHA256, 3)
	activityRows, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("read activity for mounted API Create result: %v", err)
	}
	var resultActivity execution.OperationActivity
	for _, row := range activityRows {
		if row.OperationID == freshDraft.OperationID {
			resultActivity = row
			break
		}
	}
	if resultActivity.OperationID != freshDraft.OperationID || resultActivity.ExecutionStatus != "verified" ||
		resultActivity.ReceiptID == "" {
		t.Fatalf("fresh API Create activity = %+v; want verified operation with a retained execution receipt", resultActivity)
	}
	resultReviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+freshDraft.OperationID+"/result-review", `{"confirm_sensitive_review":true}`)
	var savedResult execution.PayPalVerifiedResultReview
	if resultReviewResponse.Code != http.StatusOK || json.Unmarshal(resultReviewResponse.Body.Bytes(), &savedResult) != nil ||
		savedResult.ExecutionStatus != "verified" || savedResult.ReceiptID != resultActivity.ReceiptID ||
		len(savedResult.Evidence) != 1 || savedResult.Evidence[0].SourceID != amendmentSource.ID ||
		savedResult.Evidence[0].Version != successorAssertion.Version || savedResult.Evidence[0].Quote != amendmentText {
		t.Fatalf("fresh saved result review = %d %+v %s; want exact amended source/assertion and verified receipt", resultReviewResponse.Code, savedResult, resultReviewResponse.Body.String())
	}

	commit := strings.TrimSpace(os.Getenv("BHG_SYNTHETIC_AMENDMENT_REVISION"))
	if commit == "" {
		commit = strings.TrimSpace(os.Getenv("GITHUB_SHA"))
	}
	amendmentEvidence := map[string]any{
		"commit_sha": commit, "workflow": "synthetic-amendment-invalidates-old-draft-approval",
		"test_tag": "bhg_synthetic_integration", "platform": runtime.GOOS + "/" + runtime.GOARCH,
		"scenario":             "synthetic_paypal_draft_approval_invalidated_before_dispatch",
		"initial_operation_id": initialDraft.OperationID, "initial_approval_id": initialApproval.ApprovalID,
		"initial_assertion_id": initialAssertion.ID, "initial_assertion_version": initialAssertion.Version,
		"unrelated_operation_id":     unrelatedDraft.OperationID,
		"unrelated_authority_status": unrelatedReadiness.Status,
		"amendment_source_id":        amendmentSource.ID, "successor_assertion_id": successorAssertion.ID,
		"successor_assertion_version": successorAssertion.Version,
		"correction_draft_id":         correctionDraft.ID, "correction_draft_status": correctionDraft.Status,
		"correction_lineage_history_sha256":     correctionDraft.LineageHistorySHA256,
		"correction_anchor_quote_sha256":        correctionDraft.EvidenceAnchor.QuoteSHA256,
		"correction_requires_owner_review":      correctionDraft.Status == "pending_owner_review",
		"correction_changed_accepted_assertion": correctionDraft.AcceptedAssertionChanged,
		"stale_readiness_status":                staleReadiness.Status, "stale_draft_review_http_status": staleReviewResponse.Code,
		"stale_approval_id_status": staleApproval.Status, "stale_approval_id_blocker": staleApproval.Blockers[0],
		"stale_approval_rejected_before_provider": true,
		"stale_operation_authorization_status":    staleOperation.AuthorizationStatus,
		"stale_operation_execution_status":        staleOperation.ExecutionStatus,
		"stale_operation_attempt_status":          staleOperation.AttemptStatus, "stale_operation_receipt_id": staleOperation.ReceiptID,
		"fresh_operation_id": freshDraft.OperationID, "fresh_operation_result_status": resultActivity.ExecutionStatus,
		"fresh_invoice_id": createdReceipt.ProviderInvoiceID, "fresh_receipt_id": resultActivity.ReceiptID,
		"fresh_receipt_verified":           createdReceipt.ReadbackVerified,
		"fresh_fake_provider_create_calls": 1, "fresh_fake_provider_readback_calls": 1,
		"usd_total": 360, "real_paypal_contacted": false, "fixture_dispatch_gates_only": true,
		"claim_boundary": "tagged synthetic API integration; fake owner ceremony and local fake provider; no installed service, real owner credential, or PayPal request",
	}
	evidenceJSON, err := json.MarshalIndent(amendmentEvidence, "", "  ")
	if err != nil {
		t.Fatalf("marshal synthetic amendment evidence: %v", err)
	}
	t.Logf("synthetic amendment invalidation evidence: %s", evidenceJSON)
	evidencePath := strings.TrimSpace(os.Getenv("BHG_SYNTHETIC_AMENDMENT_EVIDENCE"))
	if evidencePath != "" {
		if err := os.MkdirAll(filepath.Dir(evidencePath), 0o700); err != nil {
			t.Fatalf("create synthetic amendment evidence directory: %v", err)
		}
		if err := os.WriteFile(evidencePath, append(evidenceJSON, '\n'), 0o600); err != nil {
			t.Fatalf("write synthetic amendment evidence: %v", err)
		}
	}
}

func assertSyntheticReviewPayloadLine(t *testing.T, review execution.PayPalDraftReview, quantity, unitAmount string, total int) {
	t.Helper()
	var payload struct {
		Detail struct {
			CurrencyCode string `json:"currency_code"`
		} `json:"detail"`
		Items []struct {
			Quantity   string `json:"quantity"`
			UnitAmount struct {
				CurrencyCode string `json:"currency_code"`
				Value        string `json:"value"`
			} `json:"unit_amount"`
		} `json:"items"`
	}
	if err := json.Unmarshal(review.Payload, &payload); err != nil || payload.Detail.CurrencyCode != "USD" || len(payload.Items) != 1 ||
		payload.Items[0].Quantity != quantity || payload.Items[0].UnitAmount.CurrencyCode != "USD" ||
		payload.Items[0].UnitAmount.Value != unitAmount {
		t.Fatalf("saved reviewed payload line = %+v, decode error %v; want %s x USD %s and USD currency", payload, err, quantity, unitAmount)
	}
	parsedQuantity, quantityErr := strconv.Atoi(payload.Items[0].Quantity)
	parsedUnit, unitErr := strconv.ParseFloat(payload.Items[0].UnitAmount.Value, 64)
	if quantityErr != nil || unitErr != nil || parsedQuantity*int(parsedUnit) != total {
		t.Fatalf("saved reviewed payload total = quantity %q x unit %q, parse errors %v/%v; want USD %d", payload.Items[0].Quantity, payload.Items[0].UnitAmount.Value, quantityErr, unitErr, total)
	}
}
