//go:build windows && cgo && bhg_sqlcipher && bhg_synthetic_integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This reconstructs product service and both SQLCipher connections after an
// ambiguous fake create. The source Store is intentionally fresh on reopen;
// its missing accepted bytes remain an explicit F13 boundary, not a claim of
// durable general source evidence or qualified PayPal dispatch.
func TestProductServiceUnknownAmendmentSelectivelyStalesApprovalAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	serviceRoot := filepath.Join(root, "service")
	markerRoot := filepath.Join(root, "markers")
	personalRoot := filepath.Join(root, "personal")
	for _, path := range []string{serviceRoot, markerRoot, personalRoot} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatalf("create synthetic product root: %v", err)
		}
	}
	ledgerPath := filepath.Join(serviceRoot, "execution.sqlcipher")
	personalPath := filepath.Join(personalRoot, "private-personal.sqlcipher")
	key := bytes.Repeat([]byte{0x7b}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	openProduct := func(existing bool) (*workbenchRuntime, *sqlcipher.Connector) {
		t.Helper()
		personal, personalConnector := openProductServicePassportSQLCipherStore(t, ctx, personalPath, key, existing)
		ledgerOpener := func(_, gotMarkerRoot string) (*execution.Ledger, error) {
			if gotMarkerRoot != markerRoot {
				t.Fatalf("ledger marker root = %q, want %q", gotMarkerRoot, markerRoot)
			}
			var connector *sqlcipher.Connector
			var err error
			if existing {
				connector, err = sqlcipher.OpenExistingConnector(ledgerPath, key)
			} else {
				connector, err = sqlcipher.NewConnector(ledgerPath, key)
			}
			if err != nil {
				return nil, err
			}
			ledger, err := execution.OpenLedgerWithRuntimeMarkerRootConnector(ledgerPath, markerRoot, connector)
			if err != nil {
				_ = connector.Close()
			}
			return ledger, err
		}
		runtime, err := newWorkbenchRuntimeWithStorageRootsAndDependencies(
			serviceRoot, markerRoot, "127.0.0.1:8787", defaultGmailServiceFactory,
			syntheticQualifiedOwnerActionAuthorizer{}, ledgerOpener, "http://localhost:8787", "http://127.0.0.1:5173",
		)
		if err != nil {
			_ = personalConnector.Close()
			t.Fatalf("open product runtime(existing=%t): %v", existing, err)
		}
		service := productService{
			packageFamily: productServicePassportTestPackageFamily,
			protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, gotRoot string) (privatepersonal.Store, error) {
				if gotRoot != personalRoot {
					t.Fatalf("personal root = %q, want %q", gotRoot, personalRoot)
				}
				return personal, nil
			}),
		}
		if err := service.configureProtectedWorkflows(ctx, runtime, personalRoot); err != nil {
			_ = runtime.Close()
			_ = personalConnector.Close()
			t.Fatalf("compose product service(existing=%t): %v", existing, err)
		}
		if runtime.syntheticPassportStore != personal || runtime.protectedWorkflows != nil {
			t.Fatal("unqualified SQLCipher store exposed a non-synthetic workflow")
		}
		t.Cleanup(func() {
			_ = runtime.Close()
			_ = personalConnector.Close()
		})
		return runtime, personalConnector
	}

	first, firstConnector := openProduct(false)
	authenticator, userID, session := enrollProductServicePassportOwner(t, ctx, first)
	baseline := productAmendmentSource(t, first, session, "unknown-dependent.txt", "project-dependent", "agreement-dependent",
		"Synthetic agreement: rate USD 75.25 per hour.", "USD 75.25 per hour", "")
	unrelated := productAmendmentSource(t, first, session, "unknown-unrelated.txt", "project-unrelated", "agreement-unrelated",
		"Synthetic agreement: rate USD 42.00 per hour.", "USD 42.00 per hour", "")
	unknown := productAmendmentApprovedDraft(t, ctx, first, session, baseline, "75.25")
	dependent := productAmendmentApprovedDraft(t, ctx, first, session, baseline, "75.25")
	comparator := productAmendmentApprovedDraft(t, ctx, first, session, unrelated, "42.00")
	if unknown.id == dependent.id || unknown.id == comparator.id || dependent.id == comparator.id {
		t.Fatal("test operations must have distinct exact IDs")
	}
	for _, operation := range []productAmendmentOperation{unknown, dependent, comparator} {
		if readiness := productAmendmentReadiness(t, first, session, operation.id); readiness.Status != "current" ||
			!readiness.Current || readiness.ApprovalID != operation.approvalID {
			t.Fatalf("initial exact approval %s = %+v; want current", operation.id, readiness)
		}
	}

	lost, err := execution.FailApprovedSyntheticDraftAfterCreateForIntegrationTest(
		ctx, first.ledger, unknown.id, unknown.approvalID, unknown.nonce, true)
	if err != nil || lost.OperationID != unknown.id || lost.CreateCalls != 1 || lost.ReadbackCalls != 0 ||
		len(lost.ProviderInvoiceJSON) == 0 {
		t.Fatalf("ambiguous fake create = %+v, %v; want one create and no immediate readback", lost, err)
	}
	if readiness := productAmendmentReadiness(t, first, session, unknown.id); readiness.Status != "consumed" || readiness.Current {
		t.Fatalf("UNKNOWN one-use approval = %+v; want consumed before amendment", readiness)
	}
	successor := productAmendmentSource(t, first, session, "unknown-successor.txt", baseline.ProjectID, baseline.AgreementID,
		"Synthetic amendment: rate USD 80.00 per hour.", "USD 80.00 per hour", baseline.ID)
	if successor.Version != baseline.Version+1 || successor.SupersedesAssertion != baseline.ID {
		t.Fatalf("accepted successor = %+v; want exact source/assertion supersession", successor)
	}
	if stale := productAmendmentReadiness(t, first, session, dependent.id); stale.Status != "stale" || stale.Current {
		t.Fatalf("unconsumed dependent approval after amendment = %+v; want stale", stale)
	}
	if current := productAmendmentReadiness(t, first, session, comparator.id); current.Status != "current" || !current.Current {
		t.Fatalf("unrelated approval after amendment = %+v; want current", current)
	}
	correctedRequest := productAmendmentPreviewRequest(successor, "80.00")
	previewResponse := productServicePassportRequest(t, first.api, productServicePassportTestPackageFamily,
		http.MethodPost, "/api/v1/execution/drafts/preview", correctedRequest, session, nil)
	var preview struct {
		Preview struct {
			CandidateOperationID string `json:"candidate_operation_id"`
			PayloadSHA256        string `json:"payload_sha256"`
		} `json:"preview"`
		EvidenceSHA256 string `json:"evidence_sha256"`
	}
	if previewResponse.Code != http.StatusOK || json.Unmarshal(previewResponse.Body.Bytes(), &preview) != nil ||
		preview.Preview.CandidateOperationID == "" || preview.Preview.PayloadSHA256 == "" || preview.EvidenceSHA256 == "" {
		t.Fatalf("corrected preview = %d %s; want a reviewable fresh candidate", previewResponse.Code, previewResponse.Body.String())
	}
	correctedInput := execution.PayPalDraftPreviewInput{
		OperationID: preview.Preview.CandidateOperationID, InvoiceDate: "2026-11-08", CurrencyCode: "USD",
		InvoicerGivenName: "Casey", InvoicerSurname: "Example", InvoicerBusinessName: "Synthetic Services LLC",
		InvoicerEmail: "casey@example.test", RecipientGivenName: "Riley", RecipientSurname: "Example",
		RecipientEmail: "riley@example.test", Memo: "Synthetic sample only",
		Items: []execution.DraftLineItemPreview{{Name: "Synthetic consulting", Description: "One service hour", Quantity: 1, UnitAmount: "80.00"}},
	}
	reserved, err := execution.ReserveSyntheticDraftForIntegrationTest(ctx, first.ledger, execution.PayPalDraftReservationRequest{
		Input: correctedInput, Evidence: []execution.PayPalDraftEvidenceVersion{{AssertionID: successor.ID, Version: successor.Version}},
		ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, ExpectedEvidenceSHA256: preview.EvidenceSHA256,
		SyntheticOnlyConfirmed: true,
	})
	if err != nil || reserved.OperationID != correctedInput.OperationID || reserved.ProviderContacted ||
		reserved.EvidenceSHA256 != preview.EvidenceSHA256 {
		t.Fatalf("corrected reservation = %+v, %v; want exact local successor with no provider contact", reserved, err)
	}
	if missing := productAmendmentReadiness(t, first, session, reserved.OperationID); missing.Status != "missing" || missing.Current || missing.ApprovalID != "" {
		t.Fatalf("corrected successor readiness = %+v; want no transferred approval", missing)
	}

	if err := first.Close(); err != nil {
		t.Fatalf("close first product runtime: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first personal SQLCipher connector: %v", err)
	}
	reopened, reopenedConnector := openProduct(true)
	reopenedSession := startProductServicePassportOwnerSession(t, ctx, reopened, authenticator, userID)
	stale := productAmendmentReadiness(t, reopened, reopenedSession, dependent.id)
	if stale.Status != "stale" || stale.Current || stale.ApprovalID != dependent.approvalID ||
		!stale.OwnerProofVerified || !stale.ReadOnly || stale.ProviderWritesEnabled ||
		!strings.Contains(strings.ToLower(strings.Join(stale.Blockers, " ")), "supersed") {
		t.Fatalf("reopened dependent approval = %+v; want exact stale reason", stale)
	}
	if current := productAmendmentReadiness(t, reopened, reopenedSession, comparator.id); current.Status != "current" ||
		!current.Current || current.ApprovalID != comparator.approvalID || current.ProviderWritesEnabled {
		t.Fatalf("reopened unrelated approval = %+v; want current", current)
	}
	if consumed := productAmendmentReadiness(t, reopened, reopenedSession, unknown.id); consumed.Status != "consumed" ||
		consumed.Current || consumed.ApprovalID != unknown.approvalID {
		t.Fatalf("reopened UNKNOWN approval = %+v; want consumed without reuse", consumed)
	}
	if missing := productAmendmentReadiness(t, reopened, reopenedSession, reserved.OperationID); missing.Status != "missing" ||
		missing.Current || missing.ApprovalID != "" || missing.ProviderWritesEnabled {
		t.Fatalf("reopened corrected successor = %+v; want fresh exact approval still absent", missing)
	}
	creates, reads, dispatchErr := execution.AttemptApprovedSyntheticDraftWithCountedFakeAdapterForIntegrationTest(
		ctx, reopened.ledger, dependent.id, dependent.approvalID, dependent.nonce, true)
	if !errors.Is(dispatchErr, execution.ErrApprovalRejected) || creates != 0 || reads != 0 {
		t.Fatalf("reopened stale operation entered fake adapter: create=%d readback=%d err=%v", creates, reads, dispatchErr)
	}
	activities, err := reopened.ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("read reopened product activity: %v", err)
	}
	states := make(map[string]execution.OperationActivity, len(activities))
	for _, activity := range activities {
		states[activity.OperationID] = activity
	}
	if old := states[dependent.id]; old.AuthorizationStatus != "revoked" || old.ExecutionStatus != "blocked" || old.ReceiptID != "" {
		t.Fatalf("reopened stale dependent operation = %+v; want blocked without provider receipt", old)
	}
	if historical := states[unknown.id]; historical.AuthorizationStatus != "consumed" || historical.ExecutionStatus != "unknown" ||
		historical.AttemptStatus != "unknown" || historical.ReceiptID != "" {
		t.Fatalf("reopened ambiguous operation = %+v; want retained UNKNOWN without duplicate create", historical)
	}
	if other := states[comparator.id]; other.AuthorizationStatus != "approved" || other.ExecutionStatus != "pending" || other.ReceiptID != "" {
		t.Fatalf("reopened unrelated operation = %+v; want unchanged current approval", other)
	}
	if next := states[reserved.OperationID]; next.AuthorizationStatus != "pending" || next.ExecutionStatus != "draft" || next.ReceiptID != "" {
		t.Fatalf("reopened corrected successor = %+v; want unapproved local draft", next)
	}
	if verification, err := reopened.ledger.VerifyExecutionReceiptChain(ctx); err != nil || !verification.Verified || verification.ApprovalsChecked != 3 {
		t.Fatalf("reopened history = %+v, %v; want three retained exact approvals", verification, err)
	}
	reconciler, err := execution.NewSyntheticUnknownDraftReconcilerForIntegrationTest(
		reopened.ledger, unknown.id, lost.ProviderInvoiceJSON)
	if err != nil {
		t.Fatalf("construct exact read-only UNKNOWN reconciler after product reopen: %v", err)
	}
	status, err := reconciler.ReconcileUnknownPayPalDraft(ctx, unknown.id)
	searchCalls, readbackCalls := reconciler.ReconciliationCalls()
	if err != nil || status != execution.PayPalDraftReconciliationVerified || searchCalls != 1 || readbackCalls != 1 || lost.CreateCalls != 1 {
		t.Fatalf("reopened UNKNOWN reconciliation = %q, %v; search/readback/prior create %d/%d/%d; want one read each and no new create",
			status, err, searchCalls, readbackCalls, lost.CreateCalls)
	}
	if _, err := reconciler.ReconcileUnknownPayPalDraft(ctx, unknown.id); !errors.Is(err, execution.ErrDraftNotReady) {
		t.Fatalf("verified UNKNOWN reconciliation replay = %v; want terminal denial", err)
	}
	if afterSearch, afterReadback := reconciler.ReconciliationCalls(); afterSearch != 1 || afterReadback != 1 {
		t.Fatalf("terminal replay made extra provider reads: search/readback %d/%d", afterSearch, afterReadback)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("close reopened runtime: %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher connector: %v", err)
	}
}
