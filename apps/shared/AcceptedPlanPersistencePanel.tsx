import { useEffect, useId, useRef, useState } from "react";
import type { ManualProgressEvent, PlanningDecision, TodayPlan, TodayPlanSourceReference } from "./today-planning-partner";
import {
  AcceptedPlanApiError,
  forgetProtectedAcceptedPlan,
  isAcceptedPlanPayload,
  isAcceptedPlanSnapshot,
  readProtectedAcceptedPlan,
  readProtectedAcceptedPlanSourceOptions,
  toAcceptedPlanPayload,
  verifyProtectedOwnerSession,
  writeProtectedAcceptedPlan,
  writeProtectedAcceptedPlanProposal,
  type AcceptedPlanProposalPayload,
  type AcceptedPlanPayload,
  type AcceptedPlanSnapshot,
  type AcceptedPlanSourceOptions,
} from "./accepted-plan-persistence";

function snapshotMatches(left: AcceptedPlanSnapshot, right: AcceptedPlanSnapshot): boolean {
  return left.owner_binding === right.owner_binding && left.store_id === right.store_id &&
    left.store_revision === right.store_revision && left.plan_revision === right.plan_revision && left.digest === right.digest;
}

function failureMessage(error: unknown): string {
  if (error instanceof AcceptedPlanApiError) return error.message;
  return "BHG could not verify protected accepted-plan storage. The current tab state was left as it was.";
}

export function AcceptedPlanPersistencePanel({
  acceptedPlan,
  draftPlan,
  proposalReason,
  progressEvents,
  decisions,
  autoReopen = false,
  onReopen,
  onReopenProposal,
  onSaved,
  onProposalSaved,
  onOwnerSessionLost,
  onAttachSourceReference,
}: {
  acceptedPlan: TodayPlan | null;
  draftPlan: TodayPlan | null;
  proposalReason: string;
  progressEvents: ManualProgressEvent[];
  decisions: PlanningDecision[];
  autoReopen?: boolean;
  onReopen: (snapshot: AcceptedPlanSnapshot) => void;
  onReopenProposal: (snapshot: AcceptedPlanSnapshot) => void;
  onSaved: (stored: AcceptedPlanPayload) => void;
  onProposalSaved: () => void;
  onOwnerSessionLost: () => void;
  onAttachSourceReference: (reference: TodayPlanSourceReference) => void;
}) {
  const sourceOptionsHeadingID = useId();
  const payload = toAcceptedPlanPayload(acceptedPlan, progressEvents, decisions);
  const draftPayload = toAcceptedPlanPayload(draftPlan, progressEvents, decisions);
  const [snapshot, setSnapshot] = useState<AcceptedPlanSnapshot | null>(null);
  const [replacement, setReplacement] = useState<{ snapshot: AcceptedPlanSnapshot; payload: AcceptedPlanPayload } | null>(null);
  const [proposalReplacement, setProposalReplacement] = useState<{ snapshot: AcceptedPlanSnapshot; payload: AcceptedPlanProposalPayload; draft: AcceptedPlanPayload; reason: string } | null>(null);
  const [busy, setBusy] = useState<"save" | "reopen" | "replace" | "forget" | "save-proposal" | "reopen-proposal" | "replace-proposal" | "">("");
  const [failure, setFailure] = useState("");
  const [notice, setNotice] = useState("");
  const [ownerSessionActive, setOwnerSessionActive] = useState(false);
  const [sourceOptions, setSourceOptions] = useState<AcceptedPlanSourceOptions | null>(null);
  const [sourceOptionsBusy, setSourceOptionsBusy] = useState(false);
  const [sourceOptionsFailure, setSourceOptionsFailure] = useState("");
  const [forgetPending, setForgetPending] = useState(false);
  const onOwnerSessionLostRef = useRef(onOwnerSessionLost);
  onOwnerSessionLostRef.current = onOwnerSessionLost;
  const ownerSessionEpochRef = useRef(0);
  const busyEpochRef = useRef(0);
  const autoReopenStartedRef = useRef(false);
  const currentMatchesProtected = Boolean(payload && snapshot?.current && JSON.stringify(payload) === JSON.stringify(snapshot.current));
  const storageLabel = snapshot
    ? failure
      ? `Protected BHG plan last verified · revision ${snapshot.plan_revision || "none"}; current request unavailable`
      : snapshot.current
        ? `${currentMatchesProtected ? `BHG accepted revision ${snapshot.plan_revision} verified` : `BHG revision ${snapshot.plan_revision} last verified · newer edits remain in memory`}${snapshot.proposal ? ` · ${snapshot.proposal.status} proposal ${snapshot.proposal.proposal_revision}` : ""}`
        : snapshot.proposal
          ? `BHG protected ${snapshot.proposal.status} · proposal revision ${snapshot.proposal.proposal_revision}`
          : "BHG protected store reached · no accepted plan saved yet"
    : "This tab only · protected BHG storage not yet verified";

  function loseOwnerSession(message: string, failureMessage = "") {
    ownerSessionEpochRef.current += 1;
    busyEpochRef.current += 1;
    setOwnerSessionActive(false);
    setSnapshot(null);
    setReplacement(null);
    setProposalReplacement(null);
    setSourceOptions(null);
    setSourceOptionsFailure("");
    setSourceOptionsBusy(false);
    setForgetPending(false);
    setBusy("");
    setFailure(failureMessage);
    setNotice(message);
    onOwnerSessionLostRef.current();
  }

  function startBusy(operation: Exclude<typeof busy, "">) {
    busyEpochRef.current += 1;
    setBusy(operation);
    return busyEpochRef.current;
  }

  function finishBusy(operationEpoch: number) {
    if (operationEpoch === busyEpochRef.current) setBusy("");
  }

  useEffect(() => {
    if (!ownerSessionActive) return;
    let mounted = true;
    let checking = false;
    async function checkOwnerSession() {
      if (!mounted || checking) return;
      checking = true;
      let verified = false;
      try { verified = await verifyProtectedOwnerSession(); } catch { verified = false; }
      finally { checking = false; }
      if (mounted && !verified) {
        loseOwnerSession("The packaged BHG owner session ended or could not be verified. Protected savings, trip, and goal fields were cleared from this tab.");
      }
    }
    const refreshWhenVisible = () => { if (document.visibilityState !== "hidden") void checkOwnerSession(); };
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

  function handleFailure(error: unknown, operationEpoch: number) {
    if (operationEpoch !== ownerSessionEpochRef.current) return;
    setFailure(failureMessage(error));
    if (!ownerSessionActive) {
      setSnapshot(null);
      return;
    }
    if (error instanceof AcceptedPlanApiError && error.kind === "owner-session") {
      loseOwnerSession("The packaged BHG owner session ended. Protected savings, trip, and goal fields were cleared from this tab.", failureMessage(error));
    }
  }

  async function reopen() {
    const operationEpoch = ownerSessionEpochRef.current;
    const busyEpoch = startBusy("reopen");
    setFailure(""); setNotice(""); setReplacement(null); setProposalReplacement(null); setForgetPending(false);
    try {
      if (!await verifyProtectedOwnerSession()) {
        if (operationEpoch === ownerSessionEpochRef.current) {
          loseOwnerSession("The packaged BHG owner session is unavailable. No protected plan was loaded.", "The packaged BHG owner session is unavailable. No protected plan was loaded.");
        }
        return;
      }
      if (operationEpoch !== ownerSessionEpochRef.current) return;
      const current = await readProtectedAcceptedPlan();
      if (operationEpoch !== ownerSessionEpochRef.current) return;
      setSnapshot(current);
      setOwnerSessionActive(true);
      if (current.current) {
        if (!isAcceptedPlanPayload(current.current)) throw new AcceptedPlanApiError("malformed", "BHG returned an invalid accepted plan.");
        onReopen(current);
        if (current.proposal) onReopenProposal(current);
        setNotice(`Reopened accepted revision ${current.plan_revision}${current.proposal ? ` and protected ${current.proposal.status} proposal ${current.proposal.proposal_revision}` : ""}. Changes stay in memory until you accept and save another revision.`);
        return;
      }
      if (current.proposal) {
        if (!isAcceptedPlanPayload(current.proposal.proposal.plan)) throw new AcceptedPlanApiError("malformed", "BHG returned an invalid saved proposal.");
        onReopenProposal(current);
        setNotice(current.proposal.status === "stale"
          ? `Reopened proposal revision ${current.proposal.proposal_revision}. It was based on accepted revision ${current.proposal.base_plan_revision} and is now stale; review it before saving or accepting.`
          : `Reopened protected ${current.proposal.status} revision ${current.proposal.proposal_revision}. It remains a draft until you accept and save it.`);
        return;
      }
      if (!current.current) {
        setNotice("BHG protected storage is available for this owner, but it has no accepted savings, trip, or long-term-goal plan yet.");
        return;
      }
    } catch (error) { handleFailure(error, operationEpoch); }
    finally { finishBusy(busyEpoch); }
  }

  async function loadSourceOptions() {
    if (!ownerSessionActive) {
      setSourceOptionsFailure("Verify the packaged BHG owner session before reading persisted source passages.");
      return;
    }
    const operationEpoch = ownerSessionEpochRef.current;
    setSourceOptionsBusy(true);
    setSourceOptionsFailure("");
    try {
      if (!await verifyProtectedOwnerSession()) {
        if (operationEpoch === ownerSessionEpochRef.current) {
          loseOwnerSession("The packaged BHG owner session ended. Protected plan and source details were cleared from this tab.");
        }
        return;
      }
      const options = await readProtectedAcceptedPlanSourceOptions();
      if (operationEpoch !== ownerSessionEpochRef.current) return;
      setSourceOptions(options);
      setNotice(`Loaded ${options.sources.length} persisted synthetic source${options.sources.length === 1 ? "" : "s"}. Select an exact passage to attach it to the editable draft.`);
    } catch (error) {
      if (operationEpoch !== ownerSessionEpochRef.current) return;
      setSourceOptionsFailure(failureMessage(error));
      if (error instanceof AcceptedPlanApiError && error.kind === "owner-session") {
        loseOwnerSession("The packaged BHG owner session ended. Protected plan and source details were cleared from this tab.", failureMessage(error));
      }
    } finally {
      if (operationEpoch === ownerSessionEpochRef.current) setSourceOptionsBusy(false);
    }
  }

  function attachSourceReference(sourceID: string, version: 1, sha256: string, passage: AcceptedPlanSourceOptions["sources"][number]["passages"][number]) {
    if (!ownerSessionActive || !draftPlan || draftPlan.origin !== "owner-entered") return;
    const reference: TodayPlanSourceReference = {
      sourceID, version, sha256, spanID: passage.span_id,
      assertionID: passage.assertion_id, assertionVersion: passage.assertion_version,
    };
    if ((draftPlan.sourceRefs ?? []).some((item) => JSON.stringify(item) === JSON.stringify(reference))) {
      setNotice("That exact source citation is already attached to the editable draft.");
      return;
    }
    onAttachSourceReference(reference);
    setNotice("Exact synthetic source citation attached to the editable draft. Review the plan before accepting or saving it.");
  }

  useEffect(() => {
    if (!autoReopen || autoReopenStartedRef.current) return;
    autoReopenStartedRef.current = true;
    void reopen();
  }, [autoReopen]);

  async function saveWithSnapshot(expected: AcceptedPlanSnapshot, nextPayload: AcceptedPlanPayload, operationEpoch: number) {
    const result = await writeProtectedAcceptedPlan(nextPayload, expected);
    if (operationEpoch !== ownerSessionEpochRef.current) return;
    setSnapshot(result.snapshot); setReplacement(null); setFailure(""); setForgetPending(false);
    onSaved(nextPayload); setOwnerSessionActive(true);
    setNotice(`Saved the accepted savings, trip, and long-term-goal plan and verified revision ${result.snapshot.plan_revision}.`);
  }

  function proposalPayloadFor(expected: AcceptedPlanSnapshot, draft: AcceptedPlanPayload, reason: string): AcceptedPlanProposalPayload {
    return {
      schema_version: 1,
      plan_id: draft.plan_id,
      base_plan_revision: expected.plan_revision,
      reason: reason.trim() || "Owner saved a planning draft for review.",
      plan: draft,
    };
  }

  async function reopenProposal() {
    const operationEpoch = ownerSessionEpochRef.current;
    const busyEpoch = startBusy("reopen-proposal");
    setFailure(""); setNotice(""); setProposalReplacement(null); setForgetPending(false);
    try {
      const current = await readProtectedAcceptedPlan();
      if (operationEpoch !== ownerSessionEpochRef.current) return;
      setSnapshot(current);
      if (!current.proposal) {
        setNotice("BHG protected storage has no saved draft or proposal for this owner yet.");
        return;
      }
      onReopenProposal(current);
      setOwnerSessionActive(true);
      setNotice(current.proposal.status === "stale"
        ? `Reopened proposal revision ${current.proposal.proposal_revision}. It was based on accepted revision ${current.proposal.base_plan_revision} and is now stale; review it before saving or accepting.`
        : `Reopened protected ${current.proposal.status} revision ${current.proposal.proposal_revision}. It remains a draft until you accept and save it.`);
    } catch (error) { handleFailure(error, operationEpoch); }
    finally { finishBusy(busyEpoch); }
  }

  async function saveProposalWithSnapshot(expected: AcceptedPlanSnapshot, nextPayload: AcceptedPlanProposalPayload, operationEpoch: number) {
    const result = await writeProtectedAcceptedPlanProposal(nextPayload, expected);
    if (operationEpoch !== ownerSessionEpochRef.current) return;
    setSnapshot(result.snapshot); setProposalReplacement(null); setFailure(""); setForgetPending(false);
    onProposalSaved(); setOwnerSessionActive(true);
    setNotice(`Saved the protected ${result.snapshot.proposal?.status ?? "draft"} and verified proposal revision ${result.snapshot.proposal?.proposal_revision}. It is not an accepted plan.`);
  }

  async function saveProposal() {
    if (!draftPayload) return;
    const operationEpoch = ownerSessionEpochRef.current;
    const busyEpoch = startBusy("save-proposal");
    setFailure(""); setNotice(""); setProposalReplacement(null); setReplacement(null); setForgetPending(false);
    try {
      const current = await readProtectedAcceptedPlan();
      if (operationEpoch !== ownerSessionEpochRef.current) return;
      setSnapshot(current);
      const nextPayload = proposalPayloadFor(current, draftPayload, proposalReason);
      if (current.proposal && JSON.stringify(current.proposal.proposal) === JSON.stringify(nextPayload)) {
        setOwnerSessionActive(true);
        setNotice(`This draft already matches protected proposal revision ${current.proposal.proposal_revision}.`);
        return;
      }
      if (current.proposal) {
        setProposalReplacement({ snapshot: current, payload: nextPayload, draft: draftPayload, reason: proposalReason });
        setNotice(`A saved ${current.proposal.status} exists at proposal revision ${current.proposal.proposal_revision}. Review it before replacing it.`);
        return;
      }
      await saveProposalWithSnapshot(current, nextPayload, operationEpoch);
    } catch (error) { handleFailure(error, operationEpoch); }
    finally { finishBusy(busyEpoch); }
  }

  async function replaceProposal() {
    if (!proposalReplacement || !draftPayload || JSON.stringify(draftPayload) !== JSON.stringify(proposalReplacement.draft) || proposalReason !== proposalReplacement.reason) {
      setProposalReplacement(null); setNotice("The planning draft changed after replacement review. Choose Save draft / proposal again to review the current version.");
      return;
    }
    const pending = proposalReplacement;
    const operationEpoch = ownerSessionEpochRef.current;
    const busyEpoch = startBusy("replace-proposal");
    setFailure(""); setNotice("");
    try {
      const current = await readProtectedAcceptedPlan();
      if (operationEpoch !== ownerSessionEpochRef.current) return;
      setSnapshot(current);
      if (!snapshotMatches(current, pending.snapshot)) {
        setProposalReplacement(null); setNotice("The protected plan or proposal changed after your review. Reopen it before replacing the proposal."); return;
      }
      await saveProposalWithSnapshot(current, proposalPayloadFor(current, pending.draft, pending.reason), operationEpoch);
    } catch (error) { handleFailure(error, operationEpoch); }
    finally { finishBusy(busyEpoch); }
  }

  async function save() {
    if (!payload) return;
    const operationEpoch = ownerSessionEpochRef.current;
    const busyEpoch = startBusy("save");
    setFailure(""); setNotice(""); setReplacement(null); setProposalReplacement(null); setForgetPending(false);
    try {
      const current = await readProtectedAcceptedPlan();
      if (operationEpoch !== ownerSessionEpochRef.current) return;
      setSnapshot(current);
      if (current.current && JSON.stringify(current.current) === JSON.stringify(payload)) {
        onSaved(payload); setOwnerSessionActive(true);
        setNotice(`These accepted plan fields already match BHG revision ${current.plan_revision}.`);
        return;
      }
      if (current.current) {
        setReplacement({ snapshot: current, payload });
        setNotice(`A different accepted plan exists at revision ${current.plan_revision}. Review it before replacing it.`);
        return;
      }
      await saveWithSnapshot(current, payload, operationEpoch);
    } catch (error) { handleFailure(error, operationEpoch); }
    finally { finishBusy(busyEpoch); }
  }

  async function replace() {
    if (!replacement || !payload || JSON.stringify(payload) !== JSON.stringify(replacement.payload)) {
      setReplacement(null); setNotice("The accepted plan changed after the replacement review. Choose Save again to review the current version.");
      return;
    }
    const pending = replacement;
    const operationEpoch = ownerSessionEpochRef.current;
    const busyEpoch = startBusy("replace");
    setFailure(""); setNotice("");
    try {
      const current = await readProtectedAcceptedPlan();
      if (operationEpoch !== ownerSessionEpochRef.current) return;
      setSnapshot(current);
      if (!snapshotMatches(current, pending.snapshot)) {
        setReplacement(null); setNotice("The protected plan changed after your review. Reopen it before replacing it."); return;
      }
      await saveWithSnapshot(current, pending.payload, operationEpoch);
    } catch (error) { handleFailure(error, operationEpoch); }
    finally { finishBusy(busyEpoch); }
  }

  async function forget() {
    if (!snapshot?.current && !snapshot?.proposal) return;
    const operationEpoch = ownerSessionEpochRef.current;
    const busyEpoch = startBusy("forget");
    setFailure(""); setNotice("");
    try {
      const removed = await forgetProtectedAcceptedPlan(snapshot);
      if (operationEpoch !== ownerSessionEpochRef.current) return;
      const readback = await readProtectedAcceptedPlan();
      if (operationEpoch !== ownerSessionEpochRef.current) return;
      if (!isAcceptedPlanSnapshot(readback) || readback.current || readback.proposal) throw new AcceptedPlanApiError("malformed", "The current plan or draft remains present after the removal request.");
      setSnapshot(readback); setReplacement(null); setForgetPending(false); setOwnerSessionActive(true);
      setProposalReplacement(null);
      onOwnerSessionLostRef.current();
      setNotice(`${removed.removed_revisions} accepted revision${removed.removed_revisions === 1 ? "" : "s"}${removed.removed_proposal ? `${removed.removed_revisions ? " and " : ""}one draft/proposal` : ""} removed from the active store. Managed backups were not inspected, so complete forget is not verified.`);
    } catch (error) { handleFailure(error, operationEpoch); }
    finally { finishBusy(busyEpoch); }
  }

  return <section className="today-card today-household-persistence today-accepted-plan-persistence" aria-labelledby="accepted-plan-storage-title">
    <div className="today-card-heading">
      <div><p className="today-eyebrow">OWNER PLAN · PROTECTED SAVE AND REOPEN</p><h3 id="accepted-plan-storage-title">Savings, trips, and goals</h3></div>
      <span className="today-source-chip">{storageLabel}</span>
    </div>
    <p>Save accepted revisions or explicitly saved drafts through the packaged BHG owner session. Drafts remain separate from accepted history. Synthetic examples are never written, and provider accounts are not connected.</p>
    <div className="today-household-storage-actions">
      <button type="button" className="today-button secondary" onClick={reopen} disabled={busy !== ""}>{busy === "reopen" ? "Checking BHG…" : "Reopen from BHG"}</button>
      <button type="button" className="today-button primary" onClick={save} disabled={busy !== "" || payload === null} title={payload ? undefined : "Accept an owner entered plan before saving it."}>{busy === "save" ? "Checking BHG…" : "Save accepted plan"}</button>
      <button type="button" className="today-button secondary" onClick={saveProposal} disabled={busy !== "" || draftPayload === null} title={draftPayload ? undefined : "Create an owner-entered draft before saving a proposal."}>{busy === "save-proposal" ? "Checking BHG…" : "Save draft / proposal"}</button>
      {snapshot?.proposal && <button type="button" className="today-button quiet" onClick={reopenProposal} disabled={busy !== ""}>{busy === "reopen-proposal" ? "Checking BHG…" : "Reopen saved draft"}</button>}
      {(snapshot?.current || snapshot?.proposal) && <button type="button" className="today-button quiet" onClick={() => { setForgetPending((value) => !value); setReplacement(null); setProposalReplacement(null); }} disabled={busy !== ""}>Forget saved plan / draft</button>}
    </div>
    {!payload && <p className="today-household-storage-help">Accept your own plan before saving. The sample and unaccepted edits stay in this tab and are not sent to protected storage.</p>}
    {!draftPayload && <p className="today-household-storage-help">Create an owner-entered planning draft before saving it. The synthetic sample is not written.</p>}
    <section className="today-accepted-plan-sources" aria-labelledby={`accepted-plan-sources-title-${sourceOptionsHeadingID}`}>
      <div className="today-card-heading">
        <div><p className="today-eyebrow">PERSISTED SYNTHETIC EVIDENCE</p><h4 id={`accepted-plan-sources-title-${sourceOptionsHeadingID}`}>Source passages for this draft</h4></div>
        <button type="button" className="today-button secondary" onClick={() => void loadSourceOptions()} disabled={!ownerSessionActive || sourceOptionsBusy || busy !== ""}>
          {sourceOptionsBusy ? "Checking BHG…" : "Load passages"}
        </button>
      </div>
      <p>Only sources already confirmed synthetic and persisted in this local service are listed. BHG verifies the exact source hash, passage, and assertion version when you save a citation. These records remain unqualified for real personal or financial data.</p>
      {!ownerSessionActive && <p className="today-household-storage-help">Reopen the protected plan with a current owner session before loading sources.</p>}
      {ownerSessionActive && !draftPayload && <p className="today-household-storage-help">Create an owner-entered draft first. A source citation can be added to that draft for review.</p>}
      {sourceOptionsFailure && <p className="today-household-storage-warning" role="status">{sourceOptionsFailure}</p>}
      {sourceOptions && sourceOptions.sources.length === 0 && <p className="today-household-storage-help">No persisted synthetic source passages are available in this runtime.</p>}
      {sourceOptions?.sources.map((source) => <div className="today-accepted-plan-source" key={`${source.source_id}:${source.version}`}>
        <strong>{source.filename}</strong>
        <p>Source {source.source_id} · version {source.version} · SHA-256 {source.sha256.slice(0, 12)}… · {source.byte_length} bytes</p>
        {source.passages.length === 0 && <p className="today-household-storage-help">No accepted passage is linked to this source.</p>}
        {source.passages.map((passage) => {
          const alreadyAttached = (draftPlan?.sourceRefs ?? []).some((reference) =>
            reference.sourceID === source.source_id && reference.version === source.version && reference.sha256 === source.sha256 &&
            reference.spanID === passage.span_id && reference.assertionID === passage.assertion_id && reference.assertionVersion === passage.assertion_version);
          return <div className="today-accepted-plan-passage" key={`${passage.assertion_id}:${passage.assertion_version}:${passage.span_id}`}>
            <blockquote>{passage.quote}</blockquote>
            <p><strong>{passage.predicate}:</strong> {passage.value} · assertion {passage.assertion_id} v{passage.assertion_version}</p>
            <button type="button" className="today-button quiet" onClick={() => attachSourceReference(source.source_id, source.version, source.sha256, passage)} disabled={!ownerSessionActive || !draftPayload || alreadyAttached || busy !== ""}>
              {alreadyAttached ? "Attached to draft" : "Attach to draft"}
            </button>
          </div>;
        })}
      </div>)}
      {(draftPlan?.sourceRefs?.length ?? 0) > 0 && <p>Draft citations: {draftPlan?.sourceRefs?.length}. Saving or accepting remains a separate owner action.</p>}
    </section>
    {replacement && <div className="today-household-replacement" role="group" aria-label="Replace protected accepted plan">
      <p><strong>Replace the saved BHG plan?</strong> This adds a new revision and keeps the existing bounded history. BHG will check the current store revision again before writing.</p>
      <button type="button" className="today-button primary" onClick={replace} disabled={busy !== ""}>{busy === "replace" ? "Rechecking BHG…" : "Replace accepted plan"}</button>
      <button type="button" className="today-button quiet" onClick={() => setReplacement(null)} disabled={busy !== ""}>Keep saved plan</button>
    </div>}
    {proposalReplacement && <div className="today-household-replacement" role="group" aria-label="Replace protected draft or proposal">
      <p><strong>Replace the saved {proposalReplacement.snapshot.proposal?.status}?</strong> This creates a new proposal revision and keeps it separate from accepted history. BHG will check the owner, store, accepted-plan, and proposal revisions again before writing.</p>
      <button type="button" className="today-button primary" onClick={replaceProposal} disabled={busy !== ""}>{busy === "replace-proposal" ? "Rechecking BHG…" : "Replace saved proposal"}</button>
      <button type="button" className="today-button quiet" onClick={() => setProposalReplacement(null)} disabled={busy !== ""}>Keep saved proposal</button>
    </div>}
    {forgetPending && (snapshot?.current || snapshot?.proposal) && <div className="today-household-replacement" role="group" aria-label="Forget protected plan or draft">
      <p><strong>Remove this accepted plan, its history, and any saved draft from the active BHG store?</strong> BHG will report the removal as incomplete because managed backup inventory and deletion checks are not qualified.</p>
      <button type="button" className="today-button primary" onClick={() => void forget()} disabled={busy !== ""}>{busy === "forget" ? "Checking BHG…" : "Remove active-store revisions"}</button>
      <button type="button" className="today-button quiet" onClick={() => setForgetPending(false)} disabled={busy !== ""}>Keep saved plan</button>
    </div>}
    {failure && <p className="today-household-storage-warning" role="status">{failure}</p>}
    {notice && <p className="today-household-storage-notice" role="status">{notice}</p>}
  </section>;
}

export default AcceptedPlanPersistencePanel;
