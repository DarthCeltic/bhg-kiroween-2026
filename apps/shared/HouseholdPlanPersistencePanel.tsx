import { useEffect, useRef, useState } from "react";
import type { TodayPlan } from "./today-planning-partner";
import {
  HouseholdPlanApiError,
  readProtectedHouseholdPlan,
  sameHouseholdPlan,
  toHouseholdPlanPayload,
  verifyProtectedOwnerSession,
  writeProtectedHouseholdPlan,
  type HouseholdPlanPayload,
  type HouseholdPlanSnapshot,
} from "./household-plan-persistence";

function snapshotMatches(left: HouseholdPlanSnapshot, right: HouseholdPlanSnapshot): boolean {
  return left.owner_binding === right.owner_binding && left.store_id === right.store_id &&
    left.store_revision === right.store_revision && left.plan_revision === right.plan_revision && left.digest === right.digest;
}

function dateLabel(value: string): string {
  const date = new Date(`${value}T12:00:00.000Z`);
  if (!Number.isFinite(date.getTime())) return value;
  return new Intl.DateTimeFormat("en-US", { dateStyle: "medium", timeZone: "UTC" }).format(date);
}

function failureMessage(error: unknown): string {
  if (error instanceof HouseholdPlanApiError) return error.message;
  return "BHG could not verify protected household storage. This plan remains in this tab.";
}

export function HouseholdPlanPersistencePanel({
  plan,
  onReopen,
  onSaved,
  onOwnerSessionLost,
}: {
  plan: TodayPlan;
  onReopen: (stored: HouseholdPlanPayload) => void;
  onSaved: (stored: HouseholdPlanPayload) => void;
  onOwnerSessionLost: () => void;
}) {
  const payload = toHouseholdPlanPayload(plan);
  const [snapshot, setSnapshot] = useState<HouseholdPlanSnapshot | null>(null);
  const [replacement, setReplacement] = useState<{ snapshot: HouseholdPlanSnapshot; payload: HouseholdPlanPayload } | null>(null);
  const [busy, setBusy] = useState<"save" | "reopen" | "replace" | "">("");
  const [failure, setFailure] = useState("");
  const [notice, setNotice] = useState("");
  const [ownerSessionActive, setOwnerSessionActive] = useState(false);
  const onOwnerSessionLostRef = useRef(onOwnerSessionLost);
  onOwnerSessionLostRef.current = onOwnerSessionLost;
  const canReopen = plan.origin === "owner-entered" || plan.origin === "empty" || plan.origin === "legacy-unknown";
  const currentMatchesProtected = sameHouseholdPlan(payload, snapshot?.plan);
  const storageLabel = snapshot
    ? failure
      ? `Protected BHG record last verified · revision ${snapshot.plan_revision || "none"}; current request unavailable`
      : snapshot.plan
        ? currentMatchesProtected
          ? `BHG protected store · plan revision ${snapshot.plan_revision} · readback verified`
          : `BHG plan revision ${snapshot.plan_revision} last verified · newer edits are in ${ownerSessionActive ? "owner-session memory" : "this tab"}`
        : "BHG protected store reached · no household plan saved yet"
    : "This tab only · protected BHG storage not yet verified";

  useEffect(() => {
    if (!ownerSessionActive) return;
    let mounted = true;
    let checking = false;

    async function checkOwnerSession() {
      if (!mounted || checking) return;
      checking = true;
      let verified = false;
      try {
        verified = await verifyProtectedOwnerSession();
      } catch {
        verified = false;
      } finally {
        checking = false;
      }
      if (mounted && !verified) {
        setOwnerSessionActive(false);
        setSnapshot(null);
        setReplacement(null);
        setFailure("");
        setNotice("The packaged BHG owner session ended or could not be verified. Protected household fields were cleared from this tab.");
        onOwnerSessionLostRef.current();
      }
    }

    const refreshWhenVisible = () => {
      if (document.visibilityState !== "hidden") void checkOwnerSession();
    };
    const timer = window.setInterval(() => void checkOwnerSession(), 5_000);
    window.addEventListener("focus", refreshWhenVisible);
    document.addEventListener("visibilitychange", refreshWhenVisible);
    void checkOwnerSession();

    return () => {
      mounted = false;
      window.clearInterval(timer);
      window.removeEventListener("focus", refreshWhenVisible);
      document.removeEventListener("visibilitychange", refreshWhenVisible);
    };
  }, [ownerSessionActive]);

  function handleFailure(error: unknown) {
    setFailure(failureMessage(error));
    if (!ownerSessionActive) {
      setSnapshot(null);
      return;
    }
    if (error instanceof HouseholdPlanApiError && error.kind === "owner-session") {
      setOwnerSessionActive(false);
      setSnapshot(null);
      setReplacement(null);
      setNotice("The packaged BHG owner session ended. Protected household fields were cleared from this tab.");
      onOwnerSessionLostRef.current();
    }
  }

  async function reopen() {
    setBusy("reopen");
    setFailure("");
    setNotice("");
    setReplacement(null);
    try {
      const current = await readProtectedHouseholdPlan();
      setSnapshot(current);
      if (!current.plan) {
        setNotice("BHG protected storage is available for this owner, but it has no saved household plan yet.");
        return;
      }
      if (!canReopen) {
        setNotice("Start your own plan or clear the example before reopening. The example remains unchanged.");
        return;
      }
      onReopen(current.plan);
      setOwnerSessionActive(true);
      setNotice(`Reopened the household plan for ${dateLabel(current.plan.work_date)}. Trip, savings, career, and appointment fields in this tab were left as they were.`);
    } catch (error) {
      handleFailure(error);
    } finally {
      setBusy("");
    }
  }

  async function saveWithSnapshot(expected: HouseholdPlanSnapshot, nextPayload: HouseholdPlanPayload) {
    const result = await writeProtectedHouseholdPlan(nextPayload, expected);
    setSnapshot(result.snapshot);
    setReplacement(null);
    setFailure("");
    onSaved(nextPayload);
    setOwnerSessionActive(true);
    setNotice(`Saved the dated household fields to BHG and verified the readback receipt for plan revision ${result.snapshot.plan_revision}. Broader planning fields remain in this tab.`);
  }

  async function save() {
    if (!payload) return;
    setBusy("save");
    setFailure("");
    setNotice("");
    setReplacement(null);
    try {
      const current = await readProtectedHouseholdPlan();
      setSnapshot(current);
      if (current.plan && sameHouseholdPlan(current.plan, payload)) {
        onSaved(payload);
        setOwnerSessionActive(true);
        setNotice(`These household fields already match BHG plan revision ${current.plan_revision}.`);
        return;
      }
      if (current.plan) {
        setReplacement({ snapshot: current, payload });
        setNotice(`A different protected household plan exists for ${dateLabel(current.plan.work_date)} at revision ${current.plan_revision}. Review before replacing it.`);
        return;
      }
      await saveWithSnapshot(current, payload);
    } catch (error) {
      handleFailure(error);
    } finally {
      setBusy("");
    }
  }

  async function replace() {
    if (!replacement || !payload) return;
    const pending = replacement;
    if (!sameHouseholdPlan(payload, pending.payload)) {
      setReplacement(null);
      setNotice("The household fields changed after the replacement review. Choose Save again to review the current version.");
      return;
    }
    setBusy("replace");
    setFailure("");
    setNotice("");
    try {
      const current = await readProtectedHouseholdPlan();
      setSnapshot(current);
      if (!snapshotMatches(current, pending.snapshot)) {
        setReplacement(null);
        setNotice("The protected record changed after your review. Reopen it before replacing it.");
        return;
      }
      await saveWithSnapshot(current, pending.payload);
    } catch (error) {
      handleFailure(error);
    } finally {
      setBusy("");
    }
  }

  return <section className="today-card today-household-persistence" aria-labelledby="household-plan-storage-title">
    <div className="today-card-heading">
      <div><p className="today-eyebrow">SAVE AND REOPEN</p><h3 id="household-plan-storage-title">Household plan storage</h3></div>
      <span className="today-source-chip">{storageLabel}</span>
    </div>
    <p>Save stores only the work date, household task, weekly shift, and dated handoff through the packaged BHG owner broker. Your trip, savings, career, appointment, and weather plan stays in this tab.</p>
    <div className="today-household-storage-actions">
      <button type="button" className="today-button secondary" onClick={reopen} disabled={busy !== "" || !canReopen} title={!canReopen ? "Start your own plan or clear the example before reopening protected household fields." : undefined}>{busy === "reopen" ? "Checking BHG…" : "Reopen from BHG"}</button>
      <button type="button" className="today-button primary" onClick={save} disabled={busy !== "" || payload === null} title={payload ? undefined : "Start your own plan and enter a dated household task, shift, or handoff."}>{busy === "save" ? "Checking BHG…" : "Save to BHG"}</button>
    </div>
    {!payload && <p className="today-household-storage-help">Start your own plan and enter a dated household task, valid weekly shift, or complete handoff before saving. Synthetic example data is never written to protected storage.</p>}
    {replacement && <div className="today-household-replacement" role="group" aria-label="Replace protected household plan">
      <p><strong>Replace the existing BHG household plan?</strong> Only the four typed household fields listed above will change. BHG will check the current store revision again before writing.</p>
      <button type="button" className="today-button primary" onClick={replace} disabled={busy !== ""}>{busy === "replace" ? "Rechecking BHG…" : "Replace the protected household plan"}</button>
      <button type="button" className="today-button quiet" onClick={() => setReplacement(null)} disabled={busy !== ""}>Keep the saved plan</button>
    </div>}
    {failure && <p className="today-household-storage-warning" role="status">{failure}</p>}
    {notice && <p className="today-household-storage-notice" role="status">{notice}</p>}
  </section>;
}

export default HouseholdPlanPersistencePanel;
