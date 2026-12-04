import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { buildContinuityPreviewPacket } from "./continuity-packet.ts";
import { MAX_CONTINUITY_IMPORT_BYTES, parseContinuityPreviewPacketJSON, readContinuityPreviewPacketFile } from "./continuity-packet-import.ts";

let vite;
let importModule;

before(async () => {
  vite = await (await import("vite")).createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  importModule = await vite.ssrLoadModule("/src/ContinuityPacketImportPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function syntheticPacket() {
  const sourceBodyMarker = "SOURCE_BODY_MUST_NEVER_APPEAR_IN_PREVIEW";
  const packet = buildContinuityPreviewPacket([{
    id: "ctx_synthetic_ui_001",
    kind: "plan",
    versions: [{
      number: 3,
      title: "Synthetic UI packet title",
      body: "Synthetic owner wording shown as untrusted text. <script>alert(1)</script>",
      topic: "Synthetic topic",
      validFrom: "2026-11-01",
      validUntil: "",
      savedAt: Date.parse("2026-11-01T12:00:00.000Z"),
      provenance: {
        source_id: "synth-ui-source-001",
        source_kind: "synthetic",
        source_ref: "synth-ui-ref-001",
        message_ref: "synth-ui-message-001",
        source_sha256: "a".repeat(64),
        message_sha256: "d".repeat(64),
        start_byte: 4,
        end_byte: 20,
        quote_sha256: "b".repeat(64),
        capture_mode: "owner_selected",
        review_state: "owner_reviewed",
        source_body: sourceBodyMarker,
      },
    }],
  }], false, new Date("2026-11-02T12:00:00.000Z"));
  return parseContinuityPreviewPacketJSON(JSON.stringify(packet));
}

test("local inspector renders file controls, local-only boundaries, and the untrusted current wording", () => {
  const html = renderToStaticMarkup(React.createElement(importModule.ContinuityPacketImportReview, {
    packet: syntheticPacket(), error: "", loading: false,
    onFileChange() {}, onClear() {}, onClose() {},
  }));
  for (const expected of [
    'type="file"',
    'accept=".json,application/json"',
    "Choose a Continuity preview JSON file",
    "not sent to BHG or another service",
    "not saved",
    "Closing this inspector clears the preview",
    "UNTRUSTED IMPORT · INSPECTION ONLY",
    "Untrusted item ID",
    "Untrusted title",
    "Untrusted topic",
    "Untrusted packet origin",
    "Untrusted reference redaction",
    "Untrusted saved at",
    "UNTRUSTED CURRENT WORDING",
    "Synthetic owner wording shown as untrusted text.",
    "&lt;script&gt;alert(1)&lt;/script&gt;",
    "UNTRUSTED REFERENCE METADATA",
    "synth-ui-ref-001",
    "not prove source authenticity, model correctness, or durable retention",
    "Source and message bodies, raw source bytes, credentials, grants",
    "Clear preview",
    "Close inspection",
  ]) assert.ok(html.includes(expected), `rendered inspector omitted ${expected}`);
  assert.doesNotMatch(html, /SOURCE_BODY_MUST_NEVER_APPEAR_IN_PREVIEW/);
  assert.doesNotMatch(html, /<script|dangerouslySetInnerHTML/iu);
});

test("malformed import state renders a recoverable error and no previous packet content", () => {
  const html = renderToStaticMarkup(React.createElement(importModule.ContinuityPacketImportReview, {
    packet: null,
    error: "File is malformed or truncated. Choose a complete Continuity preview packet.",
    loading: false,
    onFileChange() {}, onClear() {}, onClose() {},
  }));
  assert.match(html, /role="alert"/u);
  assert.match(html, /Packet not opened/u);
  assert.match(html, /Choose another file or close this inspector/u);
  assert.match(html, /Existing Continuity data was not changed/u);
  assert.match(html, /Choose a Continuity preview JSON file/u);
  assert.match(html, /Close inspection/u);
  assert.doesNotMatch(html, /Synthetic UI packet title|SOURCE_BODY_MUST_NEVER_APPEAR_IN_PREVIEW/u);
});

test("truncated, oversized, unsupported-version and unknown-field errors all render retry controls", async () => {
  const unsupported = syntheticPacket();
  unsupported.format = "bhg.continuity.preview.v3";
  const unknownField = syntheticPacket();
  unknownField.unexpected = "SYNTHETIC_UNKNOWN_VALUE";
  const cases = [
    () => parseContinuityPreviewPacketJSON("{"),
    () => parseContinuityPreviewPacketJSON(JSON.stringify(unsupported)),
    () => parseContinuityPreviewPacketJSON(JSON.stringify(unknownField)),
  ];
  const messages = [];
  for (const parse of cases) {
    try { parse(); } catch (error) { messages.push(error.message); }
  }
  await assert.rejects(readContinuityPreviewPacketFile({
    size: MAX_CONTINUITY_IMPORT_BYTES + 1,
    arrayBuffer: async () => new ArrayBuffer(0),
  }), (error) => { messages.push(error.message); return true; });

  assert.equal(messages.length, 4);
  for (const message of messages) {
    const html = renderToStaticMarkup(React.createElement(importModule.ContinuityPacketImportReview, {
      packet: null, error: message, loading: false,
      onFileChange() {}, onClear() {}, onClose() {},
    }));
    assert.match(html, /role="alert"/u);
    assert.ok(html.includes(message), `recoverable error omitted: ${message}`);
    assert.match(html, /Choose a Continuity preview JSON file/u);
    assert.match(html, /Close inspection/u);
    assert.match(html, /Existing Continuity data was not changed/u);
  }
});

test("clear and close use the empty in-memory state after a preview or an error", () => {
  const packet = syntheticPacket();
  const loaded = importModule.continuityPacketImportReducer(importModule.emptyContinuityImportState, { type: "loaded", packet });
  assert.equal(loaded.packet, packet);
  assert.deepEqual(importModule.continuityPacketImportReducer(loaded, { type: "clear" }), importModule.emptyContinuityImportState);
  const failed = importModule.continuityPacketImportReducer(importModule.emptyContinuityImportState, { type: "failed", error: "invalid synthetic packet" });
  assert.deepEqual(importModule.continuityPacketImportReducer(failed, { type: "clear" }), importModule.emptyContinuityImportState);
});
