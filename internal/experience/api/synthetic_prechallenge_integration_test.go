//go:build bhg_synthetic_integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestSyntheticSourceDraftReviewPersistsAcrossLedgerReopen(t *testing.T) {
	_, _, source, assertion, review, databasePath, markerRoot, closeLedger := newSyntheticDraftReviewFixture(t)
	if err := closeLedger(); err != nil {
		t.Fatalf("close review ledger before restart: %v", err)
	}
	reopened, err := execution.OpenLedgerWithRuntimeMarkerRoot(databasePath, markerRoot)
	if err != nil {
		t.Fatalf("reopen synthetic review ledger: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	recovered, err := reopened.LoadSyntheticPayPalDraftReview(context.Background(), review.OperationID)
	if err != nil || recovered.OperationID != review.OperationID || recovered.PayloadSHA256 != review.PayloadSHA256 ||
		recovered.EvidenceSHA256 != review.EvidenceSHA256 || len(recovered.Evidence) != 1 ||
		recovered.Evidence[0].SourceID != source.ID || recovered.Evidence[0].AssertionID != assertion.ID ||
		recovered.Evidence[0].Quote != review.Evidence[0].Quote {
		t.Fatalf("reopened synthetic draft review = %+v, %v; want the same cited saved passage and frozen payload", recovered, err)
	}
	readiness, err := reopened.ReadExactActionApprovalReadiness(context.Background(), review.OperationID)
	if err != nil || readiness.Status != "missing" || readiness.Current || readiness.ApprovalID != "" || readiness.ProviderWritesEnabled {
		t.Fatalf("reopened approval readiness = %+v, %v; want no approval and writes closed", readiness, err)
	}
	response := apiJSON(t, handlerForReopenedLedger(t, reopened), http.MethodPost,
		"/api/v1/execution/operations/"+review.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), review.PayloadSHA256) ||
		!strings.Contains(response.Body.String(), source.ID) {
		t.Fatalf("reopen handler draft review = %d %s; want the same payload and cited source metadata", response.Code, response.Body.String())
	}
	writeSyntheticReviewPersistenceEvidence(t, review, source, assertion)
}

func TestSyntheticDraftApprovalStopsBeforeChallengeWithoutFourQualifiedPrerequisites(t *testing.T) {
	ledger, handler, _, _, review, _, _, _ := newSyntheticDraftReviewFixture(t)
	api := handler.(*closeableHandler).api
	ceremony := &syntheticDraftApprovalCeremony{challenges: authority.NewOwnerChallengeStore()}
	api.ownerVerification = ceremony
	response := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+review.OperationID+"/approval/options", `{"confirm_exact_action":true}`)
	if response.Code != http.StatusConflict || ceremony.beginCalls != 0 ||
		!strings.Contains(response.Body.String(), "request-ID, duplicate-number") ||
		!strings.Contains(response.Body.String(), "No owner challenge was prepared") {
		t.Fatalf("draft owner challenge attempt = %d calls=%d %s; want pre-challenge denial on unqualified prerequisites", response.Code, ceremony.beginCalls, response.Body.String())
	}
	readiness, err := ledger.ReadExactActionApprovalReadiness(context.Background(), review.OperationID)
	activity, activityErr := ledger.ListOperationActivity(context.Background(), execution.OperationActivityLimit)
	if err != nil || readiness.Status != "missing" || activityErr != nil || len(activity) != 1 ||
		activity[0].OperationID != review.OperationID || activity[0].AttemptStatus != "" || readiness.ProviderWritesEnabled {
		t.Fatalf("ledger after blocked challenge: readiness=%+v err=%v activity=%+v activityErr=%v; want no approval attempt or provider write", readiness, err, activity, activityErr)
	}
}

func newSyntheticDraftReviewFixture(t *testing.T) (*execution.Ledger, http.Handler, evidence.Source, evidence.Assertion, execution.PayPalDraftReview, string, string, func() error) {
	t.Helper()
	root := t.TempDir()
	markerRoot := filepath.Join(root, "runtime-marker")
	databaseDirectory := filepath.Join(root, "database")
	databasePath := filepath.Join(databaseDirectory, "execution.db")
	if err := os.MkdirAll(databaseDirectory, 0o700); err != nil {
		t.Fatalf("create synthetic database directory: %v", err)
	}
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create synthetic runtime-marker root: %v", err)
	}
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRoot(databasePath, markerRoot)
	if err != nil {
		t.Fatalf("open isolated synthetic execution ledger: %v", err)
	}
	ledgerOpen := true
	closeLedger := func() error {
		if !ledgerOpen {
			return nil
		}
		ledgerOpen = false
		return ledger.Close()
	}
	t.Cleanup(func() { _ = closeLedger() })
	store := evidence.NewStore()
	handler := newSyntheticSourceToResultHandler(store, ledger)
	if closeable, ok := handler.(*closeableHandler); ok {
		t.Cleanup(closeable.Close)
	}
	contractText := "Synthetic agreement: USD 75.25 per hour for two service hours."
	source := importWorkflowSource(t, handler, "synthetic-review-agreement.txt", "project-review", "agreement-review", contractText)
	span := createWorkflowSpan(t, handler, source.ID, len(contractText))
	assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: "project-review", AgreementID: "agreement-review",
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if imported := syncWorkflowSource(t, handler, source.ID, "extracted"); imported.AssertionVersionsLinked != 1 || imported.Source.SourceID != source.ID {
		t.Fatalf("link synthetic source to current assertion: %+v", imported)
	}
	draft := validPreviewRequest(assertion)
	preview := previewWorkflowDraft(t, handler, draft)
	if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 || preview.Preview.PayloadSHA256 == "" || preview.Preview.CandidateOperationID == "" {
		t.Fatalf("synthetic draft preview = %+v; want exact saved local review with unqualified provider gates", preview)
	}
	draft.OperationID = preview.Preview.CandidateOperationID
	reservation := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, ExpectedAccountReference: preview.Preview.AccountReference,
		ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}))
	if reservation.Code != http.StatusCreated {
		t.Fatalf("reserve exact synthetic source review = %d %s", reservation.Code, reservation.Body.String())
	}
	reviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if reviewResponse.Code != http.StatusOK {
		t.Fatalf("read exact synthetic draft review = %d %s", reviewResponse.Code, reviewResponse.Body.String())
	}
	var review execution.PayPalDraftReview
	if err := json.Unmarshal(reviewResponse.Body.Bytes(), &review); err != nil {
		t.Fatalf("decode persisted synthetic draft review: %v", err)
	}
	if review.OperationID != draft.OperationID || review.PayloadSHA256 != preview.Preview.PayloadSHA256 || review.AuthorizationStatus != "pending" || review.ExecutionStatus != "draft" ||
		len(review.Evidence) != 1 || review.Evidence[0].SourceID != source.ID || review.Evidence[0].AssertionID != assertion.ID {
		t.Fatalf("synthetic review response = %+v; want exact persisted pending draft and cited assertion", review)
	}
	if len(review.DispatchReadiness.Gates) != 6 {
		t.Fatalf("operation-specific prechallenge readiness gates = %d, want six", len(review.DispatchReadiness.Gates))
	}
	for _, gate := range review.DispatchReadiness.Gates {
		switch gate.Code {
		case "durable_reconciliation_ready":
			if gate.Status != "qualified" || len(gate.Evidence) != 1 || !strings.HasPrefix(gate.Evidence[0].ReceiptID, "history-head-") {
				t.Fatalf("exact clean-ledger readiness = %+v; want current operation-bound ledger evidence", gate)
			}
		case "approver_authority", "exact_action_approved":
			if gate.Status == "qualified" || len(gate.Evidence) != 0 {
				t.Fatalf("owner gate %q appears before its challenge: %+v", gate.Code, gate)
			}
		}
	}
	return ledger, handler, source, assertion, review, databasePath, markerRoot, closeLedger
}

func handlerForReopenedLedger(t *testing.T, ledger *execution.Ledger) http.Handler {
	t.Helper()
	handler := newSyntheticSourceToResultHandler(evidence.NewStore(), ledger)
	if closeable, ok := handler.(*closeableHandler); ok {
		t.Cleanup(closeable.Close)
	}
	return handler
}

func writeSyntheticReviewPersistenceEvidence(t *testing.T, review execution.PayPalDraftReview, source evidence.Source, assertion evidence.Assertion) {
	t.Helper()
	path := os.Getenv("BHG_SYNTHETIC_INTEGRATION_EVIDENCE")
	if path == "" {
		return
	}
	report, err := json.MarshalIndent(map[string]any{
		"schema_version": 1, "scenario": "synthetic_source_review_reopens_but_approval_stays_blocked",
		"commit_sha": os.Getenv("BHG_SYNTHETIC_INTEGRATION_REVISION"), "synthetic_only": true,
		"operation_id": review.OperationID, "payload_sha256": review.PayloadSHA256,
		"source_id": source.ID, "source_sha256": source.SHA256, "assertion_id": assertion.ID,
		"provider_contacted": false, "owner_approval": "missing", "provider_writes_enabled": false,
		"claim_boundary": "API and ledger reopen test; no installed UI, physical owner verification, qualified private storage, six-gate approval, or PayPal request.",
	}, "", "  ")
	if err != nil {
		t.Fatalf("encode synthetic source-review evidence: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create synthetic evidence directory: %v", err)
	}
	if err := os.WriteFile(path, append(report, '\n'), 0o600); err != nil {
		t.Fatalf("write synthetic source-review evidence: %v", err)
	}
}
