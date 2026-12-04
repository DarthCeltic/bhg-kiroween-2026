import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import {
  buildSyntheticPassportProvenance,
  syntheticPassportQuote,
  type SyntheticPassportProvenance,
  type SyntheticPassportSource,
} from "./SyntheticPassportContextPanel";
import {
  correctPersistentSyntheticPassportNote,
  loadPersistentSyntheticPassport,
  PersistentPassportRequestError,
  syntheticPassportCitationMatches,
  type PersistentPassportItem,
  type PersistentPassportSnapshot,
} from "./SyntheticPersistentPassportPanel";
import "./synthetic-passport-correction-recovery.css";

type FetchLike = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export type SyntheticPassportCorrectionRecovery = {
  item: PersistentPassportItem;
  snapshot: PersistentPassportSnapshot;
  sourceProvenance: SyntheticPassportProvenance;
  baseVersion: number;
  titleDraft: string;
  bodyDraft: string;
};

function latestVersion(item: PersistentPassportItem) {
  return item.versions[item.versions.length - 1];
}

function exactSourceNote(
  snapshot: PersistentPassportSnapshot,
  sourceProvenance: SyntheticPassportProvenance,
): PersistentPassportItem {
  const matches = snapshot.items.filter((item) => {
    if (item.kind !== "note" || item.versions.length === 0) return false;
    const current = latestVersion(item);
    return current.number === item.versions.length &&
      syntheticPassportCitationMatches(current.provenance, sourceProvenance);
  });
  if (matches.length !== 1) {
    throw new PersistentPassportRequestError(409, "The exact source-linked note is missing or ambiguous. Refresh the source review before correcting it.");
  }
  return matches[0];
}

export async function openSyntheticPassportCorrectionRecovery(
  source: SyntheticPassportSource,
  fetcher: FetchLike = fetch,
): Promise<SyntheticPassportCorrectionRecovery> {
  const [sourceProvenance, snapshot] = await Promise.all([
    buildSyntheticPassportProvenance(source),
    loadPersistentSyntheticPassport(fetcher),
  ]);
  const item = exactSourceNote(snapshot, sourceProvenance);
  const version = latestVersion(item);
  return {
    item,
    snapshot,
    sourceProvenance,
    baseVersion: version.number,
    titleDraft: version.title,
    bodyDraft: version.body,
  };
}

/** Reloads state after a rejected write. It never retries the pending correction. */
export async function refreshSyntheticPassportCorrectionRecovery(
  previous: SyntheticPassportCorrectionRecovery,
  source: SyntheticPassportSource,
  fetcher: FetchLike = fetch,
): Promise<SyntheticPassportCorrectionRecovery> {
  const [sourceProvenance, snapshot] = await Promise.all([
    buildSyntheticPassportProvenance(source),
    loadPersistentSyntheticPassport(fetcher),
  ]);
  if (!syntheticPassportCitationMatches(previous.sourceProvenance, sourceProvenance)) {
    throw new PersistentPassportRequestError(409, "The synthetic source changed during correction recovery. Keep the draft and review the current source before continuing.");
  }
  const item = exactSourceNote(snapshot, sourceProvenance);
  const version = latestVersion(item);
  return {
    item,
    snapshot,
    sourceProvenance,
    baseVersion: version.number,
    titleDraft: previous.titleDraft,
    bodyDraft: previous.bodyDraft,
  };
}

function exactSnapshotItem(recovery: SyntheticPassportCorrectionRecovery): boolean {
  const matches = recovery.snapshot.items.filter((item) => item.id === recovery.item.id);
  if (matches.length !== 1) return false;
  const current = latestVersion(recovery.item);
  const snapshotCurrent = latestVersion(matches[0]);
  return matches[0].kind === recovery.item.kind &&
    matches[0].versions.length === recovery.item.versions.length &&
    current.number === snapshotCurrent.number && current.title === snapshotCurrent.title &&
    current.body === snapshotCurrent.body && current.saved_at === snapshotCurrent.saved_at &&
    JSON.stringify(current.provenance) === JSON.stringify(snapshotCurrent.provenance) &&
    current.number === recovery.baseVersion &&
    syntheticPassportCitationMatches(current.provenance, recovery.sourceProvenance);
}

export async function saveReviewedSyntheticPassportCorrection(
  recovery: SyntheticPassportCorrectionRecovery,
  confirmedExactVersion: boolean,
  fetcher: FetchLike = fetch,
): Promise<{ item: PersistentPassportItem; snapshot: PersistentPassportSnapshot }> {
  if (!confirmedExactVersion) {
    throw new PersistentPassportRequestError(400, "Review the exact current note version and confirm before saving the correction.");
  }
  if (!exactSnapshotItem(recovery)) {
    throw new PersistentPassportRequestError(409, "The reviewed note no longer matches its current Passport readback. Refresh and review the exact version again.");
  }
  return correctPersistentSyntheticPassportNote(
    recovery.item,
    recovery.titleDraft,
    recovery.bodyDraft,
    recovery.snapshot,
    true,
    fetcher,
  );
}

export async function submitSyntheticPassportCorrectionReview(
  recovery: SyntheticPassportCorrectionRecovery,
  titleDraft: string,
  bodyDraft: string,
  confirmedExactVersion: boolean,
  source: SyntheticPassportSource,
  fetcher: FetchLike = fetch,
): Promise<{
  kind: "recovered" | "saved";
  recovery: SyntheticPassportCorrectionRecovery;
  message: string;
}> {
  const submitted = { ...recovery, titleDraft, bodyDraft };
  try {
    const result = await saveReviewedSyntheticPassportCorrection(submitted, confirmedExactVersion, fetcher);
    const version = latestVersion(result.item);
    return {
      kind: "saved",
      recovery: {
        ...submitted,
        item: result.item,
        snapshot: result.snapshot,
        baseVersion: version.number,
        titleDraft: version.title,
        bodyDraft: version.body,
      },
      message: `Correction v${version.number} was matched in a fresh configured-store readback. Earlier wording and its source citation remain in the returned item history.`,
    };
  } catch (cause) {
    if (!(cause instanceof PersistentPassportRequestError) || ![409, 412, 428].includes(cause.status)) throw cause;
    const refreshed = await refreshSyntheticPassportCorrectionRecovery(submitted, source, fetcher);
    return {
      kind: "recovered",
      recovery: refreshed,
      message: `The correction was not retried. Current version ${refreshed.baseVersion} and its exact source citation were reloaded. Your draft remains; review this version and confirm again before saving.`,
    };
  }
}

function safeError(cause: unknown): string {
  if (cause instanceof PersistentPassportRequestError) return cause.message;
  return "The synthetic Passport correction could not be verified. Refresh the exact source-linked note before continuing.";
}

export function SyntheticPassportCorrectionRecoveryPanel({
  source,
  fetcher = fetch,
}: {
  source: SyntheticPassportSource;
  fetcher?: FetchLike;
}) {
  const [recovery, setRecovery] = useState<SyntheticPassportCorrectionRecovery | null>(null);
  const [phase, setPhase] = useState<"checking" | "ready" | "blocked">("checking");
  const [titleDraft, setTitleDraft] = useState("");
  const [bodyDraft, setBodyDraft] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const busyRef = useRef(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  useEffect(() => {
    let current = true;
    setRecovery(null);
    setPhase("checking");
    setConfirmed(false);
    setError("");
    setNotice("");
    void openSyntheticPassportCorrectionRecovery(source, fetcher).then((opened) => {
      if (!current) return;
      setRecovery(opened);
      setTitleDraft(opened.titleDraft);
      setBodyDraft(opened.bodyDraft);
      setPhase("ready");
    }).catch((cause) => {
      if (!current) return;
      setPhase("blocked");
      setError(safeError(cause));
    });
    return () => { current = false; };
  }, [source.source_id, source.source_ref, source.message_ref, source.source_text, source.message_text, source.start_byte, source.end_byte, fetcher]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busyRef.current || !recovery || !confirmed) return;
    busyRef.current = true;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const result = await submitSyntheticPassportCorrectionReview(
        recovery, titleDraft, bodyDraft, true, source, fetcher,
      );
      setRecovery(result.recovery);
      setTitleDraft(result.recovery.titleDraft);
      setBodyDraft(result.recovery.bodyDraft);
      setConfirmed(false);
      setNotice(result.message);
    } catch (cause) {
      setError(safeError(cause));
      if (cause instanceof PersistentPassportRequestError &&
        ([409, 412, 428].includes(cause.status) || cause.status === 0 || cause.status === 401 || cause.status === 403 || cause.status >= 500)) {
        setRecovery(null);
        setPhase("blocked");
      }
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  }

  let quote = "The synthetic passage is unavailable.";
  try { quote = syntheticPassportQuote(source); } catch { /* The blocked UI prevents an action. */ }
  const current = recovery ? latestVersion(recovery.item) : undefined;

  return <section className="synthetic-passport-recovery" aria-label="Synthetic Passport correction recovery">
    <header className="synthetic-passport-recovery__header">
      <span className="synthetic-passport-recovery__eyebrow">Synthetic review only</span>
      <h2>Recover a source-linked correction</h2>
      <p>This flow reads the configured Passport candidate and uses its existing exact-version correction API. Persistence, restart recovery, and vault qualification remain unqualified.</p>
    </header>
    {phase === "checking" && <p role="status">Loading the exact source-linked note from the configured store…</p>}
    {phase === "blocked" && <p className="synthetic-passport-recovery__blocked" role="alert">{error || "The exact source-linked note is unavailable."}</p>}
    {phase === "ready" && recovery && current && <>
      <section className="synthetic-passport-recovery__current" aria-label="Current Passport version">
        <p><strong>Current reviewed version</strong> · {recovery.item.id} · v{current.number} · repository {recovery.snapshot.etag}</p>
        <p><strong>Source citation</strong> · {recovery.sourceProvenance.source_ref} · {recovery.sourceProvenance.start_byte}–{recovery.sourceProvenance.end_byte} · quote SHA-256 {recovery.sourceProvenance.quote_sha256}</p>
        <blockquote>{quote}</blockquote>
        <p><strong>Current wording</strong></p>
        <p>{current.body}</p>
      </section>
      <form onSubmit={(event) => void submit(event)}>
        <label>Correction title
          <input value={titleDraft} maxLength={120} onChange={(event) => setTitleDraft(event.target.value)} disabled={busy} />
        </label>
        <label>Owner-corrected wording
          <textarea value={bodyDraft} maxLength={8000} rows={4} onChange={(event) => setBodyDraft(event.target.value)} disabled={busy} />
        </label>
        <label className="synthetic-passport-recovery__confirm">
          <input type="checkbox" checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} disabled={busy} />
          <span>I reviewed this exact current version and source citation before saving the correction.</span>
        </label>
        <button type="submit" disabled={busy || !confirmed}>{busy ? "Saving and verifying…" : "Save reviewed correction"}</button>
      </form>
    </>}
    {error && phase === "ready" && <p className="synthetic-passport-recovery__blocked" role="alert">{error}</p>}
    {notice && <p className="synthetic-passport-recovery__notice" role="status">{notice}</p>}
    <p className="synthetic-passport-recovery__boundary">A corrected version is reported only after a fresh API readback matches the returned item and history. This component does not establish a process restart, production vault qualification, or secure erasure.</p>
  </section>;
}
