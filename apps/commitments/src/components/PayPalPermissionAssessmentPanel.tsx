import { useEffect, useState } from "react";
import "./paypal-permission-assessment.css";

export const PAYPAL_PERMISSION_ASSESSMENT_PATH = "/api/v1/execution/paypal/permission-assessment";

export type PayPalPermissionAssessmentOutcome =
  | "evidence_sufficient"
  | "missing"
  | "stale"
  | "contradictory"
  | "wrong_account"
  | "wrong_credential"
  | "insufficient_scope"
  | "permission_denied"
  | "revoked"
  | "unavailable";

export type PayPalPermissionAssessmentSourceError = {
  source: string;
  code: string;
};

export type SafePayPalPermissionAssessment = {
  outcome: PayPalPermissionAssessmentOutcome;
  checkedAt: string;
  evidenceReferenceCount: number;
  sourceErrors: PayPalPermissionAssessmentSourceError[];
  firstPartyReadBinding?: {
    outcome: PayPalPermissionAssessmentOutcome;
    reason: string;
    blockers: string[];
    evidenceReferenceCount: number;
  };
};

export type PayPalPermissionAssessmentPanelState =
  | { kind: "loading" }
  | { kind: "ready"; assessment: SafePayPalPermissionAssessment }
  | { kind: "unavailable"; message: string; assessment?: SafePayPalPermissionAssessment }
  | { kind: "owner-verification-required" }
  | { kind: "error"; message: string };

type RequestOptions = { fetcher?: typeof fetch };

type RecordValue = Record<string, unknown>;

const validOutcomes = new Set<PayPalPermissionAssessmentOutcome>([
  "evidence_sufficient",
  "missing",
  "stale",
  "contradictory",
  "wrong_account",
  "wrong_credential",
  "insufficient_scope",
  "permission_denied",
  "revoked",
  "unavailable",
]);

const receiptIDPattern = /^[a-z][a-z0-9]{1,7}_[a-f0-9]{32}$/;
const sha256Pattern = /^[a-f0-9]{64}$/;

const blockerText: Record<string, string> = {
  "current_target:unavailable": "The current Sandbox account target could not be resolved.",
  "current_target:target_mismatch": "The retained identity evidence does not match the service-resolved account.",
  "credential_provider:not_configured": "The service-owned Sandbox credential source is not configured.",
  "credential_provider:unavailable": "The service-owned Sandbox credential source could not be read.",
  "account_identity_receipt:receipt_missing": "A current linked Sandbox account identity receipt is missing.",
  "account_identity_receipt:stale": "The account identity receipt is older than this advisory policy allows.",
  "account_identity_receipt:integrity_failed": "The account identity receipt could not be integrity-verified.",
  "account_identity_receipt:target_mismatch": "The retained identity receipt does not verify the selected Sandbox account.",
  "app_scope_receipt:receipt_missing": "A current Sandbox app-scope receipt is missing.",
  "app_scope_receipt:stale": "The app-scope receipt is older than this advisory policy allows.",
  "app_scope_receipt:integrity_failed": "The app-scope receipt could not be integrity-verified.",
  "merchant_permission_receipt:contract_missing": "No supported account-level merchant-permission receipt is available. App scopes and account identity alone do not prove merchant authority.",
  "merchant_permission_receipt:receipt_missing": "An account-level merchant-permission receipt is missing.",
  "merchant_permission_receipt:stale": "The account-level permission receipt is older than this advisory policy allows.",
  "merchant_permission_receipt:target_mismatch": "The permission receipt is not bound to the current linked account.",
  "execution_ledger:unavailable": "The local execution ledger could not be read.",
  "execution_ledger:quarantined": "The local execution ledger is quarantined, so its evidence cannot be used.",
  "execution_ledger:integrity_failed": "The local execution history failed integrity verification.",
  "freshness_policy:policy_unavailable": "The code-owned advisory freshness policy is unavailable.",
  "permission_assessment_service:unavailable": "The service-owned permission assessment is not connected.",
};

function isRecord(value: unknown): value is RecordValue {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isReceiptReference(value: unknown): boolean {
  if (!isRecord(value)) return false;
  return typeof value.receipt_id === "string" && receiptIDPattern.test(value.receipt_id)
    && typeof value.evidence_sha256 === "string" && sha256Pattern.test(value.evidence_sha256)
    && Number.isSafeInteger(value.history_sequence) && Number(value.history_sequence) > 0
    && typeof value.history_event_sha256 === "string" && sha256Pattern.test(value.history_event_sha256);
}

function referencesMatch(left: unknown[], right: unknown[]): boolean {
  return left.length === right.length && left.every((reference, index) => {
    if (!isRecord(reference) || !isRecord(right[index])) return false;
    return reference.receipt_id === right[index].receipt_id
      && reference.evidence_sha256 === right[index].evidence_sha256
      && reference.history_sequence === right[index].history_sequence
      && reference.history_event_sha256 === right[index].history_event_sha256;
  });
}

type SnapshotParse =
  | { ok: true; assessment: SafePayPalPermissionAssessment }
  | { ok: false; kind: "malformed" | "contradictory" };

function parseAssessmentSnapshot(value: unknown): SnapshotParse {
  if (!isRecord(value) || !isRecord(value.assessment)) return { ok: false, kind: "malformed" };
  const assessment = value.assessment;
  if (value.gate_status !== "not_qualified" || value.provider_writes_enabled !== false
    || assessment.gate_code !== "provider_permission"
    || assessment.evidence_type !== "paypal_connected_account_permission"
    || assessment.evaluator_id !== "paypal_account_permission_v1"
    || assessment.read_only !== true || assessment.provider_writes_enabled !== false) {
    return { ok: false, kind: "contradictory" };
  }
  if (typeof assessment.outcome !== "string" || !validOutcomes.has(assessment.outcome as PayPalPermissionAssessmentOutcome)
    || typeof assessment.checked_at !== "string" || Number.isNaN(Date.parse(assessment.checked_at))
    || typeof assessment.reason !== "string" || !Array.isArray(assessment.blockers)
    || !assessment.blockers.every((blocker) => typeof blocker === "string")
    || typeof assessment.evidence_sha256 !== "string"
    || (assessment.evidence_sha256 !== "" && !sha256Pattern.test(assessment.evidence_sha256))
    || (assessment.evidence_sha256 === "" && assessment.outcome !== "unavailable")
    || !Array.isArray(assessment.evidence_references) || !assessment.evidence_references.every(isReceiptReference)
    || !Array.isArray(value.evidence_dependencies) || !value.evidence_dependencies.every(isReceiptReference)
    || !referencesMatch(assessment.evidence_references, value.evidence_dependencies)
    || !Array.isArray(value.source_errors)
    || !value.source_errors.every((sourceError) => isRecord(sourceError)
      && typeof sourceError.source === "string" && typeof sourceError.code === "string")) {
    return { ok: false, kind: "malformed" };
  }

  let firstPartyReadBinding: SafePayPalPermissionAssessment["firstPartyReadBinding"];
  if (value.first_party_read_binding !== undefined && value.first_party_read_binding !== null) {
    const binding = value.first_party_read_binding;
    if (!isRecord(binding) || typeof binding.outcome !== "string"
      || !validOutcomes.has(binding.outcome as PayPalPermissionAssessmentOutcome)
      || typeof binding.checked_at !== "string" || Number.isNaN(Date.parse(binding.checked_at))
      || typeof binding.reason !== "string" || !Array.isArray(binding.blockers)
      || !binding.blockers.every((blocker) => typeof blocker === "string")
      || !Array.isArray(binding.evidence_references) || !binding.evidence_references.every(isReceiptReference)
      || typeof binding.evidence_sha256 !== "string" || !sha256Pattern.test(binding.evidence_sha256)
      || typeof binding.read_evidence_sufficient !== "boolean"
      || binding.read_evidence_sufficient !== (binding.outcome === "evidence_sufficient")
      || typeof binding.invoice_read_scope_observed !== "boolean"
      || typeof binding.invoice_readwrite_scope_observed !== "boolean"
      || typeof binding.write_authority_verified !== "boolean" || binding.write_authority_verified
      || typeof binding.dispatch_gate_qualified !== "boolean" || binding.dispatch_gate_qualified
      || typeof binding.provider_writes_enabled !== "boolean" || binding.provider_writes_enabled) {
      return { ok: false, kind: "contradictory" };
    }
    firstPartyReadBinding = {
      outcome: binding.outcome as PayPalPermissionAssessmentOutcome,
      reason: binding.reason,
      blockers: [...binding.blockers] as string[],
      evidenceReferenceCount: binding.evidence_references.length,
    };
  }

  return {
    ok: true,
    assessment: {
      outcome: assessment.outcome as PayPalPermissionAssessmentOutcome,
      checkedAt: assessment.checked_at,
      evidenceReferenceCount: assessment.evidence_references.length,
      sourceErrors: value.source_errors.map((sourceError) => ({
        source: String((sourceError as RecordValue).source),
        code: String((sourceError as RecordValue).code),
      })),
      firstPartyReadBinding,
    },
  };
}

function safeResponseMessage(kind: "malformed" | "contradictory"): string {
  return kind === "contradictory"
    ? "The server response conflicted with the required closed-gate policy. The result was not trusted."
    : "The permission assessment returned an unreadable response. The result was not trusted.";
}

export async function requestPayPalPermissionAssessment(
  options: RequestOptions = {},
): Promise<PayPalPermissionAssessmentPanelState> {
  try {
    const response = await (options.fetcher ?? fetch)(PAYPAL_PERMISSION_ASSESSMENT_PATH, {
      method: "GET",
      credentials: "same-origin",
      cache: "no-store",
      headers: { Accept: "application/json" },
    });

    if (response.status === 409) return { kind: "owner-verification-required" };

    if (!response.ok && response.status !== 503) {
      return { kind: "error", message: `The permission assessment request failed (HTTP ${response.status}).` };
    }

    let payload: unknown;
    try {
      payload = await response.json();
    } catch {
      return response.status === 503
        ? { kind: "unavailable", message: "The permission assessment service is unavailable." }
        : { kind: "error", message: "The permission assessment returned an unreadable response. The result was not trusted." };
    }

    const parsed = parseAssessmentSnapshot(payload);
    if (!parsed.ok) return { kind: "error", message: safeResponseMessage(parsed.kind) };

    if (response.status === 503 || parsed.assessment.outcome === "unavailable") {
      return {
        kind: "unavailable",
        message: "The assessment service or a required evidence source is unavailable. The provider gate remains closed.",
        assessment: parsed.assessment,
      };
    }
    return { kind: "ready", assessment: parsed.assessment };
  } catch {
    return { kind: "error", message: "The permission assessment could not be reached. The provider gate remains closed." };
  }
}

function outcomeLabel(outcome: PayPalPermissionAssessmentOutcome): string {
  switch (outcome) {
    case "evidence_sufficient": return "Advisory evidence is current";
    case "missing": return "Evidence is missing";
    case "stale": return "Evidence is stale";
    case "contradictory": return "Evidence conflicts";
    case "wrong_account": return "Account evidence does not match";
    case "wrong_credential": return "App identity does not match";
    case "insufficient_scope": return "App scope is insufficient";
    case "permission_denied": return "Merchant permission is denied";
    case "revoked": return "Merchant permission was revoked";
    case "unavailable": return "Assessment is unavailable";
  }
}

function outcomeSummary(outcome: PayPalPermissionAssessmentOutcome): string {
  switch (outcome) {
    case "evidence_sufficient": return "The retained evidence meets this advisory assessment profile. This does not qualify provider permission or allow a write.";
    case "missing": return "One or more required permission evidence sources are missing.";
    case "stale": return "One or more retained permission evidence sources exceed the advisory freshness policy.";
    case "contradictory": return "The retained evidence is inconsistent or does not link to one verified history.";
    case "wrong_account": return "The retained identity or permission evidence is not bound to the current linked merchant.";
    case "wrong_credential": return "The retained evidence belongs to a different Sandbox app identity.";
    case "insufficient_scope": return "The retained app-scope evidence does not include the required permissions.";
    case "permission_denied": return "The linked merchant has not granted the required account-level permission.";
    case "revoked": return "The linked merchant permission was revoked.";
    case "unavailable": return "The assessment could not verify the required local evidence.";
  }
}

function blockerMessages(assessment: SafePayPalPermissionAssessment): string[] {
  const messages = assessment.sourceErrors.map((sourceError) =>
    blockerText[`${sourceError.source}:${sourceError.code}`] ?? "A required permission evidence source could not be verified.");
  if (messages.length > 0) return Array.from(new Set(messages));
  if (assessment.outcome === "evidence_sufficient") return [];
  return [outcomeSummary(assessment.outcome)];
}

function ProviderPermissionDisclosure() {
  return (
    <aside className="bhg-paypal-permission__boundary" aria-label="Provider permission boundary">
      <strong>Provider gate: Not qualified</strong>
      <strong>Provider writes: Disabled</strong>
      <p>This read-only assessment is advisory and cannot qualify or change dispatch gates.</p>
      <p>The service uses a code-owned ten-minute v1 freshness profile for this advisory check only; it is not a provider-permission qualification.</p>
    </aside>
  );
}

export function PayPalPermissionAssessmentPanelContent({
  state,
  onRefresh,
}: {
  state: PayPalPermissionAssessmentPanelState;
  onRefresh?: () => void;
}) {
  return (
    <section className="bhg-paypal-permission" aria-labelledby="paypal-permission-title">
      <header className="bhg-paypal-permission__header">
        <div>
          <p className="bhg-paypal-permission__eyebrow">P0 PAYPAL | PERMISSION EVIDENCE</p>
          <h2 id="paypal-permission-title">Review permission evidence</h2>
        </div>
        <span>Read only</span>
      </header>
      <p className="bhg-paypal-permission__intro">
        This owner-verified read checks the current service-owned identity and verified local receipts. It never calls a PayPal endpoint or changes an execution gate.
      </p>
      {state.kind === "loading" && <p className="bhg-paypal-permission__status" role="status" aria-live="polite">Checking local permission evidence...</p>}
      {state.kind === "owner-verification-required" && (
        <p className="bhg-paypal-permission__message" role="alert">Owner verification is required before this protected assessment can be read.</p>
      )}
      {state.kind === "unavailable" && (
        <div className="bhg-paypal-permission__message" role="alert">
          <strong>Assessment unavailable</strong>
          <p>{state.message}</p>
          {state.assessment && <PermissionAssessmentResult assessment={state.assessment} />}
        </div>
      )}
      {state.kind === "error" && <p className="bhg-paypal-permission__message" role="alert">{state.message}</p>}
      {state.kind === "ready" && <PermissionAssessmentResult assessment={state.assessment} />}
      {onRefresh && (
        <button className="bhg-paypal-permission__refresh" type="button" onClick={onRefresh} disabled={state.kind === "loading"}>
          {state.kind === "loading" ? "Checking..." : "Refresh read-only assessment"}
        </button>
      )}
      <ProviderPermissionDisclosure />
    </section>
  );
}

function PermissionAssessmentResult({ assessment }: { assessment: SafePayPalPermissionAssessment }) {
  const blockers = blockerMessages(assessment);
  return (
    <div className={`bhg-paypal-permission__result is-${assessment.outcome}`} aria-label="Redacted permission evidence outcome">
      <div>
        <p className="bhg-paypal-permission__outcome-label">Evidence outcome</p>
        <h3>{outcomeLabel(assessment.outcome)}</h3>
        <p>{outcomeSummary(assessment.outcome)}</p>
      </div>
      <div className="bhg-paypal-permission__blockers">
        <h4>{assessment.sourceErrors.length > 0 ? "Evidence blockers" : "Assessment limits"}</h4>
        <ul>
          {blockers.length > 0
            ? blockers.map((message) => <li key={message}>{message}</li>)
            : <li>No evidence blocker was reported for this advisory snapshot; the provider gate remains closed.</li>}
        </ul>
      </div>
      {assessment.firstPartyReadBinding && (
        <div className="bhg-paypal-permission__blockers" aria-label="First-party read binding evidence">
          <h4>First-party seller/app read binding · {outcomeLabel(assessment.firstPartyReadBinding.outcome)}</h4>
          <p>{assessment.firstPartyReadBinding.reason}</p>
          <ul>
            {assessment.firstPartyReadBinding.blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}
          </ul>
        </div>
      )}
      {!assessment.firstPartyReadBinding && (
        <div className="bhg-paypal-permission__blockers" aria-label="First-party read binding evidence">
          <h4>First-party seller/app read binding · Not assessed</h4>
          <p>The service did not return a composite read assessment. Treat seller/app read evidence as insufficient; the provider gate remains not qualified and provider writes remain disabled.</p>
        </div>
      )}
      <p className="bhg-paypal-permission__meta">{assessment.evidenceReferenceCount} verified receipt reference{assessment.evidenceReferenceCount === 1 ? "" : "s"} considered. Receipt IDs, digests, account identifiers, and credentials are not shown.</p>
    </div>
  );
}

export default function PayPalPermissionAssessmentPanel({ fetcher }: RequestOptions) {
  const [state, setState] = useState<PayPalPermissionAssessmentPanelState>({ kind: "loading" });

  async function refresh() {
    setState({ kind: "loading" });
    setState(await requestPayPalPermissionAssessment({ fetcher }));
  }

  useEffect(() => {
    let active = true;
    void requestPayPalPermissionAssessment({ fetcher }).then((nextState) => {
      if (active) setState(nextState);
    });
    return () => { active = false; };
  }, [fetcher]);

  return <PayPalPermissionAssessmentPanelContent state={state} onRefresh={() => void refresh()} />;
}
