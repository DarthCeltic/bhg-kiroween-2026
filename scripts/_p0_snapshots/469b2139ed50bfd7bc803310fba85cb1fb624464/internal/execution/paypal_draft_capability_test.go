package execution

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPayPalDraftCapabilityGrantIsAccountBoundRevocableAndVerifiable(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "capability.db"))
	if err != nil {
		t.Fatalf("open synthetic capability ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	clientID := "synthetic-client"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	identity := syntheticCapabilityIdentity(credentialFingerprint, "synthetic-account-42")
	if err := ledger.recordPayPalSandboxAccountIdentity(context.Background(), identity, credentialFingerprint); err != nil {
		t.Fatalf("record synthetic Sandbox identity: %v", err)
	}
	linker := &PayPalSandboxIdentityLinker{
		Ledger: ledger,
		newClient: func() (*paypalClient, string, error) {
			return &paypalClient{clientID: clientID, clientSecret: "synthetic-secret", allowExternalRequests: true}, "", nil
		},
	}

	current, err := linker.CurrentDraftCapability(context.Background())
	if err != nil || !current.Configured || !current.LinkedAccount || current.Active {
		t.Fatalf("CurrentDraftCapability(without grant) = %#v, %v; want configured linked account without grant", current, err)
	}
	if _, err := linker.GrantDraftCapability(context.Background(), false); !errors.Is(err, ErrPayPalDraftCapabilityConsentRequired) {
		t.Fatalf("GrantDraftCapability(unconfirmed) error = %v, want explicit-consent refusal", err)
	}

	granted, err := linker.GrantDraftCapability(context.Background(), true)
	if err != nil || !granted.Active || granted.GrantID == "" || granted.AccountReference != identity.AccountReference || granted.IdentityCheckID != identity.CheckID {
		t.Fatalf("GrantDraftCapability(confirmed) = %#v, %v; want active account-bound local grant", granted, err)
	}
	duplicate, err := linker.GrantDraftCapability(context.Background(), true)
	if err != nil || duplicate.GrantID != granted.GrantID {
		t.Fatalf("duplicate GrantDraftCapability = %#v, %v; want the existing active grant", duplicate, err)
	}
	verified, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verified.Verified || verified.PayPalDraftCapabilityGrantsChecked != 1 || verified.PayPalDraftCapabilityRevocationsChecked != 0 {
		t.Fatalf("VerifyExecutionReceiptChain(after grant) = %#v, %v; want one verified grant", verified, err)
	}

	if _, err := linker.RevokeDraftCapability(context.Background(), granted.GrantID, false); !errors.Is(err, ErrPayPalDraftCapabilityConsentRequired) {
		t.Fatalf("RevokeDraftCapability(unconfirmed) error = %v, want explicit-consent refusal", err)
	}
	revoked, err := linker.RevokeDraftCapability(context.Background(), granted.GrantID, true)
	if err != nil || revoked.Active || revoked.RevokedAt == nil || revoked.GrantID != granted.GrantID {
		t.Fatalf("RevokeDraftCapability(confirmed) = %#v, %v; want the same grant inactive with a revocation time", revoked, err)
	}
	current, err = linker.CurrentDraftCapability(context.Background())
	if err != nil || current.Active || current.GrantID != granted.GrantID || current.RevokedAt == nil {
		t.Fatalf("CurrentDraftCapability(after revoke) = %#v, %v; want revoked grant retained", current, err)
	}
	verified, err = ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verified.Verified || verified.PayPalDraftCapabilityGrantsChecked != 1 || verified.PayPalDraftCapabilityRevocationsChecked != 1 {
		t.Fatalf("VerifyExecutionReceiptChain(after revoke) = %#v, %v; want one verified grant and revocation", verified, err)
	}
	if _, err := linker.RevokeDraftCapability(context.Background(), granted.GrantID, true); err != nil {
		t.Fatalf("repeat RevokeDraftCapability(exact grant) error = %v, want idempotent success", err)
	}
	if _, err := linker.RevokeDraftCapability(context.Background(), "cap_ffffffffffffffffffffffffffffffff", true); !errors.Is(err, ErrPayPalDraftCapabilityNotFound) {
		t.Fatalf("RevokeDraftCapability(unknown grant) error = %v, want not found", err)
	}
	for _, statement := range []string{
		"UPDATE paypal_draft_capability_grants SET evidence_sha256='" + strings.Repeat("0", 64) + "' WHERE grant_id='" + granted.GrantID + "'",
		"DELETE FROM paypal_draft_capability_grants WHERE grant_id='" + granted.GrantID + "'",
		"UPDATE paypal_draft_capability_revocations SET evidence_sha256='" + strings.Repeat("0", 64) + "' WHERE grant_id='" + granted.GrantID + "'",
		"DELETE FROM paypal_draft_capability_revocations WHERE grant_id='" + granted.GrantID + "'",
	} {
		if _, err := ledger.db.Exec(statement); err == nil {
			t.Errorf("mutate append-only capability history using %q: succeeded, want trigger rejection", statement)
		}
	}
}

func TestPayPalDraftCapabilityGrantRequiresQualifiedIsolation(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "capability-isolation.db"))
	if err != nil {
		t.Fatalf("open synthetic capability ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	clientID := "synthetic-client"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	identity := syntheticCapabilityIdentity(credentialFingerprint, "synthetic-account-isolation")
	if err := ledger.recordPayPalSandboxAccountIdentity(context.Background(), identity, credentialFingerprint); err != nil {
		t.Fatalf("record synthetic Sandbox identity: %v", err)
	}
	linker := &PayPalSandboxIdentityLinker{
		Ledger: ledger,
		newClient: func() (*paypalClient, string, error) {
			return &paypalClient{clientID: clientID, clientSecret: "synthetic-secret"}, "", nil
		},
	}
	if _, err := linker.GrantDraftCapability(context.Background(), true); !errors.Is(err, ErrPayPalLocalIsolationNotQualified) {
		t.Fatalf("GrantDraftCapability(confirmed without isolation) error = %v, want ErrPayPalLocalIsolationNotQualified", err)
	}
	var grants int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM paypal_draft_capability_grants`).Scan(&grants); err != nil {
		t.Fatalf("count draft capability grants after isolation refusal: %v", err)
	}
	if grants != 0 {
		t.Errorf("draft capability grants after isolation refusal = %d, want 0", grants)
	}
}

func TestPayPalDraftCapabilityHistoryVerifierDetectsTampering(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "capability-tamper.db"))
	if err != nil {
		t.Fatalf("open synthetic capability ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	credentialFingerprint := paypalCredentialFingerprint("synthetic-client")
	identity := syntheticCapabilityIdentity(credentialFingerprint, "synthetic-account-tamper")
	if err := ledger.recordPayPalSandboxAccountIdentity(context.Background(), identity, credentialFingerprint); err != nil {
		t.Fatalf("record synthetic Sandbox identity: %v", err)
	}
	if _, err := ledger.grantPayPalDraftCapability(context.Background(), credentialFingerprint, identity, true); err != nil {
		t.Fatalf("grant synthetic draft capability: %v", err)
	}
	if _, err := ledger.db.Exec(`DROP TRIGGER paypal_draft_capability_grants_no_update`); err != nil {
		t.Fatalf("disable append-only trigger for isolated tamper test: %v", err)
	}
	if _, err := ledger.db.Exec(`UPDATE paypal_draft_capability_grants SET evidence_sha256='` + strings.Repeat("0", 64) + `'`); err != nil {
		t.Fatalf("tamper synthetic capability row: %v", err)
	}
	if _, err := ledger.VerifyExecutionReceiptChain(context.Background()); !errors.Is(err, ErrExecutionReceiptIntegrity) {
		t.Fatalf("VerifyExecutionReceiptChain(tampered capability) error = %v, want ErrExecutionReceiptIntegrity", err)
	}
}

func syntheticCapabilityIdentity(credentialFingerprint, syntheticUserID string) PayPalSandboxAccountIdentityStatus {
	now := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	accountFingerprint := payPalAccountFingerprint(syntheticUserID, credentialFingerprint)
	status := PayPalSandboxAccountIdentityStatus{
		CheckID: "pai_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", CheckedAt: now,
		AccountReference: payPalAccountReference(accountFingerprint), AccountType: "BUSINESS", VerifiedAccount: true,
		accountFingerprintSHA256: accountFingerprint,
	}
	status.EvidenceSHA256 = payPalIdentityEvidenceDigest(status, credentialFingerprint)
	return status
}
