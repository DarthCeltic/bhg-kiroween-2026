import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let actionModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    server: { middlewareMode: true },
    appType: "custom",
  });
  actionModule = await vite.ssrLoadModule("/src/components/DecisionClassificationWakeAction.tsx");
});

after(async () => {
  await vite?.close();
});

function render(props) {
  return renderToStaticMarkup(React.createElement(actionModule.DecisionClassificationWakeAction, props));
}

test("fixed-choice review is offered only for queued wake events with body content", () => {
  assert.equal(actionModule.shouldOfferDecisionClassification({ eventKind: "agreement.amended", hasText: true, referenceOnly: false, queued: true }), true);
  assert.equal(actionModule.shouldOfferDecisionClassification({ eventKind: "email.message.received", hasText: true, referenceOnly: false, queued: true }), true);
  assert.equal(actionModule.shouldOfferDecisionClassification({ eventKind: "source.imported", hasText: true, referenceOnly: false, queued: true }), true);
  assert.equal(actionModule.shouldOfferDecisionClassification({ eventKind: "agreement.amended", hasText: false, referenceOnly: false, queued: true }), false);
  assert.equal(actionModule.shouldOfferDecisionClassification({ eventKind: "source.snapshot_comparison.changed", hasText: true, referenceOnly: false, queued: true }), false);
  assert.equal(actionModule.shouldOfferDecisionClassification({ eventKind: "agreement.amended", hasText: true, referenceOnly: true, queued: true }), false);
  assert.equal(actionModule.shouldOfferDecisionClassification({ eventKind: "agreement.amended", hasText: true, referenceOnly: false, queued: false }), false);
  assert.equal(actionModule.shouldOfferDecisionClassification({ eventKind: "   ", hasText: true, referenceOnly: false, queued: true }), false);
});

test("wake action renders a deliberate closed-by-default review button without loading a model", () => {
  const markup = render({ wakeID: "wake_synthetic_01", eventKind: "agreement.amended", hasText: true, referenceOnly: false, queued: true });
  assert.match(markup, /Review for agreement change/);
  assert.match(markup, /aria-expanded="false"/);
  assert.doesNotMatch(markup, /Exact local decision classification/);
  assert.doesNotMatch(markup, /Creating a process-session grant/);
});

test("reference-only and nonqueued wake actions render no review control", () => {
  assert.equal(render({ wakeID: "wake_synthetic_01", eventKind: "source.snapshot_comparison.changed", hasText: true, referenceOnly: true, queued: true }), "");
  assert.equal(render({ wakeID: "wake_synthetic_01", eventKind: "agreement.amended", hasText: false, referenceOnly: false, queued: true }), "");
  assert.equal(render({ wakeID: "wake_synthetic_01", eventKind: "agreement.amended", hasText: true, referenceOnly: false, queued: false }), "");
});
