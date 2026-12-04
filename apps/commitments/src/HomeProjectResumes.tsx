import { useEffect, useState } from "react";
import {
  readSyntheticJudgeCase,
  SYNTHETIC_JUDGE_CASE_STORAGE_KEY,
  type SyntheticJudgeCase,
} from "../../shared/synthetic-judge-case";
import {
  DEFAULT_SYNTHETIC_TRIP_ID,
  formatMoney,
  readTodayPlanningState,
  TODAY_PLAN_CHANGE_EVENT,
  type TodayPlan,
  type TodayPlanningState,
} from "../../shared/today-planning-partner";
import { buildSyntheticPaperlessV2, formatSyntheticUSD, syntheticPaperlessFixture } from "./SyntheticPaperlessPreview";

export type ProjectResumeItem =
  | {
      kind: "agreement";
      id: string;
      title: string;
      lastDecision: string;
      whatChanged: string;
      citation: { uri: string; quote: string } | null;
      storageScope: "Browser-profile sample";
    }
  | {
      kind: "trip";
      id: string;
      title: string;
      lastDecision: string;
      whatChanged: string;
      storageScope: "Browser-tab sample";
    };

export type ProjectResumeSnapshot = { items: ProjectResumeItem[]; error: string };

type ReadOnlyStorage = Pick<Storage, "getItem">;

function caseSummary(item: SyntheticJudgeCase): ProjectResumeItem {
  const { commitments } = item;
  const hasV1 = commitments.importedVersions.includes("v1");
  const hasV2 = commitments.importedVersions.includes("v2");
  let lastDecision = "Opened the synthetic agreement sample; no approval has been recorded.";
  if (commitments.step === "disconnected") {
    lastDecision = commitments.correctedApproval === "approved"
      ? "Disconnected the sample; its corrected V2 receipt remains saved."
      : "Disconnected the synthetic sample; no corrected approval was recorded.";
  } else if (commitments.correctedApproval === "approved") {
    lastDecision = "Approved the corrected synthetic V2 draft; the previous V1 approval is stale.";
  } else if (commitments.step === "corrected-draft") {
    lastDecision = "Prepared a corrected V2 draft; it is still awaiting approval.";
  } else if (commitments.dependentApproval === "stale") {
    lastDecision = "Imported V2; its change made the earlier V1 approval stale.";
  } else if (hasV1) {
    lastDecision = "Reviewed the original synthetic V1 agreement.";
  }

  const originalTotal = formatSyntheticUSD(10_000 * 4);
  const whatChanged = hasV2
    ? `V2 changed the rate from ${formatSyntheticUSD(10_000)} to ${formatSyntheticUSD(commitments.proposedRateCents)} per hour for four hours (${originalTotal} to ${formatSyntheticUSD(commitments.proposedRateCents * 4)}). The V1 dependent approval is ${commitments.dependentApproval}.`
    : hasV1
      ? "V1 is the only imported version; no amendment has been recorded."
      : "No agreement version has been imported yet.";
  const citation = hasV2
    ? {
        uri: `fixture://paperless/${syntheticPaperlessFixture.documentID}/v2`,
        quote: buildSyntheticPaperlessV2(commitments.proposedRateCents).quote,
      }
    : hasV1
      ? {
          uri: `fixture://paperless/${syntheticPaperlessFixture.documentID}/v1`,
          quote: syntheticPaperlessFixture.versions.v1.quote,
        }
      : null;

  return {
    kind: "agreement",
    id: item.caseId,
    title: "Northstar workshop agreement",
    lastDecision,
    whatChanged,
    citation,
    storageScope: "Browser-profile sample",
  };
}

function tripByID(plan: TodayPlan | null | undefined) {
  return plan?.trips.find((trip) => trip.id === DEFAULT_SYNTHETIC_TRIP_ID) ?? null;
}

function dateAndTime(date: string, time: string): string {
  const parsed = new Date(`${date}T12:00:00.000Z`);
  const label = Number.isNaN(parsed.getTime())
    ? date
    : new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric", year: "numeric", timeZone: "UTC" }).format(parsed);
  return `${label} at ${time}`;
}

function tripChanges(previous: TodayPlan | null, current: TodayPlan): string {
  const previousTrip = tripByID(previous);
  const currentTrip = tripByID(current);
  if (!currentTrip) return "No accepted trip details are available.";
  if (!previousTrip) return "This is the first accepted revision; no earlier revision is available to compare.";
  const changes: string[] = [];
  if (previousTrip.flight.plannedDepartureDate !== currentTrip.flight.plannedDepartureDate ||
      previousTrip.flight.plannedDepartureTime !== currentTrip.flight.plannedDepartureTime) {
    changes.push(`Departure ${dateAndTime(previousTrip.flight.plannedDepartureDate, previousTrip.flight.plannedDepartureTime)} → ${dateAndTime(currentTrip.flight.plannedDepartureDate, currentTrip.flight.plannedDepartureTime)}`);
  }
  if (previousTrip.meeting.proposedDate !== currentTrip.meeting.proposedDate ||
      previousTrip.meeting.proposedTime !== currentTrip.meeting.proposedTime) {
    changes.push(`Proposed meeting ${dateAndTime(previousTrip.meeting.proposedDate, previousTrip.meeting.proposedTime)} → ${dateAndTime(currentTrip.meeting.proposedDate, currentTrip.meeting.proposedTime)}`);
  }
  if (previousTrip.hotel.proposedCheckInDate !== currentTrip.hotel.proposedCheckInDate ||
      previousTrip.hotel.proposedCheckInTime !== currentTrip.hotel.proposedCheckInTime) {
    changes.push(`Proposed hotel check-in ${dateAndTime(previousTrip.hotel.proposedCheckInDate, previousTrip.hotel.proposedCheckInTime)} → ${dateAndTime(currentTrip.hotel.proposedCheckInDate, currentTrip.hotel.proposedCheckInTime)}`);
  }
  if (previousTrip.funding.fareCents !== currentTrip.funding.fareCents) {
    changes.push(`Fare assumption ${formatMoney(previousTrip.funding.fareCents)} → ${formatMoney(currentTrip.funding.fareCents)}`);
  }
  if (previousTrip.funding.hotelCents !== currentTrip.funding.hotelCents) {
    changes.push(`Hotel assumption ${formatMoney(previousTrip.funding.hotelCents)} → ${formatMoney(currentTrip.funding.hotelCents)}`);
  }
  return changes.length > 0 ? changes.join(" · ") : "No trip timing or fare changes from the previous accepted revision.";
}

function tripSummary(state: TodayPlanningState): ProjectResumeItem | null {
  const current = state.accepted;
  const trip = tripByID(current);
  if (!current || current.origin !== "synthetic-example" || !trip) return null;
  const previous = [...state.previousAccepted].reverse().find((candidate) => tripByID(candidate) !== null) ?? null;
  const decision = [...state.decisions].reverse().find((entry) => ["accepted", "rejected", "undo"].includes(entry.action));
  const decisionName = decision?.action === "rejected" ? "Rejected" : decision?.action === "undo" ? "Restored" : "Accepted";
  return {
    kind: "trip",
    id: trip.id,
    title: "New York client meeting",
    lastDecision: decision ? `${decisionName} the plan · ${decision.note}` : "Accepted the synthetic trip plan.",
    whatChanged: tripChanges(previous, current),
    storageScope: "Browser-tab sample",
  };
}

export function readProjectResumeSnapshot(
  localStorage: ReadOnlyStorage | null,
  sessionStorage: ReadOnlyStorage | null,
): ProjectResumeSnapshot {
  const items: ProjectResumeItem[] = [];
  const errors: string[] = [];

  if (!localStorage) errors.push("Browser-profile sample storage is unavailable; agreement history was not read.");
  if (!sessionStorage) errors.push("Tab-session sample storage is unavailable; trip history was not read.");

  if (localStorage) {
    try {
      if (localStorage.getItem(SYNTHETIC_JUDGE_CASE_STORAGE_KEY) !== null) {
        items.push(caseSummary(readSyntheticJudgeCase(localStorage)));
      }
    } catch (cause) {
      errors.push(cause instanceof Error ? cause.message : "The saved synthetic agreement could not be read.");
    }
  }

  if (sessionStorage) {
    const read = readTodayPlanningState(sessionStorage);
    if (read.error) errors.push(read.error);
    if (read.state) {
      const trip = tripSummary(read.state);
      if (trip) items.push(trip);
    }
  }

  return { items, error: errors.join(" ") };
}

function readBrowserSnapshot(): ProjectResumeSnapshot {
  if (typeof window === "undefined") return { items: [], error: "" };
  let local: Storage | null = null;
  let session: Storage | null = null;
  try { local = window.localStorage; } catch { /* A blocked profile store is reported as an empty sample view. */ }
  try { session = window.sessionStorage; } catch { /* A blocked tab store is reported as an empty sample view. */ }
  return readProjectResumeSnapshot(local, session);
}

export function HomeProjectResumesView({
  snapshot,
  agreementHref,
  onOpenTripPlan,
}: {
  snapshot: ProjectResumeSnapshot;
  agreementHref: string;
  onOpenTripPlan: (tripID?: string) => void;
}) {
  return (
    <section className="wb-project-resumes" aria-labelledby="wb-project-resumes-title">
      <header className="wb-project-resumes-heading">
        <div><span className="wb-overline">RETURNING TO A SAMPLE</span><h2 id="wb-project-resumes-title">Project decisions</h2></div>
        <div className="wb-project-resumes-heading-actions">
          <span className="wb-synthetic-label">SYNTHETIC ONLY</span>
          {!snapshot.items.some((item) => item.kind === "trip") && <button className="wb-button secondary" type="button" onClick={() => onOpenTripPlan()}>Open trip sample in Plans</button>}
        </div>
      </header>
      {snapshot.items.length === 0 ? (
        <div className="wb-project-resumes-empty">
          <p>No saved synthetic project decisions in this browser profile or tab yet.</p>
          <span>Start the agreement example or review and accept the trip sample to create a resume here. Owner and provider data are not shown.</span>
          {snapshot.error && <p className="wb-fineprint" role="status">{snapshot.error}</p>}
        </div>
      ) : (
        <div className="wb-project-resumes-grid">
          {snapshot.items.map((item) => item.kind === "agreement" ? (
            <article className="wb-project-resume" key={`${item.kind}:${item.id}`}>
              <span className="wb-project-resume-scope">{item.storageScope} · {item.id}</span>
              <h3>{item.title}</h3>
              <p><strong>Last decision</strong> · {item.lastDecision}</p>
              <p><strong>What changed</strong> · {item.whatChanged}</p>
              {item.citation ? <details className="wb-project-resume-citation"><summary>Open the recorded passage</summary><code>{item.citation.uri}</code><blockquote>{item.citation.quote}</blockquote></details> : <p className="wb-fineprint">No source passage has been recorded yet.</p>}
              <a className="wb-button secondary" href={agreementHref}>Resume Northstar review <span aria-hidden="true">→</span></a>
            </article>
          ) : (
            <article className="wb-project-resume" key={`${item.kind}:${item.id}`}>
              <span className="wb-project-resume-scope">{item.storageScope} · {item.id}</span>
              <h3>{item.title}</h3>
              <p><strong>Last decision</strong> · {item.lastDecision}</p>
              <p><strong>What changed</strong> · {item.whatChanged}</p>
              <p className="wb-fineprint">This is a separate synthetic trip plan. It has no provider citation or booking action.</p>
              <button className="wb-button secondary" type="button" aria-label={`Open trip and goals for ${item.title}`} onClick={() => onOpenTripPlan(item.id)}>Open trip and goals <span aria-hidden="true">→</span></button>
            </article>
          ))}
        </div>
      )}
      {snapshot.items.length > 0 && snapshot.error && <p className="wb-fineprint" role="status">{snapshot.error}</p>}
    </section>
  );
}

export function HomeProjectResumes({
  agreementHref,
  onOpenTripPlan,
}: {
  agreementHref: string;
  onOpenTripPlan: (tripID?: string) => void;
}) {
  const [snapshot, setSnapshot] = useState(readBrowserSnapshot);
  useEffect(() => {
    const refresh = () => setSnapshot(readBrowserSnapshot());
    window.addEventListener(TODAY_PLAN_CHANGE_EVENT, refresh);
    window.addEventListener("storage", refresh);
    window.addEventListener("pageshow", refresh);
    window.addEventListener("focus", refresh);
    return () => {
      window.removeEventListener(TODAY_PLAN_CHANGE_EVENT, refresh);
      window.removeEventListener("storage", refresh);
      window.removeEventListener("pageshow", refresh);
      window.removeEventListener("focus", refresh);
    };
  }, []);
  return <HomeProjectResumesView snapshot={snapshot} agreementHref={agreementHref} onOpenTripPlan={onOpenTripPlan} />;
}
