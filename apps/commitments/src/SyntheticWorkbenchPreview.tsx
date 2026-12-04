import { useEffect, useRef, useState } from "react";
import { getEditionForDate } from "../../shared/SeasonalExperience";
import { BrandIdentity } from "../../shared/BrandIdentity";
import SyntheticEvidencePreview, { advanceSyntheticEvidencePreview, type SyntheticEvidencePreviewStep } from "./SyntheticEvidencePreview";
import SyntheticPaperlessPreview, { advanceSyntheticPaperlessPreview, initialSyntheticPaperlessPreview, ORIGINAL_RATE_CENTS, type SyntheticPaperlessPreviewAction, type SyntheticPaperlessPreviewState } from "./SyntheticPaperlessPreview";
import SyntheticPayPalReadbackPreview, { advanceSyntheticPayPalPreview, type SyntheticPayPalPreviewAction, type SyntheticPayPalPreviewState } from "./SyntheticPayPalReadbackPreview";
import {
  clearSyntheticJudgeCase,
  readSyntheticJudgeCase,
  writeSyntheticJudgeCase,
  SYNTHETIC_JUDGE_CASE_ID,
  resolveSyntheticJudgeCaseId,
  type SyntheticJudgeCase,
} from "../../shared/synthetic-judge-case";
import "./synthetic-preview.css";

const modules = [
  {
    id: "evidence",
    label: "EVIDENCE & AGREEMENTS",
    title: "Keep each claim tied to its source.",
    state: "Review before accepting",
    tone: "copper",
    details: [
      "Walk through a fixed synthetic agreement passage and its prewritten proposal.",
      "Review the exact quote and source reference before accepting the preview item.",
      "This path uses browser memory only; it does not import, call a model, or contact BHG APIs.",
    ],
  },
  {
    id: "continuity",
    label: "CONTINUITY",
    title: "Keep personal context under your control.",
    state: "Storage qualification required",
    tone: "green",
    details: [
      "Notes, plans, and their wording history belong in the owner-controlled workspace.",
      "Durable storage stays blocked until key recovery, backup, restore quarantine, and deletion are qualified.",
      "No personal note or plan appears in this synthetic preview.",
    ],
  },
  {
    id: "agents",
    label: "AGENTS & WAKE QUEUE",
    title: "An event can queue an agent for review.",
    state: "Queued does not mean running",
    tone: "blue",
    details: [
      "A future event connector can wake only the profiles subscribed to that event.",
      "The owner reviews the scoped context before a qualified runtime receives it.",
      "This card contains no email, calendar, or agent-session data.",
    ],
  },
  {
    id: "watch",
    label: "DOCUMENTS & WATCH",
    title: "See which source change makes a review stale.",
    state: "Synthetic V1 → V2 review",
    tone: "violet",
    details: [
      "Review an original synthetic agreement, enter a revised hourly rate, and inspect its exact passage.",
      "A changed rate stales only its dependent approval example; the separate mileage review stays current.",
      "This fixed case saves synthetic review state in browser-profile localStorage and does not call the connector API or queue an agent.",
    ],
  },
  {
    id: "payments",
    label: "PAYPAL & OPERATIONS",
    title: "Preview the exact draft and its evidence.",
    state: "Provider dispatch disabled",
    tone: "gold",
    details: [
      "The first payment workflow is an owner-reviewed Sandbox invoice draft with readback and reconciliation.",
      "Provider credentials and external requests stay disabled until the isolation and execution gates qualify.",
      "Invoice sending and payment recording remain separate later operations.",
    ],
  },
  {
    id: "research",
    label: "RESEARCH & MCP",
    title: "Keep connected tools bounded and visible.",
    state: "No live source status implied",
    tone: "silver",
    details: [
      "Each tool will show its purpose, exact disclosure, returned evidence, and current permission.",
      "A plan or model suggestion does not authorize a tool call or external action.",
      "This preview connects to no MCP server or research service.",
    ],
  },
] as const;

type PreviewModule = (typeof modules)[number];

function loadJudgeCase(initialRateCents: number): { item: SyntheticJudgeCase; error: string } {
  try {
    if (!resolveSyntheticJudgeCaseId(window.location.search)) {
      throw new Error("This link does not identify the fixed synthetic judge case.");
    }
    return { item: readSyntheticJudgeCase(), error: "" };
  } catch (cause) {
    return {
      item: {
        schemaVersion: 1,
        caseId: "northstar-workshop-001",
        commitments: initialSyntheticPaperlessPreview(initialRateCents),
        continuity: { entranceVersion: 1, entrance: "North entrance" },
      },
      error: cause instanceof Error ? cause.message : "The browser-profile judge case could not be read.",
    };
  }
}

export default function SyntheticWorkbenchPreview({ initialDemo = null, initialRateCents = ORIGINAL_RATE_CENTS }: { initialDemo?: "documents-watch" | null; initialRateCents?: number } = {}) {
  const [activeModule, setActiveModule] = useState<PreviewModule | null>(() =>
    initialDemo === "documents-watch" ? modules.find((module) => module.id === "watch") ?? null : null,
  );
  const [evidenceStep, setEvidenceStep] = useState<SyntheticEvidencePreviewStep>("intro");
  const [loadedJudgeCase] = useState(() => loadJudgeCase(initialRateCents));
  const [paperlessState, setPaperlessState] = useState<SyntheticPaperlessPreviewState>(() => loadedJudgeCase.item.commitments);
  const [judgeCaseError, setJudgeCaseError] = useState(loadedJudgeCase.error);
  const [paypalState, setPayPalState] = useState<SyntheticPayPalPreviewState>("review");
  const dialogRef = useRef<HTMLElement | null>(null);
  const edition = getEditionForDate(new Date());

  useEffect(() => {
    if (!activeModule) return;
    const previousOverflow = document.body.style.overflow;
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    document.body.style.overflow = "hidden";
    const panel = dialogRef.current;
    const focusable = () => panel?.querySelectorAll<HTMLElement>("button:not([disabled]), a[href], [tabindex]:not([tabindex='-1'])");
    focusable()?.[0]?.focus();
    function handleKey(event: KeyboardEvent) {
      if (event.key === "Escape") setActiveModule(null);
      if (event.key !== "Tab") return;
      const controls = focusable();
      if (!controls || controls.length === 0) {
        event.preventDefault();
        panel?.focus();
        return;
      }
      const first = controls[0];
      const last = controls[controls.length - 1];
      if (!panel?.contains(document.activeElement) || (!event.shiftKey && document.activeElement === last)) {
        event.preventDefault();
        first.focus();
      } else if (event.shiftKey && document.activeElement === first) {
        event.preventDefault();
        last.focus();
      }
    }
    window.addEventListener("keydown", handleKey);
    return () => {
      document.body.style.overflow = previousOverflow;
      window.removeEventListener("keydown", handleKey);
      previousFocus?.focus();
    };
  }, [activeModule]);

  const privateWorkspaceURL = `${window.location.pathname}?view=workbench`;
  const judgeJourneyURL = new URL(window.location.pathname, window.location.href);
  judgeJourneyURL.searchParams.set("view", "workbench");
  judgeJourneyURL.searchParams.set("mode", "synthetic-preview");
  judgeJourneyURL.searchParams.set("demo", "documents-watch");
  judgeJourneyURL.searchParams.set("case_id", SYNTHETIC_JUDGE_CASE_ID);

  return (
    <main className="bhg-page synthetic-preview-page" data-theme={edition.id}>
      <header className="synthetic-preview-header">
        <BrandIdentity className="synthetic-preview-brand" href={window.location.pathname} label="COMMITMENTS" ariaLabel="BHG Commitments synthetic preview" />
        <div className="synthetic-preview-header-state"><span className="synthetic-preview-dot" />SYNTHETIC PREVIEW</div>
        <a className="synthetic-preview-return" href={privateWorkspaceURL}>Private workspace status <span aria-hidden="true">↗</span></a>
      </header>

      <section className="synthetic-preview-shell" aria-labelledby="synthetic-preview-title">
        <div className="synthetic-preview-hero">
          <div>
            <span className="synthetic-preview-kicker">LOCAL PRODUCT PREVIEW · PRIVATE APIs LOCKED</span>
            <h1 id="synthetic-preview-title">Your context. Your AI. Your call.</h1>
            <p>One calm overview for evidence, continuity, agents, change review, and action—each with a clear status and a focused place to work.</p>
            <a className="synthetic-preview-action synthetic-preview-invoice-link" href={judgeJourneyURL.toString()}>Open variable-rate judge journey</a>
          </div>
          <aside className="synthetic-preview-boundary" aria-label="Current development security limits">
            <span className="synthetic-preview-overline">CURRENT DEVELOPMENT LIMITS</span>
            <strong>Private workspace locked</strong>
            <span>Same-user isolation is not qualified.</span>
            <span>Provider dispatch stays disabled.</span>
          </aside>
        </div>

        <p className="synthetic-preview-notice" role="note">
          <strong>Synthetic preview.</strong> The Watch judge case uses one fixed browser-profile localStorage record shared with Continuity; the other examples use page memory. This page makes no BHG private-data API, model, MCP, connector, or PayPal request. The shared case reopens by ID after reload.
        </p>

        <section className="synthetic-preview-grid" aria-label="BHG workflow preview">
          {modules.map((module, index) => (
            <button
              className={`synthetic-preview-card tone-${module.tone}`}
              key={module.id}
              type="button"
              aria-haspopup="dialog"
              aria-label={`Open ${module.label.toLowerCase()} synthetic preview`}
              onClick={() => {
                if (module.id === "evidence") setEvidenceStep("intro");
                if (module.id === "payments") setPayPalState("review");
                setActiveModule(module);
              }}
            >
              <span className="synthetic-preview-card-top"><span>{module.label}</span><span>0{index + 1}</span></span>
              <span className="synthetic-preview-orb" aria-hidden="true"><span /></span>
              <strong>{module.title}</strong>
              <span className="synthetic-preview-card-state">{module.state}</span>
              <span className="synthetic-preview-open">Open overview <span aria-hidden="true">↗</span></span>
            </button>
          ))}
        </section>

        <footer className="synthetic-preview-footer">
          <span>DEVELOPMENT MODE · SESSION DATA BLOCKED</span>
          <a href={privateWorkspaceURL}>Recheck private workspace <span aria-hidden="true">→</span></a>
        </footer>
      </section>

      {activeModule && (
        <div className="synthetic-preview-overlay" onMouseDown={(event) => { if (event.target === event.currentTarget) setActiveModule(null); }}>
          <section ref={dialogRef} className={`synthetic-preview-dialog tone-${activeModule.tone}`} role="dialog" aria-modal="true" aria-labelledby="synthetic-preview-dialog-title" tabIndex={-1}>
            <BrandIdentity className="synthetic-preview-dialog-brand" href={judgeJourneyURL.toString()} label="COMMITMENTS" ariaLabel="BHG Commitments synthetic preview" />
            <header>
              <div><span className="synthetic-preview-overline">{activeModule.label} · {activeModule.id === "watch" ? "LOCAL SYNTHETIC WORKFLOW" : "ILLUSTRATIVE"}</span><h2 id="synthetic-preview-dialog-title">{activeModule.title}</h2></div>
              <button className="synthetic-preview-close" type="button" onClick={() => setActiveModule(null)} aria-label="Close synthetic preview">×</button>
            </header>
            {activeModule.id === "evidence" ? (
              <SyntheticEvidencePreview
                step={evidenceStep}
                onAction={(action) => setEvidenceStep((current) => advanceSyntheticEvidencePreview(current, action))}
              />
            ) : activeModule.id === "watch" ? (
              <SyntheticPaperlessPreview
                state={paperlessState}
                onAction={(action: SyntheticPaperlessPreviewAction) => {
                  if (judgeCaseError) return;
                  const next = advanceSyntheticPaperlessPreview(paperlessState, action);
                  if (next === paperlessState) return;
                  try {
                    if (action === "RESET") {
                      clearSyntheticJudgeCase();
                    } else {
                      const latest = readSyntheticJudgeCase();
                      writeSyntheticJudgeCase({ ...latest, commitments: next });
                    }
                    setPaperlessState(next);
                    setJudgeCaseError("");
                  } catch (cause) {
                    setJudgeCaseError(cause instanceof Error ? cause.message : "The browser-profile judge case could not be saved.");
                  }
                }}
              />
            ) : activeModule.id === "payments" ? (
              <SyntheticPayPalReadbackPreview
                state={paypalState}
                onAction={(action: SyntheticPayPalPreviewAction) => setPayPalState((current) => advanceSyntheticPayPalPreview(current, action))}
              />
            ) : (
              <>
                <p className="synthetic-preview-dialog-state">{activeModule.state}</p>
                <ul>{activeModule.details.map((detail) => <li key={detail}>{detail}</li>)}</ul>
              </>
            )}
            {activeModule.id === "watch" && judgeCaseError && <p className="synthetic-preview-storage-error" role="alert">{judgeCaseError} The saved value was left untouched; this run cannot claim browser-profile reopening.</p>}
            <div className="synthetic-preview-dialog-actions">
              <span>{activeModule.id === "watch" ? "Synthetic only · Shared browser-profile case · No private API calls" : activeModule.id === "evidence" || activeModule.id === "payments" ? "Synthetic only · Page memory · No private API calls" : "Read-only preview · No private data loaded"}</span>
              <button className="synthetic-preview-action" type="button" onClick={() => setActiveModule(null)}>Back to overview</button>
            </div>
          </section>
        </div>
      )}
    </main>
  );
}
