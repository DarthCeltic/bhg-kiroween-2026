//go:build bhg_synthetic_integration

package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

const (
	syntheticRestartDatabaseEnv     = "BHG_SYNTHETIC_RESTART_DATABASE"
	syntheticRestartEvidenceEnv     = "BHG_SYNTHETIC_RESTART_EVIDENCE_PATH"
	syntheticRestartOperationEnv    = "BHG_SYNTHETIC_RESTART_OPERATION_ID"
	syntheticRestartParentEnv       = "BHG_SYNTHETIC_RESTART_PARENT_PID"
	syntheticRestartMarkerRootEnv   = "BHG_SYNTHETIC_RESTART_MARKER_ROOT"
	syntheticIntegrationRevisionEnv = "BHG_SYNTHETIC_INTEGRATION_REVISION"
)

func syntheticIntegrationRevision() string {
	revision := strings.TrimSpace(os.Getenv(syntheticIntegrationRevisionEnv))
	if revision == "" {
		revision = strings.TrimSpace(os.Getenv("GITHUB_SHA"))
	}
	return revision
}

type syntheticRestartEvidence struct {
	ParentProcessID            int    `json:"parent_process_id"`
	RecoveryProcessID          int    `json:"recovery_process_id"`
	SeparateProcessRecovery    bool   `json:"separate_process_recovery"`
	OperationID                string `json:"operation_id"`
	PayloadSHA256              string `json:"payload_sha256"`
	ResultStatus               string `json:"result_status"`
	AuthorizationStatus        string `json:"authorization_status"`
	AttemptStatus              string `json:"attempt_status"`
	ObservationKind            string `json:"observation_kind"`
	ReceiptID                  string `json:"receipt_id"`
	ApprovalsChecked           int    `json:"approvals_checked"`
	SavedResultReviewRecovered bool   `json:"saved_result_review_recovered"`
	SavedResultQuoteVerified   bool   `json:"saved_result_quote_verified"`
	SavedResultReceiptID       string `json:"saved_result_receipt_id"`
	SourceID                   string `json:"source_id"`
	SourceSHA256               string `json:"source_sha256"`
	AssertionID                string `json:"assertion_id"`
	AssertionVersion           int    `json:"assertion_version"`
	SourceAssertionBindingOK   bool   `json:"source_assertion_binding_recovered"`
	ReceiptVerified            bool   `json:"receipt_verified"`
	ReceiptsChecked            int    `json:"receipts_checked"`
}

// This tagged test substitutes a test-only API authorizer, per-handler
// synthetic readiness snapshot, linked-account manager, and local fake
// provider. It exercises production source, preview, ledger, readback, receipt,
// and activity code; it does not qualify installed owner verification,
// same-user isolation, live dispatch gates, or PayPal.
func TestSyntheticSourceToResultWorkflowPersistsAndRecovers(t *testing.T) {
	if os.Getenv(syntheticRestartDatabaseEnv) != "" {
		collectSyntheticRestartEvidence(t)
		return
	}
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
		t.Fatalf("execution.OpenLedger(synthetic end-to-end workflow): %v", err)
	}
	ledgerOpen := true
	t.Cleanup(func() {
		if ledgerOpen {
			_ = ledger.Close()
		}
	})
	handler := newSyntheticSourceToResultHandler(store, ledger)
	installSyntheticDispatchReadinessFixtureForTest(t, handler)

	contractText := "Synthetic agreement: USD 75.25 per hour for two service hours."
	source, sourceEventID, sourceEventPayloadSHA256 := importWorkflowEventAsSource(t, handler, contractText)
	if source.Origin == nil || source.Origin.Type != "event" || source.Origin.ID != sourceEventID ||
		source.Origin.PayloadSHA256 != sourceEventPayloadSHA256 || source.ProjectID != "" || source.AgreementID != "" {
		t.Fatalf("source from queued event = %+v; want exact event origin and no invented project/agreement scope", source)
	}
	span := createWorkflowSpan(t, handler, source.ID, len(contractText))
	assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if imported := syncWorkflowSource(t, handler, source.ID, "pending"); imported.Source.SourceID != source.ID {
		t.Fatalf("source-frontier import of event evidence = %+v, want the same untrusted event source", imported)
	}
	classification := classifyWorkflowSource(t, handler, source.ID, assertion)
	if classification.SourceID != source.ID || classification.ClassificationVersion != 1 ||
		classification.ProjectID != "project-synthetic" || classification.AgreementID != "agreement-synthetic" {
		t.Fatalf("event source classification = %+v; want explicit exact project and agreement scope", classification)
	}
	if extracted := completeWorkflowSourceExtraction(t, handler, source.ID); extracted.ExtractionState != "extracted" {
		t.Fatalf("event source extraction completion = %+v; want explicit extracted state", extracted)
	}
	if imported := syncWorkflowSource(t, handler, source.ID, "extracted"); imported.AssertionVersionsLinked != 1 || imported.Source.SourceID != source.ID {
		t.Fatalf("source-frontier import = %+v, want one exact accepted assertion linked", imported)
	}

	draft := validPreviewRequest(assertion)
	preview := previewWorkflowDraft(t, handler, draft)
	if preview.CanApprove || preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 ||
		preview.Preview.PayloadSHA256 == "" || preview.Preview.CandidateOperationID == "" {
		t.Fatalf("synthetic exact preview = can_approve %t frontier %q blockers %+v; want a complete preview still held behind unqualified approval gates", preview.CanApprove, preview.SourceFrontierStatus, preview.BlockingSources)
	}
	draft.OperationID = preview.Preview.CandidateOperationID
	reservationBody := mustMarshalWorkflowJSON(t, invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	})
	reservation := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", reservationBody)
	if reservation.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/execution/drafts/reserve(synthetic journey) = %d %s, want 201", reservation.Code, reservation.Body.String())
	}
	var localReceipt execution.PayPalDraftReservationReceipt
	if err := json.Unmarshal(reservation.Body.Bytes(), &localReceipt); err != nil {
		t.Fatalf("decode local draft reservation: %v", err)
	}
	if localReceipt.OperationID != draft.OperationID || localReceipt.PayloadSHA256 != preview.Preview.PayloadSHA256 ||
		localReceipt.ApprovalCreated || localReceipt.ProviderContacted || !localReceipt.SyntheticOnlyConfirmed {
		t.Fatalf("local review receipt = %+v, want exact payload and no approval/provider contact before test execution", localReceipt)
	}

	reviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if reviewResponse.Code != http.StatusOK || !strings.Contains(reviewResponse.Body.String(), preview.Preview.PayloadSHA256) ||
		!strings.Contains(reviewResponse.Body.String(), assertion.ID) || !strings.Contains(reviewResponse.Body.String(), `"can_approve":false`) {
		t.Fatalf("POST /api/v1/execution/operations/{id}/draft-review = %d %s, want exact saved review and blocked approval", reviewResponse.Code, reviewResponse.Body.String())
	}
	var draftReview execution.PayPalDraftReview
	if err := json.Unmarshal(reviewResponse.Body.Bytes(), &draftReview); err != nil {
		t.Fatalf("decode exact synthetic draft review: %v", err)
	}
	approvalReceipt, approvalNonce := verifySyntheticDraftApprovalAPI(t, handler, draft.OperationID, draftReview)
	if approvalReceipt.OperationID != draft.OperationID || approvalReceipt.ApprovalID == "" || approvalNonce == "" {
		t.Fatalf("owner approval operation/id/nonce = %q/%q/%t, want the same reserved operation and one test-only nonce", approvalReceipt.OperationID, approvalReceipt.ApprovalID, approvalNonce != "")
	}
	approvalReadinessResponse := apiJSON(t, handler, http.MethodGet,
		"/api/v1/execution/operations/"+draft.OperationID+"/approval-readiness", "")
	if approvalReadinessResponse.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/execution/operations/{id}/approval-readiness before execution = %d %s, want 200", approvalReadinessResponse.Code, approvalReadinessResponse.Body.String())
	}
	var approvalReadiness execution.ExactActionApprovalReadiness
	if err := json.Unmarshal(approvalReadinessResponse.Body.Bytes(), &approvalReadiness); err != nil {
		t.Fatalf("decode ledger-backed exact approval readiness: %v", err)
	}
	if approvalReadiness.OperationID != draft.OperationID || approvalReadiness.Status != "current" || !approvalReadiness.Current ||
		!approvalReadiness.OwnerProofVerified || approvalReadiness.ApprovalID != approvalReceipt.ApprovalID ||
		!approvalReadiness.ReadOnly || approvalReadiness.ProviderWritesEnabled || len(approvalReadiness.Blockers) != 0 {
		t.Fatalf("ledger-backed approval readiness before execution = %+v; want this exact proof verified current with provider writes disabled", approvalReadiness)
	}

	result, err := execution.CompleteApprovedSyntheticDraftForIntegrationTest(ctx, ledger, draft.OperationID, approvalReceipt.ApprovalID, approvalNonce, true)
	if err != nil {
		t.Fatalf("dispatch the exact API-approved operation through test-only fake provider: %v", err)
	}
	if !result.TestOnly || result.CreateCalls != 1 || result.ReadbackCalls != 1 || result.ProviderStatus != "DRAFT" ||
		result.PayloadSHA256 != preview.Preview.PayloadSHA256 || result.Activity.ExecutionStatus != "verified" ||
		result.Activity.ReceiptID == "" || !result.ReceiptVerification.Verified || result.ReceiptVerification.ReceiptsChecked != 1 ||
		result.ReceiptVerification.ApprovalsChecked != 1 {
		t.Fatalf("fake provider result = %+v, want the same approved operation, one exact create/readback, one owner proof, and one verified receipt", result)
	}
	consumedReadinessResponse := apiJSON(t, handler, http.MethodGet,
		"/api/v1/execution/operations/"+draft.OperationID+"/approval-readiness", "")
	if consumedReadinessResponse.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/execution/operations/{id}/approval-readiness after execution = %d %s, want 200", consumedReadinessResponse.Code, consumedReadinessResponse.Body.String())
	}
	var consumedReadiness execution.ExactActionApprovalReadiness
	if err := json.Unmarshal(consumedReadinessResponse.Body.Bytes(), &consumedReadiness); err != nil {
		t.Fatalf("decode consumed ledger-backed approval readiness: %v", err)
	}
	if consumedReadiness.OperationID != draft.OperationID || consumedReadiness.Status != "consumed" || consumedReadiness.Current ||
		!consumedReadiness.OwnerProofVerified || consumedReadiness.ProviderWritesEnabled || len(consumedReadiness.Blockers) == 0 {
		t.Fatalf("ledger-backed approval readiness after execution = %+v; want consumed one-use proof and provider writes disabled", consumedReadiness)
	}

	changedText := []byte("Synthetic agreement revision: USD 80.00 per hour for two service hours.")
	changedSource, err := store.ImportWithScope(changedText, "synthetic-agreement-revision.txt", "text/plain; charset=utf-8", "", "", "")
	if err != nil {
		t.Fatalf("ImportWithScope(source revision for Watch impact): %v", err)
	}
	if _, err := store.DeclareSourcePredecessor(changedSource.ID, source.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(source revision): %v", err)
	}
	impactResponse := apiJSON(t, handler, http.MethodGet,
		"/api/v1/sources/"+source.ID+"/compare/"+changedSource.ID+"/impact", "")
	if impactResponse.Code != http.StatusOK {
		t.Fatalf("GET source impact preview after synthetic result = %d %s, want 200", impactResponse.Code, impactResponse.Body.String())
	}
	var impactPreview sourceImpactPreview
	if err := json.Unmarshal(impactResponse.Body.Bytes(), &impactPreview); err != nil {
		t.Fatalf("decode source impact preview after synthetic result: %v", err)
	}
	if impactPreview.ContentStatus != "changed" || !impactPreview.Complete || impactPreview.SemanticImpactAssessed ||
		impactPreview.SourceTextIncluded || impactPreview.ProviderWritesEnabled || !impactPreview.ProposalOnly ||
		len(impactPreview.AffectedAssertions) != 1 || impactPreview.AffectedAssertions[0].AssertionID != assertion.ID ||
		len(impactPreview.AffectedOperations) != 1 || impactPreview.AffectedOperations[0].OperationID != draft.OperationID ||
		impactPreview.AffectedOperations[0].AuthorizationStatus != "consumed" || impactPreview.AffectedOperations[0].ExecutionStatus != "verified" ||
		len(impactPreview.AffectedOperations[0].Evidence) != 1 || !impactPreview.AffectedOperations[0].Evidence[0].CurrentVersionMatch ||
		!impactPreview.AffectedOperations[0].Evidence[0].CurrentSourceMatch {
		t.Fatalf("source impact preview = %+v; want the one completed operation connected to its exact source/assertion reference without a semantic or write claim", impactPreview)
	}

	if err := ledger.Close(); err != nil {
		t.Fatalf("close execution ledger before recovery: %v", err)
	}
	ledgerOpen = false
	parentProcessID := os.Getpid()
	recoveryPath := filepath.Join(testRoot, "synthetic-process-recovery.json")
	command := exec.Command(os.Args[0], "-test.run=^TestSyntheticSourceToResultWorkflowPersistsAndRecovers$")
	command.Env = syntheticRestartEnvironment(databasePath, markerRoot, recoveryPath, draft.OperationID, parentProcessID)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("separate-process recovery test failed: %v\n%s", err, output)
	}
	recoveryBytes, err := os.ReadFile(recoveryPath)
	if err != nil {
		t.Fatalf("read separate-process recovery evidence: %v; subprocess output: %s", err, output)
	}
	var recovered syntheticRestartEvidence
	if err := json.Unmarshal(recoveryBytes, &recovered); err != nil {
		t.Fatalf("decode separate-process recovery evidence: %v", err)
	}
	if recovered.ParentProcessID != parentProcessID || recovered.RecoveryProcessID == 0 || recovered.RecoveryProcessID == parentProcessID ||
		recovered.OperationID != draft.OperationID || recovered.PayloadSHA256 != preview.Preview.PayloadSHA256 ||
		recovered.ResultStatus != "verified" || recovered.AuthorizationStatus != "consumed" ||
		recovered.AttemptStatus != "verified" || recovered.ObservationKind != "readback" || recovered.ReceiptID == "" ||
		!recovered.SavedResultReviewRecovered || !recovered.SavedResultQuoteVerified || recovered.SavedResultReceiptID != recovered.ReceiptID ||
		recovered.ApprovalsChecked != 1 ||
		recovered.SourceID != source.ID || recovered.SourceSHA256 != source.SHA256 ||
		recovered.AssertionID != assertion.ID || recovered.AssertionVersion != assertion.Version ||
		!recovered.SourceAssertionBindingOK || !recovered.ReceiptVerified || recovered.ReceiptsChecked != 1 {
		t.Fatalf("separate-process recovered operation = %+v; want matching nonempty source, assertion, result, and verified receipt", recovered)
	}

	evidenceJSON, err := json.Marshal(struct {
		Commit                    string `json:"commit"`
		Workflow                  string `json:"workflow"`
		TestTag                   string `json:"test_tag"`
		Platform                  string `json:"platform"`
		SourceID                  string `json:"source_id"`
		SourceSHA256              string `json:"source_sha256"`
		AssertionID               string `json:"assertion_id"`
		AssertionVersion          int    `json:"assertion_version"`
		EvidenceBindingRecovered  bool   `json:"source_assertion_binding_recovered"`
		OperationID               string `json:"operation_id"`
		PayloadSHA256             string `json:"payload_sha256"`
		ResultStatus              string `json:"result_status"`
		ReceiptID                 string `json:"receipt_id"`
		ApprovalOperationID       string `json:"owner_approval_operation_id"`
		ApprovalID                string `json:"owner_approval_id"`
		ApprovalAPIRoutePassed    bool   `json:"owner_approval_api_route_passed"`
		ApprovalReadinessCurrent  bool   `json:"approval_readiness_current_route_passed"`
		ApprovalReadinessConsumed bool   `json:"approval_readiness_consumed_route_passed"`
		ApprovalPersisted         bool   `json:"owner_approval_persisted"`
		ApprovalsChecked          int    `json:"approvals_checked"`
		ApprovalProviderContact   bool   `json:"approval_provider_contacted"`
		SavedResultReviewAPI      bool   `json:"saved_result_review_api_recovered"`
		SavedResultQuoteVerified  bool   `json:"saved_result_quote_verified"`
		SavedResultReceiptID      string `json:"saved_result_receipt_id"`
		RestartRecover            bool   `json:"restart_recovered_nonempty_result"`
		ProviderCalls             int    `json:"fake_provider_create_calls"`
		ReadbackCalls             int    `json:"fake_provider_readback_calls"`
		GateFixtures              bool   `json:"synthetic_dispatch_gate_fixtures_only"`
		ParentProcessID           int    `json:"parent_process_id"`
		RecoveryProcessID         int    `json:"recovery_process_id"`
		SeparateProcessRecovery   bool   `json:"separate_process_recovery"`
		ServiceRestartQualified   bool   `json:"service_restart_qualified"`
		WatchImpactPreviewPassed  bool   `json:"watch_impact_preview_passed"`
		WatchAffectedAssertions   int    `json:"watch_potentially_affected_assertions"`
		WatchAffectedOperations   int    `json:"watch_potentially_affected_operations"`
		WatchOperationMatches     bool   `json:"watch_operation_matches_persisted_evidence"`
		SourceEventID             string `json:"source_event_id"`
		SourceEventPayloadSHA256  string `json:"source_event_payload_sha256"`
		SourceEventBodySHA256     string `json:"source_event_body_sha256"`
		EventImportConfirmed      bool   `json:"event_import_confirmed"`
		ClaimBoundary             string `json:"claim_boundary"`
	}{
		Commit: syntheticIntegrationRevision(), Workflow: "synthetic-source-to-result",
		TestTag: "bhg_synthetic_integration", Platform: runtime.GOOS + "/" + runtime.GOARCH,
		SourceID: recovered.SourceID, SourceSHA256: recovered.SourceSHA256,
		AssertionID: recovered.AssertionID, AssertionVersion: recovered.AssertionVersion,
		EvidenceBindingRecovered: recovered.SourceAssertionBindingOK,
		OperationID:              result.OperationID, PayloadSHA256: result.PayloadSHA256,
		ResultStatus: recovered.ResultStatus, ReceiptID: recovered.ReceiptID,
		ApprovalOperationID: approvalReceipt.OperationID, ApprovalID: approvalReceipt.ApprovalID,
		ApprovalAPIRoutePassed: true, ApprovalReadinessCurrent: approvalReadiness.Current && approvalReadiness.Status == "current",
		ApprovalReadinessConsumed: !consumedReadiness.Current && consumedReadiness.Status == "consumed",
		ApprovalPersisted:         approvalReceipt.OperationID == result.OperationID && result.ReceiptVerification.ApprovalsChecked == 1,
		ApprovalsChecked:          recovered.ApprovalsChecked, ApprovalProviderContact: approvalReceipt.ProviderContacted,
		RestartRecover:       true,
		SavedResultReviewAPI: recovered.SavedResultReviewRecovered, SavedResultQuoteVerified: recovered.SavedResultQuoteVerified,
		SavedResultReceiptID: recovered.SavedResultReceiptID,
		ProviderCalls:        result.CreateCalls, ReadbackCalls: result.ReadbackCalls, GateFixtures: true,
		ParentProcessID: recovered.ParentProcessID, RecoveryProcessID: recovered.RecoveryProcessID,
		SeparateProcessRecovery: recovered.SeparateProcessRecovery,
		ServiceRestartQualified: false,
		WatchImpactPreviewPassed: impactPreview.ContentStatus == "changed" && impactPreview.Complete && !impactPreview.SemanticImpactAssessed &&
			!impactPreview.SourceTextIncluded && !impactPreview.ProviderWritesEnabled && impactPreview.ProposalOnly,
		WatchAffectedAssertions: len(impactPreview.AffectedAssertions), WatchAffectedOperations: len(impactPreview.AffectedOperations),
		WatchOperationMatches: len(impactPreview.AffectedOperations) == 1 && impactPreview.AffectedOperations[0].OperationID == result.OperationID &&
			len(impactPreview.AffectedOperations[0].Evidence) == 1 && impactPreview.AffectedOperations[0].Evidence[0].CurrentVersionMatch &&
			impactPreview.AffectedOperations[0].Evidence[0].CurrentSourceMatch,
		SourceEventID: sourceEventID, SourceEventPayloadSHA256: sourceEventPayloadSHA256,
		SourceEventBodySHA256: source.SHA256, EventImportConfirmed: source.Origin != nil && source.Origin.ID == sourceEventID,
		ClaimBoundary: "tagged test only; separate test process, fake authorizer, fixture-only dispatch gates, and local fake provider; no installed-service restart, real owner authentication, provider contact, or gate qualification",
	})
	if err != nil {
		t.Fatalf("encode synthetic integration evidence: %v", err)
	}
	t.Logf("synthetic integration evidence: %s", evidenceJSON)
	if evidencePath := os.Getenv("BHG_SYNTHETIC_INTEGRATION_EVIDENCE"); evidencePath != "" {
		if err := os.MkdirAll(filepath.Dir(evidencePath), 0o700); err != nil {
			t.Fatalf("create synthetic evidence directory: %v", err)
		}
		if err := os.WriteFile(evidencePath, evidenceJSON, 0o600); err != nil {
			t.Fatalf("write synthetic integration evidence: %v", err)
		}
	}
}

func importWorkflowEventAsSource(t *testing.T, handler http.Handler, body string) (evidence.Source, string, string) {
	t.Helper()
	eventRequest := mustMarshalWorkflowJSON(t, map[string]string{
		"kind": "agreement.amended", "source": "local.manual",
		"external_id": "synthetic-agreement-amendment-001", "subject": "Synthetic hourly-rate agreement",
		"body": body,
	})
	eventResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/events", eventRequest)
	if eventResponse.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/events(synthetic source) = %d %s, want 201", eventResponse.Code, eventResponse.Body.String())
	}
	var receipt agentcontext.WakeReceipt
	if err := json.Unmarshal(eventResponse.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode queued synthetic source event: %v", err)
	}
	if receipt.Event.ID == "" || receipt.Event.Body != body || receipt.Event.Trust != "untrusted_event_content" ||
		receipt.Event.PayloadHash == "" || len(receipt.WakeRequests) == 0 {
		t.Fatalf("queued synthetic source event = %+v; want exact untrusted body and at least one wake request", receipt)
	}

	previewResponse := apiJSON(t, handler, http.MethodGet,
		"/api/v1/events/"+receipt.Event.ID+"/evidence-preview", "")
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("GET event Evidence preview = %d %s, want 200", previewResponse.Code, previewResponse.Body.String())
	}
	var preview eventEvidencePreviewResponse
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode exact event Evidence preview: %v", err)
	}
	if preview.EventID != receipt.Event.ID || preview.Body != body || preview.EventPayloadSHA256 != receipt.Event.PayloadHash ||
		preview.BodySHA256 == "" || !preview.SessionOnly || preview.ModelPromptPrepared || preview.Scope != "unclassified; no project or agreement ID" {
		t.Fatalf("event Evidence preview = %+v; want same event, exact body, unclassified session-only source, and no model prompt", preview)
	}

	requestBody := mustMarshalWorkflowJSON(t, eventEvidenceImportRequest{
		EventPayloadSHA256: preview.EventPayloadSHA256, BodySHA256: preview.BodySHA256,
	})
	importResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/events/"+receipt.Event.ID+"/evidence-source", requestBody)
	if importResponse.Code != http.StatusCreated {
		t.Fatalf("POST event Evidence import = %d %s, want 201", importResponse.Code, importResponse.Body.String())
	}
	var imported eventEvidenceImportResponse
	if err := json.Unmarshal(importResponse.Body.Bytes(), &imported); err != nil {
		t.Fatalf("decode imported event Evidence source: %v", err)
	}
	if !imported.Created || imported.Source.Origin == nil || imported.Source.Origin.ID != receipt.Event.ID ||
		imported.Source.Origin.PayloadSHA256 != receipt.Event.PayloadHash || imported.Source.SHA256 != preview.BodySHA256 ||
		imported.Source.ProjectID != "" || imported.Source.AgreementID != "" {
		t.Fatalf("event Evidence import = %+v; want exact event/body digests and unclassified scope", imported)
	}
	return imported.Source, receipt.Event.ID, receipt.Event.PayloadHash
}

func completeWorkflowSourceExtraction(t *testing.T, handler http.Handler, sourceID string) execution.SourceFrontierEntry {
	t.Helper()
	response := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/source-frontier/"+sourceID+"/extraction",
		`{"confirm_synthetic_only":true,"confirm_extracted":true}`)
	if response.Code != http.StatusOK {
		t.Fatalf("POST synthetic source extraction completion = %d %s, want 200", response.Code, response.Body.String())
	}
	var entry execution.SourceFrontierEntry
	if err := json.Unmarshal(response.Body.Bytes(), &entry); err != nil {
		t.Fatalf("decode source extraction completion: %v", err)
	}
	return entry
}

func verifySyntheticDraftApprovalAPI(t *testing.T, handler http.Handler, operationID string, review execution.PayPalDraftReview) (execution.PayPalDraftApprovalReceipt, string) {
	return verifySyntheticDraftApprovalAPIWithApprovalCount(t, handler, operationID, review, 1)
}

func verifySyntheticDraftApprovalAPIWithApprovalCount(t *testing.T, handler http.Handler, operationID string, review execution.PayPalDraftReview, expectedApprovalCount int) (execution.PayPalDraftApprovalReceipt, string) {
	t.Helper()
	api := handler.(*closeableHandler).api
	api.ownerVerification = &syntheticDraftApprovalCeremony{challenges: authority.NewOwnerChallengeStore()}
	identity, ok := api.paypalIdentity.(*syntheticSourceToResultIdentity)
	if !ok {
		t.Fatal("synthetic approval integration requires the tagged account-bound adapter")
	}
	path := "/api/v1/execution/operations/" + operationID

	optionsResponse := apiJSON(t, handler, http.MethodPost, path+"/approval/options", `{"confirm_exact_action":true}`)
	if optionsResponse.Code != http.StatusCreated {
		t.Fatalf("prepare exact draft owner challenge = %d %s", optionsResponse.Code, optionsResponse.Body.String())
	}
	var options ownerauth.ActionOptions
	if err := json.Unmarshal(optionsResponse.Body.Bytes(), &options); err != nil {
		t.Fatalf("decode exact owner challenge: %v", err)
	}
	if options.CeremonyID == "" || options.Action.AccountIdentity != review.AccountReference ||
		options.Action.ActionID != "paypal-draft-approval:"+operationID ||
		options.Action.PayloadSHA256 != review.PayloadSHA256 || options.Action.EvidenceSHA256 != review.EvidenceSHA256 ||
		options.ActionSHA256 == "" || string(options.Payload) != string(review.Payload) {
		t.Fatalf("challenge did not show the exact saved draft: options=%+v review=%+v", options, review)
	}
	actionDigest, err := options.Action.DigestSHA256()
	if err != nil || actionDigest != options.ActionSHA256 {
		t.Fatalf("displayed owner action digest = %q, %v; challenge digest = %q", actionDigest, err, options.ActionSHA256)
	}

	completeResponse := apiJSON(t, handler, http.MethodPost, path+"/approval/complete", mustMarshalWorkflowJSON(t, map[string]any{
		"ceremony_id": options.CeremonyID, "assertion": json.RawMessage(`{"test":"synthetic-owner-assertion"}`),
	}))
	if completeResponse.Code != http.StatusCreated {
		t.Fatalf("complete exact draft owner challenge = %d %s", completeResponse.Code, completeResponse.Body.String())
	}
	var receipt execution.PayPalDraftApprovalReceipt
	if err := json.Unmarshal(completeResponse.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode exact approval receipt: %v", err)
	}
	if receipt.OperationID != operationID || receipt.ApprovalID == "" || receipt.Authorization != "approved" ||
		receipt.Execution != "pending" || receipt.ProviderContacted || receipt.DispatchReadiness.ProviderWritesEnabled ||
		receipt.DispatchReadiness.TrustedEvaluatorsConnected || len(receipt.DispatchReadiness.Gates) != 6 {
		t.Fatalf("approval API receipt = %+v; want durable approval with provider writes still disabled", receipt)
	}
	for _, gate := range receipt.DispatchReadiness.Gates {
		if gate.Status == "qualified" {
			t.Fatalf("synthetic owner proof unexpectedly qualified execution ledger gate %q", gate.Code)
		}
	}
	verification := apiJSON(t, handler, http.MethodGet, "/api/v1/execution/receipts/verify", "")
	var chain executionReceiptVerificationResponse
	if verification.Code != http.StatusOK || json.Unmarshal(verification.Body.Bytes(), &chain) != nil ||
		!chain.Verified || chain.ApprovalsChecked != expectedApprovalCount || chain.ReceiptsChecked != 0 {
		t.Fatalf("verify exact approval receipt chain = %d %+v %s; want %d durable proof(s) and no provider receipt", verification.Code, chain, verification.Body.String(), expectedApprovalCount)
	}
	if identity.ledger == nil || identity.lastApprovalOperationID != operationID ||
		identity.lastApprovalID != receipt.ApprovalID || identity.lastApprovalNonce == "" {
		t.Fatalf("test-only approval adapter captured operation/id/nonce = %q/%q/%t; want this exact API-approved draft", identity.lastApprovalOperationID, identity.lastApprovalID, identity.lastApprovalNonce != "")
	}
	return receipt, identity.lastApprovalNonce
}

func installSyntheticDispatchReadinessFixtureForTest(t *testing.T, handler http.Handler) {
	t.Helper()
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatalf("synthetic dispatch readiness fixture requires the closeable API handler; got %T", handler)
	}
	readiness := execution.ReadDispatchReadiness()
	now := time.Now().UTC()
	for index := range readiness.Gates {
		gate := &readiness.Gates[index]
		if gate.Code == "approver_authority" || gate.Code == "exact_action_approved" || gate.Code == "durable_reconciliation_ready" {
			continue
		}
		var evaluatorID, evidenceType string
		switch gate.Code {
		case "adapter_qualified":
			evaluatorID, evidenceType = "paypal_adapter_qualification_v1", "paypal_sandbox_adapter_qualification"
		case "provider_permission":
			evaluatorID, evidenceType = "paypal_account_permission_v1", "paypal_connected_account_permission"
		case "user_capability":
			evaluatorID, evidenceType = execution.DispatchGateEvaluatorUserCapability, "bhg_user_capability"
		default:
			t.Fatalf("unexpected dispatch gate in synthetic readiness fixture: %q", gate.Code)
		}
		digest := sha256.Sum256([]byte("bhg synthetic integration prerequisite receipt v1:" + gate.Code))
		checkedAt := now
		evidence := execution.DispatchGateEvidence{
			GateCode: gate.Code, Type: evidenceType, Label: "Synthetic integration prerequisite",
			Summary:        "Test-only readiness fixture; not live PayPal or installed owner evidence.",
			ReceiptID:      "synthetic-api-prerequisite-" + gate.Code,
			EvidenceSHA256: hex.EncodeToString(digest[:]), CheckedAt: &checkedAt,
		}
		if !execution.ApplyDispatchGateEvaluation(gate, execution.DispatchGateEvaluation{
			GateCode: gate.Code, EvaluatorID: evaluatorID, Outcome: execution.DispatchGateEvaluationQualified,
			Reason: "Synthetic integration fixture only; no live qualification is claimed.", EvaluatedAt: now,
			Evidence: &evidence,
		}, now) {
			t.Fatalf("apply synthetic prerequisite fixture for %q failed: %s", gate.Code, gate.Reason)
		}
	}
	setSyntheticDispatchReadinessForTest(closeable.api, readiness)
	t.Cleanup(func() { clearSyntheticDispatchReadinessForTest(closeable.api) })
	response := apiJSON(t, handler, http.MethodGet, "/api/v1/execution/gates", "")
	var exposed execution.DispatchReadiness
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &exposed) != nil {
		t.Fatalf("GET synthetic per-handler dispatch readiness = %d %s; want 200", response.Code, response.Body.String())
	}
	assertSyntheticPreChallengeReadiness(t, exposed)
}

func assertSyntheticPreChallengeReadiness(t *testing.T, readiness execution.DispatchReadiness) {
	t.Helper()
	if readiness.Operation != "invoice.draft.create" || readiness.Environment != execution.SandboxEnvironment ||
		readiness.ProviderWritesEnabled || readiness.TrustedEvaluatorsConnected || len(readiness.Gates) != 6 {
		t.Fatalf("synthetic pre-challenge readiness = %+v; want six gates, writes/evaluator connection off", readiness)
	}
	qualified := map[string]bool{
		"adapter_qualified": true, "provider_permission": true, "user_capability": true,
	}
	for _, gate := range readiness.Gates {
		if qualified[gate.Code] {
			if gate.Status != "qualified" || len(gate.Evidence) != 1 || gate.Evidence[0].GateCode != gate.Code ||
				!strings.HasPrefix(gate.Evidence[0].ReceiptID, "synthetic-api-prerequisite-") ||
				!strings.Contains(gate.Evidence[0].Summary, "Test-only") {
				t.Fatalf("synthetic gate %q = %+v; want one explicit synthetic fixture receipt", gate.Code, gate)
			}
			delete(qualified, gate.Code)
			continue
		}
		if (gate.Code == "approver_authority" || gate.Code == "exact_action_approved" || gate.Code == "durable_reconciliation_ready") &&
			(gate.Status == "qualified" || len(gate.Evidence) != 0) {
			t.Fatalf("unexpected synthetic pre-challenge gate state: %+v", gate)
		}
	}
	if len(qualified) != 0 {
		t.Fatalf("synthetic pre-challenge readiness omitted qualified fixture gates: %v", qualified)
	}
}

func createSyntheticDraftThroughAPI(t *testing.T, handler http.Handler, operationID string, expectedPayloadSHA256 string, expectedApprovalCount int) execution.PayPalDraftCreateReceipt {
	t.Helper()
	api := handler.(*closeableHandler).api
	api.ownerVerification = &syntheticDraftApprovalCeremony{challenges: authority.NewOwnerChallengeStore()}
	operationPath := "/api/v1/execution/operations/" + operationID
	optionsResponse := apiJSON(t, handler, http.MethodPost, operationPath+"/approval/options", `{"confirm_exact_action":true}`)
	if optionsResponse.Code != http.StatusCreated {
		t.Fatalf("prepare exact owner challenge for mounted Create route = %d %s", optionsResponse.Code, optionsResponse.Body.String())
	}
	var options ownerauth.ActionOptions
	if err := json.Unmarshal(optionsResponse.Body.Bytes(), &options); err != nil || options.CeremonyID == "" || options.Action.PayloadSHA256 != expectedPayloadSHA256 {
		t.Fatalf("mounted Create route challenge = %+v, decode error %v; want exact operation/payload", options, err)
	}
	createResponse := apiJSON(t, handler, http.MethodPost, operationPath+"/create/complete", mustMarshalWorkflowJSON(t, map[string]any{
		"ceremony_id": options.CeremonyID, "assertion": json.RawMessage(`{"test":"synthetic-owner-assertion"}`),
	}))
	if createResponse.Code != http.StatusCreated {
		t.Fatalf("POST /create/complete for synthetic operation %s = %d %s; want one successful testkit Create/readback", operationID, createResponse.Code, createResponse.Body.String())
	}
	var receipt execution.PayPalDraftCreateReceipt
	if err := json.Unmarshal(createResponse.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode mounted synthetic Create receipt: %v", err)
	}
	if receipt.OperationID != operationID || receipt.ApprovalID == "" || receipt.ProviderInvoiceID == "" ||
		receipt.ProviderStatus != "DRAFT" || !receipt.ReadbackVerified || !receipt.ProviderContacted ||
		receipt.PayloadSHA256 != expectedPayloadSHA256 {
		t.Fatalf("mounted synthetic Create receipt = %+v; want exact operation/payload, one DRAFT and verified readback", receipt)
	}
	identity, ok := api.paypalIdentity.(*syntheticSourceToResultIdentity)
	if !ok {
		t.Fatalf("mounted Create adapter = %T; want synthetic integration identity", api.paypalIdentity)
	}
	if identity.createCalls != 1 || identity.readbackCalls != 1 ||
		identity.lastApprovalOperationID != operationID || identity.lastApprovalID != receipt.ApprovalID {
		t.Fatalf("mounted Create fake call/approval state = create/readback %d/%d, approval %s/%s; want one each for this exact action", identity.createCalls, identity.readbackCalls, identity.lastApprovalOperationID, identity.lastApprovalID)
	}
	verificationResponse := apiJSON(t, handler, http.MethodGet, "/api/v1/execution/receipts/verify", "")
	var verification executionReceiptVerificationResponse
	if verificationResponse.Code != http.StatusOK || json.Unmarshal(verificationResponse.Body.Bytes(), &verification) != nil ||
		!verification.Verified || verification.ApprovalsChecked != expectedApprovalCount || verification.ReceiptsChecked != 1 {
		t.Fatalf("mounted Create receipt-chain verification = %d %+v %s; want %d durable approval(s) and one verified result receipt", verificationResponse.Code, verification, verificationResponse.Body.String(), expectedApprovalCount)
	}
	return receipt
}

func collectSyntheticRestartEvidence(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	databasePath := os.Getenv(syntheticRestartDatabaseEnv)
	markerRoot := os.Getenv(syntheticRestartMarkerRootEnv)
	operationID := os.Getenv(syntheticRestartOperationEnv)
	evidencePath := os.Getenv(syntheticRestartEvidenceEnv)
	parentProcessID, parentErr := strconv.Atoi(os.Getenv(syntheticRestartParentEnv))
	if databasePath == "" || markerRoot == "" || operationID == "" || evidencePath == "" || parentErr != nil || parentProcessID == 0 {
		t.Fatal("separate-process recovery environment is incomplete")
	}
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRoot(databasePath, markerRoot)
	if err != nil {
		t.Fatalf("open execution ledger in recovery process: %v", err)
	}
	defer func() { _ = ledger.Close() }()
	sourceBindings, err := execution.VerifySyntheticDraftEvidenceAfterRestartForIntegrationTest(ctx, ledger, operationID)
	if err != nil || len(sourceBindings) != 1 {
		t.Fatalf("verify persisted source/assertion evidence in recovery process = %+v, %v", sourceBindings, err)
	}
	handler := newSyntheticSourceToResultHandler(evidence.NewStore(), ledger)
	activityResponse := apiJSON(t, handler, http.MethodGet, "/api/v1/execution/operations", "")
	if activityResponse.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/execution/operations in recovery process = %d %s", activityResponse.Code, activityResponse.Body.String())
	}
	var activity executionActivityResponse
	if err := json.Unmarshal(activityResponse.Body.Bytes(), &activity); err != nil {
		t.Fatalf("decode operation activity in recovery process: %v", err)
	}
	var operation execution.OperationActivity
	for _, item := range activity.Operations {
		if item.OperationID == operationID {
			operation = item
			break
		}
	}
	if operation.OperationID != operationID || operation.ExecutionStatus != "verified" || operation.ReceiptID == "" {
		t.Fatalf("operation activity in recovery process = %+v; want recovered verified result", operation)
	}
	resultReviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+operationID+"/result-review", `{"confirm_sensitive_review":true}`)
	if resultReviewResponse.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/execution/operations/{id}/result-review in recovery process = %d %s", resultReviewResponse.Code, resultReviewResponse.Body.String())
	}
	var savedResultReview execution.PayPalVerifiedResultReview
	if err := json.Unmarshal(resultReviewResponse.Body.Bytes(), &savedResultReview); err != nil {
		t.Fatalf("decode saved synthetic result review in recovery process: %v", err)
	}
	if savedResultReview.OperationID != operationID || savedResultReview.ExecutionStatus != "verified" ||
		!savedResultReview.ReadOnly || !savedResultReview.SyntheticOnlyConfirmed || !savedResultReview.ReceiptChainVerified ||
		!savedResultReview.HistoricalSnapshot || savedResultReview.ReceiptID != operation.ReceiptID ||
		len(savedResultReview.Evidence) != 1 || savedResultReview.Evidence[0].SourceID != sourceBindings[0].SourceID ||
		savedResultReview.Evidence[0].SourceSHA256 != sourceBindings[0].SourceSHA256 ||
		savedResultReview.Evidence[0].AssertionID != sourceBindings[0].AssertionID ||
		savedResultReview.Evidence[0].Version != sourceBindings[0].Version ||
		savedResultReview.Evidence[0].Quote != "Synthetic agreement: USD 75.25 per hour for two service hours." {
		t.Fatalf("saved result review in recovery process = %+v; want exact historical synthetic payload, evidence, and verified receipt", savedResultReview)
	}
	verificationResponse := apiJSON(t, handler, http.MethodGet, "/api/v1/execution/receipts/verify", "")
	if verificationResponse.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/execution/receipts/verify in recovery process = %d %s", verificationResponse.Code, verificationResponse.Body.String())
	}
	var verification executionReceiptVerificationResponse
	if err := json.Unmarshal(verificationResponse.Body.Bytes(), &verification); err != nil || !verification.Verified ||
		verification.ReceiptsChecked != 1 || verification.ApprovalsChecked != 1 {
		t.Fatalf("receipt verification in recovery process = %+v, %v; want one exact approval proof and one verified receipt", verification, err)
	}
	recovered := syntheticRestartEvidence{
		ParentProcessID: parentProcessID, RecoveryProcessID: os.Getpid(), SeparateProcessRecovery: os.Getpid() != parentProcessID,
		OperationID: operation.OperationID, PayloadSHA256: operation.PayloadSHA256, ResultStatus: operation.ExecutionStatus,
		AuthorizationStatus: operation.AuthorizationStatus, AttemptStatus: operation.AttemptStatus,
		ObservationKind: operation.ObservationKind, ReceiptID: operation.ReceiptID,
		SavedResultReviewRecovered: true, SavedResultQuoteVerified: len(savedResultReview.Evidence) == 1,
		SavedResultReceiptID: savedResultReview.ReceiptID,
		SourceID:             sourceBindings[0].SourceID, SourceSHA256: sourceBindings[0].SourceSHA256,
		AssertionID: sourceBindings[0].AssertionID, AssertionVersion: sourceBindings[0].Version,
		SourceAssertionBindingOK: true, ReceiptVerified: verification.Verified, ReceiptsChecked: verification.ReceiptsChecked,
		ApprovalsChecked: verification.ApprovalsChecked,
	}
	encoded, err := json.Marshal(recovered)
	if err != nil {
		t.Fatalf("encode separate-process recovery evidence: %v", err)
	}
	if err := os.WriteFile(evidencePath, encoded, 0o600); err != nil {
		t.Fatalf("write separate-process recovery evidence: %v", err)
	}
}

func syntheticRestartEnvironment(databasePath, markerRoot, evidencePath, operationID string, parentProcessID int) []string {
	env := []string{
		syntheticRestartDatabaseEnv + "=" + databasePath,
		syntheticRestartMarkerRootEnv + "=" + markerRoot,
		syntheticRestartEvidenceEnv + "=" + evidencePath,
		syntheticRestartOperationEnv + "=" + operationID,
		syntheticRestartParentEnv + "=" + strconv.Itoa(parentProcessID),
	}
	for _, name := range []string{"PATH", "SystemRoot", "WINDIR", "TEMP", "TMP"} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

func newSyntheticSourceToResultHandler(store *evidence.Store, ledger *execution.Ledger) http.Handler {
	identity := &syntheticSourceToResultIdentity{ledger: ledger}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(
		store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		ledger, identity, "127.0.0.1:8787", "http://127.0.0.1:5173")
	if err != nil {
		panic(err)
	}
	return qualifyAPIHandlerForTest(handler)
}

type syntheticSourceToResultIdentity struct {
	ledger                  *execution.Ledger
	lastApprovalOperationID string
	lastApprovalID          string
	lastApprovalNonce       string
	createCalls             int
	readbackCalls           int
}

func (identity *syntheticSourceToResultIdentity) Snapshot(context.Context) (execution.PayPalSandboxAccountIdentitySnapshot, error) {
	return execution.PayPalSandboxAccountIdentitySnapshot{}, nil
}

func (identity *syntheticSourceToResultIdentity) Begin(context.Context) (execution.PayPalSandboxIdentityLinkStart, error) {
	return execution.PayPalSandboxIdentityLinkStart{}, execution.ErrPayPalIdentityNotConfigured
}

func (identity *syntheticSourceToResultIdentity) Complete(context.Context, string, string) (execution.PayPalSandboxAccountIdentityStatus, error) {
	return execution.PayPalSandboxAccountIdentityStatus{}, execution.ErrPayPalIdentityState
}

func (identity *syntheticSourceToResultIdentity) Cancel(string) {}

func (identity *syntheticSourceToResultIdentity) PreviewSyntheticPayPalDraft(_ context.Context, input execution.PayPalDraftPreviewInput) (execution.PayPalDraftPreview, error) {
	preview, err := execution.BuildPayPalDraftPreview(input)
	if err != nil {
		return execution.PayPalDraftPreview{}, err
	}
	preview.AccountReference = syntheticDraftAccountReference
	return preview, nil
}

func (identity *syntheticSourceToResultIdentity) SyntheticPayPalDraftApprovalAction(ctx context.Context, operationID string) (authority.OwnerAction, error) {
	review, err := identity.ledger.LoadSyntheticPayPalDraftReview(ctx, operationID)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	return review.OwnerAction()
}

func (identity *syntheticSourceToResultIdentity) ApproveSyntheticPayPalDraft(ctx context.Context, operationID string, proof authority.VerifiedOwnerAction) (execution.PayPalDraftApprovalReceipt, error) {
	receipt, nonce, err := execution.ApproveSyntheticDraftForIntegrationTestWithNonce(ctx, identity.ledger, operationID, proof)
	if err == nil {
		identity.lastApprovalOperationID = operationID
		identity.lastApprovalID = receipt.ApprovalID
		identity.lastApprovalNonce = nonce
	}
	return receipt, err
}

func (identity *syntheticSourceToResultIdentity) ApproveAndCreateSyntheticPayPalDraft(ctx context.Context, operationID string, proof authority.VerifiedOwnerAction) (execution.PayPalDraftCreateReceipt, error) {
	receipt, creates, reads, err := execution.ApproveAndCreateSyntheticDraftForIntegrationTest(ctx, identity.ledger, operationID, proof)
	identity.createCalls += creates
	identity.readbackCalls += reads
	if err == nil {
		identity.lastApprovalOperationID = operationID
		identity.lastApprovalID = receipt.ApprovalID
	}
	return receipt, err
}

func (identity *syntheticSourceToResultIdentity) ReserveSyntheticPayPalDraft(ctx context.Context, request execution.PayPalDraftReservationRequest) (execution.PayPalDraftReservationReceipt, error) {
	if request.ExpectedAccountReference != syntheticDraftAccountReference {
		return execution.PayPalDraftReservationReceipt{}, execution.ErrPayPalDraftReviewAccountSelection
	}
	return execution.ReserveSyntheticDraftForIntegrationTest(ctx, identity.ledger, request)
}

type syntheticDraftApprovalCeremony struct {
	fixedOwnerVerificationWorkflow
	challenges *authority.OwnerChallengeStore
	beginCalls int
}

func (ceremony *syntheticDraftApprovalCeremony) BeginOwnerAction(_ context.Context, action authority.OwnerAction) (ownerauth.ActionOptions, error) {
	ceremony.beginCalls++
	challenge, err := ceremony.challenges.Issue(action, 2*time.Minute)
	if err != nil {
		return ownerauth.ActionOptions{}, err
	}
	return ownerauth.ActionOptions{
		CeremonyID: challenge.ID, Action: action, ActionSHA256: challenge.ActionSHA256, ExpiresAt: challenge.ExpiresAt,
	}, nil
}

func (ceremony *syntheticDraftApprovalCeremony) CompleteOwnerActionWithCommit(ctx context.Context, ceremonyID string, action authority.OwnerAction, assertion []byte, commit func(authority.VerifiedOwnerAction) error) (authority.VerifiedOwnerAction, error) {
	proof, err := ceremony.challenges.VerifyAndConsume(ctx, ceremonyID, action, assertion, syntheticDraftApprovalAssertionVerifier{})
	if err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	if err := commit(proof); err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	return proof, nil
}

func (ceremony *syntheticDraftApprovalCeremony) CancelOwnerAction(_ context.Context, ceremonyID string, action authority.OwnerAction) error {
	return ceremony.challenges.Cancel(ceremonyID, action)
}

type syntheticDraftApprovalAssertionVerifier struct{}

func (syntheticDraftApprovalAssertionVerifier) VerifyOwnerAssertion(_ context.Context, challenge string, assertion []byte) ([]byte, error) {
	if challenge == "" || string(assertion) != `{"test":"synthetic-owner-assertion"}` {
		return nil, authority.ErrOwnerChallengeRejected
	}
	return []byte("synthetic-owner-credential"), nil
}
