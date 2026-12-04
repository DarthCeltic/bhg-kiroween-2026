import type { LifePulseCalendarEvent } from "./life-pulse-calendar";

export type GoogleCalendarAccount = {
  connected: boolean;
  scope?: string;
  permission?: "connected" | "reconsent_required";
  connected_at?: string;
  selected_calendar_handle?: string;
  selected_calendar_summary?: string;
};

export type GoogleCalendarOption = { handle: string; summary: string; primary: boolean; read_only: boolean };
export type GoogleCalendarFlow = { flow_id: string; scope: string; expires_at: string };
export type GoogleCalendarEventPage = {
  events: LifePulseCalendarEvent[];
  moreAvailable: boolean;
  calendar: { handle: string; summary: string };
  timeMin: string;
  timeMax: string;
  fetchedAt: string;
};
export type GoogleCalendarDisconnect = { disconnected: boolean; provider_revoked: boolean; revoke_follow_up?: string };
export type GoogleCalendarReadinessStep = { id: string; state: string; detail: string };
export type GoogleCalendarReadiness = {
  state: "blocked" | "ready_for_owner_consent";
  ready_to_connect: boolean;
  first_blocker?: "protected_storage_qualification" | "desktop_oauth_client";
  steps: GoogleCalendarReadinessStep[];
};

function isObject(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function hasOnlyKeys(value: Record<string, unknown>, keys: readonly string[]): boolean {
  return Object.keys(value).every((key) => keys.includes(key));
}

function isISODate(value: unknown): value is string {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}$/u.test(value)
    && Number.isFinite(Date.parse(`${value}T00:00:00Z`))
    && new Date(`${value}T00:00:00Z`).toISOString().slice(0, 10) === value;
}

function isOptionalTime(value: unknown): value is string {
  return typeof value === "string" && (value === "" || /^([01]\d|2[0-3]):[0-5]\d$/u.test(value));
}

function isDigest(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/u.test(value);
}

export function parseGoogleCalendarEventPage(value: unknown): GoogleCalendarEventPage {
  if (!isObject(value) || !hasOnlyKeys(value, ["events", "calendar", "time_min", "time_max", "fetched_at", "more_available"])
    || !Array.isArray(value.events) || value.events.length > 400 || typeof value.more_available !== "boolean"
    || typeof value.time_min !== "string" || !Number.isFinite(Date.parse(value.time_min))
    || typeof value.time_max !== "string" || !Number.isFinite(Date.parse(value.time_max))
    || typeof value.fetched_at !== "string" || !Number.isFinite(Date.parse(value.fetched_at))
    || !isObject(value.calendar) || !hasOnlyKeys(value.calendar, ["handle", "summary"])
    || !isDigest(value.calendar.handle) || typeof value.calendar.summary !== "string" || !value.calendar.summary.trim() || value.calendar.summary.length > 1024) {
    throw new Error("BHG rejected a Google Calendar page outside the bounded read-only contract.");
  }
  const seenIDs = new Set<string>();
  const events = value.events.map((candidate): LifePulseCalendarEvent => {
    if (!isObject(candidate) || !hasOnlyKeys(candidate, [
      "id", "title", "location", "startsAt", "endsAt", "sourceDigest", "uidFingerprint", "sequence", "status", "recurring", "transparent",
      "startDate", "startTime", "timeZone", "durationMinutes", "eligibleForPlan", "planEligibilityReason",
    ]) || !isDigest(candidate.id) || seenIDs.has(candidate.id) || !isDigest(candidate.sourceDigest)
      || candidate.uidFingerprint !== candidate.id || typeof candidate.title !== "string" || candidate.title.length > 200
      || typeof candidate.location !== "string" || candidate.location.length > 200
      || typeof candidate.startsAt !== "string" || candidate.startsAt.length > 100 || typeof candidate.endsAt !== "string" || candidate.endsAt.length > 100
      || candidate.sequence !== null && (!Number.isSafeInteger(candidate.sequence) || Number(candidate.sequence) < 0 || Number(candidate.sequence) > 999_999_999)
      || !["confirmed", "tentative", "cancelled", "unknown"].includes(String(candidate.status)) || typeof candidate.recurring !== "boolean"
      || typeof candidate.transparent !== "boolean" || typeof candidate.startDate !== "string" || (candidate.startDate !== "" && !isISODate(candidate.startDate))
      || !isOptionalTime(candidate.startTime) || typeof candidate.timeZone !== "string" || candidate.timeZone.length > 100
      || candidate.durationMinutes !== null && (!Number.isSafeInteger(candidate.durationMinutes) || Number(candidate.durationMinutes) < 1 || Number(candidate.durationMinutes) > 1440)
      || typeof candidate.eligibleForPlan !== "boolean" || typeof candidate.planEligibilityReason !== "string" || candidate.planEligibilityReason.length > 300) {
      throw new Error("BHG rejected a Google Calendar event with invalid or private metadata.");
    }
    seenIDs.add(candidate.id);
    return {
      id: candidate.id,
      title: candidate.title,
      location: candidate.location,
      startsAt: candidate.startsAt,
      endsAt: candidate.endsAt,
      sourceDigest: candidate.sourceDigest,
      uidFingerprint: candidate.uidFingerprint,
      sequence: candidate.sequence as number | null,
      status: candidate.status as LifePulseCalendarEvent["status"],
      recurring: candidate.recurring,
      transparent: candidate.transparent,
      sourceProvider: "google_calendar",
      startDate: candidate.startDate,
      startTime: candidate.startTime,
      timeZone: candidate.timeZone,
      durationMinutes: candidate.durationMinutes as number | null,
      eligibleForPlan: candidate.eligibleForPlan,
      planEligibilityReason: candidate.planEligibilityReason,
    };
  });
  return {
    events,
    moreAvailable: value.more_available,
    calendar: value.calendar as GoogleCalendarEventPage["calendar"],
    timeMin: value.time_min,
    timeMax: value.time_max,
    fetchedAt: value.fetched_at,
  };
}

export function mergeGoogleCalendarEvents(current: readonly LifePulseCalendarEvent[], incoming: readonly LifePulseCalendarEvent[]): LifePulseCalendarEvent[] {
  const merged = new Map(current.filter((event) => event.sourceProvider === "google_calendar").map((event) => [event.id, event]));
  for (const event of incoming) {
    if (event.sourceProvider === "google_calendar") merged.set(event.id, event);
  }
  if (merged.size > 400) throw new Error("More than 400 Google Calendar events are retained in this page. Clear the loaded events before reading another window.");
  return [...merged.values()];
}

export function applyGoogleCalendarPage(current: readonly LifePulseCalendarEvent[], page: GoogleCalendarEventPage): { events: LifePulseCalendarEvent[]; complete: boolean } {
  if (page.moreAvailable) return { events: [...current], complete: false };
  return { events: mergeGoogleCalendarEvents(current, page.events), complete: true };
}

export async function requestGoogleCalendar<T>(path: string, method: "GET" | "POST" | "PUT" | "DELETE" = "GET", payload?: unknown, signal?: AbortSignal): Promise<T> {
  const headers = new Headers({ "X-BHG-Owner-Started": "true" });
  if (payload !== undefined) headers.set("Content-Type", "application/json");
  const response = await fetch(path, {
    method,
    headers,
    ...(payload !== undefined ? { body: JSON.stringify(payload) } : {}),
    cache: "no-store",
    credentials: "same-origin",
    ...(signal ? { signal } : {}),
  });
  if (!response.ok) {
    let message = `Google Calendar returned ${response.status}.`;
    try {
      const body = await response.json() as { error?: string };
      if (typeof body.error === "string" && body.error) message = body.error;
    } catch {
      // Keep the bounded status message when the core response is not JSON.
    }
    throw new Error(message);
  }
  if (response.status === 204) return undefined as T;
  return await response.json() as T;
}

export async function loadGoogleCalendarAccount(): Promise<GoogleCalendarAccount> {
  const value = await requestGoogleCalendar<unknown>("/api/v1/google-calendar/account");
  if (!isObject(value) || !hasOnlyKeys(value, ["connected", "account"]) || typeof value.connected !== "boolean") {
    throw new Error("BHG returned an invalid Google Calendar account status.");
  }
  if (!value.connected) return { connected: false };
  const account = value.account;
  if (!isObject(account) || !hasOnlyKeys(account, ["connected", "scope", "permission", "connected_at", "selected_calendar_handle", "selected_calendar_summary"])
    || account.connected !== true || typeof account.scope !== "string" || account.scope.length > 512
    || !["connected", "reconsent_required"].includes(String(account.permission)) || typeof account.connected_at !== "string" || !Number.isFinite(Date.parse(account.connected_at))
    || account.selected_calendar_handle !== undefined && !isDigest(account.selected_calendar_handle)
    || account.selected_calendar_summary !== undefined && (typeof account.selected_calendar_summary !== "string" || account.selected_calendar_summary.length > 1024)) {
    throw new Error("BHG returned an invalid Google Calendar account status.");
  }
  return account as unknown as GoogleCalendarAccount;
}

export async function loadGoogleCalendarReadiness(): Promise<GoogleCalendarReadiness> {
  // Readiness is public BHG setup metadata. Unlike the account, consent, and
  // provider-data routes, it does not represent an owner-started operation.
  const response = await fetch("/api/v1/google-calendar/readiness", {
    method: "GET",
    cache: "no-store",
    credentials: "same-origin",
  });
  if (!response.ok) throw new Error(`Google Calendar setup status returned ${response.status}.`);
  const value = await response.json() as unknown;
  if (!isObject(value) || !hasOnlyKeys(value, ["state", "ready_to_connect", "first_blocker", "steps"])
    || !["blocked", "ready_for_owner_consent"].includes(String(value.state))
    || typeof value.ready_to_connect !== "boolean"
    || value.first_blocker !== undefined && !["protected_storage_qualification", "desktop_oauth_client"].includes(String(value.first_blocker))
    || !Array.isArray(value.steps) || value.steps.length !== 3) {
    throw new Error("BHG returned an invalid Google Calendar readiness response.");
  }
  const expectedIDs = ["protected_storage", "desktop_oauth_client", "owner_consent"];
  const steps = value.steps.map((candidate, index) => {
    if (!isObject(candidate) || !hasOnlyKeys(candidate, ["id", "state", "detail"])
      || candidate.id !== expectedIDs[index] || typeof candidate.state !== "string"
      || !["blocked", "not_started", "qualified", "configured", "required"].includes(candidate.state)
      || typeof candidate.detail !== "string" || candidate.detail.length > 512) {
      throw new Error("BHG returned invalid Google Calendar setup guidance.");
    }
    return { id: candidate.id, state: candidate.state, detail: candidate.detail };
  });
  const ready = value.state === "ready_for_owner_consent";
  if (value.ready_to_connect !== ready || ready && value.first_blocker !== undefined
    || !ready && value.first_blocker === undefined) {
    throw new Error("BHG returned inconsistent Google Calendar readiness state.");
  }
  return {
    state: value.state as GoogleCalendarReadiness["state"],
    ready_to_connect: value.ready_to_connect,
    ...(value.first_blocker ? { first_blocker: value.first_blocker as GoogleCalendarReadiness["first_blocker"] } : {}),
    steps,
  };
}

export async function loadGoogleCalendarOptions(): Promise<GoogleCalendarOption[]> {
  const value = await requestGoogleCalendar<unknown>("/api/v1/google-calendar/calendars");
  if (!isObject(value) || !hasOnlyKeys(value, ["calendars"]) || !Array.isArray(value.calendars) || value.calendars.length > 100) {
    throw new Error("BHG returned an invalid Google Calendar list.");
  }
  const seen = new Set<string>();
  return value.calendars.map((candidate) => {
    if (!isObject(candidate) || !hasOnlyKeys(candidate, ["handle", "summary", "primary", "read_only"])
      || !isDigest(candidate.handle) || seen.has(candidate.handle) || typeof candidate.summary !== "string" || !candidate.summary.trim()
      || candidate.summary.length > 1024 || typeof candidate.primary !== "boolean" || candidate.read_only !== true) {
      throw new Error("BHG returned an invalid Google Calendar choice.");
    }
    seen.add(candidate.handle);
    return candidate as unknown as GoogleCalendarOption;
  });
}

export async function loadGoogleCalendarEvents(timeMin: string, timeMax: string): Promise<GoogleCalendarEventPage> {
  if (!Number.isFinite(Date.parse(timeMin)) || !Number.isFinite(Date.parse(timeMax)) || Date.parse(timeMax) <= Date.parse(timeMin)
    || Date.parse(timeMax) - Date.parse(timeMin) > 31 * 24 * 60 * 60 * 1000) {
    throw new Error("Choose a valid Google Calendar window of at most 31 days.");
  }
  const query = new URLSearchParams({ time_min: timeMin, time_max: timeMax });
  return parseGoogleCalendarEventPage(await requestGoogleCalendar<unknown>(`/api/v1/google-calendar/events?${query}`));
}
