import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let lifePulse;
let googleCalendarPanel;
let lifePulseCalendar;
let lifePulsePreferences;
let lifePulsePlaid;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  lifePulse = await vite.ssrLoadModule("/../shared/LifePulsePanel.tsx");
  googleCalendarPanel = await vite.ssrLoadModule("/../shared/GoogleCalendarSourcePanel.tsx");
  lifePulseCalendar = await vite.ssrLoadModule("/../shared/life-pulse-calendar.ts");
  lifePulsePreferences = await vite.ssrLoadModule("/../shared/life-pulse-preferences.ts");
  lifePulsePlaid = await vite.ssrLoadModule("/../shared/life-pulse-plaid-context.ts");
});

after(async () => { await vite?.close(); });

test("Calendar focus renders a compact setup view with the existing readiness actions and a visible return control", () => {
  const markup = renderToStaticMarkup(React.createElement(lifePulse.LifePulsePanel, {
    focusCalendarOnMount: true,
    compactCalendarView: true,
    onCalendarEventsChange() {},
    onGoogleCalendarDisconnected() {},
    onReturnToConnections() {},
  }));
  assert.match(markup, /aria-label="Google Calendar setup"/u);
  assert.match(markup, /aria-label="Google Calendar connection"/u);
  assert.match(markup, /Refresh connection status/u);
  assert.match(markup, /Return to Connections/u);
  assert.match(markup, /BHG requests only calendar-list and event read-only access/u);
  assert.doesNotMatch(markup, /Your feed starts with your choices|Active weather alerts|Search ideas from your context|Check sports schedule/u);
});

function syntheticJSONResponse(value, status = 200, headers = {}) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json", ...headers } });
}

function syntheticAcceptedPlanSnapshot() {
  const plan = {
    schema_version: 1,
    plan_id: "today-plan",
    work_date: "2026-11-19",
    origin: "owner-entered",
    goal: {
      name: "Synthetic Boston garden",
      target_cents: 9000,
      saved_cents: 100,
      due_date: "2027-04-01",
      cadence_days: 14,
      pay_periods: [],
      selected_schedule: "earlier",
    },
    trips: [{
      id: "synthetic-boston-trip",
      mode: "personal",
      title: "Synthetic Boston weekend",
      origin: "Seattle",
      origin_time_zone: "",
      origin_time_zone_confirmed: false,
      destination: "Boston",
      destination_time_zone: "",
      destination_time_zone_confirmed: false,
      flight: { reservation_status: "booked", booked_departure_date: "2026-12-01", booked_departure_time: "09:00", planned_departure_date: "2026-12-01", planned_departure_time: "09:00", duration_minutes: 180 },
      hotel: { reservation_status: "booked", name: "Synthetic Garden Hotel", scheduled_check_in_date: "2026-12-01", scheduled_check_in_time: "15:00", proposed_check_in_date: "", proposed_check_in_time: "" },
      meeting: { status: "scheduled", title: "Synthetic community garden visit", scheduled_date: "2026-12-02", scheduled_time: "10:00", proposed_date: "", proposed_time: "", duration_minutes: 60, scheduled_format: "in-person", proposed_format: "in-person" },
      funding: { fare_cents: 25000, hotel_cents: 30000, ground_cents: 5000, saved_cents: 10000, due_date: "2026-11-30" },
      follow_up: { task_added: true, task_title: "Synthetic seed exchange" },
    }],
    long_term_goals: [{
      id: "synthetic-job-goal",
      kind: "job",
      title: "Synthetic local science role",
      target_date: "2027-06-01",
      source_note: "Follow local museum openings",
      milestones: [{ id: "synthetic-job-step", title: "Visit the science museum", date: "2026-12-02", prerequisite_id: null, done: false }],
    }],
    progress_events: [],
    decisions: [],
    source_refs: [],
  };
  const digest = "b".repeat(64);
  return {
    owner_binding: `owner:${"a".repeat(64)}`,
    store_id: "synthetic-accepted-plan-store",
    store_revision: 7,
    plan_store_revision: 5,
    plan_revision: 1,
    digest,
    current: plan,
    history: [{ plan_revision: 1, store_revision: 5, recorded_at: "2026-11-19T12:00:00Z", digest, plan }],
  };
}

function syntheticHouseholdPlanSnapshot() {
  return {
    owner_binding: `owner:${"e".repeat(64)}`,
    store_id: "synthetic-household-store",
    store_revision: 9,
    plan_store_revision: 8,
    plan_revision: 3,
    digest: "f".repeat(64),
    plan: {
      schema_version: 1,
      work_date: "2026-11-19",
      household_task: { title: "Synthetic science fair project", date: "2026-11-20", done: false },
      weekly_shift: { title: "Synthetic library shift", start_time: "09:00", end_time: "17:00", end_next_day: false, source: "owner-entered" },
      household_handoff: {
        title: "Synthetic school pickup", time: "15:30", next_day: false, place: "Synthetic North School", travel_minutes: 22,
        source: "owner-entered", status: "open", responsibility: "owner", confirmed_for_date: null,
        last_decision: "Synthetic private coordination detail", last_decision_at: null,
      },
    },
  };
}

test("Life Pulse covers broad interests and whole-life domains while keeping the initial view owner-started", () => {
  const markup = renderToStaticMarkup(React.createElement(lifePulse.LifePulsePanel));
  assert.equal(lifePulse.LIFE_PULSE_TOPIC_LIMIT, 32, "an owner can cover a broad set of interests in one bounded search");
  assert.equal(lifePulse.LIFE_PULSE_CONTEXT_NOTE_LIMIT, 32, "an owner can curate context across many areas of life");
  const thirtyTwoInterests = Array.from({ length: lifePulse.LIFE_PULSE_TOPIC_LIMIT }, (_, index) => ({ category: "other", term: `Synthetic interest ${index + 1}` }));
  assert.doesNotThrow(() => lifePulse.buildLifePulseSearchQuery(thirtyTwoInterests));
  assert.throws(() => lifePulse.buildLifePulseSearchQuery([...thirtyTwoInterests, { category: "other", term: "Synthetic thirty-third interest" }]), /between one and 32 interests/u);
  const oversizedQuery = Array.from({ length: lifePulse.LIFE_PULSE_TOPIC_LIMIT }, (_, index) => ({ category: "other", term: `${"é".repeat(70)} ${index}` }));
  assert.throws(() => lifePulse.buildLifePulseSearchQuery(oversizedQuery), /Shorten your interests/u, "the request preview refuses encoded query strings above the shared size bound");
  for (const category of ["Sports", "Politics and public issues", "News and current events", "Local and community", "World news", "Business and money", "Technology", "Science", "Culture", "Pop culture and entertainment", "Health and wellbeing", "Food and dining", "Arts and books", "Education", "Travel", "Environment", "Weather", "Public safety", "Consumer and products", "Hobbies and recreation"]) {
    assert.match(markup, new RegExp(category.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
  }
  assert.match(markup, /OWNER-STARTED · READ ONLY/);
  assert.match(markup, /Only Search sends reviewed phrases to the GDELT Project/i);
  assert.match(markup, /Only that state or territory code when you press the button/i);
  assert.match(markup, /Active weather alerts/);
  assert.match(markup, /Check active alerts/);
  assert.match(markup, /Games and events/);
  assert.match(markup, /Check sports schedule/);
  assert.match(markup, /Schedule entries contain no scores/);
  assert.match(markup, /Events around your interests/);
  assert.match(markup, /Check local events/);
  assert.match(markup, /What’s coming to screen\?/);
  assert.match(markup, /Check movie and TV releases/);
  assert.match(markup, /Only those fields go upstream/);
  assert.match(markup, /Outbound preview · city:/);
  assert.match(markup, /does not read device location/);
  assert.match(markup, /Temporary notes, selected local calendar events, selected Continuity notes, selected messages already saved in Gmail/);
  assert.match(markup, /<span>0\/32<\/span>/, "the visible counter matches the thirty-two-interest search limit");
  assert.match(markup, /a suggestion may reveal something personal/);
  assert.match(markup, /Search ideas from your context/);
  assert.match(markup, /Load saved context/);
  assert.match(markup, /Saved Continuity notes/);
  assert.match(markup, /Load text-free Continuity index/);
  assert.match(markup, /qualified protected store/);
  assert.match(markup, /Your life, in context/);
  assert.match(markup, /sports, public issues, local and world news, pop culture, work, learning, family, home, health, money, trips, goals, community, routines, hobbies, and anything else you choose/);
  assert.match(markup, /See Life Pulse source coverage/);
  assert.match(markup, /<strong>Google Calendar:<\/strong> a read-only connector candidate is implemented/);
  assert.match(markup, /This runtime is blocked at protected owner storage, before OAuth setup or owner consent/);
  assert.match(markup, /your own life-area name/);
  assert.match(markup, /Sandbox and synthetic/);
  assert.match(markup, /Load saved Plaid Sandbox sources/);
  assert.match(markup, /parts of life you care about/i);
  assert.match(markup, /Follow a team, player, public issue, candidate, artist, show, game, neighborhood, or any topic you choose/);
  assert.match(markup, /0\/32 temporary life context notes · stay in this tab/);
  assert.match(markup, /Still not built/);
  assert.match(markup, /election results, state legislation, complete entertainment event\/release calendars, point-specific weather forecasts, additional calendar providers/);
  assert.match(markup, /Candidate sports schedule and score reads/);
  assert.match(markup, /Live source qualification remains open/);
  assert.match(markup, /Check scores and results/);
  assert.match(markup, /Candidate local event read/);
  assert.match(markup, /Candidate film and TV release read/);
  assert.match(markup, /Candidate federal public read/);
  assert.match(markup, /Federal bill actions/);
  assert.match(markup, /Check federal bill actions/);
  assert.match(markup, /It sends no interest terms or life context to Congress\.gov/);
  for (const domain of ["Sports and fandom", "Politics and civic life", "News and current events", "Culture and pop culture", "Local and neighborhood", "Pets and caregiving", "Daily routines", "Personal interests and preferences"]) {
    assert.ok(lifePulse.LIFE_PULSE_CONTEXT_DOMAINS.some((candidate) => candidate.label === domain), `${domain} life context is available`);
  }
  assert.match(markup, /Load accepted plan/);
  assert.match(markup, /Load household plan/);
  assert.match(markup, /Add an interest/);
  assert.match(markup, /Protected interest preferences/);
  assert.match(markup, /Save these interests/);
  assert.match(markup, /Context notes, calendar details, messages, account data, and article history are never saved here/);
  assert.doesNotMatch(markup, /Your current-events view[\s\S]*<article/);
});

test("Life Pulse checks only an explicitly selected state against the synthetic NWS alert response", async () => {
  const restoreFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ url: String(input), init });
    return syntheticJSONResponse({
      provider: "National Weather Service", area: "WA", sourceUrl: "https://api.weather.gov/alerts/active?area=WA",
      retrievedAt: "2026-11-20T15:00:00Z", truncated: false, readOnly: true, rawDataRetained: false,
      alerts: [{
        event: "Synthetic wind advisory", headline: "Synthetic gusts expected", area: "Synthetic coastal county",
        severity: "Moderate", certainty: "Likely", urgency: "Expected", sentAt: "2026-11-20T14:00:00Z",
        expiresAt: "2026-11-20T20:00:00Z", sourceUrl: "https://api.weather.gov/alerts/synthetic-wind-001",
      }],
    });
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    const area = findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "State or territory for NWS alerts");
    assert.ok(area);
    assert.equal(area.props.value, "");
    area.props.onChange({ currentTarget: { value: "WA" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Check active alerts").props.onClick();
    for (let index = 0; index < 20; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();
    const markup = renderToStaticMarkup(element);
    assert.match(markup, /Synthetic wind advisory/);
    assert.match(markup, /Open official NWS alert/);
    const alertRequest = requests.find((request) => request.url === "/api/v1/life-pulse/weather-alerts");
    assert.ok(alertRequest);
    assert.equal(alertRequest.init.method, "POST");
    assert.equal(alertRequest.init.credentials, "same-origin");
    assert.equal(alertRequest.init.headers["X-BHG-Owner-Started"], "true");
    assert.deepEqual(JSON.parse(alertRequest.init.body), { area: "WA" });
    assert.equal(requests.some((request) => request.url === "/api/v1/life-pulse/search"), false);
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("Life Pulse rejects NWS alerts with an unexpected area, provider, or external source", async () => {
  for (const value of [
    { provider: "Synthetic Weather", area: "WA", sourceUrl: "https://api.weather.gov/alerts/active?area=WA", retrievedAt: "2026-11-20T15:00:00Z", alerts: [], truncated: false, readOnly: true, rawDataRetained: false },
    { provider: "National Weather Service", area: "OR", sourceUrl: "https://api.weather.gov/alerts/active?area=OR", retrievedAt: "2026-11-20T15:00:00Z", alerts: [], truncated: false, readOnly: true, rawDataRetained: false },
    { provider: "National Weather Service", area: "WA", sourceUrl: "https://attacker.example/alerts/active?area=WA", retrievedAt: "2026-11-20T15:00:00Z", alerts: [], truncated: false, readOnly: true, rawDataRetained: false },
  ]) {
    await assert.rejects(lifePulse.requestLifePulseNWSAlerts("WA", async () => syntheticJSONResponse(value)), /rejected/u);
  }
  let called = false;
  await assert.rejects(lifePulse.requestLifePulseNWSAlerts("WA%26area=OR", async () => { called = true; return syntheticJSONResponse({}); }), /Choose a state or territory/u);
  assert.equal(called, false);
});

test("Life Pulse rejects legislative responses with mismatched interests or noncanonical bill links", () => {
  const topics = [{ category: "politics", term: "Synthetic housing" }];
  const response = {
    provider: "Congress.gov API v3",
    attribution: "Congress.gov · Library of Congress",
    attributionUrl: "https://www.congress.gov/",
    retrievedAt: "2026-11-20T15:00:00Z",
    topics,
    items: [{
      congress: 119, billType: "HR", billNumber: "42", title: "Synthetic housing bill",
      latestAction: "Referred to committee", latestActionDate: "2026-11-19",
      url: "https://www.congress.gov/bill/119th-congress/house-bill/42", matchedTerms: ["Synthetic housing"],
    }],
    scannedCount: 250, providerCount: 300, truncated: true, readOnly: true, rawDataRetained: false,
  };
  assert.equal(lifePulse.parseLifePulseLegislationResult(response, topics).items[0].billNumber, "42");
  const badResponses = [
    { ...response, private_context: "Synthetic personal detail" },
    { ...response, topics: [{ category: "politics", term: "Different issue" }] },
    { ...response, items: [{ ...response.items[0], url: "https://attacker.example/bill/119th-congress/house-bill/42" }] },
    { ...response, items: [{ ...response.items[0], matchedTerms: ["WNBA"] }] },
    { ...response, items: [{ ...response.items[0], latestActionDate: "2026-02-31" }] },
  ];
  for (const value of badResponses) {
    assert.throws(() => lifePulse.parseLifePulseLegislationResult(value, topics), /rejected/u);
  }
});

test("Life Pulse rejects sports schedules with mismatched topics, provider selectors, or unbounded metadata", () => {
  const query = { sport: "basketball", competition: "usa-1", date: "2026-11-20", topics: [{ category: "sports", term: "Seattle Storm" }] };
  const response = {
    provider: "SportsDataIO Global Sports API", attribution: "SportsDataIO", attributionUrl: "https://sportsdata.io/global-api",
    retrievedAt: "2026-11-20T15:00:00Z", sport: "basketball", competition: "usa-1", date: "2026-11-20", topics: query.topics,
    events: [{ eventId: 101, name: "Seattle Storm-Las Vegas Aces", startDate: "2026-11-20T22:00:00Z", status: "scheduled",
      venue: "Synthetic Arena", participants: [{ name: "Seattle Storm", type: "team" }], matchedTerms: ["Seattle Storm"] }],
    scannedCount: 1, truncated: false, readOnly: true, rawDataRetained: false,
  };
  assert.equal(lifePulse.parseLifePulseSportsResult(response, query).events[0].eventId, 101);
  const badResponses = [
    { ...response, personal_context: "Synthetic private detail" },
    { ...response, topics: [{ category: "sports", term: "Other team" }] },
    { ...response, competition: "other-league" },
    { ...response, events: [{ ...response.events[0], matchedTerms: ["private household context"] }] },
    { ...response, events: [{ ...response.events[0], startDate: "2026-11-21T00:00:00Z" }] },
    { ...response, events: [{ ...response.events[0], name: "x".repeat(181) }] },
  ];
  for (const value of badResponses) {
    assert.throws(() => lifePulse.parseLifePulseSportsResult(value, query), /rejected/u);
  }
});

test("Life Pulse validates bounded sports scores and final/live source mode", () => {
  const query = { sport: "basketball", competition: "usa-1", date: "2026-11-20", mode: "final", topics: [{ category: "sports", term: "Seattle Storm" }] };
  const response = {
    provider: "SportsDataIO Global Sports API", attribution: "SportsDataIO", attributionUrl: "https://sportsdata.io/global-api",
    retrievedAt: "2026-11-20T15:00:00Z", sport: "basketball", competition: "usa-1", date: "2026-11-20", mode: "final", topics: query.topics,
    events: [{ eventId: 201, name: "Seattle Storm-Las Vegas Aces", startDate: "2026-11-20T22:00:00Z", status: "closed", statusLabel: "Final",
      participants: [{ name: "Seattle Storm", type: "team", score: 91, scoreLabel: "Final", periods: [{ name: "1st Quarter", type: "quarter", order: 1, score: 23 }] },
        { name: "Las Vegas Aces", type: "team", score: 87, scoreLabel: "Final", periods: [] }], matchedTerms: ["Seattle Storm"] }],
    scannedCount: 2, truncated: false, readOnly: true, rawDataRetained: false,
  };
  assert.equal(lifePulse.parseLifePulseSportsResultsResult(response, query).events[0].participants[0].score, 91);
  const badResponses = [
    { ...response, personal_context: "Synthetic private detail" },
    { ...response, mode: "live" },
    { ...response, topics: [{ category: "sports", term: "Other team" }] },
    { ...response, events: [{ ...response.events[0], matchedTerms: ["private household context"] }] },
    { ...response, events: [{ ...response.events[0], participants: [{ ...response.events[0].participants[0], score: -1 }] }] },
    { ...response, events: [{ ...response.events[0], participants: [{ ...response.events[0].participants[0], private_field: true }] }] },
    { ...response, events: [{ ...response.events[0], participants: [{ name: "Seattle Storm", score: 91, periods: [{ order: 0 }] }] }] },
  ];
  for (const value of badResponses) {
    assert.throws(() => lifePulse.parseLifePulseSportsResultsResult(value, query), /rejected/u);
  }
});

test("mounted Life Pulse matches selected sports interests against a synthetic date schedule locally", async () => {
  const restoreFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ url: String(input), init });
    if (String(input) !== "/api/v1/life-pulse/sports/schedule") throw new Error(`Unexpected Life Pulse request ${String(input)}`);
    return syntheticJSONResponse({
      provider: "SportsDataIO Global Sports API", attribution: "SportsDataIO", attributionUrl: "https://sportsdata.io/global-api",
      retrievedAt: "2026-11-20T15:00:00Z", sport: "basketball", competition: "usa-1", date: "2026-11-20",
      topics: [{ category: "sports", term: "Seattle Storm" }],
      events: [{ eventId: 101, name: "Seattle Storm-Las Vegas Aces", startDate: "2026-11-20T22:00:00Z", status: "scheduled",
        statusLabel: "Scheduled", venue: "Synthetic Arena", participants: [{ name: "Seattle Storm", type: "team" }, { name: "Las Vegas Aces", type: "team" }], matchedTerms: ["Seattle Storm"] }],
      scannedCount: 2, truncated: false, readOnly: true, rawDataRetained: false,
    });
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic")
      .props.onChange({ currentTarget: { value: "Seattle Storm" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Interest 1 category")
      .props.onChange({ currentTarget: { value: "sports" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Sports provider sport slug")
      .props.onChange({ currentTarget: { value: "basketball" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Sports provider competition slug")
      .props.onChange({ currentTarget: { value: "usa-1" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Sports schedule UTC date")
      .props.onChange({ currentTarget: { value: "2026-11-20" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Check sports schedule").props.onClick();
    for (let index = 0; index < 20; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    assert.equal(requests.length, 1);
    assert.equal(requests[0].url, "/api/v1/life-pulse/sports/schedule");
    assert.equal(requests[0].init.method, "POST");
    assert.equal(requests[0].init.headers["X-BHG-Owner-Started"], "true");
    assert.equal(requests[0].init.cache, "no-store");
    assert.deepEqual(JSON.parse(requests[0].init.body), {
      sport: "basketball", competition: "usa-1", date: "2026-11-20", topics: [{ category: "sports", term: "Seattle Storm" }],
    });
    assert.doesNotMatch(requests[0].init.body, /private|household|context|account|calendar/u);
    const markup = renderToStaticMarkup(element);
    assert.match(markup, /Seattle Storm-Las Vegas Aces/);
    assert.match(markup, /Synthetic Arena/);
    assert.match(markup, /matched 1 of 2 returned events/);
    assert.match(markup, /Sports interest · Seattle Storm/);
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("mounted Life Pulse requests synthetic live scores with only reviewed sports selectors and renders periods", async () => {
  const restoreFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ url: String(input), init });
    if (String(input) !== "/api/v1/life-pulse/sports/results") throw new Error(`Unexpected Life Pulse request ${String(input)}`);
    return syntheticJSONResponse({
      provider: "SportsDataIO Global Sports API", attribution: "SportsDataIO", attributionUrl: "https://sportsdata.io/global-api",
      retrievedAt: "2026-11-20T15:00:00Z", sport: "basketball", competition: "usa-1", date: "2026-11-20", mode: "live",
      topics: [{ category: "sports", term: "Seattle Storm" }],
      events: [{ eventId: 201, name: "Seattle Storm-Las Vegas Aces", startDate: "2026-11-20T22:00:00Z", status: "inprogress", statusLabel: "In Progress",
        participants: [{ name: "Seattle Storm", type: "team", score: 52, scoreLabel: "Score", periods: [{ name: "3rd Quarter", type: "quarter", order: 3, score: 17 }] },
          { name: "Las Vegas Aces", type: "team", score: 50, scoreLabel: "Score", periods: [] }], matchedTerms: ["Seattle Storm"] }],
      scannedCount: 1, truncated: false, readOnly: true, rawDataRetained: false,
    });
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic")
      .props.onChange({ currentTarget: { value: "Seattle Storm" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Interest 1 category")
      .props.onChange({ currentTarget: { value: "sports" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Sports provider sport slug")
      .props.onChange({ currentTarget: { value: "basketball" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Sports provider competition slug")
      .props.onChange({ currentTarget: { value: "usa-1" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Sports schedule UTC date")
      .props.onChange({ currentTarget: { value: "2026-11-20" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Sports score view")
      .props.onChange({ currentTarget: { value: "live" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Check scores and results").props.onClick();
    for (let index = 0; index < 20; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    assert.equal(requests.length, 1);
    assert.equal(requests[0].url, "/api/v1/life-pulse/sports/results");
    assert.equal(requests[0].init.method, "POST");
    assert.equal(requests[0].init.headers["X-BHG-Owner-Started"], "true");
    assert.equal(requests[0].init.cache, "no-store");
    assert.deepEqual(JSON.parse(requests[0].init.body), {
      sport: "basketball", competition: "usa-1", date: "2026-11-20", mode: "live", topics: [{ category: "sports", term: "Seattle Storm" }],
    });
    assert.doesNotMatch(requests[0].init.body, /private|household|context|account|calendar/u);
    const markup = renderToStaticMarkup(element);
    assert.match(markup, /Seattle Storm-Las Vegas Aces/);
    assert.match(markup, /Score 52/);
    assert.match(markup, /3rd Quarter: 17/);
    assert.match(markup, /Live and final scores/);
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("Life Pulse event response validation binds location, dates, interests, and official URLs", () => {
  const query = {
    city: "Boston", countryCode: "US", startDate: "2026-11-20", endDate: "2026-11-30",
    topics: [{ category: "entertainment", term: "Synthetic Comets" }],
  };
  const response = {
    provider: "Ticketmaster Discovery API v2", attribution: "Ticketmaster Discovery API",
    attributionUrl: "https://developer.ticketmaster.com/products-and-docs/apis/discovery-api/v2/",
    retrievedAt: "2026-11-20T15:00:00Z", city: "Boston", countryCode: "US", startDate: "2026-11-20", endDate: "2026-11-30",
    topics: query.topics,
    events: [{ id: "synthetic-101", name: "Synthetic Comets Live", url: "https://www.ticketmaster.com/event/synthetic-101",
      localDate: "2026-11-25", localTime: "19:30", timezone: "America/New_York", venue: "Synthetic Civic Hall", city: "Boston",
      attractions: ["Synthetic Comets"], matchedTerms: ["Synthetic Comets"] }],
    scannedCount: 2, providerCount: 8, truncated: true, readOnly: true, rawDataRetained: false,
  };
  assert.equal(lifePulse.parseLifePulseEventsResult(response, query).events[0].id, "synthetic-101");
  const badResponses = [
    { ...response, personal_context: "Synthetic family note" },
    { ...response, city: "New York" },
    { ...response, topics: [{ category: "entertainment", term: "Other performer" }] },
    { ...response, events: [{ ...response.events[0], url: "https://ticketmaster.com.evil.invalid/event/1" }] },
    { ...response, events: [{ ...response.events[0], localDate: "2026-12-01" }] },
    { ...response, events: [{ ...response.events[0], matchedTerms: ["private household note"] }] },
  ];
  for (const value of badResponses) {
    assert.throws(() => lifePulse.parseLifePulseEventsResult(value, query), /rejected/u);
  }
});

test("mounted Life Pulse matches local event listings against owner interests without sending them", async () => {
  const restoreFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ url: String(input), init });
    if (String(input) !== "/api/v1/life-pulse/events") throw new Error(`Unexpected Life Pulse request ${String(input)}`);
    return syntheticJSONResponse({
      provider: "Ticketmaster Discovery API v2", attribution: "Ticketmaster Discovery API",
      attributionUrl: "https://developer.ticketmaster.com/products-and-docs/apis/discovery-api/v2/",
      retrievedAt: "2026-11-20T15:00:00Z", city: "Boston", countryCode: "US", startDate: "2026-11-20", endDate: "2026-11-30",
      topics: [{ category: "entertainment", term: "Synthetic Comets" }],
      events: [{ id: "synthetic-101", name: "Synthetic Comets Live", url: "https://www.ticketmaster.com/event/synthetic-101",
        localDate: "2026-11-25", localTime: "19:30", timezone: "America/New_York", venue: "Synthetic Civic Hall", city: "Boston",
        attractions: ["Synthetic Comets"], matchedTerms: ["Synthetic Comets"] }],
      scannedCount: 1, providerCount: 1, truncated: false, readOnly: true, rawDataRetained: false,
    });
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic")
      .props.onChange({ currentTarget: { value: "Synthetic Comets" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Interest 1 category")
      .props.onChange({ currentTarget: { value: "entertainment" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "City for local event listings")
      .props.onChange({ currentTarget: { value: "Boston" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Local events start date UTC")
      .props.onChange({ currentTarget: { value: "2026-11-20" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Local events end date UTC")
      .props.onChange({ currentTarget: { value: "2026-11-30" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Check local events").props.onClick();
    for (let index = 0; index < 20; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    assert.equal(requests.length, 1);
    assert.equal(requests[0].url, "/api/v1/life-pulse/events");
    assert.equal(requests[0].init.method, "POST");
    assert.equal(requests[0].init.headers["X-BHG-Owner-Started"], "true");
    assert.equal(requests[0].init.cache, "no-store");
    assert.deepEqual(JSON.parse(requests[0].init.body), {
      city: "Boston", countryCode: "US", startDate: "2026-11-20", endDate: "2026-11-30",
      topics: [{ category: "entertainment", term: "Synthetic Comets" }],
    });
    assert.doesNotMatch(requests[0].init.body, /private|household|context|account|calendar/u);
    const markup = renderToStaticMarkup(element);
    assert.match(markup, /Synthetic Comets Live/);
    assert.match(markup, /Synthetic Civic Hall/);
    assert.match(markup, /Interest · Synthetic Comets/);
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("Life Pulse release response validation binds media type, region, dates, interests, and TMDB URLs", () => {
  const query = {
    mediaType: "movie", region: "US", startDate: "2026-11-20", endDate: "2026-11-30",
    topics: [{ category: "entertainment", term: "Synthetic Comet" }],
  };
  const response = {
    provider: "TMDB API v3", attribution: "TMDB", attributionUrl: "https://developer.themoviedb.org/docs/faq",
    retrievedAt: "2026-11-20T15:00:00Z", mediaType: "movie", region: "US", startDate: "2026-11-20", endDate: "2026-11-30",
    topics: query.topics,
    releases: [{ id: 987, mediaType: "movie", title: "Synthetic Comet: The Movie", releaseDate: "2026-11-25", url: "https://www.themoviedb.org/movie/987", matchedTerms: ["Synthetic Comet"] }],
    scannedCount: 2, providerCount: 9, truncated: true, readOnly: true, rawDataRetained: false,
  };
  assert.equal(lifePulse.parseLifePulseReleasesResult(response, query).releases[0].id, 987);
  const badResponses = [
    { ...response, life_context: "Synthetic family trip" },
    { ...response, region: "CA" },
    { ...response, topics: [{ category: "entertainment", term: "Different title" }] },
    { ...response, releases: [{ ...response.releases[0], url: "https://themoviedb.org/movie/987" }] },
    { ...response, releases: [{ ...response.releases[0], url: "https://www.themoviedb.org/tv/987" }] },
    { ...response, releases: [{ ...response.releases[0], releaseDate: "2026-12-01" }] },
    { ...response, releases: [{ ...response.releases[0], matchedTerms: ["private family note"] }] },
  ];
  for (const value of badResponses) {
    assert.throws(() => lifePulse.parseLifePulseReleasesResult(value, query), /rejected/u);
  }
});

test("mounted Life Pulse matches movie releases locally without sending selected interests to TMDB", async () => {
  const restoreFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ url: String(input), init });
    if (String(input) !== "/api/v1/life-pulse/releases") throw new Error(`Unexpected Life Pulse request ${String(input)}`);
    return syntheticJSONResponse({
      provider: "TMDB API v3", attribution: "TMDB", attributionUrl: "https://developer.themoviedb.org/docs/faq",
      retrievedAt: "2026-11-20T15:00:00Z", mediaType: "movie", region: "US", startDate: "2026-11-20", endDate: "2026-11-30",
      topics: [{ category: "entertainment", term: "Synthetic Comet" }],
      releases: [{ id: 987, mediaType: "movie", title: "Synthetic Comet: The Movie", releaseDate: "2026-11-25", url: "https://www.themoviedb.org/movie/987", matchedTerms: ["Synthetic Comet"] }],
      scannedCount: 1, providerCount: 1, truncated: false, readOnly: true, rawDataRetained: false,
    });
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic")
      .props.onChange({ currentTarget: { value: "Synthetic Comet" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Interest 1 category")
      .props.onChange({ currentTarget: { value: "entertainment" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "TMDB release start date")
      .props.onChange({ currentTarget: { value: "2026-11-20" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "TMDB release end date")
      .props.onChange({ currentTarget: { value: "2026-11-30" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Check movie and TV releases").props.onClick();
    for (let index = 0; index < 20; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    assert.equal(requests.length, 1);
    assert.equal(requests[0].url, "/api/v1/life-pulse/releases");
    assert.equal(requests[0].init.method, "POST");
    assert.equal(requests[0].init.headers["X-BHG-Owner-Started"], "true");
    assert.equal(requests[0].init.cache, "no-store");
    assert.deepEqual(JSON.parse(requests[0].init.body), {
      mediaType: "movie", region: "US", startDate: "2026-11-20", endDate: "2026-11-30",
      topics: [{ category: "entertainment", term: "Synthetic Comet" }],
    });
    assert.doesNotMatch(requests[0].init.body, /private|household|context|account|calendar/u);
    const markup = renderToStaticMarkup(element);
    assert.match(markup, /Synthetic Comet: The Movie/);
    assert.match(markup, /Interest · Synthetic Comet/);
    assert.match(markup, /TMDB requires logo and attribution in an About or Credits area/);
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("mounted Life Pulse locally matches Politics interests against the synthetic federal bill page", async () => {
  const restoreFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ url: String(input), init });
    if (String(input) !== "/api/v1/life-pulse/legislation") throw new Error(`Unexpected Life Pulse request ${String(input)}`);
    return syntheticJSONResponse({
      provider: "Congress.gov API v3",
      attribution: "Congress.gov · Library of Congress",
      attributionUrl: "https://www.congress.gov/",
      retrievedAt: "2026-11-20T15:00:00Z",
      topics: [{ category: "politics", term: "Synthetic housing" }],
      items: [{ congress: 119, billType: "HR", billNumber: "42", title: "Synthetic housing bill",
        latestAction: "Referred to committee", latestActionDate: "2026-11-19",
        url: "https://www.congress.gov/bill/119th-congress/house-bill/42", matchedTerms: ["Synthetic housing"] }],
      scannedCount: 250, providerCount: 300, truncated: true, readOnly: true, rawDataRetained: false,
    });
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic")
      .props.onChange({ currentTarget: { value: "Synthetic housing" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Interest 1 category")
      .props.onChange({ currentTarget: { value: "politics" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add life context").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Context 1 matching words")
      .props.onChange({ currentTarget: { value: "Synthetic private household detail" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Check federal bill actions").props.onClick();
    for (let index = 0; index < 10; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    assert.equal(requests.length, 1);
    assert.equal(requests[0].url, "/api/v1/life-pulse/legislation");
    assert.equal(requests[0].init.method, "POST");
    assert.equal(requests[0].init.headers["X-BHG-Owner-Started"], "true");
    assert.deepEqual(JSON.parse(requests[0].init.body), { topics: [{ category: "politics", term: "Synthetic housing" }] });
    assert.doesNotMatch(requests[0].init.body, /private household detail|Synthetic private/);
    const markup = renderToStaticMarkup(element);
    assert.match(markup, /Synthetic housing bill/);
    assert.match(markup, /Referred to committee/);
    assert.match(markup, /matched against 250 bills/);
    assert.match(markup, /Open the official Congress\.gov bill record/);
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("Life Pulse protected interests accept thirty-two reviewed phrases and reject larger lists", () => {
  const topics = Array.from({ length: 32 }, (_, index) => ({ category: "other", term: `Synthetic owner interest ${index + 1}` }));
  assert.equal(lifePulsePreferences.isLifePulsePreferencePayload({ schema_version: 1, topics }), true);
  assert.equal(lifePulsePreferences.isLifePulsePreferencePayload({ schema_version: 1, topics: [...topics, { category: "other", term: "Synthetic owner interest 33" }] }), false);
});

test("Life Pulse supports 32 owner-curated context notes and blocks a thirty-third", () => {
  const app = mountLifePulse();
  let element = app.render();
  for (let index = 0; index < lifePulse.LIFE_PULSE_CONTEXT_NOTE_LIMIT; index += 1) {
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add life context").props.onClick();
    element = app.render();
  }
  assert.match(renderToStaticMarkup(element), /32\/32 temporary life context notes · stay in this tab/);
  const addButton = findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add life context");
  assert.equal(addButton.props.disabled, true);
  addButton.props.onClick();
  element = app.render();
  assert.match(renderToStaticMarkup(element), /32\/32 temporary life context notes · stay in this tab/);
  assert.equal(findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Context 33 matching words"), undefined);
  app.close();
});

test("saved Life Pulse preferences require an owner session and exact synthetic readback", async () => {
  const ownerBinding = `owner:${"a".repeat(64)}`;
  const preferences = { schema_version: 1, topics: [
    { category: "sports", term: "Seattle Storm" },
    { category: "politics", term: "Synthetic city council" },
    { category: "entertainment", term: "Synthetic music festival" },
    { category: "hobbies", term: "Community gardening" },
  ] };
  const baseline = { owner_binding: ownerBinding, store_id: "synthetic-interest-store", store_revision: 3, preference_revision: 0 };
  const savedSnapshot = { ...baseline, store_revision: 4, preference_revision: 1, digest: "b".repeat(64), preferences };
  const calls = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    calls.push({ url, init });
    if (url === "/api/v1/owner-session/status") return syntheticJSONResponse({ verified: true });
    if (url === "/api/v1/life-pulse/preferences" && init.method === "GET") return syntheticJSONResponse(baseline);
    if (url === "/api/v1/life-pulse/preferences" && init.method === "PUT") return syntheticJSONResponse({
      snapshot: savedSnapshot,
      receipt: { owner_binding: ownerBinding, store_id: baseline.store_id, committed_store_revision: 4, preference_revision: 1, digest: savedSnapshot.digest },
    });
    throw new Error(`Unexpected synthetic fetch ${url}`);
  };

  const loaded = await lifePulsePreferences.loadProtectedLifePulsePreferences(fetcher);
  assert.deepEqual(loaded, baseline);
  const saved = await lifePulsePreferences.saveProtectedLifePulsePreferences(loaded, preferences, fetcher);
  assert.deepEqual(saved, savedSnapshot);
  const write = calls.find((call) => call.init.method === "PUT");
  assert.equal(write.init.credentials, "same-origin");
  assert.equal(write.init.cache, "no-store");
  assert.deepEqual(JSON.parse(write.init.body), {
    expected_store_id: baseline.store_id,
    expected_store_revision: baseline.store_revision,
    expected_preference_revision: baseline.preference_revision,
    preferences,
  });
  assert.doesNotMatch(write.init.body, /private message|account|calendar|article body/i);
  assert.equal(calls.filter((call) => call.url === "/api/v1/owner-session/status").length, 2);

  const unverifiedCalls = [];
  const unverifiedFetcher = async (input) => {
    unverifiedCalls.push(String(input));
    return syntheticJSONResponse({ verified: false });
  };
  await assert.rejects(lifePulsePreferences.loadProtectedLifePulsePreferences(unverifiedFetcher), /Verify the current BHG owner session/u);
  assert.deepEqual(unverifiedCalls, ["/api/v1/owner-session/status"]);
});

test("forgetting saved Life Pulse interests reports current-store deletion without claiming backup erasure", async () => {
  const ownerBinding = `owner:${"c".repeat(64)}`;
  const baseline = { owner_binding: ownerBinding, store_id: "synthetic-interest-store", store_revision: 8, preference_revision: 2,
    digest: "d".repeat(64), preferences: { schema_version: 1, topics: [{ category: "news", term: "Synthetic local headlines" }] } };
  const calls = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    calls.push({ url, init });
    if (url === "/api/v1/owner-session/status") return syntheticJSONResponse({ verified: true });
    if (url === "/api/v1/life-pulse/preferences" && init.method === "DELETE") return syntheticJSONResponse({
      owner_binding: ownerBinding, store_id: baseline.store_id, store_revision: 9,
      removed: true, absent_from_store: true, backups_inspected: false, complete: false,
    });
    throw new Error(`Unexpected synthetic fetch ${url}`);
  };

  const forgotten = await lifePulsePreferences.forgetProtectedLifePulsePreferences(baseline, fetcher);
  assert.deepEqual(forgotten, { owner_binding: ownerBinding, store_id: baseline.store_id, store_revision: 9, preference_revision: 0 });
  const removal = calls.find((call) => call.init.method === "DELETE");
  assert.deepEqual(JSON.parse(removal.init.body), {
    expected_store_id: baseline.store_id, expected_store_revision: 8, expected_preference_revision: 2,
  });
});

test("Plaid Life Pulse context keeps only reviewed transaction descriptions and rejects a changing source", async () => {
  const expectedItem = { itemID: "AbC123Qw9", tokenGeneration: 2, syncRevision: 4, pageCount: 1 };
  const index = { items: [{ item_id: "AbC123Qw9", token_generation: 2, sync_revision: 4, page_count: 1 }] };
  const projection = { item_id: "AbC123Qw9", sync_revision: 4, transactions: [{
    date: "2026-11-19", name: "Synthetic Orchard purchase", merchant_name: "Synthetic Orchard",
    amount: "12.34", currency_code: "USD", pending: false,
  }] };
  const calls = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    calls.push({ url, init });
    if (url === "/api/v1/owner-session/status") return syntheticJSONResponse({ verified: true });
    if (url === "/api/v1/finance/plaid/items") return syntheticJSONResponse(index);
    if (url === "/api/v1/finance/plaid/items/AbC123Qw9/transactions") return syntheticJSONResponse(projection);
    throw new Error(`Unexpected synthetic request ${url}`);
  };
  const context = await lifePulsePlaid.loadLifePulsePlaidTransactionContext(expectedItem, fetcher);
  assert.deepEqual(context.items, [{ id: "AbC123Qw9:0", description: "Synthetic Orchard purchase", state: "posted" }]);
  assert.match(context.projectionSHA256, /^[0-9a-f]{64}$/u);
  assert.doesNotMatch(JSON.stringify(context), /12\.34|2026-11-19|USD|transaction_id|account_id/iu);
  assert.ok(calls.every((call) => call.init.credentials === "same-origin" && call.init.cache === "no-store"));

  let indexRead = 0;
  const changingFetcher = async (input) => {
    const url = String(input);
    if (url === "/api/v1/owner-session/status") return syntheticJSONResponse({ verified: true });
    if (url === "/api/v1/finance/plaid/items") {
      indexRead += 1;
      return syntheticJSONResponse(indexRead === 1 ? index : { items: [{ ...index.items[0], sync_revision: 5 }] });
    }
    if (url === "/api/v1/finance/plaid/items/AbC123Qw9/transactions") return syntheticJSONResponse(projection);
    throw new Error(`Unexpected synthetic request ${url}`);
  };
  await assert.rejects(() => lifePulsePlaid.loadLifePulsePlaidTransactionContext(expectedItem, changingFetcher), /changed while its transaction descriptions were opened/u);
  assert.equal(indexRead, 2);
});

test("mounted saved-interest controls load, exact-save edits, and forget only the protected preference record", async () => {
  const restoreFetch = globalThis.fetch;
  const ownerBinding = `owner:${"e".repeat(64)}`;
  const storeID = "synthetic-mounted-interest-store";
  const initialPreferences = { schema_version: 1, topics: [{ category: "sports", term: "Synthetic Seattle Storm" }] };
  const initialSnapshot = { owner_binding: ownerBinding, store_id: storeID, store_revision: 12, preference_revision: 4,
    digest: "a".repeat(64), preferences: initialPreferences };
  const editedPreferences = { schema_version: 1, topics: [{ category: "sports", term: "Synthetic Seattle Storm playoffs" }] };
  const savedSnapshot = { owner_binding: ownerBinding, store_id: storeID, store_revision: 13, preference_revision: 5,
    digest: "b".repeat(64), preferences: editedPreferences };
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    const url = String(input);
    requests.push({ url, init });
    if (url === "/api/v1/owner-session/status") return syntheticJSONResponse({ verified: true });
    if (url === "/api/v1/life-pulse/preferences" && init.method === "GET") return syntheticJSONResponse(initialSnapshot);
    if (url === "/api/v1/life-pulse/preferences" && init.method === "PUT") return syntheticJSONResponse({
      snapshot: savedSnapshot,
      receipt: { owner_binding: ownerBinding, store_id: storeID, committed_store_revision: 13,
        preference_revision: 5, digest: savedSnapshot.digest },
    });
    if (url === "/api/v1/life-pulse/preferences" && init.method === "DELETE") return syntheticJSONResponse({
      owner_binding: ownerBinding, store_id: storeID, store_revision: 14,
      removed: true, absent_from_store: true, backups_inspected: false, complete: false,
    });
    throw new Error(`Unexpected synthetic fetch ${url}`);
  };

  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Load saved interests").props.onClick();
    for (let index = 0; index < 16; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();
    const topicInput = findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic");
    assert.equal(topicInput.props.value, "Synthetic Seattle Storm");
    topicInput.props.onChange({ currentTarget: { value: "Synthetic Seattle Storm playoffs" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Save these interests").props.onClick();
    for (let index = 0; index < 16; index += 1) await new Promise((resolve) => setImmediate(resolve));

    const write = requests.find((request) => request.init.method === "PUT");
    assert.ok(write);
    assert.deepEqual(JSON.parse(write.init.body), {
      expected_store_id: storeID, expected_store_revision: 12, expected_preference_revision: 4,
      preferences: editedPreferences,
    });
    element = app.render();
    assert.match(renderToStaticMarkup(element), /Saved 1 interest phrases to protected BHG storage and verified the exact readback/);
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Forget saved interests").props.onClick();
    for (let index = 0; index < 16; index += 1) await new Promise((resolve) => setImmediate(resolve));

    const removal = requests.find((request) => request.init.method === "DELETE");
    assert.ok(removal);
    assert.deepEqual(JSON.parse(removal.init.body), {
      expected_store_id: storeID, expected_store_revision: 13, expected_preference_revision: 5,
    });
    const finalMarkup = renderToStaticMarkup(app.render());
    assert.match(finalMarkup, /No saved record/);
    assert.match(finalMarkup, /Backup erasure is not verified/);
    assert.doesNotMatch(finalMarkup, /Synthetic Seattle Storm playoffs/);
    assert.equal(requests.some((request) => /source|account|article/i.test(String(request.init.body ?? ""))), false);
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("Continuity context loads a text-free index, opens one exact version, and rejects stale versions", async () => {
  const bodyText = "[SYNTHETIC] The owner plans to watch a fictional Storm game with family.";
  const digest = createHash("sha256").update(bodyText).digest("hex");
  const storeID = "continuity-synthetic-store";
  const revision = 7;
  const etag = `"continuity-${storeID}-${revision}"`;
  const indexPayload = {
    store_id: storeID,
    revision,
    items: [{
      id: "continuity-synthetic-note",
      kind: "note",
      version: 2,
      title: "Synthetic Storm family note",
      topic: "sports and family",
      valid_from: "2026-11-19",
      valid_until: "2026-12-01",
      saved_at: "2026-11-19T18:00:00Z",
      body_sha256: digest,
    }],
    retention: "process_session_only",
    recovery: "not_recovered_after_restart",
    vault_qualification: "not_qualified",
  };
  const openedPayload = {
    store_id: storeID,
    revision,
    item_id: "continuity-synthetic-note",
    kind: "note",
    version: 2,
    title: "Synthetic Storm family note",
    topic: "sports and family",
    valid_from: "2026-11-19",
    valid_until: "2026-12-01",
    saved_at: "2026-11-19T18:00:00Z",
    body_text: bodyText,
    body_sha256: digest,
    truncated: false,
  };
  const calls = [];
  const fetcher = async (input, init = {}) => {
    calls.push({ input: String(input), init });
    if (String(input) === "/api/v1/owner-session/status") return syntheticJSONResponse({ verified: true });
    if (String(input) === "/api/v1/life-pulse/continuity-index") return syntheticJSONResponse(indexPayload, 200, { ETag: etag });
    if (String(input) === "/api/v1/life-pulse/continuity-items/continuity-synthetic-note") return syntheticJSONResponse(openedPayload, 200, { ETag: etag });
    throw new Error(`Unexpected synthetic fetch ${String(input)}`);
  };

  const index = await lifePulse.loadLifePulseContinuitySourceIndex(fetcher);
  assert.equal(index.items.length, 1);
  assert.equal(index.items[0].bodySHA256, digest);
  assert.equal("body_text" in indexPayload.items[0], false);
  const opened = await lifePulse.openLifePulseContinuityContextItem(index, index.items[0].id, fetcher);
  assert.equal(opened.bodyText, bodyText);
  assert.equal(opened.storeID, storeID);
  assert.equal(opened.revision, revision);
  const openCall = calls.find((call) => call.input.endsWith("/continuity-synthetic-note"));
  assert.equal(openCall.init.method, "GET");
  assert.equal(openCall.init.cache, "no-store");
  assert.equal(openCall.init.headers["If-Match"], etag);
  assert.equal(openCall.init.headers["X-BHG-Continuity-Version"], "2");
  assert.equal(openCall.init.headers["X-BHG-Continuity-Body-SHA256"], digest);

  const staleFetcher = async (input) => String(input) === "/api/v1/owner-session/status"
    ? syntheticJSONResponse({ verified: true })
    : syntheticJSONResponse({ error: "changed" }, 412);
  await assert.rejects(lifePulse.openLifePulseContinuityContextItem(index, index.items[0].id, staleFetcher), /changed/);
});

test("local calendar projection keeps only reviewed event fields and computes a content fingerprint", async () => {
  const source = [
    "BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//BHG synthetic fixture//EN",
    "BEGIN:VTIMEZONE", "TZID:America/New_York", "END:VTIMEZONE",
    "BEGIN:VEVENT", "UID:synthetic-event-id", "DTSTART;TZID=America/New_York:20261202T100000",
    "DTEND;TZID=America/New_York:20261202T110000", "SUMMARY:Synthetic WNBA ", " coverage",
    "LOCATION:Synthetic Boston\\, MA", "DESCRIPTION:SECRET SYNTHETIC MESSAGE BODY",
    "ATTENDEE;CN=Synthetic Owner:mailto:owner@example.test", "ORGANIZER:mailto:organizer@example.test",
    "URL:https://example.test/private-event", "END:VEVENT", "END:VCALENDAR",
  ].join("\r\n");
  const file = syntheticCalendarFile(source);
  const files = await lifePulseCalendar.parseLifePulseCalendarFiles([file], [], digestSyntheticBytes, "America/New_York");

  assert.equal(files.length, 1);
  assert.equal(files[0].sizeBytes, file.size);
  assert.equal(files[0].digest, createHash("sha256").update(new TextEncoder().encode(source)).digest("hex"));
  assert.equal(files[0].events[0].id, `${files[0].digest}:1`);
  assert.equal(files[0].events[0].title, "Synthetic WNBA coverage");
  assert.equal(files[0].events[0].location, "Synthetic Boston, MA");
  assert.equal(files[0].events[0].startsAt, "2026-12-02 10:00 America/New_York");
  assert.equal(files[0].events[0].endsAt, "2026-12-02 11:00 America/New_York");
  assert.equal(files[0].events[0].startTime, "10:00");
  assert.equal(files[0].events[0].durationMinutes, 60);
  assert.equal(files[0].events[0].sourceDigest, files[0].digest);
  assert.equal(files[0].events[0].status, "confirmed");
  assert.equal(files[0].events[0].sequence, 0);
  assert.equal(files[0].events[0].recurring, false);
  assert.equal(files[0].events[0].eligibleForPlan, true);
  assert.match(files[0].events[0].uidFingerprint, /^[a-f0-9]{64}$/u);
  assert.doesNotMatch(JSON.stringify(files[0]), /SECRET SYNTHETIC MESSAGE BODY|synthetic-event-id|example\.test|owner@example|organizer@example/);
});

test("local calendar dates in the first century are validated without JavaScript year coercion", async () => {
  const source = [
    "BEGIN:VCALENDAR", "VERSION:2.0", "BEGIN:VEVENT",
    "DTSTART:00990101T000000Z", "DTEND:00990101T010000Z", "SUMMARY:Synthetic historical date",
    "END:VEVENT", "END:VCALENDAR",
  ].join("\r\n");
  const parsed = await lifePulseCalendar.parseLifePulseCalendarFiles([syntheticCalendarFile(source)], [], digestSyntheticBytes);
  assert.equal(parsed[0].events[0].startsAt, "0099-01-01 00:00 UTC");
  assert.equal(parsed[0].events[0].endsAt, "0099-01-01 01:00 UTC");
});

test("local calendar import rejects duplicate files, hostile encodings, and unsafe bounds", async () => {
  const source = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nEND:VCALENDAR\r\n";
  const file = syntheticCalendarFile(source);
  const parsed = await lifePulseCalendar.parseLifePulseCalendarFiles([file], [], digestSyntheticBytes);
  await assert.rejects(
    () => lifePulseCalendar.parseLifePulseCalendarFiles([file], parsed, digestSyntheticBytes),
    /already loaded/,
  );
  await assert.rejects(
    () => lifePulseCalendar.parseLifePulseCalendarFiles(Array.from({ length: 5 }, () => file), [], digestSyntheticBytes),
    /no more than 4/,
  );
  await assert.rejects(
    () => lifePulseCalendar.parseLifePulseCalendarFiles([{ size: (1 << 20) + 1, arrayBuffer: async () => new ArrayBuffer(0) }], [], digestSyntheticBytes),
    /1 MiB/,
  );
  await assert.rejects(
    () => lifePulseCalendar.parseLifePulseCalendarFiles([{
      size: 1,
      arrayBuffer: async () => Uint8Array.of(0xff).buffer,
    }], [], digestSyntheticBytes),
    /valid UTF-8/,
  );
  const tooManyEvents = ["BEGIN:VCALENDAR", "VERSION:2.0"];
  for (let index = 0; index < 101; index += 1) {
    tooManyEvents.push("BEGIN:VEVENT", `SUMMARY:Synthetic event ${index}`, "END:VEVENT");
  }
  tooManyEvents.push("END:VCALENDAR");
  await assert.rejects(
    () => lifePulseCalendar.parseLifePulseCalendarFiles([syntheticCalendarFile(tooManyEvents.join("\r\n"))], [], digestSyntheticBytes),
    /no more than 100 events/,
  );
});

test("saved Gmail source loading reads a text-free index before an explicitly opened thread", async () => {
  const source = syntheticGmailSourceSummary();
  const calls = [];
  const fetcher = async (input, init = {}) => {
    calls.push({ url: String(input), init });
    if (String(input) === "/api/v1/owner-session/status") return new Response(JSON.stringify({ verified: true }), { status: 200 });
    if (String(input) === "/api/v1/gmail/sources?limit=100") {
      return new Response(JSON.stringify({ sources: [source], limit: 100 }), { status: 200 });
    }
    if (String(input) === `/api/v1/gmail/sources/${source.source_ref}`) {
      return new Response(JSON.stringify(syntheticGmailSourceDetail(source)), { status: 200 });
    }
    throw new Error(`Unexpected saved Gmail request ${String(input)}`);
  };

  const index = await lifePulse.loadLifePulseGmailSourceIndex(fetcher);
  assert.equal(index.sources[0].sourceRef, source.source_ref);
  assert.equal(calls.some((call) => call.url.includes("/gmail/sources/") && call.url !== "/api/v1/gmail/sources?limit=100"), false);
  assert.ok(calls.every((call) => call.init.method === "GET" && call.init.cache === "no-store" && call.init.credentials === "same-origin"));
  await assert.rejects(
    () => lifePulse.loadLifePulseGmailSourceIndex(async () => new Response(JSON.stringify({ verified: false }), { status: 200 })),
    /owner session/,
  );

  const thread = await lifePulse.loadLifePulseGmailSourceThread(source.source_ref, fetcher);
  assert.equal(thread.messages.length, 2);
  assert.equal(thread.messages[0].bodyText.length, 4000);
  assert.match(thread.messages[0].bodyText, /^Synthetic Boston school context/);
  assert.doesNotMatch(thread.messages[0].bodyText, /TAILSHOULDNOTMATCH/);
  assert.doesNotMatch(JSON.stringify(thread), /sender@example|TAILSHOULDNOTMATCH|account_fingerprint|provider_message/);
});

test("Life Pulse query builder quotes terms, removes duplicates, and rejects search operators", () => {
  assert.equal(lifePulse.buildLifePulseSearchQuery([
    { category: "sports", term: " Seattle   Mariners " },
    { category: "sports", term: "Seattle Mariners" },
    { category: "culture", term: "Synth Pop" },
  ]), '("Seattle Mariners" OR "Synth Pop")');
  assert.throws(() => lifePulse.buildLifePulseSearchQuery([{ category: "sports", term: `WNBA" OR domain:example.test` }]));
  assert.throws(() => lifePulse.buildLifePulseSearchQuery([{ category: "money", term: "credit card" }]));
});

test("Life Pulse ranks only transparent literal interest and local context matches", () => {
  const articles = [
    { title: "A Synthetic city council preview", url: "https://news.example.test/local", domain: "news.example.test" },
    { title: "The WNBA visits Boston", url: "https://news.example.test/sports", domain: "news.example.test" },
    { title: "Unrelated synthetic headline", url: "https://news.example.test/other", domain: "news.example.test" },
  ];
  const ranked = lifePulse.rankLifePulseArticles(articles,
    [{ category: "sports", term: "WNBA" }],
    [{ domain: "travel-places", text: "Boston trip" }, { domain: "people-community", text: "city council" }]);
  assert.equal(ranked[0].title, "The WNBA visits Boston");
  assert.deepEqual(ranked[0].topicMatches.map((topic) => topic.term), ["WNBA"]);
  assert.deepEqual(ranked[0].contextMatches.map((match) => match.domain), ["travel-places"]);
  assert.equal(ranked[1].title, "A Synthetic city council preview");
  assert.deepEqual(ranked[1].contextMatches.map((match) => match.domain), ["people-community"]);
  assert.equal(ranked[2].title, "Unrelated synthetic headline");
  assert.equal(ranked[2].contextMatches.length, 0);
});

test("custom life-area labels stay local and context suggestions use only the reviewed note phrase", () => {
  const ranked = lifePulse.rankLifePulseArticles(
    [{ title: "A Synthetic Boston family travel update", url: "https://news.example.test/travel", domain: "news.example.test" }],
    [],
    [{ domain: "custom", lifeAreaLabel: "Family travel", text: "Boston trip logistics" }],
  );
  assert.deepEqual(ranked[0].contextMatches.map((match) => match.lifeAreaLabel), ["Family travel"]);
  assert.deepEqual(lifePulse.suggestLifePulseTopics([
    { domain: "custom", lifeAreaLabel: "Family travel", text: "Boston trip logistics" },
  ]), [{ category: "other", term: "Boston trip logistics" }]);
});

test("context suggestions use reviewed phrases, map life areas, and filter duplicates and invalid operators", () => {
  assert.deepEqual(lifePulse.suggestLifePulseTopics([
    { domain: "travel-places", text: "Private body stays local", label: "Boston trip", searchPhrase: "Boston trip travel" },
    { domain: "money-shopping", text: "Private bank details", label: "Mortgage rates" },
    { domain: "health-wellbeing", text: "Private health detail", label: "Community health" },
    { domain: "other", text: "ignore", label: `Seattle" OR domain:example.test` },
  ], [{ category: "local", term: "Boston trip travel" }]), [
    { category: "business", term: "Mortgage rates" },
    { category: "health", term: "Community health" },
  ]);
  assert.deepEqual(lifePulse.suggestLifePulseTopics([
    { domain: "sports-fandom", text: "Synthetic season note", label: "Seattle Storm" },
    { domain: "politics-civic-life", text: "Synthetic policy note", label: "Seattle City Council" },
    { domain: "news-current-events", text: "Synthetic world note", label: "Arctic shipping" },
    { domain: "culture-entertainment", text: "Synthetic music note", label: "Synth Pop" },
  ]), [
    { category: "sports", term: "Seattle Storm" },
    { category: "politics", term: "Seattle City Council" },
    { category: "world", term: "Arctic shipping" },
    { category: "entertainment", term: "Synth Pop" },
  ]);
});

test("saved Passport context requires a verified owner session and an exact store revision", async () => {
  const calls = [];
  const fetcher = async (path, init) => {
    calls.push({ path, init });
    if (path === "/api/v1/owner-session/status") {
      return new Response(JSON.stringify({ verified: true, expires_at: "2026-11-18T14:00:00Z" }), { status: 200 });
    }
    return new Response(JSON.stringify({
      store_id: "synthetic-store", revision: 7,
      items: [{ id: "synthetic-item-1", kind: "note", versions: [{
        number: 1, title: "Synthetic Boston trip", body: "Boston travel in November", topic: "travel",
        saved_at: "2026-11-18T12:00:00Z", provenance: {
          source_id: "synthetic-source-1", source_sha256: "a".repeat(64), quote_sha256: "b".repeat(64), start_byte: 0, end_byte: 10,
        },
      }] }],
    }), { status: 200, headers: { ETag: '"passport-synthetic-store-7"' } });
  };
  const snapshot = await lifePulse.loadLifePulseProtectedContext(fetcher, Date.parse("2026-11-18T12:30:00Z"));
  assert.deepEqual(snapshot, {
    storeID: "synthetic-store", revision: 7,
    items: [{ id: "synthetic-item-1", kind: "note", version: 1, title: "Synthetic Boston trip", body: "Boston travel in November", topic: "travel", validUntil: "", sourceID: "synthetic-source-1", sourceSHA256: "a".repeat(64) }],
  });
  assert.deepEqual(calls.map((call) => call.path), ["/api/v1/owner-session/status", "/api/v1/passport/context/items"]);
  assert.equal(calls[1].init.cache, "no-store");
  assert.equal(calls[1].init.credentials, "same-origin");

  await assert.rejects(() => lifePulse.loadLifePulseProtectedContext(async () => new Response(JSON.stringify({ verified: false }), { status: 200 })), /owner session is unavailable/);
  await assert.rejects(() => lifePulse.loadLifePulseProtectedContext(async (path) => path === "/api/v1/owner-session/status"
    ? new Response(JSON.stringify({ verified: true }), { status: 200 })
    : new Response(JSON.stringify({ store_id: "synthetic-store", revision: 7, items: [] }), { status: 200, headers: { ETag: '"passport-synthetic-store-6"' } })), /revision did not match/);
  await assert.rejects(() => lifePulse.loadLifePulseProtectedContext(async (path) => path === "/api/v1/owner-session/status"
    ? new Response(JSON.stringify({ verified: true }), { status: 200 })
    : new Response(JSON.stringify({
      store_id: "synthetic-store", revision: 7,
      items: [{ id: "synthetic-item-bad-date", kind: "note", versions: [{
        number: 1, title: "Synthetic date test", body: "Synthetic body", saved_at: "2026-11-18T12:00:00Z", valid_until: "2026-02-31",
      }] }],
    }), { status: 200, headers: { ETag: '"passport-synthetic-store-7"' } })), /invalid saved-context snapshot/);
});

test("accepted-plan context is owner-session bound, current-only, and omits financial amounts from matching text", async () => {
  const calls = [];
  const snapshot = syntheticAcceptedPlanSnapshot();
  const fetcher = async (path, init) => {
    calls.push({ path, init });
    if (path === "/api/v1/owner-session/status") return new Response(JSON.stringify({ verified: true }), { status: 200 });
    return new Response(JSON.stringify(snapshot), { status: 200 });
  };
  const context = await lifePulse.loadLifePulseAcceptedPlanContext(fetcher);
  assert.deepEqual(calls.map((call) => call.path), ["/api/v1/owner-session/status", "/api/v1/accepted-plan"]);
  assert.equal(calls[1].init.cache, "no-store");
  assert.equal(calls[1].init.credentials, "same-origin");
  assert.equal(context.storeID, "synthetic-accepted-plan-store");
  assert.equal(context.revision, 7);
  assert.equal(context.planRevision, 1);
  assert.deepEqual(context.items.map((item) => item.kind), ["goal", "trip", "goal"]);
  assert.match(context.items[0].body, /Synthetic Boston garden/);
  assert.doesNotMatch(context.items[0].body, /9000|100/);
  assert.match(context.items[1].body, /Boston/);
  assert.match(context.items[1].body, /Synthetic community garden visit/);
  assert.equal(context.items[1].domain, "travel-places");
  assert.equal(context.items[2].domain, "work-learning");
  await assert.rejects(() => lifePulse.loadLifePulseAcceptedPlanContext(async () => new Response(JSON.stringify({ verified: false }), { status: 200 })), /owner session/);
});

test("household-plan context is owner-session bound and projects only selected workday text", async () => {
  const calls = [];
  const snapshot = syntheticHouseholdPlanSnapshot();
  const fetcher = async (path, init) => {
    calls.push({ path, init });
    if (path === "/api/v1/owner-session/status") return new Response(JSON.stringify({ verified: true }), { status: 200 });
    return new Response(JSON.stringify(snapshot), { status: 200 });
  };
  const context = await lifePulse.loadLifePulseHouseholdPlanContext(fetcher);
  assert.deepEqual(calls.map((call) => call.path), ["/api/v1/owner-session/status", "/api/v1/household-plan"]);
  assert.equal(calls[1].init.cache, "no-store");
  assert.equal(calls[1].init.credentials, "same-origin");
  assert.equal(context.storeID, "synthetic-household-store");
  assert.equal(context.revision, 9);
  assert.equal(context.planRevision, 3);
  assert.equal(context.digest, "f".repeat(64));
  assert.deepEqual(context.items.map((item) => [item.kind, item.domain]), [
    ["household", "home-household"], ["work", "work-learning"], ["household", "family-relationships"],
  ]);
  assert.match(context.items[0].body, /Synthetic science fair project/);
  assert.match(context.items[1].body, /Synthetic library shift/);
  assert.match(context.items[2].body, /Synthetic North School/);
  const matchText = context.items.map((item) => item.body).join(" ");
  assert.doesNotMatch(matchText, /2026-11-19|2026-11-20|09:00|17:00|15:30|22|coordination detail/);
  await assert.rejects(() => lifePulse.loadLifePulseHouseholdPlanContext(async () => new Response(JSON.stringify({ verified: false }), { status: 200 })), /owner session/);
});

test("mounted Life Pulse sends selected interests only and ranks against page-local context", async () => {
  const restoreFetch = globalThis.fetch;
  let requestURL = "";
  let requestBody = "";
  globalThis.fetch = async (input, init = {}) => {
    requestURL = String(input);
    requestBody = init.body ?? "";
    return new Response(JSON.stringify({
      provider: "GDELT DOC 2.0",
      attribution: "The GDELT Project",
      attributionUrl: "https://www.gdeltproject.org/",
      query: '("WNBA")',
      topics: [{ category: "sports", term: "WNBA" }],
      retrievedAt: "2026-11-18T12:30:00Z",
      articles: [{ title: "WNBA team announces synthetic Boston visit", url: "https://news.example.test/synthetic-boston", domain: "news.example.test", seenAt: "2026-11-18T12:25:00Z" }],
      readOnly: true,
      rawDataRetained: false,
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic")
      .props.onChange({ currentTarget: { value: "WNBA" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Interest 1 category")
      .props.onChange({ currentTarget: { value: "sports" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add life context").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Context 1 matching words")
      .props.onChange({ currentTarget: { value: "Boston trip" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Context 1 life area")
      .props.onChange({ currentTarget: { value: "custom" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Context 1 custom life area")
      .props.onChange({ currentTarget: { value: "Family travel" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Search these interests").props.onClick();
    for (let index = 0; index < 8; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    assert.equal(requestURL, "/api/v1/life-pulse/search");
    assert.equal(JSON.parse(requestBody).topics[0].term, "WNBA");
    assert.doesNotMatch(requestBody, /Boston trip|Family travel|custom/);
    const markup = renderToStaticMarkup(element);
    assert.match(markup, /WNBA team announces synthetic Boston visit/);
    assert.match(markup, /Life context · Family travel/);
    assert.match(markup, /Retrieved 11\/18\/2026/);
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("mounted Life Pulse matches only selected local calendar title and location", async () => {
  const restoreFetch = globalThis.fetch;
  let requestBody = "";
  globalThis.fetch = async (input, init = {}) => {
    if (String(input) === "/api/v1/life-pulse/search") requestBody = init.body ?? "";
    return new Response(JSON.stringify({
      provider: "GDELT DOC 2.0", attribution: "The GDELT Project", attributionUrl: "https://www.gdeltproject.org/",
      query: '("WNBA")', topics: [{ category: "sports", term: "WNBA" }], retrievedAt: "2026-11-18T12:30:00Z",
      articles: [
        { title: "WNBA event near Boston", url: "https://news.example.test/boston", domain: "news.example.test" },
        { title: "WNBA event on 2026-12-02 at 10:00", url: "https://news.example.test/date", domain: "news.example.test" },
      ],
      readOnly: true, rawDataRetained: false,
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic")
      .props.onChange({ currentTarget: { value: "WNBA" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Interest 1 category")
      .props.onChange({ currentTarget: { value: "sports" } });
    element = app.render();

    const calendarText = [
      "BEGIN:VCALENDAR", "VERSION:2.0", "BEGIN:VEVENT", "DTSTART;TZID=America/New_York:20261202T100000",
      "DTEND;TZID=America/New_York:20261202T110000", "SUMMARY:Synthetic school-board hearing",
      "LOCATION:Boston", "DESCRIPTION:WNBA confidential source details", "URL:https://example.test/private",
      "END:VEVENT", "END:VCALENDAR",
    ].join("\r\n");
    const file = syntheticCalendarFile(calendarText);
    const input = findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Load local iCalendar files");
    assert.equal(input.props.accept, ".ics,text/calendar");
    input.props.onChange({ currentTarget: { files: [file], value: "selected" } });
    for (let index = 0; index < 8; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    const eventChoice = findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Use calendar event Synthetic school-board hearing");
    assert.ok(eventChoice, renderToStaticMarkup(element));
    eventChoice.props.onChange({ currentTarget: { checked: true } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Calendar event Synthetic school-board hearing life area")
      .props.onChange({ currentTarget: { value: "people-community" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Search these interests").props.onClick();
    for (let index = 0; index < 8; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    assert.deepEqual(JSON.parse(requestBody), { topics: [{ category: "sports", term: "WNBA" }] });
    assert.doesNotMatch(requestBody, /Boston|school-board|2026|10:00|confidential|example\.test/);
    const markup = renderToStaticMarkup(element);
    const matchedCalendarRows = markup.match(/Calendar event · Synthetic school-board hearing/g) ?? [];
    assert.equal(matchedCalendarRows.length, 1, markup);
    const dateOnlyArticle = [...markup.matchAll(/<article class="life-pulse-article">[\s\S]*?<\/article>/gu)]
      .map((match) => match[0]).find((article) => article.includes("WNBA event on 2026-12-02 at 10:00"));
    assert.ok(dateOnlyArticle, markup);
    assert.doesNotMatch(dateOnlyArticle, /Calendar event/);
    assert.match(markup, /Start: 2026-12-02 10:00 America\/New_York/);
    assert.doesNotMatch(markup, /WNBA confidential source details|private-event/);
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("mounted Life Pulse opens saved Gmail threads only on request and revalidates selected messages", async () => {
  const restoreFetch = globalThis.fetch;
  const source = syntheticGmailSourceSummary();
  let indexReadCount = 0;
  let threadReadCount = 0;
  let requestBody = "";
  globalThis.fetch = async (input, init = {}) => {
    const url = String(input);
    if (url === "/api/v1/owner-session/status") return new Response(JSON.stringify({ verified: true }), { status: 200 });
    if (url === "/api/v1/gmail/sources?limit=100") {
      indexReadCount += 1;
      return new Response(JSON.stringify({ sources: [source], limit: 100 }), { status: 200 });
    }
    if (url === `/api/v1/gmail/sources/${source.source_ref}`) {
      threadReadCount += 1;
      return new Response(JSON.stringify(syntheticGmailSourceDetail(source)), { status: 200 });
    }
    if (url === "/api/v1/life-pulse/search") {
      requestBody = init.body ?? "";
      return new Response(JSON.stringify({
        provider: "GDELT DOC 2.0", attribution: "The GDELT Project", attributionUrl: "https://www.gdeltproject.org/",
        query: '("WNBA")', topics: [{ category: "sports", term: "WNBA" }], retrievedAt: "2026-11-19T09:30:00Z",
        articles: [
          { title: "WNBA update near Boston", url: "https://news.example.test/boston", domain: "news.example.test" },
          { title: "WNBA story about TAILSHOULDNOTMATCH", url: "https://news.example.test/tail", domain: "news.example.test" },
        ],
        readOnly: true, rawDataRetained: false,
      }), { status: 200, headers: { "Content-Type": "application/json" } });
    }
    throw new Error(`Unexpected Life Pulse request ${url}`);
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic")
      .props.onChange({ currentTarget: { value: "WNBA" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Interest 1 category")
      .props.onChange({ currentTarget: { value: "sports" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Load saved Gmail sources").props.onClick();
    for (let index = 0; index < 8; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();
    assert.equal(indexReadCount, 1);
    assert.equal(threadReadCount, 0, "loading the source index must not open any message body");

    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Open this exact saved thread").props.onClick();
    for (let index = 0; index < 8; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();
    assert.equal(threadReadCount, 1);
    const firstMessage = findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Use saved Gmail message 1 from thread 1");
    assert.ok(firstMessage, renderToStaticMarkup(element));
    firstMessage.props.onChange({ currentTarget: { checked: true } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Saved Gmail message 1 life area")
      .props.onChange({ currentTarget: { value: "family-relationships" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Search these interests").props.onClick();
    for (let index = 0; index < 12; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    assert.equal(indexReadCount, 2, "search must re-read the text-free source index");
    assert.equal(threadReadCount, 2, "search must re-read the exact selected thread");
    assert.deepEqual(JSON.parse(requestBody), { topics: [{ category: "sports", term: "WNBA" }] });
    assert.doesNotMatch(requestBody, /Boston|school invitation|synthetic-saved-source|gm-msg-|TAILSHOULDNOTMATCH/);
    const markup = renderToStaticMarkup(element);
    assert.match(markup, /Gmail message · Synthetic school invitation · source synthetic-saved-source-01 · digest aaaaaaaaaaaa · Family and relationships/);
    const tailArticle = [...markup.matchAll(/<article class="life-pulse-article">[\s\S]*?<\/article>/gu)]
      .map((match) => match[0]).find((article) => article.includes("TAILSHOULDNOTMATCH"));
    assert.ok(tailArticle, markup);
    assert.doesNotMatch(tailArticle, /Gmail message/);
    assert.doesNotMatch(markup, /sender@example\.test|TAILSHOULDNOTMATCH(?=.{0,20}Review matching text)/);
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("mounted Life Pulse matches a selected synthetic finance description without account fields", async () => {
  const restoreFetch = globalThis.fetch;
  let requestBody = "";
  globalThis.fetch = async (input, init = {}) => {
    if (String(input) === "/api/v1/life-pulse/search") requestBody = init.body ?? "";
    return new Response(JSON.stringify({
      provider: "GDELT DOC 2.0", attribution: "The GDELT Project", attributionUrl: "https://www.gdeltproject.org/",
      query: '("WNBA")', topics: [{ category: "sports", term: "WNBA" }], retrievedAt: "2026-11-19T09:30:00Z",
      articles: [
        { title: "WNBA report about Synthetic pending card hold", url: "https://news.example.test/hold", domain: "news.example.test" },
        { title: "WNBA report about checking ending 0412", url: "https://news.example.test/account", domain: "news.example.test" },
      ],
      readOnly: true, rawDataRetained: false,
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic")
      .props.onChange({ currentTarget: { value: "WNBA" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Interest 1 category")
      .props.onChange({ currentTarget: { value: "sports" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Load synthetic finance example").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Use synthetic finance description 1")
      .props.onChange({ currentTarget: { checked: true } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Search these interests").props.onClick();
    for (let index = 0; index < 8; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    assert.deepEqual(JSON.parse(requestBody), { topics: [{ category: "sports", term: "WNBA" }] });
    assert.doesNotMatch(requestBody, /pending card hold|0412|103000|100000|60000|synthetic-hold-pending/);
    const markup = renderToStaticMarkup(element);
    assert.match(markup, /Life context · Money and purchases · Synthetic finance example/);
    const accountArticle = [...markup.matchAll(/<article class="life-pulse-article">[\s\S]*?<\/article>/gu)]
      .map((match) => match[0]).find((article) => article.includes("checking ending 0412"));
    assert.ok(accountArticle, markup);
    assert.doesNotMatch(accountArticle, /Life context · Money and purchases/);
    assert.doesNotMatch(markup, /Checking · ending 0412|Current balance|Available balance|Manually expected pay deposit/);
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("dated priorities revalidate selected Gmail while blocked Calendar coverage stays separate", async () => {
  const restoreFetch = globalThis.fetch;
  const source = syntheticGmailSourceSummary();
  const gmailDate = new Date(2026, 10, 19, 3, 30).toISOString();
  const gmailThread = syntheticGmailSourceDetail(source);
  gmailThread.thread.messages[0].date = gmailDate;
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    const url = String(input);
    requests.push({ url, init });
    if (url === "/api/v1/owner-session/status") return new Response(JSON.stringify({ verified: true }), { status: 200 });
    if (url === "/api/v1/gmail/sources?limit=100") return new Response(JSON.stringify({ sources: [source], limit: 100 }), { status: 200 });
    if (url === `/api/v1/gmail/sources/${source.source_ref}`) return new Response(JSON.stringify(gmailThread), { status: 200 });
    throw new Error(`Unexpected request ${url}`);
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    const calendarPanel = findElement(element, (candidate) => candidate.type === googleCalendarPanel.GoogleCalendarSourcePanel);
    assert.ok(calendarPanel);
    calendarPanel.props.onEventsChange([{
      id: "google-event-stale", title: "Synthetic stale Google event", location: "", startsAt: "2026-11-19 09:00 UTC", endsAt: "2026-11-19 10:00 UTC",
      sourceDigest: "d".repeat(64), uidFingerprint: "e".repeat(64), sequence: 1, status: "confirmed", recurring: false,
      sourceProvider: "google_calendar", startDate: "2026-11-19", startTime: "09:00", timeZone: "UTC", durationMinutes: 60,
      eligibleForPlan: true, planEligibilityReason: "",
    }]);
    calendarPanel.props.onSelectEvent("google-event-stale", "other");
    calendarPanel.props.onCoverageChange({ state: "blocked", blocker: "protected_storage_qualification" });
    element = app.render();
    const localCalendarText = [
      "BEGIN:VCALENDAR", "VERSION:2.0", "BEGIN:VEVENT", "UID:synthetic-local-priority-01",
      "DTSTART:20261119T100000", "DTEND:20261119T103000", "SUMMARY:Synthetic local appointment",
      "END:VEVENT", "BEGIN:VEVENT", "UID:synthetic-local-priority-all-day-01",
      "DTSTART;VALUE=DATE:20261119", "DTEND;VALUE=DATE:20261120", "SUMMARY:Synthetic all-day reminder",
      "END:VEVENT", "END:VCALENDAR",
    ].join("\r\n");
    const localCalendarInput = findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Load local iCalendar files");
    localCalendarInput.props.onChange({ currentTarget: { files: [syntheticCalendarFile(localCalendarText)], value: "selected" } });
    for (let index = 0; index < 8; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();
    const localAppointmentChoice = findElement(element, (candidate) => candidate.type === "input"
      && candidate.props["aria-label"] === "Use calendar event Synthetic local appointment");
    assert.ok(localAppointmentChoice, renderToStaticMarkup(element));
    localAppointmentChoice.props.onChange({ currentTarget: { checked: true } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Use calendar event Synthetic all-day reminder")
      .props.onChange({ currentTarget: { checked: true } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Date for priorities brief")
      .props.onChange({ currentTarget: { value: "2026-11-19" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Load saved Gmail sources").props.onClick();
    for (let index = 0; index < 8; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Open this exact saved thread").props.onClick();
    for (let index = 0; index < 8; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Use saved Gmail message 1 from thread 1")
      .props.onChange({ currentTarget: { checked: true } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Build dated priorities brief").props.onClick();
    for (let index = 0; index < 12; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    let markup = renderToStaticMarkup(element);
    const briefElement = findElement(element, (candidate) => candidate.props["aria-label"] === "Selected source items for 2026-11-19");
    assert.ok(briefElement);
    const briefMarkup = renderToStaticMarkup(briefElement);
    assert.match(markup, /Morning priorities/u);
    assert.match(markup, /Google Calendar coverage: unavailable because setup is blocked at protected owner storage/u);
    assert.match(markup, /Synthetic school invitation/u);
    assert.ok(markup.includes(gmailDate), markup);
    assert.match(markup, /synthetic-saved-source-01 · message gm-msg-/u);
    assert.match(markup, /Revalidated 1 explicitly selected saved Gmail source/u);
    assert.match(markup, /Synthetic local appointment/u);
    assert.match(markup, /Synthetic all-day reminder/u);
    assert.match(markup, /All day · 2026-11-19/u);
    assert.match(markup, /Local iCalendar/u);
    assert.match(markup, /Google Calendar is unavailable at its BHG setup gate/u);
    assert.match(markup, /no previously loaded Google Calendar event is included in this brief/u);
    assert.doesNotMatch(briefMarkup, /Synthetic stale Google event/u, "cached Google events are excluded from the brief after the independent readiness gate blocks");
    assert.match(markup, /Explicitly selected saved Gmail sources were revalidated separately and remain usable/u);
    const allDayIndex = markup.indexOf("Synthetic all-day reminder");
    const gmailIndex = markup.indexOf("Synthetic school invitation");
    const timedCalendarIndex = markup.indexOf("Synthetic local appointment");
    assert.ok(allDayIndex >= 0 && allDayIndex < gmailIndex && gmailIndex < timedCalendarIndex,
      "all-day items sort at local midnight, then actual Gmail/local instants sort in local time");
    assert.equal(requests.filter(({ url }) => url.includes("/google-calendar/") || url.includes("/oauth") || url.includes("/life-pulse/search")).length, 0,
      "the date brief performs no Calendar account/event, OAuth, public-search, or provider request");
    assert.equal(requests.filter(({ url }) => url === "/api/v1/gmail/sources?limit=100").length, 2,
      "the selected Gmail source index is revalidated at brief generation");
    assert.equal(requests.filter(({ url }) => url === `/api/v1/gmail/sources/${source.source_ref}`).length, 2,
      "the exact selected Gmail thread is reread before its dated entry is shown");

    calendarPanel.props.onCoverageChange({ state: "unavailable" });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Build dated priorities brief").props.onClick();
    for (let index = 0; index < 12; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();
    markup = renderToStaticMarkup(element);
    const unavailableBriefElement = findElement(element, (candidate) => candidate.props["aria-label"] === "Selected source items for 2026-11-19");
    assert.ok(unavailableBriefElement);
    const unavailableBriefMarkup = renderToStaticMarkup(unavailableBriefElement);
    assert.match(markup, /Google Calendar coverage: setup status could not be confirmed; no Calendar coverage is claimed/u,
      "the unavailable Calendar state stays explicit");
    assert.match(markup, /Google Calendar setup or account status could not be confirmed, so no previously loaded Google Calendar event is included/u,
      "the unavailable state explains why cached Calendar events are omitted");
    assert.match(markup, /Synthetic school invitation/u,
      "the explicitly selected Gmail source remains usable when Calendar status is unavailable");
    assert.match(markup, /Synthetic local appointment/u,
      "the separately selected local iCalendar event remains usable when Google status is unavailable");
    assert.doesNotMatch(unavailableBriefMarkup, /Synthetic stale Google event/u,
      "the unavailable state also excludes previously loaded Google events from the brief");

    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Clear Gmail index, messages, and selections from this tab").props.onClick();
    markup = renderToStaticMarkup(app.render());
    assert.doesNotMatch(markup, /Synthetic school invitation|Revalidated 1 explicitly selected saved Gmail source/u,
      "clearing Gmail removes its derived dated brief from this tab");
    assert.match(markup, /Google Calendar coverage: setup status could not be confirmed; no Calendar coverage is claimed/u,
      "the independent Calendar coverage state remains visible");
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("dated priorities keeps selected local calendar items when Gmail revalidation fails", async () => {
  const restoreFetch = globalThis.fetch;
  const source = syntheticGmailSourceSummary();
  const thread = syntheticGmailSourceDetail(source);
  const threadUrl = "/api/v1/gmail/sources/" + source.source_ref;
  let indexReads = 0;
  let threadReads = 0;
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    const url = String(input);
    requests.push({ url, init });
    if (url === "/api/v1/owner-session/status") return new Response(JSON.stringify({ verified: true }), { status: 200 });
    if (url === "/api/v1/gmail/sources?limit=100") {
      indexReads += 1;
      const currentSource = indexReads === 1 ? source : { ...source, sha256: "f".repeat(64) };
      return new Response(JSON.stringify({ sources: [currentSource], limit: 100 }), { status: 200 });
    }
    if (url === threadUrl) {
      threadReads += 1;
      return new Response(JSON.stringify(thread), { status: 200 });
    }
    throw new Error("Unexpected request " + url);
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    const calendarPanel = findElement(element, (candidate) => candidate.type === googleCalendarPanel.GoogleCalendarSourcePanel);
    assert.ok(calendarPanel);
    calendarPanel.props.onCoverageChange({ state: "blocked", blocker: "protected_storage_qualification" });
    element = app.render();
    const localCalendarText = [
      "BEGIN:VCALENDAR", "VERSION:2.0", "BEGIN:VEVENT", "UID:synthetic-local-after-gmail-change",
      "DTSTART:20261119T100000", "DTEND:20261119T103000", "SUMMARY:Synthetic independent local meeting",
      "END:VEVENT", "END:VCALENDAR",
    ].join("\r\n");
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Load local iCalendar files")
      .props.onChange({ currentTarget: { files: [syntheticCalendarFile(localCalendarText)], value: "selected" } });
    for (let index = 0; index < 8; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();
    const localSelection = findElement(element, (candidate) => candidate.type === "input"
      && candidate.props["aria-label"] === "Use calendar event Synthetic independent local meeting");
    localSelection.props.onChange({ currentTarget: { checked: true } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Date for priorities brief")
      .props.onChange({ currentTarget: { value: "2026-11-19" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Load saved Gmail sources").props.onClick();
    for (let index = 0; index < 8; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Open this exact saved thread").props.onClick();
    for (let index = 0; index < 8; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Use saved Gmail message 1 from thread 1")
      .props.onChange({ currentTarget: { checked: true } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Build dated priorities brief").props.onClick();
    for (let index = 0; index < 12; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    const markup = renderToStaticMarkup(element);
    assert.match(markup, /A selected saved Gmail source could not be revalidated/u);
    assert.match(markup, /Gmail selections were cleared and no Gmail items were included/u);
    assert.match(markup, /Synthetic independent local meeting/u);
    assert.doesNotMatch(markup, /Synthetic school invitation/u);
    assert.equal(indexReads, 2);
    assert.equal(threadReads, 1, "changed Gmail is rejected before another thread read");
    assert.equal(findElement(element, (candidate) => candidate.type === "input"
      && candidate.props["aria-label"] === "Use calendar event Synthetic independent local meeting").props.checked, true,
    "the independent local calendar selection remains active");
    assert.equal(requests.filter(({ url }) => url.includes("/google-calendar/") || url.includes("/oauth") || url.includes("/life-pulse/search")).length, 0,
      "the partial dated brief makes no Calendar account/event, OAuth, public-search, or provider request");
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("mounted Life Pulse matches an explicitly selected Plaid Sandbox description locally only", async () => {
  const restoreFetch = globalThis.fetch;
  const requests = [];
  const itemIndex = { items: [{ item_id: "AbC123Qw9", token_generation: 2, sync_revision: 4, page_count: 1 }] };
  const transactions = { item_id: "AbC123Qw9", sync_revision: 4, transactions: [{
    date: "2026-11-19", name: "Synthetic garden shop", amount: "12.34", currency_code: "USD", pending: false,
  }] };
  globalThis.fetch = async (input, init = {}) => {
    const url = String(input);
    requests.push({ url, body: init.body ?? "", cache: init.cache, credentials: init.credentials });
    if (url === "/api/v1/owner-session/status") return syntheticJSONResponse({ verified: true });
    if (url === "/api/v1/finance/plaid/items") return syntheticJSONResponse(itemIndex);
    if (url === "/api/v1/finance/plaid/items/AbC123Qw9/transactions") return syntheticJSONResponse(transactions);
    if (url === "/api/v1/life-pulse/search") return syntheticJSONResponse({
      provider: "GDELT DOC 2.0", attribution: "The GDELT Project", attributionUrl: "https://www.gdeltproject.org/",
      query: '("WNBA")', topics: [{ category: "sports", term: "WNBA" }], retrievedAt: "2026-11-20T12:30:00Z",
      articles: [{ title: "WNBA players visit a Synthetic garden shop", url: "https://news.example.test/synthetic-garden", domain: "news.example.test" }],
      readOnly: true, rawDataRetained: false,
    });
    throw new Error(`Unexpected synthetic request ${url}`);
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic")
      .props.onChange({ currentTarget: { value: "WNBA" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Interest 1 category")
      .props.onChange({ currentTarget: { value: "sports" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Load saved Plaid Sandbox sources").props.onClick();
    for (let index = 0; index < 10; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();
    assert.equal(requests.some((request) => request.url.includes("link-token") || request.url.includes("/sync")), false);
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Open transaction descriptions").props.onClick();
    for (let index = 0; index < 12; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();
    const transactionChoice = findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Use Plaid Sandbox transaction Synthetic garden shop");
    assert.ok(transactionChoice, renderToStaticMarkup(element));
    transactionChoice.props.onChange({ currentTarget: { checked: true } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Search these interests").props.onClick();
    for (let index = 0; index < 20; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    const searchRequest = requests.find((request) => request.url === "/api/v1/life-pulse/search");
    assert.ok(searchRequest);
    assert.deepEqual(JSON.parse(searchRequest.body), { topics: [{ category: "sports", term: "WNBA" }] });
    assert.doesNotMatch(searchRequest.body, /Synthetic garden shop|12\.34|2026-11-19|AbC123Qw9|transaction/u);
    assert.equal(requests.some((request) => request.url.startsWith("https://")), false);
    assert.ok(requests.filter((request) => request.url === "/api/v1/finance/plaid/items").length >= 4, "the owner-bound source index is checked before the local read and again before search");
    const markup = renderToStaticMarkup(element);
    assert.match(markup, /Plaid Sandbox · Synthetic garden shop · sync revision 4 · Money and purchases/);
    assert.doesNotMatch(markup, /12\.34 USD|AbC123Qw9/);
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("mounted Life Pulse lets the owner select Passport items for local matching only", async () => {
  const restoreFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    const url = String(input);
    requests.push({ url, body: init.body ?? "", cache: init.cache, credentials: init.credentials });
    if (url === "/api/v1/owner-session/status") return new Response(JSON.stringify({ verified: true }), { status: 200 });
    if (url === "/api/v1/passport/context/items") return new Response(JSON.stringify({
      store_id: "synthetic-store", revision: 4,
      items: [{ id: "synthetic-trip", kind: "note", versions: [
        { number: 1, title: "Synthetic travel note", body: "A prior synthetic travel detail", topic: "travel", saved_at: "2026-11-17T12:00:00Z" },
        { number: 2, title: "Synthetic Boston trip", body: "Boston trip with a synthetic itinerary", topic: "travel",
          saved_at: "2026-11-18T12:00:00Z", provenance: {
            source_id: "synthetic-source-trip", source_sha256: "c".repeat(64), quote_sha256: "d".repeat(64), start_byte: 0, end_byte: 10,
          },
        },
      ] }],
    }), { status: 200, headers: { ETag: '"passport-synthetic-store-4"' } });
    return new Response(JSON.stringify({
      provider: "GDELT DOC 2.0", attribution: "The GDELT Project", attributionUrl: "https://www.gdeltproject.org/",
      query: '("WNBA")', topics: [{ category: "sports", term: "WNBA" }], retrievedAt: "2026-11-18T12:30:00Z",
      articles: [{ title: "WNBA team announces synthetic Boston visit", url: "https://news.example.test/synthetic-boston", domain: "news.example.test" }],
      readOnly: true, rawDataRetained: false,
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic").props.onChange({ currentTarget: { value: "WNBA" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Interest 1 category").props.onChange({ currentTarget: { value: "sports" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Load saved context").props.onClick();
    for (let index = 0; index < 30; index += 1) await new Promise((resolve) => setTimeout(resolve, 5));
    element = app.render();
    const savedContextCheckbox = findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Use saved context Synthetic Boston trip");
    assert.ok(savedContextCheckbox, renderToStaticMarkup(element));
    savedContextCheckbox.props.onChange({ currentTarget: { checked: true } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Saved context Synthetic Boston trip life area")
      .props.onChange({ currentTarget: { value: "travel-places" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Search these interests").props.onClick();
    for (let index = 0; index < 12; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    const searchRequest = requests.find((request) => request.url === "/api/v1/life-pulse/search");
    assert.ok(searchRequest);
    assert.equal(JSON.parse(searchRequest.body).topics[0].term, "WNBA");
    assert.doesNotMatch(searchRequest.body, /Boston trip|synthetic-trip|synthetic-source-trip/);
    assert.equal(requests.filter((request) => request.url === "/api/v1/passport/context/items").length, 2);
    const markup = renderToStaticMarkup(element);
    assert.match(markup, /Saved context · Synthetic Boston trip · item synthetic-trip · v2 · store synthetic-store@4 · Travel and places/);
    assert.match(markup, /source synthetic-source-trip/);
    assert.match(markup, /SHA-256 cccccccccccc/);
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("mounted Life Pulse matches an explicitly selected accepted-plan item locally and blocks changed plans", async () => {
  const restoreFetch = globalThis.fetch;
  const requests = [];
  const snapshot = syntheticAcceptedPlanSnapshot();
  let acceptedReads = 0;
  globalThis.fetch = async (input, init = {}) => {
    const url = String(input);
    requests.push({ url, body: init.body ?? "", cache: init.cache, credentials: init.credentials });
    if (url === "/api/v1/owner-session/status") return new Response(JSON.stringify({ verified: true }), { status: 200 });
    if (url === "/api/v1/accepted-plan") {
      acceptedReads += 1;
      return new Response(JSON.stringify(snapshot), { status: 200 });
    }
    return new Response(JSON.stringify({
      provider: "GDELT DOC 2.0", attribution: "The GDELT Project", attributionUrl: "https://www.gdeltproject.org/",
      query: '("WNBA")', topics: [{ category: "sports", term: "WNBA" }], retrievedAt: "2026-11-19T12:30:00Z",
      articles: [{ title: "WNBA community visits Boston", url: "https://news.example.test/synthetic-boston", domain: "news.example.test" }],
      readOnly: true, rawDataRetained: false,
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic").props.onChange({ currentTarget: { value: "WNBA" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Interest 1 category").props.onChange({ currentTarget: { value: "sports" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Load accepted plan").props.onClick();
    for (let index = 0; index < 30; index += 1) await new Promise((resolve) => setTimeout(resolve, 5));
    element = app.render();
    const goalChoice = findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Use accepted plan context Goal · Synthetic Boston garden");
    goalChoice.props.onChange({ currentTarget: { checked: true } });
    element = app.render();
    assert.equal(requests.some((request) => request.url === "/api/v1/life-pulse/search"), false);
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Search these interests").props.onClick();
    for (let index = 0; index < 18; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();

    const searchRequest = requests.find((request) => request.url === "/api/v1/life-pulse/search");
    assert.ok(searchRequest);
    assert.equal(acceptedReads, 2);
    assert.equal(JSON.parse(searchRequest.body).topics[0].term, "WNBA");
    assert.doesNotMatch(searchRequest.body, /Boston|garden|today-plan|synthetic-accepted-plan-store|b{12}/i);
    const markup = renderToStaticMarkup(element);
    assert.match(markup, /WNBA community visits Boston/);
    assert.match(markup, /Accepted plan · Goal · Synthetic Boston garden · v1 · store synthetic-accepted-plan-store@7/);
    assert.match(markup, /Review local matching text/);
    app.close();

    const staleApp = mountLifePulse();
    let staleElement = staleApp.render();
    findElement(staleElement, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    staleElement = staleApp.render();
    findElement(staleElement, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic").props.onChange({ currentTarget: { value: "WNBA" } });
    staleElement = staleApp.render();
    findElement(staleElement, (candidate) => candidate.type === "button" && candidate.props.children === "Load accepted plan").props.onClick();
    for (let index = 0; index < 30; index += 1) await new Promise((resolve) => setTimeout(resolve, 5));
    staleElement = staleApp.render();
    findElement(staleElement, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Use accepted plan context Goal · Synthetic Boston garden").props.onChange({ currentTarget: { checked: true } });
    staleElement = staleApp.render();
    const changed = { ...snapshot, store_revision: snapshot.store_revision + 1 };
    const staleRequests = [];
    globalThis.fetch = async (input, init = {}) => {
      const url = String(input);
      staleRequests.push({ url, body: init.body ?? "" });
      if (url === "/api/v1/owner-session/status") return new Response(JSON.stringify({ verified: true }), { status: 200 });
      if (url === "/api/v1/accepted-plan") return new Response(JSON.stringify(changed), { status: 200 });
      return new Response("unexpected public request", { status: 500 });
    };
    findElement(staleElement, (candidate) => candidate.type === "button" && candidate.props.children === "Search these interests").props.onClick();
    for (let index = 0; index < 18; index += 1) await new Promise((resolve) => setImmediate(resolve));
    staleElement = staleApp.render();
    assert.match(renderToStaticMarkup(staleElement), /accepted plan changed since it was loaded/i);
    assert.equal(staleRequests.some((request) => request.url === "/api/v1/life-pulse/search"), false);
    staleApp.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("mounted Life Pulse matches selected household context locally and blocks stale plans", async () => {
  const restoreFetch = globalThis.fetch;
  const requests = [];
  const snapshot = syntheticHouseholdPlanSnapshot();
  let householdReads = 0;
  globalThis.fetch = async (input, init = {}) => {
    const url = String(input);
    requests.push({ url, body: init.body ?? "", cache: init.cache, credentials: init.credentials });
    if (url === "/api/v1/owner-session/status") return new Response(JSON.stringify({ verified: true }), { status: 200 });
    if (url === "/api/v1/household-plan") {
      householdReads += 1;
      return new Response(JSON.stringify(snapshot), { status: 200 });
    }
    return new Response(JSON.stringify({
      provider: "GDELT DOC 2.0", attribution: "The GDELT Project", attributionUrl: "https://www.gdeltproject.org/",
      query: '("WNBA")', topics: [{ category: "sports", term: "WNBA" }], retrievedAt: "2026-11-19T12:30:00Z",
      articles: [{ title: "Synthetic WNBA players volunteer at a science fair", url: "https://news.example.test/synthetic-science-fair", domain: "news.example.test" }],
      readOnly: true, rawDataRetained: false,
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic").props.onChange({ currentTarget: { value: "WNBA" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Interest 1 category").props.onChange({ currentTarget: { value: "sports" } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Load household plan").props.onClick();
    for (let index = 0; index < 30; index += 1) await new Promise((resolve) => setTimeout(resolve, 5));
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Use household plan context Home task · Synthetic science fair project")
      .props.onChange({ currentTarget: { checked: true } });
    element = app.render();
    assert.equal(requests.some((request) => request.url === "/api/v1/life-pulse/search"), false);
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Search these interests").props.onClick();
    for (let index = 0; index < 18; index += 1) await new Promise((resolve) => setImmediate(resolve));
    element = app.render();
    const searchRequest = requests.find((request) => request.url === "/api/v1/life-pulse/search");
    assert.ok(searchRequest);
    assert.equal(householdReads, 2);
    assert.equal(JSON.parse(searchRequest.body).topics[0].term, "WNBA");
    assert.doesNotMatch(searchRequest.body, /science fair|synthetic-household-store|household-plan|e{12}|f{12}/i);
    assert.match(renderToStaticMarkup(element), /Household plan · revision 3/);
    const markup = renderToStaticMarkup(element);
    assert.match(markup, /Household plan · Home task · Synthetic science fair project · v3 · store synthetic-household-store@9 · Home and household/);
    assert.doesNotMatch(markup, /Saved context requires an active owner session/);
    assert.ok(requests.filter((request) => request.url === "/api/v1/household-plan").every((request) => request.cache === "no-store" && request.credentials === "same-origin"));
    app.close();

    const staleApp = mountLifePulse();
    let staleElement = staleApp.render();
    findElement(staleElement, (candidate) => candidate.type === "button" && candidate.props.children === "Add an interest").props.onClick();
    staleElement = staleApp.render();
    findElement(staleElement, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Interest 1 topic").props.onChange({ currentTarget: { value: "WNBA" } });
    staleElement = staleApp.render();
    let householdRead = 0;
    const staleRequests = [];
    globalThis.fetch = async (input, init = {}) => {
      const url = String(input);
      staleRequests.push({ url, body: init.body ?? "" });
      if (url === "/api/v1/owner-session/status") return new Response(JSON.stringify({ verified: true }), { status: 200 });
      if (url === "/api/v1/household-plan") {
        householdRead += 1;
        const changed = householdRead > 1 ? { ...snapshot, store_revision: snapshot.store_revision + 1 } : snapshot;
        return new Response(JSON.stringify(changed), { status: 200 });
      }
      return new Response("unexpected public request", { status: 500 });
    };
    findElement(staleElement, (candidate) => candidate.type === "button" && candidate.props.children === "Load household plan").props.onClick();
    for (let index = 0; index < 30; index += 1) await new Promise((resolve) => setTimeout(resolve, 5));
    staleElement = staleApp.render();
    findElement(staleElement, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Use household plan context Home task · Synthetic science fair project")
      .props.onChange({ currentTarget: { checked: true } });
    staleElement = staleApp.render();
    findElement(staleElement, (candidate) => candidate.type === "button" && candidate.props.children === "Search these interests").props.onClick();
    for (let index = 0; index < 18; index += 1) await new Promise((resolve) => setImmediate(resolve));
    staleElement = staleApp.render();
    assert.match(renderToStaticMarkup(staleElement), /household plan changed since it was loaded/i);
    assert.equal(staleRequests.some((request) => request.url === "/api/v1/life-pulse/search"), false);
    staleApp.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

test("mounted Life Pulse requires an explicit add before context-derived search egress", async () => {
  const restoreFetch = globalThis.fetch;
  const requests = [];
  const snapshot = {
    store_id: "synthetic-store", revision: 2,
    items: [{ id: "synthetic-context-item", kind: "note", versions: [{
      number: 1, title: "Synthetic Boston road trip", topic: "travel", body: "PRIVATE BODY salary example", saved_at: "2026-11-18T12:00:00Z",
    }] }],
  };
  globalThis.fetch = async (input, init = {}) => {
    const url = String(input);
    requests.push({ url, body: init.body ?? "" });
    if (url === "/api/v1/owner-session/status") return new Response(JSON.stringify({ verified: true }), { status: 200 });
    if (url === "/api/v1/passport/context/items") return new Response(JSON.stringify(snapshot), { status: 200, headers: { ETag: '"passport-synthetic-store-2"' } });
    return new Response(JSON.stringify({
      provider: "GDELT DOC 2.0", attribution: "The GDELT Project", attributionUrl: "https://www.gdeltproject.org/",
      query: '("Synthetic Boston road trip travel")', topics: [{ category: "local", term: "Synthetic Boston road trip travel" }],
      retrievedAt: "2026-11-18T12:30:00Z", articles: [], readOnly: true, rawDataRetained: false,
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  try {
    const app = mountLifePulse();
    let element = app.render();
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Load saved context").props.onClick();
    for (let index = 0; index < 30; index += 1) await new Promise((resolve) => setTimeout(resolve, 5));
    element = app.render();
    findElement(element, (candidate) => candidate.type === "input" && candidate.props["aria-label"] === "Use saved context Synthetic Boston road trip")
      .props.onChange({ currentTarget: { checked: true } });
    element = app.render();
    findElement(element, (candidate) => candidate.type === "select" && candidate.props["aria-label"] === "Saved context Synthetic Boston road trip life area")
      .props.onChange({ currentTarget: { value: "travel-places" } });
    element = app.render();
    const suggestion = findElement(element, (candidate) => candidate.type === "button" && candidate.props["aria-label"] === "Add interest from context: Synthetic Boston road trip travel");
    assert.ok(suggestion, renderToStaticMarkup(element));
    assert.equal(requests.some((request) => request.url === "/api/v1/life-pulse/search"), false);
    suggestion.props.onClick();
    element = app.render();
    assert.match(renderToStaticMarkup(element), /Synthetic Boston road trip travel/);
    findElement(element, (candidate) => candidate.type === "button" && candidate.props.children === "Search these interests").props.onClick();
    for (let index = 0; index < 20; index += 1) await new Promise((resolve) => setImmediate(resolve));

    const search = requests.find((request) => request.url === "/api/v1/life-pulse/search");
    assert.ok(search);
    assert.deepEqual(JSON.parse(search.body), { topics: [{ category: "local", term: "Synthetic Boston road trip travel" }] });
    assert.doesNotMatch(search.body, /PRIVATE BODY|synthetic-context-item|synthetic-store/);
    app.close();
  } finally {
    globalThis.fetch = restoreFetch;
  }
});

function mountLifePulse() {
  const stateSlots = [];
  const refSlots = [];
  const memoSlots = [];
  let stateIndex = 0;
  let refIndex = 0;
  let memoIndex = 0;
  const sameDependencies = (left, right) => left && right && left.length === right.length
    && left.every((value, index) => Object.is(value, right[index]));
  const hooks = {
    useState(initial) {
      const index = stateIndex++;
      if (!stateSlots[index]) stateSlots[index] = { value: typeof initial === "function" ? initial() : initial };
      return [stateSlots[index].value, (next) => {
        stateSlots[index].value = typeof next === "function" ? next(stateSlots[index].value) : next;
      }];
    },
    useRef(initial) {
      const index = refIndex++;
      if (!refSlots[index]) refSlots[index] = { current: initial };
      return refSlots[index];
    },
    useMemo(factory, dependencies) {
      const index = memoIndex++;
      if (!sameDependencies(memoSlots[index]?.dependencies, dependencies)) {
        memoSlots[index] = { dependencies, value: factory() };
      }
      return memoSlots[index].value;
    },
    useCallback(callback, dependencies) {
      const index = memoIndex++;
      if (!sameDependencies(memoSlots[index]?.dependencies, dependencies)) {
        memoSlots[index] = { dependencies, value: callback };
      }
      return memoSlots[index].value;
    },
    useEffect() {},
  };
  return {
    render() {
      stateIndex = 0;
      refIndex = 0;
      memoIndex = 0;
      const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
      const previous = internals.H;
      try {
        internals.H = hooks;
        return lifePulse.LifePulsePanel();
      } finally {
        internals.H = previous;
      }
    },
    close() {},
  };
}

function syntheticCalendarFile(text) {
  const bytes = new TextEncoder().encode(text);
  return {
    size: bytes.byteLength,
    arrayBuffer: async () => bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength),
  };
}

async function digestSyntheticBytes(bytes) {
  return createHash("sha256").update(bytes).digest("hex");
}

function syntheticGmailSourceSummary() {
  return {
    source_ref: "synthetic-saved-source-01",
    sha256: "a".repeat(64),
    retrieved_at: "2026-11-19T09:00:00Z",
    byte_length: 8192,
    message_count: 2,
  };
}

function syntheticGmailSourceDetail(source = syntheticGmailSourceSummary()) {
  return {
    source,
    thread: {
      source_ref: source.source_ref,
      sha256: source.sha256,
      retrieved_at: source.retrieved_at,
      duplicate: false,
      messages: [
        {
          from: "sender@example.test",
          subject: "Synthetic school invitation",
          date: "2026-11-19T08:30:00Z",
          body_text: `Synthetic Boston school context ${"x".repeat(4000)} TAILSHOULDNOTMATCH`,
          message_ref: `gm-msg-${"1".repeat(64)}`,
        },
        {
          from: "sender@example.test",
          subject: "Synthetic family follow-up",
          date: "2026-11-19T08:45:00Z",
          body_text: "Synthetic private follow-up body.",
          message_ref: `gm-msg-${"2".repeat(64)}`,
        },
      ],
    },
  };
}

function findElement(node, predicate) {
  if (Array.isArray(node)) return node.map((child) => findElement(child, predicate)).find(Boolean);
  if (!React.isValidElement(node)) return undefined;
  if (predicate(node)) return node;
  return findElement(node.props.children, predicate);
}
