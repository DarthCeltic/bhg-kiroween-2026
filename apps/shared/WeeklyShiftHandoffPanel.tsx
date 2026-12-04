import { useId, useState } from "react";
import { addDays, isCurrentWeeklyHandoffAlternative, setHouseholdHandoffStatus, weeklyHandoffAssessment } from "./today-planning-partner";
import type { Horizon, ScopedPlanChoice, TodayPlan, WeeklyHandoffAlternative } from "./today-planning-partner";

type WeeklyShiftHandoffPanelProps = {
  plan: TodayPlan;
  horizon: Horizon;
  onPlanChange: (next: TodayPlan, reason: string) => void;
  compact?: boolean;
  onAcceptChoice?: (choice: ScopedPlanChoice, note: string, changed: WeeklyHandoffAlternative["id"]) => void;
  onRejectChoice?: (note: string) => void;
};

function weekdayLabel(date: string): string {
  if (!date) return "weekday not set";
  const value = new Date(`${date}T12:00:00.000Z`);
  if (!Number.isFinite(value.getTime())) return "weekday not set";
  return new Intl.DateTimeFormat("en-US", { weekday: "long", timeZone: "UTC" }).format(value);
}

function timeLabel(value: string): string {
  if (!/^\d{2}:\d{2}$/u.test(value)) return value || "not set";
  const [hours, minutes] = value.split(":").map(Number);
  return new Intl.DateTimeFormat("en-US", { hour: "numeric", minute: "2-digit", timeZone: "UTC" }).format(new Date(Date.UTC(2020, 0, 1, hours, minutes)));
}

function dateLabel(value: string): string {
  if (!value) return "date not set";
  const date = new Date(`${value}T12:00:00.000Z`);
  if (!Number.isFinite(date.getTime())) return "date not set";
  return new Intl.DateTimeFormat("en-US", { weekday: "long", month: "short", day: "numeric", year: "numeric", timeZone: "UTC" }).format(date);
}

function offsetTimeLabel(time: string, dayOffset: number | null): string {
  const suffix = dayOffset === 1 ? " the next day" : dayOffset === -1 ? " the previous day" : "";
  return `${timeLabel(time)}${suffix}`;
}

function sourceLabel(source: TodayPlan["weeklyShift"]["source"]): string {
  if (source === "synthetic-example") return "Synthetic example";
  if (source === "owner-entered") return "Owner-entered";
  return "Not set";
}

function nowISO(): string {
  return new Date().toISOString();
}

function draftKey(plan: TodayPlan): string {
  const handoff = plan.householdHandoff;
  return [plan.workDate, handoff.nextDay ? "next-day" : "same-day", handoff.time, handoff.place, handoff.lastDecisionAt ?? "no-decision"].join("\u0000");
}

function draftText(plan: TodayPlan): string {
  const handoff = plan.householdHandoff;
  const date = addDays(plan.workDate, handoff.nextDay ? 1 : 0);
  return `Can you cover pickup on ${dateLabel(date)} at ${timeLabel(handoff.time)} at ${handoff.place}?`;
}

export function WeeklyShiftHandoffPanel({ plan, horizon, onPlanChange, compact = false, onAcceptChoice, onRejectChoice }: WeeklyShiftHandoffPanelProps) {
  const titleID = useId();
  const [preparedDraft, setPreparedDraft] = useState<{ key: string; text: string } | null>(null);
  const [reviewChoice, setReviewChoice] = useState<{ key: string; alternative: WeeklyHandoffAlternative } | null>(null);
  const [choiceNotice, setChoiceNotice] = useState("");
  if (horizon !== "today" && horizon !== "week") return null;

  const assessment = weeklyHandoffAssessment(plan);
  const handoff = plan.householdHandoff;
  const choiceKey = [plan.workDate, plan.weeklyShift.startTime, plan.weeklyShift.endTime, plan.weeklyShift.endNextDay, handoff.time, handoff.nextDay, handoff.travelMinutes].join("\u0000");
  const activeChoice = reviewChoice?.key === choiceKey ? reviewChoice.alternative : null;
  const currentDraftKey = draftKey(plan);
  const visibleDraft = preparedDraft?.key === currentDraftKey ? preparedDraft.text : "";
  const handoffStarted = Boolean(handoff.title.trim() || handoff.time || handoff.place.trim());

  function proposeShift(title: string, startTime: string, endTime: string, endNextDay: boolean, reason: string) {
    setPreparedDraft(null);
    const nextHandoff = {
      ...handoff,
      status: "open" as const,
      responsibility: "owner" as const,
      confirmedForDate: null,
      lastDecision: "Shift schedule edited; prior local draft and coverage cleared",
      lastDecisionAt: nowISO(),
    };
    onPlanChange({
      ...plan,
      weeklyShift: { title, startTime, endTime, endNextDay, source: "owner-entered" },
      householdHandoff: nextHandoff,
    }, reason);
  }

  function proposeHandoff(patch: Partial<typeof handoff>, reason: string) {
    setPreparedDraft(null);
    onPlanChange({
      ...plan,
      householdHandoff: {
        ...handoff,
        ...patch,
        source: "owner-entered",
        status: "open",
        responsibility: "owner",
        confirmedForDate: null,
        lastDecision: "Pickup day, time, place, or travel details edited; prior draft and coverage cleared",
        lastDecisionAt: nowISO(),
      },
    }, reason);
  }

  function chooseAlternative(alternative: WeeklyHandoffAlternative) {
    setChoiceNotice("");
    setReviewChoice({ key: choiceKey, alternative });
  }

  function acceptAlternative() {
    if (!activeChoice || !onAcceptChoice) return;
    if (!isCurrentWeeklyHandoffAlternative(plan, activeChoice)) {
      setReviewChoice(null);
      setChoiceNotice("That option no longer fits the current schedule. Compare the updated options before changing your plan.");
      return;
    }
    const decisionAt = nowISO();
    if (activeChoice.id === "move-shift-end") {
      onAcceptChoice({
        weeklyShift: { ...plan.weeklyShift, endTime: activeChoice.time, endNextDay: activeChoice.nextDay, source: "owner-entered" },
        householdHandoff: {
          ...handoff,
          status: "open", responsibility: "owner", confirmedForDate: null,
          lastDecision: "Owner changed the personal shift plan; no other adult was contacted",
          lastDecisionAt: decisionAt,
        },
      }, "Owner accepted a personal shift change. No one was contacted; the owner remains responsible for pickup.", activeChoice.id);
    } else {
      onAcceptChoice({
        householdHandoff: {
          ...handoff, time: activeChoice.time, nextDay: activeChoice.nextDay, source: "owner-entered", status: "open",
          responsibility: "owner", confirmedForDate: null,
          lastDecision: "Owner changed the personal pickup plan; no other adult was contacted",
          lastDecisionAt: decisionAt,
        },
        weeklyShift: { ...plan.weeklyShift, source: plan.weeklyShift.source === "not-set" ? "owner-entered" : plan.weeklyShift.source },
      }, "Owner accepted a personal pickup-time change. No one was contacted; the owner remains responsible for pickup.", activeChoice.id);
    }
    setReviewChoice(null);
    setChoiceNotice("Personal plan updated. No one was contacted; you remain responsible for pickup.");
  }

  function rejectAlternative() {
    if (!activeChoice) return;
    const note = activeChoice.id === "move-shift-end"
      ? "Owner kept the current shift end and rejected the proposed alternative."
      : "Owner kept the current pickup time and rejected the proposed alternative.";
    onRejectChoice?.(note);
    setReviewChoice(null);
    setChoiceNotice("Kept the current schedule. No plan change was made.");
  }

  function prepareLocalDraft() {
    const text = draftText(plan);
    const lastDecisionAt = nowISO();
    const nextPlan = {
      ...plan,
      householdHandoff: { ...handoff, lastDecision: "Local draft prepared; waiting for a reply", lastDecisionAt },
    };
    setPreparedDraft({ key: draftKey(nextPlan), text });
    onPlanChange(nextPlan, "Prepared a local-only handoff draft; no message was sent and responsibility stays with the owner.");
  }

  function recordConfirmedCoverage() {
    setPreparedDraft(null);
    onPlanChange({
      ...plan,
      householdHandoff: {
        ...handoff,
        responsibility: "other-adult-confirmed",
        confirmedForDate: addDays(plan.workDate, handoff.nextDay ? 1 : 0),
        lastDecision: `Owner recorded that the other adult agreed to the ${addDays(plan.workDate, handoff.nextDay ? 1 : 0)} pickup; BHG did not verify the agreement`,
        lastDecisionAt: nowISO(),
      },
    }, "Recorded the owner's confirmation that another adult agreed to the handoff.");
  }

  function returnResponsibilityToOwner() {
    setPreparedDraft(null);
    onPlanChange({
      ...plan,
      householdHandoff: { ...handoff, responsibility: "owner", confirmedForDate: null, lastDecision: "Responsibility returned to the owner", lastDecisionAt: nowISO() },
    }, "Returned handoff responsibility to the owner.");
  }

  function setHandoffStatus(status: "open" | "closed") {
    setPreparedDraft(null);
    onPlanChange(setHouseholdHandoffStatus(plan, status, nowISO()), `${status === "closed" ? "Closed" : "Reopened"} the household handoff record.`);
  }

  const configured = assessment.configured && assessment.validShift;
  const source = handoff.source === "not-set" ? sourceLabel(plan.weeklyShift.source) : sourceLabel(handoff.source);
  const shiftEndOffset = plan.weeklyShift.endNextDay ? 1 : 0;
  const pickupOffset = handoff.nextDay ? 1 : 0;
  const leaveByLabel = assessment.leaveByTime && assessment.leaveByDayOffset !== null
    ? `${timeLabel(assessment.leaveByTime)} on ${dateLabel(addDays(plan.workDate, assessment.leaveByDayOffset))}`
    : "the prior day";
  const pickupDateLabel = dateLabel(addDays(plan.workDate, pickupOffset));
  const shiftEndDateLabel = dateLabel(addDays(plan.workDate, shiftEndOffset));

  return <section className={`today-card today-shift-handoff${compact ? " compact" : ""}`} aria-labelledby={titleID}>
    <div className="today-card-heading">
      <div><p className="today-eyebrow">TIME AND RESPONSIBILITY</p><h3 id={titleID}>{compact && assessment.conflict ? "Pickup needs a plan" : "Weekly shift and household handoff"}</h3></div>
      <span className="today-source-chip">{horizon === "today" ? "TODAY" : "THIS WEEK"} · {weekdayLabel(plan.workDate)}</span>
    </div>
    {!compact && <p className="today-shift-intro">Optional local planning for the weekday selected by Workday date. No calendar is connected. If you use a handoff, enter both schedules to check it. Shift and handoff intervals use half-open boundaries; travel time is checked separately.</p>}

    {!compact && <div className="today-shift-grid">
      <label className="today-field" htmlFor="today-weekly-shift-title"><span>Work or class shift</span><input id="today-weekly-shift-title" type="text" maxLength={100} value={plan.weeklyShift.title} placeholder="Add a weekly shift" onChange={(event) => proposeShift(event.currentTarget.value, plan.weeklyShift.startTime, plan.weeklyShift.endTime, plan.weeklyShift.endNextDay, "Edited the weekly work or class shift.")} /></label>
      <label className="today-field" htmlFor="today-weekly-shift-start"><span>Shift starts</span><input id="today-weekly-shift-start" type="time" value={plan.weeklyShift.startTime} onChange={(event) => proposeShift(plan.weeklyShift.title, event.currentTarget.value, plan.weeklyShift.endTime, plan.weeklyShift.endNextDay, "Changed the weekly shift start time.")} /></label>
      <label className="today-field" htmlFor="today-weekly-shift-end"><span>Shift ends</span><input id="today-weekly-shift-end" type="time" value={plan.weeklyShift.endTime} onChange={(event) => proposeShift(plan.weeklyShift.title, plan.weeklyShift.startTime, event.currentTarget.value, plan.weeklyShift.endNextDay, "Changed the weekly shift end time.")} /></label>
      <label className="today-shift-next-day"><input type="checkbox" checked={plan.weeklyShift.endNextDay} onChange={(event) => proposeShift(plan.weeklyShift.title, plan.weeklyShift.startTime, plan.weeklyShift.endTime, event.currentTarget.checked, "Changed whether the weekly shift ends the next day.")} /><span>Shift ends next day</span></label>
      <label className="today-field" htmlFor="today-handoff-title"><span>Pickup or errand</span><input id="today-handoff-title" type="text" maxLength={100} value={handoff.title} placeholder="Add a pickup or errand" onChange={(event) => proposeHandoff({ title: event.currentTarget.value }, "Edited the household handoff task.")} /></label>
      <label className="today-field" htmlFor="today-handoff-time"><span>Needed at</span><input id="today-handoff-time" type="time" value={handoff.time} onChange={(event) => proposeHandoff({ time: event.currentTarget.value }, "Changed the household handoff time.")} /></label>
      <label className="today-shift-next-day"><input type="checkbox" checked={handoff.nextDay} onChange={(event) => proposeHandoff({ nextDay: event.currentTarget.checked }, "Changed whether pickup occurs the next day.")} /><span>Pickup is next day</span></label>
      <label className="today-field" htmlFor="today-handoff-place"><span>Place</span><input id="today-handoff-place" type="text" maxLength={160} value={handoff.place} placeholder="Enter the pickup place" onChange={(event) => proposeHandoff({ place: event.currentTarget.value }, "Changed the handoff place.")} /></label>
      <label className="today-field" htmlFor="today-handoff-travel"><span>Travel before pickup · minutes</span><input id="today-handoff-travel" type="number" min={0} max={180} step={1} value={handoff.travelMinutes} onChange={(event) => {
        const value = Number(event.currentTarget.value);
        if (!Number.isSafeInteger(value) || value < 0 || value > 180) return;
        proposeHandoff({ travelMinutes: value }, "Changed the owner-entered travel allowance for the handoff.");
      }} /></label>
    </div>}

    <div className={`today-handoff-status ${assessment.conflict ? "conflict" : "clear"}`} role="status">
      {!assessment.configured ? <><strong>{handoffStarted ? "Optional handoff unresolved." : "Optional handoff not set."}</strong><span>{handoffStarted ? "Complete a valid shift and pickup date, time, and place before relying on this handoff. The owner remains responsible until it is complete; no calendar event or household fact is created." : "Add both schedules only if you want to check a work or class shift against a pickup. The owner remains responsible; no calendar event or household fact is created."}</span></> : !assessment.validShift ? <><strong>Shift interval needs review.</strong><span>End must be later than the start and no more than 24 hours later. Select “Shift ends next day” for an overnight shift.</span></> : <>
        <strong>{handoff.status === "closed" ? "Handoff record closed · " : ""}{assessment.conflict ? "Schedule conflict" : "No schedule overlap"}{assessment.coveredByOwnerRecord ? ` · coverage recorded by owner for ${dateLabel(addDays(plan.workDate, pickupOffset))}` : " · owner remains responsible"}</strong>
        {compact && <span>{plan.weeklyShift.title || "Shift"} ends at {timeLabel(plan.weeklyShift.endTime)} · pickup at {timeLabel(handoff.time)} · leave by {assessment.leaveByTime ? timeLabel(assessment.leaveByTime) : "the prior day"}.</span>}
        {!compact && <span>Shift [{timeLabel(plan.weeklyShift.startTime)} on {dateLabel(plan.workDate)}, {timeLabel(plan.weeklyShift.endTime)} on {shiftEndDateLabel}) {assessment.shiftContainsPickupTime ? "contains the pickup time" : "does not contain the pickup time"}.</span>}
        {handoff.travelMinutes > 0 && !compact && <span>{`Travel interval [${leaveByLabel}, ${timeLabel(handoff.time)} on ${pickupDateLabel}) ${assessment.travelOverlapsShift ? `overlaps the shift; leave by ${leaveByLabel}.` : "does not overlap the shift."}`}</span>}
        {assessment.conflict && assessment.coveredByOwnerRecord && <span>The time overlap remains visible even after the owner records another adult's agreement.</span>}
        {!assessment.coveredByOwnerRecord && <span>{compact ? "Nobody is contacted. You remain responsible until coverage is agreed or the schedule no longer conflicts." : "A prepared message draft does not confirm coverage. Responsibility stays with the owner until an agreement is explicitly recorded or an accepted schedule change removes the conflict."}</span>}
      </>}
    </div>

    {assessment.conflict && assessment.alternatives.length > 0 && <div className="today-handoff-alternatives">
      <h4>{compact ? "Compare your options" : "Possible changes to review"}</h4>
      <div>{assessment.alternatives.map((alternative) => <article key={alternative.id}>
        <strong>{alternative.id === "move-handoff-later" ? "Pickup time" : "Shift end"}</strong>
        {compact ? <details><summary>Why this may work</summary><span>{alternative.assumption}</span></details> : <span>{alternative.assumption}</span>}
        <button type="button" className="today-button secondary" aria-pressed={activeChoice?.id === alternative.id} onClick={() => chooseAlternative(alternative)}>{alternative.id === "move-handoff-later" ? `Try pickup at ${offsetTimeLabel(alternative.time, alternative.nextDay ? 1 : 0)}` : `Try leaving at ${offsetTimeLabel(alternative.time, alternative.nextDay ? 1 : 0)}`}</button>
      </article>)}</div>
    </div>}

    {activeChoice && <div className="today-scoped-review" role="region" aria-label="Personal schedule change review" aria-live="polite">
      <div><span className="today-eyebrow">CURRENT PLAN</span><strong>{plan.weeklyShift.title || "Shift"} · {timeLabel(plan.weeklyShift.startTime)}–{offsetTimeLabel(plan.weeklyShift.endTime, plan.weeklyShift.endNextDay ? 1 : 0)}</strong><small>{dateLabel(plan.workDate)} · pickup {offsetTimeLabel(handoff.time, handoff.nextDay ? 1 : 0)} at {handoff.place || "place not set"} · {handoff.travelMinutes} min away</small></div>
      <div><span className="today-eyebrow">PROPOSED PERSONAL PLAN</span><strong>{activeChoice.id === "move-shift-end" ? `${plan.weeklyShift.title || "Shift"} · ends ${offsetTimeLabel(activeChoice.time, activeChoice.nextDay ? 1 : 0)}` : `Pickup is ${offsetTimeLabel(activeChoice.time, activeChoice.nextDay ? 1 : 0)}`}</strong><small>{activeChoice.assumption}</small><small>The shift and pickup date, place, and travel inputs shown at left are included in this reviewed change.</small></div>
      <p>The current pickup is still {offsetTimeLabel(handoff.time, handoff.nextDay ? 1 : 0)} until you choose. Nobody has been contacted. Responsibility stays with you.</p>
      <div className="today-scoped-review-actions">
        <button type="button" className="today-button primary" disabled={!onAcceptChoice} onClick={acceptAlternative}>{onAcceptChoice ? activeChoice.id === "move-shift-end" ? `Use ${offsetTimeLabel(activeChoice.time, activeChoice.nextDay ? 1 : 0)} shift end in my plan` : `Use ${offsetTimeLabel(activeChoice.time, activeChoice.nextDay ? 1 : 0)} pickup in my plan` : "Review your full plan above before applying this option"}</button>
        <button type="button" className="today-button secondary" onClick={rejectAlternative}>{activeChoice.id === "move-shift-end" ? `Keep ${offsetTimeLabel(plan.weeklyShift.endTime, plan.weeklyShift.endNextDay ? 1 : 0)} shift end` : `Keep ${offsetTimeLabel(handoff.time, handoff.nextDay ? 1 : 0)} pickup`}</button>
      </div>
    </div>}
    {choiceNotice && <p className="today-scoped-notice" role="status">{choiceNotice}</p>}

    {!compact && configured && <div className="today-handoff-actions">
      <div>
        <strong>Second-adult handoff</strong>
        <span>Origin: {source}. Last decision: {handoff.lastDecision}{handoff.lastDecisionAt ? ` · ${new Intl.DateTimeFormat("en-US", { dateStyle: "medium", timeStyle: "short" }).format(new Date(handoff.lastDecisionAt))}` : ""}.</span>
        <span>Draft content contains only the pickup day, local time, and place. It stays in this page and is never sent.</span>
      </div>
      <div className="today-handoff-buttons">
        {handoff.status === "open" ? <>
          <button type="button" className="today-button secondary" onClick={prepareLocalDraft}>Create local message draft</button>
          {assessment.coveredByOwnerRecord
            ? <button type="button" className="today-button quiet" onClick={returnResponsibilityToOwner}>Return responsibility to me</button>
            : <button type="button" className="today-button secondary" onClick={recordConfirmedCoverage}>Record confirmed agreement</button>}
          <button type="button" className="today-button quiet" onClick={() => setHandoffStatus("closed")}>Close handoff record</button>
        </> : <button type="button" className="today-button secondary" onClick={() => setHandoffStatus("open")}>Reopen handoff record</button>}
      </div>
      {visibleDraft && <label className="today-field today-handoff-draft" htmlFor="today-handoff-message"><span>Local draft · unsent</span><textarea id="today-handoff-message" rows={2} readOnly value={visibleDraft} /> <small>No recipient, unrelated schedule, career, savings, or account detail is included.</small></label>}
      {handoff.responsibility === "other-adult-confirmed" && <p className="today-handoff-attestation">Owner-recorded confirmation only. BHG did not contact the other adult or verify the agreement.</p>}
      {handoff.responsibility === "other-adult-confirmed" && handoff.confirmedForDate && !assessment.coveredByOwnerRecord && <p className="today-handoff-attestation">That agreement applies only to {dateLabel(handoff.confirmedForDate)}. The current recurring pickup still has owner responsibility.</p>}
    </div>}
  </section>;
}

export default WeeklyShiftHandoffPanel;
