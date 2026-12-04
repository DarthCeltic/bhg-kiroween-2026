import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import WatchStaleApprovalImpactPanel, {
  WATCH_STALE_APPROVAL_IMPACT_MAX_OPERATIONS,
  validateWatchStaleApprovalImpactOperations,
  validateWatchStaleApprovalImpactPreview,
  type WatchImpactAssertionReference,
  type WatchStaleApprovalImpactOperation,
  type WatchStaleApprovalImpactPreview,
} from "./WatchStaleApprovalImpactPanel";
import "./watch-session-registry-panel.css";

export type WatchImportedSource = {
  id: string;
  filename: string;
  byte_length: number;
  sha256: string;
  created_at: string;
};

type WatchSourceVersion = {
  version_id: string;
  number: number;
  source_id: string;
  sha256: string;
  filename: string;
  byte_length: number;
  imported_at: string;
  recorded_at: string;
};

export type WatchState = "active" | "paused" | "revoked";

type SessionWatch = {
  id: string;
  label: string;
  state: WatchState;
  revision: number;
  current_version: number;
  last_classification: "baseline" | "changed" | "unchanged";
  versions: WatchSourceVersion[];
  created_at: string;
  updated_at: string;
  retention: "process_session_only";
  wake_status: string;
  queued_wake_count: number;
};

type RegistryReply = {
  retention: "process_session_only";
  watches?: SessionWatch[];
  watch?: SessionWatch;
  created?: boolean;
  version_added?: boolean;
};

type Props = {
  sources: WatchImportedSource[];
  onReviewVersions: (baselineSourceID: string, comparisonSourceID: string) => void;
};

type QuoteStatus = "missing" | "unique" | "repeated" | "baseline_span_unavailable" | "quote_too_large_to_compare";

type WatchVersionReview = {
  watchID: string;
  revision: number;
  baseline: WatchSourceVersion;
  comparison: WatchSourceVersion;
  contentStatus: "changed" | "unchanged";
  totalBaselineAssertions: number;
  baselineAssertionsCapped: boolean;
  quoteCounts: Record<QuoteStatus, number>;
};

type WatchRecordedImpactReview = {
  watchID: string;
  revision: number;
  baselineVersionID: string;
  comparisonVersionID: string;
  preview: WatchStaleApprovalImpactPreview;
  operations: WatchStaleApprovalImpactOperation[];
  omittedCount: number;
};

// Session Watch classifies and queues each version against its predecessor.
// Comparing v1 with the latest can hide a real change when a digest reverts.
function latestRecordedPair(watch: SessionWatch): { baseline: WatchSourceVersion; comparison: WatchSourceVersion } | null {
  const baseline = watch.versions[watch.versions.length - 2];
  const comparison = watch.versions[watch.versions.length - 1];
  if (!baseline || !comparison || baseline.number + 1 !== comparison.number ||
    comparison.number !== watch.current_version || baseline.source_id === comparison.source_id) return null;
  const classification = baseline.sha256 === comparison.sha256 ? "unchanged" : "changed";
  return watch.last_classification === classification ? { baseline, comparison } : null;
}

const quoteStatuses: QuoteStatus[] = ["missing", "unique", "repeated", "baseline_span_unavailable", "quote_too_large_to_compare"];

function objectValue(value: unknown): Record<string, unknown> | null {
  return value !== null && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : null;
}

function matchesRecordedSource(value: unknown, version: WatchSourceVersion): boolean {
  const source = objectValue(value);
  return source !== null && source.id === version.source_id && source.sha256 === version.sha256 && source.byte_length === version.byte_length;
}

function matchesCurrentSource(sources: WatchImportedSource[], version: WatchSourceVersion): boolean {
  return sources.some((source) => source.id === version.source_id && source.sha256 === version.sha256 && source.byte_length === version.byte_length);
}

export function sameRecordedVersionPair(before: SessionWatch, after: SessionWatch): boolean {
  return before.id === after.id && after.state === "active" && before.revision === after.revision &&
    before.current_version === after.current_version && before.versions.length === after.versions.length &&
    before.versions.every((version, index) => {
      const current = after.versions[index];
      return current !== undefined && current.version_id === version.version_id && current.number === version.number &&
        current.source_id === version.source_id && current.sha256 === version.sha256 && current.byte_length === version.byte_length;
    });
}

function sameRecordedWatchSnapshot(expected: SessionWatch, actual: SessionWatch): boolean {
  const valid = (watch: SessionWatch) =>
    typeof watch.id === "string" && watch.id.length > 0 &&
    (watch.state === "active" || watch.state === "paused" || watch.state === "revoked") &&
    Number.isSafeInteger(watch.revision) && watch.revision >= 1 &&
    Number.isSafeInteger(watch.current_version) && watch.current_version >= 1 &&
    watch.retention === "process_session_only" && Array.isArray(watch.versions) &&
    watch.versions.length === watch.current_version &&
    watch.versions.every((version, index) => version.number === index + 1 &&
      typeof version.version_id === "string" && version.version_id.length > 0 &&
      typeof version.source_id === "string" && version.source_id.length > 0 &&
      typeof version.sha256 === "string" && /^[a-f0-9]{64}$/.test(version.sha256) &&
      Number.isSafeInteger(version.byte_length) && version.byte_length >= 0 &&
      typeof version.filename === "string") &&
    watch.last_classification === (watch.versions.length === 1 ? "baseline" :
      watch.versions.at(-2)?.sha256 === watch.versions.at(-1)?.sha256 ? "unchanged" : "changed");
  return valid(expected) && valid(actual) && expected.id === actual.id && expected.state === actual.state &&
    expected.revision === actual.revision && expected.current_version === actual.current_version &&
    expected.last_classification === actual.last_classification &&
    expected.versions.every((version, index) => {
      const saved = actual.versions[index];
      return saved !== undefined && version.version_id === saved.version_id && version.number === saved.number &&
        version.source_id === saved.source_id && version.sha256 === saved.sha256 &&
        version.byte_length === saved.byte_length && version.filename === saved.filename;
    });
}

// A successful mutation reply alone is not evidence that the session registry
// retained the exact version set. Re-read it before announcing registration or
// classification; concurrent revision changes and missing reads fail closed.
export async function loadConfirmedWatchRegistryReadback(
  recorded: SessionWatch,
  request: (path: string) => Promise<unknown> = (path) => requestRegistry<unknown>(path),
): Promise<SessionWatch[]> {
  if (!objectValue(recorded)) {
    throw new Error("The session Watch mutation response is invalid. Refresh before relying on this change.");
  }
  const reply = objectValue(await request("/api/v1/watch/session-sources"));
  if (reply?.retention !== "process_session_only" || !Array.isArray(reply.watches)) {
    throw new Error("The session Watch readback is unavailable. Refresh before relying on this change.");
  }
  const matches = reply.watches.filter((entry) => objectValue(entry)?.id === recorded.id);
  if (matches.length !== 1 || !sameRecordedWatchSnapshot(recorded, matches[0] as SessionWatch)) {
    throw new Error("The session Watch readback no longer matches the recorded version. Refresh before relying on this change.");
  }
  return reply.watches as SessionWatch[];
}

type WatchAction = { kind: "wake" } | { kind: "state"; state: WatchState };

const recordedWakeStatuses = new Set([
  "not_applicable", "queued", "pending_retry", "no_subscribers", "unavailable", "cancelled",
  "paused", "revoked", "paused_wake_pending_cancellation", "revoked_wake_pending_cancellation",
]);

function validRecordedWakeStatus(watch: SessionWatch): boolean {
  if (!recordedWakeStatuses.has(watch.wake_status) ||
    !Number.isSafeInteger(watch.queued_wake_count) || watch.queued_wake_count < 0) return false;
  if (watch.wake_status === "queued") return watch.state === "active" && watch.queued_wake_count > 0;
  if (watch.wake_status === "paused_wake_pending_cancellation" || watch.wake_status === "revoked_wake_pending_cancellation") {
    return watch.wake_status.startsWith(watch.state) && watch.queued_wake_count > 0;
  }
  if (watch.wake_status === "paused" || watch.wake_status === "revoked") {
    return watch.wake_status === watch.state && watch.queued_wake_count === 0;
  }
  if (watch.wake_status !== "unavailable" && watch.queued_wake_count !== 0) return false;
  return watch.state === "active" || watch.wake_status === "not_applicable" || watch.wake_status === "unavailable";
}

// A POST acknowledgement can be stale or refer to a different version. The
// mounted panel announces intake and wake outcomes only after the exact action
// and its queue state survive a separate session-registry read.
export async function loadConfirmedWatchActionReadback(
  before: SessionWatch,
  recorded: SessionWatch,
  action: WatchAction,
  request: (path: string) => Promise<unknown> = (path) => requestRegistry<unknown>(path),
): Promise<SessionWatch[]> {
  const nextRevision = action.kind === "wake" ? before.revision : before.revision + 1;
  const nextState = action.kind === "wake" ? "active" : action.state;
  if (!objectValue(recorded) || !sameRecordedWatchSnapshot(before, before) ||
    before.id !== recorded.id || !sameRecordedWatchSnapshot({ ...before, state: nextState, revision: nextRevision }, recorded) ||
    (action.kind === "wake" && before.state !== "active") ||
    (action.kind === "state" && (before.state === "revoked" || before.state === action.state)) ||
    recorded.state !== nextState || recorded.revision !== nextRevision ||
    !validRecordedWakeStatus(recorded)) {
    throw new Error("The Watch action response did not match the selected version and state. Refresh before relying on this change.");
  }
  const watches = await loadConfirmedWatchRegistryReadback(recorded, request);
  const confirmed = watches.find((watch) => watch.id === recorded.id);
  if (!confirmed || !validRecordedWakeStatus(confirmed) || confirmed.wake_status !== recorded.wake_status ||
    confirmed.queued_wake_count !== recorded.queued_wake_count) {
    throw new Error("The session Watch action readback no longer matches the recorded queue status. Refresh before relying on this change.");
  }
  return watches;
}

// The comparison route verifies retained source bytes. Bind its source metadata
// back to the exact registry versions before presenting any review result.
export function validateWatchVersionComparison(watch: SessionWatch, sources: WatchImportedSource[], reply: unknown): WatchVersionReview {
  const pair = latestRecordedPair(watch);
  const baseline = pair?.baseline;
  const comparison = pair?.comparison;
  if (watch.state !== "active" || !baseline?.version_id || !comparison?.version_id ||
    !matchesCurrentSource(sources, baseline) || !matchesCurrentSource(sources, comparison)) {
    throw new Error("The selected Watch version pair is unavailable or changed. Refresh the imported sources and try again.");
  }
  const result = objectValue(reply);
  const rows = result?.baseline_assertions;
  const expectedStatus = baseline.sha256 === comparison.sha256 ? "unchanged" : "changed";
  if (!result || !matchesRecordedSource(result.baseline, baseline) || !matchesRecordedSource(result.comparison, comparison) ||
    result.content_status !== expectedStatus || !Array.isArray(rows) ||
    typeof result.total_baseline_assertions !== "number" || !Number.isSafeInteger(result.total_baseline_assertions) || result.total_baseline_assertions < rows.length ||
    typeof result.baseline_assertions_capped !== "boolean" ||
    (result.baseline_assertions_capped !== (result.total_baseline_assertions > rows.length))) {
    throw new Error("The comparison did not match the exact recorded Watch versions. No review result was accepted.");
  }
  const quoteCounts = Object.fromEntries(quoteStatuses.map((status) => [status, 0])) as Record<QuoteStatus, number>;
  for (const row of rows) {
    const status = objectValue(row)?.quote_status;
    if (!quoteStatuses.includes(status as QuoteStatus)) {
      throw new Error("The comparison contained an unrecognized quote status. No review result was accepted.");
    }
    quoteCounts[status as QuoteStatus]++;
  }
  return {
    watchID: watch.id, revision: watch.revision, baseline, comparison, contentStatus: expectedStatus,
    totalBaselineAssertions: result.total_baseline_assertions,
    baselineAssertionsCapped: result.baseline_assertions_capped, quoteCounts,
  };
}

export function WatchRecordedComparison({ review, onOpenDetails }: { review: WatchVersionReview; onOpenDetails: () => void }) {
  return <section className="wsrc-review" aria-label="Recorded Watch version review">
    <strong role="status" aria-live="polite">Reviewed v{review.baseline.number} and v{review.comparison.number}: imported bytes {review.contentStatus === "changed" ? "differ" : "match"}.</strong>
    <p>Session Watch revision {review.revision}. This manual comparison did not change evidence, approval, or wake state.</p>
    <dl>
      <div><dt>Baseline v{review.baseline.number} · {review.baseline.filename}</dt><dd>Version {review.baseline.version_id} · source {review.baseline.source_id} · {review.baseline.byte_length} bytes · SHA-256 {review.baseline.sha256}</dd></div>
      <div><dt>Comparison v{review.comparison.number} · {review.comparison.filename}</dt><dd>Version {review.comparison.version_id} · source {review.comparison.source_id} · {review.comparison.byte_length} bytes · SHA-256 {review.comparison.sha256}</dd></div>
    </dl>
    <p>{review.totalBaselineAssertions} baseline assertion references · {review.quoteCounts.unique} unique exact quote matches · {review.quoteCounts.missing} missing · {review.quoteCounts.repeated} repeated · {review.quoteCounts.baseline_span_unavailable} unavailable spans · {review.quoteCounts.quote_too_large_to_compare} over the quote limit.</p>
    {review.baselineAssertionsCapped && <p>Only the bounded returned rows were checked; some baseline assertions were omitted.</p>}
    <p>Quote presence is lexical only. It does not prove lineage or support, and this review placed no hold.</p>
    <button className="wb-button text-button" type="button" onClick={onOpenDetails}>Load these source IDs in comparison controls</button>
  </section>;
}

export async function loadWatchRecordedVersionReview(
  watch: SessionWatch,
  currentSources: () => WatchImportedSource[],
  request: (path: string) => Promise<unknown> = (path) => requestRegistry<unknown>(path),
): Promise<{ review: WatchVersionReview; watches: SessionWatch[] }> {
  const pair = latestRecordedPair(watch);
  const baseline = pair?.baseline;
  const comparison = pair?.comparison;
  if (watch.state !== "active" || !baseline?.version_id || !comparison?.version_id ||
    baseline.source_id === comparison.source_id ||
    !matchesCurrentSource(currentSources(), baseline) || !matchesCurrentSource(currentSources(), comparison)) {
    throw new Error("The selected Watch version pair is unavailable or changed. Refresh the imported sources and try again.");
  }
  const reply = await request(
    `/api/v1/sources/${encodeURIComponent(baseline.source_id)}/compare/${encodeURIComponent(comparison.source_id)}`,
  );
  const registry = await request("/api/v1/watch/session-sources") as RegistryReply;
  if (registry?.retention !== "process_session_only" || !Array.isArray(registry.watches)) {
    throw new Error("BHG returned an invalid session Watch registry. No review result was accepted.");
  }
  const current = registry.watches.find((entry) => entry.id === watch.id);
  if (!current || !Array.isArray(current.versions) || !sameRecordedVersionPair(watch, current)) {
    throw new Error("The Watch entry changed during review. Select its current versions and try again.");
  }
  return { review: validateWatchVersionComparison(current, currentSources(), reply), watches: registry.watches };
}

// The session Watch records a digest change, while the owner-gated impact API
// assembles current references. Bind both reads to the same recorded version
// pair before showing an operation or offering its separate ledger readback.
export async function loadWatchRecordedImpactReview(
  watch: SessionWatch,
  review: WatchVersionReview,
  currentSources: () => WatchImportedSource[],
  request: (path: string) => Promise<unknown> = (path) => requestRegistry<unknown>(path),
): Promise<{ impact: WatchRecordedImpactReview; watches: SessionWatch[] }> {
  const pair = latestRecordedPair(watch);
  if (watch.state !== "active" ||
    review.watchID !== watch.id || review.revision !== watch.revision || review.contentStatus !== "changed" ||
    !pair || review.baseline.version_id !== pair.baseline.version_id ||
    review.comparison.version_id !== pair.comparison.version_id ||
    review.baseline.number !== pair.baseline.number || review.comparison.number !== pair.comparison.number ||
    review.baseline.source_id !== pair.baseline.source_id || review.comparison.source_id !== pair.comparison.source_id ||
    review.baseline.sha256 !== pair.baseline.sha256 || review.comparison.sha256 !== pair.comparison.sha256 ||
    review.baseline.byte_length !== pair.baseline.byte_length ||
    review.comparison.byte_length !== pair.comparison.byte_length ||
    !matchesCurrentSource(currentSources(), pair.baseline) || !matchesCurrentSource(currentSources(), pair.comparison)) {
    throw new Error("The recorded Watch change is unavailable or changed. Refresh its exact versions before mapping impact.");
  }
  let raw: unknown;
  try {
    raw = await request(
      `/api/v1/sources/${encodeURIComponent(pair.baseline.source_id)}/compare/${encodeURIComponent(pair.comparison.source_id)}/impact`,
    );
  } catch (cause) {
    if (cause instanceof WatchRegistryHTTPError && cause.status === 409) {
      throw new Error("The impact matrix is incomplete (HTTP 409): the exact source or execution evidence could not be trusted. Review the recorded pair and request a fresh impact read. No operation review was accepted.");
    }
    throw new Error("The exact Watch impact read is unavailable. No operation review was accepted.");
  }
  const response = objectValue(raw);
  const references = response?.affected_operations;
  const coverage = objectValue(response?.coverage);
  if (!response || !Array.isArray(references) || references.length > 100 || typeof response.complete !== "boolean" ||
    !coverage || coverage.operation_scope !== "synthetic_invoice_draft_operations_only" ||
    coverage.other_artifact_classes_included !== false || coverage.recipient_lookback_included !== false ||
    !Array.isArray(response.blockers) || (response.complete && response.blockers.length !== 0)) {
    throw new Error("The Watch impact response is malformed. No operation review was accepted.");
  }
  const operations = validateWatchStaleApprovalImpactOperations(references
    .slice(0, WATCH_STALE_APPROVAL_IMPACT_MAX_OPERATIONS)
    .map((entry) => {
      const item = objectValue(entry);
      return item && {
        operation_id: item.operation_id,
        authorization_status: item.authorization_status,
        execution_status: item.execution_status,
      };
    }));
  const omittedCount = references.length - operations.length;
  const validated = validateWatchStaleApprovalImpactPreview(raw, {
    baseline: { id: pair.baseline.source_id, sha256: pair.baseline.sha256 },
    comparison: { id: pair.comparison.source_id, sha256: pair.comparison.sha256 },
  }, operations, response.complete, omittedCount);
  // Keep only the validated reference projection. Source bodies and unknown
  // response fields never enter the mounted Watch review state.
  const preview: WatchStaleApprovalImpactPreview = {
    baseline: { id: pair.baseline.source_id, sha256: pair.baseline.sha256 },
    comparison: { id: pair.comparison.source_id, sha256: pair.comparison.sha256 },
    comparison_lineage_status: validated.comparisonLineageStatus,
    comparison_path: validated.comparisonPath,
    impact_basis: response.impact_basis as string,
    content_status: "changed", complete: response.complete,
    lineage_verified: false, semantic_impact_assessed: false, source_text_included: false,
    provider_writes_enabled: false, proposal_only: true,
    affected_assertions: (response.affected_assertions as WatchImpactAssertionReference[]).map((item) => ({
      assertion_id: item.assertion_id, version: item.version, source_id: item.source_id,
      source_sha256: item.source_sha256, path: [...item.path],
    })),
    affected_operations: validated.operations,
  };
  let watches: SessionWatch[];
  try {
    watches = await loadConfirmedWatchRegistryReadback(watch, request);
  } catch {
    throw new Error("The recorded Watch source changed or its readback is unavailable. No operation review was accepted.");
  }
  if (!matchesCurrentSource(currentSources(), pair.baseline) || !matchesCurrentSource(currentSources(), pair.comparison)) {
    throw new Error("An imported source changed during Watch impact review. No operation review was accepted.");
  }
  return {
    impact: {
      watchID: watch.id, revision: watch.revision,
      baselineVersionID: pair.baseline.version_id, comparisonVersionID: pair.comparison.version_id,
      preview, operations, omittedCount,
    },
    watches,
  };
}

class WatchRegistryHTTPError extends Error {
  constructor(readonly status: number, message: string) {
    super(message);
  }
}

async function requestRegistry<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, {
    credentials: "same-origin",
    cache: "no-store",
    ...init,
    headers: { "Content-Type": "application/json", ...init?.headers },
  });
  const payload = await response.json() as T & { error?: string };
  if (!response.ok) throw new WatchRegistryHTTPError(response.status, payload.error || `Watch registry request failed (${response.status}).`);
  return payload;
}

export function watchClassificationLabel(classification: SessionWatch["last_classification"]): string {
  switch (classification) {
    case "changed": return "Digest changed";
    case "unchanged": return "Digest unchanged";
    case "baseline": return "Baseline registered";
    default: return "Classification unavailable";
  }
}

export function watchRegistrationNotice(reply: RegistryReply, source: WatchImportedSource): string {
  const baseline = reply.watch?.versions[0];
  if (reply.retention !== "process_session_only" || !reply.watch ||
    (reply.created !== undefined && typeof reply.created !== "boolean") ||
    !baseline || !matchesRecordedSource({ id: source.id, sha256: source.sha256, byte_length: source.byte_length }, baseline)) {
    throw new Error("The Watch registration did not match the exact imported baseline. Refresh before retrying.");
  }
  return reply.created === true
    ? `Registered ${source.filename} as a session-only baseline. No source text was copied into Watch.`
    : "This exact imported baseline was already registered. No second Watch entry or version was created.";
}

export function watchVersionNotice(reply: RegistryReply, previous: SessionWatch, source: WatchImportedSource): string {
  const current = reply.watch;
  const matchingVersion = current?.versions.find((version) => matchesRecordedSource({
    id: source.id, sha256: source.sha256, byte_length: source.byte_length,
  }, version));
  if (reply.retention !== "process_session_only" || !current || current.id !== previous.id ||
    (reply.version_added !== undefined && typeof reply.version_added !== "boolean") || !matchingVersion) {
    throw new Error("The Watch version did not match the exact imported snapshot. Refresh before retrying.");
  }
  if (reply.version_added !== true) {
    return "This exact imported snapshot was already recorded. No second version or change was created.";
  }
  if (current.current_version !== previous.current_version + 1 || current.revision !== previous.revision + 1 ||
    current.versions[current.versions.length - 1] !== matchingVersion) {
    throw new Error("The Watch version changed during classification. Refresh before retrying.");
  }
  const previousVersion = previous.versions[previous.versions.length - 1];
  const expectedClassification = previousVersion.sha256 === source.sha256 ? "unchanged" : "changed";
  if (current.last_classification !== expectedClassification) {
    throw new Error("The Watch classification did not match the exact selected digests. Refresh before retrying.");
  }
  return `${source.filename} was compared by exact digest and recorded as ${watchClassificationLabel(current.last_classification).toLowerCase()}. This is not a semantic review.`;
}

export function watchCanRecordVersion(state: WatchState): boolean {
  return state === "active";
}

export function watchIntakeStatusText(state: WatchState): string {
  if (state === "paused") return "Paused. No imported source is read until this Watch entry is resumed.";
  if (state === "revoked") return "Revoked. Future source reads are permanently blocked for this Watch entry.";
  return "Active. New snapshots are read only after you select and record a version.";
}

export function watchWakeStatusText(status: string, queuedWakeCount: number): string {
  if (status === "queued") return `${queuedWakeCount} exact-change wake request${queuedWakeCount === 1 ? "" : "s"} queued. This does not start an agent.`;
  if (status === "pending_retry") return "The exact digest change is recorded and ready to queue after a profile opts in.";
  if (status === "no_subscribers") return "No profile is opted into watch.source.changed. Enable this trigger in Events & Agents; no wake was created.";
  if (status === "unavailable") return "The wake coordinator is unavailable. The exact digest change remains recorded.";
  if (status === "cancelled") return "The queued change wake was cancelled. Replaying this version will not create another.";
  if (status === "paused") return "Paused. No further source read or change wake is allowed.";
  if (status === "revoked") return "Revoked. No further source read or change wake is allowed.";
  if (status === "paused_wake_pending_cancellation" || status === "revoked_wake_pending_cancellation") {
    return `${queuedWakeCount} wake request${queuedWakeCount === 1 ? " is" : "s are"} still queued for cancellation; inspect Events & Agents.`;
  }
  return "No changed-digest wake applies to the current version.";
}

export function WatchWakeQueueStatus({ status, queuedWakeCount }: { status: string; queuedWakeCount: number }) {
  return <p className={`wsrc-wake-status wsrc-wake-${status}`} role="status" aria-live="polite">
    {watchWakeStatusText(status, queuedWakeCount)}
  </p>;
}

export function WatchChangedVersionAlert({ watch }: { watch: SessionWatch }) {
  const pair = latestRecordedPair(watch);
  if (watch.versions.length >= 2 && !pair) return <p className="wb-alert error" role="alert">The latest Watch classification cannot be bound to its recorded versions. Refresh before reviewing impact.</p>;
  if (watch.last_classification !== "changed" || !pair) return null;
  return <p className="wb-alert warning" role="alert">
    {watch.state === "active" ? "Latest recorded source change" : "Historical recorded source change"}: v{pair.baseline.number} to v{pair.comparison.number} imported bytes differ.
    {watch.state === "active" ? " Review this exact pair before mapping potential impact." :
      watch.state === "paused" ? " Intake is paused; resume it before reviewing imported sources." : " Intake is revoked and cannot resume."}
    {" "}This alert does not change evidence, hold an assertion, or invalidate approval. Check the saved operation after any separately accepted amendment.
  </p>;
}

export function WatchIntakeStatus({ state }: { state: WatchState }) {
  if (state === "active") return null;
  return <p className="wsrc-intake-status" role="status">{watchIntakeStatusText(state)}</p>;
}

export function WatchSessionRegistryPanel({ sources, onReviewVersions }: Props) {
  const [watches, setWatches] = useState<SessionWatch[]>([]);
  const [review, setReview] = useState<WatchVersionReview | null>(null);
  const [label, setLabel] = useState("");
  const [baselineSourceID, setBaselineSourceID] = useState("");
  const [nextSourceByWatch, setNextSourceByWatch] = useState<Record<string, string>>({});
  const [confirmRevokeID, setConfirmRevokeID] = useState("");
  const [loading, setLoading] = useState(true);
  const [busyID, setBusyID] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [impactReview, setImpactReview] = useState<WatchRecordedImpactReview | null>(null);
  const sourcesRef = useRef(sources);
  const versionInFlight = useRef(false);
  sourcesRef.current = sources;

  const refresh = useCallback(async () => {
    setLoading(true);
    setError("");
    setReview(null);
    setImpactReview(null);
    try {
      const reply = await requestRegistry<RegistryReply>("/api/v1/watch/session-sources");
      if (reply.retention !== "process_session_only" || !Array.isArray(reply.watches)) {
        throw new Error("BHG returned an invalid session Watch registry.");
      }
      setWatches(reply.watches);
    } catch (cause) {
      setWatches([]);
      setError(cause instanceof Error ? cause.message : "Could not load the Watch session registry.");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { void refresh(); }, [refresh]);
  useEffect(() => {
    if (!sources.some((source) => source.id === baselineSourceID)) setBaselineSourceID(sources[0]?.id ?? "");
  }, [baselineSourceID, sources]);

  async function registerWatch(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const source = sources.find((item) => item.id === baselineSourceID);
    if (!source || busyID) return;
    setBusyID("new");
    setError("");
    setNotice("");
    try {
      const reply = await requestRegistry<RegistryReply>("/api/v1/watch/session-sources", {
        method: "POST",
        body: JSON.stringify({ label, source_id: source.id, expected_sha256: source.sha256 }),
      });
      const message = watchRegistrationNotice(reply, source);
      const confirmed = await loadConfirmedWatchRegistryReadback(reply.watch as SessionWatch);
      setWatches(confirmed);
      setReview(null);
      setImpactReview(null);
      setLabel("");
      setNotice(message);
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "Could not register this imported snapshot.";
      await refresh();
      setError(message);
    } finally {
      setBusyID("");
    }
  }

  async function addVersion(watch: SessionWatch) {
    const source = sources.find((item) => item.id === nextSourceByWatch[watch.id]);
    if (!source || watch.state !== "active" || busyID || versionInFlight.current ||
      watch.versions.some((version) => version.source_id === source.id)) return;
    versionInFlight.current = true;
    setNextSourceByWatch((current) => ({ ...current, [watch.id]: "" }));
    setBusyID(watch.id);
    setError("");
    setNotice("");
    try {
      const reply = await requestRegistry<RegistryReply>(`/api/v1/watch/session-sources/${encodeURIComponent(watch.id)}/versions`, {
        method: "POST",
        body: JSON.stringify({ expected_revision: watch.revision, source_id: source.id, expected_sha256: source.sha256 }),
      });
      const message = watchVersionNotice(reply, watch, source);
      const confirmed = await loadConfirmedWatchRegistryReadback(reply.watch as SessionWatch);
      setWatches(confirmed);
      setReview(null);
      setImpactReview(null);
      setNotice(message);
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "Could not add this imported snapshot.";
      await refresh();
      setError(message);
    } finally {
      versionInFlight.current = false;
      setBusyID("");
    }
  }

  async function queueWake(watch: SessionWatch) {
    if (busyID || watch.state !== "active") return;
    setBusyID(watch.id);
    setError("");
    setNotice("");
    try {
      const reply = await requestRegistry<RegistryReply>(`/api/v1/watch/session-sources/${encodeURIComponent(watch.id)}/wake`, { method: "POST" });
      if (!reply.watch || reply.retention !== "process_session_only") throw new Error("BHG did not return the Watch queue status.");
      const confirmed = await loadConfirmedWatchActionReadback(watch, reply.watch, { kind: "wake" });
      setWatches(confirmed);
      setReview(null);
      setImpactReview(null);
      setNotice(watchWakeStatusText(reply.watch.wake_status, reply.watch.queued_wake_count));
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "Could not queue the Watch change notification.";
      await refresh();
      setError(message);
    } finally {
      setBusyID("");
    }
  }

  async function reviewRecordedVersions(watch: SessionWatch) {
    if (busyID || watch.state !== "active" || watch.versions.length < 2) return;
    setBusyID(watch.id);
    setError("");
    setNotice("");
    setReview(null);
    setImpactReview(null);
    try {
      const result = await loadWatchRecordedVersionReview(watch, () => sourcesRef.current);
      setWatches(result.watches);
      setReview(result.review);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not review the recorded Watch versions.");
    } finally {
      setBusyID("");
    }
  }

  async function reviewRecordedImpact(watch: SessionWatch, selectedReview: WatchVersionReview) {
    if (busyID || watch.state !== "active" || selectedReview.contentStatus !== "changed") return;
    setBusyID(watch.id);
    setError("");
    setImpactReview(null);
    try {
      const result = await loadWatchRecordedImpactReview(watch, selectedReview, () => sourcesRef.current);
      setWatches(result.watches);
      setImpactReview(result.impact);
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "The exact Watch impact could not be verified.";
      await refresh();
      setError(message);
    } finally {
      setBusyID("");
    }
  }

  async function setWatchState(watch: SessionWatch, state: SessionWatch["state"]) {
    if (busyID) return;
    setBusyID(watch.id);
    setError("");
    setNotice("");
    try {
      const reply = await requestRegistry<RegistryReply>(`/api/v1/watch/session-sources/${encodeURIComponent(watch.id)}/state`, {
        method: "POST",
        body: JSON.stringify({ expected_revision: watch.revision, state }),
      });
      if (!reply.watch || reply.retention !== "process_session_only") throw new Error("BHG did not return the updated Watch state.");
      const confirmed = await loadConfirmedWatchActionReadback(watch, reply.watch, { kind: "state", state });
      setWatches(confirmed);
      setReview(null);
      setImpactReview(null);
      setConfirmRevokeID("");
      setNotice(state === "revoked" ? "Watch intake was revoked. Imported evidence remains unchanged." : `This Watch entry is ${state}.`);
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "Could not update this Watch entry.";
      await refresh();
      setError(message);
    } finally {
      setBusyID("");
    }
  }

  return <section className="wsrc-panel" aria-labelledby="wsrc-title">
    <header className="wsrc-heading">
      <div><span className="wb-overline">F19 · MANUAL SNAPSHOT REGISTRY</span><h3 id="wsrc-title">Track imported versions</h3></div>
      <span className="wsrc-retention">Session only</span>
    </header>
    <p className="wsrc-boundary">Watch indexes only snapshots already imported into this BHG session. It does not fetch a URL, run on a schedule, or inspect document meaning. A restart clears this session registry; source retention is governed by the Evidence shelf.</p>
    <form className="wsrc-register" onSubmit={(event) => void registerWatch(event)}>
      <label className="wb-field"><span>Watch label</span><input value={label} maxLength={120} onChange={(event) => setLabel(event.target.value)} placeholder="For example, vendor agreement" required /></label>
      <label className="wb-field"><span>Imported baseline</span><select value={baselineSourceID} onChange={(event) => setBaselineSourceID(event.target.value)} disabled={sources.length === 0 || loading} required>
        <option value="">Choose an imported snapshot</option>
        {sources.map((source) => <option key={source.id} value={source.id}>{source.filename} · {source.sha256.slice(0, 12)}</option>)}
      </select></label>
      <button className="wb-button secondary" type="submit" disabled={!label.trim() || !baselineSourceID || Boolean(busyID) || loading}>{busyID === "new" ? "Registering…" : "Register imported snapshot"}</button>
    </form>
    {error && <p className="wb-alert error" role="alert">{error}</p>}
    {notice && <p className="wb-alert" role="status" aria-live="polite">{notice}</p>}
    {loading && <p className="wsrc-empty" role="status">Loading this session’s Watch entries…</p>}
    {!loading && watches.length === 0 && <p className="wsrc-empty">No Watch entries in this session yet. Register an imported snapshot to set a baseline.</p>}
    {!loading && watches.length > 0 && <div className="wsrc-list" aria-label="Session Watch entries">
      {watches.map((watch) => {
        const availableSources = sources.filter((source) => !watch.versions.some((version) => version.source_id === source.id));
        const nextSourceID = nextSourceByWatch[watch.id] ?? "";
        const selectedSourceAvailable = availableSources.some((source) => source.id === nextSourceID);
        return <article className="wsrc-entry" key={watch.id}>
          <div className="wsrc-entry-heading"><div><strong>{watch.label}</strong><span>{watch.state} · revision {watch.revision} · {watch.versions.length} source version{watch.versions.length === 1 ? "" : "s"}</span></div><span className={`wsrc-state wsrc-state-${watch.state}`}>{watch.state}</span></div>
          <WatchIntakeStatus state={watch.state} />
          <p className="wsrc-classification" role="status">{watchClassificationLabel(watch.last_classification)} · current v{watch.current_version}</p>
          <WatchChangedVersionAlert watch={watch} />
          <WatchWakeQueueStatus status={watch.wake_status} queuedWakeCount={watch.queued_wake_count} />
          <ol className="wsrc-versions">{watch.versions.map((version) => <li key={`${version.number}:${version.source_id}`}>
            <span><strong>v{version.number} · {version.filename}</strong><small>{version.byte_length} bytes · SHA-256 {version.sha256.slice(0, 16)}…</small></span>
          </li>)}</ol>
          {watch.state === "active" && (watch.wake_status === "pending_retry" || watch.wake_status === "unavailable") && <button className="wb-button secondary" type="button" disabled={Boolean(busyID)} onClick={() => void queueWake(watch)}>{busyID === watch.id ? "Queueing..." : "Retry change wake"}</button>}
          {watchCanRecordVersion(watch.state) && <div className="wsrc-add-version">
            <label className="wb-field"><span>Add an imported version</span><select value={nextSourceID} onChange={(event) => setNextSourceByWatch((current) => ({ ...current, [watch.id]: event.target.value }))} disabled={availableSources.length === 0 || Boolean(busyID)}>
              <option value="">Choose a new imported snapshot</option>
              {availableSources.map((source) => <option key={source.id} value={source.id}>{source.filename} · {source.sha256.slice(0, 12)}</option>)}
            </select></label>
            <button className="wb-button secondary" type="button" disabled={!selectedSourceAvailable || Boolean(busyID)} onClick={() => void addVersion(watch)}>{busyID === watch.id ? "Comparing digests…" : "Record version"}</button>
          </div>}
          {watch.versions.length >= 2 && <button className="wb-button secondary" type="button" disabled={watch.state !== "active" || Boolean(busyID)} onClick={() => void reviewRecordedVersions(watch)}>{busyID === watch.id ? "Reviewing recorded versions..." : "Review latest recorded version pair"}</button>}
          {review?.watchID === watch.id && review.revision === watch.revision &&
            review.baseline.version_id === watch.versions[watch.versions.length - 2]?.version_id &&
            review.comparison.version_id === watch.versions[watch.versions.length - 1]?.version_id &&
            matchesCurrentSource(sources, review.baseline) && matchesCurrentSource(sources, review.comparison) &&
            <>
              <WatchRecordedComparison review={review} onOpenDetails={() => onReviewVersions(review.baseline.source_id, review.comparison.source_id)} />
              {review.contentStatus === "changed" && <>
                <button className="wb-button secondary" type="button" disabled={Boolean(busyID)} onClick={() => void reviewRecordedImpact(watch, review)}>
                  {busyID === watch.id ? "Mapping saved work..." : impactReview?.watchID === watch.id ? "Refresh potential impact for recorded pair" : "Map potential impact for recorded pair"}
                </button>
                {impactReview?.watchID === watch.id && impactReview.revision === watch.revision &&
                  impactReview.baselineVersionID === review.baseline.version_id &&
                  impactReview.comparisonVersionID === review.comparison.version_id &&
                  <div className="wsrc-review" aria-label="Recorded Watch potential impact">
                    <p role="status">Current read-only impact for Watch revision {watch.revision}: {impactReview.preview.affected_assertions.length} assertion references and {impactReview.preview.affected_operations.length} saved draft operation references. {impactReview.preview.complete ? "The bounded invoice-draft scan completed; other artifact classes were not assessed." : "The scan is incomplete; omitted work may be affected."} The recorded source change alone did not invalidate approval.</p>
                    <WatchStaleApprovalImpactPanel
                      impactRevision={JSON.stringify([impactReview.preview.baseline.id, impactReview.preview.baseline.sha256, impactReview.preview.comparison.id, impactReview.preview.comparison.sha256])}
                      impactPreview={impactReview.preview}
                      operations={impactReview.operations}
                      complete={impactReview.preview.complete}
                      omittedCount={impactReview.omittedCount}
                    />
                  </div>}
              </>}
            </>}
          <div className="wsrc-state-actions">
            {watch.state !== "revoked" && <button className="wb-button text-button" type="button" disabled={Boolean(busyID) || watch.state === "active"} onClick={() => void setWatchState(watch, "active")}>Resume</button>}
            {watch.state === "active" && <button className="wb-button text-button" type="button" disabled={Boolean(busyID)} onClick={() => void setWatchState(watch, "paused")}>Pause intake</button>}
            {watch.state !== "revoked" && <button className="wb-button text-button" type="button" disabled={Boolean(busyID)} onClick={() => setConfirmRevokeID(watch.id)}>Revoke</button>}
          </div>
          {confirmRevokeID === watch.id && <div className="wsrc-revoke" role="group" aria-label={`Revoke ${watch.label} watch intake`}>
            <p>Revoke future snapshot intake for this Watch entry? Its session history stays visible, and imported evidence is untouched.</p>
            <button className="wb-button secondary" type="button" disabled={Boolean(busyID)} onClick={() => setConfirmRevokeID("")}>Keep active</button>
            <button className="wb-button danger" type="button" disabled={Boolean(busyID)} onClick={() => void setWatchState(watch, "revoked")}>Confirm revocation</button>
          </div>}
        </article>;
      })}
    </div>}
  </section>;
}

export default WatchSessionRegistryPanel;
