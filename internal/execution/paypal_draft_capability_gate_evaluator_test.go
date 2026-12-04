package execution

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type capabilityGateNoNetwork struct{ calls int }

func (transport *capabilityGateNoNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	transport.calls++
	return nil, errors.New("synthetic capability gate must not contact PayPal")
}

func TestCurrentDraftCapabilityGateUsesVerifiedGrantAndClosesOnRevocationOrAccountSwitch(t *testing.T) {
	ctx := context.Background()
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "capability-gate.db"))
	if err != nil {
		t.Fatalf("open synthetic ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	clientID := "synthetic-capability-gate-client"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	identity := syntheticCapabilityIdentity(credentialFingerprint, "synthetic-capability-gate-account")
	if err := ledger.recordPayPalSandboxAccountIdentity(ctx, identity, credentialFingerprint); err != nil {
		t.Fatalf("record synthetic identity: %v", err)
	}
	transport := &capabilityGateNoNetwork{}
	linker := &PayPalSandboxIdentityLinker{
		Ledger: ledger,
		newClient: func() (*paypalClient, string, error) {
			return &paypalClient{
				clientID: clientID, clientSecret: "synthetic-secret", testOnlyProviderTransport: true, allowExternalRequests: true,
				httpClient: &http.Client{Transport: transport},
			}, "", nil
		},
	}
	readiness := ReadDispatchReadiness()
	var gate *DispatchGate
	for i := range readiness.Gates {
		if readiness.Gates[i].Code == gateUserCapability {
			gate = &readiness.Gates[i]
			break
		}
	}
	if gate == nil {
		t.Fatal("user capability gate is absent")
	}
	if linker.ApplyCurrentDraftCapabilityGate(ctx, time.Now().UTC(), gate) || gate.Status != "not_qualified" {
		t.Fatalf("gate without grant = %#v; want closed", gate)
	}
	grant, err := linker.GrantDraftCapability(ctx, true)
	if err != nil {
		t.Fatalf("record synthetic grant: %v", err)
	}
	if !linker.ApplyCurrentDraftCapabilityGate(ctx, time.Now().UTC(), gate) {
		t.Fatalf("verified active grant did not qualify user gate: %#v", gate)
	}
	if gate.Status != "qualified" || gate.EvidenceSHA256 != grant.EvidenceSHA256 || len(gate.Evidence) != 1 ||
		gate.Evidence[0].ReceiptID != grant.GrantID || gate.Evidence[0].EvidenceSHA256 != grant.EvidenceSHA256 {
		t.Fatalf("qualified gate lost exact retained grant binding: %#v", gate)
	}
	if readiness.ProviderWritesEnabled || readiness.TrustedEvaluatorsConnected {
		t.Fatalf("local grant opened provider readiness: %#v", readiness)
	}
	for _, other := range readiness.Gates {
		if other.Code != gateUserCapability && other.Status != "not_qualified" {
			t.Fatalf("local grant changed unrelated gate: %#v", other)
		}
	}
	if _, err := linker.RevokeDraftCapability(ctx, grant.GrantID, true); err != nil {
		t.Fatalf("revoke synthetic grant: %v", err)
	}
	if linker.ApplyCurrentDraftCapabilityGate(ctx, time.Now().UTC(), gate) ||
		gate.Status != "not_qualified" || gate.EvidenceSHA256 != "" || gate.CheckedAt != nil || len(gate.Evidence) != 0 ||
		!strings.Contains(gate.Reason, "new explicit local capability grant") {
		t.Fatalf("revocation retained a qualified gate or stale evidence: %#v", gate)
	}
	if _, err := linker.GrantDraftCapability(ctx, true); err != nil {
		t.Fatalf("record second synthetic grant: %v", err)
	}
	if !linker.ApplyCurrentDraftCapabilityGate(ctx, time.Now().UTC(), gate) {
		t.Fatalf("second grant did not qualify before account switch: %#v", gate)
	}
	switched := syntheticCapabilityIdentity(credentialFingerprint, "synthetic-different-account")
	switched.CheckID = "pai_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	switched.CheckedAt = identity.CheckedAt.Add(time.Second)
	switched.EvidenceSHA256 = payPalIdentityEvidenceDigest(switched, credentialFingerprint)
	if err := ledger.recordPayPalSandboxAccountIdentity(ctx, switched, credentialFingerprint); err != nil {
		t.Fatalf("record switched synthetic identity: %v", err)
	}
	if linker.ApplyCurrentDraftCapabilityGate(ctx, time.Now().UTC(), gate) ||
		gate.Status != "not_qualified" || gate.EvidenceSHA256 != "" || len(gate.Evidence) != 0 {
		t.Fatalf("account switch retained old account's capability: %#v", gate)
	}
	// A damaged retained grant cannot be used even when the current account
	// has no grant of its own: the readback verifies the complete receipt chain.
	if _, err := ledger.db.Exec(`DROP TRIGGER paypal_draft_capability_grants_no_update`); err != nil {
		t.Fatalf("disable append-only trigger in isolated corruption fixture: %v", err)
	}
	if _, err := ledger.db.Exec(`UPDATE paypal_draft_capability_grants SET evidence_sha256=? WHERE grant_id=?`,
		strings.Repeat("0", 64), grant.GrantID); err != nil {
		t.Fatalf("corrupt isolated capability receipt: %v", err)
	}
	if linker.ApplyCurrentDraftCapabilityGate(ctx, time.Now().UTC(), gate) ||
		gate.Status != "not_qualified" || gate.EvidenceSHA256 != "" ||
		!strings.Contains(gate.Reason, "Inspect and recover the exact execution ledger") {
		t.Fatalf("corrupt grant history did not fail closed: %#v", gate)
	}
	if transport.calls != 0 {
		t.Fatalf("capability evaluation made %d provider requests, want zero", transport.calls)
	}
}

func TestCurrentDraftCapabilityGateRejectsMalformedAndChangingReadback(t *testing.T) {
	now := time.Now().UTC()
	grantedAt := now.Add(-time.Minute)
	status := PayPalDraftCapabilityStatus{
		Configured: true, LinkedAccount: true, Active: true,
		Capability: paypalDraftCapability, Environment: SandboxEnvironment,
		GrantID: "cap_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", AccountReference: "acct_aaaaaaaaaaaaaaaa",
		IdentityCheckID: "pai_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", EvidenceSHA256: strings.Repeat("a", 64),
		GrantedAt: &grantedAt,
	}
	// The canonical account reference uses a hyphen. A plausible looking DTO is
	// not enough to qualify an account-bound grant.
	if validCurrentDraftCapabilityGateStatus(status, now) {
		t.Fatal("malformed account reference was accepted")
	}
	status.AccountReference = "acct-aaaaaaaaaaaaaaaa"
	if !validCurrentDraftCapabilityGateStatus(status, now) {
		t.Fatalf("valid synthetic status was rejected: %#v", status)
	}
	changed := status
	changed.EvidenceSHA256 = strings.Repeat("b", 64)
	if sameCurrentDraftCapabilityGateStatus(status, changed) {
		t.Fatal("changed receipt digest was accepted on second read")
	}
	changed = status
	changed.AccountReference = "acct-bbbbbbbbbbbbbbbb"
	if sameCurrentDraftCapabilityGateStatus(status, changed) {
		t.Fatal("changed account reference was accepted on second read")
	}
	changed = status
	changed.RevokedAt = &now
	changed.Active = false
	if sameCurrentDraftCapabilityGateStatus(status, changed) {
		t.Fatal("revoked grant was accepted on second read")
	}
}
