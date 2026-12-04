import { useEffect, useRef, useState } from "react";
import {
  familyInvitationMatchesGrant,
  familySharingItemReadScope,
  readGrantedFamilyItem,
  surrenderExactFamilyGrant,
} from "./FamilySharingPanel";
import type { FamilySharingGrant, FamilySharingInvitation, FamilySharingItem } from "./FamilySharingPanel";
import "./family-sharing-panel.css";

export const familyCopyDispositionContractVersion = "bhg.family-sharing.copy-disposition.v1";

type FetchLike = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;
type FutureReadState = "active" | "revoked" | "surrendered" | "expired";
type EndedGrantState = "revoked" | "surrendered";

export type RecipientPanelCopyClearScope = Readonly<{
  grantID: string;
  invitationID: string;
  recipientAdultID: string;
  compartmentID: string;
  itemID: string;
  contentSha256: string;
}>;

// The consumer must resolve only after it has removed this exact copy upstream, or reject.
export type OnRecipientPanelCopyCleared = (scope: RecipientPanelCopyClearScope) => void | Promise<void>;

export type RecipientCopyDispositionReceipt = {
  id: string;
  contract_version: string;
  acknowledgement: "recipient_reported_local_panel_copy_cleared";
  grant_id: string;
  invitation_id: string;
  sharer_adult_id: string;
  recipient_adult_id: string;
  compartment_id: string;
  item_id: string;
  content_sha256: string;
  scope: string;
  grant_state_at_clear: EndedGrantState;
  acknowledged_at: string;
  secure_erasure: "not_claimed_or_verified";
  remote_deletion: "not_claimed_or_verified";
};

export type RecipientGrantAssessment =
  | { ok: true; futureReadState: FutureReadState }
  | { ok: false; futureReadState: "ambiguous"; message: string };

const familyGrantIDPattern = /^fgrant_[0-9a-f]{32}$/;
const familyInvitationIDPattern = /^finvite_[0-9a-f]{32}$/;
const familyCompartmentIDPattern = /^fcomp_[0-9a-f]{32}$/;
const familyItemIDPattern = /^fitem_[0-9a-f]{32}$/;
const familyAdultIDPattern = /^adult-synth-[a-z0-9-]+$/;
const sha256Pattern = /^[0-9a-f]{64}$/;
const systemClock = () => new Date();

function invalidGrant(message: string): RecipientGrantAssessment {
  return { ok: false, futureReadState: "ambiguous", message };
}

export function assessRecipientGrantForCopyDisposition(
  grant: FamilySharingGrant | null | undefined,
  invitation: FamilySharingInvitation | null | undefined,
  currentAdultID: string,
  now: Date = new Date(),
): RecipientGrantAssessment {
  if (!grant || !invitation || !familyAdultIDPattern.test(currentAdultID)) {
    return invalidGrant("The current recipient, exact grant, or accepted invitation is unavailable. No copy action is available.");
  }
  if (grant.recipient_adult_id !== currentAdultID) {
    return invalidGrant("This exact grant is addressed to a different adult. No read, surrender, or copy-clear action is available.");
  }
  if (!familyGrantIDPattern.test(grant.id) || !familyInvitationIDPattern.test(grant.invitation_id) ||
    !familyAdultIDPattern.test(grant.sharer_adult_id) || grant.sharer_adult_id === grant.recipient_adult_id ||
    !familyCompartmentIDPattern.test(grant.compartment_id) || !familyItemIDPattern.test(grant.item_id) ||
    grant.scope !== familySharingItemReadScope || typeof grant.purpose !== "string" || !grant.purpose.trim() ||
    !familyInvitationIDPattern.test(invitation.id) || !sha256Pattern.test(invitation.item_content_sha256) ||
    !familyInvitationMatchesGrant(invitation, grant)) {
    return invalidGrant("The grant and accepted invitation do not form one unambiguous exact-item permission. Refresh before continuing.");
  }

  const grantedAt = Date.parse(grant.granted_at);
  const expiresAt = Date.parse(grant.expires_at);
  const nowAt = now.getTime();
  if (!Number.isFinite(grantedAt) || !Number.isFinite(expiresAt) || !Number.isFinite(nowAt) || grantedAt >= expiresAt) {
    return invalidGrant("The exact grant timestamps are invalid or contradictory. No copy action is available.");
  }
  const revokedAt = grant.revoked_at === undefined ? null : Date.parse(grant.revoked_at);
  const surrenderedAt = grant.surrendered_at === undefined ? null : Date.parse(grant.surrendered_at);
  if ((revokedAt !== null && !Number.isFinite(revokedAt)) ||
    (surrenderedAt !== null && !Number.isFinite(surrenderedAt)) ||
    (revokedAt !== null && surrenderedAt !== null)) {
    return invalidGrant("The exact grant has conflicting end-state metadata. Refresh before continuing.");
  }

  switch (grant.state) {
    case "active":
      if (revokedAt !== null || surrenderedAt !== null || nowAt >= expiresAt) {
        return invalidGrant("The grant state conflicts with its expiry or end-state receipt. Refresh before continuing.");
      }
      return { ok: true, futureReadState: "active" };
    case "revoked":
      if (revokedAt === null || surrenderedAt !== null || revokedAt < grantedAt || revokedAt >= expiresAt || revokedAt > nowAt) {
        return invalidGrant("The revocation state is incomplete or contradictory. Refresh before continuing.");
      }
      return { ok: true, futureReadState: "revoked" };
    case "surrendered":
      if (surrenderedAt === null || revokedAt !== null || surrenderedAt < grantedAt || surrenderedAt >= expiresAt || surrenderedAt > nowAt) {
        return invalidGrant("The surrender state is incomplete or contradictory. Refresh before continuing.");
      }
      return { ok: true, futureReadState: "surrendered" };
    case "expired":
      if (revokedAt !== null || surrenderedAt !== null || nowAt < expiresAt) {
        return invalidGrant("The expiry state conflicts with the exact grant timestamps. Refresh before continuing.");
      }
      return { ok: true, futureReadState: "expired" };
    default:
      return invalidGrant("The grant state is unsupported. No read, surrender, or copy-clear action is available.");
  }
}

function exactCopyMatchesGrant(
  item: FamilySharingItem,
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
): boolean {
  return item.id === grant.item_id && item.compartment_id === grant.compartment_id &&
    item.version === invitation.item_version && item.title === invitation.item_title &&
    item.content_sha256 === invitation.item_content_sha256 &&
    sha256Pattern.test(item.content_sha256) && Number.isSafeInteger(item.version) && item.version > 0 &&
    typeof item.body === "string" && Boolean(item.body.trim());
}

async function digestFamilyItem(title: string, body: string): Promise<string> {
  if (!globalThis.crypto?.subtle || typeof TextEncoder === "undefined") {
    throw new Error("This device cannot verify the exact shared-copy digest. The copy action was blocked.");
  }
  const bytes = new TextEncoder().encode(`${title}\0${body}`);
  const digest = await globalThis.crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(digest), (value) => value.toString(16).padStart(2, "0")).join("");
}

export async function readExactRecipientShareCopy(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
  currentAdultID: string,
  fetcher: FetchLike = fetch,
  now: Date = new Date(),
): Promise<FamilySharingItem> {
  const assessment = assessRecipientGrantForCopyDisposition(grant, invitation, currentAdultID, now);
  if (!assessment.ok) throw new Error(assessment.message);
  if (assessment.futureReadState !== "active") throw new Error("Future reads are denied for this grant. Only an already-held exact copy can be cleared.");

  const item = await readGrantedFamilyItem(grant, fetcher);
  if (!exactCopyMatchesGrant(item, grant, invitation)) {
    throw new Error("The current item no longer matches the accepted invitation's exact version, title, and digest. No copy was retained.");
  }
  return item;
}

export async function verifyExistingRecipientPanelCopy(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
  currentAdultID: string,
  item: FamilySharingItem,
  now: Date = new Date(),
): Promise<FamilySharingItem> {
  const assessment = assessRecipientGrantForCopyDisposition(grant, invitation, currentAdultID, now);
  if (!assessment.ok) throw new Error(assessment.message);
  if (!exactCopyMatchesGrant(item, grant, invitation) ||
    await digestFamilyItem(item.title, item.body) !== invitation.item_content_sha256) {
    throw new Error("The held panel copy does not match the exact accepted item version and digest. No copy-clear receipt was created.");
  }
  return item;
}

export async function surrenderReviewedRecipientGrant(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
  currentAdultID: string,
  confirmed: boolean,
  fetcher: FetchLike = fetch,
  now: Date = new Date(),
): Promise<FamilySharingGrant> {
  const assessment = assessRecipientGrantForCopyDisposition(grant, invitation, currentAdultID, now);
  if (!assessment.ok) throw new Error(assessment.message);
  if (assessment.futureReadState !== "active") throw new Error("Future reads have already ended for this exact grant. Refresh its current state.");
  if (!confirmed) throw new Error("Review and confirm this exact grant before ending future reads.");
  const receipt = await surrenderExactFamilyGrant(grant, true, fetcher);
  if (receipt.id !== grant.id || receipt.invitation_id !== grant.invitation_id ||
    receipt.recipient_adult_id !== currentAdultID || receipt.state !== "surrendered") {
    throw new Error("BHG did not return the exact recipient surrender receipt.");
  }
  return receipt;
}

export async function acknowledgeLocalPanelCopyClear(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
  currentAdultID: string,
  item: FamilySharingItem,
  confirmed: boolean,
  onCopyCleared: OnRecipientPanelCopyCleared,
  existingReceipt: RecipientCopyDispositionReceipt | null = null,
  now: Date = new Date(),
  fetcher: FetchLike = fetch,
): Promise<RecipientCopyDispositionReceipt> {
  const assessment = assessRecipientGrantForCopyDisposition(grant, invitation, currentAdultID, now);
  if (!assessment.ok) throw new Error(assessment.message);
  if (assessment.futureReadState !== "revoked" && assessment.futureReadState !== "surrendered") {
    throw new Error("The exact grant must be revoked or surrendered before recording a copy-clear acknowledgement.");
  }
  if (!confirmed) throw new Error("Review the exact item, grant, recipient, and digest before clearing this panel copy.");
  if (existingReceipt !== null) throw new Error("This exact panel-copy clear was already acknowledged. Replay is denied.");
  if (typeof onCopyCleared !== "function") throw new Error("The parent panel must confirm clearing this exact copy first.");
  await verifyExistingRecipientPanelCopy(grant, invitation, currentAdultID, item, now);
  const scope: RecipientPanelCopyClearScope = {
    grantID: grant.id,
    invitationID: grant.invitation_id,
    recipientAdultID: currentAdultID,
    compartmentID: grant.compartment_id,
    itemID: grant.item_id,
    contentSha256: invitation.item_content_sha256,
  };
  await onCopyCleared(scope);
  return recordRecipientCopyDisposition(grant, invitation, currentAdultID, scope, fetcher, now);
}

/** Posts only exact grant/item metadata after the parent confirmed its local copy clear. */
export async function recordRecipientCopyDisposition(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
  currentAdultID: string,
  scope: RecipientPanelCopyClearScope,
  fetcher: FetchLike = fetch,
  now: Date = new Date(),
): Promise<RecipientCopyDispositionReceipt> {
  const assessment = assessRecipientGrantForCopyDisposition(grant, invitation, currentAdultID, now);
  if (!assessment.ok) throw new Error(assessment.message);
  if (assessment.futureReadState !== "revoked" && assessment.futureReadState !== "surrendered") {
    throw new Error("The exact grant must be revoked or surrendered before recording a copy-clear acknowledgement.");
  }
  if (scope.grantID !== grant.id || scope.invitationID !== grant.invitation_id ||
    scope.recipientAdultID !== currentAdultID || scope.compartmentID !== grant.compartment_id ||
    scope.itemID !== grant.item_id || scope.contentSha256 !== invitation.item_content_sha256) {
    throw new Error("The cleared copy scope does not match the exact ended grant and accepted item digest.");
  }
  const response = await fetcher(`/api/v1/family-sharing/v1/grants/${encodeURIComponent(grant.id)}/copy-disposition`, {
    method: "POST",
    credentials: "same-origin",
    cache: "no-store",
    redirect: "error",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      contract_version: familyCopyDispositionContractVersion,
      compartment_id: grant.compartment_id,
      item_id: grant.item_id,
      content_sha256: invitation.item_content_sha256,
      confirm_panel_copy_cleared: true,
    }),
  });
  const payload = await response.json().catch(() => null) as { contract_version?: unknown; receipt?: Partial<RecipientCopyDispositionReceipt> } | null;
  const receipt = payload?.receipt;
  if (!response.ok || payload?.contract_version !== familyCopyDispositionContractVersion || !receipt ||
    !/^fcopydisp_[0-9a-f]{32}$/.test(String(receipt.id ?? "")) ||
    receipt.contract_version !== familyCopyDispositionContractVersion ||
    receipt.acknowledgement !== "recipient_reported_local_panel_copy_cleared" ||
    receipt.grant_id !== grant.id || receipt.invitation_id !== grant.invitation_id ||
    receipt.sharer_adult_id !== grant.sharer_adult_id || receipt.recipient_adult_id !== currentAdultID ||
    receipt.compartment_id !== grant.compartment_id || receipt.item_id !== grant.item_id ||
    receipt.content_sha256 !== invitation.item_content_sha256 || receipt.scope !== grant.scope ||
    receipt.grant_state_at_clear !== assessment.futureReadState ||
    !Number.isFinite(Date.parse(String(receipt.acknowledged_at ?? ""))) ||
    receipt.secure_erasure !== "not_claimed_or_verified" || receipt.remote_deletion !== "not_claimed_or_verified") {
    throw new Error("The service did not return the exact metadata-only copy-disposition receipt.");
  }
  return receipt as RecipientCopyDispositionReceipt;
}

function reviewIdentityKey(grant: FamilySharingGrant, invitation: FamilySharingInvitation | undefined, currentAdultID: string): string {
  return JSON.stringify([
    currentAdultID, grant.id, grant.invitation_id, grant.sharer_adult_id, grant.recipient_adult_id,
    grant.compartment_id, grant.item_id, grant.scope, grant.purpose, grant.granted_at, grant.expires_at,
    invitation?.id ?? null, invitation?.grant_id ?? null, invitation?.sharer_adult_id ?? null,
    invitation?.recipient_adult_id ?? null, invitation?.compartment_id ?? null, invitation?.item_id ?? null,
    invitation?.scope ?? null, invitation?.purpose ?? null, invitation?.item_title ?? null, invitation?.item_version ?? null,
    invitation?.item_content_sha256 ?? null, invitation?.expires_at ?? null, invitation?.state ?? null,
  ]);
}

export function recipientCopyReviewKey(grant: FamilySharingGrant, invitation: FamilySharingInvitation | undefined, currentAdultID: string): string {
  return JSON.stringify([
    reviewIdentityKey(grant, invitation, currentAdultID), grant.state,
    grant.revoked_at ?? null, grant.surrendered_at ?? null,
  ]);
}

export function recipientCopyReviewIsCurrent(copy: { key: string } | null, currentKey: string): boolean {
  return Boolean(copy && copy.key === currentKey);
}

export function canRetainRecipientReadResult(
  requestKey: string,
  currentKey: string,
  currentGrant: FamilySharingGrant,
  invitation: FamilySharingInvitation | undefined,
  currentAdultID: string,
  now: Date = new Date(),
): boolean {
  if (requestKey !== currentKey) return false;
  const assessment = assessRecipientGrantForCopyDisposition(currentGrant, invitation, currentAdultID, now);
  return assessment.ok && assessment.futureReadState === "active";
}

function futureReadMessage(state: FutureReadState): string {
  if (state === "active") return "Future reads remain allowed while this exact grant is active.";
  if (state === "revoked") return "The sharer revoked this grant. Future BHG reads are denied; a copy already read remains separate.";
  if (state === "surrendered") return "The recipient surrendered this grant. Future BHG reads are denied; a copy already read remains separate.";
  return "This exact grant expired. Future BHG reads are denied; a copy already read remains separate.";
}

export function RecipientCopyDispositionAcknowledgement({ receipt }: { receipt: RecipientCopyDispositionReceipt }) {
  return <div className="family-sharing__readback" aria-label="Redacted synthetic local-copy acknowledgement">
    <strong>Synthetic local panel-copy acknowledgement</strong>
    <code>Grant {receipt.grant_id} | invitation {receipt.invitation_id}</code>
    <code>Recipient {receipt.recipient_adult_id} | compartment {receipt.compartment_id} | item {receipt.item_id}</code>
    <code>Digest {receipt.content_sha256} | grant state at clear: {receipt.grant_state_at_clear}</code>
    <small>Recipient statement recorded {receipt.acknowledged_at}. This metadata receipt records the recipient's report that this panel copy was cleared. Secure erasure and remote deletion are not claimed or verified.</small>
    <p className="family-sharing__state">This exact grant already has a copy-disposition receipt. Exact request replay returns the same metadata receipt.</p>
  </div>;
}

export function FamilySharingCopyDispositionRehearsal({
  currentAdultID,
  grant,
  invitation,
  existingPanelCopy,
  onCopyCleared,
  onGrantEnded,
  fetcher = fetch,
  clock = systemClock,
}: {
  currentAdultID: string;
  grant: FamilySharingGrant;
  invitation?: FamilySharingInvitation;
  existingPanelCopy?: FamilySharingItem | null;
  onCopyCleared: OnRecipientPanelCopyCleared;
  onGrantEnded?: (grant: FamilySharingGrant) => void | Promise<void>;
  fetcher?: FetchLike;
  clock?: () => Date;
}) {
  const [copy, setCopy] = useState<{ key: string; item: FamilySharingItem } | null>(null);
  const [acknowledgement, setAcknowledgement] = useState<RecipientCopyDispositionReceipt | null>(null);
  const [pendingReceiptScope, setPendingReceiptScope] = useState<RecipientPanelCopyClearScope | null>(null);
  const [surrenderReceipt, setSurrenderReceipt] = useState<FamilySharingGrant | null>(null);
  const [clearConfirmed, setClearConfirmed] = useState(false);
  const [surrenderConfirmed, setSurrenderConfirmed] = useState(false);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");

  const identityKey = reviewIdentityKey(grant, invitation, currentAdultID);
  const localSurrenderStillApplies = surrenderReceipt?.id === grant.id &&
    (grant.state === "active" || grant.state === "surrendered") &&
    reviewIdentityKey(surrenderReceipt, invitation, currentAdultID) === identityKey;
  const effectiveGrant = localSurrenderStillApplies && surrenderReceipt ? surrenderReceipt : grant;
  const key = recipientCopyReviewKey(effectiveGrant, invitation, currentAdultID);
  const latestReview = useRef({ key, grant: effectiveGrant, invitation, currentAdultID });
  latestReview.current = { key, grant: effectiveGrant, invitation, currentAdultID };
  const existingCopyKey = existingPanelCopy
    ? JSON.stringify([existingPanelCopy.id, existingPanelCopy.compartment_id, existingPanelCopy.title, existingPanelCopy.version,
      existingPanelCopy.content_sha256, existingPanelCopy.body])
    : "missing";
  const assessment = assessRecipientGrantForCopyDisposition(effectiveGrant, invitation, currentAdultID, clock());
  const copyIsCurrent = recipientCopyReviewIsCurrent(copy, key);

  useEffect(() => {
    setCopy(null);
    setAcknowledgement(null);
    setPendingReceiptScope(null);
    setSurrenderReceipt(null);
    setClearConfirmed(false);
    setSurrenderConfirmed(false);
    setError("");
  }, [identityKey]);

  useEffect(() => {
    // A grant lifecycle change invalidates the old review immediately. Any exact
    // parent-owned copy is rechecked separately, while metadata receipt recovery
    // remains attached to the same grant and item scope.
    setCopy(null);
    setClearConfirmed(false);
    setSurrenderConfirmed(false);
    setError("");
  }, [key]);

  useEffect(() => {
    let cancelled = false;
    if (!existingPanelCopy || !invitation) return () => { cancelled = true; };
    void verifyExistingRecipientPanelCopy(effectiveGrant, invitation, currentAdultID, existingPanelCopy, clock())
      .then((item) => { if (!cancelled) setCopy({ key, item }); })
      .catch((cause: unknown) => {
        if (!cancelled) setError(cause instanceof Error ? cause.message : "The retained exact copy could not be verified.");
      });
    return () => { cancelled = true; };
  }, [key, existingCopyKey, clock]);

  async function readCopy() {
    if (!invitation || !assessment.ok || assessment.futureReadState !== "active" || acknowledgement || busy) return;
    setBusy("read");
    setError("");
    const requestKey = key;
    try {
      const item = await readExactRecipientShareCopy(effectiveGrant, invitation, currentAdultID, fetcher, clock());
      const latest = latestReview.current;
      if (!canRetainRecipientReadResult(requestKey, latest.key, latest.grant, latest.invitation, latest.currentAdultID, clock())) {
        setError("The exact grant changed while the item was being read. The stale readback was discarded.");
        return;
      }
      setCopy({ key: requestKey, item });
    } catch (cause) {
      if (latestReview.current.key === requestKey) {
        setError(cause instanceof Error ? cause.message : "The exact shared item could not be read.");
      }
    } finally {
      setBusy("");
    }
  }

  async function surrenderGrant() {
    if (!invitation || !assessment.ok || assessment.futureReadState !== "active" || !surrenderConfirmed || acknowledgement || busy) return;
    setBusy("surrender");
    setError("");
    try {
      const receipt = await surrenderReviewedRecipientGrant(effectiveGrant, invitation, currentAdultID, true, fetcher, clock());
      setSurrenderReceipt(receipt);
      setSurrenderConfirmed(false);
      await onGrantEnded?.(receipt);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Future-read surrender could not be confirmed.");
    } finally {
      setBusy("");
    }
  }

  async function clearCopy() {
    if (!invitation || typeof onCopyCleared !== "function" || !copyIsCurrent || !copy ||
      !assessment.ok || (assessment.futureReadState !== "revoked" && assessment.futureReadState !== "surrendered") ||
      !clearConfirmed || acknowledgement || pendingReceiptScope || busy) return;
    setBusy("clear");
    setError("");
    let parentCopyCleared = false;
    try {
      const receipt = await acknowledgeLocalPanelCopyClear(
        effectiveGrant, invitation, currentAdultID, copy.item, true, async (scope) => {
          await onCopyCleared(scope);
          parentCopyCleared = true;
          setCopy(null);
          setClearConfirmed(false);
          setPendingReceiptScope(scope);
        }, acknowledgement, clock(), fetcher,
      );
      setAcknowledgement(receipt);
      setPendingReceiptScope(null);
    } catch (cause) {
      setError(parentCopyCleared
        ? "The exact parent copy was cleared, but the metadata receipt was not confirmed. Retry the same metadata request; the panel copy will not be cleared again."
        : cause instanceof Error ? cause.message : "The local panel copy could not be cleared.");
    } finally {
      setBusy("");
    }
  }

  async function retryReceiptWrite() {
    if (!invitation || !assessment.ok || !pendingReceiptScope || acknowledgement || busy) return;
    setBusy("receipt");
    setError("");
    try {
      const receipt = await recordRecipientCopyDisposition(effectiveGrant, invitation, currentAdultID, pendingReceiptScope, fetcher, clock());
      setAcknowledgement(receipt);
      setPendingReceiptScope(null);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The metadata receipt remains unconfirmed.");
    } finally {
      setBusy("");
    }
  }

  const canRead = assessment.ok && assessment.futureReadState === "active" && !existingPanelCopy &&
    !copyIsCurrent && !acknowledgement && busy === "";
  const canSurrender = canRead && surrenderConfirmed;
  const canClear = assessment.ok && (assessment.futureReadState === "revoked" || assessment.futureReadState === "surrendered") &&
    typeof onCopyCleared === "function" && copyIsCurrent && clearConfirmed && !acknowledgement && !pendingReceiptScope && busy === "";

  return <section className="family-sharing__entry" aria-label="Recipient copy disposition rehearsal">
    <strong>Recipient copy disposition · synthetic rehearsal</strong>
    {assessment.ok ? <>
      <div className="family-sharing__scope" aria-label="Exact accepted share under review">
        <span>Recipient <code>{effectiveGrant.recipient_adult_id}</code> | sharer <code>{effectiveGrant.sharer_adult_id}</code></span>
        <span>Grant <code>{effectiveGrant.id}</code> | invitation <code>{effectiveGrant.invitation_id}</code> | state {assessment.futureReadState}</span>
        <span>Owner compartment <code>{effectiveGrant.compartment_id}</code> | exact item <code>{effectiveGrant.item_id}</code></span>
        <span>Scope {effectiveGrant.scope} | invitation item version {Number.isSafeInteger(invitation?.item_version) && Number(invitation?.item_version) > 0 ? invitation?.item_version : "unavailable"} | digest <code>{invitation?.item_content_sha256}</code></span>
      </div>
      <p className="family-sharing__state" role="status">{futureReadMessage(assessment.futureReadState)}</p>
      {assessment.futureReadState === "active" && <>
        {!existingPanelCopy && !copyIsCurrent && <button type="button" onClick={() => void readCopy()} disabled={!canRead}>
          {busy === "read" ? "Reading exact item…" : "Read this exact shared item"}
        </button>}
        <label className="family-sharing__check">
          <input type="checkbox" checked={surrenderConfirmed} onChange={(event) => setSurrenderConfirmed(event.target.checked)} disabled={busy !== "" || Boolean(acknowledgement)} />
          <span>I reviewed this exact recipient grant and want future BHG reads stopped. This does not clear a panel copy.</span>
        </label>
        <button className="is-danger" type="button" onClick={() => void surrenderGrant()} disabled={!canSurrender}>
          {busy === "surrender" ? "Ending future reads…" : "End future reads"}
        </button>
      </>}
      {copyIsCurrent && copy && <div className="family-sharing__readback" aria-label="Current exact item copy in this panel">
        <strong>{copy.item.title} | version {copy.item.version}</strong>
        <code>Compartment {copy.item.compartment_id} | item {copy.item.id} | SHA-256 {copy.item.content_sha256}</code>
        <p>{copy.item.body}</p>
        {(assessment.futureReadState === "revoked" || assessment.futureReadState === "surrendered") ? <>
          <label className="family-sharing__check">
            <input type="checkbox" checked={clearConfirmed} onChange={(event) => setClearConfirmed(event.target.checked)} disabled={busy !== "" || Boolean(acknowledgement)} />
            <span>I reviewed this exact ended grant, recipient, and item digest; clear only this panel copy.</span>
          </label>
          <button className="is-danger" type="button" onClick={() => void clearCopy()} disabled={!canClear}>
            {busy === "clear" ? "Clearing this panel copy…" : "Clear current panel copy and record receipt"}
          </button>
        <small>This action clears the exact parent panel copy at the accepted item version before sending a metadata-only recipient statement. Secure erasure and remote deletion are not claimed or verified.</small>
        </> : null}
      </div>}
      {existingPanelCopy && assessment.futureReadState === "active" &&
        <p className="family-sharing__state">A copy-clear acknowledgement is available only after this exact grant is revoked or surrendered.</p>}
      {!copyIsCurrent && !acknowledgement && assessment.futureReadState !== "active" && existingPanelCopy &&
        <p className="family-sharing__state">The grant is no longer readable. A retained panel copy must pass exact item digest review before this component can clear it.</p>}
      {acknowledgement && <RecipientCopyDispositionAcknowledgement receipt={acknowledgement} />}
      {pendingReceiptScope && <div className="family-sharing__readback" aria-label="Pending recipient copy-disposition receipt">
        <strong>Panel copy cleared · metadata receipt unconfirmed</strong>
        <code>Grant {pendingReceiptScope.grantID} | recipient {pendingReceiptScope.recipientAdultID} | item {pendingReceiptScope.itemID}</code>
        <code>Digest {pendingReceiptScope.contentSha256}</code>
        <p>The parent confirmed removal of this exact panel copy. Retry sends the same metadata only and does not clear the panel again.</p>
        <button type="button" onClick={() => void retryReceiptWrite()} disabled={busy !== ""}>
          {busy === "receipt" ? "Checking receipt…" : "Retry metadata receipt"}
        </button>
      </div>}
      {acknowledgement && <p className="family-sharing__state">{futureReadMessage(acknowledgement.grant_state_at_clear)}</p>}
    </> : <p className="family-sharing__state is-error" role="alert">{assessment.message}</p>}
    {error && <p className="family-sharing__state is-error" role="alert">{error}</p>}
    {!assessment.ok && <p className="family-sharing__state">No read, surrender, or panel-copy clear is available while exact recipient and grant state are ambiguous.</p>}
    <small>Imported and shared content remains synthetic test data here. Secure erasure and remote deletion are not claimed or verified; this rehearsal cannot verify copies in browser storage, operating-system media, backups, screenshots, or recipient-controlled locations.</small>
  </section>;
}
