import "./decision-classifier-proposal-review.css";

export type DecisionClassifierChoiceID = "choice_a" | "choice_b";
export type DecisionClassifierState = "classified" | "uncertain" | "abstained";

export const DECISION_CLASSIFICATION_TASK_ID = "agreement_commitment_change_review";
export const DECISION_CLASSIFICATION_TASK_MEANING = "Classify whether the exact event indicates a possible agreement or commitment change that may require owner review.";
export const DECISION_CLASSIFICATION_CHOICE_LABELS: Readonly<Record<DecisionClassifierChoiceID, string>> = Object.freeze({
  choice_a: "A possible agreement or commitment change is indicated; owner review may be needed.",
  choice_b: "No agreement or commitment change is indicated by this event.",
});

export type DecisionClassifierProbability = {
  choice_id: DecisionClassifierChoiceID;
  probability: number;
};

export type DecisionClassifierProposal = {
  request_id: string;
  task_id: typeof DECISION_CLASSIFICATION_TASK_ID;
  request_sha256: string;
  context_id: string;
  context_sha256: string;
  model_name: string;
  model_digest: string;
  purpose: string;
  destination: string;
  state: DecisionClassifierState;
  choice_id?: DecisionClassifierChoiceID;
  reason_code?: "insufficient_evidence" | "ambiguous_context" | "low_margin";
  probabilities: DecisionClassifierProbability[];
  status: "untrusted_proposal";
  model_qualification_status: "not_qualified";
  session_only: true;
  proposal_only: true;
};

export type DecisionClassifierSourceCitation = {
  source_id: string;
  source_sha256: string;
  label: string;
  excerpt: string;
  start_byte: number;
  end_byte: number;
};

export type DecisionClassifierReviewAction = {
  request_id: string;
  request_sha256: string;
  context_id: string;
  context_sha256: string;
  source_id: string;
  source_sha256: string;
  start_byte: number;
  end_byte: number;
  session_only: true;
};

export type DecisionClassifierReviewProps = {
  proposal: DecisionClassifierProposal;
  citation: DecisionClassifierSourceCitation;
  onSelectChoice: (action: DecisionClassifierReviewAction & {
    action: "select_choice";
    choice_id: DecisionClassifierChoiceID;
  }) => void;
  onDismiss: (action: DecisionClassifierReviewAction & { action: "dismiss" }) => void;
};

const choiceIDs: readonly DecisionClassifierChoiceID[] = ["choice_a", "choice_b"];
const reasons = new Set(["insufficient_evidence", "ambiguous_context", "low_margin"]);
const proposalRequiredKeys = [
  "request_id", "task_id", "request_sha256", "context_id", "context_sha256", "model_name", "model_digest",
  "purpose", "destination", "state", "probabilities", "status", "model_qualification_status",
  "session_only", "proposal_only",
];
const citationKeys = ["source_id", "source_sha256", "label", "excerpt", "start_byte", "end_byte"];

function isPlainRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value) && Object.getPrototypeOf(value) === Object.prototype;
}

function hasExactKeys(value: Record<string, unknown>, required: readonly string[], optional: readonly string[] = []): boolean {
  const keys = Object.keys(value);
  return required.every((key) => Object.hasOwn(value, key)) &&
    keys.every((key) => required.includes(key) || optional.includes(key));
}

function boundedText(value: unknown, maxBytes: number): value is string {
  return typeof value === "string" && value.length > 0 && new TextEncoder().encode(value).length <= maxBytes &&
    !/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/u.test(value);
}

function validOpaqueID(value: unknown, maxLength: number): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= maxLength && /^[A-Za-z0-9._:-]+$/u.test(value);
}

function validDigest(value: unknown): value is string {
  return typeof value === "string" && /^[0-9a-f]{64}$/iu.test(value);
}

function validProbabilityList(value: unknown): value is DecisionClassifierProbability[] {
  if (!Array.isArray(value) || value.length !== choiceIDs.length) return false;
  const expected = choiceIDs.map((choiceID) => choiceID);
  let total = 0;
  for (let index = 0; index < value.length; index += 1) {
    const probability = value[index];
    if (!isPlainRecord(probability) || !hasExactKeys(probability, ["choice_id", "probability"]) ||
      probability.choice_id !== expected[index] || typeof probability.probability !== "number" ||
      !Number.isFinite(probability.probability) || probability.probability < 0 || probability.probability > 1) return false;
    total += probability.probability;
  }
  return Number.isFinite(total) && Math.abs(total - 1) <= 1e-6;
}

function validProposal(value: unknown): value is DecisionClassifierProposal {
  if (!isPlainRecord(value) || !hasExactKeys(value, proposalRequiredKeys, ["choice_id", "reason_code"])) return false;
  if (!validOpaqueID(value.request_id, 96) || !validDigest(value.request_sha256) ||
    value.task_id !== DECISION_CLASSIFICATION_TASK_ID ||
    !validOpaqueID(value.context_id, 256) || !validDigest(value.context_sha256) ||
    !boundedText(value.model_name, 200) || !validDigest(value.model_digest) ||
    !boundedText(value.purpose, 128) || value.destination !== "http://127.0.0.1:11434" ||
    value.status !== "untrusted_proposal" || value.model_qualification_status !== "not_qualified" ||
    value.session_only !== true || value.proposal_only !== true) return false;

  switch (value.state) {
    case "classified": {
      if (!choiceIDs.includes(value.choice_id as DecisionClassifierChoiceID) || Object.hasOwn(value, "reason_code") ||
        !validProbabilityList(value.probabilities)) return false;
      const probabilities = value.probabilities;
      const maximum = Math.max(...probabilities.map(({ probability }) => probability));
      return probabilities.filter(({ probability }) => probability === maximum).length === 1 &&
        probabilities.some(({ choice_id, probability }) => choice_id === value.choice_id && probability === maximum);
    }
    case "uncertain":
      return !Object.hasOwn(value, "choice_id") && reasons.has(String(value.reason_code)) && validProbabilityList(value.probabilities);
    case "abstained":
      return !Object.hasOwn(value, "choice_id") && reasons.has(String(value.reason_code)) &&
        Array.isArray(value.probabilities) && value.probabilities.length === 0;
    default:
      return false;
  }
}

function validCitation(value: unknown, proposal: DecisionClassifierProposal): value is DecisionClassifierSourceCitation {
  if (!isPlainRecord(value) || !hasExactKeys(value, citationKeys) ||
    value.source_id !== proposal.context_id || value.source_sha256 !== proposal.context_sha256 ||
    !boundedText(value.label, 160) || !boundedText(value.excerpt, 4096) ||
    !Number.isSafeInteger(value.start_byte) || !Number.isSafeInteger(value.end_byte) ||
    (value.start_byte as number) < 0 || (value.end_byte as number) <= (value.start_byte as number)) return false;
  return new TextEncoder().encode(value.excerpt).length === (value.end_byte as number) - (value.start_byte as number);
}

function reviewBinding(proposal: DecisionClassifierProposal, citation: DecisionClassifierSourceCitation): DecisionClassifierReviewAction {
  return {
    request_id: proposal.request_id,
    request_sha256: proposal.request_sha256,
    context_id: proposal.context_id,
    context_sha256: proposal.context_sha256,
    source_id: citation.source_id,
    source_sha256: citation.source_sha256,
    start_byte: citation.start_byte,
    end_byte: citation.end_byte,
    session_only: true,
  };
}

function formatProbability(probability: number): string {
  return `${(probability * 100).toFixed(1)}%`;
}

export function DecisionClassifierProposalReview({
  proposal,
  citation,
  onSelectChoice,
  onDismiss,
}: DecisionClassifierReviewProps) {
  if (!validProposal(proposal)) {
    return <section className="decision-classifier-review" role="alert"><h2>Proposal unavailable</h2><p>The classifier result could not be safely reviewed.</p></section>;
  }
  if (!validCitation(citation, proposal) ||
    typeof onSelectChoice !== "function" || typeof onDismiss !== "function") {
    return <section className="decision-classifier-review" role="alert"><h2>Review details unavailable</h2><p>The exact choice labels or source citation did not match this proposal.</p></section>;
  }

  const suggestion = proposal.state === "classified" ? DECISION_CLASSIFICATION_CHOICE_LABELS[proposal.choice_id!] : undefined;
  const stateLabel = proposal.state === "classified" ? "Classified" : proposal.state === "uncertain" ? "Uncertain" : "Abstained";
  const binding = reviewBinding(proposal, citation);

  return (
    <section className="decision-classifier-review" aria-label="Fixed-choice proposal review">
      <header className="decision-classifier-review__header">
        <p className="decision-classifier-review__eyebrow">Local decision review</p>
        <h2>Fixed-choice proposal</h2>
        <p className="decision-classifier-review__state" role="status">Model state: {stateLabel.toLowerCase()}</p>
      </header>

      <p className="decision-classifier-review__boundary">
        <strong>Untrusted, unqualified output.</strong> Model scores are not calibrated proof or an owner decision. Nothing here changes memory, authority, context, approvals, or external services.
      </p>

      <dl className="decision-classifier-review__identity">
        <div><dt>Fixed task profile ID</dt><dd><code>{DECISION_CLASSIFICATION_TASK_ID}</code></dd></div>
        <div><dt>Fixed task</dt><dd>{DECISION_CLASSIFICATION_TASK_MEANING}</dd></div>
        <div><dt>Model identity</dt><dd>{proposal.model_name}</dd></div>
        <div><dt>Model digest</dt><dd><code>{proposal.model_digest}</code></dd></div>
        <div><dt>Purpose</dt><dd>{proposal.purpose}</dd></div>
        <div><dt>Destination</dt><dd><code>{proposal.destination}</code></dd></div>
      </dl>

      <section className="decision-classifier-review__citation" aria-label="Source citation">
        <h3>Exact source citation supplied for this context</h3>
        <p className="decision-classifier-review__citation-label">{citation.label}</p>
        <blockquote>{citation.excerpt}</blockquote>
        <p className="decision-classifier-review__citation-binding">
          Source <code>{citation.source_id}</code> · bytes {citation.start_byte}–{citation.end_byte} · context SHA-256 <code>{citation.source_sha256}</code>
        </p>
        <p className="decision-classifier-review__fine-print">The citation is bound to the proposal’s context ID and digest. This view does not independently re-read or verify the supplied span against source bytes.</p>
      </section>

      <section className="decision-classifier-review__scores" aria-label="Model-reported scores">
        <h3>Model-reported scores</h3>
        {suggestion && <p className="decision-classifier-review__suggestion">Top suggestion: <strong>{suggestion}</strong>. It is not selected for you.</p>}
        {proposal.state === "uncertain" && <p>The model reported uncertainty ({proposal.reason_code}); no choice is selected.</p>}
        {proposal.state === "abstained" && <p>The model abstained ({proposal.reason_code}) and returned no scores.</p>}
        {proposal.state !== "abstained" && (
          <ul>
            {proposal.probabilities.map(({ choice_id, probability }) => (
              <li key={choice_id}><span>{DECISION_CLASSIFICATION_CHOICE_LABELS[choice_id]}</span><strong>{formatProbability(probability)}</strong></li>
            ))}
          </ul>
        )}
      </section>

      <section className="decision-classifier-review__actions" aria-label="Your review actions">
        <h3>Your review</h3>
        <p>Choose manually for this session, or dismiss. The model suggestion never selects a choice automatically.</p>
        <div className="decision-classifier-review__choice-actions">
          {choiceIDs.map((choiceID) => (
            <button
              key={choiceID}
              type="button"
              data-action="select-choice"
              data-choice-id={choiceID}
              onClick={() => onSelectChoice({ ...binding, action: "select_choice", choice_id: choiceID })}
            >
              Select {DECISION_CLASSIFICATION_CHOICE_LABELS[choiceID]} for this session
            </button>
          ))}
        </div>
        <button
          type="button"
          className="decision-classifier-review__dismiss"
          data-action="dismiss"
          onClick={() => onDismiss({ ...binding, action: "dismiss" })}
        >
          Dismiss this proposal for this session
        </button>
      </section>
    </section>
  );
}

export default DecisionClassifierProposalReview;
