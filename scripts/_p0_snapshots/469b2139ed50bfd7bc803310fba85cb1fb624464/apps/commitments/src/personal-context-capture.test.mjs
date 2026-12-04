import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import test from "node:test";
import { findUniqueMessagePassage, matchesReviewedContextReadback, selectedTextToUTF8Range, sha256UTF8 } from "./personal-context-capture.ts";

test("selection offsets map browser UTF-16 positions to exact UTF-8 source bytes", () => {
  const text = "A café 🧭 prefers weekly notes.";
  const start = text.indexOf("prefers");
  const result = selectedTextToUTF8Range(text, start, start + "prefers weekly notes".length);
  assert.deepEqual(result, {
    startByte: Buffer.byteLength(text.slice(0, start), "utf8"),
    endByte: Buffer.byteLength(text.slice(0, start + "prefers weekly notes".length), "utf8"),
    quote: "prefers weekly notes",
  });
});

test("selection refuses empty, reversed, out-of-range, and split-surrogate ranges", () => {
  const text = "A 🧭 B";
  const compass = text.indexOf("🧭");
  assert.equal(selectedTextToUTF8Range(text, 1, 1), null);
  assert.equal(selectedTextToUTF8Range(text, 4, 2), null);
  assert.equal(selectedTextToUTF8Range(text, 0, text.length + 1), null);
  assert.equal(selectedTextToUTF8Range(text, compass + 1, compass + 2), null);
  assert.equal(selectedTextToUTF8Range(text, compass, compass + 1), null);
});

test("model citation maps only to one exact UTF-8 passage in one Gmail message", () => {
  const messages = [
    { message_ref: "message-a", body_text: "Terms: Café renews monthly. 🔒" },
    { message_ref: "message-b", body_text: "Separate terms: quarterly." },
  ];
  const passage = findUniqueMessagePassage(messages, "Café renews monthly.");
  assert.equal(passage?.messageRef, "message-a");
  assert.equal(passage?.selection.quote, "Café renews monthly.");
  assert.equal(passage?.selection.startByte, Buffer.byteLength("Terms: ", "utf8"));
  assert.equal(passage?.selection.endByte, Buffer.byteLength("Terms: Café renews monthly.", "utf8"));
  assert.equal(findUniqueMessagePassage(messages, "not present"), null);
  assert.equal(findUniqueMessagePassage([
    ...messages,
    { message_ref: "message-c", body_text: "A repeated Café renews monthly." },
  ], "Café renews monthly."), null, "a quote repeated across messages is ambiguous");
  assert.equal(findUniqueMessagePassage([
    { message_ref: "message-a", body_text: "Repeat this. Repeat this." },
  ], "Repeat this."), null, "a repeated quote inside one message is ambiguous");
});

test("quote digest matches the exact selected UTF-8 passage", async () => {
  const quote = "☀ café";
  const expected = createHash("sha256").update(quote, "utf8").digest("hex");
  assert.equal(await sha256UTF8(quote), expected);
});

test("context readback requires exact wording and every source citation field", () => {
  const expected = {
    title: "Weekly notes",
    body: "Prefers concise weekly notes.",
    sourceID: "src-synthetic",
    sourceSHA256: "source-digest",
    startByte: 12,
    endByte: 34,
    quoteSHA256: "quote-digest",
  };
  const saved = {
    title: expected.title,
    body: expected.body,
    provenance: {
      source_id: expected.sourceID,
      source_sha256: expected.sourceSHA256,
      start_byte: expected.startByte,
      end_byte: expected.endByte,
      quote_sha256: expected.quoteSHA256,
      capture_mode: "owner_selected",
      review_state: "owner_reviewed",
    },
  };
  assert.equal(matchesReviewedContextReadback(saved, expected), true);
  assert.equal(matchesReviewedContextReadback({ ...saved, provenance: { ...saved.provenance, quote_sha256: "wrong" } }, expected), false);
  assert.equal(matchesReviewedContextReadback({ ...saved, body: "changed" }, expected), false);
  assert.equal(matchesReviewedContextReadback(undefined, expected), false);
});
