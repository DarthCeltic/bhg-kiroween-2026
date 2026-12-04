import assert from "node:assert/strict";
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
  previewModule = await vite.ssrLoadModule("/src/SyntheticEvidencePreview.tsx");
});

after(async () => {
  await vite?.close();
});

test("synthetic evidence preview advances only in order and resets", () => {
  const advance = previewModule.advanceSyntheticEvidencePreview;
  assert.equal(advance("intro", "REVIEW_PROPOSAL"), "intro");
  assert.equal(advance("intro", "OPEN_SOURCE"), "source");
  assert.equal(advance("source", "ACCEPT_PREVIEW_ITEM"), "source");
  assert.equal(advance("source", "REVIEW_PROPOSAL"), "review");
  assert.equal(advance("review", "ACCEPT_PREVIEW_ITEM"), "saved");
  assert.equal(advance("saved", "RESET"), "intro");
});

test("source and proposal screens show the same passage and synthetic provenance", () => {
  const Component = previewModule.default;
  const { syntheticAgreementFixture: fixture } = previewModule;
  const sourceHTML = renderToStaticMarkup(React.createElement(Component, { step: "source", onAction() {} }));
  const reviewHTML = renderToStaticMarkup(React.createElement(Component, { step: "review", onAction() {} }));

  assert.match(sourceHTML, new RegExp(fixture.sourceRef.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
  assert.match(sourceHTML, new RegExp(fixture.quote.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
  assert.match(reviewHTML, new RegExp(fixture.quote.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
  assert.match(reviewHTML, /NO MODEL RUN/);
});

test("accepted preview item remains explicitly page-memory-only", () => {
  const Component = previewModule.default;
  const html = renderToStaticMarkup(React.createElement(Component, { step: "saved", onAction() {} }));
  assert.match(html, /Accepted in page memory only/);
  assert.match(html, /Reloading this page clears the item/);
  assert.match(html, /fixture:\/\/agreement\/willow-studio-001/);
});
