import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let gmailPassage;
let gmailReview;
let passport;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  gmailPassage = await vite.ssrLoadModule("/src/components/GmailPassportPassageReview.tsx");
  gmailReview = await vite.ssrLoadModule("/src/components/GmailSourceReviewPanel.tsx");
  passport = await vite.ssrLoadModule("/src/components/PassportPersonalDataPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const storeID = "passport-synthetic-store-01";
const source = { source_ref: "gm-src-synthetic-01", sha256: "a".repeat(64) };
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

function jsonResponse(body, status = 200, headers = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ...headers },
  });
}

function snapshot(revision, items = []) {
  return { store_id: storeID, revision, items };
}

function currentStoreETag(revision) {
  return `"passport-${storeID}-${revision}"`;
}

function sourceForgetReview(preview, revision = 7, siblingSources = [], siblingContext = []) {
  return { preview, etag: currentStoreETag(revision), siblingSources, siblingContext };
}

function syntheticPassportItem({ title, body, savedAt }) {
  return {
    id: "ctx-synthetic-gmail-01",
    kind: "note",
    versions: [{
      number: 1,
      title,
      body,
      saved_at: savedAt,
      provenance: {
        source_id: source.source_ref,
        source_kind: "gmail",
        source_ref: source.source_ref,
        source_sha256: source.sha256,
        message_ref: message.message_ref,
        message_sha256: messageSHA256,
        start_byte: selection.startByte,
        end_byte: selection.endByte,
        quote_sha256: quoteSHA256,
        capture_mode: "owner_selected",
        review_state: "owner_reviewed",
      },
    }],
  };
}

function syntheticSiblingPassportItem() {
  const sourceText = "[SYNTHETIC] side note: retain the approved table.";
  const quote = "approved table";
  const startByte = Buffer.byteLength(sourceText.slice(0, sourceText.indexOf(quote)), "utf8");
  const endByte = startByte + Buffer.byteLength(quote, "utf8");
  const sourceRef = "gm-src-synthetic-sibling-02";
  return {
    id: "ctx-synthetic-gmail-sibling-02",
    kind: "note",
    versions: [{
      number: 1,
      title: "Sibling synthetic rate note",
      body: "Keep this unrelated synthetic context item.",
      saved_at: "2026-11-04T12:02:00Z",
      provenance: {
        source_id: sourceRef,
        source_kind: "gmail",
        source_ref: sourceRef,
        source_sha256: sha256(sourceText),
        message_ref: "gm-msg-synthetic-sibling-02",
        message_sha256: sha256(sourceText),
        start_byte: startByte,
        end_byte: endByte,
        quote_sha256: sha256(quote),
        capture_mode: "owner_selected",
        review_state: "owner_reviewed",
      },
    }],
  };
}

test("owner-selected Passport source mounts the journal-backed passage review only for an exact retained citation", () => {
  const detail = {
    source: { ...source },
    thread: { source_ref: source.source_ref, sha256: source.sha256, messages: [message] },
  };
  const onSaveVerified = () => {};
  const props = { source, detail, message, ownerVerified: true, storageAllowed: true, onSaveVerified };
  const exact = passport.PassportOwnerSelectedGmailSave(props);
  assert.equal(exact.type, gmailPassage.GmailPassportPassageReview,
    "the mounted Passport create path uses the exact-request journal and readback consumer");
  assert.equal(exact.props.passportSaveAllowed, true);
  assert.equal(exact.props.onSaveVerified, onSaveVerified,
    "a verified journal receipt refreshes the parent Passport item list");
  assert.match(renderToStaticMarkup(exact), /Save reviewed passage to Passport/);

  for (const changed of [
    { ...props, detail: { ...detail, source: { ...source, source_ref: "gm-src-synthetic-other" } } },
    { ...props, detail: { ...detail, source: { ...source, sha256: "f".repeat(64) } } },
    { ...props, detail: { ...detail, thread: { ...detail.thread, sha256: "e".repeat(64) } } },
    { ...props, message: { ...message, body_text: "[SYNTHETIC] changed passage" } },
    { ...props, detail: { ...detail, thread: { ...detail.thread, messages: [message, { ...message }] } } },
    { ...props, ownerVerified: false },
    { ...props, storageAllowed: false },
  ]) {
    const locked = passport.PassportOwnerSelectedGmailSave(changed);
    assert.equal(locked.props.passportSaveAllowed, false);
    assert.match(renderToStaticMarkup(locked), /source review is no longer current|Verify the BHG owner session/i);
  }
  assert.match(renderToStaticMarkup(passport.PassportOwnerSelectedGmailSave({
    ...props, detail: { ...detail, source: { ...source, sha256: "f".repeat(64) } },
  })), /source review is no longer current/i);
});

test("Gmail passage save appears in Passport with exact citation after a fresh list reload", async () => {
  const requests = [];
  const title = "Rate policy";
  const body = "Keep the hourly rate at seventeen dollars.";
  let revision = 7;
  let item = null;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, init });

    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status" && method === "GET") return jsonResponse({
      configured: true,
      context_available: true,
      storage: { locked: false, real_data_import_allowed: true },
    });
    if (url === "/api/v1/passport/context/items" && method === "GET") {
      return jsonResponse(snapshot(revision, item ? [item] : []), 200, { ETag: currentStoreETag(revision) });
    }
    if (url === `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}` && method === "POST") {
      assert.equal(new Headers(init.headers).get("If-Match"), currentStoreETag(revision));
      const payload = JSON.parse(init.body);
      assert.deepEqual(payload, {
        title,
        body,
        start_byte: selection.startByte,
        end_byte: selection.endByte,
        quote,
        confirm_exact_passage: true,
      });
      revision += 1;
      item = syntheticPassportItem({ title, body, savedAt: "2026-11-04T12:01:00Z" });
      return jsonResponse({ item, store_id: storeID, revision, readback_verified: true }, 201, { ETag: currentStoreETag(revision) });
    }
    throw new Error(`Unexpected synthetic request: ${method} ${url}`);
  };

  const receipt = await gmailPassage.saveGmailPassageToPassport({
    source,
    message,
    selection,
    title,
    body,
    fetcher,
  });
  assert.equal(receipt.item_id, item.id);
  assert.equal(receipt.revision, 8);
  assert.equal(receipt.message_ref, message.message_ref);
  assert.equal(receipt.message_sha256, messageSHA256);
  assert.equal(receipt.quote_sha256, quoteSHA256);

  const afterSave = await passport.loadPassportContextItems(fetcher);
  assert.equal(afterSave.snapshot.revision, 8);
  assert.equal(afterSave.snapshot.items.length, 1);
  const expected = {
    title,
    body,
    source,
    message,
    selection,
    messageSHA256,
    quoteSHA256,
    captureMode: "owner_selected",
    modelName: undefined,
    modelDigest: undefined,
    modelQualificationStatus: undefined,
    reviewState: "owner_reviewed",
  };
  assert.equal(passport.passportItemReadbackMatches(afterSave.snapshot.items[0], expected), true);
  const visibleAfterSave = renderToStaticMarkup(React.createElement(passport.PassportSavedContextItemView, {
    item: afterSave.snapshot.items[0],
  }));

  const afterFreshReload = await passport.loadPassportContextItems(fetcher);
  assert.equal(afterFreshReload.snapshot.store_id, storeID);
  assert.equal(afterFreshReload.snapshot.revision, 8);
  assert.equal(afterFreshReload.snapshot.items.length, 1);
  assert.equal(passport.passportItemReadbackMatches(afterFreshReload.snapshot.items[0], expected), true);
  const visibleAfterReload = renderToStaticMarkup(React.createElement(passport.PassportSavedContextItemView, {
    item: afterFreshReload.snapshot.items[0],
  }));
  assert.equal(visibleAfterReload, visibleAfterSave, "the saved item and citation survive a fresh Passport list load");
  for (const value of [title, body, source.source_ref, message.message_ref, source.sha256, messageSHA256, quoteSHA256]) {
    assert.ok(visibleAfterReload.includes(value), `Passport item view should show ${value}`);
  }
  assert.match(visibleAfterReload, new RegExp(`${selection.startByte}–${selection.endByte}`));
  assert.match(visibleAfterReload, /owner reviewed/);
  assert.equal(requests.filter(({ url, method }) => url === "/api/v1/passport/context/items" && method === "GET").length, 4,
    "the save pre-read, save readback, Passport open, and fresh Passport reload are separate list requests");
  assert.ok(requests.filter(({ url }) => url === "/api/v1/passport/context/items").every(({ init }) =>
    init.credentials === "same-origin" && init.cache === "no-store"));

  const wrongMessageDigest = structuredClone(afterFreshReload.snapshot.items[0]);
  wrongMessageDigest.versions[0].provenance.message_sha256 = "f".repeat(64);
  assert.equal(passport.passportItemReadbackMatches(wrongMessageDigest, expected), false);
  const wrongQuoteDigest = structuredClone(afterFreshReload.snapshot.items[0]);
  wrongQuoteDigest.versions[0].provenance.quote_sha256 = "e".repeat(64);
  assert.equal(passport.passportItemReadbackMatches(wrongQuoteDigest, expected), false);
  const wrongSourceDigest = structuredClone(afterFreshReload.snapshot.items[0]);
  wrongSourceDigest.versions[0].provenance.source_sha256 = "d".repeat(64);
  assert.equal(passport.passportItemReadbackMatches(wrongSourceDigest, expected), false);
  const wrongSourceRef = structuredClone(afterFreshReload.snapshot.items[0]);
  wrongSourceRef.versions[0].provenance.source_ref = "gm-src-synthetic-other";
  assert.equal(passport.passportItemReadbackMatches(wrongSourceRef, expected), false);
});

test("synthetic Gmail consent, cited save recovery, disconnect, and scoped forget survive fresh consumer reads", async () => {
  const flowID = "synthetic-passport-journey-flow";
  const handle = "synthetic-passport-journey-thread";
  const account = {
    email: "owner@example.test", scope: gmailReview.GMAIL_READONLY_SCOPE, permission: "connected",
    connected_at: "2026-11-04T12:00:00Z",
  };
  const sourceSummary = { ...source, retrieved_at: "2026-11-04T12:00:00Z", byte_length: 512, message_count: 2 };
  const earlierMessage = {
    ...message,
    message_ref: "gm-msg-synthetic-earlier-01",
    subject: "[SYNTHETIC] Earlier unrelated message",
    date: "2026-11-04T11:00:00Z",
    body_text: "[SYNTHETIC] This earlier message is not the approved rate passage.",
  };
  const siblingItem = syntheticSiblingPassportItem();
  const siblingSource = {
    source_ref: siblingItem.versions[0].provenance.source_ref,
    sha256: siblingItem.versions[0].provenance.source_sha256,
    retrieved_at: "2026-11-04T12:00:00Z", byte_length: 128, message_count: 1,
  };
  const thread = {
    source_ref: source.source_ref, sha256: source.sha256, retrieved_at: sourceSummary.retrieved_at,
    duplicate: false, messages: [earlierMessage, message],
  };
  const selected = gmailReview.buildGmailSelection(
    gmailReview.defaultGmailSelectionForm(new Date("2026-11-04T12:00:00Z")),
  ).selection;
  const reviewedTitle = "Rate policy";
  const reviewedBody = "Keep the hourly rate at seventeen dollars.";
  const createdItem = syntheticPassportItem({ title: reviewedTitle, body: reviewedBody, savedAt: "2026-11-04T12:01:00Z" });
  const preview = {
    source_ref: source.source_ref, source_sha256: source.sha256, retrieved_at: sourceSummary.retrieved_at,
    message_count: 1,
    derived_context: [{ item_id: createdItem.id, title: reviewedTitle, body: reviewedBody, version_count: 1 }],
    blocking_context_item_ids: [], safe_to_forget: true, provider_message_deleted: false,
    backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased",
  };
  const requests = [];
  const state = { connected: false, captured: false, sourcePresent: true, revision: 7, items: [siblingItem], creates: 0, forgets: 0 };
  const sources = () => state.sourcePresent && state.captured ? [sourceSummary, siblingSource] : [siblingSource];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, init });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: true, expires_at: "2099-11-04T12:00:00Z" });
    if (url === "/api/v1/_broker/google/system-browser" && method === "POST") {
      assert.deepEqual(JSON.parse(init.body), { provider: "gmail", flow_id: flowID }, "only the exact owner-bound Gmail flow is handed to the system browser");
      return jsonResponse({ opened: true }, 202);
    }
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: state.connected, account: state.connected ? account : undefined });
    if (url === "/api/v1/gmail/connect" && method === "POST") return jsonResponse({ flow_id: flowID, scope: gmailReview.GMAIL_READONLY_SCOPE, expires_at: new Date(Date.now() + 180_000).toISOString() }, 202);
    if (url === `/api/v1/gmail/connect/${flowID}` && method === "GET") {
      state.connected = true;
      return jsonResponse({ connected: true, account });
    }
    if (url === "/api/v1/gmail/threads" && method === "POST") {
      assert.deepEqual(JSON.parse(init.body), selected, "only the reviewed bounded selection reaches the Gmail read API");
      return jsonResponse({
        threads: [{ thread_handle: handle, subject: message.subject, from: message.from, date: message.date, snippet: "Synthetic preview" }],
        selection: selected, listed_total: 1, selection_limit: selected.max_threads, attachment_policy: "excluded",
      });
    }
    if (url === `/api/v1/gmail/threads/${handle}/capture` && method === "POST") {
      state.captured = true;
      return jsonResponse(thread, 201);
    }
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources: sources(), limit: 20 });
    if (url === "/api/v1/gmail/sources?limit=100" && method === "GET") return jsonResponse({ sources: sources(), limit: 100 });
    if (url === `/api/v1/gmail/sources/${source.source_ref}` && method === "GET" && state.sourcePresent) return jsonResponse({ source: sourceSummary, thread });
    if (url === "/api/v1/gmail/account" && method === "DELETE") {
      state.connected = false;
      return jsonResponse({ disconnected: true, retained_source_count: 2, retained_source_count_capped: false, imported_sources_remain: true });
    }
    if (url === "/api/v1/passport/data/status" && method === "GET") return jsonResponse({
      configured: true, context_available: true, restart_recovery: "unqualified", source_backups_managed: false,
      real_mailbox_connected: state.connected,
      storage: { state: "available", locked: false, real_data_import_allowed: true, reason: "Synthetic test store only." },
    });
    if (url === "/api/v1/passport/context/items" && method === "GET") {
      return jsonResponse(snapshot(state.revision, state.items), 200, { ETag: currentStoreETag(state.revision) });
    }
    if (url === `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}` && method === "POST") {
      assert.equal(new Headers(init.headers).get("If-Match"), currentStoreETag(7));
      assert.deepEqual(JSON.parse(init.body), {
        title: reviewedTitle, body: reviewedBody, start_byte: selection.startByte, end_byte: selection.endByte,
        quote, confirm_exact_passage: true,
      });
      state.creates += 1;
      state.items = [...state.items, createdItem];
      state.revision = 8;
      throw new Error("synthetic save response lost after one committed item");
    }
    if (url === `/api/v1/passport/gmail-sources/${source.source_ref}/forget-preview` && method === "GET") {
      return jsonResponse(preview, 200, { ETag: currentStoreETag(8) });
    }
    if (url === `/api/v1/passport/gmail-sources/${source.source_ref}/forget` && method === "POST") {
      assert.equal(new Headers(init.headers).get("If-Match"), currentStoreETag(8));
      assert.deepEqual(JSON.parse(init.body), {
        source_sha256: source.sha256, expected_context_item_ids: [createdItem.id], confirm_exact_deletion: true,
      });
      state.forgets += 1;
      state.sourcePresent = false;
      state.items = [siblingItem];
      state.revision = 9;
      throw new Error("synthetic source-forget response lost after scoped deletion");
    }
    throw new Error(`Unexpected synthetic journey request: ${method} ${url}`);
  };

  const gmailSession = new gmailReview.GmailSourceReviewSession(fetcher);
  assert.equal(await gmailSession.checkOwnerSession(), true);
  assert.equal(await gmailSession.startConnect(), true);
  assert.equal(await gmailSession.waitForConsent(), true);
  assert.deepEqual(gmailSession.getSnapshot().account, account);
  assert.equal(await gmailSession.listThreads(selected), true);
  assert.equal(await gmailSession.captureThread(handle), true);
  assert.match(renderToStaticMarkup(React.createElement(gmailReview.default, { session: gmailSession })), /Save reviewed passage to Passport/);
  const detail = gmailSession.getSnapshot().sourceDetail;
  assert.equal(detail.source.sha256, source.sha256);
  assert.deepEqual(detail.thread.messages.map((candidate) => candidate.message_ref), [earlierMessage.message_ref, message.message_ref]);
  const selectedMessage = detail.thread.messages.find((candidate) => candidate.message_ref === message.message_ref);
  assert.ok(selectedMessage);
  assert.notEqual(selectedMessage.message_ref, detail.thread.messages[0].message_ref,
    "the exact saved message is selected by its stable reference, not by its position in the thread");
  assert.equal(selectedMessage.body_text, messageBody);
  const mountedPassportSave = passport.PassportOwnerSelectedGmailSave({
    source: sourceSummary, detail, message: selectedMessage,
    ownerVerified: true, storageAllowed: true, onSaveVerified: () => {},
  });
  assert.equal(mountedPassportSave.type, gmailPassage.GmailPassportPassageReview);
  assert.equal(mountedPassportSave.props.passportSaveAllowed, true);
  assert.match(renderToStaticMarkup(mountedPassportSave), /Save reviewed passage to Passport/);

  const saveSession = new gmailPassage.GmailPassportSaveSession();
  const saveInput = { source: detail.source, message: selectedMessage, selection, title: reviewedTitle, body: reviewedBody, fetcher };
  await assert.rejects(saveSession.save(saveInput), /outcome is unknown/i);
  assert.equal(state.creates, 1);
  const saveCallsBeforeReadback = requests.length;
  const saveRecovery = await saveSession.recheck(fetcher);
  assert.equal(saveRecovery.state, "observed_exact_item");
  assert.equal(saveRecovery.receipt.item_id, createdItem.id);
  assert.equal(saveRecovery.receipt.message_sha256, messageSHA256);
  assert.equal(saveRecovery.receipt.quote_sha256, quoteSHA256);
  assert.ok(requests.slice(saveCallsBeforeReadback).every(({ method }) => method === "GET"));
  const savedWorkspace = await passport.loadPassportWorkspace(fetcher);
  assert.equal(savedWorkspace.state, "ready");
  assert.equal(savedWorkspace.snapshot.revision, 8);
  const savedCitation = savedWorkspace.snapshot.items.find((item) => item.id === createdItem.id);
  assert.ok(savedCitation, "a fresh Passport workspace readback reopens the saved Gmail citation");
  assert.equal(passport.passportItemReadbackMatches(savedCitation, {
    title: reviewedTitle, body: reviewedBody, source: detail.source, message: selectedMessage, selection,
    messageSHA256, quoteSHA256, captureMode: "owner_selected", modelName: undefined,
    modelDigest: undefined, modelQualificationStatus: undefined, reviewState: "owner_reviewed",
  }), true, "reopened Passport provenance retains the exact non-first message and quoted UTF-8 byte span");
  assert.match(renderToStaticMarkup(React.createElement(passport.PassportSavedContextItemView, { item: createdItem })), new RegExp(quoteSHA256));
  const selectedSourceContext = renderToStaticMarkup(React.createElement(passport.PassportSelectedGmailSourceContext, {
    source: sourceSummary, items: savedWorkspace.snapshot.items,
  }));
  assert.match(selectedSourceContext, new RegExp(createdItem.id));
  assert.match(selectedSourceContext, new RegExp(message.message_ref));
  assert.match(selectedSourceContext, new RegExp(quoteSHA256));
  assert.doesNotMatch(selectedSourceContext, new RegExp(siblingItem.id), "the selected Gmail source links only its exact Passport item");

  assert.equal(await gmailSession.disconnect(), true);
  assert.equal(gmailSession.getSnapshot().access, "disconnected");
  assert.match(renderToStaticMarkup(React.createElement(gmailReview.default, { session: gmailSession })),
    /open Passport personal data and review that exact source deletion separately/,
    "the mounted Gmail consumer points to the separate scoped deletion review");
  assert.equal(await gmailSession.readSource(source.source_ref), true, "the captured BHG copy remains after Gmail disconnect");
  const sourceReview = await passport.previewPassportSourceForget(sourceSummary, fetcher);
  assert.deepEqual(sourceReview.preview.derived_context.map((item) => item.item_id), [createdItem.id]);
  assert.deepEqual(sourceReview.siblingSources.map((item) => item.source_ref), [siblingSource.source_ref]);
  assert.match(renderToStaticMarkup(React.createElement(passport.PassportSourceForgetReviewPanel, {
    review: sourceReview, pending: null, selectedSource: sourceSummary, currentEtag: savedWorkspace.etag, items: savedWorkspace.snapshot.items,
    busy: false, onClose: () => {}, onConfirm: () => {},
  })), new RegExp(createdItem.id));
  const forgetCallsBeforeReadback = requests.length;
  const forgetRecovery = await passport.confirmPassportSourceForgetAndReadBack(sourceReview, fetcher);
  assert.equal(forgetRecovery.state, "absent_after_unknown_response");
  assert.match(passport.passportSourceForgetRecoveryNotice(forgetRecovery, sourceReview), /No retry was sent/);
  const siblingContext = renderToStaticMarkup(React.createElement(passport.PassportSelectedGmailSourceContext, {
    source: siblingSource, items: forgetRecovery.workspace.snapshot.items,
  }));
  assert.match(siblingContext, new RegExp(siblingItem.id));
  assert.doesNotMatch(siblingContext, new RegExp(createdItem.id), "read-only recovery preserves only the unrelated linked item");
  assert.equal(state.forgets, 1);
  assert.ok(requests.slice(forgetCallsBeforeReadback).filter(({ method }) => method === "POST").length === 1);
  assert.equal(await gmailSession.refreshSources(), false, "the previously rendered passage closes after scoped source deletion");
  assert.equal(gmailSession.getSnapshot().sourceDetail, null);

  const reopenedGmail = new gmailReview.GmailSourceReviewSession(fetcher);
  assert.equal(await reopenedGmail.checkOwnerSession(), true);
  assert.equal(reopenedGmail.getSnapshot().access, "disconnected");
  assert.deepEqual(reopenedGmail.getSnapshot().sources.map((item) => item.source_ref), [siblingSource.source_ref]);
  const reopenedPassport = await passport.loadPassportWorkspace(fetcher);
  assert.equal(reopenedPassport.state, "ready");
  assert.equal(reopenedPassport.snapshot.revision, 9);
  assert.deepEqual(reopenedPassport.snapshot.items.map((item) => item.id), [siblingItem.id]);
  assert.equal(state.creates, 1);
  assert.equal(state.forgets, 1);
  assert.equal(requests.some(({ url }) => /\/send|\/messages\/|\/modify|\/trash/u.test(url)), false, "the fake provider has no Gmail write route");
});

test("model-assisted Passport create requires exact owner acceptance and reconciles a lost response with reads only", async () => {
  const draft = {
    sourceRef: source.source_ref, sourceSHA256: source.sha256, predicate: "hourly_rate",
    proposedValue: "The hourly rate is $17.", quote, modelName: "synthetic-local-model",
    modelDigest: "d".repeat(64), modelQualificationStatus: "not_qualified", grantID: "synthetic-one-use-grant",
  };
  const title = "Owner reviewed hourly rate";
  const body = "Keep the hourly rate at seventeen dollars after owner review.";
  const detail = { source, thread: { source_ref: source.source_ref, sha256: source.sha256, messages: [message] } };
  const stored = syntheticPassportItem({ title, body, savedAt: "2026-11-04T12:01:00Z" });
  Object.assign(stored.versions[0].provenance, {
    capture_mode: "model_reviewed", review_state: "owner_corrected",
    model_name: draft.modelName, model_digest: draft.modelDigest, model_qualification_status: "not_qualified",
  });
  const values = new Map();
  const storage = {
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => { values.set(key, value); },
    removeItem: (key) => { values.delete(key); },
  };
  let revision = 7;
  let items = [];
  let posts = 0;
  let ownerVerified = true;
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, init });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: ownerVerified });
    if (url === "/api/v1/passport/data/status" && method === "GET") return jsonResponse({
      configured: true, context_available: true,
      storage: { locked: false, real_data_import_allowed: true },
    });
    if (url === "/api/v1/passport/context/items" && method === "GET") {
      return jsonResponse(snapshot(revision, items), 200, { ETag: currentStoreETag(revision) });
    }
    if (url === `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}` && method === "POST") {
      posts++;
      assert.equal(new Headers(init.headers).get("If-Match"), currentStoreETag(7));
      assert.match(new Headers(init.headers).get("Idempotency-Key"), /^[0-9a-f]{64}$/u,
        "the exact reviewed request carries one stable digest key for future server journal support");
      assert.deepEqual(JSON.parse(init.body), {
        title, body, start_byte: selection.startByte, end_byte: selection.endByte, quote,
        confirm_exact_passage: true, capture_mode: "model_reviewed", model_grant_id: draft.grantID,
        model_name: draft.modelName, model_digest: draft.modelDigest,
        model_proposed_title: "Hourly rate", model_proposed_body: draft.proposedValue,
      });
      revision = 8;
      items = [stored];
      throw new Error("synthetic response lost after one committed model-reviewed item");
    }
    throw new Error(`Unexpected synthetic request: ${method} ${url}`);
  };
  const input = { source, detail, message, selection, draft, title, body, storeID: storeID, revision: 7,
    etag: currentStoreETag(7), fetcher };
  const session = new passport.PassportModelSaveSession(storage);
  await assert.rejects(session.save({ ...input, acceptedIdentity: "" }), /owner acceptance/i);
  assert.equal(requests.length, 0, "unchecked model wording sends no network request");
  const acceptedIdentity = passport.passportModelReviewIdentity(input);
  assert.ok(acceptedIdentity);
  const uncheckedMarkup = renderToStaticMarkup(React.createElement(passport.PassportModelSaveAcceptance, {
    accepted: false, canAccept: true, busy: false, onAccept: () => {},
  }));
  assert.match(uncheckedMarkup, /I accept this exact source passage, model identity, and final owner wording/);
  assert.match(uncheckedMarkup, /type="submit" disabled=""/);
  const acceptedMarkup = renderToStaticMarkup(React.createElement(passport.PassportModelSaveAcceptance, {
    accepted: true, canAccept: true, busy: false, onAccept: () => {},
  }));
  assert.doesNotMatch(acceptedMarkup, /type="submit" disabled=/);
  const lockedMarkup = renderToStaticMarkup(React.createElement(passport.PassportModelSaveAcceptance, {
    accepted: true, canAccept: false, busy: false, onAccept: () => {},
  }));
  assert.match(lockedMarkup, /type="submit" disabled=""/);
  for (const changedInput of [
    { ...input, draft: { ...draft, sourceSHA256: "f".repeat(64) } },
    { ...input, draft: { ...draft, quote: "different synthetic passage" } },
    { ...input, detail: { ...detail, thread: { ...detail.thread, sha256: "e".repeat(64) } } },
  ]) {
    await assert.rejects(session.save({ ...changedInput, acceptedIdentity: passport.passportModelReviewIdentity(changedInput) }),
      /exact model proposal|source|passage/i);
  }
  assert.equal(requests.length, 0, "stale model or source binding is rejected before the API boundary");
  assert.notEqual(passport.passportModelReviewIdentity({ ...input, body: `${body} changed` }), acceptedIdentity,
    "changing owner wording invalidates the checked acceptance identity");
  const staleInput = { ...input, etag: currentStoreETag(6) };
  await assert.rejects(session.save({ ...staleInput, acceptedIdentity: passport.passportModelReviewIdentity(staleInput) }),
    /Passport changed/i);
  assert.equal(posts, 0, "a stale store checkpoint never reaches the create route");
  assert.equal(session.markerState().state, "none");
  ownerVerified = false;
  await assert.rejects(session.save({ ...input, acceptedIdentity }), /owner session/i);
  assert.equal(posts, 0, "revoked owner access is rejected before create");
  assert.equal(session.markerState().state, "none", "a pre-write owner denial leaves no ambiguous save marker");
  ownerVerified = true;
  await assert.rejects(session.save({ ...input, acceptedIdentity }), /outcome is unknown/i);
  assert.equal(posts, 1);
  const marker = session.markerState();
  assert.equal(marker.state, "ready");
  const pendingMarkup = renderToStaticMarkup(React.createElement(passport.PassportModelSavePendingNotice, {
    marker, revealScope: true, canRecheck: true, busy: false, onRecheck: () => {},
  }));
  assert.match(pendingMarkup, /Model-assisted Passport save outcome unknown/);
  assert.match(pendingMarkup, /server does not yet journal model-reviewed creates/);
  assert.match(pendingMarkup, /Read exact Passport status/);
  assert.doesNotMatch(pendingMarkup, new RegExp(title));
  assert.doesNotMatch(pendingMarkup, new RegExp(draft.proposedValue.replaceAll("$", "\\$")));
  const ownerLockedMarkup = renderToStaticMarkup(React.createElement(passport.PassportModelSavePendingNotice, {
    marker, revealScope: false, canRecheck: false, busy: false, onRecheck: () => {},
  }));
  assert.match(ownerLockedMarkup, /Verify the owner/);
  assert.doesNotMatch(ownerLockedMarkup, new RegExp(marker.marker.sourceSHA256));
  assert.doesNotMatch(ownerLockedMarkup, new RegExp(marker.marker.modelDigest));
  for (const retained of values.values()) {
    for (const sensitive of [title, body, quote, message.body_text, draft.proposedValue, draft.grantID]) {
      assert.equal(retained.includes(sensitive), false, "browser marker retains digests, not message or model text");
    }
  }
  await assert.rejects(session.save({ ...input, acceptedIdentity }), /pending|unknown/i);
  assert.equal(posts, 1, "the mounted consumer never repeats an ambiguous create");

  const reopened = new passport.PassportModelSaveSession(storage);
  await assert.rejects(reopened.save({ ...input, acceptedIdentity }), /pending|unknown/i);
  assert.equal(posts, 1, "the browser-session fingerprint also blocks a remounted create");
  const beforeChangedRead = requests.length;
  const changed = await reopened.recheck({ ...input, body: `${body} changed` });
  assert.equal(changed.state, "unknown");
  assert.equal(requests.length, beforeChangedRead, "changed wording cannot read back under the pending exact fingerprint");
  assert.equal(posts, 1);
  ownerVerified = false;
  await assert.rejects(reopened.recheck(input), /owner session/i);
  assert.equal(reopened.markerState().state, "ready", "revoked owner access keeps the uncertain outcome locked");
  ownerVerified = true;
  revision = 9;
  const stale = await reopened.recheck(input);
  assert.equal(stale.state, "unknown", "only the exact next revision may confirm an item");
  revision = 8;
  stored.versions[0].provenance.model_digest = "e".repeat(64);
  const misbound = await reopened.recheck(input);
  assert.equal(misbound.state, "unknown", "model provenance must match the reviewed digest");
  stored.versions[0].provenance.model_digest = draft.modelDigest;
  const readbackStart = requests.length;
  const recovered = await reopened.recheck(input);
  assert.equal(recovered.state, "observed_exact_item");
  assert.equal(recovered.item.id, stored.id);
  assert.equal(recovered.loaded.snapshot.revision, 8);
  assert.equal(recovered.item.versions[0].provenance.model_digest, draft.modelDigest);
  assert.equal(reopened.markerState().state, "none");
  assert.equal(posts, 1);
  assert.ok(requests.slice(readbackStart).every(({ method }) => method === "GET"));
});

test("synthetic Passport save, stale correction denial, correction lineage, and GET-only remount preserve exact citation", async () => {
  const requests = [];
  const saveTitle = "Rate policy";
  const saveBody = "Keep the hourly rate at seventeen dollars.";
  const concurrentTitle = "Concurrent rate review";
  const concurrentBody = "A second synthetic review is retained as version two.";
  const correctedTitle = "Corrected rate policy";
  const correctedBody = "Keep the hourly rate at seventeen dollars after review.";
  const syntheticPassportStatus = {
    configured: true,
    context_available: true,
    restart_recovery: "synthetic API fixture only",
    storage: { state: "synthetic-test-contract-only", locked: false, real_data_import_allowed: true },
  };
  let revision = 7;
  let item = null;
  let concurrentVersionInstalled = false;

  function appendCorrectedVersion(current, title, body, number, savedAt) {
    const prior = current.versions.at(-1);
    return {
      ...current,
      versions: [...current.versions, {
        ...structuredClone(prior),
        number,
        title,
        body,
        saved_at: savedAt,
        provenance: { ...prior.provenance, review_state: "owner_corrected" },
      }],
    };
  }

  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, init });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status" && method === "GET") return jsonResponse(syntheticPassportStatus);
    if (url === "/api/v1/passport/context/items" && method === "GET") {
      return jsonResponse(snapshot(revision, item ? [item] : []), 200, { ETag: currentStoreETag(revision) });
    }
    if (url === "/api/v1/gmail/sources?limit=100" && method === "GET") {
      return jsonResponse({ sources: [{ ...source, subject: message.subject, message_count: 1 }] });
    }
    if (url === `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}` && method === "POST") {
      assert.equal(new Headers(init.headers).get("If-Match"), currentStoreETag(revision));
      assert.deepEqual(JSON.parse(init.body), {
        title: saveTitle,
        body: saveBody,
        start_byte: selection.startByte,
        end_byte: selection.endByte,
        quote: selection.quote,
        confirm_exact_passage: true,
      }, "the selected source citation and explicit save confirmation are bound to one owner-authored item");
      revision += 1;
      item = syntheticPassportItem({ title: saveTitle, body: saveBody, savedAt: "2026-11-06T10:01:00Z" });
      return jsonResponse({ item, store_id: storeID, revision, readback_verified: true }, 201);
    }
    if (url === `/api/v1/passport/context/items/${item?.id}` && method === "PUT") {
      const payload = JSON.parse(init.body);
      const ifMatch = new Headers(init.headers).get("If-Match");
      if (!concurrentVersionInstalled) {
        assert.equal(ifMatch, currentStoreETag(revision), "the stale request uses the version it originally reviewed");
        item = appendCorrectedVersion(item, concurrentTitle, concurrentBody, 2, "2026-11-06T10:02:00Z");
        revision += 1;
        concurrentVersionInstalled = true;
        return jsonResponse({ error: "Passport revision changed; reload the current version." }, 409);
      }
      assert.equal(ifMatch, currentStoreETag(revision), "the correction is bound to the refreshed current snapshot");
      assert.deepEqual(payload, { title: correctedTitle, body: correctedBody });
      item = appendCorrectedVersion(item, correctedTitle, correctedBody, 3, "2026-11-06T10:03:00Z");
      revision += 1;
      return jsonResponse({ item, store_id: storeID, revision, readback_verified: true });
    }
    throw new Error(`Unexpected synthetic request: ${method} ${url}`);
  };

  // This synthetic response exercises the existing API seam only. It does not qualify a real store or owner session.
  assert.equal(syntheticPassportStatus.storage.state, "synthetic-test-contract-only");
  assert.equal(syntheticPassportStatus.restart_recovery, "synthetic API fixture only");
  const savedReceipt = await gmailPassage.saveGmailPassageToPassport({
    source, message, selection, title: saveTitle, body: saveBody, fetcher,
  });
  assert.equal(savedReceipt.revision, 8);
  const expectedSaved = {
    title: saveTitle, body: saveBody, source, message, selection, messageSHA256, quoteSHA256,
    captureMode: "owner_selected", modelName: undefined, modelDigest: undefined,
    modelQualificationStatus: undefined, reviewState: "owner_reviewed",
  };
  assert.equal(passport.passportItemReadbackMatches(item, expectedSaved), true);
  const savedItem = structuredClone(item);
  const savedSnapshot = await passport.loadPassportContextItems(fetcher);
  assert.equal(savedSnapshot.snapshot.items[0].versions[0].provenance.message_ref, message.message_ref);
  assert.equal(savedSnapshot.snapshot.items[0].versions[0].provenance.quote_sha256, quoteSHA256);

  await assert.rejects(passport.correctPassportContextItemAndReadBack({
    item: savedItem,
    title: "Stale correction must not be retried",
    body: "This synthetic draft is rejected after a concurrent version change.",
    etag: savedSnapshot.etag,
    storeID,
    revision: savedSnapshot.snapshot.revision,
    fetcher,
  }), (error) => error.status === 409 && /revision changed/u.test(error.message));
  assert.equal(concurrentVersionInstalled, true);
  assert.equal(requests.filter((request) => request.method === "PUT").length, 1,
    "a stale-version denial stops after one correction request and is not auto-retried");

  const currentAfterConflict = await passport.loadPassportContextItems(fetcher);
  assert.equal(currentAfterConflict.snapshot.revision, 9);
  assert.equal(currentAfterConflict.snapshot.items[0].versions.at(-1).number, 2);
  const corrected = await passport.correctPassportContextItemAndReadBack({
    item: currentAfterConflict.snapshot.items[0],
    title: correctedTitle,
    body: correctedBody,
    etag: currentAfterConflict.etag,
    storeID,
    revision: currentAfterConflict.snapshot.revision,
    fetcher,
  });
  assert.equal(corrected.state, "receipt_verified");
  assert.equal(corrected.loaded.snapshot.revision, 10);
  const correctedItem = corrected.loaded.snapshot.items[0];
  assert.equal(passport.passportCorrectionReadbackError(correctedItem, currentAfterConflict.snapshot.items[0], correctedTitle, correctedBody), null);
  assert.deepEqual(correctedItem.versions.map((version) => version.number), [1, 2, 3]);
  for (const version of correctedItem.versions) {
    assert.equal(version.provenance.source_ref, source.source_ref);
    assert.equal(version.provenance.source_sha256, source.sha256);
    assert.equal(version.provenance.message_ref, message.message_ref);
    assert.equal(version.provenance.message_sha256, messageSHA256);
    assert.equal(version.provenance.start_byte, selection.startByte);
    assert.equal(version.provenance.end_byte, selection.endByte);
    assert.equal(version.provenance.quote_sha256, quoteSHA256);
  }
  assert.equal(correctedItem.versions[0].provenance.review_state, "owner_reviewed");
  assert.equal(correctedItem.versions[2].provenance.review_state, "owner_corrected");

  const remountStart = requests.length;
  const reopened = await passport.loadPassportWorkspace(fetcher);
  assert.equal(reopened.state, "ready");
  assert.equal(reopened.snapshot.revision, 10);
  const recoveredItem = reopened.snapshot.items[0];
  assert.equal(recoveredItem.versions.at(-1).body, correctedBody);
  const remountMarkup = renderToStaticMarkup(React.createElement(passport.PassportSavedContextItemView, { item: recoveredItem }));
  for (const value of [correctedTitle, correctedBody, source.source_ref, message.message_ref, source.sha256, messageSHA256, quoteSHA256]) {
    assert.ok(remountMarkup.includes(value), `freshly rendered Passport item should retain ${value}`);
  }
  assert.match(remountMarkup, /Version 3/u);
  assert.match(remountMarkup, /owner corrected/u);
  assert.match(remountMarkup, /Earlier versions \(2\)/u);
  assert.match(remountMarkup, /Source citation for version 1/u);
  assert.equal(remountMarkup.split(source.source_ref).length - 1, 3,
    "the exact source citation remains linked to all three retained versions");
  const remountRequests = requests.slice(remountStart);
  assert.ok(remountRequests.length >= 4);
  assert.ok(remountRequests.every((request) => request.method === "GET"), "a fresh Passport workspace recovery performs reads only");
  assert.deepEqual(new Set(remountRequests.map((request) => request.url)), new Set([
    "/api/v1/owner-session/status",
    "/api/v1/passport/data/status",
    "/api/v1/passport/context/items",
    "/api/v1/gmail/sources?limit=100",
  ]));
});

test("Passport fails closed on corrupt saved-item snapshots and hides unreviewable content", async () => {
  const malformedSnapshots = [
    {
      name: "malformed citation digest",
      value: (() => {
        const item = structuredClone(syntheticPassportItem({ title: "Synthetic title", body: "Synthetic body", savedAt: "2026-11-04T12:01:00Z" }));
        item.versions[0].provenance.quote_sha256 = "not-a-sha256";
        return snapshot(1, [item]);
      })(),
    },
    {
      name: "version sequence gap",
      value: (() => {
        const item = structuredClone(syntheticPassportItem({ title: "Synthetic title", body: "Synthetic body", savedAt: "2026-11-04T12:01:00Z" }));
        item.versions[0].number = 2;
        return snapshot(1, [item]);
      })(),
    },
    {
      name: "invalid saved timestamp",
      value: (() => {
        const item = structuredClone(syntheticPassportItem({ title: "Synthetic title", body: "Synthetic body", savedAt: "2026-11-04T12:01:00Z" }));
        item.versions[0].saved_at = "2026-02-31T12:01:00Z";
        return snapshot(1, [item]);
      })(),
    },
    {
      name: "unsafe revision precision",
      value: { ...snapshot(Number.MAX_SAFE_INTEGER + 1), revision: Number.MAX_SAFE_INTEGER + 1 },
    },
    {
      name: "duplicate item ID",
      value: (() => {
        const item = syntheticPassportItem({ title: "Synthetic title", body: "Synthetic body", savedAt: "2026-11-04T12:01:00Z" });
        return snapshot(1, [item, structuredClone(item)]);
      })(),
    },
  ];

  for (const fixture of malformedSnapshots) {
    const fetcher = async (input) => {
      if (String(input) === "/api/v1/passport/context/items") {
        return jsonResponse(fixture.value, 200, { ETag: currentStoreETag(1) });
      }
      throw new Error(`Unexpected request for ${fixture.name}: ${String(input)}`);
    };
    await assert.rejects(passport.loadPassportContextItems(fetcher), /complete, valid protected Passport snapshot/u, fixture.name);
  }

  const privateTitle = "[SYNTHETIC CORRUPT] must not be displayed";
  const privateBody = "[SYNTHETIC CORRUPT] body must not appear";
  const corruptedItem = structuredClone(syntheticPassportItem({ title: privateTitle, body: privateBody, savedAt: "2026-11-04T12:01:00Z" }));
  corruptedItem.versions[0].provenance.source_sha256 = "broken";
  const blockedMarkup = renderToStaticMarkup(React.createElement(passport.PassportSavedContextItemView, {
    item: corruptedItem,
    actions: React.createElement("button", { type: "button" }, "Forget"),
  }));
  assert.match(blockedMarkup, /record is incomplete or corrupt and cannot be reviewed/u);
  assert.match(blockedMarkup, /No content or actions are available/u);
  assert.doesNotMatch(blockedMarkup, /must not be displayed|body must not appear|Forget/u);

  const workspaceRequests = [];
  const workspaceFetcher = async (input) => {
    const url = String(input);
    workspaceRequests.push(url);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status") return jsonResponse({
      configured: true,
      context_available: true,
      storage: { locked: false, real_data_import_allowed: true },
    });
    if (url === "/api/v1/passport/context/items") return jsonResponse(malformedSnapshots[0].value, 200, { ETag: currentStoreETag(1) });
    if (url === "/api/v1/gmail/sources?limit=100") return jsonResponse({ sources: [] });
    throw new Error(`Unexpected request after corrupt snapshot: ${url}`);
  };
  await assert.rejects(passport.loadPassportWorkspace(workspaceFetcher), /complete, valid protected Passport snapshot/u);
  assert.equal(workspaceRequests.some((url) => url.startsWith("/api/v1/gmail/sources/") && url !== "/api/v1/gmail/sources?limit=100"), false,
    "corrupt Passport data must not lead to a source-detail read");
});

test("normal Passport workspace denies unauthenticated and unqualified stores without reading or saving", async () => {
  const unauthorizedRequests = [];
  const unauthorized = await passport.loadPassportWorkspace(async (input, init = {}) => {
    unauthorizedRequests.push({ url: String(input), init });
    return jsonResponse({ error: "owner verification required" }, 401);
  });
  assert.deepEqual(unauthorized, { state: "owner_required" });
  assert.deepEqual(unauthorizedRequests.map(({ url }) => url), ["/api/v1/owner-session/status"]);

  const unqualifiedRequests = [];
  const unqualified = await passport.loadPassportWorkspace(async (input, init = {}) => {
    const url = String(input);
    unqualifiedRequests.push({ url, init });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status") return jsonResponse({
      context_available: false,
      storage: { state: "unqualified", locked: true, real_data_import_allowed: false, reason: "Synthetic test store is not qualified for owner data." },
    });
    throw new Error(`Unqualified Passport must not continue to ${url}`);
  });
  assert.equal(unqualified.state, "unavailable");
  assert.equal(unqualified.status.storage.state, "unqualified");
  assert.equal(unqualified.status.storage.reason, "Synthetic test store is not qualified for owner data.");
  assert.deepEqual(unqualifiedRequests.map(({ url }) => url), [
    "/api/v1/owner-session/status",
    "/api/v1/passport/data/status",
  ]);
  assert.ok(unqualifiedRequests.every(({ init }) => init.credentials === "same-origin" && init.cache === "no-store"));

  const readsWhenImportIsDisallowed = [];
  const importBlocked = await passport.loadPassportWorkspace(async (input) => {
    const url = String(input);
    readsWhenImportIsDisallowed.push(url);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status") return jsonResponse({
      context_available: true,
      storage: { state: "unqualified", locked: false, real_data_import_allowed: false, reason: "Owner data remains blocked." },
    });
    throw new Error(`A store that denies owner data must not continue to ${url}`);
  });
  assert.equal(importBlocked.state, "unavailable");
  assert.deepEqual(readsWhenImportIsDisallowed, [
    "/api/v1/owner-session/status",
    "/api/v1/passport/data/status",
  ]);
});

test("a stale successful Passport refresh cannot replace a newer owner-denied state", () => {
  let generation = 0;
  let view = { state: "checking", items: [] };
  const staleGeneration = ++generation;
  const currentGeneration = ++generation;
  const exactSyntheticItem = syntheticPassportItem({
    title: "SYNTHETIC_STALE_REFRESH_TITLE",
    body: "SYNTHETIC_STALE_REFRESH_BODY",
    savedAt: "2026-11-06T10:01:00Z",
  });

  passport.commitPassportWorkspaceRefresh(currentGeneration, generation, undefined, () => {
    view = { state: "owner_required", items: [] };
  });
  const staleApplied = passport.commitPassportWorkspaceRefresh(staleGeneration, generation, undefined, () => {
    view = { state: "ready", items: [exactSyntheticItem] };
  });

  assert.equal(staleApplied, undefined);
  assert.equal(view.state, "owner_required");
  assert.deepEqual(view.items, [], "a late owner-authorized response cannot reveal saved Passport wording after a newer denial");

  const controller = new AbortController();
  controller.abort();
  let abortedApplied = false;
  assert.equal(passport.commitPassportWorkspaceRefresh(generation, generation, controller.signal, () => {
    abortedApplied = true;
  }), undefined);
  assert.equal(abortedApplied, false, "an aborted component load cannot apply after unmount");
});

test("Passport list remains usable when Gmail source storage is unconfigured", async () => {
  const existing = syntheticPassportItem({ title: "Synthetic context", body: "Retained synthetic Passport note.", savedAt: "2026-11-04T12:01:00Z" });
  const requests = [];
  const workspace = await passport.loadPassportWorkspace(async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, init });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status") return jsonResponse({
      context_available: true,
      restart_recovery: "session_only_unqualified",
      source_backups_managed: false,
      real_mailbox_connected: false,
      storage: { state: "available", locked: false, real_data_import_allowed: true, reason: "Synthetic store only." },
    });
    if (url === "/api/v1/passport/context/items") return jsonResponse(snapshot(7, [existing]), 200, { ETag: currentStoreETag(7) });
    if (url === "/api/v1/gmail/sources?limit=100") return jsonResponse({ error: "Gmail source storage is not configured." }, 503);
    throw new Error(`Unexpected synthetic request: ${method} ${url}`);
  });

  assert.equal(workspace.state, "ready");
  assert.equal(workspace.snapshot.items.length, 1);
  assert.equal(workspace.snapshot.items[0].id, existing.id);
  assert.deepEqual(workspace.sources, []);
  assert.deepEqual(workspace.sourceCapability, { state: "unconfigured", reason: "Gmail source storage is not configured." });
  assert.deepEqual(requests.map(({ url, method }) => `${method} ${url}`), [
    "GET /api/v1/owner-session/status",
    "GET /api/v1/passport/data/status",
    "GET /api/v1/passport/context/items",
    "GET /api/v1/gmail/sources?limit=100",
  ]);
  assert.ok(requests.every(({ method }) => method === "GET"), "no Gmail source import or write is attempted");
  assert.ok(!requests.some(({ url }) => /\/api\/v1\/gmail\/sources\/[^?]+$/.test(url)), "no source detail is fabricated or read");

  const notice = renderToStaticMarkup(React.createElement(passport.PassportGmailSourceCapabilityNotice, { capability: workspace.sourceCapability }));
  assert.match(notice, /Gmail source import is not configured/);
  assert.match(notice, /No source was imported/);
  assert.match(notice, /Existing Passport items remain available for review/);
  const unknownMailboxState = renderToStaticMarkup(React.createElement(passport.PassportMailboxConnectionNotice, {
    realMailboxConnected: false,
    sourceCapability: workspace.sourceCapability,
  }));
  assert.equal(unknownMailboxState, "", "a failed Gmail list cannot be presented as proof that no account is connected");
  const disconnectedMailboxState = renderToStaticMarkup(React.createElement(passport.PassportMailboxConnectionNotice, {
    realMailboxConnected: false,
    sourceCapability: { state: "available" },
  }));
  assert.match(disconnectedMailboxState, /No Gmail account is connected/);
});

test("Passport context mutation uses the current If-Match revision and surfaces stale CAS denial", async () => {
  const requests = [];
  await assert.rejects(passport.writePassportContextMutation({
    path: "/api/v1/passport/context/items/ctx-synthetic-gmail-01",
    method: "PUT",
    etag: currentStoreETag(7),
    payload: { title: "Corrected", body: "Synthetic correction" },
    storeID,
    expectedRevision: 7,
    fetcher: async (input, init = {}) => {
      requests.push({ url: String(input), init });
      return jsonResponse({ error: "Passport revision is stale; reload the current item." }, 409);
    },
  }), /Passport revision is stale/);
  assert.equal(requests.length, 1, "a stale write is denied without retry or fallback");
  assert.equal(requests[0].url, "/api/v1/passport/context/items/ctx-synthetic-gmail-01");
  assert.equal(requests[0].init.method, "PUT");
  assert.equal(new Headers(requests[0].init.headers).get("If-Match"), currentStoreETag(7));
  assert.deepEqual(JSON.parse(requests[0].init.body), { title: "Corrected", body: "Synthetic correction" });

  await assert.rejects(passport.writePassportContextMutation({
    path: "/api/v1/passport/context/items/ctx-synthetic-gmail-01",
    method: "PUT",
    etag: currentStoreETag(7),
    payload: { title: "Corrected", body: "Synthetic correction" },
    storeID,
    expectedRevision: 7,
    fetcher: async () => jsonResponse({
      item: { id: "ctx-synthetic-gmail-01" }, store_id: storeID, revision: 9, readback_verified: true,
    }),
  }), /did not verify this exact Passport mutation/);
});

test("mounted Passport Gmail save recognizes only a previously cited item as an idempotent replay", async () => {
  const item = syntheticPassportItem({
    title: "Rate policy", body: "Keep the hourly rate at seventeen dollars.", savedAt: "2026-11-04T12:01:00Z",
  });
  const path = `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}`;
  const payload = {
    title: item.versions[0].title, body: item.versions[0].body,
    start_byte: selection.startByte, end_byte: selection.endByte, quote,
    confirm_exact_passage: true,
  };
  let posts = 0;
  const replay = await passport.writePassportContextMutation({
    path, method: "POST", etag: currentStoreETag(9), payload, storeID, expectedRevision: 9,
    replayItemIDs: [item.id],
    fetcher: async (input, init) => {
      posts += 1;
      assert.equal(String(input), path);
      assert.equal(init.method, "POST");
      assert.equal(new Headers(init.headers).get("If-Match"), currentStoreETag(9));
      return jsonResponse({ item, store_id: storeID, revision: 8, readback_verified: true, replayed: true }, 200);
    },
  });
  assert.equal(posts, 1, "one owner-triggered POST returns the durable result without another create");
  assert.equal(replay.item.id, item.id);
  assert.equal(replay.revision, 8, "the receipt retains the original create revision");
  assert.equal(replay.replayed, true);
  assert.equal(passport.passportItemReadbackMatches(replay.item, {
    title: payload.title, body: payload.body, source, message, selection,
    messageSHA256, quoteSHA256, captureMode: "owner_selected", reviewState: "owner_reviewed",
  }), true, "the reused item retains the exact selected Gmail citation");
  assert.match(passport.passportGmailSaveNotice(true, false), /Previously saved exact Passport item and Gmail source citation/);
  assert.match(passport.passportGmailSaveNotice(true, false), /No new item or revision was created/);
  assert.match(passport.passportGmailSaveNotice(true, false), /protected-vault qualification and explicit owner consent/);

  for (const denied of [
    { item, store_id: storeID, revision: 8, readback_verified: true, replayed: true, status: 201, itemIDs: [item.id] },
    { item, store_id: storeID, revision: 10, readback_verified: true, replayed: true, status: 200, itemIDs: [item.id] },
    { item, store_id: storeID, revision: 8, readback_verified: true, replayed: true, status: 200, itemIDs: [] },
  ]) {
    await assert.rejects(passport.writePassportContextMutation({
      path, method: "POST", etag: currentStoreETag(9), payload, storeID, expectedRevision: 9,
      replayItemIDs: denied.itemIDs,
      fetcher: async () => jsonResponse(denied, denied.status),
    }), /did not verify this exact Passport mutation/);
  }
});

test("correction readback requires one exact new version and preserves the full source citation", () => {
  const previous = syntheticPassportItem({
    title: "Rate policy",
    body: "Keep the hourly rate at seventeen dollars.",
    savedAt: "2026-11-04T12:01:00Z",
  });
  const correctedTitle = "Updated rate policy";
  const correctedBody = "Keep the hourly rate at seventeen dollars after review.";
  const corrected = structuredClone(previous);
  corrected.versions.push({
    ...structuredClone(previous.versions[0]),
    number: 2,
    title: correctedTitle,
    body: correctedBody,
    saved_at: "2026-11-04T12:03:00Z",
    provenance: { ...previous.versions[0].provenance, review_state: "owner_corrected" },
  });

  assert.equal(passport.passportCorrectionReadbackError(corrected, previous, correctedTitle, correctedBody), null);
  const visible = renderToStaticMarkup(React.createElement(passport.PassportSavedContextItemView, { item: corrected }));
  for (const value of [correctedTitle, correctedBody, source.source_ref, message.message_ref, source.sha256, messageSHA256, quoteSHA256]) {
    assert.ok(visible.includes(value), `corrected Passport view should retain ${value}`);
  }
  assert.match(visible, /Version 2/);
  assert.ok(visible.includes(`${selection.startByte}${String.fromCodePoint(0x2013)}${selection.endByte}`));
  assert.match(visible, /owner corrected/);
  assert.match(visible, /Earlier versions \(1\)/, "the current item view exposes its correction lineage");
  assert.match(visible, /Source citation for version 1/);
  for (const value of [previous.versions[0].title, previous.versions[0].body, "owner reviewed"]) {
    assert.ok(visible.includes(value), `Passport history should retain earlier wording and review state ${value}`);
  }
  const oldSourceRefOccurrences = visible.split(source.source_ref).length - 1;
  assert.equal(oldSourceRefOccurrences, 2, "the original and corrected versions each show their own source citation");

  const alteredCitations = [
    ["source reference", (provenance) => { provenance.source_ref = "gm-src-synthetic-other"; }],
    ["message reference", (provenance) => { provenance.message_ref = "gm-msg-synthetic-other"; }],
    ["source digest", (provenance) => { provenance.source_sha256 = "f".repeat(64); }],
    ["message digest", (provenance) => { provenance.message_sha256 = "e".repeat(64); }],
    ["start byte", (provenance) => { provenance.start_byte += 1; }],
    ["end byte", (provenance) => { provenance.end_byte += 1; }],
    ["quote digest", (provenance) => { provenance.quote_sha256 = "d".repeat(64); }],
    ["capture mode", (provenance) => { provenance.capture_mode = "owner_entered"; }],
  ];
  for (const [field, alter] of alteredCitations) {
    const mismatched = structuredClone(corrected);
    alter(mismatched.versions[1].provenance);
    assert.match(
      passport.passportCorrectionReadbackError(mismatched, previous, correctedTitle, correctedBody),
      /exact source citation/,
      `${field} drift must return the alert text that blocks correction success`,
    );
  }

  const wrongNextVersion = structuredClone(corrected);
  wrongNextVersion.versions[1].number = 3;
  assert.match(passport.passportCorrectionReadbackError(wrongNextVersion, previous, correctedTitle, correctedBody), /next version/);

  const duplicated = structuredClone(corrected);
  duplicated.versions.push(structuredClone(corrected.versions[1]));
  assert.match(passport.passportCorrectionReadbackError(duplicated, previous, correctedTitle, correctedBody), /version history/);

  const changedHistory = structuredClone(corrected);
  changedHistory.versions[0].provenance.quote_sha256 = "c".repeat(64);
  assert.match(passport.passportCorrectionReadbackError(changedHistory, previous, correctedTitle, correctedBody), /version history/);
});

test("correction helper verifies the exact new version after a normal receipt", async () => {
  const previous = syntheticPassportItem({ title: "Rate policy", body: "Synthetic old context", savedAt: "2026-11-04T12:01:00Z" });
  const title = "Updated rate policy";
  const body = "Synthetic corrected context";
  const corrected = structuredClone(previous);
  corrected.versions.push({
    ...structuredClone(previous.versions[0]),
    number: 2,
    title,
    body,
    saved_at: "2026-11-04T12:03:00Z",
    provenance: { ...previous.versions[0].provenance, review_state: "owner_corrected" },
  });
  const requests = [];
  const result = await passport.correctPassportContextItemAndReadBack({
    item: previous,
    title,
    body,
    etag: currentStoreETag(7),
    storeID,
    revision: 7,
    fetcher: async (input, init = {}) => {
      const url = String(input);
      const method = init.method ?? "GET";
      requests.push({ url, method });
      if (method === "PUT") return jsonResponse({ item: corrected, store_id: storeID, revision: 8, readback_verified: true });
      return jsonResponse(snapshot(8, [corrected]), 200, { ETag: currentStoreETag(8) });
    },
  });

  assert.equal(result.state, "receipt_verified");
  assert.equal(result.loaded.snapshot.items[0].versions.at(-1).number, 2);
  assert.deepEqual(requests.map(({ method }) => method), ["PUT", "GET"]);
});

test("lost correction response is resolved by exact next-version and source-citation readback without a retry", async () => {
  const previous = syntheticPassportItem({
    title: "Rate policy",
    body: "Keep the hourly rate at seventeen dollars.",
    savedAt: "2026-11-04T12:01:00Z",
  });
  const title = "Updated rate policy";
  const body = "Keep the hourly rate at seventeen dollars after review.";
  const corrected = structuredClone(previous);
  corrected.versions.push({
    ...structuredClone(previous.versions[0]),
    number: 2,
    title,
    body,
    saved_at: "2026-11-04T12:03:00Z",
    provenance: { ...previous.versions[0].provenance, review_state: "owner_corrected" },
  });
  const requests = [];
  let currentItems = [previous];
  let currentRevision = 7;
  const result = await passport.correctPassportContextItemAndReadBack({
    item: previous,
    title,
    body,
    etag: currentStoreETag(7),
    storeID,
    revision: 7,
    fetcher: async (input, init = {}) => {
      const url = String(input);
      const method = init.method ?? "GET";
      requests.push({ url, method, init });
      if (url === `/api/v1/passport/context/items/${previous.id}` && method === "PUT") {
        assert.equal(new Headers(init.headers).get("If-Match"), currentStoreETag(7));
        assert.deepEqual(JSON.parse(init.body), { title, body });
        currentItems = [corrected];
        currentRevision = 8;
        throw new TypeError("synthetic lost response after commit");
      }
      if (url === "/api/v1/passport/context/items" && method === "GET") {
        return jsonResponse(snapshot(currentRevision, currentItems), 200, { ETag: currentStoreETag(currentRevision) });
      }
      throw new Error(`Unexpected synthetic request: ${method} ${url}`);
    },
  });

  assert.equal(result.state, "exact_readback_after_unknown_response");
  assert.equal(result.loaded.snapshot.revision, 8);
  assert.equal(result.loaded.snapshot.items[0].versions.at(-1).number, 2);
  assert.equal(result.loaded.snapshot.items[0].versions[1].provenance.source_ref, source.source_ref);
  assert.deepEqual(requests.map(({ method }) => method), ["PUT", "GET"], "the lost correction is reconciled by read only");
  const notice = passport.passportCorrectionRecoveryNotice(result, previous.id);
  assert.match(notice, /correction response was lost.*shows exact item ctx-synthetic-gmail-01 at the requested next version 2/);
  assert.match(notice, /source citation preserved/);
  assert.match(notice, /No retry was sent/);
  assert.match(notice, /not which request created it/);
});

test("lost correction response with unchanged or citation-drifted state stays unconfirmed and refreshes current state", async () => {
  const previous = syntheticPassportItem({
    title: "Rate policy",
    body: "Keep the hourly rate at seventeen dollars.",
    savedAt: "2026-11-04T12:01:00Z",
  });
  const title = "Updated rate policy";
  const body = "Keep the hourly rate at seventeen dollars after review.";
  const amended = structuredClone(previous);
  amended.versions.push({
    ...structuredClone(previous.versions[0]),
    number: 2,
    title,
    body,
    saved_at: "2026-11-04T12:03:00Z",
    provenance: { ...previous.versions[0].provenance, review_state: "owner_corrected", quote_sha256: "f".repeat(64) },
  });
  const cases = [
    { name: "write not visible", currentItems: [previous], currentRevision: 7, expectedVersion: 1 },
    { name: "citation changed", currentItems: [amended], currentRevision: 8, expectedVersion: 2 },
  ];
  for (const testCase of cases) {
    const result = await passport.correctPassportContextItemAndReadBack({
      item: previous,
      title,
      body,
      etag: currentStoreETag(7),
      storeID,
      revision: 7,
      fetcher: async (input, init = {}) => {
        if ((init.method ?? "GET") === "PUT") throw new TypeError("synthetic lost response");
        return jsonResponse(snapshot(testCase.currentRevision, testCase.currentItems), 200, { ETag: currentStoreETag(testCase.currentRevision) });
      },
    });
    assert.equal(result.state, "not_confirmed_after_unknown_response", testCase.name);
    assert.equal(result.loaded.snapshot.items[0].versions.at(-1).number, testCase.expectedVersion);
    const notice = passport.passportCorrectionRecoveryNotice(result, previous.id);
    assert.match(notice, /does not confirm the requested next version/);
    assert.match(notice, /No retry was sent/);
  }
});

test("lost correction response with absent item or unavailable list does not claim correction success", async () => {
  const previous = syntheticPassportItem({
    title: "Rate policy",
    body: "Keep the hourly rate at seventeen dollars.",
    savedAt: "2026-11-04T12:01:00Z",
  });
  const base = { item: previous, title: "Updated rate policy", body: "Synthetic correction", etag: currentStoreETag(7), storeID, revision: 7 };
  const missing = await passport.correctPassportContextItemAndReadBack({
    ...base,
    fetcher: async (_input, init = {}) => {
      if ((init.method ?? "GET") === "PUT") throw new TypeError("synthetic lost response");
      return jsonResponse(snapshot(8, []), 200, { ETag: currentStoreETag(8) });
    },
  });
  assert.equal(missing.state, "item_missing_after_unknown_response");
  assert.match(passport.passportCorrectionRecoveryNotice(missing, previous.id), /item ctx-synthetic-gmail-01 is absent/);

  await assert.rejects(passport.correctPassportContextItemAndReadBack({
    ...base,
    fetcher: async (_input, init = {}) => {
      if ((init.method ?? "GET") === "PUT") throw new TypeError("synthetic lost response");
      return jsonResponse({ error: "list unavailable" }, 503);
    },
  }), /outcome is unknown; no retry was sent/);
});

test("same-revision absence and known stale correction denial never trigger a retry", async () => {
  const previous = syntheticPassportItem({
    title: "Rate policy",
    body: "Keep the hourly rate at seventeen dollars.",
    savedAt: "2026-11-04T12:01:00Z",
  });
  const base = { item: previous, title: "Updated rate policy", body: "Synthetic correction", etag: currentStoreETag(7), storeID, revision: 7 };
  const absentCalls = [];
  await assert.rejects(passport.correctPassportContextItemAndReadBack({
    ...base,
    fetcher: async (_input, init = {}) => {
      const method = init.method ?? "GET";
      absentCalls.push(method);
      if (method === "PUT") throw new TypeError("synthetic lost response");
      return jsonResponse(snapshot(7, []), 200, { ETag: currentStoreETag(7) });
    },
  }), /item is absent without a newer store revision.*outcome is unknown/);
  assert.deepEqual(absentCalls, ["PUT", "GET"]);

  const conflictCalls = [];
  await assert.rejects(passport.correctPassportContextItemAndReadBack({
    ...base,
    fetcher: async (_input, init = {}) => {
      conflictCalls.push(init.method ?? "GET");
      return jsonResponse({ error: "Passport revision is stale; reload the current item." }, 409);
    },
  }), (error) => error.status === 409 && /revision is stale/.test(error.message));
  assert.deepEqual(conflictCalls, ["PUT"], "a known CAS denial does not trigger reconciliation or repeat the correction");
});

test("item forget review shows exact item, version, citation, CAS snapshot, and active-store readback boundary", () => {
  const item = syntheticPassportItem({ title: "Rate policy", body: "Synthetic reviewed context", savedAt: "2026-11-04T12:01:00Z" });
  const version = item.versions[0];
  const review = renderToStaticMarkup(React.createElement(passport.PassportForgetItemReview, {
    item,
    version,
    storeID,
    revision: 7,
    busy: false,
    onConfirm() {},
    onCancel() {},
  }));
  for (const value of [item.id, version.title, "version 1", source.source_ref, source.sha256, storeID, "revision 7", "Confirm forget", "re-read the list"]) {
    assert.ok(review.includes(value), `forget review should bind and explain ${value}`);
  }
  assert.match(review, /does not delete the Gmail message/);
  assert.match(review, /secure erasure are not verified/);
});

test("item forget confirms the exact current version and proves absence from a fresh Passport list", async () => {
  const item = syntheticPassportItem({ title: "Rate policy", body: "Synthetic reviewed context", savedAt: "2026-11-04T12:01:00Z" });
  const sibling = syntheticSiblingPassportItem();
  const requests = [];
  let revision = 7;
  let activeItems = [item, sibling];
  const result = await passport.forgetPassportItemAndReadBack({
    item,
    etag: currentStoreETag(7),
    storeID,
    revision: 7,
    fetcher: async (input, init = {}) => {
      const url = String(input);
      const method = init.method ?? "GET";
      requests.push({ url, method, init });
      if (url === `/api/v1/passport/context/items/${item.id}/forget` && method === "POST") {
        assert.equal(new Headers(init.headers).get("If-Match"), currentStoreETag(7));
        assert.deepEqual(JSON.parse(init.body), { expected_version: 1, confirm_exact_item: true });
        activeItems = [sibling];
        revision = 8;
        return jsonResponse({ item_id: item.id, removed: true, absent_from_store: true, revision, remaining_items: 1 });
      }
      if (url === "/api/v1/passport/context/items" && method === "GET") {
        return jsonResponse(snapshot(revision, activeItems), 200, { ETag: currentStoreETag(revision) });
      }
      throw new Error(`Unexpected synthetic request: ${method} ${url}`);
    },
  });
  assert.equal(result.state, "receipt_verified");
  assert.equal(result.itemID, item.id, "the receipt is bound to the selected item only");
  assert.equal(result.loaded.snapshot.revision, 8);
  assert.deepEqual(result.loaded.snapshot.items, [sibling], "fresh list readback proves the selected item absent while retaining its unrelated sibling");
  const remainingItemMarkup = renderToStaticMarkup(React.createElement(passport.PassportSavedContextItemView, {
    item: result.loaded.snapshot.items[0],
  }));
  assert.match(remainingItemMarkup, /Sibling synthetic rate note/);
  assert.match(remainingItemMarkup, /Keep this unrelated synthetic context item/);
  assert.doesNotMatch(remainingItemMarkup, /ctx-synthetic-gmail-01|Rate policy|Synthetic reviewed context/);
  assert.deepEqual(requests.map(({ method }) => method), ["POST", "GET"]);
});

test("lost item-forget response reconciles exact active-store absence without retrying the mutation", async () => {
  const item = syntheticPassportItem({ title: "Rate policy", body: "Synthetic reviewed context", savedAt: "2026-11-04T12:01:00Z" });
  const sibling = syntheticSiblingPassportItem();
  const requests = [];
  let revision = 7;
  let activeItems = [item, sibling];
  const result = await passport.forgetPassportItemAndReadBack({
    item,
    etag: currentStoreETag(7),
    storeID,
    revision: 7,
    fetcher: async (input, init = {}) => {
      const url = String(input);
      const method = init.method ?? "GET";
      requests.push({ url, method, init });
      if (url === `/api/v1/passport/context/items/${item.id}/forget` && method === "POST") {
        assert.equal(new Headers(init.headers).get("If-Match"), currentStoreETag(7));
        assert.deepEqual(JSON.parse(init.body), { expected_version: 1, confirm_exact_item: true });
        activeItems = [sibling];
        revision = 8;
        throw new TypeError("synthetic lost response after commit");
      }
      if (url === "/api/v1/passport/context/items" && method === "GET") {
        return jsonResponse(snapshot(revision, activeItems), 200, { ETag: currentStoreETag(revision) });
      }
      throw new Error(`Unexpected synthetic request: ${method} ${url}`);
    },
  });

  assert.equal(result.state, "absent_after_unknown_response");
  assert.equal(result.outcome, null, "a missing response is not represented as an operation receipt");
  assert.equal(result.loaded.snapshot.revision, 8);
  assert.deepEqual(result.loaded.snapshot.items, [sibling], "read-only reconciliation removes the exact forgotten item and preserves the unrelated sibling");
  const remainingItemMarkup = renderToStaticMarkup(React.createElement(passport.PassportSavedContextItemView, {
    item: result.loaded.snapshot.items[0],
  }));
  assert.match(remainingItemMarkup, /Sibling synthetic rate note/);
  assert.doesNotMatch(remainingItemMarkup, /ctx-synthetic-gmail-01|Rate policy|Synthetic reviewed context/);
  assert.deepEqual(requests.map(({ method }) => method), ["POST", "GET"], "the uncertain write is reconciled by a read only");
  const notice = passport.passportForgetRecoveryNotice(result);
  assert.match(notice, /fresh list confirms exact item ctx-synthetic-gmail-01 is absent from the active Passport store at revision 8/);
  assert.match(notice, /No retry was sent/);
  assert.match(notice, /does not identify which operation removed it/);
  assert.doesNotMatch(notice, /Gmail message was deleted|securely erased/);
});

test("lost item-forget response refreshes the current item and leaves a new explicit review decision", async () => {
  const item = syntheticPassportItem({ title: "Rate policy", body: "Synthetic reviewed context", savedAt: "2026-11-04T12:01:00Z" });
  const corrected = structuredClone(item);
  corrected.versions.push({
    ...structuredClone(item.versions[0]),
    number: 2,
    title: "Current synthetic rate policy",
    body: "Current synthetic reviewed context",
    saved_at: "2026-11-04T12:03:00Z",
    provenance: { ...item.versions[0].provenance, review_state: "owner_corrected" },
  });
  const requests = [];
  const result = await passport.forgetPassportItemAndReadBack({
    item,
    etag: currentStoreETag(7),
    storeID,
    revision: 7,
    fetcher: async (input, init = {}) => {
      const url = String(input);
      const method = init.method ?? "GET";
      requests.push({ url, method, init });
      if (url === `/api/v1/passport/context/items/${item.id}/forget` && method === "POST") {
        throw new TypeError("synthetic lost response before commit");
      }
      if (url === "/api/v1/passport/context/items" && method === "GET") {
        return jsonResponse(snapshot(8, [corrected]), 200, { ETag: currentStoreETag(8) });
      }
      throw new Error(`Unexpected synthetic request: ${method} ${url}`);
    },
  });

  assert.equal(result.state, "still_present_after_unknown_response");
  assert.equal(result.loaded.snapshot.items[0].versions.at(-1).number, 2);
  assert.deepEqual(requests.map(({ method }) => method), ["POST", "GET"]);
  const notice = passport.passportForgetRecoveryNotice(result);
  assert.match(notice, /fresh list still shows exact item ctx-synthetic-gmail-01 at version 2/);
  assert.match(notice, /No retry was sent; review the current item before deciding/);
});

test("unavailable item-forget reconciliation remains unknown and never repeats the write", async () => {
  const item = syntheticPassportItem({ title: "Rate policy", body: "Synthetic reviewed context", savedAt: "2026-11-04T12:01:00Z" });
  const requests = [];
  await assert.rejects(passport.forgetPassportItemAndReadBack({
    item,
    etag: currentStoreETag(7),
    storeID,
    revision: 7,
    fetcher: async (input, init = {}) => {
      const url = String(input);
      const method = init.method ?? "GET";
      requests.push({ url, method });
      if (method === "POST") throw new TypeError("synthetic lost response");
      return jsonResponse({ error: "list unavailable" }, 503);
    },
  }), /outcome is unknown; no retry was sent/);
  assert.deepEqual(requests.map(({ method }) => method), ["POST", "GET"]);
});

test("known stale item-forget denial is not reclassified as an uncertain write", async () => {
  const item = syntheticPassportItem({ title: "Rate policy", body: "Synthetic reviewed context", savedAt: "2026-11-04T12:01:00Z" });
  const requests = [];
  await assert.rejects(passport.forgetPassportItemAndReadBack({
    item,
    etag: currentStoreETag(7),
    storeID,
    revision: 7,
    fetcher: async (input, init = {}) => {
      requests.push({ url: String(input), method: init.method ?? "GET" });
      return jsonResponse({ error: "Passport revision is stale; reload the current item." }, 409);
    },
  }), (error) => error.status === 409 && /revision is stale/.test(error.message));
  assert.deepEqual(requests.map(({ method }) => method), ["POST"], "a known CAS denial does not trigger fallback reconciliation or a second write");
});

test("absence without a newer Passport revision does not resolve a lost forget response", async () => {
  const item = syntheticPassportItem({ title: "Rate policy", body: "Synthetic reviewed context", savedAt: "2026-11-04T12:01:00Z" });
  const requests = [];
  await assert.rejects(passport.forgetPassportItemAndReadBack({
    item,
    etag: currentStoreETag(7),
    storeID,
    revision: 7,
    fetcher: async (input, init = {}) => {
      const method = init.method ?? "GET";
      requests.push(method);
      if (method === "POST") throw new TypeError("synthetic lost response");
      return jsonResponse(snapshot(7, []), 200, { ETag: currentStoreETag(7) });
    },
  }), /item is absent without a newer store revision.*outcome is unknown/);
  assert.deepEqual(requests, ["POST", "GET"]);
});

test("disconnect then exact source forget preserves a sibling source and context through fresh readback", async () => {
  const item = syntheticPassportItem({ title: "Rate policy", body: "Synthetic reviewed context", savedAt: "2026-11-04T12:01:00Z" });
  const siblingItem = syntheticSiblingPassportItem();
  const siblingSource = {
    source_ref: siblingItem.versions[0].provenance.source_ref,
    sha256: siblingItem.versions[0].provenance.source_sha256,
  };
  const preview = {
    source_ref: source.source_ref,
    source_sha256: source.sha256,
    retrieved_at: "2026-11-04T12:00:00Z",
    message_count: 1,
    derived_context: [{ item_id: item.id, title: item.versions[0].title, body: item.versions[0].body, version_count: 1 }],
    blocking_context_item_ids: [],
    safe_to_forget: true,
    provider_message_deleted: false,
    backup_claim: "not_managed_or_verified",
    erasure_claim: "not_securely_erased",
  };
  const requests = [];
  let revision = 7;
  let sources = [source, siblingSource];
  let items = [item, siblingItem];
  let connected = true;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, init });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse(connected ? {
      connected: true, account: { email: "owner@example.test", scope: gmailReview.GMAIL_READONLY_SCOPE, permission: "connected", connected_at: "2026-11-04T12:00:00Z" },
    } : { connected: false });
    if (url === "/api/v1/gmail/account" && method === "DELETE") {
      connected = false;
      return jsonResponse({ disconnected: true, retained_source_count: 2, retained_source_count_capped: false, imported_sources_remain: true });
    }
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources, limit: 20 });
    if (url === `/api/v1/passport/gmail-sources/${source.source_ref}/forget-preview` && method === "GET") {
      return jsonResponse(preview, 200, { ETag: currentStoreETag(7) });
    }
    if (url === `/api/v1/passport/gmail-sources/${source.source_ref}/forget` && method === "POST") {
      assert.equal(new Headers(init.headers).get("If-Match"), currentStoreETag(7));
      assert.deepEqual(JSON.parse(init.body), {
        source_sha256: source.sha256,
        expected_context_item_ids: [item.id],
        confirm_exact_deletion: true,
      });
      sources = [siblingSource];
      items = [siblingItem];
      revision = 8;
      return jsonResponse({
        result: {
          source_ref: source.source_ref,
          source_removed: true,
          source_absent_from_active_store: true,
          continuity_items_removed: 1,
          revision,
          scope: "active_store_only",
          provider_message_deleted: false,
          backup_claim: "not_managed_or_verified",
          erasure_claim: "not_securely_erased",
        },
        readback_verified: true,
        removed_context: [{ item_id: item.id, title: item.versions[0].title, body: item.versions[0].body, version_count: 1 }],
      });
    }
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status" && method === "GET") return jsonResponse({
      context_available: true,
      restart_recovery: "unqualified",
      source_backups_managed: false,
      real_mailbox_connected: connected,
      storage: { state: "available", locked: false, real_data_import_allowed: true, reason: "Synthetic test store only." },
    });
    if (url === "/api/v1/passport/context/items" && method === "GET") {
      return jsonResponse(snapshot(revision, items), 200, { ETag: currentStoreETag(revision) });
    }
    if (url === "/api/v1/gmail/sources?limit=100" && method === "GET") return jsonResponse({ sources, limit: 100 });
    throw new Error(`Unexpected synthetic request: ${method} ${url}`);
  };

  const gmailSession = new gmailReview.GmailSourceReviewSession(fetcher);
  assert.equal(await gmailSession.checkOwnerSession(), true);
  assert.equal(await gmailSession.disconnect(), true);
  assert.equal(gmailSession.getSnapshot().disconnectReport.retained_source_count, 2);
  assert.equal(connected, false);

  const review = await passport.previewPassportSourceForget(source, fetcher);
  assert.equal(review.preview.safe_to_forget, true);
  assert.equal(review.etag, currentStoreETag(7));
  assert.deepEqual(review.siblingSources, [siblingSource]);
  assert.equal(review.siblingContext.length, 1);
  assert.equal(review.siblingContext[0].item_id, siblingItem.id);
  const renderedReview = renderToStaticMarkup(React.createElement(passport.PassportSourceForgetReviewPanel, {
    review, pending: null, selectedSource: source, currentEtag: currentStoreETag(7), items,
    busy: false, onClose: () => {}, onConfirm: () => {},
  }));
  assert.match(renderedReview, new RegExp(source.sha256));
  assert.match(renderedReview, new RegExp(item.id));
  assert.match(renderedReview, /Passport checkpoint/);
  assert.match(renderedReview, /1 sibling source\(s\) and 1 sibling context item\(s\)/);
  const result = await passport.confirmPassportSourceForgetAndReadBack(review, fetcher);
  assert.equal(result.response.result.revision, 8);
  assert.deepEqual(result.workspace.snapshot.items, [siblingItem]);
  assert.deepEqual(result.workspace.sources, [siblingSource]);
  assert.match(passport.passportSourceForgetRecoveryNotice(result, review), /fresh readback preserved 1 sibling source\(s\) and 1 sibling context item\(s\)/);
  assert.deepEqual(requests.map(({ method }) => method), ["GET", "GET", "GET", "DELETE", "GET", "GET", "GET", "GET", "GET", "GET", "POST", "GET", "GET", "GET", "GET"]);
  assert.ok(requests.every(({ init }) => init.credentials === "same-origin" && init.cache === "no-store"));
  assert.ok(requests.every(({ url }) => !url.includes("/send") && !url.includes("/messages/")), "the local journey never mutates Gmail messages");
});

test("selected Gmail source shows one exact Passport citation and stale review cannot confirm scoped forget", () => {
  const selectedSource = { ...source, retrieved_at: "2026-11-04T12:00:00Z", byte_length: 512, message_count: 1 };
  const item = syntheticPassportItem({ title: "Rate policy", body: "Synthetic reviewed context", savedAt: "2026-11-04T12:01:00Z" });
  const sibling = syntheticSiblingPassportItem();
  const items = [item, sibling];
  const linked = renderToStaticMarkup(React.createElement(passport.PassportSelectedGmailSourceContext, { source: selectedSource, items }));
  assert.match(linked, new RegExp(item.id));
  assert.match(linked, new RegExp(message.message_ref));
  assert.match(linked, new RegExp(messageSHA256));
  assert.match(linked, new RegExp(quoteSHA256));
  assert.match(linked, new RegExp(`${selection.startByte}.?${selection.endByte}`));
  assert.doesNotMatch(linked, new RegExp(sibling.id), "the unrelated sibling item is not linked to the selected source");

  const preview = {
    source_ref: source.source_ref, source_sha256: source.sha256, retrieved_at: selectedSource.retrieved_at, message_count: 1,
    derived_context: [{ item_id: item.id, title: "Rate policy", body: "Synthetic reviewed context", version_count: 1 }],
    blocking_context_item_ids: [], safe_to_forget: true, provider_message_deleted: false,
    backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased",
  };
  const review = sourceForgetReview(preview, 7, [{ source_ref: sibling.versions[0].provenance.source_ref, sha256: sibling.versions[0].provenance.source_sha256 }]);
  assert.equal(passport.canConfirmPassportSourceForget(review, null, selectedSource, false, currentStoreETag(7), items), true);
  assert.equal(passport.canConfirmPassportSourceForget(review, null, selectedSource, false, currentStoreETag(8), items), false,
    "a newer Passport checkpoint closes the old deletion review");
  const driftedItem = structuredClone(item);
  driftedItem.versions[0].provenance.source_sha256 = "d".repeat(64);
  assert.equal(passport.canConfirmPassportSourceForget(review, null, selectedSource, false, currentStoreETag(7), [driftedItem, sibling]), false,
    "same source reference with changed item citation cannot confirm deletion");
  const reviewHTML = renderToStaticMarkup(React.createElement(passport.PassportSourceForgetReviewPanel, {
    review, pending: null, selectedSource, currentEtag: currentStoreETag(7), items,
    busy: false, onClose: () => {}, onConfirm: () => {},
  }));
  assert.match(reviewHTML, new RegExp(quoteSHA256), "the deletion preview shows the exact saved item citation");
  const staleHTML = renderToStaticMarkup(React.createElement(passport.PassportSourceForgetReviewPanel, {
    review, pending: null, selectedSource, currentEtag: currentStoreETag(8), items,
    busy: false, onClose: () => {}, onConfirm: () => {},
  }));
  assert.match(staleHTML, /reopen the exact deletion preview/i);
  assert.match(staleHTML, /<button[^>]*disabled=""[^>]*>Confirm removal from BHG<\/button>/);
});

test("source deletion preview rejects an omitted exclusively derived item before confirmation", async () => {
  const item = syntheticPassportItem({ title: "Rate policy", body: "Synthetic reviewed context", savedAt: "2026-11-04T12:01:00Z" });
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    requests.push([init.method ?? "GET", url]);
    if (url.endsWith("/forget-preview")) return jsonResponse({
      source_ref: source.source_ref, source_sha256: source.sha256, retrieved_at: "2026-11-04T12:00:00Z", message_count: 1,
      derived_context: [], blocking_context_item_ids: [], safe_to_forget: true, provider_message_deleted: false,
      backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased",
    }, 200, { ETag: currentStoreETag(7) });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status") return jsonResponse({ context_available: true, storage: { locked: false, real_data_import_allowed: true } });
    if (url === "/api/v1/passport/context/items") return jsonResponse(snapshot(7, [item]), 200, { ETag: currentStoreETag(7) });
    if (url === "/api/v1/gmail/sources?limit=100") return jsonResponse({ sources: [source], limit: 100 });
    throw new Error(`Unexpected synthetic request: ${url}`);
  };
  await assert.rejects(passport.previewPassportSourceForget(source, fetcher), /did not match a fresh exact source, derived-item list/);
  assert.ok(requests.every(([method]) => method === "GET"), "an incomplete preview never reaches deletion");
});

test("source deletion cannot report success when a sibling source or context version disappears", async (t) => {
  const item = syntheticPassportItem({ title: "Rate policy", body: "Synthetic reviewed context", savedAt: "2026-11-04T12:01:00Z" });
  const siblingItem = syntheticSiblingPassportItem();
  const siblingSource = {
    source_ref: siblingItem.versions[0].provenance.source_ref,
    sha256: siblingItem.versions[0].provenance.source_sha256,
  };
  const preview = {
    source_ref: source.source_ref, source_sha256: source.sha256, retrieved_at: "2026-11-04T12:00:00Z", message_count: 1,
    derived_context: [{ item_id: item.id, title: item.versions[0].title, body: item.versions[0].body, version_count: 1 }],
    blocking_context_item_ids: [], safe_to_forget: true, provider_message_deleted: false,
    backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased",
  };
  const review = sourceForgetReview(preview, 7, [siblingSource], [{ item_id: siblingItem.id, sha256: sha256(JSON.stringify(siblingItem)) }]);
  const changedSibling = structuredClone(siblingItem);
  changedSibling.versions[0].body = "Different synthetic sibling context after deletion.";
  for (const [name, sources, items] of [
    ["sibling source missing", [], [siblingItem]],
    ["sibling context changed", [siblingSource], [changedSibling]],
  ]) {
    await t.test(name, async () => {
      const requests = [];
      const fetcher = async (input, init = {}) => {
        const url = String(input);
        const method = init.method ?? "GET";
        requests.push([method, url]);
        if (url.endsWith("/forget") && method === "POST") return jsonResponse({
          result: { source_ref: source.source_ref, source_removed: true, source_absent_from_active_store: true,
            continuity_items_removed: 1, revision: 8, scope: "active_store_only", provider_message_deleted: false,
            backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased" },
          readback_verified: true, removed_context: preview.derived_context,
        });
        if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
        if (url === "/api/v1/passport/data/status") return jsonResponse({ context_available: true, storage: { locked: false, real_data_import_allowed: true } });
        if (url === "/api/v1/passport/context/items") return jsonResponse(snapshot(8, items), 200, { ETag: currentStoreETag(8) });
        if (url === "/api/v1/gmail/sources?limit=100") return jsonResponse({ sources, limit: 100 });
        throw new Error(`Unexpected synthetic request: ${method} ${url}`);
      };
      await assert.rejects(passport.confirmPassportSourceForgetAndReadBack(review, fetcher), /did not preserve every sibling/);
      assert.equal(requests.filter(([method]) => method === "POST").length, 1, "uncertain sibling readback never retries deletion");
    });
  }
});

test("lost source-forget response reconciles exact scope by GET and never repeats the POST", async () => {
  const item = syntheticPassportItem({ title: "Rate policy", body: "Synthetic reviewed context", savedAt: "2026-11-04T12:01:00Z" });
  const siblingItem = syntheticSiblingPassportItem();
  const siblingSource = {
    source_ref: siblingItem.versions[0].provenance.source_ref,
    sha256: siblingItem.versions[0].provenance.source_sha256,
  };
  const preview = {
    source_ref: source.source_ref, source_sha256: source.sha256, retrieved_at: "2026-11-04T12:00:00Z", message_count: 1,
    derived_context: [{ item_id: item.id, title: "Rate policy", body: "Synthetic reviewed context", version_count: 1 }],
    blocking_context_item_ids: [], safe_to_forget: true, provider_message_deleted: false,
    backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased",
  };
  const review = sourceForgetReview(preview, 7, [siblingSource], [{ item_id: siblingItem.id, sha256: sha256(JSON.stringify(siblingItem)) }]);
  assert.equal(passport.canConfirmPassportSourceForget(review, null, source, false, currentStoreETag(7), [item, siblingItem]), true);
  assert.equal(passport.canConfirmPassportSourceForget(review, review, source, false, currentStoreETag(7), [item, siblingItem]), false,
    "an unresolved exact operation cannot expose another confirm action");
  assert.equal(passport.canConfirmPassportSourceForget(review, null, { ...source, sha256: "b".repeat(64) }, false, currentStoreETag(7), [item, siblingItem]), false);
  let revision = 7;
  let sources = [source, siblingSource];
  let items = [item, siblingItem];
  let sourceReadUnavailable = true;
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ method, url });
    if (url.endsWith("/forget") && method === "POST") {
      assert.equal(new Headers(init.headers).get("If-Match"), review.etag);
      assert.deepEqual(JSON.parse(init.body), {
        source_sha256: source.sha256, expected_context_item_ids: [item.id], confirm_exact_deletion: true,
      });
      revision = 8;
      sources = [siblingSource];
      items = [siblingItem];
      throw new TypeError("synthetic response lost after exact source removal");
    }
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status") return jsonResponse({
      context_available: true, restart_recovery: "unqualified", source_backups_managed: false, real_mailbox_connected: false,
      storage: { state: "available", locked: false, real_data_import_allowed: true, reason: "Synthetic test store only." },
    });
    if (url === "/api/v1/passport/context/items") return jsonResponse(snapshot(revision, items), 200, { ETag: currentStoreETag(revision) });
    if (url === "/api/v1/gmail/sources?limit=100") {
      return sourceReadUnavailable
        ? jsonResponse({ error: "synthetic source index unavailable" }, 503)
        : jsonResponse({ sources, limit: 100 });
    }
    throw new Error(`Unexpected synthetic request: ${method} ${url}`);
  };

  await assert.rejects(passport.confirmPassportSourceForgetAndReadBack(review, fetcher), /outcome is unknown.*No retry was sent/i);
  assert.equal(requests.filter((request) => request.method === "POST").length, 1);
  const pendingMarkup = renderToStaticMarkup(React.createElement(passport.PassportSourceForgetPendingReview, {
    review, busy: false, onRecheck: () => {},
  }));
  assert.match(pendingMarkup, /gm-src-synthetic-01/);
  assert.match(pendingMarkup, new RegExp(source.sha256));
  assert.match(pendingMarkup, /Recheck exact source removal/);
  assert.doesNotMatch(pendingMarkup, /Confirm removal from BHG|Save to Passport/);

  sourceReadUnavailable = false;
  const reconciled = await passport.reconcilePassportSourceForget(review, fetcher);
  assert.equal(reconciled.state, "absent_after_unknown_response");
  assert.equal(reconciled.workspace.snapshot.revision, 8);
  assert.deepEqual(reconciled.workspace.sources, [siblingSource]);
  assert.deepEqual(reconciled.workspace.snapshot.items, [siblingItem]);
  assert.match(passport.passportSourceForgetRecoveryNotice(reconciled, review), /No retry was sent/);
  assert.match(passport.passportSourceForgetRecoveryNotice(reconciled, review), /1 sibling source\(s\) and 1 sibling context item\(s\) were preserved/);
  assert.equal(requests.filter((request) => request.method === "POST").length, 1, "rechecking performs GETs only");
  assert.equal(requests.some((request) => request.method === "GET" && request.url === "/api/v1/gmail/sources?limit=100"), true);
});

test("source-forget readback never treats an unavailable or capped source list as verified absence", async () => {
  const preview = {
    source_ref: source.source_ref, source_sha256: source.sha256, retrieved_at: "2026-11-04T12:00:00Z", message_count: 1,
    derived_context: [], blocking_context_item_ids: [], safe_to_forget: true, provider_message_deleted: false,
    backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased",
  };
  const review = sourceForgetReview(preview);
  for (const sourceList of [
    jsonResponse({ error: "synthetic source index unavailable" }, 503),
    jsonResponse({ sources: [], limit: 20 }),
    jsonResponse({ sources: Array.from({ length: 100 }, (_, index) => ({ source_ref: `other-${index}`, sha256: "b".repeat(64) })), limit: 100 }),
  ]) {
    let postCalls = 0;
    const fetcher = async (input, init = {}) => {
      const url = String(input);
      if (url.endsWith("/forget") && init.method === "POST") {
        postCalls += 1;
        return jsonResponse({
          result: { source_ref: source.source_ref, source_removed: true, source_absent_from_active_store: true,
            continuity_items_removed: 0, revision: 8, scope: "active_store_only", provider_message_deleted: false,
            backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased" },
          readback_verified: true, removed_context: [],
        });
      }
      if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
      if (url === "/api/v1/passport/data/status") return jsonResponse({ context_available: true, storage: { locked: false, real_data_import_allowed: true } });
      if (url === "/api/v1/passport/context/items") return jsonResponse(snapshot(8, []), 200, { ETag: currentStoreETag(8) });
      if (url === "/api/v1/gmail/sources?limit=100") return sourceList.clone();
      throw new Error(`Unexpected synthetic request ${url}`);
    };
    await assert.rejects(passport.confirmPassportSourceForgetAndReadBack(review, fetcher), /readback did not confirm|outcome is unknown/i);
    assert.equal(postCalls, 1);
  }
});

test("lost source-forget response with the exact source still present requires a new preview before any retry", async () => {
  const review = sourceForgetReview({
    source_ref: source.source_ref, source_sha256: source.sha256, retrieved_at: "2026-11-04T12:00:00Z", message_count: 1,
    derived_context: [], blocking_context_item_ids: [], safe_to_forget: true, provider_message_deleted: false,
    backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased",
  });
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ method, url });
    if (url.endsWith("/forget") && method === "POST") throw new TypeError("synthetic response lost before commit");
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status") return jsonResponse({ context_available: true, storage: { locked: false, real_data_import_allowed: true } });
    if (url === "/api/v1/passport/context/items") return jsonResponse(snapshot(7, []), 200, { ETag: currentStoreETag(7) });
    if (url === "/api/v1/gmail/sources?limit=100") return jsonResponse({ sources: [source], limit: 100 });
    throw new Error(`Unexpected synthetic request ${method} ${url}`);
  };
  const result = await passport.confirmPassportSourceForgetAndReadBack(review, fetcher);
  assert.equal(result.state, "still_present_after_unknown_response");
  assert.match(passport.passportSourceForgetRecoveryNotice(result, review), /review a new deletion preview before deciding/);
  assert.equal(requests.filter((request) => request.method === "POST").length, 1);
  assert.equal(requests.filter((request) => request.method === "GET").length, 4);
});

test("source forget denies unsafe preview and stale post-delete readback", async () => {
  const unsafePreview = {
    source_ref: source.source_ref,
    source_sha256: source.sha256,
    retrieved_at: "2026-11-04T12:00:00Z",
    message_count: 1,
    derived_context: [],
    blocking_context_item_ids: ["ctx-synthetic-mixed-source"],
    safe_to_forget: false,
    provider_message_deleted: false,
    backup_claim: "not_managed_or_verified",
    erasure_claim: "not_securely_erased",
  };
  const unsafeReview = sourceForgetReview(unsafePreview);
  let confirmationRequests = 0;
  await assert.rejects(passport.confirmPassportSourceForgetAndReadBack(unsafeReview, async () => {
    confirmationRequests += 1;
    return jsonResponse({});
  }), /provenance blocker/);
  assert.equal(confirmationRequests, 0, "unsafe preview cannot reach the deletion endpoint");

  const exactPreview = { ...unsafePreview, derived_context: [], blocking_context_item_ids: [], safe_to_forget: true };
  let readbackListCalls = 0;
  const staleReview = sourceForgetReview(exactPreview);
  await assert.rejects(passport.confirmPassportSourceForgetAndReadBack(staleReview, async (input) => {
    const url = String(input);
    if (url.endsWith("/forget")) return jsonResponse({
      result: {
        source_ref: source.source_ref, source_removed: true, source_absent_from_active_store: true,
        continuity_items_removed: 0, revision: 8, scope: "active_store_only", provider_message_deleted: false,
        backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased",
      },
      readback_verified: true,
      removed_context: [],
    });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status") return jsonResponse({ context_available: true, storage: { locked: false, real_data_import_allowed: true } });
    if (url === "/api/v1/passport/context/items") {
      readbackListCalls += 1;
      return jsonResponse(snapshot(7, []), 200, { ETag: currentStoreETag(7) });
    }
    if (url === "/api/v1/gmail/sources?limit=100") return jsonResponse({ sources: [] });
    throw new Error(`Unexpected synthetic request ${String(input)}`);
  }), /Fresh Passport readback did not confirm/);
  assert.equal(readbackListCalls, 1);
});
