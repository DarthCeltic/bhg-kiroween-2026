export type RuntimeActionName = "start" | "advance" | "pause" | "resume" | "cancel" | "revoke";

export type RuntimeSessionSnapshot = {
  id: string;
  wake_id: string;
  event_id: string;
  agent_id: string;
  context_scope: string[];
  tool_scope: string[];
  grant: {
    id: string;
    context_scope: string[];
    tool_scope: string[];
  };
  [key: string]: unknown;
};

export type RuntimeActionOutcome = {
  session: RuntimeSessionSnapshot | null;
  error: string;
  stateConfirmed: boolean;
  readbackError?: string;
};

export type RuntimeOverviewSnapshot = {
  retention: string;
  recovery: string;
  sessions: RuntimeSessionSnapshot[];
};

export function postRuntimeActionWithReadback(
  session: RuntimeSessionSnapshot,
  action: RuntimeActionName,
  fetchImpl?: typeof fetch,
): Promise<RuntimeActionOutcome>;

export function readRuntimeSession(
  session: RuntimeSessionSnapshot,
  fetchImpl?: typeof fetch,
): Promise<RuntimeActionOutcome>;

export function reconcileRuntimeSessions(
  overview: RuntimeOverviewSnapshot,
  uncertainSessions: Map<string, RuntimeSessionSnapshot>,
  readback?: (session: RuntimeSessionSnapshot) => Promise<RuntimeActionOutcome>,
): Promise<{
  overview: RuntimeOverviewSnapshot;
  uncertainSessions: Map<string, RuntimeSessionSnapshot>;
}>;
