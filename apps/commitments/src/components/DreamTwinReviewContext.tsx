import { useEffect, useMemo, useState } from "react";
import type { DreamSyntheticProposal } from "./DreamSyntheticCyclePanel";
import type { AssertionLookupResponse } from "./assertion-lookup-contract";

type DreamTwinFetch = (input: string, init?: RequestInit) => Promise<Response>;

export type DreamTwinContextState = "closed" | "loading" | "ready" | "unavailable" | "stale" | "error";

export type DreamTwinContextRecord = {
  data_boundary: "process_session_only";
  effective_date: string;
  assertion: Pick<AssertionLookupResponse["assertion"], "id" | "version" | "predicate" | "value" | "owner_validation" | "evidence_span_id" | "assertion_sha256">;
  source: Pick<AssertionLookupResponse["source"], "source_id" | "filename" | "byte_length" | "source_sha256" | "extraction_state">;
  evidence_span: Pick<AssertionLookupResponse["evidence_span"], "span_id" | "source_id" | "start_byte" | "end_byte" | "quote_sha256" | "quote_included" | "quote">;
};

export type DreamTwinContextSnapshot = {
  state: DreamTwinContextState;
  binding: string;
  context?: DreamTwinContextRecord;
  message?: string;
};

type EvidenceSource = {
  id: string;
  filename: string;
  byte_length: number;
  sha256: string;
  extraction_state: string;
  project_id?: string;
  agreement_id?: string;
};
type EvidenceSpan = { id: string; source_id: string; start_byte: number; end_byte: number; quote: string };
type EvidenceAssertion = {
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
};
type EvidenceRetraction = { assertion_id: string; assertion_version: number };
type EvidenceReviewHold = { id: string; assertion_id: string; assertion_version: number; status: string };
type EvidenceOverview = {
  sources: EvidenceSource[];
  spans: EvidenceSpan[];
  assertions: EvidenceAssertion[];
  assertion_retractions: EvidenceRetraction[];
  assertion_review_holds: EvidenceReviewHold[];
};

export type DreamTwinEvidenceMatch = {
  assertion_id: string;
  assertion_version: number;
  predicate: string;
  value: string;
  owner_validation: "accepted_by_owner";
  source_id: string;
  source_filename: string;
  source_sha256: string;
  source_byte_length: number;
  span_id: string;
  start_byte: number;
  end_byte: number;
  quote_sha256: string;
  effective_date: string;
};

export type DreamTwinEvidenceResolution =
  | { status: "resolved"; match: DreamTwinEvidenceMatch }
  | { status: "missing" | "ambiguous" | "stale" | "unavailable"; message: string };

const closedSnapshot: DreamTwinContextSnapshot = { state: "closed", binding: "" };

export function dreamTwinContextLookupURL(proposal: DreamSyntheticProposal, assertionID: string): string {
  const query = new URLSearchParams({ effective_date: proposal.evidence.effective_date, include_quote: "true" });
  return `/api/v1/context/assertions/${encodeURIComponent(assertionID)}?${query.toString()}`;
}

export function dreamTwinContextBinding(proposal: DreamSyntheticProposal): string {
  const evidence = proposal?.evidence;
  if (!evidence) return "";
  return JSON.stringify([
    proposal.id, proposal.review_sha256, proposal.state, proposal.session_only, proposal.proposal_only,
    evidence.fixture_id, evidence.predicate, evidence.value, evidence.effective_date,
    evidence.source_sha256, evidence.source_byte_length, evidence.start_byte, evidence.end_byte, evidence.quote,
  ]);
}

function isSHA256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/i.test(value);
}

function isEvidenceID(value: unknown): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= 128 && /^[A-Za-z0-9_-]+$/.test(value);
}

function validDreamProposalBinding(proposal: DreamSyntheticProposal): boolean {
  const evidence = proposal?.evidence;
  if (!evidence || proposal.id.length === 0 || !isSHA256(proposal.review_sha256) || proposal.session_only !== true ||
    proposal.proposal_only !== true || !["pending_owner_review", "accepted_as_proposal", "rejected_as_proposal"].includes(proposal.state) ||
    evidence.fixture_id !== "dream-synthetic-agreement-v1" || evidence.owner_validation !== "accepted_by_owner" ||
    !evidence.predicate || !evidence.value || !evidence.effective_date ||
    !isSHA256(evidence.source_sha256) || !Number.isSafeInteger(evidence.source_byte_length) || evidence.source_byte_length <= 0 ||
    !Number.isSafeInteger(evidence.start_byte) || !Number.isSafeInteger(evidence.end_byte) ||
    evidence.start_byte < 0 || evidence.end_byte <= evidence.start_byte || evidence.end_byte > evidence.source_byte_length ||
    typeof evidence.quote !== "string" || new TextEncoder().encode(evidence.quote).byteLength > 4096 ||
    new TextEncoder().encode(evidence.quote).byteLength !== evidence.end_byte - evidence.start_byte ||
    !proposal.candidate || !proposal.uncertainty || !Number.isFinite(Date.parse(proposal.created_at))) return false;
  const parsedDate = new Date(`${evidence.effective_date}T00:00:00Z`);
  return /^\d{4}-\d{2}-\d{2}$/.test(evidence.effective_date) && !Number.isNaN(parsedDate.valueOf()) &&
    parsedDate.toISOString().slice(0, 10) === evidence.effective_date;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

async function sha256Hex(value: string): Promise<string> {
  const bytes = new Uint8Array(await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(value)));
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
}

function isEvidenceSource(value: unknown): value is EvidenceSource {
  if (!isRecord(value)) return false;
  return isEvidenceID(value.id) && typeof value.filename === "string" && value.filename.length > 0 && value.filename.length <= 256 &&
    Number.isSafeInteger(value.byte_length) && Number(value.byte_length) > 0 && isSHA256(value.sha256) &&
    typeof value.extraction_state === "string" &&
    (value.project_id === undefined || typeof value.project_id === "string") &&
    (value.agreement_id === undefined || typeof value.agreement_id === "string");
}

function isEvidenceSpan(value: unknown): value is EvidenceSpan {
  if (!isRecord(value)) return false;
  return isEvidenceID(value.id) && isEvidenceID(value.source_id) &&
    Number.isSafeInteger(value.start_byte) && Number.isSafeInteger(value.end_byte) && Number(value.start_byte) >= 0 &&
    Number(value.end_byte) > Number(value.start_byte) && typeof value.quote === "string" && new TextEncoder().encode(value.quote).byteLength <= 4096 &&
    new TextEncoder().encode(value.quote).byteLength === Number(value.end_byte) - Number(value.start_byte);
}

function isEvidenceAssertion(value: unknown): value is EvidenceAssertion {
  if (!isRecord(value)) return false;
  return isEvidenceID(value.id) && typeof value.predicate === "string" && value.predicate.length > 0 && value.predicate.length <= 120 &&
    typeof value.value === "string" && value.value.length > 0 && value.value.length <= 512 && Number.isSafeInteger(value.version) && Number(value.version) > 0 &&
    typeof value.owner_validation === "string" && value.owner_validation.length <= 64 && isEvidenceID(value.evidence_span_id) &&
    isEvidenceID(value.source_id) && isSHA256(value.source_sha256) &&
    (value.project_id === undefined || typeof value.project_id === "string") &&
    (value.agreement_id === undefined || typeof value.agreement_id === "string") &&
    (value.valid_from === undefined || validISODate(value.valid_from)) &&
    (value.valid_until === undefined || validISODate(value.valid_until)) &&
    (value.supersedes_assertion_id === undefined || isEvidenceID(value.supersedes_assertion_id));
}

function isEvidenceRetraction(value: unknown): value is EvidenceRetraction {
  return isRecord(value) && isEvidenceID(value.assertion_id) &&
    Number.isSafeInteger(value.assertion_version) && Number(value.assertion_version) > 0;
}

function isEvidenceReviewHold(value: unknown): value is EvidenceReviewHold {
  return isRecord(value) && isEvidenceID(value.id) && isEvidenceID(value.assertion_id) &&
    Number.isSafeInteger(value.assertion_version) && Number(value.assertion_version) > 0 &&
    (value.status === "active" || value.status === "released");
}

function uniqueIDs<T extends { id: string }>(values: T[]): boolean {
  return new Set(values.map((value) => value.id)).size === values.length;
}

function validISODate(value: unknown): value is string {
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T00:00:00Z`);
  return !Number.isNaN(date.valueOf()) && date.toISOString().slice(0, 10) === value;
}

function decodeEvidenceOverview(value: unknown): EvidenceOverview | null {
  if (!isRecord(value) || !Array.isArray(value.sources) || !Array.isArray(value.spans) || !Array.isArray(value.assertions) ||
    !Array.isArray(value.assertion_retractions) || !Array.isArray(value.assertion_review_holds) ||
    value.sources.length > 10000 || value.spans.length > 20000 || value.assertions.length > 10000 ||
    value.assertion_retractions.length > 1000 || value.assertion_review_holds.length > 1000) return null;
  const sources: unknown[] = value.sources;
  const spans: unknown[] = value.spans;
  const assertions: unknown[] = value.assertions;
  const retractions: unknown[] = value.assertion_retractions;
  const holds: unknown[] = value.assertion_review_holds;
  if (!sources.every(isEvidenceSource) || !spans.every(isEvidenceSpan) || !assertions.every(isEvidenceAssertion) ||
    !retractions.every(isEvidenceRetraction) || !holds.every(isEvidenceReviewHold)) return null;
  const decoded = value as unknown as EvidenceOverview;
  if (!uniqueIDs(decoded.sources) || !uniqueIDs(decoded.spans) || !uniqueIDs(decoded.assertions)) return null;
  return decoded;
}

function sameScope(left: EvidenceAssertion, right: EvidenceAssertion): boolean {
  return (left.project_id ?? "") === (right.project_id ?? "") && (left.agreement_id ?? "") === (right.agreement_id ?? "");
}

function assertionIsValidOn(assertion: EvidenceAssertion, effectiveDate: string): boolean {
  return (assertion.valid_from === undefined || effectiveDate >= assertion.valid_from) &&
    (assertion.valid_until === undefined || effectiveDate < assertion.valid_until);
}

function assertionIsRetracted(assertion: EvidenceAssertion, retractions: EvidenceRetraction[]): boolean {
  return retractions.some((event) => event.assertion_id === assertion.id && event.assertion_version === assertion.version);
}

function currentAssertionsForTarget(
  activeAssertions: EvidenceAssertion[],
  target: EvidenceAssertion,
  effectiveDate: string,
): { assertions: EvidenceAssertion[]; conflict: boolean; invalidChain: boolean } {
  const samePredicate = activeAssertions.filter((assertion) => sameScope(assertion, target) &&
    assertion.predicate.toLowerCase() === target.predicate.toLowerCase() && assertionIsValidOn(assertion, effectiveDate));
  if (samePredicate.length > 512) return { assertions: [], conflict: false, invalidChain: true };

  const byID = new Map(activeAssertions.map((assertion) => [assertion.id, assertion]));
  const supersededIDs = new Set<string>();
  for (const successor of samePredicate) {
    let current = successor;
    const seen = new Set([current.id]);
    for (let step = 0; step <= activeAssertions.length && current.supersedes_assertion_id; step++) {
      const predecessorID = current.supersedes_assertion_id;
      if (seen.has(predecessorID)) return { assertions: [], conflict: false, invalidChain: true };
      const predecessor = byID.get(predecessorID);
      if (!predecessor || !sameScope(current, predecessor) || current.predicate.toLowerCase() !== predecessor.predicate.toLowerCase()) break;
      supersededIDs.add(predecessor.id);
      seen.add(predecessorID);
      current = predecessor;
    }
  }

  const assertions = samePredicate.filter((assertion) => !supersededIDs.has(assertion.id));
  const values = new Set(assertions.map((assertion) => assertion.value.trim()));
  return { assertions, conflict: values.size > 1, invalidChain: false };
}

export async function resolveDreamProposalInEvidenceOverview(
  proposal: DreamSyntheticProposal,
  value: unknown,
): Promise<DreamTwinEvidenceResolution> {
  if (!validDreamProposalBinding(proposal)) {
    return { status: "stale", message: "The Dream proposal is malformed or no longer bound to its exact synthetic source." };
  }
  const overview = decodeEvidenceOverview(value);
  if (!overview) {
    return { status: "unavailable", message: "The current Evidence overview is missing required arrays, malformed, or exceeds the review bound." };
  }
  const evidence = proposal.evidence;
  const sourceMatches = overview.sources.filter((source) => source.sha256.toLowerCase() === evidence.source_sha256.toLowerCase() &&
    source.byte_length === evidence.source_byte_length);
  if (sourceMatches.length === 0) return { status: "missing", message: "No current Evidence source matches this proposal's exact source digest and byte length." };
  if (sourceMatches.length > 1) return { status: "ambiguous", message: "Multiple current Evidence sources match this exact source digest and byte length. BHG will not choose one." };
  const source = sourceMatches[0];
  if (source.extraction_state !== "extracted") return { status: "stale", message: "The exact source exists but is not currently extracted, so Twin comparison is blocked." };

  const spanMatches = overview.spans.filter((span) => span.source_id === source.id && span.start_byte === evidence.start_byte &&
    span.end_byte === evidence.end_byte && span.quote === evidence.quote);
  if (spanMatches.length === 0) return { status: "stale", message: "No current Evidence span matches the proposal's exact quote bytes and byte range." };
  if (spanMatches.length > 1) return { status: "ambiguous", message: "Multiple Evidence spans match the proposal's exact quote range. BHG will not choose one." };
  const span = spanMatches[0];
  const quoteSHA256 = await sha256Hex(evidence.quote);

  const exactAssertions = overview.assertions.filter((assertion) => assertion.source_id === source.id &&
    assertion.source_sha256.toLowerCase() === source.sha256.toLowerCase() && assertion.evidence_span_id === span.id &&
    assertion.predicate === evidence.predicate && assertion.value === evidence.value && assertion.owner_validation === "accepted_by_owner");
  if (exactAssertions.length === 0) return { status: "stale", message: "No owner-accepted assertion matches this exact source span, predicate, and value." };
  if (exactAssertions.length > 512) return { status: "ambiguous", message: "Too many exact assertion versions match this proposal for bounded review. BHG will not choose one." };

  const activeAssertions = overview.assertions.filter((assertion) => !assertionIsRetracted(assertion, overview.assertion_retractions));
  const currentExact: EvidenceAssertion[] = [];
  for (const target of exactAssertions) {
    const resolution = currentAssertionsForTarget(activeAssertions, target, evidence.effective_date);
    if (resolution.invalidChain) return { status: "stale", message: "The current assertion chain is malformed or exceeds the review bound. Twin comparison is blocked." };
    if (resolution.conflict) return { status: "stale", message: "Current assertions conflict for this predicate and effective date. Resolve the conflict before Twin comparison." };
    currentExact.push(...resolution.assertions.filter((assertion) => assertion.id === target.id && assertion.version === target.version));
  }
  if (currentExact.length === 0) return { status: "stale", message: "The exact owner-accepted assertion is no longer current for the proposal's effective date." };
  if (currentExact.length > 1) return { status: "ambiguous", message: "Multiple current owner-accepted assertion versions match this proposal. BHG will not choose one." };
  const assertion = currentExact[0];
  if (overview.assertion_review_holds.some((hold) => hold.status === "active" && hold.assertion_id === assertion.id && hold.assertion_version === assertion.version)) {
    return { status: "stale", message: "The exact owner-accepted assertion is held for review. Twin comparison is blocked until its hold is resolved." };
  }

  return {
    status: "resolved",
    match: {
      assertion_id: assertion.id,
      assertion_version: assertion.version,
      predicate: assertion.predicate,
      value: assertion.value,
      owner_validation: "accepted_by_owner",
      source_id: source.id,
      source_filename: source.filename,
      source_sha256: source.sha256.toLowerCase(),
      source_byte_length: source.byte_length,
      span_id: span.id,
      start_byte: span.start_byte,
      end_byte: span.end_byte,
      quote_sha256: quoteSHA256,
      effective_date: evidence.effective_date,
    },
  };
}

export async function dreamTwinResponseMatchesProposal(
  proposal: DreamSyntheticProposal,
  match: DreamTwinEvidenceMatch,
  value: unknown,
): Promise<boolean> {
  if (!validDreamProposalBinding(proposal) || !isRecord(value)) return false;
  const response = value as Partial<AssertionLookupResponse>;
  const evidence = proposal.evidence;
  const assertion = response.assertion;
  const source = response.source;
  const span = response.evidence_span;
  if (response.data_boundary !== "process_session_only" || response.effective_date !== evidence.effective_date ||
    response.current_for_effective_date !== true || response.conflict !== false || response.no_external_send !== true ||
    typeof response.assertion_trust_boundary !== "string" || !response.assertion_trust_boundary ||
    typeof response.quote_trust_boundary !== "string" || !response.quote_trust_boundary || !assertion || !source || !span ||
    assertion.id !== match.assertion_id || assertion.version !== match.assertion_version ||
    assertion.predicate !== match.predicate || assertion.value !== match.value || assertion.owner_validation !== match.owner_validation ||
    assertion.evidence_span_id !== match.span_id || !isSHA256(assertion.assertion_sha256) ||
    source.source_id !== match.source_id || source.filename !== match.source_filename ||
    source.byte_length !== match.source_byte_length || source.source_sha256.toLowerCase() !== match.source_sha256 || source.extraction_state !== "extracted" ||
    span.span_id !== match.span_id || span.source_id !== match.source_id || span.start_byte !== match.start_byte ||
    span.end_byte !== match.end_byte || span.quote_included !== true || span.quote !== evidence.quote || !isSHA256(span.quote_sha256)) return false;
  const quoteDigest = await sha256Hex(evidence.quote);
  return quoteDigest === match.quote_sha256.toLowerCase() && quoteDigest === span.quote_sha256.toLowerCase();
}

function safeTwinContext(value: AssertionLookupResponse): DreamTwinContextRecord {
  return {
    data_boundary: "process_session_only",
    effective_date: value.effective_date,
    assertion: {
      id: value.assertion.id,
      version: value.assertion.version,
      predicate: value.assertion.predicate,
      value: value.assertion.value,
      owner_validation: value.assertion.owner_validation,
      evidence_span_id: value.assertion.evidence_span_id,
      assertion_sha256: value.assertion.assertion_sha256,
    },
    source: {
      source_id: value.source.source_id,
      filename: value.source.filename,
      byte_length: value.source.byte_length,
      source_sha256: value.source.source_sha256,
      extraction_state: value.source.extraction_state,
    },
    evidence_span: {
      span_id: value.evidence_span.span_id,
      source_id: value.evidence_span.source_id,
      start_byte: value.evidence_span.start_byte,
      end_byte: value.evidence_span.end_byte,
      quote_sha256: value.evidence_span.quote_sha256,
      quote_included: true,
      quote: value.evidence_span.quote,
    },
  };
}

function unavailableStatus(status: number): Pick<DreamTwinContextSnapshot, "state" | "message"> {
  if (status === 401 || status === 403) {
    return { state: "unavailable", message: "Owner verification is required to read this exact Twin assertion. The Dream proposal remains unreviewed in Twin context." };
  }
  if (status === 404 || status === 409) {
    return { state: "stale", message: "The exact current Twin assertion or source span is unavailable or changed. BHG did not place this proposal in Twin context; refresh both records before comparing." };
  }
  if (status === 503) {
    return { state: "unavailable", message: "The current Twin evidence store is unavailable. No Twin context was created." };
  }
  return { state: "error", message: "BHG could not verify the exact Twin source binding. No Twin context was created and no retry was sent." };
}

function overviewUnavailableStatus(status: number): Pick<DreamTwinContextSnapshot, "state" | "message"> {
  if (status === 401 || status === 403) {
    return { state: "unavailable", message: "Owner verification is required to read the current Evidence overview. No Twin lookup was sent." };
  }
  if (status === 503) {
    return { state: "unavailable", message: "The current Evidence overview is unavailable. No Twin lookup was sent." };
  }
  if (status === 404 || status === 409) {
    return { state: "stale", message: "The current Evidence overview changed or is unavailable. No Twin lookup was sent; refresh it before comparing this proposal." };
  }
  return { state: "error", message: "BHG could not read the current Evidence overview. No Twin lookup was sent and no retry was sent." };
}

export class DreamTwinReviewSession {
  private snapshot: DreamTwinContextSnapshot = closedSnapshot;
  private readonly listeners = new Set<() => void>();
  private readonly fetcher: DreamTwinFetch;
  private revision = 0;
  private aborter: AbortController | null = null;

  constructor(fetcher: DreamTwinFetch = (input, init) => globalThis.fetch(input, init)) {
    this.fetcher = fetcher;
  }

  getSnapshot = (): DreamTwinContextSnapshot => this.snapshot;
  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  async open(proposal: DreamSyntheticProposal): Promise<boolean> {
    this.close();
    const revision = ++this.revision;
    const binding = dreamTwinContextBinding(proposal);
    if (!validDreamProposalBinding(proposal)) {
      this.update({ state: "stale", binding, message: "The Dream proposal is malformed or no longer bound to its exact synthetic source. BHG refused the Twin lookup." });
      return false;
    }
    const controller = new AbortController();
    this.aborter = controller;
    this.update({ state: "loading", binding, message: "Checking the current Evidence source, exact quote span, and owner-accepted assertion…" });
    try {
      const requestOptions: RequestInit = {
        method: "GET",
        cache: "no-store",
        credentials: "same-origin",
        headers: { Accept: "application/json" },
        signal: controller.signal,
      };
      const overviewResponse = await this.fetcher("/api/v1/workbench", requestOptions);
      if (!this.isCurrent(revision)) return false;
      if (!overviewResponse.ok) {
        const failure = overviewUnavailableStatus(overviewResponse.status);
        this.update({ ...failure, binding });
        return false;
      }
      const overviewBody: unknown = await overviewResponse.json();
      if (!this.isCurrent(revision)) return false;
      const resolution = await resolveDreamProposalInEvidenceOverview(proposal, isRecord(overviewBody) ? overviewBody.evidence : undefined);
      if (!this.isCurrent(revision)) return false;
      if (resolution.status !== "resolved") {
        this.update({
          state: resolution.status === "unavailable" ? "unavailable" : "stale",
          binding,
          message: `${resolution.message} No Twin lookup was sent.`,
        });
        return false;
      }

      this.update({ state: "loading", binding, message: "Reading the exact current Twin assertion selected from this Evidence overview…" });
      const twinResponse = await this.fetcher(dreamTwinContextLookupURL(proposal, resolution.match.assertion_id), requestOptions);
      if (!this.isCurrent(revision)) return false;
      if (!twinResponse.ok) {
        const failure = unavailableStatus(twinResponse.status);
        this.update({ ...failure, binding });
        return false;
      }
      const twinBody: unknown = await twinResponse.json();
      if (!this.isCurrent(revision)) return false;
      if (!await dreamTwinResponseMatchesProposal(proposal, resolution.match, twinBody)) {
        this.update({ state: "stale", binding, message: "The Twin response does not match the Dream proposal's exact assertion, source digest, and quote span. Nothing was displayed in Twin context." });
        return false;
      }
      if (!this.isCurrent(revision)) return false;
      this.update({ state: "ready", binding, context: safeTwinContext(twinBody as AssertionLookupResponse) });
      return true;
    } catch {
      if (!this.isCurrent(revision)) return false;
      this.update({ state: "error", binding, message: "The Evidence overview or exact Twin read did not complete. No comparison was shown; refresh the exact records before trying again." });
      return false;
    } finally {
      if (this.isCurrent(revision)) this.aborter = null;
    }
  }

  close(): void {
    this.revision += 1;
    this.aborter?.abort();
    this.aborter = null;
    this.update(closedSnapshot);
  }

  private isCurrent(revision: number): boolean { return revision === this.revision; }

  private update(snapshot: DreamTwinContextSnapshot): void {
    this.snapshot = snapshot;
    for (const listener of this.listeners) listener();
  }
}

export function DreamTwinReviewContextView({ proposal, snapshot }: { proposal: DreamSyntheticProposal; snapshot: DreamTwinContextSnapshot }) {
  return (
    <div className="bhg-dream-twin-context" aria-label="Dream proposal Twin review context">
      <p className="bhg-dream-twin-context__boundary">Read-only comparison · synthetic source · Dream remains untrusted and proposal-only. This view creates no belief, Continuity item, policy, approval, operation, or external action.</p>
      {snapshot.state === "loading" && <p role="status">{snapshot.message}</p>}
      {snapshot.message && snapshot.state !== "loading" && <p role={snapshot.state === "stale" || snapshot.state === "error" ? "alert" : "status"}>{snapshot.message}</p>}
      {snapshot.state === "ready" && snapshot.context && <div className="bhg-dream-twin-context__comparison">
        <section aria-label="Current Twin assertion">
          <h5>Current Protector Twin assertion · owner accepted</h5>
          <p><strong>{snapshot.context.assertion.predicate}</strong>: {snapshot.context.assertion.value}</p>
          <dl className="bhg-dream-cycle__provenance">
            <div><dt>Assertion</dt><dd>{snapshot.context.assertion.id} · version {snapshot.context.assertion.version}</dd></div>
            <div><dt>Assertion SHA-256</dt><dd><code>{snapshot.context.assertion.assertion_sha256}</code></dd></div>
          </dl>
        </section>
        <section aria-label="Untrusted Dream proposal">
          <h5>Dream proposal · untrusted · {dreamProposalStateLabel(proposal.state)}</h5>
          <p>{proposal.candidate}</p>
          <p><strong>Uncertainty:</strong> {proposal.uncertainty}</p>
          <blockquote><span>Exact shared source citation · UTF-8 bytes {proposal.evidence.start_byte}–{proposal.evidence.end_byte}</span><p>{proposal.evidence.quote}</p></blockquote>
          <dl className="bhg-dream-cycle__provenance">
            <div><dt>Current source</dt><dd>{snapshot.context.source.filename} · {snapshot.context.source.source_id}</dd></div>
            <div><dt>Current source SHA-256</dt><dd><code>{snapshot.context.source.source_sha256}</code></dd></div>
            <div><dt>Current evidence span</dt><dd>{snapshot.context.evidence_span.span_id} · bytes {snapshot.context.evidence_span.start_byte}–{snapshot.context.evidence_span.end_byte}</dd></div>
            <div><dt>Dream review SHA-256</dt><dd><code>{proposal.review_sha256}</code></dd></div>
          </dl>
        </section>
      </div>}
      {snapshot.state === "ready" && <p className="bhg-dream-twin-context__boundary">This is a read-only comparison in the current process session. It does not accept, correct, save, or retire either record.</p>}
    </div>
  );
}

function dreamProposalStateLabel(state: DreamSyntheticProposal["state"]): string {
  switch (state) {
    case "accepted_as_proposal": return "accepted as a proposal";
    case "rejected_as_proposal": return "rejected as a proposal";
    default: return "awaiting owner review";
  }
}

export default function DreamTwinReviewContext({ proposal }: { proposal: DreamSyntheticProposal }) {
  const [session] = useState(() => new DreamTwinReviewSession());
  const [snapshot, setSnapshot] = useState(session.getSnapshot());
  const [open, setOpen] = useState(false);
  const binding = dreamTwinContextBinding(proposal);

  useEffect(() => {
    const unsubscribe = session.subscribe(() => setSnapshot(session.getSnapshot()));
    return () => {
      unsubscribe();
      session.close();
    };
  }, [session]);

  useEffect(() => {
    setOpen(false);
    session.close();
  }, [session, binding]);

  const visibleSnapshot = useMemo(() => snapshot.binding === binding ? snapshot : closedSnapshot, [snapshot, binding]);
  return (
    <section className="bhg-dream-twin-context__container" aria-label="Dream proposal Twin review handoff">
      <button type="button" className="is-secondary" aria-expanded={open} onClick={() => {
        if (open) {
          session.close();
          setOpen(false);
        } else {
          setOpen(true);
          void session.open(proposal);
        }
      }}>{open ? "Close Twin review context" : "Compare in Protector Twin review context"}</button>
      {open && <DreamTwinReviewContextView proposal={proposal} snapshot={visibleSnapshot} />}
    </section>
  );
}
