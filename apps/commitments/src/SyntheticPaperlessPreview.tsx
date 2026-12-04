import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import { getBHGWorkbenchHref } from "../../shared/BrandIdentity";
import { SYNTHETIC_JUDGE_CASE_ID } from "../../shared/synthetic-judge-case";

export type SyntheticPaperlessVersion = "v1" | "v2";
export type SyntheticPaperlessPreviewStep = "intro" | "v1" | "v1-review" | "v1-saved" | "v2-review" | "impact" | "corrected-draft" | "approved-corrected-draft" | "receipt" | "disconnected";
export type SyntheticPaperlessPreviewAction =
  | "OPEN_FIXTURE" | "REVIEW_V1" | "IMPORT_V1" | "REVIEW_V2" | "IMPORT_V2"
  | "PREPARE_CORRECTED_DRAFT" | "APPROVE_CORRECTED_DRAFT" | "SHOW_RECEIPT" | "DISCONNECT" | "RECONNECT" | "TRY_ANOTHER_RATE" | "RESET"
  | { type: "SET_RATE"; rateCents: number };

export const SYNTHETIC_HOURS = 4;
export const ORIGINAL_RATE_CENTS = 10_000;
export const MIN_RATE_CENTS = 1;
export const MAX_RATE_CENTS = 999_999;

export type SyntheticPaperlessPreviewState = {
  step: SyntheticPaperlessPreviewStep;
  connected: boolean;
  importedVersions: SyntheticPaperlessVersion[];
  proposedRateCents: number;
  dependentApproval: "not-created" | "current" | "stale";
  unrelatedApproval: "current";
  correctedApproval: "not-approved" | "approved";
};

function amountText(cents: number): string {
  return `${Math.floor(cents / 100)}.${(cents % 100).toString().padStart(2, "0")}`;
}

export function formatSyntheticUSD(cents: number): string {
  return `USD ${amountText(cents)}`;
}

export function parseSyntheticRateInput(value: string): number | null {
  const match = /^(\d{1,4})(?:\.(\d{1,2}))?$/.exec(value.trim());
  if (!match) return null;
  const fraction = (match[2] ?? "").padEnd(2, "0");
  const cents = Number(match[1]) * 100 + Number(fraction || "0");
  return Number.isSafeInteger(cents) && cents >= MIN_RATE_CENTS && cents <= MAX_RATE_CENTS ? cents : null;
}

export function syntheticPaperlessRateInput(cents: number): string {
  return amountText(cents);
}

export function buildSyntheticPaperlessV2(rateCents: number) {
  const totalCents = rateCents * SYNTHETIC_HOURS;
  const quote = `[SYNTHETIC AMENDMENT] Northstar Demo Services changes the rate to ${formatSyntheticUSD(rateCents)} per hour for the same ${SYNTHETIC_HOURS} hours, for a total of ${formatSyntheticUSD(totalCents)}.`;
  return {
    sourceText: `${quote}\nThis agreement is fabricated for the BHG preview.\n`,
    quote,
    rateCents,
    totalCents,
  };
}

export function syntheticContinuityJudgeHref(): string {
  const path = getBHGWorkbenchHref("continuity");
  if (typeof window === "undefined") {
    return `/continuity/?view=workbench&mode=synthetic-preview&case_id=${SYNTHETIC_JUDGE_CASE_ID}`;
  }
  const target = new URL(path, window.location.href);
  target.searchParams.set("view", "workbench");
  target.searchParams.set("mode", "synthetic-preview");
  target.searchParams.set("case_id", SYNTHETIC_JUDGE_CASE_ID);
  return target.toString();
}

export const syntheticPaperlessFixture = {
  documentID: "paperless-synthetic-contractor-agreement",
  title: "Synthetic Northstar contractor agreement",
  versions: {
    v1: {
      sourceText: "[SYNTHETIC] Northstar Demo Services approved 4 hours at USD 100.00 per hour, for a total of USD 400.00.\nThis agreement is fabricated for the BHG preview.\n",
      quote: "[SYNTHETIC] Northstar Demo Services approved 4 hours at USD 100.00 per hour, for a total of USD 400.00.",
    },
    v2: buildSyntheticPaperlessV2(9500),
  },
  unrelatedApproval: "Synthetic mileage reimbursement review",
} as const;

export function initialSyntheticPaperlessPreview(proposedRateCents = ORIGINAL_RATE_CENTS): SyntheticPaperlessPreviewState {
  const rate = Number.isSafeInteger(proposedRateCents) && proposedRateCents >= MIN_RATE_CENTS && proposedRateCents <= MAX_RATE_CENTS
    ? proposedRateCents
    : ORIGINAL_RATE_CENTS;
  return {
    step: "intro",
    connected: false,
    importedVersions: [],
    proposedRateCents: rate,
    dependentApproval: "not-created",
    unrelatedApproval: "current",
    correctedApproval: "not-approved",
  };
}

export function advanceSyntheticPaperlessPreview(
  state: SyntheticPaperlessPreviewState,
  action: SyntheticPaperlessPreviewAction,
): SyntheticPaperlessPreviewState {
  if (typeof action !== "string") {
    if (action.type !== "SET_RATE" || state.step !== "v2-review" ||
      !Number.isSafeInteger(action.rateCents) || action.rateCents < MIN_RATE_CENTS || action.rateCents > MAX_RATE_CENTS) return state;
    return { ...state, proposedRateCents: action.rateCents };
  }
  if (action === "RESET") return initialSyntheticPaperlessPreview();
  if (action === "DISCONNECT" && state.connected && ["impact", "receipt"].includes(state.step)) return { ...state, connected: false, step: "disconnected" };
  if (action === "RECONNECT" && !state.connected && state.step === "disconnected") {
    return { ...state, connected: true, step: state.correctedApproval === "approved" ? "receipt" : "impact" };
  }
  if (action === "TRY_ANOTHER_RATE" && state.connected && state.step === "receipt" &&
      state.correctedApproval === "approved" && state.dependentApproval === "stale" && state.importedVersions.includes("v2")) {
    return { ...state, correctedApproval: "not-approved", step: "v2-review" };
  }

  if (state.step === "intro" && action === "OPEN_FIXTURE") return { ...state, connected: true, step: "v1" };
  if (state.step === "v1" && action === "REVIEW_V1") return { ...state, step: "v1-review" };
  if (state.step === "v1-review" && action === "IMPORT_V1") {
    return { ...state, importedVersions: ["v1"], dependentApproval: "current", step: "v1-saved" };
  }
  if (state.step === "v1-saved" && action === "REVIEW_V2" && state.connected) return { ...state, step: "v2-review" };
  if (state.step === "v2-review" && action === "IMPORT_V2" && state.proposedRateCents !== ORIGINAL_RATE_CENTS && state.importedVersions.includes("v1")) {
    return {
      ...state,
      importedVersions: ["v1", "v2"],
      dependentApproval: "stale",
      unrelatedApproval: "current",
      correctedApproval: "not-approved",
      step: "impact",
    };
  }
  if (state.step === "impact" && action === "PREPARE_CORRECTED_DRAFT" &&
      state.importedVersions.includes("v2") && state.dependentApproval === "stale" && state.unrelatedApproval === "current") {
    return { ...state, correctedApproval: "not-approved", step: "corrected-draft" };
  }
  if (state.step === "corrected-draft" && action === "APPROVE_CORRECTED_DRAFT" &&
      state.importedVersions.includes("v2") && state.dependentApproval === "stale" && state.unrelatedApproval === "current") {
    return { ...state, correctedApproval: "approved", step: "approved-corrected-draft" };
  }
  if (state.step === "approved-corrected-draft" && action === "SHOW_RECEIPT" &&
      state.correctedApproval === "approved" && state.dependentApproval === "stale" && state.unrelatedApproval === "current") {
    return { ...state, step: "receipt" };
  }
  return state;
}

function ActionButton({ children, disabled, onClick }: { children: ReactNode; disabled?: boolean; onClick: () => void }) {
  return <button className="synthetic-preview-action" type="button" disabled={disabled} onClick={onClick}>{children}</button>;
}

export default function SyntheticPaperlessPreview({ state, onAction }: {
  state: SyntheticPaperlessPreviewState;
  onAction: (action: SyntheticPaperlessPreviewAction) => void;
}) {
  const [confirmV1, setConfirmV1] = useState(false);
  const [confirmV2, setConfirmV2] = useState(false);
  const [confirmCorrectedDraft, setConfirmCorrectedDraft] = useState(false);
  const [rateInput, setRateInput] = useState(() => syntheticPaperlessRateInput(state.proposedRateCents));
  useEffect(() => {
    setRateInput(syntheticPaperlessRateInput(state.proposedRateCents));
    setConfirmV2(false);
    setConfirmCorrectedDraft(false);
  }, [state.step, state.proposedRateCents]);
  const parsedRateCents = parseSyntheticRateInput(rateInput);
  const selectedRateCents = parsedRateCents ?? state.proposedRateCents;
  const v2 = buildSyntheticPaperlessV2(state.proposedRateCents);
  const rateChanged = state.proposedRateCents !== ORIGINAL_RATE_CENTS;
  const reset = () => {
    setConfirmV1(false);
    setConfirmV2(false);
    setConfirmCorrectedDraft(false);
    onAction("RESET");
  };
  const editRate = (value: string) => {
    setRateInput(value);
    setConfirmV2(false);
    const cents = parseSyntheticRateInput(value);
    if (cents !== null) onAction({ type: "SET_RATE", rateCents: cents });
  };
  const continuityLink = <a className="synthetic-preview-action synthetic-paperless-continuity-link" href={syntheticContinuityJudgeHref()}>Continue this sample in Continuity</a>;

  return (
    <div className="synthetic-evidence-step synthetic-paperless-preview" aria-live="polite">
      <p className="synthetic-preview-dialog-state">FIXED DOCUMENT FIXTURE · NO NETWORK OR API</p>
      {state.step === "intro" && (
        <>
          <h3>Review a source change</h3>
          <p>This account-free walkthrough uses original synthetic versions. It stores this fixed case in browser-profile localStorage so Commitments and Continuity can reopen it by ID; it does not call a connector, create a BHG event, or wake an agent.</p>
          <ActionButton onClick={() => onAction("OPEN_FIXTURE")}>Open synthetic document</ActionButton>
        </>
      )}

      {state.step === "v1" && (
        <>
          <div className="synthetic-paperless-status">Synthetic fixture open · V1 not imported</div>
          <h3>{syntheticPaperlessFixture.title} · V1</h3>
          <p className="synthetic-evidence-source-line">Source reference: fixture://paperless/{syntheticPaperlessFixture.documentID}/v1</p>
          <pre className="synthetic-paperless-source">{syntheticPaperlessFixture.versions.v1.sourceText}</pre>
          <blockquote>{syntheticPaperlessFixture.versions.v1.quote}</blockquote>
          <ActionButton onClick={() => onAction("REVIEW_V1")}>Review this exact passage</ActionButton>
        </>
      )}

      {state.step === "v1-review" && (
        <>
          <p className="synthetic-preview-overline">UNTRUSTED SYNTHETIC SOURCE · V1</p>
          <h3>Confirm the passage you reviewed</h3>
          <blockquote>{syntheticPaperlessFixture.versions.v1.quote}</blockquote>
          <label className="synthetic-paperless-confirm">
            <input type="checkbox" checked={confirmV1} onChange={(event) => setConfirmV1(event.target.checked)} />
            <span>I reviewed this exact synthetic passage and source reference.</span>
          </label>
          <ActionButton disabled={!confirmV1} onClick={() => onAction("IMPORT_V1")}>Add V1 to the shared judge case</ActionButton>
        </>
      )}

      {state.step === "v1-saved" && (
        <>
          <p className="synthetic-preview-overline">SHARED BROWSER-PROFILE JUDGE CASE</p>
          <h3>V1 preview item · 4 hours × USD 100.00 = USD 400.00</h3>
          <p>Source: fixture://paperless/{syntheticPaperlessFixture.documentID}/v1</p>
          <p>Dependent approval example: <strong>current against V1</strong></p>
          <ActionButton onClick={() => onAction("REVIEW_V2")}>Review the V2 change</ActionButton>
        </>
      )}

      {state.step === "v2-review" && (
        <>
          <p className="synthetic-preview-overline">UNTRUSTED SYNTHETIC AMENDMENT · V2 DRAFT</p>
          <h3>{state.importedVersions.includes("v2") ? "Review another synthetic rate" : `${syntheticPaperlessFixture.title} · revised rate`}</h3>
          {state.importedVersions.includes("v2") && <p>The previous preview approval is no longer current for a changed rate. This replaces the fixed case’s V2 example and requires a fresh review; no provider invoice or receipt exists.</p>}
          <p className="synthetic-evidence-source-line">Source reference: fixture://paperless/{syntheticPaperlessFixture.documentID}/v2</p>
          <label className="synthetic-paperless-rate" htmlFor="synthetic-paperless-rate">
            <span>New hourly rate (USD)</span>
            <input id="synthetic-paperless-rate" type="text" inputMode="decimal" autoComplete="off" value={rateInput} onChange={(event) => editRate(event.target.value)} aria-describedby="synthetic-paperless-rate-help" />
          </label>
          <p id="synthetic-paperless-rate-help" className="synthetic-paperless-rate-result">
            V1: 4 hours × USD 100.00 = USD 400.00. Proposed V2: 4 hours × {formatSyntheticUSD(selectedRateCents)} = {formatSyntheticUSD(selectedRateCents * SYNTHETIC_HOURS)}.
          </p>
          {parsedRateCents === null && <p className="synthetic-paperless-rate-error" role="alert">Enter a positive rate up to USD 9,999.99 with no more than two decimal places.</p>}
          {parsedRateCents !== null && <>
            <pre className="synthetic-paperless-source">{buildSyntheticPaperlessV2(parsedRateCents).sourceText}</pre>
            <blockquote>{buildSyntheticPaperlessV2(parsedRateCents).quote}</blockquote>
          </>}
          <label className="synthetic-paperless-confirm">
            <input type="checkbox" checked={confirmV2} onChange={(event) => setConfirmV2(event.target.checked)} />
            <span>I reviewed this exact rate and source passage. Importing it does not approve an external action.</span>
          </label>
          <ActionButton disabled={!confirmV2 || parsedRateCents === null || !rateChanged} onClick={() => onAction("IMPORT_V2")}>Add this V2 rate to the shared judge case</ActionButton>
          <p className="synthetic-paperless-disclosure">The rate edit creates an original synthetic amendment and saves this fixed case in browser-profile localStorage. V1 remains unchanged; neither source is fetched from Cisco or another provider.</p>
        </>
      )}

      {state.step === "impact" && (
        <>
          <p className="synthetic-preview-overline">SYNTHETIC SOURCE IMPACT</p>
          <h3>4 hours · USD 100.00 → {formatSyntheticUSD(state.proposedRateCents)} per hour · USD 400.00 → {formatSyntheticUSD(v2.totalCents)}</h3>
          <p>The source-linked preview now points to V2. Only the approval example that depended on V1 becomes stale.</p>
          <details className="synthetic-paperless-source-citation"><summary>Inspect the new rate source</summary><p>fixture://paperless/{syntheticPaperlessFixture.documentID}/v2</p><blockquote>{v2.quote}</blockquote></details>
          <dl>
            <div><dt>V1 preview item</dt><dd>Retained in the browser-profile case · source version V1</dd></div>
            <div><dt>V2 preview item</dt><dd>Added to the browser-profile case · source version V2</dd></div>
            <div><dt>Storage scope</dt><dd>Browser-profile localStorage · fixed case {SYNTHETIC_JUDGE_CASE_ID}</dd></div>
            <div><dt>Dependent approval</dt><dd>{state.dependentApproval}</dd></div>
            <div><dt>{syntheticPaperlessFixture.unrelatedApproval}</dt><dd>{state.unrelatedApproval}</dd></div>
            <div><dt>Agent wake / provider action</dt><dd>None · this preview calls no API</dd></div>
          </dl>
          <ActionButton onClick={() => onAction("PREPARE_CORRECTED_DRAFT")}>Review the corrected draft preview</ActionButton>
          {continuityLink}
          <ActionButton onClick={() => onAction("DISCONNECT")}>Disconnect this preview fixture</ActionButton>
        </>
      )}

      {state.step === "corrected-draft" && (
        <>
          <p className="synthetic-preview-overline">SHARED CASE DRAFT PREVIEW · NO PROVIDER ACTION</p>
          <h3>Corrected draft preview · {formatSyntheticUSD(v2.totalCents)}</h3>
          <p className="synthetic-evidence-source-line">Source reference: fixture://paperless/{syntheticPaperlessFixture.documentID}/v2</p>
          <blockquote>{v2.quote}</blockquote>
          <dl>
            <div><dt>Prior V1 approval</dt><dd>STALE · refused for this corrected draft</dd></div>
            <div><dt>Corrected V2 approval</dt><dd>Fresh review required</dd></div>
            <div><dt>{syntheticPaperlessFixture.unrelatedApproval}</dt><dd>{state.unrelatedApproval}</dd></div>
            <div><dt>Recipient</dt><dd>Northstar Demo Services · synthetic</dd></div>
            <div><dt>Line item</dt><dd>4 hours × {formatSyntheticUSD(state.proposedRateCents)} per hour</dd></div>
            <div><dt>Invoice total</dt><dd>{formatSyntheticUSD(v2.totalCents)} · 4 × {amountText(state.proposedRateCents)}</dd></div>
            <div><dt>Provider action</dt><dd>None · no invoice is created or sent</dd></div>
          </dl>
          {continuityLink}
          <label className="synthetic-paperless-confirm">
            <input type="checkbox" checked={confirmCorrectedDraft} onChange={(event) => setConfirmCorrectedDraft(event.target.checked)} />
            <span>I approve only this corrected synthetic example for a browser-profile receipt.</span>
          </label>
          <ActionButton disabled={!confirmCorrectedDraft} onClick={() => onAction("APPROVE_CORRECTED_DRAFT")}>Record fresh synthetic approval</ActionButton>
        </>
      )}

      {state.step === "approved-corrected-draft" && (
        <>
          <p className="synthetic-preview-overline">BROWSER-PROFILE SYNTHETIC APPROVAL</p>
          <h3>Fresh review is bound to V2</h3>
          <p>The old USD 400.00 approval remains stale and refused. This preview approval applies only to the corrected {formatSyntheticUSD(v2.totalCents)} example; it is not a BHG owner approval or provider authorization.</p>
          <dl>
            <div><dt>V1 dependent approval</dt><dd>{state.dependentApproval}</dd></div>
            <div><dt>Corrected V2 approval</dt><dd>{state.correctedApproval}</dd></div>
            <div><dt>{syntheticPaperlessFixture.unrelatedApproval}</dt><dd>{state.unrelatedApproval}</dd></div>
          </dl>
          {continuityLink}
          <ActionButton onClick={() => onAction("SHOW_RECEIPT")}>Show synthetic preview receipt</ActionButton>
        </>
      )}

      {state.step === "receipt" && (
        <>
          <p className="synthetic-preview-overline">SYNTHETIC PREVIEW RECEIPT</p>
          <h3>Corrected draft example reviewed</h3>
          <p className="synthetic-paperless-status">BROWSER-PROFILE SAMPLE ONLY · NO PAYPAL INVOICE OR PROVIDER RECEIPT</p>
          <dl>
            <div><dt>Preview receipt</dt><dd><code>SYNTHETIC-PREVIEW-RECEIPT-001</code></dd></div>
            <div><dt>Source version</dt><dd>V2 · 4 hours × {formatSyntheticUSD(state.proposedRateCents)} = {formatSyntheticUSD(v2.totalCents)}</dd></div>
            <div><dt>Rate source</dt><dd>fixture://paperless/{syntheticPaperlessFixture.documentID}/v2</dd></div>
            <div><dt>Approved preview total</dt><dd>{formatSyntheticUSD(v2.totalCents)}</dd></div>
            <div><dt>Prior V1 approval</dt><dd>{state.dependentApproval} · refused</dd></div>
            <div><dt>Fresh V2 approval</dt><dd>{state.correctedApproval} · browser-profile example only</dd></div>
            <div><dt>{syntheticPaperlessFixture.unrelatedApproval}</dt><dd>{state.unrelatedApproval}</dd></div>
            <div><dt>Invoice status</dt><dd>DRAFT PREVIEW · NOT CREATED OR SENT</dd></div>
            <div><dt>Provider calls / writes</dt><dd>None</dd></div>
          </dl>
          <details className="synthetic-paperless-source-citation" aria-label="Cited V2 source passage">
            <summary>Open the cited V2 passage</summary>
            <p className="synthetic-evidence-source-line">fixture://paperless/{syntheticPaperlessFixture.documentID}/v2</p>
            <blockquote>{v2.quote}</blockquote>
          </details>
          {continuityLink}
          <ActionButton onClick={() => onAction("TRY_ANOTHER_RATE")}>Try another rate</ActionButton>
          <ActionButton onClick={() => onAction("DISCONNECT")}>Disconnect this preview fixture</ActionButton>
        </>
      )}

      {state.step === "disconnected" && (
        <>
          <p className="synthetic-preview-overline">PREVIEW FIXTURE DISCONNECTED</p>
          <h3>Browser-profile copies remain in the shared judge case</h3>
          <p>Disconnecting stops this walkthrough. It does not delete the fixed source or claim secure erasure.</p>
          <ul>
            {state.importedVersions.map((version) => (
              <li key={version}>{version.toUpperCase()} · {version === "v1" ? syntheticPaperlessFixture.versions.v1.quote : buildSyntheticPaperlessV2(state.proposedRateCents).quote}</li>
            ))}
          </ul>
          <p>Dependent approval: {state.dependentApproval} · unrelated approval: {state.unrelatedApproval}</p>
          {continuityLink}
          <ActionButton onClick={() => onAction("RECONNECT")}>Return to this synthetic case</ActionButton>
          <ActionButton onClick={reset}>Restart and clear the shared judge case</ActionButton>
        </>
      )}

      <p className="synthetic-paperless-disclosure">Synthetic demo only. No account, credential, real document, network request, model, event, agent wake, or provider write is involved. The fixed judge case uses only this browser profile's localStorage, shared by Commitments and Continuity on the same origin; it is not protected service storage. Reloading reopens the case by ID.</p>
    </div>
  );
}
