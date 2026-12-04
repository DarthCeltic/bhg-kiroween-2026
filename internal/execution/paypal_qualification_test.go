package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type qualificationTransportFake struct {
	searches       []qualificationSearchResult
	create         paypalInvoice
	createErr      error
	read           paypalQualificationReadbackMatches
	readErr        error
	replaySameID   bool
	replayErr      error
	calls          []string
	readInvoiceIDs []string
}

type qualificationSearchResult struct {
	count  int
	items  []paypalQualificationSearchItem
	status int
	digest string
	err    error
}

func (f *qualificationTransportFake) searchQualificationInvoices(_ context.Context, invoiceNumber string, draftOnly bool) (int, []paypalQualificationSearchItem, int, string, error) {
	f.calls = append(f.calls, "search:"+invoiceNumber+":"+map[bool]string{true: "draft", false: "any"}[draftOnly])
	if len(f.searches) == 0 {
		return 0, nil, 0, "", ErrPayPalUnavailable
	}
	result := f.searches[0]
	f.searches = f.searches[1:]
	return result.count, result.items, result.status, result.digest, result.err
}

func (f *qualificationTransportFake) createQualificationDraft(_ context.Context, _, _ string, _ []byte, _ string) (paypalInvoice, int, string, error) {
	f.calls = append(f.calls, "create")
	return f.create, 201, testQualificationResponseDigest, f.createErr
}

func (f *qualificationTransportFake) readQualificationInvoice(_ context.Context, invoiceID string, _ []byte) (paypalQualificationReadbackMatches, int, string, error) {
	f.calls = append(f.calls, "read")
	f.readInvoiceIDs = append(f.readInvoiceIDs, invoiceID)
	return f.read, 200, testQualificationResponseDigest, f.readErr
}

func (f *qualificationTransportFake) replayQualificationDraft(_ context.Context, _, _ string, _ []byte, _, _ string) (bool, int, string, error) {
	f.calls = append(f.calls, "replay")
	return f.replaySameID, 201, testQualificationResponseDigest, f.replayErr
}

const testQualificationResponseDigest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestPayPalSandboxQualificationRunsBoundedBaselineAndKeepsReceiptRedacted(t *testing.T) {
	service, transport := newReadyPayPalQualification(t)
	plan, err := service.Prepare(context.Background(), PayPalQualificationDraftInput{
		InvoicerEmail:  "sb-bhgmerchant01@business.example.com",
		RecipientEmail: "sb-bhgbuyer01@personal.example.com",
	})
	if err != nil {
		t.Fatalf("PayPalSandboxQualification.Prepare(synthetic Sandbox accounts) error = %v, want nil", err)
	}
	if plan.InvoiceNumber != "BHGQ-"+strings.TrimPrefix(plan.RunID, "pqr_")[:16] || len(plan.InvoiceNumber) != 21 || plan.MaxPossibleDrafts != 2 || plan.DispatchEnabled {
		t.Fatalf("PayPalSandboxQualification.Prepare() plan = %#v, want unique 21-character BHGQ number, at most two possible drafts, and dispatch disabled", plan)
	}
	transport.searches = []qualificationSearchResult{
		{count: 0, items: []paypalQualificationSearchItem{}, status: 200, digest: testQualificationResponseDigest},
		{count: 1, items: []paypalQualificationSearchItem{{ID: "INV2-SYNTHETIC-0003", Status: "DRAFT", InvoiceNumber: plan.InvoiceNumber}}, status: 200, digest: testQualificationResponseDigest},
	}

	confirmation := qualificationConfirmation(plan)
	result, err := service.Run(context.Background(), plan.RunID, confirmation)
	if err != nil {
		t.Fatalf("PayPalSandboxQualification.Run(confirmed synthetic fixture) error = %v, want nil", err)
	}
	if result.State != "candidate_pass" || result.InvoiceAPICalls != 5 || !result.ProviderStateChangeAttempted || result.NormalDispatchEnabled || result.AdapterGate != "not_qualified" || !result.ReceiptSaved {
		t.Fatalf("PayPalSandboxQualification.Run(confirmed synthetic fixture) = %#v, want candidate pass, five invoice calls, retained receipt, normal dispatch disabled, adapter gate not qualified", result)
	}
	capability := result.CapabilityObservation
	if capability.Status != paypalQualificationObserved || capability.IntegrationMode != paypalQualificationDirectMode ||
		capability.Operation != paypalQualificationOperation || capability.OperationID != plan.OperationID ||
		capability.PayloadSHA256 != plan.PayloadSHA256 || capability.IdentityAccountType != "BUSINESS" ||
		capability.AccountReference != plan.AccountReference || capability.IdentityCheckID != plan.IdentityCheckID ||
		capability.ScopeCheckID != plan.ScopeCheckID || capability.InvoiceReadCheckID != plan.InvoiceReadCheckID ||
		!isSHA256Hex(capability.CredentialFingerprintSHA256) || !isSHA256Hex(capability.EvidenceSHA256) ||
		capability.ReceiptReference != result.ReceiptPathReference || capability.MerchantRoleEvidence != paypalQualificationRoleMissing ||
		capability.MerchantRoleQualified {
		t.Fatalf("qualification first-party capability observation = %#v, want exact readback-bound direct create observation with merchant-role evidence absent", capability)
	}
	wantCalls := []string{
		"search:" + plan.InvoiceNumber + ":any", "create", "read", "replay", "search:" + plan.InvoiceNumber + ":draft",
	}
	if strings.Join(transport.calls, "|") != strings.Join(wantCalls, "|") {
		t.Errorf("qualification transport calls = %v, want ordered baseline %v", transport.calls, wantCalls)
	}
	if err := service.VerifyReceipt(plan.RunID); err != nil {
		t.Fatalf("PayPalSandboxQualification.VerifyReceipt(%q) error = %v, want nil", plan.RunID, err)
	}
	runs, err := service.ListRuns(context.Background(), 20)
	if err != nil || len(runs.Runs) != 1 || !runs.ReadOnly || runs.Runs[0].State != "candidate_pass" ||
		!runs.Runs[0].ReceiptIntegrityVerified || runs.Runs[0].InvoiceAPICalls != 5 || !runs.Runs[0].Finished ||
		runs.Runs[0].AdapterGate != "not_qualified" || runs.Runs[0].NormalDispatchEnabled ||
		runs.Runs[0].OperationID != plan.OperationID || runs.Runs[0].PayloadSHA256 != plan.PayloadSHA256 {
		t.Fatalf("PayPalSandboxQualification.ListRuns(completed synthetic run) = %#v, error %v, want one verified read-only candidate summary", runs, err)
	}
	if got := runs.Runs[0].CapabilityObservation; got.Status != paypalQualificationObserved || got.EvidenceSHA256 != capability.EvidenceSHA256 ||
		got.CredentialFingerprintSHA256 != capability.CredentialFingerprintSHA256 || got.IntegrationMode != capability.IntegrationMode ||
		got.Operation != capability.Operation || got.OperationID != plan.OperationID ||
		got.PayloadSHA256 != plan.PayloadSHA256 || got.MerchantRoleQualified {
		t.Fatalf("read-only qualification history capability observation = %#v, want the exact retained operation observation and no merchant-role qualification", got)
	}
	entries, err := os.ReadDir(filepath.Join(service.Root, "runs", plan.RunID))
	if err != nil || len(entries) != 1 || entries[0].Name() != "receipt.jsonl" {
		t.Fatalf("qualification run directory entries = %v, error %v, want only receipt.jsonl", entries, err)
	}
	receipt, err := os.ReadFile(filepath.Join(service.Root, "runs", plan.RunID, "receipt.jsonl"))
	if err != nil {
		t.Fatalf("read redacted qualification receipt: %v", err)
	}
	for _, privateValue := range []string{"sb-bhgmerchant01", "sb-bhgbuyer01", "BHG Sandbox Merchant", "Synthetic one-dollar"} {
		if strings.Contains(string(receipt), privateValue) {
			t.Errorf("qualification receipt exposed transient fixture value %q", privateValue)
		}
	}
}

func TestPayPalSandboxQualificationRequiresVerifiedBusinessIdentityBeforeProbe(t *testing.T) {
	service, transport := newReadyPayPalQualification(t)
	identity := PayPalSandboxAccountIdentityStatus{
		CheckID: "pai_00000000000000000000000000000092", CheckedAt: service.now().Add(-time.Hour),
		AccountType: "PERSONAL", VerifiedAccount: true,
		accountFingerprintSHA256: strings.Repeat("a", 64),
	}
	identity.AccountReference = payPalAccountReference(identity.accountFingerprintSHA256)
	identity.EvidenceSHA256 = payPalIdentityEvidenceDigest(identity, paypalCredentialFingerprint("synthetic-qualification-client"))
	if err := service.Ledger.recordPayPalSandboxAccountIdentity(context.Background(), identity, paypalCredentialFingerprint("synthetic-qualification-client")); err != nil {
		t.Fatalf("record synthetic PERSONAL account identity: %v", err)
	}

	readiness, err := service.Readiness(context.Background())
	if err != nil {
		t.Fatalf("PayPalSandboxQualification.Readiness(PERSONAL identity) error = %v, want fail-closed readiness", err)
	}
	if readiness.Ready || readiness.IdentityAccountType != "PERSONAL" || !containsQualificationBlocker(readiness.Blockers, "sandbox_business_account_identity_required") {
		t.Fatalf("PayPalSandboxQualification.Readiness(PERSONAL identity) = %#v, want explicit BUSINESS-account blocker", readiness)
	}
	_, err = service.Prepare(context.Background(), PayPalQualificationDraftInput{
		InvoicerEmail:  "sb-bhgmerchantbusiness01@business.example.com",
		RecipientEmail: "sb-bhgbuyerbusiness01@personal.example.com",
	})
	if !errors.Is(err, ErrPayPalQualificationBlocked) {
		t.Fatalf("PayPalSandboxQualification.Prepare(PERSONAL identity) error = %v, want blocked", err)
	}
	if len(transport.calls) != 0 || len(service.plans) != 0 {
		t.Fatalf("qualification work after PERSONAL refusal = calls %v, plans %d; want none", transport.calls, len(service.plans))
	}
}

func TestPayPalSandboxQualificationRechecksBusinessIdentityBeforeExecution(t *testing.T) {
	service, transport := newReadyPayPalQualification(t)
	plan, err := service.Prepare(context.Background(), PayPalQualificationDraftInput{
		InvoicerEmail:  "sb-bhgmerchantrecheck01@business.example.com",
		RecipientEmail: "sb-bhgbuyerrecheck01@personal.example.com",
	})
	if err != nil {
		t.Fatalf("PayPalSandboxQualification.Prepare(synthetic BUSINESS identity) error = %v, want nil", err)
	}
	identity := PayPalSandboxAccountIdentityStatus{
		CheckID: "pai_00000000000000000000000000000092", CheckedAt: service.now(),
		AccountType: "PERSONAL", VerifiedAccount: true,
		accountFingerprintSHA256: strings.Repeat("a", 64),
	}
	identity.AccountReference = payPalAccountReference(identity.accountFingerprintSHA256)
	identity.EvidenceSHA256 = payPalIdentityEvidenceDigest(identity, paypalCredentialFingerprint("synthetic-qualification-client"))
	if err := service.Ledger.recordPayPalSandboxAccountIdentity(context.Background(), identity, paypalCredentialFingerprint("synthetic-qualification-client")); err != nil {
		t.Fatalf("record changed synthetic PERSONAL account identity: %v", err)
	}

	if _, err := service.Run(context.Background(), plan.RunID, qualificationConfirmation(plan)); !errors.Is(err, ErrPayPalQualificationBlocked) {
		t.Fatalf("PayPalSandboxQualification.Run(after identity changed) error = %v, want blocked", err)
	}
	if len(transport.calls) != 0 {
		t.Fatalf("qualification transport calls after account-type drift = %v, want none", transport.calls)
	}
	if _, err := os.Stat(filepath.Join(service.Root, "runs", plan.RunID)); !os.IsNotExist(err) {
		t.Fatalf("qualification receipt after account-type drift stat error = %v, want no provider-run receipt", err)
	}
}

func TestPayPalSandboxQualificationReadbackMismatchIsInconclusiveNotCapability(t *testing.T) {
	service, transport := newReadyPayPalQualification(t)
	transport.read.ProviderID = false
	plan, err := service.Prepare(context.Background(), PayPalQualificationDraftInput{
		InvoicerEmail:  "sb-bhgmerchantreadback01@business.example.com",
		RecipientEmail: "sb-bhgbuyerreadback01@personal.example.com",
	})
	if err != nil {
		t.Fatalf("PayPalSandboxQualification.Prepare(synthetic BUSINESS identity) error = %v, want nil", err)
	}
	result, err := service.Run(context.Background(), plan.RunID, qualificationConfirmation(plan))
	if err != nil {
		t.Fatalf("PayPalSandboxQualification.Run(readback mismatch) error = %v, want retained review result", err)
	}
	if result.State != "review_required" || result.CapabilityObservation.Status != paypalQualificationInconclusive ||
		result.CapabilityObservation.MerchantRoleQualified || result.NormalDispatchEnabled || result.AdapterGate != "not_qualified" {
		t.Fatalf("qualification result after mismatched readback = %#v, want inconclusive capability and closed dispatch/gate", result)
	}
	runs, err := service.ListRuns(context.Background(), 20)
	if err != nil || len(runs.Runs) != 1 || runs.Runs[0].CapabilityObservation.Status != paypalQualificationInconclusive ||
		!runs.Runs[0].ReceiptIntegrityVerified {
		t.Fatalf("qualification history after mismatched readback = %#v, error %v, want retained inconclusive receipt", runs, err)
	}
}

func containsQualificationBlocker(blockers []string, want string) bool {
	for _, blocker := range blockers {
		if blocker == want {
			return true
		}
	}
	return false
}

func TestPayPalSandboxQualificationBlocksUnqualifiedSameUserIsolation(t *testing.T) {
	service, transport := newReadyPayPalQualification(t)
	service.allowExternalRequests = false

	readiness, err := service.Readiness(context.Background())
	if err != nil {
		t.Fatalf("PayPalSandboxQualification.Readiness(unqualified isolation) error = %v, want nil readiness", err)
	}
	foundIsolationBlocker := false
	for _, blocker := range readiness.Blockers {
		if blocker == "same_user_process_isolation_not_qualified" {
			foundIsolationBlocker = true
			break
		}
	}
	if readiness.Ready || !foundIsolationBlocker {
		t.Fatalf("PayPalSandboxQualification.Readiness(unqualified isolation) = %#v, want not ready with same_user_process_isolation_not_qualified", readiness)
	}

	_, err = service.Prepare(context.Background(), PayPalQualificationDraftInput{
		InvoicerEmail:  "sb-bhgmerchant01@business.example.com",
		RecipientEmail: "sb-bhgbuyer01@personal.example.com",
	})
	if !errors.Is(err, ErrPayPalQualificationBlocked) {
		t.Fatalf("PayPalSandboxQualification.Prepare(unqualified isolation) error = %v, want ErrPayPalQualificationBlocked", err)
	}
	if len(transport.calls) != 0 || len(service.plans) != 0 {
		t.Errorf("qualification work after isolation refusal = provider calls %v, prepared plans %d; want none", transport.calls, len(service.plans))
	}
}

func TestPayPalSandboxQualificationListRunsMarksInterruptedWriteUnknown(t *testing.T) {
	service, _ := newReadyPayPalQualification(t)
	plan, err := service.Prepare(context.Background(), PayPalQualificationDraftInput{
		InvoicerEmail:  "sb-bhgmerchant05@business.example.com",
		RecipientEmail: "sb-bhgbuyer05@personal.example.com",
	})
	if err != nil {
		t.Fatalf("PayPalSandboxQualification.Prepare(synthetic Sandbox accounts) error = %v, want nil", err)
	}
	build := service.newBuild
	buildIdentity, err := build()
	if err != nil {
		t.Fatalf("current synthetic build identity() error = %v, want nil", err)
	}
	buildIdentity.APIContractVersion = service.APIContractVersion
	confirmation := qualificationConfirmation(plan)
	receipt, err := newPayPalQualificationReceipt(service.Root, plan.RunID, buildIdentity, plan,
		paypalCredentialFingerprint("synthetic-qualification-client"), confirmation, time.Now().UTC())
	if err != nil {
		t.Fatalf("newPayPalQualificationReceipt(interrupted synthetic run) error = %v, want nil", err)
	}
	if err := receipt.append("run_started", "running", "", paypalQualificationReceiptEvent{OccurredAt: time.Now().UTC()}); err != nil {
		t.Fatalf("paypalQualificationReceipt.append(start) error = %v, want nil", err)
	}
	if err := receipt.append("call_intent", "running", "", paypalQualificationReceiptEvent{
		Step: "create", Method: "POST", Endpoint: paypalInvoicesPath, Attempt: 1,
		ProviderWriteAttempt: true, OccurredAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("paypalQualificationReceipt.append(write intent) error = %v, want nil", err)
	}
	if err := receipt.close(); err != nil {
		t.Fatalf("paypalQualificationReceipt.close(interrupted synthetic run) error = %v, want nil", err)
	}

	runs, err := service.ListRuns(context.Background(), 20)
	if err != nil || len(runs.Runs) != 1 {
		t.Fatalf("PayPalSandboxQualification.ListRuns(interrupted write) = %#v, error %v, want one retained run", runs, err)
	}
	got := runs.Runs[0]
	if got.State != "unknown" || got.StopReason != "provider_write_may_have_reached_paypal" || got.Finished ||
		!got.ProviderStateChangeAttempted || got.InvoiceAPICalls != 1 || len(got.Steps) != 1 || got.Steps[0].Outcome != "incomplete" {
		t.Fatalf("PayPalSandboxQualification.ListRuns(interrupted write) summary = %#v, want UNKNOWN with one incomplete write and no terminal receipt", got)
	}
	if got.CapabilityObservation.Status != paypalQualificationInconclusive || got.CapabilityObservation.MerchantRoleQualified ||
		got.AdapterGate != "not_qualified" || got.NormalDispatchEnabled {
		t.Fatalf("interrupted write capability observation = %#v, want inconclusive with merchant role and dispatch closed", got.CapabilityObservation)
	}
}

func TestPayPalSandboxQualificationRetriesTransientSearchOnlyOnce(t *testing.T) {
	service, transport := newReadyPayPalQualification(t)
	plan, err := service.Prepare(context.Background(), PayPalQualificationDraftInput{
		InvoicerEmail:  "sb-bhgmerchant06@business.example.com",
		RecipientEmail: "sb-bhgbuyer06@personal.example.com",
	})
	if err != nil {
		t.Fatalf("PayPalSandboxQualification.Prepare(synthetic Sandbox accounts) error = %v, want nil", err)
	}
	transport.searches = []qualificationSearchResult{
		{status: 0, err: &paypalRequestError{operation: "invoice search", retryableRead: true}},
		{count: 0, items: []paypalQualificationSearchItem{}, status: 200, digest: testQualificationResponseDigest},
		{count: 1, items: []paypalQualificationSearchItem{{ID: "INV2-SYNTHETIC-0003", Status: "DRAFT", InvoiceNumber: plan.InvoiceNumber}}, status: 200, digest: testQualificationResponseDigest},
	}
	result, err := service.Run(context.Background(), plan.RunID, qualificationConfirmation(plan))
	if err != nil || result.State != "candidate_pass" || result.InvoiceAPICalls != 6 {
		t.Fatalf("PayPalSandboxQualification.Run(one transient read error) = %#v, error %v, want candidate pass after one read-only retry", result, err)
	}
	if len(transport.calls) != 6 || transport.calls[0] != transport.calls[1] || transport.calls[2] != "create" {
		t.Fatalf("qualification calls after transient initial search = %v, want one repeated search then a single create and baseline remainder", transport.calls)
	}
}

func TestPayPalSandboxQualificationRejectsWrongConfirmationBeforeAnyProviderCall(t *testing.T) {
	service, transport := newReadyPayPalQualification(t)
	plan, err := service.Prepare(context.Background(), PayPalQualificationDraftInput{
		InvoicerEmail:  "sb-bhgmerchant02@business.example.com",
		RecipientEmail: "sb-bhgbuyer02@personal.example.com",
	})
	if err != nil {
		t.Fatalf("PayPalSandboxQualification.Prepare(synthetic Sandbox accounts) error = %v, want nil", err)
	}
	confirmation := qualificationConfirmation(plan)
	confirmation.PayloadSHA256 = strings.Repeat("0", 64)
	if _, err := service.Run(context.Background(), plan.RunID, confirmation); !errors.Is(err, ErrPayPalQualificationConfirmation) {
		t.Fatalf("PayPalSandboxQualification.Run(wrong payload digest) error = %v, want confirmation refusal", err)
	}
	if len(transport.calls) != 0 {
		t.Errorf("PayPalSandboxQualification.Run(wrong payload digest) made provider calls %v, want none", transport.calls)
	}
	if _, err := os.Stat(filepath.Join(service.Root, "runs", plan.RunID)); !os.IsNotExist(err) {
		t.Errorf("PayPalSandboxQualification.Run(wrong payload digest) receipt path stat error = %v, want no run receipt", err)
	}
}

func TestPayPalSandboxQualificationStopsAmbiguousCreateWithoutReplay(t *testing.T) {
	service, transport := newReadyPayPalQualification(t)
	plan, err := service.Prepare(context.Background(), PayPalQualificationDraftInput{
		InvoicerEmail:  "sb-bhgmerchant03@business.example.com",
		RecipientEmail: "sb-bhgbuyer03@personal.example.com",
	})
	if err != nil {
		t.Fatalf("PayPalSandboxQualification.Prepare(synthetic Sandbox accounts) error = %v, want nil", err)
	}
	transport.createErr = &paypalRequestError{operation: "draft creation", outcomeUnknown: true}
	transport.searches = []qualificationSearchResult{
		{count: 0, items: []paypalQualificationSearchItem{}, status: 200, digest: testQualificationResponseDigest},
		{count: 1, items: []paypalQualificationSearchItem{{ID: "INV2-SYNTHETIC-0003", Status: "DRAFT", InvoiceNumber: plan.InvoiceNumber}}, status: 200, digest: testQualificationResponseDigest},
	}
	result, err := service.Run(context.Background(), plan.RunID, qualificationConfirmation(plan))
	if err != nil {
		t.Fatalf("PayPalSandboxQualification.Run(ambiguous create with unique readback) error = %v, want retained review result", err)
	}
	if result.State != "review_required" || result.StopReason != "ambiguous_create_verified_without_idempotency_replay" || result.InvoiceAPICalls != 4 {
		t.Fatalf("PayPalSandboxQualification.Run(ambiguous create) = %#v, want review-required after initial search, one create, one reconciliation search, and one GET", result)
	}
	wantCalls := []string{
		"search:" + plan.InvoiceNumber + ":any", "create", "search:" + plan.InvoiceNumber + ":any", "read",
	}
	if strings.Join(transport.calls, "|") != strings.Join(wantCalls, "|") {
		t.Errorf("ambiguous qualification calls = %v, want no create retry or replay: %v", transport.calls, wantCalls)
	}
	if err := service.VerifyReceipt(plan.RunID); err != nil {
		t.Fatalf("PayPalSandboxQualification.VerifyReceipt(ambiguous run %q) error = %v, want nil", plan.RunID, err)
	}
}

func TestPayPalSandboxQualificationRequiresGeneratedSandboxAddresses(t *testing.T) {
	service, transport := newReadyPayPalQualification(t)
	_, err := service.Prepare(context.Background(), PayPalQualificationDraftInput{
		InvoicerEmail:  "owner@example.com",
		RecipientEmail: "buyer@example.org",
	})
	if !errors.Is(err, ErrInvalidPayPalDraft) {
		t.Fatalf("PayPalSandboxQualification.Prepare(non-Sandbox addresses) error = %v, want ErrInvalidPayPalDraft", err)
	}
	tooLongBusinessAddress := "sb-" + strings.Repeat("a", 232) + "@business.example.com"
	_, err = service.Prepare(context.Background(), PayPalQualificationDraftInput{
		InvoicerEmail: tooLongBusinessAddress, RecipientEmail: "sb-bhgbuyer04@personal.example.com",
	})
	if !errors.Is(err, ErrInvalidPayPalDraft) {
		t.Fatalf("PayPalSandboxQualification.Prepare(overlong Sandbox address, %d bytes) error = %v, want ErrInvalidPayPalDraft", len(tooLongBusinessAddress), err)
	}
	if len(transport.calls) != 0 {
		t.Errorf("PayPalSandboxQualification.Prepare(non-Sandbox addresses) made provider calls %v, want none", transport.calls)
	}
}

func TestVerifyPayPalQualificationReceiptDetectsEditedLine(t *testing.T) {
	service, _ := newReadyPayPalQualification(t)
	plan, err := service.Prepare(context.Background(), PayPalQualificationDraftInput{
		InvoicerEmail:  "sb-bhgmerchant04@business.example.com",
		RecipientEmail: "sb-bhgbuyer04@personal.example.com",
	})
	if err != nil {
		t.Fatalf("PayPalSandboxQualification.Prepare(synthetic Sandbox accounts) error = %v, want nil", err)
	}
	confirmation := qualificationConfirmation(plan)
	receipt, err := newPayPalQualificationReceipt(service.Root, plan.RunID, PayPalQualificationBuildIdentity{
		Commit: "0123456789abcdef0123456789abcdef01234567", ExecutableSHA256: strings.Repeat("f", 64), APIContractVersion: 11,
	}, plan, paypalCredentialFingerprint("synthetic-client"), confirmation, time.Now())
	if err != nil {
		t.Fatalf("newPayPalQualificationReceipt(synthetic fixture) error = %v, want nil", err)
	}
	if err := receipt.append("run_started", "running", "", paypalQualificationReceiptEvent{OccurredAt: time.Now()}); err != nil {
		t.Fatalf("paypalQualificationReceipt.append(start) error = %v, want nil", err)
	}
	if err := receipt.append("call_intent", "running", "", paypalQualificationReceiptEvent{
		Step: "initial_exact_search", Method: "POST", Endpoint: paypalSearchInvoicesPath,
		Attempt: 1, OccurredAt: time.Now(),
	}); err != nil {
		t.Fatalf("paypalQualificationReceipt.append(read intent) error = %v, want nil", err)
	}
	if err := receipt.append("call_result", "passed", "", paypalQualificationReceiptEvent{
		Step: "initial_exact_search", Method: "POST", Endpoint: paypalSearchInvoicesPath,
		Attempt: 1, HTTPStatus: 200, ResponseSHA256: testQualificationResponseDigest,
		OccurredAt: time.Now(), DurationMS: 42,
	}); err != nil {
		t.Fatalf("paypalQualificationReceipt.append(read result) error = %v, want nil", err)
	}
	if err := receipt.append("run_finished", "failed", "synthetic_stop", paypalQualificationReceiptEvent{OccurredAt: time.Now()}); err != nil {
		t.Fatalf("paypalQualificationReceipt.append(finish) error = %v, want nil", err)
	}
	if err := receipt.close(); err != nil {
		t.Fatalf("paypalQualificationReceipt.close() error = %v, want nil", err)
	}
	path := filepath.Join(service.Root, "runs", plan.RunID, "receipt.jsonl")
	if err := verifyPayPalQualificationReceipt(path, plan.RunID); err != nil {
		t.Fatalf("verifyPayPalQualificationReceipt(valid synthetic chain) error = %v, want nil", err)
	}
	events, err := readPayPalQualificationReceipt(path)
	var duration int64
	if len(events) > 2 {
		duration = events[2].DurationMS
	}
	if err != nil || len(events) != 4 || duration != 42 {
		t.Fatalf("readPayPalQualificationReceipt(timed synthetic result) = %d events, duration %d, error %v, want duration retained as 42 ms", len(events), duration, err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read synthetic qualification receipt: %v", err)
	}
	for _, mutation := range []struct {
		name string
		from string
		to   string
	}{
		{name: "identity type", from: `"identity_account_type":"BUSINESS"`, to: `"identity_account_type":"PERSONAL"`},
		{name: "integration mode", from: `"integration_mode":"direct_app_credentials_without_partner_attribution"`, to: `"integration_mode":"third_party"`},
	} {
		tampered := strings.Replace(string(contents), mutation.from, mutation.to, 1)
		if tampered == string(contents) {
			t.Fatalf("synthetic receipt did not contain the expected %s to tamper", mutation.name)
		}
		if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
			t.Fatalf("tamper synthetic %s: %v", mutation.name, err)
		}
		if err := verifyPayPalQualificationReceipt(path, plan.RunID); !errors.Is(err, ErrPayPalQualificationReceipt) {
			t.Fatalf("verifyPayPalQualificationReceipt(tampered %s) error = %v, want ErrPayPalQualificationReceipt", mutation.name, err)
		}
	}
}

func newReadyPayPalQualification(t *testing.T) (*PayPalSandboxQualification, *qualificationTransportFake) {
	t.Helper()
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("openSyntheticLedger(qualification fixture) error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	clientID := "synthetic-qualification-client"
	fingerprint := paypalCredentialFingerprint(clientID)
	checkedAt := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	scope := PayPalSandboxScopeStatus{
		CheckID: "psc_00000000000000000000000000000091", CheckedAt: checkedAt,
		InvoiceRead: true, InvoiceManage: true, credentialFingerprintSHA256: fingerprint,
	}
	scope.EvidenceSHA256 = payPalScopeEvidenceDigest(scope, fingerprint)
	if err := ledger.recordPayPalSandboxScopeCheck(context.Background(), scope); err != nil {
		t.Fatalf("recordPayPalSandboxScopeCheck(qualification fixture) error = %v, want nil", err)
	}
	identity := PayPalSandboxAccountIdentityStatus{
		CheckID: "pai_00000000000000000000000000000091", CheckedAt: checkedAt,
		AccountType: "BUSINESS", VerifiedAccount: true,
		accountFingerprintSHA256: strings.Repeat("a", 64),
	}
	identity.AccountReference = payPalAccountReference(identity.accountFingerprintSHA256)
	identity.EvidenceSHA256 = payPalIdentityEvidenceDigest(identity, fingerprint)
	if err := ledger.recordPayPalSandboxAccountIdentity(context.Background(), identity, fingerprint); err != nil {
		t.Fatalf("recordPayPalSandboxAccountIdentity(qualification fixture) error = %v, want nil", err)
	}
	probeNumberHash := sha256.Sum256([]byte("BHGQ-0123456789abcdef0123"))
	read := PayPalSandboxInvoiceReadCheckStatus{
		CheckID: "pir_00000000000000000000000000000091", CheckedAt: checkedAt,
		EndpointAccessible: true, ProbeMatchedExistingInvoice: false,
		credentialFingerprintSHA256: fingerprint,
		probeNumberSHA256:           hex.EncodeToString(probeNumberHash[:]),
	}
	read.EvidenceSHA256 = payPalInvoiceReadCheckEvidenceDigest(read)
	if err := ledger.recordPayPalSandboxInvoiceReadCheck(context.Background(), read); err != nil {
		t.Fatalf("recordPayPalSandboxInvoiceReadCheck(qualification fixture) error = %v, want nil", err)
	}
	client := &paypalClient{clientID: clientID, clientSecret: "synthetic-secret", baseURL: paypalSandboxBaseURL, testOnlyProviderTransport: true, allowExternalRequests: true}
	callback := "http://" + currentBHGListenAddress() + paypalIdentityCallbackPath
	linker := &PayPalSandboxIdentityLinker{
		Ledger: ledger,
		newClient: func() (*paypalClient, string, error) {
			return client, callback, nil
		},
	}
	transport := &qualificationTransportFake{
		searches: []qualificationSearchResult{
			{count: 0, items: []paypalQualificationSearchItem{}, status: 200, digest: testQualificationResponseDigest},
			{count: 1, items: []paypalQualificationSearchItem{{ID: "INV2-SYNTHETIC-0003", Status: "DRAFT", InvoiceNumber: "pending"}}, status: 200, digest: testQualificationResponseDigest},
		},
		create: paypalInvoice{ID: "INV2-SYNTHETIC-0003", Status: "DRAFT"},
		read: paypalQualificationReadbackMatches{
			ProviderID: true, DraftStatus: true, Merchant: true, Recipient: true, InvoiceNumber: true,
			InvoiceDate: true, Currency: true, Memo: true, PaymentTerms: true, LineItems: true, Total: true,
		},
		replaySameID: true,
	}
	service := NewPayPalSandboxQualification(ledger, filepath.Join(t.TempDir(), "qualification"), 11)
	service.allowExternalRequests = true
	service.identityLinker = linker
	service.newBuild = func() (PayPalQualificationBuildIdentity, error) {
		return PayPalQualificationBuildIdentity{
			Commit: "0123456789abcdef0123456789abcdef01234567", Modified: false,
			ExecutableSHA256: strings.Repeat("f", 64),
		}, nil
	}
	service.newTransport = func(*paypalClient) qualificationTransport { return transport }
	service.now = func() time.Time { return checkedAt.Add(time.Hour) }
	return service, transport
}

func qualificationConfirmation(plan PayPalSandboxQualificationPlan) PayPalSandboxQualificationConfirmation {
	return PayPalSandboxQualificationConfirmation{
		OwnerConfirmed: true, RunID: plan.RunID, AccountReference: plan.AccountReference,
		IdentityCheckID: plan.IdentityCheckID, CallbackURL: plan.CallbackURL,
		PayloadSHA256: plan.PayloadSHA256, ConfirmationPhrase: plan.ConfirmationPhrase,
	}
}
