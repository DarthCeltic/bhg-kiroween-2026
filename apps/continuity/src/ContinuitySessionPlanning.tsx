import { useEffect, useState } from "react";
import { TodayPlanningPartnerPanel } from "../../shared/TodayPlanningPartnerPanel";
import { consumePlanningSessionHandoff } from "../../shared/planning-session-handoff";
import type { PlanningSessionHandoff } from "../../shared/planning-session-handoff";
import type { LifePulseCalendarEvent } from "../../shared/life-pulse-calendar";
import "./continuity-session-planning.css";

type LoadState = { kind: "loading" } | { kind: "ready"; handoff: PlanningSessionHandoff } | { kind: "error"; message: string };

function eventsFromHandoff(handoff: PlanningSessionHandoff): LifePulseCalendarEvent[] {
  return handoff.calendar_events.map((event) => ({
    id: event.id,
    title: event.title,
    location: event.location,
    startsAt: event.starts_at,
    endsAt: event.ends_at,
    sourceDigest: event.source_digest,
    uidFingerprint: event.uid_fingerprint,
    sequence: event.sequence,
    status: event.status,
    recurring: event.recurring,
    transparent: event.transparent,
    ...(event.source_provider ? { sourceProvider: event.source_provider } : {}),
    startDate: event.start_date,
    startTime: event.start_time,
    timeZone: event.time_zone,
    durationMinutes: event.duration_minutes,
    eligibleForPlan: event.eligible_for_plan,
    planEligibilityReason: event.plan_eligibility_reason,
  }));
}

export function ContinuitySessionPlanning() {
  const [state, setState] = useState<LoadState>({ kind: "loading" });

  useEffect(() => {
    const fragment = window.location.hash.startsWith("#") ? window.location.hash.slice(1) : window.location.hash;
    const handoffID = new URLSearchParams(fragment).get("handoff") ?? "";
    window.history.replaceState(window.history.state, "", `${window.location.pathname}${window.location.search}`);
    if (!/^[a-f0-9]{64}$/u.test(handoffID)) {
      setState({ kind: "error", message: "This temporary plan link is missing or invalid." });
      return;
    }
    let active = true;
    void consumePlanningSessionHandoff(handoffID).then((handoff) => {
      if (active) setState({ kind: "ready", handoff });
    }).catch((error: unknown) => {
      if (active) setState({ kind: "error", message: error instanceof Error ? error.message : "The temporary plan could not be received." });
    });
    return () => { active = false; };
  }, []);

  return <main className="continuity-session-planning">
    <header className="continuity-session-header">
      <p>CONTINUITY · ONE USE</p>
      <h1>Session planning</h1>
      <strong>UNQUALIFIED · NOT SAVED TO BHG</strong>
    </header>
    <section className="continuity-session-boundary" aria-label="Temporary session planning limits">
      <p>Only the entries you reviewed in Commitments are available here. This page has no protected readback and does not save to the Continuity store. Your changes exist only in this page and disappear when you leave.</p>
      <a href="/continuity/?view=workbench">Exit session planning without saving</a>
    </section>
    {state.kind === "loading" && <p className="continuity-session-status" role="status">Receiving the one-use plan…</p>}
    {state.kind === "error" && <section className="continuity-session-error" role="alert"><strong>The one-use plan is unavailable.</strong><p>{state.message}</p><p>It can be received once and expires after ten minutes. Return to Commitments to review and share the entries again.</p></section>}
    {state.kind === "ready" && <>
      <p className="continuity-session-received" role="status">Received {state.handoff.household_tasks.length} household task{state.handoff.household_tasks.length === 1 ? "" : "s"} and {state.handoff.calendar_events.length} calendar entr{state.handoff.calendar_events.length === 1 ? "y" : "ies"} for {state.handoff.work_date}. This data will not be saved to your protected plan.</p>
      <TodayPlanningPartnerPanel
        mode="plans"
        storageMode="ephemeral-handoff"
        sessionHandoff={state.handoff}
        calendarEvents={eventsFromHandoff(state.handoff)}
      />
    </>}
  </main>;
}
