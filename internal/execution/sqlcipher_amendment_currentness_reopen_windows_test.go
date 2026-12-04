//go:build windows && cgo && bhg_sqlcipher

package execution

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestSQLCipherAcceptedAmendmentRetainsStaleApprovalAndUnapprovedSuccessorAfterReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	databasePath := filepath.Join(root, "ledger", "amendment-currentness.sqlcipher")
	markerRoot := filepath.Join(root, "markers")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create isolated marker root: %v", err)
	}
	key := bytes.Repeat([]byte{0x59}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	ledger, connector := openSQLCipherLedgerForTest(t, databasePath, markerRoot, key, false)
	if version := sqlCipherVersionForExecutionTest(t, ledger.db); !strings.HasPrefix(version, requiredExecutionTestCipherVersion) {
		t.Fatalf("SQLCipher version = %q, want pinned %s", version, requiredExecutionTestCipherVersion)
	}
	if _, err := ledger.db.ExecContext(ctx, `INSERT INTO policies(policy_id, version, canonical_json, sha256, recorded_at)
		VALUES ('policy_draft_test', 1, '{}', ?, ?)`, strings.Repeat("c", 64), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("insert synthetic draft policy: %v", err)
	}

	baselineSource, baselineAssertion := sqlCipherSyntheticSourceAssertion(
		"src_cipher_amendment_baseline", "project_cipher_amendment", "agreement_cipher_amendment",
		"Synthetic agreement states an hourly rate of 150 USD per hour.",
		"ast_cipher_amendment_baseline", 1, "", "150 USD per hour",
	)
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, baselineSource, []SyntheticSessionAssertion{baselineAssertion}, "extracted", true); err != nil {
		t.Fatalf("import accepted synthetic baseline: %v", err)
	}
	oldDraft, oldApproval := reserveApprovedSQLCipherDraftForEvidence(t, ledger, baselineAssertion)
	if readiness, err := ledger.ReadExactActionApprovalReadiness(ctx, oldDraft.OperationID); err != nil ||
		readiness.Status != "current" || !readiness.Current || readiness.ApprovalID != oldApproval.ApprovalID {
		t.Fatalf("baseline approval before amendment = %+v, %v; want exact current action", readiness, err)
	}
	oldActionProof, err := syntheticDraftOwnerProof(ctx, ledger, oldDraft.OperationID)
	if err != nil {
		t.Fatalf("prepare test-only old-action proof for reuse denial: %v", err)
	}

	amendedSource, successorAssertion := sqlCipherSyntheticSourceAssertion(
		"src_cipher_amendment_successor", baselineSource.ProjectID, baselineSource.AgreementID,
		"Synthetic amendment changes the hourly rate to 175 USD per hour.",
		"ast_cipher_amendment_successor", 2, baselineAssertion.AssertionID, "175 USD per hour",
	)
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, amendedSource, []SyntheticSessionAssertion{successorAssertion}, "extracted", true); err != nil {
		t.Fatalf("commit accepted synthetic amendment and successor assertion: %v", err)
	}
	assertStaleDraftApprovalRevoked(t, ledger, oldDraft.OperationID, oldApproval.ApprovalID, "supersession")
	input := testDraftInput()
	input.OperationID, err = newExecutionID("op")
	if err != nil {
		t.Fatalf("create corrected synthetic operation ID: %v", err)
	}
	input.Memo = "Corrected synthetic BHG sandbox invoice"
	input.Items[0].UnitAmountMinor = 17500
	successorDraft, err := ledger.reserveDraft(ctx, draftReservation{
		Input: input, AccountIdentity: oldDraft.AccountIdentity, PolicyID: oldDraft.PolicyID, PolicyVersion: oldDraft.PolicyVersion,
		Evidence:               []assertionVersion{{AssertionID: successorAssertion.AssertionID, Version: successorAssertion.Version}},
		SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve corrected draft against accepted successor: %v", err)
	}
	if successorDraft.EvidenceSHA256 == oldDraft.EvidenceSHA256 || successorDraft.PayloadSHA256 == oldDraft.PayloadSHA256 {
		t.Fatal("corrected successor reused the old evidence or payload digest")
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close SQLCipher ledger after accepted amendment: %v", err)
	}
	assertSQLCipherConnectorClosed(t, connector)

	reopened, reopenedConnector := openSQLCipherLedgerForTest(t, databasePath, markerRoot, key, true)
	defer func() {
		if err := reopened.Close(); err != nil {
			t.Errorf("close reopened SQLCipher ledger: %v", err)
		}
		assertSQLCipherConnectorClosed(t, reopenedConnector)
	}()
	if version := sqlCipherVersionForExecutionTest(t, reopened.db); !strings.HasPrefix(version, requiredExecutionTestCipherVersion) {
		t.Fatalf("reopened SQLCipher version = %q, want pinned %s", version, requiredExecutionTestCipherVersion)
	}
	tx, err := reopened.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("begin reopened corrected-evidence read: %v", err)
	}
	bindings, bindingErr := loadCurrentEvidence(ctx, tx, successorDraft.OperationID)
	if err := tx.Rollback(); err != nil {
		t.Fatalf("end reopened corrected-evidence read: %v", err)
	}
	if bindingErr != nil || len(bindings) != 1 || bindings[0].AssertionID != successorAssertion.AssertionID ||
		bindings[0].Version != successorAssertion.Version || bindings[0].SourceID != amendedSource.SourceID ||
		bindings[0].SourceSHA != amendedSource.SHA256 {
		t.Fatalf("reopened corrected evidence = %+v, %v; want exact accepted successor source and digest", bindings, bindingErr)
	}
	assertStaleDraftApprovalRevoked(t, reopened, oldDraft.OperationID, oldApproval.ApprovalID, "supersession")
	stale, err := reopened.ReadExactActionApprovalReadiness(ctx, oldDraft.OperationID)
	if err != nil || stale.Status != "stale" || stale.Current || stale.ProviderWritesEnabled ||
		stale.ApprovalID != oldApproval.ApprovalID || len(stale.Blockers) != 1 ||
		!strings.Contains(strings.ToLower(stale.Blockers[0]), "superseded") {
		t.Fatalf("reopened old approval = %+v, %v; want reviewable stale-source denial", stale, err)
	}
	missing, err := reopened.ReadExactActionApprovalReadiness(ctx, successorDraft.OperationID)
	if err != nil || missing.Status != "missing" || missing.Current || missing.OwnerProofVerified ||
		missing.ApprovalID != "" || !missing.ReadOnly || missing.ProviderWritesEnabled || len(missing.Blockers) != 1 {
		t.Fatalf("reopened corrected successor = %+v, %v; want missing exact-action approval", missing, err)
	}
	assertOperationAuthorizationState(t, reopened, successorDraft.OperationID, "pending", "draft")
	if _, err := reopened.approveDraftWithVerifiedOwnerAction(ctx, successorDraft.OperationID,
		time.Now().UTC().Add(5*time.Minute), oldActionProof, syntheticDraftApprovalBindingValidator); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("old operation proof reused for corrected successor = %v; want exact-action denial", err)
	}
	if afterReuse, err := reopened.ReadExactActionApprovalReadiness(ctx, successorDraft.OperationID); err != nil || afterReuse.Status != "missing" {
		t.Fatalf("corrected successor after old-proof reuse = %+v, %v; want still unapproved", afterReuse, err)
	}

	creator := &recordingDraftCreator{ledger: reopened, expectedPayload: successorDraft.Payload}
	if _, err := reopened.dispatchDraft(ctx, creator, oldApproval.ApprovalID, oldApproval.Nonce, oldDraft.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("old approval dispatch after amendment/reopen = %v; want rejection before fake provider", err)
	}
	if creator.calls != 0 || creator.readbackCalls != 0 {
		t.Fatalf("fake provider before fresh action = create %d/readback %d; want 0/0", creator.calls, creator.readbackCalls)
	}

	freshProof, err := syntheticDraftOwnerProof(ctx, reopened, successorDraft.OperationID)
	if err != nil {
		t.Fatalf("prepare fresh test-only corrected-action proof: %v", err)
	}
	freshApproval, err := reopened.approveDraftWithVerifiedOwnerAction(ctx, successorDraft.OperationID,
		time.Now().UTC().Add(5*time.Minute), freshProof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("approve corrected successor with fresh exact owner action: %v", err)
	}
	current, err := reopened.ReadExactActionApprovalReadiness(ctx, successorDraft.OperationID)
	if err != nil || current.Status != "current" || !current.Current || !current.OwnerProofVerified ||
		current.ApprovalID != freshApproval.ApprovalID || current.ProviderWritesEnabled {
		t.Fatalf("corrected successor after fresh exact action = %+v, %v; want current approval but closed provider writes", current, err)
	}
	if _, err := reopened.dispatchDraft(ctx, creator, freshApproval.ApprovalID, freshApproval.Nonce, successorDraft.AccountIdentity); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("corrected successor dispatch with non-owner gates closed = %v; want fail-closed denial", err)
	}
	if creator.calls != 0 || creator.readbackCalls != 0 {
		t.Fatalf("fake provider after fresh action = create %d/readback %d; want 0/0", creator.calls, creator.readbackCalls)
	}
	assertStaleDraftApprovalRevoked(t, reopened, oldDraft.OperationID, oldApproval.ApprovalID, "supersession")
	verification, err := reopened.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 2 || verification.ReceiptsChecked != 0 ||
		verification.TerminalAttemptsWithoutReceipts != 0 {
		t.Fatalf("reopened amendment/currentness history = %+v, %v; want two distinct approvals, no provider receipt", verification, err)
	}
}
