export type DraftEvidenceSelectionAssertion = {
  id: string;
  version: number;
  predicate: string;
  value: string;
  owner_validation: string;
  source_id: string;
  source_sha256: string;
};

export type DraftEvidenceSelectionSource = {
  id: string;
  filename: string;
  extraction_state: string;
  sha256: string;
  byte_length: number;
};

export type DraftEvidenceSelectionSpan = {
  id: string;
  source_id: string;
  start_byte: number;
  end_byte: number;
  quote: string;
};

export type DraftEvidenceSelectionAssessment = {
  selectable: boolean;
  reason: string;
  showQuote: boolean;
};

export type DraftEvidenceSelectionOptionProps = {
  assertion: DraftEvidenceSelectionAssertion;
  source?: DraftEvidenceSelectionSource;
  span?: DraftEvidenceSelectionSpan;
  currentness: string;
  onReviewHold: boolean;
  retracted: boolean;
  checked: boolean;
  selectionLimitReached: boolean;
  onToggle: () => void;
};

function hasExactSourceSpan(
  assertion: DraftEvidenceSelectionAssertion,
  source: DraftEvidenceSelectionSource | undefined,
  span: DraftEvidenceSelectionSpan | undefined,
): boolean {
  if (!source || !span || source.id !== assertion.source_id || source.sha256 !== assertion.source_sha256 ||
    !/^[0-9a-f]{64}$/u.test(source.sha256) || source.extraction_state !== "extracted" ||
    !Number.isSafeInteger(source.byte_length) || source.byte_length < 1 ||
    span.source_id !== source.id || !Number.isSafeInteger(span.start_byte) || !Number.isSafeInteger(span.end_byte) ||
    span.start_byte < 0 || span.end_byte <= span.start_byte || span.end_byte > source.byte_length ||
    typeof span.quote !== "string" || span.quote.length === 0) {
    return false;
  }
  return new TextEncoder().encode(span.quote).byteLength === span.end_byte - span.start_byte;
}

export function assessDraftEvidenceSelection(input: Pick<DraftEvidenceSelectionOptionProps,
  "assertion" | "source" | "span" | "currentness" | "onReviewHold" | "retracted">): DraftEvidenceSelectionAssessment {
  const { assertion, source, span } = input;
  const showQuote = hasExactSourceSpan(assertion, source, span);

  if (input.retracted) return { selectable: false, reason: "Retracted from current use", showQuote };
  if (input.onReviewHold) return { selectable: false, reason: "Owner review hold · excluded from preview", showQuote };
  if (assertion.owner_validation !== "accepted_by_owner") {
    return { selectable: false, reason: "Not owner-accepted", showQuote };
  }
  if (input.currentness !== "current") {
    const reason = input.currentness === "conflict" ? "Conflict · resolve before preview"
      : input.currentness === "superseded" ? "Explicitly superseded"
        : input.currentness === "inactive" ? "Outside valid dates"
          : "Currentness unavailable";
    return { selectable: false, reason, showQuote };
  }
  if (!source) return { selectable: false, reason: "Source unavailable", showQuote: false };
  if (source.id !== assertion.source_id) {
    return { selectable: false, reason: "Source link mismatch", showQuote: false };
  }
  if (!/^[0-9a-f]{64}$/u.test(source.sha256) || source.sha256 !== assertion.source_sha256) {
    return { selectable: false, reason: "Source digest mismatch", showQuote: false };
  }
  if (source.extraction_state !== "extracted") {
    return { selectable: false, reason: "Source is not extracted", showQuote: false };
  }
  if (!span || span.source_id !== source.id || !hasExactSourceSpan(assertion, source, span)) {
    return { selectable: false, reason: "Exact source passage unavailable or mismatched", showQuote: false };
  }
  return { selectable: true, reason: "Current for this date · exact owner-accepted passage", showQuote: true };
}

export function DraftEvidenceSelectionOption(props: DraftEvidenceSelectionOptionProps) {
  const assessment = assessDraftEvidenceSelection(props);
  const sourceLabel = props.source?.filename ?? props.assertion.source_id;
  const disabled = !props.checked && (!assessment.selectable || props.selectionLimitReached);

  return (
    <label className={disabled ? "wb-evidence-choice disabled" : "wb-evidence-choice"}>
      {props.retracted && <span className="wb-retraction-label">Retracted from current use</span>}
      <input type="checkbox" checked={props.checked} disabled={disabled} onChange={props.onToggle} />
      <span className="wb-evidence-choice-copy">
        <strong>{props.assertion.predicate} · v{props.assertion.version} · {sourceLabel}</strong>
        <small>{props.assertion.value}</small>
        <em>{assessment.reason}</em>
        {assessment.showQuote && props.span && <blockquote>{props.span.quote}</blockquote>}
      </span>
    </label>
  );
}
