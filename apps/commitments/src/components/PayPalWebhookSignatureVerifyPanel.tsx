import { useState } from "react";
import "./paypal-webhook-signature-verify.css";

export const PAYPAL_WEBHOOK_SIGNATURE_VERIFY_OPERATION = "paypal.webhooks.signature.verify.synthetic";
export const PAYPAL_WEBHOOK_SIGNATURE_VERIFY_ENDPOINT = "POST /api/v1/execution/paypal/webhooks/signature/verify-synthetic";
export const PAYPAL_WEBHOOK_SIGNATURE_VERIFY_ALGORITHM = "SHA256withRSA";

export type PayPalWebhookVerifyVariant = "valid" | "tampered_body";

export type PayPalWebhookVerificationResult = {
  verdict: "verified" | "invalid";
  reason: string;
  synthetic_only: boolean;
  raw_body_redacted: boolean;
  certificate: string;
  certificate_sha256: string;
  signing_algorithm: string;
  timestamp_policy: {
    name: string;
    max_past_age_seconds: number;
    max_future_skew_seconds: number;
    qualified: boolean;
  };
  replay_policy: {
    name: string;
    scope: string;
    retention_seconds: number;
    capacity_entries: number;
    qualified: boolean;
  };
  external_provider_contacted: boolean;
  provider_writes_attempted: boolean;
  event_persisted: boolean;
};

type RequestOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalWebhookVerifyRequest(variant: string, confirmSyntheticOnly: boolean) {
  if (variant !== "valid" && variant !== "tampered_body") {
    throw new Error("Choose one of the fixed synthetic verifier demonstrations.");
  }
  if (!confirmSyntheticOnly) {
    throw new Error("Confirm the synthetic-only verifier demonstration before continuing.");
  }
  return { variant, confirm_synthetic_only: true };
}

async function readJSON<T>(response: Response): Promise<T> {
  const body = (await response.json()) as T | { error?: string };
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Webhook signature verification failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

export async function requestSyntheticPayPalWebhookVerification(
  variant: string,
  confirmSyntheticOnly: boolean,
  options: RequestOptions = {},
): Promise<PayPalWebhookVerificationResult> {
  const body = buildSyntheticPayPalWebhookVerifyRequest(variant, confirmSyntheticOnly);
  const response = await (options.fetcher ?? fetch)("/api/v1/execution/paypal/webhooks/signature/verify-synthetic", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return readJSON<PayPalWebhookVerificationResult>(response);
}

function reasonLabel(reason: string): string {
  switch (reason) {
    case "signature_valid_and_transmission_new":
      return "Signature valid for this fixed synthetic sample.";
    case "signature_or_raw_body_mismatch":
      return "The signed bytes did not match; this synthetic message is invalid.";
    case "duplicate_transmission_refused":
      return "This transmission was already verified in this process session; the replay was refused.";
    case "malformed_synthetic_body":
      return "The fixed synthetic sample was malformed and was refused.";
    case "timestamp_outside_unqualified_synthetic_window":
      return "The transmission time is outside the unqualified synthetic test window.";
    case "invalid_transmission_header":
    case "invalid_transmission_time_header":
    case "invalid_transmission_signature_header":
      return "A synthetic transmission header is invalid.";
    case "in_session_replay_cache_full":
      return "The bounded in-session replay cache is full; verification failed closed.";
    default:
      return "The synthetic webhook message is invalid.";
  }
}

export function PayPalWebhookSignatureVerifyResult({ result }: { result: PayPalWebhookVerificationResult }) {
  const verified = result.verdict === "verified";
  return (
    <div className={`bhg-paypal-webhook-verify__result ${verified ? "is-verified" : "is-invalid"}`} role="status" aria-live="polite">
      <div className="bhg-paypal-webhook-verify__verdict">
        <strong>{verified ? "Verified" : "Invalid"}</strong>
        <span>{reasonLabel(result.reason)}</span>
      </div>
      <dl>
        <div><dt>Algorithm</dt><dd>{result.signing_algorithm}</dd></div>
        <div><dt>Pinned test certificate</dt><dd><code>{result.certificate_sha256}</code></dd></div>
        <div><dt>Raw body</dt><dd>{result.raw_body_redacted ? "Redacted" : "Not redacted"}</dd></div>
        <div><dt>Timestamp policy</dt><dd>{result.timestamp_policy.name.replaceAll("-", " ")} · {result.timestamp_policy.qualified ? "qualified" : "unqualified"}</dd></div>
        <div><dt>Replay policy</dt><dd>{result.replay_policy.scope.replaceAll("_", " ")} · {result.replay_policy.capacity_entries} entries · {result.replay_policy.qualified ? "qualified" : "unqualified"}</dd></div>
        <div><dt>Contacted PayPal</dt><dd>{result.external_provider_contacted ? "Yes" : "No"}</dd></div>
        <div><dt>Event persisted</dt><dd>{result.event_persisted ? "Yes" : "No"}</dd></div>
      </dl>
      <p>This result covers only the pinned synthetic fixture. It does not authenticate or accept a real webhook.</p>
    </div>
  );
}

export default function PayPalWebhookSignatureVerifyPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<PayPalWebhookVerificationResult | null>(null);

  const verify = async (variant: PayPalWebhookVerifyVariant) => {
    setBusy(true);
    setError("");
    setResult(null);
    try {
      setResult(await requestSyntheticPayPalWebhookVerification(variant, confirmed));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic webhook verifier could not run.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="bhg-paypal-webhook-verify" aria-labelledby="paypal-webhook-verify-title">
      <header className="bhg-paypal-webhook-verify__header">
        <div>
          <p className="bhg-paypal-webhook-verify__eyebrow">F21 PAYPAL PORTFOLIO · WEBHOOK SECURITY</p>
          <h2 id="paypal-webhook-verify-title">Verify a synthetic webhook signature</h2>
        </div>
        <span>Offline demo</span>
      </header>
      <p className="bhg-paypal-webhook-verify__disclosure">
        Synthetic demo only. The API accepts a fixed fixture choice; this form cannot submit event bodies or transmission headers. It checks the fixture’s original bytes against a pinned test certificate and never exposes the body.
      </p>
      <div className="bhg-paypal-webhook-verify__method">
        <p><strong>Self-verification</strong> uses the exact original raw bytes, decimal CRC32, PayPal’s separator-delimited signing string, and {PAYPAL_WEBHOOK_SIGNATURE_VERIFY_ALGORITHM}.</p>
        <p>The certificate reference is pinned to a synthetic <code>.invalid</code> URL and is never fetched. The PayPal verify endpoint, OAuth, credentials, network, and provider writes are not used.</p>
      </div>
      <p className="bhg-paypal-webhook-verify__policy" role="note">
        Timestamp and replay windows are injected synthetic test policies, marked unqualified. The replay cache is bounded process-session memory and clears when the process restarts; these values are not a production policy.
      </p>
      <label className="bhg-paypal-webhook-verify__consent">
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => setConfirmed(event.target.checked)} />
        <span>I confirm this is a fixed synthetic-only verification demonstration.</span>
      </label>
      <div className="bhg-paypal-webhook-verify__actions">
        <button type="button" disabled={!confirmed || busy} onClick={() => void verify("valid")}>
          {busy ? "Checking…" : "Verify synthetic sample"}
        </button>
        <button type="button" disabled={!confirmed || busy} onClick={() => void verify("tampered_body")}>
          Check tampered-body refusal
        </button>
      </div>
      {error && <p className="bhg-paypal-webhook-verify__error" role="alert">{error}</p>}
      {result && <PayPalWebhookSignatureVerifyResult result={result} />}
      <p className="bhg-paypal-webhook-verify__boundary">This is not a public receiver or live webhook acceptance. Verified fixture content is not sent to Evidence, wake, or the PayPal ledger.</p>
    </section>
  );
}
