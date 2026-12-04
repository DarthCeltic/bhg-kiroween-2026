import { useEffect, useMemo, useState } from "react";
import "./dream-synthetic-cycle-panel.css";
import { SyntheticPassportContextPanel, type SyntheticPassportSource } from "./SyntheticPassportContextPanel";

export type DreamProposalDecision = "accepted_as_proposal" | "rejected_as_proposal";
export type DreamDataBoundary = "process_session_only" | "privatepersonal_candidate_unqualified";
export type DreamDecisionEvent = {
  proposal_id: string;
  sequence: number;
  decision: DreamProposalDecision;
  review_sha256: string;
  occurred_at: string;
  session_only: boolean;
  proposal_only: true;
};
export type DreamSyntheticEvidence = {
  fixture_id: string;
  source_id: string;
  source_filename: string;
  source_sha256: string;
  source_byte_length: number;
  assertion_id: string;
  assertion_version: number;
  owner_validation: string;
  predicate: string;
  value: string;
  effective_date: string;
  span_id: string;
  start_byte: number;
  end_byte: number;
  quote: string;
  recorded_at: string;
};

export type DreamSyntheticProposal = {
  id: string;
  review_sha256: string;
  candidate: string;
  uncertainty: string;
  evidence: DreamSyntheticEvidence;
  state: "pending_owner_review" | DreamProposalDecision;
  decision_at?: string;
  decision_history?: DreamDecisionEvent[];
  created_at: string;
  session_only: boolean;
  proposal_only: boolean;
};

export type DreamSyntheticEffects = {
  trusted_memory_changed: boolean;
  policy_changed: boolean;
  approval_changed: boolean;
  operation_created: boolean;
  external_operation_attempted: boolean;
  model_called: boolean;
};

type DreamSnapshot = {
  proposals: DreamSyntheticProposal[];
  boundary: DreamDataBoundary | "unavailable";
  busy: boolean;
  error: string;
  notice: string;
  effects: DreamSyntheticEffects;
};

type DreamReply = {
  data_boundary: DreamDataBoundary;
  proposal: DreamSyntheticProposal;
  proposals: DreamSyntheticProposal[];
  effects: DreamSyntheticEffects;
  error?: string;
};

type DreamFetch = (input: string, init?: RequestInit) => Promise<Response>;

class DreamAPIError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
    this.name = "DreamAPIError";
  }
}

const emptyEffects: DreamSyntheticEffects = {
  trusted_memory_changed: false,
  policy_changed: false,
  approval_changed: false,
  operation_created: false,
  external_operation_attempted: false,
  model_called: false,
};

const initialSnapshot: DreamSnapshot = {
  proposals: [],
  boundary: "process_session_only",
  busy: false,
  error: "",
  notice: "",
  effects: emptyEffects,
};

export function dreamDecisionLabel(state: DreamSyntheticProposal["state"]): string {
  switch (state) {
    case "accepted_as_proposal": return "Accepted as a proposal";
    case "rejected_as_proposal": return "Rejected as a proposal";
    default: return "Awaiting owner review";
  }
}

export function dreamEffectsAreReadOnly(effects: DreamSyntheticEffects): boolean {
  return effects.trusted_memory_changed === false && effects.policy_changed === false && effects.approval_changed === false &&
    effects.operation_created === false && effects.external_operation_attempted === false && effects.model_called === false;
}

export type DreamLocalModel = { name: string; digest: string; size_bytes: number };
export type DreamLocalModelPreview = {
  fixture_id: string;
  source_id: string;
  source_filename: string;
  source_sha256: string;
  source_size_bytes: number;
  source_text: string;
  model_name: string;
  model_digest: string;
  destination: string;
  destination_url: string;
  purpose: string;
  model_qualification_status: "not_qualified";
  review_only: true;
};
export type DreamModelProposal = {
  id: string;
  review_sha256: string;
  predicate: string;
  value: string;
  value_check_status: string;
  quote: string;
  start_byte: number;
  end_byte: number;
  source_id: string;
  source_filename: string;
  source_sha256: string;
  source_byte_length: number;
  model_name: string;
  model_digest: string;
  model_qualification_status: "not_qualified";
  state: "pending_owner_review" | DreamProposalDecision;
  decision_at?: string;
  decision_history?: DreamDecisionEvent[];
  edit_history: DreamModelProposalEditEvent[];
  created_at: string;
  session_only: boolean;
  proposal_only: true;
};

export type DreamModelProposalEditEvent = {
  proposal_id: string;
  sequence: number;
  previous_review_sha256: string;
  previous_predicate: string;
  previous_value: string;
  previous_value_check_status: string;
  review_sha256: string;
  predicate: string;
  value: string;
  value_check_status: string;
  occurred_at: string;
  session_only: boolean;
  proposal_only: true;
};

type DreamUncertainDecision = {
  proposal: DreamModelProposal;
  decision: DreamProposalDecision;
};

type DreamUncertainEdit = {
  proposal: DreamModelProposal;
  expectedReviewSHA256: string;
  predicate: string;
  value: string;
};

type DreamLocalModelSnapshot = {
  models: DreamLocalModel[];
  selectedModelName: string;
  selectedModelDigest: string;
  preview: DreamLocalModelPreview | null;
  grantID: string;
  grantExpiresAt: string;
  confirmExactRequest: boolean;
  proposals: DreamModelProposal[];
  boundary: DreamDataBoundary | "unavailable";
  uncertainDecisions: DreamUncertainDecision[];
  uncertainEdits: DreamUncertainEdit[];
  busy: string;
  error: string;
  notice: string;
};

type DreamLocalCatalogReply = { runtime: string; available: boolean; scanned_at: string; models: DreamLocalModel[] };
type DreamLocalGrantReply = {
  grant: {
    id: string; source_id: string; source_sha256: string; model_name: string; model_digest: string;
    destination: string; purpose: string; expires_at: string; status: string;
  };
  source_id: string; source_sha256: string; model_name: string; model_digest: string;
  destination_url: string; purpose: string; model_qualification_status: "not_qualified"; review_only: true;
};
type DreamModelEffects = Omit<DreamSyntheticEffects, "model_called"> & { model_called: boolean };
type DreamModelListReply = {
  data_boundary: DreamDataBoundary;
  proposals: DreamModelProposal[];
  effects: DreamModelEffects;
  model_qualification_status: "not_qualified";
  review_only: true;
};
type DreamModelRunReply = DreamModelListReply & { rejected: number; accepted: false; persisted: boolean };

const dreamSyntheticSourceText = "SYNTHETIC AGREEMENT\nThe monthly service cap is USD 400 per billing month.\nThis training fixture is not a real agreement.\n";
const dreamSyntheticSourceID = "src-dream-synthetic-001";
const dreamSyntheticFilename = "synthetic-dream-agreement.txt";
const dreamModelPurpose = "propose_source_grounded_terms";
const dreamModelDestination = "http://127.0.0.1:11434";
const initialLocalModelSnapshot: DreamLocalModelSnapshot = {
  models: [], selectedModelName: "", selectedModelDigest: "", preview: null, grantID: "", grantExpiresAt: "", boundary: "process_session_only",
  confirmExactRequest: false, proposals: [], uncertainDecisions: [], uncertainEdits: [], busy: "", error: "", notice: "",
};

export function dreamModelEffectsHaveNoAuthorityWrites(effects: DreamModelEffects, modelCalled?: boolean): boolean {
  return effects.trusted_memory_changed === false && effects.policy_changed === false && effects.approval_changed === false &&
    effects.operation_created === false && effects.external_operation_attempted === false &&
    (modelCalled === undefined || effects.model_called === modelCalled);
}

export function validDreamLocalModel(model: DreamLocalModel | null | undefined): model is DreamLocalModel {
  return Boolean(model && typeof model.name === "string" && model.name.length > 0 && !model.name.toLowerCase().includes("cloud") &&
    /^[0-9a-f]{64}$/i.test(model.digest) && Number.isFinite(model.size_bytes) && model.size_bytes > 0);
}

export async function validDreamModelProposal(
  proposal: DreamModelProposal | null | undefined,
  sourceDigest: string,
  boundary: DreamDataBoundary = "process_session_only",
): Promise<boolean> {
  const sessionOnly = boundary === "process_session_only";
  if (!proposal || typeof proposal.id !== "string" || !proposal.id.startsWith("dream-model-proposal-") ||
    !/^[0-9a-f]{64}$/.test(proposal.review_sha256) ||
    typeof proposal.predicate !== "string" || !proposal.predicate || typeof proposal.value !== "string" || !proposal.value ||
    typeof proposal.value_check_status !== "string" || !proposal.value_check_status || typeof proposal.quote !== "string" ||
    proposal.source_id !== dreamSyntheticSourceID || proposal.source_filename !== dreamSyntheticFilename ||
    proposal.source_sha256 !== sourceDigest || proposal.source_byte_length !== new TextEncoder().encode(dreamSyntheticSourceText).length ||
    !proposal.model_name || !/^[0-9a-f]{64}$/i.test(proposal.model_digest) || proposal.model_qualification_status !== "not_qualified" ||
    !["pending_owner_review", "accepted_as_proposal", "rejected_as_proposal"].includes(proposal.state) ||
    proposal.session_only !== sessionOnly || proposal.proposal_only !== true || !Number.isFinite(Date.parse(proposal.created_at))) return false;
  const decided = proposal.state !== "pending_owner_review";
  if (decided
    ? typeof proposal.decision_at !== "string" || !Number.isFinite(Date.parse(proposal.decision_at))
    : proposal.decision_at !== undefined) return false;
  const source = new TextEncoder().encode(dreamSyntheticSourceText);
  if (!Number.isInteger(proposal.start_byte) || !Number.isInteger(proposal.end_byte) || proposal.start_byte < 0 ||
    proposal.end_byte <= proposal.start_byte || proposal.end_byte > source.length) return false;
  if (new TextDecoder().decode(source.slice(proposal.start_byte, proposal.end_byte)) !== proposal.quote) return false;
  if (!await validDreamModelProposalEditHistory(proposal, sessionOnly)) return false;
  return await modelProposalReviewDigest(proposal) === proposal.review_sha256;
}

async function validDreamModelProposalEditHistory(proposal: DreamModelProposal, sessionOnly: boolean): Promise<boolean> {
  if (!Array.isArray(proposal.edit_history) || proposal.edit_history.length > 32) return false;
  let previousEvent: DreamModelProposalEditEvent | null = null;
  for (let index = 0; index < proposal.edit_history.length; index++) {
    const event = proposal.edit_history[index];
    if (!event || event.proposal_id !== proposal.id || event.sequence !== index + 1 ||
      !/^[0-9a-f]{64}$/.test(event.previous_review_sha256) || !/^[0-9a-f]{64}$/.test(event.review_sha256) ||
      typeof event.previous_predicate !== "string" || !event.previous_predicate || byteLength(event.previous_predicate) > 120 ||
      typeof event.previous_value !== "string" || !event.previous_value || byteLength(event.previous_value) > 1000 ||
      typeof event.previous_value_check_status !== "string" || !event.previous_value_check_status ||
      typeof event.predicate !== "string" || !event.predicate || byteLength(event.predicate) > 120 ||
      typeof event.value !== "string" || !event.value || byteLength(event.value) > 1000 ||
      typeof event.value_check_status !== "string" || !event.value_check_status ||
      !Number.isFinite(Date.parse(event.occurred_at)) || event.session_only !== sessionOnly || event.proposal_only !== true) return false;
    if (previousEvent && (event.previous_review_sha256 !== previousEvent.review_sha256 ||
      event.previous_predicate !== previousEvent.predicate || event.previous_value !== previousEvent.value ||
      event.previous_value_check_status !== previousEvent.value_check_status)) return false;
    const before = {
      ...proposal,
      predicate: event.previous_predicate,
      value: event.previous_value,
      value_check_status: event.previous_value_check_status,
    };
    const after = {
      ...proposal,
      predicate: event.predicate,
      value: event.value,
      value_check_status: event.value_check_status,
    };
    if (await modelProposalReviewDigest(before) !== event.previous_review_sha256 ||
      await modelProposalReviewDigest(after) !== event.review_sha256) return false;
    previousEvent = event;
  }
  if (!previousEvent) return true;
  return previousEvent.review_sha256 === proposal.review_sha256 && previousEvent.predicate === proposal.predicate &&
    previousEvent.value === proposal.value && previousEvent.value_check_status === proposal.value_check_status;
}

function byteLength(value: string): number { return new TextEncoder().encode(value).length; }

export function dreamModelDraftMatchesReviewedProposal(proposal: DreamModelProposal, predicate: string, value: string): boolean {
  return proposal.predicate === predicate && proposal.value === value;
}

async function modelProposalReviewDigest(proposal: DreamModelProposal): Promise<string> {
  return sha256Hex(goJSONStringify({
    id: proposal.id,
    predicate: proposal.predicate,
    value: proposal.value,
    value_check_status: proposal.value_check_status,
    quote: proposal.quote,
    start_byte: proposal.start_byte,
    end_byte: proposal.end_byte,
    source_id: proposal.source_id,
    source_filename: proposal.source_filename,
    source_sha256: proposal.source_sha256,
    source_byte_length: proposal.source_byte_length,
    model_name: proposal.model_name,
    model_digest: proposal.model_digest,
    model_qualification_status: proposal.model_qualification_status,
    created_at: proposal.created_at,
    session_only: proposal.session_only,
    proposal_only: proposal.proposal_only,
  }));
}

function goJSONStringify(value: unknown): string {
  const encoded = JSON.stringify(value);
  if (encoded === undefined) throw new Error("BHG could not encode the Dream proposal for integrity verification.");
  return encoded.replace(/[<>&\u2028\u2029]/g, (character) => {
    const escaped: Record<string, string> = {
      "<": "\\u003c",
      ">": "\\u003e",
      "&": "\\u0026",
      "\u2028": "\\u2028",
      "\u2029": "\\u2029",
    };
    return escaped[character];
  });
}

function sameDreamModelProposal(left: DreamModelProposal, right: DreamModelProposal): boolean {
  const keys: Array<keyof DreamModelProposal> = [
    "id", "review_sha256", "predicate", "value", "value_check_status", "quote", "start_byte", "end_byte", "source_id", "source_filename",
    "source_sha256", "source_byte_length", "model_name", "model_digest", "model_qualification_status", "state", "decision_at",
    "created_at", "session_only", "proposal_only",
  ];
  return keys.every((key) => left[key] === right[key]) && sameDreamModelProposalEditHistory(left.edit_history, right.edit_history);
}

function sameDreamModelProposalBinding(left: DreamModelProposal, right: DreamModelProposal): boolean {
  const keys: Array<keyof DreamModelProposal> = [
    "id", "review_sha256", "predicate", "value", "value_check_status", "quote", "start_byte", "end_byte", "source_id", "source_filename",
    "source_sha256", "source_byte_length", "model_name", "model_digest", "model_qualification_status", "created_at",
    "session_only", "proposal_only",
  ];
  return keys.every((key) => left[key] === right[key]) && sameDreamModelProposalEditHistory(left.edit_history, right.edit_history);
}

function sameDreamModelProposalEditHistory(left: DreamModelProposalEditEvent[], right: DreamModelProposalEditEvent[]): boolean {
  return Array.isArray(left) && Array.isArray(right) && left.length === right.length &&
    left.every((event, index) => JSON.stringify(event) === JSON.stringify(right[index]));
}

function sameDreamModelProposalImmutableBinding(left: DreamModelProposal, right: DreamModelProposal): boolean {
  return left.id === right.id && left.quote === right.quote && left.start_byte === right.start_byte && left.end_byte === right.end_byte &&
    left.source_id === right.source_id && left.source_filename === right.source_filename && left.source_sha256 === right.source_sha256 &&
    left.source_byte_length === right.source_byte_length && left.model_name === right.model_name && left.model_digest === right.model_digest &&
    left.model_qualification_status === right.model_qualification_status && left.created_at === right.created_at &&
    left.session_only === right.session_only && left.proposal_only === right.proposal_only;
}

function dreamEditMatchesCurrent(attempt: DreamUncertainEdit, proposal: DreamModelProposal): boolean {
  const priorHistory = attempt.proposal.edit_history;
  const event = proposal.edit_history[proposal.edit_history.length - 1];
  return proposal.state === "pending_owner_review" && sameDreamModelProposalImmutableBinding(attempt.proposal, proposal) &&
    proposal.edit_history.length === priorHistory.length + 1 &&
    sameDreamModelProposalEditHistory(priorHistory, proposal.edit_history.slice(0, priorHistory.length)) &&
    event?.proposal_id === proposal.id && event.previous_review_sha256 === attempt.expectedReviewSHA256 &&
    event.previous_predicate === attempt.proposal.predicate && event.previous_value === attempt.proposal.value &&
    event.predicate === attempt.predicate && event.value === attempt.value &&
    proposal.predicate === attempt.predicate && proposal.value === attempt.value &&
    event.review_sha256 === proposal.review_sha256;
}

export async function buildAcceptedDreamPassportSource(
  proposal: DreamModelProposal,
  currentProposals: DreamModelProposal[],
  boundary: DreamDataBoundary = "process_session_only",
): Promise<SyntheticPassportSource | null> {
  const current = currentProposals.find((candidate) => candidate.id === proposal.id);
  if (!current || !sameDreamModelProposal(proposal, current) || proposal.state !== "accepted_as_proposal") return null;
  const sourceDigest = await sha256Hex(dreamSyntheticSourceText);
  if (!await validDreamModelProposal(proposal, sourceDigest, boundary)) return null;
  const sourceRef = `synth-dream-${proposal.source_id}`;
  return {
    source_id: sourceRef,
    source_ref: sourceRef,
    message_ref: `synth-dream-${proposal.id}`,
    source_text: dreamSyntheticSourceText,
    message_text: dreamSyntheticSourceText,
    start_byte: proposal.start_byte,
    end_byte: proposal.end_byte,
    model_proposal: {
      proposal_id: proposal.id,
      proposal_state: "accepted_as_proposal",
      proposal_source_id: proposal.source_id,
      proposal_source_filename: proposal.source_filename,
      proposal_source_sha256: proposal.source_sha256,
      proposal_source_byte_length: proposal.source_byte_length,
      proposal_quote: proposal.quote,
      proposal_start_byte: proposal.start_byte,
      proposal_end_byte: proposal.end_byte,
      model_name: proposal.model_name,
      model_digest: proposal.model_digest,
      model_qualification_status: "not_qualified",
    },
  };
}

export class DreamLocalModelSession {
  private snapshot: DreamLocalModelSnapshot = { ...initialLocalModelSnapshot };
  private readonly listeners = new Set<() => void>();
  private readonly fetcher: DreamFetch;
  private revision = 0;

  constructor(fetcher: DreamFetch = (input, init) => fetch(input, init)) { this.fetcher = fetcher; }

  getSnapshot = (): DreamLocalModelSnapshot => this.snapshot;
  subscribe = (listener: () => void): (() => void) => { this.listeners.add(listener); return () => this.listeners.delete(listener); };

  async refresh(): Promise<boolean> {
    const revision = ++this.revision;
    this.update({ ...this.snapshot, busy: "refresh", error: "", notice: "" });
    try {
      const reply = await this.request<DreamModelListReply>("/api/v1/dream/synthetic/model-proposals");
      const sourceDigest = await sha256Hex(dreamSyntheticSourceText);
      if (!this.isCurrent(revision)) return false;
      if (!await validDreamModelList(reply, sourceDigest)) throw new Error("BHG returned invalid or write-enabled Dream model review data.");
      const resolved = this.snapshot.uncertainDecisions.flatMap((attempt) => {
        const matches = reply.proposals.filter((proposal) => proposal.id === attempt.proposal.id);
        if (matches.length !== 1 || !sameDreamModelProposalBinding(attempt.proposal, matches[0])) return [];
        return [{ attempt, proposal: matches[0] }];
      });
      const resolvedIDs = new Set(resolved.map(({ attempt }) => attempt.proposal.id));
      const unresolvedDecisions = this.snapshot.uncertainDecisions.filter((attempt) => !resolvedIDs.has(attempt.proposal.id));
      const resolvedEdits = this.snapshot.uncertainEdits.flatMap((attempt) => {
        const matches = reply.proposals.filter((proposal) => proposal.id === attempt.proposal.id);
        if (matches.length !== 1) return [];
        const current = matches[0];
        if (sameDreamModelProposal(attempt.proposal, current)) return [{ attempt, proposal: current, applied: false }];
        if (dreamEditMatchesCurrent(attempt, current)) return [{ attempt, proposal: current, applied: true }];
        return [];
      });
      const resolvedEditIDs = new Set(resolvedEdits.map(({ attempt }) => attempt.proposal.id));
      const unresolvedEdits = this.snapshot.uncertainEdits.filter((attempt) => !resolvedEditIDs.has(attempt.proposal.id));
      let notice = `${dreamBoundaryLabel(reply.data_boundary)} proposals refreshed. No model ran.`;
      if (resolved.length > 0) {
        const states = resolved.map(({ proposal }) => `${proposal.id}: ${dreamDecisionLabel(proposal.state)}`).join("; ");
        notice = `Read-only refresh reconciled the exact proposal state (${states}). No decision request was repeated.`;
      }
      if (resolvedEdits.some(({ applied }) => applied)) {
        notice = "Read-only refresh confirmed the exact owner wording revision. Review its new digest and source citation before a separate decision; no edit request was repeated.";
      } else if (resolvedEdits.length > 0) {
        notice = "Read-only refresh found the exact original wording still current. No revision was retained; review the source again before submitting a new edit.";
      }
      if (unresolvedDecisions.length > 0) {
        notice = "One or more proposal decisions remain UNKNOWN because the refreshed list did not match the exact proposal binding. No decision request was repeated; keep the affected proposal blocked and refresh again.";
      }
      if (unresolvedEdits.length > 0) {
        notice = "One or more owner edits remain UNKNOWN because the refreshed list did not match the exact source, model, and requested wording. No edit request was repeated; keep those proposals blocked and refresh again.";
      }
      this.update({ ...this.snapshot, proposals: reply.proposals, boundary: reply.data_boundary, uncertainDecisions: unresolvedDecisions, uncertainEdits: unresolvedEdits, busy: "", error: "", notice });
      return true;
    } catch (cause) {
      if (!this.isCurrent(revision)) return false;
      const notice = this.snapshot.uncertainEdits.length > 0
        ? "The owner edit result remains UNKNOWN because read-only reconciliation failed. No edit request was repeated; refresh before another choice."
        : this.snapshot.uncertainDecisions.length > 0
        ? "The proposal decision result remains UNKNOWN because read-only reconciliation failed. No decision request was repeated; refresh before another choice."
        : "";
      this.update({ ...this.snapshot, boundary: "unavailable", busy: "", error: errorMessage(cause), notice });
      return false;
    }
  }

  async loadModels(): Promise<boolean> {
    const revision = ++this.revision;
    this.update({ ...this.snapshot, busy: "inventory", error: "", notice: "Reading installed local-model metadata only. No prompt is sent." });
    try {
      const catalog = await this.request<DreamLocalCatalogReply>("/api/v1/models");
      if (!this.isCurrent(revision)) return false;
      if (!catalog.available || !Array.isArray(catalog.models)) throw new Error("The local model runtime is unavailable; no Dream source was sent.");
      const models = catalog.models.filter(validDreamLocalModel);
      this.update({ ...this.snapshot, models, selectedModelName: "", selectedModelDigest: "", preview: null, grantID: "", grantExpiresAt: "", confirmExactRequest: false, busy: "", error: "", notice: `Found ${models.length} installed local model${models.length === 1 ? "" : "s"}. Inventory checked; no prompt was sent.` });
      return true;
    } catch (cause) {
      if (!this.isCurrent(revision)) return false;
      this.update({ ...this.snapshot, models: [], selectedModelName: "", selectedModelDigest: "", preview: null, grantID: "", busy: "", error: errorMessage(cause), notice: "" });
      return false;
    }
  }

  selectModel(name: string, digest: string): boolean {
    const model = this.snapshot.models.find((candidate) => candidate.name === name && candidate.digest === digest);
    if (!model || this.snapshot.busy) return false;
    this.revision++;
    this.update({ ...this.snapshot, selectedModelName: model.name, selectedModelDigest: model.digest, preview: null, grantID: "", grantExpiresAt: "", confirmExactRequest: false, busy: "", error: "", notice: "Model selection changed. Review a new exact preview before granting access." });
    return true;
  }

  async previewSelectedModel(): Promise<boolean> {
    const model = this.selectedModel();
    if (!model || this.snapshot.busy) return false;
    const revision = ++this.revision;
    this.update({ ...this.snapshot, preview: null, grantID: "", grantExpiresAt: "", confirmExactRequest: false, busy: "preview", error: "", notice: "Preparing the exact synthetic source, model, and local destination. No grant or inference is created." });
    try {
      const preview = await this.request<DreamLocalModelPreview>("/api/v1/dream/synthetic/model-preview", {
        method: "POST", body: JSON.stringify({ model_name: model.name, model_digest: model.digest }),
      });
      if (!this.isCurrent(revision)) return false;
      const sourceDigest = await sha256Hex(dreamSyntheticSourceText);
      if (!this.isCurrent(revision)) return false;
      if (this.snapshot.selectedModelName !== model.name || this.snapshot.selectedModelDigest !== model.digest ||
        !validDreamLocalModelPreview(preview, model, sourceDigest)) throw new Error("The exact Dream source, model, destination, or purpose changed during preview.");
      this.update({ ...this.snapshot, preview, busy: "", error: "", notice: "Exact local request preview is ready. The model remains unqualified and no prompt has been sent." });
      return true;
    } catch (cause) {
      if (!this.isCurrent(revision)) return false;
      this.update({ ...this.snapshot, preview: null, grantID: "", busy: "", error: errorMessage(cause), notice: "" });
      return false;
    }
  }

  setExactRequestConfirmed(confirmed: boolean): void {
    if (!this.snapshot.preview || this.snapshot.busy || this.snapshot.grantID) return;
    this.update({ ...this.snapshot, confirmExactRequest: confirmed, error: "", notice: "" });
  }

  async grantOneRun(): Promise<boolean> {
    const preview = this.snapshot.preview;
    const model = this.selectedModel();
    if (!preview || !model || !this.snapshot.confirmExactRequest || this.snapshot.busy) {
      this.update({ ...this.snapshot, error: "Review the exact source, model, destination, and purpose before authorizing one run." });
      return false;
    }
    const revision = ++this.revision;
    this.update({ ...this.snapshot, grantID: "", grantExpiresAt: "", busy: "grant", error: "", notice: "Requesting a one-use local grant for this exact synthetic source and model." });
    try {
      const reply = await this.request<DreamLocalGrantReply>("/api/v1/dream/synthetic/model-grants", {
        method: "POST", body: JSON.stringify({ source_sha256: preview.source_sha256, model_name: model.name, model_digest: model.digest, destination_url: preview.destination_url, confirm_exact_request: true }),
      });
      if (!this.isCurrent(revision)) return false;
      if (!validDreamLocalGrant(reply, preview, model)) throw new Error("BHG returned a grant that does not match the exact preview.");
      this.update({ ...this.snapshot, grantID: reply.grant.id, grantExpiresAt: reply.grant.expires_at, busy: "", error: "", notice: "One-use, short-lived local grant created. Review the exact preview, then run once." });
      return true;
    } catch (cause) {
      if (!this.isCurrent(revision)) return false;
      this.update({ ...this.snapshot, grantID: "", grantExpiresAt: "", busy: "", error: errorMessage(cause), notice: "" });
      return false;
    }
  }

  async analyzeOnce(): Promise<boolean> {
    const grantID = this.snapshot.grantID;
    const preview = this.snapshot.preview;
    const model = this.selectedModel();
    if (!grantID || !preview || !model || this.snapshot.busy) {
      this.update({ ...this.snapshot, error: "A current exact one-use grant is required before local inference." });
      return false;
    }
    const revision = ++this.revision;
    this.update({ ...this.snapshot, busy: "inference", error: "", notice: "Sending only the fixed synthetic source to the granted local model." });
    try {
      const reply = await this.request<DreamModelRunReply>("/api/v1/dream/synthetic/model-proposals", {
        method: "POST", body: JSON.stringify({ grant_id: grantID }),
      });
      if (!this.isCurrent(revision)) return false;
      if (!await validDreamModelRun(reply, preview, model)) throw new Error("BHG returned a model result outside the review-only boundary.");
      this.update({
        ...this.snapshot, proposals: mergeModelProposals(this.snapshot.proposals, reply.proposals), boundary: reply.data_boundary,
        grantID: "", grantExpiresAt: "", busy: "", error: "",
        notice: `${dreamBoundaryLabel(reply.data_boundary)}. Proposals remain untrusted and unqualified; review each one explicitly.`,
      });
      return true;
    } catch (cause) {
      if (!this.isCurrent(revision)) return false;
      // A failed response may follow a consumed one-use grant. Require a new preview and consent.
      this.update({ ...this.snapshot, grantID: "", grantExpiresAt: "", busy: "", error: errorMessage(cause), notice: "The one-use grant was cleared. Review the exact request and authorize again if appropriate." });
      return false;
    }
  }

  async edit(proposalID: string, expectedReviewSHA256: string, predicate: string, value: string): Promise<boolean> {
    const blocked = this.snapshot.uncertainEdits.some((attempt) => attempt.proposal.id === proposalID) ||
      this.snapshot.uncertainDecisions.some((attempt) => attempt.proposal.id === proposalID);
    if (blocked) {
      this.update({ ...this.snapshot, error: "This proposal action remains UNKNOWN. Refresh the configured proposal store before another edit or decision." });
      return false;
    }
    const current = this.snapshot.proposals.find((proposal) => proposal.id === proposalID);
    if (!current || current.state !== "pending_owner_review" || this.snapshot.busy ||
      current.review_sha256 !== expectedReviewSHA256 || byteLength(predicate) > 120 || byteLength(value) > 1000 ||
      !predicate.trim() || !value.trim()) {
      this.update({ ...this.snapshot, error: "Refresh the pending proposal and enter bounded owner wording against its exact current review digest." });
      return false;
    }
    if (current.predicate === predicate && current.value === value) {
      this.update({ ...this.snapshot, error: "Change the predicate or value before saving a revised review." });
      return false;
    }

    const revision = ++this.revision;
    this.update({ ...this.snapshot, busy: "edit", error: "", notice: "Saving owner wording as a new pending proposal review. No model is called and no trusted state changes." });
    try {
      const reply = await this.request<DreamModelRunReply>(`/api/v1/dream/synthetic/model-proposals/${encodeURIComponent(proposalID)}/edit`, {
        method: "POST",
        body: JSON.stringify({ expected_review_sha256: current.review_sha256, predicate, value }),
      });
      if (!this.isCurrent(revision)) return false;
      const sourceDigest = await sha256Hex(dreamSyntheticSourceText);
      if (!this.isCurrent(revision)) return false;
      const revised = reply.proposals?.find((proposal) => proposal.id === proposalID);
      const editEvent = revised?.edit_history[revised.edit_history.length - 1];
      if (!await validDreamModelList(reply, sourceDigest) || reply.proposals.length !== 1 || !revised ||
        revised.state !== "pending_owner_review" || revised.predicate !== predicate || revised.value !== value ||
        !sameDreamModelProposalImmutableBinding(current, revised) ||
        revised.edit_history.length !== current.edit_history.length + 1 ||
        !sameDreamModelProposalEditHistory(current.edit_history, revised.edit_history.slice(0, current.edit_history.length)) ||
        editEvent?.previous_review_sha256 !== current.review_sha256 ||
        editEvent?.predicate !== predicate || editEvent?.value !== value ||
        revised.review_sha256 === current.review_sha256) {
        throw new Error("BHG returned an owner edit that does not match the exact source, model, and requested wording.");
      }
      this.update({ ...this.snapshot, proposals: mergeModelProposals(this.snapshot.proposals, [revised]), boundary: reply.data_boundary, busy: "", error: "", notice: "Revised wording is ready for a fresh owner review. Check the exact source citation and new review digest, then accept or reject in a separate action." });
      return true;
    } catch (cause) {
      if (!this.isCurrent(revision)) return false;
      if (isStaleDreamReviewConflict(cause)) {
        const refreshed = await this.refresh();
        const snapshot = this.snapshot;
        this.update({
          ...snapshot,
          error: refreshed ? "" : snapshot.error,
          notice: refreshed
            ? "The proposal changed before the edit. BHG refused the stale wording and refreshed the exact source/model review; enter the wording again against the new digest."
            : "BHG refused the stale edit. Keep all proposal actions blocked until the exact current review can be refreshed.",
        });
        return false;
      }
      if (cause instanceof DreamAPIError && cause.status < 500) {
        this.update({ ...this.snapshot, busy: "", error: errorMessage(cause), notice: "No edit was accepted by BHG. Review the current proposal before trying again." });
        return false;
      }
      const uncertainEdits = this.snapshot.uncertainEdits.some((attempt) => attempt.proposal.id === proposalID)
        ? this.snapshot.uncertainEdits
        : [...this.snapshot.uncertainEdits, { proposal: current, expectedReviewSHA256: current.review_sha256, predicate, value }];
      this.update({
        ...this.snapshot,
        uncertainEdits,
        busy: "",
        error: "",
        notice: "Owner edit result is UNKNOWN. BHG will check the configured proposal store and will not repeat the edit request.",
      });
      const refreshed = await this.refresh();
      if (!refreshed) return false;
      const latest = this.snapshot.proposals.find((proposal) => proposal.id === proposalID);
      const latestEdit = latest?.edit_history[latest.edit_history.length - 1];
      return Boolean(latest && latest.predicate === predicate && latest.value === value &&
        latestEdit?.previous_review_sha256 === current.review_sha256);
    }
  }

  async decide(proposalID: string, decision: DreamProposalDecision): Promise<boolean> {
    if (this.snapshot.uncertainEdits.some((attempt) => attempt.proposal.id === proposalID)) {
      this.update({ ...this.snapshot, error: "This owner edit remains UNKNOWN. Refresh the configured proposal store before deciding." });
      return false;
    }
    const uncertain = this.snapshot.uncertainDecisions.some((attempt) => attempt.proposal.id === proposalID);
    if (uncertain) {
      this.update({ ...this.snapshot, error: "This proposal decision remains UNKNOWN. Refresh its exact configured state before another decision." });
      return false;
    }
    const current = this.snapshot.proposals.find((proposal) => proposal.id === proposalID);
    if (!current || current.state !== "pending_owner_review" || this.snapshot.busy) {
      this.update({ ...this.snapshot, error: "Refresh the configured proposal review and choose a proposal still awaiting review." });
      return false;
    }
    const revision = ++this.revision;
    this.update({ ...this.snapshot, busy: "decision", error: "", notice: "" });
    try {
      const reply = await this.request<DreamModelRunReply>(`/api/v1/dream/synthetic/model-proposals/${encodeURIComponent(proposalID)}/decision`, {
        method: "POST", body: JSON.stringify({ decision, expected_review_sha256: current.review_sha256 }),
      });
      if (!this.isCurrent(revision)) return false;
      const sourceDigest = await sha256Hex(dreamSyntheticSourceText);
      if (!this.isCurrent(revision)) return false;
      const decided = reply.proposals?.find((proposal) => proposal.id === proposalID);
      if (!await validDreamModelList(reply, sourceDigest) || reply.proposals.length !== 1 || !decided || decided.state !== decision ||
        !sameDreamModelProposalBinding(current, decided)) throw new Error("BHG returned a mismatched or write-enabled proposal decision.");
      this.update({ ...this.snapshot, proposals: mergeModelProposals(this.snapshot.proposals, [decided]), boundary: reply.data_boundary, busy: "", error: "", notice: decision === "accepted_as_proposal" ? "Accepted as a proposal only. No trusted fact, permission, operation, or external action changed." : "Rejected as a proposal only. No trusted fact, permission, operation, or external action changed." });
      return true;
    } catch (cause) {
      if (!this.isCurrent(revision)) return false;
      if (isStaleDreamReviewConflict(cause)) {
        const refreshed = await this.refresh();
        const snapshot = this.snapshot;
        this.update({
          ...snapshot,
          error: refreshed ? "" : snapshot.error,
          notice: refreshed
            ? "The reviewed proposal changed before the decision. BHG refused the stale choice and refreshed the current source/model binding; review it again before deciding."
            : "BHG refused the stale choice. The current proposal review is unavailable; keep the decision blocked until a successful refresh.",
        });
        return false;
      }
      const uncertainDecisions = this.snapshot.uncertainDecisions.some((attempt) => attempt.proposal.id === proposalID)
        ? this.snapshot.uncertainDecisions
        : [...this.snapshot.uncertainDecisions, { proposal: current, decision }];
      this.update({
        ...this.snapshot,
        uncertainDecisions,
        busy: "",
        error: "",
        notice: "Proposal decision result is UNKNOWN. BHG will check the configured proposal store and will not repeat the decision.",
      });
      await this.refresh();
      return false;
    }
  }

  private selectedModel(): DreamLocalModel | null {
    return this.snapshot.models.find((model) => model.name === this.snapshot.selectedModelName && model.digest === this.snapshot.selectedModelDigest) ?? null;
  }

  private async request<T>(path: string, init?: RequestInit): Promise<T> {
    const response = await this.fetcher(path, { credentials: "same-origin", ...init, headers: { "Content-Type": "application/json", ...init?.headers } });
    const body = await response.json().catch(() => ({})) as T & { error?: string };
    if (!response.ok) throw new DreamAPIError(body.error || `BHG returned HTTP ${response.status}.`, response.status);
    return body;
  }

  private isCurrent(revision: number): boolean { return revision === this.revision; }
  private update(snapshot: DreamLocalModelSnapshot): void { this.snapshot = snapshot; for (const listener of this.listeners) listener(); }
}

async function validDreamModelList(reply: DreamModelListReply, sourceDigest: string): Promise<boolean> {
  if (!isDreamDataBoundary(reply?.data_boundary) || reply.model_qualification_status !== "not_qualified" || reply.review_only !== true ||
    !dreamModelEffectsHaveNoAuthorityWrites(reply.effects, false) || !Array.isArray(reply.proposals)) return false;
  const valid = await Promise.all(reply.proposals.map((proposal) => validDreamModelProposal(proposal, sourceDigest, reply.data_boundary)));
  return valid.every(Boolean);
}

function validDreamLocalModelPreview(preview: DreamLocalModelPreview, model: DreamLocalModel, sourceDigest: string): boolean {
  return preview?.fixture_id === "dream-synthetic-agreement-v1" && preview.source_id === dreamSyntheticSourceID &&
    preview.source_filename === dreamSyntheticFilename && preview.source_sha256 === sourceDigest &&
    preview.source_size_bytes === new TextEncoder().encode(dreamSyntheticSourceText).length && preview.source_text === dreamSyntheticSourceText &&
    preview.model_name === model.name && preview.model_digest === model.digest && preview.destination === "local Ollama runtime at 127.0.0.1:11434" &&
    preview.destination_url === dreamModelDestination &&
    preview.purpose === dreamModelPurpose && preview.model_qualification_status === "not_qualified" && preview.review_only === true;
}

function validDreamLocalGrant(reply: DreamLocalGrantReply, preview: DreamLocalModelPreview, model: DreamLocalModel): boolean {
  return Boolean(reply?.grant?.id && reply.grant.status === "granted" && Date.parse(reply.grant.expires_at) > Date.now() &&
    reply.grant.source_id === preview.source_id && reply.grant.source_sha256 === preview.source_sha256 &&
    reply.grant.model_name === model.name && reply.grant.model_digest === model.digest && reply.grant.destination === preview.destination_url &&
    reply.grant.purpose === dreamModelPurpose && reply.source_id === preview.source_id && reply.source_sha256 === preview.source_sha256 &&
    reply.model_name === model.name && reply.model_digest === model.digest && reply.destination_url === preview.destination_url &&
    reply.purpose === dreamModelPurpose && reply.model_qualification_status === "not_qualified" && reply.review_only === true);
}

async function validDreamModelRun(reply: DreamModelRunReply, preview: DreamLocalModelPreview, model: DreamLocalModel): Promise<boolean> {
  if (!isDreamDataBoundary(reply?.data_boundary) || reply.model_qualification_status !== "not_qualified" || reply.review_only !== true ||
    reply.accepted !== false || !Number.isInteger(reply.rejected) || reply.rejected < 0 ||
    !dreamModelEffectsHaveNoAuthorityWrites(reply.effects, true) || !Array.isArray(reply.proposals) ||
    reply.persisted !== (reply.data_boundary === "privatepersonal_candidate_unqualified" && reply.proposals.length > 0)) return false;
  const valid = await Promise.all(reply.proposals.map(async (proposal) =>
    await validDreamModelProposal(proposal, preview.source_sha256, reply.data_boundary) &&
    proposal.model_name === model.name && proposal.model_digest === model.digest));
  return valid.every(Boolean);
}

async function sha256Hex(value: string): Promise<string> {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

function mergeModelProposals(current: DreamModelProposal[], incoming: DreamModelProposal[]): DreamModelProposal[] {
  const byID = new Map(current.map((proposal) => [proposal.id, proposal]));
  for (const proposal of incoming) byID.set(proposal.id, proposal);
  return [...byID.values()];
}

export function isDreamDataBoundary(value: unknown): value is DreamDataBoundary {
  return value === "process_session_only" || value === "privatepersonal_candidate_unqualified";
}

export function dreamBoundaryLabel(boundary: DreamDataBoundary | "unavailable"): string {
  if (boundary === "privatepersonal_candidate_unqualified") {
    return "Saved in BHG's unqualified synthetic-only service-store candidate; this does not enable real personal data";
  }
  if (boundary === "process_session_only") return "Process-session only; clears when BHG restarts";
  return "Unavailable; BHG cannot confirm where Dream proposal state is stored";
}

function dreamSessionMarker(sessionOnly: boolean): string {
  return sessionOnly ? "process-session only" : "synthetic-only store candidate";
}

export function validDreamSyntheticProposal(
  proposal: DreamSyntheticProposal | null | undefined,
  state?: DreamSyntheticProposal["state"],
  boundary: DreamDataBoundary = "process_session_only",
): proposal is DreamSyntheticProposal {
  const sessionOnly = boundary === "process_session_only";
  if (!proposal || proposal.id.length === 0 || !/^[0-9a-f]{64}$/.test(proposal.review_sha256) ||
    proposal.candidate.length === 0 || proposal.uncertainty.length === 0 ||
    proposal.session_only !== sessionOnly || !proposal.proposal_only || (state && proposal.state !== state)) return false;
  const evidence = proposal.evidence;
  if (!evidence || evidence.fixture_id !== "dream-synthetic-agreement-v1" || evidence.owner_validation !== "accepted_by_owner" ||
    evidence.assertion_version !== 1 || evidence.source_filename !== "synthetic-dream-agreement.txt" ||
    !/^[0-9a-f]{64}$/.test(evidence.source_sha256) || evidence.start_byte < 0 || evidence.end_byte <= evidence.start_byte ||
    evidence.source_byte_length <= evidence.end_byte || !evidence.quote || !evidence.assertion_id || !evidence.span_id) return false;
  return new TextEncoder().encode(evidence.quote).length === evidence.end_byte - evidence.start_byte;
}

export class DreamSyntheticCycleSession {
  private snapshot: DreamSnapshot = { ...initialSnapshot };
  private readonly listeners = new Set<() => void>();
  private readonly fetcher: DreamFetch;
  private requestVersion = 0;

  constructor(fetcher: DreamFetch = (input, init) => fetch(input, init)) {
    this.fetcher = fetcher;
  }

  getSnapshot = (): DreamSnapshot => this.snapshot;

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  async refresh(): Promise<boolean> {
    const version = ++this.requestVersion;
    this.update({ ...this.snapshot, busy: true, error: "", notice: "" });
    try {
      const reply = await this.request<DreamReply>("/api/v1/dream/synthetic/proposals");
      if (version !== this.requestVersion) return false;
      if (!isDreamDataBoundary(reply.data_boundary) || !Array.isArray(reply.proposals) || !dreamEffectsAreReadOnly(reply.effects) ||
        !reply.proposals.every((proposal) => validDreamSyntheticProposal(proposal, undefined, reply.data_boundary))) {
        throw new Error("BHG returned an invalid synthetic proposal review.");
      }
      this.update({ ...this.snapshot, proposals: reply.proposals, effects: reply.effects, boundary: reply.data_boundary, busy: false, error: "" });
      return true;
    } catch (cause) {
      if (version !== this.requestVersion) return false;
      this.update({ ...this.snapshot, proposals: [], boundary: "unavailable", busy: false, error: errorMessage(cause), notice: "" });
      return false;
    }
  }

  async generate(confirmProposalOnly: boolean): Promise<boolean> {
    if (!confirmProposalOnly || this.snapshot.busy) {
      this.update({ ...this.snapshot, error: confirmProposalOnly ? "Wait for the current Dream request to finish." : "Confirm proposal-only review before generating the synthetic prompt." });
      return false;
    }
    const version = ++this.requestVersion;
    this.update({ ...this.snapshot, busy: true, error: "", notice: "" });
    try {
      const reply = await this.request<DreamReply>("/api/v1/dream/synthetic/proposals", {
        method: "POST",
        body: JSON.stringify({ fixture_id: "dream-synthetic-agreement-v1", confirm_proposal_only: true }),
      });
      if (version !== this.requestVersion) return false;
      if (!isDreamDataBoundary(reply.data_boundary) || !validDreamSyntheticProposal(reply.proposal, "pending_owner_review", reply.data_boundary) || !dreamEffectsAreReadOnly(reply.effects)) {
        throw new Error("BHG returned an invalid or write-enabled synthetic proposal result.");
      }
      this.update({
        ...this.snapshot,
        proposals: upsertProposal(this.snapshot.proposals, reply.proposal),
        boundary: reply.data_boundary,
        effects: reply.effects,
        busy: false,
        error: "",
        notice: "Synthetic prompt generated for owner review. No trusted record or external system changed.",
      });
      return true;
    } catch (cause) {
      if (version !== this.requestVersion) return false;
      this.update({ ...this.snapshot, busy: false, error: errorMessage(cause), notice: "" });
      return false;
    }
  }

  async decide(proposalID: string, decision: DreamProposalDecision): Promise<boolean> {
    const current = this.snapshot.proposals.find((proposal) => proposal.id === proposalID);
    if (!current || current.state !== "pending_owner_review" || this.snapshot.busy) {
      this.update({ ...this.snapshot, error: "Refresh Dream review and choose a proposal that is still awaiting review." });
      return false;
    }
    const version = ++this.requestVersion;
    this.update({ ...this.snapshot, busy: true, error: "", notice: "" });
    try {
      const reply = await this.request<DreamReply>(`/api/v1/dream/synthetic/proposals/${encodeURIComponent(proposalID)}/decision`, {
        method: "POST",
        body: JSON.stringify({ decision, expected_review_sha256: current.review_sha256 }),
      });
      if (version !== this.requestVersion) return false;
      if (!isDreamDataBoundary(reply.data_boundary) || !validDreamSyntheticProposal(reply.proposal, decision, reply.data_boundary) || reply.proposal.id !== proposalID ||
        reply.proposal.review_sha256 !== current.review_sha256 || !dreamEffectsAreReadOnly(reply.effects)) {
        throw new Error("BHG returned a mismatched or write-enabled proposal decision.");
      }
      this.update({
        ...this.snapshot,
        proposals: upsertProposal(this.snapshot.proposals, reply.proposal),
        boundary: reply.data_boundary,
        effects: reply.effects,
        busy: false,
        error: "",
        notice: decision === "accepted_as_proposal"
          ? "Accepted as a proposal only. No trusted memory, policy, approval, operation, or external system changed."
          : "Rejected as a proposal only. No trusted memory, policy, approval, operation, or external system changed.",
      });
      return true;
    } catch (cause) {
      if (version !== this.requestVersion) return false;
      if (isStaleDreamReviewConflict(cause)) {
        const refreshed = await this.refresh();
        const snapshot = this.snapshot;
        this.update({
          ...snapshot,
          error: refreshed ? "" : snapshot.error,
          notice: refreshed
            ? "The reviewed source/assertion changed before the decision. BHG refused the stale choice and refreshed the current review; read it again before deciding."
            : "BHG refused the stale choice. The current proposal review is unavailable; keep the decision blocked until a successful refresh.",
        });
        return false;
      }
      this.update({ ...this.snapshot, busy: false, error: errorMessage(cause), notice: "" });
      return false;
    }
  }

  private async request<T extends DreamReply>(path: string, init?: RequestInit): Promise<T> {
    const response = await this.fetcher(path, {
      credentials: "same-origin",
      ...init,
      headers: { "Content-Type": "application/json", ...init?.headers },
    });
    const body = (await response.json().catch(() => ({}))) as T;
    if (!response.ok) throw new DreamAPIError(body.error || `BHG returned HTTP ${response.status}.`, response.status);
    return body;
  }

  private update(snapshot: DreamSnapshot): void {
    this.snapshot = snapshot;
    for (const listener of this.listeners) listener();
  }
}

function upsertProposal(proposals: DreamSyntheticProposal[], proposal: DreamSyntheticProposal): DreamSyntheticProposal[] {
  const index = proposals.findIndex((candidate) => candidate.id === proposal.id);
  if (index < 0) return [...proposals, proposal];
  return proposals.map((candidate) => candidate.id === proposal.id ? proposal : candidate);
}

function errorMessage(cause: unknown): string {
  return cause instanceof Error ? cause.message : "Dream could not complete this owner-reviewed action.";
}

function isStaleDreamReviewConflict(cause: unknown): boolean {
  return cause instanceof DreamAPIError && cause.status === 409 &&
    /proposal review changed|proposal already has a different owner decision/i.test(cause.message);
}

export function dreamModelEvidenceSupportReview(valueCheckStatus: string): { label: string; message: string } {
  switch (valueCheckStatus) {
    case "markers_match":
    case "value_markers_in_source":
      return {
        label: "Lexical markers appear in the quoted span",
        message: "This checks only that some checkable amount, date, currency, or term markers in the proposal also occur in the quote. It does not establish meaning, who a rate applies to, or details the proposal omitted. An exact citation is not proof that the wording is supported.",
      };
    case "markers_missing":
      return {
        label: "A checkable proposal marker is missing from the quote",
        message: "The citation may be byte-exact, but this check did not find a proposed amount, date, currency, or term in that span. Treat the wording as unsupported; write your own interpretation after reviewing the source or reject it.",
      };
    case "markers_disavowed":
      return {
        label: "Nearby source wording raises a conflict",
        message: "The source contains a possible negation, withdrawal, or prior-value cue. This conservative lexical warning does not resolve the conflict; review the source and rewrite the wording yourself or reject it.",
      };
    case "markers_unverified":
      return {
        label: "The source span could not be verified for this check",
        message: "The displayed quote alone is not enough to establish support. Treat the wording as unverified, enter your own interpretation after reviewing the source, or reject the proposal.",
      };
    case "no_checkable_markers":
      return {
        label: "No checkable value markers were found",
        message: "There is no lexical marker result to compare. The quote can be exact while meaning, scope, and evidential support remain unresolved; rewrite the wording yourself or reject it.",
      };
    default:
      return {
        label: "Evidence support is unverified",
        message: "BHG has no recognized support-check result for this wording. The exact citation does not establish support; write your own interpretation after reviewing the source or reject the proposal.",
      };
  }
}

export default function DreamSyntheticCyclePanel() {
  const session = useMemo(() => new DreamSyntheticCycleSession(), []);
  const localModelSession = useMemo(() => new DreamLocalModelSession(), []);
  const [snapshot, setSnapshot] = useState(session.getSnapshot());
  const [localModelSnapshot, setLocalModelSnapshot] = useState(localModelSession.getSnapshot());
  const [confirmProposalOnly, setConfirmProposalOnly] = useState(false);

  useEffect(() => {
    const unsubscribe = session.subscribe(() => setSnapshot(session.getSnapshot()));
    void session.refresh();
    return unsubscribe;
  }, [session]);

  useEffect(() => {
    const unsubscribe = localModelSession.subscribe(() => setLocalModelSnapshot(localModelSession.getSnapshot()));
    void localModelSession.refresh();
    return unsubscribe;
  }, [localModelSession]);

  return (
    <section className="bhg-dream-cycle" aria-label="Dream synthetic proposal review">
      <header className="bhg-dream-cycle__header">
        <div><p className="bhg-dream-cycle__eyebrow">DREAM · SYNTHETIC CYCLE</p><h2>Review a bounded prompt</h2></div>
        <span className="bhg-dream-cycle__badge">Synthetic fixture</span>
      </header>
      <p className="bhg-dream-cycle__boundary">
        This deterministic example uses one built-in synthetic accepted assertion. It does not read your imported documents, call a model, or contact a provider. Accepting records only a proposal decision.
      </p>
      <p className="bhg-dream-cycle__retention">{dreamBoundaryLabel(snapshot.boundary)}</p>
      <div className="bhg-dream-cycle__controls">
        <label className="bhg-dream-cycle__confirm">
          <input type="checkbox" checked={confirmProposalOnly} onChange={(event) => setConfirmProposalOnly(event.currentTarget.checked)} />
          <span>I understand this is proposal-only synthetic review.</span>
        </label>
        <button type="button" disabled={!confirmProposalOnly || snapshot.busy} onClick={() => void session.generate(confirmProposalOnly)}>
          {snapshot.busy ? "Working…" : "Generate synthetic prompt"}
        </button>
        <button type="button" className="is-secondary" disabled={snapshot.busy} onClick={() => void session.refresh()}>
          Refresh session
        </button>
      </div>
      {snapshot.error && <p className="bhg-dream-cycle__message is-error" role="alert">{snapshot.error}</p>}
      {snapshot.notice && <p className="bhg-dream-cycle__message is-notice" role="status">{snapshot.notice}</p>}
      {snapshot.boundary === "unavailable" && <p className="bhg-dream-cycle__message is-error" role="status">Owner verification is unavailable. Reconnect through the protected BHG application, then refresh this panel.</p>}
      {snapshot.proposals.length === 0 && snapshot.boundary !== "unavailable" && (
        <p className="bhg-dream-cycle__empty" role="status">No proposal in this session. Confirm the boundary above to create the synthetic review prompt.</p>
      )}
      {snapshot.proposals.map((proposal) => <DreamSyntheticProposalCard key={proposal.id} proposal={proposal} busy={snapshot.busy} effects={snapshot.effects} onDecision={(decision) => void session.decide(proposal.id, decision)} />)}
      <details className="bhg-dream-model-popout">
        <summary>Open local model review · {localModelSnapshot.proposals.length} session proposal{localModelSnapshot.proposals.length === 1 ? "" : "s"}</summary>
        <DreamLocalModelReview session={localModelSession} snapshot={localModelSnapshot} />
      </details>
    </section>
  );
}

function DreamLocalModelReview({ session, snapshot }: { session: DreamLocalModelSession; snapshot: DreamLocalModelSnapshot }) {
  const selected = snapshot.models.find((model) => model.name === snapshot.selectedModelName && model.digest === snapshot.selectedModelDigest);
  const [passportSelection, setPassportSelection] = useState<{ proposal: DreamModelProposal; source: SyntheticPassportSource } | null>(null);
  const [passportError, setPassportError] = useState("");
  const currentPassportProposal = passportSelection && snapshot.proposals.find((proposal) => proposal.id === passportSelection.proposal.id);
  const passportSelectionIsCurrent = Boolean(passportSelection && currentPassportProposal &&
    currentPassportProposal.state === "accepted_as_proposal" && sameDreamModelProposal(passportSelection.proposal, currentPassportProposal));

  async function openPassportReview(proposal: DreamModelProposal) {
    setPassportError("");
    setPassportSelection(null);
    if (!await session.refresh()) {
      setPassportError("BHG could not refresh the accepted proposal. No Passport save was opened; refresh proposals and try again.");
      return;
    }
    const currentProposals = session.getSnapshot().proposals;
    const currentSnapshot = session.getSnapshot();
    if (!isDreamDataBoundary(currentSnapshot.boundary)) {
      setPassportError("BHG cannot confirm the current proposal store boundary. No Passport save was opened.");
      return;
    }
    const source = await buildAcceptedDreamPassportSource(proposal, currentProposals, currentSnapshot.boundary);
    const current = session.getSnapshot().proposals.find((candidate) => candidate.id === proposal.id);
    if (!source || !current || !sameDreamModelProposal(proposal, current) || current.state !== "accepted_as_proposal") {
      setPassportError("This Dream proposal is no longer current and accepted. Refresh proposals and review it again before opening Passport.");
      return;
    }
    setPassportSelection({ proposal: current, source });
  }

  return (
    <section className="bhg-dream-model" aria-label="Dream local model proposal review">
      <header className="bhg-dream-cycle__header">
        <div><p className="bhg-dream-cycle__eyebrow">DREAM · LOCAL MODEL</p><h3>Run one synthetic proposal</h3></div>
        <span className="bhg-dream-cycle__badge">Unqualified · review only</span>
      </header>
      <p className="bhg-dream-model__boundary">
        This sends only the fixed synthetic agreement to an installed local model at 127.0.0.1:11434 after you review and authorize the exact request. There is no cloud fallback. Model output is untrusted; accepting or rejecting never creates a trusted fact, permission, or provider action. {dreamBoundaryLabel(snapshot.boundary)}.
      </p>
      <div className="bhg-dream-model__controls">
        <button type="button" disabled={Boolean(snapshot.busy)} onClick={() => void session.loadModels()}>
          {snapshot.busy === "inventory" ? "Reading local inventory…" : "Check installed local models"}
        </button>
        <label>
          <span>Installed local model</span>
          <select aria-label="Installed local model" value={selected ? `${selected.name}\n${selected.digest}` : ""} disabled={Boolean(snapshot.busy) || snapshot.models.length === 0}
            onChange={(event) => {
              const [name, digest] = event.currentTarget.value.split("\n");
              if (name && digest) session.selectModel(name, digest);
            }}>
            <option value="">Choose a model after checking inventory</option>
            {snapshot.models.map((model) => <option key={`${model.name}:${model.digest}`} value={`${model.name}\n${model.digest}`}>{model.name} · {model.digest.slice(0, 12)}</option>)}
          </select>
        </label>
        <button type="button" className="is-secondary" disabled={!selected || Boolean(snapshot.busy)} onClick={() => void session.previewSelectedModel()}>
          {snapshot.busy === "preview" ? "Preparing exact preview…" : "Preview exact request"}
        </button>
      </div>
      {snapshot.error && <p className="bhg-dream-cycle__message is-error" role="alert">{snapshot.error}</p>}
      {snapshot.notice && <p className="bhg-dream-cycle__message is-notice" role="status">{snapshot.notice}</p>}
      {snapshot.preview && <div className="bhg-dream-model__preview" aria-label="Exact local model request preview">
        <h4>Exact request</h4>
        <dl className="bhg-dream-cycle__provenance">
          <div><dt>Source</dt><dd>{snapshot.preview.source_filename} · {snapshot.preview.source_id}</dd></div>
          <div><dt>Source SHA-256</dt><dd><code>{snapshot.preview.source_sha256}</code></dd></div>
          <div><dt>Model</dt><dd>{snapshot.preview.model_name} · <code>{snapshot.preview.model_digest}</code></dd></div>
          <div><dt>Destination</dt><dd>{snapshot.preview.destination} · <code>{snapshot.preview.destination_url}</code></dd></div>
          <div><dt>Purpose</dt><dd>{snapshot.preview.purpose}</dd></div>
          <div><dt>Qualification</dt><dd>{snapshot.preview.model_qualification_status}</dd></div>
        </dl>
        <details>
          <summary>Review the exact synthetic source ({snapshot.preview.source_size_bytes} bytes)</summary>
          <pre>{snapshot.preview.source_text}</pre>
        </details>
        <label className="bhg-dream-cycle__confirm">
          <input type="checkbox" checked={snapshot.confirmExactRequest} disabled={Boolean(snapshot.busy) || Boolean(snapshot.grantID)} onChange={(event) => session.setExactRequestConfirmed(event.currentTarget.checked)} />
          <span>I reviewed this exact source, model, destination, and purpose. Authorize one local proposal run.</span>
        </label>
        <div className="bhg-dream-cycle__actions">
          <button type="button" disabled={!snapshot.confirmExactRequest || Boolean(snapshot.busy) || Boolean(snapshot.grantID)} onClick={() => void session.grantOneRun()}>
            {snapshot.busy === "grant" ? "Authorizing…" : "Authorize one run"}
          </button>
          <button type="button" className="is-secondary" disabled={!snapshot.grantID || Boolean(snapshot.busy)} onClick={() => void session.analyzeOnce()}>
            {snapshot.busy === "inference" ? "Running locally…" : "Run local model once"}
          </button>
        </div>
        {snapshot.grantID && <p className="bhg-dream-model__grant" role="status">One-use grant {snapshot.grantID} · expires {snapshot.grantExpiresAt}. It is bound to the exact source, model, purpose, and local destination.</p>}
      </div>}
      <div className="bhg-dream-model__review-heading">
        <div><h4>Model proposals</h4><p>These records are untrusted and unqualified. The quote is checked against exact source bytes.</p></div>
        <button type="button" className="is-secondary" disabled={Boolean(snapshot.busy)} onClick={() => void session.refresh()}>
          {snapshot.busy === "refresh" ? "Refreshing…" : "Refresh proposals"}
        </button>
      </div>
      {snapshot.uncertainDecisions.length > 0 && <p className="bhg-dream-cycle__message is-error" role="alert">
        Decision outcome UNKNOWN for {snapshot.uncertainDecisions.map((attempt) => attempt.proposal.id).join(", ")}. Refresh the exact configured proposal state before another choice; BHG will not repeat the decision request.
      </p>}
      {snapshot.uncertainEdits.length > 0 && <p className="bhg-dream-cycle__message is-error" role="alert">
        Owner edit outcome UNKNOWN for {snapshot.uncertainEdits.map((attempt) => attempt.proposal.id).join(", ")}. Refresh the exact configured proposal state before editing or deciding; BHG will not repeat the edit request.
      </p>}
      {snapshot.proposals.length === 0 && <p className="bhg-dream-cycle__empty" role="status">No local model proposal is currently retained.</p>}
      {snapshot.proposals.map((proposal) => <DreamModelProposalCard key={`${proposal.id}:${proposal.review_sha256}`} proposal={proposal} busy={Boolean(snapshot.busy)}
        decisionUncertain={snapshot.uncertainDecisions.some((attempt) => attempt.proposal.id === proposal.id)}
        editUncertain={snapshot.uncertainEdits.some((attempt) => attempt.proposal.id === proposal.id)}
        onEdit={(expected, predicate, value) => void session.edit(proposal.id, expected, predicate, value)}
        onDecision={(decision) => void session.decide(proposal.id, decision)} onOpenPassport={(accepted) => void openPassportReview(accepted)} />)}
      {passportError && <p className="bhg-dream-cycle__message is-error" role="alert">{passportError}</p>}
      {passportSelection && !passportSelectionIsCurrent && <p className="bhg-dream-cycle__message is-error" role="alert">This proposal changed or disappeared after selection. Refresh and review the current accepted proposal before saving.</p>}
      {passportSelection && passportSelectionIsCurrent && <SyntheticPassportContextPanel
        key={`${passportSelection.proposal.id}:${passportSelection.proposal.model_digest}:${passportSelection.proposal.source_sha256}`}
        source={passportSelection.source}
      />}
    </section>
  );
}

function DreamModelEditHistory({ events }: { events: DreamModelProposalEditEvent[] }) {
  if (events.length === 0) return <p className="bhg-dream-model__edit-history-note">No owner wording revisions yet.</p>;
  return (
    <details className="bhg-dream-model__edit-history">
      <summary>Owner revision history · {dreamSessionMarker(events[0].session_only)} · {events.length} edit{events.length === 1 ? "" : "s"}</summary>
      <ol>
        {events.map((event) => <li key={`${event.proposal_id}:${event.sequence}`}>
          <p><strong>Before:</strong> {event.previous_predicate}: {event.previous_value}</p>
          <p><strong>After:</strong> {event.predicate}: {event.value}</p>
          <p>Support screen: {event.value_check_status}</p>
          <p>Review binding <code>{event.review_sha256}</code></p>
          <p><time dateTime={event.occurred_at}>{event.occurred_at}</time> · {dreamSessionMarker(event.session_only)} · proposal only</p>
        </li>)}
      </ol>
    </details>
  );
}

export function DreamModelProposalCard({ proposal, busy, decisionUncertain = false, editUncertain = false, onEdit, onDecision, onOpenPassport }: {
  proposal: DreamModelProposal;
  busy: boolean;
  decisionUncertain?: boolean;
  editUncertain?: boolean;
  onEdit?: (expectedReviewSHA256: string, predicate: string, value: string) => void;
  onDecision: (decision: DreamProposalDecision) => void;
  onOpenPassport: (proposal: DreamModelProposal) => void;
}) {
  const [predicateDraft, setPredicateDraft] = useState(proposal.predicate);
  const [valueDraft, setValueDraft] = useState(proposal.value);
  useEffect(() => {
    setPredicateDraft(proposal.predicate);
    setValueDraft(proposal.value);
  }, [proposal.id, proposal.review_sha256, proposal.predicate, proposal.value]);
  const pending = proposal.state === "pending_owner_review";
  const draftChanged = !dreamModelDraftMatchesReviewedProposal(proposal, predicateDraft, valueDraft);
  const decisionsBlocked = busy || decisionUncertain || editUncertain || draftChanged;
  const supportReview = dreamModelEvidenceSupportReview(proposal.value_check_status);
  return (
    <article className="bhg-dream-cycle__proposal" aria-label={`Local model proposal ${proposal.id}`}>
      <div className="bhg-dream-cycle__proposal-heading">
        <div><span className="bhg-dream-cycle__suggestion-label">Untrusted · model wording for proposal review only</span><h4>{proposal.predicate}: {proposal.value}</h4></div>
        <span className="bhg-dream-cycle__state">{dreamDecisionLabel(proposal.state)}</span>
      </div>
      <blockquote className="bhg-dream-cycle__quote"><span>Exact source citation · UTF-8 bytes {proposal.start_byte}–{proposal.end_byte}</span><p>{proposal.quote}</p></blockquote>
      <div className="bhg-dream-model__support" role="note" aria-label="Citation and evidence support review">
        <strong>Evidence support is not established. {supportReview.label}.</strong>
        <p>{supportReview.message}</p>
      </div>
      <dl className="bhg-dream-cycle__provenance">
        <div><dt>Model</dt><dd>{proposal.model_name} · <code>{proposal.model_digest}</code></dd></div>
        <div><dt>Source</dt><dd>{proposal.source_filename} · <code>{proposal.source_id}</code></dd></div>
        <div><dt>Source SHA-256</dt><dd><code>{proposal.source_sha256}</code></dd></div>
        <div><dt>Quote byte range</dt><dd>{proposal.start_byte}–{proposal.end_byte} of {proposal.source_byte_length} UTF-8 bytes</dd></div>
        <div><dt>Lexical marker screen</dt><dd>{proposal.value_check_status}</dd></div>
        <div><dt>Qualification</dt><dd>{proposal.model_qualification_status}</dd></div>
        <div><dt>Review binding SHA-256</dt><dd><code>{proposal.review_sha256}</code></dd></div>
      </dl>
      <DreamModelEditHistory events={proposal.edit_history ?? []} />
      <DreamDecisionHistory events={proposal.decision_history ?? []} />
      {decisionUncertain && <p className="bhg-dream-cycle__decision-unknown" role="alert">The prior decision outcome is UNKNOWN. BHG did not repeat it; refresh and review the exact current proposal before taking another action.</p>}
      {editUncertain && <p className="bhg-dream-cycle__decision-unknown" role="alert">The prior edit outcome is UNKNOWN. BHG did not repeat it; refresh and review the exact current wording before editing or deciding.</p>}
      {pending && !decisionUncertain && !editUncertain && <div className="bhg-dream-model__owner-edit">
        <h5>Owner wording revision</h5>
        <p>These fields change only the proposal wording. The exact source quote/span and model provenance stay fixed.</p>
        <label>
          <span>Owner-edited predicate</span>
          <textarea aria-label="Owner-edited predicate" maxLength={120} value={predicateDraft} disabled={busy}
            onChange={(event) => setPredicateDraft(event.currentTarget.value)} />
        </label>
        <label>
          <span>Owner-edited value</span>
          <textarea aria-label="Owner-edited value" maxLength={1000} value={valueDraft} disabled={busy}
            onChange={(event) => setValueDraft(event.currentTarget.value)} />
        </label>
        <button type="button" className="is-secondary" disabled={busy || !draftChanged || !predicateDraft.trim() || !valueDraft.trim() || byteLength(predicateDraft) > 120 || byteLength(valueDraft) > 1000}
          onClick={() => onEdit?.(proposal.review_sha256, predicateDraft, valueDraft)}>Save revised wording for fresh review</button>
        {draftChanged && <p role="status">Unsaved wording cannot be accepted or rejected. Save it first, then review the returned wording, exact citation, support screen, and new digest.</p>}
        {proposal.edit_history.length > 0 && <p role="note">A saved revision appears as a new pending review. Its owner decision remains a separate action.</p>}
      </div>}
      {pending && !decisionUncertain && !editUncertain && <div className="bhg-dream-cycle__actions">
        <button type="button" disabled={decisionsBlocked} onClick={() => onDecision("accepted_as_proposal")}>Accept as proposal</button>
        <button type="button" className="is-secondary" disabled={decisionsBlocked} onClick={() => onDecision("rejected_as_proposal")}>Reject proposal</button>
      </div>}
      {pending && <p className="bhg-dream-cycle__decision-boundary">Accept or reject changes only this proposal's review state. If accepted, a separate Passport review requires your own wording; the model wording is not copied into its fields.</p>}
      {proposal.state === "accepted_as_proposal" && !decisionUncertain && <div className="bhg-dream-cycle__actions">
        <button type="button" className="is-secondary" disabled={busy} onClick={() => onOpenPassport(proposal)}>Review owner wording in synthetic Passport</button>
      </div>}
      {!pending && <p className="bhg-dream-cycle__decision-boundary">Accepting is proposal-only. It does not establish truth or create a Passport item; any Passport save requires a separate owner-written action using the exact source and model provenance. The model wording is not copied into the owner form.</p>}
    </article>
  );
}

function DreamSyntheticProposalCard({ proposal, busy, effects, onDecision }: {
  proposal: DreamSyntheticProposal;
  busy: boolean;
  effects: DreamSyntheticEffects;
  onDecision: (decision: DreamProposalDecision) => void;
}) {
  const pending = proposal.state === "pending_owner_review";
  return (
    <article className="bhg-dream-cycle__proposal" aria-label={`Dream proposal ${proposal.id}`}>
      <div className="bhg-dream-cycle__proposal-heading">
        <div><span className="bhg-dream-cycle__suggestion-label">Proposal only</span><h3>{proposal.candidate}</h3></div>
        <span className="bhg-dream-cycle__state">{dreamDecisionLabel(proposal.state)}</span>
      </div>
      <p className="bhg-dream-cycle__uncertainty"><strong>Uncertainty</strong> {proposal.uncertainty}</p>
      <blockquote className="bhg-dream-cycle__quote"><span>Supporting synthetic source quote</span><p>{proposal.evidence.quote}</p></blockquote>
      <dl className="bhg-dream-cycle__provenance">
        <div><dt>Source</dt><dd>{proposal.evidence.source_filename} · {proposal.evidence.source_id}</dd></div>
        <div><dt>Source SHA-256</dt><dd><code>{proposal.evidence.source_sha256}</code></dd></div>
        <div><dt>Assertion</dt><dd>{proposal.evidence.assertion_id} · version {proposal.evidence.assertion_version} · {proposal.evidence.owner_validation}</dd></div>
        <div><dt>Effective date</dt><dd>{proposal.evidence.effective_date}</dd></div>
        <div><dt>Quote bytes</dt><dd>{proposal.evidence.start_byte}–{proposal.evidence.end_byte} · span {proposal.evidence.span_id}</dd></div>
        <div><dt>Review binding SHA-256</dt><dd><code>{proposal.review_sha256}</code></dd></div>
      </dl>
      <DreamDecisionHistory events={proposal.decision_history ?? []} />
      {pending && <div className="bhg-dream-cycle__actions">
        <button type="button" disabled={busy} onClick={() => onDecision("accepted_as_proposal")}>Accept as proposal</button>
        <button type="button" className="is-secondary" disabled={busy} onClick={() => onDecision("rejected_as_proposal")}>Reject proposal</button>
      </div>}
      {!pending && <p className="bhg-dream-cycle__decision-boundary">This decision does not accept a fact, change trusted memory or policy, alter an approval, create an operation, or send anything externally.</p>}
      <p className="bhg-dream-cycle__effects" role="note">Effects: {dreamEffectsAreReadOnly(effects) ? "no trusted memory, policy, approval, operation, model, or external-system change" : "unexpected effect reported; stop and refresh the protected session"}.</p>
    </article>
  );
}

function DreamDecisionHistory({ events }: { events: DreamDecisionEvent[] }) {
  if (events.length === 0) return null;
  return (
    <section className="bhg-dream-cycle__decision-history" aria-label="Dream proposal decision history">
      <h5>Decision history · {dreamSessionMarker(events[0].session_only)}</h5>
      <p>{events[0].session_only
        ? "This append-only list is held only while this process runs. It is not durable or tamper-resistant audit storage."
        : "This proposal-only history may survive service restart in an unqualified synthetic-only store candidate. It is not tamper-resistant audit storage."}</p>
      <ol>
        {events.map((event) => <li key={`${event.proposal_id}:${event.sequence}`}>
          <strong>{dreamDecisionLabel(event.decision)}</strong>
          <span> · {event.occurred_at} · sequence {event.sequence}</span>
          <div>Review binding <code>{event.review_sha256}</code></div>
          <small>Proposal-only decision; no trusted fact or external action.</small>
        </li>)}
      </ol>
    </section>
  );
}
