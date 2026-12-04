package execution

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

type paypalOperationProofAssertionVerifier struct{}

func (paypalOperationProofAssertionVerifier) VerifyOwnerAssertion(_ context.Context, challenge string, assertion []byte) ([]byte, error) {
	if challenge == "" || string(assertion) != "synthetic-operation-proof-assertion" {
		return nil, errors.New("synthetic owner assertion did not match")
	}
	return []byte("synthetic-operation-proof-credential"), nil
}

func mintPayPalOperationProofOwnerProof(t *testing.T, action authority.OwnerAction) authority.VerifiedOwnerAction {
	t.Helper()
	challenges := authority.NewOwnerChallengeStore()
	challenge, err := challenges.Issue(action, 2*time.Minute)
	if err != nil {
		t.Fatalf("OwnerChallengeStore.Issue(exact one-draft operation action) error = %v, want nil", err)
	}
	proof, err := challenges.VerifyAndConsume(context.Background(), challenge.ID, action,
		[]byte("synthetic-operation-proof-assertion"), paypalOperationProofAssertionVerifier{})
	if err != nil {
		t.Fatalf("OwnerChallengeStore.VerifyAndConsume(exact one-draft action) error = %v, want nil", err)
	}
	return proof
}

func syntheticOperationProofReadCapability(ctx context.Context, invoiceID string) (context.Context, error) {
	if ctx == nil || !providerIDPattern.MatchString(invoiceID) {
		return nil, ErrPayPalReadCapabilityUnavailable
	}
	return ctx, nil
}

func preparePayPalOperationProofTestPlan(t *testing.T) (*PayPalSandboxQualification, *qualificationTransportFake, PayPalOperationProofPlan) {
	t.Helper()
	service, transport := newReadyPayPalQualification(t)
	service.now = func() time.Time { return time.Now().UTC() }
	plan, err := service.PreparePayPalOperationProof(context.Background(), PayPalQualificationDraftInput{
		InvoicerEmail: "sb-bhgmerchant71@business.example.com", RecipientEmail: "sb-bhgbuyer71@personal.example.com",
	})
	if err != nil {
		t.Fatalf("PayPalSandboxQualification.PreparePayPalOperationProof(synthetic $1 draft) error = %v, want nil", err)
	}
	transport.create = paypalInvoice{ID: "INV2-SYNTHETIC-OP-PROOF", Status: "DRAFT"}
	transport.read = paypalQualificationReadbackMatches{
		ProviderID: true, DraftStatus: true, Merchant: true, Recipient: true, InvoiceNumber: true,
		InvoiceDate: true, Currency: true, Memo: true, PaymentTerms: true, LineItems: true, Total: true,
	}
	return service, transport, plan
}

func TestPayPalOperationProofPreparationAndRejectedConsentMakeZeroProviderCalls(t *testing.T) {
	service, transport, plan := preparePayPalOperationProofTestPlan(t)
	if plan.MaxPossibleDrafts != 1 || plan.NormalDispatchEnabled || !plan.ProviderDraftMayRemain ||
		plan.Environment != "sandbox" || !strings.HasPrefix(plan.InvoiceNumber, "BHGQ-") {
		t.Fatalf("PreparePayPalOperationProof() plan = %+v, want one possible synthetic Sandbox draft with normal dispatch disabled", plan)
	}
	if len(transport.calls) != 0 {
		t.Fatalf("PreparePayPalOperationProof() provider calls = %v, want zero before exact owner consent", transport.calls)
	}
	action, err := service.PayPalOperationProofOwnerAction(plan.RunID)
	if err != nil {
		t.Fatalf("PayPalOperationProofOwnerAction(%q) error = %v, want nil", plan.RunID, err)
	}
	action.Operation = "paypal.sandbox.invoice.send"
	proof := mintPayPalOperationProofOwnerProof(t, action)
	if _, err := service.RunPayPalOperationProof(context.Background(), plan.RunID, action, proof, syntheticOperationProofReadCapability); !errors.Is(err, ErrPayPalOperationProofConsent) {
		t.Fatalf("RunPayPalOperationProof(wrong operation) error = %v, want ErrPayPalOperationProofConsent", err)
	}
	if len(transport.calls) != 0 {
		t.Errorf("RunPayPalOperationProof(wrong operation) provider calls = %v, want zero", transport.calls)
	}
	if _, err := os.Stat(filepath.Join(service.Root, payPalOneDraftProofReceiptNS, "runs", plan.RunID)); !os.IsNotExist(err) {
		t.Errorf("RunPayPalOperationProof(wrong operation) receipt stat error = %v, want no receipt before consent", err)
	}
}

func TestPayPalOperationProofMakesOneCreateAndSameIDReadbackOnly(t *testing.T) {
	service, transport, plan := preparePayPalOperationProofTestPlan(t)
	transport.create = linkOnlyPayPalInvoice(transport.create.ID, []byte(`{"links":[{"href":"https://api-m.sandbox.paypal.com/v2/invoicing/invoices/INV2-SYNTHETIC-OP-PROOF","rel":"self","method":"GET"}]}`))
	action, err := service.PayPalOperationProofOwnerAction(plan.RunID)
	if err != nil {
		t.Fatalf("PayPalOperationProofOwnerAction(%q) error = %v, want nil", plan.RunID, err)
	}
	proof := mintPayPalOperationProofOwnerProof(t, action)
	receipt, err := service.RunPayPalOperationProof(context.Background(), plan.RunID, action, proof, syntheticOperationProofReadCapability)
	if err != nil {
		t.Fatalf("RunPayPalOperationProof(exact owner proof) error = %v, want nil", err)
	}
	if receipt.State != "verified" || receipt.ProviderAPIRequests != 2 || !receipt.ProviderStateChangeAttempted ||
		!receipt.ReceiptIntegrityVerified || receipt.NormalDispatchEnabled || receipt.MerchantRoleQualified ||
		receipt.OperationObservation.Status != "observed_for_this_exact_operation_only" ||
		receipt.OperationObservation.ReusableForOtherOperation || receipt.ProviderInvoiceIDSHA256 != payPalOperationProofIDFingerprint(transport.create.ID) {
		t.Fatalf("RunPayPalOperationProof(exact owner proof) receipt = %+v, want exact create/read proof bound only to this operation", receipt)
	}
	if got := strings.Join(transport.calls, "|"); got != "create|read" {
		t.Fatalf("RunPayPalOperationProof(exact owner proof) adapter calls = %q, want exactly one create and one read", got)
	}
	if len(transport.readInvoiceIDs) != 1 || transport.readInvoiceIDs[0] != transport.create.ID {
		t.Fatalf("RunPayPalOperationProof(exact owner proof) read IDs = %v, want same returned ID %q", transport.readInvoiceIDs, transport.create.ID)
	}
	encoded, err := json.Marshal(receipt)
	if err != nil {
		t.Fatalf("json.Marshal(redacted operation proof receipt) error = %v, want nil", err)
	}
	if strings.Contains(string(encoded), transport.create.ID) {
		t.Errorf("PayPal operation proof response contains raw provider invoice ID: %s", encoded)
	}
	listed, err := service.ListPayPalOperationProofs(context.Background(), 20)
	if err != nil || len(listed.Runs) != 1 || listed.Runs[0].State != "verified" || !listed.ReadOnly {
		t.Fatalf("ListPayPalOperationProofs(verified exact run) = %+v, error %v, want one verified redacted read-only receipt", listed, err)
	}
	read, err := service.ReadPayPalOperationProof(context.Background(), plan.RunID)
	if err != nil || read.RunID != plan.RunID || read.State != "verified" || !read.ReceiptIntegrityVerified {
		t.Fatalf("ReadPayPalOperationProof(%q) = %+v, error %v, want integrity-verified receipt", plan.RunID, read, err)
	}
}

func TestPayPalOperationProofDoesNotReadWithoutExactCapability(t *testing.T) {
	service, transport, plan := preparePayPalOperationProofTestPlan(t)
	transport.create.Detail.InvoiceNumber = plan.InvoiceNumber
	action, err := service.PayPalOperationProofOwnerAction(plan.RunID)
	if err != nil {
		t.Fatalf("PayPalOperationProofOwnerAction(%q) error = %v, want nil", plan.RunID, err)
	}
	proof := mintPayPalOperationProofOwnerProof(t, action)
	receipt, err := service.RunPayPalOperationProof(context.Background(), plan.RunID, action, proof, nil)
	if err != nil || receipt.State != "unknown" || receipt.ProviderAPIRequests != 1 || receipt.StopReason != "same_id_invoice_read_capability_unavailable" {
		t.Fatalf("RunPayPalOperationProof(missing exact-ID read capability) = %+v, error %v, want UNKNOWN after the one Create and before GET", receipt, err)
	}
	if got := strings.Join(transport.calls, "|"); got != "create" {
		t.Errorf("RunPayPalOperationProof(missing exact-ID read capability) adapter calls = %q, want one Create and no GET", got)
	}
	read, err := service.ReadPayPalOperationProof(context.Background(), plan.RunID)
	if err != nil || read.State != "unknown" || !read.ReceiptIntegrityVerified {
		t.Errorf("ReadPayPalOperationProof(missing exact-ID read capability) = %+v, error %v, want integrity-verified UNKNOWN receipt", read, err)
	}
}

func TestPayPalOperationProofRejectsStaleReadinessBeforeProviderCall(t *testing.T) {
	service, transport, plan := preparePayPalOperationProofTestPlan(t)
	action, err := service.PayPalOperationProofOwnerAction(plan.RunID)
	if err != nil {
		t.Fatalf("PayPalOperationProofOwnerAction(%q) error = %v, want nil", plan.RunID, err)
	}
	proof := mintPayPalOperationProofOwnerProof(t, action)
	service.newBuild = func() (PayPalQualificationBuildIdentity, error) {
		return PayPalQualificationBuildIdentity{
			Commit: "1123456789abcdef0123456789abcdef01234567", Modified: false,
			ExecutableSHA256: strings.Repeat("e", 64), APIContractVersion: service.APIContractVersion,
		}, nil
	}
	if _, err := service.RunPayPalOperationProof(context.Background(), plan.RunID, action, proof, syntheticOperationProofReadCapability); !errors.Is(err, ErrPayPalOperationProofBlocked) {
		t.Fatalf("RunPayPalOperationProof(stale build readiness) error = %v, want ErrPayPalOperationProofBlocked", err)
	}
	if len(transport.calls) != 0 {
		t.Errorf("RunPayPalOperationProof(stale build readiness) provider calls = %v, want zero", transport.calls)
	}
}

func TestPayPalOperationProofMismatchAndLostReplyBecomeUnknownWithoutRetry(t *testing.T) {
	tests := []struct {
		name      string
		prepare   func(*qualificationTransportFake)
		wantCalls string
	}{
		{
			name: "mismatching same-ID readback",
			prepare: func(transport *qualificationTransportFake) {
				transport.read.ProviderID = false
				transport.readErr = ErrPayPalReadbackMismatch
			},
			wantCalls: "create|read",
		},
		{
			name: "lost Create reply",
			prepare: func(transport *qualificationTransportFake) {
				transport.createErr = &paypalRequestError{operation: "draft creation", outcomeUnknown: true}
			},
			wantCalls: "create",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service, transport, plan := preparePayPalOperationProofTestPlan(t)
			transport.create.Detail.InvoiceNumber = plan.InvoiceNumber
			test.prepare(transport)
			action, err := service.PayPalOperationProofOwnerAction(plan.RunID)
			if err != nil {
				t.Fatalf("PayPalOperationProofOwnerAction(%q) error = %v, want nil", plan.RunID, err)
			}
			proof := mintPayPalOperationProofOwnerProof(t, action)
			receipt, err := service.RunPayPalOperationProof(context.Background(), plan.RunID, action, proof, syntheticOperationProofReadCapability)
			if err != nil || receipt.State != "unknown" {
				t.Fatalf("RunPayPalOperationProof(%s) = %+v, error %v, want durable UNKNOWN", test.name, receipt, err)
			}
			if got := strings.Join(transport.calls, "|"); got != test.wantCalls {
				t.Fatalf("RunPayPalOperationProof(%s) adapter calls = %q, want %q with no replay/search", test.name, got, test.wantCalls)
			}
			read, err := service.ReadPayPalOperationProof(context.Background(), plan.RunID)
			if err != nil || read.State != "unknown" || !read.ReceiptIntegrityVerified {
				t.Fatalf("ReadPayPalOperationProof(%s) = %+v, error %v, want integrity-verified UNKNOWN receipt", test.name, read, err)
			}
			if _, err := service.RunPayPalOperationProof(context.Background(), plan.RunID, action, proof, syntheticOperationProofReadCapability); !errors.Is(err, ErrPayPalOperationProofExpired) {
				t.Errorf("RunPayPalOperationProof(%s replay) error = %v, want expired/consumed plan", test.name, err)
			}
			if got := strings.Join(transport.calls, "|"); got != test.wantCalls {
				t.Errorf("RunPayPalOperationProof(%s replay) adapter calls = %q, want unchanged %q", test.name, got, test.wantCalls)
			}
		})
	}
}
