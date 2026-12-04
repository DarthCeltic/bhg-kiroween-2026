import assert from "node:assert/strict";
import test from "node:test";
import { buildContinuityPreviewPacket } from "./continuity-packet.ts";
import {
  ContinuityPacketImportError,
  MAX_CONTINUITY_IMPORT_BYTES,
  parseContinuityPreviewPacketJSON,
  readContinuityPreviewPacketFile,
} from "./continuity-packet-import.ts";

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
  model_name: "synthetic-model-001",
  model_digest: "c".repeat(64),
  model_qualification_status: "not_qualified",
};

function makePacket() {
  return buildContinuityPreviewPacket([{
    id: "ctx_synthetic_001",
    kind: "note",
    versions: [{
      number: 1,
      title: "Synthetic current title",
      body: "Synthetic current wording for local inspection.",
      topic: "Synthetic topic",
      validFrom: "2026-11-01",
      validUntil: "2026-11-30",
      savedAt: Date.parse("2026-11-01T12:00:00.000Z"),
      provenance: { ...provenance, source_body: "SOURCE_BODY_MUST_NOT_BE_EXPORTED", selected_quote: "QUOTE_MUST_NOT_BE_EXPORTED" },
    }],
  }], true, new Date("2026-11-02T12:00:00.000Z"));
}

function parse(packet = makePacket()) {
  return parseContinuityPreviewPacketJSON(JSON.stringify(packet));
}

function assertPacketError(action, messagePattern) {
  assert.throws(action, (error) => error instanceof ContinuityPacketImportError && messagePattern.test(error.message));
}

test("accepts a synthetic current-version packet and returns only the v2 whitelist", () => {
  const packet = parse();
  assert.equal(packet.format, "bhg.continuity.preview.v2");
  assert.equal(packet.items.length, 1);
  assert.equal(packet.items[0].title, "Synthetic current title");
  assert.equal(packet.items[0].body, "Synthetic current wording for local inspection.");
  assert.equal(packet.items[0].provenance.source_id, "synth-source-001");
  assert.equal(packet.items[0].provenance.model_qualification_status, "not_qualified");
  assert.doesNotMatch(JSON.stringify(packet), /SOURCE_BODY_MUST_NOT_BE_EXPORTED|QUOTE_MUST_NOT_BE_EXPORTED/);
});

test("preserves escaped punctuation and line breaks as inert owner wording", () => {
  const packet = makePacket();
  packet.items[0].body = 'Synthetic line one.\nLine two with "quoted" text and \\ slash.';
  const imported = parse(packet);
  assert.equal(imported.items[0].body, packet.items[0].body);
});

test("rejects malformed, truncated, duplicate-key and unknown-version packets with recoverable errors", () => {
  assertPacketError(() => parseContinuityPreviewPacketJSON("{\"format\":"), /malformed or truncated/u);
  const packet = makePacket();
  packet.format = "bhg.continuity.preview.v3";
  assertPacketError(() => parse(packet), /Unsupported Continuity packet version/u);
  assertPacketError(() => parseContinuityPreviewPacketJSON('{"format":"bhg.continuity.preview.v2","format":"bhg.continuity.preview.v2"}'), /malformed or truncated/u);
});

test("rejects unknown fields at packet and provenance levels instead of ignoring them", () => {
  const topLevel = { ...makePacket(), authority: { grant: true } };
  assertPacketError(() => parse(topLevel), /unsupported field/u);
  const nested = makePacket();
  nested.items[0].provenance.source_body = "DO_NOT_RENDER";
  assertPacketError(() => parse(nested), /unsupported field/u);
});

test("rejects invalid timestamps, dates, digests, versions and inconsistent ranges", () => {
  const badTime = makePacket();
  badTime.generated_at = "2026-11-02T12:00:00-05:00";
  assertPacketError(() => parse(badTime), /Generated-at timestamp is invalid/u);
  const badDate = makePacket();
  badDate.items[0].valid_from = "2026-02-30";
  assertPacketError(() => parse(badDate), /Valid-from date is invalid/u);
  const badDigest = makePacket();
  badDigest.items[0].provenance.source_sha256 = "not-a-digest";
  assertPacketError(() => parse(badDigest), /Source digest is invalid/u);
  const badWindow = makePacket();
  badWindow.items[0].valid_from = "2026-11-30";
  badWindow.items[0].valid_until = "2026-11-01";
  assertPacketError(() => parse(badWindow), /date range is invalid/u);
});

test("rejects invalid UTF-8 and oversized files before decoding or reading", async () => {
  await assert.rejects(readContinuityPreviewPacketFile({
    size: 2,
    arrayBuffer: async () => Uint8Array.from([0xc3, 0x28]).buffer,
  }), /valid UTF-8/u);
  let readCalled = false;
  await assert.rejects(readContinuityPreviewPacketFile({
    size: MAX_CONTINUITY_IMPORT_BYTES + 1,
    arrayBuffer: async () => { readCalled = true; return new ArrayBuffer(0); },
  }), /5 MiB import limit/u);
  assert.equal(readCalled, false, "oversized files are rejected before they are read");
});

test("rejects an unexpectedly oversized read and duplicate item identifiers", async () => {
  await assert.rejects(readContinuityPreviewPacketFile({
    size: 1,
    arrayBuffer: async () => new ArrayBuffer(MAX_CONTINUITY_IMPORT_BYTES + 1),
  }), /5 MiB import limit/u);
  const duplicate = makePacket();
  duplicate.items.push({ ...duplicate.items[0] });
  assertPacketError(() => parse(duplicate), /duplicate item IDs/u);
});
