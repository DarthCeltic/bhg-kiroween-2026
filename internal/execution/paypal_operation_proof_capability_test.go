package execution

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
)

func TestPayPalOperationProofCapabilityAllowsOnlyOneSameIDReadback(t *testing.T) {
	const invoiceID = "INV2-SYNTHETIC-OP-PROOF"
	now := time.Now().UTC()
	peer := verifiedtransport.PackagedBrokerPipeClient{PID: 827, PackageFamily: "DarthCeltic.BHG_synthetic"}
	ctx := verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(context.Background(), peer)
	client := &paypalClient{
		baseURL: paypalSandboxBaseURL, credentialOwnerID: "bhg-owner:synthetic",
		credentialFingerprint: strings.Repeat("a", 64),
	}
	readCapability := paypalProtectedReadCapability{
		operation: PayPalProtectedInvoiceRead, ownerID: client.credentialOwnerID, ownerSessionID: "synthetic-session",
		ownerSessionExpiresAt: now.Add(time.Minute), peerPID: peer.PID, packageFamily: peer.PackageFamily,
		credentialFingerprint: client.credentialFingerprint, targetID: invoiceID,
		targetFingerprint:     paypalReadTargetFingerprint(PayPalProtectedInvoiceRead, invoiceID),
		consentFingerprint:    PayPalReadConsentDigest(PayPalProtectedInvoiceRead, invoiceID),
		ownerSessionValidator: operationProofReadSessionValidator{}, expiresAt: now.Add(time.Minute),
	}
	ctx = context.WithValue(ctx, paypalReadCapabilityContextKey{}, readCapability)
	capability := &paypalOperationProofWriteCapability{
		ownerID: client.credentialOwnerID, ownerSessionID: "synthetic-session",
		ownerSessionExpiresAt: now.Add(time.Minute), ownerSessionValidator: operationProofReadSessionValidator{},
		peerPID: peer.PID, packageFamily: peer.PackageFamily, credentialFingerprint: client.credentialFingerprint,
		operationID: "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", invoiceNumber: "BHGQ-0123456789abcdef",
		ownerActionSHA256: strings.Repeat("b", 64), ownerChallengeID: "owner_challenge_synthetic",
		ownerCredentialSHA256: strings.Repeat("c", 64), proofExpiresAt: now.Add(time.Minute),
		expiresAt: now.Add(time.Minute), build: PayPalQualificationBuildIdentity{
			Commit: strings.Repeat("d", 40), ExecutableSHA256: strings.Repeat("e", 64),
		}, validateEvidence: func(context.Context) error { return nil },
		createPostUsed: true, readbackInvoiceID: invoiceID,
	}
	ctx = context.WithValue(ctx, paypalOperationProofWriteCapabilityContextKey{}, capability)

	exactPath := paypalInvoicesPath + "/" + invoiceID
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, paypalSandboxBaseURL+exactPath, nil)
	if err != nil {
		t.Fatalf("create synthetic readback request: %v", err)
	}
	if err := authorizePayPalOperationProofCreatePost(ctx, client, request, nil, ""); err != nil {
		t.Fatalf("Create authorizer on the exact GET = %v, want route-scoped no-op", err)
	}
	if err := client.requireProtectedPayPalRequest(ctx, http.MethodGet, exactPath); err != nil {
		t.Fatalf("protected request guard on exact same-ID GET = %v, want allowed", err)
	}
	if err := authorizePayPalOperationProofReadbackGet(ctx, client, request); err != nil {
		t.Fatalf("readback authorizer on exact same-ID GET = %v, want one use", err)
	}
	if err := client.requireProtectedPayPalRequest(ctx, http.MethodGet, exactPath); err == nil {
		t.Fatal("protected request guard allowed a second same-ID GET; want one-use denial")
	}

	otherPath := paypalInvoicesPath + "/INV2-SYNTHETIC-OTHER"
	if err := client.requireProtectedPayPalRequest(ctx, http.MethodGet, otherPath); err == nil {
		t.Fatal("protected request guard allowed a GET for a different invoice ID")
	}
}
