import { prepareContinuityProvenance } from "./continuity-packet";
import type { ContinuityProvenance } from "./continuity-packet";

export function ContinuityProvenanceReference({ provenance, maskContact = false, expanded = false }: {
  provenance?: ContinuityProvenance;
  maskContact?: boolean;
  expanded?: boolean;
}) {
  const visible = prepareContinuityProvenance(provenance, maskContact);
  const rows: Array<[string, string]> = [];
  if (visible) rows.push(
    ["Source ID", visible.source_id],
    ["Source kind", visible.source_kind ?? ""],
    ["Source reference", visible.source_ref ?? ""],
    ["Message reference", visible.message_ref ?? ""],
    ["Source SHA-256", visible.source_sha256],
    ["Message SHA-256", visible.message_sha256 ?? ""],
    ["UTF-8 source bytes", `${visible.start_byte}–${visible.end_byte} (end exclusive)`],
    ["Selected passage SHA-256", visible.quote_sha256],
    ["Capture mode", visible.capture_mode],
    ["Review state", visible.review_state ?? ""],
    ["Model reference", visible.model_name ?? ""],
    ["Model SHA-256", visible.model_digest ?? ""],
    ["Model qualification", visible.model_qualification_status ?? ""],
  );
  const visibleRows = rows.filter(([, value]) => value !== "");

  return <details className="cw-provenance" open={expanded} aria-label="Source and model reference metadata">
    <summary>{expanded ? "SOURCE AND MODEL REFERENCE METADATA · INCLUDED" : "Source and model reference metadata"}</summary>
    {visibleRows.length > 0
      ? <dl>{visibleRows.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>
      : <p>No source or model reference metadata is recorded for this version.</p>}
    <p className="cw-provenance-boundary">Reference metadata only. IDs, byte ranges, and digests do not prove source authenticity, model correctness, or durable retention.</p>
  </details>;
}
