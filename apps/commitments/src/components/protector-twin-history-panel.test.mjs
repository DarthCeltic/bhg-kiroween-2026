import assert from "node:assert/strict";
import test, { after } from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";
import { fileURLToPath } from "node:url";

const appRoot = fileURLToPath(new URL("../../", import.meta.url));
let viteServer;
let ProtectorTwinHistoryPanel;
let ProtectorTwinHistoryReadout;
let protectorTwinHistoryURL;
let submitProtectorTwinHistory;

async function loadComponent() {
  if (!viteServer) {
    viteServer = await createServer({
      root: appRoot,
      configFile: fileURLToPath(new URL("../../vite.config.ts", import.meta.url)),
      appType: "custom",
      server: { middlewareMode: true, ws: false },
    });
    ({ default: ProtectorTwinHistoryPanel, ProtectorTwinHistoryReadout, protectorTwinHistoryURL, submitProtectorTwinHistory } =
      await viteServer.ssrLoadModule("/src/components/ProtectorTwinHistoryPanel.tsx"));
  }
}

after(async () => {
  await viteServer?.close();
});

const assertionID = "assertion-synthetic-4";

function historyResult(overrides = {}) {
  return {
    schema_version: "bhg.protector-twin-history.v1",
    assertion: { assertion_id: assertionID, assertion_version: 2, assertion_sha256: "a".repeat(64) },
    source: { source_id: "source-synthetic-3", version_sha256: "b".repeat(64), byte_length: 800 },
    evidence_span: {
      span_id: "span-synthetic-9", source_id: "source-synthetic-3", start_byte: 210, end_byte: 238,
      quote_sha256: "c".repeat(64),
    },
    history_events: [
      { sequence: 1, kind: "source.imported", entity_type: "source", entity_id: "source-synthetic-3", occurred_at: "2026-11-02T12:00:00Z", detail_sha256: "b".repeat(64), event_sha256: "d".repeat(64) },
      { sequence: 2, kind: "evidence.span.recorded", entity_type: "evidence_span", entity_id: "span-synthetic-9", occurred_at: "2026-11-02T12:01:00Z", detail_sha256: "e".repeat(64), previous_event_sha256: "d".repeat(64), event_sha256: "f".repeat(64) },
      { sequence: 3, kind: "assertion.accepted_by_owner", entity_type: "assertion", entity_id: assertionID, occurred_at: "2026-11-02T12:02:00Z", detail_sha256: "1".repeat(64), previous_event_sha256: "2".repeat(64), event_sha256: "3".repeat(64) },
      { sequence: 4, kind: "assertion.retracted", entity_type: "assertion", entity_id: assertionID, occurred_at: "2026-11-03T12:02:00Z", detail_sha256: "4".repeat(64), previous_event_sha256: "5".repeat(64), event_sha256: "6".repeat(64) },
    ],
    history_integrity: "verified_in_current_process_snapshot",
    data_boundary: "process_session_only",
    retention: "process_session_only",
    recovery: "not_recovered_after_restart",
    vault_qualification: "not_qualified",
    erasure_guarantee: "not_securely_erased",
    integrity_note: "The local hash chain is an integrity aid, not independently authenticated proof or durable storage.",
    no_external_send: true,
    ...overrides,
  };
}

test("history consumer uses one exact owner-gated GET and renders only source-linked metadata", async () => {
  await loadComponent();
  const requests = [];
  const outcome = await submitProtectorTwinHistory(assertionID, async (url, options) => {
    requests.push({ url, options });
    return new Response(JSON.stringify(historyResult()), { status: 200, headers: { "Content-Type": "application/json" } });
  });

  assert.equal(outcome.status, "ready");
  assert.equal(requests.length, 1);
  assert.equal(requests[0].url, "/api/v1/twin/assertions/assertion-synthetic-4/history");
  assert.equal(protectorTwinHistoryURL("assertion / one"), "/api/v1/twin/assertions/assertion%20%2F%20one/history");
  assert.equal(requests[0].options.method, "GET");
  assert.equal(requests[0].options.credentials, "same-origin");
  assert.equal(requests[0].options.cache, "no-store");
  assert.deepEqual(requests[0].options.headers, { Accept: "application/json" });
  assert.equal(requests[0].options.body, undefined);

  const html = renderToStaticMarkup(createElement(ProtectorTwinHistoryReadout, { result: outcome.result }));
  assert.match(html, /Source-linked session history/);
  assert.match(html, /source-synthetic-3/);
  assert.match(html, /source\.imported/);
  assert.match(html, /assertion\.retracted/);
  assert.match(html, /not recovered after restart/);
  assert.match(html, /not authenticated proof/);
  assert.doesNotMatch(html, /USD 400|monthly cap|quoted private passage/i);
});

test("history consumer refuses mismatched assertion, malformed event order, and contradicted boundaries", async () => {
  await loadComponent();
  const cases = [
    ["mismatched assertion", { ...historyResult(), assertion: { ...historyResult().assertion, assertion_id: "assertion-synthetic-other" } }],
    ["reordered events", { ...historyResult(), history_events: historyResult().history_events.slice().reverse() }],
    ["durable claim", { ...historyResult(), data_boundary: "durable_vault" }],
    ["external send claim", { ...historyResult(), no_external_send: false }],
    ["unexpected source body", { ...historyResult(), source_text: "synthetic private passage" }],
  ];
  for (const [label, payload] of cases) {
    const outcome = await submitProtectorTwinHistory(assertionID, async () => new Response(JSON.stringify(payload), { status: 200 }));
    assert.equal(outcome.status, "blocked", label);
  }
  const invalidID = await submitProtectorTwinHistory(" assertion-synthetic-4", async () => {
    assert.fail("invalid exact ID must not make a request");
  });
  assert.equal(invalidID.status, "blocked");
});

test("history consumer separates owner denial, unavailable store, and malformed or failed responses", async () => {
  await loadComponent();
  for (const [status, want, pattern] of [
    [401, "blocked", /Owner verification/],
    [403, "blocked", /Owner verification/],
    [409, "blocked", /validation blocked/],
    [404, "unavailable", /unavailable in the current process session/],
    [503, "unavailable", /unavailable in the current process session/],
  ]) {
    const outcome = await submitProtectorTwinHistory(assertionID, async () => new Response("{}", { status }));
    assert.equal(outcome.status, want, `HTTP ${status}`);
    assert.match(outcome.message, pattern, `HTTP ${status}`);
  }
  const malformedJSON = await submitProtectorTwinHistory(assertionID, async () => new Response("not-json", { status: 200 }));
  assert.equal(malformedJSON.status, "error");
  const failed = await submitProtectorTwinHistory(assertionID, async () => { throw new Error("synthetic local service failure"); });
  assert.equal(failed.status, "error");
  const html = renderToStaticMarkup(createElement(ProtectorTwinHistoryPanel, { assertionID: null }));
  assert.match(html, /Select one exact assertion/);
  assert.match(html, /protected persistence and deletion remain unqualified/);
  assert.match(html, /Owner-gated read/);
  assert.doesNotMatch(html, /Owner verified/);
});
