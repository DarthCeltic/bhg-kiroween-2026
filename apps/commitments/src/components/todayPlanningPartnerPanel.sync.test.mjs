import assert from "node:assert/strict";
import { File } from "node:buffer";
import { webcrypto } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { Window } from "happy-dom";
import { createServer } from "vite";

let vite;
let planningModule;
let panelModule;
let adaptiveBudgetModule;
let budgetPanelModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  planningModule = await vite.ssrLoadModule("/../shared/today-planning-partner.ts");
  panelModule = await vite.ssrLoadModule("/../shared/TodayPlanningPartnerPanel.tsx");
  adaptiveBudgetModule = await vite.ssrLoadModule("/../shared/adaptive-budget-planning.ts");
  budgetPanelModule = await vite.ssrLoadModule("/src/components/AdaptiveBudgetPlannerPanel.tsx");
});

after(async () => { await vite?.close(); });

test("Plans gives keyboard and screen-reader links to dated, household, trip, goal and Money areas", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.TodayPlanningPartnerPanel, {
    mode: "plans",
    cashflowDetails: React.createElement("p", null, "Synthetic cashflow details"),
    onOpenConnections() {},
  }));
  assert.match(html, /<nav class="today-plan-navigation" aria-label="Plan sections">/u);
  assert.match(html, /<a href="#today-workday-section">Workday and commute<\/a>/u);
  assert.match(html, /<a href="#today-household-tasks">Household tasks<\/a>/u);
  assert.match(html, /<a href="#today-dated-agenda">Dated agenda<\/a>/u);
  assert.match(html, /<a href="#today-calendar-plan">Calendar<\/a>/u);
  assert.match(html, /<a href="#today-trips-bookings">Trips and bookings<\/a>/u);
  assert.match(html, /<a href="#today-training-goals">Training and life goals<\/a>/u);
  assert.match(html, /<a href="#today-money-cashflow">Money · open the 30-day cashflow detail<\/a>/u);
  const destinations = [...html.matchAll(/<a href="#([^"]+)"/gu)].map((match) => match[1]);
  for (const destination of destinations) {
    assert.match(html, new RegExp(`id="${destination}"[^>]*tabindex="-1"`, "u"), `${destination} must exist and receive keyboard focus when opened from its plan link`);
  }
  assert.ok(destinations.some((destination) => destination.startsWith("trip-funding-")), "each trip savings block can be targeted directly");
});

test("calendar attendance keeps a verified source duration during initial parsing and separates exact end from after-end", () => {
  const date = planningModule.DEFAULT_TODAY_PLAN.workDate;
  const source = {
    startDate: date,
    startTime: "15:50",
    timeZone: "America/New_York",
    startsAt: `${date} 15:50 America/New_York`,
    endsAt: `${date} 16:20 America/New_York`,
    durationMinutes: 30,
  };

  const parsing = planningModule.assessCalendarAttendanceWindow(source, "", "");
  assert.equal(parsing.status, "unknown");
  assert.equal(parsing.sourceDurationMinutes, 30, "known source interval length is independent of a not-yet-parsed proposed time");

  const exactEnd = planningModule.assessCalendarAttendanceWindow(source, date, "16:20");
  assert.equal(exactEnd.status, "at-end");
  assert.equal(exactEnd.remainingMinutes, 0);

  const afterEnd = planningModule.assessCalendarAttendanceWindow(source, date, "16:25");
  assert.equal(afterEnd.status, "ended");
  assert.equal(afterEnd.remainingMinutes, 0);
});

test("Today and Plans share tab-memory edits when session storage is blocked, with replacement and sample-exit review", async () => {
  const dom = new Window({ url: "http://localhost/commitments/" });
  const originalSessionStorage = Object.getOwnPropertyDescriptor(dom, "sessionStorage");
  const originalDescriptors = new Map();
  const globalValues = {
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    MouseEvent: dom.MouseEvent,
    MutationObserver: dom.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
    fetch: async (url) => {
      assert.equal(url, "/api/v1/traffic/nyc/sample-segment");
      return {
        ok: true,
        status: 200,
        json: async () => ({
          provider: "NYC DOT Traffic Management Center",
          sourceUrl: "https://linkdata.nyctmc.org/data/LinkSpeedQuery.txt",
          linkId: "4616247",
          segment: "Synthetic stale segment",
          borough: "Bronx",
          sensorRecordPresent: true,
          sourceUpdatedAt: "2026-11-16T12:00:00Z",
          retrievedAt: "2026-11-16T13:00:00Z",
          stale: true,
          disclaimer: "Synthetic source disclaimer.",
          receiptSha256: "synthetic-digest",
        }),
      };
    },
  };
  for (const [key, value] of Object.entries(globalValues)) {
    originalDescriptors.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  Object.defineProperty(dom, "sessionStorage", {
    configurable: true,
    value: {
      getItem: () => null,
      setItem() { throw new Error("synthetic storage quota full"); },
    },
  });
  let root;
  try {
    const seed = planningModule.initialTodayPlanningState();
    seed.draft = planningModule.withHouseholdTasks(seed.draft, [{ id: "synthetic-recycling", title: "Put recycling out", date: seed.draft.workDate, done: false }]);
    seed.accepted = planningModule.clone(seed.draft);
    seed.draft.goal.payPeriods[0].date = "2026-11-23";
    seed.proposalReason = "Synthetic owner-entered payday moved to the next week.";
    assert.equal(planningModule.writeTodayPlanningState(seed), false, "the seed cannot persist to session storage");

    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    root = (await import("react-dom/client")).createRoot(container);
    const renderPanels = () => React.createElement("div", null,
      React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "today" }),
      React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "plans" }),
    );
    await React.act(async () => { root.render(renderPanels()); });

    const headingIDs = [...container.querySelectorAll("h1[id], h2[id], h3[id], h4[id], h5[id], h6[id]")].map((heading) => heading.id);
    const duplicateHeadingIDs = headingIDs.filter((id, index) => headingIDs.indexOf(id) !== index);
    assert.deepEqual(duplicateHeadingIDs, [], "simultaneously mounted planning views have no duplicate heading IDs");

    const findButton = (label) => [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === label);
    const click = async (label) => {
      const button = findButton(label);
      assert.ok(button, `missing mounted button: ${label}; mounted text: ${container.textContent.slice(-1600)}`);
      await React.act(async () => { button.click(); });
    };
    const countText = (value) => container.textContent.split(value).length - 1;
    const storageBoundary = [...container.querySelectorAll(".today-boundary-note")].find((note) => note.textContent.includes("Storage boundary:"));
    assert.ok(countText("Put recycling out") >= 2, "both views read the same in-memory household task at mount");
    assert.match(container.querySelector(".today-overview").textContent, /shared only while this tab is open/u, "the default Today view shows that storage failure loses edits on reload");
    assert.ok(storageBoundary, "the mounted plan includes a storage boundary");
    assert.match(storageBoundary.textContent, /unsaved edits remain in this tab/u, "the mounted plan explains that edits are not saved automatically");
    assert.match(storageBoundary.textContent, /explicitly save accepted or proposed savings, trip, and goal fields for Continuity to read/u, "the mounted plan names the protected cross-app save path");
    assert.match(container.querySelector(".today-partner-footer").textContent, /Unsaved planning edits · this tab only/u, "the footer scopes the tab-local draft label to unsaved edits");
    const paydayReview = container.querySelector(".today-payday-impact");
    assert.ok(paydayReview, "the shared planner surfaces the pending payday impact in its review state");
    assert.match(paydayReview.textContent, /Nov 20, 2026.*Nov 23, 2026/u);
    assert.match(paydayReview.textContent, /Week of Nov 16, 2026.*\$100\.00 before → \$0\.00 proposed/u);
    assert.match(paydayReview.textContent, /Week of Nov 23, 2026.*\$0\.00 before → \$100\.00 proposed/u);
    assert.match(paydayReview.textContent, /Complete a project management certificate/u, "an unchanged goal remains visible beside the payday effect");
    assert.match(paydayReview.textContent, /No account read, transfer, bill payment, or provider action occurred/u);

    await click("Check sensor");
    const trafficStatus = container.querySelector(".today-traffic-observation");
    assert.ok(trafficStatus);
    assert.match(trafficStatus.textContent, /Stale observation withdrawn/u, "a stale public observation is explicitly withdrawn");
    assert.doesNotMatch(trafficStatus.textContent, /Synthetic stale segment|Bronx|Sensor record present/u, "stale segment details are not presented as a live observation");

    await click("Try leaving at 3:45 PM");
    await click("Use 3:45 PM shift end in my plan");
    assert.match(container.textContent, /Your shift now ends at 3:45 PM in your plan/u, "acceptance describes the selected shift change, not the unchanged pickup");

    const input = container.querySelector(".today-quick-add input");
    assert.ok(input);
    const setValue = Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value").set;
    await React.act(async () => {
      setValue.call(input, "Synthetic follow-up task");
      input.dispatchEvent(new dom.Event("input", { bubbles: true }));
    });
    await click("Add to today");
    assert.ok(countText("Put recycling out") >= 2, "adding a task keeps recycling in both same-tab views");
    assert.ok(countText("Synthetic follow-up task") >= 2, "the new school task appears in both same-tab views");
    const completeSchoolTask = container.querySelector('input[aria-label="Complete Synthetic follow-up task"]');
    assert.ok(completeSchoolTask, "each household task has its own completion action");
    await React.act(async () => { completeSchoolTask.click(); });
    const completedEntries = [...container.querySelectorAll('input[aria-label="Reopen Synthetic follow-up task"]')];
    assert.equal(completedEntries.length, 2, "completing a task updates Today and Plans without replacing recycling");
    await React.act(async () => { completedEntries[0].click(); });
    assert.equal(container.querySelectorAll('input[aria-label="Complete Synthetic follow-up task"]').length, 2, "the task can be reopened independently");

    const editSchoolTask = [...container.querySelectorAll('input[aria-label^="Household task"][aria-label$=" title"]')].find((input) => input.value === "Synthetic follow-up task");
    assert.ok(editSchoolTask, "the Plans editor exposes the stable task id for a targeted edit");
    await React.act(async () => {
      setValue.call(editSchoolTask, "Return signed school form");
      editSchoolTask.dispatchEvent(new dom.Event("input", { bubbles: true }));
    });
    assert.ok(countText("Put recycling out") >= 2, "editing the school task leaves the recycling task intact");
    assert.ok(countText("Return signed school form") >= 2, "the edited task syncs between Today and Plans");
    assert.doesNotMatch(container.textContent, /Synthetic follow-up task/u);
    assert.match(container.textContent, /shared only while this tab is open/u, "the UI explains the reload boundary");

    await click("Start a blank plan");
    assert.match(container.textContent, /This clears the accepted synthetic example, its edits, manual progress, and revision history/u);
    await click("Clear sample and start blank");
    assert.match(container.textContent, /Your blank owner plan is ready/u);
    assert.doesNotMatch(container.textContent, /Return signed school form|Put recycling out/u, "the sample and its tasks are cleared only after confirmation");
    assert.ok(findButton("Add a dated household task"), "the blank Commitments Today agenda offers direct household-task entry");
    await click("Add a dated household task");
    assert.equal(dom.document.activeElement, container.querySelector(".today-overview .today-quick-add input"), "the Commitments Today action focuses its working task field");

    const workDateInput = container.querySelector("#today-work-date");
    assert.ok(workDateInput);
    const originalWorkDate = workDateInput.value;
    await click("Week");
    await click("Plan next week");
    const browsedWeek = container.querySelector("#today-dated-agenda .today-dated-agenda");
    assert.ok(browsedWeek);
    assert.match(browsedWeek.textContent, /Browsing does not change your work date/u);
    const addToBrowsedWeek = [...browsedWeek.querySelectorAll("button")].find((button) => button.textContent.trim() === "Add a dated household task");
    assert.ok(addToBrowsedWeek, "the browsed Week agenda offers a task action in its own view");
    await React.act(async () => { addToBrowsedWeek.click(); });
    const weekTaskForm = container.querySelector('form[aria-label="Add a household task to this week"]');
    assert.ok(weekTaskForm, "the Week action opens an entry form in the browsed agenda");
    const weekTaskTitle = weekTaskForm.querySelector('input[aria-label="Household task title for this week"]');
    const weekTaskDate = weekTaskForm.querySelector('input[aria-label="Household task date in this week"]');
    assert.ok(weekTaskTitle && weekTaskDate);
    assert.equal(dom.document.activeElement, weekTaskTitle, "the Week action focuses the visible title field");
    assert.ok(weekTaskDate.value >= weekTaskDate.min && weekTaskDate.value <= weekTaskDate.max, "the default task date belongs to the displayed week");
    const chosenWeekDate = weekTaskDate.max;
    assert.notEqual(chosenWeekDate, weekTaskDate.value, "the regression uses a selected date different from the default Monday");
    await React.act(async () => {
      setValue.call(weekTaskDate, "");
      weekTaskDate.dispatchEvent(new dom.Event("input", { bubbles: true }));
      weekTaskDate.dispatchEvent(new dom.Event("change", { bubbles: true }));
    });
    assert.equal(weekTaskDate.value, "", "the date can be cleared through a normal change event");
    // Model a native date picker/autofill path where valid title and date
    // values change without React receiving a synthetic input event.
    setValue.call(weekTaskTitle, "Synthetic next-week planning task");
    setValue.call(weekTaskDate, chosenWeekDate);
    assert.equal(weekTaskDate.value, chosenWeekDate, "the date control visibly retains the selected Sunday before submit");
    assert.ok(weekTaskDate.value >= weekTaskDate.min && weekTaskDate.value <= weekTaskDate.max, "the displayed task date remains inside the selected week");
    const addWeekTask = [...weekTaskForm.querySelectorAll("button")].find((button) => button.textContent.trim() === "Add to this week");
    assert.equal(addWeekTask.disabled, false, "current form controls, not stale component state, determine whether the action is reachable");
    await React.act(async () => { addWeekTask.click(); });
    const nextWeekAgenda = container.querySelector("#today-dated-agenda .today-dated-agenda");
    assert.match(nextWeekAgenda.textContent, /Synthetic next-week planning task/u);
    const nextWeekTaskRow = [...nextWeekAgenda.querySelectorAll(".planning-agenda-entry")].find((row) => row.querySelector("strong")?.textContent.trim() === "Synthetic next-week planning task");
    assert.ok(nextWeekTaskRow, "the saved task is a visible row in the browsed Week agenda");
    const expectedDateLabel = new Intl.DateTimeFormat("en-US", { weekday: "short", month: "short", day: "numeric", year: "numeric", timeZone: "UTC" }).format(new Date(`${chosenWeekDate}T12:00:00.000Z`));
    assert.ok(nextWeekTaskRow.textContent.includes(expectedDateLabel), `the browsed Week row shows the selected date ${expectedDateLabel}`);
    assert.ok(nextWeekTaskRow.querySelector('input[type="checkbox"]'), "the household task row retains its completion control");
    assert.ok([...nextWeekAgenda.querySelectorAll("button")].some((button) => button.textContent.trim() === "Add another household task to this week"), "the browsed Week can add another task after the first is saved");
    await click("Add another household task to this week");
    const abandonedWeekForm = container.querySelector('form[aria-label="Add a household task to this week"]');
    assert.ok(abandonedWeekForm);
    await React.act(async () => {
      const abandonedTitle = abandonedWeekForm.querySelector('input[aria-label="Household task title for this week"]');
      setValue.call(abandonedTitle, "Unsubmitted next-week draft");
      abandonedTitle.dispatchEvent(new dom.Event("input", { bubbles: true }));
    });
    const abandonedDate = abandonedWeekForm.querySelector('input[aria-label="Household task date in this week"]');
    const dayAfterWeek = new Date(`${abandonedDate.max}T12:00:00.000Z`);
    dayAfterWeek.setUTCDate(dayAfterWeek.getUTCDate() + 1);
    const outOfRangeDate = dayAfterWeek.toISOString().slice(0, 10);
    setValue.call(abandonedDate, outOfRangeDate);
    await React.act(async () => { abandonedWeekForm.dispatchEvent(new dom.Event("submit", { bubbles: true, cancelable: true })); });
    assert.match(container.querySelector('[role="alert"]')?.textContent ?? "", /Choose a valid date/u,
      "Commitments refuses a field value outside the browsed week instead of saving the stale Monday");
    assert.equal([...container.querySelectorAll(".planning-agenda-entry")].filter((row) => row.querySelector("strong")?.textContent.trim() === "Unsubmitted next-week draft").length, 0,
      "an invalid submitted date creates no household task");
    await click("Previous week");
    assert.equal(container.querySelector('form[aria-label="Add a household task to this week"]'), null, "changing the browsed week closes and clears an unfinished task entry");
    await click("Plan next week");
    assert.match(container.querySelector("#today-dated-agenda .today-dated-agenda").textContent, /Synthetic next-week planning task/u, "browsing away and back keeps the saved task");
    await click("This week");
    assert.doesNotMatch(container.querySelector("#today-dated-agenda .today-dated-agenda").textContent, /Synthetic next-week planning task/u, "returning to This week keeps the next-week task in its distinct week");
    const todayHorizon = [...container.querySelectorAll('.today-horizon-tabs button')].find((button) => button.textContent.trim() === "Today");
    assert.ok(todayHorizon);
    await React.act(async () => { todayHorizon.click(); });
    assert.equal(container.querySelector("#today-work-date").value, originalWorkDate, "adding from a browsed week leaves the plan work date unchanged");
  } finally {
    if (root) await React.act(async () => { root.unmount(); });
    if (originalSessionStorage) Object.defineProperty(dom, "sessionStorage", originalSessionStorage);
    else delete dom.sessionStorage;
    for (const [key, descriptor] of originalDescriptors) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    dom.close();
  }
});

test("repeated planning panels give each screen-reader heading a unique ID", () => {
  const markup = renderToStaticMarkup(React.createElement("div", null,
    React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "today", calendarEvents: [] }),
    React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "plans", calendarEvents: [] }),
  ));
  for (const [sectionPattern, expectedCount] of [
    [/class="today-partner[^"]*" aria-labelledby="([^"]+)"/gu, 2],
    [/class="today-card today-calendar-proposals" aria-labelledby="([^"]+)"/gu, 2],
  ]) {
    const ids = [...markup.matchAll(sectionPattern)].map((match) => match[1]);
    assert.equal(ids.length, expectedCount, `unexpected heading count for ${sectionPattern}`);
    assert.equal(new Set(ids).size, expectedCount);
    for (const id of ids) {
      assert.equal(markup.split(`id="${id}"`).length - 1, 1, `heading target ${id} occurs once`);
    }
  }
});

test("owner-selected commute keeps route text local and sends only rounded weather coordinates after an explicit click", async () => {
  const dom = new Window({ url: "http://localhost/commitments/" });
  const originalDescriptors = new Map();
  let holdNextWeatherResponse = false;
  let releaseHeldWeatherResponse;
  let notifyHeldWeatherRequest = () => {};
  let heldWeatherRequestStarted = Promise.resolve();
  let holdNextTrafficResponse = false;
  let failNextTrafficResponse = false;
  let releaseHeldTrafficResponse;
  let notifyHeldTrafficRequest = () => {};
  let heldTrafficRequestStarted = Promise.resolve();
  let expectedWeatherCoordinates = { latitude: 38.8895, longitude: -77.0353 };
  let weatherLocation = "Washington, DC · coordinates rounded to 0.01°";
  let weatherTimeZone = "America/New_York";
  let weatherSourceUrl = "https://api.weather.gov/gridpoints/LWX/97,71/forecast/hourly";
  let weatherTemperatureF = 63;
  let weatherSummary = "Synthetic rain";
  let weatherPrecipitationPercent = 60;
  const globalValues = {
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    MouseEvent: dom.MouseEvent,
    MutationObserver: dom.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
    crypto: webcrypto,
    File,
    fetch: async (url, options) => {
      if (url === "/api/v1/traffic/nyc/sample-segment") {
        assert.equal(options.method, "GET");
        if (failNextTrafficResponse) {
          failNextTrafficResponse = false;
          return { ok: false, status: 502, json: async () => ({ error: "the public traffic feed request timed out during transport phase tls" }) };
        }
        if (holdNextTrafficResponse) {
          holdNextTrafficResponse = false;
          notifyHeldTrafficRequest();
          return await new Promise((resolve) => { releaseHeldTrafficResponse = resolve; });
        }
        return {
          ok: true,
          status: 200,
          json: async () => ({
            provider: "NYC DOT", sourceUrl: "https://linkdata.nyctmc.org/data/LinkSpeedQuery.txt", linkId: "4616247",
            segment: "Synthetic named Bronx segment", borough: "Bronx", sensorRecordPresent: true,
            sourceUpdatedAt: "2026-11-20T16:00:00Z", retrievedAt: "2026-11-20T16:01:00Z", stale: false,
            disclaimer: "Synthetic sensor fixture only.", receiptSha256: "c".repeat(64),
          }),
        };
      }
      assert.equal(url, "/api/v1/weather/hourly");
      assert.equal(options.method, "POST");
      assert.equal(options.headers["X-BHG-Owner-Started"], "true");
      assert.equal(options.headers["Content-Type"], "application/json");
      const requestBody = JSON.parse(options.body);
      assert.deepEqual(requestBody, expectedWeatherCoordinates, "weather receives only the owner-selected destination coordinates, never route text");
      assert.equal(JSON.stringify(requestBody).includes("Synthetic origin"), false);
      assert.equal(JSON.stringify(requestBody).includes("Synthetic destination"), false);
      if (holdNextWeatherResponse) {
        holdNextWeatherResponse = false;
        notifyHeldWeatherRequest();
        return await new Promise((resolve) => { releaseHeldWeatherResponse = resolve; });
      }
      return {
        ok: true,
        status: 200,
        json: async () => ({
          provider: "National Weather Service",
          location: weatherLocation,
          timeZone: weatherTimeZone,
          sourceUrl: weatherSourceUrl,
          updatedAt: new Date().toISOString(),
          generatedAt: new Date().toISOString(),
          retrievedAt: new Date().toISOString(),
          stale: false,
          readOnly: true,
          rawDataRetained: false,
          periods: [{ startTime: "2026-11-21T17:00:00Z", endTime: "2026-11-21T18:00:00Z", temperatureF: weatherTemperatureF, windSpeedMph: 5, windSpeedKnown: true, precipitationPercent: weatherPrecipitationPercent, summary: weatherSummary }],
          receiptSha256: "synthetic-weather-receipt",
        }),
      };
    },
  };
  for (const [key, value] of Object.entries(globalValues)) {
    originalDescriptors.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  let root;
  try {
    dom.sessionStorage.clear();
    const blankPlan = planningModule.startOwnPlanFromSyntheticExample(planningModule.initialTodayPlanningState(), "2026-11-21");
    blankPlan.draft.weather = {
      ...blankPlan.draft.weather,
      kind: "live",
      source: "National Weather Service",
      sourceURL: "https://api.weather.gov/gridpoints/LWX/97,71/forecast/hourly",
      retrievedAt: "2026-11-20T21:00:00Z",
      updatedAt: "2026-11-20T20:45:00Z",
      validFrom: "2026-11-20T20:00:00Z",
      validUntil: "2026-11-20T21:00:00Z",
      temperatureF: 60,
      windMph: 4,
      feelsLikeF: null,
      feelsLikeBasis: null,
      precipitationPercent: 0,
      summary: "Previous Washington forecast fixture",
      stale: true,
      receiptDigest: "a".repeat(64),
    };
    assert.equal(planningModule.writeTodayPlanningState(blankPlan), true);
    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    root = (await import("react-dom/client")).createRoot(container);
    await React.act(async () => { root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "plans" })); });

    const findMode = (label) => [...container.querySelectorAll('input[name="today-travel-mode"]')].find((input) => input.parentElement?.textContent.trim() === label);
    const officeMode = findMode("Office");
    assert.ok(officeMode);
    await React.act(async () => { officeMode.click(); });
    const sensorButton = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Check sensor");
    assert.ok(sensorButton);
    await React.act(async () => { sensorButton.click(); await new Promise((resolve) => setTimeout(resolve, 30)); });
    assert.equal(container.querySelector(".today-traffic-observation time")?.dateTime, "2026-11-20T16:00:00Z", "a successful read retains its actual source update timestamp");
    failNextTrafficResponse = true;
    await React.act(async () => { sensorButton.click(); await new Promise((resolve) => setTimeout(resolve, 30)); });
    let trafficStatus = container.querySelector(".today-traffic-observation");
    assert.match(trafficStatus?.textContent ?? "", /Stale observation withdrawn/u, "a failed refresh withdraws the prior sensor value from current use");
    assert.deepEqual([...trafficStatus.querySelectorAll("time")].map((node) => node.dateTime), ["2026-11-20T16:00:00Z", "2026-11-20T16:01:00Z"], "the failed refresh keeps the prior source and retrieval times intact");
    assert.match(container.querySelector('[role="alert"]')?.textContent ?? "", /timed out during transport phase tls/u, "the owner sees the bounded TLS-phase failure");
    assert.doesNotMatch(trafficStatus.textContent, /Synthetic named Bronx segment/u, "a failed refresh does not present the last sample as current traffic");

    heldTrafficRequestStarted = new Promise((resolve) => { notifyHeldTrafficRequest = resolve; });
    holdNextTrafficResponse = true;
    await React.act(async () => { sensorButton.click(); });
    await heldTrafficRequestStarted;
    const publicExample = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Use public Bronx example");
    assert.ok(publicExample, "a blank first owner plan offers a named public place instead of requiring coordinates");
    assert.match(container.querySelector(".today-public-place-example")?.textContent ?? "", /No home or profile location is read/u);
    await React.act(async () => { publicExample.click(); });
    releaseHeldTrafficResponse({ ok: true, status: 200, json: async () => ({
      provider: "NYC DOT", sourceUrl: "https://linkdata.nyctmc.org/data/LinkSpeedQuery.txt", linkId: "4616247",
      segment: "Synthetic named Bronx segment", borough: "Bronx", sensorRecordPresent: true,
      sourceUpdatedAt: "2026-11-20T16:00:00Z", retrievedAt: "2026-11-20T16:01:00Z", stale: false,
      disclaimer: "Synthetic sensor fixture only.", receiptSha256: "c".repeat(64),
    }) });
    await React.act(async () => { await new Promise((resolve) => setTimeout(resolve, 30)); });
    assert.equal(container.querySelector(".today-traffic-observation"), null, "a delayed sensor result is cleared with the prior location context");
    failNextTrafficResponse = true;
    await React.act(async () => { sensorButton.click(); await new Promise((resolve) => setTimeout(resolve, 30)); });
    trafficStatus = container.querySelector(".today-traffic-observation");
    assert.match(trafficStatus?.textContent ?? "", /No current traffic observation is available/u, "a failed read with no prior sample remains explicitly unavailable");
    assert.equal(trafficStatus.querySelectorAll("time[datetime^='2026-11-20T16:']").length, 0, "an unavailable response does not invent a source observation time");
    const attemptTime = trafficStatus.querySelector("time")?.dateTime;
    assert.ok(attemptTime && Number.isFinite(Date.parse(attemptTime)), "the failed attempt has its own accurately labeled completion time");
    assert.ok(container.querySelector(".today-public-place-example .today-source-chip"), "the selected example keeps its source label visible");
    assert.match(container.querySelector(".today-public-place-example")?.textContent ?? "", /Source: a public-place example included with BHG/u);
    assert.equal(container.querySelector("#today-commute-origin").value, "Castle Hill Avenue, Bronx, NY");
    assert.equal(container.querySelector("#today-commute-destination").value, "Griswold Avenue, Bronx, NY");
    assert.equal(container.querySelector("#today-forecast-latitude").value, "40.8343");
    assert.equal(container.querySelector("#today-forecast-longitude").value, "-73.8257");
    assert.equal(container.querySelector("#today-work-date").value, "2026-11-21");
    assert.equal(container.querySelector("#today-arrival-time").value, "12:00");
    assert.match(container.querySelector(".today-route-buffers")?.textContent ?? "", /Arrive by 12:00 PM.*Safety buffer 10 min.*Parking and walk 8 min/u);
    const selectedRoute = [...container.querySelectorAll(".today-route-option")].find((option) => option.querySelector("input")?.checked);
    assert.match(selectedRoute?.textContent ?? "", /No-toll route.*29 min/u);
    assert.match(container.querySelector(".today-traffic-box")?.textContent ?? "", /One named segment only\. It is not your route and cannot produce a route ETA/u);
    assert.match(container.querySelector(".today-weather-observation")?.textContent ?? "", /Check the forecast for this public example point/u);
    assert.doesNotMatch(container.textContent, /Previous Washington forecast fixture|LWX\/97,71/u, "selecting the public example clears the previous D.C. observation");

    const setValue = Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value").set;
    const setInput = async (selector, value) => {
      const input = container.querySelector(selector);
      assert.ok(input, `missing ${selector}`);
      await React.act(async () => { setValue.call(input, value); input.dispatchEvent(new dom.Event("input", { bubbles: true })); });
    };
    const startHeldForecast = async () => {
      heldWeatherRequestStarted = new Promise((resolve) => { notifyHeldWeatherRequest = resolve; });
      holdNextWeatherResponse = true;
      const button = [...container.querySelectorAll("button")].find((candidate) => candidate.textContent.trim() === "Check forecast");
      assert.ok(button);
      await React.act(async () => { button.click(); });
      await heldWeatherRequestStarted;
    };
    await setInput("#today-commute-origin", "Synthetic origin");
    await setInput("#today-commute-destination", "Washington, DC");
    await setInput("#today-forecast-latitude", "38.8895");
    await setInput("#today-forecast-longitude", "-77.0353");
    const mapLink = container.querySelector('a[href^="https://www.google.com/maps/dir/"]');
    assert.ok(mapLink, "Maps navigation appears only after both route fields are populated");
    const mapURL = new URL(mapLink.href);
    assert.equal(mapURL.searchParams.get("origin"), "Synthetic origin", "the public example remains editable");
    assert.equal(mapURL.searchParams.get("destination"), "Washington, DC");
    const planStorage = dom.sessionStorage.getItem(planningModule.TODAY_PLAN_STORAGE_KEY) ?? "";
    assert.doesNotMatch(planStorage, /Synthetic origin|Synthetic destination|Castle Hill Avenue|Griswold Avenue|LWX\/97,71/u, "route addresses and the prior D.C. source stay out of plan storage");
    const forecast = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Check forecast");
    assert.ok(forecast);
    await React.act(async () => { forecast.click(); await new Promise((resolve) => setTimeout(resolve, 30)); });
    let weatherText = container.querySelector(".today-weather-observation")?.textContent ?? "";
    assert.match(weatherText, /Washington, DC/u);
    assert.match(container.querySelector(".today-weather-observation")?.textContent ?? "", /Destination time zone · America\/New_York/u);
    assert.match(weatherText, /source fresh/u, "the exact fetched destination and appointment can use a fresh observation");
    assert.match(weatherText, /Bring a rain shell; the forecast shows precipitation/u, "advice is available while the read matches the selection");
    assert.match(container.querySelector(".today-weather-observation a")?.getAttribute("href") ?? "", /^https:\/\/api\.weather\.gov\/gridpoints\/LWX\/97,71\/forecast\/hourly$/u);

    const savedBeforeZoneChange = planningModule.readTodayPlanningState().state;
    const tasksBeforeZoneChange = planningModule.householdTasksFor(savedBeforeZoneChange.draft).map((task) => ({ ...task }));
    const appointmentBeforeZoneChange = { ...savedBeforeZoneChange.draft.workAppointment };
    const zoneChangedState = planningModule.clone(savedBeforeZoneChange);
    zoneChangedState.draft.weather = { ...zoneChangedState.draft.weather, timeZone: "America/Los_Angeles" };
    await React.act(async () => {
      assert.equal(planningModule.writeTodayPlanningState(zoneChangedState, undefined, "synthetic-destination-zone-change"), true);
    });
    weatherText = container.querySelector(".today-weather-observation")?.textContent ?? "";
    assert.match(weatherText, /source not current for this selection/u, "a changed destination zone withdraws the old read from current use");
    assert.match(weatherText, /shown as history; no outfit suggestion is shown/u);
    assert.doesNotMatch(weatherText, /Bring a rain shell/u);

    await setInput("#today-commute-destination", "Griswold Avenue, Bronx, NY");
    await setInput("#today-forecast-latitude", "40.8343");
    await setInput("#today-forecast-longitude", "-73.8257");
    await React.act(async () => { container.querySelector("#today-commute-destination").dispatchEvent(new dom.Event("blur")); });
    weatherText = container.querySelector(".today-weather-observation")?.textContent ?? "";
    assert.match(weatherText, /Washington, DC/u, "the old reading may remain visible as provenance");
    assert.match(weatherText, /not current for this selection/u);
    assert.match(weatherText, /previous destination or appointment selection/u, "the old reading is explicitly labeled as history");
    assert.doesNotMatch(weatherText, /Bring a rain shell/u, "advice for Washington is withdrawn after selecting Griswold Avenue");
    const savedAfterPointChange = planningModule.readTodayPlanningState().state;
    assert.deepEqual(savedAfterPointChange.draft.workAppointment, appointmentBeforeZoneChange, "destination edits preserve the work appointment");
    assert.deepEqual(planningModule.householdTasksFor(savedAfterPointChange.draft), tasksBeforeZoneChange, "destination edits preserve unrelated household tasks");

    expectedWeatherCoordinates = { latitude: 40.8343, longitude: -73.8257 };
    weatherLocation = "Owner-selected forecast point 40.83, -73.83 · coordinates rounded to 0.01°";
    weatherTimeZone = "America/New_York";
    weatherSourceUrl = "https://api.weather.gov/gridpoints/OKX/38,48/forecast/hourly";
    weatherTemperatureF = 42;
    weatherSummary = "Synthetic rain";
    weatherPrecipitationPercent = 60;
    await React.act(async () => {
      [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Check forecast").click();
      await new Promise((resolve) => setTimeout(resolve, 30));
    });
    weatherText = container.querySelector(".today-weather-observation")?.textContent ?? "";
    assert.match(weatherText, /source fresh/u, "a new read for the edited destination restores current status");
    assert.match(weatherText, /Bring a rain shell and warm layer/u);

    await setInput("#today-arrival-time", "12:30");
    weatherText = container.querySelector(".today-weather-observation")?.textContent ?? "";
    assert.match(weatherText, /previous destination or appointment selection/u, "changing appointment time invalidates an already displayed observation even within the same forecast hour");
    assert.doesNotMatch(weatherText, /Bring a rain shell/u);
    assert.deepEqual(planningModule.householdTasksFor(planningModule.readTodayPlanningState().state.draft), tasksBeforeZoneChange, "changing appointment time preserves household tasks");
    await React.act(async () => {
      [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Check forecast").click();
      await new Promise((resolve) => setTimeout(resolve, 30));
    });
    await setInput("#today-work-date", "2026-11-22");
    weatherText = container.querySelector(".today-weather-observation")?.textContent ?? "";
    assert.match(weatherText, /previous destination or appointment selection/u, "changing appointment date invalidates a previously displayed observation");
    assert.doesNotMatch(weatherText, /Bring a rain shell/u);
    const savedAfterAppointmentChange = planningModule.readTodayPlanningState().state.draft;
    assert.equal(savedAfterAppointmentChange.workAppointment.time, "12:30", "date edits preserve the selected appointment time");
    assert.equal(savedAfterAppointmentChange.workAppointment.date, "2026-11-22");
    assert.deepEqual(planningModule.householdTasksFor(savedAfterAppointmentChange), tasksBeforeZoneChange, "date edits preserve household tasks");

    const homeMode = [...container.querySelectorAll('input[name="today-travel-mode"]')].find((input) => input.parentElement?.textContent.includes("Working from home"));
    assert.ok(homeMode, "the travel mode can be changed to home");
    await React.act(async () => { homeMode.click(); });
    assert.ok(container.querySelector(".today-home-work-note"), "working from home removes the commute and location cards");
    assert.equal(container.querySelector("#today-commute-origin"), null);
    assert.equal(container.querySelector("#today-forecast-latitude"), null);
    const officeAgain = findMode("Office");
    assert.ok(officeAgain);
    await React.act(async () => { officeAgain.click(); });
    assert.equal(container.querySelector("#today-commute-origin").value, "", "returning to the office does not restore the previous route address");
    assert.equal(container.querySelector("#today-commute-destination").value, "");
    assert.equal(container.querySelector("#today-forecast-latitude").value, "", "returning to the office does not restore the previous forecast point");
    assert.equal(container.querySelector("#today-forecast-longitude").value, "");

    await setInput("#today-forecast-latitude", "40.8343");
    await setInput("#today-forecast-longitude", "-73.8257");
    await startHeldForecast();
    const homeDuringRead = [...container.querySelectorAll('input[name="today-travel-mode"]')].find((input) => input.parentElement?.textContent.includes("Working from home"));
    await React.act(async () => { homeDuringRead.click(); });
    releaseHeldWeatherResponse({ ok: true, status: 200, json: async () => ({}) });
    await React.act(async () => { await new Promise((resolve) => setTimeout(resolve, 30)); });
    assert.doesNotMatch(container.textContent, /Owner-selected forecast point 40\.83, -73\.83|PUBLIC OBSERVATION/u, "a forecast response arriving after the owner switches home cannot restore location details");

    const officeAfterHome = findMode("Office");
    await React.act(async () => { officeAfterHome.click(); });
    await setInput("#today-forecast-latitude", "40.8343");
    await setInput("#today-forecast-longitude", "-73.8257");
    await startHeldForecast();
    await setInput("#today-forecast-latitude", "40.8400");
    releaseHeldWeatherResponse({ ok: true, status: 200, json: async () => ({}) });
    await React.act(async () => { await new Promise((resolve) => setTimeout(resolve, 30)); });
    assert.doesNotMatch(container.textContent, /Owner-selected forecast point 40\.83, -73\.83|PUBLIC OBSERVATION/u, "a pending forecast response for the previous point cannot become current after its coordinates change");

    await setInput("#today-forecast-latitude", "40.8343");
    await startHeldForecast();
    await setInput("#today-work-date", "2026-11-22");
    releaseHeldWeatherResponse({ ok: true, status: 200, json: async () => ({}) });
    await React.act(async () => { await new Promise((resolve) => setTimeout(resolve, 30)); });
    assert.doesNotMatch(container.textContent, /Owner-selected forecast point 40\.83, -73\.83|PUBLIC OBSERVATION/u, "a forecast response for the previous date is ignored");
  } finally {
    if (root) await React.act(async () => { root.unmount(); });
    for (const [key, descriptor] of originalDescriptors) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    dom.close();
  }
});

test("Commitments Home imports a synthetic meeting and clamps partial attendance to the remaining source interval", async () => {
  const dom = new Window({ url: "http://localhost/commitments/" });
  const originalDescriptors = new Map();
  const globalValues = {
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    MouseEvent: dom.MouseEvent,
    MutationObserver: dom.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
    crypto: webcrypto,
    File,
    fetch: async () => { throw new Error("calendar-only synthetic flow must not make a network request"); },
  };
  for (const [key, value] of Object.entries(globalValues)) {
    originalDescriptors.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  let root;
  try {
    planningModule.writeTodayPlanningState(planningModule.initialTodayPlanningState());
    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    root = (await import("react-dom/client")).createRoot(container);
    await React.act(async () => { root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "today" })); });

    const findButton = (label) => [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === label);
    const click = async (label) => {
      const button = findButton(label);
      assert.ok(button, `missing mounted button: ${label}; mounted text: ${container.textContent.slice(-1800)}`);
      await React.act(async () => {
        button.click();
        await new Promise((resolve) => setTimeout(resolve, 50));
      });
    };
    await click("Load synthetic meeting example");
    const eventSelect = container.querySelector('select[aria-label="Select a local calendar event"]');
    assert.ok(eventSelect);
    assert.match(eventSelect.textContent, /Synthetic project sync/u);
    assert.equal(eventSelect.selectedOptions[0]?.disabled, false, `synthetic source should be eligible: ${container.textContent.slice(-1800)}`);

    const setValue = Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value").set;
    const timeInput = container.querySelector('input[aria-label="Proposed personal-plan start"]');
    assert.ok(timeInput);
    await React.act(async () => {
      setValue.call(timeInput, "15:00");
      timeInput.dispatchEvent(new dom.Event("input", { bubbles: true }));
    });
    const review = container.querySelector(".today-calendar-schedule-review");
    assert.ok(review, `calendar review missing after source selection: ${container.textContent.slice(-1900)}`);
    assert.match(review.textContent, /Synthetic project sync|15:00|Afternoon shift|School pickup/u);
    assert.match(review.textContent, /Late arrival: 30 of 90 minutes remain/u);
    assert.match(review.textContent, /Conflicts with Afternoon shift/u);
    assert.doesNotMatch(review.textContent, /School pickup|Time-only alternative/u, "the 15:00 arrival ends at the source 15:30 boundary and cannot occupy the later pickup window");
    assert.match(container.querySelector(".today-calendar-source-note").textContent, /event remains at its source time/u);

    const addCalendarButton = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Add partial arrival to Today");
    assert.ok(addCalendarButton && !addCalendarButton.disabled, `calendar acceptance should be enabled: ${container.querySelector(".today-calendar-actions")?.textContent ?? container.textContent.slice(-1400)}`);
    await click("Add partial arrival to Today");
    const acceptedState = planningModule.readTodayPlanningState().state;
    assert.ok(acceptedState?.draft.calendarItems?.some((item) => item.title === "Synthetic project sync"), `calendar click left no current item: ${JSON.stringify(acceptedState?.draft.calendarItems)}`);
    const agenda = container.querySelector(".today-dated-agenda");
    assert.match(agenda.textContent, /Synthetic project sync/u, `event was not accepted into agenda: ${container.textContent.slice(-2200)}`);
    assert.match(container.querySelector(".today-calendar-plan-list")?.textContent ?? "", /Plan:[\s\S]*3:00 PM[\s\S]*Source:[\s\S]*2:00 PM/u, `plan list missing: ${container.textContent.slice(-2200)}`);
    const snapshot = JSON.parse(dom.sessionStorage.getItem(planningModule.LOCAL_CALENDAR_SESSION_KEY));
    assert.equal(snapshot.acceptedItems[0].scheduledTime, "15:00");
    assert.equal(snapshot.acceptedItems[0].time, "14:00");
  } finally {
    if (root) await React.act(async () => { root.unmount(); });
    for (const [key, descriptor] of originalDescriptors) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    dom.close();
  }
});

test("Google calendar arrival distinguishes partial and ended events without storing event details in a follow-up", async () => {
  const dom = new Window({ url: "http://localhost/commitments/" });
  const originalDescriptors = new Map();
  const eventDate = planningModule.DEFAULT_TODAY_PLAN.workDate;
  const event = {
    id: "SYNTHETIC-GOOGLE-ROW-SENTINEL-71A9",
    title: "SYNTHETIC GOOGLE SENTINEL EVENT TITLE 71A9",
    location: "SYNTHETIC GOOGLE SENTINEL LOCATION 52XZ",
    startsAt: `${eventDate} 15:50 America/New_York`,
    endsAt: `${eventDate} 16:20 America/New_York`,
    sourceDigest: "f".repeat(64),
    uidFingerprint: "e".repeat(64),
    sequence: 4,
    status: "confirmed",
    recurring: false,
    sourceProvider: "google_calendar",
    startDate: eventDate,
    startTime: "15:50",
    timeZone: "America/New_York",
    durationMinutes: 30,
    eligibleForPlan: true,
    planEligibilityReason: "",
  };
  const globalValues = {
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    MouseEvent: dom.MouseEvent,
    MutationObserver: dom.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
    crypto: webcrypto,
    File,
    fetch: async () => { throw new Error("calendar attendance test must not make a network request"); },
  };
  for (const [key, value] of Object.entries(globalValues)) {
    originalDescriptors.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  let root;
  try {
    dom.sessionStorage.clear();
    assert.equal(planningModule.writeTodayPlanningState(planningModule.initialTodayPlanningState()), true);
    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    root = (await import("react-dom/client")).createRoot(container);
    await React.act(async () => {
      root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "today", calendarEvents: [event] }));
      await new Promise((resolve) => setTimeout(resolve, 25));
    });

    const eventSelect = container.querySelector('select[aria-label="Select a local calendar event"]');
    assert.ok(eventSelect);
    const setSelectValue = Object.getOwnPropertyDescriptor(dom.HTMLSelectElement.prototype, "value").set;
    await React.act(async () => {
      setSelectValue.call(eventSelect, event.id);
      eventSelect.dispatchEvent(new dom.Event("change", { bubbles: true }));
      await new Promise((resolve) => setTimeout(resolve, 25));
    });

    let review = container.querySelector(".today-calendar-schedule-review");
    assert.ok(review, `calendar review missing: ${container.textContent.slice(-1800)}`);
    assert.doesNotMatch(review.textContent, /null minutes/u, "source parsing never renders a null duration while the proposed time is unresolved");
    assert.match(review.textContent, /3:50 PM/u);
    assert.match(review.textContent, /4:20 PM/u);
    assert.match(review.textContent, /Conflicts with Afternoon shift.*School pickup/u);
    assert.match(review.textContent, /Time-only alternative: 4:15 PM.*Only 5 of 30 minutes remain.*partial attendance/u);

    const setValue = Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value").set;
    const setTime = async (value) => {
      const timeInput = container.querySelector('input[aria-label="Proposed personal-plan start"]');
      assert.ok(timeInput);
      await React.act(async () => {
        setValue.call(timeInput, value);
        timeInput.dispatchEvent(new dom.Event("input", { bubbles: true }));
      });
    };
    await setTime("16:15");
    review = container.querySelector(".today-calendar-schedule-review");
    assert.match(review.textContent, /Late arrival: 5 of 30 minutes remain/u);
    assert.match(review.textContent, /No overlap with the recorded shift or pickup travel buffer/u);
    const partialButton = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Add partial arrival to Today");
    assert.ok(partialButton && !partialButton.disabled);

    await setTime("16:20");
    review = container.querySelector(".today-calendar-schedule-review");
    assert.match(review.textContent, /proposed time is exactly when the source event ends at/u);
    assert.doesNotMatch(review.textContent, /proposed time is after its end/u);
    const exactEndAttendanceButton = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Add to Today and Week");
    assert.equal(exactEndAttendanceButton, undefined, "exactly-at-end must not offer an attendance action");

    await setTime("16:25");
    review = container.querySelector(".today-calendar-schedule-review");
    assert.match(review.textContent, /The source event ended at/u);
    assert.match(review.textContent, /proposed time is after its end/u);
    assert.match(review.textContent, /BHG will not add it as attendance/u);
    const followupDate = container.querySelector('input[aria-label="Separate follow-up reminder date"]');
    assert.ok(followupDate);
    assert.equal(followupDate.value, "", "Google event dates are not copied into the independent reminder date field");
    let followupButton = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Propose a separate follow-up reminder");
    assert.ok(followupButton?.disabled, "the owner must choose an independent reminder date");
    await React.act(async () => {
      setValue.call(followupDate, eventDate);
      followupDate.dispatchEvent(new dom.Event("input", { bubbles: true }));
      followupDate.dispatchEvent(new dom.Event("change", { bubbles: true }));
    });
    followupButton = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Propose a separate follow-up reminder");
    assert.ok(followupButton && !followupButton.disabled);
    await React.act(async () => {
      followupButton.click();
      await new Promise((resolve) => setTimeout(resolve, 25));
    });

    const state = planningModule.readTodayPlanningState().state;
    assert.ok(state?.draft.householdTasks?.some((task) => task.title === "Follow-up reminder" && task.date === eventDate));
    assert.equal(state?.draft.calendarItems?.some((item) => item.uidFingerprint === event.uidFingerprint), false);
    const persisted = [dom.sessionStorage.getItem(planningModule.TODAY_PLAN_STORAGE_KEY), dom.sessionStorage.getItem(planningModule.LOCAL_CALENDAR_SESSION_KEY)].join("\n");
    assert.match(persisted, /Follow-up reminder/u);
    assert.doesNotMatch(persisted, /SYNTHETIC-GOOGLE-ROW-SENTINEL-71A9|SYNTHETIC GOOGLE SENTINEL|e{64}|f{64}|sourceEndsAt/u);
    assert.match(container.textContent, /independent personal task; the source event was not moved and no message was sent/u);
  } finally {
    if (root) await React.act(async () => { root.unmount(); });
    for (const [key, descriptor] of originalDescriptors) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    dom.close();
  }
});

test("transparent all-day calendar entries can be accepted as date-only Today and Week notes", async () => {
  const dom = new Window({ url: "http://localhost/commitments/" });
  const originalDescriptors = new Map();
  const globalValues = {
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    MouseEvent: dom.MouseEvent,
    MutationObserver: dom.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
    crypto: webcrypto,
    File,
    fetch: async () => { throw new Error("date-only calendar note test must not make provider requests"); },
  };
  for (const [key, value] of Object.entries(globalValues)) {
    originalDescriptors.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  let root;
  try {
    dom.sessionStorage.clear();
    const initial = planningModule.initialTodayPlanningState();
    initial.draft.workDate = "2026-11-26";
    assert.equal(planningModule.writeTodayPlanningState(initial), true);
    const event = {
      id: "c".repeat(64), title: "SYNTHETIC ACCOUNT EVENT TITLE 7F19", location: "SYNTHETIC ACCOUNT LOCATION 52XZ",
      startsAt: "2026-11-26", endsAt: "2026-11-27", sourceDigest: "a".repeat(64), uidFingerprint: "b".repeat(64),
      sequence: 0, status: "confirmed", recurring: false, transparent: true, sourceProvider: "google_calendar",
      startDate: "2026-11-26", startTime: "", timeZone: "All day", durationMinutes: null,
      eligibleForPlan: true, planEligibilityReason: "",
    };
    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    root = (await import("react-dom/client")).createRoot(container);
    await React.act(async () => {
      root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "today", calendarDisconnectGeneration: 0 }));
    });
    assert.ok(container.querySelector('input[aria-label="Load local iCalendar files"]'), "the first Home view keeps local .ics import available");
    await React.act(async () => {
      root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "today", calendarEvents: [event], calendarDisconnectGeneration: 0 }));
    });
    assert.ok(container.querySelector('input[aria-label="Load local iCalendar files"]'), "a provider read does not hide the local .ics picker");

    const eventSelect = container.querySelector('select[aria-label="Select a local calendar event"]');
    assert.ok(eventSelect);
    const option = [...eventSelect.options].find((item) => item.value === event.id);
    assert.ok(option && !option.disabled, "a confirmed transparent all-day entry is selectable as a note");
    const setSelectValue = Object.getOwnPropertyDescriptor(dom.HTMLSelectElement.prototype, "value").set;
    await React.act(async () => {
      setSelectValue.call(eventSelect, event.id);
      eventSelect.dispatchEvent(new dom.Event("change", { bubbles: true }));
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    assert.equal(container.querySelector('input[aria-label="Proposed personal-plan start"]'), null, "date-only notes do not ask for a start time");
    assert.match(container.querySelector(".today-calendar-schedule-review").textContent, /no time occupancy inferred/u);
    const addButton = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Add to Today and Week");
    assert.ok(addButton && !addButton.disabled, "the owner can add the source as a dated note");
    await React.act(async () => { addButton.click(); });

    let agenda = container.querySelector(".today-overview .today-dated-agenda");
    assert.ok(agenda);
    assert.match(agenda.textContent, /SYNTHETIC ACCOUNT EVENT TITLE 7F19/u, "the Today agenda contains the accepted date-only plan item during the active owner session");
    assert.match(agenda.textContent, /Nov 26, 2026/u);
    assert.doesNotMatch(agenda.textContent, /Nov 27, 2026/u, "the exclusive DTEND is not shown as another scheduled day");
    const saved = planningModule.readLocalCalendarSessionSnapshot(dom.sessionStorage).snapshot;
    assert.deepEqual(saved?.acceptedItems, [], "account-backed event citations are not written to the calendar session record");
    const activePlanReview = container.querySelector(".today-calendar-plan-list");
    assert.ok(activePlanReview, "the selected provider event becomes a current plan citation in page memory");
    assert.match(activePlanReview.textContent, /SYNTHETIC ACCOUNT EVENT TITLE 7F19/u, "the owner can review the active provider citation before disconnect");
    assert.match(activePlanReview.textContent, /date-only note/u, "the active citation preserves its date-only meaning in memory");
    const providerStorage = [
      dom.sessionStorage.getItem(planningModule.TODAY_PLAN_STORAGE_KEY) ?? "",
      dom.sessionStorage.getItem(planningModule.LOCAL_CALENDAR_SESSION_KEY) ?? "",
    ].join("\n");
    assert.doesNotMatch(providerStorage, /SYNTHETIC ACCOUNT EVENT TITLE 7F19|SYNTHETIC ACCOUNT LOCATION 52XZ|c{64}|a{64}|b{64}/u, "provider event content and fingerprints are absent from browser storage while connected");

    await React.act(async () => {
      root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "plans", calendarEvents: [event], calendarDisconnectGeneration: 0 }));
    });
    const weekButton = [...container.querySelectorAll(".today-horizon-tabs button")].find((button) => button.textContent.trim() === "Week");
    assert.ok(weekButton, `planning horizon controls remain mounted: ${container.querySelector(".today-horizon-tabs")?.textContent ?? "missing"}`);
    await React.act(async () => { weekButton.click(); });
    agenda = container.querySelector(".today-dated-agenda");
    assert.ok(agenda);
    assert.match(agenda.querySelector(".planning-agenda-range").textContent, /Nov 23, 2026.*Nov 29, 2026/u);
    const planItems = agenda.querySelector("section[aria-labelledby]");
    assert.match(planItems.textContent, /SYNTHETIC ACCOUNT EVENT TITLE 7F19/u);
    assert.match(planItems.textContent, /source SHA-256 a{64} · UID fingerprint b{64} · sequence 0/u, "the consolidated entry retains the exact source revision and UID provenance");
    const calendarNotes = agenda.querySelector('[aria-label="Calendar date notes"]');
    assert.equal(calendarNotes, null, "the same confirmed source revision is shown once as its owner-reviewed plan note");

    const revisedEvent = {
      ...event,
      id: "d".repeat(64),
      sourceDigest: "e".repeat(64),
      sequence: 1,
      startsAt: "2026-11-27",
      endsAt: "2026-11-28",
      startDate: "2026-11-27",
    };
    await React.act(async () => {
      root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "plans", calendarEvents: [revisedEvent], calendarDisconnectGeneration: 0 }));
    });
    let changedSourceNotes = container.querySelector('.today-dated-agenda [aria-label="Calendar date notes"]');
    assert.ok(changedSourceNotes, "a changed, moved publisher revision stays visible as a separate calendar note");
    assert.match(changedSourceNotes.textContent, /Nov 27, 2026/u);

    const unplannedEvent = {
      ...revisedEvent,
      id: "f".repeat(64),
      sourceDigest: "c".repeat(64),
      uidFingerprint: "d".repeat(64),
      startsAt: "2026-11-28",
      endsAt: "2026-11-29",
      startDate: "2026-11-28",
    };
    await React.act(async () => {
      root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "plans", calendarEvents: [unplannedEvent], calendarDisconnectGeneration: 0 }));
    });
    changedSourceNotes = container.querySelector('.today-dated-agenda [aria-label="Calendar date notes"]');
    assert.ok(changedSourceNotes, "an unplanned transparent source stays visible in Week");
    assert.match(changedSourceNotes.textContent, /Nov 28, 2026/u);

    await React.act(async () => {
      root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "today", calendarEvents: [], calendarDisconnectGeneration: 1 }));
    });
    assert.doesNotMatch(container.textContent, /SYNTHETIC ACCOUNT EVENT TITLE 7F19|SYNTHETIC ACCOUNT LOCATION 52XZ/u, "disconnect removes provider detail from the active plan view");
    assert.ok(container.querySelector('input[aria-label="Load local iCalendar files"]'), "local .ics import remains available after disconnect");
    const afterDisconnect = [
      dom.sessionStorage.getItem(planningModule.TODAY_PLAN_STORAGE_KEY) ?? "",
      dom.sessionStorage.getItem(planningModule.LOCAL_CALENDAR_SESSION_KEY) ?? "",
    ].join("\n");
    assert.doesNotMatch(afterDisconnect, /SYNTHETIC ACCOUNT EVENT TITLE 7F19|SYNTHETIC ACCOUNT LOCATION 52XZ|c{64}|a{64}|b{64}/u, "disconnect leaves no provider details in either browser-storage payload");
  } finally {
    if (root) await React.act(async () => { root.unmount(); });
    for (const [key, descriptor] of originalDescriptors) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    dom.close();
  }
});

test("publisher revisions reset the proposed time, retain the prior owner choice, and withdraw cancellations from attendance", async () => {
  const dom = new Window({ url: "http://localhost/commitments/" });
  const originalDescriptors = new Map();
  const globalValues = {
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    MouseEvent: dom.MouseEvent,
    MutationObserver: dom.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
    crypto: webcrypto,
    File,
    fetch: async () => { throw new Error("calendar source revision test must remain local"); },
  };
  for (const [key, value] of Object.entries(globalValues)) {
    originalDescriptors.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  let root;
  try {
    planningModule.writeTodayPlanningState(planningModule.initialTodayPlanningState());
    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    root = (await import("react-dom/client")).createRoot(container);
    await React.act(async () => { root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "today" })); });
    const setValue = Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value").set;
    const click = async (label) => {
      const button = [...container.querySelectorAll("button")].find((candidate) => candidate.textContent.trim() === label);
      assert.ok(button, `missing button ${label}: ${container.textContent.slice(-1800)}`);
      await React.act(async () => { button.click(); await new Promise((resolve) => setTimeout(resolve, 30)); });
    };
    const importRevision = async (sequence, status, start, end) => {
      const text = [
        "BEGIN:VCALENDAR", "VERSION:2.0", "BEGIN:VEVENT", "UID:publisher-revision@example.test",
        `SEQUENCE:${sequence}`, `STATUS:${status}`, "SUMMARY:Synthetic publisher meeting", "LOCATION:Synthetic conference room",
        `DTSTART;TZID=America/New_York:20261116T${start}`, `DTEND;TZID=America/New_York:20261116T${end}`,
        "END:VEVENT", "END:VCALENDAR",
      ].join("\r\n");
      const picker = container.querySelector('input[aria-label="Load local iCalendar files"]');
      assert.ok(picker, "normal Home exposes the local calendar source picker");
      Object.defineProperty(picker, "files", { configurable: true, value: [new File([text], `revision-${sequence}-${status}.ics`, { type: "text/calendar" })] });
      await React.act(async () => { picker.dispatchEvent(new dom.Event("change", { bubbles: true })); await new Promise((resolve) => setTimeout(resolve, 50)); });
    };

    await importRevision(0, "CONFIRMED", "140000", "143000");
    let timeInput = container.querySelector('input[aria-label="Proposed personal-plan start"]');
    assert.ok(timeInput);
    await React.act(async () => { setValue.call(timeInput, "13:30"); timeInput.dispatchEvent(new dom.Event("input", { bubbles: true })); });
    await click("Add to Today and Week");
    assert.match(container.querySelector(".today-calendar-plan-list").textContent, /Plan:[\s\S]*1:30 PM[\s\S]*Source:[\s\S]*2:00 PM/u);
    const todayCalendarEntry = () => [...container.querySelectorAll(".today-overview .today-dated-agenda .planning-agenda-entry")]
      .find((entry) => entry.textContent.includes("Synthetic publisher meeting"));
    assert.match(todayCalendarEntry()?.textContent ?? "", /personal-plan time 13:30/u, "the reviewed personal time reaches Today");

    await React.act(async () => {
      root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "plans" }));
    });
    const showWeek = async () => {
      const weekButton = [...container.querySelectorAll(".today-horizon-tabs button")].find((button) => button.textContent.trim() === "Week");
      assert.ok(weekButton, "the normal Plans route exposes the Week agenda");
      await React.act(async () => { weekButton.click(); });
      return container.querySelector(".today-dated-agenda");
    };
    let weekAgenda = await showWeek();
    assert.match(weekAgenda?.textContent ?? "", /Synthetic publisher meeting[\s\S]*personal-plan time 13:30/u,
      "the same reviewed event and owner-selected time reach Week");

    await importRevision(1, "CONFIRMED", "155000", "162000");
    const review = container.querySelector(".today-calendar-schedule-review");
    assert.ok(review, "the revised source remains selected for review");
    assert.match(review.textContent, /Conflicts with Afternoon shift.*School pickup/u, "the newly published interval is assessed against the recorded commitments");
    assert.match(container.querySelector(".today-calendar-source-review").textContent, /Prior personal-plan choice before this publisher revision: Nov 16, 2026 · 1:30 PM/u);
    assert.match(container.querySelector(".today-calendar-plan-list").textContent, /Plan:[\s\S]*3:50 PM[\s\S]*Source:[\s\S]*3:50 PM/u, "the new publisher time becomes the current proposal while preserving the prior choice separately");
    await click("Use with 5 minutes remaining");
    await click("Add partial arrival to Today");
    assert.match(container.querySelector(".today-calendar-plan-list").textContent, /Plan:[\s\S]*4:15 PM[\s\S]*Source:[\s\S]*3:50 PM/u);
    weekAgenda = container.querySelector(".today-dated-agenda");
    assert.match(weekAgenda?.textContent ?? "", /Synthetic publisher meeting[\s\S]*personal-plan time 16:15[\s\S]*Late arrival: 5 of 30 minutes remain/u,
      "Week reflects the revised source and the five-minute personal arrival without changing the source interval");

    await React.act(async () => {
      root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "today" }));
    });
    assert.match(todayCalendarEntry()?.textContent ?? "", /personal-plan time 16:15[\s\S]*Late arrival: 5 of 30 minutes remain/u,
      "Today reflects the same revised arrival and bounded source interval");

    await importRevision(2, "CANCELLED", "155000", "162000");
    assert.equal(Boolean(todayCalendarEntry()), false, "cancellation removes the event from the Today attendance agenda before acceptance");
    assert.match(container.querySelector(".today-calendar-plan-list").textContent, /Withdrawn from suggestion/u);
    assert.match(container.querySelector(".today-calendar-plan-list").textContent, /withdrawn from Today and Week attendance suggestions/u);
    await click("Accept source changes");
    assert.equal(Boolean(todayCalendarEntry()), false, "accepting the source status cannot restore a canceled Today attendance suggestion");

    await React.act(async () => {
      root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "plans" }));
    });
    weekAgenda = await showWeek();
    assert.equal(weekAgenda?.textContent.includes("Synthetic publisher meeting"), false,
      "cancellation removes the event from Week and accepting the source status cannot restore it");
    assert.match(container.querySelector(".today-calendar-plan-list").textContent, /Withdrawn from suggestion/u,
      "the Week agenda can omit the event while the source review retains the cancellation record");
  } finally {
    if (root) await React.act(async () => { root.unmount(); });
    for (const [key, descriptor] of originalDescriptors) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    dom.close();
  }
});

test("the Plans Money action opens the 30-day cashflow disclosure from each horizon without changing the plan", async () => {
  const dom = new Window({ url: "http://localhost/commitments/" });
  const originalDescriptors = new Map();
  const globalValues = {
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    MouseEvent: dom.MouseEvent,
    MutationObserver: dom.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
    crypto: webcrypto,
    File,
    fetch: async () => { throw new Error("the Money cashflow action must not make a network request"); },
  };
  for (const [key, value] of Object.entries(globalValues)) {
    originalDescriptors.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  let root;
  try {
    dom.sessionStorage.clear();
    assert.equal(planningModule.writeTodayPlanningState(planningModule.initialTodayPlanningState()), true);
    const savedBudgetPlan = { ...adaptiveBudgetModule.initialAdaptiveBudgetPlan(new Date("2026-11-14T12:00:00.000Z")), schoolFeeIncluded: true };
    adaptiveBudgetModule.writeAdaptiveBudgetPlan(savedBudgetPlan, dom.sessionStorage);
    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    root = (await import("react-dom/client")).createRoot(container);
    await React.act(async () => {
      root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, {
        mode: "plans",
        cashflowDetails: React.createElement(budgetPanelModule.AdaptiveBudgetPlannerPanel),
      }));
    });
    const clickButton = async (label) => {
      const button = [...container.querySelectorAll("button")].find((item) => item.textContent.trim() === label);
      assert.ok(button, `missing mounted button: ${label}`);
      await React.act(async () => { button.click(); });
    };

    const moneyLink = [...container.querySelectorAll("a")].find((link) => link.textContent.trim() === "Money · open the 30-day cashflow detail");
    assert.ok(moneyLink, `the Plans navigation exposes the Money cashflow action: ${container.textContent.slice(-1200)}`);
    assert.equal(moneyLink.getAttribute("href"), "#today-money-cashflow", "the action keeps a fragment href for keyboard and screen-reader users");

    const details = container.querySelector("details.today-cashflow-details");
    assert.ok(details, "the 30-day cashflow disclosure is mounted");
    assert.equal(details.open, false, "the disclosure stays collapsed on initial render");

    const workDateInput = container.querySelector("#today-work-date");
    assert.ok(workDateInput, "the Plans view mounts the work date field");
    const beforeState = planningModule.readTodayPlanningState().state;
    const beforeWorkDate = workDateInput.value;

    await React.act(async () => { moneyLink.click(); });

    assert.equal(details.open, true, "an ordinary click opens the 30-day cashflow disclosure");
    const summary = details.querySelector("summary");
    assert.ok(summary, "the open disclosure exposes its summary");
    assert.equal(dom.document.activeElement, summary, "the disclosure summary becomes the focused target");
    assert.match(details.textContent, /Lowest balance before payday[\s\S]*\$25\.00/u, "the real budget panel opens with the saved $25 pre-payday scenario");

    const purchaseMove = [...container.querySelectorAll(".adaptive-budget-toggle input")].find((input) => input.parentElement?.textContent.includes("Move the planned purchase to payday"));
    assert.ok(purchaseMove, "the real adaptive budget component exposes its purchase-timing choice");
    assert.equal(purchaseMove.checked, false, "the saved purchase-timing choice starts off");
    await React.act(async () => { purchaseMove.click(); });
    assert.equal(purchaseMove.checked, true, "the unsaved purchase-timing choice is on");
    assert.match(container.querySelectorAll(".adaptive-budget-outcome")[1]?.textContent ?? "", /Lowest balance before payday\s*\$65\.00/u,
      "the live selected forecast reflects the $65 alternative before leaving Today");
    assert.match(container.querySelector(".adaptive-budget-save-state")?.textContent ?? "", /UNSAVED SCENARIO/u);
    assert.equal(adaptiveBudgetModule.readAdaptiveBudgetPlan(dom.sessionStorage)?.delayPlannedPurchase, false,
      "the exploratory choice does not overwrite the saved tab-session plan");

    assert.deepEqual(planningModule.readTodayPlanningState().state, beforeState, "clicking the Money action does not change the plan");
    assert.equal(workDateInput.value, beforeWorkDate, "clicking the Money action does not change the work date");

    const weekButton = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Week");
    assert.ok(weekButton, "the Plans view can open the Week horizon");
    await React.act(async () => { weekButton.click(); });
    const weekDetails = container.querySelector("details.today-cashflow-details");
    assert.ok(weekDetails, "the cashflow component remains mounted while Week is visible");
    assert.equal(weekDetails.hidden, true, "the cashflow detail stays out of sight in the Week horizon");
    assert.equal(purchaseMove.checked, true, "the unsaved choice remains in page memory while browsing Week");
    assert.match(container.querySelectorAll(".adaptive-budget-outcome")[1]?.textContent ?? "", /Lowest balance before payday\s*\$65\.00/u,
      "the hidden real budget component retains its selected forecast");

    const weekMoneyLink = [...container.querySelectorAll("a")].find((link) => link.textContent.trim() === "Money · open the 30-day cashflow detail");
    assert.ok(weekMoneyLink, "the Money action remains available while browsing Week");
    await React.act(async () => { weekMoneyLink.click(); });

    const reopenedDetails = container.querySelector("details.today-cashflow-details");
    assert.ok(reopenedDetails, "the Money action returns the user to the Today cashflow detail");
    assert.equal(reopenedDetails.hidden, false, "the cashflow detail becomes visible again after returning to Today");
    assert.equal(reopenedDetails.open, true, "the disclosure opens after returning from Week");
    assert.equal(dom.document.activeElement, reopenedDetails.querySelector("summary"), "the disclosure summary receives focus after returning from Week");
    assert.deepEqual(planningModule.readTodayPlanningState().state, beforeState, "opening Money from Week leaves the plan unchanged");
    assert.equal(container.querySelector("#today-work-date")?.value, beforeWorkDate, "opening Money from Week leaves the work date unchanged");
    assert.equal(purchaseMove.checked, true, "the selected alternative survives the Money return from Week");
    assert.match(container.querySelectorAll(".adaptive-budget-outcome")[1]?.textContent ?? "", /Lowest balance before payday\s*\$65\.00/u,
      "the $65 selected forecast survives the round trip");
    assert.equal(adaptiveBudgetModule.readAdaptiveBudgetPlan(dom.sessionStorage)?.delayPlannedPurchase, false,
      "navigating between horizons still does not save the draft");

    await clickButton("Reopen saved plan");
    assert.equal(purchaseMove.checked, false, "the explicit Reopen control restores the saved purchase timing");
    assert.match(container.querySelectorAll(".adaptive-budget-outcome")[1]?.textContent ?? "", /Lowest balance before payday\s*\$25\.00/u,
      "Reopen restores the saved $25 forecast");
    await React.act(async () => { purchaseMove.click(); });
    await clickButton("Save this tab-session plan");
    assert.equal(adaptiveBudgetModule.readAdaptiveBudgetPlan(dom.sessionStorage)?.delayPlannedPurchase, true,
      "only the explicit Save control writes the $65 choice to tab-session storage");
    await React.act(async () => { purchaseMove.click(); });
    assert.equal(purchaseMove.checked, false, "a new unsaved edit can differ from the saved choice");
    await clickButton("Reopen saved plan");
    assert.equal(purchaseMove.checked, true, "explicit Reopen restores the previously saved $65 choice");
    assert.match(container.querySelectorAll(".adaptive-budget-outcome")[1]?.textContent ?? "", /Lowest balance before payday\s*\$65\.00/u,
      "the saved $65 forecast is restored after Reopen");
  } finally {
    if (root) await React.act(async () => { root.unmount(); });
    for (const [key, descriptor] of originalDescriptors) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    dom.close();
  }
});
