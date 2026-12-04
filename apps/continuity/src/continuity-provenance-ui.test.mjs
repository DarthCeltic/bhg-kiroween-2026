import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let referenceModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  referenceModule = await vite.ssrLoadModule("/src/ContinuityProvenanceReference.tsx");
});

after(async () => {
  await vite?.close();
});

const provenance = {
  source_id: "synth-source-001",
  source_kind: "synthetic",
  source_ref: "synth-source-ref-001",
  message_ref: "synth-message-ref-001",
  source_sha256: "a".repeat(64),
  message_sha256: "d".repeat(64),
  start_byte: 12,
  end_byte: 39,
  quote_sha256: "b".repeat(64),
  capture_mode: "model_reviewed",
  review_state: "owner_corrected",
  model_name: "synthetic-model owner@example.invalid",
  model_digest: "c".repeat(64),
  model_qualification_status: "not_qualified",
  source_body: "SOURCE_MESSAGE_BODY_MUST_NOT_RENDER",
  quote_text: "SOURCE_QUOTE_MUST_NOT_RENDER",
};

test("details and history provenance display only recorded references, digests, offsets, and review labels", () => {
  const html = renderToStaticMarkup(React.createElement(referenceModule.ContinuityProvenanceReference, { provenance }));
  for (const value of [
    "synth-source-001",
    "synth-source-ref-001",
    "synth-message-ref-001",
    "Source SHA-256",
    "Message SHA-256",
    "12–39 (end exclusive)",
    "Selected passage SHA-256",
    "model_reviewed",
    "owner_corrected",
    "synthetic-model owner@example.invalid",
    "not_qualified",
  ]) assert.ok(html.includes(value), `provenance display omitted ${value}`);
  assert.match(html, /not prove source authenticity, model correctness, or durable retention/);
  assert.doesNotMatch(html, /SOURCE_MESSAGE_BODY_MUST_NOT_RENDER|SOURCE_QUOTE_MUST_NOT_RENDER/);
});

test("preview provenance applies the selected contact masking and makes current-packet inclusion explicit", () => {
  const html = renderToStaticMarkup(React.createElement(referenceModule.ContinuityProvenanceReference, {
    provenance,
    maskContact: true,
    expanded: true,
  }));
  assert.match(html, /SOURCE AND MODEL REFERENCE METADATA · INCLUDED/);
  assert.match(html, /synthetic-model \[email removed\]/);
  assert.match(html, /not prove source authenticity, model correctness, or durable retention/);
  assert.doesNotMatch(html, /owner@example\.invalid|SOURCE_MESSAGE_BODY_MUST_NOT_RENDER|SOURCE_QUOTE_MUST_NOT_RENDER/);
});

test("unlinked current versions display an explicit absence instead of inheriting an earlier version", () => {
  const html = renderToStaticMarkup(React.createElement(referenceModule.ContinuityProvenanceReference, { provenance: undefined }));
  assert.match(html, /No source or model reference metadata is recorded for this version/);
  assert.match(html, /not prove source authenticity/);
  assert.doesNotMatch(html, /synth-source-001|owner@example\.invalid/);
});
