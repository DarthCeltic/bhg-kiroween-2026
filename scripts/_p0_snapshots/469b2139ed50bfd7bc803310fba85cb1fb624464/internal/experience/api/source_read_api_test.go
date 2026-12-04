package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestAgentRuntimeAPIReadsOneExactSyntheticSourceOnlyAfterOwnerGrant(t *testing.T) {
	t.Parallel()

	wakes := agentcontext.NewWakeCoordinator()
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{wakes: wakes, ownerActionAuthorizer: authorizer, passportStore: newAgentRuntimeTestStore()}
	mux := http.NewServeMux()
	handler.registerConnectorLifecycleRoutes(mux)
	handler.registerAgentRuntimeRoutes(mux)

	connect := serveAgentRuntimeRequest(mux, http.MethodPost, "/api/v1/connectors/synthetic-mailbox/connect", `{"synthetic_only_confirmed":true}`)
	if connect.Code != http.StatusOK || !strings.Contains(connect.Body.String(), `"state":"connected_synthetic"`) {
		t.Fatalf("POST synthetic connector connect = %d %s, want connected", connect.Code, connect.Body.String())
	}
	synced := serveAgentRuntimeRequest(mux, http.MethodPost, "/api/v1/connectors/synthetic-mailbox/sync", `{"synthetic_only_confirmed":true}`)
	if synced.Code != http.StatusOK {
		t.Fatalf("POST synthetic connector sync = %d %s, want 200", synced.Code, synced.Body.String())
	}
	var syncReceipt connectors.SyncReceipt
	if err := json.Unmarshal(synced.Body.Bytes(), &syncReceipt); err != nil || len(syncReceipt.Events) != 1 {
		t.Fatalf("decode synthetic connector sync receipt = %+v, error %v; want one opaque event receipt", syncReceipt, err)
	}
	bodyMarker := "[SYNTHETIC FIXTURE] BHG connector lifecycle sample."
	if strings.Contains(synced.Body.String(), bodyMarker) || strings.Contains(synced.Body.String(), `"body"`) {
		t.Fatalf("connector sync response exposed source content: %s", synced.Body.String())
	}
	wakeOverview := wakes.Overview()
	if len(wakeOverview.WakeRequests) == 0 {
		t.Fatal("connector sync created no wake requests")
	}
	wakeJSON, err := json.Marshal(wakeOverview.WakeRequests[0])
	if err != nil {
		t.Fatalf("json.Marshal(wake request) error = %v, want nil", err)
	}
	if strings.Contains(string(wakeJSON), bodyMarker) || strings.Contains(string(wakeJSON), "Synthetic agreement message") {
		t.Fatalf("queued wake carried event body: %s", wakeJSON)
	}
	var wakeFields map[string]any
	if err := json.Unmarshal(wakeJSON, &wakeFields); err != nil {
		t.Fatalf("decode wake request fields: %v", err)
	}
	if _, hasBody := wakeFields["body"]; hasBody {
		t.Fatalf("queued wake included a body field: %s", wakeJSON)
	}

	queueBody, err := json.Marshal(agents.QueueRequest{
		WakeID:            wakeOverview.WakeRequests[0].ID,
		ContextScope:      []string{agents.ScopeWakeReference, agents.ScopeSourceContent},
		ToolScope:         []string{agents.ToolWakeStatusRead, agents.ToolSourceContentRead},
		ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("json.Marshal(runtime queue request) error = %v, want nil", err)
	}
	queued := serveAgentRuntimeRequest(mux, http.MethodPost, "/api/v1/agent-runtime/sessions", string(queueBody))
	if queued.Code != http.StatusCreated {
		t.Fatalf("POST runtime session = %d %s, want 201", queued.Code, queued.Body.String())
	}
	var session agents.Session
	if err := json.Unmarshal(queued.Body.Bytes(), &session); err != nil {
		t.Fatalf("decode runtime session: %v", err)
	}
	if strings.Contains(queued.Body.String(), bodyMarker) || strings.Contains(queued.Body.String(), "Synthetic agreement message") {
		t.Fatalf("queued runtime session exposed source content: %s", queued.Body.String())
	}
	base := "/api/v1/agent-runtime/sessions/" + session.ID
	baseGrantBody := `{"grant_id":"` + session.Grant.ID + `"}`
	started := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/start", baseGrantBody)
	if started.Code != http.StatusOK {
		t.Fatalf("POST runtime start = %d %s, want 200", started.Code, started.Body.String())
	}
	grantBody := func(reference agents.SourceReference) string {
		encoded, marshalErr := json.Marshal(agentSourceReadGrantRequest{
			SessionGrantID: session.Grant.ID,
			ConnectorID:    reference.ConnectorID, AccountID: reference.AccountID,
			Source: reference.Source, EventID: reference.EventID,
			PayloadSHA256: reference.PayloadSHA256, ConfirmExactSource: true,
		})
		if marshalErr != nil {
			t.Fatalf("json.Marshal(exact source grant request) error = %v", marshalErr)
		}
		return string(encoded)
	}
	reference := agents.SourceReference{
		ConnectorID:   connectors.SyntheticMailboxID,
		AccountID:     connectors.SyntheticAccountID,
		Source:        connectors.SyntheticEventSource,
		EventID:       syncReceipt.Events[0].EventID,
		PayloadSHA256: syncReceipt.Events[0].PayloadSHA256,
	}
	unconfirmedRequest, err := json.Marshal(agentSourceReadGrantRequest{
		SessionGrantID: session.Grant.ID, ConnectorID: reference.ConnectorID,
		AccountID: reference.AccountID, Source: reference.Source,
		EventID: reference.EventID, PayloadSHA256: reference.PayloadSHA256,
	})
	if err != nil {
		t.Fatalf("json.Marshal(unconfirmed source grant request) error = %v", err)
	}
	unconfirmed := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/source-read-grants", string(unconfirmedRequest))
	if unconfirmed.Code != http.StatusBadRequest {
		t.Fatalf("POST source grant without exact-source confirmation = %d %s, want 400", unconfirmed.Code, unconfirmed.Body.String())
	}
	for _, test := range []struct {
		name   string
		mutate func(*agents.SourceReference)
	}{
		{name: "wrong source", mutate: func(reference *agents.SourceReference) { reference.Source = "wrong.source" }},
		{name: "wrong account", mutate: func(reference *agents.SourceReference) { reference.AccountID = "another-account" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			wrong := reference
			test.mutate(&wrong)
			response := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/source-read-grants", grantBody(wrong))
			if response.Code != http.StatusConflict || strings.Contains(response.Body.String(), bodyMarker) {
				t.Fatalf("POST source grant with %s = %d %s, want fail-closed conflict without content", test.name, response.Code, response.Body.String())
			}
		})
	}

	granted := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/source-read-grants", grantBody(reference))
	if granted.Code != http.StatusCreated {
		t.Fatalf("POST exact source grant = %d %s, want 201", granted.Code, granted.Body.String())
	}
	var sourceGrant agents.SourceReadGrant
	if err := json.Unmarshal(granted.Body.Bytes(), &sourceGrant); err != nil {
		t.Fatalf("decode exact source grant: %v", err)
	}
	if sourceGrant.State != agents.SourceReadGrantActive || sourceGrant.EventID != reference.EventID || sourceGrant.PayloadSHA256 != reference.PayloadSHA256 || strings.Contains(granted.Body.String(), bodyMarker) {
		t.Fatalf("exact source grant = %+v %s, want active digest-bound grant with no body", sourceGrant, granted.Body.String())
	}
	readPath := base + "/source-read-grants/" + sourceGrant.ID + "/read"
	readBody := `{"session_grant_id":"` + session.Grant.ID + `"}`
	read := serveAgentRuntimeRequest(mux, http.MethodPost, readPath, readBody)
	if read.Code != http.StatusOK {
		t.Fatalf("POST exact source read = %d %s, want 200", read.Code, read.Body.String())
	}
	var receipt agents.SourceReadReceipt
	if err := json.Unmarshal(read.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode source read receipt: %v", err)
	}
	if receipt.Status != "source_read" || receipt.EventID != reference.EventID || receipt.PayloadSHA256 != reference.PayloadSHA256 || receipt.ContentBytes == 0 || strings.Contains(read.Body.String(), bodyMarker) || strings.Contains(read.Body.String(), `"body"`) {
		t.Fatalf("source read receipt = %+v %s, want redacted consumer result and no event content", receipt, read.Body.String())
	}
	readAgain := serveAgentRuntimeRequest(mux, http.MethodPost, readPath, readBody)
	if readAgain.Code != http.StatusConflict {
		t.Fatalf("replayed source read = %d %s, want 409", readAgain.Code, readAgain.Body.String())
	}

	newGrant := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/source-read-grants", grantBody(reference))
	if newGrant.Code != http.StatusCreated {
		t.Fatalf("POST replacement exact source grant = %d %s, want 201", newGrant.Code, newGrant.Body.String())
	}
	var revokedGrant agents.SourceReadGrant
	if err := json.Unmarshal(newGrant.Body.Bytes(), &revokedGrant); err != nil {
		t.Fatalf("decode replacement exact source grant: %v", err)
	}
	revokePath := base + "/source-read-grants/" + revokedGrant.ID + "/revoke"
	revoked := serveAgentRuntimeRequest(mux, http.MethodPost, revokePath, readBody)
	if revoked.Code != http.StatusOK || !strings.Contains(revoked.Body.String(), `"state":"revoked"`) {
		t.Fatalf("POST exact source grant revoke = %d %s, want revoked grant", revoked.Code, revoked.Body.String())
	}
	deniedRevoked := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/source-read-grants/"+revokedGrant.ID+"/read", readBody)
	if deniedRevoked.Code != http.StatusConflict {
		t.Fatalf("read after exact source revoke = %d %s, want 409", deniedRevoked.Code, deniedRevoked.Body.String())
	}

	thirdGrant := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/source-read-grants", grantBody(reference))
	if thirdGrant.Code != http.StatusCreated {
		t.Fatalf("POST third exact source grant = %d %s, want 201", thirdGrant.Code, thirdGrant.Body.String())
	}
	var disconnectedGrant agents.SourceReadGrant
	if err := json.Unmarshal(thirdGrant.Body.Bytes(), &disconnectedGrant); err != nil {
		t.Fatalf("decode third exact source grant: %v", err)
	}
	disconnected := serveAgentRuntimeRequest(mux, http.MethodPost, "/api/v1/connectors/synthetic-mailbox/disconnect", `{}`)
	if disconnected.Code != http.StatusOK {
		t.Fatalf("POST synthetic connector disconnect = %d %s, want 200", disconnected.Code, disconnected.Body.String())
	}
	deniedDisconnected := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/source-read-grants/"+disconnectedGrant.ID+"/read", readBody)
	if deniedDisconnected.Code != http.StatusConflict || strings.Contains(deniedDisconnected.Body.String(), bodyMarker) {
		t.Fatalf("read after connector disconnect = %d %s, want fail-closed conflict without content", deniedDisconnected.Code, deniedDisconnected.Body.String())
	}
	if strings.Contains(string(wakeJSON), bodyMarker) || strings.Contains(queued.Body.String(), bodyMarker) {
		t.Fatal("event wake or queued agent session exposed the source body during the source read flow")
	}
	overview := serveAgentRuntimeRequest(mux, http.MethodGet, "/api/v1/agent-runtime", "")
	if overview.Code != http.StatusOK || strings.Contains(overview.Body.String(), bodyMarker) || strings.Contains(overview.Body.String(), "Synthetic agreement message") || strings.Contains(overview.Body.String(), `"body"`) {
		t.Fatalf("GET runtime overview after source read = %d %s; want retained redacted receipt without source content", overview.Code, overview.Body.String())
	}
}

func TestAgentRuntimeAPIDeniesSourceGrantWhenOnlyEventMetadataIsScoped(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{wakes: wakes, ownerActionAuthorizer: authorizer, passportStore: newAgentRuntimeTestStore()}
	mux := http.NewServeMux()
	handler.registerConnectorLifecycleRoutes(mux)
	handler.registerAgentRuntimeRoutes(mux)
	if response := serveAgentRuntimeRequest(mux, http.MethodPost, "/api/v1/connectors/synthetic-mailbox/connect", `{"synthetic_only_confirmed":true}`); response.Code != http.StatusOK {
		t.Fatalf("connect synthetic mailbox = %d %s, want 200", response.Code, response.Body.String())
	}
	synced := serveAgentRuntimeRequest(mux, http.MethodPost, "/api/v1/connectors/synthetic-mailbox/sync", `{"synthetic_only_confirmed":true}`)
	var syncReceipt connectors.SyncReceipt
	if synced.Code != http.StatusOK || json.Unmarshal(synced.Body.Bytes(), &syncReceipt) != nil || len(syncReceipt.Events) != 1 {
		t.Fatalf("sync synthetic mailbox = %d %s, want one event", synced.Code, synced.Body.String())
	}
	// Use a separate synthetic wake so its session can exercise metadata-only
	// scope while the exact source still has a valid connector reference.
	otherWake, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "metadata-only-agent-session",
		Subject: "Synthetic scope-denial subject", Body: "Synthetic scope-denial body",
	})
	if err != nil || len(otherWake.WakeRequests) == 0 {
		t.Fatalf("Receive(second synthetic event) = %d wakes, error %v", len(otherWake.WakeRequests), err)
	}
	queueBody, err := json.Marshal(agents.QueueRequest{
		WakeID:            otherWake.WakeRequests[0].ID,
		ContextScope:      []string{agents.ScopeWakeReference, agents.ScopeEventMetadata},
		ToolScope:         []string{agents.ToolWakeStatusRead, agents.ToolEventMetadataRead},
		ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("marshal metadata-only session request: %v", err)
	}
	queued := serveAgentRuntimeRequest(mux, http.MethodPost, "/api/v1/agent-runtime/sessions", string(queueBody))
	var session agents.Session
	if queued.Code != http.StatusCreated || json.Unmarshal(queued.Body.Bytes(), &session) != nil {
		t.Fatalf("queue metadata-only session = %d %s, want 201", queued.Code, queued.Body.String())
	}
	base := "/api/v1/agent-runtime/sessions/" + session.ID
	startBody := `{"grant_id":"` + session.Grant.ID + `"}`
	if response := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/start", startBody); response.Code != http.StatusOK {
		t.Fatalf("start metadata-only session = %d %s, want 200", response.Code, response.Body.String())
	}
	reference := syncReceipt.Events[0]
	grantBody, err := json.Marshal(agentSourceReadGrantRequest{
		SessionGrantID: session.Grant.ID, ConnectorID: connectors.SyntheticMailboxID,
		AccountID: connectors.SyntheticAccountID, Source: connectors.SyntheticEventSource,
		EventID: reference.EventID, PayloadSHA256: reference.PayloadSHA256, ConfirmExactSource: true,
	})
	if err != nil {
		t.Fatalf("marshal source grant request: %v", err)
	}
	denied := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/source-read-grants", string(grantBody))
	if denied.Code != http.StatusConflict || !strings.Contains(denied.Body.String(), "source.content context") || strings.Contains(denied.Body.String(), "connector permission") {
		t.Fatalf("source grant with event-metadata-only scope = %d %s, want scope denial before connector validation", denied.Code, denied.Body.String())
	}
}
