package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestSessionImportedSourceClassificationUpdatesSameDraftCandidate(t *testing.T) {
	store := evidence.NewStore()
	contractText := []byte("Synthetic consulting agreement. Current rate is USD 75.25 per hour.")
	contract, err := store.ImportWithScope(contractText, "synthetic-contract.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-current", "agreement-current")
	if err != nil {
		t.Fatalf("ImportWithScope(contract): %v", err)
	}
	span, err := store.CreateSpan(contract.ID, 0, len(contractText))
	if err != nil {
		t.Fatalf("CreateSpan(contract): %v", err)
	}
	assertion, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: span.ID, ProjectID: contract.ProjectID, AgreementID: contract.AgreementID,
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if err != nil {
		t.Fatalf("AcceptAssertion(contract): %v", err)
	}
	projectScopeSource, err := store.ImportWithScope([]byte("Synthetic project-wide scope proof."), "synthetic-project-scope-proof.txt", "text/plain; charset=utf-8", "Synthetic Client", contract.ProjectID, "")
	if err != nil {
		t.Fatalf("ImportWithScope(project scope proof): %v", err)
	}
	projectScopeSpan, err := store.CreateSpan(projectScopeSource.ID, 0, projectScopeSource.ByteLength)
	if err != nil {
		t.Fatalf("CreateSpan(project scope proof): %v", err)
	}
	projectScopeAssertion, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: projectScopeSpan.ID, ProjectID: contract.ProjectID, Predicate: "Project classification scope",
		Value: "Synthetic project-wide classification", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if err != nil {
		t.Fatalf("AcceptAssertion(project scope): %v", err)
	}
	agreementScopeSource, err := store.ImportWithScope([]byte("Synthetic other agreement scope proof."), "synthetic-other-agreement-proof.txt", "text/plain; charset=utf-8", "Synthetic Client", contract.ProjectID, "agreement-other")
	if err != nil {
		t.Fatalf("ImportWithScope(other agreement proof): %v", err)
	}
	agreementScopeSpan, err := store.CreateSpan(agreementScopeSource.ID, 0, agreementScopeSource.ByteLength)
	if err != nil {
		t.Fatalf("CreateSpan(other agreement proof): %v", err)
	}
	agreementScopeAssertion, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: agreementScopeSpan.ID, ProjectID: contract.ProjectID, AgreementID: "agreement-other",
		Predicate: "Other agreement classification scope", Value: "Synthetic exact agreement scope",
		ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if err != nil {
		t.Fatalf("AcceptAssertion(other agreement scope): %v", err)
	}

	unresolvedText := []byte("Synthetic imported attachment awaiting extraction.")
	unresolvedDigest := sha256.Sum256(unresolvedText)
	unresolved, err := store.ImportWithScope(unresolvedText, "synthetic-pending.txt", "text/plain; charset=utf-8", "", "", "")
	if err != nil {
		t.Fatalf("ImportWithScope(unresolved source): %v", err)
	}
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	handler := newHandlerWithIdentity(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		ledger, nil, nil, "127.0.0.1:8787", "http://127.0.0.1:5173")
	handler = qualifyAPIHandlerForTest(handler)
	for _, sourceID := range []string{contract.ID, projectScopeSource.ID, agreementScopeSource.ID} {
		if imported := syncWorkflowSource(t, handler, sourceID, "extracted"); imported.Source.SourceID != sourceID || imported.AssertionVersionsLinked != 1 {
			t.Fatalf("sync exact accepted assertion source %q = %+v; want one linked assertion before scope classification", sourceID, imported)
		}
	}

	importBody, err := json.Marshal(map[string]any{
		"source_id": unresolved.ID, "extraction_state": "pending", "confirm_synthetic_only": true,
	})
	if err != nil {
		t.Fatalf("marshal source import: %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/source-frontier/import", string(importBody)))
	if response.Code != http.StatusOK {
		t.Fatalf("synthetic source import status = %d %s, want 200", response.Code, response.Body.String())
	}
	var imported execution.SyntheticSessionEvidenceImportResult
	if err := json.Unmarshal(response.Body.Bytes(), &imported); err != nil {
		t.Fatalf("decode source import response: %v", err)
	}
	if imported.Source.SourceID != unresolved.ID || imported.Source.ExtractionState != "pending" || !imported.Source.SessionImported || imported.Source.ProjectID != "" || imported.Source.AgreementID != "" {
		t.Fatalf("imported source = %+v, want same session ID, pending state, and unscoped fail-closed metadata", imported.Source)
	}
	if imported.Source.SourceID == "" || imported.Source.Filename != unresolved.Filename || imported.Source.SessionImported == false || hex.EncodeToString(unresolvedDigest[:]) != unresolved.SHA256 {
		t.Fatalf("imported source identity/digest = %+v / %s, want exact session source identity", imported.Source, unresolved.SHA256)
	}

	draft := validPreviewRequest(assertion)
	previewBody, err := json.Marshal(draft)
	if err != nil {
		t.Fatalf("marshal draft preview: %v", err)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", string(previewBody)))
	if response.Code != http.StatusOK {
		t.Fatalf("initial draft preview status = %d %s, want 200", response.Code, response.Body.String())
	}
	var initial draftPreviewResponse
	if err := json.Unmarshal(response.Body.Bytes(), &initial); err != nil {
		t.Fatalf("decode initial draft preview: %v", err)
	}
	if initial.SourceFrontierStatus != "checked" || len(initial.BlockingSources) != 1 || initial.BlockingSources[0].SourceID != unresolved.ID || initial.BlockingSources[0].ScopeEffect != "An unresolved source without a project blocks every invoice draft." {
		t.Fatalf("initial source blockers = status %q, %+v; want the exact unscoped source", initial.SourceFrontierStatus, initial.BlockingSources)
	}

	// Bind all subsequent previews to the original candidate and payload. The
	// classification is a scope declaration only; extraction stays pending.
	draft.OperationID = initial.Preview.CandidateOperationID
	classify := func(proof evidence.Assertion) execution.SourceFrontierEntry {
		t.Helper()
		body := verifiedSourceScopeClassificationBody(t, proof)
		classifyResponse := httptest.NewRecorder()
		handler.ServeHTTP(classifyResponse, localWriteRequest(http.MethodPost,
			"/api/v1/execution/source-frontier/"+unresolved.ID+"/classification", body))
		if classifyResponse.Code != http.StatusOK {
			t.Fatalf("source classification status = %d %s, want 200", classifyResponse.Code, classifyResponse.Body.String())
		}
		var result verifiedSourceScopeClassificationResponse
		if err := json.Unmarshal(classifyResponse.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode source classification: %v", err)
		}
		if result.Proof.AssertionID != proof.ID || result.Source.ProjectID != proof.ProjectID || result.Source.AgreementID != proof.AgreementID {
			t.Fatalf("source classification proof/result = %+v, want assertion %q scope %q/%q", result, proof.ID, proof.ProjectID, proof.AgreementID)
		}
		return result.Source
	}
	previewSameCandidate := func() draftPreviewResponse {
		t.Helper()
		body, marshalErr := json.Marshal(draft)
		if marshalErr != nil {
			t.Fatalf("marshal same-candidate preview: %v", marshalErr)
		}
		previewResponse := httptest.NewRecorder()
		handler.ServeHTTP(previewResponse, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", string(body)))
		if previewResponse.Code != http.StatusOK {
			t.Fatalf("same-candidate preview status = %d %s, want 200", previewResponse.Code, previewResponse.Body.String())
		}
		var current draftPreviewResponse
		if err := json.Unmarshal(previewResponse.Body.Bytes(), &current); err != nil {
			t.Fatalf("decode same-candidate preview: %v", err)
		}
		if current.Preview.CandidateOperationID != initial.Preview.CandidateOperationID || current.Preview.PayloadSHA256 != initial.Preview.PayloadSHA256 {
			t.Fatalf("classification changed the candidate binding: first %s/%s, current %s/%s",
				initial.Preview.CandidateOperationID, initial.Preview.PayloadSHA256,
				current.Preview.CandidateOperationID, current.Preview.PayloadSHA256)
		}
		return current
	}

	projectWide := classify(projectScopeAssertion)
	if projectWide.ProjectID != "project-current" || projectWide.AgreementID != "" || projectWide.ExtractionState != "pending" || projectWide.ClassificationVersion != 1 {
		t.Fatalf("project-wide classification = %+v, want pending project scope v1", projectWide)
	}
	projectPreview := previewSameCandidate()
	if len(projectPreview.BlockingSources) != 1 || projectPreview.BlockingSources[0].SourceID != unresolved.ID || projectPreview.BlockingSources[0].MatchedProject != "project-current" || projectPreview.BlockingSources[0].MatchedAgreement != "agreement-current" {
		t.Fatalf("project-wide same-candidate blockers = %+v, want the matching project scope", projectPreview.BlockingSources)
	}

	narrowed := classify(agreementScopeAssertion)
	if narrowed.ProjectID != "project-current" || narrowed.AgreementID != "agreement-other" || narrowed.ExtractionState != "pending" || narrowed.ClassificationVersion != 2 {
		t.Fatalf("narrowed classification = %+v, want pending exact-agreement scope v2", narrowed)
	}
	finalPreview := previewSameCandidate()
	if finalPreview.SourceFrontierStatus != "checked" || len(finalPreview.BlockingSources) != 0 {
		t.Fatalf("same-candidate preview after narrowing = status %q blockers %+v, want checked and unblocked for this agreement", finalPreview.SourceFrontierStatus, finalPreview.BlockingSources)
	}
	if !strings.Contains(strings.Join(finalPreview.Blockers, "\n"), "synthetic-only local review record") {
		t.Fatalf("preview lost its local-review-only disclosure: %+v", finalPreview.Blockers)
	}
	frontier, err := ledger.ListUnresolvedSourceFrontier(context.Background())
	if err != nil || len(frontier.Sources) != 1 || frontier.Sources[0].SourceID != unresolved.ID || frontier.Sources[0].ExtractionState != "pending" || frontier.Sources[0].ClassificationVersion != 2 {
		t.Fatalf("retained unresolved frontier = %+v, %v; classification must narrow scope without marking extraction complete", frontier, err)
	}
}
