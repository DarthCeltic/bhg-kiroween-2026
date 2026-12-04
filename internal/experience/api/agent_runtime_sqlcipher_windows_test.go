//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// TestAgentRuntimeSQLCipherAPIReopenRevokesStaleGrantWithoutSecondSyntheticDispatch
// exercises the existing API and SQLCipher privatepersonal repository with a
// counting wrapper around the deterministic synthetic adapter. The wrapper is
// test-only so stale requests can prove that they never dispatch another step.
// The store remains synthetic-only and RealDataImportAllowed=false; this is
// candidate acceptance evidence, not product storage or runtime qualification.
func TestAgentRuntimeSQLCipherAPIReopenRevokesStaleGrantWithoutSecondSyntheticDispatch(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-agent-runtime-reopen.sqlcipher")
	key := bytes.Repeat([]byte{0x2d}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	firstStore, firstConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, firstStore)
	wakes := agentcontext.NewWakeCoordinator()
	received, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "synthetic-runtime-sqlcipher-reopen",
		Subject: "synthetic subject", Body: "synthetic body; never included in the runtime checkpoint",
	})
	if err != nil || len(received.WakeRequests) == 0 {
		t.Fatalf("Receive(synthetic event) = %d wake requests, error %v; want a queued synthetic wake", len(received.WakeRequests), err)
	}

	adapter := &countingSyntheticRuntimeAdapter{}
	firstRepository, ok := firstStore.(agents.AgentSessionRepository)
	if !ok {
		t.Fatal("synthetic privatepersonal store does not expose the agent-session repository contract")
	}
	firstRuntime, err := agents.NewPersistentRuntime(ctx, wakes, adapter, firstRepository)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(first SQLCipher candidate) error = %v", err)
	}
	firstHandler := &Handler{
		wakes: wakes, passportStore: firstStore,
		ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()},
	}
	// Exercise the same lazy repository selection used by packaged API requests.
	// The next assignment keeps only the adapter call counter test-specific.
	if _, err := firstHandler.agentRuntimeForRequest(ctx); err != nil {
		t.Fatalf("API lazy runtime composition with SQLCipher store: %v", err)
	}
	firstHandler.agentRuntime = firstRuntime
	firstMux := http.NewServeMux()
	firstHandler.registerAgentRuntimeRoutes(firstMux)

	wake := received.WakeRequests[0]
	queueBody, err := json.Marshal(agents.QueueRequest{
		WakeID: wake.ID, ContextScope: []string{agents.ScopeWakeReference, agents.ScopeEventMetadata},
		ToolScope: []string{agents.ToolWakeStatusRead, agents.ToolEventMetadataRead}, ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("marshal exact synthetic runtime scope: %v", err)
	}
	queued := serveAgentRuntimeRequest(firstMux, http.MethodPost, "/api/v1/agent-runtime/sessions", string(queueBody))
	var beforeReopen agents.Session
	if queued.Code != http.StatusCreated || json.Unmarshal(queued.Body.Bytes(), &beforeReopen) != nil {
		t.Fatalf("queue exact synthetic session = %d %s; want 201 with session", queued.Code, queued.Body.String())
	}
	if beforeReopen.State != agents.StateQueued || beforeReopen.Grant.ID == "" ||
		!equalRuntimeScope(beforeReopen.ContextScope, []string{agents.ScopeWakeReference, agents.ScopeEventMetadata}) ||
		!equalRuntimeScope(beforeReopen.ToolScope, []string{agents.ToolWakeStatusRead, agents.ToolEventMetadataRead}) {
		t.Fatalf("queued synthetic session = %+v; want exact read-only wake/event scope and active session grant", beforeReopen)
	}
	base := "/api/v1/agent-runtime/sessions/" + beforeReopen.ID
	grantBody := `{"grant_id":"` + beforeReopen.Grant.ID + `"}`
	started := serveAgentRuntimeRequest(firstMux, http.MethodPost, base+"/start", grantBody)
	if started.Code != http.StatusOK {
		t.Fatalf("start synthetic session = %d %s; want 200", started.Code, started.Body.String())
	}
	advanced := serveAgentRuntimeRequest(firstMux, http.MethodPost, base+"/advance", grantBody)
	if advanced.Code != http.StatusOK || json.Unmarshal(advanced.Body.Bytes(), &beforeReopen) != nil {
		t.Fatalf("advance synthetic session once = %d %s; want one persisted checkpoint", advanced.Code, advanced.Body.String())
	}
	if adapter.calls.Load() != 1 || beforeReopen.State != agents.StateRunning || beforeReopen.Step != 1 ||
		beforeReopen.InFlightStep != 0 || beforeReopen.Result != nil ||
		beforeReopen.PersistenceRevision == 0 {
		t.Fatalf("first checkpoint = %+v; adapter calls %d; want step 1, committed checkpoint without retained intermediate output, and one dispatch", beforeReopen, adapter.calls.Load())
	}
	if strings.Contains(advanced.Body.String(), "synthetic body") || strings.Contains(advanced.Body.String(), "synthetic subject") {
		t.Fatalf("runtime API exposed event content in checkpoint: %s", advanced.Body.String())
	}
	storeID := firstRuntime.Overview().StoreID
	if storeID == "" || firstRuntime.Overview().Qualification != agents.PersistentSessionQualification {
		t.Fatalf("first runtime overview = %+v; want candidate identity and explicit unqualified status", firstRuntime.Overview())
	}

	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first synthetic candidate store: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x2d}, sqlcipher.RequiredKeyBytes)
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
	reopenedRepository, ok := reopenedStore.(agents.AgentSessionRepository)
	if !ok {
		t.Fatal("reopened synthetic privatepersonal store does not expose the agent-session repository contract")
	}
	reopenedRuntime, err := agents.NewPersistentRuntime(ctx, wakes, adapter, reopenedRepository)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(reopened candidate) error = %v", err)
	}
	reopenedHandler := &Handler{
		wakes: wakes, passportStore: reopenedStore,
		ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()},
	}
	if _, err := reopenedHandler.agentRuntimeForRequest(ctx); err != nil {
		t.Fatalf("reopened API lazy runtime composition with SQLCipher store: %v", err)
	}
	reopenedHandler.agentRuntime = reopenedRuntime
	reopenedMux := http.NewServeMux()
	reopenedHandler.registerAgentRuntimeRoutes(reopenedMux)

	readback := serveAgentRuntimeRequest(reopenedMux, http.MethodGet, base, "")
	var recovered agents.Session
	if readback.Code != http.StatusOK || json.Unmarshal(readback.Body.Bytes(), &recovered) != nil {
		t.Fatalf("read session through recreated API = %d %s; want stored checkpoint", readback.Code, readback.Body.String())
	}
	if recovered.ID != beforeReopen.ID || recovered.WakeID != beforeReopen.WakeID || recovered.EventID != beforeReopen.EventID ||
		recovered.AgentID != beforeReopen.AgentID || recovered.State != agents.StatePaused || recovered.Step != beforeReopen.Step ||
		recovered.InFlightStep != 0 || recovered.Result != nil ||
		!equalRuntimeScope(recovered.ContextScope, beforeReopen.ContextScope) || !equalRuntimeScope(recovered.ToolScope, beforeReopen.ToolScope) ||
		recovered.Grant.ID != "" || recovered.Grant.State != agents.GrantRevoked || recovered.PersistenceRevision <= beforeReopen.PersistenceRevision {
		t.Fatalf("recovered session = %+v; want same committed step/result/wake/scope, safely paused with cleared grant and newer persistence revision", recovered)
	}
	if reopenedRuntime.Overview().StoreID != storeID || reopenedRuntime.Overview().Qualification != agents.PersistentSessionQualification ||
		reopenedRuntime.Overview().Retention != agents.PersistentSessionRetention || reopenedRuntime.Overview().Recovery != agents.PersistentSessionRecovery {
		t.Fatalf("reopened runtime overview = %+v; want same store and explicit unqualified candidate labels", reopenedRuntime.Overview())
	}
	if strings.Contains(readback.Body.String(), "synthetic body") || strings.Contains(readback.Body.String(), "synthetic subject") {
		t.Fatalf("reopened API exposed event content: %s", readback.Body.String())
	}

	oldGrantBody := `{"grant_id":"` + beforeReopen.Grant.ID + `"}`
	if response := serveAgentRuntimeRequest(reopenedMux, http.MethodPost, base+"/resume", oldGrantBody); response.Code != http.StatusConflict {
		t.Fatalf("resume with pre-reopen grant = %d %s; want fail-closed 409", response.Code, response.Body.String())
	}
	if response := serveAgentRuntimeRequest(reopenedMux, http.MethodPost, base+"/advance", oldGrantBody); response.Code != http.StatusConflict {
		t.Fatalf("advance with pre-reopen grant = %d %s; want fail-closed 409", response.Code, response.Body.String())
	}
	if adapter.calls.Load() != 1 {
		t.Fatalf("stale post-reopen requests dispatched adapter %d times total; want exactly the original one", adapter.calls.Load())
	}

	cancelled := serveAgentRuntimeRequest(reopenedMux, http.MethodPost, base+"/cancel", "")
	if cancelled.Code != http.StatusOK || json.Unmarshal(cancelled.Body.Bytes(), &recovered) != nil ||
		recovered.State != agents.StateCancelled || recovered.Grant.State != agents.GrantRevoked || recovered.Result != nil {
		t.Fatalf("cancel recovered session = %d %+v %s; want terminal cancelled/revoked state without a result", cancelled.Code, recovered, cancelled.Body.String())
	}
	for _, path := range []string{"/resume", "/advance"} {
		response := serveAgentRuntimeRequest(reopenedMux, http.MethodPost, base+path, oldGrantBody)
		if response.Code != http.StatusConflict {
			t.Errorf("POST %s after cancellation with stale grant = %d %s; want 409", path, response.Code, response.Body.String())
		}
	}
	if adapter.calls.Load() != 1 {
		t.Fatalf("cancelled-session requests dispatched adapter %d times total; want exactly one original synthetic call", adapter.calls.Load())
	}
}

type countingSyntheticRuntimeAdapter struct {
	calls atomic.Int32
}

func (adapter *countingSyntheticRuntimeAdapter) Advance(ctx context.Context, input agents.StepInput) (agents.StepResult, error) {
	adapter.calls.Add(1)
	return (agents.SyntheticAdapter{}).Advance(ctx, input)
}
