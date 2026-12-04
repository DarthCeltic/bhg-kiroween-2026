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
	"reflect"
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
	watchregistry "github.com/DarthCeltic/brain-housing-group/internal/watch"
)

const maxJSONBody = 32 << 10

// PackagedUIOrigin is the exact WebView2 origin used by the installed app.
// WebAuthn accepts HTTP localhost as a secure origin without relying on a
// machine trust-store entry; the app still forwards API traffic only through
// its verified broker pipe.
const PackagedUIOrigin = "http://localhost:8787"

const packagedUIOrigin = PackagedUIOrigin

// WorkbenchAPIContractVersion identifies the current local Workbench API shape.
const WorkbenchAPIContractVersion = 38
const workbenchAPIContractVersion = WorkbenchAPIContractVersion

type portableRecoveryStatusReader interface {
	Status(context.Context) (privatepersonal.Status, error)
}

type Handler struct {
	modelProposalQualification             localSourceProposalQualificationVerifier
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
	continuity                             agentcontext.ContinuitySessionRepository
	continuityRepository                   agentcontext.ContinuityRepository
	acceptedPlanRepositoryFactory          AcceptedPlanRepositoryFactory
	lifePulsePreferencesRepositoryFactory  LifePulsePreferencesRepositoryFactory
	householdPlanRepositoryFactory         HouseholdPlanRepositoryFactory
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
	portableRecoveryStatusStore            portableRecoveryStatusReader
	portableRecoveryOwner                  privatepersonal.PortableRecoveryOwner
	fullForgetWorkflow                     ContinuityFullForgetWorkflow
	fullForgetPendingMu                    sync.Mutex
	fullForgetPending                      map[string]*fullForgetPendingRecord
	portablePendingExportMu                sync.Mutex
	portablePendingExports                 map[string]*portablePendingExportRecord
	portablePendingRestoreMu               sync.Mutex
	portablePendingRestores                map[string]*portablePendingRestoreRecord
	portableDeliveryProofMu                sync.Mutex
	portableDeliveryProofs                 map[string]*portableDeliveryProofRecord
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
	watchSessionRegistry                   *watchregistry.SessionRegistry
	watchOutbox                            *WatchOutboxConsumer
	catalystInventory                      execution.CatalystCenterInventoryReader
	nwsHourlyForecast                      execution.NWSHourlyForecastReader
	nwsLocationHourlyForecast              execution.NWSLocationHourlyForecastReader
	nwsActiveAlerts                        execution.NWSActiveAlertsReader
	nycTrafficSpeed                        execution.NYCTrafficSpeedReader
	lifePulseNews                          execution.LifePulseNewsReader
	lifePulseLegislation                   execution.LifePulseLegislationReader
	lifePulseSports                        execution.LifePulseSportsReader
	lifePulseEvents                        execution.LifePulseEventsReader
	lifePulseReleases                      execution.LifePulseReleasesReader
	plaidSandboxOwnerFlow                  *execution.PlaidSandboxOwnerFlow
	plaidSandboxCredentialSlot             *execution.PlaidSandboxCredentialSlot
	wakeAnalysisGrantMu                    sync.Mutex
	wakeAnalysisCancelMu                   sync.Mutex
	wakeAnalysisCancels                    map[string]context.CancelFunc
	paypal                                 PayPalScopeChecker
	paypalIdentity                         PayPalIdentityLinker
	paypalCredentialSlot                   PayPalSandboxCredentialSlotWorkflow
	paypalQualification                    PayPalSandboxQualificationService
	paypalOperationProof                   PayPalOperationProofService
	gmail                                  GmailService
	gmailSessions                          GmailOwnerSessionResolver
	gmailUnavailableMessage                string
	googleCalendar                         GoogleCalendarService
	googleCalendarSessions                 GoogleCalendarOwnerSessionResolver
	googleCalendarUnavailableMessage       string
	googleCalendarReadiness                *GoogleCalendarReadiness
	planningSessionHandoffMu               sync.Mutex
	planningSessionHandoffs                map[string]planningSessionHandoffRecord
	passportStore                          PassportPersonalStore
	passportOwnerID                        string
	uiReturnURL                            string
	serviceStartedAt                       time.Time
	activity                               ExecutionActivityReader
	receipts                               ExecutionReceiptVerifier
	evaluations                            *modelqual.JobManager
	modelOracleAdoptionVerifier            modelOracleAdoptionVerifier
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

type PayPalIdentityOwnerSessionBinder interface {
	BeginForOwnerSession(context.Context, string) (execution.PayPalSandboxIdentityLinkStart, error)
	PendingOwnerSessionID(string) (string, bool)
}

type PayPalIdentitySystemBrowserFlowVerifier interface {
	ValidatePendingSystemBrowserFlow(context.Context, string, string) (string, bool)
}

type PayPalDraftApprovalWorkflow interface {
	SyntheticPayPalDraftApprovalAction(context.Context, string) (authority.OwnerAction, error)
	ApproveSyntheticPayPalDraft(context.Context, string, authority.VerifiedOwnerAction) (execution.PayPalDraftApprovalReceipt, error)
}

type PayPalDraftCreateWorkflow interface {
	ApproveAndCreateSyntheticPayPalDraft(context.Context, string, authority.VerifiedOwnerAction) (execution.PayPalDraftCreateReceipt, error)
}

type PayPalDraftCapabilityManager interface {
	CurrentDraftCapability(context.Context) (execution.PayPalDraftCapabilityStatus, error)
	GrantDraftCapability(context.Context, bool) (execution.PayPalDraftCapabilityStatus, error)
	RevokeDraftCapability(context.Context, string, bool) (execution.PayPalDraftCapabilityStatus, error)
}

type PayPalDraftCapabilityGateEvaluator interface {
	ApplyCurrentDraftCapabilityGate(context.Context, time.Time, *execution.DispatchGate) bool
}

type PayPalDraftReconciler interface {
	ReconcileUnknownPayPalDraft(context.Context, string) (execution.PayPalDraftReconciliationStatus, error)
}

type PayPalDashboardReviewWorkflow interface {
	PreparePayPalDashboardSellerAppReviewAction(context.Context, string, execution.FreshnessPolicy) (authority.OwnerAction, error)
	RecordPayPalDashboardSellerAppReview(context.Context, string, authority.OwnerAction, authority.VerifiedOwnerAction, execution.FreshnessPolicy) (execution.PayPalDashboardSellerAppReviewReceipt, error)
}

type PayPalExactInvoiceReadWorkflow interface {
	PreparePayPalExactInvoiceReadAction(context.Context, string, execution.FreshnessPolicy) (authority.OwnerAction, error)
	PreparePayPalExactInvoiceReadActionForReceipt(context.Context, string, string, execution.FreshnessPolicy) (authority.OwnerAction, error)
	ReadExactPayPalSandboxInvoice(context.Context, string, authority.OwnerAction, authority.VerifiedOwnerAction, execution.FreshnessPolicy) (execution.PayPalExactInvoiceReadReceipt, error)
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

// ExecutionSyntheticEvidenceReader exposes exact persisted synthetic source
// passages for owner-reviewed accepted-plan citations.
type ExecutionSyntheticEvidenceReader interface {
	LoadSyntheticSessionEvidence(context.Context) ([]execution.SyntheticSessionEvidenceSnapshot, error)
}

// localSourceProposalQualificationVerifier answers whether one exact local
// model identity has a service-owned qualification decision. Model inventory
// metadata and exploratory evaluation reports are not qualification evidence.
type localSourceProposalQualificationVerifier interface {
	VerifyQualifiedModel(context.Context, string, string) (bool, error)
}

type localModelProposalQualificationStatus string

const (
	localModelProposalQualificationUnavailable localModelProposalQualificationStatus = "unavailable"
	localModelProposalQualificationUnqualified localModelProposalQualificationStatus = "unqualified"
	localModelProposalQualificationQualified   localModelProposalQualificationStatus = "qualified"
)

type localModelCatalogEntry struct {
	learning.Model
	ProposalQualificationStatus localModelProposalQualificationStatus `json:"proposal_qualification_status"`
}

type localModelCatalogResponse struct {
	Runtime          string                             `json:"runtime"`
	Available        bool                               `json:"available"`
	ScannedAt        time.Time                          `json:"scanned_at"`
	Models           []localModelCatalogEntry           `json:"models"`
	OnboardingStates []learning.ProviderOnboardingState `json:"onboarding_states"`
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

type ExecutionExactActionApprovalByIDReadinessReader interface {
	ReadExactActionApprovalReadinessByID(context.Context, string) (execution.ExactActionApprovalReadiness, error)
}

// ExecutionAssertionRetractionInvalidator records an exact retraction intent
// in the durable ledger and invalidates approvals that cite that assertion
// version before the process-session Evidence store applies the retraction.
type ExecutionAssertionRetractionInvalidator interface {
	RecordSyntheticAssertionRetractionIntent(context.Context, execution.SyntheticAssertionRetractionIntent) (execution.SyntheticAssertionRetractionResult, error)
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
	Draft                    invoiceDraftPreviewRequest `json:"draft"`
	ExpectedPayloadSHA256    string                     `json:"expected_payload_sha256"`
	ExpectedAccountReference string                     `json:"expected_account_reference"`
	ExpectedEvidenceSHA256   string                     `json:"expected_evidence_sha256"`
	SyntheticOnlyConfirmed   bool                       `json:"synthetic_only_confirmed"`
}

type draftPreviewEvidence struct {
	AssertionID string `json:"assertion_id"`
	Version     int    `json:"version"`
	ProjectID   string `json:"project_id,omitempty"`
	AgreementID string `json:"agreement_id,omitempty"`
	Predicate   string `json:"predicate"`
	Value       string `json:"value"`
	ValidFrom   string `json:"valid_from"`
	ValidUntil  string `json:"valid_until"`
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
	EvidenceSHA256       string                       `json:"evidence_sha256"`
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

// PayPalDraftPreviewManager binds a transient preview to the currently linked
// Sandbox account and local invoice-draft capability. Implementations must not
// contact PayPal while producing the preview.
type PayPalDraftPreviewManager interface {
	PreviewSyntheticPayPalDraft(context.Context, execution.PayPalDraftPreviewInput) (execution.PayPalDraftPreview, error)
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
	return newHandlerWithIdentityAndQualificationAndOwnerActionAuthorizerAndOwnerVerificationAndModelQualification(
		evidenceStore, wakeCoordinator, grantStore, modelProvider, paypalScopes, activity, paypalIdentity,
		paypalQualification, scrollResearch, coreAddress, authorizer, ownerVerification, nil, uiOrigins...,
	)
}

func newHandlerWithIdentityAndQualificationAndOwnerActionAuthorizerAndOwnerVerificationAndModelQualification(evidenceStore *evidence.Store, wakeCoordinator *agentcontext.WakeCoordinator, grantStore *authority.LocalModelGrantStore, modelProvider learning.LocalModelProvider, paypalScopes PayPalScopeChecker, activity ExecutionActivityReader, paypalIdentity PayPalIdentityLinker, paypalQualification PayPalSandboxQualificationService, scrollResearch *scrollresearch.Connector, coreAddress string, authorizer sensitiveOwnerActionAuthorizer, ownerVerification *ownerauth.Manager, modelQualification localSourceProposalQualificationVerifier, uiOrigins ...string) http.Handler {
	var ownerWorkflow ownerVerificationWorkflow
	if ownerVerification != nil {
		ownerWorkflow = ownerVerification
	}
	var ownerSessions ownerSessionWorkflow
	if workflow, ok := ownerWorkflow.(ownerSessionWorkflow); ok {
		ownerSessions = workflow
	}
	nwsForecast := execution.NewNWSHourlyForecastReadService()
	h := &Handler{modelProposalQualification: modelQualification, evidence: evidenceStore, wakes: wakeCoordinator, continuity: agentcontext.NewContinuityStore(), familySharing: agentcontext.NewFamilySharingStore(), grants: grantStore, mcpAccess: authority.NewMCPAccessStore(), mcpResearchProposals: authority.NewMCPResearchProposalStore(), ownerActionAuthorizer: authorizer, ownerVerification: ownerWorkflow, ownerSessions: ownerSessions, models: modelProvider, paypal: paypalScopes, paypalIdentity: paypalIdentity, paypalQualification: paypalQualification, uiReturnURL: "http://" + coreAddress + "/commitments/?view=workbench", serviceStartedAt: time.Now().UTC(), planningSessionHandoffs: make(map[string]planningSessionHandoffRecord), activity: activity, scrollResearch: scrollResearch, nwsHourlyForecast: nwsForecast, nwsLocationHourlyForecast: nwsForecast, nwsActiveAlerts: execution.NewNWSActiveAlertsReadService(), nycTrafficSpeed: execution.NewNYCTrafficSpeedReadService(), lifePulseNews: execution.NewGDELTLifePulseNewsReader(), lifePulseLegislation: execution.NewConfiguredCongressGovLifePulseLegislationReader(), lifePulseSports: execution.NewConfiguredSportsDataIOLifePulseSportsReader(), lifePulseEvents: execution.NewConfiguredTicketmasterLifePulseEventsReader(), lifePulseReleases: execution.NewConfiguredTMDBLifePulseReleasesReader()}
	if operationProof, ok := paypalQualification.(PayPalOperationProofService); ok {
		h.paypalOperationProof = operationProof
	}
	if modelOracleStore, ok := ownerWorkflow.(modelOracleAdoptionVerifier); ok {
		h.modelOracleAdoptionVerifier = modelOracleStore
	}
	if modelQualification == nil {
		if qualificationStore, ok := ownerWorkflow.(modelQualificationRecordReader); ok {
			h.modelProposalQualification = serviceModelProposalQualificationVerifier{store: qualificationStore}
		}
	}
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
	repository, err := h.sessionContinuityRepository()
	if err != nil {
		writeContinuityUnavailable(w)
		return
	}
	items, revision, err := repository.Snapshot()
	if err != nil {
		writeContinuityUnavailable(w)
		return
	}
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
		SourceSessionID: repository.SessionID(),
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
	repository, err := h.sessionContinuityRepository()
	if err != nil {
		writeContinuityUnavailable(w)
		return
	}
	items, revision, err := repository.Snapshot()
	if err != nil {
		writeContinuityUnavailable(w)
		return
	}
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
			if preview, current := currentMCPContinuityItem(items, repository.SessionID(), revision, request); current {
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
		repository, repositoryErr := h.sessionContinuityRepository()
		if repositoryErr != nil {
			writeContinuityUnavailable(w)
			return
		}
		items, revision, snapshotErr := repository.Snapshot()
		if snapshotErr != nil {
			writeContinuityUnavailable(w)
			return
		}
		if _, current := currentMCPContinuityItem(items, repository.SessionID(), revision, found); !current {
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
	repository, repositoryErr := h.sessionContinuityRepository()
	if repositoryErr != nil {
		writeContinuityUnavailable(w)
		return
	}
	var preview mcpContinuityItem
	var consumed authority.MCPAccessRequest
	err := repository.WithItemSnapshot(request.ItemID, func(item agentcontext.ContinuityItem, sessionID string, revision uint64) error {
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
		isMCPDecisionError := errors.Is(err, authority.ErrMCPAccessMissing) ||
			errors.Is(err, authority.ErrMCPAccessExpired) || errors.Is(err, authority.ErrMCPAccessState)
		if !isMCPDecisionError {
			writeContinuityUnavailable(w)
			return
		}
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
	repository, repositoryErr := h.sessionContinuityRepository()
	if repositoryErr != nil {
		writeContinuityUnavailable(w)
		return
	}
	if len(r.Header.Values("If-Match")) > 0 {
		expectedSessionID, expectedRevision, ok := continuityMutationPrecondition(w, r)
		if !ok {
			return
		}
		item, nextRevision, err := repository.CreateBound(request, expectedSessionID, expectedRevision)
		if err != nil {
			writeContinuityRepositoryError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("ETag", continuityItemsETag(expectedSessionID, nextRevision))
		writeJSON(w, http.StatusCreated, item)
		return
	}
	item, err := repository.Create(request)
	if errors.Is(err, agentcontext.ErrContinuityInvalid) {
		writeError(w, http.StatusBadRequest, "continuity item kind, title, or body is invalid")
		return
	}
	if errors.Is(err, agentcontext.ErrContinuityLimit) {
		writeError(w, http.StatusInsufficientStorage, "the in-memory Continuity session is full; remove items or older context before adding more")
		return
	}
	if err != nil {
		writeContinuityUnavailable(w)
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
	repository, repositoryErr := h.sessionContinuityRepository()
	if repositoryErr != nil {
		writeContinuityUnavailable(w)
		return
	}
	item, err := repository.Revise(r.PathValue("itemID"), request)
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
		writeContinuityUnavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *Handler) deleteContinuityItem(w http.ResponseWriter, r *http.Request) {
	if h.continuityRepository != nil {
		writeError(w, http.StatusConflict, "use the exact-version Continuity forget action for a repository-backed item")
		return
	}
	repository, repositoryErr := h.sessionContinuityRepository()
	if repositoryErr != nil {
		writeContinuityUnavailable(w)
		return
	}
	if err := repository.Delete(r.PathValue("itemID")); err != nil {
		if errors.Is(err, agentcontext.ErrContinuityNotFound) {
			writeError(w, http.StatusNotFound, "continuity item not found")
			return
		}
		writeContinuityUnavailable(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) clearContinuityItems(w http.ResponseWriter, _ *http.Request) {
	if h.continuityRepository != nil {
		writeError(w, http.StatusConflict, "bulk removal is unavailable for a repository-backed Continuity store")
		return
	}
	repository, repositoryErr := h.sessionContinuityRepository()
	if repositoryErr != nil {
		writeContinuityUnavailable(w)
		return
	}
	removed, err := repository.Clear()
	if err != nil {
		writeContinuityUnavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, continuityClearResponse{Removed: removed})
}

func (h *Handler) sessionContinuityRepository() (agentcontext.ContinuitySessionRepository, error) {
	if h == nil || isNilContinuitySessionRepository(h.continuity) {
		return nil, agentcontext.ErrContinuityUnavailable
	}
	// A configured candidate must never expose a second, process-only source
	// through the MCP read and approval paths.
	if h.continuityRepository != nil {
		return nil, agentcontext.ErrContinuityUnavailable
	}
	status := h.continuity.Status()
	if status.Persistence != agentcontext.ContinuityPersistenceSessionOnly || status.Durable ||
		h.continuity.SessionID() == "" {
		return nil, agentcontext.ErrContinuityUnavailable
	}
	return h.continuity, nil
}

func isNilContinuitySessionRepository(repository agentcontext.ContinuitySessionRepository) bool {
	if repository == nil {
		return true
	}
	value := reflect.ValueOf(repository)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

func writeContinuityUnavailable(w http.ResponseWriter) {
	writeError(w, http.StatusServiceUnavailable, "Continuity storage is unavailable; no change or readback was confirmed")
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
	repository, err := h.sessionContinuityRepository()
	if err != nil {
		return nil, "", 0, err
	}
	items, revision, err := repository.Snapshot()
	if err != nil {
		return nil, "", 0, err
	}
	return items, repository.SessionID(), revision, nil
}

func (h *Handler) dispatchReadiness(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.currentDispatchReadiness(r))
}

func (h *Handler) currentDispatchReadiness(r *http.Request) execution.DispatchReadiness {
	if readiness, ok := syntheticDispatchReadinessForTest(h); ok {
		return readiness
	}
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
		return readiness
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
		evaluator, evaluatorAvailable := h.paypalIdentity.(PayPalDraftCapabilityGateEvaluator)
		if !evaluatorAvailable {
			userCapabilityGate.Reason = "The trusted execution-plane evaluator is not connected; local capability status alone cannot qualify this gate."
			setDispatchGateNextAction(userCapabilityGate, "engineering", "Connect and verify the execution-plane local-capability evaluator before relying on this gate.", "", "")
		} else if evaluator.ApplyCurrentDraftCapabilityGate(r.Context(), time.Now().UTC(), userCapabilityGate) {
			setDispatchGateNextAction(userCapabilityGate, "owner", "Revoke this local BHG capability if you no longer want the app to prepare invoice drafts for this Sandbox account.", "paypal-draft-capability-title", "Review BHG capability")
		} else {
			capability, err := capabilityManager.CurrentDraftCapability(r.Context())
			switch {
			case err != nil:
				setDispatchGateNextAction(userCapabilityGate, "engineering", "Review the execution-ledger and linked-account readback; the capability gate remains closed.", "", "")
			case !capability.Configured:
				setDispatchGateNextAction(userCapabilityGate, "owner", "Configure the Sandbox app, then complete the connected-account identity check before granting BHG a local capability.", "paypal-identity-title", "Open account identity setup")
			case !capability.LinkedAccount:
				setDispatchGateNextAction(userCapabilityGate, "owner", "Complete the consented Sandbox account identity check for the account you intend BHG to manage.", "paypal-identity-title", "Open account identity check")
			case !capability.Active:
				setDispatchGateNextAction(userCapabilityGate, "owner", "Review and grant BHG the local invoice.draft.create capability for this Sandbox account.", "paypal-draft-capability-title", "Review BHG capability")
			default:
				setDispatchGateNextAction(userCapabilityGate, "engineering", "Inspect the execution-plane capability evaluation and current account readback; the gate remains closed.", "", "")
			}
		}
	}
	return readiness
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
	response := localModelCatalogResponse{
		Runtime:          catalog.Runtime,
		Available:        catalog.Available,
		ScannedAt:        catalog.ScannedAt,
		Models:           make([]localModelCatalogEntry, 0, len(catalog.Models)),
		OnboardingStates: make([]learning.ProviderOnboardingState, 0, len(catalog.Models)+2),
	}
	catalogModels := catalog.Models
	if !catalog.Available {
		catalogModels = []learning.Model{}
		response.OnboardingStates = append(response.OnboardingStates, learning.ProviderOnboardingState{
			ProviderID: "ollama", RouteKind: learning.ProviderRouteLocal, State: learning.ModelOnboardingOffline,
			ReasonCode: learning.ModelOnboardingReasonRouteOffline,
		})
	} else if len(catalogModels) == 0 {
		response.OnboardingStates = append(response.OnboardingStates, learning.ProviderOnboardingState{
			ProviderID: "ollama", RouteKind: learning.ProviderRouteLocal, State: learning.ModelOnboardingNoModel,
		})
	}
	for _, model := range catalogModels {
		status := localModelProposalQualificationUnavailable
		if h.modelProposalQualification != nil {
			qualified, qualificationErr := h.modelProposalQualification.VerifyQualifiedModel(r.Context(), model.Name, model.Digest)
			if errors.Is(qualificationErr, context.Canceled) && r.Context().Err() != nil {
				return
			}
			if qualificationErr == nil {
				status = localModelProposalQualificationUnqualified
				if qualified {
					status = localModelProposalQualificationQualified
				}
			}
		}
		response.Models = append(response.Models, localModelCatalogEntry{
			Model:                       model,
			ProposalQualificationStatus: status,
		})
		onboardingState := learning.ModelOnboardingInstalledUnqualified
		reasonCode := learning.ModelOnboardingReasonModelUnqualified
		if status == localModelProposalQualificationQualified {
			onboardingState = learning.ModelOnboardingQualifiedInstalledModel
			reasonCode = learning.ModelOnboardingReasonNone
		}
		response.OnboardingStates = append(response.OnboardingStates, learning.ProviderOnboardingState{
			ProviderID: "ollama", RouteKind: learning.ProviderRouteLocal, State: onboardingState,
			ModelName: model.Name, ModelDigest: model.Digest, ReasonCode: reasonCode,
		})
	}
	response.OnboardingStates = append(response.OnboardingStates, learning.ProviderOnboardingState{
		ProviderID: "hosted", RouteKind: learning.ProviderRouteHosted, State: learning.ModelOnboardingProviderMissing,
		ReasonCode: learning.ModelOnboardingReasonAdapterMissing,
	})
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) modelEvaluationPolicy(w http.ResponseWriter, _ *http.Request) {
	policy, err := modelqual.CurrentEvaluationPolicy()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the fixed synthetic evaluation policy could not be loaded")
		return
	}
	writeJSON(w, http.StatusOK, policy)
}

func (h *Handler) modelOracleAdoptionStatus(w http.ResponseWriter, r *http.Request) {
	if h.modelOracleAdoptionVerifier == nil {
		writeError(w, http.StatusServiceUnavailable, "protected oracle adoption state is unavailable; evaluation remains disabled")
		return
	}
	policy, err := modelqual.CurrentEvaluationPolicy()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the fixed synthetic evaluation policy could not be loaded")
		return
	}
	receipt, found, err := h.modelOracleAdoptionVerifier.ReadModelOracleAdoption(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "protected oracle adoption state could not be read; evaluation remains disabled")
		return
	}
	status := modelOracleAdoptionReceipt{
		State: "unadopted", CorpusVersion: policy.Dataset.Version, CorpusSHA256: policy.Dataset.SHA256, OracleSHA256: policy.OracleSHA256,
		ReviewedCases: 0, AcceptancePolicy: policy.AcceptancePolicy,
	}
	if found && (receipt.State == "adopted" || receipt.State == "rejected" || receipt.State == "revoked") && receipt.OwnerVerified &&
		receipt.CorpusVersion == policy.Dataset.Version && receipt.CorpusSHA256 == policy.Dataset.SHA256 && receipt.OracleSHA256 == policy.OracleSHA256 &&
		receipt.AcceptancePolicy == policy.AcceptancePolicy && receipt.ReviewedCases == policy.Dataset.TotalCases && validModelOracleReceiptID(receipt.ReceiptID) &&
		validPreflightDigest(receipt.OwnerSessionSHA256) && validPreflightDigest(receipt.ReceiptSHA256) {
		status = receipt
	}
	writeJSON(w, http.StatusOK, status)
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
	var request modelEvaluationRunStartRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	policy, err := modelqual.CurrentEvaluationPolicy()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the fixed synthetic evaluation policy could not be loaded")
		return
	}
	evaluationRequest, err := request.evaluationRequest(policy)
	if errors.Is(err, errPinnedModelCandidateMismatch) {
		writeError(w, http.StatusConflict, "only the locally pinned Qwen manifest may enter model qualification; no model inference started")
		return
	}
	if err != nil || h.modelOracleAdoptionVerifier == nil {
		writeError(w, http.StatusConflict, "a verified owner adoption receipt for this exact oracle packet is required; no model inference started")
		return
	}
	if err := h.modelOracleAdoptionVerifier.VerifyModelOracleAdoption(r.Context(), modelEvaluationRunAdmission{Plan: request.Plan, Adoption: request.Adoption}); err != nil {
		writeError(w, http.StatusConflict, "the exact model-oracle adoption receipt could not be verified; no model inference started")
		return
	}
	job, err := h.evaluations.Start(r.Context(), evaluationRequest)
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
	case errors.Is(err, modelqual.ErrEvaluationCandidateMismatch):
		writeError(w, http.StatusConflict, "the evaluation request no longer matches the pinned Qwen manifest and catalog size; no model inference started")
		return
	case errors.Is(err, modelqual.ErrEvaluationModelSizeChanged):
		writeError(w, http.StatusConflict, "the installed model size no longer matches the pinned Qwen manifest; no model inference started")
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

func (h *Handler) requireQualifiedLocalSourceProposalModel(w http.ResponseWriter, r *http.Request, model learning.Model) bool {
	if h.modelProposalQualification == nil {
		writeModelError(w, http.StatusServiceUnavailable, "model_qualification_unavailable", "no service-owned exact-model qualification record is available; source proposal grants and inference remain disabled")
		return false
	}
	qualified, err := h.modelProposalQualification.VerifyQualifiedModel(r.Context(), model.Name, model.Digest)
	if err != nil {
		writeModelError(w, http.StatusServiceUnavailable, "model_qualification_unavailable", "the exact model qualification state could not be read; source proposal grants and inference remain disabled")
		return false
	}
	if !qualified {
		writeModelError(w, http.StatusConflict, "model_unqualified", "the selected model digest is not qualified for source proposal inference")
		return false
	}
	return true
}

func (h *Handler) grantModel(w http.ResponseWriter, r *http.Request) {
	var request grantModelRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if h.grants == nil || h.models == nil {
		writeModelError(w, http.StatusServiceUnavailable, "permission_unavailable", "the local source/model permission or runtime is unavailable")
		return
	}
	detail, err := h.evidence.Detail(request.SourceID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	destination, available := currentLocalModelDestination(h.models)
	if !available || destination != learning.OllamaBaseURL {
		writeModelError(w, http.StatusConflict, "destination_unavailable", "the fixed loopback local-model destination is unavailable; no grant was created")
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
	if !h.requireQualifiedLocalSourceProposalModel(w, r, model) {
		return
	}
	confirmedDestination, available := currentLocalModelDestination(h.models)
	if !available || confirmedDestination != destination || confirmedDestination != learning.OllamaBaseURL {
		writeModelError(w, http.StatusConflict, "destination_changed", "the local inference destination changed while granting; review the exact source and model again")
		return
	}
	grant, err := h.grants.GrantForPurposeAtDestination(
		detail.Source.ID, detail.Source.SHA256, model.Name, model.Digest,
		authority.LocalModelPurpose, destination,
	)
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
	if h.grants == nil || h.models == nil {
		writeModelError(w, http.StatusServiceUnavailable, "permission_unavailable", "the exact local source/model permission or runtime is unavailable")
		return
	}
	grant, ok := h.grants.Active(request.GrantID)
	if !ok || grant.Purpose != authority.LocalModelPurpose {
		writeModelError(w, http.StatusForbidden, "grant_inactive", "an active source-specific local model grant is required")
		return
	}
	if !h.checkSourceProposalDestination(w, grant) {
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
	if !h.checkSourceProposalDestination(w, grant) {
		return
	}
	model, ok := findModel(catalog, grant.ModelName, grant.ModelDigest)
	if !ok {
		writeModelError(w, http.StatusConflict, "model_unavailable", "granted model is unavailable or has changed")
		return
	}
	if !h.requireQualifiedLocalSourceProposalModel(w, r, model) {
		return
	}
	currentGrant, active := h.grants.Active(request.GrantID)
	if !active || !sameSourceProposalGrant(currentGrant, grant) {
		writeModelError(w, http.StatusForbidden, "grant_revoked", "local model grant is no longer active for this request")
		return
	}
	proposalRequest, err := sourceProposalRequestForGrant(detail, model, currentGrant)
	if err != nil {
		if errors.Is(err, learning.ErrSourceTooLarge) {
			writeModelError(w, http.StatusRequestEntityTooLarge, "source_too_large", "selected source exceeds the 6 KiB local analysis limit")
			return
		}
		writeModelError(w, http.StatusConflict, "source_changed", "the exact source, model, route, or purpose did not match the active grant")
		return
	}
	if r.Context().Err() != nil {
		return
	}
	if err := h.grants.ConsumeActive(currentGrant); err != nil {
		writeModelError(w, http.StatusForbidden, "grant_inactive", "the exact local model grant expired or was consumed before inference")
		return
	}
	batch, err := h.models.Propose(r.Context(), learning.ProposalInput{
		Model:        model,
		Source:       []byte(detail.Text),
		SourceID:     detail.Source.ID,
		SourceSHA256: detail.Source.SHA256,
		Route:        proposalRequest.Route,
		Purpose:      proposalRequest.Purpose,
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
	if r.Context().Err() != nil {
		return
	}
	latestDetail, err := h.evidence.Detail(currentGrant.SourceID)
	if err != nil || latestDetail.Source.ID != detail.Source.ID || latestDetail.Source.SHA256 != detail.Source.SHA256 || latestDetail.Text != detail.Text {
		writeModelError(w, http.StatusConflict, "source_changed", "the exact granted source could not be revalidated after local analysis; the proposal was discarded")
		return
	}
	latestCatalog, err := h.models.Scan(r.Context())
	if err != nil || !latestCatalog.Available {
		writeModelError(w, http.StatusServiceUnavailable, "model_unavailable", "the exact local model could not be revalidated after analysis; the proposal was discarded")
		return
	}
	latestModel, found := findModel(latestCatalog, currentGrant.ModelName, currentGrant.ModelDigest)
	if !found {
		writeModelError(w, http.StatusConflict, "model_unavailable", "the granted local model is no longer installed with the exact digest; the proposal was discarded")
		return
	}
	if !h.requireQualifiedLocalSourceProposalModel(w, r, latestModel) {
		return
	}
	if !h.checkSourceProposalDestination(w, currentGrant) {
		return
	}
	latestGrant, _ := h.grants.Active(request.GrantID)
	if latestGrant.Status != "consumed" || latestGrant.RevokedAt != nil || latestGrant.ConsumedAt == nil ||
		!latestGrant.ConsumedAt.Before(latestGrant.ExpiresAt) ||
		!latestGrant.GrantedAt.Equal(currentGrant.GrantedAt) || !latestGrant.ExpiresAt.Equal(currentGrant.ExpiresAt) ||
		!sameSourceProposalGrant(latestGrant, currentGrant) {
		writeModelError(w, http.StatusForbidden, "grant_inactive", "the exact local source/model permission expired, was revoked, or changed during inference; the proposal was discarded")
		return
	}
	var sourceValidator learning.SourceValidator = learning.ExactSourceValidator{}
	validatedCandidates := make([]learning.Proposal, 0, len(batch.Candidates))
	for _, candidate := range batch.Candidates {
		validated, validationErr := sourceValidator.Validate(proposalRequest, learning.ProposalCandidate{
			Predicate: candidate.Predicate,
			Value:     candidate.Value,
			Quote:     candidate.Quote,
		})
		if validationErr != nil {
			batch.Rejected++
			continue
		}
		validatedCandidates = append(validatedCandidates, validated)
	}
	batch.Candidates = validatedCandidates
	batch.ModelName = latestModel.Name
	err = h.grants.CommitConsumed(currentGrant, func() error {
		writeJSON(w, http.StatusOK, batch)
		return nil
	})
	if errors.Is(err, authority.ErrGrantInactive) || errors.Is(err, authority.ErrGrantNotFound) {
		writeModelError(w, http.StatusForbidden, "grant_inactive", "the exact local source/model permission expired, was revoked, or changed before the proposal could be returned")
		return
	}
	if err != nil {
		writeModelError(w, http.StatusInternalServerError, "proposal_retention_failed", "the local proposal could not be returned under its exact grant")
	}
}

func sourceProposalRequestForGrant(detail evidence.SourceDetail, model learning.Model, grant authority.LocalModelGrant) (learning.ProposalRequest, error) {
	capsule, err := learning.NewSourceCapsule(detail.Source.ID, detail.Source.ContentType, detail.Source.SHA256, []byte(detail.Text))
	if err != nil {
		return learning.ProposalRequest{}, err
	}
	route := learning.ProviderRoute{
		ProviderID:  "ollama",
		Kind:        learning.ProviderRouteLocal,
		Destination: grant.Destination,
	}
	binding := learning.ProposalGrantBinding{
		SourceID:     grant.SourceID,
		SourceSHA256: grant.SourceSHA256,
		ProviderID:   route.ProviderID,
		RouteKind:    route.Kind,
		Destination:  grant.Destination,
		ModelName:    grant.ModelName,
		ModelDigest:  grant.ModelDigest,
		Purpose:      grant.Purpose,
	}
	request := learning.ProposalRequest{
		Source:  capsule,
		Model:   model,
		Route:   route,
		Purpose: grant.Purpose,
		Grant:   binding,
	}
	if err := request.Validate(); err != nil {
		return learning.ProposalRequest{}, err
	}
	return request, nil
}

func (h *Handler) checkSourceProposalDestination(w http.ResponseWriter, grant authority.LocalModelGrant) bool {
	destination, available := currentLocalModelDestination(h.models)
	if available && destination == learning.OllamaBaseURL && destination == grant.Destination {
		return true
	}
	if h.grants != nil {
		_, _ = h.grants.Revoke(grant.ID)
	}
	writeModelError(w, http.StatusConflict, "destination_changed", "the approved local inference destination changed; the grant was revoked before proposal return")
	return false
}

func sameSourceProposalGrant(current, expected authority.LocalModelGrant) bool {
	return current.ID == expected.ID && current.SourceID == expected.SourceID &&
		strings.EqualFold(current.SourceSHA256, expected.SourceSHA256) && current.ModelName == expected.ModelName &&
		strings.EqualFold(current.ModelDigest, expected.ModelDigest) && current.Destination == expected.Destination &&
		current.Purpose == expected.Purpose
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
	evidenceSHA256, err := hashDraftPreviewEvidenceBindings(evidenceRows)
	if err != nil {
		return draftPreviewResponse{}, execution.PayPalDraftPreviewInput{}, nil, http.StatusConflict, "selected evidence could not be bound to an exact preview; refresh the evidence and try again"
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
	accountBindingBlocker := "The intended Sandbox account is not bound to this preview. Link the intended account and confirm the local invoice.draft.create capability before saving; this preview does not contact PayPal."
	if manager, ok := h.paypalIdentity.(PayPalDraftPreviewManager); ok {
		boundPreview, bindErr := manager.PreviewSyntheticPayPalDraft(ctx, previewInput)
		if bindErr == nil && boundPreview.CandidateOperationID == preview.CandidateOperationID &&
			boundPreview.PayloadSHA256 == preview.PayloadSHA256 && boundPreview.AccountReference != "" {
			preview.AccountReference = boundPreview.AccountReference
			accountBindingBlocker = ""
		}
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
	if accountBindingBlocker != "" {
		blockers = append(blockers, accountBindingBlocker)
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
		Preview:        preview,
		EvidenceSHA256: evidenceSHA256,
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
	if !isSHA256Text(request.ExpectedEvidenceSHA256) || preview.EvidenceSHA256 != strings.ToLower(request.ExpectedEvidenceSHA256) {
		writeError(w, http.StatusConflict, "the selected source or assertion evidence changed since preview; refresh and review the exact evidence before saving")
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
	if preview.Preview.AccountReference == "" || request.ExpectedAccountReference != preview.Preview.AccountReference {
		writeError(w, http.StatusConflict, "the intended Sandbox account is unavailable or changed since preview; link and review the intended account again before saving")
		return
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
			Input: input, Evidence: evidenceRefs, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256,
			ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256,
			SyntheticOnlyConfirmed: true,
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
		case errors.Is(err, execution.ErrPayPalDraftReviewEvidenceChanged):
			writeError(w, http.StatusConflict, "the selected source or assertion evidence changed during reservation; refresh and review the exact evidence before saving")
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
	var request struct {
		ConfirmReadOnlyScopeCheck bool `json:"confirm_read_only_scope_check"`
	}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyScopeCheck {
		writeError(w, http.StatusBadRequest, "explicit owner confirmation is required for the read-only Sandbox OAuth scope check")
		return
	}
	if h.paypal == nil {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox scope checking is not configured in this build")
		return
	}
	readContext, capabilityErr := h.withPayPalProtectedReadCapability(
		r.Context(), execution.PayPalProtectedScopeRead, "current-sandbox-account")
	if capabilityErr != nil {
		writeError(w, http.StatusConflict, "the protected packaged-broker and live owner-session read capability is unavailable; no PayPal request was made")
		return
	}
	status, err := h.paypal.Check(readContext)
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

// payPalProtectedReadCapabilityStatus reports whether this exact packaged
// request can issue the short-lived read capability. It loads only the
// service-owned credential fingerprint; it makes no PayPal request and never
// reports write readiness.
func (h *Handler) payPalProtectedReadCapabilityStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	_, err := h.withPayPalProtectedReadCapability(
		r.Context(), execution.PayPalProtectedScopeRead, "current-sandbox-account")
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"available": false, "read_operations": []string{}, "provider_writes_enabled": false,
		})
		return
	}
	readOperations := []string{"sandbox_identity", "oauth_invoice_scopes"}
	if _, ok := h.paypalIdentity.(PayPalExactInvoiceReadWorkflow); ok {
		const capabilityProbeInvoiceID = "BHG-READ-CAPABILITY-CHECK"
		if _, capabilityErr := h.withPayPalProtectedReadCapability(
			r.Context(), execution.PayPalProtectedInvoiceRead, capabilityProbeInvoiceID); capabilityErr == nil {
			if workflow, configured := h.paypalIdentity.(PayPalExactInvoiceReadWorkflow); configured {
				if _, readinessErr := workflow.PreparePayPalExactInvoiceReadAction(
					r.Context(), capabilityProbeInvoiceID, paypalPermissionAssessmentFreshnessPolicy()); readinessErr == nil {
					readOperations = append(readOperations, "exact_invoice_get")
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"available":               true,
		"read_operations":         readOperations,
		"provider_writes_enabled": false,
	})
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
		case errors.Is(err, execution.ErrExecutionReceiptIntegrity):
			writeError(w, http.StatusConflict, "execution ledger or receipt integrity could not be verified; read-only reconciliation is blocked")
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
	readiness, _ := h.currentSyntheticDraftPreChallengeReadiness(r, review.OperationID)
	review.DispatchReadiness = readiness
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
		case errors.Is(err, execution.ErrPayPalFirstPartyReadBindingIncomplete):
			writeError(w, http.StatusConflict, "the protected first-party seller/app review and exact invoice-read receipt are incomplete; no invoice request was made")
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
	var request struct {
		OwnerConsented bool `json:"owner_consented"`
	}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.OwnerConsented {
		writeError(w, http.StatusBadRequest, "explicit owner consent is required for the read-only Sandbox identity check")
		return
	}
	if h.paypalIdentity == nil {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox account identity checking is not configured in this build")
		return
	}
	if _, packaged := verifiedtransport.PackagedBrokerPipeClientFromContext(r.Context()); !packaged {
		writeError(w, http.StatusForbidden, "the PayPal sign-in handoff is accepted only from the verified packaged broker")
		return
	}
	binder, ok := h.paypalIdentity.(PayPalIdentityOwnerSessionBinder)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "the protected PayPal callback cannot bind to a current owner session")
		return
	}
	ownerSession, sessionErr := h.currentOwnerSession(r.Context(), r)
	if sessionErr != nil {
		writeError(w, http.StatusUnauthorized, "sign in to BHG again before starting the PayPal Sandbox identity check")
		return
	}
	consentedContext := context.WithValue(r.Context(), activeOwnerSessionContextKey{}, ownerSession)
	consentedContext = execution.WithPayPalSandboxIdentityConsent(consentedContext, ownerSession.SessionID())
	readContext, capabilityErr := h.withPayPalProtectedReadCapability(
		consentedContext, execution.PayPalProtectedIdentityRead, "current-sandbox-account")
	if capabilityErr != nil {
		writeError(w, http.StatusConflict, "the protected packaged-broker and live owner-session read capability is unavailable; no PayPal request was made")
		return
	}
	start, err := binder.BeginForOwnerSession(readContext, ownerSession.SessionID())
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

func (h *Handler) rejectWebPayPalSandboxIdentityStart(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeError(w, http.StatusConflict, "start PayPal sign-in through the packaged broker; authorization state is not available to the WebView")
}

func (h *Handler) rejectWebPayPalSandboxIdentityCallback(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeError(w, http.StatusNotFound, "PayPal sign-in returns are accepted only by the active packaged broker")
}

func (h *Handler) completePayPalSandboxIdentityBrokerForward(w http.ResponseWriter, r *http.Request) {
	var request struct {
		State string `json:"state"`
		Code  string `json:"code,omitempty"`
		Error string `json:"error,omitempty"`
	}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !validPayPalIdentityCallbackState(request.State) ||
		(request.Error == "" && !validPayPalIdentityCallbackCode(request.Code)) ||
		(request.Error == "access_denied" && request.Code != "") ||
		(request.Error != "" && request.Error != "access_denied") {
		writeError(w, http.StatusBadRequest, "the broker-forwarded PayPal return is invalid")
		return
	}
	if _, packaged := verifiedtransport.PackagedBrokerPipeClientFromContext(r.Context()); !packaged {
		writeError(w, http.StatusForbidden, "the PayPal return is accepted only from the verified packaged broker")
		return
	}
	if h.paypalIdentity == nil {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox account identity checking is unavailable")
		return
	}
	pendingSessionID, pending := h.pendingPayPalIdentityOwnerSessionID(r.Context(), request.State)
	if !pending {
		writeError(w, http.StatusConflict, "the PayPal return has no current matching owner flow")
		return
	}
	callbackContext := execution.WithPayPalSandboxIdentityConsent(r.Context(), pendingSessionID)
	if request.Error == "access_denied" {
		h.paypalIdentity.Cancel(request.State)
		writeJSON(w, http.StatusOK, map[string]string{"result": "denied"})
		return
	}
	ownerWorkflow, ok := h.ownerSessions.(ownerSessionWorkflow)
	if !ok || ownerWorkflow == nil {
		writeError(w, http.StatusUnauthorized, "the current BHG owner session could not be revalidated; no PayPal request was made")
		return
	}
	ownerSession, err := ownerWorkflow.ResolveOwnerSession(r.Context(), pendingSessionID)
	if err != nil || ownerSession.SessionID() != pendingSessionID || !time.Now().Before(ownerSession.ExpiresAt()) {
		writeError(w, http.StatusUnauthorized, "the current BHG owner session could not be revalidated; no PayPal request was made")
		return
	}
	callbackContext = context.WithValue(callbackContext, activeOwnerSessionContextKey{}, ownerSession)
	readContext, capabilityErr := h.withPayPalProtectedReadCapability(
		callbackContext, execution.PayPalProtectedIdentityRead, "current-sandbox-account")
	if capabilityErr != nil {
		writeError(w, http.StatusConflict, "the protected packaged-broker and live owner-session read capability is unavailable; no PayPal request was made")
		return
	}
	if _, err := h.paypalIdentity.Complete(readContext, request.State, request.Code); err != nil {
		if errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified) {
			writeJSON(w, http.StatusOK, map[string]string{"result": "failed"})
			return
		}
		writeError(w, http.StatusConflict, "the PayPal return could not be verified")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"result": "complete"})
}

func validPayPalIdentityCallbackState(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, char := range value {
		if !(char >= '0' && char <= '9') && !(char >= 'a' && char <= 'f') {
			return false
		}
	}
	return true
}

func validPayPalIdentityCallbackCode(value string) bool {
	if value == "" || len(value) > 4096 || !utf8.ValidString(value) {
		return false
	}
	for _, char := range value {
		if char < 0x21 || char == 0x7f {
			return false
		}
	}
	return true
}

func (h *Handler) verifyPayPalSandboxIdentityBrokerReady(w http.ResponseWriter, r *http.Request) {
	var request struct {
		AuthorizationURL string `json:"authorization_url"`
		CallbackURL      string `json:"callback_url"`
	}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	verifier, ok := h.paypalIdentity.(PayPalIdentitySystemBrowserFlowVerifier)
	if !ok {
		writeError(w, http.StatusConflict, "no current protected PayPal identity flow is available to the broker")
		return
	}
	ownerSessionID, valid := verifier.ValidatePendingSystemBrowserFlow(r.Context(), request.AuthorizationURL, request.CallbackURL)
	if !valid || ownerSessionID == "" || h.ownerSessions == nil {
		writeError(w, http.StatusConflict, "the PayPal browser request is not bound to a current protected owner flow")
		return
	}
	session, err := h.ownerSessions.ResolveOwnerSession(r.Context(), ownerSessionID)
	if err != nil || session.OwnerID() == "" || session.SessionID() != ownerSessionID || !time.Now().Before(session.ExpiresAt()) {
		writeError(w, http.StatusConflict, "the PayPal browser request is not bound to a current protected owner flow")
		return
	}
	w.WriteHeader(http.StatusNoContent)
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

func hashDraftPreviewEvidenceBindings(rows []draftPreviewEvidence) (string, error) {
	bindings := make([]execution.PayPalDraftEvidenceBinding, 0, len(rows))
	for _, row := range rows {
		bindings = append(bindings, execution.PayPalDraftEvidenceBinding{
			AssertionID: row.AssertionID,
			Version:     row.Version,
			ProjectID:   row.ProjectID,
			AgreementID: row.AgreementID,
			Predicate:   row.Predicate,
			Value:       row.Value,
			ValidFrom:   row.ValidFrom,
			ValidUntil:  row.ValidUntil,
			SourceID:    row.SourceID,
			SourceSHA:   row.SourceSHA,
		})
	}
	return execution.HashPayPalDraftEvidenceBindings(bindings)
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
			ValidFrom:   assertion.ValidFrom,
			ValidUntil:  assertion.ValidUntil,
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
	assertionID := r.PathValue("assertionID")
	ledgerRetractionRecorded := false
	if intent, ok, err := currentSyntheticAssertionRetractionIntent(h.evidence, assertionID, request); err != nil {
		writeStoreError(w, err)
		return
	} else if ok && h.activity != nil {
		invalidator, available := h.activity.(ExecutionAssertionRetractionInvalidator)
		if !available {
			writeError(w, http.StatusServiceUnavailable, "the durable execution ledger cannot record assertion retraction currentness; no retraction was applied")
			return
		}
		// Serialize concurrent retraction handlers on this Handler instance.
		// Cross-path ordering comes from the ledger write transaction against
		// enterDraft's may_have_sent commit: if retraction commits first, entry
		// sees the revoked operation; if entry commits first, that attempt has
		// already crossed the boundary and cannot be recalled.
		h.sourceScopeProofMu.Lock()
		defer h.sourceScopeProofMu.Unlock()
		result, err := invalidator.RecordSyntheticAssertionRetractionIntent(r.Context(), intent)
		if err != nil {
			switch {
			case errors.Is(err, execution.ErrLedgerQuarantined), errors.Is(err, execution.ErrExecutionReceiptIntegrity), errors.Is(err, execution.ErrDraftEvidenceStale):
				writeError(w, http.StatusConflict, "the execution ledger could not verify this exact assertion retraction; no retraction was applied")
			default:
				writeError(w, http.StatusServiceUnavailable, "the execution ledger could not record this exact assertion retraction; no retraction was applied")
			}
			return
		}
		ledgerRetractionRecorded = result.Tracked
	}
	retraction, err := h.evidence.RetractAssertionIfCurrent(
		assertionID, request.Version, request.AssertionSHA256, request.SourceSHA256,
	)
	if err != nil {
		if ledgerRetractionRecorded {
			writeError(w, http.StatusConflict, "the Evidence retraction could not be applied, but the exact linked assertion and its approvals remain blocked in the execution ledger; refresh current evidence before continuing")
			return
		}
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, retraction)
}

func currentSyntheticAssertionRetractionIntent(store *evidence.Store, assertionID string, request assertionRetractionRequest) (execution.SyntheticAssertionRetractionIntent, bool, error) {
	if store == nil || assertionID == "" {
		return execution.SyntheticAssertionRetractionIntent{}, false, nil
	}
	var current *evidence.Assertion
	for _, assertion := range store.Overview().Assertions {
		if assertion.ID == assertionID && assertion.Version == request.Version {
			copy := assertion
			current = &copy
			break
		}
	}
	if current == nil {
		// Preserve the Evidence store's established not-found/version-conflict
		// response without creating any ledger event for an unreviewed target.
		return execution.SyntheticAssertionRetractionIntent{}, false, nil
	}
	assertionSHA256, err := digestAssertion(*current)
	if err != nil {
		return execution.SyntheticAssertionRetractionIntent{}, false, evidence.ErrAssertionRetractionPrecondition
	}
	if assertionSHA256 != request.AssertionSHA256 || current.SourceSHA256 != request.SourceSHA256 {
		return execution.SyntheticAssertionRetractionIntent{}, false, evidence.ErrAssertionRetractionPrecondition
	}
	return execution.SyntheticAssertionRetractionIntent{
		AssertionID: current.ID, Version: current.Version, SourceID: current.SourceID, SourceSHA256: current.SourceSHA256,
	}, true, nil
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
	return decodeStrictJSONLimit(w, r, dst, maxJSONBody)
}

func decodeStrictJSONLimit(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "content type must be application/json")
		return false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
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
