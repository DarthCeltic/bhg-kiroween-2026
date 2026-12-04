import "./source-recovery-home.css";
import { BHGActionIcon, getBHGWorkbenchHref } from "../../../shared/BrandIdentity";

export type SourceRecoveryHomeSource = {
  id: string;
  reference: string;
  filename: string;
  sha256?: string;
};

export type SourceRecoveryHomeCitation = {
  quote: string;
  startByte: number;
  endByte: number;
};

export type SourceRecoveryHomeDecision = {
  assertionID: string;
  evidenceSpanID: string;
  predicate: string;
  value: string;
  version: number;
  status: "current" | "superseded" | "conflict" | "needs_review";
};

export type SourceRecoveryHomeStatus = "loading" | "locked" | "protected" | "session" | "empty" | "unavailable";

export type SourceRecoveryHomeProps = {
  status: SourceRecoveryHomeStatus;
  source: SourceRecoveryHomeSource | null;
  sourceText?: string | null;
  citation: SourceRecoveryHomeCitation | null;
  decision: SourceRecoveryHomeDecision | null;
  citationLoading?: boolean;
  syntheticWalkthroughHref?: string;
  onRetry?: () => void;
  onOpenSourceReview: () => void;
  onOpenDraftReview: () => void;
};

export function syntheticDocumentsWatchWalkthroughHref(pathname: string): string | null {
  const path = pathname.trim();
  if (!path.startsWith("/") || path.startsWith("//") || path.includes("?") || path.includes("#")) return null;
  return `${path}?view=workbench&mode=synthetic-preview&demo=documents-watch`;
}

export function exactSourceCitationMatchesText(text: string, citation: SourceRecoveryHomeCitation): boolean {
  if (!Number.isSafeInteger(citation.startByte) || !Number.isSafeInteger(citation.endByte) ||
      citation.startByte < 0 || citation.endByte < citation.startByte ||
      typeof TextEncoder === "undefined" || typeof TextDecoder === "undefined") return false;
  const bytes = new TextEncoder().encode(text);
  if (citation.endByte > bytes.byteLength) return false;
  try {
    const exact = new TextDecoder("utf-8", { fatal: true }).decode(bytes.slice(citation.startByte, citation.endByte));
    return exact === citation.quote;
  } catch {
    return false;
  }
}

const previewSource: SourceRecoveryHomeSource = {
  id: "synthetic-preview-source",
  reference: "synth-passport-agreement-001",
  filename: "Synthetic service agreement excerpt",
};
const previewSourceText = "Synthetic agreement excerpt: The service term is 30 days, with a written notice requirement.";
const previewCitation: SourceRecoveryHomeCitation = {
  quote: "The service term is 30 days,",
  startByte: 29,
  endByte: 57,
};

function statusLabel(status: SourceRecoveryHomeStatus): string {
  switch (status) {
    case "protected": return "OWNER-VERIFIED SERVICE READBACK";
    case "session": return "SYNTHETIC SESSION ONLY";
    case "empty": return "NO SOURCE IN SERVICE YET";
    case "loading": return "CONNECTING TO BHG SERVICE";
    case "unavailable": return "SERVICE READBACK UNAVAILABLE";
    case "locked": return "LOCKED · SAMPLE ONLY";
  }
}

function decisionLabel(decision: SourceRecoveryHomeDecision | null): string {
  if (!decision) return "No owner-accepted decision is attached to this source yet.";
  if (decision.status === "current") return `Current owner decision · v${decision.version}`;
  if (decision.status === "superseded") return `Superseded · v${decision.version}`;
  if (decision.status === "conflict") return `Conflicting decision · v${decision.version}`;
  return `Needs owner review · v${decision.version}`;
}

export function SourceRecoveryHome({
  status,
  source,
  sourceText = null,
  citation,
  decision,
  citationLoading = false,
  syntheticWalkthroughHref,
  onRetry,
  onOpenSourceReview,
  onOpenDraftReview,
}: SourceRecoveryHomeProps) {
  const usingSample = source === null;
  const visibleSource = source ?? previewSource;
  const visibleCitation = citation ?? (usingSample ? previewCitation : null);
  const visibleSourceText = usingSample ? previewSourceText : sourceText;
  const canReview = status === "protected" || status === "session" || status === "empty";
  const recoveryText = usingSample
    ? status === "empty"
      ? "BHG is connected but has not returned a source yet. This synthetic sample is illustrative and has not been saved to Passport."
      : status === "loading"
        ? "BHG is loading the service-owned source list. The sample shown here is illustrative until the service readback arrives."
        : status === "unavailable"
          ? "BHG could not read the service. This sample is illustrative only; retry after restarting the BHG core."
          : "This is an illustrative synthetic source, not a Passport record. The protected service has not returned owner-authorized source data."
    : status === "protected"
      ? "The source and decision below came from the owner-authorized BHG service readback for this session. After a service restart, sign in again and this screen reloads the same stored citation."
      : "This source is available in the current synthetic process session only. It is not protected persistence and will not survive a service restart.";

  return (
    <section className="wb-card wb-source-recovery-home" aria-labelledby="wb-source-recovery-title">
      <header className="wb-source-recovery-header">
        <div>
          <span className="wb-overline">FIRST WORKFLOW · SOURCE → DECISION → DRAFT</span>
          <h2 id="wb-source-recovery-title">Passport</h2>
        </div>
        <span className={`wb-source-recovery-state ${status}`} role="status">{statusLabel(status)}</span>
      </header>

      <div className="wb-source-recovery-content">
        <section className="wb-source-recovery-source" aria-label="Reviewed source and exact passage">
          <div className="wb-source-recovery-source-heading">
            <div><span className="wb-overline">SOURCE</span><h3>{visibleSource.filename}</h3></div>
            {visibleSource.sha256 && <code title="Source SHA-256">SHA-256 · {visibleSource.sha256}</code>}
          </div>
          <dl className="wb-source-recovery-meta">
            <div><dt>Source reference</dt><dd>{visibleSource.reference}</dd></div>
            {!usingSample && <div><dt>Source ID</dt><dd>{visibleSource.id}</dd></div>}
          </dl>
          <div className="wb-source-recovery-passage">
            <span className="wb-overline">EXACT CITED PASSAGE</span>
            {visibleCitation ? (
              <>
                {visibleSourceText && <SourceCitationContext text={visibleSourceText} citation={visibleCitation} />}
                <blockquote>{visibleCitation.quote}</blockquote>
                <small>UTF-8 bytes {visibleCitation.startByte}–{visibleCitation.endByte}</small>
              </>
            ) : citationLoading ? (
              <p role="status">Checking the stored citation against the source bytes…</p>
            ) : visibleSourceText ? (
              <p role="alert">The saved citation does not match the loaded source bytes. BHG is withholding it until a fresh source review.</p>
            ) : (
              <p>No verified citation is available for this source. Open source review and select the exact passage.</p>
            )}
          </div>
        </section>

        <section className="wb-source-recovery-decision" aria-label="Owner decision and next action">
          <div className="wb-source-recovery-decision-heading">
            <span className="wb-overline">DECISION</span>
            <span className={`wb-source-recovery-decision-state ${decision?.status ?? "empty"}`}>{decisionLabel(decision)}</span>
          </div>
          {decision ? (
            <div className="wb-source-recovery-assertion">
              <strong>{decision.predicate}</strong>
              <p>{decision.value}</p>
            </div>
          ) : (
            <div className="wb-source-recovery-assertion empty">
              <strong>Not accepted yet</strong>
              <p>Review the quoted passage and record what you decide it means.</p>
            </div>
          )}
          <p className="wb-source-recovery-recovery-note">{recoveryText}</p>
          <p className="wb-source-recovery-draft-note">Draft review rechecks this source and its current assertion. An amended source requires fresh review; provider dispatch remains gated.</p>
          <div className="wb-source-recovery-actions">
            <button className="wb-button secondary" type="button" onClick={onOpenSourceReview} disabled={!canReview}>
              <BHGActionIcon name="document" /> {decision ? "Review or amend source" : "Open source review"}
            </button>
            <button className="wb-button primary" type="button" onClick={onOpenDraftReview} disabled={!canReview || !decision}>
              <BHGActionIcon name="edit" /> Review corrected draft
            </button>
            {syntheticWalkthroughHref && <a className="wb-button secondary" href={syntheticWalkthroughHref}><BHGActionIcon name="arrow" /> Try synthetic Documents &amp; Watch walkthrough</a>}
            <a className="wb-button secondary" href={getBHGWorkbenchHref("continuity")}><BHGActionIcon name="arrow" /> Open Continuity workbench</a>
          </div>
          {status === "empty" && (
            <div className="wb-source-recovery-next-step" role="note">
              <strong>Next: import a synthetic source.</strong>
              <p>Open Evidence, select a test document, review its exact passage, then record your decision.</p>
              <button className="wb-button secondary" type="button" onClick={onOpenSourceReview}>Open source review</button>
            </div>
          )}
          {status === "locked" && (
            <div className="wb-source-recovery-next-step" role="note">
              <strong>Next: unlock the owner workflow safely.</strong>
              <p>In the installed BHG app, click the gold “Set up Windows Hello or a security key” button in the owner panel and complete the Windows Security prompt. The link below only moves to that button; it does not start Hello.</p>
              <a className="wb-button secondary" href="#owner-verification">Go to the Windows Hello setup button</a>
            </div>
          )}
          {status === "unavailable" && (
            <div className="wb-source-recovery-next-step" role="note">
              <strong>Next: restore the local service connection.</strong>
              <p>Restart BHG from the identified candidate, then recheck the service before reviewing or recovering a source.</p>
              {onRetry && <button className="wb-button secondary" type="button" onClick={onRetry}>Retry service readback</button>}
            </div>
          )}
        </section>
      </div>
    </section>
  );
}

function SourceCitationContext({ text, citation }: { text: string; citation: SourceRecoveryHomeCitation }) {
  if (typeof TextEncoder === "undefined" || typeof TextDecoder === "undefined") return null;
  try {
    const bytes = new TextEncoder().encode(text);
    if (citation.startByte < 0 || citation.endByte > bytes.byteLength) return null;
    const start = new TextDecoder("utf-8", { fatal: true }).decode(bytes.slice(0, citation.startByte)).length;
    const end = start + citation.quote.length;
    if (text.slice(start, end) !== citation.quote) return null;
    const contextStart = Math.max(0, start - 80);
    const contextEnd = Math.min(text.length, end + 100);
    return <p className="wb-source-recovery-context" aria-label="Source passage in context">
      {contextStart > 0 && "…"}{text.slice(contextStart, start)}<mark>{citation.quote}</mark>{text.slice(end, contextEnd)}{contextEnd < text.length && "…"}
    </p>;
  } catch {
    return null;
  }
}
