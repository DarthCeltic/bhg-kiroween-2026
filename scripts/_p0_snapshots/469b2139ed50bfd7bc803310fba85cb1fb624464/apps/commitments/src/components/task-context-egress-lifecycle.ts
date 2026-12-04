export const TASK_CONTEXT_EGRESS_RUNTIME_INVALIDATION_EVENT = "bhg:task-context-egress-runtime-invalidation";
export const TASK_CONTEXT_EGRESS_RUNTIME_INVALIDATION_RESULT_EVENT = "bhg:task-context-egress-runtime-invalidation-result";

export type TaskContextEgressRuntimeInvalidation = {
  task_id: string;
  session_grant_id: string;
  action: "cancel" | "revoke";
};

export type TaskContextEgressRuntimeInvalidationResult = {
  task_id: string;
  session_grant_id: string;
  status: "revoked" | "invalidated" | "unknown";
};

export function isTaskContextEgressRuntimeInvalidation(value: unknown): value is TaskContextEgressRuntimeInvalidation {
  if (!value || typeof value !== "object") return false;
  const candidate = value as Partial<TaskContextEgressRuntimeInvalidation>;
  return typeof candidate.task_id === "string" && candidate.task_id.length > 0 && candidate.task_id.length <= 256 &&
    typeof candidate.session_grant_id === "string" && candidate.session_grant_id.length > 0 && candidate.session_grant_id.length <= 256 &&
    (candidate.action === "cancel" || candidate.action === "revoke");
}

export function publishTaskContextEgressRuntimeInvalidation(
  detail: TaskContextEgressRuntimeInvalidation,
  target: EventTarget | undefined = typeof window === "undefined" ? undefined : window,
): boolean {
  if (!isTaskContextEgressRuntimeInvalidation(detail) || !target) return false;
  let event: Event;
  if (typeof CustomEvent === "function") {
    event = new CustomEvent(TASK_CONTEXT_EGRESS_RUNTIME_INVALIDATION_EVENT, { detail });
  } else {
    event = new Event(TASK_CONTEXT_EGRESS_RUNTIME_INVALIDATION_EVENT);
    Object.defineProperty(event, "detail", { value: detail });
  }
  return target.dispatchEvent(event);
}

export function publishTaskContextEgressRuntimeInvalidationResult(
  detail: TaskContextEgressRuntimeInvalidationResult,
  target: EventTarget | undefined = typeof window === "undefined" ? undefined : window,
): boolean {
  if (!detail.task_id || !detail.session_grant_id || !["revoked", "invalidated", "unknown"].includes(detail.status) || !target) return false;
  let event: Event;
  if (typeof CustomEvent === "function") {
    event = new CustomEvent(TASK_CONTEXT_EGRESS_RUNTIME_INVALIDATION_RESULT_EVENT, { detail });
  } else {
    event = new Event(TASK_CONTEXT_EGRESS_RUNTIME_INVALIDATION_RESULT_EVENT);
    Object.defineProperty(event, "detail", { value: detail });
  }
  return target.dispatchEvent(event);
}

export class TaskContextEgressLifecycleGuard {
  private invalidated = false;

  constructor(readonly taskID: string, readonly sessionGrantID: string) {}

  matches(detail: unknown): detail is TaskContextEgressRuntimeInvalidation {
    return isTaskContextEgressRuntimeInvalidation(detail) && detail.task_id === this.taskID && detail.session_grant_id === this.sessionGrantID;
  }

  invalidate(detail: unknown): detail is TaskContextEgressRuntimeInvalidation {
    if (this.invalidated || !this.matches(detail)) return false;
    this.invalidated = true;
    return true;
  }

  allowsNewOperation(): boolean {
    return !this.invalidated;
  }

  isInvalidated(): boolean {
    return this.invalidated;
  }

  mayAcceptResponse(operationID: number, currentOperationID: number, operationKey: string, currentKey: string): boolean {
    return !this.invalidated && operationID === currentOperationID && operationKey === currentKey;
  }
}
