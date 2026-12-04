import { useEffect, useRef, useState, type FormEvent } from "react";
import type { AssertionLookupResponse } from "./assertion-lookup-contract";
import "./rosetta-query-review-panel.css";

export type ExactAssertionQuery = { assertionID: string; effectiveDate: string; includeQuote: boolean };

export type ContextDiscoveryResponse = {
  schema_version: "bhg.context-discovery.v1";
  authority: "discovery_only";
  data_boundary: "process_session_only";
  query: string;
  ambiguous_top_rank: boolean;
  scanned_sources: number;
  scanned_bytes: number;
  excluded_unextracted_sources: number;
  no_external_send: true;
  candidates: Array<{
    rank: number;
    source: {
      source_id: string;
      filename: string;
      content_type: string;
      byte_length: number;
      version_sha256: string;
    };
    matched_term_count: number;
    occurrence_count: number;
    contiguous_terms_match: boolean;
    spans: Array<{ term: string; start_byte: number; end_byte: number; text: string }>;
  }>;
};

export type ContextQueryOutcome<T> =
  | { status: "ready"; result: T }
  | { status: "conflict" | "blocked" | "unavailable" | "error"; message: string };

const exactLookupBase = "/api/v1/context/assertions";

export type SyntheticDiscoveryProvider = (query: string, limit: number) => Promise<unknown>;

function validISODate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const parsed = new Date(`${value}T00:00:00Z`);
  return !Number.isNaN(parsed.valueOf()) && parsed.toISOString().slice(0, 10) === value;
}

function isSHA256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}

export function exactAssertionLookupURL(query: ExactAssertionQuery): string {
  const params = new URLSearchParams({ effective_date: query.effectiveDate });
  if (query.includeQuote) params.set("include_quote", "true");
  return `${exactLookupBase}/${encodeURIComponent(query.assertionID)}?${params.toString()}`;
}

function exactAssertionQueryKey(query: ExactAssertionQuery): string {
  return JSON.stringify([query.assertionID, query.effectiveDate, query.includeQuote]);
}

export function exactAssertionLookupResponseMatches(value: unknown, query: ExactAssertionQuery): value is AssertionLookupResponse {
  if (!value || typeof value !== "object") return false;
  const result = value as Partial<AssertionLookupResponse>;
  const assertion = result.assertion;
  const source = result.source;
  const span = result.evidence_span;
  if (!assertion || !source || !span) return false;
  const quoteBytes = typeof span.quote === "string" ? new TextEncoder().encode(span.quote).length : -1;
  return result.data_boundary === "process_session_only" && result.effective_date === query.effectiveDate &&
    result.current_for_effective_date === true && result.conflict === false && result.no_external_send === true &&
    assertion.id === query.assertionID && Number.isInteger(assertion.version) && assertion.version > 0 &&
    assertion.owner_validation === "accepted_by_owner" && typeof assertion.predicate === "string" &&
    typeof assertion.value === "string" && assertion.evidence_span_id === span.span_id &&
    typeof assertion.recorded_at === "string" && Number.isFinite(Date.parse(assertion.recorded_at)) &&
    isSHA256(assertion.assertion_sha256) && typeof source.source_id === "string" && source.source_id.length > 0 &&
    typeof source.filename === "string" && typeof source.content_type === "string" && source.extraction_state === "extracted" &&
    Number.isSafeInteger(source.byte_length) && source.byte_length > 0 && isSHA256(source.source_sha256) &&
    span.source_id === source.source_id && Number.isSafeInteger(span.start_byte) && Number.isSafeInteger(span.end_byte) &&
    span.start_byte >= 0 && span.end_byte > span.start_byte && span.end_byte <= source.byte_length &&
    isSHA256(span.quote_sha256) && span.quote_included === query.includeQuote &&
    (query.includeQuote ? typeof span.quote === "string" && quoteBytes === span.end_byte - span.start_byte : span.quote === undefined);
}

function serverErrorMessage(payload: unknown): string {
  if (!payload || typeof payload !== "object" || !("error" in payload)) return "";
  const error = (payload as { error?: unknown }).error;
  return typeof error === "string" ? error : "";
}

export function exactLookupFailure(status: number, serverError = ""): ContextQueryOutcome<never> {
  if (status === 404) return { status: "unavailable", message: "This exact assertion ID is not present in the current session." };
  if (status === 409 && /unresolved conflict|conflict on the effective date/i.test(serverError)) {
    return { status: "conflict", message: "Conflicting current assertions exist for this effective date. BHG did not choose a value; review the exact assertions and source spans." };
  }
  if (status === 401 || status === 403 || status === 409) {
    return { status: "blocked", message: "BHG could not verify this exact assertion as current, owner accepted, and source bound. Refresh and inspect the structured record." };
  }
  return { status: "error", message: `The exact structured lookup failed (HTTP ${status}). No discovery result was used as a substitute.` };
}

export async function submitExactAssertionLookup(
  query: ExactAssertionQuery,
  fetcher: typeof fetch = fetch,
  requestIsCurrent: () => boolean = () => true,
): Promise<ContextQueryOutcome<AssertionLookupResponse> | null> {
  if (!query.assertionID || query.assertionID.trim() !== query.assertionID || query.assertionID.length > 128 || !validISODate(query.effectiveDate)) {
    return { status: "blocked", message: "Enter one exact assertion ID and a valid effective date." };
  }
  try {
    const response = await fetcher(exactAssertionLookupURL(query), {
      method: "GET", credentials: "same-origin", cache: "no-store", headers: { Accept: "application/json" },
    });
    if (!requestIsCurrent()) return null;
    if (!response.ok) {
      let serverError = "";
      try { serverError = serverErrorMessage(await response.json()); } catch { /* Keep status-only guidance. */ }
      if (!requestIsCurrent()) return null;
      return exactLookupFailure(response.status, serverError);
    }
    let payload: unknown;
    try { payload = await response.json(); } catch {
      return requestIsCurrent()
        ? { status: "error", message: "BHG returned an unreadable exact lookup. No discovery result was used as a substitute." }
        : null;
    }
    if (!requestIsCurrent()) return null;
    if (!exactAssertionLookupResponseMatches(payload, query)) {
      return { status: "blocked", message: "The response did not match the exact assertion ID, date, or requested quote scope." };
    }
    return { status: "ready", result: payload };
  } catch {
    return requestIsCurrent()
      ? { status: "error", message: "The local service could not be reached for exact structured lookup. No discovery result was promoted." }
      : null;
  }
}

function validDiscoveryResponse(value: unknown, query: string): value is ContextDiscoveryResponse {
  if (!value || typeof value !== "object") return false;
  const result = value as Partial<ContextDiscoveryResponse>;
  if (result.schema_version !== "bhg.context-discovery.v1" || result.authority !== "discovery_only" ||
      result.data_boundary !== "process_session_only" || result.query !== query || result.no_external_send !== true ||
      typeof result.ambiguous_top_rank !== "boolean" || !Number.isSafeInteger(result.scanned_sources) || result.scanned_sources! < 0 || result.scanned_sources! > 64 ||
      !Number.isSafeInteger(result.scanned_bytes) || result.scanned_bytes! < 0 || result.scanned_bytes! > 16 * 1024 * 1024 ||
      !Number.isSafeInteger(result.excluded_unextracted_sources) || result.excluded_unextracted_sources! < 0 ||
      !Array.isArray(result.candidates) || result.candidates.length > 20) return false;
  let previousRank = 0;
  const candidatesValid = result.candidates.every((candidate) => {
    if (!candidate || !Number.isSafeInteger(candidate.rank) || candidate.rank !== previousRank + 1 ||
        !candidate.source || typeof candidate.source.source_id !== "string" || !candidate.source.source_id ||
        candidate.source.source_id.length > 128 ||
        typeof candidate.source.filename !== "string" || typeof candidate.source.content_type !== "string" ||
        candidate.source.filename.length > 256 || candidate.source.content_type.length > 128 ||
        !Number.isSafeInteger(candidate.source.byte_length) || candidate.source.byte_length < 0 || candidate.source.byte_length > 1 << 20 ||
        !isSHA256(candidate.source.version_sha256) || !Number.isSafeInteger(candidate.matched_term_count) || candidate.matched_term_count < 1 ||
        candidate.matched_term_count > 8 || !Number.isSafeInteger(candidate.occurrence_count) ||
        candidate.occurrence_count < candidate.matched_term_count || candidate.occurrence_count > result.scanned_bytes! ||
        typeof candidate.contiguous_terms_match !== "boolean" || !Array.isArray(candidate.spans) || candidate.spans.length > 24) return false;
    previousRank = candidate.rank;
    return candidate.spans.every((span) => typeof span.term === "string" && span.term.length > 0 &&
      typeof span.text === "string" && span.term === span.text && Number.isSafeInteger(span.start_byte) &&
      Number.isSafeInteger(span.end_byte) && span.start_byte >= 0 && span.end_byte > span.start_byte &&
      span.end_byte <= candidate.source.byte_length && new TextEncoder().encode(span.text).length === span.end_byte - span.start_byte);
  });
  if (!candidatesValid || result.candidates.length < 2) return candidatesValid;
  const first = result.candidates[0];
  const second = result.candidates[1];
  const topTie = first.contiguous_terms_match === second.contiguous_terms_match &&
    first.matched_term_count === second.matched_term_count && first.occurrence_count === second.occurrence_count;
  return result.ambiguous_top_rank === topTie;
}

export async function submitRankedContextDiscovery(
  query: string,
  discoverSynthetic?: SyntheticDiscoveryProvider,
  limit = 10,
): Promise<ContextQueryOutcome<ContextDiscoveryResponse>> {
  const terms = query.match(/[\p{L}\p{N}]+/gu) ?? [];
  if (!query || query.trim() !== query || new TextEncoder().encode(query).length > 240 || terms.length < 1 || terms.length > 8 ||
      !Number.isInteger(limit) || limit < 1 || limit > 20) {
    return { status: "blocked", message: "Use a trimmed search phrase of one to eight words; the scan is capped at twenty source results." };
  }
  if (!discoverSynthetic) {
    return { status: "unavailable", message: "No synthetic discovery fixture is connected. Live evidence sources are not searched here." };
  }
  try {
    const payload = await discoverSynthetic(query, limit);
    if (!validDiscoveryResponse(payload, query)) {
      return { status: "blocked", message: "The response was not a valid discovery-only result with exact bounded source spans." };
    }
    return { status: "ready", result: payload };
  } catch {
    return { status: "error", message: "The synthetic discovery fixture failed. No live source was searched and no assertion was selected." };
  }
}

export default function RosettaQueryReviewPanel({ discoverSynthetic }: { discoverSynthetic?: SyntheticDiscoveryProvider }) {
  const [assertionID, setAssertionID] = useState("");
  const [effectiveDate, setEffectiveDate] = useState("");
  const [includeQuote, setIncludeQuote] = useState(false);
  const [exactBusy, setExactBusy] = useState(false);
  const [exactOutcome, setExactOutcome] = useState<{ queryKey: string; outcome: ContextQueryOutcome<AssertionLookupResponse> } | null>(null);
  const [discoveryQuery, setDiscoveryQuery] = useState("");
  const [discoveryBusy, setDiscoveryBusy] = useState(false);
  const [discoveryOutcome, setDiscoveryOutcome] = useState<{ query: string; generation: number; outcome: ContextQueryOutcome<ContextDiscoveryResponse> } | null>(null);
  const currentExactQuery = { assertionID, effectiveDate, includeQuote };
  const currentExactKey = exactAssertionQueryKey(currentExactQuery);
  const activeExactKey = useRef(currentExactKey);
  const exactGeneration = useRef(0);
  const discoveryGeneration = useRef(0);
  activeExactKey.current = currentExactKey;
  const visibleExactOutcome = exactOutcome?.queryKey === currentExactKey ? exactOutcome.outcome : null;
  const visibleDiscoveryOutcome = discoveryOutcome?.query === discoveryQuery &&
    discoveryOutcome.generation === discoveryGeneration.current ? discoveryOutcome.outcome : null;

  useEffect(() => () => { exactGeneration.current += 1; discoveryGeneration.current += 1; }, []);

  const invalidateExact = () => {
    exactGeneration.current += 1;
    setExactOutcome(null);
    setExactBusy(false);
  };

  const invalidateDiscovery = () => {
    discoveryGeneration.current += 1;
    setDiscoveryOutcome(null);
    setDiscoveryBusy(false);
  };

  const lookupExact = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (exactBusy) return;
    const query = { ...currentExactQuery };
    const queryKey = currentExactKey;
    const generation = ++exactGeneration.current;
    const requestIsCurrent = () => generation === exactGeneration.current && queryKey === activeExactKey.current;
    setExactBusy(true);
    setExactOutcome(null);
    const outcome = await submitExactAssertionLookup(query, fetch, requestIsCurrent);
    if (!requestIsCurrent()) return;
    setExactOutcome(outcome ? { queryKey, outcome } : null);
    setExactBusy(false);
  };

  const discover = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (discoveryBusy) return;
    const query = discoveryQuery;
    const generation = ++discoveryGeneration.current;
    setDiscoveryBusy(true);
    setDiscoveryOutcome(null);
    const outcome = await submitRankedContextDiscovery(query, discoverSynthetic);
    if (generation !== discoveryGeneration.current) return;
    setDiscoveryOutcome({ query, generation, outcome });
    setDiscoveryBusy(false);
  };

  return (
    <section className="rosetta-query-review" aria-labelledby="rosetta-query-review-title">
      <header className="rosetta-query-review__header">
        <div><p className="rosetta-query-review__eyebrow">F10 · ROSETTA CONTEXT</p><h2 id="rosetta-query-review-title">Ask the exact record. Search for leads.</h2></div>
        <span className="rosetta-query-review__badge">Local · read only</span>
      </header>
      <p className="rosetta-query-review__disclosure">These are separate query paths. An exact structured lookup is authoritative for the exact owner-accepted assertion BHG recorded for one effective date; it is not proof of truth or permission and blocks conflicts. Ranked discovery finds lexical source matches and never supplies an authoritative answer.</p>
      <div className="rosetta-query-review__grid">
        <section className="rosetta-query-review__card" aria-labelledby="rosetta-exact-title">
          <p className="rosetta-query-review__eyebrow">AUTHORITATIVE STRUCTURED LOOKUP</p>
          <h3 id="rosetta-exact-title">Inspect one exact assertion</h3>
          <form onSubmit={(event) => void lookupExact(event)}>
            <label><span>Assertion ID</span><input value={assertionID} onChange={(event) => { invalidateExact(); setAssertionID(event.target.value); }} required maxLength={128} autoComplete="off" /></label>
            <label><span>Effective date</span><input type="date" value={effectiveDate} onChange={(event) => { invalidateExact(); setEffectiveDate(event.target.value); }} required /></label>
            <label className="rosetta-query-review__check"><input type="checkbox" checked={includeQuote} disabled={exactBusy} onChange={(event) => { invalidateExact(); setIncludeQuote(event.target.checked); }} /><span>Include this exact source quote in the local readout</span></label>
            <button type="submit" disabled={exactBusy || !assertionID.trim() || !effectiveDate}>{exactBusy ? "Checking exact record…" : "Check exact assertion"}</button>
          </form>
          {visibleExactOutcome?.status === "ready" && <ExactAssertionResult result={visibleExactOutcome.result} currentQuery={currentExactQuery} />}
          {visibleExactOutcome && visibleExactOutcome.status !== "ready" && <ExactLookupFailureNotice outcome={visibleExactOutcome} />}
        </section>
        <section className="rosetta-query-review__card" aria-labelledby="rosetta-discovery-title">
          <p className="rosetta-query-review__eyebrow">RANKED DISCOVERY · SUGGESTIONS ONLY</p>
          <h3 id="rosetta-discovery-title">Find source passages</h3>
          <p className="rosetta-query-review__hint">This panel accepts only an injected synthetic fixture source. No live evidence scan is connected.</p>
          <form onSubmit={(event) => void discover(event)}>
            <label><span>Search words</span><input value={discoveryQuery} onChange={(event) => { invalidateDiscovery(); setDiscoveryQuery(event.target.value); }} required maxLength={240} autoComplete="off" /></label>
            <p className="rosetta-query-review__hint">Ranks lexical terms and contiguous term sequences in supplied fixtures. It does not infer meaning.</p>
            <button type="submit" disabled={discoveryBusy || !discoveryQuery.trim()}>{discoveryBusy ? "Searching session sources…" : "Search for suggestions"}</button>
          </form>
          {visibleDiscoveryOutcome?.status === "ready" && <ContextDiscoveryResultView result={visibleDiscoveryOutcome.result} />}
          {visibleDiscoveryOutcome && visibleDiscoveryOutcome.status !== "ready" && <p className={`rosetta-query-review__state is-${visibleDiscoveryOutcome.status}`} role={visibleDiscoveryOutcome.status === "error" ? "alert" : "status"}>{visibleDiscoveryOutcome.message}</p>}
        </section>
      </div>
      <footer className="rosetta-query-review__footer">All imported passages stay untrusted. A ranked match never fills or overrides an assertion. Exact assertion conflicts remain unresolved until their separate owner review; this panel does not resolve them, persist context, or send data externally.</footer>
    </section>
  );
}

export function ExactLookupFailureNotice({ outcome }: { outcome: Exclude<ContextQueryOutcome<AssertionLookupResponse>, { status: "ready" }> }) {
  return <p className={`rosetta-query-review__state is-${outcome.status}`} role={outcome.status === "error" || outcome.status === "conflict" ? "alert" : "status"}>{outcome.message}</p>;
}

export function ExactAssertionResult({ result, currentQuery }: { result: AssertionLookupResponse; currentQuery: ExactAssertionQuery }) {
  if (!exactAssertionLookupResponseMatches(result, currentQuery)) {
    return <p className="rosetta-query-review__state is-blocked" role="status">The reviewed assertion, effective date, or quote scope changed. Run a fresh exact lookup before relying on a result.</p>;
  }
  return (
    <section className="rosetta-query-review__result" aria-label="Exact structured assertion result">
      <h4>Exact structured result · current for selected date</h4>
      <dl>
        <div><dt>Assertion</dt><dd>{result.assertion.predicate}: {result.assertion.value}</dd></div>
        <div><dt>Version</dt><dd>{result.assertion.id} · v{result.assertion.version}</dd></div>
        <div><dt>Effective date</dt><dd>{result.effective_date}</dd></div>
        <div><dt>Source</dt><dd>{result.source.filename} · {result.source.source_id} · SHA-256 {result.source.source_sha256}</dd></div>
        <div><dt>Exact evidence span</dt><dd>{result.evidence_span.span_id} · UTF-8 bytes {result.evidence_span.start_byte}–{result.evidence_span.end_byte} · quote SHA-256 {result.evidence_span.quote_sha256}</dd></div>
      </dl>
      {result.evidence_span.quote_included ? <blockquote>{result.evidence_span.quote}</blockquote> : <p>The exact quote is hidden; its source span and digest are shown.</p>}
      <p>This is the owner-recorded interpretation in the current process session, not independent proof or permission.</p>
    </section>
  );
}

export function ContextDiscoveryResultView({ result }: { result: ContextDiscoveryResponse }) {
  if (result.candidates.length === 0) return <p className="rosetta-query-review__state" role="status">No lexical source matches were found in the scanned session sources.</p>;
  return (
    <section className="rosetta-query-review__result" aria-label="Ranked discovery suggestions">
      <h4>{result.ambiguous_top_rank ? "Top rank is tied · review candidates" : "Ranked source suggestions"}</h4>
      <p className="rosetta-query-review__hint">{result.candidates.length > 1 ? "Multiple passages may be relevant." : "One lexical candidate was found."} These suggestions do not resolve an assertion or conflict.</p>
      {result.excluded_unextracted_sources > 0 && <p className="rosetta-query-review__hint">{result.excluded_unextracted_sources} source version(s) were not extracted and were not searched.</p>}
      <ol className="rosetta-query-review__candidates">
        {result.candidates.map((candidate) => (
          <li key={candidate.source.source_id}>
            <header><strong>Rank {candidate.rank}</strong><span>{candidate.matched_term_count} query terms · {candidate.occurrence_count} occurrences{candidate.contiguous_terms_match ? " · contiguous term sequence" : ""}</span></header>
            <p>{candidate.source.filename} · {candidate.source.source_id}</p>
            <code>SHA-256 {candidate.source.version_sha256}</code>
            <ul aria-label={`Exact lexical match spans in ${candidate.source.filename}`}>
              {candidate.spans.map((span, index) => <li key={`${span.start_byte}:${index}`}><mark>{span.text}</mark> · bytes {span.start_byte}–{span.end_byte}</li>)}
            </ul>
          </li>
        ))}
      </ol>
      <p>Scanned {result.scanned_sources} source version(s) ({result.scanned_bytes} bytes). No full source body was returned.</p>
    </section>
  );
}
