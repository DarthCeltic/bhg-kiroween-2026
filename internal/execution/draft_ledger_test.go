package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDraftReservationAndApprovalBindExactPayloadAndCurrentEvidence(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	payloadDigest := sha256.Sum256(reserved.Payload)
	if got := hex.EncodeToString(payloadDigest[:]); got != reserved.PayloadSHA256 {
		t.Fatalf("reserved payload digest = %s, want %s", reserved.PayloadSHA256, got)
	}
	if !strings.Contains(string(reserved.Payload), reserved.InvoiceNumber) {
		t.Fatal("frozen request payload does not contain the deterministic invoice number")
	}
	if strings.Contains(string(reserved.Payload), "send_to_recipient") {
		t.Fatal("draft payload includes an undocumented recipient-send field")
	}
	if approval.Nonce == "" || approval.ApprovalID == "" || !approval.ExpiresAt.After(time.Now()) {
		t.Fatalf("draft approval = %#v, expected a one-use nonce and future expiry", approval)
	}
	var storedNonce, storedPayload, storedEvidence string
	if err := ledger.db.QueryRow(`SELECT nonce_sha256, payload_sha256, evidence_sha256 FROM approvals WHERE approval_id=?`, approval.ApprovalID).
		Scan(&storedNonce, &storedPayload, &storedEvidence); err != nil {
		t.Fatalf("read stored approval binding: %v", err)
	}
	nonceDigest := sha256.Sum256([]byte(approval.Nonce))
	if storedNonce != hex.EncodeToString(nonceDigest[:]) || storedNonce == approval.Nonce {
		t.Fatal("approval nonce was not stored only as a one-way digest")
	}
	if storedPayload != reserved.PayloadSHA256 || storedEvidence != reserved.EvidenceSHA256 {
		t.Fatalf("approval payload/evidence digests = %s/%s, want %s/%s", storedPayload, storedEvidence, reserved.PayloadSHA256, reserved.EvidenceSHA256)
	}
	var passingGates int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM operation_gate_state WHERE operation_id=? AND gate_status='passed'`, reserved.OperationID).Scan(&passingGates); err != nil {
		t.Fatalf("count passing synthetic gates: %v", err)
	}
	if passingGates != 6 {
		t.Fatalf("passing gate count = %d, want 6 in synthetic gate fixture", passingGates)
	}
}

func TestDispatchCommitsMayHaveSentBeforeCallingTransportAndNeverReusesApproval(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	invoice, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant")
	if err != nil {
		t.Fatalf("dispatchDraft(synthetic transport) error = %v", err)
	}
	if creator.calls != 1 || !creator.sawCommittedEntry {
		t.Fatalf("transport calls/committed-entry = %d/%v, want 1/true", creator.calls, creator.sawCommittedEntry)
	}
	if invoice.Status != "DRAFT" || invoice.ID != "INV2-SYNTHETIC-001" {
		t.Fatalf("synthetic provider response = %#v", invoice)
	}
	var attemptStatus, operationStatus string
	if err := ledger.db.QueryRow(`SELECT status FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attemptStatus); err != nil {
		t.Fatalf("read attempt after create response: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT execution_status FROM operations WHERE operation_id=?`, reserved.OperationID).Scan(&operationStatus); err != nil {
		t.Fatalf("read operation after create response: %v", err)
	}
	if attemptStatus != "verified" || operationStatus != "verified" {
		t.Fatalf("post-readback status = attempt %q operation %q, want verified/verified", attemptStatus, operationStatus)
	}
	var observations, consumptions int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM provider_observations WHERE attempt_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?)`, reserved.OperationID).Scan(&observations); err != nil {
		t.Fatalf("count provider observations: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, approval.ApprovalID).Scan(&consumptions); err != nil {
		t.Fatalf("count approval consumptions: %v", err)
	}
	if observations != 2 || consumptions != 1 {
		t.Fatalf("observations/approval consumptions = %d/%d, want 2/1", observations, consumptions)
	}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatchDraft(replayed approval) error = %v, want ErrApprovalRejected", err)
	}
	if creator.calls != 1 {
		t.Fatalf("transport calls after replay = %d, want 1", creator.calls)
	}
}

func TestDispatchRequiresNamedGateSetAndRejectsUnrecognizedGate(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	if _, err := ledger.db.Exec(`DELETE FROM operation_gate_state WHERE operation_id=? AND gate_code=?`,
		reserved.OperationID, gateProviderPermission); err != nil {
		t.Fatalf("remove required synthetic provider-permission gate: %v", err)
	}
	if _, err := ledger.db.Exec(`INSERT INTO operation_gate_state(operation_id, gate_code, gate_status, evidence_sha256, checked_at)
		VALUES (?, 'unexpected_synthetic_gate', 'passed', ?, ?)`, reserved.OperationID,
		strings.Repeat("e", 64), time.Now().UTC().Format(time.RFC3339Nano)); err == nil || !strings.Contains(err.Error(), "gate_code IN") {
		t.Fatalf("unrecognized gate insert error = %v; want the operation_gate_state gate_code allowlist constraint", err)
	}
	var passingRows int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM operation_gate_state WHERE operation_id=? AND gate_status='passed'`,
		reserved.OperationID).Scan(&passingRows); err != nil || passingRows != len(requiredDispatchGates)-1 {
		t.Fatalf("passing operation gate rows = %d, %v; want five of the six named gates", passingRows, err)
	}

	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("dispatchDraft with an unrecognized attempted substitute = %v; want ErrDraftNotReady", err)
	}
	if creator.calls != 0 || creator.readbackCalls != 0 || creator.searchCalls != 0 {
		t.Fatalf("fake provider calls after missing required gate = create/readback/search %d/%d/%d; want zero",
			creator.calls, creator.readbackCalls, creator.searchCalls)
	}
	var attempts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil || attempts != 0 {
		t.Fatalf("provider attempts after missing required gate = %d, %v; want zero", attempts, err)
	}
}

func TestDispatchCommitFailureMakesNoTransportCall(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	commitFailure := errors.New("synthetic injected commit failure")
	_, err := ledger.dispatchDraftUsingCommit(context.Background(), creator, approval.ApprovalID, approval.Nonce,
		"paypal-sandbox:synthetic-merchant", func(*sql.Tx) error { return commitFailure })
	if !errors.Is(err, commitFailure) {
		t.Fatalf("dispatchDraft(commit failure) error = %v, want injected commit failure", err)
	}
	if creator.calls != 0 {
		t.Fatalf("transport calls after failed entry commit = %d, want 0", creator.calls)
	}
	var decisions, attempts, consumptions int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM dispatch_decisions WHERE operation_id=?`, reserved.OperationID).Scan(&decisions); err != nil {
		t.Fatalf("count rolled-back decisions: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count rolled-back attempts: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, approval.ApprovalID).Scan(&consumptions); err != nil {
		t.Fatalf("count rolled-back approval consumptions: %v", err)
	}
	if decisions != 0 || attempts != 0 || consumptions != 0 {
		t.Fatalf("rolled-back decision/attempt/consumption = %d/%d/%d, want 0/0/0", decisions, attempts, consumptions)
	}
	var authorizationStatus, executionStatus string
	if err := ledger.db.QueryRow(`SELECT authorization_status, execution_status FROM operations WHERE operation_id=?`, reserved.OperationID).
		Scan(&authorizationStatus, &executionStatus); err != nil {
		t.Fatalf("read operation after failed entry commit: %v", err)
	}
	if authorizationStatus != "approved" || executionStatus != "pending" {
		t.Fatalf("operation after failed entry commit = %q/%q, want approved/pending", authorizationStatus, executionStatus)
	}
}

func TestQualificationBlockPreservesApprovalAndDoesNotReplayAfterReopen(t *testing.T) {
	ctx := context.Background()
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	var serverRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		serverRequests.Add(1)
	}))
	defer server.Close()
	assessor := &countingPayPalQualificationAssessor{assessment: PayPalQualificationEvidenceAssessment{
		Status: paypalQualificationEvidenceCandidate, Reason: "synthetic completed $1 qualification is tied to another operation",
		AccountReference: payPalOperationAccountReference(reserved.AccountIdentity),
		OperationID:      "op_" + strings.Repeat("9", 32),
		PayloadSHA256:    strings.Repeat("9", 64),
	}}
	client := &paypalClient{
		clientID: "synthetic-client", clientSecret: "synthetic-secret", baseURL: server.URL,
		httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true,
		requireQualificationEvidence: true, qualificationEvidence: assessor,
	}
	if _, err := ledger.dispatchDraft(ctx, client, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrPayPalQualificationEvidenceBlocked) {
		t.Fatalf("dispatch with different-operation qualification report = %v, want evidence-blocked", err)
	}
	if assessor.calls != 1 || serverRequests.Load() != 0 {
		t.Fatalf("qualification checks/provider requests = %d/%d, want one pre-consumption check and zero requests", assessor.calls, serverRequests.Load())
	}
	assertQualificationBlockedApprovalState(t, ledger, reserved.OperationID, approval.ApprovalID)
	readiness, err := ledger.ReadExactActionApprovalReadiness(ctx, reserved.OperationID)
	if err != nil || !readiness.Current || readiness.ApprovalID != approval.ApprovalID {
		t.Fatalf("approval readiness after blocked qualification = %+v, %v; want same approval still current", readiness, err)
	}
	ledgerPath := ledger.path
	if err := ledger.Close(); err != nil {
		t.Fatalf("close ledger after qualification block: %v", err)
	}
	reopened, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("reopen ledger after qualification block: %v", err)
	}
	defer reopened.Close()
	assertQualificationBlockedApprovalState(t, reopened, reserved.OperationID, approval.ApprovalID)
	readiness, err = reopened.ReadExactActionApprovalReadiness(ctx, reserved.OperationID)
	if err != nil || !readiness.Current || readiness.ApprovalID != approval.ApprovalID {
		t.Fatalf("reopened approval readiness = %+v, %v; want same approval still current", readiness, err)
	}
	verification, err := reopened.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 1 || verification.ReceiptsChecked != 0 ||
		verification.TerminalAttemptsWithoutReceipts != 0 {
		t.Fatalf("reopened qualification-block ledger verification = %+v, %v; want valid approval history and no attempt receipt", verification, err)
	}
	if serverRequests.Load() != 0 {
		t.Fatalf("provider requests after ledger reopen = %d, want zero and no replay", serverRequests.Load())
	}
}

func TestQualificationBlockOutcomePersistenceFailureIsReturned(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	if _, err := ledger.db.Exec(`CREATE TRIGGER reject_qualification_block_history
		BEFORE INSERT ON history_events
		WHEN NEW.event_kind='dispatch.blocked_qualification'
		BEGIN SELECT RAISE(ABORT, 'synthetic history persistence failure'); END`); err != nil {
		t.Fatalf("install synthetic qualification-history failure: %v", err)
	}
	creator := &qualificationBlockedRecordingCreator{
		recordingDraftCreator: &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload},
		checkErr:              ErrPayPalQualificationEvidenceBlocked,
	}
	_, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity)
	if !errors.Is(err, ErrPayPalQualificationEvidenceBlocked) || !strings.Contains(err.Error(), "record durable qualification-block outcome") {
		t.Fatalf("dispatch after qualification outcome could not be saved = %v; want block and persistence failure", err)
	}
	if creator.calls != 0 {
		t.Fatalf("provider abstraction calls after qualification-history failure = %d, want zero", creator.calls)
	}
}

func assertQualificationBlockedApprovalState(t *testing.T, ledger *Ledger, operationID, approvalID string) {
	t.Helper()
	var authorizationStatus, executionStatus string
	if err := ledger.db.QueryRow(`SELECT authorization_status, execution_status FROM operations WHERE operation_id=?`, operationID).
		Scan(&authorizationStatus, &executionStatus); err != nil {
		t.Fatalf("read approval operation state: %v", err)
	}
	var decisions, attempts, consumptions, outcomes int
	queries := []struct {
		name  string
		query string
		args  []any
		into  *int
	}{
		{"dispatch decisions", `SELECT count(*) FROM dispatch_decisions WHERE operation_id=?`, []any{operationID}, &decisions},
		{"attempts", `SELECT count(*) FROM execution_attempts WHERE operation_id=?`, []any{operationID}, &attempts},
		{"approval consumptions", `SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, []any{approvalID}, &consumptions},
		{"durable block outcomes", `SELECT count(*) FROM history_events WHERE event_kind='dispatch.blocked_qualification' AND entity_id=?`, []any{operationID}, &outcomes},
	}
	for _, query := range queries {
		if err := ledger.db.QueryRow(query.query, query.args...).Scan(query.into); err != nil {
			t.Fatalf("count %s: %v", query.name, err)
		}
	}
	if authorizationStatus != "approved" || executionStatus != "pending" || decisions != 0 || attempts != 0 || consumptions != 0 || outcomes != 1 {
		t.Fatalf("qualification-block ledger state = operation %s/%s, decisions/attempts/consumptions/outcomes %d/%d/%d/%d; want approved/pending, 0/0/0/1",
			authorizationStatus, executionStatus, decisions, attempts, consumptions, outcomes)
	}
}

type qualificationBlockedRecordingCreator struct {
	*recordingDraftCreator
	checkErr error
}

func (creator *qualificationBlockedRecordingCreator) checkDraftQualificationEvidence(context.Context, string, string, string) error {
	return creator.checkErr
}

// TestDispatchCrashBeforeMayHaveSentCommitRollsBack exits after the entry transaction writes but before commit.
func TestDispatchCrashBeforeMayHaveSentCommitRollsBack(t *testing.T) {
	const helperEnv = "BHG_INTERNAL_TEST_CRASH_BEFORE_ENTRY_COMMIT"
	if os.Getenv(helperEnv) == "synthetic-helper-v1" {
		ledger, err := openSyntheticLedger(os.Getenv(helperEnv + "_LEDGER"))
		if err != nil {
			t.Fatalf("open synthetic ledger in pre-commit crash helper: %v", err)
		}
		creator := exitBeforeSyntheticTransport{boundaryPath: os.Getenv(helperEnv + "_TRANSPORT")}
		_, err = ledger.dispatchDraftUsingCommit(context.Background(), creator, os.Getenv(helperEnv+"_APPROVAL"),
			os.Getenv(helperEnv+"_NONCE"), "paypal-sandbox:synthetic-merchant", func(*sql.Tx) error {
				if err := os.WriteFile(os.Getenv(helperEnv+"_ENTRY"), []byte("entry transaction reached before commit"), 0o600); err != nil {
					os.Exit(2)
				}
				os.Exit(0)
				return nil
			})
		t.Fatalf("dispatchDraftUsingCommit returned from pre-commit crash helper: %v", err)
	}

	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	ledgerPath := ledger.path
	if err := ledger.Close(); err != nil {
		t.Fatalf("close prepared synthetic ledger: %v", err)
	}
	entryPath := filepath.Join(t.TempDir(), "entry-transaction-reached")
	transportPath := filepath.Join(t.TempDir(), "transport-called")
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve current test executable: %v", err)
	}
	command := exec.Command(executable, "-test.run=^TestDispatchCrashBeforeMayHaveSentCommitRollsBack$")
	command.Env = append(os.Environ(),
		helperEnv+"=synthetic-helper-v1",
		helperEnv+"_LEDGER="+ledgerPath,
		helperEnv+"_ENTRY="+entryPath,
		helperEnv+"_TRANSPORT="+transportPath,
		helperEnv+"_APPROVAL="+approval.ApprovalID,
		helperEnv+"_NONCE="+approval.Nonce,
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("pre-commit crash helper exit = %v; output=%s", err, output)
	}
	if entry, err := os.ReadFile(entryPath); err != nil || string(entry) != "entry transaction reached before commit" {
		t.Fatalf("pre-commit marker = %q, %v; want callback entry before abrupt exit", entry, err)
	}
	if _, err := os.Stat(transportPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("transport marker stat error = %v, want no transport call", err)
	}

	recovered, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("reopen synthetic ledger after pre-commit process exit: %v", err)
	}
	defer recovered.Close()
	var authorizationStatus, executionStatus string
	if err := recovered.db.QueryRow(`SELECT authorization_status, execution_status FROM operations WHERE operation_id=?`, reserved.OperationID).
		Scan(&authorizationStatus, &executionStatus); err != nil {
		t.Fatalf("read operation after pre-commit recovery: %v", err)
	}
	if authorizationStatus != "approved" || executionStatus != "pending" {
		t.Fatalf("recovered operation status = %q/%q, want approved/pending for fresh reevaluation", authorizationStatus, executionStatus)
	}
	if _, err := recovered.db.Exec(`UPDATE sources SET extraction_state='failed' WHERE source_id='src_synthetic'`); err != nil {
		t.Fatalf("change synthetic source frontier before fresh reevaluation: %v", err)
	}
	creator := &recordingDraftCreator{ledger: recovered, expectedPayload: reserved.Payload}
	if _, err := recovered.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce,
		"paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("dispatchDraft(after pre-commit crash with changed frontier) error = %v, want ErrDraftNotReady", err)
	}
	if creator.calls != 0 {
		t.Fatalf("transport calls after fresh post-crash reevaluation = %d, want 0", creator.calls)
	}
	var decisions, attempts, consumptions, entryEvents int
	queries := []struct {
		description string
		query       string
		args        []any
		destination *int
	}{
		{"dispatch decisions", `SELECT count(*) FROM dispatch_decisions WHERE operation_id=?`, []any{reserved.OperationID}, &decisions},
		{"execution attempts", `SELECT count(*) FROM execution_attempts WHERE operation_id=?`, []any{reserved.OperationID}, &attempts},
		{"approval consumptions", `SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, []any{approval.ApprovalID}, &consumptions},
		{"entry history events", `SELECT count(*) FROM history_events WHERE event_kind='attempt.may_have_sent'`, nil, &entryEvents},
	}
	for _, query := range queries {
		if err := recovered.db.QueryRow(query.query, query.args...).Scan(query.destination); err != nil {
			t.Fatalf("count %s after pre-commit recovery: %v", query.description, err)
		}
	}
	if decisions != 0 || attempts != 0 || consumptions != 0 || entryEvents != 0 {
		t.Fatalf("recovered decision/attempt/consumption/entry-event counts = %d/%d/%d/%d, want all zero", decisions, attempts, consumptions, entryEvents)
	}
	verifyHistoryChain(t, recovered.db)
}

// TestDispatchCrashAfterMayHaveSentCommitRecoversUnknown is synthetic fault
// injection: a child process exits at the fake transport boundary after the
// durable entry commit, then the reopened ledger must deny a blind retry.
func TestDispatchCrashAfterMayHaveSentCommitRecoversUnknown(t *testing.T) {
	const helperEnv = "BHG_INTERNAL_TEST_CRASH_AFTER_ENTRY"
	if os.Getenv(helperEnv) == "synthetic-helper-v1" {
		ledger, err := openSyntheticLedger(os.Getenv(helperEnv + "_LEDGER"))
		if err != nil {
			t.Fatalf("open synthetic ledger in crash helper: %v", err)
		}
		creator := exitBeforeSyntheticTransport{boundaryPath: os.Getenv(helperEnv + "_BOUNDARY")}
		_, err = ledger.dispatchDraft(context.Background(), creator, os.Getenv(helperEnv+"_APPROVAL"),
			os.Getenv(helperEnv+"_NONCE"), "paypal-sandbox:synthetic-merchant")
		t.Fatalf("dispatchDraft returned from crash helper: %v", err)
	}

	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	ledgerPath := ledger.path
	if err := ledger.Close(); err != nil {
		t.Fatalf("close prepared synthetic ledger: %v", err)
	}
	boundaryPath := filepath.Join(t.TempDir(), "transport-boundary-entered")
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve current test executable: %v", err)
	}
	command := exec.Command(executable, "-test.run=^TestDispatchCrashAfterMayHaveSentCommitRecoversUnknown$")
	command.Env = append(os.Environ(),
		helperEnv+"=synthetic-helper-v1",
		helperEnv+"_LEDGER="+ledgerPath,
		helperEnv+"_BOUNDARY="+boundaryPath,
		helperEnv+"_APPROVAL="+approval.ApprovalID,
		helperEnv+"_NONCE="+approval.Nonce,
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("crash helper exit = %v; output=%s", err, output)
	}
	if boundary, err := os.ReadFile(boundaryPath); err != nil || string(boundary) != "entered synthetic transport boundary" {
		t.Fatalf("synthetic transport boundary marker = %q, %v; want marker written immediately before process exit", boundary, err)
	}

	recovered, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("reopen synthetic ledger after process exit: %v", err)
	}
	defer recovered.Close()
	var attemptStatus, operationStatus string
	if err := recovered.db.QueryRow(`SELECT status FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attemptStatus); err != nil {
		t.Fatalf("read recovered attempt status: %v", err)
	}
	if err := recovered.db.QueryRow(`SELECT execution_status FROM operations WHERE operation_id=?`, reserved.OperationID).Scan(&operationStatus); err != nil {
		t.Fatalf("read recovered operation status: %v", err)
	}
	if attemptStatus != "unknown" || operationStatus != "unknown" {
		t.Fatalf("recovered attempt/operation status = %q/%q, want unknown/unknown", attemptStatus, operationStatus)
	}
	var attempts, decisions, consumptions, observations, enteredEvents, recoveryEvents int
	queries := []struct {
		description string
		query       string
		args        []any
		destination *int
	}{
		{"attempts", `SELECT count(*) FROM execution_attempts WHERE operation_id=?`, []any{reserved.OperationID}, &attempts},
		{"dispatch decisions", `SELECT count(*) FROM dispatch_decisions WHERE operation_id=?`, []any{reserved.OperationID}, &decisions},
		{"approval consumptions", `SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, []any{approval.ApprovalID}, &consumptions},
		{"provider observations", `SELECT count(*) FROM provider_observations WHERE attempt_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?)`, []any{reserved.OperationID}, &observations},
		{"may-have-sent history events", `SELECT count(*) FROM history_events WHERE entity_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?) AND event_kind='attempt.may_have_sent'`, []any{reserved.OperationID}, &enteredEvents},
		{"recovery history events", `SELECT count(*) FROM history_events WHERE entity_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?) AND event_kind='attempt.recovered_unknown'`, []any{reserved.OperationID}, &recoveryEvents},
	}
	for _, query := range queries {
		if err := recovered.db.QueryRow(query.query, query.args...).Scan(query.destination); err != nil {
			t.Fatalf("count %s: %v", query.description, err)
		}
	}
	if attempts != 1 || decisions != 1 || consumptions != 1 || observations != 0 || enteredEvents != 1 || recoveryEvents != 1 {
		t.Fatalf("recovered counts attempts/decisions/consumptions/observations/entry-events/recovery-events = %d/%d/%d/%d/%d/%d; want 1/1/1/0/1/1 and no retry/provider observation", attempts, decisions, consumptions, observations, enteredEvents, recoveryEvents)
	}
	verifyHistoryChain(t, recovered.db)

	var historyBeforeRetry, historyAfterRetry int
	if err := recovered.db.QueryRow(`SELECT count(*) FROM history_events`).Scan(&historyBeforeRetry); err != nil {
		t.Fatalf("count history before recovered UNKNOWN retry attempt: %v", err)
	}
	creator := &recordingDraftCreator{ledger: recovered, expectedPayload: reserved.Payload}
	if _, err := recovered.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce,
		"paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatch consumed approval after startup UNKNOWN recovery = %v, want rejection before fake transport", err)
	}
	if creator.calls != 0 || creator.searchCalls != 0 || creator.readbackCalls != 0 {
		t.Fatalf("recovered UNKNOWN blind retry calls = create/search/readback %d/%d/%d, want zero", creator.calls, creator.searchCalls, creator.readbackCalls)
	}
	if err := recovered.db.QueryRow(`SELECT count(*) FROM history_events`).Scan(&historyAfterRetry); err != nil {
		t.Fatalf("count history after recovered UNKNOWN retry attempt: %v", err)
	}
	if historyAfterRetry != historyBeforeRetry {
		t.Fatalf("recovered UNKNOWN retry changed history count from %d to %d, want no mutation", historyBeforeRetry, historyAfterRetry)
	}
}

type exitBeforeSyntheticTransport struct {
	boundaryPath string
}

func (creator exitBeforeSyntheticTransport) createDraftPayload(context.Context, frozenDraftDispatch) (paypalInvoice, error) {
	if err := os.WriteFile(creator.boundaryPath, []byte("entered synthetic transport boundary"), 0o600); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
	return paypalInvoice{}, errors.New("unreachable synthetic transport result")
}

func (exitBeforeSyntheticTransport) showInvoice(context.Context, string) (paypalInvoice, error) {
	return paypalInvoice{}, errors.New("unreachable synthetic readback")
}

func TestRestoreQuarantineBlocksDispatchBeforeTransport(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	if _, err := ledger.db.Exec(`UPDATE runtime_state SET restore_quarantined=1, quarantine_reason='synthetic restore test' WHERE id=1`); err != nil {
		t.Fatalf("set synthetic restore quarantine: %v", err)
	}
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("dispatchDraft(quarantined ledger) error = %v, want ErrDraftNotReady", err)
	}
	if creator.calls != 0 {
		t.Fatalf("transport calls from quarantined ledger = %d, want 0", creator.calls)
	}
	var decisions, attempts, consumptions int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM dispatch_decisions WHERE operation_id=?`, reserved.OperationID).Scan(&decisions); err != nil {
		t.Fatalf("count quarantined dispatch decisions: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count quarantined attempts: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, approval.ApprovalID).Scan(&consumptions); err != nil {
		t.Fatalf("count quarantined approval consumptions: %v", err)
	}
	if decisions != 0 || attempts != 0 || consumptions != 0 {
		t.Fatalf("quarantined decision/attempt/consumption = %d/%d/%d, want 0/0/0", decisions, attempts, consumptions)
	}
}

func TestConcurrentDispatchesConsumeOneApprovalOnce(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	creators := []*recordingDraftCreator{
		{ledger: ledger, expectedPayload: reserved.Payload},
		{ledger: ledger, expectedPayload: reserved.Payload},
	}
	results := make(chan error, len(creators))
	var start sync.WaitGroup
	start.Add(1)
	var done sync.WaitGroup
	for _, creator := range creators {
		done.Add(1)
		go func(creator *recordingDraftCreator) {
			defer done.Done()
			start.Wait()
			_, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant")
			results <- err
		}(creator)
	}
	start.Done()
	done.Wait()
	close(results)

	succeeded, rejected := 0, 0
	for err := range results {
		if err == nil {
			succeeded++
		} else if errors.Is(err, ErrApprovalRejected) {
			rejected++
		} else {
			t.Fatalf("concurrent dispatch error = %v, want one success and one rejected replay", err)
		}
	}
	calls := creators[0].calls + creators[1].calls
	if succeeded != 1 || rejected != 1 || calls != 1 {
		t.Fatalf("concurrent result = success %d, rejected %d, transport calls %d; want 1/1/1", succeeded, rejected, calls)
	}
	var attemptCount, consumedCount int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attemptCount); err != nil {
		t.Fatalf("count concurrent attempts: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, approval.ApprovalID).Scan(&consumedCount); err != nil {
		t.Fatalf("count concurrent approval consumptions: %v", err)
	}
	if attemptCount != 1 || consumedCount != 1 {
		t.Fatalf("concurrent attempts/consumptions = %d/%d, want 1/1", attemptCount, consumedCount)
	}
}

func TestDispatchRechecksEvidenceFrontierAfterApproval(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	if _, err := ledger.db.Exec(`UPDATE sources SET extraction_state='failed' WHERE source_id='src_synthetic'`); err != nil {
		t.Fatalf("change synthetic source frontier state: %v", err)
	}
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("dispatchDraft(stale source frontier) error = %v, want ErrDraftNotReady", err)
	}
	if creator.calls != 0 {
		t.Fatalf("transport calls after source frontier changed = %d, want 0", creator.calls)
	}
}

func TestReserveDraftUsesHalfOpenEvidenceValidity(t *testing.T) {
	tests := []struct {
		name           string
		originalUntil  string
		successorStart string
		wantBlocked    bool
	}{
		{name: "adjacent successor does not overlap", originalUntil: "2026-11-02", successorStart: "2026-11-02"},
		{name: "one-day overlap blocks", originalUntil: "2026-11-02", successorStart: "2026-11-01", wantBlocked: true},
		{name: "invoice date equals exclusive end", originalUntil: "2026-11-01", wantBlocked: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ledger := seedSyntheticExecutionLedger(t, test.originalUntil, test.successorStart)

			input := testDraftInput()
			operationID, err := newExecutionID("op")
			if err != nil {
				t.Fatalf("newExecutionID(synthetic reservation): %v", err)
			}
			input.OperationID = operationID
			_, err = ledger.reserveDraft(context.Background(), draftReservation{
				Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
				Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
			})
			if test.wantBlocked && !errors.Is(err, ErrDraftNotReady) {
				t.Errorf("reserveDraft(validity [%s, %s), successor start %q) error = %v, want ErrDraftNotReady", "2026-01-01", test.originalUntil, test.successorStart, err)
			}
			if !test.wantBlocked && err != nil {
				t.Errorf("reserveDraft(adjacent validity [%s, %s), successor start %q) error = %v, want nil", "2026-01-01", test.originalUntil, test.successorStart, err)
			}
		})
	}
}

func TestReserveDraftAppliesBoundedOverrideOnlyWithinItsInterval(t *testing.T) {
	tests := []struct {
		name      string
		validFrom string
		validTo   string
		invoice   string
		wantBlock bool
	}{
		{name: "before inclusive start", validFrom: "2026-11-15", validTo: "2026-12-01", invoice: "2026-11-14"},
		{name: "on inclusive start", validFrom: "2026-11-15", validTo: "2026-12-01", invoice: "2026-11-15", wantBlock: true},
		{name: "inside interval", validFrom: "2026-11-15", validTo: "2026-12-01", invoice: "2026-11-30", wantBlock: true},
		{name: "on exclusive end", validFrom: "2026-11-15", validTo: "2026-12-01", invoice: "2026-12-01"},
		{name: "after exclusive end", validFrom: "2026-01-01", validTo: "2026-06-30", invoice: "2026-11-01"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ledger := seedSyntheticExecutionLedger(t, "", "")
			insertBoundedSyntheticOverride(t, ledger, test.validFrom, test.validTo)

			input := testDraftInput()
			operationID, err := newExecutionID("op")
			if err != nil {
				t.Fatalf("newExecutionID(synthetic reservation): %v", err)
			}
			input.OperationID = operationID
			input.InvoiceDate = test.invoice
			_, err = ledger.reserveDraft(context.Background(), draftReservation{
				Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
				Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
			})
			if test.wantBlock && !errors.Is(err, ErrDraftNotReady) {
				t.Errorf("reserveDraft(invoice date %s in bounded override [%s, %s)) error = %v, want ErrDraftNotReady", input.InvoiceDate, test.validFrom, test.validTo, err)
			}
			if !test.wantBlock && err != nil {
				t.Errorf("reserveDraft(invoice date %s outside bounded override [%s, %s)) error = %v, want nil", input.InvoiceDate, test.validFrom, test.validTo, err)
			}
		})
	}
}

func TestDispatchAllowsEvidenceAfterBoundedOverrideExpires(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	insertBoundedSyntheticOverride(t, ledger, "2026-01-01", "2026-06-30")

	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); err != nil {
		t.Fatalf("dispatchDraft(invoice date 2026-11-01 after bounded override [2026-01-01, 2026-06-30)) error = %v, want nil", err)
	}
	if creator.calls != 1 {
		t.Errorf("dispatchDraft(expired bounded override) create calls = %d, want 1 synthetic transport call", creator.calls)
	}
}

func insertBoundedSyntheticOverride(t *testing.T, ledger *Ledger, validFrom, validUntil string) {
	t.Helper()
	importDraftConflictClaim(t, ledger, "src_bounded_override", "ast_bounded_override", "175 USD per hour", validFrom, validUntil,
		"ast_synthetic", time.Now().UTC())
}

func TestDispatchRejectsApprovalAfterOverlappingAmendment(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	importDraftConflictClaim(t, ledger, "src_amendment", "ast_amendment", "175 USD per hour", "2026-02-01", "", "ast_synthetic", time.Now().UTC())
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	assertStaleDraftApprovalRevoked(t, ledger, reserved.OperationID, approval.ApprovalID, "supersession")
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatchDraft(after overlapping amendment invalidated approval) error = %v, want ErrApprovalRejected", err)
	}
	if creator.calls != 0 {
		t.Fatalf("transport calls after overlapping amendment invalidated approval = %d, want 0", creator.calls)
	}
}

func TestDispatchReadbackMismatchIsDurableAndNotVerified(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload, mismatch: true}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrPayPalReadbackMismatch) {
		t.Fatalf("dispatchDraft(mismatching readback) error = %v, want ErrPayPalReadbackMismatch", err)
	}
	var attemptStatus, operationStatus string
	if err := ledger.db.QueryRow(`SELECT status FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attemptStatus); err != nil {
		t.Fatalf("read mismatched attempt status: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT execution_status FROM operations WHERE operation_id=?`, reserved.OperationID).Scan(&operationStatus); err != nil {
		t.Fatalf("read mismatched operation status: %v", err)
	}
	if attemptStatus != "mismatch" || operationStatus != "mismatch" {
		t.Fatalf("mismatch status = %q/%q, want mismatch/mismatch", attemptStatus, operationStatus)
	}
	var receipts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM receipts WHERE attempt_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?)`, reserved.OperationID).Scan(&receipts); err != nil {
		t.Fatalf("count readback mismatch receipts: %v", err)
	}
	if receipts != 1 {
		t.Fatalf("readback mismatch receipts = %d, want 1", receipts)
	}
	if verification, err := ledger.VerifyExecutionReceiptChain(context.Background()); err != nil || !verification.Verified || verification.ReceiptsChecked != 1 {
		t.Fatalf("verify readback mismatch receipt chain = %#v, %v", verification, err)
	}
}

func TestDispatchRecordsMissingProviderScopeAsDefinitivePreflightFailure(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload, createError: ErrPayPalPermissionMissing}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrPayPalPermissionMissing) {
		t.Fatalf("dispatchDraft(missing provider scope) error = %v, want ErrPayPalPermissionMissing", err)
	}
	var attemptStatus, operationStatus string
	if err := ledger.db.QueryRow(`SELECT status FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attemptStatus); err != nil {
		t.Fatalf("read preflight attempt status: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT execution_status FROM operations WHERE operation_id=?`, reserved.OperationID).Scan(&operationStatus); err != nil {
		t.Fatalf("read preflight operation status: %v", err)
	}
	if attemptStatus != "failed_definitive" || operationStatus != "failed_definitive" {
		t.Fatalf("preflight status = %q/%q, want failed_definitive/failed_definitive", attemptStatus, operationStatus)
	}
}

func TestReconcileUnknownDraftExactSingleMatchVerifiesWithoutRepeatingCreate(t *testing.T) {
	ledger, reserved, creator, attemptID := prepareUnknownSyntheticDraft(t)
	creator.searchResponse = syntheticSearchResponse(reserved, "INV2-SYNTHETIC-001")
	invoice, err := ledger.reconcileUnknownDraft(context.Background(), creator, attemptID, "paypal-sandbox:synthetic-merchant")
	if err != nil {
		t.Fatalf("reconcileUnknownDraft(single exact match) error = %v, want nil", err)
	}
	if invoice.ID != "INV2-SYNTHETIC-001" || creator.calls != 1 || creator.searchCalls != 1 || creator.readbackCalls != 1 {
		t.Fatalf("reconciliation result/calls = %q create %d search %d readback %d; want one prior create, one search, one readback", invoice.ID, creator.calls, creator.searchCalls, creator.readbackCalls)
	}
	assertDraftState(t, ledger, reserved.OperationID, "verified")
	var searchObservations int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM provider_observations WHERE attempt_id=? AND observation_kind='search_result'`, attemptID).Scan(&searchObservations); err != nil {
		t.Fatalf("count search observations: %v", err)
	}
	if searchObservations != 1 {
		t.Fatalf("search observations = %d, want 1", searchObservations)
	}
}

func TestReconcileUnknownDraftRetriesReadOnlyAndNeverRepeatsCreate(t *testing.T) {
	ctx := context.Background()
	ledger, reserved, creator, attemptID := prepareUnknownSyntheticDraft(t)
	if creator.calls != 1 {
		t.Fatalf("create calls after ambiguous synthetic outcome = %d, want 1", creator.calls)
	}

	creator.searchResponse = paypalInvoiceSearchResponse{}
	if _, err := ledger.reconcileUnknownOperation(ctx, creator, reserved.OperationID, reserved.AccountIdentity); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("reconcileUnknownOperation(zero matches) error = %v, want ErrPayPalOutcomeUnknown", err)
	}
	assertDraftState(t, ledger, reserved.OperationID, "unknown")
	if creator.calls != 1 || creator.searchCalls != 1 || creator.readbackCalls != 0 {
		t.Fatalf("calls after zero-match reconciliation = create %d search %d readback %d, want 1/1/0", creator.calls, creator.searchCalls, creator.readbackCalls)
	}

	creator.searchResponse = syntheticSearchResponse(reserved, "INV2-SYNTHETIC-001")
	creator.readbackError = errors.New("synthetic readback temporarily unavailable")
	if _, err := ledger.reconcileUnknownOperation(ctx, creator, reserved.OperationID, reserved.AccountIdentity); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("reconcileUnknownOperation(incomplete exact readback) error = %v, want ErrPayPalOutcomeUnknown", err)
	}
	assertDraftState(t, ledger, reserved.OperationID, "unknown")
	if creator.calls != 1 || creator.searchCalls != 2 || creator.readbackCalls != 1 {
		t.Fatalf("calls after incomplete readback = create %d search %d readback %d, want 1/2/1", creator.calls, creator.searchCalls, creator.readbackCalls)
	}

	creator.readbackError = nil
	invoice, err := ledger.reconcileUnknownOperation(ctx, creator, reserved.OperationID, reserved.AccountIdentity)
	if err != nil {
		t.Fatalf("reconcileUnknownOperation(exact readback retry) error = %v, want nil", err)
	}
	if invoice.ID != "INV2-SYNTHETIC-001" || invoice.Status != "DRAFT" {
		t.Fatalf("reconcileUnknownOperation(exact readback retry) invoice = %#v, want the single synthetic DRAFT", invoice)
	}
	assertDraftState(t, ledger, reserved.OperationID, "verified")
	if creator.calls != 1 || creator.searchCalls != 3 || creator.readbackCalls != 2 {
		t.Fatalf("calls after exact reconciliation = create %d search %d readback %d, want 1/3/2", creator.calls, creator.searchCalls, creator.readbackCalls)
	}

	if _, err := ledger.reconcileUnknownOperation(ctx, creator, reserved.OperationID, reserved.AccountIdentity); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("reconcileUnknownOperation(verified replay) error = %v, want ErrDraftNotReady", err)
	}
	assertDraftState(t, ledger, reserved.OperationID, "verified")
	if creator.calls != 1 || creator.searchCalls != 3 || creator.readbackCalls != 2 {
		t.Fatalf("calls after verified replay = create %d search %d readback %d, want unchanged 1/3/2", creator.calls, creator.searchCalls, creator.readbackCalls)
	}

	var attempts, decisions, consumptions, searchObservations, readbackObservations, receipts int
	for _, check := range []struct {
		query string
		args  []any
		dest  *int
	}{
		{`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, []any{reserved.OperationID}, &attempts},
		{`SELECT count(*) FROM dispatch_decisions WHERE operation_id=?`, []any{reserved.OperationID}, &decisions},
		{`SELECT count(*) FROM approval_consumptions WHERE approval_id=(SELECT approval_id FROM execution_attempts WHERE attempt_id=?)`, []any{attemptID}, &consumptions},
		{`SELECT count(*) FROM provider_observations WHERE attempt_id=? AND observation_kind='search_result'`, []any{attemptID}, &searchObservations},
		{`SELECT count(*) FROM provider_observations WHERE attempt_id=? AND observation_kind='readback'`, []any{attemptID}, &readbackObservations},
		{`SELECT count(*) FROM receipts WHERE attempt_id=?`, []any{attemptID}, &receipts},
	} {
		if err := ledger.db.QueryRow(check.query, check.args...).Scan(check.dest); err != nil {
			t.Fatalf("read reconciliation evidence %q: %v", check.query, err)
		}
	}
	if attempts != 1 || decisions != 1 || consumptions != 1 || searchObservations != 3 || readbackObservations != 1 || receipts != 1 {
		t.Fatalf("retained attempt/decision/consumption/search/readback/receipt counts = %d/%d/%d/%d/%d/%d; want 1/1/1/3/1/1",
			attempts, decisions, consumptions, searchObservations, readbackObservations, receipts)
	}
}

func TestReconcileUnknownDraftZeroMatchesStaysUnknown(t *testing.T) {
	ledger, reserved, creator, attemptID := prepareUnknownSyntheticDraft(t)
	creator.searchResponse = paypalInvoiceSearchResponse{}
	if _, err := ledger.reconcileUnknownDraft(context.Background(), creator, attemptID, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("reconcileUnknownDraft(zero matches) error = %v, want ErrPayPalOutcomeUnknown", err)
	}
	assertDraftState(t, ledger, reserved.OperationID, "unknown")
	if creator.calls != 1 || creator.readbackCalls != 0 || creator.searchCalls != 1 {
		t.Fatalf("zero-match calls = create %d search %d readback %d, want 1/1/0", creator.calls, creator.searchCalls, creator.readbackCalls)
	}
}

func TestReconcileUnknownDraftMultipleMatchesRequireOwnerReview(t *testing.T) {
	ledger, reserved, creator, attemptID := prepareUnknownSyntheticDraft(t)
	creator.searchResponse = syntheticSearchResponse(reserved, "INV2-SYNTHETIC-001", "INV2-SYNTHETIC-002")
	if _, err := ledger.reconcileUnknownDraft(context.Background(), creator, attemptID, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrPayPalReconciliationReview) {
		t.Fatalf("reconcileUnknownDraft(multiple matches) error = %v, want ErrPayPalReconciliationReview", err)
	}
	assertDraftState(t, ledger, reserved.OperationID, "mismatch")
	if creator.calls != 1 || creator.readbackCalls != 0 || creator.searchCalls != 1 {
		t.Fatalf("multiple-match calls = create %d search %d readback %d, want 1/1/0", creator.calls, creator.searchCalls, creator.readbackCalls)
	}
	var receipts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM receipts WHERE attempt_id=?`, attemptID).Scan(&receipts); err != nil {
		t.Fatalf("count multiple-match outcome receipts: %v", err)
	}
	if receipts != 1 {
		t.Fatalf("multiple-match outcome receipts = %d, want 1 terminal mismatch receipt", receipts)
	}
}

func TestReconcileUnknownDraftUnavailableSearchStaysUnknown(t *testing.T) {
	ledger, reserved, creator, attemptID := prepareUnknownSyntheticDraft(t)
	creator.searchError = errors.New("synthetic search unavailable")
	if _, err := ledger.reconcileUnknownDraft(context.Background(), creator, attemptID, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("reconcileUnknownDraft(search unavailable) error = %v, want ErrPayPalOutcomeUnknown", err)
	}
	assertDraftState(t, ledger, reserved.OperationID, "unknown")
	var unavailableEvents int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM history_events WHERE entity_id=? AND event_kind='provider.search_unavailable'`, attemptID).Scan(&unavailableEvents); err != nil {
		t.Fatalf("count unavailable-search history events: %v", err)
	}
	if unavailableEvents != 1 || creator.readbackCalls != 0 {
		t.Fatalf("unavailable search events/readbacks = %d/%d, want 1/0", unavailableEvents, creator.readbackCalls)
	}
}

func TestReconcileUnknownDraftRequiresMatchingAccountIdentity(t *testing.T) {
	ledger, reserved, creator, attemptID := prepareUnknownSyntheticDraft(t)
	if _, err := ledger.reconcileUnknownDraft(context.Background(), creator, attemptID, "paypal-sandbox:other-merchant"); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("reconcileUnknownDraft(other account) error = %v, want ErrDraftNotReady", err)
	}
	assertDraftState(t, ledger, reserved.OperationID, "unknown")
	if creator.searchCalls != 0 {
		t.Fatalf("search calls after account identity mismatch = %d, want 0", creator.searchCalls)
	}
}

func TestReconcileUnknownOperationFindsSingleCurrentAttemptByOperationID(t *testing.T) {
	ledger, reserved, creator, _ := prepareUnknownSyntheticDraft(t)
	creator.searchResponse = syntheticSearchResponse(reserved, "INV2-SYNTHETIC-001")
	invoice, err := ledger.reconcileUnknownOperation(context.Background(), creator, reserved.OperationID, "paypal-sandbox:synthetic-merchant")
	if err != nil {
		t.Fatalf("reconcileUnknownOperation(single exact match) error = %v, want nil", err)
	}
	if invoice.ID != "INV2-SYNTHETIC-001" || creator.calls != 1 || creator.searchCalls != 1 || creator.readbackCalls != 1 {
		t.Fatalf("operation reconciliation result/calls = %q create %d search %d readback %d; want one prior create, one search, one readback", invoice.ID, creator.calls, creator.searchCalls, creator.readbackCalls)
	}
	assertDraftState(t, ledger, reserved.OperationID, "verified")
}

func TestReconcileUnknownOperationRejectsIneligibleAndAmbiguousOperationWithoutProviderReads(t *testing.T) {
	ledger, reserved, creator, attemptID := prepareUnknownSyntheticDraft(t)
	if _, err := ledger.reconcileUnknownOperation(context.Background(), creator, "bad-id", "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("reconcileUnknownOperation(invalid ID) error = %v, want ErrDraftNotReady", err)
	}
	if _, err := ledger.reconcileUnknownOperation(context.Background(), creator, reserved.OperationID, "paypal-sandbox:other-merchant"); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("reconcileUnknownOperation(account mismatch) error = %v, want ErrDraftNotReady", err)
	}
	if creator.searchCalls != 0 || creator.readbackCalls != 0 {
		t.Fatalf("provider reads after ineligible reconciliation = search %d readback %d, want 0/0", creator.searchCalls, creator.readbackCalls)
	}
	if _, err := ledger.db.Exec(`UPDATE execution_attempts SET status='observed' WHERE attempt_id=?`, attemptID); err != nil {
		t.Fatalf("mark synthetic attempt observed: %v", err)
	}
	if _, err := ledger.db.Exec(`UPDATE operations SET execution_status='observed' WHERE operation_id=?`, reserved.OperationID); err != nil {
		t.Fatalf("mark synthetic operation observed: %v", err)
	}
	if _, err := ledger.reconcileUnknownOperation(context.Background(), creator, reserved.OperationID, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("reconcileUnknownOperation(non-unknown attempt) error = %v, want ErrDraftNotReady", err)
	}
	if creator.searchCalls != 0 {
		t.Fatalf("provider search calls for a non-unknown attempt = %d, want 0", creator.searchCalls)
	}
}

func prepareUnknownSyntheticDraft(t *testing.T) (*Ledger, reservedDraft, *recordingDraftCreator, string) {
	return prepareUnknownSyntheticDraftForAccount(t, "paypal-sandbox:synthetic-merchant")
}

func prepareUnknownSyntheticDraftForAccount(t *testing.T, accountIdentity string) (*Ledger, reservedDraft, *recordingDraftCreator, string) {
	t.Helper()
	ledger, reserved, approval := prepareApprovedSyntheticDraftForAccount(t, accountIdentity)
	creator := &recordingDraftCreator{
		ledger: ledger, expectedPayload: reserved.Payload,
		createError: &paypalRequestError{operation: "draft creation", outcomeUnknown: true},
	}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, accountIdentity); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("synthetic ambiguous create error = %v, want ErrPayPalOutcomeUnknown", err)
	}
	creator.createError = nil
	var attemptID string
	if err := ledger.db.QueryRow(`SELECT attempt_id FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attemptID); err != nil {
		t.Fatalf("load synthetic unknown attempt ID: %v", err)
	}
	return ledger, reserved, creator, attemptID
}

func syntheticSearchResponse(reserved reservedDraft, invoiceIDs ...string) paypalInvoiceSearchResponse {
	response := paypalInvoiceSearchResponse{TotalItems: len(invoiceIDs), TotalPages: 1, Items: make([]paypalInvoiceSearchItem, len(invoiceIDs))}
	for index, invoiceID := range invoiceIDs {
		response.Items[index].ID = invoiceID
		response.Items[index].Status = "DRAFT"
		response.Items[index].Detail.InvoiceNumber = reserved.InvoiceNumber
	}
	return response
}

func assertDraftState(t *testing.T, ledger *Ledger, operationID, want string) {
	t.Helper()
	var attemptStatus, operationStatus string
	if err := ledger.db.QueryRow(`SELECT status FROM execution_attempts WHERE operation_id=?`, operationID).Scan(&attemptStatus); err != nil {
		t.Fatalf("read attempt status: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT execution_status FROM operations WHERE operation_id=?`, operationID).Scan(&operationStatus); err != nil {
		t.Fatalf("read operation status: %v", err)
	}
	if attemptStatus != want || operationStatus != want {
		t.Fatalf("attempt/operation status = %q/%q, want %q/%q", attemptStatus, operationStatus, want, want)
	}
}

func TestDispatchReadbackFailureLeavesUnknownAndReconciliationOnly(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload, readbackError: errors.New("synthetic readback unavailable")}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("dispatchDraft(readback unavailable) error = %v, want ErrPayPalOutcomeUnknown", err)
	}
	var attemptStatus, operationStatus string
	if err := ledger.db.QueryRow(`SELECT status FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attemptStatus); err != nil {
		t.Fatalf("read unknown attempt status: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT execution_status FROM operations WHERE operation_id=?`, reserved.OperationID).Scan(&operationStatus); err != nil {
		t.Fatalf("read unknown operation status: %v", err)
	}
	if attemptStatus != "unknown" || operationStatus != "unknown" {
		t.Fatalf("unknown readback status = %q/%q, want unknown/unknown", attemptStatus, operationStatus)
	}
}

func TestDispatchCreateResponseStorageFailureRemainsUnknownAndDoesNotRetry(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	if _, err := ledger.db.Exec(`CREATE TRIGGER fail_synthetic_create_observation BEFORE INSERT ON provider_observations
		WHEN NEW.observation_kind='create_response' BEGIN SELECT RAISE(ABORT, 'synthetic create observation storage failure'); END`); err != nil {
		t.Fatalf("create synthetic provider-observation failure trigger: %v", err)
	}
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce,
		"paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("dispatchDraft(create-response storage failure) error = %v, want ErrPayPalOutcomeUnknown", err)
	}
	if creator.calls != 1 || creator.readbackCalls != 0 {
		t.Fatalf("create/readback calls after create-response storage failure = %d/%d, want 1/0", creator.calls, creator.readbackCalls)
	}
	var attemptStatus, operationStatus string
	if err := ledger.db.QueryRow(`SELECT status FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attemptStatus); err != nil {
		t.Fatalf("read attempt after create-response storage failure: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT execution_status FROM operations WHERE operation_id=?`, reserved.OperationID).Scan(&operationStatus); err != nil {
		t.Fatalf("read operation after create-response storage failure: %v", err)
	}
	if attemptStatus != "unknown" || operationStatus != "unknown" {
		t.Fatalf("create-response storage failure status = %q/%q, want unknown/unknown", attemptStatus, operationStatus)
	}
	var observations, attempts, consumptions, receipts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM provider_observations WHERE attempt_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?)`, reserved.OperationID).Scan(&observations); err != nil {
		t.Fatalf("count observations after storage failure: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count attempts after storage failure: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, approval.ApprovalID).Scan(&consumptions); err != nil {
		t.Fatalf("count approval consumptions after storage failure: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM receipts WHERE attempt_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?)`, reserved.OperationID).Scan(&receipts); err != nil {
		t.Fatalf("count receipts after storage failure: %v", err)
	}
	if observations != 0 || attempts != 1 || consumptions != 1 || receipts != 0 {
		t.Fatalf("observations/attempts/consumptions/receipts = %d/%d/%d/%d, want 0/1/1/0", observations, attempts, consumptions, receipts)
	}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce,
		"paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatchDraft(replayed approval after storage failure) error = %v, want ErrApprovalRejected", err)
	}
	if creator.calls != 1 {
		t.Fatalf("create calls after replay following storage failure = %d, want 1", creator.calls)
	}
	verifyHistoryChain(t, ledger.db)
}

func TestDispatchBlocksOnMatchingSourcePendingExtraction(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	content := []byte("Synthetic side letter waiting for extraction.")
	digest := sha256.Sum256(content)
	if _, err := ledger.db.Exec(`INSERT INTO sources(source_id, filename, content_type, raw_bytes, byte_length, sha256,
		extraction_state, project_id, agreement_id, created_at)
		VALUES ('src_pending', 'pending.txt', 'text/plain; charset=utf-8', ?, ?, ?, 'pending', 'project-synthetic', 'agreement-synthetic', ?)`,
		content, len(content), hex.EncodeToString(digest[:]), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("insert synthetic pending matching source: %v", err)
	}
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("dispatchDraft(matching pending source) error = %v, want ErrDraftNotReady", err)
	}
	if creator.calls != 0 {
		t.Fatalf("transport calls while matching source extraction is pending = %d, want 0", creator.calls)
	}
}

func TestDispatchBlocksOnMatchingSourceFailedExtraction(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	content := []byte("Synthetic side letter whose extraction failed.")
	digest := sha256.Sum256(content)
	if _, err := ledger.db.Exec(`INSERT INTO sources(source_id, filename, content_type, raw_bytes, byte_length, sha256,
		extraction_state, project_id, agreement_id, created_at)
		VALUES ('src_failed', 'failed.txt', 'text/plain; charset=utf-8', ?, ?, ?, 'failed', 'project-synthetic', 'agreement-synthetic', ?)`,
		content, len(content), hex.EncodeToString(digest[:]), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("insert synthetic failed matching source: %v", err)
	}
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("dispatchDraft(matching failed source) error = %v, want ErrDraftNotReady", err)
	}
	if creator.calls != 0 {
		t.Fatalf("transport calls while matching source extraction has failed = %d, want 0", creator.calls)
	}
}

func TestDispatchBlocksOnUnresolvedSourceUntilItsScopeIsComplete(t *testing.T) {
	type scopeCase struct {
		name        string
		projectID   string
		agreementID string
	}
	type testCase struct {
		name        string
		state       string
		projectID   string
		agreementID string
	}
	scopes := []scopeCase{
		{name: "project known, agreement missing", projectID: "project-synthetic"},
		{name: "project missing, agreement known", agreementID: "agreement-other"},
		{name: "both scope fields missing"},
	}
	states := []string{"pending", "failed"}
	tests := make([]testCase, 0, len(scopes)*len(states))
	for _, scope := range scopes {
		for _, state := range states {
			tests = append(tests, testCase{name: scope.name + ", " + state, state: state, projectID: scope.projectID, agreementID: scope.agreementID})
		}
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
			content := []byte("Synthetic unresolved source with incomplete scope.")
			digest := sha256.Sum256(content)
			if _, err := ledger.db.Exec(`INSERT INTO sources(source_id, filename, content_type, raw_bytes, byte_length, sha256,
				extraction_state, project_id, agreement_id, created_at)
				VALUES ('src_incomplete_scope', 'unclassified.txt', 'text/plain; charset=utf-8', ?, ?, ?, ?, ?, ?, ?)`,
				content, len(content), hex.EncodeToString(digest[:]), test.state, test.projectID, test.agreementID, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
				t.Fatalf("insert synthetic %s source with incomplete scope: %v", test.state, err)
			}
			creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
			if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrDraftNotReady) {
				t.Fatalf("dispatchDraft(%s source with project %q and agreement %q) error = %v, want ErrDraftNotReady", test.state, test.projectID, test.agreementID, err)
			}
			if creator.calls != 0 {
				t.Errorf("transport calls with %s source scope %q/%q = %d, want 0", test.state, test.projectID, test.agreementID, creator.calls)
			}
			var attempts int
			if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil {
				t.Fatalf("count attempts after incomplete-scope block: %v", err)
			}
			if attempts != 0 {
				t.Errorf("execution attempts after incomplete-scope block = %d, want 0", attempts)
			}
			var consumptions int
			if err := ledger.db.QueryRow(`SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, approval.ApprovalID).Scan(&consumptions); err != nil {
				t.Fatalf("count approval consumptions after incomplete-scope block: %v", err)
			}
			if consumptions != 0 {
				t.Errorf("approval consumptions after incomplete-scope block = %d, want 0", consumptions)
			}
		})
	}
}

func TestReserveDraftFailsClosedForIncompleteEvidenceScope(t *testing.T) {
	tests := []struct {
		name            string
		evidenceProject string
		sourceProject   string
		sourceContract  string
		wantBlocked     bool
	}{
		{
			name:           "unscoped evidence is blocked by any unresolved source",
			sourceProject:  "project-other",
			sourceContract: "agreement-other",
			wantBlocked:    true,
		},
		{
			name:            "project-only evidence is blocked by every agreement in that project",
			evidenceProject: "project-synthetic",
			sourceProject:   "project-synthetic",
			sourceContract:  "agreement-other",
			wantBlocked:     true,
		},
		{
			name:            "unverified source IDs do not narrow unresolved scope",
			evidenceProject: "project-synthetic",
			sourceProject:   "project-other",
			sourceContract:  "agreement-other",
			wantBlocked:     true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ledger := seedSyntheticExecutionLedger(t, "", "")
			now := time.Now().UTC().Format(time.RFC3339Nano)
			assertionID := "ast_frontier_scope"
			evidenceContent := []byte("Synthetic accepted evidence for the incomplete-scope guard.")
			evidenceDigest := sha256.Sum256(evidenceContent)
			evidenceSHA := hex.EncodeToString(evidenceDigest[:])
			evidenceSource := SyntheticSessionSource{
				SourceID: "src_scope_evidence", Filename: "scope-evidence.txt", ContentType: "text/plain; charset=utf-8",
				Content: evidenceContent, ByteLength: len(evidenceContent), SHA256: evidenceSHA,
				ProjectID: test.evidenceProject, CreatedAt: now,
			}
			evidenceAssertion := SyntheticSessionAssertion{
				AssertionID: assertionID, Version: 1, ProjectID: test.evidenceProject,
				Predicate: "Hourly rate", Value: "150 USD per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
				OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_scope_evidence", SpanStartByte: 0,
				SpanEndByte: len(evidenceContent), SpanQuote: string(evidenceContent), SpanCreatedAt: now,
				SourceID: evidenceSource.SourceID, SourceSHA256: evidenceSHA, RecordedAt: now,
			}
			if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(context.Background(), evidenceSource,
				[]SyntheticSessionAssertion{evidenceAssertion}, "extracted", true); err != nil {
				t.Fatalf("import synthetic evidence source and assertion with scope %q/%q: %v", test.evidenceProject, "", err)
			}
			content := []byte("Synthetic unresolved source for incomplete-scope reservation test.")
			digest := sha256.Sum256(content)
			if _, err := ledger.db.Exec(`INSERT INTO sources(source_id, filename, content_type, raw_bytes, byte_length, sha256,
				extraction_state, project_id, agreement_id, created_at)
				VALUES ('src_scope_guard', 'scope-guard.txt', 'text/plain; charset=utf-8', ?, ?, ?, 'pending', ?, ?, ?)`,
				content, len(content), hex.EncodeToString(digest[:]), test.sourceProject, test.sourceContract, now); err != nil {
				t.Fatalf("insert synthetic pending source with scope %q/%q: %v", test.sourceProject, test.sourceContract, err)
			}
			_, err := ledger.reserveDraft(context.Background(), draftReservation{
				Input: testDraftInput(), AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
				Evidence: []assertionVersion{{AssertionID: assertionID, Version: 1}}, SyntheticOnlyConfirmed: true,
			})
			if test.wantBlocked && !errors.Is(err, ErrDraftNotReady) {
				t.Errorf("reserveDraft(evidence scope %q/%q, source scope %q/%q) error = %v, want ErrDraftNotReady",
					test.evidenceProject, "", test.sourceProject, test.sourceContract, err)
			}
			if !test.wantBlocked && err != nil {
				t.Errorf("reserveDraft(evidence scope %q/%q, unrelated source scope %q/%q) error = %v, want nil",
					test.evidenceProject, "", test.sourceProject, test.sourceContract, err)
			}
		})
	}
}

func TestDispatchBlocksUnresolvedSourceWithoutScopeProof(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	content := []byte("Synthetic fully scoped unrelated agreement waiting for extraction.")
	digest := sha256.Sum256(content)
	if _, err := ledger.db.Exec(`INSERT INTO sources(source_id, filename, content_type, raw_bytes, byte_length, sha256,
		extraction_state, project_id, agreement_id, created_at)
		VALUES ('src_unrelated_pending', 'other-agreement.txt', 'text/plain; charset=utf-8', ?, ?, ?, 'pending', 'project-other', 'agreement-other', ?)`,
		content, len(content), hex.EncodeToString(digest[:]), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("insert synthetic fully scoped unrelated pending source: %v", err)
	}
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrDraftEvidenceStale) {
		t.Fatalf("dispatchDraft(unverified source scope) error = %v, want stale-evidence denial", err)
	}
	if creator.calls != 0 || creator.sawCommittedEntry {
		t.Fatalf("transport calls/committed-entry observation with unverified source scope = %d/%t, want 0/false", creator.calls, creator.sawCommittedEntry)
	}
	readiness, err := ledger.ReadExactActionApprovalReadiness(context.Background(), reserved.OperationID)
	if err != nil || readiness.Status != "stale" || readiness.Current {
		t.Fatalf("exact approval readiness after unverified scope denial = %+v, %v; want stale and unusable", readiness, err)
	}
}

func TestDispatchBlocksSameAgreementPendingSourceInDifferentProjectWithoutProof(t *testing.T) {
	assertDispatchIgnoresUnresolvedSource(t, "src_other_project_pending", "pending", "project-other", "agreement-synthetic")
}

func TestDispatchBlocksSameAgreementFailedSourceInDifferentProjectWithoutProof(t *testing.T) {
	assertDispatchIgnoresUnresolvedSource(t, "src_other_project_failed", "failed", "project-other", "agreement-synthetic")
}

func TestDispatchBlocksSameProjectPendingSourceInDifferentAgreementWithoutProof(t *testing.T) {
	assertDispatchIgnoresUnresolvedSource(t, "src_other_agreement_pending", "pending", "project-synthetic", "agreement-other")
}

func TestDispatchBlocksSameProjectFailedSourceInDifferentAgreementWithoutProof(t *testing.T) {
	assertDispatchIgnoresUnresolvedSource(t, "src_other_agreement_failed", "failed", "project-synthetic", "agreement-other")
}

func assertDispatchIgnoresUnresolvedSource(t *testing.T, sourceID, state, projectID, agreementID string) {
	t.Helper()
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	content := []byte("Synthetic fully scoped unrelated source with " + state + " extraction.")
	digest := sha256.Sum256(content)
	if _, err := ledger.db.Exec(`INSERT INTO sources(source_id, filename, content_type, raw_bytes, byte_length, sha256,
		extraction_state, project_id, agreement_id, created_at)
		VALUES (?, 'unrelated-scope.txt', 'text/plain; charset=utf-8', ?, ?, ?, ?, ?, ?, ?)`,
		sourceID, content, len(content), hex.EncodeToString(digest[:]), state, projectID, agreementID, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("insert synthetic fully scoped unrelated source: %v", err)
	}
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrDraftEvidenceStale) {
		t.Fatalf("dispatchDraft(%s source without accepted scope proof %q/%q) error = %v, want stale-evidence denial", state, projectID, agreementID, err)
	}
	if creator.calls != 0 || creator.sawCommittedEntry {
		t.Fatalf("transport calls/committed-entry observation with %s source without proof = %d/%t, want 0/false", state, creator.calls, creator.sawCommittedEntry)
	}
	readiness, err := ledger.ReadExactActionApprovalReadiness(context.Background(), reserved.OperationID)
	if err != nil || readiness.Status != "stale" || readiness.Current {
		t.Fatalf("exact approval readiness after %s source without proof = %+v, %v; want stale and unusable", state, readiness, err)
	}
}

func TestDispatchIgnoresSameAgreementAssertionInDifferentProject(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	content := []byte("Synthetic other-project evidence says the rate is USD 240 per hour.")
	digest := sha256.Sum256(content)
	sourceSHA := hex.EncodeToString(digest[:])
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := ledger.db.Exec(`INSERT INTO sources(source_id, filename, content_type, raw_bytes, byte_length, sha256,
		extraction_state, project_id, agreement_id, created_at)
		VALUES ('src_other_project_assertion', 'other-project.txt', 'text/plain; charset=utf-8', ?, ?, ?, 'extracted', 'project-other', 'agreement-synthetic', ?)`,
		content, len(content), sourceSHA, now); err != nil {
		t.Fatalf("insert same-agreement source in another project: %v", err)
	}
	if _, err := ledger.db.Exec(`INSERT INTO source_spans(span_id, source_id, start_byte, end_byte, quote_text, created_at)
		VALUES ('spn_other_project_assertion', 'src_other_project_assertion', 0, ?, ?, ?)`, len(content), string(content), now); err != nil {
		t.Fatalf("insert same-agreement span in another project: %v", err)
	}
	if _, err := ledger.db.Exec(`INSERT INTO assertions(assertion_id, project_id, agreement_id, predicate, predicate_key,
		value_text, version, valid_from, valid_until, supersedes_assertion_id, owner_validation, evidence_span_id,
		source_id, source_sha256, recorded_at)
		VALUES ('ast_other_project', 'project-other', 'agreement-synthetic', 'Hourly rate', 'hourly rate', '240 USD per hour',
		1, '2026-01-01', '', NULL, 'accepted_by_owner', 'spn_other_project_assertion', 'src_other_project_assertion', ?, ?)`,
		sourceSHA, now); err != nil {
		t.Fatalf("insert same-agreement assertion in another project: %v", err)
	}
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); err != nil {
		t.Fatalf("dispatchDraft(assertion in different project) error = %v, want nil", err)
	}
	if creator.calls != 1 || !creator.sawCommittedEntry {
		t.Fatalf("transport calls/committed-entry observation with other-project assertion = %d/%t, want 1/true", creator.calls, creator.sawCommittedEntry)
	}
}

type recordingDraftCreator struct {
	ledger            *Ledger
	expectedPayload   []byte
	createError       error
	searchResponse    paypalInvoiceSearchResponse
	searchError       error
	calls             int
	searchCalls       int
	readbackCalls     int
	sawCommittedEntry bool
	mismatch          bool
	readbackError     error
}

func (f *recordingDraftCreator) createDraftPayload(_ context.Context, dispatch frozenDraftDispatch) (paypalInvoice, error) {
	f.calls++
	if f.createError != nil {
		return paypalInvoice{}, f.createError
	}
	if string(dispatch.Payload) != string(f.expectedPayload) {
		return paypalInvoice{}, errors.New("transport received bytes outside the frozen approval")
	}
	var attemptStatus, operationStatus string
	if err := f.ledger.db.QueryRow(`SELECT status FROM execution_attempts WHERE attempt_id=?`, dispatch.AttemptID).Scan(&attemptStatus); err != nil {
		return paypalInvoice{}, err
	}
	if err := f.ledger.db.QueryRow(`SELECT execution_status FROM operations WHERE operation_id=?`, dispatch.OperationID).Scan(&operationStatus); err != nil {
		return paypalInvoice{}, err
	}
	var consumed int
	if err := f.ledger.db.QueryRow(`SELECT count(*) FROM approval_consumptions WHERE approval_id=(SELECT approval_id FROM dispatch_decisions WHERE decision_id=?)`, dispatch.DecisionID).Scan(&consumed); err != nil {
		return paypalInvoice{}, err
	}
	f.sawCommittedEntry = attemptStatus == "may_have_sent" && operationStatus == "may_have_sent" && consumed == 1
	invoice := paypalInvoice{ID: "INV2-SYNTHETIC-001", Status: "DRAFT"}
	invoice.Detail.InvoiceNumber = dispatch.InvoiceNumber
	invoice.Detail.CurrencyCode = "USD"
	return invoice, nil
}

func (f *recordingDraftCreator) showInvoice(_ context.Context, invoiceID string) (paypalInvoice, error) {
	f.readbackCalls++
	if f.readbackError != nil {
		return paypalInvoice{}, f.readbackError
	}
	invoice := paypalInvoice{ID: invoiceID, Status: "DRAFT"}
	invoice.Detail.InvoiceNumber = "BHG-aaaaaaaaaaaaaaaaaaaa"
	invoice.Detail.InvoiceDate = "2026-11-01"
	invoice.Detail.CurrencyCode = "USD"
	invoice.Detail.Memo = "Synthetic BHG sandbox invoice"
	invoice.Detail.PaymentTerm.TermType = "DUE_ON_RECEIPT"
	invoice.Invoicer.EmailAddress = "alex@example.test"
	invoice.Invoicer.BusinessName = "Rivera Consulting"
	invoice.Invoicer.Name.GivenName = "Alex"
	invoice.Invoicer.Name.Surname = "Rivera"
	invoice.PrimaryRecipients = make([]struct {
		BillingInfo struct {
			EmailAddress string `json:"email_address"`
			Name         struct {
				GivenName string `json:"given_name"`
				Surname   string `json:"surname"`
			} `json:"name"`
		} `json:"billing_info"`
	}, 1)
	invoice.PrimaryRecipients[0].BillingInfo.EmailAddress = "jamie@example.test"
	invoice.PrimaryRecipients[0].BillingInfo.Name.GivenName = "Jamie"
	invoice.PrimaryRecipients[0].BillingInfo.Name.Surname = "Lee"
	invoice.Items = make([]struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Quantity    string `json:"quantity"`
		UnitAmount  struct {
			CurrencyCode string `json:"currency_code"`
			Value        string `json:"value"`
		} `json:"unit_amount"`
		UnitOfMeasure string `json:"unit_of_measure"`
	}, 1)
	invoice.Items[0].Name = "Synthetic consulting services"
	invoice.Items[0].Quantity = "1"
	invoice.Items[0].UnitAmount.CurrencyCode = "USD"
	invoice.Items[0].UnitAmount.Value = "150.00"
	invoice.Items[0].UnitOfMeasure = "QUANTITY"
	invoice.Amount.CurrencyCode = "USD"
	invoice.Amount.Value = "150.00"
	if f.mismatch {
		invoice.Amount.Value = "999.00"
	}
	return invoice, nil
}

func (f *recordingDraftCreator) searchInvoices(_ context.Context, criteria paypalInvoiceSearchCriteria) (paypalInvoiceSearchResponse, error) {
	f.searchCalls++
	if criteria.InvoiceNumber != "BHG-aaaaaaaaaaaaaaaaaaaa" || criteria.RecipientEmail != "jamie@example.test" || criteria.CurrencyCode != "USD" || criteria.TotalAmount != "150.00" {
		return paypalInvoiceSearchResponse{}, errors.New("search criteria did not match the frozen synthetic draft")
	}
	if f.searchError != nil {
		return paypalInvoiceSearchResponse{}, f.searchError
	}
	return f.searchResponse, nil
}

func prepareApprovedSyntheticDraft(t *testing.T) (*Ledger, reservedDraft, draftApproval) {
	return prepareApprovedSyntheticDraftForAccount(t, "paypal-sandbox:synthetic-merchant")
}

func prepareApprovedSyntheticDraftForAccount(t *testing.T, accountIdentity string) (*Ledger, reservedDraft, draftApproval) {
	t.Helper()
	ledger := seedSyntheticExecutionLedger(t, "", "")
	input := testDraftInput()
	reserved, err := ledger.reserveDraft(context.Background(), draftReservation{
		Input: input, AccountIdentity: accountIdentity, PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserveDraft(synthetic terms): %v", err)
	}
	proof, err := syntheticDraftOwnerProof(context.Background(), ledger, reserved.OperationID)
	if err != nil {
		t.Fatalf("create test-only exact owner proof: %v", err)
	}
	approval, err := ledger.approveDraftWithVerifiedOwnerAction(context.Background(), reserved.OperationID, time.Now().UTC().Add(5*time.Minute), proof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("approveDraftWithVerifiedOwnerAction(synthetic operation): %v", err)
	}
	if err := seedSyntheticDispatchGateFixtures(context.Background(), ledger.db, reserved.OperationID); err != nil {
		t.Fatalf("seed synthetic gate receipt fixtures: %v", err)
	}
	return ledger, reserved, approval
}

func seedSyntheticExecutionLedger(t *testing.T, originalValidUntil, successorValidFrom string) *Ledger {
	t.Helper()
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger(synthetic draft path) error = %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	now := time.Now().UTC().Format(time.RFC3339Nano)
	policyDigest := strings.Repeat("c", 64)
	if _, err := ledger.db.Exec(`INSERT INTO policies(policy_id, version, canonical_json, sha256, recorded_at)
		VALUES ('policy_draft_test', 1, '{}', ?, ?)`, policyDigest, now); err != nil {
		t.Fatalf("insert synthetic policy: %v", err)
	}
	content := []byte("Synthetic agreement evidence supports the draft.")
	sourceDigest := sha256.Sum256(content)
	sourceSHA := hex.EncodeToString(sourceDigest[:])
	source := SyntheticSessionSource{
		SourceID: "src_synthetic", Filename: "agreement.txt", ContentType: "text/plain; charset=utf-8",
		Content: content, ByteLength: len(content), SHA256: sourceSHA,
		ProjectID: "project-synthetic", AgreementID: "agreement-synthetic", CreatedAt: now,
	}
	if _, err := ledger.ImportSyntheticSessionSource(context.Background(), source, "extracted", true); err != nil {
		t.Fatalf("ImportSyntheticSessionSource(synthetic evidence): %v", err)
	}
	assertion := SyntheticSessionAssertion{
		AssertionID: "ast_synthetic", Version: 1, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		Predicate: "Hourly rate", Value: "150 USD per hour", ValidFrom: "2026-01-01", ValidUntil: originalValidUntil,
		OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_synthetic", SpanStartByte: 0,
		SpanEndByte: len(content), SpanQuote: string(content), SpanCreatedAt: now,
		SourceID: "src_synthetic", SourceSHA256: sourceSHA, RecordedAt: now,
	}
	if _, err := ledger.ImportSyntheticSessionAssertions(context.Background(), source.SourceID, []SyntheticSessionAssertion{assertion}, true); err != nil {
		t.Fatalf("ImportSyntheticSessionAssertions(synthetic evidence): %v", err)
	}
	if successorValidFrom != "" {
		successor := SyntheticSessionAssertion{
			AssertionID: "ast_successor", Version: 2, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
			Predicate: "Hourly rate", Value: "175 USD per hour", ValidFrom: successorValidFrom,
			OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_synthetic", SpanStartByte: 0,
			SpanEndByte: len(content), SpanQuote: string(content), SpanCreatedAt: now,
			SourceID: "src_synthetic", SourceSHA256: sourceSHA, RecordedAt: now,
		}
		if _, err := ledger.ImportSyntheticSessionAssertions(context.Background(), source.SourceID, []SyntheticSessionAssertion{successor}, true); err != nil {
			t.Fatalf("import synthetic independent claim starting %q: %v", successorValidFrom, err)
		}
	}
	return ledger
}

var _ draftCreator = (*recordingDraftCreator)(nil)
