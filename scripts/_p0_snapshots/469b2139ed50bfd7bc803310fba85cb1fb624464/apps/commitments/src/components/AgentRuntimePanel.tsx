import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { publishTaskContextEgressRuntimeInvalidation, type TaskContextEgressRuntimeInvalidation } from "./task-context-egress-lifecycle";
import "./agent-runtime.css";

export type AgentRuntimeWakeRef = {
  id: string;
  event_id: string;
  agent_id: string;
  state: string;
};

export type AgentRuntimeSourceEvent = {
  connector_id: string;
  account_id: string;
  source: string;
  event_id: string;
  payload_sha256: string;
};

type RuntimeGrant = {
  id: string;
  state: "active" | "revoked";
  context_scope: string[];
  tool_scope: string[];
  granted_at: string;
  revoked_at?: string;
};

type RuntimeResult = { status: string; detail: string };

type RuntimeSession = {
  id: string;
  wake_id: string;
  event_id: string;
  agent_id: string;
  state: "queued" | "running" | "paused" | "completed" | "failed" | "cancelled";
  step: number;
  in_flight_step?: number;
  persistence_revision?: number;
  context_scope: string[];
  tool_scope: string[];
  grant: RuntimeGrant;
  result?: RuntimeResult;
  failure_code?: string;
  created_at: string;
  updated_at: string;
};

type AgentRuntimeLocalModel = {
  name: string;
  digest: string;
  size_bytes: number;
  family?: string;
  parameter_size?: string;
  quantization?: string;
};

type AgentRuntimeLocalModelCatalog = {
  runtime: string;
  available: boolean;
  models: AgentRuntimeLocalModel[];
};

type AgentRuntimeMetadataPacket = {
  schema: "bhg.agent-runtime.context.v1";
  session_id: string;
  wake_id: string;
  event_id: string;
  agent_id: string;
  step: number;
  context_scope: string[];
  tool_scope: string[];
  event_kind?: string;
  event_source?: string;
  payload_sha256?: string;
};

type AgentRuntimeLocalModelPreview = {
  packet: AgentRuntimeMetadataPacket;
  packet_json: string;
  packet_sha256: string;
  packet_bytes: number;
  purpose: string;
  destination: string;
};

type AgentRuntimeLocalModelReview = {
  preview: AgentRuntimeLocalModelPreview;
  model: AgentRuntimeLocalModel;
};

type AgentRuntimeLocalModelGrant = {
  id: string;
  source_id: string;
  source_sha256: string;
  model_name: string;
  model_digest: string;
  destination: string;
  purpose: string;
  granted_at: string;
  expires_at: string;
  consumed_at?: string;
  revoked_at?: string;
  status: "granted" | "consumed" | "expired" | "revoked";
};

type AgentRuntimeLocalModelGrantReceipt = {
  grant: AgentRuntimeLocalModelGrant;
  preview: AgentRuntimeLocalModelPreview;
  model: AgentRuntimeLocalModel;
};

type AgentRuntimeLocalModelProposal = {
  status: "untrusted_proposal";
  session_id: string;
  wake_id: string;
  event_id: string;
  packet_sha256: string;
  model_name: string;
  model_digest: string;
  purpose: string;
  destination: string;
  text: string;
  proposed_at: string;
};

type LocalProposalStatus = "idle" | "scanning" | "previewing" | "granting" | "granted" | "proposing" | "proposal" | "revoking" | "revoked" | "failed";

type LocalProposalUIState = {
  status: LocalProposalStatus;
  models?: AgentRuntimeLocalModel[];
  review?: AgentRuntimeLocalModelReview;
  grant?: AgentRuntimeLocalModelGrant;
  proposal?: AgentRuntimeLocalModelProposal;
  error?: string;
};

export function localModelSelectionLocked(state: LocalProposalUIState): boolean {
  return state.grant?.status === "granted" || state.status === "proposing" || state.status === "revoking";
}

export function localModelGrantReady(confirmed: boolean, packetInspected: boolean, exactReview: boolean, busy: boolean): boolean {
  return confirmed && packetInspected && exactReview && !busy;
}

export function localModelGrantMatchesReview(grant: AgentRuntimeLocalModelGrant, review: AgentRuntimeLocalModelReview, model: AgentRuntimeLocalModel): boolean {
  return grant.status === "granted" && grant.source_sha256 === review.preview.packet_sha256 &&
    grant.model_name === model.name && grant.model_digest === model.digest &&
    grant.destination === review.preview.destination && grant.purpose === review.preview.purpose;
}

type SourceReadGrant = AgentRuntimeSourceEvent & {
  id: string;
  state: "active" | "revoked";
  granted_at: string;
  expires_at: string;
  revoked_at?: string;
};

type SourceReadReceipt = {
  grant_id: string;
  event_id: string;
  source: string;
  payload_sha256: string;
  status: "source_read";
  content_sha256: string;
  content_bytes: number;
  processed_at: string;
};

type SyntheticConnectorLifecycle = {
  state: string;
  permission: string;
  session_only: boolean;
  credentials_loaded: boolean;
};

type SourceReadUIState = {
  status: "idle" | "granting" | "granted" | "reading" | "revoking" | "revoked" | "read" | "failed";
  grant?: SourceReadGrant;
  receipt?: SourceReadReceipt;
  error?: string;
  failedAction?: "grant" | "read" | "revoke";
  permissionUnavailable?: boolean;
};

class SyntheticConnectorPermissionUnavailableError extends Error {}

type RuntimeOverview = {
  retention: string;
  recovery: string;
  qualification?: string;
  store_id?: string;
  revision?: number;
  sessions: RuntimeSession[];
};

type RuntimeOverviewReadResult<T> =
  | { status: "loaded"; overview: T }
  | { status: "failed"; cause: unknown };

type Props = {
  wakes: AgentRuntimeWakeRef[];
  // Optional during the separate Workbench integration. When omitted, exact
  // source access stays unavailable and no event content is inferred.
  sourceEvents?: readonly AgentRuntimeSourceEvent[];
};
type RuntimeAction = "start" | "advance" | "pause" | "resume" | "cancel" | "revoke";

const apiPath = "/api/v1/agent-runtime";
const syntheticConnectorID = "synthetic-mailbox";
const syntheticAccountID = "synthetic-mailbox-fixture-account";
const syntheticEventSource = "synthetic.email";
const syntheticConnectorStatusPath = "/api/v1/connectors/synthetic-mailbox";
const sourceReadGrantLifetimeMs = 2 * 60 * 1000;

export function sessionCanReadExactSource(session: RuntimeSession): boolean {
  return session.state === "running" &&
    session.context_scope.includes("source.content") &&
    session.tool_scope.includes("source.content.read");
}

export function exactSyntheticSourceForSession(
  session: RuntimeSession,
  sourceEvents: readonly AgentRuntimeSourceEvent[],
): AgentRuntimeSourceEvent | null {
  const matches = sourceEvents.filter((event) => event.event_id === session.event_id);
  if (matches.length !== 1) return null;
  const [event] = matches;
  if (
    event.connector_id !== syntheticConnectorID ||
    event.account_id !== syntheticAccountID ||
    event.source !== syntheticEventSource ||
    !/^[a-f0-9]{64}$/.test(event.payload_sha256)
  ) return null;
  return event;
}

export function exactSourceGrantIsExpired(grant: SourceReadGrant, now = Date.now()): boolean {
  const expiresAt = Date.parse(grant.expires_at);
  return !Number.isFinite(expiresAt) || expiresAt <= now;
}

export function postExactSourceReadGrant(session: RuntimeSession, event: AgentRuntimeSourceEvent): Promise<SourceReadGrant> {
  if (!sessionCanReadExactSource(session) || exactSyntheticSourceForSession(session, [event]) !== event) {
    return Promise.reject(new Error("This running session does not have the separate source.content context and source.content.read tool scope."));
  }
  return requireSyntheticConnectorPermission().then(() => requestRuntimeJSON<SourceReadGrant>(`${apiPath}/sessions/${encodeURIComponent(session.id)}/source-read-grants`, {
    method: "POST",
    body: JSON.stringify({
      session_grant_id: session.grant.id,
      connector_id: event.connector_id,
      account_id: event.account_id,
      source: event.source,
      event_id: event.event_id,
      payload_sha256: event.payload_sha256,
      confirm_exact_source: true,
    }),
  }));
}

export function postExactSourceRead(session: RuntimeSession, grant: SourceReadGrant, now = Date.now()): Promise<SourceReadReceipt> {
  if (!sourceGrantMatchesSession(session, grant) || grant.state !== "active" || exactSourceGrantIsExpired(grant, now)) {
    return Promise.reject(new Error("The exact-source grant is not active for this session."));
  }
  return requireSyntheticConnectorPermission().then(() => requestRuntimeJSON<SourceReadReceipt>(`${apiPath}/sessions/${encodeURIComponent(session.id)}/source-read-grants/${encodeURIComponent(grant.id)}/read`, {
    method: "POST",
    body: JSON.stringify({ session_grant_id: session.grant.id }),
  }));
}

export function postExactSourceReadRevoke(session: RuntimeSession, grant: SourceReadGrant, now = Date.now()): Promise<SourceReadGrant> {
  if (!sourceGrantMatchesSession(session, grant) || grant.state !== "active" || exactSourceGrantIsExpired(grant, now)) {
    return Promise.reject(new Error("The exact-source grant is not active for this session."));
  }
  return requestRuntimeJSON<SourceReadGrant>(`${apiPath}/sessions/${encodeURIComponent(session.id)}/source-read-grants/${encodeURIComponent(grant.id)}/revoke`, {
    method: "POST",
    body: JSON.stringify({ session_grant_id: session.grant.id }),
  });
}

function sourceGrantMatchesSession(session: RuntimeSession, grant: SourceReadGrant): boolean {
  return session.state === "running" && grant.event_id === session.event_id &&
    grant.connector_id === syntheticConnectorID && grant.account_id === syntheticAccountID &&
    grant.source === syntheticEventSource && /^[a-f0-9]{64}$/.test(grant.payload_sha256);
}

async function requestRuntimeJSON<T>(path: string, init?: RequestInit, fetcher: typeof fetch = fetch): Promise<T> {
  const response = await fetcher(path, {
    credentials: "same-origin",
    ...init,
    headers: { "Content-Type": "application/json", ...init?.headers },
  });
  const body = (await response.json().catch(() => ({}))) as { error?: string } & T;
  if (!response.ok) {
    throw new Error(body.error || `BHG returned HTTP ${response.status}.`);
  }
  return body;
}

async function requireSyntheticConnectorPermission(): Promise<void> {
  // The UI probe gives the owner a clear recovery state. The protected source
  // grant/read handlers still recheck connector permission before returning a
  // grant or source receipt.
  let lifecycle: SyntheticConnectorLifecycle;
  try {
    lifecycle = await requestRuntimeJSON<SyntheticConnectorLifecycle>(syntheticConnectorStatusPath);
  } catch {
    throw new SyntheticConnectorPermissionUnavailableError("BHG cannot confirm that the synthetic connector permission is active. No source read was sent. Reconnect and review connector status before creating a fresh exact-source grant.");
  }
  if (
    lifecycle.state !== "connected_synthetic" || lifecycle.permission !== "granted_synthetic" ||
    lifecycle.session_only !== true || lifecycle.credentials_loaded !== false
  ) {
    throw new SyntheticConnectorPermissionUnavailableError("The synthetic connector is disconnected or its permission is unavailable. No source read was sent. Reconnect and review connector status before creating a fresh exact-source grant.");
  }
}

/** Applies only the newest overview read so an earlier queue/action snapshot cannot roll back lifecycle state. */
export async function applyLatestRuntimeOverviewRead<T>(
  sequence: { current: number },
  load: () => Promise<T>,
  apply: (result: RuntimeOverviewReadResult<T>) => void,
): Promise<boolean> {
  const requestID = ++sequence.current;
  let result: RuntimeOverviewReadResult<T>;
  try {
    result = { status: "loaded", overview: await load() };
  } catch (cause) {
    result = { status: "failed", cause };
  }
  if (requestID !== sequence.current) return false;
  apply(result);
  return true;
}

export function runtimeActionIsDisabled(
  action: RuntimeAction,
  sessionID: string,
  busy: boolean,
  advancingSessionID: string,
  cancelPendingSessionID: string,
  cancelRequestedSessionID: string,
  cancelOutcomeUnknownSessionID = "",
  advanceOutcomeUnknownSessionID = "",
): boolean {
  if ((cancelOutcomeUnknownSessionID === sessionID || advanceOutcomeUnknownSessionID === sessionID) && action !== "cancel") return true;
  const cancelCanInterruptAdvance = action === "cancel" && advancingSessionID === sessionID &&
    cancelPendingSessionID !== sessionID && cancelRequestedSessionID !== sessionID;
  if (cancelCanInterruptAdvance) return false;
  return busy || cancelPendingSessionID === sessionID || cancelRequestedSessionID === sessionID;
}

export function runtimeSessionActionAllowed(session: RuntimeSession, action: RuntimeAction): boolean {
  if (["completed", "failed", "cancelled"].includes(session.state)) return false;
  if (action === "cancel") return true;
  if (session.grant.id === "" || session.grant.state !== "active") return false;
  switch (action) {
    case "start": return session.state === "queued";
    case "advance": return session.state === "running" && session.step < 2;
    case "pause": return session.state === "running";
    case "resume": return session.state === "paused";
    case "revoke": return true;
  }
}

export function runtimeSessionIsTerminal(session: RuntimeSession): boolean {
  return ["completed", "failed", "cancelled"].includes(session.state);
}

export function runtimeSessionResultForDisplay(session: RuntimeSession): RuntimeResult | null {
  if (session.state !== "completed" || session.step !== 2 || (session.in_flight_step ?? 0) !== 0 || session.failure_code) return null;
  const result = session.result;
  if (!result || typeof result.status !== "string" || result.status.length < 1 || result.status.length > 64 ||
      typeof result.detail !== "string" || result.detail.length < 1 || result.detail.length > 2048) return null;
  return result;
}

export function runtimeSessionTerminalMessage(session: RuntimeSession): string | null {
  if (session.state === "cancelled") {
    if (session.grant.state === "revoked" && !session.result && (session.in_flight_step ?? 0) === 0) {
      return "Session cancelled. Its process-session grant is revoked and no further adapter steps are available.";
    }
    return "Cancellation checkpoint is inconsistent. BHG is withholding any result; refresh this exact session before relying on its status.";
  }
  if (session.state === "failed") {
    if (session.grant.state === "revoked" && !session.result && (session.in_flight_step ?? 0) === 0) {
      return runtimeSessionFailureMessage(session.state, session.failure_code) ??
        "Session failed safely. Its process-session grant is revoked and no further adapter steps are available.";
    }
    return "Failure checkpoint is inconsistent. BHG is withholding any result; refresh this exact session before relying on its status.";
  }
  if (session.state === "completed") {
    if (runtimeSessionResultForDisplay(session)) {
      return "Session completed. This synthetic checkpoint is terminal; no further adapter steps are available.";
    }
    return "Completion checkpoint is incomplete. BHG is withholding the result; refresh this exact session before relying on its status.";
  }
  return null;
}

export function runtimeSessionCanRenderRevokeControl(session: RuntimeSession): boolean {
  return !runtimeSessionIsTerminal(session) && session.grant.state === "active";
}

export function runtimeSessionFailureMessage(state: RuntimeSession["state"], failureCode?: string): string | null {
  if (state !== "failed" || !failureCode) return null;
  if (failureCode === "restart_interrupted_step") {
    return "A runtime step was interrupted by restart. BHG marked the session failed, discarded any uncommitted result, and will not replay the step.";
  }
  if (failureCode === "source_version_changed") {
    return "The exact wake source version changed while this step ran. BHG discarded the late result and revoked the session grant; review the changed source before starting a new session.";
  }
  if (failureCode === "synthetic_step_failed") {
    return "Session stopped safely: synthetic_step_failed.";
  }
  if (failureCode === "wake_missing_after_restart") {
    return "The exact queued wake is unavailable after restart. BHG marked the session failed, discarded any uncommitted result, and will not replay the step.";
  }
  return "Session failed safely. BHG withheld the result and will not replay the step.";
}

export function runtimeSessionRecoveryMessage(session: RuntimeSession): string | null {
  if ((session.state === "queued" || session.state === "paused") && session.grant.id === "" && session.grant.state === "revoked") {
    return `Recovered the stored ${session.state} checkpoint at step ${session.step}/2. No adapter step was replayed. Review the exact stored scopes before creating a fresh process-session grant.`;
  }
  return null;
}

export function AgentRuntimeRecoveryNotice({ session }: { session: RuntimeSession }) {
  const message = runtimeSessionRecoveryMessage(session);
  if (!message) return null;
  return <p className="agent-runtime-message success" role="status">{message}</p>;
}

export function AgentRuntimeFailureNotice({
  state,
  failureCode,
}: {
  state: RuntimeSession["state"];
  failureCode?: string;
}) {
  const message = runtimeSessionFailureMessage(state, failureCode);
  if (!message) return null;
  return <p className="agent-runtime-message error" role="alert">{message}</p>;
}

export function AgentRuntimeTerminalStatus({ session }: { session: RuntimeSession }) {
  const message = runtimeSessionTerminalMessage(session);
  if (!message) return null;
  const consistent = (session.state === "cancelled" || session.state === "failed")
    ? session.grant.state === "revoked" && !session.result && (session.in_flight_step ?? 0) === 0
    : Boolean(runtimeSessionResultForDisplay(session));
  const role = session.state === "failed" || !consistent ? "alert" : "status";
  return (
    <div className="agent-runtime-terminal" aria-label={`Terminal ${session.state} runtime session`}>
      <p className={`agent-runtime-message ${role === "alert" ? "error" : "success"}`} role={role}>{message}</p>
      <div className="agent-runtime-scopes">
        <span>Exact context scope: {session.context_scope.join(", ")}</span>
        <span>Exact read-only tool scope: {session.tool_scope.join(", ")}</span>
        <span>Runtime grant: {session.grant.state}</span>
        <span>Checkpoint: step {session.step}/2 | stored revision {session.persistence_revision ?? 0}</span>
      </div>
    </div>
  );
}

export function postRuntimeSessionAction(session: RuntimeSession, action: RuntimeAction, fetcher: typeof fetch = fetch): Promise<RuntimeSession> {
  if (!runtimeSessionActionAllowed(session, action)) {
    return Promise.reject(new Error("This session no longer permits that action. Refresh its current state."));
  }
  const body = action === "cancel" ? undefined : JSON.stringify({ grant_id: session.grant.id });
  return requestRuntimeJSON<RuntimeSession>(`${apiPath}/sessions/${encodeURIComponent(session.id)}/${action}`, {
    method: "POST",
    ...(body ? { body } : {}),
  }, fetcher);
}

export type RuntimeCancellationReadback =
  | { status: "confirmed"; session: RuntimeSession }
  | { status: "terminal"; overview: RuntimeOverview; session: RuntimeSession }
  | { status: "unknown"; overview?: RuntimeOverview; session?: RuntimeSession };

function exactCancellationTerminalSession(previous: RuntimeSession, current: unknown): current is RuntimeSession {
  if (!exactRuntimeSessionBinding(previous, current)) return false;
  const candidate = current as RuntimeSession;
  if (!Number.isSafeInteger(previous.persistence_revision) || !Number.isSafeInteger(candidate.persistence_revision) ||
      (candidate.persistence_revision ?? 0) <= (previous.persistence_revision ?? 0) ||
      !Number.isSafeInteger(candidate.step) || candidate.step < 0 || candidate.step > 2) return false;

  const inFlightStep = candidate.in_flight_step ?? 0;
  if (!Number.isSafeInteger(inFlightStep) || inFlightStep < 0 || inFlightStep > 2) return false;
  const noResult = candidate.result === undefined || candidate.result === null;
  if (candidate.state === "cancelled") {
    // A cancelled in-flight adapter may still be unwinding, but its revoked
    // grant and committed terminal state prevent a later result from sticking.
    return candidate.grant.state === "revoked" && noResult && candidate.failure_code === undefined;
  }
  if (inFlightStep !== 0) return false;
  if (candidate.state === "failed") {
    return candidate.grant.state === "revoked" && noResult && typeof candidate.failure_code === "string" && candidate.failure_code.length > 0;
  }
  if (candidate.state === "completed") {
    return candidate.step === 2 && candidate.result !== undefined && candidate.result !== null &&
      typeof candidate.result.status === "string" && typeof candidate.result.detail === "string" && candidate.failure_code === undefined;
  }
  return false;
}

/** A lost cancel response is reconciled by a read-only lookup, never by an adapter retry. */
export async function postRuntimeCancellationAndReadback(
  session: RuntimeSession,
  fetcher: typeof fetch = fetch,
): Promise<RuntimeCancellationReadback> {
  try {
    const cancelled = await postRuntimeSessionAction(session, "cancel", fetcher);
    if (!exactCancellationTerminalSession(session, cancelled) || cancelled.state !== "cancelled") {
      throw new Error("BHG did not confirm cancellation of this exact runtime session.");
    }
    return { status: "confirmed", session: cancelled };
  } catch {
    try {
      const overview = await requestRuntimeJSON<RuntimeOverview>(apiPath, { method: "GET" }, fetcher);
      if (!Array.isArray(overview.sessions)) return { status: "unknown", overview };
      const current = overview.sessions.find((candidate) => candidate.id === session.id);
      if (!current) return { status: "unknown", overview };
      if (exactCancellationTerminalSession(session, current)) {
        return { status: "terminal", overview, session: current };
      }
      return { status: "unknown", overview, session: current };
    } catch {
      return { status: "unknown" };
    }
  }
}

export function runtimeCancellationRecoveryMessage(uncertain: boolean): string | null {
  if (!uncertain) return null;
  return "Cancellation response was not confirmed. Further runtime steps are blocked until BHG confirms this exact session is terminal. Retry cancellation for this same session or refresh its status.";
}

export function AgentRuntimeCancellationRecoveryNotice({ uncertain }: { uncertain: boolean }) {
  const message = runtimeCancellationRecoveryMessage(uncertain);
  if (!message) return null;
  return <p className="agent-runtime-message error" role="status">{message}</p>;
}

export function runtimeAdvanceRecoveryMessage(uncertain: boolean): string | null {
  if (!uncertain) return null;
  return "The step response is UNKNOWN. BHG could not confirm the exact stored checkpoint. Further steps are blocked; refresh or cancel this same session. The adapter step will not be replayed automatically.";
}

export function AgentRuntimeAdvanceRecoveryNotice({ uncertain }: { uncertain: boolean }) {
  const message = runtimeAdvanceRecoveryMessage(uncertain);
  if (!message) return null;
  return <p className="agent-runtime-message error" role="status">{message}</p>;
}

export function clearResolvedCancellationUnknowns(
  current: Record<string, RuntimeSession>,
  overview: RuntimeOverview,
): Record<string, RuntimeSession> {
  const next = { ...current };
  for (const [sessionID, previous] of Object.entries(current)) {
    const session = overview.sessions.find((candidate) => candidate.id === sessionID);
    if (session && exactCancellationTerminalSession(previous, session)) delete next[sessionID];
  }
  return next;
}

export type RuntimeAdvanceOutcome =
  | { status: "advanced" | "paused" | "terminal"; session: RuntimeSession }
  | { status: "unknown"; session?: RuntimeSession };

function sameScopeList(current: unknown, expected: string[]): current is string[] {
  return Array.isArray(current) && current.length === expected.length && current.every((scope, index) => scope === expected[index]);
}

function exactRuntimeSessionBinding(previous: RuntimeSession, current: unknown): current is RuntimeSession {
  if (!current || typeof current !== "object" || Array.isArray(current)) return false;
  const candidate = current as Partial<RuntimeSession>;
  if (candidate.id !== previous.id || candidate.wake_id !== previous.wake_id || candidate.event_id !== previous.event_id ||
      candidate.agent_id !== previous.agent_id || !sameScopeList(candidate.context_scope, previous.context_scope) ||
      !sameScopeList(candidate.tool_scope, previous.tool_scope) || !candidate.grant ||
      !sameScopeList(candidate.grant.context_scope, previous.context_scope) ||
      !sameScopeList(candidate.grant.tool_scope, previous.tool_scope)) return false;
  const sameGrant = candidate.grant.id === previous.grant.id &&
    (candidate.grant.state === "active" || candidate.grant.state === "revoked");
  const recoveredGrant = candidate.grant.id === "" && candidate.grant.state === "revoked";
  return sameGrant || recoveredGrant;
}

function exactRuntimeAdvanceOutcome(previous: RuntimeSession, current: unknown, requireRevisionAdvance: boolean): RuntimeAdvanceOutcome {
  if (!exactRuntimeSessionBinding(previous, current)) return { status: "unknown" };
  const candidate = current as RuntimeSession;
  const inFlightStep = candidate.in_flight_step ?? 0;
  const revisionAdvanced = Number.isSafeInteger(candidate.persistence_revision) &&
    (candidate.persistence_revision ?? -1) > (previous.persistence_revision ?? -1);
  if (!Number.isSafeInteger(candidate.step) || candidate.step < 0 || candidate.step > 2 ||
      !Number.isSafeInteger(inFlightStep) || inFlightStep < 0 || inFlightStep > 2 ||
      (requireRevisionAdvance && !revisionAdvanced)) return { status: "unknown" };

  const grantWasRevoked = candidate.grant.state === "revoked";
  const noResult = candidate.result === undefined || candidate.result === null;
  if (candidate.state === "cancelled" && grantWasRevoked && noResult && candidate.failure_code === undefined) {
    return { status: "terminal", session: candidate };
  }
  if (candidate.state === "failed" && grantWasRevoked && noResult && inFlightStep === 0 &&
      typeof candidate.failure_code === "string" && candidate.failure_code.length > 0) {
    return { status: "terminal", session: candidate };
  }
  if (candidate.state === "completed" && candidate.step === 2 && inFlightStep === 0 &&
      typeof candidate.result?.status === "string" && typeof candidate.result.detail === "string" &&
      candidate.failure_code === undefined) {
    return candidate.step === previous.step + 1
      ? { status: "advanced", session: candidate }
      : { status: "terminal", session: candidate };
  }
  if (candidate.state === "running" && candidate.step === previous.step + 1 && candidate.step < 2 &&
      inFlightStep === 0 && candidate.grant.state === "active" && candidate.grant.id === previous.grant.id && noResult) {
    return { status: "advanced", session: candidate };
  }
  if (candidate.state === "paused" && candidate.step === previous.step && inFlightStep === 0 && noResult &&
      candidate.failure_code === undefined && (candidate.grant.state === "active" && candidate.grant.id === previous.grant.id || recoveredGrantBinding(candidate))) {
    return { status: "paused", session: candidate };
  }
  return { status: "unknown" };
}

function recoveredGrantBinding(session: RuntimeSession): boolean {
  return session.grant.id === "" && session.grant.state === "revoked";
}

/** Advance is attempted once. A lost or malformed response triggers only an exact-session GET, never another POST. */
export async function postRuntimeAdvanceWithReadback(session: RuntimeSession, fetcher: typeof fetch = fetch): Promise<RuntimeAdvanceOutcome> {
  try {
    const response = await postRuntimeSessionAction(session, "advance", fetcher);
    const direct = exactRuntimeAdvanceOutcome(session, response, true);
    if (direct.status !== "unknown") return direct;
  } catch {
    // The request may have reached the runtime. Reconcile by read-only lookup.
  }
  try {
    const readback = await requestRuntimeJSON<RuntimeSession>(`${apiPath}/sessions/${encodeURIComponent(session.id)}`, {
      method: "GET",
      cache: "no-store",
    }, fetcher);
    return exactRuntimeAdvanceOutcome(session, readback, true);
  } catch {
    return { status: "unknown" };
  }
}

function clearResolvedAdvanceUnknowns(
  current: Record<string, RuntimeSession>,
  overview: RuntimeOverview,
): Record<string, RuntimeSession> {
  const next = { ...current };
  for (const [sessionID, previous] of Object.entries(current)) {
    const readback = overview.sessions.find((candidate) => candidate.id === sessionID);
    if (readback && exactRuntimeAdvanceOutcome(previous, readback, true).status !== "unknown") delete next[sessionID];
  }
  return next;
}

function replaceRuntimeSession(overview: RuntimeOverview | null, session: RuntimeSession): RuntimeOverview | null {
  if (!overview) return overview;
  return { ...overview, sessions: overview.sessions.map((candidate) => candidate.id === session.id ? session : candidate) };
}

export function signalTaskContextEgressRuntimeAction(
  session: Pick<RuntimeSession, "id" | "grant">,
  action: RuntimeAction,
  target?: EventTarget,
): boolean {
  if (action !== "cancel" && action !== "revoke") return false;
  const detail: TaskContextEgressRuntimeInvalidation = {
    task_id: session.id,
    session_grant_id: session.grant.id,
    action,
  };
  return publishTaskContextEgressRuntimeInvalidation(detail, target);
}

export function postRuntimeReauthorization(session: RuntimeSession, confirmExactScope: boolean): Promise<RuntimeSession> {
  if (!confirmExactScope || !["queued", "paused"].includes(session.state) || session.grant.state !== "revoked" || session.grant.id !== "") {
    return Promise.reject(new Error("Review and confirm the exact stored scopes before reauthorizing this session."));
  }
  return requestRuntimeJSON<RuntimeSession>(`${apiPath}/sessions/${encodeURIComponent(session.id)}/reauthorize`, {
    method: "POST",
    body: JSON.stringify({ confirm_exact_scope: true }),
  });
}

const localModelAPIPath = "/api/v1/agent-runtime/sessions";
const localModelPurpose = "propose_untrusted_agent_runtime_observation";
const localModelDestination = "http://127.0.0.1:11434";

export function sessionCanProposeLocalModel(session: RuntimeSession): boolean {
  return session.state === "running" && session.grant.state === "active" && session.grant.id !== "" &&
    session.context_scope.includes("wake.reference") && session.context_scope.includes("event.metadata") &&
    session.tool_scope.includes("event.metadata.read") && session.tool_scope.includes("local.model.propose");
}

export function isExactMetadataOnlyReview(
  session: RuntimeSession,
  review: AgentRuntimeLocalModelReview,
  model: AgentRuntimeLocalModel,
): boolean {
  const { preview } = review;
  if (!sessionCanProposeLocalModel(session) || preview.packet.session_id !== session.id || preview.packet.event_id !== session.event_id ||
      preview.packet.schema !== "bhg.agent-runtime.context.v1" || preview.purpose !== localModelPurpose ||
      preview.destination !== localModelDestination || !/^[a-f0-9]{64}$/.test(preview.packet_sha256) ||
      !Number.isSafeInteger(preview.packet_bytes) || preview.packet_bytes < 1 || preview.packet_bytes > 6 * 1024 ||
      preview.packet_bytes !== new TextEncoder().encode(preview.packet_json).length ||
      preview.packet.wake_id !== session.wake_id || preview.packet.agent_id !== session.agent_id || preview.packet.step !== session.step + 1 ||
      JSON.stringify(preview.packet.context_scope) !== JSON.stringify(session.context_scope) ||
      JSON.stringify(preview.packet.tool_scope) !== JSON.stringify(session.tool_scope) ||
      !preview.packet.context_scope.includes("event.metadata") || !preview.packet.tool_scope.includes("event.metadata.read") ||
      !preview.packet.tool_scope.includes("local.model.propose") ||
      review.model.name !== model.name || review.model.digest !== model.digest || review.model.size_bytes !== model.size_bytes) return false;
  const allowed = new Set([
    "schema", "session_id", "wake_id", "event_id", "agent_id", "step", "context_scope", "tool_scope",
    "event_kind", "event_source", "payload_sha256",
  ]);
  let parsed: unknown;
  try {
    parsed = JSON.parse(preview.packet_json);
  } catch {
    return false;
  }
  if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) return false;
  const packet = parsed as Record<string, unknown>;
  return Object.keys(packet).every((key) => allowed.has(key)) &&
    !("subject" in packet) && !("body" in packet) && !("external_id" in packet) &&
    packet.session_id === preview.packet.session_id && packet.event_id === preview.packet.event_id &&
    JSON.stringify(packet) === preview.packet_json && JSON.stringify(preview.packet) === preview.packet_json;
}

export async function scanAgentRuntimeLocalModels(): Promise<AgentRuntimeLocalModelCatalog> {
  const catalog = await requestRuntimeJSON<AgentRuntimeLocalModelCatalog>("/api/v1/models");
  if (!catalog.available || catalog.runtime !== "ollama-local" || !Array.isArray(catalog.models)) {
    throw new Error("The fixed local Ollama model list is unavailable.");
  }
  return { ...catalog, models: catalog.models.filter((model) => model.name && model.size_bytes > 0 && /^[a-f0-9]{64}$/.test(model.digest) && !model.name.toLowerCase().includes(":cloud")) };
}

export function postAgentRuntimeLocalModelPreview(session: RuntimeSession, model: AgentRuntimeLocalModel): Promise<AgentRuntimeLocalModelReview> {
  if (!sessionCanProposeLocalModel(session) || !model.name || model.size_bytes <= 0 || !/^[a-f0-9]{64}$/.test(model.digest)) {
    return Promise.reject(new Error("This running session or selected local model is not eligible for a proposal preview."));
  }
  return requestRuntimeJSON<AgentRuntimeLocalModelReview>(`${localModelAPIPath}/${encodeURIComponent(session.id)}/local-model-preview`, {
    method: "POST",
    body: JSON.stringify({ session_grant_id: session.grant.id, model_name: model.name, model_digest: model.digest }),
  });
}

export function postAgentRuntimeLocalModelGrant(session: RuntimeSession, review: AgentRuntimeLocalModelReview, model: AgentRuntimeLocalModel, confirmExactPacket: boolean): Promise<AgentRuntimeLocalModelGrantReceipt> {
  if (!confirmExactPacket || !isExactMetadataOnlyReview(session, review, model)) {
    return Promise.reject(new Error("Review and confirm this exact metadata packet, model, purpose, and local destination before granting one proposal."));
  }
  return requestRuntimeJSON<AgentRuntimeLocalModelGrantReceipt>(`${localModelAPIPath}/${encodeURIComponent(session.id)}/local-model-grants`, {
    method: "POST",
    body: JSON.stringify({
      session_grant_id: session.grant.id,
      model_name: model.name,
      model_digest: model.digest,
      packet_sha256: review.preview.packet_sha256,
      destination: review.preview.destination,
      purpose: review.preview.purpose,
      confirm_exact_packet: true,
    }),
  });
}

export function postAgentRuntimeLocalModelProposal(
  session: RuntimeSession,
  review: AgentRuntimeLocalModelReview,
  grant: AgentRuntimeLocalModelGrant,
  model: AgentRuntimeLocalModel,
  confirmExactAction: boolean,
  signal?: AbortSignal,
): Promise<AgentRuntimeLocalModelProposal> {
  if (!confirmExactAction || !isExactMetadataOnlyReview(session, review, model) ||
      !localModelGrantMatchesReview(grant, review, model)) {
    return Promise.reject(new Error("A fresh confirmation for the active one-use grant and exact model packet is required."));
  }
  return requestRuntimeJSON<AgentRuntimeLocalModelProposal>(`${localModelAPIPath}/${encodeURIComponent(session.id)}/local-model-proposals`, {
    method: "POST",
    signal,
    body: JSON.stringify({
      session_grant_id: session.grant.id,
      inference_grant_id: grant.id,
      model_name: model.name,
      model_digest: model.digest,
      packet_sha256: review.preview.packet_sha256,
      destination: review.preview.destination,
      purpose: review.preview.purpose,
      confirm_exact_action: true,
    }),
  });
}

export function postAgentRuntimeLocalModelGrantRevoke(session: RuntimeSession, grant: AgentRuntimeLocalModelGrant): Promise<AgentRuntimeLocalModelGrant> {
  if (!session.grant.id || grant.id === "" || grant.status !== "granted") {
    return Promise.reject(new Error("Only the active exact one-use model grant can be revoked."));
  }
  return requestRuntimeJSON<AgentRuntimeLocalModelGrant>(`${localModelAPIPath}/${encodeURIComponent(session.id)}/local-model-grants/${encodeURIComponent(grant.id)}/revoke`, {
    method: "POST",
    body: JSON.stringify({ session_grant_id: session.grant.id }),
  });
}

export function runtimePersistenceDisclosure(overview: RuntimeOverview | null): string {
  if (!overview) return "Privatepersonal session candidate | unqualified";
  return overview.qualification === "synthetic_only_unqualified"
    ? "Privatepersonal session candidate | synthetic-only, unqualified"
    : "Privatepersonal session storage is not qualified";
}

function localModelKey(model: AgentRuntimeLocalModel): string {
  return `${model.name}:${model.digest}`;
}

export function AgentRuntimeLocalModelReceipt({
  review,
  proposal,
  onPacketOpen,
}: {
  review: AgentRuntimeLocalModelReview;
  proposal?: AgentRuntimeLocalModelProposal;
  onPacketOpen?: () => void;
}) {
  return (
    <div className="agent-runtime-local-model-review">
      <dl className="agent-runtime-source-binding">
        <div><dt>Model</dt><dd>{review.model.name}</dd></div>
        <div><dt>Model digest</dt><dd><code>{review.model.digest}</code></dd></div>
        <div><dt>Destination</dt><dd><code>{review.preview.destination}</code></dd></div>
        <div><dt>Purpose</dt><dd>{review.preview.purpose}</dd></div>
        <div><dt>Packet SHA-256</dt><dd><code>{review.preview.packet_sha256}</code></dd></div>
        <div><dt>Packet size</dt><dd>{review.preview.packet_bytes} bytes</dd></div>
      </dl>
      <details onToggle={(event) => { if (event.currentTarget.open) onPacketOpen?.(); }}>
        <summary>Inspect exact metadata-only packet</summary>
        <pre><code>{review.preview.packet_json}</code></pre>
      </details>
      {proposal && <div className="agent-runtime-local-model-output" role="status">
        <strong>Untrusted local model proposal | ephemeral | not accepted</strong>
        <pre>{proposal.text}</pre>
        <small>Packet {proposal.packet_sha256} | model {proposal.model_name} ({proposal.model_digest}) | proposed {proposal.proposed_at}. This response is not stored or restored after restart.</small>
      </div>}
    </div>
  );
}

export function AgentRuntimeLocalProposalControls({ session }: { session: RuntimeSession }) {
  const [state, setState] = useState<LocalProposalUIState>({ status: "idle" });
  const [selectedModelKey, setSelectedModelKey] = useState("");
  const [confirmGrant, setConfirmGrant] = useState(false);
  const [confirmAction, setConfirmAction] = useState(false);
  const [packetInspected, setPacketInspected] = useState(false);
  const proposalController = useRef<AbortController | null>(null);
  const sequence = useRef(0);
  const grantRef = useRef<AgentRuntimeLocalModelGrant | undefined>(undefined);
  const model = state.models?.find((candidate) => localModelKey(candidate) === selectedModelKey);
  const review = state.review;
  const grant = state.grant;
  const busy = ["scanning", "previewing", "granting", "proposing", "revoking"].includes(state.status);

  useEffect(() => {
    grantRef.current = grant;
  }, [grant]);

  useEffect(() => () => {
    sequence.current += 1;
    proposalController.current?.abort();
    const activeGrant = grantRef.current;
    if (activeGrant?.status === "granted") {
      void postAgentRuntimeLocalModelGrantRevoke(session, activeGrant).catch(() => undefined);
    }
  }, [session.id, session.grant.id]);

  async function scanModels() {
    if (busy || localModelSelectionLocked(state)) return;
    sequence.current += 1;
    setState({ status: "scanning" });
    setSelectedModelKey("");
    setConfirmGrant(false);
    setConfirmAction(false);
    setPacketInspected(false);
    try {
      const catalog = await scanAgentRuntimeLocalModels();
      setState({ status: "idle", models: catalog.models });
    } catch (cause) {
      setState({ status: "failed", error: cause instanceof Error ? cause.message : "The local model list could not be read." });
    }
  }

  async function previewPacket() {
    if (!model || busy || localModelSelectionLocked(state)) return;
    sequence.current += 1;
    const current = sequence.current;
    setState({ status: "previewing", models: state.models });
    setConfirmGrant(false);
    setConfirmAction(false);
    setPacketInspected(false);
    try {
      const nextReview = await postAgentRuntimeLocalModelPreview(session, model);
      if (!isExactMetadataOnlyReview(session, nextReview, model)) {
        throw new Error("BHG returned a packet outside this exact metadata-only session scope.");
      }
      if (current === sequence.current) setState({ status: "idle", models: state.models, review: nextReview });
    } catch (cause) {
      if (current === sequence.current) setState({ status: "failed", models: state.models, error: cause instanceof Error ? cause.message : "The exact model packet could not be prepared." });
    }
  }

  async function grantPacket() {
    if (!model || !review || !localModelGrantReady(confirmGrant, packetInspected, isExactMetadataOnlyReview(session, review, model), busy)) return;
    sequence.current += 1;
    const current = sequence.current;
    setState({ status: "granting", models: state.models, review });
    setConfirmGrant(false);
    setConfirmAction(false);
    try {
      const receipt = await postAgentRuntimeLocalModelGrant(session, review, model, true);
      if (receipt.grant.status !== "granted" || receipt.grant.source_sha256 !== review.preview.packet_sha256 ||
          receipt.grant.model_name !== model.name || receipt.grant.model_digest !== model.digest ||
          receipt.grant.destination !== review.preview.destination || receipt.grant.purpose !== review.preview.purpose) {
        if (receipt.grant.id && receipt.grant.status === "granted") {
          await postAgentRuntimeLocalModelGrantRevoke(session, receipt.grant).catch(() => undefined);
        }
        throw new Error("BHG returned a one-use grant that does not match the reviewed model packet.");
      }
      grantRef.current = receipt.grant;
      if (current !== sequence.current) {
        await postAgentRuntimeLocalModelGrantRevoke(session, receipt.grant).catch(() => undefined);
        grantRef.current = undefined;
        return;
      }
      setState({ status: "granted", models: state.models, review, grant: receipt.grant });
    } catch (cause) {
      if (current === sequence.current) setState({ status: "failed", models: state.models, review, error: cause instanceof Error ? cause.message : "The exact one-use grant could not be created." });
    }
  }

  async function runProposal() {
    if (!model || !review || !grant || !confirmAction || busy) return;
    sequence.current += 1;
    const current = sequence.current;
    const controller = new AbortController();
    proposalController.current = controller;
    setState({ status: "proposing", models: state.models, review, grant });
    setConfirmAction(false);
    try {
      const proposal = await postAgentRuntimeLocalModelProposal(session, review, grant, model, true, controller.signal);
      if (current !== sequence.current) return;
      if (proposal.status !== "untrusted_proposal" || proposal.session_id !== session.id ||
          proposal.event_id !== session.event_id || proposal.packet_sha256 !== review.preview.packet_sha256 ||
          proposal.model_name !== model.name || proposal.model_digest !== model.digest ||
          proposal.destination !== review.preview.destination || proposal.purpose !== review.preview.purpose) {
        throw new Error("BHG returned a proposal outside the exact one-use authorization.");
      }
      grantRef.current = { ...grant, status: "consumed" };
      setState({ status: "proposal", models: state.models, review, grant: { ...grant, status: "consumed" }, proposal });
    } catch (cause) {
      if (current === sequence.current) {
        void postAgentRuntimeLocalModelGrantRevoke(session, grant).catch(() => undefined);
        setState({ status: "failed", models: state.models, review, error: `${cause instanceof Error ? cause.message : "The local proposal failed without a retained result."} The one-use grant may have been consumed; review and authorize a fresh proposal before trying again.` });
      }
    } finally {
      if (proposalController.current === controller) proposalController.current = null;
    }
  }

  async function revokeOrCancel() {
    if (!grant || grant.status !== "granted" || state.status === "revoking") return;
    sequence.current += 1;
    proposalController.current?.abort();
    proposalController.current = null;
    setState({ status: "revoking", models: state.models, review, grant });
    setConfirmAction(false);
    try {
      const revoked = await postAgentRuntimeLocalModelGrantRevoke(session, grant);
      if (revoked.id !== grant.id || revoked.status !== "revoked") throw new Error("BHG did not confirm revocation of this exact local model grant.");
      grantRef.current = undefined;
      setState({ status: "revoked", models: state.models, review });
    } catch (cause) {
      grantRef.current = grant;
      setState({ status: "failed", models: state.models, review, grant, error: cause instanceof Error ? cause.message : "The local model proposal could not be cancelled safely." });
    }
  }

  if (session.state !== "running") return null;

  const eligible = sessionCanProposeLocalModel(session);
  return (
    <section className="agent-runtime-local-proposal" aria-label={`Local model proposal for ${session.agent_id}`}>
      <div className="agent-runtime-local-proposal-heading">
        <div><span className="agent-runtime-source-kicker">OPTIONAL LOCAL PROPOSAL</span><h3>Review one metadata-only model packet</h3></div>
      </div>
      {!eligible && <p className="agent-runtime-source-message blocked" role="status">This session must explicitly include event.metadata context, event.metadata.read, and local.model.propose before a model packet can be previewed.</p>}
      <p className="agent-runtime-local-proposal-disclosure">A separate one-use grant is required before inference. The fixed destination is local Ollama at 127.0.0.1:11434. No source body, provider write, or hosted model is used. The proposal is untrusted, response-only, and is not stored in the runtime checkpoint.</p>
      {eligible && <>
        <div className="agent-runtime-source-actions">
          <button type="button" onClick={() => void scanModels()} disabled={busy || localModelSelectionLocked(state)}>{state.status === "scanning" ? "Scanning local model metadata…" : "Scan installed local models"}</button>
        </div>
        {state.models && <>
          {state.models.length === 0
            ? <p className="agent-runtime-source-message blocked" role="status">No installed local models are available. BHG did not start a model service or download a model.</p>
            : <label className="agent-runtime-local-model-select">Installed local model
              <select value={selectedModelKey} onChange={(event) => {
                setSelectedModelKey(event.target.value);
                setState({ status: "idle", models: state.models });
                setConfirmGrant(false);
                setConfirmAction(false);
                setPacketInspected(false);
              }} disabled={busy || localModelSelectionLocked(state)}>
                <option value="">Choose one installed local model</option>
                {state.models.map((candidate) => <option key={localModelKey(candidate)} value={localModelKey(candidate)}>{candidate.name} | {candidate.digest.slice(0, 16)}… | {candidate.size_bytes.toLocaleString()} bytes</option>)}
              </select>
            </label>}
          {model && <div className="agent-runtime-source-actions">
            <button type="button" onClick={() => void previewPacket()} disabled={busy || localModelSelectionLocked(state)}>{state.status === "previewing" ? "Preparing exact packet…" : "Preview exact model packet"}</button>
          </div>}
        </>}
        {review && <>
        <AgentRuntimeLocalModelReceipt review={review} proposal={state.proposal} onPacketOpen={() => setPacketInspected(true)} />
          {!grant && <>
            <label className="agent-runtime-confirm"><input type="checkbox" checked={confirmGrant} onChange={(event) => setConfirmGrant(event.target.checked)} disabled={busy || !packetInspected} />
              <span>I authorize one local model proposal using exactly this packet, model digest, purpose, and destination.</span>
            </label>
            <button type="button" className="agent-runtime-primary" onClick={() => void grantPacket()} disabled={!localModelGrantReady(confirmGrant, packetInspected, isExactMetadataOnlyReview(session, review, model!), busy)}>
              {state.status === "granting" ? "Creating one-use grant…" : "Grant one exact proposal"}
            </button>
          </>}
          {grant && <div className="agent-runtime-local-model-grant">
            <p role="status">One-use grant: <strong>{grant.status}</strong> · expires {grant.expires_at} · ID <code>{grant.id}</code></p>
            {grant.status === "granted" && <>
              <label className="agent-runtime-confirm"><input type="checkbox" checked={confirmAction} onChange={(event) => setConfirmAction(event.target.checked)} disabled={busy} />
                <span>Fresh confirmation: send this exact packet now to this exact model and local destination with grant {grant.id}.</span>
              </label>
              <div className="agent-runtime-source-actions">
                <button type="button" className="agent-runtime-primary" onClick={() => void runProposal()} disabled={busy || !confirmAction || !isExactMetadataOnlyReview(session, review, model!)}>
                  {state.status === "proposing" ? "Waiting for local proposal…" : "Send one exact packet to local model"}
                </button>
                <button type="button" onClick={() => void revokeOrCancel()} disabled={state.status === "revoking"}>
                  {state.status === "proposing" ? "Cancel and revoke" : "Revoke before proposing"}
                </button>
              </div>
            </>}
          </div>}
        </>}
      </>}
      {state.status === "failed" && state.error && <p className="agent-runtime-source-message error" role="alert">{state.error}</p>}
      {state.status === "revoked" && <p className="agent-runtime-source-message" role="status">The local model grant was revoked; no proposal was retained.</p>}
      {state.status === "proposing" && <p className="agent-runtime-source-message" role="status">A single exact packet is being sent to the selected local model. Cancel revokes the grant and discards any late output.</p>}
    </section>
  );
}

export function AgentRuntimePanel({ wakes, sourceEvents = [] }: Props) {
  const queuedWakes = useMemo(() => wakes.filter((wake) => wake.state === "queued_for_runtime"), [wakes]);
  const [overview, setOverview] = useState<RuntimeOverview | null>(null);
  const [selectedWakeID, setSelectedWakeID] = useState("");
  const [includeEventMetadata, setIncludeEventMetadata] = useState(false);
  const [includeSourceContent, setIncludeSourceContent] = useState(false);
  const [readWakeStatus, setReadWakeStatus] = useState(false);
  const [readEventMetadata, setReadEventMetadata] = useState(false);
  const [readSourceContent, setReadSourceContent] = useState(false);
  const [allowLocalProposal, setAllowLocalProposal] = useState(false);
  const [confirmExactScope, setConfirmExactScope] = useState(false);
  const [reauthorizeConfirmed, setReauthorizeConfirmed] = useState<Record<string, boolean>>({});
  const [busy, setBusy] = useState(false);
  const [advancingSessionID, setAdvancingSessionID] = useState("");
  const advancingSessionIDRef = useRef("");
  const [cancelPendingSessionID, setCancelPendingSessionID] = useState("");
  const cancelPendingSessionIDRef = useRef("");
  const [cancelRequestedSessionID, setCancelRequestedSessionID] = useState("");
  const cancelRequestedSessionIDRef = useRef("");
  const [cancelOutcomeUnknownSessionIDs, setCancelOutcomeUnknownSessionIDs] = useState<Record<string, RuntimeSession>>({});
  const [advanceOutcomeUnknownSessions, setAdvanceOutcomeUnknownSessions] = useState<Record<string, RuntimeSession>>({});
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [sourceReadStates, setSourceReadStates] = useState<Record<string, SourceReadUIState>>({});
  const [sourceReadClock, setSourceReadClock] = useState(() => Date.now());
  const actionSequence = useRef(0);
  const overviewRequestSequence = useRef(0);

  const refresh = useCallback(async () => {
    setError("");
    await applyLatestRuntimeOverviewRead(
      overviewRequestSequence,
      () => requestRuntimeJSON<RuntimeOverview>(apiPath),
      (result) => {
        if (result.status === "loaded") {
          setOverview(result.overview);
          setCancelOutcomeUnknownSessionIDs((current) => clearResolvedCancellationUnknowns(current, result.overview));
          setAdvanceOutcomeUnknownSessions((current) => clearResolvedAdvanceUnknowns(current, result.overview));
          return;
        }
        setOverview(null);
        setError(result.cause instanceof Error ? result.cause.message : "The session runtime is unavailable.");
      },
    );
  }, []);

  useEffect(() => {
    void refresh();
    return () => { overviewRequestSequence.current += 1; };
  }, [refresh]);

  useEffect(() => {
    const hasActiveSourceGrant = Object.values(sourceReadStates).some((state) => state.status === "granted" && state.grant?.state === "active");
    if (!hasActiveSourceGrant) return undefined;
    const timer = window.setInterval(() => setSourceReadClock(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [sourceReadStates]);

  const act = useCallback(async (session: RuntimeSession, action: RuntimeAction) => {
    const cancellingAdvance = action === "cancel" && advancingSessionIDRef.current === session.id;
    if (cancellingAdvance) {
      if (cancelPendingSessionIDRef.current === session.id || cancelRequestedSessionIDRef.current === session.id) return;
      cancelPendingSessionIDRef.current = session.id;
      setCancelPendingSessionID(session.id);
    } else {
      if (busy) return;
      setBusy(true);
      if (action === "advance") {
        advancingSessionIDRef.current = session.id;
        setAdvancingSessionID(session.id);
      }
    }
    const requestSequence = ++actionSequence.current;
    setError("");
    setNotice("");
    // A matching F11 review must become unusable before this runtime action
    // reaches the API. The egress panel revokes its separate one-use grant.
    signalTaskContextEgressRuntimeAction(session, action);
    try {
      if (action === "advance") {
        const outcome = await postRuntimeAdvanceWithReadback(session);
        if (requestSequence === actionSequence.current) {
          if (outcome.status === "unknown") {
            setAdvanceOutcomeUnknownSessions((current) => ({ ...current, [session.id]: session }));
            setError("Advance result is UNKNOWN. BHG could not confirm the exact stored checkpoint. Further steps are blocked; refresh or cancel this same session.");
          } else {
            setAdvanceOutcomeUnknownSessions((current) => {
              const next = { ...current };
              delete next[session.id];
              return next;
            });
            setOverview((current) => replaceRuntimeSession(current, outcome.session));
            setNotice(outcome.status === "advanced"
              ? `Exact session readback confirmed checkpoint ${outcome.session.step}/2.`
              : outcome.status === "paused"
                ? "Exact session readback confirms the previous checkpoint is paused; no step was replayed."
                : `Exact session readback confirms this session is ${outcome.session.state}; no further step can run.`);
            await refresh();
          }
        }
        return;
      }
      if (action === "cancel") {
        const outcome = await postRuntimeCancellationAndReadback(session);
        if (requestSequence === actionSequence.current) {
          if (outcome.status === "confirmed") {
            setAdvanceOutcomeUnknownSessions((current) => {
              const next = { ...current };
              delete next[session.id];
              return next;
            });
            setNotice(cancellingAdvance
              ? "Cancellation accepted. The in-flight synthetic step result will be discarded."
              : "Cancellation accepted for this runtime session.");
            if (cancellingAdvance && advancingSessionIDRef.current === session.id) {
              cancelRequestedSessionIDRef.current = session.id;
              setCancelRequestedSessionID(session.id);
            }
            await refresh();
          } else if (outcome.status === "terminal") {
            setAdvanceOutcomeUnknownSessions((current) => {
              const next = { ...current };
              delete next[session.id];
              return next;
            });
            setOverview(outcome.overview);
            setCancelOutcomeUnknownSessionIDs((current) => clearResolvedCancellationUnknowns(current, outcome.overview));
            setNotice("The cancel response was not received, but a fresh read confirms this session is terminal. No more runtime steps can run.");
          } else {
            setCancelOutcomeUnknownSessionIDs((current) => ({ ...current, [session.id]: session }));
            setOverview(outcome.overview ?? null);
            setError("Cancellation outcome is UNKNOWN. BHG could not confirm that this exact session stopped. Further runtime steps are blocked; retry cancellation for this same session or refresh its status.");
          }
        }
        return;
      }
      await postRuntimeSessionAction(session, action);
      if (requestSequence === actionSequence.current) {
        if (action === "revoke") {
          setNotice("The exact session scope grant was revoked.");
        } else {
          setNotice(`Session ${action} request recorded.`);
        }
      }
      await refresh();
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "The session action could not complete.";
      if (cancellingAdvance) {
        await refresh();
        if (requestSequence === actionSequence.current) setError(message);
      } else if (requestSequence === actionSequence.current) {
        setError(message);
      }
    } finally {
      if (cancellingAdvance) {
        if (cancelPendingSessionIDRef.current === session.id) {
          cancelPendingSessionIDRef.current = "";
          setCancelPendingSessionID("");
        }
      } else {
        if (action === "advance" && advancingSessionIDRef.current === session.id) {
          advancingSessionIDRef.current = "";
          setAdvancingSessionID("");
          if (cancelRequestedSessionIDRef.current === session.id) {
            cancelRequestedSessionIDRef.current = "";
            setCancelRequestedSessionID("");
          }
        }
        setBusy(false);
      }
    }
  }, [busy, refresh]);

  async function queueSession() {
    const toolScope = [
      ...(readWakeStatus ? ["wake.status.read"] : []),
      ...(readEventMetadata ? ["event.metadata.read"] : []),
      ...(readSourceContent ? ["source.content.read"] : []),
      ...(allowLocalProposal ? ["local.model.propose"] : []),
    ];
    if (!selectedWakeID || toolScope.length === 0 || !confirmExactScope ||
        (allowLocalProposal && (!includeEventMetadata || !readEventMetadata))) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await requestRuntimeJSON<RuntimeSession>(`${apiPath}/sessions`, {
        method: "POST",
        body: JSON.stringify({
          wake_id: selectedWakeID,
          context_scope: [
            "wake.reference",
            ...(includeEventMetadata ? ["event.metadata"] : []),
            ...(includeSourceContent ? ["source.content"] : []),
          ],
          tool_scope: toolScope,
          confirm_exact_scope: true,
        }),
      });
      setNotice("A synthetic session checkpoint was stored in the privatepersonal candidate. Store qualification remains open.");
      setSelectedWakeID("");
      setIncludeEventMetadata(false);
      setIncludeSourceContent(false);
      setReadWakeStatus(false);
      setReadEventMetadata(false);
      setReadSourceContent(false);
      setAllowLocalProposal(false);
      setConfirmExactScope(false);
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The runtime session could not be queued.");
    } finally {
      setBusy(false);
    }
  }

  function setSourceReadState(sessionID: string, state: SourceReadUIState) {
    setSourceReadStates((current) => ({ ...current, [sessionID]: state }));
  }

  async function grantExactSource(session: RuntimeSession, event: AgentRuntimeSourceEvent) {
    if (busy) return;
    setBusy(true);
    setSourceReadState(session.id, { status: "granting" });
    try {
      const grant = await postExactSourceReadGrant(session, event);
      const grantedAt = Date.parse(grant.granted_at);
      const expiresAt = Date.parse(grant.expires_at);
      if (
        !sourceGrantMatchesSession(session, grant) ||
        grant.connector_id !== event.connector_id || grant.account_id !== event.account_id ||
        grant.source !== event.source || grant.payload_sha256 !== event.payload_sha256 ||
        grant.state !== "active" || !Number.isFinite(grantedAt) || !Number.isFinite(expiresAt) ||
        expiresAt <= Date.now() || expiresAt - grantedAt <= 0 || expiresAt - grantedAt > sourceReadGrantLifetimeMs
      ) {
        throw new Error("BHG returned a grant that does not match this event or its two-minute expiry.");
      }
      setSourceReadState(session.id, { status: "granted", grant });
      setNotice("One read was granted for the exact synthetic event. Use Read as a separate action.");
      await refresh();
    } catch (cause) {
      setSourceReadState(session.id, {
        status: "failed",
        failedAction: "grant",
        error: cause instanceof Error ? cause.message : "The exact-source grant could not be created.",
      });
    } finally {
      setBusy(false);
    }
  }

  async function readExactSource(session: RuntimeSession, event: AgentRuntimeSourceEvent, grant: SourceReadGrant) {
    if (busy || exactSourceGrantIsExpired(grant, sourceReadClock) || grant.payload_sha256 !== event.payload_sha256) return;
    setBusy(true);
    setSourceReadState(session.id, { status: "reading", grant });
    try {
      const receipt = await postExactSourceRead(session, grant, Date.now());
      if (
        receipt.status !== "source_read" || receipt.grant_id !== grant.id ||
        receipt.event_id !== event.event_id || receipt.source !== event.source ||
        receipt.payload_sha256 !== event.payload_sha256 || !/^[a-f0-9]{64}$/.test(receipt.content_sha256) ||
        !Number.isSafeInteger(receipt.content_bytes) || receipt.content_bytes < 1
      ) {
        throw new Error("BHG returned a source receipt that does not match the one-time grant.");
      }
      setSourceReadState(session.id, { status: "read", receipt });
      setNotice("The synthetic agent read the granted content. Only a digest and byte count were retained.");
      await refresh();
    } catch (cause) {
      setSourceReadState(session.id, {
        status: "failed",
        failedAction: "read",
        ...(cause instanceof SyntheticConnectorPermissionUnavailableError ? { grant, permissionUnavailable: true } : {}),
        error: cause instanceof Error ? cause.message : "The one-time source read failed.",
      });
    } finally {
      setBusy(false);
    }
  }

  async function revokeExactSource(session: RuntimeSession, grant: SourceReadGrant) {
    if (busy || grant.state !== "active" || exactSourceGrantIsExpired(grant, sourceReadClock)) return;
    setBusy(true);
    setSourceReadState(session.id, { status: "revoking", grant });
    try {
      const revoked = await postExactSourceReadRevoke(session, grant, Date.now());
      if (revoked.id !== grant.id || revoked.state !== "revoked") {
        throw new Error("BHG did not confirm revocation of this exact-source grant.");
      }
      setSourceReadState(session.id, { status: "revoked" });
      setNotice("The exact-source grant was revoked before it was read.");
      await refresh();
    } catch (cause) {
      setSourceReadState(session.id, {
        status: "failed",
        failedAction: "revoke",
        grant,
        error: cause instanceof Error ? cause.message : "The exact-source grant could not be revoked.",
      });
    } finally {
      setBusy(false);
    }
  }

  const locked = overview === null && error.toLowerCase().includes("same-user process isolation");
  const unavailable = overview === null && error.length > 0 && !locked;

  return (
    <section className="agent-runtime-panel" aria-labelledby="agent-runtime-title">
      <header className="agent-runtime-heading">
        <div>
          <span className="agent-runtime-kicker">F16 | SCOPED LOCAL RUNTIME</span>
          <h2 id="agent-runtime-title">Runtime sessions</h2>
          <p>Wake references stay scoped. Source content requires a separate exact-event grant. Deterministic session steps never write to providers; an optional local model proposal has its own packet review, one-use grant, and fresh confirmation.</p>
        </div>
        <button type="button" className="agent-runtime-refresh" onClick={() => void refresh()} disabled={busy}>
          Refresh
        </button>
      </header>

      {locked && <p className="agent-runtime-message locked" role="status">Protected runtime controls are locked until the packaged owner and same-user boundary qualify. {error}</p>}
      {unavailable && <p className="agent-runtime-message error" role="alert">The runtime API is not available in this build. {error}</p>}
      {error && !locked && !unavailable && <p className="agent-runtime-message error" role="alert">{error}</p>}
      {notice && <p className="agent-runtime-message success" role="status">{notice}</p>}

      <div className="agent-runtime-disclosure">
        <strong>{runtimePersistenceDisclosure(overview)}</strong>
        <span>Session checkpoints use a local privatepersonal candidate whose storage and restart recovery are not F13-qualified product guarantees. An interrupted step is marked failed and is never replayed. Model and source grants are process-only and revoked on recovery. Local-model proposal text is untrusted, response-only, not stored in the checkpoint, and not restored after restart. LocalService, protected storage, installed-owner verification, and durable agent qualification remain open.</span>
      </div>

      <div className="agent-runtime-queue">
        <label htmlFor="agent-runtime-wake">Queued wake</label>
        <select id="agent-runtime-wake" value={selectedWakeID} onChange={(event) => setSelectedWakeID(event.target.value)} disabled={busy || queuedWakes.length === 0}>
          <option value="">Choose one queued wake</option>
          {queuedWakes.map((wake) => <option key={wake.id} value={wake.id}>{wake.agent_id} | {wake.event_id} | {wake.id}</option>)}
        </select>
        <fieldset disabled={busy || !selectedWakeID}>
          <legend>Exact context and read-only tool scope</legend>
          <label><input type="checkbox" checked readOnly /> <span>Wake reference and state</span></label>
          <label><input type="checkbox" checked={includeEventMetadata} onChange={(event) => { setIncludeEventMetadata(event.target.checked); if (!event.target.checked) { setReadEventMetadata(false); setAllowLocalProposal(false); } }} /> <span>Event kind, source, and payload digest</span></label>
          <label><input type="checkbox" checked={includeSourceContent} onChange={(event) => { setIncludeSourceContent(event.target.checked); if (!event.target.checked) setReadSourceContent(false); }} /> <span>Synthetic source content (requires a separate exact-source grant before reading)</span></label>
          <label><input type="checkbox" checked={readWakeStatus} onChange={(event) => setReadWakeStatus(event.target.checked)} /> <span>Allow wake status read</span></label>
          <label><input type="checkbox" checked={readEventMetadata} disabled={!includeEventMetadata} onChange={(event) => { setReadEventMetadata(event.target.checked); if (!event.target.checked) setAllowLocalProposal(false); }} /> <span>Allow event metadata read</span></label>
          <label><input type="checkbox" checked={readSourceContent} disabled={!includeSourceContent} onChange={(event) => setReadSourceContent(event.target.checked)} /> <span>Allow exact source read</span></label>
          <label><input type="checkbox" checked={allowLocalProposal} disabled={!includeEventMetadata || !readEventMetadata} onChange={(event) => setAllowLocalProposal(event.target.checked)} /> <span>Allow one separate local model proposal for this metadata-only session</span></label>
        </fieldset>
        <label className="agent-runtime-confirm"><input type="checkbox" checked={confirmExactScope} onChange={(event) => setConfirmExactScope(event.target.checked)} disabled={busy || !selectedWakeID} /> <span>I reviewed this exact scope and want a synthetic session for this wake.</span></label>
        <button type="button" className="agent-runtime-primary" onClick={() => void queueSession()} disabled={busy || !selectedWakeID || (!readWakeStatus && !readEventMetadata && !readSourceContent && !allowLocalProposal) || (allowLocalProposal && (!includeEventMetadata || !readEventMetadata)) || !confirmExactScope}>
          Queue scoped session
        </button>
        {queuedWakes.length === 0 && <p className="agent-runtime-empty">No queued wake is available. Create a synthetic event in Events &amp; Agents first.</p>}
      </div>

      <div className="agent-runtime-sessions" aria-live="polite">
        {overview?.sessions.map((session) => {
          const cancelOutcomeUnknown = Boolean(cancelOutcomeUnknownSessionIDs[session.id]);
          const advanceOutcomeUnknown = Boolean(advanceOutcomeUnknownSessions[session.id]);
          const unknownSessionID = cancelOutcomeUnknown ? session.id : "";
          const unknownAdvanceSessionID = advanceOutcomeUnknown ? session.id : "";
          const actionDisabled = (action: RuntimeAction) => runtimeActionIsDisabled(
            action, session.id, busy, advancingSessionID, cancelPendingSessionID, cancelRequestedSessionID, unknownSessionID, unknownAdvanceSessionID,
          );
          const visibleResult = runtimeSessionResultForDisplay(session);
          return (
          <article className="agent-runtime-session" key={session.id}>
            <div className="agent-runtime-session-head">
              <div><strong>{session.agent_id}</strong><small>{session.wake_id} | {session.id}</small></div>
              <span className={`agent-runtime-state ${session.state}`}>{session.state}</span>
            </div>
            {runtimeSessionIsTerminal(session)
              ? <AgentRuntimeTerminalStatus session={session} />
              : <div className="agent-runtime-scopes">
                  <span>Context: {session.context_scope.join(", ")}</span>
                  <span>Read tools: {session.tool_scope.join(", ")}</span>
                  <span>Grant: {session.grant.state}</span>
                  <span>Step {session.step}/2 | stored revision {session.persistence_revision ?? 0}</span>
                  {session.in_flight_step ? <span>Step {session.in_flight_step} was interrupted; it will not be replayed.</span> : null}
                </div>}
            <AgentRuntimeRecoveryNotice session={session} />
            <AgentRuntimeCancellationRecoveryNotice uncertain={cancelOutcomeUnknown} />
            <AgentRuntimeAdvanceRecoveryNotice uncertain={advanceOutcomeUnknown} />
            {visibleResult && <p className="agent-runtime-result">{visibleResult.detail}</p>}
            <div className="agent-runtime-actions">
              {session.state === "queued" && <button type="button" onClick={() => void act(session, "start")} disabled={actionDisabled("start")}>Start</button>}
              {session.state === "running" && <>
                <button type="button" onClick={() => void act(session, "advance")} disabled={actionDisabled("advance") || session.step >= 2}>Run one synthetic step</button>
                <button type="button" onClick={() => void act(session, "pause")} disabled={actionDisabled("pause")}>Pause</button>
              </>}
              {session.state === "paused" && session.grant.state === "active" && <button type="button" onClick={() => void act(session, "resume")} disabled={actionDisabled("resume")}>Resume</button>}
              {(session.state === "queued" || session.state === "paused") && session.grant.state === "revoked" && session.grant.id === "" && (
                <div className="agent-runtime-reauthorize">
                  <p>Confirm the exact stored scopes below to create a fresh, session-only grant.</p>
                  <label>
                    <input type="checkbox" checked={reauthorizeConfirmed[session.id] ?? false} onChange={(event) => setReauthorizeConfirmed((current) => ({ ...current, [session.id]: event.target.checked }))} disabled={busy || cancelOutcomeUnknown} />
                    <span>I reviewed and approve this exact stored context and read-only tool scope.</span>
                  </label>
                  <button type="button" className="agent-runtime-primary" disabled={busy || cancelOutcomeUnknown || !(reauthorizeConfirmed[session.id] ?? false)} onClick={() => {
                    if (busy || cancelOutcomeUnknown || !(reauthorizeConfirmed[session.id] ?? false)) return;
                    setBusy(true);
                    setError("");
                    setNotice("");
                    void postRuntimeReauthorization(session, true).then((updated) => {
                      if (!updated.grant.id || updated.grant.state !== "active" || updated.context_scope.join("|") !== session.context_scope.join("|") || updated.tool_scope.join("|") !== session.tool_scope.join("|")) {
                        throw new Error("BHG returned a grant that does not match the stored scopes.");
                      }
                      setNotice("A fresh process-session grant now covers only the stored scopes.");
                      setReauthorizeConfirmed((current) => ({ ...current, [session.id]: false }));
                      return refresh();
                    }).catch((cause) => setError(cause instanceof Error ? cause.message : "The stored scope could not be reauthorized.")).finally(() => setBusy(false));
                  }}>Reauthorize exact stored scope</button>
                </div>
              )}
              {!(["completed", "failed", "cancelled"].includes(session.state)) && (
                <button
                  type="button"
                  onClick={() => void act(session, "cancel")}
                  disabled={actionDisabled("cancel")}
                >
                  {advancingSessionID === session.id
                    ? cancelPendingSessionID === session.id || cancelRequestedSessionID === session.id ? "Cancelling active step…" : "Cancel active step"
                    : cancelOutcomeUnknown ? "Retry cancellation" : "Cancel"}
                </button>
              )}
              {runtimeSessionCanRenderRevokeControl(session) && <button type="button" onClick={() => void act(session, "revoke")} disabled={actionDisabled("revoke")}>Revoke scope</button>}
            </div>
            {session.state === "running" && !cancelOutcomeUnknown && (
              <>
                <AgentRuntimeLocalProposalControls key={`${session.id}:${session.grant.id}`} session={session} />
                <AgentRuntimeSourceReadControls
                  session={session}
                  sourceEvents={sourceEvents}
                  state={sourceReadStates[session.id] ?? { status: "idle" }}
                  now={sourceReadClock}
                  busy={busy}
                  onGrant={(event) => void grantExactSource(session, event)}
                  onRead={(event, grant) => void readExactSource(session, event, grant)}
                  onRevoke={(grant) => void revokeExactSource(session, grant)}
                />
              </>
            )}
          </article>
          );
        })}
        {overview && overview.sessions.length === 0 && <p className="agent-runtime-empty">No synthetic runtime checkpoint is stored yet.</p>}
      </div>
    </section>
  );
}

type SourceReadControlsProps = {
  session: RuntimeSession;
  sourceEvents: readonly AgentRuntimeSourceEvent[];
  state: SourceReadUIState;
  now: number;
  busy: boolean;
  onGrant: (event: AgentRuntimeSourceEvent) => void;
  onRead: (event: AgentRuntimeSourceEvent, grant: SourceReadGrant) => void;
  onRevoke: (grant: SourceReadGrant) => void;
};

export function AgentRuntimeSourceReadControls({
  session,
  sourceEvents,
  state,
  now,
  busy,
  onGrant,
  onRead,
  onRevoke,
}: SourceReadControlsProps) {
  if (session.state !== "running") return null;
  const allowed = sessionCanReadExactSource(session);
  const event = exactSyntheticSourceForSession(session, sourceEvents);
  const grant = state.grant;
  const matchingGrant = grant && event && sourceGrantMatchesSession(session, grant) &&
    grant.connector_id === event.connector_id && grant.account_id === event.account_id &&
    grant.source === event.source && grant.payload_sha256 === event.payload_sha256
    ? grant
    : undefined;
  const expired = matchingGrant ? exactSourceGrantIsExpired(matchingGrant, now) : false;
  const activeGrant = matchingGrant?.state === "active" && !expired ? matchingGrant : undefined;
  const grantMismatch = state.status === "granted" && !matchingGrant;
  const grantExpired = state.status === "granted" && Boolean(matchingGrant) && expired;
  const grantInactive = state.status === "granted" && Boolean(matchingGrant) && !expired && matchingGrant?.state !== "active";
  const grantOperationInProgress = state.status === "granting" || state.status === "reading" || state.status === "revoking";
  const showGrantButton = state.status === "idle" || state.status === "revoked" || state.status === "read" || state.status === "failed" || grantExpired || grantInactive || grantMismatch;

  return (
    <section className="agent-runtime-source-read" aria-label={`Exact source read for ${session.agent_id}`}>
      <div>
        <span className="agent-runtime-source-kicker">SEPARATE SOURCE PERMISSION</span>
        <h3>Read one synthetic event</h3>
        <p>Content reaches the bounded synthetic agent only after your grant. This panel never displays the event subject or body.</p>
      </div>

      {!allowed && <p className="agent-runtime-source-message blocked" role="status">This session needs the separate <code>source.content</code> context and <code>source.content.read</code> tool scope before a source grant is available. Event metadata scope does not grant source content. You must still confirm this exact event for a one-time read.</p>}
      {allowed && !event && <p className="agent-runtime-source-message blocked" role="status">No unique matching synthetic event reference is available. Refresh Events &amp; Agents; no source can be read from this session.</p>}

      {allowed && event && (
        <>
          <dl className="agent-runtime-source-binding">
            <div><dt>Connector</dt><dd><code>{event.connector_id}</code></dd></div>
            <div><dt>Account</dt><dd><code>{event.account_id}</code></dd></div>
            <div><dt>Source</dt><dd><code>{event.source}</code></dd></div>
            <div><dt>Event ID</dt><dd><code>{event.event_id}</code></dd></div>
            <div><dt>Payload SHA-256</dt><dd><code>{event.payload_sha256}</code></dd></div>
          </dl>
          <p className="agent-runtime-source-message">BHG checks that the synthetic connector is still connected before granting or reading. If permission is lost, reconnect and create a fresh exact-source grant; the service checks permission again before reading.</p>

          {state.status === "idle" && <p className="agent-runtime-source-message">The event stays unread until you grant this exact connector, account, event, and digest.</p>}
          {state.status === "granting" && <p className="agent-runtime-source-message" role="status">Creating a two-minute, one-read grant for this exact event…</p>}
          {state.status === "granted" && activeGrant && (
            <>
              <p className="agent-runtime-source-message" role="status">Grant active for one read. It expires in two minutes, at <time dateTime={activeGrant.expires_at}>{activeGrant.expires_at}</time>.</p>
              <div className="agent-runtime-source-actions">
                <button type="button" className="agent-runtime-primary" onClick={() => onRead(event, activeGrant)} disabled={busy}>Read exact source once</button>
                <button type="button" onClick={() => onRevoke(activeGrant)} disabled={busy}>Revoke before reading</button>
              </div>
            </>
          )}
          {state.status === "granted" && grantExpired && <p className="agent-runtime-source-message blocked" role="status">This exact-source grant expired. Grant a fresh two-minute read to continue.</p>}
          {state.status === "granted" && grantInactive && <p className="agent-runtime-source-message blocked" role="status">This exact-source grant is no longer active. Create a fresh grant before reading.</p>}
          {state.status === "granted" && grantMismatch && <p className="agent-runtime-source-message blocked" role="status">The saved grant no longer matches the current event digest. It cannot be used; create a fresh grant for the displayed event.</p>}
          {state.status === "reading" && <p className="agent-runtime-source-message" role="status">The synthetic agent is reading the exact source. The read grant is already consumed and cannot be replayed.</p>}
          {state.status === "revoking" && <p className="agent-runtime-source-message" role="status">Revoking the exact-source grant. No read will be started.</p>}
          {state.status === "revoked" && <p className="agent-runtime-source-message" role="status">The one-time grant was revoked before the source was read.</p>}
          {state.permissionUnavailable && activeGrant && <p className="agent-runtime-source-message blocked" role="status">No read request was sent. Revoke this unused grant before reconnecting, then create a fresh grant.</p>}
          {state.status === "read" && state.receipt && (
            <div className="agent-runtime-source-receipt" role="status">
              <strong>One-time source read completed</strong>
              <span>Content SHA-256: <code>{state.receipt.content_sha256}</code></span>
              <span>Bytes consumed: <code>{state.receipt.content_bytes}</code></span>
              <small>The receipt contains no subject or body. The untrusted source was not saved to durable storage.</small>
            </div>
          )}
          {state.status === "failed" && state.error && <p className="agent-runtime-source-message error" role="alert">{state.error}</p>}

          {showGrantButton && !grantOperationInProgress && (
            <div className="agent-runtime-source-actions">
              {state.permissionUnavailable && activeGrant ? (
                <button type="button" onClick={() => onRevoke(activeGrant)} disabled={busy}>Revoke unused grant</button>
              ) : state.status === "failed" && state.failedAction === "revoke" && activeGrant ? (
                <button type="button" onClick={() => onRevoke(activeGrant)} disabled={busy}>Retry revoke</button>
              ) : (
                <button type="button" className="agent-runtime-primary" onClick={() => onGrant(event)} disabled={busy}>
                  {state.status === "read" ? "Grant another one-time read" : "Grant one exact-source read"}
                </button>
              )}
            </div>
          )}
        </>
      )}
    </section>
  );
}
