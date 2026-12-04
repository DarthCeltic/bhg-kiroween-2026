package execution

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"
)

// TestP0Recovery006ConcurrentDispatchUsesDistinctSQLiteConnections exercises
// two independent dispatch callers while SQLite holds the first caller's
// write transaction open. It verifies the second caller obtains another
// database/sql connection, then confirms the one-use approval still admits
// only one synthetic transport call.
func TestP0Recovery006ConcurrentDispatchUsesDistinctSQLiteConnections(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	ledger.db.SetMaxOpenConns(4)
	creators := []*recordingDraftCreator{
		{ledger: ledger, expectedPayload: reserved.Payload},
		{ledger: ledger, expectedPayload: reserved.Payload},
	}

	commitEntered := make(chan struct{})
	releaseCommit := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseCommit) }) }
	defer release()

	firstResult := make(chan error, 1)
	go func() {
		_, err := ledger.dispatchDraftUsingCommit(context.Background(), creators[0], approval.ApprovalID, approval.Nonce,
			"paypal-sandbox:synthetic-merchant", func(tx *sql.Tx) error {
				close(commitEntered)
				<-releaseCommit
				return tx.Commit()
			})
		firstResult <- err
	}()

	select {
	case <-commitEntered:
	case <-time.After(5 * time.Second):
		release()
		<-firstResult
		t.Fatal("first synthetic dispatch did not reach its held transaction")
	}

	secondStarted := make(chan struct{})
	secondResult := make(chan error, 1)
	go func() {
		close(secondStarted)
		_, err := ledger.dispatchDraft(context.Background(), creators[1], approval.ApprovalID, approval.Nonce,
			"paypal-sandbox:synthetic-merchant")
		secondResult <- err
	}()
	<-secondStarted

	// The first transaction remains checked out while the second contender
	// begins its transaction. Two simultaneously in-use pool connections prove
	// this is not a single-connection serialization artifact.
	deadline := time.Now().Add(5 * time.Second)
	for ledger.db.Stats().InUse < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if inUse := ledger.db.Stats().InUse; inUse < 2 {
		release()
		<-firstResult
		<-secondResult
		t.Fatalf("concurrent dispatches used %d database connections, want two distinct checked-out connections", inUse)
	}

	release()
	firstErr := <-firstResult
	secondErr := <-secondResult
	if firstErr != nil {
		t.Fatalf("first dispatch error = %v, want success", firstErr)
	}
	if !errors.Is(secondErr, ErrApprovalRejected) {
		t.Fatalf("second dispatch error = %v, want one-use approval rejection", secondErr)
	}
	if creators[0].calls != 1 || creators[1].calls != 0 {
		t.Fatalf("synthetic create calls = %d/%d, want exactly one call by the winning client", creators[0].calls, creators[1].calls)
	}

	var decisions, attempts, consumptions int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM dispatch_decisions WHERE operation_id=?`, reserved.OperationID).Scan(&decisions); err != nil {
		t.Fatalf("count concurrent dispatch decisions: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count concurrent dispatch attempts: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, approval.ApprovalID).Scan(&consumptions); err != nil {
		t.Fatalf("count concurrent approval consumptions: %v", err)
	}
	if decisions != 1 || attempts != 1 || consumptions != 1 {
		t.Fatalf("concurrent decisions/attempts/consumptions = %d/%d/%d, want 1/1/1", decisions, attempts, consumptions)
	}
}
