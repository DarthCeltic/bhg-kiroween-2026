package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/watch"
)

func TestWatchRepositoryRunOnceReadinessReportsExactBlockerAfterReopen(t *testing.T) {
	repository := &apiSyntheticWatchRepository{checkpoint: watch.RegistryCheckpoint{
		SchemaVersion: watch.RegistryCheckpointVersion, Watches: []watch.RepositoryWatch{},
	}}
	registry, err := watch.OpenRepositoryRegistry(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := watch.SnapshotRef{
		SourceID: "src_synthetic_readiness", SHA256: strings.Repeat("a", 64),
		Filename: "synthetic-private-name.txt", ByteLength: 29, ImportedAt: time.Date(2026, time.November, 8, 12, 0, 0, 0, time.UTC),
	}
	entry, created, err := registry.Register(context.Background(), "Synthetic readiness", snapshot)
	if err != nil || !created {
		t.Fatalf("Register() = (%+v, %v, %v), want new synthetic Watch", entry, created, err)
	}
	reopened, err := watch.OpenRepositoryRegistry(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}
	repository.resetCounters()
	qualifier := &apiWatchRepositoryQualifier{qualified: true}
	// The process-local imported-source store is deliberately absent after reopen.
	// This endpoint must report the retained reference as unverified, never read
	// source bytes or claim that a source-read grant has been verified.
	handler := &Handler{ownerActionAuthorizer: continuityLifecycleTestAuthorizer{}}
	mux := http.NewServeMux()
	handler.registerWatchRepositoryRegistryRoutes(mux, reopened, qualifier, nil)
	path := "/api/v1/watch/repository-registry/" + entry.ID + "/run-once-readiness"
	response := watchRepositoryAPIRequest(mux, http.MethodGet, path, "")
	if response.Code != http.StatusOK {
		t.Fatalf("GET readiness = %d %s, want 200 blocked status", response.Code, response.Body.String())
	}
	var status watchRepositoryRunOnceReadinessResponse
	if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.WatchID != entry.ID || status.Revision != entry.Revision || status.WatchState != watch.StateActive ||
		status.SourceID != snapshot.SourceID || status.SourceSHA256 != snapshot.SHA256 || status.SourceByteLength != snapshot.ByteLength ||
		status.SourceStatus != "durable_exact_source_unverified" || status.GrantStatus != "service_grant_verifier_unavailable" ||
		status.GrantScope != watch.RunOnceSourceReadScope || status.GrantPurpose != watch.RunOncePurpose ||
		status.RunOnceEnabled || !status.ReadOnly || status.SourceTextIncluded || status.WakeQueued || status.ProviderWritesEnabled {
		t.Fatalf("GET readiness = %+v, want exact blocked and read-only source/grant status", status)
	}
	if repository.loads != 1 || repository.writes != 0 || qualifier.calls != 1 || qualifier.registry != reopened {
		t.Fatalf("readiness dependencies: loads=%d writes=%d qualifier=%d registry=%p, want one retained registry read only", repository.loads, repository.writes, qualifier.calls, qualifier.registry)
	}
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" ||
		strings.Contains(response.Body.String(), snapshot.Filename) || strings.Contains(response.Body.String(), "SYNTHETIC PRIVATE BODY") {
		t.Fatalf("GET readiness safety headers or redaction failed: headers=%v body=%s", response.Header(), response.Body.String())
	}

	owner := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary(), err: errors.New("synthetic owner denial")}
	deniedMux := http.NewServeMux()
	(&Handler{ownerActionAuthorizer: owner}).registerWatchRepositoryRegistryRoutes(deniedMux, reopened, qualifier, nil)
	repository.resetCounters()
	qualifier.calls = 0
	denied := watchRepositoryAPIRequest(deniedMux, http.MethodGet, path, "")
	if denied.Code != http.StatusConflict || owner.calls != 1 || qualifier.calls != 0 || repository.loads != 0 || repository.writes != 0 {
		t.Fatalf("owner denial = %d owner=%d qualifier=%d repo=(%d,%d), want denial before retained read", denied.Code, owner.calls, qualifier.calls, repository.loads, repository.writes)
	}

	unqualified := &apiWatchRepositoryQualifier{qualified: false}
	unqualifiedMux := http.NewServeMux()
	handler.registerWatchRepositoryRegistryRoutes(unqualifiedMux, reopened, unqualified, nil)
	unavailable := watchRepositoryAPIRequest(unqualifiedMux, http.MethodGet, path, "")
	if unavailable.Code != http.StatusServiceUnavailable || repository.loads != 0 || repository.writes != 0 || !strings.Contains(unavailable.Body.String(), "not passed its required qualification") {
		t.Fatalf("unqualified readiness = %d repo=(%d,%d) %s, want fail-closed before registry read", unavailable.Code, repository.loads, repository.writes, unavailable.Body.String())
	}
}
