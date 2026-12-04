import { useState } from "react";
import {
  addDays,
  createLongTermGoal,
  createTrip,
  formatMoney,
  formatZonedDateTime,
  isValidIanaTimeZone,
  nextGoalAction,
  tripArrival,
  tripFundingSummary,
  tripMessageDrafts,
  tripReviewFlags,
  zonedDateTimeToEpoch,
} from "./today-planning-partner";
import type { GoalKind, GoalMilestone, Horizon, LongTermGoal, PlanningDecision, TodayPlan, TripPlan } from "./today-planning-partner";

type TripAndGoalsPanelProps = {
  plan: TodayPlan;
  acceptedPlan: TodayPlan | null;
  previousAccepted: TodayPlan[];
  decisions: PlanningDecision[];
  horizon: Horizon;
  onPlanChange: (next: TodayPlan, reason: string) => void;
  storageMode?: "tab-session" | "protected-service" | "ephemeral-handoff";
  otherAppHref?: string;
  otherAppLabel?: string;
  onOpenOtherApp?: () => void;
};

type AgendaItem = { epoch: number; title: string; detail: string };

const FALLBACK_TIME_ZONES = [
  "America/Anchorage", "America/Los_Angeles", "America/Phoenix", "America/Denver", "America/Chicago", "America/New_York",
  "Pacific/Honolulu", "Europe/London", "Europe/Paris", "Asia/Tokyo", "Australia/Sydney", "Etc/UTC",
];

function timeZoneOptions(current: string): string[] {
  const intl = Intl as unknown as { supportedValuesOf?: (key: "timeZone") => string[] };
  let zones = FALLBACK_TIME_ZONES;
  try {
    zones = intl.supportedValuesOf?.("timeZone") ?? FALLBACK_TIME_ZONES;
  } catch {
    zones = FALLBACK_TIME_ZONES;
  }
  const options = [...zones];
  if (!options.includes("Etc/UTC")) options.unshift("Etc/UTC");
  if (current && isValidIanaTimeZone(current) && !options.includes(current)) options.unshift(current);
  return options;
}

function zoneLabel(value: string, confirmed: boolean | undefined): string {
  if (!value) return "not selected";
  return `${value}${confirmed === true ? " · confirmed" : " · unconfirmed"}`;
}

function dateLabel(value: string): string {
  if (!value) return "Date not set";
  const date = new Date(value + "T12:00:00.000Z");
  if (!Number.isFinite(date.getTime())) return "Date not set";
  return new Intl.DateTimeFormat("en-US", { weekday: "short", month: "short", day: "numeric", year: "numeric", timeZone: "UTC" }).format(date);
}

function monthCountLabel(count: number): string {
  return `${count} ${count === 1 ? "month" : "months"}`;
}

function tripAgenda(trip: TripPlan): AgendaItem[] {
  const entries: AgendaItem[] = [];
  const departure = trip.originTimeZoneConfirmed === true ? zonedDateTimeToEpoch(trip.flight.plannedDepartureDate, trip.flight.plannedDepartureTime, trip.originTimeZone) : null;
  if (departure !== null) entries.push({ epoch: departure, title: "Planned flight", detail: `${trip.origin} ${trip.flight.plannedDepartureTime} local · ${trip.originTimeZone}` });
  const hotel = trip.destinationTimeZoneConfirmed === true ? zonedDateTimeToEpoch(trip.hotel.scheduledCheckInDate, trip.hotel.scheduledCheckInTime, trip.destinationTimeZone) : null;
  if (hotel !== null) entries.push({ epoch: hotel, title: "Booked hotel check-in", detail: `${trip.hotel.name} · ${trip.hotel.reservationStatus} · scheduled state unchanged` });
  const proposedHotel = trip.destinationTimeZoneConfirmed === true ? zonedDateTimeToEpoch(trip.hotel.proposedCheckInDate, trip.hotel.proposedCheckInTime, trip.destinationTimeZone) : null;
  if (proposedHotel !== null && (trip.hotel.proposedCheckInDate !== trip.hotel.scheduledCheckInDate || trip.hotel.proposedCheckInTime !== trip.hotel.scheduledCheckInTime)) {
    entries.push({ epoch: proposedHotel, title: "Proposed hotel check-in change", detail: "Review only · no booking change was made" });
  }
  const meeting = trip.destinationTimeZoneConfirmed === true ? zonedDateTimeToEpoch(trip.meeting.scheduledDate, trip.meeting.scheduledTime, trip.destinationTimeZone) : null;
  if (meeting !== null) entries.push({ epoch: meeting, title: trip.meeting.title, detail: `${trip.meeting.scheduledFormat === "in-person" ? "In person" : "Remote"} · ${trip.meeting.status} · scheduled state unchanged` });
  const proposedMeeting = trip.destinationTimeZoneConfirmed === true ? zonedDateTimeToEpoch(trip.meeting.proposedDate, trip.meeting.proposedTime, trip.destinationTimeZone) : null;
  if (proposedMeeting !== null && (trip.meeting.proposedDate !== trip.meeting.scheduledDate || trip.meeting.proposedTime !== trip.meeting.scheduledTime || trip.meeting.proposedFormat !== trip.meeting.scheduledFormat)) {
    entries.push({ epoch: proposedMeeting, title: "Proposed meeting change", detail: `${trip.meeting.proposedFormat === "in-person" ? "In person" : "Remote"} · review only · no calendar change was made` });
  }
  return entries.sort((a, b) => a.epoch - b.epoch);
}

function milestoneOptions(goal: LongTermGoal, currentID: string): Array<{ id: string; title: string }> {
  return [
    { id: "", title: "No prerequisite" },
    ...goal.milestones.filter((milestone) => milestone.id !== currentID).map((milestone) => ({ id: milestone.id, title: milestone.title })),
  ];
}

function changeMilestone(goal: LongTermGoal, milestoneID: string, patch: Partial<GoalMilestone>): LongTermGoal {
  return { ...goal, milestones: goal.milestones.map((milestone) => milestone.id === milestoneID ? { ...milestone, ...patch } : milestone) };
}

function goalMilestoneID(): string {
  if (typeof crypto !== "undefined" && "randomUUID" in crypto) return `milestone-${crypto.randomUUID()}`;
  return `milestone-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

function makeTripSummary(plan: TodayPlan): string {
  const trip = plan.trips[0];
  if (!trip) return "No trip planned";
  return `${trip.title} · ${dateLabel(trip.flight.plannedDepartureDate)} · ${trip.mode}`;
}

export function TripAndGoalsPanel({ plan, acceptedPlan, previousAccepted, decisions, horizon, onPlanChange, storageMode = "tab-session", otherAppHref, otherAppLabel, onOpenOtherApp }: TripAndGoalsPanelProps) {
  const [newGoalTitle, setNewGoalTitle] = useState("");
  const [newGoalKind, setNewGoalKind] = useState<GoalKind>("training");
  const [newGoalDate, setNewGoalDate] = useState("2027-12-31");

  function updateTrip(tripID: string, transform: (trip: TripPlan) => TripPlan, reason: string) {
    onPlanChange({ ...plan, trips: plan.trips.map((trip) => trip.id === tripID ? transform(trip) : trip) }, reason);
  }

  function updateGoal(goalID: string, transform: (goal: LongTermGoal) => LongTermGoal, reason: string) {
    onPlanChange({ ...plan, longTermGoals: plan.longTermGoals.map((goal) => goal.id === goalID ? transform(goal) : goal) }, reason);
  }

  function addTrip(mode: "personal" | "business") {
    onPlanChange({ ...plan, trips: [...plan.trips, createTrip(mode)] }, `Added a ${mode} trip to the shared plan.`);
  }

  function addGoal() {
    const goal = createLongTermGoal(newGoalKind, newGoalTitle, newGoalDate);
    onPlanChange({ ...plan, longTermGoals: [...plan.longTermGoals, goal] }, `Added the ${newGoalKind} goal “${goal.title}” with an owner-entered next step.`);
    setNewGoalTitle("");
  }

  function addMilestone(goal: LongTermGoal) {
    const date = goal.targetDate;
    const milestone: GoalMilestone = { id: goalMilestoneID(), title: "New dated task", date, prerequisiteId: null, done: false };
    updateGoal(goal.id, (current) => ({ ...current, milestones: [...current.milestones, milestone] }), `Added a dated task to “${goal.title}.”`);
  }

  function addFollowUp(trip: TripPlan) {
    updateTrip(trip.id, (current) => ({ ...current, followUp: { ...current.followUp, taskAdded: true } }), `Added a proposed follow-up task for “${trip.title}.”`);
  }

  function agendaForHorizon(trip: TripPlan): { title: string; range: string; items: AgendaItem[] } {
    const departureDate = trip.flight.plannedDepartureDate;
    const weekday = new Date(departureDate + "T12:00:00.000Z").getUTCDay();
    const weekStart = addDays(departureDate, -((weekday + 6) % 7));
    const weekEnd = addDays(weekStart, 6);
    const allItems = tripAgenda(trip);
    if (horizon === "today") {
      const items = allItems.filter((item) => {
        const local = formatZonedDateTime(item.epoch, item.title === "Planned flight" ? trip.originTimeZone : trip.destinationTimeZone);
        return local?.date === departureDate;
      });
      return { title: "Daily trip prep", range: dateLabel(departureDate), items };
    }
    if (horizon === "week") {
      const items = allItems.filter((item) => {
        const isFlight = item.title === "Planned flight";
        const local = formatZonedDateTime(item.epoch, isFlight ? trip.originTimeZone : trip.destinationTimeZone);
        return Boolean(local && local.date >= weekStart && local.date <= weekEnd);
      });
      return { title: "Weekly trip agenda", range: `${dateLabel(weekStart)} – ${dateLabel(weekEnd)}`, items };
    }
    if (horizon === "month") {
      const monthly = tripFundingSummary(trip, plan.workDate);
      const detail = monthly.remainingCents === 0
        ? "Funding target met · no additional contribution schedule is needed"
        : monthly.deadlinePassed
          ? `${formatMoney(monthly.remainingCents)} still unassigned · choose a new date or revise the assumptions`
          : `${formatMoney(monthly.monthlyContributionCents)} per month · target ${formatMoney(monthly.targetCents)} · ${formatMoney(monthly.remainingCents)} remaining`;
      return { title: "This trip’s monthly funding plan", range: monthly.deadlinePassed ? `Funding date passed · ${dateLabel(trip.funding.dueDate)}` : `${monthCountLabel(monthly.monthsRemaining)} through ${dateLabel(trip.funding.dueDate)}`, items: [{ epoch: Date.parse(`${trip.funding.dueDate}T12:00:00Z`), title: "Trip fund target", detail }] };
    }
    return { title: "Annual trip preparation", range: `Trip · ${dateLabel(departureDate)}`, items: allItems };
  }

  return <section className="today-card trip-goals-panel" id="today-trip-goals" tabIndex={-1} aria-labelledby="trip-goals-title">
    <div className="today-card-heading">
      <div><p className="today-eyebrow">ONE SHARED PLAN · TRIPS · LIFE GOALS</p><h3 id="trip-goals-title">Travel and the next big step</h3></div>
      {otherAppHref && (onOpenOtherApp ? <button type="button" className="today-link-button" onClick={onOpenOtherApp}>Open the same reviewed items in {otherAppLabel ?? "the other app"}</button> : <a className="today-link-button" href={otherAppHref}>Open the same plan in {otherAppLabel ?? "the other app"}</a>)}
    </div>
    <p className="trip-goals-intro">Itineraries, meeting conflicts, follow-up tasks and dated goals use this same accepted or proposed plan in Commitments and Continuity. All example data is synthetic.</p>

    <div className="trip-goals-heading" id="today-trips-bookings" tabIndex={-1}><div><h4>Trips and bookings</h4><p>Booked facts stay visible while you review a proposed schedule.</p></div><div className="trip-add-actions"><button className="today-button secondary" type="button" onClick={() => addTrip("personal")}>Add personal trip</button><button className="today-button secondary" type="button" onClick={() => addTrip("business")}>Add work trip</button></div></div>

    {plan.trips.length === 0 && <p className="trip-empty">No trips in this plan yet. Add one to create a local itinerary and travel fund.</p>}
    {plan.trips.map((trip) => {
      const arrival = tripArrival(trip);
      const flags = tripReviewFlags(trip);
      const funding = tripFundingSummary(trip, plan.workDate);
      const agenda = agendaForHorizon(trip);
      const messageDrafts = tripMessageDrafts(trip);
      const meetingDateTime = trip.destinationTimeZoneConfirmed === true ? zonedDateTimeToEpoch(trip.meeting.scheduledDate, trip.meeting.scheduledTime, trip.destinationTimeZone) : null;
      const meetingLabel = meetingDateTime === null ? `${dateLabel(trip.meeting.scheduledDate)} ${trip.meeting.scheduledTime} destination local · ${zoneLabel(trip.destinationTimeZone, trip.destinationTimeZoneConfirmed)}` : formatZonedDateTime(meetingDateTime, trip.destinationTimeZone)?.label ?? trip.meeting.scheduledTime;
      return <article className="trip-plan-card" id={`trip-plan-${trip.id}`} tabIndex={-1} key={trip.id} aria-label={`${trip.mode} trip ${trip.title}`}>
        <div className="trip-card-heading"><div><span className="today-source-chip">{trip.mode === "business" ? "BUSINESS TRIP" : "PERSONAL TRIP"}</span><h5>{trip.title}</h5></div><select aria-label={`${trip.title} mode`} value={trip.mode} onChange={(event) => updateTrip(trip.id, (current) => ({ ...current, mode: event.currentTarget.value as TripPlan["mode"] }), `Changed “${trip.title}” to a ${event.currentTarget.value} trip.`)}><option value="personal">Personal</option><option value="business">Business</option></select></div>

        <div className="trip-edit-grid">
          <label className="today-field"><span>Trip name</span><input maxLength={100} value={trip.title} onChange={(event) => updateTrip(trip.id, (current) => ({ ...current, title: event.currentTarget.value || "Trip" }), "Edited a trip name.")} /></label>
          <label className="today-field"><span>Origin</span><input maxLength={100} value={trip.origin} onChange={(event) => updateTrip(trip.id, (current) => ({ ...current, origin: event.currentTarget.value || "Origin", originTimeZoneConfirmed: false }), `Edited the origin for “${trip.title}.” Confirm its time zone again.`)} /></label>
          <label className="today-field"><span>Destination</span><input maxLength={100} value={trip.destination} onChange={(event) => updateTrip(trip.id, (current) => ({ ...current, destination: event.currentTarget.value || "Destination", destinationTimeZoneConfirmed: false }), `Edited the destination for “${trip.title}.” Confirm its time zone again.`)} /></label>
        </div>

        <div className="trip-time-zone-section">
          <div><strong>Local time zones</strong><p>Choose valid IANA zones directly. BHG does not guess a zone from the city name or use a network lookup.</p></div>
          <div className="trip-edit-grid">
            <label className="today-field"><span>Origin IANA time zone</span><select aria-label={`${trip.title} origin IANA time zone`} value={trip.originTimeZone} onChange={(event) => { const value = event.currentTarget.value; updateTrip(trip.id, (current) => ({ ...current, originTimeZone: value, originTimeZoneConfirmed: Boolean(value) }), value ? `Selected ${value} as the origin time zone for “${trip.title}.”` : `Cleared the origin time zone for “${trip.title}.”`); }}><option value="">Choose a time zone</option>{timeZoneOptions(trip.originTimeZone).map((zone) => <option key={zone} value={zone}>{zone}</option>)}</select><small>{trip.originTimeZoneConfirmed ? "Confirmed selection · check that it matches the origin city." : trip.originTimeZone ? "Unconfirmed example or saved value · confirm it matches the origin city." : "Choose an IANA zone before BHG calculates arrival or conflicts."}</small>{trip.originTimeZone && trip.originTimeZoneConfirmed !== true && <button className="today-link-button trip-zone-confirm" type="button" onClick={() => updateTrip(trip.id, (current) => ({ ...current, originTimeZoneConfirmed: true }), `Confirmed ${trip.originTimeZone} as the origin time zone for “${trip.title}.”`)}>Confirm {trip.originTimeZone} for {trip.origin || "origin"}</button>}</label>
            <label className="today-field"><span>Destination IANA time zone</span><select aria-label={`${trip.title} destination IANA time zone`} value={trip.destinationTimeZone} onChange={(event) => { const value = event.currentTarget.value; updateTrip(trip.id, (current) => ({ ...current, destinationTimeZone: value, destinationTimeZoneConfirmed: Boolean(value) }), value ? `Selected ${value} as the destination time zone for “${trip.title}.”` : `Cleared the destination time zone for “${trip.title}.”`); }}><option value="">Choose a time zone</option>{timeZoneOptions(trip.destinationTimeZone).map((zone) => <option key={zone} value={zone}>{zone}</option>)}</select><small>{trip.destinationTimeZoneConfirmed ? "Confirmed selection · check that it matches the destination city." : trip.destinationTimeZone ? "Unconfirmed example or saved value · confirm it matches the destination city." : "Choose an IANA zone before BHG calculates arrival or conflicts."}</small>{trip.destinationTimeZone && trip.destinationTimeZoneConfirmed !== true && <button className="today-link-button trip-zone-confirm" type="button" onClick={() => updateTrip(trip.id, (current) => ({ ...current, destinationTimeZoneConfirmed: true }), `Confirmed ${trip.destinationTimeZone} as the destination time zone for “${trip.title}.”`)}>Confirm {trip.destinationTimeZone} for {trip.destination || "destination"}</button>}</label>
          </div>
        </div>

        <div className="trip-itinerary-block">
          <div className="trip-itinerary-facts"><div><span>Booked flight · {trip.flight.reservationStatus}</span><strong>{dateLabel(trip.flight.bookedDepartureDate)} · {trip.flight.bookedDepartureTime} · {zoneLabel(trip.originTimeZone, trip.originTimeZoneConfirmed)}</strong></div><div><span>Proposed flight · local departure</span><strong>{dateLabel(trip.flight.plannedDepartureDate)} · {trip.flight.plannedDepartureTime} · {zoneLabel(trip.originTimeZone, trip.originTimeZoneConfirmed)}</strong></div><div><span>Planned destination arrival</span><strong>{arrival?.label ?? "Select and confirm both IANA zones to calculate arrival."}</strong></div><div><span>Booked hotel check-in · {trip.hotel.reservationStatus}</span><strong>{dateLabel(trip.hotel.scheduledCheckInDate)} · {trip.hotel.scheduledCheckInTime} destination local · {zoneLabel(trip.destinationTimeZone, trip.destinationTimeZoneConfirmed)}</strong></div><div><span>Scheduled meeting · {trip.meeting.status}</span><strong>{trip.meeting.title} · {meetingLabel} · {trip.meeting.scheduledFormat === "in-person" ? "in person" : "remote"}</strong></div></div>
          <div className="trip-edit-grid">
            <label className="today-field"><span>Proposed departure date</span><input type="date" value={trip.flight.plannedDepartureDate} onChange={(event) => event.currentTarget.value && updateTrip(trip.id, (current) => ({ ...current, flight: { ...current.flight, plannedDepartureDate: event.currentTarget.value } }), `Moved the planned flight for “${trip.title}.”`)} /></label>
            <label className="today-field"><span>Proposed departure time · origin local</span><input type="time" value={trip.flight.plannedDepartureTime} onChange={(event) => event.currentTarget.value && updateTrip(trip.id, (current) => ({ ...current, flight: { ...current.flight, plannedDepartureTime: event.currentTarget.value } }), `Changed the planned flight time for “${trip.title}.”`)} /></label>
            <label className="today-field"><span>Flight duration · minutes</span><input type="number" min={1} max={1440} value={trip.flight.durationMinutes} onChange={(event) => { const value = Number(event.currentTarget.value); if (Number.isSafeInteger(value) && value >= 1 && value <= 1440) updateTrip(trip.id, (current) => ({ ...current, flight: { ...current.flight, durationMinutes: value } }), `Changed the flight duration for “${trip.title}.”`); }} /></label>
          </div>
          <div className="trip-edit-grid">
            <label className="today-field"><span>Proposed hotel check-in date · destination local</span><input type="date" value={trip.hotel.proposedCheckInDate} onChange={(event) => event.currentTarget.value && updateTrip(trip.id, (current) => ({ ...current, hotel: { ...current.hotel, proposedCheckInDate: event.currentTarget.value } }), `Changed the proposed hotel check-in date for “${trip.title}.”`)} /></label>
            <label className="today-field"><span>Proposed hotel check-in time</span><input type="time" value={trip.hotel.proposedCheckInTime} onChange={(event) => event.currentTarget.value && updateTrip(trip.id, (current) => ({ ...current, hotel: { ...current.hotel, proposedCheckInTime: event.currentTarget.value } }), `Changed the proposed hotel check-in time for “${trip.title}.”`)} /></label>
            <label className="today-field"><span>Meeting · destination local</span><input maxLength={120} value={trip.meeting.title} onChange={(event) => updateTrip(trip.id, (current) => ({ ...current, meeting: { ...current.meeting, title: event.currentTarget.value || "Meeting" } }), `Edited the meeting title for “${trip.title}.”`)} /></label>
            <label className="today-field"><span>Proposed meeting date · not applied</span><input type="date" value={trip.meeting.proposedDate} onChange={(event) => event.currentTarget.value && updateTrip(trip.id, (current) => ({ ...current, meeting: { ...current.meeting, proposedDate: event.currentTarget.value } }), `Proposed a meeting date change for “${trip.title}.”`)} /></label>
            <label className="today-field"><span>Proposed meeting time</span><input type="time" value={trip.meeting.proposedTime} onChange={(event) => event.currentTarget.value && updateTrip(trip.id, (current) => ({ ...current, meeting: { ...current.meeting, proposedTime: event.currentTarget.value } }), `Proposed a meeting time change for “${trip.title}.”`)} /></label>
            <label className="today-field"><span>Proposed meeting format</span><select value={trip.meeting.proposedFormat} onChange={(event) => updateTrip(trip.id, (current) => ({ ...current, meeting: { ...current.meeting, proposedFormat: event.currentTarget.value as TripPlan["meeting"]["proposedFormat"] } }), `Proposed a meeting format change for “${trip.title}.”`)}><option value="in-person">In person</option><option value="remote">Remote</option></select></label>
          </div>
        </div>

        <div className="trip-funding-block" id={`trip-funding-${trip.id}`} tabIndex={-1}>
          <div className="trip-card-heading"><div><p className="today-eyebrow">LINKED TRIP SAVINGS GOAL</p><strong>{formatMoney(funding.targetCents)} total · {formatMoney(funding.remainingCents)} remaining</strong></div><span className="today-source-chip">MANUAL ASSUMPTIONS</span></div>
          <div className="trip-edit-grid">
            {([
              ["Fare assumption", "fareCents"],
              ["Hotel cost", "hotelCents"],
              ["Ground travel", "groundCents"],
              ["Already saved", "savedCents"],
            ] as const).map(([label, key]) => <label className="today-field" key={key}><span>{label}</span><span className="today-money-input"><span aria-hidden="true">$</span><input aria-label={`${trip.title} ${label}`} type="number" min={0} max={1000000} step="0.01" value={(trip.funding[key] / 100).toFixed(2)} onChange={(event) => { const value = Number(event.currentTarget.value); if (Number.isFinite(value) && value >= 0 && value <= 1_000_000) updateTrip(trip.id, (current) => ({ ...current, funding: { ...current.funding, [key]: Math.round(value * 100) } }), `Changed the ${label.toLowerCase()} for “${trip.title}”; the linked trip goal was recalculated.`); }} /></span></label>)}
            <label className="today-field"><span>Funding needed by</span><input type="date" value={trip.funding.dueDate} onChange={(event) => event.currentTarget.value && updateTrip(trip.id, (current) => ({ ...current, funding: { ...current.funding, dueDate: event.currentTarget.value } }), `Changed the trip fund date for “${trip.title}.”`)} /></label>
          </div>
          <p className="trip-monthly-plan">{funding.remainingCents === 0 ? <>The trip funding target is met. No additional contribution schedule is needed.</> : funding.deadlinePassed ? <>The funding date has passed. <strong>{formatMoney(funding.remainingCents)} remains unassigned.</strong> Choose a new target date or revise the assumptions before relying on a schedule.</> : <>At this assumption, set aside about <strong>{formatMoney(funding.monthlyContributionCents)} per month</strong> over {monthCountLabel(funding.monthsRemaining)}. Editing the fare updates the total and monthly amount in this itinerary and every horizon.</>}</p>
        </div>

        <div className="trip-review-block">
          <div className="trip-card-heading"><div><p className="today-eyebrow">{agenda.title.toUpperCase()}</p><strong>{agenda.range}</strong></div><span className="today-source-chip">{trip.meeting.status.toUpperCase()} · {meetingLabel}</span></div>
          {agenda.items.length > 0 ? <ol className="trip-agenda-list">{agenda.items.map((item) => <li key={`${item.epoch}-${item.title}`}><strong>{item.title}</strong><span>{item.detail}</span></li>)}</ol> : <p className="trip-muted">No dated travel item falls in this slice. The itinerary and linked goal above remain the same plan.</p>}
          {horizon === "today" && <p className="trip-muted">Prep checks: confirm the proposed departure, review the meeting conflict below, and contact the hotel only if you choose. The planned flight does not update reservations.</p>}
          {flags.length > 0 ? <div className="trip-conflicts" role="status"><strong>Needs review before accepting this plan</strong>{flags.map((flag) => <p key={flag.id}><b>{flag.title}.</b> {flag.detail}</p>)}</div> : <p className="trip-clear">No meeting or hotel check-in conflict found for the proposed arrival.</p>}
          <div className="trip-followup"><div><strong>{trip.followUp.taskAdded ? "Follow-up task proposed" : "Suggested follow-up"}</strong><span>{trip.followUp.taskTitle}</span></div><button className="today-button secondary" type="button" onClick={() => addFollowUp(trip)} disabled={trip.followUp.taskAdded}>{trip.followUp.taskAdded ? "Task in proposed plan" : "Add follow-up task"}</button></div>
          <details className="trip-message-draft"><summary>Review message drafts</summary>{messageDrafts.length > 0 ? messageDrafts.map((draft) => <div className="trip-message-draft-item" key={draft.recipient}><strong>{draft.recipient}</strong><p>{draft.body}</p></div>) : <p>No meeting or hotel message is suggested until a trip conflict needs review.</p>}<small>Draft only · BHG has not contacted the organizer, hotel or provider.</small></details>
          <p className="trip-reservation-boundary">Reservation state · flight {trip.flight.reservationStatus}; hotel {trip.hotel.reservationStatus}; calendar meeting {trip.meeting.status}. BHG only edits the proposed plan. It does not change a ticket, hotel booking or calendar event.</p>
        </div>
      </article>;
    })}

    <div className="trip-goals-heading" id="today-training-goals" tabIndex={-1}><div><h4>Training, job and annual goals</h4><p>Dated tasks and prerequisites recalculate the next action when you edit them.</p></div></div>
    <div className="goal-create-row">
      <label className="today-field"><span>Goal type</span><select value={newGoalKind} onChange={(event) => setNewGoalKind(event.currentTarget.value as GoalKind)}><option value="training">Training</option><option value="job">Job search</option><option value="annual">Annual goal</option></select></label>
      <label className="today-field"><span>Goal name</span><input maxLength={100} value={newGoalTitle} placeholder="Add a goal" onChange={(event) => setNewGoalTitle(event.currentTarget.value)} /></label>
      <label className="today-field"><span>Target date</span><input type="date" value={newGoalDate} onChange={(event) => event.currentTarget.value && setNewGoalDate(event.currentTarget.value)} /></label>
      <button className="today-button secondary" type="button" onClick={addGoal} disabled={!newGoalTitle.trim()}>Add goal</button>
    </div>
    {plan.longTermGoals.map((goal) => {
      const next = nextGoalAction(goal);
      return <article className="long-goal-card" key={goal.id}>
        <div className="trip-card-heading"><div><span className="today-source-chip">{goal.kind.toUpperCase()} · OWNER-ENTERED</span><h5>{goal.title}</h5></div><strong>Target · {dateLabel(goal.targetDate)}</strong></div>
        <div className="goal-edit-grid">
          <label className="today-field"><span>Goal name</span><input maxLength={100} value={goal.title} onChange={(event) => updateGoal(goal.id, (current) => ({ ...current, title: event.currentTarget.value || "Goal" }), "Edited a long-term goal title.")} /></label>
          <label className="today-field"><span>Goal type</span><select value={goal.kind} onChange={(event) => updateGoal(goal.id, (current) => ({ ...current, kind: event.currentTarget.value as GoalKind }), `Changed “${goal.title}” to a ${event.currentTarget.value} goal.`)}><option value="training">Training</option><option value="job">Job search</option><option value="annual">Annual goal</option></select></label>
          <label className="today-field"><span>Target date</span><input type="date" value={goal.targetDate} onChange={(event) => event.currentTarget.value && updateGoal(goal.id, (current) => ({ ...current, targetDate: event.currentTarget.value }), `Changed the deadline for “${goal.title}”; its next action was recalculated.`)} /></label>
        </div>
        <label className="today-field goal-source-field"><span>Source or reason · owner-entered/synthetic note</span><textarea maxLength={500} rows={2} value={goal.sourceNote} onChange={(event) => updateGoal(goal.id, (current) => ({ ...current, sourceNote: event.currentTarget.value }), `Updated the source note for “${goal.title}.”`)} /></label>
        <div className={`goal-next-action goal-state-${next.state}`} role="status"><span>NEXT ACTION · {next.state.toUpperCase()}</span><strong>{next.title}</strong><small>{next.date ? `${dateLabel(next.date)} · ` : ""}{next.detail}</small></div>
        <div className="goal-milestones-heading"><h6>Dated milestones and tasks</h6><button className="today-link-button" type="button" onClick={() => addMilestone(goal)}>Add milestone or task</button></div>
        <div className="goal-milestone-list">{goal.milestones.map((milestone) => <fieldset className="goal-milestone" key={milestone.id}>
          <legend><label><input type="checkbox" checked={milestone.done} onChange={(event) => updateGoal(goal.id, (current) => changeMilestone(current, milestone.id, { done: event.currentTarget.checked }), `${event.currentTarget.checked ? "Completed" : "Reopened"} “${milestone.title}” for “${goal.title}.”`)} /> Completed</label></legend>
          <label className="today-field"><span>Task</span><input maxLength={160} value={milestone.title} onChange={(event) => updateGoal(goal.id, (current) => changeMilestone(current, milestone.id, { title: event.currentTarget.value || "Dated task" }), `Edited a milestone in “${goal.title}.”`)} /></label>
          <label className="today-field"><span>Date</span><input type="date" value={milestone.date} onChange={(event) => event.currentTarget.value && updateGoal(goal.id, (current) => changeMilestone(current, milestone.id, { date: event.currentTarget.value }), `Changed a milestone date in “${goal.title}.”`)} /></label>
          <label className="today-field"><span>Prerequisite</span><select value={milestone.prerequisiteId ?? ""} onChange={(event) => updateGoal(goal.id, (current) => changeMilestone(current, milestone.id, { prerequisiteId: event.currentTarget.value || null }), `Changed a prerequisite in “${goal.title}”; its next action was recalculated.`)}>{milestoneOptions(goal, milestone.id).map((option) => <option key={option.id || "none"} value={option.id}>{option.title}</option>)}</select></label>
        </fieldset>)}</div>
      </article>;
    })}

    <details className="plan-history">
      <summary>Plan history · accepted revision and decisions</summary>
      <div className="plan-history-body">
        <p><strong>Current accepted:</strong> {acceptedPlan ? makeTripSummary(acceptedPlan) : "No accepted revision yet. The sample remains a proposal."}</p>
        <p><strong>Previous accepted revisions:</strong> {previousAccepted.length === 0 ? "None saved yet." : previousAccepted.map(makeTripSummary).join(" · ")}</p>
        {decisions.length === 0 ? <p>No accept, reject, undo or pause decisions recorded in this editing session yet.</p> : <ol>{decisions.slice(-8).reverse().map((decision, index) => <li key={`${decision.at}-${index}`}><strong>{decision.action}</strong> · {dateLabel(decision.at.slice(0, 10))} · {decision.note}</li>)}</ol>}
      </div>
    </details>
    <p className="trip-local-state">{storageMode === "protected-service" ? "Owner-verified service plan · accepted and explicitly saved proposed revisions reopen through BHG. Unsaved edits remain in memory." : storageMode === "ephemeral-handoff" ? "One-use session plan · edits remain in this page only and disappear when you leave. Nothing is saved to Continuity." : "Tab-session plan · opening the other BHG app in this same tab keeps the shared revision available. Storage remains unencrypted and disappears with the browser session."}</p>
  </section>;
}

export default TripAndGoalsPanel;
