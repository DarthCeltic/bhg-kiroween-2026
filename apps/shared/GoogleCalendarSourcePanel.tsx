import { useEffect, useRef, useState } from "react";
import type { LifePulseCalendarEvent } from "./life-pulse-calendar";
import {
  loadGoogleCalendarAccount,
  loadGoogleCalendarEvents,
  loadGoogleCalendarOptions,
  loadGoogleCalendarReadiness,
  applyGoogleCalendarPage,
  requestGoogleCalendar,
  type GoogleCalendarAccount,
  type GoogleCalendarDisconnect,
  type GoogleCalendarFlow,
  type GoogleCalendarOption,
  type GoogleCalendarReadiness,
} from "./google-calendar";

type GoogleCalendarSourcePanelProps = {
  focusOnMount?: boolean;
  onEventsChange: (events: LifePulseCalendarEvent[]) => void;
  onCoverageChange?: (coverage: GoogleCalendarCoverage) => void;
  onProviderDisconnected?: () => void;
  onSelectEvent?: (eventID: string, domain: string | null) => void;
  selectedEvents?: Readonly<Record<string, string>>;
  contextDomains: readonly { id: string; label: string }[];
};

export type GoogleCalendarCoverage =
  | { state: "checking" }
  | { state: "unavailable" }
  | { state: "blocked"; blocker: "protected_storage_qualification" | "desktop_oauth_client" }
  | { state: "setup_ready" }
  | { state: "not_connected" }
  | { state: "connected" }
  | { state: "reconsent_required" };

function accountCoverage(account: GoogleCalendarAccount): GoogleCalendarCoverage {
  if (!account.connected) return { state: "not_connected" };
  if (account.permission === "reconsent_required") return { state: "reconsent_required" };
  return { state: "connected" };
}

function localDateTimeValue(date: Date): string {
  return new Date(date.getTime() - date.getTimezoneOffset() * 60_000).toISOString().slice(0, 16);
}

function defaultWindow(): { start: string; end: string } {
  const start = new Date();
  start.setSeconds(0, 0);
  const end = new Date(start);
  end.setDate(end.getDate() + 14);
  return { start: localDateTimeValue(start), end: localDateTimeValue(end) };
}

function isoWindowValue(value: string): string {
  const date = new Date(value);
  if (!Number.isFinite(date.valueOf())) throw new Error("Choose a valid local start and end time.");
  return date.toISOString();
}

export function GoogleCalendarSourcePanel({ focusOnMount = false, onEventsChange, onCoverageChange, onProviderDisconnected, onSelectEvent, selectedEvents = {}, contextDomains }: GoogleCalendarSourcePanelProps) {
  const [readiness, setReadiness] = useState<GoogleCalendarReadiness | null>(null);
  const [account, setAccount] = useState<GoogleCalendarAccount | null>(null);
  const [options, setOptions] = useState<GoogleCalendarOption[]>([]);
  const [events, setEvents] = useState<LifePulseCalendarEvent[]>([]);
  const [selection, setSelection] = useState("");
  const [windowValues] = useState(defaultWindow);
  const [startValue, setStartValue] = useState(windowValues.start);
  const [endValue, setEndValue] = useState(windowValues.end);
  const [busy, setBusy] = useState(false);
  const [waitingFlow, setWaitingFlow] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const connectAbort = useRef<AbortController | null>(null);
  const sectionRef = useRef<HTMLElement>(null);
  const mounted = useRef(true);

  useEffect(() => {
    if (!focusOnMount) return;
    const section = sectionRef.current;
    if (!section) return;
    section.focus({ preventScroll: true });
    section.scrollIntoView?.({ block: "start" });
  }, [focusOnMount]);

  useEffect(() => {
    mounted.current = true;
    onCoverageChange?.({ state: "checking" });
    void loadGoogleCalendarReadiness().then(async (status) => {
      if (!mounted.current) return;
      setReadiness(status);
      onCoverageChange?.(status.ready_to_connect
        ? { state: "setup_ready" }
        : { state: "blocked", blocker: status.first_blocker ?? "protected_storage_qualification" });
      if (!status.ready_to_connect) return;
      const loaded = await loadGoogleCalendarAccount();
      if (mounted.current) {
        setAccount(loaded);
        onCoverageChange?.(accountCoverage(loaded));
      }
    }).catch((cause: unknown) => {
      if (mounted.current) {
        onCoverageChange?.({ state: "unavailable" });
        setError(cause instanceof Error ? cause.message : "Google Calendar account status is unavailable.");
      }
    });
    return () => {
      mounted.current = false;
      connectAbort.current?.abort();
    };
  }, [onCoverageChange]);

  async function connect() {
    if (!readiness?.ready_to_connect) return;
    setBusy(true);
    setError("");
    setNotice("");
    let pendingFlowID = "";
    try {
      const flow = await requestGoogleCalendar<GoogleCalendarFlow>("/api/v1/google-calendar/connect", "POST", {});
      if (!flow || typeof flow.flow_id !== "string" || !flow.flow_id || typeof flow.expires_at !== "string") throw new Error("BHG returned an invalid Google Calendar consent flow.");
      pendingFlowID = flow.flow_id;
      setWaitingFlow(flow.flow_id);
      try {
        const handoff = await requestGoogleCalendar<{ opened?: boolean; already_opened?: boolean; handoff_pending?: boolean }>("/api/v1/_broker/google/system-browser", "POST", {
          provider: "google_calendar",
          flow_id: flow.flow_id,
        });
        if (!handoff || (handoff.opened !== true && handoff.already_opened !== true && handoff.handoff_pending !== true)) {
          throw new Error("BHG could not confirm the exact Google Calendar browser handoff.");
        }
      } catch (cause) {
        try {
          await requestGoogleCalendar(`/api/v1/google-calendar/connect/${encodeURIComponent(flow.flow_id)}/cancel`, "POST", {});
        } catch {
          // The next owner read must reconcile this exact flow before retry.
        }
        throw cause;
      }
      const controller = new AbortController();
      connectAbort.current = controller;
      await requestGoogleCalendar(`/api/v1/google-calendar/connect/${encodeURIComponent(flow.flow_id)}`, "GET", undefined, controller.signal);
      const loaded = await loadGoogleCalendarAccount();
      setAccount(loaded);
      onCoverageChange?.(accountCoverage(loaded));
      setNotice("Google Calendar is connected with read-only access. Load calendars when you are ready to choose one.");
    } catch (cause) {
      if (!(cause instanceof DOMException && cause.name === "AbortError")) setError(cause instanceof Error ? cause.message : "Google Calendar could not connect.");
      if (pendingFlowID && !connectAbort.current) setWaitingFlow("");
    } finally {
      connectAbort.current = null;
      setWaitingFlow("");
      setBusy(false);
    }
  }

  async function cancelConnect() {
    const flowID = waitingFlow;
    if (!flowID) return;
    try {
      await requestGoogleCalendar(`/api/v1/google-calendar/connect/${encodeURIComponent(flowID)}/cancel`, "POST", {});
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The Google Calendar consent flow could not be cancelled.");
    } finally {
      connectAbort.current?.abort();
      setWaitingFlow("");
      setBusy(false);
    }
  }

  async function refreshConnectionStatus() {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const status = await loadGoogleCalendarReadiness();
      setReadiness(status);
      onCoverageChange?.(status.ready_to_connect
        ? { state: "setup_ready" }
        : { state: "blocked", blocker: status.first_blocker ?? "protected_storage_qualification" });
      if (!status.ready_to_connect) {
        setAccount(null);
        setNotice("Google Calendar connection status is unavailable until protected storage and OAuth setup are ready.");
        return;
      }
      const loaded = await loadGoogleCalendarAccount();
      setAccount(loaded);
      onCoverageChange?.(accountCoverage(loaded));
      setNotice(loaded.connected
        ? loaded.permission === "reconsent_required"
          ? "BHG connection status refreshed: a saved read-only connection is present, but Google requires fresh owner consent before another read."
          : "BHG connection status refreshed. This checks BHG's saved connection record; it does not contact Google."
        : "BHG connection status refreshed: no Google Calendar token is saved for this owner.");
    } catch (cause) {
      onCoverageChange?.({ state: "unavailable" });
      setError(cause instanceof Error ? cause.message : "Google Calendar connection status is unavailable.");
    } finally {
      setBusy(false);
    }
  }

  async function loadCalendars() {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const loaded = await loadGoogleCalendarOptions();
      setOptions(loaded);
      if (loaded.length === 0) setNotice("Google did not return any calendars for this account.");
      else setNotice("Choose one calendar. BHG reads only that calendar after you request a refresh.");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The Google Calendar list is unavailable.");
    } finally {
      setBusy(false);
    }
  }

  async function chooseCalendar() {
    if (!selection) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const result = await requestGoogleCalendar<{ handle: string; summary: string }>("/api/v1/google-calendar/calendar", "PUT", { handle: selection });
      if (!result || result.handle !== selection || typeof result.summary !== "string") throw new Error("BHG returned an invalid calendar selection.");
      setAccount((current) => current ? { ...current, selected_calendar_handle: result.handle, selected_calendar_summary: result.summary } : current);
      setNotice(`Selected ${result.summary}. Refresh events when ready.`);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The Google Calendar could not be selected.");
    } finally {
      setBusy(false);
    }
  }

  async function refreshEvents() {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const timeMin = isoWindowValue(startValue);
      const timeMax = isoWindowValue(endValue);
      const page = await loadGoogleCalendarEvents(timeMin, timeMax);
      const applied = applyGoogleCalendarPage(events, page);
      if (!applied.complete) {
        setNotice(`Google returned more than 400 events for ${page.calendar.summary}. The result is incomplete, so the previous events and plan references were kept.`);
        return;
      }
      const merged = applied.events;
      setEvents(merged);
      onEventsChange(merged);
      setNotice(`${page.events.length} events read from ${page.calendar.summary}. Calendar descriptions, guests, and private fields were not loaded.`);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Google Calendar events are unavailable. Previous events and plan references were kept.");
    } finally {
      setBusy(false);
    }
  }

  async function disconnect() {
    if (!window.confirm("Disconnect Google Calendar from BHG? BHG will remove the protected token and ask Google to revoke it.")) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const result = await requestGoogleCalendar<GoogleCalendarDisconnect>("/api/v1/google-calendar/account", "DELETE");
      if (!result || result.disconnected !== true) throw new Error("BHG could not confirm that Google Calendar was disconnected.");
      setAccount({ connected: false });
      onCoverageChange?.({ state: "not_connected" });
      setOptions([]);
      setSelection("");
      setEvents([]);
      onEventsChange([]);
      onProviderDisconnected?.();
      setNotice(result.provider_revoked ? "Google Calendar was disconnected and Google confirmed token revocation." : result.revoke_follow_up || "BHG removed its token. Review BHG under your Google Account security connections.");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Google Calendar could not be disconnected.");
    } finally {
      setBusy(false);
    }
  }

  return <section ref={sectionRef} className="life-pulse-saved-context" aria-label="Google Calendar connection" tabIndex={-1}>
    <div className="life-pulse-saved-context-heading">
      <strong>Google Calendar</strong>
      <span>{account?.connected
        ? account.permission === "reconsent_required"
          ? `Renew consent · ${account.selected_calendar_summary || "no calendar selected"}`
          : `BHG read-only connection · ${account.selected_calendar_summary || "no calendar selected"}`
        : readiness?.ready_to_connect ? "Not connected in BHG" : readiness ? "Connection status gated" : "Checking BHG connection status"}</span>
    </div>
    <p className="life-pulse-calendar-note">BHG requests only calendar-list and event read-only access. It reads no event descriptions, guests, organizers, or attachments. Provider reads happen only when you ask. Event details stay in this page and are never sent in news or interest searches.</p>
    <p className="life-pulse-calendar-note">Refreshing checks BHG's owner-bound connection record and setup readiness; it does not contact Google. Disconnect removes the saved BHG token and asks Google to revoke it. If Google cannot confirm revocation, follow the Google Account security step shown after disconnect.</p>
    <button type="button" className="life-pulse-button secondary" disabled={busy} onClick={() => void refreshConnectionStatus()}>Refresh connection status</button>
    {readiness === null && !error && <p className="life-pulse-protected-context-status" role="status">Checking Google Calendar setup readiness…</p>}
    {readiness && !readiness.ready_to_connect && <div className="life-pulse-calendar-note" role="status" aria-label="Google Calendar setup requirements">
      <strong>Google Calendar setup is blocked at: {readiness.first_blocker === "protected_storage_qualification" ? "protected owner storage" : "approved Desktop OAuth client"}.</strong>
      <ol>{readiness.steps.map((step) => <li key={step.id}><strong>{step.id.replaceAll("_", " ")} · {step.state}</strong> — {step.detail}</li>)}</ol>
    </div>}
    {account?.permission === "reconsent_required" && <p className="life-pulse-calendar-note" role="status">Google has reported that this saved authorization needs fresh owner consent. Disconnect it, then connect again to review a new Google consent screen. Calendar reads are paused until then.</p>}
    {readiness?.ready_to_connect && account === null && !error && <p className="life-pulse-protected-context-status" role="status">Checking the current owner’s Google Calendar connection…</p>}
    {readiness?.ready_to_connect && account && !account.connected && <button type="button" className="life-pulse-button secondary" disabled={busy} onClick={() => void connect()}>{waitingFlow ? "Waiting for Google consent…" : "Connect Google Calendar"}</button>}
    {waitingFlow && <button type="button" className="life-pulse-button secondary" disabled={!busy} onClick={() => void cancelConnect()}>Cancel connection</button>}
    {account?.connected && <>
      <div className="life-pulse-calendar-import-actions">
        <button type="button" className="life-pulse-button secondary" disabled={busy || account.permission === "reconsent_required"} onClick={() => void loadCalendars()}>Load calendars</button>
        <button type="button" className="life-pulse-button secondary" disabled={busy} onClick={() => void disconnect()}>Disconnect</button>
      </div>
      {options.length > 0 && <div className="life-pulse-calendar-import-actions">
        <label><span>Calendar</span><select aria-label="Google Calendar choice" value={selection} disabled={busy} onChange={(event) => setSelection(event.currentTarget.value)}>
          <option value="">Choose a calendar</option>{options.map((option) => <option key={option.handle} value={option.handle}>{option.summary}{option.primary ? " · primary" : ""}</option>)}
        </select></label>
        <button type="button" className="life-pulse-button secondary" disabled={busy || !selection || account.permission === "reconsent_required"} onClick={() => void chooseCalendar()}>Use this calendar</button>
      </div>}
      {account.selected_calendar_handle && <>
        <div className="life-pulse-calendar-import-actions">
          <label><span>From</span><input type="datetime-local" value={startValue} disabled={busy} onChange={(event) => setStartValue(event.currentTarget.value)} /></label>
          <label><span>Through</span><input type="datetime-local" value={endValue} disabled={busy} onChange={(event) => setEndValue(event.currentTarget.value)} /></label>
          <button type="button" className="life-pulse-button primary" disabled={busy || account.permission === "reconsent_required"} onClick={() => void refreshEvents()}>{busy ? "Working…" : "Refresh events"}</button>
        </div>
        <p className="life-pulse-calendar-note">{events.length} provider events currently in this page. Failed or incomplete reads keep these events unchanged. Missing events are not treated as cancellations; only an explicit canceled event updates its own citation.</p>
      </>}
    </>}
    {busy && <p className="life-pulse-protected-context-status" role="status">Waiting for the requested Google Calendar action…</p>}
    {error && <p className="life-pulse-message error" role="alert">{error}</p>}
    {notice && <p className="life-pulse-protected-context-status" role="status">{notice}</p>}
    {events.length > 0 && <div className="life-pulse-saved-context-list">
      {events.map((event) => <article className="life-pulse-saved-context-row" key={event.id}>
        <label className="life-pulse-saved-context-choice">
          <input type="checkbox" aria-label={`Use Google Calendar event ${event.title || "canceled event"}`} checked={!!selectedEvents[event.id]} disabled={busy || event.status === "cancelled"}
            onChange={(change) => onSelectEvent?.(event.id, change.currentTarget.checked ? "other" : null)} />
          <span><strong>{event.title || "Canceled event"}</strong><small>Google Calendar · read-only</small></span>
        </label>
        {selectedEvents[event.id] && <label className="life-pulse-saved-context-domain"><span>Life area for local matching</span><select aria-label={`Google Calendar event ${event.title} life area`} value={selectedEvents[event.id]} disabled={busy}
          onChange={(change) => onSelectEvent?.(event.id, change.currentTarget.value)}>
          {contextDomains.map((domain) => <option key={domain.id} value={domain.id}>{domain.label}</option>)}
        </select></label>}
        <details className="life-pulse-context-review"><summary>Review projected event</summary>
          <p>Title: {event.title || "Canceled event"}</p><p>Location: {event.location || "Not provided"}</p>
          <p>Start: {event.startsAt || "Not provided"}</p><p>End: {event.endsAt || "Not provided"}</p>
          <p>Revision sequence: {event.sequence ?? "Not provided"} · status: {event.status} · recurring: {event.recurring ? "yes" : "no"} · transparent: {event.transparent ? "yes" : "no"}</p>
          <p>{event.eligibleForPlan ? "Eligible for an owner-reviewed Today proposal." : event.planEligibilityReason}</p>
        </details>
      </article>)}
    </div>}
    {events.length > 0 && <button type="button" className="life-pulse-button secondary" disabled={busy} onClick={() => { setEvents([]); onEventsChange([]); setNotice("Loaded Google Calendar events were cleared from this page. Existing plan citations remain for review."); }}>Clear loaded provider events from this page</button>}
  </section>;
}
