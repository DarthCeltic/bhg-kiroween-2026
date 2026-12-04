import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let workspace;

before(async () => {
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent", server: { middlewareMode: true, ws: false } });
  workspace = await vite.ssrLoadModule("/src/components/FamilyScopeReviewWorkspace.tsx");
});

after(async () => {
  await vite?.close();
});

test("renders a visible synthetic two-compartment scope without network or grant actions", () => {
  const originalFetch = globalThis.fetch;
  let fetchCalls = 0;
  globalThis.fetch = async () => {
    fetchCalls += 1;
    throw new Error("The family scope preview must not fetch.");
  };
  try {
    const html = renderToStaticMarkup(React.createElement(workspace.FamilyScopeReviewWorkspace));
    assert.equal(fetchCalls, 0);
    assert.match(html, /F22[^<]*SYNTHETIC EXAMPLE/);
    assert.match(html, /Review one exact family-sharing scope/);
    assert.match(html, /adult-demo-owner/);
    assert.match(html, /device-demo-owner/);
    assert.match(html, /comp-demo-owner/);
    assert.match(html, /adult-demo-recipient/);
    assert.match(html, /device-demo-recipient/);
    assert.match(html, /comp-demo-recipient/);
    assert.match(html, /item-synthetic-payment-term/);
    assert.match(html, /v1 \| a{64}/);
    assert.match(html, /Review one synthetic source citation for possible recipient access/);
    assert.match(html, /source\.citation, assertion\.value/);
    assert.match(html, /2099-11-07T12:30:00\.000Z/);
    assert.match(html, /Identity, separate authentication, current authority, trusted time, compartment isolation, and storage readback are not verified here/);
    assert.match(html, /Participant identity and permissions are synthetic and unverified/);
    assert.match(html, /digest below is a synthetic format example; it is not recomputed against an item body/);
    assert.match(html, /makes no family-sharing API calls and never opens an invitation, approves access, or creates a grant/);
    assert.match(html, /never displays the item body/);
    assert.match(html, /Scope fields are present for review/);
    assert.match(html, /Grant duration policy is unresolved/);
    assert.doesNotMatch(html, /Payment is due|<button|<form|access granted|grant created/i);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("Workbench exposes the scope review card and mounts its dedicated panel", async () => {
  const source = await readFile(new URL("../Workbench.tsx", import.meta.url), "utf8");
  assert.match(source, /setActivePanel\("family-scope"\)/);
  assert.match(source, /activePanel === "family-scope" && <FamilyScopeReviewWorkspace \/>/);
  assert.match(source, /Family scope review/);
  assert.match(source, /no sharing occurs/);
});

test("Watch renders the bounded F20 coverage note with its own scan metadata", async () => {
  const source = await readFile(new URL("../Workbench.tsx", import.meta.url), "utf8");
  assert.match(source, /import \{ SourceImpactCoverageNote \} from "\.\/components\/SourceImpactCoverageNote"/);
  assert.match(source, /coverage: \{/);
  assert.match(source, /<SourceImpactCoverageNote coverage=\{currentWatchImpact\.coverage\} \/>/);
  assert.match(source, /family-scope.*FamilyScopeReviewWorkspace/s);
});
