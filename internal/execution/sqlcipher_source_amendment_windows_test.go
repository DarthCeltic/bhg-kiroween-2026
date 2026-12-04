//go:build windows && cgo && bhg_sqlcipher

package execution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

const requiredExecutionTestCipherVersion = "4.20.0"

func TestSQLCipherEvidenceSnapshotAndDraftLedgerShareCurrentStateAcrossAmendment(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	databaseDirectory := filepath.Join(root, "ledger")
	if err := os.MkdirAll(databaseDirectory, 0o700); err != nil {
		t.Fatalf("create isolated SQLCipher ledger directory: %v", err)
	}
	markerRoot := filepath.Join(root, "markers")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create isolated marker root: %v", err)
	}
	databasePath := filepath.Join(databaseDirectory, "synthetic-evidence-execution.sqlcipher")
	key := bytes.Repeat([]byte{0x58}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	ledger, connector := openSQLCipherLedgerForTest(t, databasePath, markerRoot, key, false)
	if cipherVersion := sqlCipherVersionForExecutionTest(t, ledger.db); !strings.HasPrefix(cipherVersion, requiredExecutionTestCipherVersion) {
		t.Fatalf("SQLCipher version = %q, want pinned %s", cipherVersion, requiredExecutionTestCipherVersion)
	}
	if _, err := ledger.db.ExecContext(ctx, `INSERT INTO policies(policy_id, version, canonical_json, sha256, recorded_at)
		VALUES ('policy_draft_test', 1, '{}', ?, ?)`, strings.Repeat("c", 64), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("insert synthetic draft policy: %v", err)
	}

	affectedSource, affectedAssertion := sqlCipherSyntheticSourceAssertion(
		"src_sqlcipher_affected", "project_sqlcipher", "agreement_sqlcipher",
		"Synthetic agreement states an hourly rate of 150 USD per hour.",
		"ast_sqlcipher_affected", 1, "", "150 USD per hour",
	)
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, affectedSource, []SyntheticSessionAssertion{affectedAssertion}, "extracted", true); err != nil {
		t.Fatalf("atomically copy exact source and accepted assertion into SQLCipher execution ledger: %v", err)
	}
	unrelatedSource, unrelatedAssertion := sqlCipherSyntheticSourceAssertion(
		"src_sqlcipher_unrelated", "project_sqlcipher_unrelated", "agreement_sqlcipher_unrelated",
		"Synthetic unrelated agreement states an hourly rate of 150 USD per hour.",
		"ast_sqlcipher_unrelated", 1, "", "150 USD per hour",
	)
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, unrelatedSource, []SyntheticSessionAssertion{unrelatedAssertion}, "extracted", true); err != nil {
		t.Fatalf("atomically copy unrelated source and assertion: %v", err)
	}
	sameProjectOtherAgreementSource, sameProjectOtherAgreementAssertion := sqlCipherSyntheticSourceAssertion(
		"src_sqlcipher_other_agreement", "project_sqlcipher", "agreement_sqlcipher_other",
		"Synthetic second agreement states an hourly rate of 150 USD per hour.",
		"ast_sqlcipher_other_agreement", 1, "", "150 USD per hour",
	)
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, sameProjectOtherAgreementSource, []SyntheticSessionAssertion{sameProjectOtherAgreementAssertion}, "extracted", true); err != nil {
		t.Fatalf("atomically copy same-project separate-agreement source and assertion: %v", err)
	}

	affectedDraft, affectedApproval := reserveApprovedSQLCipherDraftForEvidence(t, ledger, affectedAssertion)
	unrelatedDraft, unrelatedApproval := reserveApprovedSQLCipherDraftForEvidence(t, ledger, unrelatedAssertion)
	sameProjectDraft, sameProjectApproval := reserveApprovedSQLCipherDraftForEvidence(t, ledger, sameProjectOtherAgreementAssertion)
	for _, operationID := range []string{affectedDraft.OperationID, unrelatedDraft.OperationID, sameProjectDraft.OperationID} {
		readiness, err := ledger.ReadExactActionApprovalReadiness(ctx, operationID)
		if err != nil || readiness.Status != "current" || !readiness.Current {
			t.Fatalf("initial approval readiness %s = %+v, %v; want current", operationID, readiness, err)
		}
	}
	if _, err := ledger.VerifyExecutionReceiptChain(ctx); err != nil {
		t.Fatalf("verify source/assertion/operation history before restart: %v", err)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close SQLCipher-backed evidence/execution ledger: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopened, reopenedConnector := openSQLCipherLedgerForTest(t, databasePath, markerRoot, key, true)
	defer func() {
		if err := reopened.Close(); err != nil {
			t.Errorf("close reopened SQLCipher execution ledger: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()
	if cipherVersion := sqlCipherVersionForExecutionTest(t, reopened.db); !strings.HasPrefix(cipherVersion, requiredExecutionTestCipherVersion) {
		t.Fatalf("reopened SQLCipher version = %q, want pinned %s", cipherVersion, requiredExecutionTestCipherVersion)
	}
	for _, expected := range []struct {
		operationID string
		assertionID string
		sourceID    string
	}{
		{affectedDraft.OperationID, affectedAssertion.AssertionID, affectedSource.SourceID},
		{unrelatedDraft.OperationID, unrelatedAssertion.AssertionID, unrelatedSource.SourceID},
		{sameProjectDraft.OperationID, sameProjectOtherAgreementAssertion.AssertionID, sameProjectOtherAgreementSource.SourceID},
	} {
		tx, err := reopened.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			t.Fatalf("begin read-only evidence snapshot check for %s: %v", expected.operationID, err)
		}
		bindings, err := loadCurrentEvidence(ctx, tx, expected.operationID)
		if err != nil {
			_ = tx.Rollback()
			t.Fatalf("reopened operation %s current evidence = %v; want exact assertion/source snapshot", expected.operationID, err)
		}
		if err := tx.Rollback(); err != nil {
			t.Fatalf("finish read-only evidence snapshot check for %s: %v", expected.operationID, err)
		}
		if len(bindings) != 1 || bindings[0].AssertionID != expected.assertionID || bindings[0].SourceID != expected.sourceID {
			t.Fatalf("reopened operation %s evidence = %+v; want exact assertion/source snapshot", expected.operationID, bindings)
		}
		readiness, err := reopened.ReadExactActionApprovalReadiness(ctx, expected.operationID)
		if err != nil || readiness.Status != "current" || !readiness.Current {
			t.Fatalf("reopened approval readiness %s = %+v, %v; want current", expected.operationID, readiness, err)
		}
	}
	if _, err := reopened.VerifyExecutionReceiptChain(ctx); err != nil {
		t.Fatalf("verify source/assertion/operation history after restart: %v", err)
	}

	amendmentSource, amendmentAssertion := sqlCipherSyntheticSourceAssertion(
		"src_sqlcipher_amendment", affectedSource.ProjectID, affectedSource.AgreementID,
		"Synthetic amendment changes the hourly rate to 175 USD per hour.",
		"ast_sqlcipher_successor", 2, affectedAssertion.AssertionID, "175 USD per hour",
	)
	if _, err := reopened.ImportSyntheticSessionSourceWithAssertions(ctx, amendmentSource, []SyntheticSessionAssertion{amendmentAssertion}, "extracted", true); err != nil {
		t.Fatalf("atomically commit amended source/assertion snapshot and stale-approval invalidation: %v", err)
	}

	stale, err := reopened.ReadExactActionApprovalReadiness(ctx, affectedDraft.OperationID)
	if err != nil || stale.Status != "stale" || stale.Current || stale.ApprovalID != affectedApproval.ApprovalID || stale.ProviderWritesEnabled {
		t.Fatalf("amended operation approval = %+v, %v; want the exact old approval stale and writes closed", stale, err)
	}
	for _, unaffected := range []struct {
		operationID string
		approvalID  string
	}{{unrelatedDraft.OperationID, unrelatedApproval.ApprovalID}, {sameProjectDraft.OperationID, sameProjectApproval.ApprovalID}} {
		current, err := reopened.ReadExactActionApprovalReadiness(ctx, unaffected.operationID)
		if err != nil || current.Status != "current" || !current.Current || current.ApprovalID != unaffected.approvalID {
			t.Fatalf("unaffected approval %s = %+v, %v; want its original approval current", unaffected.operationID, current, err)
		}
	}
	assertOperationAuthorizationState(t, reopened, affectedDraft.OperationID, "revoked", "blocked")
	assertOperationAuthorizationState(t, reopened, unrelatedDraft.OperationID, "approved", "pending")
	assertOperationAuthorizationState(t, reopened, sameProjectDraft.OperationID, "approved", "pending")

	creator := &recordingDraftCreator{ledger: reopened, expectedPayload: affectedDraft.Payload}
	if _, err := reopened.dispatchDraft(ctx, creator, affectedApproval.ApprovalID, affectedApproval.Nonce, affectedDraft.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatch stale pre-amendment approval after reopen = %v; want rejection before fake adapter", err)
	}
	if creator.calls != 0 || creator.readbackCalls != 0 {
		t.Fatalf("fake adapter calls after SQLCipher amendment = create %d/readback %d; want 0/0", creator.calls, creator.readbackCalls)
	}
	var attempts, receipts int
	if err := reopened.db.QueryRowContext(ctx, `SELECT count(*) FROM execution_attempts WHERE operation_id=?`, affectedDraft.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count affected-operation attempts: %v", err)
	}
	if err := reopened.db.QueryRowContext(ctx, `SELECT count(*) FROM receipts AS receipt
		JOIN execution_attempts AS attempt ON attempt.attempt_id=receipt.attempt_id WHERE attempt.operation_id=?`, affectedDraft.OperationID).Scan(&receipts); err != nil {
		t.Fatalf("count affected-operation receipts: %v", err)
	}
	if attempts != 0 || receipts != 0 {
		t.Fatalf("affected operation retained attempts/receipts after denied stale dispatch = %d/%d; want 0/0", attempts, receipts)
	}
	if _, err := reopened.VerifyExecutionReceiptChain(ctx); err != nil {
		t.Fatalf("verify SQLCipher history after amendment and denied dispatch: %v", err)
	}
}

func sqlCipherSyntheticSourceAssertion(sourceID, projectID, agreementID, text, assertionID string, version int, supersedesID, value string) (SyntheticSessionSource, SyntheticSessionAssertion) {
	content := []byte(text)
	digest := sha256.Sum256(content)
	contentSHA := hex.EncodeToString(digest[:])
	now := time.Now().UTC().Format(time.RFC3339Nano)
	source := SyntheticSessionSource{
		SourceID: sourceID, Filename: sourceID + ".txt", ContentType: "text/plain; charset=utf-8",
		Content: content, ByteLength: len(content), SHA256: contentSHA, ProjectID: projectID,
		AgreementID: agreementID, CreatedAt: now,
	}
	assertion := SyntheticSessionAssertion{
		AssertionID: assertionID, Version: version, ProjectID: projectID, AgreementID: agreementID,
		Predicate: "Hourly rate", Value: value, ValidFrom: "2026-01-01", SupersedesAssertionID: supersedesID,
		OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_" + assertionID,
		SpanStartByte: 0, SpanEndByte: len(content), SpanQuote: string(content), SpanCreatedAt: now,
		SourceID: sourceID, SourceSHA256: contentSHA, RecordedAt: now,
	}
	return source, assertion
}

func reserveApprovedSQLCipherDraftForEvidence(t *testing.T, ledger *Ledger, assertion SyntheticSessionAssertion) (reservedDraft, draftApproval) {
	t.Helper()
	ctx := context.Background()
	operationID, err := newExecutionID("op")
	if err != nil {
		t.Fatalf("create synthetic operation ID: %v", err)
	}
	input := testDraftInput()
	input.OperationID = operationID
	reserved, err := ledger.reserveDraft(ctx, draftReservation{
		Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: assertion.AssertionID, Version: assertion.Version}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve synthetic draft for %s: %v", assertion.AssertionID, err)
	}
	proof, err := syntheticDraftOwnerProof(ctx, ledger, reserved.OperationID)
	if err != nil {
		t.Fatalf("create synthetic exact-action proof for %s: %v", assertion.AssertionID, err)
	}
	approval, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, reserved.OperationID, time.Now().UTC().Add(5*time.Minute), proof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("approve synthetic draft for %s: %v", assertion.AssertionID, err)
	}
	if err := seedSyntheticDispatchGateFixtures(ctx, ledger.db, reserved.OperationID); err != nil {
		t.Fatalf("seed synthetic non-owner gate receipts: %v", err)
	}
	return reserved, approval
}

func sqlCipherVersionForExecutionTest(t *testing.T, db *sql.DB) string {
	t.Helper()
	var version string
	if err := db.QueryRowContext(context.Background(), "PRAGMA cipher_version").Scan(&version); err != nil {
		t.Fatalf("read SQLCipher version from execution ledger connection: %v", err)
	}
	return version
}
