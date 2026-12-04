import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let previewModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  previewModule = await vite.ssrLoadModule("/src/SyntheticPaperlessPreview.tsx");
});

after(async () => {
  await vite?.close();
});

test("synthetic document flow requires V1 before V2 and stales only its dependent approval", () => {
  const advance = previewModule.advanceSyntheticPaperlessPreview;
  let state = previewModule.initialSyntheticPaperlessPreview();
  assert.equal(advance(state, "IMPORT_V1"), state);
  state = advance(state, "OPEN_FIXTURE");
  state = advance(state, "REVIEW_V1");
  state = advance(state, "IMPORT_V1");
  assert.deepEqual(state.importedVersions, ["v1"]);
  assert.equal(state.dependentApproval, "current");
  state = advance(state, "REVIEW_V2");
  state = advance(state, "IMPORT_V2");
  assert.deepEqual(state.importedVersions, ["v1", "v2"]);
  assert.equal(state.dependentApproval, "stale");
  assert.equal(state.unrelatedApproval, "current");
});

test("disconnect retains page-memory examples and reset clears them", () => {
  const advance = previewModule.advanceSyntheticPaperlessPreview;
  let state = previewModule.initialSyntheticPaperlessPreview();
  for (const action of ["OPEN_FIXTURE", "REVIEW_V1", "IMPORT_V1", "REVIEW_V2", "IMPORT_V2", "DISCONNECT"]) {
    state = advance(state, action);
  }
  assert.equal(state.connected, false);
  assert.equal(state.step, "disconnected");
  assert.deepEqual(state.importedVersions, ["v1", "v2"]);
  assert.equal(state.dependentApproval, "stale");
  state = advance(state, "RESET");
  assert.deepEqual(state, previewModule.initialSyntheticPaperlessPreview());
});

test("the V2 screen shows its exact synthetic passage and makes no network calls", () => {
  const { advanceSyntheticPaperlessPreview: advance, initialSyntheticPaperlessPreview: initial } = previewModule;
  let state = initial();
  for (const action of ["OPEN_FIXTURE", "REVIEW_V1", "IMPORT_V1", "REVIEW_V2"]) state = advance(state, action);
  const html = renderToStaticMarkup(React.createElement(previewModule.default, { state, onAction() {} }));
  const fixture = previewModule.syntheticPaperlessFixture;
  assert.ok(html.includes(fixture.versions.v2.sourceText));
  assert.ok(html.includes(fixture.versions.v2.quote));
  assert.match(html, /UNTRUSTED SYNTHETIC SOURCE/);
  assert.match(html, /does not approve an external action/);

  const source = readFileSync(new URL("./SyntheticPaperlessPreview.tsx", import.meta.url), "utf8");
  assert.doesNotMatch(source, /\bfetch\s*\(|requestJSON|XMLHttpRequest|WebSocket/);
});
