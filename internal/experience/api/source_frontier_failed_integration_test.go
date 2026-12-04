package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestFailedSessionImportFeedsSameDraftFrontierAndReservation(t *testing.T) {
	store := evidence.NewStore()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger(failed-source integration): %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	// This test-only authorizer reaches the synthetic API path. It does not
	// establish installed owner-verification or real extractor qualification.
	handler := newHandlerWithIdentity(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(),
		learning.NewOllama(), nil, ledger, execution.NewPayPalSandboxIdentityLinker(ledger), nil,
		"127.0.0.1:8787", "http://127.0.0.1:5173")
	handler = qualifyAPIHandlerForTest(handler)

	contractText := "Synthetic agreement: hourly rate is USD 75.25 per hour."
	contract := importWorkflowSource(t, handler, "synthetic-failed-frontier-contract.txt", "project-frontier", "agreement-current", contractText)
	span := createWorkflowSpan(t, handler, contract.ID, len(contractText))
	assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: "project-frontier", AgreementID: "agreement-current",
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	projectScopeAssertion := createWorkflowScopeAssertion(t, handler, "project-frontier", "", "Project classification scope")
	if scopeImport := syncWorkflowSource(t, handler, projectScopeAssertion.SourceID, "extracted"); scopeImport.Source.SourceID != projectScopeAssertion.SourceID || scopeImport.AssertionVersionsLinked != 1 {
		t.Fatalf("synthetic project-scope proof import = %+v; want the exact accepted assertion linked before scope classification", scopeImport)
	}
	contractImport := syncWorkflowSource(t, handler, contract.ID, "extracted")
	if contractImport.Source.SourceID != contract.ID || contractImport.Source.ExtractionState != "extracted" || contractImport.AssertionVersionsLinked != 1 {
		t.Fatalf("synthetic contract import = %+v, want same source ID, extracted state, and linked rate assertion", contractImport)
	}

	failedSource := importWorkflowSource(t, handler, "synthetic-failed-attachment.txt", "", "", "Synthetic attachment with failed extraction.")
	firstImport := syncWorkflowSource(t, handler, failedSource.ID, "failed")
	if firstImport.Source.SourceID != failedSource.ID || firstImport.Source.ExtractionState != "failed" ||
		!firstImport.Source.SessionImported || firstImport.Source.ProjectID != "" || firstImport.Source.AgreementID != "" {
		t.Fatalf("POST /api/v1/execution/source-frontier/import(failed) = %+v, want exact unscoped failed session source", firstImport.Source)
	}

	draft := validPreviewRequest(assertion)
	initialPreview := previewWorkflowDraft(t, handler, draft)
	if initialPreview.SourceFrontierStatus != "checked" || len(initialPreview.BlockingSources) != 1 ||
		initialPreview.BlockingSources[0].SourceID != failedSource.ID || initialPreview.BlockingSources[0].ExtractionState != "failed" ||
		initialPreview.BlockingSources[0].ScopeEffect != "An unresolved source without a project blocks every invoice draft." || initialPreview.CanApprove {
		t.Fatalf("unscoped failed source preview = status %q blockers %+v can_approve=%t; want exact source to block all drafts", initialPreview.SourceFrontierStatus, initialPreview.BlockingSources, initialPreview.CanApprove)
	}
	draft.OperationID = initialPreview.Preview.CandidateOperationID

	projectClass := classifyWorkflowSource(t, handler, failedSource.ID, projectScopeAssertion)
	if projectClass.SourceID != failedSource.ID || projectClass.ProjectID != "project-frontier" || projectClass.AgreementID != "" ||
		projectClass.ExtractionState != "failed" || projectClass.ClassificationVersion != 1 {
		t.Fatalf("project classification for failed source = %+v, want exact ID, failed state, and version 1", projectClass)
	}
	// Reimport is idempotent and must preserve both the failed extraction state
	// and the classification event used by the draft's frontier check.
	retriedImport := syncWorkflowSource(t, handler, failedSource.ID, "failed")
	if retriedImport.Source.SourceID != failedSource.ID || retriedImport.Source.ExtractionState != "failed" ||
		retriedImport.Source.ProjectID != "project-frontier" || retriedImport.Source.AgreementID != "" ||
		retriedImport.Source.ClassificationVersion != 1 {
		t.Fatalf("replayed failed source import = %+v, want exact source, preserved failed state, and classification v1", retriedImport.Source)
	}

	frontier, err := ledger.ListUnresolvedSourceFrontier(context.Background())
	if err != nil || len(frontier.Sources) != 1 || frontier.Sources[0].SourceID != failedSource.ID ||
		frontier.Sources[0].ExtractionState != "failed" || frontier.Sources[0].ProjectID != "project-frontier" ||
		frontier.Sources[0].ClassificationVersion != 1 || !frontier.Sources[0].SessionImported {
		t.Fatalf("execution.Ledger.ListUnresolvedSourceFrontier(failed source) = %+v, %v; want same failed session source and class v1", frontier, err)
	}

	projectPreview := previewWorkflowDraft(t, handler, draft)
	if projectPreview.Preview.CandidateOperationID != initialPreview.Preview.CandidateOperationID ||
		projectPreview.Preview.PayloadSHA256 != initialPreview.Preview.PayloadSHA256 || projectPreview.SourceFrontierStatus != "checked" ||
		len(projectPreview.BlockingSources) != 1 || projectPreview.BlockingSources[0].SourceID != failedSource.ID ||
		projectPreview.BlockingSources[0].ExtractionState != "failed" || projectPreview.BlockingSources[0].ProjectID != "project-frontier" ||
		projectPreview.BlockingSources[0].MatchedProject != "project-frontier" || projectPreview.BlockingSources[0].MatchedAgreement != "agreement-current" ||
		projectPreview.BlockingSources[0].ScopeEffect != "This project-only unresolved source blocks every agreement in the selected project." || projectPreview.CanApprove {
		t.Fatalf("same-candidate project-only failed-source preview = %+v; want same operation and project-wide blocker", projectPreview)
	}

	// The preview is now stale with respect to classification version. A fresh
	// exact-agreement classification still leaves this failed source blocking;
	// reservation must read this current ledger state rather than trusting the
	// earlier preview's project-only scope.
	agreementClass := classifyWorkflowSource(t, handler, failedSource.ID, assertion)
	if agreementClass.SourceID != failedSource.ID || agreementClass.ExtractionState != "failed" ||
		agreementClass.ProjectID != "project-frontier" || agreementClass.AgreementID != "agreement-current" ||
		agreementClass.ClassificationVersion != 2 {
		t.Fatalf("exact-agreement classification for failed source = %+v, want same unresolved source and version 2", agreementClass)
	}
	latestImport := syncWorkflowSource(t, handler, failedSource.ID, "failed")
	if latestImport.Source.SourceID != failedSource.ID || latestImport.Source.ExtractionState != "failed" ||
		latestImport.Source.ProjectID != "project-frontier" || latestImport.Source.AgreementID != "agreement-current" ||
		latestImport.Source.ClassificationVersion != 2 {
		t.Fatalf("replayed failed import after exact classification = %+v, want source/state/scope/version preserved", latestImport.Source)
	}
	latestFrontier, err := ledger.ListUnresolvedSourceFrontier(context.Background())
	if err != nil || len(latestFrontier.Sources) != 1 || latestFrontier.Sources[0].SourceID != failedSource.ID ||
		latestFrontier.Sources[0].ExtractionState != "failed" || latestFrontier.Sources[0].ProjectID != "project-frontier" ||
		latestFrontier.Sources[0].AgreementID != "agreement-current" || latestFrontier.Sources[0].ClassificationVersion != 2 {
		t.Fatalf("execution.Ledger.ListUnresolvedSourceFrontier(before reservation) = %+v, %v; want exact failed source at class v2", latestFrontier, err)
	}

	reservation := invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: projectPreview.Preview.PayloadSHA256, ExpectedAccountReference: projectPreview.Preview.AccountReference, ExpectedEvidenceSHA256: projectPreview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	reserveResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reservation))
	var conflict draftReservationFrontierConflict
	if reserveResponse.Code != http.StatusConflict || json.Unmarshal(reserveResponse.Body.Bytes(), &conflict) != nil ||
		conflict.ErrorCode != "source_frontier_blocked" || conflict.SourceFrontierStatus != "checked" ||
		len(conflict.BlockingSources) != 1 || conflict.BlockingSources[0].SourceID != failedSource.ID ||
		conflict.BlockingSources[0].ExtractionState != "failed" || conflict.BlockingSources[0].ProjectID != "project-frontier" ||
		conflict.BlockingSources[0].AgreementID != "agreement-current" ||
		conflict.BlockingSources[0].ScopeEffect != "This unresolved source matches the selected project and agreement." {
		t.Fatalf("POST /api/v1/execution/drafts/reserve(failed source) = %d %+v %s; want the same ledger blocker and no reservation", reserveResponse.Code, conflict, reserveResponse.Body.String())
	}
	activity, err := ledger.ListOperationActivity(context.Background(), 10)
	if err != nil || len(activity) != 0 {
		t.Fatalf("execution.Ledger.ListOperationActivity(after failed-source reservation denial) = %+v, %v; want no saved operation or provider attempt", activity, err)
	}
}
