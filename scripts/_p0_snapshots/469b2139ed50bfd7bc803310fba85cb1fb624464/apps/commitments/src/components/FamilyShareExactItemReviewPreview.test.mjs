import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let preview;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  preview = await vite.ssrLoadModule("/src/components/FamilyShareExactItemReviewPreview.tsx");
});

after(async () => {
  await vite?.close();
});

const contract = "bhg.family-sharing.v1";
const scope = "passport.item.read";

function invitation(overrides = {}) {
  return {
    id: "finvite-001",
    sharer_adult_id: "adult-synth-owner-a",
    recipient_adult_id: "adult-synth-recipient-b",
    compartment_id: "fcomp-owner-a",
    item_id: "fitem-note-001",
    item_title: "SYNTHETIC_EXACT_ITEM_TITLE",
    item_version: 4,
    item_content_sha256: "a".repeat(64),
    scope,
    purpose: "Review this one synthetic note",
    state: "pending",
    created_at: "2026-11-05T13:00:00Z",
    expires_at: "2026-11-05T14:00:00Z",
    ...overrides,
  };
}

function grant(invite = invitation(), overrides = {}) {
  return {
    id: "fgrant-001",
    invitation_id: invite.id,
    sharer_adult_id: invite.sharer_adult_id,
    recipient_adult_id: invite.recipient_adult_id,
    compartment_id: invite.compartment_id,
    item_id: invite.item_id,
    scope: invite.scope,
    purpose: invite.purpose,
    state: "active",
    granted_at: "2026-11-05T13:01:00Z",
    expires_at: invite.expires_at,
    ...overrides,
  };
}

function overview(invites = [invitation()], grants = [], overrides = {}) {
  return {
    contract_version: contract,
    adult_id: "adult-synth-recipient-b",
    compartment_id: "fcomp-recipient-b",
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified",
    device_pairing: "not_qualified",
    revision: 17,
    sync_cursor: 0,
    items: [],
    devices: [],
    incoming_invitations: invites,
    outgoing_invitations: [],
    incoming_grants: grants,
    outgoing_grants: [],
    ...overrides,
  };
}

function response(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

test("recipient preview reads only current overview and requires explicit local review", async () => {
  const calls = [];
  const current = overview();
  const assessment = await preview.loadExactFamilyShareReview("finvite-001", async (path, init) => {
    calls.push({ path: String(path), init });
    return response(current);
  });
  assert.equal(assessment.state, "reviewable");
  assert.equal(assessment.details.recipientAdultID, current.adult_id);
  assert.equal(assessment.details.recipientCompartmentID, current.compartment_id);
  assert.equal(assessment.details.ownerCompartmentID, "fcomp-owner-a");
  assert.equal(assessment.details.sharerAdultID, "adult-synth-owner-a");
  assert.notEqual(assessment.details.sharerAdultID, assessment.details.recipientAdultID);
  assert.equal(assessment.details.itemVersion, 4);
  assert.equal(assessment.details.itemDigest, "a".repeat(64));
  assert.equal(assessment.details.scope, scope);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/family-sharing/v1/me");
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");

  assert.equal(preview.recordFamilyShareReviewLocally(assessment, false), null, "unchecked review records nothing");
  const receipt = preview.recordFamilyShareReviewLocally(assessment, true);
  assert.deepEqual(receipt, {
    status: "reviewed_locally",
    review_key: assessment.reviewKey,
    invitation_id: "finvite-001",
    reviewer_adult_id: "adult-synth-recipient-b",
    recipient_compartment_id: "fcomp-recipient-b",
    item_id: "fitem-note-001",
    item_version: 4,
    item_sha256: "a".repeat(64),
    scope,
  });
  assert.equal(calls.length, 1, "recording local review does not send an accept, grant, or read request");

  const unreviewedMarkup = renderToStaticMarkup(React.createElement(preview.ExactFamilyShareReviewCard, {
    assessment,
    confirmed: false,
    reviewed: false,
    busy: false,
    onConfirm() {},
    onRecordReview() {},
  }));
  assert.match(unreviewedMarkup, /Current recipient/);
  assert.match(unreviewedMarkup, /adult-synth-owner-a/);
  assert.match(unreviewedMarkup, /adult-synth-recipient-b/);
  assert.match(unreviewedMarkup, /Recipient compartment/);
  assert.match(unreviewedMarkup, /Owner compartment/);
  assert.match(unreviewedMarkup, /Exact item/);
  assert.match(unreviewedMarkup, /SYNTHETIC_EXACT_ITEM_TITLE/);
  assert.match(unreviewedMarkup, /fitem-note-001/);
  assert.match(unreviewedMarkup, new RegExp("a".repeat(64)));
  assert.match(unreviewedMarkup, /Item version/);
  assert.match(unreviewedMarkup, /4<\/dd>/);
  assert.match(unreviewedMarkup, /exact item version and digest/);
  assert.match(unreviewedMarkup, /passport.item.read/);
  assert.match(unreviewedMarkup, /<button type="button" disabled="">Record review locally<\/button>/);
  assert.doesNotMatch(unreviewedMarkup, /Accept exact invitation|Create grant|Read this exact item/);
  assert.match(unreviewedMarkup, /does not accept an invitation, create a grant, or read item wording/);

  const reviewedMarkup = renderToStaticMarkup(React.createElement(preview.ExactFamilyShareReviewCard, {
    assessment,
    confirmed: true,
    reviewed: true,
    busy: false,
    onConfirm() {},
    onRecordReview() {},
  }));
  assert.match(reviewedMarkup, /Exact scope review recorded in this component session only/);
  assert.match(reviewedMarkup, /no grant was created or changed/);
  assert.doesNotMatch(reviewedMarkup, /Accept exact invitation|Create grant/);
});

test("wrong recipient, same compartment, and broader scope are blocked without a local receipt", () => {
  const base = overview();
  const cases = [
    {
      name: "wrong recipient",
      current: overview([invitation({ recipient_adult_id: "adult-synth-other-c" })]),
      expected: /not the exact invitation recipient/,
    },
    {
      name: "same compartment",
      current: overview([invitation({ compartment_id: "fcomp-recipient-b" })]),
      expected: /compartment references are the same/,
    },
    {
      name: "broad scope",
      current: overview([invitation({ scope: "passport.compartment.read" })]),
      expected: /broader or changed scopes are blocked/,
    },
  ];
  for (const testCase of cases) {
    const assessment = preview.assessExactFamilyShareReview(testCase.current, "finvite-001");
    assert.equal(assessment.state, "blocked", testCase.name);
    assert.ok(assessment.blockers.some((blocker) => testCase.expected.test(blocker)), testCase.name);
    assert.equal(preview.recordFamilyShareReviewLocally(assessment, true), null, testCase.name);
    const markup = renderToStaticMarkup(React.createElement(preview.ExactFamilyShareReviewCard, {
      assessment,
      confirmed: true,
      reviewed: false,
      busy: false,
      onConfirm() {},
      onRecordReview() {},
    }));
    assert.match(markup, /Blocked/);
    assert.doesNotMatch(markup, /Record review locally|Accept exact invitation/);
  }
  assert.equal(base.adult_id, "adult-synth-recipient-b");
});

test("same adult cannot act as both requester and recipient even with different compartments", () => {
  const sameAdult = invitation({ sharer_adult_id: "adult-synth-recipient-b" });
  const current = overview([sameAdult]);
  const assessment = preview.assessExactFamilyShareReview(current, sameAdult.id);
  assert.equal(assessment.state, "blocked");
  assert.ok(assessment.blockers.some((blocker) => /requester and recipient are the same adult/.test(blocker)));
  assert.equal(assessment.details.ownerCompartmentID, "fcomp-owner-a");
  assert.equal(assessment.details.recipientCompartmentID, "fcomp-recipient-b");
  assert.equal(preview.recordFamilyShareReviewLocally(assessment, true), null);
  const markup = renderToStaticMarkup(React.createElement(preview.ExactFamilyShareReviewCard, {
    assessment,
    confirmed: true,
    reviewed: false,
    busy: false,
    onConfirm() {},
    onRecordReview() {},
  }));
  assert.match(markup, /Blocked/);
  assert.doesNotMatch(markup, /Record review locally/);
});

test("missing item version is visible and blocks an otherwise valid invitation", () => {
  const current = overview([invitation({ item_version: undefined })]);
  const assessment = preview.assessExactFamilyShareReview(current, "finvite-001");
  assert.equal(assessment.state, "blocked");
  assert.equal(assessment.details.itemVersion, null);
  assert.ok(assessment.blockers.some((blocker) => /missing exact item version/.test(blocker)));
  assert.equal(preview.recordFamilyShareReviewLocally(assessment, true), null);
  const markup = renderToStaticMarkup(React.createElement(preview.ExactFamilyShareReviewCard, {
    assessment,
    confirmed: true,
    reviewed: false,
    busy: false,
    onConfirm() {},
    onRecordReview() {},
  }));
  assert.match(markup, /Item version<\/dt><dd>Unavailable/);
  assert.match(markup, /Blocked/);
  assert.doesNotMatch(markup, /Record review locally/);
});

test("local review key and receipt are bound to the exact item version and digest", () => {
  const first = preview.assessExactFamilyShareReview(overview(), "finvite-001");
  const changedVersion = preview.assessExactFamilyShareReview(
    overview([invitation({ item_version: 5 })]),
    "finvite-001",
  );
  assert.equal(first.state, "reviewable");
  assert.equal(changedVersion.state, "reviewable");
  assert.notEqual(first.reviewKey, changedVersion.reviewKey);
  const receipt = preview.recordFamilyShareReviewLocally(first, true);
  assert.equal(receipt.item_version, 4);
  assert.equal(receipt.item_sha256, "a".repeat(64));
});

test("stale and expired invitations remain blocked even when their scope metadata is intact", () => {
  for (const state of ["stale", "expired", "declined", "cancelled"]) {
    const current = overview([invitation({ state })]);
    const assessment = preview.assessExactFamilyShareReview(current, "finvite-001");
    assert.equal(assessment.state, "blocked", state);
    assert.equal(preview.recordFamilyShareReviewLocally(assessment, true), null, state);
    const markup = renderToStaticMarkup(React.createElement(preview.ExactFamilyShareReviewCard, {
      assessment,
      confirmed: true,
      reviewed: false,
      busy: false,
      onConfirm() {},
      onRecordReview() {},
    }));
    assert.match(markup, /Blocked/);
    assert.doesNotMatch(markup, /Record review locally|Accept exact invitation/);
  }
});

test("revoked, expired, and mismatched accepted grants block exact-item review", () => {
  const accepted = invitation({ state: "accepted", grant_id: "fgrant-001" });
  for (const grantState of ["revoked", "expired", "surrendered"]) {
    const current = overview([accepted], [grant(accepted, { state: grantState })]);
    const assessment = preview.assessExactFamilyShareReview(current, accepted.id);
    assert.equal(assessment.state, "blocked", grantState);
    assert.ok(assessment.blockers.some((blocker) => blocker.includes(`linked grant is ${grantState}`)));
    assert.equal(preview.recordFamilyShareReviewLocally(assessment, true), null, grantState);
  }

  const mismatched = overview([accepted], [grant(accepted, { recipient_adult_id: "adult-synth-other-c" })]);
  const assessment = preview.assessExactFamilyShareReview(mismatched, accepted.id);
  assert.equal(assessment.state, "blocked");
  assert.ok(assessment.blockers.some((blocker) => /does not match this invitation/.test(blocker)));
});

test("a current accepted exact grant is reviewable as metadata only", () => {
  const accepted = invitation({ state: "accepted", grant_id: "fgrant-001" });
  const current = overview([accepted], [grant(accepted)]);
  const assessment = preview.assessExactFamilyShareReview(current, accepted.id);
  assert.equal(assessment.state, "active_permission");
  assert.equal(assessment.details.grantState, "active");
  assert.equal(assessment.details.grantID, "fgrant-001");
  assert.ok(preview.recordFamilyShareReviewLocally(assessment, true));
});

test("the standalone consumer refreshes an invitation through the read-only overview route", () => {
  const html = renderToStaticMarkup(React.createElement(preview.FamilyShareExactItemReviewPreview, {
    invitationID: "finvite-001",
    fetcher: async () => response(overview()),
  }));
  assert.match(html, /Loading the current recipient overview/);
  assert.doesNotMatch(html, /Accept exact invitation|Create grant|POST/);
});
