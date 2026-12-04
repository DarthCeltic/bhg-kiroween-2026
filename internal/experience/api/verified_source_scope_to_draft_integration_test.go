//go:build bhg_synthetic_integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

// TestVerifiedSourceScopeProofCarriesExactCitationToDraftPreview joins exact
// source import, accepted assertion citation, proof-backed scope
// classification, explicit extraction, and the exact source-backed preview.
// Invalid caller claims, an incorrect assertion version, and a stale target
// digest are refused before classification. The ledger is ordinary SQLite;
// Evidence is in memory, and no owner, provider, or installed-product
// qualification is implied.
func TestVerifiedSourceScopeProofCarriesExactCitationToDraftPreview(t *testing.T) {
	store := evidence.NewStore()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger(source scope to draft): %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	baseHandler, classificationHandler := newVerifiedScopeTestHandlers(t, store, ledger, true)
	baseCloseable, ok := baseHandler.(*closeableHandler)
	if !ok || baseCloseable.api == nil {
		t.Fatalf("synthetic API handler type = %T; want closeable handler with API", baseHandler)
	}
	t.Cleanup(baseCloseable.Close)
	api := baseCloseable.api

	const projectID = "project-exact-source-proof"
	const agreementID = "agreement-exact-source-proof"
	const sourceText = "Synthetic agreement terms. Rate is USD 75.25 per hour. This paragraph is retained only for the test."
	const citation = "Rate is USD 75.25 per hour."
	// The source begins unscoped; the accepted assertion, not import metadata,
	// is the only authority used to narrow its execution-frontier scope.
	source := importWorkflowSource(t, baseHandler, "synthetic-exact-source-proof.txt", "", "", sourceText)
	startByte := strings.Index(sourceText, citation)
	if startByte < 0 {
		t.Fatalf("synthetic source %q does not contain expected citation %q", sourceText, citation)
	}
	spanResponse := apiJSON(t, baseHandler, http.MethodPost, "/api/v1/sources/"+source.ID+"/spans",
		mustMarshalWorkflowJSON(t, spanRequest{StartByte: startByte, EndByte: startByte + len(citation)}))
	if spanResponse.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/sources/%s/spans(exact citation) = %d %s; want 201", source.ID, spanResponse.Code, spanResponse.Body.String())
	}
	var span evidence.Span
	if err := json.Unmarshal(spanResponse.Body.Bytes(), &span); err != nil {
		t.Fatalf("decode exact source citation span: %v", err)
	}
	if span.SourceID != source.ID || span.StartByte != startByte || span.EndByte != startByte+len(citation) || span.Quote != citation {
		t.Fatalf("accepted source span = %+v; want source %s bytes [%d,%d) with exact quote %q", span, source.ID, startByte, startByte+len(citation), citation)
	}
	assertion := acceptWorkflowAssertion(t, baseHandler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: projectID, AgreementID: agreementID,
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if assertion.OwnerValidation != "accepted_by_owner" || assertion.SourceID != source.ID || assertion.SourceSHA256 != source.SHA256 ||
		assertion.EvidenceSpanID != span.ID || assertion.Value != "USD 75.25 per hour" {
		t.Fatalf("accepted assertion = %+v; want owner-accepted exact source digest/span/value binding", assertion)
	}

	imported := unscopedSyncWorkflowSource(t, baseHandler, source, "pending", []sourceAssertionVersion{{AssertionID: assertion.ID, Version: assertion.Version}})
	if imported.Source.SourceID != source.ID || imported.Source.SourceSHA256 != source.SHA256 ||
		imported.Source.ExtractionState != "pending" || imported.Source.ProjectID != "" || imported.Source.AgreementID != "" ||
		!imported.Source.SessionImported || imported.AssertionVersionsLinked != 1 || imported.AssertionEvidenceSHA256 == "" {
		t.Fatalf("POST import-unscoped(exact source and accepted assertion) = %+v; want exact digest, no scope, pending state, and one linked assertion", imported)
	}
	assertSourceClassificationUnchanged(t, ledger, source.ID, "pending")

	path := "/api/v1/execution/source-frontier/" + source.ID + "/verified-classification"
	tamperedBody := mustMarshalWorkflowJSON(t, map[string]any{
		"assertion_id": assertion.ID, "assertion_version": assertion.Version,
		"confirm_exact_assertion_scope": true, "classified_source_sha256": strings.Repeat("0", 64),
		"project_id": "project-renderer-claim",
	})
	tampered := apiJSON(t, classificationHandler, http.MethodPost, path, tamperedBody)
	if tampered.Code != http.StatusBadRequest {
		t.Fatalf("POST verified-classification(tampered caller digest/scope) = %d %s; want strict request rejection", tampered.Code, tampered.Body.String())
	}
	assertSourceClassificationUnchanged(t, ledger, source.ID, "pending")

	wrongVersion := verifiedClassifyRequest(t, classificationHandler, source.ID, assertion.ID, assertion.Version+1)
	if wrongVersion.Code != http.StatusConflict || !strings.Contains(wrongVersion.Body.String(), "stale") {
		t.Fatalf("POST verified-classification(wrong assertion version %d) = %d %s; want stale-proof conflict", assertion.Version+1, wrongVersion.Code, wrongVersion.Body.String())
	}
	assertSourceClassificationUnchanged(t, ledger, source.ID, "pending")

	actualActivity := api.activity
	api.activity = staleSourceScopeFrontier{Ledger: ledger, sourceID: source.ID, staleDigest: strings.Repeat("0", 64)}
	staleSource := verifiedClassifyRequest(t, classificationHandler, source.ID, assertion.ID, assertion.Version)
	api.activity = actualActivity
	if staleSource.Code != http.StatusConflict || !strings.Contains(staleSource.Body.String(), "source") {
		t.Fatalf("POST verified-classification(stale target digest snapshot) = %d %s; want fail-closed conflict", staleSource.Code, staleSource.Body.String())
	}
	assertSourceClassificationUnchanged(t, ledger, source.ID, "pending")

	classifiedResponse := verifiedClassifyRequest(t, classificationHandler, source.ID, assertion.ID, assertion.Version)
	if classifiedResponse.Code != http.StatusOK {
		t.Fatalf("POST verified-classification(exact current source/assertion) = %d %s; want proof-backed classification", classifiedResponse.Code, classifiedResponse.Body.String())
	}
	var classified verifiedSourceScopeClassificationResponse
	if err := json.Unmarshal(classifiedResponse.Body.Bytes(), &classified); err != nil {
		t.Fatalf("decode proof-backed classification: %v", err)
	}
	if classified.Source.SourceID != source.ID || classified.Source.SourceSHA256 != source.SHA256 ||
		classified.Source.ExtractionState != "pending" || classified.Source.ClassificationVersion != 1 ||
		classified.Source.ProjectID != projectID || classified.Source.AgreementID != agreementID ||
		classified.Source.ScopeProofReceiptID == "" || classified.Source.ScopeProofStatus != "recorded" ||
		classified.Proof.ClassifiedSourceID != source.ID || classified.Proof.ClassifiedSourceSHA != source.SHA256 ||
		classified.Proof.AssertionID != assertion.ID || classified.Proof.AssertionVersion != assertion.Version ||
		classified.Proof.AssertionSHA256 == "" || classified.Proof.EvidenceSourceID != source.ID ||
		classified.Proof.EvidenceSourceSHA != source.SHA256 || classified.Proof.EvidenceSpanID != span.ID ||
		classified.Proof.EvidenceSpanStartByte != span.StartByte || classified.Proof.EvidenceSpanEndByte != span.EndByte ||
		classified.Proof.EvidenceSpanSHA256 == "" || classified.Proof.ProofSHA256 == "" {
		t.Fatalf("verified classification source/proof = %+v; want exact target, assertion version, citation span, digests, and unchanged extraction state", classified)
	}
	if strings.Contains(classifiedResponse.Body.String(), sourceText) || strings.Contains(classifiedResponse.Body.String(), assertion.Value) || strings.Contains(classifiedResponse.Body.String(), citation) {
		t.Fatalf("verified classification response exposed source/citation/assertion text: %s", classifiedResponse.Body.String())
	}

	extracted := completeWorkflowSourceExtraction(t, baseHandler, source.ID)
	if extracted.SourceID != source.ID || extracted.SourceSHA256 != source.SHA256 || extracted.ExtractionState != "extracted" ||
		extracted.ClassificationVersion != 1 || extracted.ProjectID != projectID || extracted.AgreementID != agreementID {
		t.Fatalf("explicit extraction completion = %+v; want exact source and proof-backed scope preserved", extracted)
	}
	linked := syncWorkflowSource(t, baseHandler, source.ID, "extracted")
	if linked.Source.SourceID != source.ID || linked.Source.SourceSHA256 != source.SHA256 || linked.Source.ProjectID != projectID ||
		linked.Source.AgreementID != agreementID || linked.Source.ExtractionState != "extracted" ||
		linked.Source.ClassificationVersion != 1 || linked.AssertionVersionsLinked != 1 {
		t.Fatalf("POST source-frontier/import(after explicit extraction) = %+v; want exact source/assertion link and classification", linked)
	}

	draft := validPreviewRequest(assertion)
	draft.InvoiceDate = "2026-11-06"
	preview := previewWorkflowDraft(t, baseHandler, draft)
	if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 || len(preview.Evidence) != 1 ||
		preview.Evidence[0].AssertionID != assertion.ID || preview.Evidence[0].Version != assertion.Version ||
		preview.Evidence[0].SourceID != source.ID || preview.Evidence[0].SourceSHA != source.SHA256 ||
		preview.Evidence[0].ProjectID != projectID || preview.Evidence[0].AgreementID != agreementID ||
		preview.Evidence[0].Quote != citation || preview.Preview.CandidateOperationID == "" || preview.Preview.PayloadSHA256 == "" || preview.CanApprove {
		t.Fatalf("draft preview after exact proof-backed classification = %+v; want current citation, clear frontier, and review-only result", preview)
	}

	activity, err := ledger.ListOperationActivity(context.Background(), execution.OperationActivityLimit)
	if err != nil || len(activity) != 0 {
		t.Fatalf("ListOperationActivity(after preview only) = %+v, %v; want no approval, operation, or provider attempt", activity, err)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified || verification.SourceScopeClassificationsChecked != 1 ||
		verification.SourceScopeProofReceiptsChecked != 1 || verification.ApprovalsChecked != 0 || verification.ReceiptsChecked != 0 ||
		verification.TerminalAttemptsWithoutReceipts != 0 {
		t.Fatalf("VerifyExecutionReceiptChain(after preview only) = %+v, %v; want one verified scope proof and no approval/result/attempt evidence", verification, err)
	}
}

// TestSourceScopeProofRetractionBlocksTheSameCitedDraftPreview proves that a
// proof-backed classification is revalidated before the same operation is
// previewed again. The draft's exact assertion/citation remains current while
// the separate scope assertion is retracted, so a passing result must come
// from current proof invalidation rather than a stale draft-input rejection.
// This is synthetic API evidence with in-memory Evidence and an ordinary
// SQLite execution ledger; it is not installed-product or provider acceptance.
func TestSourceScopeProofRetractionBlocksTheSameCitedDraftPreview(t *testing.T) {
	store := evidence.NewStore()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger(source proof retraction preview): %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	baseHandler, classificationHandler := newVerifiedScopeTestHandlers(t, store, ledger, true)

	const projectID = "project-scope-proof-refresh"
	const agreementID = "agreement-scope-proof-refresh"
	scopeAssertion := createAcceptedScopeAssertion(t, baseHandler, store, ledger, "scope-proof-refresh", agreementID)
	if scopeAssertion.ProjectID != projectID {
		t.Fatalf("scope assertion project = %q, want %q", scopeAssertion.ProjectID, projectID)
	}

	const citation = "Current rate is USD 75.25 per hour."
	draftSourceText := "Synthetic invoice source. " + citation
	draftSource := importWorkflowSource(t, baseHandler, "synthetic-draft-source.txt", projectID, agreementID, draftSourceText)
	startByte := strings.Index(draftSourceText, citation)
	if startByte < 0 {
		t.Fatalf("synthetic draft source %q does not contain citation %q", draftSourceText, citation)
	}
	spanResponse := apiJSON(t, baseHandler, http.MethodPost, "/api/v1/sources/"+draftSource.ID+"/spans",
		mustMarshalWorkflowJSON(t, spanRequest{StartByte: startByte, EndByte: startByte + len(citation)}))
	if spanResponse.Code != http.StatusCreated {
		t.Fatalf("POST exact draft citation span = %d %s; want 201", spanResponse.Code, spanResponse.Body.String())
	}
	var draftSpan evidence.Span
	if err := json.Unmarshal(spanResponse.Body.Bytes(), &draftSpan); err != nil {
		t.Fatalf("decode exact draft citation span: %v", err)
	}
	draftAssertion := acceptWorkflowAssertion(t, baseHandler, evidence.AssertionInput{
		SpanID: draftSpan.ID, ProjectID: projectID, AgreementID: agreementID,
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if draftAssertion.SourceID != draftSource.ID || draftAssertion.SourceSHA256 != draftSource.SHA256 ||
		draftAssertion.EvidenceSpanID != draftSpan.ID || draftSpan.StartByte != startByte ||
		draftSpan.EndByte != startByte+len(citation) || draftSpan.Quote != citation {
		t.Fatalf("accepted draft assertion/span = %+v / %+v; want exact source digest and citation %q at bytes [%d,%d)", draftAssertion, draftSpan, citation, startByte, startByte+len(citation))
	}

	targetText := "Synthetic pending attachment awaiting extraction."
	target := importWorkflowSource(t, baseHandler, "synthetic-pending-target.txt", "", "", targetText)
	if imported := syncWorkflowSource(t, baseHandler, target.ID, "pending"); imported.Source.SourceID != target.ID ||
		imported.Source.ExtractionState != "pending" || imported.Source.ProjectID != "" || imported.Source.AgreementID != "" {
		t.Fatalf("unscoped pending target import = %+v; want exact ID, pending state, and blank scope", imported.Source)
	}
	classification := verifiedClassifyRequest(t, classificationHandler, target.ID, scopeAssertion.ID, scopeAssertion.Version)
	if classification.Code != http.StatusOK {
		t.Fatalf("verified source classification = %d %s; want 200", classification.Code, classification.Body.String())
	}

	draft := validPreviewRequest(draftAssertion)
	initial := previewWorkflowDraft(t, baseHandler, draft)
	if initial.SourceFrontierStatus != "checked" || initial.Preview.CandidateOperationID == "" ||
		len(initial.BlockingSources) != 1 || initial.BlockingSources[0].SourceID != target.ID ||
		initial.BlockingSources[0].ProjectID != projectID || initial.BlockingSources[0].AgreementID != agreementID ||
		initial.BlockingSources[0].ExtractionState != "pending" || initial.CanApprove || len(initial.Evidence) != 1 ||
		initial.Evidence[0].SourceID != draftSource.ID || initial.Evidence[0].SourceSHA != draftSource.SHA256 ||
		initial.Evidence[0].AssertionID != draftAssertion.ID || initial.Evidence[0].Version != draftAssertion.Version ||
		initial.Evidence[0].Quote != citation {
		t.Fatalf("initial same-draft preview = %+v; want exact citation plus current proof-scoped pending blocker", initial)
	}
	draft.OperationID = initial.Preview.CandidateOperationID

	if _, err := store.RetractAssertion(scopeAssertion.ID, scopeAssertion.Version); err != nil {
		t.Fatalf("evidence.Store.RetractAssertion(scope proof %s v%d): %v", scopeAssertion.ID, scopeAssertion.Version, err)
	}
	refreshed := previewWorkflowDraft(t, baseHandler, draft)
	if refreshed.SourceFrontierStatus != "checked" || refreshed.Preview.CandidateOperationID != initial.Preview.CandidateOperationID ||
		refreshed.Preview.PayloadSHA256 != initial.Preview.PayloadSHA256 || refreshed.CanApprove || len(refreshed.BlockingSources) != 1 ||
		refreshed.BlockingSources[0].SourceID != target.ID || refreshed.BlockingSources[0].ProjectID != "" ||
		refreshed.BlockingSources[0].AgreementID != "" || refreshed.BlockingSources[0].ExtractionState != "pending" ||
		refreshed.BlockingSources[0].ScopeEffect != "An unresolved source without a project blocks every invoice draft." ||
		len(refreshed.Evidence) != 1 || refreshed.Evidence[0].SourceID != draftSource.ID ||
		refreshed.Evidence[0].SourceSHA != draftSource.SHA256 || refreshed.Evidence[0].Quote != citation {
		t.Fatalf("same-draft preview after scope-proof retraction = %+v; want same cited operation blocked by the exact source after proof invalidation", refreshed)
	}

	activity, err := ledger.ListOperationActivity(context.Background(), execution.OperationActivityLimit)
	if err != nil || len(activity) != 0 {
		t.Fatalf("execution.Ledger.ListOperationActivity(after proof-retracted preview) = %+v, %v; want preview-only with no reservation or provider attempt", activity, err)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified || verification.SourceScopeProofReceiptsChecked != 1 ||
		verification.SourceScopeProofInvalidationsChecked != 1 || verification.ApprovalsChecked != 0 || verification.ReceiptsChecked != 0 {
		t.Fatalf("execution.Ledger.VerifyExecutionReceiptChain(after proof retraction) = %+v, %v; want one verified proof and its invalidation, with no approval/result", verification, err)
	}
}

type staleSourceScopeFrontier struct {
	*execution.Ledger
	sourceID    string
	staleDigest string
}

func (reader staleSourceScopeFrontier) ListUnresolvedSourceFrontier(ctx context.Context) (execution.SourceFrontierSnapshot, error) {
	snapshot, err := reader.Ledger.ListUnresolvedSourceFrontier(ctx)
	if err != nil {
		return execution.SourceFrontierSnapshot{}, err
	}
	for index := range snapshot.Sources {
		if snapshot.Sources[index].SourceID == reader.sourceID {
			snapshot.Sources[index].SourceSHA256 = reader.staleDigest
		}
	}
	return snapshot, nil
}
