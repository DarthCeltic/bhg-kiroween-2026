import type { ReactNode } from "react";

export type SyntheticEvidencePreviewStep = "intro" | "source" | "review" | "saved";
export type SyntheticEvidencePreviewAction = "OPEN_SOURCE" | "REVIEW_PROPOSAL" | "ACCEPT_PREVIEW_ITEM" | "RESET";

export const syntheticAgreementFixture = {
  sourceRef: "fixture://agreement/willow-studio-001",
  title: "Willow Studio design agreement (synthetic)",
  quote: "Willow Studio will deliver three logo concepts for $1,250. Payment is due within 30 days after delivery.",
  proposal: "Willow Studio will deliver three logo concepts for $1,250 USD, due within 30 days after delivery.",
} as const;

export function advanceSyntheticEvidencePreview(
  step: SyntheticEvidencePreviewStep,
  action: SyntheticEvidencePreviewAction,
): SyntheticEvidencePreviewStep {
  if (action === "RESET") return "intro";
  if (step === "intro" && action === "OPEN_SOURCE") return "source";
  if (step === "source" && action === "REVIEW_PROPOSAL") return "review";
  if (step === "review" && action === "ACCEPT_PREVIEW_ITEM") return "saved";
  return step;
}

type Props = {
  step: SyntheticEvidencePreviewStep;
  onAction: (action: SyntheticEvidencePreviewAction) => void;
};

function ActionButton({ children, onClick }: { children: ReactNode; onClick: () => void }) {
  return <button className="synthetic-preview-action" type="button" onClick={onClick}>{children}</button>;
}

export default function SyntheticEvidencePreview({ step, onAction }: Props) {
  return (
    <div className="synthetic-evidence-walkthrough" aria-live="polite">
      {step === "intro" && (
        <div className="synthetic-evidence-step">
          <p className="synthetic-preview-dialog-state">A three-step, synthetic-only walkthrough</p>
          <p>Open a fixed agreement excerpt, inspect the exact passage, review a prewritten proposal, then place it in this page's temporary Passport preview.</p>
          <ActionButton onClick={() => onAction("OPEN_SOURCE")}>Open sample agreement</ActionButton>
        </div>
      )}

      {step === "source" && (
        <div className="synthetic-evidence-step">
          <p className="synthetic-preview-overline">SYNTHETIC SOURCE · UNTRUSTED TEXT</p>
          <h3>{syntheticAgreementFixture.title}</h3>
          <blockquote>{syntheticAgreementFixture.quote}</blockquote>
          <dl>
            <div><dt>Source reference</dt><dd>{syntheticAgreementFixture.sourceRef}</dd></div>
            <div><dt>Review status</dt><dd>Not yet accepted</dd></div>
          </dl>
          <ActionButton onClick={() => onAction("REVIEW_PROPOSAL")}>Review the proposed meaning</ActionButton>
        </div>
      )}

      {step === "review" && (
        <div className="synthetic-evidence-step">
          <p className="synthetic-preview-overline">PREWRITTEN EXAMPLE · NO MODEL RUN</p>
          <h3>Review this proposed commitment</h3>
          <p className="synthetic-evidence-proposal">{syntheticAgreementFixture.proposal}</p>
          <blockquote>{syntheticAgreementFixture.quote}</blockquote>
          <p className="synthetic-evidence-source-line">Evidence: {syntheticAgreementFixture.sourceRef}</p>
          <ActionButton onClick={() => onAction("ACCEPT_PREVIEW_ITEM")}>Accept into synthetic Passport preview</ActionButton>
        </div>
      )}

      {step === "saved" && (
        <div className="synthetic-evidence-step">
          <p className="synthetic-preview-overline">TEMPORARY PASSPORT PREVIEW</p>
          <h3>One reviewed synthetic item</h3>
          <p className="synthetic-evidence-proposal">{syntheticAgreementFixture.proposal}</p>
          <dl>
            <div><dt>Source reference</dt><dd>{syntheticAgreementFixture.sourceRef}</dd></div>
            <div><dt>Passage</dt><dd>{syntheticAgreementFixture.quote}</dd></div>
            <div><dt>State</dt><dd>Accepted in page memory only</dd></div>
          </dl>
          <p className="synthetic-evidence-boundary">Reloading this page clears the item. This is not durable storage and cannot recover after restart.</p>
          <ActionButton onClick={() => onAction("RESET")}>Restart the walkthrough</ActionButton>
        </div>
      )}
    </div>
  );
}
