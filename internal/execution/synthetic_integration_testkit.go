//go:build bhg_synthetic_integration

package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

const syntheticIntegrationAccount = "paypal-sandbox:bhg-synthetic-integration"

// seedSyntheticIntegrationDispatchGateFixtures is compiled only for the
// explicitly tagged synthetic integration test build. The regular Go test
// fixture lives in a *_test.go file and is not available to packages that
// import execution while running the API integration suite.
func seedSyntheticIntegrationDispatchGateFixtures(ctx context.Context, db *sql.DB, operationID string) error {
	if db == nil || operationID == "" {
		return ErrDraftNotReady
	}
	fixture := sha256.Sum256([]byte("bhg-synthetic-test-only-dispatch-gate-fixture-v1"))
	evidenceSHA := hex.EncodeToString(fixture[:])
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ErrLedgerUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	operation, err := loadOperation(ctx, tx, operationID)
	if err != nil {
		return ErrDraftNotReady
	}
	for _, gate := range requiredDispatchGates {
		var existing string
		err := tx.QueryRowContext(ctx, `SELECT gate_receipt_id FROM dispatch_gate_receipts
			WHERE operation_id=? AND gate_code=? ORDER BY history_sequence DESC LIMIT 1`, operationID, gate).Scan(&existing)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return ErrLedgerUnavailable
		}
		if gate == gateExactActionApproved && operation.authorization == "pending" {
			continue
		}
		evidenceReceiptID := "synthetic-gate-fixture-" + gate
		if gate == gateExactActionApproved {
			if err := tx.QueryRowContext(ctx, `SELECT approval_id FROM approvals WHERE operation_id=? ORDER BY approved_at DESC LIMIT 1`, operationID).Scan(&evidenceReceiptID); err != nil {
				return ErrDraftNotReady
			}
		}
		policy, ok := dispatchGateEvaluationPolicyFor(gate)
		if !ok {
			return ErrDraftNotReady
		}
		now := time.Now().UTC()
		expiresAt := now.Add(24 * time.Hour)
		if _, err := appendDispatchGateEvaluationTx(ctx, tx, operation, DispatchGateEvaluation{
			GateCode: gate, EvaluatorID: policy.evaluatorID, Outcome: DispatchGateEvaluationQualified,
			Reason:      "Synthetic test fixture only; this is not provider qualification.",
			EvaluatedAt: now, ExpiresAt: &expiresAt,
			Evidence: &DispatchGateEvidence{
				GateCode: gate, Type: policy.evidenceType, Label: "Synthetic test fixture",
				Summary:   "Test-only synthetic receipt; not live provider evidence.",
				ReceiptID: evidenceReceiptID, EvidenceSHA256: evidenceSHA, CheckedAt: &now,
			},
		}); err != nil {
			return ErrLedgerUnavailable
		}
	}
	if err := tx.Commit(); err != nil {
		return ErrLedgerUnavailable
	}
	return nil
}

// SyntheticIntegrationResult contains only redacted evidence from a test-only
// fake provider run. This file is excluded from normal builds and must never
// be enabled in a product package.
type SyntheticIntegrationResult struct {
	OperationID         string                       `json:"operation_id"`
	PayloadSHA256       string                       `json:"payload_sha256"`
	ProviderInvoiceID   string                       `json:"provider_invoice_id"`
	ProviderStatus      string                       `json:"provider_status"`
	CreateCalls         int                          `json:"create_calls"`
	ReadbackCalls       int                          `json:"readback_calls"`
	Activity            OperationActivity            `json:"activity"`
	ReceiptVerification ExecutionReceiptVerification `json:"receipt_verification"`
	TestOnly            bool                         `json:"test_only"`
}

// ApproveAndCreateSyntheticDraftForIntegrationTest routes a test-only verified
// owner proof through the same atomic execution method used by the product
// workflow, with only the local fake adapter and synthetic gate receipts.
func ApproveAndCreateSyntheticDraftForIntegrationTest(
	ctx context.Context,
	ledger *Ledger,
	operationID string,
	proof authority.VerifiedOwnerAction,
) (PayPalDraftCreateReceipt, int, int, error) {
	if ledger == nil || ledger.db == nil || ledger.lock == nil || !operationIDPattern.MatchString(operationID) {
		return PayPalDraftCreateReceipt{}, 0, 0, ErrDraftNotReady
	}
	if err := seedSyntheticIntegrationDispatchGateFixtures(ctx, ledger.db, operationID); err != nil {
		return PayPalDraftCreateReceipt{}, 0, 0, err
	}
	tx, err := ledger.db.BeginTx(ctx, nil)
	if err != nil {
		return PayPalDraftCreateReceipt{}, 0, 0, ErrLedgerUnavailable
	}
	op, err := loadOperation(ctx, tx, operationID)
	_ = tx.Rollback()
	if err != nil || op.accountIdentity != syntheticIntegrationAccount {
		return PayPalDraftCreateReceipt{}, 0, 0, ErrDraftNotReady
	}
	var payload paypalDraftPayload
	if json.Unmarshal(op.payload, &payload) != nil {
		return PayPalDraftCreateReceipt{}, 0, 0, ErrDraftNotReady
	}
	creator := &syntheticIntegrationDraftCreator{}
	validateBinding := func(ctx context.Context, tx *sql.Tx, operation storedOperation) error {
		if tx == nil || operation.operationType != "invoice.draft.create" || operation.environment != "sandbox" ||
			operation.accountIdentity != syntheticIntegrationAccount {
			return ErrApprovalRejected
		}
		if err := requireSyntheticDraftReservationAttestation(ctx, tx, operation.operationID, operation.payload); err != nil {
			return err
		}
		return nil
	}
	invoice, approvalID, err := ledger.approveAndDispatchDraftWithVerifiedOwnerAction(ctx, creator, operationID,
		time.Now().UTC().Add(5*time.Minute), proof, validateBinding, syntheticIntegrationAccount)
	if err != nil {
		return PayPalDraftCreateReceipt{}, creator.createCalls, creator.readbackCalls, err
	}
	return PayPalDraftCreateReceipt{
		OperationID: operationID, ApprovalID: approvalID,
		AccountReference:  payPalOperationAccountReference(syntheticIntegrationAccount),
		ProviderInvoiceID: invoice.ID, InvoiceNumber: payload.Detail.InvoiceNumber,
		ProviderStatus: invoice.Status, PayloadSHA256: op.payloadSHA256,
		ReadbackVerified: true, ProviderContacted: true, CompletedAt: time.Now().UTC(),
	}, creator.createCalls, creator.readbackCalls, nil
}

// SyntheticUnknownDraftFixture is a local-only fake-provider response retained
// by a tagged integration test when the create response is deliberately lost.
// It is not a provider receipt and cannot be loaded by a product build.
type SyntheticUnknownDraftFixture struct {
	OperationID         string `json:"operation_id"`
	ProviderInvoiceJSON []byte `json:"provider_invoice_json"`
	CreateCalls         int    `json:"create_calls"`
	ReadbackCalls       int    `json:"readback_calls"`
}

// SyntheticUnknownDraftReconcilerForIntegrationTest performs a search and
// exact readback against one test-only fake invoice. It intentionally exposes
// no create method, so restart reconciliation cannot repeat the write.
type SyntheticUnknownDraftReconcilerForIntegrationTest struct {
	ledger        *Ledger
	operationID   string
	invoice       paypalInvoice
	searchCalls   int
	readbackCalls int
	searchOutcome string
}

// SetSearchOutcomeForIntegrationTest selects one deterministic read-only fake
// search result for negative UNKNOWN recovery acceptance cases. It has no
// create capability and is excluded from normal product builds by this file's
// build tag.
func (reconciler *SyntheticUnknownDraftReconcilerForIntegrationTest) SetSearchOutcomeForIntegrationTest(outcome string) error {
	if reconciler == nil || (outcome != "no_match" && outcome != "wrong_invoice_number" && outcome != "multiple_matches") {
		return ErrDraftNotReady
	}
	reconciler.searchOutcome = outcome
	return nil
}

// FailApprovedSyntheticDraftAfterCreateForIntegrationTest creates one fake
// invoice, then loses the create response so the production ledger records an
// UNKNOWN outcome. The call is restricted to the tagged synthetic harness.
func FailApprovedSyntheticDraftAfterCreateForIntegrationTest(
	ctx context.Context,
	ledger *Ledger,
	operationID string,
	approvalID string,
	nonce string,
	confirmSyntheticOnly bool,
) (SyntheticUnknownDraftFixture, error) {
	if ledger == nil || ledger.db == nil || ledger.lock == nil || !confirmSyntheticOnly ||
		!operationIDPattern.MatchString(operationID) || approvalID == "" || nonce == "" {
		return SyntheticUnknownDraftFixture{}, ErrDraftNotReady
	}
	var accountIdentity, authorization, executionStatus, approvalOperationID, nonceSHA256 string
	var syntheticOnly int
	if err := ledger.db.QueryRowContext(ctx, `SELECT operation.account_identity, operation.synthetic_only_confirmed,
		operation.authorization_status, operation.execution_status, approval.operation_id, approval.nonce_sha256
		FROM approvals AS approval JOIN operations AS operation ON operation.operation_id=approval.operation_id
		WHERE approval.approval_id=?`, approvalID).Scan(
		&accountIdentity, &syntheticOnly, &authorization, &executionStatus, &approvalOperationID, &nonceSHA256); err != nil ||
		accountIdentity != syntheticIntegrationAccount || syntheticOnly != 1 || authorization != "approved" || executionStatus != "pending" ||
		approvalOperationID != operationID {
		return SyntheticUnknownDraftFixture{}, ErrDraftNotReady
	}
	nonceDigest := sha256.Sum256([]byte(nonce))
	if hex.EncodeToString(nonceDigest[:]) != nonceSHA256 {
		return SyntheticUnknownDraftFixture{}, ErrApprovalRejected
	}
	if err := seedSyntheticIntegrationDispatchGateFixtures(ctx, ledger.db, operationID); err != nil {
		return SyntheticUnknownDraftFixture{}, err
	}
	creator := &syntheticIntegrationLostResponseCreator{}
	if _, err := ledger.dispatchDraft(ctx, creator, approvalID, nonce, syntheticIntegrationAccount); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		return SyntheticUnknownDraftFixture{}, fmt.Errorf("dispatch fake create with lost response returned %v: %w", err, ErrExecutionReceiptIntegrity)
	}
	if creator.createCalls != 1 || creator.readbackCalls != 0 || creator.invoice.ID == "" {
		return SyntheticUnknownDraftFixture{}, ErrExecutionReceiptIntegrity
	}
	encoded, err := json.Marshal(creator.invoice)
	if err != nil {
		return SyntheticUnknownDraftFixture{}, ErrExecutionReceiptIntegrity
	}
	return SyntheticUnknownDraftFixture{
		OperationID: operationID, ProviderInvoiceJSON: encoded,
		CreateCalls: creator.createCalls, ReadbackCalls: creator.readbackCalls,
	}, nil
}

// NewSyntheticUnknownDraftReconcilerForIntegrationTest validates a retained
// fake invoice fixture and binds it to the single persisted unknown operation.
func NewSyntheticUnknownDraftReconcilerForIntegrationTest(
	ledger *Ledger,
	operationID string,
	providerInvoiceJSON []byte,
) (*SyntheticUnknownDraftReconcilerForIntegrationTest, error) {
	return newSyntheticDraftReconcilerForIntegrationTest(ledger, operationID, providerInvoiceJSON, "unknown")
}

// NewSyntheticVerifiedDraftReplayReconcilerForIntegrationTest binds a read-only
// fake to one already-verified operation so a restart test can prove the
// ledger refuses reconciliation replay before searching or reading the fake.
func NewSyntheticVerifiedDraftReplayReconcilerForIntegrationTest(
	ledger *Ledger,
	operationID string,
	providerInvoiceJSON []byte,
) (*SyntheticUnknownDraftReconcilerForIntegrationTest, error) {
	return newSyntheticDraftReconcilerForIntegrationTest(ledger, operationID, providerInvoiceJSON, "verified")
}

func newSyntheticDraftReconcilerForIntegrationTest(
	ledger *Ledger,
	operationID string,
	providerInvoiceJSON []byte,
	wantStatus string,
) (*SyntheticUnknownDraftReconcilerForIntegrationTest, error) {
	if ledger == nil || ledger.db == nil || ledger.lock == nil || !operationIDPattern.MatchString(operationID) || len(providerInvoiceJSON) == 0 {
		return nil, ErrDraftNotReady
	}
	var invoice paypalInvoice
	if err := json.Unmarshal(providerInvoiceJSON, &invoice); err != nil || !providerIDPattern.MatchString(invoice.ID) ||
		invoice.Status != "DRAFT" || invoice.Detail.InvoiceNumber == "" {
		return nil, ErrDraftNotReady
	}
	var accountIdentity, executionStatus string
	if err := ledger.db.QueryRow(`SELECT account_identity, execution_status FROM operations WHERE operation_id=?`, operationID).
		Scan(&accountIdentity, &executionStatus); err != nil || accountIdentity != syntheticIntegrationAccount || executionStatus != wantStatus {
		return nil, ErrDraftNotReady
	}
	return &SyntheticUnknownDraftReconcilerForIntegrationTest{
		ledger: ledger, operationID: operationID, invoice: invoice,
	}, nil
}

// ReconcileUnknownPayPalDraft implements the product reconciler contract for
// the synthetic test only. It calls only ledger search/readback methods.
func (reconciler *SyntheticUnknownDraftReconcilerForIntegrationTest) ReconcileUnknownPayPalDraft(
	ctx context.Context,
	operationID string,
) (PayPalDraftReconciliationStatus, error) {
	if reconciler == nil || reconciler.ledger == nil || operationID != reconciler.operationID {
		return "", ErrDraftNotReady
	}
	_, err := reconciler.ledger.reconcileUnknownOperation(ctx, reconciler, operationID, syntheticIntegrationAccount)
	switch {
	case err == nil:
		return PayPalDraftReconciliationVerified, nil
	case errors.Is(err, ErrPayPalOutcomeUnknown):
		return PayPalDraftReconciliationUnknown, nil
	case errors.Is(err, ErrPayPalReconciliationReview), errors.Is(err, ErrPayPalReadbackMismatch):
		return PayPalDraftReconciliationReviewNeeded, nil
	default:
		return "", err
	}
}

// ReconciliationCalls reports read-only fake-provider calls made by the
// synthetic recovery harness.
func (reconciler *SyntheticUnknownDraftReconcilerForIntegrationTest) ReconciliationCalls() (search, readback int) {
	if reconciler == nil {
		return 0, 0
	}
	return reconciler.searchCalls, reconciler.readbackCalls
}

func (reconciler *SyntheticUnknownDraftReconcilerForIntegrationTest) searchInvoices(
	_ context.Context,
	criteria paypalInvoiceSearchCriteria,
) (paypalInvoiceSearchResponse, error) {
	reconciler.searchCalls++
	var payload []byte
	var currencyCode string
	var currencyExponent int
	var totalMinor int64
	if err := reconciler.ledger.db.QueryRow(`SELECT canonical_payload, currency_code, currency_exponent, total_minor
		FROM operations WHERE operation_id=?`, reconciler.operationID).Scan(
		&payload, &currencyCode, &currencyExponent, &totalMinor); err != nil {
		return paypalInvoiceSearchResponse{}, ErrDraftNotReady
	}
	expected, err := decodePayPalDraftPayload(payload, currencyCode, reconciler.invoice.Detail.InvoiceNumber)
	if err != nil {
		return paypalInvoiceSearchResponse{}, ErrDraftNotReady
	}
	totalAmount, err := formatMinorUnits(totalMinor, uint(currencyExponent))
	if err != nil || criteria.InvoiceNumber != reconciler.invoice.Detail.InvoiceNumber ||
		criteria.RecipientEmail != expected.PrimaryRecipients[0].BillingInfo.EmailAddress ||
		criteria.CurrencyCode != currencyCode || criteria.TotalAmount != totalAmount {
		return paypalInvoiceSearchResponse{}, ErrPayPalReconciliationReview
	}
	switch reconciler.searchOutcome {
	case "no_match":
		return paypalInvoiceSearchResponse{}, nil
	case "wrong_invoice_number":
		return paypalInvoiceSearchResponse{
			TotalItems: 1,
			TotalPages: 1,
			Items: []paypalInvoiceSearchItem{{
				ID: "INV2-SYNTHETIC-WRONG-001", Status: "DRAFT",
				Detail: struct {
					InvoiceNumber string `json:"invoice_number"`
				}{InvoiceNumber: "BHGQ-WRONG-INVOICE"},
			}},
		}, nil
	case "multiple_matches":
		return paypalInvoiceSearchResponse{
			TotalItems: 2,
			TotalPages: 1,
			Items: []paypalInvoiceSearchItem{
				{ID: "INV2-SYNTHETIC-MATCH-001", Status: "DRAFT", Detail: struct {
					InvoiceNumber string `json:"invoice_number"`
				}{InvoiceNumber: reconciler.invoice.Detail.InvoiceNumber}},
				{ID: "INV2-SYNTHETIC-MATCH-002", Status: "DRAFT", Detail: struct {
					InvoiceNumber string `json:"invoice_number"`
				}{InvoiceNumber: reconciler.invoice.Detail.InvoiceNumber}},
			},
		}, nil
	}
	var response paypalInvoiceSearchResponse
	response.TotalItems = 1
	response.TotalPages = 1
	response.Items = []paypalInvoiceSearchItem{{
		ID: reconciler.invoice.ID, Status: reconciler.invoice.Status,
		Detail: struct {
			InvoiceNumber string `json:"invoice_number"`
		}{InvoiceNumber: reconciler.invoice.Detail.InvoiceNumber},
	}}
	return response, nil
}

func (reconciler *SyntheticUnknownDraftReconcilerForIntegrationTest) showInvoice(
	_ context.Context,
	invoiceID string,
) (paypalInvoice, error) {
	reconciler.readbackCalls++
	if invoiceID != reconciler.invoice.ID {
		return paypalInvoice{}, ErrPayPalUnavailable
	}
	return reconciler.invoice, nil
}

// ReserveSyntheticDraftForIntegrationTest records a synthetic review through
// the real ledger method while substituting only the owner-linked Sandbox
// identity. The helper exists solely for the tagged integration test.
func ReserveSyntheticDraftForIntegrationTest(ctx context.Context, ledger *Ledger, request PayPalDraftReservationRequest) (PayPalDraftReservationReceipt, error) {
	if !request.SyntheticOnlyConfirmed {
		return PayPalDraftReservationReceipt{}, ErrPayPalDraftReviewConsentRequired
	}
	return ledger.reserveSyntheticPayPalDraft(ctx, syntheticIntegrationAccount, request)
}

// ApproveSyntheticDraftForIntegrationTest exercises the same durable approval
// transaction used by the product API with a test-only challenge verifier.
// It never seeds dispatch gates, calls a provider, or qualifies owner presence.
func ApproveSyntheticDraftForIntegrationTest(ctx context.Context, ledger *Ledger, operationID string, proof authority.VerifiedOwnerAction) (PayPalDraftApprovalReceipt, error) {
	receipt, _, err := ApproveSyntheticDraftForIntegrationTestWithNonce(ctx, ledger, operationID, proof)
	return receipt, err
}

// ApproveSyntheticDraftForIntegrationTestWithNonce exposes the one-use nonce
// only to the tagged fake-provider harness so it can exercise this same API
// approval through dispatch. Product responses never include the nonce.
func ApproveSyntheticDraftForIntegrationTestWithNonce(ctx context.Context, ledger *Ledger, operationID string, proof authority.VerifiedOwnerAction) (PayPalDraftApprovalReceipt, string, error) {
	if ledger == nil || ledger.db == nil || ledger.lock == nil || !operationIDPattern.MatchString(operationID) {
		return PayPalDraftApprovalReceipt{}, "", ErrDraftNotReady
	}
	review, err := ledger.LoadSyntheticPayPalDraftReview(ctx, operationID)
	if err != nil || review.AuthorizationStatus != "pending" || review.ExecutionStatus != "draft" || !review.SyntheticOnlyConfirmed {
		return PayPalDraftApprovalReceipt{}, "", ErrDraftNotReady
	}
	action, err := review.OwnerAction()
	if err != nil || !proof.Matches(action) {
		return PayPalDraftApprovalReceipt{}, "", ErrApprovalRejected
	}
	approval, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, operationID, time.Now().UTC().Add(15*time.Minute), proof, syntheticIntegrationApprovalBindingValidator)
	if err != nil {
		return PayPalDraftApprovalReceipt{}, "", err
	}
	receipt := PayPalDraftApprovalReceipt{
		OperationID: operationID, ApprovalID: approval.ApprovalID, Authorization: "approved", Execution: "pending",
		CreatedAt: approval.CreatedAt, ExpiresAt: approval.ExpiresAt, ProviderContacted: false,
		DispatchReadiness: ReadDispatchReadiness(),
	}
	return receipt, approval.Nonce, nil
}

// CompleteSyntheticDraftForIntegrationTest uses the real ledger approval,
// one-use dispatch, fake provider, readback, and receipt implementation. Its
// synthetic gate rows are isolated fixture evidence, not gate qualifications.
func CompleteSyntheticDraftForIntegrationTest(ctx context.Context, ledger *Ledger, operationID string, confirmSyntheticOnly bool) (SyntheticIntegrationResult, error) {
	if ledger == nil || ledger.db == nil || ledger.lock == nil || !confirmSyntheticOnly || !operationIDPattern.MatchString(operationID) {
		return SyntheticIntegrationResult{}, ErrDraftNotReady
	}
	var accountIdentity string
	var syntheticOnly int
	if err := ledger.db.QueryRowContext(ctx, `SELECT account_identity, synthetic_only_confirmed FROM operations WHERE operation_id=?`, operationID).
		Scan(&accountIdentity, &syntheticOnly); err != nil || accountIdentity != syntheticIntegrationAccount || syntheticOnly != 1 {
		return SyntheticIntegrationResult{}, ErrDraftNotReady
	}

	proof, err := syntheticIntegrationOwnerProof(ctx, ledger, operationID)
	if err != nil {
		return SyntheticIntegrationResult{}, err
	}
	approval, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, operationID, time.Now().UTC().Add(5*time.Minute), proof, syntheticIntegrationApprovalBindingValidator)
	if err != nil {
		return SyntheticIntegrationResult{}, err
	}
	return completeSyntheticDraftWithApprovalForIntegrationTest(ctx, ledger, operationID, approval.ApprovalID, approval.Nonce)
}

// CompleteApprovedSyntheticDraftForIntegrationTest dispatches only the exact
// operation approval supplied by the tagged API test. It cannot mint or
// replace an owner proof and cannot be linked into a product binary.
func CompleteApprovedSyntheticDraftForIntegrationTest(ctx context.Context, ledger *Ledger, operationID, approvalID, nonce string, confirmSyntheticOnly bool) (SyntheticIntegrationResult, error) {
	if ledger == nil || ledger.db == nil || ledger.lock == nil || !confirmSyntheticOnly ||
		!operationIDPattern.MatchString(operationID) || approvalID == "" || nonce == "" {
		return SyntheticIntegrationResult{}, ErrDraftNotReady
	}
	var accountIdentity, authorization, executionStatus, approvalOperationID, nonceSHA256 string
	var syntheticOnly int
	if err := ledger.db.QueryRowContext(ctx, `SELECT operation.account_identity, operation.synthetic_only_confirmed,
		operation.authorization_status, operation.execution_status, approval.operation_id, approval.nonce_sha256
		FROM approvals AS approval JOIN operations AS operation ON operation.operation_id=approval.operation_id
		WHERE approval.approval_id=?`, approvalID).Scan(
		&accountIdentity, &syntheticOnly, &authorization, &executionStatus, &approvalOperationID, &nonceSHA256); err != nil ||
		accountIdentity != syntheticIntegrationAccount || syntheticOnly != 1 || authorization != "approved" || executionStatus != "pending" ||
		approvalOperationID != operationID {
		return SyntheticIntegrationResult{}, ErrDraftNotReady
	}
	nonceDigest := sha256.Sum256([]byte(nonce))
	if hex.EncodeToString(nonceDigest[:]) != nonceSHA256 {
		return SyntheticIntegrationResult{}, ErrApprovalRejected
	}
	return completeSyntheticDraftWithApprovalForIntegrationTest(ctx, ledger, operationID, approvalID, nonce)
}

// AttemptApprovedSyntheticDraftWithCountedFakeAdapterForIntegrationTest calls
// the real durable dispatch boundary with the tagged local fake adapter and
// returns adapter call counts. It is used to prove a stale approval is refused
// before the adapter is called; it cannot contact PayPal or enter a product
// binary.
func AttemptApprovedSyntheticDraftWithCountedFakeAdapterForIntegrationTest(
	ctx context.Context,
	ledger *Ledger,
	operationID string,
	approvalID string,
	nonce string,
	confirmSyntheticOnly bool,
) (createCalls, readbackCalls int, err error) {
	if ledger == nil || ledger.db == nil || ledger.lock == nil || !confirmSyntheticOnly ||
		!operationIDPattern.MatchString(operationID) || approvalID == "" || nonce == "" {
		return 0, 0, ErrDraftNotReady
	}
	if err := seedSyntheticIntegrationDispatchGateFixtures(ctx, ledger.db, operationID); err != nil {
		return 0, 0, err
	}
	creator := &syntheticIntegrationDraftCreator{}
	_, err = ledger.dispatchDraft(ctx, creator, approvalID, nonce, syntheticIntegrationAccount)
	return creator.createCalls, creator.readbackCalls, err
}

func completeSyntheticDraftWithApprovalForIntegrationTest(ctx context.Context, ledger *Ledger, operationID, approvalID, nonce string) (SyntheticIntegrationResult, error) {
	if err := seedSyntheticIntegrationDispatchGateFixtures(ctx, ledger.db, operationID); err != nil {
		return SyntheticIntegrationResult{}, err
	}
	creator := &syntheticIntegrationDraftCreator{}
	invoice, err := ledger.dispatchDraft(ctx, creator, approvalID, nonce, syntheticIntegrationAccount)
	if err != nil {
		return SyntheticIntegrationResult{}, err
	}
	activity, err := ledger.ListOperationActivity(ctx, OperationActivityLimit)
	if err != nil {
		return SyntheticIntegrationResult{}, err
	}
	var operationActivity OperationActivity
	for _, item := range activity {
		if item.OperationID == operationID {
			operationActivity = item
			break
		}
	}
	if operationActivity.OperationID == "" || operationActivity.ExecutionStatus != "verified" || operationActivity.ReceiptID == "" {
		return SyntheticIntegrationResult{}, ErrExecutionReceiptIntegrity
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified {
		return SyntheticIntegrationResult{}, ErrExecutionReceiptIntegrity
	}
	return SyntheticIntegrationResult{
		OperationID: operationID, PayloadSHA256: operationActivity.PayloadSHA256,
		ProviderInvoiceID: invoice.ID, ProviderStatus: invoice.Status,
		CreateCalls: creator.createCalls, ReadbackCalls: creator.readbackCalls,
		Activity: operationActivity, ReceiptVerification: verification, TestOnly: true,
	}, nil
}

func syntheticIntegrationOwnerProof(ctx context.Context, ledger *Ledger, operationID string) (authority.VerifiedOwnerAction, error) {
	tx, err := ledger.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return authority.VerifiedOwnerAction{}, ErrLedgerUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	op, err := loadOperation(ctx, tx, operationID)
	if err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	bindings, err := loadCurrentEvidence(ctx, tx, operationID)
	if err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	evidenceSHA, err := hashEvidenceBindings(bindings)
	if err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	if err := tx.Commit(); err != nil {
		return authority.VerifiedOwnerAction{}, ErrLedgerUnavailable
	}
	action := authority.OwnerAction{
		ActionID: "paypal-draft-approval:" + op.operationID, Operation: op.operationType,
		AccountIdentity: payPalOperationAccountReference(op.accountIdentity), PayloadSHA256: op.payloadSHA256,
		EvidenceSHA256: evidenceSHA, PolicyID: op.policyID, PolicyVersion: op.policyVersion,
	}
	store := authority.NewOwnerChallengeStore()
	challenge, err := store.Issue(action, 2*time.Minute)
	if err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	return store.VerifyAndConsume(ctx, challenge.ID, action, []byte("synthetic-integration-owner-assertion"), syntheticIntegrationOwnerAssertionVerifier{})
}

func syntheticIntegrationApprovalBindingValidator(ctx context.Context, tx *sql.Tx, operation storedOperation) error {
	if tx == nil || operation.operationType != "invoice.draft.create" || operation.environment != "sandbox" ||
		operation.accountIdentity != syntheticIntegrationAccount {
		return ErrApprovalRejected
	}
	var syntheticOnly int
	if err := tx.QueryRowContext(ctx, `SELECT synthetic_only_confirmed FROM operations WHERE operation_id=?`, operation.operationID).Scan(&syntheticOnly); err != nil || syntheticOnly != 1 {
		return ErrApprovalRejected
	}
	return nil
}

type syntheticIntegrationOwnerAssertionVerifier struct{}

func (syntheticIntegrationOwnerAssertionVerifier) VerifyOwnerAssertion(_ context.Context, challenge string, assertion []byte) ([]byte, error) {
	if challenge == "" || string(assertion) != "synthetic-integration-owner-assertion" {
		return nil, ErrApprovalRejected
	}
	return []byte("synthetic-integration-owner-credential"), nil
}

// VerifySyntheticDraftEvidenceAfterRestartForIntegrationTest rechecks the
// persisted source, assertion, exact span, and synthetic-operation binding
// after reopening the ledger. It is intentionally unavailable in normal builds.
func VerifySyntheticDraftEvidenceAfterRestartForIntegrationTest(ctx context.Context, ledger *Ledger, operationID string) ([]PayPalDraftReviewEvidence, error) {
	if ledger == nil || ledger.db == nil || ledger.lock == nil || !operationIDPattern.MatchString(operationID) {
		return nil, ErrDraftNotReady
	}
	tx, err := ledger.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, ErrLedgerUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return nil, ErrExecutionReceiptIntegrity
	}
	op, err := loadOperation(ctx, tx, operationID)
	if err != nil || op.operationType != "invoice.draft.create" || op.environment != "sandbox" ||
		op.authorization != "consumed" || op.execution != "verified" || !verifyDraftReviewPayload(op.payload, op.payloadSHA256) {
		return nil, ErrDraftNotReady
	}
	var syntheticOnly int
	if err := tx.QueryRowContext(ctx, `SELECT synthetic_only_confirmed FROM operations WHERE operation_id=?`, operationID).Scan(&syntheticOnly); err != nil || syntheticOnly != 1 {
		return nil, ErrDraftNotReady
	}
	if err := requireSyntheticDraftReservationAttestation(ctx, tx, operationID, op.payload); err != nil {
		return nil, err
	}
	bindings, err := loadCurrentEvidence(ctx, tx, operationID)
	if err != nil {
		return nil, err
	}
	evidence, err := loadDraftReviewEvidence(ctx, tx, operationID)
	if err != nil || len(evidence) != len(bindings) {
		return nil, ErrExecutionReceiptIntegrity
	}
	for index, item := range evidence {
		binding := bindings[index]
		if item.AssertionID != binding.AssertionID || item.Version != binding.Version ||
			item.ProjectID != binding.ProjectID || item.AgreementID != binding.AgreementID ||
			item.SourceID != binding.SourceID || item.SourceSHA256 != binding.SourceSHA ||
			item.SpanStart < 0 || item.SpanEnd <= item.SpanStart || item.Quote == "" {
			return nil, ErrExecutionReceiptIntegrity
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, ErrLedgerUnavailable
	}
	return evidence, nil
}

type syntheticIntegrationDraftCreator struct {
	createCalls   int
	readbackCalls int
	invoice       paypalInvoice
}

func (*syntheticIntegrationDraftCreator) checkDraftQualificationEvidence(_ context.Context, accountReference, operationID, payloadSHA256 string) error {
	if accountReference != payPalOperationAccountReference(syntheticIntegrationAccount) {
		return ErrDraftNotReady
	}
	if !operationIDPattern.MatchString(operationID) || !isSHA256Hex(payloadSHA256) {
		return ErrDraftNotReady
	}
	return nil
}

type syntheticIntegrationLostResponseCreator struct {
	base          syntheticIntegrationDraftCreator
	createCalls   int
	readbackCalls int
	invoice       paypalInvoice
}

func (creator *syntheticIntegrationLostResponseCreator) createDraftPayload(
	ctx context.Context,
	dispatch frozenDraftDispatch,
) (paypalInvoice, error) {
	creator.createCalls++
	if creator.createCalls != 1 {
		return paypalInvoice{}, ErrPayPalOutcomeUnknown
	}
	invoice, err := creator.base.createDraftPayload(ctx, dispatch)
	if err != nil {
		return paypalInvoice{}, err
	}
	creator.invoice = invoice
	// The fake provider accepted the draft, but the caller lost its response.
	return paypalInvoice{}, ErrPayPalOutcomeUnknown
}

func (creator *syntheticIntegrationLostResponseCreator) showInvoice(
	_ context.Context,
	_ string,
) (paypalInvoice, error) {
	creator.readbackCalls++
	return paypalInvoice{}, ErrPayPalUnavailable
}

func (creator *syntheticIntegrationDraftCreator) createDraftPayload(_ context.Context, dispatch frozenDraftDispatch) (paypalInvoice, error) {
	creator.createCalls++
	if creator.createCalls != 1 || !operationIDPattern.MatchString(dispatch.OperationID) {
		return paypalInvoice{}, errors.New("synthetic provider received an invalid or repeated operation")
	}
	digest := sha256.Sum256(dispatch.Payload)
	if hex.EncodeToString(digest[:]) != dispatch.PayloadSHA256 {
		return paypalInvoice{}, errors.New("synthetic provider payload digest does not match the committed operation")
	}
	var payload paypalDraftPayload
	if err := json.Unmarshal(dispatch.Payload, &payload); err != nil || payload.Detail.InvoiceNumber != dispatch.InvoiceNumber {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	exponent, ok := paypalCurrencyExponent(payload.Detail.CurrencyCode)
	if !ok {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	var totalMinor int64
	for _, item := range payload.Items {
		unitMinor, err := parseFixedMinorUnits(item.UnitAmount.Value, exponent)
		if err != nil {
			return paypalInvoice{}, ErrInvalidPayPalDraft
		}
		quantity, err := strconv.ParseInt(item.Quantity, 10, 64)
		maxInt64 := int64(^uint64(0) >> 1)
		if err != nil || quantity <= 0 || unitMinor > maxInt64/quantity {
			return paypalInvoice{}, ErrInvalidPayPalDraft
		}
		lineTotal := unitMinor * quantity
		if lineTotal > maxInt64-totalMinor {
			return paypalInvoice{}, ErrInvalidPayPalDraft
		}
		totalMinor += lineTotal
	}
	total, err := formatMinorUnits(totalMinor, exponent)
	if err != nil {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	amount, err := json.Marshal(paypalMoney{CurrencyCode: payload.Detail.CurrencyCode, Value: total})
	if err != nil {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	var response map[string]json.RawMessage
	if err := json.Unmarshal(dispatch.Payload, &response); err != nil {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	if response == nil || dispatch.ProviderRequestID != dispatch.OperationID ||
		dispatch.InvoiceNumber != "BHG-"+strings.TrimPrefix(dispatch.OperationID, "op_")[:20] {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	response["id"], err = json.Marshal("INV2-BHG-SYNTHETIC-001")
	if err != nil {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	response["status"], err = json.Marshal("DRAFT")
	if err != nil {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	response["amount"] = amount
	encoded, err := json.Marshal(response)
	if err != nil || json.Unmarshal(encoded, &creator.invoice) != nil {
		return paypalInvoice{}, ErrInvalidPayPalDraft
	}
	return creator.invoice, nil
}

func (creator *syntheticIntegrationDraftCreator) showInvoice(_ context.Context, invoiceID string) (paypalInvoice, error) {
	creator.readbackCalls++
	if creator.readbackCalls != 1 || invoiceID == "" || creator.invoice.ID != invoiceID || strings.TrimSpace(creator.invoice.Status) != "DRAFT" {
		return paypalInvoice{}, ErrPayPalUnavailable
	}
	return creator.invoice, nil
}
