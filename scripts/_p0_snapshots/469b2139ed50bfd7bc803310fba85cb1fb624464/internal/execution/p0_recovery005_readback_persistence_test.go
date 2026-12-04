package execution

import (
	"context"
	"errors"
	"testing"
)

func TestReadbackObservationStorageFailureRemainsUnknownAndDoesNotRetry(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	if _, err := ledger.db.Exec(`CREATE TRIGGER fail_synthetic_readback_observation BEFORE INSERT ON provider_observations
		WHEN NEW.observation_kind='readback' BEGIN SELECT RAISE(ABORT, 'synthetic readback observation storage failure'); END`); err != nil {
		t.Fatalf("create synthetic readback-observation failure trigger: %v", err)
	}
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce,
		"paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("dispatchDraft(readback-observation storage failure) error = %v, want ErrPayPalOutcomeUnknown", err)
	}
	if creator.calls != 1 || creator.readbackCalls != 1 {
		t.Fatalf("synthetic create/readback calls = %d/%d, want 1/1", creator.calls, creator.readbackCalls)
	}

	var attemptStatus, operationStatus string
	if err := ledger.db.QueryRow(`SELECT status FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attemptStatus); err != nil {
		t.Fatalf("read attempt after readback-observation storage failure: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT execution_status FROM operations WHERE operation_id=?`, reserved.OperationID).Scan(&operationStatus); err != nil {
		t.Fatalf("read operation after readback-observation storage failure: %v", err)
	}
	if attemptStatus != "unknown" || operationStatus != "unknown" {
		t.Fatalf("readback-observation storage failure state = %q/%q, want unknown/unknown", attemptStatus, operationStatus)
	}

	var createObservations, readbackObservations, attempts, consumptions, receipts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM provider_observations
		WHERE attempt_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?) AND observation_kind='create_response'`, reserved.OperationID).Scan(&createObservations); err != nil {
		t.Fatalf("count create-response observations: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM provider_observations
		WHERE attempt_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?) AND observation_kind='readback'`, reserved.OperationID).Scan(&readbackObservations); err != nil {
		t.Fatalf("count readback observations: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count execution attempts: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, approval.ApprovalID).Scan(&consumptions); err != nil {
		t.Fatalf("count approval consumptions: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM receipts WHERE attempt_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?)`, reserved.OperationID).Scan(&receipts); err != nil {
		t.Fatalf("count verified receipts: %v", err)
	}
	if createObservations != 1 || readbackObservations != 0 || attempts != 1 || consumptions != 1 || receipts != 0 {
		t.Fatalf("create/readback observations, attempts, consumptions, receipts = %d/%d/%d/%d/%d; want 1/0/1/1/0",
			createObservations, readbackObservations, attempts, consumptions, receipts)
	}

	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce,
		"paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatchDraft(replay after readback storage failure) error = %v, want ErrApprovalRejected", err)
	}
	if creator.calls != 1 || creator.readbackCalls != 1 {
		t.Fatalf("synthetic create/readback calls after replay = %d/%d, want unchanged 1/1", creator.calls, creator.readbackCalls)
	}
	verifyHistoryChain(t, ledger.db)
}
