package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

const (
	p0PayPalDraftReviewPolicyID      = "p0_paypal_invoice_draft"
	p0PayPalDraftReviewPolicyVersion = 1
)

var (
	ErrPayPalDraftReviewConsentRequired    = errors.New("explicit synthetic-only review consent is required")
	ErrPayPalDraftReviewCapabilityRequired = errors.New("active local invoice-draft capability and linked Sandbox identity are required")
	ErrPayPalDraftReviewAccountSelection   = fmt.Errorf("%w: selected Sandbox account reference is missing or has changed", ErrPayPalDraftReviewCapabilityRequired)
	ErrPayPalDraftReviewEvidenceChanged    = fmt.Errorf("%w: exact source and assertion evidence changed since preview", ErrDraftNotReady)
	ErrPayPalDraftReviewPayloadChanged     = errors.New("draft payload changed since preview")
)

// PayPalDraftEvidenceVersion binds one current synthetic assertion version to
// a durable draft review record.
type PayPalDraftEvidenceVersion struct {
	AssertionID string `json:"assertion_id"`
	Version     int    `json:"version"`
}

// PayPalDraftReservationRequest freezes a previously previewed payload for
// local review. It does not create an approval or contact PayPal.
type PayPalDraftReservationRequest struct {
	Input                    PayPalDraftPreviewInput
	Evidence                 []PayPalDraftEvidenceVersion
	ExpectedPayloadSHA256    string
	ExpectedAccountReference string
	ExpectedEvidenceSHA256   string
	SyntheticOnlyConfirmed   bool
}

// PayPalDraftReservationReceipt contains only the local reservation outcome.
type PayPalDraftReservationReceipt struct {
	OperationID            string    `json:"operation_id"`
	InvoiceNumber          string    `json:"invoice_number"`
	AccountReference       string    `json:"account_reference"`
	PayloadSHA256          string    `json:"payload_sha256"`
	EvidenceSHA256         string    `json:"evidence_sha256"`
	PolicyID               string    `json:"policy_id"`
	PolicyVersion          int       `json:"policy_version"`
	AuthorizationStatus    string    `json:"authorization_status"`
	ExecutionStatus        string    `json:"execution_status"`
	SyntheticOnlyConfirmed bool      `json:"synthetic_only_confirmed"`
	ReservedAt             time.Time `json:"reserved_at"`
	ApprovalCreated        bool      `json:"approval_created"`
	ProviderContacted      bool      `json:"provider_contacted"`
}

// PayPalDraftApprovalReceipt reports that a fresh, exact owner action was
// durably recorded. It does not claim dispatch readiness or provider contact.
type PayPalDraftApprovalReceipt struct {
	OperationID       string            `json:"operation_id"`
	ApprovalID        string            `json:"approval_id"`
	AccountReference  string            `json:"account_reference"`
	Authorization     string            `json:"authorization_status"`
	Execution         string            `json:"execution_status"`
	CreatedAt         time.Time         `json:"created_at"`
	ExpiresAt         time.Time         `json:"expires_at"`
	ProviderContacted bool              `json:"provider_contacted"`
	DispatchReadiness DispatchReadiness `json:"dispatch_readiness"`
}

// PayPalDraftCreateReceipt reports one execution-owned, exact-readback-verified
// Sandbox DRAFT. It contains no approval nonce or provider credentials.
type PayPalDraftCreateReceipt struct {
	OperationID       string    `json:"operation_id"`
	ApprovalID        string    `json:"approval_id"`
	AccountReference  string    `json:"account_reference"`
	ProviderInvoiceID string    `json:"provider_invoice_id"`
	InvoiceNumber     string    `json:"invoice_number"`
	ProviderStatus    string    `json:"provider_status"`
	PayloadSHA256     string    `json:"payload_sha256"`
	ReadbackVerified  bool      `json:"readback_verified"`
	ProviderContacted bool      `json:"provider_contacted"`
	CompletedAt       time.Time `json:"completed_at"`
}

// PayPalDraftReviewEvidence shows the exact assertion and source span frozen
// into a synthetic local draft operation.
type PayPalDraftReviewEvidence struct {
	AssertionID  string `json:"assertion_id"`
	Version      int    `json:"version"`
	ProjectID    string `json:"project_id"`
	AgreementID  string `json:"agreement_id"`
	Predicate    string `json:"predicate"`
	Value        string `json:"value"`
	ValidFrom    string `json:"valid_from,omitempty"`
	ValidUntil   string `json:"valid_until,omitempty"`
	SourceID     string `json:"source_id"`
	SourceSHA256 string `json:"source_sha256"`
	SpanStart    int    `json:"span_start_byte"`
	SpanEnd      int    `json:"span_end_byte"`
	Quote        string `json:"quote"`
}

// PayPalDraftReview is a read-only view of a reserved synthetic draft. The
// raw payload and quotes are returned only after an explicit local review
// request, and no approval or provider action is created.
type PayPalDraftReview struct {
	OperationID            string                      `json:"operation_id"`
	OperationType          string                      `json:"operation_type"`
	Environment            string                      `json:"environment"`
	AccountReference       string                      `json:"account_reference"`
	PayloadSHA256          string                      `json:"payload_sha256"`
	Payload                json.RawMessage             `json:"payload"`
	EvidenceSHA256         string                      `json:"evidence_sha256"`
	Evidence               []PayPalDraftReviewEvidence `json:"evidence"`
	PolicyID               string                      `json:"policy_id"`
	PolicyVersion          int                         `json:"policy_version"`
	AuthorizationStatus    string                      `json:"authorization_status"`
	ExecutionStatus        string                      `json:"execution_status"`
	SyntheticOnlyConfirmed bool                        `json:"synthetic_only_confirmed"`
	CreatedAt              string                      `json:"created_at"`
	ApprovalStatus         string                      `json:"approval_status"`
	ApprovalExpiresAt      string                      `json:"approval_expires_at,omitempty"`
	CanApprove             bool                        `json:"can_approve"`
	ApprovalBlockers       []string                    `json:"approval_blockers"`
	DispatchReadiness      DispatchReadiness           `json:"dispatch_readiness"`
	ProviderWritesEnabled  bool                        `json:"provider_writes_enabled"`
	ReadOnly               bool                        `json:"read_only"`
	accountIdentity        string
}

// OwnerAction binds a fresh authenticator challenge to this exact saved draft
// and its current evidence versions. Account identity is intentionally kept
// out of the JSON review response.
func (review PayPalDraftReview) OwnerAction() (authority.OwnerAction, error) {
	if !operationIDPattern.MatchString(review.OperationID) || review.OperationType != "invoice.draft.create" ||
		review.Environment != "sandbox" || review.accountIdentity == "" || !isPayPalAccountReference(review.AccountReference) ||
		!isSHA256Hex(review.PayloadSHA256) || !isSHA256Hex(review.EvidenceSHA256) ||
		review.PolicyID == "" || review.PolicyVersion <= 0 {
		return authority.OwnerAction{}, ErrDraftNotReady
	}
	return authority.OwnerAction{
		ActionID: "paypal-draft-approval:" + review.OperationID, Operation: review.OperationType,
		AccountIdentity: review.AccountReference, PayloadSHA256: review.PayloadSHA256,
		EvidenceSHA256: review.EvidenceSHA256, PolicyID: review.PolicyID, PolicyVersion: review.PolicyVersion,
	}, nil
}

// PayPalVerifiedResultReview is an explicit, read-only historical view of a
// completed synthetic draft. It is separate from the pending-draft review so
// opening a result can never be confused with approval or dispatch.
type PayPalVerifiedResultReview struct {
	OperationID            string                      `json:"operation_id"`
	OperationType          string                      `json:"operation_type"`
	Environment            string                      `json:"environment"`
	AccountReference       string                      `json:"account_reference"`
	PayloadSHA256          string                      `json:"payload_sha256"`
	Payload                json.RawMessage             `json:"payload"`
	EvidenceSHA256         string                      `json:"evidence_sha256"`
	Evidence               []PayPalDraftReviewEvidence `json:"evidence"`
	AuthorizationStatus    string                      `json:"authorization_status"`
	ExecutionStatus        string                      `json:"execution_status"`
	SyntheticOnlyConfirmed bool                        `json:"synthetic_only_confirmed"`
	ReceiptID              string                      `json:"receipt_id"`
	ReceiptSHA256          string                      `json:"receipt_sha256"`
	ReceiptCreatedAt       string                      `json:"receipt_created_at"`
	ReceiptChainVerified   bool                        `json:"receipt_chain_verified"`
	ProviderWritesEnabled  bool                        `json:"provider_writes_enabled"`
	HistoricalSnapshot     bool                        `json:"historical_snapshot"`
	ReadOnly               bool                        `json:"read_only"`
}

// reserveSyntheticPayPalDraft is kept private so callers cannot bypass the
// linked-account and capability checks in PayPalSandboxIdentityLinker.
func (l *Ledger) reserveSyntheticPayPalDraft(ctx context.Context, accountIdentity string, request PayPalDraftReservationRequest) (PayPalDraftReservationReceipt, error) {
	if !request.SyntheticOnlyConfirmed {
		return PayPalDraftReservationReceipt{}, ErrPayPalDraftReviewConsentRequired
	}
	if l == nil || l.db == nil || l.lock == nil {
		return PayPalDraftReservationReceipt{}, ErrLedgerUnavailable
	}
	if !operationIDPattern.MatchString(request.Input.OperationID) || len(request.Evidence) == 0 || len(request.Evidence) > 32 || !isSHA256(request.ExpectedPayloadSHA256) {
		return PayPalDraftReservationReceipt{}, ErrInvalidPayPalDraft
	}
	preview, err := BuildPayPalDraftPreview(request.Input)
	if err != nil {
		return PayPalDraftReservationReceipt{}, err
	}
	if preview.PayloadSHA256 != strings.ToLower(request.ExpectedPayloadSHA256) {
		return PayPalDraftReservationReceipt{}, ErrPayPalDraftReviewPayloadChanged
	}
	draft, err := paypalDraftInputFromPreview(request.Input)
	if err != nil {
		return PayPalDraftReservationReceipt{}, err
	}
	evidence := make([]assertionVersion, 0, len(request.Evidence))
	for _, item := range request.Evidence {
		evidence = append(evidence, assertionVersion{AssertionID: item.AssertionID, Version: item.Version})
	}
	reserved, err := l.reserveDraft(ctx, draftReservation{
		Input: draft, AccountIdentity: accountIdentity, PolicyID: p0PayPalDraftReviewPolicyID,
		PolicyVersion: p0PayPalDraftReviewPolicyVersion, Evidence: evidence,
		ExpectedEvidenceSHA256: request.ExpectedEvidenceSHA256, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		return PayPalDraftReservationReceipt{}, err
	}
	var reservedAt string
	if err := l.db.QueryRowContext(ctx, `SELECT created_at FROM operations WHERE operation_id=?`, reserved.OperationID).Scan(&reservedAt); err != nil {
		return PayPalDraftReservationReceipt{}, fmt.Errorf("read reserved draft timestamp: %w", err)
	}
	parsedReservedAt, err := time.Parse(time.RFC3339Nano, reservedAt)
	if err != nil {
		return PayPalDraftReservationReceipt{}, ErrExecutionReceiptIntegrity
	}
	return PayPalDraftReservationReceipt{
		OperationID: reserved.OperationID, InvoiceNumber: reserved.InvoiceNumber,
		AccountReference: payPalOperationAccountReference(reserved.AccountIdentity), PayloadSHA256: reserved.PayloadSHA256,
		EvidenceSHA256: reserved.EvidenceSHA256, PolicyID: reserved.PolicyID, PolicyVersion: reserved.PolicyVersion,
		AuthorizationStatus: "pending", ExecutionStatus: "draft", SyntheticOnlyConfirmed: true,
		ReservedAt: parsedReservedAt, ApprovalCreated: false, ProviderContacted: false,
	}, nil
}

// PreviewSyntheticPayPalDraft binds a transient preview to the current linked
// Sandbox account and active local draft capability without contacting PayPal.
func (linker *PayPalSandboxIdentityLinker) PreviewSyntheticPayPalDraft(ctx context.Context, input PayPalDraftPreviewInput) (PayPalDraftPreview, error) {
	accountIdentity, err := linker.currentDraftReviewAccount(ctx)
	if err != nil {
		return PayPalDraftPreview{}, err
	}
	preview, err := BuildPayPalDraftPreview(input)
	if err != nil {
		return PayPalDraftPreview{}, err
	}
	preview.AccountReference = payPalOperationAccountReference(accountIdentity)
	if !isPayPalAccountReference(preview.AccountReference) {
		return PayPalDraftPreview{}, ErrPayPalDraftReviewCapabilityRequired
	}
	return preview, nil
}

func (linker *PayPalSandboxIdentityLinker) currentDraftReviewAccount(ctx context.Context) (string, error) {
	if linker == nil || linker.Ledger == nil {
		return "", ErrLedgerUnavailable
	}
	client, _, err := linker.clientFromEnvironment()
	if err != nil {
		return "", err
	}
	credentialFingerprint := client.credentialFingerprintValue()
	identity, err := linker.Ledger.latestPayPalSandboxAccountIdentity(ctx, credentialFingerprint)
	if err != nil || !identity.VerifiedAccount {
		return "", ErrPayPalDraftReviewCapabilityRequired
	}
	capability, err := linker.Ledger.currentPayPalDraftCapability(ctx, credentialFingerprint, identity)
	if err != nil {
		return "", err
	}
	if !capability.Active {
		return "", ErrPayPalDraftReviewCapabilityRequired
	}
	accountIdentity := payPalOperationAccountIdentity(identity.accountFingerprintSHA256)
	if accountIdentity == "" {
		return "", ErrPayPalDraftReviewCapabilityRequired
	}
	return accountIdentity, nil
}

func paypalDraftInputFromPreview(input PayPalDraftPreviewInput) (paypalDraftInput, error) {
	if !operationIDPattern.MatchString(input.OperationID) {
		return paypalDraftInput{}, ErrInvalidPayPalDraft
	}
	exponent, ok := paypalCurrencyExponent(input.CurrencyCode)
	if !ok {
		return paypalDraftInput{}, ErrInvalidPayPalDraft
	}
	items := make([]paypalDraftItem, 0, len(input.Items))
	for _, item := range input.Items {
		amount, err := parsePayPalAmount(item.UnitAmount, exponent)
		if err != nil {
			return paypalDraftInput{}, ErrInvalidPayPalDraft
		}
		items = append(items, paypalDraftItem{Name: item.Name, Description: item.Description, Quantity: item.Quantity, UnitAmountMinor: amount})
	}
	return paypalDraftInput{
		OperationID: input.OperationID, InvoiceDate: input.InvoiceDate, CurrencyCode: input.CurrencyCode,
		InvoicerGivenName: input.InvoicerGivenName, InvoicerSurname: input.InvoicerSurname,
		InvoicerBusinessName: input.InvoicerBusinessName, InvoicerEmail: input.InvoicerEmail,
		RecipientGivenName: input.RecipientGivenName, RecipientSurname: input.RecipientSurname,
		RecipientEmail: input.RecipientEmail, Memo: input.Memo, Items: items,
	}, nil
}

// ReserveSyntheticPayPalDraft resolves the account binding from the latest
// owner-consented Sandbox identity and requires the active local capability.
// It only writes the local ledger; provider permission and all other dispatch
// gates remain independent.
func (linker *PayPalSandboxIdentityLinker) ReserveSyntheticPayPalDraft(ctx context.Context, request PayPalDraftReservationRequest) (PayPalDraftReservationReceipt, error) {
	if !request.SyntheticOnlyConfirmed {
		return PayPalDraftReservationReceipt{}, ErrPayPalDraftReviewConsentRequired
	}
	accountIdentity, err := linker.currentDraftReviewAccount(ctx)
	if err != nil {
		return PayPalDraftReservationReceipt{}, err
	}
	if !isPayPalAccountReference(request.ExpectedAccountReference) ||
		request.ExpectedAccountReference != payPalOperationAccountReference(accountIdentity) {
		return PayPalDraftReservationReceipt{}, ErrPayPalDraftReviewAccountSelection
	}
	return linker.Ledger.reserveSyntheticPayPalDraft(ctx, accountIdentity, request)
}

// LoadSyntheticPayPalDraftReview returns the exact frozen payload and source
// bindings for one pending, unapproved synthetic draft. It never calls a
// provider and refuses ledger quarantine or invalid evidence history.
func (l *Ledger) LoadSyntheticPayPalDraftReview(ctx context.Context, operationID string) (PayPalDraftReview, error) {
	if l == nil || l.db == nil || !operationIDPattern.MatchString(operationID) {
		return PayPalDraftReview{}, ErrLedgerUnavailable
	}
	if err := requireAvailableLedger(ctx, l); err != nil {
		return PayPalDraftReview{}, err
	}
	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return PayPalDraftReview{}, fmt.Errorf("begin local draft review: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := verifyExecutionReceiptChainTx(ctx, tx); err != nil {
		return PayPalDraftReview{}, fmt.Errorf("verify receipt and owner-approval history before draft review: %w", err)
	}
	op, err := loadOperation(ctx, tx, operationID)
	if err != nil {
		return PayPalDraftReview{}, ErrDraftNotReady
	}
	if op.authorization == "revoked" && op.execution == "blocked" {
		var staleApprovalInvalidation int
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT 1 FROM history_events AS event
			JOIN approvals AS approval ON approval.approval_id=event.entity_id
			WHERE event.event_kind LIKE 'approval.invalidated_stale_evidence.%' AND approval.operation_id=?
		)`, operationID).Scan(&staleApprovalInvalidation); err != nil {
			return PayPalDraftReview{}, ErrLedgerUnavailable
		}
		if staleApprovalInvalidation != 0 {
			if invoiceDate, ok := invoiceDateFromPayload(op.payload); ok {
				if err := rejectBitemporalDraftConflicts(ctx, tx, operationID, invoiceDate, time.Now().UTC()); errors.Is(err, ErrDraftEvidenceStale) {
					return PayPalDraftReview{}, err
				}
			}
			return PayPalDraftReview{}, staleDraftEvidenceError()
		}
	}
	var syntheticOnly int
	var tombstoned int
	if err := tx.QueryRowContext(ctx, `SELECT synthetic_only_confirmed,
		EXISTS(SELECT 1 FROM tombstones WHERE entity_type='operation' AND entity_id=?)
		FROM operations WHERE operation_id=?`, operationID, operationID).Scan(&syntheticOnly, &tombstoned); err != nil {
		return PayPalDraftReview{}, ErrDraftNotReady
	}
	if syntheticOnly != 1 || tombstoned != 0 || op.operationType != "invoice.draft.create" || op.environment != "sandbox" ||
		op.authorization != "pending" || op.execution != "draft" || !verifyDraftReviewPayload(op.payload, op.payloadSHA256) {
		return PayPalDraftReview{}, ErrDraftNotReady
	}
	if err := requireSyntheticDraftReservationAttestation(ctx, tx, operationID, op.payload); err != nil {
		return PayPalDraftReview{}, err
	}
	bindings, err := loadCurrentEvidence(ctx, tx, operationID)
	if err != nil {
		return PayPalDraftReview{}, ErrDraftNotReady
	}
	invoiceDate, ok := invoiceDateFromPayload(op.payload)
	if !ok || !evidenceCoversInvoiceDate(bindings, invoiceDate) {
		return PayPalDraftReview{}, ErrDraftNotReady
	}
	evidenceSHA256, err := hashEvidenceBindings(bindings)
	if err != nil {
		return PayPalDraftReview{}, ErrDraftNotReady
	}
	if err := rejectConflictedOrSupersededEvidence(ctx, tx, operationID, invoiceDate); err != nil {
		return PayPalDraftReview{}, err
	}
	evidence, err := loadDraftReviewEvidence(ctx, tx, operationID)
	if err != nil || len(evidence) != len(bindings) {
		return PayPalDraftReview{}, ErrDraftNotReady
	}
	if err := tx.Commit(); err != nil {
		return PayPalDraftReview{}, fmt.Errorf("finish local draft review: %w", err)
	}
	readiness := ReadDispatchReadiness()
	blockers := make([]string, 0, len(readiness.Gates)+1)
	for _, gate := range readiness.Gates {
		if gate.Status != "qualified" {
			blockers = append(blockers, gate.Label+": "+gate.Reason)
		}
	}
	if !readiness.TrustedEvaluatorsConnected {
		blockers = append(blockers, "Trusted approval evaluators are disconnected; no durable approval can be created.")
	}
	accountReference := payPalOperationAccountReference(op.accountIdentity)
	if accountReference == "" {
		accountReference = "unavailable"
	}
	return PayPalDraftReview{
		OperationID: op.operationID, OperationType: op.operationType, Environment: op.environment,
		AccountReference: accountReference, PayloadSHA256: op.payloadSHA256, Payload: append(json.RawMessage(nil), op.payload...),
		EvidenceSHA256: evidenceSHA256, Evidence: evidence, PolicyID: op.policyID, PolicyVersion: op.policyVersion,
		AuthorizationStatus: op.authorization, ExecutionStatus: op.execution, SyntheticOnlyConfirmed: true,
		CreatedAt: op.createdAt, ApprovalStatus: "not_created", CanApprove: false, ApprovalBlockers: blockers,
		DispatchReadiness: readiness, ProviderWritesEnabled: false, ReadOnly: true,
		accountIdentity: op.accountIdentity,
	}, nil
}

// LoadSyntheticPayPalVerifiedResultReview returns the frozen synthetic
// payload, its exact source passages, and the local receipt for a completed
// verified operation. The current history chain and retained evidence are
// rechecked before disclosure. It does not approve, retry, reconcile, or call a
// provider.
func (l *Ledger) LoadSyntheticPayPalVerifiedResultReview(ctx context.Context, operationID string) (PayPalVerifiedResultReview, error) {
	if l == nil || l.db == nil || !operationIDPattern.MatchString(operationID) {
		return PayPalVerifiedResultReview{}, ErrLedgerUnavailable
	}
	if err := requireAvailableLedger(ctx, l); err != nil {
		return PayPalVerifiedResultReview{}, err
	}
	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return PayPalVerifiedResultReview{}, fmt.Errorf("begin saved synthetic result review: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	verification, err := verifyExecutionReceiptChainTx(ctx, tx)
	if err != nil {
		return PayPalVerifiedResultReview{}, err
	}
	if !verification.Verified {
		return PayPalVerifiedResultReview{}, ErrExecutionReceiptIntegrity
	}
	op, err := loadOperation(ctx, tx, operationID)
	if err != nil {
		return PayPalVerifiedResultReview{}, ErrDraftNotReady
	}
	var syntheticOnly, tombstoned int
	if err := tx.QueryRowContext(ctx, `SELECT synthetic_only_confirmed,
		EXISTS(SELECT 1 FROM tombstones WHERE entity_type='operation' AND entity_id=?)
		FROM operations WHERE operation_id=?`, operationID, operationID).Scan(&syntheticOnly, &tombstoned); err != nil {
		return PayPalVerifiedResultReview{}, ErrDraftNotReady
	}
	if syntheticOnly != 1 || tombstoned != 0 || op.operationType != "invoice.draft.create" ||
		op.environment != "sandbox" || op.authorization != "consumed" || op.execution != "verified" ||
		!verifyDraftReviewPayload(op.payload, op.payloadSHA256) {
		return PayPalVerifiedResultReview{}, ErrDraftNotReady
	}
	if err := requireSyntheticDraftReservationAttestation(ctx, tx, operationID, op.payload); err != nil {
		return PayPalVerifiedResultReview{}, err
	}

	var attemptCount int
	var attemptID, attemptStatus string
	if err := tx.QueryRowContext(ctx, `SELECT count(*), COALESCE(min(attempt_id), ''), COALESCE(min(status), '')
		FROM execution_attempts AS attempt
		WHERE attempt.operation_id=? AND NOT EXISTS (
			SELECT 1 FROM tombstones WHERE entity_type='attempt' AND entity_id=attempt.attempt_id
		)`, operationID).Scan(&attemptCount, &attemptID, &attemptStatus); err != nil {
		return PayPalVerifiedResultReview{}, ErrLedgerUnavailable
	}
	if attemptCount != 1 || attemptID == "" || attemptStatus != "verified" {
		return PayPalVerifiedResultReview{}, ErrDraftNotReady
	}

	var receiptCount int
	var receiptID, receiptSHA256, receiptCreatedAt string
	if err := tx.QueryRowContext(ctx, `SELECT count(*), COALESCE(min(receipt.receipt_id), ''),
		COALESCE(min(receipt.receipt_sha256), ''), COALESCE(min(receipt.created_at), '')
		FROM receipts AS receipt
		WHERE receipt.attempt_id=? AND NOT EXISTS (
			SELECT 1 FROM tombstones WHERE entity_type='receipt' AND entity_id=receipt.receipt_id
		)`, attemptID).Scan(&receiptCount, &receiptID, &receiptSHA256, &receiptCreatedAt); err != nil {
		return PayPalVerifiedResultReview{}, ErrLedgerUnavailable
	}
	if receiptCount != 1 || receiptID == "" || !isSHA256Hex(receiptSHA256) || receiptCreatedAt == "" {
		return PayPalVerifiedResultReview{}, ErrExecutionReceiptIntegrity
	}

	bindings, err := loadCurrentEvidence(ctx, tx, operationID)
	if err != nil {
		return PayPalVerifiedResultReview{}, fmt.Errorf("verify saved operation evidence: %w", ErrExecutionReceiptIntegrity)
	}
	evidence, err := loadDraftReviewEvidence(ctx, tx, operationID)
	if err != nil || len(evidence) != len(bindings) {
		return PayPalVerifiedResultReview{}, ErrExecutionReceiptIntegrity
	}
	evidenceSHA256, err := hashEvidenceBindings(bindings)
	if err != nil {
		return PayPalVerifiedResultReview{}, ErrExecutionReceiptIntegrity
	}
	if err := tx.Commit(); err != nil {
		return PayPalVerifiedResultReview{}, fmt.Errorf("finish saved synthetic result review: %w", err)
	}

	return PayPalVerifiedResultReview{
		OperationID: op.operationID, OperationType: op.operationType, Environment: op.environment,
		AccountReference: payPalOperationAccountReference(op.accountIdentity),
		PayloadSHA256:    op.payloadSHA256, Payload: append(json.RawMessage(nil), op.payload...),
		EvidenceSHA256: evidenceSHA256, Evidence: evidence,
		AuthorizationStatus: op.authorization, ExecutionStatus: op.execution, SyntheticOnlyConfirmed: true,
		ReceiptID: receiptID, ReceiptSHA256: receiptSHA256, ReceiptCreatedAt: receiptCreatedAt,
		ReceiptChainVerified: true, ProviderWritesEnabled: ReadDispatchReadiness().ProviderWritesEnabled,
		HistoricalSnapshot: true, ReadOnly: true,
	}, nil
}

func loadDraftReviewEvidence(ctx context.Context, tx *sql.Tx, operationID string) ([]PayPalDraftReviewEvidence, error) {
	rows, err := tx.QueryContext(ctx, `SELECT assertion.assertion_id, assertion.version, assertion.project_id, assertion.agreement_id,
		assertion.predicate_key, assertion.value_text, assertion.valid_from, assertion.valid_until, source.source_id,
		source.sha256, span.start_byte, span.end_byte, span.quote_text, source.raw_bytes
		FROM operation_evidence AS operation_evidence
		JOIN assertions AS assertion ON assertion.assertion_id=operation_evidence.assertion_id AND assertion.version=operation_evidence.assertion_version
		JOIN sources AS source ON source.source_id=assertion.source_id
		JOIN source_spans AS span ON span.span_id=assertion.evidence_span_id AND span.source_id=source.source_id
		WHERE operation_evidence.operation_id=? ORDER BY assertion.assertion_id`, operationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	evidence := make([]PayPalDraftReviewEvidence, 0)
	for rows.Next() {
		var item PayPalDraftReviewEvidence
		var rawBytes []byte
		if err := rows.Scan(&item.AssertionID, &item.Version, &item.ProjectID, &item.AgreementID,
			&item.Predicate, &item.Value, &item.ValidFrom, &item.ValidUntil, &item.SourceID,
			&item.SourceSHA256, &item.SpanStart, &item.SpanEnd, &item.Quote, &rawBytes); err != nil {
			return nil, err
		}
		if item.SpanStart < 0 || item.SpanEnd <= item.SpanStart || item.SpanEnd > len(rawBytes) ||
			!verifyDraftReviewPayload(rawBytes, item.SourceSHA256) || string(rawBytes[item.SpanStart:item.SpanEnd]) != item.Quote {
			return nil, ErrExecutionReceiptIntegrity
		}
		evidence = append(evidence, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return evidence, nil
}

func verifyDraftReviewPayload(payload []byte, expectedSHA256 string) bool {
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]) == expectedSHA256
}

func syntheticDraftReservationDetailSHA256(payload []byte) string {
	attestation := []byte("operation.reserved\nsynthetic_only_confirmed=true\n")
	detail := make([]byte, 0, len(attestation)+len(payload))
	detail = append(detail, attestation...)
	detail = append(detail, payload...)
	digest := sha256.Sum256(detail)
	return hex.EncodeToString(digest[:])
}

// syntheticDraftReservationEvidenceDetailSHA256 commits the full ordered
// assertion/version set alongside the existing payload attestation. The
// history event is retained across ledger reopen without another schema row.
func syntheticDraftReservationEvidenceDetailSHA256(payload []byte, evidence []assertionVersion) (string, error) {
	canonicalEvidence, err := json.Marshal(evidence)
	if err != nil {
		return "", err
	}
	evidenceDigest := sha256.Sum256(canonicalEvidence)
	material := "operation.reserved.evidence.v2\n" + syntheticDraftReservationDetailSHA256(payload) + "\n" + hex.EncodeToString(evidenceDigest[:])
	digest := sha256.Sum256([]byte(material))
	return hex.EncodeToString(digest[:]), nil
}

func loadReservedEvidenceVersions(ctx context.Context, tx *sql.Tx, operationID string) ([]assertionVersion, error) {
	rows, err := tx.QueryContext(ctx, `SELECT assertion_id, assertion_version FROM operation_evidence WHERE operation_id=? ORDER BY assertion_id`, operationID)
	if err != nil {
		return nil, ErrLedgerUnavailable
	}
	defer rows.Close()
	evidence := make([]assertionVersion, 0, maxDraftEvidenceReferences)
	for rows.Next() {
		var item assertionVersion
		if err := rows.Scan(&item.AssertionID, &item.Version); err != nil {
			return nil, ErrLedgerUnavailable
		}
		if item.AssertionID == "" || item.Version <= 0 || len(evidence) == maxDraftEvidenceReferences ||
			len(evidence) > 0 && evidence[len(evidence)-1].AssertionID == item.AssertionID {
			return nil, ErrExecutionReceiptIntegrity
		}
		evidence = append(evidence, item)
	}
	if err := rows.Err(); err != nil {
		return nil, ErrLedgerUnavailable
	}
	if len(evidence) == 0 {
		return nil, ErrExecutionReceiptIntegrity
	}
	return evidence, nil
}

func verifySyntheticDraftReservationAttestation(ctx context.Context, tx *sql.Tx, operationID string, payload []byte) error {
	var count int
	var detailSHA256 string
	if err := tx.QueryRowContext(ctx, `SELECT count(*), COALESCE(min(detail_sha256), '') FROM history_events
		WHERE event_kind='operation.reserved' AND entity_id=?`, operationID).Scan(&count, &detailSHA256); err != nil {
		return ErrLedgerUnavailable
	}
	if count != 1 {
		return ErrExecutionReceiptIntegrity
	}
	evidence, err := loadReservedEvidenceVersions(ctx, tx, operationID)
	if err != nil {
		return err
	}
	expectedV2, err := syntheticDraftReservationEvidenceDetailSHA256(payload, evidence)
	if err != nil {
		return ErrExecutionReceiptIntegrity
	}
	if detailSHA256 == expectedV2 {
		return nil
	}
	if detailSHA256 != syntheticDraftReservationDetailSHA256(payload) {
		return ErrExecutionReceiptIntegrity
	}
	// Legacy reservations committed only the payload. Their evidence set can be
	// verified from a retained exact approval; unapproved legacy reservations
	// cannot prove completeness and must be reserved again.
	var approvalCount int
	var approvedEvidenceSHA256 string
	if err := tx.QueryRowContext(ctx, `SELECT count(*), COALESCE(min(evidence_sha256), '') FROM approvals WHERE operation_id=?`, operationID).
		Scan(&approvalCount, &approvedEvidenceSHA256); err != nil {
		return ErrLedgerUnavailable
	}
	if approvalCount != 1 {
		return ErrExecutionReceiptIntegrity
	}
	bindings, err := loadCurrentEvidence(ctx, tx, operationID)
	if err != nil || len(bindings) != len(evidence) {
		return ErrExecutionReceiptIntegrity
	}
	currentEvidenceSHA256, err := hashEvidenceBindings(bindings)
	if err != nil || currentEvidenceSHA256 != approvedEvidenceSHA256 {
		return ErrExecutionReceiptIntegrity
	}
	return nil
}

func requireSyntheticDraftReservationAttestation(ctx context.Context, tx *sql.Tx, operationID string, payload []byte) error {
	var confirmed int
	if err := tx.QueryRowContext(ctx, `SELECT synthetic_only_confirmed FROM operations WHERE operation_id=?`, operationID).Scan(&confirmed); errors.Is(err, sql.ErrNoRows) {
		return ErrDraftNotReady
	} else if err != nil {
		return ErrLedgerUnavailable
	}
	if confirmed != 1 {
		return ErrDraftNotReady
	}
	return verifySyntheticDraftReservationAttestation(ctx, tx, operationID, payload)
}
