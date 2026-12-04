package execution

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

var (
	ErrDraftNotReady                           = errors.New("PayPal draft is not ready for approval or dispatch")
	ErrDraftEvidenceStale                      = errors.New("approved draft evidence is no longer current")
	ErrApprovalRejected                        = errors.New("PayPal draft approval is invalid or expired")
	ErrLedgerUnavailable                       = errors.New("execution ledger is unavailable")
	ErrPayPalOutcomePersistence                = errors.New("PayPal draft outcome could not be durably recorded")
	ErrPayPalQualificationBlockedBeforeAttempt = errors.New("PayPal qualification was blocked before approval and attempt commit")
)

type draftEvidenceStaleError struct {
	reason   string
	conflict *DraftEvidenceConflict
}

func (e *draftEvidenceStaleError) Error() string {
	if e.conflict != nil {
		sources := make([]string, 0, len(e.conflict.Claims))
		seen := make(map[string]struct{}, len(e.conflict.Claims))
		for _, claim := range e.conflict.Claims {
			if _, ok := seen[claim.SourceID]; ok {
				continue
			}
			seen[claim.SourceID] = struct{}{}
			sources = append(sources, claim.SourceID)
		}
		sort.Strings(sources)
		return fmt.Sprintf("%s: %s: unresolved %q conflict for project %q / agreement %q, valid on %s and known at %s; sources: %s",
			ErrDraftNotReady, ErrDraftEvidenceStale, e.conflict.Predicate, e.conflict.ProjectID, e.conflict.AgreementID,
			e.conflict.ValidDate, e.conflict.AsKnownAt.Format(time.RFC3339Nano), strings.Join(sources, ", "))
	}
	return fmt.Sprintf("%s: %s", ErrDraftNotReady, ErrDraftEvidenceStale)
}

func (e *draftEvidenceStaleError) Unwrap() []error {
	return []error{ErrDraftNotReady, ErrDraftEvidenceStale}
}

func staleDraftEvidenceError(reason ...string) error {
	code := "evidence_changed"
	if len(reason) > 0 && reason[0] != "" {
		code = reason[0]
	}
	return &draftEvidenceStaleError{reason: code}
}

func staleDraftEvidenceReason(err error) string {
	var stale *draftEvidenceStaleError
	if errors.As(err, &stale) && stale.reason != "" {
		return stale.reason
	}
	return "evidence_changed"
}

// DraftEvidenceConflict describes the metadata-only assertions that blocked
// one exact operation at its valid-date and as-known-at cutoffs. It deliberately
// excludes filenames, source text, and assertion values.
type DraftEvidenceConflict struct {
	OperationID string                           `json:"operation_id"`
	ProjectID   string                           `json:"project_id"`
	AgreementID string                           `json:"agreement_id"`
	Predicate   string                           `json:"predicate"`
	ValidDate   string                           `json:"valid_date"`
	AsKnownAt   time.Time                        `json:"as_known_at"`
	Claims      []DraftEvidenceConflictReference `json:"claims"`
}

// DraftEvidenceConflictReference identifies a linked assertion and its source
// digest without revealing source content or filenames.
type DraftEvidenceConflictReference struct {
	AssertionID  string `json:"assertion_id"`
	Version      int    `json:"version"`
	SourceID     string `json:"source_id"`
	SourceSHA256 string `json:"source_sha256"`
}

// DraftEvidenceConflictFromError extracts the source-specific, metadata-only
// blocker attached to a bitemporal draft conflict. Other stale-evidence errors
// return false.
func DraftEvidenceConflictFromError(err error) (DraftEvidenceConflict, bool) {
	var stale *draftEvidenceStaleError
	if !errors.As(err, &stale) || stale.conflict == nil {
		return DraftEvidenceConflict{}, false
	}
	conflict := *stale.conflict
	conflict.Claims = append([]DraftEvidenceConflictReference(nil), stale.conflict.Claims...)
	return conflict, true
}

type assertionVersion struct {
	AssertionID string
	Version     int
}

type draftReservation struct {
	Input                  paypalDraftInput
	AccountIdentity        string
	PolicyID               string
	PolicyVersion          int
	Evidence               []assertionVersion
	ExpectedEvidenceSHA256 string
	SyntheticOnlyConfirmed bool
}

type reservedDraft struct {
	OperationID     string
	AccountIdentity string
	Payload         []byte
	PayloadSHA256   string
	EvidenceSHA256  string
	PolicyID        string
	PolicyVersion   int
	InvoiceNumber   string
}

type draftApproval struct {
	ApprovalID string
	Nonce      string
	ExpiresAt  time.Time
	CreatedAt  time.Time
}

type frozenDraftDispatch struct {
	OperationID       string
	AccountReference  string
	ProviderRequestID string
	InvoiceNumber     string
	Payload           []byte
	PayloadSHA256     string
	DecisionID        string
	AttemptID         string
}

type draftCreator interface {
	createDraftPayload(context.Context, frozenDraftDispatch) (paypalInvoice, error)
	showInvoice(context.Context, string) (paypalInvoice, error)
}

type storedOperation struct {
	operationID      string
	operationType    string
	payload          []byte
	payloadSHA256    string
	policyID         string
	policyVersion    int
	environment      string
	accountIdentity  string
	currencyCode     string
	currencyExponent int
	totalMinor       int64
	authorization    string
	execution        string
	createdAt        string
}

type storedApproval struct {
	approvalID              string
	operationID             string
	operationType           string
	environment             string
	accountIdentity         string
	payloadSHA256           string
	evidenceSHA256          string
	policyID                string
	policyVersion           int
	nonceSHA256             string
	expiresAt               string
	approvedAt              string
	ownerActionSHA256       string
	ownerChallengeID        string
	ownerCredentialSHA256   string
	ownerVerifiedAt         string
	ownerChallengeExpiresAt string
	ownerProofSHA256        string
}

// PayPalDraftEvidenceBinding is the exact source and assertion material used
// by the execution ledger's approval digest. A preview may hash the same
// fields before a local reservation, without sending source bytes to PayPal.
type PayPalDraftEvidenceBinding struct {
	AssertionID string `json:"assertion_id"`
	Version     int    `json:"version"`
	ProjectID   string `json:"project_id"`
	AgreementID string `json:"agreement_id"`
	Predicate   string `json:"predicate"`
	Value       string `json:"value"`
	ValidFrom   string `json:"valid_from"`
	ValidUntil  string `json:"valid_until"`
	SourceID    string `json:"source_id"`
	SourceSHA   string `json:"source_sha256"`
}

type evidenceBinding = PayPalDraftEvidenceBinding

const (
	gateAdapterQualified      = "adapter_qualified"
	gateProviderPermission    = "provider_permission"
	gateApproverAuthority     = "approver_authority"
	gateUserCapability        = "user_capability"
	gateExactActionApproved   = "exact_action_approved"
	gateDurableReconciliation = "durable_reconciliation_ready"
)

var requiredDispatchGates = []string{
	gateAdapterQualified,
	gateProviderPermission,
	gateApproverAuthority,
	gateUserCapability,
	gateExactActionApproved,
	gateDurableReconciliation,
}

func (l *Ledger) reserveDraft(ctx context.Context, reservation draftReservation) (reservedDraft, error) {
	if l == nil || l.db == nil || l.lock == nil {
		return reservedDraft{}, ErrLedgerUnavailable
	}
	input := reservation.Input
	if input.OperationID == "" {
		operationID, err := newExecutionID("op")
		if err != nil {
			return reservedDraft{}, ErrLedgerUnavailable
		}
		input.OperationID = operationID
	}
	reservation.Input = input
	reservation.AccountIdentity = strings.TrimSpace(reservation.AccountIdentity)
	reservation.PolicyID = strings.TrimSpace(reservation.PolicyID)
	if !operationIDPattern.MatchString(input.OperationID) || reservation.AccountIdentity == "" || reservation.PolicyID == "" || reservation.PolicyVersion <= 0 || len(reservation.Evidence) == 0 || len(reservation.Evidence) > 32 || !reservation.SyntheticOnlyConfirmed {
		return reservedDraft{}, ErrInvalidPayPalDraft
	}
	if _, ok := paypalCurrencyExponent(input.CurrencyCode); !ok {
		return reservedDraft{}, ErrInvalidPayPalDraft
	}
	payload, invoiceNumber, err := marshalPayPalDraft(input)
	if err != nil {
		return reservedDraft{}, err
	}
	payloadDigest := sha256.Sum256(payload)
	totalMinor, err := draftTotalMinor(input.Items)
	if err != nil {
		return reservedDraft{}, err
	}
	exponent, ok := paypalCurrencyExponent(input.CurrencyCode)
	if !ok {
		return reservedDraft{}, ErrInvalidPayPalDraft
	}
	reservation.Evidence = append([]assertionVersion(nil), reservation.Evidence...)
	sort.Slice(reservation.Evidence, func(i, j int) bool {
		return reservation.Evidence[i].AssertionID < reservation.Evidence[j].AssertionID
	})
	for i, evidence := range reservation.Evidence {
		if evidence.AssertionID == "" || evidence.Version <= 0 || i > 0 && reservation.Evidence[i-1].AssertionID == evidence.AssertionID {
			return reservedDraft{}, ErrDraftNotReady
		}
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return reservedDraft{}, fmt.Errorf("begin draft reservation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireCurrentPolicy(ctx, tx, reservation.PolicyID, reservation.PolicyVersion); err != nil {
		return reservedDraft{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = tx.ExecContext(ctx, `INSERT INTO operations(
		operation_id, operation_type, canonical_payload, payload_sha256, policy_id, policy_version, environment,
		account_identity, currency_code, currency_exponent, total_minor, authorization_status, execution_status, created_at, updated_at,
		synthetic_only_confirmed
	) VALUES (?, 'invoice.draft.create', ?, ?, ?, ?, 'sandbox', ?, ?, ?, ?, 'pending', 'draft', ?, ?, 1)`,
		input.OperationID, payload, hex.EncodeToString(payloadDigest[:]), reservation.PolicyID, reservation.PolicyVersion,
		reservation.AccountIdentity, input.CurrencyCode, exponent, totalMinor, now, now)
	if err != nil {
		return reservedDraft{}, fmt.Errorf("reserve PayPal draft operation: %w", err)
	}
	for _, evidence := range reservation.Evidence {
		if _, err := tx.ExecContext(ctx, `INSERT INTO operation_evidence(operation_id, assertion_id, assertion_version) VALUES (?, ?, ?)`,
			input.OperationID, evidence.AssertionID, evidence.Version); err != nil {
			return reservedDraft{}, fmt.Errorf("bind draft evidence version: %w", ErrDraftNotReady)
		}
	}
	bindings, err := loadCurrentEvidence(ctx, tx, input.OperationID)
	if err != nil {
		return reservedDraft{}, err
	}
	if !evidenceCoversInvoiceDate(bindings, input.InvoiceDate) {
		return reservedDraft{}, ErrDraftNotReady
	}
	evidenceDigest, err := hashEvidenceBindings(bindings)
	if err != nil {
		return reservedDraft{}, ErrDraftNotReady
	}
	if reservation.ExpectedEvidenceSHA256 != "" &&
		(!isSHA256Hex(reservation.ExpectedEvidenceSHA256) || reservation.ExpectedEvidenceSHA256 != evidenceDigest) {
		return reservedDraft{}, ErrPayPalDraftReviewEvidenceChanged
	}
	if err := rejectConflictedOrSupersededEvidence(ctx, tx, input.OperationID, input.InvoiceDate); err != nil {
		return reservedDraft{}, err
	}
	if err := requireDraftSourceFrontierClear(ctx, tx, bindings); err != nil {
		return reservedDraft{}, err
	}
	detailDigest, err := syntheticDraftReservationEvidenceDetailSHA256(payload, reservation.Evidence)
	if err != nil {
		return reservedDraft{}, ErrDraftNotReady
	}
	if _, err := appendLedgerHistory(ctx, tx, "operation.reserved", input.OperationID, detailDigest, now); err != nil {
		return reservedDraft{}, fmt.Errorf("record operation reservation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return reservedDraft{}, fmt.Errorf("commit draft reservation: %w", err)
	}
	return reservedDraft{
		OperationID:     input.OperationID,
		AccountIdentity: reservation.AccountIdentity,
		Payload:         append([]byte(nil), payload...),
		PayloadSHA256:   hex.EncodeToString(payloadDigest[:]),
		EvidenceSHA256:  evidenceDigest,
		PolicyID:        reservation.PolicyID,
		PolicyVersion:   reservation.PolicyVersion,
		InvoiceNumber:   invoiceNumber,
	}, nil
}

type draftApprovalBindingValidator func(context.Context, *sql.Tx, storedOperation) error

func (l *Ledger) approveDraftWithVerifiedOwnerAction(ctx context.Context, operationID string, expiresAt time.Time, proof authority.VerifiedOwnerAction, validateBinding draftApprovalBindingValidator) (draftApproval, error) {
	if l == nil || l.db == nil || l.lock == nil {
		return draftApproval{}, ErrLedgerUnavailable
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return draftApproval{}, fmt.Errorf("begin approval transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	approval, err := l.approveDraftWithVerifiedOwnerActionTx(ctx, tx, operationID, expiresAt, proof, validateBinding)
	if err != nil {
		return draftApproval{}, err
	}
	if err := tx.Commit(); err != nil {
		return draftApproval{}, fmt.Errorf("commit exact draft approval: %w", err)
	}
	return approval, nil
}
func (l *Ledger) approveDraftWithVerifiedOwnerActionTx(ctx context.Context, tx *sql.Tx, operationID string, expiresAt time.Time, proof authority.VerifiedOwnerAction, validateBinding draftApprovalBindingValidator) (draftApproval, error) {
	if l == nil || l.db == nil || l.lock == nil || tx == nil || validateBinding == nil {
		return draftApproval{}, ErrLedgerUnavailable
	}
	approvalID, err := newExecutionID("apr")
	if err != nil {
		return draftApproval{}, ErrLedgerUnavailable
	}
	nonceBytes := make([]byte, 32)
	if _, err := rand.Read(nonceBytes); err != nil {
		return draftApproval{}, ErrLedgerUnavailable
	}
	nonce := hex.EncodeToString(nonceBytes)
	nonceDigest := sha256.Sum256([]byte(nonce))

	if _, err := verifyExecutionReceiptChainTx(ctx, tx); err != nil {
		return draftApproval{}, fmt.Errorf("verify ledger before exact owner approval: %w", ErrExecutionReceiptIntegrity)
	}
	op, err := loadOperation(ctx, tx, operationID)
	if err != nil || op.authorization != "pending" || op.execution != "draft" {
		return draftApproval{}, ErrDraftNotReady
	}
	if err := validateBinding(ctx, tx, op); err != nil {
		return draftApproval{}, err
	}
	if err := requireSyntheticDraftReservationAttestation(ctx, tx, operationID, op.payload); err != nil {
		return draftApproval{}, err
	}
	if err := requireCurrentPolicy(ctx, tx, op.policyID, op.policyVersion); err != nil {
		return draftApproval{}, err
	}
	bindings, err := loadCurrentEvidence(ctx, tx, operationID)
	if err != nil {
		return draftApproval{}, err
	}
	invoiceDate, ok := invoiceDateFromPayload(op.payload)
	if !ok || !evidenceCoversInvoiceDate(bindings, invoiceDate) {
		return draftApproval{}, ErrDraftNotReady
	}
	evidenceDigest, err := hashEvidenceBindings(bindings)
	if err != nil {
		return draftApproval{}, ErrDraftNotReady
	}
	if err := rejectConflictedOrSupersededEvidence(ctx, tx, operationID, invoiceDate); err != nil {
		return draftApproval{}, err
	}
	if err := requireDraftSourceFrontierClear(ctx, tx, bindings); err != nil {
		return draftApproval{}, err
	}
	now := time.Now().UTC()
	ownerAction := authority.OwnerAction{
		ActionID: "paypal-draft-approval:" + op.operationID, Operation: op.operationType,
		AccountIdentity: payPalOperationAccountReference(op.accountIdentity), PayloadSHA256: op.payloadSHA256,
		EvidenceSHA256: evidenceDigest, PolicyID: op.policyID, PolicyVersion: op.policyVersion,
	}
	ownerEvidence := proof.Evidence()
	if !proof.Matches(ownerAction) || ownerEvidence.ChallengeID == "" || !isSHA256Hex(ownerEvidence.CredentialSHA256) ||
		ownerEvidence.VerifiedAt.IsZero() || ownerEvidence.ExpiresAt.IsZero() ||
		ownerEvidence.VerifiedAt.After(now) || !now.Before(ownerEvidence.ExpiresAt) ||
		ownerEvidence.ExpiresAt.Before(ownerEvidence.VerifiedAt) {
		return draftApproval{}, ErrApprovalRejected
	}
	expiresAt = expiresAt.UTC()
	if !expiresAt.After(now) || expiresAt.After(now.Add(15*time.Minute)) {
		return draftApproval{}, ErrApprovalRejected
	}
	expires := expiresAt.Format(time.RFC3339Nano)
	approved := now.Format(time.RFC3339Nano)
	ownerActionSHA256, err := ownerAction.DigestSHA256()
	if err != nil {
		return draftApproval{}, ErrApprovalRejected
	}
	ownerVerifiedAt := ownerEvidence.VerifiedAt.UTC().Format(time.RFC3339Nano)
	ownerChallengeExpiresAt := ownerEvidence.ExpiresAt.UTC().Format(time.RFC3339Nano)
	approval := storedApproval{
		approvalID: approvalID, operationID: operationID, operationType: op.operationType,
		environment: op.environment, accountIdentity: op.accountIdentity, payloadSHA256: op.payloadSHA256,
		evidenceSHA256: evidenceDigest, policyID: op.policyID, policyVersion: op.policyVersion,
		nonceSHA256: hex.EncodeToString(nonceDigest[:]), expiresAt: expires, approvedAt: approved,
		ownerActionSHA256: ownerActionSHA256, ownerChallengeID: ownerEvidence.ChallengeID,
		ownerCredentialSHA256: ownerEvidence.CredentialSHA256, ownerVerifiedAt: ownerVerifiedAt,
		ownerChallengeExpiresAt: ownerChallengeExpiresAt,
	}
	approval.ownerProofSHA256, err = hashApprovalOwnerActionProof(approval.approvalID, ownerEvidence)
	if err != nil {
		return draftApproval{}, ErrApprovalRejected
	}
	envelopeDigest, err := hashApprovalEnvelope(approval)
	if err != nil {
		return draftApproval{}, ErrApprovalRejected
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO approvals(
		approval_id, operation_id, operation_type, environment, account_identity, payload_sha256, evidence_sha256,
		policy_id, policy_version, nonce_sha256, expires_at, approved_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, approval.approvalID, approval.operationID, approval.operationType,
		approval.environment, approval.accountIdentity, approval.payloadSHA256, approval.evidenceSHA256,
		approval.policyID, approval.policyVersion, approval.nonceSHA256, approval.expiresAt, approved)
	if err != nil {
		return draftApproval{}, fmt.Errorf("save immutable draft approval: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO approval_owner_action_proofs(
		approval_id, action_sha256, challenge_id, credential_sha256, verified_at, challenge_expires_at, proof_sha256
	) VALUES (?, ?, ?, ?, ?, ?, ?)`, approval.approvalID, approval.ownerActionSHA256, approval.ownerChallengeID,
		approval.ownerCredentialSHA256, approval.ownerVerifiedAt, approval.ownerChallengeExpiresAt, approval.ownerProofSHA256); err != nil {
		return draftApproval{}, fmt.Errorf("save immutable verified owner-action proof: %w", ErrApprovalRejected)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE operations SET authorization_status='approved', execution_status='pending', updated_at=?
		WHERE operation_id=? AND authorization_status='pending' AND execution_status='draft'`, approved, operationID); err != nil {
		return draftApproval{}, err
	}
	if _, err := appendLedgerHistory(ctx, tx, "approval.created", approvalID, envelopeDigest, approved); err != nil {
		return draftApproval{}, err
	}
	ownerCheckedAt, err := time.Parse(time.RFC3339Nano, ownerVerifiedAt)
	if err != nil {
		return draftApproval{}, ErrApprovalRejected
	}
	ownerActionExpiresAt := expiresAt
	if ownerEvidence.ExpiresAt.Before(ownerActionExpiresAt) {
		ownerActionExpiresAt = ownerEvidence.ExpiresAt.UTC()
	}
	if err := appendCurrentDurableReconciliationGateTx(ctx, tx, op, now); err != nil {
		return draftApproval{}, err
	}
	approverPolicy, ok := dispatchGateEvaluationPolicyFor(gateApproverAuthority)
	if !ok {
		return draftApproval{}, ErrDraftNotReady
	}
	if _, err := appendDispatchGateEvaluationTx(ctx, tx, op, DispatchGateEvaluation{
		GateCode: gateApproverAuthority, EvaluatorID: approverPolicy.evaluatorID,
		Outcome:     DispatchGateEvaluationQualified,
		Reason:      "Fresh owner verification establishes BHG approver authority for this exact draft; it does not establish PayPal seller or merchant-role authority.",
		Blocker:     "PayPal-origin seller/app permission remains a separate required gate.",
		EvaluatedAt: now, ExpiresAt: &ownerActionExpiresAt,
		Evidence: &DispatchGateEvidence{
			GateCode: gateApproverAuthority, Type: approverPolicy.evidenceType,
			Label:     "Verified BHG owner as exact-draft approver",
			Summary:   "Owner challenge proof is bound to this operation, account reference, payload, evidence digest, and policy; it is not a PayPal merchant-role assertion.",
			ReceiptID: approvalID, EvidenceSHA256: envelopeDigest, CheckedAt: &ownerCheckedAt,
		},
	}); err != nil {
		return draftApproval{}, err
	}
	if _, err := appendDispatchGateEvaluationTx(ctx, tx, op, DispatchGateEvaluation{
		GateCode: gateExactActionApproved, EvaluatorID: "bhg_exact_action_approval_v1",
		Outcome:     DispatchGateEvaluationQualified,
		Reason:      "Fresh owner action approved the exact invoice draft payload and current evidence binding.",
		EvaluatedAt: now, ExpiresAt: &ownerActionExpiresAt,
		Evidence: &DispatchGateEvidence{
			GateCode: gateExactActionApproved, Type: "bhg_exact_action_approval",
			Label: "Fresh exact owner action", Summary: "Approved invoice draft bound to its exact payload, account, policy, and evidence digest.",
			ReceiptID: approvalID, EvidenceSHA256: envelopeDigest, CheckedAt: &ownerCheckedAt,
		},
	}); err != nil {
		return draftApproval{}, err
	}
	return draftApproval{ApprovalID: approvalID, Nonce: nonce, ExpiresAt: expiresAt, CreatedAt: now}, nil
}

// approveAndDispatchDraftWithVerifiedOwnerAction keeps the fresh owner proof,
// hash-only one-use nonce, exact-action receipt, six-gate decision, and durable
// may_have_sent attempt in one transaction. The raw nonce exists only between
// approval creation and enterDraftTx in this process. Provider create/readback
// starts only after that transaction commits successfully.
func (l *Ledger) approveAndDispatchDraftWithVerifiedOwnerAction(
	ctx context.Context,
	creator draftCreator,
	operationID string,
	expiresAt time.Time,
	proof authority.VerifiedOwnerAction,
	validateBinding draftApprovalBindingValidator,
	accountIdentity string,
) (paypalInvoice, string, error) {
	if l == nil || l.db == nil || l.lock == nil || creator == nil || validateBinding == nil {
		return paypalInvoice{}, "", ErrLedgerUnavailable
	}
	checker, ok := creator.(paypalDraftQualificationEvidenceChecker)
	if !ok {
		return paypalInvoice{}, "", ErrDraftNotReady
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return paypalInvoice{}, "", fmt.Errorf("begin atomic approve-and-create transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	approval, err := l.approveDraftWithVerifiedOwnerActionTx(ctx, tx, operationID, expiresAt, proof, validateBinding)
	if err != nil {
		return paypalInvoice{}, "", err
	}
	var qualificationErr error
	dispatch, err := l.enterDraftTx(ctx, tx, approval.ApprovalID, approval.Nonce, accountIdentity, func(tx *sql.Tx) error {
		targetOperationID, targetPayloadSHA256, targetErr := qualificationTargetForApprovalTx(ctx, tx, approval.ApprovalID)
		if targetErr != nil {
			qualificationErr = targetErr
			return targetErr
		}
		qualificationErr = checker.checkDraftQualificationEvidence(ctx, payPalOperationAccountReference(accountIdentity), targetOperationID, targetPayloadSHA256)
		if qualificationErr != nil {
			return qualificationErr
		}
		return tx.Commit()
	})
	if qualificationErr != nil {
		return paypalInvoice{}, "", errors.Join(ErrPayPalQualificationBlockedBeforeAttempt, qualificationErr)
	}
	if err != nil {
		return paypalInvoice{}, "", err
	}
	invoice, err := l.finishDraftDispatch(ctx, creator, dispatch)
	return invoice, approval.ApprovalID, err
}

func qualificationTargetForApprovalTx(ctx context.Context, tx *sql.Tx, approvalID string) (string, string, error) {
	if tx == nil || strings.TrimSpace(approvalID) == "" {
		return "", "", ErrDraftNotReady
	}
	var operationID, payloadSHA256 string
	err := tx.QueryRowContext(ctx, `SELECT operation.operation_id, operation.payload_sha256
		FROM operations AS operation JOIN approvals AS approval ON approval.operation_id=operation.operation_id
		WHERE approval.approval_id=?`, approvalID).Scan(&operationID, &payloadSHA256)
	if err != nil || !operationIDPattern.MatchString(operationID) || !isSHA256Hex(payloadSHA256) {
		return "", "", ErrDraftNotReady
	}
	return operationID, payloadSHA256, nil
}

func (l *Ledger) dispatchDraft(ctx context.Context, creator draftCreator, approvalID, nonce, accountIdentity string) (paypalInvoice, error) {
	return l.dispatchDraftUsingCommit(ctx, creator, approvalID, nonce, accountIdentity, nil)
}

func (l *Ledger) dispatchDraftUsingCommit(ctx context.Context, creator draftCreator, approvalID, nonce, accountIdentity string, commit func(*sql.Tx) error) (paypalInvoice, error) {
	if creator == nil {
		return paypalInvoice{}, ErrDraftNotReady
	}
	var qualificationErr error
	entryCommit := commit
	if checker, ok := creator.(paypalDraftQualificationEvidenceChecker); ok {
		// enterDraft has already revalidated the exact approval, current source
		// frontier, and all six dispatch gates when it invokes this callback.
		// Run qualification before the transaction commits its consumption and
		// may_have_sent attempt. A stale amendment therefore retains its specific
		// refusal path, while a qualification block leaves the approval reusable.
		entryCommit = func(tx *sql.Tx) error {
			targetOperationID, targetPayloadSHA256, targetErr := qualificationTargetForApprovalTx(ctx, tx, approvalID)
			if targetErr != nil {
				qualificationErr = targetErr
				return targetErr
			}
			qualificationErr = checker.checkDraftQualificationEvidence(ctx, payPalOperationAccountReference(accountIdentity), targetOperationID, targetPayloadSHA256)
			if qualificationErr != nil {
				return qualificationErr
			}
			if commit != nil {
				return commit(tx)
			}
			return tx.Commit()
		}
	}
	dispatch, err := l.enterDraft(ctx, approvalID, nonce, accountIdentity, entryCommit)
	if qualificationErr != nil {
		if recordErr := l.recordQualificationDispatchBlock(ctx, approvalID, qualificationErr); recordErr != nil {
			return paypalInvoice{}, errors.Join(qualificationErr, fmt.Errorf("record durable qualification-block outcome: %w", recordErr))
		}
		return paypalInvoice{}, qualificationErr
	}
	if err != nil {
		return paypalInvoice{}, err
	}
	return l.finishDraftDispatch(ctx, creator, dispatch)
}

func (l *Ledger) finishDraftDispatch(ctx context.Context, creator draftCreator, dispatch frozenDraftDispatch) (paypalInvoice, error) {
	invoice, err := creator.createDraftPayload(ctx, dispatch)
	if err != nil {
		status := "unknown"
		var requestErr *paypalRequestError
		if (errors.As(err, &requestErr) && !requestErr.outcomeUnknown) || isDefinitivePayPalPreflightError(err) {
			status = "failed_definitive"
		}
		if recordErr := l.finishAttempt(ctx, dispatch, status, "attempt."+status, err.Error()); recordErr != nil {
			return invoice, errors.Join(err, ErrPayPalOutcomePersistence, fmt.Errorf("record durable %s attempt outcome: %w", status, recordErr))
		}
		return invoice, err
	}
	if err := l.recordCreateObservation(ctx, dispatch, invoice); err != nil {
		if recordErr := l.finishAttempt(ctx, dispatch, "unknown", "attempt.unknown", "create response could not be durably recorded"); recordErr != nil {
			return invoice, errors.Join(ErrPayPalOutcomeUnknown, ErrPayPalOutcomePersistence, fmt.Errorf("record UNKNOWN create outcome: %w", recordErr))
		}
		return invoice, ErrPayPalOutcomeUnknown
	}
	readback, err := creator.showInvoice(ctx, invoice.ID)
	if err != nil {
		if recordErr := l.finishAttemptFrom(ctx, dispatch, "observed", "unknown", "readback.unknown", "provider readback could not be completed"); recordErr != nil {
			return invoice, errors.Join(ErrPayPalOutcomeUnknown, ErrPayPalOutcomePersistence, fmt.Errorf("record UNKNOWN readback outcome: %w", recordErr))
		}
		return invoice, ErrPayPalOutcomeUnknown
	}
	if err := comparePayPalReadback(dispatch.Payload, invoice.ID, readback); err != nil {
		if recordErr := l.recordReadbackObservation(ctx, dispatch, readback, "mismatch"); recordErr != nil {
			if finishErr := l.finishAttemptFrom(ctx, dispatch, "observed", "unknown", "readback.unknown", "mismatched readback could not be durably recorded"); finishErr != nil {
				return readback, errors.Join(ErrPayPalOutcomeUnknown, ErrPayPalOutcomePersistence, fmt.Errorf("record UNKNOWN mismatched-readback outcome: %w", finishErr))
			}
			return readback, ErrPayPalOutcomeUnknown
		}
		return readback, ErrPayPalReadbackMismatch
	}
	if err := l.recordReadbackObservation(ctx, dispatch, readback, "verified"); err != nil {
		if finishErr := l.finishAttemptFrom(ctx, dispatch, "observed", "unknown", "readback.unknown", "verified readback could not be durably recorded"); finishErr != nil {
			return readback, errors.Join(ErrPayPalOutcomeUnknown, ErrPayPalOutcomePersistence, fmt.Errorf("record UNKNOWN verified-readback outcome: %w", finishErr))
		}
		return readback, ErrPayPalOutcomeUnknown
	}
	return readback, nil
}

func (l *Ledger) recordQualificationDispatchBlock(ctx context.Context, approvalID string, cause error) error {
	if l == nil || l.db == nil || strings.TrimSpace(approvalID) == "" || cause == nil {
		return ErrLedgerUnavailable
	}
	var operationID string
	if err := l.db.QueryRowContext(ctx, `SELECT operation_id FROM approvals WHERE approval_id=?`, approvalID).Scan(&operationID); err != nil {
		return ErrLedgerUnavailable
	}
	detailDigest := sha256.Sum256([]byte(cause.Error()))
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin qualification-block history transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := appendLedgerHistory(ctx, tx, "dispatch.blocked_qualification", operationID, hex.EncodeToString(detailDigest[:]), now); err != nil {
		return fmt.Errorf("append qualification-block history: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit qualification-block history: %w", err)
	}
	return nil
}

func isDefinitivePayPalPreflightError(err error) bool {
	for _, preflightError := range []error{
		ErrPayPalNotConfigured,
		ErrPayPalSandboxOnly,
		ErrPayPalOperationNotAllowed,
		ErrPayPalPermissionMissing,
		ErrPayPalQualificationEvidenceBlocked,
		ErrInvalidPayPalDraft,
		ErrInvalidPayPalEnv,
		ErrPayPalUnavailable,
	} {
		if errors.Is(err, preflightError) {
			return true
		}
	}
	return false
}

// PayPalDraftCreateMayHaveReachedProvider distinguishes an ambiguous transport
// result from a preflight refusal for user-facing no-retry handling.
func PayPalDraftCreateMayHaveReachedProvider(err error) bool {
	if errors.Is(err, ErrPayPalOutcomeUnknown) {
		return true
	}
	var requestErr *paypalRequestError
	return errors.As(err, &requestErr) && requestErr.outcomeUnknown
}

// PayPalDraftCreateWasDefinitivelyRejected reports a provider Create response
// that definitively refused the request. It is distinct from a local preflight
// blocker and from an ambiguous outcome that requires UNKNOWN reconciliation.
func PayPalDraftCreateWasDefinitivelyRejected(err error) bool {
	var requestErr *paypalRequestError
	return errors.As(err, &requestErr) && requestErr.operation == "draft creation" &&
		requestErr.statusCode >= 400 && !requestErr.outcomeUnknown
}

// PayPalDraftOutcomePersistenceFailed reports that the provider outcome could
// not be confirmed in the durable execution ledger.
func PayPalDraftOutcomePersistenceFailed(err error) bool {
	return errors.Is(err, ErrPayPalOutcomePersistence)
}

func (l *Ledger) recordCreateObservation(ctx context.Context, dispatch frozenDraftDispatch, invoice paypalInvoice) error {
	if !providerIDPattern.MatchString(invoice.ID) {
		return ErrPayPalOutcomeUnknown
	}
	providerStatus := invoice.Status
	responseDigest := invoice.createResponseDigest
	if invoice.createResponseLinkOnly {
		if invoice.Status != "" || invoice.Detail.InvoiceNumber != "" || responseDigest == ([sha256.Size]byte{}) {
			return ErrPayPalOutcomeUnknown
		}
		providerStatus = "UNKNOWN"
	} else if invoice.Status != "DRAFT" || invoice.Detail.InvoiceNumber != dispatch.InvoiceNumber {
		return ErrPayPalOutcomeUnknown
	}
	if !invoice.createResponseLinkOnly {
		response, err := json.Marshal(invoice)
		if err != nil {
			return ErrPayPalOutcomeUnknown
		}
		responseDigest = sha256.Sum256(response)
	}
	observationID, err := newExecutionID("obs")
	if err != nil {
		return ErrPayPalOutcomeUnknown
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return ErrPayPalOutcomeUnknown
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `INSERT INTO provider_observations(
		observation_id, attempt_id, observation_kind, provider_invoice_id, provider_status, response_sha256, observed_at
	) VALUES (?, ?, 'create_response', ?, ?, ?, ?)`, observationID, dispatch.AttemptID, invoice.ID, providerStatus, hex.EncodeToString(responseDigest[:]), now)
	if err != nil {
		return ErrPayPalOutcomeUnknown
	}
	if err := updateAttemptAndOperation(ctx, tx, dispatch, "observed", now); err != nil {
		return ErrPayPalOutcomeUnknown
	}
	if _, err := appendLedgerHistory(ctx, tx, "provider.create_response_observed", dispatch.AttemptID, hex.EncodeToString(responseDigest[:]), now); err != nil {
		return ErrPayPalOutcomeUnknown
	}
	if err := tx.Commit(); err != nil {
		return ErrPayPalOutcomeUnknown
	}
	return nil
}

func (l *Ledger) recordReadbackObservation(ctx context.Context, dispatch frozenDraftDispatch, invoice paypalInvoice, status string) error {
	if status != "verified" && status != "mismatch" {
		return ErrDraftNotReady
	}
	response, err := json.Marshal(invoice)
	if err != nil {
		return ErrPayPalOutcomeUnknown
	}
	responseDigest := sha256.Sum256(response)
	observationID, err := newExecutionID("obs")
	if err != nil {
		return ErrPayPalOutcomeUnknown
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return ErrPayPalOutcomeUnknown
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `INSERT INTO provider_observations(
		observation_id, attempt_id, observation_kind, provider_invoice_id, provider_status, response_sha256, observed_at
	) VALUES (?, ?, 'readback', ?, ?, ?, ?)`, observationID, dispatch.AttemptID, invoice.ID, invoice.Status, hex.EncodeToString(responseDigest[:]), now)
	if err != nil {
		return ErrPayPalOutcomeUnknown
	}
	if err := updateAttemptAndOperationFrom(ctx, tx, dispatch, "observed", status, now); err != nil {
		return ErrPayPalOutcomeUnknown
	}
	historySequence, err := appendLedgerHistory(ctx, tx, "provider.readback_"+status, dispatch.AttemptID, hex.EncodeToString(responseDigest[:]), now)
	if err != nil {
		return ErrPayPalOutcomeUnknown
	}
	if err := createExecutionReceipt(ctx, tx, dispatch, status, historySequence, now); err != nil {
		return ErrPayPalOutcomeUnknown
	}
	if err := tx.Commit(); err != nil {
		return ErrPayPalOutcomeUnknown
	}
	return nil
}

func (l *Ledger) finishAttempt(ctx context.Context, dispatch frozenDraftDispatch, status, eventKind, detail string) error {
	return l.finishAttemptFrom(ctx, dispatch, "may_have_sent", status, eventKind, detail)
}

func (l *Ledger) finishAttemptFrom(ctx context.Context, dispatch frozenDraftDispatch, fromStatus, status, eventKind, detail string) error {
	if l == nil || l.db == nil {
		return ErrLedgerUnavailable
	}
	detailDigest := sha256.Sum256([]byte(detail))
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := updateAttemptAndOperationFrom(ctx, tx, dispatch, fromStatus, status, now); err != nil {
		return err
	}
	historySequence, err := appendLedgerHistory(ctx, tx, eventKind, dispatch.AttemptID, hex.EncodeToString(detailDigest[:]), now)
	if err != nil {
		return err
	}
	if status == "failed_definitive" {
		if err := createExecutionReceipt(ctx, tx, dispatch, status, historySequence, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func updateAttemptAndOperation(ctx context.Context, tx *sql.Tx, dispatch frozenDraftDispatch, status, now string) error {
	return updateAttemptAndOperationFrom(ctx, tx, dispatch, "may_have_sent", status, now)
}

func updateAttemptAndOperationFrom(ctx context.Context, tx *sql.Tx, dispatch frozenDraftDispatch, fromStatus, status, now string) error {
	result, err := tx.ExecContext(ctx, `UPDATE execution_attempts SET status=?, updated_at=? WHERE attempt_id=? AND status=?`,
		status, now, dispatch.AttemptID, fromStatus)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil || rows != 1 {
		return ErrDraftNotReady
	}
	result, err = tx.ExecContext(ctx, `UPDATE operations SET execution_status=?, updated_at=? WHERE operation_id=? AND execution_status=?`,
		status, now, dispatch.OperationID, fromStatus)
	if err != nil {
		return err
	}
	rows, err = result.RowsAffected()
	if err != nil || rows != 1 {
		return ErrDraftNotReady
	}
	return nil
}

func (l *Ledger) enterDraft(ctx context.Context, approvalID, nonce, accountIdentity string, commit func(*sql.Tx) error) (frozenDraftDispatch, error) {
	if l == nil || l.db == nil || l.lock == nil {
		return frozenDraftDispatch{}, ErrLedgerUnavailable
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return frozenDraftDispatch{}, fmt.Errorf("begin durable dispatch decision: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	return l.enterDraftTx(ctx, tx, approvalID, nonce, accountIdentity, commit)
}
func (l *Ledger) enterDraftTx(ctx context.Context, tx *sql.Tx, approvalID, nonce, accountIdentity string, commit func(*sql.Tx) error) (frozenDraftDispatch, error) {
	if l == nil || l.db == nil || tx == nil || l.lock == nil {
		return frozenDraftDispatch{}, ErrLedgerUnavailable
	}

	var op storedOperation
	var approval storedApproval
	err := tx.QueryRowContext(ctx, `SELECT
		o.operation_id, o.operation_type, o.canonical_payload, o.payload_sha256, o.policy_id, o.policy_version,
		o.environment, o.account_identity, o.currency_code, o.currency_exponent, o.total_minor,
		o.authorization_status, o.execution_status, o.created_at,
		a.approval_id, a.operation_id, a.operation_type, a.environment, a.account_identity,
		a.payload_sha256, a.evidence_sha256, a.policy_id, a.policy_version, a.nonce_sha256, a.expires_at, a.approved_at,
		proof.action_sha256, proof.challenge_id, proof.credential_sha256, proof.verified_at, proof.challenge_expires_at, proof.proof_sha256
		FROM operations AS o JOIN approvals AS a ON a.operation_id=o.operation_id
		JOIN approval_owner_action_proofs AS proof ON proof.approval_id=a.approval_id
		WHERE a.approval_id=?`, approvalID).Scan(
		&op.operationID, &op.operationType, &op.payload, &op.payloadSHA256, &op.policyID, &op.policyVersion,
		&op.environment, &op.accountIdentity, &op.currencyCode, &op.currencyExponent, &op.totalMinor,
		&op.authorization, &op.execution, &op.createdAt,
		&approval.approvalID, &approval.operationID, &approval.operationType, &approval.environment, &approval.accountIdentity,
		&approval.payloadSHA256, &approval.evidenceSHA256, &approval.policyID, &approval.policyVersion, &approval.nonceSHA256, &approval.expiresAt, &approval.approvedAt,
		&approval.ownerActionSHA256, &approval.ownerChallengeID, &approval.ownerCredentialSHA256,
		&approval.ownerVerifiedAt, &approval.ownerChallengeExpiresAt, &approval.ownerProofSHA256)
	if err != nil {
		return frozenDraftDispatch{}, ErrApprovalRejected
	}
	nonceDigest := sha256.Sum256([]byte(nonce))
	if approval.nonceSHA256 != hex.EncodeToString(nonceDigest[:]) || strings.TrimSpace(accountIdentity) != op.accountIdentity || op.authorization != "approved" || op.execution != "pending" {
		return frozenDraftDispatch{}, ErrApprovalRejected
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, approval.expiresAt)
	if err != nil || !time.Now().UTC().Before(expiresAt) {
		return frozenDraftDispatch{}, ErrApprovalRejected
	}
	if approval.operationID != op.operationID || approval.operationType != op.operationType || approval.environment != op.environment || approval.accountIdentity != op.accountIdentity || approval.payloadSHA256 != op.payloadSHA256 || approval.policyID != op.policyID || approval.policyVersion != op.policyVersion {
		return frozenDraftDispatch{}, ErrApprovalRejected
	}
	if err := requireSyntheticDraftReservationAttestation(ctx, tx, op.operationID, op.payload); err != nil {
		return frozenDraftDispatch{}, err
	}
	payloadDigest := sha256.Sum256(op.payload)
	if hex.EncodeToString(payloadDigest[:]) != op.payloadSHA256 {
		return frozenDraftDispatch{}, ErrDraftNotReady
	}
	if err := requireCurrentPolicy(ctx, tx, op.policyID, op.policyVersion); err != nil {
		return frozenDraftDispatch{}, err
	}
	bindings, err := loadCurrentEvidence(ctx, tx, op.operationID)
	if err != nil {
		return frozenDraftDispatch{}, err
	}
	var payload paypalDraftPayload
	if json.Unmarshal(op.payload, &payload) != nil || !evidenceCoversInvoiceDate(bindings, payload.Detail.InvoiceDate) {
		return frozenDraftDispatch{}, ErrDraftNotReady
	}
	evidenceDigest, err := hashEvidenceBindings(bindings)
	if err != nil || evidenceDigest != approval.evidenceSHA256 {
		return frozenDraftDispatch{}, ErrDraftNotReady
	}
	if err := validateApprovalOwnerActionProof(approval, op, evidenceDigest); err != nil {
		return frozenDraftDispatch{}, err
	}
	if err := rejectConflictedOrSupersededEvidence(ctx, tx, op.operationID, payload.Detail.InvoiceDate); err != nil {
		if errors.Is(err, ErrDraftEvidenceStale) {
			if invalidateErr := invalidateStaleDraftApproval(ctx, tx, op, approval, staleDraftEvidenceReason(err)); invalidateErr != nil {
				return frozenDraftDispatch{}, invalidateErr
			}
			return frozenDraftDispatch{}, staleDraftEvidenceError()
		}
		return frozenDraftDispatch{}, err
	}
	var quarantined int
	if err := tx.QueryRowContext(ctx, `SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&quarantined); err != nil || quarantined != 0 {
		return frozenDraftDispatch{}, ErrDraftNotReady
	}
	durableEvaluation, err := currentDurableReconciliationEvaluationTx(ctx, tx, op, time.Now().UTC())
	if err != nil || durableEvaluation.Outcome != DispatchGateEvaluationQualified {
		return frozenDraftDispatch{}, ErrDraftNotReady
	}
	if err := requireDraftSourceFrontierClear(ctx, tx, bindings); err != nil {
		if errors.Is(err, ErrDraftEvidenceStale) {
			if invalidateErr := invalidateStaleDraftApproval(ctx, tx, op, approval, staleDraftEvidenceReason(err)); invalidateErr != nil {
				return frozenDraftDispatch{}, invalidateErr
			}
			return frozenDraftDispatch{}, staleDraftEvidenceError()
		}
		return frozenDraftDispatch{}, err
	}
	var existingAttempt int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM execution_attempts WHERE operation_id=?`, op.operationID).Scan(&existingAttempt); err != nil || existingAttempt != 0 {
		return frozenDraftDispatch{}, ErrDraftNotReady
	}
	var gateCount int
	// Keep dispatch bound to the named required set even though the current
	// ledger schema also constrains gate_code; a future schema relaxation must
	// not let an unrelated row substitute for a required evaluation.
	gateCodePlaceholders := strings.TrimSuffix(strings.Repeat("?,", len(requiredDispatchGates)), ",")
	gateArguments := make([]any, 0, len(requiredDispatchGates)+1)
	gateArguments = append(gateArguments, op.operationID)
	for _, gateCode := range requiredDispatchGates {
		gateArguments = append(gateArguments, gateCode)
	}
	gateQuery := `SELECT count(DISTINCT gate_code) FROM operation_gate_state
		WHERE operation_id=? AND gate_status='passed' AND length(evidence_sha256)=64
		AND gate_code IN (` + gateCodePlaceholders + `)`
	if err := tx.QueryRowContext(ctx, gateQuery, gateArguments...).Scan(&gateCount); err != nil || gateCount != len(requiredDispatchGates) {
		return frozenDraftDispatch{}, ErrDraftNotReady
	}
	envelopeDigest, err := hashApprovalEnvelope(approval)
	if err != nil {
		return frozenDraftDispatch{}, ErrApprovalRejected
	}
	for _, gateCode := range []string{gateApproverAuthority, gateExactActionApproved} {
		var ownerActionDigest string
		if err := tx.QueryRowContext(ctx, `SELECT evidence_sha256 FROM operation_gate_state WHERE operation_id=? AND gate_code=? AND gate_status='passed'`,
			op.operationID, gateCode).Scan(&ownerActionDigest); err != nil || ownerActionDigest != envelopeDigest {
			return frozenDraftDispatch{}, ErrDraftNotReady
		}
	}
	gateReceipts, err := loadCurrentDispatchGateReceiptsTx(ctx, tx, op, approval.approvalID)
	if err != nil {
		return frozenDraftDispatch{}, ErrDraftNotReady
	}
	if !operationIDPattern.MatchString(op.operationID) {
		return frozenDraftDispatch{}, ErrDraftNotReady
	}
	invoiceNumber := "BHG-" + strings.TrimPrefix(op.operationID, "op_")[:20]
	decisionID, err := newExecutionID("dec")
	if err != nil {
		return frozenDraftDispatch{}, ErrLedgerUnavailable
	}
	attemptID, err := newExecutionID("att")
	if err != nil {
		return frozenDraftDispatch{}, ErrLedgerUnavailable
	}
	var sequence int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(linearization_sequence), 0) + 1 FROM execution_attempts`).Scan(&sequence); err != nil {
		return frozenDraftDispatch{}, err
	}
	nowTime := time.Now().UTC()
	now := nowTime.Format(time.RFC3339Nano)
	gateReceiptSetSHA256, err := hashDispatchDecisionGateSet(gateReceipts)
	if err != nil {
		return frozenDraftDispatch{}, ErrDraftNotReady
	}
	decisionDigest := sha256.Sum256([]byte(op.operationID + "\n" + approval.approvalID + "\n" + approval.evidenceSHA256 + "\n" + envelopeDigest + "\n" + gateReceiptSetSHA256))
	for _, receipt := range gateReceipts {
		if _, err := tx.ExecContext(ctx, `INSERT INTO dispatch_decision_gate_receipts(
			decision_id, gate_code, gate_receipt_id, receipt_sha256
		) VALUES (?, ?, ?, ?)`, decisionID, receipt.GateCode, receipt.GateReceiptID, receipt.ReceiptSHA256); err != nil {
			return frozenDraftDispatch{}, fmt.Errorf("bind current gate receipt to dispatch decision: %w", ErrDraftNotReady)
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO dispatch_decisions(
		decision_id, operation_id, approval_id, decision, reason_digest, decided_at, decided_at_unix_ns
	) VALUES (?, ?, ?, 'permitted', ?, ?, ?)`, decisionID, op.operationID, approval.approvalID,
		hex.EncodeToString(decisionDigest[:]), now, nowTime.UnixNano())
	if err != nil {
		return frozenDraftDispatch{}, fmt.Errorf("record permitted dispatch decision: %w", ErrDraftNotReady)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO approval_consumptions(approval_id, decision_id, consumed_at) VALUES (?, ?, ?)`, approval.approvalID, decisionID, now); err != nil {
		return frozenDraftDispatch{}, fmt.Errorf("consume one-use approval: %w", ErrApprovalRejected)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE operations SET authorization_status='consumed', execution_status='may_have_sent', updated_at=?
		WHERE operation_id=? AND authorization_status='approved' AND execution_status='pending'`, now, op.operationID); err != nil {
		return frozenDraftDispatch{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO execution_attempts(
		attempt_id, operation_id, decision_id, linearization_sequence, payload_sha256, provider_request_id, invoice_number, status, started_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, 'may_have_sent', ?, ?)`, attemptID, op.operationID, decisionID, sequence,
		op.payloadSHA256, op.operationID, invoiceNumber, now, now); err != nil {
		return frozenDraftDispatch{}, fmt.Errorf("persist may_have_sent attempt: %w", err)
	}
	if _, err := appendLedgerHistory(ctx, tx, "attempt.may_have_sent", attemptID, hex.EncodeToString(decisionDigest[:]), now); err != nil {
		return frozenDraftDispatch{}, fmt.Errorf("record durable entry event: %w", err)
	}
	if commit != nil {
		err = commit(tx)
	} else {
		err = tx.Commit()
	}
	if err != nil {
		return frozenDraftDispatch{}, fmt.Errorf("commit durable entry decision: %w", err)
	}
	return frozenDraftDispatch{
		OperationID: op.operationID, AccountReference: payPalOperationAccountReference(op.accountIdentity),
		ProviderRequestID: op.operationID, InvoiceNumber: invoiceNumber,
		Payload: append([]byte(nil), op.payload...), PayloadSHA256: op.payloadSHA256,
		DecisionID: decisionID, AttemptID: attemptID,
	}, nil
}

// invalidateStaleDraftApproval revokes an exact approval when newly accepted
// evidence makes its frozen source set stale. The immutable approval row stays
// as history, while the operation and exact-action gate become unusable in the
// same transaction before any provider call can begin.
func invalidateStaleDraftApproval(ctx context.Context, tx *sql.Tx, operation storedOperation, approval storedApproval, reasonCode string) error {
	if err := invalidateStaleDraftApprovalTx(ctx, tx, operation, approval, reasonCode); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit stale approval invalidation: %w", ErrLedgerUnavailable)
	}
	return nil
}

func invalidateStaleDraftApprovalTx(ctx context.Context, tx *sql.Tx, operation storedOperation, approval storedApproval, reasonCode string) error {
	if tx == nil || operation.operationID == "" || approval.approvalID == "" ||
		approval.operationID != operation.operationID || reasonCode == "" {
		return ErrDraftNotReady
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	material := "bhg.approval.invalidated-stale-evidence.v1\n" + operation.operationID + "\n" + approval.approvalID + "\n" + approval.evidenceSHA256 + "\n" + reasonCode
	detail := sha256.Sum256([]byte(material))
	result, err := tx.ExecContext(ctx, `UPDATE operations SET authorization_status='revoked', execution_status='blocked', updated_at=?
		WHERE operation_id=? AND authorization_status='approved' AND execution_status='pending'`, now, operation.operationID)
	if err != nil {
		return fmt.Errorf("revoke stale draft approval: %w", ErrDraftNotReady)
	}
	rows, err := result.RowsAffected()
	if err != nil || rows != 1 {
		return ErrApprovalRejected
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO operation_gate_state(operation_id, gate_code, gate_status, evidence_sha256, checked_at)
		VALUES (?, ?, 'blocked', '', ?)
		ON CONFLICT(operation_id, gate_code) DO UPDATE SET gate_status='blocked', evidence_sha256='', checked_at=excluded.checked_at`,
		operation.operationID, gateExactActionApproved, now); err != nil {
		return fmt.Errorf("block stale exact-action approval gate: %w", ErrDraftNotReady)
	}
	if err := revokeLatestDispatchGateReceiptTx(ctx, tx, operation.operationID, gateExactActionApproved,
		"stale_approval", hex.EncodeToString(detail[:]), time.Now().UTC()); err != nil {
		return fmt.Errorf("revoke stale exact-action gate receipt: %w", ErrDraftNotReady)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO operation_gate_state(operation_id, gate_code, gate_status, evidence_sha256, checked_at)
		VALUES (?, ?, 'blocked', '', ?)
		ON CONFLICT(operation_id, gate_code) DO UPDATE SET gate_status='blocked', evidence_sha256='', checked_at=excluded.checked_at`,
		operation.operationID, gateApproverAuthority, now); err != nil {
		return fmt.Errorf("block stale owner-approver gate: %w", ErrDraftNotReady)
	}
	if err := revokeLatestDispatchGateReceiptTx(ctx, tx, operation.operationID, gateApproverAuthority,
		"stale_approval", hex.EncodeToString(detail[:]), time.Now().UTC()); err != nil {
		return fmt.Errorf("revoke stale owner-approver gate receipt: %w", ErrDraftNotReady)
	}
	eventKind := "approval.invalidated_stale_evidence." + reasonCode
	if _, err := appendLedgerHistory(ctx, tx, eventKind, approval.approvalID, hex.EncodeToString(detail[:]), now); err != nil {
		return fmt.Errorf("record stale approval invalidation: %w", ErrDraftNotReady)
	}
	return nil
}

func loadOperation(ctx context.Context, tx *sql.Tx, operationID string) (storedOperation, error) {
	var op storedOperation
	err := tx.QueryRowContext(ctx, `SELECT operation_id, operation_type, canonical_payload, payload_sha256, policy_id, policy_version,
		environment, account_identity, currency_code, currency_exponent, total_minor, authorization_status, execution_status, created_at
		FROM operations WHERE operation_id=?`, operationID).Scan(&op.operationID, &op.operationType, &op.payload, &op.payloadSHA256,
		&op.policyID, &op.policyVersion, &op.environment, &op.accountIdentity, &op.currencyCode, &op.currencyExponent, &op.totalMinor,
		&op.authorization, &op.execution, &op.createdAt)
	return op, err
}

func requireCurrentPolicy(ctx context.Context, tx *sql.Tx, policyID string, version int) error {
	var currentVersion sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(version) FROM policies WHERE policy_id=?`, policyID).Scan(&currentVersion); err != nil || !currentVersion.Valid || currentVersion.Int64 != int64(version) {
		return ErrDraftNotReady
	}
	return nil
}

func loadCurrentEvidence(ctx context.Context, tx *sql.Tx, operationID string) ([]evidenceBinding, error) {
	rows, err := tx.QueryContext(ctx, `SELECT a.assertion_id, a.version, a.project_id, a.agreement_id, a.predicate_key, a.value_text,
		a.valid_from, a.valid_until, s.source_id, a.source_sha256, s.sha256, s.raw_bytes,
		s.extraction_state, COALESCE(s.tombstoned_at, ''), a.owner_validation, s.project_id, s.agreement_id,
		span.start_byte, span.end_byte, span.quote_text
		FROM operation_evidence AS oe
		JOIN assertions AS a ON a.assertion_id=oe.assertion_id AND a.version=oe.assertion_version
		JOIN synthetic_session_assertion_links AS assertion_link ON assertion_link.assertion_id=a.assertion_id AND assertion_link.assertion_version=a.version
		JOIN synthetic_session_source_links AS source_link ON source_link.source_id=a.source_id
		JOIN sources AS s ON s.source_id=a.source_id
		JOIN source_spans AS span ON span.span_id=a.evidence_span_id AND span.source_id=s.source_id
		WHERE oe.operation_id=? ORDER BY a.assertion_id`, operationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bindings := make([]evidenceBinding, 0)
	for rows.Next() {
		var binding evidenceBinding
		var assertionSourceSHA, actualSourceSHA, extractionState, tombstonedAt, ownerValidation, sourceProject, sourceAgreement string
		var rawBytes []byte
		var spanStart, spanEnd int
		var spanQuote string
		if err := rows.Scan(&binding.AssertionID, &binding.Version, &binding.ProjectID, &binding.AgreementID, &binding.Predicate, &binding.Value,
			&binding.ValidFrom, &binding.ValidUntil, &binding.SourceID, &assertionSourceSHA, &actualSourceSHA, &rawBytes,
			&extractionState, &tombstonedAt, &ownerValidation, &sourceProject, &sourceAgreement, &spanStart, &spanEnd, &spanQuote); err != nil {
			return nil, err
		}
		rawDigest := sha256.Sum256(rawBytes)
		spanValid := spanStart >= 0 && spanEnd > spanStart && spanEnd <= len(rawBytes) &&
			utf8.Valid(rawBytes[:spanStart]) && utf8.Valid(rawBytes[:spanEnd]) && string(rawBytes[spanStart:spanEnd]) == spanQuote
		projectValid := sourceProject == "" || sourceProject == binding.ProjectID
		agreementValid := sourceAgreement == "" || sourceAgreement == binding.AgreementID
		if extractionState != "extracted" || tombstonedAt != "" || ownerValidation != "accepted_by_owner" ||
			assertionSourceSHA != actualSourceSHA || hex.EncodeToString(rawDigest[:]) != actualSourceSHA || !spanValid || !projectValid || !agreementValid {
			return nil, ErrDraftNotReady
		}
		binding.SourceSHA = actualSourceSHA
		bindings = append(bindings, binding)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if len(bindings) == 0 {
		return nil, ErrDraftNotReady
	}
	// Finish the evidence cursor before querying retraction history. Some
	// SQLite drivers allow nested statements on one connection; the SQLCipher
	// connector rejects that pattern while rows are active. The enclosing
	// transaction remains open, so these checks retain the same currentness
	// snapshot as the source/assertion reads above.
	for _, binding := range bindings {
		var retracted int
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT 1 FROM history_events WHERE event_kind=? AND entity_id=?
		)`, assertionRetractionEventKind, assertionRetractionEntityID(binding.AssertionID, binding.Version)).Scan(&retracted); err != nil {
			return nil, ErrLedgerUnavailable
		}
		if retracted != 0 {
			return nil, ErrDraftEvidenceStale
		}
	}
	return bindings, nil
}

func evidenceCoversInvoiceDate(bindings []evidenceBinding, invoiceDate string) bool {
	if len(bindings) == 0 {
		return false
	}
	parsedInvoiceDate, err := time.Parse("2006-01-02", invoiceDate)
	if err != nil || parsedInvoiceDate.Format("2006-01-02") != invoiceDate {
		return false
	}
	for _, binding := range bindings {
		validFrom := binding.ValidFrom
		if validFrom != "" {
			parsedValidFrom, err := time.Parse("2006-01-02", validFrom)
			if err != nil || parsedValidFrom.Format("2006-01-02") != validFrom || invoiceDate < validFrom {
				return false
			}
		}
		validUntil := binding.ValidUntil
		if validUntil != "" {
			parsedValidUntil, err := time.Parse("2006-01-02", validUntil)
			if err != nil || parsedValidUntil.Format("2006-01-02") != validUntil || invoiceDate >= validUntil {
				return false
			}
		}
		if validFrom != "" && validUntil != "" && validUntil <= validFrom {
			return false
		}
	}
	return true
}

func invoiceDateFromPayload(canonicalPayload []byte) (string, bool) {
	var payload paypalDraftPayload
	if json.Unmarshal(canonicalPayload, &payload) != nil {
		return "", false
	}
	invoiceDate := payload.Detail.InvoiceDate
	parsedInvoiceDate, err := time.Parse("2006-01-02", invoiceDate)
	if err != nil || parsedInvoiceDate.Format("2006-01-02") != invoiceDate {
		return "", false
	}
	return invoiceDate, true
}

func hashEvidenceBindings(bindings []evidenceBinding) (string, error) {
	return HashPayPalDraftEvidenceBindings(bindings)
}

// HashPayPalDraftEvidenceBindings computes the same canonical digest used by
// durable draft approvals. It sorts a copy by assertion ID, matching the
// ledger's evidence query, and rejects incomplete or duplicate references.
func HashPayPalDraftEvidenceBindings(bindings []PayPalDraftEvidenceBinding) (string, error) {
	if len(bindings) == 0 || len(bindings) > maxDraftEvidenceReferences {
		return "", ErrDraftNotReady
	}
	canonicalBindings := append([]PayPalDraftEvidenceBinding(nil), bindings...)
	sort.Slice(canonicalBindings, func(i, j int) bool {
		return canonicalBindings[i].AssertionID < canonicalBindings[j].AssertionID
	})
	for i, binding := range canonicalBindings {
		canonicalBindings[i].Predicate = syntheticPredicateKey(binding.Predicate)
		if binding.AssertionID == "" || binding.Version <= 0 || canonicalBindings[i].Predicate == "" ||
			binding.SourceID == "" || !isSHA256Hex(binding.SourceSHA) ||
			i > 0 && canonicalBindings[i-1].AssertionID == binding.AssertionID {
			return "", ErrDraftNotReady
		}
	}
	canonical, err := json.Marshal(canonicalBindings)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(canonical)
	return hex.EncodeToString(digest[:]), nil
}

func rejectConflictedOrSupersededEvidence(ctx context.Context, tx *sql.Tx, operationID, invoiceDate string) error {
	return rejectConflictedOrSupersededEvidenceAt(ctx, tx, operationID, invoiceDate, time.Now().UTC())
}

func rejectConflictedOrSupersededEvidenceAt(ctx context.Context, tx *sql.Tx, operationID, invoiceDate string, asKnownAt time.Time) error {
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return fmt.Errorf("verify execution history before draft dispatch: %w: %w", ErrDraftNotReady, err)
	}
	if _, err := verifySourceScopeClassificationHistory(ctx, tx); err != nil {
		return fmt.Errorf("verify source classifications before draft dispatch: %w: %w", ErrDraftNotReady, err)
	}
	if _, err := verifySyntheticSessionSourceLinks(ctx, tx); err != nil {
		return fmt.Errorf("verify synthetic source links before draft dispatch: %w: %w", ErrDraftNotReady, err)
	}
	if _, err := verifySyntheticSessionAssertionLinks(ctx, tx); err != nil {
		return fmt.Errorf("verify synthetic assertion links before draft dispatch: %w: %w", ErrDraftNotReady, err)
	}
	if _, err := verifySourceExtractionStatusHistory(ctx, tx); err != nil {
		return fmt.Errorf("verify extraction status before draft dispatch: %w: %w", ErrDraftNotReady, err)
	}
	parsedInvoiceDate, err := time.Parse("2006-01-02", invoiceDate)
	if err != nil || parsedInvoiceDate.Format("2006-01-02") != invoiceDate {
		return ErrDraftNotReady
	}
	if err := rejectBitemporalDraftConflicts(ctx, tx, operationID, invoiceDate, asKnownAt); err != nil {
		return err
	}
	var openConflict int
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM conflicts AS conflict
		JOIN conflict_assertions AS ca ON ca.conflict_id=conflict.conflict_id
		JOIN operation_evidence AS oe ON oe.assertion_id=ca.assertion_id
		WHERE oe.operation_id=? AND conflict.status='open'
		UNION ALL
		SELECT 1 FROM conflicts AS conflict
		JOIN conflict_operations AS co ON co.conflict_id=conflict.conflict_id
		WHERE co.operation_id=? AND conflict.status='open'
	)`, operationID, operationID).Scan(&openConflict)
	if err != nil {
		return fmt.Errorf("read conflict state before draft dispatch: %w", ErrLedgerUnavailable)
	}
	if openConflict != 0 {
		return staleDraftEvidenceError("open_conflict")
	}
	var unresolvedSource int
	err = tx.QueryRowContext(ctx, `WITH candidates AS (
		SELECT source.*,
			COALESCE((SELECT scope.project_id FROM source_scope_events AS scope WHERE scope.source_id=source.source_id ORDER BY scope.version DESC LIMIT 1), source.project_id) AS effective_project_id,
			COALESCE((SELECT scope.agreement_id FROM source_scope_events AS scope WHERE scope.source_id=source.source_id ORDER BY scope.version DESC LIMIT 1), source.agreement_id) AS effective_agreement_id,
			COALESCE((SELECT status.new_state FROM source_extraction_status_events AS status WHERE status.source_id=source.source_id ORDER BY status.version DESC LIMIT 1), source.extraction_state) AS effective_extraction_state
		FROM sources AS source
	)
	SELECT EXISTS(
		SELECT 1 FROM candidates AS candidate
		JOIN assertions AS accepted ON (
			candidate.source_id=accepted.source_id
			OR accepted.project_id=''
			OR candidate.effective_project_id=''
			OR (candidate.effective_project_id=accepted.project_id AND
				(accepted.agreement_id='' OR candidate.effective_agreement_id='' OR candidate.effective_agreement_id=accepted.agreement_id))
		)
		JOIN operation_evidence AS oe ON oe.assertion_id=accepted.assertion_id AND oe.assertion_version=accepted.version
		WHERE oe.operation_id=? AND candidate.effective_extraction_state IN ('pending', 'failed')
	)`, operationID).Scan(&unresolvedSource)
	if err != nil {
		return fmt.Errorf("read matching unresolved sources before draft dispatch: %w", ErrLedgerUnavailable)
	}
	if unresolvedSource != 0 {
		return staleDraftEvidenceError("matching_unresolved_source")
	}
	return nil
}

func hashApprovalEnvelope(approval storedApproval) (string, error) {
	material := struct {
		ApprovalID              string `json:"approval_id"`
		OperationID             string `json:"operation_id"`
		OperationType           string `json:"operation_type"`
		Environment             string `json:"environment"`
		AccountIdentity         string `json:"account_identity"`
		PayloadSHA256           string `json:"payload_sha256"`
		EvidenceSHA256          string `json:"evidence_sha256"`
		PolicyID                string `json:"policy_id"`
		PolicyVersion           int    `json:"policy_version"`
		NonceSHA256             string `json:"nonce_sha256"`
		ExpiresAt               string `json:"expires_at"`
		ApprovedAt              string `json:"approved_at"`
		OwnerActionSHA256       string `json:"owner_action_sha256"`
		OwnerChallengeID        string `json:"owner_challenge_id"`
		OwnerCredentialSHA256   string `json:"owner_credential_sha256"`
		OwnerVerifiedAt         string `json:"owner_verified_at"`
		OwnerChallengeExpiresAt string `json:"owner_challenge_expires_at"`
		OwnerProofSHA256        string `json:"owner_proof_sha256"`
	}{approval.approvalID, approval.operationID, approval.operationType, approval.environment, approval.accountIdentity,
		approval.payloadSHA256, approval.evidenceSHA256, approval.policyID, approval.policyVersion, approval.nonceSHA256,
		approval.expiresAt, approval.approvedAt, approval.ownerActionSHA256, approval.ownerChallengeID,
		approval.ownerCredentialSHA256, approval.ownerVerifiedAt, approval.ownerChallengeExpiresAt, approval.ownerProofSHA256}
	canonical, err := json.Marshal(material)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(canonical)
	return hex.EncodeToString(digest[:]), nil
}

func hashApprovalOwnerActionProof(approvalID string, evidence authority.VerifiedActionEvidence) (string, error) {
	material := struct {
		Domain           string `json:"domain"`
		Version          int    `json:"version"`
		ApprovalID       string `json:"approval_id"`
		ActionSHA256     string `json:"action_sha256"`
		ChallengeID      string `json:"challenge_id"`
		CredentialSHA256 string `json:"credential_sha256"`
		VerifiedAt       string `json:"verified_at"`
		ChallengeExpires string `json:"challenge_expires_at"`
	}{
		"bhg.execution.approval.owner-action-proof", 1, approvalID, evidence.ActionSHA256,
		evidence.ChallengeID, evidence.CredentialSHA256,
		evidence.VerifiedAt.UTC().Format(time.RFC3339Nano), evidence.ExpiresAt.UTC().Format(time.RFC3339Nano),
	}
	return digestJSON(material)
}

func validateApprovalOwnerActionProof(approval storedApproval, operation storedOperation, evidenceSHA256 string) error {
	action := authority.OwnerAction{
		ActionID: "paypal-draft-approval:" + operation.operationID, Operation: operation.operationType,
		AccountIdentity: payPalOperationAccountReference(operation.accountIdentity), PayloadSHA256: operation.payloadSHA256,
		EvidenceSHA256: evidenceSHA256, PolicyID: operation.policyID, PolicyVersion: operation.policyVersion,
	}
	actionSHA256, err := action.DigestSHA256()
	challengeID, challengeErr := hex.DecodeString(approval.ownerChallengeID)
	if err != nil || actionSHA256 != approval.ownerActionSHA256 || !isSHA256Hex(approval.nonceSHA256) ||
		!isSHA256Hex(approval.ownerCredentialSHA256) || challengeErr != nil || len(challengeID) != 16 ||
		!isSHA256Hex(approval.ownerProofSHA256) {
		return ErrExecutionReceiptIntegrity
	}
	verifiedAt, err := time.Parse(time.RFC3339Nano, approval.ownerVerifiedAt)
	if err != nil || verifiedAt.IsZero() {
		return ErrExecutionReceiptIntegrity
	}
	challengeExpiresAt, err := time.Parse(time.RFC3339Nano, approval.ownerChallengeExpiresAt)
	if err != nil || !challengeExpiresAt.After(verifiedAt) || challengeExpiresAt.After(verifiedAt.Add(2*time.Minute)) {
		return ErrExecutionReceiptIntegrity
	}
	approvedAt, err := time.Parse(time.RFC3339Nano, approval.approvedAt)
	if err != nil || approvedAt.Before(verifiedAt) || !approvedAt.Before(challengeExpiresAt) {
		return ErrExecutionReceiptIntegrity
	}
	approvalExpiresAt, err := time.Parse(time.RFC3339Nano, approval.expiresAt)
	if err != nil || !approvalExpiresAt.After(approvedAt) || approvalExpiresAt.After(approvedAt.Add(15*time.Minute)) {
		return ErrExecutionReceiptIntegrity
	}
	evidence := authority.VerifiedActionEvidence{
		ActionSHA256: approval.ownerActionSHA256, ChallengeID: approval.ownerChallengeID,
		CredentialSHA256: approval.ownerCredentialSHA256, VerifiedAt: verifiedAt, ExpiresAt: challengeExpiresAt,
	}
	proofSHA256, err := hashApprovalOwnerActionProof(approval.approvalID, evidence)
	if err != nil || proofSHA256 != approval.ownerProofSHA256 {
		return ErrExecutionReceiptIntegrity
	}
	return nil
}

func draftTotalMinor(items []paypalDraftItem) (int64, error) {
	var total int64
	for _, item := range items {
		if item.Quantity <= 0 || item.UnitAmountMinor <= 0 || item.UnitAmountMinor > math.MaxInt64/item.Quantity {
			return 0, ErrInvalidPayPalDraft
		}
		lineTotal := item.UnitAmountMinor * item.Quantity
		if lineTotal > math.MaxInt64-total {
			return 0, ErrInvalidPayPalDraft
		}
		total += lineTotal
	}
	if total <= 0 {
		return 0, ErrInvalidPayPalDraft
	}
	return total, nil
}

func newExecutionID(prefix string) (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return prefix + "_" + hex.EncodeToString(value[:]), nil
}
