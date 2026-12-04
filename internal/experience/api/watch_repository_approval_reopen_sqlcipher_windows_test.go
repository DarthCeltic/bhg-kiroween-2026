//go:build windows && cgo && bhg_sqlcipher && bhg_synthetic_integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/internal/watch"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// TestSyntheticWatchRepositoryReopenHandsExactImpactToApprovalReadback keeps
// the Watch observation distinct from a later owner-accepted assertion
// amendment. The Watch route is test-mounted with a synthetic qualifier; this
// does not qualify the F13 repository or mount the route in product.
func TestSyntheticWatchRepositoryReopenHandsExactImpactToApprovalReadback(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	ledgerDirectory := filepath.Join(root, "ledger")
	markerRoot := filepath.Join(root, "markers")
	if err := os.MkdirAll(ledgerDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	ledgerKey := bytes.Repeat([]byte{0x79}, sqlcipher.RequiredKeyBytes)
	watchKey := bytes.Repeat([]byte{0x7a}, sqlcipher.RequiredKeyBytes)
	defer clear(ledgerKey)
	defer clear(watchKey)
	ledger := openSyntheticSQLCipherExecutionLedger(t, filepath.Join(ledgerDirectory, "execution.db"), markerRoot, ledgerKey, false)
	defer ledger.Close()
	sources := evidence.NewStore()
	handler := newSyntheticSourceToResultHandler(sources, ledger)
	defer handler.(*closeableHandler).Close()
	api := handler.(*closeableHandler).api

	const baselineText = "Synthetic agreement. Rate is USD 75.25 per hour."
	const baselineQuote = "Rate is USD 75.25 per hour."
	baseline := createProofClassifiedSyntheticSource(t, handler, "synthetic-watch-baseline.txt", baselineText,
		"project-watch-reopen", "agreement-watch-reopen", baselineQuote, "Hourly rate", "USD 75.25 per hour", "")
	draft, _, _, approval, nonce := reserveAndApproveProofClassifiedDraft(t, handler, baseline.assertion, "2026-11-06", "75.25", 1)
	assertExactApprovalReadiness(t, handler, draft.OperationID, "current")

	const successorText = "Synthetic amended agreement. Revised rate is USD 80.00 per hour."
	successor := importWorkflowSource(t, handler, "synthetic-watch-successor.txt", "", "", successorText)
	watchPath := filepath.Join(root, "watch.sqlcipher")
	watchStore, connector := openAPIPassportSQLCipherStore(t, ctx, watchPath, watchKey, false)
	assertAPIPassportCandidateStatus(t, ctx, watchStore)
	repository, err := privatepersonal.NewWatchRegistryRepository(watchStore)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := watch.OpenRepositoryRegistry(ctx, repository)
	if err != nil {
		t.Fatal(err)
	}
	watchMux := http.NewServeMux()
	api.registerWatchRepositoryRegistryRoutes(watchMux, registry, &apiWatchRepositoryQualifier{qualified: true},
		&syntheticWatchApprovedOperationReader{operationID: draft.OperationID, assertion: baseline.assertion})
	registered := watchRepositoryAPIRequest(watchMux, http.MethodPost, "/api/v1/watch/repository-registry",
		fmt.Sprintf(`{"label":"Synthetic Watch approval review","source_id":%q,"expected_sha256":%q}`, baseline.source.ID, baseline.source.SHA256))
	if registered.Code != http.StatusCreated {
		t.Fatalf("register exact baseline = %d %s", registered.Code, registered.Body.String())
	}
	var registeredBody watchRepositoryRegistryResponse
	if err := json.Unmarshal(registered.Body.Bytes(), &registeredBody); err != nil || registeredBody.Watch == nil {
		t.Fatalf("registered Watch = %+v, %v", registeredBody, err)
	}
	classified := watchRepositoryAPIRequest(watchMux, http.MethodPost,
		"/api/v1/watch/repository-registry/"+registeredBody.Watch.ID+"/classify",
		fmt.Sprintf(`{"expected_revision":1,"source_id":%q,"expected_sha256":%q}`, successor.ID, successor.SHA256))
	if classified.Code != http.StatusOK {
		t.Fatalf("classify exact changed source = %d %s", classified.Code, classified.Body.String())
	}
	var classifiedBody watchRepositoryRegistryResponse
	if err := json.Unmarshal(classified.Body.Bytes(), &classifiedBody); err != nil || classifiedBody.Watch == nil ||
		!classifiedBody.VersionAdded || classifiedBody.Watch.LastClassification != watch.ClassificationChanged ||
		len(classifiedBody.Watch.Changes) != 1 || classifiedBody.Watch.Changes[0].ImpactReferences == nil {
		t.Fatalf("changed source and retained impact = %+v, %v", classifiedBody, err)
	}
	assertExactApprovalReadiness(t, handler, draft.OperationID, "current") // Provisional change has no approval authority.
	if err := watchStore.Close(); err != nil {
		t.Fatal(err)
	}
	if err := connector.Close(); err != nil {
		t.Fatal(err)
	}

	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, watchPath, watchKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	defer reopenedConnector.Close()
	defer reopenedStore.Close()
	reopenedRepository, err := privatepersonal.NewWatchRegistryRepository(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	reopenedRegistry, err := watch.OpenRepositoryRegistry(ctx, reopenedRepository)
	if err != nil {
		t.Fatal(err)
	}
	reopenedMux := http.NewServeMux()
	api.registerWatchRepositoryRegistryRoutes(reopenedMux, reopenedRegistry, &apiWatchRepositoryQualifier{qualified: true}, nil)
	listed := watchRepositoryAPIRequest(reopenedMux, http.MethodGet, "/api/v1/watch/repository-registry", "")
	var restored watchRepositoryRegistryResponse
	if listed.Code != http.StatusOK || json.Unmarshal(listed.Body.Bytes(), &restored) != nil || len(restored.Watches) != 1 ||
		restored.Retention != watch.RegistryRetentionLabel || restored.SourceTextIncluded || restored.ProviderWritesEnabled ||
		restored.Watches[0].Revision != classifiedBody.Watch.Revision ||
		restored.Watches[0].Versions[0].SourceID != baseline.source.ID ||
		restored.Watches[0].Versions[1].SourceID != successor.ID ||
		restored.Watches[0].Changes[0].ImpactReferences == nil {
		t.Fatalf("Watch GET after SQLCipher reopen = %d %+v %s", listed.Code, restored, listed.Body.String())
	}
	for _, privateValue := range []string{baselineText, successorText, "synthetic-watch-baseline.txt", "synthetic-watch-successor.txt"} {
		if strings.Contains(listed.Body.String(), privateValue) {
			t.Fatalf("Watch GET after reopen disclosed source content or filename %q", privateValue)
		}
	}
	impact := restored.Watches[0].Changes[0].ImpactReferences
	if impact.BaselineSHA256 != baseline.source.SHA256 || impact.ComparisonSHA256 != successor.SHA256 ||
		len(impact.Operations) != 1 || impact.Operations[0].OperationID != draft.OperationID ||
		len(impact.Operations[0].Evidence) != 1 || impact.Operations[0].Evidence[0].AssertionID != baseline.assertion.ID ||
		impact.Operations[0].Evidence[0].SourceSHA256 != baseline.source.SHA256 {
		t.Fatalf("reopened Watch potential impact lost exact operation/source/evidence = %+v", impact)
	}
	assertExactApprovalReadiness(t, handler, draft.OperationID, "current")

	span := createWorkflowSpan(t, handler, successor.ID, len(successorText))
	amendment := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: baseline.assertion.ProjectID, AgreementID: baseline.assertion.AgreementID,
		Predicate: baseline.assertion.Predicate, Value: "USD 80.00 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
		SupersedesAssertionID: baseline.assertion.ID,
	})
	if amendment.Version != baseline.assertion.Version+1 || amendment.SourceID != successor.ID || amendment.SourceSHA256 != successor.SHA256 {
		t.Fatalf("owner-accepted amendment = %+v; want successor source and version", amendment)
	}
	if linked := syncWorkflowSource(t, handler, successor.ID, "extracted"); linked.AssertionVersionsLinked != 1 {
		t.Fatalf("linked successor = %+v; want one accepted assertion", linked)
	}
	if _, err := sources.DeclareSourcePredecessor(successor.ID, baseline.source.ID); err != nil {
		t.Fatal(err)
	}
	assertExactApprovalReadiness(t, handler, draft.OperationID, "stale")
	oldReview := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if oldReview.Code != http.StatusConflict {
		t.Fatalf("old draft review after accepted amendment = %d %s; want stale conflict", oldReview.Code, oldReview.Body.String())
	}
	createCalls, readbackCalls, dispatchErr := execution.AttemptApprovedSyntheticDraftWithCountedFakeAdapterForIntegrationTest(
		ctx, ledger, draft.OperationID, approval.ApprovalID, nonce, true)
	if !errors.Is(dispatchErr, execution.ErrApprovalRejected) || createCalls != 0 || readbackCalls != 0 {
		t.Fatalf("stale approval entered fake provider: create=%d readback=%d err=%v", createCalls, readbackCalls, dispatchErr)
	}
}

type syntheticWatchApprovedOperationReader struct {
	operationID string
	assertion   evidence.Assertion
}

func (reader *syntheticWatchApprovedOperationReader) ReadWatchImpactReferences(
	_ context.Context, baseline, comparison watch.SnapshotRef,
) (watch.SourceImpactReferences, error) {
	return watch.SourceImpactReferences{
		BaselineSourceID: baseline.SourceID, BaselineSHA256: baseline.SHA256,
		ComparisonSourceID: comparison.SourceID, ComparisonSHA256: comparison.SHA256,
		LineagePath: []string{baseline.SourceID, comparison.SourceID}, Complete: true,
		Assertions: []watch.ImpactAssertionReference{{
			AssertionID: reader.assertion.ID, Version: reader.assertion.Version,
			SourceID: baseline.SourceID, SourceSHA256: baseline.SHA256, Path: []string{baseline.SourceID},
			QuoteStatus: "unique", PotentiallyAffected: true,
		}},
		Operations: []watch.ImpactOperationReference{{
			OperationID: reader.operationID, AuthorizationStatus: "approved", ExecutionStatus: "pending",
			Evidence: []watch.ImpactOperationEvidenceReference{{
				AssertionID: reader.assertion.ID, Version: reader.assertion.Version, CurrentVersion: reader.assertion.Version,
				CurrentVersionMatch: true, CurrentSourceMatch: true,
				SourceID: baseline.SourceID, SourceSHA256: baseline.SHA256,
			}},
		}},
	}, nil
}
