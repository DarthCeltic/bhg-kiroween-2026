import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createHash, webcrypto } from "node:crypto";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let passport;
let context;

before(async () => {
  if (!globalThis.crypto?.subtle) Object.defineProperty(globalThis, "crypto", { value: webcrypto, configurable: true });
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  passport = await vite.ssrLoadModule("/src/components/SyntheticPersistentPassportPanel.tsx");
  context = await vite.ssrLoadModule("/src/components/SyntheticPassportContextPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const retention = "persistent_database_candidate_unqualified";
const recovery = "restart_readback_unqualified";
const vault = "not_qualified";
const itemsPath = "/api/v1/continuity/items";

function sha256(value) {
  return createHash("sha256").update(value).digest("hex");
}

function sourceFixture() {
  const sourceText = "Synthetic report text outside the selected passage is not copied into the Passport item.";
  const messageText = "Before: café is the exact synthetic passage. After.";
  const quote = "café is the exact synthetic passage";
  const start = new TextEncoder().encode(messageText.slice(0, messageText.indexOf(quote))).byteLength;
  const end = start + new TextEncoder().encode(quote).byteLength;
  return {
    source_id: "synth-passport-journey-001",
    source_ref: "synth-source-journey-001",
    message_ref: "synth-message-journey-001",
    source_text: sourceText,
    message_text: messageText,
    start_byte: start,
    end_byte: end,
  };
}

function jsonResponse(value, status = 200, revision = null) {
  const headers = { "Content-Type": "application/json" };
  if (revision !== null) headers.ETag = `"continuity-synthetic-candidate-${revision}"`;
  return new Response(JSON.stringify(value), { status, headers });
}

function listResponse(items, revision) {
  return jsonResponse({ items, retention, recovery, vault_qualification: vault }, 200, revision);
}

function syntheticCandidateStore() {
  // This fixture retains candidate-shaped records across fresh client adapters;
  // it does not close/reopen SQLCipher or restart the product service.
  const backing = { items: [], revision: 0, writes: 0 };

  function createAPISession() {
    const calls = [];
    const fetcher = async (input, init = {}) => {
      const path = String(input);
      const method = init.method ?? "GET";
      calls.push({ path, method, init });
      if (path !== itemsPath) return jsonResponse({ error: "unexpected synthetic route" }, 404);
      if (method === "GET") return listResponse(backing.items, backing.revision);
      if (method !== "POST") return jsonResponse({ error: "unexpected method" }, 405);

      assert.equal(init.credentials, "same-origin");
      assert.equal(init.cache, "no-store");
      assert.equal(init.headers["If-Match"], `"continuity-synthetic-candidate-${backing.revision}"`);
      const request = JSON.parse(init.body);
      assert.equal(request.kind, "note");
      assert.equal(typeof request.title, "string");
      assert.equal(typeof request.body, "string");
      assert.equal(JSON.stringify(request).includes("Synthetic report text outside"), false);
      assert.equal(JSON.stringify(request).includes("Before: café"), false);
      assert.equal(backing.items.length, 0, "one exact source reference cannot create a duplicate synthetic note");

      const item = {
        id: "ctx-synthetic-journey-0001",
        kind: "note",
        versions: [{
          number: 1,
          title: request.title,
          body: request.body,
          saved_at: "2026-11-06T15:00:00Z",
          provenance: request.provenance,
        }],
      };
      backing.items = [item];
      backing.revision += 1;
      backing.writes += 1;
      return jsonResponse(item, 201, backing.revision);
    };
    return { calls, fetcher };
  }

  return { backing, createAPISession };
}

test("F14 synthetic save is visible by exact citation after a fresh Passport API client session", async () => {
  const source = sourceFixture();
  const candidate = syntheticCandidateStore();
  const firstSession = candidate.createAPISession();
  const initial = await passport.loadPersistentSyntheticPassport(firstSession.fetcher);
  const saved = await passport.savePersistentSyntheticPassportNote(
    source,
    "SYNTHETIC_CITED_NOTE",
    "Owner-reviewed synthetic wording derived from the selected passage.",
    initial,
    true,
    firstSession.fetcher,
  );

  assert.equal(saved.snapshot.items.length, 1);
  assert.equal(saved.snapshot.items[0].versions[0].provenance.source_ref, source.source_ref);
  assert.equal(saved.snapshot.items[0].versions[0].provenance.message_ref, source.message_ref);
  assert.equal(saved.snapshot.items[0].versions[0].provenance.review_state, "owner_reviewed");
  assert.equal(candidate.backing.writes, 1, "the save is explicit and occurs once");

  const freshSession = candidate.createAPISession();
  const recovered = await passport.loadPersistentSyntheticPassport(freshSession.fetcher);
  assert.deepEqual(freshSession.calls.map(({ method, path, init }) => [method, path, init.cache]), [
    ["GET", itemsPath, "no-store"],
  ], "a fresh API client recovers by read only and does not repeat the save");
  assert.equal(candidate.backing.writes, 1);
  assert.equal(recovered.retention, retention);
  assert.equal(recovered.recovery, recovery);
  assert.equal(recovered.vault_qualification, vault);
  assert.equal(recovered.etag, '"continuity-synthetic-candidate-1"');
  assert.deepEqual(recovered.items[0], saved.item, "recovery returns the exact saved item/version/provenance");

  const proof = await context.buildSyntheticPassportProvenance(source);
  const html = renderToStaticMarkup(React.createElement(passport.PersistentPassportSavedItemCard, {
    item: recovered.items[0],
    currentSource: proof,
  }));
  assert.match(html, /SYNTHETIC_CITED_NOTE/);
  assert.match(html, /Owner-reviewed synthetic wording derived from the selected passage/);
  assert.match(html, /synth-source-journey-001/);
  assert.match(html, /synth-message-journey-001/);
  assert.match(html, /The stored citation matches the current synthetic source and exact byte range/);
  assert.match(html, new RegExp(proof.source_sha256));
  assert.match(html, new RegExp(proof.quote_sha256));

  const citationHTML = renderToStaticMarkup(React.createElement(passport.PersistentPassportSourceCitation, {
    provenance: proof,
    quote: context.syntheticPassportQuote(source),
  }));
  assert.match(citationHTML, /Exact synthetic source citation/);
  assert.match(citationHTML, /café is the exact synthetic passage/);
  assert.match(citationHTML, new RegExp(`${proof.start_byte}–${proof.end_byte}`));
  assert.match(citationHTML, /do not prove the source is authentic/);
  assert.doesNotMatch(citationHTML, /outside the selected passage/);

  const listHTML = renderToStaticMarkup(React.createElement(passport.PersistentPassportSavedItemList, {
    items: passport.savedSyntheticPassportItems(recovered),
    selectedItemID: saved.item.id,
    onSelect() {},
  }));
  assert.match(listHTML, /Saved synthetic Passport notes/);
  assert.match(listHTML, /aria-pressed="true"/);
  assert.match(listHTML, /SYNTHETIC_CITED_NOTE/);
  assert.equal(passport.persistentPassportMutationsBlockedByUnknownOutcome(null), false);
});

test("F14 owner denial, unavailable candidate, and corrupt provenance render a locked read state", async () => {
  const source = sourceFixture();
  const corrupted = {
    id: "ctx-synthetic-corrupt-0001",
    kind: "note",
    versions: [{
      number: 1,
      title: "SYNTHETIC_CORRUPT_ITEM",
      body: "Must stay unavailable.",
      saved_at: "2026-11-06T15:00:00Z",
      provenance: {
        source_id: source.source_id,
        source_kind: "synthetic",
        source_ref: source.source_ref,
        message_ref: source.message_ref,
        source_sha256: sha256(source.source_text),
        message_sha256: sha256(source.message_text),
        start_byte: source.start_byte,
        end_byte: source.end_byte,
        quote_sha256: "not-a-digest",
        capture_mode: "owner_selected",
        review_state: "owner_reviewed",
      },
    }],
  };
  const failures = [
    {
      name: "owner-denied",
      fetcher: async () => jsonResponse({ error: "denied" }, 403),
      expected: /Verify the BHG owner before opening this Passport workspace/,
    },
    {
      name: "candidate-unavailable-or-corrupt",
      fetcher: async () => jsonResponse({ error: "unavailable" }, 503),
      expected: /configured Passport store is unavailable or corrupt\. BHG did not switch to a memory fallback/,
    },
    {
      name: "invalid-source-digest",
      fetcher: async () => listResponse([corrupted], 3),
      expected: /malformed Passport state\. The item list remains locked/,
    },
  ];

  for (const failure of failures) {
    await assert.rejects(passport.loadPersistentSyntheticPassport(failure.fetcher), failure.expected, failure.name);
    const error = await passport.loadPersistentSyntheticPassport(failure.fetcher).catch((cause) => cause);
    const blocked = renderToStaticMarkup(React.createElement(passport.PersistentPassportUnavailableState, {
      error: error.message,
    }));
    assert.match(blocked, /Passport is unavailable/);
    assert.match(blocked, /role="alert"/);
    assert.doesNotMatch(blocked, /SYNTHETIC_CORRUPT_ITEM|Must stay unavailable|Save source-linked note/);
    if (failure.name === "candidate-unavailable-or-corrupt") assert.match(blocked, /did not switch to a memory fallback/);
  }
});
