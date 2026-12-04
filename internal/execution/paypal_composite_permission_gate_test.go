package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPayPalCompositePermissionGateBlocksInvalidEvidenceWithoutProviderRequests(t *testing.T) {
	tests := []struct {
		name        string
		includeRead bool
		readTTL     time.Duration
		wrongSeller bool
		wantOutcome Outcome
	}{
		{name: "missing exact read", wantOutcome: EvidenceMissing},
		{name: "stale exact read", includeRead: true, readTTL: time.Nanosecond, wantOutcome: EvidenceStale},
		{name: "operation merchant mismatch", includeRead: true, readTTL: 10 * time.Minute, wrongSeller: true, wantOutcome: EvidenceWrongAccount},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service, _, transport, _, _ := newPayPalOperationProofPreparationFixture(t, test.includeRead, test.readTTL)
			seedCompositePermissionDraftSources(t, service.Ledger)

			credentialFingerprint := paypalCredentialFingerprint(syntheticPayPalClientID)
			accountFingerprint := payPalAccountFingerprint("synthetic-operation-proof-seller", credentialFingerprint)
			operationAccount := payPalOperationAccountIdentity(accountFingerprint)
			if test.wrongSeller {
				operationAccount = payPalOperationAccountIdentity(strings.Repeat("9", 64))
			}
			input := testDraftInput()
			input.OperationID = "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
			reserved, err := service.Ledger.reserveDraft(context.Background(), draftReservation{
				Input: input, AccountIdentity: operationAccount, PolicyID: "policy_draft_test", PolicyVersion: 1,
				Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
			})
			if err != nil {
				t.Fatalf("Ledger.reserveDraft(%q) error = %v, want nil", test.name, err)
			}

			now := time.Now().UTC()
			for attempt := 1; attempt <= 2; attempt++ {
				got, err := service.identityLinker.RecordCurrentPayPalCompositePermissionGateForDraft(
					context.Background(), reserved.OperationID, payPalCompositePermissionFreshnessPolicy(), now,
				)
				if err != nil {
					t.Fatalf("RecordCurrentPayPalCompositePermissionGateForDraft(%q, check %d) error = %v, want fail-closed evidence result", test.name, attempt, err)
				}
				if got.OperationID != reserved.OperationID || got.GateStatus != "not_qualified" || got.Outcome != test.wantOutcome ||
					got.GateReceipt == nil || !validReference(*got.GateReceipt, "dgr") || got.ProviderWritesEnabled {
					t.Fatalf("RecordCurrentPayPalCompositePermissionGateForDraft(%q, check %d) = %+v; want operation-bound %s blocker receipt and writes disabled", test.name, attempt, got, test.wantOutcome)
				}
			}
			if transport.calls != 0 {
				t.Fatalf("invalid composite evidence %q made %d fake provider HTTP calls; want zero", test.name, transport.calls)
			}
			ledgerPath := service.Ledger.path
			ownerID := service.identityLinker.ownerID
			credentialProvider := service.identityLinker.credentialProvider
			if err := service.Ledger.Close(); err != nil {
				t.Fatalf("close composite permission ledger before reopen for %q: %v", test.name, err)
			}
			reopened, err := openSyntheticLedger(ledgerPath)
			if err != nil {
				t.Fatalf("reopen composite permission ledger for %q: %v", test.name, err)
			}
			t.Cleanup(func() { _ = reopened.Close() })
			reopenedLinker, err := NewPayPalSandboxIdentityLinkerWithCredentialProviderAt(
				reopened, ownerID, credentialProvider, syntheticPayPalRedirect,
			)
			if err != nil {
				t.Fatalf("reopen protected composite permission verifier for %q: %v", test.name, err)
			}
			for attempt := 1; attempt <= 2; attempt++ {
				got, err := reopenedLinker.RecordCurrentPayPalCompositePermissionGateForDraft(
					context.Background(), reserved.OperationID, payPalCompositePermissionFreshnessPolicy(), now,
				)
				if err != nil || got.GateStatus != "not_qualified" || got.Outcome != test.wantOutcome || got.GateReceipt == nil ||
					!validReference(*got.GateReceipt, "dgr") || got.ProviderWritesEnabled {
					t.Fatalf("reopened provider-permission check %q (attempt %d) = %+v, %v; want same durable blocked result and no provider replay", test.name, attempt, got, err)
				}
			}
			var authorizationStatus, executionStatus, providerPermissionStatus string
			var approvals, consumptions, gateReceipts, attempts int
			if err := reopened.db.QueryRow(`SELECT authorization_status, execution_status FROM operations WHERE operation_id=?`,
				reserved.OperationID).Scan(&authorizationStatus, &executionStatus); err != nil {
				t.Fatalf("read reopened operation state for %q: %v", test.name, err)
			}
			for _, check := range []struct {
				query       string
				destination *int
			}{
				{`SELECT count(*) FROM approvals WHERE operation_id=?`, &approvals},
				{`SELECT count(*) FROM approval_consumptions WHERE approval_id IN (SELECT approval_id FROM approvals WHERE operation_id=?)`, &consumptions},
				{`SELECT count(*) FROM dispatch_gate_receipts WHERE operation_id=? AND gate_code='provider_permission'`, &gateReceipts},
				{`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, &attempts},
			} {
				if err := reopened.db.QueryRow(check.query, reserved.OperationID).Scan(check.destination); err != nil {
					t.Fatalf("read reopened receipt/attempt state for %q: %v", test.name, err)
				}
			}
			if err := reopened.db.QueryRow(`SELECT gate_status FROM operation_gate_state WHERE operation_id=? AND gate_code=?`,
				reserved.OperationID, gateProviderPermission).Scan(&providerPermissionStatus); err != nil {
				t.Fatalf("read reopened provider_permission status for %q: %v", test.name, err)
			}
			if authorizationStatus != "pending" || executionStatus != "draft" || providerPermissionStatus != "blocked" || approvals != 0 || consumptions != 0 || gateReceipts != 4 || attempts != 0 {
				t.Fatalf("reopened blocked operation %q state = %s/%s, permission gate %q, approvals/consumptions/gate receipts/attempts %d/%d/%d/%d; want pending/draft, blocked, 0/0/4/0",
					test.name, authorizationStatus, executionStatus, providerPermissionStatus, approvals, consumptions, gateReceipts, attempts)
			}
		})
	}
}

func seedCompositePermissionDraftSources(t *testing.T, ledger *Ledger) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	policyDigest := strings.Repeat("c", 64)
	if _, err := ledger.db.Exec(`INSERT INTO policies(policy_id, version, canonical_json, sha256, recorded_at)
		VALUES ('policy_draft_test', 1, '{}', ?, ?)`, policyDigest, now); err != nil {
		t.Fatalf("insert policy for composite permission operation: %v", err)
	}
	content := []byte("Synthetic agreement evidence supports the draft.")
	sourceSHA := sha256.Sum256(content)
	source := SyntheticSessionSource{
		SourceID: "src_synthetic", Filename: "agreement.txt", ContentType: "text/plain; charset=utf-8",
		Content: content, ByteLength: len(content), SHA256: hex.EncodeToString(sourceSHA[:]),
		ProjectID: "project-synthetic", AgreementID: "agreement-synthetic", CreatedAt: now,
	}
	if _, err := ledger.ImportSyntheticSessionSource(ctx, source, "extracted", true); err != nil {
		t.Fatalf("ImportSyntheticSessionSource(composite permission fixture) error = %v, want nil", err)
	}
	assertion := SyntheticSessionAssertion{
		AssertionID: "ast_synthetic", Version: 1, ProjectID: source.ProjectID, AgreementID: source.AgreementID,
		Predicate: "Hourly rate", Value: "150 USD per hour", ValidFrom: "2026-01-01",
		OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_synthetic", SpanStartByte: 0,
		SpanEndByte: len(content), SpanQuote: string(content), SpanCreatedAt: now,
		SourceID: source.SourceID, SourceSHA256: source.SHA256, RecordedAt: now,
	}
	if _, err := ledger.ImportSyntheticSessionAssertions(ctx, source.SourceID, []SyntheticSessionAssertion{assertion}, true); err != nil {
		t.Fatalf("ImportSyntheticSessionAssertions(composite permission fixture) error = %v, want nil", err)
	}
}

func TestPayPalCompositePermissionGateQualifiesOnlyProviderPermissionForExactDraft(t *testing.T) {
	service, _, transport, _, checkedAt := newPayPalOperationProofPreparationFixture(t, true, 10*time.Minute)
	seedCompositePermissionDraftSources(t, service.Ledger)
	credentialFingerprint := paypalCredentialFingerprint(syntheticPayPalClientID)
	accountFingerprint := payPalAccountFingerprint("synthetic-operation-proof-seller", credentialFingerprint)
	input := testDraftInput()
	input.OperationID = "op_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	reserved, err := service.Ledger.reserveDraft(context.Background(), draftReservation{
		Input: input, AccountIdentity: payPalOperationAccountIdentity(accountFingerprint), PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("Ledger.reserveDraft(matching composite permission operation) error = %v, want nil", err)
	}
	result, err := service.identityLinker.RecordCurrentPayPalCompositePermissionGateForDraft(
		context.Background(), reserved.OperationID, payPalCompositePermissionFreshnessPolicy(), checkedAt,
	)
	if err != nil || result.OperationID != reserved.OperationID || result.GateStatus != "qualified" ||
		result.Outcome != EvidenceSufficient || result.GateReceipt == nil || result.ProviderWritesEnabled ||
		!isSHA256Hex(result.EvidenceSHA256) || result.EvidenceReceiptID == "" || transport.calls != 0 {
		t.Fatalf("RecordCurrentPayPalCompositePermissionGateForDraft(matching exact operation) = %+v, %v with %d HTTP calls; want one qualified operation-bound gate, writes disabled, and zero provider requests", result, err, transport.calls)
	}
	var qualifiedGates, attempts int
	var qualifiedGateCode string
	if err := service.Ledger.db.QueryRow(`SELECT count(*), COALESCE(MAX(gate_code),'') FROM operation_gate_state WHERE operation_id=? AND gate_status='passed'`, reserved.OperationID).Scan(&qualifiedGates, &qualifiedGateCode); err != nil {
		t.Fatalf("count qualified gates for exact operation: %v", err)
	}
	if err := service.Ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count attempts before separate exact-action approval: %v", err)
	}
	if qualifiedGates != 1 || qualifiedGateCode != gateProviderPermission || attempts != 0 {
		t.Fatalf("matching composite permission operation produced %d passed gate %q and %d attempts; want only provider_permission and no attempt", qualifiedGates, qualifiedGateCode, attempts)
	}
}

func TestPayPalCreateRequiresFinalProviderPermissionRecheckWhenConfigured(t *testing.T) {
	dispatch := frozenDispatchForInput(t, testDraftInput())
	client := &paypalClient{requireProviderPermissionRecheck: true}
	if _, err := client.createDraftPayload(context.Background(), dispatch); err == nil || !strings.Contains(err.Error(), ErrPayPalQualificationEvidenceBlocked.Error()) {
		t.Fatalf("paypalClient.createDraftPayload(without final permission verifier) error = %v, want fail-closed permission blocker", err)
	}
}

func TestPayPalFinalProviderPermissionBlockIsDurableAndNotReplayed(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	var requests int
	fakeProvider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		t.Errorf("final provider-permission refusal reached fake provider: %s %s; want zero HTTP requests", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer fakeProvider.Close()
	client := &paypalClient{
		baseURL: fakeProvider.URL, httpClient: fakeProvider.Client(), allowExternalRequests: true,
		testOnlyProviderTransport: true, requireProviderPermissionRecheck: true,
		providerPermissionRecheck: func(context.Context, frozenDraftDispatch) error {
			return ErrPayPalQualificationEvidenceBlocked
		},
	}
	_, err := ledger.dispatchDraft(context.Background(), client, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity)
	if !errors.Is(err, ErrPayPalQualificationEvidenceBlocked) {
		t.Fatalf("Ledger.dispatchDraft(final provider-permission block) error = %v, want ErrPayPalQualificationEvidenceBlocked", err)
	}
	if requests != 0 {
		t.Fatalf("PayPal invoice POSTs after final provider-permission refusal = %d, want zero", requests)
	}
	var authorizationStatus, executionStatus, attemptStatus string
	var attempts, createObservations, consumptions int
	if err := ledger.db.QueryRow(`SELECT authorization_status, execution_status FROM operations WHERE operation_id=?`, reserved.OperationID).
		Scan(&authorizationStatus, &executionStatus); err != nil {
		t.Fatalf("read operation after final provider-permission refusal: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT status FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attemptStatus); err != nil {
		t.Fatalf("read attempt after final provider-permission refusal: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count attempts after final provider-permission refusal: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM provider_observations WHERE observation_kind='create_response' AND attempt_id IN
		(SELECT attempt_id FROM execution_attempts WHERE operation_id=?)`, reserved.OperationID).Scan(&createObservations); err != nil {
		t.Fatalf("count create observations after final provider-permission refusal: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, approval.ApprovalID).Scan(&consumptions); err != nil {
		t.Fatalf("count approval consumption after final provider-permission refusal: %v", err)
	}
	if authorizationStatus != "consumed" || executionStatus != "failed_definitive" || attemptStatus != "failed_definitive" || attempts != 1 || createObservations != 0 || consumptions != 1 {
		t.Fatalf("final permission refusal ledger state = %s/%s, attempt %q, attempts/create-observations/consumptions %d/%d/%d; want consumed/failed_definitive, 1/0/1",
			authorizationStatus, executionStatus, attemptStatus, attempts, createObservations, consumptions)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close ledger before final-boundary refusal reopen: %v", err)
	}
	reopened, err := openSyntheticLedger(ledger.path)
	if err != nil {
		t.Fatalf("reopen ledger after final provider-permission refusal: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	_, replayErr := reopened.dispatchDraft(context.Background(), client, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity)
	if !errors.Is(replayErr, ErrApprovalRejected) || requests != 0 {
		t.Fatalf("Ledger.dispatchDraft(reopened consumed approval) error = %v with %d requests; want approval rejection and zero requests", replayErr, requests)
	}
	if err := reopened.db.QueryRow(`SELECT status FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attemptStatus); err != nil || attemptStatus != "failed_definitive" {
		t.Fatalf("reopened final-boundary attempt status = %q, %v; want failed_definitive retained without replay", attemptStatus, err)
	}
}
