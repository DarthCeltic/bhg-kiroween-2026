import { useState } from "react";
import { getBHGWorkbenchHref } from "../../shared/BrandIdentity";
import {
  clearSyntheticJudgeCase,
  readSyntheticJudgeCase,
  resolveSyntheticJudgeCaseId,
  writeSyntheticJudgeCase,
  type SyntheticJudgeCase,
  type SyntheticJudgeContinuityState,
} from "../../shared/synthetic-judge-case";
import "./continuity-workshop-correction-preview.css";

const SYNTHETIC_HOURS = 4;

function formatSyntheticUSD(cents: number): string {
  return `USD ${Math.floor(cents / 100)}.${(cents % 100).toString().padStart(2, "0")}`;
}

export const WORKSHOP_EVENT_FIXTURE = Object.freeze({
  eventTime: "Thursday, November 19, 2026 at 4:00 p.m. ET",
  mileage: 12,
  originalEntrance: "North entrance" as const,
  sourceV1: "fixture://continuity/workshop-arrival-plan/v1",
  sourceV2: "fixture://continuity/workshop-arrival-plan/v2",
});

export type WorkshopEntranceState = SyntheticJudgeContinuityState;

export function initialWorkshopEntranceState(): WorkshopEntranceState {
  return { entranceVersion: 1, entrance: WORKSHOP_EVENT_FIXTURE.originalEntrance };
}

export function applyWorkshopEntranceCorrection(state: WorkshopEntranceState, proposedEntrance: string): WorkshopEntranceState {
  const entrance = proposedEntrance.trim();
  if (state.entranceVersion !== 1 || state.entrance !== "North entrance" || !["East service entrance", "South service entrance"].includes(entrance)) return state;
  return { entranceVersion: 2, entrance: entrance as WorkshopEntranceState["entrance"], previousEntrance: "North entrance" };
}

function commitmentsJudgeHref(): string {
  const route = getBHGWorkbenchHref("commitments");
  const target = typeof window === "undefined" ? new URL(route, "http://localhost") : new URL(route, window.location.href);
  target.searchParams.set("view", "workbench");
  target.searchParams.set("mode", "synthetic-preview");
  target.searchParams.set("demo", "documents-watch");
  target.searchParams.set("case_id", resolveSyntheticJudgeCaseId("") ?? "northstar-workshop-001");
  return typeof window === "undefined" ? `${target.pathname}${target.search}` : target.toString();
}

function loadJudgeCase(): { item: SyntheticJudgeCase; error: string } {
  try {
    const caseID = resolveSyntheticJudgeCaseId(window.location.search);
    if (!caseID) throw new Error("This link does not identify the fixed synthetic judge case.");
    return { item: readSyntheticJudgeCase(), error: "" };
  } catch (cause) {
    return {
      item: {
        schemaVersion: 1,
        caseId: "northstar-workshop-001",
        commitments: {
          step: "intro", connected: false, importedVersions: [], proposedRateCents: 10_000,
          dependentApproval: "not-created", unrelatedApproval: "current", correctedApproval: "not-approved",
        },
        continuity: initialWorkshopEntranceState(),
      },
      error: cause instanceof Error ? cause.message : "The browser-profile judge case could not be read.",
    };
  }
}

export default function ContinuityWorkshopCorrectionPreview() {
  const [loadedCase] = useState(loadJudgeCase);
  const [judgeCase, setJudgeCase] = useState(loadedCase.item);
  const [storageError, setStorageError] = useState(loadedCase.error);
  const [proposedEntrance, setProposedEntrance] = useState("East service entrance");
  const [notice, setNotice] = useState("");
  const rateCents = judgeCase.commitments.proposedRateCents;
  const state = judgeCase.continuity;
  const totalCents = rateCents * SYNTHETIC_HOURS;
  const corrected = state.entranceVersion === 2;

  function applyCorrection() {
    const next = applyWorkshopEntranceCorrection(state, proposedEntrance);
    if (next === state) {
      setNotice("Choose a different entrance from the synthetic list before applying the correction.");
      return;
    }
    try {
      const latest = readSyntheticJudgeCase();
      const updated = { ...latest, continuity: next };
      writeSyntheticJudgeCase(updated);
      setJudgeCase(updated);
      setStorageError("");
      setNotice("Saved the entrance correction in the shared browser-profile case. Time, mileage, and invoice remain unchanged.");
    } catch (cause) {
      setStorageError(cause instanceof Error ? cause.message : "The browser-profile judge case could not be saved.");
    }
  }

  function resetJudgeCase() {
    try {
      clearSyntheticJudgeCase();
      const fresh = loadedCase.item.schemaVersion === 1 ? {
        ...loadedCase.item,
        commitments: {
          step: "intro" as const, connected: false, importedVersions: [] as Array<"v1" | "v2">,
          proposedRateCents: 10_000, dependentApproval: "not-created" as const,
          unrelatedApproval: "current" as const, correctedApproval: "not-approved" as const,
        },
        continuity: initialWorkshopEntranceState(),
      } : loadedCase.item;
      setJudgeCase(fresh);
      setProposedEntrance("East service entrance");
      setStorageError("");
      setNotice("Cleared the fixed shared judge case from this browser profile. The separate fixed Continuity note was left as-is.");
    } catch {
      setStorageError("This browser profile did not allow the shared synthetic judge case to be cleared.");
    }
  }

  return <section className="csp-card cwc-card" aria-labelledby="cwc-title">
    <p className="cw-eyebrow">CONTINUITY · INDEPENDENT SOURCE CORRECTION</p>
    <h2 id="cwc-title">Change the entrance. Keep the appointment and invoice.</h2>
    <p className="cwc-disclosure">Original synthetic workshop plan. This fixed case is shared by Commitments and Continuity in this browser profile; it does not use the protected service.</p>
    {storageError && <p className="cwc-notice" role="alert">{storageError} The stored value was left untouched; this run cannot claim browser-profile reopening.</p>}
    <details className="cwc-source" open>
      <summary>{corrected ? "Inspect the current entrance source · V2" : "Inspect the current entrance source · V1"}</summary>
      <p>{corrected ? WORKSHOP_EVENT_FIXTURE.sourceV2 : WORKSHOP_EVENT_FIXTURE.sourceV1}</p>
      <blockquote>The workshop is Thursday at 4:00 p.m. ET. Arrival is through the {state.entrance.toLowerCase()}.</blockquote>
    </details>
    <div className="cwc-input-row">
      <label htmlFor="cwc-entrance">Corrected entrance</label>
      <select id="cwc-entrance" value={corrected ? state.entrance : proposedEntrance} onChange={(event) => setProposedEntrance(event.target.value)} disabled={corrected || Boolean(storageError)}>
        <option>East service entrance</option>
        <option>South service entrance</option>
      </select>
      <button className="cw-button primary" type="button" onClick={applyCorrection} disabled={corrected || Boolean(storageError)}>Apply entrance correction</button>
    </div>
    {notice && <p className="cwc-notice" role="status">{notice}</p>}
    {corrected && <div className="cwc-history" aria-label="Entrance source history">
      <p><strong>V1</strong> · {state.previousEntrance} · {WORKSHOP_EVENT_FIXTURE.sourceV1}</p>
      <p><strong>V2</strong> · {state.entrance} · {WORKSHOP_EVENT_FIXTURE.sourceV2}</p>
    </div>}
    <dl className="cwc-invariants">
      <div><dt>Shared case</dt><dd><code>{judgeCase.caseId}</code> · {judgeCase.commitments.step === "intro" ? "ready to begin" : "reopened by case ID"}</dd></div>
      <div><dt>Event time</dt><dd>{WORKSHOP_EVENT_FIXTURE.eventTime} · unchanged</dd></div>
      <div><dt>Mileage record</dt><dd>{WORKSHOP_EVENT_FIXTURE.mileage} miles · unchanged</dd></div>
      <div><dt>Commitments rate source</dt><dd>{SYNTHETIC_HOURS} hours × {formatSyntheticUSD(rateCents)} = {formatSyntheticUSD(totalCents)}</dd></div>
      <div><dt>Invoice</dt><dd>{formatSyntheticUSD(totalCents)} draft preview · unchanged · not created or sent</dd></div>
    </dl>
    <p className="cwc-disclosure">The entrance correction changes only the fixed synthetic entrance. Rate and approvals remain in the same case. Storage scope: this browser profile's localStorage, shared by the two same-origin apps; not BHG service storage or Windows protected state.</p>
    <div className="cwc-actions">
      <a className="cw-button secondary cwc-app-link" href={commitmentsJudgeHref()}>Reopen this case in Commitments</a>
      <button className="cw-button quiet" type="button" onClick={() => window.location.reload()}>Reload and reopen this case</button>
      <button className="cw-button quiet" type="button" onClick={resetJudgeCase}>Reset shared judge case</button>
    </div>
  </section>;
}
