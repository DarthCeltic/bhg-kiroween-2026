import assert from "node:assert/strict";
import test from "node:test";
import { applyGoogleCalendarPage, loadGoogleCalendarReadiness, mergeGoogleCalendarEvents, parseGoogleCalendarEventPage } from "../../shared/google-calendar.ts";

const digestA = "a".repeat(64);
const digestB = "b".repeat(64);

function providerEvent(id, overrides = {}) {
  return {
    id,
    title: "Synthetic school pickup",
    location: "Synthetic entrance",
    startsAt: "2026-11-21T17:00:00-05:00",
    endsAt: "2026-11-21T17:30:00-05:00",
    sourceDigest: digestB,
    uidFingerprint: id,
    sequence: 1,
    status: "confirmed",
    recurring: false,
    transparent: false,
    startDate: "2026-11-21",
    startTime: "17:00",
    timeZone: "America/New_York",
    durationMinutes: 30,
    eligibleForPlan: true,
    planEligibilityReason: "",
    ...overrides,
  };
}

function page(events, moreAvailable = false) {
  return parseGoogleCalendarEventPage({
    events,
    calendar: { handle: digestA, summary: "Synthetic family calendar" },
    time_min: "2026-11-21T00:00:00Z",
    time_max: "2026-12-05T00:00:00Z",
    fetched_at: "2026-11-21T15:00:00Z",
    more_available: moreAvailable,
  });
}

test("Google Calendar projection accepts only bounded metadata and attaches the provider identity", () => {
  const [event] = page([providerEvent(digestA)]).events;
  assert.equal(event.id, digestA);
  assert.equal(event.sourceProvider, "google_calendar");
  assert.equal(event.eligibleForPlan, true);
  assert.equal(event.durationMinutes, 30);

  assert.throws(() => page([providerEvent(digestA, { description: "Synthetic private details" })]), /invalid or private metadata/u);
  assert.throws(() => page([providerEvent(digestA), providerEvent(digestA)]), /invalid or private metadata/u);
});

test("readiness reports the protected-storage blocker without requesting account or provider data", async () => {
  const priorFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (input, init) => {
    requests.push({
      path: String(input),
      method: init?.method ?? "GET",
      cache: init?.cache,
      credentials: init?.credentials,
      ownerStarted: new Headers(init?.headers).get("X-BHG-Owner-Started"),
    });
    return Response.json({
      state: "blocked",
      ready_to_connect: false,
      first_blocker: "protected_storage_qualification",
      steps: [
        { id: "protected_storage", state: "blocked", detail: "Synthetic storage setup step." },
        { id: "desktop_oauth_client", state: "not_started", detail: "Synthetic Desktop OAuth setup step." },
        { id: "owner_consent", state: "not_started", detail: "Synthetic owner consent step." },
      ],
    });
  };
  try {
    const readiness = await loadGoogleCalendarReadiness();
    assert.equal(readiness.state, "blocked");
    assert.equal(readiness.ready_to_connect, false);
    assert.equal(readiness.first_blocker, "protected_storage_qualification");
    assert.deepEqual(requests, [{
      path: "/api/v1/google-calendar/readiness",
      method: "GET",
      cache: "no-store",
      credentials: "same-origin",
      ownerStarted: null,
    }]);
  } finally {
    globalThis.fetch = priorFetch;
  }
});

test("partial pages preserve the last complete event set and never reconcile missing rows", () => {
  const existing = page([providerEvent(digestA)]).events;
  const partial = page([providerEvent(digestB)], true);
  const applied = applyGoogleCalendarPage(existing, partial);
  assert.equal(applied.complete, false);
  assert.deepEqual(applied.events, existing);
  assert.equal(applied.events[0].id, digestA);
});

test("complete reads replace matching revisions and retain unmatched provider citations", () => {
  const old = page([providerEvent(digestA)]).events;
  const updated = providerEvent(digestA, { sequence: 2, title: "Synthetic pickup moved", sourceDigest: "c".repeat(64) });
  const applied = applyGoogleCalendarPage(old, page([updated]));
  assert.equal(applied.complete, true);
  assert.equal(applied.events.length, 1);
  assert.equal(applied.events[0].title, "Synthetic pickup moved");
  assert.equal(applied.events[0].sequence, 2);

  const otherWindow = page([providerEvent(digestB)]);
  const merged = mergeGoogleCalendarEvents(applied.events, otherWindow.events);
  assert.deepEqual(merged.map((event) => event.id).sort(), [digestA, digestB].sort());
});

test("a keyed canceled event remains a tombstone and can update its own source", () => {
  const old = page([providerEvent(digestA)]).events;
  const canceled = providerEvent(digestA, {
    title: "Canceled event",
    status: "cancelled",
    sequence: null,
    startsAt: "",
    endsAt: "",
    startDate: "",
    startTime: "",
    timeZone: "",
    durationMinutes: null,
    eligibleForPlan: false,
    planEligibilityReason: "The selected Google Calendar marks this event cancelled.",
  });
  const applied = applyGoogleCalendarPage(old, page([canceled]));
  assert.equal(applied.events[0].status, "cancelled");
  assert.equal(applied.events[0].eligibleForPlan, false);
});
