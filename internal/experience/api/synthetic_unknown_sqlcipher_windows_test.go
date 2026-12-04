//go:build windows && cgo && bhg_sqlcipher && bhg_synthetic_integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// TestSQLCipherSyntheticUnknownDraftRecoveryAndAmendmentRejection composes the
// synthetic source-to-draft APIs with the encrypted execution ledger. One fake
// create is recorded as UNKNOWN, the handler and ledger are closed, and a new
// handler reconciles the exact operation using read-only fake search/readback.
// A second close/reopen proves replay of the verified reconciliation is denied
// before another read.
// A deliberately mismatched fake readback whose mismatch record cannot be
// persisted must remain UNKNOWN; after removing that injected storage failure,
// exact readback may recover the same operation. A separately amended
// approval is rejected before fake-adapter entry and remains stale after ledger
// reopen. This is candidate evidence only: it does not qualify a Sandbox
// account, product storage, an installed service, or provider dispatch.
func TestSQLCipherSyntheticUnknownDraftRecoveryAndAmendmentRejection(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	databaseDirectory := filepath.Join(root, "ledger")
	markerRoot := filepath.Join(root, "markers")
	if err := os.MkdirAll(databaseDirectory, 0o700); err != nil {
		t.Fatalf("create ledger directory: %v", err)
	}
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create marker directory: %v", err)
	}
	databasePath := filepath.Join(databaseDirectory, "execution.db")
	key := bytes.Repeat([]byte{0x5d}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	firstLedger := openSyntheticSQLCipherExecutionLedger(t, databasePath, markerRoot, key, false)
	firstStore := evidence.NewStore()
	firstHandler := newSyntheticSourceToResultHandler(firstStore, firstLedger)
	firstCloseable, ok := firstHandler.(*closeableHandler)
	if !ok || firstCloseable.api == nil {
		t.Fatalf("first synthetic handler type = %T; want closeable handler", firstHandler)
	}
	firstOpen := true
	t.Cleanup(func() {
		if firstOpen {
			firstCloseable.Close()
			_ = firstLedger.Close()
		}
	})
	if _, ok := firstCloseable.api.paypalIdentity.(*syntheticSourceToResultIdentity); !ok {
		t.Fatalf("first PayPal test adapter = %T; want synthetic identity", firstCloseable.api.paypalIdentity)
	}

	const projectID = "project-sqlcipher-unknown"
	const agreementID = "agreement-sqlcipher-unknown"
	initial := createProofClassifiedSyntheticSource(t, firstHandler, "synthetic-sqlcipher-agreement.txt",
		"Synthetic agreement. Rate is USD 75.25 per hour.", projectID, agreementID,
		"Rate is USD 75.25 per hour.", "Hourly rate", "USD 75.25 per hour", "")
	unknownDraft, _, _, unknownApproval, unknownNonce := reserveAndApproveProofClassifiedDraft(
		t, firstHandler, initial.assertion, "2026-11-06", "75.25", 1)
	staleDraft, _, _, staleApproval, staleNonce := reserveAndApproveProofClassifiedDraft(
		t, firstHandler, initial.assertion, "2026-11-07", "75.25", 2)

	fixture, err := execution.FailApprovedSyntheticDraftAfterCreateForIntegrationTest(
		ctx, firstLedger, unknownDraft.OperationID, unknownApproval.ApprovalID, unknownNonce, true)
	if err != nil || fixture.OperationID != unknownDraft.OperationID || fixture.CreateCalls != 1 ||
		fixture.ReadbackCalls != 0 || len(fixture.ProviderInvoiceJSON) == 0 {
		t.Fatalf("one fake create with lost response = %+v, %v; want one create, zero readbacks, and a retained synthetic invoice", fixture, err)
	}
	assertSQLCipherUnknownActivity(t, firstLedger, unknownDraft.OperationID)

	const successorQuote = "Revised rate is USD 80.00 per hour effective 2026-11-01."
	successor := createProofClassifiedSyntheticSource(t, firstHandler, "synthetic-sqlcipher-amendment.txt",
		"Synthetic amended agreement. "+successorQuote, projectID, agreementID,
		successorQuote, "Hourly rate", "USD 80.00 per hour", initial.assertion.ID)
	if _, err := firstStore.DeclareSourcePredecessor(successor.source.ID, initial.source.ID); err != nil {
		t.Fatalf("declare exact amended source predecessor: %v", err)
	}
	createCalls, readbackCalls, staleErr := execution.AttemptApprovedSyntheticDraftWithCountedFakeAdapterForIntegrationTest(
		ctx, firstLedger, staleDraft.OperationID, staleApproval.ApprovalID, staleNonce, true)
	if !errors.Is(staleErr, execution.ErrApprovalRejected) || createCalls != 0 || readbackCalls != 0 {
		t.Fatalf("stale pre-restart approval entered fake adapter: create=%d readback=%d err=%v; want rejection before entry",
			createCalls, readbackCalls, staleErr)
	}
	assertSQLCipherUnknownActivity(t, firstLedger, unknownDraft.OperationID)

	firstCloseable.Close()
	if err := firstLedger.Close(); err != nil {
		t.Fatalf("close initial SQLCipher execution ledger: %v", err)
	}
	firstOpen = false
	protectedBytes, err := os.ReadFile(databasePath)
	if err != nil {
		t.Fatalf("read closed SQLCipher ledger: %v", err)
	}
	if bytes.HasPrefix(protectedBytes, []byte("SQLite format 3\x00")) {
		t.Fatal("execution ledger has a plaintext SQLite header; want the SQLCipher candidate")
	}

	reopenedLedger := openSyntheticSQLCipherExecutionLedger(t, databasePath, markerRoot, key, true)
	reopenedHandler := newSyntheticSourceToResultHandler(evidence.NewStore(), reopenedLedger)
	reopenedCloseable, ok := reopenedHandler.(*closeableHandler)
	if !ok || reopenedCloseable.api == nil {
		t.Fatalf("reopened synthetic handler type = %T; want closeable handler", reopenedHandler)
	}
	reopenedOpen := true
	t.Cleanup(func() {
		if reopenedOpen {
			reopenedCloseable.Close()
			_ = reopenedLedger.Close()
		}
	})
	reopenedIdentity, ok := reopenedCloseable.api.paypalIdentity.(*syntheticSourceToResultIdentity)
	if !ok {
		t.Fatalf("reopened PayPal test adapter = %T; want synthetic identity", reopenedCloseable.api.paypalIdentity)
	}
	assertSQLCipherUnknownActivity(t, reopenedLedger, unknownDraft.OperationID)

	staleReadiness, err := reopenedLedger.ReadExactActionApprovalReadiness(ctx, staleDraft.OperationID)
	if err != nil || staleReadiness.Current || staleReadiness.Status == "current" || staleReadiness.ApprovalID != staleApproval.ApprovalID ||
		len(staleReadiness.Blockers) == 0 {
		t.Fatalf("amended approval readiness after SQLCipher reopen = %+v, %v; want same approval explicitly stale with blockers",
			staleReadiness, err)
	}

	var mismatchedInvoice map[string]any
	if err := json.Unmarshal(fixture.ProviderInvoiceJSON, &mismatchedInvoice); err != nil {
		t.Fatalf("decode retained synthetic provider fixture: %v", err)
	}
	amount, ok := mismatchedInvoice["amount"].(map[string]any)
	if !ok {
		t.Fatalf("synthetic invoice amount field has type %T; want object", mismatchedInvoice["amount"])
	}
	amount["value"] = "999.99"
	mismatchedFixture, err := json.Marshal(mismatchedInvoice)
	if err != nil {
		t.Fatalf("encode deliberately mismatched synthetic readback: %v", err)
	}
	if err := setSQLCipherSyntheticReadbackInsertFailure(databasePath, key, true); err != nil {
		t.Fatalf("inject temporary readback-recording failure: %v", err)
	}
	mismatchedReconciler, err := execution.NewSyntheticUnknownDraftReconcilerForIntegrationTest(
		reopenedLedger, unknownDraft.OperationID, mismatchedFixture)
	if err != nil {
		t.Fatalf("construct mismatched read-only reconciler: %v", err)
	}
	reopenedCloseable.api.paypalIdentity = &syntheticUnknownRecoveryIdentity{
		syntheticSourceToResultIdentity: reopenedIdentity,
		reconciler:                      mismatchedReconciler,
	}
	reconcilePath := "/api/v1/execution/operations/" + unknownDraft.OperationID + "/reconcile"
	mismatchResponse := apiJSON(t, reopenedHandler, http.MethodPost, reconcilePath, `{"confirm":true}`)
	var mismatchResult executionReconciliationResponse
	if mismatchResponse.Code != http.StatusOK || json.Unmarshal(mismatchResponse.Body.Bytes(), &mismatchResult) != nil ||
		mismatchResult.OperationID != unknownDraft.OperationID || mismatchResult.Status != execution.PayPalDraftReconciliationUnknown ||
		!mismatchResult.ReadOnly || mismatchResult.ProviderStateChangeAttempted {
		t.Fatalf("mismatched, unrecordable readback = %d %+v %s; want read-only UNKNOWN for the same operation",
			mismatchResponse.Code, mismatchResult, mismatchResponse.Body.String())
	}
	if searchCalls, readCalls := mismatchedReconciler.ReconciliationCalls(); searchCalls != 1 || readCalls != 1 || fixture.CreateCalls != 1 {
		t.Fatalf("fake calls after unrecordable mismatch = create %d search %d readback %d; want one prior create and one read-only search/readback",
			fixture.CreateCalls, searchCalls, readCalls)
	}
	assertSQLCipherUnknownActivity(t, reopenedLedger, unknownDraft.OperationID)
	if err := setSQLCipherSyntheticReadbackInsertFailure(databasePath, key, false); err != nil {
		t.Fatalf("remove temporary readback-recording failure: %v", err)
	}

	exactReconciler, err := execution.NewSyntheticUnknownDraftReconcilerForIntegrationTest(
		reopenedLedger, unknownDraft.OperationID, fixture.ProviderInvoiceJSON)
	if err != nil {
		t.Fatalf("construct exact read-only reconciler after UNKNOWN mismatch: %v", err)
	}
	reopenedCloseable.api.paypalIdentity = &syntheticUnknownRecoveryIdentity{
		syntheticSourceToResultIdentity: reopenedIdentity,
		reconciler:                      exactReconciler,
	}
	exactResponse := apiJSON(t, reopenedHandler, http.MethodPost, reconcilePath, `{"confirm":true}`)
	var exactResult executionReconciliationResponse
	if exactResponse.Code != http.StatusOK || json.Unmarshal(exactResponse.Body.Bytes(), &exactResult) != nil ||
		exactResult.OperationID != unknownDraft.OperationID || exactResult.Status != execution.PayPalDraftReconciliationVerified ||
		!exactResult.ReadOnly || exactResult.ProviderStateChangeAttempted {
		t.Fatalf("exact post-restart reconciliation = %d %+v %s; want read-only verification of the same operation",
			exactResponse.Code, exactResult, exactResponse.Body.String())
	}
	if searchCalls, readCalls := exactReconciler.ReconciliationCalls(); searchCalls != 1 || readCalls != 1 || fixture.CreateCalls != 1 {
		t.Fatalf("fake calls after exact recovery = create %d search %d readback %d; want 1/1/1",
			fixture.CreateCalls, searchCalls, readCalls)
	}
	activity, err := reopenedLedger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("list ledger operations after exact recovery: %v", err)
	}
	unknownActivity := findSyntheticOperationActivity(t, activity, unknownDraft.OperationID)
	if unknownActivity.ExecutionStatus != "verified" || unknownActivity.AttemptStatus != "verified" || unknownActivity.ReceiptID == "" {
		t.Fatalf("same operation after SQLCipher recovery = %+v; want one verified result receipt", unknownActivity)
	}
	if _, err := reopenedLedger.VerifyExecutionReceiptChain(ctx); err != nil {
		t.Fatalf("verify SQLCipher receipt chain after reconciliation: %v", err)
	}
	reopenedCloseable.Close()
	if err := reopenedLedger.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher execution ledger: %v", err)
	}
	reopenedOpen = false

	// Verify the terminal boundary from a fresh ledger and API handler too. The
	// synthetic reconciler uses only local ledger reads and fixed fake invoice
	// data; replay must stop before its search/readback methods are invoked.
	replayLedger := openSyntheticSQLCipherExecutionLedger(t, databasePath, markerRoot, key, true)
	replayLedgerOpen := true
	t.Cleanup(func() {
		if replayLedgerOpen {
			_ = replayLedger.Close()
		}
	})
	replayHandler := newSyntheticSourceToResultHandler(evidence.NewStore(), replayLedger)
	replayCloseable, ok := replayHandler.(*closeableHandler)
	if !ok || replayCloseable.api == nil {
		t.Fatalf("replay API handler type = %T; want closeable handler", replayHandler)
	}
	replayHandlerOpen := true
	t.Cleanup(func() {
		if replayHandlerOpen {
			replayCloseable.Close()
		}
	})
	replayIdentity, ok := replayCloseable.api.paypalIdentity.(*syntheticSourceToResultIdentity)
	if !ok {
		t.Fatalf("replay PayPal identity type = %T; want synthetic identity", replayCloseable.api.paypalIdentity)
	}
	replayReconciler, err := execution.NewSyntheticVerifiedDraftReplayReconcilerForIntegrationTest(
		replayLedger, unknownDraft.OperationID, fixture.ProviderInvoiceJSON)
	if err != nil {
		t.Fatalf("construct reconciler bound to the verified operation: %v", err)
	}
	replayCloseable.api.paypalIdentity = &syntheticUnknownRecoveryIdentity{
		syntheticSourceToResultIdentity: replayIdentity,
		reconciler:                      replayReconciler,
	}
	replayResponse := apiJSON(t, replayHandler, http.MethodPost, reconcilePath, `{"confirm":true}`)
	if replayResponse.Code != http.StatusConflict {
		t.Fatalf("post-restart replay of verified reconciliation = %d %s; want 409 before another provider read",
			replayResponse.Code, replayResponse.Body.String())
	}
	if searchCalls, readCalls := replayReconciler.ReconciliationCalls(); searchCalls != 0 || readCalls != 0 || fixture.CreateCalls != 1 {
		t.Fatalf("fake calls after post-restart replay = create %d search %d readback %d; want unchanged 1/0/0",
			fixture.CreateCalls, searchCalls, readCalls)
	}
	replayActivity, err := replayLedger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("list activity after post-restart replay: %v", err)
	}
	replayResult := findSyntheticOperationActivity(t, replayActivity, unknownDraft.OperationID)
	if len(replayActivity) != 2 || replayResult.ExecutionStatus != "verified" || replayResult.AttemptStatus != "verified" ||
		replayResult.ReceiptID != unknownActivity.ReceiptID {
		t.Fatalf("operation after post-restart replay = %+v with %d activity rows; want the same verified receipt and no duplicate",
			replayResult, len(replayActivity))
	}
	if verified, err := replayLedger.VerifyExecutionReceiptChain(ctx); err != nil || !verified.Verified ||
		verified.ReceiptsChecked != 1 {
		t.Fatalf("verify SQLCipher receipt chain after post-restart replay = %+v, %v; want one unchanged receipt",
			verified, err)
	}
	replayCloseable.Close()
	replayHandlerOpen = false
	if err := replayLedger.Close(); err != nil {
		t.Fatalf("close replay SQLCipher ledger: %v", err)
	}
	replayLedgerOpen = false
}

func openSyntheticSQLCipherExecutionLedger(
	t *testing.T,
	databasePath, markerRoot string,
	key []byte,
	existing bool,
) *execution.Ledger {
	t.Helper()
	var (
		connector *sqlcipher.Connector
		err       error
	)
	if existing {
		connector, err = sqlcipher.OpenExistingConnector(databasePath, key)
	} else {
		connector, err = sqlcipher.NewConnector(databasePath, key)
	}
	if err != nil {
		t.Fatalf("create SQLCipher connector(existing=%t): %v", existing, err)
	}
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRootConnector(databasePath, markerRoot, connector)
	if err != nil {
		t.Fatalf("open SQLCipher execution ledger(existing=%t): %v", existing, err)
	}
	return ledger
}

func setSQLCipherSyntheticReadbackInsertFailure(databasePath string, key []byte, fail bool) error {
	connector, err := sqlcipher.OpenExistingConnector(databasePath, key)
	if err != nil {
		return err
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	defer func() {
		_ = database.Close()
		_ = connector.Close()
	}()
	const triggerName = "synthetic_fail_readback_observation"
	statement := "DROP TRIGGER IF EXISTS " + triggerName
	if fail {
		statement = `CREATE TRIGGER ` + triggerName + ` BEFORE INSERT ON provider_observations
			WHEN NEW.observation_kind='readback'
			BEGIN SELECT RAISE(ABORT, 'synthetic readback persistence failure'); END`
	}
	_, err = database.ExecContext(context.Background(), statement)
	return err
}

func assertSQLCipherUnknownActivity(t *testing.T, ledger *execution.Ledger, operationID string) {
	t.Helper()
	activity, err := ledger.ListOperationActivity(context.Background(), execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("list operation activity(%s): %v", operationID, err)
	}
	operation := findSyntheticOperationActivity(t, activity, operationID)
	if operation.ExecutionStatus != "unknown" || operation.AttemptStatus != "unknown" ||
		operation.AuthorizationStatus != "consumed" || operation.ReceiptID != "" {
		t.Fatalf("operation after uncertain create/reconciliation = %+v; want consumed UNKNOWN without a receipt", operation)
	}
	if len(activity) != 2 {
		t.Fatalf("operation activity entries = %d; want only the one UNKNOWN draft and one amended dependent draft", len(activity))
	}
}
