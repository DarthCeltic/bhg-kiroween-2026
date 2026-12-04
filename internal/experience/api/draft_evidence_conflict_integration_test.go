//go:build bhg_synthetic_integration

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
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestSyntheticDraftReviewReportsExactBitemporalConflict(t *testing.T) {
	ctx := context.Background()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("open synthetic execution ledger: %v", err)
	}
	defer func() { _ = ledger.Close() }()
	handler := newSyntheticSourceToResultHandler(evidence.NewStore(), ledger)

	const (
		projectID   = "project-conflict-api"
		agreementID = "agreement-conflict-api"
		initialText = "Synthetic agreement records USD 75.25 per hour for the service."
	)
	initialSource := importWorkflowSource(t, handler, "initial-conflict-source.txt", projectID, agreementID, initialText)
	initialSpan := createWorkflowSpan(t, handler, initialSource.ID, len(initialText))
	initialAssertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: initialSpan.ID, ProjectID: projectID, AgreementID: agreementID,
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if imported := syncWorkflowSource(t, handler, initialSource.ID, "extracted"); imported.AssertionVersionsLinked != 1 {
		t.Fatalf("link initial assertion to execution evidence: %+v; want one linked assertion", imported)
	}

	draft := validPreviewRequest(initialAssertion)
	draft.InvoiceDate = "2026-11-15"
	preview := previewWorkflowDraft(t, handler, draft)
	if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 {
		t.Fatalf("initial draft preview = %+v; want a checked, clear source frontier", preview)
	}
	draft.OperationID = preview.Preview.CandidateOperationID
	reservation := invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	reserveResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reservation))
	if reserveResponse.Code != http.StatusCreated {
		t.Fatalf("reserve exact synthetic draft: %d %s; want 201", reserveResponse.Code, reserveResponse.Body.String())
	}

	conflictSourceID, conflictAssertionID, conflictSourceDigest := importSyntheticAPIDraftConflict(t, ctx, ledger, projectID, agreementID)
	reviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if reviewResponse.Code != http.StatusConflict {
		t.Fatalf("review exact draft after linked evidence conflict: %d %s; want metadata-only 409", reviewResponse.Code, reviewResponse.Body.String())
	}
	var response draftEvidenceConflictResponse
	if err := json.Unmarshal(reviewResponse.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode typed draft evidence conflict: %v", err)
	}
	if response.ErrorCode != "bitemporal_evidence_conflict" || response.Conflict.OperationID != draft.OperationID ||
		response.Conflict.ProjectID != projectID || response.Conflict.AgreementID != agreementID ||
		response.Conflict.Predicate != "Hourly rate" || response.Conflict.ValidDate != draft.InvoiceDate ||
		response.Conflict.AsKnownAt.IsZero() || response.ProviderActionAttempted || len(response.Conflict.Claims) != 2 ||
		!strings.Contains(response.NextAction, "fresh draft") {
		t.Fatalf("typed draft conflict = %+v; want the exact operation, scope, cutoffs, two claims, safe next action, and no provider action", response)
	}
	claims := make(map[string]execution.DraftEvidenceConflictReference, len(response.Conflict.Claims))
	for _, claim := range response.Conflict.Claims {
		claims[claim.AssertionID] = claim
	}
	if claims[initialAssertion.ID].SourceID != initialSource.ID ||
		claims[conflictAssertionID].SourceID != conflictSourceID || claims[conflictAssertionID].SourceSHA256 != conflictSourceDigest {
		t.Fatalf("source-bound conflict claims = %+v; want both exact accepted sources and the competing digest", response.Conflict.Claims)
	}
	for _, forbidden := range []string{
		"USD 75.25 per hour", "USD 91.00 per hour", initialText,
		"Synthetic conflict source records USD 91.00 per hour.", "initial-conflict-source.txt", "conflicting-rate-source.txt",
	} {
		if strings.Contains(reviewResponse.Body.String(), forbidden) {
			t.Fatalf("typed conflict response disclosed source text, filename, or assertion value %q: %s", forbidden, reviewResponse.Body.String())
		}
	}
}

func importSyntheticAPIDraftConflict(t *testing.T, ctx context.Context, ledger *execution.Ledger, projectID, agreementID string) (sourceID, assertionID, sourceSHA256 string) {
	t.Helper()
	content := []byte("Synthetic conflict source records USD 91.00 per hour.")
	digest := sha256.Sum256(content)
	sourceSHA256 = hex.EncodeToString(digest[:])
	createdAt := time.Now().UTC().Format(time.RFC3339Nano)
	sourceID = "src_conflict_api"
	assertionID = "ast_conflict_api"
	source := execution.SyntheticSessionSource{
		SourceID: sourceID, Filename: "conflicting-rate-source.txt", ContentType: "text/plain; charset=utf-8",
		Content: content, ByteLength: len(content), SHA256: sourceSHA256, ProjectID: projectID,
		AgreementID: agreementID, CreatedAt: createdAt,
	}
	assertion := execution.SyntheticSessionAssertion{
		AssertionID: assertionID, Version: 2, ProjectID: projectID, AgreementID: agreementID,
		Predicate: "Hourly rate", Value: "USD 91.00 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
		OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_conflict_api", SpanStartByte: 0,
		SpanEndByte: len(content), SpanQuote: string(content), SpanCreatedAt: createdAt,
		SourceID: sourceID, SourceSHA256: sourceSHA256, RecordedAt: createdAt,
	}
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, source, []execution.SyntheticSessionAssertion{assertion}, "extracted", true); err != nil {
		t.Fatalf("import synthetic competing source into isolated execution evidence: %v", err)
	}
	return sourceID, assertionID, sourceSHA256
}

func TestDraftEvidenceConflictResponseOmitsValuesAndProviderCapability(t *testing.T) {
	conflict := execution.DraftEvidenceConflict{
		OperationID: "op_synthetic_conflict", ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		Predicate: "Hourly rate", ValidDate: "2026-11-15", AsKnownAt: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC),
		Claims: []execution.DraftEvidenceConflictReference{
			{AssertionID: "ast_z", Version: 2, SourceID: "src_z", SourceSHA256: strings.Repeat("z", 64)},
			{AssertionID: "ast_a", Version: 1, SourceID: "src_a", SourceSHA256: strings.Repeat("a", 64)},
		},
	}
	response := httptest.NewRecorder()
	writeDraftEvidenceConflict(response, conflict)
	if response.Code != http.StatusConflict {
		t.Fatalf("typed conflict HTTP status = %d; want 409", response.Code)
	}
	body := response.Body.String()
	if !strings.Contains(body, `"provider_action_attempted":false`) ||
		!strings.Contains(body, `"error_code":"bitemporal_evidence_conflict"`) ||
		!strings.Contains(body, "src_a, src_z") || strings.Contains(body, "USD") {
		t.Fatalf("typed conflict response = %s; want sorted source IDs, no provider action, no assertion values", body)
	}
}

func TestDraftEvidenceConflictErrorWriterIgnoresUnrelatedErrors(t *testing.T) {
	response := httptest.NewRecorder()
	if writeDraftEvidenceConflictError(response, execution.ErrDraftNotReady) {
		t.Fatal("writeDraftEvidenceConflictError(ErrDraftNotReady) = true; want unrelated draft readiness error")
	}
	if response.Code != http.StatusOK || response.Body.Len() != 0 {
		t.Fatalf("unrelated error response = %d %s; want untouched writer", response.Code, response.Body.String())
	}
}
