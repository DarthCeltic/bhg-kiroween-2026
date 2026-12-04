import { useRef, useState } from "react";
import { assessPayPalSandboxIdentitySnapshot } from "./PayPalSandboxIdentityStatusPanel";
import { requestWatchApprovalReadiness } from "./WatchStaleApprovalImpactPanel";

const operationIDPattern = /^op_[a-f0-9]{32}$/;
const digestPattern = /^[a-f0-9]{64}$/;
const unavailable = "The exact saved operation and linked Sandbox account could not be verified. Result details remain hidden.";
const missingMerchantReference = "A provider-authoritative merchant account reference is missing for this saved operation. Matching local account references or query and receipt digests cannot establish that binding. Result details remain hidden.";

export type VerifiedResultAccountBindingRequest = {
  operationID: string;
  expectedPayloadSHA256: string;
  expectedReceiptID: string;
  expectedReceiptSHA256: string;
};

type ReadOptions = { fetcher?: typeof fetch; now?: number; isCurrent?: () => boolean };

function exactSavedIdentity(request: VerifiedResultAccountBindingRequest): boolean {
  return typeof request.operationID === "string" && operationIDPattern.test(request.operationID) &&
    typeof request.expectedPayloadSHA256 === "string" && digestPattern.test(request.expectedPayloadSHA256) &&
    typeof request.expectedReceiptID === "string" && request.expectedReceiptID.length > 0 &&
    request.expectedReceiptID.length <= 256 && typeof request.expectedReceiptSHA256 === "string" &&
    digestPattern.test(request.expectedReceiptSHA256);
}

// Both reads are owner-gated local metadata reads. The result account remains
// bound to the persisted operation even when the Workbench has just remounted.
export async function readVerifiedResultAccountBinding(
  request: VerifiedResultAccountBindingRequest,
  options: ReadOptions = {},
): Promise<never> {
  if (!exactSavedIdentity(request)) throw new Error(unavailable);
  let readiness;
  try {
    readiness = await requestWatchApprovalReadiness(request.operationID, options);
  } catch {
    throw new Error(unavailable);
  }
  if (readiness.status !== "consumed" || readiness.current || !readiness.owner_proof_verified ||
    readiness.freshness !== "fresh") throw new Error(unavailable);
  if (options.isCurrent?.() === false) throw new Error(unavailable);

  let response: Response;
  try {
    response = await (options.fetcher ?? fetch)("/api/v1/execution/paypal/sandbox-account-identity", {
      method: "GET", credentials: "same-origin", cache: "no-store",
    });
  } catch {
    throw new Error(unavailable);
  }
  if (!response.ok) throw new Error(unavailable);
  let snapshot: unknown;
  try {
    snapshot = await response.json();
  } catch {
    throw new Error(unavailable);
  }
  const identity = assessPayPalSandboxIdentitySnapshot(snapshot, new Date(options.now ?? Date.now()));
  if (identity.kind !== "ready") throw new Error(unavailable);
  if (identity.status.account_reference !== readiness.account_reference) {
    throw new Error("The linked Sandbox account differs from this saved operation. Result details remain hidden.");
  }
  // Required service contract: the owner-gated merchant-authority readback must project a
  // verified_merchant_account_reference from a PayPal-origin receipt, bound to this exact
  // local account and operation, with current expiry/revocation state. Neither current GET
  // returns that reference; a local account alias and an evidence digest are insufficient.
  throw new Error(missingMerchantReference);
}

type BindingState = {
  key: string;
  status: "idle" | "loading" | "error";
  error: string;
};

export default function VerifiedResultAccountBindingPanel({
  operationID, expectedPayloadSHA256, expectedReceiptID, expectedReceiptSHA256,
  sensitiveAuthorizationAvailable, receiptChainVerified, fetcher,
}: VerifiedResultAccountBindingRequest & {
  sensitiveAuthorizationAvailable: boolean;
  receiptChainVerified: boolean;
  fetcher?: typeof fetch;
}) {
  const request = { operationID, expectedPayloadSHA256, expectedReceiptID, expectedReceiptSHA256 };
  const available = sensitiveAuthorizationAvailable && receiptChainVerified && exactSavedIdentity(request);
  const identityKey = JSON.stringify([operationID, expectedPayloadSHA256, expectedReceiptID, expectedReceiptSHA256]);
  const previousIdentityKey = useRef(identityKey);
  const identityEpoch = useRef(0);
  if (previousIdentityKey.current !== identityKey) {
    previousIdentityKey.current = identityKey;
    identityEpoch.current += 1;
  }
  const previousAvailability = useRef(available);
  const availabilityEpoch = useRef(0);
  if (previousAvailability.current !== available) {
    previousAvailability.current = available;
    availabilityEpoch.current += 1;
  }
  const key = JSON.stringify([identityKey, identityEpoch.current, availabilityEpoch.current]);
  const [state, setState] = useState<BindingState>({ key, status: "idle", error: "" });
  const generation = useRef(0);
  const currentKey = useRef(key);
  const previousKey = useRef(key);
  const verificationInFlight = useRef(false);
  const actionGeneration = useRef(0);
  if (previousKey.current !== key) {
    previousKey.current = key;
    generation.current += 1;
    actionGeneration.current += 1;
    verificationInFlight.current = false;
  }
  currentKey.current = key;
  const actionToken = actionGeneration.current;
  const visible = state.key === key ? state : { key, status: "idle", error: "" };

  async function verify() {
    if (!available || visible.status === "loading" || verificationInFlight.current ||
      actionToken !== actionGeneration.current) return;
    verificationInFlight.current = true;
    actionGeneration.current += 1;
    const requestGeneration = ++generation.current;
    setState({ key, status: "loading", error: "" });
    try {
      await readVerifiedResultAccountBinding(request, { fetcher,
        isCurrent: () => generation.current === requestGeneration && currentKey.current === key });
      if (generation.current === requestGeneration && currentKey.current === key) {
        setState({ key, status: "error", error: missingMerchantReference });
      }
    } catch (cause) {
      if (generation.current === requestGeneration && currentKey.current === key) {
        setState({ key, status: "error",
          error: cause instanceof Error ? cause.message : unavailable });
      }
    } finally {
      if (generation.current === requestGeneration && currentKey.current === key) {
        verificationInFlight.current = false;
      }
    }
  }

  return <section className="wb-reconcile-panel wb-draft-review-panel" aria-label="Saved result account binding">
    <p>Before revealing this historical result, verify that its exact saved operation account still matches the current linked Sandbox business account. This check reads local metadata only and cannot create or send an invoice.</p>
    <p role="status">The service has no provider-authoritative merchant account reference for this saved operation. Local account and digest matches cannot unlock result details.</p>
    <button className="wb-button secondary" type="button" disabled={!available || visible.status === "loading"} onClick={() => void verify()}>
      {visible.status === "loading" ? "Verifying saved Sandbox account…" : "Verify saved Sandbox account"}
    </button>
    {!available && <p role="status">The owner-review boundary, local receipt chain, or exact saved identity is unavailable. Result details remain hidden.</p>}
    {visible.error && <p className="wb-alert error" role="alert">{visible.error}</p>}
  </section>;
}
