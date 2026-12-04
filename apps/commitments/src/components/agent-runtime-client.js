const runtimeAPIPath = "/api/v1/agent-runtime";

async function readJSON(response) {
  const body = await response.json().catch(() => ({}));
  if (!response.ok) {
    const message = body && typeof body === "object" && typeof body.error === "string"
      ? body.error.slice(0, 512)
      : `BHG returned HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body;
}

async function requestRuntimeJSON(path, init, fetchImpl) {
  const response = await fetchImpl(path, {
    credentials: "same-origin",
    ...init,
    headers: {
      ...(init?.body ? { "Content-Type": "application/json" } : {}),
      ...init?.headers,
    },
  });
  return readJSON(response);
}

function sameList(left, right) {
  return Array.isArray(left) && Array.isArray(right) && left.length === right.length &&
    left.every((value, index) => value === right[index]);
}

function matchesSessionBinding(candidate, expected) {
  return candidate && typeof candidate === "object" &&
    candidate.id === expected.id && candidate.wake_id === expected.wake_id &&
    candidate.event_id === expected.event_id && candidate.agent_id === expected.agent_id &&
    ["queued", "running", "paused", "completed", "failed", "cancelled"].includes(candidate.state) &&
    Number.isInteger(candidate.step) && candidate.step >= 0 && candidate.step <= 2 &&
    candidate.grant?.id === expected.grant.id &&
    ["active", "revoked"].includes(candidate.grant?.state) &&
    sameList(candidate.context_scope, expected.context_scope) &&
    sameList(candidate.tool_scope, expected.tool_scope) &&
    sameList(candidate.grant?.context_scope, expected.grant.context_scope) &&
    sameList(candidate.grant?.tool_scope, expected.grant.tool_scope);
}

function errorText(cause, fallback) {
  const text = cause instanceof Error ? cause.message : fallback;
  return text.slice(0, 512);
}

/**
 * Performs one session action. If its response is uncertain or rejected, it
 * reads that exact session once; it never repeats the action request.
 */
export async function postRuntimeActionWithReadback(session, action, fetchImpl = globalThis.fetch) {
  const base = `${runtimeAPIPath}/sessions/${encodeURIComponent(session.id)}`;
  const body = action === "cancel" ? undefined : JSON.stringify({ grant_id: session.grant.id });
  const init = { method: "POST", ...(body ? { body } : {}) };
  try {
    const updated = await requestRuntimeJSON(`${base}/${action}`, init, fetchImpl);
    if (!matchesSessionBinding(updated, session)) {
      throw new Error("BHG returned a session response that did not match the exact wake, grant, and scope.");
    }
    return { session: updated, error: "", stateConfirmed: true };
  } catch (cause) {
    const actionError = errorText(cause, "The session action response was unavailable.");
    try {
      const current = await requestRuntimeJSON(base, { method: "GET" }, fetchImpl);
      if (!matchesSessionBinding(current, session)) {
        throw new Error("The session readback did not match the exact wake, grant, and scope.");
      }
      return { session: current, error: actionError, stateConfirmed: true };
    } catch (readbackCause) {
      return {
        session: null,
        error: actionError,
        readbackError: errorText(readbackCause, "The exact session status could not be read back."),
        stateConfirmed: false,
      };
    }
  }
}

/** Reads one exact session binding without performing or replaying an action. */
export async function readRuntimeSession(session, fetchImpl = globalThis.fetch) {
  const base = `${runtimeAPIPath}/sessions/${encodeURIComponent(session.id)}`;
  try {
    const current = await requestRuntimeJSON(base, { method: "GET" }, fetchImpl);
    if (!matchesSessionBinding(current, session)) {
      throw new Error("The session readback did not match the exact wake, grant, and scope.");
    }
    return { session: current, error: "", stateConfirmed: true };
  } catch (cause) {
    return {
      session: null,
      error: errorText(cause, "The exact session status could not be read back."),
      stateConfirmed: false,
    };
  }
}

/** Reconciles unknown sessions only through their own exact read endpoint. */
export async function reconcileRuntimeSessions(overview, uncertainSessions, readback = readRuntimeSession) {
  const sessions = new Map(overview.sessions.map((session) => [session.id, session]));
  const unresolved = new Map();
  for (const [sessionID, expected] of uncertainSessions) {
    const outcome = await readback(expected);
    if (outcome.stateConfirmed && outcome.session) {
      sessions.set(sessionID, outcome.session);
    } else {
      unresolved.set(sessionID, expected);
    }
  }
  return {
    overview: { ...overview, sessions: [...sessions.values()] },
    uncertainSessions: unresolved,
  };
}
