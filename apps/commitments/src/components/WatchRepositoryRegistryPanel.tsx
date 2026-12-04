import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { WATCH_APPROVAL_READINESS_MAX_AGE_MS, requestWatchApprovalReadiness, type WatchApprovalReadinessRecord } from "./WatchStaleApprovalImpactPanel";
import "./watch-session-registry-panel.css";

const registryPath = "/api/v1/watch/repository-registry";
const retention = "synthetic_repository_test_only_unqualified";
const sha256Pattern = /^[0-9a-f]{64}$/;
const operationIDPattern = /^op_[a-f0-9]{32}$/;

export type WatchRepositoryImportedSource = {
  id: string;
  filename: string;
  byte_length: number;
  sha256: string;
  created_at: string;
};

type WatchRepositoryVersion = {
  version_id: string;
  number: number;
  source_id: string;
  sha256: string;
  byte_length: number;
  imported_at: string;
  recorded_at: string;
};

type WatchRepositoryImpact = {
  complete: boolean;
  lineagePath: string[];
  assertions: WatchRepositoryAssertionReference[];
  operations: WatchRepositoryOperationReference[];
};

type WatchRepositoryAssertionReference = {
  assertion_id: string;
  version: number;
  source_id: string;
  source_sha256: string;
  path: string[];
  quote_status: string;
  potentially_affected: true;
};

type WatchRepositoryOperationReference = {
  operation_id: string;
  authorization_status: string;
  execution_status: string;
  evidence: {
    assertion_id: string;
    version: number;
    current_version: number;
    current_version_match: boolean;
    current_source_match: boolean;
    source_id: string;
    source_sha256: string;
  }[];
};

type WatchRepositoryChange = {
  sequence: number;
  classification: "changed" | "unchanged";
  baseline: WatchRepositoryVersion;
  comparison: WatchRepositoryVersion;
  impact: WatchRepositoryImpact | null;
};

export type WatchRepositoryRecord = {
  id: string;
  label: string;
  state: "active" | "paused" | "revoked";
  revision: number;
  current_version: number;
  last_classification: "baseline" | "changed" | "unchanged";
  versions: WatchRepositoryVersion[];
  changes: WatchRepositoryChange[];
};

export type WatchRepositoryOutcome = {
  watchID: string;
  kind: "baseline" | "changed" | "unchanged" | "unassessable" | "replay" | "paused" | "active" | "revoked";
};

export type WatchRepositoryRequest = (path: string, init?: RequestInit) => Promise<unknown>;

export type WatchRepositoryRunOnceReadiness = {
  watch_id: string;
  revision: number;
  watch_state: WatchRepositoryRecord["state"];
  source_id: string;
  source_sha256: string;
  source_byte_length: number;
  source_status: "durable_exact_source_unverified";
  grant_status: "service_grant_verifier_unavailable";
  grant_scope: "watch.imported_snapshot.read";
  grant_purpose: "watch.source.classify";
  run_once_enabled: false;
  read_only: true;
  source_text_included: false;
  wake_queued: false;
  provider_writes_enabled: false;
};

type Props = {
  sources: WatchRepositoryImportedSource[];
};

function record(value: unknown): Record<string, unknown> | null {
  return value !== null && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : null;
}

function hasOnlyKeys(value: Record<string, unknown>, keys: string[]): boolean {
  return Object.keys(value).every((key) => keys.includes(key));
}

function validIdentity(value: unknown): value is string {
  return typeof value === "string" && /^[A-Za-z0-9_:-]{1,160}$/.test(value);
}

function validStatusToken(value: unknown): value is string {
  return typeof value === "string" && /^[a-z_-]{1,40}$/.test(value);
}

function validTime(value: unknown): value is string {
  return typeof value === "string" && value.length > 0 && Number.isFinite(Date.parse(value));
}

function validSource(source: WatchRepositoryImportedSource): boolean {
  return validIdentity(source.id) && sha256Pattern.test(source.sha256) &&
    Number.isSafeInteger(source.byte_length) && source.byte_length >= 0 && validTime(source.created_at);
}

function versionMatchesSource(version: WatchRepositoryVersion, source: WatchRepositoryImportedSource): boolean {
  return version.source_id === source.id && version.sha256 === source.sha256 && version.byte_length === source.byte_length;
}

function sameVersion(left: WatchRepositoryVersion, right: WatchRepositoryVersion): boolean {
  return left.version_id === right.version_id && left.number === right.number && left.source_id === right.source_id &&
    left.sha256 === right.sha256 && left.byte_length === right.byte_length &&
    left.imported_at === right.imported_at && left.recorded_at === right.recorded_at;
}

function sameChange(left: WatchRepositoryChange, right: WatchRepositoryChange): boolean {
  return left.sequence === right.sequence && left.classification === right.classification &&
    sameVersion(left.baseline, right.baseline) && sameVersion(left.comparison, right.comparison) &&
    JSON.stringify(left.impact) === JSON.stringify(right.impact);
}

function parseVersion(value: unknown): WatchRepositoryVersion {
  const item = record(value);
  if (!item || !hasOnlyKeys(item, ["version_id", "number", "source_id", "sha256", "byte_length", "imported_at", "recorded_at"]) ||
    !validIdentity(item.version_id) || !validIdentity(item.source_id) || typeof item.sha256 !== "string" || !sha256Pattern.test(item.sha256) ||
    !Number.isSafeInteger(item.number) || (item.number as number) < 1 || !Number.isSafeInteger(item.byte_length) ||
    (item.byte_length as number) < 0 || !validTime(item.imported_at) || !validTime(item.recorded_at)) {
    throw new Error("Watch returned an invalid version. Refresh before another action.");
  }
  return {
    version_id: item.version_id, number: item.number as number, source_id: item.source_id, sha256: item.sha256,
    byte_length: item.byte_length as number, imported_at: item.imported_at, recorded_at: item.recorded_at,
  };
}

function redactedAssertionReference(value: unknown): boolean {
  const row = record(value);
  return row !== null && hasOnlyKeys(row, ["assertion_id", "version", "source_id", "source_sha256", "path", "quote_status", "potentially_affected"]) &&
    validIdentity(row.assertion_id) && Number.isSafeInteger(row.version) && (row.version as number) > 0 &&
    validIdentity(row.source_id) && typeof row.source_sha256 === "string" && sha256Pattern.test(row.source_sha256) &&
    Array.isArray(row.path) && row.path.length > 0 && row.path.length <= 64 && row.path.every(validIdentity) &&
    validStatusToken(row.quote_status) &&
    row.potentially_affected === true;
}

function redactedOperationReference(value: unknown): boolean {
  const row = record(value);
  return row !== null && hasOnlyKeys(row, ["operation_id", "authorization_status", "execution_status", "evidence"]) &&
    validIdentity(row.operation_id) && validStatusToken(row.authorization_status) && validStatusToken(row.execution_status) &&
    Array.isArray(row.evidence) && row.evidence.length > 0 && row.evidence.every((value: unknown) => {
      const evidence = record(value);
      return evidence !== null && hasOnlyKeys(evidence, ["assertion_id", "version", "current_version", "current_version_match", "current_source_match", "source_id", "source_sha256"]) &&
        validIdentity(evidence.assertion_id) && Number.isSafeInteger(evidence.version) && (evidence.version as number) > 0 &&
        Number.isSafeInteger(evidence.current_version) && (evidence.current_version as number) > 0 &&
        typeof evidence.current_version_match === "boolean" && typeof evidence.current_source_match === "boolean" &&
        validIdentity(evidence.source_id) && typeof evidence.source_sha256 === "string" && sha256Pattern.test(evidence.source_sha256);
    });
}

function validImpactRelationships(
  path: string[], assertions: WatchRepositoryAssertionReference[], operations: WatchRepositoryOperationReference[],
  baseline: WatchRepositoryVersion, comparison: WatchRepositoryVersion,
): boolean {
  if (path.length < 2 || path.length > 64 || path[0] !== baseline.source_id ||
    path[path.length - 1] !== comparison.source_id || !path.every(validIdentity) ||
    new Set(path).size !== path.length || assertions.length > 5000 || operations.length > 100) return false;
  const byVersion = new Map<string, WatchRepositoryAssertionReference>();
  for (const assertion of assertions) {
    const pathIndex = path.indexOf(assertion.source_id);
    const key = `${assertion.assertion_id}/${assertion.version}`;
    if (pathIndex < 0 || assertion.path.length !== pathIndex + 1 ||
      !assertion.path.every((id, index) => id === path[index]) || byVersion.has(key) ||
      (assertion.source_id === baseline.source_id && assertion.source_sha256 !== baseline.sha256) ||
      (assertion.source_id === comparison.source_id && assertion.source_sha256 !== comparison.sha256)) return false;
    byVersion.set(key, assertion);
  }
  const operationIDs = new Set<string>();
  for (const operation of operations) {
    if (operationIDs.has(operation.operation_id)) return false;
    operationIDs.add(operation.operation_id);
    const evidenceKeys = new Set<string>();
    for (const evidence of operation.evidence) {
      const key = `${evidence.assertion_id}/${evidence.version}`;
      const retained = byVersion.get(key);
      const current = byVersion.get(`${evidence.assertion_id}/${evidence.current_version}`);
      if (evidenceKeys.has(key) || !retained || !current ||
        retained.source_id !== evidence.source_id || retained.source_sha256 !== evidence.source_sha256 ||
        evidence.current_version_match !== (evidence.version === evidence.current_version) ||
        evidence.current_source_match !== (evidence.source_id === current.source_id && evidence.source_sha256 === current.source_sha256)) return false;
      evidenceKeys.add(key);
    }
  }
  return true;
}

function parseChange(value: unknown, baseline: WatchRepositoryVersion, comparison: WatchRepositoryVersion): WatchRepositoryChange {
  const item = record(value);
  if (!item || !hasOnlyKeys(item, ["sequence", "classification", "baseline", "comparison", "impact_references", "recorded_at"]) ||
    item.sequence !== comparison.number || !validTime(item.recorded_at) || item.recorded_at !== comparison.recorded_at ||
    !["changed", "unchanged"].includes(String(item.classification)) ||
    !sameVersion(parseVersion(item.baseline), baseline) || !sameVersion(parseVersion(item.comparison), comparison)) {
    throw new Error("Watch returned a version change outside the recorded source pair.");
  }
  const expected = baseline.sha256 === comparison.sha256 ? "unchanged" : "changed";
  if (item.classification !== expected) throw new Error("Watch returned a classification that conflicts with the exact digests.");
  let impact: WatchRepositoryImpact | null = null;
  if (expected === "changed") {
    const references = record(item.impact_references);
    const assertions = references?.assertions === null ? [] : references?.assertions;
    const operations = references?.operations === null ? [] : references?.operations;
    if (!references || !hasOnlyKeys(references, ["baseline_source_id", "baseline_sha256", "comparison_source_id", "comparison_sha256", "lineage_path", "complete", "assertions", "operations"]) ||
      references.baseline_source_id !== baseline.source_id || references.baseline_sha256 !== baseline.sha256 ||
      references.comparison_source_id !== comparison.source_id || references.comparison_sha256 !== comparison.sha256 ||
      typeof references.complete !== "boolean" || !Array.isArray(references.lineage_path) ||
      !Array.isArray(assertions) || !Array.isArray(operations) ||
      !assertions.every(redactedAssertionReference) || !operations.every(redactedOperationReference) ||
      !validImpactRelationships(references.lineage_path as string[], assertions as WatchRepositoryAssertionReference[],
        operations as WatchRepositoryOperationReference[], baseline, comparison)) {
      throw new Error("Watch returned impact references outside the exact source pair.");
    }
    impact = {
      complete: references.complete,
      lineagePath: [...references.lineage_path as string[]],
      assertions: assertions as WatchRepositoryAssertionReference[],
      operations: operations as WatchRepositoryOperationReference[],
    };
  } else if (item.impact_references !== undefined) {
    throw new Error("An unchanged digest cannot carry changed-source impact references.");
  }
  return { sequence: comparison.number, classification: expected, baseline, comparison, impact };
}

export function parseWatchRepositoryRecord(value: unknown): WatchRepositoryRecord {
  const item = record(value);
  const rawChanges = item?.changes === null ? [] : item?.changes;
  if (!item || !hasOnlyKeys(item, ["id", "label", "state", "revision", "current_version", "last_classification", "versions", "changes", "created_at", "updated_at", "retention"]) ||
    !validIdentity(item.id) || typeof item.label !== "string" || !item.label.trim() || item.label.length > 120 ||
    !["active", "paused", "revoked"].includes(String(item.state)) ||
    !Number.isSafeInteger(item.revision) || (item.revision as number) < 1 ||
    !Number.isSafeInteger(item.current_version) || !Array.isArray(item.versions) || !Array.isArray(rawChanges) ||
    item.versions.length < 1 || item.versions.length > 32 || item.current_version !== item.versions.length ||
    rawChanges.length !== item.versions.length - 1 || !validTime(item.created_at) || !validTime(item.updated_at) ||
    item.retention !== retention) {
    throw new Error("Watch returned an invalid repository record. No result was accepted.");
  }
  const versions = item.versions.map(parseVersion);
  if (versions.some((version, index) => version.number !== index + 1) ||
    new Set(versions.map((version) => version.version_id)).size !== versions.length ||
    new Set(versions.map((version) => version.source_id)).size !== versions.length) {
    throw new Error("Watch returned an inconsistent version history. No result was accepted.");
  }
  const changes = rawChanges.map((change, index) => parseChange(change, versions[index], versions[index + 1]));
  const classification = changes.length === 0 ? "baseline" : changes[changes.length - 1].classification;
  if (item.last_classification !== classification || (item.revision as number) < versions.length) {
    throw new Error("Watch returned an inconsistent classification. No result was accepted.");
  }
  return {
    id: item.id, label: item.label, state: item.state as WatchRepositoryRecord["state"],
    revision: item.revision as number, current_version: versions.length, last_classification: classification,
    versions, changes,
  };
}

function parseReply(value: unknown): Record<string, unknown> {
  const reply = record(value);
  if (!reply || !hasOnlyKeys(reply, ["retention", "source_text_included", "provider_writes_enabled", "watches", "watch", "created", "version_added"]) ||
    reply.retention !== retention || reply.source_text_included !== false || reply.provider_writes_enabled !== false) {
    throw new Error("Watch repository qualification or redaction could not be confirmed. No result was accepted.");
  }
  return reply;
}

export async function loadWatchRepositoryRecords(request: WatchRepositoryRequest): Promise<WatchRepositoryRecord[]> {
  const reply = parseReply(await request(registryPath));
  const rows = reply.watches === undefined ? [] : reply.watches;
  if (!Array.isArray(rows) || reply.watch !== undefined || reply.created !== undefined || reply.version_added !== undefined) {
    throw new Error("Watch returned an invalid repository list. No result was accepted.");
  }
  const watches = rows.map(parseWatchRepositoryRecord);
  if (new Set(watches.map((watch) => watch.id)).size !== watches.length) {
    throw new Error("Watch returned duplicate repository records. No result was accepted.");
  }
  return watches;
}

function mutationWatch(reply: Record<string, unknown>): WatchRepositoryRecord {
  if (reply.watches !== undefined) throw new Error("Watch returned an ambiguous repository mutation. No result was accepted.");
  return parseWatchRepositoryRecord(reply.watch);
}

export async function registerWatchRepositorySource(
  label: string, source: WatchRepositoryImportedSource, currentSources: () => WatchRepositoryImportedSource[], request: WatchRepositoryRequest,
): Promise<{ watch: WatchRepositoryRecord; outcome: WatchRepositoryOutcome }> {
  if (!label.trim() || label.length > 120 || !validSource(source) ||
    !currentSources().some((item) => item.id === source.id && item.sha256 === source.sha256 && item.byte_length === source.byte_length)) {
    throw new Error("Select one current imported source and its exact digest before registering Watch.");
  }
  const reply = parseReply(await request(registryPath, {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ label: label.trim(), source_id: source.id, expected_sha256: source.sha256 }),
  }));
  const watch = mutationWatch(reply);
  if (reply.version_added !== undefined || (reply.created !== undefined && typeof reply.created !== "boolean") ||
    watch.label !== label.trim() || !versionMatchesSource(watch.versions[0], source) ||
    !currentSources().some((item) => item.id === source.id && item.sha256 === source.sha256 && item.byte_length === source.byte_length)) {
    throw new Error("The registered Watch baseline did not match the selected imported source. Refresh before retrying.");
  }
  return { watch, outcome: { watchID: watch.id, kind: reply.created === true ? "baseline" : "replay" } };
}

export async function classifyWatchRepositorySource(
  watch: WatchRepositoryRecord, source: WatchRepositoryImportedSource, currentSources: () => WatchRepositoryImportedSource[], request: WatchRepositoryRequest,
): Promise<{ watch: WatchRepositoryRecord; outcome: WatchRepositoryOutcome }> {
  if (watch.state !== "active" || !validSource(source) ||
    !currentSources().some((item) => item.id === source.id && item.sha256 === source.sha256 && item.byte_length === source.byte_length)) {
    throw new Error("Watch is not active or the selected imported source changed. No source read was requested.");
  }
  const reply = parseReply(await request(`${registryPath}/${encodeURIComponent(watch.id)}/classify`, {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ expected_revision: watch.revision, source_id: source.id, expected_sha256: source.sha256 }),
  }));
  const current = mutationWatch(reply);
  if (reply.created !== undefined || (reply.version_added !== undefined && typeof reply.version_added !== "boolean") ||
    current.id !== watch.id || current.label !== watch.label ||
    !currentSources().some((item) => item.id === source.id && item.sha256 === source.sha256 && item.byte_length === source.byte_length)) {
    throw new Error("The Watch classification did not match the exact selected source. Refresh before retrying.");
  }
  if (reply.version_added !== true) {
    if (current.state !== watch.state || current.revision !== watch.revision ||
      current.current_version !== watch.current_version ||
      current.last_classification !== watch.last_classification ||
      !watch.versions.every((version, index) => sameVersion(version, current.versions[index])) ||
      !watch.changes.every((change, index) => sameChange(change, current.changes[index]))) {
      throw new Error("The Watch replay changed the retained revision or impact. Reload the registry before retrying.");
    }
    if (!current.versions.some((version) => versionMatchesSource(version, source))) {
      throw new Error("Watch reported a replay without a matching recorded version. No result was accepted.");
    }
    return { watch: current, outcome: { watchID: watch.id, kind: "replay" } };
  }
  if (current.state !== "active" || current.revision !== watch.revision + 1 ||
    current.current_version !== watch.current_version + 1 ||
    !watch.versions.every((version, index) => sameVersion(version, current.versions[index])) ||
    !watch.changes.every((change, index) => sameChange(change, current.changes[index])) ||
    !versionMatchesSource(current.versions[current.versions.length - 1], source)) {
    throw new Error("The Watch version changed during classification. Refresh before retrying.");
  }
  const change = current.changes[current.changes.length - 1];
  const kind = change.classification === "unchanged" ? "unchanged" : change.impact?.complete ? "changed" : "unassessable";
  return { watch: current, outcome: { watchID: watch.id, kind } };
}

export async function setWatchRepositoryState(
  watch: WatchRepositoryRecord, state: WatchRepositoryRecord["state"], request: WatchRepositoryRequest,
): Promise<{ watch: WatchRepositoryRecord; outcome: WatchRepositoryOutcome }> {
  if (watch.state === "revoked" || (state !== "active" && state !== "paused" && state !== "revoked") ||
    (state === "active" && watch.state !== "paused")) {
    throw new Error("This Watch intake cannot make the selected state transition.");
  }
  const reply = parseReply(await request(`${registryPath}/${encodeURIComponent(watch.id)}/state`, {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ expected_revision: watch.revision, state }),
  }));
  const current = mutationWatch(reply);
  if (reply.created !== undefined || reply.version_added !== undefined || current.id !== watch.id || current.state !== state ||
    current.current_version !== watch.current_version || current.last_classification !== watch.last_classification ||
    !watch.versions.every((version, index) => sameVersion(version, current.versions[index])) ||
    !watch.changes.every((change, index) => sameChange(change, current.changes[index])) ||
    current.revision !== watch.revision + (state === watch.state ? 0 : 1)) {
    throw new Error("The Watch state response did not match the exact revision. Refresh before retrying.");
  }
  return { watch: current, outcome: { watchID: watch.id, kind: state } };
}

export function watchRepositoryOutcomeText(outcome: WatchRepositoryOutcome): string {
  switch (outcome.kind) {
    case "baseline": return "Baseline version pinned to the selected imported source ID, byte length, and SHA-256. No source text was copied into Watch.";
    case "changed": return "The selected version has a changed digest. Bounded potential-impact references were retained; semantic impact was not assessed.";
    case "unchanged": return "The selected version has an unchanged digest. No changed-source impact read was needed.";
    case "unassessable": return "The source digest changed, but the retained impact set is incomplete. Omitted items may be affected; no approval or action changed.";
    case "replay": return "This exact source version was already recorded. Replay created no second version or change.";
    case "paused": return "Watch intake paused. No new source classification is available until resumed.";
    case "active": return "Watch intake resumed. New versions still require an explicit imported-source selection.";
    case "revoked": return "Watch intake revoked. No new source classification is available for this record.";
  }
}

export function WatchRepositoryStatus({ outcome, error }: { outcome: WatchRepositoryOutcome | null; error: string }) {
  if (error) return <p className="wb-alert error" role="alert">Review unassessable: {error} No version or state change was confirmed. Reload the registry before another action.</p>;
  if (!outcome) return null;
  return <p className={outcome.kind === "unassessable" ? "wb-alert warning" : "wb-alert"} role="status">{watchRepositoryOutcomeText(outcome)}</p>;
}

// This GET exposes retained reference metadata and an explicit missing-grant
// blocker. It cannot request a source read or grant and never starts RunOnce.
export async function readWatchRepositoryRunOnceReadiness(
  watch: WatchRepositoryRecord, request: WatchRepositoryRequest,
): Promise<WatchRepositoryRunOnceReadiness> {
  const current = watch.versions[watch.versions.length - 1];
  const value = record(await request(`${registryPath}/${encodeURIComponent(watch.id)}/run-once-readiness`, { method: "GET" }));
  if (!value || !hasOnlyKeys(value, ["watch_id", "revision", "watch_state", "source_id", "source_sha256", "source_byte_length",
    "source_status", "grant_status", "grant_scope", "grant_purpose", "run_once_enabled", "read_only", "source_text_included",
    "wake_queued", "provider_writes_enabled"]) || Object.keys(value).length !== 15 ||
    value.watch_id !== watch.id || value.revision !== watch.revision || value.watch_state !== watch.state ||
    value.source_id !== current.source_id || value.source_sha256 !== current.sha256 || value.source_byte_length !== current.byte_length ||
    value.source_status !== "durable_exact_source_unverified" || value.grant_status !== "service_grant_verifier_unavailable" ||
    value.grant_scope !== "watch.imported_snapshot.read" || value.grant_purpose !== "watch.source.classify" ||
    value.run_once_enabled !== false || value.read_only !== true || value.source_text_included !== false ||
    value.wake_queued !== false || value.provider_writes_enabled !== false) {
    throw new Error("Run-once readiness did not match this exact Watch revision and retained source. Reload before review.");
  }
  return value as WatchRepositoryRunOnceReadiness;
}

export function WatchRepositoryRunOnceReadinessStatus({ status }: { status: WatchRepositoryRunOnceReadiness }) {
  return <div className="wb-alert warning" role="status">
    <strong>Watch source read and wake blocked</strong>
    <p>Watch <code>{status.watch_id}</code> revision {status.revision} ({status.watch_state}); retained source <code>{status.source_id}</code>,
      SHA-256 {status.source_sha256.slice(0, 12)}, {status.source_byte_length} bytes.</p>
    <p>Exact durable source availability is unverified. The service-owned source-read grant verifier is unavailable for scope
      <code> {status.grant_scope}</code> and purpose <code>{status.grant_purpose}</code>. No source read, wake, or provider action was requested.</p>
  </div>;
}

function WatchRepositoryRunOnceReadinessReview({ watch, request }: { watch: WatchRepositoryRecord; request: WatchRepositoryRequest }) {
  const [status, setStatus] = useState<WatchRepositoryRunOnceReadiness | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const inFlight = useRef(false);
  async function read() {
    if (inFlight.current) return;
    inFlight.current = true; setBusy(true); setStatus(null); setError("");
    try { setStatus(await readWatchRepositoryRunOnceReadiness(watch, request)); }
    catch { setError("Exact Watch source-read readiness is unavailable or changed. Reload the registry before review."); }
    finally { inFlight.current = false; setBusy(false); }
  }
  return <section aria-label="Watch source-read readiness">
    <button className="wb-button secondary" type="button" disabled={busy} onClick={() => void read()}>Check exact source-read blocker</button>
    {busy && <p role="status">Reading retained Watch readiness...</p>}
    {error && <p className="wb-alert error" role="alert">{error} No grant or background run was inferred.</p>}
    {status && <WatchRepositoryRunOnceReadinessStatus status={status} />}
  </section>;
}

// A persisted Watch impact is historical. This separate GET asks the execution
// ledger for current approval status; the source-change observation never
// changes an approval on its own.
export async function readWatchRepositoryApproval(
  watch: WatchRepositoryRecord, operationID: string, fetcher?: typeof fetch,
): Promise<WatchApprovalReadinessRecord> {
  const latest = watch.changes[watch.changes.length - 1];
  if (!operationIDPattern.test(operationID) || latest?.classification !== "changed" ||
    latest.sequence !== watch.current_version || !latest.impact?.operations.some((item) => item.operation_id === operationID)) {
    throw new Error("This operation is absent from the exact retained Watch change; no approval was read.");
  }
  return requestWatchApprovalReadiness(operationID, { fetcher });
}

export function WatchRepositoryApprovalReadback({
  operation, record: readback, now = Date.now(),
}: { operation: WatchRepositoryOperationReference; record: WatchApprovalReadinessRecord; now?: number }) {
  if (readback.operation_id !== operation.operation_id ||
    (readback.current && (operation.authorization_status !== "approved" ||
      (operation.execution_status !== "draft" && operation.execution_status !== "pending")))) {
    return <div className="wb-alert warning" role="alert">
      <strong>Conflicting exact approval readback</strong>
      <p>The retained Watch operation activity and approval readback disagree. Refresh the registry and exact ledger status. No approval authority was inferred from this review.</p>
    </div>;
  }
  const deadline = watchRepositoryApprovalReadbackDeadline(readback);
  if (readback.current && (deadline === null || !Number.isFinite(now) || now >= deadline)) {
    return <div className="wb-alert warning" role="alert">
      <strong>Ledger readback: stale</strong>
      <p>The saved approval readback aged or its recorded expiry passed. Refresh the exact ledger approval status before relying on it; no approval authority was inferred from this review.</p>
    </div>;
  }
  return <div className={readback.current ? "wb-alert" : "wb-alert warning"} role={readback.current ? "status" : "alert"}>
    <strong>Ledger readback: {readback.status.replaceAll("_", " ")}</strong>
    <p>{readback.current
      ? "The ledger still reports this exact approval current. Watch potential impact requires separate owner review; this read did not change authorization."
      : "This exact approval is not current. A corrected operation needs its own fresh exact owner review and approval."}</p>
    {readback.blockers.length > 0 && <ul>{readback.blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}</ul>}
  </div>;
}

function watchRepositoryApprovalReadbackDeadline(readback: WatchApprovalReadinessRecord): number | null {
  if (!readback.current || readback.freshness !== "fresh" || !readback.expires_at) return null;
  const checkedAt = Date.parse(readback.checked_at);
  const expiresAt = Date.parse(readback.expires_at);
  return Number.isFinite(checkedAt) && Number.isFinite(expiresAt)
    ? Math.min(checkedAt + WATCH_APPROVAL_READINESS_MAX_AGE_MS, expiresAt) : null;
}

export function WatchRepositoryImpactReview({ watch, fetcher }: { watch: WatchRepositoryRecord; fetcher?: typeof fetch }) {
  const latest = watch.changes[watch.changes.length - 1];
  const impact = latest?.impact;
  const [selected, setSelected] = useState("");
  const [readback, setReadback] = useState<WatchApprovalReadinessRecord | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [, setClockRevision] = useState(0);
  const readbackDeadline = readback ? watchRepositoryApprovalReadbackDeadline(readback) : null;
  useEffect(() => {
    if (readbackDeadline === null) return;
    const timer = setTimeout(() => setClockRevision((revision) => revision + 1),
      Math.max(1, readbackDeadline - Date.now() + 1));
    return () => clearTimeout(timer);
  }, [readbackDeadline]);
  if (!impact || latest.classification !== "changed") return null;

  async function readApproval(operationID: string) {
    if (busy) return;
    setSelected(operationID); setReadback(null); setError(""); setBusy(true);
    try { setReadback(await readWatchRepositoryApproval(watch, operationID, fetcher)); }
    catch (cause) { setError(cause instanceof Error ? cause.message : "Exact approval readback is unavailable."); }
    finally { setBusy(false); }
  }

  return <section aria-label="Retained Watch impact review">
    <p>Historical potential impact for exact source pair <code>{latest.baseline.source_id}</code> ({latest.baseline.sha256.slice(0, 12)})
      {" → "}<code>{latest.comparison.source_id}</code> ({latest.comparison.sha256.slice(0, 12)}).
      {impact.complete ? " Retained reference set complete." : " Retained reference set incomplete; omitted items may be affected."}
      {" "}A change observation alone does not stale or revoke approval.</p>
    <p>Recorded lineage path: {impact.lineagePath.map((id) => <code key={id}>{id} </code>)}</p>
    {impact.operations.length === 0 && <p>No operation references were retained for this exact pair.</p>}
    <ul>{impact.operations.map((operation) => <li key={operation.operation_id}>
      <p>Potentially affected operation <code>{operation.operation_id}</code>. At classification: {operation.authorization_status} approval / {operation.execution_status} execution.</p>
      <ul>{operation.evidence.map((evidence) => <li key={`${evidence.assertion_id}/${evidence.version}`}>
        Assertion <code>{evidence.assertion_id}</code> v{evidence.version}; current v{evidence.current_version};
        {evidence.current_version_match ? " version matched" : " version differed"}; source <code>{evidence.source_id}</code> SHA-256 <code>{evidence.source_sha256.slice(0, 12)}</code>;
        {evidence.current_source_match ? " source matched" : " source differed"}.
      </li>)}</ul>
      {operationIDPattern.test(operation.operation_id) ?
        <button className="wb-button secondary" type="button" disabled={busy} onClick={() => void readApproval(operation.operation_id)}>
          Read current exact approval status
        </button> : <p role="alert">No exact ledger approval route exists for this retained operation ID.</p>}
      {selected === operation.operation_id && error && <p className="wb-alert error" role="alert">{error} No approval state was inferred.</p>}
      {selected === operation.operation_id && readback && <WatchRepositoryApprovalReadback operation={operation} record={readback} />}
    </li>)}</ul>
  </section>;
}

export function WatchRepositoryEntry({
  watch, sources, selectedSourceID, busy, available, confirmRevoke, outcome, onSelectSource, onClassify, onState, onConfirmRevoke, approvalFetcher, readinessRequest,
}: {
  watch: WatchRepositoryRecord;
  sources: WatchRepositoryImportedSource[];
  selectedSourceID: string;
  busy: boolean;
  available: boolean;
  confirmRevoke: boolean;
  outcome: WatchRepositoryOutcome | null;
  onSelectSource: (sourceID: string) => void;
  onClassify: () => void;
  onState: (state: WatchRepositoryRecord["state"]) => void;
  onConfirmRevoke: (confirmed: boolean) => void;
  approvalFetcher?: typeof fetch;
  readinessRequest?: WatchRepositoryRequest;
}) {
  const current = watch.versions[watch.versions.length - 1];
  const latestChange = watch.changes[watch.changes.length - 1];
  const selectedSource = sources.find((source) => source.id === selectedSourceID);
  const classification = !latestChange ? "Baseline pinned" : latestChange.classification === "unchanged"
    ? "Digest unchanged" : latestChange.impact?.complete ? "Digest changed; impact references bounded" : "Digest changed; impact unassessable";
  return <article className="wsrc-entry" aria-label={`Watch registry record ${watch.label}`}>
    <div className="wsrc-entry-heading"><div><strong>{watch.label}</strong><span>Revision {watch.revision} - {watch.versions.length} pinned version{watch.versions.length === 1 ? "" : "s"}</span></div><span className={`wsrc-state wsrc-state-${watch.state}`}>{watch.state}</span></div>
    <p className="wsrc-classification" role="status">{classification}. Current v{watch.current_version}.</p>
    <p className="wsrc-intake-status">{watch.state === "paused" ? "Paused: no new imported source is read." : watch.state === "revoked" ? "Revoked: future intake is permanently closed." : "Active: a source is read only when you select and classify it."}</p>
    <ol className="wsrc-versions">{watch.versions.map((version) => <li key={version.version_id}>
      <span><strong>v{version.number} - source {version.source_id}</strong><small>{version.byte_length} bytes - SHA-256 {version.sha256}</small></span>
    </li>)}</ol>
    {available && <WatchRepositoryRunOnceReadinessReview key={`${watch.id}/${watch.revision}/${current.sha256}`}
      watch={watch} request={readinessRequest ?? requestWatchRepository} />}
    {latestChange?.classification === "changed" && <p className={latestChange.impact?.complete ? "wsrc-intake-status" : "wb-alert warning"}>
      {latestChange.impact?.complete ? `${latestChange.impact.assertions.length} assertion and ${latestChange.impact.operations.length} operation references retained for potential impact review. This is not a semantic decision.` : "Impact is unassessable because the retained reference set is incomplete. Omitted items may be affected."}
    </p>}
    {latestChange?.classification === "changed" && <WatchRepositoryImpactReview
      key={`${watch.id}/${watch.revision}/${latestChange.sequence}/${latestChange.comparison.sha256}`}
      watch={watch} fetcher={approvalFetcher} />}
    {watch.state === "active" && <div className="wsrc-add-version">
      <label className="wb-field"><span>Imported version to classify</span><select value={selectedSourceID} onChange={(event) => onSelectSource(event.target.value)} disabled={!available || busy || sources.length === 0}>
        <option value="">Choose an imported snapshot</option>
        {sources.map((source) => <option key={source.id} value={source.id}>{source.filename} - {source.sha256.slice(0, 12)}</option>)}
      </select></label>
      <button className="wb-button secondary" type="button" disabled={!available || busy || !selectedSource} onClick={onClassify}>Classify exact imported version</button>
    </div>}
    <div className="wsrc-state-actions">
      {watch.state === "active" && <button className="wb-button text-button" type="button" disabled={!available || busy} onClick={() => onState("paused")}>Pause intake</button>}
      {watch.state === "paused" && <button className="wb-button text-button" type="button" disabled={!available || busy} onClick={() => onState("active")}>Resume intake</button>}
      {watch.state !== "revoked" && <button className="wb-button text-button" type="button" disabled={!available || busy} onClick={() => onConfirmRevoke(true)}>Revoke intake</button>}
    </div>
    {confirmRevoke && watch.state !== "revoked" && <div className="wsrc-revoke" role="group" aria-label={`Confirm revocation of ${watch.label}`}>
      <p>Revocation permanently closes this Watch intake. Recorded versions remain reference-only.</p>
      <button className="wb-button secondary" type="button" onClick={() => onConfirmRevoke(false)}>Keep intake</button>
      <button className="wb-button danger" type="button" disabled={!available || busy} onClick={() => onState("revoked")}>Confirm revocation</button>
    </div>}
    {outcome?.watchID === watch.id && <WatchRepositoryStatus outcome={outcome} error="" />}
    <small>Current pinned source: {current.source_id}. This registry does not fetch URLs, schedule checks, queue agents, or call providers.</small>
  </article>;
}

async function requestWatchRepository(path: string, init?: RequestInit): Promise<unknown> {
  const response = await fetch(path, { credentials: "same-origin", cache: "no-store", ...init });
  if (!response.ok) {
    if (response.status === 404 && path === registryPath && !init) throw new Error("The qualified Watch repository route is not mounted.");
    if (response.status === 404) throw new Error("The Watch record or qualified route is unavailable.");
    if (response.status === 401 || response.status === 403) throw new Error("Owner authorization is required for this Watch registry.");
    if (response.status === 409 || response.status === 412) throw new Error("The exact source, impact, or revision changed.");
    throw new Error("The qualified Watch repository or exact impact reader is unavailable.");
  }
  try { return await response.json() as unknown; } catch { throw new Error("Watch returned an unreadable response."); }
}

export function WatchRepositoryRegistryPanel({ sources }: Props) {
  const request = requestWatchRepository;
  const [watches, setWatches] = useState<WatchRepositoryRecord[]>([]);
  const [available, setAvailable] = useState(false);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [outcome, setOutcome] = useState<WatchRepositoryOutcome | null>(null);
  const [label, setLabel] = useState("");
  const [baselineSourceID, setBaselineSourceID] = useState("");
  const [selectedSources, setSelectedSources] = useState<Record<string, string>>({});
  const [confirmRevokeID, setConfirmRevokeID] = useState("");
  const sourcesRef = useRef(sources);
  sourcesRef.current = sources;

  const refresh = useCallback(async () => {
    setLoading(true);
    setAvailable(false);
    setError("");
    setOutcome(null);
    try {
      setWatches(await loadWatchRepositoryRecords(request));
      setAvailable(true);
    } catch (cause) {
      setWatches([]);
      setError(cause instanceof Error ? cause.message : "The qualified Watch repository is unavailable.");
    } finally {
      setLoading(false);
    }
  }, [request]);

  useEffect(() => { void refresh(); }, [refresh]);

  function acceptMutation(result: { watch: WatchRepositoryRecord; outcome: WatchRepositoryOutcome }) {
    setWatches((current) => {
      const index = current.findIndex((watch) => watch.id === result.watch.id);
      if (index < 0) return [...current, result.watch];
      return current.map((watch, position) => position === index ? result.watch : watch);
    });
    setOutcome(result.outcome);
  }

  function failMutation(cause: unknown) {
    setAvailable(false);
    setOutcome(null);
    setError(cause instanceof Error ? cause.message : "Watch could not confirm the exact action.");
  }

  async function register(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const source = sources.find((item) => item.id === baselineSourceID);
    if (!available || busy || !source) return;
    setBusy(true); setError(""); setOutcome(null);
    try {
      acceptMutation(await registerWatchRepositorySource(label, source, () => sourcesRef.current, request));
      setLabel("");
    } catch (cause) { failMutation(cause); }
    finally { setBusy(false); }
  }

  async function classify(watch: WatchRepositoryRecord) {
    const source = sources.find((item) => item.id === selectedSources[watch.id]);
    if (!available || busy || watch.state !== "active" || !source) return;
    setBusy(true); setError(""); setOutcome(null);
    try { acceptMutation(await classifyWatchRepositorySource(watch, source, () => sourcesRef.current, request)); }
    catch (cause) { failMutation(cause); }
    finally { setBusy(false); }
  }

  async function changeState(watch: WatchRepositoryRecord, state: WatchRepositoryRecord["state"]) {
    if (!available || busy) return;
    setBusy(true); setError(""); setOutcome(null);
    try {
      acceptMutation(await setWatchRepositoryState(watch, state, request));
      setConfirmRevokeID("");
    } catch (cause) { failMutation(cause); }
    finally { setBusy(false); }
  }

  return <section className="wsrc-panel" aria-label="Synthetic Watch repository review">
    <header className="wsrc-heading"><div><span className="wb-overline">F19 - REPOSITORY CONTRACT</span><h3>Review pinned imported versions</h3></div><span className="wsrc-retention">Unqualified</span></header>
    <p className="wsrc-boundary">This is a synthetic repository contract, not qualified durable Watch storage. The route stays unavailable until the owner store passes F13 qualification. The panel requests references only and never renders source text. It does not fetch URLs, schedule checks, queue agents, call providers, or change approvals.</p>
    <button className="wb-button secondary" type="button" disabled={loading || busy} onClick={() => void refresh()}>Reload qualified registry state</button>
    {loading && <p role="status">Checking Watch repository qualification...</p>}
    {!loading && !available && <WatchRepositoryStatus outcome={null} error={error || "The qualified Watch repository is unavailable."} />}
    <form className="wsrc-register" onSubmit={(event) => void register(event)}>
      <label className="wb-field"><span>Watch label</span><input value={label} maxLength={120} required onChange={(event) => setLabel(event.target.value)} disabled={!available || busy} /></label>
      <label className="wb-field"><span>Imported baseline</span><select value={baselineSourceID} required onChange={(event) => setBaselineSourceID(event.target.value)} disabled={!available || busy || sources.length === 0}>
        <option value="">Choose an imported snapshot</option>
        {sources.map((source) => <option key={source.id} value={source.id}>{source.filename} - {source.sha256.slice(0, 12)}</option>)}
      </select></label>
      <button className="wb-button secondary" type="submit" disabled={!available || busy || !label.trim() || !baselineSourceID}>Pin baseline version</button>
    </form>
    {available && watches.length === 0 && <p className="wsrc-empty">No synthetic repository records. Pin one imported source as a baseline.</p>}
    {available && watches.map((watch) => <WatchRepositoryEntry key={watch.id} watch={watch} sources={sources}
      selectedSourceID={selectedSources[watch.id] ?? ""} busy={busy} available={available} confirmRevoke={confirmRevokeID === watch.id}
      outcome={outcome} readinessRequest={request} onSelectSource={(sourceID) => setSelectedSources((current) => ({ ...current, [watch.id]: sourceID }))}
      onClassify={() => void classify(watch)} onState={(state) => void changeState(watch, state)}
      onConfirmRevoke={(confirmed) => setConfirmRevokeID(confirmed ? watch.id : "")} />)}
  </section>;
}

export default WatchRepositoryRegistryPanel;
