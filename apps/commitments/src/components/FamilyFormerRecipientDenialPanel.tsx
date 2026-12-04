import { useEffect, useRef, useState } from "react";
import type { FamilySharingGrant, FamilySharingOverview } from "./FamilySharingPanel";

const familyAPI = "/api/v1/family-sharing/v1";
const sessionKey = "bhg.family.former-recipient-denial.v1";
const itemReadScope = "passport.item.read";

type SessionStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;
type Fetcher = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

/** Redacted, tab-only identity of a grant the recipient reviewed before item removal. */
export type FormerRecipientGrantReference = {
  version: 1;
  recipient_adult_id: string;
  recipient_compartment_id: string;
  sharer_adult_id: string;
  owner_compartment_id: string;
  grant_id: string;
  item_id: string;
  revoked_at: string;
};

function browserStorage(): SessionStorage | null {
  try { return typeof window === "undefined" ? null : window.sessionStorage; }
  catch { return null; }
}

function exactReference(value: unknown): value is FormerRecipientGrantReference {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const ref = value as FormerRecipientGrantReference;
  return Object.keys(ref).sort().join(",") ===
    "grant_id,item_id,owner_compartment_id,recipient_adult_id,recipient_compartment_id,revoked_at,sharer_adult_id,version" &&
    ref.version === 1 && /^adult-synth-\S+$/.test(ref.recipient_adult_id) &&
    /^adult-synth-\S+$/.test(ref.sharer_adult_id) && ref.recipient_adult_id !== ref.sharer_adult_id &&
    /^fcomp_[0-9a-f]{32}$/.test(ref.recipient_compartment_id) &&
    /^fcomp_[0-9a-f]{32}$/.test(ref.owner_compartment_id) &&
    ref.recipient_compartment_id !== ref.owner_compartment_id &&
    /^fgrant_[0-9a-f]{32}$/.test(ref.grant_id) && /^fitem_[0-9a-f]{32}$/.test(ref.item_id) &&
    typeof ref.revoked_at === "string" && Number.isFinite(Date.parse(ref.revoked_at));
}

function readReference(storage: SessionStorage | null): FormerRecipientGrantReference | null {
  if (!storage) return null;
  try {
    const saved = storage.getItem(sessionKey);
    if (!saved || saved.length > 1024) return null;
    const value: unknown = JSON.parse(saved);
    return exactReference(value) ? value : null;
  } catch { return null; }
}

function referenceFor(overview: FamilySharingOverview, grant: FamilySharingGrant): FormerRecipientGrantReference | null {
  const ref: FormerRecipientGrantReference = {
    version: 1, recipient_adult_id: overview.adult_id,
    recipient_compartment_id: overview.compartment_id,
    sharer_adult_id: grant.sharer_adult_id, owner_compartment_id: grant.compartment_id,
    grant_id: grant.id, item_id: grant.item_id, revoked_at: grant.revoked_at ?? "",
  };
  const granted = Date.parse(grant.granted_at);
  const expires = Date.parse(grant.expires_at);
  const revoked = Date.parse(grant.revoked_at ?? "");
  return grant.state === "revoked" && grant.scope === itemReadScope && !grant.surrendered_at &&
    Number.isFinite(granted) && Number.isFinite(expires) && Number.isFinite(revoked) &&
    granted <= revoked && revoked < expires &&
    grant.recipient_adult_id === overview.adult_id && exactReference(ref) ? ref : null;
}

function currentScopeMatches(
  overview: FamilySharingOverview,
  ref: FormerRecipientGrantReference,
  expectedRevision?: number,
): boolean {
  return overview.contract_version === "bhg.family-sharing.v1" &&
    overview.adult_id === ref.recipient_adult_id &&
    overview.compartment_id === ref.recipient_compartment_id &&
    Number.isSafeInteger(overview.revision) && overview.revision >= 0 &&
    (expectedRevision === undefined || overview.revision === expectedRevision) &&
    Array.isArray(overview.incoming_grants) &&
    overview.incoming_grants.every((grant) =>
      /^fgrant_[0-9a-f]{32}$/.test(grant?.id) &&
      /^fitem_[0-9a-f]{32}$/.test(grant.item_id) &&
      /^fcomp_[0-9a-f]{32}$/.test(grant.compartment_id) &&
      ["active", "revoked", "expired", "surrendered"].includes(grant.state)) &&
    !overview.incoming_grants.some((grant) =>
      grant.id === ref.grant_id ||
      grant.state === "active" && grant.item_id === ref.item_id &&
        grant.compartment_id === ref.owner_compartment_id);
}

async function freshOverview(fetcher: Fetcher): Promise<FamilySharingOverview> {
  const response = await fetcher(familyAPI + "/me", {
    method: "GET", credentials: "same-origin", cache: "no-store",
    headers: { Accept: "application/json" },
  });
  if (response.status !== 200) throw new Error("Current recipient permission could not be read.");
  return response.json() as Promise<FamilySharingOverview>;
}

/** The item response is never parsed, even if a service wrongly returns 200. */
export async function verifyFormerRecipientReadDenial(
  ref: FormerRecipientGrantReference,
  displayed: FamilySharingOverview,
  fetcher: Fetcher,
): Promise<number> {
  if (!exactReference(ref) || !currentScopeMatches(displayed, ref)) {
    throw new Error("The exact former grant is not absent from this current recipient view.");
  }
  const before = await freshOverview(fetcher);
  if (!currentScopeMatches(before, ref, displayed.revision)) {
    throw new Error("Recipient or grant state changed before the exact denial check. Refresh first.");
  }
  const path = familyAPI + "/grants/" + encodeURIComponent(ref.grant_id) +
    "/items/" + encodeURIComponent(ref.item_id);
  const response = await fetcher(path, {
    method: "GET", credentials: "same-origin", cache: "no-store",
    headers: { Accept: "application/json" },
  });
  if (response.status !== 404) {
    throw new Error("BHG did not confirm 404 for this exact former grant and item. No item content was displayed.");
  }
  const after = await freshOverview(fetcher);
  if (!currentScopeMatches(after, ref, before.revision)) {
    throw new Error("Recipient or grant state changed during the denial check. The result is unverified.");
  }
  return after.revision;
}

export function FamilyFormerRecipientDenialPanel({
  overview,
  overviewCurrent,
  storage = browserStorage(),
  fetcher = fetch,
}: {
  overview: FamilySharingOverview;
  overviewCurrent: boolean;
  storage?: SessionStorage | null;
  fetcher?: Fetcher;
}) {
  const [reference, setReference] = useState<FormerRecipientGrantReference | null>(null);
  const [verifiedRevision, setVerifiedRevision] = useState<number | null>(null);
  const [verifiedGeneration, setVerifiedGeneration] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const viewKey = JSON.stringify([overview.adult_id, overview.compartment_id, overview.revision, overviewCurrent]);
  // A changed permission view invalidates even a delayed 404 that returns to the same revision.
  const activeView = useRef({ key: viewKey, overview, storage, generation: 0 });
  if (activeView.current.key !== viewKey || activeView.current.overview !== overview || activeView.current.storage !== storage) {
    activeView.current = { key: viewKey, overview, storage, generation: activeView.current.generation + 1 };
  }

  useEffect(() => {
    const saved = readReference(storage);
    setReference(saved && saved.recipient_adult_id === overview.adult_id &&
      saved.recipient_compartment_id === overview.compartment_id ? saved : null);
    setVerifiedRevision(null);
    setVerifiedGeneration(null);
    setBusy(false);
    setMessage("");
  }, [overview.adult_id, overview.compartment_id, overview.revision, overviewCurrent, storage]);

  function remember(grant: FamilySharingGrant) {
    const selected = overviewCurrent ? referenceFor(overview, grant) : null;
    if (!selected || !storage) {
      setMessage("A current revoked synthetic grant and session storage are required.");
      return;
    }
    const encoded = JSON.stringify(selected);
    try {
      const existing = storage.getItem(sessionKey);
      if (existing && existing !== encoded) {
        setMessage("Another exact former grant is already saved in this tab. Discard it explicitly before saving a different one.");
        return;
      }
      storage.setItem(sessionKey, encoded);
      if (storage.getItem(sessionKey) !== encoded) throw new Error("Session readback mismatch");
      setReference(selected);
      setVerifiedRevision(null);
      setVerifiedGeneration(null);
      setMessage("Saved only this revoked grant and item identity in the current tab for later read-only denial checking.");
    } catch {
      setMessage("The exact grant reference could not be retained in this tab. No server request was sent.");
    }
  }

  async function verify() {
    if (!reference || !overviewCurrent || busy || !currentScopeMatches(overview, reference)) return;
    const generation = activeView.current.generation;
    const viewIsCurrent = () => activeView.current.generation === generation;
    setBusy(true);
    setVerifiedRevision(null);
    setVerifiedGeneration(null);
    setMessage("");
    try {
      if (JSON.stringify(readReference(storage)) !== JSON.stringify(reference)) {
        throw new Error("The exact tab reference changed before the denial check. Refresh first.");
      }
      const revision = await verifyFormerRecipientReadDenial(reference, overview, fetcher);
      if (!viewIsCurrent()) return;
      if (JSON.stringify(readReference(storage)) !== JSON.stringify(reference)) {
        throw new Error("The exact tab reference changed during the denial check. The result is unverified.");
      }
      setVerifiedRevision(revision);
      setVerifiedGeneration(generation);
      setMessage("BHG returned 404 for this exact former grant and item after fresh recipient permission reads. No item body was read. This does not erase copies held elsewhere.");
    } catch (cause) {
      if (!viewIsCurrent()) return;
      setMessage(cause instanceof Error ? cause.message : "The exact denial check is unavailable; its outcome is unverified.");
    } finally { if (viewIsCurrent()) setBusy(false); }
  }

  function discard() {
    if (!reference || !storage || !overviewCurrent ||
      reference.recipient_adult_id !== overview.adult_id ||
      reference.recipient_compartment_id !== overview.compartment_id) return;
    try {
      if (storage.getItem(sessionKey) !== JSON.stringify(reference)) throw new Error("Reference changed");
      storage.removeItem(sessionKey);
      if (storage.getItem(sessionKey) !== null) throw new Error("Reference remains");
      setReference(null);
      setVerifiedRevision(null);
      setVerifiedGeneration(null);
      setMessage("Discarded only this tab's former-grant reference; no BHG record changed.");
    } catch { setMessage("The exact tab reference changed or could not be discarded."); }
  }

  // Effects clear old hook state after a render. Gate it on the current props
  // here too, so an adult switch or refresh cannot display another recipient's
  // saved grant IDs or prior denial result for even one frame.
  const scopedReference = reference && overviewCurrent &&
    reference.recipient_adult_id === overview.adult_id &&
    reference.recipient_compartment_id === overview.compartment_id ? reference : null;
  const revoked = overviewCurrent
    ? overview.incoming_grants.filter((grant) => referenceFor(overview, grant) !== null)
    : [];
  const canVerify = Boolean(scopedReference && currentScopeMatches(overview, scopedReference) && !busy);
  const currentDenial = Boolean(scopedReference && verifiedRevision === overview.revision &&
    verifiedGeneration === activeView.current.generation &&
    currentScopeMatches(overview, scopedReference));
  const showMessage = Boolean(message && overviewCurrent && (!reference || scopedReference) &&
    (verifiedRevision === null || currentDenial));
  if (revoked.length === 0 && !scopedReference) return null;
  return <section className="family-sharing__entry" aria-label="Former recipient grant denial check">
    <h4>Check a former item grant after removal</h4>
    <p>Save an explicitly revoked grant before the owner removes its item. This tab retains IDs and the revocation time only, never wording or citation. A fresh recipient view can check the exact old route without another write.</p>
    {revoked.map((grant) => <button type="button" key={grant.id}
      disabled={!overviewCurrent || busy} onClick={() => remember(grant)}>
      Remember revoked grant {grant.id}
    </button>)}
    {scopedReference && <div>
      <p>Saved recipient <code>{scopedReference.recipient_adult_id}</code>, owner compartment <code>{scopedReference.owner_compartment_id}</code>, grant <code>{scopedReference.grant_id}</code>, item <code>{scopedReference.item_id}</code>.</p>
      {!canVerify && <p role="alert">This exact former grant is still present, another active grant covers the item, or the recipient view is stale. Refresh before checking denial.</p>}
      <button type="button" disabled={!canVerify} onClick={() => void verify()}>Verify former grant read denial</button>
      <button type="button" disabled={busy} onClick={discard}>Discard saved former-grant reference</button>
    </div>}
    {showMessage && <p role={currentDenial ? "status" : "alert"}>{message}</p>}
    {currentDenial && <p role="status">Exact former-grant read denied with HTTP 404 at recipient revision {verifiedRevision}. Active-store access only; prior recipient copies and backups are not removed.</p>}
  </section>;
}
