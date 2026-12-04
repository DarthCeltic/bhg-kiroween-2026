import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panelModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/src/WatchCorrectionDraftPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const assertion = {
  assertion_id: "assertion-current-01",
  source_id: "source-baseline",
  source_sha256: "a".repeat(64),
  predicate: "payment_due_date",
  version: 3,
  path: ["source-baseline", "source-comparison"],
  quote_status: "available",
  potentially_affected: true,
};

function makeImpact(overrides = {}) {
  return {
    baseline: { id: "source-baseline", sha256: "a".repeat(64) },
    comparison: { id: "source-comparison", sha256: "b".repeat(64) },
    comparison_path: ["source-baseline", "source-comparison"],
    content_status: "changed",
    comparison_lineage_status: "declared",
    complete: true,
    blockers: [],
    affected_assertions: [assertion],
    lineage_verified: false,
    semantic_impact_assessed: false,
    source_text_included: false,
    provider_writes_enabled: false,
    proposal_only: true,
    ...overrides,
  };
}

function makeDraft(overrides = {}) {
  return {
    id: "draft-session-01",
    status: "pending_owner_review",
    created_at: "2026-11-03T12:00:00.000Z",
    session_only: true,
    proposal_only: true,
    proposed_wording: "Payment is due within ten days.",
    baseline: { id: "source-baseline", sha256: "a".repeat(64) },
    comparison: { id: "source-comparison", sha256: "b".repeat(64) },
    lineage_history_sha256: "d".repeat(64),
    assertion_id: "assertion-current-01",
    assertion_version: 3,
    assertion_sha256: "f".repeat(64),
    assertion_source_id: "source-baseline",
    assertion_source_sha256: "a".repeat(64),
    assertion_path: ["source-baseline", "source-comparison"],
    comparison_path: ["source-baseline", "source-comparison"],
    evidence_anchor: {
      source_id: "source-comparison",
      source_sha256: "b".repeat(64),
      start_byte: 19,
      byte_length: 21,
      quote_sha256: "c".repeat(64),
    },
    source_text_included: false,
    evidence_quote_included: false,
    lineage_verified: false,
    semantic_support_assessed: false,
    accepted_assertion_changed: false,
    approvals_invalidated: false,
    send_authorized: false,
    provider_writes_enabled: false,
    ...overrides,
  };
}

function renderPanel(props) {
  return renderToStaticMarkup(React.createElement(panelModule.default, props));
}

test("redacted draft display omits source and quote content and keeps the proposal-only boundary", () => {
  const safe = panelModule.readSafeCorrectionDraft(makeDraft());
  assert.ok(safe);
  const html = renderToStaticMarkup(React.createElement(panelModule.WatchCorrectionDraftCard, { draft: safe }));
  assert.match(html, /Payment is due within ten days\./);
  assert.match(html, /Quote content is not returned\./);
  assert.match(html, /Owner review required \/ proposal only \/ session only \/ no accepted assertion change \/ no approval invalidation \/ no send/);
  assert.match(html, /Source pair: source-baseline \/ SHA-256 a{64} → source-comparison \/ SHA-256 b{64}/);
  assert.match(html, /Assertion assertion-current-01 v3 \/ source source-baseline \/ SHA-256 a{64}/);
  assert.match(html, /Owner-declared path: source-baseline &gt; source-comparison/);
  assert.match(html, /Lineage history SHA-256 d{64}/);
  assert.match(html, /Quote anchor: source-comparison \/ SHA-256 b{64} \/ byte 19, 21 bytes \/ quote SHA-256 c{64}/);
  assert.doesNotMatch(html, /the exact comparison quote/);
  assert.equal(panelModule.readSafeCorrectionDraft(makeDraft({ quote: "the exact comparison quote" })), null);
  assert.equal(panelModule.readSafeCorrectionDraft(makeDraft({ source_text: "private source material" })), null);
  assert.equal(panelModule.readSafeCorrectionDraft(makeDraft({ status: "unexpected" })), null);
  assert.equal(panelModule.readSafeCorrectionDraft(makeDraft({ lineage_history_sha256: "invalid" })), null);
  assert.equal(panelModule.readSafeCorrectionDraft(makeDraft({ lineage_history_sha256: undefined })), null);
});

test("owner-verification unavailable state hides the protected builder and draft content", () => {
  const html = renderPanel({ impact: makeImpact(), sensitiveAuthorizationAvailable: false });
  assert.match(html, /Session owner authorization is unavailable/);
  assert.match(html, /Complete the configured owner-verification flow/);
  assert.match(html, /protected session proposal list remains hidden until owner verification is available/);
  assert.doesNotMatch(html, /No correction proposals are saved in this BHG session/);
  assert.doesNotMatch(html, /Create session proposal/);
  assert.doesNotMatch(html, /Choose a current impact reference/);

  const controller = new AbortController();
  assert.equal(panelModule.canApplyDraftResponse(controller, controller, false), false);
});

test("incomplete and unavailable lineage states explain the blocker without enabling proposal creation", () => {
  const incomplete = renderPanel({
    impact: makeImpact({ complete: false, blockers: ["comparison text was truncated"] }),
    sensitiveAuthorizationAvailable: true,
  });
  assert.match(incomplete, /impact review is incomplete\. comparison text was truncated/);
  assert.doesNotMatch(incomplete, /Create session proposal/);

  const unlinked = renderPanel({
    impact: makeImpact({ comparison_lineage_status: "not_declared" }),
    sensitiveAuthorizationAvailable: true,
  });
  assert.match(unlinked, /not linked by a complete owner-declared path/);

  const unassessable = renderPanel({
    impact: makeImpact({ comparison_lineage_status: "unassessable" }),
    sensitiveAuthorizationAvailable: true,
  });
  assert.match(unassessable, /could not be assessed from the available source data/);
  assert.doesNotMatch(unassessable, /not linked by a complete owner-declared path/);

  assert.equal(panelModule.eligibleCorrectionAssertions(makeImpact({
    affected_assertions: [{ ...assertion, path: ["source-baseline", "sibling", "leaf"] }],
  })).length, 0);
  assert.equal(panelModule.eligibleCorrectionAssertions(makeImpact({
    affected_assertions: [{ ...assertion, path: ["source-baseline"] }],
  })).length, 1);
  assert.equal(panelModule.eligibleCorrectionAssertions(makeImpact()).length, 1);
  assert.equal(panelModule.hasExactComparisonPath(makeImpact()), true);
  assert.equal(panelModule.hasExactComparisonPath(makeImpact({ comparison_path: undefined })), false);
  assert.equal(panelModule.hasExactComparisonPath(makeImpact({ comparison_path: ["source-baseline", "source-baseline", "source-comparison"] })), false);
});

test("missing exact comparison path fails closed until the current lineage is supplied", () => {
  const html = renderPanel({
    impact: makeImpact({ comparison_path: undefined }),
    sensitiveAuthorizationAvailable: true,
  });
  assert.match(html, /exact owner-declared path for this source pair is unavailable or invalid/);
  assert.doesNotMatch(html, /Create session proposal/);
  assert.match(html, /proposal list stays hidden until an exact, complete source-pair and lineage review is available/);
  assert.doesNotMatch(html, /No correction proposals are saved for this exact source and assertion review/);
  assert.equal(panelModule.draftMatchesCorrectionReview(panelModule.readSafeCorrectionDraft(makeDraft()), makeImpact({ comparison_path: undefined })), false);
});

test("stale draft and conflict errors tell the owner how to recover", () => {
  const stale = panelModule.readSafeCorrectionDraft(makeDraft({
    status: "stale",
    stale_reason: "evidence_anchor_changed_or_ambiguous",
  }));
  assert.ok(stale);
  const html = renderToStaticMarkup(React.createElement(panelModule.WatchCorrectionDraftCard, { draft: stale }));
  assert.match(html, /Needs refreshed review/);
  assert.match(html, /selected quote changed or is no longer unique/);
  assert.match(html, /no accepted assertion change \/ no approval invalidation \/ no send/);

  assert.match(panelModule.correctionDraftErrorMessage("The comparison changed.", 409), /Refresh the impact preview/);
  assert.match(panelModule.correctionDraftErrorMessage("The quote was ambiguous.", 422), /Select a unique exact quote/);
  assert.match(panelModule.correctionDraftErrorMessage("Service unavailable.", 503), /no external send was attempted/);

  const lineageStale = panelModule.readSafeCorrectionDraft(makeDraft({
    status: "stale",
    stale_reason: "lineage_history_changed",
  }));
  assert.ok(lineageStale);
  const lineageHtml = renderToStaticMarkup(React.createElement(panelModule.WatchCorrectionDraftCard, { draft: lineageStale }));
  assert.match(lineageHtml, /lineage history changed after this proposal was made/);

  const controller = new AbortController();
  assert.equal(panelModule.canApplyDraftResponse(controller, controller, true), true);
  controller.abort();
  assert.equal(panelModule.canApplyDraftResponse(controller, controller, true), false);
  assert.equal(panelModule.canApplyDraftResponse(new AbortController(), null, true), false);
});

test("correction proposal wording is owner-editable and cannot be accepted or sent from this panel", () => {
  const html = renderPanel({ impact: makeImpact(), sensitiveAuthorizationAvailable: true });
  assert.match(html, /<textarea/);
  assert.match(html, /Write the wording you want reviewed\. BHG will not accept it automatically\./);
  assert.match(html, /Create session proposal/);
  assert.match(html, /No accepted assertion or approval changes\. No provider operation or external message is sent\./);
  assert.doesNotMatch(html, />\s*(Accept|Approve|Send)\s*</);
});

test("correction review identity changes with source, lineage, and assertion revisions", () => {
  const base = makeImpact();
  const key = panelModule.correctionReviewKey(base);
  assert.equal(panelModule.correctionReviewKey(makeImpact()), key);
  assert.notEqual(panelModule.correctionReviewKey(makeImpact({
    comparison: { id: "source-comparison-next", sha256: "d".repeat(64) },
  })), key);
  assert.notEqual(panelModule.correctionReviewKey(makeImpact({ comparison_lineage_status: "unassessable" })), key);
  assert.notEqual(panelModule.correctionReviewKey(makeImpact({ comparison_path: ["source-baseline", "lineage-a", "source-comparison"] })), key);
  assert.notEqual(panelModule.correctionReviewKey(makeImpact({
    affected_assertions: [{ ...assertion, version: assertion.version + 1 }],
  })), key);
  assert.notEqual(panelModule.correctionReviewKey(makeImpact({
    affected_assertions: [{ ...assertion, path: ["source-baseline", "new-link", "source-comparison"] }],
  })), key);
});

test("source and draft responses for lineage A are discarded after the review switches to lineage B", async () => {
  const impactA = makeImpact({ comparison_path: ["source-baseline", "lineage-a", "source-comparison"] });
  const impactB = makeImpact({ comparison_path: ["source-baseline", "lineage-b", "source-comparison"] });
  const keyA = panelModule.correctionReviewKey(impactA);
  const keyB = panelModule.correctionReviewKey(impactB);
  assert.notEqual(keyA, keyB);

  const sourceRequestA = new AbortController();
  const draftRequestA = new AbortController();
  let currentKey = keyA;
  let sourceText = "";
  let draftContent = "";
  let resolveSource;
  let resolveDraft;
  const sourcePending = new Promise((resolve) => { resolveSource = resolve; });
  const draftPending = new Promise((resolve) => { resolveDraft = resolve; });
  const sourceApply = sourcePending.then((value) => {
    if (panelModule.canApplyReviewResponse(sourceRequestA, sourceRequestA, true, keyA, currentKey)) sourceText = value;
  });
  const draftApply = draftPending.then((value) => {
    if (panelModule.canApplyReviewResponse(draftRequestA, draftRequestA, true, keyA, currentKey)) draftContent = value;
  });

  // Changing the selected lineage invalidates the current input identity before
  // either A response settles. Abort is best-effort; the exact-key fence is final.
  currentKey = keyB;
  resolveSource("lineage A private source text");
  resolveDraft("lineage A proposal wording");
  await Promise.all([sourceApply, draftApply]);
  assert.equal(sourceText, "");
  assert.equal(draftContent, "");
  assert.equal(panelModule.hasCurrentCorrectionReviewData(keyA, currentKey), false);
  assert.equal(panelModule.correctionReviewReadyForCreate(keyA, keyA, currentKey), false);
  assert.equal(panelModule.correctionReviewReadyForCreate(keyB, keyA, currentKey), false);
  assert.equal(panelModule.correctionReviewReadyForCreate(keyB, keyB, currentKey), true);

  const sourceRequestB = new AbortController();
  assert.equal(panelModule.canApplyReviewResponse(sourceRequestB, sourceRequestB, true, keyB, currentKey), true);
  assert.equal(panelModule.canApplyDraftResponse(sourceRequestB, sourceRequestB, true), true);
  sourceRequestB.abort();
  assert.equal(panelModule.canApplyReviewResponse(sourceRequestB, sourceRequestB, true, keyB, currentKey), false);
});

test("pending source and draft responses for comparison A stay hidden after switching to comparison B, then recover on B", async () => {
  const impactA = makeImpact();
  const impactB = makeImpact({
    comparison: { id: "source-comparison-next", sha256: "d".repeat(64) },
    comparison_path: ["source-baseline", "source-comparison-next"],
    affected_assertions: [{ ...assertion, path: ["source-baseline", "source-comparison-next"] }],
  });
  const keyA = panelModule.correctionReviewKey(impactA);
  const keyB = panelModule.correctionReviewKey(impactB);
  assert.notEqual(keyA, keyB);

  const requestA = new AbortController();
  const sourceRequestA = new AbortController();
  let currentImpact = impactA;
  let currentKey = keyA;
  let sourceText = "Comparison A source already shown";
  let sourceDataKey = keyA;
  let sourceError = "";
  const draftA = panelModule.readSafeCorrectionDraft(makeDraft());
  assert.ok(draftA);
  let drafts = [draftA];
  let draftsDataKey = keyA;
  let draftsError = "";
  const formDataKey = keyA;
  let resolveDraftA;
  let rejectSourceA;
  const draftAResponse = new Promise((resolve) => { resolveDraftA = resolve; });
  const sourceAResponse = new Promise((_, reject) => { rejectSourceA = reject; });

  const applyDraftA = draftAResponse.then((payload) => {
    if (!panelModule.canApplyReviewResponse(requestA, requestA, true, keyA, currentKey)) return;
    const safe = panelModule.readSafeCorrectionDraft(payload);
    if (safe && panelModule.draftMatchesCorrectionReview(safe, currentImpact)) drafts = [safe];
  }).catch((cause) => {
    if (panelModule.canApplyReviewResponse(requestA, requestA, true, keyA, currentKey)) draftsError = cause.message;
  });
  const applySourceA = sourceAResponse.then((value) => {
    if (!panelModule.canApplyReviewResponse(sourceRequestA, sourceRequestA, true, keyA, currentKey)) return;
    sourceText = value;
    sourceDataKey = keyA;
  }).catch((cause) => {
    if (panelModule.canApplyReviewResponse(sourceRequestA, sourceRequestA, true, keyA, currentKey)) sourceError = cause.message;
  });

  // A new comparison selection changes the review identity synchronously.
  // Existing A state is hidden before the new source or impact request settles.
  currentImpact = impactB;
  currentKey = keyB;
  const visibleSource = () => panelModule.hasCurrentCorrectionReviewData(sourceDataKey, currentKey) ? sourceText : null;
  const visibleDrafts = () => panelModule.hasCurrentCorrectionReviewData(draftsDataKey, currentKey)
    ? drafts.filter((draft) => panelModule.draftMatchesCorrectionReview(draft, currentImpact))
    : [];
  assert.equal(visibleSource(), null);
  assert.deepEqual(visibleDrafts(), []);
  assert.equal(panelModule.hasCurrentCorrectionReviewData(formDataKey, currentKey), false);
  assert.equal(panelModule.correctionReviewReadyForCreate(formDataKey, sourceDataKey, currentKey), false);

  // Simulate requests that ignore abort: a stale A list success and a stale
  // source error must not replace state or surface against the selected B pair.
  resolveDraftA(makeDraft());
  rejectSourceA(new Error("Comparison A source request failed"));
  await Promise.all([applyDraftA, applySourceA]);
  assert.equal(visibleSource(), null);
  assert.deepEqual(visibleDrafts(), []);
  assert.equal(sourceError, "");
  assert.equal(draftsError, "");
  assert.equal(panelModule.correctionReviewReadyForCreate(formDataKey, sourceDataKey, currentKey), false);

  // Current B responses recover the panel, while the prior A draft remains
  // mismatched by its exact comparison and path binding.
  const requestB = new AbortController();
  const draftB = panelModule.readSafeCorrectionDraft(makeDraft({
    comparison: impactB.comparison,
    comparison_path: impactB.comparison_path,
    assertion_path: impactB.affected_assertions[0].path,
    evidence_anchor: {
      source_id: impactB.comparison.id,
      source_sha256: impactB.comparison.sha256,
      start_byte: 22,
      byte_length: 18,
      quote_sha256: "e".repeat(64),
    },
  }));
  assert.ok(draftB);
  if (panelModule.canApplyReviewResponse(requestB, requestB, true, keyB, currentKey)) {
    sourceText = "Comparison B source is current";
    sourceDataKey = keyB;
    drafts = [draftB];
    draftsDataKey = keyB;
  }
  assert.equal(visibleSource(), "Comparison B source is current");
  assert.deepEqual(visibleDrafts().map((draft) => draft.id), [draftB.id]);
  assert.equal(panelModule.draftMatchesCorrectionReview(draftA, currentImpact), false);
  assert.equal(panelModule.correctionReviewReadyForCreate(keyB, keyB, currentKey), true);
});

test("session drafts display only for the exact current pair and affected assertion version", () => {
  const impact = makeImpact();
  assert.equal(panelModule.draftMatchesCorrectionReview(panelModule.readSafeCorrectionDraft(makeDraft()), impact), true);
  assert.equal(panelModule.draftMatchesCorrectionReview(panelModule.readSafeCorrectionDraft(makeDraft({
    comparison_path: ["source-baseline", "old-lineage", "source-comparison"],
  })), impact), false);
  assert.equal(panelModule.draftMatchesCorrectionReview(panelModule.readSafeCorrectionDraft(makeDraft({
    comparison: { id: "older-comparison", sha256: "e".repeat(64) },
  })), impact), false);
  assert.equal(panelModule.draftMatchesCorrectionReview(panelModule.readSafeCorrectionDraft(makeDraft({ assertion_version: 2 })), impact), false);
  assert.equal(panelModule.draftMatchesCorrectionReview(panelModule.readSafeCorrectionDraft(makeDraft({
    assertion_path: ["source-baseline", "other-source", "source-comparison"],
  })), impact), false);
});

async function sha256Hex(value) {
  const bytes = typeof value === "string" ? new TextEncoder().encode(value) : new TextEncoder().encode(JSON.stringify(value));
  const digest = await globalThis.crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

async function makeCorrectionReviewOptions(draft, overrides = {}) {
  const wordingDigest = await sha256Hex(draft.proposed_wording);
  const payload = {
    draft_id: draft.id,
    decision: "reject",
    proposed_wording_sha256: wordingDigest,
    effect: "reject proposal only; accepted assertion, history, approvals, and provider state remain unchanged",
  };
  const evidence = {
    baseline: draft.baseline,
    comparison: draft.comparison,
    assertion_id: draft.assertion_id,
    assertion_version: draft.assertion_version,
    assertion_sha256: "f".repeat(64),
    assertion_source_id: draft.assertion_source_id,
    assertion_source_sha256: draft.assertion_source_sha256,
    assertion_path: draft.assertion_path,
    comparison_path: draft.comparison_path,
    lineage_history_sha256: draft.lineage_history_sha256,
    evidence_anchor: draft.evidence_anchor,
  };
  const action = {
    action_id: `watch-correction:${draft.id}:reject`,
    operation: "watch.correction.reject",
    account_identity: `assertion:${draft.assertion_id}`,
    payload_sha256: await sha256Hex(payload),
    evidence_sha256: await sha256Hex(evidence),
    policy_id: "bhg.watch.correction-disposition.v1",
    policy_version: 1,
  };
  return {
    ceremony_id: "challenge-correction-01",
    action,
    action_sha256: await sha256Hex(`BHG-OWNER-ACTION-V1\n${JSON.stringify(action)}`),
    options: { publicKey: { challenge: "AQID" } },
    payload,
    evidence,
    expires_at: new Date(Date.now() + 60_000).toISOString(),
    ...overrides,
  };
}

test("exact rejection options are digest-checked against the source pair, assertion, lineage, anchor and wording", async () => {
  const draft = panelModule.readSafeCorrectionDraft(makeDraft());
  assert.ok(draft);
  const options = await makeCorrectionReviewOptions(draft);
  assert.equal(await panelModule.correctionReviewOptionsMatchDraft(options, draft), true);

  const staleEvidence = structuredClone(options);
  staleEvidence.evidence.evidence_anchor.start_byte += 1;
  assert.equal(await panelModule.correctionReviewOptionsMatchDraft(staleEvidence, draft), false);
  const wrongAction = structuredClone(options);
  wrongAction.action.action_id = "watch-correction:another-draft:reject";
  assert.equal(await panelModule.correctionReviewOptionsMatchDraft(wrongAction, draft), false);
  const expired = await makeCorrectionReviewOptions(draft, { expires_at: new Date(Date.now() - 1_000).toISOString() });
  assert.equal(await panelModule.correctionReviewOptionsMatchDraft(expired, draft), false);
  assert.equal(await panelModule.correctionReviewOptionsMatchDraft(options, { ...draft, proposed_wording: "different proposal" }), false);
});

test("pending proposal offers exact rejection review, blocks acceptance and explains its durable proof gap", () => {
  const draft = panelModule.readSafeCorrectionDraft(makeDraft());
  assert.ok(draft);
  const html = renderToStaticMarkup(React.createElement(panelModule.WatchCorrectionDraftCard, {
    draft,
    sensitiveAuthorizationAvailable: true,
  }));
  assert.match(html, /Review exact rejection/);
  assert.match(html, /Acceptance is unavailable until the evidence service can atomically retain exact owner proof/);
  assert.doesNotMatch(html, />\s*Accept(?: proposal)?\s*</);
  assert.doesNotMatch(html, />\s*Send\s*</);
});

test("rejected proposal requires a complete exact-action receipt and renders session-only outcome", () => {
  const proof = {
    action_sha256: "1".repeat(64),
    challenge_id: "challenge-correction-01",
    credential_sha256: "2".repeat(64),
    verified_at: "2026-11-05T12:00:00.000Z",
    expires_at: "2026-11-05T12:02:00.000Z",
  };
  const rejectedValue = makeDraft({
    status: "rejected",
    review_disposition: "rejected",
    reviewed_at: "2026-11-05T12:01:00.000Z",
    review_action_sha256: proof.action_sha256,
    review_action_evidence: proof,
  });
  const rejected = panelModule.readSafeCorrectionDraft(rejectedValue);
  assert.ok(rejected);
  const html = renderToStaticMarkup(React.createElement(panelModule.WatchCorrectionDraftCard, {
    draft: rejected,
    sensitiveAuthorizationAvailable: true,
  }));
  assert.match(html, /Rejected by owner/);
  assert.match(html, /no accepted assertion, evidence history, approval, or provider state changed/);
  assert.doesNotMatch(html, /Review exact rejection/);
  assert.equal(panelModule.readSafeCorrectionDraft({ ...rejectedValue, review_action_evidence: { ...proof, action_sha256: "3".repeat(64) } }), null);
  assert.equal(panelModule.readSafeCorrectionDraft({ ...rejectedValue, review_action_evidence: undefined }), null);
});

test("rejection response must match the fresh action challenge and exact proposal", async () => {
  const draft = panelModule.readSafeCorrectionDraft(makeDraft());
  assert.ok(draft);
  const options = await makeCorrectionReviewOptions(draft);
  const rejected = makeDraft({
    status: "rejected",
    review_disposition: "rejected",
    reviewed_at: "2026-11-05T12:01:00.000Z",
    review_action_sha256: options.action_sha256,
    review_action_evidence: {
      action_sha256: options.action_sha256,
      challenge_id: options.ceremony_id,
      credential_sha256: "2".repeat(64),
      verified_at: "2026-11-05T12:00:00.000Z",
      expires_at: "2026-11-05T12:02:00.000Z",
    },
  });
  assert.equal(panelModule.rejectedCorrectionResponseMatches(rejected, draft, options), true);
  assert.equal(panelModule.rejectedCorrectionResponseMatches({ ...rejected, id: "other-draft" }, draft, options), false);
  assert.equal(panelModule.rejectedCorrectionResponseMatches({ ...rejected, provider_writes_enabled: true }, draft, options), false);
});

test("exact quote binding uses UTF-8 offsets and rejects malformed, invalid, or ambiguous selections", () => {
  const text = "Préface 🐝 — exact clause; exact clause";
  const start = text.indexOf("exact clause");
  const selected = panelModule.selectExactQuote(text, start, start + "exact clause".length);
  assert.deepEqual(selected, {
    text: "exact clause",
    startByte: new TextEncoder().encode(text.slice(0, start)).length,
    byteLength: new TextEncoder().encode("exact clause").length,
    unique: false,
  });
  assert.equal(panelModule.selectExactQuote(text, text.lastIndexOf("exact clause"), text.length).unique, false);
  assert.equal(panelModule.selectExactQuote(text, -1, 2), null);
  assert.equal(panelModule.selectExactQuote(text, 4, 4), null);
  assert.equal(panelModule.selectExactQuote("bad\ud800text", 0, 3), null);

  const uniqueText = "Préface 🐝 — unique clause";
  const uniqueStart = uniqueText.indexOf("unique clause");
  assert.equal(panelModule.selectExactQuote(uniqueText, uniqueStart, uniqueText.length).unique, true);
});
