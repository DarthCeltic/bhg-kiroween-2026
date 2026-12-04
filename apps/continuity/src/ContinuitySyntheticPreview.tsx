import { useEffect, useState } from "react";
import { BHGActionIcon, BrandIdentity, getBHGWorkbenchHref } from "../../shared/BrandIdentity";
import { getEditionForDate } from "../../shared/SeasonalExperience";
import { buildSyntheticContinuityProvenance, CONTINUITY_SYNTHETIC_NOTE_BODY_V1, CONTINUITY_SYNTHETIC_NOTE_BODY_V2, CONTINUITY_SYNTHETIC_NOTE_TITLE, CONTINUITY_SYNTHETIC_SOURCE } from "./continuity-synthetic-source";
import type { ContinuityProvenance } from "./continuity-packet";
import { ContinuityProvenanceReference } from "./ContinuityProvenanceReference";
import ContinuityWorkshopCorrectionPreview from "./ContinuityWorkshopCorrectionPreview";

const STORAGE_KEY = "bhg.continuity.synthetic-preview.v1";
const ITEM_ID = "continuity-synthetic-room-note-001";
const TITLE = CONTINUITY_SYNTHETIC_NOTE_TITLE;
const BODY_V1 = CONTINUITY_SYNTHETIC_NOTE_BODY_V1;
const BODY_V2 = CONTINUITY_SYNTHETIC_NOTE_BODY_V2;
const ALLOWED_BODIES = [BODY_V1, BODY_V2] as const;

type PreviewVersion = { number: number; title: string; body: string; savedAt: number; provenance: ContinuityProvenance };
type PreviewItem = { id: string; versions: PreviewVersion[] };

function citationForVersion(provenance: ContinuityProvenance, number: number): ContinuityProvenance {
  return {
    ...provenance,
    review_state: number === 1 ? "owner_reviewed" : "owner_corrected",
  };
}

function sameCitation(value: unknown, expected: ContinuityProvenance): boolean {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const candidate = value as Record<string, unknown>;
  const expectedRecord = expected as unknown as Record<string, unknown>;
  const candidateKeys = Object.keys(candidate).sort();
  const expectedKeys = Object.keys(expectedRecord).sort();
  return candidateKeys.length === expectedKeys.length
    && candidateKeys.every((key, index) => key === expectedKeys[index] && candidate[key] === expectedRecord[key]);
}

function readPreviewItem(provenance: ContinuityProvenance): { item: PreviewItem; citationMigrated: boolean } | null {
  const raw = window.localStorage.getItem(STORAGE_KEY);
  if (!raw) return null;
  const parsed: unknown = JSON.parse(raw);
  if (!parsed || typeof parsed !== "object" || !("id" in parsed) || !("versions" in parsed)) {
    throw new Error("The stored sample does not match the fixed synthetic walkthrough.");
  }
  const candidate = parsed as { id?: unknown; versions?: unknown };
  if (candidate.id !== ITEM_ID || !Array.isArray(candidate.versions) || candidate.versions.length < 1 || candidate.versions.length > 2) {
    throw new Error("The stored sample does not match the fixed synthetic walkthrough.");
  }
  if (Object.keys(parsed).sort().join("|") !== "id|versions") {
    throw new Error("The stored sample contains fields outside the fixed synthetic walkthrough.");
  }
  let citationMigrated = false;
  const versions: PreviewVersion[] = candidate.versions.map((entry, index) => {
    if (!entry || typeof entry !== "object") throw new Error("The stored sample version is invalid.");
    const version = entry as { number?: unknown; title?: unknown; body?: unknown; savedAt?: unknown; provenance?: unknown };
    if (version.number !== index + 1 || version.title !== TITLE || version.body !== ALLOWED_BODIES[index] ||
        typeof version.savedAt !== "number" || !Number.isFinite(version.savedAt)) {
      throw new Error("The stored sample version is outside the fixed synthetic walkthrough.");
    }
    const keys = Object.keys(entry).sort().join("|");
    if (keys !== "body|number|savedAt|title" && keys !== "body|number|provenance|savedAt|title") {
      throw new Error("The stored sample version contains fields outside the fixed synthetic walkthrough.");
    }
    const expectedCitation = citationForVersion(provenance, index + 1);
    if (version.provenance === undefined) citationMigrated = true;
    else if (!sameCitation(version.provenance, expectedCitation)) {
      throw new Error("The stored citation does not match the exact bundled synthetic passage.");
    }
    return { number: index + 1, title: TITLE, body: ALLOWED_BODIES[index], savedAt: version.savedAt, provenance: expectedCitation };
  });
  return { item: { id: ITEM_ID, versions }, citationMigrated };
}

function writePreviewItem(item: PreviewItem) {
  window.localStorage.setItem(STORAGE_KEY, JSON.stringify(item));
}

export default function ContinuitySyntheticPreview() {
  const edition = getEditionForDate(new Date());
  const [ready, setReady] = useState(false);
  const [item, setItem] = useState<PreviewItem | null>(null);
  const [provenance, setProvenance] = useState<ContinuityProvenance | null>(null);
  const [loadedFromBrowser, setLoadedFromBrowser] = useState(false);
  const [citationMigrated, setCitationMigrated] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const current = item?.versions[item.versions.length - 1] ?? null;
  const journeyPrompt = error
    ? "PREVIEW PAUSED · A browser-preview error blocked the next step. No protected-service action was attempted."
    : !item
      ? "STEP 1 · Review the exact source passage and citation, then save the fixed note to this browser profile."
      : loadedFromBrowser && item.versions.length === 1
        ? "REOPENED · Version 1 and its citation came from this browser profile. Next, add the fixed correction."
        : loadedFromBrowser
          ? "REOPENED · Version 1, the correction, and both history entries came from this browser profile. Review them, then forget the sample."
          : item.versions.length === 1
            ? "STEP 2 · Save the fixed correction. Version 1 will remain in this browser-profile history."
            : "STEP 3 · Reload this page to reopen this browser-profile sample and inspect both versions.";

  useEffect(() => {
    let active = true;
    async function restore() {
      try {
        const citation = await buildSyntheticContinuityProvenance();
        if (!active) return;
        setProvenance(citation);
        const saved = readPreviewItem(citation);
        if (saved) {
          if (saved.citationMigrated) {
            writePreviewItem(saved.item);
            setCitationMigrated(true);
          }
          setItem(saved.item);
          setLoadedFromBrowser(true);
        }
      } catch (cause) {
        if (active) setError(cause instanceof Error ? cause.message : "The stored synthetic sample could not be read.");
      } finally {
        if (active) setReady(true);
      }
    }
    void restore();
    return () => { active = false; };
  }, []);

  function commit(next: PreviewItem, message: string) {
    try {
      writePreviewItem(next);
      setItem(next);
      setLoadedFromBrowser(false);
      setCitationMigrated(false);
      setError("");
      setNotice(message);
    } catch {
      setError("This browser profile did not allow the synthetic preview to save.");
    }
  }

  function saveCitedNote() {
    if (!provenance || item) return;
    const citedVersion = citationForVersion(provenance, 1);
    commit({
      id: ITEM_ID,
      versions: [{ number: 1, title: TITLE, body: BODY_V1, savedAt: Date.now(), provenance: citedVersion }],
    }, "Saved version 1 and its exact fixed-source citation in this browser profile.");
  }

  function correctNote() {
    if (!provenance || !item || item.versions.length !== 1) return;
    const citedVersion = citationForVersion(provenance, 2);
    commit({
      ...item,
      versions: [...item.versions, { number: 2, title: TITLE, body: BODY_V2, savedAt: Date.now(), provenance: citedVersion }],
    }, "Saved the owner-authored correction. The original source citation and version 1 remain in history.");
  }

  function forgetSample() {
    try {
      window.localStorage.removeItem(STORAGE_KEY);
      setItem(null);
      setLoadedFromBrowser(false);
      setCitationMigrated(false);
      setNotice("Removed the fixed synthetic sample from this browser profile.");
      setError("");
    } catch {
      setError("This browser profile did not allow the synthetic preview to be cleared.");
    }
  }

  return (
    <main className="cw-page csp-page" data-theme={edition.id}>
      <header className="cw-header">
        <BrandIdentity className="cw-brand" href="/continuity/" label="CONTINUITY" />
        <nav className="cw-app-switch" aria-label="BHG applications">
          <a href={getBHGWorkbenchHref("commitments")}>Commitments</a>
          <a href={getBHGWorkbenchHref("continuity")} aria-current="page">Continuity</a>
        </nav>
        <span className="csp-header-label">SYNTHETIC BROWSER PREVIEW</span>
      </header>

      <div className="cw-shell csp-shell">
        <p className="cw-eyebrow">LOCAL WALKTHROUGH · FABRICATED SOURCE ONLY</p>
        <h1 className="csp-title">Keep the note. Keep its source. Keep its history.</h1>
        <p className="csp-intro">This isolated preview saves one fixed note, its exact source citation, and a fixed correction only in this browser profile. No model or provider is needed. After this page has loaded, the walkthrough uses local code and browser-profile storage; it does not call the protected BHG core.</p>
        <div className="csp-boundary" role="note">
          <strong>This does not use BHG's protected service.</strong>
          <span>The real Continuity list still fails closed at HTTP 409 until the owner and storage boundary qualifies. Only the prewritten sample below can be stored here; never enter personal data.</span>
        </div>
        <p className="csp-next-step" role="status">{journeyPrompt}</p>

        <div className="csp-grid">
          <ContinuityWorkshopCorrectionPreview />
          <section className="csp-card" aria-labelledby="csp-source-title">
            <p className="cw-eyebrow">SYNTHETIC SOURCE</p>
            <h2 id="csp-source-title">One exact passage</h2>
            <blockquote>{CONTINUITY_SYNTHETIC_SOURCE.quote}</blockquote>
            <p>The saved note carries the fixed source ID, source and quote hashes, and UTF-8 byte offsets. The V2 wording is an owner-authored correction that keeps the original citation as lineage; the citation does not prove the added sentence.</p>
            <ContinuityProvenanceReference provenance={provenance ?? undefined} expanded />
          </section>

          <section className="csp-card" aria-labelledby="csp-item-title">
            <p className="cw-eyebrow">BROWSER-PROFILE SAMPLE</p>
            <h2 id="csp-item-title">{current ? current.title : "No sample saved yet"}</h2>
            {!ready && <p role="status">Preparing the fixed citation…</p>}
            {error && <p className="cw-api-state error" role="alert">{error}</p>}
            {notice && <p className="csp-notice" role="status">{notice}</p>}
            {current ? (
              <>
                <p className="csp-item-body">{current.body}</p>
                <p className="csp-version-state">{loadedFromBrowser ? "REOPENED FROM THIS BROWSER PROFILE" : "VERSION " + current.number + " · SAVED IN THIS BROWSER PROFILE"}</p>
                {citationMigrated && <p className="csp-notice" role="status">This existing fixed sample was checked against the bundled passage and its exact citation was saved with the version history.</p>}
                <details className="cw-history" open>
                  <summary>Version history ({item?.versions.length ?? 0})</summary>
                  {item?.versions.slice(0, -1).reverse().map((version) => (
                    <article key={version.number}>
                      <span>VERSION {version.number}</span>
                      <strong>{version.title}</strong>
                      <p>{version.body}</p>
                      <ContinuityProvenanceReference provenance={version.provenance} />
                      <small>{new Date(version.savedAt).toLocaleString()}</small>
                    </article>
                  ))}
                  <article>
                    <span>CURRENT VERSION {current.number}</span>
                    <strong>{current.title}</strong>
                    <p>{current.body}</p>
                    <ContinuityProvenanceReference provenance={current.provenance} />
                  </article>
                </details>
                {item?.versions.length === 1 && <button type="button" className="cw-button primary" onClick={correctNote} disabled={!ready || !provenance}><BHGActionIcon name="edit" /> Correct this note</button>}
                <p className="csp-version-state">The source citation is stored with this version. Reloading checks browser-profile reopening only; it is not protected service or installed restart recovery.</p>
                <button type="button" className="cw-button secondary" onClick={() => window.location.reload()}><BHGActionIcon name="arrow" /> Reload and reopen browser-profile sample</button>
                <button type="button" className="cw-button quiet" onClick={forgetSample}>Forget browser-profile sample</button>
              </>
            ) : (
              <>
                <p>Nothing in the protected store has been changed. Save this fixed sample to try a source-linked correction and browser-profile recovery.</p>
                <button type="button" className="cw-button primary" onClick={saveCitedNote} disabled={!ready || !provenance || Boolean(error)}><BHGActionIcon name="note" /> Save cited note to this browser profile</button>
                {error && <button type="button" className="cw-button quiet" onClick={forgetSample}>Clear only this synthetic browser preview</button>}
              </>
            )}
          </section>
        </div>

        <footer className="cw-footer csp-footer">
          <span>BROWSER LOCALSTORAGE · SYNTHETIC ONLY · NOT SERVICE STORAGE OR OWNER AUTHORITY</span>
          <a href="/continuity/?view=workbench"><BHGActionIcon name="arrow" /> Back to Continuity</a>
        </footer>
      </div>
    </main>
  );
}
