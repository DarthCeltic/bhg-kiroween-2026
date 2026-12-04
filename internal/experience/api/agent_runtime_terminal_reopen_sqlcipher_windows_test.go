//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// TestAgentRuntimeCompletedTerminalStateSurvivesSQLCipherAPIReopenWithoutRedispatch
// exercises the current API consumer against the synthetic privatepersonal
// SQLCipher candidate. It intentionally recreates the wake catalog as well as
// the store/runtime/handler: a completed record must remain readable without
// a live wake or a live session grant, and must not replay adapter work.
// This is candidate evidence only; the store remains synthetic-only and
// RealDataImportAllowed=false.
func TestAgentRuntimeCompletedTerminalStateSurvivesSQLCipherAPIReopenWithoutRedispatch(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-agent-runtime-terminal-reopen.sqlcipher")
	key := bytes.Repeat([]byte{0x47}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	firstStore, firstConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, firstStore)
	firstWakes := agentcontext.NewWakeCoordinator()
	received, err := firstWakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "synthetic-runtime-terminal-reopen",
		Subject: "synthetic subject; must not be retained", Body: "synthetic body; must not be retained",
	})
	if err != nil || len(received.WakeRequests) == 0 {
		t.Fatalf("Receive(synthetic event) = %d wake requests, error %v; want a queued synthetic wake", len(received.WakeRequests), err)
	}

	adapter := &countingSyntheticRuntimeAdapter{}
	repository, ok := firstStore.(agents.AgentSessionRepository)
	if !ok {
		t.Fatal("synthetic privatepersonal store does not expose the agent-session repository contract")
	}
	firstRuntime, err := agents.NewPersistentRuntime(ctx, firstWakes, adapter, repository)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(first SQLCipher candidate) error = %v", err)
	}
	firstHandler := &Handler{
		wakes: firstWakes, passportStore: firstStore, agentRuntime: firstRuntime,
		ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()},
	}
	firstMux := http.NewServeMux()
	firstHandler.registerAgentRuntimeRoutes(firstMux)

	wake := received.WakeRequests[0]
	wantContextScope := []string{agents.ScopeWakeReference, agents.ScopeEventMetadata}
	wantToolScope := []string{agents.ToolWakeStatusRead, agents.ToolEventMetadataRead}
	queueBody, err := json.Marshal(agents.QueueRequest{
		WakeID: wake.ID, ContextScope: wantContextScope, ToolScope: wantToolScope, ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("marshal exact synthetic scope: %v", err)
	}
	queued := serveAgentRuntimeRequest(firstMux, http.MethodPost, "/api/v1/agent-runtime/sessions", string(queueBody))
	var session agents.Session
	if queued.Code != http.StatusCreated || json.Unmarshal(queued.Body.Bytes(), &session) != nil {
		t.Fatalf("queue exact synthetic session = %d %s; want 201 with session", queued.Code, queued.Body.String())
	}
	if session.State != agents.StateQueued || session.Grant.ID == "" ||
		!equalRuntimeScope(session.ContextScope, wantContextScope) || !equalRuntimeScope(session.ToolScope, wantToolScope) ||
		!equalRuntimeScope(session.Grant.ContextScope, wantContextScope) || !equalRuntimeScope(session.Grant.ToolScope, wantToolScope) {
		t.Fatalf("queued session scope = %+v; want the exact confirmed read-only context and tool scopes", session)
	}
	base := "/api/v1/agent-runtime/sessions/" + session.ID
	grantID := session.Grant.ID
	grantBody := `{"grant_id":"` + grantID + `"}`
	if started := serveAgentRuntimeRequest(firstMux, http.MethodPost, base+"/start", grantBody); started.Code != http.StatusOK {
		t.Fatalf("start synthetic session = %d %s; want 200", started.Code, started.Body.String())
	}
	for step := 1; step <= 2; step++ {
		response := serveAgentRuntimeRequest(firstMux, http.MethodPost, base+"/advance", grantBody)
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &session) != nil {
			t.Fatalf("advance synthetic step %d = %d %s; want 200 with session", step, response.Code, response.Body.String())
		}
		if session.Step != step || !equalRuntimeScope(session.ContextScope, wantContextScope) || !equalRuntimeScope(session.ToolScope, wantToolScope) {
			t.Fatalf("step %d session = %+v; want exact step and unchanged scope", step, session)
		}
	}
	if adapter.calls.Load() != 2 || session.State != agents.StateCompleted || session.InFlightStep != 0 ||
		session.Result == nil || session.Result.Status != "review_only" || session.PersistenceRevision == 0 {
		t.Fatalf("completed session = %+v; adapter calls %d; want final synthetic result after exactly two committed steps", session, adapter.calls.Load())
	}
	completed := session
	firstOverviewResponse := serveAgentRuntimeRequest(firstMux, http.MethodGet, "/api/v1/agent-runtime", "")
	var firstOverview agents.Overview
	if firstOverviewResponse.Code != http.StatusOK || json.Unmarshal(firstOverviewResponse.Body.Bytes(), &firstOverview) != nil || len(firstOverview.Sessions) != 1 {
		t.Fatalf("GET runtime overview before reopen = %d %s; want one visible session", firstOverviewResponse.Code, firstOverviewResponse.Body.String())
	}
	if firstOverview.Sessions[0].ID != completed.ID || firstOverview.Sessions[0].State != agents.StateCompleted ||
		!equalRuntimeScope(firstOverview.Sessions[0].ContextScope, wantContextScope) ||
		!equalRuntimeScope(firstOverview.Sessions[0].ToolScope, wantToolScope) {
		t.Fatalf("runtime overview session = %+v; want completed session with exact scope", firstOverview.Sessions[0])
	}
	if strings.Contains(firstOverviewResponse.Body.String(), "synthetic body") || strings.Contains(firstOverviewResponse.Body.String(), "synthetic subject") {
		t.Fatalf("runtime overview exposed synthetic event content: %s", firstOverviewResponse.Body.String())
	}
	storeID := firstRuntime.Overview().StoreID
	if storeID == "" || firstRuntime.Overview().Qualification != agents.PersistentSessionQualification {
		t.Fatalf("first runtime overview = %+v; want an explicitly unqualified synthetic candidate", firstRuntime.Overview())
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first synthetic candidate store: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x47}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened synthetic candidate store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()
	// The original process-local wake catalog is deliberately not reused.
	reopenedWakes := agentcontext.NewWakeCoordinator()
	reopenedRepository, ok := reopenedStore.(agents.AgentSessionRepository)
	if !ok {
		t.Fatal("reopened synthetic privatepersonal store does not expose the agent-session repository contract")
	}
	reopenedRuntime, err := agents.NewPersistentRuntime(ctx, reopenedWakes, adapter, reopenedRepository)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(reopened candidate) error = %v", err)
	}
	reopenedHandler := &Handler{
		wakes: reopenedWakes, passportStore: reopenedStore, agentRuntime: reopenedRuntime,
		ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()},
	}
	reopenedMux := http.NewServeMux()
	reopenedHandler.registerAgentRuntimeRoutes(reopenedMux)

	readback := serveAgentRuntimeRequest(reopenedMux, http.MethodGet, base, "")
	var recovered agents.Session
	if readback.Code != http.StatusOK || json.Unmarshal(readback.Body.Bytes(), &recovered) != nil {
		t.Fatalf("GET terminal session after store/service reopen = %d %s; want retained terminal record", readback.Code, readback.Body.String())
	}
	if recovered.ID != completed.ID || recovered.WakeID != completed.WakeID || recovered.EventID != completed.EventID ||
		recovered.AgentID != completed.AgentID || recovered.State != agents.StateCompleted || recovered.Step != 2 || recovered.InFlightStep != 0 ||
		recovered.Result == nil || *recovered.Result != *completed.Result || recovered.Grant.ID != "" || recovered.Grant.State != agents.GrantRevoked ||
		!equalRuntimeScope(recovered.ContextScope, wantContextScope) || !equalRuntimeScope(recovered.ToolScope, wantToolScope) ||
		!equalRuntimeScope(recovered.Grant.ContextScope, wantContextScope) || !equalRuntimeScope(recovered.Grant.ToolScope, wantToolScope) {
		t.Fatalf("recovered terminal session = %+v; want exact completed result and revoked, scope-preserving grant", recovered)
	}
	if strings.Contains(readback.Body.String(), "synthetic body") || strings.Contains(readback.Body.String(), "synthetic subject") {
		t.Fatalf("terminal readback exposed synthetic event content: %s", readback.Body.String())
	}
	reopenedOverviewResponse := serveAgentRuntimeRequest(reopenedMux, http.MethodGet, "/api/v1/agent-runtime", "")
	var reopenedOverview agents.Overview
	if reopenedOverviewResponse.Code != http.StatusOK || json.Unmarshal(reopenedOverviewResponse.Body.Bytes(), &reopenedOverview) != nil || len(reopenedOverview.Sessions) != 1 {
		t.Fatalf("GET runtime overview after reopen = %d %s; want one recovered session", reopenedOverviewResponse.Code, reopenedOverviewResponse.Body.String())
	}
	if reopenedOverview.StoreID != storeID || reopenedOverview.Qualification != agents.PersistentSessionQualification ||
		reopenedOverview.Retention != agents.PersistentSessionRetention || reopenedOverview.Recovery != agents.PersistentSessionRecovery ||
		reopenedOverview.Sessions[0].ID != completed.ID || reopenedOverview.Sessions[0].State != agents.StateCompleted ||
		!equalRuntimeScope(reopenedOverview.Sessions[0].ContextScope, wantContextScope) ||
		!equalRuntimeScope(reopenedOverview.Sessions[0].ToolScope, wantToolScope) {
		t.Fatalf("reopened runtime overview = %+v; want retained terminal state/scope and explicit unqualified candidate labels", reopenedOverview)
	}
	if strings.Contains(reopenedOverviewResponse.Body.String(), "synthetic body") || strings.Contains(reopenedOverviewResponse.Body.String(), "synthetic subject") {
		t.Fatalf("reopened runtime overview exposed synthetic event content: %s", reopenedOverviewResponse.Body.String())
	}
	if adapter.calls.Load() != 2 {
		t.Fatalf("API close/reopen and terminal readback dispatched adapter %d times total; want exactly two original synthetic steps", adapter.calls.Load())
	}
	if advance := serveAgentRuntimeRequest(reopenedMux, http.MethodPost, base+"/advance", grantBody); advance.Code != http.StatusConflict {
		t.Fatalf("advance completed session with pre-reopen grant = %d %s; want 409", advance.Code, advance.Body.String())
	}
	if adapter.calls.Load() != 2 {
		t.Fatalf("stale post-reopen advance dispatched adapter %d times total; want no additional dispatch", adapter.calls.Load())
	}
}
