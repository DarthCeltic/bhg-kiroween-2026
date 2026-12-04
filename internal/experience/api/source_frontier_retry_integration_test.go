package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestSyntheticSourceSyncRetryPreservesClassifiedPendingBlocker(t *testing.T) {
	store := evidence.NewStore()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger(synthetic retry workflow): %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	// The test-only authorization wrapper allows this API integration scenario
	// to reach protected handlers. It is not owner-verification acceptance.
	handler := newHandlerWithIdentity(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(),
		learning.NewOllama(), nil, ledger, execution.NewPayPalSandboxIdentityLinker(ledger), nil,
		"127.0.0.1:8787", "http://127.0.0.1:5173")
	handler = qualifyAPIHandlerForTest(handler)

	contractText := "Synthetic agreement: hourly rate is USD 75.25 per hour."
	contract := importWorkflowSource(t, handler, "synthetic-retry-contract.txt", "project-retry", "agreement-retry", contractText)
	span := createWorkflowSpan(t, handler, contract.ID, len(contractText))
	assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: "project-retry", AgreementID: "agreement-retry",
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	projectScopeAssertion := createWorkflowScopeAssertion(t, handler, "project-retry", "", "Retry classification scope")
	if scopeImport := syncWorkflowSource(t, handler, projectScopeAssertion.SourceID, "extracted"); scopeImport.Source.SourceID != projectScopeAssertion.SourceID || scopeImport.AssertionVersionsLinked != 1 {
		t.Fatalf("synthetic project-scope proof import = %+v; want the exact accepted assertion linked before scope classification", scopeImport)
	}
	if imported := syncWorkflowSource(t, handler, contract.ID, "extracted"); imported.Source.SourceID != contract.ID {
		t.Fatalf("POST /api/v1/execution/source-frontier/import(contract) = %+v, want the exact synthetic source", imported)
	}

	pending := importWorkflowSource(t, handler, "synthetic-retry-pending.txt", "", "", "Synthetic attachment awaiting extraction.")
	firstImport := syncWorkflowSource(t, handler, pending.ID, "pending")
	if firstImport.Source.ExtractionState != "pending" || !firstImport.Source.SessionImported {
		t.Fatalf("first pending source sync = %+v, want an unresolved synthetic session source", firstImport.Source)
	}

	classified := classifyWorkflowSource(t, handler, pending.ID, projectScopeAssertion)
	if classified.ProjectID != "project-retry" || classified.AgreementID != "" ||
		classified.ExtractionState != "pending" || classified.ClassificationVersion != 1 {
		t.Fatalf("POST /api/v1/execution/source-frontier/%s/classification = %+v, want project-wide pending classification v1", pending.ID, classified)
	}

	// Retrying the same session import after classification must be idempotent:
	// it must preserve the scope event and the source's pending extraction state.
	retried := syncWorkflowSource(t, handler, pending.ID, "pending")
	if retried.Source.SourceID != pending.ID || !retried.Source.SessionImported ||
		retried.Source.ExtractionState != "pending" || retried.Source.ProjectID != "project-retry" ||
		retried.Source.AgreementID != "" || retried.Source.ClassificationVersion != 1 {
		t.Fatalf("replayed POST /api/v1/execution/source-frontier/import = %+v, want original pending state and classified project scope v1", retried.Source)
	}

	frontier, err := ledger.ListUnresolvedSourceFrontier(context.Background())
	if err != nil || len(frontier.Sources) != 1 || frontier.Sources[0].SourceID != pending.ID ||
		frontier.Sources[0].ExtractionState != "pending" || frontier.Sources[0].ProjectID != "project-retry" ||
		frontier.Sources[0].ClassificationVersion != 1 {
		t.Fatalf("execution.Ledger.ListUnresolvedSourceFrontier(after retry) = %+v, %v; want exactly one retained project-scoped pending source", frontier, err)
	}

	draft := validPreviewRequest(assertion)
	preview := previewWorkflowDraft(t, handler, draft)
	if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 1 ||
		preview.BlockingSources[0].SourceID != pending.ID || preview.BlockingSources[0].MatchedProject != "project-retry" ||
		preview.BlockingSources[0].MatchedAgreement != "agreement-retry" || preview.CanApprove {
		t.Fatalf("POST /api/v1/execution/drafts/preview(after retry) = frontier %q blockers %+v can_approve=%t; want the same pending project-wide source to remain blocking", preview.SourceFrontierStatus, preview.BlockingSources, preview.CanApprove)
	}

	draft.OperationID = preview.Preview.CandidateOperationID
	reservation := invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	reserveResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reservation))
	var reserveConflict draftReservationFrontierConflict
	if reserveResponse.Code != http.StatusConflict || json.Unmarshal(reserveResponse.Body.Bytes(), &reserveConflict) != nil ||
		reserveConflict.ErrorCode != "source_frontier_blocked" || len(reserveConflict.BlockingSources) != 1 ||
		reserveConflict.BlockingSources[0].SourceID != pending.ID ||
		!strings.Contains(reserveConflict.Error, "No local draft review was saved") {
		t.Fatalf("POST /api/v1/execution/drafts/reserve(blocked synthetic preview) = %d %s; want source_frontier_blocked and no saved review", reserveResponse.Code, reserveResponse.Body.String())
	}
	activity, err := ledger.ListOperationActivity(context.Background(), 10)
	if err != nil || len(activity) != 0 {
		t.Fatalf("execution.Ledger.ListOperationActivity(after blocked reservation) = %+v, %v; want no protected operation or provider attempt", activity, err)
	}

	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified || verification.SyntheticSessionSourcesChecked != 3 ||
		verification.SyntheticSessionAssertionsChecked != 2 || verification.SourceScopeClassificationsChecked != 1 || verification.SourceScopeProofReceiptsChecked != 1 {
		t.Fatalf("execution.Ledger.VerifyExecutionReceiptChain(after retry) = %+v, %v; want three linked sources, two assertions, one classification, and one proof receipt", verification, err)
	}
}
