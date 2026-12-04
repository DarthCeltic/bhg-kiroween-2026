import assert from "node:assert/strict";
import test from "node:test";
import { findContinuityTemporalReviews, MAX_VISIBLE_CONTINUITY_REVIEWS } from "./continuity-temporal.ts";

function item(id, title, topic, validFrom = "", validUntil = "", kind = "note") {
  return { id, kind, versions: [{ title, topic, validFrom, validUntil }] };
}

test("finds shared-topic overlap and returns the intersecting inclusive window", () => {
  const result = findContinuityTemporalReviews([
    item("ctx_a", "Earlier plan", "Morning Routine", "2026-11-01", "2026-11-15", "plan"),
    item("ctx_b", "Updated plan", "morning routine", "2026-11-10", "2026-11-30", "plan"),
  ]);
  assert.equal(result.total, 1);
  assert.equal(result.items.length, 1);
  assert.equal(result.items[0].topic, "Morning Routine");
  assert.equal(result.items[0].overlapFrom, "2026-11-10");
  assert.equal(result.items[0].overlapUntil, "2026-11-15");
  assert.equal(result.items[0].first.title, "Earlier plan");
  assert.equal(result.items[0].second.title, "Updated plan");
});

test("does not infer overlap across distinct topics or disjoint date windows", () => {
  const result = findContinuityTemporalReviews([
    item("ctx_a", "One", "morning", "2026-11-01", "2026-11-05"),
    item("ctx_b", "Two", "evening", "2026-11-01", "2026-11-05"),
    item("ctx_c", "Three", "morning", "2026-11-06", "2026-11-08"),
  ]);
  assert.deepEqual(result, { items: [], total: 0, limit: MAX_VISIBLE_CONTINUITY_REVIEWS });
});

test("treats an omitted endpoint as an open date range and ignores untagged items", () => {
  const result = findContinuityTemporalReviews([
    item("ctx_a", "Open plan", "recovery", "", "2026-11-05", "plan"),
    item("ctx_b", "Later note", "recovery", "2026-11-05", ""),
    item("ctx_c", "Untagged", "", "2026-01-01", ""),
  ]);
  assert.equal(result.total, 1);
  assert.equal(result.items[0].overlapFrom, "2026-11-05");
  assert.equal(result.items[0].overlapUntil, "2026-11-05");
});

test("bounds displayed overlap rows while retaining the complete total", () => {
  const items = Array.from({ length: 12 }, (_, index) => item(`ctx_${index}`, `Note ${index}`, "shared topic"));
  const result = findContinuityTemporalReviews(items);
  assert.equal(result.total, 66);
  assert.equal(result.items.length, MAX_VISIBLE_CONTINUITY_REVIEWS);
  assert.equal(result.limit, MAX_VISIBLE_CONTINUITY_REVIEWS);
});
