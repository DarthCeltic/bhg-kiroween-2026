import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let component;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  component = await vite.ssrLoadModule("/src/components/GmailPassportPassageReview.tsx");
});

after(async () => {
  await vite?.close();
});

const source = {
  source_ref: "gm-src-synthetic-01",
  sha256: "a".repeat(64),
};
const messageBody = "[SYNTHETIC] Keep the Caf\u00e9 policy at $17 per hour.";
const message = {
  message_ref: "gm-msg-synthetic-01",
  from: "Synthetic sender <sender@example.test>",
  subject: "[SYNTHETIC] Rate note",
  date: "2026-11-04T12:00:00Z",
  body_text: messageBody,
};
const quote = "Caf\u00e9 policy at $17";
const quoteStart = messageBody.indexOf(quote);
const selection = {
  startByte: new TextEncoder().encode(messageBody.slice(0, quoteStart)).byteLength,
  endByte: new TextEncoder().encode(messageBody.slice(0, quoteStart + quote.length)).byteLength,
  quote,
};
const sha256 = (value) => createHash("sha256").update(value, "utf8").digest("hex");
const messageSHA256 = sha256(messageBody);
const quoteSHA256 = sha256(quote);
const storeID = "pp-synthetic-store-01";
const beforeRevision = 7;
const afterRevision = 8;
const beforeETag = `"passport-${storeID}-${beforeRevision}"`;

function jsonResponse(body, status = 200, headers = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ...headers },
  });
}

function recoveryStorage() {
  const values = new Map();
  return {
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => { values.set(key, value); },
    removeItem: (key) => { values.delete(key); },
    savedValues: () => [...values.values()],
  };
}

function savedItem(overrides = {}) {
  return {
    id: "ctx-synthetic-01",
    kind: "note",
    versions: [{
      number: 1,
      title: "Rate policy",
      body: "Keep the hourly rate at seventeen dollars.",
      saved_at: "2026-11-04T12:01:00Z",
      provenance: {
        source_id: source.source_ref,
        source_kind: "gmail",
        source_ref: source.source_ref,
        message_ref: message.message_ref,
        source_sha256: source.sha256,
        message_sha256: messageSHA256,
        start_byte: selection.startByte,
        end_byte: selection.endByte,
        quote_sha256: quoteSHA256,
        capture_mode: "owner_selected",
        review_state: "owner_reviewed",
        ...overrides.provenance,
      },
    }],
    ...Object.fromEntries(Object.entries(overrides).filter(([key]) => key !== "provenance")),
  };
}

function passportSnapshot(revision, items = []) {
  return { store_id: storeID, revision, items };
}

function qualifiedStatus() {
  return {
    configured: true,
    context_available: true,
    storage: { state: "synthetic-contract-test", locked: false, real_data_import_allowed: true, reason: "synthetic fixture only" },
  };
}

test("mounted passage review exposes exact source text and blocks save without owner verification", () => {
  const markup = renderToStaticMarkup(React.createElement(component.GmailPassportPassageReview, {
    source, message, ownerVerified: false,
  }));
  assert.match(markup, /Save reviewed passage to Passport/);
  assert.match(markup, /Select an exact passage from \[SYNTHETIC\] Rate note/);
  assert.match(markup, /Verify the BHG owner session before Passport save is available/);
  assert.match(markup, /no memory fallback/);
  assert.match(markup, /Caf\u00e9 policy at \$17 per hour/);
  assert.doesNotMatch(markup, /Save to protected Passport/);
});

test("mounted passage review labels a changing source boundary and requires fresh protected readback for save", () => {
  const stale = renderToStaticMarkup(React.createElement(component.GmailPassportPassageReview, {
    source, message, ownerVerified: true, sourceReadAllowed: false, passportSaveAllowed: false,
  }));
  assert.match(stale, /source review is no longer current for Passport save/);
  assert.match(stale, /A retained BHG copy can be reviewed after Gmail disconnect/);
  const current = renderToStaticMarkup(React.createElement(component.GmailPassportPassageReview, {
    source, message, ownerVerified: true, sourceReadAllowed: false, passportSaveAllowed: true,
  }));
  assert.doesNotMatch(current, /source review is no longer current for Passport save/,
    "a freshly reopened retained BHG copy does not require a new Google provider read");
});

test("agent handoff contains only an exact selected passage binding from a matching reference wake", async () => {
  const event = await component.buildGmailAgentSourceSelection({
    source,
    message,
    selection,
    wake: {
      source_ref: source.source_ref,
      source_sha256: source.sha256,
      event_id: "evt-synthetic-wake-01",
      wake_payload_sha256: "c".repeat(64),
    },
    ownerVerified: true,
    sourceReadAllowed: true,
  });
  assert.deepEqual(event, {
    connector_id: "google_gmail",
    account_id: "gmail-current-owner-account",
    source: "gmail.connector",
    event_id: "evt-synthetic-wake-01",
    payload_sha256: "c".repeat(64),
    source_ref: source.source_ref,
    source_sha256: source.sha256,
    message_ref: message.message_ref,
    start_byte: selection.startByte,
    end_byte: selection.endByte,
    passage_sha256: quoteSHA256,
  });
  assert.equal(JSON.stringify(event).includes(quote), false);
  assert.equal(JSON.stringify(event).includes(message.body_text), false);

  for (const overrides of [
    { ownerVerified: false },
    { sourceReadAllowed: false },
    { wake: null },
    { wake: { source_ref: "other-source", source_sha256: source.sha256, event_id: "evt-other", wake_payload_sha256: "c".repeat(64) } },
    { wake: { source_ref: source.source_ref, source_sha256: source.sha256, event_id: "evt-bad", wake_payload_sha256: "not-a-digest" } },
    { selection: { ...selection, quote: "different bytes" } },
  ]) {
    assert.equal(await component.buildGmailAgentSourceSelection({
      source,
      message,
      selection,
      wake: {
        source_ref: source.source_ref,
        source_sha256: source.sha256,
        event_id: "evt-synthetic-wake-01",
        wake_payload_sha256: "c".repeat(64),
      },
      ownerVerified: true,
      sourceReadAllowed: true,
      ...overrides,
    }), null);
  }
});

test("save binds the exact UTF-8 message passage to the protected Passport revision and fresh readback", async () => {
  const requests = [];
  const item = savedItem();
  const mutation = { item, store_id: storeID, revision: afterRevision, readback_verified: true };
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, init });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status" && method === "GET") return jsonResponse(qualifiedStatus());
    if (url === "/api/v1/passport/context/items" && method === "GET") {
      return requests.filter((request) => request.url === url).length === 1
        ? jsonResponse(passportSnapshot(beforeRevision), 200, { ETag: beforeETag })
        : jsonResponse(passportSnapshot(afterRevision, [item]), 200, { ETag: `"passport-${storeID}-${afterRevision}"` });
    }
    if (url === `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}` && method === "POST") {
      assert.equal(init.credentials, "same-origin");
      assert.equal(init.cache, "no-store");
      assert.equal(new Headers(init.headers).get("If-Match"), beforeETag);
      assert.deepEqual(JSON.parse(init.body), {
        title: "Rate policy",
        body: "Keep the hourly rate at seventeen dollars.",
        start_byte: selection.startByte,
        end_byte: selection.endByte,
        quote,
        confirm_exact_passage: true,
      });
      return jsonResponse(mutation, 201, { ETag: `"passport-${storeID}-${afterRevision}"` });
    }
    throw new Error(`Unexpected synthetic request: ${method} ${url}`);
  };

  const receipt = await component.saveGmailPassageToPassport({
    source, message, selection, title: " Rate policy ", body: " Keep the hourly rate at seventeen dollars. ", fetcher,
  });
  assert.deepEqual(receipt, {
    item_id: item.id,
    store_id: storeID,
    revision: afterRevision,
    source_ref: source.source_ref,
    source_sha256: source.sha256,
    message_ref: message.message_ref,
    message_sha256: messageSHA256,
    start_byte: selection.startByte,
    end_byte: selection.endByte,
    quote_sha256: quoteSHA256,
  });
  assert.deepEqual(requests.map(({ url, method }) => [method, url]), [
    ["GET", "/api/v1/owner-session/status"],
    ["GET", "/api/v1/passport/data/status"],
    ["GET", "/api/v1/passport/context/items"],
    ["POST", `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}`],
    ["GET", "/api/v1/passport/context/items"],
  ]);
  assert.ok(requests.every(({ url }) => !url.includes("google") && !url.includes("gmail/account") && !url.includes("connect")),
    "Passport save uses no Google login, token, mailbox, or provider request");
});

test("remounted passage review accepts only the exact stored idempotent replay without another item", async () => {
  const item = savedItem();
  const calls = [];
  const fetcher = async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    calls.push([method, path]);
    if (path === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (path === "/api/v1/passport/data/status") return jsonResponse(qualifiedStatus());
    if (path === "/api/v1/passport/context/items") {
      return jsonResponse(passportSnapshot(afterRevision, [item]), 200, { ETag: `"passport-${storeID}-${afterRevision}"` });
    }
    if (method === "POST" && path.includes("/context/gmail/")) {
      assert.equal(new Headers(init.headers).get("If-Match"), `"passport-${storeID}-${afterRevision}"`);
      return jsonResponse({ item, store_id: storeID, revision: afterRevision, readback_verified: true, replayed: true }, 200);
    }
    throw new Error(`Unexpected synthetic request: ${method} ${path}`);
  };
  const receipt = await component.saveGmailPassageToPassport({
    source, message, selection, title: "Rate policy", body: "Keep the hourly rate at seventeen dollars.", fetcher,
  });
  assert.equal(receipt.item_id, item.id);
  assert.equal(receipt.revision, afterRevision);
  assert.equal(receipt.replayed, true);
  assert.equal(calls.filter(([method]) => method === "POST").length, 1);
  assert.equal(calls.filter(([method]) => method === "GET").length, 4);
});

test("owner denial and an unqualified protected store stop before Passport write", async () => {
  const ownerDeniedCalls = [];
  await assert.rejects(component.saveGmailPassageToPassport({
    source, message, selection, title: "Rate policy", body: "Reviewed wording.",
    fetcher: async (input) => {
      ownerDeniedCalls.push(String(input));
      return jsonResponse({ verified: false });
    },
  }), /Verify the BHG owner session/);
  assert.deepEqual(ownerDeniedCalls, ["/api/v1/owner-session/status"]);

  const unqualifiedCalls = [];
  await assert.rejects(component.saveGmailPassageToPassport({
    source, message, selection, title: "Rate policy", body: "Reviewed wording.",
    fetcher: async (input) => {
      const url = String(input);
      unqualifiedCalls.push(url);
      if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
      if (url === "/api/v1/passport/data/status") return jsonResponse({
        configured: true,
        context_available: false,
        storage: { state: "synthetic-only-unqualified", locked: false, real_data_import_allowed: false, reason: "synthetic store is not qualified" },
      });
      throw new Error(`Unqualified storage must stop before ${url}`);
    },
  }), /not qualified.*did not save personal context/);
  assert.deepEqual(unqualifiedCalls, ["/api/v1/owner-session/status", "/api/v1/passport/data/status"]);

  const unavailableCalls = [];
  await assert.rejects(component.saveGmailPassageToPassport({
    source, message, selection, title: "Rate policy", body: "Reviewed wording.",
    fetcher: async (input) => {
      const url = String(input);
      unavailableCalls.push(url);
      if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
      if (url === "/api/v1/passport/data/status") return jsonResponse({ error: "protected Passport service unavailable" }, 503);
      throw new Error(`Unavailable storage must stop before ${url}`);
    },
  }), /protected Passport service unavailable/);
  assert.deepEqual(unavailableCalls, ["/api/v1/owner-session/status", "/api/v1/passport/data/status"]);
});

test("missing snapshot ETag, stale write, and mismatched provenance readback cannot report success", async () => {
  const missingETagCalls = [];
  await assert.rejects(component.saveGmailPassageToPassport({
    source, message, selection, title: "Rate policy", body: "Reviewed wording.",
    fetcher: async (input) => {
      const url = String(input);
      missingETagCalls.push(url);
      if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
      if (url === "/api/v1/passport/data/status") return jsonResponse(qualifiedStatus());
      if (url === "/api/v1/passport/context/items") return jsonResponse(passportSnapshot(beforeRevision));
      throw new Error(`Missing ETag must stop before ${url}`);
    },
  }), /complete protected Passport snapshot/);
  assert.equal(missingETagCalls.some((url) => url.includes("/context/gmail/")), false);

  const staleCalls = [];
  await assert.rejects(component.saveGmailPassageToPassport({
    source, message, selection, title: "Rate policy", body: "Reviewed wording.",
    fetcher: async (input, init = {}) => {
      const url = String(input);
      staleCalls.push([init.method ?? "GET", url]);
      if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
      if (url === "/api/v1/passport/data/status") return jsonResponse(qualifiedStatus());
      if (url === "/api/v1/passport/context/items") return jsonResponse(passportSnapshot(beforeRevision), 200, { ETag: beforeETag });
      if (url.includes("/context/gmail/") && init.method === "POST") return jsonResponse({ error: "Passport changed" }, 409);
      throw new Error(`Unexpected synthetic request: ${init.method ?? "GET"} ${url}`);
    },
  }), /Passport changed/);
  assert.deepEqual(staleCalls, [
    ["GET", "/api/v1/owner-session/status"],
    ["GET", "/api/v1/passport/data/status"],
    ["GET", "/api/v1/passport/context/items"],
    ["POST", `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}`],
  ]);
  assert.equal(staleCalls.filter(([method]) => method === "POST").length, 1);

  const wrongReadback = savedItem({ provenance: { message_ref: "gm-msg-other" } });
  const wrongReadbackCalls = [];
  await assert.rejects(component.saveGmailPassageToPassport({
    source, message, selection, title: "Rate policy", body: "Keep the hourly rate at seventeen dollars.",
    fetcher: async (input, init = {}) => {
      const url = String(input);
      wrongReadbackCalls.push([init.method ?? "GET", url]);
      if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
      if (url === "/api/v1/passport/data/status") return jsonResponse(qualifiedStatus());
      if (url === "/api/v1/passport/context/items") {
        return wrongReadbackCalls.filter(([, path]) => path === url).length === 1
          ? jsonResponse(passportSnapshot(beforeRevision), 200, { ETag: beforeETag })
          : jsonResponse(passportSnapshot(afterRevision, [wrongReadback]), 200, { ETag: `"passport-${storeID}-${afterRevision}"` });
      }
      if (url.includes("/context/gmail/") && init.method === "POST") {
        return jsonResponse({ item: savedItem(), store_id: storeID, revision: afterRevision, readback_verified: true }, 201);
      }
      throw new Error(`Unexpected synthetic request: ${init.method ?? "GET"} ${url}`);
    },
  }), /Fresh Passport readback did not match/);
});

test("lost Passport create response locks the exact review and resolves through GET-only unique readback", async () => {
  const calls = [];
  const item = savedItem();
  let committed = false;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    calls.push([method, url]);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status") return jsonResponse(qualifiedStatus());
    if (url === "/api/v1/passport/context/items") return committed
      ? jsonResponse(passportSnapshot(afterRevision, [item]), 200, { ETag: `"passport-${storeID}-${afterRevision}"` })
      : jsonResponse(passportSnapshot(beforeRevision), 200, { ETag: beforeETag });
    if (method === "POST" && url.includes("/context/gmail/")) {
      committed = true;
      throw new Error("synthetic response lost after commit");
    }
    throw new Error(`Unexpected synthetic request: ${method} ${url}`);
  };
  const input = { source, message, selection, title: "Rate policy", body: "Keep the hourly rate at seventeen dollars.", fetcher };
  const session = new component.GmailPassportSaveSession();
  await assert.rejects(session.save(input), /outcome is unknown/i);
  const pending = session.pendingReview();
  assert.equal(pending.sourceRef, source.source_ref);
  assert.equal(pending.messageRef, message.message_ref);
  assert.equal(pending.beforeRevision, beforeRevision);
  assert.equal(pending.title, input.title);
  const notice = renderToStaticMarkup(React.createElement(component.GmailPassportSavePendingNotice, { review: pending, busy: false, onRecheck() {} }));
  assert.match(notice, /Save outcome unknown/);
  assert.match(notice, /Read exact Passport status/);
  assert.match(notice, /durable.*create journal/i);
  assert.doesNotMatch(notice, /no durable idempotency key/i);
  assert.doesNotMatch(notice, /Retry save/);

  await assert.rejects(session.save(input), /blocked.*unknown/i);
  const result = await session.recheck(fetcher);
  assert.equal(result.state, "observed_exact_item");
  assert.equal(result.receipt.item_id, item.id);
  assert.equal(session.pendingReview(), null);
  assert.equal(session.recoveryState().state, "none", "GET-only exact readback clears the pending fingerprint");
  assert.equal(calls.filter(([method]) => method === "POST").length, 1);
  assert.deepEqual(calls.slice(-3), [
    ["GET", "/api/v1/owner-session/status"],
    ["GET", "/api/v1/passport/data/status"],
    ["GET", "/api/v1/passport/context/items"],
  ]);
});

test("invalid or unwritable remount fingerprints stop before a Passport create", async () => {
  const input = { source, message, selection, title: "Rate policy", body: "Keep the hourly rate at seventeen dollars." };
  const corrupt = recoveryStorage();
  corrupt.setItem("bhg.gmail.passport-pending.v1", JSON.stringify({ version: 1, title: "unexpected private text" }));
  const requests = [];
  const forbiddenFetcher = async (path) => {
    requests.push(String(path));
    throw new Error("An invalid fingerprint must not reach the service.");
  };
  const invalidSession = new component.GmailPassportSaveSession(corrupt);
  assert.equal(invalidSession.recoveryState().state, "invalid");
  await assert.rejects(invalidSession.save({ ...input, fetcher: forbiddenFetcher }), /pending exact Passport save/i);
  assert.deepEqual(requests, []);
  const invalidHTML = renderToStaticMarkup(React.createElement(component.GmailPassportPassageReview, {
    source, message, ownerVerified: true, recoveryStorage: corrupt,
  }));
  assert.match(invalidHTML, /cannot retain or verify the exact save fingerprint/);
  assert.doesNotMatch(invalidHTML, /Save to protected Passport/);

  const unwritable = { getItem: () => null, setItem: () => { throw new Error("synthetic storage denied"); }, removeItem: () => {} };
  const writeCalls = [];
  const fetcher = async (path, init = {}) => {
    const url = String(path);
    writeCalls.push([init.method ?? "GET", url]);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status") return jsonResponse(qualifiedStatus());
    if (url === "/api/v1/passport/context/items") return jsonResponse(passportSnapshot(beforeRevision), 200, { ETag: beforeETag });
    throw new Error(`Unwritable recovery storage must stop before ${url}`);
  };
  const unwritableSession = new component.GmailPassportSaveSession(unwritable);
  await assert.rejects(unwritableSession.save({ ...input, fetcher }), /could not retain the exact save fingerprint.*No create request was sent/i);
  assert.ok(writeCalls.every(([method]) => method === "GET"));
});

test("lost create response reopens through the durable journal with one exact cited item", async () => {
  const item = savedItem();
  const durableStore = { revision: beforeRevision, items: [], creates: new Map(), mutations: 0, replayReads: 0 };
  const browserStorage = recoveryStorage();
  const requests = [];
  const makeService = (loseFirstResponse) => async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    requests.push({ path, method, body: init.body });
    if (path === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (path === "/api/v1/passport/data/status") return jsonResponse(qualifiedStatus());
    if (path === "/api/v1/passport/context/items" && method === "GET") {
      return jsonResponse(passportSnapshot(durableStore.revision, durableStore.items), 200, {
        ETag: `"passport-${storeID}-${durableStore.revision}"`,
      });
    }
    if (path === `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}` && method === "POST") {
      const request = JSON.parse(init.body);
      assert.deepEqual(request, {
        title: "Rate policy", body: "Keep the hourly rate at seventeen dollars.",
        start_byte: selection.startByte, end_byte: selection.endByte,
        quote, confirm_exact_passage: true,
      }, "the reopened create reuses the exact owner-reviewed passage and wording");
      const requestKey = new Headers(init.headers).get("Idempotency-Key");
      assert.match(requestKey, /^[a-f0-9]{64}$/u, "the browser sends only an exact-request digest as the protected journal key");
      const requestSHA = sha256(JSON.stringify([storeID, path, request]));
      const prior = durableStore.creates.get(requestKey);
      if (prior) {
        if (prior.requestSHA !== requestSHA) return jsonResponse({ error: "journal key is bound to a different request" }, 409);
        durableStore.replayReads += 1;
        assert.equal(new Headers(init.headers).get("If-Match"), `"passport-${storeID}-${durableStore.revision}"`);
        const originalItem = durableStore.items.find((candidate) => candidate.id === prior.itemID);
        assert.ok(originalItem, "the journal can replay only an item retained in the protected store");
        return jsonResponse({ item: originalItem, store_id: storeID, revision: prior.revision, readback_verified: true, replayed: true }, 200);
      }
      assert.equal(new Headers(init.headers).get("If-Match"), beforeETag);
      durableStore.mutations += 1;
      durableStore.revision += 1;
      durableStore.items = [item];
      durableStore.creates.set(requestKey, { itemID: item.id, revision: durableStore.revision, requestSHA });
      if (loseFirstResponse) throw new Error("synthetic response lost after the journal committed");
      return jsonResponse({ item, store_id: storeID, revision: durableStore.revision, readback_verified: true }, 201);
    }
    throw new Error(`Unexpected synthetic journal request: ${method} ${path}`);
  };
  const firstSession = new component.GmailPassportSaveSession(browserStorage);
  const input = { source, message, selection, title: "Rate policy", body: "Keep the hourly rate at seventeen dollars." };
  await assert.rejects(firstSession.save({ ...input, fetcher: makeService(true) }), /outcome is unknown/i);
  assert.ok(firstSession.pendingReview(), "the original mounted review remains locked after the lost response");
  assert.equal(durableStore.mutations, 1);
  assert.equal(durableStore.items.length, 1);
  const pending = firstSession.recoveryState();
  assert.equal(pending.state, "ready", "only a bounded fingerprint survives the component remount");
  assert.equal(pending.review.storeID, storeID);
  assert.equal(pending.review.sourceSHA256, source.sha256);
  assert.equal(pending.review.messageSHA256, messageSHA256);
  assert.equal(pending.review.quoteSHA256, quoteSHA256);
  assert.deepEqual(Object.keys(pending.review).sort(), [
    "beforeRevision", "messageSHA256", "quoteSHA256", "reviewSHA256", "sourceSHA256", "storeID", "version",
  ].sort(), "the retained marker has no provider handles, byte offsets, or reviewed wording");
  assert.equal(browserStorage.savedValues().length, 1);
  assert.doesNotMatch(browserStorage.savedValues()[0], /Rate policy|seventeen dollars|Caf\u00e9 policy|\[SYNTHETIC\]|gm-src-synthetic|gm-msg-synthetic|"quote"|"title"|"body"/,
    "session storage retains no message, quote, title, or owner wording");

  const reopenedSession = new component.GmailPassportSaveSession(browserStorage);
  assert.equal(reopenedSession.recoveryState().state, "ready");
  const reopenedHTML = renderToStaticMarkup(React.createElement(component.GmailPassportPassageReview, {
    source, message, ownerVerified: true, recoveryStorage: browserStorage,
  }));
  assert.match(reopenedHTML, /Previous Passport save outcome unknown/);
  assert.match(reopenedHTML, /Reselect the same passage and re-enter the identical title and wording/);
  assert.doesNotMatch(reopenedHTML, /Save to protected Passport/);
  await assert.rejects(reopenedSession.save({ ...input, fetcher: makeService(false) }), /pending exact Passport save/i);
  const callsBeforeMismatch = requests.length;
  await assert.rejects(reopenedSession.recoverExact({ ...input, body: "Different owner wording.", fetcher: makeService(false) }), /differs from the pending exact save/i);
  const changedQuote = "policy at $17";
  const changedStart = messageBody.indexOf(changedQuote);
  const changedSelection = {
    startByte: new TextEncoder().encode(messageBody.slice(0, changedStart)).byteLength,
    endByte: new TextEncoder().encode(messageBody.slice(0, changedStart + changedQuote.length)).byteLength,
    quote: changedQuote,
  };
  await assert.rejects(reopenedSession.recoverExact({ ...input, selection: changedSelection, fetcher: makeService(false) }), /differs from the pending exact save/i);
  await assert.rejects(reopenedSession.recoverExact({ ...input, message: { ...message, body_text: `${message.body_text} Changed bytes.` }, fetcher: makeService(false) }), /differs from the pending exact save/i);
  await assert.rejects(reopenedSession.recoverExact({ ...input, source: { ...source, sha256: "b".repeat(64) }, fetcher: makeService(false) }), /differs from the pending exact save/i);
  assert.equal(requests.length, callsBeforeMismatch, "changed wording, passage, message bytes, or source digest is rejected before any owner, store, or create request");
  assert.equal(durableStore.mutations, 1);

  const changedStoreCalls = [];
  const changedStoreFetcher = async (path, init = {}) => {
    const url = String(path);
    changedStoreCalls.push([init.method ?? "GET", url]);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status") return jsonResponse(qualifiedStatus());
    if (url === "/api/v1/passport/context/items") {
      return jsonResponse({ store_id: "pp-synthetic-replaced-store", revision: 0, items: [] }, 200, {
        ETag: '"passport-pp-synthetic-replaced-store-0"',
      });
    }
    throw new Error(`Replaced store must not receive ${init.method ?? "GET"} ${url}`);
  };
  await assert.rejects(reopenedSession.recoverExact({ ...input, fetcher: changedStoreFetcher }), /store changed.*No create request was sent/i);
  assert.ok(changedStoreCalls.every(([method]) => method === "GET"), "store identity drift stops before POST");
  assert.equal(reopenedSession.recoveryState().state, "ready");

  const receipt = await reopenedSession.recoverExact({ ...input, fetcher: makeService(false) });
  assert.equal(receipt.replayed, true, "only the protected journal may identify this as an exact replay");
  assert.equal(receipt.item_id, item.id);
  assert.equal(receipt.revision, afterRevision, "the replay reports the original create revision");
  assert.equal(receipt.source_ref, source.source_ref);
  assert.equal(receipt.message_sha256, messageSHA256);
  assert.equal(receipt.quote_sha256, quoteSHA256);
  assert.equal(durableStore.mutations, 1, "reopening and replaying does not create another item");
  assert.equal(durableStore.items.length, 1);
  assert.equal(durableStore.replayReads, 1);
  assert.equal(reopenedSession.recoveryState().state, "none", "verified exact replay clears the browser fingerprint");
  assert.equal(browserStorage.savedValues().length, 0);
  assert.deepEqual(requests.map(({ method, path }) => [method, path]), [
    ["GET", "/api/v1/owner-session/status"], ["GET", "/api/v1/passport/data/status"],
    ["GET", "/api/v1/passport/context/items"], ["POST", `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}`],
    ["GET", "/api/v1/owner-session/status"], ["GET", "/api/v1/passport/data/status"],
    ["GET", "/api/v1/passport/context/items"], ["POST", `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}`],
    ["GET", "/api/v1/passport/context/items"],
  ]);
  assert.ok(requests.every(({ path }) => !path.startsWith("/api/v1/gmail/") && !path.includes("/send") && !path.includes("/messages/")),
    "replay checks only owner/Passport APIs and never writes to Gmail");
});

test("ambiguous create stays locked when exact revision, provenance, or unique new item is unproven", async (t) => {
  const exact = savedItem();
  for (const [name, after] of [
    ["unchanged revision", passportSnapshot(beforeRevision, [])],
    ["advanced beyond one revision", passportSnapshot(afterRevision + 1, [exact])],
    ["wrong provenance", passportSnapshot(afterRevision, [savedItem({ provenance: { message_ref: "gm-msg-other" } })])],
    ["duplicate exact matches", passportSnapshot(afterRevision, [exact, savedItem({ id: "ctx-synthetic-02" })])],
  ]) {
    await t.test(name, async () => {
      let posts = 0;
      const fetcher = async (input, init = {}) => {
        const url = String(input);
        if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
        if (url === "/api/v1/passport/data/status") return jsonResponse(qualifiedStatus());
        if (url === "/api/v1/passport/context/items") return posts
          ? jsonResponse(after, 200, { ETag: `"passport-${after.store_id}-${after.revision}"` })
          : jsonResponse(passportSnapshot(beforeRevision), 200, { ETag: beforeETag });
        if (init.method === "POST") {
          posts += 1;
          throw new Error("synthetic unknown create response");
        }
        throw new Error(`Unexpected synthetic request: ${init.method ?? "GET"} ${url}`);
      };
      const input = { source, message, selection, title: "Rate policy", body: "Keep the hourly rate at seventeen dollars.", fetcher };
      const session = new component.GmailPassportSaveSession();
      await assert.rejects(session.save(input), /outcome is unknown/i);
      assert.deepEqual(await session.recheck(fetcher), { state: "unknown" });
      assert.ok(session.pendingReview(), "the exact review remains locked");
      await assert.rejects(session.save(input), /blocked.*unknown/i);
      assert.equal(posts, 1, "recheck and a blocked retry never send a second create POST");
    });
  }
});

test("successful create response followed by failed readback remains locked until GET-only recovery", async () => {
  const item = savedItem();
  let posts = 0;
  let readsAfterPost = 0;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status") return jsonResponse(qualifiedStatus());
    if (url === "/api/v1/passport/context/items") {
      if (!posts) return jsonResponse(passportSnapshot(beforeRevision), 200, { ETag: beforeETag });
      readsAfterPost += 1;
      return readsAfterPost === 1
        ? jsonResponse({ error: "synthetic readback unavailable" }, 503)
        : jsonResponse(passportSnapshot(afterRevision, [item]), 200, { ETag: `"passport-${storeID}-${afterRevision}"` });
    }
    if (init.method === "POST") {
      posts += 1;
      return jsonResponse({ item, store_id: storeID, revision: afterRevision, readback_verified: true }, 201);
    }
    throw new Error(`Unexpected synthetic request: ${init.method ?? "GET"} ${url}`);
  };
  const input = { source, message, selection, title: "Rate policy", body: "Keep the hourly rate at seventeen dollars.", fetcher };
  const session = new component.GmailPassportSaveSession();
  await assert.rejects(session.save(input), /outcome is unknown/i);
  assert.ok(session.pendingReview());
  await assert.rejects(session.save(input), /blocked.*unknown/i);
  assert.equal((await session.recheck(fetcher)).state, "observed_exact_item");
  assert.equal(posts, 1);
});
