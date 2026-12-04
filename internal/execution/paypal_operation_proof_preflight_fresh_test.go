package execution

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/fxamacker/cbor/v2"
)

type operationProofPreparationNoNetworkTransport struct{ calls int }

func (transport *operationProofPreparationNoNetworkTransport) RoundTrip(*http.Request) (*http.Response, error) {
	transport.calls++
	return nil, fmt.Errorf("operation-proof preparation fixture forbids network access")
}

func operationProofPreparationHasBlocker(blockers []string, want string) bool {
	for _, blocker := range blockers {
		if blocker == want {
			return true
		}
	}
	return false
}

func TestPayPalOperationProofPreparationRequiresFreshSelectedInvoiceRead(t *testing.T) {
	tests := []struct {
		name        string
		includeRead bool
		readTTL     time.Duration
		advanceNow  time.Duration
		wantPlan    bool
	}{
		{name: "fresh exact selected invoice read", includeRead: true, readTTL: 10 * time.Minute, wantPlan: true},
		{name: "missing exact selected invoice read"},
		{name: "stale exact selected invoice read", includeRead: true, readTTL: time.Minute, advanceNow: 2 * time.Minute},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service, ownerContext, transport, invoiceReadID, currentTime := newPayPalOperationProofPreparationFixture(t, test.includeRead, test.readTTL)
			if test.advanceNow != 0 {
				currentTime = currentTime.Add(test.advanceNow)
				service.now = func() time.Time { return currentTime }
			}
			plan, err := service.PreparePayPalOperationProof(ownerContext, PayPalQualificationDraftInput{
				InvoicerEmail: "sb-bhgmerchant71@business.example.com", RecipientEmail: "sb-bhgbuyer71@personal.example.com",
			})
			if test.wantPlan {
				if err != nil {
					t.Fatalf("PreparePayPalOperationProof(fresh exact read) error = %v, want nil", err)
				}
				if plan.InvoiceReadCheckID != invoiceReadID || plan.NormalDispatchEnabled || plan.MaxPossibleDrafts != 1 ||
					!plan.OperationScopedOnly || plan.SameUserProcessIsolationQualified {
					t.Fatalf("PreparePayPalOperationProof(fresh exact read) plan = %+v, want exact receipt binding, one draft, operation-only, and isolation false", plan)
				}
				readiness, readinessErr := service.Readiness(context.Background())
				if readinessErr != nil || readiness.Ready || !operationProofPreparationHasBlocker(readiness.Blockers, "same_user_process_isolation_not_qualified") {
					t.Fatalf("PayPalSandboxQualification.Readiness() = %+v, error %v; want ordinary readiness still closed on isolation", readiness, readinessErr)
				}
			} else {
				if err == nil || plan.RunID != "" {
					t.Fatalf("PreparePayPalOperationProof(%s) = plan %q, error %v; want fail-closed with no plan", test.name, plan.RunID, err)
				}
				preflight, preflightErr := service.preflightOperationProof(ownerContext)
				if preflightErr != nil || !operationProofPreparationHasBlocker(preflight.readiness.Blockers, "current_exact_invoice_read_receipt_missing_or_invalid") {
					t.Fatalf("preflightOperationProof(%s) = %+v, error %v; want specific exact-read blocker", test.name, preflight.readiness, preflightErr)
				}
			}
			if transport.calls != 0 {
				t.Fatalf("PreparePayPalOperationProof(%s) made %d outbound HTTP calls; want zero", test.name, transport.calls)
			}
		})
	}
}

func newPayPalOperationProofPreparationFixture(
	t *testing.T,
	includeRead bool,
	readTTL time.Duration,
) (*PayPalSandboxQualification, context.Context, *operationProofPreparationNoNetworkTransport, string, time.Time) {
	t.Helper()
	ctx := context.Background()
	ownerManager, ownerSession := newOperationProofPreparationOwnerSession(t)
	t.Cleanup(func() {
		if err := ownerManager.Close(); err != nil {
			t.Errorf("close synthetic owner-auth manager: %v", err)
		}
	})
	ownerID := ownerSession.OwnerID()
	provider := &syntheticPayPalCredentialProvider{
		ownerID: ownerID, clientID: syntheticPayPalClientID,
		clientSecret: syntheticPayPalClientSecret, redirectURI: syntheticPayPalRedirect,
	}
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "operation-proof-preflight.db"))
	if err != nil {
		t.Fatalf("openSyntheticLedger(operation-proof preflight) error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	service := NewPayPalSandboxQualification(ledger, filepath.Join(t.TempDir(), "operation-proof-receipts"), 1)
	if err := service.ConfigureCredentialProvider(ownerID, provider, syntheticPayPalRedirect); err != nil {
		t.Fatalf("PayPalSandboxQualification.ConfigureCredentialProvider(synthetic slot) error = %v, want nil", err)
	}
	service.allowExternalRequests = false
	currentTime := time.Now().UTC()
	service.now = func() time.Time { return time.Now().UTC() }
	service.newBuild = func() (PayPalQualificationBuildIdentity, error) {
		return PayPalQualificationBuildIdentity{
			Commit: "0123456789abcdef0123456789abcdef01234567", Modified: false,
			ExecutableSHA256: strings.Repeat("f", 64), APIContractVersion: service.APIContractVersion,
		}, nil
	}
	credentialFingerprint := paypalCredentialFingerprint(syntheticPayPalClientID)
	accountFingerprint := payPalAccountFingerprint("synthetic-operation-proof-seller", credentialFingerprint)
	identityID, err := newExecutionID("pai")
	if err != nil {
		t.Fatalf("newExecutionID(synthetic identity) error = %v, want nil", err)
	}
	identity := PayPalSandboxAccountIdentityStatus{
		CheckID: identityID, CheckedAt: currentTime, AccountType: "BUSINESS", VerifiedAccount: true,
		accountFingerprintSHA256: accountFingerprint,
	}
	identity.AccountReference = payPalAccountReference(accountFingerprint)
	identity.EvidenceSHA256 = payPalIdentityEvidenceDigest(identity, credentialFingerprint)
	if err := ledger.recordPayPalSandboxAccountIdentity(ctx, identity, credentialFingerprint); err != nil {
		t.Fatalf("recordPayPalSandboxAccountIdentity(synthetic seller) error = %v, want nil", err)
	}
	scopeID, err := newExecutionID("psc")
	if err != nil {
		t.Fatalf("newExecutionID(synthetic scope) error = %v, want nil", err)
	}
	scope := PayPalSandboxScopeStatus{
		CheckID: scopeID, CheckedAt: currentTime, InvoiceRead: true, InvoiceManage: true,
		AppIDFingerprintSHA256: strings.Repeat("a", 64), credentialFingerprintSHA256: credentialFingerprint,
	}
	scope.EvidenceSHA256 = payPalScopeEvidenceDigest(scope, credentialFingerprint)
	if err := ledger.recordPayPalSandboxScopeCheck(ctx, scope); err != nil {
		t.Fatalf("recordPayPalSandboxScopeCheck(synthetic app) error = %v, want nil", err)
	}
	linker := service.identityLinker
	artifactSHA := strings.Repeat("b", 64)
	dashboardAction, err := linker.PreparePayPalDashboardSellerAppReviewAction(ctx, artifactSHA, testFreshnessPolicy())
	if err != nil {
		t.Fatalf("PreparePayPalDashboardSellerAppReviewAction(synthetic artifact) error = %v, want nil", err)
	}
	dashboardProof := mintPayPalOperationProofOwnerProof(t, dashboardAction)
	if _, err := linker.RecordPayPalDashboardSellerAppReview(ctx, artifactSHA, dashboardAction, dashboardProof, testFreshnessPolicy()); err != nil {
		t.Fatalf("RecordPayPalDashboardSellerAppReview(synthetic evidence) error = %v, want nil", err)
	}
	if includeRead {
		binding, err := linker.currentPayPalMerchantAuthorityBinding(ctx, testFreshnessPolicy())
		if err != nil {
			t.Fatalf("currentPayPalMerchantAuthorityBinding(synthetic exact read) error = %v, want nil", err)
		}
		tx, err := ledger.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatalf("begin synthetic exact-read receipt inspection: %v", err)
		}
		evidence, err := readCurrentPayPalPermissionEvidence(ctx, tx, binding.target)
		if err != nil || evidence.Identity == nil || evidence.Scopes == nil {
			_ = tx.Rollback()
			t.Fatalf("readCurrentPayPalPermissionEvidence(synthetic exact read) = identity %v scope %v error %v; want current identity and scope", evidence.Identity != nil, evidence.Scopes != nil, err)
		}
		_, err = readCurrentPayPalDashboardReview(ctx, tx, binding.target, *evidence.Identity, *evidence.Scopes)
		_ = tx.Rollback()
		if err != nil {
			t.Fatalf("readCurrentPayPalDashboardReview(synthetic exact read) error = %v, want nil", err)
		}
	}
	invoiceReadID := ""
	if includeRead {
		invoiceID := "INV2-SYNTHETIC-SELECTED-001"
		invoiceReadID, err = newExecutionID("ppr")
		if err != nil {
			t.Fatalf("newExecutionID(synthetic exact-read receipt) error = %v, want nil", err)
		}
		readAction, err := linker.PreparePayPalExactInvoiceReadActionForReceipt(ctx, invoiceID, invoiceReadID, testFreshnessPolicy())
		if err != nil {
			t.Fatalf("PreparePayPalExactInvoiceReadActionForReceipt(synthetic selected invoice) error = %v, want nil", err)
		}
		readProof := mintPayPalOperationProofOwnerProof(t, readAction)
		binding, dashboard, bindErr := linker.currentFirstPartyReadBinding(ctx, testFreshnessPolicy())
		if bindErr != nil {
			t.Fatalf("currentFirstPartyReadBinding(synthetic exact read) error = %v, want nil", bindErr)
		}
		readNow := time.Now().UTC()
		invoiceHash := sha256.Sum256([]byte(invoiceID))
		readActionSHA, err := readAction.DigestSHA256()
		if err != nil {
			t.Fatalf("OwnerAction.DigestSHA256(exact read) error = %v, want nil", err)
		}
		expiresAt := readNow.Add(readTTL)
		record := paypalExactInvoiceReadRecord{
			ReceiptID: invoiceReadID, Environment: SandboxEnvironment,
			SellerAccountFingerprint:   binding.target.AccountFingerprintSHA256,
			AppIDFingerprint:           binding.scope.AppIDFingerprintSHA256,
			CredentialFingerprint:      binding.target.CredentialFingerprintSHA256,
			InvoiceIDFingerprintSHA256: hex.EncodeToString(invoiceHash[:]), Method: http.MethodGet,
			Path: payPalExactInvoiceReadPath, HTTPStatus: http.StatusOK, ReadOnly: true, PermissionState: PermissionGranted,
			DashboardReference: dashboard.Reference, IdentityReference: binding.identity.Reference,
			ScopeReference: binding.scope.Reference, OwnerActionSHA256: readActionSHA,
			OwnerActionPayloadSHA256: readAction.PayloadSHA256, OwnerActionEvidenceSHA256: readAction.EvidenceSHA256,
			OwnerChallengeID: readProof.ChallengeID(), ActorCredentialSHA256: readProof.CredentialSHA256(),
			OwnerVerifiedAt:         readProof.VerifiedAt().UTC().Format(time.RFC3339Nano),
			OwnerChallengeExpiresAt: readProof.ExpiresAt().UTC().Format(time.RFC3339Nano),
			CheckedAt:               readNow.Format(time.RFC3339Nano), ExpiresAt: expiresAt.Format(time.RFC3339Nano),
		}
		if _, err := linker.recordPayPalExactInvoiceRead(ctx, binding, dashboard, record); err != nil {
			t.Fatalf("recordPayPalExactInvoiceRead(synthetic owner-reviewed receipt) error = %v, want nil", err)
		}
		currentTime = readNow
	}
	transport := &operationProofPreparationNoNetworkTransport{}
	service.identityLinker.newClient = func() (*paypalClient, string, error) {
		return &paypalClient{
			baseURL: paypalSandboxBaseURL, httpClient: &http.Client{Transport: transport},
			credentialProvider: provider, credentialOwnerID: ownerID,
			credentialFingerprint: credentialFingerprint, redirectURI: syntheticPayPalRedirect,
			requireQualificationEvidence: true,
		}, syntheticPayPalRedirect, nil
	}
	ownerContext, err := WithPayPalOperationProofOwnerSession(
		verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(ctx,
			verifiedtransport.PackagedBrokerPipeClient{PID: 5317, PackageFamily: "DarthCeltic.BHG_synthetic"}),
		ownerSession, ownerManager,
	)
	if err != nil {
		t.Fatalf("WithPayPalOperationProofOwnerSession(synthetic active owner) error = %v, want nil", err)
	}
	return service, ownerContext, transport, invoiceReadID, currentTime
}

func newOperationProofPreparationOwnerSession(t *testing.T) (*ownerauth.Manager, ownerauth.OwnerSession) {
	t.Helper()
	manager, err := ownerauth.Open(filepath.Join(t.TempDir(), "owner-auth.db"), "localhost", "http://localhost:8787")
	if err != nil {
		t.Fatalf("ownerauth.Open(synthetic owner session) error = %v, want nil", err)
	}
	authenticator, err := newOperationProofPreparationAuthenticator()
	if err != nil {
		_ = manager.Close()
		t.Fatalf("newOperationProofPreparationAuthenticator() error = %v, want nil", err)
	}
	ctx := context.Background()
	registration, err := manager.BeginRegistration(ctx)
	if err != nil {
		_ = manager.Close()
		t.Fatalf("Manager.BeginRegistration(synthetic owner) error = %v, want nil", err)
	}
	userID, err := base64.RawURLEncoding.DecodeString(fmt.Sprint(registration.Options.Response.User.ID))
	if err != nil {
		_ = manager.Close()
		t.Fatalf("decode synthetic owner user ID: %v", err)
	}
	registrationResponse, err := authenticator.registrationResponse(registration.Options.Response.RelyingParty.ID,
		"http://localhost:8787", registration.Options.Response.Challenge.String())
	if err != nil {
		_ = manager.Close()
		t.Fatalf("make synthetic owner registration response: %v", err)
	}
	if _, err := manager.FinishRegistration(ctx, registration.CeremonyID, registrationResponse); err != nil {
		_ = manager.Close()
		t.Fatalf("Manager.FinishRegistration(synthetic owner) error = %v, want nil", err)
	}
	sessionOptions, err := manager.BeginOwnerSession(ctx)
	if err != nil {
		_ = manager.Close()
		t.Fatalf("Manager.BeginOwnerSession(synthetic owner) error = %v, want nil", err)
	}
	assertion, err := authenticator.assertionResponse("localhost", "http://localhost:8787",
		sessionOptions.Options.Response.Challenge.String(), userID)
	if err != nil {
		_ = manager.Close()
		t.Fatalf("make synthetic owner session assertion: %v", err)
	}
	session, err := manager.CompleteOwnerSession(ctx, sessionOptions.CeremonyID, assertion)
	if err != nil {
		_ = manager.Close()
		t.Fatalf("Manager.CompleteOwnerSession(synthetic owner) error = %v, want nil", err)
	}
	return manager, session
}

type operationProofPreparationAuthenticator struct {
	privateKey   *ecdsa.PrivateKey
	credentialID []byte
	counter      uint32
}

func newOperationProofPreparationAuthenticator() (*operationProofPreparationAuthenticator, error) {
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	credentialID := make([]byte, 32)
	if _, err := rand.Read(credentialID); err != nil {
		return nil, err
	}
	return &operationProofPreparationAuthenticator{privateKey: privateKey, credentialID: credentialID}, nil
}

func (a *operationProofPreparationAuthenticator) registrationResponse(rpID, origin, challenge string) ([]byte, error) {
	clientData, err := json.Marshal(map[string]any{
		"type": "webauthn.create", "challenge": challenge, "origin": origin, "crossOrigin": false,
	})
	if err != nil {
		return nil, err
	}
	publicKey, err := cbor.Marshal(map[int]any{
		1: 2, 3: -7, -1: 1,
		-2: a.privateKey.PublicKey.X.FillBytes(make([]byte, 32)),
		-3: a.privateKey.PublicKey.Y.FillBytes(make([]byte, 32)),
	})
	if err != nil {
		return nil, err
	}
	authenticatorData := operationProofPreparationAuthenticatorData(rpID, 0x45, 0)
	attestedCredentialData := append(authenticatorData, make([]byte, 16)...)
	attestedCredentialData = append(attestedCredentialData, byte(len(a.credentialID)>>8), byte(len(a.credentialID)))
	attestedCredentialData = append(attestedCredentialData, a.credentialID...)
	attestedCredentialData = append(attestedCredentialData, publicKey...)
	attestationObject, err := cbor.Marshal(map[string]any{
		"fmt": "none", "attStmt": map[string]any{}, "authData": attestedCredentialData,
	})
	if err != nil {
		return nil, err
	}
	encodedID := base64.RawURLEncoding.EncodeToString(a.credentialID)
	return json.Marshal(map[string]any{
		"id": encodedID, "rawId": encodedID, "type": "public-key", "authenticatorAttachment": "platform",
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"attestationObject": base64.RawURLEncoding.EncodeToString(attestationObject), "transports": []string{"internal"},
		},
		"clientExtensionResults": map[string]any{},
	})
}

func (a *operationProofPreparationAuthenticator) assertionResponse(rpID, origin, challenge string, userHandle []byte) ([]byte, error) {
	clientData, err := json.Marshal(map[string]any{
		"type": "webauthn.get", "challenge": challenge, "origin": origin, "crossOrigin": false,
	})
	if err != nil {
		return nil, err
	}
	a.counter++
	authenticatorData := operationProofPreparationAuthenticatorData(rpID, 0x05, a.counter)
	clientDataHash := sha256.Sum256(clientData)
	signedData := append(append([]byte(nil), authenticatorData...), clientDataHash[:]...)
	digest := sha256.Sum256(signedData)
	r, s, err := ecdsa.Sign(rand.Reader, a.privateKey, digest[:])
	if err != nil {
		return nil, err
	}
	signature, err := asn1.Marshal(struct{ R, S *big.Int }{R: r, S: s})
	if err != nil {
		return nil, err
	}
	encodedID := base64.RawURLEncoding.EncodeToString(a.credentialID)
	return json.Marshal(map[string]any{
		"id": encodedID, "rawId": encodedID, "type": "public-key", "authenticatorAttachment": "platform",
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"authenticatorData": base64.RawURLEncoding.EncodeToString(authenticatorData),
			"signature":         base64.RawURLEncoding.EncodeToString(signature),
			"userHandle":        base64.RawURLEncoding.EncodeToString(userHandle),
		},
		"clientExtensionResults": map[string]any{},
	})
}

func operationProofPreparationAuthenticatorData(rpID string, flags byte, counter uint32) []byte {
	data := make([]byte, 37)
	rpIDHash := sha256.Sum256([]byte(rpID))
	copy(data[:32], rpIDHash[:])
	data[32] = flags
	binary.BigEndian.PutUint32(data[33:], counter)
	return data
}
