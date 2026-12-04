package execution

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fixedPayPalQualificationAssessor struct {
	assessment PayPalQualificationEvidenceAssessment
}

func (assessor fixedPayPalQualificationAssessor) AssessLatestEvidence(context.Context) PayPalQualificationEvidenceAssessment {
	return assessor.assessment
}

type countingPayPalQualificationAssessor struct {
	assessment PayPalQualificationEvidenceAssessment
	calls      int
}

func (assessor *countingPayPalQualificationAssessor) AssessLatestEvidence(context.Context) PayPalQualificationEvidenceAssessment {
	assessor.calls++
	return assessor.assessment
}

func TestPayPalQualificationEvidenceBlocksMissingStaleMismatchedAndUnknown(t *testing.T) {
	now := time.Date(2026, time.November, 11, 15, 0, 0, 0, time.UTC)
	build := PayPalQualificationBuildIdentity{
		Commit: "0123456789abcdef0123456789abcdef01234567", ExecutableSHA256: strings.Repeat("a", 64), APIContractVersion: 7,
	}
	binding := PayPalQualificationEvidenceBinding{
		Build: build, AccountReference: "acct-0123456789abcdef", CredentialFingerprintSHA256: strings.Repeat("b", 64),
		Operation: paypalQualificationOperation, IdentityCheckID: "identity-1", ScopeCheckID: "scope-1", InvoiceReadCheckID: "read-1",
	}
	runID := "pqr_0123456789abcdef0123456789abcdef"
	run := PayPalSandboxQualificationRunSummary{
		RunID: runID, State: "candidate_pass", OperationID: "op_" + strings.Repeat("1", 32), PayloadSHA256: strings.Repeat("c", 64),
		AccountReference: binding.AccountReference, Build: build, InvoiceAPICalls: 5, MaxPossibleDrafts: 2,
		ProviderStateChangeAttempted: true, AdapterGate: "not_qualified", ReceiptReference: "paypal-sandbox-qualification:" + runID,
		ReceiptIntegrityVerified: true, Finished: true, UpdatedAt: now.Add(-time.Minute), Steps: validQualificationObservationSteps(),
		CapabilityObservation: PayPalSandboxCapabilityObservation{
			Status: paypalQualificationObserved, IntegrationMode: paypalQualificationDirectMode, Operation: binding.Operation,
			OperationID: "op_" + strings.Repeat("1", 32), PayloadSHA256: strings.Repeat("c", 64),
			IdentityAccountType: "BUSINESS", AccountReference: binding.AccountReference,
			CredentialFingerprintSHA256: binding.CredentialFingerprintSHA256,
			IdentityCheckID:             binding.IdentityCheckID, ScopeCheckID: binding.ScopeCheckID, InvoiceReadCheckID: binding.InvoiceReadCheckID,
			ReceiptReference: "paypal-sandbox-qualification:" + runID, EvidenceSHA256: strings.Repeat("d", 64),
			MerchantRoleEvidence: paypalQualificationRoleMissing,
		},
	}

	merchantMismatch := run
	merchantMismatch.AccountReference = "acct-fedcba9876543210"
	merchantMismatch.CapabilityObservation.AccountReference = merchantMismatch.AccountReference
	buildMismatch := run
	buildMismatch.Build.Commit = "fedcba9876543210fedcba9876543210fedcba98"
	appMismatch := run
	appMismatch.CapabilityObservation.CredentialFingerprintSHA256 = strings.Repeat("e", 64)
	operationMismatch := run
	operationMismatch.CapabilityObservation.Operation = "invoice.search"
	operationIDMismatch := run
	operationIDMismatch.CapabilityObservation.OperationID = "op_" + strings.Repeat("2", 32)
	payloadMismatch := run
	payloadMismatch.CapabilityObservation.PayloadSHA256 = strings.Repeat("e", 64)
	stale := run
	stale.UpdatedAt = now.Add(-paypalQualificationEvidenceMaxAge - time.Minute)
	unknown := run
	unknown.State = "unknown"
	unknown.Finished = false
	unreadableNewer := run
	unreadableNewer.State = "receipt_integrity_failed"
	unreadableNewer.ReceiptIntegrityVerified = false
	unreadableNewer.Finished = false
	unreadableNewer.UpdatedAt = now.Add(time.Minute)

	tests := []struct {
		name string
		runs PayPalSandboxQualificationRuns
		want string
	}{
		{name: "missing", runs: PayPalSandboxQualificationRuns{ReadOnly: true}, want: paypalQualificationEvidenceMissing},
		{name: "stale", runs: PayPalSandboxQualificationRuns{ReadOnly: true, Runs: []PayPalSandboxQualificationRunSummary{stale}}, want: paypalQualificationEvidenceStale},
		{name: "unknown", runs: PayPalSandboxQualificationRuns{ReadOnly: true, Runs: []PayPalSandboxQualificationRunSummary{unknown}}, want: paypalQualificationEvidenceUnknown},
		{name: "merchant mismatch", runs: PayPalSandboxQualificationRuns{ReadOnly: true, Runs: []PayPalSandboxQualificationRunSummary{merchantMismatch}}, want: paypalQualificationEvidenceMismatched},
		{name: "build mismatch", runs: PayPalSandboxQualificationRuns{ReadOnly: true, Runs: []PayPalSandboxQualificationRunSummary{buildMismatch}}, want: paypalQualificationEvidenceMismatched},
		{name: "app mismatch", runs: PayPalSandboxQualificationRuns{ReadOnly: true, Runs: []PayPalSandboxQualificationRunSummary{appMismatch}}, want: paypalQualificationEvidenceMismatched},
		{name: "operation mismatch", runs: PayPalSandboxQualificationRuns{ReadOnly: true, Runs: []PayPalSandboxQualificationRunSummary{operationMismatch}}, want: paypalQualificationEvidenceMismatched},
		{name: "operation ID mismatch", runs: PayPalSandboxQualificationRuns{ReadOnly: true, Runs: []PayPalSandboxQualificationRunSummary{operationIDMismatch}}, want: paypalQualificationEvidenceMismatched},
		{name: "payload mismatch", runs: PayPalSandboxQualificationRuns{ReadOnly: true, Runs: []PayPalSandboxQualificationRunSummary{payloadMismatch}}, want: paypalQualificationEvidenceMismatched},
		{name: "current candidate", runs: PayPalSandboxQualificationRuns{ReadOnly: true, Runs: []PayPalSandboxQualificationRunSummary{run}}, want: paypalQualificationEvidenceCandidate},
		{name: "newer unreadable report blocks older candidate", runs: PayPalSandboxQualificationRuns{ReadOnly: true, Runs: []PayPalSandboxQualificationRunSummary{run, unreadableNewer}}, want: paypalQualificationEvidenceUnknown},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assessment := AssessPayPalQualificationEvidence(test.runs, binding, now)
			if assessment.Status != test.want {
				t.Fatalf("assessment status = %q, want %q (%s)", assessment.Status, test.want, assessment.Reason)
			}
			if assessment.DispatchGateEvaluation(now).Outcome == DispatchGateEvaluationQualified {
				t.Fatal("qualification evidence unexpectedly passed the adapter gate")
			}
			if test.name == "current candidate" &&
				(assessment.OperationID != run.OperationID || assessment.PayloadSHA256 != run.PayloadSHA256) {
				t.Fatalf("operation-scoped candidate binding = %s/%s, want %s/%s",
					assessment.OperationID, assessment.PayloadSHA256, run.OperationID, run.PayloadSHA256)
			}
		})
	}
}

func TestListRunsUnreadableNewerReportBlocksOlderCandidate(t *testing.T) {
	now := time.Date(2026, time.November, 11, 15, 0, 0, 0, time.UTC)
	build := PayPalQualificationBuildIdentity{
		Commit: "0123456789abcdef0123456789abcdef01234567", ExecutableSHA256: strings.Repeat("a", 64), APIContractVersion: 7,
	}
	binding := PayPalQualificationEvidenceBinding{
		Build: build, AccountReference: "acct-0123456789abcdef", CredentialFingerprintSHA256: strings.Repeat("b", 64),
		Operation: paypalQualificationOperation, IdentityCheckID: "identity-1", ScopeCheckID: "scope-1", InvoiceReadCheckID: "read-1",
	}
	olderCandidate := qualifiedCandidateRunForTest(binding, now.Add(-time.Hour))

	root := t.TempDir()
	newerRunID := "pqr_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	newerReceipt := filepath.Join(root, "runs", newerRunID, "receipt.jsonl")
	if err := os.MkdirAll(filepath.Dir(newerReceipt), 0o700); err != nil {
		t.Fatalf("create newer qualification run directory: %v", err)
	}
	if err := os.WriteFile(newerReceipt, []byte("{ unreadable receipt\n"), 0o600); err != nil {
		t.Fatalf("write unreadable newer qualification report: %v", err)
	}

	if _, err := (&PayPalSandboxQualification{Root: root}).ListRuns(context.Background(), 20); !errors.Is(err, ErrPayPalQualificationReceipt) {
		t.Fatalf("ListRuns(unreadable newer report) error = %v, want fail-closed receipt error", err)
	}
	runs := PayPalSandboxQualificationRuns{ReadOnly: true, Runs: []PayPalSandboxQualificationRunSummary{
		olderCandidate,
		{RunID: newerRunID, State: "receipt_integrity_failed", ReceiptIntegrityVerified: false, Finished: false, UpdatedAt: now.Add(time.Minute)},
	}}
	assessment := AssessPayPalQualificationEvidence(runs, binding, now)
	if assessment.Status != paypalQualificationEvidenceUnknown || assessment.RunID != newerRunID {
		t.Fatalf("assessment after newer unreadable report = %+v, want UNKNOWN for the unreadable run", assessment)
	}
}

func qualifiedCandidateRunForTest(binding PayPalQualificationEvidenceBinding, updatedAt time.Time) PayPalSandboxQualificationRunSummary {
	runID := "pqr_0123456789abcdef0123456789abcdef"
	return PayPalSandboxQualificationRunSummary{
		RunID: runID, State: "candidate_pass", OperationID: "op_" + strings.Repeat("1", 32), PayloadSHA256: strings.Repeat("c", 64),
		AccountReference: binding.AccountReference, Build: binding.Build, InvoiceAPICalls: 5, MaxPossibleDrafts: 2,
		ProviderStateChangeAttempted: true, AdapterGate: "not_qualified", ReceiptReference: "paypal-sandbox-qualification:" + runID,
		ReceiptIntegrityVerified: true, Finished: true, UpdatedAt: updatedAt, Steps: validQualificationObservationSteps(),
		CapabilityObservation: PayPalSandboxCapabilityObservation{
			Status: paypalQualificationObserved, IntegrationMode: paypalQualificationDirectMode, Operation: binding.Operation,
			OperationID: "op_" + strings.Repeat("1", 32), PayloadSHA256: strings.Repeat("c", 64),
			IdentityAccountType: "BUSINESS", AccountReference: binding.AccountReference,
			CredentialFingerprintSHA256: binding.CredentialFingerprintSHA256,
			IdentityCheckID:             binding.IdentityCheckID, ScopeCheckID: binding.ScopeCheckID, InvoiceReadCheckID: binding.InvoiceReadCheckID,
			ReceiptReference: "paypal-sandbox-qualification:" + runID, EvidenceSHA256: strings.Repeat("d", 64),
			MerchantRoleEvidence: paypalQualificationRoleMissing,
		},
	}
}

func validQualificationObservationSteps() []PayPalSandboxQualificationStep {
	sameProviderID := true
	readback := &paypalQualificationReadbackMatches{
		ProviderID: true, DraftStatus: true, Merchant: true, Recipient: true, InvoiceNumber: true,
		InvoiceDate: true, Currency: true, Memo: true, PaymentTerms: true, LineItems: true, Total: true,
	}
	return []PayPalSandboxQualificationStep{
		{Name: "initial_exact_search", Outcome: "passed", Attempts: 1, HTTPStatus: 200, ResultCount: 0},
		{Name: "create", Outcome: "passed", Attempts: 1, HTTPStatus: 201},
		{Name: "exact_readback", Outcome: "passed", Attempts: 1, HTTPStatus: 200, ReadbackMatches: readback},
		{Name: "same_key_idempotency_replay", Outcome: "passed", Attempts: 1, HTTPStatus: 201, SameProviderID: &sameProviderID},
		{Name: "final_exact_draft_search", Outcome: "passed", Attempts: 1, HTTPStatus: 200, ResultCount: 1},
	}
}

func TestPayPalQualificationEvidenceRequiresCreateAndSameIDReadback(t *testing.T) {
	var serverRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		serverRequests.Add(1)
	}))
	defer server.Close()

	now := time.Date(2026, time.November, 11, 15, 0, 0, 0, time.UTC)
	build := PayPalQualificationBuildIdentity{
		Commit: "0123456789abcdef0123456789abcdef01234567", ExecutableSHA256: strings.Repeat("a", 64), APIContractVersion: 7,
	}
	binding := PayPalQualificationEvidenceBinding{
		Build: build, AccountReference: "acct-0123456789abcdef", CredentialFingerprintSHA256: strings.Repeat("b", 64),
		Operation: paypalQualificationOperation, IdentityCheckID: "identity-1", ScopeCheckID: "scope-1", InvoiceReadCheckID: "read-1",
	}
	valid := qualifiedCandidateRunForTest(binding, now.Add(-time.Minute))
	withoutReadback := valid
	withoutReadback.Steps = []PayPalSandboxQualificationStep{
		valid.Steps[0], valid.Steps[1], valid.Steps[3], valid.Steps[4],
	}
	withoutReadback.InvoiceAPICalls = len(withoutReadback.Steps)
	wrongReadbackID := valid
	wrongReadbackID.Steps = append([]PayPalSandboxQualificationStep(nil), valid.Steps...)
	wrongReadback := *wrongReadbackID.Steps[2].ReadbackMatches
	wrongReadback.ProviderID = false
	wrongReadbackID.Steps[2].ReadbackMatches = &wrongReadback
	wrongReplayID := valid
	wrongReplayID.Steps = append([]PayPalSandboxQualificationStep(nil), valid.Steps...)
	sameProviderID := false
	wrongReplayID.Steps[3].SameProviderID = &sameProviderID

	for _, test := range []struct {
		name string
		run  PayPalSandboxQualificationRunSummary
	}{
		{name: "missing exact GET", run: withoutReadback},
		{name: "GET did not match created provider ID", run: wrongReadbackID},
		{name: "idempotency replay returned another provider ID", run: wrongReplayID},
	} {
		t.Run(test.name, func(t *testing.T) {
			assessment := AssessPayPalQualificationEvidence(
				PayPalSandboxQualificationRuns{ReadOnly: true, Runs: []PayPalSandboxQualificationRunSummary{test.run}},
				binding, now,
			)
			if assessment.Status != paypalQualificationEvidenceMismatched {
				t.Fatalf("assessment = %+v, want mismatched candidate evidence", assessment)
			}
			if assessment.DispatchGateEvaluation(now).Outcome == DispatchGateEvaluationQualified {
				t.Fatal("incomplete qualification evidence unexpectedly passed the adapter gate")
			}
			client := &paypalClient{
				baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true,
				allowExternalRequests: true, requireQualificationEvidence: true,
				qualificationEvidence: fixedPayPalQualificationAssessor{assessment: assessment},
			}
			if _, err := client.createDraftPayload(context.Background(), frozenDispatchForInput(t, testDraftInput())); !errors.Is(err, ErrPayPalQualificationEvidenceBlocked) {
				t.Fatalf("createDraftPayload(incomplete qualification evidence) error = %v, want evidence blocked", err)
			}
		})
	}
	if requests := serverRequests.Load(); requests != 0 {
		t.Fatalf("incomplete qualification evidence sent %d provider requests, want zero", requests)
	}
}

func TestPayPalDraftQualificationGuardFailsClosedBeforeTransport(t *testing.T) {
	var serverRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		serverRequests.Add(1)
	}))
	defer server.Close()
	for _, status := range []string{
		paypalQualificationEvidenceMissing, paypalQualificationEvidenceStale,
		paypalQualificationEvidenceMismatched, paypalQualificationEvidenceUnknown,
		paypalQualificationEvidenceUnavailable, paypalQualificationEvidenceCandidate,
	} {
		client := &paypalClient{
			baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true,
			requireQualificationEvidence: true,
			qualificationEvidence:        fixedPayPalQualificationAssessor{assessment: PayPalQualificationEvidenceAssessment{Status: status}},
		}
		if _, err := client.createDraftPayload(context.Background(), frozenDispatchForInput(t, testDraftInput())); !errors.Is(err, ErrPayPalQualificationEvidenceBlocked) {
			t.Fatalf("status %q error = %v, want evidence-blocked", status, err)
		}
	}
	draft := frozenDispatchForInput(t, testDraftInput())
	client := &paypalClient{
		requireQualificationEvidence: true,
		qualificationEvidence: fixedPayPalQualificationAssessor{assessment: PayPalQualificationEvidenceAssessment{
			Status: paypalQualificationEvidenceCandidate, AccountReference: draft.AccountReference,
			OperationID: draft.OperationID, PayloadSHA256: draft.PayloadSHA256,
		}},
	}
	if err := client.checkDraftQualificationEvidence(context.Background(), "acct-fedcba9876543210", draft.OperationID, draft.PayloadSHA256); !errors.Is(err, ErrPayPalQualificationEvidenceBlocked) {
		t.Fatalf("wrong-merchant operation evidence error = %v, want evidence-blocked", err)
	}
	if err := client.checkDraftQualificationEvidence(context.Background(), draft.AccountReference, draft.OperationID, draft.PayloadSHA256); err != nil {
		t.Fatalf("exact operation and payload evidence error = %v, want nil", err)
	}
	for _, mismatch := range []struct {
		name       string
		operation  string
		payloadSHA string
	}{
		{name: "different operation", operation: "op_" + strings.Repeat("9", 32), payloadSHA: draft.PayloadSHA256},
		{name: "different payload", operation: draft.OperationID, payloadSHA: strings.Repeat("9", 64)},
	} {
		client.qualificationEvidence = fixedPayPalQualificationAssessor{assessment: PayPalQualificationEvidenceAssessment{
			Status: paypalQualificationEvidenceCandidate, AccountReference: draft.AccountReference,
			OperationID: mismatch.operation, PayloadSHA256: mismatch.payloadSHA,
		}}
		if err := client.checkDraftQualificationEvidence(context.Background(), draft.AccountReference, draft.OperationID, draft.PayloadSHA256); !errors.Is(err, ErrPayPalQualificationEvidenceBlocked) {
			t.Errorf("checkDraftQualificationEvidence(%s) = %v, want operation-scoped block", mismatch.name, err)
		}
	}
	client.qualificationEvidence = fixedPayPalQualificationAssessor{assessment: PayPalQualificationEvidenceAssessment{
		Status: paypalQualificationEvidenceCandidate, AccountReference: draft.AccountReference,
		OperationID: "op_" + strings.Repeat("9", 32), PayloadSHA256: strings.Repeat("9", 64),
	}}
	if _, err := client.createDraftPayload(context.Background(), draft); !errors.Is(err, ErrPayPalQualificationEvidenceBlocked) {
		t.Fatalf("createDraftPayload(later draft after $1 qualification) error = %v, want exact-operation evidence block", err)
	}
	if serverRequests.Load() != 0 {
		t.Fatalf("qualification-blocked draft sent %d requests, want 0", serverRequests.Load())
	}
}
