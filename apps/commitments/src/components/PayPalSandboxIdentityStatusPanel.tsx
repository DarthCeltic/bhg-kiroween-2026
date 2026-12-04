import { useEffect, useState } from "react";
import "./paypal-sandbox-identity-status-panel.css";

export const PAYPAL_SANDBOX_IDENTITY_STATUS_MAX_AGE_MS = 10 * 60 * 1000;

export type PayPalSandboxIdentityStatusRecord = {
  check_id: string;
  checked_at: string;
  account_reference: string;
  account_type: "PERSONAL" | "BUSINESS" | "PREMIER";
  verified_account: boolean;
  evidence_sha256: string;
};

export type PayPalSandboxIdentityPanelState =
  | { kind: "loading" }
  | { kind: "not-configured" }
  | { kind: "missing" }
  | { kind: "stale"; status: PayPalSandboxIdentityStatusRecord; freshUntil: string }
  | { kind: "ready"; status: PayPalSandboxIdentityStatusRecord; freshUntil: string }
  | { kind: "mismatch" }
  | { kind: "quarantined" }
  | { kind: "owner-verification-required" }
  | { kind: "unavailable" };

export type PayPalSandboxIdentitySnapshotInput = {
  configured: boolean;
  ledger_quarantined: boolean;
  status?: PayPalSandboxIdentityStatusRecord | null;
};

type RecordValue = Record<string, unknown>;

const checkIDPattern = /^pai_[a-f0-9]{32}$/;
const accountReferencePattern = /^acct-[a-f0-9]{16}$/;
const sha256Pattern = /^[a-f0-9]{64}$/;
const accountTypes = new Set(["PERSONAL", "BUSINESS", "PREMIER"]);

function isRecord(value: unknown): value is RecordValue {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function parseStatus(value: unknown): PayPalSandboxIdentityStatusRecord | null {
  if (!isRecord(value) || typeof value.check_id !== "string" || !checkIDPattern.test(value.check_id)
    || typeof value.checked_at !== "string" || Number.isNaN(Date.parse(value.checked_at))
    || typeof value.account_reference !== "string" || !accountReferencePattern.test(value.account_reference)
    || typeof value.account_type !== "string" || !accountTypes.has(value.account_type)
    || typeof value.verified_account !== "boolean"
    || typeof value.evidence_sha256 !== "string" || !sha256Pattern.test(value.evidence_sha256)) return null;
  return {
    check_id: value.check_id,
    checked_at: value.checked_at,
    account_reference: value.account_reference,
    account_type: value.account_type as PayPalSandboxIdentityStatusRecord["account_type"],
    verified_account: value.verified_account,
    evidence_sha256: value.evidence_sha256,
  };
}

function clientBindingSummary(state: PayPalSandboxIdentityPanelState): string {
  switch (state.kind) {
    case "ready":
    case "stale": return "Receipt matched by service to the current BHG Sandbox client";
    case "missing": return "No identity receipt matched to the current BHG Sandbox client";
    case "not-configured": return "No current BHG Sandbox client is configured";
    case "mismatch": return "Receipt attributes do not match the selected verified BUSINESS account";
    case "loading": return "Checking the current service-selected Sandbox client";
    case "quarantined":
    case "owner-verification-required":
    case "unavailable": return "Not verifiable";
  }
}

export function assessPayPalSandboxIdentitySnapshot(
  value: unknown,
  now: Date = new Date(),
): PayPalSandboxIdentityPanelState {
  if (!isRecord(value) || typeof value.configured !== "boolean" || typeof value.ledger_quarantined !== "boolean"
    || (value.redirect_configured !== undefined && typeof value.redirect_configured !== "boolean")
    || (value.environment !== undefined && value.environment !== "sandbox")) return { kind: "unavailable" };
  if (value.ledger_quarantined) return { kind: "quarantined" };
  if (!value.configured) return value.status == null ? { kind: "not-configured" } : { kind: "unavailable" };
  if (value.status == null) return { kind: "missing" };

  const status = parseStatus(value.status);
  if (!status || Number.isNaN(now.getTime())) return { kind: "unavailable" };
  if (status.account_type !== "BUSINESS" || !status.verified_account) return { kind: "mismatch" };

  const checkedAt = Date.parse(status.checked_at);
  const currentTime = now.getTime();
  if (checkedAt > currentTime) return { kind: "unavailable" };
  const freshUntil = new Date(checkedAt + PAYPAL_SANDBOX_IDENTITY_STATUS_MAX_AGE_MS).toISOString();
  if (currentTime >= Date.parse(freshUntil)) return { kind: "stale", status, freshUntil };
  return { kind: "ready", status, freshUntil };
}

export function PayPalSandboxIdentityStatusPanelContent({
  state,
  onRefresh,
}: {
  state: PayPalSandboxIdentityPanelState;
  onRefresh?: () => void;
}) {
  const status = state.kind === "ready" || state.kind === "stale" ? state.status : undefined;
  const freshUntil = state.kind === "ready" || state.kind === "stale" ? state.freshUntil : "";
  return (
    <section className="bhg-paypal-identity" aria-labelledby="bhg-paypal-identity-status-title">
      <header className="bhg-paypal-identity__header">
        <div>
          <p className="bhg-paypal-identity__eyebrow">PAYPAL SANDBOX | CURRENT CLIENT RECEIPT</p>
          <h4 id="bhg-paypal-identity-status-title">Connected account identity status</h4>
        </div>
        {onRefresh ? <button type="button" className="bhg-paypal-identity__refresh" onClick={onRefresh} disabled={state.kind === "loading"}>
          {state.kind === "loading" ? "Checking..." : "Refresh identity status"}
        </button> : null}
      </header>
      <p className="bhg-paypal-identity__boundary">
        This read-only status uses the current service-selected BHG Sandbox client and a Sandbox-only receipt. It does not prove first-party ownership or an administrator role, merchant authority, partner eligibility, or permission to write.
      </p>
      <dl className="bhg-paypal-identity__facts" aria-label="PayPal identity and execution boundary">
        <div><dt>Environment</dt><dd>PayPal Sandbox</dd></div>
        <div><dt>BHG client binding</dt><dd>{clientBindingSummary(state)}</dd></div>
        <div><dt>Provider-permission gate</dt><dd>Not qualified</dd></div>
        <div><dt>Provider writes</dt><dd>Disabled</dd></div>
      </dl>
      {state.kind === "loading" ? <p className="bhg-paypal-identity__message" role="status">Reading the owner-protected local identity receipt...</p> : null}
      {state.kind === "owner-verification-required" ? <p className="bhg-paypal-identity__message" role="alert">Verify the BHG owner session before reading this protected status.</p> : null}
      {state.kind === "not-configured" ? <p className="bhg-paypal-identity__message" role="status">The service has no current BHG Sandbox client configuration. No identity receipt can be matched.</p> : null}
      {state.kind === "missing" ? <p className="bhg-paypal-identity__message" role="status">No identity receipt is recorded for the service-selected BHG Sandbox client.</p> : null}
      {state.kind === "quarantined" ? <p className="bhg-paypal-identity__message" role="alert">The execution ledger is quarantined. Identity evidence is unavailable and cannot be used.</p> : null}
      {state.kind === "unavailable" ? <p className="bhg-paypal-identity__message" role="alert">The identity response is unavailable, malformed, or inconsistent. No identity conclusion is shown.</p> : null}
      {state.kind === "mismatch" ? <p className="bhg-paypal-identity__message" role="alert">The receipt is not for a verified BUSINESS account. Confirm the intended BHG Sandbox business account through the owner-controlled Sandbox account.</p> : null}
      {state.kind === "stale" ? <p className="bhg-paypal-identity__message" role="alert">This identity receipt is older than the existing ten-minute freshness profile. Refresh the status before relying on it.</p> : null}
      {status ? (
        <div className={`bhg-paypal-identity__receipt${state.kind === "stale" ? " is-stale" : ""}`} aria-label="Sandbox identity receipt details">
          <h5>{state.kind === "stale" ? "Identity receipt is stale" : "Current Sandbox identity observation"}</h5>
          <dl>
            <div><dt>Account type</dt><dd>{status.account_type}</dd></div>
            <div><dt>Verified account</dt><dd>{status.verified_account ? "Yes" : "No"}</dd></div>
            <div><dt>Checked</dt><dd><time dateTime={status.checked_at}>{status.checked_at}</time></dd></div>
            <div><dt>Fresh until under advisory profile</dt><dd><time dateTime={freshUntil}>{freshUntil}</time></dd></div>
            <div><dt>Local account reference</dt><dd><code>{status.account_reference}</code></dd></div>
            <div><dt>Receipt</dt><dd><code>{status.check_id}</code></dd></div>
            <div><dt>Evidence SHA-256</dt><dd><code>{status.evidence_sha256}</code></dd></div>
          </dl>
          <p>The account reference is pseudonymous. The owner must confirm that this is the intended first-party BHG Sandbox account. This identity observation does not prove account ownership, administrator role, or merchant permission.</p>
        </div>
      ) : null}
      <p className="bhg-paypal-identity__freshness">The ten-minute limit is the existing advisory identity-freshness rule. It is a display/readiness check only and does not qualify the provider-permission gate.</p>
      <p className="bhg-paypal-identity__partner-limit">BHG first-party Sandbox only. Partner onboarding and partner eligibility are not part of this workflow.</p>
    </section>
  );
}

export function PayPalSandboxIdentityStatusPanel({
  snapshot,
  loading = false,
  requestFailed = false,
  ownerVerificationRequired = false,
  onRefresh,
  now,
}: {
  snapshot: unknown;
  loading?: boolean;
  requestFailed?: boolean;
  ownerVerificationRequired?: boolean;
  onRefresh?: () => void;
  now?: Date;
}) {
  const [clock, setClock] = useState(() => new Date());
  const state: PayPalSandboxIdentityPanelState = loading ? { kind: "loading" }
    : ownerVerificationRequired ? { kind: "owner-verification-required" }
      : requestFailed ? { kind: "unavailable" }
        : assessPayPalSandboxIdentitySnapshot(snapshot, now ?? clock);
  const freshUntil = state.kind === "ready" ? state.freshUntil : "";

  useEffect(() => {
    if (now || !freshUntil) return;
    const delay = Math.max(0, Date.parse(freshUntil) - Date.now());
    const timeout = window.setTimeout(() => setClock(new Date()), delay);
    return () => window.clearTimeout(timeout);
  }, [now, freshUntil]);

  return <PayPalSandboxIdentityStatusPanelContent state={state} onRefresh={onRefresh} />;
}

export default PayPalSandboxIdentityStatusPanel;
