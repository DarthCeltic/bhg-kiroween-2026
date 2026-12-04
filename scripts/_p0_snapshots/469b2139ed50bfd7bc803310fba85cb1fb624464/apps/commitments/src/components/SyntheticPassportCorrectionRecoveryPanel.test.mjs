import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let recoveryModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  recoveryModule = await vite.ssrLoadModule("/src/components/SyntheticPassportCorrectionRecoveryPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const retention = "persistent_database_candidate_unqualified";
const recovery = "restart_readback_unqualified";
const vault = "not_qualified";

function sha256(value) {
  return createHash("sha256").update(value).digest("hex");
}

function sourceFixture() {
  const sourceText = "Synthetic source fixture only.";
  const messageText = "Before: synthetic selected passage. After.";
  const quote = "synthetic selected passage";
  const start = new TextEncoder().encode(messageText.slice(0, messageText.indexOf(quote))).byteLength;
  const end = start + new TextEncoder().encode(quote).byteLength;
  return {
    source_id: "synth-recovery-source-001",
    source_ref: "synth-recovery-ref-001",
    message_ref: "synth-recovery-message-001",
    source_text: sourceText,
    message_text: messageText,
    start_byte: start,
    end_byte: end,
  };
}

function provenance(source, reviewState = "owner_reviewed", sourceDigest = undefined) {
  const messageBytes = new TextEncoder().encode(source.message_text);
  const quoteBytes = messageBytes.slice(source.start_byte, source.end_byte);
  return {
    source_id: source.source_id,
    source_kind: "synthetic",
    source_ref: source.source_ref,
    message_ref: source.message_ref,
    source_sha256: sourceDigest ?? sha256(source.source_text),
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
    id: "ctx-00000000000000000000000000000041",
    kind: "note",
    versions: versions ?? [{
      number: 1,
      title: "SYNTHETIC_ORIGINAL_TITLE",
      body: "Owner-reviewed synthetic wording.",
      saved_at: "2026-11-05T12:00:00Z",
      provenance: provenance(source),
    }],
  };
}

function listResponse(items = [], revision = 0) {
  return new Response(JSON.stringify({
    items,
    retention,
    recovery,
    vault_qualification: vault,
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

function concurrentVersion(source, number, body) {
  return {
    number,
    title: `SYNTHETIC_CONCURRENT_TITLE_${number}`,
    body,
    saved_at: `2026-11-05T12:0${number}:00Z`,
    provenance: provenance(source, "owner_corrected"),
  };
}

test("stale correction reloads exact current version, retains draft, and requires a separate confirmed save", async () => {
  const source = sourceFixture();
  const original = item(source);
  const opened = await recoveryModule.openSyntheticPassportCorrectionRecovery(source, async () => listResponse([original], 1));
  const version2 = concurrentVersion(source, 2, "Concurrent synthetic correction retained as history.");
  const concurrent = item(source, [...original.versions, version2]);
  const staleCalls = [];

  const rebased = await recoveryModule.submitSyntheticPassportCorrectionReview(
    opened,
    "SYNTHETIC_OWNER_DRAFT_TITLE",
    "The owner's synthetic draft survives the stale response.",
    true,
    source,
    async (path, init = {}) => {
      staleCalls.push({ path: String(path), init, body: init.body ? JSON.parse(init.body) : undefined });
      if (init.method === "PUT") return jsonResponse({ error: "revision changed" }, 412);
      return listResponse([concurrent], 2);
    },
  );

  assert.equal(rebased.kind, "recovered");
  assert.equal(staleCalls.length, 2, "one rejected write is followed by one read; the pending draft is never auto-retried");
  assert.equal(staleCalls[0].init.method, "PUT");
  assert.equal(staleCalls[0].init.headers["If-Match"], '"continuity-test-store-1"');
  assert.equal(staleCalls[1].path, "/api/v1/continuity/items");
  assert.equal(staleCalls[1].init.method, "GET");
  assert.equal(staleCalls[1].init.cache, "no-store");
  assert.equal(rebased.recovery.baseVersion, 2);
  assert.equal(rebased.recovery.snapshot.etag, '"continuity-test-store-2"');
  assert.equal(rebased.recovery.titleDraft, "SYNTHETIC_OWNER_DRAFT_TITLE");
  assert.equal(rebased.recovery.bodyDraft, "The owner's synthetic draft survives the stale response.");
  assert.match(rebased.message, /not retried/);
  assert.match(rebased.message, /confirm again/);

  const version3 = {
    number: 3,
    title: rebased.recovery.titleDraft,
    body: rebased.recovery.bodyDraft,
    saved_at: "2026-11-05T12:03:00Z",
    provenance: provenance(source, "owner_corrected"),
  };
  const corrected = item(source, [...concurrent.versions, version3]);
  const saveCalls = [];
  const saved = await recoveryModule.submitSyntheticPassportCorrectionReview(
    rebased.recovery,
    rebased.recovery.titleDraft,
    rebased.recovery.bodyDraft,
    true,
    source,
    async (path, init = {}) => {
      saveCalls.push({ path: String(path), init, body: init.body ? JSON.parse(init.body) : undefined });
      if (init.method === "PUT") return jsonResponse(corrected, 200, 3);
      return listResponse([corrected], 3);
    },
  );

  assert.equal(saved.kind, "saved");
  assert.equal(saveCalls.length, 2, "the separately confirmed correction is followed by fresh readback");
  assert.equal(saveCalls[0].init.method, "PUT");
  assert.equal(saveCalls[0].init.headers["If-Match"], '"continuity-test-store-2"');
  assert.equal(saveCalls[0].body.title, "SYNTHETIC_OWNER_DRAFT_TITLE");
  assert.equal(saveCalls[0].body.body, "The owner's synthetic draft survives the stale response.");
  assert.equal(saveCalls[0].body.provenance.review_state, "owner_corrected");
  assert.equal(saved.recovery.baseVersion, 3);
  assert.equal(saved.recovery.item.versions[0].body, original.versions[0].body);
  assert.equal(saved.recovery.item.versions[1].body, version2.body);
  assert.equal(saved.recovery.item.versions[2].body, version3.body);
  assert.match(saved.message, /fresh configured-store readback/);
});

test("confirmation and snapshot identity are required before a correction request", async () => {
  const source = sourceFixture();
  const saved = item(source);
  const opened = await recoveryModule.openSyntheticPassportCorrectionRecovery(source, async () => listResponse([saved], 1));
  let requests = 0;
  await assert.rejects(
    recoveryModule.saveReviewedSyntheticPassportCorrection(opened, false, async () => { requests += 1; return jsonResponse({}); }),
    (error) => error.status === 400 && /confirm before saving/.test(error.message),
  );
  assert.equal(requests, 0);

  const changed = item(source, [...saved.versions, concurrentVersion(source, 2, "Changed after review.")]);
  const staleState = { ...opened, snapshot: { ...opened.snapshot, items: [changed] } };
  await assert.rejects(
    recoveryModule.saveReviewedSyntheticPassportCorrection(staleState, true, async () => { requests += 1; return jsonResponse({}); }),
    (error) => error.status === 409 && /no longer matches/.test(error.message),
  );
  assert.equal(requests, 0, "changed item state is rejected locally before network write");
});

test("missing, changed-source, duplicate, and owner-denied readbacks fail closed", async () => {
  const source = sourceFixture();
  const saved = item(source);
  const opened = await recoveryModule.openSyntheticPassportCorrectionRecovery(source, async () => listResponse([saved], 1));
  const titleDraft = "SYNTHETIC_DRAFT_RETAINED";
  const bodyDraft = "Synthetic wording stays local when refresh is denied.";

  await assert.rejects(
    recoveryModule.refreshSyntheticPassportCorrectionRecovery(
      { ...opened, titleDraft, bodyDraft }, source, async () => listResponse([], 2),
    ),
    (error) => error.status === 409 && /missing or ambiguous/.test(error.message),
  );

  await assert.rejects(
    recoveryModule.refreshSyntheticPassportCorrectionRecovery(
      { ...opened, titleDraft, bodyDraft }, source, async () => listResponse([saved, saved], 2),
    ),
    (error) => error.status === 409 && /missing or ambiguous/.test(error.message),
  );

  const changedSource = item(source, [{
    ...saved.versions[0],
    provenance: provenance(source, "owner_reviewed", "f".repeat(64)),
  }]);
  await assert.rejects(
    recoveryModule.refreshSyntheticPassportCorrectionRecovery(
      { ...opened, titleDraft, bodyDraft }, source, async () => listResponse([changedSource], 2),
    ),
    (error) => error.status === 409 && /missing or ambiguous/.test(error.message),
  );
  await assert.rejects(
    recoveryModule.refreshSyntheticPassportCorrectionRecovery(
      { ...opened, titleDraft, bodyDraft }, source,
      async () => jsonResponse({ error: "private" }, 403),
    ),
    (error) => error.status === 403 && /Verify the BHG owner/.test(error.message) && !/private/.test(error.message),
  );
});

test("the recovery consumer states its synthetic-only and unqualified persistence boundary", () => {
  const html = renderToStaticMarkup(React.createElement(recoveryModule.SyntheticPassportCorrectionRecoveryPanel, {
    source: sourceFixture(),
    fetcher: async () => listResponse([], 0),
  }));
  assert.match(html, /Synthetic review only/);
  assert.match(html, /Recover a source-linked correction/);
  assert.match(html, /persistence, restart recovery, and vault qualification remain unqualified/i);
  assert.match(html, /does not establish a process restart/);
});
