package execution

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	paypalQualificationPlanLifetime = 5 * time.Minute
	paypalQualificationRunLimit     = 2 * time.Minute
	paypalQualificationNotObserved  = "not_observed"
	paypalQualificationInconclusive = "inconclusive"
	paypalQualificationObserved     = "observed"
	paypalQualificationDirectMode   = "direct_app_credentials_without_partner_attribution"
	paypalQualificationOperation    = "invoice.draft.create"
	paypalQualificationRoleMissing  = "not_exposed_by_paypal_identity_api"
)

var (
	ErrPayPalQualificationBlocked       = errors.New("PayPal Sandbox qualification prerequisites are not satisfied")
	ErrPayPalQualificationConfirmation  = errors.New("exact per-run owner confirmation is required")
	ErrPayPalQualificationPlanExpired   = errors.New("PayPal Sandbox qualification plan expired; prepare and review a new plan")
	ErrPayPalQualificationReceipt       = errors.New("PayPal Sandbox qualification receipt could not be retained")
	ErrPayPalQualificationAlreadyExists = errors.New("PayPal Sandbox qualification run already exists")
)

var (
	paypalSandboxBusinessEmailPattern = regexp.MustCompile(`^sb-[a-z0-9]+@business\.example\.com$`)
	paypalSandboxPersonalEmailPattern = regexp.MustCompile(`^sb-[a-z0-9]+@personal\.example\.com$`)
)

// PayPalQualificationDraftInput identifies generated PayPal Sandbox accounts.
// The remaining fixture fields are built by BHG and are never caller-provided.
type PayPalQualificationDraftInput struct {
	InvoicerEmail  string `json:"invoicer_email"`
	RecipientEmail string `json:"recipient_email"`
}

// PayPalQualificationBuildIdentity pins the source commit and executable used for a qualification run.
type PayPalQualificationBuildIdentity struct {
	Commit             string `json:"commit"`
	Modified           bool   `json:"modified"`
	ExecutableSHA256   string `json:"executable_sha256"`
	APIContractVersion int    `json:"api_contract_version"`
}

// PayPalQualificationReadiness reports local preconditions without contacting PayPal.
type PayPalQualificationReadiness struct {
	Ready                   bool                             `json:"ready"`
	Configured              bool                             `json:"configured"`
	LedgerIntegrityVerified bool                             `json:"ledger_integrity_verified"`
	LedgerQuarantined       bool                             `json:"ledger_quarantined"`
	CallbackURL             string                           `json:"callback_url"`
	RedirectConfigured      bool                             `json:"redirect_configured"`
	AccountReference        string                           `json:"account_reference,omitempty"`
	IdentityCheckID         string                           `json:"identity_check_id,omitempty"`
	IdentityVerified        bool                             `json:"identity_verified"`
	IdentityAccountType     string                           `json:"identity_account_type,omitempty"`
	ScopeCheckID            string                           `json:"scope_check_id,omitempty"`
	InvoiceRead             bool                             `json:"invoice_read"`
	InvoiceManage           bool                             `json:"invoice_manage"`
	InvoiceReadCheckID      string                           `json:"invoice_read_check_id,omitempty"`
	InvoiceReadAccessible   bool                             `json:"invoice_read_accessible"`
	InvoiceReadCollision    bool                             `json:"invoice_read_collision"`
	Build                   PayPalQualificationBuildIdentity `json:"build"`
	Blockers                []string                         `json:"blockers"`
}

// PayPalSandboxQualificationPlan contains the transient exact request awaiting owner confirmation.
type PayPalSandboxQualificationPlan struct {
	RunID                  string          `json:"run_id"`
	OperationID            string          `json:"operation_id"`
	InvoiceNumber          string          `json:"invoice_number"`
	PayloadSHA256          string          `json:"payload_sha256"`
	Payload                json.RawMessage `json:"payload"`
	CallbackURL            string          `json:"callback_url"`
	AccountReference       string          `json:"account_reference"`
	IdentityCheckID        string          `json:"identity_check_id"`
	IdentityAccountType    string          `json:"identity_account_type"`
	ScopeCheckID           string          `json:"scope_check_id"`
	InvoiceReadCheckID     string          `json:"invoice_read_check_id"`
	ConfirmationPhrase     string          `json:"confirmation_phrase"`
	ExpiresAt              time.Time       `json:"expires_at"`
	ProviderDraftMayRemain bool            `json:"provider_draft_may_remain"`
	MaxPossibleDrafts      int             `json:"max_possible_drafts"`
	DispatchEnabled        bool            `json:"normal_dispatch_enabled"`
}

// PayPalSandboxQualificationConfirmation binds the owner's consent to one exact transient plan.
type PayPalSandboxQualificationConfirmation struct {
	OwnerConfirmed     bool   `json:"owner_confirmed"`
	RunID              string `json:"run_id"`
	AccountReference   string `json:"account_reference"`
	IdentityCheckID    string `json:"identity_check_id"`
	CallbackURL        string `json:"callback_url"`
	PayloadSHA256      string `json:"payload_sha256"`
	ConfirmationPhrase string `json:"confirmation_phrase"`
}

// PayPalSandboxQualificationStep is a redacted observation from one bounded invoice API step.
type PayPalSandboxQualificationStep struct {
	Name            string                              `json:"name"`
	Outcome         string                              `json:"outcome"`
	Attempts        int                                 `json:"attempts"`
	DurationMS      int64                               `json:"duration_ms"`
	HTTPStatus      int                                 `json:"http_status,omitempty"`
	ResultCount     int                                 `json:"result_count,omitempty"`
	ResponseSHA256  string                              `json:"response_sha256,omitempty"`
	ReadbackMatches *paypalQualificationReadbackMatches `json:"readback_matches,omitempty"`
	SameProviderID  *bool                               `json:"same_provider_id,omitempty"`
}

// PayPalSandboxCapabilityObservation records a narrowly observed Sandbox
// operation capability. It is not a merchant-role proof or a dispatch grant.
type PayPalSandboxCapabilityObservation struct {
	Status                      string `json:"status"`
	IntegrationMode             string `json:"integration_mode"`
	Operation                   string `json:"operation"`
	OperationID                 string `json:"operation_id,omitempty"`
	PayloadSHA256               string `json:"payload_sha256,omitempty"`
	IdentityAccountType         string `json:"identity_account_type,omitempty"`
	AccountReference            string `json:"account_reference,omitempty"`
	CredentialFingerprintSHA256 string `json:"credential_fingerprint_sha256,omitempty"`
	IdentityCheckID             string `json:"identity_check_id,omitempty"`
	ScopeCheckID                string `json:"scope_check_id,omitempty"`
	InvoiceReadCheckID          string `json:"invoice_read_check_id,omitempty"`
	ReceiptReference            string `json:"receipt_reference,omitempty"`
	EvidenceSHA256              string `json:"evidence_sha256,omitempty"`
	MerchantRoleEvidence        string `json:"merchant_role_evidence"`
	MerchantRoleQualified       bool   `json:"merchant_role_qualified"`
}

// PayPalSandboxQualificationResult contains the outcome of one confirmed qualification run.
type PayPalSandboxQualificationResult struct {
	RunID                        string                             `json:"run_id"`
	State                        string                             `json:"state"`
	StopReason                   string                             `json:"stop_reason,omitempty"`
	InvoiceAPICalls              int                                `json:"invoice_api_calls"`
	ProviderStateChangeAttempted bool                               `json:"provider_state_change_attempted"`
	NormalDispatchEnabled        bool                               `json:"normal_dispatch_enabled"`
	AdapterGate                  string                             `json:"adapter_gate"`
	MaxPossibleDrafts            int                                `json:"max_possible_drafts"`
	ReceiptPathReference         string                             `json:"receipt_reference,omitempty"`
	ReceiptSaved                 bool                               `json:"receipt_saved"`
	CapabilityObservation        PayPalSandboxCapabilityObservation `json:"capability_observation"`
	Steps                        []PayPalSandboxQualificationStep   `json:"steps"`
}

// PayPalSandboxQualificationRunSummary is a read-only summary reconstructed from one local receipt.
type PayPalSandboxQualificationRunSummary struct {
	RunID                        string                             `json:"run_id"`
	State                        string                             `json:"state"`
	StopReason                   string                             `json:"stop_reason,omitempty"`
	OperationID                  string                             `json:"operation_id"`
	InvoiceNumber                string                             `json:"invoice_number"`
	PayloadSHA256                string                             `json:"payload_sha256"`
	AccountReference             string                             `json:"account_reference"`
	Build                        PayPalQualificationBuildIdentity   `json:"build"`
	InvoiceAPICalls              int                                `json:"invoice_api_calls"`
	MaxPossibleDrafts            int                                `json:"max_possible_drafts"`
	ProviderStateChangeAttempted bool                               `json:"provider_state_change_attempted"`
	NormalDispatchEnabled        bool                               `json:"normal_dispatch_enabled"`
	AdapterGate                  string                             `json:"adapter_gate"`
	ReceiptReference             string                             `json:"receipt_reference"`
	ReceiptIntegrityVerified     bool                               `json:"receipt_integrity_verified"`
	CapabilityObservation        PayPalSandboxCapabilityObservation `json:"capability_observation"`
	Finished                     bool                               `json:"finished"`
	UpdatedAt                    time.Time                          `json:"updated_at"`
	Steps                        []PayPalSandboxQualificationStep   `json:"steps"`
}

// PayPalSandboxQualificationRuns contains the bounded, read-only qualification history.
type PayPalSandboxQualificationRuns struct {
	Runs     []PayPalSandboxQualificationRunSummary `json:"runs"`
	ReadOnly bool                                   `json:"read_only"`
}

type qualificationTransport interface {
	searchQualificationInvoices(context.Context, string, bool) (int, []paypalQualificationSearchItem, int, string, error)
	createQualificationDraft(context.Context, string, string, []byte, string) (paypalInvoice, int, string, error)
	readQualificationInvoice(context.Context, string, []byte) (paypalQualificationReadbackMatches, int, string, error)
	replayQualificationDraft(context.Context, string, string, []byte, string, string) (bool, int, string, error)
}

type preparedPayPalQualification struct {
	plan             PayPalSandboxQualificationPlan
	payload          []byte
	credentialSHA256 string
	build            PayPalQualificationBuildIdentity
}

// PayPalSandboxQualification owns a separate, opt-in Sandbox adapter lane. It
// has no reference to the normal dispatcher and cannot change dispatch gates.
type PayPalSandboxQualification struct {
	Ledger                *Ledger
	Root                  string
	APIContractVersion    int
	allowExternalRequests bool

	identityLinker *PayPalSandboxIdentityLinker
	redirectURI    string
	newBuild       func() (PayPalQualificationBuildIdentity, error)
	newTransport   func(*paypalClient) qualificationTransport
	now            func() time.Time

	mu                  sync.Mutex
	plans               map[string]preparedPayPalQualification
	operationProofPlans map[string]preparedPayPalOperationProof
}

// NewPayPalSandboxQualification creates a separate, default-closed Sandbox qualification lane.
func NewPayPalSandboxQualification(ledger *Ledger, root string, apiContractVersion int) *PayPalSandboxQualification {
	return &PayPalSandboxQualification{
		Ledger:              ledger,
		Root:                root,
		APIContractVersion:  apiContractVersion,
		identityLinker:      NewPayPalSandboxIdentityLinker(ledger),
		newBuild:            currentPayPalQualificationBuild,
		newTransport:        func(client *paypalClient) qualificationTransport { return client },
		now:                 func() time.Time { return time.Now().UTC() },
		plans:               make(map[string]preparedPayPalQualification),
		operationProofPlans: make(map[string]preparedPayPalOperationProof),
	}
}

// ConfigureCredentialProvider binds qualification readiness and read-only
// probes to the same service-owned credential store and fixed callback used
// by the packaged PayPal identity workflow. Call during service startup before
// this qualification object is exposed to requests.
func (q *PayPalSandboxQualification) ConfigureCredentialProvider(
	ownerID string,
	provider PayPalSandboxCredentialProvider,
	redirectURI string,
) error {
	if q == nil || q.Ledger == nil {
		return ErrLedgerUnavailable
	}
	linker, err := NewPayPalSandboxIdentityLinkerWithCredentialProviderAt(q.Ledger, ownerID, provider, redirectURI)
	if err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.plans) != 0 || len(q.operationProofPlans) != 0 || (q.identityLinker != nil && q.identityLinker.credentialProvider != nil) {
		return ErrPayPalCredentialProviderUnavailable
	}
	q.identityLinker = linker
	q.redirectURI = redirectURI
	return nil
}

type qualificationPreflight struct {
	readiness                   PayPalQualificationReadiness
	client                      *paypalClient
	identity                    PayPalSandboxAccountIdentityStatus
	scope                       PayPalSandboxScopeStatus
	read                        PayPalSandboxInvoiceReadCheckStatus
	operationProofInvoiceReadID string
}

// Readiness makes no provider request. It checks the current local build,
// callback, receipt integrity, and the latest app/account permission receipts.
func (q *PayPalSandboxQualification) Readiness(ctx context.Context) (PayPalQualificationReadiness, error) {
	preflight, err := q.preflight(ctx)
	if err != nil {
		return PayPalQualificationReadiness{}, err
	}
	return preflight.readiness, nil
}

func (q *PayPalSandboxQualification) preflight(ctx context.Context) (qualificationPreflight, error) {
	if q == nil || q.Ledger == nil || q.Root == "" || q.APIContractVersion < 1 {
		return qualificationPreflight{}, ErrLedgerUnavailable
	}
	q.mu.Lock()
	identityLinker := q.identityLinker
	redirectURI := q.redirectURI
	q.mu.Unlock()
	result := qualificationPreflight{
		readiness: PayPalQualificationReadiness{Blockers: []string{}},
	}
	if !q.allowExternalRequests {
		result.readiness.Blockers = append(result.readiness.Blockers, "same_user_process_isolation_not_qualified")
	}
	if redirectURI != "" {
		result.readiness.CallbackURL = redirectURI
	} else {
		result.readiness.CallbackURL, _ = PayPalSandboxIdentityCallbackURL(currentBHGListenAddress())
	}
	buildIdentity, err := q.newBuild()
	if err != nil {
		result.readiness.Blockers = append(result.readiness.Blockers, "current_build_identity_unavailable")
	} else {
		buildIdentity.APIContractVersion = q.APIContractVersion
		result.readiness.Build = buildIdentity
		if buildIdentity.Commit == "" || buildIdentity.Modified || !isSHA256Hex(buildIdentity.ExecutableSHA256) {
			result.readiness.Blockers = append(result.readiness.Blockers, "qualification_requires_a_clean_pinned_build")
		}
	}
	quarantined, err := q.Ledger.RestoreQuarantined(ctx)
	if err != nil {
		result.readiness.Blockers = append(result.readiness.Blockers, "execution_ledger_state_unavailable")
	} else {
		result.readiness.LedgerQuarantined = quarantined
		if quarantined {
			result.readiness.Blockers = append(result.readiness.Blockers, "execution_ledger_is_quarantined")
		}
	}
	verification, verifyErr := q.Ledger.VerifyExecutionReceiptChain(ctx)
	if verifyErr == nil && verification.Verified {
		result.readiness.LedgerIntegrityVerified = true
	} else {
		result.readiness.Blockers = append(result.readiness.Blockers, "execution_ledger_integrity_check_failed")
	}

	if identityLinker == nil {
		result.readiness.Blockers = append(result.readiness.Blockers, "sandbox_credentials_unavailable")
		return result, nil
	}
	client, redirectURL, clientErr := identityLinker.clientForOwner(ctx)
	if errors.Is(clientErr, ErrPayPalLocalIsolationNotQualified) {
		if q.allowExternalRequests {
			result.readiness.Blockers = append(result.readiness.Blockers, "same_user_process_isolation_not_qualified")
		}
	} else if errors.Is(clientErr, ErrPayPalNotConfigured) {
		result.readiness.Blockers = append(result.readiness.Blockers, "sandbox_credentials_not_configured")
	} else if clientErr != nil {
		result.readiness.Blockers = append(result.readiness.Blockers, "sandbox_configuration_unavailable")
	} else {
		result.client = client
		result.readiness.Configured = true
		if client == nil || client.baseURL != paypalSandboxBaseURL {
			result.readiness.Blockers = append(result.readiness.Blockers, "sandbox_host_not_allowlisted")
		}
		if validPayPalIdentityRedirect(redirectURL, identityLinker.callbackListenAddress()) && result.readiness.CallbackURL == redirectURL {
			result.readiness.RedirectConfigured = true
		} else {
			result.readiness.Blockers = append(result.readiness.Blockers, "exact_loopback_callback_not_configured")
		}
		fingerprint := client.credentialFingerprintValue()
		result.scope, err = q.Ledger.latestPayPalSandboxScopeCheck(ctx, fingerprint)
		if err != nil {
			result.readiness.Blockers = append(result.readiness.Blockers, "current_app_scope_receipt_missing_or_invalid")
		} else {
			result.readiness.ScopeCheckID = result.scope.CheckID
			result.readiness.InvoiceRead = result.scope.InvoiceRead
			result.readiness.InvoiceManage = result.scope.InvoiceManage
			if !result.scope.InvoiceRead || !result.scope.InvoiceManage {
				result.readiness.Blockers = append(result.readiness.Blockers, "invoice_read_and_invoice_manage_scopes_required")
			}
		}
		result.identity, err = q.Ledger.latestPayPalSandboxAccountIdentity(ctx, fingerprint)
		if err != nil {
			result.readiness.Blockers = append(result.readiness.Blockers, "current_sandbox_account_identity_receipt_missing_or_invalid")
		} else {
			result.readiness.AccountReference = result.identity.AccountReference
			result.readiness.IdentityCheckID = result.identity.CheckID
			result.readiness.IdentityVerified = result.identity.VerifiedAccount
			result.readiness.IdentityAccountType = result.identity.AccountType
			if !result.identity.VerifiedAccount {
				result.readiness.Blockers = append(result.readiness.Blockers, "sandbox_account_identity_not_verified")
			}
			if result.identity.AccountType != "BUSINESS" {
				result.readiness.Blockers = append(result.readiness.Blockers, "sandbox_business_account_identity_required")
			}
		}
		result.read, err = q.Ledger.latestPayPalSandboxInvoiceReadCheck(ctx, fingerprint)
		if err != nil {
			result.readiness.Blockers = append(result.readiness.Blockers, "current_invoice_read_endpoint_receipt_missing_or_invalid")
		} else {
			result.readiness.InvoiceReadCheckID = result.read.CheckID
			result.readiness.InvoiceReadAccessible = result.read.EndpointAccessible
			result.readiness.InvoiceReadCollision = result.read.ProbeMatchedExistingInvoice
			if !result.read.EndpointAccessible || result.read.ProbeMatchedExistingInvoice {
				result.readiness.Blockers = append(result.readiness.Blockers, "clean_invoice_read_endpoint_probe_required")
			}
		}
	}
	rootInfo, rootErr := os.Lstat(q.Root)
	if rootErr == nil && (!rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0) {
		result.readiness.Blockers = append(result.readiness.Blockers, "qualification_receipt_root_is_not_a_private_directory")
	} else if rootErr != nil && !errors.Is(rootErr, os.ErrNotExist) {
		result.readiness.Blockers = append(result.readiness.Blockers, "qualification_receipt_root_unavailable")
	}
	if rootErr == nil {
		info, statErr := os.Lstat(filepath.Join(q.Root, "runs"))
		if statErr == nil && (!info.IsDir() || info.Mode()&os.ModeSymlink != 0) {
			result.readiness.Blockers = append(result.readiness.Blockers, "qualification_receipt_root_is_not_a_private_directory")
		} else if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			result.readiness.Blockers = append(result.readiness.Blockers, "qualification_receipt_root_unavailable")
		}
	}
	result.readiness.Ready = len(result.readiness.Blockers) == 0
	return result, nil
}

// Prepare builds and stores a short-lived synthetic request for exact owner review.
func (q *PayPalSandboxQualification) Prepare(ctx context.Context, input PayPalQualificationDraftInput) (PayPalSandboxQualificationPlan, error) {
	preflight, err := q.preflight(ctx)
	if err != nil {
		return PayPalSandboxQualificationPlan{}, err
	}
	if !preflight.readiness.Ready {
		return PayPalSandboxQualificationPlan{}, ErrPayPalQualificationBlocked
	}
	runID, err := newExecutionID("pqr")
	if err != nil {
		return PayPalSandboxQualificationPlan{}, ErrLedgerUnavailable
	}
	operationID, err := newExecutionID("op")
	if err != nil {
		return PayPalSandboxQualificationPlan{}, ErrLedgerUnavailable
	}
	invoiceNumber := "BHGQ-" + strings.TrimPrefix(runID, "pqr_")[:16]
	businessEmail := strings.ToLower(strings.TrimSpace(input.InvoicerEmail))
	personalEmail := strings.ToLower(strings.TrimSpace(input.RecipientEmail))
	if len(businessEmail) > 254 || len(personalEmail) > 254 ||
		!paypalSandboxBusinessEmailPattern.MatchString(businessEmail) || !paypalSandboxPersonalEmailPattern.MatchString(personalEmail) {
		return PayPalSandboxQualificationPlan{}, ErrInvalidPayPalDraft
	}
	previewInput := PayPalDraftPreviewInput{
		OperationID:          operationID,
		InvoiceDate:          q.now().Format("2006-01-02"),
		CurrencyCode:         "USD",
		InvoicerGivenName:    "Sandbox",
		InvoicerSurname:      "Merchant",
		InvoicerBusinessName: "BHG Sandbox Merchant",
		InvoicerEmail:        businessEmail,
		RecipientGivenName:   "Sandbox",
		RecipientSurname:     "Buyer",
		RecipientEmail:       personalEmail,
		Memo:                 "BHG synthetic adapter qualification fixture " + runID,
		Items: []DraftLineItemPreview{{
			Name: "Sandbox qualification item", Description: "Synthetic one-dollar adapter fixture",
			Quantity: 1, UnitAmount: "1.00",
		}},
	}
	preview, err := BuildPayPalDraftPreview(previewInput)
	if err != nil {
		return PayPalSandboxQualificationPlan{}, err
	}
	payload, err := replaceQualificationInvoiceNumber(preview.Payload, invoiceNumber)
	if err != nil {
		return PayPalSandboxQualificationPlan{}, ErrInvalidPayPalDraft
	}
	digest := sha256.Sum256(payload)
	preview.Payload = append(json.RawMessage(nil), payload...)
	preview.CandidateInvoiceNo = invoiceNumber
	preview.PayloadSHA256 = hex.EncodeToString(digest[:])
	preview.ProviderContacted = false
	preview.Reserved = false
	plan := PayPalSandboxQualificationPlan{
		RunID:                  runID,
		OperationID:            operationID,
		InvoiceNumber:          invoiceNumber,
		PayloadSHA256:          preview.PayloadSHA256,
		Payload:                preview.Payload,
		CallbackURL:            preflight.readiness.CallbackURL,
		AccountReference:       preflight.identity.AccountReference,
		IdentityCheckID:        preflight.identity.CheckID,
		IdentityAccountType:    preflight.identity.AccountType,
		ScopeCheckID:           preflight.scope.CheckID,
		InvoiceReadCheckID:     preflight.read.CheckID,
		ConfirmationPhrase:     "RUN SANDBOX QUALIFICATION " + runID,
		ExpiresAt:              q.now().Add(paypalQualificationPlanLifetime),
		ProviderDraftMayRemain: true,
		MaxPossibleDrafts:      2,
		DispatchEnabled:        false,
	}
	prepared := preparedPayPalQualification{
		plan:             plan,
		payload:          append([]byte(nil), payload...),
		credentialSHA256: preflight.client.credentialFingerprintValue(),
		build:            preflight.readiness.Build,
	}
	q.mu.Lock()
	q.expirePlansLocked(q.now())
	q.plans[runID] = prepared
	q.mu.Unlock()
	return plan, nil
}

func replaceQualificationInvoiceNumber(payload []byte, invoiceNumber string) ([]byte, error) {
	if !paypalQualificationInvoiceNumberPattern.MatchString(invoiceNumber) {
		return nil, ErrInvalidPayPalDraft
	}
	var value map[string]json.RawMessage
	if err := json.Unmarshal(payload, &value); err != nil {
		return nil, ErrInvalidPayPalDraft
	}
	var detail map[string]json.RawMessage
	if err := json.Unmarshal(value["detail"], &detail); err != nil {
		return nil, ErrInvalidPayPalDraft
	}
	invoiceNumberBytes, err := json.Marshal(invoiceNumber)
	if err != nil {
		return nil, ErrInvalidPayPalDraft
	}
	detail["invoice_number"] = invoiceNumberBytes
	detailBytes, err := json.Marshal(detail)
	if err != nil {
		return nil, ErrInvalidPayPalDraft
	}
	value["detail"] = detailBytes
	return json.Marshal(value)
}

// Cancel removes one unconsumed in-memory plan and clears its payload bytes.
func (q *PayPalSandboxQualification) Cancel(runID string) {
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if plan, ok := q.plans[runID]; ok {
		clear(plan.payload)
		clear(plan.plan.Payload)
		delete(q.plans, runID)
	}
}

func (q *PayPalSandboxQualification) takePlan(runID string, confirmation PayPalSandboxQualificationConfirmation) (preparedPayPalQualification, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.expirePlansLocked(q.now())
	plan, ok := q.plans[runID]
	if !ok {
		return preparedPayPalQualification{}, ErrPayPalQualificationPlanExpired
	}
	phraseOK := subtle.ConstantTimeCompare([]byte(confirmation.ConfirmationPhrase), []byte(plan.plan.ConfirmationPhrase)) == 1
	confirmed := confirmation.OwnerConfirmed && confirmation.RunID == plan.plan.RunID &&
		confirmation.AccountReference == plan.plan.AccountReference && confirmation.IdentityCheckID == plan.plan.IdentityCheckID &&
		confirmation.CallbackURL == plan.plan.CallbackURL && confirmation.PayloadSHA256 == plan.plan.PayloadSHA256 && phraseOK
	if !confirmed {
		return preparedPayPalQualification{}, ErrPayPalQualificationConfirmation
	}
	delete(q.plans, runID)
	return plan, nil
}

func (q *PayPalSandboxQualification) expirePlansLocked(now time.Time) {
	for id, plan := range q.plans {
		if !plan.plan.ExpiresAt.After(now) {
			clear(plan.payload)
			clear(plan.plan.Payload)
			delete(q.plans, id)
		}
	}
}

func currentPayPalQualificationBuild() (PayPalQualificationBuildIdentity, error) {
	var identity PayPalQualificationBuildIdentity
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return identity, errors.New("build metadata unavailable")
	}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			identity.Commit = setting.Value
		case "vcs.modified":
			identity.Modified = setting.Value != "false"
		}
	}
	executable, err := os.Executable()
	if err != nil {
		return identity, err
	}
	file, err := os.Open(executable)
	if err != nil {
		return identity, err
	}
	defer func() { _ = file.Close() }()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return identity, err
	}
	identity.ExecutableSHA256 = hex.EncodeToString(digest.Sum(nil))
	return identity, nil
}

type paypalQualificationReceiptEvent struct {
	SchemaVersion        int                                 `json:"schema_version"`
	Sequence             int                                 `json:"sequence"`
	RunID                string                              `json:"run_id"`
	Event                string                              `json:"event"`
	State                string                              `json:"state,omitempty"`
	StopReason           string                              `json:"stop_reason,omitempty"`
	Environment          string                              `json:"environment"`
	Commit               string                              `json:"commit"`
	ExecutableSHA256     string                              `json:"executable_sha256"`
	APIContractVersion   int                                 `json:"api_contract_version"`
	OperationID          string                              `json:"operation_id"`
	InvoiceNumber        string                              `json:"invoice_number"`
	PayloadSHA256        string                              `json:"payload_sha256"`
	ClientFingerprint    string                              `json:"client_fingerprint_sha256"`
	AccountReference     string                              `json:"account_reference"`
	IdentityCheckID      string                              `json:"identity_check_id"`
	IdentityAccountType  string                              `json:"identity_account_type,omitempty"`
	IntegrationMode      string                              `json:"integration_mode,omitempty"`
	CapabilityOperation  string                              `json:"capability_operation,omitempty"`
	ScopeCheckID         string                              `json:"scope_check_id"`
	InvoiceReadCheckID   string                              `json:"invoice_read_check_id"`
	CallbackSHA256       string                              `json:"callback_sha256"`
	ConfirmationSHA256   string                              `json:"owner_confirmation_sha256"`
	Step                 string                              `json:"step,omitempty"`
	Method               string                              `json:"method,omitempty"`
	Endpoint             string                              `json:"endpoint,omitempty"`
	Attempt              int                                 `json:"attempt,omitempty"`
	HTTPStatus           int                                 `json:"http_status,omitempty"`
	ResultCount          int                                 `json:"result_count,omitempty"`
	ResponseSHA256       string                              `json:"response_sha256,omitempty"`
	ReadbackMatches      *paypalQualificationReadbackMatches `json:"readback_matches,omitempty"`
	SameProviderID       *bool                               `json:"same_provider_id,omitempty"`
	InvoiceAPICalls      int                                 `json:"invoice_api_calls,omitempty"`
	ProviderWriteAttempt bool                                `json:"provider_state_change_attempted,omitempty"`
	DurationMS           int64                               `json:"duration_ms,omitempty"`
	MaxPossibleDrafts    int                                 `json:"max_possible_drafts,omitempty"`
	OccurredAt           time.Time                           `json:"occurred_at"`
	PreviousDigest       string                              `json:"previous_digest"`
	Digest               string                              `json:"digest"`
}

type paypalQualificationReceipt struct {
	file        *os.File
	path        string
	runID       string
	sequence    int
	previousSHA string
	base        paypalQualificationReceiptEvent
}

func newPayPalQualificationReceipt(root, runID string, build PayPalQualificationBuildIdentity, plan PayPalSandboxQualificationPlan, credentialSHA256 string, confirmation PayPalSandboxQualificationConfirmation, occurredAt time.Time) (*paypalQualificationReceipt, error) {
	if !payPalQualificationRunIDPattern.MatchString(runID) || !isSHA256Hex(credentialSHA256) {
		return nil, ErrPayPalQualificationReceipt
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, ErrPayPalQualificationReceipt
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return nil, ErrPayPalQualificationReceipt
	}
	runsDirectory := filepath.Join(root, "runs")
	if err := os.Mkdir(runsDirectory, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, ErrPayPalQualificationReceipt
	}
	runsInfo, err := os.Lstat(runsDirectory)
	if err != nil || !runsInfo.IsDir() || runsInfo.Mode()&os.ModeSymlink != 0 {
		return nil, ErrPayPalQualificationReceipt
	}
	directory := filepath.Join(runsDirectory, runID)
	if err := os.Mkdir(directory, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, ErrPayPalQualificationAlreadyExists
		}
		return nil, ErrPayPalQualificationReceipt
	}
	path := filepath.Join(directory, "receipt.jsonl")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		_ = os.Remove(directory)
		if errors.Is(err, os.ErrExist) {
			return nil, ErrPayPalQualificationAlreadyExists
		}
		return nil, ErrPayPalQualificationReceipt
	}
	callbackDigest := sha256.Sum256([]byte(plan.CallbackURL))
	confirmationMaterial := strings.Join([]string{
		"bhg/paypal-sandbox-qualification-confirmation/v1",
		confirmation.RunID,
		confirmation.AccountReference,
		confirmation.IdentityCheckID,
		confirmation.CallbackURL,
		confirmation.PayloadSHA256,
		confirmation.ConfirmationPhrase,
	}, "\n")
	confirmationDigest := sha256.Sum256([]byte(confirmationMaterial))
	return &paypalQualificationReceipt{
		file:  file,
		path:  path,
		runID: runID,
		base: paypalQualificationReceiptEvent{
			SchemaVersion:       1,
			RunID:               runID,
			Environment:         "sandbox",
			Commit:              build.Commit,
			ExecutableSHA256:    build.ExecutableSHA256,
			APIContractVersion:  build.APIContractVersion,
			OperationID:         plan.OperationID,
			InvoiceNumber:       plan.InvoiceNumber,
			PayloadSHA256:       plan.PayloadSHA256,
			ClientFingerprint:   credentialSHA256,
			AccountReference:    plan.AccountReference,
			IdentityCheckID:     plan.IdentityCheckID,
			IdentityAccountType: plan.IdentityAccountType,
			IntegrationMode:     paypalQualificationDirectMode,
			CapabilityOperation: paypalQualificationOperation,
			ScopeCheckID:        plan.ScopeCheckID,
			InvoiceReadCheckID:  plan.InvoiceReadCheckID,
			CallbackSHA256:      hex.EncodeToString(callbackDigest[:]),
			ConfirmationSHA256:  hex.EncodeToString(confirmationDigest[:]),
			MaxPossibleDrafts:   plan.MaxPossibleDrafts,
			OccurredAt:          occurredAt.UTC(),
		},
	}, nil
}

func (r *paypalQualificationReceipt) append(event, state, stopReason string, extra paypalQualificationReceiptEvent) error {
	if r == nil || r.file == nil {
		return ErrPayPalQualificationReceipt
	}
	entry := r.base
	entry.Sequence = r.sequence + 1
	entry.Event = event
	entry.State = state
	entry.StopReason = stopReason
	entry.Step = extra.Step
	entry.Method = extra.Method
	entry.Endpoint = extra.Endpoint
	entry.Attempt = extra.Attempt
	entry.HTTPStatus = extra.HTTPStatus
	entry.ResultCount = extra.ResultCount
	entry.ResponseSHA256 = extra.ResponseSHA256
	entry.ReadbackMatches = extra.ReadbackMatches
	entry.SameProviderID = extra.SameProviderID
	entry.InvoiceAPICalls = extra.InvoiceAPICalls
	entry.ProviderWriteAttempt = extra.ProviderWriteAttempt
	entry.DurationMS = extra.DurationMS
	entry.OccurredAt = extra.OccurredAt.UTC()
	entry.PreviousDigest = r.previousSHA
	entry.Digest = ""
	canonical, err := json.Marshal(entry)
	if err != nil {
		return ErrPayPalQualificationReceipt
	}
	digest := sha256.Sum256(canonical)
	entry.Digest = hex.EncodeToString(digest[:])
	line, err := json.Marshal(entry)
	if err != nil {
		return ErrPayPalQualificationReceipt
	}
	line = append(line, '\n')
	if n, err := r.file.Write(line); err != nil || n != len(line) {
		return ErrPayPalQualificationReceipt
	}
	if err := r.file.Sync(); err != nil {
		return ErrPayPalQualificationReceipt
	}
	r.sequence = entry.Sequence
	r.previousSHA = entry.Digest
	return nil
}

func (r *paypalQualificationReceipt) close() error {
	if r == nil || r.file == nil {
		return nil
	}
	return r.file.Close()
}

func readPayPalQualificationReceipt(path string) ([]paypalQualificationReceiptEvent, error) {
	pathInfo, err := os.Lstat(path)
	if err != nil || !pathInfo.Mode().IsRegular() || pathInfo.Mode()&os.ModeSymlink != 0 {
		return nil, ErrPayPalQualificationReceipt
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, ErrPayPalQualificationReceipt
	}
	defer func() { _ = file.Close() }()
	openedInfo, err := file.Stat()
	if err != nil || !openedInfo.Mode().IsRegular() || !os.SameFile(pathInfo, openedInfo) {
		return nil, ErrPayPalQualificationReceipt
	}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 64<<10)
	events := []paypalQualificationReceiptEvent{}
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		var entry paypalQualificationReceiptEvent
		if strictjson.Decode(line, &entry) != nil {
			return events, ErrPayPalQualificationReceipt
		}
		events = append(events, entry)
	}
	if err := scanner.Err(); err != nil || len(events) == 0 {
		return events, ErrPayPalQualificationReceipt
	}
	return events, nil
}

func verifyPayPalQualificationReceipt(path, expectedRunID string) error {
	if !payPalQualificationRunIDPattern.MatchString(expectedRunID) {
		return ErrPayPalQualificationReceipt
	}
	events, err := readPayPalQualificationReceipt(path)
	if err != nil {
		return err
	}
	previous := ""
	base := events[0]
	pending := make(map[string]paypalQualificationReceiptEvent)
	finished := false
	for index, entry := range events {
		sequence := index + 1
		if entry.SchemaVersion != 1 || entry.Sequence != sequence || entry.PreviousDigest != previous || !isSHA256Hex(entry.Digest) ||
			!isSHA256Hex(entry.ExecutableSHA256) || !isSHA256Hex(entry.PayloadSHA256) || !isSHA256Hex(entry.ClientFingerprint) ||
			!isSHA256Hex(entry.CallbackSHA256) || !isSHA256Hex(entry.ConfirmationSHA256) ||
			entry.RunID != expectedRunID || entry.Environment != "sandbox" || entry.Commit == "" || entry.APIContractVersion < 1 ||
			!operationIDPattern.MatchString(entry.OperationID) || !paypalQualificationInvoiceNumberPattern.MatchString(entry.InvoiceNumber) ||
			entry.AccountReference == "" || entry.IdentityCheckID == "" || entry.ScopeCheckID == "" || entry.InvoiceReadCheckID == "" ||
			(entry.IdentityAccountType != "" && entry.IdentityAccountType != "BUSINESS") ||
			(entry.IntegrationMode != "" && entry.IntegrationMode != paypalQualificationDirectMode) ||
			(entry.CapabilityOperation != "" && entry.CapabilityOperation != paypalQualificationOperation) ||
			entry.MaxPossibleDrafts != 2 || entry.OccurredAt.IsZero() || finished {
			return ErrPayPalQualificationReceipt
		}
		if index == 0 {
			if entry.Event != "run_started" || entry.State != "running" {
				return ErrPayPalQualificationReceipt
			}
		} else if entry.Event == "run_started" {
			return ErrPayPalQualificationReceipt
		}
		if entry.Commit != base.Commit || entry.ExecutableSHA256 != base.ExecutableSHA256 ||
			entry.APIContractVersion != base.APIContractVersion || entry.OperationID != base.OperationID ||
			entry.InvoiceNumber != base.InvoiceNumber || entry.PayloadSHA256 != base.PayloadSHA256 ||
			entry.ClientFingerprint != base.ClientFingerprint || entry.AccountReference != base.AccountReference ||
			entry.IdentityCheckID != base.IdentityCheckID || entry.ScopeCheckID != base.ScopeCheckID ||
			entry.IdentityAccountType != base.IdentityAccountType ||
			entry.IntegrationMode != base.IntegrationMode || entry.CapabilityOperation != base.CapabilityOperation ||
			entry.InvoiceReadCheckID != base.InvoiceReadCheckID || entry.CallbackSHA256 != base.CallbackSHA256 ||
			entry.ConfirmationSHA256 != base.ConfirmationSHA256 || entry.MaxPossibleDrafts != base.MaxPossibleDrafts {
			return ErrPayPalQualificationReceipt
		}
		switch entry.Event {
		case "run_started":
		case "call_intent":
			write, allowed := qualificationReceiptCallBinding(entry.Step, entry.Method, entry.Endpoint)
			key := entry.Step + ":" + strconv.Itoa(entry.Attempt)
			if !allowed || entry.Attempt < 1 || entry.ProviderWriteAttempt != write || entry.State != "running" || entry.OccurredAt.IsZero() {
				return ErrPayPalQualificationReceipt
			}
			if _, exists := pending[key]; exists {
				return ErrPayPalQualificationReceipt
			}
			pending[key] = entry
		case "call_result":
			write, allowed := qualificationReceiptCallBinding(entry.Step, entry.Method, entry.Endpoint)
			key := entry.Step + ":" + strconv.Itoa(entry.Attempt)
			intent, exists := pending[key]
			if !allowed || !exists || entry.ProviderWriteAttempt != write || intent.Method != entry.Method ||
				intent.Endpoint != entry.Endpoint || (entry.State != "passed" && entry.State != "failed") || entry.DurationMS < 0 {
				return ErrPayPalQualificationReceipt
			}
			delete(pending, key)
		case "run_finished":
			if index != len(events)-1 || (entry.State != "candidate_pass" && entry.State != "review_required" && entry.State != "unknown" && entry.State != "failed") {
				return ErrPayPalQualificationReceipt
			}
			finished = true
		default:
			return ErrPayPalQualificationReceipt
		}
		storedDigest := entry.Digest
		entry.Digest = ""
		canonical, err := json.Marshal(entry)
		if err != nil {
			return ErrPayPalQualificationReceipt
		}
		expected := sha256.Sum256(canonical)
		if subtle.ConstantTimeCompare([]byte(storedDigest), []byte(hex.EncodeToString(expected[:]))) != 1 {
			return ErrPayPalQualificationReceipt
		}
		previous = storedDigest
	}
	return nil
}

func qualificationReceiptCallBinding(step, method, endpoint string) (bool, bool) {
	switch step {
	case "initial_exact_search", "ambiguous_create_reconciliation_search", "final_exact_draft_search":
		return false, method == http.MethodPost && endpoint == paypalSearchInvoicesPath
	case "create", "same_key_idempotency_replay":
		return true, method == http.MethodPost && endpoint == paypalInvoicesPath
	case "exact_readback", "ambiguous_create_readback":
		return false, method == http.MethodGet && endpoint == paypalInvoicesPath+"/{provider_id}"
	default:
		return false, false
	}
}

var payPalQualificationRunIDPattern = regexp.MustCompile(`^pqr_[a-f0-9]{32}$`)

// VerifyReceipt checks the append-only receipt chain for a retained run. It
// authenticates only local bytes, not PayPal or owner identity.
func (q *PayPalSandboxQualification) VerifyReceipt(runID string) error {
	if q == nil || q.Root == "" || !payPalQualificationRunIDPattern.MatchString(runID) {
		return ErrPayPalQualificationReceipt
	}
	for _, directory := range []string{q.Root, filepath.Join(q.Root, "runs"), filepath.Join(q.Root, "runs", runID)} {
		info, err := os.Lstat(directory)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return ErrPayPalQualificationReceipt
		}
	}
	return verifyPayPalQualificationReceipt(filepath.Join(q.Root, "runs", runID, "receipt.jsonl"), runID)
}

// ListRuns returns redacted local qualification summaries. It never reads
// provider credentials or contacts PayPal, and incomplete writes remain UNKNOWN.
func (q *PayPalSandboxQualification) ListRuns(ctx context.Context, limit int) (PayPalSandboxQualificationRuns, error) {
	if q == nil || q.Root == "" {
		return PayPalSandboxQualificationRuns{}, ErrPayPalQualificationReceipt
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rootInfo, err := os.Lstat(q.Root)
	if errors.Is(err, os.ErrNotExist) {
		return PayPalSandboxQualificationRuns{Runs: []PayPalSandboxQualificationRunSummary{}, ReadOnly: true}, nil
	}
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return PayPalSandboxQualificationRuns{}, ErrPayPalQualificationReceipt
	}
	directory := filepath.Join(q.Root, "runs")
	info, err := os.Lstat(directory)
	if errors.Is(err, os.ErrNotExist) {
		return PayPalSandboxQualificationRuns{Runs: []PayPalSandboxQualificationRunSummary{}, ReadOnly: true}, nil
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return PayPalSandboxQualificationRuns{}, ErrPayPalQualificationReceipt
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return PayPalSandboxQualificationRuns{}, ErrPayPalQualificationReceipt
	}
	runs := make([]PayPalSandboxQualificationRunSummary, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return PayPalSandboxQualificationRuns{}, err
		}
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !payPalQualificationRunIDPattern.MatchString(entry.Name()) {
			continue
		}
		path := filepath.Join(directory, entry.Name(), "receipt.jsonl")
		events, readErr := readPayPalQualificationReceipt(path)
		summary := summarizePayPalQualificationRun(entry.Name(), events)
		integrityErr := error(nil)
		if readErr == nil {
			integrityErr = verifyPayPalQualificationReceipt(path, entry.Name())
		}
		summary.ReceiptIntegrityVerified = readErr == nil && integrityErr == nil
		if !summary.ReceiptIntegrityVerified {
			// Never return a partial history: sorting an unreadable newer report
			// last would let an older candidate silently stand in for it.
			return PayPalSandboxQualificationRuns{}, ErrPayPalQualificationReceipt
		}
		runs = append(runs, summary)
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].UpdatedAt.After(runs[j].UpdatedAt) })
	if len(runs) > limit {
		runs = runs[:limit]
	}
	return PayPalSandboxQualificationRuns{Runs: runs, ReadOnly: true}, nil
}

func summarizePayPalQualificationRun(runID string, events []paypalQualificationReceiptEvent) PayPalSandboxQualificationRunSummary {
	summary := PayPalSandboxQualificationRunSummary{
		RunID: runID, State: "receipt_unavailable", MaxPossibleDrafts: 2,
		NormalDispatchEnabled: false, AdapterGate: "not_qualified",
		ReceiptReference: "paypal-sandbox-qualification:" + runID,
		Steps:            []PayPalSandboxQualificationStep{},
	}
	if len(events) == 0 {
		return summary
	}
	first := events[0]
	summary.InvoiceNumber = first.InvoiceNumber
	summary.OperationID = first.OperationID
	summary.PayloadSHA256 = first.PayloadSHA256
	summary.AccountReference = first.AccountReference
	summary.Build = PayPalQualificationBuildIdentity{
		Commit: first.Commit, ExecutableSHA256: first.ExecutableSHA256,
		APIContractVersion: first.APIContractVersion,
	}
	summary.CapabilityObservation = PayPalSandboxCapabilityObservation{
		Status:                paypalQualificationNotObserved,
		Operation:             first.CapabilityOperation,
		OperationID:           first.OperationID,
		PayloadSHA256:         first.PayloadSHA256,
		IdentityAccountType:   first.IdentityAccountType,
		AccountReference:      first.AccountReference,
		IdentityCheckID:       first.IdentityCheckID,
		ScopeCheckID:          first.ScopeCheckID,
		InvoiceReadCheckID:    first.InvoiceReadCheckID,
		ReceiptReference:      "paypal-sandbox-qualification:" + runID,
		MerchantRoleEvidence:  paypalQualificationRoleMissing,
		MerchantRoleQualified: false,
	}
	if first.IdentityAccountType == "BUSINESS" && first.IntegrationMode == paypalQualificationDirectMode &&
		first.CapabilityOperation == paypalQualificationOperation {
		summary.CapabilityObservation.IntegrationMode = first.IntegrationMode
		summary.CapabilityObservation.CredentialFingerprintSHA256 = first.ClientFingerprint
	}
	if len(events) > 0 {
		summary.CapabilityObservation.EvidenceSHA256 = events[len(events)-1].Digest
	}
	if first.MaxPossibleDrafts > 0 {
		summary.MaxPossibleDrafts = first.MaxPossibleDrafts
	}
	writeObserved := false
	callIntentCount := 0
	pendingIntents := make(map[string]paypalQualificationReceiptEvent)
	for _, event := range events {
		if event.OccurredAt.After(summary.UpdatedAt) {
			summary.UpdatedAt = event.OccurredAt
		}
		if event.Event == "call_intent" {
			callIntentCount++
			pendingIntents[event.Step] = event
			writeObserved = writeObserved || event.ProviderWriteAttempt
			continue
		}
		if event.Event == "call_result" {
			delete(pendingIntents, event.Step)
			writeObserved = writeObserved || event.ProviderWriteAttempt
			summary.Steps = append(summary.Steps, PayPalSandboxQualificationStep{
				Name: event.Step, Outcome: event.State, Attempts: event.Attempt,
				DurationMS: event.DurationMS, HTTPStatus: event.HTTPStatus, ResultCount: event.ResultCount,
				ResponseSHA256: event.ResponseSHA256, ReadbackMatches: event.ReadbackMatches,
				SameProviderID: event.SameProviderID,
			})
		}
		if event.Event == "run_finished" {
			summary.Finished = true
			summary.State = event.State
			summary.StopReason = event.StopReason
			summary.InvoiceAPICalls = event.InvoiceAPICalls
			summary.ProviderStateChangeAttempted = event.ProviderWriteAttempt
		}
	}
	for _, intent := range pendingIntents {
		summary.Steps = append(summary.Steps, PayPalSandboxQualificationStep{
			Name: intent.Step, Outcome: "incomplete", Attempts: intent.Attempt,
			DurationMS: intent.DurationMS, HTTPStatus: intent.HTTPStatus,
		})
	}
	if !summary.Finished {
		summary.InvoiceAPICalls = callIntentCount
		summary.ProviderStateChangeAttempted = writeObserved
		summary.State = "incomplete"
		summary.StopReason = "process_ended_before_terminal_receipt"
		if writeObserved {
			summary.State = "unknown"
			summary.StopReason = "provider_write_may_have_reached_paypal"
		}
	}
	if summary.CapabilityObservation.IntegrationMode == paypalQualificationDirectMode {
		if summary.State == "candidate_pass" && summary.Finished {
			summary.CapabilityObservation.Status = paypalQualificationObserved
		} else if summary.ProviderStateChangeAttempted {
			summary.CapabilityObservation.Status = paypalQualificationInconclusive
		}
	}
	return summary
}

// Run executes the bounded Sandbox sequence after consuming its exact per-run confirmation.
func (q *PayPalSandboxQualification) Run(ctx context.Context, runID string, confirmation PayPalSandboxQualificationConfirmation) (PayPalSandboxQualificationResult, error) {
	result := PayPalSandboxQualificationResult{
		RunID:                 runID,
		State:                 "blocked",
		NormalDispatchEnabled: false,
		AdapterGate:           "not_qualified",
		MaxPossibleDrafts:     2,
		Steps:                 []PayPalSandboxQualificationStep{},
	}
	prepared, err := q.takePlan(runID, confirmation)
	if err != nil {
		return result, err
	}
	defer clear(prepared.payload)
	defer clear(prepared.plan.Payload)
	preflight, err := q.preflight(ctx)
	if err != nil || !preflight.readiness.Ready || preflight.client == nil {
		return result, ErrPayPalQualificationBlocked
	}
	buildChanged := preflight.readiness.Build != prepared.build
	identityChanged := preflight.identity.CheckID != prepared.plan.IdentityCheckID ||
		preflight.identity.AccountReference != prepared.plan.AccountReference ||
		preflight.identity.AccountType != prepared.plan.IdentityAccountType
	scopesChanged := preflight.scope.CheckID != prepared.plan.ScopeCheckID || preflight.read.CheckID != prepared.plan.InvoiceReadCheckID
	callbackChanged := preflight.readiness.CallbackURL != prepared.plan.CallbackURL
	credentialChanged := preflight.client.credentialFingerprintValue() != prepared.credentialSHA256
	if buildChanged || identityChanged || scopesChanged || callbackChanged || credentialChanged {
		return result, ErrPayPalQualificationBlocked
	}
	transport := q.newTransport(preflight.client)
	if transport == nil {
		return result, ErrPayPalQualificationBlocked
	}
	receipt, err := newPayPalQualificationReceipt(q.Root, runID, prepared.build, prepared.plan, prepared.credentialSHA256, confirmation, q.now())
	if err != nil {
		return result, err
	}
	result.CapabilityObservation = PayPalSandboxCapabilityObservation{
		Status:                      paypalQualificationNotObserved,
		IntegrationMode:             paypalQualificationDirectMode,
		Operation:                   paypalQualificationOperation,
		OperationID:                 prepared.plan.OperationID,
		PayloadSHA256:               prepared.plan.PayloadSHA256,
		IdentityAccountType:         prepared.plan.IdentityAccountType,
		AccountReference:            prepared.plan.AccountReference,
		CredentialFingerprintSHA256: prepared.credentialSHA256,
		IdentityCheckID:             prepared.plan.IdentityCheckID,
		ScopeCheckID:                prepared.plan.ScopeCheckID,
		InvoiceReadCheckID:          prepared.plan.InvoiceReadCheckID,
		ReceiptReference:            "paypal-sandbox-qualification:" + runID,
		MerchantRoleEvidence:        paypalQualificationRoleMissing,
		MerchantRoleQualified:       false,
	}
	if err := receipt.append("run_started", "running", "", paypalQualificationReceiptEvent{OccurredAt: q.now()}); err != nil {
		closeErr := receipt.close()
		return result, errors.Join(ErrPayPalQualificationReceipt, closeErr)
	}
	runContext, cancel := context.WithTimeout(ctx, paypalQualificationRunLimit)
	defer cancel()
	finish := func(state, reason string) (PayPalSandboxQualificationResult, error) {
		result.State = state
		result.StopReason = reason
		result.ReceiptPathReference = "paypal-sandbox-qualification:" + runID
		result.CapabilityObservation.Status = paypalQualificationNotObserved
		if state == "candidate_pass" {
			result.CapabilityObservation.Status = paypalQualificationObserved
		} else if result.ProviderStateChangeAttempted {
			result.CapabilityObservation.Status = paypalQualificationInconclusive
		}
		if appendErr := receipt.append("run_finished", state, reason, paypalQualificationReceiptEvent{
			InvoiceAPICalls: result.InvoiceAPICalls, ProviderWriteAttempt: result.ProviderStateChangeAttempted,
			OccurredAt: q.now(),
		}); appendErr != nil {
			closeErr := receipt.close()
			result.State = "unknown"
			result.StopReason = "receipt_persistence_failed_after_run"
			result.ReceiptSaved = false
			return result, errors.Join(ErrPayPalQualificationReceipt, appendErr, closeErr)
		}
		if closeErr := receipt.close(); closeErr != nil {
			result.State = "unknown"
			result.StopReason = "receipt_close_failed_after_run"
			result.ReceiptSaved = false
			return result, errors.Join(ErrPayPalQualificationReceipt, closeErr)
		}
		if verifyErr := verifyPayPalQualificationReceipt(receipt.path, runID); verifyErr != nil {
			result.State = "unknown"
			result.StopReason = "receipt_integrity_verification_failed"
			result.CapabilityObservation.Status = paypalQualificationInconclusive
			return result, ErrPayPalQualificationReceipt
		}
		result.CapabilityObservation.EvidenceSHA256 = receipt.previousSHA
		result.ReceiptSaved = true
		return result, nil
	}

	initialSearch, count, items, _, _, err := q.qualificationSearch(runContext, transport, receipt, &result, "initial_exact_search", prepared.plan.InvoiceNumber, false)
	result.Steps = append(result.Steps, initialSearch)
	if err != nil {
		state := qualificationRunStateForError(err, false)
		return finish(state, "initial_exact_search_failed")
	}
	if count != 0 || len(items) != 0 {
		return finish("review_required", "invoice_number_collision_before_create")
	}

	createStep, invoice, _, _, createErr := q.qualificationCreate(runContext, transport, receipt, &result, "create", prepared, false, "")
	result.Steps = append(result.Steps, createStep)
	if createErr != nil {
		if errors.Is(createErr, ErrPayPalOutcomeUnknown) {
			searchStep, foundCount, foundItems, _, _, searchErr := q.qualificationSearch(runContext, transport, receipt, &result, "ambiguous_create_reconciliation_search", prepared.plan.InvoiceNumber, false)
			result.Steps = append(result.Steps, searchStep)
			if searchErr != nil {
				return finish("unknown", "ambiguous_create_and_search_failed")
			}
			if foundCount == 0 {
				return finish("unknown", "ambiguous_create_no_matching_invoice")
			}
			if foundCount != 1 || len(foundItems) != 1 {
				return finish("review_required", "ambiguous_create_multiple_matches")
			}
			readStep, matches, _, _, readErr := q.qualificationRead(runContext, transport, receipt, &result, "ambiguous_create_readback", foundItems[0].ID, prepared.payload)
			result.Steps = append(result.Steps, readStep)
			if readErr != nil || !matches.allMatch() {
				return finish("review_required", "ambiguous_create_readback_requires_review")
			}
			return finish("review_required", "ambiguous_create_verified_without_idempotency_replay")
		}
		return finish(qualificationRunStateForError(createErr, true), "draft_create_failed")
	}
	readStep, matches, _, _, readErr := q.qualificationRead(runContext, transport, receipt, &result, "exact_readback", invoice.ID, prepared.payload)
	result.Steps = append(result.Steps, readStep)
	if readErr != nil || !matches.allMatch() {
		return finish("review_required", "exact_readback_mismatch_or_unavailable")
	}

	replayStep, _, sameID, _, replayErr := q.qualificationCreate(runContext, transport, receipt, &result, "same_key_idempotency_replay", prepared, true, invoice.ID)
	result.Steps = append(result.Steps, replayStep)
	if replayErr != nil || !sameID {
		return finish(qualificationRunStateForError(replayErr, true), "same_key_replay_mismatch_or_unavailable")
	}

	finalSearch, finalCount, finalItems, _, _, finalErr := q.qualificationSearch(runContext, transport, receipt, &result, "final_exact_draft_search", prepared.plan.InvoiceNumber, true)
	result.Steps = append(result.Steps, finalSearch)
	if finalErr != nil || finalCount != 1 || len(finalItems) != 1 || finalItems[0].ID != invoice.ID || finalItems[0].Status != "DRAFT" {
		return finish("review_required", "final_exact_search_mismatch_or_unavailable")
	}
	return finish("candidate_pass", "bounded_sandbox_adapter_observations_complete")
}

func (q *PayPalSandboxQualification) qualificationSearch(ctx context.Context, transport qualificationTransport, receipt *paypalQualificationReceipt, result *PayPalSandboxQualificationResult, name, invoiceNumber string, draftOnly bool) (PayPalSandboxQualificationStep, int, []paypalQualificationSearchItem, int, string, error) {
	step := PayPalSandboxQualificationStep{Name: name, Outcome: "failed"}
	for attempt := 1; attempt <= 2; attempt++ {
		step.Attempts = attempt
		if err := receipt.append("call_intent", "running", "", paypalQualificationReceiptEvent{
			Step: name, Method: http.MethodPost, Endpoint: paypalSearchInvoicesPath,
			Attempt: attempt, OccurredAt: q.now(),
		}); err != nil {
			return step, 0, nil, 0, "", ErrPayPalQualificationReceipt
		}
		started := time.Now()
		result.InvoiceAPICalls++
		count, items, status, responseSHA, err := transport.searchQualificationInvoices(ctx, invoiceNumber, draftOnly)
		step.HTTPStatus = status
		step.ResultCount = count
		step.ResponseSHA256 = responseSHA
		step.Outcome = "passed"
		if err != nil {
			step.Outcome = "failed"
		}
		step.DurationMS += time.Since(started).Milliseconds()
		if receiptErr := receipt.append("call_result", step.Outcome, "", paypalQualificationReceiptEvent{
			Step: name, Method: http.MethodPost, Endpoint: paypalSearchInvoicesPath,
			Attempt: attempt, HTTPStatus: status, ResultCount: count, ResponseSHA256: responseSHA,
			InvoiceAPICalls: result.InvoiceAPICalls, OccurredAt: q.now(), DurationMS: step.DurationMS,
		}); receiptErr != nil {
			return step, 0, nil, status, responseSHA, ErrPayPalQualificationReceipt
		}
		if err == nil || attempt == 2 || !isRetryableQualificationRead(err, status) {
			return step, count, items, status, responseSHA, err
		}
	}
	return step, 0, nil, 0, "", ErrPayPalUnavailable
}

func (q *PayPalSandboxQualification) qualificationRead(ctx context.Context, transport qualificationTransport, receipt *paypalQualificationReceipt, result *PayPalSandboxQualificationResult, name, invoiceID string, payload []byte) (PayPalSandboxQualificationStep, paypalQualificationReadbackMatches, int, string, error) {
	step := PayPalSandboxQualificationStep{Name: name, Outcome: "failed"}
	for attempt := 1; attempt <= 2; attempt++ {
		step.Attempts = attempt
		if err := receipt.append("call_intent", "running", "", paypalQualificationReceiptEvent{
			Step: name, Method: http.MethodGet, Endpoint: paypalInvoicesPath + "/{provider_id}",
			Attempt: attempt, OccurredAt: q.now(),
		}); err != nil {
			return step, paypalQualificationReadbackMatches{}, 0, "", ErrPayPalQualificationReceipt
		}
		started := time.Now()
		result.InvoiceAPICalls++
		matches, status, responseSHA, err := transport.readQualificationInvoice(ctx, invoiceID, payload)
		step.HTTPStatus = status
		step.ResponseSHA256 = responseSHA
		step.ReadbackMatches = &matches
		step.Outcome = "passed"
		if err != nil {
			step.Outcome = "failed"
		}
		step.DurationMS += time.Since(started).Milliseconds()
		if receiptErr := receipt.append("call_result", step.Outcome, "", paypalQualificationReceiptEvent{
			Step: name, Method: http.MethodGet, Endpoint: paypalInvoicesPath + "/{provider_id}",
			Attempt: attempt, HTTPStatus: status, ResponseSHA256: responseSHA, ReadbackMatches: &matches,
			InvoiceAPICalls: result.InvoiceAPICalls, OccurredAt: q.now(), DurationMS: step.DurationMS,
		}); receiptErr != nil {
			return step, paypalQualificationReadbackMatches{}, status, responseSHA, ErrPayPalQualificationReceipt
		}
		if err == nil || attempt == 2 || !isRetryableQualificationRead(err, status) {
			return step, matches, status, responseSHA, err
		}
	}
	return step, paypalQualificationReadbackMatches{}, 0, "", ErrPayPalUnavailable
}

func (q *PayPalSandboxQualification) qualificationCreate(ctx context.Context, transport qualificationTransport, receipt *paypalQualificationReceipt, result *PayPalSandboxQualificationResult, name string, prepared preparedPayPalQualification, replay bool, firstProviderID string) (PayPalSandboxQualificationStep, paypalInvoice, bool, string, error) {
	step := PayPalSandboxQualificationStep{Name: name, Outcome: "failed", Attempts: 1}
	if err := receipt.append("call_intent", "running", "", paypalQualificationReceiptEvent{
		Step: name, Method: http.MethodPost, Endpoint: paypalInvoicesPath,
		Attempt: 1, ProviderWriteAttempt: true, OccurredAt: q.now(),
	}); err != nil {
		return step, paypalInvoice{}, false, "", ErrPayPalQualificationReceipt
	}
	started := time.Now()
	result.InvoiceAPICalls++
	result.ProviderStateChangeAttempted = true
	var invoice paypalInvoice
	var sameID bool
	var status int
	var responseSHA string
	var err error
	if replay {
		sameID, status, responseSHA, err = transport.replayQualificationDraft(ctx, prepared.plan.OperationID, prepared.plan.InvoiceNumber,
			prepared.payload, prepared.plan.PayloadSHA256, firstProviderID)
	} else {
		invoice, status, responseSHA, err = transport.createQualificationDraft(ctx, prepared.plan.OperationID, prepared.plan.InvoiceNumber,
			prepared.payload, prepared.plan.PayloadSHA256)
	}
	step.HTTPStatus = status
	step.ResponseSHA256 = responseSHA
	step.Outcome = "passed"
	if err != nil {
		step.Outcome = "failed"
	}
	if replay {
		step.SameProviderID = &sameID
	}
	step.DurationMS = time.Since(started).Milliseconds()
	if receiptErr := receipt.append("call_result", step.Outcome, "", paypalQualificationReceiptEvent{
		Step: name, Method: http.MethodPost, Endpoint: paypalInvoicesPath,
		Attempt: 1, HTTPStatus: status, ResponseSHA256: responseSHA, SameProviderID: step.SameProviderID,
		InvoiceAPICalls: result.InvoiceAPICalls, ProviderWriteAttempt: true, OccurredAt: q.now(),
		DurationMS: step.DurationMS,
	}); receiptErr != nil {
		return step, paypalInvoice{}, false, responseSHA, ErrPayPalQualificationReceipt
	}
	return step, invoice, sameID, responseSHA, err
}

func qualificationRunStateForError(err error, providerWriteAttempted bool) string {
	if errors.Is(err, ErrPayPalQualificationReceipt) && providerWriteAttempted {
		return "unknown"
	}
	if errors.Is(err, ErrPayPalOutcomeUnknown) {
		return "unknown"
	}
	if err == nil {
		return "review_required"
	}
	return "failed"
}

func isRetryableQualificationRead(err error, status int) bool {
	if err == nil {
		return false
	}
	if status == 0 && errors.Is(err, ErrPayPalUnavailable) {
		return true
	}
	var requestErr *paypalRequestError
	return errors.As(err, &requestErr) && requestErr.retryableRead
}
