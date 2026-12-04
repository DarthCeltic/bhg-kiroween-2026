package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRetractedExactAssertionApprovalStaysStaleAndClearsGateAfterLedgerReopen(t *testing.T) {
	ctx := context.Background()
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	ledgerPath := ledger.path
	gate := DispatchGate{Code: gateExactActionApproved}
	if !ledger.ApplyExactActionApprovalGate(ctx, reserved.OperationID, time.Now().UTC(), &gate) ||
		gate.Status != "qualified" || len(gate.Evidence) != 1 ||
		gate.Evidence[0].ReceiptID != approval.ApprovalID || gate.EvidenceSHA256 == "" {
		t.Fatalf("initial exact-action gate = %#v; want qualified approval receipt", gate)
	}
	retainedGate := gate
	retainedGate.Evidence = append([]DispatchGateEvidence(nil), gate.Evidence...)
	before, err := ledger.ReadExactActionApprovalReadiness(ctx, reserved.OperationID)
	if err != nil || before.Status != "current" || !before.Current || before.ApprovalID != approval.ApprovalID {
		t.Fatalf("initial exact approval readiness = %+v, %v; want current", before, err)
	}

	const sourceText = "Synthetic agreement evidence supports the draft."
	sourceDigest := sha256.Sum256([]byte(sourceText))
	retraction := SyntheticAssertionRetractionIntent{
		AssertionID: "ast_synthetic", Version: 1,
		SourceID: "src_synthetic", SourceSHA256: hex.EncodeToString(sourceDigest[:]),
	}
	result, err := ledger.RecordSyntheticAssertionRetractionIntent(ctx, retraction)
	if err != nil || !result.Tracked || len(result.InvalidatedOperationIDs) != 1 ||
		result.InvalidatedOperationIDs[0] != reserved.OperationID ||
		len(result.InvalidatedApprovalIDs) != 1 || result.InvalidatedApprovalIDs[0] != approval.ApprovalID {
		t.Fatalf("exact confirmed assertion retraction = %+v, %v; want one dependent approval invalidated", result, err)
	}
	assertRetractedApprovalClosed(t, ledger, reserved, approval, &gate)
	if err := ledger.Close(); err != nil {
		t.Fatalf("close ledger after exact retraction: %v", err)
	}

	reopened, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("reopen ledger after exact retraction: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	assertRetractedApprovalClosed(t, reopened, reserved, approval, &retainedGate)
	var retractionEvents, invalidationEvents, attempts int
	if err := reopened.db.QueryRowContext(ctx, `SELECT count(*) FROM history_events WHERE event_kind=? AND entity_id=?`,
		assertionRetractionEventKind, assertionRetractionEntityID(retraction.AssertionID, retraction.Version)).Scan(&retractionEvents); err != nil {
		t.Fatalf("count retained retraction history: %v", err)
	}
	if err := reopened.db.QueryRowContext(ctx, `SELECT count(*) FROM history_events WHERE event_kind=? AND entity_id=?`,
		"approval.invalidated_stale_evidence.assertion_retracted", approval.ApprovalID).Scan(&invalidationEvents); err != nil {
		t.Fatalf("count retained approval invalidation history: %v", err)
	}
	if err := reopened.db.QueryRowContext(ctx, `SELECT count(*) FROM execution_attempts WHERE operation_id=?`,
		reserved.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count execution attempts after stale dispatch denial: %v", err)
	}
	if retractionEvents != 1 || invalidationEvents != 1 || attempts != 0 {
		t.Fatalf("retained retraction/invalidation/attempts = %d/%d/%d, want 1/1/0", retractionEvents, invalidationEvents, attempts)
	}
	verification, err := reopened.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 1 || verification.ReceiptsChecked != 0 {
		t.Fatalf("reopened exact retraction history = %+v, %v; want one approval and no provider receipt", verification, err)
	}
}

func assertRetractedApprovalClosed(t *testing.T, ledger *Ledger, reserved reservedDraft, approval draftApproval, gate *DispatchGate) {
	t.Helper()
	ctx := context.Background()
	readiness, err := ledger.ReadExactActionApprovalReadiness(ctx, reserved.OperationID)
	if err != nil || readiness.Status != "stale" || readiness.Current ||
		readiness.ApprovalID != approval.ApprovalID || !readiness.OwnerProofVerified ||
		!readiness.ReadOnly || readiness.ProviderWritesEnabled || len(readiness.Blockers) != 1 ||
		!strings.Contains(strings.ToLower(readiness.Blockers[0]), "retract") {
		t.Fatalf("readiness after exact retraction = %+v, %v; want reviewable retraction blocker", readiness, err)
	}
	if ledger.ApplyExactActionApprovalGate(ctx, reserved.OperationID, time.Now().UTC(), gate) ||
		gate.Status != "not_qualified" || gate.EvidenceSHA256 != "" || gate.CheckedAt != nil ||
		len(gate.Evidence) != 0 || !strings.Contains(strings.ToLower(gate.Reason), "retract") {
		t.Fatalf("re-evaluated exact-action gate after retraction = %#v; want cleared evidence and blocker", gate)
	}
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(ctx, creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatch retracted approval = %v; want denial before fake adapter entry", err)
	}
	if creator.calls != 0 || creator.searchCalls != 0 || creator.readbackCalls != 0 {
		t.Fatalf("fake adapter create/search/readback after retraction = %d/%d/%d, want 0/0/0", creator.calls, creator.searchCalls, creator.readbackCalls)
	}
}
