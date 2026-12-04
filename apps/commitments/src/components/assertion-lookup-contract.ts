/**
 * Read-only response contract for the owner-gated F10 exact assertion lookup.
 * The server returns this data for the current BHG process session only.
 */
export type AssertionLookupResponse = {
  data_boundary: "process_session_only";
  effective_date: string;
  current_for_effective_date: boolean;
  conflict: boolean;
  assertion: {
    id: string;
    version: number;
    project_id?: string;
    agreement_id?: string;
    predicate: string;
    value: string;
    owner_validation: string;
    valid_from?: string;
    valid_until?: string;
    recorded_at: string;
    evidence_span_id: string;
    assertion_sha256: string;
  };
  source: {
    source_id: string;
    filename: string;
    content_type: string;
    byte_length: number;
    source_sha256: string;
    extraction_state: string;
  };
  evidence_span: {
    span_id: string;
    source_id: string;
    start_byte: number;
    end_byte: number;
    quote_sha256: string;
    quote_included: boolean;
    quote?: string;
  };
  assertion_trust_boundary: string;
  quote_trust_boundary: string;
  no_external_send: boolean;
};
