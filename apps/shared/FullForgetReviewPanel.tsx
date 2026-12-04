import { useState } from "react";
import { getOwnerWebAuthnCredential, isSerializedOwnerWebAuthnCredential, type SerializedOwnerWebAuthnCredential } from "./ownerWebAuthn";

export type FullForgetCandidate = {
  id: string;
  title: string;
  version: number;
};

type FullForgetStatus = {
  available: boolean;
  storage_qualified: boolean;
  owner_approval_qualified: boolean;
  synthetic_only: boolean;
  blockers: string[];
};

type FullForgetReview = {
  operation_id: string;
  store_id: string;
  store_revision: number;
  item_id: string;
  item_version: number;
  item_sha256: string;
  inventory_sha256: string;
  backup_count: number;
  retained_generation_count: number;
  retained_generation_target_count: number;
  action_sha256: string;
  scope: string;
};

type WebAuthnRequestOptionsJSON = Omit<PublicKeyCredentialRequestOptions, "challenge" | "allowCredentials"> & {
  challenge: string;
  allowCredentials?: Array<Omit<PublicKeyCredentialDescriptor, "id"> & { id: string }>;
};

type FullForgetOwnerAction = {
  action_id: string;
  operation: string;
  account_identity: string;
  payload_sha256: string;
  evidence_sha256: string;
  policy_id: string;
  policy_version: number;
};

type PreparedFullForgetOwnerAction = {
  ceremony_id: string;
  action: FullForgetOwnerAction;
  action_sha256: string;
  options: { publicKey: WebAuthnRequestOptionsJSON };
  payload: Record<string, unknown>;
  evidence: Record<string, unknown>;
  expires_at: string;
};

type FullForgetReceipt = {
  version: number;
  operation_id: string;
  scope: string;
  store_id: string;
  store_revision_before: number;
  store_revision_after: number;
  item_id: string;
  item_sha256: string;
  inventory_sha256_before: string;
  inventory_sha256_after: string;
  backup_copies_reviewed: number;
  backup_copies_rewritten: number;
  retained_generations_reviewed: number;
  retained_generations_rewritten: number;
  active_item_absent: boolean;
  target_absent_from_every_backup: boolean;
  target_absent_from_every_retained_generation: boolean;
  inventory_complete: boolean;
  external_copies_affected: boolean;
  secure_erasure: boolean;
  rollback_protection: boolean;
  independent_freshness_qualified: boolean;
  completed_at: string;
  receipt_sha256: string;
};

type FullForgetOperationStatus = {
  state: "prepared" | "active-removed" | "backups-rewriting" | "verified" | "journal-recovery-pending" | "complete";
  review: FullForgetReview;
  receipt?: FullForgetReceipt;
};

const fullForgetScope = "one-active-continuity-item-and-all-bhg-managed-backup-and-retained-generation-copies";
const fullForgetOperationStorageKey = "bhg.full-forget.operation-id.v1";

function readSavedFullForgetOperationID(): string {
  try {
    if (typeof window === "undefined") return "";
    const value = window.sessionStorage.getItem(fullForgetOperationStorageKey);
    return typeof value === "string" && /^[0-9a-f]{32}$/u.test(value) ? value : "";
  } catch {
    return "";
  }
}

function saveFullForgetOperationID(value: string): boolean {
  if (!/^[0-9a-f]{32}$/u.test(value)) return false;
  try {
    if (typeof window === "undefined") return false;
    window.sessionStorage.setItem(fullForgetOperationStorageKey, value);
    return window.sessionStorage.getItem(fullForgetOperationStorageKey) === value;
  } catch {
    return false;
  }
}

function clearSavedFullForgetOperationID(): void {
  try {
    if (typeof window !== "undefined") window.sessionStorage.removeItem(fullForgetOperationStorageKey);
  } catch { /* A stale local pointer must not turn into a different operation lookup. */ }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function hasOnlyKeys(value: Record<string, unknown>, keys: string[]) {
  return Object.keys(value).every((key) => keys.includes(key));
}

function isStringArray(value: unknown): value is string[] {
  return Array.isArray(value) && value.every((entry) => typeof entry === "string" && entry.trim().length > 0);
}

function isSHA256(value: unknown): value is string {
  return typeof value === "string" && /^[0-9a-f]{64}$/u.test(value);
}

function isStatus(value: unknown): value is FullForgetStatus {
  return isRecord(value) && hasOnlyKeys(value, ["available", "storage_qualified", "owner_approval_qualified", "synthetic_only", "blockers"]) &&
    typeof value.available === "boolean" && typeof value.storage_qualified === "boolean" &&
    typeof value.owner_approval_qualified === "boolean" && typeof value.synthetic_only === "boolean" && isStringArray(value.blockers) &&
    (!value.available || (value.storage_qualified && value.owner_approval_qualified && value.blockers.length === 0));
}

function isReview(value: unknown, candidate?: FullForgetCandidate): value is FullForgetReview {
  return isRecord(value) && hasOnlyKeys(value, ["operation_id", "store_id", "store_revision", "item_id", "item_version", "item_sha256", "inventory_sha256", "backup_count", "retained_generation_count", "retained_generation_target_count", "action_sha256", "scope"]) &&
    typeof value.operation_id === "string" && /^[0-9a-f]{32}$/u.test(value.operation_id) &&
    typeof value.store_id === "string" && value.store_id.trim().length > 0 &&
    Number.isSafeInteger(value.store_revision) && Number(value.store_revision) > 0 &&
    (!candidate || (value.item_id === candidate.id && value.item_version === candidate.version)) &&
    typeof value.item_sha256 === "string" && /^[0-9a-f]{64}$/u.test(value.item_sha256) &&
    typeof value.inventory_sha256 === "string" && /^[0-9a-f]{64}$/u.test(value.inventory_sha256) &&
    Number.isSafeInteger(value.backup_count) && Number(value.backup_count) >= 0 &&
    Number.isSafeInteger(value.retained_generation_count) && Number(value.retained_generation_count) >= 0 &&
    Number.isSafeInteger(value.retained_generation_target_count) && Number(value.retained_generation_target_count) >= 0 &&
    Number(value.retained_generation_target_count) <= Number(value.retained_generation_count) &&
    typeof value.action_sha256 === "string" && /^[0-9a-f]{64}$/u.test(value.action_sha256) && value.scope === fullForgetScope;
}

function isRequestOptions(value: unknown): value is WebAuthnRequestOptionsJSON {
  if (!isRecord(value) || value.userVerification !== "required" || typeof value.challenge !== "string" ||
      !/^[A-Za-z0-9_-]{20,}$/u.test(value.challenge)) return false;
  return value.allowCredentials === undefined || Array.isArray(value.allowCredentials) && value.allowCredentials.every((entry) =>
    isRecord(entry) && typeof entry.id === "string" && /^[A-Za-z0-9_-]{20,}$/u.test(entry.id));
}

function isPreparedOwnerAction(value: unknown, review: FullForgetReview): value is PreparedFullForgetOwnerAction {
  if (!isRecord(value) || !hasOnlyKeys(value, ["ceremony_id", "action", "action_sha256", "options", "payload", "evidence", "expires_at"]) ||
      typeof value.ceremony_id !== "string" || value.ceremony_id.length < 16 || value.ceremony_id.length > 128 ||
      !isSHA256(value.action_sha256) || typeof value.expires_at !== "string" || !Number.isFinite(Date.parse(value.expires_at)) ||
      Date.parse(value.expires_at) <= Date.now() || !isRecord(value.options) || !hasOnlyKeys(value.options, ["publicKey"]) ||
      !isRequestOptions(value.options.publicKey) || !isRecord(value.action) || !hasOnlyKeys(value.action, [
        "action_id", "operation", "account_identity", "payload_sha256", "evidence_sha256", "policy_id", "policy_version",
      ]) || !isRecord(value.payload) || !isRecord(value.evidence)) return false;
  const action = value.action;
  const payload = value.payload;
  const evidence = value.evidence;
  if (!hasOnlyKeys(payload, ["operation_id", "store_id", "store_revision", "item_id", "item_version", "item_sha256", "inventory_sha256",
        "backup_count", "retained_generation_count", "retained_generation_target_count", "action_sha256", "scope"]) ||
      !hasOnlyKeys(evidence, ["inventory_sha256", "backup_count", "retained_generation_count", "scope"]) ||
      action.action_id !== "bhg.storage.full-forget.v1" || action.operation !== "storage.full_forget_exact_scope" ||
      action.account_identity !== `bhg-protected-vault:${review.store_id}` || action.payload_sha256 !== review.action_sha256 ||
      action.evidence_sha256 !== review.inventory_sha256 || action.policy_id !== "bhg.storage.full-forget.exact-scope.v1" ||
      action.policy_version !== 1) return false;
  return payload.operation_id === review.operation_id && payload.store_id === review.store_id &&
    payload.store_revision === review.store_revision && payload.item_id === review.item_id &&
    payload.item_version === review.item_version && payload.item_sha256 === review.item_sha256 &&
    payload.inventory_sha256 === review.inventory_sha256 && payload.backup_count === review.backup_count &&
    payload.retained_generation_count === review.retained_generation_count &&
    payload.retained_generation_target_count === review.retained_generation_target_count &&
    payload.action_sha256 === review.action_sha256 && payload.scope === fullForgetScope &&
    evidence.inventory_sha256 === review.inventory_sha256 && evidence.backup_count === review.backup_count &&
    evidence.retained_generation_count === review.retained_generation_count && evidence.scope === fullForgetScope;
}

function isReceipt(value: unknown, review: FullForgetReview): value is FullForgetReceipt {
  return isRecord(value) && hasOnlyKeys(value, [
    "version", "operation_id", "scope", "store_id", "store_revision_before", "store_revision_after", "item_id", "item_sha256",
    "inventory_sha256_before", "inventory_sha256_after", "backup_copies_reviewed", "backup_copies_rewritten",
    "retained_generations_reviewed", "retained_generations_rewritten", "active_item_absent", "target_absent_from_every_backup",
    "target_absent_from_every_retained_generation", "inventory_complete", "external_copies_affected", "secure_erasure",
    "rollback_protection", "independent_freshness_qualified", "completed_at", "receipt_sha256",
  ]) && value.version === 3 && value.operation_id === review.operation_id && value.scope === review.scope && value.store_id === review.store_id &&
    value.store_revision_before === review.store_revision && Number.isSafeInteger(value.store_revision_after) && Number(value.store_revision_after) > review.store_revision &&
    value.item_id === review.item_id && value.item_sha256 === review.item_sha256 && value.inventory_sha256_before === review.inventory_sha256 &&
    isSHA256(value.inventory_sha256_after) && value.backup_copies_reviewed === review.backup_count &&
    Number.isSafeInteger(value.backup_copies_rewritten) && Number(value.backup_copies_rewritten) >= 0 &&
    Number(value.backup_copies_rewritten) <= review.backup_count && value.retained_generations_reviewed === review.retained_generation_count &&
    value.retained_generations_rewritten === review.retained_generation_target_count && value.active_item_absent === true &&
    value.target_absent_from_every_backup === true && value.target_absent_from_every_retained_generation === true && value.inventory_complete === true &&
    value.external_copies_affected === false && value.secure_erasure === false && value.rollback_protection === false &&
    value.independent_freshness_qualified === false && typeof value.completed_at === "string" && Number.isFinite(Date.parse(value.completed_at)) &&
    isSHA256(value.receipt_sha256);
}

function decodeBase64URL(value: string): ArrayBuffer {
  if (!/^[A-Za-z0-9_-]+$/u.test(value)) throw new Error("BHG returned an invalid Windows security challenge.");
  const standard = value.replaceAll("-", "+").replaceAll("_", "/");
  const binary = window.atob(standard.padEnd(Math.ceil(standard.length / 4) * 4, "="));
  return Uint8Array.from(binary, (character) => character.charCodeAt(0)).buffer;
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

function isReceiptResponse(value: unknown, review: FullForgetReview): value is { receipt: FullForgetReceipt } {
  return isRecord(value) && hasOnlyKeys(value, ["receipt"]) && isReceipt(value.receipt, review);
}

function isOperationStatus(value: unknown): value is FullForgetOperationStatus {
  if (!isRecord(value) || !hasOnlyKeys(value, ["state", "review", "receipt"]) || !isReview(value.review)) return false;
  if (!["prepared", "active-removed", "backups-rewriting", "verified", "journal-recovery-pending", "complete"].includes(String(value.state))) return false;
  if (value.state === "complete") return isReceipt(value.receipt, value.review);
  return value.receipt === undefined;
}

async function responseError(response: Response, fallback: string) {
  try {
    const body = await response.json() as { error?: unknown };
    return typeof body.error === "string" && body.error.trim() ? body.error : fallback;
  } catch {
    return fallback;
  }
}

export function FullForgetReviewPanel({ candidates, onCompleted }: { candidates: FullForgetCandidate[]; onCompleted?: () => void | Promise<void> }) {
  const [status, setStatus] = useState<FullForgetStatus | null>(null);
  const [selectedID, setSelectedID] = useState(candidates[0]?.id ?? "");
  const [review, setReview] = useState<FullForgetReview | null>(null);
  const [knownOperationID, setKnownOperationID] = useState("");
  const [prepared, setPrepared] = useState<PreparedFullForgetOwnerAction | null>(null);
  const [receipt, setReceipt] = useState<FullForgetReceipt | null>(null);
  const [completedItemKey, setCompletedItemKey] = useState("");
  const [confirmExactScope, setConfirmExactScope] = useState(false);
  const [outcomeUnknown, setOutcomeUnknown] = useState(false);
  const [recoveryStatus, setRecoveryStatus] = useState<FullForgetOperationStatus | null>(null);
  const [reconciliationMode, setReconciliationMode] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const effectiveSelectedID = candidates.some((candidate) => candidate.id === selectedID) ? selectedID : candidates[0]?.id ?? "";
  const selected = candidates.find((candidate) => candidate.id === effectiveSelectedID) ?? null;
  const visibleReview = review && selected && review.item_id === selected.id && review.item_version === selected.version ? review : null;
  const activeOwnerReview = reconciliationMode ? recoveryStatus?.review ?? null : visibleReview;
  const hasPendingRecovery = !!recoveryStatus && recoveryStatus.state !== "complete";

  function resetOwnerStep() {
    setPrepared(null);
    setConfirmExactScope(false);
    setOutcomeUnknown(false);
  }

  async function loadStatus() {
    const savedOperationID = readSavedFullForgetOperationID();
    if (savedOperationID) {
      setKnownOperationID(savedOperationID);
      setOutcomeUnknown(true);
      setStatus(null);
      setError(`This tab has saved full-removal operation ${savedOperationID}. Read that exact operation status before starting another review.`);
      return;
    }
    setBusy(true);
    setError("");
    setReview(null);
    resetOwnerStep();
    setRecoveryStatus(null);
    setReconciliationMode(false);
    setReceipt(null);
    try {
      const response = await fetch("/api/v1/storage/full-forget/status", {
        headers: { Accept: "application/json" }, credentials: "same-origin", cache: "no-store", redirect: "error",
      });
      if (!response.ok) throw new Error(await responseError(response, `The full-removal service returned ${response.status}.`));
      const value: unknown = await response.json();
      if (!isStatus(value)) throw new Error("The full-removal service returned invalid qualification status.");
      setStatus(value);
    } catch (cause) {
      setStatus(null);
      setError(cause instanceof Error ? cause.message : "Full-removal qualification could not be checked.");
    } finally {
      setBusy(false);
    }
  }

  async function reviewSelected() {
    if (!selected || !status?.available || busy || prepared || completedItemKey === `${selected.id}:${selected.version}`) return;
    setBusy(true);
    setError("");
    setReview(null);
    resetOwnerStep();
    setRecoveryStatus(null);
    setReconciliationMode(false);
    setReceipt(null);
    try {
      const response = await fetch("/api/v1/storage/full-forget/review", {
        method: "POST", credentials: "same-origin", cache: "no-store", redirect: "error",
        headers: { Accept: "application/json", "Content-Type": "application/json" },
        body: JSON.stringify({ item_id: selected.id, expected_version: selected.version, confirm_exact_scope: true }),
      });
      if (!response.ok) throw new Error(await responseError(response, `The full-removal review returned ${response.status}.`));
      const value: unknown = await response.json();
      if (!isRecord(value) || !hasOnlyKeys(value, ["review"]) || !isReview(value.review, selected)) {
        throw new Error("The service did not return a matching exact-item full-removal review.");
      }
      setReview(value.review);
      setKnownOperationID(value.review.operation_id);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The exact full-removal scope could not be reviewed.");
    } finally {
      setBusy(false);
    }
  }

  async function prepareOwnerApproval() {
    if (!visibleReview || !confirmExactScope || busy || prepared) return;
    setBusy(true);
    setError("");
    try {
      const response = await fetch("/api/v1/storage/full-forget/options", {
        method: "POST", credentials: "same-origin", cache: "no-store", redirect: "error",
        headers: { Accept: "application/json", "Content-Type": "application/json" },
        body: JSON.stringify({ operation_id: visibleReview.operation_id, confirm_exact_scope: true }),
      });
      if (!response.ok) throw new Error(await responseError(response, `The owner verification request returned ${response.status}.`));
      const value: unknown = await response.json();
      if (!isPreparedOwnerAction(value, visibleReview)) throw new Error("The service did not return a fresh owner challenge bound to this exact item and complete managed-copy inventory.");
      setPrepared(value);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "A fresh owner verification challenge could not be prepared.");
    } finally {
      setBusy(false);
    }
  }

  async function checkSavedOperation() {
    if (busy) return;
    const savedOperationID = readSavedFullForgetOperationID();
    const exactOperationID = knownOperationID || savedOperationID;
    const exactOperationWasPersisted = !!savedOperationID;
    if (exactOperationID) {
      setKnownOperationID(exactOperationID);
      setOutcomeUnknown(true);
    }
    setBusy(true);
    setError("");
    setPrepared(null);
    setConfirmExactScope(false);
    try {
      const exactQuery = exactOperationID ? `?operation_id=${encodeURIComponent(exactOperationID)}` : "";
      const response = await fetch(`/api/v1/storage/full-forget/operation${exactQuery}`, {
        headers: { Accept: "application/json" }, credentials: "same-origin", cache: "no-store", redirect: "error",
      });
      if (response.status === 404) {
        setRecoveryStatus(null);
        setReconciliationMode(false);
        setStatus(null);
        if (exactQuery) {
          if (exactOperationID && (outcomeUnknown || exactOperationWasPersisted || recoveryStatus && recoveryStatus.state !== "complete")) {
            setOutcomeUnknown(true);
            setError(`The journal no longer retains exact operation ${exactOperationID}. BHG did not substitute a newer operation; the original result remains unknown, so this panel stays locked.`);
            return;
          }
          if (receipt?.operation_id === exactOperationID) {
            setError(`The journal no longer retains exact operation ${exactOperationID}. BHG did not substitute a newer operation; the already verified receipt remains displayed.`);
            return;
          }
          clearSavedFullForgetOperationID();
          setKnownOperationID("");
          setReview(null);
          setOutcomeUnknown(false);
          setError(`The read-only review ${exactOperationID} is no longer in the journal. No owner-approved removal request was sent from this tab; BHG did not substitute a newer operation. Refresh the current inventory before starting another review.`);
          return;
        }
        setKnownOperationID("");
        setOutcomeUnknown(false);
        setReceipt(null);
        setError("No journaled full-removal operation is available for this owner. Refresh the current inventory before starting a new review.");
        return;
      }
      if (!response.ok) throw new Error(await responseError(response, `The saved-operation check returned ${response.status}.`));
      const value: unknown = await response.json();
      if (!isOperationStatus(value)) throw new Error("The service returned an invalid saved full-removal operation status.");
      setKnownOperationID(value.review.operation_id);
      saveFullForgetOperationID(value.review.operation_id);
      setOutcomeUnknown(false);
      setStatus(null);
      setReview(null);
      resetOwnerStep();
      if (value.state === "complete" && value.receipt) {
        setRecoveryStatus(value);
        setReconciliationMode(false);
        setReceipt(value.receipt);
        setCompletedItemKey(`${value.review.item_id}:${value.review.item_version}`);
        await Promise.resolve(onCompleted?.()).catch(() => undefined);
      } else {
        setRecoveryStatus(value);
        setReconciliationMode(true);
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The saved full-removal operation could not be checked.");
    } finally {
      setBusy(false);
    }
  }

  async function prepareReconciliation() {
    if (!recoveryStatus || recoveryStatus.receipt || !confirmExactScope || busy || prepared) return;
    setBusy(true);
    setError("");
    try {
      const response = await fetch("/api/v1/storage/full-forget/reconcile/options", {
        method: "POST", credentials: "same-origin", cache: "no-store", redirect: "error",
        headers: { Accept: "application/json", "Content-Type": "application/json" },
        body: JSON.stringify({ operation_id: recoveryStatus.review.operation_id, confirm_exact_scope: true }),
      });
      if (!response.ok) throw new Error(await responseError(response, `The reconciliation request returned ${response.status}.`));
      const value: unknown = await response.json();
      if (!isPreparedOwnerAction(value, recoveryStatus.review)) throw new Error("The service did not return a fresh owner challenge bound to the saved operation scope.");
      setPrepared(value);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "A fresh owner verification challenge could not be prepared.");
    } finally {
      setBusy(false);
    }
  }

  async function cancelOwnerApproval(value: PreparedFullForgetOwnerAction): Promise<boolean> {
    const targetReview = reconciliationMode ? recoveryStatus?.review : review;
    try {
      const response = await fetch("/api/v1/storage/full-forget/cancel", {
        method: "POST", credentials: "same-origin", cache: "no-store", redirect: "error",
        headers: { Accept: "application/json", "Content-Type": "application/json" },
        body: JSON.stringify({ operation_id: targetReview?.operation_id, ceremony_id: value.ceremony_id }),
      });
      return response.status === 204;
    } catch { return false; }
  }

  async function approveAndForget() {
    if (!activeOwnerReview || !prepared || !confirmExactScope || busy || outcomeUnknown) return;
    setBusy(true);
    setError("");
    try {
      // Start authenticator UI in this click handler; never retry its assertion.
      const options = prepareRequestOptions(prepared.options.publicKey);
      const assertion: SerializedOwnerWebAuthnCredential = await getOwnerWebAuthnCredential(navigator.credentials, options);
      if (!isSerializedOwnerWebAuthnCredential(assertion)) throw new Error("Windows returned no supported owner assertion. No item was removed.");
      if (!saveFullForgetOperationID(activeOwnerReview.operation_id)) {
        const cancelled = await cancelOwnerApproval(prepared);
        if (cancelled) setPrepared(null);
        setError(`This tab could not preserve exact operation ${activeOwnerReview.operation_id} for recovery. No full-removal request was sent.${cancelled ? " The owner challenge was cancelled." : " The owner challenge could not be cancelled and will expire; no removal request was sent."}`);
        return;
      }
      setKnownOperationID(activeOwnerReview.operation_id);
      let response: Response;
      try {
        response = await fetch(reconciliationMode ? "/api/v1/storage/full-forget/reconcile/complete" : "/api/v1/storage/full-forget/complete", {
          method: "POST", credentials: "same-origin", cache: "no-store", redirect: "error",
          headers: { Accept: "application/json", "Content-Type": "application/json" },
          body: JSON.stringify({
            operation_id: activeOwnerReview.operation_id, ceremony_id: prepared.ceremony_id,
            confirm_exact_scope: true, assertion,
          }),
        });
      } catch {
        setOutcomeUnknown(true);
        setPrepared(null);
        setReview(null);
        setStatus(null);
        setRecoveryStatus(null);
        setError("The owner assertion was sent, but BHG could not read the result. Do not retry it. Check the saved operation status before taking another action.");
        await Promise.resolve(onCompleted?.()).catch(() => undefined);
        return;
      }
      if (!response.ok) {
        const detail = await responseError(response, `The full-removal service returned ${response.status}.`);
        setOutcomeUnknown(true);
        setPrepared(null);
        setReview(null);
        setStatus(null);
        setRecoveryStatus(null);
        setError(`${detail} The owner assertion may have been consumed. Do not retry it; check the saved operation status.`);
        await Promise.resolve(onCompleted?.()).catch(() => undefined);
        return;
      }
      let value: unknown;
      try { value = await response.json(); }
      catch {
        setOutcomeUnknown(true);
        setPrepared(null);
        setReview(null);
        setStatus(null);
        setRecoveryStatus(null);
        setError("The owner assertion was accepted, but BHG returned no readable completion receipt. Do not retry it; check the saved operation status.");
        await Promise.resolve(onCompleted?.()).catch(() => undefined);
        return;
      }
      if (!isReceiptResponse(value, activeOwnerReview)) {
        setOutcomeUnknown(true);
        setPrepared(null);
        setReview(null);
        setStatus(null);
        setRecoveryStatus(null);
        setError("The owner assertion was accepted, but BHG returned no matching completion receipt. Do not retry it; check the saved operation status.");
        await Promise.resolve(onCompleted?.()).catch(() => undefined);
        return;
      }
      setReceipt(value.receipt);
      setCompletedItemKey(`${activeOwnerReview.item_id}:${activeOwnerReview.item_version}`);
      setReview(null);
      setPrepared(null);
      setStatus(null);
      setRecoveryStatus(null);
      setReconciliationMode(false);
      setConfirmExactScope(false);
      await Promise.resolve(onCompleted?.()).catch(() => undefined);
    } catch (cause) {
      const cancelled = await cancelOwnerApproval(prepared);
      if (cancelled) setPrepared(null);
      setError(cause instanceof Error
        ? `${cause.message} No removal request was sent.${cancelled ? " The challenge was cancelled." : " The challenge could not be cancelled and will expire; do not prepare another review until it expires."}`
        : `Owner verification did not complete. No removal request was sent.${cancelled ? " The challenge was cancelled." : " The challenge could not be cancelled and will expire."}`);
    } finally {
      setBusy(false);
    }
  }

  async function cancelPreparedApproval() {
    if (!prepared || busy) return;
    setBusy(true);
    setError("");
    try {
      const cancelled = await cancelOwnerApproval(prepared);
      if (!cancelled) throw new Error("The service did not confirm cancellation. Wait for this short-lived challenge to expire before preparing another review.");
      setPrepared(null);
      setConfirmExactScope(false);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The owner challenge could not be cancelled.");
    } finally {
      setBusy(false);
    }
  }

  return <section className="sw-preview" aria-labelledby="sw-full-forget-title">
    <div><p className="cw-eyebrow">EXACT ITEM REVIEW</p><h3 id="sw-full-forget-title">Full removal from managed storage</h3></div>
    <p>Choose one current Continuity item to inspect its active record, BHG-managed backups, and retained generations. This review uses item identity and version metadata only.</p>
    {candidates.length === 0 ? <p className="sw-empty">No current Continuity items are available to review.</p> : <>
      <label className="sw-forget-item"><span>Current item</span>
        <select aria-label="Current item for full-removal review" value={effectiveSelectedID} disabled={busy || !!prepared || outcomeUnknown || hasPendingRecovery} onChange={(event) => { setSelectedID(event.currentTarget.value); setReview(null); resetOwnerStep(); setRecoveryStatus(null); setReconciliationMode(false); setReceipt(null); }}>
          {candidates.map((candidate) => <option key={candidate.id} value={candidate.id}>{candidate.title} · version {candidate.version} · {candidate.id}</option>)}
        </select>
      </label>
      <button type="button" onClick={() => void loadStatus()} disabled={busy || !!prepared || outcomeUnknown || hasPendingRecovery}>Check full-removal availability</button>
      {status && !status.available && <div className="sw-message error" role="status">
        <strong>Full removal is unavailable.</strong>
        <ul>{status.blockers.map((blocker, index) => <li key={`${index}-${blocker}`}>{blocker}</li>)}</ul>
      </div>}
      {status?.available && <>
        <p className="sw-message" role="status">{status.synthetic_only ? "Synthetic coordinator review is available." : "Qualified coordinator review is available."} Review is read-only; no item has been removed.</p>
        <button type="button" onClick={() => void reviewSelected()} disabled={busy || !selected || !!prepared || outcomeUnknown || hasPendingRecovery || completedItemKey === `${selected?.id}:${selected?.version}`}>Review selected full-removal scope</button>
      </>}
    </>}
    {busy && <p className="sw-message" role="status">Checking the protected full-removal service…</p>}
    <button type="button" onClick={() => void checkSavedOperation()} disabled={busy || !!prepared}>Check saved operation status</button>
    {error && <p className="sw-message error" role="alert">{error}</p>}
    {hasPendingRecovery && recoveryStatus && <div className="sw-blockers" aria-label="Saved full-removal operation recovery">
      <strong>Saved full-removal operation needs reconciliation</strong>
      <p>Saved state: <code>{recoveryStatus.state}</code>. This is the previously approved operation. BHG requires a fresh owner verification before it resumes.</p>
      <dl>
        <div><dt>Item</dt><dd><code>{recoveryStatus.review.item_id}</code> · version {recoveryStatus.review.item_version}</dd></div>
        <div><dt>Item digest</dt><dd><code>{recoveryStatus.review.item_sha256}</code></dd></div>
        <div><dt>Store revision</dt><dd>{recoveryStatus.review.store_revision}</dd></div>
        <div><dt>Managed backups</dt><dd>{recoveryStatus.review.backup_count}</dd></div>
        <div><dt>Retained generations</dt><dd>{recoveryStatus.review.retained_generation_count} total · {recoveryStatus.review.retained_generation_target_count} contain this item</dd></div>
        <div><dt>Inventory digest</dt><dd><code>{recoveryStatus.review.inventory_sha256}</code></dd></div>
        <div><dt>Action digest</dt><dd><code>{recoveryStatus.review.action_sha256}</code></dd></div>
      </dl>
      <p>Reconciliation continues only this exact saved scope. It does not create a new removal request.</p>
      <label className="sw-forget-confirmation"><input type="checkbox" checked={confirmExactScope} disabled={busy || !!prepared}
        onChange={(event) => setConfirmExactScope(event.currentTarget.checked)} />
        I approve resuming this exact saved operation after fresh owner verification.</label>
      {!prepared && <button type="button" onClick={() => void prepareReconciliation()} disabled={busy || !confirmExactScope}>Prepare fresh owner verification to resume</button>}
      {prepared && <div className="sw-blockers" aria-label="Fresh owner verification for saved operation">
        <strong>Fresh owner verification is bound to this saved scope</strong>
        <p>Action SHA-256: <code>{prepared.action_sha256}</code></p>
        <p>Challenge expires {new Date(prepared.expires_at).toLocaleString()}. Recheck the exact item and managed-copy inventory above.</p>
        <button type="button" onClick={() => void approveAndForget()} disabled={busy || !confirmExactScope}>Verify and resume this exact operation</button>
        <button type="button" onClick={() => void cancelPreparedApproval()} disabled={busy}>Cancel owner verification</button>
      </div>}
    </div>}
    {visibleReview && selected && <div className="sw-blockers" aria-label="Exact full-removal scope review">
      <strong>Exact scope for {selected.title}</strong>
      <dl>
        <div><dt>Item</dt><dd>{visibleReview.item_id} · version {visibleReview.item_version}</dd></div>
        <div><dt>Current item digest</dt><dd><code>{visibleReview.item_sha256}</code></dd></div>
        <div><dt>Store revision</dt><dd>{visibleReview.store_revision}</dd></div>
        <div><dt>Managed backups</dt><dd>{visibleReview.backup_count}</dd></div>
        <div><dt>Retained generations</dt><dd>{visibleReview.retained_generation_count} total · {visibleReview.retained_generation_target_count} contain this item</dd></div>
        <div><dt>Complete inventory digest</dt><dd><code>{visibleReview.inventory_sha256}</code></dd></div>
        <div><dt>Action digest</dt><dd><code>{visibleReview.action_sha256}</code></dd></div>
      </dl>
      <p>Full removal covers the selected active item and the reviewed BHG-managed copies. It does not erase external copies or establish secure erasure, rollback protection, or independent freshness.</p>
      <label className="sw-forget-confirmation"><input type="checkbox" checked={confirmExactScope} disabled={busy || outcomeUnknown || !!prepared}
        onChange={(event) => setConfirmExactScope(event.currentTarget.checked)} />
        I approve removing this exact item from the active store and every BHG-managed backup and retained generation listed above. External copies are unaffected.</label>
      {!prepared && <button type="button" onClick={() => void prepareOwnerApproval()} disabled={busy || !confirmExactScope || outcomeUnknown}>Prepare fresh owner verification</button>}
      {prepared && <div className="sw-blockers" aria-label="Exact owner verification">
        <strong>Owner verification is bound to this reviewed scope</strong>
        <p>Action SHA-256: <code>{prepared.action_sha256}</code></p>
        <p>Challenge expires {new Date(prepared.expires_at).toLocaleString()}. Recheck the item and managed-copy counts above.</p>
        <button type="button" onClick={() => void approveAndForget()} disabled={busy || !confirmExactScope}>Verify and remove this exact item</button>
        <button type="button" onClick={() => void cancelPreparedApproval()} disabled={busy}>Cancel owner verification</button>
      </div>}
    </div>}
    {receipt && <div className="sw-blockers" aria-label="Verified full-removal receipt">
      <strong>Full removal verified for this exact scope</strong>
      <dl>
        <div><dt>Operation</dt><dd><code>{receipt.operation_id}</code></dd></div>
        <div><dt>Item</dt><dd><code>{receipt.item_id}</code> · SHA-256 <code>{receipt.item_sha256}</code></dd></div>
        <div><dt>Active store</dt><dd>Revision {receipt.store_revision_before} → {receipt.store_revision_after}; item absent</dd></div>
        <div><dt>Managed backups</dt><dd>{receipt.backup_copies_rewritten} of {receipt.backup_copies_reviewed} rewritten; target absent from all</dd></div>
        <div><dt>Retained generations</dt><dd>{receipt.retained_generations_rewritten} of {receipt.retained_generations_reviewed} reviewed; target absent from all</dd></div>
        <div><dt>Receipt SHA-256</dt><dd><code>{receipt.receipt_sha256}</code></dd></div>
      </dl>
      <p>This does not erase external copies or establish secure erasure, rollback protection, or independent freshness.</p>
    </div>}
  </section>;
}

export default FullForgetReviewPanel;
