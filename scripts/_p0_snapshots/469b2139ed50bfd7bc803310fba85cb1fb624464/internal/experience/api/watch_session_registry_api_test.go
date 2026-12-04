package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	watchregistry "github.com/DarthCeltic/brain-housing-group/internal/watch"
)

func TestWatchSessionRegistryVerifiesImportedDigestsAndControlsManualVersions(t *testing.T) {
	store := evidence.NewStore()
	baseline, err := store.Import([]byte("SYNTHETIC agreement version one.\n"), "synthetic-watch-v1.txt", "text/plain", "", "")
	if err != nil {
		t.Fatalf("Import(baseline) error = %v", err)
	}
	unchanged, err := store.Import([]byte("SYNTHETIC agreement version one.\n"), "synthetic-watch-copy.txt", "text/plain", "", "")
	if err != nil {
		t.Fatalf("Import(unchanged) error = %v", err)
	}
	changed, err := store.Import([]byte("SYNTHETIC agreement version two.\n"), "synthetic-watch-v2.txt", "text/plain", "", "")
	if err != nil {
		t.Fatalf("Import(changed) error = %v", err)
	}
	pausedSource, err := store.Import([]byte("SYNTHETIC agreement version three.\n"), "synthetic-watch-v3.txt", "text/plain", "", "")
	if err != nil {
		t.Fatalf("Import(paused source) error = %v", err)
	}
	handler := &Handler{evidence: store, wakes: agentcontext.NewWakeCoordinator(), ownerActionAuthorizer: continuityLifecycleTestAuthorizer{}}
	mux := http.NewServeMux()
	handler.registerWatchSessionRegistryRoutes(mux)

	register := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources", `{"label":"Vendor agreement","source_id":"`+baseline.ID+`","expected_sha256":"`+baseline.SHA256+`"}`)
	if register.Code != http.StatusCreated {
		t.Fatalf("Register() status = %d body %s, want 201", register.Code, register.Body.String())
	}
	var registered watchSessionRegistryResponse
	if err := json.Unmarshal(register.Body.Bytes(), &registered); err != nil {
		t.Fatalf("Unmarshal(register) error = %v", err)
	}
	if registered.Watch == nil || !registered.Created || registered.Retention != watchregistry.RetentionSessionOnly || registered.Watch.CurrentVersion != 1 ||
		registered.Watch.Versions[0].SourceID != baseline.ID || strings.Contains(register.Body.String(), "SYNTHETIC agreement") {
		t.Fatalf("register response = %#v, want metadata-only session baseline without source text", registered)
	}
	id := registered.Watch.ID

	staleDigest := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+id+"/versions", `{"expected_revision":1,"source_id":"`+changed.ID+`","expected_sha256":"`+strings.Repeat("f", 64)+`"}`)
	if staleDigest.Code != http.StatusPreconditionFailed {
		t.Fatalf("AddVersion(stale digest) status = %d body %s, want 412", staleDigest.Code, staleDigest.Body.String())
	}

	addUnchanged := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+id+"/versions", `{"expected_revision":1,"source_id":"`+unchanged.ID+`","expected_sha256":"`+unchanged.SHA256+`"}`)
	if addUnchanged.Code != http.StatusOK {
		t.Fatalf("AddVersion(unchanged) status = %d body %s, want 200", addUnchanged.Code, addUnchanged.Body.String())
	}
	var unchangedResponse watchSessionRegistryResponse
	if err := json.Unmarshal(addUnchanged.Body.Bytes(), &unchangedResponse); err != nil {
		t.Fatalf("Unmarshal(unchanged) error = %v", err)
	}
	if unchangedResponse.Watch == nil || unchangedResponse.Watch.LastClassification != watchregistry.ClassificationUnchanged || unchangedResponse.VersionAdded != true || unchangedResponse.Watch.Revision != 2 {
		t.Fatalf("unchanged response = %#v, want exact digest equality and revision 2", unchangedResponse)
	}

	addChanged := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+id+"/versions", `{"expected_revision":2,"source_id":"`+changed.ID+`","expected_sha256":"`+changed.SHA256+`"}`)
	if addChanged.Code != http.StatusOK {
		t.Fatalf("AddVersion(changed) status = %d body %s, want 200", addChanged.Code, addChanged.Body.String())
	}
	var changedResponse watchSessionRegistryResponse
	if err := json.Unmarshal(addChanged.Body.Bytes(), &changedResponse); err != nil {
		t.Fatalf("Unmarshal(changed) error = %v", err)
	}
	if changedResponse.Watch == nil || changedResponse.Watch.LastClassification != watchregistry.ClassificationChanged || changedResponse.Watch.CurrentVersion != 3 {
		t.Fatalf("changed response = %#v, want changed version 3", changedResponse)
	}

	pause := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+id+"/state", `{"expected_revision":3,"state":"paused"}`)
	if pause.Code != http.StatusOK || !strings.Contains(pause.Body.String(), `"state":"paused"`) {
		t.Fatalf("Pause() status = %d body %s, want paused session", pause.Code, pause.Body.String())
	}
	blocked := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+id+"/versions", `{"expected_revision":4,"source_id":"`+pausedSource.ID+`","expected_sha256":"`+pausedSource.SHA256+`"}`)
	if blocked.Code != http.StatusConflict {
		t.Fatalf("AddVersion(paused) status = %d body %s, want 409", blocked.Code, blocked.Body.String())
	}
	resume := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+id+"/state", `{"expected_revision":4,"state":"active"}`)
	if resume.Code != http.StatusOK || !strings.Contains(resume.Body.String(), `"state":"active"`) {
		t.Fatalf("Resume() status = %d body %s, want active session", resume.Code, resume.Body.String())
	}
	revoke := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+id+"/state", `{"expected_revision":5,"state":"revoked"}`)
	if revoke.Code != http.StatusOK || !strings.Contains(revoke.Body.String(), `"state":"revoked"`) {
		t.Fatalf("Revoke() status = %d body %s, want revoked session", revoke.Code, revoke.Body.String())
	}
	resumeRevoked := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+id+"/state", `{"expected_revision":6,"state":"active"}`)
	if resumeRevoked.Code != http.StatusConflict {
		t.Fatalf("Resume(revoked) status = %d body %s, want 409", resumeRevoked.Code, resumeRevoked.Body.String())
	}

	list := watchRegistryRequest(mux, http.MethodGet, "/api/v1/watch/session-sources", "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"retention":"process_session_only"`) || !strings.Contains(list.Body.String(), id) {
		t.Fatalf("List() status = %d body %s, want retained in-session metadata", list.Code, list.Body.String())
	}
}

func TestWatchSessionRegistryDoesNotReadUnimportedSnapshots(t *testing.T) {
	handler := &Handler{evidence: evidence.NewStore(), ownerActionAuthorizer: continuityLifecycleTestAuthorizer{}}
	mux := http.NewServeMux()
	handler.registerWatchSessionRegistryRoutes(mux)
	request := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources", `{"label":"Unknown source","source_id":"not-imported","expected_sha256":"`+strings.Repeat("a", 64)+`"}`)
	if request.Code != http.StatusNotFound || strings.Contains(request.Body.String(), "source text") {
		t.Fatalf("Register(unimported source) status = %d body %s, want not-found without source text", request.Code, request.Body.String())
	}
}

func TestWatchSessionRegistryRejectsBeforeReadingWhenPausedRevokedOrStale(t *testing.T) {
	store := evidence.NewStore()
	baseline, err := store.Import([]byte("SYNTHETIC baseline.\n"), "synthetic-watch-baseline.txt", "text/plain", "", "")
	if err != nil {
		t.Fatalf("Import(baseline) error = %v", err)
	}
	wakes := agentcontext.NewWakeCoordinator()
	if _, err := wakes.SetAgentSubscriptions("event-triage", []string{agentcontext.EventKindWatchSourceChanged}); err != nil {
		t.Fatalf("SetAgentSubscriptions(watch source change) error = %v, want nil", err)
	}
	handler := &Handler{evidence: store, wakes: wakes, ownerActionAuthorizer: continuityLifecycleTestAuthorizer{}}
	mux := http.NewServeMux()
	handler.registerWatchSessionRegistryRoutes(mux)
	register := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources", `{"label":"Agreement","source_id":"`+baseline.ID+`","expected_sha256":"`+baseline.SHA256+`"}`)
	if register.Code != http.StatusCreated {
		t.Fatalf("Register() status = %d body %s, want 201", register.Code, register.Body.String())
	}
	var registered watchSessionRegistryResponse
	if err := json.Unmarshal(register.Body.Bytes(), &registered); err != nil || registered.Watch == nil {
		t.Fatalf("Unmarshal(Register()) = (%#v, %v), want watch", registered, err)
	}
	watchID := registered.Watch.ID
	unknownSourceFields := `"source_id":"not-imported","expected_sha256":"` + strings.Repeat("a", 64) + `"`
	missingRead := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+watchID+"/versions", `{"expected_revision":1,`+unknownSourceFields+`}`)
	if missingRead.Code != http.StatusNotFound {
		t.Fatalf("AddVersion(active, unimported source) status = %d body %s, want 404", missingRead.Code, missingRead.Body.String())
	}

	pause := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+watchID+"/state", `{"expected_revision":1,"state":"paused"}`)
	if pause.Code != http.StatusOK {
		t.Fatalf("Pause() status = %d body %s, want 200", pause.Code, pause.Body.String())
	}
	pausedRead := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+watchID+"/versions", `{"expected_revision":2,`+unknownSourceFields+`}`)
	if pausedRead.Code != http.StatusConflict {
		t.Fatalf("AddVersion(paused, unimported source) status = %d body %s, want 409 before evidence lookup", pausedRead.Code, pausedRead.Body.String())
	}

	resume := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+watchID+"/state", `{"expected_revision":2,"state":"active"}`)
	if resume.Code != http.StatusOK {
		t.Fatalf("Resume() status = %d body %s, want 200", resume.Code, resume.Body.String())
	}
	staleRead := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+watchID+"/versions", `{"expected_revision":1,`+unknownSourceFields+`}`)
	if staleRead.Code != http.StatusConflict {
		t.Fatalf("AddVersion(stale revision, unimported source) status = %d body %s, want 409 before evidence lookup", staleRead.Code, staleRead.Body.String())
	}

	revoke := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+watchID+"/state", `{"expected_revision":3,"state":"revoked"}`)
	if revoke.Code != http.StatusOK {
		t.Fatalf("Revoke() status = %d body %s, want 200", revoke.Code, revoke.Body.String())
	}
	revokedRead := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+watchID+"/versions", `{"expected_revision":4,`+unknownSourceFields+`}`)
	if revokedRead.Code != http.StatusConflict {
		t.Fatalf("AddVersion(revoked, unimported source) status = %d body %s, want 409 before evidence lookup", revokedRead.Code, revokedRead.Body.String())
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
		t.Fatalf("WakeCoordinator.Overview() after paused/revoked attempts = %d events, %d wakes; want no watch wake", len(overview.Events), len(overview.WakeRequests))
	}
}

func TestWatchChangedDigestQueuesRedactedScopedWakeAndPauseCancelsIt(t *testing.T) {
	store := evidence.NewStore()
	baseline, err := store.Import([]byte("SYNTHETIC watch baseline body marker."), "synthetic-private-baseline-name.txt", "text/plain", "Synthetic Contact", "")
	if err != nil {
		t.Fatalf("Import(baseline) error = %v", err)
	}
	unchanged, err := store.Import([]byte("SYNTHETIC watch baseline body marker."), "synthetic-private-unchanged-name.txt", "text/plain", "Synthetic Contact", "")
	if err != nil {
		t.Fatalf("Import(unchanged) error = %v", err)
	}
	changed, err := store.Import([]byte("SYNTHETIC changed body marker."), "synthetic-private-changed-name.txt", "text/plain", "Synthetic Contact", "")
	if err != nil {
		t.Fatalf("Import(changed) error = %v", err)
	}
	wakes := agentcontext.NewWakeCoordinator()
	if _, err := wakes.SetAgentSubscriptions("event-triage", []string{agentcontext.EventKindWatchSourceChanged}); err != nil {
		t.Fatalf("SetAgentSubscriptions(watch source change) error = %v, want nil", err)
	}
	handler := &Handler{evidence: store, wakes: wakes, ownerActionAuthorizer: continuityLifecycleTestAuthorizer{}}
	mux := http.NewServeMux()
	handler.registerWatchSessionRegistryRoutes(mux)
	register := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources", `{"label":"Synthetic agreement","source_id":"`+baseline.ID+`","expected_sha256":"`+baseline.SHA256+`"}`)
	if register.Code != http.StatusCreated {
		t.Fatalf("Register(baseline) status = %d body %s, want 201", register.Code, register.Body.String())
	}
	var baselineReply watchSessionRegistryResponse
	if err := json.Unmarshal(register.Body.Bytes(), &baselineReply); err != nil || baselineReply.Watch == nil {
		t.Fatalf("Unmarshal(Register()) = (%#v, %v), want watch", baselineReply, err)
	}
	watchID := baselineReply.Watch.ID
	if baselineReply.Watch.WakeStatus != "not_applicable" || baselineReply.Watch.QueuedWakeCount != 0 {
		t.Fatalf("baseline wake status = %q, count %d; want not_applicable and 0", baselineReply.Watch.WakeStatus, baselineReply.Watch.QueuedWakeCount)
	}

	addUnchanged := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+watchID+"/versions", `{"expected_revision":1,"source_id":"`+unchanged.ID+`","expected_sha256":"`+unchanged.SHA256+`"}`)
	if addUnchanged.Code != http.StatusOK {
		t.Fatalf("AddVersion(unchanged) status = %d body %s, want 200", addUnchanged.Code, addUnchanged.Body.String())
	}
	var unchangedReply watchSessionRegistryResponse
	if err := json.Unmarshal(addUnchanged.Body.Bytes(), &unchangedReply); err != nil || unchangedReply.Watch == nil {
		t.Fatalf("Unmarshal(AddVersion(unchanged)) = (%#v, %v), want watch", unchangedReply, err)
	}
	if unchangedReply.Watch.LastClassification != watchregistry.ClassificationUnchanged || unchangedReply.Watch.WakeStatus != "not_applicable" || len(wakes.Overview().Events) != 0 {
		t.Fatalf("unchanged version = classification %q wake status %q events %d; want no wake", unchangedReply.Watch.LastClassification, unchangedReply.Watch.WakeStatus, len(wakes.Overview().Events))
	}

	addChanged := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+watchID+"/versions", `{"expected_revision":2,"source_id":"`+changed.ID+`","expected_sha256":"`+changed.SHA256+`"}`)
	if addChanged.Code != http.StatusOK {
		t.Fatalf("AddVersion(changed) status = %d body %s, want 200", addChanged.Code, addChanged.Body.String())
	}
	var changedReply watchSessionRegistryResponse
	if err := json.Unmarshal(addChanged.Body.Bytes(), &changedReply); err != nil || changedReply.Watch == nil {
		t.Fatalf("Unmarshal(AddVersion(changed)) = (%#v, %v), want watch", changedReply, err)
	}
	if changedReply.Watch.LastClassification != watchregistry.ClassificationChanged || changedReply.Watch.WakeStatus != "queued" || changedReply.Watch.QueuedWakeCount != 1 {
		t.Fatalf("changed version wake status = %q count %d classification %q; want queued, 1, changed", changedReply.Watch.WakeStatus, changedReply.Watch.QueuedWakeCount, changedReply.Watch.LastClassification)
	}
	first := wakes.Overview()
	if len(first.Events) != 1 || len(first.WakeRequests) != 1 || first.Events[0].Kind != agentcontext.EventKindWatchSourceChanged || !first.Events[0].ReferenceOnly || first.WakeRequests[0].State != agentcontext.WakeStateQueued || first.Runtime != "not_configured" {
		t.Fatalf("WakeCoordinator.Overview() = events %d wakes %d runtime %q; want one redacted event, one queued wake, runtime not configured", len(first.Events), len(first.WakeRequests), first.Runtime)
	}
	for _, private := range []string{"synthetic-private-baseline-name.txt", "synthetic-private-unchanged-name.txt", "synthetic-private-changed-name.txt", "Synthetic Contact", "SYNTHETIC changed body marker"} {
		if strings.Contains(first.Events[0].Body, private) || strings.Contains(first.Events[0].Subject, private) {
			t.Errorf("Watch source-change event exposed imported detail %q: %+v", private, first.Events[0])
		}
	}
	if !strings.Contains(first.Events[0].Body, unchanged.ID) || !strings.Contains(first.Events[0].Body, changed.ID) || !strings.Contains(first.Events[0].Body, baseline.SHA256) || !strings.Contains(first.Events[0].Body, changed.SHA256) {
		t.Errorf("Watch source-change event body = %s; want only exact opaque IDs and digests", first.Events[0].Body)
	}

	replay := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+watchID+"/versions", `{"expected_revision":2,"source_id":"`+changed.ID+`","expected_sha256":"`+changed.SHA256+`"}`)
	if replay.Code != http.StatusOK {
		t.Fatalf("AddVersion(changed replay) status = %d body %s, want 200", replay.Code, replay.Body.String())
	}
	var replayReply watchSessionRegistryResponse
	if err := json.Unmarshal(replay.Body.Bytes(), &replayReply); err != nil || replayReply.Watch == nil {
		t.Fatalf("Unmarshal(AddVersion(replay)) = (%#v, %v), want watch", replayReply, err)
	}
	if replayReply.VersionAdded || replayReply.Watch.QueuedWakeCount != 1 || len(wakes.Overview().Events) != 1 || len(wakes.Overview().WakeRequests) != 1 {
		t.Fatalf("changed replay added=%t wake count=%d events=%d wakes=%d; want replay without duplicates", replayReply.VersionAdded, replayReply.Watch.QueuedWakeCount, len(wakes.Overview().Events), len(wakes.Overview().WakeRequests))
	}

	pause := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources/"+watchID+"/state", `{"expected_revision":3,"state":"paused"}`)
	if pause.Code != http.StatusOK {
		t.Fatalf("SetState(paused) status = %d body %s, want 200", pause.Code, pause.Body.String())
	}
	var pausedReply watchSessionRegistryResponse
	if err := json.Unmarshal(pause.Body.Bytes(), &pausedReply); err != nil || pausedReply.Watch == nil {
		t.Fatalf("Unmarshal(SetState(paused)) = (%#v, %v), want watch", pausedReply, err)
	}
	if pausedReply.Watch.WakeStatus != "paused" || pausedReply.Watch.QueuedWakeCount != 0 {
		t.Fatalf("paused Watch wake status = %q count %d; want paused and 0", pausedReply.Watch.WakeStatus, pausedReply.Watch.QueuedWakeCount)
	}
	pausedOverview := wakes.Overview()
	if len(pausedOverview.WakeRequests) != 1 || pausedOverview.WakeRequests[0].State != agentcontext.WakeStateCancelled || pausedOverview.Runtime != "not_configured" {
		t.Fatalf("paused Watch queue = %#v runtime %q; want one cancelled wake and no runtime", pausedOverview.WakeRequests, pausedOverview.Runtime)
	}
}

func TestWatchWakeRetryIsIdempotentAfterCoordinatorFailureAndNoSubscribers(t *testing.T) {
	store := evidence.NewStore()
	baseline, err := store.Import([]byte("SYNTHETIC baseline."), "synthetic-retry-baseline.txt", "text/plain", "", "")
	if err != nil {
		t.Fatalf("Import(baseline) error = %v", err)
	}
	changed, err := store.Import([]byte("SYNTHETIC changed."), "synthetic-retry-changed.txt", "text/plain", "", "")
	if err != nil {
		t.Fatalf("Import(changed) error = %v", err)
	}
	handler := &Handler{evidence: store, ownerActionAuthorizer: continuityLifecycleTestAuthorizer{}}
	mux := http.NewServeMux()
	handler.registerWatchSessionRegistryRoutes(mux)
	register := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources", `{"label":"Synthetic retry","source_id":"`+baseline.ID+`","expected_sha256":"`+baseline.SHA256+`"}`)
	if register.Code != http.StatusCreated {
		t.Fatalf("Register(baseline) status = %d body %s, want 201", register.Code, register.Body.String())
	}
	var registerReply watchSessionRegistryResponse
	if err := json.Unmarshal(register.Body.Bytes(), &registerReply); err != nil || registerReply.Watch == nil {
		t.Fatalf("Unmarshal(Register()) = (%#v, %v), want watch", registerReply, err)
	}
	watchID := registerReply.Watch.ID
	changedPath := "/api/v1/watch/session-sources/" + watchID + "/versions"
	addChanged := watchRegistryRequest(mux, http.MethodPost, changedPath, `{"expected_revision":1,"source_id":"`+changed.ID+`","expected_sha256":"`+changed.SHA256+`"}`)
	if addChanged.Code != http.StatusServiceUnavailable {
		t.Fatalf("AddVersion(changed, coordinator unavailable) status = %d body %s, want 503 after recording exact change", addChanged.Code, addChanged.Body.String())
	}
	list := watchRegistryRequest(mux, http.MethodGet, "/api/v1/watch/session-sources", "")
	var listReply watchSessionRegistryResponse
	if err := json.Unmarshal(list.Body.Bytes(), &listReply); err != nil || len(listReply.Watches) != 1 {
		t.Fatalf("Unmarshal(List()) = (%#v, %v), want one changed Watch entry", listReply, err)
	}
	if listReply.Watches[0].LastClassification != watchregistry.ClassificationChanged || listReply.Watches[0].CurrentVersion != 2 || listReply.Watches[0].WakeStatus != "unavailable" {
		t.Fatalf("Watch after coordinator failure = classification %q version %d status %q; want changed v2 pending recovery", listReply.Watches[0].LastClassification, listReply.Watches[0].CurrentVersion, listReply.Watches[0].WakeStatus)
	}

	handler.wakes = agentcontext.NewWakeCoordinator()
	retryPath := "/api/v1/watch/session-sources/" + watchID + "/wake"
	noSubscriberRetry := watchRegistryRequest(mux, http.MethodPost, retryPath, "")
	if noSubscriberRetry.Code != http.StatusOK {
		t.Fatalf("QueueCurrentWatchWake(no subscribers) status = %d body %s, want 200 no-subscriber status", noSubscriberRetry.Code, noSubscriberRetry.Body.String())
	}
	var noSubscriberReply watchSessionRegistryResponse
	if err := json.Unmarshal(noSubscriberRetry.Body.Bytes(), &noSubscriberReply); err != nil || noSubscriberReply.Watch == nil {
		t.Fatalf("Unmarshal(QueueCurrentWatchWake(no subscribers)) = (%#v, %v), want watch", noSubscriberReply, err)
	}
	if noSubscriberReply.Watch.WakeStatus != "no_subscribers" || noSubscriberReply.Watch.QueuedWakeCount != 0 || len(handler.wakes.Overview().Events) != 0 {
		t.Fatalf("no-subscriber retry status = %q count %d events %d; want no event or wake", noSubscriberReply.Watch.WakeStatus, noSubscriberReply.Watch.QueuedWakeCount, len(handler.wakes.Overview().Events))
	}
	if _, err := handler.wakes.SetAgentSubscriptions("event-triage", []string{agentcontext.EventKindWatchSourceChanged}); err != nil {
		t.Fatalf("SetAgentSubscriptions(watch source change) error = %v, want nil", err)
	}
	queued := watchRegistryRequest(mux, http.MethodPost, retryPath, "")
	if queued.Code != http.StatusOK {
		t.Fatalf("QueueCurrentWatchWake(after opt-in) status = %d body %s, want 200", queued.Code, queued.Body.String())
	}
	var queuedReply watchSessionRegistryResponse
	if err := json.Unmarshal(queued.Body.Bytes(), &queuedReply); err != nil || queuedReply.Watch == nil {
		t.Fatalf("Unmarshal(QueueCurrentWatchWake(after opt-in)) = (%#v, %v), want watch", queuedReply, err)
	}
	if queuedReply.Watch.WakeStatus != "queued" || queuedReply.Watch.QueuedWakeCount != 1 || len(handler.wakes.Overview().Events) != 1 || len(handler.wakes.Overview().WakeRequests) != 1 {
		t.Fatalf("retried Watch wake status = %q count %d events %d wakes %d; want exactly one queued wake", queuedReply.Watch.WakeStatus, queuedReply.Watch.QueuedWakeCount, len(handler.wakes.Overview().Events), len(handler.wakes.Overview().WakeRequests))
	}
	queuedAgain := watchRegistryRequest(mux, http.MethodPost, retryPath, "")
	if queuedAgain.Code != http.StatusOK || len(handler.wakes.Overview().Events) != 1 || len(handler.wakes.Overview().WakeRequests) != 1 {
		t.Fatalf("QueueCurrentWatchWake(replay) status = %d events %d wakes %d; want idempotent existing wake", queuedAgain.Code, len(handler.wakes.Overview().Events), len(handler.wakes.Overview().WakeRequests))
	}
}

func watchRegistryRequest(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	return response
}
