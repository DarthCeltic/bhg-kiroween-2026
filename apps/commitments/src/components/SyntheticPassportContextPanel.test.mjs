import assert from "node:assert/strict";
import { createHash } from "node:crypto";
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
  panelModule = await vite.ssrLoadModule("/src/components/SyntheticPassportContextPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const sessionRetention = "process_session_only";
const sessionRecovery = "not_recovered_after_restart";
const unqualifiedVault = "not_qualified";

function sha256(value) {
  return createHash("sha256").update(value).digest("hex");
}

function sourceFixture() {
  const sourceText = "[SYNTHETIC SOURCE] An invented note contains the selected sentence.";
  const messageText = "Noise before: café keeps this synthetic excerpt private. Noise after.";
  const quote = "café keeps this synthetic excerpt";
  const start = new TextEncoder().encode(messageText.slice(0, messageText.indexOf(quote))).byteLength;
  const end = start + new TextEncoder().encode(quote).byteLength;
  return {
    source_id: "synth-source-001",
    source_ref: "synth-source-ref-001",
    message_ref: "synth-message-ref-001",
    source_text: sourceText,
    message_text: messageText,
    start_byte: start,
    end_byte: end,
  };
}

function expectedProvenance(source) {
  const encodedMessage = new TextEncoder().encode(source.message_text);
  const quote = new TextDecoder("utf-8", { fatal: true }).decode(encodedMessage.slice(source.start_byte, source.end_byte));
  return {
    source_id: source.source_id,
    source_kind: "synthetic",
    source_ref: source.source_ref,
    message_ref: source.message_ref,
    source_sha256: sha256(new TextEncoder().encode(source.source_text)),
    message_sha256: sha256(encodedMessage),
    start_byte: source.start_byte,
    end_byte: source.end_byte,
    quote_sha256: sha256(new TextEncoder().encode(quote)),
    capture_mode: "owner_selected",
    review_state: "owner_reviewed",
  };
}

function snapshot(items = [], revision = 0, overrides = {}) {
  return {
    items,
    retention: sessionRetention,
    recovery: sessionRecovery,
    vault_qualification: unqualifiedVault,
    etag: `"continuity-session-synthetic-${revision}"`,
    ...overrides,
  };
}

function listResponse(items = [], revision = 0, overrides = {}) {
  return new Response(JSON.stringify({
    items,
    retention: sessionRetention,
    recovery: sessionRecovery,
    vault_qualification: unqualifiedVault,
    ...overrides,
  }), { status: 200, headers: { "Content-Type": "application/json", ETag: `"continuity-session-synthetic-${revision}"` } });
}

function sourceLinkedItem(source, overrides = {}) {
  return {
    id: "ctx-synthetic-source-001",
    kind: "note",
    versions: [{
      number: 1,
      title: "SYNTHETIC_PRIVATE_TITLE",
      body: "SYNTHETIC_PRIVATE_BODY: owner wording only.",
      saved_at: "2026-11-04T15:00:00Z",
      provenance: expectedProvenance(source),
    }],
    ...overrides,
  };
}

function jsonResponse(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

test("source preview and provenance bind exact UTF-8 passage bytes to synthetic references", async () => {
  const source = sourceFixture();
  assert.equal(panelModule.syntheticPassportQuote(source), "café keeps this synthetic excerpt");
  assert.deepEqual(await panelModule.buildSyntheticPassportProvenance(source), expectedProvenance(source));

  await assert.rejects(panelModule.buildSyntheticPassportProvenance({ ...source, source_ref: "real-provider-source" }), /synthetic-only/);
  await assert.rejects(panelModule.buildSyntheticPassportProvenance({ ...source, start_byte: source.start_byte + 4 }), /UTF-8 passage/);
  await assert.rejects(panelModule.buildSyntheticPassportProvenance({ ...source, end_byte: source.start_byte }), /UTF-8 passage/);
});

test("session Passport reads require owner-gated process-only status and preserve the exact ETag", async () => {
  const calls = [];
  const loaded = await panelModule.loadSessionPassport(async (path, init) => {
    calls.push({ path: String(path), init });
    return listResponse([], 4);
  });
  assert.deepEqual(calls[0].path, "/api/v1/continuity/items");
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(loaded.etag, `"continuity-session-synthetic-4"`);
  assert.equal(loaded.retention, sessionRetention);

  await assert.rejects(
    panelModule.loadSessionPassport(async () => listResponse([], 4, { retention: "persistent_database_candidate_unqualified" })),
    /requires process-session Continuity/,
  );
  await assert.rejects(panelModule.loadSessionPassport(async () => jsonResponse({ error: "SYNTHETIC_PRIVATE_BODY" }, 401)), /Verify the BHG owner/);
});

test("save interaction posts only owner wording plus exact provenance, then verifies a fresh list readback", async () => {
  const source = sourceFixture();
  const before = snapshot([], 0);
  const created = sourceLinkedItem(source);
  const calls = [];
  const result = await panelModule.saveSyntheticPassportContext(
    source,
    "  SYNTHETIC_PRIVATE_TITLE  ",
    "  SYNTHETIC_PRIVATE_BODY: owner wording only.  ",
    before,
    true,
    async (path, init = {}) => {
      calls.push({ path: String(path), init, body: init.body ? JSON.parse(init.body) : undefined });
      if (calls.length === 1) return jsonResponse(created, 201);
      return listResponse([created], 1);
    },
  );

  assert.equal(calls.length, 2, "save must be followed by readback");
  assert.equal(calls[0].path, "/api/v1/continuity/items");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(calls[0].init.headers["If-Match"], before.etag);
  assert.deepEqual(calls[0].body, {
    kind: "note",
    title: "SYNTHETIC_PRIVATE_TITLE",
    body: "SYNTHETIC_PRIVATE_BODY: owner wording only.",
    provenance: expectedProvenance(source),
  });
  const serialized = JSON.stringify(calls[0].body);
  assert.equal(serialized.includes(source.source_text), false);
  assert.equal(serialized.includes(source.message_text), false);
  assert.equal(serialized.includes(panelModule.syntheticPassportQuote(source)), false);
  assert.equal(result.item.id, created.id);
  assert.equal(result.snapshot.etag, `"continuity-session-synthetic-1"`);
});

test("save requires a separate exact-source confirmation and stale conflicts stay content-free", async () => {
  const source = sourceFixture();
  let calls = 0;
  await assert.rejects(
    panelModule.saveSyntheticPassportContext(source, "A title", "Owner wording", snapshot(), false, async () => { calls += 1; return jsonResponse({}); }),
    /confirm before saving/,
  );
  assert.equal(calls, 0, "a missing owner confirmation must not contact the API");

  await assert.rejects(
    panelModule.saveSyntheticPassportContext(source, "A title", "SYNTHETIC_PRIVATE_BODY", snapshot(), true, async () => {
      calls += 1;
      return jsonResponse({ error: "SYNTHETIC_PRIVATE_BODY must not be shown" }, 412);
    }),
    (error) => error.status === 412 && /changed/.test(error.message) && !error.message.includes("SYNTHETIC_PRIVATE_BODY"),
  );
  assert.equal(calls, 1, "stale save must stop without attempting a readback or retry");
});

test("forget interaction requires exact confirmation, sends the current version, and verifies session absence", async () => {
  const source = sourceFixture();
  const item = sourceLinkedItem(source);
  const before = snapshot([item], 1);
  const calls = [];
  const result = await panelModule.forgetSyntheticPassportContext(item, before, true, async (path, init = {}) => {
    calls.push({ path: String(path), init, body: init.body ? JSON.parse(init.body) : undefined });
    if (calls.length === 1) return jsonResponse({
      item_id: item.id,
      removed: true,
      absent_from_current_session: true,
      revision: 2,
      remaining_items: 0,
      retention: sessionRetention,
      recovery: sessionRecovery,
      vault_qualification: unqualifiedVault,
      erasure_guarantee: "not_securely_erased",
    });
    return listResponse([], 2);
  });

  assert.equal(calls.length, 2, "forget must be followed by readback");
  assert.equal(calls[0].path, `/api/v1/continuity/items/${encodeURIComponent(item.id)}/forget`);
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.headers["If-Match"], before.etag);
  assert.deepEqual(calls[0].body, { expected_version: 1, confirm_exact_item: true });
  assert.equal(JSON.stringify(calls[0].body).includes("SYNTHETIC_PRIVATE_BODY"), false);
  assert.equal(result.snapshot.items.length, 0);
  assert.equal(result.receipt.erasure_guarantee, "not_securely_erased");

  await assert.rejects(
    panelModule.forgetSyntheticPassportContext(item, before, false, async () => { throw new Error("must not run"); }),
    /confirm before forgetting/,
  );
});

test("forget conflicts and receipts with an erasure claim fail without disclosing item contents", async () => {
  const source = sourceFixture();
  const item = sourceLinkedItem(source);
  const before = snapshot([item], 1);
  await assert.rejects(
    panelModule.forgetSyntheticPassportContext(item, before, true, async () => jsonResponse({ error: "SYNTHETIC_PRIVATE_BODY" }, 412)),
    (error) => error.status === 412 && !error.message.includes("SYNTHETIC_PRIVATE_BODY"),
  );

  let calls = 0;
  await assert.rejects(panelModule.forgetSyntheticPassportContext(item, before, true, async () => {
    calls += 1;
    if (calls === 1) return jsonResponse({
      item_id: item.id, removed: true, absent_from_current_session: true, revision: 2, remaining_items: 0,
      retention: sessionRetention, recovery: sessionRecovery, vault_qualification: unqualifiedVault,
      erasure_guarantee: "securely_erased",
    });
    throw new Error("invalid erasure receipt should stop before readback");
  }), /did not return a session-only forget receipt/);
  assert.equal(calls, 1);
});

test("panel presents a session-only, synthetic-only source review with a separate owner confirmation", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.SyntheticPassportContextPanel, { source: sourceFixture() }));
  assert.match(html, /F14 · SYNTHETIC PASSPORT/);
  assert.match(html, /Process session only/);
  assert.match(html, /this save does not call a model or provider/);
  assert.match(html, /Checking owner authorization/);
  assert.doesNotMatch(html, /selected synthetic source passage|Save to this session/);
  assert.doesNotMatch(html, /Gmail account|live mailbox|invoice|payment/);
});
