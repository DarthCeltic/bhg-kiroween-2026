package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestAcceptedAgreementAmendmentRoutesOnePrivacyMinimalWakeToCurrentSubscribers(t *testing.T) {
	store := evidence.NewStore()
	wakes := agentcontext.NewWakeCoordinator()
	handler := newHandler(store, wakes, authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, nil,
		"127.0.0.1:8787", "http://127.0.0.1:5173")
	closeable := handler.(*closeableHandler)
	handler = qualifyAPIHandlerForTest(handler)

	baselineText := "Synthetic baseline agreement source."
	baseline := importWorkflowSource(t, handler, "synthetic-baseline.txt", "project-wake", "agreement-wake", baselineText)
	baselineSpan := createWorkflowSpan(t, handler, baseline.ID, len(baselineText))
	baselineAssertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: baselineSpan.ID, ProjectID: "project-wake", AgreementID: "agreement-wake",
		Predicate: "Payment term", Value: "Net 30", ValidFrom: "2026-01-01", ValidUntil: "2026-12-31",
	})
	if got := wakes.Overview(); len(got.Events) != 0 || len(got.WakeRequests) != 0 {
		t.Fatalf("non-superseding assertion routed events/wakes = %d/%d, want 0/0", len(got.Events), len(got.WakeRequests))
	}

	// Change subscriptions before accepting the amendment. Only the curator is
	// subscribed to this event at routing time.
	for agentID, subscriptions := range map[string][]string{
		"commitments-reviewer": {},
		"continuity-curator":   {"agreement.amended"},
		"event-triage":         {"source.imported"},
	} {
		response := apiJSON(t, handler, http.MethodPut, "/api/v1/agents/"+agentID+"/subscriptions",
			mustMarshalWorkflowJSON(t, map[string]any{"subscriptions": subscriptions}))
		if response.Code != http.StatusOK {
			t.Fatalf("PUT /api/v1/agents/%s/subscriptions = %d %s, want 200", agentID, response.Code, response.Body.String())
		}
	}

	const sourceSecret = "SYNTHETIC_SOURCE_TEXT_MUST_NOT_ENTER_WAKE_91a2"
	const assertionSecret = "SYNTHETIC_ASSERTION_VALUE_MUST_NOT_ENTER_WAKE_3c4d"
	amendmentText := "Synthetic amendment: " + sourceSecret
	amendmentSource := importWorkflowSource(t, handler, "synthetic-amendment.txt", "project-wake", "agreement-wake", amendmentText)
	amendmentSpan := createWorkflowSpan(t, handler, amendmentSource.ID, len(amendmentText))
	invalidSupersession := apiJSON(t, handler, http.MethodPost, "/api/v1/assertions", mustMarshalWorkflowJSON(t, evidence.AssertionInput{
		SpanID: amendmentSpan.ID, ProjectID: "project-wake", AgreementID: "agreement-wake",
		Predicate: "Payment term", Value: assertionSecret, ValidFrom: "2026-07-01", ValidUntil: "2026-12-31",
		SupersedesAssertionID: "ast_missing_synthetic_predecessor",
	}))
	if invalidSupersession.Code != http.StatusNotFound || len(wakes.Overview().Events) != 0 {
		t.Fatalf("POST /api/v1/assertions with unknown predecessor = %d %s and %d events; want rejection before amendment routing", invalidSupersession.Code, invalidSupersession.Body.String(), len(wakes.Overview().Events))
	}
	if got := store.Overview(); len(got.Assertions) != 1 || got.Assertions[0].ID != baselineAssertion.ID {
		t.Fatalf("evidence after rejected supersession = %d assertions, want only baseline %s", len(got.Assertions), baselineAssertion.ID)
	}
	amendedAssertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: amendmentSpan.ID, ProjectID: "project-wake", AgreementID: "agreement-wake",
		Predicate: "Payment term", Value: assertionSecret, ValidFrom: "2026-07-01", ValidUntil: "2026-12-31",
		SupersedesAssertionID: baselineAssertion.ID,
	})
	if amendedAssertion.SupersedesAssertion != baselineAssertion.ID || amendedAssertion.Version != baselineAssertion.Version+1 {
		t.Fatalf("POST /api/v1/assertions accepted amendment = %+v, want successor to %s at next version", amendedAssertion, baselineAssertion.ID)
	}

	readWorkbench := func() agentcontext.WakeOverview {
		t.Helper()
		response := apiJSON(t, handler, http.MethodGet, "/api/v1/workbench", "")
		if response.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/workbench = %d %s, want 200", response.Code, response.Body.String())
		}
		var payload struct {
			Wakes agentcontext.WakeOverview `json:"wakes"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode GET /api/v1/workbench wake overview: %v", err)
		}
		return payload.Wakes
	}
	overview := readWorkbench()
	if len(overview.Events) != 1 || len(overview.WakeRequests) != 1 {
		t.Fatalf("GET /api/v1/workbench after amendment = %d events/%d wakes; want one each", len(overview.Events), len(overview.WakeRequests))
	}
	event := overview.Events[0]
	wake := overview.WakeRequests[0]
	if event.Kind != "agreement.amended" || event.Source != "local.manual" || event.ExternalID == "" ||
		wake.EventID != event.ID || wake.AgentID != "continuity-curator" {
		t.Fatalf("amendment routing event/wake = %+v / %+v; want one agreement.amended event and only the current subscriber", event, wake)
	}
	if strings.Contains(event.Body, sourceSecret) || strings.Contains(event.Body, assertionSecret) ||
		strings.Contains(event.Subject, sourceSecret) || strings.Contains(event.Subject, assertionSecret) {
		t.Fatal("agreement amendment event exposed source text or assertion value")
	}
	var metadata map[string]json.RawMessage
	if err := json.Unmarshal([]byte(event.Body), &metadata); err != nil {
		t.Fatalf("decode privacy-minimal amendment metadata: %v", err)
	}
	wantFields := []string{"project_id", "agreement_id", "assertion_id", "assertion_version", "supersedes_assertion_id", "source_id", "source_sha256"}
	if len(metadata) != len(wantFields) {
		t.Fatalf("amendment metadata fields = %#v; want only IDs, version, and digest", metadata)
	}
	for _, field := range wantFields {
		if _, ok := metadata[field]; !ok {
			t.Errorf("amendment metadata is missing %q: %#v", field, metadata)
		}
	}
	var linked struct {
		ProjectID             string `json:"project_id"`
		AgreementID           string `json:"agreement_id"`
		AssertionID           string `json:"assertion_id"`
		AssertionVersion      int    `json:"assertion_version"`
		SupersedesAssertionID string `json:"supersedes_assertion_id"`
		SourceID              string `json:"source_id"`
		SourceSHA256          string `json:"source_sha256"`
	}
	if err := json.Unmarshal([]byte(event.Body), &linked); err != nil {
		t.Fatalf("decode linked amendment identity metadata: %v", err)
	}
	if linked.ProjectID != amendedAssertion.ProjectID || linked.AgreementID != amendedAssertion.AgreementID ||
		linked.AssertionID != amendedAssertion.ID || linked.AssertionVersion != amendedAssertion.Version ||
		linked.SupersedesAssertionID != baselineAssertion.ID || linked.SourceID != amendmentSource.ID ||
		linked.SourceSHA256 != amendmentSource.SHA256 {
		t.Fatalf("amendment event metadata = %+v; want exact accepted assertion/source identities and digest", linked)
	}

	// The exact accepted assertion/version is the event idempotency unit. The
	// assertion POST itself creates a fresh version on a repeated POST.
	replayed, err := closeable.api.emitAgreementAmendedEvent(amendedAssertion)
	if err != nil || !replayed.Duplicate || replayed.Event.ID != event.ID || replayed.Event.ExternalID != event.ExternalID ||
		len(replayed.WakeRequests) != 1 || replayed.WakeRequests[0].ID != wake.ID {
		t.Fatalf("replay same accepted assertion event = %+v, %v; want same event and wake without new queue entries", replayed, err)
	}
	afterReplay := readWorkbench()
	if len(afterReplay.Events) != 1 || len(afterReplay.WakeRequests) != 1 {
		t.Fatalf("GET /api/v1/workbench after event replay = %d events/%d wakes; want unchanged 1/1", len(afterReplay.Events), len(afterReplay.WakeRequests))
	}
}

func TestSupersedingAssertionIsNotRecordedWhenAmendmentWakeCannotQueue(t *testing.T) {
	store := evidence.NewStore()
	wakes := agentcontext.NewWakeCoordinator()
	handler := newHandler(store, wakes, authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, nil,
		"127.0.0.1:8787", "http://127.0.0.1:5173")
	closeable := handler.(*closeableHandler)
	handler = qualifyAPIHandlerForTest(handler)

	baselineText := "Synthetic baseline terms."
	baseline := importWorkflowSource(t, handler, "synthetic-wake-failure-baseline.txt", "project-failure", "agreement-failure", baselineText)
	baselineSpan := createWorkflowSpan(t, handler, baseline.ID, len(baselineText))
	baselineAssertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: baselineSpan.ID, ProjectID: "project-failure", AgreementID: "agreement-failure",
		Predicate: "Payment term", Value: "Net 30", ValidFrom: "2026-01-01", ValidUntil: "2026-12-31",
	})

	amendmentText := "Synthetic amendment terms."
	amendment := importWorkflowSource(t, handler, "synthetic-wake-failure-amendment.txt", "project-failure", "agreement-failure", amendmentText)
	amendmentSpan := createWorkflowSpan(t, handler, amendment.ID, len(amendmentText))
	closeable.api.wakes = nil
	requestBody := mustMarshalWorkflowJSON(t, evidence.AssertionInput{
		SpanID: amendmentSpan.ID, ProjectID: "project-failure", AgreementID: "agreement-failure",
		Predicate: "Payment term", Value: "Net 15", ValidFrom: "2026-07-01", ValidUntil: "2026-12-31",
		SupersedesAssertionID: baselineAssertion.ID,
	})
	response := apiJSON(t, handler, http.MethodPost, "/api/v1/assertions", requestBody)
	if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), "the assertion was not accepted") {
		t.Fatalf("POST /api/v1/assertions with unavailable wake coordinator = %d %s; want explicit 500 before assertion acceptance", response.Code, response.Body.String())
	}
	if overview := store.Overview(); len(overview.Assertions) != 1 || overview.Assertions[0].ID != baselineAssertion.ID {
		t.Fatalf("evidence overview after failed amendment routing = %d assertions, want only baseline %s", len(overview.Assertions), baselineAssertion.ID)
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
		t.Fatalf("wake overview after failed amendment routing = %d events/%d wakes, want no orphan event", len(overview.Events), len(overview.WakeRequests))
	}

	// A retry after restoring the coordinator accepts exactly the next version;
	// the failed hook attempt did not consume a version or report a mutation.
	closeable.api.wakes = wakes
	retry := apiJSON(t, handler, http.MethodPost, "/api/v1/assertions", requestBody)
	var accepted evidence.Assertion
	if retry.Code != http.StatusCreated || json.Unmarshal(retry.Body.Bytes(), &accepted) != nil ||
		accepted.Version != baselineAssertion.Version+1 || accepted.SupersedesAssertion != baselineAssertion.ID {
		t.Fatalf("retry amendment after wake recovery = %d %s; want one accepted next-version assertion", retry.Code, retry.Body.String())
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 || len(overview.WakeRequests) != 1 {
		t.Fatalf("wake overview after accepted retry = %d events/%d wakes, want one routed amendment", len(overview.Events), len(overview.WakeRequests))
	}
}
