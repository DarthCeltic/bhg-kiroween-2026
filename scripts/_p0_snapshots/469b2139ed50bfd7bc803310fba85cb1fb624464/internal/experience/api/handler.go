package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/dream"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	"github.com/DarthCeltic/brain-housing-group/internal/modelqual"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/DarthCeltic/brain-housing-group/internal/scrollresearch"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const maxJSONBody = 32 << 10

const packagedUIOrigin = "https://bhg.local"

// WorkbenchAPIContractVersion identifies the current local Workbench API shape.
const WorkbenchAPIContractVersion = 34
const workbenchAPIContractVersion = WorkbenchAPIContractVersion

type Handler struct {
	protectorTwinPersistenceMu             sync.RWMutex
	protectorTwinPersistence               privatepersonal.ProtectorTwinHistoryPersistence
	protectorTwinSyntheticSourceVerifier   ProtectorTwinSyntheticSourceVerifier
	dreamCycleMu                           sync.RWMutex
	dreamCycle                             *dream.Cycle
	dreamUnavailable                       bool
	agentRuntimeMu                         sync.Mutex
	agentRuntime                           *agents.Runtime
	taskContextGrantMu                     sync.Mutex
	taskContextGrantRuns                   map[string]string
	taskContextGrantRequestMu              sync.Mutex
	taskContextGrantRequests               map[string]taskContextEgressGrantRequestRecord
	evidence                               *evidence.Store
	wakes                                  *agentcontext.WakeCoordinator
	continuity                             *agentcontext.ContinuityStore
	continuityRepository                   agentcontext.ContinuityRepository
	passportRestartAcceptanceRepository    agentcontext.ContinuityRepository
	passportRestartAcceptanceOwnerID       string
	passportRestartAcceptancePackageFamily string
	familySharing                          *agentcontext.FamilySharingStore
	grants                                 *authority.LocalModelGrantStore
	mcpAccess                              *authority.MCPAccessStore
	mcpResearchProposals                   *authority.MCPResearchProposalStore
	ownerActionAuthorizer                  sensitiveOwnerActionAuthorizer
	ownerVerification                      ownerVerificationWorkflow
	ownerSessions                          ownerSessionWorkflow
	models                                 learning.LocalModelProvider
	syntheticConnectorMu                   sync.Mutex
	syntheticConnector                     *connectors.Manager
	syntheticConnectorErr                  error
	syntheticConnectorSet                  bool
	paperlessSyntheticPilot                *paperlessSyntheticPilotAPI
	wakeAnalysisMu                         sync.Mutex
	watchTransitionMu                      sync.RWMutex
	sourceScopeProofMu                     sync.Mutex
	watchStateMu                           sync.Mutex
	watchOutbox                            *WatchOutboxConsumer
	wakeAnalysisGrantMu                    sync.Mutex
	wakeAnalysisCancelMu                   sync.Mutex
	wakeAnalysisCancels                    map[string]context.CancelFunc
	paypal                                 PayPalScopeChecker
	paypalIdentity                         PayPalIdentityLinker
	paypalQualification                    PayPalSandboxQualificationService
	gmail                                  GmailService
	gmailSessions                          GmailOwnerSessionResolver
	gmailUnavailableMessage                string
	passportStore                          PassportPersonalStore
	passportOwnerID                        string
	uiReturnURL                            string
	activity                               ExecutionActivityReader
	receipts                               ExecutionReceiptVerifier
	evaluations                            *modelqual.JobManager
	scrollResearch                         *scrollresearch.Connector
}

type closeableHandler struct {
	http.Handler
	close func()
	api   *Handler
}

func (h *closeableHandler) Close() {
	if h.close != nil {
		h.close()
	}
}

// SetWatchOutboxConsumer wires the optional reference-only Watch consumer
// before the local handler begins serving requests.
func (h *closeableHandler) SetWatchOutboxConsumer(consumer *WatchOutboxConsumer) error {
	if h == nil || h.api == nil {
		return ErrWatchOutboxConsumerUnavailable
	}
	return h.api.SetWatchOutboxConsumer(consumer)
}

type PayPalScopeChecker interface {
	Check(context.Context) (execution.PayPalSandboxScopeStatus, error)
	Latest(context.Context) (execution.PayPalSandboxScopeStatus, error)
}

type PayPalInvoiceReadEndpointChecker interface {
	CheckInvoiceReadEndpoint(context.Context) (execution.PayPalSandboxInvoiceReadCheckStatus, error)
	LatestInvoiceReadEndpoint(context.Context) (execution.PayPalSandboxInvoiceReadCheckStatus, error)
}

type PayPalIdentityLinker interface {
	Snapshot(context.Context) (execution.PayPalSandboxAccountIdentitySnapshot, error)
	Begin(context.Context) (execution.PayPalSandboxIdentityLinkStart, error)
	Complete(context.Context, string, string) (execution.PayPalSandboxAccountIdentityStatus, error)
	Cancel(string)
}

type PayPalDraftApprovalWorkflow interface {
	SyntheticPayPalDraftApprovalAction(context.Context, string) (authority.OwnerAction, error)
	ApproveSyntheticPayPalDraft(context.Context, string, authority.VerifiedOwnerAction) (execution.PayPalDraftApprovalReceipt, error)
}

type PayPalDraftCapabilityManager interface {
	CurrentDraftCapability(context.Context) (execution.PayPalDraftCapabilityStatus, error)
	GrantDraftCapability(context.Context, bool) (execution.PayPalDraftCapabilityStatus, error)
	RevokeDraftCapability(context.Context, string, bool) (execution.PayPalDraftCapabilityStatus, error)
}

type PayPalDraftReconciler interface {
	ReconcileUnknownPayPalDraft(context.Context, string) (execution.PayPalDraftReconciliationStatus, error)
}

// PayPalSandboxQualificationService exposes the bounded local qualification lifecycle.
type PayPalSandboxQualificationService interface {
	Readiness(context.Context) (execution.PayPalQualificationReadiness, error)
	ListRuns(context.Context, int) (execution.PayPalSandboxQualificationRuns, error)
	Prepare(context.Context, execution.PayPalQualificationDraftInput) (execution.PayPalSandboxQualificationPlan, error)
	Run(context.Context, string, execution.PayPalSandboxQualificationConfirmation) (execution.PayPalSandboxQualificationResult, error)
	Cancel(string)
}

type ExecutionActivityReader interface {
	ListOperationActivity(context.Context, int) ([]execution.OperationActivity, error)
}

// ExecutionOperationEvidenceDependencyReader exposes bounded persisted
// evidence references for the proposal-only source-impact preview.
type ExecutionOperationEvidenceDependencyReader interface {
	ListSyntheticOperationEvidenceDependencies(context.Context, int) (execution.OperationEvidenceDependencySnapshot, error)
}

type ExecutionReceiptVerifier interface {
	VerifyExecutionReceiptChain(context.Context) (execution.ExecutionReceiptVerification, error)
}

type ExecutionDraftReviewReader interface {
	LoadSyntheticPayPalDraftReview(context.Context, string) (execution.PayPalDraftReview, error)
}

type ExecutionExactActionApprovalReadinessReader interface {
	ReadExactActionApprovalReadiness(context.Context, string) (execution.ExactActionApprovalReadiness, error)
}

type ExecutionVerifiedResultReviewReader interface {
	LoadSyntheticPayPalVerifiedResultReview(context.Context, string) (execution.PayPalVerifiedResultReview, error)
}

type ExecutionSourceFrontierReader interface {
	ListUnresolvedSourceFrontier(context.Context) (execution.SourceFrontierSnapshot, error)
	ClassifyUnresolvedSourceScope(context.Context, string, string, string) (execution.SourceFrontierEntry, error)
}

// ExecutionSourceScopeProofManager provides service-owned append-only proof
// receipt reads/invalidation and proof-bound classification. Rendered request
// fields never satisfy this contract.
type ExecutionSourceScopeProofManager interface {
	ListActiveSourceScopeProofs(context.Context) ([]execution.SourceScopeProofReceipt, error)
	InvalidateSourceScopeProof(context.Context, string, string, time.Time) error
	ClassifyUnresolvedSourceScopeWithProof(context.Context, string, execution.SourceScopeProof) (execution.SourceFrontierEntry, error)
}

type ExecutionSyntheticSourceWriter interface {
	ImportSyntheticSessionSource(context.Context, execution.SyntheticSessionSource, string, bool) (execution.SourceFrontierEntry, error)
	MarkSyntheticSessionSourceExtracted(context.Context, string, bool) (execution.SourceFrontierEntry, error)
}

type ExecutionSyntheticAssertionWriter interface {
	ImportSyntheticSessionSourceWithAssertions(context.Context, execution.SyntheticSessionSource, []execution.SyntheticSessionAssertion, string, bool) (execution.SyntheticSessionEvidenceImportResult, error)
}

type payPalScopeSnapshot struct {
	Configured bool                                `json:"configured"`
	Status     *execution.PayPalSandboxScopeStatus `json:"status,omitempty"`
}

type payPalInvoiceReadSnapshot struct {
	Configured bool                                           `json:"configured"`
	Status     *execution.PayPalSandboxInvoiceReadCheckStatus `json:"status,omitempty"`
}

type executionActivityResponse struct {
	Operations []execution.OperationActivity `json:"operations"`
	ReadOnly   bool                          `json:"read_only"`
	Limit      int                           `json:"limit"`
}

type executionReceiptVerificationResponse struct {
	Verified                             bool `json:"verified"`
	ReceiptsChecked                      int  `json:"receipts_checked"`
	HistoryEventsChecked                 int  `json:"history_events_checked"`
	SourceScopeClassificationsChecked    int  `json:"source_scope_classifications_checked"`
	SourceScopeProofReceiptsChecked      int  `json:"source_scope_proof_receipts_checked"`
	SourceScopeProofInvalidationsChecked int  `json:"source_scope_proof_invalidations_checked"`
	SyntheticSessionSourcesChecked       int  `json:"synthetic_session_sources_checked"`
	SyntheticSessionAssertionsChecked    int  `json:"synthetic_session_assertions_checked"`
	SourceExtractionEventsChecked        int  `json:"source_extraction_events_checked"`
	ApprovalsChecked                     int  `json:"approvals_checked"`
	TerminalAttemptsWithoutReceipts      int  `json:"terminal_attempts_without_receipts"`
	ReadOnly                             bool `json:"read_only"`
}

type mcpAccessRequestBody struct {
	ItemID    string `json:"item_id"`
	Purpose   string `json:"purpose"`
	Principal string `json:"principal"`
}

type mcpAccessDecisionBody struct {
	Decision string `json:"decision"`
}

type mcpAccessRequestView struct {
	Request       authority.MCPAccessRequest `json:"request"`
	EgressPreview mcpEgressPreview           `json:"egress_preview"`
	Preview       *mcpContinuityItem         `json:"preview,omitempty"`
	SourceCurrent bool                       `json:"source_current"`
}

type mcpEgressPreview struct {
	PolicyVersion             string                       `json:"policy_version"`
	Destination               string                       `json:"destination"`
	Retention                 authority.MCPAccessRetention `json:"retention"`
	Purpose                   string                       `json:"purpose"`
	Fields                    []string                     `json:"fields"`
	ReceiptFields             []string                     `json:"receipt_fields"`
	Scope                     string                       `json:"scope"`
	ExcludedFields            []string                     `json:"excluded_fields"`
	RedactedFields            []string                     `json:"redacted_fields"`
	ExecutionTarget           execution.ExecutionTarget    `json:"execution_target"`
	ReleaseStatus             string                       `json:"release_status"`
	ReleaseReason             string                       `json:"release_reason"`
	ProviderDispatchPerformed bool                         `json:"provider_dispatch_performed"`
}

type mcpAccessRequestListResponse struct {
	Requests                  []mcpAccessRequestView `json:"requests"`
	ReadOnly                  bool                   `json:"read_only"`
	SensitivePreviewAvailable bool                   `json:"sensitive_preview_available"`
}

type mcpContinuityItem struct {
	ItemID  string                         `json:"item_id"`
	Kind    string                         `json:"kind"`
	Version agentcontext.ContinuityVersion `json:"version"`
}

type mcpContinuityReadBody struct {
	Principal string `json:"principal"`
}

type mcpContinuityReadResponse struct {
	Request authority.MCPAccessRequest `json:"request"`
	Item    mcpContinuityItem          `json:"item"`
}

type scrollResearchToolRequest struct {
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type executionReconciliationRequest struct {
	Confirm bool `json:"confirm"`
}

type executionDraftReviewRequest struct {
	ConfirmSensitiveReview bool `json:"confirm_sensitive_review"`
}

type executionReconciliationResponse struct {
	OperationID                  string                                    `json:"operation_id"`
	Status                       execution.PayPalDraftReconciliationStatus `json:"status"`
	ReadOnly                     bool                                      `json:"read_only"`
	ProviderStateChangeAttempted bool                                      `json:"provider_state_change_attempted"`
}

type payPalInvoiceReadCheckRequest struct {
	Confirm bool `json:"confirm"`
}

type payPalInvoiceReadCheckResponse struct {
	Status                       execution.PayPalSandboxInvoiceReadCheckStatus `json:"status"`
	ReadOnly                     bool                                          `json:"read_only"`
	ProviderStateChangeAttempted bool                                          `json:"provider_state_change_attempted"`
}

type workbenchResponse struct {
	APIContractVersion int                         `json:"api_contract_version"`
	Evidence           evidence.Overview           `json:"evidence"`
	Wakes              agentcontext.WakeOverview   `json:"wakes"`
	ModelGrants        []authority.LocalModelGrant `json:"model_grants"`
	SecurityBoundary   securityBoundaryStatus      `json:"security_boundary"`
}

type continuityItemsResponse struct {
	Items     []agentcontext.ContinuityItem `json:"items"`
	Retention string                        `json:"retention"`
	Recovery  string                        `json:"recovery"`
	Vault     string                        `json:"vault_qualification"`
}

type continuityClearResponse struct {
	Removed int `json:"removed"`
}

type spanRequest struct {
	StartByte int `json:"start_byte"`
	EndByte   int `json:"end_byte"`
}

type sourceLineageRequest struct {
	PredecessorSourceID string `json:"predecessor_source_id"`
}

type assertionReviewHoldRequest struct {
	AssertionVersion int `json:"assertion_version"`
}

type assertionRetractionRequest struct {
	Version         int    `json:"version"`
	Confirm         bool   `json:"confirm"`
	AssertionSHA256 string `json:"assertion_sha256"`
	SourceSHA256    string `json:"source_sha256"`
}

type assertionKnowledgeQueryRequest struct {
	ProjectID   string `json:"project_id"`
	AgreementID string `json:"agreement_id"`
	Predicate   string `json:"predicate"`
	ValidDate   string `json:"valid_date"`
	AsKnownAt   string `json:"as_known_at"`
}

type assertionResolutionRequest struct {
	ProjectID           string                              `json:"project_id"`
	AgreementID         string                              `json:"agreement_id"`
	Predicate           string                              `json:"predicate"`
	ValidDate           string                              `json:"valid_date"`
	Action              string                              `json:"action"`
	SelectedAssertionID string                              `json:"selected_assertion_id"`
	ExpectedEventID     string                              `json:"expected_event_id"`
	Claims              []evidence.AssertionResolutionClaim `json:"claims"`
	Confirm             bool                                `json:"confirm"`
}

type contextPacketPreviewRequest struct {
	Purpose       string                            `json:"purpose"`
	EffectiveDate string                            `json:"effective_date"`
	SourceIDs     []string                          `json:"source_ids"`
	Assertions    []contextPacketAssertionSelection `json:"assertions"`
}

type contextPacketAssertionSelection struct {
	AssertionID      string `json:"assertion_id"`
	AssertionVersion int    `json:"assertion_version"`
}

type agentSubscriptionsRequest struct {
	Subscriptions []string `json:"subscriptions"`
}

type eventPreviewRequest struct {
	Kind string `json:"kind"`
}

type snapshotComparisonEventSource struct {
	SourceID   string `json:"source_id"`
	SHA256     string `json:"sha256"`
	ByteLength int    `json:"byte_length"`
}

type snapshotComparisonEventBody struct {
	ComparisonBasis         string                        `json:"comparison_basis"`
	LineageVerified         bool                          `json:"lineage_verified"`
	SemanticSupportAssessed bool                          `json:"semantic_support_assessed"`
	Baseline                snapshotComparisonEventSource `json:"baseline"`
	Comparison              snapshotComparisonEventSource `json:"comparison"`
}

type grantModelRequest struct {
	SourceID    string `json:"source_id"`
	ModelName   string `json:"model_name"`
	ModelDigest string `json:"model_digest"`
}

type proposalRequest struct {
	GrantID string `json:"grant_id"`
}

type draftPreviewEvidenceRef struct {
	AssertionID string `json:"assertion_id"`
	Version     int    `json:"version"`
}

type draftPreviewItemRequest struct {
	Name            string                    `json:"name"`
	Description     string                    `json:"description"`
	Quantity        int64                     `json:"quantity"`
	UnitAmount      string                    `json:"unit_amount"`
	Evidence        []draftPreviewEvidenceRef `json:"evidence"`
	SupportReviewed bool                      `json:"support_reviewed"`
}

type invoiceDraftPreviewRequest struct {
	OperationID          string                    `json:"operation_id,omitempty"`
	InvoiceDate          string                    `json:"invoice_date"`
	CurrencyCode         string                    `json:"currency_code"`
	InvoicerGivenName    string                    `json:"invoicer_given_name"`
	InvoicerSurname      string                    `json:"invoicer_surname"`
	InvoicerBusinessName string                    `json:"invoicer_business_name"`
	InvoicerEmail        string                    `json:"invoicer_email"`
	RecipientGivenName   string                    `json:"recipient_given_name"`
	RecipientSurname     string                    `json:"recipient_surname"`
	RecipientEmail       string                    `json:"recipient_email"`
	Memo                 string                    `json:"memo"`
	Items                []draftPreviewItemRequest `json:"items"`
	Evidence             []draftPreviewEvidenceRef `json:"evidence"`
}

type invoiceDraftReservationRequest struct {
	Draft                  invoiceDraftPreviewRequest `json:"draft"`
	ExpectedPayloadSHA256  string                     `json:"expected_payload_sha256"`
	SyntheticOnlyConfirmed bool                       `json:"synthetic_only_confirmed"`
}

type draftPreviewEvidence struct {
	AssertionID string `json:"assertion_id"`
	Version     int    `json:"version"`
	ProjectID   string `json:"project_id,omitempty"`
	AgreementID string `json:"agreement_id,omitempty"`
	Predicate   string `json:"predicate"`
	Value       string `json:"value"`
	SourceID    string `json:"source_id"`
	SourceName  string `json:"source_name"`
	SourceSHA   string `json:"source_sha256"`
	Quote       string `json:"quote"`
	sourceText  []byte
	startByte   int
	endByte     int
}

type draftPreviewLineEvidence struct {
	AssertionID       string `json:"assertion_id"`
	ValueMarkerStatus string `json:"value_marker_status"`
}

type draftPreviewLineSupport struct {
	LineItemIndex int                        `json:"line_item_index"`
	ItemName      string                     `json:"item_name"`
	OwnerReviewed bool                       `json:"owner_reviewed"`
	Evidence      []draftPreviewLineEvidence `json:"evidence"`
}

type draftPreviewResponse struct {
	Preview              execution.PayPalDraftPreview `json:"preview"`
	ExecutionTarget      execution.ExecutionTarget    `json:"execution_target"`
	Evidence             []draftPreviewEvidence       `json:"evidence"`
	LineSupport          []draftPreviewLineSupport    `json:"line_support"`
	SourceFrontierStatus string                       `json:"source_frontier_status"`
	BlockingSources      []executionSourceBlocker     `json:"blocking_sources"`
	CanApprove           bool                         `json:"can_approve"`
	Blockers             []string                     `json:"blockers"`
}

type PayPalDraftReservationManager interface {
	ReserveSyntheticPayPalDraft(context.Context, execution.PayPalDraftReservationRequest) (execution.PayPalDraftReservationReceipt, error)
}

type executionSourceBlocker struct {
	SourceID         string `json:"source_id"`
	Filename         string `json:"filename"`
	ExtractionState  string `json:"extraction_state"`
	ProjectID        string `json:"project_id,omitempty"`
	AgreementID      string `json:"agreement_id,omitempty"`
	MatchedProject   string `json:"matched_project_id,omitempty"`
	MatchedAgreement string `json:"matched_agreement_id,omitempty"`
	ScopeEffect      string `json:"scope_effect"`
	NextAction       string `json:"next_action"`
}

type draftReservationFrontierConflict struct {
	Error                string                   `json:"error"`
	ErrorCode            string                   `json:"error_code"`
	SourceFrontierStatus string                   `json:"source_frontier_status"`
	BlockingSources      []executionSourceBlocker `json:"blocking_sources"`
	FrontierMessage      string                   `json:"frontier_message"`
	NextAction           string                   `json:"next_action"`
}

func NewHandler(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker) http.Handler {
	return newHandler(evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, nil, "127.0.0.1:8787", "http://127.0.0.1:5173", "http://127.0.0.1:5174")
}

// NewHandlerWithSyntheticContinuityRepository creates the default loopback API
// with an explicitly supplied synthetic Continuity repository. The default
// NewHandler remains process-session-only; this candidate constructor is not
// qualified for real personal data or product-vault wiring. The caller owns
// the repository and any backing store.
func NewHandlerWithSyntheticContinuityRepository(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, repository agentcontext.ContinuityRepository) (http.Handler, error) {
	if repository == nil {
		return nil, errors.New("synthetic Continuity repository is required")
	}
	handler := newHandler(evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, nil, "127.0.0.1:8787", "http://127.0.0.1:5173", "http://127.0.0.1:5174")
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		return nil, errors.New("synthetic Continuity repository could not be attached to the API")
	}
	closeable.api.continuityRepository = repository
	return closeable, nil
}

func NewHandlerWithLocalOrigins(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, coreAddress string, uiOrigins ...string) (http.Handler, error) {
	return NewHandlerWithLocalOriginsAndExecutionActivity(evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, nil, coreAddress, uiOrigins...)
}

func NewHandlerWithLocalOriginsAndExecutionActivity(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, activity ExecutionActivityReader, coreAddress string, uiOrigins ...string) (http.Handler, error) {
	return newHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, activity, nil, coreAddress, uiOrigins...)
}

func NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, activity ExecutionActivityReader, paypalIdentity PayPalIdentityLinker, coreAddress string, uiOrigins ...string) (http.Handler, error) {
	return NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndScrollResearch(evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, activity, paypalIdentity, nil, coreAddress, uiOrigins...)
}

func NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndScrollResearch(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, activity ExecutionActivityReader, paypalIdentity PayPalIdentityLinker, scrollResearch *scrollresearch.Connector, coreAddress string, uiOrigins ...string) (http.Handler, error) {
	return NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualification(evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, activity, paypalIdentity, nil, scrollResearch, coreAddress, uiOrigins...)
}

// NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualification creates the local API with an isolated PayPal qualification lane.
func NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualification(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, activity ExecutionActivityReader, paypalIdentity PayPalIdentityLinker, paypalQualification PayPalSandboxQualificationService, scrollResearch *scrollresearch.Connector, coreAddress string, uiOrigins ...string) (http.Handler, error) {
	return NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizer(
		evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, activity, paypalIdentity,
		paypalQualification, scrollResearch, nil, coreAddress, uiOrigins...,
	)
}

// NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizer creates the local API with a supplied runtime qualification status and owner-action gate.
func NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizer(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, activity ExecutionActivityReader, paypalIdentity PayPalIdentityLinker, paypalQualification PayPalSandboxQualificationService, scrollResearch *scrollresearch.Connector, authorizer SensitiveOwnerActionAuthorizer, coreAddress string, uiOrigins ...string) (http.Handler, error) {
	return NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizerAndOwnerVerification(
		evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, activity, paypalIdentity,
		paypalQualification, scrollResearch, authorizer, nil, coreAddress, uiOrigins...,
	)
}

// NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizerAndOwnerVerification adds the bounded first-owner and synthetic-action workflow. It does not qualify or unlock other protected APIs.
func NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizerAndOwnerVerification(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, activity ExecutionActivityReader, paypalIdentity PayPalIdentityLinker, paypalQualification PayPalSandboxQualificationService, scrollResearch *scrollresearch.Connector, authorizer SensitiveOwnerActionAuthorizer, ownerVerification *ownerauth.Manager, coreAddress string, uiOrigins ...string) (http.Handler, error) {
	if !validLocalAddress(coreAddress) || len(uiOrigins) == 0 {
		return nil, errors.New("local API endpoints must use 127.0.0.1 and explicit valid ports")
	}
	for _, uiOrigin := range uiOrigins {
		if !validLocalOrigin(uiOrigin) {
			return nil, errors.New("local API endpoints must use 127.0.0.1 and explicit valid ports")
		}
	}
	return newHandlerWithIdentityAndQualificationAndOwnerActionAuthorizerAndOwnerVerification(evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, activity, paypalIdentity, paypalQualification, scrollResearch, coreAddress, authorizer, ownerVerification, uiOrigins...), nil
}

func newHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, activity ExecutionActivityReader, paypalIdentity PayPalIdentityLinker, coreAddress string, uiOrigins ...string) (http.Handler, error) {
	if !validLocalAddress(coreAddress) || len(uiOrigins) == 0 {
		return nil, errors.New("local API endpoints must use 127.0.0.1 and explicit valid ports")
	}
	for _, uiOrigin := range uiOrigins {
		if !validLocalOrigin(uiOrigin) {
			return nil, errors.New("local API endpoints must use 127.0.0.1 and explicit valid ports")
		}
	}
	return newHandlerWithIdentity(evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, activity, paypalIdentity, nil, coreAddress, uiOrigins...), nil
}

func newHandler(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, activity ExecutionActivityReader, coreAddress string, uiOrigins ...string) http.Handler {
	return newHandlerWithIdentityAndQualificationAndOwnerActionAuthorizer(evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, activity, nil, nil, nil, coreAddress, nil, uiOrigins...)
}

func newHandlerWithIdentity(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, activity ExecutionActivityReader, paypalIdentity PayPalIdentityLinker, scrollResearch *scrollresearch.Connector, coreAddress string, uiOrigins ...string) http.Handler {
	return newHandlerWithIdentityAndQualification(evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, activity, paypalIdentity, nil, scrollResearch, coreAddress, uiOrigins...)
}

func newHandlerWithIdentityAndQualification(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, activity ExecutionActivityReader, paypalIdentity PayPalIdentityLinker, paypalQualification PayPalSandboxQualificationService, scrollResearch *scrollresearch.Connector, coreAddress string, uiOrigins ...string) http.Handler {
	return newHandlerWithIdentityAndQualificationAndOwnerActionAuthorizer(evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, activity, paypalIdentity, paypalQualification, scrollResearch, coreAddress, nil, uiOrigins...)
}

func newHandlerWithSensitiveOwnerActionAuthorizer(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, authorizer sensitiveOwnerActionAuthorizer) http.Handler {
	return newHandlerWithIdentityAndQualificationAndOwnerActionAuthorizer(evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, nil, nil, nil, nil, "127.0.0.1:8787", authorizer, "http://127.0.0.1:5173", "http://127.0.0.1:5174")
}

func newHandlerWithIdentityAndQualificationAndOwnerActionAuthorizer(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, activity ExecutionActivityReader, paypalIdentity PayPalIdentityLinker, paypalQualification PayPalSandboxQualificationService, scrollResearch *scrollresearch.Connector, coreAddress string, authorizer sensitiveOwnerActionAuthorizer, uiOrigins ...string) http.Handler {
	return newHandlerWithIdentityAndQualificationAndOwnerActionAuthorizerAndOwnerVerification(evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, activity, paypalIdentity, paypalQualification, scrollResearch, coreAddress, authorizer, nil, uiOrigins...)
}

func newHandlerWithIdentityAndQualificationAndOwnerActionAuthorizerAndOwnerVerification(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, activity ExecutionActivityReader, paypalIdentity PayPalIdentityLinker, paypalQualification PayPalSandboxQualificationService, scrollResearch *scrollresearch.Connector, coreAddress string, authorizer sensitiveOwnerActionAuthorizer, ownerVerification *ownerauth.Manager, uiOrigins ...string) http.Handler {
	var ownerWorkflow ownerVerificationWorkflow
	if ownerVerification != nil {
		ownerWorkflow = ownerVerification
	}
	var ownerSessions ownerSessionWorkflow
	if workflow, ok := ownerWorkflow.(ownerSessionWorkflow); ok {
		ownerSessions = workflow
	}
	h := &Handler{evidence: evidenceStore, wakes: wakeCoordinator, continuity: agentcontext.NewContinuityStore(), familySharing: agentcontext.NewFamilySharingStore(), grants: grantStore, mcpAccess: authority.NewMCPAccessStore(), mcpResearchProposals: authority.NewMCPResearchProposalStore(), ownerActionAuthorizer: authorizer, ownerVerification: ownerWorkflow, ownerSessions: ownerSessions, models: modelProvider, paypal: paypalScopes, paypalIdentity: paypalIdentity, paypalQualification: paypalQualification, uiReturnURL: "http://" + coreAddress + "/commitments/?view=workbench", activity: activity, scrollResearch: scrollResearch}
	if resident, ok := modelProvider.(modelqual.ResidencyController); ok {
		h.evaluations = modelqual.NewJobManager(modelProvider, resident)
	}
	if verifier, ok := activity.(ExecutionReceiptVerifier); ok {
		h.receipts = verifier
	}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, h)
	registerPassportRestartAcceptanceRoutes(mux, h)
	registerFamilySharingRoutes(mux, h)
	return &closeableHandler{Handler: h.localOnly(mux, coreAddress, uiOrigins...), api: h, close: func() {
		if h.evaluations != nil {
			h.evaluations.Close()
		}
		if h.scrollResearch != nil {
			h.scrollResearch.Close()
		}
	}}
}

func (h *Handler) scrollResearchStatus(w http.ResponseWriter, _ *http.Request) {
	if h.scrollResearch == nil {
		writeJSON(w, http.StatusOK, scrollresearch.New(scrollresearch.Config{}).Status())
		return
	}
	writeJSON(w, http.StatusOK, h.scrollResearch.Status())
}

func (h *Handler) callScrollResearchTool(w http.ResponseWriter, r *http.Request) {
	if h.scrollResearch == nil {
		writeError(w, http.StatusServiceUnavailable, "BHG Scroll Research is not configured in this local core")
		return
	}
	var body scrollResearchToolRequest
	if !decodeStrictJSON(w, r, &body) {
		return
	}
	result, err := h.scrollResearch.Call(r.Context(), r.PathValue("toolName"), body.Arguments)
	if err != nil {
		switch {
		case errors.Is(err, scrollresearch.ErrInvalidTool), errors.Is(err, scrollresearch.ErrInvalidArgs):
			writeError(w, http.StatusBadRequest, "the requested BHG Scroll Research tool or arguments are not allowed")
		case errors.Is(err, scrollresearch.ErrNotConfigured):
			writeError(w, http.StatusServiceUnavailable, "BHG Scroll Research is not configured for this request")
		default:
			writeError(w, http.StatusBadGateway, "the local research service could not provide a verified bounded response")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) workbench(w http.ResponseWriter, _ *http.Request) {
	wakes := h.wakes.Overview()
	if h.sensitiveAuthorizationAvailable() {
		if _, ok := h.models.(learning.LocalWakeAnalyzer); ok {
			wakes.Runtime = "local_review_only"
		}
	}
	writeJSON(w, http.StatusOK, workbenchResponse{
		APIContractVersion: workbenchAPIContractVersion,
		Evidence:           h.evidence.Overview(),
		Wakes:              wakes,
		ModelGrants:        h.grants.Overview(),
		SecurityBoundary:   h.securityBoundaryStatus(),
	})
}

func (h *Handler) readSecurityBoundary(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.securityBoundaryStatus())
}

func (h *Handler) listContinuityItems(w http.ResponseWriter, r *http.Request) {
	items, storeID, revision, err := h.continuitySnapshot(r.Context())
	if err != nil {
		writeContinuityRepositoryError(w, err)
		return
	}
	etag := continuityItemsETag(storeID, revision)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("ETag", etag)
	if matchesEntityTag(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	retention := agentcontext.ContinuityRetentionSessionOnly
	recovery := agentcontext.ContinuityRecoverySessionOnly
	if h.continuityRepository != nil {
		retention = agentcontext.ContinuityRetentionPersistentCandidate
		recovery = agentcontext.ContinuityRecoveryPersistentCandidate
	}
	writeJSON(w, http.StatusOK, continuityItemsResponse{
		Items: items, Retention: retention, Recovery: recovery, Vault: agentcontext.ContinuityVaultUnqualified,
	})
}

func (h *Handler) requestMCPAccess(w http.ResponseWriter, r *http.Request) {
	var body mcpAccessRequestBody
	if !decodeStrictJSON(w, r, &body) {
		return
	}
	items, revision := h.continuity.Snapshot()
	item, ok := findContinuityItem(items, body.ItemID)
	if !ok {
		writeError(w, http.StatusNotFound, "the requested Continuity item is not in this session")
		return
	}
	preview, ok := latestMCPContinuityItem(item)
	if !ok {
		writeError(w, http.StatusConflict, "the requested Continuity item has no readable version")
		return
	}
	digest, err := digestMCPContinuityItem(preview)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the exact Continuity version could not be bound to consent")
		return
	}
	request, err := h.mcpAccess.Request(authority.MCPAccessRequestInput{
		ItemID:          preview.ItemID,
		Purpose:         body.Purpose,
		Principal:       body.Principal,
		SourceSessionID: h.continuity.SessionID(),
		SourceRevision:  revision,
		SourceVersion:   preview.Version.Number,
		ContentSHA256:   digest,
	})
	if err != nil {
		switch {
		case errors.Is(err, authority.ErrMCPAccessInvalid):
			writeError(w, http.StatusBadRequest, "a specific purpose, valid MCP host identity, and current item version are required")
		case errors.Is(err, authority.ErrMCPAccessState):
			writeError(w, http.StatusTooManyRequests, "the MCP access queue is full; resolve an existing request first")
		default:
			writeError(w, http.StatusInternalServerError, "the MCP access request could not be created")
		}
		return
	}
	writeJSON(w, http.StatusCreated, map[string]authority.MCPAccessRequest{"request": request})
}

func (h *Handler) listMCPAccessRequests(w http.ResponseWriter, _ *http.Request) {
	items, revision := h.continuity.Snapshot()
	requests := h.mcpAccess.List()
	views := make([]mcpAccessRequestView, 0, len(requests))
	securityStatus := h.securityBoundaryStatus()
	sensitivePreviewAvailable := securityStatus.sensitiveAuthorizationAvailable()
	executionTarget := currentHostPreviewExecutionTarget(securityStatus, "consent-preview-only",
		execution.OperationCapabilityRequirement{Code: "owner-verification", Status: securityStatus.HostCapabilities.OwnerVerification, NeededFor: "Review and approve the exact note version for one host read."},
		execution.OperationCapabilityRequirement{Code: "same-user-process-isolation", Status: securityStatus.HostCapabilities.SameUserProcessIsolation, NeededFor: "Protect the BHG owner interface and consent request from unrelated local processes."},
	)
	for _, request := range requests {
		view := mcpAccessRequestView{Request: request}
		if sensitivePreviewAvailable && (request.Status == "pending" || request.Status == "approved") {
			if preview, current := currentMCPContinuityItem(items, h.continuity.SessionID(), revision, request); current {
				view.Preview = &preview
				view.SourceCurrent = true
			}
		}
		releaseStatus, releaseReason := mcpAccessReleaseStatus(request.Status, sensitivePreviewAvailable, view.SourceCurrent)
		view.EgressPreview = mcpEgressPreview{
			PolicyVersion: request.PolicyVersion, Destination: request.Destination, Retention: request.Retention, Purpose: request.Purpose,
			Fields: append([]string(nil), request.Fields...), Scope: request.Scope,
			ReceiptFields:  append([]string(nil), mcpContinuityReadReceiptFields...),
			ExcludedFields: append([]string(nil), request.ExcludedFields...), RedactedFields: append([]string{}, request.RedactedFields...),
			ExecutionTarget: executionTarget, ReleaseStatus: releaseStatus, ReleaseReason: releaseReason, ProviderDispatchPerformed: false,
		}
		views = append(views, view)
	}
	writeJSON(w, http.StatusOK, mcpAccessRequestListResponse{
		Requests: views, ReadOnly: true, SensitivePreviewAvailable: sensitivePreviewAvailable,
	})
}

var mcpContinuityReadReceiptFields = []string{
	"request.id", "request.tool", "request.item_id", "request.purpose", "request.principal", "request.principal_verified",
	"request.destination", "request.retention.bhg", "request.retention.mcp_host", "request.retention.model_provider",
	"request.fields", "request.policy_version", "request.scope", "request.excluded_fields",
	"request.redacted_fields", "request.source_session_id", "request.source_revision", "request.source_version",
	"request.arguments_sha256", "request.content_sha256", "request.status", "request.created_at", "request.expires_at",
	"request.approved_at", "request.consumed_at",
}

func mcpAccessReleaseStatus(status string, sensitivePreviewAvailable, sourceCurrent bool) (string, string) {
	if !sensitivePreviewAvailable {
		return "blocked_owner_verification", "BHG hides the exact note preview and blocks any MCP host read until same-user isolation and OS-backed owner verification qualify."
	}
	if (status == "pending" || status == "approved") && !sourceCurrent {
		return "blocked_source_changed", "The selected note version changed, so BHG blocked the host read. Review the current version and create a fresh request."
	}
	switch status {
	case "pending":
		return "blocked_owner_approval", "BHG has not returned note content to the MCP host. Review the exact current version and approve this request before its one-use read."
	case "approved":
		return "approved_waiting_for_one_use_read", "The exact current version is approved but not returned. Only the matching MCP host can consume this approval for one read before it expires."
	case "consumed":
		return "blocked_replay", "This one-use request has been consumed; BHG will not return the note again without a fresh owner review."
	default:
		return "blocked_inactive_request", "This request is denied, revoked, expired, or otherwise inactive; BHG will not return note content through it."
	}
}

func (h *Handler) decideMCPAccess(w http.ResponseWriter, r *http.Request) {
	var body mcpAccessDecisionBody
	if !decodeStrictJSON(w, r, &body) {
		return
	}
	requestID := r.PathValue("requestID")
	var request authority.MCPAccessRequest
	var err error
	switch body.Decision {
	case "approve":
		found, ok := findMCPAccessRequest(h.mcpAccess.List(), requestID)
		if !ok {
			writeError(w, http.StatusNotFound, "MCP access request not found")
			return
		}
		items, revision := h.continuity.Snapshot()
		if _, current := currentMCPContinuityItem(items, h.continuity.SessionID(), revision, found); !current {
			writeError(w, http.StatusConflict, "the requested Continuity item changed; deny this request and ask for a fresh preview")
			return
		}
		request, err = h.mcpAccess.Approve(requestID)
	case "deny":
		request, err = h.mcpAccess.Deny(requestID)
	case "revoke":
		request, err = h.mcpAccess.Revoke(requestID)
	default:
		writeError(w, http.StatusBadRequest, "decision must be approve, deny, or revoke")
		return
	}
	if err != nil {
		writeMCPAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]authority.MCPAccessRequest{"request": request})
}

func (h *Handler) readMCPContinuityItem(w http.ResponseWriter, r *http.Request) {
	var body mcpContinuityReadBody
	if !decodeStrictJSON(w, r, &body) {
		return
	}
	requestID := r.PathValue("requestID")
	request, ok := findMCPAccessRequest(h.mcpAccess.List(), requestID)
	if !ok {
		writeError(w, http.StatusNotFound, "MCP access request not found")
		return
	}
	var preview mcpContinuityItem
	var consumed authority.MCPAccessRequest
	err := h.continuity.WithItemSnapshot(request.ItemID, func(item agentcontext.ContinuityItem, sessionID string, revision uint64) error {
		candidate, current := currentMCPContinuityItem([]agentcontext.ContinuityItem{item}, sessionID, revision, request)
		if !current {
			return errMCPAccessSourceChanged
		}
		preview = candidate
		var err error
		consumed, err = h.mcpAccess.Consume(requestID, body.Principal)
		return err
	})
	if errors.Is(err, errMCPAccessSourceChanged) || errors.Is(err, agentcontext.ErrContinuityNotFound) {
		if request.Status == "approved" {
			_, _ = h.mcpAccess.Revoke(requestID)
		}
		writeError(w, http.StatusConflict, "the approved Continuity version changed; access was blocked and the request must be renewed")
		return
	}
	if err != nil {
		writeMCPAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, mcpContinuityReadResponse{Request: consumed, Item: preview})
}

var errMCPAccessSourceChanged = errors.New("MCP access source changed")

func writeMCPAccessError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, authority.ErrMCPAccessMissing):
		writeError(w, http.StatusNotFound, "MCP access request not found")
	case errors.Is(err, authority.ErrMCPAccessExpired):
		writeError(w, http.StatusGone, "MCP access request expired")
	case errors.Is(err, authority.ErrMCPAccessState):
		writeError(w, http.StatusConflict, "MCP access request is not approved for this action")
	default:
		writeError(w, http.StatusConflict, "MCP access request could not be used")
	}
}

func findMCPAccessRequest(requests []authority.MCPAccessRequest, id string) (authority.MCPAccessRequest, bool) {
	for _, request := range requests {
		if request.ID == id {
			return request, true
		}
	}
	return authority.MCPAccessRequest{}, false
}

func findContinuityItem(items []agentcontext.ContinuityItem, id string) (agentcontext.ContinuityItem, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return agentcontext.ContinuityItem{}, false
}

func latestMCPContinuityItem(item agentcontext.ContinuityItem) (mcpContinuityItem, bool) {
	if len(item.Versions) == 0 {
		return mcpContinuityItem{}, false
	}
	return mcpContinuityItem{ItemID: item.ID, Kind: item.Kind, Version: item.Versions[len(item.Versions)-1]}, true
}

func currentMCPContinuityItem(items []agentcontext.ContinuityItem, sessionID string, revision uint64, request authority.MCPAccessRequest) (mcpContinuityItem, bool) {
	if request.SourceSessionID != sessionID || request.SourceRevision != revision {
		return mcpContinuityItem{}, false
	}
	item, ok := findContinuityItem(items, request.ItemID)
	if !ok {
		return mcpContinuityItem{}, false
	}
	preview, ok := latestMCPContinuityItem(item)
	if !ok || preview.Version.Number != request.SourceVersion {
		return mcpContinuityItem{}, false
	}
	digest, err := digestMCPContinuityItem(preview)
	return preview, err == nil && digest == request.ContentSHA256
}

func digestMCPContinuityItem(item mcpContinuityItem) (string, error) {
	encoded, err := json.Marshal(item)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func (h *Handler) createContinuityItem(w http.ResponseWriter, r *http.Request) {
	var request agentcontext.ContinuityInput
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if h.continuityRepository != nil {
		storeID, revision, ok := continuityMutationPrecondition(w, r)
		if !ok {
			return
		}
		item, nextRevision, err := h.continuityRepository.Create(r.Context(), storeID, revision, request)
		if err != nil {
			writeContinuityRepositoryError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("ETag", continuityItemsETag(storeID, nextRevision))
		writeJSON(w, http.StatusCreated, item)
		return
	}
	if h.continuity == nil {
		writeError(w, http.StatusServiceUnavailable, "the process-session Continuity store is unavailable")
		return
	}
	if len(r.Header.Values("If-Match")) > 0 {
		expectedSessionID, expectedRevision, ok := continuityMutationPrecondition(w, r)
		if !ok {
			return
		}
		item, nextRevision, err := h.continuity.CreateBound(request, expectedSessionID, expectedRevision)
		if err != nil {
			writeContinuityRepositoryError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("ETag", continuityItemsETag(expectedSessionID, nextRevision))
		writeJSON(w, http.StatusCreated, item)
		return
	}
	item, err := h.continuity.Create(request)
	if errors.Is(err, agentcontext.ErrContinuityInvalid) {
		writeError(w, http.StatusBadRequest, "continuity item kind, title, or body is invalid")
		return
	}
	if errors.Is(err, agentcontext.ErrContinuityLimit) {
		writeError(w, http.StatusInsufficientStorage, "the in-memory Continuity session is full; remove items or older context before adding more")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create continuity item")
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *Handler) reviseContinuityItem(w http.ResponseWriter, r *http.Request) {
	var request agentcontext.ContinuityVersionInput
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if h.continuityRepository != nil {
		storeID, revision, ok := continuityMutationPrecondition(w, r)
		if !ok {
			return
		}
		item, nextRevision, err := h.continuityRepository.Revise(r.Context(), storeID, revision, r.PathValue("itemID"), request)
		if err != nil {
			writeContinuityRepositoryError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("ETag", continuityItemsETag(storeID, nextRevision))
		writeJSON(w, http.StatusOK, item)
		return
	}
	if h.continuity == nil {
		writeError(w, http.StatusServiceUnavailable, "the process-session Continuity store is unavailable")
		return
	}
	item, err := h.continuity.Revise(r.PathValue("itemID"), request)
	if errors.Is(err, agentcontext.ErrContinuityNotFound) {
		writeError(w, http.StatusNotFound, "continuity item not found")
		return
	}
	if errors.Is(err, agentcontext.ErrContinuityInvalid) {
		writeError(w, http.StatusBadRequest, "continuity title or body is invalid")
		return
	}
	if errors.Is(err, agentcontext.ErrContinuityLimit) {
		writeError(w, http.StatusInsufficientStorage, "the in-memory Continuity session reached its version or memory limit; remove the item before adding more wording")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not revise continuity item")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *Handler) deleteContinuityItem(w http.ResponseWriter, r *http.Request) {
	if h.continuityRepository != nil {
		writeError(w, http.StatusConflict, "use the exact-version Continuity forget action for a repository-backed item")
		return
	}
	if h.continuity == nil {
		writeError(w, http.StatusServiceUnavailable, "the process-session Continuity store is unavailable")
		return
	}
	if err := h.continuity.Delete(r.PathValue("itemID")); err != nil {
		if errors.Is(err, agentcontext.ErrContinuityNotFound) {
			writeError(w, http.StatusNotFound, "continuity item not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not remove continuity item")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) clearContinuityItems(w http.ResponseWriter, _ *http.Request) {
	if h.continuityRepository != nil {
		writeError(w, http.StatusConflict, "bulk removal is unavailable for a repository-backed Continuity store")
		return
	}
	if h.continuity == nil {
		writeError(w, http.StatusServiceUnavailable, "the process-session Continuity store is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, continuityClearResponse{Removed: h.continuity.Clear()})
}

func (h *Handler) continuitySnapshot(ctx context.Context) ([]agentcontext.ContinuityItem, string, uint64, error) {
	if h.continuityRepository != nil {
		snapshot, err := h.continuityRepository.Snapshot(ctx)
		if err != nil {
			return nil, "", 0, err
		}
		if strings.TrimSpace(snapshot.StoreID) == "" {
			return nil, "", 0, agentcontext.ErrContinuityRepositoryCorrupt
		}
		return snapshot.Items, snapshot.StoreID, snapshot.Revision, nil
	}
	if h.continuity == nil {
		return nil, "", 0, agentcontext.ErrContinuityRepositoryUnavailable
	}
	items, revision := h.continuity.Snapshot()
	return items, h.continuity.SessionID(), revision, nil
}

func (h *Handler) dispatchReadiness(w http.ResponseWriter, r *http.Request) {
	readiness := execution.ReadDispatchReadiness()
	var adapterGate *execution.DispatchGate
	var providerGate *execution.DispatchGate
	var userCapabilityGate *execution.DispatchGate
	for index := range readiness.Gates {
		switch readiness.Gates[index].Code {
		case "adapter_qualified":
			adapterGate = &readiness.Gates[index]
		case "provider_permission":
			providerGate = &readiness.Gates[index]
		case "user_capability":
			userCapabilityGate = &readiness.Gates[index]
		}
	}
	if providerGate == nil || userCapabilityGate == nil {
		writeJSON(w, http.StatusOK, readiness)
		return
	}
	if adapterGate != nil {
		applyPayPalSandboxQualificationEvidence(r.Context(), h.paypalQualification, adapterGate)
	}
	appScopeReceiptAvailable := false
	appScopeInvoiceRead := false
	appScopeInvoiceManage := false
	var appScopeErr error
	if h.paypal != nil {
		status, err := h.paypal.Latest(r.Context())
		appScopeErr = err
		switch {
		case errors.Is(err, execution.ErrPayPalNotConfigured):
			providerGate.EvidenceSummary = "Sandbox credentials are not configured, so no current-app scope receipt can be selected. Use the explicit check below after setup; app scopes still do not verify merchant authority."
		case errors.Is(err, execution.ErrPayPalScopeCheckNotFound):
			providerGate.EvidenceSummary = "No saved app-scope receipt exists for the currently configured Sandbox client. Use the explicit check below to record app scopes; merchant authority remains a separate requirement."
		case errors.Is(err, execution.ErrLedgerQuarantined):
			providerGate.EvidenceSummary = "Saved app-scope evidence is unavailable while the execution ledger is quarantined."
		case errors.Is(err, execution.ErrLedgerUnavailable):
			providerGate.EvidenceSummary = "Saved app-scope evidence could not be read from the local execution ledger."
		case err != nil:
			providerGate.EvidenceSummary = "Saved app-scope evidence is unavailable; the provider-permission gate remains closed."
		default:
			invoiceRead := "missing"
			if status.InvoiceRead {
				invoiceRead = "present"
			}
			invoiceManage := "missing"
			if status.InvoiceManage {
				invoiceManage = "present"
			}
			providerGate.EvidenceSummary = "Latest saved Sandbox app-scope receipt reports invoice read " + invoiceRead + " and invoice manage (readwrite) " + invoiceManage + ". PayPal documents this readwrite scope for invoice create, update, delete, send, and payment-record endpoints; BHG currently exposes only the six-gate draft-create path. These scopes do not verify the connected merchant or account-level authority."
			checkedAt := status.CheckedAt.UTC()
			providerGate.CheckedAt = &checkedAt
			providerGate.EvidenceSHA256 = status.EvidenceSHA256
			appScopeReceiptAvailable = status.CheckID != ""
			appScopeInvoiceRead = status.InvoiceRead
			appScopeInvoiceManage = status.InvoiceManage
			if appScopeReceiptAvailable {
				providerGate.Evidence = append(providerGate.Evidence, execution.DispatchGateEvidence{
					GateCode: "provider_permission", Type: "paypal_app_scopes", Label: "Sandbox app-scope receipt",
					Summary:   "Invoice read " + invoiceRead + "; invoice manage (readwrite) " + invoiceManage + ". PayPal documents this scope for invoice create, update, delete, send, and payment-record endpoints; BHG currently exposes only gated draft creation.",
					ReceiptID: status.CheckID, EvidenceSHA256: status.EvidenceSHA256, CheckedAt: &checkedAt,
				})
			}
		}
	}
	var identitySnapshot execution.PayPalSandboxAccountIdentitySnapshot
	var identityErr error
	if h.paypalIdentity != nil {
		identitySnapshot, identityErr = h.paypalIdentity.Snapshot(r.Context())
		switch {
		case errors.Is(identityErr, execution.ErrLedgerQuarantined) || identitySnapshot.LedgerQuarantined:
			providerGate.Reason = "The execution ledger is quarantined; connected-account identity and permission cannot be qualified."
		case identityErr != nil:
			providerGate.Reason = "The saved connected-account identity receipt could not be read; account-level invoice permission remains unverified."
		case identitySnapshot.Status == nil && !identitySnapshot.Configured:
			providerGate.Reason = "Sandbox identity credentials are not configured; connected-account permission remains unverified."
		case identitySnapshot.Status == nil && !identitySnapshot.RedirectConfigured:
			providerGate.Reason = "The exact Sandbox identity return URL is not configured; connected-account evidence is unavailable."
		case identitySnapshot.Status == nil:
			providerGate.Reason = "No owner-consented connected Sandbox identity receipt is recorded; account-level permission remains unverified."
		default:
			status := identitySnapshot.Status
			verifiedAccount := "no"
			if status.VerifiedAccount {
				verifiedAccount = "yes"
			}
			accountReference := status.AccountReference
			if accountReference == "" {
				accountReference = "unavailable"
			}
			checkedAt := status.CheckedAt.UTC()
			providerGate.Evidence = append(providerGate.Evidence, execution.DispatchGateEvidence{
				GateCode: "provider_permission", Type: "paypal_account_identity", Label: "Sandbox account-identity receipt",
				Summary:   "Account type " + status.AccountType + "; PayPal verified-account flag " + verifiedAccount + "; local account reference " + accountReference + ". This does not establish invoice permission.",
				ReceiptID: status.CheckID, EvidenceSHA256: status.EvidenceSHA256, CheckedAt: &checkedAt,
			})
			switch {
			case !appScopeReceiptAvailable:
				providerGate.Reason = "A connected-account identity observation is available, but no current Sandbox app-scope receipt exists and account-level invoice permission remains unverified."
			case !appScopeInvoiceRead || !appScopeInvoiceManage:
				providerGate.Reason = "The app-scope and account-identity receipts are available, but a required invoice-read or invoice-manage (readwrite) scope is missing and account-level invoice permission remains unverified."
			default:
				providerGate.Reason = "The app-scope and account-identity receipts are available, but no trusted evaluator verifies account-level invoice permission."
			}
		}
	}
	if h.paypal != nil || h.paypalIdentity != nil {
		switch {
		case h.paypal == nil:
			setDispatchGateNextAction(providerGate, "engineering", "Connect the current-app Sandbox scope reader so BHG can verify and retain the app permission receipt before owner consent.", "", "")
		case errors.Is(appScopeErr, execution.ErrPayPalNotConfigured):
			setDispatchGateNextAction(providerGate, "owner", "Configure the Sandbox app credentials, then record the current app's invoice-read and draft-create scope receipt.", "paypal-scope-title", "Open Sandbox app access")
		case errors.Is(appScopeErr, execution.ErrLedgerQuarantined), errors.Is(appScopeErr, execution.ErrLedgerUnavailable), appScopeErr != nil && !errors.Is(appScopeErr, execution.ErrPayPalScopeCheckNotFound):
			setDispatchGateNextAction(providerGate, "engineering", "Restore trusted local access to the saved scope evidence; do not bypass quarantine or recreate a receipt to clear this blocker.", "", "")
		case errors.Is(appScopeErr, execution.ErrPayPalScopeCheckNotFound), !appScopeReceiptAvailable:
			setDispatchGateNextAction(providerGate, "owner", "Record a fresh Sandbox app-scope receipt, then complete the connected-account identity check.", "paypal-scope-title", "Open Sandbox app access")
		case !appScopeInvoiceRead || !appScopeInvoiceManage:
			setDispatchGateNextAction(providerGate, "owner", "Enable invoice read and invoice manage (readwrite) for this Sandbox app, then record a fresh scope receipt. The readwrite scope is broader than BHG's current draft-create route.", "paypal-scope-title", "Open Sandbox app access")
		case h.paypalIdentity == nil:
			setDispatchGateNextAction(providerGate, "engineering", "Connect the owner-consented Sandbox identity reader so the current merchant account can be observed without exposing account identifiers.", "", "")
		case errors.Is(identityErr, execution.ErrLedgerQuarantined), identitySnapshot.LedgerQuarantined, identityErr != nil:
			setDispatchGateNextAction(providerGate, "engineering", "Restore trusted local access to the saved account-identity evidence before asking the owner to repeat consent.", "", "")
		case !identitySnapshot.Configured:
			setDispatchGateNextAction(providerGate, "owner", "Configure the Sandbox identity credentials for the account you intend BHG to manage.", "paypal-identity-title", "Open account identity setup")
		case !identitySnapshot.RedirectConfigured:
			setDispatchGateNextAction(providerGate, "owner", "Configure the exact local Sandbox identity return URL before starting the consented account check.", "paypal-identity-title", "Open account identity setup")
		case identitySnapshot.Status == nil:
			setDispatchGateNextAction(providerGate, "owner", "Complete the owner-consented Sandbox account-identity check for the merchant account you intend BHG to manage.", "paypal-identity-title", "Open account identity check")
		default:
			setDispatchGateNextAction(providerGate, "engineering", "Build and qualify the trusted account-level permission evaluator and bind its decision to the authenticated BHG owner and this merchant account. Existing scope and identity receipts are observations only.", "", "")
		}
	}
	if checker, ok := h.paypal.(PayPalInvoiceReadEndpointChecker); ok {
		status, err := checker.LatestInvoiceReadEndpoint(r.Context())
		if err == nil && status.CheckID != "" {
			summary := "PayPal Sandbox accepted the read-only synthetic-number search; this does not prove merchant role or draft-create permission."
			if !status.EndpointAccessible {
				summary = "PayPal Sandbox denied the read-only synthetic-number search; no provider state was changed."
			} else if status.ProbeMatchedExistingInvoice {
				summary = "The read-only synthetic-number search responded but unexpectedly matched an invoice; BHG discarded invoice details. This does not prove merchant role or draft-create permission."
			}
			checkedAt := status.CheckedAt.UTC()
			providerGate.Evidence = append(providerGate.Evidence, execution.DispatchGateEvidence{
				GateCode: "provider_permission", Type: "paypal_invoice_read_endpoint", Label: "Sandbox invoice-read endpoint receipt",
				Summary: summary, ReceiptID: status.CheckID, EvidenceSHA256: status.EvidenceSHA256, CheckedAt: &checkedAt,
			})
		}
	}
	if evaluator, ok := h.paypalIdentity.(interface {
		ApplyCurrentPayPalPermissionGate(context.Context, execution.FreshnessPolicy, time.Time, *execution.DispatchGate) bool
	}); ok {
		// Keep the separately listed scope and identity observations visible,
		// while letting the trusted execution-plane evaluator provide the gate
		// decision. The current evaluator remains closed until it has an
		// integrity-verified account-level merchant-permission receipt.
		observationSummary := providerGate.EvidenceSummary
		evaluator.ApplyCurrentPayPalPermissionGate(
			r.Context(), paypalPermissionAssessmentFreshnessPolicy(), time.Now().UTC(), providerGate,
		)
		if providerGate.Status != "qualified" && observationSummary != "" {
			providerGate.EvidenceSummary = observationSummary
		}
	}
	if capabilityManager, ok := h.paypalIdentity.(PayPalDraftCapabilityManager); ok {
		capability, err := capabilityManager.CurrentDraftCapability(r.Context())
		switch {
		case errors.Is(err, execution.ErrLedgerQuarantined):
			userCapabilityGate.Reason = "The execution ledger is quarantined; the local BHG capability grant cannot be verified."
			setDispatchGateNextAction(userCapabilityGate, "engineering", "Resolve the execution-ledger quarantine through a reviewed recovery path before relying on local capability evidence.", "", "")
		case errors.Is(err, execution.ErrExecutionReceiptIntegrity):
			userCapabilityGate.Reason = "The local capability or history integrity check failed; this grant cannot be relied on."
			setDispatchGateNextAction(userCapabilityGate, "engineering", "Inspect the local execution ledger and its append-only history before recording any new grant.", "", "")
		case err != nil:
			userCapabilityGate.Reason = "The local BHG capability grant could not be verified from the current Sandbox account evidence."
			setDispatchGateNextAction(userCapabilityGate, "engineering", "Restore trusted local access to the current Sandbox identity and capability evidence.", "", "")
		case capability.Active:
			evaluatedAt := time.Now().UTC()
			qualified := execution.ApplyDispatchGateEvaluation(userCapabilityGate, execution.DispatchGateEvaluation{
				GateCode: "user_capability", EvaluatorID: execution.DispatchGateEvaluatorUserCapability,
				Outcome:     execution.DispatchGateEvaluationQualified,
				Reason:      "An explicit local BHG grant is active for invoice.draft.create on this linked Sandbox account. This does not establish PayPal permission or enable provider writes.",
				EvaluatedAt: evaluatedAt,
				Evidence: &execution.DispatchGateEvidence{
					GateCode: "user_capability", Type: "bhg_user_capability", Label: "Local BHG capability grant",
					Summary:   "The immutable local capability receipt is bound to the currently linked Sandbox account and this PayPal app.",
					ReceiptID: capability.GrantID, EvidenceSHA256: capability.EvidenceSHA256, CheckedAt: capability.GrantedAt,
				},
			}, evaluatedAt)
			if qualified {
				setDispatchGateNextAction(userCapabilityGate, "owner", "Revoke this local BHG capability if you no longer want the app to prepare invoice drafts for this Sandbox account.", "paypal-draft-capability-title", "Review BHG capability")
			} else {
				setDispatchGateNextAction(userCapabilityGate, "engineering", "Inspect the current capability grant receipt and evaluator result; the local capability remains unqualified.", "", "")
			}
		case !capability.Configured:
			userCapabilityGate.Reason = "Sandbox credentials are not configured, so BHG cannot bind a local capability grant to the intended account."
			setDispatchGateNextAction(userCapabilityGate, "owner", "Configure the Sandbox app, then complete the connected-account identity check before granting BHG a local capability.", "paypal-identity-title", "Open account identity setup")
		case !capability.LinkedAccount:
			userCapabilityGate.Reason = "No connected Sandbox account identity is available to bind the local capability grant."
			setDispatchGateNextAction(userCapabilityGate, "owner", "Complete the consented Sandbox account identity check for the account you intend BHG to manage.", "paypal-identity-title", "Open account identity check")
		default:
			userCapabilityGate.Reason = "No active local BHG capability grant exists for invoice.draft.create on the current Sandbox account."
			userCapabilityGate.EvidenceSummary = "A linked Sandbox account is available; explicit BHG capability consent is still required."
			setDispatchGateNextAction(userCapabilityGate, "owner", "Review and grant BHG the local invoice.draft.create capability for this Sandbox account.", "paypal-draft-capability-title", "Review BHG capability")
		}
	}
	writeJSON(w, http.StatusOK, readiness)
}

func setDispatchGateNextAction(gate *execution.DispatchGate, owner, action, targetID, targetText string) {
	gate.NextActionOwner = owner
	gate.NextAction = action
	gate.ActionTargetID = targetID
	gate.ActionTargetText = targetText
}

func applyPayPalSandboxQualificationEvidence(ctx context.Context, service PayPalSandboxQualificationService, gate *execution.DispatchGate) {
	if service == nil || gate == nil {
		return
	}

	runs, err := service.ListRuns(ctx, 20)
	switch {
	case err != nil:
		gate.EvidenceSummary = "Saved bounded Sandbox qualification receipts could not be read; no adapter result is available."
		setDispatchGateNextAction(gate, "engineering", "Restore trusted read access to the existing qualification receipts; do not start a repeat run until the prior outcome is known.", "paypal-qualification", "Review Sandbox qualification")
		return
	case !runs.ReadOnly:
		gate.EvidenceSummary = "Qualification history did not confirm read-only access, so no receipt was accepted for this readiness view."
		setDispatchGateNextAction(gate, "engineering", "Restore the read-only qualification history contract before relying on Sandbox run evidence.", "paypal-qualification", "Review Sandbox qualification")
		return
	case len(runs.Runs) == 0:
		return
	}

	run := runs.Runs[0]
	if !run.ReceiptIntegrityVerified {
		gate.Reason = "The latest retained Sandbox qualification receipt failed integrity verification; adapter behavior remains unqualified."
		gate.EvidenceSummary = "The run outcome is UNKNOWN. Do not repeat the Sandbox operation until the account state and retained receipt have been reviewed."
		setDispatchGateNextAction(gate, "owner", "Inspect the Sandbox account and review the invalid run receipt with engineering before any retry.", "paypal-qualification", "Review Sandbox run history")
		return
	}

	state, ok := payPalQualificationStateLabel(run.State)
	incompleteOutcome := run.State == "unknown" || run.State == "incomplete"
	if !ok || (!run.Finished && !incompleteOutcome) || run.NormalDispatchEnabled || run.AdapterGate != "not_qualified" || !isPayPalQualificationRunID(run.RunID) || run.UpdatedAt.IsZero() {
		gate.Reason = "The latest retained Sandbox qualification receipt could not be safely summarized; adapter behavior remains unqualified."
		gate.EvidenceSummary = "The adapter receipt is inconsistent or incomplete. No qualification decision was inferred from it."
		setDispatchGateNextAction(gate, "engineering", "Investigate the inconsistent or incomplete Sandbox qualification receipt before another run.", "paypal-qualification", "Review Sandbox qualification")
		return
	}

	checkedAt := run.UpdatedAt.UTC()
	gate.CheckedAt = &checkedAt
	gate.Reason = "The latest bounded Sandbox adapter run reports " + state + "; this is candidate evidence only and does not qualify the adapter gate."
	gate.Evidence = append(gate.Evidence, execution.DispatchGateEvidence{
		GateCode: gate.Code, Type: "paypal_sandbox_adapter_candidate", Label: "Bounded Sandbox adapter run",
		Summary:   "Integrity-verified local receipt: " + state + ". This candidate report does not qualify the adapter gate or enable normal dispatch.",
		ReceiptID: run.RunID, CheckedAt: &checkedAt,
	})
	if run.ProviderStateChangeAttempted || run.State == "unknown" {
		setDispatchGateNextAction(gate, "owner", "Review the retained run and reconcile any Sandbox drafts before repeating a run; this candidate receipt does not qualify the adapter.", "paypal-qualification", "Review Sandbox run history")
		return
	}
	setDispatchGateNextAction(gate, "engineering", "Review this exact retained candidate report against independent expected results, then qualify the adapter with a trusted evaluator. Normal dispatch must stay closed until all six gates pass.", "paypal-qualification", "Review Sandbox qualification")
}

func payPalQualificationStateLabel(state string) (string, bool) {
	switch state {
	case "candidate_pass":
		return "candidate checks completed", true
	case "review_required":
		return "review required", true
	case "unknown":
		return "UNKNOWN", true
	case "failed":
		return "failed", true
	case "incomplete":
		return "incomplete", true
	default:
		return "", false
	}
}

func isPayPalQualificationRunID(runID string) bool {
	if len(runID) != 36 || !strings.HasPrefix(runID, "pqr_") {
		return false
	}
	_, err := hex.DecodeString(runID[4:])
	return err == nil
}

func (h *Handler) scanModels(w http.ResponseWriter, r *http.Request) {
	catalog, err := h.models.Scan(r.Context())
	if err != nil {
		if errors.Is(err, context.Canceled) && r.Context().Err() != nil {
			return
		}
		writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local model runtime is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, catalog)
}

func (h *Handler) modelEvaluationPolicy(w http.ResponseWriter, _ *http.Request) {
	policy, err := modelqual.CurrentEvaluationPolicy()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the fixed synthetic evaluation policy could not be loaded")
		return
	}
	writeJSON(w, http.StatusOK, policy)
}

func (h *Handler) listModelEvaluations(w http.ResponseWriter, _ *http.Request) {
	if h.evaluations == nil {
		writeJSON(w, http.StatusOK, []modelqual.EvaluationJob{})
		return
	}
	writeJSON(w, http.StatusOK, h.evaluations.List())
}

func (h *Handler) startModelEvaluation(w http.ResponseWriter, r *http.Request) {
	if h.evaluations == nil {
		writeError(w, http.StatusServiceUnavailable, "the local model evaluation runner is unavailable in this build")
		return
	}
	var request modelqual.EvaluationRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	job, err := h.evaluations.Start(r.Context(), request)
	switch {
	case errors.Is(err, modelqual.ErrEvaluationInvalid):
		writeError(w, http.StatusBadRequest, "select an installed model digest and choose 1-3 iterations and 1-3 cold/warm cycles")
		return
	case errors.Is(err, modelqual.ErrEvaluationAlreadyRunning):
		writeError(w, http.StatusConflict, "another local model evaluation is already running")
		return
	case errors.Is(err, modelqual.ErrEvaluationModelMissing):
		writeError(w, http.StatusConflict, "the selected local model digest is no longer installed; refresh model inventory")
		return
	case errors.Is(err, modelqual.ErrEvaluationRuntime):
		writeError(w, http.StatusServiceUnavailable, "the fixed loopback local model runtime is unavailable")
		return
	case errors.Is(err, modelqual.ErrEvaluationManagerClosed):
		writeError(w, http.StatusServiceUnavailable, "the local model evaluation runner is shutting down")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "the synthetic model evaluation could not be prepared")
		return
	}
	w.Header().Set("Location", "/api/v1/models/evaluations/"+job.ID)
	writeJSON(w, http.StatusAccepted, job)
}

func (h *Handler) getModelEvaluation(w http.ResponseWriter, r *http.Request) {
	if h.evaluations == nil {
		writeError(w, http.StatusServiceUnavailable, "the local model evaluation runner is unavailable in this build")
		return
	}
	job, err := h.evaluations.Get(r.PathValue("jobID"))
	if errors.Is(err, modelqual.ErrEvaluationNotFound) {
		writeError(w, http.StatusNotFound, "model evaluation job not found in this core session")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "model evaluation status could not be read")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (h *Handler) cancelModelEvaluation(w http.ResponseWriter, r *http.Request) {
	if h.evaluations == nil {
		writeError(w, http.StatusServiceUnavailable, "the local model evaluation runner is unavailable in this build")
		return
	}
	job, err := h.evaluations.Cancel(r.PathValue("jobID"))
	if errors.Is(err, modelqual.ErrEvaluationNotFound) {
		writeError(w, http.StatusNotFound, "model evaluation job not found in this core session")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "model evaluation cancellation could not be requested")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (h *Handler) grantModel(w http.ResponseWriter, r *http.Request) {
	var request grantModelRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	detail, err := h.evidence.Detail(request.SourceID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	catalog, err := h.models.Scan(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "local model runtime is unavailable")
		return
	}
	model, ok := findModel(catalog, request.ModelName, request.ModelDigest)
	if !ok {
		writeError(w, http.StatusConflict, "selected model is no longer installed with that digest")
		return
	}
	grant, err := h.grants.Grant(detail.Source.ID, detail.Source.SHA256, model.Name, model.Digest)
	if err != nil {
		writeError(w, http.StatusBadRequest, "source or model identity is invalid")
		return
	}
	writeJSON(w, http.StatusCreated, grant)
}

func (h *Handler) revokeModelGrant(w http.ResponseWriter, r *http.Request) {
	grantID := r.PathValue("grantID")
	h.wakeAnalysisGrantMu.Lock()
	grant, err := h.grants.Revoke(grantID)
	if err == nil {
		h.cancelWakeAnalysis(grantID)
	}
	h.wakeAnalysisGrantMu.Unlock()
	if errors.Is(err, authority.ErrGrantNotFound) {
		writeError(w, http.StatusNotFound, "local model grant not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not revoke local model grant")
		return
	}
	writeJSON(w, http.StatusOK, grant)
}

func (h *Handler) proposeTerms(w http.ResponseWriter, r *http.Request) {
	var request proposalRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	grant, ok := h.grants.Active(request.GrantID)
	if !ok || grant.Purpose != authority.LocalModelPurpose {
		writeModelError(w, http.StatusForbidden, "grant_inactive", "an active source-specific local model grant is required")
		return
	}
	detail, err := h.evidence.Detail(grant.SourceID)
	if err != nil || detail.Source.SHA256 != grant.SourceSHA256 {
		writeModelError(w, http.StatusConflict, "source_changed", "granted source is unavailable or has changed")
		return
	}
	catalog, err := h.models.Scan(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "local model runtime is unavailable")
		return
	}
	model, ok := findModel(catalog, grant.ModelName, grant.ModelDigest)
	if !ok {
		writeModelError(w, http.StatusConflict, "model_unavailable", "granted model is unavailable or has changed")
		return
	}
	currentGrant, active := h.grants.Active(request.GrantID)
	if !active || currentGrant.SourceID != grant.SourceID || currentGrant.SourceSHA256 != grant.SourceSHA256 || currentGrant.ModelName != grant.ModelName || currentGrant.ModelDigest != grant.ModelDigest || currentGrant.Purpose != grant.Purpose {
		writeModelError(w, http.StatusForbidden, "grant_revoked", "local model grant is no longer active for this request")
		return
	}
	if r.Context().Err() != nil {
		return
	}
	batch, err := h.models.Propose(r.Context(), learning.ProposalInput{
		Model:        model,
		Source:       []byte(detail.Text),
		SourceID:     detail.Source.ID,
		SourceSHA256: detail.Source.SHA256,
	})
	if err != nil {
		if errors.Is(err, context.Canceled) && r.Context().Err() != nil {
			return
		}
		if errors.Is(err, learning.ErrSourceTooLarge) {
			writeModelError(w, http.StatusRequestEntityTooLarge, "source_too_large", "selected source exceeds the 6 KiB local analysis limit")
			return
		}
		switch {
		case errors.Is(err, learning.ErrModelRequestTimeout), errors.Is(err, context.DeadlineExceeded):
			writeModelError(w, http.StatusGatewayTimeout, "model_timeout", "local model analysis timed out; a cold model may take up to 90 seconds to start")
		case errors.Is(err, learning.ErrRuntimeUnavailable):
			writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local model runtime is unavailable")
		case errors.Is(err, learning.ErrModelOutputSchema):
			writeModelError(w, http.StatusBadGateway, "schema_mismatch", "local model response did not match the proposal format")
		case errors.Is(err, learning.ErrModelResponseIncomplete):
			writeModelError(w, http.StatusBadGateway, "incomplete_response", "local model response ended before a complete proposal was returned")
		case errors.Is(err, learning.ErrModelResponseTooLarge):
			writeModelError(w, http.StatusBadGateway, "response_too_large", "local model response exceeded the allowed size")
		default:
			var statusError *learning.HTTPStatusError
			if errors.As(err, &statusError) {
				writeModelError(w, http.StatusBadGateway, "runtime_rejected_request", "Ollama rejected the structured extraction request")
				return
			}
			writeModelError(w, http.StatusBadGateway, "invalid_proposal_response", "local model did not return a valid proposal batch")
		}
		return
	}
	for index := range batch.Candidates {
		candidate := &batch.Candidates[index]
		candidate.ValueCheckStatus = learning.CheckProposalValueMarkersInSource(candidate.Value, candidate.Quote, []byte(detail.Text), candidate.StartByte, candidate.EndByte)
	}
	writeJSON(w, http.StatusOK, batch)
}

func (h *Handler) previewInvoiceDraft(w http.ResponseWriter, r *http.Request) {
	var request invoiceDraftPreviewRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	response, _, _, status, message := h.buildInvoiceDraftPreview(r.Context(), request)
	if status != http.StatusOK {
		writeError(w, status, message)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) buildInvoiceDraftPreview(ctx context.Context, request invoiceDraftPreviewRequest) (draftPreviewResponse, execution.PayPalDraftPreviewInput, []execution.PayPalDraftEvidenceVersion, int, string) {
	if len(request.Evidence) == 0 || len(request.Evidence) > 32 {
		return draftPreviewResponse{}, execution.PayPalDraftPreviewInput{}, nil, http.StatusBadRequest, "select between 1 and 32 current, owner-accepted assertions"
	}
	if err := validateDraftLineSupport(request.Items, request.Evidence); err != nil {
		return draftPreviewResponse{}, execution.PayPalDraftPreviewInput{}, nil, http.StatusBadRequest, err.Error()
	}
	date, err := time.Parse("2006-01-02", request.InvoiceDate)
	if err != nil {
		return draftPreviewResponse{}, execution.PayPalDraftPreviewInput{}, nil, http.StatusBadRequest, "invoice date must use YYYY-MM-DD"
	}

	evidenceRows, err := currentDraftEvidence(h.evidence, request.Evidence, date)
	if err != nil {
		if errors.Is(err, evidence.ErrConflict) {
			return draftPreviewResponse{}, execution.PayPalDraftPreviewInput{}, nil, http.StatusConflict, "selected evidence has an unresolved overlapping assertion conflict; record an explicit supersession before previewing"
		}
		if errors.Is(err, evidence.ErrAssertionReviewHeld) {
			return draftPreviewResponse{}, execution.PayPalDraftPreviewInput{}, nil, http.StatusConflict, "selected evidence is held for owner review; review the changed source and release the hold before previewing"
		}
		return draftPreviewResponse{}, execution.PayPalDraftPreviewInput{}, nil, http.StatusConflict, "selected evidence is missing, stale, outside its valid dates, or no longer matches its source"
	}

	items := make([]execution.DraftLineItemPreview, 0, len(request.Items))
	for _, item := range request.Items {
		items = append(items, execution.DraftLineItemPreview{
			Name:        item.Name,
			Description: item.Description,
			Quantity:    item.Quantity,
			UnitAmount:  item.UnitAmount,
		})
	}
	previewInput := execution.PayPalDraftPreviewInput{
		OperationID:          request.OperationID,
		InvoiceDate:          request.InvoiceDate,
		CurrencyCode:         request.CurrencyCode,
		InvoicerGivenName:    request.InvoicerGivenName,
		InvoicerSurname:      request.InvoicerSurname,
		InvoicerBusinessName: request.InvoicerBusinessName,
		InvoicerEmail:        request.InvoicerEmail,
		RecipientGivenName:   request.RecipientGivenName,
		RecipientSurname:     request.RecipientSurname,
		RecipientEmail:       request.RecipientEmail,
		Memo:                 request.Memo,
		Items:                items,
	}
	preview, err := execution.BuildPayPalDraftPreview(previewInput)
	if err != nil {
		return draftPreviewResponse{}, execution.PayPalDraftPreviewInput{}, nil, http.StatusBadRequest, "invoice fields or line amounts are invalid for the selected currency"
	}
	if previewInput.OperationID == "" {
		previewInput.OperationID = preview.CandidateOperationID
	}
	lineSupport, unsupportedLines := assessDraftLineSupport(request.Items, request.CurrencyCode, evidenceRows)
	sourceFrontierStatus := "incomplete"
	blockingSources := []executionSourceBlocker{}
	sourceFrontierBlocker := "The unresolved-source frontier could not be checked against current accepted-assertion scope proofs; treat every unresolved source as unscoped."
	frontierErr := h.withCurrentSourceScopeProofs(ctx, func() error {
		var err error
		sourceFrontierStatus, blockingSources, sourceFrontierBlocker = previewSourceFrontier(ctx, h.activity, evidenceRows)
		return err
	})
	if frontierErr != nil {
		sourceFrontierStatus = "incomplete"
		blockingSources = []executionSourceBlocker{}
		sourceFrontierBlocker = "The unresolved-source frontier or its current scope proofs could not be verified; no draft reservation is allowed."
	}
	blockers := []string{
		"This is a session preview until you explicitly save a synthetic-only local review record. No approval or PayPal request is created.",
		"The execution ledger is synthetic-only; real recipient or source data cannot be reserved until protected storage, backup and restore, deletion, and privacy gates are qualified.",
		"Only the local BHG capability gate has an explicit consent evaluator; adapter, provider permission, approver authority, exact-action approval, and durable reconciliation remain unqualified. This preview makes no PayPal request.",
		"Invoice sending and payment recording are separate operations outside P0.",
		"Owner line-by-line evidence review records a review choice only; it does not prove semantic support or authorize any action.",
		"Saving a local review record requires the linked Sandbox account and active local BHG capability. Neither qualifies PayPal permission or opens provider dispatch.",
	}
	if sourceFrontierBlocker != "" {
		blockers = append(blockers, sourceFrontierBlocker)
	}
	if len(blockingSources) > 0 {
		blockers = append(blockers, "One or more unresolved synthetic sources match the selected evidence scope. Review the exact source rows below; classification narrows scope but does not complete extraction.")
	}
	for _, lineIndex := range unsupportedLines {
		blockers = append(blockers, "Line "+strconv.Itoa(lineIndex+1)+" amount/currency markers were not found together in its linked source quotes; review the line and evidence before relying on this preview.")
	}
	evidenceRefs := make([]execution.PayPalDraftEvidenceVersion, 0, len(request.Evidence))
	for _, reference := range request.Evidence {
		evidenceRefs = append(evidenceRefs, execution.PayPalDraftEvidenceVersion{AssertionID: reference.AssertionID, Version: reference.Version})
	}
	securityStatus := h.securityBoundaryStatus()
	hostProfile := securityStatus.HostCapabilities
	return draftPreviewResponse{
		Preview: preview,
		ExecutionTarget: currentHostPreviewExecutionTarget(securityStatus, "preview-only",
			execution.OperationCapabilityRequirement{Code: "owner-verification", Status: hostProfile.OwnerVerification, NeededFor: "Confirm this exact action using the executing host's supported authenticator."},
			execution.OperationCapabilityRequirement{Code: "same-user-process-isolation", Status: hostProfile.SameUserProcessIsolation, NeededFor: "Protect access to the BHG operation through the local broker."},
			execution.OperationCapabilityRequirement{Code: "protected-storage", Status: hostProfile.ProtectedStorage, NeededFor: "Persist and recover protected operation state and its result after restart."},
		),
		Evidence:             evidenceRows,
		LineSupport:          lineSupport,
		SourceFrontierStatus: sourceFrontierStatus,
		BlockingSources:      blockingSources,
		CanApprove:           false,
		Blockers:             blockers,
	}, previewInput, evidenceRefs, http.StatusOK, ""
}

func (h *Handler) reserveInvoiceDraft(w http.ResponseWriter, r *http.Request) {
	var request invoiceDraftReservationRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.SyntheticOnlyConfirmed {
		writeError(w, http.StatusBadRequest, "confirm that every invoice field and linked source record is synthetic before saving a local review record")
		return
	}
	preview, input, evidenceRefs, status, message := h.buildInvoiceDraftPreview(r.Context(), request.Draft)
	if status != http.StatusOK {
		writeError(w, status, message)
		return
	}
	if !isSHA256Text(request.ExpectedPayloadSHA256) || preview.Preview.PayloadSHA256 != strings.ToLower(request.ExpectedPayloadSHA256) {
		writeError(w, http.StatusConflict, "the draft payload changed since preview; review a fresh preview before saving")
		return
	}
	if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 {
		writeDraftReservationFrontierConflict(w, preview)
		return
	}
	for _, blocker := range preview.Blockers {
		if strings.Contains(blocker, "amount/currency markers were not found together") {
			writeError(w, http.StatusConflict, "every invoice line must pass the displayed literal amount/currency marker check before saving a local draft review")
			return
		}
	}
	manager, ok := h.paypalIdentity.(PayPalDraftReservationManager)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "the local Sandbox-bound draft review manager is not configured in this build")
		return
	}
	var receipt execution.PayPalDraftReservationReceipt
	var reserveErr error
	frontierBlocked := false
	var currentFrontierBlocker string
	proofErr := h.withCurrentSourceScopeProofs(r.Context(), func() error {
		// Re-read the exact unresolved-source frontier while current assertion
		// proofs are locked, then keep that lock through the ledger reservation.
		// A retraction/hold cannot slip between the currentness check and commit.
		preview.SourceFrontierStatus, preview.BlockingSources, currentFrontierBlocker = previewSourceFrontier(r.Context(), h.activity, preview.Evidence)
		if currentFrontierBlocker != "" {
			preview.Blockers = append(preview.Blockers, currentFrontierBlocker)
		}
		if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 {
			frontierBlocked = true
			return nil
		}
		receipt, reserveErr = manager.ReserveSyntheticPayPalDraft(r.Context(), execution.PayPalDraftReservationRequest{
			Input: input, Evidence: evidenceRefs, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, SyntheticOnlyConfirmed: true,
		})
		return reserveErr
	})
	if frontierBlocked {
		writeDraftReservationFrontierConflict(w, preview)
		return
	}
	if proofErr != nil && reserveErr == nil {
		writeSourceScopeProofRevalidationError(w, proofErr)
		return
	}
	if reserveErr != nil {
		err := reserveErr
		switch {
		case errors.Is(err, execution.ErrPayPalDraftReviewCapabilityRequired), errors.Is(err, execution.ErrPayPalAccountIdentityNotFound), errors.Is(err, execution.ErrPayPalDraftCapabilityIdentityRequired):
			writeError(w, http.StatusConflict, "link the intended Sandbox account and grant BHG's local invoice.draft.create capability before saving this review")
		case errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified):
			writeModelError(w, http.StatusConflict, "same_user_isolation_unqualified", "PayPal credentials and account-bound draft review are unavailable until same-user process isolation is qualified; no local draft review was saved")
		case errors.Is(err, execution.ErrDraftNotReady):
			if writeDraftEvidenceConflictError(w, err) {
				return
			}
			// The frontier can change after the preview check but before the
			// reservation transaction. Re-read it after rollback and tell the
			// owner which metadata-only source now blocks this exact draft.
			current, _, _, currentStatus, _ := h.buildInvoiceDraftPreview(r.Context(), request.Draft)
			if currentStatus == http.StatusOK && (current.SourceFrontierStatus != "checked" || len(current.BlockingSources) != 0) {
				writeDraftReservationFrontierConflict(w, current)
				return
			}
			writeError(w, http.StatusConflict, "the exact draft, evidence, policy, or unresolved-source state changed; refresh and review the preview again")
		case errors.Is(err, execution.ErrPayPalDraftReviewPayloadChanged), errors.Is(err, execution.ErrInvalidPayPalDraft):
			writeError(w, http.StatusConflict, "the exact draft, evidence, policy, or unresolved-source state changed; refresh and review the preview again")
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; no local draft review was saved")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
		case errors.Is(err, execution.ErrPayPalDraftReviewConsentRequired):
			writeError(w, http.StatusBadRequest, "synthetic-only confirmation is required")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic local draft review could not be saved")
		}
		return
	}
	writeJSON(w, http.StatusCreated, receipt)
}

func writeDraftReservationFrontierConflict(w http.ResponseWriter, preview draftPreviewResponse) {
	message := "The unresolved-source frontier changed or could not be verified. No local draft review was saved."
	nextAction := "Refresh the source frontier, resolve the listed source scope or extraction state, then rebuild and review the invoice preview."
	errorCode := "source_frontier_unavailable"
	if preview.SourceFrontierStatus == "checked" && len(preview.BlockingSources) != 0 {
		message = "An unresolved source now matches this draft's evidence scope. No local draft review was saved."
		errorCode = "source_frontier_blocked"
	} else if preview.SourceFrontierStatus == "incomplete" {
		message = "The unresolved-source frontier is incomplete, so BHG cannot rule out a blocker. No local draft review was saved."
	}
	frontierMessage := ""
	for _, blocker := range preview.Blockers {
		if strings.Contains(blocker, "source frontier") || strings.Contains(blocker, "unresolved synthetic sources") {
			frontierMessage = blocker
			break
		}
	}
	writeJSON(w, http.StatusConflict, draftReservationFrontierConflict{
		Error: message, ErrorCode: errorCode, SourceFrontierStatus: preview.SourceFrontierStatus,
		BlockingSources: preview.BlockingSources, FrontierMessage: frontierMessage, NextAction: nextAction,
	})
}

func isSHA256Text(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && value == strings.ToLower(value)
}

func previewSourceFrontier(ctx context.Context, activity ExecutionActivityReader, evidenceRows []draftPreviewEvidence) (string, []executionSourceBlocker, string) {
	reader, ok := activity.(ExecutionSourceFrontierReader)
	if !ok {
		return "unavailable", []executionSourceBlocker{}, "The unresolved-source frontier is unavailable; treat source status as unknown. No reservation or approval is available."
	}
	snapshot, err := reader.ListUnresolvedSourceFrontier(ctx)
	if err != nil {
		return "unavailable", []executionSourceBlocker{}, "The unresolved-source frontier could not be verified; treat source status as unknown. No reservation or approval is available."
	}
	blockers := make([]executionSourceBlocker, 0)
	for _, source := range snapshot.Sources {
		for _, evidenceRow := range evidenceRows {
			match, effect := sourceMatchesDraftEvidenceScope(source, evidenceRow)
			if !match {
				continue
			}
			blockers = append(blockers, executionSourceBlocker{
				SourceID: source.SourceID, Filename: source.Filename, ExtractionState: source.ExtractionState,
				ProjectID: source.ProjectID, AgreementID: source.AgreementID,
				MatchedProject: evidenceRow.ProjectID, MatchedAgreement: evidenceRow.AgreementID,
				ScopeEffect: effect,
				NextAction:  "Confirm this source's project and optional agreement, then mark extraction complete only after it is fully extracted.",
			})
			break
		}
	}
	status := "checked"
	blocker := ""
	if snapshot.Truncated {
		status = "incomplete"
		blocker = fmt.Sprintf("The source frontier is truncated at %d entries; BHG cannot rule out another matching unresolved source.", snapshot.Limit)
	}
	return status, blockers, blocker
}

func sourceMatchesDraftEvidenceScope(source execution.SourceFrontierEntry, evidenceRow draftPreviewEvidence) (bool, string) {
	if source.SourceID == evidenceRow.SourceID {
		return true, "This exact unresolved source is directly cited by the selected evidence."
	}
	if source.ProjectID == "" {
		return true, "An unresolved source without a project blocks every invoice draft."
	}
	if evidenceRow.ProjectID == "" {
		return true, "The selected evidence has no project scope, so BHG cannot prove this source is unrelated."
	}
	if source.ProjectID != evidenceRow.ProjectID {
		return false, ""
	}
	if source.AgreementID == "" {
		return true, "This project-only unresolved source blocks every agreement in the selected project."
	}
	if evidenceRow.AgreementID == "" {
		return true, "The selected evidence has no agreement scope, so BHG cannot prove this project source is unrelated."
	}
	if source.AgreementID != evidenceRow.AgreementID {
		return false, ""
	}
	return true, "This unresolved source matches the selected project and agreement."
}

func validateDraftLineSupport(items []draftPreviewItemRequest, selected []draftPreviewEvidenceRef) error {
	if len(items) == 0 || len(items) > 100 {
		return errors.New("invoice preview requires between 1 and 100 line items")
	}
	selectedVersions := make(map[string]int, len(selected))
	for _, reference := range selected {
		if reference.AssertionID == "" || reference.Version < 1 {
			return errors.New("selected evidence references must include an assertion ID and positive version")
		}
		if _, duplicate := selectedVersions[reference.AssertionID]; duplicate {
			return errors.New("selected evidence references must be unique")
		}
		selectedVersions[reference.AssertionID] = reference.Version
	}
	usedEvidence := make(map[string]struct{}, len(selected))
	for _, item := range items {
		if len(item.Evidence) == 0 {
			return errors.New("each invoice line must link at least one selected assertion")
		}
		if !item.SupportReviewed {
			return errors.New("review the linked source evidence for every invoice line before previewing")
		}
		seen := make(map[string]struct{}, len(item.Evidence))
		for _, reference := range item.Evidence {
			version, selectedForPreview := selectedVersions[reference.AssertionID]
			if !selectedForPreview || version != reference.Version {
				return errors.New("each line's evidence must match a selected assertion and version")
			}
			if _, duplicate := seen[reference.AssertionID]; duplicate {
				return errors.New("line evidence references must be unique")
			}
			seen[reference.AssertionID] = struct{}{}
			usedEvidence[reference.AssertionID] = struct{}{}
		}
	}
	if len(usedEvidence) != len(selectedVersions) {
		return errors.New("every selected assertion must be linked to an invoice line")
	}
	return nil
}

func assessDraftLineSupport(items []draftPreviewItemRequest, currencyCode string, evidenceRows []draftPreviewEvidence) ([]draftPreviewLineSupport, []int) {
	evidenceByID := make(map[string]draftPreviewEvidence, len(evidenceRows))
	for _, row := range evidenceRows {
		evidenceByID[row.AssertionID] = row
	}
	lineSupport := make([]draftPreviewLineSupport, 0, len(items))
	unsupportedLines := make([]int, 0)
	for index, item := range items {
		line := draftPreviewLineSupport{
			LineItemIndex: index,
			ItemName:      item.Name,
			OwnerReviewed: item.SupportReviewed,
			Evidence:      make([]draftPreviewLineEvidence, 0, len(item.Evidence)),
		}
		markerMatchFound := false
		for _, reference := range item.Evidence {
			row := evidenceByID[reference.AssertionID]
			markerValue := currencyCode + " " + item.UnitAmount
			status := learning.CheckProposalValueMarkersInSource(markerValue, row.Quote, row.sourceText, row.startByte, row.endByte)
			if status == learning.ValueMarkersMatch {
				markerMatchFound = true
			}
			line.Evidence = append(line.Evidence, draftPreviewLineEvidence{
				AssertionID:       reference.AssertionID,
				ValueMarkerStatus: status,
			})
		}
		if !markerMatchFound {
			unsupportedLines = append(unsupportedLines, index)
		}
		lineSupport = append(lineSupport, line)
	}
	return lineSupport, unsupportedLines
}

func (h *Handler) checkPayPalSandboxScopes(w http.ResponseWriter, r *http.Request) {
	var request struct{}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if h.paypal == nil {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox scope checking is not configured in this build")
		return
	}
	status, err := h.paypal.Check(r.Context())
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalNotConfigured):
			writeError(w, http.StatusConflict, "PayPal Sandbox credentials are not configured for this build")
		case errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified):
			writeError(w, http.StatusConflict, "PayPal credentials are not loaded and external requests are disabled until same-user process isolation is qualified")
		case errors.Is(err, execution.ErrPayPalSandboxOnly):
			writeError(w, http.StatusConflict, "PayPal scope checking is restricted to Sandbox")
		case errors.Is(err, execution.ErrInvalidPayPalEnv):
			writeError(w, http.StatusBadRequest, "PayPal Sandbox configuration file is invalid")
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; the scope check was not retained")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable; the scope check was not retained")
		default:
			writeError(w, http.StatusBadGateway, "PayPal Sandbox did not complete the OAuth scope check")
		}
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *Handler) listExecutionActivity(w http.ResponseWriter, r *http.Request) {
	if h.activity == nil {
		writeError(w, http.StatusServiceUnavailable, "the local execution activity view is not configured in this build")
		return
	}
	operations, err := h.activity.ListOperationActivity(r.Context(), execution.OperationActivityLimit)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; operation activity is unavailable")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
		default:
			writeError(w, http.StatusServiceUnavailable, "the local execution activity could not be read")
		}
		return
	}
	if operations == nil {
		operations = []execution.OperationActivity{}
	}
	writeJSON(w, http.StatusOK, executionActivityResponse{
		Operations: operations,
		ReadOnly:   true,
		Limit:      execution.OperationActivityLimit,
	})
}

func (h *Handler) listExecutionSourceFrontier(w http.ResponseWriter, r *http.Request) {
	reader, ok := h.activity.(ExecutionSourceFrontierReader)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "execution source-frontier diagnostics are not configured in this build")
		return
	}
	var snapshot execution.SourceFrontierSnapshot
	err := h.withCurrentSourceScopeProofs(r.Context(), func() error {
		var readErr error
		snapshot, readErr = reader.ListUnresolvedSourceFrontier(r.Context())
		return readErr
	})
	if err != nil {
		writeSourceScopeProofRevalidationError(w, err)
		return
	}
	if snapshot.Sources == nil {
		snapshot.Sources = []execution.SourceFrontierEntry{}
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (h *Handler) importSyntheticExecutionSource(w http.ResponseWriter, r *http.Request) {
	type assertionVersion struct {
		AssertionID string `json:"assertion_id"`
		Version     int    `json:"version"`
	}
	var request struct {
		SourceID             string             `json:"source_id"`
		ExtractionState      string             `json:"extraction_state"`
		ConfirmSyntheticOnly bool               `json:"confirm_synthetic_only"`
		ExpectedSourceSHA256 string             `json:"expected_source_sha256"`
		ExpectedFilename     string             `json:"expected_filename"`
		ExpectedContentType  string             `json:"expected_content_type"`
		ExpectedCounterparty string             `json:"expected_counterparty_hint"`
		ExpectedProjectID    string             `json:"expected_project_id"`
		ExpectedAgreementID  string             `json:"expected_agreement_id"`
		ExpectedAssertions   []assertionVersion `json:"expected_accepted_assertions"`
	}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticOnly {
		writeError(w, http.StatusBadRequest, "explicitly confirm that the source, filename, and scope identifiers are synthetic before copying it to the persistent execution ledger")
		return
	}
	writer, ok := h.activity.(ExecutionSyntheticAssertionWriter)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "synthetic source and accepted-assertion synchronization is not configured in this build")
		return
	}
	detail, err := h.evidence.Detail(request.SourceID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if request.ExpectedSourceSHA256 != "" && (request.ExpectedSourceSHA256 != detail.Source.SHA256 ||
		request.ExpectedFilename != detail.Source.Filename || request.ExpectedContentType != detail.Source.ContentType ||
		request.ExpectedCounterparty != detail.Source.CounterpartyHint ||
		request.ExpectedProjectID != detail.Source.ProjectID || request.ExpectedAgreementID != detail.Source.AgreementID) {
		writeError(w, http.StatusConflict, "the reviewed source or scope changed; refresh it and confirm the exact source again")
		return
	}
	if request.ExpectedSourceSHA256 != "" && request.ExpectedAssertions == nil {
		writeError(w, http.StatusBadRequest, "the reviewed accepted-assertion versions are required for source synchronization")
		return
	}
	source := execution.SyntheticSessionSource{
		SourceID: detail.Source.ID, Filename: detail.Source.Filename, ContentType: detail.Source.ContentType,
		Content: []byte(detail.Text), ByteLength: detail.Source.ByteLength, SHA256: detail.Source.SHA256,
		Counterparty: detail.Source.CounterpartyHint, ProjectID: detail.Source.ProjectID, AgreementID: detail.Source.AgreementID,
		CreatedAt: detail.Source.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
	// Scope identifiers attached during source intake are renderer-provided
	// metadata. They cannot narrow an unresolved import's blocker. Keep the
	// source unscoped until the exact accepted-assertion classification path
	// records a proof-backed scope event.
	if request.ExtractionState == "pending" || request.ExtractionState == "failed" {
		source.ProjectID = ""
		source.AgreementID = ""
	}
	overview := h.evidence.Overview()
	spans := make(map[string]evidence.Span, len(overview.Spans))
	for _, span := range overview.Spans {
		spans[span.ID] = span
	}
	type assertionVersionIdentity struct {
		id      string
		version int
	}
	retracted := make(map[assertionVersionIdentity]struct{}, len(overview.AssertionRetractions))
	for _, retraction := range overview.AssertionRetractions {
		retracted[assertionVersionIdentity{id: retraction.AssertionID, version: retraction.AssertionVersion}] = struct{}{}
	}
	activeHolds := make(map[assertionVersionIdentity]struct{}, len(overview.AssertionReviewHolds))
	for _, hold := range overview.AssertionReviewHolds {
		if hold.Status == "active" {
			activeHolds[assertionVersionIdentity{id: hold.AssertionID, version: hold.AssertionVersion}] = struct{}{}
		}
	}
	assertions := make([]execution.SyntheticSessionAssertion, 0)
	for _, assertion := range overview.Assertions {
		if assertion.SourceID != source.SourceID || assertion.OwnerValidation != "accepted_by_owner" {
			continue
		}
		identity := assertionVersionIdentity{id: assertion.ID, version: assertion.Version}
		if _, isRetracted := retracted[identity]; isRetracted {
			continue
		}
		if _, isHeld := activeHolds[identity]; isHeld {
			writeError(w, http.StatusConflict, "an accepted assertion on this source is held for owner review; release that exact hold before copying the evidence")
			return
		}
		span, exists := spans[assertion.EvidenceSpanID]
		if !exists {
			writeError(w, http.StatusConflict, "an accepted assertion has no current source span; no synthetic source copy was made")
			return
		}
		assertions = append(assertions, execution.SyntheticSessionAssertion{
			AssertionID: assertion.ID, Version: assertion.Version, ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID,
			Predicate: assertion.Predicate, Value: assertion.Value, ValidFrom: assertion.ValidFrom, ValidUntil: assertion.ValidUntil,
			SupersedesAssertionID: assertion.SupersedesAssertion, OwnerValidation: assertion.OwnerValidation,
			EvidenceSpanID: span.ID, SpanStartByte: span.StartByte, SpanEndByte: span.EndByte, SpanQuote: span.Quote,
			SpanCreatedAt: span.CreatedAt.UTC().Format(time.RFC3339Nano), SourceID: assertion.SourceID,
			SourceSHA256: assertion.SourceSHA256, RecordedAt: assertion.RecordedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	if request.ExpectedSourceSHA256 != "" {
		actualAssertions := make([]assertionVersion, 0, len(assertions))
		for _, assertion := range assertions {
			actualAssertions = append(actualAssertions, assertionVersion{AssertionID: assertion.AssertionID, Version: assertion.Version})
		}
		sort.Slice(actualAssertions, func(i, j int) bool {
			if actualAssertions[i].AssertionID == actualAssertions[j].AssertionID {
				return actualAssertions[i].Version < actualAssertions[j].Version
			}
			return actualAssertions[i].AssertionID < actualAssertions[j].AssertionID
		})
		sort.Slice(request.ExpectedAssertions, func(i, j int) bool {
			if request.ExpectedAssertions[i].AssertionID == request.ExpectedAssertions[j].AssertionID {
				return request.ExpectedAssertions[i].Version < request.ExpectedAssertions[j].Version
			}
			return request.ExpectedAssertions[i].AssertionID < request.ExpectedAssertions[j].AssertionID
		})
		if len(actualAssertions) != len(request.ExpectedAssertions) {
			writeError(w, http.StatusConflict, "accepted assertions changed after review; refresh the source and confirm again before copying it")
			return
		}
		for index := range actualAssertions {
			if actualAssertions[index] != request.ExpectedAssertions[index] {
				writeError(w, http.StatusConflict, "accepted assertions changed after review; refresh the source and confirm again before copying it")
				return
			}
		}
	}
	result, err := writer.ImportSyntheticSessionSourceWithAssertions(r.Context(), source, assertions, request.ExtractionState, request.ConfirmSyntheticOnly)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrInvalidSyntheticSource):
			writeError(w, http.StatusBadRequest, "source sync requires a valid extraction state and an explicit synthetic-only confirmation")
		case errors.Is(err, execution.ErrInvalidSyntheticAssertion):
			writeError(w, http.StatusBadRequest, "assertion sync requires exact accepted source versions and spans plus explicit synthetic-only confirmation")
		case errors.Is(err, execution.ErrSyntheticSourceImportConflict):
			writeError(w, http.StatusConflict, "this source ID is already linked to different execution-ledger content")
		case errors.Is(err, execution.ErrSyntheticAssertionImportConflict):
			writeError(w, http.StatusConflict, "this accepted assertion version is already linked to different execution-ledger evidence")
		case errors.Is(err, execution.ErrSyntheticAssertionDependencyRequired):
			writeError(w, http.StatusConflict, "the superseded assertion's source must be copied into the synthetic ledger first; retry this source after that dependency is linked")
		case errors.Is(err, execution.ErrSyntheticSessionSourceLimit):
			writeError(w, http.StatusConflict, "the synthetic ledger already contains 100 linked session sources; review existing entries before adding another")
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; no source was copied")
		case errors.Is(err, execution.ErrExecutionReceiptIntegrity):
			writeError(w, http.StatusConflict, "execution source history is invalid; no source was copied")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic source could not be synchronized")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) completeSyntheticExecutionSourceExtraction(w http.ResponseWriter, r *http.Request) {
	var request struct {
		ConfirmSyntheticOnly bool `json:"confirm_synthetic_only"`
		ConfirmExtracted     bool `json:"confirm_extracted"`
	}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticOnly || !request.ConfirmExtracted {
		writeError(w, http.StatusBadRequest, "confirm this is a synthetic source and that extraction completed before clearing its blocker")
		return
	}
	writer, ok := h.activity.(ExecutionSyntheticSourceWriter)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "synthetic extraction state changes are not configured in this build")
		return
	}
	entry, err := writer.MarkSyntheticSessionSourceExtracted(r.Context(), r.PathValue("sourceID"), true)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrInvalidSyntheticSource):
			writeError(w, http.StatusBadRequest, "source extraction completion requires both explicit confirmations")
		case errors.Is(err, execution.ErrSourceFrontierNotFound):
			writeError(w, http.StatusNotFound, "synthetic session source was not found in the execution ledger")
		case errors.Is(err, execution.ErrSourceFrontierNotClassifiable):
			writeError(w, http.StatusConflict, "only pending or failed sources can transition to extracted")
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; extraction status is unchanged")
		case errors.Is(err, execution.ErrExecutionReceiptIntegrity):
			writeError(w, http.StatusConflict, "execution source history is invalid; extraction status is unchanged")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
		default:
			writeError(w, http.StatusServiceUnavailable, "synthetic extraction completion could not be recorded")
		}
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func (h *Handler) classifyExecutionSourceScope(w http.ResponseWriter, r *http.Request) {
	// Keep the legacy route, but require the same exact current accepted-
	// assertion proof as the dedicated endpoint. This prevents old clients from
	// narrowing the frontier with renderer-entered project/agreement IDs.
	h.classifyExecutionSourceScopeFromAcceptedAssertion(w, r)
}

func (h *Handler) reconcileExecutionOperation(w http.ResponseWriter, r *http.Request) {
	var request executionReconciliationRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.Confirm {
		writeError(w, http.StatusBadRequest, "explicit confirmation is required for the read-only PayPal Sandbox search")
		return
	}
	reconciler, ok := h.paypalIdentity.(PayPalDraftReconciler)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "read-only PayPal Sandbox reconciliation is not configured in this build")
		return
	}
	operationID := r.PathValue("operationID")
	status, err := reconciler.ReconcileUnknownPayPalDraft(r.Context(), operationID)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrDraftNotReady):
			writeError(w, http.StatusConflict, "this operation is not an eligible unknown Sandbox invoice draft, or its linked account does not match")
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; reconciliation is unavailable")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
		case errors.Is(err, execution.ErrPayPalAccountIdentityNotFound):
			writeError(w, http.StatusConflict, "link the current PayPal Sandbox account before reconciling")
		case errors.Is(err, execution.ErrPayPalScopeCheckNotFound), errors.Is(err, execution.ErrPayPalPermissionMissing):
			writeError(w, http.StatusConflict, "a current-app invoice-read scope receipt is required before reconciliation")
		case errors.Is(err, execution.ErrPayPalNotConfigured):
			writeError(w, http.StatusConflict, "PayPal Sandbox credentials are not configured")
		case errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified):
			writeError(w, http.StatusConflict, "PayPal credentials are not loaded and external requests are disabled until same-user process isolation is qualified")
		case errors.Is(err, execution.ErrInvalidPayPalEnv):
			writeError(w, http.StatusBadRequest, "PayPal Sandbox configuration is invalid")
		case errors.Is(err, execution.ErrPayPalSandboxOnly):
			writeError(w, http.StatusConflict, "reconciliation is restricted to PayPal Sandbox")
		case errors.Is(err, execution.ErrPayPalUnavailable):
			writeError(w, http.StatusBadGateway, "PayPal Sandbox read-only reconciliation could not complete")
		default:
			writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox reconciliation is unavailable")
		}
		return
	}
	if status != execution.PayPalDraftReconciliationVerified && status != execution.PayPalDraftReconciliationUnknown && status != execution.PayPalDraftReconciliationReviewNeeded {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox reconciliation returned an unsupported outcome")
		return
	}
	writeJSON(w, http.StatusOK, executionReconciliationResponse{
		OperationID: operationID, Status: status, ReadOnly: true, ProviderStateChangeAttempted: false,
	})
}

func (h *Handler) reviewSyntheticPayPalDraft(w http.ResponseWriter, r *http.Request) {
	var request executionDraftReviewRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSensitiveReview {
		writeError(w, http.StatusBadRequest, "confirm that you want to reveal this locally stored synthetic invoice payload and its exact evidence quotes")
		return
	}
	reader, ok := h.activity.(ExecutionDraftReviewReader)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "local synthetic draft review is not configured in this build")
		return
	}
	review, err := reader.LoadSyntheticPayPalDraftReview(r.Context(), r.PathValue("operationID"))
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrDraftEvidenceStale):
			if writeDraftEvidenceConflictError(w, err) {
				return
			}
			writeModelError(w, http.StatusConflict, "draft_approval_revoked_stale_evidence", "The prior exact draft approval was revoked because its source evidence changed. Review the current evidence and prepare a new draft for fresh review. Approval and provider dispatch are unavailable in this build. No PayPal request was made.")
		case errors.Is(err, execution.ErrDraftNotReady):
			writeError(w, http.StatusConflict, "this is not a reviewable pending synthetic invoice draft, or its evidence and ledger state could not be verified")
		case errors.Is(err, execution.ErrLedgerQuarantined), errors.Is(err, execution.ErrExecutionReceiptIntegrity):
			writeError(w, http.StatusConflict, "execution ledger or evidence integrity could not be verified; the draft details remain hidden")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
		default:
			writeError(w, http.StatusServiceUnavailable, "the exact local draft review could not be loaded")
		}
		return
	}
	writeJSON(w, http.StatusOK, review)
}

func (h *Handler) reviewSyntheticPayPalVerifiedResult(w http.ResponseWriter, r *http.Request) {
	var request executionDraftReviewRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSensitiveReview {
		writeError(w, http.StatusBadRequest, "confirm that you want to reveal this locally stored synthetic result, its exact evidence quotes, and its receipt")
		return
	}
	reader, ok := h.activity.(ExecutionVerifiedResultReviewReader)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "local synthetic result review is not configured in this build")
		return
	}
	review, err := reader.LoadSyntheticPayPalVerifiedResultReview(r.Context(), r.PathValue("operationID"))
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrDraftNotReady):
			writeError(w, http.StatusConflict, "this is not a completed verified synthetic invoice result, or its retained evidence could not be verified")
		case errors.Is(err, execution.ErrLedgerQuarantined), errors.Is(err, execution.ErrExecutionReceiptIntegrity):
			writeError(w, http.StatusConflict, "execution ledger, receipt, or evidence integrity could not be verified; saved result details remain hidden")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
		default:
			writeError(w, http.StatusServiceUnavailable, "the exact saved result review could not be loaded")
		}
		return
	}
	writeJSON(w, http.StatusOK, review)
}

func (h *Handler) verifyExecutionReceipts(w http.ResponseWriter, r *http.Request) {
	if h.receipts == nil {
		writeError(w, http.StatusServiceUnavailable, "local execution receipt verification is not configured in this build")
		return
	}
	verification, err := h.receipts.VerifyExecutionReceiptChain(r.Context())
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrExecutionReceiptIntegrity):
			writeError(w, http.StatusConflict, "local receipt or history integrity check failed")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
		default:
			writeError(w, http.StatusServiceUnavailable, "local receipt integrity could not be checked")
		}
		return
	}
	writeJSON(w, http.StatusOK, executionReceiptVerificationResponse{
		Verified: verification.Verified, ReceiptsChecked: verification.ReceiptsChecked,
		HistoryEventsChecked:                 verification.HistoryEventsChecked,
		SourceScopeClassificationsChecked:    verification.SourceScopeClassificationsChecked,
		SourceScopeProofReceiptsChecked:      verification.SourceScopeProofReceiptsChecked,
		SourceScopeProofInvalidationsChecked: verification.SourceScopeProofInvalidationsChecked,
		SyntheticSessionSourcesChecked:       verification.SyntheticSessionSourcesChecked,
		SyntheticSessionAssertionsChecked:    verification.SyntheticSessionAssertionsChecked,
		SourceExtractionEventsChecked:        verification.SourceExtractionEventsChecked,
		ApprovalsChecked:                     verification.ApprovalsChecked,
		TerminalAttemptsWithoutReceipts:      verification.TerminalAttemptsWithoutReceipts, ReadOnly: true,
	})
}

func (h *Handler) latestPayPalSandboxScopes(w http.ResponseWriter, r *http.Request) {
	if h.paypal == nil {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox scope checking is not configured in this build")
		return
	}
	status, err := h.paypal.Latest(r.Context())
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalNotConfigured):
			writeJSON(w, http.StatusOK, payPalScopeSnapshot{Configured: false})
		case errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified):
			writeError(w, http.StatusConflict, "PayPal credentials are not loaded and external requests are disabled until same-user process isolation is qualified")
		case errors.Is(err, execution.ErrPayPalScopeCheckNotFound):
			writeJSON(w, http.StatusOK, payPalScopeSnapshot{Configured: true})
		case errors.Is(err, execution.ErrPayPalSandboxOnly):
			writeError(w, http.StatusConflict, "PayPal scope checking is restricted to Sandbox")
		case errors.Is(err, execution.ErrInvalidPayPalEnv):
			writeError(w, http.StatusBadRequest, "PayPal Sandbox configuration file is invalid")
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; stored scope evidence is unavailable")
		default:
			writeError(w, http.StatusServiceUnavailable, "the local PayPal scope receipt is unavailable")
		}
		return
	}
	writeJSON(w, http.StatusOK, payPalScopeSnapshot{Configured: true, Status: &status})
}

func (h *Handler) latestPayPalInvoiceReadCheck(w http.ResponseWriter, r *http.Request) {
	checker, ok := h.paypal.(PayPalInvoiceReadEndpointChecker)
	if !ok {
		writeJSON(w, http.StatusOK, payPalInvoiceReadSnapshot{Configured: false})
		return
	}
	status, err := checker.LatestInvoiceReadEndpoint(r.Context())
	if errors.Is(err, execution.ErrPayPalNotConfigured) {
		writeJSON(w, http.StatusOK, payPalInvoiceReadSnapshot{Configured: false})
		return
	}
	if errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified) {
		writeError(w, http.StatusConflict, "PayPal credentials are not loaded and external requests are disabled until same-user process isolation is qualified")
		return
	}
	if errors.Is(err, execution.ErrPayPalInvoiceReadCheckNotFound) {
		writeJSON(w, http.StatusOK, payPalInvoiceReadSnapshot{Configured: true})
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the saved PayPal invoice-read check could not be loaded")
		return
	}
	writeJSON(w, http.StatusOK, payPalInvoiceReadSnapshot{Configured: true, Status: &status})
}

func (h *Handler) checkPayPalInvoiceReadEndpoint(w http.ResponseWriter, r *http.Request) {
	var request payPalInvoiceReadCheckRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.Confirm {
		writeError(w, http.StatusBadRequest, "explicit confirmation is required for the read-only synthetic invoice-number search")
		return
	}
	checker, ok := h.paypal.(PayPalInvoiceReadEndpointChecker)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox invoice-read checking is not configured in this build")
		return
	}
	status, err := checker.CheckInvoiceReadEndpoint(r.Context())
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalNotConfigured):
			writeError(w, http.StatusConflict, "PayPal Sandbox credentials are not configured")
		case errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified):
			writeError(w, http.StatusConflict, "PayPal credentials are not loaded and external requests are disabled until same-user process isolation is qualified")
		case errors.Is(err, execution.ErrPayPalSandboxOnly):
			writeError(w, http.StatusConflict, "invoice-read checking is restricted to PayPal Sandbox")
		case errors.Is(err, execution.ErrInvalidPayPalEnv):
			writeError(w, http.StatusBadRequest, "PayPal Sandbox configuration is invalid")
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; invoice-read checking is unavailable")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
		case errors.Is(err, execution.ErrPayPalScopeCheckNotFound):
			writeError(w, http.StatusConflict, "record a current Sandbox app-scope receipt before checking invoice-read access")
		case errors.Is(err, execution.ErrPayPalPermissionMissing):
			writeError(w, http.StatusConflict, "the current Sandbox OAuth token lacks invoice-read scope")
		case errors.Is(err, execution.ErrPayPalUnavailable):
			writeError(w, http.StatusBadGateway, "PayPal Sandbox invoice-read checking could not complete or be retained")
		default:
			writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox invoice-read checking is unavailable")
		}
		return
	}
	writeJSON(w, http.StatusOK, payPalInvoiceReadCheckResponse{
		Status: status, ReadOnly: true, ProviderStateChangeAttempted: false,
	})
}

func (h *Handler) latestPayPalSandboxIdentity(w http.ResponseWriter, r *http.Request) {
	if h.paypalIdentity == nil {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox account identity checking is not configured in this build")
		return
	}
	snapshot, err := h.paypalIdentity.Snapshot(r.Context())
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified):
			writeError(w, http.StatusConflict, "PayPal credentials and identity evidence are unavailable until same-user process isolation is qualified")
		case errors.Is(err, execution.ErrPayPalSandboxOnly):
			writeError(w, http.StatusConflict, "PayPal account identity checking is restricted to Sandbox")
		case errors.Is(err, execution.ErrInvalidPayPalEnv):
			writeError(w, http.StatusBadRequest, "PayPal Sandbox configuration file is invalid")
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; stored account identity evidence is unavailable")
		default:
			writeError(w, http.StatusServiceUnavailable, "the local PayPal account identity receipt is unavailable")
		}
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (h *Handler) startPayPalSandboxIdentity(w http.ResponseWriter, r *http.Request) {
	var request struct{}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if h.paypalIdentity == nil {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox account identity checking is not configured in this build")
		return
	}
	start, err := h.paypalIdentity.Begin(r.Context())
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified):
			writeError(w, http.StatusConflict, "PayPal credentials are not loaded and account identity access is disabled until same-user process isolation is qualified")
		case errors.Is(err, execution.ErrPayPalNotConfigured):
			writeError(w, http.StatusConflict, "PayPal Sandbox credentials are not configured for this build")
		case errors.Is(err, execution.ErrPayPalIdentityNotConfigured):
			writeError(w, http.StatusConflict, "configure the exact return URL through the qualified packaged broker and register it in the PayPal Sandbox app settings")
		case errors.Is(err, execution.ErrPayPalSandboxOnly):
			writeError(w, http.StatusConflict, "PayPal account identity checking is restricted to Sandbox")
		case errors.Is(err, execution.ErrInvalidPayPalEnv):
			writeError(w, http.StatusBadRequest, "PayPal Sandbox configuration file is invalid")
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; account identity checking is unavailable")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
		default:
			writeError(w, http.StatusBadGateway, "PayPal Sandbox account identity link could not be prepared")
		}
		return
	}
	writeJSON(w, http.StatusOK, start)
}

func (h *Handler) completePayPalSandboxIdentity(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	result := "failed"
	state := r.URL.Query().Get("state")
	if h.paypalIdentity != nil {
		providerError := r.URL.Query().Get("error")
		if providerError == "access_denied" {
			h.paypalIdentity.Cancel(state)
			result = "denied"
		} else if providerError != "" {
			h.paypalIdentity.Cancel(state)
		} else if _, err := h.paypalIdentity.Complete(r.Context(), state, r.URL.Query().Get("code")); err == nil {
			result = "complete"
		} else if errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified) {
			result = "isolation_unqualified"
		}
	}
	location := h.uiReturnURL + "&paypal_identity=" + result
	http.Redirect(w, r, location, http.StatusSeeOther)
}

func (h *Handler) currentPayPalDraftCapability(w http.ResponseWriter, r *http.Request) {
	manager, ok := h.paypalIdentity.(PayPalDraftCapabilityManager)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "local PayPal draft capability controls are not configured in this build")
		return
	}
	status, err := manager.CurrentDraftCapability(r.Context())
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; local capability evidence is unavailable")
		case errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified):
			writeError(w, http.StatusConflict, "PayPal credentials and capability evidence are unavailable until same-user process isolation is qualified")
		case errors.Is(err, execution.ErrExecutionReceiptIntegrity):
			writeError(w, http.StatusConflict, "local capability or history integrity verification failed")
		default:
			writeError(w, http.StatusServiceUnavailable, "the local PayPal draft capability could not be read")
		}
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *Handler) grantPayPalDraftCapability(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Confirmed bool `json:"confirmed"`
	}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.Confirmed {
		writeError(w, http.StatusBadRequest, "confirm the local BHG capability grant in the workbench")
		return
	}
	manager, ok := h.paypalIdentity.(PayPalDraftCapabilityManager)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "local PayPal draft capability controls are not configured in this build")
		return
	}
	status, err := manager.GrantDraftCapability(r.Context(), request.Confirmed)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalDraftCapabilityConsentRequired):
			writeError(w, http.StatusBadRequest, "confirm the local BHG capability grant in the workbench")
		case errors.Is(err, execution.ErrPayPalNotConfigured):
			writeError(w, http.StatusConflict, "PayPal Sandbox credentials are not configured")
		case errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified):
			writeError(w, http.StatusConflict, "PayPal Sandbox reconciliation is disabled until same-user process isolation is qualified")
		case errors.Is(err, execution.ErrPayPalAccountIdentityNotFound), errors.Is(err, execution.ErrPayPalDraftCapabilityIdentityRequired):
			writeError(w, http.StatusConflict, "complete the connected Sandbox account identity check before granting this capability")
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; local capability cannot be granted")
		case errors.Is(err, execution.ErrExecutionReceiptIntegrity):
			writeError(w, http.StatusConflict, "local capability or history integrity verification failed")
		default:
			writeError(w, http.StatusServiceUnavailable, "the local PayPal draft capability could not be recorded")
		}
		return
	}
	writeJSON(w, http.StatusCreated, status)
}

func (h *Handler) revokePayPalDraftCapability(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Confirmed bool `json:"confirmed"`
	}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.Confirmed {
		writeError(w, http.StatusBadRequest, "confirm revocation of this exact local BHG capability")
		return
	}
	manager, ok := h.paypalIdentity.(PayPalDraftCapabilityManager)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "local PayPal draft capability controls are not configured in this build")
		return
	}
	status, err := manager.RevokeDraftCapability(r.Context(), r.PathValue("grantID"), request.Confirmed)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalDraftCapabilityConsentRequired):
			writeError(w, http.StatusBadRequest, "confirm revocation of this exact local BHG capability")
		case errors.Is(err, execution.ErrPayPalDraftCapabilityNotFound):
			writeError(w, http.StatusNotFound, "local PayPal draft capability grant was not found")
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; local capability cannot be revoked safely")
		case errors.Is(err, execution.ErrExecutionReceiptIntegrity):
			writeError(w, http.StatusConflict, "local capability or history integrity verification failed")
		default:
			writeError(w, http.StatusServiceUnavailable, "the local PayPal draft capability could not be revoked")
		}
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func currentDraftEvidence(store *evidence.Store, selected []draftPreviewEvidenceRef, invoiceDate time.Time) ([]draftPreviewEvidence, error) {
	overview := store.Overview()
	sources := make(map[string]evidence.Source, len(overview.Sources))
	for _, source := range overview.Sources {
		sources[source.ID] = source
	}
	spans := make(map[string]evidence.Span, len(overview.Spans))
	for _, span := range overview.Spans {
		spans[span.ID] = span
	}
	assertions := make(map[string]evidence.Assertion, len(overview.Assertions))
	for _, assertion := range overview.Assertions {
		assertions[assertion.ID] = assertion
	}
	reviewHolds := make(map[string]evidence.AssertionReviewHold, len(overview.AssertionReviewHolds))
	for _, hold := range overview.AssertionReviewHolds {
		if hold.Status == "active" {
			reviewHolds[hold.AssertionID] = hold
		}
	}
	seen := make(map[string]struct{}, len(selected))
	result := make([]draftPreviewEvidence, 0, len(selected))
	for _, reference := range selected {
		if _, duplicate := seen[reference.AssertionID]; duplicate {
			return nil, evidence.ErrInvalid
		}
		seen[reference.AssertionID] = struct{}{}
		assertion, ok := assertions[reference.AssertionID]
		if !ok || assertion.Version != reference.Version || assertion.OwnerValidation != "accepted_by_owner" {
			return nil, evidence.ErrNotFound
		}
		if hold, held := reviewHolds[assertion.ID]; held && hold.AssertionVersion == assertion.Version {
			return nil, evidence.ErrAssertionReviewHeld
		}
		scope := evidence.AssertionScope{ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID}
		currentAssertions, conflict := evidence.CurrentAssertionsForDateInScope(overview.Assertions, scope, assertion.Predicate, invoiceDate, overview.AssertionRetractions)
		if conflict {
			return nil, evidence.ErrConflict
		}
		current := false
		for _, currentAssertion := range currentAssertions {
			if currentAssertion.ID == assertion.ID {
				current = true
				break
			}
		}
		if !current {
			return nil, evidence.ErrNotFound
		}
		source, ok := sources[assertion.SourceID]
		if !ok || source.ExtractionState != "extracted" || source.SHA256 != assertion.SourceSHA256 {
			return nil, evidence.ErrNotFound
		}
		span, ok := spans[assertion.EvidenceSpanID]
		if !ok || span.SourceID != source.ID {
			return nil, evidence.ErrNotFound
		}
		detail, err := store.Detail(source.ID)
		if err != nil || !sourceMatchesSpan(source, detail.Text, span) {
			return nil, evidence.ErrInvalid
		}
		result = append(result, draftPreviewEvidence{
			AssertionID: assertion.ID,
			Version:     assertion.Version,
			ProjectID:   assertion.ProjectID,
			AgreementID: assertion.AgreementID,
			Predicate:   assertion.Predicate,
			Value:       assertion.Value,
			SourceID:    source.ID,
			SourceName:  source.Filename,
			SourceSHA:   source.SHA256,
			Quote:       span.Quote,
			sourceText:  []byte(detail.Text),
			startByte:   span.StartByte,
			endByte:     span.EndByte,
		})
	}
	return result, nil
}

func sourceMatchesSpan(source evidence.Source, text string, span evidence.Span) bool {
	data := []byte(text)
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != source.SHA256 || span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > len(data) {
		return false
	}
	if !utf8.Valid(data[:span.StartByte]) || !utf8.Valid(data[:span.EndByte]) {
		return false
	}
	return string(data[span.StartByte:span.EndByte]) == span.Quote
}

func findModel(catalog learning.Catalog, name, digest string) (learning.Model, bool) {
	for _, model := range catalog.Models {
		if model.Name == name && strings.EqualFold(model.Digest, digest) {
			return model, true
		}
	}
	return learning.Model{}, false
}

func (h *Handler) importSource(w http.ResponseWriter, r *http.Request) {
	if !isTextContentType(r.Header.Get("Content-Type")) {
		writeError(w, http.StatusUnsupportedMediaType, "source must be plain UTF-8 text")
		return
	}
	filenameValue, err := url.PathUnescape(r.Header.Get("X-BHG-Filename"))
	if err != nil || filenameValue == "" {
		writeError(w, http.StatusBadRequest, "provide a valid X-BHG-Filename header")
		return
	}
	body := http.MaxBytesReader(w, r.Body, evidence.MaxSourceBytes+1)
	data, err := io.ReadAll(body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "source exceeds the 1 MiB limit")
			return
		}
		writeError(w, http.StatusBadRequest, "could not read source")
		return
	}
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	source, err := h.evidence.ImportWithScope(data, filenameValue, contentType,
		decodeOptionalHeader(r.Header.Get("X-BHG-Counterparty")),
		decodeOptionalHeader(r.Header.Get("X-BHG-Project-ID")),
		decodeOptionalHeader(r.Header.Get("X-BHG-Agreement-ID")))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, source)
}

func (h *Handler) previewContextPacket(w http.ResponseWriter, r *http.Request) {
	var request contextPacketPreviewRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if len(request.SourceIDs) > agentcontext.ContextPacketMaxIncluded || len(request.Assertions) > agentcontext.ContextPacketMaxAssertions {
		writeError(w, http.StatusBadRequest, "select at most fifty source versions and one hundred assertion passages")
		return
	}
	if len(request.SourceIDs) == 0 && len(request.Assertions) == 0 {
		writeError(w, http.StatusBadRequest, "select exact source text or at least one current owner-accepted assertion")
		return
	}

	overview := h.evidence.Overview()
	availableSources := overview.Sources
	availableByID := make(map[string]evidence.Source, len(availableSources))
	available := make([]agentcontext.ContextSourceReference, 0, len(availableSources))
	for _, source := range availableSources {
		availableByID[source.ID] = source
		available = append(available, agentcontext.ContextSourceReference{
			ID: source.ID, Filename: source.Filename, ContentType: source.ContentType,
			ByteLength: source.ByteLength, SHA256: source.SHA256,
		})
	}
	detailsBySourceID := make(map[string]evidence.SourceDetail)
	sourceDetailFor := func(source evidence.Source) (evidence.SourceDetail, bool) {
		detail, loaded := detailsBySourceID[source.ID]
		if loaded {
			if detail.Source.ID != source.ID || detail.Source.Filename != source.Filename || detail.Source.ContentType != source.ContentType ||
				detail.Source.SHA256 != source.SHA256 || detail.Source.ByteLength != source.ByteLength || detail.Source.ExtractionState != source.ExtractionState {
				return evidence.SourceDetail{}, false
			}
			return detail, true
		}
		var err error
		detail, err = h.evidence.Detail(source.ID)
		if err != nil {
			return evidence.SourceDetail{}, false
		}
		if detail.Source.ID != source.ID || detail.Source.Filename != source.Filename || detail.Source.ContentType != source.ContentType ||
			detail.Source.SHA256 != source.SHA256 || detail.Source.ByteLength != source.ByteLength || detail.Source.ExtractionState != source.ExtractionState ||
			len(detail.Text) != source.ByteLength {
			return evidence.SourceDetail{}, false
		}
		digest := sha256.Sum256([]byte(detail.Text))
		if hex.EncodeToString(digest[:]) != source.SHA256 {
			return evidence.SourceDetail{}, false
		}
		detailsBySourceID[source.ID] = detail
		return detail, true
	}

	selected := make([]agentcontext.ContextSourceSnapshot, 0, len(request.SourceIDs))
	for _, sourceID := range request.SourceIDs {
		source, exists := availableByID[sourceID]
		if !exists {
			writeError(w, http.StatusBadRequest, "select only source versions currently shown in Evidence")
			return
		}
		detail, available := sourceDetailFor(source)
		if !available {
			writeError(w, http.StatusConflict, "a selected source version changed or is unavailable; refresh Evidence and try again")
			return
		}
		selected = append(selected, agentcontext.ContextSourceSnapshot{
			ContextSourceReference: agentcontext.ContextSourceReference{
				ID: source.ID, Filename: source.Filename, ContentType: source.ContentType,
				ByteLength: source.ByteLength, SHA256: source.SHA256,
			},
			Text: detail.Text,
		})
	}

	selectedAssertions := make([]agentcontext.ContextAssertionSnapshot, 0, len(request.Assertions))
	assertionsByID := make(map[string]evidence.Assertion, len(overview.Assertions))
	for _, assertion := range overview.Assertions {
		assertionsByID[assertion.ID] = assertion
	}
	spansByID := make(map[string]evidence.Span, len(overview.Spans))
	for _, span := range overview.Spans {
		spansByID[span.ID] = span
	}
	seenAssertions := make(map[string]struct{}, len(request.Assertions))
	var effectiveDate time.Time
	if len(request.Assertions) > 0 {
		parsed, err := time.Parse("2006-01-02", request.EffectiveDate)
		if err != nil || parsed.Format("2006-01-02") != request.EffectiveDate {
			writeError(w, http.StatusBadRequest, "choose an exact effective date for accepted assertion evidence")
			return
		}
		effectiveDate = parsed
	}
	for _, selection := range request.Assertions {
		if selection.AssertionID == "" || selection.AssertionVersion < 1 {
			writeError(w, http.StatusBadRequest, "select exact assertion IDs and versions")
			return
		}
		if _, duplicate := seenAssertions[selection.AssertionID]; duplicate {
			writeError(w, http.StatusBadRequest, "select each assertion version only once")
			return
		}
		seenAssertions[selection.AssertionID] = struct{}{}

		assertion, exists := assertionsByID[selection.AssertionID]
		if !exists || assertion.Version != selection.AssertionVersion {
			writeError(w, http.StatusConflict, "a selected assertion version changed or is unavailable; refresh Evidence and review it again")
			return
		}
		if assertion.OwnerValidation != "accepted_by_owner" {
			writeError(w, http.StatusConflict, "context can include only owner-accepted assertion interpretations")
			return
		}
		retracted := false
		for _, retraction := range overview.AssertionRetractions {
			if retraction.AssertionID == assertion.ID && retraction.AssertionVersion == assertion.Version {
				retracted = true
				break
			}
		}
		if retracted {
			writeError(w, http.StatusConflict, "a selected assertion was retracted; refresh Evidence and choose a current interpretation")
			return
		}
		for _, hold := range overview.AssertionReviewHolds {
			if hold.AssertionID == assertion.ID && hold.AssertionVersion == assertion.Version && hold.Status == "active" {
				writeError(w, http.StatusConflict, "a selected assertion is held for owner review; resolve that review before including it")
				return
			}
		}
		currentAssertions, conflict := evidence.CurrentAssertionsForDateInScope(
			overview.Assertions,
			evidence.AssertionScope{ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID},
			assertion.Predicate,
			effectiveDate,
			overview.AssertionRetractions,
		)
		if conflict {
			writeError(w, http.StatusConflict, "selected assertion has an unresolved conflict on the effective date; resolve the conflict before including it")
			return
		}
		isCurrent := false
		for _, current := range currentAssertions {
			if current.ID == assertion.ID && current.Version == assertion.Version {
				isCurrent = true
				break
			}
		}
		if !isCurrent {
			writeError(w, http.StatusConflict, "a selected assertion is not current on the effective date; refresh Evidence and choose a current interpretation")
			return
		}

		source, exists := availableByID[assertion.SourceID]
		if !exists || source.ExtractionState != "extracted" || source.SHA256 != assertion.SourceSHA256 {
			writeError(w, http.StatusConflict, "the selected assertion source is unavailable, not extracted, or has changed; review its evidence first")
			return
		}
		span, exists := spansByID[assertion.EvidenceSpanID]
		if !exists || span.SourceID != source.ID || span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > source.ByteLength {
			writeError(w, http.StatusConflict, "the selected assertion's exact evidence span is unavailable; review its source passage again")
			return
		}
		detail, available := sourceDetailFor(source)
		if !available {
			writeError(w, http.StatusConflict, "a selected assertion source version changed or is unavailable; refresh Evidence and try again")
			return
		}
		if span.EndByte > len(detail.Text) || detail.Text[span.StartByte:span.EndByte] != span.Quote {
			writeError(w, http.StatusConflict, "the selected assertion's quote no longer matches its exact source bytes; review its evidence again")
			return
		}
		selectedAssertions = append(selectedAssertions, agentcontext.ContextAssertionSnapshot{
			ID: assertion.ID, Version: assertion.Version, ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID,
			Predicate: assertion.Predicate, Value: assertion.Value, ValidFrom: assertion.ValidFrom, ValidUntil: assertion.ValidUntil,
			RecordedAt: assertion.RecordedAt,
			SourceID:   source.ID, SourceSHA256: source.SHA256, EvidenceSpanID: span.ID,
			SpanStartByte: span.StartByte, SpanEndByte: span.EndByte, Quote: span.Quote, SourceText: detail.Text,
		})
	}

	packet, err := agentcontext.CompileContextPacket(agentcontext.ContextPacketInput{
		Purpose: request.Purpose, EffectiveDate: request.EffectiveDate,
		Available: available, SelectedIDs: request.SourceIDs, Selected: selected, SelectedAssertions: selectedAssertions,
	})
	if err != nil {
		if errors.Is(err, agentcontext.ErrContextPacketTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "the exact context packet exceeds 64 KiB; select fewer or shorter source versions or assertion passages")
			return
		}
		writeError(w, http.StatusBadRequest, "choose a supported purpose and at least one exact source version or current owner-accepted assertion")
		return
	}
	writeJSON(w, http.StatusOK, packet)
}

func (h *Handler) sourceDetail(w http.ResponseWriter, r *http.Request) {
	detail, err := h.evidence.Detail(r.PathValue("sourceID"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) compareSources(w http.ResponseWriter, r *http.Request) {
	comparison, err := h.evidence.CompareSources(r.PathValue("sourceID"), r.PathValue("comparisonID"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, comparison)
}

func (h *Handler) placeAssertionReviewHold(w http.ResponseWriter, r *http.Request) {
	var request assertionReviewHoldRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	hold, err := h.evidence.PlaceAssertionReviewHold(
		r.PathValue("sourceID"), r.PathValue("comparisonID"), r.PathValue("assertionID"), request.AssertionVersion,
	)
	if err != nil {
		if errors.Is(err, evidence.ErrScope) {
			writeError(w, http.StatusConflict, "selected assertion does not directly cite the selected baseline snapshot")
			return
		}
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hold)
}

func (h *Handler) releaseAssertionReviewHold(w http.ResponseWriter, r *http.Request) {
	var request assertionReviewHoldRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	hold, err := h.evidence.ReleaseAssertionReviewHold(r.PathValue("assertionID"), r.PathValue("holdID"), request.AssertionVersion)
	if err != nil {
		if errors.Is(err, evidence.ErrScope) {
			writeError(w, http.StatusConflict, "review hold does not match the selected assertion version")
			return
		}
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hold)
}

func (h *Handler) previewSourceLineage(w http.ResponseWriter, r *http.Request) {
	preview, err := h.evidence.PreviewSourceLineage(r.PathValue("sourceID"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (h *Handler) declareSourcePredecessor(w http.ResponseWriter, r *http.Request) {
	var request sourceLineageRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	lineage, err := h.evidence.DeclareSourcePredecessor(r.PathValue("sourceID"), request.PredecessorSourceID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, lineage)
}

func (h *Handler) retractSourcePredecessor(w http.ResponseWriter, r *http.Request) {
	removed, err := h.evidence.RetractSourcePredecessor(r.PathValue("sourceID"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"removed": removed})
}

func (h *Handler) createSpan(w http.ResponseWriter, r *http.Request) {
	var request spanRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	span, err := h.evidence.CreateSpan(r.PathValue("sourceID"), request.StartByte, request.EndByte)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, span)
}

func (h *Handler) acceptAssertion(w http.ResponseWriter, r *http.Request) {
	var request evidence.AssertionInput
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	assertion, err := h.evidence.AcceptAssertionWithBeforeRecord(request, func(assertion evidence.Assertion) error {
		_, err := h.emitAgreementAmendedEvent(assertion)
		return err
	})
	if err != nil {
		if errors.Is(err, evidence.ErrAssertionAcceptanceHook) {
			writeError(w, http.StatusInternalServerError, "the amendment wake could not be queued, so the assertion was not accepted")
			return
		}
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, assertion)
}

// emitAgreementAmendedEvent routes one privacy-minimal event for an accepted
// superseding agreement assertion. Its event identity is bound to the accepted
// assertion ID and version, so replaying this same mutation routes no new wakes.
// The callback orders event creation before the in-memory evidence record. The
// two process-memory stores do not share a durable transaction or outbox.
func (h *Handler) emitAgreementAmendedEvent(assertion evidence.Assertion) (agentcontext.WakeReceipt, error) {
	if assertion.AgreementID == "" || assertion.SupersedesAssertion == "" {
		return agentcontext.WakeReceipt{}, nil
	}
	if h.wakes == nil {
		return agentcontext.WakeReceipt{}, errors.New("wake coordinator is unavailable")
	}
	body, err := json.Marshal(struct {
		ProjectID             string `json:"project_id"`
		AgreementID           string `json:"agreement_id"`
		AssertionID           string `json:"assertion_id"`
		AssertionVersion      int    `json:"assertion_version"`
		SupersedesAssertionID string `json:"supersedes_assertion_id"`
		SourceID              string `json:"source_id"`
		SourceSHA256          string `json:"source_sha256"`
	}{
		ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID,
		AssertionID: assertion.ID, AssertionVersion: assertion.Version,
		SupersedesAssertionID: assertion.SupersedesAssertion,
		SourceID:              assertion.SourceID, SourceSHA256: assertion.SourceSHA256,
	})
	if err != nil {
		return agentcontext.WakeReceipt{}, fmt.Errorf("encode agreement amendment event metadata: %w", err)
	}
	keyMaterial := fmt.Sprintf("bhg.agreement.amended.v1\n%s\n%d", assertion.ID, assertion.Version)
	keyDigest := sha256.Sum256([]byte(keyMaterial))
	return h.wakes.Receive(agentcontext.EventInput{
		Kind:       "agreement.amended",
		Source:     "local.manual",
		ExternalID: "agreement-amended:v1:" + hex.EncodeToString(keyDigest[:]),
		Subject:    "An agreement assertion superseded an earlier version",
		Body:       string(body),
	})
}

func (h *Handler) queryAssertionHistory(w http.ResponseWriter, r *http.Request) {
	var request assertionKnowledgeQueryRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	asKnownAt, err := time.Parse(time.RFC3339Nano, request.AsKnownAt)
	if err != nil {
		writeError(w, http.StatusBadRequest, "as_known_at must be an RFC 3339 timestamp")
		return
	}
	result, err := h.evidence.QueryAssertionsAsKnownAt(evidence.AssertionKnowledgeQuery{
		Scope: evidence.AssertionScope{
			ProjectID:   request.ProjectID,
			AgreementID: request.AgreementID,
		},
		Predicate: request.Predicate,
		ValidDate: request.ValidDate,
		AsKnownAt: asKnownAt,
	})
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) recordAssertionResolution(w http.ResponseWriter, r *http.Request) {
	var request assertionResolutionRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.Confirm {
		writeError(w, http.StatusBadRequest, "explicit confirmation is required to record an owner resolution")
		return
	}
	action, err := assertionResolutionOwnerAction(request)
	if err != nil {
		writeError(w, http.StatusBadRequest, "owner resolution action could not be canonicalized")
		return
	}
	authorizer, ok := h.ownerActionAuthorizer.(exactSensitiveOwnerActionAuthorizer)
	if !ok {
		writeError(w, http.StatusConflict, "exact-action owner verification is unavailable")
		return
	}
	verified, err := authorizer.AuthorizeOwnerAction(r.Context(), action)
	if err != nil || !verified.Matches(action) {
		writeError(w, http.StatusConflict, "owner challenge did not verify this exact resolution action")
		return
	}
	verifiedEvidence := verified.Evidence()
	event, err := h.evidence.RecordAssertionResolution(evidence.AssertionResolutionInput{
		Scope:     evidence.AssertionScope{ProjectID: request.ProjectID, AgreementID: request.AgreementID},
		Predicate: request.Predicate, ValidDate: request.ValidDate, Action: request.Action,
		SelectedAssertionID: request.SelectedAssertionID, ExpectedEventID: request.ExpectedEventID,
		Claims: request.Claims,
		ActorProof: evidence.AssertionResolutionActorProof{
			ActionSHA256: verifiedEvidence.ActionSHA256, ChallengeID: verifiedEvidence.ChallengeID,
			CredentialSHA256: verifiedEvidence.CredentialSHA256, VerifiedAt: verifiedEvidence.VerifiedAt,
			ExpiresAt: verifiedEvidence.ExpiresAt,
		},
	})
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, event)
}

func assertionResolutionOwnerAction(request assertionResolutionRequest) (authority.OwnerAction, error) {
	claims := append([]evidence.AssertionResolutionClaim(nil), request.Claims...)
	sort.Slice(claims, func(i, j int) bool {
		if claims[i].AssertionID != claims[j].AssertionID {
			return claims[i].AssertionID < claims[j].AssertionID
		}
		return claims[i].AssertionVersion < claims[j].AssertionVersion
	})
	payload, err := json.Marshal(struct {
		ProjectID           string `json:"project_id"`
		AgreementID         string `json:"agreement_id"`
		Predicate           string `json:"predicate"`
		ValidDate           string `json:"valid_date"`
		Action              string `json:"action"`
		SelectedAssertionID string `json:"selected_assertion_id"`
		ExpectedEventID     string `json:"expected_event_id"`
		Confirmed           bool   `json:"confirmed"`
	}{request.ProjectID, request.AgreementID, request.Predicate, request.ValidDate, request.Action,
		request.SelectedAssertionID, request.ExpectedEventID, request.Confirm})
	if err != nil {
		return authority.OwnerAction{}, err
	}
	evidenceBytes, err := json.Marshal(claims)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	payloadDigest := sha256.Sum256(payload)
	evidenceDigest := sha256.Sum256(evidenceBytes)
	payloadSHA := hex.EncodeToString(payloadDigest[:])
	evidenceSHA := hex.EncodeToString(evidenceDigest[:])
	operation := "evidence.assertion_resolution." + request.Action
	return authority.OwnerAction{
		ActionID:  "assertion-resolution:" + payloadSHA + ":" + evidenceSHA,
		Operation: operation, AccountIdentity: "bhg-local-evidence-session",
		PayloadSHA256: payloadSHA, EvidenceSHA256: evidenceSHA,
		PolicyID: "bhg.assertion-resolution", PolicyVersion: 1,
	}, nil
}

func (h *Handler) retractAssertion(w http.ResponseWriter, r *http.Request) {
	var request assertionRetractionRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.Version < 1 {
		writeError(w, http.StatusBadRequest, "assertion version must be a positive integer")
		return
	}
	if !request.Confirm {
		writeError(w, http.StatusBadRequest, "explicit confirmation is required to retract an assertion")
		return
	}
	if !isSHA256Text(request.AssertionSHA256) || !isSHA256Text(request.SourceSHA256) {
		writeError(w, http.StatusBadRequest, "assertion_sha256 and source_sha256 must be canonical SHA-256 digests")
		return
	}
	retraction, err := h.evidence.RetractAssertionIfCurrent(
		r.PathValue("assertionID"), request.Version, request.AssertionSHA256, request.SourceSHA256,
	)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, retraction)
}

func (h *Handler) receiveEvent(w http.ResponseWriter, r *http.Request) {
	var request agentcontext.EventInput
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if strings.TrimSpace(request.Kind) == "source.snapshot_comparison.changed" {
		writeError(w, http.StatusBadRequest, "snapshot comparison events must be routed from an existing changed source pair")
		return
	}
	h.receiveWakeEvent(w, request)
}

func (h *Handler) receiveSourceComparisonEvent(w http.ResponseWriter, r *http.Request) {
	var request struct{}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	comparison, err := h.evidence.CompareSources(r.PathValue("sourceID"), r.PathValue("comparisonID"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if comparison.ContentStatus != "changed" {
		writeError(w, http.StatusConflict, "selected source snapshots have not changed; no Watch event was created")
		return
	}
	body, err := json.Marshal(snapshotComparisonEventBody{
		ComparisonBasis:         "owner-selected-snapshot-pair",
		LineageVerified:         false,
		SemanticSupportAssessed: false,
		Baseline: snapshotComparisonEventSource{
			SourceID: comparison.Baseline.ID, SHA256: comparison.Baseline.SHA256, ByteLength: comparison.Baseline.ByteLength,
		},
		Comparison: snapshotComparisonEventSource{
			SourceID: comparison.Comparison.ID, SHA256: comparison.Comparison.SHA256, ByteLength: comparison.Comparison.ByteLength,
		},
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not prepare the snapshot comparison event")
		return
	}
	h.receiveWakeEvent(w, agentcontext.EventInput{
		Kind:       "source.snapshot_comparison.changed",
		Source:     "local.watch",
		ExternalID: "snapshot-comparison:" + comparison.Baseline.ID + ":" + comparison.Comparison.ID + ":" + comparison.Comparison.SHA256,
		Subject:    "Owner-selected imported snapshots differ",
		Body:       string(body),
	})
}

func (h *Handler) receiveWakeEvent(w http.ResponseWriter, request agentcontext.EventInput) {
	receipt, err := h.wakes.Receive(request)
	if errors.Is(err, agentcontext.ErrEventConflict) {
		writeError(w, http.StatusConflict, "source event id was already used with different content")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "event did not pass local intake validation")
		return
	}
	status := http.StatusCreated
	if receipt.Duplicate {
		status = http.StatusOK
	}
	writeJSON(w, status, receipt)
}

func (h *Handler) previewEventRecipients(w http.ResponseWriter, r *http.Request) {
	var request eventPreviewRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	preview, err := h.wakes.PreviewRecipients(request.Kind)
	if err != nil {
		writeError(w, http.StatusBadRequest, "event kind is not supported for local preview")
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (h *Handler) cancelWakeRequest(w http.ResponseWriter, r *http.Request) {
	receipt, err := h.wakes.CancelWakeRequest(r.PathValue("wakeID"))
	switch {
	case errors.Is(err, agentcontext.ErrWakeNotFound):
		writeError(w, http.StatusNotFound, "wake request not found")
		return
	case errors.Is(err, agentcontext.ErrWakeNotQueued):
		writeError(w, http.StatusConflict, "wake request is no longer waiting for a runtime")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "could not cancel wake request")
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

func (h *Handler) updateAgentSubscriptions(w http.ResponseWriter, r *http.Request) {
	var request agentSubscriptionsRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.Subscriptions == nil {
		writeError(w, http.StatusBadRequest, "subscriptions must be a JSON array")
		return
	}
	agent, err := h.wakes.SetAgentSubscriptions(r.PathValue("agentID"), request.Subscriptions)
	switch {
	case errors.Is(err, agentcontext.ErrAgentNotFound):
		writeError(w, http.StatusNotFound, "agent profile not found")
		return
	case errors.Is(err, agentcontext.ErrInvalidSubscriptions):
		writeError(w, http.StatusBadRequest, "agent subscriptions are invalid")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "could not update agent subscriptions")
		return
	}
	writeJSON(w, http.StatusOK, agent)
}

func (h *Handler) localOnly(next http.Handler, coreAddress string, uiOrigins ...string) http.Handler {
	allowedOrigins := map[string]bool{
		"http://" + coreAddress: true,
	}
	for _, uiOrigin := range uiOrigins {
		allowedOrigins[uiOrigin] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Host != coreAddress {
			writeError(w, http.StatusForbidden, "request host is not allowed")
			return
		}
		if origin := r.Header.Get("Origin"); origin == packagedUIOrigin {
			_, verifiedAppContainer := verifiedtransport.PackagePipeClientFromContext(r.Context())
			_, verifiedBroker := verifiedtransport.PackagedBrokerPipeClientFromContext(r.Context())
			if !verifiedAppContainer && !verifiedBroker {
				writeError(w, http.StatusForbidden, "packaged UI origin requires an authenticated package transport")
				return
			}
		}
		if r.Method != http.MethodGet {
			if !allowedOrigins[r.Header.Get("Origin")] {
				writeError(w, http.StatusForbidden, "request origin is not allowed")
				return
			}
			if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				writeError(w, http.StatusForbidden, "cross-site writes are not allowed")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func matchesEntityTag(header, entityTag string) bool {
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" || strings.TrimPrefix(candidate, "W/") == entityTag {
			return true
		}
	}
	return false
}

func validLocalAddress(address string) bool {
	host, port, err := net.SplitHostPort(address)
	return err == nil && host == "127.0.0.1" && validLocalPort(port)
}

func validLocalOrigin(origin string) bool {
	if origin == packagedUIOrigin {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	port := parsed.Port()
	return validLocalPort(port) && origin == "http://127.0.0.1:"+port
}

func validLocalPort(value string) bool {
	port, err := strconv.Atoi(value)
	return err == nil && port > 0 && port <= 65535 && strconv.Itoa(port) == value
}

func decodeStrictJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "content type must be application/json")
		return false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, "JSON body is invalid or too large")
		return false
	}
	if err := strictjson.Decode(data, dst); err != nil {
		writeError(w, http.StatusBadRequest, "JSON body is invalid or does not match the expected shape")
		return false
	}
	return true
}

func isTextContentType(value string) bool {
	mediaType, _, err := mime.ParseMediaType(value)
	return err == nil && (mediaType == "text/plain" || mediaType == "text/markdown")
}

func decodeOptionalHeader(value string) string {
	decoded, err := url.PathUnescape(value)
	if err != nil {
		return "\x00"
	}
	return decoded
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, evidence.ErrNotFound):
		writeError(w, http.StatusNotFound, "evidence item not found")
	case errors.Is(err, evidence.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "source exceeds the 1 MiB limit")
	case errors.Is(err, evidence.ErrScope):
		writeError(w, http.StatusConflict, "source and assertion agreement ids must match")
	case errors.Is(err, evidence.ErrLineageConflict):
		writeError(w, http.StatusConflict, "source predecessor would create a cycle")
	case errors.Is(err, evidence.ErrLineageLimit):
		writeError(w, http.StatusConflict, "session source-lineage history limit reached")
	case errors.Is(err, evidence.ErrReviewHoldConflict):
		writeError(w, http.StatusConflict, "this assertion already has a hold for a different changed snapshot pair; release it before creating another")
	case errors.Is(err, evidence.ErrReviewHoldLimit):
		writeError(w, http.StatusConflict, "session assertion-review history limit reached")
	case errors.Is(err, evidence.ErrAssertionVersionConflict):
		writeError(w, http.StatusConflict, "assertion version does not match the current assertion")
	case errors.Is(err, evidence.ErrAssertionRetractionPrecondition):
		writeError(w, http.StatusConflict, "assertion or source digest changed since review")
	case errors.Is(err, evidence.ErrAssertionRetractionLimit):
		writeError(w, http.StatusConflict, "session assertion retraction limit reached")
	case errors.Is(err, evidence.ErrAssertionResolutionConflict):
		writeError(w, http.StatusConflict, "the conflict or prior owner choice changed; reconstruct the current date-specific view and review every claim again")
	case errors.Is(err, evidence.ErrAssertionResolutionLimit):
		writeError(w, http.StatusConflict, "session assertion-resolution history limit reached")
	case errors.Is(err, evidence.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "could not record evidence")
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeModelError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": message, "error_code": code})
}
