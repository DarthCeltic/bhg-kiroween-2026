//go:build windows && cgo && bhg_sqlcipher && bhg_synthetic_integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// The real impact route must never turn a surviving subset of a reserved
// draft's evidence into a complete affected-operation matrix. The source
// store and owner ceremony are synthetic; this does not qualify F13 or F20.
func TestSQLCipherSourceImpactRejectsPartialReservedEvidenceAfterReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	ledgerDirectory := filepath.Join(root, "ledger")
	markerRoot := filepath.Join(root, "markers")
	for _, directory := range []string{ledgerDirectory, markerRoot} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	ledgerPath := filepath.Join(ledgerDirectory, "execution.db")
	key := bytes.Repeat([]byte{0x6b}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	ledger := openSyntheticSQLCipherExecutionLedger(t, ledgerPath, markerRoot, key, false)
	sources := evidence.NewStore()
	handler := newSyntheticSourceToResultHandler(sources, ledger)
	initialOpen := true
	t.Cleanup(func() {
		if initialOpen {
			handler.(*closeableHandler).Close()
			_ = ledger.Close()
		}
	})
	const sourceText = "Synthetic agreement. Rate is USD 75.25 per hour. Service is consulting. Delivery is monthly."
	initial := createProofClassifiedSyntheticSource(t, handler, "synthetic-impact-source.txt", sourceText,
		"project-impact-two-rows", "agreement-impact-two-rows", "Rate is USD 75.25 per hour.",
		"Hourly rate", "USD 75.25 per hour", "")
	additional := make(map[string]evidence.Assertion)
	for _, item := range []struct{ predicate, value string }{
		{"Service category", "Consulting"},
		{"Delivery window", "Monthly"},
	} {
		additional[item.predicate] = acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
			SpanID: initial.span.ID, ProjectID: initial.assertion.ProjectID,
			AgreementID: initial.assertion.AgreementID, Predicate: item.predicate, Value: item.value,
			ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
		})
	}
	if linked := syncWorkflowSource(t, handler, initial.source.ID, "extracted"); linked.AssertionVersionsLinked != 3 {
		t.Fatalf("source sync linked %d assertions, want the three accepted synthetic references", linked.AssertionVersionsLinked)
	}
	secondary := additional["Service category"]
	replacement := additional["Delivery window"]
	draft := validPreviewRequest(initial.assertion)
	draft.InvoiceDate = "2026-11-06"
	secondaryRef := draftPreviewEvidenceRef{AssertionID: secondary.ID, Version: secondary.Version}
	draft.Evidence = append(draft.Evidence, secondaryRef)
	draft.Items[0].Evidence = append(draft.Items[0].Evidence, secondaryRef)
	preview := previewWorkflowDraft(t, handler, draft)
	if len(preview.Evidence) != 2 || preview.CanApprove || preview.Preview.PayloadSHA256 == "" || preview.EvidenceSHA256 == "" {
		t.Fatalf("two-evidence preview = %+v, want exact two rows with approval still gated", preview)
	}
	draft.OperationID = preview.Preview.CandidateOperationID
	reservation := invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256,
		ExpectedAccountReference: preview.Preview.AccountReference,
		ExpectedEvidenceSHA256:   preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	reservedResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reservation))
	var reserved execution.PayPalDraftReservationReceipt
	if reservedResponse.Code != http.StatusCreated || json.Unmarshal(reservedResponse.Body.Bytes(), &reserved) != nil ||
		reserved.OperationID != draft.OperationID || reserved.ApprovalCreated || reserved.ProviderContacted {
		t.Fatalf("two-evidence local reservation = %d %+v %s", reservedResponse.Code, reserved, reservedResponse.Body.String())
	}
	comparison := importWorkflowSource(t, handler, "synthetic-impact-amendment.txt", "", "",
		"Synthetic amended agreement. Rate is USD 80.00 per hour. Service is consulting. Delivery is monthly.")
	if _, err := sources.DeclareSourcePredecessor(comparison.ID, initial.source.ID); err != nil {
		t.Fatal(err)
	}
	impactPath := fmt.Sprintf("/api/v1/sources/%s/compare/%s/impact", initial.source.ID, comparison.ID)
	assertCompleteTwoRowImpact := func(current http.Handler) {
		t.Helper()
		response := apiJSON(t, current, http.MethodGet, impactPath, "")
		var impact sourceImpactPreview
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &impact) != nil ||
			!impact.Complete || len(impact.AffectedOperations) != 1 ||
			impact.AffectedOperations[0].OperationID != draft.OperationID || len(impact.AffectedOperations[0].Evidence) != 2 ||
			impact.ProviderWritesEnabled {
			t.Fatalf("complete two-row impact = %d %+v %s", response.Code, impact, response.Body.String())
		}
	}
	assertCompleteTwoRowImpact(handler)
	handler.(*closeableHandler).Close()
	if err := ledger.Close(); err != nil {
		t.Fatal(err)
	}
	initialOpen = false

	reopened := openSyntheticSQLCipherExecutionLedger(t, ledgerPath, markerRoot, key, true)
	reopenedHandler := newSyntheticSourceToResultHandler(sources, reopened)
	t.Cleanup(func() {
		reopenedHandler.(*closeableHandler).Close()
		_ = reopened.Close()
	})
	assertCompleteTwoRowImpact(reopenedHandler)

	connector, err := sqlcipher.OpenExistingConnector(ledgerPath, key)
	if err != nil {
		t.Fatal(err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	defer func() {
		_ = database.Close()
		_ = connector.Close()
	}()
	assertImpactDenied := func(cause string) {
		t.Helper()
		response := apiJSON(t, reopenedHandler, http.MethodGet, impactPath, "")
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "execution history integrity failed") ||
			strings.Contains(response.Body.String(), "affected_operations") || strings.Contains(response.Body.String(), `"complete"`) {
			t.Fatalf("impact after %s = %d %s, want redacted 409 without a partial matrix", cause, response.Code, response.Body.String())
		}
	}
	if _, err := database.ExecContext(ctx, `DELETE FROM operation_evidence WHERE operation_id=? AND assertion_id=?`,
		draft.OperationID, secondary.ID); err != nil {
		t.Fatalf("remove one reserved evidence row: %v", err)
	}
	assertImpactDenied("one missing row")
	if _, err := database.ExecContext(ctx, `INSERT INTO operation_evidence(operation_id, assertion_id, assertion_version) VALUES (?, ?, ?)`,
		draft.OperationID, secondary.ID, secondary.Version); err != nil {
		t.Fatalf("restore reserved evidence row: %v", err)
	}
	assertCompleteTwoRowImpact(reopenedHandler)
	if _, err := database.ExecContext(ctx, `UPDATE operation_evidence SET assertion_id=? WHERE operation_id=? AND assertion_id=?`,
		replacement.ID, draft.OperationID, secondary.ID); err != nil {
		t.Fatalf("substitute one valid but unreserved evidence row: %v", err)
	}
	assertImpactDenied("one substituted row")
	activity, err := reopened.ListOperationActivity(ctx, 10)
	if err != nil || len(activity) != 1 || activity[0].OperationID != draft.OperationID ||
		activity[0].AuthorizationStatus != "pending" || activity[0].ExecutionStatus != "draft" || activity[0].ReceiptID != "" {
		t.Fatalf("impact integrity denial changed local draft state: activity=%+v err=%v", activity, err)
	}
}
