import assert from "node:assert/strict";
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
  panelModule = await vite.ssrLoadModule("/src/components/WatchSessionRegistryPanel.tsx");
});

after(async () => { await vite?.close(); });

test("first render explains the session-only, imported-snapshot boundary", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.WatchSessionRegistryPanel, {
    sources: [],
    onReviewVersions: () => {},
  }));
  assert.match(html, /F19 · MANUAL SNAPSHOT REGISTRY/);
  assert.match(html, /already imported into this BHG session/);
  assert.match(html, /does not fetch a URL, run on a schedule, or inspect document meaning/);
  assert.match(html, /Register imported snapshot/);
  assert.match(html, /Loading this session’s Watch entries/);
});

test("Watch panel status makes queued wake count and no-execution boundary visible", () => {
  const queued = renderToStaticMarkup(React.createElement(panelModule.WatchWakeQueueStatus, { status: "queued", queuedWakeCount: 2 }));
  assert.match(queued, /2 exact-change wake requests queued/);
  assert.match(queued, /This does not start an agent/);
  assert.match(queued, /role="status"/);

  const noSubscribers = renderToStaticMarkup(React.createElement(panelModule.WatchWakeQueueStatus, { status: "no_subscribers", queuedWakeCount: 0 }));
  assert.match(noSubscribers, /No profile is opted into watch\.source\.changed/);
  assert.match(noSubscribers, /no wake was created/);
});
test("source list shows exact digests but never renders imported source text", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.WatchSessionRegistryPanel, {
    sources: [{ id: "src-synthetic-1", filename: "synthetic-agreement.txt", byte_length: 42, sha256: "a".repeat(64), created_at: "2026-11-04T12:00:00Z" }],
    onReviewVersions: () => {},
  }));
  assert.match(html, /synthetic-agreement\.txt/);
  assert.match(html, /aaaaaaaaaaaa/);
  assert.doesNotMatch(html, /private source contents/);
});

test("paused and revoked Watch states block new source reads in the UI", () => {
  assert.equal(panelModule.watchCanRecordVersion("active"), true);
  assert.equal(panelModule.watchCanRecordVersion("paused"), false);
  assert.equal(panelModule.watchCanRecordVersion("revoked"), false);
  const paused = renderToStaticMarkup(React.createElement(panelModule.WatchIntakeStatus, { state: "paused" }));
  const revoked = renderToStaticMarkup(React.createElement(panelModule.WatchIntakeStatus, { state: "revoked" }));
  const active = renderToStaticMarkup(React.createElement(panelModule.WatchIntakeStatus, { state: "active" }));
  assert.match(paused, /No imported source is read until this Watch entry is resumed/);
  assert.match(revoked, /Future source reads are permanently blocked/);
  assert.equal(active, "");
});
