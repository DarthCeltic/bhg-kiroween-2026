import assert from "node:assert/strict";
import test from "node:test";
import { buildContinuityPreviewPacket } from "./continuity-packet.ts";

const testItem = {
  id: "ctx_synthetic",
  kind: "note",
  versions: [
    { number: 1, title: "Old wording", body: "This earlier version is not in the packet.", topic: "old", validFrom: "", validUntil: "", savedAt: 1_798_790_400_000, provenance: { source_id: "synth-old-source" } },
    {
      number: 2,
      title: "Synthetic packet",
      body: "Email: packet-demo@example.invalid. Phone: 555-010-1234.",
      topic: "Synthetic owner@example.invalid",
      validFrom: "2026-11-01",
      validUntil: "",
      savedAt: 1_798_876_800_000,
      provenance: {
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
        source_body: "SOURCE_MESSAGE_BODY_MUST_NOT_LEAK",
        selected_quote: "SOURCE_QUOTE_MUST_NOT_LEAK",
      },
    },
  ],
};

test("masked packet contains selected current wording and declares its limits", () => {
  const generatedAt = new Date("2026-11-01T12:00:00.000Z");
  const packet = buildContinuityPreviewPacket([testItem], true, generatedAt);
  assert.equal(packet.format, "bhg.continuity.preview.v2");
  assert.equal(packet.generated_at, generatedAt.toISOString());
  assert.equal(packet.scope, "selected current version wording and reference metadata only");
  assert.equal(packet.redaction.enabled, true);
  assert.match(packet.redaction.limitation, /can miss sensitive text/);
  assert.equal(packet.items.length, 1);
  assert.equal(packet.items[0].version, 2);
  assert.equal(packet.items[0].title, "Synthetic packet");
  assert.equal(packet.items[0].body, "Email: [email removed]. Phone: [phone number removed].");
  assert.equal(packet.items[0].topic, "Synthetic [email removed]");
  assert.equal(packet.items[0].valid_from, "2026-11-01");
  assert.equal(packet.items[0].valid_until, "");
  assert.equal(packet.items[0].provenance.source_id, "synth-source-001");
  assert.equal(packet.items[0].provenance.source_ref, "synth-source-ref-001");
  assert.equal(packet.items[0].provenance.message_ref, "synth-message-ref-001");
  assert.equal(packet.items[0].provenance.source_sha256, "a".repeat(64));
  assert.equal(packet.items[0].provenance.message_sha256, "d".repeat(64));
  assert.equal(packet.items[0].provenance.start_byte, 12);
  assert.equal(packet.items[0].provenance.end_byte, 39);
  assert.equal(packet.items[0].provenance.quote_sha256, "b".repeat(64));
  assert.equal(packet.items[0].provenance.capture_mode, "model_reviewed");
  assert.equal(packet.items[0].provenance.review_state, "owner_corrected");
  assert.equal(packet.items[0].provenance.model_name, "synthetic-model [email removed]");
  assert.equal(packet.items[0].provenance.model_digest, "c".repeat(64));
  assert.equal(packet.items[0].provenance.model_qualification_status, "not_qualified");
  assert.equal(packet.redaction.reference_metadata, "common contact patterns masked in references");
  assert.doesNotMatch(JSON.stringify(packet), /packet-demo@example\.invalid|owner@example\.invalid|555-010-1234|Old wording|synth-old-source|SOURCE_MESSAGE_BODY_MUST_NOT_LEAK|SOURCE_QUOTE_MUST_NOT_LEAK/);
  assert.deepEqual(JSON.parse(JSON.stringify(packet)), packet);
});

test("unmasked packet records the owner's choice and retains current text", () => {
  const packet = buildContinuityPreviewPacket([testItem], false, new Date("2026-11-01T12:00:00.000Z"));
  assert.equal(packet.redaction.enabled, false);
  assert.equal(packet.redaction.method, "disabled by owner");
  assert.equal(packet.redaction.reference_metadata, "no pattern masking applied to references");
  assert.match(packet.items[0].body, /packet-demo@example\.invalid/);
  assert.match(packet.items[0].body, /555-010-1234/);
  assert.equal(packet.items[0].provenance.model_name, "synthetic-model owner@example.invalid");
  assert.doesNotMatch(packet.items[0].body, /earlier version/);
});

test("packet emits only current provenance and represents missing provenance without source content", () => {
  const item = {
    id: "ctx_synthetic_unlinked",
    kind: "plan",
    versions: [
      { number: 1, title: "Earlier", body: "Prior text", topic: "", validFrom: "", validUntil: "", savedAt: 1, provenance: testItem.versions[1].provenance },
      { number: 2, title: "Current", body: "Owner-authored synthetic text", topic: "", validFrom: "", validUntil: "", savedAt: 2 },
    ],
  };
  const packet = buildContinuityPreviewPacket([item], false, new Date("2026-11-01T12:00:00.000Z"));
  assert.equal(packet.items[0].version, 2);
  assert.equal(packet.items[0].provenance, null);
  assert.doesNotMatch(JSON.stringify(packet), /synth-source-001|SOURCE_MESSAGE_BODY_MUST_NOT_LEAK|Prior text/);
});
