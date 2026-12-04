import { useEffect, useState } from "react";
import { getOwnerWebAuthnCredential, isSerializedOwnerWebAuthnCredential, type SerializedOwnerWebAuthnCredential } from "../ownerWebAuthn";
import "./paypal-operation-proof.css";

const planPath = "/api/v1/execution/paypal/operation-proofs/plans";
const runsPath = "/api/v1/execution/paypal/operation-proofs/runs";
const operationName = "paypal.sandbox.invoice.draft.create_and_same_id_readback_operation_proof";
const policyID = "paypal-sandbox-one-draft-operation-proof";
const businessEmailPattern = /^sb-[a-z0-9]+@business\.example\.com$/i;
const personalEmailPattern = /^sb-[a-z0-9]+@personal\.example\.com$/i;
const sha256Pattern = /^[a-f0-9]{64}$/i;

type JSONRecord = Record<string, unknown>;

type PayPalOperationProofBuild = {
  commit: string;
  modified: boolean;
  executable_sha256: string;
  api_contract_version: number;
};

type PayPalOperationProofPayload = {
  detail: { invoice_number: string; currency_code: string; invoice_date?: string };
  invoicer: { email_address: string };
  primary_recipients: Array<{ billing_info: { email_address: string } }>;
  items: Array<{
    name: string;
    description?: string;
    quantity: string | number;
    unit_amount: { currency_code: string; value: string };
  }>;
  [key: string]: unknown;
};

type PayPalOperationProofPlan = {
  run_id: string;
  operation_id: string;
  invoice_number: string;
  payload_sha256: string;
  payload: PayPalOperationProofPayload;
  environment: "sandbox";
  account_reference: string;
  identity_check_id: string;
  identity_account_type: string;
  scope_check_id: string;
  invoice_read_check_id: string;
  build: PayPalOperationProofBuild;
  consent_phrase: string;
  expires_at: string;
  provider_draft_may_remain: true;
  max_possible_drafts: 1;
  normal_dispatch_enabled: false;
};

type WebAuthnRequestOptionsJSON = Omit<PublicKeyCredentialRequestOptions, "challenge" | "allowCredentials"> & {
  challenge: string;
  allowCredentials?: Array<Omit<PublicKeyCredentialDescriptor, "id"> & { id: string }>;
};

type PayPalOperationProofOwnerOptions = {
  ceremony_id: string;
  action: {
    action_id: string;
    operation: string;
    account_identity: string;
    payload_sha256: string;
    evidence_sha256: string;
    policy_id: string;
    policy_version: number;
  };
  action_sha256: string;
  options: { publicKey: WebAuthnRequestOptionsJSON };
  payload: unknown;
  evidence: unknown;
  expires_at: string;
};

type PayPalOperationProofReceipt = {
  run_id: string;
  state: string;
  stop_reason?: string;
  environment: string;
  operation_id: string;
  invoice_number: string;
  payload_sha256: string;
  account_reference: string;
  build: PayPalOperationProofBuild;
  provider_invoice_id_sha256?: string;
  provider_api_requests: number;
  provider_state_change_attempted: boolean;
  create_http_status?: number;
  read_http_status?: number;
  readback_matches?: Record<string, boolean> | null;
  receipt_reference: string;
  receipt_integrity_verified: boolean;
  operation_observation: {
    status: string;
    operation: string;
    operation_id: string;
    payload_sha256: string;
    account_reference: string;
    build: PayPalOperationProofBuild;
    observed_at?: string;
    reusable_for_other_operation: boolean;
    merchant_role_qualified: boolean;
    normal_dispatch_enabled: boolean;
  };
  read_only: boolean;
  normal_dispatch_enabled: boolean;
  merchant_role_qualified: boolean;
  finished: boolean;
  updated_at: string;
};

type PayPalOperationProofRunList = { runs: PayPalOperationProofReceipt[]; read_only: boolean };

class OperationProofRequestError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
    this.name = "OperationProofRequestError";
  }
}

function isRecord(value: unknown): value is JSONRecord {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isHexSHA256(value: unknown): value is string {
  return typeof value === "string" && sha256Pattern.test(value);
}

async function requestJSON<T>(path: string, init: RequestInit = {}): Promise<T> {
  let response: Response;
  try {
    response = await fetch(path, {
      ...init,
      credentials: "same-origin",
      cache: "no-store",
      headers: { Accept: "application/json", ...(init.headers ?? {}) },
    });
  } catch {
    throw new OperationProofRequestError("BHG's protected operation-proof API could not be reached.", 0);
  }
  const body = await response.json().catch(() => ({}));
  if (!response.ok) {
    const message = isRecord(body) && typeof body.error === "string"
      ? body.error
      : `BHG operation-proof request failed (HTTP ${response.status}).`;
    throw new OperationProofRequestError(message, response.status);
  }
  return body as T;
}

function exactConsentPhrase(runID: string): string {
  return `CREATE ONE USD 1.00 SANDBOX DRAFT AND READ BACK THAT SAME ID ${runID}`;
}

export function validatePayPalOperationProofPlan(
  value: unknown,
  expectedBusinessEmail: string,
  expectedPersonalEmail: string,
): PayPalOperationProofPlan {
  if (!isRecord(value) || !isRecord(value.payload) || !isRecord(value.payload.detail) ||
    !isRecord(value.payload.invoicer) || !Array.isArray(value.payload.primary_recipients) ||
    !isRecord(value.payload.primary_recipients[0]) ||
    !isRecord(value.payload.primary_recipients[0].billing_info) || !Array.isArray(value.payload.items) ||
    !isRecord(value.payload.items[0]) || !isRecord(value.payload.items[0].unit_amount) || !isRecord(value.build)) {
    throw new Error("BHG returned an incomplete one-draft plan. No provider request was made.");
  }
  const runID = value.run_id;
  const item = value.payload.items[0] as Record<string, unknown>;
  const unitAmount = item.unit_amount as Record<string, unknown>;
  const primaryRecipient = value.payload.primary_recipients[0] as Record<string, unknown>;
  const billingInfo = primaryRecipient.billing_info as Record<string, unknown>;
  const businessEmail = expectedBusinessEmail.trim().toLowerCase();
  const personalEmail = expectedPersonalEmail.trim().toLowerCase();
  const plan = value as unknown as PayPalOperationProofPlan;
  const quantity = Number(item.quantity);
  if (typeof runID !== "string" || !/^pp1_[a-f0-9]{32}$/.test(runID) ||
    typeof value.operation_id !== "string" || !/^op_[a-f0-9]{32}$/.test(value.operation_id) ||
    typeof value.invoice_number !== "string" || !/^BHGQ-[A-Fa-f0-9]{16}$/.test(value.invoice_number) ||
    !isHexSHA256(value.payload_sha256) || value.environment !== "sandbox" ||
    typeof value.account_reference !== "string" || !/^acct-[a-f0-9]{16}$/.test(value.account_reference) ||
    typeof value.identity_check_id !== "string" || value.identity_check_id.length === 0 ||
    typeof value.scope_check_id !== "string" || value.scope_check_id.length === 0 ||
    typeof value.invoice_read_check_id !== "string" || value.invoice_read_check_id.length === 0 ||
    typeof value.build.commit !== "string" || value.build.commit.length === 0 ||
    !isHexSHA256(value.build.executable_sha256) ||
    value.payload.detail.invoice_number !== value.invoice_number || value.payload.detail.currency_code !== "USD" ||
    value.payload.invoicer.email_address !== businessEmail || businessEmailPattern.test(businessEmail) === false ||
    billingInfo.email_address !== personalEmail || personalEmailPattern.test(personalEmail) === false ||
    value.payload.primary_recipients.length !== 1 || value.payload.items.length !== 1 ||
    item.name !== "Synthetic proof item" || quantity !== 1 ||
    unitAmount.currency_code !== "USD" || unitAmount.value !== "1.00" ||
    value.consent_phrase !== exactConsentPhrase(runID) || typeof value.expires_at !== "string" ||
    !Number.isFinite(Date.parse(value.expires_at)) || Date.parse(value.expires_at) <= Date.now() ||
    value.provider_draft_may_remain !== true || value.max_possible_drafts !== 1 ||
    value.normal_dispatch_enabled !== false) {
    throw new Error("BHG's plan does not match one exact synthetic USD 1.00 Sandbox DRAFT and same-ID GET. No provider request was made.");
  }
  return plan;
}

function validateOwnerOptions(value: unknown, plan: PayPalOperationProofPlan): PayPalOperationProofOwnerOptions {
  if (!isRecord(value) || !isRecord(value.action) || !isRecord(value.options) ||
    !isRecord(value.options.publicKey)) {
    throw new Error("BHG did not return a complete owner-verification challenge. No provider request was made.");
  }
  const options = value as unknown as PayPalOperationProofOwnerOptions;
  const action = options.action;
  if (typeof options.ceremony_id !== "string" || options.ceremony_id.length === 0 ||
    action.action_id !== `paypal-sandbox-one-draft-proof:${plan.run_id}` || action.operation !== operationName ||
    action.account_identity !== plan.account_reference || action.payload_sha256 !== plan.payload_sha256 ||
    action.policy_id !== policyID || action.policy_version !== 1 || !isHexSHA256(action.evidence_sha256) ||
    !isHexSHA256(options.action_sha256) || typeof options.options.publicKey.challenge !== "string" ||
    options.options.publicKey.challenge.length < 16 || typeof options.expires_at !== "string" ||
    !Number.isFinite(Date.parse(options.expires_at)) || Date.parse(options.expires_at) <= Date.now()) {
    throw new Error("The owner challenge does not match this exact generated plan. No provider request was made.");
  }
  return options;
}

function validatePayPalOperationProofReceipt(
  value: unknown,
  expectedRunID: string,
  expectedPlan?: PayPalOperationProofPlan,
): PayPalOperationProofReceipt {
  if (!isRecord(value) || typeof value.run_id !== "string" || value.run_id !== expectedRunID ||
    !/^pp1_[a-f0-9]{32}$/.test(value.run_id) || typeof value.state !== "string" ||
    typeof value.operation_id !== "string" || !/^op_[a-f0-9]{32}$/.test(value.operation_id) ||
    typeof value.invoice_number !== "string" || !/^BHGQ-[A-Fa-f0-9]{16}$/.test(value.invoice_number) ||
    !isHexSHA256(value.payload_sha256) || typeof value.receipt_reference !== "string" ||
    value.receipt_reference.length === 0 || value.environment !== "sandbox" ||
    typeof value.provider_api_requests !== "number" || !Number.isSafeInteger(value.provider_api_requests) ||
    value.provider_api_requests < 0 || value.normal_dispatch_enabled !== false ||
    value.merchant_role_qualified !== false || typeof value.receipt_integrity_verified !== "boolean" ||
    typeof value.read_only !== "boolean" || typeof value.finished !== "boolean") {
    throw new Error("The saved operation-proof receipt did not match this exact run. Do not repeat the provider action.");
  }
  const receipt = value as unknown as PayPalOperationProofReceipt;
  if (expectedPlan && (receipt.operation_id !== expectedPlan.operation_id ||
    receipt.invoice_number !== expectedPlan.invoice_number || receipt.payload_sha256 !== expectedPlan.payload_sha256 ||
    receipt.account_reference !== expectedPlan.account_reference)) {
    throw new Error("The saved receipt belongs to a different operation than the reviewed plan. Do not repeat the provider action.");
  }
  return receipt;
}

function decodeBase64URL(value: string): ArrayBuffer {
  const normalized = value.replace(/-/g, "+").replace(/_/g, "/");
  const padded = normalized.padEnd(Math.ceil(normalized.length / 4) * 4, "=");
  const binary = window.atob(padded);
  const bytes = new Uint8Array(binary.length);
  for (let index = 0; index < binary.length; index += 1) bytes[index] = binary.charCodeAt(index);
  return bytes.buffer;
}

function encodeBase64URL(value: ArrayBuffer): string {
  const bytes = new Uint8Array(value);
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return window.btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "");
}

function prepareRequestOptions(value: WebAuthnRequestOptionsJSON): PublicKeyCredentialRequestOptions {
  return {
    ...value,
    challenge: decodeBase64URL(value.challenge),
    allowCredentials: value.allowCredentials?.map((credential) => ({
      ...credential,
      id: decodeBase64URL(credential.id),
    })),
  };
}

function serializeAssertion(credential: PublicKeyCredential | SerializedOwnerWebAuthnCredential): JSONRecord {
  if (isSerializedOwnerWebAuthnCredential(credential)) return credential as unknown as JSONRecord;
  if (!(credential.response instanceof AuthenticatorAssertionResponse)) {
    throw new Error("The authenticator did not return a WebAuthn assertion. No provider request was made.");
  }
  const response = credential.response;
  return {
    id: credential.id,
    rawId: encodeBase64URL(credential.rawId),
    type: credential.type,
    authenticatorAttachment: credential.authenticatorAttachment,
    clientExtensionResults: credential.getClientExtensionResults(),
    response: {
      clientDataJSON: encodeBase64URL(response.clientDataJSON),
      authenticatorData: encodeBase64URL(response.authenticatorData),
      signature: encodeBase64URL(response.signature),
      userHandle: response.userHandle ? encodeBase64URL(response.userHandle) : null,
    },
  };
}

function safeRunList(value: unknown): PayPalOperationProofRunList {
  if (!isRecord(value) || value.read_only !== true || !Array.isArray(value.runs)) {
    throw new Error("The protected operation-proof receipt list was not verified.");
  }
  const runs = value.runs.map((item) => {
    if (!isRecord(item) || typeof item.run_id !== "string") throw new Error("The receipt list contains an invalid run entry.");
    return validatePayPalOperationProofReceipt(item, item.run_id);
  });
  return { runs, read_only: true };
}

function formatTime(value: string): string {
  const time = Date.parse(value);
  return Number.isFinite(time) ? new Date(time).toLocaleString() : "Time unavailable";
}

const exactReadbackKeys = [
  "provider_id", "draft_status", "merchant", "recipient", "invoice_number", "invoice_date",
  "currency", "memo", "payment_terms", "line_items", "total",
] as const;

export function isDefinitivePayPalOperationProofOutcome(receipt: PayPalOperationProofReceipt): boolean {
  const matches = receipt.readback_matches;
  return receipt.receipt_integrity_verified && receipt.finished && receipt.state === "verified" &&
    receipt.provider_api_requests === 2 && receipt.provider_state_change_attempted &&
    receipt.create_http_status === 201 && receipt.read_http_status === 200 && Boolean(matches) &&
    Object.keys(matches ?? {}).length === exactReadbackKeys.length &&
    exactReadbackKeys.every((key) => matches?.[key] === true) &&
    receipt.normal_dispatch_enabled === false && receipt.merchant_role_qualified === false;
}

export function blocksAnotherPayPalOperationProof(receipt: PayPalOperationProofReceipt): boolean {
  return !receipt.receipt_integrity_verified || !receipt.finished || receipt.state !== "not_started" ||
    receipt.provider_api_requests > 0 || receipt.provider_state_change_attempted;
}

export function unresolvedPayPalOperationProofRun(
  runs: readonly PayPalOperationProofReceipt[],
): PayPalOperationProofReceipt | null {
  return runs.find((receipt) => blocksAnotherPayPalOperationProof(receipt) &&
    !isDefinitivePayPalOperationProofOutcome(receipt)) ?? null;
}

export function canClearUncertainPayPalOperationProofRun(
  currentRunID: string,
  reopened: PayPalOperationProofReceipt,
): boolean {
  return currentRunID !== "" && currentRunID === reopened.run_id && isDefinitivePayPalOperationProofOutcome(reopened);
}

function statusLabel(receipt: PayPalOperationProofReceipt): string {
  if (isDefinitivePayPalOperationProofOutcome(receipt)) {
    return "DRAFT created and same-ID GET verified";
  }
  if (receipt.state === "unknown") return "UNKNOWN — read receipt; never retry";
  if (receipt.state === "review_required") return "Review required — no retry";
  if (receipt.state === "not_started") return "No provider attempt recorded";
  return `${receipt.state.replaceAll("_", " ")} — inspect receipt; never retry`;
}

export default function PayPalOperationProofPanel() {
  const [businessEmail, setBusinessEmail] = useState("");
  const [personalEmail, setPersonalEmail] = useState("");
  const [syntheticAccountsConfirmed, setSyntheticAccountsConfirmed] = useState(false);
  const [plan, setPlan] = useState<PayPalOperationProofPlan | null>(null);
  const [planError, setPlanError] = useState("");
  const [planBusy, setPlanBusy] = useState(false);
  const [exactConsent, setExactConsent] = useState(false);
  const [ownerOptions, setOwnerOptions] = useState<PayPalOperationProofOwnerOptions | null>(null);
  const [ownerError, setOwnerError] = useState("");
  const [ownerBusy, setOwnerBusy] = useState(false);
  const [receipt, setReceipt] = useState<PayPalOperationProofReceipt | null>(null);
  const [receiptError, setReceiptError] = useState("");
  const [receiptBusyRunID, setReceiptBusyRunID] = useState("");
  const [uncertainRunID, setUncertainRunID] = useState("");
  const [runs, setRuns] = useState<PayPalOperationProofReceipt[]>([]);
  const [runsLoaded, setRunsLoaded] = useState(false);
  const [runsError, setRunsError] = useState("");
  const [runsBusy, setRunsBusy] = useState(false);
  const [notice, setNotice] = useState("");

  async function refreshRuns() {
    setRunsBusy(true);
    setRunsError("");
    try {
      const result = safeRunList(await requestJSON<unknown>(runsPath));
      setRuns(result.runs);
      setRunsLoaded(true);
      const unresolved = unresolvedPayPalOperationProofRun(result.runs);
      if (unresolved) setUncertainRunID(unresolved.run_id);
      return result.runs;
    } catch (cause) {
      setRunsError(cause instanceof Error ? cause.message : "The saved operation-proof receipts could not be read.");
      setRunsLoaded(true);
      return null;
    } finally {
      setRunsBusy(false);
    }
  }

  useEffect(() => {
    void refreshRuns();
    // This initial read is limited to the local redacted receipt list.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const validBusinessEmail = businessEmailPattern.test(businessEmail.trim());
  const validPersonalEmail = personalEmailPattern.test(personalEmail.trim());
  const historyBlocker = runs.find(blocksAnotherPayPalOperationProof) ?? null;
  const planBlocked = !runsLoaded || Boolean(runsError) || Boolean(historyBlocker) || Boolean(uncertainRunID);

  async function preparePlan() {
    if (planBusy || !syntheticAccountsConfirmed || !validBusinessEmail || !validPersonalEmail || planBlocked) return;
    setPlanBusy(true);
    setPlanError("");
    setOwnerError("");
    setReceiptError("");
    setReceipt(null);
    setOwnerOptions(null);
    setExactConsent(false);
    setNotice("");
    try {
      const created = await requestJSON<unknown>(planPath, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          confirm_synthetic_accounts: true,
          draft: {
            invoicer_email: businessEmail.trim().toLowerCase(),
            recipient_email: personalEmail.trim().toLowerCase(),
          },
        }),
      });
      const nextPlan = validatePayPalOperationProofPlan(created, businessEmail, personalEmail);
      setPlan(nextPlan);
      setNotice("The exact USD 1.00 plan is ready for review. No PayPal request has been made.");
    } catch (cause) {
      setPlanError(cause instanceof Error ? cause.message : "BHG could not prepare the exact one-draft plan.");
    } finally {
      setPlanBusy(false);
    }
  }

  async function prepareOwnerChallenge() {
    if (!plan || !exactConsent || ownerBusy || uncertainRunID) return;
    setOwnerBusy(true);
    setOwnerError("");
    setReceiptError("");
    setNotice("");
    try {
      const created = await requestJSON<unknown>(`${runsPath}/${encodeURIComponent(plan.run_id)}/owner/options`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ confirm_exact_action: true, consent_phrase: plan.consent_phrase }),
      });
      setOwnerOptions(validateOwnerOptions(created, plan));
      setNotice("The exact owner challenge is ready. No provider request has been made.");
    } catch (cause) {
      setOwnerOptions(null);
      setOwnerError(cause instanceof Error ? cause.message : "BHG could not prepare the exact owner challenge.");
    } finally {
      setOwnerBusy(false);
    }
  }

  async function reopenReceipt(runID: string, expectedPlan?: PayPalOperationProofPlan) {
    setReceiptBusyRunID(runID);
    setReceiptError("");
    try {
      const result = await requestJSON<unknown>(`${runsPath}/${encodeURIComponent(runID)}`);
      const saved = validatePayPalOperationProofReceipt(result, runID, expectedPlan);
      if (!saved.receipt_integrity_verified) {
        throw new Error("The saved receipt failed integrity verification. Do not repeat the provider action.");
      }
      setReceipt(saved);
      if (canClearUncertainPayPalOperationProofRun(uncertainRunID, saved)) setUncertainRunID("");
      else if (expectedPlan && blocksAnotherPayPalOperationProof(saved) && !isDefinitivePayPalOperationProofOutcome(saved)) setUncertainRunID(runID);
      setNotice("BHG reopened the retained redacted receipt for this exact operation. No provider action was repeated.");
      await refreshRuns();
    } catch (cause) {
      if (expectedPlan || uncertainRunID === runID) setUncertainRunID(runID);
      setReceiptError(`${cause instanceof Error ? cause.message : "BHG could not verify the saved receipt."} ${expectedPlan ? "The provider outcome may exist; do not create another draft. Reopen this run after restoring receipt access." : "Do not repeat the provider action."}`);
    } finally {
      setReceiptBusyRunID("");
    }
  }

  async function completeOwnerChallenge() {
    if (!plan || !ownerOptions || !exactConsent || ownerBusy || uncertainRunID ||
      Date.parse(ownerOptions.expires_at) <= Date.now()) return;
    setOwnerBusy(true);
    setOwnerError("");
    setReceiptError("");
    setReceipt(null);
    setNotice("");
    let completionPosted = false;
    try {
      if (!window.PublicKeyCredential || !navigator.credentials?.get) {
        throw new Error("Windows Hello or a security key is unavailable in this packaged browser. No provider request was made.");
      }
      // The installed app hands the exact challenge to the system browser;
      // only its resulting assertion is sent to the protected completion route.
      const credential = await getOwnerWebAuthnCredential(navigator.credentials, prepareRequestOptions(ownerOptions.options.publicKey));
      const assertion = serializeAssertion(credential);
      completionPosted = true;
      const result = await requestJSON<unknown>(`${runsPath}/${encodeURIComponent(plan.run_id)}/owner/complete`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          action_id: ownerOptions.action.action_id,
          ceremony_id: ownerOptions.ceremony_id,
          assertion,
        }),
      });
      const completed = validatePayPalOperationProofReceipt(result, plan.run_id, plan);
      if (completed.state === "not_started" || completed.state === "running") {
        throw new Error("BHG did not return a terminal operation outcome. Read the saved receipt; do not retry.");
      }
      setOwnerOptions(null);
      setPlan(null);
      setExactConsent(false);
      await reopenReceipt(plan.run_id, plan);
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "The exact operation could not be confirmed.";
      if (completionPosted) {
        setOwnerOptions(null);
        setUncertainRunID(plan.run_id);
        setOwnerError(`${message} The Create may have started. Do not retry; reopen this saved run to inspect its durable receipt.`);
        setNotice("");
        void refreshRuns();
      } else {
        setOwnerOptions(null);
        setOwnerError(`${message} No provider request was made; prepare a fresh owner challenge only after reviewing this plan again.`);
      }
    } finally {
      setOwnerBusy(false);
    }
  }

  function discardPlan() {
    if (ownerBusy || uncertainRunID) return;
    setPlan(null);
    setOwnerOptions(null);
    setExactConsent(false);
    setPlanError("");
    setOwnerError("");
    setNotice("This screen discarded the plan. It made no PayPal request; any server plan expires on its own.");
  }

  return (
    <section className="pp-proof" aria-labelledby="pp-proof-title">
      <header className="pp-proof__header">
        <div>
          <span className="wb-overline">SEPARATE OPERATION PROOF</span>
          <h2 id="pp-proof-title">One USD 1.00 Sandbox draft, with same-ID readback</h2>
        </div>
        <span className="pp-proof__badge">NORMAL DISPATCH OFF</span>
      </header>

      <p className="pp-proof__boundary">
        This is a separate, operation-scoped check. It may create at most one unsent USD 1.00 Sandbox DRAFT, which may remain in the test seller's account, then GETs that same PayPal invoice ID. It does not qualify a reusable merchant role, enable ordinary PayPal dispatch, approve the separate USD 360 draft, send an invoice, or record a payment.
      </p>
      <p className="pp-proof__boundary">Plan preparation and receipt review do not create a PayPal draft. The only provider action is behind a fresh exact owner verification after the consent below. If an outcome is uncertain, reopen the saved receipt; never retry the Create.</p>

      {!plan && (
        <div className="pp-proof__prepare">
          {!runsLoaded && <p className="wb-fineprint" role="status">Checking saved operation history. New plan creation stays locked until the protected receipt list can be read.</p>}
          {runsError && <p className="wb-alert error" role="alert">The saved operation history could not be verified. New plan creation remains locked: {runsError}</p>}
          {historyBlocker && historyBlocker.run_id !== uncertainRunID && (
            <div className="pp-proof__unknown" role="alert">
              <strong>{isDefinitivePayPalOperationProofOutcome(historyBlocker) ? "The one-draft allowance is already used." : "A previous operation is incomplete or needs review."}</strong>
              <p>Run <code>{historyBlocker.run_id}</code> · {statusLabel(historyBlocker)} · {historyBlocker.provider_api_requests} provider request(s). No second Create is available from this screen. Reopening is local receipt review only.</p>
              <button className="wb-button secondary" type="button" onClick={() => void reopenReceipt(historyBlocker.run_id)} disabled={receiptBusyRunID === historyBlocker.run_id}>
                {receiptBusyRunID === historyBlocker.run_id ? "Reading saved receipt…" : "Reopen blocking redacted receipt"}
              </button>
            </div>
          )}
          <div className="pp-proof__fields">
            <label className="wb-field" htmlFor="pp-proof-business-email">
              <span>Selected Sandbox Business seller email</span>
              <input id="pp-proof-business-email" type="email" autoComplete="off" spellCheck={false}
                value={businessEmail} disabled={planBusy || planBlocked}
                placeholder="sb-…@business.example.com"
                onChange={(event) => { setBusinessEmail(event.target.value); setSyntheticAccountsConfirmed(false); setPlanError(""); }} />
            </label>
            <label className="wb-field" htmlFor="pp-proof-personal-email">
              <span>Selected Sandbox Personal test recipient</span>
              <input id="pp-proof-personal-email" type="email" autoComplete="off" spellCheck={false}
                value={personalEmail} disabled={planBusy || planBlocked}
                placeholder="sb-…@personal.example.com"
                onChange={(event) => { setPersonalEmail(event.target.value); setSyntheticAccountsConfirmed(false); setPlanError(""); }} />
            </label>
          </div>
          <label className="wb-consent-check pp-proof__account-confirmation">
            <input type="checkbox" checked={syntheticAccountsConfirmed}
              disabled={!validBusinessEmail || !validPersonalEmail || planBusy || planBlocked}
              onChange={(event) => setSyntheticAccountsConfirmed(event.target.checked)} />
            <span>I confirm both addresses are synthetic PayPal Sandbox test accounts, not real customer accounts.</span>
          </label>
          <button className="wb-button secondary" type="button" onClick={() => void preparePlan()}
            disabled={!syntheticAccountsConfirmed || !validBusinessEmail || !validPersonalEmail || planBusy || planBlocked}>
            {planBusy ? "Checking protected prerequisites…" : "Generate exact USD 1.00 plan"}
          </button>
          <small className="wb-fineprint">A protected service must confirm the linked Business identity, app scope, invoice-read access, build, and receipt state. Missing or changed evidence leaves this action blocked.</small>
        </div>
      )}

      {planError && <p className="wb-alert error" role="alert">{planError}</p>}
      {ownerError && <p className="wb-alert error" role="alert">{ownerError}</p>}
      {receiptError && <p className="wb-alert error" role="alert">{receiptError}</p>}
      {notice && <p className="pp-proof__notice" role="status" aria-live="polite">{notice}</p>}

      {plan && (
        <div className="pp-proof__plan">
          <div className="pp-proof__plan-head">
            <div>
              <span className="wb-overline">EXACT GENERATED PLAN · NO PROVIDER REQUEST YET</span>
              <h3>USD 1.00 · one item · one test recipient</h3>
            </div>
            <button className="wb-button secondary" type="button" onClick={discardPlan} disabled={ownerBusy || Boolean(uncertainRunID)}>Discard plan</button>
          </div>
          <dl className="pp-proof__facts">
            <div><dt>Environment</dt><dd>PayPal Sandbox</dd></div>
            <div><dt>Invoice number</dt><dd><code>{plan.invoice_number}</code></dd></div>
            <div><dt>Line</dt><dd>{plan.payload.items[0].name} · quantity 1 × USD 1.00</dd></div>
            <div><dt>Seller</dt><dd>{plan.payload.invoicer.email_address}</dd></div>
            <div><dt>Recipient</dt><dd>{plan.payload.primary_recipients[0].billing_info.email_address}</dd></div>
            <div><dt>Payload SHA-256</dt><dd><code>{plan.payload_sha256}</code></dd></div>
            <div><dt>Account reference</dt><dd><code>{plan.account_reference}</code> · {plan.identity_account_type}</dd></div>
            <div><dt>Build</dt><dd><code>{plan.build.commit}</code></dd></div>
            <div><dt>Expires</dt><dd>{formatTime(plan.expires_at)}</dd></div>
          </dl>
          <details className="pp-proof__payload">
            <summary>Inspect exact generated PayPal payload</summary>
            <pre aria-label="Exact generated PayPal Sandbox USD 1.00 payload">{JSON.stringify(plan.payload, null, 2)}</pre>
          </details>
          <div className="pp-proof__readback" aria-label="Same-ID readback target">
            <strong>Readback target</strong>
            <code>GET /v2/invoicing/invoices/&#123;ID returned by this Create&#125;</code>
            <span>BHG binds the GET to the same returned invoice ID; the UI receipt exposes only a provider-ID fingerprint.</span>
          </div>

          <label className="wb-consent-check pp-proof__exact-consent">
            <input type="checkbox" checked={exactConsent} disabled={ownerBusy || Boolean(uncertainRunID)}
              onChange={(event) => { setExactConsent(event.target.checked); setOwnerOptions(null); setOwnerError(""); }} />
            <span>I consent to this exact operation: <strong>{plan.consent_phrase}</strong>. PayPal may retain this one unsent Sandbox draft. This does not approve or authorize any other invoice.</span>
          </label>
          {!ownerOptions ? (
            <button className="wb-button" type="button" onClick={() => void prepareOwnerChallenge()}
              disabled={!exactConsent || ownerBusy || Boolean(uncertainRunID) || Date.parse(plan.expires_at) <= Date.now()}>
              {ownerBusy ? "Preparing owner verification…" : "Prepare exact owner-verification prompt"}
            </button>
          ) : (
            <div className="pp-proof__owner-action">
              <div>
                <span className="wb-overline">FRESH OWNER VERIFICATION REQUIRED</span>
                <h4>Review and verify this exact one-draft action</h4>
              </div>
              <dl>
                <div><dt>Owner action</dt><dd><code>{ownerOptions.action.action_id}</code></dd></div>
                <div><dt>Payload binding</dt><dd><code>{ownerOptions.action.payload_sha256}</code></dd></div>
                <div><dt>Challenge expires</dt><dd>{formatTime(ownerOptions.expires_at)}</dd></div>
              </dl>
              <p>Windows Hello or your security key must verify this action. A successful assertion starts the single Create → same-ID GET sequence. If the reply is lost, BHG records UNKNOWN and requires receipt review; it does not replay the Create.</p>
              <button className="wb-button" type="button" onClick={() => void completeOwnerChallenge()}
                disabled={!exactConsent || ownerBusy || Boolean(uncertainRunID) || Date.parse(ownerOptions.expires_at) <= Date.now()}>
                {ownerBusy ? "Waiting for owner verification…" : "Verify with Windows Hello or security key"}
              </button>
            </div>
          )}
        </div>
      )}

      {uncertainRunID && (
        <div className="pp-proof__unknown" role="alert">
          <strong>Outcome not confirmed. Do not create another draft.</strong>
          <p>Reopen the saved receipt for run <code>{uncertainRunID}</code>. This is a local receipt read only; it will not contact PayPal or retry Create.</p>
          <button className="wb-button secondary" type="button" onClick={() => void reopenReceipt(uncertainRunID)} disabled={receiptBusyRunID === uncertainRunID}>
            {receiptBusyRunID === uncertainRunID ? "Reading saved receipt…" : "Read saved receipt for this run"}
          </button>
        </div>
      )}

      {receipt && <OperationProofReceiptView receipt={receipt} />}

      <section className="pp-proof__history" aria-labelledby="pp-proof-history-title">
        <div className="pp-proof__history-heading">
          <div>
            <span className="wb-overline">LOCAL REDACTED HISTORY</span>
            <h3 id="pp-proof-history-title">Saved operation-proof receipts</h3>
          </div>
          <button className="wb-button secondary" type="button" onClick={() => void refreshRuns()} disabled={runsBusy}>
            {runsBusy ? "Refreshing…" : "Refresh receipt list"}
          </button>
        </div>
        {runsError && <p className="wb-alert error" role="alert">{runsError}</p>}
        {!runsError && runs.length === 0 && <p className="wb-fineprint">No saved operation-proof receipts are available.</p>}
        {runs.length > 0 && <ul className="pp-proof__run-list">
          {runs.map((item) => (
            <li key={item.run_id}>
              <div>
                <strong>{item.invoice_number}</strong>
                <span>{statusLabel(item)}</span>
                <small>{formatTime(item.updated_at)} · {item.receipt_integrity_verified ? "receipt integrity verified" : "receipt integrity unverified"}</small>
              </div>
              <button className="wb-button secondary" type="button" onClick={() => void reopenReceipt(item.run_id)} disabled={receiptBusyRunID === item.run_id}>
                {receiptBusyRunID === item.run_id ? "Opening…" : "Reopen redacted receipt"}
              </button>
            </li>
          ))}
        </ul>}
      </section>
    </section>
  );
}

function OperationProofReceiptView({ receipt }: { receipt: PayPalOperationProofReceipt }) {
  return (
    <section className="pp-proof__receipt" aria-labelledby="pp-proof-receipt-title">
      <header>
        <div>
          <span className="wb-overline">RETAINED REDACTED RECEIPT</span>
          <h3 id="pp-proof-receipt-title">{statusLabel(receipt)}</h3>
        </div>
        <span className={`pp-proof__state ${receipt.state === "verified" ? "verified" : "review"}`}>{receipt.state.toUpperCase()}</span>
      </header>
      <dl className="pp-proof__facts">
        <div><dt>Run</dt><dd><code>{receipt.run_id}</code></dd></div>
        <div><dt>Operation</dt><dd><code>{receipt.operation_id}</code></dd></div>
        <div><dt>Invoice number</dt><dd><code>{receipt.invoice_number}</code></dd></div>
        <div><dt>Payload SHA-256</dt><dd><code>{receipt.payload_sha256}</code></dd></div>
        <div><dt>PayPal invoice ID</dt><dd>{receipt.provider_invoice_id_sha256 ? `Fingerprint ${receipt.provider_invoice_id_sha256}` : "Not returned or not retained"}</dd></div>
        <div><dt>Provider API requests</dt><dd>{receipt.provider_api_requests}</dd></div>
        <div><dt>Create HTTP status</dt><dd>{receipt.create_http_status ?? "Not recorded"}</dd></div>
        <div><dt>Same-ID GET status</dt><dd>{receipt.read_http_status ?? "Not recorded"}</dd></div>
        <div><dt>Provider state-change attempt</dt><dd>{receipt.provider_state_change_attempted ? "One exact draft Create was attempted" : "No provider state change attempted"}</dd></div>
        <div><dt>Readback comparison</dt><dd>{receipt.readback_matches ? Object.entries(receipt.readback_matches).map(([key, matched]) => `${key.replaceAll("_", " ")}: ${matched ? "match" : "mismatch"}`).join(" · ") : "No complete readback comparison"}</dd></div>
        <div><dt>Merchant role</dt><dd>{receipt.merchant_role_qualified ? "qualified" : "not qualified by this operation"}</dd></div>
        <div><dt>Normal dispatch</dt><dd>{receipt.normal_dispatch_enabled ? "enabled" : "OFF"}</dd></div>
        <div><dt>Receipt reference</dt><dd><code>{receipt.receipt_reference}</code></dd></div>
        <div><dt>Receipt integrity</dt><dd>{receipt.receipt_integrity_verified ? "verified" : "not verified"}</dd></div>
        <div><dt>Updated</dt><dd>{formatTime(receipt.updated_at)}</dd></div>
      </dl>
      {receipt.stop_reason && <p className="wb-alert warning" role="status">{receipt.stop_reason.replaceAll("_", " ")}. Do not retry this run.</p>}
      <p className="pp-proof__boundary">This receipt proves only the recorded result for this operation and build. It is not reusable merchant authority, not approval for the USD 360 invoice, and not permission to send or record payment.</p>
    </section>
  );
}
