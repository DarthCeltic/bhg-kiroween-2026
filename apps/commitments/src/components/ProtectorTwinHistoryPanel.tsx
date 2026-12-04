import { useEffect, useRef, useState } from "react";
import "./protector-twin-history-panel.css";

export type ProtectorTwinHistoryResponse = {
  schema_version: "bhg.protector-twin-history.v1";
  assertion: { assertion_id: string; assertion_version: number; assertion_sha256: string };
  source: { source_id: string; version_sha256: string; byte_length: number };
  evidence_span: { span_id: string; source_id: string; start_byte: number; end_byte: number; quote_sha256: string };
  history_events: Array<{
    sequence: number;
    kind: "source.imported" | "source.imported_from_event" | "evidence.span.recorded" | "assertion.accepted_by_owner" | "assertion.retracted";
    entity_type: "source" | "evidence_span" | "assertion";
    entity_id: string;
    occurred_at: string;
    detail_sha256: string;
    previous_event_sha256?: string;
    event_sha256: string;
  }>;
  history_integrity: "verified_in_current_process_snapshot";
  data_boundary: "process_session_only";
  retention: "process_session_only";
  recovery: "not_recovered_after_restart";
  vault_qualification: "not_qualified";
  erasure_guarantee: "not_securely_erased";
  integrity_note: string;
  no_external_send: true;
};

export type ProtectorTwinHistoryOutcome =
  | { status: "ready"; result: ProtectorTwinHistoryResponse }
  | { status: "unavailable" | "blocked" | "error"; message: string };

const expectedIntegrityNote = "The local hash chain is an integrity aid, not independently authenticated proof or durable storage.";

function isSHA256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}

function hasExactKeys(value: object, keys: string[]): boolean {
  const actual = Object.keys(value);
  return actual.length === keys.length && keys.every((key) => Object.hasOwn(value, key));
}

function validHistoryResponse(value: unknown, assertionID: string): value is ProtectorTwinHistoryResponse {
  if (!value || typeof value !== "object") return false;
  const result = value as Partial<ProtectorTwinHistoryResponse>;
  const assertion = result.assertion;
  const source = result.source;
  const span = result.evidence_span;
  const events = result.history_events;
  if (!hasExactKeys(result, ["schema_version", "assertion", "source", "evidence_span", "history_events", "history_integrity",
    "data_boundary", "retention", "recovery", "vault_qualification", "erasure_guarantee", "integrity_note", "no_external_send"]) ||
      result.schema_version !== "bhg.protector-twin-history.v1" || result.data_boundary !== "process_session_only" ||
      result.retention !== "process_session_only" || result.recovery !== "not_recovered_after_restart" ||
      result.vault_qualification !== "not_qualified" || result.erasure_guarantee !== "not_securely_erased" ||
      result.history_integrity !== "verified_in_current_process_snapshot" || result.integrity_note !== expectedIntegrityNote ||
      result.no_external_send !== true || !assertion || !hasExactKeys(assertion, ["assertion_id", "assertion_version", "assertion_sha256"]) ||
      assertion.assertion_id !== assertionID || assertion.assertion_id.length > 128 ||
      !Number.isSafeInteger(assertion.assertion_version) || assertion.assertion_version < 1 || !isSHA256(assertion.assertion_sha256) ||
      !source || !hasExactKeys(source, ["source_id", "version_sha256", "byte_length"]) ||
      typeof source.source_id !== "string" || !source.source_id || source.source_id.length > 128 || !isSHA256(source.version_sha256) ||
      !Number.isSafeInteger(source.byte_length) || source.byte_length < 1 || source.byte_length > 1 << 20 ||
      !span || !hasExactKeys(span, ["span_id", "source_id", "start_byte", "end_byte", "quote_sha256"]) ||
      typeof span.span_id !== "string" || !span.span_id || span.span_id.length > 128 || span.source_id !== source.source_id ||
      !Number.isSafeInteger(span.start_byte) || !Number.isSafeInteger(span.end_byte) || span.start_byte < 0 ||
      span.end_byte <= span.start_byte || span.end_byte > source.byte_length || !isSHA256(span.quote_sha256) ||
      !Array.isArray(events) || events.length < 3 || events.length > 8) return false;

  let previousSequence = 0;
  const kinds: string[] = [];
  const validEvents = events.every((event) => {
    if (!event || !Number.isSafeInteger(event.sequence) || event.sequence <= previousSequence ||
        !(Object.hasOwn(event, "previous_event_sha256")
          ? hasExactKeys(event, ["sequence", "kind", "entity_type", "entity_id", "occurred_at", "detail_sha256", "previous_event_sha256", "event_sha256"])
          : hasExactKeys(event, ["sequence", "kind", "entity_type", "entity_id", "occurred_at", "detail_sha256", "event_sha256"])) ||
        typeof event.occurred_at !== "string" || !Number.isFinite(Date.parse(event.occurred_at)) ||
        !isSHA256(event.detail_sha256) || !isSHA256(event.event_sha256) ||
        (event.previous_event_sha256 !== undefined && !isSHA256(event.previous_event_sha256))) return false;
    const expectedEntityID = event.entity_type === "source" ? source.source_id
      : event.entity_type === "evidence_span" ? span.span_id
        : event.entity_type === "assertion" ? assertion.assertion_id : "";
    const kindAllowed = event.entity_type === "source"
      ? event.kind === "source.imported" || event.kind === "source.imported_from_event"
      : event.entity_type === "evidence_span" ? event.kind === "evidence.span.recorded"
        : event.entity_type === "assertion" ? event.kind === "assertion.accepted_by_owner" || event.kind === "assertion.retracted" : false;
    if (!kindAllowed || event.entity_id !== expectedEntityID) return false;
    previousSequence = event.sequence;
    kinds.push(event.kind);
    return true;
  });
  if (!validEvents) return false;
  const sourceKind = kinds[0];
  const expectedKinds = sourceKind === "source.imported_from_event"
    ? ["source.imported_from_event", "evidence.span.recorded", "assertion.accepted_by_owner"]
    : ["source.imported", "evidence.span.recorded", "assertion.accepted_by_owner"];
  if (kinds.length === 4) expectedKinds.push("assertion.retracted");
  return kinds.length === expectedKinds.length && kinds.every((kind, index) => kind === expectedKinds[index]);
}

export function protectorTwinHistoryURL(assertionID: string): string {
  return `/api/v1/twin/assertions/${encodeURIComponent(assertionID)}/history`;
}

export async function submitProtectorTwinHistory(
  assertionID: string,
  fetcher: typeof fetch = fetch,
): Promise<ProtectorTwinHistoryOutcome> {
  if (!assertionID || assertionID.trim() !== assertionID || assertionID.length > 128) {
    return { status: "blocked", message: "Select one exact assertion ID before inspecting its history." };
  }
  try {
    const response = await fetcher(protectorTwinHistoryURL(assertionID), {
      method: "GET", credentials: "same-origin", cache: "no-store", headers: { Accept: "application/json" },
    });
    if (!response.ok) {
      if (response.status === 404 || response.status === 503) {
        return { status: "unavailable", message: "This exact assertion history is unavailable in the current process session." };
      }
      if (response.status === 401 || response.status === 403 || response.status === 409) {
        return { status: "blocked", message: "Owner verification or exact source-history validation blocked this read. Refresh the belief and review the current state." };
      }
      return { status: "error", message: `BHG could not read this exact history (HTTP ${response.status}).` };
    }
    let payload: unknown;
    try { payload = await response.json(); } catch {
      return { status: "error", message: "BHG returned an unreadable history response. No history was accepted." };
    }
    if (!validHistoryResponse(payload, assertionID)) {
      return { status: "blocked", message: "The response did not match the exact assertion, source span, or session-only history contract." };
    }
    return { status: "ready", result: payload };
  } catch {
    return { status: "error", message: "The local service could not be reached for this exact history read." };
  }
}

function entityLabel(entityType: ProtectorTwinHistoryResponse["history_events"][number]["entity_type"]): string {
  switch (entityType) {
    case "source": return "Source version";
    case "evidence_span": return "Exact evidence span";
    case "assertion": return "Owner-recorded assertion";
  }
}

export function ProtectorTwinHistoryReadout({ result }: { result: ProtectorTwinHistoryResponse }) {
  return (
    <section className="protector-twin-history__readout" aria-labelledby="protector-twin-history-title">
      <h3 id="protector-twin-history-title">Source-linked session history</h3>
      <p className="protector-twin-history__binding">Assertion <strong>{result.assertion.assertion_id} · v{result.assertion.assertion_version}</strong> · source <code>{result.source.source_id}</code> · span bytes {result.evidence_span.start_byte}–{result.evidence_span.end_byte}</p>
      <ol className="protector-twin-history__events">
        {result.history_events.map((event) => (
          <li key={`${event.sequence}-${event.event_sha256}`}>
            <div><strong>{event.kind}</strong><span>{entityLabel(event.entity_type)} · sequence {event.sequence} · {event.occurred_at}</span></div>
            <code aria-label="Event digest">{event.event_sha256}</code>
          </li>
        ))}
      </ol>
      <p className="protector-twin-history__integrity">BHG verified this local hash-chain structure in the current process snapshot. The chain is an integrity aid, not authenticated proof.</p>
      <p className="protector-twin-history__boundary">Current process only · not recovered after restart · vault not qualified · no secure-erasure claim. The source quote and assertion wording are not included here.</p>
    </section>
  );
}

export default function ProtectorTwinHistoryPanel({ assertionID }: { assertionID: string | null }) {
  const [busy, setBusy] = useState(false);
  const [outcome, setOutcome] = useState<{ assertionID: string; outcome: ProtectorTwinHistoryOutcome } | null>(null);
  const generation = useRef(0);
  const currentAssertionID = useRef(assertionID);
  currentAssertionID.current = assertionID;

  useEffect(() => {
    generation.current += 1;
    setBusy(false);
    setOutcome(null);
  }, [assertionID]);

  const inspect = async () => {
    if (!assertionID || busy) return;
    const requestGeneration = ++generation.current;
    setBusy(true);
    const next = await submitProtectorTwinHistory(assertionID);
    if (generation.current !== requestGeneration || currentAssertionID.current !== assertionID) return;
    setOutcome({ assertionID, outcome: next });
    setBusy(false);
  };

  const visible = outcome?.assertionID === assertionID ? outcome.outcome : null;
  return (
    <section className="protector-twin-history" aria-labelledby="protector-twin-history-panel-title">
      <header className="protector-twin-history__header">
        <div><p className="protector-twin-history__eyebrow">F12 · READ ONLY</p><h2 id="protector-twin-history-panel-title">Inspect Twin history</h2></div>
        <span className="protector-twin-history__badge">Owner-gated read</span>
      </header>
      <p className="protector-twin-history__disclosure">Reads the event metadata linked to one exact assertion, source version, and evidence span. The read omits source quotes and assertion wording. This process-session history is not recovered after restart; F13 protected persistence and deletion remain unqualified.</p>
      <button type="button" onClick={() => void inspect()} disabled={!assertionID || busy}>
        {busy ? "Checking exact history…" : "Inspect session history"}
      </button>
      {!assertionID && <p className="protector-twin-history__state" role="status">Select one exact assertion to inspect its retained history.</p>}
      {visible?.status === "ready" && <ProtectorTwinHistoryReadout result={visible.result} />}
      {visible && visible.status !== "ready" && <p className={`protector-twin-history__state is-${visible.status}`} role={visible.status === "error" || visible.status === "blocked" ? "alert" : "status"}>{visible.message}</p>}
    </section>
  );
}
