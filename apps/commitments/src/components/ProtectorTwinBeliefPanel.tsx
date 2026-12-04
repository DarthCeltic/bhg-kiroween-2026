import { useEffect, useRef, useState } from "react";
import type { AssertionLookupResponse } from "./assertion-lookup-contract";
import ProtectorTwinHistoryPanel from "./ProtectorTwinHistoryPanel";
import "./protector-twin-belief-panel.css";

export type ProtectorTwinBeliefSelection = {
  id: string;
  version: number;
  predicate: string;
  effectiveDate: string;
};

export type ProtectorTwinRetractionReceipt = {
  assertion_id: string;
  assertion_version: number;
  retracted_at: string;
};

export type ProtectorTwinRetractionOutcome =
  | { status: "cancelled" }
  | { status: "retired"; receipt: ProtectorTwinRetractionReceipt }
  | { status: "denied" | "stale" | "error"; message: string };

export type ProtectorTwinRetirementConfirmation = { open: boolean; confirmed: boolean };

export type ProtectorTwinBeliefViewState = "idle" | "loading" | "ready" | "unavailable" | "blocked" | "error";

type ProtectorTwinBeliefPanelProps = {
  assertion: ProtectorTwinBeliefSelection | null;
  assertionSetKey: string;
};

export type ProtectorTwinBeliefAssertionOption = Pick<ProtectorTwinBeliefSelection, "id" | "version" | "predicate"> & {
  sourceID?: string;
  sourceSHA256?: string;
  evidenceSpanID?: string;
};

type ProtectorTwinBeliefReadoutProps = {
  state: ProtectorTwinBeliefViewState;
  result?: AssertionLookupResponse;
  message?: string;
};

type ProtectorTwinRetirementControlsProps = {
  assertion: Pick<ProtectorTwinBeliefSelection, "id" | "version" | "predicate"> & { value: string };
  assertionSHA256: string;
  sourceSHA256: string;
  confirmationOpen: boolean;
  confirmed: boolean;
  busy: boolean;
  onBegin(): void;
  onConfirmed(confirmed: boolean): void;
  onConfirm(): void;
  onCancel(): void;
};

type ProtectorTwinBoundLookup = {
  selectionKey: string;
  state: ProtectorTwinBeliefViewState;
  result?: AssertionLookupResponse;
  message?: string;
  busy: boolean;
};

export type ProtectorTwinLookupOutcome = {
  state: ProtectorTwinBeliefViewState;
  result?: AssertionLookupResponse;
  message?: string;
};

function validISODate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const parsed = new Date(`${value}T00:00:00Z`);
  return !Number.isNaN(parsed.valueOf()) && parsed.toISOString().slice(0, 10) === value;
}

function validSelection(selection: ProtectorTwinBeliefSelection | null): selection is ProtectorTwinBeliefSelection {
  return Boolean(selection && selection.id.trim() === selection.id && selection.id.length > 0 &&
    Number.isInteger(selection.version) && selection.version > 0 && selection.predicate.trim() && validISODate(selection.effectiveDate));
}

function assertionTemporalWindowMatches(
  assertion: AssertionLookupResponse["assertion"],
  effectiveDate: string,
): boolean {
  const validFrom = assertion.valid_from ?? "";
  const validUntil = assertion.valid_until ?? "";
  if ((validFrom && !validISODate(validFrom)) || (validUntil && !validISODate(validUntil))) return false;
  if (validFrom && validUntil && validFrom >= validUntil) return false;
  return (!validFrom || validFrom <= effectiveDate) && (!validUntil || effectiveDate < validUntil);
}

export function protectorTwinAssertionSetKey(assertions: readonly ProtectorTwinBeliefAssertionOption[]): string {
  const entries = assertions.map((assertion) => JSON.stringify([
    assertion.id, assertion.version, assertion.predicate,
    assertion.sourceID ?? "", assertion.sourceSHA256 ?? "", assertion.evidenceSpanID ?? "",
  ]));
  return JSON.stringify(entries.sort());
}

export function protectorTwinSelectionKey(selection: ProtectorTwinBeliefSelection | null, includeQuote: boolean, assertionSetKey = ""): string {
  if (!validSelection(selection)) return "";
  return JSON.stringify([selection.id, selection.version, selection.predicate, selection.effectiveDate, includeQuote, assertionSetKey]);
}

export function protectorTwinVisibleLookup(currentSelectionKey: string, lookup: ProtectorTwinBoundLookup): ProtectorTwinBoundLookup {
  if (currentSelectionKey && lookup.selectionKey === currentSelectionKey) return lookup;
  return { selectionKey: currentSelectionKey, state: "idle", busy: false };
}

export function protectorTwinRequestIsCurrent(
  requestKey: string,
  activeSelectionKey: string,
  requestGeneration: number,
  activeGeneration: number,
): boolean {
  return requestKey.length > 0 && requestKey === activeSelectionKey && requestGeneration === activeGeneration;
}

export async function readProtectorTwinLookup(
  selection: ProtectorTwinBeliefSelection,
  includeQuote: boolean,
  fetcher: typeof fetch,
  requestIsCurrent: () => boolean,
): Promise<ProtectorTwinLookupOutcome | null> {
  try {
    const response = await fetcher(protectorTwinLookupURL(selection, includeQuote), {
      method: "GET",
      credentials: "same-origin",
      cache: "no-store",
      headers: { Accept: "application/json" },
    });
    if (!requestIsCurrent()) return null;
    if (!response.ok) {
      let serverError = "";
      try {
        const failurePayload: unknown = await response.json();
        if (failurePayload && typeof failurePayload === "object" && "error" in failurePayload && typeof failurePayload.error === "string") {
          serverError = failurePayload.error;
        }
      } catch {
        // Keep an understandable status-based failure when the service has no JSON error body.
      }
      if (!requestIsCurrent()) return null;
      const failed = protectorTwinFailureState(response.status, serverError);
      return { state: failed.state, message: failed.message ?? "The exact belief could not be checked." };
    }

    const payload: unknown = await response.json();
    if (!requestIsCurrent()) return null;
    if (!protectorTwinResponseMatchesSelection(payload, selection, includeQuote)) {
      return {
        state: "blocked",
        message: "The response did not match the selected assertion, date, provenance, or requested quote scope, so BHG blocked this readout.",
      };
    }
    return { state: "ready", result: payload };
  } catch {
    if (!requestIsCurrent()) return null;
    return {
      state: "error",
      message: "The local service could not be reached. No belief details were loaded; check the service and retry.",
    };
  }
}

function isSHA256(value: string): boolean {
  return /^[a-f0-9]{64}$/i.test(value);
}

export function protectorTwinLookupURL(selection: ProtectorTwinBeliefSelection, includeQuote: boolean): string {
  const query = new URLSearchParams({ effective_date: selection.effectiveDate });
  if (includeQuote) query.set("include_quote", "true");
  return `/api/v1/context/assertions/${encodeURIComponent(selection.id)}?${query.toString()}`;
}

export function protectorTwinRetractionURL(assertionID: string): string {
  return `/api/v1/assertions/${encodeURIComponent(assertionID)}/retraction`;
}

export function protectorTwinRetractionReviewKey(result: AssertionLookupResponse | undefined): string {
  if (!result) return "";
  return JSON.stringify([
    result.assertion.id,
    result.assertion.version,
    result.assertion.assertion_sha256,
    result.source.source_id,
    result.source.source_sha256,
    result.evidence_span.span_id,
    result.evidence_span.source_id,
    result.evidence_span.start_byte,
    result.evidence_span.end_byte,
    result.evidence_span.quote_sha256,
  ]);
}

function sameRetractionReview(left: AssertionLookupResponse, right: AssertionLookupResponse): boolean {
  return left.assertion.id === right.assertion.id &&
    left.assertion.version === right.assertion.version &&
    left.assertion.assertion_sha256 === right.assertion.assertion_sha256 &&
    left.assertion.evidence_span_id === right.assertion.evidence_span_id &&
    left.source.source_id === right.source.source_id &&
    left.source.source_sha256 === right.source.source_sha256 &&
    left.evidence_span.span_id === right.evidence_span.span_id &&
    left.evidence_span.source_id === right.evidence_span.source_id &&
    left.evidence_span.start_byte === right.evidence_span.start_byte &&
    left.evidence_span.end_byte === right.evidence_span.end_byte &&
    left.evidence_span.quote_sha256 === right.evidence_span.quote_sha256;
}

export function protectorTwinRetractionResponseMatches(
  value: unknown,
  selection: Pick<ProtectorTwinBeliefSelection, "id" | "version">,
): value is ProtectorTwinRetractionReceipt {
  if (!value || typeof value !== "object") return false;
  const receipt = value as Partial<ProtectorTwinRetractionReceipt>;
  const keys = Object.keys(value).sort();
  return keys.length === 3 && keys[0] === "assertion_id" && keys[1] === "assertion_version" && keys[2] === "retracted_at" &&
    receipt.assertion_id === selection.id && receipt.assertion_version === selection.version &&
    typeof receipt.retracted_at === "string" && Number.isFinite(Date.parse(receipt.retracted_at));
}

function protectorTwinRetractionFailure(status: number, serverError = ""):
  Extract<ProtectorTwinRetractionOutcome, { status: "denied" | "stale" | "error" }> {
  if (status === 401 || status === 403 || (status === 409 && /owner.*verification|verification|same-user|sensitive/i.test(serverError))) {
    return { status: "denied", message: "Owner verification or the same-user security boundary denied this action. BHG did not confirm a retirement; verify the owner session and refresh the exact belief." };
  }
  if (status === 404 || status === 409) {
    if (status === 409 && /digest changed since review/i.test(serverError)) {
      return { status: "stale", message: "The exact assertion or source digest no longer matches the reviewed state. BHG recorded no retirement; refresh and review the current evidence." };
    }
    return { status: "stale", message: "BHG could not retire this exact assertion version. It may have changed, been retracted, or reached a session limit. Refresh and review the exact current version before trying again." };
  }
  if (status === 400) {
    return { status: "error", message: "BHG rejected the exact-version confirmation. Refresh the readout and review the selected assertion before trying again." };
  }
  return { status: "error", message: "BHG could not confirm whether retirement completed. Refresh the exact belief before retrying; the source and historical claim remain available." };
}

export async function submitProtectorTwinRetraction(
  selection: ProtectorTwinBeliefSelection,
  reviewed: AssertionLookupResponse,
  confirmed: boolean,
  fetcher: typeof fetch = fetch,
  canProceed: () => boolean = () => true,
): Promise<ProtectorTwinRetractionOutcome> {
  if (!confirmed) return { status: "cancelled" };
  const reviewedIncludesQuote = Boolean(reviewed?.evidence_span?.quote_included);
  if (!validSelection(selection) || !protectorTwinResponseMatchesSelection(reviewed, selection, reviewedIncludesQuote)) {
    return { status: "stale", message: "The exact assertion, version, or reviewed source digest is unavailable. Refresh and review the exact belief before trying again." };
  }
  let mutationRequested = false;
  try {
    const currentResponse = await fetcher(protectorTwinLookupURL(selection, false), {
      method: "GET",
      credentials: "same-origin",
      cache: "no-store",
      headers: { Accept: "application/json" },
    });
    if (!currentResponse.ok) {
      let serverError = "";
      try {
        const payload: unknown = await currentResponse.json();
        if (payload && typeof payload === "object" && "error" in payload && typeof payload.error === "string") {
          serverError = payload.error;
        }
      } catch {
        // Keep status-based guidance when the service has no JSON error response.
      }
      if (currentResponse.status === 404) {
        return { status: "stale", message: "BHG could not re-confirm this exact assertion and source digest. No retirement was requested; refresh and review the current evidence." };
      }
      if (currentResponse.status === 409) {
        const failure = protectorTwinRetractionFailure(currentResponse.status, serverError);
        return failure.status === "denied"
          ? failure
          : { status: "stale", message: "BHG could not re-confirm this exact assertion and source digest. No retirement was requested; refresh and review the current evidence." };
      }
      if (currentResponse.status === 401 || currentResponse.status === 403) {
        return protectorTwinRetractionFailure(currentResponse.status, serverError);
      }
      return { status: "error", message: "BHG could not recheck the current evidence. No retirement request was sent; refresh and review the exact belief before trying again." };
    }
    let current: unknown;
    try {
      current = await currentResponse.json();
    } catch {
      return { status: "stale", message: "BHG returned an unreadable current evidence check. No retirement was requested; refresh and review the exact belief before trying again." };
    }
    if (!protectorTwinResponseMatchesSelection(current, selection, false) || !sameRetractionReview(reviewed, current)) {
      return { status: "stale", message: "The exact assertion or source digest changed since review. No retirement was requested; refresh and review the current evidence." };
    }
    if (!canProceed()) {
      return { status: "stale", message: "The selected assertion or reviewed confirmation changed during the evidence check. No retirement was requested; review the current selection again." };
    }

    mutationRequested = true;
    const response = await fetcher(protectorTwinRetractionURL(selection.id), {
      method: "POST",
      credentials: "same-origin",
      headers: { Accept: "application/json", "Content-Type": "application/json" },
      // The existing protected route requires a positive version and explicit confirmation.
      body: JSON.stringify({
        version: selection.version,
        confirm: true,
        assertion_sha256: current.assertion.assertion_sha256,
        source_sha256: current.source.source_sha256,
      }),
    });
    if (!response.ok) {
      let serverError = "";
      try {
        const payload: unknown = await response.json();
        if (payload && typeof payload === "object" && "error" in payload && typeof payload.error === "string") {
          serverError = payload.error;
        }
      } catch {
        // Keep status-based guidance when the service has no JSON error response.
      }
      return protectorTwinRetractionFailure(response.status, serverError);
    }
    let payload: unknown;
    try {
      payload = await response.json();
    } catch {
      return { status: "error", message: "BHG returned an unreadable retirement receipt. The action may have completed; refresh the exact belief before retrying." };
    }
    if (!protectorTwinRetractionResponseMatches(payload, selection)) {
      return { status: "error", message: "BHG returned a retirement receipt for a different assertion or version. The result is not confirmed; refresh the exact belief before retrying." };
    }
    return { status: "retired", receipt: payload };
  } catch {
    return mutationRequested
      ? { status: "error", message: "The connection ended before BHG confirmed retirement. It may have been recorded; refresh the exact belief before retrying." }
      : { status: "error", message: "BHG could not recheck the current evidence. No retirement request was sent; refresh and review the exact belief before trying again." };
  }
}

export function protectorTwinRetirementNotice(receipt: ProtectorTwinRetractionReceipt): string {
  return `Retired ${receipt.assertion_id} v${receipt.assertion_version} from current use at ${receipt.retracted_at}. The source, assertion, and prior session history remain; this append-only event is not erasure or recall of anything already shared.`;
}

export function protectorTwinRetirementConfirmation(action: "begin" | "cancel"): ProtectorTwinRetirementConfirmation {
  return { open: action === "begin", confirmed: false };
}

export function protectorTwinResponseMatchesSelection(
  value: unknown,
  selection: ProtectorTwinBeliefSelection,
  includeQuote: boolean,
): value is AssertionLookupResponse {
  if (!value || typeof value !== "object") return false;
  const result = value as Partial<AssertionLookupResponse>;
  const assertion = result.assertion;
  const source = result.source;
  const span = result.evidence_span;
  if (!assertion || !source || !span) return false;
  return result.data_boundary === "process_session_only" &&
    result.effective_date === selection.effectiveDate &&
    result.current_for_effective_date === true && result.conflict === false && result.no_external_send === true &&
    assertion.id === selection.id && assertion.version === selection.version &&
    assertion.predicate === selection.predicate && assertion.owner_validation === "accepted_by_owner" &&
    assertionTemporalWindowMatches(assertion, selection.effectiveDate) &&
    typeof assertion.value === "string" && typeof assertion.recorded_at === "string" &&
    Number.isFinite(Date.parse(assertion.recorded_at)) &&
    typeof assertion.assertion_sha256 === "string" && isSHA256(assertion.assertion_sha256) && assertion.evidence_span_id === span.span_id &&
    typeof source.filename === "string" && source.filename.length > 0 && typeof source.content_type === "string" &&
    typeof source.source_id === "string" && source.source_id.length > 0 &&
    source.extraction_state === "extracted" && typeof source.source_sha256 === "string" && isSHA256(source.source_sha256) &&
    Number.isInteger(source.byte_length) && source.byte_length >= 0 &&
    span.source_id === source.source_id && Number.isInteger(span.start_byte) && Number.isInteger(span.end_byte) &&
    span.start_byte >= 0 && span.end_byte > span.start_byte && span.end_byte <= source.byte_length &&
    typeof span.quote_sha256 === "string" && isSHA256(span.quote_sha256) &&
    span.quote_included === includeQuote && typeof result.assertion_trust_boundary === "string" &&
    typeof result.quote_trust_boundary === "string" &&
    (includeQuote ? typeof span.quote === "string" : span.quote === undefined);
}

export function protectorTwinFailureState(status: number, serverError = ""): Pick<ProtectorTwinBeliefReadoutProps, "state" | "message"> {
  if (status === 404) {
    return { state: "unavailable", message: "This exact assertion is unavailable in the current session." };
  }
  if (status === 409) {
    if (/owner.*verification|verification|same-user|sensitive/i.test(serverError)) {
      return { state: "blocked", message: "Owner verification or same-user isolation is not qualified, so BHG kept this lookup locked." };
    }
    if (/owner-accepted|owner accepted|not accepted by the owner/i.test(serverError)) {
      return { state: "blocked", message: "This assertion has not been accepted by the owner, so BHG will not present it as an owner-recorded belief." };
    }
    if (/retract/i.test(serverError)) {
      return { state: "blocked", message: "This exact assertion version has been retracted, so BHG will not use it as a current belief." };
    }
    if (/held for owner review|review hold/i.test(serverError)) {
      return { state: "blocked", message: "This exact assertion version is held for owner review and cannot be shown as current until that review is resolved." };
    }
    if (/unresolved conflict|conflict on the effective date/i.test(serverError)) {
      return { state: "blocked", message: "The assertion set has an unresolved conflict for the selected effective date, so BHG cannot identify one current belief." };
    }
    if (/not current|superseded/i.test(serverError)) {
      return { state: "blocked", message: "This assertion version is not current for the selected effective date. Refresh the belief list and inspect the current version." };
    }
    if (/source version|evidence span|digest|source.*changed/i.test(serverError)) {
      return { state: "blocked", message: "The exact source version or evidence span is unavailable or changed. Refresh and inspect the current evidence before relying on it." };
    }
    if (/changed during lookup|evidence changed|refresh and review|freshness/i.test(serverError)) {
      return { state: "blocked", message: "The assertion or evidence changed while BHG checked it. Refresh the belief list and inspect the exact current version again." };
    }
    return { state: "blocked", message: "BHG could not confirm this exact assertion as current and conflict-free. It may be held, changed, superseded, or in conflict." };
  }
  if (status === 401 || status === 403) {
    return { state: "blocked", message: "Owner verification is required before BHG can inspect this belief." };
  }
  if (status === 400) {
    return { state: "blocked", message: "BHG rejected the assertion or effective date. Refresh the selected belief and try again." };
  }
  return { state: "error", message: `BHG could not retrieve the evidence (HTTP ${status}). Check the local service and try again.` };
}

export function ProtectorTwinBeliefReadout({ state, result, message }: ProtectorTwinBeliefReadoutProps) {
  if (state === "idle") {
    return <p className="bhg-twin-belief__state" role="status">Select one exact accepted assertion and its effective date to inspect the evidence BHG recorded.</p>;
  }
  if (state === "loading") {
    return <p className="bhg-twin-belief__state" role="status" aria-live="polite">Checking the selected assertion against its current source and evidence span…</p>;
  }
  if (state !== "ready" || !result) {
    const statusRole = state === "blocked" || state === "error" ? "alert" : "status";
    return <p className={`bhg-twin-belief__state is-${state}`} role={statusRole}>{message ?? "The selected belief is unavailable for this session."}</p>;
  }

  const quoteVisible = result.evidence_span.quote_included && typeof result.evidence_span.quote === "string";
  return (
    <section className="bhg-twin-belief__evidence" aria-labelledby="twin-belief-evidence-title">
      <header className="bhg-twin-belief__evidence-header">
        <div>
          <p className="bhg-twin-belief__eyebrow">OWNER-RECORDED INTERPRETATION</p>
          <h3 id="twin-belief-evidence-title">Why BHG recorded this belief</h3>
        </div>
        <span className="bhg-twin-belief__badge">Read only</span>
      </header>
      <dl className="bhg-twin-belief__facts">
        <div><dt>Belief</dt><dd>{result.assertion.predicate}</dd></div>
        <div><dt>Recorded value</dt><dd>{result.assertion.value}</dd></div>
        <div><dt>Effective on</dt><dd>{result.effective_date}</dd></div>
        <div><dt>Current status</dt><dd>Current for this selected effective date.</dd></div>
        <div><dt>Valid time</dt><dd>Applies from {result.assertion.valid_from || "open"} until {result.assertion.valid_until || "open"} (end excluded); BHG checked it for {result.effective_date}.</dd></div>
        <div><dt>Conflict status</dt><dd>No unresolved conflict for this effective date.</dd></div>
        <div><dt>Retraction status</dt><dd>No retraction recorded for this exact assertion version.</dd></div>
        <div><dt>Review hold status</dt><dd>No active owner-review hold for this exact assertion version.</dd></div>
        <div><dt>Owner acceptance</dt><dd>{result.assertion.owner_validation}</dd></div>
        <div><dt>Assertion version</dt><dd>{result.assertion.id} · v{result.assertion.version}</dd></div>
        <div><dt>Assertion digest</dt><dd><code>{result.assertion.assertion_sha256}</code></dd></div>
        <div><dt>Recorded in BHG at</dt><dd>{result.assertion.recorded_at}</dd></div>
        <div><dt>Source</dt><dd>{result.source.filename} · {result.source.source_id} · {result.source.byte_length} bytes · {result.source.content_type}</dd></div>
        <div><dt>Source digest</dt><dd><code>{result.source.source_sha256}</code></dd></div>
        <div><dt>Source status</dt><dd>{result.source.extraction_state}; transform detail is unavailable from this lookup.</dd></div>
        <div><dt>Evidence span</dt><dd>{result.evidence_span.span_id} · bytes {result.evidence_span.start_byte}–{result.evidence_span.end_byte}</dd></div>
        <div><dt>Quote digest</dt><dd><code>{result.evidence_span.quote_sha256}</code></dd></div>
      </dl>
      {quoteVisible ? (
        <figure className="bhg-twin-belief__quote">
          <figcaption>{result.quote_trust_boundary} · included only by explicit local request</figcaption>
          <blockquote>{result.evidence_span.quote}</blockquote>
        </figure>
      ) : (
        <p className="bhg-twin-belief__quote-hidden">The source quote is hidden. BHG shows the exact span and digest without including the passage.</p>
      )}
      <aside className="bhg-twin-belief__trust" aria-label="Trust and storage boundary">
        <p><strong>Owner interpretation:</strong> {result.assertion_trust_boundary}</p>
        <p><strong>Imported source text:</strong> {result.quote_trust_boundary}. It remains untrusted evidence, whether hidden or shown by explicit quote opt-in.</p>
        <p>This readout does not endorse the source as true or grant authority to act.</p>
        <p><strong>Data boundary:</strong> This readout exists only in the current process session. It is not durably recovered; protected storage and deletion qualification (F13) remain prerequisites.</p>
        <p>{result.no_external_send ? "This lookup does not send data externally." : "External sharing status is unavailable."}</p>
      </aside>
    </section>
  );
}

export function ProtectorTwinRetirementControls({
  assertion,
  assertionSHA256,
  sourceSHA256,
  confirmationOpen,
  confirmed,
  busy,
  onBegin,
  onConfirmed,
  onConfirm,
  onCancel,
}: ProtectorTwinRetirementControlsProps) {
  return (
    <section className="bhg-twin-belief__retirement" aria-label="Retire assertion from current use">
      <h3>Retire this exact version from current use</h3>
      {!confirmationOpen ? (
        <button type="button" onClick={onBegin} disabled={busy}>Retire from current use</button>
      ) : (
        <>
          <p>Exact action: retire <strong>{assertion.id} v{assertion.version}</strong> ({assertion.predicate}: {assertion.value}) from current BHG use.</p>
          <p>Reviewed assertion digest: <code>{assertionSHA256}</code></p>
          <p>Reviewed source digest: <code>{sourceSHA256}</code></p>
          <p>The source, assertion, and prior history will remain in this process session. Retirement adds an append-only event; it does not erase them or undo anything already shared.</p>
          <label>
            <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => onConfirmed(event.target.checked)} />
            <span>I confirm retirement of this exact assertion version.</span>
          </label>
          <div className="bhg-twin-belief__retirement-actions">
            <button type="button" onClick={onConfirm} disabled={!confirmed || busy}>
              {busy ? "Retiring exact version…" : "Confirm retirement"}
            </button>
            <button type="button" className="secondary" onClick={onCancel} disabled={busy}>Cancel</button>
          </div>
        </>
      )}
    </section>
  );
}

export default function ProtectorTwinBeliefPanel({ assertion, assertionSetKey }: ProtectorTwinBeliefPanelProps) {
  const [includeQuote, setIncludeQuote] = useState(false);
  const [lookup, setLookup] = useState<ProtectorTwinBoundLookup>({ selectionKey: "", state: "idle", busy: false });
  const [retirementConfirmationOpen, setRetirementConfirmationOpen] = useState(false);
  const [retirementConfirmed, setRetirementConfirmed] = useState(false);
  const [retirementBusy, setRetirementBusy] = useState(false);
  const [retirementNotice, setRetirementNotice] = useState("");
  const [retirementError, setRetirementError] = useState("");
  const [retirementConfirmationKey, setRetirementConfirmationKey] = useState("");
  const requestGeneration = useRef(0);
  const retirementGeneration = useRef(0);
  const selected = validSelection(assertion) ? assertion : null;
  const selectionKey = protectorTwinSelectionKey(selected, includeQuote, assertionSetKey);
  const activeSelectionKey = useRef(selectionKey);
  activeSelectionKey.current = selectionKey;
  const visibleLookup = protectorTwinVisibleLookup(selectionKey, lookup);
  const { state, result, message, busy } = visibleLookup;
  const currentRetirementReviewKey = protectorTwinRetractionReviewKey(result);

  useEffect(() => {
    requestGeneration.current += 1;
    setLookup({ selectionKey: "", state: "idle", busy: false });
    setIncludeQuote(false);
    return () => { requestGeneration.current += 1; };
  }, [assertion?.id, assertion?.version, assertion?.predicate, assertion?.effectiveDate, assertionSetKey]);

  useEffect(() => {
    retirementGeneration.current += 1;
    setRetirementConfirmationOpen(false);
    setRetirementConfirmed(false);
    setRetirementBusy(false);
    setRetirementNotice("");
    setRetirementError("");
    setRetirementConfirmationKey("");
  }, [selectionKey]);

  useEffect(() => {
    if (retirementConfirmationKey && retirementConfirmationKey !== currentRetirementReviewKey) {
      setRetirementConfirmationOpen(false);
      setRetirementConfirmed(false);
      setRetirementConfirmationKey("");
    }
  }, [retirementConfirmationKey, currentRetirementReviewKey]);

  const inspect = async () => {
    if (!selected || busy) return;
    const generation = ++requestGeneration.current;
    const requestKey = protectorTwinSelectionKey(selected, includeQuote, assertionSetKey);
    const requestIsCurrent = () => protectorTwinRequestIsCurrent(
      requestKey,
      activeSelectionKey.current,
      generation,
      requestGeneration.current,
    );
    setLookup({ selectionKey: requestKey, state: "loading", busy: true });
    retirementGeneration.current += 1;
    setRetirementConfirmationOpen(false);
    setRetirementConfirmed(false);
    setRetirementConfirmationKey("");
    setRetirementError("");
    try {
      const outcome = await readProtectorTwinLookup(selected, includeQuote, fetch, requestIsCurrent);
      if (!requestIsCurrent() || !outcome) return;
      setLookup({ selectionKey: requestKey, ...outcome, busy: false });
    } finally {
      if (requestIsCurrent()) {
        setLookup((current) => current.selectionKey === requestKey ? { ...current, busy: false } : current);
      }
    }
  };

  const canRetireCurrent = Boolean(selected && state === "ready" && result &&
    result.assertion.id === selected.id && result.assertion.version === selected.version &&
    isSHA256(result.assertion.assertion_sha256) && isSHA256(result.source.source_sha256));

  const retireCurrent = async () => {
    if (!selected || !result || !canRetireCurrent || !retirementConfirmed || retirementBusy ||
      retirementConfirmationKey !== currentRetirementReviewKey) return;
    const requestKey = selectionKey;
    const generation = ++retirementGeneration.current;
    const requestIsCurrent = () => requestKey === activeSelectionKey.current && generation === retirementGeneration.current;
    setRetirementBusy(true);
    setRetirementError("");
    setRetirementNotice("");
    try {
      const confirmationKey = currentRetirementReviewKey;
      const outcome = await submitProtectorTwinRetraction(selected, result, true, fetch, () =>
        requestIsCurrent() && retirementConfirmationKey === confirmationKey &&
        protectorTwinRetractionReviewKey(result) === confirmationKey);
      if (!requestIsCurrent()) return;
      setRetirementConfirmationOpen(false);
      setRetirementConfirmed(false);
      if (outcome.status === "retired") {
        setRetirementNotice(protectorTwinRetirementNotice(outcome.receipt));
      }
      await inspect();
      if (outcome.status !== "retired" && outcome.status !== "cancelled") {
        setRetirementError(outcome.message);
      }
    } finally {
      if (requestKey === activeSelectionKey.current) setRetirementBusy(false);
    }
  };

  return (
    <section className="bhg-twin-belief" aria-labelledby="twin-belief-title">
      <header className="bhg-twin-belief__header">
        <div>
          <p className="bhg-twin-belief__eyebrow">PROTECTOR TWIN · EVIDENCE REVIEW</p>
          <h2 id="twin-belief-title">Why BHG holds this belief</h2>
        </div>
        <span className="bhg-twin-belief__badge">Owner-gated</span>
      </header>
      <p className="bhg-twin-belief__disclosure">Inspect one exact owner-accepted assertion against its current source version and byte span. You can retire that exact version from current use after owner confirmation; its source and historical claim remain. This is not erasure or recall of information already shared. BHG&apos;s recorded interpretation is not independent proof, a truth judgment, or general permission to act. Lookup data remains in the current process session; protected storage and deletion qualification remain open.</p>
      {selected ? (
        <div className="bhg-twin-belief__selection" aria-label="Selected belief">
          <span><strong>{selected.predicate}</strong></span>
          <span>{selected.id} · v{selected.version}</span>
          <span>Effective on {selected.effectiveDate}</span>
        </div>
      ) : (
        <p className="bhg-twin-belief__state is-unavailable" role="status">No valid exact assertion and effective date are selected. Choose a current accepted belief in the host view.</p>
      )}
      <label className="bhg-twin-belief__quote-option">
        <input type="checkbox" checked={includeQuote} disabled={!selected || busy || retirementBusy} onChange={(event) => {
          requestGeneration.current += 1;
          retirementGeneration.current += 1;
          setIncludeQuote(event.target.checked);
          setLookup({ selectionKey: "", state: "idle", busy: false });
          setRetirementConfirmationOpen(false);
          setRetirementConfirmed(false);
          setRetirementNotice("");
          setRetirementError("");
        }} />
        <span>Include the exact imported source quote in this local readout</span>
      </label>
      <div className="bhg-twin-belief__actions">
        <button type="button" onClick={() => void inspect()} disabled={!selected || busy || retirementBusy}>
          {busy ? "Checking evidence…" : "Inspect current evidence"}
        </button>
        <span>Owner verification is required by the local service.</span>
      </div>
      <ProtectorTwinBeliefReadout state={state} result={result} message={message} />
      {selected && <ProtectorTwinHistoryPanel key={`${selected.id}:${selected.version}:${assertionSetKey}`} assertionID={selected.id} />}
      {retirementNotice && <p className="bhg-twin-belief__retirement-notice" role="status">{retirementNotice}</p>}
      {retirementError && <p className="bhg-twin-belief__retirement-error" role="alert">{retirementError}</p>}
      {canRetireCurrent && selected && result && (
        <ProtectorTwinRetirementControls
          assertion={{ id: result.assertion.id, version: result.assertion.version, predicate: result.assertion.predicate, value: result.assertion.value }}
          assertionSHA256={result.assertion.assertion_sha256}
          sourceSHA256={result.source.source_sha256}
          confirmationOpen={retirementConfirmationOpen}
          confirmed={retirementConfirmed}
          busy={retirementBusy}
          onBegin={() => {
            const next = protectorTwinRetirementConfirmation("begin");
            setRetirementConfirmationOpen(next.open);
            setRetirementConfirmed(next.confirmed);
            setRetirementConfirmationKey(currentRetirementReviewKey);
            setRetirementError("");
          }}
          onConfirmed={setRetirementConfirmed}
          onConfirm={() => void retireCurrent()}
          onCancel={() => {
            const next = protectorTwinRetirementConfirmation("cancel");
            setRetirementConfirmationOpen(next.open);
            setRetirementConfirmed(next.confirmed);
            setRetirementError("");
          }}
        />
      )}
    </section>
  );
}

export function ProtectorTwinBeliefWorkspace({ assertions }: { assertions: readonly ProtectorTwinBeliefAssertionOption[] }) {
  const [selectedKey, setSelectedKey] = useState("");
  const [effectiveDate, setEffectiveDate] = useState("");
  const assertionSetKey = protectorTwinAssertionSetKey(assertions);
  const selected = assertions.find((assertion) => `${assertion.id}:${assertion.version}` === selectedKey) ?? null;
  const exactSelection = selected && effectiveDate ? { ...selected, effectiveDate } : null;

  useEffect(() => {
    if (selectedKey && !selected) {
      setSelectedKey("");
      setEffectiveDate("");
    }
  }, [selectedKey, assertionSetKey]);

  return (
    <div className="bhg-twin-belief-workspace">
      <div className="bhg-twin-belief-workspace__selection">
        <label htmlFor="protector-twin-belief-assertion">
          <span>Exact owner-accepted assertion</span>
          <select
            id="protector-twin-belief-assertion"
            value={selectedKey}
            onChange={(event) => {
              setSelectedKey(event.target.value);
              setEffectiveDate("");
            }}
            disabled={assertions.length === 0}
          >
            <option value="">{assertions.length === 0 ? "No accepted assertions available" : "Choose one exact assertion"}</option>
            {assertions.map((assertion) => (
              <option key={`${assertion.id}:${assertion.version}`} value={`${assertion.id}:${assertion.version}`}>
                {assertion.predicate} · v{assertion.version} · {assertion.id}
              </option>
            ))}
          </select>
        </label>
        <label htmlFor="protector-twin-belief-date">
          <span>Effective on</span>
          <input
            id="protector-twin-belief-date"
            type="date"
            value={effectiveDate}
            onChange={(event) => setEffectiveDate(event.target.value)}
            disabled={!selected}
          />
        </label>
      </div>
      <ProtectorTwinBeliefPanel assertion={exactSelection} assertionSetKey={assertionSetKey} />
    </div>
  );
}
