package execution

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	payPalOneDraftProofOperation = "paypal.sandbox.invoice.draft.create_and_same_id_readback_operation_proof"
	payPalOneDraftProofPolicyID  = "paypal-sandbox-one-draft-operation-proof"
	payPalOneDraftProofReceiptNS = "operation-scoped-proof"
)

var payPalOneDraftProofIDPattern = regexp.MustCompile(`^pp1_[a-f0-9]{32}$`)

var (
	ErrPayPalOperationProofBlocked = errors.New("PayPal one-draft operation proof prerequisites are not satisfied")
	ErrPayPalOperationProofConsent = errors.New("fresh exact owner consent is required for this one-draft operation proof")
	ErrPayPalOperationProofExpired = errors.New("PayPal one-draft operation proof plan expired")
	ErrPayPalOperationProofReceipt = errors.New("PayPal one-draft operation proof receipt could not be retained or verified")
	ErrPayPalOperationProofExists  = errors.New("PayPal one-draft operation proof receipt already exists")
)

// PayPalOperationProofPlan is a service-generated, synthetic $1 Sandbox DRAFT
// plan. Returning it does not grant consent or enable ordinary dispatch.
type PayPalOperationProofPlan struct {
	RunID                             string                           `json:"run_id"`
	OperationID                       string                           `json:"operation_id"`
	InvoiceNumber                     string                           `json:"invoice_number"`
	PayloadSHA256                     string                           `json:"payload_sha256"`
	Payload                           json.RawMessage                  `json:"payload"`
	Environment                       string                           `json:"environment"`
	AccountReference                  string                           `json:"account_reference"`
	IdentityCheckID                   string                           `json:"identity_check_id"`
	IdentityAccountType               string                           `json:"identity_account_type"`
	ScopeCheckID                      string                           `json:"scope_check_id"`
	InvoiceReadCheckID                string                           `json:"invoice_read_check_id"`
	Build                             PayPalQualificationBuildIdentity `json:"build"`
	ConsentPhrase                     string                           `json:"consent_phrase"`
	ExpiresAt                         time.Time                        `json:"expires_at"`
	ProviderDraftMayRemain            bool                             `json:"provider_draft_may_remain"`
	MaxPossibleDrafts                 int                              `json:"max_possible_drafts"`
	NormalDispatchEnabled             bool                             `json:"normal_dispatch_enabled"`
	OperationScopedOnly               bool                             `json:"operation_scoped_only"`
	SameUserProcessIsolationQualified bool                             `json:"same_user_process_isolation_qualified"`
	credentialFingerprint             string
	callbackURL                       string
}

// OwnerAction binds WebAuthn user verification to the exact generated plan and
// current protected seller/app evidence.
func (p PayPalOperationProofPlan) OwnerAction() (authority.OwnerAction, error) {
	if !payPalOneDraftProofIDPattern.MatchString(p.RunID) || !operationIDPattern.MatchString(p.OperationID) ||
		!paypalQualificationInvoiceNumberPattern.MatchString(p.InvoiceNumber) || !isSHA256Hex(p.PayloadSHA256) ||
		!isPayPalAccountReference(p.AccountReference) || p.IdentityCheckID == "" || p.ScopeCheckID == "" ||
		p.InvoiceReadCheckID == "" || p.Environment != "sandbox" || p.MaxPossibleDrafts != 1 || p.NormalDispatchEnabled ||
		!p.OperationScopedOnly || p.SameUserProcessIsolationQualified ||
		!isSHA256Hex(p.credentialFingerprint) || p.Build.Commit == "" || !isSHA256Hex(p.Build.ExecutableSHA256) {
		return authority.OwnerAction{}, ErrPayPalOperationProofBlocked
	}
	evidence, err := json.Marshal(struct {
		Domain                            string
		Build                             PayPalQualificationBuildIdentity
		AccountReference                  string
		IdentityCheckID                   string
		ScopeCheckID                      string
		InvoiceReadCheckID                string
		CredentialSHA256                  string
		CallbackURL                       string
		OperationScopedOnly               bool
		SameUserProcessIsolationQualified bool
	}{
		Domain: "bhg.paypal.one-draft-operation-proof.evidence.v1", Build: p.Build,
		AccountReference: p.AccountReference, IdentityCheckID: p.IdentityCheckID,
		ScopeCheckID: p.ScopeCheckID, InvoiceReadCheckID: p.InvoiceReadCheckID,
		CredentialSHA256: p.credentialFingerprint, CallbackURL: p.callbackURL,
		OperationScopedOnly: p.OperationScopedOnly, SameUserProcessIsolationQualified: p.SameUserProcessIsolationQualified,
	})
	if err != nil {
		return authority.OwnerAction{}, ErrPayPalOperationProofBlocked
	}
	evidenceSHA := sha256.Sum256(evidence)
	return authority.OwnerAction{
		ActionID:  "paypal-sandbox-one-draft-proof:" + p.RunID,
		Operation: payPalOneDraftProofOperation, AccountIdentity: p.AccountReference,
		PayloadSHA256: p.PayloadSHA256, EvidenceSHA256: hex.EncodeToString(evidenceSHA[:]),
		PolicyID: payPalOneDraftProofPolicyID, PolicyVersion: 1,
	}, nil
}

// PayPalOperationProofObservation is evidence for this exact operation only.
// It is never merchant-role evidence, a reusable grant, or a normal gate.
type PayPalOperationProofObservation struct {
	Status                            string                           `json:"status"`
	Operation                         string                           `json:"operation"`
	OperationID                       string                           `json:"operation_id"`
	PayloadSHA256                     string                           `json:"payload_sha256"`
	AccountReference                  string                           `json:"account_reference"`
	Build                             PayPalQualificationBuildIdentity `json:"build"`
	ObservedAt                        time.Time                        `json:"observed_at,omitempty"`
	ReusableForOtherOperation         bool                             `json:"reusable_for_other_operation"`
	MerchantRoleQualified             bool                             `json:"merchant_role_qualified"`
	NormalDispatchEnabled             bool                             `json:"normal_dispatch_enabled"`
	OperationScopedOnly               bool                             `json:"operation_scoped_only"`
	SameUserProcessIsolationQualified bool                             `json:"same_user_process_isolation_qualified"`
}

// PayPalOperationProofReceipt is a redacted local summary. It does not expose
// the provider invoice ID, request payload, credentials, or provider body.
type PayPalOperationProofReceipt struct {
	RunID                             string                              `json:"run_id"`
	State                             string                              `json:"state"`
	StopReason                        string                              `json:"stop_reason,omitempty"`
	Environment                       string                              `json:"environment"`
	OperationID                       string                              `json:"operation_id"`
	InvoiceNumber                     string                              `json:"invoice_number"`
	PayloadSHA256                     string                              `json:"payload_sha256"`
	AccountReference                  string                              `json:"account_reference"`
	Build                             PayPalQualificationBuildIdentity    `json:"build"`
	ProviderInvoiceIDSHA256           string                              `json:"provider_invoice_id_sha256,omitempty"`
	ProviderAPIRequests               int                                 `json:"provider_api_requests"`
	ProviderStateChangeAttempted      bool                                `json:"provider_state_change_attempted"`
	CreateHTTPStatus                  int                                 `json:"create_http_status,omitempty"`
	ReadHTTPStatus                    int                                 `json:"read_http_status,omitempty"`
	ReadbackMatches                   *paypalQualificationReadbackMatches `json:"readback_matches,omitempty"`
	ReceiptReference                  string                              `json:"receipt_reference"`
	ReceiptIntegrityVerified          bool                                `json:"receipt_integrity_verified"`
	OperationObservation              PayPalOperationProofObservation     `json:"operation_observation"`
	ReadOnly                          bool                                `json:"read_only"`
	NormalDispatchEnabled             bool                                `json:"normal_dispatch_enabled"`
	MerchantRoleQualified             bool                                `json:"merchant_role_qualified"`
	OperationScopedOnly               bool                                `json:"operation_scoped_only"`
	SameUserProcessIsolationQualified bool                                `json:"same_user_process_isolation_qualified"`
	Finished                          bool                                `json:"finished"`
	UpdatedAt                         time.Time                           `json:"updated_at"`
}

type PayPalOperationProofRuns struct {
	Runs     []PayPalOperationProofReceipt `json:"runs"`
	ReadOnly bool                          `json:"read_only"`
}

// PayPalOperationProofReadCapabilityIssuer creates the request-scoped read
// capability only after this run has received one definitive provider invoice
// ID. The API implementation binds it to the packaged peer and current owner
// session; renderer input never supplies the capability or target.
type PayPalOperationProofReadCapabilityIssuer func(context.Context, string) (context.Context, error)

type preparedPayPalOperationProof struct {
	plan    PayPalOperationProofPlan
	payload []byte
	action  authority.OwnerAction
	build   PayPalQualificationBuildIdentity
	ownerID string
}

// PreparePayPalOperationProof derives readiness, the exact $1 payload, and all
// account/build bindings from the service-owned runtime. The caller supplies
// only synthetic Sandbox account addresses; no readiness fields are accepted.
func (q *PayPalSandboxQualification) PreparePayPalOperationProof(
	ctx context.Context,
	input PayPalQualificationDraftInput,
) (PayPalOperationProofPlan, error) {
	preflight, err := q.preflightOperationProof(ctx)
	if err != nil || !preflight.readiness.Ready || preflight.client == nil {
		return PayPalOperationProofPlan{}, ErrPayPalOperationProofBlocked
	}
	defer preflight.client.clearTransientState()
	if _, err := q.ListPayPalOperationProofs(ctx, 50); err != nil {
		return PayPalOperationProofPlan{}, ErrPayPalOperationProofReceipt
	}
	runID, err := newExecutionID("pp1")
	if err != nil {
		return PayPalOperationProofPlan{}, ErrLedgerUnavailable
	}
	operationID, err := newExecutionID("op")
	if err != nil {
		return PayPalOperationProofPlan{}, ErrLedgerUnavailable
	}
	businessEmail := strings.ToLower(strings.TrimSpace(input.InvoicerEmail))
	personalEmail := strings.ToLower(strings.TrimSpace(input.RecipientEmail))
	if len(businessEmail) > 254 || len(personalEmail) > 254 ||
		!paypalSandboxBusinessEmailPattern.MatchString(businessEmail) || !paypalSandboxPersonalEmailPattern.MatchString(personalEmail) {
		return PayPalOperationProofPlan{}, ErrInvalidPayPalDraft
	}
	invoiceNumber := "BHGQ-" + strings.TrimPrefix(runID, "pp1_")[:16]
	preview, err := BuildPayPalDraftPreview(PayPalDraftPreviewInput{
		OperationID: operationID, InvoiceDate: q.now().Format("2006-01-02"), CurrencyCode: "USD",
		InvoicerGivenName: "Sandbox", InvoicerSurname: "Merchant", InvoicerBusinessName: "BHG Sandbox Merchant",
		InvoicerEmail: businessEmail, RecipientGivenName: "Sandbox", RecipientSurname: "Buyer", RecipientEmail: personalEmail,
		Memo:  "BHG one-draft operation proof fixture " + runID,
		Items: []DraftLineItemPreview{{Name: "Synthetic proof item", Description: "Single owner-consented Sandbox operation", Quantity: 1, UnitAmount: "1.00"}},
	})
	if err != nil {
		return PayPalOperationProofPlan{}, ErrInvalidPayPalDraft
	}
	payload, err := replaceQualificationInvoiceNumber(preview.Payload, invoiceNumber)
	if err != nil {
		return PayPalOperationProofPlan{}, ErrInvalidPayPalDraft
	}
	payloadDigest := sha256.Sum256(payload)
	plan := PayPalOperationProofPlan{
		RunID: runID, OperationID: operationID, InvoiceNumber: invoiceNumber,
		PayloadSHA256: hex.EncodeToString(payloadDigest[:]), Payload: append(json.RawMessage(nil), payload...),
		Environment: "sandbox", AccountReference: preflight.identity.AccountReference,
		IdentityCheckID: preflight.identity.CheckID, IdentityAccountType: preflight.identity.AccountType,
		ScopeCheckID: preflight.scope.CheckID, InvoiceReadCheckID: preflight.operationProofInvoiceReadID,
		Build: preflight.readiness.Build, ConsentPhrase: "CREATE ONE USD 1.00 SANDBOX DRAFT AND READ BACK THAT SAME ID " + runID,
		ExpiresAt: q.now().Add(paypalQualificationPlanLifetime), ProviderDraftMayRemain: true,
		MaxPossibleDrafts: 1, NormalDispatchEnabled: false, OperationScopedOnly: true,
		SameUserProcessIsolationQualified: false,
		credentialFingerprint:             preflight.client.credentialFingerprintValue(), callbackURL: preflight.readiness.CallbackURL,
	}
	action, err := plan.OwnerAction()
	if err != nil {
		return PayPalOperationProofPlan{}, ErrPayPalOperationProofBlocked
	}
	prepared := preparedPayPalOperationProof{
		plan: plan, payload: append([]byte(nil), payload...), action: action,
		build: plan.Build, ownerID: preflight.client.credentialOwnerID,
	}
	q.mu.Lock()
	q.expireOperationProofPlansLocked(q.now())
	if q.operationProofPlans == nil {
		q.operationProofPlans = make(map[string]preparedPayPalOperationProof)
	}
	q.operationProofPlans[runID] = prepared
	q.mu.Unlock()
	return plan, nil
}

// PayPalOperationProofOwnerAction returns the service-stored exact action to
// the owner-challenge handler. It never reads or accepts renderer-supplied evidence.
func (q *PayPalSandboxQualification) PayPalOperationProofOwnerAction(runID string) (authority.OwnerAction, error) {
	if q == nil {
		return authority.OwnerAction{}, ErrPayPalOperationProofExpired
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.expireOperationProofPlansLocked(q.now())
	prepared, ok := q.operationProofPlans[runID]
	if !ok {
		return authority.OwnerAction{}, ErrPayPalOperationProofExpired
	}
	return prepared.action, nil
}

func (q *PayPalSandboxQualification) PayPalOperationProofPlan(runID string) (PayPalOperationProofPlan, error) {
	if q == nil {
		return PayPalOperationProofPlan{}, ErrPayPalOperationProofExpired
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.expireOperationProofPlansLocked(q.now())
	prepared, ok := q.operationProofPlans[runID]
	if !ok {
		return PayPalOperationProofPlan{}, ErrPayPalOperationProofExpired
	}
	plan := prepared.plan
	plan.Payload = append(json.RawMessage(nil), prepared.plan.Payload...)
	return plan, nil
}

func (q *PayPalSandboxQualification) CancelPayPalOperationProof(runID string) {
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if prepared, ok := q.operationProofPlans[runID]; ok {
		clear(prepared.payload)
		clear(prepared.plan.Payload)
		delete(q.operationProofPlans, runID)
	}
}

func (q *PayPalSandboxQualification) expireOperationProofPlansLocked(now time.Time) {
	for runID, prepared := range q.operationProofPlans {
		if !prepared.plan.ExpiresAt.After(now) {
			clear(prepared.payload)
			clear(prepared.plan.Payload)
			delete(q.operationProofPlans, runID)
		}
	}
}

// RunPayPalOperationProof consumes the exact owner proof and plan before any
// network request. It makes one fixed Create and, only after a definitive 201
// response with one exact invoice ID, obtains a short-lived capability and
// makes one GET for that same ID. The GET readback must verify DRAFT and the
// complete payload. It never searches, replays, creates a reusable grant, or
// enters ordinary dispatch.
func (q *PayPalSandboxQualification) RunPayPalOperationProof(
	ctx context.Context,
	runID string,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
	issueReadCapability PayPalOperationProofReadCapabilityIssuer,
) (PayPalOperationProofReceipt, error) {
	if q == nil {
		return PayPalOperationProofReceipt{}, ErrPayPalOperationProofExpired
	}
	q.mu.Lock()
	q.expireOperationProofPlansLocked(q.now())
	prepared, ok := q.operationProofPlans[runID]
	if !ok {
		q.mu.Unlock()
		return PayPalOperationProofReceipt{}, ErrPayPalOperationProofExpired
	}
	if action != prepared.action || !proof.Matches(prepared.action) || !payPalOwnerChallengeIDPattern.MatchString(proof.ChallengeID()) ||
		!isSHA256Hex(proof.CredentialSHA256()) || proof.VerifiedAt().IsZero() || proof.ExpiresAt().IsZero() ||
		proof.VerifiedAt().After(q.now()) || !proof.ExpiresAt().After(proof.VerifiedAt()) || !q.now().Before(proof.ExpiresAt()) ||
		proof.ExpiresAt().Sub(proof.VerifiedAt()) > maxOwnerActionProofLifetime {
		q.mu.Unlock()
		return PayPalOperationProofReceipt{}, ErrPayPalOperationProofConsent
	}
	delete(q.operationProofPlans, runID)
	q.mu.Unlock()
	defer clear(prepared.payload)
	defer clear(prepared.plan.Payload)

	preflight, err := q.preflightOperationProof(ctx)
	if err != nil || !preflight.readiness.Ready || preflight.client == nil {
		return PayPalOperationProofReceipt{}, ErrPayPalOperationProofBlocked
	}
	defer preflight.client.clearTransientState()
	if !operationProofPreflightMatches(prepared, preflight) {
		return PayPalOperationProofReceipt{}, ErrPayPalOperationProofBlocked
	}
	transport := q.newTransport(preflight.client)
	if transport == nil {
		return PayPalOperationProofReceipt{}, ErrPayPalOperationProofBlocked
	}
	writeContext := ctx
	if !preflight.client.testOnlyProviderTransport {
		paypalTransport, ok := transport.(*paypalClient)
		if !ok || paypalTransport != preflight.client {
			return PayPalOperationProofReceipt{}, ErrPayPalOperationProofBlocked
		}
		writeContext, err = q.withPayPalOperationProofWriteCapability(ctx, prepared, proof, preflight.client)
		if err != nil {
			return PayPalOperationProofReceipt{}, ErrPayPalOperationProofBlocked
		}
	}
	receipt, err := newPayPalOperationProofReceipt(q.Root, prepared, proof, q.now())
	if err != nil {
		return PayPalOperationProofReceipt{}, err
	}
	defer func() { _ = receipt.close() }()
	result := PayPalOperationProofReceipt{
		RunID: runID, State: "unknown", Environment: "sandbox", OperationID: prepared.plan.OperationID,
		InvoiceNumber: prepared.plan.InvoiceNumber, PayloadSHA256: prepared.plan.PayloadSHA256,
		AccountReference: prepared.plan.AccountReference, Build: prepared.build,
		ReceiptReference: payPalOperationProofReceiptReference(runID), ReadOnly: true,
		NormalDispatchEnabled: false, MerchantRoleQualified: false, OperationScopedOnly: true,
		SameUserProcessIsolationQualified: false,
		OperationObservation: PayPalOperationProofObservation{
			Status: "not_observed", Operation: payPalOneDraftProofOperation, OperationID: prepared.plan.OperationID,
			PayloadSHA256: prepared.plan.PayloadSHA256, AccountReference: prepared.plan.AccountReference,
			Build: prepared.build, ReusableForOtherOperation: false,
			MerchantRoleQualified: false, NormalDispatchEnabled: false, OperationScopedOnly: true,
			SameUserProcessIsolationQualified: false,
		},
	}
	if err := receipt.append("owner_consent", "accepted", "", nil, 0, "", nil, q.now()); err != nil {
		return result, ErrPayPalOperationProofReceipt
	}
	if err := receipt.append("call_intent", "running", "", &operationProofCall{
		Step: "create", Method: http.MethodPost, Endpoint: paypalInvoicesPath, Attempt: 1,
		ProviderStateChangeAttempted: true,
	}, 0, "", nil, q.now()); err != nil {
		return result, ErrPayPalOperationProofReceipt
	}
	result.ProviderAPIRequests = 1
	result.ProviderStateChangeAttempted = true
	invoice, createStatus, _, createErr := transport.createQualificationDraft(
		writeContext, prepared.plan.OperationID, prepared.plan.InvoiceNumber, prepared.payload, prepared.plan.PayloadSHA256,
	)
	inlineCreateVerified := !invoice.createResponseLinkOnly && invoice.Status == "DRAFT" &&
		invoice.Detail.InvoiceNumber == prepared.plan.InvoiceNumber
	linkOnlyCreateVerified := invoice.createResponseLinkOnly && invoice.Status == "" && invoice.Detail.InvoiceNumber == ""
	createVerified := createErr == nil && createStatus == http.StatusCreated && providerIDPattern.MatchString(invoice.ID) &&
		(inlineCreateVerified || linkOnlyCreateVerified)
	var providerIDSHA string
	if providerIDPattern.MatchString(invoice.ID) {
		providerIDSHA = payPalOperationProofIDFingerprint(invoice.ID)
	}
	createOutcome := "failed"
	if createVerified {
		createOutcome = "passed"
	}
	if err := receipt.append("call_result", createOutcome, "", &operationProofCall{
		Step: "create", Method: http.MethodPost, Endpoint: paypalInvoicesPath, Attempt: 1,
		ProviderStateChangeAttempted: true,
	}, createStatus, providerIDSHA, nil, q.now()); err != nil {
		return result, ErrPayPalOperationProofReceipt
	}
	result.CreateHTTPStatus = createStatus
	if !createVerified {
		result.StopReason = "create_reply_not_definitive_or_not_exact_draft"
		return q.finishPayPalOperationProof(receipt, result, q.now())
	}
	if issueReadCapability == nil {
		result.StopReason = "same_id_invoice_read_capability_unavailable"
		return q.finishPayPalOperationProof(receipt, result, q.now())
	}
	readContext, capabilityErr := issueReadCapability(ctx, invoice.ID)
	if capabilityErr != nil || readContext == nil {
		result.StopReason = "same_id_invoice_read_capability_unavailable"
		return q.finishPayPalOperationProof(receipt, result, q.now())
	}
	if paypalTransport, ok := transport.(*paypalClient); ok {
		readContext, capabilityErr = withPayPalOperationProofReadbackCapability(
			writeContext, readContext, paypalTransport, invoice.ID,
		)
		if capabilityErr != nil || !operationProofReadCapabilityMatches(ctx, readContext, invoice.ID, paypalTransport) {
			result.StopReason = "same_id_invoice_read_capability_unavailable"
			return q.finishPayPalOperationProof(receipt, result, q.now())
		}
	}
	if paypalTransport, ok := transport.(*paypalClient); ok && !operationProofReadCapabilityMatches(
		ctx, readContext, invoice.ID, paypalTransport,
	) {
		result.StopReason = "same_id_invoice_read_capability_unavailable"
		return q.finishPayPalOperationProof(receipt, result, q.now())
	}
	if err := receipt.append("call_intent", "running", "", &operationProofCall{
		Step: "readback", Method: http.MethodGet, Endpoint: paypalInvoicesPath + "/{provider_id}", Attempt: 1,
		ProviderStateChangeAttempted: false,
	}, 0, providerIDSHA, nil, q.now()); err != nil {
		return result, ErrPayPalOperationProofReceipt
	}
	result.ProviderAPIRequests = 2
	matches, readStatus, _, readErr := transport.readQualificationInvoice(readContext, invoice.ID, prepared.payload)
	readOutcome := "failed"
	if readErr == nil && readStatus == http.StatusOK && matches.allMatch() {
		readOutcome = "passed"
	}
	if err := receipt.append("call_result", readOutcome, "", &operationProofCall{
		Step: "readback", Method: http.MethodGet, Endpoint: paypalInvoicesPath + "/{provider_id}", Attempt: 1,
		ProviderStateChangeAttempted: false,
	}, readStatus, providerIDSHA, &matches, q.now()); err != nil {
		return result, ErrPayPalOperationProofReceipt
	}
	result.ReadHTTPStatus = readStatus
	result.ProviderInvoiceIDSHA256 = providerIDSHA
	result.ReadbackMatches = &matches
	if readOutcome != "passed" {
		result.StopReason = "same_id_readback_unavailable_or_mismatched"
		return q.finishPayPalOperationProof(receipt, result, q.now())
	}
	result.State = "verified"
	result.StopReason = "one_consented_create_and_same_id_readback_verified"
	result.OperationObservation.Status = "observed_for_this_exact_operation_only"
	result.OperationObservation.ObservedAt = q.now().UTC()
	return q.finishPayPalOperationProof(receipt, result, q.now())
}

func operationProofReadCapabilityMatches(ctx, readContext context.Context, invoiceID string, client *paypalClient) bool {
	originalPeer, originalOK := verifiedtransport.PackagedBrokerPipeClientFromContext(ctx)
	readPeer, readOK := verifiedtransport.PackagedBrokerPipeClientFromContext(readContext)
	return originalOK && readOK && originalPeer == readPeer && client != nil &&
		client.requireProtectedReadCapability(readContext, PayPalProtectedInvoiceRead, invoiceID) == nil
}

const maxOwnerActionProofLifetime = 5 * time.Minute

func operationProofPreflightMatches(prepared preparedPayPalOperationProof, current qualificationPreflight) bool {
	return current.readiness.Build == prepared.build && current.readiness.CallbackURL == prepared.plan.callbackURL &&
		current.identity.CheckID == prepared.plan.IdentityCheckID &&
		current.identity.AccountReference == prepared.plan.AccountReference &&
		current.identity.AccountType == prepared.plan.IdentityAccountType &&
		current.scope.CheckID == prepared.plan.ScopeCheckID &&
		current.operationProofInvoiceReadID == prepared.plan.InvoiceReadCheckID &&
		current.client.credentialFingerprintValue() == prepared.plan.credentialFingerprint
}

func (q *PayPalSandboxQualification) finishPayPalOperationProof(
	receipt *payPalOperationProofReceiptWriter,
	result PayPalOperationProofReceipt,
	now time.Time,
) (PayPalOperationProofReceipt, error) {
	if result.State != "verified" {
		result.State = "unknown"
	}
	if err := receipt.append("run_finished", result.State, result.StopReason, nil,
		result.CreateHTTPStatus, result.ProviderInvoiceIDSHA256, result.ReadbackMatches, now); err != nil {
		return result, ErrPayPalOperationProofReceipt
	}
	if err := receipt.close(); err != nil {
		return result, ErrPayPalOperationProofReceipt
	}
	if err := verifyPayPalOperationProofReceipt(receipt.path, result.RunID); err != nil {
		return result, ErrPayPalOperationProofReceipt
	}
	result.ReceiptIntegrityVerified = true
	result.UpdatedAt = now.UTC()
	result.Finished = true
	return result, nil
}

func (q *PayPalSandboxQualification) ListPayPalOperationProofs(ctx context.Context, limit int) (PayPalOperationProofRuns, error) {
	if q == nil || q.Root == "" {
		return PayPalOperationProofRuns{}, ErrPayPalOperationProofReceipt
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	root := filepath.Join(q.Root, payPalOneDraftProofReceiptNS, "runs")
	for _, directory := range []string{q.Root, filepath.Join(q.Root, payPalOneDraftProofReceiptNS), root} {
		info, err := os.Lstat(directory)
		if errors.Is(err, os.ErrNotExist) {
			return PayPalOperationProofRuns{Runs: []PayPalOperationProofReceipt{}, ReadOnly: true}, nil
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return PayPalOperationProofRuns{}, ErrPayPalOperationProofReceipt
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return PayPalOperationProofRuns{}, ErrPayPalOperationProofReceipt
	}
	runs := make([]PayPalOperationProofReceipt, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return PayPalOperationProofRuns{}, err
		}
		if !payPalOneDraftProofIDPattern.MatchString(entry.Name()) {
			continue
		}
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return PayPalOperationProofRuns{}, ErrPayPalOperationProofReceipt
		}
		summary, err := q.ReadPayPalOperationProof(ctx, entry.Name())
		if err != nil {
			return PayPalOperationProofRuns{}, err
		}
		runs = append(runs, summary)
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].UpdatedAt.After(runs[j].UpdatedAt) })
	if len(runs) > limit {
		runs = runs[:limit]
	}
	return PayPalOperationProofRuns{Runs: runs, ReadOnly: true}, nil
}

func (q *PayPalSandboxQualification) ReadPayPalOperationProof(ctx context.Context, runID string) (PayPalOperationProofReceipt, error) {
	if q == nil || q.Root == "" || !payPalOneDraftProofIDPattern.MatchString(runID) {
		return PayPalOperationProofReceipt{}, ErrPayPalOperationProofReceipt
	}
	if err := ctx.Err(); err != nil {
		return PayPalOperationProofReceipt{}, err
	}
	path := filepath.Join(q.Root, payPalOneDraftProofReceiptNS, "runs", runID, "receipt.jsonl")
	for _, directory := range []string{q.Root, filepath.Join(q.Root, payPalOneDraftProofReceiptNS),
		filepath.Join(q.Root, payPalOneDraftProofReceiptNS, "runs"), filepath.Dir(path)} {
		info, err := os.Lstat(directory)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return PayPalOperationProofReceipt{}, ErrPayPalOperationProofReceipt
		}
	}
	if err := verifyPayPalOperationProofReceipt(path, runID); err != nil {
		return PayPalOperationProofReceipt{}, err
	}
	events, err := readPayPalOperationProofReceipt(path)
	if err != nil {
		return PayPalOperationProofReceipt{}, err
	}
	return summarizePayPalOperationProofReceipt(runID, events), nil
}

type operationProofCall struct {
	Step                         string
	Method                       string
	Endpoint                     string
	Attempt                      int
	ProviderStateChangeAttempted bool
}

type payPalOperationProofEvent struct {
	SchemaVersion                     int                                 `json:"schema_version"`
	Sequence                          int                                 `json:"sequence"`
	RunID                             string                              `json:"run_id"`
	Event                             string                              `json:"event"`
	State                             string                              `json:"state"`
	StopReason                        string                              `json:"stop_reason,omitempty"`
	Environment                       string                              `json:"environment"`
	Operation                         string                              `json:"operation"`
	OperationID                       string                              `json:"operation_id"`
	InvoiceNumber                     string                              `json:"invoice_number"`
	PayloadSHA256                     string                              `json:"payload_sha256"`
	AccountReference                  string                              `json:"account_reference"`
	Build                             PayPalQualificationBuildIdentity    `json:"build"`
	CredentialFingerprintSHA256       string                              `json:"credential_fingerprint_sha256"`
	IdentityCheckID                   string                              `json:"identity_check_id"`
	ScopeCheckID                      string                              `json:"scope_check_id"`
	InvoiceReadCheckID                string                              `json:"invoice_read_check_id"`
	OwnerActionSHA256                 string                              `json:"owner_action_sha256"`
	OwnerChallengeID                  string                              `json:"owner_challenge_id"`
	OwnerCredentialSHA256             string                              `json:"owner_credential_sha256"`
	OwnerVerifiedAt                   time.Time                           `json:"owner_verified_at"`
	Step                              string                              `json:"step,omitempty"`
	Method                            string                              `json:"method,omitempty"`
	Endpoint                          string                              `json:"endpoint,omitempty"`
	Attempt                           int                                 `json:"attempt,omitempty"`
	HTTPStatus                        int                                 `json:"http_status,omitempty"`
	ProviderInvoiceIDSHA256           string                              `json:"provider_invoice_id_sha256,omitempty"`
	ReadbackMatches                   *paypalQualificationReadbackMatches `json:"readback_matches,omitempty"`
	ProviderStateChangeAttempted      bool                                `json:"provider_state_change_attempted"`
	OperationScopedOnly               bool                                `json:"operation_scoped_only"`
	SameUserProcessIsolationQualified bool                                `json:"same_user_process_isolation_qualified"`
	OccurredAt                        time.Time                           `json:"occurred_at"`
	PreviousDigest                    string                              `json:"previous_digest"`
	Digest                            string                              `json:"digest"`
}

type payPalOperationProofReceiptWriter struct {
	file        *os.File
	path        string
	base        payPalOperationProofEvent
	sequence    int
	previousSHA string
}

func newPayPalOperationProofReceiptWriter(root string, prepared preparedPayPalOperationProof, proof authority.VerifiedOwnerAction, now time.Time) (*payPalOperationProofReceiptWriter, error) {
	if root == "" || !payPalOneDraftProofIDPattern.MatchString(prepared.plan.RunID) || !isSHA256Hex(proof.CredentialSHA256()) {
		return nil, ErrPayPalOperationProofReceipt
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, ErrPayPalOperationProofReceipt
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return nil, ErrPayPalOperationProofReceipt
	}
	proofRoot := filepath.Join(root, payPalOneDraftProofReceiptNS)
	for _, directory := range []string{proofRoot, filepath.Join(proofRoot, "runs")} {
		if err := os.Mkdir(directory, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, ErrPayPalOperationProofReceipt
		}
		info, err := os.Lstat(directory)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, ErrPayPalOperationProofReceipt
		}
	}
	runDirectory := filepath.Join(proofRoot, "runs", prepared.plan.RunID)
	if err := os.Mkdir(runDirectory, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, ErrPayPalOperationProofExists
		}
		return nil, ErrPayPalOperationProofReceipt
	}
	path := filepath.Join(runDirectory, "receipt.jsonl")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, ErrPayPalOperationProofReceipt
	}
	base := payPalOperationProofEvent{
		SchemaVersion: 1, RunID: prepared.plan.RunID, Environment: "sandbox",
		Operation: payPalOneDraftProofOperation, OperationID: prepared.plan.OperationID,
		InvoiceNumber: prepared.plan.InvoiceNumber, PayloadSHA256: prepared.plan.PayloadSHA256,
		AccountReference: prepared.plan.AccountReference, Build: prepared.build,
		CredentialFingerprintSHA256: prepared.plan.credentialFingerprint,
		IdentityCheckID:             prepared.plan.IdentityCheckID, ScopeCheckID: prepared.plan.ScopeCheckID,
		InvoiceReadCheckID: prepared.plan.InvoiceReadCheckID,
		OwnerActionSHA256:  proof.ActionSHA256(), OwnerChallengeID: proof.ChallengeID(),
		OwnerCredentialSHA256: proof.CredentialSHA256(), OwnerVerifiedAt: proof.VerifiedAt().UTC(),
		OperationScopedOnly: true, SameUserProcessIsolationQualified: false, OccurredAt: now.UTC(),
	}
	return &payPalOperationProofReceiptWriter{file: file, path: path, base: base}, nil
}

func newPayPalOperationProofReceipt(root string, prepared preparedPayPalOperationProof, proof authority.VerifiedOwnerAction, now time.Time) (*payPalOperationProofReceiptWriter, error) {
	return newPayPalOperationProofReceiptWriter(root, prepared, proof, now)
}

func (r *payPalOperationProofReceiptWriter) append(
	event, state, stopReason string,
	call *operationProofCall,
	status int,
	providerIDSHA string,
	matches *paypalQualificationReadbackMatches,
	now time.Time,
) error {
	if r == nil || r.file == nil {
		return ErrPayPalOperationProofReceipt
	}
	entry := r.base
	entry.Sequence = r.sequence + 1
	entry.Event, entry.State, entry.StopReason = event, state, stopReason
	entry.HTTPStatus, entry.ProviderInvoiceIDSHA256 = status, providerIDSHA
	entry.ReadbackMatches = matches
	entry.OccurredAt = now.UTC()
	if call != nil {
		entry.Step, entry.Method, entry.Endpoint = call.Step, call.Method, call.Endpoint
		entry.Attempt, entry.ProviderStateChangeAttempted = call.Attempt, call.ProviderStateChangeAttempted
	}
	entry.PreviousDigest = r.previousSHA
	entry.Digest = ""
	canonical, err := json.Marshal(entry)
	if err != nil {
		return ErrPayPalOperationProofReceipt
	}
	digest := sha256.Sum256(canonical)
	entry.Digest = hex.EncodeToString(digest[:])
	line, err := json.Marshal(entry)
	if err != nil {
		return ErrPayPalOperationProofReceipt
	}
	line = append(line, '\n')
	if n, err := r.file.Write(line); err != nil || n != len(line) || r.file.Sync() != nil {
		return ErrPayPalOperationProofReceipt
	}
	r.sequence, r.previousSHA = entry.Sequence, entry.Digest
	return nil
}

func (r *payPalOperationProofReceiptWriter) close() error {
	if r == nil || r.file == nil {
		return nil
	}
	err := r.file.Close()
	r.file = nil
	if err != nil {
		return ErrPayPalOperationProofReceipt
	}
	return nil
}

func readPayPalOperationProofReceipt(path string) ([]payPalOperationProofEvent, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, ErrPayPalOperationProofReceipt
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, ErrPayPalOperationProofReceipt
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, ErrPayPalOperationProofReceipt
	}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 64<<10)
	events := []payPalOperationProofEvent{}
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		var entry payPalOperationProofEvent
		if strictjson.Decode(line, &entry) != nil {
			return nil, ErrPayPalOperationProofReceipt
		}
		events = append(events, entry)
	}
	if scanner.Err() != nil || len(events) == 0 {
		return nil, ErrPayPalOperationProofReceipt
	}
	return events, nil
}

func verifyPayPalOperationProofReceipt(path, expectedRunID string) error {
	if !payPalOneDraftProofIDPattern.MatchString(expectedRunID) {
		return ErrPayPalOperationProofReceipt
	}
	events, err := readPayPalOperationProofReceipt(path)
	if err != nil {
		return err
	}
	base := events[0]
	previous := ""
	createIntent, createResult, readIntent, readResult, finished := false, false, false, false, false
	createPassed, readPassed := false, false
	providerIDSHA := ""
	for index, entry := range events {
		if entry.SchemaVersion != 1 || entry.Sequence != index+1 || entry.RunID != expectedRunID ||
			entry.Environment != "sandbox" || entry.Operation != payPalOneDraftProofOperation ||
			!entry.OperationScopedOnly || entry.SameUserProcessIsolationQualified ||
			!operationIDPattern.MatchString(entry.OperationID) || !paypalQualificationInvoiceNumberPattern.MatchString(entry.InvoiceNumber) ||
			!isSHA256Hex(entry.PayloadSHA256) || !isPayPalAccountReference(entry.AccountReference) ||
			entry.Build.Commit == "" || !isSHA256Hex(entry.Build.ExecutableSHA256) ||
			!isSHA256Hex(entry.CredentialFingerprintSHA256) || !isSHA256Hex(entry.OwnerActionSHA256) ||
			!payPalOwnerChallengeIDPattern.MatchString(entry.OwnerChallengeID) || !isSHA256Hex(entry.OwnerCredentialSHA256) ||
			entry.OwnerVerifiedAt.IsZero() || entry.OccurredAt.IsZero() || entry.PreviousDigest != previous ||
			!isSHA256Hex(entry.Digest) || finished {
			return ErrPayPalOperationProofReceipt
		}
		if entry.OperationID != base.OperationID || entry.InvoiceNumber != base.InvoiceNumber || entry.PayloadSHA256 != base.PayloadSHA256 ||
			entry.AccountReference != base.AccountReference || entry.Build != base.Build ||
			entry.CredentialFingerprintSHA256 != base.CredentialFingerprintSHA256 || entry.IdentityCheckID != base.IdentityCheckID ||
			entry.ScopeCheckID != base.ScopeCheckID || entry.InvoiceReadCheckID != base.InvoiceReadCheckID ||
			entry.OwnerActionSHA256 != base.OwnerActionSHA256 || entry.OwnerChallengeID != base.OwnerChallengeID ||
			entry.OwnerCredentialSHA256 != base.OwnerCredentialSHA256 || !entry.OwnerVerifiedAt.Equal(base.OwnerVerifiedAt) {
			return ErrPayPalOperationProofReceipt
		}
		switch entry.Event {
		case "owner_consent":
			if index != 0 || entry.State != "accepted" {
				return ErrPayPalOperationProofReceipt
			}
		case "call_intent":
			if entry.State != "running" || entry.Attempt != 1 || entry.ReadbackMatches != nil {
				return ErrPayPalOperationProofReceipt
			}
			switch entry.Step {
			case "create":
				if createIntent || readIntent || entry.ProviderInvoiceIDSHA256 != "" || entry.Method != http.MethodPost || entry.Endpoint != paypalInvoicesPath || !entry.ProviderStateChangeAttempted {
					return ErrPayPalOperationProofReceipt
				}
				createIntent = true
			case "readback":
				if !createPassed || readIntent || entry.ProviderInvoiceIDSHA256 != providerIDSHA || entry.Method != http.MethodGet || entry.Endpoint != paypalInvoicesPath+"/{provider_id}" ||
					entry.ProviderStateChangeAttempted || !isSHA256Hex(providerIDSHA) {
					return ErrPayPalOperationProofReceipt
				}
				readIntent = true
			default:
				return ErrPayPalOperationProofReceipt
			}
		case "call_result":
			if entry.Attempt != 1 || (entry.State != "passed" && entry.State != "failed") {
				return ErrPayPalOperationProofReceipt
			}
			switch entry.Step {
			case "create":
				if !createIntent || createResult || entry.Method != http.MethodPost || entry.Endpoint != paypalInvoicesPath || !entry.ProviderStateChangeAttempted {
					return ErrPayPalOperationProofReceipt
				}
				createResult, createPassed = true, entry.State == "passed"
				if createPassed && (entry.HTTPStatus != http.StatusCreated || !isSHA256Hex(entry.ProviderInvoiceIDSHA256)) {
					return ErrPayPalOperationProofReceipt
				}
				providerIDSHA = entry.ProviderInvoiceIDSHA256
			case "readback":
				if !readIntent || readResult || entry.Method != http.MethodGet || entry.Endpoint != paypalInvoicesPath+"/{provider_id}" ||
					entry.ProviderStateChangeAttempted || entry.ProviderInvoiceIDSHA256 != providerIDSHA || entry.ReadbackMatches == nil {
					return ErrPayPalOperationProofReceipt
				}
				readResult, readPassed = true, entry.State == "passed" && entry.HTTPStatus == http.StatusOK && entry.ReadbackMatches.allMatch()
				if (entry.State == "passed") != readPassed {
					return ErrPayPalOperationProofReceipt
				}
			default:
				return ErrPayPalOperationProofReceipt
			}
		case "run_finished":
			if index != len(events)-1 || (entry.State != "verified" && entry.State != "unknown") {
				return ErrPayPalOperationProofReceipt
			}
			if !createIntent || !createResult || entry.State == "verified" && (!createPassed || !readPassed || !readResult) {
				return ErrPayPalOperationProofReceipt
			}
			finished = true
		default:
			return ErrPayPalOperationProofReceipt
		}
		storedDigest := entry.Digest
		entry.Digest = ""
		canonical, err := json.Marshal(entry)
		if err != nil {
			return ErrPayPalOperationProofReceipt
		}
		digest := sha256.Sum256(canonical)
		if subtle.ConstantTimeCompare([]byte(storedDigest), []byte(hex.EncodeToString(digest[:]))) != 1 {
			return ErrPayPalOperationProofReceipt
		}
		previous = storedDigest
	}
	return nil
}

func summarizePayPalOperationProofReceipt(runID string, events []payPalOperationProofEvent) PayPalOperationProofReceipt {
	first := events[0]
	summary := PayPalOperationProofReceipt{
		RunID: runID, State: "not_started", Environment: "sandbox", OperationID: first.OperationID,
		InvoiceNumber: first.InvoiceNumber, PayloadSHA256: first.PayloadSHA256,
		AccountReference: first.AccountReference, Build: first.Build,
		ReceiptReference: payPalOperationProofReceiptReference(runID), ReceiptIntegrityVerified: true,
		ReadOnly: true, NormalDispatchEnabled: false, MerchantRoleQualified: false,
		OperationScopedOnly: true, SameUserProcessIsolationQualified: false,
		OperationObservation: PayPalOperationProofObservation{
			Status: "not_observed", Operation: payPalOneDraftProofOperation, OperationID: first.OperationID,
			PayloadSHA256: first.PayloadSHA256, AccountReference: first.AccountReference,
			Build: first.Build, ReusableForOtherOperation: false,
			MerchantRoleQualified: false, NormalDispatchEnabled: false, OperationScopedOnly: true,
			SameUserProcessIsolationQualified: false,
		},
	}
	createIntent, createResult := false, false
	for _, event := range events {
		if event.OccurredAt.After(summary.UpdatedAt) {
			summary.UpdatedAt = event.OccurredAt.UTC()
		}
		switch event.Event {
		case "call_intent":
			summary.ProviderAPIRequests++
			summary.ProviderStateChangeAttempted = summary.ProviderStateChangeAttempted || event.ProviderStateChangeAttempted
			if event.Step == "create" {
				createIntent = true
			}
		case "call_result":
			if event.Step == "create" {
				createResult = true
				summary.CreateHTTPStatus = event.HTTPStatus
				summary.ProviderInvoiceIDSHA256 = event.ProviderInvoiceIDSHA256
			}
			if event.Step == "readback" {
				summary.ReadHTTPStatus = event.HTTPStatus
				summary.ReadbackMatches = event.ReadbackMatches
			}
		case "run_finished":
			summary.State, summary.StopReason, summary.Finished = event.State, event.StopReason, true
			if event.State == "verified" {
				summary.OperationObservation.Status = "observed_for_this_exact_operation_only"
				summary.OperationObservation.ObservedAt = event.OccurredAt.UTC()
			}
		}
	}
	if !summary.Finished && createIntent {
		summary.State = "unknown"
		summary.StopReason = "create_may_have_reached_provider_without_terminal_receipt"
	} else if !summary.Finished && createResult {
		summary.State = "unknown"
		summary.StopReason = "operation_interrupted_before_terminal_receipt"
	}
	return summary
}

func payPalOperationProofReceiptReference(runID string) string {
	return "paypal-sandbox-operation-proof:" + runID
}

func payPalOperationProofIDFingerprint(providerID string) string {
	digest := sha256.Sum256([]byte(providerID))
	return hex.EncodeToString(digest[:])
}
