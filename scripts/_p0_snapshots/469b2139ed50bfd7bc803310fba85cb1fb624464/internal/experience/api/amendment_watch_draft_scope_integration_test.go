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

func TestSyntheticAmendmentQueuesWatchEventAndStalesOnlyExactDraftScope(t *testing.T) {
	store := evidence.NewStore()
	wakes := agentcontext.NewWakeCoordinator()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger(amendment integration): %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	handler := newHandlerWithIdentity(store, wakes, authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		ledger, execution.NewPayPalSandboxIdentityLinker(ledger), nil,
		"127.0.0.1:8787", "http://127.0.0.1:5173")
	handler = qualifyAPIHandlerForTest(handler)

	for _, subscription := range []struct {
		agentID string
		kinds   []string
	}{
		{agentID: "commitments-reviewer", kinds: []string{}},
		{agentID: "continuity-curator", kinds: []string{"agreement.amended"}},
		{agentID: "event-triage", kinds: []string{}},
	} {
		response := apiJSON(t, handler, http.MethodPut, "/api/v1/agents/"+subscription.agentID+"/subscriptions",
			mustMarshalWorkflowJSON(t, map[string]any{"subscriptions": subscription.kinds}))
		if response.Code != http.StatusOK {
			t.Fatalf("PUT /api/v1/agents/%s/subscriptions = %d %s, want 200", subscription.agentID, response.Code, response.Body.String())
		}
	}

	importAccepted := func(filename, projectID, agreementID, value string) (evidence.Source, evidence.Assertion) {
		t.Helper()
		text := "Synthetic agreement rate: " + value + " per hour."
		source := importWorkflowSource(t, handler, filename, projectID, agreementID, text)
		span := createWorkflowSpan(t, handler, source.ID, len(text))
		assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
			SpanID: span.ID, ProjectID: projectID, AgreementID: agreementID,
			Predicate: "Hourly rate", Value: value + " per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
		})
		linked := syncWorkflowSource(t, handler, source.ID, "extracted")
		if linked.Source.SourceID != source.ID || linked.Source.ExtractionState != "extracted" ||
			linked.AssertionVersionsLinked != 1 || linked.AssertionEvidenceSHA256 == "" {
			t.Fatalf("POST /api/v1/execution/source-frontier/import(%s) = %+v, want exact extracted source and accepted assertion link", filename, linked)
		}
		return source, assertion
	}

	baselineSource, baselineAssertion := importAccepted("synthetic-amendment-baseline.txt", "project-amendment", "agreement-current", "USD 75.25")
	projectPeerSource, projectPeerAssertion := importAccepted("synthetic-amendment-project-peer.txt", "project-amendment", "agreement-other", "USD 55.00")
	crossProjectSource, crossProjectAssertion := importAccepted("synthetic-amendment-cross-project.txt", "project-other", "agreement-other", "USD 42.00")
	if got := wakes.Overview(); len(got.Events) != 0 || len(got.WakeRequests) != 0 {
		t.Fatalf("non-superseding assertions routed events/wakes = %d/%d, want 0/0", len(got.Events), len(got.WakeRequests))
	}

	baselineDraft := validPreviewRequest(baselineAssertion)
	baselineDraft.InvoiceDate = "2026-10-31"
	baselineBefore := previewWorkflowDraft(t, handler, baselineDraft)
	if baselineBefore.SourceFrontierStatus != "checked" || len(baselineBefore.BlockingSources) != 0 || len(baselineBefore.Evidence) != 1 ||
		baselineBefore.Evidence[0].AssertionID != baselineAssertion.ID || baselineBefore.Evidence[0].Version != baselineAssertion.Version ||
		baselineBefore.Evidence[0].SourceID != baselineSource.ID {
		t.Fatalf("baseline draft preview before amendment = %+v; want current exact source/assertion and a clear synthetic frontier", baselineBefore)
	}
	baselineDraft.OperationID = baselineBefore.Preview.CandidateOperationID

	projectPeerDraft := validPreviewRequest(projectPeerAssertion)
	projectPeerDraft.InvoiceDate = baselineDraft.InvoiceDate
	projectPeerDraft.Items[0].UnitAmount = "55.00"
	projectPeerBefore := previewWorkflowDraft(t, handler, projectPeerDraft)
	if len(projectPeerBefore.BlockingSources) != 0 || len(projectPeerBefore.Evidence) != 1 ||
		projectPeerBefore.Evidence[0].AssertionID != projectPeerAssertion.ID || projectPeerBefore.Evidence[0].Version != projectPeerAssertion.Version {
		t.Fatalf("same-project different-agreement preview before amendment = %+v; want its exact current assertion", projectPeerBefore)
	}
	projectPeerDraft.OperationID = projectPeerBefore.Preview.CandidateOperationID

	crossProjectDraft := validPreviewRequest(crossProjectAssertion)
	crossProjectDraft.InvoiceDate = baselineDraft.InvoiceDate
	crossProjectDraft.Items[0].UnitAmount = "42.00"
	crossProjectBefore := previewWorkflowDraft(t, handler, crossProjectDraft)
	if len(crossProjectBefore.BlockingSources) != 0 || len(crossProjectBefore.Evidence) != 1 ||
		crossProjectBefore.Evidence[0].AssertionID != crossProjectAssertion.ID || crossProjectBefore.Evidence[0].Version != crossProjectAssertion.Version {
		t.Fatalf("cross-project preview before amendment = %+v; want its exact current assertion", crossProjectBefore)
	}
	crossProjectDraft.OperationID = crossProjectBefore.Preview.CandidateOperationID

	const privateSourceMarker = "SYNTHETIC_AMENDMENT_SOURCE_TEXT_MUST_NOT_ENTER_WATCH_6f3a"
	const privateValueMarker = "SYNTHETIC_AMENDMENT_VALUE_MUST_NOT_ENTER_WATCH_2b8d"
	amendmentText := "Synthetic amendment changes the rate to USD 90.00 per hour, value note " + privateValueMarker + ". " + privateSourceMarker
	amendmentSource := importWorkflowSource(t, handler, "synthetic-amendment-successor.txt", "project-amendment", "agreement-current", amendmentText)
	amendmentSpan := createWorkflowSpan(t, handler, amendmentSource.ID, len(amendmentText))
	successorAssertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: amendmentSpan.ID, ProjectID: "project-amendment", AgreementID: "agreement-current",
		Predicate: "Hourly rate", Value: "USD 90.00 per hour, value note " + privateValueMarker,
		ValidFrom: "2026-10-01", ValidUntil: "2027-01-01",
		SupersedesAssertionID: baselineAssertion.ID,
	})
	if successorAssertion.SupersedesAssertion != baselineAssertion.ID || successorAssertion.Version != baselineAssertion.Version+1 ||
		successorAssertion.ProjectID != baselineAssertion.ProjectID || successorAssertion.AgreementID != baselineAssertion.AgreementID {
		t.Fatalf("accepted successor assertion = %+v; want exact next version in the same project/agreement lineage", successorAssertion)
	}
	linkedAmendment := syncWorkflowSource(t, handler, amendmentSource.ID, "extracted")
	if linkedAmendment.Source.SourceID != amendmentSource.ID || linkedAmendment.AssertionVersionsLinked != 1 {
		t.Fatalf("execution-ledger amendment link = %+v; want exact amendment source and one accepted successor", linkedAmendment)
	}

	wakeOverview := wakes.Overview()
	if len(wakeOverview.Events) != 1 || len(wakeOverview.WakeRequests) != 1 {
		t.Fatalf("accepted amendment queued events/wakes = %d/%d, want exactly one of each", len(wakeOverview.Events), len(wakeOverview.WakeRequests))
	}
	event := wakeOverview.Events[0]
	wake := wakeOverview.WakeRequests[0]
	if event.Kind != "agreement.amended" || event.Source != "local.manual" || event.ID == "" || event.ExternalID == "" ||
		wake.EventID != event.ID || wake.AgentID != "continuity-curator" {
		t.Fatalf("accepted amendment event/wake = %+v / %+v; want one queued privacy-minimal wake to the selected subscriber", event, wake)
	}
	var metadata struct {
		ProjectID             string `json:"project_id"`
		AgreementID           string `json:"agreement_id"`
		AssertionID           string `json:"assertion_id"`
		AssertionVersion      int    `json:"assertion_version"`
		SupersedesAssertionID string `json:"supersedes_assertion_id"`
		SourceID              string `json:"source_id"`
		SourceSHA256          string `json:"source_sha256"`
	}
	if err := json.Unmarshal([]byte(event.Body), &metadata); err != nil {
		t.Fatalf("decode accepted amendment event metadata: %v", err)
	}
	if metadata.ProjectID != "project-amendment" || metadata.AgreementID != "agreement-current" ||
		metadata.AssertionID != successorAssertion.ID || metadata.AssertionVersion != successorAssertion.Version ||
		metadata.SupersedesAssertionID != baselineAssertion.ID || metadata.SourceID != amendmentSource.ID ||
		metadata.SourceSHA256 != amendmentSource.SHA256 || strings.Contains(event.Body, privateSourceMarker) ||
		strings.Contains(event.Body, privateValueMarker) || strings.Contains(event.Subject, privateSourceMarker) {
		t.Fatalf("amendment event metadata = %+v body=%q subject=%q; want exact project/agreement lineage only without source contents", metadata, event.Body, event.Subject)
	}

	stalePreviewResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/preview", mustMarshalWorkflowJSON(t, baselineDraft))
	if stalePreviewResponse.Code != http.StatusConflict || !strings.Contains(stalePreviewResponse.Body.String(), "no longer matches") ||
		strings.Contains(stalePreviewResponse.Body.String(), privateSourceMarker) {
		t.Fatalf("POST /api/v1/execution/drafts/preview(superseded exact assertion) = %d %s; want redacted 409 for only the dependent draft", stalePreviewResponse.Code, stalePreviewResponse.Body.String())
	}

	successorDraft := validPreviewRequest(successorAssertion)
	successorDraft.InvoiceDate = baselineDraft.InvoiceDate
	successorDraft.Items[0].UnitAmount = "90.00"
	successorPreview := previewWorkflowDraft(t, handler, successorDraft)
	if successorPreview.SourceFrontierStatus != "checked" || len(successorPreview.BlockingSources) != 0 ||
		len(successorPreview.Evidence) != 1 || successorPreview.Evidence[0].AssertionID != successorAssertion.ID ||
		successorPreview.Evidence[0].Version != successorAssertion.Version || successorPreview.Evidence[0].SourceID != amendmentSource.ID ||
		successorPreview.Evidence[0].SourceSHA != amendmentSource.SHA256 {
		t.Fatalf("refreshed successor draft preview = %+v; want exact current assertion/version/source after amendment", successorPreview)
	}
	if successorPreview.Preview.PayloadSHA256 == baselineBefore.Preview.PayloadSHA256 {
		t.Fatalf("refreshed successor payload digest = %q, want a change from baseline preview %q", successorPreview.Preview.PayloadSHA256, baselineBefore.Preview.PayloadSHA256)
	}

	projectPeerAfter := previewWorkflowDraft(t, handler, projectPeerDraft)
	if projectPeerAfter.Preview.CandidateOperationID != projectPeerBefore.Preview.CandidateOperationID ||
		projectPeerAfter.Preview.PayloadSHA256 != projectPeerBefore.Preview.PayloadSHA256 || len(projectPeerAfter.BlockingSources) != 0 ||
		len(projectPeerAfter.Evidence) != 1 || projectPeerAfter.Evidence[0].AssertionID != projectPeerAssertion.ID ||
		projectPeerAfter.Evidence[0].Version != projectPeerAssertion.Version || projectPeerAfter.Evidence[0].SourceID != projectPeerSource.ID {
		t.Fatalf("same-project different-agreement refreshed preview = %+v; want unchanged exact assertion and payload", projectPeerAfter)
	}
	crossProjectAfter := previewWorkflowDraft(t, handler, crossProjectDraft)
	if crossProjectAfter.Preview.CandidateOperationID != crossProjectBefore.Preview.CandidateOperationID ||
		crossProjectAfter.Preview.PayloadSHA256 != crossProjectBefore.Preview.PayloadSHA256 || len(crossProjectAfter.BlockingSources) != 0 ||
		len(crossProjectAfter.Evidence) != 1 || crossProjectAfter.Evidence[0].AssertionID != crossProjectAssertion.ID ||
		crossProjectAfter.Evidence[0].Version != crossProjectAssertion.Version || crossProjectAfter.Evidence[0].SourceID != crossProjectSource.ID {
		t.Fatalf("cross-project refreshed preview = %+v; want unchanged exact assertion and payload", crossProjectAfter)
	}

	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified || verification.SyntheticSessionSourcesChecked != 4 ||
		verification.SyntheticSessionAssertionsChecked != 4 {
		t.Fatalf("execution.Ledger.VerifyExecutionReceiptChain(after amendment) = %+v, %v; want four exact source/assertion links verified", verification, err)
	}
	activity, err := ledger.ListOperationActivity(context.Background(), 10)
	if err != nil || len(activity) != 0 {
		t.Fatalf("execution.Ledger.ListOperationActivity(after amendment previews) = %+v, %v; want no saved operations or provider attempts", activity, err)
	}
}
