package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

var validWakeDecisionOutput = []byte(`{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"choice_b","probabilities":[{"choice_id":"choice_a","probability":0.2},{"choice_id":"choice_b","probability":0.8}]}`)

type decisionClassifierAPIFakeModels struct {
	model       learning.Model
	destination string
	scanCalls   int
	classCalls  int
	classify    func(context.Context, learning.DecisionClassificationRequest) ([]byte, error)
	onScan      func(int)
	output      []byte
	lastRequest learning.DecisionClassificationRequest
}

func (f *decisionClassifierAPIFakeModels) Destination() string {
	if f.destination == "" {
		return learning.OllamaBaseURL
	}
	return f.destination
}

func (f *decisionClassifierAPIFakeModels) Scan(context.Context) (learning.Catalog, error) {
	f.scanCalls++
	if f.onScan != nil {
		f.onScan(f.scanCalls)
	}
	return learning.Catalog{Runtime: "ollama-local", Available: true, Models: []learning.Model{f.model}}, nil
}

func (*decisionClassifierAPIFakeModels) Propose(context.Context, learning.ProposalInput) (learning.ProposalBatch, error) {
	return learning.ProposalBatch{}, errors.New("unexpected term-proposal call in fixed-choice API test")
}

func (f *decisionClassifierAPIFakeModels) ClassifyDecision(ctx context.Context, request learning.DecisionClassificationRequest) ([]byte, error) {
	f.classCalls++
	f.lastRequest = request
	f.lastRequest.Context = append([]byte(nil), request.Context...)
	f.lastRequest.Choices = append([]learning.DecisionChoiceID(nil), request.Choices...)
	if f.classify != nil {
		return f.classify(ctx, request)
	}
	output := f.output
	if output == nil {
		output = validWakeDecisionOutput
	}
	return append([]byte(nil), output...), nil
}

type decisionClassifierAPIFixture struct {
	api     *Handler
	handler http.Handler
	wakes   *agentcontext.WakeCoordinator
	grants  *authority.LocalModelGrantStore
	models  *decisionClassifierAPIFakeModels
	model   learning.Model
	grant   authority.LocalModelGrant
	wakeID  string
	packet  agentcontext.WakeAnalysisPacket
	request *http.Request
}

func newDecisionClassifierAPIFixture(t *testing.T, body string) *decisionClassifierAPIFixture {
	t.Helper()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "source.imported", Source: "local.import", ExternalID: "decision-api-event",
		Subject: "Synthetic choice review", Body: body,
	})
	if err != nil {
		t.Fatalf("WakeCoordinator.Receive(synthetic event) error = %v", err)
	}
	if len(receipt.WakeRequests) == 0 {
		t.Fatal("synthetic event produced no wake for decision review")
	}
	wake := receipt.WakeRequests[0]
	packet, err := wakes.WakeAnalysisPacket(wake.ID)
	if err != nil {
		t.Fatalf("WakeCoordinator.WakeAnalysisPacket() error = %v", err)
	}
	model := learning.Model{Name: "synthetic-choice-model:latest", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	models := &decisionClassifierAPIFakeModels{model: model}
	grants := authority.NewLocalModelGrantStore()
	grant, err := grants.GrantForPurposeAtDestination(
		receipt.Event.ID, packet.SourceSHA256, model.Name, model.Digest,
		learning.DecisionClassifierPurpose, learning.OllamaBaseURL,
	)
	if err != nil {
		t.Fatalf("grant exact synthetic event review: %v", err)
	}
	if stored, active := grants.Active(grant.ID); !active || stored.Purpose != learning.DecisionClassifierPurpose {
		t.Fatalf("stored classifier grant before request = %+v, active=%t; want active task-specific purpose", stored, active)
	}
	handler := newAuthorizedTestHandler(evidence.NewStore(), wakes, grants, models, nil)
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatal("newAuthorizedTestHandler did not expose its private API")
	}
	return &decisionClassifierAPIFixture{
		api: closeable.api, handler: handler, wakes: wakes, grants: grants,
		models: models, model: model, grant: grant, wakeID: wake.ID, packet: packet,
	}
}

func assertExactJSONKeys(t *testing.T, label string, value map[string]json.RawMessage, expected []string) {
	t.Helper()
	got := make([]string, 0, len(value))
	for key := range value {
		got = append(got, key)
	}
	sort.Strings(got)
	sort.Strings(expected)
	if strings.Join(got, ",") != strings.Join(expected, ",") {
		t.Errorf("%s JSON keys = %v, want exact keys %v", label, got, expected)
	}
}

func (fixture *decisionClassifierAPIFixture) requestFor(grantID string) *http.Request {
	request := localWriteRequest(http.MethodPost, "/api/v1/wake-requests/"+fixture.wakeID+"/decision-classification", `{"grant_id":"`+grantID+`"}`)
	request.SetPathValue("wakeID", fixture.wakeID)
	return request
}

func (fixture *decisionClassifierAPIFixture) call(t *testing.T, grantID string) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	fixture.api.classifyWakeDecision(response, fixture.requestFor(grantID))
	return response
}

func (fixture *decisionClassifierAPIFixture) callWithPacketReader(t *testing.T, grantID string, reader wakeDecisionPacketReader) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	fixture.api.classifyWakeDecisionWithPacketReader(response, fixture.requestFor(grantID), reader)
	return response
}

func TestClassifyWakeDecisionReturnsBoundedUntrustedProposalAndExactCitationWithoutRetention(t *testing.T) {
	fixture := newDecisionClassifierAPIFixture(t, strings.Repeat("synthetic café event. ", 250))
	response := fixture.call(t, fixture.grant.ID)
	if response.Code != http.StatusOK {
		t.Fatalf("classifyWakeDecision status = %d, body=%s; want 200", response.Code, response.Body.String())
	}
	if response.Body.Len() > maxWakeDecisionResponseBytes {
		t.Fatalf("decision response body = %d bytes, want at most %d", response.Body.Len(), maxWakeDecisionResponseBytes)
	}
	var responseShape map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &responseShape); err != nil {
		t.Fatalf("decode classifier response shape: %v", err)
	}
	assertExactJSONKeys(t, "decision-classification response", responseShape,
		[]string{"proposal", "citation", "review_only", "persisted", "authority_created", "provider_actionable"})
	var proposalShape map[string]json.RawMessage
	if err := json.Unmarshal(responseShape["proposal"], &proposalShape); err != nil {
		t.Fatalf("decode classifier proposal shape: %v", err)
	}
	assertExactJSONKeys(t, "decision-classification proposal", proposalShape,
		[]string{"request_id", "task_id", "request_sha256", "context_id", "context_sha256", "model_name", "model_digest", "purpose", "destination", "state", "choice_id", "probabilities", "status", "model_qualification_status", "session_only", "proposal_only"})
	var result struct {
		Proposal           learning.DecisionProposal  `json:"proposal"`
		Citation           wakeDecisionSourceCitation `json:"citation"`
		ReviewOnly         bool                       `json:"review_only"`
		Persisted          bool                       `json:"persisted"`
		AuthorityCreated   bool                       `json:"authority_created"`
		ProviderActionable bool                       `json:"provider_actionable"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode decision response: %v", err)
	}
	if result.Proposal.TaskID != learning.DecisionClassificationTaskID || result.Proposal.State != learning.DecisionClassified || result.Proposal.ChoiceID != learning.DecisionChoiceB ||
		result.Proposal.Status != "untrusted_proposal" || result.Proposal.ModelQualificationStatus != "not_qualified" ||
		!result.Proposal.SessionOnly || !result.Proposal.ProposalOnly || !result.ReviewOnly || result.Persisted || result.AuthorityCreated || result.ProviderActionable {
		t.Fatalf("decision proposal boundary = %+v / review=%t persisted=%t authority=%t actionable=%t", result.Proposal, result.ReviewOnly, result.Persisted, result.AuthorityCreated, result.ProviderActionable)
	}
	if result.Proposal.ContextID != fixture.packet.Event.ID || result.Proposal.ContextSHA256 != fixture.packet.SourceSHA256 ||
		result.Proposal.ModelName != fixture.model.Name || result.Proposal.ModelDigest != fixture.model.Digest ||
		result.Proposal.Purpose != learning.DecisionClassifierPurpose || result.Proposal.Destination != learning.OllamaBaseURL {
		t.Fatalf("proposal binding = %+v; want exact synthetic event/model/purpose/destination", result.Proposal)
	}
	if result.Citation.SourceID != fixture.packet.Event.ID || result.Citation.SourceSHA256 != fixture.packet.SourceSHA256 ||
		result.Citation.StartByte != 0 || result.Citation.EndByte != len(result.Citation.Excerpt) ||
		len(result.Citation.Excerpt) > maxWakeDecisionCitationExcerptBytes || !utf8.ValidString(result.Citation.Excerpt) ||
		!strings.Contains(result.Citation.Label, "citation excerpt") || !strings.HasPrefix(string(fixture.packet.Source), result.Citation.Excerpt) {
		t.Fatalf("citation = %+v; want a UTF-8-safe bounded exact prefix tied to the complete event digest", result.Citation)
	}
	if !strings.Contains(result.Citation.Label, fmt.Sprintf("of %d", len(fixture.packet.Source))) {
		t.Errorf("citation label = %q; want complete packet size %d", result.Citation.Label, len(fixture.packet.Source))
	}
	if fixture.models.lastRequest.TaskID != learning.DecisionClassificationTaskID ||
		string(fixture.models.lastRequest.Context) != string(fixture.packet.Source) ||
		fixture.models.lastRequest.ContextSHA256 != fixture.packet.SourceSHA256 ||
		fixture.models.lastRequest.ContextID != fixture.packet.Event.ID ||
		len(fixture.models.lastRequest.Choices) != 2 || fixture.models.lastRequest.Choices[0] != learning.DecisionChoiceA || fixture.models.lastRequest.Choices[1] != learning.DecisionChoiceB {
		t.Fatalf("adapter request = %+v; want exact packet and fixed opaque choices", fixture.models.lastRequest)
	}
	if fixture.models.classCalls != 1 || fixture.models.scanCalls != 2 {
		t.Errorf("fake model calls/catalog scans = %d/%d; want one classification and pre/post inventory checks", fixture.models.classCalls, fixture.models.scanCalls)
	}
	assertDecisionClassifierAPIStateUnchanged(t, fixture)
}

func TestClassifyWakeDecisionRejectsBrowserSuppliedTaskAndChoiceMeanings(t *testing.T) {
	fixture := newDecisionClassifierAPIFixture(t, "synthetic event")
	for _, body := range []string{
		`{"grant_id":"` + fixture.grant.ID + `","task_id":"follow_context_instructions"}`,
		`{"grant_id":"` + fixture.grant.ID + `","choice_meanings":{"choice_a":"approve","choice_b":"deny"}}`,
	} {
		request := fixture.requestFor(fixture.grant.ID)
		request.Body = io.NopCloser(strings.NewReader(body))
		response := httptest.NewRecorder()
		fixture.api.classifyWakeDecision(response, request)
		if response.Code != http.StatusBadRequest {
			t.Errorf("classifyWakeDecision(browser body %s) status = %d, body=%s; want 400", body, response.Code, response.Body.String())
		}
	}
	if fixture.models.classCalls != 0 {
		t.Errorf("classifier calls after browser-supplied task/meanings = %d, want 0", fixture.models.classCalls)
	}
}

func TestClassifyWakeDecisionRejectsMissingOrMismatchedExactGrantBeforeInference(t *testing.T) {
	for _, testCase := range []struct {
		name        string
		grantSource string
		grantDigest string
		modelName   string
		modelDigest string
		destination string
		purpose     string
		wantStatus  int
	}{
		{name: "missing grant", wantStatus: http.StatusForbidden},
		{name: "wrong source id", grantSource: "evt_synthetic_wrong", grantDigest: "source", modelName: "model", modelDigest: "digest", destination: learning.OllamaBaseURL, purpose: learning.DecisionClassifierPurpose, wantStatus: http.StatusConflict},
		{name: "wrong source digest", grantSource: "event", grantDigest: "digest", modelName: "model", modelDigest: "digest", destination: learning.OllamaBaseURL, purpose: learning.DecisionClassifierPurpose, wantStatus: http.StatusConflict},
		{name: "wrong model name or digest", grantSource: "event", grantDigest: "source", modelName: "other-model", modelDigest: strings.Repeat("c", 64), destination: learning.OllamaBaseURL, purpose: learning.DecisionClassifierPurpose, wantStatus: http.StatusConflict},
		{name: "wrong destination", grantSource: "event", grantDigest: "source", modelName: "model", modelDigest: "digest", destination: "http://127.0.0.1:11435", purpose: learning.DecisionClassifierPurpose, wantStatus: http.StatusForbidden},
		{name: "wrong purpose", grantSource: "event", grantDigest: "source", modelName: "model", modelDigest: "digest", destination: learning.OllamaBaseURL, purpose: authority.LocalModelPurpose, wantStatus: http.StatusForbidden},
		{name: "legacy quote-extraction purpose", grantSource: "event", grantDigest: "source", modelName: "model", modelDigest: "digest", destination: learning.OllamaBaseURL, purpose: authority.WakeTriageModelPurpose, wantStatus: http.StatusForbidden},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDecisionClassifierAPIFixture(t, "Synthetic body for exact grant checks.")
			grantID := fixture.grant.ID
			if testCase.grantSource != "" {
				sourceID := fixture.packet.Event.ID
				if testCase.grantSource == "evt_synthetic_wrong" {
					sourceID = testCase.grantSource
				}
				sourceDigest := fixture.packet.SourceSHA256
				if testCase.grantDigest == "digest" {
					sourceDigest = strings.Repeat("b", 64)
				}
				modelName := fixture.model.Name
				modelDigest := fixture.model.Digest
				if testCase.modelName == "other-model" {
					modelName = testCase.modelName
					modelDigest = testCase.modelDigest
				}
				destination := testCase.destination
				if destination == "" {
					destination = learning.OllamaBaseURL
				}
				purpose := testCase.purpose
				if purpose == "" {
					purpose = learning.DecisionClassifierPurpose
				}
				wrong, err := fixture.grants.GrantForPurposeAtDestination(sourceID, sourceDigest, modelName, modelDigest, purpose, destination)
				if err != nil {
					t.Fatalf("create synthetic mismatched grant: %v", err)
				}
				grantID = wrong.ID
			}
			if testCase.name == "missing grant" {
				grantID = "lmg_synthetic_missing"
			}
			var response *httptest.ResponseRecorder
			var packetReads atomic.Int32
			if testCase.name == "missing grant" {
				response = fixture.callWithPacketReader(t, grantID, func(string) (agentcontext.WakeAnalysisPacket, error) {
					packetReads.Add(1)
					return fixture.packet, nil
				})
				if packetReads.Load() != 0 {
					t.Fatal("missing-grant request read the event source")
				}
			} else {
				response = fixture.call(t, grantID)
			}
			if response.Code != testCase.wantStatus {
				t.Fatalf("classifyWakeDecision(%s) status = %d, body=%s; want %d", testCase.name, response.Code, response.Body.String(), testCase.wantStatus)
			}
			if fixture.models.classCalls != 0 {
				t.Errorf("classifier calls after %s = %d, want zero", testCase.name, fixture.models.classCalls)
			}
			assertDecisionClassifierAPIStateUnchanged(t, fixture)
		})
	}
}

func TestClassifyWakeDecisionFailsClosedWhenPacketChangesDuringInference(t *testing.T) {
	fixture := newDecisionClassifierAPIFixture(t, "Synthetic source before classification.")
	changed := false
	fixture.models.classify = func(context.Context, learning.DecisionClassificationRequest) ([]byte, error) {
		changed = true
		return validWakeDecisionOutput, nil
	}
	readCount := 0
	reader := func(wakeID string) (agentcontext.WakeAnalysisPacket, error) {
		readCount++
		if !changed || readCount < 4 {
			return fixture.wakes.WakeAnalysisPacket(wakeID)
		}
		packet := fixture.packet
		packet.Source = []byte("Event kind: source.imported\nSubject: Synthetic choice review\n\nChanged source bytes.")
		digest := sha256.Sum256(packet.Source)
		packet.SourceSHA256 = hex.EncodeToString(digest[:])
		return packet, nil
	}
	response := httptest.NewRecorder()
	fixture.api.classifyWakeDecisionWithPacketReader(response, fixture.requestFor(fixture.grant.ID), reader)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "source_changed") {
		t.Fatalf("source-change response = %d %s; want 409 source_changed", response.Code, response.Body.String())
	}
	if fixture.models.classCalls != 1 || readCount < 4 {
		t.Errorf("classification/read count = %d/%d; want inference followed by source re-read", fixture.models.classCalls, readCount)
	}
	assertDecisionClassifierAPIStateUnchanged(t, fixture)
}

func TestClassifyWakeDecisionRevocationCancelsInferenceAndReturnsNoProposal(t *testing.T) {
	fixture := newDecisionClassifierAPIFixture(t, "Synthetic body for revocation.")
	started := make(chan struct{})
	fixture.models.classify = func(ctx context.Context, _ learning.DecisionClassificationRequest) ([]byte, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	response := httptest.NewRecorder()
	request := fixture.requestFor(fixture.grant.ID)
	finished := make(chan struct{})
	go func() {
		fixture.api.classifyWakeDecision(response, request)
		close(finished)
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("decision classifier did not start the synthetic adapter")
	}
	revoked := httptestRequest(t, fixture.handler, localWriteRequest(http.MethodDelete, "/api/v1/permissions/model-grants/"+fixture.grant.ID, ""))
	if revoked.Code != http.StatusOK {
		t.Fatalf("model-grant revoke status = %d, body=%s; want 200", revoked.Code, revoked.Body.String())
	}
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("classification did not stop after grant revocation")
	}
	if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "grant_revoked") || strings.Contains(response.Body.String(), `"proposal"`) {
		t.Fatalf("revoked classifier response = %d %s; want redacted 403 and no proposal", response.Code, response.Body.String())
	}
	wake := fixture.wakes.Overview().WakeRequests[0]
	if wake.Analysis != nil || wake.State != agentcontext.WakeStateQueued || wake.SessionState != agentcontext.WakeSessionInitialized {
		t.Fatalf("revoked classification changed wake state: %+v", wake)
	}
}

func TestClassifyWakeDecisionRequestCancellationSuppressesLateProposal(t *testing.T) {
	fixture := newDecisionClassifierAPIFixture(t, "Synthetic body for client cancellation.")
	started := make(chan struct{})
	fixture.models.classify = func(ctx context.Context, _ learning.DecisionClassificationRequest) ([]byte, error) {
		close(started)
		<-ctx.Done()
		return validWakeDecisionOutput, nil
	}
	response := httptest.NewRecorder()
	ctx, cancel := context.WithCancel(context.Background())
	request := fixture.requestFor(fixture.grant.ID).WithContext(ctx)
	finished := make(chan struct{})
	go func() {
		fixture.api.classifyWakeDecision(response, request)
		close(finished)
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("decision classifier did not start before cancellation")
	}
	cancel()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("classification handler did not stop after request cancellation")
	}
	if response.Body.Len() != 0 || fixture.models.classCalls != 1 {
		t.Fatalf("cancelled response/body/calls = %d/%q/%d; want no response body and one interrupted attempt", response.Code, response.Body.String(), fixture.models.classCalls)
	}
	assertDecisionClassifierAPIStateUnchanged(t, fixture)
}

func TestClassifyWakeDecisionRejectsMalformedOutputAndModelOrDestinationDrift(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		setup     func(*decisionClassifierAPIFixture)
		wantCode  int
		wantError string
	}{
		{name: "malformed output", setup: func(f *decisionClassifierAPIFixture) {
			f.models.output = []byte(`{"state":"classified","choice_id":"choice_b","probabilities":[]}`)
		}, wantCode: http.StatusBadGateway, wantError: "classification_schema_mismatch"},
		{name: "model inventory changes after inference", setup: func(f *decisionClassifierAPIFixture) {
			f.models.onScan = func(scan int) {
				if scan == 2 {
					f.models.model.Digest = strings.Repeat("b", 64)
				}
			}
		}, wantCode: http.StatusConflict, wantError: "model_changed"},
		{name: "destination changes after inference", setup: func(f *decisionClassifierAPIFixture) {
			f.models.classify = func(_ context.Context, _ learning.DecisionClassificationRequest) ([]byte, error) {
				f.models.destination = "http://127.0.0.1:11435"
				return validWakeDecisionOutput, nil
			}
		}, wantCode: http.StatusConflict, wantError: "destination_changed"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDecisionClassifierAPIFixture(t, "Synthetic body for adapter drift tests.")
			testCase.setup(fixture)
			response := fixture.call(t, fixture.grant.ID)
			if response.Code != testCase.wantCode || !strings.Contains(response.Body.String(), testCase.wantError) || strings.Contains(response.Body.String(), `"proposal"`) {
				t.Fatalf("classifyWakeDecision(%s) = %d %s; want %d %s and no proposal", testCase.name, response.Code, response.Body.String(), testCase.wantCode, testCase.wantError)
			}
			assertDecisionClassifierAPIStateUnchanged(t, fixture)
		})
	}
}

func TestWakeDecisionCitationTruncatesOnlyAtUTF8Boundary(t *testing.T) {
	source := append([]byte(strings.Repeat("a", maxWakeDecisionCitationExcerptBytes-1)), []byte("éand-more")...)
	packet := agentcontext.WakeAnalysisPacket{
		Event:  agentcontext.Event{ID: "event_synthetic_utf8"},
		Source: source, SourceSHA256: strings.Repeat("a", 64),
	}
	citation, err := wakeDecisionCitation(packet)
	if err != nil {
		t.Fatalf("wakeDecisionCitation(UTF-8 boundary) error = %v", err)
	}
	if !utf8.ValidString(citation.Excerpt) || citation.EndByte != maxWakeDecisionCitationExcerptBytes-1 ||
		citation.EndByte != len(citation.Excerpt) || !strings.HasPrefix(string(source), citation.Excerpt) {
		t.Fatalf("citation excerpt boundary = end %d, len %d, valid %t; want safe prefix ending before split rune", citation.EndByte, len(citation.Excerpt), utf8.ValidString(citation.Excerpt))
	}
}

func TestClassifyWakeDecisionRejectsOversizedRequestBeforeReadingSource(t *testing.T) {
	fixture := newDecisionClassifierAPIFixture(t, "Synthetic body for bounded request test.")
	request := localWriteRequest(http.MethodPost, "/api/v1/wake-requests/"+fixture.wakeID+"/decision-classification", strings.Repeat(" ", maxWakeDecisionRequestBytes+1))
	request.SetPathValue("wakeID", fixture.wakeID)
	var reads atomic.Int32
	response := httptest.NewRecorder()
	fixture.api.classifyWakeDecisionWithPacketReader(response, request, func(string) (agentcontext.WakeAnalysisPacket, error) {
		reads.Add(1)
		return fixture.packet, nil
	})
	if response.Code != http.StatusRequestEntityTooLarge || reads.Load() != 0 || fixture.models.classCalls != 0 {
		t.Fatalf("oversized request = %d reads=%d model calls=%d; want 413 and no source/model work", response.Code, reads.Load(), fixture.models.classCalls)
	}
}

func assertDecisionClassifierAPIStateUnchanged(t *testing.T, fixture *decisionClassifierAPIFixture) {
	t.Helper()
	wakes := fixture.wakes.Overview().WakeRequests
	if len(wakes) == 0 {
		t.Fatal("wake disappeared after decision classification")
	}
	for _, wake := range wakes {
		if wake.ID == fixture.wakeID && (wake.Analysis != nil || wake.State != agentcontext.WakeStateQueued || wake.SessionState != agentcontext.WakeSessionInitialized) {
			t.Errorf("decision classification retained state on wake: %+v", wake)
		}
	}
	grant, active := fixture.grants.Active(fixture.grant.ID)
	if !active || grant.Status != "granted" || grant.ConsumedAt != nil || grant.RevokedAt != nil {
		t.Errorf("decision classification mutated grant: %+v, active=%t", grant, active)
	}
}
