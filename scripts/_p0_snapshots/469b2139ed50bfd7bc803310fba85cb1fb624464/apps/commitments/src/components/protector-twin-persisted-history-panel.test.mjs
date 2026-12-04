import assert from "node:assert/strict";
import test, { after } from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";
import { fileURLToPath } from "node:url";

const appRoot = fileURLToPath(new URL("../../", import.meta.url));
let viteServer;
let ProtectorTwinPersistedHistoryPanel;
let ProtectorTwinPersistedHistoryReadout;
let protectorTwinPersistedHistoryURL;
let readProtectorTwinPersistedHistory;
let persistProtectorTwinHistory;
let protectorTwinPersistedRecordSHA256;
let reviewProtectorTwinSessionHistory;
let protectorTwinSessionHistoryURL;

async function loadComponent() {
  if (viteServer) return;
  viteServer = await createServer({
    root: appRoot,
    configFile: fileURLToPath(new URL("../../vite.config.ts", import.meta.url)),
    appType: "custom",
    server: { middlewareMode: true, ws: false },
  });
  ({
    default: ProtectorTwinPersistedHistoryPanel,
    ProtectorTwinPersistedHistoryReadout,
    protectorTwinPersistedHistoryURL,
    readProtectorTwinPersistedHistory,
    persistProtectorTwinHistory,
    protectorTwinPersistedRecordSHA256,
    reviewProtectorTwinSessionHistory,
    protectorTwinSessionHistoryURL,
  } = await viteServer.ssrLoadModule("/src/components/ProtectorTwinPersistedHistoryPanel.tsx"));
}

after(async () => {
  await viteServer?.close();
});

const assertionID = "assertion-synthetic-7";
const assertionVersion = 3;
const storeID = `pp-${"a".repeat(32)}`;
const baseContext = { status: "ready", storeID, revision: 4 };

async function eventHash(event) {
  const material = `${event.sequence}\n${event.kind}\n${event.entity_id}\n${event.detail_sha256}\n${event.occurred_at}\n${event.previous_event_sha256 ?? ""}`;
  const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(material));
  return [...new Uint8Array(digest)].map((byte) => byte.toString(16).padStart(2, "0")).join("");
}

async function persistedResponse(overrides = {}) {
  await loadComponent();
  const sourceID = "source-synthetic-7";
  const spanID = "span-synthetic-7";
  const events = [
    { sequence: 2, kind: "source.imported", entity_type: "source", entity_id: sourceID, occurred_at: "2026-11-06T12:00:00Z", detail_sha256: "b".repeat(64) },
    { sequence: 5, kind: "evidence.span.recorded", entity_type: "evidence_span", entity_id: spanID, occurred_at: "2026-11-06T12:01:00.123456789Z", detail_sha256: "c".repeat(64) },
    { sequence: 8, kind: "assertion.accepted_by_owner", entity_type: "assertion", entity_id: assertionID, occurred_at: "2026-11-06T12:02:00Z", detail_sha256: "d".repeat(64) },
  ];
  for (let index = 0; index < events.length; index += 1) {
    if (index > 0) events[index].previous_event_sha256 = events[index - 1].event_sha256;
    events[index].event_sha256 = await eventHash(events[index]);
  }
  const record = {
    assertion_id: assertionID,
    assertion_version: assertionVersion,
    assertion_sha256: "a".repeat(64),
    source_id: sourceID,
    source_sha256: "b".repeat(64),
    source_byte_length: 800,
    span_id: spanID,
    span_source_id: sourceID,
    span_start_byte: 210,
    span_end_byte: 238,
    quote_sha256: "e".repeat(64),
    events,
  };
  const recordSHA = await protectorTwinPersistedRecordSHA256(record);
  return {
    schema_version: "bhg.protector-twin-history-persisted.v1",
    store_id: storeID,
    revision: 4,
    record,
    record_sha256: recordSHA,
    history_integrity: "stored_event_and_snapshot_digests_verified; integrity aid only",
    data_boundary: "synthetic_privatepersonal_candidate",
    retention: "privatepersonal_candidate_unqualified",
    recovery: "recovered_from_synthetic_privatepersonal_candidate",
    vault_qualification: "not_qualified",
    erasure_guarantee: "not_securely_erased",
    real_data_import_allowed: false,
    source_text_included: false,
    assertion_wording_included: false,
    live_model_grants_included: false,
    provider_writes_enabled: false,
    ...overrides,
  };
}

function reply(payload, status = 200) {
  return new Response(JSON.stringify(payload), { status, headers: { "Content-Type": "application/json" } });
}

function sessionHistoryFrom(payload) {
  return {
    schema_version: "bhg.protector-twin-history.v1",
    assertion: {
      assertion_id: payload.record.assertion_id,
      assertion_version: payload.record.assertion_version,
      assertion_sha256: payload.record.assertion_sha256,
    },
    source: {
      source_id: payload.record.source_id,
      version_sha256: payload.record.source_sha256,
      byte_length: payload.record.source_byte_length,
    },
    evidence_span: {
      span_id: payload.record.span_id,
      source_id: payload.record.span_source_id,
      start_byte: payload.record.span_start_byte,
      end_byte: payload.record.span_end_byte,
      quote_sha256: payload.record.quote_sha256,
    },
    history_events: payload.record.events,
    history_integrity: "verified_in_current_process_snapshot",
    data_boundary: "process_session_only",
    retention: "process_session_only",
    recovery: "not_recovered_after_restart",
    vault_qualification: "not_qualified",
    erasure_guarantee: "not_securely_erased",
    integrity_note: "The local hash chain is an integrity aid, not independently authenticated proof or durable storage.",
    no_external_send: true,
  };
}

test("persisted-history read uses the exact ID/version and validates redacted recovered receipt", async () => {
  await loadComponent();
  const payload = await persistedResponse();
  const requests = [];
  const outcome = await readProtectorTwinPersistedHistory(assertionID, assertionVersion, baseContext, async (url, options) => {
    requests.push({ url, options });
    return reply(payload);
  });
  assert.equal(outcome.status, "ready");
  assert.equal(requests.length, 1);
  assert.equal(requests[0].url, `/api/v1/twin/persisted-history/assertions/${assertionID}/versions/${assertionVersion}`);
  assert.equal(protectorTwinPersistedHistoryURL("assertion / exact", 2), "/api/v1/twin/persisted-history/assertions/assertion%20%2F%20exact/versions/2");
  assert.equal(requests[0].options.method, "GET");
  assert.equal(requests[0].options.credentials, "same-origin");
  assert.equal(requests[0].options.cache, "no-store");
  assert.deepEqual(requests[0].options.headers, { Accept: "application/json" });
  assert.equal(requests[0].options.body, undefined);
  const readout = renderToStaticMarkup(createElement(ProtectorTwinPersistedHistoryReadout, { result: outcome.result }));
  assert.match(readout, /Persisted source-linked history/);
  assert.match(readout, /source-synthetic-7/);
  assert.match(readout, /source\.imported/);
  assert.match(readout, /Stored event and snapshot digests were verified/);
  assert.doesNotMatch(readout, /private excerpt|assertion wording|quoted passage/i);
  const html = renderToStaticMarkup(createElement(ProtectorTwinPersistedHistoryPanel, {
    assertionID, assertionVersion, storeContext: baseContext, reviewedRecordSHA256: payload.record_sha256,
  }));
  assert.match(html, /synthetic privatepersonal candidate/);
  assert.match(html, /vault not qualified/);
  assert.match(html, /no secure-erasure or rollback-protection claim/);
  assert.match(html, /source excerpts, assertion wording, live grants/);
  assert.doesNotMatch(html, /Inspect session history|session history fallback/);
});

test("DEL-containing assertion IDs are rejected before a persisted-history request", async () => {
  await loadComponent();
  let requested = false;
  const outcome = await readProtectorTwinPersistedHistory(`${assertionID}\u007f`, assertionVersion, baseContext, async () => {
    requested = true;
    return reply({});
  });
  assert.equal(outcome.status, "blocked");
  assert.equal(requested, false);
});

test("persist action sends exact injected store, revision, and reviewed-record digest", async () => {
  await loadComponent();
  const payload = await persistedResponse({ revision: 5 });
  const requests = [];
  const outcome = await persistProtectorTwinHistory(assertionID, assertionVersion, baseContext, payload.record_sha256, async (url, options) => {
    requests.push({ url, options });
    return reply(payload, 201);
  });
  assert.equal(outcome.status, "ready");
  assert.equal(outcome.created, true);
  assert.equal(requests.length, 1);
  assert.equal(requests[0].url, `/api/v1/twin/persisted-history/assertions/${assertionID}/versions/${assertionVersion}`);
  assert.equal(requests[0].options.method, "POST");
  assert.equal(requests[0].options.credentials, "same-origin");
  assert.equal(requests[0].options.cache, "no-store");
  assert.deepEqual(requests[0].options.headers, { Accept: "application/json", "Content-Type": "application/json" });
  assert.deepEqual(JSON.parse(requests[0].options.body), {
    expected_store_id: storeID,
    expected_revision: 4,
    reviewed_record_sha256: payload.record_sha256,
  });
});

test("owner-visible session review derives the exact redacted persistence digest", async () => {
  const persisted = await persistedResponse();
  const requests = [];
  const reviewed = await reviewProtectorTwinSessionHistory(assertionID, assertionVersion, async (url, init) => {
    requests.push({ url, init });
    return reply(sessionHistoryFrom(persisted));
  });
  assert.equal(reviewed.status, "ready");
  assert.equal(reviewed.recordSHA256, persisted.record_sha256);
  assert.equal(reviewed.record.source_id, "source-synthetic-7");
  assert.equal(reviewed.record.quote_sha256, "e".repeat(64));
  assert.equal(requests.length, 1);
  assert.equal(requests[0].url, "/api/v1/twin/assertions/assertion-synthetic-7/history");
  assert.equal(protectorTwinSessionHistoryURL("assertion / exact"), "/api/v1/twin/assertions/assertion%20%2F%20exact/history");
  assert.equal(requests[0].init.method, "GET");
  assert.equal(requests[0].init.credentials, "same-origin");
  assert.equal(requests[0].init.cache, "no-store");
  assert.deepEqual(requests[0].init.headers, { Accept: "application/json" });
  assert.equal(requests[0].init.body, undefined);
  const persistRequests = [];
  const appended = await persistProtectorTwinHistory(assertionID, assertionVersion, baseContext, reviewed.recordSHA256, async (url, init) => {
    persistRequests.push({ url, init });
    return reply(await persistedResponse({ revision: baseContext.revision + 1 }), 201);
  });
  assert.equal(appended.status, "ready");
  assert.equal(appended.created, true);
  assert.deepEqual(JSON.parse(persistRequests[0].init.body), {
    expected_store_id: storeID,
    expected_revision: baseContext.revision,
    reviewed_record_sha256: reviewed.recordSHA256,
  });
  const html = renderToStaticMarkup(createElement(ProtectorTwinPersistedHistoryPanel, {
    assertionID, assertionVersion, storeContext: baseContext,
  }));
  assert.match(html, /Review current session record/);
  assert.match(html, /disabled=""[^>]*>Persist reviewed history/);
  assert.match(html, /Review the current source-linked session record before persistence is enabled/);
  assert.doesNotMatch(html, /quoted private passage|source_text|synthetic quoted passage/i);
});

test("session review refuses changed bindings, tampered events, unexpected fields, and unavailable owner reads", async () => {
  const base = sessionHistoryFrom(await persistedResponse());
  const mutations = [
    ["wrong version", { ...base, assertion: { ...base.assertion, assertion_version: assertionVersion + 1 } }],
    ["changed event hash", { ...base, history_events: base.history_events.map((event, index) => index === 2 ? { ...event, event_sha256: "f".repeat(64) } : event) }],
    ["unexpected source content", { ...base, source_text: "synthetic quoted passage" }],
    ["durable claim", { ...base, data_boundary: "durable_vault" }],
  ];
  for (const [label, payload] of mutations) {
    const result = await reviewProtectorTwinSessionHistory(assertionID, assertionVersion, async () => reply(payload));
    assert.equal(result.status, "blocked", label);
  }
  assert.equal((await reviewProtectorTwinSessionHistory(assertionID, assertionVersion, async () => reply({}, 401))).status, "blocked");
  assert.equal((await reviewProtectorTwinSessionHistory(assertionID, assertionVersion, async () => reply({}, 404))).status, "unavailable");
  assert.equal((await reviewProtectorTwinSessionHistory(assertionID, assertionVersion, async () => new Response("not-json"))).status, "blocked");
  assert.equal((await reviewProtectorTwinSessionHistory(assertionID, assertionVersion, async () => new Response(" ".repeat(65 * 1024 + 1)))).status, "blocked");
  assert.equal((await reviewProtectorTwinSessionHistory(assertionID, assertionVersion, async () => { throw new Error("offline"); })).status, "error");
});

test("exact persistence retry is idempotent and stale review or revision fails closed", async () => {
  await loadComponent();
  const payload = await persistedResponse();
  const retry = await persistProtectorTwinHistory(assertionID, assertionVersion, baseContext, payload.record_sha256, async () => reply(payload, 200));
  assert.equal(retry.status, "ready");
  assert.equal(retry.created, false);

  const stale = await persistProtectorTwinHistory(assertionID, assertionVersion, baseContext, payload.record_sha256, async () => reply({}, 412));
  assert.equal(stale.status, "stale");
  assert.match(stale.message, /revision or reviewed source-history digest changed/);
  const staleRead = await readProtectorTwinPersistedHistory(assertionID, assertionVersion, { ...baseContext, revision: 3 }, async () => reply(payload));
  assert.equal(staleRead.status, "stale");
});

test("missing capability, missing record, unavailable owner/store, and malformed receipts never fall back", async () => {
  await loadComponent();
  const calls = [];
  const noContext = await readProtectorTwinPersistedHistory(assertionID, assertionVersion, null, async () => {
    calls.push("unexpected");
    assert.fail("missing context must not request the session-history route");
  });
  assert.equal(noContext.status, "unavailable");
  assert.equal(calls.length, 0);
  const noReview = await persistProtectorTwinHistory(assertionID, assertionVersion, baseContext, null, async () => {
    calls.push("unexpected");
    assert.fail("missing digest must not write");
  });
  assert.equal(noReview.status, "unavailable");
  assert.equal(calls.length, 0);

  const missing = await readProtectorTwinPersistedHistory(assertionID, assertionVersion, baseContext, async () => reply({}, 404));
  assert.equal(missing.status, "missing");
  assert.match(missing.message, /Session history is not substituted/);
  const unavailable = await readProtectorTwinPersistedHistory(assertionID, assertionVersion, baseContext, async () => reply({}, 503));
  assert.equal(unavailable.status, "unavailable");
  const ownerDenied = await readProtectorTwinPersistedHistory(assertionID, assertionVersion, baseContext, async () => reply({}, 403));
  assert.equal(ownerDenied.status, "blocked");

  const payload = await persistedResponse();
  const tamperedEvents = structuredClone(payload.record.events);
  tamperedEvents[1].event_sha256 = "f".repeat(64);
  const reorderedEvents = structuredClone(payload.record.events).reverse();
  const mutations = [
    { extra_content: "private excerpt" },
    { vault_qualification: "qualified" },
    { real_data_import_allowed: true },
    { source_text_included: true },
    { record: { ...payload.record, events: tamperedEvents } },
    { record: { ...payload.record, events: reorderedEvents } },
  ];
  for (const mutation of mutations) {
    const malformed = await readProtectorTwinPersistedHistory(assertionID, assertionVersion, baseContext, async () => reply({ ...payload, ...mutation }));
    assert.equal(malformed.status, "blocked");
  }
});

test("component renders explicit unavailable and unqualified labels with disabled actions", async () => {
  await loadComponent();
  const html = renderToStaticMarkup(createElement(ProtectorTwinPersistedHistoryPanel, {
    assertionID, assertionVersion, storeContext: null, reviewedRecordSHA256: null,
  }));
  assert.match(html, /synthetic privatepersonal candidate/);
  assert.match(html, /vault not qualified/);
  assert.match(html, /no secure-erasure or rollback-protection claim/);
  assert.match(html, /unavailable or unqualified/);
  assert.match(html, /No session-only history fallback is shown/);
  assert.match(html, /disabled=""/);
  assert.doesNotMatch(html, /Owner verified|securely erased|qualified vault/);
});
