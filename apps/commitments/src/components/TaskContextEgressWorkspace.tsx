import { useCallback, useEffect, useReducer, useRef } from "react";
import { TaskContextEgressPanel } from "./TaskContextEgressPanel";
import type { TaskContextAssertionSelection, TaskContextEgressModel } from "./TaskContextEgressPanel";
import {
  isTaskContextEgressRuntimeInvalidation,
  TASK_CONTEXT_EGRESS_RUNTIME_INVALIDATION_EVENT,
  TASK_CONTEXT_EGRESS_RUNTIME_INVALIDATION_RESULT_EVENT,
  type TaskContextEgressRuntimeInvalidation,
  type TaskContextEgressRuntimeInvalidationResult,
} from "./task-context-egress-lifecycle";
import "./task-context-egress-workspace.css";

type Session = {
  id: string;
  agent_id: string;
  state: string;
  in_flight_step?: number;
  context_scope: string[];
  tool_scope: string[];
  grant: { id: string; state: string; context_scope: string[]; tool_scope: string[]; revoked_at?: string };
};

type SourceChoice = { id: string; filename: string; sha256?: string };
type AssertionChoice = {
  id: string;
  version: number;
  source_id: string;
  source_sha256?: string;
  assertion_sha256?: string;
  predicate: string;
  value: string;
};

type ReviewedEvidence = {
  sources: SourceChoice[];
  assertions: AssertionChoice[];
};

const MAX_AVAILABLE_SOURCES = 250;
const MAX_SELECTED_SOURCES = 50;
const MAX_SELECTED_ASSERTIONS = 100;

type WorkspaceState = {
  requestID: number;
  sessions: Session[];
  sessionID: string;
  sourceIDs: string[];
  assertionSelections: TaskContextAssertionSelection[];
  reviewedEvidence: ReviewedEvidence;
  effectiveDate: string;
  loading: boolean;
  error: string;
  lifecycleMessage: string;
  lifecyclePending: boolean;
  refreshBlocked: boolean;
};

type WorkspaceAction =
  | { type: "sessions-loading"; requestID: number }
  | { type: "sessions-loaded"; requestID: number; sessions: Session[] }
  | { type: "sessions-failed"; requestID: number; error: string }
  | { type: "session-selected"; sessionID: string }
  | { type: "effective-date-changed"; effectiveDate: string }
  | { type: "source-toggled"; sourceID: string; source?: SourceChoice }
  | { type: "assertion-toggled"; selection: TaskContextAssertionSelection; assertion?: AssertionChoice }
  | { type: "selection-cleared" }
  | { type: "refresh-block-changed"; taskID: string; sessionGrantID: string; blocked: boolean }
  | { type: "runtime-invalidated"; detail: TaskContextEgressRuntimeInvalidation }
  | { type: "runtime-invalidation-resolved"; detail: TaskContextEgressRuntimeInvalidationResult };

export function initialTaskContextWorkspaceState(effectiveDate = todayUTC()): WorkspaceState {
  return {
    requestID: 0,
    sessions: [],
    sessionID: "",
    sourceIDs: [],
    assertionSelections: [],
    reviewedEvidence: { sources: [], assertions: [] },
    effectiveDate,
    loading: false,
    error: "",
    lifecycleMessage: "",
    lifecyclePending: false,
    refreshBlocked: false,
  };
}

export function reduceTaskContextWorkspace(state: WorkspaceState, action: WorkspaceAction): WorkspaceState {
  switch (action.type) {
    case "sessions-loading":
      if (action.requestID <= state.requestID || state.refreshBlocked || state.lifecyclePending) return state;
      return {
        ...state,
        requestID: action.requestID,
        sessions: [],
        sessionID: "",
        sourceIDs: [],
        assertionSelections: [],
        reviewedEvidence: { sources: [], assertions: [] },
        effectiveDate: todayUTC(),
        loading: true,
        error: "",
        lifecycleMessage: "",
        lifecyclePending: false,
        refreshBlocked: false,
      };
    case "sessions-loaded":
      if (action.requestID !== state.requestID || !state.loading) return state;
      return { ...state, sessions: action.sessions.filter(sessionCanPrepareContext), loading: false };
    case "sessions-failed":
      if (action.requestID !== state.requestID || !state.loading) return state;
      return { ...state, sessions: [], sessionID: "", sourceIDs: [], assertionSelections: [],
        reviewedEvidence: { sources: [], assertions: [] }, loading: false, error: action.error };
    case "session-selected": {
      if (state.lifecycleMessage || (state.refreshBlocked && action.sessionID !== state.sessionID)) return state;
      const sessionID = state.sessions.some((session) => session.id === action.sessionID) ? action.sessionID : "";
      return {
        ...state,
        sessionID,
        sourceIDs: [],
        assertionSelections: [],
        reviewedEvidence: { sources: [], assertions: [] },
        effectiveDate: todayUTC(),
        lifecycleMessage: state.lifecyclePending ? state.lifecycleMessage : "",
        // Hold refresh until the mounted egress panel reports whether it has
        // an active, pending, or uncertain one-use grant.
        refreshBlocked: Boolean(sessionID),
      };
    }
    case "effective-date-changed":
      return state.sessionID && !state.lifecycleMessage ? { ...state, effectiveDate: action.effectiveDate } : state;
    case "source-toggled": {
      if (!state.sessionID || state.lifecycleMessage) return state;
      const selected = state.sourceIDs.includes(action.sourceID);
      const sources = state.reviewedEvidence.sources.filter((source) => source.id !== action.sourceID);
      if (!selected && action.source) sources.push({ ...action.source });
      return {
        ...state,
        sourceIDs: selected
          ? state.sourceIDs.filter((id) => id !== action.sourceID)
          : [...state.sourceIDs, action.sourceID],
        reviewedEvidence: { ...state.reviewedEvidence, sources },
      };
    }
    case "assertion-toggled": {
      if (!state.sessionID || state.lifecycleMessage) return state;
      const selected = state.assertionSelections.some((selection) =>
        selection.assertion_id === action.selection.assertion_id && selection.assertion_version === action.selection.assertion_version);
      const assertions = state.reviewedEvidence.assertions.filter((assertion) => assertion.id !== action.selection.assertion_id);
      if (!selected && action.assertion) assertions.push({ ...action.assertion });
      return {
        ...state,
        assertionSelections: selected
          ? state.assertionSelections.filter((selection) =>
            selection.assertion_id !== action.selection.assertion_id || selection.assertion_version !== action.selection.assertion_version)
          : [...state.assertionSelections, action.selection],
        reviewedEvidence: { ...state.reviewedEvidence, assertions },
      };
    }
    case "selection-cleared":
      return state.lifecycleMessage ? state : { ...state, sourceIDs: [], assertionSelections: [],
        reviewedEvidence: { sources: [], assertions: [] } };
    case "refresh-block-changed": {
      const session = state.sessions.find((candidate) => candidate.id === state.sessionID);
      if (!session || session.id !== action.taskID || session.grant.id !== action.sessionGrantID ||
          state.refreshBlocked === action.blocked) return state;
      return { ...state, refreshBlocked: action.blocked };
    }
    case "runtime-invalidated": {
      const session = state.sessions.find((candidate) => candidate.id === state.sessionID);
      if (!session || session.id !== action.detail.task_id || session.grant.id !== action.detail.session_grant_id) return state;
      const reason = action.detail.action === "cancel" ? "Cancellation" : "Scope revocation";
      return {
        ...state,
        sourceIDs: [],
        assertionSelections: [],
        reviewedEvidence: { sources: [], assertions: [] },
        lifecycleMessage: `${reason} was requested for this exact runtime session. The source and assertion selection was cleared. Its task-context review is invalidated; keep this panel open until the separate local grant is revoked. Only session, grant, and packet references are retained.`,
        lifecyclePending: true,
      };
    }
    case "runtime-invalidation-resolved": {
      const session = state.sessions.find((candidate) => candidate.id === state.sessionID);
      if (!session || session.id !== action.detail.task_id || session.grant.id !== action.detail.session_grant_id) return state;
      const message = action.detail.status === "unknown"
        ? "The exact local review grant could not be confirmed revoked. Keep this workspace open and retry revocation in the task-context panel; refresh is locked."
        : "The exact task-context review is invalidated and any known one-use local grant is revoked. You may refresh eligible tasks now.";
      return { ...state, lifecycleMessage: message, lifecyclePending: action.detail.status === "unknown" };
    }
  }
}

export function isTaskRuntimeSession(value: unknown): value is Session {
  if (!value || typeof value !== "object") return false;
  const candidate = value as Partial<Session>;
  const inFlightStepValid = candidate.in_flight_step === undefined ||
    (Number.isSafeInteger(candidate.in_flight_step) && candidate.in_flight_step >= 0);
  const revokedAtValid = candidate.grant?.revoked_at === undefined ||
    (typeof candidate.grant.revoked_at === "string" && Number.isFinite(Date.parse(candidate.grant.revoked_at)));
  const grantContextMatches = Array.isArray(candidate.grant?.context_scope) && Array.isArray(candidate.context_scope) &&
    candidate.grant.context_scope.length === candidate.context_scope.length &&
    candidate.grant.context_scope.every((scope, index) => typeof scope === "string" && scope === candidate.context_scope?.[index]);
  const grantToolsMatch = Array.isArray(candidate.grant?.tool_scope) && Array.isArray(candidate.tool_scope) &&
    candidate.grant.tool_scope.length === candidate.tool_scope.length &&
    candidate.grant.tool_scope.every((scope, index) => typeof scope === "string" && scope === candidate.tool_scope?.[index]);
  return typeof candidate.id === "string" && typeof candidate.agent_id === "string" && typeof candidate.state === "string" &&
    inFlightStepValid && revokedAtValid && grantContextMatches && grantToolsMatch &&
    Array.isArray(candidate.context_scope) && candidate.context_scope.every((scope) => typeof scope === "string") &&
    Array.isArray(candidate.tool_scope) && candidate.tool_scope.every((scope) => typeof scope === "string") &&
    Boolean(candidate.grant && typeof candidate.grant.id === "string" && typeof candidate.grant.state === "string");
}

export async function readTaskContextRuntimeSessions(signal: AbortSignal, fetcher: typeof fetch = fetch): Promise<Session[]> {
  const response = await fetcher("/api/v1/agent-runtime", { credentials: "same-origin", cache: "no-store", signal });
  const body = await response.json().catch(() => null) as unknown;
  if (!response.ok) {
    const message = body && typeof body === "object" && "error" in body && typeof body.error === "string"
      ? body.error
      : `BHG could not load persisted task sessions (HTTP ${response.status}).`;
    throw new Error(message);
  }
  if (!body || typeof body !== "object" || !("sessions" in body) || !Array.isArray(body.sessions)) {
    throw new Error("BHG returned an incomplete task-session list.");
  }
  if (!body.sessions.every(isTaskRuntimeSession)) throw new Error("BHG returned an invalid task-session entry.");
  const sessions = body.sessions as Session[];
  if (new Set(sessions.map((session) => session.id)).size !== sessions.length) {
    throw new Error("BHG returned a duplicate task-session identity. Refresh eligible tasks before preparing context.");
  }
  return sessions;
}

function sessionCanPrepareContext(session: Session): boolean {
	return session.state === "running" && session.grant.state === "active" && session.grant.id.length > 0 &&
    session.grant.context_scope?.length === session.context_scope.length &&
    session.grant.context_scope.every((scope, index) => scope === session.context_scope[index]) &&
    session.grant.tool_scope?.length === session.tool_scope.length &&
    session.grant.tool_scope.every((scope, index) => scope === session.tool_scope[index]) &&
    (session.in_flight_step === undefined || session.in_flight_step === 0) &&
		session.context_scope.includes("source.content") && session.tool_scope.includes("source.content.read") &&
		session.context_scope.includes("wake.reference") && session.tool_scope.includes("wake.status.read");
}

export function hasTaskContextSelection(sourceIDs: readonly string[], selectedAssertions: readonly TaskContextAssertionSelection[]): boolean {
  return sourceIDs.length > 0 || selectedAssertions.length > 0;
}

function validOptionalDigest(value: string | undefined): boolean {
  return value === undefined || (typeof value === "string" && /^[a-f0-9]{64}$/i.test(value));
}

function sameReviewedSource(left: SourceChoice, right: SourceChoice): boolean {
  return left.id === right.id && left.filename === right.filename && left.sha256 === right.sha256;
}

function sameReviewedAssertion(left: AssertionChoice, right: AssertionChoice): boolean {
  return left.id === right.id && left.version === right.version && left.source_id === right.source_id &&
    left.source_sha256 === right.source_sha256 && left.assertion_sha256 === right.assertion_sha256 &&
    left.predicate === right.predicate && left.value === right.value;
}

export function validateTaskContextWorkspaceSelection(
  sourceIDs: readonly string[],
  selectedAssertions: readonly TaskContextAssertionSelection[],
  sources: readonly SourceChoice[],
  assertions: readonly AssertionChoice[],
  reviewedEvidence?: ReviewedEvidence,
): string | null {
  if (sources.length > MAX_AVAILABLE_SOURCES) {
    return "Current Evidence has more source versions than the 250-source preview limit. Refresh or reduce the available source list before preparing a preview.";
  }

  const sourceIDsAvailable = new Set<string>();
  for (const source of sources) {
    if (!source || typeof source.id !== "string" || source.id.length === 0 || typeof source.filename !== "string" ||
        !validOptionalDigest(source.sha256) || sourceIDsAvailable.has(source.id)) {
      return "Current Evidence has a missing or duplicate source identifier. Refresh Evidence before preparing a preview.";
    }
    sourceIDsAvailable.add(source.id);
  }

  if (sourceIDs.length > MAX_SELECTED_SOURCES || selectedAssertions.length > MAX_SELECTED_ASSERTIONS) {
    return "Choose no more than 50 source versions and 100 assertion passages for one preview.";
  }
  const selectedSourceIDs = new Set<string>();
  for (const sourceID of sourceIDs) {
    if (typeof sourceID !== "string" || sourceID.length === 0 || selectedSourceIDs.has(sourceID)) {
      return "The selected source list is malformed. Clear it and choose the current source versions again.";
    }
    if (!sourceIDsAvailable.has(sourceID)) {
      return "Evidence changed after this selection was made. Clear the stale selection and choose from the current source versions before preparing a preview.";
    }
    const current = sources.find((source) => source.id === sourceID);
    const reviewed = reviewedEvidence?.sources.find((source) => source.id === sourceID);
    if (reviewedEvidence && (!current || !reviewed || !sameReviewedSource(reviewed, current))) {
      return "Evidence changed after this source was selected. Clear the stale selection and review its exact current version and digest before preparing a preview.";
    }
    selectedSourceIDs.add(sourceID);
  }

  const assertionsByID = new Map<string, AssertionChoice[]>();
  for (const assertion of assertions) {
    if (!assertion || typeof assertion.id !== "string" || assertion.id.length === 0 ||
        !Number.isSafeInteger(assertion.version) || assertion.version < 1 ||
        typeof assertion.source_id !== "string" || assertion.source_id.length === 0 ||
        typeof assertion.predicate !== "string" || typeof assertion.value !== "string" ||
        !validOptionalDigest(assertion.source_sha256) || !validOptionalDigest(assertion.assertion_sha256)) {
      return "Current Evidence has an invalid assertion reference. Refresh Evidence before preparing a preview.";
    }
    const choices = assertionsByID.get(assertion.id) ?? [];
    choices.push(assertion);
    assertionsByID.set(assertion.id, choices);
  }

  const selectedAssertionIDs = new Set<string>();
  for (const selected of selectedAssertions) {
    if (!selected || typeof selected.assertion_id !== "string" || selected.assertion_id.length === 0 ||
        !Number.isSafeInteger(selected.assertion_version) || selected.assertion_version < 1 ||
        selectedAssertionIDs.has(selected.assertion_id)) {
      return "The selected assertion list is malformed or contains a duplicate. Clear it and choose the current passages again.";
    }
    const matches = assertionsByID.get(selected.assertion_id) ?? [];
    if (matches.length !== 1 || matches[0].version !== selected.assertion_version || !sourceIDsAvailable.has(matches[0].source_id)) {
      return "Evidence changed after this assertion was selected. Clear the stale selection and choose the current assertion version before preparing a preview.";
    }
    const reviewed = reviewedEvidence?.assertions.find((assertion) => assertion.id === selected.assertion_id);
    if (reviewedEvidence && (!reviewed || !sameReviewedAssertion(reviewed, matches[0]))) {
      return "Evidence changed after this assertion was selected. Clear the stale selection and review its exact current passage and digest before preparing a preview.";
    }
    const source = sources.find((candidate) => candidate.id === matches[0].source_id);
    if (source?.sha256 && matches[0].source_sha256 && source.sha256 !== matches[0].source_sha256) {
      return "Evidence changed between the selected assertion and its source version. Refresh Evidence before preparing a preview.";
    }
    selectedAssertionIDs.add(selected.assertion_id);
  }
  return null;
}

export function buildTaskContextEgressSelection(
  session: Session,
  effectiveDate: string,
  sourceIDs: readonly string[],
  assertions: readonly TaskContextAssertionSelection[],
) {
  return {
    task_id: session.id,
    session_grant_id: session.grant.id,
    effective_date: effectiveDate,
    source_ids: [...sourceIDs].sort(),
    assertions: [...assertions].sort((left, right) => left.assertion_id.localeCompare(right.assertion_id)),
  };
}

export function resolveTaskContextEgressWorkspaceSelection(
  session: Session,
  effectiveDate: string,
  sourceIDs: readonly string[],
  selectedAssertions: readonly TaskContextAssertionSelection[],
  sources: readonly SourceChoice[],
  assertions: readonly AssertionChoice[],
  reviewedEvidence?: ReviewedEvidence,
): { selection: ReturnType<typeof buildTaskContextEgressSelection>; problem: string | null } {
  const problem = validateTaskContextWorkspaceSelection(sourceIDs, selectedAssertions, sources, assertions, reviewedEvidence);
  return {
    problem,
    // Keep the egress panel mounted so it can invalidate/revoke any existing
    // one-use grant, but never give it a selection the current workspace cannot
    // display and verify.
    selection: buildTaskContextEgressSelection(session, effectiveDate, problem ? [] : sourceIDs, problem ? [] : selectedAssertions),
  };
}

function todayUTC(): string {
  return new Date().toISOString().slice(0, 10);
}

export function TaskContextEgressWorkspace({
  sources,
  assertions,
  model,
}: {
  sources: readonly SourceChoice[];
  assertions: readonly AssertionChoice[];
  model: TaskContextEgressModel | null;
}) {
  const [workspace, dispatch] = useReducer(reduceTaskContextWorkspace, undefined, initialTaskContextWorkspaceState);
  const requestSequence = useRef(0);
  const activeLoad = useRef<AbortController | null>(null);
  const { sessions, sessionID, sourceIDs, assertionSelections, effectiveDate, loading, error, lifecycleMessage, lifecyclePending, refreshBlocked } = workspace;

  const onRefreshBlockChange = useCallback((taskID: string, sessionGrantID: string, blocked: boolean) => {
    dispatch({ type: "refresh-block-changed", taskID, sessionGrantID, blocked });
  }, []);

  useEffect(() => () => {
    requestSequence.current += 1;
    activeLoad.current?.abort();
    activeLoad.current = null;
  }, []);

  useEffect(() => {
    const onInvalidation = (event: Event) => {
      const detail = (event as CustomEvent<unknown>).detail;
      if (!isTaskContextEgressRuntimeInvalidation(detail)) return;
      dispatch({ type: "runtime-invalidated", detail });
    };
    const onInvalidationResult = (event: Event) => {
      const detail = (event as CustomEvent<unknown>).detail as TaskContextEgressRuntimeInvalidationResult | null;
      if (detail && typeof detail === "object" && typeof detail.task_id === "string" && typeof detail.session_grant_id === "string" &&
          ["revoked", "invalidated", "unknown"].includes(detail.status)) {
        dispatch({ type: "runtime-invalidation-resolved", detail });
      }
    };
    window.addEventListener(TASK_CONTEXT_EGRESS_RUNTIME_INVALIDATION_EVENT, onInvalidation);
    window.addEventListener(TASK_CONTEXT_EGRESS_RUNTIME_INVALIDATION_RESULT_EVENT, onInvalidationResult);
    return () => {
      window.removeEventListener(TASK_CONTEXT_EGRESS_RUNTIME_INVALIDATION_EVENT, onInvalidation);
      window.removeEventListener(TASK_CONTEXT_EGRESS_RUNTIME_INVALIDATION_RESULT_EVENT, onInvalidationResult);
    };
  }, []);

  async function loadSessions() {
    if (loading || lifecyclePending || refreshBlocked) return;
    const requestID = ++requestSequence.current;
    activeLoad.current?.abort();
    const controller = new AbortController();
    activeLoad.current = controller;
    dispatch({ type: "sessions-loading", requestID });
    try {
      const next = await readTaskContextRuntimeSessions(controller.signal);
      dispatch({ type: "sessions-loaded", requestID, sessions: next });
    } catch (cause) {
      if (requestID !== requestSequence.current) return;
      dispatch({ type: "sessions-failed", requestID, error: cause instanceof Error ? cause.message : "Persisted task sessions are unavailable." });
    } finally {
      if (activeLoad.current === controller) activeLoad.current = null;
    }
  }

  const availableAssertions = assertions;
  const selectedSession = sessions.find((session) => session.id === sessionID);
  const resolvedSelection = selectedSession
    ? resolveTaskContextEgressWorkspaceSelection(selectedSession, effectiveDate, sourceIDs, assertionSelections, sources, availableAssertions, workspace.reviewedEvidence)
    : { problem: null, selection: { task_id: "", session_grant_id: "", effective_date: effectiveDate, source_ids: [], assertions: [] } };
  const selectionProblem = resolvedSelection.problem;

  function toggleSource(source: SourceChoice) {
    dispatch({ type: "source-toggled", sourceID: source.id, source });
  }

  function toggleAssertion(assertion: AssertionChoice) {
    dispatch({ type: "assertion-toggled", selection: { assertion_id: assertion.id, assertion_version: assertion.version }, assertion });
  }

  return (
    <section className="task-context-egress-workspace" aria-label="Task context and local destination review">
      <p>Choose one persisted task and the exact source versions and/or owner-accepted assertion passages it needs. The full source text is included only when you select that source. Nothing is sent until you inspect the packet and explicitly start one local review.</p>
      <button type="button" onClick={() => void loadSessions()} disabled={loading || lifecyclePending || refreshBlocked}>{lifecyclePending ? "Waiting for exact review invalidation…" : refreshBlocked ? "Resolve exact local review before refreshing…" : loading ? "Loading eligible tasks…" : sessions.length > 0 ? "Refresh eligible tasks" : "Load eligible persisted tasks"}</button>
      {loading && <p role="status">Loading eligible persisted tasks…</p>}
      {error && <p role="alert" className="task-context-egress-workspace__error">{error}</p>}
      {lifecycleMessage && <p role="status" className="task-context-egress-workspace__lifecycle">{lifecycleMessage}</p>}
      {refreshBlocked && !lifecyclePending && <p role="status" className="task-context-egress-workspace__lifecycle">Finish or revoke the exact local review consent before refreshing tasks. A failed or unknown revocation keeps this task selected; refresh will make a new read-only session request only after the grant is resolved.</p>}
      {!loading && !error && sessions.length === 0 && <p role="status">No eligible running persisted task with active source-content scope is available. Start or recover a task through Scoped runtime first.</p>}

      {sessions.length > 0 && (
        <div className="task-context-egress-workspace__selectors">
          <label>Persisted task
            <select value={sessionID} disabled={Boolean(lifecycleMessage) || refreshBlocked} onChange={(event) => {
              dispatch({ type: "session-selected", sessionID: event.currentTarget.value });
            }}>
              <option value="">Select one task</option>
              {sessions.map((session) => <option key={session.id} value={session.id}>{session.agent_id} · {session.state} · {session.id}</option>)}
            </select>
          </label>
          <label>Effective date
            <input type="date" value={effectiveDate} disabled={Boolean(lifecycleMessage)} onChange={(event) => dispatch({ type: "effective-date-changed", effectiveDate: event.currentTarget.value })} />
          </label>
        </div>
      )}

      <fieldset className="task-context-egress-workspace__choices" disabled={!selectedSession || Boolean(lifecycleMessage)}>
        <legend>Exact source versions</legend>
        {sources.length === 0 ? <p>No source versions are available in this workspace.</p> : sources.map((source) => (
          <label key={source.id}><input type="checkbox" checked={sourceIDs.includes(source.id)} onChange={() => toggleSource(source)} /><span>{source.filename} · <code>{source.id}</code>{source.sha256 && <> · source SHA-256 <code>{source.sha256}</code></>}</span></label>
        ))}
      </fieldset>

      <fieldset className="task-context-egress-workspace__choices" disabled={!selectedSession || Boolean(lifecycleMessage)}>
        <legend>Owner accepted assertions</legend>
        {availableAssertions.length === 0 ? <p>No current owner-accepted assertions are available.</p> : availableAssertions.map((assertion) => {
          const checked = assertionSelections.some((item) => item.assertion_id === assertion.id && item.assertion_version === assertion.version);
          return <label key={`${assertion.id}:${assertion.version}`}><input type="checkbox" checked={checked} onChange={() => toggleAssertion(assertion)} /><span>{assertion.predicate}: {assertion.value} - v{assertion.version} - source <code>{assertion.source_id}</code> - assertion <code>{assertion.id}</code>{assertion.source_sha256 && <> - source SHA-256 <code>{assertion.source_sha256}</code></>}{assertion.assertion_sha256 && <> - assertion SHA-256 <code>{assertion.assertion_sha256}</code></>}</span></label>;
        })}
      </fieldset>

      {!model && <p className="task-context-egress-workspace__error" role="status">Choose an installed model in the Models workspace before preparing the packet. No model is selected here.</p>}
      {selectedSession && selectionProblem && <div role="alert" className="task-context-egress-workspace__error">
        <p>{selectionProblem}</p>
        <button type="button" onClick={() => dispatch({ type: "selection-cleared" })}>Clear selection and reselect</button>
      </div>}
      {selectedSession && model && !hasTaskContextSelection(sourceIDs, assertionSelections) && <p role="status">Select at least one source version or owner-accepted assertion passage to prepare a task packet.</p>}
      {selectedSession && (
        <TaskContextEgressPanel selection={resolvedSelection.selection} model={model} onRefreshBlockChange={onRefreshBlockChange} />
      )}
      <p className="task-context-egress-workspace__limit">One exact, separately confirmed local review is available after preview and one-use consent. Model qualification is still open; proposals are untrusted and remain only in the current response. They are not accepted, saved, or executable.</p>
    </section>
  );
}
