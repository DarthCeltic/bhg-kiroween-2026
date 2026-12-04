import { useEffect, useReducer, useRef, useState } from "react";
import "./verified-result-review.css";

type VerifiedResultEvidence = {
  assertion_id: string;
  version: number;
  project_id: string;
  agreement_id: string;
  predicate: string;
  value: string;
  valid_from?: string;
  valid_until?: string;
  source_id: string;
  source_sha256: string;
  span_start_byte: number;
  span_end_byte: number;
  quote: string;
};

type VerifiedResultPayload = {
  detail: {
    invoice_number: string;
    invoice_date: string;
    currency_code: string;
    memo?: string;
    payment_term: { term_type: string };
  };
  invoicer: {
    name: { given_name: string; surname: string };
    email_address: string;
    business_name: string;
  };
  primary_recipients: Array<{
    billing_info: {
      name: { given_name: string; surname: string };
      email_address: string;
    };
  }>;
  items: Array<{
    name: string;
    description: string;
    quantity: string;
    unit_amount: { currency_code: string; value: string };
    unit_of_measure: string;
  }>;
};

export type VerifiedResultReview = {
  operation_id: string;
  operation_type: "invoice.draft.create";
  environment: "sandbox";
  account_reference: string;
  payload_sha256: string;
  payload: VerifiedResultPayload;
  evidence_sha256: string;
  evidence: VerifiedResultEvidence[];
  authorization_status: "consumed";
  execution_status: "verified";
  synthetic_only_confirmed: true;
  receipt_id: string;
  receipt_sha256: string;
  receipt_created_at: string;
  receipt_chain_verified: true;
  provider_writes_enabled: false;
  historical_snapshot: true;
  read_only: true;
};

export type VerifiedResultExpectedDurableIdentity = {
  expectedPayloadSHA256?: string;
  expectedReceiptID?: string;
  expectedReceiptSHA256?: string;
};

type ResultReviewStatus = "idle" | "loading" | "error" | "ready";

export type VerifiedResultReviewState = {
  operationID: string;
  generation: number;
  status: ResultReviewStatus;
  review: VerifiedResultReview | null;
  error: string;
};

export type VerifiedResultReviewAction =
  | { type: "select"; operationID: string; generation: number }
  | { type: "begin"; operationID: string; generation: number }
  | { type: "success"; operationID: string; generation: number; review: VerifiedResultReview }
  | { type: "failure"; operationID: string; generation: number; error: string };

const operationIDPattern = /^op_[a-f0-9]{32}$/;
const accountReferencePattern = /^acct-[a-f0-9]{16}$/;
const digestPattern = /^[a-f0-9]{64}$/;
const maximumEvidenceRows = 32;
const maximumQuoteBytes = 16 * 1024;

const reviewKeys = [
  "operation_id", "operation_type", "environment", "account_reference", "payload_sha256", "payload", "evidence_sha256", "evidence",
  "authorization_status", "execution_status", "synthetic_only_confirmed", "receipt_id", "receipt_sha256",
  "receipt_created_at", "receipt_chain_verified", "provider_writes_enabled", "historical_snapshot", "read_only",
];

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function hasOnlyKeys(value: Record<string, unknown>, allowed: string[]): boolean {
  return Object.keys(value).every((key) => allowed.includes(key));
}

function boundedString(value: unknown, maximum = 4096): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= maximum;
}

function validName(value: unknown): value is { given_name: string; surname: string } {
  return isRecord(value) && hasOnlyKeys(value, ["given_name", "surname"]) &&
    boundedString(value.given_name, 140) && boundedString(value.surname, 140);
}

function validPayload(value: unknown): value is VerifiedResultPayload {
  if (!isRecord(value) || !hasOnlyKeys(value, ["detail", "invoicer", "primary_recipients", "items"]) ||
    !isRecord(value.detail) || !hasOnlyKeys(value.detail, ["invoice_number", "invoice_date", "currency_code", "memo", "payment_term"]) ||
    !boundedString(value.detail.invoice_number, 128) || !/^\d{4}-\d{2}-\d{2}$/.test(String(value.detail.invoice_date)) ||
    !/^[A-Z]{3}$/.test(String(value.detail.currency_code)) ||
    (value.detail.memo !== undefined && typeof value.detail.memo !== "string") ||
    !isRecord(value.detail.payment_term) || !hasOnlyKeys(value.detail.payment_term, ["term_type"]) ||
    !boundedString(value.detail.payment_term.term_type, 64) || !isRecord(value.invoicer) ||
    !hasOnlyKeys(value.invoicer, ["name", "email_address", "business_name"]) || !validName(value.invoicer.name) ||
    !boundedString(value.invoicer.email_address, 254) || !boundedString(value.invoicer.business_name, 300) ||
    !Array.isArray(value.primary_recipients) || value.primary_recipients.length !== 1 ||
    !Array.isArray(value.items) || value.items.length < 1 || value.items.length > 100) {
    return false;
  }
  const recipient = value.primary_recipients[0];
  if (!isRecord(recipient) || !hasOnlyKeys(recipient, ["billing_info"]) || !isRecord(recipient.billing_info) ||
    !hasOnlyKeys(recipient.billing_info, ["name", "email_address"]) || !validName(recipient.billing_info.name) ||
    !boundedString(recipient.billing_info.email_address, 254)) return false;
  const detail = value.detail as Record<string, unknown>;

  return value.items.every((item) => isRecord(item) && hasOnlyKeys(item, ["name", "description", "quantity", "unit_amount", "unit_of_measure"]) &&
    boundedString(item.name, 200) &&
    (item.description === undefined || (typeof item.description === "string" && item.description.length <= 1000)) &&
    typeof item.quantity === "string" && /^[1-9]\d{0,4}$/.test(item.quantity) && Number(item.quantity) <= 10_000 && isRecord(item.unit_amount) &&
    hasOnlyKeys(item.unit_amount, ["currency_code", "value"]) && item.unit_amount.currency_code === detail.currency_code &&
    typeof item.unit_amount.value === "string" && /^\d{1,10}(?:\.\d{1,2})?$/.test(item.unit_amount.value) &&
    boundedString(item.unit_of_measure, 64));
}

export function matchesVerifiedResultExpectedIdentity(
  review: { account_reference?: unknown; payload_sha256?: unknown; receipt_id?: unknown; receipt_sha256?: unknown },
  expectedAccountReference?: string,
  expectedDurableIdentity: VerifiedResultExpectedDurableIdentity = {},
): boolean {
  return (expectedAccountReference === undefined || review.account_reference === expectedAccountReference) &&
    (expectedDurableIdentity.expectedPayloadSHA256 === undefined || review.payload_sha256 === expectedDurableIdentity.expectedPayloadSHA256) &&
    (expectedDurableIdentity.expectedReceiptID === undefined || review.receipt_id === expectedDurableIdentity.expectedReceiptID) &&
    (expectedDurableIdentity.expectedReceiptSHA256 === undefined || review.receipt_sha256 === expectedDurableIdentity.expectedReceiptSHA256);
}

export function validateVerifiedResultReview(
  expectedOperationID: string, value: unknown, expectedAccountReference?: string,
  expectedDurableIdentity: VerifiedResultExpectedDurableIdentity = {},
): VerifiedResultReview {
  if (!operationIDPattern.test(expectedOperationID) || !isRecord(value) || !hasOnlyKeys(value, reviewKeys) ||
    value.operation_id !== expectedOperationID || value.operation_type !== "invoice.draft.create" ||
    value.environment !== "sandbox" || !accountReferencePattern.test(String(value.account_reference)) ||
    !matchesVerifiedResultExpectedIdentity(value, expectedAccountReference, expectedDurableIdentity) ||
    !digestPattern.test(String(value.payload_sha256)) || !validPayload(value.payload) ||
    !digestPattern.test(String(value.evidence_sha256)) || !Array.isArray(value.evidence) ||
    value.evidence.length < 1 || value.evidence.length > maximumEvidenceRows ||
    value.authorization_status !== "consumed" || value.execution_status !== "verified" ||
    value.synthetic_only_confirmed !== true || value.receipt_chain_verified !== true || value.historical_snapshot !== true ||
    value.read_only !== true || value.provider_writes_enabled !== false ||
    !boundedString(value.receipt_id, 256) || !digestPattern.test(String(value.receipt_sha256)) ||
    !boundedString(value.receipt_created_at, 64) || !Number.isFinite(Date.parse(String(value.receipt_created_at)))) {
    throw new Error("BHG did not return a complete, read-only synthetic result with a verified local receipt. Details remain hidden.");
  }
  const seenAssertionIDs = new Set<string>();
  const evidenceIsValid = value.evidence.every((entry) => {
    if (!isRecord(entry) || !hasOnlyKeys(entry, [
      "assertion_id", "version", "project_id", "agreement_id", "predicate", "value", "valid_from", "valid_until",
      "source_id", "source_sha256", "span_start_byte", "span_end_byte", "quote",
    ]) || !boundedString(entry.assertion_id, 128) || !Number.isSafeInteger(entry.version) || Number(entry.version) < 1 ||
      !boundedString(entry.project_id, 128) || !boundedString(entry.agreement_id, 128) ||
      !boundedString(entry.predicate, 512) || !boundedString(entry.value, 4096) ||
      !boundedString(entry.source_id, 128) || !digestPattern.test(String(entry.source_sha256)) ||
      !Number.isSafeInteger(entry.span_start_byte) || !Number.isSafeInteger(entry.span_end_byte) ||
      Number(entry.span_start_byte) < 0 || Number(entry.span_end_byte) <= Number(entry.span_start_byte) ||
      !boundedString(entry.quote, maximumQuoteBytes) || seenAssertionIDs.has(entry.assertion_id)) return false;
    seenAssertionIDs.add(entry.assertion_id);
    if ((entry.valid_from !== undefined && (typeof entry.valid_from !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(entry.valid_from))) ||
      (entry.valid_until !== undefined && (typeof entry.valid_until !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(entry.valid_until)))) return false;
    return new TextEncoder().encode(entry.quote).length === Number(entry.span_end_byte) - Number(entry.span_start_byte);
  });
  if (!evidenceIsValid) {
    throw new Error("BHG returned malformed or incomplete source evidence. Result details remain hidden.");
  }
  return value as unknown as VerifiedResultReview;
}

export function reduceVerifiedResultReview(state: VerifiedResultReviewState, action: VerifiedResultReviewAction): VerifiedResultReviewState {
  if (action.type === "select") {
    return { operationID: action.operationID, generation: action.generation, status: "idle", review: null, error: "" };
  }
  if (action.operationID !== state.operationID || action.generation < state.generation) return state;
  if (action.type === "begin") {
    return { operationID: action.operationID, generation: action.generation, status: "loading", review: null, error: "" };
  }
  if (action.generation !== state.generation) return state;
  if (action.type === "success") {
    return { ...state, status: "ready", review: action.review, error: "" };
  }
  return { ...state, status: "error", review: null, error: action.error };
}

export async function requestVerifiedResultReview(
  operationID: string,
  fetcher: typeof fetch = fetch,
  signal?: AbortSignal,
  expectedAccountReference?: string,
  expectedDurableIdentity: VerifiedResultExpectedDurableIdentity = {},
): Promise<VerifiedResultReview> {
  if (!operationIDPattern.test(operationID)) throw new Error("The exact operation ID is invalid; saved result details remain hidden.");
  let response: Response;
  try {
    response = await fetcher(`/api/v1/execution/operations/${encodeURIComponent(operationID)}/result-review`, {
      method: "POST", credentials: "same-origin", cache: "no-store", signal,
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ confirm_sensitive_review: true }),
    });
  } catch {
    throw new Error("The saved result could not be read from BHG. No stored result details are shown.");
  }
  if (!response.ok) {
    throw new Error(response.status === 409
      ? "BHG could not verify the saved operation or receipt chain. Result details remain hidden."
      : "BHG could not load the saved result. Result details remain hidden.");
  }
  let value: unknown;
  try {
    value = await response.json();
  } catch {
    throw new Error("BHG returned malformed result data. Result details remain hidden.");
  }
  return validateVerifiedResultReview(operationID, value, expectedAccountReference, expectedDurableIdentity);
}

export function canApplyVerifiedResultReviewResponse(
  requestedOperationID: string,
  currentOperationID: string,
  requestGeneration: number,
  currentGeneration: number,
): boolean {
  return requestedOperationID === currentOperationID && requestGeneration === currentGeneration;
}

export function currentVerifiedResultReview(state: VerifiedResultReviewState, operationID: string, ownerReviewAvailable: boolean): VerifiedResultReview | null {
  return ownerReviewAvailable && state.operationID === operationID && state.status === "ready" ? state.review : null;
}

export function VerifiedResultReviewReceipt({ review }: { review: VerifiedResultReview }) {
  return <article className="verified-result__receipt">
    <div className="verified-result__header">
      <strong>Verified synthetic invoice result</strong>
      <code>{review.operation_id}</code>
    </div>
    <p>This is a historical, read-only synthetic snapshot. It does not approve or execute another action and does not contact PayPal.</p>
    <dl className="verified-result__facts">
      <div><dt>Invoice</dt><dd>{review.payload.detail.invoice_number}</dd></div>
      <div><dt>Environment</dt><dd>Sandbox</dd></div>
      <div><dt>Sandbox account</dt><dd>{review.account_reference}</dd></div>
      <div><dt>Result</dt><dd>Verified synthetic readback</dd></div>
      <div><dt>Receipt</dt><dd>{review.receipt_id} · {new Date(review.receipt_created_at).toLocaleString()}</dd></div>
      <div><dt>Receipt chain</dt><dd>Verified locally</dd></div>
      <div><dt>Provider writes</dt><dd>Disabled</dd></div>
    </dl>
    <p className="verified-result__digest">Payload SHA-256 <code>{review.payload_sha256}</code><br />
      Evidence SHA-256 <code>{review.evidence_sha256}</code><br />
      Receipt SHA-256 <code>{review.receipt_sha256}</code></p>
    <details>
      <summary>Inspect the exact source passages</summary>
      <div className="verified-result__evidence">{review.evidence.map((entry) => <article key={`${entry.assertion_id}:${entry.version}`}>
        <strong>{entry.predicate}: {entry.value}</strong>
        <small>Assertion {entry.assertion_id} v{entry.version} · source {entry.source_id} · SHA-256 {entry.source_sha256}</small>
        <small>Scope {entry.project_id} / {entry.agreement_id} · bytes {entry.span_start_byte}–{entry.span_end_byte}</small>
        <blockquote>{entry.quote}</blockquote>
      </article>)}</div>
    </details>
    <details>
      <summary>Inspect frozen synthetic payload</summary>
      <pre>{JSON.stringify(review.payload, null, 2)}</pre>
    </details>
    <p className="verified-result__boundary">Receipt-chain and digest checks show local ledger integrity. They are not independent proof of a live PayPal result.</p>
  </article>;
}

export default function VerifiedResultReviewPanel({
  operationID, expectedAccountReference, expectedPayloadSHA256, expectedReceiptID, expectedReceiptSHA256,
  sensitiveAuthorizationAvailable, fetcher = fetch,
}: {
  operationID: string;
  expectedAccountReference?: string;
  expectedPayloadSHA256?: string;
  expectedReceiptID?: string;
  expectedReceiptSHA256?: string;
  sensitiveAuthorizationAvailable: boolean;
  fetcher?: typeof fetch;
}) {
  const expectedDurableIdentity = { expectedPayloadSHA256, expectedReceiptID, expectedReceiptSHA256 };
  const identityInputs = JSON.stringify([
    operationID, expectedAccountReference ?? null, expectedPayloadSHA256 ?? null,
    expectedReceiptID ?? null, expectedReceiptSHA256 ?? null, sensitiveAuthorizationAvailable,
  ]);
  const priorIdentityInputs = useRef(identityInputs);
  const identityEpoch = useRef(0);
  if (priorIdentityInputs.current !== identityInputs) {
    priorIdentityInputs.current = identityInputs;
    identityEpoch.current += 1;
  }
  // A-B-A scope changes must not revive a revealed receipt before the reset effect runs.
  const identityBinding = JSON.stringify([identityInputs, identityEpoch.current]);
  const [state, dispatch] = useReducer(reduceVerifiedResultReview, {
    operationID, generation: 0, status: "idle", review: null, error: "",
  });
  const [readBinding, setReadBinding] = useState<string | null>(null);
  const [confirmation, setConfirmation] = useState({ identityBinding, checked: false });
  const generationRef = useRef(0);
  const operationIDRef = useRef(operationID);
  const identityBindingRef = useRef(identityBinding);
  const authorizationRef = useRef(sensitiveAuthorizationAvailable);
  const controllerRef = useRef<AbortController | null>(null);
  const reviewInFlight = useRef(false);
  const confirmationGeneration = useRef(0);
  const confirmationToken = confirmationGeneration.current;
  operationIDRef.current = operationID;
  identityBindingRef.current = identityBinding;
  authorizationRef.current = sensitiveAuthorizationAvailable;

  useEffect(() => {
    const generation = ++generationRef.current;
    controllerRef.current?.abort();
    controllerRef.current = null;
    reviewInFlight.current = false;
    confirmationGeneration.current += 1;
    setReadBinding(null);
    setConfirmation({ identityBinding, checked: false });
    dispatch({ type: "select", operationID, generation });
    return () => {
      if (generationRef.current === generation) generationRef.current++;
      controllerRef.current?.abort();
      controllerRef.current = null;
      reviewInFlight.current = false;
      confirmationGeneration.current += 1;
    };
  }, [identityBinding, operationID, sensitiveAuthorizationAvailable]);

  const stateIsCurrent = state.operationID === operationID && readBinding === identityBinding;
  const status = stateIsCurrent && sensitiveAuthorizationAvailable ? state.status : "idle";
  const candidateReview = currentVerifiedResultReview(state, operationID, sensitiveAuthorizationAvailable);
  const review = stateIsCurrent && candidateReview &&
    matchesVerifiedResultExpectedIdentity(candidateReview, expectedAccountReference, expectedDurableIdentity)
    ? candidateReview : null;
  const error = stateIsCurrent && sensitiveAuthorizationAvailable ? state.error : "";
  const confirmed = confirmation.identityBinding === identityBinding && confirmation.checked;

  async function inspectSavedResult() {
    if (reviewInFlight.current || confirmationToken !== confirmationGeneration.current ||
      !sensitiveAuthorizationAvailable || !confirmed || !operationIDPattern.test(operationID) || status === "loading") return;
    reviewInFlight.current = true;
    confirmationGeneration.current += 1;
    setConfirmation({ identityBinding, checked: false });
    controllerRef.current?.abort();
    const controller = new AbortController();
    controllerRef.current = controller;
    const generation = ++generationRef.current;
    setReadBinding(identityBinding);
    dispatch({ type: "begin", operationID, generation });
    try {
      const result = await requestVerifiedResultReview(operationID, fetcher, controller.signal, expectedAccountReference, expectedDurableIdentity);
      if (!canApplyVerifiedResultReviewResponse(operationID, operationIDRef.current, generation, generationRef.current) ||
        identityBinding !== identityBindingRef.current || !authorizationRef.current) return;
      dispatch({ type: "success", operationID, generation, review: result });
    } catch (cause) {
      if (!canApplyVerifiedResultReviewResponse(operationID, operationIDRef.current, generation, generationRef.current) ||
        identityBinding !== identityBindingRef.current || !authorizationRef.current) return;
      dispatch({ type: "failure", operationID, generation, error: cause instanceof Error ? cause.message : "Saved result details remain hidden." });
    } finally {
      if (generationRef.current === generation) {
        controllerRef.current = null;
        reviewInFlight.current = false;
      }
    }
  }

  return <section className="verified-result" aria-labelledby="verified-result-title">
    <div className="verified-result__header">
      <h3 id="verified-result-title">Saved synthetic result</h3>
      <code>{operationID || "No operation selected"}</code>
    </div>
    <p>Opening this record can reveal the frozen invoice payload, recipient details, exact source quotes, and the local receipt.</p>
    {!sensitiveAuthorizationAvailable && <p className="verified-result__notice" role="status">The protected owner-review boundary is unavailable. Result details remain hidden.</p>}
    {!operationIDPattern.test(operationID) && <p className="verified-result__error" role="alert">Select one exact saved operation before reviewing a result.</p>}
    <label className="verified-result__consent">
      <input type="checkbox" checked={confirmed} disabled={!sensitiveAuthorizationAvailable || !operationIDPattern.test(operationID) || status === "loading"}
        onChange={(event) => {
          if (reviewInFlight.current || confirmationToken !== confirmationGeneration.current ||
            identityBinding !== identityBindingRef.current || !authorizationRef.current) return;
          confirmationGeneration.current += 1;
          setConfirmation({ identityBinding, checked: event.target.checked });
        }} />
      I want to reveal the exact stored synthetic result and its source passages for this operation.
    </label>
    <button type="button" disabled={!sensitiveAuthorizationAvailable || !confirmed || !operationIDPattern.test(operationID) || status === "loading"}
      onClick={() => void inspectSavedResult()}>
      {status === "loading" ? "Verifying saved result…" : status === "ready" ? "Refresh saved result review" : "Inspect saved result and evidence"}
    </button>
    {status === "error" && error && <p className="verified-result__error" role="alert">{error}</p>}
    {review && <VerifiedResultReviewReceipt review={review} />}
  </section>;
}
