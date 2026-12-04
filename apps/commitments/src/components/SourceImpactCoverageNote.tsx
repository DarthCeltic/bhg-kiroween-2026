import "./source-impact-coverage-note.css";

export type SourceImpactCoverage = {
  operation_scope: string;
  other_artifact_classes_included: boolean;
  recipient_lookback_included: boolean;
};

function isSourceImpactCoverage(value: unknown): value is SourceImpactCoverage {
  if (!value || typeof value !== "object") return false;
  const coverage = value as Record<string, unknown>;
  return typeof coverage.operation_scope === "string" &&
    coverage.operation_scope.trim().length > 0 &&
    coverage.operation_scope.length <= 160 &&
    typeof coverage.other_artifact_classes_included === "boolean" &&
    typeof coverage.recipient_lookback_included === "boolean";
}

function includedStatus(included: boolean): string {
  return included ? "Included in this scan" : "Excluded from this scan";
}

export function SourceImpactCoverageNote({
  coverage,
}: {
  coverage: SourceImpactCoverage | null | undefined;
}) {
  if (!isSourceImpactCoverage(coverage)) {
    return <aside className="source-impact-coverage-note source-impact-coverage-note--unavailable" aria-label="Source impact coverage" role="alert">
      <p className="source-impact-coverage-note__eyebrow">SCAN COVERAGE</p>
      <h3>Coverage metadata unavailable</h3>
      <p>The impact result did not include a valid coverage record. Treat it as incomplete; do not infer that unlisted operations or artifacts are unaffected.</p>
    </aside>;
  }

  return <aside className="source-impact-coverage-note" aria-label="Source impact coverage">
    <p className="source-impact-coverage-note__eyebrow">SCAN COVERAGE</p>
    <dl>
      <div>
        <dt>Operation scope</dt>
        <dd><code>{coverage.operation_scope}</code></dd>
      </div>
      <div>
        <dt>Other artifact classes</dt>
        <dd>{includedStatus(coverage.other_artifact_classes_included)}</dd>
      </div>
      <div>
        <dt>Recipient lookback</dt>
        <dd>{includedStatus(coverage.recipient_lookback_included)}</dd>
      </div>
    </dl>
    <p className="source-impact-coverage-note__boundary">This is a bounded reference scan, not a graph-wide F20 impact assessment. It does not change approvals, create holds, contact providers, or grant write authority.</p>
  </aside>;
}
