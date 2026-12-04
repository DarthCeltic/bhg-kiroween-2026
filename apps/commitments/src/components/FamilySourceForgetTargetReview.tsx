import {
  familyItemHasExactSourceCitation,
  isReviewedFamilyItemCurrent,
} from "./FamilySharingPanel";
import type { FamilySharingItem, FamilySharingOverview } from "./FamilySharingPanel";
import type {
  FamilySourceForgetAssessment,
  FamilySourceForgetJourneyClient,
  FamilySourceForgetOwner,
} from "./FamilySourceForgetPanel";

export type FamilySourceForgetTargetReview = {
  adultID: string;
  compartmentID: string;
  familyRevision: number;
  storeID: string;
  storeRevision: number;
  sourceID: string;
  sourceRef: string;
  sourceDigest: string;
  targetItemID: string;
  targetItemVersion: number;
  targetItemDigest: string;
  targetCitationDigest: string;
  siblingItemID: string;
  siblingItemVersion: number;
  siblingSourceID: string;
  siblingSourceRef: string;
  siblingCitationDigest: string;
  revokedGrantID: string;
  recipientAdultID: string;
};

function sameOwnerOverview(overview: FamilySharingOverview, owner: FamilySourceForgetOwner): boolean {
  return overview.adult_id === owner.adultID && overview.compartment_id === owner.compartmentID &&
    overview.revision === owner.familyRevision;
}

function exactCitedItem(item: FamilySharingItem, overview: FamilySharingOverview, itemID: string): boolean {
  return isReviewedFamilyItemCurrent(item, overview.items.find((entry) => entry.id === itemID)) &&
    item.compartment_id === overview.compartment_id && familyItemHasExactSourceCitation(item);
}

/** Read-only review for the single linked target. The source preview remains the write authority. */
export async function reviewFamilySourceForgetTarget(
  journey: FamilySourceForgetJourneyClient,
  owner: FamilySourceForgetOwner,
  assessment: FamilySourceForgetAssessment,
  targetItemID: string,
  siblingItemID: string,
  revokedGrantID: string,
): Promise<FamilySourceForgetTargetReview> {
  const preview = assessment.preview;
  if (!owner.overviewCurrent || assessment.state !== "reviewable" || !preview ||
    preview.adult_id !== owner.adultID || preview.compartment_id !== owner.compartmentID ||
    preview.family_revision !== owner.familyRevision ||
    !/^fitem_[0-9a-f]{32}$/.test(targetItemID) || !/^fitem_[0-9a-f]{32}$/.test(siblingItemID) ||
    targetItemID === siblingItemID || !/^fgrant_[0-9a-f]{32}$/.test(revokedGrantID) ||
    preview.linked_item_ids.length !== 1 || preview.linked_item_ids[0] !== targetItemID ||
    preview.active_grant_ids.length !== 0 || preview.pending_invitation_ids.length !== 0) {
    throw new Error("Review one exact cited target with ended shares and a distinct sibling before this guided source removal. No deletion was sent.");
  }
  const first = await journey.overview();
  if (!sameOwnerOverview(first, owner)) {
    throw new Error("The adult compartment or family revision changed before target review. No item read or deletion was sent.");
  }
  const grant = first.outgoing_grants.find((entry) => entry.id === revokedGrantID &&
    entry.sharer_adult_id === owner.adultID && entry.compartment_id === owner.compartmentID &&
    entry.item_id === targetItemID && entry.scope === "passport.item.read" && entry.state === "revoked" &&
    entry.recipient_adult_id.startsWith("adult-synth-") && entry.recipient_adult_id !== owner.adultID &&
    Number.isFinite(Date.parse(entry.revoked_at ?? "")) &&
    Date.parse(entry.revoked_at!) >= Date.parse(entry.granted_at) &&
    Date.parse(entry.revoked_at!) < Date.parse(entry.expires_at));
  if (!grant || !first.items.some((item) => item.id === targetItemID && item.compartment_id === owner.compartmentID) ||
    !first.items.some((item) => item.id === siblingItemID && item.compartment_id === owner.compartmentID)) {
    throw new Error("The target, sibling, or exact revoked grant is missing from this adult compartment. No deletion was sent.");
  }
  const target = await journey.item(owner.compartmentID, targetItemID);
  const sibling = await journey.item(owner.compartmentID, siblingItemID);
  if (!exactCitedItem(target, first, targetItemID) || !exactCitedItem(sibling, first, siblingItemID) ||
    target.source_id !== preview.source_id || target.source_ref !== preview.source_ref ||
    target.source_sha256 !== preview.source_sha256 ||
    (sibling.source_id === preview.source_id && sibling.source_ref === preview.source_ref)) {
    throw new Error("The target citation does not match the reviewed source or the sibling has no distinct current citation. No deletion was sent.");
  }
  const last = await journey.overview();
  if (!sameOwnerOverview(last, owner) || !exactCitedItem(target, last, targetItemID) ||
    !exactCitedItem(sibling, last, siblingItemID) ||
    !last.outgoing_grants.some((entry) => entry.id === grant.id && entry.item_id === targetItemID &&
      entry.state === "revoked" && entry.recipient_adult_id === grant.recipient_adult_id &&
      entry.revoked_at === grant.revoked_at)) {
    throw new Error("The target, sibling, or revoked grant changed during review. Refresh before removing a source.");
  }
  return {
    adultID: owner.adultID, compartmentID: owner.compartmentID, familyRevision: owner.familyRevision,
    storeID: preview.store_id, storeRevision: preview.store_revision,
    sourceID: preview.source_id, sourceRef: preview.source_ref, sourceDigest: preview.source_sha256,
    targetItemID, targetItemVersion: target.version, targetItemDigest: target.content_sha256,
    targetCitationDigest: target.citation_sha256!, siblingItemID, siblingItemVersion: sibling.version,
    siblingSourceID: sibling.source_id!, siblingSourceRef: sibling.source_ref!,
    siblingCitationDigest: sibling.citation_sha256!, revokedGrantID: grant.id,
    recipientAdultID: grant.recipient_adult_id,
  };
}

export function familySourceForgetTargetReviewMatches(
  review: FamilySourceForgetTargetReview, owner: FamilySourceForgetOwner,
  assessment: FamilySourceForgetAssessment,
): boolean {
  const preview = assessment.preview;
  return Boolean(owner.overviewCurrent && preview && assessment.state === "reviewable" &&
    review.adultID === owner.adultID && review.compartmentID === owner.compartmentID &&
    review.familyRevision === owner.familyRevision && preview.family_revision === review.familyRevision &&
    preview.store_id === review.storeID && preview.store_revision === review.storeRevision &&
    preview.source_id === review.sourceID && preview.source_ref === review.sourceRef &&
    preview.source_sha256 === review.sourceDigest && preview.linked_item_ids.length === 1 &&
    preview.linked_item_ids[0] === review.targetItemID &&
    preview.active_grant_ids.length === 0 && preview.pending_invitation_ids.length === 0);
}

export function FamilySourceForgetTargetReviewCard({ review, owner, assessment }: {
  review: FamilySourceForgetTargetReview;
  owner: FamilySourceForgetOwner;
  assessment: FamilySourceForgetAssessment;
}) {
  if (!familySourceForgetTargetReviewMatches(review, owner, assessment)) {
    return <p role="alert">The exact cited-target review is stale. Review the current source and item again.</p>;
  }
  return <section className="family-sharing__entry" aria-label="Exact cited target reviewed before source removal">
    <strong>One cited target and independent sibling reviewed</strong>
    <p>Target item <code>{review.targetItemID}</code> v{review.targetItemVersion}, item digest <code>{review.targetItemDigest}</code>, citation digest <code>{review.targetCitationDigest}</code>.</p>
    <p>Its exact source <code>{review.sourceID}</code> and reference <code>{review.sourceRef}</code>, source digest <code>{review.sourceDigest}</code>, are the only source row selected for removal. The target item body and citation metadata remain in the protected snapshot.</p>
    <p>Private sibling item <code>{review.siblingItemID}</code> v{review.siblingItemVersion} cites separate source <code>{review.siblingSourceID}</code> and reference <code>{review.siblingSourceRef}</code>, citation digest <code>{review.siblingCitationDigest}</code>. Its source is outside this exact removal.</p>
    <p>Grant <code>{review.revokedGrantID}</code> for synthetic recipient <code>{review.recipientAdultID}</code> is revoked. Verify current read denial from that recipient's separate authenticated Family session after removal.</p>
    <p>This review is scoped to the active synthetic store. Recipient-held copies and backups are not erased; secure erasure is not claimed.</p>
  </section>;
}
