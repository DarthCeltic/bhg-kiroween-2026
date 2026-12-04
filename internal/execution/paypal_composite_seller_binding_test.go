package execution

import (
	"strings"
	"testing"
	"time"
)

func TestPayPalFirstPartyCompositeSellerBindingIsOperationScopedAndFailsClosed(t *testing.T) {
	now := time.Date(2026, time.November, 11, 18, 0, 0, 0, time.UTC)
	target, dashboard, identity, scopes, permission, current := paypalCompositeTestFixture(now)
	assessment := assessPayPalFirstPartyCompositeBinding(target, dashboard, identity, scopes, permission, current, testFreshnessPolicy(), now)
	if assessment.Outcome != EvidenceSufficient || !assessment.ReadEvidenceSufficient || !assessment.InvoiceReadScopeObserved ||
		!assessment.InvoiceReadWriteScopeObserved || assessment.WriteAuthorityVerified ||
		assessment.DispatchGateQualified || assessment.ProviderWritesEnabled || assessment.EvidenceSHA256 == "" ||
		len(assessment.EvidenceReferences) != 4 || len(assessment.Blockers) == 0 ||
		!strings.Contains(assessment.Blockers[0], "not a PayPal-origin merchant-role statement") ||
		!strings.Contains(assessment.Blockers[0], "exact matching draft") {
		t.Fatalf("composite assessment = %#v; want current seller/app evidence without a standalone role claim or dispatch authorization", assessment)
	}

	t.Run("payer fingerprint mutation breaks its binding digest", func(t *testing.T) {
		changed := *identity
		changed.PayerIDFingerprintSHA256 = repeatHex('9', 64)
		got := assessPayPalFirstPartyCompositeBinding(target, dashboard, &changed, scopes, permission, current, testFreshnessPolicy(), now)
		if got.Outcome != EvidenceContradictory || !strings.Contains(got.Reason, "digest") || got.DispatchGateQualified || got.ProviderWritesEnabled {
			t.Fatalf("mutated payer fingerprint assessment = %#v; want digest contradiction and closed dispatch", got)
		}
	})

	t.Run("older scope reference is stale", func(t *testing.T) {
		stale := current
		stale.Scopes = testReference("psc", 'f', scopes.Reference.HistorySequence-1)
		got := assessPayPalFirstPartyCompositeBinding(target, dashboard, identity, scopes, permission, stale, testFreshnessPolicy(), now)
		if got.Outcome != EvidenceStale || got.DispatchGateQualified || got.ProviderWritesEnabled {
			t.Fatalf("stale current-reference assessment = %#v; want stale and closed", got)
		}
	})

	t.Run("wrong dashboard seller is rejected", func(t *testing.T) {
		changedDashboard := *dashboard
		changedDashboard.SellerAccountFingerprint = repeatHex('9', 64)
		changedPermission := *permission
		changedCurrent := current
		refreshPayPalCompositeTestDigests(&changedDashboard, identity, scopes, &changedPermission, &changedCurrent)
		got := assessPayPalFirstPartyCompositeBinding(target, &changedDashboard, identity, scopes, &changedPermission, changedCurrent, testFreshnessPolicy(), now)
		if got.Outcome != EvidenceWrongAccount || got.DispatchGateQualified || got.ProviderWritesEnabled {
			t.Fatalf("wrong seller assessment = %#v; want wrong-account blocker and closed dispatch", got)
		}
	})

	t.Run("wrong app binding is rejected", func(t *testing.T) {
		changedScopes := *scopes
		changedScopes.AppIDFingerprintSHA256 = repeatHex('9', 64)
		changedPermission := *permission
		changedCurrent := current
		refreshPayPalCompositeTestDigests(dashboard, identity, &changedScopes, &changedPermission, &changedCurrent)
		got := assessPayPalFirstPartyCompositeBinding(target, dashboard, identity, &changedScopes, &changedPermission, changedCurrent, testFreshnessPolicy(), now)
		if got.Outcome != EvidenceWrongCredential || got.DispatchGateQualified || got.ProviderWritesEnabled {
			t.Fatalf("wrong app assessment = %#v; want wrong-app blocker and closed dispatch", got)
		}
	})

	t.Run("missing exact invoice read scope is rejected", func(t *testing.T) {
		changedScopes := *scopes
		changedScopes.InvoiceRead = false
		changedPermission := *permission
		changedCurrent := current
		refreshPayPalCompositeTestDigests(dashboard, identity, &changedScopes, &changedPermission, &changedCurrent)
		got := assessPayPalFirstPartyCompositeBinding(target, dashboard, identity, &changedScopes, &changedPermission, changedCurrent, testFreshnessPolicy(), now)
		if got.Outcome != EvidenceInsufficientScope || got.DispatchGateQualified || got.ProviderWritesEnabled {
			t.Fatalf("missing invoice-read scope assessment = %#v; want insufficient-scope blocker and closed dispatch", got)
		}
	})

	t.Run("partial current ledger evidence names the missing dashboard and exact GET receipts", func(t *testing.T) {
		partialCurrent := current
		partialCurrent.Dashboard = ReceiptReference{}
		partialCurrent.Permission = ReceiptReference{}
		got := assessPayPalFirstPartyCompositeBinding(target, nil, identity, scopes, nil, partialCurrent, testFreshnessPolicy(), now)
		joined := strings.Join(got.Blockers, " ")
		if got.Outcome != EvidenceMissing || got.ReadEvidenceSufficient || !got.InvoiceReadScopeObserved ||
			!got.InvoiceReadWriteScopeObserved || got.WriteAuthorityVerified || got.DispatchGateQualified || got.ProviderWritesEnabled ||
			len(got.EvidenceReferences) != 2 || !strings.Contains(joined, "dashboard artifact") || !strings.Contains(joined, "exact-invoice GET receipt") {
			t.Fatalf("partial composite assessment = %#v; want verified identity/scope and precise missing dashboard/GET evidence with closed write flags", got)
		}
	})

	t.Run("missing token app id is not hidden by absent dashboard receipt", func(t *testing.T) {
		partialCurrent := current
		partialCurrent.Dashboard = ReceiptReference{}
		partialCurrent.Permission = ReceiptReference{}
		changedScopes := *scopes
		changedScopes.AppIDFingerprintSHA256 = ""
		changedScopes.Reference.EvidenceSHA256 = paypalScopeEvidenceDigest(changedScopes)
		partialCurrent.Scopes = changedScopes.Reference
		got := assessPayPalFirstPartyCompositeBinding(target, nil, identity, &changedScopes, nil, partialCurrent, testFreshnessPolicy(), now)
		if got.Outcome != EvidenceMissing || !strings.Contains(got.Reason, "app_id fingerprint") || got.ReadEvidenceSufficient || got.ProviderWritesEnabled {
			t.Fatalf("missing app_id partial assessment = %#v; want explicit app_id blocker and closed writes", got)
		}
	})

	t.Run("stale current scope is not hidden by absent dashboard receipt", func(t *testing.T) {
		partialCurrent := current
		partialCurrent.Dashboard = ReceiptReference{}
		partialCurrent.Permission = ReceiptReference{}
		changedScopes := *scopes
		changedScopes.CheckedAt = now.Add(-11 * time.Minute)
		changedScopes.Reference.EvidenceSHA256 = paypalScopeEvidenceDigest(changedScopes)
		partialCurrent.Scopes = changedScopes.Reference
		got := assessPayPalFirstPartyCompositeBinding(target, nil, identity, &changedScopes, nil, partialCurrent, testFreshnessPolicy(), now)
		if got.Outcome != EvidenceStale || got.ReadEvidenceSufficient || got.ProviderWritesEnabled {
			t.Fatalf("stale scope partial assessment = %#v; want stale even while other receipts are absent", got)
		}
	})
}

func paypalCompositeTestFixture(now time.Time) (Target, *paypalDashboardSellerAppReview, *paypalLIPPIdentityBinding,
	*InvoiceScopeEvidence, *paypalFirstPartyInvoiceReadReceipt, paypalFirstPartyCompositeCurrentReferences) {
	target := testTarget()
	dashboard := &paypalDashboardSellerAppReview{
		Reference: testReference("pda", '3', 3), Environment: SandboxEnvironment,
		SellerAccountFingerprint: target.AccountFingerprintSHA256, SellerAccountType: "BUSINESS",
		CredentialFingerprint: target.CredentialFingerprintSHA256,
		AppIDFingerprint:      repeatHex('4', 64), InvoicingEnabled: true, ArtifactSHA256: repeatHex('5', 64),
		ReviewVersion: 1, FreshnessPolicyID: FreshnessPolicyID, PermissionMaxAgeNS: int64(testFreshnessPolicy().PermissionMaxAge),
		OwnerChallengeID:      strings.Repeat("7", 32),
		OwnerCredentialSHA256: repeatHex('8', 64), OwnerVerifiedAt: now.Add(-2 * time.Minute),
		OwnerChallengeExpiresAt: now.Add(time.Minute), ReviewedAt: now.Add(-2 * time.Minute), ExpiresAt: now.Add(20 * time.Minute),
	}

	identityEvidence := AccountIdentityEvidence{
		Reference: testReference("pai", 'd', 1), Environment: SandboxEnvironment,
		AccountFingerprintSHA256: target.AccountFingerprintSHA256, CredentialFingerprintSHA256: target.CredentialFingerprintSHA256,
		VerifiedAccount: true, CheckedAt: now.Add(-90 * time.Second),
	}
	identity := &paypalLIPPIdentityBinding{Evidence: identityEvidence, AccountType: "BUSINESS",
		PayerIDFingerprintSHA256: target.AccountFingerprintSHA256}
	identity.Evidence.Reference.EvidenceSHA256 = paypalCompositeLIPPEvidenceDigest(identity.Evidence, identity.AccountType)
	identity.BindingEvidenceSHA256 = paypalCompositeIdentityDigest(*identity)

	scopes := &InvoiceScopeEvidence{
		Reference: testReference("psc", 'a', 2), Environment: SandboxEnvironment,
		CredentialFingerprintSHA256: target.CredentialFingerprintSHA256, InvoiceRead: true,
		InvoiceManage: true, AppIDFingerprintSHA256: dashboard.AppIDFingerprint,
		CheckedAt: now.Add(-60 * time.Second),
	}
	scopes.Reference.EvidenceSHA256 = paypalScopeEvidenceDigest(*scopes)

	permission := &paypalFirstPartyInvoiceReadReceipt{
		Reference: testReference("ppr", 'b', 4), DashboardReference: dashboard.Reference,
		IdentityReference: identity.Evidence.Reference, ScopeReference: scopes.Reference,
		Environment: SandboxEnvironment, SellerAccountFingerprint: target.AccountFingerprintSHA256,
		AppIDFingerprint: dashboard.AppIDFingerprint, CredentialFingerprint: target.CredentialFingerprintSHA256,
		Method: "GET", Path: "/v2/invoicing/invoices/{invoice_id}", HTTPStatus: 200,
		InvoiceIDFingerprintSHA256: repeatHex('c', 64), ReadOnly: true, State: PermissionGranted,
		CheckedAt: now.Add(-30 * time.Second), ExpiresAt: now.Add(5 * time.Minute),
		OwnerChallengeID: strings.Repeat("6", 32), OwnerCredentialSHA256: repeatHex('8', 64),
		OwnerVerifiedAt: now.Add(-2 * time.Minute), OwnerChallengeExpiresAt: now.Add(time.Minute),
	}
	dashboard.IdentityReference = identity.Evidence.Reference
	dashboard.ScopeReference = scopes.Reference
	refreshPayPalDashboardTestAction(dashboard)
	dashboard.Reference.EvidenceSHA256 = paypalDashboardReviewDigest(*dashboard)
	permission.DashboardReference = dashboard.Reference
	refreshPayPalExactInvoiceReadTestAction(permission)
	permission.Reference.EvidenceSHA256 = paypalInvoiceReadReceiptDigest(*permission)
	current := paypalFirstPartyCompositeCurrentReferences{
		Dashboard: dashboard.Reference, Identity: identity.Evidence.Reference,
		Scopes: scopes.Reference, Permission: permission.Reference,
	}
	return target, dashboard, identity, scopes, permission, current
}

func refreshPayPalCompositeTestDigests(dashboard *paypalDashboardSellerAppReview, identity *paypalLIPPIdentityBinding,
	scopes *InvoiceScopeEvidence, permission *paypalFirstPartyInvoiceReadReceipt, current *paypalFirstPartyCompositeCurrentReferences) {
	if identity != nil {
		identity.Evidence.Reference.EvidenceSHA256 = paypalCompositeLIPPEvidenceDigest(identity.Evidence, identity.AccountType)
		identity.BindingEvidenceSHA256 = paypalCompositeIdentityDigest(*identity)
		current.Identity = identity.Evidence.Reference
	}
	if scopes != nil {
		scopes.Reference.EvidenceSHA256 = paypalScopeEvidenceDigest(*scopes)
		current.Scopes = scopes.Reference
	}
	if dashboard != nil {
		if identity != nil {
			dashboard.IdentityReference = identity.Evidence.Reference
		}
		if scopes != nil {
			dashboard.ScopeReference = scopes.Reference
		}
		refreshPayPalDashboardTestAction(dashboard)
		dashboard.Reference.EvidenceSHA256 = paypalDashboardReviewDigest(*dashboard)
		current.Dashboard = dashboard.Reference
	}
	if permission != nil {
		if dashboard != nil {
			permission.DashboardReference = dashboard.Reference
		}
		if identity != nil {
			permission.IdentityReference = identity.Evidence.Reference
		}
		if scopes != nil {
			permission.ScopeReference = scopes.Reference
		}
		refreshPayPalExactInvoiceReadTestAction(permission)
		permission.Reference.EvidenceSHA256 = paypalInvoiceReadReceiptDigest(*permission)
		current.Permission = permission.Reference
	}
}

func refreshPayPalExactInvoiceReadTestAction(permission *paypalFirstPartyInvoiceReadReceipt) {
	if permission == nil {
		return
	}
	permission.OwnerActionSHA256 = paypalExactInvoiceReadActionDigest(*permission)
	intent := paypalExactInvoiceReadIntent{
		Domain: "bhg.paypal.exact-invoice-read.owner-intent", Version: 1,
		ReceiptID: permission.Reference.ReceiptID, Environment: permission.Environment,
		SellerAccountFingerprint: permission.SellerAccountFingerprint, AppIDFingerprint: permission.AppIDFingerprint,
		CredentialFingerprint:      permission.CredentialFingerprint,
		InvoiceIDFingerprintSHA256: permission.InvoiceIDFingerprintSHA256,
		DashboardReference:         permission.DashboardReference, IdentityReference: permission.IdentityReference,
		ScopeReference: permission.ScopeReference,
	}
	action, err := paypalExactInvoiceReadOwnerAction(intent)
	if err != nil {
		return
	}
	permission.OwnerActionPayloadSHA256 = action.PayloadSHA256
	permission.OwnerActionEvidenceSHA256 = action.EvidenceSHA256
}

func refreshPayPalDashboardTestAction(dashboard *paypalDashboardSellerAppReview) {
	if dashboard == nil {
		return
	}
	intent := paypalDashboardReviewIntent{
		Domain: "bhg.paypal.dashboard-seller-app-review.owner-intent", Version: 1,
		ReceiptID: dashboard.Reference.ReceiptID, Environment: dashboard.Environment,
		SellerFingerprint: dashboard.SellerAccountFingerprint, SellerAccountType: dashboard.SellerAccountType,
		CredentialFingerprint: dashboard.CredentialFingerprint, AppFingerprint: dashboard.AppIDFingerprint,
		InvoicingEnabled: dashboard.InvoicingEnabled, ArtifactSHA256: dashboard.ArtifactSHA256,
		IdentityReference: dashboard.IdentityReference, ScopeReference: dashboard.ScopeReference,
		ReviewVersion: dashboard.ReviewVersion, SupersedesReviewID: dashboard.SupersedesReviewID,
		FreshnessPolicyID: dashboard.FreshnessPolicyID, PermissionMaxAgeNS: dashboard.PermissionMaxAgeNS,
	}
	action, err := payPalDashboardReviewOwnerAction(intent)
	if err != nil {
		return
	}
	dashboard.OwnerActionSHA256, _ = action.DigestSHA256()
	dashboard.OwnerActionPayloadSHA256 = action.PayloadSHA256
	dashboard.OwnerActionEvidenceSHA256 = action.EvidenceSHA256
}
