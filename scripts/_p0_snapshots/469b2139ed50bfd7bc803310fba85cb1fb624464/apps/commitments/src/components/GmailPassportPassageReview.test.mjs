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
const beforeETag = `"${storeID}-r${beforeRevision}"`;

function jsonResponse(body, status = 200, headers = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ...headers },
  });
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
        : jsonResponse(passportSnapshot(afterRevision, [item]), 200, { ETag: `"${storeID}-r${afterRevision}"` });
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
      return jsonResponse(mutation, 201, { ETag: `"${storeID}-r${afterRevision}"` });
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
          : jsonResponse(passportSnapshot(afterRevision, [wrongReadback]), 200, { ETag: `"${storeID}-r${afterRevision}"` });
      }
      if (url.includes("/context/gmail/") && init.method === "POST") {
        return jsonResponse({ item: wrongReadback, store_id: storeID, revision: afterRevision, readback_verified: true }, 201);
      }
      throw new Error(`Unexpected synthetic request: ${init.method ?? "GET"} ${url}`);
    },
  }), /Fresh Passport readback did not match/);
});
