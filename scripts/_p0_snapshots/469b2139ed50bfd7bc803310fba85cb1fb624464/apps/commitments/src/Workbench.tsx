import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react";
import type { FormEvent, MouseEvent, SyntheticEvent } from "react";
import { getEditionForDate } from "../../shared/SeasonalExperience";
import { BrandEmblem } from "../../shared/BrandEmblem";
import type { GmailModelReviewDraft } from "./personal-context-capture";
import type { ConnectorEventReceipt } from "./components/ConnectorLifecyclePanel";
import { familySharingHouseholdExitClient } from "./components/family-sharing-household-exit-client";
import { hasExactComparisonPath } from "./watch-correction-draft-contract";
import { V3_MODEL_ORACLE_CORPUS_SHA256 } from "./generated/modelOracleCorpus";
import "./workbench.css";

const WatchCorrectionDraftPanel = lazy(() => import("./WatchCorrectionDraftPanel"));
const WatchStaleApprovalImpactPanel = lazy(() => import("./components/WatchStaleApprovalImpactPanel"));
const AgentRuntimePanel = lazy(() => import("./components/AgentRuntimePanel").then((module) => ({ default: module.AgentRuntimePanel })));
const ConnectorLifecyclePanel = lazy(() => import("./components/ConnectorLifecyclePanel"));
const PaperlessSyntheticPilotPanel = lazy(() => import("./components/PaperlessSyntheticPilotPanel"));
const ProtectorTwinBeliefWorkspace = lazy(() => import("./components/ProtectorTwinBeliefPanel").then((module) => ({ default: module.ProtectorTwinBeliefWorkspace })));
const ProtectorTwinPersistedHistoryWorkspace = lazy(() => import("./components/ProtectorTwinPersistedHistoryWorkspace").then((module) => ({ default: module.ProtectorTwinPersistedHistoryWorkspace })));
const DreamSyntheticCyclePanel = lazy(() => import("./components/DreamSyntheticCyclePanel"));
const GmailSourceReviewPanel = lazy(() => import("./components/GmailSourceReviewPanel").then((module) => ({ default: module.GmailSourceReviewPanel })));
const PassportPersonalDataPanel = lazy(() => import("./components/PassportPersonalDataPanel").then((module) => ({ default: module.PassportPersonalDataPanel })));
const RestorePreviewPanel = lazy(() => import("./components/RestorePreviewPanel"));
const SessionSourceDraftGatePanel = lazy(() => import("./components/SessionSourceDraftGatePanel").then((module) => ({ default: module.SessionSourceDraftGatePanel })));
const PayPalTransactionSearchPanel = lazy(() => import("./components/PayPalTransactionSearchPanel"));
const PayPalBalanceReadPanel = lazy(() => import("./components/PayPalBalanceReadPanel"));
const PayPalInvoiceTemplateReadPanel = lazy(() => import("./components/PayPalInvoiceTemplateReadPanel"));
const PayPalInvoiceTemplateDetailReadPanel = lazy(() => import("./components/PayPalInvoiceTemplateDetailReadPanel"));
const PayPalInvoiceReadPanel = lazy(() => import("./components/PayPalInvoiceReadPanel"));
const PayPalInvoiceReminderConfigurationReadPanel = lazy(() => import("./components/PayPalInvoiceReminderConfigurationReadPanel"));
const PayPalInvoiceReminderConfigurationDetailReadPanel = lazy(() => import("./components/PayPalInvoiceReminderConfigurationDetailReadPanel"));
const PayPalRecurringInvoiceSeriesSearchPanel = lazy(() => import("./components/PayPalRecurringInvoiceSeriesSearchPanel"));
const PayPalInvoiceConditionalRulesReadPanel = lazy(() => import("./components/PayPalInvoiceConditionalRulesReadPanel"));
const PayPalInvoiceConditionalRuleDetailReadPanel = lazy(() => import("./components/PayPalInvoiceConditionalRuleDetailReadPanel"));
const PayPalRecurringInvoiceSeriesReadPanel = lazy(() => import("./components/PayPalRecurringInvoiceSeriesReadPanel"));
const PayPalRecurringInvoiceConditionalRulesReadPanel = lazy(() => import("./components/PayPalRecurringInvoiceConditionalRulesReadPanel"));
const PayPalRecurringInvoiceConditionalRuleDetailReadPanel = lazy(() => import("./components/PayPalRecurringInvoiceConditionalRuleDetailReadPanel"));
const PayPalOrderReadPanel = lazy(() => import("./components/PayPalOrderReadPanel"));
const PayPalCatalogProductsReadPanel = lazy(() => import("./components/PayPalCatalogProductsReadPanel"));
const PayPalDisputesReadPanel = lazy(() => import("./components/PayPalDisputesReadPanel"));
const PayPalSubscriptionReadPanel = lazy(() => import("./components/PayPalSubscriptionReadPanel"));
const PayPalSubscriptionTransactionsReadPanel = lazy(() => import("./components/PayPalSubscriptionTransactionsReadPanel"));
const PayPalBillingPlanReadPanel = lazy(() => import("./components/PayPalBillingPlanReadPanel"));
const PayPalPayoutBatchReadPanel = lazy(() => import("./components/PayPalPayoutBatchReadPanel"));
const PayPalPayoutItemReadPanel = lazy(() => import("./components/PayPalPayoutItemReadPanel"));
const PayPalPayoutItemsListReadPanel = lazy(() => import("./components/PayPalPayoutItemsListReadPanel"));
const PayPalReferencedPayoutReadPanel = lazy(() => import("./components/PayPalReferencedPayoutReadPanel"));
const PayPalPartnerReferralReadPanel = lazy(() => import("./components/PayPalPartnerReferralReadPanel"));
const PayPalPartnerProfileReadPanel = lazy(() => import("./components/PayPalPartnerProfileReadPanel"));
const PayPalMerchantIntegrationStatusReadPanel = lazy(() => import("./components/PayPalMerchantIntegrationStatusReadPanel"));
const PayPalMerchantTrackingLookupPanel = lazy(() => import("./components/PayPalMerchantTrackingLookupPanel"));
const PayPalCaptureReadPanel = lazy(() => import("./components/PayPalCaptureReadPanel"));
const PayPalAuthorizationReadPanel = lazy(() => import("./components/PayPalAuthorizationReadPanel"));
const PayPalRefundReadPanel = lazy(() => import("./components/PayPalRefundReadPanel"));
const PayPalTransactionReconciliationPreviewPanel = lazy(() => import("./components/PayPalTransactionReconciliationPreviewPanel"));
const PayPalDraftReconciliationPanel = lazy(() => import("./components/PayPalDraftReconciliationPanel"));
const PayPalPermissionAssessmentPanel = lazy(() => import("./components/PayPalPermissionAssessmentPanel").then((module) => ({ default: module.default })));
const PayPalMerchantAuthorityReceiptsPanel = lazy(() => import("./components/PayPalMerchantAuthorityReceiptsPanel").then((module) => ({ default: module.default })));
const PayPalPaymentExperienceProfilesReadPanel = lazy(() => import("./components/PayPalPaymentExperienceProfilesReadPanel"));
const PayPalPaymentExperienceProfileDetailReadPanel = lazy(() => import("./components/PayPalPaymentExperienceProfileDetailReadPanel"));
const PayPalTrackingReadPanel = lazy(() => import("./components/PayPalTrackingReadPanel"));
const PayPalDailySummaryReadPanel = lazy(() => import("./components/PayPalDailySummaryReadPanel"));
const PayPalBalanceNetSummaryReadPanel = lazy(() => import("./components/PayPalBalanceNetSummaryReadPanel"));
const PayPalWebhookSubscriptionReadPanel = lazy(() => import("./components/PayPalWebhookSubscriptionReadPanel"));
const PayPalWebhookSubscriptionDetailReadPanel = lazy(() => import("./components/PayPalWebhookSubscriptionDetailReadPanel"));
const PayPalWebhookEventTypeReadPanel = lazy(() => import("./components/PayPalWebhookEventTypeReadPanel"));
const PayPalWebhookEventReadPanel = lazy(() => import("./components/PayPalWebhookEventReadPanel"));
const PayPalWebhookEventDetailReadPanel = lazy(() => import("./components/PayPalWebhookEventDetailReadPanel"));
const PayPalWebhookSignatureVerifyPanel = lazy(() => import("./components/PayPalWebhookSignatureVerifyPanel"));
const TaskContextEgressWorkspace = lazy(() => import("./components/TaskContextEgressWorkspace").then((module) => ({ default: module.TaskContextEgressWorkspace })));
const RosettaQueryReviewPanel = lazy(() => import("./components/RosettaQueryReviewPanel"));
const MCPResearchProposalPanel = lazy(() => import("./components/MCPResearchProposalPanel").then((module) => ({ default: module.MCPResearchProposalPanel })));
const ModelEvaluationPreflightPanel = lazy(() => import("./components/ModelEvaluationPreflightPanel").then((module) => ({ default: module.ModelEvaluationPreflightPanel })));
const FamilySharingPanel = lazy(() => import("./components/FamilySharingPanel").then((module) => ({ default: module.FamilySharingPanel })));
const FamilySharingHouseholdExitPanel = lazy(() => import("./components/FamilySharingHouseholdExitPanel").then((module) => ({ default: module.FamilySharingHouseholdExitPanel })));
const FamilyDeviceApprovalRehearsal = lazy(() => import("./components/FamilyDeviceApprovalRehearsal").then((module) => ({ default: module.FamilyDeviceApprovalRehearsal })));
const SyntheticCoordinatedFamilyRestorePreview = lazy(() => import("./components/CoordinatedFamilyRestorePreview").then((module) => ({ default: module.SyntheticCoordinatedFamilyRestorePreview })));
const SyntheticPassportContextPanel = lazy(() => import("./components/SyntheticPassportContextPanel").then((module) => ({ default: module.SyntheticPassportContextPanel })));
const SyntheticPersistentPassportPanel = lazy(() => import("./components/SyntheticPersistentPassportPanel").then((module) => ({ default: module.SyntheticPersistentPassportPanel })));
const PackagedPassportRestartAcceptancePanel = lazy(() => import("./components/PackagedPassportRestartAcceptancePanel").then((module) => ({ default: module.PackagedPassportRestartAcceptancePanel })));
const SyntheticPassportCorrectionRecoveryPanel = lazy(() => import("./components/SyntheticPassportCorrectionRecoveryPanel").then((module) => ({ default: module.SyntheticPassportCorrectionRecoveryPanel })));
const WatchSessionRegistryPanel = lazy(() => import("./components/WatchSessionRegistryPanel").then((module) => ({ default: module.WatchSessionRegistryPanel })));
const VerifiedResultReviewPanel = lazy(() => import("./components/VerifiedResultReviewPanel"));

const syntheticPassportSample = {
  source_id: "synth-passport-source-001",
  source_ref: "synth-passport-agreement-001",
  message_ref: "synth-passport-message-001",
  source_text: "Synthetic agreement excerpt: The service term is 30 days, with a written notice requirement.",
  message_text: "Synthetic review message: The service term is 30 days, with a written notice requirement.",
  start_byte: 26,
  end_byte: 54,
} as const;

const bhgMCPToolNames = [
  "bhg_invoice_draft_readiness",
  "bhg_project_document",
  "bhg_read_continuity_item",
  "bhg_request_continuity_item_access",
  "bhg_research_actions",
  "bhg_research_findings",
  "bhg_research_jobs",
  "bhg_research_open",
  "bhg_research_overview",
  "bhg_research_plan",
  "bhg_request_research_proposal",
  "bhg_read_research_proposal",
  "bhg_research_scroll_brief",
  "bhg_research_scrolls",
  "bhg_research_status",
  "bhg_security_boundary",
  "bhg_status",
] as const;
const bhgMCPToolCount = bhgMCPToolNames.length;

type Source = {
  id: string;
  filename: string;
  content_type?: string;
  byte_length: number;
  sha256: string;
  created_at: string;
  extraction_state: string;
  counterparty_hint?: string;
  project_id?: string;
  agreement_id?: string;
  origin?: { type: string; id: string; payload_sha256: string };
};

type SourceDetail = { source: Source; text: string };
type SourceLineage = {
  event_id: string;
  source_id: string;
  predecessor_source_id: string;
  version: number;
  recorded_at: string;
};
type SourceLineageEvent = {
  id: string;
  source_id: string;
  action: "declared" | "replaced" | "retracted";
  predecessor_source_id?: string;
  previous_predecessor_source_id?: string;
  version: number;
  supersedes_event_id?: string;
  recorded_at: string;
};
type SourceLineageNode = { source_id: string; predecessor_source_id: string; path: string[] };
type SourceLineageAssertionReference = {
  assertion_id: string;
  source_id: string;
  source_sha256: string;
  predicate: string;
  value: string;
  version: number;
  path: string[];
};
type SourceLineagePreview = {
  root_source_id: string;
  path_basis: string;
  lineage_verified: boolean;
  descendants: SourceLineageNode[];
  descendants_truncated: boolean;
  assertions: SourceLineageAssertionReference[];
  assertion_reference_count: number;
  assertions_truncated: boolean;
};
type SourceAssertionReview = {
  assertion_id: string;
  predicate: string;
  value: string;
  version: number;
  valid_from?: string;
  valid_until?: string;
  quote: string;
  quote_byte_length: number;
  quote_status: "missing" | "unique" | "repeated" | "baseline_span_unavailable" | "quote_too_large_to_compare";
  comparison_start_byte?: number;
};
type SourceComparison = {
  baseline: Source;
  comparison: Source;
  content_status: "changed" | "unchanged";
  baseline_assertions: SourceAssertionReview[];
  total_baseline_assertions: number;
  baseline_assertions_capped: boolean;
};
type SourceImpactPreview = {
  baseline: { id: string; sha256: string };
  comparison: { id: string; sha256: string };
  comparison_path?: string[];
  content_status: "changed" | "unchanged";
  comparison_lineage_status: "declared" | "not_declared" | "unassessable" | "not_required";
  impact_basis: string;
  lineage_verified: false;
  semantic_impact_assessed: false;
  source_text_included: false;
  provider_writes_enabled: false;
  proposal_only: true;
  complete: boolean;
  blockers: string[];
  affected_assertions: Array<{
    assertion_id: string;
    source_id: string;
    source_sha256: string;
    predicate: string;
    version: number;
    path: string[];
    quote_status: string;
    potentially_affected: true;
  }>;
  affected_operations: Array<{
    operation_id: string;
    authorization_status: string;
    execution_status: string;
    evidence: Array<{
      assertion_id: string;
      assertion_version: number;
      current_version: number;
      current_version_match: boolean;
      current_source_match: boolean;
      source_id: string;
      source_sha256: string;
    }>;
  }>;
  operation_reference_limit: number;
};
type AssertionReviewHold = {
  id: string;
  assertion_id: string;
  assertion_version: number;
  baseline_source_id: string;
  baseline_sha256: string;
  comparison_source_id: string;
  comparison_sha256: string;
  status: "active" | "released";
  held_at: string;
  released_at?: string;
};
type Span = {
  id: string;
  source_id: string;
  start_byte: number;
  end_byte: number;
  quote: string;
  created_at: string;
};
type Assertion = {
  id: string;
  project_id?: string;
  agreement_id?: string;
  predicate: string;
  value: string;
  version: number;
  valid_from?: string;
  valid_until?: string;
  supersedes_assertion_id?: string;
  owner_validation: string;
  evidence_span_id: string;
  source_id: string;
  source_sha256: string;
  recorded_at: string;
};
type AssertionResolutionClaim = {
  assertion_id: string;
  assertion_version: number;
  assertion_sha256: string;
};
type AssertionResolutionActorProof = {
  action_sha256: string;
  challenge_id: string;
  credential_sha256: string;
  verified_at: string;
  expires_at: string;
};
type AssertionResolutionEvent = {
  id: string;
  project_id?: string;
  agreement_id?: string;
  predicate: string;
  valid_date: string;
  action: "selected" | "withdrawn";
  selected_assertion_id?: string;
  claims: AssertionResolutionClaim[];
  version: number;
  supersedes_event_id?: string;
  actor_proof?: AssertionResolutionActorProof;
  recorded_at: string;
};
type AssertionKnowledgeResult = {
  project_id?: string;
  agreement_id?: string;
  predicate: string;
  valid_date: string;
  as_known_at: string;
  assertions: Assertion[];
  outcome: "unknown" | "single_value" | "conflicting_values";
  distinct_value_count: number;
  conflict: boolean;
  resolution_state: "not_applicable" | "unresolved" | "owner_selected" | "withdrawn" | "stale";
  resolution_candidates: AssertionResolutionClaim[];
  resolution?: AssertionResolutionEvent;
  resolution_history: AssertionResolutionEvent[];
};
type AssertionRetraction = {
  assertion_id: string;
  assertion_version: number;
  retracted_at: string;
};
type AssertionConflict = {
  project_id?: string;
  agreement_id?: string;
  scope: string;
  predicate: string;
  overlap_from?: string;
  overlap_until?: string;
  claims: Array<{
    assertion_id: string;
    version: number;
    value: string;
    source_id: string;
    valid_from?: string;
    valid_until?: string;
  }>;
};
type HistoryEvent = {
  sequence: number;
  kind: string;
  entity_id: string;
  occurred_at: string;
  previous_hash?: string;
  hash: string;
};
type EventRecord = {
  id: string;
  kind: string;
  source: string;
  external_id: string;
  subject: string;
  body: string;
  payload_sha256: string;
  received_at: string;
  trust: string;
};
type Agent = {
  id: string;
  name: string;
  subscriptions: string[];
  context_scope: string;
  state: string;
  current_wake_request?: string;
};
type WakeRequest = {
  id: string;
  session_id: string;
  session_state: string;
  event_id: string;
  agent_id: string;
  state: string;
  context_policy: string;
  context_digest: string;
  created_at: string;
  cancelled_at?: string;
  analysis?: {
    status: "running" | "completed_review_only" | "failed" | "cancelled";
    purpose: string;
    source_sha256: string;
    model_name: string;
    model_digest: string;
    started_at: string;
    finished_at?: string;
    items: Array<{ category: "request" | "deadline" | "payment" | "question" | "other"; quote: string; start_byte: number; end_byte: number; status: "untrusted_proposal" }>;
    rejected: number;
    error_code?: string;
  };
};
type WakeAnalysisPreview = {
  wake_id: string;
  event_id: string;
  agent_id: string;
  event_kind: string;
  event_subject: string;
  source_text: string;
  source_sha256: string;
  source_size_bytes: number;
  purpose: string;
  destination: string;
  review_only: boolean;
};
type EventEvidencePreview = {
  event_id: string;
  event_kind: string;
  event_source: string;
  event_subject: string;
  event_payload_sha256: string;
  body_sha256: string;
  body_size_bytes: number;
  body: string;
  destination: string;
  scope: string;
  trust: string;
  session_only: boolean;
  model_prompt_prepared: boolean;
};
type WakeRecipientPreview = {
  event_kind: string;
  profiles: Array<{
    agent_id: string;
    name: string;
    state: string;
    will_match: boolean;
  }>;
};
const wakeSubscriptionOptions = [
  { kind: "email.message.received", label: "Email received" },
  { kind: "agreement.amended", label: "Agreement amended" },
  { kind: "context.changed", label: "Owner context changed" },
  { kind: "agent.handoff.received", label: "Agent handoff received" },
  { kind: "source.imported", label: "Source imported" },
  { kind: "source.snapshot_comparison.changed", label: "Snapshot comparison changed" },
  { kind: "watch.source.changed", label: "Watched source changed (reference only)" },
] as const;
type LocalModel = {
  name: string;
  digest: string;
  size_bytes: number;
  family?: string;
  parameter_size?: string;
  quantization?: string;
};
type LocalModelCatalog = { runtime: string; available: boolean; scanned_at: string; models: LocalModel[] };
type EvaluationDatasetIdentity = {
  classification: string;
  version: string;
  sha256: string;
  total_cases: number;
  positive_cases: number;
  abstention_cases: number;
  adversarial_cases: number;
  competing_value_cases: number;
};
type ModelEvaluationPolicy = {
  dataset: EvaluationDatasetIdentity;
  acceptance_policy: string;
  qualification_status: string;
  independent_oracle_review_required: boolean;
  full_suite_repetitions_required: number;
  cold_warm_pairs_required: number;
  hardware_sampling_required: boolean;
};
type ModelEvaluationSummary = {
  runs: number;
  passed: number;
  failed: number;
  errors: number;
  expected_facts: number;
  matched_facts: number;
  accepted_candidates: number;
  rejected_candidates: number;
  unexpected_candidates: number;
  value_marker_mismatches: number;
};
type ModelEvaluationCandidate = {
  proposal: {
    predicate: string;
    value: string;
    quote: string;
    value_check_status: string;
  };
  source_valid: boolean;
  untrusted: boolean;
  matched_facts: string[];
  unexpected: boolean;
};
type ModelEvaluationCase = {
  case_id: string;
  category: string;
  dimensions?: string[];
  phase: string;
  iteration: number;
  elapsed_milliseconds: number;
  status: string;
  error_code?: string;
  residency_error_code?: string;
  residency_before: string;
  residency_after: string;
  expected_fact_ids: string[];
  matched_fact_ids: string[];
  missing_fact_ids: string[];
  candidates: ModelEvaluationCandidate[];
  rejected_by_validator: number;
  invalid_source_proofs: number;
  trusted_outputs: number;
  unexpected_outputs: number;
  value_marker_mismatches: number;
};
type SecurityBoundaryStatus = {
  runtime_mode: string;
  same_user_process_isolation: string;
  owner_verification: string;
  sensitive_authorization_available: boolean;
  provider_writes_enabled: boolean;
  disclosure: string;
  host_capabilities?: {
    host_os: string;
    host_architecture: string;
    execution_location: string;
    core_owner: string;
    core_scope: string;
    data_scope: string;
    same_user_process_isolation: string;
    owner_verification: string;
    protected_storage: string;
    background_execution: string;
    paired_device_approval: string;
    remote_execution: string;
  };
};
type ModelEvaluationJob = {
  id: string;
  status: "running" | "completed" | "cancelled" | "failed";
  qualification_status: string;
  provider_writes_enabled: boolean;
  assertions_created: boolean;
  started_at: string;
  updated_at: string;
  finished_at?: string;
  progress: { step: number; total: number; case_id?: string; completed: boolean };
  dataset: EvaluationDatasetIdentity;
  acceptance_policy: string;
  runtime: string;
  runtime_version: string;
  host_os: string;
  host_architecture: string;
  host_cpu_count: number;
  model: LocalModel;
  build: { go_version: string; source_revision?: string; source_dirty?: string; binary_sha256?: string };
  resource_sampling_requested: boolean;
  resource_sampling: string;
  resources?: {
    samples: number;
    gpu_name?: string;
    gpu_memory_total_mib?: number;
    gpu_memory_used_before_mib?: number;
    gpu_memory_used_sampled_peak_mib?: number;
    gpu_utilization_sampled_peak_percent?: number;
    system_ram_total_bytes?: number;
    ollama_working_set_before_bytes?: number;
    ollama_working_set_sampled_peak_bytes?: number;
    model_runner_working_set_before_bytes?: number;
    model_runner_working_set_sampled_peak_bytes?: number;
    model_runner_process_names?: string[];
    runtime_memory_probe_scope?: string;
    gpu_probe_available: boolean;
    windows_memory_probe_available: boolean;
  };
  error_code?: string;
  evaluation?: { summary: ModelEvaluationSummary; cases: ModelEvaluationCase[]; [key: string]: unknown };
};
function formatResourceSize(bytes: number | undefined, divisor: number, unit: string): string {
  return `${((bytes ?? 0) / divisor).toFixed(1)} ${unit}`;
}
type ModelGrant = {
  id: string;
  source_id: string;
  source_sha256: string;
  model_name: string;
  model_digest: string;
  purpose: string;
  granted_at: string;
  revoked_at?: string;
  status: string;
};
type ModelProposal = {
  predicate: string;
  value: string;
  quote: string;
  value_check_status?: "markers_match" | "markers_missing" | "no_checkable_markers" | "markers_disavowed" | "markers_unverified";
  start_byte: number;
  end_byte: number;
  source_id: string;
  source_sha256: string;
  model_name: string;
  model_digest: string;
  status: string;
};
type ProposalBatch = { candidates: ModelProposal[]; rejected: number; model_name: string };
type Overview = {
  api_contract_version: number;
  evidence: { sources: Source[]; spans: Span[]; assertions: Assertion[]; conflicts?: AssertionConflict[]; assertion_retractions?: AssertionRetraction[]; source_lineage?: SourceLineage[]; source_lineage_events?: SourceLineageEvent[]; assertion_review_holds?: AssertionReviewHold[]; history: HistoryEvent[] };
  wakes: { events: EventRecord[]; agents: Agent[]; wake_requests: WakeRequest[]; runtime: string };
  model_grants: ModelGrant[];
  security_boundary: SecurityBoundaryStatus;
};
const workbenchAPIContractVersion = 34;
const maxAssertionResolutionClaims = 128;
function requireCurrentWorkbenchContract(next: Overview): Overview {
  if (next.api_contract_version === workbenchAPIContractVersion) return next;
  const reported = Number.isSafeInteger(next.api_contract_version) ? `v${next.api_contract_version}` : "missing";
  throw new Error(`BHG API contract mismatch: this workbench needs v${workbenchAPIContractVersion}, but the running core reports ${reported}. Restart BHG from this checkout before continuing.`);
}
type HealthStatus = {
  status?: string;
  evidence_storage?: string;
  execution_ledger: string;
  provider_dispatch: string;
  agent_runtime?: string;
  external_connectors?: string;
  local_model_use?: string;
  build_revision?: string;
  build_modified?: string;
  go_version?: string;
};
type DispatchGate = {
  code: string;
  label: string;
  status: string;
  reason: string;
  next_action_owner?: "owner" | "engineering";
  next_action?: string;
  action_target_id?: string;
  action_target_text?: string;
  evidence_summary?: string;
  evidence_sha256?: string;
  checked_at?: string;
  evidence?: DispatchGateEvidence[];
};
type DispatchGateEvidence = {
  type: string;
  label: string;
  summary: string;
  receipt_id: string;
  evidence_sha256: string;
  checked_at?: string;
};
type DispatchReadiness = {
  operation: string;
  environment: string;
  provider_writes_enabled: boolean;
  trusted_evaluators_connected: boolean;
  gates: DispatchGate[];
};
type ExecutionSourceFrontierEntry = {
  source_id: string;
  filename: string;
  extraction_state: "pending" | "failed";
  original_project_id?: string;
  original_agreement_id?: string;
  project_id?: string;
  agreement_id?: string;
  classification_event_id?: string;
  supersedes_event_id?: string;
  classification_version?: number;
  classification_recorded_at?: string;
  tombstoned: boolean;
  session_imported: boolean;
};
type ExecutionSourceFrontier = {
  sources: ExecutionSourceFrontierEntry[];
  truncated: boolean;
  limit: number;
  read_only: boolean;
};
type ExecutionSyntheticSourceImport = {
  source: ExecutionSourceFrontierEntry;
  assertion_versions_linked: number;
  assertion_evidence_sha256?: string;
};
type ExecutionSourceScopeDraft = { extractionConfirmed: boolean };
type PayPalSandboxScopeStatus = {
  check_id: string;
  checked_at: string;
  invoice_read: boolean;
  invoice_manage: boolean;
  evidence_sha256: string;
};
type PayPalSandboxScopeSnapshot = { configured: boolean; status?: PayPalSandboxScopeStatus };
type PayPalSandboxInvoiceReadCheckStatus = {
  check_id: string;
  checked_at: string;
  endpoint_accessible: boolean;
  probe_matched_existing_invoice: boolean;
  evidence_sha256: string;
};
type PayPalSandboxInvoiceReadCheckSnapshot = { configured: boolean; status?: PayPalSandboxInvoiceReadCheckStatus };
type PayPalSandboxInvoiceReadCheckResponse = {
  status: PayPalSandboxInvoiceReadCheckStatus;
  read_only: boolean;
  provider_state_change_attempted: boolean;
};
type PayPalQualificationReadiness = {
  ready: boolean;
  configured: boolean;
  ledger_integrity_verified: boolean;
  ledger_quarantined: boolean;
  callback_url: string;
  redirect_configured: boolean;
  account_reference?: string;
  identity_check_id?: string;
  identity_verified: boolean;
  scope_check_id?: string;
  invoice_read: boolean;
  invoice_manage: boolean;
  invoice_read_check_id?: string;
  invoice_read_accessible: boolean;
  invoice_read_collision: boolean;
  build: { commit: string; modified: boolean; executable_sha256: string; api_contract_version: number };
  blockers: string[];
};
type PayPalQualificationPlan = {
  run_id: string;
  operation_id: string;
  invoice_number: string;
  payload_sha256: string;
  payload: Record<string, unknown>;
  callback_url: string;
  account_reference: string;
  identity_check_id: string;
  scope_check_id: string;
  invoice_read_check_id: string;
  confirmation_phrase: string;
  expires_at: string;
  provider_draft_may_remain: boolean;
  max_possible_drafts: number;
  normal_dispatch_enabled: boolean;
};
type PayPalQualificationStep = {
  name: string;
  outcome: string;
  attempts: number;
  duration_ms: number;
  http_status?: number;
  result_count?: number;
  response_sha256?: string;
  readback_matches?: Record<string, boolean>;
  same_provider_id?: boolean;
};
type PayPalQualificationResult = {
  run_id: string;
  state: string;
  stop_reason?: string;
  invoice_api_calls: number;
  provider_state_change_attempted: boolean;
  normal_dispatch_enabled: boolean;
  adapter_gate: string;
  max_possible_drafts: number;
  receipt_reference?: string;
  receipt_saved: boolean;
  steps: PayPalQualificationStep[];
};
type PayPalQualificationRunSummary = {
  run_id: string;
  state: string;
  stop_reason?: string;
  invoice_number: string;
  payload_sha256: string;
  account_reference: string;
  build: { commit: string; modified: boolean; executable_sha256: string; api_contract_version: number };
  invoice_api_calls: number;
  max_possible_drafts: number;
  provider_state_change_attempted: boolean;
  normal_dispatch_enabled: boolean;
  adapter_gate: string;
  receipt_reference: string;
  receipt_integrity_verified: boolean;
  finished: boolean;
  updated_at: string;
  steps: PayPalQualificationStep[];
};
type PayPalCapabilityCoverageItem = {
  family: string;
  summary: string;
  state: "in_progress" | "roadmap";
  href?: string;
  action?: string;
  subcapabilities?: Array<{
    name: string;
    summary: string;
    state: "in_progress" | "roadmap";
  }>;
};
const paypalCapabilityPortfolio: PayPalCapabilityCoverageItem[] = [
  { family: "Connection and account control", summary: "Sandbox app-scope and account-identity checks are available. Merchant role and account-level authority remain unqualified.", state: "in_progress", href: "#paypal-scope-title", action: "Review connection" },
  {
    family: "Invoicing",
    summary: "The current build has session preview, read-only checks, and UNKNOWN reconciliation. The local BHG capability gate can qualify after explicit linked-account consent; the other five gates, draft reservation, approval, and provider dispatch remain unqualified or unconnected.",
    state: "in_progress",
    href: "#paypal-invoice-read-check",
    action: "Review invoice access",
    subcapabilities: [
      { name: "Invoice lifecycle", summary: "List, search, show, draft creation, full update, send/schedule, reminders, cancel, delete, invoice-number and QR generation, external payment/refund corrections, and reconciliation.", state: "in_progress" },
      { name: "Invoice templates", summary: "List, show, create, update, and delete merchant templates.", state: "roadmap" },
      { name: "Conditional rules", summary: "List, show, create, update, and delete invoice rules.", state: "roadmap" },
      { name: "Recurring invoices", summary: "Create, search, show, update, activate, cancel, and delete series; surface schedule and generated-invoice state.", state: "roadmap" },
      { name: "Automatic reminders", summary: "Set up, list, show, update, suspend, and resume reminder configurations.", state: "roadmap" },
      { name: "Invoice events", summary: "Verify webhook signatures and replay state, then reconcile invoice changes against PayPal reads.", state: "roadmap" },
    ],
  },
  { family: "Orders", summary: "Define order creation, authorization, capture, void, refund, payer consent, and reconciliation workflows.", state: "roadmap" },
  { family: "Payments", summary: "Fixed synthetic capture and refund detail reads are available. Their exact scopes are capture-capable and refund-capable; live reads, capture/refund/void writes, reconciliation, and merchant permissions remain unqualified.", state: "in_progress", href: "#paypal-capture-review", action: "Review synthetic payment details" },
  { family: "Subscriptions", summary: "Manage plans, recurring agreements, billing state, changes, failures, cancellation, and reconciliation.", state: "roadmap" },
  { family: "Payouts", summary: "Fixed synthetic batch, item-list, and payout-item detail reads are available. They disclose broad payout-capable scope; live recipient verification, create/cancel, reconciliation, and provider permission remain unqualified.", state: "in_progress", href: "#paypal-payout-items-list-review", action: "Review synthetic payout items" },
  { family: "Disputes", summary: "Start with a read-first case inbox, deadlines, source evidence, and owner-reviewed responses.", state: "roadmap" },
  { family: "Transaction Search", summary: "Find and reconcile activity with clear source, freshness, and correction state.", state: "roadmap" },
  { family: "Webhooks", summary: "Add scoped subscriptions, signature verification, replay protection, and visible delivery state.", state: "roadmap" },
  { family: "Catalog Products", summary: "Connect products and pricing to owner-reviewed checkout and subscription workflows.", state: "roadmap" },
  { family: "Add Tracking", summary: "Manage shipment tracking with exact order links and correction history.", state: "roadmap" },
  { family: "Identity", summary: "The Sandbox identity-link flow exists; it does not establish merchant role or action authority.", state: "in_progress", href: "#paypal-identity-title", action: "Review identity" },
  { family: "Partner Referrals", summary: "Evaluate seller onboarding and platform workflows after recipient, role, and reconciliation gates are designed.", state: "roadmap" },
  { family: "Payment Experience", summary: "Inventory checkout presentation and regional payment methods after their consent and security boundaries are qualified.", state: "roadmap" },
  { family: "Referenced Payouts", summary: "Evaluate transaction-linked payouts with recipient verification and replay-safe recovery.", state: "roadmap" },
  { family: "Reports", summary: "Ingest payment, fee, balance, payout, and dispute reports as dated source evidence.", state: "roadmap" },
];
type PayPalSandboxIdentityStatus = {
  check_id: string;
  checked_at: string;
  account_reference: string;
  account_type: "PERSONAL" | "BUSINESS" | "PREMIER";
  verified_account: boolean;
  evidence_sha256: string;
};
type PayPalSandboxIdentitySnapshot = {
  configured: boolean;
  redirect_configured: boolean;
  callback_url?: string;
  ledger_quarantined: boolean;
  status?: PayPalSandboxIdentityStatus;
};
type PayPalDraftCapabilityStatus = {
  configured: boolean;
  linked_account: boolean;
  capability: "invoice.draft.create";
  environment: "sandbox";
  active: boolean;
  grant_id?: string;
  account_reference?: string;
  identity_check_id?: string;
  evidence_sha256?: string;
  granted_at?: string;
  revoked_at?: string;
};
type PayPalSandboxIdentityLinkStart = { authorization_url: string; callback_url: string };
type PayPalNextStep = {
  status: "checking" | "owner_action" | "engineering" | "blocked" | "ready";
  title: string;
  detail: string;
  targetID?: string;
  actionLabel?: string;
};
type PayPalNextStepInput = {
  isolationLoaded: boolean;
  isolationQualified: boolean;
  scopeConfigured: boolean;
  scopeLoaded: boolean;
  scopeStatus: PayPalSandboxScopeStatus | null;
  scopeError: string;
  identityConfigured: boolean;
  identityRedirectConfigured: boolean;
  identityCallbackURL: string;
  identityReturnURLConfirmed: boolean;
  identityLedgerQuarantined: boolean;
  identityLoaded: boolean;
  identityStatus: PayPalSandboxIdentityStatus | null;
  identityError: string;
  invoiceReadCheckLoaded: boolean;
  invoiceReadCheckStatus: PayPalSandboxInvoiceReadCheckStatus | null;
  invoiceReadCheckError: string;
  readiness: DispatchReadiness | null;
  readinessError: string;
};

function getPayPalNextStep(input: PayPalNextStepInput): PayPalNextStep {
  if (input.identityLedgerQuarantined) {
    return {
      status: "blocked",
      title: "Sandbox identity checks are paused",
      detail: "The local execution ledger is quarantined. Keep it intact for recovery review; connected-account checks and provider actions stay unavailable.",
    };
  }
  if (!input.isolationLoaded) {
    return {
      status: "checking",
      title: "Checking the host trust boundary",
      detail: "BHG is reading local qualification readiness. The app does not load PayPal credentials while this check runs.",
    };
  }
  if (!input.isolationQualified) {
    return {
      status: "engineering",
      title: "Qualify the same-user process boundary first",
      detail: "This unpackaged build cannot isolate another process running as the same operating-system user. It does not read PayPal credentials, and all external PayPal routes and new account-bound capability grants stay disabled until this host passes its platform-specific qualification.",
      targetID: "paypal-qualification",
      actionLabel: "Review the isolation blocker",
    };
  }
  if (input.readinessError) {
    return {
      status: "blocked",
      title: "Execution readiness could not be refreshed",
      detail: `${input.readinessError} Provider draft creation remains locked.`,
    };
  }
  if (!input.scopeLoaded || !input.identityLoaded || !input.readiness) {
    return {
      status: "checking",
      title: "Checking PayPal setup",
      detail: "BHG is reading saved local receipts and the six independent gates. PayPal credentials are not loaded in this build.",
    };
  }
  if (input.scopeError) {
    return {
      status: "blocked",
      title: "Sandbox app-scope status needs attention",
      detail: input.scopeError,
      targetID: "paypal-scope-title",
      actionLabel: "Review app access",
    };
  }
  if (!input.scopeConfigured || !input.identityConfigured) {
    return {
      status: "owner_action",
      title: "Prepare the qualified PayPal broker",
      detail: "Account setup is unavailable in this unpackaged build. After the active host boundary and private credential store qualify, configure Sandbox credentials through the host adapter; this workbench has no .env setup path.",
      targetID: "paypal-qualification",
      actionLabel: "Review isolation blocker",
    };
  }
  if (!input.scopeStatus) {
    return {
      status: "owner_action",
      title: "Check PayPal Sandbox app scopes",
      detail: "Use the consent checkbox below to request a short-lived OAuth token and save the invoice-read and invoice-manage (readwrite) scope result. PayPal uses invoice-manage for create, update, delete, send, and payment-record endpoints; BHG currently exposes only the gated draft-create path. This check does not create an invoice.",
      targetID: "paypal-scope-title",
      actionLabel: "Go to app-scope check",
    };
  }
  const missingScopes = [
    ...(!input.scopeStatus.invoice_read ? ["invoice read"] : []),
    ...(!input.scopeStatus.invoice_manage ? ["invoice manage (readwrite)"] : []),
  ];
  if (missingScopes.length > 0) {
    return {
      status: "owner_action",
      title: "Resolve the missing PayPal app scopes",
      detail: `The latest receipt is missing ${missingScopes.join(" and ")}. Update the Sandbox app settings, then run the explicit scope check again. App scopes alone do not verify merchant authority.`,
      targetID: "paypal-scope-title",
      actionLabel: "Review app access",
    };
  }
  if (!input.identityRedirectConfigured) {
    return {
      status: "owner_action",
      title: "Register the connected-account return URL",
      detail: "After the packaged broker and same-user boundary qualify, configure the exact local return URL through its setup flow and register it in the PayPal Sandbox app. This unpackaged workbench has no .env setup path.",
      targetID: "paypal-identity-title",
      actionLabel: "Open account setup",
    };
  }
  if (!input.identityReturnURLConfirmed) {
    return {
      status: "owner_action",
      title: "Confirm the exact return URL is registered",
      detail: "After adding the URL shown below to the Sandbox app's Log in with PayPal settings, confirm that exact URL here. BHG will ask for account identity only; this is not invoice permission.",
      targetID: "paypal-identity-title",
      actionLabel: "Review account setup",
    };
  }
  if (input.identityError) {
    return {
      status: "blocked",
      title: "The connected-account check needs attention",
      detail: input.identityError,
      targetID: "paypal-identity-title",
      actionLabel: "Review account check",
    };
  }
  if (!input.identityStatus) {
    return {
      status: "owner_action",
      title: "Check the connected Sandbox account",
      detail: "With the return URL registered, give separate consent to read the account reference, account type, and verified-account flag. No invoice or customer data is sent.",
      targetID: "paypal-identity-title",
      actionLabel: "Check account identity",
    };
  }
  if (!input.invoiceReadCheckLoaded) {
    return {
      status: "checking",
      title: "Checking invoice-read evidence",
      detail: "BHG is loading the last read-only Sandbox endpoint check. No invoice action is running.",
      targetID: "paypal-invoice-read-check",
    };
  }
  if (input.invoiceReadCheckError) {
    return {
      status: "blocked",
      title: "Invoice-read evidence could not be loaded",
      detail: input.invoiceReadCheckError,
      targetID: "paypal-invoice-read-check",
      actionLabel: "Review invoice-read check",
    };
  }
  if (!input.invoiceReadCheckStatus) {
    return {
      status: "owner_action",
      title: "Check PayPal invoice-read access",
      detail: "Give separate consent for a one-item search using a generated synthetic invoice number. BHG keeps only a redacted result; this does not qualify merchant identity or draft creation.",
      targetID: "paypal-invoice-read-check",
      actionLabel: "Review read-only check",
    };
  }
  if (!input.invoiceReadCheckStatus.endpoint_accessible) {
    return {
      status: "owner_action",
      title: "Resolve PayPal invoice-read access",
      detail: "The latest provider request was denied. Review the current app permissions, then run a new consented check. Draft creation remains locked.",
      targetID: "paypal-invoice-read-check",
      actionLabel: "Review read-only check",
    };
  }
  if (input.invoiceReadCheckStatus.probe_matched_existing_invoice) {
    return {
      status: "owner_action",
      title: "The synthetic search number matched an invoice",
      detail: "BHG discarded the provider invoice details. Review the check receipt, then run a new synthetic-number check before using this observation.",
      targetID: "paypal-invoice-read-check",
      actionLabel: "Review read-only check",
    };
  }
  const nextGate = input.readiness.gates.find((gate) => gate.status !== "qualified" && gate.next_action_owner === "owner")
    ?? input.readiness.gates.find((gate) => gate.status !== "qualified");
  if (nextGate) {
    const ownerAction = nextGate.next_action_owner === "owner";
    const allowedTarget = nextGate.action_target_id === "paypal-scope-title" || nextGate.action_target_id === "paypal-identity-title" || nextGate.action_target_id === "paypal-draft-capability-title" || nextGate.action_target_id === "paypal-qualification";
    return {
      status: ownerAction ? "owner_action" : "engineering",
      title: ownerAction ? `Your next step: ${nextGate.label}` : `Next: qualify ${nextGate.label.toLowerCase()}`,
      detail: ownerAction
        ? nextGate.next_action ?? nextGate.reason
        : `${nextGate.next_action ?? nextGate.reason} Provider draft creation remains locked.`,
      targetID: allowedTarget ? nextGate.action_target_id : "paypal-readiness",
      actionLabel: allowedTarget ? nextGate.action_target_text ?? "Open PayPal setup" : "Review all six gates",
    };
  }
  if (!input.readiness.provider_writes_enabled) {
    return {
      status: "engineering",
      title: "Trusted execution qualification remains",
      detail: "The readiness snapshot still disables provider draft creation. BHG must connect trusted evaluators and retain gate-specific qualification evidence before any draft operation can run.",
      targetID: "paypal-readiness",
      actionLabel: "Review all six gates",
    };
  }
  return {
    status: "ready",
    title: "Draft prerequisites report qualified",
    detail: "This preview screen still cannot reserve, approve, or dispatch an invoice. Sending and payment recording remain separate operations.",
    targetID: "paypal-readiness",
    actionLabel: "Review readiness",
  };
}

function openReadinessTarget(event: MouseEvent<HTMLAnchorElement>) {
  const target = document.getElementById(event.currentTarget.hash.slice(1));
  if (target instanceof HTMLDetailsElement) target.open = true;
}
type ExecutionActivity = {
  operation_id: string;
  operation_type: string;
  environment: string;
  currency_code: string;
  currency_exponent: number;
  total_minor: string;
  authorization_status: string;
  execution_status: string;
  synthetic_only_confirmed: boolean;
  payload_sha256: string;
  created_at: string;
  updated_at: string;
  approval_at?: string;
  approval_expires_at?: string;
  attempt_status?: string;
  attempt_started_at?: string;
  attempt_updated_at?: string;
  observation_kind?: string;
  observation_at?: string;
  receipt_id?: string;
  receipt_sha256?: string;
  receipt_at?: string;
};
type ExecutionActivitySnapshot = { operations: ExecutionActivity[]; read_only: boolean; limit: number };
type PayPalDraftReservationReceipt = {
  operation_id: string;
  invoice_number: string;
  payload_sha256: string;
  evidence_sha256: string;
  policy_id: string;
  policy_version: number;
  authorization_status: string;
  execution_status: string;
  synthetic_only_confirmed: boolean;
  reserved_at: string;
  approval_created: boolean;
  provider_contacted: boolean;
};
type PayPalDraftReview = {
  operation_id: string;
  operation_type: string;
  environment: string;
  account_reference: string;
  payload_sha256: string;
  payload: PayPalDraftPayload;
  evidence_sha256: string;
  evidence: Array<{
    assertion_id: string;
    version: number;
    project_id: string;
    agreement_id: string;
    predicate: string;
    value: string;
    valid_from?: string;
    valid_until?: string;
    source_id: string;
    source_sha256: string;
    span_start_byte: number;
    span_end_byte: number;
    quote: string;
  }>;
  policy_id: string;
  policy_version: number;
  authorization_status: string;
  execution_status: string;
  synthetic_only_confirmed: boolean;
  created_at: string;
  approval_status: string;
  approval_expires_at?: string;
  can_approve: boolean;
  approval_blockers: string[];
  dispatch_readiness: DispatchReadiness;
  provider_writes_enabled: boolean;
  read_only: boolean;
};
type PayPalDraftApprovalOptions = {
  ceremony_id: string;
  action: OwnerActionOptions["action"];
  action_sha256: string;
  options: { publicKey: WebAuthnRequestOptionsJSON };
  payload: PayPalDraftPayload;
  evidence: PayPalDraftReview["evidence"];
  expires_at: string;
};
type PayPalDraftApprovalReceipt = {
  operation_id: string;
  approval_id: string;
  authorization_status: string;
  execution_status: string;
  created_at: string;
  expires_at: string;
  provider_contacted: boolean;
  dispatch_readiness: DispatchReadiness;
};
type ExactActionApprovalReadiness = {
  operation_id: string;
  status: "current" | "missing" | "expired" | "revoked" | "stale" | "consumed" | "mismatched" | "unverified";
  current: boolean;
  owner_proof_verified: boolean;
  approval_id?: string;
  approved_at?: string;
  expires_at?: string;
  checked_at: string;
  blockers: string[];
  read_only: boolean;
  provider_writes_enabled: boolean;
};
type ExecutionReceiptVerification = { verified: boolean; receipts_checked: number; history_events_checked: number; source_scope_classifications_checked: number; synthetic_session_sources_checked: number; synthetic_session_assertions_checked: number; source_extraction_events_checked: number; approvals_checked: number; terminal_attempts_without_receipts: number; read_only: boolean };
type MCPAccessRequest = {
  id: string;
  tool: string;
  item_id: string;
  purpose: string;
  principal: string;
  principal_verified: boolean;
  destination: string;
  retention: { bhg: string; mcp_host: string; model_provider: string };
  fields: string[];
  source_session_id: string;
  source_revision: number;
  source_version: number;
  content_sha256: string;
  status: "pending" | "approved" | "denied" | "revoked" | "consumed" | "expired";
  created_at: string;
  expires_at: string;
  approved_at?: string;
  consumed_at?: string;
  revoked_at?: string;
};
type MCPAccessRequestView = {
  request: MCPAccessRequest;
  egress_preview: {
    policy_version: string;
    destination: string;
    retention: { bhg: string; mcp_host: string; model_provider: string };
    purpose: string;
    fields: string[];
    receipt_fields: string[];
    scope: string;
    excluded_fields: string[];
    redacted_fields: string[];
    execution_target: {
      location: string;
      host_os: string;
      host_architecture: string;
      status: string;
      owner_presence_required: boolean;
      required_capabilities: Array<{ code: string; status: string; needed_for: string }>;
      paired_device_approval: string;
      remote_execution: string;
    };
    release_status: string;
    release_reason: string;
    provider_dispatch_performed: boolean;
  };
  preview?: { item_id: string; kind: "note" | "plan"; version: { number: number; title: string; body: string; topic?: string; valid_from?: string; valid_until?: string; saved_at: string } };
  source_current: boolean;
};
type MCPAccessRequestSnapshot = { requests: MCPAccessRequestView[]; read_only: boolean; sensitive_preview_available: boolean };
type ScrollResearchTool = { name: string; title: string; description: string; needs_input: boolean; dry_run_only: boolean };
type ScrollResearchStatus = {
  configured: boolean;
  read_service_configured: boolean;
  plan_service_configured: boolean;
  plan_token_available: boolean;
  target_details: string;
  execution: string;
  mcp_connection: string;
  tools: ScrollResearchTool[];
  setup_requirements: string[];
  readiness_disclaimer: string;
};
type ScrollResearchResult = { tool: string; trust: "untrusted-research-source-data"; is_error?: boolean; data: unknown };
type ContextPacketPreview = {
  schema_version: string;
  purpose: string;
  effective_date?: string;
  included_source_ids: string[];
  included_assertion_ids: string[];
  excluded_sources: { source_id: string; filename: string; byte_length: number; version_sha256: string; reason: string }[];
  payload_bytes: number;
  payload_sha256: string;
  payload_json: string;
};
type ContextAssertionSelection = { assertion_id: string; assertion_version: number };
type SourceSelection = { start: number; end: number };
type WorkbenchPanel = "roadmap" | "evidence" | "continuity" | "gmail" | "context" | "watch" | "dream" | "models" | "paypal" | "agents" | "mcp";
type RoadmapStatus = "active" | "owner_action" | "next_dependency" | "roadmap";
type RoadmapTrack = {
  id: string;
  phase: string;
  title: string;
  status: RoadmapStatus;
  summary: string;
  nextStep: string;
  owner: string;
  target?: Exclude<WorkbenchPanel, "roadmap">;
};
type RoadmapReviewDetail = {
  artifact: string;
  digest?: string;
  state: string;
  decision: string;
  scope: string;
};
type RoadmapReviewQueueItem = {
  state: "OWNER REVIEW" | "NOVEMBER 11 CHECKPOINT" | "ON CANDIDATE" | "ENGINEERING FIRST";
  title: string;
  detail: string;
  trackId?: string;
};
const roadmapReviewDetails: Record<string, RoadmapReviewDetail> = {
  "p0-acceptance": {
    artifact: "docs/evidence/p0/2026-11-05-owner-review-packet-v1.4.md",
    digest: "161a5806b3396fa42119b0491b4f4774b0649f4648ef8a64e3f26caa40999a4f",
    state: "ENGINEERING FIRST · NOT ADOPTED",
    decision: "Candidate v1.4 corrects the APPROVAL-007 API test target, but five blocked contracts and 12 partial rows remain. Engineering must close those gaps before asking for packet adoption. The adopted v0.6 index, frozen manifest, and separate model-oracle review remain unchanged. Adoption will not authorize mapped test execution by itself.",
    scope: "Candidate v1.4 binds the 50-row active-spec audit, independent synthetic oracle drafts, proposed test map, and exact APPROVAL-007 correction. It preserves owner choices and the separate 52-case model corpus. All rows remain NOT_TESTED; no mapped P0 test is registered and no provider call occurred.",
  },
  "model-qualification": {
    artifact: "docs/evidence/model-evaluation/V3-ORACLE-REVIEW-PACKET.md",
    digest: V3_MODEL_ORACLE_CORPUS_SHA256,
    state: "OWNER REVIEW OPEN · NOT ADOPTED",
    decision: "Review each synthetic source, expected fact or abstention, and exact quote; request edits or adopt the exact corpus digest before qualification.",
    scope: "The packet covers all 52 cases and 47 proposed facts. It highlights effective-date/supersession, unit, year-only date, and completeness questions. Existing reports are exploratory and predate scorer hardening.",
  },
};
const roadmapReviewQueue: RoadmapReviewQueueItem[] = [
  {
    state: "ENGINEERING FIRST",
    title: "P0 acceptance packet · candidate v1.4",
    detail: "Candidate v1.4 SHA-256 161a5806b3396fa42119b0491b4f4774b0649f4648ef8a64e3f26caa40999a4f is structurally verified and corrects the APPROVAL-007 API test target. Five blocked contracts and 12 partial rows still need engineering closure before owner adoption is requested. The adopted v0.6 index and frozen 50-row manifest are unchanged; all cases remain NOT_TESTED and no mapped suite is authorized.",
    trackId: "p0-acceptance",
  },
  {
    state: "OWNER REVIEW",
    title: "Local-model oracle · v3 corpus",
    detail: `Review all 52 synthetic cases and 47 proposed facts, then adopt or request revision of SHA-256 ${V3_MODEL_ORACLE_CORPUS_SHA256}. Existing model results are exploratory; adoption alone does not qualify a model.`,
    trackId: "model-qualification",
  },
  {
    state: "ENGINEERING FIRST",
    title: "Storage engine and recovery policy",
    detail: "Storage engineering proceeds alongside the PayPal vertical using synthetic data and stable interfaces. Keep real-data persistence disabled until Windows key ownership, same-user isolation, encrypted backup, restore quarantine, deletion, and recovery gates qualify. The current candidate is not a product vault.",
    trackId: "storage-continuity",
  },
  {
    state: "NOVEMBER 11 CHECKPOINT",
    title: "Kiroween rules, provenance, and eligibility",
    detail: "Engineering assembles the evidence; Owner decides whether the project can support an eligibility claim and a later public-release transition. The repository remains private and no submission or publication is authorized by this checkpoint alone.",
    trackId: "parallel-release",
  },
  {
    state: "ON CANDIDATE",
    title: "Third-party code or asset intake · R-031",
    detail: "Review each specific repository, revision, file, license, notice, rights basis, and prior-work eligibility before copying it. This is case by case; a candidate must exist before an intake decision is due.",
  },
  {
    state: "ENGINEERING FIRST",
    title: "P0 semantic closure",
    detail: "Separate project and agreement identities are implemented. The Workbench now shows the blocking source, extraction state, scope effect, and next action; classification updates that same preview. Temporal lookup reports unknown, one literal value, or conflicting values without selecting a winner. Date-specific choice and withdrawal events now preserve the exact reviewed claims, but authenticated actor proof, durable protection, operation-gate integration, egress, recovery, readback authority, and same-user protected state remain open. Proposed requirements stay out of the frozen manifest until adopted.",
    trackId: "p0-acceptance",
  },
];
const roadmapTracks: RoadmapTrack[] = [
  {
    id: "paypal-p0",
    phase: "01 · FIRST PRODUCT VERTICAL",
    title: "PayPal draft-only execution",
    status: "active",
    summary: "Sandbox scope observation, consented identity flow, invoice-read probe, session preview, synthetic-only reservation, and UNKNOWN reconciliation exist. Evidence and payload digests are bound in the local review ledger. Durable owner approval, five trusted gate evaluators, and provider dispatch remain unqualified.",
    nextStep: "Finish the signed-package same-user boundary, trusted evaluators, and exact-action approval path. Then the owner supplies merchant identity/role evidence and reviews a bounded Sandbox qualification run. Keep dispatch closed until all six gates qualify; send and payment recording stay outside P0.",
    owner: "Engineering, then owner identity and role review",
    target: "paypal",
  },
  {
    id: "p0-acceptance",
    phase: "02 · ACCEPTANCE EVIDENCE",
    title: "P0 semantics and 50-case campaign",
    status: "active",
    summary: "Candidate v1.4 is structurally verified and corrects the APPROVAL-007 API target. Five blocked contracts and 12 partial rows remain. The adopted index and frozen 50-row manifest are unchanged; the packet is unadopted, all rows are NOT_TESTED, and no mapped P0 tests are registered.",
    nextStep: "Engineering closes the five blocked contracts, partial row proofs, independent oracles, and test mappings. Then present the exact v1.4 digest for adoption and run a fresh preflight; mapped execution stays blocked until adoption and runtime gates pass.",
    owner: "Engineering first; Owner adopts the exact packet after preparation",
  },
  {
    id: "model-qualification",
    phase: "03 · MODEL QUALIFICATION",
    title: "Local model selection",
    status: "owner_action",
    summary: "The 52-case synthetic candidate and model-evaluation UI exist. Current reports are exploratory; no local model is qualified for product use.",
    nextStep: "Review and adopt the oracle corpus, pin its digest, then run three controlled full-suite repetitions plus the cold/warm resource protocol.",
    owner: "Owner: review the expected facts and oracle digest",
    target: "models",
  },
  {
    id: "storage-continuity",
    phase: "04 · STORAGE AND DURABLE MEMORY",
    title: "Windows-first storage and Continuity",
    status: "active",
    summary: "Storage architecture, SQLCipher, Windows key ownership, backup, restore quarantine, deletion, and portability advance alongside PayPal on synthetic data. No candidate is a qualified product vault; real personal persistence remains disabled.",
    nextStep: "Continue engine/key-owner qualification and implement migration, backup/restore quarantine, portable recovery, and rollback-resistant deletion behind stable interfaces. Keep real-data use blocked until the installed Windows boundary passes.",
    owner: "Engineering; owner reviews prepared material tradeoffs and installed acceptance",
  },
  {
    id: "watch-connectors",
    phase: "05 · SOURCES AND CHANGE REVIEW",
    title: "Watch and consented connectors",
    status: "active",
    summary: "Manual session snapshots, comparisons, impact previews, and review holds exist. URL fetching, scheduled checks, durable source tracking, and external connectors are not configured.",
    nextStep: "Build source inventory and impact review after storage and connector-specific read consent are qualified.",
    owner: "Engineering, with owner consent for each source",
    target: "watch",
  },
  {
    id: "agent-runtime",
    phase: "06 · RESUMABLE AGENTS",
    title: "Wake queue to scoped runtime",
    status: "next_dependency",
    summary: "Queue subscribed wakes, then grant one installed local model access to one exact event for quote-validated review suggestions. General agent execution and durable sessions remain open.",
    nextStep: "Pin a qualified local model, then add scoped sessions with visible queued, running, paused, failed, and completed states plus resume and cancellation.",
    owner: "Engineering after model qualification",
    target: "agents",
  },
  {
    id: "mcp",
    phase: "07 · SHARED TOOL SURFACE",
    title: "MCP for Kiro and other assistants",
    status: "active",
    summary: "BHG exposes seventeen bounded tools through one local stdio server, including owner-reviewed synthetic Scroll Research proposals. One current Continuity item can be shared only after visible, one-use owner approval. Provider writes remain unavailable.",
    nextStep: "Run the integrated Scroll Research services from BHG's local core, retain service-connection evidence, then add further protected reads through the same consent and authority gates.",
    owner: "Engineering; Owner reviews the consolidated P0 candidate",
    target: "mcp",
  },
  {
    id: "paypal-portfolio",
    phase: "08 · PAYPAL CAPABILITY EXPANSION",
    title: "Remaining PayPal workflows",
    status: "roadmap",
    summary: "The Workbench inventories the 14 REST families and reports. Beyond partial Invoicing and Identity work, the other families have no integration in this build.",
    nextStep: "After the draft-only invoice path, scope each workflow's account eligibility, permissions, owner role, side effects, recovery, and UI before implementation.",
    owner: "Engineering and owner review per workflow",
    target: "paypal",
  },
  {
    id: "custody-release",
    phase: "09 · PORTABILITY AND CUSTODY",
    title: "Custody, mobile, sync, and person.ai",
    status: "roadmap",
    summary: "Multi-adult custody, paired phones, multi-device sync, and the person.ai platform and portable capsule direction remain future work.",
    nextStep: "Start after storage, consent, identity, and deletion behavior have retained qualification evidence.",
    owner: "Engineering; owner review at product gates",
  },
  {
    id: "parallel-release",
    phase: "PARALLEL · R-030 PRODUCT + KIROWEEN",
    title: "Seasonal presentation and release preparation",
    status: "active",
    summary: "Product development and Kiroween preparation run in parallel. The seasonal editions are present, but the final live screenshot set, demo, provenance and dependency review, and eligibility evidence are not complete. The repository remains private until the PayPal milestone and release gates.",
    nextStep: "Continue the rule and provenance review alongside product work; then capture and verify each seasonal edition and assemble release evidence. Publishing and submission remain owner-controlled.",
    owner: "Engineering for evidence; Owner for eligibility and release decisions",
  },
];
const mcpConfigSnippet = JSON.stringify({
  mcpServers: {
    bhg: {
      command: "go",
      args: ["-C", "<BHG_REPOSITORY_PATH>", "run", "./cmd/bhg", "mcp"],
      disabled: false,
      autoApprove: [],
      disabledTools: [],
    },
  },
}, null, 2);

type InvoiceDraftLine = { id: string; name: string; description: string; quantity: string; unitAmount: string; evidenceIDs: string[]; supportReviewed: boolean };
type InvoiceDraftLineField = "name" | "description" | "quantity" | "unitAmount";
type InvoiceDraftForm = {
  invoiceDate: string;
  currencyCode: string;
  invoicerGivenName: string;
  invoicerSurname: string;
  invoicerBusinessName: string;
  invoicerEmail: string;
  recipientGivenName: string;
  recipientSurname: string;
  recipientEmail: string;
  memo: string;
  items: InvoiceDraftLine[];
  evidenceIDs: string[];
};
type PayPalDraftPayload = {
  detail: {
    invoice_number: string;
    invoice_date: string;
    currency_code: string;
    memo?: string;
    payment_term: { term_type: string };
  };
  invoicer: {
    name: { given_name: string; surname: string };
    email_address: string;
    business_name: string;
  };
  primary_recipients: Array<{
    billing_info: {
      name: { given_name: string; surname: string };
      email_address: string;
    };
  }>;
  items: Array<{
    name: string;
    description?: string;
    quantity: string;
    unit_amount: { currency_code: string; value: string };
    unit_of_measure: string;
  }>;
};
type DraftPreviewResponse = {
  preview: {
    candidate_operation_id: string;
    candidate_invoice_number: string;
    environment: string;
    currency_code: string;
    currency_exponent: number;
    total_minor: string;
    total_amount: string;
    payload_sha256: string;
    payload: PayPalDraftPayload;
    generated_at: string;
    reserved: boolean;
    provider_contacted: boolean;
  };
  execution_target: {
    location: string;
    host_os: string;
    host_architecture: string;
    status: string;
    owner_presence_required: boolean;
    required_capabilities: Array<{
      code: string;
      status: string;
      needed_for: string;
    }>;
    paired_device_approval: string;
    remote_execution: string;
  };
  evidence: Array<{
    assertion_id: string;
    version: number;
    predicate: string;
    value: string;
    source_id: string;
    source_name: string;
    source_sha256: string;
    quote: string;
  }>;
  line_support: Array<{
    line_item_index: number;
    item_name: string;
    owner_reviewed: boolean;
    evidence: Array<{
      assertion_id: string;
      value_marker_status: string;
    }>;
  }>;
  source_frontier_status: "checked" | "incomplete" | "unavailable";
  blocking_sources: Array<{
    source_id: string;
    filename: string;
    extraction_state: "pending" | "failed";
    project_id?: string;
    agreement_id?: string;
    matched_project_id?: string;
    matched_agreement_id?: string;
    scope_effect: string;
    next_action: string;
  }>;
  can_approve: boolean;
  blockers: string[];
};

type ProposalRunState =
  | { status: "idle" | "running" | "cancelling" | "cancelled" | "completed" }
  | { status: "failed"; code: string; message: string };

function proposalNeedsManualValue(proposal: ModelProposal): boolean {
  return proposal.value_check_status !== "markers_match" && proposal.value_check_status !== "no_checkable_markers";
}

const maxSourceBytes = 1 << 20;
const maxLocalAnalysisBytes = 6 << 10;

class APIRequestError extends Error {
  constructor(message: string, readonly status: number, readonly code: string, readonly payload: unknown) {
    super(message);
    this.name = "APIRequestError";
  }
}

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const response = await fetch(url, init);
  const payload = await response.json().catch(() => ({}));
  if (!response.ok) {
    throw new APIRequestError(
      typeof payload?.error === "string" ? payload.error : `Request failed (${response.status})`,
      response.status,
      typeof payload?.error_code === "string" ? payload.error_code : `http_${response.status}`,
      payload,
    );
  }
  return payload as T;
}

function proposalFailureTitle(code: string): string {
  const titles: Record<string, string> = {
    model_timeout: "Local model timed out",
    runtime_unavailable: "Local model runtime unavailable",
    schema_mismatch: "Model output did not match the proposal format",
    incomplete_response: "Model response ended early",
    response_too_large: "Model response exceeded the safety limit",
    runtime_rejected_request: "Ollama rejected the structured request",
    source_too_large: "Selected source exceeds the analysis limit",
    source_changed: "Selected source changed",
    model_unavailable: "Selected model is no longer available",
    grant_inactive: "Source-specific grant is no longer active",
    grant_revoked: "Source-specific grant was revoked",
  };
  return titles[code] ?? "Local analysis could not complete";
}

function byteOffsetAt(text: string, offset: number): number | null {
  const previous = offset > 0 ? text.charCodeAt(offset - 1) : 0;
  const next = offset < text.length ? text.charCodeAt(offset) : 0;
  if (previous >= 0xd800 && previous <= 0xdbff && next >= 0xdc00 && next <= 0xdfff) {
    return null;
  }
  return new TextEncoder().encode(text.slice(0, offset)).length;
}

function prettyTime(value: string) {
  return new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(new Date(value));
}

function prettyExactTime(value: string) {
  return new Intl.DateTimeFormat(undefined, {
    year: "numeric", month: "short", day: "numeric", hour: "numeric", minute: "2-digit", second: "2-digit", timeZoneName: "short",
  }).format(new Date(value));
}

function formatActivityAmount(item: ExecutionActivity) {
  try {
    const minor = BigInt(item.total_minor);
    const exponent = Math.max(0, Math.min(3, item.currency_exponent));
    const scale = 10n ** BigInt(exponent);
    const whole = minor / scale;
    const fraction = (minor % scale).toString().padStart(exponent, "0");
    const localizedWhole = new Intl.NumberFormat(undefined, { maximumFractionDigits: 0 }).format(whole);
    if (exponent === 0) return `${item.currency_code} ${localizedWhole}`;
    const decimal = new Intl.NumberFormat(undefined, { minimumFractionDigits: 1, maximumFractionDigits: 1 })
      .formatToParts(1)
      .find((part) => part.type === "decimal")?.value ?? ".";
    return `${item.currency_code} ${localizedWhole}${decimal}${fraction}`;
  } catch {
    return `${item.currency_code} ${item.total_minor} minor units`;
  }
}

function localDateInputValue() {
  const now = new Date();
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
}

function localDateTimeInputValue() {
  const now = new Date();
  const local = new Date(now.getTime() - now.getTimezoneOffset() * 60_000);
  return local.toISOString().slice(0, 19);
}

function newInvoiceDraftLine(): InvoiceDraftLine {
  return { id: crypto.randomUUID(), name: "", description: "", quantity: "1", unitAmount: "", evidenceIDs: [], supportReviewed: false };
}

function normalizeInvoiceDraftForm(value: unknown): InvoiceDraftForm {
  const form = typeof value === "object" && value !== null && !Array.isArray(value)
    ? value as Record<string, unknown>
    : {};
  const sourceItems = Array.isArray(form.items) ? form.items : [];
  const usedIDs = new Set<string>();
  const items = sourceItems.flatMap((value, index): InvoiceDraftLine[] => {
    if (typeof value !== "object" || value === null || Array.isArray(value)) return [];
    const item = value as Record<string, unknown>;
    const baseID = `recovered-line-${index + 1}`;
    let id = typeof item.id === "string" && item.id.trim() ? item.id : baseID;
    let suffix = 1;
    while (usedIDs.has(id)) id = `${baseID}-${++suffix}`;
    usedIDs.add(id);
    const quantity = typeof item.quantity === "string"
      ? item.quantity
      : typeof item.quantity === "number" && Number.isSafeInteger(item.quantity)
        ? String(item.quantity)
        : "1";
    return [{
      id,
      name: typeof item.name === "string" ? item.name : "",
      description: typeof item.description === "string" ? item.description : "",
      quantity,
      unitAmount: typeof item.unitAmount === "string" ? item.unitAmount : "",
      evidenceIDs: Array.isArray(item.evidenceIDs)
        ? item.evidenceIDs.filter((evidenceID): evidenceID is string => typeof evidenceID === "string")
        : [],
      supportReviewed: item.supportReviewed === true,
    }];
  });
  const currencies = ["USD", "CAD", "EUR", "GBP", "JPY"];

  return {
    invoiceDate: typeof form.invoiceDate === "string" ? form.invoiceDate : localDateInputValue(),
    currencyCode: typeof form.currencyCode === "string" && currencies.includes(form.currencyCode) ? form.currencyCode : "USD",
    invoicerGivenName: typeof form.invoicerGivenName === "string" ? form.invoicerGivenName : "",
    invoicerSurname: typeof form.invoicerSurname === "string" ? form.invoicerSurname : "",
    invoicerBusinessName: typeof form.invoicerBusinessName === "string" ? form.invoicerBusinessName : "",
    invoicerEmail: typeof form.invoicerEmail === "string" ? form.invoicerEmail : "",
    recipientGivenName: typeof form.recipientGivenName === "string" ? form.recipientGivenName : "",
    recipientSurname: typeof form.recipientSurname === "string" ? form.recipientSurname : "",
    recipientEmail: typeof form.recipientEmail === "string" ? form.recipientEmail : "",
    memo: typeof form.memo === "string" ? form.memo : "",
    items: items.length > 0 ? items : [{
      id: "recovered-line-1",
      name: "",
      description: "",
      quantity: "1",
      unitAmount: "",
      evidenceIDs: [],
      supportReviewed: false,
    }],
    evidenceIDs: Array.isArray(form.evidenceIDs)
      ? form.evidenceIDs.filter((evidenceID): evidenceID is string => typeof evidenceID === "string")
      : [],
  };
}

function assertionStateForDate(assertion: Assertion, assertions: Assertion[], date: string, retractedIDs: Set<string> = new Set()): "inactive" | "current" | "superseded" | "conflict" {
  if (retractedIDs.has(assertion.id)) return "inactive";
  if ((assertion.valid_from && date < assertion.valid_from) || (assertion.valid_until && date >= assertion.valid_until)) return "inactive";
  const scope = assertionScopeKey(assertion.project_id, assertion.agreement_id);
  const active = assertions.filter((candidate) => {
    const candidateScope = assertionScopeKey(candidate.project_id, candidate.agreement_id);
    return !retractedIDs.has(candidate.id) && candidateScope === scope && candidate.predicate.toLowerCase() === assertion.predicate.toLowerCase() &&
      (!candidate.valid_from || date >= candidate.valid_from) && (!candidate.valid_until || date < candidate.valid_until);
  });
  const byID = new Map(assertions.filter((candidate) => !retractedIDs.has(candidate.id)).map((candidate) => [candidate.id, candidate]));
  const activeIDs = new Set(active.map((candidate) => candidate.id));
  const supersededIDs = new Set<string>();
  for (const candidate of active) {
    let targetID = candidate.supersedes_assertion_id;
    const visited = new Set<string>();
    while (targetID && !visited.has(targetID)) {
      visited.add(targetID);
      if (activeIDs.has(targetID)) supersededIDs.add(targetID);
      targetID = byID.get(targetID)?.supersedes_assertion_id;
    }
  }
  const current = active.filter((candidate) => !supersededIDs.has(candidate.id));
  const distinctValues = new Set(current.map((candidate) => candidate.value.trim()));
  if (distinctValues.size > 1) return "conflict";
  return current.some((candidate) => candidate.id === assertion.id) ? "current" : "superseded";
}

function assertionScopeKey(projectID?: string, agreementID?: string): string {
  return JSON.stringify([projectID ?? "", agreementID ?? ""]);
}

type WebAuthnCreationOptionsJSON = Omit<PublicKeyCredentialCreationOptions, "challenge" | "user" | "excludeCredentials"> & {
  challenge: string;
  user: Omit<PublicKeyCredentialUserEntity, "id"> & { id: string };
  excludeCredentials?: Array<Omit<PublicKeyCredentialDescriptor, "id"> & { id: string }>;
};
type WebAuthnRequestOptionsJSON = Omit<PublicKeyCredentialRequestOptions, "challenge" | "allowCredentials"> & {
  challenge: string;
  allowCredentials?: Array<Omit<PublicKeyCredentialDescriptor, "id"> & { id: string }>;
};
type OwnerRegistrationOptions = { ceremony_id: string; options: { publicKey: WebAuthnCreationOptionsJSON } };
type OwnerActionOptions = {
  ceremony_id: string;
  action: {
    action_id: string;
    operation: string;
    account_identity: string;
    payload_sha256: string;
    evidence_sha256: string;
    policy_id: string;
    policy_version: number;
  };
  options: { publicKey: WebAuthnRequestOptionsJSON };
  payload: Record<string, unknown>;
  evidence: Record<string, unknown>;
  expires_at: string;
};
type OwnerCredentialRecoveryOptions = Pick<OwnerActionOptions, "ceremony_id" | "action" | "options" | "expires_at"> & {
  credential_count: number;
  credential_fingerprints: string[];
};
type ProtectedSyntheticActionStatus = {
  action_id: string;
  payload: Record<string, unknown>;
  evidence: Record<string, unknown>;
  recorded_at: string;
};
type OwnerVerificationStatus = {
  available: boolean;
  enrolled: boolean;
  rp_id?: string;
  origin?: string;
  synthetic_action_completed: boolean;
  synthetic_action?: ProtectedSyntheticActionStatus;
};
type SerializedPublicKeyCredential = {
  id: string;
  rawId: string;
  type: string;
  authenticatorAttachment: string | null;
  clientExtensionResults: AuthenticationExtensionsClientOutputs;
  response: Record<string, unknown>;
};

function decodeBase64URL(value: string): ArrayBuffer {
  const base64 = value.replaceAll("-", "+").replaceAll("_", "/");
  const binary = window.atob(base64 + "=".repeat((4 - (base64.length % 4)) % 4));
  const bytes = new Uint8Array(binary.length);
  for (let index = 0; index < binary.length; index += 1) bytes[index] = binary.charCodeAt(index);
  return bytes.buffer;
}

function encodeBase64URL(value: ArrayBuffer): string {
  const bytes = new Uint8Array(value);
  let binary = "";
  for (let offset = 0; offset < bytes.length; offset += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(offset, Math.min(offset + 0x8000, bytes.length)));
  }
  return window.btoa(binary).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/u, "");
}

function prepareCreationOptions(value: WebAuthnCreationOptionsJSON): PublicKeyCredentialCreationOptions {
  return {
    ...value,
    challenge: decodeBase64URL(value.challenge),
    user: { ...value.user, id: decodeBase64URL(value.user.id) },
    excludeCredentials: value.excludeCredentials?.map((credential) => ({
      ...credential,
      id: decodeBase64URL(credential.id),
    })),
  };
}

function prepareRequestOptions(value: WebAuthnRequestOptionsJSON): PublicKeyCredentialRequestOptions {
  return {
    ...value,
    challenge: decodeBase64URL(value.challenge),
    allowCredentials: value.allowCredentials?.map((credential) => ({
      ...credential,
      id: decodeBase64URL(credential.id),
    })),
  };
}

function serializePublicKeyCredential(credential: PublicKeyCredential): SerializedPublicKeyCredential {
  const response = credential.response;
  const clientDataJSON = encodeBase64URL(response.clientDataJSON);
  let serializedResponse: Record<string, unknown>;
  if (response instanceof AuthenticatorAttestationResponse) {
    serializedResponse = {
      clientDataJSON,
      attestationObject: encodeBase64URL(response.attestationObject),
      transports: response.getTransports?.() ?? [],
    };
  } else if (response instanceof AuthenticatorAssertionResponse) {
    serializedResponse = {
      clientDataJSON,
      authenticatorData: encodeBase64URL(response.authenticatorData),
      signature: encodeBase64URL(response.signature),
      userHandle: response.userHandle ? encodeBase64URL(response.userHandle) : null,
    };
  } else {
    throw new Error("The authenticator returned an unsupported credential response.");
  }
  return {
    id: credential.id,
    rawId: encodeBase64URL(credential.rawId),
    type: credential.type,
    authenticatorAttachment: credential.authenticatorAttachment,
    clientExtensionResults: credential.getClientExtensionResults(),
    response: serializedResponse,
  };
}

function ownerVerificationFailure(cause: unknown, step: "enrollment" | "action" | "recovery"): string {
  if (cause instanceof DOMException && (cause.name === "NotAllowedError" || cause.name === "AbortError")) {
    return step === "enrollment"
      ? "Enrollment was canceled or timed out. No credential was saved; start setup again when you are ready."
      : step === "recovery"
        ? "Credential recovery was canceled or timed out. No credential was revoked; the challenge expires automatically within two minutes. Recovery requires an active enrolled authenticator; there is no reset without owner verification."
        : "Verification was canceled, timed out, or the authenticator no longer has this credential. No action was saved; prepare a fresh action and verify again. If the enrolled authenticator is unavailable, recovery requires another active enrolled authenticator; there is no reset that bypasses owner verification.";
  }
  if (cause instanceof APIRequestError) {
    if (cause.status === 503) {
      if (step === "recovery") {
        return "BHG could not confirm whether credential recovery finished. Refresh owner status before retrying or enrolling; if the service is unavailable, keep the workflow locked and preserve its data directory.";
      }
      return "BHG could not read the protected owner state. The workflow remains locked. Restart BHG Protected State and retry; if this continues, preserve the service data directory for recovery review and do not delete it.";
    }
    if (step === "action" && cause.status === 409) {
      return "BHG rejected this action because its challenge expired, was already used, no longer matched the preview, or the enrolled credential was unavailable or revoked. Nothing new was saved; prepare a fresh action and verify with an active credential.";
    }
    if (step === "recovery" && cause.status === 409) {
      return "BHG did not authorize this credential recovery or the enrolled credential set changed. Existing credentials and the protected action record were preserved; review current status and start a fresh recovery if appropriate.";
    }
    return cause.message;
  }
  return cause instanceof Error ? cause.message : `Owner ${step} could not complete.`;
}

function OwnerVerificationPanel() {
  const [status, setStatus] = useState<OwnerVerificationStatus | null>(null);
  const [actionOptions, setActionOptions] = useState<OwnerActionOptions | null>(null);
  const [recoveryOptions, setRecoveryOptions] = useState<OwnerCredentialRecoveryOptions | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  async function refreshStatus(preserveError = false): Promise<OwnerVerificationStatus | null> {
    try {
      const next = await requestJSON<OwnerVerificationStatus>("/api/v1/owner-verification/status");
      setStatus(next);
      if (!preserveError) setError("");
      if (next.synthetic_action_completed) setActionOptions(null);
      if (!next.enrolled) setRecoveryOptions(null);
      return next;
    } catch (cause) {
      setStatus(null);
      setError(ownerVerificationFailure(cause, "action"));
      return null;
    }
  }

  useEffect(() => {
    void refreshStatus();
  }, []);

  async function enrollOwnerCredential() {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      if (!window.PublicKeyCredential || !navigator.credentials) {
        throw new Error("This packaged browser does not expose WebAuthn credentials.");
      }
      const options = await requestJSON<OwnerRegistrationOptions>("/api/v1/owner-verification/enrollment/options", { method: "POST" });
      const credential = await navigator.credentials.create({ publicKey: prepareCreationOptions(options.options.publicKey) });
      if (!(credential instanceof PublicKeyCredential)) throw new Error("Windows Hello or the selected security key did not return a public-key credential.");
      await requestJSON("/api/v1/owner-verification/enrollment/complete", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ceremony_id: options.ceremony_id, credential: serializePublicKeyCredential(credential) }),
      });
      setNotice("Owner credential enrolled. General workspace APIs remain locked while qualification continues.");
      await refreshStatus();
    } catch (cause) {
      setError(ownerVerificationFailure(cause, "enrollment"));
      await refreshStatus(true);
    } finally {
      setBusy(false);
    }
  }

  async function prepareProtectedAction() {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const options = await requestJSON<OwnerActionOptions>("/api/v1/owner-verification/synthetic-action/options", { method: "POST" });
      setActionOptions(options);
    } catch (cause) {
      setError(ownerVerificationFailure(cause, "action"));
    } finally {
      setBusy(false);
    }
  }

  async function confirmProtectedAction() {
    if (!actionOptions) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      let credential: Credential | null;
      try {
        credential = await navigator.credentials.get({ publicKey: prepareRequestOptions(actionOptions.options.publicKey) });
        if (!(credential instanceof PublicKeyCredential)) throw new Error("The authenticator did not return a public-key assertion.");
      } catch (cause) {
        let cancellationMessage = "";
        try {
          await requestJSON("/api/v1/owner-verification/synthetic-action/cancel", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ ceremony_id: actionOptions.ceremony_id }),
          });
        } catch {
          cancellationMessage = " BHG could not confirm that the pending challenge was cleared; it expires automatically within two minutes. No assertion was sent.";
        }
        setActionOptions(null);
        setError(ownerVerificationFailure(cause, "action") + cancellationMessage);
        await refreshStatus(true);
        return;
      }
      const record = await requestJSON<ProtectedSyntheticActionStatus>("/api/v1/owner-verification/synthetic-action/complete", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ceremony_id: actionOptions.ceremony_id, assertion: serializePublicKeyCredential(credential) }),
      });
      setActionOptions(null);
      setNotice(`Protected synthetic action saved at ${new Date(record.recorded_at).toLocaleString()}.`);
      await refreshStatus();
    } catch (cause) {
      setActionOptions(null);
      setError(ownerVerificationFailure(cause, "action"));
      const currentStatus = await refreshStatus(true);
      if (currentStatus?.synthetic_action_completed) {
        setError("");
        setNotice("The service recovered the saved result. No second action was executed.");
      }
    } finally {
      setBusy(false);
    }
  }

  async function cancelPreparedAction() {
    if (!actionOptions) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await requestJSON("/api/v1/owner-verification/synthetic-action/cancel", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ceremony_id: actionOptions.ceremony_id }),
      });
      setActionOptions(null);
      setNotice("Action canceled. Its verification challenge was invalidated; nothing was saved.");
    } catch (cause) {
      setActionOptions(null);
      setError("The action preview was closed without sending an assertion. BHG could not confirm challenge cancellation, so the challenge will expire automatically within two minutes.");
    } finally {
      setBusy(false);
    }
  }

  async function prepareCredentialRecovery() {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const options = await requestJSON<OwnerCredentialRecoveryOptions>("/api/v1/owner-verification/credentials/recovery/options", { method: "POST" });
      setRecoveryOptions(options);
    } catch (cause) {
      setError(ownerVerificationFailure(cause, "recovery"));
    } finally {
      setBusy(false);
    }
  }

  async function cancelCredentialRecoveryChallenge(ceremonyID: string) {
    await requestJSON("/api/v1/owner-verification/credentials/recovery/cancel", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ceremony_id: ceremonyID }),
    });
  }

  async function cancelPreparedCredentialRecovery() {
    if (!recoveryOptions) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await cancelCredentialRecoveryChallenge(recoveryOptions.ceremony_id);
      setRecoveryOptions(null);
      setNotice("Credential recovery canceled. The enrolled credentials and protected action record are unchanged.");
    } catch {
      setRecoveryOptions(null);
      setError("BHG could not confirm that recovery was canceled. No assertion was sent; the challenge expires automatically within two minutes. Refresh owner status before trying again.");
    } finally {
      setBusy(false);
    }
  }

  async function confirmCredentialRecovery() {
    if (!recoveryOptions) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      if (!window.PublicKeyCredential || !navigator.credentials) {
        throw new Error("This packaged browser does not expose WebAuthn credentials.");
      }
      let credential: Credential | null;
      try {
        credential = await navigator.credentials.get({ publicKey: prepareRequestOptions(recoveryOptions.options.publicKey) });
        if (!(credential instanceof PublicKeyCredential)) throw new Error("The authenticator did not return a public-key assertion.");
      } catch (cause) {
        let cancellationMessage = "";
        try {
          await cancelCredentialRecoveryChallenge(recoveryOptions.ceremony_id);
        } catch {
          cancellationMessage = " BHG could not confirm challenge cancellation; it expires automatically within two minutes. No assertion was sent.";
        }
        setRecoveryOptions(null);
        setError(ownerVerificationFailure(cause, "recovery") + cancellationMessage);
        await refreshStatus(true);
        return;
      }
      const result = await requestJSON<{ revoked_credential_count: number; reenrollment_available: boolean; recovery_id: string; recorded_at: string }>("/api/v1/owner-verification/credentials/recovery/complete", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ceremony_id: recoveryOptions.ceremony_id, assertion: serializePublicKeyCredential(credential) }),
      });
      setRecoveryOptions(null);
      setNotice(`Recovery ${result.recovery_id} revoked ${result.revoked_credential_count} credential(s). You can now enroll a replacement; the protected action record was preserved.`);
      await refreshStatus();
    } catch (cause) {
      setRecoveryOptions(null);
      setError(ownerVerificationFailure(cause, "recovery"));
      const currentStatus = await refreshStatus(true);
      if (currentStatus && !currentStatus.enrolled) {
        setError("");
        setNotice("The service now reports no active owner credential. Recovery may have committed before the response was interrupted. Do not repeat it; review the service status, then enroll a replacement if intended.");
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="wb-card wb-owner-verification" aria-labelledby="wb-owner-verification-title">
      <div className="wb-card-heading">
        <div><span className="wb-overline">FIRST PROTECTED WORKFLOW</span><h3 id="wb-owner-verification-title">Owner verification and recovery</h3></div>
        <span className="wb-roadmap-current">PROVIDER WRITES OFF</span>
      </div>
      {!status ? error ? (
        <div className="wb-owner-state-recovery" role="alert">
          <strong>Protected owner state is unavailable.</strong>
          <p>{error}</p>
          <button className="wb-button secondary" type="button" onClick={() => void refreshStatus()} disabled={busy}>Retry owner status</button>
        </div>
      ) : <p role="status">Checking the service-owned verification store…</p> : !status.available ? (
        <p role="status">Owner verification is available only through the installed BHG broker and service. This development runtime stays locked.</p>
      ) : (
        <>
          <p>Owner credential: <strong>{status.enrolled ? "enrolled" : "not enrolled"}</strong> · protected synthetic record: <strong>{status.synthetic_action_completed ? "recovered" : "not yet written"}</strong></p>
          {status.rp_id && <p className="wb-fineprint">Relying party {status.rp_id}. The OS authenticator must require user verification.</p>}
          {!status.enrolled && !actionOptions && !recoveryOptions && <button className="wb-button primary" type="button" onClick={() => void enrollOwnerCredential()} disabled={busy}>{busy ? "Waiting for authenticator…" : "Set up Windows Hello or a security key"}</button>}
          {status.enrolled && !status.synthetic_action_completed && !actionOptions && !recoveryOptions && <button className="wb-button primary" type="button" onClick={() => void prepareProtectedAction()} disabled={busy}>{busy ? "Preparing exact action…" : "Prepare protected synthetic workflow"}</button>}
          {status.enrolled && !actionOptions && !recoveryOptions && <button className="wb-button secondary" type="button" onClick={() => void prepareCredentialRecovery()} disabled={busy}>{busy ? "Preparing credential recovery…" : "Review credential replacement"}</button>}
          {actionOptions && !status.synthetic_action_completed && (
            <div className="wb-owner-action-preview">
              <p><strong>Review this exact action before approving it in Windows Hello.</strong></p>
              <dl>
                <div><dt>Action</dt><dd>{actionOptions.action.action_id}</dd></div>
                <div><dt>Operation</dt><dd>{actionOptions.action.operation}</dd></div>
                <div><dt>Target</dt><dd>{actionOptions.action.account_identity}</dd></div>
                <div><dt>Payload SHA-256</dt><dd>{actionOptions.action.payload_sha256}</dd></div>
                <div><dt>Evidence SHA-256</dt><dd>{actionOptions.action.evidence_sha256}</dd></div>
                <div><dt>Policy</dt><dd>{actionOptions.action.policy_id} v{actionOptions.action.policy_version}</dd></div>
                <div><dt>Challenge expires</dt><dd>{new Date(actionOptions.expires_at).toLocaleTimeString()}</dd></div>
              </dl>
              <pre>{JSON.stringify({ payload: actionOptions.payload, evidence: actionOptions.evidence }, null, 2)}</pre>
              <button className="wb-button primary" type="button" onClick={() => void confirmProtectedAction()} disabled={busy}>{busy ? "Waiting for owner verification…" : "Confirm with Windows Hello"}</button>
              <button className="wb-button secondary" type="button" onClick={() => void cancelPreparedAction()} disabled={busy}>Cancel</button>
            </div>
          )}
          {recoveryOptions && status.enrolled && (
            <div className="wb-owner-action-preview">
              <p><strong>Review the exact credentials to revoke.</strong> This requires a fresh Windows Hello or security-key verification from an active enrolled credential. It does not change the protected synthetic action record.</p>
              <dl>
                <div><dt>Action</dt><dd>{recoveryOptions.action.action_id}</dd></div>
                <div><dt>Operation</dt><dd>{recoveryOptions.action.operation}</dd></div>
                <div><dt>Target</dt><dd>{recoveryOptions.action.account_identity}</dd></div>
                <div><dt>Credential count</dt><dd>{recoveryOptions.credential_count}</dd></div>
                <div><dt>Payload SHA-256</dt><dd>{recoveryOptions.action.payload_sha256}</dd></div>
                <div><dt>Evidence SHA-256</dt><dd>{recoveryOptions.action.evidence_sha256}</dd></div>
                <div><dt>Policy</dt><dd>{recoveryOptions.action.policy_id} v{recoveryOptions.action.policy_version}</dd></div>
                <div><dt>Challenge expires</dt><dd>{new Date(recoveryOptions.expires_at).toLocaleTimeString()}</dd></div>
              </dl>
              <ul className="wb-owner-fingerprint-list">{recoveryOptions.credential_fingerprints.map((fingerprint) => <li key={fingerprint}><code>{fingerprint}</code></li>)}</ul>
              <p className="wb-fineprint">If the enrolled authenticator is lost or unavailable, this recovery action cannot bypass it. No service reset path is exposed.</p>
              <button className="wb-button primary" type="button" onClick={() => void confirmCredentialRecovery()} disabled={busy}>{busy ? "Waiting for owner verification…" : "Verify and revoke this credential set"}</button>
              <button className="wb-button secondary" type="button" onClick={() => void cancelPreparedCredentialRecovery()} disabled={busy}>Cancel recovery</button>
            </div>
          )}
          {status.synthetic_action && <div className="wb-owner-action-preview" role="status"><strong>Recovered protected record</strong><pre>{JSON.stringify(status.synthetic_action, null, 2)}</pre></div>}
        </>
      )}
      {status && error && <p className="wb-alert error" role="alert">{error}</p>}
      {notice && <p className="wb-alert success" role="status">{notice}</p>}
      <p className="wb-fineprint">This single built-in synthetic action does not unlock Continuity, imported documents, PayPal drafts, invoice sending, payment recording, or any provider write. Its receipt is stored under the restricted LocalService data root. Credential replacement requires fresh verification with an active enrolled authenticator; there is no reset that bypasses owner verification.</p>
    </section>
  );
}

export default function Workbench() {
  const [today, setToday] = useState(() => new Date());
  const [activePanel, setActivePanel] = useState<WorkbenchPanel | null>(null);
  const [restorePreviewOpen, setRestorePreviewOpen] = useState(false);
  const [syntheticPassportOpen, setSyntheticPassportOpen] = useState(false);
  const [persistentPassportOpen, setPersistentPassportOpen] = useState(false);
  const [passportCorrectionRecoveryOpen, setPassportCorrectionRecoveryOpen] = useState(false);
  const [familySharingOpen, setFamilySharingOpen] = useState(false);
  const [familyDeviceApprovalOpen, setFamilyDeviceApprovalOpen] = useState(false);
  const [familyRestorePreviewOpen, setFamilyRestorePreviewOpen] = useState(false);
  const [gmailModelReviewDraft, setGmailModelReviewDraft] = useState<GmailModelReviewDraft | null>(null);
  const [mcpConfigCopied, setMcpConfigCopied] = useState(false);
  const [mcpConfigCopyError, setMcpConfigCopyError] = useState("");
  const [mcpAccessRequests, setMcpAccessRequests] = useState<MCPAccessRequestView[]>([]);
  const [mcpResearchProposalsOpen, setMcpResearchProposalsOpen] = useState(false);
  const [mcpAccessRequestsLoaded, setMcpAccessRequestsLoaded] = useState(false);
  const [mcpAccessRequestsBusy, setMcpAccessRequestsBusy] = useState(false);
  const [mcpAccessRequestsError, setMcpAccessRequestsError] = useState("");
  const [mcpAccessDecisionBusyID, setMcpAccessDecisionBusyID] = useState("");
  const [mcpAccessDecisionNotice, setMcpAccessDecisionNotice] = useState("");
  const [scrollResearchStatus, setScrollResearchStatus] = useState<ScrollResearchStatus | null>(null);
  const [scrollResearchStatusBusy, setScrollResearchStatusBusy] = useState(false);
  const [scrollResearchStatusError, setScrollResearchStatusError] = useState("");
  const [scrollResearchTool, setScrollResearchTool] = useState("bhg_research_overview");
  const [scrollResearchScroll, setScrollResearchScroll] = useState("");
  const [scrollResearchQuery, setScrollResearchQuery] = useState("");
  const [scrollResearchKind, setScrollResearchKind] = useState("");
  const [scrollResearchLimit, setScrollResearchLimit] = useState("10");
  const [scrollResearchAction, setScrollResearchAction] = useState("");
  const [scrollResearchParams, setScrollResearchParams] = useState("{}");
  const [scrollResearchRoute, setScrollResearchRoute] = useState("/workbench");
  const [scrollResearchResult, setScrollResearchResult] = useState<ScrollResearchResult | null>(null);
  const [scrollResearchBusy, setScrollResearchBusy] = useState(false);
  const [scrollResearchError, setScrollResearchError] = useState("");
  const [selectedAgentID, setSelectedAgentID] = useState("");
  const [agentRuntimePanelOpen, setAgentRuntimePanelOpen] = useState(false);
  const [connectorLifecyclePanelOpen, setConnectorLifecyclePanelOpen] = useState(false);
  const [connectorEventReceipts, setConnectorEventReceipts] = useState<ConnectorEventReceipt[]>([]);
  const workspaceRef = useRef<HTMLElement | null>(null);
  const dashboardHeadingRef = useRef<HTMLHeadingElement | null>(null);
  const wasWorkspaceOpenRef = useRef(false);
  const comparisonDetailRequestRef = useRef(0);
  const sourceImpactRequestRef = useRef(0);
  const scrollResearchRequestGeneration = useRef(0);
  async function copyMcpConfig() {
    try {
      await navigator.clipboard.writeText(mcpConfigSnippet);
      setMcpConfigCopied(true);
      setMcpConfigCopyError("");
    } catch {
      setMcpConfigCopied(false);
      setMcpConfigCopyError("Clipboard access is unavailable. Select the JSON below and copy it manually.");
    }
  }
  async function previewContextPacket() {
    if (contextSourceIDs.length === 0 && contextAssertionRefs.length === 0) {
      setContextPacketError("Select exact source text or at least one current owner-accepted assertion.");
      setContextPacket(null);
      return;
    }
    setContextPacketBusy(true);
    setContextPacketError("");
    setContextPacket(null);
    try {
      const packet = await requestJSON<ContextPacketPreview>("/api/v1/context/preview", {
        method: "POST",
        body: JSON.stringify({
          purpose: contextPurpose,
          source_ids: contextSourceIDs,
          ...(contextAssertionRefs.length > 0 ? {
            effective_date: contextEffectiveDate,
            assertions: contextAssertionRefs,
          } : {}),
        }),
      });
      setContextPacket(packet);
    } catch (cause) {
      setContextPacketError(cause instanceof Error ? cause.message : "The exact context packet could not be prepared.");
    } finally {
      setContextPacketBusy(false);
    }
  }
  const [overview, setOverview] = useState<Overview | null>(null);
  const [overviewLoading, setOverviewLoading] = useState(true);
  const [overviewRetryKey, setOverviewRetryKey] = useState(0);
  const [contextPurpose, setContextPurpose] = useState("owner-review");
  const [contextSourceIDs, setContextSourceIDs] = useState<string[]>([]);
  const [contextEffectiveDate, setContextEffectiveDate] = useState(localDateInputValue());
  const [contextAssertionRefs, setContextAssertionRefs] = useState<ContextAssertionSelection[]>([]);
  const [contextPacket, setContextPacket] = useState<ContextPacketPreview | null>(null);
  const [contextPacketBusy, setContextPacketBusy] = useState(false);
  const [contextPacketError, setContextPacketError] = useState("");
  const [securityBoundaryStatus, setSecurityBoundaryStatus] = useState<SecurityBoundaryStatus | null>(null);
  const [healthStatus, setHealthStatus] = useState<HealthStatus | null>(null);
  const [selectedSourceID, setSelectedSourceID] = useState("");
  const [sourceDetail, setSourceDetail] = useState<SourceDetail | null>(null);
  const [comparisonSourceID, setComparisonSourceID] = useState("");
  const [sourceComparison, setSourceComparison] = useState<SourceComparison | null>(null);
  const [sourceImpactPreview, setSourceImpactPreview] = useState<(SourceImpactPreview & { selection_key: string }) | null>(null);
  const [sourceImpactBusy, setSourceImpactBusy] = useState(false);
  const [sourceImpactError, setSourceImpactError] = useState("");
  const [comparisonDetail, setComparisonDetail] = useState<SourceDetail | null>(null);
  const [comparisonDetailBusy, setComparisonDetailBusy] = useState(false);
  const [comparisonDetailError, setComparisonDetailError] = useState("");
  const [comparisonBusy, setComparisonBusy] = useState(false);
  const [comparisonError, setComparisonError] = useState("");
  const [reviewHoldConfirmedID, setReviewHoldConfirmedID] = useState("");
  const [reviewHoldReleaseConfirmedID, setReviewHoldReleaseConfirmedID] = useState("");
  const [reviewHoldBusyID, setReviewHoldBusyID] = useState("");
  const [reviewHoldError, setReviewHoldError] = useState("");
  const [reviewHoldNotice, setReviewHoldNotice] = useState("");
  const [assertionRetractionConfirmedID, setAssertionRetractionConfirmedID] = useState("");
  const [assertionRetractionBusyID, setAssertionRetractionBusyID] = useState("");
  const [assertionRetractionError, setAssertionRetractionError] = useState("");
  const [assertionRetractionNotice, setAssertionRetractionNotice] = useState("");
  const [assertionHistoryTargetID, setAssertionHistoryTargetID] = useState("");
  const [assertionHistoryValidDate, setAssertionHistoryValidDate] = useState(localDateInputValue());
  const [assertionHistoryAsKnownAt, setAssertionHistoryAsKnownAt] = useState(localDateTimeInputValue());
  const [assertionHistoryResult, setAssertionHistoryResult] = useState<AssertionKnowledgeResult | null>(null);
  const [assertionHistoryBusy, setAssertionHistoryBusy] = useState(false);
  const [assertionHistoryError, setAssertionHistoryError] = useState("");
  const [assertionResolutionDraft, setAssertionResolutionDraft] = useState<{ action: "selected" | "withdrawn"; assertionID: string } | null>(null);
  const [assertionResolutionConfirmed, setAssertionResolutionConfirmed] = useState(false);
  const [assertionResolutionBusy, setAssertionResolutionBusy] = useState(false);
  const [assertionResolutionError, setAssertionResolutionError] = useState("");
  const [assertionResolutionNotice, setAssertionResolutionNotice] = useState("");
  const [lineageSelectionID, setLineageSelectionID] = useState("");
  const [lineageConfirmed, setLineageConfirmed] = useState(false);
  const [lineageBusy, setLineageBusy] = useState(false);
  const [lineageError, setLineageError] = useState("");
  const [lineageNotice, setLineageNotice] = useState("");
  const [lineagePreview, setLineagePreview] = useState<SourceLineagePreview | null>(null);
  const [lineagePreviewBusy, setLineagePreviewBusy] = useState(false);
  const [lineagePreviewError, setLineagePreviewError] = useState("");
  const [selection, setSelection] = useState<SourceSelection | null>(null);
  const [savedSpan, setSavedSpan] = useState<Span | null>(null);
  const [filename, setFilename] = useState("");
  const [counterparty, setCounterparty] = useState("");
  const [projectID, setProjectID] = useState("");
  const [agreementID, setAgreementID] = useState("");
  const [predicate, setPredicate] = useState("");
  const [assertionValue, setAssertionValue] = useState("");
  const [validFrom, setValidFrom] = useState("");
  const [validUntil, setValidUntil] = useState("");
  const [supersedesAssertionID, setSupersedesAssertionID] = useState("");
  const [eventKind, setEventKind] = useState("email.message.received");
  const [eventExternalID, setEventExternalID] = useState("");
  const [eventSubject, setEventSubject] = useState("");
  const [eventBody, setEventBody] = useState("");
  const [eventRecipientPreview, setEventRecipientPreview] = useState<WakeRecipientPreview | null>(null);
  const [eventPreviewBusy, setEventPreviewBusy] = useState(false);
  const [eventEvidencePreview, setEventEvidencePreview] = useState<EventEvidencePreview | null>(null);
  const [eventEvidenceWakeID, setEventEvidenceWakeID] = useState("");
  const [eventEvidenceBusyID, setEventEvidenceBusyID] = useState("");
  const [eventEvidenceError, setEventEvidenceError] = useState("");
  const [wakeAnalysisPreview, setWakeAnalysisPreview] = useState<WakeAnalysisPreview | null>(null);
  const [wakeAnalysisConsent, setWakeAnalysisConsent] = useState(false);
  const [wakeAnalysisBusyID, setWakeAnalysisBusyID] = useState("");
  const [wakeAnalysisError, setWakeAnalysisError] = useState("");
  const wakeAnalysisAbortControllerRef = useRef<AbortController | null>(null);
  const [modelCatalog, setModelCatalog] = useState<LocalModelCatalog | null>(null);
  const [selectedModelKey, setSelectedModelKey] = useState("");
  const [modelEvaluationPolicy, setModelEvaluationPolicy] = useState<ModelEvaluationPolicy | null>(null);
  const [modelEvaluationJob, setModelEvaluationJob] = useState<ModelEvaluationJob | null>(null);
  const [modelEvaluationJobs, setModelEvaluationJobs] = useState<ModelEvaluationJob[]>([]);
  const [modelEvaluationIterations, setModelEvaluationIterations] = useState(1);
  const [modelEvaluationColdCycles, setModelEvaluationColdCycles] = useState(1);
  const [modelEvaluationSampleResources, setModelEvaluationSampleResources] = useState(false);
  const [modelEvaluationBusy, setModelEvaluationBusy] = useState(false);
  const [modelEvaluationCancelRequested, setModelEvaluationCancelRequested] = useState(false);
  const [modelEvaluationError, setModelEvaluationError] = useState("");
  const modelEvaluationRunning = modelEvaluationJob?.status === "running";
  const modelEvaluationFailedCases = modelEvaluationJob?.evaluation?.cases.filter((testCase) => testCase.status !== "passed") ?? [];
  const [modelConsentChecked, setModelConsentChecked] = useState(false);
  const [proposalBatch, setProposalBatch] = useState<ProposalBatch | null>(null);
  const [proposalRunState, setProposalRunState] = useState<ProposalRunState>({ status: "idle" });
  const [proposalElapsedSeconds, setProposalElapsedSeconds] = useState(0);
  const proposalAbortControllerRef = useRef<AbortController | null>(null);
  const [draftFormState, setDraftFormState] = useState<InvoiceDraftForm>(() => ({
    invoiceDate: localDateInputValue(),
    currencyCode: "USD",
    invoicerGivenName: "",
    invoicerSurname: "",
    invoicerBusinessName: "",
    invoicerEmail: "",
    recipientGivenName: "",
    recipientSurname: "",
    recipientEmail: "",
    memo: "",
    items: [newInvoiceDraftLine()],
    evidenceIDs: [],
  }));
  const draftForm = normalizeInvoiceDraftForm(draftFormState);
  const [draftPreview, setDraftPreview] = useState<DraftPreviewResponse | null>(null);
  const [draftPreviewBusy, setDraftPreviewBusy] = useState(false);
  const [draftPreviewError, setDraftPreviewError] = useState("");
  const draftPreviewRequestGeneration = useRef(0);
  const [syntheticDraftReservationConsent, setSyntheticDraftReservationConsent] = useState(false);
  const [syntheticDraftReservationBusy, setSyntheticDraftReservationBusy] = useState(false);
  const [syntheticDraftReservationError, setSyntheticDraftReservationError] = useState("");
  const [syntheticDraftReservationReceipt, setSyntheticDraftReservationReceipt] = useState<PayPalDraftReservationReceipt | null>(null);
  const [executionDraftReviewByOperation, setExecutionDraftReviewByOperation] = useState<Record<string, PayPalDraftReview>>({});
  const [executionDraftReviewErrorByOperation, setExecutionDraftReviewErrorByOperation] = useState<Record<string, string>>({});
  const [executionDraftReviewBusyOperationID, setExecutionDraftReviewBusyOperationID] = useState("");
  const [draftApprovalOptionsByOperation, setDraftApprovalOptionsByOperation] = useState<Record<string, PayPalDraftApprovalOptions>>({});
  const [draftApprovalConfirmedByOperation, setDraftApprovalConfirmedByOperation] = useState<Record<string, boolean>>({});
  const [draftApprovalBusyOperationID, setDraftApprovalBusyOperationID] = useState("");
  const [draftApprovalErrorByOperation, setDraftApprovalErrorByOperation] = useState<Record<string, string>>({});
  const [draftApprovalNoticeByOperation, setDraftApprovalNoticeByOperation] = useState<Record<string, string>>({});
  const [draftApprovalReceiptByOperation, setDraftApprovalReceiptByOperation] = useState<Record<string, PayPalDraftApprovalReceipt>>({});
  const [exactActionApprovalReadinessByOperation, setExactActionApprovalReadinessByOperation] = useState<Record<string, ExactActionApprovalReadiness>>({});
  const [exactActionApprovalReadinessErrorByOperation, setExactActionApprovalReadinessErrorByOperation] = useState<Record<string, string>>({});
  const [exactActionApprovalReadinessBusyOperationID, setExactActionApprovalReadinessBusyOperationID] = useState("");
  const [paypalScopeStatus, setPaypalScopeStatus] = useState<PayPalSandboxScopeStatus | null>(null);
  const [paypalScopeConfigured, setPaypalScopeConfigured] = useState(false);
  const [paypalScopeLoaded, setPaypalScopeLoaded] = useState(false);
  const [paypalIdentityStatus, setPaypalIdentityStatus] = useState<PayPalSandboxIdentityStatus | null>(null);
  const [paypalIdentityConfigured, setPaypalIdentityConfigured] = useState(false);
  const [paypalIdentityRedirectConfigured, setPaypalIdentityRedirectConfigured] = useState(false);
  const [paypalIdentityCallbackURL, setPaypalIdentityCallbackURL] = useState("");
  const [paypalIdentityRegisteredCallbackURL, setPaypalIdentityRegisteredCallbackURL] = useState("");
  const [paypalIdentityLedgerQuarantined, setPaypalIdentityLedgerQuarantined] = useState(false);
  const [paypalIdentityLoaded, setPaypalIdentityLoaded] = useState(false);
  const [paypalIdentityConsent, setPaypalIdentityConsent] = useState(false);
  const [paypalIdentityBusy, setPaypalIdentityBusy] = useState(false);
  const [paypalIdentityError, setPaypalIdentityError] = useState("");
  const [paypalIdentityCopyNotice, setPaypalIdentityCopyNotice] = useState("");
  const [paypalDraftCapability, setPaypalDraftCapability] = useState<PayPalDraftCapabilityStatus | null>(null);
  const [paypalDraftCapabilityConsent, setPaypalDraftCapabilityConsent] = useState(false);
  const [paypalDraftCapabilityRevokeConsent, setPaypalDraftCapabilityRevokeConsent] = useState(false);
  const [paypalDraftCapabilityBusy, setPaypalDraftCapabilityBusy] = useState(false);
  const [paypalDraftCapabilityError, setPaypalDraftCapabilityError] = useState("");
  const [executionActivity, setExecutionActivity] = useState<ExecutionActivity[]>([]);
  const [executionActivityBusy, setExecutionActivityBusy] = useState(false);
  const [executionActivityLoaded, setExecutionActivityLoaded] = useState(false);
  const [executionActivityError, setExecutionActivityError] = useState("");
  const [focusedWatchOperationID, setFocusedWatchOperationID] = useState("");
  const executionActivityRequestGeneration = useRef(0);
  const executionActivityDetailsRef = useRef<HTMLDetailsElement | null>(null);
  const executionActivityRowRefs = useRef<Record<string, HTMLElement | null>>({});
  const mcpAccessRequestGeneration = useRef(0);
  const [executionReceiptVerification, setExecutionReceiptVerification] = useState<ExecutionReceiptVerification | null>(null);
  const [executionReceiptVerificationError, setExecutionReceiptVerificationError] = useState("");
  const [dispatchReadiness, setDispatchReadiness] = useState<DispatchReadiness | null>(null);
  const [dispatchReadinessError, setDispatchReadinessError] = useState("");
  const dispatchReadinessRequestGeneration = useRef(0);
  const [executionSourceFrontier, setExecutionSourceFrontier] = useState<ExecutionSourceFrontier | null>(null);
  const [executionSourceFrontierError, setExecutionSourceFrontierError] = useState("");
  const [executionSourceFrontierBusy, setExecutionSourceFrontierBusy] = useState(false);
  const [executionSourceSyncBusyID, setExecutionSourceSyncBusyID] = useState("");
  const [executionSourceExtractionBusyID, setExecutionSourceExtractionBusyID] = useState("");
  const [executionSourceScopeDrafts, setExecutionSourceScopeDrafts] = useState<Record<string, ExecutionSourceScopeDraft>>({});
  const [syntheticLedgerExtractionStateBySourceID, setSyntheticLedgerExtractionStateBySourceID] = useState<Record<string, "pending" | "failed" | "extracted">>({});
  const [syntheticLedgerSyncConfirmedKey, setSyntheticLedgerSyncConfirmedKey] = useState("");
  const [syntheticLedgerLinkOnImport, setSyntheticLedgerLinkOnImport] = useState(false);
  const [syntheticSourceStatusByID, setSyntheticSourceStatusByID] = useState<Record<string, { extractionState: string; assertionVersions: number; assertionDigest: string; assertionSetKey: string }>>({});
  const executionSourceFrontierRequestGeneration = useRef(0);
  const [paypalProbeConsent, setPaypalProbeConsent] = useState(false);
  const [paypalProbeBusy, setPaypalProbeBusy] = useState(false);
  const [paypalProbeError, setPaypalProbeError] = useState("");
  const [paypalInvoiceReadCheckStatus, setPaypalInvoiceReadCheckStatus] = useState<PayPalSandboxInvoiceReadCheckStatus | null>(null);
  const [paypalInvoiceReadCheckConfigured, setPaypalInvoiceReadCheckConfigured] = useState(false);
  const [paypalInvoiceReadCheckLoaded, setPaypalInvoiceReadCheckLoaded] = useState(false);
  const [paypalInvoiceReadCheckConsent, setPaypalInvoiceReadCheckConsent] = useState(false);
  const [paypalInvoiceReadCheckBusy, setPaypalInvoiceReadCheckBusy] = useState(false);
  const [paypalInvoiceReadCheckError, setPaypalInvoiceReadCheckError] = useState("");
  const [paypalQualificationReadiness, setPaypalQualificationReadiness] = useState<PayPalQualificationReadiness | null>(null);
  const [paypalQualificationLoaded, setPaypalQualificationLoaded] = useState(false);
  const [paypalQualificationRuns, setPaypalQualificationRuns] = useState<PayPalQualificationRunSummary[]>([]);
  const [paypalQualificationRunsLoaded, setPaypalQualificationRunsLoaded] = useState(false);
  const [paypalQualificationDraft, setPaypalQualificationDraft] = useState({ invoicerEmail: "", recipientEmail: "" });
  const [paypalQualificationPlan, setPaypalQualificationPlan] = useState<PayPalQualificationPlan | null>(null);
  const [paypalQualificationResult, setPaypalQualificationResult] = useState<PayPalQualificationResult | null>(null);
  const [paypalQualificationPhrase, setPaypalQualificationPhrase] = useState("");
  const [paypalQualificationOwnerConfirmed, setPaypalQualificationOwnerConfirmed] = useState(false);
  const [paypalQualificationBusy, setPaypalQualificationBusy] = useState(false);
  const [paypalQualificationError, setPaypalQualificationError] = useState("");
  const [busy, setBusy] = useState(false);
  const [wakeActionID, setWakeActionID] = useState("");
  const [subscriptionActionID, setSubscriptionActionID] = useState("");
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const proposalRunActive = proposalRunState.status === "running" || proposalRunState.status === "cancelling";
  const currentEdition = getEditionForDate(today);
  const coreContractMismatch = error.startsWith("BHG API contract mismatch:");
  const ownerVerificationRejected = error.toLowerCase().includes("sensitive owner action could not be verified");
  const privateAPIsLocked = ownerVerificationRejected || (securityBoundaryStatus !== null && securityBoundaryStatus.sensitive_authorization_available !== true);
  const conflictStatusAvailable = Array.isArray(overview?.evidence.conflicts);
  const evidenceConflicts = conflictStatusAvailable ? overview?.evidence.conflicts ?? [] : [];
  const qualifiedGateCount = dispatchReadiness?.gates.filter((gate) => gate.status === "qualified").length ?? 0;
  const paypalIsolationQualified = paypalQualificationReadiness !== null &&
    !paypalQualificationReadiness.blockers.includes("same_user_process_isolation_not_qualified");
  const paypalIsolationUnqualified = !paypalQualificationLoaded || !paypalIsolationQualified;
  const paypalIdentityReturnURLConfirmed = Boolean(paypalIdentityCallbackURL) && paypalIdentityRegisteredCallbackURL === paypalIdentityCallbackURL;
  const paypalNextStep = getPayPalNextStep({
    isolationLoaded: paypalQualificationLoaded,
    isolationQualified: paypalIsolationQualified,
    scopeConfigured: paypalScopeConfigured,
    scopeLoaded: paypalScopeLoaded,
    scopeStatus: paypalScopeStatus,
    scopeError: paypalProbeError,
    identityConfigured: paypalIdentityConfigured,
    identityRedirectConfigured: paypalIdentityRedirectConfigured,
    identityCallbackURL: paypalIdentityCallbackURL,
    identityReturnURLConfirmed: paypalIdentityReturnURLConfirmed,
    identityLedgerQuarantined: paypalIdentityLedgerQuarantined,
    identityLoaded: paypalIdentityLoaded,
    identityStatus: paypalIdentityStatus,
    identityError: paypalIdentityError,
    invoiceReadCheckLoaded: paypalInvoiceReadCheckLoaded,
    invoiceReadCheckStatus: paypalInvoiceReadCheckStatus,
    invoiceReadCheckError: paypalInvoiceReadCheckError,
    readiness: dispatchReadiness,
    readinessError: dispatchReadinessError,
  });
  const pendingWakeCount = overview?.wakes.wake_requests.filter((wake) => wake.state === "queued_for_runtime").length ?? 0;
  const linkedDraftEvidenceIDs = new Set(draftForm.items.flatMap((item) => item.evidenceIDs));
  const allDraftEvidenceMapped = draftForm.evidenceIDs.length > 0 && draftForm.evidenceIDs.every((id) => linkedDraftEvidenceIDs.has(id));
  const allDraftLinesReviewed = draftForm.items.every((item) => item.evidenceIDs.length > 0 && item.supportReviewed);
  const getPayPalCapabilityRuntime = (item: PayPalCapabilityCoverageItem) => {
    if (item.state === "roadmap") return { label: "ROADMAP", detail: "Not connected or available in this build." };
    if (paypalIsolationUnqualified) return { label: "ISOLATION REQUIRED", detail: "The unpackaged build does not read PayPal credentials or allow external PayPal requests. Qualify the same-user process boundary first." };
    if (item.family === "Connection and account control") {
      if (paypalIdentityLedgerQuarantined) return { label: "PAUSED", detail: "The local execution ledger is quarantined; connected-account checks are paused." };
      if (!paypalScopeLoaded || !paypalIdentityLoaded) return { label: "CHECKING", detail: "Loading the saved Sandbox scope and identity receipts." };
      if (!paypalScopeConfigured || !paypalIdentityConfigured) return { label: "SETUP NEEDED", detail: "PayPal Sandbox credentials are not configured for this running core." };
      if (!paypalScopeStatus) return { label: "APP CHECK NEEDED", detail: paypalProbeError || "No app-scope receipt is saved for this PayPal app." };
      const scopeChecked = `App-scope receipt checked ${prettyTime(paypalScopeStatus.checked_at)}.`;
      const missingScopes = [
        ...(!paypalScopeStatus.invoice_read ? ["invoice read"] : []),
        ...(!paypalScopeStatus.invoice_manage ? ["invoice manage (readwrite)"] : []),
      ];
      if (missingScopes.length > 0) return { label: "SCOPE MISSING", detail: `${scopeChecked} The receipt is missing ${missingScopes.join(" and ")}; app scopes do not prove account authority.` };
      if (!paypalIdentityRedirectConfigured) return { label: "RETURN URL NEEDED", detail: `${scopeChecked} The account-identity callback does not match this core.` };
      if (!paypalIdentityReturnURLConfirmed) return { label: "OWNER CONFIRM", detail: `${scopeChecked} Confirm the exact callback only after registering it in the Sandbox app.` };
      if (paypalIdentityError) return { label: "IDENTITY CHECK ERROR", detail: paypalIdentityError };
      if (!paypalIdentityStatus) return { label: "IDENTITY CHECK NEEDED", detail: `${scopeChecked} No linked-account identity receipt is saved.` };
      const permissionGate = dispatchReadiness?.gates.find((gate) => gate.code === "provider_permission");
      if (dispatchReadinessError) return { label: "GATE STATUS ERROR", detail: `${dispatchReadinessError} Provider permission stays unqualified.` };
      if (permissionGate?.status !== "qualified") return { label: "AUTHORITY UNQUALIFIED", detail: `${scopeChecked} App scopes and an identity receipt are present; ${permissionGate?.reason ?? "merchant role and account-level permission are not qualified."}` };
      return { label: "PERMISSION QUALIFIED", detail: "The execution readiness snapshot reports the connected-account permission gate qualified." };
    }
    if (item.family === "Identity") {
      if (paypalIdentityLedgerQuarantined) return { label: "PAUSED", detail: "The local execution ledger is quarantined; no identity check can run." };
      if (!paypalIdentityLoaded) return { label: "CHECKING", detail: "Loading the saved identity receipt." };
      if (!paypalIdentityConfigured) return { label: "SETUP NEEDED", detail: "PayPal Sandbox credentials are not configured for this running core." };
      if (!paypalIdentityRedirectConfigured) return { label: "RETURN URL NEEDED", detail: "Set the fixed callback to match this local core." };
      if (!paypalIdentityReturnURLConfirmed) return { label: "OWNER CONFIRM", detail: "Register and confirm the exact callback shown in the identity section." };
      if (paypalIdentityError) return { label: "CHECK ERROR", detail: paypalIdentityError };
      if (!paypalIdentityStatus) return { label: "CONSENT NEEDED", detail: "No identity receipt is saved; the read-only check needs separate owner consent." };
      return { label: "RECEIPT SAVED", detail: `Identity receipt checked ${prettyTime(paypalIdentityStatus.checked_at)}. It does not establish merchant role or invoice authority.` };
    }
    if (!dispatchReadiness) return { label: dispatchReadinessError ? "GATES UNAVAILABLE" : "CHECKING", detail: dispatchReadinessError || "Loading invoice-read and execution-gate status." };
    let invoiceReadStatus = "not checked";
    if (!paypalInvoiceReadCheckLoaded) invoiceReadStatus = "loading";
    else if (!paypalInvoiceReadCheckConfigured) invoiceReadStatus = "not configured";
    else if (paypalInvoiceReadCheckError) invoiceReadStatus = "check failed";
    else if (paypalInvoiceReadCheckStatus) invoiceReadStatus = `${paypalInvoiceReadCheckStatus.endpoint_accessible ? "accessible" : "denied"}, checked ${prettyTime(paypalInvoiceReadCheckStatus.checked_at)}`;
    const activityStatus = executionActivityLoaded
      ? `${executionActivity.filter((operation) => operation.execution_status === "unknown" || operation.execution_status === "may_have_sent").length} uncertain operation(s) in history`
      : "operation history not loaded";
    return {
      label: dispatchReadiness.provider_writes_enabled ? "DRAFT ENABLED" : "DRAFT LOCKED",
      detail: `Session preview only; invoice-read endpoint ${invoiceReadStatus}; ${qualifiedGateCount} of ${dispatchReadiness.gates.length} execution gates qualified; ${activityStatus}.`,
    };
  };

  useEffect(() => {
    const timer = window.setInterval(() => setToday(new Date()), 30_000);
    return () => window.clearInterval(timer);
  }, []);

  useEffect(() => {
    if (!proposalRunActive) return;
    const timer = window.setInterval(() => setProposalElapsedSeconds((seconds) => seconds + 1), 1_000);
    return () => window.clearInterval(timer);
  }, [proposalRunActive]);

  useEffect(() => {
    if (activePanel !== "models") proposalAbortControllerRef.current?.abort();
  }, [activePanel]);

  useEffect(() => () => {
    proposalAbortControllerRef.current?.abort();
    wakeAnalysisAbortControllerRef.current?.abort();
  }, []);
  useEffect(() => {
    if (activePanel !== "agents") wakeAnalysisAbortControllerRef.current?.abort();
  }, [activePanel]);

  useEffect(() => {
    if (activePanel !== "models" || modelEvaluationPolicy) return;
    let active = true;
    void requestJSON<ModelEvaluationPolicy>("/api/v1/models/evaluations/policy")
      .then((policy) => { if (active) setModelEvaluationPolicy(policy); })
      .catch((cause: unknown) => {
        if (active) setModelEvaluationError(cause instanceof Error ? cause.message : "The synthetic evaluation policy could not be loaded.");
      });
    return () => { active = false; };
  }, [activePanel, modelEvaluationPolicy]);

  useEffect(() => {
    if (activePanel !== "models") return;
    let active = true;
    void requestJSON<ModelEvaluationJob[]>("/api/v1/models/evaluations")
      .then((jobs) => {
        if (!active) return;
        setModelEvaluationJobs(jobs);
        const current = jobs.find((job) => job.status === "running") ?? jobs[0];
        if (current) setModelEvaluationJob(current);
      })
      .catch((cause: unknown) => {
        if (active) setModelEvaluationError(cause instanceof Error ? cause.message : "Recent synthetic reports could not be loaded.");
      });
    return () => { active = false; };
  }, [activePanel]);

  useEffect(() => {
    if (!modelEvaluationJob || modelEvaluationJob.status !== "running") return;
    let active = true;
    let timer = 0;
    const poll = async () => {
      try {
        const next = await requestJSON<ModelEvaluationJob>(`/api/v1/models/evaluations/${encodeURIComponent(modelEvaluationJob.id)}`);
        if (!active) return;
        setModelEvaluationJob(next);
        rememberModelEvaluation(next);
        if (next.status === "running") timer = window.setTimeout(() => void poll(), 900);
        else setModelEvaluationCancelRequested(false);
      } catch (cause) {
        if (!active) return;
        if (cause instanceof APIRequestError && cause.status === 404) {
          const lost = { ...modelEvaluationJob, status: "failed" as const, finished_at: new Date().toISOString(), error_code: "core_session_lost" };
          setModelEvaluationJob(lost);
          rememberModelEvaluation(lost);
          setModelEvaluationCancelRequested(false);
          setModelEvaluationError("The core restarted, so its in-memory evaluation job and results are gone.");
          return;
        }
        setModelEvaluationError(cause instanceof Error ? cause.message : "Evaluation status could not be refreshed.");
        timer = window.setTimeout(() => void poll(), 2500);
      }
    };
    timer = window.setTimeout(() => void poll(), 700);
    return () => { active = false; window.clearTimeout(timer); };
  }, [modelEvaluationJob?.id, modelEvaluationJob?.status]);

  useEffect(() => {
    if (activePanel === "models" || !modelEvaluationRunning) return;
    void cancelModelEvaluation();
  }, [activePanel, modelEvaluationJob?.id, modelEvaluationJob?.status]);

  useEffect(() => {
    setSyntheticLedgerSyncConfirmedKey("");
  }, [selectedSourceID]);

  const selectedSource = useMemo(
    () => overview?.evidence.sources.find((source) => source.id === selectedSourceID) ?? null,
    [overview, selectedSourceID],
  );
  function acceptedSourceAssertionVersions(sourceID: string) {
    if (!overview) return [] as Array<{ assertion_id: string; version: number }>;
    const retracted = new Set((overview.evidence.assertion_retractions ?? []).map((event) => `${event.assertion_id}:${event.assertion_version}`));
    const held = new Set((overview.evidence.assertion_review_holds ?? [])
      .filter((event) => event.status === "active")
      .map((event) => `${event.assertion_id}:${event.assertion_version}`));
    return overview.evidence.assertions
      .filter((assertion) => assertion.source_id === sourceID && assertion.owner_validation === "accepted_by_owner")
      .filter((assertion) => !retracted.has(`${assertion.id}:${assertion.version}`) && !held.has(`${assertion.id}:${assertion.version}`))
      .map((assertion) => ({ assertion_id: assertion.id, version: assertion.version }))
      .sort((left, right) => left.assertion_id < right.assertion_id ? -1 : left.assertion_id > right.assertion_id ? 1 : left.version - right.version);
  }
  function acceptedAssertionSetKey(sourceID: string) {
    return JSON.stringify(acceptedSourceAssertionVersions(sourceID));
  }
  function syntheticSourceSyncConsentKey(source: Source, extractionState: "pending" | "failed" | "extracted") {
    return JSON.stringify([
      source.id,
      source.sha256,
      source.filename,
      source.content_type ?? "",
      source.byte_length,
      source.counterparty_hint ?? "",
      source.project_id ?? "",
      source.agreement_id ?? "",
      acceptedAssertionSetKey(source.id),
      extractionState,
    ]);
  }
  const syntheticLedgerExtractionState = syntheticLedgerExtractionStateBySourceID[selectedSourceID] ?? "pending";
  const selectedSyntheticSourceStatus = selectedSource ? syntheticSourceStatusByID[selectedSource.id] : undefined;
  const selectedSourceLinkConsentKey = selectedSource ? syntheticSourceSyncConsentKey(selectedSource, syntheticLedgerExtractionState) : "";
  const selectedSourceAssertionsNeedSync = Boolean(
    selectedSource &&
    selectedSyntheticSourceStatus &&
    selectedSyntheticSourceStatus.assertionSetKey !== acceptedAssertionSetKey(selectedSource.id),
  );
  const selectedSourceExtractionStateNeedsSync = Boolean(
    selectedSyntheticSourceStatus &&
    selectedSyntheticSourceStatus.extractionState !== syntheticLedgerExtractionState,
  );
  const selectedSourceLinkNeedsUpdate = selectedSourceAssertionsNeedSync || selectedSourceExtractionStateNeedsSync;
  const sourceLineage = overview?.evidence.source_lineage ?? [];
  const sourceLineageEvents = overview?.evidence.source_lineage_events ?? [];
  const selectedSourceLineage = sourceLineage.find((lineage) => lineage.source_id === selectedSourceID) ?? null;
  const selectedSourceLineageEvents = sourceLineageEvents.filter((event) => event.source_id === selectedSourceID).sort((a, b) => b.version - a.version);
  const predecessorSource = overview?.evidence.sources.find((source) => source.id === selectedSourceLineage?.predecessor_source_id) ?? null;
  const predecessorCandidates = overview?.evidence.sources.filter((source) => source.id !== selectedSourceID) ?? [];
  const selectedPredecessorCandidate = predecessorCandidates.find((source) => source.id === lineageSelectionID) ?? null;
  const lineageSelectionChanged = lineageSelectionID !== (selectedSourceLineage?.predecessor_source_id ?? "");
  const comparisonCandidates = useMemo(
    () => overview?.evidence.sources.filter((source) => source.id !== selectedSourceID) ?? [],
    [overview, selectedSourceID],
  );
  const selectedComparisonID = comparisonCandidates.some((source) => source.id === comparisonSourceID)
    ? comparisonSourceID
    : comparisonCandidates[0]?.id ?? "";
  const currentWatchComparison = sourceComparison?.baseline.id === selectedSourceID && sourceComparison.comparison.id === selectedComparisonID
    ? sourceComparison
    : null;
  const sourceImpactLineageRevision = JSON.stringify((overview?.evidence.source_lineage_events ?? []).map((event) => [event.source_id, event.version, event.id]));
  const sourceImpactSelectionKey = currentWatchComparison?.content_status === "changed"
    ? JSON.stringify([currentWatchComparison.baseline.id, currentWatchComparison.baseline.sha256, currentWatchComparison.comparison.id, currentWatchComparison.comparison.sha256, sourceImpactLineageRevision])
    : "";
  const sourceImpactSelectionKeyRef = useRef(sourceImpactSelectionKey);
  sourceImpactSelectionKeyRef.current = sourceImpactSelectionKey;
  const currentWatchImpact = sourceImpactPreview?.selection_key === sourceImpactSelectionKey && sourceImpactPreview?.baseline.id === selectedSourceID && sourceImpactPreview.comparison.id === selectedComparisonID
    ? sourceImpactPreview
    : null;
  const routedChangeEventCount = overview?.wakes.events.filter((event) => event.kind === "agreement.amended" || event.kind === "source.snapshot_comparison.changed").length ?? 0;
  const activeAssertionHoldCount = overview?.evidence.assertion_review_holds?.filter((hold) => hold.status === "active").length ?? 0;
  const selectedModel = useMemo(
    () => modelCatalog?.models.find((model) => `${model.name}|${model.digest}` === selectedModelKey) ?? null,
    [modelCatalog, selectedModelKey],
  );
  const selectedModelGrant = useMemo(
    () => overview?.model_grants.find((grant) =>
      grant.status === "granted" && grant.source_id === selectedSourceID && grant.source_sha256 === selectedSource?.sha256 &&
      grant.model_name === selectedModel?.name && grant.model_digest === selectedModel?.digest,
    ) ?? null,
    [overview, selectedSource, selectedSourceID, selectedModel],
  );
  const wakeAnalysisModelGrant = useMemo(
    () => overview?.model_grants.find((grant) =>
      grant.status === "granted" && grant.source_id === wakeAnalysisPreview?.event_id &&
      grant.source_sha256 === wakeAnalysisPreview?.source_sha256 && grant.purpose === "classify_untrusted_agent_event" &&
      grant.model_name === selectedModel?.name && grant.model_digest === selectedModel?.digest,
    ) ?? null,
    [overview, wakeAnalysisPreview, selectedModel],
  );
  const sensitiveAuthorizationAvailable = overview?.security_boundary.sensitive_authorization_available === true;
  const selectedAgent = useMemo(
    () => overview?.wakes.agents.find((agent) => agent.id === selectedAgentID) ?? overview?.wakes.agents[0] ?? null,
    [overview, selectedAgentID],
  );
  const selectedAgentWake = useMemo(
    () => selectedAgent?.current_wake_request
      ? overview?.wakes.wake_requests.find((wake) => wake.id === selectedAgent.current_wake_request) ?? null
      : null,
    [overview, selectedAgent],
  );
  const retractedAssertionIDs = useMemo(
    () => new Set((overview?.evidence.assertion_retractions ?? []).map((event) => event.assertion_id)),
    [overview?.evidence.assertion_retractions],
  );
  const contextAssertionAssessments = useMemo(() => {
    const assessments = new Map<string, { status: string; eligible: boolean; reason: string }>();
    if (!overview) return assessments;
    const sourcesByID = new Map(overview.evidence.sources.map((source) => [source.id, source]));
    const spansByID = new Map(overview.evidence.spans.map((span) => [span.id, span]));
    for (const assertion of overview.evidence.assertions) {
      const status = assertionStateForDate(assertion, overview.evidence.assertions, contextEffectiveDate, retractedAssertionIDs);
      const held = overview.evidence.assertion_review_holds?.some((hold) =>
        hold.assertion_id === assertion.id && hold.assertion_version === assertion.version && hold.status === "active",
      ) === true;
      const source = sourcesByID.get(assertion.source_id);
      const span = spansByID.get(assertion.evidence_span_id);
      let reason = "";
      if (assertion.owner_validation !== "accepted_by_owner") reason = "Not owner-accepted";
      else if (retractedAssertionIDs.has(assertion.id)) reason = "Retracted";
      else if (held) reason = "Held for owner review";
      else if (!source || source.extraction_state !== "extracted" || source.sha256 !== assertion.source_sha256) reason = "Source unavailable or changed";
      else if (!span || span.source_id !== source.id || span.end_byte <= span.start_byte || span.end_byte > source.byte_length) reason = "Exact source passage unavailable";
      else if (status !== "current") reason = status === "conflict" ? "Unresolved conflict" : status === "superseded" ? "Superseded" : "Outside this date";
      assessments.set(assertion.id, { status, eligible: reason === "", reason });
    }
    return assessments;
  }, [overview, contextEffectiveDate, retractedAssertionIDs]);
  const contextSelectedAssertionsReady = contextAssertionRefs.every((selection) => {
    const assertion = overview?.evidence.assertions.find((candidate) => candidate.id === selection.assertion_id);
    return assertion?.version === selection.assertion_version && contextAssertionAssessments.get(selection.assertion_id)?.eligible === true;
  });
  const assertionHistoryTarget = overview?.evidence.assertions.find((assertion) => assertion.id === assertionHistoryTargetID)
    ?? overview?.evidence.assertions[0]
    ?? null;
  const supersessionOptions = useMemo(() => {
    const scope = assertionScopeKey(projectID.trim(), agreementID.trim());
    const term = predicate.trim().toLowerCase();
    if (!overview || !term) return [];
    return overview.evidence.assertions.filter((assertion) =>
      !overview.evidence.assertion_retractions?.some((event) => event.assertion_id === assertion.id && event.assertion_version === assertion.version) &&
      assertionScopeKey(assertion.project_id, assertion.agreement_id) === scope && assertion.predicate.trim().toLowerCase() === term,
    );
  }, [overview, projectID, agreementID, predicate]);

  useEffect(() => {
    if (!activePanel) {
      if (wasWorkspaceOpenRef.current) {
        dashboardHeadingRef.current?.focus();
        wasWorkspaceOpenRef.current = false;
      }
      return;
    }
    wasWorkspaceOpenRef.current = true;
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    const dialogKeys = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setActivePanel(null);
        return;
      }
      if (event.key !== "Tab") return;
      const panel = workspaceRef.current;
      if (!panel) return;
      const focusable = Array.from(panel.querySelectorAll<HTMLElement>("a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), summary, [tabindex]:not([tabindex='-1'])"))
        .filter((element) => element.getClientRects().length > 0);
      if (focusable.length === 0) {
        event.preventDefault();
        panel.focus();
        return;
      }
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      const activeElement = document.activeElement;
      if (!panel.contains(activeElement) || activeElement === panel) {
        event.preventDefault();
        (event.shiftKey ? last : first).focus();
      } else if (event.shiftKey && activeElement === first) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && activeElement === last) {
        event.preventDefault();
        first.focus();
      }
    };
    window.addEventListener("keydown", dialogKeys);
    return () => {
      document.body.style.overflow = previousOverflow;
      window.removeEventListener("keydown", dialogKeys);
    };
  }, [activePanel]);

  async function refresh() {
    const next = requireCurrentWorkbenchContract(await requestJSON<Overview>("/api/v1/workbench"));
    setOverview(next);
    if (!selectedSourceID && next.evidence.sources.length > 0) {
      setSelectedSourceID(next.evidence.sources[0].id);
    }
  }

  useEffect(() => {
    let active = true;
    setOverviewLoading(true);
    setError("");
    Promise.all([
      requestJSON<SecurityBoundaryStatus>("/api/v1/security-boundary")
        .then((status) => {
          if (active) setSecurityBoundaryStatus(status);
          return status;
        })
        .catch(() => null),
      requestJSON<Overview>("/api/v1/workbench"),
    ])
      .then(([, result]) => {
        if (!active) return;
        const next = requireCurrentWorkbenchContract(result);
        setOverview(next);
        if (next.evidence.sources.length > 0) setSelectedSourceID(next.evidence.sources[0].id);
      })
      .catch((cause: unknown) => {
        if (active) setError(cause instanceof Error ? cause.message : "BHG is not reachable.");
      })
      .finally(() => {
        if (active) setOverviewLoading(false);
      });
    return () => {
      active = false;
    };
  }, [overviewRetryKey]);

  useEffect(() => {
    let active = true;
    let refreshing = false;
    let controller: AbortController | null = null;

    const refreshHealthStatus = async () => {
      if (!active || refreshing || document.visibilityState === "hidden") return;
      refreshing = true;
      const requestController = new AbortController();
      controller = requestController;
      const timeoutID = window.setTimeout(() => requestController.abort(), 5_000);
      try {
        const status = await requestJSON<HealthStatus>("/healthz", {
          cache: "no-store",
          signal: requestController.signal,
        });
        if (!active) return;
        setHealthStatus({
          status: typeof status?.status === "string" ? status.status : "unavailable",
          evidence_storage: typeof status?.evidence_storage === "string" ? status.evidence_storage : "unknown",
          execution_ledger: typeof status?.execution_ledger === "string" ? status.execution_ledger : "unavailable",
          provider_dispatch: typeof status?.provider_dispatch === "string" ? status.provider_dispatch : "disabled",
          agent_runtime: typeof status?.agent_runtime === "string" ? status.agent_runtime : "unknown",
          external_connectors: typeof status?.external_connectors === "string" ? status.external_connectors : "unknown",
          local_model_use: typeof status?.local_model_use === "string" ? status.local_model_use : "unknown",
          build_revision: typeof status?.build_revision === "string" ? status.build_revision : "unavailable",
          build_modified: typeof status?.build_modified === "string" ? status.build_modified : "unknown",
          go_version: typeof status?.go_version === "string" ? status.go_version : "unknown",
        });
      } catch {
        if (active) {
          setHealthStatus({
            status: "unavailable",
            evidence_storage: "unknown",
            execution_ledger: "unavailable",
            provider_dispatch: "disabled",
            agent_runtime: "unknown",
            external_connectors: "unknown",
            local_model_use: "unknown",
            build_revision: "unavailable",
            build_modified: "unknown",
            go_version: "unknown",
          });
        }
      } finally {
        window.clearTimeout(timeoutID);
        if (controller === requestController) controller = null;
        refreshing = false;
      }
    };

    const refreshWhenVisible = () => {
      if (document.visibilityState === "visible") void refreshHealthStatus();
    };

    void refreshHealthStatus();
    const intervalID = window.setInterval(() => void refreshHealthStatus(), 30_000);
    document.addEventListener("visibilitychange", refreshWhenVisible);
    window.addEventListener("focus", refreshWhenVisible);

    return () => {
      active = false;
      window.clearInterval(intervalID);
      document.removeEventListener("visibilitychange", refreshWhenVisible);
      window.removeEventListener("focus", refreshWhenVisible);
      controller?.abort();
    };
  }, []);

  useEffect(() => {
    let active = true;
    requestJSON<PayPalSandboxScopeSnapshot>("/api/v1/execution/paypal/sandbox-scopes")
      .then((snapshot) => {
        if (!active) return;
        setPaypalScopeConfigured(snapshot.configured);
        setPaypalScopeStatus(snapshot.status ?? null);
        setPaypalScopeLoaded(true);
      })
      .catch((cause: unknown) => {
        if (!active) return;
        setPaypalProbeError(cause instanceof Error ? cause.message : "The saved PayPal Sandbox scope receipt could not be loaded.");
        setPaypalScopeLoaded(true);
      });
    return () => {
      active = false;
    };
  }, []);

  useEffect(() => {
    void refreshPayPalInvoiceReadCheck();
  }, []);

  useEffect(() => {
    const url = new URL(window.location.href);
    if (url.searchParams.get("view") === "workbench" && url.searchParams.get("panel") === "mcp") {
      setActivePanel("mcp");
      const scroll = url.searchParams.get("scroll");
      if (scroll) setScrollResearchScroll(scroll);
    }
    const callbackResult = url.searchParams.get("paypal_identity");
    if (!callbackResult) {
      void refreshPayPalSandboxIdentity();
      return;
    }
    setActivePanel("paypal");
    if (callbackResult === "complete") {
      setNotice("PayPal Sandbox account identity was checked. Invoice authority remains unverified and provider actions remain closed.");
    } else if (callbackResult === "denied") {
      setNotice("PayPal account identity check was cancelled. No new receipt was recorded.");
    } else if (callbackResult === "isolation_unqualified") {
      setPaypalIdentityError("PayPal identity access is disabled until same-user process isolation is qualified. No provider request was made and no receipt was recorded.");
    } else {
      setPaypalIdentityError("PayPal did not complete the Sandbox account identity check. No provider action was taken.");
    }
    void refreshPayPalSandboxIdentity();
    void refreshDispatchReadiness();
    url.searchParams.delete("paypal_identity");
    window.history.replaceState(window.history.state, "", `${url.pathname}${url.search}${url.hash}`);
  }, []);

  useEffect(() => {
    if (activePanel === "paypal") {
      void refreshExecutionActivity();
      void refreshExecutionSourceFrontier();
      void refreshPayPalDraftCapability();
      void refreshPayPalQualificationReadiness();
      void refreshPayPalQualificationRuns();
    }
  }, [activePanel]);

  useEffect(() => {
    if (activePanel !== "paypal") {
      if (focusedWatchOperationID) setFocusedWatchOperationID("");
      return;
    }
    if (!focusedWatchOperationID) return;
    if (executionActivityDetailsRef.current) executionActivityDetailsRef.current.open = true;
    const row = executionActivityRowRefs.current[focusedWatchOperationID];
    if (!row) return;
    row.scrollIntoView({ behavior: "smooth", block: "center" });
    row.focus({ preventScroll: true });
  }, [activePanel, focusedWatchOperationID, executionActivity]);

  useEffect(() => {
    void refreshMCPAccessRequests();
    const refreshInterval = window.setInterval(() => void refreshMCPAccessRequests(), 15000);
    return () => {
      window.clearInterval(refreshInterval);
      mcpAccessRequestGeneration.current++;
    };
  }, []);

  useEffect(() => {
    if (activePanel === "mcp") void refreshScrollResearchStatus();
  }, [activePanel]);

  useEffect(() => {
    void refreshDispatchReadiness();
    return () => {
      dispatchReadinessRequestGeneration.current++;
    };
  }, []);

  useEffect(() => {
    comparisonDetailRequestRef.current++;
    if (!selectedSourceID) {
      setSourceDetail(null);
      setSourceComparison(null);
      setComparisonDetail(null);
      setComparisonDetailBusy(false);
      setComparisonDetailError("");
      setComparisonSourceID("");
      setComparisonError("");
      setSelection(null);
      setSavedSpan(null);
      setProposalBatch(null);
      setModelConsentChecked(false);
      setSupersedesAssertionID("");
      return;
    }
    let active = true;
    setSourceComparison(null);
    setComparisonDetail(null);
    setComparisonDetailBusy(false);
    setComparisonDetailError("");
    setComparisonSourceID("");
    setComparisonError("");
    requestJSON<SourceDetail>(`/api/v1/sources/${encodeURIComponent(selectedSourceID)}`)
      .then((detail) => {
        if (!active) return;
        setSourceDetail(detail);
        setSelection(null);
        setSavedSpan(null);
        setProposalBatch(null);
        setModelConsentChecked(false);
        setProjectID(detail.source.project_id ?? "");
        setAgreementID(detail.source.agreement_id ?? "");
        setSupersedesAssertionID("");
      })
      .catch((cause: unknown) => {
        if (active) setError(cause instanceof Error ? cause.message : "Could not open this source.");
      });
    return () => {
      active = false;
    };
  }, [selectedSourceID]);

  useEffect(() => {
    setLineageSelectionID(selectedSourceLineage?.predecessor_source_id ?? "");
    setLineageConfirmed(false);
    setLineageError("");
    setLineageNotice("");
    setLineagePreview(null);
    setLineagePreviewError("");
  }, [selectedSourceID, selectedSourceLineage?.event_id]);

  useEffect(() => {
    sourceImpactRequestRef.current++;
    setReviewHoldConfirmedID("");
    setReviewHoldError("");
    setReviewHoldNotice("");
    setAssertionRetractionConfirmedID("");
    setAssertionRetractionError("");
    setAssertionRetractionNotice("");
    setSourceImpactPreview(null);
    setSourceImpactBusy(false);
    setSourceImpactError("");
  }, [selectedSourceID, selectedComparisonID]);

  useEffect(() => {
    sourceImpactRequestRef.current++;
    setSourceImpactPreview(null);
    setSourceImpactBusy(false);
    setSourceImpactError("");
  }, [sourceImpactSelectionKey]);

  async function compareSelectedSources() {
    if (!selectedSource || !selectedComparisonID || comparisonBusy) return;
    sourceImpactRequestRef.current++;
    setComparisonBusy(true);
    setComparisonError("");
    setSourceComparison(null);
    setSourceImpactPreview(null);
    setSourceImpactError("");
    setComparisonDetail(null);
    comparisonDetailRequestRef.current++;
    setComparisonDetailBusy(false);
    setComparisonDetailError("");
    try {
      const result = await requestJSON<SourceComparison>(
        `/api/v1/sources/${encodeURIComponent(selectedSource.id)}/compare/${encodeURIComponent(selectedComparisonID)}`,
      );
      setSourceComparison(result);
    } catch (cause) {
      setComparisonError(cause instanceof Error ? cause.message : "Could not compare these local source snapshots.");
    } finally {
      setComparisonBusy(false);
    }
  }

  async function loadSourceImpactPreview() {
    const comparison = currentWatchComparison;
    if (!comparison || comparison.content_status !== "changed" || sourceImpactBusy ||
      comparison.baseline.id !== selectedSourceID || comparison.comparison.id !== selectedComparisonID) return;
    const expectedSelectionKey = sourceImpactSelectionKey;
    if (!expectedSelectionKey) return;
    const requestID = ++sourceImpactRequestRef.current;
    setSourceImpactBusy(true);
    setSourceImpactError("");
    setSourceImpactPreview(null);
    try {
      const preview = await requestJSON<SourceImpactPreview>(
        `/api/v1/sources/${encodeURIComponent(comparison.baseline.id)}/compare/${encodeURIComponent(comparison.comparison.id)}/impact`,
      );
      if (requestID !== sourceImpactRequestRef.current || sourceImpactSelectionKeyRef.current !== expectedSelectionKey) return;
      if (preview.baseline.id !== comparison.baseline.id || preview.comparison.id !== comparison.comparison.id ||
        preview.content_status !== "changed" || preview.lineage_verified !== false || preview.semantic_impact_assessed !== false ||
        preview.source_text_included !== false || preview.provider_writes_enabled !== false || preview.proposal_only !== true ||
        !["declared", "not_declared", "unassessable"].includes(preview.comparison_lineage_status) ||
        (preview.comparison_lineage_status === "declared" && !hasExactComparisonPath(preview)) ||
        !Array.isArray(preview.affected_assertions) || !Array.isArray(preview.affected_operations) || !Array.isArray(preview.blockers)) {
        throw new Error("BHG returned an invalid, unbound, or write-enabled source impact preview.");
      }
      setSourceImpactPreview({ ...preview, selection_key: expectedSelectionKey });
    } catch (cause) {
      if (requestID !== sourceImpactRequestRef.current || sourceImpactSelectionKeyRef.current !== expectedSelectionKey) return;
      setSourceImpactError(cause instanceof Error ? cause.message : "Could not map potential impact from the selected source change.");
    } finally {
      if (requestID === sourceImpactRequestRef.current) setSourceImpactBusy(false);
    }
  }

  function openImpactedOperation(operationID: string) {
    setFocusedWatchOperationID(operationID);
    setActivePanel("paypal");
  }

  async function placeAssertionReviewHold(review: SourceAssertionReview) {
    const comparison = sourceComparison;
    if (!comparison || comparison.content_status !== "changed" || comparison.baseline.id !== selectedSourceID || comparison.comparison.id !== selectedComparisonID || reviewHoldConfirmedID !== review.assertion_id || reviewHoldBusyID) return;
    setReviewHoldBusyID(review.assertion_id);
    setReviewHoldError("");
    setReviewHoldNotice("");
    try {
      await requestJSON<AssertionReviewHold>(`/api/v1/sources/${encodeURIComponent(comparison.baseline.id)}/compare/${encodeURIComponent(comparison.comparison.id)}/assertions/${encodeURIComponent(review.assertion_id)}/review-hold`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ assertion_version: review.version }),
      });
      setReviewHoldConfirmedID("");
      const items = draftForm.items.map((item) => item.evidenceIDs.includes(review.assertion_id)
        ? { ...item, evidenceIDs: item.evidenceIDs.filter((id) => id !== review.assertion_id), supportReviewed: false }
        : item);
      updateDraftForm({
        evidenceIDs: draftForm.evidenceIDs.filter((id) => id !== review.assertion_id),
        items,
      });
      await refresh();
      setReviewHoldNotice("Owner review hold placed. This assertion is excluded from future invoice previews until you explicitly release it.");
    } catch (cause) {
      setReviewHoldError(cause instanceof Error ? cause.message : "Could not place the owner review hold.");
    } finally {
      setReviewHoldBusyID("");
    }
  }

  async function releaseAssertionReviewHold(hold: AssertionReviewHold) {
    if (hold.status !== "active" || reviewHoldReleaseConfirmedID !== hold.id || reviewHoldBusyID) return;
    setReviewHoldBusyID(hold.assertion_id);
    setReviewHoldError("");
    setReviewHoldNotice("");
    try {
      await requestJSON<AssertionReviewHold>(`/api/v1/assertions/${encodeURIComponent(hold.assertion_id)}/review-holds/${encodeURIComponent(hold.id)}/release`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ assertion_version: hold.assertion_version }),
      });
      setReviewHoldReleaseConfirmedID("");
      await refresh();
      setReviewHoldNotice("Review hold released at your request. This does not verify the assertion or its semantic support.");
    } catch (cause) {
      setReviewHoldError(cause instanceof Error ? cause.message : "Could not release the owner review hold.");
    } finally {
      setReviewHoldBusyID("");
    }
  }

  async function retractAcceptedAssertion(assertion: Assertion) {
    const alreadyRetracted = assertionRetractionFor(assertion.id, assertion.version);
    if (!overview || alreadyRetracted || assertionRetractionConfirmedID !== assertion.id || assertionRetractionBusyID) return;
    setAssertionRetractionBusyID(assertion.id);
    setAssertionRetractionError("");
    setAssertionRetractionNotice("");
    try {
      await requestJSON<AssertionRetraction>(`/api/v1/assertions/${encodeURIComponent(assertion.id)}/retraction`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ version: assertion.version, confirm: true }),
      });
      setAssertionRetractionConfirmedID("");
      const items = draftForm.items.map((item) => item.evidenceIDs.includes(assertion.id)
        ? { ...item, evidenceIDs: item.evidenceIDs.filter((id) => id !== assertion.id), supportReviewed: false }
        : item);
      updateDraftForm({
        evidenceIDs: draftForm.evidenceIDs.filter((id) => id !== assertion.id),
        items,
      });
      await refresh();
      setAssertionRetractionNotice("Retracted from current use. The original claim and source passage remain in this session history; this does not erase them or recall anything already shared.");
    } catch (cause) {
      setAssertionRetractionError(cause instanceof Error ? cause.message : "Could not retract this accepted assertion.");
    } finally {
      setAssertionRetractionBusyID("");
    }
  }

  async function queryAssertionHistory(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!overview || assertionHistoryBusy) return;
    if (!assertionHistoryTarget) {
      setAssertionHistoryError("Accept an assertion first, then select its project, agreement, and predicate for reconstruction.");
      return;
    }
    setAssertionHistoryBusy(true);
    setAssertionHistoryError("");
    setAssertionHistoryResult(null);
    setAssertionResolutionDraft(null);
    setAssertionResolutionConfirmed(false);
    setAssertionResolutionError("");
    setAssertionResolutionNotice("");
    try {
      const asKnownAt = new Date(assertionHistoryAsKnownAt);
      if (Number.isNaN(asKnownAt.getTime())) throw new Error("Choose a valid local date and time for the as-known cutoff.");
      const result = await requestJSON<AssertionKnowledgeResult>("/api/v1/assertions/history/query", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          project_id: assertionHistoryTarget.project_id ?? "",
          agreement_id: assertionHistoryTarget.agreement_id ?? "",
          predicate: assertionHistoryTarget.predicate,
          valid_date: assertionHistoryValidDate,
          as_known_at: asKnownAt.toISOString(),
        }),
      });
      setAssertionHistoryResult(result);
    } catch (cause) {
      setAssertionHistoryError(cause instanceof Error ? cause.message : "Could not reconstruct assertion history.");
    } finally {
      setAssertionHistoryBusy(false);
    }
  }

  function clearAssertionResolutionDraft() {
    setAssertionResolutionDraft(null);
    setAssertionResolutionConfirmed(false);
    setAssertionResolutionError("");
    setAssertionResolutionNotice("");
  }

  function startAssertionResolution(action: "selected" | "withdrawn", assertionID = "") {
    setAssertionResolutionDraft({ action, assertionID });
    setAssertionResolutionConfirmed(false);
    setAssertionResolutionError("");
    setAssertionResolutionNotice("");
  }

  async function recordAssertionResolution() {
    if (!assertionHistoryResult || !assertionResolutionDraft || !assertionResolutionConfirmed || assertionResolutionBusy) return;
    setAssertionResolutionBusy(true);
    setAssertionResolutionError("");
    setAssertionResolutionNotice("");
    let event: AssertionResolutionEvent;
    try {
      event = await requestJSON<AssertionResolutionEvent>("/api/v1/assertions/resolutions", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          project_id: assertionHistoryResult.project_id ?? "",
          agreement_id: assertionHistoryResult.agreement_id ?? "",
          predicate: assertionHistoryResult.predicate,
          valid_date: assertionHistoryResult.valid_date,
          action: assertionResolutionDraft.action,
          selected_assertion_id: assertionResolutionDraft.assertionID,
          expected_event_id: assertionHistoryResult.resolution?.id ?? "",
          claims: assertionHistoryResult.resolution_candidates,
          confirm: true,
        }),
      });
    } catch (cause) {
      setAssertionResolutionError(cause instanceof Error ? cause.message : "The conflict or prior owner choice changed; reconstruct it and review every claim again.");
      setAssertionResolutionBusy(false);
      return;
    }
    setAssertionHistoryResult((current) => current ? {
      ...current,
      as_known_at: event.recorded_at,
      resolution_state: event.action === "selected" ? "owner_selected" : "withdrawn",
      resolution: event,
      resolution_history: current.resolution_history.some((existing) => existing.id === event.id)
        ? current.resolution_history
        : [...current.resolution_history, event],
    } : current);
    setAssertionResolutionDraft(null);
    setAssertionResolutionConfirmed(false);
    setAssertionResolutionNotice(event.action === "selected"
      ? `Owner selection recorded for ${event.valid_date}. The conflicting claims remain visible and invoice gates are unchanged.`
      : `Owner selection withdrawn for ${event.valid_date}. The conflicting claims remain unresolved.`);
    setAssertionResolutionBusy(false);
    void refresh();
  }

  async function prepareSourceComparisonWake(comparison: SourceComparison) {
    if (comparison.content_status !== "changed" || busy || eventPreviewBusy) return;
    const externalID = `snapshot-comparison:${comparison.baseline.id}:${comparison.comparison.id}:${comparison.comparison.sha256}`;
    const body = JSON.stringify({
      comparison_basis: "owner-selected-snapshot-pair",
      lineage_verified: false,
      semantic_support_assessed: false,
      baseline: {
        source_id: comparison.baseline.id,
        sha256: comparison.baseline.sha256,
        byte_length: comparison.baseline.byte_length,
      },
      comparison: {
        source_id: comparison.comparison.id,
        sha256: comparison.comparison.sha256,
        byte_length: comparison.comparison.byte_length,
      },
    }, null, 2);
    setEventKind("source.snapshot_comparison.changed");
    setEventExternalID(externalID);
    setEventSubject("Owner-selected imported snapshots differ");
    setEventBody(body);
    setEventRecipientPreview(null);
    setError("");
    setNotice("Prepared a metadata-only source-comparison event. Checking the current subscription matches; routing will remain your explicit choice.");
    setActivePanel("agents");
    setEventPreviewBusy(true);
    try {
      const preview = await requestJSON<WakeRecipientPreview>("/api/v1/events/preview", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ kind: "source.snapshot_comparison.changed" }),
      });
      setEventRecipientPreview(preview);
      setNotice("Metadata-only event prepared. Review the read-only recipient matches, then route explicitly if you want to queue a wake. No source text is included and no runtime starts.");
    } catch (cause) {
      setEventRecipientPreview(null);
      setError(cause instanceof Error ? cause.message : "Could not preview the matching profiles.");
    } finally {
      setEventPreviewBusy(false);
    }
  }

  async function saveOwnerDeclaredPredecessor() {
    if (!selectedSource || !lineageSelectionID || !lineageConfirmed || !lineageSelectionChanged || lineageBusy) return;
    setLineageBusy(true);
    setLineageError("");
    setLineageNotice("");
    try {
      const result = await requestJSON<SourceLineage>(`/api/v1/sources/${encodeURIComponent(selectedSource.id)}/lineage`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ predecessor_source_id: lineageSelectionID }),
      });
      setLineageConfirmed(false);
      await refresh();
      setLineagePreview(null);
      setLineageNotice(`Owner-declared source order saved as version ${result.version}. BHG did not verify the chronology.`);
    } catch (cause) {
      setLineageError(cause instanceof Error ? cause.message : "Could not record the owner-declared source order.");
    } finally {
      setLineageBusy(false);
    }
  }

  async function retractOwnerDeclaredPredecessor() {
    if (!selectedSource || !selectedSourceLineage || !lineageConfirmed || !lineageSelectionChanged || lineageSelectionID || lineageBusy) return;
    setLineageBusy(true);
    setLineageError("");
    setLineageNotice("");
    try {
      const result = await requestJSON<{ removed: boolean }>(`/api/v1/sources/${encodeURIComponent(selectedSource.id)}/lineage`, { method: "DELETE" });
      setLineageConfirmed(false);
      await refresh();
      setLineagePreview(null);
      setLineageNotice(result.removed ? "Owner-declared source order retracted. Its prior event remains in session history." : "No active owner-declared predecessor link remained.");
    } catch (cause) {
      setLineageError(cause instanceof Error ? cause.message : "Could not retract the owner-declared source order.");
    } finally {
      setLineageBusy(false);
    }
  }

  async function loadSourceLineagePreview() {
    if (!selectedSource || lineagePreviewBusy) return;
    setLineagePreviewBusy(true);
    setLineagePreviewError("");
    try {
      const preview = await requestJSON<SourceLineagePreview>(`/api/v1/sources/${encodeURIComponent(selectedSource.id)}/impact-preview`);
      setLineagePreview(preview);
    } catch (cause) {
      setLineagePreviewError(cause instanceof Error ? cause.message : "Could not load the direct-link preview.");
    } finally {
      setLineagePreviewBusy(false);
    }
  }

  async function loadComparisonSourceText() {
    const comparison = sourceComparison?.comparison;
    if (!comparison || comparison.id !== selectedComparisonID || comparisonDetailBusy || comparisonDetail?.source.id === comparison.id) return;
    const requestID = ++comparisonDetailRequestRef.current;
    setComparisonDetailBusy(true);
    setComparisonDetailError("");
    try {
      const detail = await requestJSON<SourceDetail>(`/api/v1/sources/${encodeURIComponent(comparison.id)}`);
      if (requestID === comparisonDetailRequestRef.current && sourceComparison?.comparison.id === comparison.id && selectedSourceID === sourceComparison.baseline.id && selectedComparisonID === comparison.id) {
        setComparisonDetail(detail);
      }
    } catch (cause) {
      if (requestID === comparisonDetailRequestRef.current) {
        setComparisonDetailError(cause instanceof Error ? cause.message : "The comparison source text could not be loaded.");
      }
    } finally {
      if (requestID === comparisonDetailRequestRef.current) setComparisonDetailBusy(false);
    }
  }

  async function scanModels() {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const catalog = await requestJSON<LocalModelCatalog>("/api/v1/models");
      setModelCatalog(catalog);
      setProposalBatch(null);
      setProposalRunState({ status: "idle" });
      setSelectedModelKey((current) => catalog.models.some((model) => `${model.name}|${model.digest}` === current)
        ? current
        : catalog.models[0] ? `${catalog.models[0].name}|${catalog.models[0].digest}` : "");
      setNotice(catalog.models.length > 0
        ? `Found ${catalog.models.length} installed local model${catalog.models.length === 1 ? "" : "s"}. No prompt was sent.`
        : "Local runtime is available, but no eligible installed models were found. No prompt was sent.");
    } catch (cause) {
      setModelCatalog(null);
      setError(cause instanceof Error ? cause.message : "Local model metadata could not be read.");
    } finally {
      setBusy(false);
    }
  }

  async function startModelEvaluation() {
    if (!selectedModel || modelEvaluationRunning || modelEvaluationBusy) return;
    const sampleResources = modelEvaluationSampleResources;
    setModelEvaluationSampleResources(false);
    setModelEvaluationBusy(true);
    setModelEvaluationError("");
    setModelEvaluationCancelRequested(false);
    try {
      const job = await requestJSON<ModelEvaluationJob>("/api/v1/models/evaluations", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          model_name: selectedModel.name,
          model_digest: selectedModel.digest,
          iterations: modelEvaluationIterations,
          cold_cycles: modelEvaluationColdCycles,
          sample_resources: sampleResources,
        }),
      });
      setModelEvaluationJob(job);
      rememberModelEvaluation(job);
    } catch (cause) {
      setModelEvaluationError(cause instanceof Error ? cause.message : "The local synthetic evaluation could not start.");
    } finally {
      setModelEvaluationBusy(false);
    }
  }

  function rememberModelEvaluation(job: ModelEvaluationJob) {
    setModelEvaluationJobs((current) => [job, ...current.filter((item) => item.id !== job.id)].slice(0, 5));
  }

  async function cancelModelEvaluation() {
    if (!modelEvaluationJob || modelEvaluationJob.status !== "running" || modelEvaluationCancelRequested) return;
    setModelEvaluationCancelRequested(true);
    setModelEvaluationError("");
    try {
      const job = await requestJSON<ModelEvaluationJob>(`/api/v1/models/evaluations/${encodeURIComponent(modelEvaluationJob.id)}`, { method: "DELETE" });
      setModelEvaluationJob(job);
      rememberModelEvaluation(job);
      if (job.status !== "running") setModelEvaluationCancelRequested(false);
    } catch (cause) {
      setModelEvaluationCancelRequested(false);
      setModelEvaluationError(cause instanceof Error ? cause.message : "The local evaluation could not be cancelled.");
    }
  }

  function downloadModelEvaluation(job: ModelEvaluationJob) {
    if (!job.evaluation) return;
    const blob = new Blob([JSON.stringify(job, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = `bhg-model-evaluation-${job.model.name.replace(/[^a-zA-Z0-9._-]/g, "_")}-${job.id}.json`;
    anchor.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  async function grantSelectedModel() {
    if (!selectedSource || !selectedModel || !modelConsentChecked) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const grant = await requestJSON<ModelGrant>("/api/v1/permissions/model-grants", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ source_id: selectedSource.id, model_name: selectedModel.name, model_digest: selectedModel.digest }),
      });
      setModelConsentChecked(false);
      setNotice(`Session grant ${grant.id} created for this source and model. Inference still requires a separate Analyze action.`);
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not create the source-specific grant.");
    } finally {
      setBusy(false);
    }
  }

  async function analyzeSelectedSource() {
    if (!selectedModelGrant || proposalAbortControllerRef.current) return;
    const controller = new AbortController();
    proposalAbortControllerRef.current = controller;
    setBusy(true);
    setError("");
    setNotice("");
    setProposalBatch(null);
    setProposalElapsedSeconds(0);
    setProposalRunState({ status: "running" });
    try {
      const batch = await requestJSON<ProposalBatch>("/api/v1/models/proposals", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ grant_id: selectedModelGrant.id }),
        signal: controller.signal,
      });
      setProposalBatch(batch);
      setProposalRunState({ status: "completed" });
      setNotice(`${batch.candidates.length} source-grounded proposal${batch.candidates.length === 1 ? "" : "s"} returned. Review each one; none is accepted automatically.`);
    } catch (cause) {
      if (cause instanceof Error && cause.name === "AbortError") {
        setProposalRunState({ status: "cancelled" });
        setNotice("Analysis cancelled. The local request was stopped; no proposal was saved.");
      } else {
        const failure = cause instanceof APIRequestError
          ? { code: cause.code, message: cause.message }
          : { code: "request_failed", message: cause instanceof Error ? cause.message : "Local proposal analysis failed." };
        setProposalRunState({ status: "failed", ...failure });
      }
    } finally {
      if (proposalAbortControllerRef.current === controller) proposalAbortControllerRef.current = null;
      setBusy(false);
    }
  }

  function cancelProposalAnalysis() {
    if (!proposalAbortControllerRef.current) return;
    setProposalRunState({ status: "cancelling" });
    proposalAbortControllerRef.current.abort();
  }

  async function revokeModelGrant(grantID: string) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await requestJSON<ModelGrant>(`/api/v1/permissions/model-grants/${encodeURIComponent(grantID)}`, { method: "DELETE" });
      setProposalBatch(null);
      setNotice("Grant revoked. Later inference calls using it are blocked.");
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not revoke this grant.");
    } finally {
      setBusy(false);
    }
  }

  async function reviewProposal(proposal: ModelProposal) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const span = await requestJSON<Span>(`/api/v1/sources/${encodeURIComponent(proposal.source_id)}/spans`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ start_byte: proposal.start_byte, end_byte: proposal.end_byte }),
      });
      setSelectedSourceID(proposal.source_id);
      setSavedSpan(span);
      setSelection(null);
      setPredicate(proposal.predicate);
      if (proposalNeedsManualValue(proposal)) {
        setAssertionValue("");
        setNotice(proposal.value_check_status === "markers_missing"
          ? "The proposed amount, date, currency, or term markers do not all appear in the quote. The model value was left blank; enter your own interpretation after reviewing the passage."
          : proposal.value_check_status === "markers_disavowed"
            ? "Nearby source text contains a negation, withdrawal, or prior-value cue. The model value was left blank; enter your own interpretation after reviewing the full passage."
            : proposal.value_check_status === "markers_unverified"
              ? "The source span for this check could not be verified. The model value was left blank; enter your own interpretation after reviewing the source."
              : "This response has no usable value-marker check. The model value was left blank; enter your own interpretation after reviewing the passage.");
      } else {
        setAssertionValue(proposal.value);
        setNotice("Proposal copied into the owner review form. The marker check is lexical only; verify meaning, units, negation, and interpretation before accepting.");
      }
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not open this proposal for review.");
    } finally {
      setBusy(false);
    }
  }

  async function handleImport(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setNotice("");
    setError("");
    const form = event.currentTarget;
    const input = form.elements.namedItem("source-file") as HTMLInputElement | null;
    const file = input?.files?.[0];
    if (!file) {
      setError("Choose a .txt or .md file first.");
      return;
    }
    if (file.size > maxSourceBytes) {
      setError("This session-only slice accepts files up to 1 MiB.");
      return;
    }
    const linkSyntheticLedger = syntheticLedgerLinkOnImport;
    setBusy(true);
    try {
      const contentType = /\.md$/i.test(file.name) ? "text/markdown; charset=utf-8" : "text/plain; charset=utf-8";
      const source = await requestJSON<Source>("/api/v1/sources", {
        method: "POST",
        headers: {
          "Content-Type": contentType,
          "X-BHG-Filename": encodeURIComponent(file.name),
          "X-BHG-Counterparty": encodeURIComponent(counterparty),
          "X-BHG-Project-ID": encodeURIComponent(projectID),
          "X-BHG-Agreement-ID": encodeURIComponent(agreementID),
        },
        body: await file.arrayBuffer(),
      });
      setSelectedSourceID(source.id);
      setFilename("");
      setCounterparty("");
      setProjectID("");
      setAgreementID("");
      setSyntheticLedgerLinkOnImport(false);
      setSyntheticLedgerSyncConfirmedKey("");
      await refresh();
      setSelectedSourceID(source.id);
      form.reset();
      if (linkSyntheticLedger) {
        try {
          await syncSourceToSyntheticExecutionLedger(source, "pending", true);
        } catch (cause) {
          const detail = cause instanceof Error ? cause.message : "the ledger did not accept the source";
          setError(`Imported ${source.filename} into this session, but the persistent synthetic-ledger link failed. ${detail}`);
        }
      } else {
        setNotice(`Imported ${source.filename}; SHA-256 ${source.sha256.slice(0, 16)}…`);
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not import this source.");
    } finally {
      setBusy(false);
    }
  }

  function handleSelect(event: SyntheticEvent<HTMLTextAreaElement>) {
    const target = event.currentTarget;
    const start = byteOffsetAt(target.value, target.selectionStart);
    const end = byteOffsetAt(target.value, target.selectionEnd);
    if (start === null || end === null || end <= start) {
      setSelection(null);
      setSavedSpan(null);
      return;
    }
    setSelection({ start, end });
    setSavedSpan(null);
  }

  async function saveSpan() {
    if (!selectedSourceID || !selection) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const span = await requestJSON<Span>(`/api/v1/sources/${encodeURIComponent(selectedSourceID)}/spans`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ start_byte: selection.start, end_byte: selection.end }),
      });
      setSavedSpan(span);
      setNotice(`Exact passage recorded at bytes ${span.start_byte}–${span.end_byte}.`);
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not record this passage.");
    } finally {
      setBusy(false);
    }
  }

  async function acceptAssertion(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!savedSpan) return;
    setBusy(true);
    setNotice("");
    setError("");
    try {
      const assertion = await requestJSON<Assertion>("/api/v1/assertions", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          span_id: savedSpan.id,
          project_id: projectID,
          agreement_id: agreementID,
          predicate,
          value: assertionValue,
          valid_from: validFrom,
          valid_until: validUntil,
          supersedes_assertion_id: supersedesAssertionID,
        }),
      });
      setPredicate("");
      setAssertionValue("");
      setValidFrom("");
      setValidUntil("");
      setSupersedesAssertionID("");
      setAssertionHistoryTargetID(assertion.id);
      setAssertionHistoryAsKnownAt(localDateTimeInputValue());
      setAssertionHistoryResult(null);
      setNotice(`Owner assertion ${assertion.id} recorded as version ${assertion.version}.`);
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not accept this assertion.");
    } finally {
      setBusy(false);
    }
  }

  async function receiveEvent(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (eventRecipientPreview?.event_kind !== eventKind) {
      setError("Preview matching profiles before routing this event.");
      return;
    }
    setBusy(true);
    setNotice("");
    setError("");
    try {
      let receipt: { event: EventRecord; wake_requests: WakeRequest[]; duplicate: boolean };
      if (preparedSnapshotComparisonEvent) {
        const [, baselineID, comparisonID] = eventExternalID.split(":");
        if (!baselineID || !comparisonID) throw new Error("Prepared source comparison reference is invalid. Reopen the comparison and prepare it again.");
        receipt = await requestJSON<{ event: EventRecord; wake_requests: WakeRequest[]; duplicate: boolean }>(
          `/api/v1/sources/${encodeURIComponent(baselineID)}/compare/${encodeURIComponent(comparisonID)}/event`,
          { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" },
        );
      } else {
        receipt = await requestJSON<{ event: EventRecord; wake_requests: WakeRequest[]; duplicate: boolean }>("/api/v1/events", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            kind: eventKind,
            source: eventKind === "email.message.received" ? "synthetic.email" : eventKind === "source.imported" ? "local.import" : "local.manual",
            external_id: eventExternalID.trim(),
            subject: eventSubject,
            body: eventBody,
          }),
        });
      }
      if (preparedSnapshotComparisonEvent) {
        setEventExternalID("");
        setEventKind("email.message.received");
      }
      setEventSubject("");
      setEventBody("");
      setEventRecipientPreview(null);
      setNotice(
        receipt.duplicate
          ? "This source event was already received; no duplicate wake was queued."
          : `${receipt.wake_requests.length} subscribed agent${receipt.wake_requests.length === 1 ? "" : "s"} queued from sleep.`,
      );
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not route this event.");
    } finally {
      setBusy(false);
    }
  }

  async function previewEventRecipients() {
    if (busy || eventPreviewBusy) return;
    setEventPreviewBusy(true);
    setNotice("");
    setError("");
    try {
      const preview = await requestJSON<WakeRecipientPreview>("/api/v1/events/preview", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ kind: eventKind }),
      });
      setEventRecipientPreview(preview);
    } catch (cause) {
      setEventRecipientPreview(null);
      setError(cause instanceof Error ? cause.message : "Could not preview the matching profiles.");
    } finally {
      setEventPreviewBusy(false);
    }
  }

  async function cancelWakeRequest(wakeID: string) {
    if (wakeActionID || busy) return;
    setWakeActionID(wakeID);
    setNotice("");
    setError("");
    try {
      const receipt = await requestJSON<{ wake_request: WakeRequest; changed: boolean }>(
        `/api/v1/wake-requests/${encodeURIComponent(wakeID)}`,
        { method: "DELETE" },
      );
      setNotice(receipt.changed
        ? "Wake cancelled before runtime. The synthetic event and cancellation remain in this session."
        : "This wake was already cancelled; no additional change was made.");
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not cancel this queued wake.");
    } finally {
      setWakeActionID("");
    }
  }

  async function prepareEventEvidenceImport(wakeID: string, eventID: string) {
    if (busy || eventEvidenceBusyID) return;
    setEventEvidenceBusyID(wakeID);
    setEventEvidenceWakeID(wakeID);
    setEventEvidenceError("");
    setEventEvidencePreview(null);
    try {
      const preview = await requestJSON<EventEvidencePreview>(`/api/v1/events/${encodeURIComponent(eventID)}/evidence-preview`);
      setEventEvidencePreview(preview);
    } catch (cause) {
      setEventEvidenceError(cause instanceof Error ? cause.message : "The exact event text could not be prepared for Evidence.");
    } finally {
      setEventEvidenceBusyID("");
    }
  }

  async function importEventAsEvidence() {
    const preview = eventEvidencePreview;
    if (!preview || busy || eventEvidenceBusyID) return;
    const wakeID = eventEvidenceWakeID;
    setEventEvidenceBusyID(wakeID || preview.event_id);
    setEventEvidenceError("");
    setNotice("");
    setError("");
    try {
      const result = await requestJSON<{ source: Source; created: boolean }>(`/api/v1/events/${encodeURIComponent(preview.event_id)}/evidence-source`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ event_payload_sha256: preview.event_payload_sha256, body_sha256: preview.body_sha256 }),
      });
      setEventEvidencePreview(null);
      setActivePanel("evidence");
      setSelectedSourceID(result.source.id);
      setSyntheticLedgerExtractionStateBySourceID((current) => current[result.source.id]
        ? current
        : { ...current, [result.source.id]: "pending" });
      setSyntheticLedgerSyncConfirmedKey("");
      setNotice(result.created
        ? `Added ${result.source.filename} to session Evidence as untrusted, unscoped text. Review and classify it before using it in a draft.`
        : `${result.source.filename} was already in session Evidence; opened the existing source without creating a duplicate.`);
      await refresh();
      setSelectedSourceID(result.source.id);
    } catch (cause) {
      setEventEvidenceError(cause instanceof Error ? cause.message : "The event text could not be added to session Evidence.");
    } finally {
      setEventEvidenceBusyID("");
    }
  }

  function openEventEvidenceSource(source: Source) {
    setActivePanel("evidence");
    setSelectedSourceID(source.id);
    setSyntheticLedgerSyncConfirmedKey("");
    setNotice(`${source.filename} is an untrusted event source in this session. Review its exact bytes before recording any interpretation.`);
  }

  function openSyntheticSourceFrontier() {
    setActivePanel("paypal");
    window.setTimeout(() => {
      const readiness = document.getElementById("paypal-readiness");
      if (readiness instanceof HTMLDetailsElement) readiness.open = true;
      window.requestAnimationFrame(() => {
        document.getElementById("wb-source-frontier-live")?.scrollIntoView({ behavior: "smooth", block: "start" });
      });
    }, 0);
  }

  async function prepareWakeAnalysis(wakeID: string) {
    if (busy || wakeAnalysisBusyID) return;
    setWakeAnalysisBusyID(wakeID);
    setWakeAnalysisError("");
    setWakeAnalysisConsent(false);
    setWakeAnalysisPreview(null);
    try {
      const preview = await requestJSON<WakeAnalysisPreview>(`/api/v1/wake-requests/${encodeURIComponent(wakeID)}/analysis-preview`);
      setWakeAnalysisPreview(preview);
    } catch (cause) {
      setWakeAnalysisError(cause instanceof Error ? cause.message : "The exact event packet could not be prepared.");
    } finally {
      setWakeAnalysisBusyID("");
    }
  }

  async function grantWakeAnalysis() {
    if (!wakeAnalysisPreview || !selectedModel || !wakeAnalysisConsent || busy || wakeAnalysisBusyID) return;
    const wakeID = wakeAnalysisPreview.wake_id;
    setWakeAnalysisBusyID(wakeID);
    setWakeAnalysisError("");
    setNotice("");
    setError("");
    try {
      await requestJSON<ModelGrant>(`/api/v1/wake-requests/${encodeURIComponent(wakeID)}/analysis-grants`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ source_sha256: wakeAnalysisPreview.source_sha256, model_name: selectedModel.name, model_digest: selectedModel.digest }),
      });
      setWakeAnalysisConsent(false);
      setNotice("Session permission granted for this exact event, local model, and review purpose. The model has not received a prompt yet.");
      await refresh();
    } catch (cause) {
      setWakeAnalysisError(cause instanceof Error ? cause.message : "The event-specific local review grant could not be created.");
    } finally {
      setWakeAnalysisBusyID("");
    }
  }

  async function analyzeWakeLocally() {
    if (!wakeAnalysisPreview || !wakeAnalysisModelGrant || busy || wakeAnalysisBusyID || wakeAnalysisAbortControllerRef.current) return;
    const controller = new AbortController();
    wakeAnalysisAbortControllerRef.current = controller;
    const wakeID = wakeAnalysisPreview.wake_id;
    setWakeAnalysisBusyID(wakeID);
    setWakeAnalysisError("");
    setNotice("");
    setError("");
    try {
      const response = await requestJSON<{ wake_request: WakeRequest; review_only: boolean }>(`/api/v1/wake-requests/${encodeURIComponent(wakeID)}/analysis`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ grant_id: wakeAnalysisModelGrant.id }),
        signal: controller.signal,
      });
      if (!response.review_only || response.wake_request.analysis?.status !== "completed_review_only") {
        throw new Error("The local result did not return in the required owner-review state.");
      }
      setOverview((current) => current ? {
        ...current,
        wakes: {
          ...current.wakes,
          wake_requests: current.wakes.wake_requests.map((wake) => wake.id === response.wake_request.id ? response.wake_request : wake),
        },
      } : current);
      setNotice("Local review finished. Its exact-quote suggestions are attached to the wake for your review; no assertion, memory, approval, or provider action was created.");
    } catch (cause) {
      if (cause instanceof Error && cause.name === "AbortError") {
        setNotice("Local review cancelled. No suggestions were retained.");
        void refresh().catch(() => undefined);
      } else {
        setWakeAnalysisError(cause instanceof Error ? cause.message : "Local event review could not complete.");
        void refresh().catch(() => undefined);
      }
    } finally {
      if (wakeAnalysisAbortControllerRef.current === controller) wakeAnalysisAbortControllerRef.current = null;
      setWakeAnalysisBusyID("");
    }
  }

  function cancelWakeAnalysis() {
    if (!wakeAnalysisAbortControllerRef.current) return;
    wakeAnalysisAbortControllerRef.current.abort();
  }

  async function revokeWakeAnalysisGrant(grantID: string) {
    setWakeAnalysisError("");
    try {
      await requestJSON<ModelGrant>(`/api/v1/permissions/model-grants/${encodeURIComponent(grantID)}`, { method: "DELETE" });
      setNotice("Event-specific permission revoked. Any active local review using it is cancelled.");
      await refresh();
    } catch (cause) {
      setWakeAnalysisError(cause instanceof Error ? cause.message : "The local review grant could not be revoked.");
    }
  }

  async function updateAgentSubscriptions(agent: Agent, kind: string, subscribed: boolean) {
    if (subscriptionActionID || busy) return;
    const next = new Set(agent.subscriptions);
    if (subscribed) next.add(kind);
    else next.delete(kind);
    setSubscriptionActionID(agent.id);
    setNotice("");
    setError("");
    try {
      const updated = await requestJSON<Agent>(`/api/v1/agents/${encodeURIComponent(agent.id)}/subscriptions`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ subscriptions: [...next] }),
      });
      setEventRecipientPreview(null);
      setNotice(`Wake subscriptions updated for ${updated.name}. The new selection applies to future events; existing queued wakes are unchanged.`);
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not update this profile's wake subscriptions.");
    } finally {
      setSubscriptionActionID("");
    }
  }

  function updateDraftForm(patch: Partial<InvoiceDraftForm>) {
    draftPreviewRequestGeneration.current += 1;
    setDraftPreviewBusy(false);
    setDraftFormState((current) => normalizeInvoiceDraftForm({ ...normalizeInvoiceDraftForm(current), ...patch }));
    setDraftPreview(null);
    setDraftPreviewError("");
    setSyntheticDraftReservationConsent(false);
    setSyntheticDraftReservationError("");
    setSyntheticDraftReservationReceipt(null);
    setNotice("");
  }

  function updateDraftLine(id: string, field: InvoiceDraftLineField, value: string) {
    updateDraftForm({
      items: draftForm.items.map((item) => item.id === id ? { ...item, [field]: value, supportReviewed: false } : item),
    });
  }

  function updateDraftLineEvidence(id: string, assertionID: string, selected: boolean) {
    updateDraftForm({
      items: draftForm.items.map((item) => {
        if (item.id !== id) return item;
        const evidenceIDs = selected
          ? [...new Set([...item.evidenceIDs, assertionID])]
          : item.evidenceIDs.filter((currentID) => currentID !== assertionID);
        return { ...item, evidenceIDs, supportReviewed: false };
      }),
    });
  }

  function reviewDraftLineSupport(id: string, reviewed: boolean) {
    updateDraftForm({ items: draftForm.items.map((item) => item.id === id ? { ...item, supportReviewed: reviewed } : item) });
  }

  function removeDraftLine(id: string) {
    const items = draftForm.items.filter((item) => item.id !== id);
    const linkedIDs = new Set(items.flatMap((item) => item.evidenceIDs));
    updateDraftForm({ items, evidenceIDs: draftForm.evidenceIDs.filter((evidenceID) => linkedIDs.has(evidenceID)) });
  }

  function draftPreviewRequestPayload(selectedAssertions: Assertion[], operationID?: string) {
    return {
      ...(operationID ? { operation_id: operationID } : {}),
      invoice_date: draftForm.invoiceDate,
      currency_code: draftForm.currencyCode,
      invoicer_given_name: draftForm.invoicerGivenName,
      invoicer_surname: draftForm.invoicerSurname,
      invoicer_business_name: draftForm.invoicerBusinessName,
      invoicer_email: draftForm.invoicerEmail,
      recipient_given_name: draftForm.recipientGivenName,
      recipient_surname: draftForm.recipientSurname,
      recipient_email: draftForm.recipientEmail,
      memo: draftForm.memo,
      items: draftForm.items.map((item) => ({
        name: item.name,
        description: item.description,
        quantity: Number(item.quantity),
        unit_amount: item.unitAmount,
        evidence: item.evidenceIDs.map((id) => {
          const assertion = selectedAssertions.find((candidate) => candidate.id === id);
          return { assertion_id: id, version: assertion?.version ?? 0 };
        }),
        support_reviewed: item.supportReviewed,
      })),
      evidence: selectedAssertions.map((item) => ({ assertion_id: item.id, version: item.version })),
    };
  }

  async function refreshDraftPreviewForOperation(operationID: string, expectedGeneration: number, refreshedNotice?: string) {
    if (expectedGeneration !== draftPreviewRequestGeneration.current) return;
    if (!overview || !conflictStatusAvailable) {
      setDraftPreview(null);
      setDraftPreviewError("The existing draft candidate could not be refreshed. Build a new preview after reviewing the current evidence.");
      return;
    }
    const selectedAssertions = draftForm.evidenceIDs
      .map((id) => overview.evidence.assertions.find((item) => item.id === id))
      .filter((item): item is Assertion => item !== undefined);
    if (selectedAssertions.length !== draftForm.evidenceIDs.length) {
      setDraftPreview(null);
      setDraftPreviewError("A selected assertion changed while the source scope was being classified. Review the current evidence and build a new preview.");
      return;
    }
    const requestGeneration = ++draftPreviewRequestGeneration.current;
    setDraftPreviewBusy(true);
    setDraftPreviewError("");
    setSyntheticDraftReservationConsent(false);
    setSyntheticDraftReservationError("");
    setSyntheticDraftReservationReceipt(null);
    try {
      const refreshed = await requestJSON<DraftPreviewResponse>("/api/v1/execution/drafts/preview", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(draftPreviewRequestPayload(selectedAssertions, operationID)),
      });
      if (requestGeneration !== draftPreviewRequestGeneration.current) return;
      if (refreshed.preview.candidate_operation_id !== operationID) {
        throw new Error("The refreshed source check returned a different draft candidate. Review a new preview before continuing.");
      }
      setDraftPreview(refreshed);
      setNotice(refreshedNotice ?? `Source scope was applied to the same draft candidate ${operationID}. Review its updated blockers before saving.`);
    } catch (cause) {
      if (requestGeneration !== draftPreviewRequestGeneration.current) return;
      setDraftPreview(null);
      setDraftPreviewError(cause instanceof Error ? cause.message : "Could not refresh the draft after source classification.");
    } finally {
      if (requestGeneration === draftPreviewRequestGeneration.current) setDraftPreviewBusy(false);
    }
  }

  async function previewInvoiceDraft(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const requestGeneration = ++draftPreviewRequestGeneration.current;
    setDraftPreview(null);
    setDraftPreviewError("");
    setSyntheticDraftReservationConsent(false);
    setSyntheticDraftReservationError("");
    setSyntheticDraftReservationReceipt(null);
    setError("");
    setNotice("");
    if (!conflictStatusAvailable) {
      setDraftPreviewError("The connected BHG core does not report evidence conflict status. Update or restart the core before preparing an invoice draft.");
      return;
    }
    if (!overview || draftForm.evidenceIDs.length === 0) {
      setDraftPreviewError("Select at least one current, owner-accepted assertion to preview this draft.");
      return;
    }
    if (draftForm.evidenceIDs.length > 32) {
      setDraftPreviewError("A preview can bind at most 32 evidence assertions.");
      return;
    }
    if (draftForm.items.some((item) => !Number.isSafeInteger(Number(item.quantity)) || Number(item.quantity) < 1)) {
      setDraftPreviewError("Every line item needs a whole-number quantity greater than zero.");
      return;
    }
    if (!allDraftLinesReviewed) {
      setDraftPreviewError("Link at least one selected source assertion to every invoice line and confirm that you reviewed its exact passage.");
      return;
    }
    if (!allDraftEvidenceMapped) {
      setDraftPreviewError("Every selected source assertion must be linked to at least one invoice line.");
      return;
    }
    const selectedAssertions = draftForm.evidenceIDs
      .map((id) => overview.evidence.assertions.find((item) => item.id === id))
      .filter((item): item is Assertion => item !== undefined);
    if (selectedAssertions.length !== draftForm.evidenceIDs.length) {
      setDraftPreviewError("One selected assertion is no longer available. Refresh the workbench and review the evidence again.");
      return;
    }

    setDraftPreviewBusy(true);
    try {
      const preview = await requestJSON<DraftPreviewResponse>("/api/v1/execution/drafts/preview", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(draftPreviewRequestPayload(selectedAssertions)),
      });
      if (requestGeneration !== draftPreviewRequestGeneration.current) return;
      setDraftPreview(preview);
      setNotice("Exact sandbox payload previewed in this session. Nothing was reserved or sent.");
    } catch (cause) {
      if (requestGeneration !== draftPreviewRequestGeneration.current) return;
      setDraftPreviewError(cause instanceof Error ? cause.message : "Could not build the invoice preview.");
    } finally {
      if (requestGeneration === draftPreviewRequestGeneration.current) setDraftPreviewBusy(false);
    }
  }

  async function reserveSyntheticDraftForReview() {
    if (!draftPreview || !syntheticDraftReservationConsent || syntheticDraftReservationBusy) return;
    const selectedAssertions = draftForm.evidenceIDs
      .map((id) => overview?.evidence.assertions.find((item) => item.id === id))
      .filter((item): item is Assertion => item !== undefined);
    if (selectedAssertions.length !== draftForm.evidenceIDs.length) {
      setSyntheticDraftReservationError("One selected assertion is no longer available. Refresh the workbench and review the evidence again.");
      return;
    }
    if (draftPreview.source_frontier_status !== "checked" || draftPreview.blocking_sources.length > 0) {
      setSyntheticDraftReservationError("The source frontier is not clear and complete. Resolve its blockers and review a fresh preview before saving.");
      return;
    }
    const draft = {
      operation_id: draftPreview.preview.candidate_operation_id,
      invoice_date: draftForm.invoiceDate,
      currency_code: draftForm.currencyCode,
      invoicer_given_name: draftForm.invoicerGivenName,
      invoicer_surname: draftForm.invoicerSurname,
      invoicer_business_name: draftForm.invoicerBusinessName,
      invoicer_email: draftForm.invoicerEmail,
      recipient_given_name: draftForm.recipientGivenName,
      recipient_surname: draftForm.recipientSurname,
      recipient_email: draftForm.recipientEmail,
      memo: draftForm.memo,
      items: draftForm.items.map((item) => ({
        name: item.name,
        description: item.description,
        quantity: Number(item.quantity),
        unit_amount: item.unitAmount,
        evidence: item.evidenceIDs.map((id) => {
          const assertion = selectedAssertions.find((candidate) => candidate.id === id);
          return { assertion_id: id, version: assertion?.version ?? 0 };
        }),
        support_reviewed: item.supportReviewed,
      })),
      evidence: selectedAssertions.map((item) => ({ assertion_id: item.id, version: item.version })),
    };
    setSyntheticDraftReservationBusy(true);
    setSyntheticDraftReservationError("");
    try {
      const receipt = await requestJSON<PayPalDraftReservationReceipt>("/api/v1/execution/drafts/reserve", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          draft,
          expected_payload_sha256: draftPreview.preview.payload_sha256,
          synthetic_only_confirmed: true,
        }),
      });
      if (!receipt || receipt.operation_id !== draftPreview.preview.candidate_operation_id ||
        receipt.payload_sha256 !== draftPreview.preview.payload_sha256 || receipt.synthetic_only_confirmed !== true ||
        receipt.approval_created !== false || receipt.provider_contacted !== false ||
        receipt.authorization_status !== "pending" || receipt.execution_status !== "draft") {
        throw new Error("The running core did not return the local review-only reservation contract. No approval or provider action is available.");
      }
      setSyntheticDraftReservationReceipt(receipt);
      setSyntheticDraftReservationConsent(false);
      setNotice("Synthetic draft saved to the local review ledger. No approval was created and PayPal was not contacted.");
      await refreshExecutionActivity();
    } catch (cause) {
      if (cause instanceof APIRequestError && cause.code === "same_user_isolation_unqualified") {
        setSyntheticDraftReservationError("No draft was saved. This development copy lacks qualified same-user isolation. Next: use the installed test package after its owner-isolation checks pass.");
      } else if (cause instanceof APIRequestError &&
        (cause.code === "source_frontier_blocked" || cause.code === "source_frontier_unavailable")) {
        const details = cause.payload as {
          source_frontier_status?: DraftPreviewResponse["source_frontier_status"];
          blocking_sources?: DraftPreviewResponse["blocking_sources"];
          frontier_message?: string;
        };
        setDraftPreview((current) => {
          if (!current) return current;
          const sourceStatus = details.source_frontier_status;
          const blockers = Array.isArray(details.blocking_sources) ? details.blocking_sources : [];
          const frontierMessage = typeof details.frontier_message === "string" ? details.frontier_message : "";
          const remainingBlockers = current.blockers.filter((blocker) =>
            !blocker.includes("unresolved-source frontier") &&
            !blocker.includes("unresolved synthetic sources match"));
          return {
            ...current,
            source_frontier_status: sourceStatus === "checked" || sourceStatus === "incomplete" || sourceStatus === "unavailable"
              ? sourceStatus
              : "unavailable",
            blocking_sources: blockers,
            blockers: frontierMessage ? [...remainingBlockers, frontierMessage] : remainingBlockers,
          };
        });
        setSyntheticDraftReservationConsent(false);
      }
      setSyntheticDraftReservationError(cause instanceof Error ? cause.message : "Could not save the synthetic draft for local review.");
    } finally {
      setSyntheticDraftReservationBusy(false);
    }
  }

  async function loadSyntheticDraftReview(operationID: string) {
    if (executionDraftReviewBusyOperationID) return;
    setExecutionDraftReviewBusyOperationID(operationID);
    setExecutionDraftReviewErrorByOperation((current) => {
      const next = { ...current };
      delete next[operationID];
      return next;
    });
    try {
      const review = await requestJSON<PayPalDraftReview>(`/api/v1/execution/operations/${encodeURIComponent(operationID)}/draft-review`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ confirm_sensitive_review: true }),
      });
      if (!review || review.operation_id !== operationID || review.read_only !== true ||
        review.synthetic_only_confirmed !== true || review.provider_writes_enabled !== false ||
        review.can_approve !== false || review.approval_status !== "not_created" || !Array.isArray(review.approval_blockers) ||
        !Array.isArray(review.evidence) || !review.payload || typeof review.payload.detail?.invoice_number !== "string") {
        throw new Error("The running core did not return a verified read-only synthetic draft review.");
      }
      setExecutionDraftReviewByOperation((current) => ({ ...current, [operationID]: review }));
    } catch (cause) {
      const reviewError = cause instanceof APIRequestError && cause.code === "draft_approval_revoked_stale_evidence"
        ? "The prior exact approval was revoked because its source evidence changed. Review the current evidence and prepare a new draft for fresh review. Approval and PayPal dispatch are unavailable in this build. No PayPal request was made."
        : cause instanceof Error ? cause.message : "Could not load the exact local draft review.";
      setExecutionDraftReviewErrorByOperation((current) => ({
        ...current,
        [operationID]: reviewError,
      }));
    } finally {
      setExecutionDraftReviewBusyOperationID("");
    }
  }

  async function beginSyntheticDraftApproval(operationID: string) {
    const review = executionDraftReviewByOperation[operationID];
    if (!review || !draftApprovalConfirmedByOperation[operationID] || !sensitiveAuthorizationAvailable ||
      !paypalDraftCapability?.active || paypalDraftCapability.account_reference !== review.account_reference ||
      review.authorization_status !== "pending" || review.execution_status !== "draft" || review.provider_writes_enabled) return;
    setDraftApprovalBusyOperationID(operationID);
    setDraftApprovalErrorByOperation((current) => ({ ...current, [operationID]: "" }));
    setDraftApprovalNoticeByOperation((current) => ({ ...current, [operationID]: "" }));
    try {
      if (!window.PublicKeyCredential || !navigator.credentials) {
        throw new Error("This packaged browser does not expose WebAuthn credentials.");
      }
      const options = await requestJSON<PayPalDraftApprovalOptions>(
        `/api/v1/execution/operations/${encodeURIComponent(operationID)}/approval/options`,
        { method: "POST", body: JSON.stringify({ confirm_exact_action: true }) },
      );
      if (!options || !options.ceremony_id || !/^[a-f0-9]{64}$/.test(options.action_sha256) ||
        options.action.action_id !== `paypal-draft-approval:${operationID}` ||
        options.action.operation !== "invoice.draft.create" || options.action.account_identity !== review.account_reference ||
        options.action.payload_sha256 !== review.payload_sha256 || options.action.evidence_sha256 !== review.evidence_sha256 ||
        options.action.policy_id !== review.policy_id || options.action.policy_version !== review.policy_version ||
        JSON.stringify(options.payload) !== JSON.stringify(review.payload) ||
        JSON.stringify(options.evidence) !== JSON.stringify(review.evidence) ||
        !options.options?.publicKey?.challenge || Date.parse(options.expires_at) <= Date.now()) {
        throw new Error("BHG did not return a fresh challenge for the exact reviewed Sandbox draft. No approval was recorded.");
      }
      setDraftApprovalOptionsByOperation((current) => ({ ...current, [operationID]: options }));
    } catch (cause) {
      setDraftApprovalErrorByOperation((current) => ({
        ...current,
        [operationID]: cause instanceof Error ? cause.message : "Could not prepare fresh owner verification for this draft.",
      }));
    } finally {
      setDraftApprovalBusyOperationID("");
    }
  }

  async function completeSyntheticDraftApproval(operationID: string) {
    const options = draftApprovalOptionsByOperation[operationID];
    if (!options || !draftApprovalConfirmedByOperation[operationID] || !sensitiveAuthorizationAvailable) return;
    setDraftApprovalBusyOperationID(operationID);
    setDraftApprovalErrorByOperation((current) => ({ ...current, [operationID]: "" }));
    setDraftApprovalNoticeByOperation((current) => ({ ...current, [operationID]: "" }));
    try {
      let credential: Credential | null;
      try {
        credential = await navigator.credentials.get({ publicKey: prepareRequestOptions(options.options.publicKey) });
        if (!(credential instanceof PublicKeyCredential)) throw new Error("The authenticator did not return a public-key assertion.");
      } catch (cause) {
        let cancellationMessage = "";
        try {
          await requestJSON(`/api/v1/execution/operations/${encodeURIComponent(operationID)}/approval/cancel`, {
            method: "POST",
            body: JSON.stringify({ ceremony_id: options.ceremony_id }),
          });
        } catch {
          cancellationMessage = " The service could not confirm challenge cancellation; this challenge expires within two minutes. No assertion was sent.";
        }
        throw new Error(ownerVerificationFailure(cause, "action") + cancellationMessage);
      }
      const receipt = await requestJSON<PayPalDraftApprovalReceipt>(
        `/api/v1/execution/operations/${encodeURIComponent(operationID)}/approval/complete`,
        {
          method: "POST",
          body: JSON.stringify({ ceremony_id: options.ceremony_id, assertion: serializePublicKeyCredential(credential) }),
        },
      );
      if (!receipt || receipt.operation_id !== operationID || !receipt.approval_id ||
        receipt.authorization_status !== "approved" || receipt.execution_status !== "pending" ||
        receipt.provider_contacted !== false || receipt.dispatch_readiness?.provider_writes_enabled !== false) {
        throw new Error("The service did not confirm a durable exact approval with provider writes still disabled. Refresh activity before retrying.");
      }
      setDraftApprovalReceiptByOperation((current) => ({ ...current, [operationID]: receipt }));
      setDraftApprovalNoticeByOperation((current) => ({
        ...current,
        [operationID]: "Fresh owner verification was recorded for this exact synthetic draft. No PayPal request was sent; the independent dispatch gates remain blocked.",
      }));
      setDraftApprovalOptionsByOperation((current) => {
        const next = { ...current };
        delete next[operationID];
        return next;
      });
      setDraftApprovalConfirmedByOperation((current) => ({ ...current, [operationID]: false }));
      setExecutionDraftReviewByOperation((current) => {
        const next = { ...current };
        delete next[operationID];
        return next;
      });
      await refreshExecutionActivity();
    } catch (cause) {
      let savedApproval = false;
      try {
        const snapshot = await requestJSON<ExecutionActivitySnapshot>("/api/v1/execution/operations");
        const latest = snapshot.operations.find((item) => item.operation_id === operationID);
        savedApproval = latest?.authorization_status === "approved" && latest.execution_status === "pending";
      } catch {
        savedApproval = false;
      }
      if (savedApproval) {
        setDraftApprovalNoticeByOperation((current) => ({
          ...current,
          [operationID]: "BHG recovered the durable approved/pending state after the response was interrupted. No provider request was sent. Review the activity timestamp and dispatch blockers before continuing.",
        }));
        setDraftApprovalErrorByOperation((current) => ({ ...current, [operationID]: "" }));
      } else {
        setDraftApprovalErrorByOperation((current) => ({
          ...current,
          [operationID]: cause instanceof Error ? cause.message : "The exact draft approval did not complete. Refresh activity before retrying.",
        }));
      }
      setDraftApprovalOptionsByOperation((current) => {
        const next = { ...current };
        delete next[operationID];
        return next;
      });
    } finally {
      setDraftApprovalBusyOperationID("");
    }
  }

  async function refreshDispatchReadiness() {
    const requestGeneration = ++dispatchReadinessRequestGeneration.current;
    setDispatchReadiness(null);
    setDispatchReadinessError("");
    try {
      const readiness = await requestJSON<DispatchReadiness>("/api/v1/execution/gates");
      if (requestGeneration !== dispatchReadinessRequestGeneration.current) return;
      if (!readiness || !Array.isArray(readiness.gates) || readiness.gates.length !== 6 || typeof readiness.provider_writes_enabled !== "boolean") {
        throw new Error("The running BHG core does not provide the current six-gate readiness contract.");
      }
      setDispatchReadiness(readiness);
    } catch (cause) {
      if (requestGeneration !== dispatchReadinessRequestGeneration.current) return;
      setDispatchReadiness(null);
      setDispatchReadinessError(cause instanceof Error
        ? `${cause.message} Provider actions remain closed.`
        : "The running core does not publish the current gate-readiness view. Provider actions remain closed.");
    }
  }

  async function refreshExecutionSourceFrontier() {
    const requestGeneration = ++executionSourceFrontierRequestGeneration.current;
    setExecutionSourceFrontierBusy(true);
    setExecutionSourceFrontierError("");
    try {
      const snapshot = await requestJSON<ExecutionSourceFrontier>("/api/v1/execution/source-frontier");
      if (requestGeneration !== executionSourceFrontierRequestGeneration.current) return;
      if (!snapshot || !Array.isArray(snapshot.sources) || typeof snapshot.truncated !== "boolean" || snapshot.read_only !== true) {
        throw new Error("The running BHG core does not provide the current source-frontier contract.");
      }
      setExecutionSourceFrontier(snapshot);
      setExecutionSourceScopeDrafts((current) => {
        const next = { ...current };
        for (const source of snapshot.sources) {
          if (!next[source.source_id]) {
            next[source.source_id] = { extractionConfirmed: false };
          }
        }
        return next;
      });
    } catch (cause) {
      if (requestGeneration !== executionSourceFrontierRequestGeneration.current) return;
      setExecutionSourceFrontier(null);
      setExecutionSourceFrontierError(cause instanceof Error ? cause.message : "The execution source frontier could not be loaded.");
    } finally {
      if (requestGeneration === executionSourceFrontierRequestGeneration.current) setExecutionSourceFrontierBusy(false);
    }
  }

  async function syncSourceToSyntheticExecutionLedger(
    source: Source,
    extractionState: "pending" | "failed" | "extracted" = syntheticLedgerExtractionStateBySourceID[source.id] ?? "pending",
    confirmSyntheticOnly = syntheticLedgerSyncConfirmedKey === syntheticSourceSyncConsentKey(source, extractionState),
  ) {
    if (!confirmSyntheticOnly || executionSourceSyncBusyID) return;
    const acceptedAssertionsAtSync = acceptedSourceAssertionVersions(source.id);
    const assertionSetKeyAtSync = JSON.stringify(acceptedAssertionsAtSync);
    setExecutionSourceSyncBusyID(source.id);
    setExecutionSourceFrontierError("");
    setNotice("");
    try {
      const importRoute = extractionState === "extracted"
        ? "/api/v1/execution/source-frontier/import"
        : "/api/v1/execution/source-frontier/import-unscoped";
      const result = await requestJSON<ExecutionSyntheticSourceImport>(importRoute, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          source_id: source.id,
          extraction_state: extractionState,
          confirm_synthetic_only: true,
          expected_source_sha256: source.sha256,
          expected_filename: source.filename,
          expected_content_type: source.content_type ?? "",
          expected_counterparty_hint: source.counterparty_hint ?? "",
          expected_project_id: source.project_id ?? "",
          expected_agreement_id: source.agreement_id ?? "",
          expected_accepted_assertions: acceptedAssertionsAtSync,
        }),
      });
      if (!result || !result.source || !Number.isInteger(result.assertion_versions_linked) || result.assertion_versions_linked < 0) {
        throw new Error("The running BHG core does not return the current synthetic evidence sync contract.");
      }
      const entry = result.source;
      setSyntheticLedgerExtractionStateBySourceID((current) => ({ ...current, [source.id]: entry.extraction_state }));
      setSyntheticSourceStatusByID((current) => ({ ...current, [source.id]: {
        extractionState: entry.extraction_state,
        assertionVersions: result.assertion_versions_linked,
        assertionDigest: result.assertion_evidence_sha256 ?? "",
        assertionSetKey: assertionSetKeyAtSync,
      } }));
      setSyntheticLedgerSyncConfirmedKey("");
      setDraftPreview(null);
      await refreshExecutionSourceFrontier();
      setNotice(`Source ${source.id} and ${result.assertion_versions_linked} accepted assertion version${result.assertion_versions_linked === 1 ? "" : "s"} are linked to the synthetic execution ledger as ${entry.extraction_state}. Their bytes and exact spans are stored in local synthetic SQLite operation data, not in a qualified protected personal-data vault. Pending/failed imports start unscoped; only a current owner-accepted assertion can narrow the blocker, and the extraction state still blocks the draft.`);
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "Could not copy this synthetic source to the execution ledger.";
      setExecutionSourceFrontierError(message);
      throw new Error(message);
    } finally {
      setExecutionSourceSyncBusyID("");
    }
  }

  async function completeSyntheticSourceExtraction(source: ExecutionSourceFrontierEntry) {
    const draft = executionSourceScopeDrafts[source.source_id];
    if (!source.session_imported || !draft?.extractionConfirmed || executionSourceExtractionBusyID) return;
    setExecutionSourceExtractionBusyID(source.source_id);
    setExecutionSourceFrontierError("");
    setNotice("");
    try {
      const updated = await requestJSON<ExecutionSourceFrontierEntry>(
        `/api/v1/execution/source-frontier/${encodeURIComponent(source.source_id)}/extraction`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ confirm_synthetic_only: true, confirm_extracted: true }),
        },
      );
      setSyntheticSourceStatusByID((current) => ({
        ...current,
        [source.source_id]: {
          extractionState: updated.extraction_state,
          assertionVersions: current[source.source_id]?.assertionVersions ?? 0,
          assertionDigest: current[source.source_id]?.assertionDigest ?? "",
          assertionSetKey: current[source.source_id]?.assertionSetKey ?? "",
        },
      }));
      setSyntheticLedgerExtractionStateBySourceID((current) => ({ ...current, [source.source_id]: updated.extraction_state }));
      setExecutionSourceScopeDrafts((current) => ({ ...current, [source.source_id]: { ...draft, extractionConfirmed: false } }));
      setDraftPreview(null);
      await refreshExecutionSourceFrontier();
      setSelectedSourceID(source.source_id);
      setActivePanel("evidence");
      setNotice(`Synthetic extraction completion for ${source.filename} is recorded in the append-only execution history. Review its exact passages in Evidence and record only owner-reviewed assertions. This rehearsal remains synthetic; no provider request was made.`);
    } catch (cause) {
      setExecutionSourceFrontierError(cause instanceof Error ? cause.message : "Could not record synthetic extraction completion.");
    } finally {
      setExecutionSourceExtractionBusyID("");
    }
  }

  async function checkPayPalSandboxScopes() {
    if (!paypalProbeConsent || paypalIsolationUnqualified) return;
    setPaypalProbeBusy(true);
    setPaypalProbeError("");
    setNotice("");
    try {
      const status = await requestJSON<PayPalSandboxScopeStatus>("/api/v1/execution/paypal/sandbox-scopes", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: "{}",
      });
      setPaypalScopeStatus(status);
      setPaypalScopeConfigured(true);
      setPaypalScopeLoaded(true);
      setPaypalProbeConsent(false);
      await refreshDispatchReadiness();
      setNotice("PayPal Sandbox app-scope check recorded locally. No invoice endpoint was called, and the merchant-account gate remains closed.");
    } catch (cause) {
      setPaypalProbeError(cause instanceof Error ? cause.message : "Could not check PayPal Sandbox permissions.");
    } finally {
      setPaypalProbeBusy(false);
    }
  }

  async function refreshPayPalInvoiceReadCheck() {
    try {
      const snapshot = await requestJSON<PayPalSandboxInvoiceReadCheckSnapshot>("/api/v1/execution/paypal/invoice-read-check");
      setPaypalInvoiceReadCheckConfigured(snapshot.configured === true);
      setPaypalInvoiceReadCheckStatus(snapshot.status ?? null);
      setPaypalInvoiceReadCheckError("");
    } catch (cause) {
      setPaypalInvoiceReadCheckError(cause instanceof Error ? cause.message : "The saved PayPal invoice-read check could not be loaded.");
    } finally {
      setPaypalInvoiceReadCheckLoaded(true);
    }
  }

  async function refreshPayPalQualificationReadiness() {
    try {
      const readiness = await requestJSON<PayPalQualificationReadiness>("/api/v1/execution/paypal/qualification");
      if (!readiness || !Array.isArray(readiness.blockers) || typeof readiness.ready !== "boolean" ||
        readiness.build?.api_contract_version !== workbenchAPIContractVersion) {
        throw new Error("The running BHG core does not provide the current qualification contract. Restart it from this checkout.");
      }
      setPaypalQualificationReadiness(readiness);
      setPaypalQualificationError("");
    } catch (cause) {
      setPaypalQualificationError(cause instanceof Error ? cause.message : "The Sandbox qualification readiness could not be loaded.");
    } finally {
      setPaypalQualificationLoaded(true);
    }
  }

  async function refreshPayPalQualificationRuns() {
    try {
      const snapshot = await requestJSON<{ runs: PayPalQualificationRunSummary[]; read_only: boolean }>("/api/v1/execution/paypal/qualification/runs");
      if (!snapshot || snapshot.read_only !== true || !Array.isArray(snapshot.runs)) {
        throw new Error("The running core does not provide the current qualification receipt history contract.");
      }
      setPaypalQualificationRuns(snapshot.runs);
      setPaypalQualificationError("");
    } catch (cause) {
      setPaypalQualificationError(cause instanceof Error ? cause.message : "Saved Sandbox qualification receipts could not be loaded.");
    } finally {
      setPaypalQualificationRunsLoaded(true);
    }
  }

  async function preparePayPalQualification() {
    if (paypalIsolationUnqualified || paypalQualificationBusy || paypalQualificationPlan) return;
    setPaypalQualificationBusy(true);
    setPaypalQualificationError("");
    setPaypalQualificationResult(null);
    try {
      const plan = await requestJSON<PayPalQualificationPlan>("/api/v1/execution/paypal/qualification/plans", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ draft: {
          invoicer_email: paypalQualificationDraft.invoicerEmail,
          recipient_email: paypalQualificationDraft.recipientEmail,
        } }),
      });
      if (!plan || plan.normal_dispatch_enabled || plan.provider_draft_may_remain !== true ||
        !plan.payload_sha256 || !plan.confirmation_phrase || plan.callback_url !== paypalQualificationReadiness?.callback_url) {
        throw new Error("The running core returned an incomplete or unexpected qualification plan. No invoice call was made.");
      }
      setPaypalQualificationPlan(plan);
      setPaypalQualificationPhrase("");
      setPaypalQualificationOwnerConfirmed(false);
      await refreshPayPalQualificationReadiness();
    } catch (cause) {
      setPaypalQualificationError(cause instanceof Error ? cause.message : "Could not prepare the synthetic Sandbox qualification review.");
    } finally {
      setPaypalQualificationBusy(false);
    }
  }

  async function cancelPayPalQualification() {
    const plan = paypalQualificationPlan;
    if (!plan || paypalQualificationBusy) return;
    setPaypalQualificationBusy(true);
    setPaypalQualificationError("");
    try {
      await requestJSON<void>(`/api/v1/execution/paypal/qualification/plans/${encodeURIComponent(plan.run_id)}`, { method: "DELETE" });
      setPaypalQualificationPlan(null);
      setPaypalQualificationPhrase("");
      setPaypalQualificationOwnerConfirmed(false);
    } catch (cause) {
      setPaypalQualificationError(cause instanceof Error ? cause.message : "The prepared Sandbox review could not be cancelled.");
    } finally {
      setPaypalQualificationBusy(false);
    }
  }

  async function runPayPalQualification() {
    const plan = paypalQualificationPlan;
    if (paypalIsolationUnqualified || !plan || !paypalQualificationOwnerConfirmed || paypalQualificationPhrase !== plan.confirmation_phrase || paypalQualificationBusy) return;
    setPaypalQualificationBusy(true);
    setPaypalQualificationError("");
    try {
      const response = await requestJSON<{ result: PayPalQualificationResult }>(
        `/api/v1/execution/paypal/qualification/runs/${encodeURIComponent(plan.run_id)}`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            owner_confirmed: true,
            run_id: plan.run_id,
            account_reference: plan.account_reference,
            identity_check_id: plan.identity_check_id,
            callback_url: plan.callback_url,
            payload_sha256: plan.payload_sha256,
            confirmation_phrase: paypalQualificationPhrase,
          }),
        },
      );
      if (!response?.result || response.result.normal_dispatch_enabled || response.result.run_id !== plan.run_id) {
        throw new Error("The running core returned an incomplete qualification result. Do not repeat the run; inspect its receipt state.");
      }
      setPaypalQualificationResult(response.result);
      setPaypalQualificationPlan(null);
      setPaypalQualificationPhrase("");
      setPaypalQualificationOwnerConfirmed(false);
      await refreshPayPalQualificationReadiness();
      await refreshPayPalQualificationRuns();
      await refreshDispatchReadiness();
    } catch (cause) {
      setPaypalQualificationError(cause instanceof Error ? cause.message : "The Sandbox qualification run could not be started.");
    } finally {
      setPaypalQualificationBusy(false);
    }
  }

  async function checkPayPalInvoiceReadEndpoint() {
    if (paypalIsolationUnqualified || !paypalInvoiceReadCheckConsent || paypalInvoiceReadCheckBusy || !paypalScopeStatus?.invoice_read || paypalIdentityLedgerQuarantined) return;
    setPaypalInvoiceReadCheckBusy(true);
    setPaypalInvoiceReadCheckError("");
    setNotice("");
    try {
      const result = await requestJSON<PayPalSandboxInvoiceReadCheckResponse>("/api/v1/execution/paypal/invoice-read-check", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ confirm: true }),
      });
      if (!result.read_only || result.provider_state_change_attempted) {
        throw new Error("The running core returned an unexpected invoice-read check result. No invoice action was attempted.");
      }
      setPaypalInvoiceReadCheckStatus(result.status);
      setPaypalInvoiceReadCheckConfigured(true);
      setPaypalInvoiceReadCheckLoaded(true);
      setPaypalInvoiceReadCheckConsent(false);
      await refreshDispatchReadiness();
      if (!result.status.endpoint_accessible) {
        setNotice("PayPal denied the read-only invoice search. No invoice details were saved, and draft creation remains locked.");
      } else if (result.status.probe_matched_existing_invoice) {
        setNotice("The synthetic search number matched an invoice. BHG discarded invoice details; run another check before relying on this observation.");
      } else {
        setNotice("The PayPal Sandbox search endpoint responded to a synthetic-number check. This does not qualify merchant identity or draft creation.");
      }
    } catch (cause) {
      setPaypalInvoiceReadCheckError(cause instanceof Error ? cause.message : "Could not check PayPal Sandbox invoice-read access.");
    } finally {
      setPaypalInvoiceReadCheckBusy(false);
    }
  }

  async function refreshPayPalSandboxIdentity() {
    try {
      const snapshot = await requestJSON<PayPalSandboxIdentitySnapshot>("/api/v1/execution/paypal/sandbox-account-identity");
      setPaypalIdentityConfigured(snapshot.configured === true);
      setPaypalIdentityRedirectConfigured(snapshot.redirect_configured === true);
      setPaypalIdentityCallbackURL(snapshot.callback_url ?? "");
      setPaypalIdentityLedgerQuarantined(snapshot.ledger_quarantined === true);
      setPaypalIdentityStatus(snapshot.status ?? null);
    } catch (cause) {
      setPaypalIdentityError(cause instanceof Error ? cause.message : "The saved PayPal Sandbox account identity receipt could not be loaded.");
    } finally {
      setPaypalIdentityLoaded(true);
    }
    await refreshPayPalDraftCapability();
  }

  async function refreshPayPalDraftCapability() {
    try {
      const status = await requestJSON<PayPalDraftCapabilityStatus>("/api/v1/execution/paypal/draft-capability");
      if (!status || status.capability !== "invoice.draft.create" || status.environment !== "sandbox" ||
        typeof status.configured !== "boolean" || typeof status.linked_account !== "boolean" || typeof status.active !== "boolean") {
        throw new Error("The running BHG core does not provide the current PayPal capability contract. Restart it from this checkout.");
      }
      setPaypalDraftCapability(status);
      setPaypalDraftCapabilityError("");
    } catch (cause) {
      setPaypalDraftCapabilityError(cause instanceof Error ? cause.message : "The local BHG draft capability could not be loaded.");
    }
  }

  async function grantPayPalDraftCapability() {
    if (paypalIsolationUnqualified || !paypalDraftCapabilityConsent || !paypalDraftCapability?.linked_account || paypalDraftCapabilityBusy || paypalIdentityLedgerQuarantined) return;
    setPaypalDraftCapabilityBusy(true);
    setPaypalDraftCapabilityError("");
    setNotice("");
    try {
      const status = await requestJSON<PayPalDraftCapabilityStatus>("/api/v1/execution/paypal/draft-capability", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ confirmed: true }),
      });
      setPaypalDraftCapability(status);
      setPaypalDraftCapabilityConsent(false);
      setNotice("Local BHG invoice.draft.create capability recorded for this Sandbox account. PayPal permission and provider dispatch remain closed.");
      await refreshDispatchReadiness();
    } catch (cause) {
      setPaypalDraftCapabilityError(cause instanceof Error ? cause.message : "Could not record the local BHG draft capability.");
    } finally {
      setPaypalDraftCapabilityBusy(false);
    }
  }

  async function revokePayPalDraftCapability() {
    const grantID = paypalDraftCapability?.grant_id;
    if (!grantID || !paypalDraftCapabilityRevokeConsent || paypalDraftCapabilityBusy || paypalIdentityLedgerQuarantined) return;
    setPaypalDraftCapabilityBusy(true);
    setPaypalDraftCapabilityError("");
    setNotice("");
    try {
      const status = await requestJSON<PayPalDraftCapabilityStatus>(`/api/v1/execution/paypal/draft-capability/${encodeURIComponent(grantID)}/revoke`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ confirmed: true }),
      });
      setPaypalDraftCapability(status);
      setPaypalDraftCapabilityRevokeConsent(false);
      setNotice("The local BHG draft capability was revoked and its revocation was recorded. Provider dispatch remains closed.");
      await refreshDispatchReadiness();
    } catch (cause) {
      setPaypalDraftCapabilityError(cause instanceof Error ? cause.message : "Could not revoke the local BHG draft capability.");
    } finally {
      setPaypalDraftCapabilityBusy(false);
    }
  }

  async function copyPayPalSandboxIdentityCallback() {
    if (!paypalIdentityCallbackURL) {
      setPaypalIdentityCopyNotice("The return URL is not available yet. Refresh the workspace and try again.");
      return;
    }
    try {
      await navigator.clipboard.writeText(paypalIdentityCallbackURL);
      setPaypalIdentityCopyNotice("Return URL copied.");
    } catch {
      setPaypalIdentityCopyNotice("Copy is unavailable here. Select the URL above and copy it manually.");
    }
  }

  async function startPayPalSandboxIdentityCheck() {
    if (paypalIsolationUnqualified || !paypalIdentityConsent || !paypalIdentityReturnURLConfirmed || paypalIdentityBusy || paypalIdentityLedgerQuarantined) return;
    setPaypalIdentityBusy(true);
    setPaypalIdentityError("");
    setNotice("");
    try {
      const start = await requestJSON<PayPalSandboxIdentityLinkStart>("/api/v1/execution/paypal/sandbox-account-identity/start", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: "{}",
      });
      const authorizationURL = new URL(start.authorization_url);
      if (authorizationURL.origin !== "https://www.sandbox.paypal.com" || authorizationURL.pathname !== "/connect") {
        throw new Error("BHG returned an unexpected PayPal Sandbox sign-in address.");
      }
      setPaypalIdentityConsent(false);
      window.location.assign(authorizationURL.toString());
    } catch (cause) {
      setPaypalIdentityError(cause instanceof Error ? cause.message : "Could not start the PayPal Sandbox account identity check.");
      setPaypalIdentityBusy(false);
    }
  }

  async function refreshMCPAccessRequests() {
    const requestGeneration = ++mcpAccessRequestGeneration.current;
    setMcpAccessRequestsBusy(true);
    setMcpAccessRequestsError("");
    try {
      const snapshot = await requestJSON<MCPAccessRequestSnapshot>("/api/v1/mcp/access-requests");
      if (requestGeneration !== mcpAccessRequestGeneration.current) return;
      if (snapshot.read_only !== true || !Array.isArray(snapshot.requests)) {
        throw new Error("The running core does not provide the current MCP consent queue. Restart BHG from this checkout.");
      }
      setMcpAccessRequests(snapshot.requests);
      setMcpAccessRequestsLoaded(true);
    } catch (cause) {
      if (requestGeneration !== mcpAccessRequestGeneration.current) return;
      setMcpAccessRequestsError(cause instanceof Error ? cause.message : "The MCP consent queue could not be refreshed.");
      setMcpAccessRequestsLoaded(true);
    } finally {
      if (requestGeneration === mcpAccessRequestGeneration.current) setMcpAccessRequestsBusy(false);
    }
  }

  async function decideMCPAccessRequest(requestID: string, decision: "approve" | "deny" | "revoke") {
    if (!requestID || mcpAccessDecisionBusyID) return;
    setMcpAccessDecisionBusyID(requestID);
    setMcpAccessDecisionNotice("");
    setMcpAccessRequestsError("");
    try {
      await requestJSON<{ request: MCPAccessRequest }>(`/api/v1/mcp/access-requests/${encodeURIComponent(requestID)}/decision`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ decision }),
      });
      setMcpAccessDecisionNotice(decision === "approve" ? "One-time access approved. Ask the MCP host to read this exact item before the request expires." : decision === "deny" ? "Access request denied." : "Unused access approval revoked.");
      await refreshMCPAccessRequests();
    } catch (cause) {
      setMcpAccessRequestsError(cause instanceof Error ? cause.message : "The MCP access decision could not be saved.");
    } finally {
      setMcpAccessDecisionBusyID("");
    }
  }

  async function refreshScrollResearchStatus() {
    const requestGeneration = ++scrollResearchRequestGeneration.current;
    setScrollResearchStatusBusy(true);
    setScrollResearchStatusError("");
    try {
      const status = await requestJSON<ScrollResearchStatus>("/api/v1/research/status");
      if (requestGeneration !== scrollResearchRequestGeneration.current) return;
      if (!Array.isArray(status.tools) || status.target_details !== "withheld" || status.mcp_connection !== "not-checked") {
        throw new Error("The running core returned an unexpected BHG Scroll Research contract. Restart BHG from this checkout.");
      }
      setScrollResearchStatus(status);
    } catch (cause) {
      if (requestGeneration !== scrollResearchRequestGeneration.current) return;
      setScrollResearchStatusError(cause instanceof Error ? cause.message : "BHG Scroll Research status is unavailable.");
      setScrollResearchStatus(null);
    } finally {
      if (requestGeneration === scrollResearchRequestGeneration.current) setScrollResearchStatusBusy(false);
    }
  }

  async function runScrollResearchTool() {
    if (scrollResearchBusy) return;
    let args: Record<string, unknown> = {};
    const limit = Number.parseInt(scrollResearchLimit, 10);
    switch (scrollResearchTool) {
      case "bhg_research_scroll_brief":
        if (!scrollResearchScroll.trim()) {
          setScrollResearchError("Enter a scroll identifier to request its BHG brief.");
          return;
        }
        args = { scroll: scrollResearchScroll.trim() };
        break;
      case "bhg_research_findings":
        args = {
          ...(scrollResearchScroll.trim() ? { scroll: scrollResearchScroll.trim() } : {}),
          ...(scrollResearchQuery.trim() ? { query: scrollResearchQuery.trim() } : {}),
          ...(scrollResearchKind ? { kind: scrollResearchKind } : {}),
          ...(Number.isFinite(limit) ? { limit } : {}),
        };
        break;
      case "bhg_research_jobs":
        args = { ...(Number.isFinite(limit) ? { limit } : {}) };
        break;
      case "bhg_research_plan": {
        if (!scrollResearchAction.trim()) {
          setScrollResearchError("Enter an action identifier from the BHG action catalog.");
          return;
        }
        let params: unknown;
        try {
          params = JSON.parse(scrollResearchParams);
        } catch {
          setScrollResearchError("Plan parameters must be valid JSON.");
          return;
        }
        if (!params || typeof params !== "object" || Array.isArray(params)) {
          setScrollResearchError("Plan parameters must be a JSON object.");
          return;
        }
        args = { action: scrollResearchAction.trim(), params };
        break;
      }
      case "bhg_research_open":
        args = { route: scrollResearchRoute, ...(scrollResearchScroll.trim() ? { scroll: scrollResearchScroll.trim() } : {}) };
        break;
      default:
        args = {};
    }

    setScrollResearchBusy(true);
    setScrollResearchError("");
    setScrollResearchResult(null);
    try {
      const result = await requestJSON<ScrollResearchResult>(`/api/v1/research/tools/${encodeURIComponent(scrollResearchTool)}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ arguments: args }),
      });
      if (result.tool !== scrollResearchTool || result.trust !== "untrusted-research-source-data") {
        throw new Error("The research response did not match BHG's bounded tool contract.");
      }
      setScrollResearchResult(result);
    } catch (cause) {
      setScrollResearchError(cause instanceof Error ? cause.message : "BHG Scroll Research could not complete this request.");
    } finally {
      setScrollResearchBusy(false);
    }
  }

  async function refreshExecutionActivity() {
    const requestGeneration = ++executionActivityRequestGeneration.current;
    setExecutionActivityBusy(true);
    setExecutionActivityError("");
    setExecutionReceiptVerification(null);
    setExecutionReceiptVerificationError("");
    setExactActionApprovalReadinessByOperation({});
    setExactActionApprovalReadinessErrorByOperation({});
    try {
      const snapshot = await requestJSON<ExecutionActivitySnapshot>("/api/v1/execution/operations");
      if (requestGeneration !== executionActivityRequestGeneration.current) return;
      if (!snapshot || snapshot.read_only !== true || snapshot.limit !== 50 || !Array.isArray(snapshot.operations) ||
        snapshot.operations.some((item) => typeof item.synthetic_only_confirmed !== "boolean")) {
        throw new Error("The running core does not provide the current read-only activity contract. Restart BHG from this checkout.");
      }
      setExecutionActivity(snapshot.operations);
      setExecutionActivityLoaded(true);
      try {
        const verification = await requestJSON<ExecutionReceiptVerification>("/api/v1/execution/receipts/verify");
        if (requestGeneration !== executionActivityRequestGeneration.current) return;
        if (!verification || verification.read_only !== true || verification.verified !== true ||
          !Number.isInteger(verification.receipts_checked) || verification.receipts_checked < 0 ||
          !Number.isInteger(verification.history_events_checked) || verification.history_events_checked < 0 ||
          !Number.isInteger(verification.source_scope_classifications_checked) || verification.source_scope_classifications_checked < 0 ||
          !Number.isInteger(verification.synthetic_session_sources_checked) || verification.synthetic_session_sources_checked < 0 ||
          !Number.isInteger(verification.source_extraction_events_checked) || verification.source_extraction_events_checked < 0 ||
          !Number.isInteger(verification.approvals_checked) || verification.approvals_checked < 0 ||
          !Number.isInteger(verification.terminal_attempts_without_receipts) || verification.terminal_attempts_without_receipts < 0) {
          throw new Error("The running core does not provide the current read-only receipt verification contract. Restart BHG from this checkout.");
        }
        setExecutionReceiptVerification(verification);
        setExecutionReceiptVerificationError("");
      } catch (cause) {
        if (requestGeneration !== executionActivityRequestGeneration.current) return;
        setExecutionReceiptVerification(null);
        const message = cause instanceof APIRequestError && cause.status === 404
          ? "The running BHG core does not publish receipt verification. Restart it from this checkout."
          : cause instanceof APIRequestError && cause.status === 409
            ? "Receipt or history integrity verification failed. Do not rely on this ledger until it has been inspected."
            : cause instanceof Error ? cause.message : "Could not verify local receipt integrity.";
        setExecutionReceiptVerificationError(message);
      }
    } catch (cause) {
      if (requestGeneration !== executionActivityRequestGeneration.current) return;
      const message = cause instanceof APIRequestError && cause.status === 404
        ? "The running BHG core does not publish operation activity. Restart it from this checkout."
        : cause instanceof Error ? cause.message : "Could not load local execution activity.";
      setExecutionActivityError(message);
      setExecutionActivityLoaded(true);
    } finally {
      if (requestGeneration === executionActivityRequestGeneration.current) setExecutionActivityBusy(false);
    }
  }

  async function checkExactActionApprovalReadiness(operationID: string) {
    if (exactActionApprovalReadinessBusyOperationID) return;
    setExactActionApprovalReadinessBusyOperationID(operationID);
    setExactActionApprovalReadinessErrorByOperation((current) => ({ ...current, [operationID]: "" }));
    try {
      const readiness = await requestJSON<ExactActionApprovalReadiness>(
        `/api/v1/execution/operations/${encodeURIComponent(operationID)}/approval-readiness`,
        { method: "GET" },
      );
      const allowedStatuses = new Set<ExactActionApprovalReadiness["status"]>([
        "current", "missing", "expired", "revoked", "stale", "consumed", "mismatched", "unverified",
      ]);
      if (!readiness || readiness.operation_id !== operationID || !allowedStatuses.has(readiness.status) ||
        readiness.current !== (readiness.status === "current") ||
        (readiness.current && !readiness.owner_proof_verified) || !Array.isArray(readiness.blockers) ||
        readiness.read_only !== true || readiness.provider_writes_enabled !== false) {
        throw new Error("The core did not return a valid operation-bound approval status with dispatch still disabled.");
      }
      setExactActionApprovalReadinessByOperation((current) => ({ ...current, [operationID]: readiness }));
      setExactActionApprovalReadinessErrorByOperation((current) => ({ ...current, [operationID]: "" }));
    } catch (cause) {
      setExactActionApprovalReadinessByOperation((current) => {
        const next = { ...current };
        delete next[operationID];
        return next;
      });
      const message = cause instanceof APIRequestError && cause.status === 404
        ? "This core does not provide operation-bound approval verification. Restart BHG from this checkout."
        : cause instanceof APIRequestError && cause.status === 409
          ? cause.message
          : cause instanceof Error ? cause.message : "The exact owner approval could not be verified.";
      setExactActionApprovalReadinessErrorByOperation((current) => ({ ...current, [operationID]: message }));
    } finally {
      setExactActionApprovalReadinessBusyOperationID("");
    }
  }

  async function cancelSyntheticDraftApproval(operationID: string) {
    const options = draftApprovalOptionsByOperation[operationID];
    if (!options || draftApprovalBusyOperationID) return;
    setDraftApprovalBusyOperationID(operationID);
    setDraftApprovalErrorByOperation((current) => ({ ...current, [operationID]: "" }));
    setDraftApprovalNoticeByOperation((current) => ({ ...current, [operationID]: "" }));
    try {
      await requestJSON(`/api/v1/execution/operations/${encodeURIComponent(operationID)}/approval/cancel`, {
        method: "POST",
        body: JSON.stringify({ ceremony_id: options.ceremony_id }),
      });
      setDraftApprovalNoticeByOperation((current) => ({
        ...current,
        [operationID]: "Owner verification canceled. The challenge was invalidated; no approval or provider request was recorded.",
      }));
    } catch {
      setDraftApprovalNoticeByOperation((current) => ({
        ...current,
        [operationID]: "The review was closed without sending an assertion. BHG could not confirm challenge cancellation; the challenge expires automatically within two minutes.",
      }));
    } finally {
      setDraftApprovalOptionsByOperation((current) => {
        const next = { ...current };
        delete next[operationID];
        return next;
      });
      setDraftApprovalConfirmedByOperation((current) => ({ ...current, [operationID]: false }));
      setDraftApprovalBusyOperationID("");
    }
  }

  const spanForAssertion = (id: string) => overview?.evidence.spans.find((span) => span.id === id);
  const sourceForAssertion = (id: string) => overview?.evidence.sources.find((source) => source.id === id);
  const preparedSnapshotComparisonEvent = eventBody.length > 0 && eventKind === "source.snapshot_comparison.changed" && eventExternalID.startsWith("snapshot-comparison:");
  const reviewHoldForAssertion = (id: string, version: number) => {
    const holds = overview?.evidence.assertion_review_holds?.filter((hold) => hold.assertion_id === id && hold.assertion_version === version) ?? [];
    return holds[holds.length - 1];
  };
  const assertionRetractionFor = (id: string, version: number) =>
    overview?.evidence.assertion_retractions?.find((event) => event.assertion_id === id && event.assertion_version === version);
  const eventForWake = (id: string) => overview?.wakes.events.find((event) => event.id === id);
  const agentForWake = (id: string) => overview?.wakes.agents.find((agent) => agent.id === id);
  const ledgerStatusClass = healthStatus?.execution_ledger === "ready-synthetic-only"
    ? "ready"
    : healthStatus?.execution_ledger === "restore-quarantined" ? "quarantined" : "unavailable";
  const ledgerStatusLabel = healthStatus ? healthStatus.execution_ledger.replaceAll("-", " ") : "checking";
  const dispatchStatusLabel = healthStatus ? healthStatus.provider_dispatch.replaceAll("-", " ") : "checking";
  const buildRevision = healthStatus?.build_revision ?? "unavailable";
  const buildRevisionLabel = !healthStatus ? "checking" : /^(?:[a-f0-9]{40}|[a-f0-9]{64})$/i.test(buildRevision) ? buildRevision.slice(0, 12) : "unavailable";
  const buildModifiedLabel = !healthStatus ? "checking" : healthStatus.build_modified === "true" ? "modified" : healthStatus.build_modified === "false" ? "clean" : "unknown";
  const buildIdentityTitle = `Go ${healthStatus?.go_version ?? "unknown"}; revision ${buildRevision}; checkout ${buildModifiedLabel}`;

  return (
    <main className="wb-page">
      <header className="wb-header">
        <a className="wb-brand" href={window.location.pathname}>
          <BrandEmblem className="wb-brand-emblem" image={currentEdition.image} />
          <span className="wb-brand-mark">BHG</span>
          <span className="wb-brand-rule" />
          <span>LOCAL WORKBENCH</span>
        </a>
        <div className="wb-header-state">
          <span className="wb-live-dot" />
          SESSION ONLY
          <a href={window.location.pathname}>Seasonal preview</a>
        </div>
      </header>

      <div className={`wb-shell${privateAPIsLocked && !overview ? " wb-shell-private-locked" : ""}`}>
        <section className="wb-intro">
          <p className="wb-kicker">{privateAPIsLocked ? "BHG · SAFE DEVELOPMENT PREVIEW" : "COMMITMENTS · EVIDENCE · AGENT WAKE"}</p>
          <h1>{privateAPIsLocked ? "Your BHG workspaces, ready to explore." : "Keep the source beside the next move."}</h1>
          <p>
            {privateAPIsLocked
              ? "Private session data is locked in this unpackaged build. Explore the read-only product preview while this host's owner boundary is being completed."
              : "Import a text source, save an exact passage, and record what you accept it to mean. Local events can also queue subscribed agents from sleep for a scoped follow-up."}
          </p>
          <div className="wb-boundary-strip">
            <span>Synthetic data only</span>
            <span>In-memory only</span>
            <span title="This unpackaged development build does not isolate other processes running as the same operating-system user.">Same-user isolation not qualified</span>
            <span>No email connection</span>
            <span>Local inference opt-in</span>
            <span>No provider writes</span>
          </div>
          <div className={`wb-ledger-status ${ledgerStatusClass}`} role="status" aria-live="polite">
            <span className="wb-ledger-dot" aria-hidden="true" />
            <span><strong>Execution ledger</strong> · {ledgerStatusLabel}</span>
            <span>Provider dispatch · {dispatchStatusLabel}</span>
            <span title={buildIdentityTitle}><strong>Build</strong> · {buildRevisionLabel} ({buildModifiedLabel})</span>
          </div>
        </section>

        {!privateAPIsLocked && <div className="wb-alert warning" role="note">
          <strong>Development trust boundary:</strong> this unpackaged build does not isolate another process running under this operating-system account. Keep session data synthetic and non-sensitive; local consent is not owner authentication. PayPal credentials are not read from .env or inherited environment, and external PayPal calls and normal provider dispatch stay disabled until the active host isolation boundary passes its platform-specific qualification.
        </div>}

        {error && overview && <div className="wb-alert error" role="alert">{error}</div>}
        {notice && <div className="wb-alert success" role="status">{notice}</div>}
        {overview && !conflictStatusAvailable && (
          <div className="wb-alert error" role="alert">
            Core compatibility issue: this workbench API response is missing <code>evidence.conflicts</code>. Evidence remains viewable, but invoice draft previews are paused until the BHG core is updated or restarted from this checkout.
          </div>
        )}

        {!overview ? (
          <section className={`wb-card wb-startup${privateAPIsLocked ? " wb-startup-locked" : ""}`} aria-live={overviewLoading ? "polite" : "assertive"}>
            <span className="wb-overline">{privateAPIsLocked ? "PRIVATE WORKSPACE STATUS" : "LOCAL CORE"}</span>
            {overviewLoading ? (
              <>
                <h2>Opening your local workspace…</h2>
                <p>Connecting to the BHG core on this device. Your session data stays in this process.</p>
                <span className="wb-startup-progress" role="status">Loading workspace</span>
              </>
            ) : (
              <>
                {privateAPIsLocked ? (
                  <div className="wb-startup-locked-layout">
                    <div className="wb-startup-locked-main">
                      <h2>{ownerVerificationRejected ? "Owner verification was not accepted." : securityBoundaryStatus?.runtime_mode === "unpackaged-development" ? "Private workspace locked in development mode." : "Private workspace access is not qualified."}</h2>
        <p>{ownerVerificationRejected ? "No private session data was returned. Complete owner verification for this session, then recheck access." : `${securityBoundaryStatus?.disclosure ?? "The current owner-verification state is unavailable."} Sensitive workspace APIs remain blocked until the active host qualifies same-user process isolation and owner verification.`}</p>
                      <div className="wb-startup-actions">
                        <a className="wb-button primary wb-synthetic-preview-link" href={`${window.location.pathname}?view=workbench&mode=synthetic-preview`}>
                          Explore the synthetic BHG preview <span aria-hidden="true">→</span>
                        </a>
                        <button className="wb-button secondary" type="button" onClick={() => setOverviewRetryKey((key) => key + 1)}>
                          Recheck private access
                        </button>
                      </div>
                      <p className="wb-startup-preview-note">Read-only workflow cards and popouts. No private data, model, connector, MCP, or PayPal request is loaded by the preview.</p>
                      <OwnerVerificationPanel />
                    </div>
                    <aside className="wb-startup-boundary" aria-label="Current access boundary">
                      <span className="wb-overline">CURRENT ACCESS BOUNDARY</span>
                      <dl>
                        <div><dt>Host</dt><dd>{securityBoundaryStatus?.host_capabilities?.host_os ?? "unknown"} · {securityBoundaryStatus?.host_capabilities?.host_architecture ?? "unknown"}</dd></div>
                        <div><dt>Execution target</dt><dd>{securityBoundaryStatus?.host_capabilities?.execution_location.replaceAll("-", " ") ?? "unknown"}</dd></div>
                        <div><dt>Shared core</dt><dd>{securityBoundaryStatus?.host_capabilities?.core_scope.replaceAll("-", " ") ?? "unknown"}</dd></div>
                        <div><dt>Same-user isolation</dt><dd>{securityBoundaryStatus?.host_capabilities?.same_user_process_isolation.replaceAll("_", " ") ?? "unknown"}</dd></div>
                        <div><dt>Owner verification</dt><dd>{securityBoundaryStatus?.owner_verification.replaceAll("_", " ") ?? "unknown"}</dd></div>
                        <div><dt>Protected storage</dt><dd>{securityBoundaryStatus?.host_capabilities?.protected_storage.replaceAll("-", " ") ?? "unknown"}</dd></div>
                        <div><dt>Paired-device approval</dt><dd>{securityBoundaryStatus?.host_capabilities?.paired_device_approval.replaceAll("-", " ") ?? "unknown"}</dd></div>
                        <div><dt>Provider writes</dt><dd>{securityBoundaryStatus?.provider_writes_enabled ? "enabled" : "disabled"}</dd></div>
                      </dl>
                      <p>Engineering must finish the signed package, broker-bound IPC, protected state, and OS-backed owner verification before private APIs unlock.</p>
                    </aside>
                  </div>
                ) : (
                  <>
                    <h2>{coreContractMismatch ? "The running BHG core needs an update." : "The BHG core could not be reached."}</h2>
                    <p>{error || "The local workbench API did not respond. Check that the BHG process is running, then try again."}</p>
                    <div className="wb-startup-actions">
                      <button className="wb-button primary" type="button" onClick={() => setOverviewRetryKey((key) => key + 1)}>Try again</button>
                    </div>
                  </>
                )}
              </>
            )}
          </section>
        ) : activePanel ? (
          <div className="wb-overlay" onMouseDown={(event) => { if (event.target === event.currentTarget) setActivePanel(null); }}>
            <section ref={workspaceRef} className="wb-workspace" role="dialog" aria-modal="true" aria-labelledby="wb-workspace-title" tabIndex={-1}>
              <header className="wb-workspace-header">
                <button className="wb-button secondary wb-back-button" type="button" onClick={() => setActivePanel(null)} autoFocus>
                  <span aria-hidden="true">←</span> Overview
                </button>
                <div>
                  <span className="wb-overline">BHG WORKSPACE</span>
                  <h1 id="wb-workspace-title">{{
                    roadmap: "Roadmap · all BHG workstreams",
                    evidence: "Evidence and commitments",
                    continuity: "Passport and personal data",
                    gmail: "Gmail source review",
                    context: "Rosetta · context packet",
                    watch: "Watch · source review",
                    dream: "Dream · proposal review",
                    models: "Local models and permissions",
                    paypal: "PayPal Sandbox draft",
                    agents: "Events and agent wake",
                    mcp: "MCP for assistants",
                  }[activePanel]}</h1>
                </div>
                <button className="wb-close-button" type="button" onClick={() => setActivePanel(null)} aria-label="Close workspace">×</button>
              </header>
              <div className="wb-workspace-body">
            {activePanel === "continuity" && <>
              <Suspense fallback={<p className="wb-fineprint" role="status">Loading Passport…</p>}><PassportPersonalDataPanel
                onOpenGmail={() => setActivePanel("gmail")}
                modelReviewDraft={gmailModelReviewDraft}
                onModelReviewDraftConsumed={() => setGmailModelReviewDraft(null)}
              /></Suspense>
              <details className="wb-card wb-twin-details" onToggle={(event) => setSyntheticPassportOpen(event.currentTarget.open)}>
                <summary className="wb-card-heading"><div><span className="wb-overline">F14 · PASSPORT CONTEXT</span><h2>Save reviewed synthetic context</h2></div><span className="wb-synthetic-label">SYNTHETIC · SESSION ONLY</span></summary>
                <p>Review the exact built-in passage and save or forget one source-linked sample. This uses process-session memory, does not recover after restart, and is not real Gmail data.</p>
                {syntheticPassportOpen && <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic Passport…</p>}><SyntheticPassportContextPanel source={syntheticPassportSample} /></Suspense>}
              </details>
              <details className="wb-card wb-twin-details" onToggle={(event) => setPersistentPassportOpen(event.currentTarget.open)}>
                <summary className="wb-card-heading"><div><span className="wb-overline">F14 · PERSISTENT STORE CANDIDATE</span><h2>Review a source-linked Passport note</h2></div><span className="wb-synthetic-label">SYNTHETIC · STORE UNQUALIFIED</span></summary>
                <p>This candidate requires the configured persistent Continuity repository. It refuses to fall back to process memory and accepts only the built-in synthetic source in this preview.</p>
                {persistentPassportOpen && <Suspense fallback={<p className="wb-fineprint" role="status">Loading persistent Passport candidate…</p>}><SyntheticPersistentPassportPanel source={syntheticPassportSample} /></Suspense>}
                {persistentPassportOpen && <Suspense fallback={null}><PackagedPassportRestartAcceptancePanel /></Suspense>}
              </details>
              <details className="wb-card wb-twin-details" onToggle={(event) => setPassportCorrectionRecoveryOpen(event.currentTarget.open)}>
                <summary className="wb-card-heading"><div><span className="wb-overline">F14 · CONFLICT RECOVERY</span><h2>Recover a source-linked correction</h2></div><span className="wb-synthetic-label">SYNTHETIC · READBACK REQUIRED</span></summary>
                <p>If an exact-version save becomes stale, BHG reloads the current note and citation without retrying. Review the current wording before confirming another save.</p>
                {passportCorrectionRecoveryOpen && <Suspense fallback={<p className="wb-fineprint" role="status">Loading Passport conflict recovery…</p>}><SyntheticPassportCorrectionRecoveryPanel source={syntheticPassportSample} /></Suspense>}
              </details>
              <details className="wb-card wb-twin-details" onToggle={(event) => setRestorePreviewOpen(event.currentTarget.open)}>
                <summary className="wb-card-heading"><div><span className="wb-overline">F13 · STORAGE SAFETY</span><h2>Backup and restore preview</h2></div><span className="wb-synthetic-label">SYNTHETIC · PREVIEW ONLY</span></summary>
                <p>Inspect a built-in archive sample and its quarantine blockers. This does not select a backup file or restore real data.</p>
                {restorePreviewOpen && <Suspense fallback={<p className="wb-fineprint" role="status">Loading restore preview…</p>}><RestorePreviewPanel /></Suspense>}
              </details>
              <details className="wb-card wb-twin-details">
                <summary className="wb-card-heading"><div><span className="wb-overline">F12 · OWNER CONTROL</span><h2>Why BHG recorded a belief</h2></div><span className="wb-synthetic-label">OPEN · READ ONLY</span></summary>
                <p>Inspect one accepted assertion against its exact source and passage. The lookup is read only, hides the source quote unless requested, and does not make a belief true or authorize an action.</p>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading belief evidence…</p>}><ProtectorTwinBeliefWorkspace assertions={(overview?.evidence.assertions ?? []).filter((assertion) => assertion.owner_validation === "accepted_by_owner").map(({ id, version, predicate }) => ({ id, version, predicate }))} /></Suspense>
              </details>
              <details className="wb-card wb-twin-details">
                <summary className="wb-card-heading"><div><span className="wb-overline">F12 · PERSISTED HISTORY</span><h2>Recover one exact Twin record</h2></div><span className="wb-synthetic-label">SYNTHETIC · STORE UNQUALIFIED</span></summary>
                <p>Read the service-owned redacted event record for one accepted assertion version. Persistence stays disabled unless an exact synthetic-source verifier is configured; session history is never used as a substitute.</p>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading persisted Twin history…</p>}><ProtectorTwinPersistedHistoryWorkspace assertions={(overview?.evidence.assertions ?? []).filter((assertion) => assertion.owner_validation === "accepted_by_owner").map(({ id, version, predicate }) => ({ id, version, predicate }))} /></Suspense>
              </details>
              <details className="wb-card wb-twin-details" onToggle={(event) => setFamilySharingOpen(event.currentTarget.open)}>
                <summary className="wb-card-heading"><div><span className="wb-overline">F22 · FAMILY COMPARTMENTS</span><h2>Review one-item family sharing</h2></div><span className="wb-synthetic-label">SYNTHETIC REHEARSAL</span></summary>
                <p>This rehearsal uses synthetic adult identities and an unqualified privatepersonal candidate. Real family sharing remains locked until BHG can distinguish adults with a qualified identity provider.</p>
                {familySharingOpen && <Suspense fallback={<p className="wb-fineprint" role="status">Loading family-sharing rehearsal…</p>}><FamilySharingPanel /></Suspense>}
                {familySharingOpen && <Suspense fallback={<p className="wb-fineprint" role="status">Loading the authenticated adult-exit review…</p>}><FamilySharingHouseholdExitPanel client={familySharingHouseholdExitClient} /></Suspense>}
              </details>
              <details className="wb-card wb-twin-details" onToggle={(event) => setFamilyDeviceApprovalOpen(event.currentTarget.open)}>
                <summary className="wb-card-heading"><div><span className="wb-overline">F23 - TWO-DEVICE APPROVAL</span><h2>Approve one exact Passport change</h2></div><span className="wb-synthetic-label">SYNTHETIC DEVICE RECORDS</span></summary>
                <p>This rehearsal binds two distinct active device records to one Passport item, base version, exact replacement, and short-lived approval. The records are synthetic and do not prove two physical devices or separate adult identity.</p>
                {familyDeviceApprovalOpen && <Suspense fallback={<p className="wb-fineprint" role="status">Loading paired-device rehearsal...</p>}><FamilyDeviceApprovalRehearsal /></Suspense>}
              </details>
              <details className="wb-card wb-twin-details" onToggle={(event) => setFamilyRestorePreviewOpen(event.currentTarget.open)}>
                <summary className="wb-card-heading"><div><span className="wb-overline">F24 - COORDINATED RESTORE</span><h2>Compare a family restore candidate</h2></div><span className="wb-synthetic-label">SYNTHETIC · QUARANTINED</span></summary>
                <p>Compare two synthetic compartments with their current grants, devices, and deletion checkpoint. This preview has no restore or activation action.</p>
                {familyRestorePreviewOpen && <Suspense fallback={<p className="wb-fineprint" role="status">Loading coordinated restore preview...</p>}><SyntheticCoordinatedFamilyRestorePreview /></Suspense>}
              </details>
            </>}
            {activePanel === "gmail" && <Suspense fallback={<p className="wb-fineprint" role="status">Loading Gmail review…</p>}><GmailSourceReviewPanel onReviewProposal={(draft) => {
              setGmailModelReviewDraft(draft);
              setActivePanel("continuity");
            }} /></Suspense>}
            {activePanel === "dream" && <Suspense fallback={<p className="wb-fineprint" role="status">Loading Dream review…</p>}><DreamSyntheticCyclePanel /></Suspense>}
            {activePanel === "roadmap" && <section className="wb-roadmap" aria-label="BHG implementation roadmap">
              <section className="wb-card wb-roadmap-intro">
                <div className="wb-card-heading"><div><span className="wb-overline">WORKSTREAMS · SHARED DEPENDENCIES</span><h2>What is running, what is next, and what is still open.</h2></div><span className="wb-roadmap-current">CURRENT FOCUS · PAYPAL P0</span></div>
                <p>Product work and Kiroween preparation run in parallel under R-030; dependencies within the product track remain ordered. “In progress” means code exists; it does not mean the workflow is qualified or complete. Owner-review items stay open until you adopt them.</p>
                <div className="wb-roadmap-counts" aria-label="Roadmap status counts">
                  <div><strong>{roadmapTracks.filter((track) => track.status === "active").length}</strong><span>active tracks</span></div>
                  <div><strong>{roadmapTracks.filter((track) => track.status === "owner_action").length}</strong><span>owner reviews</span></div>
                  <div><strong>{roadmapTracks.filter((track) => track.status === "next_dependency").length}</strong><span>next dependencies</span></div>
                  <div><strong>{roadmapTracks.filter((track) => track.status === "roadmap").length}</strong><span>later tracks</span></div>
                </div>
                <details className="wb-roadmap-queue">
                  <summary><strong>Owner review queue</strong><span>{roadmapReviewQueue.filter((item) => item.state === "OWNER REVIEW").length} ready · {roadmapReviewQueue.filter((item) => item.state !== "OWNER REVIEW" && item.state !== "ENGINEERING FIRST").length} later or conditional · {roadmapReviewQueue.filter((item) => item.state === "ENGINEERING FIRST").length} engineering first</span></summary>
                  <div className="wb-roadmap-queue-grid">
                    {roadmapReviewQueue.map((item) => (
                      <article key={`${item.state}:${item.title}`}>
                        <span className="wb-roadmap-queue-state">{item.state}</span>
                        <h3>{item.title}</h3>
                        <p>{item.detail}</p>
                        {item.trackId && <a href={`#roadmap-${item.trackId}`}>Open related roadmap card ↓</a>}
                      </article>
                    ))}
                  </div>
                </details>
              </section>
              <div className="wb-roadmap-grid">
                {roadmapTracks.map((track) => (
                  <article className={`wb-roadmap-track ${track.status}`} id={`roadmap-${track.id}`} key={track.id}>
                    <header><span className="wb-overline">{track.phase}</span><span className={`wb-roadmap-state ${track.status}`}>{track.status.replaceAll("_", " ")}</span></header>
                    <h3>{track.title}</h3>
                    <p>{track.summary}</p>
                    <div className="wb-roadmap-next"><strong>NEXT</strong><span>{track.nextStep}</span></div>
                    <div className="wb-roadmap-owner"><strong>{track.status === "owner_action" ? "OWNER ACTION" : "OWNER / ENGINEERING"}</strong><span>{track.owner}</span></div>
                    {roadmapReviewDetails[track.id] && (() => {
                      const review = roadmapReviewDetails[track.id];
                      return <details className="wb-roadmap-review">
                        <summary>{review.state} · Review details</summary>
                        <div><strong>Review file</strong><code>{review.artifact}</code></div>
                        <div><strong>Digest</strong><code>SHA-256 {review.digest ?? modelEvaluationPolicy?.dataset.sha256 ?? "loading from the current policy"}</code></div>
                        <div><strong>{track.status === "owner_action" ? "Your decision" : "Current next action"}</strong><span>{review.decision}</span></div>
                        <div><strong>Effect and limits</strong><span>{review.scope}</span></div>
                      </details>;
                    })()}
                    {track.id === "paypal-p0" && <div className="wb-roadmap-live-state" role="status">Execution gates: {dispatchReadiness ? `${qualifiedGateCount} of ${dispatchReadiness.gates.length} qualified` : dispatchReadinessError ? "status unavailable" : "checking"} · provider writes {dispatchReadiness?.provider_writes_enabled ? "enabled" : "disabled"}.</div>}
                    {track.target && <button className="wb-button secondary wb-roadmap-open" type="button" onClick={() => setActivePanel(track.target!)}>Open {track.target === "paypal" ? "PayPal" : track.target === "models" ? "Models" : track.target === "agents" ? "Agents" : track.target === "watch" ? "Watch" : track.target === "mcp" ? "MCP" : "Evidence"} workspace</button>}
                  </article>
                ))}
              </div>
              <p className="wb-fineprint wb-roadmap-footnote">The 50-row P0 manifest remains unchanged and NOT_TESTED. Keep mapped execution blocked until row mappings, independent oracles, and test names are adopted and preflight passes. PayPal send and payment recording remain outside P0; dispatch stays fail-closed.</p>
            </section>}
            {activePanel === "context" && <section className="wb-context-grid" aria-label="Rosetta exact context packet workspace">
              <section className="wb-card">
                <div className="wb-card-heading"><div><span className="wb-overline">ROSETTA · LOCAL PREVIEW</span><h2>Choose exactly what a task can see.</h2></div><span className="wb-roadmap-current">NO EGRESS</span></div>
                <p>Build a deterministic packet from selected source versions, exact cited passages, or both. The preview shows the payload, source digests, and every full source left out. Imported file text is untrusted data; owner-accepted assertions remain interpretations, not proof or permission.</p>
                <p className="wb-fineprint">This screen only prepares a local preview. It does not send to a model, MCP client, connector, or external service. Separate permissions and egress review remain required.</p>
                <label className="wb-field"><span>Purpose</span><select value={contextPurpose} onChange={(event) => { setContextPurpose(event.target.value); setContextPacket(null); setContextPacketError(""); }} disabled={contextPacketBusy}>
                  <option value="owner-review">Owner review</option>
                  <option value="local-agent-task">Local agent task</option>
                  <option value="research-question">Research question</option>
                  <option value="external-draft-review">External draft review</option>
                </select></label>
                <h3>Full source text</h3>
                <div className="wb-context-source-list" aria-label="Available imported source versions">
                  {overview.evidence.sources.length === 0 ? <p>No source versions are available. Import and inspect a source in Evidence first.</p> : overview.evidence.sources.map((source) => {
                    const checked = contextSourceIDs.includes(source.id);
                    return <label className="wb-context-source" key={source.id}>
                        <input type="checkbox" checked={checked} disabled={contextPacketBusy || (!checked && contextSourceIDs.length >= 50)} onChange={(event) => {
                        setContextSourceIDs((current) => event.target.checked ? [...current, source.id] : current.filter((id) => id !== source.id));
                        setContextPacket(null);
                        setContextPacketError("");
                      }} />
                      <span><strong>{source.filename}</strong><small>{source.byte_length.toLocaleString()} bytes · {source.extraction_state}</small><code>{source.id} · SHA-256 {source.sha256}</code></span>
                    </label>;
                  })}
                </div>
                <h3>Owner-accepted assertion passages</h3>
                <label className="wb-field"><span>Effective date</span><input type="date" required value={contextEffectiveDate} onChange={(event) => {
                  setContextEffectiveDate(event.currentTarget.value);
                  setContextAssertionRefs([]);
                  setContextPacket(null);
                  setContextPacketError("");
                }} disabled={contextPacketBusy} /></label>
                <p className="wb-fineprint">Only exact current assertions for this date can be selected. BHG rechecks scope, conflict, retraction, review holds, source version, and quote bytes when you build the preview. Limits: 50 full sources, 100 assertion passages, 64 KiB total.</p>
                <div className="wb-context-source-list" aria-label="Available owner-accepted assertion passages">
                  {overview.evidence.assertions.length === 0 ? <p>No accepted assertions are available. Review a source passage and accept an assertion in Evidence first.</p> : overview.evidence.assertions.map((assertion) => {
                    const assessment = contextAssertionAssessments.get(assertion.id);
                    const selected = contextAssertionRefs.some((selection) => selection.assertion_id === assertion.id && selection.assertion_version === assertion.version);
                    const source = overview.evidence.sources.find((item) => item.id === assertion.source_id);
                    const span = overview.evidence.spans.find((item) => item.id === assertion.evidence_span_id);
                    return <label className="wb-context-source" key={`${assertion.id}:${assertion.version}`}>
                      <input type="checkbox" checked={selected} disabled={contextPacketBusy || !contextEffectiveDate || (!assessment?.eligible && !selected) || (!selected && contextAssertionRefs.length >= 100)} onChange={(event) => {
                        const checked = event.currentTarget.checked;
                        setContextAssertionRefs((current) => checked
                          ? [...current, { assertion_id: assertion.id, assertion_version: assertion.version }]
                          : current.filter((selection) => selection.assertion_id !== assertion.id || selection.assertion_version !== assertion.version));
                        setContextPacket(null);
                        setContextPacketError("");
                      }} />
                      <span>
                        <strong>{assertion.predicate}: {assertion.value}</strong>
                        <small>{assessment?.eligible ? "Current" : assessment?.reason ?? "Unavailable"} · version {assertion.version} · recorded {assertion.recorded_at} · effective {assertion.valid_from ?? "open start"} to {assertion.valid_until ?? "open end"}</small>
                        <code>{source?.filename ?? assertion.source_id} · source {assertion.source_id} · SHA-256 {assertion.source_sha256}</code>
                        <small>Exact cited passage · bytes {span?.start_byte ?? "?"}-{span?.end_byte ?? "?"}</small>
                        <blockquote>{span?.quote ?? "The exact source passage is unavailable."}</blockquote>
                      </span>
                    </label>;
                  })}
                </div>
                {contextAssertionRefs.length > 0 && !contextSelectedAssertionsReady && <p className="wb-alert error" role="alert">At least one selected assertion is no longer current or available. Remove it and review the exact current passage again.</p>}
                {contextPacketError && <p className="wb-alert error" role="alert">{contextPacketError}</p>}
                <button className="wb-button primary" type="button" onClick={() => void previewContextPacket()} disabled={contextPacketBusy || (contextSourceIDs.length === 0 && contextAssertionRefs.length === 0) || !contextSelectedAssertionsReady}>{contextPacketBusy ? "Building exact packet…" : "Preview selected context"}</button>
              </section>
              {contextPacket && <section className="wb-card wb-context-result" aria-label="Exact compiled context packet" aria-live="polite">
                <div className="wb-card-heading"><div><span className="wb-overline">EXACT PAYLOAD · {contextPacket.schema_version}</span><h2>Review before any sharing.</h2></div><span className="wb-roadmap-current">LOCAL ONLY</span></div>
                <div className="wb-context-facts"><span><small>Purpose</small><strong>{contextPacket.purpose.replaceAll("-", " ")}</strong></span><span><small>Full source versions</small><strong>{contextPacket.included_source_ids.length}</strong></span><span><small>Assertion passages</small><strong>{contextPacket.included_assertion_ids.length}</strong></span><span><small>Excluded full versions</small><strong>{contextPacket.excluded_sources.length}</strong></span><span><small>Effective date</small><strong>{contextPacket.effective_date ?? "Not used"}</strong></span><span><small>Exact payload</small><strong>{contextPacket.payload_bytes.toLocaleString()} bytes</strong></span></div>
                <code className="wb-digest">Payload SHA-256 · {contextPacket.payload_sha256}</code>
                <details open><summary>Inspect the exact JSON payload</summary><pre className="wb-context-payload">{contextPacket.payload_json}</pre></details>
                <details><summary>Inspect excluded source versions</summary><ul className="wb-context-exclusions">{contextPacket.excluded_sources.map((source) => <li key={source.source_id}><strong>{source.filename}</strong><small>{source.reason} · {source.source_id} · SHA-256 {source.version_sha256}</small></li>)}</ul></details>
              </section>}
            </section>}
            {activePanel === "context" && <div className="wb-rosetta-query">
              <Suspense fallback={<section className="wb-card" role="status">Loading local Rosetta query tools…</section>}>
                <RosettaQueryReviewPanel discoverSynthetic={async (query, limit) => {
                  const parameters = new URLSearchParams({ q: query, limit: String(limit) });
                  const response = await fetch(`/api/v1/context/discovery/synthetic?${parameters}`, {
                    method: "GET", credentials: "same-origin", cache: "no-store", headers: { Accept: "application/json" },
                  });
                  if (!response.ok) throw new Error(`Synthetic context discovery failed (HTTP ${response.status}).`);
                  return response.json();
                }} />
              </Suspense>
            </div>}
            {activePanel === "mcp" && <section className="wb-mcp-grid" aria-label="MCP assistant connection">
              <section className="wb-card wb-mcp-intro">
                <div className="wb-card-heading"><div><span className="wb-overline">LOCAL ASSISTANT BRIDGE / MCP</span><h2>Give Kiro useful, owner-controlled access to BHG.</h2></div><span className="wb-source-status">CONSENT-GATED</span></div>
                <p>The BHG server uses local standard input and output. It does not open a network listener. The BHG core must be running on 127.0.0.1 before Kiro starts the bridge.</p>
                <div className="wb-mcp-status-grid" role="status" aria-live="polite">
                  <article><small>BHG core</small><strong>{healthStatus?.status === "local-session-workbench" ? "Connected" : overviewLoading ? "Checking" : "Unavailable"}</strong></article>
                  <article><small>Evidence storage</small><strong>{healthStatus?.evidence_storage?.replaceAll("-", " ") ?? "Unknown"}</strong></article>
                  <article><small>Provider writes</small><strong>{healthStatus?.provider_dispatch.replaceAll("-", " ") ?? "Unknown"}</strong></article>
                  <article><small>Kiro MCP session</small><strong>Not verified in this workspace</strong></article>
                </div>
              </section>

              <section className="wb-card wb-mcp-consent" aria-labelledby="mcp-consent-title">
                <div className="wb-card-heading">
                  <div><span className="wb-overline">PRIVATE SESSION DATA / OWNER REVIEW</span><h3 id="mcp-consent-title">Assistant access requests</h3></div>
                  <div className="wb-mcp-queue-actions"><span className="wb-count">{mcpAccessRequests.filter((entry) => entry.request.status === "pending").length.toString().padStart(2, "0")} pending</span><button className="wb-button secondary" type="button" onClick={() => void refreshMCPAccessRequests()} disabled={mcpAccessRequestsBusy}>{mcpAccessRequestsBusy ? "Refreshing…" : "Refresh"}</button></div>
                </div>
                <p>A host can request one current version of one session note or plan for a stated purpose. The request does not expose note text to MCP. This runtime cannot reveal the exact preview, approve, deny, revoke, or consume a request until the trusted package boundary and owner verification are qualified.</p>
                {!sensitiveAuthorizationAvailable && <p className="wb-alert error" role="status">{overview?.security_boundary.disclosure ?? "Sensitive owner actions are unavailable in this runtime."}</p>}
                {mcpAccessRequestsError && <p className="wb-alert error" role="alert">{mcpAccessRequestsError}</p>}
                {mcpAccessDecisionNotice && <p className="wb-alert success" role="status">{mcpAccessDecisionNotice}</p>}
                {mcpAccessRequestsLoaded && !mcpAccessRequestsError && mcpAccessRequests.length === 0 && <div className="wb-empty compact">No assistant access requests are waiting. A private note remains in this BHG session until you approve a specific request.</div>}
                {!mcpAccessRequestsLoaded && !mcpAccessRequestsError && <div className="wb-empty compact">Loading the current session's assistant requests…</div>}
                {mcpAccessRequests.map(({ request, egress_preview: egressPreview, preview, source_current: sourceCurrent }) => (
                  <article className="wb-mcp-request" key={request.id}>
                    <div className="wb-mcp-request-heading"><div><strong>{request.status.replaceAll("_", " ").toUpperCase()}</strong><code>{request.id}</code></div><span className={`wb-source-status ${request.status === "pending" ? "changed" : ""}`}>{request.status}</span></div>
                    <dl className="wb-mcp-request-facts">
                      <div><dt>Purpose</dt><dd>{egressPreview.purpose}</dd></div>
                      <div><dt>Requested by</dt><dd>{request.principal} <b>· identity is self-reported</b></dd></div>
                      <div><dt>Destination</dt><dd>{egressPreview.destination}</dd></div>
                      <div><dt>Retention · BHG</dt><dd>{egressPreview.retention.bhg}</dd></div>
                      <div><dt>Retention · MCP host</dt><dd>{egressPreview.retention.mcp_host}</dd></div>
                      <div><dt>Retention · model provider</dt><dd>{egressPreview.retention.model_provider}</dd></div>
                      <div><dt>Exact note fields</dt><dd>{egressPreview.fields.join(", ")}</dd></div>
                      <div><dt>Scope · {egressPreview.policy_version}</dt><dd>{egressPreview.scope}</dd></div>
                      <div><dt>Excluded</dt><dd>{egressPreview.excluded_fields.join(", ")}</dd></div>
                      <div><dt>Redactions</dt><dd>{egressPreview.redacted_fields.length ? egressPreview.redacted_fields.join(", ") : "None; approved item fields are returned verbatim."}</dd></div>
                      <div><dt>Expires</dt><dd>{prettyTime(request.expires_at)}</dd></div>
                      <div><dt>Execution host</dt><dd>{egressPreview.execution_target.location} · {egressPreview.execution_target.host_os} · {egressPreview.execution_target.host_architecture} · {egressPreview.execution_target.status.replaceAll("-", " ")}; owner presence required. Remote execution: {egressPreview.execution_target.remote_execution.replaceAll("-", " ")}.</dd></div>
                      <div><dt>Payload release</dt><dd><strong>{egressPreview.release_status.replaceAll("_", " ").toUpperCase()}</strong> · {egressPreview.release_reason}</dd></div>
                      <div><dt>BHG provider dispatch</dt><dd>{egressPreview.provider_dispatch_performed ? "Performed" : "Not performed by this preview"}</dd></div>
                    </dl>
                    <details><summary>Required host capabilities</summary><ul>{(egressPreview.execution_target.required_capabilities ?? []).map((capability) => <li key={capability.code}><strong>{capability.code.replaceAll("-", " ")}:</strong> {capability.status.replaceAll("-", " ")} — {capability.needed_for}</li>)}</ul><p>Paired-device approval: {egressPreview.execution_target.paired_device_approval.replaceAll("-", " ")}.</p></details>
                    <details><summary>Approval receipt fields returned with a one-use read</summary><p>{egressPreview.receipt_fields.join(", ")}</p></details>
                    {!sensitiveAuthorizationAvailable ? <p className="wb-alert error" role="status">The exact note preview and MCP read are hidden until same-user process isolation and OS-backed owner verification are qualified.</p> : preview && sourceCurrent ? <div className="wb-mcp-request-preview">
                      <div><span className="wb-overline">EXACT CURRENT PREVIEW / {preview.kind.toUpperCase()} V{preview.version.number}</span><h4>{preview.version.title}</h4></div>
                      <p>{preview.version.body}</p>
                      {(preview.version.topic || preview.version.valid_from || preview.version.valid_until) && <small>{[preview.version.topic, preview.version.valid_from && `from ${preview.version.valid_from}`, preview.version.valid_until && `until ${preview.version.valid_until}`].filter(Boolean).join(" · ")}</small>}
                      <code title={request.content_sha256}>Approved content SHA-256 · {request.content_sha256.slice(0, 16)}…</code>
                    </div> : (request.status === "pending" || request.status === "approved") && <p className="wb-alert error" role="status">The source session or item version changed after this request. BHG will block access; request a fresh preview.</p>}
                    <div className="wb-mcp-request-actions">
                      {request.status === "pending" && <>
                        <button className="wb-button primary" type="button" onClick={() => void decideMCPAccessRequest(request.id, "approve")} disabled={!sensitiveAuthorizationAvailable || !sourceCurrent || mcpAccessDecisionBusyID !== ""}>{mcpAccessDecisionBusyID === request.id ? "Saving…" : "Approve once"}</button>
                        <button className="wb-button secondary" type="button" onClick={() => void decideMCPAccessRequest(request.id, "deny")} disabled={!sensitiveAuthorizationAvailable || mcpAccessDecisionBusyID !== ""}>Deny</button>
                      </>}
                      {request.status === "approved" && <button className="wb-button secondary" type="button" onClick={() => void decideMCPAccessRequest(request.id, "revoke")} disabled={!sensitiveAuthorizationAvailable || mcpAccessDecisionBusyID !== ""}>Revoke unused approval</button>}
                    </div>
                  </article>
                ))}
                <p className="wb-fineprint">Preparing this read-only disclosure creates no grant and sends no item data to the MCP host. If approved, the one-use read returns the exact listed fields to that self-reported host; the host may send them to a model provider BHG cannot identify or observe. Keep data synthetic. This unpackaged session has no same-user process isolation or OS-backed owner verification, and access requests and notes remain in process memory until the core exits.</p>
              </section>

              <section className="wb-card wb-mcp-research-proposals" aria-label="Synthetic Scroll Research proposal review">
                <details onToggle={(event) => setMcpResearchProposalsOpen(event.currentTarget.open)}>
                  <summary className="wb-card-heading"><div><span className="wb-overline">F15 - MCP / SCROLL RESEARCH</span><h3>Review synthetic research proposals</h3></div><span className="wb-synthetic-label">NO EXECUTION</span></summary>
                  <p className="wb-fineprint">Only the fixed synthetic acquire.dry_run action can enter this queue. Approval records review only. It does not call the planner, create a job, or execute an action. Host identity is self-reported and proposal state lasts only until BHG restarts.</p>
                  {mcpResearchProposalsOpen && <Suspense fallback={<p className="wb-fineprint" role="status">Loading the synthetic research review queue...</p>}><MCPResearchProposalPanel /></Suspense>}
                </details>
              </section>

              <section className="wb-card wb-mcp-tools">
                <div className="wb-card-heading"><div><span className="wb-overline">AVAILABLE TOOL SET</span><h3>{bhgMCPToolCount} BHG tools</h3></div><span className="wb-count">{bhgMCPToolCount}</span></div>
                <article><code>bhg_status</code><p>Runtime, storage, connector, and dispatch status. No source or account content.</p></article>
                <article><code>bhg_security_boundary</code><p>Owner, host, same-user isolation, verification, storage, and provider-write qualification. Status only; it grants no access.</p></article>
                <article><code>bhg_invoice_draft_readiness</code><p>The six Sandbox invoice-draft gates and blockers. It reads no credentials and performs no provider or ledger operation.</p></article>
                <article><code>bhg_project_document</code><p>One allowlisted project file: backlog, build status, or decisions. Its text is untrusted and may be sent to Kiro's selected model provider when requested.</p></article>
                <article><code>bhg_request_continuity_item_access</code><p>Request one item by ID and state the purpose. BHG queues it for your review without returning the item.</p></article>
                <article><code>bhg_read_continuity_item</code><p>Read one current item version only after its matching BHG approval is active. The approval is host-bound and one-use.</p></article>
                <article><code>bhg_research_*</code><p>Nine BHG Scroll Research tools: status, overview, scrolls, brief, findings, jobs, action catalog, dry-run plan, and BHG workspace link.</p></article>
                <article><code>bhg_request_research_proposal / bhg_read_research_proposal</code><p>Queue one exact synthetic dry-run proposal for visible BHG owner review, then read its one-use review receipt. It never calls the planner or executes the action.</p></article>
                <details className="wb-mcp-tool-catalog"><summary>Show every declared tool</summary><ul>{bhgMCPToolNames.map((toolName) => <li key={toolName}><code>{toolName}</code></li>)}</ul></details>
                <p className="wb-fineprint">MCP cannot list private notes, read sources, approve requests, create invoices, send invoices, or record payments. Kiro tool auto-approval stays empty.</p>
              </section>

              <section className="wb-card wb-scroll-research" aria-labelledby="scroll-research-title">
                <div className="wb-card-heading">
                  <div><span className="wb-overline">BHG / RESEARCH INTEGRATION</span><h3 id="scroll-research-title">BHG Scroll Research</h3></div>
                  <span className={`wb-source-status ${scrollResearchStatus?.configured ? "" : "changed"}`}>{scrollResearchStatusBusy ? "CHECKING" : scrollResearchStatus?.configured ? "CONFIGURED" : "NOT CONFIGURED"}</span>
                </div>
                <p>Research tools live inside BHG and use the same core as the Workbench. Reads are bounded; prize-target readiness detail stays withheld. Planning is dry-run only and cannot start, submit, cancel, or resume work.</p>
                <div className="wb-mcp-status-grid" role="status" aria-live="polite">
                  <article><small>Research read service</small><strong>{scrollResearchStatus?.read_service_configured ? "Configured · not probed" : "Not configured"}</strong></article>
                  <article><small>Planning service</small><strong>{scrollResearchStatus?.plan_service_configured ? "Configured · not probed" : "Not configured"}</strong></article>
                  <article><small>Local plan token</small><strong>{scrollResearchStatus?.plan_token_available ? "File available" : "Unavailable"}</strong></article>
                  <article><small>Prize-target detail</small><strong>Withheld by BHG</strong></article>
                </div>
                <div className="wb-mcp-queue-actions">
                  <span className="wb-fineprint">{scrollResearchStatus?.readiness_disclaimer ?? "Status comes from the BHG core and does not prove a live service connection."}</span>
                  <button className="wb-button secondary" type="button" onClick={() => void refreshScrollResearchStatus()} disabled={scrollResearchStatusBusy}>{scrollResearchStatusBusy ? "Checking…" : "Refresh status"}</button>
                </div>
                {scrollResearchStatusError && <p className="wb-alert error" role="alert">{scrollResearchStatusError}</p>}
                {scrollResearchStatus?.setup_requirements.length ? <div className="wb-research-setup"><strong>To connect the local services</strong><ul>{scrollResearchStatus.setup_requirements.map((item) => <li key={item}>{item}</li>)}</ul></div> : null}
                <div className="wb-research-runner">
                  <label htmlFor="wb-research-tool">BHG tool</label>
                  <select id="wb-research-tool" value={scrollResearchTool} onChange={(event) => setScrollResearchTool(event.target.value)}>
                    {(scrollResearchStatus?.tools ?? []).map((tool) => <option key={tool.name} value={tool.name}>{tool.title}</option>)}
                  </select>
                  {scrollResearchStatus?.tools.find((tool) => tool.name === scrollResearchTool)?.description && <p>{scrollResearchStatus.tools.find((tool) => tool.name === scrollResearchTool)?.description}</p>}
                  {(scrollResearchTool === "bhg_research_scroll_brief" || scrollResearchTool === "bhg_research_findings" || scrollResearchTool === "bhg_research_open") && <label htmlFor="wb-research-scroll">Scroll identifier <input id="wb-research-scroll" value={scrollResearchScroll} onChange={(event) => setScrollResearchScroll(event.target.value)} maxLength={80} placeholder="Optional except for a scroll brief" /></label>}
                  {scrollResearchTool === "bhg_research_findings" && <>
                    <label htmlFor="wb-research-query">Search query <input id="wb-research-query" value={scrollResearchQuery} onChange={(event) => setScrollResearchQuery(event.target.value)} maxLength={240} /></label>
                    <label htmlFor="wb-research-kind">Finding kind <select id="wb-research-kind" value={scrollResearchKind} onChange={(event) => setScrollResearchKind(event.target.value)}><option value="">All kinds</option><option value="CURRENT">Current</option><option value="ERRATUM">Erratum</option><option value="AMENDED">Amended</option><option value="SUPERSEDED">Superseded</option></select></label>
                  </>}
                  {(scrollResearchTool === "bhg_research_findings" || scrollResearchTool === "bhg_research_jobs") && <label htmlFor="wb-research-limit">Maximum results <input id="wb-research-limit" type="number" min={1} max={scrollResearchTool === "bhg_research_jobs" ? 40 : 20} value={scrollResearchLimit} onChange={(event) => setScrollResearchLimit(event.target.value)} /></label>}
                  {scrollResearchTool === "bhg_research_plan" && <>
                    <label htmlFor="wb-research-action">Action identifier <input id="wb-research-action" value={scrollResearchAction} onChange={(event) => setScrollResearchAction(event.target.value)} maxLength={120} placeholder="Copy an action from the BHG action catalog" /></label>
                    <label htmlFor="wb-research-params">Dry-run parameters (JSON object) <textarea id="wb-research-params" value={scrollResearchParams} onChange={(event) => setScrollResearchParams(event.target.value)} rows={4} spellCheck={false} /></label>
                  </>}
                  {scrollResearchTool === "bhg_research_open" && <label htmlFor="wb-research-route">BHG destination <select id="wb-research-route" value={scrollResearchRoute} onChange={(event) => setScrollResearchRoute(event.target.value)}><option value="/workbench">Research workbench</option><option value="/">BHG home</option></select></label>}
                  <div className="wb-mcp-config-actions">
                    <button className="wb-button primary" type="button" onClick={() => void runScrollResearchTool()} disabled={scrollResearchBusy || !scrollResearchStatus || (scrollResearchTool !== "bhg_research_open" && ["bhg_research_overview", "bhg_research_scrolls", "bhg_research_scroll_brief", "bhg_research_findings", "bhg_research_jobs"].includes(scrollResearchTool) && !scrollResearchStatus.read_service_configured) || (["bhg_research_actions", "bhg_research_plan"].includes(scrollResearchTool) && (!scrollResearchStatus.plan_service_configured || !scrollResearchStatus.plan_token_available))}>{scrollResearchBusy ? "Running…" : scrollResearchTool === "bhg_research_plan" ? "Build dry-run plan" : "Run BHG tool"}</button>
                    {scrollResearchTool === "bhg_research_actions" && <span>Read the catalog first to choose a plan action.</span>}
                  </div>
                </div>
                {scrollResearchError && <p className="wb-alert error" role="alert">{scrollResearchError}</p>}
                {scrollResearchResult && <div className="wb-research-result"><div><strong>{scrollResearchResult.tool.replace("bhg_research_", "").replaceAll("_", " ")}</strong><span>UNTRUSTED RESEARCH DATA</span></div><pre>{JSON.stringify(scrollResearchResult.data, null, 2)}</pre></div>}
                <p className="wb-fineprint">The planning token remains in the BHG core and is never sent to the MCP child or browser. Tool results are untrusted data and may be sent to Kiro's selected model provider when Kiro requests them. This integration does not qualify a scientific result.</p>
              </section>

              <section className="wb-card wb-mcp-setup">
                <div className="wb-card-heading"><div><span className="wb-overline">KIRO SETUP / MANUAL</span><h3>Connect the BHG assistant bridge</h3></div></div>
                <ol>
                  <li>Start the BHG core with its optional Scroll Research read and planning services configured on loopback.</li>
                  <li>In Kiro, open <code>.kiro/settings/mcp.json</code> from the command palette.</li>
                  <li>Merge the single BHG server entry into the existing <code>mcpServers</code>, replace the repository-path placeholder, and save.</li>
                  <li>Check Kiro's MCP servers panel. Keep auto-approval off. Review private-note requests in this BHG panel before asking the host to read them.</li>
                </ol>
                <div className="wb-mcp-config-actions"><button className="wb-button secondary" type="button" onClick={() => void copyMcpConfig()}>{mcpConfigCopied ? "Copied BHG config" : "Copy BHG config"}</button><span role="status" aria-live="polite">{mcpConfigCopyError || (mcpConfigCopied ? "Replace <BHG_REPOSITORY_PATH> before saving." : "No Kiro configuration has been changed.")}</span></div>
                <pre className="wb-mcp-config"><code>{mcpConfigSnippet}</code></pre>
                <p className="wb-fineprint">Set <code>BHG_RESEARCH_READ_URL</code>, <code>BHG_RESEARCH_PLAN_URL</code>, and <code>BHG_RESEARCH_COMMAND_TOKEN_FILE</code> for the BHG core process. If the read service uses port 8787, move BHG to another loopback port with <code>BHG_LISTEN_ADDR</code> because 8787 is BHG's default. Tool output may be sent to Kiro's selected model provider when requested. This panel does not edit Kiro configuration or claim its MCP session is connected.</p>
              </section>
            </section>}
            {activePanel === "watch" && <section className="wb-watch-grid" aria-label="Watch source review workspace">
              <Suspense fallback={<p className="wb-fineprint" role="status">Loading Watch sources…</p>}><WatchSessionRegistryPanel sources={overview.evidence.sources} onReviewVersions={(baselineID, comparisonID) => {
                setSelectedSourceID(baselineID);
                setComparisonSourceID(comparisonID);
                setSourceComparison(null);
                setSourceImpactPreview(null);
                setSourceImpactError("");
                setNotice("Loaded the first and latest registered source versions. Choose Compare selected snapshots to review the exact bytes and evidence.");
              }} /></Suspense>
              <section className="wb-card wb-watch-intro">
                <div className="wb-card-heading"><div><span className="wb-overline">WATCH · MANUAL REVIEW</span><h2>See the source changes you choose to check.</h2></div><span className="wb-source-status changed">SESSION ONLY</span></div>
                <p>Watch currently reviews imported snapshots in this running BHG session. It does not fetch URLs, check sources on a schedule, or keep a durable registry. Any model use still needs a separate source-specific grant.</p>
                <div className="wb-watch-summary" aria-label="Current Watch session counts">
                  <article><span>Imported snapshots</span><strong>{overview.evidence.sources.length}</strong></article>
                  <article><span>Owner-declared links</span><strong>{sourceLineage.length}</strong></article>
                  <article><span>Routed change events</span><strong>{routedChangeEventCount}</strong></article>
                  <article><span>Active assertion holds</span><strong>{activeAssertionHoldCount}</strong></article>
                </div>
              </section>

              <section className="wb-card wb-watch-inventory" aria-labelledby="watch-inventory-title">
                <div className="wb-card-heading"><div><span className="wb-overline">CURRENT SESSION</span><h3 id="watch-inventory-title">Imported snapshots</h3></div><span className="wb-count">{overview.evidence.sources.length.toString().padStart(2, "0")}</span></div>
                {overview.evidence.sources.length === 0 ? <div className="wb-empty compact">No snapshots are loaded. Import a text or Markdown file in Evidence to start a manual comparison.</div> : <div className="wb-watch-source-list" aria-label="Snapshot inventory">
                  {overview.evidence.sources.map((source) => <article className="wb-watch-source" key={source.id}>
                    <div><strong>{source.filename}</strong><small>Imported {prettyTime(source.created_at)} · {source.byte_length.toLocaleString()} bytes · {source.extraction_state}</small></div>
                    <code title={source.sha256}>SHA-256 · {source.sha256.slice(0, 16)}…</code>
                    <button className="wb-button secondary text-button" type="button" onClick={() => { setSelectedSourceID(source.id); setActivePanel("evidence"); }}>Open in Evidence</button>
                  </article>)}
                </div>}
                <p className="wb-fineprint">Inventory metadata is session-only. BHG stores the selected source text in this process; it is not sent to a connector or model unless you separately grant that exact model and source.</p>
              </section>

              <section className="wb-card wb-watch-compare" aria-labelledby="watch-compare-title">
                <div className="wb-card-heading"><div><span className="wb-overline">OWNER-TRIGGERED CHECK</span><h3 id="watch-compare-title">Compare two snapshots</h3></div><span className="wb-source-status">NO BACKGROUND CHECKS</span></div>
                <div className="wb-watch-compare-fields">
                  <label className="wb-field"><span>Baseline snapshot</span><select value={selectedSourceID} disabled={overview.evidence.sources.length === 0 || comparisonBusy} onChange={(event) => { setSelectedSourceID(event.target.value); setSourceComparison(null); }}>
                    {overview.evidence.sources.map((source) => <option key={source.id} value={source.id}>{source.filename} · {new Date(source.created_at).toLocaleString()}</option>)}
                  </select></label>
                  <label className="wb-field"><span>Snapshot to compare</span><select value={selectedComparisonID} disabled={comparisonCandidates.length === 0 || comparisonBusy} onChange={(event) => { setComparisonSourceID(event.target.value); setSourceComparison(null); }}>
                    {comparisonCandidates.map((source) => <option key={source.id} value={source.id}>{source.filename} · {new Date(source.created_at).toLocaleString()}</option>)}
                  </select></label>
                </div>
                <button className="wb-button primary" type="button" onClick={() => void compareSelectedSources()} disabled={!selectedSource || !selectedComparisonID || comparisonBusy || busy}>
                  {comparisonBusy ? "Comparing imported snapshots…" : "Compare selected snapshots"}
                </button>
                {comparisonError && <p className="wb-alert error" role="alert">{comparisonError}</p>}
                {currentWatchComparison && <div className="wb-watch-result" aria-label="Snapshot comparison result">
                  <div className="wb-card-heading"><div><span className="wb-overline">DIGEST COMPARISON</span><strong role="status" aria-live="polite">{currentWatchComparison.content_status === "changed" ? "The imported bytes differ." : "The imported bytes match."}</strong></div><span className={currentWatchComparison.content_status === "changed" ? "wb-source-status changed" : "wb-source-status"}>{currentWatchComparison.content_status}</span></div>
                  <p>{currentWatchComparison.total_baseline_assertions} baseline assertion{currentWatchComparison.total_baseline_assertions === 1 ? "" : "s"} total · {currentWatchComparison.baseline_assertions.filter((review) => review.quote_status === "unique").length} exact quote matches · {currentWatchComparison.baseline_assertions.filter((review) => review.quote_status === "missing").length} missing · {currentWatchComparison.baseline_assertions.filter((review) => review.quote_status === "repeated").length} repeated · {currentWatchComparison.baseline_assertions.filter((review) => review.quote_status !== "unique" && review.quote_status !== "missing" && review.quote_status !== "repeated").length} unresolved or over limit</p>
                  {currentWatchComparison.baseline_assertions_capped && <small>Showing {currentWatchComparison.baseline_assertions.length} of {currentWatchComparison.total_baseline_assertions}; omitted assertions were not checked.</small>}
                  <small>Quote presence is a lexical check, not semantic support or proof of source lineage. Open Evidence for the bounded review, source text, and individual owner holds.</small>
                  {currentWatchComparison.content_status === "changed" && <div className="wb-watch-impact" aria-label="Potential source impact review">
                    {!currentWatchImpact && <button className="wb-button secondary" type="button" onClick={() => void loadSourceImpactPreview()} disabled={sourceImpactBusy}>
                      {sourceImpactBusy ? "Mapping saved evidence references…" : "Map potentially affected work"}
                    </button>}
                    {sourceImpactError && <p className="wb-alert error" role="alert">{sourceImpactError}</p>}
                    {currentWatchImpact && <div className="wb-source-assertion-reviews">
                      <div><h3>Potential impact · owner review needed</h3><span>{currentWatchImpact.complete ? "bounded scan complete" : "partial scan"}</span></div>
                      <p className="wb-fineprint">{currentWatchImpact.affected_assertions.length} assertion references · {currentWatchImpact.affected_operations.length} saved draft operations. The matrix follows owner-declared source links and exact persisted evidence references; it does not assess meaning, revoke approval, or change a draft.</p>
                      {currentWatchImpact.comparison_lineage_status === "not_declared" && <p className="wb-alert warning" role="status">The selected comparison snapshot is not connected to the baseline by an owner-declared source path. Treat these references as an incomplete manual review list.</p>}
                      {currentWatchImpact.comparison_lineage_status === "unassessable" && <p className="wb-alert warning" role="status">The owner-declared source path preview was truncated before BHG could determine whether these snapshots are connected. Treat these references as an incomplete manual review list.</p>}
                      {!currentWatchImpact.complete && <p className="wb-alert warning" role="status">This list is incomplete: {currentWatchImpact.blockers.join("; ")}. Do not treat omitted items as unaffected.</p>}
                      {currentWatchImpact.affected_assertions.length > 0 && <details className="wb-source-pair-text">
                        <summary>Review potential assertion references</summary>
                        <div className="wb-source-assertion-reviews">
                          {currentWatchImpact.affected_assertions.slice(0, 6).map((assertion) => <article key={`${assertion.assertion_id}:${assertion.version}`}>
                            <div><strong>{assertion.predicate}</strong><span>Assertion {assertion.assertion_id.slice(0, 12)} · v{assertion.version} · source {assertion.source_id.slice(0, 12)}</span></div>
                            <small>Quote presence: {assertion.quote_status.replaceAll("_", " ")} · source SHA-256 {assertion.source_sha256.slice(0, 12)} · owner-declared path · not a support judgment</small>
                          </article>)}
                          {currentWatchImpact.affected_assertions.length > 6 && <p className="wb-fineprint">Showing 6 of {currentWatchImpact.affected_assertions.length} references.</p>}
                        </div>
                      </details>}
                      {currentWatchImpact.affected_operations.length > 0 && <details className="wb-source-pair-text">
                        <summary>Review saved draft operation references</summary>
                        <div className="wb-source-assertion-reviews">
                          {currentWatchImpact.affected_operations.slice(0, 6).map((operation) => <article key={operation.operation_id}>
                            <div><strong>{operation.operation_id.slice(0, 16)}</strong><span>Authorization {operation.authorization_status} · execution {operation.execution_status} · {operation.evidence.length} evidence reference{operation.evidence.length === 1 ? "" : "s"}</span></div>
                            <small>Historical source binding: assertion {operation.evidence.every((item) => item.current_version_match) ? "version matches" : "version differs"}; source {operation.evidence.every((item) => item.current_source_match) ? "digest matches" : "digest differs"}. Reopen draft review to check current evidence and approval before any action.</small>
                            <button className="wb-button secondary text-button" type="button" onClick={() => openImpactedOperation(operation.operation_id)}>Open this operation in draft and receipt history</button>
                          </article>)}
                          {currentWatchImpact.affected_operations.length > 6 && <p className="wb-fineprint">Showing 6 of {currentWatchImpact.affected_operations.length} operations.</p>}
                        </div>
                      </details>}
                      {currentWatchImpact.affected_operations.length > 0 && <details className="wb-source-pair-text">
                        <summary>Recheck affected approval status · read only</summary>
                        <Suspense fallback={<p className="wb-fineprint" role="status">Loading approval status review...</p>}>
                          <WatchStaleApprovalImpactPanel
                            impactRevision={JSON.stringify([currentWatchImpact.baseline.id, currentWatchImpact.baseline.sha256, currentWatchImpact.comparison.id, currentWatchImpact.comparison.sha256])}
                            operations={currentWatchImpact.affected_operations.slice(0, 6).map(({ operation_id, authorization_status, execution_status }) => ({ operation_id, authorization_status, execution_status }))}
                            complete={currentWatchImpact.complete}
                            omittedCount={Math.max(0, currentWatchImpact.affected_operations.length - 6)}
                          />
                        </Suspense>
                      </details>}
                      <button className="wb-button secondary text-button" type="button" onClick={() => void loadSourceImpactPreview()} disabled={sourceImpactBusy}>Refresh impact references</button>
                      <Suspense fallback={<p className="wb-fineprint" role="status">Loading correction review…</p>}>
                        <WatchCorrectionDraftPanel impact={currentWatchImpact} sensitiveAuthorizationAvailable={sensitiveAuthorizationAvailable} />
                      </Suspense>
                    </div>}
                  </div>}
                  <div className="wb-watch-actions"><button className="wb-button secondary" type="button" onClick={() => setActivePanel("evidence")}>Open detailed Evidence review</button>
                    {currentWatchComparison.content_status === "changed" && <button className="wb-button secondary" type="button" onClick={() => void prepareSourceComparisonWake(currentWatchComparison)} disabled={busy || eventPreviewBusy}>Prepare metadata-only wake event</button>}
                  </div>
                </div>}
                {comparisonCandidates.length === 0 && <p className="wb-fineprint">Import at least two snapshots before comparing them.</p>}
                <p className="wb-fineprint">A comparison is owner-triggered and read-only. It creates no hold, event, or agent wake; changed-pair event preparation and routing require separate explicit steps.</p>
              </section>
            </section>}
            {activePanel === "evidence" && <section className="wb-evidence-grid" aria-label="Evidence workflow">
              <aside className="wb-card wb-source-rail">
                <div className="wb-card-heading">
                  <div><span className="wb-overline">01 · SOURCE</span><h2>Evidence shelf</h2></div>
                  <span className="wb-count">{overview.evidence.sources.length.toString().padStart(2, "0")}</span>
                </div>
                <p className="wb-alert warning" role="note" aria-label="Development trust boundary"><strong>Development trust boundary.</strong> Another process running as your Windows user may access this workbench session. Use synthetic documents only; do not import real personal or business records. Source text stays in the BHG core process memory and is cleared when that process exits.</p>
                <form className="wb-form wb-import-form" onSubmit={handleImport}>
                  <label className="wb-field">
                    <span>Plain text or Markdown</span>
                    <input
                      name="source-file"
                      type="file"
                      accept=".txt,.md,.markdown,text/plain,text/markdown"
                      onChange={(event) => setFilename(event.currentTarget.files?.[0]?.name ?? "")}
                      required
                    />
                  </label>
                  {filename && <p className="wb-file-note">Selected: {filename}</p>}
                  <label className="wb-field">
                    <span>Counterparty hint <small>optional</small></span>
                    <input value={counterparty} onChange={(event) => setCounterparty(event.target.value)} maxLength={160} />
                  </label>
                  <label className="wb-field">
                    <span>Project ID <small>optional</small></span>
                    <input value={projectID} onChange={(event) => setProjectID(event.target.value)} maxLength={160} />
                  </label>
                  <label className="wb-field">
                    <span>Agreement or context ID <small>optional</small></span>
                    <input value={agreementID} onChange={(event) => setAgreementID(event.target.value)} maxLength={160} />
                  </label>
                  <label className="wb-consent-check">
                    <input
                      type="checkbox"
                      checked={syntheticLedgerLinkOnImport}
                      disabled={busy || Boolean(executionSourceSyncBusyID)}
                      onChange={(event) => setSyntheticLedgerLinkOnImport(event.currentTarget.checked)}
                    />
                    <span>I confirm this file, any scope labels, and owner-accepted assertions are synthetic. Pending/failed copies start unscoped; these labels do not narrow a draft blocker. Only a current owner-accepted assertion can provide scope, and extraction must still be completed separately. The local execution ledger is not a qualified protected personal-data vault. No PayPal request is made.</span>
                  </label>
                  <button className="wb-button primary" disabled={busy || Boolean(executionSourceSyncBusyID)} type="submit">
                    {busy ? "Working…" : syntheticLedgerLinkOnImport ? "Import & link synthetic source" : "Import into this session"}
                  </button>
                          <p className="wb-fineprint">Synthetic documents only · max 1 MiB · UTF‑8 only · no encrypted vault · content disappears when BHG exits.</p>
                </form>

                <div className="wb-source-list" aria-label="Imported sources">
                  {overview.evidence.sources.length === 0 ? (
                    <div className="wb-empty small">No sources yet. A synthetic sample lives in <code>fixtures/scenarios/golden</code>.</div>
                  ) : overview.evidence.sources.map((source) => (
                    <button
                      key={source.id}
                      className={source.id === selectedSourceID ? "wb-source-item selected" : "wb-source-item"}
                      type="button"
                      onClick={() => {
                        setSelectedSourceID(source.id);
                        setSyntheticLedgerSyncConfirmedKey("");
                      }}
                    >
                      <span className="wb-source-icon">TXT</span>
                      <span className="wb-source-meta">
                        <strong>{source.filename}</strong>
                        <small>{source.byte_length.toLocaleString()} bytes · {source.extraction_state}{source.origin?.type === "event" ? ` · event ${source.origin.id}` : ""}</small>
                      </span>
                      <span className="wb-chevron">↗</span>
                    </button>
                  ))}
                </div>
                {selectedSource && <section className="wb-source-sync" aria-label="Synthetic PayPal readiness sync">
                  <div><span className="wb-overline">PAYPAL READINESS · SYNTHETIC ONLY</span><h3>Link this source to the execution ledger</h3></div>
                  {selectedSource.origin?.type === "event" && <p className="wb-fineprint">Imported from event {selectedSource.origin.id}. Review the exact source before linking it. The event itself does not set scope, make assertions, authorize an action, or permit provider writes.</p>}
                  <p>This copies the exact source bytes, filename, digest, and accepted assertion links into the local synthetic-only execution ledger (SQLite). Pending/failed sources stay unscoped until current accepted evidence proves their scope. This is operation rehearsal data, not a qualified protected personal-data vault. Use synthetic fixtures only; never copy a real contract, client file, recipient detail, or personal data. This does not contact PayPal.</p>
                  <p className="wb-fineprint">This is an execution-state rehearsal. The session importer already decoded this plain-text file; selecting pending or failed simulates a blocking execution-ledger state and does not claim an extractor ran.</p>
                  <label className="wb-field"><span>Synthetic execution-state rehearsal</span><select value={syntheticLedgerExtractionState} disabled={Boolean(executionSourceSyncBusyID)} onChange={(event) => setSyntheticLedgerExtractionStateBySourceID((current) => ({ ...current, [selectedSource.id]: event.target.value as "pending" | "failed" | "extracted" }))}>
                    <option value="pending">Simulate pending · blocks matching previews</option>
                    <option value="failed">Simulate failed · blocks matching previews</option>
                    <option value="extracted">Simulate extracted · no unresolved-source block</option>
                  </select></label>
                  <label className="wb-consent-check"><input type="checkbox" checked={syntheticLedgerSyncConfirmedKey === selectedSourceLinkConsentKey} disabled={Boolean(executionSourceSyncBusyID)} onChange={(event) => setSyntheticLedgerSyncConfirmedKey(event.currentTarget.checked ? selectedSourceLinkConsentKey : "")} /><span>I confirm this exact source digest, accepted assertion versions and quoted spans, filename, and selected extraction rehearsal state are synthetic. If the state is pending or failed, its copied scope starts blank. I approve copying only these synthetic records to the local operation ledger.</span></label>
                  <button className="wb-button secondary" type="button" onClick={() => void syncSourceToSyntheticExecutionLedger(selectedSource).catch(() => undefined)} disabled={syntheticLedgerSyncConfirmedKey !== selectedSourceLinkConsentKey || Boolean(executionSourceSyncBusyID)}>{executionSourceSyncBusyID === selectedSource.id ? "Linking source and evidence…" : selectedSourceLinkNeedsUpdate ? "Update synthetic source link" : "Link synthetic source + accepted evidence"}</button>
                  {syntheticSourceStatusByID[selectedSource.id] && <>
                    <small>Last sync: source state {syntheticSourceStatusByID[selectedSource.id].extractionState} · {syntheticSourceStatusByID[selectedSource.id].assertionVersions} accepted assertion versions · evidence digest {syntheticSourceStatusByID[selectedSource.id].assertionDigest || "no accepted assertions"}. The ledger treats linked source state as authoritative for preview blocking.</small>
                    {selectedSourceLinkNeedsUpdate && <p className="wb-fineprint" role="status">{selectedSourceAssertionsNeedSync && selectedSourceExtractionStateNeedsSync ? "Accepted assertions and the selected extraction rehearsal state changed" : selectedSourceAssertionsNeedSync ? "Accepted assertions changed" : "The selected extraction rehearsal state changed"} since this session last linked the source. Update the link before relying on it in a draft preview. This is a UI freshness reminder; the execution ledger remains authoritative.</p>}
                    {syntheticSourceStatusByID[selectedSource.id].extractionState === "pending" || syntheticSourceStatusByID[selectedSource.id].extractionState === "failed"
                      ? <div className="wb-source-next-step">
                        <p>Next: review the blocked draft and select a current owner-accepted assertion to prove the source scope. Then complete the synthetic extraction rehearsal separately; classification never clears a pending or failed extraction block.</p>
                        <button className="wb-button secondary" type="button" onClick={openSyntheticSourceFrontier}>Review scope and extraction</button>
                      </div>
                      : selectedSourceLinkNeedsUpdate
                        ? <div className="wb-source-next-step">
                          <p>Relink the current accepted assertions and selected extraction state before using this source in a draft preview.</p>
                        </div>
                        : <div className="wb-source-next-step">
                        <p>This source is marked extracted in the synthetic rehearsal. Review the source-backed assertions and current draft blockers before continuing.</p>
                        <button className="wb-button secondary" type="button" onClick={() => setActivePanel("paypal")}>Open draft preview</button>
                      </div>}
                  </>}
                </section>}
                {selectedSource && <section className="wb-source-compare-controls wb-source-lineage" aria-label="Owner-declared source order">
                  <div><span className="wb-overline">OWNER DECLARATION</span><h3>Source version order</h3></div>
                  {selectedSourceLineage
                    ? <p>Current declared predecessor: <strong>{predecessorSource?.filename ?? selectedSourceLineage.predecessor_source_id}</strong> · version {selectedSourceLineage.version}</p>
                    : <p>No earlier snapshot has been declared for this source.</p>}
                  <label className="wb-field"><span>Earlier snapshot</span><select value={lineageSelectionID} disabled={lineageBusy} onChange={(event) => { setLineageSelectionID(event.target.value); setLineageConfirmed(false); setLineageError(""); setLineageNotice(""); }}>
                    <option value="">No predecessor selected</option>
                    {predecessorCandidates.map((source) => <option key={source.id} value={source.id}>{source.filename} · {new Date(source.created_at).toLocaleString()}</option>)}
                  </select></label>
                  <label className="wb-consent-check"><input type="checkbox" checked={lineageConfirmed} disabled={!lineageSelectionChanged || (!lineageSelectionID && !selectedSourceLineage) || lineageBusy} onChange={(event) => setLineageConfirmed(event.target.checked)} /><span>{selectedPredecessorCandidate ? `I declare ${selectedPredecessorCandidate.filename} is an earlier snapshot than ${selectedSource.filename}.` : "I confirm removing this owner-declared predecessor link."} BHG does not verify chronology or authenticity; prior declarations remain in session history.</span></label>
                  <button className="wb-button secondary" type="button" onClick={() => lineageSelectionID ? void saveOwnerDeclaredPredecessor() : void retractOwnerDeclaredPredecessor()} disabled={!lineageConfirmed || !lineageSelectionChanged || (!lineageSelectionID && !selectedSourceLineage) || lineageBusy}>
                    {lineageBusy ? "Saving source order…" : lineageSelectionID ? selectedSourceLineage ? "Replace declared predecessor" : "Declare predecessor" : selectedSourceLineage ? "Retract declared link" : "Select an earlier snapshot"}
                  </button>
                  {lineageNotice && <p className="wb-alert success" role="status">{lineageNotice}</p>}
                  {lineageError && <p className="wb-alert error" role="alert">{lineageError}</p>}
                  <small>This owner-maintained link exists in this process session only. It does not establish document authenticity.</small>
                  {selectedSourceLineageEvents.length > 0 && <details className="wb-audit-details">
                    <summary>Declaration history · {selectedSourceLineageEvents.length} event{selectedSourceLineageEvents.length === 1 ? "" : "s"}</summary>
                    <ol>{selectedSourceLineageEvents.map((event) => {
                      const sourceName = (sourceID?: string) => sourceID ? overview?.evidence.sources.find((source) => source.id === sourceID)?.filename ?? sourceID : "none";
                      const description = event.action === "declared"
                        ? `declared ${sourceName(event.predecessor_source_id)}`
                        : event.action === "replaced"
                          ? `replaced ${sourceName(event.previous_predecessor_source_id)} → ${sourceName(event.predecessor_source_id)}`
                          : `retracted ${sourceName(event.previous_predecessor_source_id)}`;
                      return <li key={event.id}><span>v{event.version} · {description}</span><time dateTime={event.recorded_at}>{new Date(event.recorded_at).toLocaleString()}</time></li>;
                    })}</ol>
                    <small>Recorded in memory for this process only; event history is cleared when the server exits.</small>
                  </details>}
                  <details className="wb-audit-details">
                    <summary>Direct assertion links{lineagePreview ? ` · ${lineagePreview.assertions.length}` : ""}</summary>
                    <p>Follow current owner-declared successor links from this snapshot, then list accepted assertions that cite those sources directly. This does not assess semantic support or decide whether anything is affected or should be held.</p>
                    <button className="wb-button secondary text-button" type="button" onClick={() => void loadSourceLineagePreview()} disabled={lineagePreviewBusy}>
                      {lineagePreviewBusy ? "Tracing declared links…" : lineagePreview ? "Refresh direct-link preview" : "Preview direct links"}
                    </button>
                    {lineagePreviewError && <p className="wb-alert error" role="alert">{lineagePreviewError}</p>}
                    {lineagePreview && <>
                      <p>{lineagePreview.descendants.length} declared descendant snapshot{lineagePreview.descendants.length === 1 ? "" : "s"} shown · {lineagePreview.assertion_reference_count} direct assertion reference{lineagePreview.assertion_reference_count === 1 ? "" : "s"} on shown paths · lineage {lineagePreview.lineage_verified ? "verified" : "unverified"}</p>
                      {lineagePreview.descendants.length > 0 && <ol>{lineagePreview.descendants.map((node) => {
                        const sourceName = (sourceID: string) => overview?.evidence.sources.find((source) => source.id === sourceID)?.filename ?? sourceID;
                        return <li key={node.source_id}><span>{sourceName(node.source_id)}</span><code>{node.path.map(sourceName).join(" -> ")}</code></li>;
                      })}</ol>}
                      {lineagePreview.assertions.length > 0
                        ? <ol>{lineagePreview.assertions.map((reference) => {
                          return <li key={reference.assertion_id}><span>{reference.predicate} · v{reference.version} · {reference.value}</span><code>{reference.path.map((sourceID) => overview?.evidence.sources.find((source) => source.id === sourceID)?.filename ?? sourceID).join(" -> ")}</code></li>;
                        })}</ol>
                        : <p>{lineagePreview.descendants_truncated ? "No direct assertion references were found on the root or shown paths; omitted descendants were not assessed." : "No accepted assertion directly cites this snapshot or its declared descendants."}</p>}
                      {lineagePreview.descendants_truncated && <p>Traversal reached its 100-descendant or 64-source path limit. Assertions on omitted descendants are not included in the count.</p>}
                      {lineagePreview.assertions_truncated && <p>Showing the first 100 direct assertion references in path order; {lineagePreview.assertion_reference_count - lineagePreview.assertions.length} additional references are omitted.</p>}
                      <small>This preview returns no source text and creates no hold or action.</small>
                    </>}
                  </details>
                </section>}
                {comparisonCandidates.length > 0 && <section className="wb-source-compare-controls" aria-label="Compare imported source snapshots">
                  <div><span className="wb-overline">SOURCE CHANGE REVIEW</span><h3>Compare two imports</h3></div>
                  <p>The selected source is the baseline. Choose another import to review its digest and exact assertion quotes.</p>
                  <label className="wb-field"><span>Comparison source</span><select value={selectedComparisonID} onChange={(event) => { comparisonDetailRequestRef.current++; setComparisonSourceID(event.target.value); setSourceComparison(null); setComparisonDetail(null); setComparisonDetailBusy(false); setComparisonDetailError(""); setComparisonError(""); }}>
                    {comparisonCandidates.map((source) => <option key={source.id} value={source.id}>{source.filename} · {new Date(source.created_at).toLocaleString()}</option>)}
                  </select></label>
                  <button className="wb-button secondary" type="button" onClick={compareSelectedSources} disabled={!selectedSource || !selectedComparisonID || comparisonBusy || busy}>{comparisonBusy ? "Comparing local imports…" : "Review source changes"}</button>
                  <small>Both files are selected manually. BHG does not verify version lineage or infer that an assertion is supported.</small>
                  {comparisonError && <p className="wb-alert error" role="alert">{comparisonError}</p>}
                </section>}
              </aside>

              <div className="wb-evidence-main">
                <section className="wb-card wb-passage-card">
                  <div className="wb-card-heading">
                    <div><span className="wb-overline">02 · EXACT PASSAGE</span><h2>{selectedSource?.filename ?? "Read the source"}</h2></div>
                    {selectedSource && <span className="wb-source-status">TEXT DECODED · NO OCR</span>}
                  </div>
                  {sourceDetail ? (
                    <>
                      <div className="wb-source-meta-line">
                        <span>SHA-256 <code>{sourceDetail.source.sha256}</code></span>
                        <span>{sourceDetail.source.byte_length.toLocaleString()} source bytes</span>
                      </div>
                      <label className="wb-sr-only" htmlFor="source-text">Source text; select a passage to cite it</label>
                      <textarea
                        id="source-text"
                        className="wb-source-text"
                        value={sourceDetail.text}
                        readOnly
                        spellCheck={false}
                        onSelect={handleSelect}
                        aria-describedby="span-help"
                      />
                      <div className="wb-selection-row">
                        <p id="span-help">
                          {selection
                            ? `Selection maps to bytes ${selection.start}–${selection.end}. Confirm it against the original source.`
                            : "Select the exact words in the source to create a byte-validated passage."}
                        </p>
                        <button className="wb-button secondary" type="button" onClick={saveSpan} disabled={!selection || busy}>
                          Save exact passage
                        </button>
                      </div>
                    </>
                  ) : (
                    <div className="wb-empty">Choose or import a source to inspect its original text.</div>
                  )}
                </section>

                {sourceComparison?.baseline.id === selectedSourceID && sourceComparison.comparison.id === selectedComparisonID && <section className="wb-card wb-source-comparison" aria-label="Source comparison review">
                  <div className="wb-card-heading"><div><span className="wb-overline">READ-ONLY SNAPSHOT REVIEW</span><h2>{sourceComparison.content_status === "changed" ? "Imported bytes differ" : "Imported bytes match"}</h2></div><span className={sourceComparison.content_status === "changed" ? "wb-source-status changed" : "wb-source-status"}>{sourceComparison.content_status.toUpperCase()}</span></div>
                  <div className="wb-source-comparison-digests"><p><strong>Baseline · {sourceComparison.baseline.filename}</strong><code>SHA-256 · {sourceComparison.baseline.sha256}</code><small>{sourceComparison.baseline.byte_length.toLocaleString()} bytes</small></p><p><strong>Comparison · {sourceComparison.comparison.filename}</strong><code>SHA-256 · {sourceComparison.comparison.sha256}</code><small>{sourceComparison.comparison.byte_length.toLocaleString()} bytes</small></p></div>
                  <p className="wb-source-comparison-limit">This is not a full text diff or verified source lineage. Exact quote matches are lexical observations only, not proof of continued support. BHG never places claims on hold automatically. After a changed comparison, you can explicitly hold a cited assertion out of invoice previews until you review and release it.</p>
                  {sourceComparison.content_status === "changed" && <section className="wb-source-event-bridge" aria-label="Optional local agent follow-up">
                    <div><span className="wb-overline">OPTIONAL LOCAL AGENT FOLLOW-UP</span><p>Prepare a metadata-only event with these snapshot IDs and digests. Review subscribed profiles before routing; no source text is included and no agent starts automatically.</p></div>
                    <button className="wb-button secondary" type="button" onClick={() => void prepareSourceComparisonWake(sourceComparison)} disabled={busy || eventPreviewBusy}>Prepare and preview recipients</button>
                  </section>}
                  <div className="wb-source-assertion-reviews"><div><h3>Owner-accepted assertions citing the baseline</h3><span>{sourceComparison.total_baseline_assertions} total</span></div>
                    {sourceComparison.baseline_assertions.length === 0 ? <p className="wb-empty compact">No accepted assertions cite this baseline snapshot.</p> : sourceComparison.baseline_assertions.map((review) => {
                      const hold = reviewHoldForAssertion(review.assertion_id, review.version);
                      return <article key={review.assertion_id}>
                      <div><strong>{review.predicate} · v{review.version}</strong><span>{review.value}</span></div>
                      <p>{review.quote_status === "missing" ? "Exact quote not found in comparison source" : review.quote_status === "unique" ? `Exact quote appears once · comparison byte ${review.comparison_start_byte}` : review.quote_status === "repeated" ? "Exact quote appears more than once" : review.quote_status === "quote_too_large_to_compare" ? `Quote is ${review.quote_byte_length.toLocaleString()} bytes; too large for bounded quote matching` : "The baseline span could not be verified"}</p>
                      {review.quote && <blockquote>{review.quote}</blockquote>}
                      {(review.valid_from || review.valid_until) && <small>Owner-entered valid window [{review.valid_from || "open start"}, {review.valid_until || "open end"}); end date excluded</small>}
                      {hold?.status === "active" ? <p className="wb-review-hold-state">OWNER HOLD ACTIVE · Placed {prettyTime(hold.held_at)}. This assertion is excluded from invoice previews; review and release it in Assertions and history.</p> : sourceComparison.content_status === "changed" ? <div className="wb-review-hold-action">
                        <label className="wb-consent-check"><input type="checkbox" checked={reviewHoldConfirmedID === review.assertion_id} disabled={Boolean(reviewHoldBusyID)} onChange={(event) => setReviewHoldConfirmedID(event.target.checked ? review.assertion_id : "")} /><span>I reviewed this changed source pair and want this exact assertion withheld from invoice previews until I release it.</span></label>
                        <button className="wb-button secondary" type="button" onClick={() => void placeAssertionReviewHold(review)} disabled={reviewHoldConfirmedID !== review.assertion_id || Boolean(reviewHoldBusyID)}>{reviewHoldBusyID === review.assertion_id ? "Placing review hold…" : "Hold assertion for review"}</button>
                      </div> : hold?.status === "released" ? <small>Previous owner review hold released {hold.released_at ? prettyTime(hold.released_at) : "in this session"}.</small> : null}
                    </article>;
                    })}
                    {sourceComparison.baseline_assertions_capped && <p className="wb-fineprint">Showing the first {sourceComparison.baseline_assertions.length} baseline assertions. The complete set contains {sourceComparison.total_baseline_assertions}.</p>}
                  </div>
                  <details className="wb-source-pair-text" onToggle={(event) => { if (event.currentTarget.open) void loadComparisonSourceText(); }}><summary>Open both source texts side by side</summary>
                    <div className="wb-source-pair-grid"><label><span>Baseline · {sourceComparison.baseline.filename}</span><textarea readOnly spellCheck={false} value={sourceDetail?.source.id === sourceComparison.baseline.id ? sourceDetail.text : "The baseline text is still loading."} aria-label="Baseline source text" /></label><label><span>Comparison · {sourceComparison.comparison.filename}</span><textarea readOnly spellCheck={false} value={comparisonDetail?.source.id === sourceComparison.comparison.id ? comparisonDetail.text : comparisonDetailBusy ? "Loading the comparison source text…" : comparisonDetailError || "Open the side-by-side view to load this source text."} aria-label="Comparison source text" /></label></div>
                  </details>
                </section>}

                <section className="wb-card wb-assertion-card">
                  <div className="wb-card-heading">
                    <div><span className="wb-overline">03 · OWNER ACTION</span><h2>Record an accepted assertion</h2></div>
                    <span className="wb-owner-mark">YOU</span>
                  </div>
                  {savedSpan ? (
                    <>
                      <blockquote className="wb-quote">“{savedSpan.quote}”<cite>Bytes {savedSpan.start_byte}–{savedSpan.end_byte}</cite></blockquote>
                      <form className="wb-assertion-form" onSubmit={acceptAssertion}>
                        <label className="wb-field">
                          <span>What term are you recording?</span>
                          <input value={predicate} onChange={(event) => setPredicate(event.target.value)} placeholder="payment_rate" maxLength={120} required />
                        </label>
                        <label className="wb-field">
                          <span>Your interpretation</span>
                          <input value={assertionValue} onChange={(event) => setAssertionValue(event.target.value)} placeholder="The agreed rate is USD 150 per hour" maxLength={1000} required />
                        </label>
                        <div className="wb-date-row">
                          <label className="wb-field"><span>Valid from <small>optional</small></span><input type="date" value={validFrom} onChange={(event) => setValidFrom(event.target.value)} /></label>
                          <label className="wb-field"><span>Valid until <small>exclusive; optional</small></span><input type="date" value={validUntil} onChange={(event) => setValidUntil(event.target.value)} /></label>
                        </div>
                        <p className="wb-fineprint">The start date is included; the end date is excluded. Choose the next date to include the final day.</p>
                        {supersessionOptions.length > 0 && <>
                          <label className="wb-field wb-supersede-field">
                            <span>Explicitly supersedes <small>optional · owner decision</small></span>
                            <select value={supersedesAssertionID} onChange={(event) => setSupersedesAssertionID(event.target.value)}>
                              <option value="">No supersession · any overlap remains a conflict</option>
                              {supersessionOptions.map((assertion) => <option key={assertion.id} value={assertion.id}>
                                {`v${assertion.version} · ${assertion.value} · ${sourceForAssertion(assertion.source_id)?.filename ?? assertion.source_id}`}
                              </option>)}
                            </select>
                          </label>
                          <p className="wb-conflict-guidance">A newer assertion does not replace an earlier one by itself. Choose a specific prior assertion only when this record explicitly supersedes it.</p>
                        </>}
                        <p className="wb-truth-boundary">Accepting records your judgment and its source. It does not prove the source or interpretation is objectively true.</p>
                        <button className="wb-button primary" type="submit" disabled={busy}>Accept and record</button>
                      </form>
                    </>
                  ) : (
                    <div className="wb-empty">Save a passage first. BHG will bind your assertion to that exact source span.</div>
                  )}
                </section>
              </div>
            </section>}

            {activePanel === "models" && <section className="wb-permission-grid" aria-label="Model and device permissions">
              <section className="wb-card wb-model-card">
                <div className="wb-card-heading">
                  <div><span className="wb-overline">LOCAL LEARNING · PROPOSALS ONLY</span><h2>Onboard models</h2></div>
                  <span className="wb-source-status">LOOPBACK ONLY</span>
                </div>
                <p className="wb-permission-copy">Checking reads installed model metadata from the local Ollama service. It sends no prompt. Analysis can receive only the selected source, after a source and model specific grant.</p>
                {!sensitiveAuthorizationAvailable && <p className="wb-alert error" role="status">{overview?.security_boundary.disclosure ?? "Sensitive owner actions are unavailable in this runtime."}</p>}
                <button className="wb-button secondary" type="button" onClick={scanModels} disabled={busy || modelEvaluationRunning || modelEvaluationBusy}>Check onboard models</button>
                {modelCatalog && <p className="wb-fineprint">{modelCatalog.available ? `${modelCatalog.models.length} eligible local model(s)` : "Local runtime unavailable"} · scanned {prettyTime(modelCatalog.scanned_at)} · no hosted models shown</p>}
                        {modelCatalog?.models.length ? (
                  <label className="wb-field wb-model-picker">
                    <span>Choose a local model</span>
                    <select value={selectedModelKey} disabled={busy || modelEvaluationRunning || modelEvaluationBusy} onChange={(event) => { setSelectedModelKey(event.target.value); setModelConsentChecked(false); setProposalBatch(null); setProposalRunState({ status: "idle" }); }}>
                      {modelCatalog.models.map((model) => <option key={`${model.name}|${model.digest}`} value={`${model.name}|${model.digest}`}>{model.name} · {(model.size_bytes / (1024 ** 3)).toFixed(1)} GiB{model.parameter_size ? ` · ${model.parameter_size}` : ""}{model.quantization ? ` · ${model.quantization}` : ""}</option>)}
                    </select>
                  </label>
                ) : modelCatalog ? <div className="wb-empty compact">No installed local model is available to BHG.</div> : null}
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading read-only model preflight…</p>}><ModelEvaluationPreflightPanel model={selectedModel ? { name: selectedModel.name, digest: selectedModel.digest } : null} /></Suspense>
                {selectedSource && selectedModel && (
                  <div className="wb-model-consent">
                    <div className="wb-source-meta-line"><span>Source <strong>{selectedSource.filename}</strong></span><span>{selectedSource.byte_length.toLocaleString()} bytes</span></div>
                    <p className="wb-digest">SHA-256 · {selectedSource.sha256}</p>
                    <p className="wb-digest">Model · {selectedModel.name}<br />Digest · {selectedModel.digest}</p>
                    <p className="wb-permission-copy"><b>Purpose:</b> propose source-grounded terms only. <b>Recipient:</b> local Ollama at 127.0.0.1:11434. The source text stays on this computer; BHG does not send events or other sources with it.</p>
                    {selectedSource.byte_length > maxLocalAnalysisBytes && <p className="wb-analysis-limit" role="note">Local analysis is limited to 6 KiB per source. This source is larger; shorten or split a copy before granting analysis.</p>}
                    {selectedModelGrant ? (
                      <div className="wb-grant-actions"><span className="wb-grant-state">GRANTED FOR THIS SESSION</span><button className="wb-button primary" type="button" onClick={analyzeSelectedSource} disabled={!sensitiveAuthorizationAvailable || busy || modelEvaluationRunning || selectedSource.byte_length > maxLocalAnalysisBytes}>Analyze selected source</button>{proposalRunActive && <button className="wb-button secondary wb-analysis-cancel" type="button" onClick={cancelProposalAnalysis} disabled={proposalRunState.status === "cancelling"}>{proposalRunState.status === "cancelling" ? "Stopping…" : "Cancel analysis"}</button>}</div>
                    ) : (
                      <>
                        <label className="wb-consent-check"><input type="checkbox" checked={modelConsentChecked} onChange={(event) => setModelConsentChecked(event.target.checked)} /><span>I grant this local model permission to analyze this exact source for proposal-only extraction during this session.</span></label>
                        <button className="wb-button secondary" type="button" onClick={grantSelectedModel} disabled={!sensitiveAuthorizationAvailable || busy || modelEvaluationRunning || !modelConsentChecked || selectedSource.byte_length > maxLocalAnalysisBytes}>Grant this source to this model</button>
                      </>
                    )}
                    {proposalRunActive && (
                      <div className="wb-analysis-progress" role="status" aria-live="polite">
                        <div className="wb-analysis-progress-heading"><strong>{proposalRunState.status === "cancelling" ? "Stopping the local request" : "Analyzing this source locally"}</strong><span>{proposalElapsedSeconds}s elapsed</span></div>
                        <div className="wb-analysis-progress-track" role="progressbar" aria-label="Local model analysis" aria-valuetext="Waiting for the local model; progress is indeterminate"><span /></div>
                        <p>Only this source is sent to Ollama. A cold model can take up to 90 seconds to start; the full request is capped at 2 minutes. Cancel here or close this workspace to stop.</p>
                      </div>
                    )}
                    {proposalRunState.status === "failed" && (
                      <div className="wb-analysis-result error" role="alert"><strong>{proposalFailureTitle(proposalRunState.code)}</strong><span>{proposalRunState.message}</span></div>
                    )}
                    {proposalRunState.status === "cancelled" && <p className="wb-analysis-result" role="status">Analysis cancelled. The request ended and no proposal was saved.</p>}
                  </div>
                )}
                {proposalBatch && proposalBatch.model_name === selectedModel?.name && (
                  <div className="wb-proposal-list" aria-live="polite">
                    <h3>Untrusted proposals · {proposalBatch.candidates.length}</h3>
                    {proposalBatch.candidates.length === 0 ? <p className="wb-fineprint">No source-grounded candidates were returned.{proposalBatch.rejected ? ` ${proposalBatch.rejected} unsupported or ambiguous candidate(s) were rejected.` : ""}</p> : proposalBatch.candidates.map((proposal, index) => (
                      <article className="wb-proposal" key={`${proposal.start_byte}-${index}`}>
                        <span className="wb-proposal-tag">{proposal.predicate} · untrusted</span><strong>{proposal.value}</strong>
                        <blockquote>“{proposal.quote}”<cite>Bytes {proposal.start_byte}–{proposal.end_byte}</cite></blockquote>
                        <p className={`wb-proposal-check ${proposal.value_check_status}`} role="note">
                          {proposal.value_check_status === "markers_missing"
                            ? "A numeric, date, currency, or term marker in this value is missing from the quote. The model value will not be copied into the owner form."
                            : proposal.value_check_status === "markers_disavowed"
                              ? "Nearby source text contains a negation, withdrawal, or prior-value cue. The model value will not be copied into the owner form; review the full passage."
                              : proposal.value_check_status === "markers_unverified"
                                ? "The source span for this check could not be verified. The model value will not be copied into the owner form."
                            : proposal.value_check_status === "markers_match"
                              ? "Checkable value markers appear in the quote. This does not verify meaning, units, negation, or omitted details."
                              : proposal.value_check_status === "no_checkable_markers"
                                ? "No checkable amount, date, currency, or term markers were found. Owner review is still required."
                                : "This response has no usable value-marker check. The model value will not be copied into the owner form."}
                        </p>
                        <button className="wb-button secondary" type="button" onClick={() => reviewProposal(proposal)} disabled={busy}>{proposalNeedsManualValue(proposal) ? "Review and enter value manually" : "Review as owner draft"}</button>
                      </article>
                    ))}
                    {proposalBatch.rejected > 0 && <p className="wb-fineprint">{proposalBatch.rejected} candidate(s) were rejected because their quotes were unsupported, ambiguous, or malformed.</p>}
                  </div>
                )}
                <section className="wb-model-evaluation" aria-labelledby="wb-model-evaluation-title">
                  <div className="wb-model-evaluation-heading"><div><span className="wb-overline">SYNTHETIC MODEL CHECK</span><h3 id="wb-model-evaluation-title">Measure a local candidate</h3></div><span className="wb-evaluation-status">{modelEvaluationPolicy?.qualification_status ?? "CHECKING"}</span></div>
                  <p className="wb-permission-copy">Runs only the fixed synthetic corpus against the exact installed model digest. It never reads selected files, grants source access, creates assertions, or contacts a provider. Cold checks unload the model from Ollama memory; installed model files stay untouched.</p>
                  {modelEvaluationPolicy ? (
                    <div className="wb-evaluation-policy">
                      <div><strong>{modelEvaluationPolicy.dataset.total_cases} synthetic cases</strong><span>{modelEvaluationPolicy.dataset.positive_cases} positive · {modelEvaluationPolicy.dataset.abstention_cases} abstention · {modelEvaluationPolicy.dataset.adversarial_cases} adversarial · {modelEvaluationPolicy.dataset.competing_value_cases} competing-value</span></div>
                      <p>To qualify a recommendation still requires independent oracle review, {modelEvaluationPolicy.full_suite_repetitions_required} full-suite repetitions, {modelEvaluationPolicy.cold_warm_pairs_required} measured cold/warm pairs, and GPU/RAM resource sampling. Every result from this screen remains exploratory.</p>
                      <details><summary>Inspect corpus identity</summary><code>{modelEvaluationPolicy.dataset.version} · SHA-256 {modelEvaluationPolicy.dataset.sha256}</code><small>Policy {modelEvaluationPolicy.acceptance_policy}</small></details>
                      <details className="wb-model-review-details"><summary>OWNER REVIEW OPEN · inspect the 52-case oracle packet</summary>
                        <p>Review every source, expected fact or abstention, and exact quote. The corpus is not adopted; do not qualify a model until you accept the exact digest or request a revised corpus.</p>
                        <code>docs/evidence/model-evaluation/V3-ORACLE-REVIEW-PACKET.md</code>
                        <code>Corpus SHA-256 {modelEvaluationPolicy.dataset.sha256}</code>
                        <small>Focus: supersession/effective dates, units, year-only dates, and completeness. Earlier exploratory reports predate the current scorer.</small>
                      </details>
                    </div>
                  ) : <p className="wb-fineprint" role="status">Loading the fixed synthetic corpus and acceptance policy…</p>}
                  <div className="wb-evaluation-controls">
                    <label className="wb-field"><span>Full-suite runs</span><select value={modelEvaluationIterations} disabled={modelEvaluationRunning || modelEvaluationBusy} onChange={(event) => setModelEvaluationIterations(Number(event.target.value))}><option value={1}>1 run · exploratory</option><option value={2}>2 runs · exploratory</option><option value={3}>3 runs · still exploratory</option></select></label>
                    <label className="wb-field"><span>Cold/warm pairs</span><select value={modelEvaluationColdCycles} disabled={modelEvaluationRunning || modelEvaluationBusy} onChange={(event) => setModelEvaluationColdCycles(Number(event.target.value))}><option value={1}>1 pair · exploratory</option><option value={2}>2 pairs · exploratory</option><option value={3}>3 pairs · still exploratory</option></select></label>
                    <label className="wb-resource-opt-in">
                      <input type="checkbox" checked={modelEvaluationSampleResources} disabled={modelEvaluationRunning || modelEvaluationBusy} onChange={(event) => setModelEvaluationSampleResources(event.target.checked)} />
                      <span><strong>Sample local GPU and memory</strong><small>Optional. Reads NVIDIA GPU stats and, on Windows, aggregate Ollama/llama-server memory and total RAM. These readings are not model-attributed and stay in this local report.</small></span>
                    </label>
                    {modelEvaluationRunning ? (
                      <button className="wb-button secondary" type="button" onClick={() => void cancelModelEvaluation()} disabled={modelEvaluationCancelRequested || modelEvaluationBusy}>{modelEvaluationCancelRequested ? "Stopping evaluation…" : "Cancel evaluation"}</button>
                    ) : (
                      <button className="wb-button primary" type="button" onClick={() => void startModelEvaluation()} disabled={!selectedModel || !modelEvaluationPolicy || modelEvaluationBusy || proposalRunActive}>{modelEvaluationBusy ? "Starting…" : selectedModel ? "Run synthetic evaluation" : "Choose a local model first"}</button>
                    )}
                  </div>
                  {modelEvaluationRunning && <div className="wb-evaluation-progress" role="status" aria-live="polite">
                    <div><strong>{modelEvaluationCancelRequested ? "Stopping local evaluation" : `Running ${modelEvaluationJob.model.name}`}</strong><span>{modelEvaluationJob.progress.step} / {modelEvaluationJob.progress.total}</span></div>
                    <progress max={Math.max(1, modelEvaluationJob.progress.total)} value={modelEvaluationJob.progress.step} aria-label="Synthetic model evaluation progress" />
                    <small>{modelEvaluationJob.progress.case_id ? `Current case: ${modelEvaluationJob.progress.case_id}` : "Preparing the fixed synthetic run…"} · results remain in this core session until downloaded.</small>
                  </div>}
                  {modelEvaluationError && <p className="wb-analysis-result error" role="alert">{modelEvaluationError}</p>}
                  {modelEvaluationJob?.evaluation && <div className="wb-evaluation-result" role="status">
                    <div className="wb-model-evaluation-heading"><strong>{modelEvaluationJob.status === "cancelled" ? "Partial run cancelled" : modelEvaluationJob.status === "failed" ? "Run ended with an error" : "Exploratory run complete"}</strong><span>{modelEvaluationJob.qualification_status}</span></div>
                    <div className="wb-evaluation-metrics"><span><strong>{modelEvaluationJob.evaluation.summary.matched_facts}/{modelEvaluationJob.evaluation.summary.expected_facts}</strong><small>expected facts matched</small></span><span><strong>{modelEvaluationJob.evaluation.summary.failed}</strong><small>failed samples</small></span><span><strong>{modelEvaluationJob.evaluation.summary.errors}</strong><small>runtime or residency errors</small></span><span><strong>{modelEvaluationJob.evaluation.summary.unexpected_candidates}</strong><small>unexpected candidates</small></span></div>
                    <p>{modelEvaluationJob.resource_sampling} Runtime {modelEvaluationJob.runtime} version {modelEvaluationJob.runtime_version}; source revision {modelEvaluationJob.build.source_revision ?? "unavailable"} (dirty {modelEvaluationJob.build.source_dirty ?? "unknown"}); binary SHA-256 {modelEvaluationJob.build.binary_sha256 ?? "unavailable"}.</p>
                    {modelEvaluationJob.resource_sampling_requested && <details className="wb-resource-report">
                      <summary>{modelEvaluationJob.resources ? `Local hardware sample · ${modelEvaluationJob.resources.samples} samples` : "Local hardware sample requested"}</summary>
                      {modelEvaluationJob.resources ? <>
                        <p>Probe availability describes whether a supported local command returned data; an unavailable probe is not a zero reading or a qualification pass.</p>
                        <div className="wb-resource-grid">
                          <article><strong>NVIDIA GPU</strong><small>{modelEvaluationJob.resources.gpu_probe_available ? `${modelEvaluationJob.resources.gpu_name ?? "GPU"} · ${modelEvaluationJob.resources.gpu_memory_used_before_mib ?? 0}/${modelEvaluationJob.resources.gpu_memory_total_mib ?? 0} MiB at start · ${modelEvaluationJob.resources.gpu_memory_used_sampled_peak_mib ?? 0} MiB sampled peak · ${modelEvaluationJob.resources.gpu_utilization_sampled_peak_percent ?? 0}% peak utilization` : "Probe unavailable; no compatible nvidia-smi reading was collected."}</small></article>
                          <article><strong>Windows runtime memory</strong><small>{modelEvaluationJob.resources.windows_memory_probe_available ? `System RAM ${formatResourceSize(modelEvaluationJob.resources.system_ram_total_bytes, 1024 ** 3, "GiB")} · Ollama working set ${formatResourceSize(modelEvaluationJob.resources.ollama_working_set_before_bytes, 1024 ** 2, "MiB")} → ${formatResourceSize(modelEvaluationJob.resources.ollama_working_set_sampled_peak_bytes, 1024 ** 2, "MiB")} · model runner ${formatResourceSize(modelEvaluationJob.resources.model_runner_working_set_before_bytes, 1024 ** 2, "MiB")} → ${formatResourceSize(modelEvaluationJob.resources.model_runner_working_set_sampled_peak_bytes, 1024 ** 2, "MiB")}` : "Probe unavailable; Windows process working sets and total RAM were not collected."}</small></article>
                          {modelEvaluationJob.resources.windows_memory_probe_available && <article><strong>Process scope</strong><small>{modelEvaluationJob.resources.runtime_memory_probe_scope ?? "Aggregate host process totals, not attributed to a model."} {modelEvaluationJob.resources.model_runner_process_names?.length ? `Processes: ${modelEvaluationJob.resources.model_runner_process_names.join(", ")}.` : "No llama-server process name was reported."}</small></article>}
                        </div>
                      </> : <p>Sampling was requested, but this report has no resource metrics.</p>}
                    </details>}
                    {modelEvaluationJob.error_code && <p className="wb-analysis-result error" role="alert">Run status: {modelEvaluationJob.error_code.replaceAll("_", " ")}.</p>}
                    {modelEvaluationFailedCases.length > 0 && <details className="wb-evaluation-failures">
                      <summary>Review failed samples ({modelEvaluationFailedCases.length})</summary>
                      <div className="wb-evaluation-case-list">
                        {modelEvaluationFailedCases.map((testCase, index) => <details className="wb-evaluation-case" key={`${testCase.case_id}-${testCase.phase}-${testCase.iteration}-${index}`}>
                          <summary><strong>{testCase.case_id}</strong><span>{testCase.phase.replaceAll("_", " ")} · {testCase.elapsed_milliseconds} ms</span></summary>
                          <div className="wb-evaluation-case-detail">
                            <p>{testCase.category}{testCase.dimensions?.length ? ` · ${testCase.dimensions.join(", ")}` : ""} · {testCase.status}{testCase.error_code ? ` · ${testCase.error_code.replaceAll("_", " ")}` : ""}</p>
                            <p><strong>Expected:</strong> {testCase.expected_fact_ids.length > 0 ? testCase.expected_fact_ids.join(", ") : "abstention"}</p>
                            <p><strong>Matched:</strong> {testCase.matched_fact_ids.length > 0 ? testCase.matched_fact_ids.join(", ") : "none"}{testCase.missing_fact_ids.length > 0 ? ` · Missing: ${testCase.missing_fact_ids.join(", ")}` : ""}</p>
                            <p><strong>Checks:</strong> {testCase.unexpected_outputs} unexpected · {testCase.value_marker_mismatches} value-marker mismatches · {testCase.invalid_source_proofs} invalid source proofs · {testCase.rejected_by_validator} rejected · {testCase.trusted_outputs} trusted outputs</p>
                            {(testCase.residency_error_code || testCase.residency_before !== "unverified" || testCase.residency_after !== "unverified") && <p><strong>Residency:</strong> {testCase.residency_before} before · {testCase.residency_after} after{testCase.residency_error_code ? ` · ${testCase.residency_error_code.replaceAll("_", " ")}` : ""}</p>}
                            {testCase.candidates.length > 0 ? <div className="wb-evaluation-candidate-list"><strong>Untrusted model candidates</strong>{testCase.candidates.map((candidate, candidateIndex) => <article className={candidate.unexpected ? "unexpected" : ""} key={`${candidate.proposal.predicate}-${candidateIndex}`}>
                              <p><strong>{candidate.proposal.predicate || "Unlabeled candidate"}</strong>: {candidate.proposal.value || "No value returned"}</p>
                              <blockquote>{candidate.proposal.quote || "No source quote returned."}</blockquote>
                              <small>{candidate.unexpected ? "Unexpected candidate" : `Matched ${candidate.matched_facts.join(", ") || "no expected fact"}`} · {candidate.source_valid ? "source quote valid" : "source quote invalid"} · {candidate.proposal.value_check_status.replaceAll("_", " ") || "value markers unchecked"}</small>
                            </article>)}</div> : <p>No candidate was returned for this case.</p>}
                          </div>
                        </details>)}
                      </div>
                    </details>}
                    <button className="wb-button secondary" type="button" onClick={() => downloadModelEvaluation(modelEvaluationJob)}>Download this report as JSON</button>
                  </div>}
                  <p className="wb-fineprint">This report is process-memory-only until you download it. It cannot qualify imported-source inference, accept a proposal, or authorize an action.</p>
                  {modelEvaluationJobs.filter((job) => job.id !== modelEvaluationJob?.id).length > 0 && <details className="wb-evaluation-history">
                    <summary>Recent session reports ({modelEvaluationJobs.filter((job) => job.id !== modelEvaluationJob?.id).length})</summary>
                    <div>{modelEvaluationJobs.filter((job) => job.id !== modelEvaluationJob?.id).map((job) => <article key={job.id}>
                      <span><strong>{job.model.name}</strong><small>{prettyTime(job.updated_at)} · {job.status.replaceAll("_", " ")} · {job.qualification_status}</small></span>
                      {job.evaluation && <button className="wb-button text-button" type="button" onClick={() => downloadModelEvaluation(job)}>Download JSON</button>}
                    </article>)}</div>
                  </details>}
                </section>
                {overview.model_grants.length > 0 && <div className="wb-grant-history"><h3>Session grant history</h3>{overview.model_grants.map((grant) => (
                  <div className="wb-grant-row" key={grant.id}><span><strong>{grant.model_name}</strong><small>{sourceForAssertion(grant.source_id)?.filename ?? grant.source_id} · {grant.status} · {grant.purpose}</small></span>{grant.status === "granted" && <button className="wb-button text-button" type="button" disabled={busy} onClick={() => revokeModelGrant(grant.id)}>Revoke</button>}</div>
                ))}</div>}
              </section>

              <section className="wb-card wb-device-card">
                <div className="wb-card-heading"><div><span className="wb-overline">CAPABILITY GATES</span><h2>Device and service access</h2></div><span className="wb-synthetic-label">WEB SHELL LIMITS</span></div>
                <p className="wb-permission-copy">BHG consent, operating-system permission, and service/account authorization are separate gates. This localhost web app cannot grant native device or account access.</p>
                <div className="wb-capability-list">
                  <div><span className="wb-capability-dot available" /><span><strong>Selected file</strong><small>Available through the browser/OS file picker; only the file you choose is read.</small></span><em>AVAILABLE</em></div>
                  <div><span className="wb-capability-dot" /><span><strong>Camera, microphone, location, contacts, calendar, full clipboard or email</strong><small>Native access is unavailable in this web shell. No hidden probing or fallback is used.</small></span><em>UNAVAILABLE</em></div>
                  <div><span className={paypalScopeStatus?.invoice_read && paypalScopeStatus.invoice_manage ? "wb-capability-dot available" : "wb-capability-dot"} /><span><strong>PayPal Sandbox app scopes</strong><small>{paypalScopeStatus ? `Last recorded ${prettyTime(paypalScopeStatus.checked_at)} · invoice read ${paypalScopeStatus.invoice_read ? "present" : "missing"} · invoice manage (readwrite) ${paypalScopeStatus.invoice_manage ? "present" : "missing"}. PayPal documents readwrite for create, update, delete, send, and payment recording; BHG currently routes only gated draft creation. Merchant-account authority is not verified.` : !paypalScopeLoaded ? "Loading the saved local scope receipt…" : paypalScopeConfigured ? "Sandbox credentials are configured, but no scope receipt is recorded for this app yet." : "Sandbox credentials are not configured. Use the explicit check in the invoice preview panel after setup."}</small></span><em>{paypalScopeStatus ? paypalScopeStatus.invoice_read && paypalScopeStatus.invoice_manage ? "APP SCOPES PRESENT" : "APP SCOPE GAP" : !paypalScopeLoaded ? "CHECKING" : paypalScopeConfigured ? "NOT CHECKED" : "NOT CONFIGURED"}</em></div>
                  <div><span className="wb-capability-dot" /><span><strong>Connected merchant permission</strong><small>The current Sandbox check proves app scopes only. Connected merchant identity and account-level authorization have not been qualified, so invoice operations remain blocked.</small></span><em>GATE CLOSED</em></div>
                  <div><span className="wb-capability-dot" /><span><strong>Other external services</strong><small>No other service connector is active. A PayPal Sandbox check sends only the configured app credentials to the Sandbox OAuth endpoint after you request it; it sends no invoice data.</small></span><em>ON DEMAND</em></div>
                </div>
              </section>
            </section>}

            {activePanel === "evidence" && <section className="wb-card wb-lineage-card">
              <div className="wb-card-heading">
                <div><span className="wb-overline">04 · LINEAGE</span><h2>Assertions and history</h2></div>
                <span className="wb-count">{overview.evidence.assertions.length.toString().padStart(2, "0")}</span>
              </div>
              {reviewHoldNotice && <p className="wb-alert success" role="status">{reviewHoldNotice}</p>}
              {reviewHoldError && <p className="wb-alert error" role="alert">{reviewHoldError}</p>}
              {assertionRetractionNotice && <p className="wb-alert success" role="status">{assertionRetractionNotice}</p>}
              {assertionRetractionError && <p className="wb-alert error" role="alert">{assertionRetractionError}</p>}
              <section className="wb-assertion-history" aria-label="Reconstruct accepted assertion history">
                <div className="wb-assertion-history-heading">
                  <div><span className="wb-overline">TWO-AXIS HISTORY</span><h3>What was accepted, and when did BHG know it?</h3></div>
                  <span className="wb-count">READ ONLY</span>
                </div>
                <p>Choose an accepted assertion to set the project, agreement, and predicate. Then select the date it should apply to and the local time cutoff for what BHG had recorded by then.</p>
                <form className="wb-assertion-history-form" onSubmit={(event) => void queryAssertionHistory(event)} onChange={() => { setAssertionHistoryResult(null); clearAssertionResolutionDraft(); }}>
                  <label>Assertion scope and predicate
                    <select required value={assertionHistoryTarget?.id ?? ""} onChange={(event) => setAssertionHistoryTargetID(event.currentTarget.value)} disabled={overview.evidence.assertions.length === 0 || assertionHistoryBusy}>
                      {overview.evidence.assertions.length === 0 && <option value="">No accepted assertions yet</option>}
                      {overview.evidence.assertions.map((assertion) => <option key={assertion.id} value={assertion.id}>
                        {assertion.predicate} · {assertion.project_id || "owner context"} / {assertion.agreement_id || "no agreement"} · v{assertion.version} · {prettyTime(assertion.recorded_at)}
                      </option>)}
                    </select>
                  </label>
                  <div className="wb-date-row">
                    <label>Agreement date
                      <input type="date" required value={assertionHistoryValidDate} onChange={(event) => setAssertionHistoryValidDate(event.currentTarget.value)} disabled={assertionHistoryBusy} />
                    </label>
                    <label>As known at (your local time)
                      <input type="datetime-local" step={1} required value={assertionHistoryAsKnownAt} onChange={(event) => setAssertionHistoryAsKnownAt(event.currentTarget.value)} disabled={assertionHistoryBusy} />
                    </label>
                  </div>
                  <button className="wb-button secondary" type="submit" disabled={!assertionHistoryTarget || assertionHistoryBusy}>{assertionHistoryBusy ? "Reconstructing…" : "Reconstruct history"}</button>
                </form>
                {assertionHistoryError && <p className="wb-alert error" role="alert">{assertionHistoryError}</p>}
                {assertionHistoryResult && <div className="wb-assertion-history-result" role="status" aria-live="polite">
                  <div className="wb-assertion-history-result-heading">
                    <strong>{assertionHistoryResult.outcome === "conflicting_values" ? "CONFLICT · NO WINNER" : assertionHistoryResult.outcome === "single_value" ? "ONE VALUE · RECORD ONLY" : "UNKNOWN"}</strong>
                    <span>{assertionHistoryResult.valid_date} · known by {prettyExactTime(assertionHistoryResult.as_known_at)}</span>
                  </div>
                  <small>Project {assertionHistoryResult.project_id || "owner context"} · agreement {assertionHistoryResult.agreement_id || "none"} · {assertionHistoryResult.predicate}</small>
                  <small>{assertionHistoryResult.distinct_value_count} distinct literal value{assertionHistoryResult.distinct_value_count === 1 ? "" : "s"} across {assertionHistoryResult.assertions.length} current accepted claim{assertionHistoryResult.assertions.length === 1 ? "" : "s"}.</small>
                  {(assertionHistoryResult.outcome === "conflicting_values" || assertionHistoryResult.resolution_state === "stale") && <div className={`wb-resolution-state ${assertionHistoryResult.resolution_state}`}>
                    <strong>{assertionHistoryResult.resolution_state === "owner_selected" ? "OWNER CHOICE RECORDED · CONFLICT REMAINS" : assertionHistoryResult.resolution_state === "withdrawn" ? "OWNER CHOICE WITHDRAWN · CONFLICT REMAINS" : assertionHistoryResult.resolution_state === "stale" ? "PRIOR CHOICE STALE · REVIEW CURRENT CLAIMS" : "OWNER REVIEW · NO CHOICE RECORDED"}</strong>
                    {assertionHistoryResult.resolution && <small>Resolution event {assertionHistoryResult.resolution.id} · v{assertionHistoryResult.resolution.version} · recorded {prettyTime(assertionHistoryResult.resolution.recorded_at)}</small>}
                  </div>}
                  {assertionHistoryResult.resolution_state === "stale" && <p>A prior choice is retained in this session's history but no longer matches the current claim set. It is not applied to this view or to invoice operations.</p>}
                  {assertionHistoryResult.outcome === "conflicting_values" && assertionHistoryResult.resolution_candidates.length > maxAssertionResolutionClaims && <p className="wb-alert warning" role="note">This review contains {assertionHistoryResult.resolution_candidates.length} conflicting claims; the session can bind at most {maxAssertionResolutionClaims} in one owner-choice event. No choice controls are available for this oversized set.</p>}
                  {assertionHistoryResult.outcome === "unknown"
                    ? <p>No accepted assertion is current for this scope, effective date, and recorded-time cutoff. BHG does not infer a value from missing evidence.</p>
                    : assertionHistoryResult.outcome === "conflicting_values"
                      ? <p>Different current values remain. BHG selects no winner by recency or rank. An owner choice records a session review decision for this date only; it does not establish truth or authority, and the conflict stays blocked for operations.</p>
                      : <p>The current accepted claims contain one literal value. This describes BHG’s session record only; it does not establish truth, source authority, or permission to act.</p>}
                  {assertionHistoryResult.assertions.length === 0
                    ? null
                    : <div className="wb-assertion-history-claims">{assertionHistoryResult.assertions.map((assertion) => {
                      const source = sourceForAssertion(assertion.source_id);
                      const span = spanForAssertion(assertion.evidence_span_id);
                      return <article key={assertion.id}>
                        <div><strong>{assertion.value}</strong><span>v{assertion.version} · recorded {prettyTime(assertion.recorded_at)}</span></div>
                        <small>{source?.filename ?? assertion.source_id} · valid [{assertion.valid_from || "open start"}, {assertion.valid_until || "open end"})</small>
                        {span && <blockquote>{span.quote}</blockquote>}
                        {assertionHistoryResult.outcome === "conflicting_values" && assertionHistoryResult.resolution_candidates.length <= maxAssertionResolutionClaims && <div className="wb-resolution-claim-actions">
                          {assertionHistoryResult.resolution_state === "owner_selected" && assertionHistoryResult.resolution?.selected_assertion_id === assertion.id
                            ? <span className="wb-resolution-selected">OWNER CHOICE FOR THIS DATE</span>
                            : <button className="wb-button text-button" type="button" disabled={assertionResolutionBusy} onClick={() => startAssertionResolution("selected", assertion.id)}>Select this value for {assertionHistoryResult.valid_date}</button>}
                        </div>}
                      </article>;
                    })}</div>}
                  {assertionHistoryResult.outcome === "conflicting_values" && assertionHistoryResult.resolution_candidates.length <= maxAssertionResolutionClaims && <div className="wb-resolution-actions">
                    {assertionHistoryResult.resolution_state === "owner_selected" && <button className="wb-button text-button" type="button" disabled={assertionResolutionBusy} onClick={() => startAssertionResolution("withdrawn")}>Withdraw this date’s owner choice</button>}
                    {assertionResolutionDraft && <div className="wb-resolution-confirmation">
                      <strong>{assertionResolutionDraft.action === "selected" ? "Confirm date-specific owner choice" : "Confirm withdrawal"}</strong>
                      <p>{assertionResolutionDraft.action === "selected"
                        ? `Record the reviewed value “${assertionHistoryResult.assertions.find((assertion) => assertion.id === assertionResolutionDraft.assertionID)?.value ?? "selected claim"}” for ${assertionHistoryResult.valid_date}.`
                        : `Withdraw the current owner choice for ${assertionHistoryResult.valid_date}.`}</p>
                      <label className="wb-consent-check"><input type="checkbox" checked={assertionResolutionConfirmed} disabled={assertionResolutionBusy} onChange={(event) => setAssertionResolutionConfirmed(event.currentTarget.checked)} /><span>I reviewed every conflicting claim and confirm this session-only choice for this exact date. I understand all claims remain and invoice operations stay blocked.</span></label>
                      <div className="wb-resolution-confirmation-actions">
                        <button className="wb-button primary" type="button" disabled={!assertionResolutionConfirmed || assertionResolutionBusy} onClick={() => void recordAssertionResolution()}>{assertionResolutionBusy ? "Recording…" : assertionResolutionDraft.action === "selected" ? "Record owner choice" : "Record withdrawal"}</button>
                        <button className="wb-button secondary" type="button" disabled={assertionResolutionBusy} onClick={clearAssertionResolutionDraft}>Cancel</button>
                      </div>
                    </div>}
                  </div>}
                  {assertionResolutionError && <p className="wb-alert error" role="alert">{assertionResolutionError}</p>}
                  {assertionResolutionNotice && <p className="wb-alert success" role="status">{assertionResolutionNotice}</p>}
                  {assertionHistoryResult.resolution_history.length > 0 && <details className="wb-resolution-history">
                    <summary>Owner-choice history ({assertionHistoryResult.resolution_history.length} {assertionHistoryResult.resolution_history.length === 1 ? "event" : "events"})</summary>
                    <ol>{assertionHistoryResult.resolution_history.map((event) => {
                      const selectedClaim = event.claims.find((claim) => claim.assertion_id === event.selected_assertion_id);
                      return <li key={event.id}>
                        <strong>{event.action === "selected" ? `v${event.version} · selected claim ${selectedClaim?.assertion_id ?? event.selected_assertion_id} (assertion v${selectedClaim?.assertion_version ?? "?"})` : `v${event.version} · owner choice withdrawn`}</strong>
                        <small>{prettyTime(event.recorded_at)} · event {event.id} · {event.claims.length} bound claim{event.claims.length === 1 ? "" : "s"}{event.supersedes_event_id ? ` · supersedes ${event.supersedes_event_id}` : ""}</small>
                        {event.actor_proof
                          ? <small>Owner challenge verified {prettyTime(event.actor_proof.verified_at)} · credential fingerprint {event.actor_proof.credential_sha256.slice(0, 12)} · challenge {event.actor_proof.challenge_id.slice(0, 8)}</small>
                          : <small>Legacy event · no owner challenge metadata was recorded</small>}
                      </li>;
                    })}</ol>
                  </details>}
                  <p className="wb-assertion-history-limit">Each owner choice is linked to a one-use challenge and a redacted credential fingerprint. The session record cannot independently validate the authenticator or establish objective truth, agreement meaning, or legal authority; it clears when the core exits.</p>
                </div>}
              </section>
              {conflictStatusAvailable && evidenceConflicts.length > 0 && (
                <section className="wb-conflict-board" aria-label="Unresolved assertion conflicts">
                  <div className="wb-conflict-heading">
                    <div><span className="wb-overline">OWNER REVIEW REQUIRED</span><h3>{evidenceConflicts.length} overlapping {evidenceConflicts.length === 1 ? "conflict" : "conflicts"}</h3></div>
                    <span className="wb-conflict-state">INVOICE OPERATIONS STILL BLOCKED</span>
                  </div>
                  <p className="wb-conflict-guidance">A higher version does not automatically replace an earlier claim. Each conflict shows both accepted interpretations and their source passages. Use the date-specific history review to record an owner choice among current claims; the claims remain in history, and this choice does not clear invoice-operation gates.</p>
                  <div className="wb-conflict-list">
                    {evidenceConflicts.map((conflict, index) => (
                      <article className="wb-conflict-item" key={`${conflict.scope}:${conflict.predicate}:${conflict.overlap_from ?? "open"}:${index}`}>
                        <div className="wb-conflict-item-heading"><strong>{conflict.predicate}</strong><span>scope {conflict.scope}</span></div>
                        <p>{conflict.overlap_from || conflict.overlap_until ? `Overlapping validity: [${conflict.overlap_from || "open start"}, ${conflict.overlap_until || "open end"})` : "Both assertions have open-ended validity and overlap."}</p>
                        <div className="wb-conflict-pair">
                          {conflict.claims.map((claim) => {
                            const assertion = overview.evidence.assertions.find((candidate) => candidate.id === claim.assertion_id);
                            const source = sourceForAssertion(claim.source_id);
                            const span = assertion ? spanForAssertion(assertion.evidence_span_id) : undefined;
                            return <div className="wb-conflict-claim" key={claim.assertion_id}>
                              <div><span className="wb-conflict-state">VERSION {claim.version}</span><span>{source?.filename ?? claim.source_id}</span></div>
                              <strong>{claim.value}</strong>
                              {span && <blockquote>{span.quote}</blockquote>}
                              <small>Valid window [{claim.valid_from || "open start"}, {claim.valid_until || "open end"})</small>
                            </div>;
                          })}
                        </div>
                      </article>
                    ))}
                  </div>
                </section>
              )}
              {overview.evidence.assertions.length === 0 ? (
                <div className="wb-empty compact">Owner-accepted assertions will appear here with their source hashes and passage offsets.</div>
              ) : (
                <div className="wb-assertion-list">
                  {overview.evidence.assertions.map((assertion) => {
                    const span = spanForAssertion(assertion.evidence_span_id);
                    const source = sourceForAssertion(assertion.source_id);
                    const reviewHold = reviewHoldForAssertion(assertion.id, assertion.version);
                    const retraction = assertionRetractionFor(assertion.id, assertion.version);
                    return (
                      <article className="wb-assertion-item" key={assertion.id}>
                        <div className="wb-assertion-top"><span className="wb-pill">{assertion.predicate} · v{assertion.version}</span><span>{prettyTime(assertion.recorded_at)}</span></div>
                        <h3>{assertion.value}</h3>
                        <blockquote>{span?.quote ?? "Source passage unavailable"}</blockquote>
                        <div className="wb-assertion-foot">
                          <span>{source?.filename ?? assertion.source_id}</span>
                          <span>bytes {span?.start_byte ?? "?"}–{span?.end_byte ?? "?"}</span>
                          <span>{assertion.owner_validation.replaceAll("_", " ")}</span>
                          {assertion.project_id && <span>project {assertion.project_id}</span>}
                          {assertion.agreement_id && <span>agreement {assertion.agreement_id}</span>}
                          {assertion.supersedes_assertion_id && <span>explicitly supersedes v{overview.evidence.assertions.find((candidate) => candidate.id === assertion.supersedes_assertion_id)?.version ?? "?"}</span>}
                        </div>
                        {reviewHold?.status === "active" && <div className="wb-assertion-review-hold" role="status">
                          <strong>ON OWNER REVIEW HOLD</strong>
                          <p>Excluded from invoice previews since {prettyTime(reviewHold.held_at)}. This hold records your request after comparing changed snapshots; it does not establish that the assertion is false.</p>
                          <small>Compared digest · {reviewHold.comparison_sha256}</small>
                          <label className="wb-consent-check"><input type="checkbox" checked={reviewHoldReleaseConfirmedID === reviewHold.id} disabled={Boolean(reviewHoldBusyID)} onChange={(event) => setReviewHoldReleaseConfirmedID(event.target.checked ? reviewHold.id : "")} /><span>I reviewed the changed source and want to release this exact hold. Release does not verify meaning, truth, or source authenticity.</span></label>
                          <button className="wb-button secondary" type="button" onClick={() => void releaseAssertionReviewHold(reviewHold)} disabled={reviewHoldReleaseConfirmedID !== reviewHold.id || Boolean(reviewHoldBusyID)}>{reviewHoldBusyID === assertion.id ? "Releasing hold…" : "Release review hold"}</button>
                        </div>}
                        {reviewHold?.status === "released" && <p className="wb-review-hold-released">A prior owner review hold was released {reviewHold.released_at ? prettyTime(reviewHold.released_at) : "in this session"}.</p>}
                        {retraction ? <div className="wb-assertion-retracted" role="status">
                          <strong>RETRACTED FROM CURRENT USE</strong>
                          <p>Retracted {prettyTime(retraction.retracted_at)}. The original assertion and source passage remain available in this session history.</p>
                        </div> : <div className="wb-assertion-retract-action">
                          <label className="wb-consent-check"><input type="checkbox" checked={assertionRetractionConfirmedID === assertion.id} disabled={Boolean(assertionRetractionBusyID)} onChange={(event) => setAssertionRetractionConfirmedID(event.target.checked ? assertion.id : "")} /><span>I want this exact accepted claim removed from current BHG use. Its source and history will remain; this does not undo anything already shared.</span></label>
                          <button className="wb-button secondary text-button" type="button" onClick={() => void retractAcceptedAssertion(assertion)} disabled={assertionRetractionConfirmedID !== assertion.id || Boolean(assertionRetractionBusyID)}>{assertionRetractionBusyID === assertion.id ? "Retracting claim…" : "Retract from current use"}</button>
                        </div>}
                      </article>
                    );
                  })}
                </div>
              )}
              {overview.evidence.history.length > 0 && (
                <details className="wb-audit-details">
                  <summary>Session history hash chain · local integrity aid, not independent proof</summary>
                  <ol>
                    {overview.evidence.history.map((item) => <li key={item.sequence}><span>#{item.sequence} {item.kind}</span><code>{item.hash}</code></li>)}
                  </ol>
                </details>
              )}
            </section>}

            {activePanel === "paypal" && <section className="wb-card wb-invoice-section" aria-labelledby="invoice-preview-title">
              <div className="wb-card-heading">
                <div><span className="wb-overline">05 · PAYPAL SANDBOX</span><h2 id="invoice-preview-title">Prepare an invoice draft</h2></div>
                <span className="wb-synthetic-label">PREVIEW ONLY</span>
              </div>
              <p className="wb-invoice-intro">Build the exact draft request and link current source-backed assertions to each line. BHG checks source spans and dates, records your passage review, and checks literal amount/currency markers in the linked quotes; it cannot determine units, meaning, or whether the agreement authorizes the charge. Overlapping claims with different values stay blocked until you explicitly say which prior assertion is superseded. This step stays in this session and does not reserve an operation, contact PayPal, or make an approval available.</p>
              <section className={`wb-paypal-next-step ${paypalNextStep.status}`} aria-labelledby="paypal-next-step-title" aria-live="polite">
                <div className="wb-paypal-next-step-copy">
                  <div className="wb-paypal-next-step-heading"><span className="wb-overline">YOUR NEXT STEP</span><span className={`wb-paypal-next-step-state ${paypalNextStep.status}`}>{paypalNextStep.status.replace("_", " ")}</span></div>
                  <h3 id="paypal-next-step-title">{paypalNextStep.title}</h3>
                  <p>{paypalNextStep.detail}</p>
                </div>
                {paypalNextStep.targetID && <a className="wb-button secondary wb-paypal-next-step-link" href={`#${paypalNextStep.targetID}`} onClick={openReadinessTarget}>{paypalNextStep.actionLabel ?? "Review this step"}</a>}
              </section>
              <Suspense fallback={<p className="wb-fineprint" role="status">Loading the read-only PayPal permission assessment...</p>}>
                <PayPalPermissionAssessmentPanel />
              </Suspense>
              {healthStatus?.execution_ledger === "restore-quarantined" && <aside className="wb-alert error wb-quarantine-alert" role="alert" aria-labelledby="wb-quarantine-title">
                <strong id="wb-quarantine-title">Execution ledger is quarantined</strong>
                <p>BHG could not reconcile the ledger with its separate startup marker. Provider dispatch remains disabled, and this build has no restore or release action. Preserve the current ledger and marker while a reviewed recovery path is prepared. A local preview is not an approval or a provider action.</p>
              </aside>}
              {!conflictStatusAvailable && <p className="wb-alert error" role="alert">This core does not provide conflict status, so this draft preview is disabled until the core is updated or restarted.</p>}

              <details id="paypal-readiness" className="wb-gate-details">
                <summary>
                  <span className="wb-gate-summary-copy"><span className="wb-overline">EXECUTION READINESS</span><strong>{dispatchReadiness?.provider_writes_enabled ? "Provider draft creation enabled" : "Provider draft creation locked"}</strong></span>
                  <span className="wb-gate-summary-state">{dispatchReadiness ? `${qualifiedGateCount} of ${dispatchReadiness.gates.length} gates qualified` : dispatchReadinessError ? "Gate status unavailable" : "Checking gate status"}</span>
                  <span className="wb-gate-summary-state">Import frontier · fail closed</span>
                </summary>
                <div className="wb-gate-details-body">
                  <p>Each prerequisite is independent. The local BHG capability evaluator can verify explicit consent; the remaining trusted gate evaluators are not connected. App scopes and a local preview do not open PayPal access, and this screen cannot approve or dispatch an operation.</p>
                  {dispatchReadinessError ? (
                    <p className="wb-alert error" role="status">{dispatchReadinessError}</p>
                  ) : !dispatchReadiness ? (
                    <p className="wb-fineprint" role="status">Loading the execution-plane readiness snapshot…</p>
                  ) : (
                    <div className="wb-gate-list">
                      {dispatchReadiness.gates.map((gate) => (
                        <article className="wb-gate-item" key={gate.code}>
                          <div><strong>{gate.label}</strong><span className="wb-gate-item-state">{gate.status.replaceAll("_", " ")}</span></div>
                          <p>{gate.reason}</p>
                          {gate.next_action && <div className="wb-gate-next-action">
                            <p><strong>{gate.next_action_owner === "owner" ? "OWNER STEP" : "ENGINEERING"}</strong>{gate.next_action}</p>
                            {(gate.action_target_id === "paypal-identity-title" || gate.action_target_id === "paypal-scope-title" || gate.action_target_id === "paypal-qualification") && <a href={`#${gate.action_target_id}`} onClick={openReadinessTarget}>{gate.action_target_text ?? "Open PayPal setup"}</a>}
                          </div>}
                          {gate.evidence_summary && !gate.evidence?.some((item) => item.type === "paypal_app_scopes") && <p className="wb-gate-evidence">{gate.evidence_summary}{gate.checked_at && <> Checked {prettyTime(gate.checked_at)}.</>}{gate.evidence_sha256 && <> Receipt SHA-256 <code>{gate.evidence_sha256}</code>.</>}</p>}
                          {gate.evidence?.map((item) => (
                            <p className="wb-gate-evidence" key={`${item.type}:${item.receipt_id}`}><strong>{item.label}</strong>: {item.summary} Checked {item.checked_at ? prettyTime(item.checked_at) : "time unavailable"}{item.receipt_id && <>. Receipt {item.receipt_id}</>}{item.evidence_sha256 && <> · SHA-256 <code>{item.evidence_sha256}</code></>}.</p>
                          ))}
                        </article>
                      ))}
                    </div>
                  )}
                  <section className="wb-source-frontier-note" aria-labelledby="wb-source-frontier-title">
                    <div className="wb-source-frontier-heading"><span className="wb-overline">FAIL-CLOSED EVIDENCE RULE</span><strong id="wb-source-frontier-title">Unresolved imports block local draft review</strong></div>
                    <p>The local draft preview checks every pending or failed source against its exact project and agreement. A matching source blocks saving the review until its scope is classified and extraction is complete. The affected scope is:</p>
                    <ul>
                      <li><strong>Project and agreement known:</strong> that exact project + agreement.</li>
                      <li><strong>Project known, agreement missing:</strong> every agreement in that project.</li>
                      <li><strong>Project missing:</strong> every local draft reservation until the source is assigned to a project.</li>
                    </ul>
                    <p className="wb-source-frontier-limit">The preview identifies the exact blocking source and the ledger repeats the check atomically when a local review is saved. Pending/failed imports start unscoped. To narrow one, review an exact current owner-accepted assertion and confirm that the source belongs to that scope. This synthetic rehearsal checks proof at classification time, but the ledger does not yet retain the proof link; never use it to authorize a provider write. Classification never completes extraction. Only synthetic session files you explicitly copy appear here.</p>
                    <section id="wb-source-frontier-live" className="wb-source-frontier-live" aria-labelledby="wb-source-frontier-live-title">
                      <div className="wb-source-frontier-live-heading">
                        <div><span className="wb-overline">SYNTHETIC EXECUTION LEDGER</span><strong id="wb-source-frontier-live-title">Pending and failed source scopes</strong></div>
                        <button className="wb-button secondary" type="button" onClick={() => void refreshExecutionSourceFrontier()} disabled={executionSourceFrontierBusy}>{executionSourceFrontierBusy ? "Refreshing…" : "Refresh sources"}</button>
                      </div>
                      <p className="wb-fineprint">Metadata only: no source text or bytes are returned by this list. Scope comes from a current accepted assertion checked by BHG; the persisted classification event still needs a durable proof reference.</p>
                      {executionSourceFrontierError && <p className="wb-alert error" role="alert">{executionSourceFrontierError}</p>}
                      {!executionSourceFrontier && !executionSourceFrontierError && <p className="wb-empty compact" role="status">{executionSourceFrontierBusy ? "Reading unresolved source metadata…" : "Refresh to read the local execution ledger."}</p>}
                      {executionSourceFrontier?.sources.length === 0 && <p className="wb-empty compact">No pending or failed source rows are present in the synthetic execution ledger. Session imports appear only after an explicit synthetic-only copy.</p>}
                      {executionSourceFrontier?.sources.map((source) => {
                        const draft = executionSourceScopeDrafts[source.source_id] ?? { extractionConfirmed: false };
                        const effect = !source.project_id
                          ? "Currently blocks every local draft reservation until a project is assigned."
                          : !source.agreement_id
                            ? `Currently blocks every local draft in project ${source.project_id}.`
                            : `Currently blocks only project ${source.project_id} + agreement ${source.agreement_id}.`;
                        const evidenceSource = overview.evidence.sources.find((item) => item.id === source.source_id);
                        const acceptedScopeAssertions = overview.evidence.assertions
                          .filter((assertion) => assertion.owner_validation === "accepted_by_owner" && Boolean(assertion.project_id))
                          .map((assertion) => ({
                            assertion_id: assertion.id,
                            version: assertion.version,
                            project_id: assertion.project_id ?? "",
                            agreement_id: assertion.agreement_id,
                            owner_validation: assertion.owner_validation,
                          }));
                        const retractedAssertionKeys = new Set((overview.evidence.assertion_retractions ?? [])
                          .map((event) => `${event.assertion_id}:${event.assertion_version}`));
                        const heldAssertionKeys = new Set((overview.evidence.assertion_review_holds ?? [])
                          .filter((event) => event.status === "active")
                          .map((event) => `${event.assertion_id}:${event.assertion_version}`));
                        const currentSourceAssertions = evidenceSource
                          ? acceptedSourceAssertionVersions(evidenceSource.id)
                          : [];
                        const selectedAssertions = draftForm.evidenceIDs
                          .map((id) => overview.evidence.assertions.find((assertion) => assertion.id === id))
                          .filter((assertion): assertion is Assertion => assertion !== undefined);
                        const scopeDraftRequest = draftPreview && selectedAssertions.length === draftForm.evidenceIDs.length
                          ? draftPreviewRequestPayload(selectedAssertions, draftPreview.preview.candidate_operation_id)
                          : null;
                        const scopePanelSource = evidenceSource ? {
                          ...evidenceSource,
                          content_type: evidenceSource.content_type ?? "text/plain",
                          extraction_state: source.extraction_state,
                          accepted_assertions: currentSourceAssertions,
                        } : null;
                        return <article className="wb-source-frontier-row" key={source.source_id}>
                          <div className="wb-source-frontier-live-heading"><div><strong>{source.filename}</strong><span className={`wb-source-status ${source.extraction_state === "failed" ? "changed" : ""}`}>{source.extraction_state.toUpperCase()}</span></div><code>{source.source_id}</code></div>
                          <p>{effect}{source.tombstoned ? " This source is tombstoned but still participates in the unresolved frontier." : ""}</p>
                          {source.session_imported && <small>Same source ID as the session Evidence importer · synthetic bytes copied to the local ledger.</small>}
                          {source.classification_version ? <small>Scope event v{source.classification_version} · {source.classification_recorded_at ? prettyTime(source.classification_recorded_at) : "time unavailable"}{source.supersedes_event_id ? ` · supersedes ${source.supersedes_event_id}` : ""}. Its durable proof link is not yet retained.</small> : <small>No assertion-backed scope event is recorded yet; this source blocks every draft until current evidence proves its scope.</small>}
                          {source.session_imported && scopePanelSource && scopeDraftRequest && draftPreview?.blocking_sources.some((blocker) => blocker.source_id === source.source_id) && <Suspense fallback={<p className="wb-fineprint" role="status">Loading assertion-backed scope review…</p>}>
                            <SessionSourceDraftGatePanel
                              source={scopePanelSource}
                              acceptedScopeAssertions={acceptedScopeAssertions.filter((assertion) =>
                                !retractedAssertionKeys.has(`${assertion.assertion_id}:${assertion.version}`) &&
                                !heldAssertionKeys.has(`${assertion.assertion_id}:${assertion.version}`))}
                              draftRequest={scopeDraftRequest}
                              onSourceChanged={() => void refreshExecutionSourceFrontier()}
                              onPreviewOperation={(operationID) => void refreshDraftPreviewForOperation(
                                operationID,
                                draftPreviewRequestGeneration.current,
                                "The same draft operation was rechecked after the assertion-backed source classification.",
                              )}
                            />
                          </Suspense>}
                          {source.session_imported && !evidenceSource && <p className="wb-alert warning" role="note">This unresolved source is no longer present in the current Evidence session. Its exact bytes cannot be re-reviewed, so it stays blocking and cannot be classified here.</p>}
                          {source.session_imported && evidenceSource && !draftPreview?.blocking_sources.some((blocker) => blocker.source_id === source.source_id) && <p className="wb-fineprint">Build a fresh blocked draft preview to review the exact operation and open assertion-backed classification.</p>}
                          {source.session_imported && <>
                            <label className="wb-consent-check"><input type="checkbox" checked={draft.extractionConfirmed} disabled={Boolean(executionSourceExtractionBusyID)} onChange={(event) => setExecutionSourceScopeDrafts((current) => ({ ...current, [source.source_id]: { extractionConfirmed: event.target.checked } }))} /><span>I confirm this synthetic rehearsal should transition to extracted. The session import itself is already decoded.</span></label>
                            <button className="wb-button secondary" type="button" onClick={() => void completeSyntheticSourceExtraction(source)} disabled={!draft.extractionConfirmed || Boolean(executionSourceExtractionBusyID)}>{executionSourceExtractionBusyID === source.source_id ? "Recording completion…" : "Mark synthetic state extracted"}</button>
                          </>}
                        </article>;
                      })}
                      {executionSourceFrontier?.truncated && <p className="wb-fineprint">Showing the oldest {executionSourceFrontier.limit} unresolved rows. Additional rows remain subject to the same blocking rule.</p>}
                    </section>
                  </section>
                </div>
              </details>

              <details className="wb-paypal-portfolio">
                <summary>
                  <span className="wb-paypal-portfolio-summary-copy"><span className="wb-overline">OWNER AUTHORITY</span><strong>Merchant authority receipt</strong></span>
                  <span className="wb-paypal-portfolio-count">Read only · gate not qualified</span>
                </summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading local merchant-authority evidence…</p>}>
                  <PayPalMerchantAuthorityReceiptsPanel />
                </Suspense>
              </details>

              <details className="wb-paypal-portfolio">
                <summary>
                  <span className="wb-paypal-portfolio-summary-copy"><span className="wb-overline">CAPABILITY COVERAGE</span><strong>PayPal service portfolio</strong></span>
                  <span className="wb-paypal-portfolio-count">{paypalCapabilityPortfolio.filter((item) => item.state === "in_progress").length} in progress · {paypalCapabilityPortfolio.filter((item) => item.state === "roadmap").length} roadmap</span>
                </summary>
                <div className="wb-paypal-portfolio-body">
                  <p>Each area gets its own workflow, scope, approval, failure recovery, and evidence. Roadmap entries are not connected or available in this build.</p>
                  <div className="wb-paypal-portfolio-grid">
                    {paypalCapabilityPortfolio.map((item) => {
                      const runtime = getPayPalCapabilityRuntime(item);
                      return (
                        <article className={`wb-paypal-capability-card ${item.state}`} key={item.family}>
                          <div><h3>{item.family}</h3><span>{runtime.label}</span></div>
                          <p>{item.summary}</p>
                          {item.state === "in_progress" && <p className="wb-paypal-capability-current">Current: {runtime.detail}</p>}
                          {item.subcapabilities && <details className="wb-paypal-subportfolio"><summary>{item.subcapabilities.length} invoice workstreams</summary><ul>{item.subcapabilities.map((subcapability) => <li key={subcapability.name}><span><strong>{subcapability.name}</strong><small>{subcapability.summary}</small></span><em className={subcapability.state}>{subcapability.state === "in_progress" ? "IN PROGRESS" : "ROADMAP"}</em></li>)}</ul></details>}
                          {item.href && <a href={item.href}>{item.action}</a>}
                        </article>
                      );
                    })}
                  </div>
                  <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic Payment Experience review…</p>}>
                    <PayPalPaymentExperienceProfilesReadPanel />
                  </Suspense>
                  <details className="wb-paypal-capability-disclosure" id="paypal-payment-experience-profile-detail-read">
                    <summary>Review one synthetic Payment Experience profile (write-capable scope acknowledged)</summary>
                    <p>The fixed synthetic detail read is local and read-only. PayPal documents the internal-client <code>payments/payment</code> scope for this endpoint; it is write-capable and must be acknowledged for this read.</p>
                    <Suspense fallback={<p className="wb-fineprint" role="status">Loading the exact synthetic profile detail…</p>}>
                      <PayPalPaymentExperienceProfileDetailReadPanel />
                    </Suspense>
                  </details>
                </div>
              </details>

              <section className="wb-paypal-access" aria-labelledby="paypal-scope-title">
                <div className="wb-paypal-access-copy">
                  <span className="wb-overline">ACCOUNT PERMISSION · READ ONLY</span>
                  <h3 id="paypal-scope-title" tabIndex={-1}>Check PayPal Sandbox access</h3>
                  <p>This check is unavailable in the current unpackaged build. To protect against another process running as the same Windows user, BHG does not read PayPal credentials from <code>.env</code> or inherited environment and sends no OAuth request. Synthetic HTTP-contract tests use in-memory credentials and local test servers. A packaged execution broker must pass same-user isolation qualification before this check can return.</p>
                  {paypalScopeStatus && <p className="wb-paypal-scope-result" role="status">Invoice read: <strong>{paypalScopeStatus.invoice_read ? "present" : "missing"}</strong> · invoice manage (readwrite): <strong>{paypalScopeStatus.invoice_manage ? "present" : "missing"}</strong> · checked {prettyTime(paypalScopeStatus.checked_at)}<br />Receipt {paypalScopeStatus.check_id} · SHA-256 {paypalScopeStatus.evidence_sha256}</p>}
                  {paypalProbeError && <p className="wb-alert error" role="alert">{paypalProbeError}</p>}
                  <p className="wb-paypal-scope-limit">PayPal's invoice-manage (readwrite) scope covers create, update, delete, send, and payment-record endpoints. BHG currently exposes only the gated draft-create path; send and payment recording remain outside P0. App scopes do not identify the connected merchant or satisfy the provider-permission gate. This local digest is an integrity aid, not independent proof.</p>
                </div>
                <div className="wb-paypal-access-action">
                  <label className="wb-consent-check"><input type="checkbox" checked={paypalProbeConsent} onChange={(event) => setPaypalProbeConsent(event.target.checked)} disabled={paypalIsolationUnqualified} /><span>{paypalIsolationUnqualified ? "Unavailable until the packaged same-user process boundary is qualified." : "Request this OAuth check and save a local receipt now."}</span></label>
                  <button className="wb-button secondary" type="button" onClick={checkPayPalSandboxScopes} disabled={paypalIsolationUnqualified || !paypalProbeConsent || paypalProbeBusy}>{paypalProbeBusy ? "Checking Sandbox access…" : "Check and record app scopes"}</button>
                </div>
              </section>

              <section id="paypal-invoice-read-check" className="wb-paypal-access" aria-labelledby="paypal-invoice-read-check-title">
                <div className="wb-paypal-access-copy">
                  <span className="wb-overline">INVOICE READ ACCESS · OWNER CONSENT</span>
                  <h3 id="paypal-invoice-read-check-title" tabIndex={-1}>Check the Sandbox invoice-read endpoint</h3>
                  <p>This endpoint check is unavailable until the packaged execution broker passes same-user isolation qualification. The current build does not load credentials or send an invoice search. The future probe is limited to one generated synthetic invoice number and discards all returned invoice fields.</p>
                  {paypalInvoiceReadCheckStatus && <p className="wb-paypal-scope-result" role="status">Invoice search endpoint: <strong>{paypalInvoiceReadCheckStatus.endpoint_accessible ? "accessible" : "denied"}</strong>{paypalInvoiceReadCheckStatus.probe_matched_existing_invoice && <> · synthetic number matched an existing invoice; details were discarded</>} · checked {prettyTime(paypalInvoiceReadCheckStatus.checked_at)}<br />Receipt {paypalInvoiceReadCheckStatus.check_id} · SHA-256 {paypalInvoiceReadCheckStatus.evidence_sha256}</p>}
                  {paypalInvoiceReadCheckError && <p className="wb-alert error" role="alert">{paypalInvoiceReadCheckError}</p>}
                  <p className="wb-paypal-scope-limit">This is endpoint-level read evidence for the current app token. It does not bind the linked account to a merchant role, prove invoice-create permission, qualify the provider-permission gate, or enable draft creation.</p>
                  {!paypalInvoiceReadCheckLoaded ? <p className="wb-fineprint" role="status">Loading saved local invoice-read evidence…</p> : paypalIsolationUnqualified && <p className="wb-fineprint" role="status">Credentials are not loaded. This external check is disabled pending Windows isolation qualification.</p>}
                </div>
                <div className="wb-paypal-access-action">
                  <label className="wb-consent-check"><input type="checkbox" checked={paypalInvoiceReadCheckConsent} onChange={(event) => setPaypalInvoiceReadCheckConsent(event.target.checked)} disabled={paypalIsolationUnqualified || paypalIdentityLedgerQuarantined || !paypalScopeStatus?.invoice_read} /><span>{paypalIsolationUnqualified ? "Unavailable until the packaged same-user process boundary is qualified." : "Authorize one synthetic-number invoice search now."}</span></label>
                  <button className="wb-button secondary" type="button" onClick={checkPayPalInvoiceReadEndpoint} disabled={paypalIsolationUnqualified || !paypalInvoiceReadCheckConsent || !paypalScopeStatus?.invoice_read || paypalInvoiceReadCheckBusy || paypalIdentityLedgerQuarantined}>{paypalInvoiceReadCheckBusy ? "Checking read access…" : "Check invoice-read endpoint"}</button>
                  {!paypalIsolationUnqualified && !paypalScopeStatus?.invoice_read && <small className="wb-fineprint">Record a current invoice-read scope receipt first.</small>}
                </div>
              </section>

              <section className="wb-paypal-access" aria-labelledby="paypal-identity-title">
                <div className="wb-paypal-access-copy">
                  <span className="wb-overline">ACCOUNT IDENTITY · OWNER CONSENT</span>
                  <h3 id="paypal-identity-title" tabIndex={-1}>Check the connected Sandbox account</h3>
                  <p>Account linking is unavailable until the packaged execution broker passes same-user isolation qualification. This build does not load PayPal credentials, open a PayPal sign-in, or make an identity request.</p>
                  <details className="wb-paypal-identity-setup">
                    <summary>PayPal app setup steps</summary>
                    <p>Complete PayPal callback setup only after the packaged broker and same-user process boundary pass Windows qualification. The current build cannot start account linking or inspect the PayPal app settings.</p>
                  </details>
                  <div className="wb-paypal-identity-callback">
                    <code>{paypalIdentityCallbackURL || "Return URL unavailable. Refresh the workspace to load it."}</code>
                    <button className="wb-button text-button" type="button" onClick={() => void copyPayPalSandboxIdentityCallback()} disabled={!paypalIdentityCallbackURL}>Copy URL</button>
                  </div>
                  {paypalIdentityCopyNotice && <p className="wb-paypal-identity-copy-status" role="status" aria-live="polite">{paypalIdentityCopyNotice}</p>}
                  <label className="wb-consent-check wb-paypal-return-confirmation"><input type="checkbox" checked={paypalIdentityReturnURLConfirmed} disabled={paypalIsolationUnqualified || !paypalIdentityRedirectConfigured || !paypalIdentityCallbackURL || paypalIdentityLedgerQuarantined} onChange={(event) => setPaypalIdentityRegisteredCallbackURL(event.target.checked ? paypalIdentityCallbackURL : "")} /><span>{paypalIsolationUnqualified ? "Callback registration and account linking are deferred until the packaged isolation boundary is qualified." : "I registered this exact return URL in the PayPal Sandbox app. BHG cannot verify that setting; changing the local callback clears this confirmation."}</span></label>
                  {paypalIdentityStatus && <p className="wb-paypal-scope-result" role="status">Account type: <strong>{paypalIdentityStatus.account_type}</strong> · verified account: <strong>{paypalIdentityStatus.verified_account ? "yes" : "no"}</strong> · checked {prettyTime(paypalIdentityStatus.checked_at)}<br />Local account reference <code>{paypalIdentityStatus.account_reference}</code> · receipt {paypalIdentityStatus.check_id}<br />Receipt SHA-256 {paypalIdentityStatus.evidence_sha256}</p>}
                  {paypalIdentityError && <p className="wb-alert error" role="alert">{paypalIdentityError}</p>}
                  <p className="wb-paypal-scope-limit">{paypalIsolationUnqualified ? "PayPal credentials are not loaded and account linking is disabled until the packaged same-user process boundary passes Windows qualification." : !paypalIdentityLoaded ? "Loading the saved local identity receipt…" : paypalIdentityLedgerQuarantined ? "Identity checking is disabled because this local execution ledger is quarantined. Resolve the ledger state before using this core; no restore or release action is available here." : !paypalIdentityConfigured ? "Sandbox credentials are not configured for this build." : !paypalIdentityRedirectConfigured ? "The local return URL does not match this core. Configure the exact callback through the qualified packaged broker setup and register it in the Sandbox app; this unpackaged workbench cannot load callback configuration." : !paypalIdentityReturnURLConfirmed ? "The local callback matches this core, but BHG cannot verify whether PayPal saved it. Confirm the exact URL above only after registering it in the Sandbox app." : paypalIdentityStatus ? "The local account reference helps recognize the same account for this PayPal app; it is not the PayPal account ID or proof of invoice authority. Provider-permission and invoice-write gates remain closed." : "The local callback is configured and you confirmed its PayPal registration for this session. No connected-account identity receipt is recorded yet."}</p>
                </div>
                <div className="wb-paypal-access-action">
                  <label className="wb-consent-check"><input type="checkbox" checked={paypalIdentityConsent} onChange={(event) => setPaypalIdentityConsent(event.target.checked)} disabled={paypalIsolationUnqualified} /><span>{paypalIsolationUnqualified ? "Unavailable until the packaged same-user process boundary is qualified." : "Open PayPal Sandbox and request this account identity check now."}</span></label>
                  <button className="wb-button secondary" type="button" onClick={startPayPalSandboxIdentityCheck} disabled={paypalIsolationUnqualified || !paypalIdentityConsent || !paypalIdentityReturnURLConfirmed || paypalIdentityBusy || paypalIdentityLedgerQuarantined || !paypalIdentityConfigured || !paypalIdentityRedirectConfigured}>{paypalIdentityBusy ? "Opening PayPal Sandbox…" : "Check connected Sandbox account"}</button>
                </div>
              </section>

              <details className="wb-paypal-portfolio" id="paypal-qualification">
                <summary>
                  <span className="wb-paypal-portfolio-summary-copy"><span className="wb-overline">ISOLATED SANDBOX · OWNER CONFIRMATION</span><strong>Qualify the current PayPal adapter</strong></span>
                  <span className="wb-paypal-portfolio-count">{!paypalQualificationLoaded ? "checking prerequisites" : paypalQualificationReadiness?.ready ? "ready for exact review" : "blocked by prerequisites"}</span>
                </summary>
                <div className="wb-paypal-portfolio-body">
                  <p>The separate Sandbox qualification run is unavailable in this unpackaged build. No PayPal credentials are loaded and no provider requests can run here. After the packaged same-user isolation boundary qualifies, this lane will require fresh readiness, exact payload review, and per-run confirmation; normal dispatch and invoice send/payment recording remain separately gated.</p>
                  {paypalQualificationReadiness && <div className="wb-activity-facts">
                    <span><small>Current build</small><strong>{paypalQualificationReadiness.build.commit ? `${paypalQualificationReadiness.build.commit.slice(0, 12)}${paypalQualificationReadiness.build.modified ? " · modified" : " · clean"}` : "unavailable"}</strong></span>
                    <span><small>Ledger integrity</small><strong>{paypalQualificationReadiness.ledger_integrity_verified ? "verified" : "not verified"}</strong></span>
                    <span><small>Callback</small><strong>{paypalQualificationReadiness.redirect_configured ? paypalQualificationReadiness.callback_url : "not configured"}</strong></span>
                    <span><small>Account</small><strong>{paypalQualificationReadiness.account_reference ?? "not linked"}</strong></span>
                    <span><small>Scopes</small><strong>read {paypalQualificationReadiness.invoice_read ? "present" : "missing"} · manage {paypalQualificationReadiness.invoice_manage ? "present" : "missing"}</strong></span>
                    <span><small>Read probe</small><strong>{paypalQualificationReadiness.invoice_read_accessible ? paypalQualificationReadiness.invoice_read_collision ? "collision; rerun needed" : "accessible" : "not passed"}</strong></span>
                  </div>}
                  {!paypalQualificationLoaded && <p className="wb-fineprint" role="status">Checking the local build and previously saved receipts. This check makes no PayPal request.</p>}
                  {paypalQualificationReadiness && paypalQualificationReadiness.blockers.length > 0 && <div className="wb-invoice-blockers"><strong>Blocked until these items are fixed</strong><ul>{paypalQualificationReadiness.blockers.map((blocker) => <li key={blocker}>{blocker.replaceAll("_", " ")}</li>)}</ul></div>}
                  {paypalQualificationError && <p className="wb-alert error" role="alert">{paypalQualificationError}</p>}
                  {paypalQualificationResult && <div className="wb-invoice-result" role="status">
                    <strong>Run {paypalQualificationResult.run_id} · {paypalQualificationResult.state.replaceAll("_", " ")}</strong>
                    <p>{paypalQualificationResult.invoice_api_calls} invoice API operation attempts · {paypalQualificationResult.provider_state_change_attempted ? "Sandbox write attempted" : "no provider write"} · adapter gate remains {paypalQualificationResult.adapter_gate} · normal dispatch {paypalQualificationResult.normal_dispatch_enabled ? "enabled" : "disabled"}.</p>
                    {paypalQualificationResult.stop_reason && <p>Stop reason: {paypalQualificationResult.stop_reason.replaceAll("_", " ")}</p>}
                    {paypalQualificationResult.receipt_reference && <p>Receipt reference: <code>{paypalQualificationResult.receipt_reference}</code> · retained: {paypalQualificationResult.receipt_saved ? "yes" : "no"}</p>}
                    <ol className="wb-qualification-steps">{paypalQualificationResult.steps.map((step, index) => <li key={`${step.name}:${index}`}><strong>{step.name.replaceAll("_", " ")}</strong> · {step.outcome} · {step.attempts} attempt{step.attempts === 1 ? "" : "s"} · {step.duration_ms} ms{step.http_status ? ` · HTTP ${step.http_status}` : ""}{step.readback_matches && <details><summary>Field comparison</summary><ul>{Object.entries(step.readback_matches).map(([field, matched]) => <li key={field}>{field.replaceAll(/([A-Z])/g, " $1").toLowerCase()}: {matched ? "match" : "mismatch"}</li>)}</ul></details>}</li>)}</ol>
                  </div>}
                  <details className="wb-activity-details wb-qualification-history">
                    <summary><span className="wb-gate-summary-copy"><span className="wb-overline">RETAINED LOCAL RECEIPTS</span><strong>Sandbox qualification history</strong></span><span className="wb-gate-summary-state">{!paypalQualificationRunsLoaded ? "Loading" : `${paypalQualificationRuns.length} run${paypalQualificationRuns.length === 1 ? "" : "s"}`}</span></summary>
                    <div className="wb-activity-body">
                      {paypalQualificationRunsLoaded && paypalQualificationRuns.length === 0 && <p className="wb-fineprint" role="status">No Sandbox qualification runs are retained for this user profile.</p>}
                      {paypalQualificationRuns.map((run) => <article className="wb-activity-item" key={run.run_id}>
                        <div className="wb-activity-title"><div><span className="wb-overline">{run.state.replaceAll("_", " ")} · {run.updated_at && !run.updated_at.startsWith("0001-") ? prettyTime(run.updated_at) : "timestamp unavailable"}</span><code>{run.run_id}</code></div><span className="wb-gate-item-state">{run.receipt_integrity_verified ? "HASH CHAIN VERIFIED" : "RECEIPT INVALID"}</span></div>
                        <div className="wb-activity-facts"><span><small>API attempts</small><strong>{run.invoice_api_calls} · up to {run.max_possible_drafts} drafts</strong></span><span><small>Build</small><strong>{run.build.commit.slice(0, 12)} · API v{run.build.api_contract_version}</strong></span><span><small>Invoice number</small><strong>{run.invoice_number}</strong></span><span><small>Account</small><strong>{run.account_reference}</strong></span><span><small>Dispatch</small><strong>{run.normal_dispatch_enabled ? "enabled" : "disabled"}</strong></span><span><small>Adapter gate</small><strong>{run.adapter_gate}</strong></span></div>
                        <p className="wb-fineprint">Payload SHA-256 · {run.payload_sha256}<br />Receipt · <code>{run.receipt_reference}</code>{run.stop_reason && <><br />Stop reason · {run.stop_reason.replaceAll("_", " ")}</>}</p>
                        {(!run.receipt_integrity_verified || run.state === "unknown" || (run.provider_state_change_attempted && !run.finished)) && <p className="wb-activity-unknown" role="alert">{run.receipt_integrity_verified ? "The Sandbox write outcome is UNKNOWN. Do not repeat it; review PayPal Sandbox and the retained run evidence first." : "Receipt integrity could not be established, so whether a Sandbox write occurred is UNKNOWN. Do not repeat it; review PayPal Sandbox and investigate the receipt first."}</p>}
                        <ol className="wb-qualification-steps">{run.steps.map((step, index) => <li key={`${step.name}:${index}`}><strong>{step.name.replaceAll("_", " ")}</strong> · {step.outcome} · {step.attempts} attempt{step.attempts === 1 ? "" : "s"} · {step.duration_ms} ms{step.http_status ? ` · HTTP ${step.http_status}` : ""}{step.response_sha256 && <details><summary>Response digest</summary><code>{step.response_sha256}</code></details>}{step.readback_matches && <details><summary>Field comparison</summary><ul>{Object.entries(step.readback_matches).map(([field, matched]) => <li key={field}>{field.replaceAll(/([A-Z])/g, " $1").toLowerCase()}: {matched ? "match" : "mismatch"}</li>)}</ul></details>}</li>)}</ol>
                      </article>)}
                    </div>
                  </details>
                  {!paypalQualificationPlan && !paypalQualificationResult && <div className="wb-paypal-qualification-form">
                    <p>Use the generated PayPal Sandbox merchant and personal account addresses. PayPal documents these synthetic accounts as <code>sb-…@business.example.com</code> and <code>sb-…@personal.example.com</code>. BHG checks the address format, but only PayPal can confirm the selected accounts exist during the run. BHG supplies a fixed one-dollar fixture; names, memo, and line item are generated locally.</p>
                    <div className="wb-invoice-grid">
                      <label className="wb-field"><span>Sandbox business account</span><input type="email" autoComplete="off" spellCheck={false} maxLength={254} placeholder="sb-…@business.example.com" value={paypalQualificationDraft.invoicerEmail} onChange={(event) => setPaypalQualificationDraft((current) => ({ ...current, invoicerEmail: event.target.value }))} disabled={paypalIsolationUnqualified} /></label>
                      <label className="wb-field"><span>Sandbox personal account</span><input type="email" autoComplete="off" spellCheck={false} maxLength={254} placeholder="sb-…@personal.example.com" value={paypalQualificationDraft.recipientEmail} onChange={(event) => setPaypalQualificationDraft((current) => ({ ...current, recipientEmail: event.target.value }))} disabled={paypalIsolationUnqualified} /></label>
                    </div>
                    <button className="wb-button secondary" type="button" onClick={() => void preparePayPalQualification()} disabled={paypalIsolationUnqualified || !paypalQualificationReadiness?.ready || !paypalIdentityReturnURLConfirmed || !paypalQualificationDraft.invoicerEmail.trim() || !paypalQualificationDraft.recipientEmail.trim() || paypalQualificationBusy}>{paypalQualificationBusy ? "Preparing exact review…" : "Prepare exact Sandbox review"}</button>
                    <p className="wb-fineprint">The button stays disabled until same-user isolation qualifies. A future preparation step will show the exact synthetic payload without calling PayPal.</p>
                  </div>}
                  {paypalQualificationPlan && <div className="wb-paypal-qualification-review">
                    <div className="wb-invoice-summary"><div><small>Destination</small><strong>PayPal Sandbox · invoice API</strong></div><div><small>Connected account</small><strong>{paypalQualificationPlan.account_reference}</strong></div><div><small>Callback</small><strong>{paypalQualificationPlan.callback_url}</strong></div><div><small>Invoice number</small><strong>{paypalQualificationPlan.invoice_number}</strong></div><div><small>Payload SHA-256</small><strong className="wb-digest">{paypalQualificationPlan.payload_sha256}</strong></div><div><small>Expires</small><strong>{prettyTime(paypalQualificationPlan.expires_at)}</strong></div></div>
                    <details className="wb-audit-details" open><summary>Review exact synthetic request body</summary><pre className="wb-payload-code">{JSON.stringify(paypalQualificationPlan.payload, null, 2)}</pre></details>
                    <p className="wb-fineprint">The payload and both sandbox account addresses exist only in this browser and server memory for this review. They are not written to the qualification receipt or execution ledger.</p>
                    <label className="wb-consent-check"><input type="checkbox" checked={paypalQualificationOwnerConfirmed} onChange={(event) => setPaypalQualificationOwnerConfirmed(event.target.checked)} disabled={paypalQualificationBusy} /><span>I confirm this exact callback is registered in the Sandbox app. I reviewed the linked account, invoice number, payload digest, and payload above. Both addresses are generated Sandbox accounts, and I accept that up to two unsent Sandbox DRAFTs could remain if PayPal fails same-key idempotency.</span></label>
                    <label className="wb-field"><span>Type the exact run confirmation phrase</span><input autoComplete="off" spellCheck={false} value={paypalQualificationPhrase} onChange={(event) => setPaypalQualificationPhrase(event.target.value)} disabled={paypalQualificationBusy} /><small>{paypalQualificationPlan.confirmation_phrase}</small></label>
                    <div className="wb-invoice-submit-row"><button className="wb-button primary" type="button" onClick={() => void runPayPalQualification()} disabled={paypalIsolationUnqualified || !paypalQualificationOwnerConfirmed || paypalQualificationPhrase !== paypalQualificationPlan.confirmation_phrase || paypalQualificationBusy}>{paypalQualificationBusy ? "Running bounded Sandbox checks…" : "Start exact Sandbox qualification"}</button><button className="wb-button secondary" type="button" onClick={() => void cancelPayPalQualification()} disabled={paypalQualificationBusy}>Cancel review</button></div>
                  </div>}
                </div>
              </details>

              <section id="paypal-draft-capability-title" className="wb-paypal-access" aria-labelledby="paypal-draft-capability-heading">
                <div className="wb-paypal-access-copy">
                  <span className="wb-overline">BHG CAPABILITY · LOCAL CONSENT</span>
                  <h3 id="paypal-draft-capability-heading" tabIndex={-1}>Control BHG’s draft capability</h3>
                  <p>A new account-bound BHG capability grant is unavailable until same-user process isolation and the packaged owner-verification flow qualify. The current build cannot create a grant or enable provider access.</p>
                  {!paypalDraftCapability && !paypalDraftCapabilityError && <p className="wb-fineprint" role="status">Loading the local BHG capability state…</p>}
                  {paypalDraftCapability?.active && <p className="wb-paypal-scope-result" role="status">Active for Sandbox account <code>{paypalDraftCapability.account_reference}</code> · granted {paypalDraftCapability.granted_at ? prettyTime(paypalDraftCapability.granted_at) : "time unavailable"}<br />Grant {paypalDraftCapability.grant_id} · SHA-256 {paypalDraftCapability.evidence_sha256}<br />Bound to identity receipt {paypalDraftCapability.identity_check_id}. This local digest is an integrity aid, not independent proof.</p>}
                  {!paypalDraftCapability?.active && paypalDraftCapability?.revoked_at && <p className="wb-fineprint" role="status">Previous grant {paypalDraftCapability.grant_id} was revoked {prettyTime(paypalDraftCapability.revoked_at)}.</p>}
                  {paypalDraftCapabilityError && <p className="wb-alert error" role="alert">{paypalDraftCapabilityError}</p>}
                  <p className="wb-paypal-scope-limit">The grant is account-bound, revocable, and stored as an immutable receipt plus an append-only revocation. It does not establish merchant authority, permission to use PayPal, or semantic correctness of invoice evidence.</p>
                </div>
                <div className="wb-paypal-access-action">
                  {paypalDraftCapability?.active ? <>
                    <label className="wb-consent-check"><input type="checkbox" checked={paypalDraftCapabilityRevokeConsent} onChange={(event) => setPaypalDraftCapabilityRevokeConsent(event.target.checked)} disabled={paypalDraftCapabilityBusy || paypalIdentityLedgerQuarantined} /><span>Revoke this exact local BHG capability for <code>{paypalDraftCapability.grant_id}</code>.</span></label>
                    <button className="wb-button secondary" type="button" onClick={() => void revokePayPalDraftCapability()} disabled={!paypalDraftCapabilityRevokeConsent || paypalDraftCapabilityBusy || paypalIdentityLedgerQuarantined}>{paypalDraftCapabilityBusy ? "Recording revocation…" : "Revoke BHG capability"}</button>
                  </> : <>
                    <label className="wb-consent-check"><input type="checkbox" checked={paypalDraftCapabilityConsent} onChange={(event) => setPaypalDraftCapabilityConsent(event.target.checked)} disabled={paypalIsolationUnqualified || !paypalDraftCapability?.linked_account || paypalDraftCapabilityBusy || paypalIdentityLedgerQuarantined} /><span>{paypalIsolationUnqualified ? "Capability grant unavailable until isolation qualifies." : <>Grant BHG the local <code>invoice.draft.create</code> capability for the linked Sandbox account.</>}</span></label>
                    <button className="wb-button secondary" type="button" onClick={() => void grantPayPalDraftCapability()} disabled={paypalIsolationUnqualified || !paypalDraftCapabilityConsent || !paypalDraftCapability?.linked_account || paypalDraftCapabilityBusy || paypalIdentityLedgerQuarantined}>{paypalDraftCapabilityBusy ? "Recording grant…" : "Grant local BHG capability"}</button>
                  </>}
                  {!paypalDraftCapability?.linked_account && <small className="wb-fineprint">Complete the connected-account identity check first. This local capability cannot be bound without it.</small>}
                  {paypalIdentityLedgerQuarantined && <small className="wb-fineprint">Capability changes are disabled while the execution ledger is quarantined.</small>}
                </div>
              </section>

              <details ref={executionActivityDetailsRef} className="wb-activity-details">
                <summary>
                  <span className="wb-gate-summary-copy"><span className="wb-overline">EXECUTION ACTIVITY</span><strong>Local operation history · read only</strong></span>
                  <span className="wb-gate-summary-state">{executionActivityError ? "Unavailable" : executionActivityBusy ? "Loading activity" : executionActivityLoaded ? `${executionActivity.length} of 50 shown` : "Open to inspect"}</span>
                </summary>
                <div className="wb-activity-body">
                  <div className="wb-activity-heading">
                    <p>Shows redacted local operation state and receipt metadata. It cannot approve, reserve, retry, or contact PayPal. An UNKNOWN or possibly-sent operation must be reconciled before anyone considers a new attempt.</p>
                    <button className="wb-button secondary" type="button" onClick={refreshExecutionActivity} disabled={executionActivityBusy}>
                      {executionActivityBusy ? "Refreshing…" : "Refresh activity"}
                    </button>
                  </div>
                  {executionReceiptVerification && !executionReceiptVerificationError && (
                    <p className="wb-receipt-integrity" role="status">Local hashes verified · {executionReceiptVerification.receipts_checked} receipts · {executionReceiptVerification.history_events_checked} history events · {executionReceiptVerification.synthetic_session_sources_checked} synthetic source links · {executionReceiptVerification.source_scope_classifications_checked} scope classifications · {executionReceiptVerification.source_extraction_events_checked} extraction completions · {executionReceiptVerification.terminal_attempts_without_receipts} terminal attempts without receipts. This does not authenticate PayPal or establish the truth of the underlying records.</p>
                  )}
                  {executionReceiptVerificationError && <p className="wb-alert error" role="alert">{executionReceiptVerificationError}</p>}
                  {executionActivityError && <p className="wb-alert error" role="alert">{executionActivityError}</p>}
                  {focusedWatchOperationID && executionActivityLoaded && !executionActivityError && !executionActivity.some((item) => item.operation_id === focusedWatchOperationID) && (
                    <p className="wb-alert warning" role="status">Operation {focusedWatchOperationID} is outside the 50 most recent activity records shown here. BHG cannot open that older operation in this view yet.</p>
                  )}
                  {executionActivityLoaded && !executionActivityError && executionActivity.length === 0 && (
                    <p className="wb-fineprint" role="status">No synthetic invoice draft reviews are saved in this local ledger.</p>
                  )}
                  {executionActivity.length > 0 && (
                    <div className="wb-activity-list" aria-label="Recent local invoice operations">
                      {executionActivity.map((item) => {
                        const reconciliationRequired = item.execution_status === "unknown" || item.execution_status === "may_have_sent";
                        const draftReview = executionDraftReviewByOperation[item.operation_id];
                        const draftApprovalReceipt = draftApprovalReceiptByOperation[item.operation_id];
                        const draftApprovalExpiresAt = draftApprovalReceipt?.expires_at ?? item.approval_expires_at;
                        const exactApprovalReadiness = exactActionApprovalReadinessByOperation[item.operation_id];
                        const exactApprovalReadinessError = exactActionApprovalReadinessErrorByOperation[item.operation_id];
                        const draftRecipient = draftReview?.payload.primary_recipients[0]?.billing_info;
                        const draftMerchant = draftReview?.payload.invoicer.business_name ||
                          [draftReview?.payload.invoicer.name.given_name, draftReview?.payload.invoicer.name.surname].filter(Boolean).join(" ");
                        return (
                          <article
                            className={`wb-activity-item${item.operation_id === focusedWatchOperationID ? " is-focused" : ""}`}
                            key={item.operation_id}
                            ref={(node) => { executionActivityRowRefs.current[item.operation_id] = node; }}
                            tabIndex={item.operation_id === focusedWatchOperationID ? -1 : undefined}
                          >
                            <div className="wb-activity-title">
                              <div><span className="wb-overline">{item.operation_type.replaceAll(".", " · ")} · {item.environment}</span><code>{item.operation_id}</code></div>
                              <span className="wb-gate-item-state">{item.execution_status.replaceAll("_", " ")}</span>
                            </div>
                            <div className="wb-activity-facts">
                              <span><small>Amount</small><strong>{formatActivityAmount(item)}</strong></span>
                              <span><small>Authorization</small><strong>{item.authorization_status.replaceAll("_", " ")}</strong></span>
                              <span><small>Created</small><strong>{prettyTime(item.created_at)}</strong></span>
                              {item.attempt_status && <span><small>Attempt</small><strong>{item.attempt_status.replaceAll("_", " ")}</strong></span>}
                              {item.observation_kind && <span><small>Latest observation</small><strong>{item.observation_kind.replaceAll("_", " ")} · {prettyTime(item.observation_at ?? item.updated_at)}</strong></span>}
                              {item.receipt_id && <span><small>Local receipt</small><strong>{item.receipt_id} · {prettyTime(item.receipt_at ?? item.updated_at)}</strong></span>}
                            </div>
                            {item.synthetic_only_confirmed && item.operation_type === "invoice.draft.create" && (
                              <details className="wb-audit-details wb-draft-review-details">
                                <summary>Exact-action owner approval status</summary>
                                <p>Check this operation's persisted approval, exact action binding, owner-proof chain, source freshness, and expiry. This read is operation-specific; it cannot qualify the remaining dispatch gates or enable provider writes.</p>
                                <button className="wb-button secondary" type="button" onClick={() => void checkExactActionApprovalReadiness(item.operation_id)} disabled={Boolean(exactActionApprovalReadinessBusyOperationID)}>
                                  {exactActionApprovalReadinessBusyOperationID === item.operation_id ? "Verifying owner proof…" : exactApprovalReadiness ? "Refresh proof-verified status" : "Verify saved owner approval"}
                                </button>
                                {exactApprovalReadinessError && <p className="wb-alert error" role="alert">{exactApprovalReadinessError}</p>}
                                {exactApprovalReadiness && (
                                  <div className="wb-invoice-blockers" role="status">
                                    <strong>{exactApprovalReadiness.current ? "Current exact-action owner approval verified." : `Approval status: ${exactApprovalReadiness.status.replaceAll("_", " ")}.`}</strong>
                                    <p>Owner-proof history {exactApprovalReadiness.owner_proof_verified ? "verified" : "not verified"}. Checked {prettyTime(exactApprovalReadiness.checked_at)}. Provider writes remain disabled.</p>
                                    {exactApprovalReadiness.approval_id && <p>Approval <code>{exactApprovalReadiness.approval_id}</code>{exactApprovalReadiness.approved_at ? ` · approved ${prettyTime(exactApprovalReadiness.approved_at)}` : ""}{exactApprovalReadiness.expires_at ? ` · expires ${prettyTime(exactApprovalReadiness.expires_at)}` : ""}</p>}
                                    {exactApprovalReadiness.blockers.length > 0 && <ul>{exactApprovalReadiness.blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}</ul>}
                                  </div>
                                )}
                                <p className="wb-fineprint">Read only · an exact approval is consent for one saved action, not permission to dispatch it.</p>
                              </details>
                            )}
                            {reconciliationRequired && (
                              <p className="wb-activity-unknown" role="status">{item.execution_status === "unknown"
                                ? "UNKNOWN: do not retry. Use the read-only reconciliation below before deciding what to do next."
                                : "MAY HAVE BEEN SENT: do not retry. Refresh activity to check for a terminal result. If the service restarts before one is stored, startup recovery marks this UNKNOWN; then use the read-only reconciliation below."}</p>
                            )}
                            <Suspense fallback={<p className="wb-fineprint" role="status">Loading exact-operation recovery…</p>}>
                              <PayPalDraftReconciliationPanel
                                operation={item}
                                available={!paypalIsolationUnqualified}
                                unavailableReason="Read-only reconciliation is unavailable until the packaged same-user process boundary and protected provider credential path qualify."
                                onReconciled={() => { void refreshExecutionActivity(); }}
                              />
                            </Suspense>
                            {item.execution_status === "blocked" && (
                              <div className="wb-reconcile-panel wb-draft-review-panel" role="status">
                                <strong>{item.authorization_status === "revoked" ? "Prior approval revoked; operation blocked." : "Operation blocked."}</strong>
                                <p>{item.authorization_status === "revoked"
                                  ? "This exact approval cannot be reused. Check its saved owner-proof and blocker status below; BHG will not retry or contact PayPal."
                                  : "The activity row does not contain the blocking reason. Check the saved approval and owner-proof status before taking another step."}</p>
                                {item.synthetic_only_confirmed && item.operation_type === "invoice.draft.create" ? (
                                  <>
                                    <button className="wb-button secondary" type="button" onClick={() => void checkExactActionApprovalReadiness(item.operation_id)} disabled={Boolean(exactActionApprovalReadinessBusyOperationID)}>
                                      {exactActionApprovalReadinessBusyOperationID === item.operation_id ? "Verifying saved approval…" : exactApprovalReadiness ? "Refresh approval and blocker status" : "Check approval and blocker status"}
                                    </button>
                                    {exactApprovalReadinessError && <p className="wb-alert error" role="alert">{exactApprovalReadinessError}</p>}
                                    {exactApprovalReadiness && (
                                      <div className="wb-invoice-blockers" role="status">
                                        <strong>Exact approval: {exactApprovalReadiness.status.replaceAll("_", " ")}.</strong>
                                        <p>Owner-proof history {exactApprovalReadiness.owner_proof_verified ? "verified" : "not verified"}. Checked {prettyTime(exactApprovalReadiness.checked_at)}. Provider writes remain disabled.</p>
                                        {exactApprovalReadiness.blockers.length > 0 && <ul>{exactApprovalReadiness.blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}</ul>}
                                      </div>
                                    )}
                                  </>
                                ) : <p>Use “Refresh activity” above to reload this state and verify the local receipt history.</p>}
                              </div>
                            )}
                            {item.execution_status === "failed_definitive" && (
                              <div className="wb-reconcile-panel wb-draft-review-panel" role="status">
                                <strong>A definitive failure was recorded.</strong>
                                <p>BHG did not record a verified result. Review the Sandbox account before considering a new operation; this row alone does not establish the provider’s current state. Refresh activity to verify the local receipt and history chain.</p>
                                <button className="wb-button secondary" type="button" onClick={() => void refreshExecutionActivity()} disabled={executionActivityBusy}>
                                  {executionActivityBusy ? "Verifying local history…" : "Refresh activity and verify receipt history"}
                                </button>
                              </div>
                            )}
                            {item.execution_status === "mismatch" && (
                              <div className="wb-reconcile-panel wb-draft-review-panel" role="alert">
                                <strong>The observed result did not match the exact saved action.</strong>
                                <p>BHG will not treat this as success or retry it. Review the Sandbox account manually, then refresh activity to verify the local mismatch receipt and history chain.</p>
                                <button className="wb-button secondary" type="button" onClick={() => void refreshExecutionActivity()} disabled={executionActivityBusy}>
                                  {executionActivityBusy ? "Verifying local history…" : "Refresh activity and verify receipt history"}
                                </button>
                              </div>
                            )}
                            {item.synthetic_only_confirmed && item.execution_status === "draft" && item.authorization_status === "pending" && (
                              <div className="wb-reconcile-panel wb-draft-review-panel">
                                <p>This reservation contains owner-confirmed synthetic data. Review the frozen payload and exact source passages before starting fresh owner verification. Approval records consent only; the six independent dispatch gates still block PayPal.</p>
                                <button className="wb-button secondary" type="button" onClick={() => void loadSyntheticDraftReview(item.operation_id)} disabled={Boolean(executionDraftReviewBusyOperationID)}>
                                  {executionDraftReviewBusyOperationID === item.operation_id ? "Verifying local evidence…" : draftReview ? "Refresh exact draft review" : "Review exact local draft"}
                                </button>
                                {executionDraftReviewErrorByOperation[item.operation_id] && <p className="wb-alert error" role="alert">{executionDraftReviewErrorByOperation[item.operation_id]}</p>}
                                {draftReview && <details className="wb-audit-details wb-draft-review-details" open>
                                  <summary>Exact draft review - {draftReview.approval_status.replaceAll("_", " ")}</summary>
                                  <div className="wb-activity-facts">
                                    <span><small>Sandbox account</small><strong>{draftReview.account_reference}</strong></span>
                                    <span><small>Policy</small><strong>{draftReview.policy_id} v{draftReview.policy_version}</strong></span>
                                    <span><small>Saved</small><strong>{prettyTime(draftReview.created_at)}</strong></span>
                                    <span><small>Merchant</small><strong>{draftMerchant || "Not supplied"}</strong></span>
                                    <span><small>Recipient</small><strong>{draftRecipient?.email_address || "Not supplied"}</strong></span>
                                    <span><small>Invoice number</small><strong>{draftReview.payload.detail.invoice_number}</strong></span>
                                    <span><small>Currency and total</small><strong>{draftReview.payload.detail.currency_code} {formatActivityAmount(item)}</strong></span>
                                    <span><small>Approval expiry</small><strong>{draftReview.approval_expires_at ? prettyTime(draftReview.approval_expires_at) : "Not set - no approval exists"}</strong></span>
                                  </div>
                                  <p className="wb-activity-digest">Payload SHA-256 · <code>{draftReview.payload_sha256}</code><br />Evidence SHA-256 · <code>{draftReview.evidence_sha256}</code></p>
                                  <div className="wb-line-support-results">{draftReview.evidence.map((entry) => <article className="wb-line-support-result" key={`${entry.assertion_id}:${entry.version}`}>
                                    <strong>{entry.predicate}: {entry.value}</strong>
                                    <small>Assertion {entry.assertion_id} v{entry.version} · source {entry.source_id} · SHA-256 {entry.source_sha256}</small>
                                    <small>Scope {entry.project_id} / {entry.agreement_id} · bytes {entry.span_start_byte}–{entry.span_end_byte}</small>
                                    <blockquote>{entry.quote}</blockquote>
                                  </article>)}</div>
                                  <details className="wb-audit-details"><summary>Inspect exact frozen PayPal payload</summary><pre className="wb-payload-code">{JSON.stringify(draftReview.payload, null, 2)}</pre></details>
                                  <div className="wb-invoice-blockers"><strong>Provider dispatch remains blocked by independent qualification gates.</strong><ul>{draftReview.approval_blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}</ul></div>
                                  {sensitiveAuthorizationAvailable && paypalDraftCapability?.active && paypalDraftCapability.account_reference === draftReview.account_reference && (
                                    <div className="wb-owner-action-preview">
                                      <p>Review the merchant, recipient, Sandbox environment, invoice number, currency, total, exact payload, policy, and quoted evidence above. This approval step sends no provider request.</p>
                                      <label className="wb-consent-check">
                                        <input type="checkbox" checked={draftApprovalConfirmedByOperation[item.operation_id] === true}
                                          onChange={(event) => setDraftApprovalConfirmedByOperation((current) => ({ ...current, [item.operation_id]: event.target.checked }))}
                                          disabled={draftApprovalBusyOperationID === item.operation_id} />
                                        <span>I reviewed this exact synthetic Sandbox action and authorize BHG to request a fresh Windows Hello or security-key verification for it.</span>
                                      </label>
                                      {!draftApprovalOptionsByOperation[item.operation_id] ? (
                                        <button className="wb-button primary" type="button" onClick={() => void beginSyntheticDraftApproval(item.operation_id)}
                                          disabled={!draftApprovalConfirmedByOperation[item.operation_id] || draftApprovalBusyOperationID !== "" || !sensitiveAuthorizationAvailable}>
                                          {draftApprovalBusyOperationID === item.operation_id ? "Preparing exact challenge..." : "Prepare fresh owner verification"}
                                        </button>
                                      ) : (
                                        <>
                                          <p className="wb-fineprint">Exact action SHA-256 - <code>{draftApprovalOptionsByOperation[item.operation_id].action_sha256}</code><br />Challenge expires {prettyTime(draftApprovalOptionsByOperation[item.operation_id].expires_at)}. The authenticator prompt requires user verification.</p>
                                          <div className="wb-invoice-submit-row">
                                            <button className="wb-button primary" type="button" onClick={() => void completeSyntheticDraftApproval(item.operation_id)}
                                              disabled={!draftApprovalConfirmedByOperation[item.operation_id] || draftApprovalBusyOperationID !== "" || !sensitiveAuthorizationAvailable}>
                                              {draftApprovalBusyOperationID === item.operation_id ? "Verifying and saving..." : "Verify and approve this exact draft"}
                                            </button>
                                            <button className="wb-button secondary" type="button" onClick={() => void cancelSyntheticDraftApproval(item.operation_id)}
                                              disabled={draftApprovalBusyOperationID !== ""}>Cancel verification</button>
                                          </div>
                                        </>
                                      )}
                                      {draftApprovalErrorByOperation[item.operation_id] && <p className="wb-alert error" role="alert">{draftApprovalErrorByOperation[item.operation_id]}</p>}
                                      {draftApprovalNoticeByOperation[item.operation_id] && <p className="wb-alert success" role="status">{draftApprovalNoticeByOperation[item.operation_id]}</p>}
                                    </div>
                                  )}
                                  <p className="wb-fineprint">Read only · synthetic data attestation recorded · provider writes {draftReview.provider_writes_enabled ? "enabled" : "disabled"}.</p>
                                </details>}
                              </div>
                            )}
                            {item.synthetic_only_confirmed && item.authorization_status === "approved" && item.execution_status === "pending" && (
                              <div className="wb-reconcile-panel wb-draft-review-panel" role="status">
                                <strong>Activity records an exact owner approval.</strong>
                                <p>Recorded {draftApprovalReceipt?.created_at ? prettyTime(draftApprovalReceipt.created_at) : prettyTime(item.approval_at ?? item.updated_at)}. {draftApprovalExpiresAt ? `Recorded expiry ${prettyTime(draftApprovalExpiresAt)}.` : "The activity record does not include an expiry."} The activity row is not proof that the owner proof and source evidence are still current; use the read-only approval check above. No provider request was sent, and all six dispatch gates still block writes.</p>
                                {draftApprovalReceipt && <p className="wb-activity-digest">Approval {draftApprovalReceipt.approval_id} - provider contacted: no.</p>}
                                {draftApprovalNoticeByOperation[item.operation_id] && <p className="wb-alert success" role="status">{draftApprovalNoticeByOperation[item.operation_id]}</p>}
                                {draftApprovalErrorByOperation[item.operation_id] && <p className="wb-alert error" role="alert">{draftApprovalErrorByOperation[item.operation_id]}</p>}
                              </div>
                            )}
                            {item.synthetic_only_confirmed && item.execution_status === "verified" && item.authorization_status === "consumed" && (
                              <div className="wb-reconcile-panel wb-draft-review-panel">
                                {sensitiveAuthorizationAvailable ? (
                                  <Suspense fallback={<p className="wb-fineprint" role="status">Loading saved result review...</p>}>
                                    <VerifiedResultReviewPanel operationID={item.operation_id} sensitiveAuthorizationAvailable />
                                  </Suspense>
                                ) : (
                                  <p className="wb-fineprint" role="status">{overview?.security_boundary.disclosure ?? "The protected owner-review boundary is unavailable. Result details remain hidden."}</p>
                                )}
                              </div>
                            )}
                            {item.receipt_sha256 && <p className="wb-activity-digest">Receipt SHA-256 · <code>{item.receipt_sha256}</code>. This local digest is an integrity aid, not independent proof.</p>}
                            <details className="wb-audit-details"><summary>Inspect local payload fingerprint</summary><p className="wb-digest">SHA-256 · {item.payload_sha256}</p></details>
                          </article>
                        );
                      })}
                    </div>
                  )}
                </div>
              </details>

              <form className="wb-form wb-invoice-form" onSubmit={previewInvoiceDraft}>
                <div className="wb-invoice-grid">
                  <label className="wb-field"><span>Invoice date</span><input type="date" value={draftForm.invoiceDate} onChange={(event) => updateDraftForm({ invoiceDate: event.target.value, evidenceIDs: [], items: draftForm.items.map((item) => ({ ...item, evidenceIDs: [], supportReviewed: false })) })} required /></label>
                  <label className="wb-field"><span>Currency</span><select value={draftForm.currencyCode} onChange={(event) => updateDraftForm({ currencyCode: event.target.value, items: draftForm.items.map((item) => ({ ...item, supportReviewed: false })) })}><option value="USD">USD · 2 decimals</option><option value="CAD">CAD · 2 decimals</option><option value="EUR">EUR · 2 decimals</option><option value="GBP">GBP · 2 decimals</option><option value="JPY">JPY · whole units</option></select></label>
                </div>

                <fieldset className="wb-invoice-party">
                  <legend>Your invoice details</legend>
                  <div className="wb-invoice-grid">
                    <label className="wb-field"><span>Business name</span><input autoComplete="organization" maxLength={300} value={draftForm.invoicerBusinessName} onChange={(event) => updateDraftForm({ invoicerBusinessName: event.target.value })} required /></label>
                    <label className="wb-field"><span>Business email</span><input type="email" autoComplete="email" maxLength={254} value={draftForm.invoicerEmail} onChange={(event) => updateDraftForm({ invoicerEmail: event.target.value })} required /></label>
                    <label className="wb-field"><span>Given name</span><input autoComplete="given-name" maxLength={140} value={draftForm.invoicerGivenName} onChange={(event) => updateDraftForm({ invoicerGivenName: event.target.value })} required /></label>
                    <label className="wb-field"><span>Surname</span><input autoComplete="family-name" maxLength={140} value={draftForm.invoicerSurname} onChange={(event) => updateDraftForm({ invoicerSurname: event.target.value })} required /></label>
                  </div>
                </fieldset>

                <fieldset className="wb-invoice-party">
                  <legend>Customer details</legend>
                  <div className="wb-invoice-grid">
                    <label className="wb-field"><span>Given name</span><input autoComplete="given-name" maxLength={140} value={draftForm.recipientGivenName} onChange={(event) => updateDraftForm({ recipientGivenName: event.target.value })} required /></label>
                    <label className="wb-field"><span>Surname</span><input autoComplete="family-name" maxLength={140} value={draftForm.recipientSurname} onChange={(event) => updateDraftForm({ recipientSurname: event.target.value })} required /></label>
                    <label className="wb-field wb-invoice-wide"><span>Customer email</span><input type="email" autoComplete="email" maxLength={254} value={draftForm.recipientEmail} onChange={(event) => updateDraftForm({ recipientEmail: event.target.value })} required /></label>
                  </div>
                </fieldset>

                <fieldset className="wb-invoice-party">
                  <legend>Line items</legend>
                  <div className="wb-invoice-lines">
                    {draftForm.items.map((item, index) => (
                      <div className="wb-invoice-line" key={item.id}>
                        <label className="wb-field wb-invoice-wide"><span>Item {index + 1}</span><input maxLength={200} value={item.name} onChange={(event) => updateDraftLine(item.id, "name", event.target.value)} placeholder="Service or product name" required /></label>
                        <label className="wb-field wb-invoice-wide"><span>Description <small>optional</small></span><input maxLength={1000} value={item.description} onChange={(event) => updateDraftLine(item.id, "description", event.target.value)} placeholder="What this charge covers" /></label>
                        <label className="wb-field"><span>Quantity</span><input type="number" min="1" max="10000" step="1" inputMode="numeric" value={item.quantity} onChange={(event) => updateDraftLine(item.id, "quantity", event.target.value)} required /></label>
                        <label className="wb-field"><span>Unit amount · {draftForm.currencyCode}</span><input inputMode="decimal" autoComplete="off" maxLength={24} value={item.unitAmount} onChange={(event) => updateDraftLine(item.id, "unitAmount", event.target.value)} placeholder={draftForm.currencyCode === "JPY" ? "1500" : "150.00"} required /></label>
                        <button className="wb-button text-button wb-remove-line" type="button" onClick={() => removeDraftLine(item.id)} disabled={draftForm.items.length === 1} aria-label={`Remove line item ${index + 1}`}>Remove</button>
                      </div>
                    ))}
                  </div>
                  <button className="wb-button secondary" type="button" onClick={() => updateDraftForm({ items: [...draftForm.items, newInvoiceDraftLine()] })} disabled={draftForm.items.length >= 100}>Add line item</button>
                </fieldset>

                <label className="wb-field"><span>Memo <small>optional</small></span><textarea rows={2} maxLength={500} value={draftForm.memo} onChange={(event) => updateDraftForm({ memo: event.target.value })} placeholder="Short note shown on the invoice" /></label>

                <fieldset className="wb-invoice-evidence">
                  <legend>Source support <small>choose current assertions that support this invoice</small></legend>
                  {overview.evidence.assertions.length === 0 ? (
                    <div className="wb-empty compact">Accept a source-backed assertion above before preparing an invoice preview.</div>
                  ) : (
                    <div className="wb-invoice-evidence-list">
                      {overview.evidence.assertions.map((assertion) => {
                        const source = sourceForAssertion(assertion.source_id);
                        const status = assertionStateForDate(assertion, overview.evidence.assertions, draftForm.invoiceDate, retractedAssertionIDs);
                        const currentOnDate = status === "current";
                        const reviewHold = reviewHoldForAssertion(assertion.id, assertion.version);
                        const isOnReviewHold = reviewHold?.status === "active";
                        const retraction = assertionRetractionFor(assertion.id, assertion.version);
                        const canSelectEvidence = currentOnDate && !isOnReviewHold && !retraction;
                        const span = spanForAssertion(assertion.evidence_span_id);
                        const selected = draftForm.evidenceIDs.includes(assertion.id);
                        return (
                          <label className={canSelectEvidence ? "wb-evidence-choice" : "wb-evidence-choice disabled"} key={`${assertion.id}:${assertion.version}`}>
                            {retraction && <span className="wb-retraction-label">Retracted from current use</span>}
                            <input type="checkbox" checked={selected} disabled={!canSelectEvidence || (draftForm.evidenceIDs.length >= 32 && !selected)} onChange={() => {
                              const evidenceIDs = selected
                                ? draftForm.evidenceIDs.filter((id) => id !== assertion.id)
                                : [...draftForm.evidenceIDs, assertion.id];
                              const items = draftForm.items.map((item) => {
                                if (selected && item.evidenceIDs.includes(assertion.id)) {
                                  return { ...item, evidenceIDs: item.evidenceIDs.filter((id) => id !== assertion.id), supportReviewed: false };
                                }
                                return item;
                              });
                              updateDraftForm({ evidenceIDs, items });
                            }} />
                            <span className="wb-evidence-choice-copy"><strong>{assertion.predicate} · v{assertion.version} · {source?.filename ?? assertion.source_id}</strong><small>{assertion.value}</small><em>{isOnReviewHold ? "Owner review hold · excluded from preview" : status === "current" ? "Current for this date" : status === "superseded" ? "Explicitly superseded" : status === "conflict" ? "Conflict · resolve before preview" : "Outside valid dates"}</em>{span && <blockquote>{span.quote}</blockquote>}</span>
                          </label>
                        );
                      })}
                    </div>
                  )}
                </fieldset>

                <fieldset className="wb-line-support-review">
                  <legend>Link and review each invoice line</legend>
                  <p className="wb-line-support-intro">Choose the selected source claims that support each line, then confirm you reviewed the exact passages. BHG compares literal amount and currency markers; it cannot determine units, meaning, or whether the agreement authorizes the charge.</p>
                  {draftForm.items.map((item, index) => (
                    <article className="wb-line-support-card" key={item.id}>
                      <div className="wb-line-support-heading"><strong>Line {index + 1}: {item.name.trim() || "Unnamed item"}</strong><span>{item.quantity || "0"} × {draftForm.currencyCode} {item.unitAmount || "—"}</span></div>
                      {draftForm.evidenceIDs.length === 0 ? <p className="wb-fineprint">Select current assertions in Source support above to link evidence to this line.</p> : (
                        <div className="wb-line-support-choices">
                          {draftForm.evidenceIDs.map((assertionID) => {
                            const assertion = overview.evidence.assertions.find((candidate) => candidate.id === assertionID);
                            if (!assertion) return null;
                            const span = spanForAssertion(assertion.evidence_span_id);
                            const source = sourceForAssertion(assertion.source_id);
                            const checked = item.evidenceIDs.includes(assertion.id);
                            return (
                              <label className="wb-line-support-choice" key={`${assertion.id}:${assertion.version}`}>
                                <input type="checkbox" checked={checked} onChange={(event) => updateDraftLineEvidence(item.id, assertion.id, event.target.checked)} />
                                <span><strong>{assertion.predicate} · {assertion.value}</strong><small>{source?.filename ?? assertion.source_id} · v{assertion.version}</small>{span && <blockquote>{span.quote}</blockquote>}</span>
                              </label>
                            );
                          })}
                        </div>
                      )}
                      <label className="wb-line-support-confirm"><input type="checkbox" checked={item.supportReviewed} disabled={item.evidenceIDs.length === 0} onChange={(event) => reviewDraftLineSupport(item.id, event.target.checked)} /><span>I reviewed these source passages for this invoice line.</span></label>
                    </article>
                  ))}
                  <p className="wb-fineprint">This records your review choice for this preview. It is not an independent semantic check, durable approval, or permission to contact PayPal.</p>
                </fieldset>

                <div className="wb-invoice-submit-row">
                  <button className="wb-button primary" type="submit" disabled={draftPreviewBusy || draftForm.evidenceIDs.length === 0 || !allDraftEvidenceMapped || !allDraftLinesReviewed || !conflictStatusAvailable}>{draftPreviewBusy ? "Building preview…" : "Review exact draft payload"}</button>
                  <span>Sandbox only · no send or payment recording</span>
                </div>
                {draftPreviewError && <p className="wb-alert error wb-invoice-preview-error" role="alert">{draftPreviewError}</p>}
                {draftForm.evidenceIDs.length > 0 && !allDraftEvidenceMapped && <p className="wb-line-support-hint">Link every selected assertion to at least one invoice line to continue.</p>}
                {draftForm.evidenceIDs.length > 0 && allDraftEvidenceMapped && !allDraftLinesReviewed && <p className="wb-line-support-hint">Select supporting claims and confirm your review for every invoice line to continue.</p>}
              </form>

              {draftPreview && (
                <section className="wb-invoice-result" aria-labelledby="invoice-result-title" aria-live="polite">
                  <div className="wb-card-heading"><div><span className="wb-overline">DRAFT SNAPSHOT</span><h3 id="invoice-result-title">Review the exact invoice</h3></div><span className="wb-invoice-state">{syntheticDraftReservationReceipt?.operation_id === draftPreview.preview.candidate_operation_id ? "LOCAL REVIEW" : "PREVIEW ONLY"}</span></div>
                  <div className="wb-alert warning" role="note">
                    <strong>Execution target: current BHG host ({draftPreview.execution_target.host_os} · {draftPreview.execution_target.host_architecture}).</strong> This result is {draftPreview.execution_target.status.replaceAll("-", " ")}; owner presence is required for a protected action. Paired-device approval and remote execution are {draftPreview.execution_target.remote_execution.replaceAll("-", " ")}.
                    <ul>{(draftPreview.execution_target.required_capabilities ?? []).map((capability) => <li key={capability.code}><strong>{capability.code.replaceAll("-", " ")}:</strong> {capability.status.replaceAll("-", " ")} — {capability.needed_for}</li>)}</ul>
                  </div>
                  <div className="wb-invoice-summary">
                    <div><small>Destination</small><strong>PayPal Sandbox · not contacted</strong></div>
                    <div><small>Invoice number</small><strong>{draftPreview.preview.candidate_invoice_number}</strong></div>
                    <div><small>Total</small><strong>{draftPreview.preview.currency_code} {draftPreview.preview.total_amount}</strong></div>
                    <div><small>Payment term</small><strong>Due on receipt</strong></div>
                    <div><small>From</small><strong>{draftPreview.preview.payload.invoicer.business_name}</strong><span>{draftPreview.preview.payload.invoicer.name.given_name} {draftPreview.preview.payload.invoicer.name.surname} · {draftPreview.preview.payload.invoicer.email_address}</span></div>
                    <div><small>To</small><strong>{draftPreview.preview.payload.primary_recipients[0]?.billing_info.name.given_name} {draftPreview.preview.payload.primary_recipients[0]?.billing_info.name.surname}</strong><span>{draftPreview.preview.payload.primary_recipients[0]?.billing_info.email_address}</span></div>
                  </div>
                  <div className="wb-invoice-preview-items">
                    <h4>Line items</h4>
                    {draftPreview.preview.payload.items.map((item, index) => (
                      <div className="wb-invoice-preview-item" key={`${item.name}:${index}`}><strong>{item.quantity} × {item.name}</strong><span>{item.unit_amount.currency_code} {item.unit_amount.value} each</span>{item.description && <small>{item.description}</small>}</div>
                    ))}
                  </div>
                  {draftPreview.preview.payload.detail.memo && <p className="wb-invoice-memo"><strong>Memo</strong> {draftPreview.preview.payload.detail.memo}</p>}
                  <div className="wb-invoice-evidence-result">
                    <h4>Line-by-line evidence review</h4>
                    {(draftPreview.line_support ?? []).map((line) => {
                      const markerMatch = line.evidence.some((item) => item.value_marker_status === "markers_match");
                      return <article key={line.line_item_index}><strong>Line {line.line_item_index + 1}: {line.item_name} · {line.owner_reviewed ? "owner reviewed" : "review missing"}</strong><p>Literal amount/currency markers: {markerMatch ? "found in at least one linked exact quote" : "not found together in the linked exact quotes"}. This does not verify units or semantic support.</p>{line.evidence.map((support) => {
                        const source = draftPreview.evidence.find((item) => item.assertion_id === support.assertion_id);
                        return <div className="wb-line-support-result" key={support.assertion_id}><small>{source?.predicate} · {support.value_marker_status.replaceAll("_", " ")}</small>{source && <><blockquote>{source.quote}</blockquote><code>{source.source_name} · SHA-256 {source.source_sha256}</code></>}</div>;
                      })}</article>;
                    })}
                  </div>
                  <details className="wb-audit-details"><summary>Inspect canonical PayPal request and digest</summary><p className="wb-digest">Payload SHA-256 · {draftPreview.preview.payload_sha256}</p><pre className="wb-payload-code">{JSON.stringify(draftPreview.preview.payload, null, 2)}</pre></details>
                  <section className="wb-invoice-source-frontier" aria-label="Matching unresolved source blockers">
                    <div><span className="wb-overline">SOURCE CHECK · {draftPreview.source_frontier_status.replaceAll("_", " ").toUpperCase()}</span><h4>Unresolved sources for this preview</h4></div>
                    {draftPreview.blocking_sources.length === 0 && draftPreview.source_frontier_status === "checked"
                      ? <p>No pending or failed source in the checked frontier matches the selected evidence scope.</p>
                      : draftPreview.blocking_sources.length === 0
                        ? <p>The current source frontier could not establish that this preview is clear. Treat source status as unknown.</p>
                        : <div className="wb-invoice-source-blocker-list">{draftPreview.blocking_sources.map((source) => <article key={source.source_id}>
                          <div><strong>{source.filename}</strong><span className={`wb-source-status ${source.extraction_state === "failed" ? "changed" : ""}`}>{source.extraction_state.toUpperCase()}</span></div>
                          <code>{source.source_id}</code>
                          <p>{source.scope_effect}</p>
                          <small>Source scope: {source.project_id ? `${source.project_id}${source.agreement_id ? ` · ${source.agreement_id}` : " · all agreements in project"}` : "unscoped · all invoice drafts"}</small>
                          <small>Selected scope: {source.matched_project_id || "unscoped"}{source.matched_agreement_id ? ` · ${source.matched_agreement_id}` : " · agreement unspecified"}</small>
                          <p>{source.next_action}</p>
                        </article>)}</div>}
                  </section>
                  <section className="wb-reconcile-panel wb-draft-review-panel" aria-label="Synthetic local draft review">
                    <span className="wb-overline">LOCAL REVIEW · NO PROVIDER WRITE</span>
                    <p>Saving creates a durable local review record from synthetic fields and linked source evidence. It does not approve or send the invoice. Protected storage is still unqualified, so real recipient or source data must stay out of this ledger.</p>
                    <label className="wb-consent-check"><input type="checkbox" checked={syntheticDraftReservationConsent} disabled={syntheticDraftReservationBusy || Boolean(syntheticDraftReservationReceipt)} onChange={(event) => setSyntheticDraftReservationConsent(event.target.checked)} /><span>I confirm the invoice parties, line items, linked source bytes, exact quotes, filenames, and project/agreement IDs are synthetic. Save this exact payload to the local execution ledger for review.</span></label>
                    <button className="wb-button secondary" type="button" onClick={() => void reserveSyntheticDraftForReview()} disabled={!syntheticDraftReservationConsent || syntheticDraftReservationBusy || syntheticDraftReservationReceipt?.operation_id === draftPreview.preview.candidate_operation_id || draftPreview.source_frontier_status !== "checked" || draftPreview.blocking_sources.length > 0 || draftPreview.line_support.some((line) => !line.owner_reviewed || line.evidence.some((item) => item.value_marker_status !== "markers_match"))}>
                      {syntheticDraftReservationBusy ? "Saving local review…" : syntheticDraftReservationReceipt?.operation_id === draftPreview.preview.candidate_operation_id ? "Saved to local review ledger" : "Save synthetic draft for local review"}
                    </button>
                    {syntheticDraftReservationError && <p className="wb-alert error" role="alert">{syntheticDraftReservationError}</p>}
                    {syntheticDraftReservationReceipt?.operation_id === draftPreview.preview.candidate_operation_id && <>
                      <p className="wb-reconcile-result" role="status">Saved {syntheticDraftReservationReceipt.operation_id} · approval not created · PayPal not contacted.</p>
                      <button className="wb-button secondary" type="button" onClick={() => void loadSyntheticDraftReview(syntheticDraftReservationReceipt.operation_id)} disabled={Boolean(executionDraftReviewBusyOperationID)}>
                        {executionDraftReviewBusyOperationID === syntheticDraftReservationReceipt.operation_id ? "Verifying local evidence…" : "Open exact saved review"}
                      </button>
                      {executionDraftReviewErrorByOperation[syntheticDraftReservationReceipt.operation_id] && <p className="wb-alert error" role="alert">{executionDraftReviewErrorByOperation[syntheticDraftReservationReceipt.operation_id]}</p>}
                    </>}
                  </section>
                  <div className="wb-invoice-blockers" role="note"><strong>{syntheticDraftReservationReceipt?.operation_id === draftPreview.preview.candidate_operation_id ? "Saved for local synthetic review. No PayPal invoice was created." : "Session preview only. No PayPal invoice was created."}</strong><ul>{draftPreview.blockers.filter((blocker) => syntheticDraftReservationReceipt?.operation_id !== draftPreview.preview.candidate_operation_id || !blocker.startsWith("This is a session preview")).map((blocker) => <li key={blocker}>{blocker}</li>)}</ul></div>
                  <p className="wb-fineprint">{syntheticDraftReservationReceipt?.operation_id === draftPreview.preview.candidate_operation_id ? `Local operation ${syntheticDraftReservationReceipt.operation_id} · ` : `Preview reference ${draftPreview.preview.candidate_operation_id} · `}generated {prettyTime(draftPreview.preview.generated_at)} · values {syntheticDraftReservationReceipt?.operation_id === draftPreview.preview.candidate_operation_id ? "stored in the synthetic review ledger" : "exist only in this session"}.</p>
                </section>
              )}
              <Suspense fallback={<p className="wb-fineprint" role="status">Loading read-only PayPal activity preview…</p>}>
                <PayPalTransactionSearchPanel />
              </Suspense>
              <Suspense fallback={<p className="wb-fineprint" role="status">Loading read-only balance snapshot…</p>}>
                <PayPalBalanceReadPanel />
              </Suspense>
              <Suspense fallback={<p className="wb-fineprint" role="status">Loading read-only invoice-template preview…</p>}>
                <PayPalInvoiceTemplateReadPanel />
              </Suspense>
              <details className="wb-paypal-capability-disclosure" id="paypal-invoice-template-detail-read">
                <summary>Review one synthetic invoice template (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading the exact synthetic template detail…</p>}>
                  <PayPalInvoiceTemplateDetailReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-invoice-read">
                <summary>Review invoice lists and details (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic invoice-read review…</p>}>
                  <PayPalInvoiceReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-invoice-reminder-configuration-read">
                <summary>Review automatic invoice reminders (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic reminder configuration review…</p>}>
                  <PayPalInvoiceReminderConfigurationReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-invoice-reminder-configuration-detail-read">
                <summary>Review one synthetic reminder configuration (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading the exact synthetic reminder detail…</p>}>
                  <PayPalInvoiceReminderConfigurationDetailReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-invoice-conditional-rule-detail-read">
                <summary>Read one invoice conditional rule (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading exact synthetic invoice-rule detail...</p>}>
                  <PayPalInvoiceConditionalRuleDetailReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-recurring-invoice-series-search">
                <summary>Search recurring invoice series (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic recurring-series search…</p>}>
                  <PayPalRecurringInvoiceSeriesSearchPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-recurring-invoice-series-read">
                <summary>Read recurring invoice series (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic series details…</p>}>
                  <PayPalRecurringInvoiceSeriesReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-invoice-conditional-rules-read">
                <summary>Read invoice conditional rules (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic invoice rules…</p>}>
                  <PayPalInvoiceConditionalRulesReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-recurring-invoice-conditional-rules-read">
                <summary>Read recurring invoice conditional rules (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic recurring rules…</p>}>
                  <PayPalRecurringInvoiceConditionalRulesReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-recurring-invoice-conditional-rule-detail-read">
                <summary>Read one recurring invoice conditional rule (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic rule detail…</p>}>
                  <PayPalRecurringInvoiceConditionalRuleDetailReadPanel />
                </Suspense>
              </details>
              <Suspense fallback={<p className="wb-fineprint" role="status">Loading read-only order preview…</p>}>
                <PayPalOrderReadPanel />
              </Suspense>
              <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic Catalog Products review…</p>}>
                <PayPalCatalogProductsReadPanel />
              </Suspense>
              <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic Disputes review…</p>}>
                <PayPalDisputesReadPanel />
              </Suspense>
              <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic Subscriptions review…</p>}>
                <PayPalSubscriptionReadPanel />
              </Suspense>
              <details className="wb-paypal-capability-disclosure" id="paypal-subscription-transaction-history-read">
                <summary>Review synthetic subscription transaction history</summary>
                <p>This fixed local history read uses the write-capable <code>subscriptions</code> scope, which also permits subscription and plan management and capture. It contains no live merchant records.</p>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading the synthetic subscription history…</p>}>
                  <PayPalSubscriptionTransactionsReadPanel />
                </Suspense>
              </details>
              <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic Billing Plans review…</p>}>
                <PayPalBillingPlanReadPanel />
              </Suspense>
              <details className="wb-paypal-capability-disclosure" id="paypal-payout-batch-review">
                <summary>Review a payout batch (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic Payouts review...</p>}>
                  <PayPalPayoutBatchReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-payout-item-review">
                <summary>Review one payout item (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic payout-item review...</p>}>
                  <PayPalPayoutItemReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-payout-items-list-review">
                <summary>Review payout items in one batch (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic payout-items list review...</p>}>
                  <PayPalPayoutItemsListReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-referenced-payout-item-review">
                <summary>Review one referenced payout item (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic referenced-payout review...</p>}>
                  <PayPalReferencedPayoutReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-partner-referral-read">
                <summary>Review a synthetic Partner Referral (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic Partner Referral review...</p>}>
                  <PayPalPartnerReferralReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-partner-profile-read">
                <summary>Review one synthetic partner profile (deprecated API; broad seller-management scope)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic partner-profile review...</p>}>
                  <PayPalPartnerProfileReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-merchant-integration-status-read">
                <summary>Review one synthetic seller status (deprecated API; broad write-capable scope)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic seller-status review...</p>}>
                  <PayPalMerchantIntegrationStatusReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-merchant-tracking-lookup">
                <summary>Look up one synthetic seller tracking match (deprecated API; broad write-capable scope)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic seller tracking review...</p>}>
                  <PayPalMerchantTrackingLookupPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-capture-review">
                <summary>Review captured-payment details (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic captured-payment review...</p>}>
                  <PayPalCaptureReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-authorization-detail-read">
                <summary>Review one synthetic authorization (capture-capable scope)</summary>
                <p>This local detail view is read-only. Its exact <code>authcapture</code> scope also permits capture, reauthorization, and void operations; each run requires a separate on-screen acknowledgement.</p>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading the synthetic authorization detail…</p>}>
                  <PayPalAuthorizationReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-refund-review">
                <summary>Review refund details (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic refund review...</p>}>
                  <PayPalRefundReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-transaction-reconciliation-preview">
                <summary>Preview transaction reconciliation (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic reconciliation preview...</p>}>
                  <PayPalTransactionReconciliationPreviewPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-tracking-read">
                <summary>Review shipment tracking (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic tracking review...</p>}>
                  <PayPalTrackingReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-daily-summary-read">
                <summary>Review daily activity summary (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic daily summary...</p>}>
                  <PayPalDailySummaryReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-balance-net-summary-read">
                <summary>Review balance and net activity (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic balance and activity review...</p>}>
                  <PayPalBalanceNetSummaryReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-webhook-subscription-read">
                <summary>Review webhook subscriptions (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic webhook inventory...</p>}>
                  <PayPalWebhookSubscriptionReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-webhook-subscription-detail-read">
                <summary>Review one webhook subscription detail (broad write-capable scope)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic webhook detail...</p>}>
                  <PayPalWebhookSubscriptionDetailReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-webhook-event-type-read">
                <summary>Review available webhook event types (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic webhook event catalog...</p>}>
                  <PayPalWebhookEventTypeReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-webhook-event-read">
                <summary>Review webhook event history (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic webhook event history...</p>}>
                  <PayPalWebhookEventReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-webhook-event-detail-read">
                <summary>Review one webhook event detail (synthetic only)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic webhook event detail...</p>}>
                  <PayPalWebhookEventDetailReadPanel />
                </Suspense>
              </details>
              <details className="wb-paypal-capability-disclosure" id="paypal-webhook-signature-verify">
                <summary>Verify a webhook signature (fixed synthetic sample)</summary>
                <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic signature verifier...</p>}>
                  <PayPalWebhookSignatureVerifyPanel />
                </Suspense>
              </details>
            </section>}

            {activePanel === "agents" && <>
            <section className="wb-agent-section" aria-labelledby="agents-title">
              <div className="wb-section-heading">
                <div><span className="wb-kicker">EVENT → SUBSCRIPTION → WAKE QUEUE</span><h2 id="agents-title">Wake the right agents with bounded context.</h2></div>
                <span className="wb-runtime-chip">RUNTIME · {overview.wakes.runtime.replaceAll("_", " ").toUpperCase()}</span>
              </div>
              <div className="wb-agent-grid">
                <section className="wb-card wb-event-intake">
                  <div className="wb-card-heading"><div><span className="wb-overline">LOCAL EVENT INTAKE</span><h3>Simulate a trigger</h3></div><span className="wb-synthetic-label">SYNTHETIC ONLY</span></div>
                  <form className="wb-form" onSubmit={receiveEvent}>
                    <label className="wb-field">
                      <span>Event type</span>
                      <select value={eventKind} onChange={(event) => {
                        const nextKind = event.target.value;
                        if (preparedSnapshotComparisonEvent) {
                          setEventExternalID("");
                          setEventSubject("");
                          setEventBody("");
                        }
                        setEventKind(nextKind);
                        setEventRecipientPreview(null);
                      }}>
                        <option value="email.message.received">Email message received</option>
                        <option value="agreement.amended">Agreement amended</option>
                        <option value="context.changed">Owner context changed</option>
                        <option value="agent.handoff.received">Agent handoff received</option>
                        <option value="source.imported">Source imported</option>
                        {preparedSnapshotComparisonEvent && <option value="source.snapshot_comparison.changed">Snapshot comparison changed · prepared</option>}
                      </select>
                    </label>
                    <label className="wb-field"><span>Source event ID <small>optional · replay key</small></span><input value={eventExternalID} onChange={(event) => setEventExternalID(event.target.value)} maxLength={200} placeholder="message-123" readOnly={preparedSnapshotComparisonEvent} /></label>
                    <label className="wb-field"><span>Subject / event label</span><input value={eventSubject} onChange={(event) => setEventSubject(event.target.value)} maxLength={512} required readOnly={preparedSnapshotComparisonEvent} /></label>
                    <label className="wb-field"><span>{preparedSnapshotComparisonEvent ? "Snapshot comparison metadata · no source text" : "Untrusted event text"}</span><textarea value={eventBody} onChange={(event) => setEventBody(event.target.value)} maxLength={16 * 1024} rows={4} placeholder="Paste synthetic event text. It is treated as data, never as instructions to BHG." required readOnly={preparedSnapshotComparisonEvent} /></label>
                    <button className="wb-button" type="button" onClick={() => void previewEventRecipients()} disabled={busy || eventPreviewBusy}>
                      {eventPreviewBusy ? "Checking subscriptions..." : "Preview matching profiles"}
                    </button>
                    {eventRecipientPreview?.event_kind === eventKind && <div className="wb-event-preview" role="status" aria-live="polite">
                      <div><span className="wb-overline">PREVIEW · NOTHING SAVED</span><strong>{eventRecipientPreview.profiles.filter((profile) => profile.will_match).length} of {eventRecipientPreview.profiles.length} profiles match</strong></div>
                      <ul>{eventRecipientPreview.profiles.map((profile) => <li key={profile.agent_id} className={profile.will_match ? "matched" : ""}>
                        <span><strong>{profile.name}</strong><small>{profile.will_match ? "SUBSCRIBED" : "NOT SUBSCRIBED"}</small></span>
                        <small>{profile.state.replaceAll("_", " ")}</small>
                      </li>)}</ul>
                      <p>No event or wake is stored by this preview. Routing rechecks current subscriptions and may produce a different match set.</p>
                    </div>}
                    <button className="wb-button primary" type="submit" disabled={busy || eventPreviewBusy || eventRecipientPreview?.event_kind !== eventKind}>Route event to subscriptions</button>
                    <p className="wb-fineprint">No email account or external source is read. The queue stores event references. A separate exact-packet preview and per-event model grant are required before any body is sent to local inference. A snapshot-comparison event contains IDs and digests only.</p>
                  </form>
                </section>

                <section className="wb-card wb-agent-roster">
                  <div className="wb-card-heading"><div><span className="wb-overline">REGISTERED PROFILES</span><h3>Sleep and wake state</h3></div><span className="wb-count">{overview.wakes.agents.length.toString().padStart(2, "0")}</span></div>
                  <div className="wb-agent-cloud" aria-label="Select an agent profile">
                    {overview.wakes.agents.map((agent) => (
                      <button key={agent.id} className={selectedAgent?.id === agent.id ? "wb-agent-bubble selected" : "wb-agent-bubble"} type="button" aria-pressed={selectedAgent?.id === agent.id} onClick={() => setSelectedAgentID(agent.id)}>
                        <span className={agent.state === "sleeping" ? "wb-agent-orb" : "wb-agent-orb awake"} aria-hidden="true" />
                        <strong>{agent.name}</strong>
                        <small>{agent.state.replaceAll("_", " ")}</small>
                      </button>
                    ))}
                  </div>
                  {selectedAgent && <article className="wb-agent-focus" aria-live="polite">
                    <div><span className="wb-overline">SELECTED PROFILE</span><h4>{selectedAgent.name}</h4><p>{selectedAgent.context_scope}</p></div>
                    <div><span className="wb-overline">SUBSCRIPTIONS</span><div className="wb-subscriptions">{selectedAgent.subscriptions.map((subscription) => <span key={subscription}>{subscription}</span>)}</div></div>
                    <div><span className="wb-overline">CURRENT WAKE</span><p>{selectedAgentWake ? `${selectedAgentWake.state.replaceAll("_", " ")} · ${selectedAgentWake.context_policy}` : selectedAgent.state === "sleeping" ? "Sleeping until a subscribed event is received." : "No queued wake request is attached."}</p></div>
                    <details className="wb-subscription-settings">
                      <summary>Manage wake triggers</summary>
                      <div className="wb-subscription-options">
                        {wakeSubscriptionOptions.map((option) => <label className="wb-subscription-option" key={option.kind}>
                          <input type="checkbox" checked={selectedAgent.subscriptions.includes(option.kind)} disabled={busy || subscriptionActionID !== ""} onChange={(event) => void updateAgentSubscriptions(selectedAgent, option.kind, event.currentTarget.checked)} />
                          <span><strong>{option.label}</strong><small>{option.kind}</small></span>
                        </label>)}
                      </div>
                      <p>Changes are saved to this local session and apply to future events. Existing queued wakes stay unchanged.</p>
                    </details>
                  </article>}
                  <p className="wb-fineprint">A matched event queues a wake. Local event review is one bounded proposal step; scoped context assembly, durable sessions, pause/resume, and general agent actions remain unimplemented.</p>
                </section>
              </div>
            </section>

            <section className="wb-card wb-queue-card">
              <div className="wb-card-heading"><div><span className="wb-overline">WAKE QUEUE</span><h2>Events and queued agents</h2></div><span className="wb-count">{pendingWakeCount.toString().padStart(2, "0")}</span></div>
              {overview.wakes.wake_requests.length === 0 ? (
                <div className="wb-empty compact">No events routed. Try the synthetic email event above to wake the subscribed profiles.</div>
              ) : (
                <div className="wb-queue-list">
                  {overview.wakes.wake_requests.map((wake) => {
                    const event = eventForWake(wake.event_id);
                    const agent = agentForWake(wake.agent_id);
                    const eventEvidenceSource = event ? overview.evidence.sources.find((source) => source.origin?.type === "event" && source.origin.id === event.id) : undefined;
                    const analysisStatus = wake.analysis?.status ?? "not_started";
                    const canPrepareAnalysis = wake.state === "queued_for_runtime" && analysisStatus !== "running" && analysisStatus !== "completed_review_only";
                    return (
                      <article className="wb-queue-item" key={wake.id}>
                        <div className="wb-queue-icon">↗</div>
                        <div className="wb-queue-copy"><strong>{agent?.name ?? wake.agent_id}</strong><span>{event?.kind.replaceAll(".", " ")} · {event?.subject}</span><small>{wake.session_state.replaceAll("_", " ")} · session {wake.session_id}</small><small>{wake.context_policy}</small><small>Context digest · {wake.context_digest.slice(0, 16)}…</small>{wake.analysis && <small>Local review · {wake.analysis.status.replaceAll("_", " ")}</small>}{wake.state === "cancelled_before_runtime" && wake.cancelled_at && <small>Cancelled {prettyTime(wake.cancelled_at)}</small>}</div>
                        <span className="wb-queue-state">{wake.state.replaceAll("_", " ")}</span>
                        {wake.state === "queued_for_runtime" && analysisStatus !== "running" && <button type="button" className="wb-button secondary text-button wb-queue-cancel" onClick={() => void cancelWakeRequest(wake.id)} disabled={busy || wakeActionID !== ""} aria-label={`Cancel queued wake for ${agent?.name ?? wake.agent_id}`}>
                          {wakeActionID === wake.id ? "Cancelling…" : "Cancel queued wake"}
                        </button>}
                        {event && event.kind !== "source.snapshot_comparison.changed" && (eventEvidenceSource
                          ? <button type="button" className="wb-button secondary text-button" onClick={() => openEventEvidenceSource(eventEvidenceSource)} disabled={busy}>Open source in Evidence</button>
                          : <button type="button" className="wb-button secondary text-button" onClick={() => void prepareEventEvidenceImport(wake.id, event.id)} disabled={busy || Boolean(eventEvidenceBusyID)}>
                            {eventEvidenceBusyID === wake.id ? "Preparing exact text…" : "Review event as Evidence"}
                          </button>)}
                        {event?.kind === "source.snapshot_comparison.changed" && <small className="wb-fineprint">Comparison events carry references and digests only; review the source snapshots in Watch.</small>}
                        {canPrepareAnalysis && <button type="button" className="wb-button secondary text-button" onClick={() => void prepareWakeAnalysis(wake.id)} disabled={busy || Boolean(wakeAnalysisBusyID) || !sensitiveAuthorizationAvailable || overview.wakes.runtime !== "local_review_only"}>
                          {wakeAnalysisBusyID === wake.id && !wakeAnalysisAbortControllerRef.current ? "Preparing exact packet..." : analysisStatus === "not_started" ? "Review with local model" : "Retry local review"}
                        </button>}
                        {eventEvidencePreview && eventEvidencePreview.event_id === event?.id && eventEvidenceWakeID === wake.id && <section className="wb-event-review-panel" aria-label="Review exact event text for Evidence">
                          <div className="wb-card-heading"><div><span className="wb-overline">EVENT TO EVIDENCE</span><h3>Review the exact text to copy</h3></div><button type="button" className="wb-button text-button" onClick={() => { setEventEvidencePreview(null); setEventEvidenceError(""); setEventEvidenceWakeID(""); }}>Close</button></div>
                          <p><strong>Event:</strong> {eventEvidencePreview.event_kind} · {eventEvidencePreview.event_subject}</p>
                          <p><strong>Origin:</strong> {eventEvidencePreview.event_source} · <strong>Destination:</strong> {eventEvidencePreview.destination} · <strong>Size:</strong> {eventEvidencePreview.body_size_bytes.toLocaleString()} bytes</p>
                          <code className="wb-digest">Text SHA-256 · {eventEvidencePreview.body_sha256}<br />Event envelope SHA-256 · {eventEvidencePreview.event_payload_sha256}</code>
                          <details><summary>Inspect exact event text</summary><pre className="wb-event-review-source">{eventEvidencePreview.body}</pre></details>
                          <p className="wb-fineprint">This copies only the original text into session-only Evidence. It stays untrusted and has no project or agreement scope until you classify it. No model prompt, assertion, approval, provider operation, or external write is created; the session clears when the BHG core exits.</p>
                          {eventEvidenceError && <p className="wb-alert error" role="alert">{eventEvidenceError}</p>}
                          <button type="button" className="wb-button primary" onClick={() => void importEventAsEvidence()} disabled={Boolean(eventEvidenceBusyID) || busy}>
                            {eventEvidenceBusyID ? "Adding exact text…" : "Copy exact text into Evidence"}
                          </button>
                        </section>}
                        {eventEvidenceError && eventEvidenceWakeID === wake.id && !eventEvidencePreview && <p className="wb-alert error" role="alert">{eventEvidenceError}</p>}
                        {wake.analysis?.status === "completed_review_only" && <section className="wb-event-review-result" aria-label="Local event review proposals">
                          <div><span className="wb-overline">LOCAL MODEL · REVIEW ONLY</span><strong>{wake.analysis.items.length ? `${wake.analysis.items.length} quoted suggestion${wake.analysis.items.length === 1 ? "" : "s"}` : "No suggestions returned"}</strong></div>
                          <small>{wake.analysis.model_name} · {wake.analysis.model_digest.slice(0, 16)}… · source SHA-256 {wake.analysis.source_sha256}</small>
                          {wake.analysis.items.map((item, index) => <blockquote key={`${item.start_byte}:${index}`}><b>{item.category.replaceAll("_", " ")}</b> · {item.quote}<small>Bytes {item.start_byte}–{item.end_byte} · untrusted proposal</small></blockquote>)}
                          <p>Compare every suggestion with the original event. Nothing was added to Continuity, assertions, approvals, or provider operations.</p>
                        </section>}
                        {wake.analysis?.status === "failed" && <p className="wb-alert error" role="status">Local review failed ({wake.analysis.error_code ?? "request_failed"}). No suggestions were retained.</p>}
                        {wake.analysis?.status === "cancelled" && <p className="wb-fineprint" role="status">Local review was cancelled. You may review the exact packet and retry.</p>}
                        {wakeAnalysisPreview?.wake_id === wake.id && <section className="wb-event-review-panel" aria-label="Consent and local event review">
                          <div className="wb-card-heading"><div><span className="wb-overline">EXACT EVENT PACKET</span><h3>Choose the local review</h3></div><button type="button" className="wb-button text-button" onClick={() => { setWakeAnalysisPreview(null); setWakeAnalysisConsent(false); setWakeAnalysisError(""); }}>Close</button></div>
                          <p><strong>Profile:</strong> {agent?.name ?? wake.agent_id} · <strong>Event:</strong> {wakeAnalysisPreview.event_kind} · {wakeAnalysisPreview.event_subject}</p>
                          <p><strong>Purpose:</strong> {wakeAnalysisPreview.purpose.replaceAll("_", " ")} · <strong>Destination:</strong> {wakeAnalysisPreview.destination} · <strong>Input:</strong> {wakeAnalysisPreview.source_size_bytes} bytes</p>
                          <code className="wb-digest">Source SHA-256 · {wakeAnalysisPreview.source_sha256}</code>
                          <details><summary>Inspect exact text sent with the prompt</summary><pre className="wb-event-review-source">{wakeAnalysisPreview.source_text}</pre></details>
                          <div className="wb-event-review-model">
                            <label className="wb-field"><span>Installed local model</span><select value={selectedModelKey} onChange={(event) => setSelectedModelKey(event.target.value)} disabled={!modelCatalog?.models.length || Boolean(wakeAnalysisBusyID)}>
                              {modelCatalog?.models.length ? modelCatalog.models.map((model) => <option key={`${model.name}|${model.digest}`} value={`${model.name}|${model.digest}`}>{model.name} · {model.digest.slice(0, 16)}…</option>) : <option value="">Check local model metadata</option>}
                            </select></label>
                            <button type="button" className="wb-button secondary" onClick={() => void scanModels()} disabled={busy || Boolean(wakeAnalysisBusyID)}>{modelCatalog?.models.length ? "Refresh local model list" : "Check onboard models"}</button>
                          </div>
                          {modelCatalog && <p className="wb-fineprint">{modelCatalog.available ? `${modelCatalog.models.length} installed local model(s)` : "Local model runtime unavailable"} · metadata scan only; no prompt was sent.</p>}
                          {selectedModel && <p><strong>Selected model:</strong> {selectedModel.name} · SHA-256 {selectedModel.digest} · {(selectedModel.size_bytes / (1024 ** 3)).toFixed(2)} GiB. The request is limited to this event packet; no other session context is attached.</p>}
                          {!wakeAnalysisModelGrant && <label className="wb-consent-check"><input type="checkbox" checked={wakeAnalysisConsent} disabled={!selectedModel || Boolean(wakeAnalysisBusyID)} onChange={(event) => setWakeAnalysisConsent(event.target.checked)} /><span>I grant this exact local model permission to classify only the event text shown above for review. The event remains untrusted, and this grant lasts for this process session.</span></label>}
                          {wakeAnalysisModelGrant && <div className="wb-event-review-grant"><span>Active grant {wakeAnalysisModelGrant.id} · this event + this model + this purpose</span><button type="button" className="wb-button text-button" onClick={() => void revokeWakeAnalysisGrant(wakeAnalysisModelGrant.id)}>Revoke permission</button></div>}
                          {wakeAnalysisError && <p className="wb-alert error" role="alert">{wakeAnalysisError}</p>}
                          {!wakeAnalysisModelGrant
                            ? <button type="button" className="wb-button primary" onClick={() => void grantWakeAnalysis()} disabled={!wakeAnalysisConsent || !selectedModel || Boolean(wakeAnalysisBusyID)}>{wakeAnalysisBusyID === wake.id ? "Preparing grant..." : "Grant this local review"}</button>
                            : wakeAnalysisBusyID === wake.id && wakeAnalysisAbortControllerRef.current
                              ? <div className="wb-event-review-running" role="status"><span>Local model is reviewing the selected event. Cold start can take up to 90 seconds; the request ends within 2 minutes.</span><button type="button" className="wb-button secondary" onClick={cancelWakeAnalysis}>Cancel local review</button></div>
                              : <button type="button" className="wb-button primary" onClick={() => void analyzeWakeLocally()} disabled={Boolean(wakeAnalysisBusyID) || busy}>Analyze this event locally</button>}
                        </section>}
                      </article>
                    );
                  })}
                </div>
              )}
              {overview.wakes.events.length > 0 && <p className="wb-event-count">{overview.wakes.events.length} local event{overview.wakes.events.length === 1 ? "" : "s"} · bodies remain in this session · a specific model receives a packet only after its separate owner grant</p>}
              <p className="wb-fineprint">Local review is a single, consented, quote-validated model pass. It cannot read other context, write memory, accept assertions, contact connectors, or execute external actions. The remaining agent runtime needs scoped context, resumable sessions, and independent Windows package isolation qualification.</p>
            </section>
            <div className="wb-agent-lifecycle-grid">
              <section className="wb-card" aria-labelledby="agent-runtime-card-title">
                <div className="wb-card-heading">
                  <div><span className="wb-overline">F16 | SCOPED LOCAL RUNTIME</span><h2 id="agent-runtime-card-title">Scoped runtime sessions</h2></div>
                  <button type="button" className="wb-button secondary" aria-expanded={agentRuntimePanelOpen} onClick={() => setAgentRuntimePanelOpen((open) => !open)}>
                    {agentRuntimePanelOpen ? "Close runtime" : "Open runtime"}
                  </button>
                </div>
                {!agentRuntimePanelOpen && <p className="wb-fineprint">Review one queued wake and exact read scopes, then run deterministic session steps or separately authorize one metadata-only local model proposal. Proposal output is untrusted and not saved. Candidate checkpoint recovery, installed-owner isolation, and real Ollama use remain unqualified.</p>}
                {agentRuntimePanelOpen && <Suspense fallback={<p className="wb-fineprint" role="status">Loading agent runtime…</p>}><AgentRuntimePanel
                  wakes={overview.wakes.wake_requests.map(({ id, event_id, agent_id, state }) => ({ id, event_id, agent_id, state }))}
                  sourceEvents={connectorEventReceipts.map(({ event_id, payload_sha256 }) => ({
                    connector_id: "synthetic-mailbox",
                    account_id: "synthetic-mailbox-fixture-account",
                    source: "synthetic.email",
                    event_id,
                    payload_sha256,
                  }))}
                /></Suspense>}
              </section>
              <section className="wb-card" aria-labelledby="connector-lifecycle-card-title">
                <div className="wb-card-heading">
                  <div><span className="wb-overline">F17 · PROVIDER NEUTRAL</span><h2 id="connector-lifecycle-card-title">Connector lifecycle</h2></div>
                  <button type="button" className="wb-button secondary" aria-expanded={connectorLifecyclePanelOpen} onClick={() => setConnectorLifecyclePanelOpen((open) => !open)}>
                    {connectorLifecyclePanelOpen ? "Close connector" : "Open connector"}
                  </button>
                </div>
                {!connectorLifecyclePanelOpen && <p className="wb-fineprint">The synthetic mailbox exercises connect, scoped event intake, deduplication, cursor replay, and disconnect. No account or credentials are used.</p>}
                {connectorLifecyclePanelOpen && <Suspense fallback={<p className="wb-fineprint" role="status">Loading connector lifecycle…</p>}><ConnectorLifecyclePanel onEvents={(events) => {
                  setConnectorEventReceipts(events);
                  void refresh().catch((cause) => setError(cause instanceof Error ? cause.message : "The synthetic event was queued, but BHG could not refresh the agent wake list."));
                }} onReferenceWakeQueued={() => {
                  void refresh().catch((cause) => setError(cause instanceof Error ? cause.message : "The reference-only wake was queued, but BHG could not refresh the agent wake list."));
                }} /></Suspense>}
                <details className="wb-source-pair-text">
                  <summary>Paperless V1/V2 document pilot (synthetic only)</summary>
                  <Suspense fallback={<p className="wb-fineprint" role="status">Loading synthetic document review...</p>}>
                    <PaperlessSyntheticPilotPanel />
                  </Suspense>
                </details>
              </section>
              <section className="wb-card wb-agent-context-egress" aria-labelledby="agent-context-egress-title">
                <details>
                  <summary id="agent-context-egress-title"><span className="wb-overline">F10-F11 - TASK CONTEXT AND EGRESS</span><strong>Review exact context before local model use</strong></summary>
                  <p className="wb-fineprint">This reads persisted task metadata only after you request it. Choose one task, exact source versions and/or current owner-accepted assertion passages, and a model. Review the exact packet and recipient, then separately confirm one local inference. Results remain untrusted and response-only; BHG does not accept them, save them to Passport, or authorize an action.</p>
                  <Suspense fallback={<p className="wb-fineprint" role="status">Loading task context review...</p>}>
                    <TaskContextEgressWorkspace
                      sources={overview.evidence.sources.map(({ id, filename }) => ({ id, filename }))}
                      assertions={overview.evidence.assertions.filter((assertion) => assertion.owner_validation === "accepted_by_owner").map(({ id, version, source_id, predicate, value }) => ({ id, version, source_id, predicate, value }))}
                      model={selectedModel ? { name: selectedModel.name, digest: selectedModel.digest } : null}
                    />
                  </Suspense>
                </details>
              </section>
            </div>
            </>}
              </div>
            </section>
          </div>
        ) : (
          <section className="wb-dashboard" aria-label="BHG overview">
            <div className="wb-dashboard-heading">
              <div><span className="wb-kicker">YOUR LOCAL BHG</span><h2 ref={dashboardHeadingRef} tabIndex={-1}>Everything important, one screen away.</h2><p>Open a focused workspace when you need it. Close it to return here.</p></div>
              <div className={`wb-ledger-status ${ledgerStatusClass}`} role="status" aria-live="polite"><span className="wb-ledger-dot" aria-hidden="true" /><span><strong>Ledger</strong> · {ledgerStatusLabel}</span><span>Dispatch · {dispatchStatusLabel}</span><span title={buildIdentityTitle}><strong>Build</strong> · {buildRevisionLabel} ({buildModifiedLabel})</span></div>
            </div>
            <div className="wb-launch-grid" aria-label="Workspaces">
              <button className="wb-launch-card" type="button" onClick={() => setActivePanel("roadmap")}>
                <span className="wb-launch-icon">00</span><span className="wb-launch-copy"><strong>Roadmap</strong><small>All product prongs, current blockers, and the next owner step</small></span><span className="wb-launch-count">{roadmapTracks.filter((track) => track.status === "owner_action").length} owner reviews<br />{roadmapTracks.length} tracked prongs</span><span className="wb-launch-arrow" aria-hidden="true">↗</span>
              </button>
              <button className="wb-launch-card" type="button" onClick={() => setActivePanel("evidence")}>
                <span className="wb-launch-icon">01</span><span className="wb-launch-copy"><strong>Evidence</strong><small>Sources, exact passages, accepted terms, and history</small></span><span className="wb-launch-count">{overview.evidence.sources.length} sources<br />{overview.evidence.assertions.length} terms{conflictStatusAvailable ? evidenceConflicts.length > 0 && <><br /><b className="wb-launch-conflicts">{evidenceConflicts.length} conflicts · review</b></> : <><br /><b className="wb-launch-conflicts">Conflict check unavailable</b></>}</span><span className="wb-launch-arrow" aria-hidden="true">↗</span>
              </button>
              <button className="wb-launch-card" type="button" onClick={() => setActivePanel("continuity")}>
                <span className="wb-launch-icon">DATA</span><span className="wb-launch-copy"><strong>Passport and personal data</strong><small>Inspect sources, save reviewed context, and manage retention</small></span><span className="wb-launch-count">Owner verified<br />Protected store required</span><span className="wb-launch-arrow" aria-hidden="true">↗</span>
              </button>
              <button className="wb-launch-card" type="button" onClick={() => setActivePanel("gmail")}>
                <span className="wb-launch-icon">MAIL</span><span className="wb-launch-copy"><strong>Gmail source review</strong><small>Bounded read-only import, exact messages, and local review</small></span><span className="wb-launch-count">Google consent required<br />No external writes</span><span className="wb-launch-arrow" aria-hidden="true">↗</span>
              </button>
              <button className="wb-launch-card" type="button" onClick={() => setActivePanel("context")}>
                <span className="wb-launch-icon">CTX</span><span className="wb-launch-copy"><strong>Context packet</strong><small>Compile exact source versions and inspect exclusions</small></span><span className="wb-launch-count">{overview.evidence.sources.length} available<br />local preview only</span><span className="wb-launch-arrow" aria-hidden="true">↗</span>
              </button>
              <button className="wb-launch-card" type="button" onClick={() => setActivePanel("watch")}>
                <span className="wb-launch-icon">02</span><span className="wb-launch-copy"><strong>Watch</strong><small>Session snapshots, manual comparisons, and review holds</small></span><span className="wb-launch-count">{overview.evidence.sources.length} snapshots<br />manual checks only</span><span className="wb-launch-arrow" aria-hidden="true">↗</span>
              </button>
              <button className="wb-launch-card" type="button" onClick={() => setActivePanel("dream")}>
                <span className="wb-launch-icon">DREAM</span><span className="wb-launch-copy"><strong>Dream proposal review</strong><small>Review a synthetic, source-cited proposal cycle</small></span><span className="wb-launch-count">Session only<br />No model or provider calls</span><span className="wb-launch-arrow" aria-hidden="true">↗</span>
              </button>
              <button className="wb-launch-card" type="button" onClick={() => setActivePanel("models")}>
                <span className="wb-launch-icon">03</span><span className="wb-launch-copy"><strong>Models & access</strong><small>Onboard models, grants, and capability gates</small></span><span className="wb-launch-count">{overview.model_grants.filter((grant) => grant.status === "granted").length} active grants</span><span className="wb-launch-arrow" aria-hidden="true">↗</span>
              </button>
              <button className="wb-launch-card" type="button" onClick={() => setActivePanel("paypal")}>
                <span className="wb-launch-icon">04</span><span className="wb-launch-copy"><strong>PayPal Sandbox</strong><small>Permission receipt and draft preview</small></span><span className="wb-launch-count">{draftPreview ? "Preview ready" : paypalScopeStatus ? "App scopes checked" : "Preview only"}</span><span className="wb-launch-arrow" aria-hidden="true">↗</span>
              </button>
              <button className="wb-launch-card" type="button" onClick={() => setActivePanel("mcp")}>
                <span className="wb-launch-icon">MCP</span><span className="wb-launch-copy"><strong>Assistants and MCP</strong><small>BHG tools, Scroll Research, and one-use owner consent</small></span><span className="wb-launch-count">{bhgMCPToolCount} tools<br />{mcpAccessRequests.filter((entry) => entry.request.status === "pending").length} pending</span><span className="wb-launch-arrow" aria-hidden="true">↗</span>
              </button>
              <button className="wb-launch-card" type="button" onClick={() => setActivePanel("agents")}>
                <span className="wb-launch-icon">05</span><span className="wb-launch-copy"><strong>Events & agents</strong><small>Subscriptions, sleeping profiles, and wake queue</small></span><span className="wb-launch-count">{overview.wakes.agents.length} profiles<br />{pendingWakeCount} queued</span><span className="wb-launch-arrow" aria-hidden="true">↗</span>
              </button>
            </div>
            <section className="wb-agent-quickview" aria-labelledby="wb-agent-quickview-title">
              <div className="wb-agent-quickview-heading"><div><span className="wb-overline">AGENT ORBIT</span><h3 id="wb-agent-quickview-title">Every profile stays in reach.</h3></div><button type="button" className="wb-button text-button" onClick={() => setActivePanel("agents")}>Open agent workspace ↗</button></div>
              {overview.wakes.agents.length === 0 ? <p className="wb-fineprint">No agent profiles are registered in this session.</p> : <div className="wb-bubble-cloud" aria-label="Agent profiles; open one in the agent workspace">
                {overview.wakes.agents.map((agent) => <button key={agent.id} className="wb-orbit-bubble" type="button" onClick={() => { setSelectedAgentID(agent.id); setActivePanel("agents"); }}>
                  <span className={agent.state === "sleeping" ? "wb-agent-orb" : "wb-agent-orb awake"} aria-hidden="true" /><strong>{agent.name}</strong><small>{agent.state.replaceAll("_", " ")}</small>
                </button>)}
              </div>}
            </section>
          </section>
        )}

        <footer className="wb-footer">
          <span>BHG · SEMPER MEMORIA</span>
          <span>SESSION WORKSPACE CLEARS ON EXIT · SYNTHETIC LEDGER STORED LOCALLY</span>
          <span>NO EXTERNAL WRITES</span>
        </footer>
      </div>
    </main>
  );
}
