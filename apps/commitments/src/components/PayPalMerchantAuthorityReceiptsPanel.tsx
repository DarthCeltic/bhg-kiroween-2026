import { useCallback, useEffect, useRef, useState } from "react";
import "./paypal-merchant-authority-receipts.css";

export const PAYPAL_MERCHANT_AUTHORITY_RECEIPTS_PATH = "/api/v1/execution/paypal/merchant-authority-receipts";

export type MerchantAuthorityReceiptState =
  | "owner_attested_current"
  | "missing"
  | "stale"
  | "revoked"
  | "denied"
  | "mismatched"
  | "unavailable"
  | "contradictory";

export type SafeMerchantAuthorityReceiptReference = {
  receipt_id: string;
  evidence_sha256: string;
  history_sequence: number;
  history_event_sha256: string;
};

export type SafeMerchantAuthorityReceipts = {
  state: MerchantAuthorityReceiptState;
  checked_at: string;
  fresh_until?: string;
  permission_receipt: SafeMerchantAuthorityReceiptReference | null;
  revocation_receipt: SafeMerchantAuthorityReceiptReference | null;
  evidence_dependencies: SafeMerchantAuthorityReceiptReference[];
  source_errors: Array<{ source: string; code: string }>;
  gate_status: "not_qualified";
  owner_attestation_only: boolean;
  provider_role_verified: false;
  provider_writes_enabled: false;
  read_only: true;
};

export type MerchantAuthorityReceiptsPanelState =
  | { kind: "loading" }
  | { kind: "ready"; receipts: SafeMerchantAuthorityReceipts }
  | { kind: "unavailable"; message: string; receipts?: SafeMerchantAuthorityReceipts }
  | { kind: "owner-verification-required" }
  | { kind: "error"; message: string };

type RequestOptions = { fetcher?: typeof fetch };
type RecordValue = Record<string, unknown>;

const receiptStates = new Set<MerchantAuthorityReceiptState>([
  "owner_attested_current", "missing", "stale", "revoked", "denied", "mismatched", "unavailable", "contradictory",
]);
const receiptIDPattern = /^pmp_[a-f0-9]{32}$/;
const revocationIDPattern = /^pvr_[a-f0-9]{32}$/;
const otherReceiptIDPattern = /^(?:pai|psc)_[a-f0-9]{32}$/;
const sha256Pattern = /^[a-f0-9]{64}$/;
const tokenPattern = /^[a-z][a-z0-9_]{0,63}$/;

const stateCopy: Record<MerchantAuthorityReceiptState, { label: string; explanation: string }> = {
  owner_attested_current: {
    label: "Current owner attestation",
    explanation: "This records the owner's exact local action. PayPal's external merchant-role configuration is still unverified.",
  },
  missing: {
    label: "Receipt missing",
    explanation: "A current merchant-authority receipt is unavailable. App OAuth scopes and account identity do not prove merchant authority.",
  },
  stale: {
    label: "Evidence is stale",
    explanation: "One or more linked identity, app-scope, or owner-attestation receipts are outside the current freshness window.",
  },
  revoked: {
    label: "Owner attestation revoked",
    explanation: "The exact owner-attested permission receipt has a retained revocation.",
  },
  denied: {
    label: "Permission denied",
    explanation: "The exact owner-attested permission state is denied.",
  },
  mismatched: {
    label: "Evidence does not match",
    explanation: "The retained identity, app scope, or owner-attestation receipt does not match the current target.",
  },
  unavailable: {
    label: "Receipt status unavailable",
    explanation: "A required local evidence source could not be verified. No permission conclusion can be made.",
  },
  contradictory: {
    label: "Receipt evidence conflicts",
    explanation: "The receipt references or closed-gate status are inconsistent. No permission conclusion can be made.",
  },
};

function isRecord(value: unknown): value is RecordValue {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isReceiptReference(value: unknown, expected: "permission" | "revocation" | "dependency"): value is SafeMerchantAuthorityReceiptReference {
  if (!isRecord(value) || typeof value.receipt_id !== "string"
    || typeof value.evidence_sha256 !== "string" || !sha256Pattern.test(value.evidence_sha256)
    || !Number.isSafeInteger(value.history_sequence) || Number(value.history_sequence) < 1
    || typeof value.history_event_sha256 !== "string" || !sha256Pattern.test(value.history_event_sha256)) return false;
  if (expected === "permission") return receiptIDPattern.test(value.receipt_id);
  if (expected === "revocation") return revocationIDPattern.test(value.receipt_id);
  return receiptIDPattern.test(value.receipt_id) || revocationIDPattern.test(value.receipt_id) || otherReceiptIDPattern.test(value.receipt_id);
}

function sameReference(left: SafeMerchantAuthorityReceiptReference, right: SafeMerchantAuthorityReceiptReference): boolean {
  return left.receipt_id === right.receipt_id && left.evidence_sha256 === right.evidence_sha256
    && left.history_sequence === right.history_sequence && left.history_event_sha256 === right.history_event_sha256;
}

function parseMerchantAuthorityReceipts(value: unknown): SafeMerchantAuthorityReceipts | null {
  if (!isRecord(value) || typeof value.state !== "string" || !receiptStates.has(value.state as MerchantAuthorityReceiptState)
    || typeof value.checked_at !== "string" || Number.isNaN(Date.parse(value.checked_at))
    || (value.fresh_until !== undefined && (typeof value.fresh_until !== "string" || Number.isNaN(Date.parse(value.fresh_until))))
    || value.gate_status !== "not_qualified" || value.owner_attestation_only !== (value.permission_receipt !== null)
    || value.provider_role_verified !== false || value.provider_writes_enabled !== false || value.read_only !== true
    || !Array.isArray(value.evidence_dependencies) || !Array.isArray(value.source_errors)) return null;

  const permission = value.permission_receipt === null ? null
    : isReceiptReference(value.permission_receipt, "permission") ? value.permission_receipt : undefined;
  const revocation = value.revocation_receipt === null ? null
    : isReceiptReference(value.revocation_receipt, "revocation") ? value.revocation_receipt : undefined;
  if (permission === undefined || revocation === undefined) return null;

  const dependencies: SafeMerchantAuthorityReceiptReference[] = [];
  for (const dependency of value.evidence_dependencies) {
    if (!isReceiptReference(dependency, "dependency")) return null;
    dependencies.push(dependency);
  }
  const expectedDependencies = [permission, revocation].filter((item): item is SafeMerchantAuthorityReceiptReference => item !== null);
  if (dependencies.length !== expectedDependencies.length
    || !dependencies.every((item, index) => sameReference(item, expectedDependencies[index]))) return null;

  const errors: Array<{ source: string; code: string }> = [];
  for (const sourceError of value.source_errors) {
    if (!isRecord(sourceError) || typeof sourceError.source !== "string" || !tokenPattern.test(sourceError.source)
      || typeof sourceError.code !== "string" || !tokenPattern.test(sourceError.code)) return null;
    errors.push({ source: sourceError.source, code: sourceError.code });
  }

  const state = value.state as MerchantAuthorityReceiptState;
  if (state === "owner_attested_current" && (permission === null || revocation !== null)) return null;
  if (state === "revoked" && (permission === null || revocation === null)) return null;
  if (state === "denied" && permission === null) return null;
  if ((state === "unavailable" || state === "contradictory") && (permission !== null || revocation !== null || dependencies.length !== 0)) return null;

  return {
    state,
    checked_at: value.checked_at,
    ...(typeof value.fresh_until === "string" ? { fresh_until: value.fresh_until } : {}),
    permission_receipt: permission,
    revocation_receipt: revocation,
    evidence_dependencies: dependencies,
    source_errors: errors,
    gate_status: "not_qualified",
    owner_attestation_only: value.owner_attestation_only,
    provider_role_verified: false,
    provider_writes_enabled: false,
    read_only: true,
  };
}

function currentReceiptFresh(receipts: SafeMerchantAuthorityReceipts, now = Date.now()): boolean {
  if (receipts.state !== "owner_attested_current") return true;
  if (!receipts.fresh_until) return false;
  const checkedAt = Date.parse(receipts.checked_at);
  const freshUntil = Date.parse(receipts.fresh_until);
  return Number.isFinite(now) && checkedAt <= now && freshUntil > now && freshUntil > checkedAt;
}

export async function requestPayPalMerchantAuthorityReceipts(
  options: RequestOptions = {},
): Promise<MerchantAuthorityReceiptsPanelState> {
  try {
    const response = await (options.fetcher ?? fetch)(PAYPAL_MERCHANT_AUTHORITY_RECEIPTS_PATH, {
      method: "GET",
      credentials: "same-origin",
      cache: "no-store",
      headers: { Accept: "application/json" },
    });
    if (response.status === 409) return { kind: "owner-verification-required" };
    if (!response.ok && response.status !== 503) {
      return { kind: "error", message: `The receipt request failed (HTTP ${response.status}).` };
    }
    let payload: unknown;
    try {
      payload = await response.json();
    } catch {
      return { kind: "error", message: "The receipt response could not be read. No authority conclusion was accepted." };
    }
    const receipts = parseMerchantAuthorityReceipts(payload);
    if (!receipts) return { kind: "error", message: "The receipt response did not match the closed, read-only contract." };
    if (!currentReceiptFresh(receipts)) {
      return { kind: "error", message: "The local receipt freshness window has elapsed or is missing. Refresh the protected read before relying on it." };
    }
    if (response.status === 503 && receipts.state !== "unavailable" && receipts.state !== "contradictory") {
      return { kind: "error", message: "The receipt response did not match the closed, read-only contract." };
    }
    if (response.status === 503 || receipts.state === "unavailable" || receipts.state === "contradictory") {
      return {
        kind: "unavailable",
        message: "The local receipt cannot be used for provider authorization. The provider-permission gate remains unqualified.",
        receipts,
      };
    }
    return { kind: "ready", receipts };
  } catch {
    return { kind: "error", message: "The local receipt service could not be reached. The provider-permission gate remains unqualified." };
  }
}

export function PayPalMerchantAuthorityReceiptsPanelContent({
  state,
  onRefresh,
}: {
  state: MerchantAuthorityReceiptsPanelState;
  onRefresh?: () => void;
}) {
  const elapsed = state.kind === "ready" && !currentReceiptFresh(state.receipts);
  const receipts = elapsed ? undefined : state.kind === "ready" ? state.receipts
    : state.kind === "unavailable" && state.receipts?.state !== "owner_attested_current" ? state.receipts : undefined;
  return (
    <section className="paypal-merchant-authority" aria-labelledby="paypal-merchant-authority-title">
      <header className="paypal-merchant-authority__header">
        <div>
          <p className="paypal-merchant-authority__eyebrow">PayPal | local evidence</p>
          <h2 id="paypal-merchant-authority-title">Merchant authority receipt</h2>
        </div>
        {onRefresh ? <button type="button" onClick={onRefresh}>Refresh</button> : null}
      </header>
      <p className="paypal-merchant-authority__boundary">
        Read-only, locally retained evidence. Owner verification records your local action; it does not verify PayPal's merchant-role configuration or authorize a provider write.
      </p>
      <details className="paypal-merchant-authority__owner-decision">
        <summary>Direct first-party Sandbox path selected</summary>
        <p>The integration design is direct first-party. The Sandbox seller and REST app are not yet identified. This design decision does not establish PayPal merchant role or authorize a write. The following owner inputs remain open:</p>
        <ul>
          <li>Identify the selected Sandbox business seller and REST app by safe references and fingerprints. Obtain a PayPal-origin record tying that exact app/client to that merchant's current direct role and <code>invoice.draft.create</code> permission. Do not supply credentials.</li>
          <li>Confirm Invoicing is enabled for that seller and resolve the exact create-scope string against the current app grant.</li>
          <li>After the approved package identifies its callback, confirm that callback is registered to the selected Sandbox app.</li>
          <li>Select a Sandbox personal buyer account for the fabricated invoice recipient.</li>
          <li>Separately consent to one reviewed Sandbox DRAFT for the corrected synthetic USD 360 case. Adapter qualification is a different owner decision and may create up to two Sandbox DRAFTs.</li>
        </ul>
        <p>App scopes, profile identity, and local owner verification do not establish provider merchant role. The provider-permission gate remains not qualified and writes stay disabled until an approved PayPal-origin source and trusted reader exist.</p>
      </details>
      <dl className="paypal-merchant-authority__gate-summary" aria-label="Provider authorization boundary">
        <div><dt>Provider-permission gate</dt><dd>Not qualified</dd></div>
        <div><dt>Provider writes</dt><dd>Disabled</dd></div>
      </dl>
      {state.kind === "loading" ? <p role="status">Reading the current receipt...</p> : null}
      {state.kind === "owner-verification-required" ? <p role="alert">Verify the owner session before reading this protected receipt.</p> : null}
      {state.kind === "error" ? <p role="alert">{state.message}</p> : null}
      {elapsed ? <p role="alert">The local receipt freshness window has elapsed. Refresh this protected read before relying on it.</p> : null}
      {state.kind === "unavailable" ? <p role="alert">{state.message}</p> : null}
      {receipts ? <MerchantAuthorityReceiptDetails receipts={receipts} /> : null}
    </section>
  );
}

function MerchantAuthorityReceiptDetails({ receipts }: { receipts: SafeMerchantAuthorityReceipts }) {
  const copy = stateCopy[receipts.state];
  const references = [receipts.permission_receipt, receipts.revocation_receipt]
    .filter((reference): reference is SafeMerchantAuthorityReceiptReference => reference !== null);
  return (
    <div className={`paypal-merchant-authority__result is-${receipts.state}`}>
      <h3>{copy.label}</h3>
      <p>{copy.explanation}</p>
      <dl>
        <div><dt>Checked</dt><dd><time dateTime={receipts.checked_at}>{receipts.checked_at}</time></dd></div>
        {receipts.fresh_until ? <div><dt>Fresh until</dt><dd><time dateTime={receipts.fresh_until}>{receipts.fresh_until}</time></dd></div> : null}
      </dl>
      {references.length > 0 ? (
        <ul className="paypal-merchant-authority__references" aria-label="Verified receipt references">
          {references.map((reference) => (
            <li key={reference.receipt_id}>
              <strong>{reference.receipt_id.startsWith("pvr_") ? "Revocation" : "Owner permission"}</strong>
              <code>{reference.receipt_id}</code>
              <span>Evidence SHA-256 <code>{reference.evidence_sha256}</code></span>
              <span>History event {reference.history_sequence}: <code>{reference.history_event_sha256}</code></span>
            </li>
          ))}
        </ul>
      ) : <p>No merchant-authority receipt reference is available.</p>}
      <ul className="paypal-merchant-authority__source-errors" aria-label="Evidence source status">
        {receipts.source_errors.map((sourceError, index) => (
          <li key={`${sourceError.source}:${sourceError.code}:${index}`}><code>{sourceError.source}</code>: <code>{sourceError.code}</code></li>
        ))}
      </ul>
    </div>
  );
}

export default function PayPalMerchantAuthorityReceiptsPanel({ fetcher }: RequestOptions) {
  const [state, setState] = useState<MerchantAuthorityReceiptsPanelState>({ kind: "loading" });
  const [, setFreshnessRevision] = useState(0);
  const generation = useRef(0);
  const mounted = useRef(false);
  const refresh = useCallback(async () => {
    const requestGeneration = ++generation.current;
    setState({ kind: "loading" });
    const nextState = await requestPayPalMerchantAuthorityReceipts({ fetcher });
    if (mounted.current && requestGeneration === generation.current) setState(nextState);
  }, [fetcher]);

  useEffect(() => {
    mounted.current = true;
    void refresh();
    return () => {
      mounted.current = false;
      generation.current++;
    };
  }, [refresh]);

  useEffect(() => {
    if (state.kind !== "ready" || state.receipts.state !== "owner_attested_current" || !state.receipts.fresh_until) return;
    const delay = Math.max(1, Math.min(2_147_483_647, Date.parse(state.receipts.fresh_until) - Date.now() + 1));
    const timer = setTimeout(() => setFreshnessRevision((revision) => revision + 1), delay);
    return () => clearTimeout(timer);
  }, [state]);

  return <PayPalMerchantAuthorityReceiptsPanelContent state={state} onRefresh={() => void refresh()} />;
}
