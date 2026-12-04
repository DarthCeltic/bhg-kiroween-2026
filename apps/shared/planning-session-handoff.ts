export type PlanningSessionHouseholdTask = {
  id: string;
  title: string;
  date: string;
  done: boolean;
};

export type PlanningSessionCalendarEvent = {
  id: string;
  title: string;
  location: string;
  starts_at: string;
  ends_at: string;
  source_digest: string;
  uid_fingerprint: string;
  sequence: number | null;
  status: "confirmed" | "tentative" | "cancelled" | "unknown";
  recurring: boolean;
  transparent: boolean;
  source_provider?: "google_calendar";
  start_date: string;
  start_time: string;
  time_zone: string;
  duration_minutes: number | null;
  eligible_for_plan: boolean;
  plan_eligibility_reason: string;
};

export type PlanningSessionCalendarItem = {
  id: string;
  uid_fingerprint: string;
  source_digest: string;
  sequence: number;
  title: string;
  location: string;
  date: string;
  time: string;
  time_zone: string;
  scheduled_date?: string;
  scheduled_time?: string;
  duration_minutes?: number | null;
  estimated_duration_minutes?: number | null;
  previous_plan_date?: string;
  previous_plan_time?: string;
  source_status: "current" | "withdrawn";
  withdrawal_reason: string;
  date_only?: true;
  source_provider?: "google_calendar";
};

export type PlanningSessionHandoff = {
  confirmed_nonsensitive: true;
  work_date: string;
  household_tasks: PlanningSessionHouseholdTask[];
  calendar_events: PlanningSessionCalendarEvent[];
  calendar_items: PlanningSessionCalendarItem[];
};

export type PlanningSessionHandoffReceipt = { handoff_id: string; expires_at: string };

export async function createPlanningSessionHandoff(payload: PlanningSessionHandoff): Promise<PlanningSessionHandoffReceipt> {
  return await post<PlanningSessionHandoffReceipt>("/api/v1/planning-handoffs/session", payload);
}

export async function consumePlanningSessionHandoff(handoffID: string): Promise<PlanningSessionHandoff> {
  if (!/^[a-f0-9]{64}$/u.test(handoffID)) throw new Error("This temporary plan link is invalid.");
  const result = await post<{ handoff: PlanningSessionHandoff }>("/api/v1/planning-handoffs/session/consume", { handoff_id: handoffID });
  return result.handoff;
}

async function post<T>(path: string, payload: unknown): Promise<T> {
  const response = await fetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-BHG-Owner-Started": "true" },
    body: JSON.stringify(payload),
    cache: "no-store",
  });
  if (!response.ok) {
    let message = `The temporary plan handoff failed (${response.status}).`;
    try {
      const body = await response.json() as { error?: string };
      if (typeof body.error === "string" && body.error) message = body.error;
    } catch {
      // Keep the bounded status-based message when the core response is not JSON.
    }
    throw new Error(message);
  }
  return await response.json() as T;
}
