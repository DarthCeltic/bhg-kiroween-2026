import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panelModule;
let fixtureModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/src/components/CatalystInventoryPanel.tsx");
  fixtureModule = await vite.ssrLoadModule("/src/components/catalyst-inventory-synthetic-fixture.ts");
});

after(async () => {
  await vite?.close();
});

function response(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

function sha256(value) {
  return createHash("sha256").update(value).digest("hex");
}

test("original synthetic observations use the strict four-field record contract", () => {
  const [firstText, secondText] = fixtureModule.SYNTHETIC_CATALYST_INVENTORY_RECORD_TEXTS;
  const first = fixtureModule.parseCatalystInventoryRecordText(firstText);
  const second = fixtureModule.parseCatalystInventoryRecordText(secondText);
  const comparison = fixtureModule.compareCatalystInventoryObservations(first, second);
  assert.deepEqual(Object.keys(first).sort(), ["family", "observedAt", "softwareVersion", "sourceScope"]);
  assert.equal(comparison.contentStatus, "changed");
  assert.deepEqual(comparison.changedFields, ["softwareVersion", "observedAt"]);
  assert.equal(first.sourceScope, fixtureModule.CATALYST_INVENTORY_SOURCE_SCOPE);
  assert.equal(fixtureModule.CATALYST_INVENTORY_OPERATION, "GET /dna/intent/api/v1/network-device?limit=1");

  const serialized = JSON.stringify([first, second]);
  assert.doesNotMatch(serialized, /serial|hostname|management.?ip|mac.?address|device.?id|credential|token|raw.?response/i);
});

test("a different test-time version pair uses the normal session import and comparison endpoints", async () => {
  const [baseA, baseB] = fixtureModule.SYNTHETIC_CATALYST_INVENTORY_RECORD_TEXTS;
  const recordA = JSON.parse(baseA);
  const recordB = JSON.parse(baseB);
  recordA.softwareVersion = "17.10.1";
  recordA.observedAt = "2026-11-15T09:00:00Z";
  recordB.softwareVersion = "17.11.2";
  recordB.observedAt = "2026-11-15T10:00:00Z";
  const texts = [JSON.stringify(recordA), JSON.stringify(recordB)];
  const calls = [];
  const sources = [];
  const fetcher = async (url, init = {}) => {
    calls.push({ url, init });
    if (url === "/api/v1/sources") {
      const sourceText = init.body;
      const revision = sources.length === 0 ? "a" : "b";
      const source = {
        id: `src_synthetic_${revision}`,
        filename: `catalyst-inventory-synthetic-${revision}.md`,
        content_type: "text/markdown",
        byte_length: new TextEncoder().encode(sourceText).byteLength,
        sha256: sha256(sourceText),
      };
      sources.push({ source, text: sourceText });
      return response(source, 201);
    }
    if (url.includes("/compare/")) return response({ content_status: "changed" });
    const source = sources.find((entry) => url === `/api/v1/sources/${entry.source.id}`);
    return source ? response(source) : response({ error: "missing" }, 404);
  };

  const result = await fixtureModule.importCatalystInventoryPair(texts, fetcher);
  assert.deepEqual(result.comparison.changedFields, ["softwareVersion", "observedAt"]);
  assert.deepEqual(result.observations.map((item) => item.softwareVersion), ["17.10.1", "17.11.2"]);
  assert.equal(calls.filter((call) => call.url === "/api/v1/sources").length, 2);
  assert.match(calls[0].url, /^\/api\/v1\/sources$/);
  assert.equal(calls[0].init.headers["Content-Type"], "text/markdown; charset=utf-8");
  assert.equal(calls[0].init.headers["X-BHG-Filename"], "catalyst-inventory-synthetic-a.md");
  assert.equal(calls[0].init.body, result.observations[0].sourceText);
  assert.doesNotMatch(calls[0].init.body, /17\.9\.4a|17\.12\.4|device.?id|serial/i);
  assert.match(calls.find((call) => call.url.includes("/compare/"))?.url ?? "", /src_synthetic_a\/compare\/src_synthetic_b/);
  assert.match(result.observations[0].sourceText, /Product family \(family\): Switches and Hubs/);
  assert.match(result.observations[0].sourceText, /Software version \(softwareVersion\): 17\.10\.1/);
});

test("malformed, duplicate-key, oversized, or extra-field input is rejected before import", async () => {
  const parse = fixtureModule.parseCatalystInventoryRecordText;
  const [sample] = fixtureModule.SYNTHETIC_CATALYST_INVENTORY_RECORD_TEXTS;
  const value = JSON.parse(sample);
  assert.throws(() => parse("{"), /valid UTF-8 JSON/);
  assert.throws(() => parse(sample.replace('"family": "Switches and Hubs",', '"family": "Switches and Hubs", "family": "Other",')), /repeats a field/);
  assert.throws(() => parse(JSON.stringify({ ...value, serialNumber: "synthetic" })), /only family/);
  assert.throws(() => parse(JSON.stringify({ ...value, observedAt: "2026-02-30T10:00:00Z" })), /invalid family/);
  assert.throws(() => parse(JSON.stringify({ ...value, sourceScope: "GET /dna/intent/api/v1/network-device" })), /invalid family/);
  assert.throws(() => parse(" ".repeat(fixtureModule.CATALYST_RECORD_MAX_BYTES + 1)), /4 KiB/);

  let calls = 0;
  await assert.rejects(() => fixtureModule.importCatalystInventoryPair([sample, "{}"], async () => { calls += 1; return response({}); }), /only family/);
  assert.equal(calls, 0, "both records are validated before the normal import contract is called");
});

function catalystReadResult(projected = true, observedAt = "2026-11-15T09:00:00Z") {
  const observations = projected ? [{
    family: "Routers",
    softwareVersion: "17.9.4a",
    observedAt,
    sourceScope: fixtureModule.CATALYST_INVENTORY_SOURCE_SCOPE,
  }] : [];
  return {
    observations,
    receipt: {
      contract_version: "bhg.catalyst-center.inventory-read.v1",
      provider: "cisco-catalyst-center-always-on",
      documented_api_version: "2.3.7.6",
      provider_response_version: "1",
      provider_operation: fixtureModule.CATALYST_INVENTORY_OPERATION,
      citation_url: fixtureModule.CATALYST_INVENTORY_CITATION_URL,
      observed_at: observedAt,
      projection_fields: ["family", "softwareVersion"],
      result_sha256: (projected ? "a" : "b").repeat(64),
      inventory_read_requests: 1,
      projected_observations: observations.length,
      read_only: true,
      provider_writes_attempted: false,
      credentials_retained: false,
      raw_response_retained: false,
    },
  };
}

test("one live BHG observation is imported and read back without comparing different devices", async () => {
  const calls = [];
  let stored;
  const fetcher = async (url, init = {}) => {
    calls.push({ url, init });
    if (url === "/api/v1/sources") {
      stored = init.body;
      const source = {
        id: "src_live_a",
        filename: "catalyst-inventory-live-a.md",
        content_type: "text/markdown",
        byte_length: new TextEncoder().encode(stored).byteLength,
        sha256: sha256(stored),
      };
      return response(source, 201);
    }
    if (url === "/api/v1/sources/src_live_a") return response({ source: {
      id: "src_live_a",
      filename: "catalyst-inventory-live-a.md",
      content_type: "text/markdown",
      byte_length: new TextEncoder().encode(stored).byteLength,
      sha256: sha256(stored),
    }, text: stored });
    return response({ error: "unexpected route" }, 404);
  };

  const result = await fixtureModule.importLiveCatalystInventoryResult(catalystReadResult(), fetcher);
  assert.equal(result.observation.family, "Routers");
  assert.equal(result.observation.softwareVersion, "17.9.4a");
  assert.equal(result.observation.origin, "live");
  assert.equal(result.receipt.documented_api_version, "2.3.7.6");
  assert.equal(result.receipt.provider_response_version, "1");
  assert.deepEqual(calls.map((call) => call.url), ["/api/v1/sources", "/api/v1/sources/src_live_a"]);
  assert.match(stored, /direct read by BHG from Cisco Catalyst Center Always On/);
  assert.match(stored, /Provider response version field: 1/);
  assert.doesNotMatch(stored, /device.?id|hostname|serial|management.?ip|password|token|raw.?response/i);
});

test("an empty live inventory is an honest zero-record receipt with no source import", async () => {
  let calls = 0;
  const result = await fixtureModule.importLiveCatalystInventoryResult(catalystReadResult(false), async () => {
    calls += 1;
    return response({});
  });
  assert.equal(result.observation, null);
  assert.equal(result.receipt.projected_observations, 0);
  assert.equal(calls, 0);
});

test("an authentication-phase TLS failure says credentials and inventory were not sent", () => {
  const message = panelModule.catalystCenterReadFailureMessage(502, {
    error: "BHG could not verify Cisco's TLS certificate before authentication; no credentials or inventory request were sent",
  });
  assert.match(message, /could not verify Cisco's TLS certificate/);
  assert.match(message, /No credentials or inventory request were sent/);
  assert.match(message, /check the connection and certificate/);
  assert.doesNotMatch(message, /x509|certificate chain|hostname|private key/i);
});

test("an inventory-phase TLS failure says authentication already sent credentials", () => {
  const message = panelModule.catalystCenterReadFailureMessage(502, {
    error: "BHG could not verify TLS for the inventory read. Cisco authentication already succeeded and received the credentials; the inventory request was not sent over the unverified connection",
  });
  assert.match(message, /authenticated with Cisco/u);
  assert.match(message, /Credentials were already sent in the preceding authentication step/u);
  assert.match(message, /inventory request was not sent over the unverified connection/u);
  assert.doesNotMatch(message, /No credentials were sent/u);
});

test("a later empty live read keeps its own receipt separate from the last good observation", () => {
  const initial = { loadState: "idle", lastGood: null, lastGoodLive: null, latestLiveRead: null, message: "" };
  const record = fixtureModule.parseCatalystInventoryRecordText(fixtureModule.SYNTHETIC_CATALYST_INVENTORY_RECORD_TEXTS[0]);
  const observationA = {
    ...record,
    revision: "A",
    origin: "live",
    apiVersion: fixtureModule.CATALYST_INVENTORY_API_VERSION,
    operation: fixtureModule.CATALYST_INVENTORY_OPERATION,
    citationURL: fixtureModule.CATALYST_INVENTORY_CITATION_URL,
    schemaVersion: fixtureModule.CATALYST_INVENTORY_SCHEMA_VERSION,
    source: { id: "src_live_a", filename: "a.md", byte_length: 1, sha256: "1".repeat(64) },
    sourceText: "synthetic observation A",
  };
  const readA = { observation: observationA, receipt: catalystReadResult(true, "2026-11-15T09:00:00Z").receipt };
  const emptyReadB = { observation: null, receipt: catalystReadResult(false, "2026-11-15T10:00:00Z").receipt };
  const afterA = panelModule.preserveCatalystLastGood(initial, { state: "ready", liveRead: readA });
  const afterEmptyB = panelModule.preserveCatalystLastGood(afterA, { state: "ready", liveRead: emptyReadB });
  assert.equal(afterEmptyB.lastGoodLive.observation, observationA);
  assert.equal(afterEmptyB.lastGoodLive.receipt.observed_at, "2026-11-15T09:00:00Z");
  assert.equal(afterEmptyB.lastGoodLive.receipt.result_sha256, "a".repeat(64));
  assert.equal(afterEmptyB.latestLiveRead.observation, null);
  assert.equal(afterEmptyB.latestLiveRead.receipt.observed_at, "2026-11-15T10:00:00Z");
  assert.equal(afterEmptyB.latestLiveRead.receipt.result_sha256, "b".repeat(64));

  const denied = panelModule.preserveCatalystLastGood(afterEmptyB, { state: "denied", message: "owner gate" });
  assert.equal(denied.lastGoodLive.receipt.result_sha256, "a".repeat(64));
  assert.equal(denied.latestLiveRead.receipt.result_sha256, "b".repeat(64));
  assert.match(panelModule.catalystSampleStatusMessage("denied"), /last good source result remains available/);
});

test("failure attempts preserve the previous last-good pair without retry", () => {
  const initial = { loadState: "idle", lastGood: null, lastGoodLive: null, latestLiveRead: null, message: "" };
  const [aText, bText] = fixtureModule.SYNTHETIC_CATALYST_INVENTORY_RECORD_TEXTS;
  const a = fixtureModule.parseCatalystInventoryRecordText(aText);
  const b = fixtureModule.parseCatalystInventoryRecordText(bText);
  const pair = {
    observations: [
      { ...a, revision: "A", apiVersion: fixtureModule.CATALYST_INVENTORY_API_VERSION, operation: fixtureModule.CATALYST_INVENTORY_OPERATION,
        citationURL: fixtureModule.CATALYST_INVENTORY_CITATION_URL, schemaVersion: fixtureModule.CATALYST_INVENTORY_SCHEMA_VERSION,
        source: { id: "src_a", filename: "a.md", byte_length: 1, sha256: "a".repeat(64) }, sourceText: "A" },
      { ...b, revision: "B", apiVersion: fixtureModule.CATALYST_INVENTORY_API_VERSION, operation: fixtureModule.CATALYST_INVENTORY_OPERATION,
        citationURL: fixtureModule.CATALYST_INVENTORY_CITATION_URL, schemaVersion: fixtureModule.CATALYST_INVENTORY_SCHEMA_VERSION,
        source: { id: "src_b", filename: "b.md", byte_length: 1, sha256: "b".repeat(64) }, sourceText: "B" },
    ],
    comparison: { contentStatus: "changed", changedFields: ["softwareVersion"] },
  };
  const ready = panelModule.preserveCatalystLastGood(initial, { state: "ready", pair });
  const denied = panelModule.preserveCatalystLastGood(ready, { state: "denied", message: "owner gate" });
  const disconnected = panelModule.preserveCatalystLastGood(denied, { state: "disconnected", message: "offline" });
  assert.equal(denied.lastGood, pair);
  assert.equal(disconnected.lastGood, pair);
  assert.match(panelModule.catalystSampleStatusMessage("denied"), /last good source result remains available/);
  assert.match(panelModule.catalystSampleStatusMessage("disconnected"), /no automatic retry/);
});

test("the Watch panel exposes owner-selected files and an explicit synthetic import, without local persistence", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Catalyst Center inventory/);
  assert.match(html, /SYNTHETIC · NOT LIVE/);
  assert.match(html, /Read once through BHG/);
  assert.match(html, /at most one record/);
  assert.match(html, /Choose two JSON records/);
  assert.match(html, /Import original synthetic pair/);
  assert.match(html, /I selected original synthetic records/);
  assert.match(html, /normal BHG session evidence store/);
  assert.match(html, /family, softwareVersion, observedAt, and sourceScope/);
  assert.match(html, /No live inventory observation has been successfully imported in this session/);

  const source = readFileSync(new URL("./CatalystInventoryPanel.tsx", import.meta.url), "utf8");
  assert.doesNotMatch(source, /localStorage|sessionStorage|XMLHttpRequest|WebSocket/);
  assert.match(source, /importCatalystInventoryPair\(texts\)/);
  assert.match(source, /liveReceipt=\{panel\.lastGoodLive\.receipt\}/);
  assert.match(source, /panel\.latestLiveRead\.receipt\.result_sha256/);
});
