import { useEffect, useId, useRef, useState } from "react";
import type { FormEvent } from "react";
import type { LifePulseCalendarEvent } from "./life-pulse-calendar";
import { addDays, assessCalendarAttendanceWindow, householdTasksFor, isISODate, planningAgendaForHorizon, planningHorizonRange, withHouseholdTasks } from "./today-planning-partner";
import type { Horizon, PlanningAgendaEntry, TodayPlan } from "./today-planning-partner";

type PlanningAgendaPanelProps = {
  plan: TodayPlan;
  acceptedPlan?: TodayPlan | null;
  horizon: Horizon;
  onPlanChange: (next: TodayPlan, reason: string) => void;
  onOpenHouseholdTaskEntry?: () => void;
  onAddHouseholdTask?: (title: string, date: string) => void;
  calendarEvents?: LifePulseCalendarEvent[];
};

function dateLabel(value: string): string {
  if (!value) return "Date not set";
  const date = new Date(value + "T12:00:00.000Z");
  if (!Number.isFinite(date.getTime())) return "Date not set";
  return new Intl.DateTimeFormat("en-US", { weekday: "short", month: "short", day: "numeric", year: "numeric", timeZone: "UTC" }).format(date);
}

function stateLabel(state: PlanningAgendaEntry["state"]): string {
  switch (state) {
    case "ready": return "Ready";
    case "waiting": return "Waiting";
    case "complete": return "Done";
    case "review": return "Review dependency";
    default: return "Scheduled";
  }
}

function entryTime(entry: PlanningAgendaEntry): string {
  if (!entry.time) return dateLabel(entry.date);
  return `${dateLabel(entry.date)} · ${entry.time}`;
}

export function PlanningAgendaPanel({ plan, acceptedPlan = null, horizon, onPlanChange, onOpenHouseholdTaskEntry, onAddHouseholdTask, calendarEvents = [] }: PlanningAgendaPanelProps) {
  const instanceID = useId().replace(/:/gu, "");
  const titleID = `planning-agenda-title-${instanceID}`;
  const itemsTitleID = `planning-agenda-items-title-${instanceID}`;
  const tripTitleID = `planning-trip-agenda-title-${instanceID}`;
  const taskEntryTitleID = `planning-agenda-task-title-${instanceID}`;
  const taskEntryDateID = `planning-agenda-task-date-${instanceID}`;
  const taskEntryInputRef = useRef<HTMLInputElement>(null);
  const [taskEntryOpen, setTaskEntryOpen] = useState(false);
  const [taskEntryDefaultDate, setTaskEntryDefaultDate] = useState("");
  const [taskEntryError, setTaskEntryError] = useState("");
  useEffect(() => {
    if (taskEntryOpen) taskEntryInputRef.current?.focus();
  }, [taskEntryOpen]);
  const currentWeekStart = planningHorizonRange("week", plan.workDate)?.startDate ?? plan.workDate;
  const [visibleWeekStart, setVisibleWeekStart] = useState(currentWeekStart);
  useEffect(() => setVisibleWeekStart(currentWeekStart), [currentWeekStart]);
  useEffect(() => {
    setTaskEntryOpen(false);
    setTaskEntryDefaultDate("");
    setTaskEntryError("");
  }, [horizon, visibleWeekStart]);

  const referenceDate = horizon === "week" ? visibleWeekStart : plan.workDate;
  const agenda = planningAgendaForHorizon(plan, horizon, referenceDate);
  if (!agenda) return null;
  const agendaStartDate = agenda.startDate;
  const agendaEndDate = agenda.endDate;
  const hasHouseholdTaskInRange = householdTasksFor(plan).some((task) => task.date >= agenda.startDate && task.date <= agenda.endDate);
  const defaultTaskEntryDate = plan.workDate >= agenda.startDate && plan.workDate <= agenda.endDate ? plan.workDate : agenda.startDate;
  const plannedDateOnlySources = new Set((acceptedPlan?.calendarItems ?? [])
    .filter((item) => item.sourceStatus === "current" && item.dateOnly === true && !(item.scheduledTime ?? item.time))
    .map((item) => `${item.uidFingerprint}:${item.sourceDigest}:${item.sequence}:${item.scheduledDate ?? item.date}`));
  const calendarNotes = calendarEvents
    .filter((event) => event.status === "confirmed" && isISODate(event.startDate) && event.startDate >= agenda.startDate && event.startDate <= agenda.endDate &&
      (event.timeZone === "All day" || event.transparent === true) &&
      !(event.sequence !== null && plannedDateOnlySources.has(`${event.uidFingerprint}:${event.sourceDigest}:${event.sequence}:${event.startDate}`)))
    .sort((left, right) => left.startDate.localeCompare(right.startDate) || left.title.localeCompare(right.title));

  function setEntryDone(entry: PlanningAgendaEntry, done: boolean) {
    if (entry.id === "household-task" || entry.id.startsWith("household-task:")) {
      const taskID = entry.id === "household-task" ? "legacy-household-task" : entry.id.slice("household-task:".length);
      const tasks = householdTasksFor(plan);
      const task = tasks.find((candidate) => candidate.id === taskID);
      if (!task || task.done === done) return;
      onPlanChange(withHouseholdTasks(plan, tasks.map((candidate) => candidate.id === taskID ? { ...candidate, done } : candidate)), `${done ? "Completed" : "Reopened"} the household task “${task.title}.”`);
      return;
    }
    if (!entry.goalID || !entry.milestoneID || entry.state === "waiting" || entry.state === "review") return;
    const goal = plan.longTermGoals.find((candidate) => candidate.id === entry.goalID);
    const milestone = goal?.milestones.find((candidate) => candidate.id === entry.milestoneID);
    if (!goal || !milestone || milestone.done === done) return;
    const next = {
      ...plan,
      longTermGoals: plan.longTermGoals.map((candidate) => candidate.id === entry.goalID
        ? { ...candidate, milestones: candidate.milestones.map((item) => item.id === entry.milestoneID ? { ...item, done } : item) }
        : candidate),
    };
    onPlanChange(next, `${done ? "Completed" : "Reopened"} “${milestone.title}” for “${goal.title}”; the next dated action was recalculated.`);
  }

  function focusTripPlan(tripID: string) {
    const target = document.getElementById(`trip-plan-${tripID}`);
    if (!(target instanceof HTMLElement)) return;
    target.scrollIntoView({ block: "start" });
    target.focus({ preventScroll: true });
  }

  function openHouseholdTaskEntry() {
    if (horizon === "week" && onAddHouseholdTask) {
      setTaskEntryDefaultDate(defaultTaskEntryDate);
      setTaskEntryError("");
      setTaskEntryOpen(true);
      return;
    }
    onOpenHouseholdTaskEntry?.();
  }

  function saveWeekHouseholdTask(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const title = event.currentTarget.querySelector<HTMLInputElement>('input[name="taskTitle"]')?.value.trim() ?? "";
    const selectedDate = event.currentTarget.querySelector<HTMLInputElement>('input[name="taskDate"]')?.value ?? "";
    if (!title || !onAddHouseholdTask) {
      setTaskEntryError("Enter a household task before adding it.");
      return;
    }
    if (!isISODate(selectedDate) || selectedDate < agendaStartDate || selectedDate > agendaEndDate) {
      setTaskEntryError(`Choose a valid date from ${dateLabel(agendaStartDate)} through ${dateLabel(agendaEndDate)}.`);
      return;
    }
    setTaskEntryOpen(false);
    setTaskEntryDefaultDate("");
    setTaskEntryError("");
    onAddHouseholdTask(title, selectedDate);
  }

  function renderPlanningEntry(entry: PlanningAgendaEntry) {
    const calendarUID = entry.id.startsWith("calendar:") ? entry.id.slice("calendar:".length) : "";
    const calendarItem = calendarUID ? (plan.calendarItems ?? []).find((item) => item.uidFingerprint === calendarUID && item.sourceStatus === "current") ?? null : null;
    const calendarEvent = calendarItem ? calendarEvents.find((event) => event.uidFingerprint === calendarItem.uidFingerprint) ?? null : null;
    const sourceMatches = Boolean(calendarItem && calendarEvent && calendarEvent.sourceDigest === calendarItem.sourceDigest && calendarEvent.sequence === calendarItem.sequence);
    const attendance = calendarItem && !calendarItem.dateOnly
      ? assessCalendarAttendanceWindow({
        startDate: sourceMatches ? calendarEvent!.startDate : calendarItem.date,
        startTime: sourceMatches ? calendarEvent!.startTime : calendarItem.time,
        timeZone: sourceMatches ? calendarEvent!.timeZone : calendarItem.timeZone,
        durationMinutes: sourceMatches ? calendarEvent!.durationMinutes : calendarItem.durationMinutes,
        ...(sourceMatches ? { startsAt: calendarEvent!.startsAt, endsAt: calendarEvent!.endsAt } : {}),
      }, entry.date, entry.time ?? "")
      : null;
    const attendanceDetail = attendance?.status === "partial"
      ? ` Late arrival: ${attendance.remainingMinutes} of ${attendance.sourceDurationMinutes} minutes remain in the source event (${attendance.sourceStart?.label} to ${attendance.sourceEnd?.label}). The publisher interval is unchanged; travel is not evaluated.`
      : attendance?.status === "ended"
        ? ` No attendance window: the source event ended at ${attendance.sourceEnd?.label}, before this personal-plan time. The publisher event is unchanged; add a separate follow-up reminder or skip. No message was sent.`
        : attendance?.status === "unknown"
          ? " The source end is not available, so BHG cannot verify remaining attendance time. Any planning estimate is not a publisher end time."
          : "";
    const entryState = attendance?.status === "ended" ? "review" : entry.state;
    const stateText = attendance?.status === "partial" ? "Partial arrival" : attendance?.status === "ended" ? "No attendance window" : stateLabel(entry.state);
    const isGoalTask = Boolean(entry.goalID && entry.milestoneID);
    const isHouseholdTask = entry.id === "household-task" || entry.id.startsWith("household-task:");
    const isCompletionAction = isGoalTask || isHouseholdTask;
    const blocked = isGoalTask && (entry.state === "waiting" || entry.state === "review");
    return <li key={entry.id} className={`planning-agenda-entry planning-agenda-${entryState}`}>
      <div className="planning-agenda-entry-main">
        {isCompletionAction ? <label className="planning-agenda-check"><input type="checkbox" checked={entry.done === true} disabled={blocked} onChange={(event) => setEntryDone(entry, event.currentTarget.checked)} aria-label={`${entry.done ? "Reopen" : "Complete"} ${entry.title}`} /></label> : <span className="planning-agenda-mark" aria-hidden="true" />}
        <div><strong>{entry.title}</strong><small>{calendarItem ? `${dateLabel(entry.date)} · personal-plan time ${entry.time ?? "not set"}` : entryTime(entry)}</small><span>{entry.detail}{attendanceDetail}</span>
          {entry.tripID && <button type="button" className="today-button quiet planning-agenda-review-trip" aria-controls={`trip-plan-${entry.tripID}`} onClick={() => focusTripPlan(entry.tripID!)}>Review trip</button>}
        </div>
      </div>
      <span className="planning-agenda-state">{stateText}</span>
    </li>;
  }

  const horizonName = horizon[0]!.toUpperCase() + horizon.slice(1);
  const isCurrentWeek = visibleWeekStart === currentWeekStart;
  const nextWeekStart = addDays(currentWeekStart, 7);
  const isNextWeek = visibleWeekStart === nextWeekStart;
  return <section className="today-card today-dated-agenda" aria-labelledby={titleID}>
    <div className="today-card-heading"><div><p className="today-eyebrow">ONE SHARED DATED LIST</p><h3 id={titleID}>{horizonName} agenda</h3></div><span className="today-source-chip">REFERENCE · {dateLabel(agenda.referenceDate)}</span></div>
    {horizon === "week" && <nav className="planning-agenda-navigation" aria-label="Choose agenda week">
      <button type="button" className="today-button secondary" aria-label="Previous week" onClick={() => setVisibleWeekStart((date) => addDays(date, -7))}>Previous week</button>
      <button type="button" className="today-button quiet" aria-current={isCurrentWeek ? "date" : undefined} onClick={() => setVisibleWeekStart(currentWeekStart)} disabled={isCurrentWeek}>This week</button>
      <button type="button" className="today-button primary" aria-label="Plan next week" aria-current={isNextWeek ? "date" : undefined} onClick={() => setVisibleWeekStart(nextWeekStart)} disabled={!isISODate(nextWeekStart) || isNextWeek}>Plan next week</button>
    </nav>}
    <p className="planning-agenda-range" aria-live="polite">{dateLabel(agenda.startDate)}{agenda.startDate === agenda.endDate ? "" : ` – ${dateLabel(agenda.endDate)}`} · {horizon === "week" ? "Browsing does not change your work date, plan or history." : "Task dates follow this plan in Commitments and Continuity."}</p>
    <div className="planning-agenda-groups">
      <section aria-labelledby={itemsTitleID}>
        <h4 id={itemsTitleID}>Work, household and goal tasks</h4>
        {agenda.planningItems.length > 0 ? <ol className="planning-agenda-list">{agenda.planningItems.map(renderPlanningEntry)}</ol> : <p className="planning-agenda-empty">No work, household, savings or goal item falls in this period.</p>}
        {horizon === "week" && onAddHouseholdTask && <p className="planning-agenda-empty">{hasHouseholdTaskInRange ? "Add another dated household task to this period." : "No dated household task falls in this period."} <button type="button" className="today-link-button" onClick={openHouseholdTaskEntry}>{hasHouseholdTaskInRange ? "Add another household task to this week" : "Add a dated household task"}</button><small> The task will be dated {dateLabel(defaultTaskEntryDate)} unless you choose another day in this week.</small></p>}
        {horizon !== "week" && !hasHouseholdTaskInRange && onOpenHouseholdTaskEntry && <p className="planning-agenda-empty">No dated household task falls in this period. <button type="button" className="today-link-button" onClick={openHouseholdTaskEntry}>Add a dated household task</button></p>}
        {taskEntryOpen && horizon === "week" && onAddHouseholdTask && <form className="today-quick-add planning-agenda-task-entry" aria-label="Add a household task to this week" onSubmit={saveWeekHouseholdTask}>
          <label className="today-field" htmlFor={taskEntryTitleID}><span>Household task</span><input ref={taskEntryInputRef} id={taskEntryTitleID} name="taskTitle" aria-label="Household task title for this week" type="text" maxLength={120} required defaultValue="" onChange={() => setTaskEntryError("")} placeholder="One thing to do this week" /></label>
          <label className="today-field" htmlFor={taskEntryDateID}><span>Date in this week</span><input id={taskEntryDateID} name="taskDate" aria-label="Household task date in this week" type="date" min={agenda.startDate} max={agenda.endDate} required defaultValue={taskEntryDefaultDate} onChange={() => setTaskEntryError("")} /></label>
          <small>Choose a date from {dateLabel(agenda.startDate)} through {dateLabel(agenda.endDate)}. The plan work date stays {dateLabel(plan.workDate)}.</small>
          {taskEntryError && <small role="alert" className="today-inline-error">{taskEntryError}</small>}
          <div><button type="submit" className="today-button primary">Add to this week</button><button type="button" className="today-button secondary" onClick={() => { setTaskEntryOpen(false); setTaskEntryDefaultDate(""); setTaskEntryError(""); }}>Cancel</button></div>
        </form>}
      </section>
      <section aria-labelledby={tripTitleID}>
        <h4 id={tripTitleID}>Trip preparation</h4>
        {agenda.tripGroups.length > 0 ? agenda.tripGroups.map((group) => <article className="planning-trip-group" key={group.tripID}><h5>{group.title}</h5><ol className="planning-agenda-list">{group.items.map(renderPlanningEntry)}</ol></article>) : <p className="planning-agenda-empty">No trip preparation falls in this period.</p>}
        <p className="planning-agenda-note">Trip facts stay grouped by itinerary. Local times use the selected IANA zones; arrival and conflict calculations pause until both zones are confirmed.</p>
      </section>
      {calendarNotes.length > 0 && <section aria-label="Calendar date notes">
        <h4>Calendar date notes</h4>
        <ul className="planning-agenda-list">{calendarNotes.map((event) => <li className="planning-agenda-entry planning-agenda-note-entry" key={`${event.uidFingerprint || event.id}:${event.sourceDigest}`}>
          <div className="planning-agenda-entry-main"><span className="planning-agenda-mark" aria-hidden="true" /><div><strong>{event.title || "Calendar date note"}</strong><small>{dateLabel(event.startDate)}{event.startTime ? ` · ${event.startTime} ${event.timeZone}` : " · all day"}</small><span>{event.transparent ? "Transparent calendar entry · informational only; this does not occupy work time." : "All-day calendar entry · occupancy is unknown and may block the full date. Availability is not modeled, so do not assume this day is free."}</span></div></div>
          <span className="planning-agenda-state">Note</span>
        </li>)}</ul>
      </section>}
    </div>
  </section>;
}

export default PlanningAgendaPanel;
