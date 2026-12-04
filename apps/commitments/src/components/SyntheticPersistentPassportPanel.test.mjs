import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panel;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panel = await vite.ssrLoadModule("/src/components/SyntheticPersistentPassportPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const retention = "persistent_database_candidate_unqualified";
const recovery = "restart_readback_unqualified";
const vault = "not_qualified";

function sha256(bytes) {
  return createHash("sha256").update(bytes).digest("hex");
}

function sourceFixture() {
  const sourceText = "Synthetic source fixture; it is not a mailbox.";
  const messageText = "Before: café is a selected synthetic passage. After.";
  const quote = "café is a selected synthetic passage";
  const start = new TextEncoder().encode(messageText.slice(0, messageText.indexOf(quote))).byteLength;
  const end = start + new TextEncoder().encode(quote).byteLength;
  return {
    source_id: "synth-passport-001",
    source_ref: "synth-source-ref-001",
    message_ref: "synth-message-ref-001",
    source_text: sourceText,
    message_text: messageText,
    start_byte: start,
    end_byte: end,
  };
}

function provenance(source, reviewState = "owner_reviewed") {
  const sourceBytes = new TextEncoder().encode(source.source_text);
  const messageBytes = new TextEncoder().encode(source.message_text);
  const quoteBytes = messageBytes.slice(source.start_byte, source.end_byte);
  return {
    source_id: source.source_id,
    source_kind: "synthetic",
    source_ref: source.source_ref,
    message_ref: source.message_ref,
    source_sha256: sha256(sourceBytes),
    message_sha256: sha256(messageBytes),
    start_byte: source.start_byte,
    end_byte: source.end_byte,
    quote_sha256: sha256(quoteBytes),
    capture_mode: "owner_selected",
    review_state: reviewState,
  };
}

function item(source, versions = undefined) {
  return {
    id: "ctx-00000000000000000000000000000001",
    kind: "note",
    versions: versions ?? [{
      number: 1,
      title: "SYNTHETIC_TITLE",
      body: "Owner-reviewed synthetic wording.",
      saved_at: "2026-11-04T15:00:00Z",
      provenance: provenance(source),
    }],
  };
}

function listResponse(items = [], revision = 0, labels = {}) {
  return new Response(JSON.stringify({
    items,
    retention,
    recovery,
    vault_qualification: vault,
    ...labels,
  }), {
    status: 200,
    headers: { "Content-Type": "application/json", ETag: `"continuity-test-store-${revision}"` },
  });
}

function jsonResponse(value, status = 200, revision = null) {
  const headers = { "Content-Type": "application/json" };
  if (revision !== null) headers.ETag = `"continuity-test-store-${revision}"`;
  return new Response(JSON.stringify(value), { status, headers });
}

function persistentSnapshot(items = [], revision = 0) {
  return { items, retention, recovery, vault_qualification: vault, etag: `"continuity-test-store-${revision}"` };
}

test("persistent Passport read requires owner route, current ETag, and exact candidate labels", async () => {
  const calls = [];
  const loaded = await panel.loadPersistentSyntheticPassport(async (path, init) => {
    calls.push({ path: String(path), init });
    return listResponse([], 4);
  });
  assert.deepEqual(calls[0].path, "/api/v1/continuity/items");
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(loaded.etag, `"continuity-test-store-4"`);
  assert.equal(loaded.recovery, recovery);

  await assert.rejects(
    panel.loadPersistentSyntheticPassport(async () => listResponse([], 1, { retention: "process_session_only" })),
    /requires the explicitly configured persistent-store candidate/,
  );
  await assert.rejects(
    panel.loadPersistentSyntheticPassport(async () => jsonResponse({ items: "corrupt" })),
    /malformed Passport state/,
  );
  const malformedItem = item(sourceFixture());
  malformedItem.versions[0].provenance.quote_sha256 = "not-a-digest";
  await assert.rejects(
    panel.loadPersistentSyntheticPassport(async () => listResponse([malformedItem], 1)),
    /malformed Passport state/,
  );
  await assert.rejects(
    panel.loadPersistentSyntheticPassport(async () => jsonResponse({ error: "private content" }, 403)),
    /Verify the BHG owner/,
  );
});

test("persistent Passport read locks malformed version lineage before showing saved wording", async () => {
  const source = sourceFixture();
  const first = item(source).versions[0];
  const second = {
    ...first,
    number: 2,
    title: "SYNTHETIC_CORRECTED_TITLE",
    body: "Synthetic corrected wording must stay hidden when its history is corrupt.",
    saved_at: "2026-11-04T15:05:00Z",
    provenance: provenance(source, "owner_corrected"),
  };
  const validHistory = item(source, [first, second]);
  const loaded = await panel.loadPersistentSyntheticPassport(async () => listResponse([validHistory], 2));
  assert.equal(loaded.items[0].versions.length, 2, "the exact contiguous history remains readable");

  const corruptHistories = [
    { name: "version gap", versions: [first, { ...second, number: 3 }] },
    { name: "duplicate version", versions: [first, { ...second, number: 1 }] },
    { name: "out-of-order history", versions: [{ ...first, number: 2 }, { ...second, number: 1 }] },
  ];
  for (const fixture of corruptHistories) {
    await assert.rejects(
      panel.loadPersistentSyntheticPassport(async () => listResponse([item(source, fixture.versions)], 3)),
      /malformed Passport state/,
      fixture.name,
    );
  }

  const blockedMarkup = renderToStaticMarkup(React.createElement(panel.PersistentPassportUnavailableState, {
    error: "BHG returned malformed Passport state. The item list remains locked.",
  }));
  assert.match(blockedMarkup, /Passport is unavailable/);
  assert.match(blockedMarkup, /item list remains locked/);
  assert.doesNotMatch(blockedMarkup, /SYNTHETIC_CORRECTED_TITLE|Synthetic corrected wording/);
});

test("save posts only owner wording and citation metadata, then verifies fresh store readback", async () => {
  const source = sourceFixture();
  const before = persistentSnapshot([], 0);
  const created = item(source);
  const calls = [];
  const result = await panel.savePersistentSyntheticPassportNote(
    source,
    "  SYNTHETIC_TITLE  ",
    "  Owner-reviewed synthetic wording.  ",
    before,
    true,
    async (path, init = {}) => {
      calls.push({ path: String(path), init, body: init.body ? JSON.parse(init.body) : undefined });
      if (calls.length === 1) return jsonResponse(created, 201, 1);
      return listResponse([created], 1);
    },
  );

  assert.equal(calls.length, 2, "a successful save must be followed by a separate list readback");
  assert.equal(calls[0].path, "/api/v1/continuity/items");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(calls[0].init.headers["If-Match"], before.etag);
  assert.deepEqual(calls[0].body, {
    kind: "note",
    title: "SYNTHETIC_TITLE",
    body: "Owner-reviewed synthetic wording.",
    provenance: provenance(source),
  });
  const write = JSON.stringify(calls[0].body);
  assert.equal(write.includes(source.source_text), false);
  assert.equal(write.includes(source.message_text), false);
  assert.equal(write.includes("café is a selected synthetic passage"), false);
  assert.equal(result.item.id, created.id);
  assert.equal(result.snapshot.etag, `"continuity-test-store-1"`);

  let attempted = false;
  await assert.rejects(
    panel.savePersistentSyntheticPassportNote(source, "Title", "Wording", before, false, async () => { attempted = true; return jsonResponse({}); }),
    /confirm before saving/,
  );
  assert.equal(attempted, false, "missing explicit confirmation must not call the API");
});

test("lost initial save response stays unknown until a separate readback and blocks a duplicate source save", async () => {
  const source = sourceFixture();
  const initial = persistentSnapshot([], 0);
  const saved = item(source);
  let stored = false;
  let writes = 0;
  let reads = 0;
  const fetcher = async (_path, init = {}) => {
    if (init.method === "GET") {
      reads += 1;
      return listResponse(stored ? [saved] : [], stored ? 1 : 0);
    }
    writes += 1;
    stored = true;
    throw new Error("response lost after synthetic store accepted first save");
  };

  let saveError;
  try {
    await panel.savePersistentSyntheticPassportNote(source, saved.versions[0].title, saved.versions[0].body, initial, true, fetcher);
  } catch (error) {
    saveError = error;
  }
  assert.equal(panel.persistentPassportMutationOutcomeUnknown(saveError), true);
  assert.equal(writes, 1, "the initial write is sent once");
  assert.equal(reads, 0, "a dropped first-save response does not trigger hidden readback or retry");

  const attempt = { operation: "save", source_ref: source.source_ref };
  assert.equal(panel.persistentPassportMutationsBlockedByUnknownOutcome(attempt), true);
  assert.equal(panel.persistentPassportCanAcknowledgeUnknownOutcome(attempt, false, true), false);
  const pendingMarkup = renderToStaticMarkup(React.createElement(panel.PersistentPassportUnknownOutcomeReview, {
    attempt,
    readbackReady: false,
    revision: null,
    onReviewed() {},
  }));
  assert.match(pendingMarkup, /UNKNOWN: Passport did not confirm the write result/);
  assert.match(pendingMarkup, /BHG did not retry it/);
  assert.doesNotMatch(pendingMarkup, /type="checkbox"/);

  const readback = await panel.loadPersistentSyntheticPassport(fetcher);
  assert.equal(reads, 1, "the current list is inspected only by a separate read-only request");
  assert.equal(readback.items.length, 1);
  assert.equal(readback.items[0].id, saved.id);
  assert.equal(readback.etag, `"continuity-test-store-1"`);
  assert.equal(panel.persistentPassportCanAcknowledgeUnknownOutcome(attempt, true, true), true);
  const reviewedMarkup = renderToStaticMarkup(React.createElement(panel.PersistentPassportUnknownOutcomeReview, {
    attempt,
    readbackReady: true,
    revision: readback.etag,
    onReviewed() {},
  }));
  assert.match(reviewedMarkup, /Fresh list readback loaded after an UNKNOWN result/);
  assert.match(reviewedMarkup, new RegExp(source.source_ref));
  assert.match(reviewedMarkup, /Any next save, correction, or forget is a separate action/);

  await assert.rejects(
    panel.savePersistentSyntheticPassportNote(source, "Another title", "Another wording", readback, true, fetcher),
    /already references this synthetic source/,
  );
  assert.equal(writes, 1, "fresh readback prevents a duplicate save for the already-present source");
});

test("source-linked note correction creates a version, preserves old wording and updates review state", async () => {
  const source = sourceFixture();
  const original = item(source);
  const before = persistentSnapshot([original], 1);
  const nextProvenance = provenance(source, "owner_corrected");
  const correctedVersion = {
    number: 2,
    title: "SYNTHETIC_CORRECTED_TITLE",
    body: "Owner corrected wording remains synthetic.",
    saved_at: "2026-11-04T15:05:00Z",
    provenance: nextProvenance,
  };
  const correctedItem = item(source, [...original.versions, correctedVersion]);
  const calls = [];
  const result = await panel.correctPersistentSyntheticPassportNote(
    original,
    correctedVersion.title,
    correctedVersion.body,
    before,
    true,
    async (path, init = {}) => {
      calls.push({ path: String(path), init, body: init.body ? JSON.parse(init.body) : undefined });
      if (calls.length === 1) return jsonResponse(correctedItem, 200, 2);
      return listResponse([correctedItem], 2);
    },
  );

  assert.equal(calls.length, 2, "a successful correction must be followed by a fresh list readback");
  assert.equal(calls[0].path, `/api/v1/continuity/items/${encodeURIComponent(original.id)}`);
  assert.equal(calls[0].init.method, "PUT");
  assert.equal(calls[0].init.headers["If-Match"], before.etag);
  assert.deepEqual(calls[0].body, {
    title: correctedVersion.title,
    body: correctedVersion.body,
    provenance: nextProvenance,
  });
  assert.equal(calls[0].body.body.includes(source.message_text), false);
  assert.equal(result.item.versions.length, 2);
  assert.equal(result.item.versions[0].body, original.versions[0].body);
  assert.equal(result.item.versions[0].provenance.review_state, "owner_reviewed");
  assert.equal(result.item.versions[1].provenance.review_state, "owner_corrected");
  assert.equal(result.item.versions[1].provenance.quote_sha256, original.versions[0].provenance.quote_sha256);
  assert.equal(panel.syntheticPassportCitationMatches(result.item.versions[1].provenance, provenance(source)), true);
  assert.equal(panel.syntheticPassportCitationMatches({ ...result.item.versions[1].provenance, quote_sha256: "f".repeat(64) }, provenance(source)), false);
});

test("a correction survives a fresh Passport read before exact forget and a separate absence readback", async () => {
  const source = sourceFixture();
  const original = item(source);
  const corrected = item(source, [
    original.versions[0],
    {
      number: 2,
      title: "SYNTHETIC_CORRECTED_TITLE",
      body: "Corrected synthetic wording only.",
      saved_at: "2026-11-04T15:05:00Z",
      provenance: provenance(source, "owner_corrected"),
    },
  ]);
  const before = persistentSnapshot([original], 1);
  const calls = [];
  const forgetReceipt = {
    item_id: corrected.id,
    removed: true,
    absent_from_current_session: true,
    revision: 3,
    remaining_items: 0,
    retention,
    recovery,
    vault_qualification: vault,
    erasure_guarantee: "not_securely_erased",
  };
  let phase = "correct";
  let forgetReads = 0;
  const fetcher = async (path, init = {}) => {
    calls.push({ path: String(path), init, body: init.body ? JSON.parse(init.body) : undefined });
    if (init.method === "PUT") return jsonResponse(corrected, 200, 2);
    if (init.method === "POST") return jsonResponse(forgetReceipt, 200, 3);
    if (phase === "forget") return ++forgetReads === 1 ? listResponse([corrected], 2) : listResponse([], 3);
    return listResponse([corrected], 2);
  };

  const correction = await panel.correctPersistentSyntheticPassportNote(original, "SYNTHETIC_CORRECTED_TITLE", "Corrected synthetic wording only.", before, true, fetcher);
  assert.equal(correction.item.versions.length, 2);
  assert.equal(correction.snapshot.etag, `"continuity-test-store-2"`);
  // A separate no-store read models a fresh UI session; it does not perform a database reopen.
  phase = "fresh-read";
  const afterFreshRead = await panel.loadPersistentSyntheticPassport(fetcher);
  assert.equal(afterFreshRead.items[0].versions.at(-1).provenance.review_state, "owner_corrected");
  phase = "forget";
  const reviewFingerprint = await panel.persistentPassportItemReviewFingerprint(afterFreshRead.items[0]);
  const result = await panel.forgetPersistentSyntheticPassportNote(afterFreshRead.items[0], afterFreshRead, true, reviewFingerprint, fetcher);

  assert.equal(calls.length, 6, "correction readback, a fresh Passport read, exact-item preflight, forget receipt, and independent absence readback are explicit");
  assert.equal(calls[0].path, `/api/v1/continuity/items/${encodeURIComponent(original.id)}`);
  assert.equal(calls[0].init.method, "PUT");
  assert.equal(calls[1].path, "/api/v1/continuity/items");
  assert.equal(calls[2].path, "/api/v1/continuity/items");
  assert.equal(calls[2].init.method, "GET");
  assert.equal(calls[2].init.cache, "no-store");
  assert.equal(calls[3].path, "/api/v1/continuity/items");
  assert.equal(calls[3].init.method, "GET", "the exact current item is reread immediately before forgetting");
  assert.equal(calls[3].init.cache, "no-store");
  assert.equal(calls[4].path, `/api/v1/continuity/items/${encodeURIComponent(corrected.id)}/forget`);
  assert.equal(calls[4].init.method, "POST");
  assert.equal(calls[4].init.credentials, "same-origin");
  assert.equal(calls[4].init.cache, "no-store");
  assert.equal(calls[4].init.headers["If-Match"], afterFreshRead.etag);
  assert.deepEqual(calls[4].body, { expected_version: 2, confirm_exact_item: true });
  assert.doesNotMatch(JSON.stringify(calls[4].body), /SYNTHETIC|source|digest|wording/i);
  assert.equal(calls[5].path, "/api/v1/continuity/items");
  assert.equal(calls[5].init.method, "GET");
  assert.equal(calls[5].init.cache, "no-store");
  assert.equal(result.receipt.item_id, corrected.id);
  assert.equal(result.receipt.revision, 3);
  assert.equal(result.receipt.absent_from_current_session, true);
  assert.equal(result.receipt.erasure_guarantee, "not_securely_erased");
  assert.deepEqual(result.snapshot.items, []);
  assert.equal(result.snapshot.etag, `"continuity-test-store-3"`);
});

test("dropped correction and forget responses stay UNKNOWN until a separate list readback is reviewed", async () => {
  const source = sourceFixture();
  const original = item(source);
  let current = original;
  let revision = 1;
  let writes = 0;
  let reads = 0;
  const fetcher = async (_path, init = {}) => {
    if (init.method === "GET") {
      reads += 1;
      return listResponse(current ? [current] : [], revision);
    }
    writes += 1;
    if (init.method === "PUT") {
      const request = JSON.parse(init.body);
      current = item(source, [
        ...current.versions,
        {
          number: 2,
          title: request.title,
          body: request.body,
          saved_at: "2026-11-05T16:00:00Z",
          provenance: request.provenance,
        },
      ]);
      revision += 1;
      throw new Error("response lost after synthetic store accepted correction");
    }
    if (init.method === "POST") {
      current = null;
      revision += 1;
      throw new Error("response lost after synthetic store accepted forget");
    }
    throw new Error(`unexpected request method ${init.method}`);
  };

  let correctionError;
  try {
    await panel.correctPersistentSyntheticPassportNote(
      original,
      "SYNTHETIC_CORRECTED_TITLE",
      "Owner-corrected synthetic wording.",
      persistentSnapshot([original], 1),
      true,
      fetcher,
    );
  } catch (error) {
    correctionError = error;
  }
  assert.equal(panel.persistentPassportMutationOutcomeUnknown(correctionError), true);
  assert.equal(writes, 1, "the correction request is made once and is not automatically retried");
  assert.equal(reads, 0, "a dropped response does not masquerade as a successful automatic readback");

  const correctedReadback = await panel.loadPersistentSyntheticPassport(fetcher);
  assert.equal(reads, 1, "the current store is checked only by a separate read-only request");
  assert.equal(correctedReadback.items[0].versions.at(-1).number, 2);
  assert.equal(correctedReadback.items[0].versions.at(-1).provenance.review_state, "owner_corrected");
  const correctionAttempt = { operation: "correction", item_id: original.id, item_version: 1 };
  assert.equal(panel.persistentPassportMutationOutcomeUnknown(new panel.PersistentPassportRequestError(503, "unavailable")), true);
  assert.equal(panel.persistentPassportMutationOutcomeUnknown(new panel.PersistentPassportRequestError(409, "stale")), false);
  assert.equal(panel.persistentPassportMutationsBlockedByUnknownOutcome(correctionAttempt), true);
  assert.equal(panel.persistentPassportMutationsBlockedByUnknownOutcome(null), false);
  assert.equal(panel.persistentPassportCanAcknowledgeUnknownOutcome(correctionAttempt, false, true), false);
  assert.equal(panel.persistentPassportCanAcknowledgeUnknownOutcome(correctionAttempt, true, false), false);
  assert.equal(panel.persistentPassportCanAcknowledgeUnknownOutcome(correctionAttempt, true, true), true);
  const beforeReadbackMarkup = renderToStaticMarkup(React.createElement(panel.PersistentPassportUnknownOutcomeReview, {
    attempt: correctionAttempt,
    readbackReady: false,
    revision: null,
    onReviewed() {},
  }));
  assert.match(beforeReadbackMarkup, /UNKNOWN: Passport did not confirm the write result/);
  assert.match(beforeReadbackMarkup, /BHG did not retry it/);
  assert.doesNotMatch(beforeReadbackMarkup, /type="checkbox"/);
  const reviewMarkup = renderToStaticMarkup(React.createElement(panel.PersistentPassportUnknownOutcomeReview, {
    attempt: correctionAttempt,
    readbackReady: true,
    revision: correctedReadback.etag,
    onReviewed() {},
  }));
  assert.match(reviewMarkup, /Fresh list readback loaded after an UNKNOWN result/);
  assert.match(reviewMarkup, new RegExp(`${original.id} v1`));
  assert.match(reviewMarkup, /revision <code>&quot;continuity-test-store-2&quot;<\/code>/);
  assert.match(reviewMarkup, /Any next save, correction, or forget is a separate action/);

  let forgetError;
  try {
    const reviewFingerprint = await panel.persistentPassportItemReviewFingerprint(correctedReadback.items[0]);
    await panel.forgetPersistentSyntheticPassportNote(correctedReadback.items[0], correctedReadback, true, reviewFingerprint, fetcher);
  } catch (error) {
    forgetError = error;
  }
  assert.equal(panel.persistentPassportMutationOutcomeUnknown(forgetError), true);
  assert.equal(writes, 2, "the exact forget request is also sent only once");
  assert.equal(reads, 2, "the preflight is read-only and the lost forget response triggers no hidden retry or readback");

  const forgottenReadback = await panel.loadPersistentSyntheticPassport(fetcher);
  assert.equal(reads, 3, "the owner-triggered follow-up is a separate read-only list request");
  assert.deepEqual(forgottenReadback.items, []);
  assert.equal(forgottenReadback.etag, `"continuity-test-store-3"`);
  const forgetMarkup = renderToStaticMarkup(React.createElement(panel.PersistentPassportUnknownOutcomeReview, {
    attempt: { operation: "forget", item_id: original.id, item_version: 2 },
    readbackReady: true,
    revision: forgottenReadback.etag,
    readbackItemVersion: null,
    onReviewed() {},
  }));
  assert.match(forgetMarkup, /UNKNOWN result/);
  assert.match(forgetMarkup, new RegExp(`${original.id} v2`));
  assert.match(forgetMarkup, /logical removal from the current store only/);
  assert.match(forgetMarkup, /does not prove secure erasure/);
  assert.match(forgetMarkup, /prior request was not replayed/);
  assert.doesNotMatch(forgetMarkup, /Forget reviewed note/);

  const itemStillPresentMarkup = renderToStaticMarkup(React.createElement(panel.PersistentPassportUnknownOutcomeReview, {
    attempt: { operation: "forget", item_id: original.id, item_version: 2 },
    readbackReady: true,
    revision: correctedReadback.etag,
    readbackItemVersion: 2,
    onReviewed() {},
  }));
  assert.match(itemStillPresentMarkup, /item is still present at version 2/);
  assert.match(itemStillPresentMarkup, /forget result is unverified/);
  assert.match(itemStillPresentMarkup, /prior request was not replayed/);
  assert.equal(writes, 2, "readback never repeats either mutation");
});

test("forget requires confirmation and fails closed when the follow-up readback still contains the item", async () => {
  const source = sourceFixture();
  const saved = item(source);
  const before = persistentSnapshot([saved], 3);
  const reviewFingerprint = await panel.persistentPassportItemReviewFingerprint(saved);
  let requests = 0;
  await assert.rejects(
    panel.forgetPersistentSyntheticPassportNote(saved, before, false, "", async () => { requests += 1; return jsonResponse({}); }),
    /confirm before forgetting/,
  );
  assert.equal(requests, 0, "missing exact-item confirmation must not call the API");
  const nonSynthetic = item(source, [{
    ...saved.versions[0],
    provenance: { ...provenance(source), source_kind: "gmail", source_ref: "gmail-source-reference" },
  }]);
  await assert.rejects(
    panel.forgetPersistentSyntheticPassportNote(nonSynthetic, persistentSnapshot([nonSynthetic], 3), true, "f".repeat(64), async () => { requests += 1; return jsonResponse({}); }),
    /source-linked synthetic note/,
  );
  assert.equal(requests, 0, "non-synthetic source records must not enter this synthetic panel path");

  const receipt = {
    item_id: saved.id,
    removed: true,
    absent_from_current_session: true,
    revision: 4,
    remaining_items: 1,
    retention,
    recovery,
    vault_qualification: vault,
    erasure_guarantee: "not_securely_erased",
  };
  let listCalls = 0;
  await assert.rejects(
    panel.forgetPersistentSyntheticPassportNote(saved, before, true, reviewFingerprint, async (_path, init = {}) => {
      if (init.method === "POST") return jsonResponse(receipt, 200, 4);
      listCalls += 1;
      return listResponse([saved], listCalls === 1 ? 3 : 4);
    }),
    (error) => error.status === 503 && /absence could not be matched/.test(error.message),
  );
  assert.equal(listCalls, 2, "exact-item preflight and contradictory post-forget read are both explicit");
});

test("forget preflight rejects a changed current version or citation digest before POST", async () => {
  const source = sourceFixture();
  const saved = item(source);
  const reviewed = await panel.persistentPassportItemReviewFingerprint(saved);
  const changedVersion = item(source, [
    saved.versions[0],
    { number: 2, title: "SYNTHETIC_NEW_VERSION", body: "Changed wording", saved_at: "2026-11-05T17:00:00Z", provenance: provenance(source, "owner_corrected") },
  ]);
  const changedCitation = item(source, [{
    ...saved.versions[0],
    provenance: { ...saved.versions[0].provenance, quote_sha256: "f".repeat(64) },
  }]);

  for (const current of [changedVersion, changedCitation]) {
    let gets = 0;
    let posts = 0;
    await assert.rejects(
      panel.forgetPersistentSyntheticPassportNote(saved, persistentSnapshot([saved], 3), true, reviewed, async (_path, init = {}) => {
        if (init.method === "POST") { posts += 1; return jsonResponse({}); }
        gets += 1;
        return listResponse([current], 4);
      }),
      (error) => error.status === 409 && /current note content, version history, or source citation differs/.test(error.message),
    );
    assert.equal(gets, 1, "the current exact item is checked once before the write boundary");
    assert.equal(posts, 0, "changed version or citation prevents the forget request");
  }
});

test("forget preflight read failure never submits a write or reports an unknown mutation", async () => {
  const source = sourceFixture();
  const saved = item(source);
  const reviewed = await panel.persistentPassportItemReviewFingerprint(saved);
  let posts = 0;
  await assert.rejects(
    panel.forgetPersistentSyntheticPassportNote(saved, persistentSnapshot([saved], 3), true, reviewed, async (_path, init = {}) => {
      if (init.method === "POST") posts += 1;
      throw new Error("synthetic preflight unavailable");
    }),
    (error) => error.status === 424 && /No forget request was submitted/.test(error.message),
  );
  assert.equal(posts, 0, "an unavailable preflight cannot reach the forget endpoint");
});

test("fresh Passport UI session opens a persisted synthetic note with exact citation and review state", async () => {
  const source = sourceFixture();
  const original = item(source);
  const corrected = {
    ...original,
    versions: [
      ...original.versions,
      {
        number: 2,
        title: "SYNTHETIC_REVIEWED_TITLE",
        body: "Saved synthetic wording reopened from the configured store.",
        saved_at: "2026-11-04T15:05:00Z",
        provenance: provenance(source, "owner_corrected"),
      },
    ],
  };
  const calls = [];
  const snapshot = await panel.loadPersistentSyntheticPassport(async (path, init) => {
    calls.push({ path: String(path), init });
    return listResponse([corrected], 9);
  });
  const saved = panel.savedSyntheticPassportItems(snapshot);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/continuity/items");
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(saved.length, 1);
  assert.equal(saved[0].id, corrected.id);
  const savedListHTML = renderToStaticMarkup(React.createElement(panel.PersistentPassportSavedItemList, {
    items: saved,
    selectedItemID: corrected.id,
    onSelect: () => {},
  }));
  assert.match(savedListHTML, /aria-label="Saved synthetic Passport notes"/);
  assert.match(savedListHTML, /aria-pressed="true"/);
  assert.match(savedListHTML, /SYNTHETIC_REVIEWED_TITLE/);
  assert.match(savedListHTML, /owner_corrected/);
  const proof = provenance(source);
  const html = renderToStaticMarkup(React.createElement(panel.PersistentPassportSavedItemCard, {
    item: saved[0],
    currentSource: proof,
    onForget() {},
  }));
  assert.match(html, /Saved synthetic wording reopened from the configured store/);
  assert.match(html, /synth-source-ref-001/);
  assert.match(html, /synth-message-ref-001/);
  assert.match(html, /owner_corrected/);
  assert.match(html, /The stored citation matches the current synthetic source and exact byte range/);
  assert.match(html, new RegExp(provenance(source).quote_sha256));
  const earlier = html.slice(html.indexOf("Earlier versions (1)"));
  assert.match(earlier, /Source citation for version 1/);
  for (const value of [proof.source_ref, proof.message_ref, proof.source_sha256,
    proof.message_sha256, proof.quote_sha256, String(proof.start_byte), String(proof.end_byte)]) {
    assert.ok(earlier.includes(value), `fresh API readback renders version 1 citation field ${value}`);
  }
  assert.match(earlier, /This historical citation matches the selected synthetic source and exact byte range/);
  assert.match(earlier, /owner_selected \/ owner_reviewed/);
  assert.match(html, /Forget this synthetic note/);
});

test("saved Passport history labels a changed older citation as unverified after a fresh API read", async () => {
  const source = sourceFixture();
  const original = item(source);
  const changedDigest = "f".repeat(64);
  const corrected = item(source, [{
    ...original.versions[0],
    provenance: { ...provenance(source), source_sha256: changedDigest },
  }, {
    number: 2,
    title: "SYNTHETIC_CURRENT_TITLE",
    body: "Current synthetic wording remains visible with its own citation.",
    saved_at: "2026-11-04T15:05:00Z",
    provenance: provenance(source, "owner_corrected"),
  }]);
  const methods = [];
  const loaded = await panel.loadPersistentSyntheticPassport(async (_path, init) => {
    methods.push(init.method);
    return listResponse([corrected], 9);
  });
  const html = renderToStaticMarkup(React.createElement(panel.PersistentPassportSavedItemCard, {
    item: loaded.items[0], currentSource: provenance(source),
  }));
  const historical = html.slice(html.indexOf("Source citation for version 1"));
  assert.match(html, /The stored citation matches the current synthetic source and exact byte range/);
  assert.ok(historical.includes(changedDigest));
  assert.match(historical, /Stored historical citation only: the selected synthetic source is missing or differs/);
  assert.doesNotMatch(historical, /This historical citation matches the selected synthetic source/);
  assert.deepEqual(methods, ["GET"]);
});

test("saved Passport card preserves stale citation metadata without claiming current-source verification", () => {
  const source = sourceFixture();
  const stale = item(source, [{
    ...item(source).versions[0],
    provenance: { ...provenance(source), source_sha256: "f".repeat(64) },
  }]);
  const html = renderToStaticMarkup(React.createElement(panel.PersistentPassportSavedItemCard, {
    item: stale,
    currentSource: provenance(source),
  }));
  assert.match(html, /stored citation is shown, but the current synthetic source is missing or differs/);
  assert.match(html, new RegExp("f".repeat(64)));
  assert.match(html, /owner_reviewed/);
});

test("forget review names one exact synthetic version and its receipt avoids erasure claims", async () => {
  const saved = item(sourceFixture(), [{
    number: 2,
    title: "SYNTHETIC_CORRECTED_TITLE",
    body: "Synthetic corrected wording",
    saved_at: "2026-11-04T15:05:00Z",
    provenance: provenance(sourceFixture(), "owner_corrected"),
  }]);
  const reviewFingerprint = await panel.persistentPassportItemReviewFingerprint(saved);
  const unconfirmed = renderToStaticMarkup(React.createElement(panel.PersistentPassportForgetReview, {
    item: saved,
    reviewFingerprint,
    confirmed: false,
    busy: false,
    onConfirm() {},
    onForget() {},
    onCancel() {},
  }));
  assert.match(unconfirmed, /Review this exact note before forgetting it/);
  assert.match(unconfirmed, new RegExp(saved.id));
  assert.match(unconfirmed, /SYNTHETIC_CORRECTED_TITLE.*version 2/);
  assert.match(unconfirmed, /Synthetic corrected wording/);
  assert.match(unconfirmed, new RegExp(saved.versions[0].provenance.source_id));
  assert.match(unconfirmed, new RegExp(saved.versions[0].provenance.source_ref));
  assert.match(unconfirmed, new RegExp(saved.versions[0].provenance.message_ref));
  assert.match(unconfirmed, new RegExp(saved.versions[0].provenance.source_sha256));
  assert.match(unconfirmed, new RegExp(saved.versions[0].provenance.message_sha256));
  assert.match(unconfirmed, new RegExp(`Selected bytes</dt><dd><code>${saved.versions[0].provenance.start_byte} to ${saved.versions[0].provenance.end_byte}</code>`));
  assert.match(unconfirmed, new RegExp(saved.versions[0].provenance.quote_sha256));
  assert.match(unconfirmed, new RegExp(`Local exact-item review fingerprint SHA-256: <code>${reviewFingerprint}</code>`));
  assert.match(unconfirmed, /does not prove secure erasure/);
  assert.match(unconfirmed, /<button class="is-danger" type="button" disabled="">Forget reviewed note<\/button>/);
  const confirmedMarkup = renderToStaticMarkup(React.createElement(panel.PersistentPassportForgetReview, {
    item: saved,
    reviewFingerprint,
    confirmed: true,
    busy: false,
    onConfirm() {},
    onForget() {},
    onCancel() {},
  }));
  assert.match(confirmedMarkup, /<button class="is-danger" type="button">Forget reviewed note<\/button>/);

  const receipt = renderToStaticMarkup(React.createElement(panel.PersistentPassportForgetReceipt, {
    receipt: {
      item_id: saved.id,
      removed: true,
      absent_from_current_session: true,
      revision: 10,
      remaining_items: 0,
      retention,
      recovery,
      vault_qualification: vault,
      erasure_guarantee: "not_securely_erased",
    },
  }));
  assert.match(receipt, /Current-store forget readback confirmed/);
  assert.match(receipt, /<dt>Repository revision<\/dt><dd>10/);
  assert.match(receipt, /<dt>Vault<\/dt><dd>not_qualified/);
  assert.match(receipt, /current-store absence, not secure erasure/);
  assert.doesNotMatch(receipt, /Synthetic corrected wording|SYNTHETIC_CORRECTED_TITLE/);
});

test("missing, stale, and denied fresh readbacks fail closed", async () => {
  const source = sourceFixture();
  const created = item(source);
  const before = persistentSnapshot([], 0);
  const runSave = (readback) => panel.savePersistentSyntheticPassportNote(
    source, "SYNTHETIC_TITLE", "Owner-reviewed synthetic wording.", before, true,
    async (_path, init = {}) => init.method === "POST" ? jsonResponse(created, 201, 1) : readback(),
  );
  await assert.rejects(runSave(() => listResponse([], 1)), /fresh persistent-store readback/);
  await assert.rejects(runSave(() => listResponse([created], 2)), /fresh persistent-store readback/);
  await assert.rejects(runSave(() => jsonResponse({ error: "denied" }, 403)), /Verify the BHG owner before opening this Passport workspace/);
});

test("persistent Passport component surfaces exact citation, correction controls, and remaining qualification boundary", () => {
  const html = renderToStaticMarkup(React.createElement(panel.SyntheticPersistentPassportPanel, { source: sourceFixture() }));
  assert.match(html, /Source-linked notes/);
  assert.match(html, /Persistent database candidate/);
  assert.match(html, /Restart readback, encryption, same-user isolation, backup\/restore, and deletion remain unqualified/);
  assert.match(html, /no real mailbox, model disclosure, or provider writes/);
  assert.match(html, /Checking owner authorization and configured Passport store/);
  assert.doesNotMatch(html, /Gmail account connected|live mailbox import|Send invoice|Record payment/);
});
