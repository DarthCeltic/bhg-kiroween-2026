import { useEffect, useRef, useState } from "react";
import type { ChangeEvent } from "react";
import {
  familyInvitationMatchesGrant,
  familySharingContractVersion,
  familySharingItemReadScope,
  loadFamilySharingOverview,
  type FamilySharingGrant,
  type FamilySharingInvitation,
} from "./FamilySharingPanel";
import "./family-share-exact-item-review-preview.css";

type FetchLike = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

type ReviewDetails = {
  invitationID: string;
  invitationState: string;
  sharerAdultID: string;
  recipientAdultID: string;
  ownerCompartmentID: string;
  recipientCompartmentID: string;
  itemID: string;
  itemTitle: string;
  itemVersion: number | null;
  itemDigest: string;
  scope: string;
  purpose: string;
  expiresAt: string;
  grantID: string;
  grantState: string;
};

export type ExactFamilyShareReviewAssessment = {
  state: "reviewable" | "active_permission" | "blocked";
  overviewRevision: number | null;
  details: ReviewDetails;
  blockers: string[];
  reviewKey: string | null;
};

export type FamilyShareLocalReviewReceipt = {
  status: "reviewed_locally";
  review_key: string;
  invitation_id: string;
  reviewer_adult_id: string;
  recipient_compartment_id: string;
  item_id: string;
  item_version: number;
  item_sha256: string;
  scope: string;
  grant_id?: string;
};

const blankDetails: ReviewDetails = {
  invitationID: "Unavailable",
  invitationState: "unknown",
  sharerAdultID: "Unavailable",
  recipientAdultID: "Unavailable",
  ownerCompartmentID: "Unavailable",
  recipientCompartmentID: "Unavailable",
  itemID: "Unavailable",
  itemTitle: "Unavailable",
  itemVersion: null,
  itemDigest: "Unavailable",
  scope: "Unavailable",
  purpose: "Unavailable",
  expiresAt: "Unavailable",
  grantID: "Unavailable",
  grantState: "none",
};

function asRecord(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? value as Record<string, unknown>
    : null;
}

function boundedText(value: unknown, limit: number): value is string {
  return typeof value === "string" && value.trim() !== "" && value.length <= limit && !/[\u0000-\u001f\u007f]/.test(value);
}

function adultReference(value: unknown): value is string {
  return boundedText(value, 128) && value.startsWith("adult-synth-");
}

function compartmentReference(value: unknown): value is string {
  return boundedText(value, 128) && !/[\s/\\]/.test(value);
}

function reference(value: unknown): value is string {
  return boundedText(value, 128) && !/[\s/\\]/.test(value);
}

function reviewKey(overview: Record<string, unknown>, details: ReviewDetails): string {
  return JSON.stringify([
    overview.revision,
    overview.adult_id,
    overview.compartment_id,
    details.invitationID,
    details.invitationState,
    details.sharerAdultID,
    details.recipientAdultID,
    details.ownerCompartmentID,
    details.itemID,
    details.itemVersion,
    details.itemDigest,
    details.scope,
    details.purpose,
    details.expiresAt,
    details.grantID,
    details.grantState,
  ]);
}

/** Assesses one incoming invitation from the exact current owner-gated overview. */
export function assessExactFamilyShareReview(
  overviewValue: unknown,
  invitationID: unknown,
): ExactFamilyShareReviewAssessment {
  const blockers: string[] = [];
  const overview = asRecord(overviewValue);
  const overviewRevision = Number.isSafeInteger(overview?.revision) && Number(overview?.revision) >= 0
    ? Number(overview?.revision)
    : null;
  const viewerAdultID = overview?.adult_id;
  const viewerCompartmentID = overview?.compartment_id;
  const incoming = Array.isArray(overview?.incoming_invitations) ? overview.incoming_invitations : [];
  const invitations = incoming.map(asRecord).filter((candidate): candidate is Record<string, unknown> => candidate !== null);
  const invitation = typeof invitationID === "string"
    ? invitations.find((candidate) => candidate.id === invitationID)
    : undefined;
  if (!overview || overview.contract_version !== familySharingContractVersion || overviewRevision === null ||
    !adultReference(viewerAdultID) || !compartmentReference(viewerCompartmentID) || !Array.isArray(overview.incoming_invitations) ||
    !Array.isArray(overview.incoming_grants)) {
    blockers.push("The current recipient identity or family-sharing overview is unavailable or malformed.");
  }
  if (!invitation) blockers.push("This exact invitation is not present in the current recipient overview.");

  const details: ReviewDetails = invitation ? {
    invitationID: boundedText(invitation.id, 128) ? invitation.id : "Unavailable",
    invitationState: boundedText(invitation.state, 32) ? invitation.state : "unknown",
    sharerAdultID: adultReference(invitation.sharer_adult_id) ? invitation.sharer_adult_id : "Unavailable",
    recipientAdultID: adultReference(invitation.recipient_adult_id) ? invitation.recipient_adult_id : "Unavailable",
    ownerCompartmentID: compartmentReference(invitation.compartment_id) ? invitation.compartment_id : "Unavailable",
    recipientCompartmentID: compartmentReference(viewerCompartmentID) ? viewerCompartmentID : "Unavailable",
    itemID: reference(invitation.item_id) ? invitation.item_id : "Unavailable",
    itemTitle: boundedText(invitation.item_title, 120) ? invitation.item_title : "Unavailable",
    itemVersion: Number.isSafeInteger(invitation.item_version) && Number(invitation.item_version) > 0
      ? Number(invitation.item_version)
      : null,
    itemDigest: typeof invitation.item_content_sha256 === "string" && /^[0-9a-f]{64}$/.test(invitation.item_content_sha256)
      ? invitation.item_content_sha256
      : "Unavailable",
    scope: boundedText(invitation.scope, 128) ? invitation.scope : "Unavailable",
    purpose: boundedText(invitation.purpose, 160) ? invitation.purpose : "Unavailable",
    expiresAt: boundedText(invitation.expires_at, 64) && Number.isFinite(Date.parse(invitation.expires_at))
      ? invitation.expires_at
      : "Unavailable",
    grantID: boundedText(invitation.grant_id, 128) ? invitation.grant_id : "None",
    grantState: "none",
  } : { ...blankDetails, recipientCompartmentID: compartmentReference(viewerCompartmentID) ? viewerCompartmentID : "Unavailable" };

  if (invitation && adultReference(viewerAdultID) && invitation.recipient_adult_id !== viewerAdultID) {
    blockers.push("The current adult is not the exact invitation recipient. No other adult's compartment is available in this review.");
  }
  if (invitation && adultReference(invitation.sharer_adult_id) && invitation.sharer_adult_id === invitation.recipient_adult_id) {
    blockers.push("The requester and recipient are the same adult; two-adult review requires distinct adult identities.");
  }
  if (invitation && adultReference(viewerAdultID) && invitation.sharer_adult_id === viewerAdultID) {
    blockers.push("The sharer and current recipient are the same adult; this invitation does not cross two distinct compartments.");
  }
  if (invitation && compartmentReference(viewerCompartmentID) && invitation.compartment_id === viewerCompartmentID) {
    blockers.push("The owner and recipient compartment references are the same. A cross-compartment review is required.");
  }
  if (invitation && (!reference(invitation.id) || !adultReference(invitation.sharer_adult_id) ||
    !adultReference(invitation.recipient_adult_id) || !compartmentReference(invitation.compartment_id) ||
    !reference(invitation.item_id) || !boundedText(invitation.item_title, 120) ||
    !Number.isSafeInteger(invitation.item_version) || Number(invitation.item_version) < 1 ||
    typeof invitation.item_content_sha256 !== "string" || !/^[0-9a-f]{64}$/.test(invitation.item_content_sha256) ||
    !boundedText(invitation.purpose, 160) || !Number.isFinite(Date.parse(String(invitation.expires_at ?? ""))))) {
    blockers.push("The invitation is missing exact item version, digest, purpose, identity, or expiry metadata.");
  }
  if (invitation && invitation.scope !== familySharingItemReadScope) {
    blockers.push("Only the exact one-item read scope can be reviewed here; broader or changed scopes are blocked.");
  }
  if (invitation && invitation.state === "stale") {
    blockers.push("The sharer’s item changed after this invitation. Review a new exact invitation before continuing.");
  } else if (invitation && invitation.state === "expired") {
    blockers.push("This invitation expired. No grant may be accepted from this invitation.");
  } else if (invitation && ["declined", "cancelled"].includes(String(invitation.state))) {
    blockers.push("This invitation has ended and cannot create a grant.");
  } else if (invitation && !["pending", "accepted"].includes(String(invitation.state))) {
    blockers.push("The invitation state is unsupported; refresh the current recipient overview.");
  }

  const incomingGrants = Array.isArray(overview?.incoming_grants) ? overview.incoming_grants : [];
  const grantRecords = incomingGrants.map(asRecord).filter((candidate): candidate is Record<string, unknown> =>
    candidate !== null && invitation !== undefined && candidate.invitation_id === invitation.id);
  let grant: FamilySharingGrant | undefined;
  if (grantRecords.length === 1) {
    const candidate = grantRecords[0];
    if (candidate) {
      details.grantID = boundedText(candidate.id, 128) ? candidate.id : "Unavailable";
      details.grantState = boundedText(candidate.state, 32) ? candidate.state : "unknown";
      grant = candidate as unknown as FamilySharingGrant;
    }
  }
  if (invitation?.state === "pending" && (grantRecords.length !== 0 || invitation.grant_id)) {
    blockers.push("The pending invitation has a contradictory grant record. Refresh; no permission is assumed.");
  }
  if (invitation?.state === "accepted") {
    if (grantRecords.length !== 1 || !grant) {
      blockers.push("The accepted invitation does not have one exact recipient grant receipt.");
    } else if (grant.state !== "active") {
      blockers.push(`The linked grant is ${grant.state}; future BHG reads are blocked.`);
    } else if (!familyInvitationMatchesGrant(invitation as unknown as FamilySharingInvitation, grant)) {
      blockers.push("The grant receipt does not match this invitation’s exact recipient, compartment, item, scope, purpose, and expiry.");
    }
  }

  let state: ExactFamilyShareReviewAssessment["state"] = "blocked";
  if (blockers.length === 0 && invitation?.state === "pending") state = "reviewable";
  if (blockers.length === 0 && invitation?.state === "accepted" && grant?.state === "active") state = "active_permission";
  const key = state === "blocked" && overviewRevision === null ? null :
    overview && state !== "blocked" ? reviewKey(overview, details) : null;
  return { state, overviewRevision, details, blockers, reviewKey: key };
}

export function recordFamilyShareReviewLocally(
  assessment: ExactFamilyShareReviewAssessment,
  confirmedExactReview: boolean,
): FamilyShareLocalReviewReceipt | null {
  if (!confirmedExactReview || assessment.state === "blocked" || !assessment.reviewKey ||
    assessment.details.itemDigest === "Unavailable" || assessment.details.invitationID === "Unavailable" ||
    assessment.details.recipientAdultID === "Unavailable" || assessment.details.itemID === "Unavailable" ||
    assessment.details.itemVersion === null ||
    assessment.details.scope !== familySharingItemReadScope) return null;
  return {
    status: "reviewed_locally",
    review_key: assessment.reviewKey,
    invitation_id: assessment.details.invitationID,
    reviewer_adult_id: assessment.details.recipientAdultID,
    recipient_compartment_id: assessment.details.recipientCompartmentID,
    item_id: assessment.details.itemID,
    item_version: assessment.details.itemVersion,
    item_sha256: assessment.details.itemDigest,
    scope: assessment.details.scope,
    ...(assessment.details.grantID !== "None" && assessment.details.grantID !== "Unavailable"
      ? { grant_id: assessment.details.grantID }
      : {}),
  };
}

export async function loadExactFamilyShareReview(
  invitationID: string,
  fetcher: FetchLike = fetch,
): Promise<ExactFamilyShareReviewAssessment> {
  const overview = await loadFamilySharingOverview(fetcher);
  return assessExactFamilyShareReview(overview, invitationID);
}

export function ExactFamilyShareReviewCard({
  assessment,
  confirmed,
  reviewed,
  busy,
  onConfirm,
  onRecordReview,
}: {
  assessment: ExactFamilyShareReviewAssessment;
  confirmed: boolean;
  reviewed: boolean;
  busy: boolean;
  onConfirm: (checked: boolean) => void;
  onRecordReview: () => void;
}) {
  const canReview = assessment.state !== "blocked" && Boolean(assessment.reviewKey);
  const { details } = assessment;
  return <article className="family-share-review" aria-label="Exact-item family-sharing review">
    <header className="family-share-review__header">
      <span className="family-share-review__eyebrow">Synthetic recipient review</span>
      <h3>Review one exact family permission</h3>
      <p>This view shows invitation metadata from the current recipient overview. It does not accept an invitation, create a grant, or read item wording.</p>
    </header>
    <p className={`family-share-review__state is-${assessment.state}`} role={assessment.state === "blocked" ? "alert" : "status"}>
      {assessment.state === "blocked"
        ? "Blocked · no permission change"
        : assessment.state === "active_permission"
          ? "Active exact grant · local review only"
          : "Pending exact invitation · review only"}
    </p>
    <dl>
      <div><dt>Current recipient</dt><dd>{details.recipientAdultID}</dd></div>
      <div><dt>Recipient compartment</dt><dd>{details.recipientCompartmentID}</dd></div>
      <div><dt>Sharer</dt><dd>{details.sharerAdultID}</dd></div>
      <div><dt>Owner compartment</dt><dd>{details.ownerCompartmentID}</dd></div>
      <div><dt>Invitation</dt><dd>{details.invitationID} · {details.invitationState}</dd></div>
      <div><dt>Exact item</dt><dd>{details.itemTitle} · {details.itemID}</dd></div>
      <div><dt>Item version</dt><dd>{details.itemVersion ?? "Unavailable"}</dd></div>
      <div><dt>Item digest</dt><dd><code>{details.itemDigest}</code></dd></div>
      <div><dt>Scope</dt><dd>{details.scope}</dd></div>
      <div><dt>Purpose</dt><dd>{details.purpose}</dd></div>
      <div><dt>Expires</dt><dd>{details.expiresAt}</dd></div>
      <div><dt>Grant</dt><dd>{details.grantID} · {details.grantState}</dd></div>
      <div><dt>Overview revision</dt><dd>{assessment.overviewRevision ?? "Unavailable"}</dd></div>
    </dl>
    {assessment.blockers.length > 0 && <ul className="family-share-review__blockers">{assessment.blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}</ul>}
    {canReview && <>
      <label className="family-share-review__confirm">
        <input type="checkbox" checked={confirmed} disabled={busy || reviewed} onChange={(event: ChangeEvent<HTMLInputElement>) => onConfirm(event.target.checked)} />
        <span>I reviewed the distinct adults, both compartment references, exact item version and digest, purpose, scope, expiry, and current service state.</span>
      </label>
      <button type="button" disabled={busy || reviewed || !confirmed} onClick={onRecordReview}>
        {busy ? "Recording local review…" : reviewed ? "Reviewed locally" : "Record review locally"}
      </button>
    </>}
    {reviewed && <p className="family-share-review__receipt" role="status">Exact scope review recorded in this component session only. No invitation was accepted, no grant was created or changed, and no item content was read.</p>}
    {assessment.blockers.length > 0 && <p className="family-share-review__next">Refresh the recipient overview or ask the sharer for a new exact invitation. This component does not retry or widen access.</p>}
    <p className="family-share-review__boundary">The data and identities are synthetic and session-scoped. The overview state is a point-in-time response; the existing service must recheck current identity, item, expiry, and revocation before any read or acceptance.</p>
  </article>;
}

export function FamilyShareExactItemReviewPreview({ invitationID, fetcher = fetch }: {
  invitationID: string;
  fetcher?: FetchLike;
}) {
  const [assessment, setAssessment] = useState<ExactFamilyShareReviewAssessment | null>(null);
  const [phase, setPhase] = useState<"loading" | "ready" | "blocked">("loading");
  const [confirmed, setConfirmed] = useState(false);
  const [reviewedKey, setReviewedKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const requestSequence = useRef(0);

  async function refresh() {
    const requestID = ++requestSequence.current;
    if (!/^finvite-[a-zA-Z0-9_-]{1,80}$/.test(invitationID)) {
      setAssessment(assessExactFamilyShareReview(null, invitationID));
      setPhase("blocked");
      setError("");
      setConfirmed(false);
      setReviewedKey("");
      setBusy(false);
      return;
    }
    setBusy(true);
    setError("");
    setConfirmed(false);
    setReviewedKey("");
    try {
      const current = await loadExactFamilyShareReview(invitationID, fetcher);
      if (requestID !== requestSequence.current) return;
      setAssessment(current);
      setPhase(current.state === "blocked" ? "blocked" : "ready");
    } catch (cause) {
      if (requestID !== requestSequence.current) return;
      setAssessment(assessExactFamilyShareReview(null, invitationID));
      setPhase("blocked");
      setError(cause instanceof Error ? cause.message : "The current recipient overview is unavailable.");
    } finally {
      if (requestID === requestSequence.current) setBusy(false);
    }
  }

  useEffect(() => {
    void refresh();
    return () => { requestSequence.current += 1; };
  }, [invitationID, fetcher]);

  const reviewed = Boolean(assessment?.reviewKey && reviewedKey === assessment.reviewKey);

  function recordReview() {
    if (!assessment) return;
    const receipt = recordFamilyShareReviewLocally(assessment, confirmed);
    if (receipt) setReviewedKey(receipt.review_key);
  }

  return <section className="family-share-review__consumer" aria-label="Family share recipient review preview">
    {phase === "loading" && <p role="status">Loading the current recipient overview…</p>}
    {phase === "blocked" && !assessment && <p role="alert">{error || "The exact invitation cannot be reviewed."}</p>}
    {error && <p className="family-share-review__error" role="alert">{error}</p>}
    {phase !== "loading" && assessment && <>
      <ExactFamilyShareReviewCard
        assessment={assessment}
        confirmed={confirmed}
        reviewed={reviewed}
        busy={busy}
        onConfirm={setConfirmed}
        onRecordReview={recordReview}
      />
      {assessment.state !== "blocked" && <button type="button" className="family-share-review__refresh" onClick={() => void refresh()} disabled={busy}>
        Refresh current recipient state
      </button>}
    </>}
    {phase === "blocked" && assessment && <button type="button" className="family-share-review__refresh" onClick={() => void refresh()} disabled={busy}>
      Refresh current recipient state
    </button>}
  </section>;
}
