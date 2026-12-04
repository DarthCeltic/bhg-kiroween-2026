package execution

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

type syntheticMerchantAuthorityVerifier struct{}

func (syntheticMerchantAuthorityVerifier) VerifyOwnerAssertion(_ context.Context, challenge string, assertion []byte) ([]byte, error) {
	if challenge == "" || string(assertion) != "synthetic-owner-presence" {
		return nil, errors.New("synthetic owner assertion did not match the challenge")
	}
	return []byte("synthetic-owner-authenticator-credential"), nil
}

func TestPayPalMerchantAuthorityOwnerActionPersistsVerifiedExactReceiptButDoesNotQualifyGate(t *testing.T) {
	ctx := context.Background()
	ledger, provider, linker, target := newPayPalPermissionAssessmentServiceFixture(t)
	checkedAt := time.Now().UTC().Add(-time.Minute)
	seedPayPalMerchantAuthorityPrerequisites(t, ledger, target, checkedAt, true)
	policy := testFreshnessPolicy()

	action, err := linker.PreparePayPalMerchantAuthorityAction(ctx, policy)
	if err != nil {
		t.Fatalf("PreparePayPalMerchantAuthorityAction() error = %v", err)
	}
	if action.Operation != PermissionInvoiceDraftCreate || action.AccountIdentity != payPalAccountReference(target.AccountFingerprintSHA256) ||
		action.PolicyID != payPalMerchantAuthorityPolicyID || action.PolicyVersion != 1 {
		t.Fatalf("prepared owner action = %#v; want exact draft operation, opaque account, and versioned policy", action)
	}
	for _, private := range []string{target.AccountFingerprintSHA256, target.CredentialFingerprintSHA256, syntheticPayPalClientSecret} {
		if strings.Contains(action.ActionID+action.AccountIdentity+action.PayloadSHA256+action.EvidenceSHA256, private) {
			t.Errorf("owner action exposed private target/credential material %q", private)
		}
	}
	proof := mintSyntheticMerchantAuthorityProof(t, action)
	receipt, err := linker.RecordPayPalMerchantAuthority(ctx, action, proof, policy)
	if err != nil {
		t.Fatalf("RecordPayPalMerchantAuthority() error = %v", err)
	}
	if !payPalMerchantAuthorityReceiptIDPattern.MatchString(receipt.Reference.ReceiptID) ||
		receipt.State != PermissionGranted || receipt.AuthoritySource != payPalMerchantAuthoritySource ||
		receipt.Operation != PermissionInvoiceDraftCreate || receipt.Version != 1 ||
		receipt.IdentityReference.ReceiptID == "" || receipt.ScopeReference.ReceiptID == "" ||
		receipt.Reference.HistorySequence <= receipt.IdentityReference.HistorySequence ||
		receipt.Reference.HistorySequence <= receipt.ScopeReference.HistorySequence ||
		!receipt.ExpiresAt.After(receipt.CheckedAt) {
		t.Fatalf("persisted merchant-authority receipt = %#v; want exact linked, fresh append-only receipt", receipt)
	}
	verified, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verified.Verified {
		t.Fatalf("VerifyExecutionReceiptChain() = %#v, %v; want valid authority/history links", verified, err)
	}

	snapshot := linker.AssessCurrentPayPalConnectedAccountPermission(ctx, policy, time.Now().UTC())
	if snapshot.Assessment.Outcome != EvidenceMissing || snapshot.Assessment.ProviderWritesEnabled ||
		snapshot.GateStatus != payPalPermissionAssessmentGateNotQualified || snapshot.ProviderWritesEnabled {
		t.Fatalf("current permission assessment = %#v; want missing provider-origin merchant-role proof with gate/write closed", snapshot)
	}
	assessmentBlockers := strings.ToLower(snapshot.Assessment.Reason + " " + strings.Join(snapshot.Assessment.Blockers, " "))
	if !strings.Contains(assessmentBlockers, "paypal merchant-role evidence") ||
		!strings.Contains(assessmentBlockers, "exact linked sandbox account") ||
		!strings.Contains(assessmentBlockers, "invoice.draft.create") {
		t.Errorf("owner-attested assessment = %#v; want explicit missing exact-account/operation provider evidence", snapshot.Assessment)
	}
	providerAuthorityUnverified := false
	for _, sourceError := range snapshot.SourceErrors {
		if sourceError == (PayPalPermissionAssessmentSourceError{
			Source: PayPalPermissionSourceMerchantPermission, Code: PayPalPermissionErrorProviderAuthorityUnverified,
		}) {
			providerAuthorityUnverified = true
		}
	}
	if !providerAuthorityUnverified {
		t.Errorf("assessment source errors = %#v; want explicit disclosure that PayPal's external merchant role is unverified", snapshot.SourceErrors)
	}
	evaluation := linker.EvaluateCurrentPayPalPermissionGate(ctx, policy, time.Now().UTC())
	if evaluation.Outcome != DispatchGateEvaluationMissing ||
		!strings.Contains(strings.ToLower(evaluation.Reason), "local owner attestation") ||
		!strings.Contains(strings.ToLower(evaluation.Blocker), "verified provider-origin merchant-role receipt") ||
		!strings.Contains(strings.ToLower(evaluation.Blocker), "exact linked sandbox account") ||
		!strings.Contains(strings.ToLower(evaluation.Blocker), "invoice.draft.create") {
		t.Fatalf("EvaluateCurrentPayPalPermissionGate() with owner attestation = %#v; want missing exact-account provider-role proof", evaluation)
	}
	readiness := ReadDispatchReadiness()
	gate := dispatchGateForTest(t, &readiness, gateProviderPermission)
	if linker.ApplyCurrentPayPalPermissionGate(ctx, policy, time.Now().UTC(), gate) || gate.Status != "not_qualified" || readiness.ProviderWritesEnabled {
		t.Fatalf("owner-attested receipt changed gate/readiness: gate=%#v readiness=%#v", gate, readiness)
	}
	if provider.calls < 3 {
		t.Errorf("service-owned credential resolution calls = %d; expected action preparation, record revalidation, and advisory read", provider.calls)
	}
}

func TestPayPalMerchantAuthoritySyntheticLedgerReopenStillRequiresProviderOriginRole(t *testing.T) {
	ctx := context.Background()
	ledgerPath := filepath.Join(t.TempDir(), "merchant-authority-reopen.db")
	ledger, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("open synthetic SQLite ledger: %v", err)
	}
	t.Cleanup(func() {
		if ledger != nil {
			_ = ledger.Close()
		}
	})
	provider := newSyntheticPayPalCredentialProvider()
	linker, err := NewPayPalSandboxIdentityLinkerWithCredentialProviderAt(
		ledger, syntheticPayPalOwnerID, provider, syntheticPayPalRedirect,
	)
	if err != nil {
		t.Fatalf("construct synthetic identity linker: %v", err)
	}
	credentialFingerprint := paypalCredentialFingerprint(syntheticPayPalClientID)
	target := Target{
		Environment: SandboxEnvironment, CredentialFingerprintSHA256: credentialFingerprint,
		AccountFingerprintSHA256: payPalAccountFingerprint("synthetic-linked-merchant", credentialFingerprint),
	}
	policy := testFreshnessPolicy()
	seedPayPalMerchantAuthorityPrerequisites(t, ledger, target, time.Now().UTC().Add(-time.Minute), true)
	action, err := linker.PreparePayPalMerchantAuthorityAction(ctx, policy)
	if err != nil {
		t.Fatalf("prepare synthetic exact owner action: %v", err)
	}
	ownerReceipt, err := linker.RecordPayPalMerchantAuthority(
		ctx, action, mintSyntheticMerchantAuthorityProof(t, action), policy,
	)
	if err != nil {
		t.Fatalf("persist synthetic local owner receipt: %v", err)
	}
	if verified, err := ledger.VerifyExecutionReceiptChain(ctx); err != nil || !verified.Verified {
		t.Fatalf("verify history before reopen = %#v, %v; want valid synthetic receipt chain", verified, err)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close synthetic SQLite ledger: %v", err)
	}
	ledger = nil

	ledger, err = openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("reopen synthetic SQLite ledger: %v", err)
	}
	providerAfterRestart := newSyntheticPayPalCredentialProvider()
	linkerAfterRestart, err := NewPayPalSandboxIdentityLinkerWithCredentialProviderAt(
		ledger, syntheticPayPalOwnerID, providerAfterRestart, syntheticPayPalRedirect,
	)
	if err != nil {
		t.Fatalf("construct synthetic linker after reopen: %v", err)
	}
	clientConstructionCalls := 0
	linkerAfterRestart.newClient = func() (*paypalClient, string, error) {
		clientConstructionCalls++
		return nil, "", ErrPayPalCredentialUnavailable
	}
	if verified, err := ledger.VerifyExecutionReceiptChain(ctx); err != nil || !verified.Verified {
		t.Fatalf("verify history after reopen = %#v, %v; want retained synthetic receipt chain", verified, err)
	}
	var ownerReceiptCount int
	if err := ledger.db.QueryRowContext(ctx,
		`SELECT count(*) FROM paypal_merchant_authority_receipts WHERE receipt_id=? AND operation=?`,
		ownerReceipt.Reference.ReceiptID, PermissionInvoiceDraftCreate,
	).Scan(&ownerReceiptCount); err != nil || ownerReceiptCount != 1 {
		t.Fatalf("reopened local owner receipt count = %d, err %v; want exact persisted draft-create receipt", ownerReceiptCount, err)
	}
	var historyBefore int
	if err := ledger.db.QueryRowContext(ctx, "SELECT count(*) FROM history_events").Scan(&historyBefore); err != nil {
		t.Fatalf("count history before read-only gate check: %v", err)
	}

	evaluatedAt := time.Now().UTC()
	snapshot := linkerAfterRestart.AssessCurrentPayPalConnectedAccountPermission(ctx, policy, evaluatedAt)
	if snapshot.Assessment.Outcome != EvidenceMissing || snapshot.GateStatus != payPalPermissionAssessmentGateNotQualified ||
		snapshot.ProviderWritesEnabled || snapshot.Assessment.ProviderWritesEnabled || !snapshot.Assessment.ReadOnly {
		t.Fatalf("reopened provider-permission snapshot = %#v; want missing provider-origin role and closed writes", snapshot)
	}
	blockers := strings.ToLower(snapshot.Assessment.Reason + " " + strings.Join(snapshot.Assessment.Blockers, " "))
	if !strings.Contains(blockers, "local owner attestation") || !strings.Contains(blockers, "paypal merchant-role evidence") ||
		!strings.Contains(blockers, "invoice.draft.create") {
		t.Fatalf("reopened assessment blockers = %q; want local/provider distinction and exact draft operation", blockers)
	}
	evaluation := linkerAfterRestart.EvaluateCurrentPayPalPermissionGate(ctx, policy, evaluatedAt)
	if evaluation.Outcome != DispatchGateEvaluationMissing ||
		!strings.Contains(strings.ToLower(evaluation.Blocker), "verified provider-origin merchant-role receipt") {
		t.Fatalf("reopened provider-permission gate = %#v; want missing trusted provider-origin receipt", evaluation)
	}
	readiness := ReadDispatchReadiness()
	gate := dispatchGateForTest(t, &readiness, gateProviderPermission)
	if linkerAfterRestart.ApplyCurrentPayPalPermissionGate(ctx, policy, evaluatedAt, gate) || gate.Status != "not_qualified" ||
		gate.CheckedAt != nil || gate.EvidenceSHA256 != "" || readiness.ProviderWritesEnabled {
		t.Fatalf("reopened local owner approval qualified provider gate: gate=%#v readiness=%#v", gate, readiness)
	}
	if clientConstructionCalls != 0 {
		t.Fatalf("PayPal client construction after reopen = %d; want zero", clientConstructionCalls)
	}
	var historyAfter int
	if err := ledger.db.QueryRowContext(ctx, "SELECT count(*) FROM history_events").Scan(&historyAfter); err != nil {
		t.Fatalf("count history after read-only gate check: %v", err)
	}
	if historyAfter != historyBefore {
		t.Fatalf("read-only gate check changed history from %d to %d", historyBefore, historyAfter)
	}
}

func TestPayPalMerchantAuthorityPreparationAndCommitFailClosedOnMissingStaleOrChangedEvidence(t *testing.T) {
	tests := []struct {
		name          string
		seed          bool
		age           time.Duration
		invoiceRead   bool
		invoiceManage bool
		change        string
		want          error
	}{
		{name: "missing linked receipts", want: ErrPayPalMerchantAuthorityPrerequisite},
		{name: "stale identity", seed: true, age: 11 * time.Minute, invoiceRead: true, invoiceManage: true, want: ErrPayPalMerchantAuthorityPrerequisite},
		{name: "insufficient scope", seed: true, age: time.Minute, invoiceRead: true, invoiceManage: false, want: ErrPayPalMerchantAuthorityPrerequisite},
		{name: "changed merchant after exact preview", seed: true, age: time.Minute, invoiceRead: true, invoiceManage: true, change: "merchant", want: ErrPayPalMerchantAuthorityProof},
		{name: "changed app after exact preview", seed: true, age: time.Minute, invoiceRead: true, invoiceManage: true, change: "app", want: ErrPayPalMerchantAuthorityPrerequisite},
		{name: "changed scope receipt after exact preview", seed: true, age: time.Minute, invoiceRead: true, invoiceManage: true, change: "scope", want: ErrPayPalMerchantAuthorityProof},
		{name: "wrong operation even with matching proof", seed: true, age: time.Minute, invoiceRead: true, invoiceManage: true, change: "operation", want: ErrPayPalMerchantAuthorityProof},
		{name: "evidence free proof", seed: true, age: time.Minute, invoiceRead: true, invoiceManage: true, change: "empty-proof", want: ErrPayPalMerchantAuthorityProof},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := context.Background()
			ledger, provider, linker, target := newPayPalPermissionAssessmentServiceFixture(t)
			policy := testFreshnessPolicy()
			if testCase.seed {
				checkedAt := time.Now().UTC().Add(-testCase.age)
				seedPayPalMerchantAuthorityPrerequisitesWithScopes(t, ledger, target, checkedAt,
					testCase.invoiceRead, testCase.invoiceManage)
			}
			action, err := linker.PreparePayPalMerchantAuthorityAction(ctx, policy)
			if testCase.change == "" || testCase.change == "operation" || testCase.change == "empty-proof" {
				if err != nil {
					if !errors.Is(err, testCase.want) {
						t.Fatalf("PreparePayPalMerchantAuthorityAction() error = %v; want %v", err, testCase.want)
					}
					return
				}
				if testCase.change == "" {
					t.Fatalf("PreparePayPalMerchantAuthorityAction() error = nil; want %v", testCase.want)
				}
			} else if err != nil {
				t.Fatalf("PreparePayPalMerchantAuthorityAction() error = %v; want an action for mutation test", err)
			}
			proofAction := action
			switch testCase.change {
			case "merchant":
				other := target
				other.AccountFingerprintSHA256 = strings.Repeat("c", 64)
				if _, err := persistSyntheticPermissionIdentity(ctx, ledger, other, time.Now().UTC()); err != nil {
					t.Fatalf("append changed synthetic merchant identity: %v", err)
				}
			case "app":
				provider.clientID = "synthetic-different-sandbox-app"
			case "scope":
				if _, err := persistSyntheticPermissionScopes(ctx, ledger, target, time.Now().UTC()); err != nil {
					t.Fatalf("append changed synthetic app-scope receipt: %v", err)
				}
			case "operation":
				proofAction.Operation = "invoice.send"
			case "empty-proof":
				if _, err := linker.RecordPayPalMerchantAuthority(ctx, action, authority.VerifiedOwnerAction{}, policy); !errors.Is(err, testCase.want) {
					t.Fatalf("RecordPayPalMerchantAuthority(evidence-free proof) error = %v; want %v", err, testCase.want)
				}
				return
			}
			proof := mintSyntheticMerchantAuthorityProof(t, proofAction)
			if _, err := linker.RecordPayPalMerchantAuthority(ctx, proofAction, proof, policy); !errors.Is(err, testCase.want) {
				t.Fatalf("RecordPayPalMerchantAuthority(changed binding) error = %v; want %v", err, testCase.want)
			}
			var rowCount int
			if err := ledger.db.QueryRowContext(ctx, `SELECT count(*) FROM paypal_merchant_authority_receipts`).Scan(&rowCount); err != nil || rowCount != 0 {
				t.Fatalf("failed authority record count = %d, err %v; want zero", rowCount, err)
			}
		})
	}
}

func TestPayPalMerchantAuthorityRevocationIsExactAppendOnlyAndReplaySafe(t *testing.T) {
	ctx := context.Background()
	ledger, _, linker, target := newPayPalPermissionAssessmentServiceFixture(t)
	seedPayPalMerchantAuthorityPrerequisites(t, ledger, target, time.Now().UTC().Add(-time.Minute), true)
	policy := testFreshnessPolicy()
	legacyClientCalls := 0
	linker.newClient = func() (*paypalClient, string, error) {
		legacyClientCalls++
		return nil, "", ErrPayPalCredentialUnavailable
	}
	grantAction, err := linker.PreparePayPalMerchantAuthorityAction(ctx, policy)
	if err != nil {
		t.Fatalf("prepare exact grant action: %v", err)
	}
	grantProof := mintSyntheticMerchantAuthorityProof(t, grantAction)
	receipt, err := linker.RecordPayPalMerchantAuthority(ctx, grantAction, grantProof, policy)
	if err != nil {
		t.Fatalf("record exact owner-attested authority: %v", err)
	}
	grantEvaluation := linker.EvaluateCurrentPayPalPermissionGate(ctx, policy, time.Now().UTC())
	if grantEvaluation.Outcome != DispatchGateEvaluationMissing ||
		!strings.Contains(strings.ToLower(grantEvaluation.Reason), "local owner attestation") ||
		!strings.Contains(strings.ToLower(grantEvaluation.Blocker), "verified provider-origin merchant-role receipt") ||
		!strings.Contains(strings.ToLower(grantEvaluation.Blocker), "exact linked sandbox account") ||
		!strings.Contains(strings.ToLower(grantEvaluation.Blocker), "invoice.draft.create") {
		t.Fatalf("EvaluateCurrentPayPalPermissionGate() with current owner attestation = %#v; want missing exact-account provider-role evidence", grantEvaluation)
	}
	grantReadiness := ReadDispatchReadiness()
	grantGate := dispatchGateForTest(t, &grantReadiness, gateProviderPermission)
	if linker.ApplyCurrentPayPalPermissionGate(ctx, policy, time.Now().UTC(), grantGate) || grantGate.Status != "not_qualified" || grantReadiness.ProviderWritesEnabled {
		t.Fatalf("current owner attestation changed provider gate/readiness: gate=%#v readiness=%#v", grantGate, grantReadiness)
	}
	revokeAction, err := linker.PreparePayPalMerchantAuthorityRevocationAction(ctx, receipt.Reference.ReceiptID)
	if err != nil {
		t.Fatalf("prepare exact revocation action: %v", err)
	}
	if !strings.Contains(revokeAction.ActionID, receipt.Reference.ReceiptID) || revokeAction.Operation != PermissionInvoiceDraftCreate ||
		revokeAction.AccountIdentity != payPalAccountReference(target.AccountFingerprintSHA256) {
		t.Fatalf("revocation owner action = %#v; want exact receipt/account/operation binding", revokeAction)
	}
	revokeProof := mintSyntheticMerchantAuthorityProof(t, revokeAction)
	revocation, err := linker.RevokePayPalMerchantAuthority(ctx, revokeAction, revokeProof)
	if err != nil {
		t.Fatalf("append exact permission revocation: %v", err)
	}
	if revocation.PermissionReference != receipt.Reference || revocation.Reference.HistorySequence <= receipt.Reference.HistorySequence {
		t.Fatalf("revocation = %#v; want later exact reference to the grant", revocation)
	}
	if _, err := linker.PreparePayPalMerchantAuthorityRevocationAction(ctx, receipt.Reference.ReceiptID); !errors.Is(err, ErrPayPalMerchantAuthorityAlreadyRevoked) {
		t.Fatalf("prepare duplicate revocation error = %v; want already-revoked denial", err)
	}
	snapshot := linker.AssessCurrentPayPalConnectedAccountPermission(ctx, policy, time.Now().UTC())
	if snapshot.Assessment.Outcome != EvidenceRevoked || snapshot.GateStatus != payPalPermissionAssessmentGateNotQualified || snapshot.ProviderWritesEnabled {
		t.Fatalf("revoked authority assessment = %#v; want revoked with dispatch closed", snapshot)
	}
	revokedEvaluation := linker.EvaluateCurrentPayPalPermissionGate(ctx, policy, time.Now().UTC())
	if revokedEvaluation.Outcome != DispatchGateEvaluationContradictory ||
		!strings.Contains(strings.ToLower(revokedEvaluation.Reason+" "+revokedEvaluation.Blocker), "revoked") {
		t.Fatalf("gate evaluation after exact revocation = %#v; want contradictory revoked-authority denial", revokedEvaluation)
	}
	revokedReadiness := ReadDispatchReadiness()
	revokedGate := dispatchGateForTest(t, &revokedReadiness, gateProviderPermission)
	if linker.ApplyCurrentPayPalPermissionGate(ctx, policy, time.Now().UTC(), revokedGate) || revokedGate.Status != "not_qualified" || revokedReadiness.ProviderWritesEnabled {
		t.Fatalf("revoked owner attestation changed provider gate/readiness: gate=%#v readiness=%#v", revokedGate, revokedReadiness)
	}
	if legacyClientCalls != 0 {
		t.Errorf("legacy PayPal client calls = %d, want zero across gate evaluation and apply", legacyClientCalls)
	}
	if verified, err := ledger.VerifyExecutionReceiptChain(ctx); err != nil || !verified.Verified {
		t.Fatalf("VerifyExecutionReceiptChain(after revocation) = %#v, %v; want valid history", verified, err)
	}

	// A new exact owner action creates a new version that supersedes the
	// revoked receipt; history remains append-only and the old revocation stays
	// linked only to its original version.
	newGrantAction, err := linker.PreparePayPalMerchantAuthorityAction(ctx, policy)
	if err != nil {
		t.Fatalf("prepare fresh grant after revocation: %v", err)
	}
	newGrant, err := linker.RecordPayPalMerchantAuthority(ctx, newGrantAction, mintSyntheticMerchantAuthorityProof(t, newGrantAction), policy)
	if err != nil {
		t.Fatalf("record fresh grant after revocation: %v", err)
	}
	if newGrant.Version != receipt.Version+1 || newGrant.SupersedesReceiptID != receipt.Reference.ReceiptID {
		t.Fatalf("new permission version = %#v; want exact supersession of revoked version", newGrant)
	}
	if verified, err := ledger.VerifyExecutionReceiptChain(ctx); err != nil || !verified.Verified {
		t.Fatalf("VerifyExecutionReceiptChain(after reauthorization) = %#v, %v; want valid version and revocation links", verified, err)
	}
}

func TestPayPalMerchantAuthorityReceiptRejectsStaleProofPolicyAndHistoryTamper(t *testing.T) {
	ctx := context.Background()
	t.Run("stale permission expiry", func(t *testing.T) {
		ledger, _, linker, target := newPayPalPermissionAssessmentServiceFixture(t)
		seedPayPalMerchantAuthorityPrerequisites(t, ledger, target, time.Now().UTC().Add(-time.Minute), true)
		policy := testFreshnessPolicy()
		policy.PermissionMaxAge = time.Nanosecond
		action, err := linker.PreparePayPalMerchantAuthorityAction(ctx, policy)
		if err != nil {
			t.Fatalf("prepare short-lived exact permission action: %v", err)
		}
		proof := mintSyntheticMerchantAuthorityProof(t, action)
		receipt, err := linker.RecordPayPalMerchantAuthority(ctx, action, proof, policy)
		if err != nil {
			t.Fatalf("record short-lived permission action: %v", err)
		}
		snapshot := linker.AssessCurrentPayPalConnectedAccountPermission(ctx, policy, receipt.ExpiresAt.Add(time.Nanosecond))
		if snapshot.Assessment.Outcome != EvidenceStale || snapshot.GateStatus != payPalPermissionAssessmentGateNotQualified {
			t.Fatalf("expired owner-attested permission = %#v; want stale and gate closed", snapshot)
		}
	})

	t.Run("tampered receipt row", func(t *testing.T) {
		ledger, _, linker, target := newPayPalPermissionAssessmentServiceFixture(t)
		seedPayPalMerchantAuthorityPrerequisites(t, ledger, target, time.Now().UTC().Add(-time.Minute), true)
		policy := testFreshnessPolicy()
		action, err := linker.PreparePayPalMerchantAuthorityAction(ctx, policy)
		if err != nil {
			t.Fatalf("prepare owner action: %v", err)
		}
		proof := mintSyntheticMerchantAuthorityProof(t, action)
		receipt, err := linker.RecordPayPalMerchantAuthority(ctx, action, proof, policy)
		if err != nil {
			t.Fatalf("record owner action: %v", err)
		}
		if _, err := ledger.db.ExecContext(ctx, `DROP TRIGGER paypal_merchant_authority_receipts_no_update`); err != nil {
			t.Fatalf("disable trigger in isolated tamper fixture: %v", err)
		}
		if _, err := ledger.db.ExecContext(ctx, `UPDATE paypal_merchant_authority_receipts SET account_fingerprint_sha256=? WHERE receipt_id=?`, strings.Repeat("c", 64), receipt.Reference.ReceiptID); err != nil {
			t.Fatalf("tamper only synthetic test row: %v", err)
		}
		if _, err := ledger.VerifyExecutionReceiptChain(ctx); !errors.Is(err, ErrExecutionReceiptIntegrity) {
			t.Fatalf("VerifyExecutionReceiptChain(tampered authority) error = %v; want integrity denial", err)
		}
		assessment := linker.AssessCurrentPayPalConnectedAccountPermission(ctx, policy, time.Now().UTC())
		if assessment.Assessment.Outcome != EvidenceUnavailable || assessment.GateStatus != payPalPermissionAssessmentGateNotQualified || assessment.ProviderWritesEnabled {
			t.Fatalf("tampered authority assessment = %#v; want unavailable and closed", assessment)
		}
	})
}

func seedPayPalMerchantAuthorityPrerequisites(t *testing.T, ledger *Ledger, target Target, checkedAt time.Time, scopes bool) {
	seedPayPalMerchantAuthorityPrerequisitesWithScopes(t, ledger, target, checkedAt, scopes, scopes)
}

func seedPayPalMerchantAuthorityPrerequisitesWithScopes(t *testing.T, ledger *Ledger, target Target, checkedAt time.Time, invoiceRead, invoiceManage bool) {
	t.Helper()
	ctx := context.Background()
	if _, err := persistSyntheticPermissionIdentity(ctx, ledger, target, checkedAt); err != nil {
		t.Fatalf("persist synthetic linked identity: %v", err)
	}
	checkID, err := newExecutionID("psc")
	if err != nil {
		t.Fatalf("create synthetic scope ID: %v", err)
	}
	scope := PayPalSandboxScopeStatus{
		CheckID: checkID, CheckedAt: checkedAt.UTC(), InvoiceRead: invoiceRead, InvoiceManage: invoiceManage,
		credentialFingerprintSHA256: target.CredentialFingerprintSHA256,
	}
	scope.EvidenceSHA256 = payPalScopeEvidenceDigest(scope, target.CredentialFingerprintSHA256)
	if err := ledger.recordPayPalSandboxScopeCheck(ctx, scope); err != nil {
		t.Fatalf("persist synthetic app scopes: %v", err)
	}
}

func mintSyntheticMerchantAuthorityProof(t *testing.T, action authority.OwnerAction) authority.VerifiedOwnerAction {
	t.Helper()
	store := authority.NewOwnerChallengeStore()
	challenge, err := store.Issue(action, 2*time.Minute)
	if err != nil {
		t.Fatalf("issue synthetic owner challenge: %v", err)
	}
	proof, err := store.VerifyAndConsume(context.Background(), challenge.ID, action,
		[]byte("synthetic-owner-presence"), syntheticMerchantAuthorityVerifier{})
	if err != nil {
		t.Fatalf("verify synthetic owner challenge: %v", err)
	}
	return proof
}

func TestPayPalMerchantAuthorityOpenLedgerRemainsPrivateAndContainsNoSecret(t *testing.T) {
	ledger, _, linker, target := newPayPalPermissionAssessmentServiceFixture(t)
	seedPayPalMerchantAuthorityPrerequisites(t, ledger, target, time.Now().UTC().Add(-time.Minute), true)
	action, err := linker.PreparePayPalMerchantAuthorityAction(context.Background(), testFreshnessPolicy())
	if err != nil {
		t.Fatalf("prepare merchant-authority action: %v", err)
	}
	proof := mintSyntheticMerchantAuthorityProof(t, action)
	receipt, err := linker.RecordPayPalMerchantAuthority(context.Background(), action, proof, testFreshnessPolicy())
	if err != nil {
		t.Fatalf("record merchant-authority action: %v", err)
	}
	var encoded string
	if err := ledger.db.QueryRow(`SELECT evidence_sha256 FROM paypal_merchant_authority_receipts WHERE receipt_id=?`, receipt.Reference.ReceiptID).Scan(&encoded); err != nil {
		t.Fatalf("read opaque receipt digest: %v", err)
	}
	if strings.Contains(encoded, syntheticPayPalClientID) || strings.Contains(encoded, syntheticPayPalClientSecret) ||
		strings.Contains(filepath.Base(ledger.path), syntheticPayPalClientSecret) {
		t.Fatal("merchant-authority receipt or its ledger path exposed credential material")
	}
}
