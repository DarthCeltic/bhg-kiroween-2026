package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	watchregistry "github.com/DarthCeltic/brain-housing-group/internal/watch"
)

func TestSourceCorrectionDraftRoutesAreMountedBehindTheQualifiedOwnerBoundary(t *testing.T) {
	fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
	handler := &Handler{
		evidence:              fixture.store,
		ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer(),
	}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, handler)

	requests := []*http.Request{
		httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/watch/correction-drafts", nil),
		httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/sources/"+fixture.baseline.ID+"/compare/"+fixture.comparison.ID+"/assertions/"+fixture.assertion.ID+"/correction-drafts", strings.NewReader("{}")),
		httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/watch/correction-drafts/draft-review-denied/review/options", strings.NewReader(`{"decision":"reject","confirm_exact_action":true}`)),
	}
	for _, request := range requests {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation and OS-backed user verification") {
			t.Fatalf("%s registered correction route without the qualified owner boundary = %d %s; want fail-closed 409", request.Method, response.Code, response.Body.String())
		}
	}
}

func TestSourceCorrectionDraftBindsUniqueAnchorAndLeavesAcceptedStateUntouched(t *testing.T) {
	fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
	handler, mux := newCorrectionDraftMux(t, fixture.store, true)
	before := fixture.store.Overview()

	response := postCorrectionDraft(t, mux, fixture, fixture.request)
	if response.Code != http.StatusCreated {
		t.Fatalf("POST correction draft = %d %s; want 201", response.Code, response.Body.String())
	}
	var draft sourceCorrectionDraft
	if err := json.Unmarshal(response.Body.Bytes(), &draft); err != nil {
		t.Fatalf("decode correction draft: %v", err)
	}
	if draft.ID == "" || draft.Status != "pending_owner_review" || !draft.SessionOnly || !draft.ProposalOnly ||
		draft.ProposedWording != fixture.request.ProposedWording || draft.Baseline.SHA256 != fixture.baseline.SHA256 ||
		draft.Comparison.SHA256 != fixture.comparison.SHA256 || draft.AssertionID != fixture.assertion.ID ||
		draft.AssertionVersion != fixture.assertion.Version || draft.AssertionSHA256 == "" || draft.LineageHistorySHA256 == "" || draft.EvidenceAnchor.SourceID != fixture.comparison.ID ||
		!reflect.DeepEqual(draft.AssertionPath, fixture.request.AssertionPath) || !reflect.DeepEqual(draft.ComparisonPath, []string{fixture.baseline.ID, fixture.comparison.ID}) ||
		draft.EvidenceAnchor.SourceSHA256 != fixture.comparison.SHA256 || draft.EvidenceAnchor.StartByte != fixture.request.EvidenceStartByte ||
		draft.EvidenceAnchor.ByteLength != len(fixture.request.EvidenceQuote) || draft.EvidenceAnchor.QuoteSHA256 == "" ||
		draft.SourceTextIncluded || draft.EvidenceQuoteIncluded ||
		draft.LineageVerified || draft.SemanticSupportAssessed || draft.AcceptedAssertionChanged || draft.ApprovalsInvalidated ||
		draft.SendAuthorized || draft.ProviderWritesEnabled {
		t.Fatalf("correction draft contract = %+v; want exact current evidence binding and proposal-only flags", draft)
	}
	quoteDigest := sha256.Sum256([]byte(fixture.request.EvidenceQuote))
	if draft.EvidenceAnchor.QuoteSHA256 != hex.EncodeToString(quoteDigest[:]) {
		t.Fatalf("evidence quote digest = %q; want hash of only the selected quote bytes", draft.EvidenceAnchor.QuoteSHA256)
	}
	for _, privateText := range []string{fixture.baselineText, fixture.request.EvidenceQuote} {
		if strings.Contains(response.Body.String(), privateText) {
			t.Errorf("correction draft response disclosed source text %q", privateText)
		}
	}
	if !reflect.DeepEqual(before.Assertions, fixture.store.Overview().Assertions) ||
		!reflect.DeepEqual(before.AssertionRetractions, fixture.store.Overview().AssertionRetractions) ||
		!reflect.DeepEqual(before.History, fixture.store.Overview().History) {
		t.Fatal("creating correction draft changed accepted evidence, retractions, or evidence history")
	}

	listed := listCorrectionDrafts(t, mux)
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), draft.ID) || !strings.Contains(listed.Body.String(), "pending_owner_review") {
		t.Fatalf("GET correction drafts = %d %s; want the session proposal", listed.Code, listed.Body.String())
	}
	if strings.Contains(listed.Body.String(), fixture.request.EvidenceQuote) {
		t.Errorf("GET correction drafts disclosed the evidence quote: %s", listed.Body.String())
	}
	if handler.evidence != fixture.store {
		t.Fatal("registered correction draft API lost the authoritative session evidence store")
	}
}

func TestLatestChangedWatchVersionPreparesOnlyExactCorrectionProposal(t *testing.T) {
	fixture := newSourceCorrectionDraftFixture(t, true, "Synthetic amendment: USD 60.00 per hour starts June 1.")
	prior, err := fixture.store.ImportWithScope([]byte(fixture.comparisonText), "synthetic-prior-version.txt",
		"text/plain; charset=utf-8", "Synthetic Client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("import synthetic prior version: %v", err)
	}
	handler, mux := newCorrectionDraftMux(t, fixture.store, true)
	handler.registerWatchSessionRegistryRoutes(mux)
	before := fixture.store.Overview()

	register := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources",
		`{"label":"Synthetic amendment","source_id":"`+prior.ID+`","expected_sha256":"`+prior.SHA256+`"}`)
	var registered watchSessionRegistryResponse
	if register.Code != http.StatusCreated || json.Unmarshal(register.Body.Bytes(), &registered) != nil || registered.Watch == nil {
		t.Fatalf("register synthetic prior version = %d %s; want session Watch baseline", register.Code, register.Body.String())
	}
	versionPath := "/api/v1/watch/session-sources/" + registered.Watch.ID + "/versions"
	addBaseline := watchRegistryRequest(mux, http.MethodPost, versionPath,
		`{"expected_revision":1,"source_id":"`+fixture.baseline.ID+`","expected_sha256":"`+fixture.baseline.SHA256+`"}`)
	if addBaseline.Code != http.StatusOK {
		t.Fatalf("record synthetic changed version B = %d %s", addBaseline.Code, addBaseline.Body.String())
	}
	addLatest := watchRegistryRequest(mux, http.MethodPost, versionPath,
		`{"expected_revision":2,"source_id":"`+fixture.comparison.ID+`","expected_sha256":"`+fixture.comparison.SHA256+`"}`)
	var latest watchSessionRegistryResponse
	if addLatest.Code != http.StatusOK || json.Unmarshal(addLatest.Body.Bytes(), &latest) != nil || latest.Watch == nil ||
		!latest.VersionAdded || latest.Watch.LastClassification != "changed" || latest.Watch.CurrentVersion != 3 ||
		len(latest.Watch.Versions) != 3 || latest.Watch.Versions[1].SourceID != fixture.baseline.ID ||
		latest.Watch.Versions[2].SourceID != fixture.comparison.ID || latest.Watch.Versions[0].SHA256 != latest.Watch.Versions[2].SHA256 {
		t.Fatalf("latest A-B-A Watch change = %d %+v; want exact B-to-A changed pair despite matching first/latest digests", addLatest.Code, latest)
	}
	replay := watchRegistryRequest(mux, http.MethodPost, versionPath,
		`{"expected_revision":2,"source_id":"`+fixture.comparison.ID+`","expected_sha256":"`+fixture.comparison.SHA256+`"}`)
	var replayed watchSessionRegistryResponse
	if replay.Code != http.StatusOK || json.Unmarshal(replay.Body.Bytes(), &replayed) != nil || replayed.VersionAdded ||
		replayed.Watch == nil || replayed.Watch.CurrentVersion != 3 {
		t.Fatalf("latest version replay = %d %+v; want no duplicate version", replay.Code, replayed)
	}
	fixture.request.WatchPair = correctionTestWatchPair(t, latest.Watch.SessionWatch)

	created := postCorrectionDraft(t, mux, fixture, fixture.request)
	var proposal sourceCorrectionDraft
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &proposal) != nil ||
		proposal.Status != "pending_owner_review" || !proposal.ProposalOnly || proposal.AcceptedAssertionChanged ||
		proposal.ApprovalsInvalidated || proposal.ProviderWritesEnabled || proposal.EvidenceAnchor.SourceID != fixture.comparison.ID ||
		proposal.EvidenceAnchor.SourceSHA256 != fixture.comparison.SHA256 || proposal.EvidenceAnchor.StartByte != fixture.request.EvidenceStartByte ||
		proposal.EvidenceAnchor.ByteLength != len(fixture.request.EvidenceQuote) {
		t.Fatalf("B-to-A correction proposal = %d %+v; want exact latest source citation and no accepted effect", created.Code, proposal)
	}
	quoteSHA := sha256.Sum256([]byte(fixture.request.EvidenceQuote))
	if proposal.EvidenceAnchor.QuoteSHA256 != hex.EncodeToString(quoteSHA[:]) ||
		strings.Contains(created.Body.String(), fixture.request.EvidenceQuote) {
		t.Fatalf("proposal anchor = %+v; want exact quote digest without quote disclosure", proposal.EvidenceAnchor)
	}
	if !reflect.DeepEqual(proposal.WatchPair, fixture.request.WatchPair) {
		t.Fatalf("proposal Watch pair = %+v; want exact latest watch ID/revision/version/source digests %+v", proposal.WatchPair, fixture.request.WatchPair)
	}
	missingPair := fixture.request
	missingPair.WatchPair = nil
	if response := postCorrectionDraft(t, mux, fixture, missingPair); response.Code != http.StatusConflict {
		t.Fatalf("unbound Watch proposal = %d %s; want 409", response.Code, response.Body.String())
	}
	wrongVersion := fixture.request
	wrongPair := *fixture.request.WatchPair
	wrongPair.ComparisonVersionID = latest.Watch.Versions[0].VersionID
	wrongVersion.WatchPair = &wrongPair
	if response := postCorrectionDraft(t, mux, fixture, wrongVersion); response.Code != http.StatusConflict {
		t.Fatalf("substituted Watch version = %d %s; want 409", response.Code, response.Body.String())
	}
	accept := postCorrectionReviewJSON(t, mux, proposal.ID, "options", `{"decision":"accept","confirm_exact_action":true}`)
	if accept.Code != http.StatusConflict || !strings.Contains(accept.Body.String(), "cannot atomically persist the exact owner-action proof") {
		t.Fatalf("accept correction proposal = %d %s; want explicit proof-bound acceptance blocker", accept.Code, accept.Body.String())
	}
	after := fixture.store.Overview()
	if !reflect.DeepEqual(before.Assertions, after.Assertions) || !reflect.DeepEqual(before.AssertionRetractions, after.AssertionRetractions) ||
		!reflect.DeepEqual(before.History, after.History) {
		t.Fatal("Watch alert, replay, proposal, or blocked acceptance changed accepted evidence or history")
	}

	newer, err := fixture.store.ImportWithScope([]byte("Synthetic later version: USD 70.00 per hour starts July 1."),
		"synthetic-later-version.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("import synthetic later source: %v", err)
	}
	beforeStale := fixture.store.Overview()
	advance := watchRegistryRequest(mux, http.MethodPost, versionPath,
		`{"expected_revision":3,"source_id":"`+newer.ID+`","expected_sha256":"`+newer.SHA256+`"}`)
	var advanced watchSessionRegistryResponse
	if advance.Code != http.StatusOK || json.Unmarshal(advance.Body.Bytes(), &advanced) != nil || advanced.Watch == nil ||
		advanced.Watch.Revision != 4 || advanced.Watch.CurrentVersion != 4 {
		t.Fatalf("advance Watch revision = %d %+v; want newer v4", advance.Code, advanced)
	}
	if stale := postCorrectionDraft(t, mux, fixture, fixture.request); stale.Code != http.StatusConflict ||
		!strings.Contains(stale.Body.String(), "latest Watch version pair changed") {
		t.Fatalf("proposal after later Watch revision = %d %s; want exact stale-pair 409", stale.Code, stale.Body.String())
	}
	listed := listCorrectionDrafts(t, mux)
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), `"stale_reason":"watch_version_pair_changed"`) {
		t.Fatalf("proposal after Watch advance list = %d %s; want old draft marked stale", listed.Code, listed.Body.String())
	}
	if review := postCorrectionReviewJSON(t, mux, proposal.ID, "options", `{"decision":"reject","confirm_exact_action":true}`); review.Code != http.StatusConflict {
		t.Fatalf("stale proposal owner review = %d %s; want no disposition", review.Code, review.Body.String())
	}
	afterStale := fixture.store.Overview()
	if !reflect.DeepEqual(beforeStale.Assertions, afterStale.Assertions) ||
		!reflect.DeepEqual(beforeStale.AssertionRetractions, afterStale.AssertionRetractions) ||
		!reflect.DeepEqual(beforeStale.History, afterStale.History) {
		t.Fatal("stale Watch proposal changed accepted evidence or history")
	}
}

func correctionTestWatchPair(t *testing.T, entry watchregistry.SessionWatch) *watchregistry.CurrentChangedPair {
	t.Helper()
	if len(entry.Versions) < 2 {
		t.Fatal("Watch fixture lacks exact latest version pair")
	}
	baseline, comparison := entry.Versions[len(entry.Versions)-2], entry.Versions[len(entry.Versions)-1]
	return &watchregistry.CurrentChangedPair{
		WatchID: entry.ID, Revision: entry.Revision,
		BaselineVersionID: baseline.VersionID, BaselineSourceID: baseline.SourceID, BaselineSHA256: baseline.SHA256,
		ComparisonVersionID: comparison.VersionID, ComparisonSourceID: comparison.SourceID, ComparisonSHA256: comparison.SHA256,
	}
}

func TestSourceCorrectionDraftRejectsExactDuplicate(t *testing.T) {
	fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
	_, mux := newCorrectionDraftMux(t, fixture.store, true)
	first := postCorrectionDraft(t, mux, fixture, fixture.request)
	second := postCorrectionDraft(t, mux, fixture, fixture.request)
	if first.Code != http.StatusCreated || second.Code != http.StatusConflict || !strings.Contains(second.Body.String(), "identical correction draft") {
		t.Fatalf("duplicate draft statuses = %d then %d %s; want 201 then 409", first.Code, second.Code, second.Body.String())
	}
	listed := listCorrectionDrafts(t, mux)
	if strings.Count(listed.Body.String(), "correction_") != 1 {
		t.Fatalf("GET correction drafts after duplicate = %s; want exactly one draft", listed.Body.String())
	}
}

func TestSourceCorrectionDraftDispositionRejectsExactProposalWithoutChangingAcceptedHistory(t *testing.T) {
	fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
	handler, mux := newCorrectionDraftMux(t, fixture.store, true)
	created := postCorrectionDraft(t, mux, fixture, fixture.request)
	if created.Code != http.StatusCreated {
		t.Fatalf("create correction proposal = %d %s; want 201", created.Code, created.Body.String())
	}
	var draft sourceCorrectionDraft
	if err := json.Unmarshal(created.Body.Bytes(), &draft); err != nil {
		t.Fatalf("decode correction proposal: %v", err)
	}
	before := fixture.store.Overview()
	optionsResponse := postCorrectionReviewJSON(t, mux, draft.ID, "options", `{"decision":"reject","confirm_exact_action":true}`)
	if optionsResponse.Code != http.StatusCreated || optionsResponse.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("prepare exact rejection options = %d %s; want no-store 201", optionsResponse.Code, optionsResponse.Body.String())
	}
	var options struct {
		CeremonyID string                `json:"ceremony_id"`
		Action     authority.OwnerAction `json:"action"`
		Payload    json.RawMessage       `json:"payload"`
		Evidence   json.RawMessage       `json:"evidence"`
	}
	if err := json.Unmarshal(optionsResponse.Body.Bytes(), &options); err != nil {
		t.Fatalf("decode exact rejection options: %v", err)
	}
	if options.CeremonyID == "" || options.Action.Operation != "watch.correction.reject" ||
		options.Action.AccountIdentity != "assertion:"+draft.AssertionID || options.Action.PolicyID != "bhg.watch.correction-disposition.v1" ||
		options.Action.PolicyVersion != 1 || !validCorrectionDigest(options.Action.PayloadSHA256) || !validCorrectionDigest(options.Action.EvidenceSHA256) {
		t.Fatalf("owner action = %+v, want fresh rejection bound to the exact assertion", options.Action)
	}
	var payload correctionDispositionPayload
	if err := json.Unmarshal(options.Payload, &payload); err != nil {
		t.Fatalf("decode exact rejection payload: %v", err)
	}
	wordingDigest := sha256.Sum256([]byte(draft.ProposedWording))
	if payload.DraftID != draft.ID || payload.Decision != "reject" || payload.ProposedWordingSHA256 != hex.EncodeToString(wordingDigest[:]) {
		t.Fatalf("owner action payload = %+v, want exact draft, decision and wording digest", payload)
	}
	var proofBinding correctionDispositionEvidence
	if err := json.Unmarshal(options.Evidence, &proofBinding); err != nil {
		t.Fatalf("decode exact rejection evidence: %v", err)
	}
	if proofBinding.Baseline != draft.Baseline || proofBinding.Comparison != draft.Comparison ||
		proofBinding.AssertionID != draft.AssertionID || proofBinding.AssertionVersion != draft.AssertionVersion ||
		proofBinding.AssertionSHA256 != draft.AssertionSHA256 || proofBinding.AssertionSourceID != draft.AssertionSourceID ||
		proofBinding.AssertionSourceSHA != draft.AssertionSourceSHA256 || !reflect.DeepEqual(proofBinding.AssertionPath, draft.AssertionPath) ||
		!reflect.DeepEqual(proofBinding.ComparisonPath, draft.ComparisonPath) || proofBinding.LineageHistorySHA != draft.LineageHistorySHA256 ||
		proofBinding.EvidenceAnchor != draft.EvidenceAnchor {
		t.Fatalf("owner action evidence = %+v, want all exact source, assertion, lineage and anchor bindings", proofBinding)
	}
	if strings.Contains(optionsResponse.Body.String(), fixture.baselineText) || strings.Contains(optionsResponse.Body.String(), fixture.request.EvidenceQuote) || strings.Contains(optionsResponse.Body.String(), draft.ProposedWording) {
		t.Fatalf("owner action options leaked source/quote/proposed wording: %s", optionsResponse.Body.String())
	}
	if !reflect.DeepEqual(before.Assertions, fixture.store.Overview().Assertions) ||
		!reflect.DeepEqual(before.AssertionRetractions, fixture.store.Overview().AssertionRetractions) ||
		!reflect.DeepEqual(before.History, fixture.store.Overview().History) {
		t.Fatal("preparing a fresh owner rejection challenge changed accepted facts or history")
	}

	completeBody := `{"decision":"reject","ceremony_id":"` + options.CeremonyID + `","assertion":{"test":true}}`
	completed := postCorrectionReviewJSON(t, mux, draft.ID, "complete", completeBody)
	if completed.Code != http.StatusOK {
		t.Fatalf("complete exact rejection = %d %s; want 200", completed.Code, completed.Body.String())
	}
	var rejected sourceCorrectionDraft
	if err := json.Unmarshal(completed.Body.Bytes(), &rejected); err != nil {
		t.Fatalf("decode rejected proposal: %v", err)
	}
	expectedActionSHA, err := options.Action.DigestSHA256()
	if err != nil {
		t.Fatalf("digest exact correction action: %v", err)
	}
	if rejected.ID != draft.ID || rejected.Status != "rejected" || rejected.ReviewDisposition != "rejected" || rejected.ReviewedAt == nil ||
		rejected.ReviewActionSHA256 != expectedActionSHA || rejected.ReviewActionEvidence == nil ||
		rejected.ReviewActionEvidence.ChallengeID != options.CeremonyID || rejected.ReviewActionEvidence.ActionSHA256 == "" ||
		rejected.AcceptedAssertionChanged || rejected.ApprovalsInvalidated || rejected.SendAuthorized || rejected.ProviderWritesEnabled {
		t.Fatalf("rejected proposal response = %+v, want a redacted exact-action rejection only", rejected)
	}
	if !reflect.DeepEqual(before.Assertions, fixture.store.Overview().Assertions) ||
		!reflect.DeepEqual(before.AssertionRetractions, fixture.store.Overview().AssertionRetractions) ||
		!reflect.DeepEqual(before.History, fixture.store.Overview().History) {
		t.Fatal("rejecting a proposal changed accepted assertions, retractions or evidence history")
	}
	listed := listCorrectionDrafts(t, mux)
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), `"status":"rejected"`) || !strings.Contains(listed.Body.String(), draft.ID) {
		t.Fatalf("GET after exact rejection = %d %s; want session-only rejected disposition", listed.Code, listed.Body.String())
	}
	replay := postCorrectionReviewJSON(t, mux, draft.ID, "complete", completeBody)
	if replay.Code != http.StatusConflict {
		t.Fatalf("replayed exact rejection = %d %s; want 409", replay.Code, replay.Body.String())
	}
	ceremony := handler.ownerVerification.(*sourceCorrectionOwnerCeremony)
	if len(ceremony.begun) != 1 || ceremony.begun[0] != options.Action {
		t.Fatalf("owner ceremony actions = %+v, want exactly the server-built action", ceremony.begun)
	}
}

func TestSourceCorrectionDraftDispositionFailsClosedOnAcceptAndStaleChallenge(t *testing.T) {
	t.Run("accept blocked pending durable proof-bound evidence event", func(t *testing.T) {
		fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
		handler, mux := newCorrectionDraftMux(t, fixture.store, true)
		created := postCorrectionDraft(t, mux, fixture, fixture.request)
		var draft sourceCorrectionDraft
		if err := json.Unmarshal(created.Body.Bytes(), &draft); err != nil {
			t.Fatal(err)
		}
		before := fixture.store.Overview()
		response := postCorrectionReviewJSON(t, mux, draft.ID, "options", `{"decision":"accept","confirm_exact_action":true}`)
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "cannot atomically persist the exact owner-action proof") {
			t.Fatalf("accept correction proposal = %d %s; want explicit durable source-of-truth blocker", response.Code, response.Body.String())
		}
		if len(handler.ownerVerification.(*sourceCorrectionOwnerCeremony).begun) != 0 ||
			!reflect.DeepEqual(before.Assertions, fixture.store.Overview().Assertions) || !reflect.DeepEqual(before.History, fixture.store.Overview().History) {
			t.Fatal("blocked accept started an owner challenge or changed accepted facts/history")
		}
	})

	t.Run("changed accepted assertion invalidates challenge", func(t *testing.T) {
		fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
		_, mux := newCorrectionDraftMux(t, fixture.store, true)
		created := postCorrectionDraft(t, mux, fixture, fixture.request)
		var draft sourceCorrectionDraft
		if err := json.Unmarshal(created.Body.Bytes(), &draft); err != nil {
			t.Fatal(err)
		}
		optionsResponse := postCorrectionReviewJSON(t, mux, draft.ID, "options", `{"decision":"reject","confirm_exact_action":true}`)
		if optionsResponse.Code != http.StatusCreated {
			t.Fatalf("prepare rejection = %d %s; want 201", optionsResponse.Code, optionsResponse.Body.String())
		}
		var options struct {
			CeremonyID string `json:"ceremony_id"`
		}
		if err := json.Unmarshal(optionsResponse.Body.Bytes(), &options); err != nil {
			t.Fatal(err)
		}
		span, err := fixture.store.CreateSpan(fixture.comparison.ID, 0, len(fixture.comparisonText))
		if err != nil {
			t.Fatalf("CreateSpan(amended assertion): %v", err)
		}
		if _, err := fixture.store.AcceptAssertion(evidence.AssertionInput{
			SpanID: span.ID, ProjectID: fixture.assertion.ProjectID, AgreementID: fixture.assertion.AgreementID,
			Predicate: fixture.assertion.Predicate, Value: "USD 60.00 per hour", ValidFrom: "2026-06-01",
			SupersedesAssertionID: fixture.assertion.ID,
		}); err != nil {
			t.Fatalf("AcceptAssertion(amended synthetic assertion): %v", err)
		}
		beforeRejectCount := len(fixture.store.Overview().Assertions)
		complete := postCorrectionReviewJSON(t, mux, draft.ID, "complete", `{"decision":"reject","ceremony_id":"`+options.CeremonyID+`","assertion":{"test":true}}`)
		if complete.Code != http.StatusConflict || !strings.Contains(complete.Body.String(), "became stale") {
			t.Fatalf("complete stale rejection = %d %s; want 409 stale", complete.Code, complete.Body.String())
		}
		if len(fixture.store.Overview().Assertions) != beforeRejectCount {
			t.Fatal("stale rejection challenge changed accepted assertion count")
		}
		listed := listCorrectionDrafts(t, mux)
		if !strings.Contains(listed.Body.String(), `"status":"stale"`) || strings.Contains(listed.Body.String(), `"status":"rejected"`) {
			t.Fatalf("proposal after source/assertion drift = %s; want stale, no disposition", listed.Body.String())
		}
	})
}

func TestSourceCorrectionDraftDispositionCancellationConsumesThePendingReviewSlot(t *testing.T) {
	fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
	_, mux := newCorrectionDraftMux(t, fixture.store, true)
	created := postCorrectionDraft(t, mux, fixture, fixture.request)
	var draft sourceCorrectionDraft
	if err := json.Unmarshal(created.Body.Bytes(), &draft); err != nil {
		t.Fatal(err)
	}
	optionsResponse := postCorrectionReviewJSON(t, mux, draft.ID, "options", `{"decision":"reject","confirm_exact_action":true}`)
	if optionsResponse.Code != http.StatusCreated {
		t.Fatalf("prepare rejection = %d %s; want 201", optionsResponse.Code, optionsResponse.Body.String())
	}
	var options struct {
		CeremonyID string `json:"ceremony_id"`
	}
	if err := json.Unmarshal(optionsResponse.Body.Bytes(), &options); err != nil {
		t.Fatal(err)
	}
	canceled := postCorrectionReviewJSON(t, mux, draft.ID, "cancel", `{"decision":"reject","ceremony_id":"`+options.CeremonyID+`"}`)
	if canceled.Code != http.StatusNoContent {
		t.Fatalf("cancel exact rejection = %d %s; want 204", canceled.Code, canceled.Body.String())
	}
	replayed := postCorrectionReviewJSON(t, mux, draft.ID, "complete", `{"decision":"reject","ceremony_id":"`+options.CeremonyID+`","assertion":{"test":true}}`)
	if replayed.Code != http.StatusConflict {
		t.Fatalf("complete canceled rejection = %d %s; want 409", replayed.Code, replayed.Body.String())
	}
	listed := listCorrectionDrafts(t, mux)
	if !strings.Contains(listed.Body.String(), `"status":"pending_owner_review"`) || strings.Contains(listed.Body.String(), `"status":"rejected"`) {
		t.Fatalf("list after canceled challenge = %s; want unchanged pending proposal", listed.Body.String())
	}
}

func postCorrectionReviewJSON(t *testing.T, mux *http.ServeMux, draftID, stage, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := localWriteRequest(http.MethodPost, "/api/v1/watch/correction-drafts/"+draftID+"/review/"+stage, body)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	return response
}

func TestSourceCorrectionDraftRejectsStaleCallerBindings(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*sourceCorrectionDraftFixture, *sourceCorrectionDraftRequest)
	}{
		{name: "baseline digest", mutate: func(_ *sourceCorrectionDraftFixture, request *sourceCorrectionDraftRequest) {
			request.BaselineSHA256 = strings.Repeat("0", 64)
		}},
		{name: "comparison digest", mutate: func(_ *sourceCorrectionDraftFixture, request *sourceCorrectionDraftRequest) {
			request.ComparisonSHA256 = strings.Repeat("0", 64)
		}},
		{name: "assertion version", mutate: func(_ *sourceCorrectionDraftFixture, request *sourceCorrectionDraftRequest) {
			request.AssertionVersion++
		}},
		{name: "assertion source id", mutate: func(_ *sourceCorrectionDraftFixture, request *sourceCorrectionDraftRequest) {
			request.AssertionSourceID = "src_stale"
		}},
		{name: "assertion source digest", mutate: func(_ *sourceCorrectionDraftFixture, request *sourceCorrectionDraftRequest) {
			request.AssertionSourceSHA256 = strings.Repeat("0", 64)
		}},
		{name: "assertion path", mutate: func(fixture *sourceCorrectionDraftFixture, request *sourceCorrectionDraftRequest) {
			request.AssertionPath = []string{fixture.baseline.ID, fixture.comparison.ID}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
			_, mux := newCorrectionDraftMux(t, fixture.store, true)
			request := fixture.request
			test.mutate(&fixture, &request)
			response := postCorrectionDraft(t, mux, fixture, request)
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "changed") {
				t.Fatalf("POST stale correction binding = %d %s; want 409 stale response", response.Code, response.Body.String())
			}
			if got := listCorrectionDrafts(t, mux); !strings.Contains(got.Body.String(), "[]") {
				t.Fatalf("stale request created a draft: %s", got.Body.String())
			}
		})
	}
}

func TestSourceCorrectionDraftRejectsUnlinkedPairAndUnsupportedEvidence(t *testing.T) {
	tests := []struct {
		name            string
		linked          bool
		comparison      string
		assertionPathID string
		change          func(*sourceCorrectionDraftFixture, *sourceCorrectionDraftRequest)
		wantStatus      int
		wantMessage     string
	}{
		{name: "unlinked pair", linked: false, comparison: "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.", wantStatus: http.StatusConflict, wantMessage: "not linked"},
		{name: "missing quote", linked: true, comparison: "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.", change: func(_ *sourceCorrectionDraftFixture, request *sourceCorrectionDraftRequest) {
			request.EvidenceQuote = "USD 80.00 per hour"
		}, wantStatus: http.StatusUnprocessableEntity},
		{name: "wrong byte offset", linked: true, comparison: "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.", change: func(_ *sourceCorrectionDraftFixture, request *sourceCorrectionDraftRequest) {
			request.EvidenceStartByte++
		}, wantStatus: http.StatusUnprocessableEntity},
		{name: "ambiguous quote", linked: true, comparison: "USD 60.00 per hour then USD 60.00 per hour again.", change: func(fixture *sourceCorrectionDraftFixture, request *sourceCorrectionDraftRequest) {
			request.EvidenceStartByte = strings.Index(fixture.comparisonText, request.EvidenceQuote)
		}, wantStatus: http.StatusUnprocessableEntity},
		{name: "overlapping quote", linked: true, comparison: "aaaaa", change: func(_ *sourceCorrectionDraftFixture, request *sourceCorrectionDraftRequest) {
			request.EvidenceQuote = "aaa"
			request.EvidenceStartByte = 0
		}, wantStatus: http.StatusUnprocessableEntity},
		{name: "unaffected assertion", linked: true, comparison: "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.", assertionPathID: "ast_unrelated", wantStatus: http.StatusUnprocessableEntity},
		{name: "unchanged wording", linked: true, comparison: "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.", change: func(fixture *sourceCorrectionDraftFixture, request *sourceCorrectionDraftRequest) {
			request.ProposedWording = fixture.assertion.Value
		}, wantStatus: http.StatusUnprocessableEntity},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newSourceCorrectionDraftFixture(t, test.linked, test.comparison)
			_, mux := newCorrectionDraftMux(t, fixture.store, true)
			request := fixture.request
			if test.change != nil {
				test.change(&fixture, &request)
			}
			pathAssertionID := test.assertionPathID
			if pathAssertionID == "" {
				pathAssertionID = fixture.assertion.ID
			}
			response := postCorrectionDraftForAssertion(t, mux, fixture, request, pathAssertionID)
			if response.Code != test.wantStatus {
				t.Fatalf("POST unsupported correction evidence = %d %s; want %d", response.Code, response.Body.String(), test.wantStatus)
			}
			if test.wantMessage != "" && !strings.Contains(response.Body.String(), test.wantMessage) {
				t.Fatalf("POST correction draft denial = %q; want message containing %q", response.Body.String(), test.wantMessage)
			}
			if got := listCorrectionDrafts(t, mux); !strings.Contains(got.Body.String(), "[]") {
				t.Fatalf("unsupported evidence created a draft: %s", got.Body.String())
			}
		})
	}
}

func TestSourceCorrectionDraftRejectsTruncatedLineageAndComparisonEvidence(t *testing.T) {
	t.Run("lineage descendants", func(t *testing.T) {
		fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
		for index := 0; index <= evidence.MaxSourceLineagePreviewDescendants; index++ {
			text := []byte("Synthetic child source " + string(rune('A'+index%26)) + " " + string(rune('0'+index%10)))
			child, err := fixture.store.ImportWithScope(text, "synthetic-child.txt", "text/plain; charset=utf-8", "", "project-synthetic", "agreement-synthetic")
			if err != nil {
				t.Fatalf("ImportWithScope(child %d): %v", index, err)
			}
			if _, err := fixture.store.DeclareSourcePredecessor(child.ID, fixture.baseline.ID); err != nil {
				t.Fatalf("DeclareSourcePredecessor(child %d): %v", index, err)
			}
		}
		_, mux := newCorrectionDraftMux(t, fixture.store, true)
		response := postCorrectionDraft(t, mux, fixture, fixture.request)
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "truncated or unassessable") {
			t.Fatalf("POST with truncated lineage = %d %s; want fail-closed unassessable conflict", response.Code, response.Body.String())
		}
	})

	t.Run("baseline quote rows", func(t *testing.T) {
		fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
		span, err := fixture.store.CreateSpan(fixture.baseline.ID, 0, len(fixture.baselineText))
		if err != nil {
			t.Fatalf("CreateSpan(baseline): %v", err)
		}
		for index := 0; index < evidence.MaxSourceComparisonAssertionRows; index++ {
			_, err := fixture.store.AcceptAssertion(evidence.AssertionInput{
				SpanID: span.ID, ProjectID: fixture.baseline.ProjectID, AgreementID: fixture.baseline.AgreementID,
				Predicate: "Extra predicate " + string(rune('A'+index%26)) + " " + string(rune('0'+index%10)),
				Value:     "synthetic value", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
			})
			if err != nil {
				t.Fatalf("AcceptAssertion(extra %d): %v", index, err)
			}
		}
		_, mux := newCorrectionDraftMux(t, fixture.store, true)
		response := postCorrectionDraft(t, mux, fixture, fixture.request)
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "truncated or unassessable") {
			t.Fatalf("POST with capped comparison rows = %d %s; want fail-closed unassessable conflict", response.Code, response.Body.String())
		}
	})
}

func TestSourceCorrectionDraftListMarksCurrentEvidenceStale(t *testing.T) {
	fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
	_, mux := newCorrectionDraftMux(t, fixture.store, true)
	created := postCorrectionDraft(t, mux, fixture, fixture.request)
	if created.Code != http.StatusCreated {
		t.Fatalf("POST correction draft = %d %s; want 201", created.Code, created.Body.String())
	}
	if _, err := fixture.store.RetractAssertion(fixture.assertion.ID, fixture.assertion.Version); err != nil {
		t.Fatalf("RetractAssertion() = %v", err)
	}
	listed := listCorrectionDrafts(t, mux)
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), `"status":"stale"`) || !strings.Contains(listed.Body.String(), "affected_assertion_no_longer_current") {
		t.Fatalf("GET after assertion retraction = %d %s; want stale draft status", listed.Code, listed.Body.String())
	}
}

func TestSourceCorrectionDraftListMarksChangedLineageStale(t *testing.T) {
	fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
	_, mux := newCorrectionDraftMux(t, fixture.store, true)
	created := postCorrectionDraft(t, mux, fixture, fixture.request)
	if created.Code != http.StatusCreated {
		t.Fatalf("POST correction draft = %d %s; want 201", created.Code, created.Body.String())
	}
	intermediate, err := fixture.store.ImportWithScope([]byte("Synthetic intermediate source."), "intermediate.txt", "text/plain; charset=utf-8", "", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("ImportWithScope(intermediate): %v", err)
	}
	if _, err := fixture.store.DeclareSourcePredecessor(intermediate.ID, fixture.baseline.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(intermediate): %v", err)
	}
	if _, err := fixture.store.DeclareSourcePredecessor(fixture.comparison.ID, intermediate.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(comparison): %v", err)
	}
	listed := listCorrectionDrafts(t, mux)
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), `"status":"stale"`) || !strings.Contains(listed.Body.String(), "comparison_lineage_changed") {
		t.Fatalf("GET after comparison lineage revision = %d %s; want stale draft status", listed.Code, listed.Body.String())
	}
}

func TestSourceCorrectionDraftListMarksReinstatedLineageHistoryStale(t *testing.T) {
	fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
	_, mux := newCorrectionDraftMux(t, fixture.store, true)
	created := postCorrectionDraft(t, mux, fixture, fixture.request)
	if created.Code != http.StatusCreated {
		t.Fatalf("POST correction draft = %d %s; want 201", created.Code, created.Body.String())
	}
	before := fixture.store.Overview()
	if _, err := fixture.store.RetractSourcePredecessor(fixture.comparison.ID); err != nil {
		t.Fatalf("RetractSourcePredecessor(%q): %v", fixture.comparison.ID, err)
	}
	if _, err := fixture.store.DeclareSourcePredecessor(fixture.comparison.ID, fixture.baseline.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(%q, %q): %v", fixture.comparison.ID, fixture.baseline.ID, err)
	}
	after := fixture.store.Overview()
	lineage, err := fixture.store.PreviewSourceLineage(fixture.baseline.ID)
	if err != nil {
		t.Fatalf("PreviewSourceLineage(%q): %v", fixture.baseline.ID, err)
	}
	if len(lineage.Descendants) != 1 || lineage.Descendants[0].SourceID != fixture.comparison.ID ||
		!reflect.DeepEqual(lineage.Descendants[0].Path, []string{fixture.baseline.ID, fixture.comparison.ID}) ||
		len(after.SourceLineageEvents) != len(before.SourceLineageEvents)+2 {
		t.Fatalf("reinstated correction lineage = %#v with %d events, want the original path and two new retained events", lineage, len(after.SourceLineageEvents))
	}
	listed := listCorrectionDrafts(t, mux)
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), `"status":"stale"`) ||
		!strings.Contains(listed.Body.String(), `"stale_reason":"lineage_history_changed"`) {
		t.Fatalf("GET after lineage was retracted and reinstated = %d %s; want stale draft due to changed lineage history", listed.Code, listed.Body.String())
	}
}

func TestSourceCorrectionDraftRejectsSupersededAssertion(t *testing.T) {
	fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
	span, err := fixture.store.CreateSpan(fixture.comparison.ID, 0, len(fixture.comparisonText))
	if err != nil {
		t.Fatalf("CreateSpan(comparison): %v", err)
	}
	if _, err := fixture.store.AcceptAssertion(evidence.AssertionInput{
		SpanID: span.ID, ProjectID: fixture.comparison.ProjectID, AgreementID: fixture.comparison.AgreementID,
		Predicate: "Hourly rate", Value: "USD 60.00 per hour", ValidFrom: "2026-06-01", ValidUntil: "2027-01-01",
		SupersedesAssertionID: fixture.assertion.ID,
	}); err != nil {
		t.Fatalf("AcceptAssertion(superseding): %v", err)
	}
	_, mux := newCorrectionDraftMux(t, fixture.store, true)
	response := postCorrectionDraft(t, mux, fixture, fixture.request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "changed") {
		t.Fatalf("POST superseded assertion draft = %d %s; want stale conflict", response.Code, response.Body.String())
	}
}

func TestSourceCorrectionDraftRejectsAssertionOnOtherLineageBranch(t *testing.T) {
	fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
	siblingText := "Synthetic unrelated branch has a rate of USD 55.00 per hour."
	sibling, err := fixture.store.ImportWithScope([]byte(siblingText), "sibling.txt", "text/plain; charset=utf-8", "", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("ImportWithScope(sibling): %v", err)
	}
	if _, err := fixture.store.DeclareSourcePredecessor(sibling.ID, fixture.baseline.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(sibling): %v", err)
	}
	span, err := fixture.store.CreateSpan(sibling.ID, 0, len(siblingText))
	if err != nil {
		t.Fatalf("CreateSpan(sibling): %v", err)
	}
	assertion, err := fixture.store.AcceptAssertion(evidence.AssertionInput{
		SpanID: span.ID, ProjectID: sibling.ProjectID, AgreementID: sibling.AgreementID,
		Predicate: "Hourly rate", Value: "USD 55.00 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if err != nil {
		t.Fatalf("AcceptAssertion(sibling): %v", err)
	}
	request := fixture.request
	request.AssertionVersion = assertion.Version
	request.AssertionSourceID = assertion.SourceID
	request.AssertionSourceSHA256 = assertion.SourceSHA256
	request.AssertionPath = []string{fixture.baseline.ID, sibling.ID}
	_, mux := newCorrectionDraftMux(t, fixture.store, true)
	response := postCorrectionDraftForAssertion(t, mux, fixture, request, assertion.ID)
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "current affected assertion") {
		t.Fatalf("POST other-branch assertion = %d %s; want unsupported-evidence response", response.Code, response.Body.String())
	}
}

func TestSourceCorrectionDraftRoutesRequireOwnerVerificationAndAreSessionOnly(t *testing.T) {
	fixture := newSourceCorrectionDraftFixture(t, true, "Amendment changes the rate to USD 60.00 per hour effective 2026-06-01.")
	_, unauthorizedMux := newCorrectionDraftMux(t, fixture.store, false)
	denied := postCorrectionDraft(t, unauthorizedMux, fixture, fixture.request)
	if denied.Code != http.StatusConflict || !strings.Contains(denied.Body.String(), "same-user process isolation") {
		t.Fatalf("unauthorized correction draft = %d %s; want the existing owner-verification denial", denied.Code, denied.Body.String())
	}
	if got := listCorrectionDrafts(t, unauthorizedMux); got.Code != http.StatusConflict {
		t.Fatalf("unauthorized correction draft list = %d %s; want 409", got.Code, got.Body.String())
	}

	_, firstSessionMux := newCorrectionDraftMux(t, fixture.store, true)
	if response := postCorrectionDraft(t, firstSessionMux, fixture, fixture.request); response.Code != http.StatusCreated {
		t.Fatalf("POST correction draft = %d %s; want 201", response.Code, response.Body.String())
	}
	_, nextSessionMux := newCorrectionDraftMux(t, fixture.store, true)
	if listed := listCorrectionDrafts(t, nextSessionMux); listed.Code != http.StatusOK || strings.TrimSpace(listed.Body.String()) != "[]" {
		t.Fatalf("GET correction drafts in fresh registered session = %d %s; want empty list", listed.Code, listed.Body.String())
	}
}

type sourceCorrectionDraftFixture struct {
	store          *evidence.Store
	baseline       evidence.Source
	comparison     evidence.Source
	assertion      evidence.Assertion
	baselineText   string
	comparisonText string
	request        sourceCorrectionDraftRequest
}

func newSourceCorrectionDraftFixture(t *testing.T, linked bool, comparisonText string) sourceCorrectionDraftFixture {
	t.Helper()
	store := evidence.NewStore()
	baselineText := "Synthetic agreement states a rate of USD 50.00 per hour effective 2026-01-01."
	baseline, err := store.ImportWithScope([]byte(baselineText), "baseline-synthetic.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("ImportWithScope(baseline): %v", err)
	}
	span, err := store.CreateSpan(baseline.ID, 0, len(baselineText))
	if err != nil {
		t.Fatalf("CreateSpan(baseline): %v", err)
	}
	assertion, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: span.ID, ProjectID: baseline.ProjectID, AgreementID: baseline.AgreementID,
		Predicate: "Hourly rate", Value: "USD 50.00 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if err != nil {
		t.Fatalf("AcceptAssertion(baseline): %v", err)
	}
	comparison, err := store.ImportWithScope([]byte(comparisonText), "comparison-synthetic.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("ImportWithScope(comparison): %v", err)
	}
	if linked {
		if _, err := store.DeclareSourcePredecessor(comparison.ID, baseline.ID); err != nil {
			t.Fatalf("DeclareSourcePredecessor(comparison): %v", err)
		}
	}
	quote := "USD 60.00 per hour"
	start := strings.Index(comparisonText, quote)
	if start < 0 {
		start = 0
	}
	fixture := sourceCorrectionDraftFixture{
		store: store, baseline: baseline, comparison: comparison, assertion: assertion,
		baselineText: baselineText, comparisonText: comparisonText,
	}
	fixture.request = sourceCorrectionDraftRequest{
		BaselineSHA256: baseline.SHA256, ComparisonSHA256: comparison.SHA256,
		AssertionVersion: assertion.Version, AssertionSourceID: assertion.SourceID, AssertionSourceSHA256: assertion.SourceSHA256,
		AssertionPath:     []string{baseline.ID},
		EvidenceStartByte: start, EvidenceQuote: quote,
		ProposedWording: "Rate amended to sixty dollars per service hour beginning June 1, 2026.",
	}
	return fixture
}

func newCorrectionDraftMux(t *testing.T, store *evidence.Store, qualified bool) (*Handler, *http.ServeMux) {
	t.Helper()
	var handler *Handler
	if qualified {
		registered := newSourceImpactTestHandler(t, store, &sourceImpactReaderStub{})
		handler = registered.(*closeableHandler).api
		handler.ownerVerification = &sourceCorrectionOwnerCeremony{passportRestartAcceptanceTestCeremony: &passportRestartAcceptanceTestCeremony{acceptValidSyntheticProof: true}}
	} else {
		handler = newUnqualifiedTestHandler().(*closeableHandler).api
		handler.evidence = store
	}
	mux := http.NewServeMux()
	// This focused mux mounts only correction routes. The handler constructor's
	// unrelated API mux has a different Watch registry and is not this session.
	handler.watchSessionRegistry = nil
	handler.registerSourceCorrectionDraftRoutes(mux)
	return handler, mux
}

type sourceCorrectionOwnerCeremony struct {
	*passportRestartAcceptanceTestCeremony
}

func (c *sourceCorrectionOwnerCeremony) VerifyOwnerAction(ctx context.Context, ceremonyID string, action authority.OwnerAction, assertion []byte) (authority.VerifiedOwnerAction, error) {
	c.mu.Lock()
	challenge, challengeOK := c.challengeByID[ceremonyID]
	if !challengeOK || len(c.begun) != 1 || c.begun[0] != action || string(assertion) != `{"test":true}` {
		c.mu.Unlock()
		return authority.VerifiedOwnerAction{}, ownerauth.ErrOwnerActionRejected
	}
	c.completed = append(c.completed, action)
	validProof := c.acceptValidSyntheticProof
	challengeStore := c.challengeStore
	c.mu.Unlock()
	if !validProof || challengeStore == nil {
		return authority.VerifiedOwnerAction{}, ownerauth.ErrOwnerActionRejected
	}
	return challengeStore.VerifyAndConsume(ctx, ceremonyID, action, assertion, apiOwnerAssertionVerifierFunc(func(_ context.Context, gotChallenge string, gotAssertion []byte) ([]byte, error) {
		if gotChallenge != challenge.Challenge || string(gotAssertion) != `{"test":true}` {
			return nil, ownerauth.ErrOwnerActionRejected
		}
		return []byte("synthetic-test-credential"), nil
	}))
}

func postCorrectionDraft(t *testing.T, mux *http.ServeMux, fixture sourceCorrectionDraftFixture, request sourceCorrectionDraftRequest) *httptest.ResponseRecorder {
	t.Helper()
	return postCorrectionDraftForAssertion(t, mux, fixture, request, fixture.assertion.ID)
}

func postCorrectionDraftForAssertion(t *testing.T, mux *http.ServeMux, fixture sourceCorrectionDraftFixture, request sourceCorrectionDraftRequest, assertionID string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal correction draft request: %v", err)
	}
	path := "/api/v1/sources/" + fixture.baseline.ID + "/compare/" + fixture.comparison.ID + "/assertions/" + assertionID + "/correction-drafts"
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, localWriteRequest(http.MethodPost, path, string(body)))
	return recorder
}

func listCorrectionDrafts(t *testing.T, mux *http.ServeMux) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, localWriteRequest(http.MethodGet, "/api/v1/watch/correction-drafts", ""))
	return recorder
}
