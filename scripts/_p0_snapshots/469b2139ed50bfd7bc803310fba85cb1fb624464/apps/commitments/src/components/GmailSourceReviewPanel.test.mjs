import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createHash } from "node:crypto";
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
  panelModule = await vite.ssrLoadModule("/src/components/GmailSourceReviewPanel.tsx");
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
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources: [firstSource, secondSource], limit: 20 });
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

function panelHTML(session) {
  return renderToStaticMarkup(React.createElement(panelModule.default, { session }));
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
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: false });
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources: [], limit: 20 });
    if (url === "/api/v1/gmail/connect" && method === "POST") return jsonResponse({ flow_id: flowID, scope: "https://www.googleapis.com/auth/gmail.readonly", expires_at: expiresAt }, 202);
    if (url === `/api/v1/gmail/connect/${flowID}` && method === "GET") return jsonResponse({ connected: true, account: account() });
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
    throw new Error("An expired local flow must not be sent to the service.");
  }, undefined, expiredStorage, now);
  assert.equal(expiredSession.getSnapshot().flowId, "");
  assert.equal(expiredStorage.readPending(), null);
  assert.equal(await expiredSession.waitForConsent(), false);
  assert.match(expiredSession.getSnapshot().error, /expired or is no longer available/);
  assert.deepEqual(expiredRequests, []);

  const liveStorage = flowStorage({
    flow_id: "synthetic_flow_service_ended_000001",
    scope: "https://www.googleapis.com/auth/gmail.readonly",
    expires_at: new Date(nowValue + 3 * 60 * 1000).toISOString(),
  });
  const endedSession = new panelModule.GmailSourceReviewSession(async (input) => {
    assert.equal(String(input), "/api/v1/gmail/connect/synthetic_flow_service_ended_000001");
    return jsonResponse({ error: "consent flow expired", error_code: "google_consent_flow_ended" }, 409);
  }, undefined, liveStorage, now);
  assert.equal(await endedSession.waitForConsent(), false);
  assert.equal(endedSession.getSnapshot().flowId, "");
  assert.equal(liveStorage.readPending(), null, "the service remains authoritative if a locally unexpired flow has ended");
  assert.equal(endedSession.getSnapshot().access, "consent_required");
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
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse({ connected: false });
    if (url === "/api/v1/gmail/sources?limit=20" && method === "GET") return jsonResponse({ sources: [], limit: 20 });
    if (url === `/api/v1/gmail/connect/${flowID}` && method === "GET") {
      if (ownerSessionExpired) return jsonResponse({ error: "verify the BHG owner session", error_code: "owner_session_required" }, 401);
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
    if (url === "/api/v1/gmail/account" && method === "DELETE") return jsonResponse({ disconnected: true, retained_source_count: 0, imported_sources_remain: false });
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
      return jsonResponse({ disconnected: true, retained_source_count: 1, imported_sources_remain: true });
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
  assert.equal(await session.disconnect(), true);
  assert.equal(session.getSnapshot().access, "disconnected");
  assert.equal(session.getSnapshot().sources.length, 1, "captured source remains after disconnect");
  assert.equal(session.getSnapshot().disconnectReport.retained_source_count, 1);
  assert.match(session.getSnapshot().notice, /1 captured source remain in BHG/);
  assert.ok(requests.every(({ method, url }) => !url.includes("/send") && !url.includes("/messages/record-payment")), "the UI exposes no Gmail write or payment operation");
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(html, /Captured sources/);
  assert.match(html, /Read saved source/);
  assert.match(html, /BHG does not send, delete, or modify Gmail messages/);
});

test("expired provider consent reaches the panel and keeps protected source review available", async () => {
  const requests = [];
  let permission = "connected";
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (url.endsWith("/account") && method === "GET") return jsonResponse({ connected: true, account: account({ permission }) });
    if (url.startsWith("/api/v1/gmail/sources") && method === "GET") return jsonResponse({ sources: [summary()], limit: 20 });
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
  const selection = panelModule.buildGmailSelection(panelModule.defaultGmailSelectionForm(new Date("2026-11-03T12:00:00Z"))).selection;
  assert.equal(await session.listThreads(selection), false);
  let state = session.getSnapshot();
  assert.equal(state.access, "consent_required");
  assert.equal(state.account.permission, "reconsent_required");
  assert.equal(state.sources.length, 1, "provider permission loss does not clear the locally retained source shelf");

  assert.equal(await session.refresh(), true, "account status refresh remains usable without an OAuth credential");
  state = session.getSnapshot();
  assert.equal(state.access, "consent_required");
  assert.equal(state.account.permission, "reconsent_required");
  assert.equal(state.sources.length, 1, "refresh reloads the retained protected source index");
  assert.equal(requests.filter(({ url, method }) => url.endsWith("/threads") && method === "POST").length, 1, "no retry or repeated Gmail read occurs during refresh");

  const html = renderToStaticMarkup(React.createElement(panelModule.default, { session }));
  assert.match(html, /Google read consent needs review/);
  assert.match(html, /reconsent_required/);
  assert.match(html, /Reconnect with Google read consent/);
  assert.match(html, /Captured sources/);
  assert.match(html, /Read saved source/);
  assert.doesNotMatch(html, /Review selected messages/);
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
  const resultHTML = panelHTML(session);
  assert.match(resultHTML, /Untrusted local-model proposals/);
  assert.match(resultHTML, /accepted: no · persisted: no/);
  assert.match(resultHTML, /Café pays \$17/);
  assert.match(resultHTML, /UTF-8 bytes/);
  assert.doesNotMatch(resultHTML, /Promote proposal|Accept proposal|Save as memory/);

  assert.equal(session.getSnapshot().modelGrant, null);
  assert.equal(session.getSnapshot().modelProposal, result, "consuming one-use authority leaves the displayed proposal marked untrusted");
  assert.equal(await session.revokeModelGrant(), false, "a consumed grant is no longer active to revoke");
  assert.equal(await session.analyzeLocalModel(), false, "a consumed grant cannot be reused for another proposal request");
  assert.doesNotMatch(panelHTML(session), /Analyze exact transcript locally/);
  assert.match(panelHTML(session), /accepted: no · persisted: no/);
  assert.equal(await session.cancelModelReview(), true);
  assert.equal(session.getSnapshot().modelPreview, null);
  assert.equal(session.getSnapshot().modelProposal, null);
  assert.doesNotMatch(panelHTML(session), /Complete exact model input|Untrusted local-model proposals/);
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

test("model proposals enter Passport only as exact-source owner-review drafts", () => {
  const source = summary();
  const model = localModel();
  const preview = modelPreview(source, model);
  const grant = grantReceipt(preview).grant;
  const response = proposalResponse(preview, grant);
  const proposal = response.batch.candidates[0];
  const draft = panelModule.buildPassportReviewDraft(response, proposal, grant);
  assert.deepEqual(draft, {
    sourceRef: source.source_ref,
    sourceSHA256: source.sha256,
    predicate: "monthly_amount",
    proposedValue: "$17",
    quote: "Café pays $17",
    modelName: model.name,
    modelDigest: model.digest,
    modelQualificationStatus: "not_qualified",
    grantID: grant.id,
  });
  assert.equal(panelModule.buildPassportReviewDraft(response, proposal, { ...grant, status: "revoked" }), null);
  assert.equal(panelModule.buildPassportReviewDraft({ ...response, accepted: true }, proposal, grant), null);
  assert.equal(panelModule.buildPassportReviewDraft(response, { ...proposal, source_id: "other-source" }, grant), null);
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
