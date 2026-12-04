import { useState } from "react";
import type { ReactNode } from "react";

export type SyntheticPaperlessVersion = "v1" | "v2";
export type SyntheticPaperlessPreviewStep = "intro" | "v1" | "v1-review" | "v1-saved" | "v2-review" | "impact" | "disconnected";
export type SyntheticPaperlessPreviewAction = "OPEN_FIXTURE" | "REVIEW_V1" | "IMPORT_V1" | "REVIEW_V2" | "IMPORT_V2" | "DISCONNECT" | "RESET";

export type SyntheticPaperlessPreviewState = {
  step: SyntheticPaperlessPreviewStep;
  connected: boolean;
  importedVersions: SyntheticPaperlessVersion[];
  dependentApproval: "not-created" | "current" | "stale";
  unrelatedApproval: "current";
};

export const syntheticPaperlessFixture = {
  documentID: "paperless-synthetic-cafe-policy",
  title: "Synthetic Café rate policy",
  versions: {
    v1: {
      sourceText: "[SYNTHETIC] Café technicians receive $17 per hour under the current policy.\nThis Paperless fixture is not a real document.\n",
      quote: "[SYNTHETIC] Café technicians receive $17 per hour under the current policy.",
    },
    v2: {
      sourceText: "[SYNTHETIC] Café technicians receive $19 per hour under the revised policy.\nThis Paperless fixture is not a real document.\n",
      quote: "[SYNTHETIC] Café technicians receive $19 per hour under the revised policy.",
    },
  },
  unrelatedApproval: "Synthetic mileage reimbursement review",
} as const;

export function initialSyntheticPaperlessPreview(): SyntheticPaperlessPreviewState {
  return {
    step: "intro",
    connected: false,
    importedVersions: [],
    dependentApproval: "not-created",
    unrelatedApproval: "current",
  };
}

export function advanceSyntheticPaperlessPreview(
  state: SyntheticPaperlessPreviewState,
  action: SyntheticPaperlessPreviewAction,
): SyntheticPaperlessPreviewState {
  if (action === "RESET") return initialSyntheticPaperlessPreview();
  if (action === "DISCONNECT" && state.connected) return { ...state, connected: false, step: "disconnected" };

  if (state.step === "intro" && action === "OPEN_FIXTURE") return { ...state, connected: true, step: "v1" };
  if (state.step === "v1" && action === "REVIEW_V1") return { ...state, step: "v1-review" };
  if (state.step === "v1-review" && action === "IMPORT_V1") {
    return { ...state, importedVersions: ["v1"], dependentApproval: "current", step: "v1-saved" };
  }
  if (state.step === "v1-saved" && action === "REVIEW_V2" && state.connected) return { ...state, step: "v2-review" };
  if (state.step === "v2-review" && action === "IMPORT_V2" && state.importedVersions.includes("v1")) {
    return {
      ...state,
      importedVersions: ["v1", "v2"],
      dependentApproval: "stale",
      unrelatedApproval: "current",
      step: "impact",
    };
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
  const reset = () => {
    setConfirmV1(false);
    setConfirmV2(false);
    onAction("RESET");
  };

  return (
    <div className="synthetic-evidence-step synthetic-paperless-preview" aria-live="polite">
      <p className="synthetic-preview-dialog-state">FIXED DOCUMENT FIXTURE · NO NETWORK OR API</p>
      {state.step === "intro" && (
        <>
          <h3>Review a source change</h3>
          <p>This click-through uses two fixed synthetic versions. It stores preview state in this page only; it does not call the Paperless connector, create a BHG event, or wake an agent.</p>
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
          <ActionButton disabled={!confirmV1} onClick={() => onAction("IMPORT_V1")}>Add V1 to this page preview</ActionButton>
        </>
      )}

      {state.step === "v1-saved" && (
        <>
          <p className="synthetic-preview-overline">PAGE-MEMORY PASSPORT PREVIEW</p>
          <h3>V1 preview item · $17 per hour</h3>
          <p>Source: fixture://paperless/{syntheticPaperlessFixture.documentID}/v1</p>
          <p>Dependent approval example: <strong>current against V1</strong></p>
          <ActionButton onClick={() => onAction("REVIEW_V2")}>Review the V2 change</ActionButton>
        </>
      )}

      {state.step === "v2-review" && (
        <>
          <p className="synthetic-preview-overline">UNTRUSTED SYNTHETIC SOURCE · V2</p>
          <h3>{syntheticPaperlessFixture.title} · revised version</h3>
          <p className="synthetic-evidence-source-line">Source reference: fixture://paperless/{syntheticPaperlessFixture.documentID}/v2</p>
          <pre className="synthetic-paperless-source">{syntheticPaperlessFixture.versions.v2.sourceText}</pre>
          <blockquote>{syntheticPaperlessFixture.versions.v2.quote}</blockquote>
          <label className="synthetic-paperless-confirm">
            <input type="checkbox" checked={confirmV2} onChange={(event) => setConfirmV2(event.target.checked)} />
            <span>I reviewed the changed passage. Importing it does not approve an external action.</span>
          </label>
          <ActionButton disabled={!confirmV2} onClick={() => onAction("IMPORT_V2")}>Add V2 to this page preview</ActionButton>
        </>
      )}

      {state.step === "impact" && (
        <>
          <p className="synthetic-preview-overline">SYNTHETIC SOURCE IMPACT</p>
          <h3>$17 → $19 per hour</h3>
          <p>The source-linked preview now points to V2. Only the approval example that depended on V1 becomes stale.</p>
          <dl>
            <div><dt>V1 preview item</dt><dd>Retained in page memory · source version V1</dd></div>
            <div><dt>V2 preview item</dt><dd>Added in page memory · source version V2</dd></div>
            <div><dt>Dependent approval</dt><dd>{state.dependentApproval}</dd></div>
            <div><dt>{syntheticPaperlessFixture.unrelatedApproval}</dt><dd>{state.unrelatedApproval}</dd></div>
            <div><dt>Agent wake / provider action</dt><dd>None · this preview calls no API</dd></div>
          </dl>
          <ActionButton onClick={() => onAction("DISCONNECT")}>Disconnect this preview fixture</ActionButton>
        </>
      )}

      {state.step === "disconnected" && (
        <>
          <p className="synthetic-preview-overline">PREVIEW FIXTURE DISCONNECTED</p>
          <h3>Page-memory copies are still visible</h3>
          <p>Disconnecting stops this walkthrough. It does not delete the fixed source or claim secure erasure.</p>
          <ul>
            {state.importedVersions.map((version) => (
              <li key={version}>{version.toUpperCase()} · {syntheticPaperlessFixture.versions[version].quote}</li>
            ))}
          </ul>
          <p>Dependent approval: {state.dependentApproval} · unrelated approval: {state.unrelatedApproval}</p>
          <ActionButton onClick={reset}>Restart preview and clear page memory</ActionButton>
        </>
      )}

      <p className="synthetic-paperless-disclosure">Synthetic demo only. No account, credential, real document, network request, model, event, agent wake, or provider write is involved. Reloading or restarting this walkthrough clears its page-memory state.</p>
    </div>
  );
}
