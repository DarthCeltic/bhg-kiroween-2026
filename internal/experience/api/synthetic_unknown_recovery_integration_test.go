//go:build bhg_synthetic_integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

const (
	syntheticUnknownRecoveryDatabaseEnv    = "BHG_SYNTHETIC_UNKNOWN_RECOVERY_DATABASE"
	syntheticUnknownRecoveryMarkerEnv      = "BHG_SYNTHETIC_UNKNOWN_RECOVERY_MARKER_ROOT"
	syntheticUnknownRecoveryFixtureEnv     = "BHG_SYNTHETIC_UNKNOWN_RECOVERY_FIXTURE"
	syntheticUnknownRecoveryEvidenceEnv    = "BHG_SYNTHETIC_UNKNOWN_RECOVERY_EVIDENCE"
	syntheticUnknownRecoveryOperationEnv   = "BHG_SYNTHETIC_UNKNOWN_RECOVERY_OPERATION_ID"
	syntheticUnknownRecoveryParentEnv      = "BHG_SYNTHETIC_UNKNOWN_RECOVERY_PARENT_PID"
	syntheticUnknownIntegrationArtifactEnv = "BHG_SYNTHETIC_UNKNOWN_INTEGRATION_EVIDENCE"
)

type syntheticUnknownRecoveryEvidence struct {
	Commit                    string `json:"commit"`
	Workflow                  string `json:"workflow"`
	TestTag                   string `json:"test_tag"`
	Platform                  string `json:"platform"`
	Status                    string `json:"status"`
	OperationID               string `json:"operation_id"`
	SourceID                  string `json:"source_id"`
	SourceSHA256              string `json:"source_sha256"`
	AssertionID               string `json:"assertion_id"`
	AssertionVersion          int    `json:"assertion_version"`
	SourceAssertionBindingOK  bool   `json:"source_assertion_binding_recovered"`
	ParentProcessID           int    `json:"parent_process_id"`
	RecoveryProcessID         int    `json:"recovery_process_id"`
	SeparateProcessRecovery   bool   `json:"separate_process_recovery"`
	UnknownRecovered          bool   `json:"unknown_recovered"`
	ReconciliationRoutePassed bool   `json:"reconciliation_route_passed"`
	ResultReviewRoutePassed   bool   `json:"result_review_route_passed"`
	ReceiptChainVerified      bool   `json:"receipt_chain_verified"`
	CreateCalls               int    `json:"fake_provider_create_calls"`
	SearchCalls               int    `json:"fake_provider_search_calls"`
	ReadbackCalls             int    `json:"fake_provider_readback_calls"`
	NoCreateOnReconciliation  bool   `json:"no_create_on_reconciliation"`
	ClaimBoundary             string `json:"claim_boundary"`
}

// TestSyntheticSourceToUnknownRecoveryAfterRestart exercises an API-approved
// synthetic draft whose fake provider create succeeds but whose response is
// lost. A second process recovers UNKNOWN through the read-only reconciliation
// route and reviews the verified receipt. This is not PayPal or owner-device
// acceptance.
func TestSyntheticSourceToUnknownRecoveryAfterRestart(t *testing.T) {
	if os.Getenv(syntheticUnknownRecoveryDatabaseEnv) != "" {
		collectSyntheticUnknownRecoveryEvidence(t)
		return
	}
	ctx := context.Background()
	testRoot := t.TempDir()
	databasePath := filepath.Join(testRoot, "database", "execution.db")
	markerRoot := filepath.Join(testRoot, "runtime-marker")
	fixturePath := filepath.Join(testRoot, "fake-provider-invoice.json")
	evidencePath := filepath.Join(testRoot, "unknown-recovery-evidence.json")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create isolated runtime-marker root: %v", err)
	}
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRoot(databasePath, markerRoot)
	if err != nil {
		t.Fatalf("execution.OpenLedger(UNKNOWN recovery workflow): %v", err)
	}
	ledgerOpen := true
	t.Cleanup(func() {
		if ledgerOpen {
			_ = ledger.Close()
		}
	})
	handler := newSyntheticSourceToResultHandler(evidence.NewStore(), ledger)
	installSyntheticDispatchReadinessFixtureForTest(t, handler)

	contractText := "Synthetic agreement: USD 125.00 for the approved project milestone."
	source := importWorkflowSource(t, handler, "synthetic-unknown-agreement.txt", "project-unknown", "agreement-unknown", contractText)
	span := createWorkflowSpan(t, handler, source.ID, len(contractText))
	assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: "project-unknown", AgreementID: "agreement-unknown",
		Predicate: "Milestone amount", Value: "USD 125.00", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if imported := syncWorkflowSource(t, handler, source.ID, "extracted"); imported.AssertionVersionsLinked != 1 || imported.Source.SourceID != source.ID {
		t.Fatalf("source-frontier import = %+v, want one exact accepted assertion linked", imported)
	}
	draft := validPreviewRequest(assertion)
	draft.Items[0].Quantity = 1
	draft.Items[0].UnitAmount = "125.00"
	preview := previewWorkflowDraft(t, handler, draft)
	if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 || preview.Preview.PayloadSHA256 == "" {
		t.Fatalf("exact synthetic preview = %+v, want a complete unblocked preview", preview)
	}
	draft.OperationID = preview.Preview.CandidateOperationID
	reservation := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}))
	if reservation.Code != http.StatusCreated {
		t.Fatalf("reserve exact synthetic draft = %d %s, want 201", reservation.Code, reservation.Body.String())
	}
	reviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if reviewResponse.Code != http.StatusOK {
		t.Fatalf("review exact synthetic draft = %d %s, want 200", reviewResponse.Code, reviewResponse.Body.String())
	}
	var review execution.PayPalDraftReview
	if err := json.Unmarshal(reviewResponse.Body.Bytes(), &review); err != nil {
		t.Fatalf("decode exact synthetic draft review: %v", err)
	}
	approval, nonce := verifySyntheticDraftApprovalAPI(t, handler, draft.OperationID, review)
	fixture, err := execution.FailApprovedSyntheticDraftAfterCreateForIntegrationTest(
		ctx, ledger, draft.OperationID, approval.ApprovalID, nonce, true,
	)
	if err != nil || fixture.OperationID != draft.OperationID || fixture.CreateCalls != 1 || fixture.ReadbackCalls != 0 || len(fixture.ProviderInvoiceJSON) == 0 {
		t.Fatalf("fake create with deliberately lost response = %+v, %v; want one fake create, no readback, and retained remote-side fixture", fixture, err)
	}
	activity, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil || len(activity) != 1 || activity[0].OperationID != draft.OperationID ||
		activity[0].ExecutionStatus != "unknown" || activity[0].AttemptStatus != "unknown" ||
		activity[0].AuthorizationStatus != "consumed" || activity[0].ReceiptID != "" {
		t.Fatalf("operation activity after lost create response = %+v, %v; want consumed approval, durable UNKNOWN, and no receipt", activity, err)
	}
	if err := os.WriteFile(fixturePath, fixture.ProviderInvoiceJSON, 0o600); err != nil {
		t.Fatalf("write isolated fake-provider recovery fixture: %v", err)
	}
	pendingEvidence, err := json.Marshal(syntheticUnknownRecoveryEvidence{
		Commit: syntheticIntegrationRevision(), Workflow: "synthetic-unknown-recovery", TestTag: "bhg_synthetic_integration",
		Platform: runtime.GOOS + "/" + runtime.GOARCH, Status: "recovery_pending",
		OperationID: draft.OperationID, ParentProcessID: os.Getpid(), UnknownRecovered: true, CreateCalls: fixture.CreateCalls,
		ClaimBoundary: "synthetic create response was lost and durable UNKNOWN was recorded; second-process reconciliation is pending",
	})
	if err != nil {
		t.Fatalf("encode pending UNKNOWN recovery evidence: %v", err)
	}
	if err := os.WriteFile(evidencePath, pendingEvidence, 0o600); err != nil {
		t.Fatalf("write pending UNKNOWN recovery evidence: %v", err)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close ledger before second-process recovery: %v", err)
	}
	ledgerOpen = false
	parentProcessID := os.Getpid()
	command := exec.Command(os.Args[0], "-test.run=^TestSyntheticSourceToUnknownRecoveryAfterRestart$")
	command.Env = syntheticUnknownRecoveryEnvironment(databasePath, markerRoot, fixturePath, evidencePath, draft.OperationID, parentProcessID)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("separate-process UNKNOWN recovery failed: %v\n%s", err, output)
	}
	evidenceBytes, err := os.ReadFile(evidencePath)
	if err != nil {
		t.Fatalf("read separate-process UNKNOWN recovery evidence: %v; subprocess output: %s", err, output)
	}
	var recovered syntheticUnknownRecoveryEvidence
	if err := json.Unmarshal(evidenceBytes, &recovered); err != nil {
		t.Fatalf("decode separate-process UNKNOWN recovery evidence: %v", err)
	}
	recovered.Commit = syntheticIntegrationRevision()
	if recovered.OperationID != draft.OperationID || recovered.ParentProcessID != parentProcessID ||
		recovered.RecoveryProcessID == 0 || recovered.RecoveryProcessID == parentProcessID || !recovered.SeparateProcessRecovery ||
		!recovered.UnknownRecovered || !recovered.ReconciliationRoutePassed || !recovered.ResultReviewRoutePassed ||
		!recovered.ReceiptChainVerified || recovered.CreateCalls != 1 || recovered.SearchCalls != 1 || recovered.ReadbackCalls != 1 ||
		!recovered.NoCreateOnReconciliation || recovered.SourceID == "" || len(recovered.SourceSHA256) != 64 ||
		recovered.AssertionID == "" || recovered.AssertionVersion < 1 || !recovered.SourceAssertionBindingOK {
		t.Fatalf("separate-process UNKNOWN recovery evidence = %+v; want one prior create, one read-only search/readback, recovered result and receipt", recovered)
	}
	evidenceJSON, err := json.Marshal(recovered)
	if err != nil {
		t.Fatalf("encode UNKNOWN recovery evidence: %v", err)
	}
	t.Logf("synthetic UNKNOWN recovery evidence: %s", evidenceJSON)
	if target := os.Getenv(syntheticUnknownIntegrationArtifactEnv); target != "" {
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			t.Fatalf("create synthetic UNKNOWN evidence directory: %v", err)
		}
		if err := os.WriteFile(target, evidenceJSON, 0o600); err != nil {
			t.Fatalf("write synthetic UNKNOWN evidence artifact: %v", err)
		}
	}
}

func collectSyntheticUnknownRecoveryEvidence(t *testing.T) {
	t.Helper()
	databasePath := os.Getenv(syntheticUnknownRecoveryDatabaseEnv)
	markerRoot := os.Getenv(syntheticUnknownRecoveryMarkerEnv)
	fixturePath := os.Getenv(syntheticUnknownRecoveryFixtureEnv)
	evidencePath := os.Getenv(syntheticUnknownRecoveryEvidenceEnv)
	operationID := os.Getenv(syntheticUnknownRecoveryOperationEnv)
	parentProcessID, err := strconv.Atoi(os.Getenv(syntheticUnknownRecoveryParentEnv))
	if databasePath == "" || markerRoot == "" || fixturePath == "" || evidencePath == "" || operationID == "" || err != nil || parentProcessID == 0 {
		t.Fatal("separate-process UNKNOWN recovery environment is incomplete")
	}
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRoot(databasePath, markerRoot)
	if err != nil {
		t.Fatalf("open ledger in UNKNOWN recovery process: %v", err)
	}
	defer func() { _ = ledger.Close() }()
	fixtureBytes, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read fake-provider invoice fixture: %v", err)
	}
	reconciler, err := execution.NewSyntheticUnknownDraftReconcilerForIntegrationTest(ledger, operationID, fixtureBytes)
	if err != nil {
		t.Fatalf("construct exact synthetic unknown reconciler: %v", err)
	}
	identity := &syntheticUnknownRecoveryIdentity{
		syntheticSourceToResultIdentity: &syntheticSourceToResultIdentity{ledger: ledger},
		reconciler:                      reconciler,
	}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		ledger, identity, "127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("create synthetic recovery API handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	activityBefore := apiJSON(t, handler, http.MethodGet, "/api/v1/execution/operations", "")
	if activityBefore.Code != http.StatusOK || !strings.Contains(activityBefore.Body.String(), `"execution_status":"unknown"`) ||
		!strings.Contains(activityBefore.Body.String(), `"authorization_status":"consumed"`) {
		t.Fatalf("GET operation activity before reconciliation = %d %s; want durable UNKNOWN and consumed approval after restart", activityBefore.Code, activityBefore.Body.String())
	}
	reconciliation := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+operationID+"/reconcile", `{"confirm":true}`)
	if reconciliation.Code != http.StatusOK || !strings.Contains(reconciliation.Body.String(), `"status":"verified"`) ||
		!strings.Contains(reconciliation.Body.String(), `"read_only":true`) ||
		!strings.Contains(reconciliation.Body.String(), `"provider_state_change_attempted":false`) {
		t.Fatalf("POST operation reconciliation after restart = %d %s; want verified read-only result", reconciliation.Code, reconciliation.Body.String())
	}
	searchCalls, readbackCalls := reconciler.ReconciliationCalls()
	if searchCalls != 1 || readbackCalls != 1 {
		t.Fatalf("read-only reconciliation search/readback calls = %d/%d, want 1/1 with no create capability", searchCalls, readbackCalls)
	}
	sourceBindings, err := execution.VerifySyntheticDraftEvidenceAfterRestartForIntegrationTest(context.Background(), ledger, operationID)
	if err != nil || len(sourceBindings) != 1 {
		t.Fatalf("verify source/assertion binding after UNKNOWN reconciliation = %+v, %v; want one intact link", sourceBindings, err)
	}
	resultReviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+operationID+"/result-review", `{"confirm_sensitive_review":true}`)
	if resultReviewResponse.Code != http.StatusOK {
		t.Fatalf("POST saved-result review after UNKNOWN recovery = %d %s, want 200", resultReviewResponse.Code, resultReviewResponse.Body.String())
	}
	var resultReview execution.PayPalVerifiedResultReview
	if err := json.Unmarshal(resultReviewResponse.Body.Bytes(), &resultReview); err != nil ||
		resultReview.OperationID != operationID || resultReview.ExecutionStatus != "verified" || !resultReview.ReadOnly ||
		!resultReview.SyntheticOnlyConfirmed || !resultReview.ReceiptChainVerified || !resultReview.HistoricalSnapshot ||
		len(resultReview.Evidence) != 1 || resultReview.Evidence[0].Quote != "Synthetic agreement: USD 125.00 for the approved project milestone." ||
		resultReview.Evidence[0].SourceID != sourceBindings[0].SourceID || resultReview.Evidence[0].SourceSHA256 != sourceBindings[0].SourceSHA256 ||
		resultReview.Evidence[0].AssertionID != sourceBindings[0].AssertionID || resultReview.Evidence[0].Version != sourceBindings[0].Version {
		t.Fatalf("saved result review after UNKNOWN recovery = %+v, %v; want exact historical source and verified receipt", resultReview, err)
	}
	verificationResponse := apiJSON(t, handler, http.MethodGet, "/api/v1/execution/receipts/verify", "")
	var verification executionReceiptVerificationResponse
	if verificationResponse.Code != http.StatusOK || json.Unmarshal(verificationResponse.Body.Bytes(), &verification) != nil ||
		!verification.Verified || verification.ApprovalsChecked != 1 || verification.ReceiptsChecked != 1 {
		t.Fatalf("receipt chain after UNKNOWN recovery = %d %+v %s; want one verified approval and result receipt", verificationResponse.Code, verification, verificationResponse.Body.String())
	}
	activityAfter := apiJSON(t, handler, http.MethodGet, "/api/v1/execution/operations", "")
	if activityAfter.Code != http.StatusOK || !strings.Contains(activityAfter.Body.String(), `"execution_status":"verified"`) ||
		!strings.Contains(activityAfter.Body.String(), `"observation_kind":"readback"`) {
		t.Fatalf("GET operation activity after reconciliation = %d %s; want verified exact readback", activityAfter.Code, activityAfter.Body.String())
	}
	result := syntheticUnknownRecoveryEvidence{
		Commit:   syntheticIntegrationRevision(),
		Workflow: "synthetic-unknown-recovery", TestTag: "bhg_synthetic_integration",
		Platform: runtime.GOOS + "/" + runtime.GOARCH, Status: "passed", OperationID: operationID,
		SourceID: sourceBindings[0].SourceID, SourceSHA256: sourceBindings[0].SourceSHA256,
		AssertionID: sourceBindings[0].AssertionID, AssertionVersion: sourceBindings[0].Version, SourceAssertionBindingOK: true,
		ParentProcessID: parentProcessID, RecoveryProcessID: os.Getpid(), SeparateProcessRecovery: os.Getpid() != parentProcessID,
		UnknownRecovered: true, ReconciliationRoutePassed: true, ResultReviewRoutePassed: true,
		ReceiptChainVerified: verification.Verified, CreateCalls: 1, SearchCalls: searchCalls, ReadbackCalls: readbackCalls,
		NoCreateOnReconciliation: true,
		ClaimBoundary:            "tagged synthetic API integration only; fake owner ceremony and provider fixture; no installed-service restart, live PayPal, real owner authenticator, or dispatch-gate qualification",
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("encode UNKNOWN recovery evidence: %v", err)
	}
	if err := os.WriteFile(evidencePath, encoded, 0o600); err != nil {
		t.Fatalf("write UNKNOWN recovery evidence: %v", err)
	}
}

func syntheticUnknownRecoveryEnvironment(
	databasePath string,
	markerRoot string,
	fixturePath string,
	evidencePath string,
	operationID string,
	parentProcessID int,
) []string {
	env := []string{
		syntheticIntegrationRevisionEnv + "=" + syntheticIntegrationRevision(),
		syntheticUnknownRecoveryDatabaseEnv + "=" + databasePath,
		syntheticUnknownRecoveryMarkerEnv + "=" + markerRoot,
		syntheticUnknownRecoveryFixtureEnv + "=" + fixturePath,
		syntheticUnknownRecoveryEvidenceEnv + "=" + evidencePath,
		syntheticUnknownRecoveryOperationEnv + "=" + operationID,
		syntheticUnknownRecoveryParentEnv + "=" + strconv.Itoa(parentProcessID),
	}
	for _, name := range []string{"PATH", "SystemRoot", "WINDIR", "TEMP", "TMP"} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

type syntheticUnknownRecoveryIdentity struct {
	*syntheticSourceToResultIdentity
	reconciler *execution.SyntheticUnknownDraftReconcilerForIntegrationTest
}

func (identity *syntheticUnknownRecoveryIdentity) ReconcileUnknownPayPalDraft(
	ctx context.Context,
	operationID string,
) (execution.PayPalDraftReconciliationStatus, error) {
	return identity.reconciler.ReconcileUnknownPayPalDraft(ctx, operationID)
}
