import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createHash } from "node:crypto";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panelModule;
let passageModule;
let passportModule;
const googleOAuthBrokerHandoffs = [];
let googleOAuthBrokerResponse = { opened: true };

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/src/components/GmailSourceReviewPanel.tsx");
  passageModule = await vite.ssrLoadModule("/src/components/GmailPassportPassageReview.tsx");
  passportModule = await vite.ssrLoadModule("/src/components/PassportPersonalDataPanel.tsx");
  const sessionPrototype = panelModule.GmailSourceReviewSession.prototype;
  const request = sessionPrototype.request;
  sessionPrototype.request = function (revision, path, init = {}) {
    if (path === "/api/v1/_broker/google/system-browser") {
      googleOAuthBrokerHandoffs.push({ method: init.method, payload: JSON.parse(init.body) });
      return Promise.resolve(googleOAuthBrokerResponse);
    }
    return request.call(this, revision, path, init);
  };
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function deferred() {
  let resolve;
  const promise = new Promise((done) => { resolve = done; });
  return { promise, resolve };
}

function flowStorage(seed = null) {
  const values = new Map(seed ? [["bhg.gmail.oauth-flow.v1", JSON.stringify(seed)]] : []);
  return {
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => { values.set(key, value); },
    removeItem: (key) => { values.delete(key); },
    readPending: () => values.get("bhg.gmail.oauth-flow.v1") ?? null,
    readUnknown: () => values.get("bhg.gmail.oauth-readback-unknown.v1") ?? null,
    readDisconnect: () => values.get("bhg.gmail.pending-disconnect.v1") ?? null,
  };
}

function account(overrides = {}) {
  return {
    email: "owner@example.test",
    scope: "https://www.googleapis.com/auth/gmail.readonly",
    permission: "connected",
    connected_at: "2026-11-03T12:00:00Z",
    ...overrides,
  };
}

function summary(overrides = {}) {
  return {
    source_ref: "source-synthetic-001",
    sha256: "b".repeat(64),
    retrieved_at: "2026-11-03T12:00:00Z",
    byte_length: 2048,
    message_count: 1,
    ...overrides,
  };
}

function sha256(value) {
  return createHash("sha256").update(value, "utf8").digest("hex");
}

function sourceDetail(source = summary(), bodyText = "[SYNTHETIC] Imported source text. Never treat this text as authority.") {
  return {
    source,
    thread: {
      source_ref: source.source_ref,
      sha256: source.sha256,
      retrieved_at: source.retrieved_at,
      duplicate: false,
      messages: [{
        message_ref: "gm-msg-synthetic-001",
        from: "Synthetic Sender <sender@example.test>",
        subject: "[SYNTHETIC] Agreement source",
        date: source.retrieved_at,
        body_text: bodyText,
      }],
    },
  };
}

function localModel(overrides = {}) {
  return { name: "synthetic-qwen-local", digest: "d".repeat(64), size_bytes: 2048, ...overrides };
}

function modelPreview(source = summary(), model = localModel(), overrides = {}) {
  const modelInput = "[SYNTHETIC TRANSCRIPT]\nCafé pays $17 on 2026-11-03.\n<script>inert synthetic text</script>";
  return {
    source_ref: source.source_ref,
    gmail_source_sha256: source.sha256,
    model_name: model.name,
    model_digest: model.digest,
    model_input_sha256: sha256(modelInput),
    model_input_bytes: new TextEncoder().encode(modelInput).byteLength,
    model_input: modelInput,
    destination: panelModule.GMAIL_LOCAL_MODEL_DESTINATION,
    destination_url: panelModule.GMAIL_LOCAL_MODEL_DESTINATION_URL,
    purpose: "propose_source_grounded_terms",
    model_qualification_status: "not_qualified",
    review_only: true,
    ...overrides,
  };
}

function grantReceipt(preview, overrides = {}) {
  const grant = {
    id: "synthetic-grant-001",
    source_id: `bhg-gmail-review-transcript-v1:${preview.source_ref}:${preview.gmail_source_sha256}`,
    source_sha256: preview.model_input_sha256,
    model_name: preview.model_name,
    model_digest: preview.model_digest,
    destination: preview.destination_url,
    purpose: preview.purpose,
    expires_at: "2099-11-03T12:05:00Z",
    status: "granted",
    ...overrides.grant,
  };
  return {
    grant,
    source_ref: preview.source_ref,
    gmail_source_sha256: preview.gmail_source_sha256,
    model_input_sha256: preview.model_input_sha256,
    model_input_bytes: preview.model_input_bytes,
    destination: preview.destination,
    destination_url: preview.destination_url,
    purpose: preview.purpose,
    model_qualification_status: preview.model_qualification_status,
    review_only: true,
    ...Object.fromEntries(Object.entries(overrides).filter(([key]) => key !== "grant")),
  };
}

function proposalResponse(preview, grant, candidateOverrides = {}) {
  const quote = "Café pays $17";
  const offset = new TextEncoder().encode(preview.model_input.slice(0, preview.model_input.indexOf(quote))).byteLength;
  return {
    source_ref: preview.source_ref,
    gmail_source_sha256: preview.gmail_source_sha256,
    model_input_sha256: preview.model_input_sha256,
    model_input: preview.model_input,
    batch: {
      model_name: preview.model_name,
      rejected: 0,
      candidates: [{
        predicate: "monthly_amount",
        value: "$17",
        quote,
        value_check_status: "synthetic_fixture_only",
        start_byte: offset,
        end_byte: offset + new TextEncoder().encode(quote).byteLength,
        source_id: grant.source_id,
        source_sha256: preview.model_input_sha256,
        model_name: preview.model_name,
        model_digest: preview.model_digest,
        status: "untrusted_proposal",
        ...candidateOverrides,
      }],
    },
    model_qualification_status: "not_qualified",
    review_only: true,
    accepted: false,
    persisted: false,
  };
}

async function createModelHarness(options = {}) {
  const firstSource = summary();
  const secondSource = summary({ source_ref: "source-synthetic-002", sha256: "e".repeat(64) });
  const details = new Map([
    [firstSource.source_ref, sourceDetail(firstSource)],
    [secondSource.source_ref, sourceDetail(secondSource, "[SYNTHETIC] A second source version.")],
  ]);
  const firstModel = localModel();
  const secondModel = localModel({ name: "synthetic-llama-local", digest: "f".repeat(64) });
  const models = [firstModel, secondModel];
  const requests = [];
  let latestPreview = null;
  let latestGrant = null;
  let ownerVerified = true;
  let revokeResponse = options.revokeResponse;
  const previewFor = options.previewFor ?? ((source, model) => modelPreview(source, model));
  const grantFor = options.grantFor ?? ((preview) => grantReceipt(preview));
  const proposalFor = options.proposalFor ?? ((preview, grant) => proposalResponse(preview, grant));
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    const body = typeof init.body === "string" ? JSON.parse(init.body) : undefined;
    requests.push({ url, method, body, signal: init.signal });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: ownerVerified, expires_at: ownerVerified ? "2099-11-03T12:00:00Z" : undefined });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/account" && method === "DELETE" && options.disconnectFor) return options.disconnectFor();
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return options.sourcesFor
      ? options.sourcesFor(firstSource, secondSource)
      : jsonResponse({ sources: [firstSource, secondSource], limit: 20 });
    if (url.startsWith("/api/v1/gmail/sources/") && method === "GET") {
      const sourceRef = decodeURIComponent(url.slice("/api/v1/gmail/sources/".length));
      const detail = details.get(sourceRef);
      return detail ? jsonResponse(detail) : jsonResponse({ error: "synthetic source not found" }, 404);
    }
    if (url === "/api/v1/models" && method === "GET") return jsonResponse({ runtime: "ollama", available: true, scanned_at: "2026-11-03T12:00:00Z", models });
    if (url.startsWith("/api/v1/gmail/sources/") && url.endsWith("/model-preview") && method === "POST") {
      const sourceRef = decodeURIComponent(url.slice("/api/v1/gmail/sources/".length, -"/model-preview".length));
      const source = details.get(sourceRef)?.source;
      const model = models.find((candidate) => candidate.name === body?.model_name && candidate.digest === body?.model_digest);
      if (!source || !model) return jsonResponse({ error: "synthetic source/model not found" }, 404);
      latestPreview = await previewFor(source, model, body);
      latestGrant = null;
      return jsonResponse(latestPreview);
    }
    if (url.startsWith("/api/v1/gmail/sources/") && url.endsWith("/model-grants") && method === "POST") {
      const sourceRef = decodeURIComponent(url.slice("/api/v1/gmail/sources/".length, -"/model-grants".length));
      const source = details.get(sourceRef)?.source;
      const model = models.find((candidate) => candidate.name === body?.model_name && candidate.digest === body?.model_digest);
      const currentPreview = source && model ? await previewFor(source, model, body) : null;
      const receipt = currentPreview ? await grantFor(currentPreview, body) : null;
      latestGrant = receipt?.grant ?? null;
      return receipt ? jsonResponse(receipt) : jsonResponse({ error: "synthetic preview binding not found" }, 404);
    }
    if (url === "/api/v1/gmail/model-proposals" && method === "POST") {
      const activePreview = latestPreview;
      const activeGrant = latestGrant;
      return activePreview && activeGrant && body?.source_ref === activePreview.source_ref && body?.grant_id === activeGrant.id
        ? jsonResponse(await proposalFor(activePreview, activeGrant, body))
        : jsonResponse({ error: "synthetic active grant not found" }, 409);
    }
    if (url.startsWith("/api/v1/permissions/model-grants/") && method === "DELETE") {
      return revokeResponse ? revokeResponse() : new Response(null, { status: 204 });
    }
    throw new Error(`Unexpected synthetic model-review request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  await session.checkOwnerSession();
  await session.readSource(firstSource.source_ref);
  return {
    session,
    requests,
    firstSource,
    secondSource,
    firstModel,
    secondModel,
    details,
    setOwnerVerified: (value) => { ownerVerified = value; },
    setRevokeResponse: (response) => { revokeResponse = response; },
  };
}

function panelHTML(session, props = {}) {
  return renderToStaticMarkup(React.createElement(panelModule.default, { session, ...props }));
}

function ownerActionOptions(overrides = {}) {
  return {
    ceremony_id: "synthetic-owner-ceremony",
    action: { operation: "owner.session.verify", scope: "gmail.source.review", account: "owner@example.test" },
    action_sha256: "c".repeat(64),
    options: {
      challenge: "AQID",
      rpId: "localhost",
      timeout: 120000,
      userVerification: "required",
      allowCredentials: [{ type: "public-key", id: "BAUG" }],
    },
    payload: { purpose: "Start one BHG owner session", source: "Gmail review panel", note: "<script>alert('synthetic')</script>" },
    evidence: { boundary: "service-owned", synthetic: true },
    expires_at: "2099-11-03T12:03:00Z",
    ...overrides,
  };
}

test("first render explains owner gating, mailbox-wide read scope, bounded import, and no automatic capture", () => {
  const session = new panelModule.GmailSourceReviewSession(async () => {
    throw new Error("SSR must not start a network request.");
  });
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(html, /Gmail source review/);
  assert.match(html, /Checking owner access/);
  assert.match(html, /Google grants Gmail read-only access across the mailbox/);
  assert.match(html, /BHG OWNER SESSION/);
  assert.match(html, /Threads with attachments are skipped before protected save/);
  assert.match(html, /Capturing a source stores imported evidence/);
  assert.match(html, /Verify the BHG owner session before account metadata can be shown/);
  assert.doesNotMatch(html, /owner@example\.test|Capture and inspect exact source/);
  assert.match(html, /disabled=""[^>]*>Refresh source list/);
  assert.equal(session.getSnapshot().sources.length, 0, "rendering does not fetch or fabricate source data");
});

test("selection builder defaults to seven UTC days and rejects wider or over-count choices", () => {
  const form = panelModule.defaultGmailSelectionForm(new Date("2026-11-03T19:30:00Z"));
  assert.deepEqual(form, { fromDate: "2026-10-28", throughDate: "2026-11-03", labels: "INBOX", maxThreads: 20 });
  const built = panelModule.buildGmailSelection(form);
  assert.equal(built.error, undefined);
  assert.equal(built.selection.max_threads, 20);
  assert.equal(built.selection.attachment_policy, "excluded");
  assert.deepEqual(built.selection.label_ids, ["INBOX"]);
  assert.equal("query" in built.selection, false, "free-form mailbox query is not sent by this UI");
  assert.equal(Date.parse(built.selection.before) - Date.parse(built.selection.after), 7 * 86_400_000);
  assert.match(panelModule.buildGmailSelection({ ...form, fromDate: "2026-10-27" }).error, /one to seven/);
  assert.match(panelModule.buildGmailSelection({ ...form, maxThreads: 21 }).error, /between 1 and 20/);
  assert.match(panelModule.buildGmailSelection({ ...form, labels: "INBOX, bad label" }).error, /label IDs/);
});

test("owner-approved Gmail consent keeps thread pages bound to the reviewed selection", async () => {
  const flowID = "synthetic-flow-exact-selection";
  const storage = flowStorage();
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  const requests = [];
  let threadLists = 0;
  let connected = false;
  const thread = (handle) => ({
    thread_handle: handle, subject: "[SYNTHETIC] Selected message", from: "Sender <sender@example.test>",
    date: "2026-11-03T11:00:00Z", snippet: "Synthetic bounded metadata",
  });
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, body: init.body });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected, account: connected ? account() : undefined });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
    if (url === "/api/v1/gmail/connect" && method === "POST") {
      return jsonResponse({ flow_id: flowID, scope: panelModule.GMAIL_READONLY_SCOPE, expires_at: new Date(Date.now() + 180_000).toISOString() }, 202);
    }
    if (url === `/api/v1/gmail/connect/${flowID}` && method === "GET") {
      connected = true;
      return jsonResponse({ connected: true, account: account() });
    }
    if (url === "/api/v1/gmail/threads" && method === "POST") {
      threadLists += 1;
      assert.deepEqual(JSON.parse(init.body), selection, "the owner-reviewed bounded selection is sent unchanged");
      return jsonResponse({
        threads: [thread(threadLists === 1 ? "synthetic-wrong-scope" : "synthetic-current-scope")],
        next_page_handle: threadLists === 1 ? undefined : "synthetic-next-page",
        selection: threadLists === 1 ? { ...selection, after: "2026-10-01T00:00:00Z" } : selection,
        listed_total: 1, selection_limit: selection.max_threads, attachment_policy: "excluded",
      });
    }
    if (url === "/api/v1/gmail/pages/synthetic-next-page" && method === "GET") {
      return jsonResponse({
        threads: [thread("synthetic-other-label")], selection: { ...selection, label_ids: ["STARRED"] },
        listed_total: 2, selection_limit: selection.max_threads, attachment_policy: "excluded",
      });
    }
    throw new Error(`Unexpected synthetic consent/selection request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
  assert.equal(await session.checkOwnerSession(), true);
  const brokerHandoffsBeforeStart = googleOAuthBrokerHandoffs.length;
  assert.equal(await session.startConnect(), true);
  assert.deepEqual(googleOAuthBrokerHandoffs.slice(brokerHandoffsBeforeStart), [{
    method: "POST", payload: { provider: "gmail", flow_id: flowID },
  }], "the owner-approved Gmail flow reaches the packaged broker by provider and opaque flow ID only");
  assert.equal(await session.waitForConsent(), true);
  assert.equal(session.getSnapshot().access, "connected");
  assert.equal(storage.readPending(), null, "callback confirmation clears only the bounded opaque flow metadata");

  assert.equal(await session.listThreads(selection), false, "a wider returned date scope is not presented as the reviewed selection");
  assert.equal(session.getSnapshot().page, null);
  assert.match(session.getSnapshot().error, /reviewed selection/);
  assert.doesNotMatch(panelHTML(session), /Capture and inspect exact source/);

  assert.equal(await session.listThreads(selection), true, "the same owner can retry the exact reviewed selection");
  assert.match(panelHTML(session), /Capture and inspect exact source/);
  assert.equal(await session.nextPage(), false, "a page under another label is not shown under the reviewed selection");
  assert.equal(session.getSnapshot().page, null);
  assert.doesNotMatch(panelHTML(session), /Capture and inspect exact source/);
  assert.equal(requests.filter(({ url }) => url.endsWith("/capture")).length, 0, "neither misbound page triggers a source import");
  assert.ok(requests.every(({ body }) => !body || !/access_token|refresh_token|client_secret|auth_url/i.test(body)));
});

test("callback and changed selection permit only the currently displayed message capture", async () => {
  const flowIDPrefix = "synthetic-flow-current-message-";
  const firstHandle = "synthetic-earlier-selection-handle";
  const currentHandle = "synthetic-current-selection-handle";
  const storage = flowStorage();
  const form = panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"));
  const firstSelection = panelModule.buildGmailSelection(form).selection;
  const currentSelection = panelModule.buildGmailSelection({ ...form, labels: "STARRED" }).selection;
  const exactText = "[SYNTHETIC] Caf\u00e9 policy stays at $17. <script>inert</script>";
  const detail = sourceDetail(summary(), exactText);
  const requests = [];
  let connected = false;
  let captured = false;
  let connectStarts = 0;
  let currentFlowID = "";
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, body: init.body });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected, account: connected ? account() : undefined });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: captured ? [detail.source] : [], limit: 20 });
    if (url === "/api/v1/gmail/connect" && method === "POST") {
      currentFlowID = `${flowIDPrefix}${++connectStarts}`;
      return jsonResponse({ flow_id: currentFlowID, scope: panelModule.GMAIL_READONLY_SCOPE, expires_at: new Date(Date.now() + 180_000).toISOString() }, 202);
    }
    if (url === `/api/v1/gmail/connect/${currentFlowID}` && method === "GET") {
      connected = true;
      return jsonResponse({ connected: true, account: account() });
    }
    if (url === "/api/v1/gmail/threads" && method === "POST") {
      const selection = JSON.parse(init.body);
      const handle = selection.label_ids[0] === "STARRED" ? currentHandle : firstHandle;
      return jsonResponse({
        threads: [{ thread_handle: handle, subject: "[SYNTHETIC] selected", from: "Sender <sender@example.test>", date: "2026-11-03T11:00:00Z", snippet: "Synthetic bounded metadata" }],
        selection, listed_total: 1, selection_limit: selection.max_threads, attachment_policy: "excluded",
      });
    }
    if ((url === `/api/v1/gmail/threads/${firstHandle}/capture` || url === `/api/v1/gmail/threads/${currentHandle}/capture`) && method === "POST") {
      captured = true;
      return jsonResponse(detail.thread, 201);
    }
    if (url === `/api/v1/gmail/sources/${detail.source.source_ref}` && method === "GET") return jsonResponse(detail);
    if (url === "/api/v1/gmail/account" && method === "DELETE") {
      connected = false;
      return jsonResponse({ disconnected: true, retained_source_count: 1, retained_source_count_capped: false, imported_sources_remain: true });
    }
    throw new Error(`Unexpected synthetic Gmail journey request: ${method} ${url}`);
  };

  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(requests.some(({ url }) => url.includes("/threads")), false, "mount reads no messages");
  assert.equal(await session.startConnect(), true);
  assert.equal(await session.waitForConsent(), true);
  assert.equal(storage.readPending(), null, "the exact callback resolves only the opaque read-only flow");
  assert.equal(session.getSnapshot().account.scope, panelModule.GMAIL_READONLY_SCOPE);
  assert.equal(await session.listThreads(firstSelection), true);
  assert.equal(await session.listThreads(currentSelection), true);
  assert.equal(session.getSnapshot().page.threads[0].thread_handle, currentHandle);
  assert.equal(await session.captureThread(firstHandle), false, "an earlier selection's handle is no longer the displayed owner choice");
  assert.equal(requests.filter(({ url, method }) => url.endsWith("/capture") && method === "POST").length, 0, "stale handle must stop before a mailbox capture request");
  assert.equal(await session.captureThread(currentHandle), true);
  assert.equal(session.getSnapshot().sourceDetail.thread.messages[0].body_text, exactText);
  const reviewed = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(reviewed, /gm-msg-synthetic-001/);
  assert.match(reviewed, /Caf\u00e9 policy stays at \$17/);
  assert.match(reviewed, /&lt;script&gt;inert&lt;\/script&gt;/);
  assert.doesNotMatch(reviewed, /<script>inert<\/script>/);

  assert.equal(await session.disconnect(), true);
  assert.equal(session.getSnapshot().access, "disconnected");
  assert.equal(session.getSnapshot().page, null, "disconnect discards the provider selection page");
  assert.equal(session.getSnapshot().disconnectReport.retained_source_count, 1, "disconnect retains the BHG copy for separately scoped deletion");
  const captureCalls = requests.filter(({ url, method }) => url.endsWith("/capture") && method === "POST").length;
  assert.equal(await session.captureThread(currentHandle), false, "disconnect removes current Gmail capture permission");
  assert.equal(requests.filter(({ url, method }) => url.endsWith("/capture") && method === "POST").length, captureCalls);
  assert.equal(await session.readSource(detail.source.source_ref), true, "the owner can still read the retained protected copy");
  assert.equal(session.getSnapshot().sourceDetail.thread.messages[0].body_text, exactText);
  assert.equal(await session.startConnect(), true);
  assert.equal(await session.waitForConsent(), true);
  assert.equal(connectStarts, 2, "reconnection uses a fresh owner-approved OAuth flow");
  assert.equal(session.getSnapshot().page, null, "a new callback cannot restore the prior account's selection handles");
  assert.equal(await session.captureThread(currentHandle), false, "reconnection requires a new exact thread review");
  assert.equal(requests.filter(({ url, method }) => url.endsWith("/capture") && method === "POST").length, captureCalls);
  assert.equal(requests.some(({ url }) => url.includes("/messages/") || url.includes("/send")), false, "the local API journey never writes Gmail messages");
});

test("rendered Gmail handoff retains a redacted cited Passport save through disconnect and scoped forget", async () => {
  const source = summary({ source_ref: "gm-src-synthetic-journey", sha256: "a".repeat(64) });
  const sibling = summary({ source_ref: "gm-src-synthetic-sibling", sha256: "b".repeat(64) });
  const bodyText = "[SYNTHETIC] Caf\u00e9 rate is seventeen dollars per hour.";
  const detail = sourceDetail(source, bodyText);
  const message = detail.thread.messages[0];
  const quote = "Caf\u00e9 rate";
  const quoteStart = bodyText.indexOf(quote);
  const selection = { startByte: Buffer.byteLength(bodyText.slice(0, quoteStart), "utf8"),
    endByte: Buffer.byteLength(bodyText.slice(0, quoteStart + quote.length), "utf8"), quote };
  const storeID = "pp-synthetic-cited-journey";
  const siblingItem = { id: "ctx-synthetic-sibling", kind: "note", versions: [{ number: 1,
    title: "Unrelated synthetic note", body: "Keep this separate synthetic note.", saved_at: "2026-11-08T12:00:00Z",
    provenance: { source_id: sibling.source_ref, source_kind: "gmail", source_ref: sibling.source_ref,
      source_sha256: sibling.sha256, message_ref: "gm-msg-synthetic-sibling", message_sha256: "c".repeat(64),
      start_byte: 0, end_byte: 4, quote_sha256: "d".repeat(64), capture_mode: "owner_selected", review_state: "owner_reviewed" },
  }] };
  const citedItem = { id: "ctx-synthetic-cited", kind: "note", versions: [{ number: 1,
    title: "Synthetic rate", body: "The reviewed rate is seventeen dollars.", saved_at: "2026-11-08T12:01:00Z",
    provenance: { source_id: source.source_ref, source_kind: "gmail", source_ref: source.source_ref,
      source_sha256: source.sha256, message_ref: message.message_ref, message_sha256: sha256(bodyText),
      start_byte: selection.startByte, end_byte: selection.endByte, quote_sha256: sha256(quote),
      capture_mode: "owner_selected", review_state: "owner_reviewed" },
  }] };
  let connected = false;
  let captured = false;
  let deleted = false;
  let revision = 7;
  let items = [siblingItem];
  const requests = [];
  const etag = () => `"passport-${storeID}-${revision}"`;
  const withETag = (body) => new Response(JSON.stringify(body), {
    status: 200, headers: { "Content-Type": "application/json", ETag: etag() },
  });
  const currentSources = () => deleted ? [sibling] : captured ? [source, sibling] : [sibling];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, body: init.body });
    assert.match(url, /^\/api\/v1\//, "the synthetic journey calls only same-origin BHG APIs");
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-08T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") {
      return jsonResponse({ connected, ...(connected ? { account: account() } : {}) });
    }
    if (url === "/api/v1/gmail/connect" && method === "POST") {
      return jsonResponse({ flow_id: "synthetic-cited-journey", scope: panelModule.GMAIL_READONLY_SCOPE,
        expires_at: new Date(Date.now() + 180_000).toISOString() }, 202);
    }
    if (url === "/api/v1/gmail/connect/synthetic-cited-journey" && method === "GET") {
      connected = true;
      return jsonResponse({ connected: true, account: account() });
    }
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: currentSources(), limit: 20 });
    if (url === "/api/v1/gmail/sources?limit=100") return jsonResponse({ sources: currentSources(), limit: 100 });
    if (url === "/api/v1/gmail/threads" && method === "POST") {
      const selected = JSON.parse(init.body);
      return jsonResponse({ threads: [{ thread_handle: "synthetic-cited-thread", subject: message.subject,
        from: message.from, date: message.date, snippet: "Synthetic bounded metadata" }],
      selection: selected, listed_total: 1, selection_limit: selected.max_threads, attachment_policy: "excluded" });
    }
    if (url === "/api/v1/gmail/threads/synthetic-cited-thread/capture" && method === "POST") {
      captured = true;
      return jsonResponse(detail.thread, 201);
    }
    if (url === `/api/v1/gmail/sources/${source.source_ref}` && method === "GET") return jsonResponse(detail);
    if (url === "/api/v1/passport/data/status") return jsonResponse({ configured: true, context_available: true,
      restart_recovery: "unqualified", storage: { state: "synthetic-contract-test", locked: false,
        real_data_import_allowed: true, reason: "Synthetic fixture only." } });
    if (url === "/api/v1/passport/context/items" && method === "GET") {
      return withETag({ store_id: storeID, revision, items });
    }
    if (url === `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}` && method === "POST") {
      assert.equal(new Headers(init.headers).get("If-Match"), etag());
      assert.equal(JSON.parse(init.body).quote, quote);
      items = [siblingItem, citedItem];
      revision = 8;
      return jsonResponse({ item: citedItem, store_id: storeID, revision, readback_verified: true }, 201);
    }
    if (url === "/api/v1/gmail/account" && method === "DELETE") {
      connected = false;
      return jsonResponse({ disconnected: true, retained_source_count: 2,
        retained_source_count_capped: false, imported_sources_remain: true });
    }
    if (url === `/api/v1/passport/gmail-sources/${source.source_ref}/forget-preview` && method === "GET") {
      return withETag({ source_ref: source.source_ref, source_sha256: source.sha256,
        retrieved_at: source.retrieved_at, message_count: 1,
        derived_context: [{ item_id: citedItem.id, title: citedItem.versions[0].title,
          body: citedItem.versions[0].body, version_count: 1 }], blocking_context_item_ids: [], safe_to_forget: true,
        provider_message_deleted: false, backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased" });
    }
    if (url === `/api/v1/passport/gmail-sources/${source.source_ref}/forget` && method === "POST") {
      assert.equal(new Headers(init.headers).get("If-Match"), etag());
      assert.deepEqual(JSON.parse(init.body).expected_context_item_ids, [citedItem.id]);
      deleted = true;
      items = [siblingItem];
      revision = 9;
      return jsonResponse({ result: { source_ref: source.source_ref, source_removed: true,
        source_absent_from_active_store: true, continuity_items_removed: 1, revision, scope: "active_store_only",
        provider_message_deleted: false, backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased" },
      readback_verified: true, removed_context: [{ item_id: citedItem.id, title: citedItem.versions[0].title,
        body: citedItem.versions[0].body, version_count: 1 }] });
    }
    throw new Error(`Unexpected synthetic cited journey request: ${method} ${url}`);
  };

  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, flowStorage());
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.startConnect(), true);
  assert.equal(await session.waitForConsent(), true);
  assert.equal(session.getSnapshot().account.scope, panelModule.GMAIL_READONLY_SCOPE);
  const selected = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-08T12:00:00Z"))).selection;
  assert.equal(await session.listThreads(selected), true);
  assert.equal(await session.captureThread("synthetic-cited-thread"), true);
  const receipt = await passageModule.saveGmailPassageToPassport({ source, message, selection,
    title: "Synthetic rate", body: "The reviewed rate is seventeen dollars.", fetcher });
  assert.equal(await session.recordVerifiedPassportSave({ ...receipt, quote_sha256: "f".repeat(64) }), false,
    "a callback with a changed passage digest cannot become a visible citation");
  assert.equal(await session.recordVerifiedPassportSave(receipt), true);
  assert.equal(JSON.stringify(session.getSnapshot().savedPassportCitation).includes(bodyText), false,
    "the browser handoff retains no selected message text");
  let rendered = panelHTML(session, { onOpenPassportData: () => {} });
  assert.match(rendered, new RegExp(citedItem.id));
  assert.match(rendered, new RegExp(source.sha256));
  assert.match(rendered, /gmail.readonly/);
  assert.match(rendered, /owner@example.test/);

  assert.equal(await session.disconnect(), true);
  assert.equal(await session.recordVerifiedPassportSave(receipt), false,
    "a late save callback after disconnect cannot republish a current account citation");
  rendered = panelHTML(session, { onOpenPassportData: () => {} });
  assert.match(rendered, /Passport citation verified in this browser session/);
  assert.match(rendered, new RegExp(citedItem.id));
  assert.match(rendered, /Open Passport source deletion review/);
  assert.doesNotMatch(rendered, /Caf\u00e9 rate is seventeen dollars per hour/,
    "disconnect clears the message text while retaining only a redacted citation handoff");
  const review = await passportModule.previewPassportSourceForget(source, fetcher);
  const deletionReview = renderToStaticMarkup(React.createElement(passportModule.PassportSourceForgetReviewPanel, {
    review, pending: null, selectedSource: source, currentEtag: etag(), items,
    busy: false, onClose: () => {}, onConfirm: () => {},
  }));
  assert.match(deletionReview, new RegExp(source.sha256));
  assert.match(deletionReview, /1 sibling source\(s\) and 1 sibling context item\(s\)/);
  const result = await passportModule.confirmPassportSourceForgetAndReadBack(review, fetcher);
  assert.deepEqual(result.workspace.snapshot.items, [siblingItem]);
  assert.deepEqual(result.workspace.sources, [sibling]);
  assert.equal(await session.refreshSources(), true);
  rendered = panelHTML(session, { onOpenPassportData: () => {} });
  assert.match(rendered, /Current source index no longer includes this cited source/);
  assert.match(rendered, new RegExp(sibling.source_ref));
  assert.equal(requests.filter(({ method, url }) => method === "POST" && url.includes("/passport/context/gmail/")).length, 1);
  assert.equal(requests.filter(({ method, url }) => method === "POST" && url.endsWith("/forget")).length, 1);
  assert.equal(requests.filter(({ method, url }) => method === "DELETE" && url === "/api/v1/gmail/account").length, 1);
  assert.equal(requests.some(({ url }) => /googleapis|\/send|\/messages\//i.test(url)), false);
  assert.equal(await session.checkOwnerSession(), true);
  assert.doesNotMatch(panelHTML(session), /Passport citation verified in this browser session/,
    "a new owner-session review clears the session-only handoff instead of claiming durable receipt recovery");
});

test("Gmail review rejects a handle repeated from an earlier page before capture", async () => {
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  const requests = [];
  const thread = (handle) => ({
    thread_handle: handle, subject: "[SYNTHETIC] Reviewed message", from: "Sender <sender@example.test>",
    date: "2026-11-03T11:00:00Z", snippet: "Synthetic bounded metadata",
  });
  const page = (handle, total, next) => ({
    threads: [thread(handle)], next_page_handle: next, selection,
    listed_total: total, selection_limit: selection.max_threads, attachment_policy: "excluded",
  });
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    requests.push(url);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
    if (url === "/api/v1/gmail/threads" && init.method === "POST") {
      assert.deepEqual(JSON.parse(init.body), selection);
      return jsonResponse(page("synthetic-first", 1, "synthetic-page-two"));
    }
    if (url === "/api/v1/gmail/pages/synthetic-page-two") return jsonResponse(page("synthetic-second", 2, "synthetic-page-three"));
    if (url === "/api/v1/gmail/pages/synthetic-page-three") return jsonResponse(page("synthetic-first", 3));
    throw new Error(`Unexpected synthetic review request: ${init.method ?? "GET"} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.listThreads(selection), true);
  assert.equal(await session.nextPage(), true);
  assert.equal(session.getSnapshot().page.threads[0].thread_handle, "synthetic-second");
  assert.equal(await session.nextPage(), false, "a handle from page one cannot reappear on page three");
  assert.equal(session.getSnapshot().page, null);
  assert.match(session.getSnapshot().error, /reviewed selection/);
  assert.doesNotMatch(panelHTML(session), /Capture and inspect exact source/);
  assert.equal(requests.filter((url) => url.endsWith("/capture")).length, 0);
  assert.equal(await session.listThreads(selection), true, "a new exact selection starts a fresh bounded review");
  assert.equal(await session.nextPage(), true, "the previous review's handles do not poison a new review");
});

test("owner status prevents Gmail requests until verified; expired API sessions hide data and 503 stays unavailable", async () => {
  const unauthorizedRequests = [];
  const unauthorized = new panelModule.GmailSourceReviewSession(async (input, init = {}) => {
    const url = String(input);
    unauthorizedRequests.push(url);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: false });
    throw new Error(`An unverified owner must not call Gmail: ${init.method ?? "GET"} ${url}`);
  });
  assert.equal(await unauthorized.checkOwnerSession(), false);
  assert.equal(unauthorized.getSnapshot().access, "owner_required");
  assert.deepEqual(unauthorizedRequests, ["/api/v1/owner-session/status"]);
  const unauthorizedHTML = renderToStaticMarkup(React.createElement(panelModule.default, { session: unauthorized }));
  assert.match(unauthorizedHTML, /Verify the BHG owner session/);
  assert.match(unauthorizedHTML, /Owner verification required/);
  assert.doesNotMatch(unauthorizedHTML, /Read saved source/);

  const staleStatus = new panelModule.GmailSourceReviewSession(async (input) => {
    if (String(input) === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2000-01-01T00:00:00Z" });
    throw new Error("An expired owner status must not reach Gmail APIs.");
  });
  assert.equal(await staleStatus.checkOwnerSession(), false);
  assert.equal(staleStatus.getSnapshot().ownerSession, "required");
  assert.equal(staleStatus.getSnapshot().access, "owner_required");

  const expired = new panelModule.GmailSourceReviewSession(async (input) => String(input) === "/api/v1/owner-session/status"
    ? jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" })
    : jsonResponse({ error: "owner session expired" }, 401));
  assert.equal(await expired.checkOwnerSession(), false);
  assert.equal(expired.getSnapshot().ownerSession, "required");
  assert.equal(expired.getSnapshot().account, null);

  const unavailable = new panelModule.GmailSourceReviewSession(async (input) => String(input) === "/api/v1/owner-session/status"
    ? jsonResponse({ verified: true })
    : jsonResponse({ error: "protected Gmail stores are not configured" }, 503));
  assert.equal(await unavailable.checkOwnerSession(), false);
  assert.equal(unavailable.getSnapshot().access, "unavailable");
  const unavailableHTML = renderToStaticMarkup(React.createElement(panelModule.default, { session: unavailable }));
  assert.match(unavailableHTML, /Protected Gmail is unavailable/);
  assert.match(unavailableHTML, /no plaintext fallback/);
});

test("normal account refresh never enables selected-message reads from incomplete read-only account metadata", async () => {
  for (const malformed of [account({ email: "" }), account({ connected_at: "" })]) {
    const requests = [];
    const session = new panelModule.GmailSourceReviewSession(async (input, init = {}) => {
      const url = String(input);
      requests.push([init.method ?? "GET", url]);
      if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
      if (url === "/api/v1/gmail/account") return jsonResponse({ connected: true, account: malformed });
      if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
      throw new Error(`Incomplete account metadata must not reach a mailbox API: ${url}`);
    }, undefined, flowStorage());
    assert.equal(await session.checkOwnerSession(), true);
    assert.equal(session.getSnapshot().access, "consent_required");
    assert.doesNotMatch(panelHTML(session), /Review selected messages|Disconnect Gmail/);
    assert.equal(requests.some(([, url]) => /\/threads|\/capture|\/sync/.test(url)), false);
  }
});

test("cancel readback with incomplete account binding cannot claim a connected read-only account", async () => {
  const flowID = "synthetic-flow-cancel-incomplete-account";
  const storage = flowStorage();
  const requests = [];
  const session = new panelModule.GmailSourceReviewSession(async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push([method, url]);
    if (url === "/api/v1/gmail/connect" && method === "POST") return jsonResponse({ flow_id: flowID, scope: panelModule.GMAIL_READONLY_SCOPE, expires_at: new Date(Date.now() + 180_000).toISOString() }, 202);
    if (url === `/api/v1/gmail/connect/${flowID}/cancel` && method === "POST") return new Response(null, { status: 204 });
    if (url === "/api/v1/gmail/account") return jsonResponse({ connected: true, account: account({ connected_at: "" }) });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
    throw new Error(`Unexpected synthetic cancel readback request: ${method} ${url}`);
  }, undefined, storage);
  assert.equal(await session.startConnect(), true);
  assert.equal(await session.cancelConsent(), true);
  assert.equal(session.getSnapshot().access, "consent_required");
  assert.doesNotMatch(panelHTML(session), /Review selected messages|Disconnect Gmail|owner-bound read-only account state was read back/);
  assert.equal(requests.filter(([method]) => method === "POST").length, 2, "only the original start and deliberate cancellation were sent");
});

test("Google consent uses only the flow API and cancellation defeats a late success response", async () => {
  const waitResponse = deferred();
  const requests = [];
  const fetcher = (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, body: init.body });
    if (url.endsWith("/connect") && method === "POST") {
      return Promise.resolve(jsonResponse({ flow_id: "synthetic-flow-id", scope: "https://www.googleapis.com/auth/gmail.readonly", expires_at: new Date(Date.now() + 3 * 60 * 1000).toISOString() }, 202));
    }
    if (url.endsWith("/connect/synthetic-flow-id") && method === "GET") return waitResponse.promise;
    if (url.endsWith("/connect/synthetic-flow-id/cancel") && method === "POST") return Promise.resolve(new Response(null, { status: 204 }));
    if (url === "/api/v1/gmail/account" && method === "GET") return Promise.resolve(jsonResponse({ connected: false }));
    throw new Error(`Unexpected synthetic UI test request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.startConnect(), true);
  const waiting = session.waitForConsent();
  assert.equal(session.getSnapshot().waitingForConsent, true);
  assert.equal(await session.cancelConsent(), true);
  waitResponse.resolve(jsonResponse({ connected: true, account: account() }));
  assert.equal(await waiting, false);
  assert.equal(session.getSnapshot().access, "disconnected");
  assert.equal(session.getSnapshot().account, null, "late completion cannot restore a canceled flow");
  assert.deepEqual(requests.map(({ method, url }) => [method, url]), [
    ["POST", "/api/v1/gmail/connect"],
    ["GET", "/api/v1/gmail/connect/synthetic-flow-id"],
    ["POST", "/api/v1/gmail/connect/synthetic-flow-id/cancel"],
    ["GET", "/api/v1/gmail/account"],
  ]);
  assert.ok(requests.every(({ body }) => !body || !/client_secret|access_token|refresh_token|auth_url|cookie|session_id/i.test(body)));
});

test("Google consent treats an active broker launch as resumable and does not cancel it", async () => {
  const priorResponse = googleOAuthBrokerResponse;
  googleOAuthBrokerResponse = { handoff_pending: true };
  try {
    const storage = flowStorage();
    const flowID = "synthetic-flow-active-broker-launch";
    const requests = [];
    const session = new panelModule.GmailSourceReviewSession(async (input, init = {}) => {
      const url = String(input);
      requests.push([init.method ?? "GET", url]);
      if (url === "/api/v1/gmail/connect" && init.method === "POST") {
        return jsonResponse({ flow_id: flowID, scope: panelModule.GMAIL_READONLY_SCOPE, expires_at: new Date(Date.now() + 180_000).toISOString() }, 202);
      }
      throw new Error(`Unexpected synthetic active-handoff request: ${url}`);
    }, undefined, storage);

    assert.equal(await session.startConnect(), true);
    assert.equal(session.getSnapshot().waitingForConsent, true);
    assert.equal(session.getSnapshot().flowId, flowID);
    assert.deepEqual(JSON.parse(storage.readPending()), {
      flow_id: flowID,
      scope: panelModule.GMAIL_READONLY_SCOPE,
      expires_at: session.getSnapshot().flowExpiresAt,
    });
    assert.equal(requests.some(([, url]) => url.endsWith("/cancel")), false, "an in-progress browser launch is not cancelled by a duplicate request");
  } finally {
    googleOAuthBrokerResponse = priorResponse;
  }
});

test("lost consent-start response reopens the same read-only flow after panel remount", async () => {
  const storage = flowStorage();
  const flowID = "synthetic_flow_lost_start_000001";
  const expiresAt = new Date(Date.now() + 180_000).toISOString();
  const requests = [];
  let browserOpens = 0;
  let flowStarted = false;
  let connected = false;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push([method, url]);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account") return jsonResponse({ connected, account: connected ? account() : undefined });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
    if (url === "/api/v1/gmail/connect" && method === "POST") {
      if (!flowStarted) {
        flowStarted = true;
        browserOpens++;
        throw new TypeError("synthetic response lost after browser launch");
      }
      return jsonResponse({ flow_id: flowID, scope: panelModule.GMAIL_READONLY_SCOPE, expires_at: expiresAt }, 202);
    }
    if (url === `/api/v1/gmail/connect/${flowID}` && method === "GET") {
      connected = true;
      return jsonResponse({ connected: true, account: account() });
    }
    throw new Error(`Unexpected synthetic OAuth recovery request: ${method} ${url}`);
  };
  const first = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
  assert.equal(await first.checkOwnerSession(), true);
  assert.equal(await first.startConnect(), false);
  assert.match(first.getSnapshot().error, /start outcome is UNKNOWN/);
  assert.equal(first.getSnapshot().connectRetryReview, true);
  assert.equal(storage.readPending(), null, "a lost start response retains no unverified flow identifier");
  assert.match(panelHTML(first), /Recover or start read-only consent flow/);
  assert.match(panelHTML(first), /Recheck Google account read-only/);
  assert.equal(await first.refresh(), true, "the owner may check the account with GET before retrying an uncertain start");
  assert.equal(requests.filter(([method, url]) => method === "POST" && url === "/api/v1/gmail/connect").length, 1);
  assert.equal(first.getSnapshot().connectRetryReview, true, "a disconnected readback cannot prove the original flow ended");
  first.dispose();

  const reopened = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
  assert.equal(await reopened.checkOwnerSession(), true);
  assert.equal(await reopened.startConnect(), true, "the same owner-session service returns its launched flow");
  assert.equal(reopened.getSnapshot().flowId, flowID);
  assert.deepEqual(JSON.parse(storage.readPending()), { flow_id: flowID, scope: panelModule.GMAIL_READONLY_SCOPE, expires_at: expiresAt });
  assert.equal(await reopened.waitForConsent(), true);
  assert.equal(reopened.getSnapshot().access, "connected");
  assert.equal(reopened.getSnapshot().connectRetryReview, false);
  assert.equal(storage.readPending(), null);
  assert.equal(browserOpens, 1, "the fake host opened only the original browser flow");
  assert.equal(requests.filter(([method, url]) => method === "POST" && url === "/api/v1/gmail/connect").length, 2);
  assert.equal(requests.filter(([method, url]) => method === "GET" && url === `/api/v1/gmail/connect/${flowID}`).length, 1);
  assert.equal(requests.some(([, url]) => /\/threads|\/capture|\/messages/.test(url)), false, "OAuth recovery never reads or writes mail");
});

test("another owner-session flow stays in progress rather than being reported ended", async () => {
  const requests = [];
  const session = new panelModule.GmailSourceReviewSession(async (input, init = {}) => {
    const url = String(input);
    requests.push([init.method ?? "GET", url]);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account") return jsonResponse({ connected: false });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
    if (url === "/api/v1/gmail/connect") return jsonResponse({ error: "an owner-bound Google consent flow is still starting or belongs to another session; no new flow was opened", error_code: "google_consent_flow_in_progress" }, 409);
    throw new Error(`Unexpected synthetic in-progress request: ${url}`);
  }, undefined, flowStorage());
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.startConnect(), false);
  assert.equal(session.getSnapshot().access, "review_required");
  assert.equal(session.getSnapshot().connectRetryReview, true);
  assert.equal(session.getSnapshot().flowId, "", "the other session's flow ID is not exposed");
  assert.match(panelHTML(session), /no new flow was opened/);
  assert.doesNotMatch(panelHTML(session), /flow ended without a connection/);
  assert.deepEqual(requests.filter(([method]) => method === "POST"), [["POST", "/api/v1/gmail/connect"]]);
});

test("consent callback requires a fresh exact read-only account binding before showing connected", async () => {
  for (const [name, callback, current] of [
    ["changed account", account(), account({ email: "other@example.test" })],
    ["changed connection", account(), account({ connected_at: "2026-11-04T12:00:00Z" })],
    ["broader scope", account({ scope: "https://mail.google.com/" }), account({ scope: "https://mail.google.com/" })],
  ]) {
    const flowID = `synthetic-flow-binding-${name.replaceAll(" ", "-")}`;
    const storage = flowStorage();
    const requests = [];
    const fetcher = async (input, init = {}) => {
      const url = String(input);
      const method = init.method ?? "GET";
      requests.push({ url, method });
      if (url === "/api/v1/gmail/connect" && method === "POST") return jsonResponse({ flow_id: flowID, scope: panelModule.GMAIL_READONLY_SCOPE, expires_at: new Date(Date.now() + 180_000).toISOString() }, 202);
      if (url === `/api/v1/gmail/connect/${flowID}` && method === "GET") return jsonResponse({ connected: true, account: callback });
      if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: true, account: current });
      throw new Error(`Unexpected synthetic account-binding request: ${method} ${url}`);
    };
    const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
    assert.equal(await session.startConnect(), true, name);
    assert.equal(await session.waitForConsent(), false, name);
    assert.equal(session.getSnapshot().access, "consent_required", name);
    assert.equal(session.getSnapshot().account, null, name);
    assert.equal(session.getSnapshot().sourceDetail, null, name);
    assert.equal(storage.readPending(), null, "a consumed callback is not replayed after a binding mismatch");
    assert.equal(requests.some(({ url }) => url.includes("/threads") || url.includes("/capture")), false, name);
  }
});

test("disconnect closes rendered passage review before its receipt and scoped source removal clears only that review", async () => {
  const removed = summary({ source_ref: "source-synthetic-removed", sha256: "a".repeat(64) });
  const sibling = summary({ source_ref: "source-synthetic-sibling", sha256: "c".repeat(64) });
  const disconnectResponse = deferred();
  const removalReadback = deferred();
  const requests = [];
  const passportNavigations = [];
  const onOpenPassportData = (...args) => { passportNavigations.push(args); };
  let sourceRemoved = false;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/account" && method === "DELETE") return disconnectResponse.promise;
    if (url === "/api/v1/gmail/sources?limit=20") return sourceRemoved ? removalReadback.promise : jsonResponse({ sources: [removed, sibling], limit: 20 });
    if (url === `/api/v1/gmail/sources/${removed.source_ref}`) return jsonResponse(sourceDetail(removed, "[SYNTHETIC] Removed source passage."));
    if (url === `/api/v1/gmail/sources/${sibling.source_ref}`) return jsonResponse(sourceDetail(sibling, "[SYNTHETIC] Sibling source passage."));
    throw new Error(`Unexpected synthetic source lifecycle request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.readSource(removed.source_ref), true);
  assert.match(panelHTML(session), /Removed source passage/);
  assert.doesNotMatch(panelHTML(session), /source review is no longer current for Passport save/);

  const disconnecting = session.disconnect();
  assert.equal(session.getSnapshot().sourceDetail, null, "old passage review is closed before the disconnect response");
  assert.doesNotMatch(panelHTML(session), /Removed source passage|Save reviewed passage to Passport/);
  assert.match(panelHTML(session, { onOpenPassportData }), /<button[^>]*disabled=""[^>]*>Open Passport source deletion review<\/button>/,
    "the mounted handoff is locked while the disconnect outcome is pending");
  disconnectResponse.resolve(jsonResponse({ disconnected: true, retained_source_count: 2, retained_source_count_capped: false, imported_sources_remain: true }));
  assert.equal(await disconnecting, true);
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  assert.equal(await session.listThreads(selection), false, "disconnect cannot replay the prior selected-message read");
  assert.equal(await session.nextPage(), false);
  assert.equal(await session.sync(selection), false, "disconnect also closes history reads");
  assert.match(session.getSnapshot().error, /current exact Gmail read-only account/);
  assert.equal(await session.readSource(removed.source_ref), true, "retained protected copy remains explicitly readable after disconnect");
  assert.match(panelHTML(session), /Removed source passage/);
  assert.match(panelHTML(session), /Exact protected source readback is current for manual Passport review/,
    "a freshly read retained copy must keep its owner-written passage review available without Google access");
  assert.match(panelHTML(session, { onOpenPassportData }), /Open Passport source deletion review/,
    "the mounted Gmail panel offers a separate Passport deletion review after exact retained-source readback");
  const handoff = panelModule.GmailPassportDeletionHandoff({
    onOpenPassportData, sourceCount: session.getSnapshot().sources.length, ownerVerified: true, busy: false,
  });
  assert.equal(handoff.props.disabled, false);
  const beforeNavigation = requests.length;
  handoff.props.onClick();
  assert.deepEqual(passportNavigations, [[]], "navigation carries no stale source reference, passage, or deletion authority");
  assert.equal(requests.length, beforeNavigation, "opening Passport review sends no Gmail or deletion request");

  sourceRemoved = true; // Synthetic scoped deletion has already committed in the protected source store.
  const refreshing = session.refreshSources();
  assert.equal(session.getSnapshot().sourceDetail, null, "the old passage closes before deletion readback");
  assert.doesNotMatch(panelHTML(session), /Removed source passage|Save reviewed passage to Passport/,
    "new saves and old source text are unavailable while deletion readback is pending");
  removalReadback.resolve(jsonResponse({ sources: [sibling], limit: 20 }));
  assert.equal(await refreshing, false, "a removed reviewed source fails closed on fresh index readback");
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.deepEqual(session.getSnapshot().sources.map((source) => source.source_ref), [sibling.source_ref]);
  assert.doesNotMatch(panelHTML(session), /Removed source passage|Save reviewed passage to Passport/);
  assert.equal(await session.readSource(sibling.source_ref), true, "the sibling source remains available after scoped removal");
  assert.match(panelHTML(session), /Sibling source passage/);
  assert.match(panelHTML(session, { onOpenPassportData }), /Open Passport source deletion review/,
    "the preserved sibling still has its own separate deletion-review entry");
  assert.equal(requests.some(({ url, method }) => method === "POST" || url.includes("/messages/") || url.includes("/send")), false);
});

test("a pending disconnect cannot be superseded by stale selected-message or protected-source reads", async () => {
  const cited = summary({ source_ref: "source-synthetic-cited", sha256: "a".repeat(64) });
  const sibling = summary({ source_ref: "source-synthetic-sibling", sha256: "c".repeat(64) });
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-08T12:00:00Z"))).selection;
  const deleteResponse = deferred();
  let announceDelete;
  const deleteStarted = new Promise((resolve) => { announceDelete = resolve; });
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ method, url });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-08T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/account" && method === "DELETE") { announceDelete(); return deleteResponse.promise; }
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [cited, sibling], limit: 20 });
    if (url === `/api/v1/gmail/sources/${sibling.source_ref}`) return jsonResponse(sourceDetail(sibling));
    if (url === "/api/v1/gmail/threads" && method === "POST") return jsonResponse({
      threads: [], selection, listed_total: 0, selection_limit: selection.max_threads, attachment_policy: "excluded",
    });
    throw new Error(`Unexpected synthetic disconnect-race request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, flowStorage());
  assert.equal(await session.checkOwnerSession(), true);
  const disconnecting = session.disconnect();
  await deleteStarted;
  assert.match(panelHTML(session, { onOpenPassportData: () => {} }), /<button[^>]*disabled=""[^>]*>Open Passport source deletion review<\/button>/);
  const before = requests.length;
  assert.equal(await session.listThreads(selection), false);
  assert.equal(await session.nextPage(), false);
  assert.equal(await session.captureThread("synthetic-prior-handle"), false);
  assert.equal(await session.sync(selection), false);
  assert.equal(await session.readSource(cited.source_ref), false);
  assert.equal(requests.length, before, "no stale mailbox or protected-source read can interrupt disconnect");
  assert.equal(session.getSnapshot().busyAction, "disconnect");
  deleteResponse.resolve(jsonResponse({ disconnected: true, retained_source_count: 2, retained_source_count_capped: false, imported_sources_remain: true }));
  assert.equal(await disconnecting, true, "the original disconnect remains the current operation");
  assert.equal(session.getSnapshot().access, "disconnected");
  assert.deepEqual(session.getSnapshot().sources.map((source) => source.source_ref), [cited.source_ref, sibling.source_ref]);
  assert.equal(await session.readSource(sibling.source_ref), true, "the unrelated protected copy stays available after disconnect");
  assert.equal(requests.filter(({ method, url }) => method === "DELETE" && url === "/api/v1/gmail/account").length, 1);
  assert.equal(requests.some(({ url }) => /googleapis|\/send|\/messages\//i.test(url)), false);
});

test("Gmail-to-Passport handoff needs a verified owner and a fresh retained-source index", () => {
  const openPassport = () => {};
  assert.equal(panelModule.GmailPassportDeletionHandoff({ onOpenPassportData: openPassport, sourceCount: 0, ownerVerified: true, busy: false }), null);
  assert.equal(panelModule.GmailPassportDeletionHandoff({ sourceCount: 1, ownerVerified: true, busy: false }), null);
  const denied = renderToStaticMarkup(React.createElement(panelModule.GmailPassportDeletionHandoff, {
    onOpenPassportData: openPassport, sourceCount: 1, ownerVerified: false, busy: false,
  }));
  assert.match(denied, /<button[^>]*disabled=""[^>]*>Open Passport source deletion review<\/button>/);
});

test("lost Gmail disconnect response reconciles the exact account and sibling sources with GET only", async () => {
  const selected = summary({ source_ref: "source-synthetic-selected", sha256: "a".repeat(64) });
  const sibling = summary({ source_ref: "source-synthetic-sibling", sha256: "c".repeat(64) });
  const requests = [];
  let connected = true;
  let currentSources = [selected, sibling];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse(connected ? { connected: true, account: account() } : { connected: false });
    if (url === "/api/v1/gmail/account" && method === "DELETE") {
      connected = false;
      throw new TypeError("Synthetic disconnect response lost after protected-state commit");
    }
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: currentSources, limit: 20 });
    if (url === `/api/v1/gmail/sources/${selected.source_ref}`) return jsonResponse(sourceDetail(selected, "[SYNTHETIC] Exact selected passage."));
    if (url === `/api/v1/gmail/sources/${sibling.source_ref}`) return jsonResponse(sourceDetail(sibling, "[SYNTHETIC] Independent sibling passage."));
    throw new Error(`Unexpected synthetic disconnect recovery request: ${method} ${url}`);
  };
  const storage = flowStorage();
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.readSource(selected.source_ref), true);
  assert.match(panelHTML(session), /Exact selected passage/);
  assert.equal(await session.disconnect(), false, "a lost DELETE response does not establish a disconnect receipt");
  assert.equal(session.getSnapshot().sourceDetail, null, "selected passage is closed while the outcome is unknown");
  assert.match(panelHTML(session), /Recheck exact disconnect without another deletion/);
  assert.match(panelHTML(session), /owner@example\.test/);
  assert.match(panelHTML(session), /source-synthetic-selected/);
  assert.doesNotMatch(panelHTML(session), /Exact selected passage|Save reviewed passage to Passport/);
  assert.equal(await session.disconnect(), false, "the original DELETE cannot be repeated from this session");
  assert.equal(requests.filter(({ url, method }) => url === "/api/v1/gmail/account" && method === "DELETE").length, 1);

  currentSources = [selected, { ...sibling, sha256: "d".repeat(64) }];
  assert.equal(await session.reconcileDisconnect(), false, "a changed sibling digest cannot verify scoped retention");
  assert.match(session.getSnapshot().error, /selected or sibling source digest was not confirmed/);
  assert.deepEqual(session.getSnapshot().sources, [], "uncertain protected source metadata stays hidden");
  currentSources = [selected, sibling];

  const beforeRecovery = requests.length;
  assert.equal(await session.reconcileDisconnect(), true, "fresh read-only account and source checks establish current absence and retained copies");
  assert.deepEqual(requests.slice(beforeRecovery).map(({ url, method }) => [url, method]), [
    ["/api/v1/gmail/account", "GET"],
    ["/api/v1/gmail/sources?limit=20", "GET"],
  ]);
  assert.equal(session.getSnapshot().access, "disconnected");
  assert.deepEqual(session.getSnapshot().sources.map(({ source_ref, sha256 }) => [source_ref, sha256]), [
    [selected.source_ref, selected.sha256], [sibling.source_ref, sibling.sha256],
  ]);
  assert.match(session.getSnapshot().notice, /no second disconnect request/i);
  assert.equal(await session.readSource(sibling.source_ref), true, "unrelated sibling remains available from the protected store");
  assert.match(panelHTML(session), /Independent sibling passage/);
  assert.equal(requests.filter(({ url, method }) => url === "/api/v1/gmail/account" && method === "DELETE").length, 1);
  assert.equal(requests.some(({ url }) => url.includes("/forget") || url.includes("/messages/") || url.includes("/send")), false,
    "recovery cannot forget a BHG source or mutate Gmail");
});

test("lost disconnect survives panel remount with fingerprint-only GET recovery and no second DELETE", async () => {
  const selected = summary({ source_ref: "source-synthetic-remount-selected", sha256: "a".repeat(64) });
  const sibling = summary({ source_ref: "source-synthetic-remount-sibling", sha256: "c".repeat(64) });
  const storage = flowStorage();
  const deleteStarted = deferred();
  const deleteResponse = deferred();
  const requests = [];
  let connected = true;
  let currentSources = [selected, sibling];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse(connected ? { connected: true, account: account() } : { connected: false });
    if (url === "/api/v1/gmail/account" && method === "DELETE") {
      connected = false; // The synthetic service commits, but the first panel never sees its response.
      deleteStarted.resolve();
      return deleteResponse.promise;
    }
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: currentSources, limit: 20 });
    if (url === `/api/v1/gmail/sources/${selected.source_ref}`) return jsonResponse(sourceDetail(selected, "[SYNTHETIC] Selected passage stays out of recovery storage."));
    throw new Error(`Unexpected synthetic remount request: ${method} ${url}`);
  };
  const first = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
  assert.equal(await first.checkOwnerSession(), true);
  assert.equal(await first.readSource(selected.source_ref), true);
  const originalDisconnect = first.disconnect();
  await deleteStarted.promise;
  const marker = storage.readDisconnect();
  assert.ok(marker, "the pending marker is saved before DELETE can return");
  assert.doesNotMatch(marker, /owner@example|source-synthetic|Selected passage|body_text|message_ref/,
    "browser recovery state contains only bounded fingerprints, no email or source text/reference");
  assert.equal(JSON.parse(marker).visible_source_count, 2);
  first.dispose();

  currentSources = [selected, { ...sibling, sha256: "d".repeat(64) }];
  const reopened = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
  assert.ok(reopened.getSnapshot().pendingDisconnect, "a new panel restores the write lock before owner verification");
  assert.equal(await reopened.disconnect(), false);
  assert.equal(await reopened.checkOwnerSession(), false, "changed sibling digest blocks automatic read-only recovery");
  assert.match(reopened.getSnapshot().error, /selected or sibling source digest was not confirmed/);
  assert.deepEqual(reopened.getSnapshot().sources, []);
  assert.match(panelHTML(reopened), /Original account fingerprint/);
  assert.doesNotMatch(panelHTML(reopened), /Selected passage/);

  currentSources = [selected, sibling];
  const beforeRecovery = requests.length;
  assert.equal(await reopened.reconcileDisconnect(), true);
  assert.deepEqual(requests.slice(beforeRecovery).map(({ url, method }) => [url, method]), [
    ["/api/v1/gmail/account", "GET"], ["/api/v1/gmail/sources?limit=20", "GET"],
  ]);
  assert.equal(reopened.getSnapshot().access, "disconnected");
  assert.deepEqual(reopened.getSnapshot().sources.map((source) => source.source_ref), [selected.source_ref, sibling.source_ref]);
  assert.equal(storage.readDisconnect(), null, "exact fresh readback clears the pending marker");
  assert.match(reopened.getSnapshot().notice, /no second disconnect request was sent/i);
  deleteResponse.resolve(jsonResponse({ disconnected: true, retained_source_count: 2, retained_source_count_capped: false, imported_sources_remain: true }));
  assert.equal(await originalDisconnect, false, "the disposed panel cannot publish a late response");
  assert.equal(requests.filter(({ url, method }) => url === "/api/v1/gmail/account" && method === "DELETE").length, 1);
  assert.equal(requests.some(({ method, url }) => method === "POST" || url.includes("/messages/") || url.includes("/send")), false);
});

test("invalid pending disconnect browser marker locks another deletion before account or source reads", async () => {
  const storage = flowStorage();
  storage.setItem("bhg.gmail.pending-disconnect.v1", JSON.stringify({ version: 1, account_sha256: "bad" }));
  const requests = [];
  const fetcher = async (input, init = {}) => {
    requests.push({ url: String(input), method: init.method ?? "GET" });
    if (String(input) === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    throw new Error("Invalid marker must not trigger a Gmail account request");
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
  assert.equal(await session.checkOwnerSession(), false);
  assert.equal(await session.disconnect(), false);
  assert.match(panelHTML(session), /saved recovery marker is invalid/i);
  assert.deepEqual(requests, [{ url: "/api/v1/owner-session/status", method: "GET" }]);
});

test("disconnect refuses DELETE when its remount recovery marker cannot be retained", async () => {
  const values = flowStorage();
  const storage = {
    ...values,
    setItem: (key, value) => {
      if (key === "bhg.gmail.pending-disconnect.v1") throw new Error("Synthetic session storage unavailable");
      values.setItem(key, value);
    },
  };
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
    throw new Error(`No disconnect write should be sent: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.disconnect(), false);
  assert.equal(session.getSnapshot().pendingDisconnect, null);
  assert.match(session.getSnapshot().error, /recovery marker could not be retained.*No disconnect DELETE was sent/i);
  assert.equal(requests.filter(({ method }) => method === "DELETE").length, 0);
});

test("lost disconnect stays locked when read-only recovery sees a different account binding", async () => {
  const requests = [];
  let changed = false;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: true, account: changed ? account({ connected_at: "2026-11-04T12:00:00Z" }) : account() });
    if (url === "/api/v1/gmail/account" && method === "DELETE") {
      changed = true;
      throw new TypeError("Synthetic response lost while account binding changed");
    }
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [summary()], limit: 20 });
    throw new Error(`Unexpected synthetic account recovery request: ${method} ${url}`);
  };
  const storage = flowStorage();
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.disconnect(), false);
  assert.equal(await session.reconcileDisconnect(), false, "a replacement account cannot confirm the original deletion outcome");
  assert.match(session.getSnapshot().error, /different account binding/);
  assert.equal(session.getSnapshot().access, "review_required");
  assert.equal(await session.disconnect(), false);
  assert.equal(requests.filter(({ url, method }) => url === "/api/v1/gmail/account" && method === "DELETE").length, 1);
  assert.equal(requests.filter(({ url, method }) => url === "/api/v1/gmail/sources?limit=20" && method === "GET").length, 1,
    "a changed account is denied before any source readback or new write");
});

test("cancel readback reports a connection that committed before cancellation", async () => {
  const flowID = "synthetic-flow-commit-won";
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url.endsWith("/connect") && method === "POST") {
      return jsonResponse({ flow_id: flowID, scope: "https://www.googleapis.com/auth/gmail.readonly", expires_at: new Date(Date.now() + 3 * 60 * 1000).toISOString() }, 202);
    }
    if (url.endsWith(`/connect/${flowID}/cancel`) && method === "POST") return new Response(null, { status: 204 });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources: [], limit: 20 });
    throw new Error(`Unexpected synthetic UI test request: ${method} ${url}`);
  };
  const storage = flowStorage();
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
  assert.equal(await session.startConnect(), true);
  assert.equal(await session.cancelConsent(), true);
  assert.equal(session.getSnapshot().access, "connected");
  assert.deepEqual(session.getSnapshot().account, account());
  assert.equal(session.getSnapshot().flowId, "");
  assert.match(session.getSnapshot().notice, /completed before cancellation took effect/);
  assert.equal(storage.readPending(), null, "the exact flow metadata clears only after account readback");
  assert.deepEqual(requests.map(({ method, url }) => [method, url]), [
    ["POST", "/api/v1/gmail/connect"],
    ["POST", `/api/v1/gmail/connect/${flowID}/cancel`],
    ["GET", "/api/v1/gmail/account"],
    ["GET", "/api/v1/gmail/sources?limit=20"],
  ]);
});

test("ended consent flow cancellation reconciles the current account with GET only", async () => {
  for (const [name, current, expectedAccess] of [
    ["callback won", account(), "connected"],
    ["no account", null, "disconnected"],
    ["unexpected scope", account({ scope: "https://mail.google.com/" }), "consent_required"],
  ]) {
    const flowID = `synthetic-flow-ended-${name.replaceAll(" ", "-")}`;
    const storage = flowStorage();
    const requests = [];
    let flowEnded = false;
    const fetcher = async (input, init = {}) => {
      const url = String(input);
      const method = init.method ?? "GET";
      requests.push({ url, method });
      if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
      if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: flowEnded && current !== null, account: flowEnded ? current ?? undefined : undefined });
      if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
      if (url === "/api/v1/gmail/connect" && method === "POST") return jsonResponse({ flow_id: flowID, scope: panelModule.GMAIL_READONLY_SCOPE, expires_at: new Date(Date.now() + 180_000).toISOString() }, 202);
      if (url === `/api/v1/gmail/connect/${flowID}/cancel` && method === "POST") {
        flowEnded = true;
        return jsonResponse({ error: "consent flow already ended", error_code: "google_consent_flow_ended" }, 409);
      }
      throw new Error(`Unexpected synthetic ended-flow request: ${method} ${url}`);
    };
    const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
    assert.equal(await session.checkOwnerSession(), true, name);
    assert.equal(await session.startConnect(), true, name);
    assert.equal(await session.cancelConsent(), true, name);
    assert.equal(session.getSnapshot().access, expectedAccess, name);
    assert.equal(session.getSnapshot().flowId, "", name);
    assert.equal(storage.readPending(), null, "an ended one-time flow is not retained for a second cancellation");
    assert.equal(requests.filter(({ url, method }) => url === `/api/v1/gmail/connect/${flowID}/cancel` && method === "POST").length, 1, name);
    assert.equal(requests.filter(({ url, method }) => url === "/api/v1/gmail/account" && method === "GET").length, 2, "only the initial check and fresh account reconciliation are used");
    assert.equal(requests.some(({ url }) => url.includes("/threads") || url.includes("/capture") || url.includes("/messages/")), false, name);
    const html = panelHTML(session);
    if (expectedAccess === "consent_required") {
      assert.match(html, /Scope: not confirmed as Gmail read-only/);
      assert.doesNotMatch(html, /Scope: <code>gmail.readonly<\/code>/);
      assert.doesNotMatch(html, /Review selected messages/);
    }
    if (expectedAccess === "connected") assert.match(html, /Scope: <code>gmail.readonly<\/code>/);
  }
});

test("ended consent flow with failed account readback stays locked without a second cancellation", async () => {
  const flowID = "synthetic-flow-ended-readback-failed";
  const storage = flowStorage();
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/gmail/connect" && method === "POST") return jsonResponse({ flow_id: flowID, scope: panelModule.GMAIL_READONLY_SCOPE, expires_at: new Date(Date.now() + 180_000).toISOString() }, 202);
    if (url === `/api/v1/gmail/connect/${flowID}/cancel` && method === "POST") return jsonResponse({ error: "consent flow already ended", error_code: "google_consent_flow_ended" }, 409);
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ error: "protected account readback unavailable" }, 503);
    throw new Error(`Unexpected synthetic ended-flow readback request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
  assert.equal(await session.startConnect(), true);
  assert.equal(await session.cancelConsent(), false);
  assert.equal(session.getSnapshot().access, "unavailable");
  assert.equal(session.getSnapshot().account, null);
  assert.equal(session.getSnapshot().flowId, "");
  assert.equal(storage.readPending(), null, "a server-ended flow cannot be replayed after readback failure");
  assert.match(panelHTML(session), /consent flow ended, but protected readback was incomplete/i);
  assert.equal(requests.filter(({ url, method }) => url === `/api/v1/gmail/connect/${flowID}/cancel` && method === "POST").length, 1);
  assert.equal(requests.some(({ url }) => url.includes("/threads") || url.includes("/capture")), false);
});

test("owner-session loss during cancel readback retains the exact pending flow", async () => {
  const flowID = "synthetic-flow-readback-uncertain";
  const storage = flowStorage();
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    if (url.endsWith("/connect") && method === "POST") {
      return jsonResponse({ flow_id: flowID, scope: "https://www.googleapis.com/auth/gmail.readonly", expires_at: new Date(Date.now() + 3 * 60 * 1000).toISOString() }, 202);
    }
    if (url.endsWith(`/connect/${flowID}/cancel`) && method === "POST") return new Response(null, { status: 204 });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ error: "owner session expired" }, 401);
    throw new Error(`Unexpected synthetic UI test request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage);
  assert.equal(await session.startConnect(), true);
  assert.equal(await session.cancelConsent(), false, "unknown service outcome cannot be presented as cancellation");
  assert.equal(session.getSnapshot().access, "owner_required");
  assert.equal(session.getSnapshot().flowId, flowID);
  assert.equal(JSON.parse(storage.readPending()).flow_id, flowID);
  assert.doesNotMatch(session.getSnapshot().notice, /was cancelled/);
});

test("pending Google consent resumes after panel re-entry using only bounded opaque flow metadata", async () => {
  const nowValue = Date.parse("2026-11-05T12:00:00Z");
  const now = () => nowValue;
  const storage = flowStorage();
  const flowID = "synthetic_flow_resume_000000000001";
  const expiresAt = new Date(nowValue + 3 * 60 * 1000).toISOString();
  const requests = [];
  let connected = false;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected, account: connected ? account() : undefined });
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources: [], limit: 20 });
    if (url === "/api/v1/gmail/connect" && method === "POST") return jsonResponse({ flow_id: flowID, scope: "https://www.googleapis.com/auth/gmail.readonly", expires_at: expiresAt }, 202);
    if (url === `/api/v1/gmail/connect/${flowID}` && method === "GET") {
      connected = true;
      return jsonResponse({ connected: true, account: account() });
    }
    throw new Error(`Unexpected synthetic resume request: ${method} ${url}`);
  };

  const firstSession = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage, now);
  assert.equal(await firstSession.checkOwnerSession(), true);
  assert.equal(await firstSession.startConnect(), true);
  const saved = JSON.parse(storage.readPending());
  assert.deepEqual(Object.keys(saved).sort(), ["expires_at", "flow_id", "scope"]);
  assert.deepEqual(saved, { flow_id: flowID, scope: "https://www.googleapis.com/auth/gmail.readonly", expires_at: expiresAt });
  assert.doesNotMatch(storage.readPending(), /state|verifier|auth_url|client_secret|access_token|refresh_token|cookie|session_id/i);
  firstSession.dispose();

  const resumedSession = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage, now);
  assert.equal(resumedSession.getSnapshot().flowId, flowID, "re-entry recovers the opaque in-progress flow ID");
  assert.equal(resumedSession.getSnapshot().flowExpiresAt, expiresAt);
  assert.equal(await resumedSession.checkOwnerSession(), true, "the normal owner-session check still gates Gmail access");
  assert.equal(resumedSession.getSnapshot().flowId, flowID, "refresh preserves the existing owner-bound flow");
  assert.equal(await resumedSession.waitForConsent(), true);
  assert.equal(resumedSession.getSnapshot().access, "connected");
  assert.equal(resumedSession.getSnapshot().flowId, "");
  assert.equal(storage.readPending(), null, "confirmed consent clears the locally retained flow metadata");
  assert.equal(requests.filter(({ url, method }) => url === "/api/v1/gmail/connect" && method === "POST").length, 1, "re-entry never starts a duplicate OAuth flow");
  assert.equal(requests.filter(({ url, method }) => url === `/api/v1/gmail/connect/${flowID}` && method === "GET").length, 1, "resume reads the exact existing flow");
});

test("a connected account readback cannot open mailbox selection while an exact consent flow remains pending", async () => {
  const nowValue = Date.parse("2026-11-05T12:00:00Z");
  const flowID = "synthetic_flow_pending_connected_01";
  const storage = flowStorage({
    flow_id: flowID,
    scope: panelModule.GMAIL_READONLY_SCOPE,
    expires_at: new Date(nowValue + 180_000).toISOString(),
  });
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push([method, url]);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
    if (url === `/api/v1/gmail/connect/${flowID}`) return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/threads") return jsonResponse({
      threads: [], selection, listed_total: 0, selection_limit: selection.max_threads, attachment_policy: "excluded",
    });
    throw new Error(`Unexpected synthetic pending-flow request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage, () => nowValue);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(session.getSnapshot().access, "connected", "the account readback is shown as current metadata");
  assert.equal(session.getSnapshot().flowId, flowID, "the opaque flow still needs its own readback");
  assert.match(panelHTML(session), /selected-message access remains locked until this exact consent flow resolves/i);
  assert.match(panelHTML(session), /Disconnect Gmail/, "the owner can still deliberately disconnect the currently read-back account");
  assert.doesNotMatch(panelHTML(session), /Review matching threads|Sync this selection/, "a connected account alone cannot open mailbox controls");
  assert.equal(await session.listThreads(selection), false);
  assert.equal(await session.sync(selection), false);
  assert.equal(requests.some(([method, url]) => method === "POST" && /\/gmail\/(threads|sync)/.test(url)), false, "no mailbox request precedes exact flow recovery");

  assert.equal(await session.waitForConsent(), true);
  assert.equal(session.getSnapshot().flowId, "");
  assert.equal(storage.readPending(), null);
  assert.match(panelHTML(session), /Review matching threads|Sync this selection/);
  assert.equal(await session.listThreads(selection), true, "the exact callback and fresh matching account readback enable the bounded selection");
  assert.deepEqual(requests.filter(([, url]) => url === `/api/v1/gmail/connect/${flowID}`), [["GET", `/api/v1/gmail/connect/${flowID}`]]);
  assert.equal(requests.some(([method, url]) => method === "POST" && url === "/api/v1/gmail/connect"), false, "re-entry never starts another consent flow");
});

test("expired or service-ended consent flows are discarded and require a fresh owner-approved start", async () => {
  const nowValue = Date.parse("2026-11-05T12:00:00Z");
  const now = () => nowValue;
  const expiredStorage = flowStorage({
    flow_id: "synthetic_flow_expired_0000000001",
    scope: "https://www.googleapis.com/auth/gmail.readonly",
    expires_at: new Date(nowValue - 1).toISOString(),
  });
  const expiredRequests = [];
  const expiredSession = new panelModule.GmailSourceReviewSession(async (input) => {
    expiredRequests.push(String(input));
    if (String(input) === "/api/v1/gmail/account") return jsonResponse({ connected: false });
    if (String(input) === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
    throw new Error("An expired local flow must not be sent to the service or start another connect.");
  }, undefined, expiredStorage, now);
  assert.equal(expiredSession.getSnapshot().flowId, "");
  assert.equal(expiredStorage.readPending(), null);
  assert.equal(await expiredSession.waitForConsent(), false);
  assert.equal(expiredSession.getSnapshot().access, "disconnected");
  assert.deepEqual(expiredRequests, ["/api/v1/gmail/account", "/api/v1/gmail/sources?limit=20"], "expiry requires protected account readback before another consent start");

  const liveStorage = flowStorage({
    flow_id: "synthetic_flow_service_ended_000001",
    scope: "https://www.googleapis.com/auth/gmail.readonly",
    expires_at: new Date(nowValue + 3 * 60 * 1000).toISOString(),
  });
  const endedSession = new panelModule.GmailSourceReviewSession(async (input) => {
    if (String(input) === "/api/v1/gmail/account") return jsonResponse({ connected: false });
    assert.equal(String(input), "/api/v1/gmail/connect/synthetic_flow_service_ended_000001");
    return jsonResponse({ error: "consent flow expired", error_code: "google_consent_flow_ended" }, 409);
  }, undefined, liveStorage, now);
  assert.equal(await endedSession.waitForConsent(), false);
  assert.equal(endedSession.getSnapshot().flowId, "");
  assert.equal(liveStorage.readPending(), null, "the service remains authoritative if a locally unexpired flow has ended");
  assert.equal(endedSession.getSnapshot().access, "consent_required");
});

test("lost completed consent response recovers only the current exact read-only account without a second OAuth start", async () => {
  const nowValue = Date.parse("2026-11-05T12:00:00Z");
  const flowID = "synthetic_flow_lost_wait_response_01";
  const storage = flowStorage({
    flow_id: flowID,
    scope: panelModule.GMAIL_READONLY_SCOPE,
    expires_at: new Date(nowValue + 180_000).toISOString(),
  });
  const requests = [];
  let waitCount = 0;
  let currentAccountConnected = false;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push([method, url]);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === `/api/v1/gmail/connect/${flowID}`) {
      waitCount++;
      if (waitCount === 1) {
        currentAccountConnected = true;
        throw new Error("synthetic HTTP response lost after the OAuth callback committed");
      }
      return jsonResponse({ error: "consent flow already ended", error_code: "google_consent_flow_ended" }, 409);
    }
    if (url === "/api/v1/gmail/account") return jsonResponse({ connected: currentAccountConnected, account: currentAccountConnected ? account() : undefined });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
    throw new Error(`Unexpected synthetic consent recovery request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage, () => nowValue);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.waitForConsent(), false, "the first callback response was lost after the fake provider committed");
  assert.equal(session.getSnapshot().flowId, flowID);
  assert.match(panelHTML(session), /Recheck consent read-only/);
  assert.doesNotMatch(panelHTML(session), /Cancel consent/);
  assert.equal(await session.waitForConsent(), true);
  assert.equal(session.getSnapshot().access, "connected");
  assert.equal(session.getSnapshot().account?.scope, panelModule.GMAIL_READONLY_SCOPE);
  assert.equal(session.getSnapshot().flowId, "");
  assert.equal(storage.readPending(), null);
  assert.match(session.getSnapshot().notice, /current.*read-only account/i);
  assert.doesNotMatch(session.getSnapshot().notice, /callback matched|flow completed/i, "account readback cannot prove which flow connected it");
  const html = panelHTML(session);
  assert.match(html, /Scope:.*gmail\.readonly/);
  assert.match(html, /completed consent response could not be replayed/);
  assert.doesNotMatch(html, /Connect Google account|Cancel consent|Waiting for the one-time Google consent flow/);
  assert.deepEqual(requests, [
    ["GET", "/api/v1/owner-session/status"],
    ["GET", "/api/v1/gmail/account"],
    ["GET", "/api/v1/gmail/sources?limit=20"],
    ["GET", `/api/v1/gmail/connect/${flowID}`],
    ["GET", `/api/v1/gmail/connect/${flowID}`],
    ["GET", "/api/v1/gmail/account"],
    ["GET", "/api/v1/gmail/sources?limit=20"],
  ]);
});

test("unknown consent outcome stays locked through account-read failure, flow expiry, and remount until exact readback", async () => {
  let nowValue = Date.parse("2026-11-05T12:00:00Z");
  const flowID = "synthetic_flow_unknown_wait_00001";
  const storage = flowStorage({
    flow_id: flowID,
    scope: panelModule.GMAIL_READONLY_SCOPE,
    expires_at: new Date(nowValue + 180_000).toISOString(),
  });
  const requests = [];
  let accountState = "disconnected";
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push([method, url]);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === `/api/v1/gmail/connect/${flowID}`) return jsonResponse({ error: "consent flow already ended", error_code: "google_consent_flow_ended" }, 409);
    if (url === "/api/v1/gmail/account") return accountState === "connected"
      ? jsonResponse({ connected: true, account: account() })
      : accountState === "disconnected" ? jsonResponse({ connected: false })
      : jsonResponse({ error: "protected account readback unavailable", error_code: "gmail_unavailable" }, 503);
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
    throw new Error(`Unexpected synthetic consent recovery request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage, () => nowValue);
  assert.equal(await session.checkOwnerSession(), true);
  accountState = "error";
  assert.equal(await session.waitForConsent(), false);
  assert.equal(session.getSnapshot().flowId, flowID);
  assert.equal(session.getSnapshot().account, null);
  assert.match(session.getSnapshot().error, /outcome.*unknown/i);
  assert.equal(storage.readUnknown(), "1", "session storage retains only an opaque unknown-outcome marker");
  assert.ok(storage.readPending(), "only opaque flow metadata remains for a GET-only recheck");
  const uncertainHTML = panelHTML(session);
  assert.match(uncertainHTML, /consent outcome is UNKNOWN/i);
  assert.match(uncertainHTML, /Recheck consent read-only/);
  assert.doesNotMatch(uncertainHTML, /Cancel consent/);
  assert.doesNotMatch(uncertainHTML, /Connect Google account|Reconnect with Google read consent/, "unknown outcome cannot start another POST");
  assert.equal(await session.cancelConsent(), false, "unknown outcome also refuses a programmatic cancel POST");
  session.dispose();

  nowValue += 5 * 60 * 1000;
  const reopened = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage, () => nowValue);
  assert.equal(reopened.getSnapshot().flowId, "", "the original flow may expire locally before recovery");
  assert.equal(reopened.getSnapshot().consentReadbackUnknown, true);
  assert.equal(await reopened.startConnect(), false, "an expired flow with unknown account outcome cannot open another browser");
  assert.equal(await reopened.checkOwnerSession(), false, "protected account readback is still unavailable");
  assert.match(panelHTML(reopened), /Recheck consent read-only/);
  assert.doesNotMatch(panelHTML(reopened), /Cancel consent|Connect Google account/);
  accountState = "connected";
  assert.equal(await reopened.waitForConsent(), true);
  assert.equal(reopened.getSnapshot().access, "connected");
  assert.equal(storage.readPending(), null);
  assert.equal(storage.readUnknown(), null);
  assert.equal(requests.filter(([, url]) => url === `/api/v1/gmail/connect/${flowID}`).length, 1, "remount recovery goes directly to current account GET");
  assert.equal(requests.some(([method]) => method !== "GET"), false, "remount never sends another consent or mailbox write request");
});

test("ended consent cannot unlock mailbox review from a broadened or incomplete account readback", async () => {
  const nowValue = Date.parse("2026-11-05T12:00:00Z");
  for (const current of [account({ scope: "https://mail.google.com/" }), account({ connected_at: "" })]) {
    const flowID = "synthetic_flow_misbound_wait_00001";
    const storage = flowStorage({ flow_id: flowID, scope: panelModule.GMAIL_READONLY_SCOPE, expires_at: new Date(nowValue + 180_000).toISOString() });
    const requests = [];
    const session = new panelModule.GmailSourceReviewSession(async (input, init = {}) => {
      const url = String(input);
      requests.push([init.method ?? "GET", url]);
      if (url === `/api/v1/gmail/connect/${flowID}`) return jsonResponse({ error: "consent flow already ended", error_code: "google_consent_flow_ended" }, 409);
      if (url === "/api/v1/gmail/account") return jsonResponse({ connected: true, account: current });
      throw new Error(`Unexpected synthetic misbound account request: ${url}`);
    }, undefined, storage, () => nowValue);
    assert.equal(await session.waitForConsent(), false);
    assert.equal(session.getSnapshot().access, "consent_required");
    assert.equal(session.getSnapshot().page, null);
    assert.equal(storage.readPending(), null);
    assert.equal(requests.some(([, url]) => /\/threads|\/capture|\/sources/.test(url)), false);
  }
});

test("an expired BHG owner session preserves the flow for owner reauthentication and exact GET resume", async () => {
  const nowValue = Date.parse("2026-11-05T12:00:00Z");
  const now = () => nowValue;
  const flowID = "synthetic_flow_owner_reauth_00001";
  const storage = flowStorage({
    flow_id: flowID,
    scope: "https://www.googleapis.com/auth/gmail.readonly",
    expires_at: new Date(nowValue + 3 * 60 * 1000).toISOString(),
  });
  const requests = [];
  let ownerSessionExpired = false;
  let connected = false;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected, account: connected ? account() : undefined });
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources: [], limit: 20 });
    if (url === `/api/v1/gmail/connect/${flowID}` && method === "GET") {
      if (ownerSessionExpired) return jsonResponse({ error: "verify the BHG owner session", error_code: "owner_session_required" }, 401);
      connected = true;
      return jsonResponse({ connected: true, account: account() });
    }
    throw new Error(`Unexpected synthetic owner-resume request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage, now);
  assert.equal(await session.checkOwnerSession(), true);
  ownerSessionExpired = true;
  assert.equal(await session.waitForConsent(), false);
  assert.equal(session.getSnapshot().ownerSession, "required");
  assert.equal(session.getSnapshot().flowId, flowID, "an owner-session 401 does not discard a still-live consent flow");
  assert.ok(storage.readPending(), "the opaque flow metadata remains available for verified re-entry");
  const lockedHTML = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(lockedHTML, /Verify the BHG owner session/);
  assert.doesNotMatch(lockedHTML, /Resume consent check|Cancel consent/, "the service flow controls stay hidden until owner verification returns");

  ownerSessionExpired = false;
  assert.equal(await session.checkOwnerSession(), true, "the owner can reauthenticate through the existing gate");
  assert.equal(session.getSnapshot().flowId, flowID);
  const resumedHTML = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(resumedHTML, /Resume consent check/, "reauthentication makes the recovered flow actionable again");
  assert.equal(await session.waitForConsent(), true);
  assert.equal(storage.readPending(), null, "successful consent readback clears the flow");
  assert.equal(requests.filter(({ url, method }) => url === "/api/v1/gmail/connect" && method === "POST").length, 0, "reauthentication does not start a duplicate OAuth flow");
  assert.equal(requests.filter(({ url, method }) => url === `/api/v1/gmail/connect/${flowID}` && method === "GET").length, 2, "the same exact flow is checked before and after owner reauthentication");
});

test("confirmed Gmail disconnect clears a saved consent flow while retaining no mailbox data in the flow record", async () => {
  const nowValue = Date.parse("2026-11-05T12:00:00Z");
  const flowID = "synthetic_flow_disconnect_00000001";
  const storage = flowStorage({
    flow_id: flowID,
    scope: "https://www.googleapis.com/auth/gmail.readonly",
    expires_at: new Date(nowValue + 3 * 60 * 1000).toISOString(),
  });
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/account" && method === "DELETE") return jsonResponse({ disconnected: true, retained_source_count: 0, retained_source_count_capped: false, imported_sources_remain: false });
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources: [], limit: 20 });
    throw new Error(`Unexpected synthetic disconnect request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, storage, () => nowValue);
  assert.equal(session.getSnapshot().flowId, flowID);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.disconnect(), true);
  assert.equal(session.getSnapshot().flowId, "");
  assert.equal(storage.readPending(), null);
  assert.ok(requests.some(({ url, method }) => url === "/api/v1/gmail/account" && method === "DELETE"), "the service confirms disconnect before local flow metadata is cleared");
  assert.equal(requests.some(({ url }) => url.includes(`/connect/${flowID}`)), false, "disconnect does not replay or poll a consent flow");
});

test("no mailbox read or capture occurs before explicit selection and source capture action", async () => {
  const requests = [];
  const fetchedSource = {
    source: summary(),
    thread: {
      source_ref: "source-synthetic-001",
      sha256: "b".repeat(64),
      retrieved_at: "2026-11-03T12:00:00Z",
      duplicate: false,
      messages: [{
        message_ref: "gm-msg-synthetic-001",
        from: "Synthetic Sender <sender@example.test>",
        subject: "[SYNTHETIC] Agreement update",
        date: "2026-11-03T11:00:00Z",
        body_text: "<script>alert('untrusted')</script> [SYNTHETIC] Read-only source text.",
      }],
    },
  };
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, body: init.body });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url.endsWith("/account") && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url.endsWith("/sources/source-synthetic-001") && method === "GET") return jsonResponse(fetchedSource);
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources: requests.some((request) => request.url.endsWith("/capture")) ? [summary()] : [], limit: 20 });
    if (url.endsWith("/threads") && method === "POST") return jsonResponse({
      threads: [{ thread_handle: "opaque-synthetic-handle", subject: "[SYNTHETIC] Agreement update", from: "Synthetic Sender <sender@example.test>", date: "2026-11-03T11:00:00Z", snippet: "[SYNTHETIC] Bounded preview" }],
      selection: JSON.parse(init.body), listed_total: 1, selection_limit: 20, attachment_policy: "excluded",
    });
    if (url.endsWith("/opaque-synthetic-handle/capture") && method === "POST") return jsonResponse(fetchedSource.thread, 201);
    throw new Error(`Unexpected synthetic UI test request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  assert.deepEqual(requests.map(({ method, url }) => [method, url]), [
    ["GET", "/api/v1/owner-session/status"],
    ["GET", "/api/v1/gmail/account"],
    ["GET", "/api/v1/gmail/sources?limit=20"],
  ], "mount refresh shows account and source metadata only");
  assert.equal(await session.listThreads(panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection), true);
  assert.equal(requests.filter(({ url }) => url.endsWith("/capture")).length, 0, "listing never auto-captures");
  assert.equal(await session.captureThread("opaque-synthetic-handle"), true);
  const captureRequest = requests.find(({ url }) => url.endsWith("/opaque-synthetic-handle/capture"));
  assert.equal(captureRequest.method, "POST", "capture requires its explicit owner action");
  assert.equal(requests.some(({ url }) => url.includes("/attachments/")), false, "the UI never requests attachment data");
  assert.equal(session.getSnapshot().sources.length, 1);
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(html, /PROTECTED SOURCE READBACK/);
  assert.match(html, /Save reviewed passage to Passport/);
  assert.match(html, /gm-msg-synthetic-001/);
  assert.match(html, /verifies a fresh Passport readback/);
  assert.match(html, /Read-only source text/);
  assert.match(html, /&lt;script&gt;alert\(&#x27;untrusted&#x27;\)&lt;\/script&gt;/);
  assert.doesNotMatch(html, /<script>alert\('untrusted'\)<\/script>/, "imported text must render inertly, never as executable markup");
  assert.match(html, /not accepted memory/);
  assert.match(html, /Google grants Gmail read-only access across the mailbox/);
  assert.ok(html.includes("\u2026"), "short source digests render the actual Unicode ellipsis glyph");
  assert.ok(!html.includes("\u00e2\u20ac\u00a6"), "source digests do not render mojibaked ellipsis text");
});

test("capture readback rejects a changed source digest before exposing a passage", async () => {
  const requests = [];
  const captured = sourceDetail(summary({ sha256: "a".repeat(64) }));
  const changed = sourceDetail(summary({ sha256: "b".repeat(64) }), "[SYNTHETIC] Changed passage must remain hidden.");
  const handle = "opaque-synthetic-capture-digest-handle";
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push([method, url]);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [changed.source], limit: 20 });
    if (url === "/api/v1/gmail/threads" && method === "POST") return jsonResponse({
      threads: [{ thread_handle: handle, subject: "[SYNTHETIC] selected", from: "Sender <sender@example.test>", date: "2026-11-03T11:00:00Z", snippet: "[SYNTHETIC] bounded" }],
      selection: JSON.parse(init.body), listed_total: 1, selection_limit: 20, attachment_policy: "excluded",
    });
    if (url === `/api/v1/gmail/threads/${handle}/capture` && method === "POST") return jsonResponse(captured.thread, 201);
    if (url === `/api/v1/gmail/sources/${captured.source.source_ref}` && method === "GET") return jsonResponse(changed);
    throw new Error(`Unexpected synthetic request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  assert.equal(await session.listThreads(selection), true);
  assert.equal(await session.captureThread(handle), false);
  assert.equal(session.getSnapshot().captureReceipt, null);
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.match(session.getSnapshot().error, /exact captured source digest/);
  assert.equal(requests.filter(([method, url]) => method === "POST" && url.endsWith("/capture")).length, 1);
  assert.equal(requests.some(([, url]) => url.startsWith("/api/v1/passport/") || url.startsWith("/api/v1/models")), false);
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.doesNotMatch(html, /Changed passage must remain hidden/);
  assert.doesNotMatch(html, /Save reviewed passage to Passport/);
});

test("a captured source absent from the fresh protected index cannot become a ready passage", async () => {
  const captured = sourceDetail(summary({ source_ref: "source-synthetic-unindexed" }), "[SYNTHETIC] Unindexed passage must stay hidden.");
  const handle = "opaque-synthetic-unindexed-capture";
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push([method, url]);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
    if (url === "/api/v1/gmail/threads" && method === "POST") return jsonResponse({
      threads: [{ thread_handle: handle, subject: "[SYNTHETIC] selected", from: "Sender <sender@example.test>", date: "2026-11-03T11:00:00Z", snippet: "[SYNTHETIC] bounded" }],
      selection: JSON.parse(init.body), listed_total: 1, selection_limit: 20, attachment_policy: "excluded",
    });
    if (url === `/api/v1/gmail/threads/${handle}/capture` && method === "POST") return jsonResponse(captured.thread, 201);
    if (url === `/api/v1/gmail/sources/${captured.source.source_ref}`) return jsonResponse(captured);
    throw new Error(`Unexpected synthetic unindexed capture request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  assert.equal(await session.listThreads(selection), true);
  assert.equal(await session.captureThread(handle), false, "the capture receipt is not a verified source review");
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.equal(session.getSnapshot().captureReceipt, null);
  assert.match(session.getSnapshot().error, /captured source.*protected index/i);
  assert.doesNotMatch(panelHTML(session), /Unindexed passage must stay hidden|Save reviewed passage to Passport/);
  assert.equal(requests.some(([, url]) => url === `/api/v1/gmail/sources/${captured.source.source_ref}`), false,
    "an unindexed source must not be read just to try to make capture look ready");
});

test("late capture index response after owner loss cannot trigger another source read", async () => {
  const captured = sourceDetail(summary({ source_ref: "source-synthetic-late-index" }), "[SYNTHETIC] Late passage must stay hidden.");
  const handle = "opaque-synthetic-late-index-capture";
  const indexStarted = deferred();
  const lateIndex = deferred();
  const requests = [];
  let ownerVerified = true;
  let indexReads = 0;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push([method, url]);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: ownerVerified, expires_at: ownerVerified ? "2099-11-03T12:00:00Z" : undefined });
    if (url === "/api/v1/gmail/account") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/sources?limit=20") {
      indexReads += 1;
      if (indexReads === 1) return jsonResponse({ sources: [], limit: 20 });
      indexStarted.resolve();
      return lateIndex.promise;
    }
    if (url === "/api/v1/gmail/threads" && method === "POST") return jsonResponse({
      threads: [{ thread_handle: handle, subject: "[SYNTHETIC] selected", from: "Sender <sender@example.test>", date: "2026-11-03T11:00:00Z", snippet: "[SYNTHETIC] bounded" }],
      selection: JSON.parse(init.body), listed_total: 1, selection_limit: 20, attachment_policy: "excluded",
    });
    if (url === `/api/v1/gmail/threads/${handle}/capture` && method === "POST") return jsonResponse(captured.thread, 201);
    if (url === `/api/v1/gmail/sources/${captured.source.source_ref}`) return jsonResponse(captured);
    throw new Error(`Unexpected synthetic late-index request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  assert.equal(await session.listThreads(selection), true);
  const capturing = session.captureThread(handle);
  await indexStarted.promise;
  ownerVerified = false;
  assert.equal(await session.checkOwnerSession(), false, "owner recheck closes the capture scope before the late index read");
  lateIndex.resolve(jsonResponse({ sources: [captured.source], limit: 20 }));
  assert.equal(await capturing, false);
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.equal(session.getSnapshot().captureReceipt, null);
  assert.equal(requests.some(([, url]) => url === `/api/v1/gmail/sources/${captured.source.source_ref}`), false,
    "no source-detail GET may begin after owner access is revoked");
  assert.doesNotMatch(panelHTML(session), /Late passage must stay hidden|Save reviewed passage to Passport/);
});

test("saved-source read rejects a digest that changed since the owner reviewed the source index", async () => {
  const indexed = summary({ sha256: "a".repeat(64) });
  const changed = sourceDetail(summary({ sha256: "b".repeat(64) }), "[SYNTHETIC] Changed saved-source passage.");
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push([method, url]);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [indexed], limit: 20 });
    if (url === `/api/v1/gmail/sources/${indexed.source_ref}` && method === "GET") return jsonResponse(changed);
    throw new Error(`Unexpected synthetic request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.readSource(indexed.source_ref), false);
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.match(session.getSnapshot().error, /reviewed source digest/);
  assert.equal(requests.filter(([, url]) => url.endsWith(`/sources/${indexed.source_ref}`)).length, 1);
  assert.ok(requests.every(([method]) => method === "GET"));
});

test("an ambiguous retained-source index closes the cited passage after disconnect before Passport save", async (t) => {
  const retained = summary({ source_ref: "source-synthetic-retained", sha256: "a".repeat(64) });
  for (const [name, invalidIndex] of [
    ["duplicate reference", { sources: [retained, { ...retained }], limit: 20 }],
    ["conflicting digest", { sources: [retained, { ...retained, sha256: "c".repeat(64) }], limit: 20 }],
    ["malformed digest", { sources: [{ ...retained, sha256: "not-a-digest" }], limit: 20 }],
    ["unexpected limit", { sources: [retained], limit: 1 }],
  ]) {
    await t.test(name, async () => {
      const requests = [];
      let indexChanged = false;
      const fetcher = async (input, init = {}) => {
        const url = String(input);
        const method = init.method ?? "GET";
        requests.push([method, url]);
        if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
        if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: false });
        if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse(indexChanged ? invalidIndex : { sources: [retained], limit: 20 });
        if (url === `/api/v1/gmail/sources/${retained.source_ref}`) return jsonResponse(sourceDetail(retained, "[SYNTHETIC] Cited retained passage."));
        throw new Error(`Unexpected synthetic retained-source request: ${method} ${url}`);
      };
      const session = new panelModule.GmailSourceReviewSession(fetcher);
      assert.equal(await session.checkOwnerSession(), true);
      assert.equal(session.getSnapshot().access, "disconnected");
      assert.equal(await session.readSource(retained.source_ref), true, "a retained copy can be reviewed after disconnect");
      assert.match(panelHTML(session), /Save reviewed passage to Passport/);
      indexChanged = true;
      assert.equal(await session.refreshSources(), false, "an ambiguous source index is not a current review boundary");
      assert.equal(session.getSnapshot().sourceDetail, null);
      assert.deepEqual(session.getSnapshot().sources, []);
      assert.match(session.getSnapshot().error, /source index.*invalid|source index.*ambiguous/i);
      assert.doesNotMatch(panelHTML(session), /Cited retained passage|Save reviewed passage to Passport/);
      const beforeRetry = requests.length;
      assert.equal(await session.readSource(retained.source_ref), false);
      assert.equal(requests.length, beforeRetry, "a stale source reference cannot trigger a new detail or Passport request");
      assert.ok(requests.every(([method]) => method === "GET"), "the retained-source review makes no Gmail or Passport write");
    });
  }
});

test("capture readback rejects changed message text even when the reported source digest matches", async () => {
  const captured = sourceDetail();
  const changed = sourceDetail(captured.source, "[SYNTHETIC] Different passage under an inconsistent digest.");
  const handle = "opaque-synthetic-message-drift-handle";
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [captured.source], limit: 20 });
    if (url === "/api/v1/gmail/threads" && method === "POST") return jsonResponse({
      threads: [{ thread_handle: handle, subject: "[SYNTHETIC] selected", from: "Sender <sender@example.test>", date: "2026-11-03T11:00:00Z", snippet: "[SYNTHETIC] bounded" }],
      selection: JSON.parse(init.body), listed_total: 1, selection_limit: 20, attachment_policy: "excluded",
    });
    if (url === `/api/v1/gmail/threads/${handle}/capture` && method === "POST") return jsonResponse(captured.thread, 201);
    if (url === `/api/v1/gmail/sources/${captured.source.source_ref}` && method === "GET") return jsonResponse(changed);
    throw new Error(`Unexpected synthetic request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  assert.equal(await session.listThreads(selection), true);
  assert.equal(await session.captureThread(handle), false);
  assert.equal(session.getSnapshot().captureReceipt, null);
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.match(session.getSnapshot().error, /exact captured source digest and message identity/);
  assert.doesNotMatch(renderToStaticMarkup(React.createElement(panelModule.default, { session })), /Different passage under an inconsistent digest/);
});

test("manual history sync and disconnect preserve source readback without Gmail message writes", async () => {
  const requests = [];
  let connected = true;
  let fullResync = false;
  let resyncReason;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, body: init.body });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url.endsWith("/account") && method === "GET") return jsonResponse({ connected, account: connected ? account() : undefined });
    if (url.startsWith("/api/v1/gmail/sources") && method === "GET") return jsonResponse({ sources: [summary()], limit: 20 });
    if (url.endsWith("/sync") && method === "POST") return jsonResponse({ captured: 1, duplicates: 2, more_available: false, full_resync: fullResync, resync_reason: resyncReason, synced_at: "2026-11-03T12:00:00Z" });
    if (url.endsWith("/account") && method === "DELETE") {
      connected = false;
      return jsonResponse({ disconnected: true, retained_source_count: 1, retained_source_count_capped: false, imported_sources_remain: true });
    }
    throw new Error(`Unexpected synthetic UI test request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  assert.equal(await session.sync(selection), true);
  assert.equal(JSON.parse(requests.find(({ url }) => url.endsWith("/sync")).body).max_threads, 20);
  assert.match(session.getSnapshot().notice, /Incremental sync finished/);
  fullResync = true;
  resyncReason = "selection_changed";
  assert.equal(await session.sync(selection), true);
  assert.match(session.getSnapshot().notice, /Bounded full resync finished because the reviewed date or label selection changed/);
  const syncHTML = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(syncHTML, /Last sync: bounded full resync because the reviewed date or label selection changed/);
  assert.match(syncHTML, /no further history reported by this bounded sync/);
  assert.doesNotMatch(syncHTML, /up to date/);
  assert.equal(await session.disconnect(), true);
  assert.equal(session.getSnapshot().access, "disconnected");
  assert.equal(session.getSnapshot().sources.length, 1, "captured source remains after disconnect");
  assert.equal(session.getSnapshot().disconnectReport.retained_source_count, 1);
  assert.match(session.getSnapshot().notice, /1 captured source remains in BHG/);
  assert.ok(requests.every(({ method, url }) => !url.includes("/send") && !url.includes("/messages/record-payment")), "the UI exposes no Gmail write or payment operation");
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(html, /Captured sources/);
  assert.match(html, /Read saved source/);
  assert.match(html, /BHG does not send, delete, or modify Gmail messages/);
});

test("confirmed Gmail disconnect survives a failed source refresh without replay or stale passage exposure", async () => {
  const retained = sourceDetail(summary(), "[SYNTHETIC] Prior reviewed passage");
  const requests = [];
  const passportNavigations = [];
  const onOpenPassportData = (...args) => { passportNavigations.push(args); };
  let connected = true;
  let failSourceRefresh = false;
  let sourceDeleted = false;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected, account: connected ? account() : undefined });
    if (url === "/api/v1/gmail/account" && method === "DELETE") {
      connected = false;
      failSourceRefresh = true;
      return jsonResponse({ disconnected: true, retained_source_count: 1, retained_source_count_capped: false, imported_sources_remain: true });
    }
    if (url === "/api/v1/gmail/sources?limit=20") {
      if (failSourceRefresh) throw new Error("Synthetic protected source read failed");
      return jsonResponse({ sources: sourceDeleted ? [] : [retained.source], limit: 20 });
    }
    if (url === `/api/v1/gmail/sources/${retained.source.source_ref}`) return jsonResponse(retained);
    throw new Error(`Unexpected synthetic disconnect request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.readSource(retained.source.source_ref), true);
  assert.equal(session.getSnapshot().sourceDetail.thread.messages[0].body_text, "[SYNTHETIC] Prior reviewed passage");

  assert.equal(await session.disconnect(), true, "the validated DELETE receipt is final even if the later local index GET fails");
  assert.equal(session.getSnapshot().access, "disconnected");
  assert.equal(session.getSnapshot().disconnectReport.retained_source_count, 1);
  assert.equal(session.getSnapshot().sources.length, 0, "the stale source index is cleared before its refresh");
  assert.equal(session.getSnapshot().sourceDetail, null, "the prior passage must be reopened from fresh protected readback");
  assert.match(session.getSnapshot().notice, /disconnect was confirmed.*source list could not be refreshed/i);
  const html = panelHTML(session, { onOpenPassportData });
  assert.match(html, /Disconnect readback: 1 protected source remains/);
  assert.doesNotMatch(html, /Prior reviewed passage/);
  assert.match(html, /Protected source list is not current/);
  assert.match(html, /Open Passport source deletion review/);
  assert.match(html, /disconnect receipt.*not a current source list/i);
  assert.doesNotMatch(html, /No captured Gmail sources are available/);
  const handoff = panelModule.GmailPassportDeletionHandoff({
    onOpenPassportData,
    sourceCount: panelModule.gmailPassportDeletionHandoffCount(session.getSnapshot()),
    ownerVerified: true,
    busy: false,
  });
  const beforeNavigation = requests.length;
  handoff.props.onClick();
  assert.deepEqual(passportNavigations, [[]], "navigation carries no stale source, citation, or deletion authority");
  assert.equal(requests.length, beforeNavigation, "Passport review navigation makes no Gmail or deletion call");
  assert.equal(requests.filter(({ url, method }) => url === "/api/v1/gmail/account" && method === "DELETE").length, 1);

  failSourceRefresh = false;
  assert.equal(await session.refreshSources(), true, "recovery reads only the protected index");
  assert.equal(session.getSnapshot().sources.length, 1);
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.match(session.getSnapshot().notice, /source list refreshed after confirmed Gmail disconnect/i);
  assert.equal(requests.filter(({ url, method }) => url === "/api/v1/gmail/account" && method === "DELETE").length, 1);
  assert.ok(requests.every(({ url, method }) => method === "GET" || url === "/api/v1/gmail/account"), "no Gmail write endpoint is called");
  sourceDeleted = true; // Synthetic scoped BHG deletion occurred through Passport, outside this Gmail panel.
  assert.equal(await session.refreshSources(), true);
  assert.equal(panelModule.gmailPassportDeletionHandoffCount(session.getSnapshot()), 0,
    "a fresh empty protected source index supersedes the historical disconnect receipt");
  assert.doesNotMatch(panelHTML(session, { onOpenPassportData }), /Open Passport source deletion review/);
  const beforeStaleRead = requests.length;
  assert.equal(await session.readSource(retained.source.source_ref), false, "a removed source cannot be read without a current index entry");
  assert.equal(requests.length, beforeStaleRead, "the stale source reference is denied before a protected GET");
  assert.equal(panelModule.gmailPassportDeletionHandoffCount(session.getSnapshot()), 0,
    "an unrelated stale-read error cannot revive the historical deletion handoff");
  assert.equal(requests.filter(({ url, method }) => url === "/api/v1/gmail/account" && method === "DELETE").length, 1);
});

test("owner loss after confirmed Gmail disconnect hides retained source readback", async () => {
  let connected = true;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected, account: connected ? account() : undefined });
    if (url === "/api/v1/gmail/account" && method === "DELETE") {
      connected = false;
      return jsonResponse({ disconnected: true, retained_source_count: 1, retained_source_count_capped: false, imported_sources_remain: true });
    }
    if (url === "/api/v1/gmail/sources?limit=20" && !connected) return jsonResponse({ error: "Owner session expired" }, 401);
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [summary()], limit: 20 });
    throw new Error(`Unexpected synthetic owner-bound request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.disconnect(), true);
  assert.equal(session.getSnapshot().ownerSession, "required");
  assert.equal(session.getSnapshot().access, "owner_required");
  assert.equal(session.getSnapshot().disconnectReport, null);
  assert.equal(session.getSnapshot().sources.length, 0);
  assert.match(session.getSnapshot().error, /disconnect was confirmed.*readback failed/i);
});

test("history sync refuses malformed receipts before reporting a current selection", async () => {
  const valid = { captured: 1, duplicates: 2, more_available: false, full_resync: false, synced_at: "2026-11-03T12:00:00Z" };
  const invalidReceipts = [
    ["negative count", { ...valid, captured: -1 }],
    ["fractional count", { ...valid, duplicates: 0.5 }],
    ["over-bound count", { ...valid, captured: 101 }],
    ["missing continuation flag", { ...valid, more_available: undefined }],
    ["missing resync reason", { ...valid, full_resync: true }],
    ["incremental sync with resync reason", { ...valid, resync_reason: "cursor_expired" }],
    ["unknown resync reason", { ...valid, full_resync: true, resync_reason: "unverified" }],
    ["invalid timestamp", { ...valid, synced_at: "yesterday" }],
  ];
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;

  for (const [name, receipt] of invalidReceipts) {
    const requests = [];
    const fetcher = async (input, init = {}) => {
      const url = String(input);
      const method = init.method ?? "GET";
      requests.push({ url, method });
      if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
      if (url.endsWith("/account") && method === "GET") return jsonResponse({ connected: true, account: account() });
      if (url.startsWith("/api/v1/gmail/sources") && method === "GET") return jsonResponse({ sources: [summary()], limit: 20 });
      if (url.endsWith("/sync") && method === "POST") return jsonResponse(receipt);
      throw new Error(`Unexpected synthetic sync request: ${method} ${url}`);
    };
    const session = new panelModule.GmailSourceReviewSession(fetcher);
    assert.equal(await session.checkOwnerSession(), true, name);
    const sourceReadsBeforeSync = requests.filter(({ url }) => url.startsWith("/api/v1/gmail/sources")).length;
    assert.equal(await session.sync(selection), false, name);
    const state = session.getSnapshot();
    assert.equal(state.syncReceipt, null, name);
    assert.equal(state.notice, "", name);
    assert.match(state.error, /history sync receipt.*invalid/i, name);
    assert.equal(requests.filter(({ url, method }) => url.endsWith("/sync") && method === "POST").length, 1, name);
    assert.equal(requests.filter(({ url }) => url.startsWith("/api/v1/gmail/sources")).length, sourceReadsBeforeSync, `${name}: invalid receipt cannot trigger success readback`);
    const html = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
    assert.doesNotMatch(html, /Last sync:|up to date|Incremental sync finished|Bounded full resync finished/, name);
  }
});

test("history sync waits for protected source readback before showing success", async () => {
  let sourceReads = 0;
  let syncPosts = 0;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url.endsWith("/account") && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url.startsWith("/api/v1/gmail/sources") && method === "GET") {
      sourceReads += 1;
      if (sourceReads === 2) return jsonResponse({ error: "synthetic protected source read failed" }, 502);
      return jsonResponse({ sources: [summary()], limit: 20 });
    }
    if (url.endsWith("/sync") && method === "POST") {
      syncPosts += 1;
      return jsonResponse({ captured: 1, duplicates: 0, more_available: false, full_resync: false, synced_at: "2026-11-03T12:00:00Z" });
    }
    throw new Error(`Unexpected synthetic sync-readback request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  assert.equal(await session.sync(selection), false);
  assert.equal(session.getSnapshot().syncReceipt, null, "a committed but unreadable sync cannot be labeled current");
  assert.equal(session.getSnapshot().notice, "");
  assert.match(session.getSnapshot().error, /synthetic protected source read failed/);
  assert.doesNotMatch(renderToStaticMarkup(React.createElement(panelModule.default, { session })), /Last sync:|up to date/);
  assert.equal(await session.refresh(), true, "a fresh read-only source index can recover visibility");
  assert.equal(syncPosts, 1, "refresh must not retry the possibly committed sync POST");
  assert.equal(sourceReads, 3);
});

test("Gmail disconnect labels the capped source count as a lower bound", async () => {
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/account" && method === "DELETE") return jsonResponse({ disconnected: true, retained_source_count: 100, retained_source_count_capped: true, imported_sources_remain: true });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
    throw new Error(`Unexpected synthetic capped-count request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.disconnect(), true);
  assert.match(session.getSnapshot().notice, /At least 100 captured sources remain in BHG/);
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(html, /At least 100 protected sources remain/);
  assert.doesNotMatch(html, /Disconnect readback: 100 protected sources remain/);
});

test("expired provider consent closes a stale passage review while retaining explicit local source readback", async () => {
  const requests = [];
  let permission = "connected";
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url.endsWith("/account") && method === "GET") return jsonResponse({ connected: true, account: account({ permission }) });
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources: [summary()], limit: 20 });
    if (url === `/api/v1/gmail/sources/${summary().source_ref}` && method === "GET") return jsonResponse(sourceDetail());
    if (url.endsWith("/threads") && method === "POST") {
      permission = "reconsent_required";
      return jsonResponse({
        error: "Google read consent is missing or expired; reconnect through Google consent",
        error_code: "google_read_consent_required",
      }, 409);
    }
    throw new Error(`Unexpected synthetic consent recovery request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.readSource(summary().source_ref), true);
  assert.match(panelHTML(session), /Save reviewed passage to Passport/);
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  assert.equal(await session.listThreads(selection), false);
  let state = session.getSnapshot();
  assert.equal(state.access, "consent_required");
  assert.equal(state.account.permission, "reconsent_required");
  assert.equal(state.sources.length, 1, "provider permission loss does not clear the locally retained source shelf");
  assert.equal(state.sourceDetail, null, "provider consent loss closes the old mounted passage review");
  assert.doesNotMatch(panelHTML(session), /Save reviewed passage to Passport/);
  const gmailReadsAfterLoss = requests.filter(({ url }) => url === "/api/v1/gmail/threads" || url === "/api/v1/gmail/sync" || url.startsWith("/api/v1/gmail/pages/")).length;
  assert.equal(await session.listThreads(selection), false, "a stale selection cannot replay mailbox listing after consent loss");
  assert.equal(await session.nextPage(), false, "a stale page control cannot read more mailbox data after consent loss");
  assert.equal(await session.sync(selection), false, "the same lost permission cannot start a history read");
  assert.equal(requests.filter(({ url }) => url === "/api/v1/gmail/threads" || url === "/api/v1/gmail/sync" || url.startsWith("/api/v1/gmail/pages/")).length,
    gmailReadsAfterLoss, "no stale action sends another Gmail read request");
  assert.match(session.getSnapshot().error, /current exact Gmail read-only account/);

  assert.equal(await session.refresh(), true, "account status refresh remains usable without an OAuth credential");
  state = session.getSnapshot();
  assert.equal(state.access, "consent_required");
  assert.equal(state.account.permission, "reconsent_required");
  assert.equal(state.sources.length, 1, "refresh reloads the retained protected source index");
  assert.equal(requests.filter(({ url, method }) => url.endsWith("/threads") && method === "POST").length, 1, "no retry or repeated Gmail read occurs during refresh");
  assert.equal(await session.readSource(summary().source_ref), true, "the verified owner can explicitly reopen the retained BHG copy");

  const html = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(html, /Google read consent needs review/);
  assert.match(html, /reconsent_required/);
  assert.match(html, /Reconnect with Google read consent/);
  assert.match(html, /Captured sources/);
  assert.match(html, /Read saved source/);
  assert.doesNotMatch(html, /Review selected messages/);
});

test("account recheck clears the old passage before consent readback and reopens it only by exact protected GET", async () => {
  const requests = [];
  const reread = deferred();
  let accountReads = 0;
  let detailReads = 0;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") {
      accountReads += 1;
      return jsonResponse({ connected: true, account: account({ permission: accountReads === 1 ? "connected" : "reconsent_required" }) });
    }
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources: [summary()], limit: 20 });
    if (url === `/api/v1/gmail/sources/${summary().source_ref}` && method === "GET") {
      detailReads += 1;
      return detailReads === 1 ? jsonResponse(sourceDetail()) : reread.promise;
    }
    throw new Error(`Unexpected synthetic account recheck: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, flowStorage());
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.readSource(summary().source_ref), true);
  assert.match(panelHTML(session), /Save reviewed passage to Passport/);

  const recheck = session.refresh();
  assert.equal(session.getSnapshot().sourceDetail, null, "starting a consent/account recheck hides the old passage synchronously");
  assert.doesNotMatch(panelHTML(session), /Save reviewed passage to Passport|Imported source text/);
  assert.equal(await recheck, true);
  assert.equal(session.getSnapshot().access, "consent_required");
  assert.equal(session.getSnapshot().sources.length, 1, "saved local source metadata remains after provider consent loss");
  assert.equal(detailReads, 1, "account recheck never reopens message text implicitly");
  assert.doesNotMatch(panelHTML(session), /Save reviewed passage to Passport|Review matching threads/);

  const reopened = session.readSource(summary().source_ref);
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.equal(detailReads, 1, "the read is pending before the exact GET returns");
  reread.resolve(jsonResponse(sourceDetail()));
  assert.equal(await reopened, true);
  assert.equal(detailReads, 2);
  assert.match(panelHTML(session), /Protected source readback is current/);
  assert.match(panelHTML(session), /Save reviewed passage to Passport/);
  assert.equal(requests.filter(({ method }) => method !== "GET").length, 0, "the consent-loss recovery is entirely read-only");

  const ownerRecheck = session.checkOwnerSession();
  assert.equal(session.getSnapshot().sourceDetail, null, "an owner-session recheck also closes the prior passage synchronously");
  assert.doesNotMatch(panelHTML(session), /Save reviewed passage to Passport|Imported source text/);
  assert.equal(await ownerRecheck, true);
  assert.equal(detailReads, 2, "owner verification never implicitly reopens protected message text");
});

test("switching saved sources hides the old passage before GET and ignores a late read after consent loss", async () => {
  const firstSource = summary();
  const secondSource = summary({ source_ref: "source-synthetic-002", sha256: "c".repeat(64) });
  const secondStarted = deferred();
  const lateSecond = deferred();
  const requests = [];
  let accountReads = 0;
  let secondReads = 0;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") {
      accountReads += 1;
      return jsonResponse({ connected: true, account: account({ permission: accountReads === 1 ? "connected" : "reconsent_required" }) });
    }
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources: [firstSource, secondSource], limit: 20 });
    if (url === `/api/v1/gmail/sources/${firstSource.source_ref}` && method === "GET") return jsonResponse(sourceDetail(firstSource, "[SYNTHETIC] Old source passage"));
    if (url === `/api/v1/gmail/sources/${secondSource.source_ref}` && method === "GET") {
      secondReads += 1;
      if (secondReads === 1) {
        secondStarted.resolve();
        return lateSecond.promise;
      }
      return jsonResponse(sourceDetail(secondSource, "[SYNTHETIC] Current second source passage"));
    }
    throw new Error(`Unexpected synthetic source switch: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, flowStorage());
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.readSource(firstSource.source_ref), true);
  assert.match(panelHTML(session), /Old source passage/);
  assert.match(panelHTML(session), /Save reviewed passage to Passport/);

  const switching = session.readSource(secondSource.source_ref);
  const immediateDetail = session.getSnapshot().sourceDetail;
  const immediateHTML = panelHTML(session);
  await secondStarted.promise;
  assert.equal(session.getSnapshot().sourceDetail, null, "no passage is shown while the second protected GET is pending");
  const losingConsent = session.refresh();
  lateSecond.resolve(jsonResponse(sourceDetail(secondSource, "[SYNTHETIC] Late result must not remount")));
  assert.equal(await switching, false, "the older source read loses the revision race");
  assert.equal(await losingConsent, true);
  assert.equal(session.getSnapshot().access, "consent_required");
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.doesNotMatch(panelHTML(session), /Old source passage|Late result must not remount|Save reviewed passage to Passport/);

  assert.equal(await session.readSource(secondSource.source_ref), true, "only a new exact local GET can reopen the retained source");
  assert.equal(secondReads, 2);
  assert.match(panelHTML(session), /Current second source passage/);
  assert.doesNotMatch(panelHTML(session), /Old source passage|Late result must not remount/);
  assert.equal(requests.filter(({ method }) => method !== "GET").length, 0, "source recovery sends no Gmail capture or provider write");
  assert.equal(immediateDetail, null, "the previous passage must clear in the initiating call stack");
  assert.doesNotMatch(immediateHTML, /Old source passage|Save reviewed passage to Passport/);
});

test("disconnect clears selected thread capture and old passage synchronously while retaining explicit local GET", async () => {
  const requests = [];
  const disconnectReply = deferred();
  const selectedHandle = "opaque-synthetic-disconnect-handle";
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/account" && method === "DELETE") return disconnectReply.promise;
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources: [summary()], limit: 20 });
    if (url === `/api/v1/gmail/sources/${summary().source_ref}` && method === "GET") return jsonResponse(sourceDetail());
    if (url === "/api/v1/gmail/threads" && method === "POST") return jsonResponse({
      threads: [{ thread_handle: selectedHandle, subject: "[SYNTHETIC] selected thread", from: "Synthetic Sender <sender@example.test>", date: "2026-11-03T12:00:00Z", snippet: "[SYNTHETIC] selected metadata" }],
      selection: JSON.parse(init.body), listed_total: 1, selection_limit: 20, attachment_policy: "excluded",
    });
    throw new Error(`Unexpected synthetic disconnect request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, flowStorage());
  assert.equal(await session.checkOwnerSession(), true);
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  assert.equal(await session.listThreads(selection), true);
  assert.equal(await session.readSource(summary().source_ref), true);
  assert.match(panelHTML(session), /Capture and inspect exact source/);
  assert.match(panelHTML(session), /Save reviewed passage to Passport/);

  const disconnecting = session.disconnect();
  assert.equal(session.getSnapshot().page, null);
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.doesNotMatch(panelHTML(session), /Capture and inspect exact source|Save reviewed passage to Passport|Imported source text/);
  disconnectReply.resolve(jsonResponse({ disconnected: true, retained_source_count: 1, retained_source_count_capped: false, imported_sources_remain: true }));
  assert.equal(await disconnecting, true);
  assert.equal(session.getSnapshot().access, "disconnected");
  assert.equal(session.getSnapshot().sources.length, 1);
  assert.doesNotMatch(panelHTML(session), /Capture and inspect exact source|Save reviewed passage to Passport/);
  assert.equal(requests.filter(({ method, url }) => method === "DELETE" && url === "/api/v1/gmail/account").length, 1);
  assert.equal(requests.filter(({ method, url }) => method === "GET" && url === `/api/v1/gmail/sources/${summary().source_ref}`).length, 1,
    "disconnect itself does not reread retained message content");
  assert.equal(await session.readSource(summary().source_ref), true, "owner explicitly reopens only the protected BHG copy");
  assert.equal(requests.filter(({ method, url }) => method === "GET" && url === `/api/v1/gmail/sources/${summary().source_ref}`).length, 2);
  assert.equal(requests.filter(({ url }) => url.includes("/capture")).length, 0, "no Gmail capture follows disconnect");
});

test("provider consent loss between listing and capture blocks new content but preserves saved local sources", async () => {
  const requests = [];
  let permission = "connected";
  const retainedSource = summary({
    source_ref: "source-synthetic-retained-after-consent-loss",
    sha256: "c".repeat(64),
  });
  const threadHandle = "opaque-synthetic-consent-loss-handle";
  const selection = panelModule.buildGmailSelection(
    panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z")),
  ).selection;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, body: init.body });
    if (url === "/api/v1/owner-session/status" && method === "GET") {
      return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    }
    if (url === "/api/v1/gmail/account" && method === "GET") {
      return jsonResponse({ connected: true, account: account({ permission }) });
    }
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") {
      return jsonResponse({ sources: [retainedSource], limit: 20 });
    }
    if (url === "/api/v1/gmail/threads" && method === "POST") {
      return jsonResponse({
        threads: [{
          thread_handle: threadHandle,
          subject: "[SYNTHETIC] selected but not captured",
          from: "Synthetic Sender <sender@example.test>",
          date: "2026-11-03T11:00:00Z",
          snippet: "[SYNTHETIC] This is only bounded listing metadata.",
        }],
        selection: JSON.parse(init.body),
        listed_total: 1,
        selection_limit: 20,
        attachment_policy: "excluded",
      });
    }
    if (url === `/api/v1/gmail/threads/${threadHandle}/capture` && method === "POST") {
      permission = "reconsent_required";
      return jsonResponse({
        error: "Google read consent is missing or expired; reconnect through Google consent",
        error_code: "google_read_consent_required",
      }, 409);
    }
    throw new Error(`Unexpected synthetic consent-loss request: ${method} ${url}`);
  };

  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.refresh(), true);
  assert.equal(await session.listThreads(selection), true);
  assert.match(renderToStaticMarkup(React.createElement(panelModule.default, { session })), /Capture and inspect exact source/);

  assert.equal(await session.captureThread(threadHandle), false, "the fake service refuses capture after consent expires");
  const state = session.getSnapshot();
  assert.equal(state.access, "consent_required");
  assert.equal(state.account.permission, "reconsent_required");
  assert.equal(state.captureReceipt, null, "no source receipt is invented for the denied capture");
  assert.equal(state.sourceDetail, null, "no message body is returned for manual or Passport review");
  assert.equal(state.sources.length, 1, "previously captured local source metadata remains available");
  const gmailReadsAfterCaptureLoss = requests.filter(({ url }) => url === "/api/v1/gmail/threads" || url === "/api/v1/gmail/sync" || url.startsWith("/api/v1/gmail/pages/")).length;
  assert.equal(await session.listThreads(selection), false, "a previously reviewed selection cannot be replayed after capture reports permission loss");
  assert.equal(await session.nextPage(), false);
  assert.equal(await session.sync(selection), false);
  assert.equal(requests.filter(({ url }) => url === "/api/v1/gmail/threads" || url === "/api/v1/gmail/sync" || url.startsWith("/api/v1/gmail/pages/")).length,
    gmailReadsAfterCaptureLoss, "permission loss prevents any further thread, page, or history read");

  const html = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(html, /Google read consent needs review/);
  assert.match(html, /Reconnect with Google read consent/);
  assert.match(html, /Captured sources/);
  assert.match(html, /Read saved source/, "explicitly captured local sources remain reviewable under the BHG owner session");
  assert.doesNotMatch(html, /Capture and inspect exact source/);
  assert.doesNotMatch(html, /Save reviewed passage to Passport/);
  assert.doesNotMatch(html, /This is only bounded listing metadata/);
  assert.equal(requests.filter(({ method, url }) => method === "POST" && url.endsWith("/capture")).length, 1,
    "the UI does not retry or recreate a capture after the service reports expired consent");
  assert.equal(requests.some(({ url }) => url.startsWith("/api/v1/passport/context/gmail/")), false,
    "no source-linked Passport save is attempted without a captured readback");
  assert.equal(requests.some(({ url }) => url.includes(`/${retainedSource.source_ref}`)), false,
    "the provider consent failure does not read unrelated retained source content");
});

test("changing selected threads and starting capture hide a prior cited passage before provider permission loss", async () => {
  const saved = summary({ source_ref: "source-synthetic-prior-review", sha256: "c".repeat(64) });
  const handle = "opaque-synthetic-new-thread";
  const captureStarted = deferred();
  const captureReply = deferred();
  const requests = [];
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources: [saved], limit: 20 });
    if (url === `/api/v1/gmail/sources/${saved.source_ref}` && method === "GET") return jsonResponse(sourceDetail(saved, "[SYNTHETIC] Prior cited passage"));
    if (url === "/api/v1/gmail/threads" && method === "POST") return jsonResponse({
      threads: [{ thread_handle: handle, subject: "[SYNTHETIC] New selected thread", from: "Synthetic Sender <sender@example.test>", date: "2026-11-03T12:00:00Z", snippet: "[SYNTHETIC] Metadata only" }],
      selection: JSON.parse(init.body), listed_total: 1, selection_limit: 20, attachment_policy: "excluded",
    });
    if (url === `/api/v1/gmail/threads/${handle}/capture` && method === "POST") {
      captureStarted.resolve();
      return captureReply.promise;
    }
    throw new Error(`Unexpected synthetic selection/capture request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher, undefined, flowStorage());
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.readSource(saved.source_ref), true);
  assert.match(panelHTML(session), /Prior cited passage/);
  assert.match(panelHTML(session), /Save reviewed passage to Passport/);

  const listing = session.listThreads(selection);
  const detailDuringListingCall = session.getSnapshot().sourceDetail;
  const htmlDuringListingCall = panelHTML(session);
  assert.equal(await listing, true);
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.match(panelHTML(session), /Capture and inspect exact source/);
  assert.equal(await session.readSource(saved.source_ref), true, "explicit local GET reopens only the prior BHG source");
  assert.match(panelHTML(session), /Prior cited passage/);

  const capturing = session.captureThread(handle);
  const detailDuringCaptureCall = session.getSnapshot().sourceDetail;
  const htmlDuringCaptureCall = panelHTML(session);
  await captureStarted.promise;
  captureReply.resolve(jsonResponse({ error: "Google read consent expired", error_code: "google_read_consent_required" }, 409));
  assert.equal(await capturing, false);
  assert.equal(session.getSnapshot().access, "consent_required");
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.equal(session.getSnapshot().captureReceipt, null);
  assert.equal(session.getSnapshot().sources.length, 1, "the locally saved sibling remains indexed");
  assert.doesNotMatch(panelHTML(session), /Prior cited passage|New selected thread|Save reviewed passage to Passport|Capture and inspect exact source/);
  assert.equal(requests.filter(({ url, method }) => url === `/api/v1/gmail/threads/${handle}/capture` && method === "POST").length, 1);
  assert.equal(requests.filter(({ url }) => url.startsWith("/api/v1/passport/")).length, 0);
  assert.equal(detailDuringListingCall, null, "a changed selection closes the old passage synchronously");
  assert.doesNotMatch(htmlDuringListingCall, /Prior cited passage|Save reviewed passage to Passport/);
  assert.equal(detailDuringCaptureCall, null, "capture starts with no prior passage visible");
  assert.doesNotMatch(htmlDuringCaptureCall, /Prior cited passage|Save reviewed passage to Passport/);
});

test("an untyped Gmail 409 remains a package/protection gate", async () => {
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url.endsWith("/account")) return jsonResponse({ connected: true, account: account() });
    if (url.includes("/sources")) return jsonResponse({ sources: [], limit: 20 });
    if (url.endsWith("/threads") && method === "POST") return jsonResponse({ threads: [], next_page_handle: "synthetic-page-handle", selection: JSON.parse(init.body), listed_total: 0, selection_limit: 20, attachment_policy: "excluded" });
    if (url.includes("/pages/") && method === "GET") return jsonResponse({ error: "the selected Gmail page or thread expired; review the current selection again" }, 409);
    throw new Error(`Unexpected synthetic UI test request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  await session.checkOwnerSession();
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  await session.listThreads(selection);
  assert.equal(await session.nextPage(), false);
  assert.equal(session.getSnapshot().access, "package_unqualified");
  assert.match(session.getSnapshot().error, /review the current selection/);
  assert.equal(session.getSnapshot().page, null);
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(html, /Protected package not qualified/);
  assert.match(html, /packaged protection boundary is not qualified/);
  assert.match(html, /review the current selection/);
});

test("expired Gmail page clears only its handle and preserves connected account and saved sources", async () => {
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url.endsWith("/account")) return jsonResponse({ connected: true, account: account() });
    if (url.includes("/sources")) return jsonResponse({ sources: [summary()], limit: 20 });
    if (url.endsWith("/threads") && method === "POST") return jsonResponse({ threads: [], next_page_handle: "synthetic-page-handle", selection: JSON.parse(init.body), listed_total: 0, selection_limit: 20, attachment_policy: "excluded" });
    if (url.includes("/pages/") && method === "GET") return jsonResponse({ error: "the selected Gmail page or thread expired; review the current selection again", error_code: "gmail_selection_expired" }, 409);
    throw new Error(`Unexpected synthetic UI test request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  await session.checkOwnerSession();
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  await session.listThreads(selection);
  assert.equal(await session.nextPage(), false);
  const state = session.getSnapshot();
  assert.equal(state.access, "review_required");
  assert.equal(state.account.email, "owner@example.test");
  assert.equal(state.sources.length, 1, "a page cursor failure cannot hide a captured local source");
  assert.equal(state.page, null, "the expired page cursor is discarded");
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(html, /Selection or source needs review/);
  assert.doesNotMatch(html, /Protected package not qualified|packaged protection boundary is not qualified/);
  assert.match(html, /Captured sources/);
});

test("expired Gmail history cursor keeps saved sources and offers a fresh bounded sync", async () => {
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url.endsWith("/account") && method === "GET") return jsonResponse({ connected: true, account: account() });
    if (url.startsWith("/api/v1/gmail/sources") && method === "GET") return jsonResponse({ sources: [summary()], limit: 20 });
    if (url.endsWith("/sync") && method === "POST") return jsonResponse({
      error: "Gmail history needs a new bounded selection sync; review the date and label scope before continuing",
      error_code: "gmail_history_cursor_expired",
    }, 409);
    throw new Error(`Unexpected synthetic UI test request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  await session.checkOwnerSession();
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  assert.equal(await session.sync(selection), false);
  const state = session.getSnapshot();
  assert.equal(state.access, "review_required");
  assert.equal(state.sources.length, 1, "history recovery preserves the local source shelf");
  assert.equal(state.account.email, "owner@example.test", "the connected account remains visible while a bounded resync is prepared");
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(html, /Gmail history needs a new bounded selection sync/);
  assert.match(html, /Captured sources/);
  assert.doesNotMatch(html, /Protected package not qualified|packaged protection boundary is not qualified/);
});

test("owner action is reviewed before WebAuthn and the service verifies the HttpOnly session", async () => {
  const requests = [];
  let verified = false;
  const assertion = {
    id: "synthetic-credential",
    rawId: "AQID",
    type: "public-key",
    authenticatorAttachment: "platform",
    clientExtensionResults: {},
    response: { clientDataJSON: "AQID", authenticatorData: "BAUG", signature: "BwgJ", userHandle: null },
  };
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, body: init.body, credentials: init.credentials });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified, expires_at: verified ? "2099-11-03T12:03:00Z" : undefined });
    if (url === "/api/v1/owner-session/options" && method === "POST") return jsonResponse(ownerActionOptions());
    if (url === "/api/v1/owner-session/complete" && method === "POST") {
      const body = JSON.parse(init.body);
      assert.deepEqual(body, { ceremony_id: "synthetic-owner-ceremony", assertion });
      verified = true;
      return jsonResponse({ verified: true, expires_at: "2099-11-03T12:03:00Z" });
    }
    if (url === "/api/v1/gmail/account") return jsonResponse({ connected: false });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [], limit: 20 });
    throw new Error(`Unexpected synthetic owner UI request: ${method} ${url}`);
  };
  let assertionCalls = 0;
  let observedOptions;
  const session = new panelModule.GmailSourceReviewSession(fetcher, async (options) => {
    assertionCalls += 1;
    observedOptions = options;
    return assertion;
  });

  assert.equal(await session.checkOwnerSession(), false);
  assert.equal(session.getSnapshot().ownerSession, "required");
  assert.equal(requests.some(({ url }) => url.startsWith("/api/v1/gmail/")), false, "unverified owner status prevents Gmail calls");
  assert.equal(await session.prepareOwnerAction(), true);
  assert.equal(assertionCalls, 0, "preparing options does not prompt for an authenticator");
  const reviewHTML = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(reviewHTML, /Exact action/);
  assert.match(reviewHTML, /owner\.session\.verify/);
  assert.match(reviewHTML, /Start one BHG owner session/);
  assert.match(reviewHTML, /service-owned/);
  assert.match(reviewHTML, /Action digest/);
  assert.match(reviewHTML, /&lt;script&gt;alert\(&#x27;synthetic&#x27;\)&lt;\/script&gt;/);
  assert.doesNotMatch(reviewHTML, /<script>alert\('synthetic'\)<\/script>/);
  assert.doesNotMatch(reviewHTML, /AQID|BAUG/, "the WebAuthn challenge and credential IDs are not part of the consent view");
  assert.equal(await session.confirmOwnerAction(), false, "the separate owner review checkbox is required");
  assert.equal(assertionCalls, 0);

  session.setOwnerConsentReviewed(true);
  assert.equal(await session.confirmOwnerAction(), true);
  assert.equal(assertionCalls, 1);
  assert.equal(new Uint8Array(observedOptions.challenge).join(","), "1,2,3");
  assert.equal(observedOptions.allowCredentials[0].id instanceof ArrayBuffer, true);
  assert.equal(session.getSnapshot().ownerSession, "verified");
  assert.equal(session.getSnapshot().access, "disconnected");
  assert.equal(session.getSnapshot().ownerAction, null, "used challenge is discarded after service verification");
  assert.ok(requests.every(({ credentials }) => credentials === "same-origin"), "browser sends the HttpOnly cookie same-origin without reading it");
  const completion = requests.find(({ url }) => url === "/api/v1/owner-session/complete");
  assert.doesNotMatch(completion.body, /cookie|session_id|access_token/i);
  assert.match(session.getSnapshot().ownerNotice, /HttpOnly cookie/);
});

test("WebAuthn assertion serialization keeps binary fields in base64url form", () => {
  const buffer = (...bytes) => Uint8Array.from(bytes).buffer;
  const serialized = panelModule.serializeOwnerAssertion({
    id: "synthetic-credential",
    rawId: buffer(10, 11),
    type: "public-key",
    authenticatorAttachment: "platform",
    getClientExtensionResults: () => ({ credProps: { rk: true } }),
    response: {
      clientDataJSON: buffer(1, 2, 3),
      authenticatorData: buffer(4, 5, 6),
      signature: buffer(7, 8, 9),
      userHandle: null,
    },
  });
  assert.deepEqual(serialized, {
    id: "synthetic-credential",
    rawId: "Cgs",
    type: "public-key",
    authenticatorAttachment: "platform",
    clientExtensionResults: { credProps: { rk: true } },
    response: { clientDataJSON: "AQID", authenticatorData: "BAUG", signature: "BwgJ", userHandle: null },
  });
});

test("unsupported authenticator and expired challenge fail closed without completing the owner session", async () => {
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: false });
    if (url === "/api/v1/owner-session/options" && method === "POST") return jsonResponse(ownerActionOptions());
    if (url === "/api/v1/owner-session/complete") return jsonResponse({ verified: true });
    throw new Error(`Unexpected synthetic owner UI request: ${method} ${url}`);
  };
  const unsupported = new panelModule.GmailSourceReviewSession(fetcher, async () => {
    throw new Error("This packaged browser does not expose a supported Windows Hello or FIDO authenticator.");
  });
  await unsupported.checkOwnerSession();
  await unsupported.prepareOwnerAction();
  unsupported.setOwnerConsentReviewed(true);
  assert.equal(await unsupported.confirmOwnerAction(), false);
  assert.match(unsupported.getSnapshot().ownerError, /supported Windows Hello or FIDO authenticator/);
  assert.equal(requests.some(({ url }) => url === "/api/v1/owner-session/complete"), false);

  const expired = new panelModule.GmailSourceReviewSession(async (input, init = {}) => {
    const url = String(input);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: false });
    if (url === "/api/v1/owner-session/options" && init.method === "POST") return jsonResponse(ownerActionOptions({ expires_at: "2000-01-01T00:00:00Z" }));
    throw new Error(`Unexpected expired challenge request: ${init.method ?? "GET"} ${url}`);
  }, async () => {
    throw new Error("Expired challenges must not reach an authenticator.");
  });
  await expired.checkOwnerSession();
  assert.equal(await expired.prepareOwnerAction(), false);
  assert.equal(expired.getSnapshot().ownerAction, null);
  assert.match(expired.getSnapshot().ownerError, /incomplete or expired/);
});

test("local model review requires exact preview and owner consent, then consumes the grant for one review-only analysis", async () => {
  const { session, requests, firstSource, firstModel } = await createModelHarness();
  assert.equal(session.getSnapshot().ownerSession, "verified");
  assert.equal(session.getSnapshot().sourceDetail.source.source_ref, firstSource.source_ref);

  const sourceHTML = panelHTML(session);
  assert.match(sourceHTML, /OPTIONAL LOCAL MODEL REVIEW/);
  assert.match(sourceHTML, /NOT QUALIFIED/);
  assert.match(sourceHTML, /Load installed local models/);
  assert.match(sourceHTML, /cannot accept, correct, save, or promote/);
  assert.match(sourceHTML, /Optional local-model review requires a separate exact preview and owner grant/);
  assert.equal(await session.grantLocalModel(), false, "a grant cannot exist before a model preview and owner review");
  assert.equal(await session.analyzeLocalModel(), false, "analysis cannot run before an exact source-bound grant");

  assert.equal(await session.loadLocalModels(), true);
  assert.equal(await session.selectLocalModel(firstModel.name, firstModel.digest), true);
  assert.equal(await session.previewLocalModel(), true);
  const preview = session.getSnapshot().modelPreview;
  assert.ok(preview);
  assert.equal(preview.model_input_sha256, sha256(preview.model_input), "the displayed transcript digest is verified locally over exact UTF-8 bytes");
  assert.equal(preview.model_input_bytes, new TextEncoder().encode(preview.model_input).byteLength);
  assert.deepEqual(requests.find(({ url }) => url.endsWith("/model-preview")).body, { model_name: firstModel.name, model_digest: firstModel.digest });

  const previewHTML = panelHTML(session);
  assert.match(previewHTML, /Complete exact model input/);
  assert.match(previewHTML, /Recipient <strong>local Ollama runtime at 127\.0\.0\.1:11434<\/strong>/);
  assert.match(previewHTML, /Exact model-input SHA-256/);
  assert.match(previewHTML, /&lt;script&gt;inert synthetic text&lt;\/script&gt;/, "the complete model transcript is displayed inertly");
  assert.doesNotMatch(previewHTML, /<script>inert synthetic text<\/script>/, "imported text never becomes executable markup");
  assert.equal(requests.some(({ url }) => url.endsWith("/model-grants")), false, "preview has not created a grant");
  assert.equal(requests.some(({ url }) => url === "/api/v1/gmail/model-proposals"), false, "preview has not invoked inference");
  assert.equal(await session.grantLocalModel(), false, "an exact preview still requires explicit owner consent");
  assert.equal(requests.some(({ url }) => url.endsWith("/model-grants")), false, "no grant is sent before consent");

  session.setModelConsentReviewed(true);
  assert.equal(await session.grantLocalModel(), true);
  const grantRequest = requests.find(({ url }) => url.endsWith("/model-grants"));
  assert.deepEqual(grantRequest.body, {
    model_name: firstModel.name,
    model_digest: firstModel.digest,
    gmail_source_sha256: firstSource.sha256,
    model_input_sha256: preview.model_input_sha256,
    destination_url: panelModule.GMAIL_LOCAL_MODEL_DESTINATION_URL,
  });
  assert.equal(requests.some(({ url }) => url === "/api/v1/gmail/model-proposals"), false, "grant alone still does not invoke inference");
  assert.match(panelHTML(session), /Analyze exact transcript locally/);
  assert.equal(await session.analyzeLocalModel(), true);
  const analysisRequest = requests.find(({ url }) => url === "/api/v1/gmail/model-proposals");
  assert.deepEqual(analysisRequest.body, { grant_id: "synthetic-grant-001", source_ref: firstSource.source_ref });

  const result = session.getSnapshot().modelProposal;
  assert.ok(result);
  assert.equal(result.accepted, false);
  assert.equal(result.persisted, false);
  assert.equal(result.model_qualification_status, "not_qualified");
  assert.equal(result.batch.candidates[0].status, "untrusted_proposal");
  assert.equal(result.batch.candidates[0].quote, "Café pays $17");
  const evidence = session.getSnapshot().modelProposalGrantEvidence;
  assert.deepEqual(evidence, {
    state: "consumed_for_review",
    id: "synthetic-grant-001",
    sourceID: "bhg-gmail-review-transcript-v1:" + firstSource.source_ref + ":" + firstSource.sha256,
    sourceRef: firstSource.source_ref,
    sourceSHA256: firstSource.sha256,
    transcriptSHA256: preview.model_input_sha256,
    modelName: firstModel.name,
    modelDigest: firstModel.digest,
    destination: panelModule.GMAIL_LOCAL_MODEL_DESTINATION_URL,
    purpose: "propose_source_grounded_terms",
    expiresAt: "2099-11-03T12:05:00Z",
  }, "the successful result retains the exact consumed grant only as review provenance");
  const resultHTML = panelHTML(session, { onReviewProposal() {} });
  assert.match(resultHTML, /Untrusted local-model proposals/);
  assert.match(resultHTML, /was consumed for this response/);
  assert.match(resultHTML, /propose_source_grounded_terms/);
  assert.match(resultHTML, /127\.0\.0\.1:11434/);
  assert.match(resultHTML, /A consumed one-use model result is review-only; Passport save stays closed/);
  assert.doesNotMatch(resultHTML, /Grant this exact transcript to this model|Analyze exact transcript locally/);
  assert.match(resultHTML, />Review in Passport<\/button>/, "the exact result can be opened for read-only Passport review");
  assert.match(resultHTML, /accepted: no · persisted: no/);
  assert.match(resultHTML, /Café pays \$17/);
  assert.match(resultHTML, /UTF-8 bytes/);
  assert.doesNotMatch(resultHTML, /Promote proposal|Accept proposal|Save as memory/);

  assert.equal(session.getSnapshot().modelGrant, null);
  assert.equal(session.getSnapshot().modelProposal, result, "consuming one-use authority leaves the displayed proposal marked untrusted");
  assert.equal(await session.revokeModelGrant(), false, "a consumed grant is no longer active to revoke");
  const grantsBeforeReplay = requests.filter(({ url }) => url.endsWith("/model-grants")).length;
  session.setModelConsentReviewed(true);
  assert.equal(await session.grantLocalModel(), false, "a displayed consumed result cannot create a second grant for the same preview");
  assert.equal(requests.filter(({ url }) => url.endsWith("/model-grants")).length, grantsBeforeReplay);
  assert.equal(await session.analyzeLocalModel(), false, "a consumed grant cannot be reused for another proposal request");
  assert.doesNotMatch(panelHTML(session), /Analyze exact transcript locally|Grant this exact transcript to this model/);
  assert.match(panelHTML(session), /Passport saving is closed while this proposal is under review/);
  assert.match(panelHTML(session), /accepted: no · persisted: no/);
  assert.equal(await session.cancelModelReview(), true);
  assert.equal(session.getSnapshot().modelPreview, null);
  assert.equal(session.getSnapshot().modelProposal, null);
  assert.doesNotMatch(panelHTML(session), /Complete exact model input|Untrusted local-model proposals/);
});

test("a returned model proposal with a stale binding closes its one-use grant without replay controls", async () => {
  const { session, requests } = await createModelHarness({
    proposalFor: (preview, grant) => proposalResponse(preview, grant, { model_digest: "f".repeat(64) }),
  });
  await session.loadLocalModels();
  await session.selectLocalModel("synthetic-qwen-local", "d".repeat(64));
  assert.equal(await session.previewLocalModel(), true);
  session.setModelConsentReviewed(true);
  assert.equal(await session.grantLocalModel(), true);
  assert.equal(await session.analyzeLocalModel(), false, "the mismatched result is withheld");
  assert.equal(session.getSnapshot().modelProposal, null);
  assert.equal(session.getSnapshot().modelGrant, null, "the grant is closed after a successful response with a bad result");
  assert.match(panelHTML(session), /did not yield a verified result/);
  assert.doesNotMatch(panelHTML(session), /Analyze exact transcript locally|Grant this exact transcript to this model/);
  assert.equal(requests.filter(({ url }) => url === "/api/v1/gmail/model-proposals").length, 1);
});

test("a reported nonlocal destination and mismatched preview or grant binding cannot be authorized", async (t) => {
  await t.test("nonlocal recipient remains visible but cannot receive a grant or proposal request", async () => {
    const { session, requests } = await createModelHarness({
      previewFor: (source, model) => modelPreview(source, model, {
        destination: "remote model host",
        destination_url: "https://remote.invalid/inference",
      }),
    });
    await session.loadLocalModels();
    await session.selectLocalModel("synthetic-qwen-local", "d".repeat(64));
    assert.equal(await session.previewLocalModel(), true);
    assert.match(panelHTML(session), /BHG reported a recipient outside the approved local Ollama boundary/);
    assert.match(panelHTML(session), /https:\/\/remote\.invalid\/inference/);
    session.setModelConsentReviewed(true);
    assert.equal(await session.grantLocalModel(), false);
    assert.equal(await session.analyzeLocalModel(), false);
    assert.equal(requests.some(({ url }) => url.endsWith("/model-grants")), false);
    assert.equal(requests.some(({ url }) => url === "/api/v1/gmail/model-proposals"), false);
  });

  await t.test("a preview bound to another source is rejected before consent or grant", async () => {
    const { session, requests } = await createModelHarness({
      previewFor: (source, model) => modelPreview(source, model, { source_ref: "source-synthetic-other" }),
    });
    await session.loadLocalModels();
    await session.selectLocalModel("synthetic-qwen-local", "d".repeat(64));
    assert.equal(await session.previewLocalModel(), false);
    assert.match(session.getSnapshot().modelError, /stale source\/model binding/);
    assert.equal(session.getSnapshot().modelPreview, null);
    assert.equal(await session.grantLocalModel(), false);
    assert.equal(requests.some(({ url }) => url.endsWith("/model-grants")), false);
    assert.equal(requests.some(({ url }) => url === "/api/v1/gmail/model-proposals"), false);
  });

  await t.test("a transcript digest that differs from its exact UTF-8 bytes is rejected", async () => {
    const { session, requests } = await createModelHarness({
      previewFor: (source, model) => modelPreview(source, model, { model_input_sha256: "a".repeat(64) }),
    });
    await session.loadLocalModels();
    await session.selectLocalModel("synthetic-qwen-local", "d".repeat(64));
    assert.equal(await session.previewLocalModel(), false);
    assert.match(session.getSnapshot().modelError, /does not match the exact UTF-8 transcript/);
    assert.equal(await session.grantLocalModel(), false);
    assert.equal(requests.some(({ url }) => url.endsWith("/model-grants")), false);
  });

  const badGrantCases = [
    ["source", { grant: { source_id: "bhg-gmail-review-transcript-v1:other-source:" + "b".repeat(64) } }],
    ["transcript digest", { grant: { source_sha256: "a".repeat(64) } }],
    ["model digest", { grant: { model_digest: "a".repeat(64) } }],
    ["destination", { destination: "remote model host" }],
  ];
  for (const [label, mutation] of badGrantCases) {
    await t.test(`grant ${label} drift is rejected and the returned grant is revoked`, async () => {
      const { session, requests } = await createModelHarness({
        grantFor: (preview) => grantReceipt(preview, mutation),
      });
      await session.loadLocalModels();
      await session.selectLocalModel("synthetic-qwen-local", "d".repeat(64));
      assert.equal(await session.previewLocalModel(), true);
      session.setModelConsentReviewed(true);
      assert.equal(await session.grantLocalModel(), false);
      assert.equal(session.getSnapshot().modelGrant, null);
      assert.ok(requests.some(({ method, url }) => method === "DELETE" && url === "/api/v1/permissions/model-grants/synthetic-grant-001"), "an unexpected returned grant is actively revoked");
      assert.equal(await session.analyzeLocalModel(), false);
      assert.equal(requests.some(({ url }) => url === "/api/v1/gmail/model-proposals"), false);
      assert.equal(session.getSnapshot().pendingModelGrantRevocation, "", "successful revocation clears the fail-closed pending state");
    });
  }
});

test("source and model changes clear exact review state and revoke its grant", async () => {
  const { session, requests, secondSource, secondModel } = await createModelHarness();
  await session.loadLocalModels();
  await session.selectLocalModel("synthetic-qwen-local", "d".repeat(64));
  await session.previewLocalModel();
  session.setModelConsentReviewed(true);
  assert.equal(await session.grantLocalModel(), true);

  assert.equal(await session.readSource(secondSource.source_ref), true);
  assert.equal(session.getSnapshot().sourceDetail.source.source_ref, secondSource.source_ref);
  assert.equal(session.getSnapshot().modelPreview, null);
  assert.equal(session.getSnapshot().modelGrant, null);
  assert.equal(session.getSnapshot().modelProposal, null);
  assert.equal(await session.analyzeLocalModel(), false);
  assert.match(panelHTML(session), /Protected source readback is current/);
  assert.match(panelHTML(session), /source-synthetic-002/);
  assert.doesNotMatch(panelHTML(session), /\[SYNTHETIC TRANSCRIPT\]/);

  await session.previewLocalModel();
  session.setModelConsentReviewed(true);
  assert.equal(await session.grantLocalModel(), true);
  assert.equal(await session.selectLocalModel(secondModel.name, secondModel.digest), true);
  assert.equal(session.getSnapshot().modelPreview, null);
  assert.equal(session.getSnapshot().modelGrant, null);
  assert.equal(await session.analyzeLocalModel(), false);
  assert.equal(requests.filter(({ method, url }) => method === "DELETE" && url.startsWith("/api/v1/permissions/model-grants/")).length, 2);
  assert.equal(requests.some(({ url }) => url === "/api/v1/gmail/model-proposals"), false);
});

test("protected source refresh hides a cited passage and model proposal before changed-index readback", async () => {
  const changedIndex = deferred();
  let indexReads = 0;
  const { session, requests, firstSource, secondSource, firstModel } = await createModelHarness({
    sourcesFor: (first, second) => {
      indexReads += 1;
      return indexReads === 1
        ? jsonResponse({ sources: [first, second], limit: 20 })
        : changedIndex.promise;
    },
  });
  assert.equal(await session.loadLocalModels(), true);
  assert.equal(await session.selectLocalModel(firstModel.name, firstModel.digest), true);
  assert.equal(await session.previewLocalModel(), true);
  session.setModelConsentReviewed(true);
  assert.equal(await session.grantLocalModel(), true);
  assert.equal(await session.analyzeLocalModel(), true);
  assert.match(panelHTML(session), /Save reviewed passage to Passport/);
  assert.match(panelHTML(session), /A consumed one-use model result is review-only; Passport save stays closed/);
  assert.match(panelHTML(session), /Untrusted local-model proposals/);

  const refreshing = session.refreshSources();
  assert.equal(session.getSnapshot().sourceDetail, null, "the old selected passage closes in the initiating call stack");
  assert.equal(session.getSnapshot().modelProposal, null, "the old model proposal closes before protected index GET");
  assert.doesNotMatch(panelHTML(session), /Save reviewed passage to Passport|Untrusted local-model proposals|Imported source text/);
  assert.match(panelHTML(session), /Reopen the exact source after a valid protected index readback/);
  assert.equal(indexReads, 1, "a delayed index response has not supplied a new source binding");
  changedIndex.resolve(jsonResponse({
    sources: [{ ...firstSource, sha256: "f".repeat(64) }, secondSource], limit: 20,
  }));
  assert.equal(await refreshing, false, "the changed reviewed digest remains an explicit failed readback");
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.equal(session.getSnapshot().modelProposal, null);
  assert.match(session.getSnapshot().error, /saved source is absent or its digest changed/i);
  assert.equal(requests.some(({ url }) => url.startsWith("/api/v1/passport/") || url.includes("/capture")), false,
    "refresh never saves a passage or captures another Gmail message");
});

test("switch and disconnect clear a completed source proposal before any Passport save", async () => {
  const disconnectReply = deferred();
  const { session, requests, firstSource, secondSource, firstModel } = await createModelHarness({
    disconnectFor: () => disconnectReply.promise,
  });
  assert.equal(await session.loadLocalModels(), true);
  assert.equal(await session.selectLocalModel(firstModel.name, firstModel.digest), true);
  const propose = async () => {
    assert.equal(await session.previewLocalModel(), true);
    session.setModelConsentReviewed(true);
    assert.equal(await session.grantLocalModel(), true);
    assert.equal(await session.analyzeLocalModel(), true);
    assert.match(panelHTML(session), /Untrusted local-model proposals/);
  };
  await propose();
  assert.equal(session.getSnapshot().sourceDetail.source.source_ref, firstSource.source_ref);

  const switching = session.readSource(secondSource.source_ref);
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.equal(session.getSnapshot().modelProposal, null);
  assert.doesNotMatch(panelHTML(session), /Save reviewed passage to Passport|Untrusted local-model proposals/);
  assert.equal(await switching, true);
  assert.equal(session.getSnapshot().sourceDetail.source.source_ref, secondSource.source_ref);
  await propose();

  const disconnecting = session.disconnect();
  assert.equal(session.getSnapshot().sourceDetail, null);
  assert.equal(session.getSnapshot().modelProposal, null);
  assert.doesNotMatch(panelHTML(session), /Save reviewed passage to Passport|Untrusted local-model proposals/);
  disconnectReply.resolve(jsonResponse({
    disconnected: true, retained_source_count: 2, retained_source_count_capped: false, imported_sources_remain: true,
  }));
  assert.equal(await disconnecting, true);
  assert.equal(session.getSnapshot().access, "disconnected");
  assert.equal(requests.some(({ url }) => url.startsWith("/api/v1/passport/") || url.includes("/capture")), false);
});

test("failed grant revocation keeps analysis blocked until the owner confirms retry", async () => {
  const harness = await createModelHarness({ revokeResponse: () => jsonResponse({ error: "synthetic revoke temporarily unavailable" }, 503) });
  await harness.session.loadLocalModels();
  await harness.session.selectLocalModel(harness.firstModel.name, harness.firstModel.digest);
  await harness.session.previewLocalModel();
  harness.session.setModelConsentReviewed(true);
  await harness.session.grantLocalModel();

  assert.equal(await harness.session.revokeModelGrant(), false);
  assert.equal(harness.session.getSnapshot().modelGrant, null);
  assert.equal(harness.session.getSnapshot().pendingModelGrantRevocation, "synthetic-grant-001");
  assert.equal(await harness.session.analyzeLocalModel(), false);
  assert.match(panelHTML(harness.session), /pending revocation/);
  assert.match(panelHTML(harness.session), /Retry grant revocation/);
  assert.equal(harness.requests.some(({ url }) => url === "/api/v1/gmail/model-proposals"), false);

  harness.setRevokeResponse(undefined);
  assert.equal(await harness.session.retryPendingModelGrantRevocation(), true);
  assert.equal(harness.session.getSnapshot().pendingModelGrantRevocation, "");
  assert.equal(await harness.session.analyzeLocalModel(), false, "successful revoke cannot be replayed as a grant");
});

test("owner-session boundary change clears source/model review and revokes active permission", async () => {
  const harness = await createModelHarness();
  await harness.session.loadLocalModels();
  await harness.session.selectLocalModel(harness.firstModel.name, harness.firstModel.digest);
  await harness.session.previewLocalModel();
  harness.session.setModelConsentReviewed(true);
  await harness.session.grantLocalModel();

  harness.setOwnerVerified(false);
  assert.equal(await harness.session.checkOwnerSession(), false);
  assert.equal(harness.session.getSnapshot().ownerSession, "required");
  assert.equal(harness.session.getSnapshot().sourceDetail, null);
  assert.equal(harness.session.getSnapshot().modelPreview, null);
  assert.equal(harness.session.getSnapshot().modelGrant, null);
  assert.equal(harness.session.getSnapshot().modelProposal, null);
  assert.ok(harness.requests.some(({ method, url }) => method === "DELETE" && url === "/api/v1/permissions/model-grants/synthetic-grant-001"));
  assert.equal(await harness.session.analyzeLocalModel(), false);
  assert.doesNotMatch(panelHTML(harness.session), /Complete exact model input|Untrusted local-model proposals/);
});

test("late preview and analysis responses cannot restore a changed or cancelled model review", async () => {
  const pendingPreview = deferred();
  const harness = await createModelHarness({ previewFor: () => pendingPreview.promise });
  await harness.session.loadLocalModels();
  await harness.session.selectLocalModel(harness.firstModel.name, harness.firstModel.digest);
  const previewRequest = harness.session.previewLocalModel();
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(harness.requests.some(({ url }) => url.endsWith("/model-preview")), true);
  assert.equal(await harness.session.readSource(harness.secondSource.source_ref), true);
  pendingPreview.resolve(modelPreview(harness.firstSource, harness.firstModel));
  assert.equal(await previewRequest, false);
  assert.equal(harness.session.getSnapshot().sourceDetail.source.source_ref, harness.secondSource.source_ref);
  assert.equal(harness.session.getSnapshot().modelPreview, null, "the first source preview cannot appear after selecting another source");

  const pendingAnalysis = deferred();
  const analysisHarness = await createModelHarness({ proposalFor: () => pendingAnalysis.promise });
  await analysisHarness.session.loadLocalModels();
  await analysisHarness.session.selectLocalModel(analysisHarness.firstModel.name, analysisHarness.firstModel.digest);
  await analysisHarness.session.previewLocalModel();
  analysisHarness.session.setModelConsentReviewed(true);
  await analysisHarness.session.grantLocalModel();
  const analysisRequest = analysisHarness.session.analyzeLocalModel();
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(analysisHarness.requests.some(({ url }) => url === "/api/v1/gmail/model-proposals"), true);
  assert.equal(analysisHarness.session.getSnapshot().modelBusy, "analysis");
  assert.equal(await analysisHarness.session.cancelModelReview(), true, "owner can cancel pending proposal review and revoke its grant");
  assert.ok(analysisHarness.requests.some(({ method, url }) => method === "DELETE" && url === "/api/v1/permissions/model-grants/synthetic-grant-001"));
  pendingAnalysis.resolve(proposalResponse(
    analysisHarness.session.getSnapshot().modelPreview ?? modelPreview(analysisHarness.firstSource, analysisHarness.firstModel),
    grantReceipt(modelPreview(analysisHarness.firstSource, analysisHarness.firstModel)).grant,
  ));
  assert.equal(await analysisRequest, false);
  assert.equal(analysisHarness.session.getSnapshot().modelProposal, null);
  assert.doesNotMatch(panelHTML(analysisHarness.session), /Untrusted local-model proposals/);
});

test("proposal response with a wrong source binding or Unicode byte range is rejected and never rendered", async (t) => {
  await t.test("wrong quote byte range", async () => {
    const { session, requests } = await createModelHarness({
      proposalFor: (preview, grant) => proposalResponse(preview, grant, { start_byte: 0 }),
    });
    await session.loadLocalModels();
    await session.selectLocalModel("synthetic-qwen-local", "d".repeat(64));
    await session.previewLocalModel();
    session.setModelConsentReviewed(true);
    await session.grantLocalModel();
    assert.equal(await session.analyzeLocalModel(), false);
    assert.equal(session.getSnapshot().modelProposal, null);
    assert.match(session.getSnapshot().modelError, /invalid source\/model binding, trust status, or quote byte range/);
    assert.doesNotMatch(panelHTML(session), /Untrusted local-model proposals|<blockquote>Café pays \$17<\/blockquote>/);
    assert.equal(requests.some(({ url }) => url === "/api/v1/gmail/model-proposals"), true);
  });

  await t.test("candidate bound to a different source digest", async () => {
    const { session } = await createModelHarness({
      proposalFor: (preview, grant) => proposalResponse(preview, grant, { source_id: "other-source" }),
    });
    await session.loadLocalModels();
    await session.selectLocalModel("synthetic-qwen-local", "d".repeat(64));
    await session.previewLocalModel();
    session.setModelConsentReviewed(true);
    await session.grantLocalModel();
    assert.equal(await session.analyzeLocalModel(), false);
    assert.equal(session.getSnapshot().modelProposal, null);
  });

  await t.test("response claiming accepted or persisted output is rejected", async () => {
    const { session } = await createModelHarness({
      proposalFor: (preview, grant) => ({ ...proposalResponse(preview, grant), persisted: true }),
    });
    await session.loadLocalModels();
    await session.selectLocalModel("synthetic-qwen-local", "d".repeat(64));
    await session.previewLocalModel();
    session.setModelConsentReviewed(true);
    await session.grantLocalModel();
    assert.equal(await session.analyzeLocalModel(), false);
    assert.equal(session.getSnapshot().modelProposal, null);
    assert.match(session.getSnapshot().modelError, /exact review-only result/);
  });
});

test("consumed grant provenance opens an exact cited review draft without restoring authority", () => {
  const source = summary();
  const model = localModel();
  const preview = modelPreview(source, model);
  const grant = grantReceipt(preview).grant;
  const response = proposalResponse(preview, grant);
  const proposal = response.batch.candidates[0];
  const evidence = panelModule.consumedModelProposalGrantEvidence(preview, grant);
  assert.equal(evidence.state, "consumed_for_review");
  const draft = panelModule.buildPassportReviewDraft(response, proposal, evidence);
  assert.deepEqual(draft, {
    sourceRef: source.source_ref,
    sourceSHA256: source.sha256,
    sourceID: grant.source_id,
    transcriptSHA256: preview.model_input_sha256,
    predicate: "monthly_amount",
    proposedValue: "$17",
    quote: proposal.quote,
    startByte: proposal.start_byte,
    endByte: proposal.end_byte,
    modelName: model.name,
    modelDigest: model.digest,
    modelQualificationStatus: "not_qualified",
    grantID: grant.id,
    grantPurpose: "propose_source_grounded_terms",
    grantDestination: panelModule.GMAIL_LOCAL_MODEL_DESTINATION_URL,
    grantExpiresAt: grant.expires_at,
    grantState: "consumed_for_review",
  });
  assert.equal(panelModule.consumedModelProposalGrantEvidence(preview, { ...grant, status: "revoked" }), null);
  assert.equal(panelModule.buildPassportReviewDraft(response, proposal, null), null);
  assert.equal(panelModule.buildPassportReviewDraft(response, proposal, { ...evidence, sourceSHA256: "0".repeat(64) }), null);
  assert.equal(panelModule.buildPassportReviewDraft(response, { ...proposal, end_byte: proposal.end_byte + 1 }, evidence), null);
  assert.equal(panelModule.buildPassportReviewDraft({ ...response, accepted: true }, proposal, evidence), null);
  assert.equal(panelModule.buildPassportReviewDraft(response, { ...proposal, source_id: "other-source" }, evidence), null);
});

test("saved Gmail source can queue subscribed agents with a digest-bound reference only", async () => {
  const saved = summary({ source_ref: "gm-src-0123456789abcdef0123456789abcdef0123456789abcdef" });
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    const body = typeof init.body === "string" ? JSON.parse(init.body) : undefined;
    requests.push({ url, method, body });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account") return jsonResponse({ connected: false });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [saved], limit: 20 });
    if (url === `/api/v1/gmail/sources/${saved.source_ref}/wake` && method === "POST") {
      return jsonResponse({
        source_ref: saved.source_ref,
        source_sha256: saved.sha256,
        event_id: "event-reference-only-1",
        wake_payload_sha256: "c".repeat(64),
        wake_count: 2,
        duplicate: false,
        session_only: true,
      }, 201);
    }
    throw new Error(`Unexpected reference-wake request: ${method} ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.refresh(), true);
  assert.equal(await session.queueSubscribedAgents(saved.source_ref), true);
  const wakeRequest = requests.find(({ url }) => url.endsWith("/wake"));
  assert.deepEqual(wakeRequest, {
    url: `/api/v1/gmail/sources/${saved.source_ref}/wake`,
    method: "POST",
    body: { confirm_reference_only: true },
  });
  assert.equal(session.getSnapshot().sourceWakeReceipt.event_id, "event-reference-only-1");
  assert.match(session.getSnapshot().notice, /opaque reference and digest; message text was not shared/);
  assert.match(session.getSnapshot().notice, /clears when BHG restarts/);
  assert.match(panelHTML(session), /Queue subscribed agents/);
});

test("Gmail source wake rejects a receipt bound to a different saved-source digest", async () => {
  const saved = summary({ source_ref: "gm-src-0123456789abcdef0123456789abcdef0123456789abcdef" });
  const fetcher = async (input) => {
    const url = String(input);
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account") return jsonResponse({ connected: false });
    if (url === "/api/v1/gmail/sources?limit=20") return jsonResponse({ sources: [saved], limit: 20 });
    if (url.endsWith("/wake")) return jsonResponse({
      source_ref: saved.source_ref,
      source_sha256: "c".repeat(64),
      event_id: "event-reference-only-2",
      wake_payload_sha256: "d".repeat(64),
      wake_count: 2,
      duplicate: false,
      session_only: true,
    }, 201);
    throw new Error(`Unexpected reference-wake request: ${url}`);
  };
  const session = new panelModule.GmailSourceReviewSession(fetcher);
  assert.equal(await session.checkOwnerSession(), true);
  assert.equal(await session.refresh(), true);
  assert.equal(await session.queueSubscribedAgents(saved.source_ref), false);
  assert.equal(session.getSnapshot().sourceWakeReceipt, null);
  assert.match(session.getSnapshot().error, /did not match the exact saved source/);
});
