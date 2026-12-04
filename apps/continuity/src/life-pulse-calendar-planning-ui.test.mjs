import assert from "node:assert/strict";
import { File } from "node:buffer";
import { after, before, test } from "node:test";
import { webcrypto } from "node:crypto";
import { fileURLToPath } from "node:url";
import React from "react";
import { Window } from "happy-dom";
import { createServer } from "vite";

const appRoot = fileURLToPath(new URL("../", import.meta.url));
const appViteConfig = fileURLToPath(new URL("../vite.config.ts", import.meta.url));
let vite;
let panelModule;
let workbenchModule;

before(async () => {
  vite = await createServer({
    root: appRoot,
    configFile: appViteConfig,
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/../shared/TodayPlanningPartnerPanel.tsx");
  workbenchModule = await vite.ssrLoadModule("/src/ContinuityWorkbench.tsx");
});

after(async () => { await vite?.close(); });

function syntheticEvent({ date, sequence, time, endTime, status = "confirmed", digest, eligibleForPlan = true, planEligibilityReason = "" }) {
  return {
    id: "synthetic-continuity-calendar-event",
    title: "Synthetic Continuity planning meeting",
    location: "Synthetic meeting room",
    startsAt: `${date} ${time} America/New_York`,
    endsAt: `${date} ${endTime} America/New_York`,
    sourceDigest: digest,
    uidFingerprint: "b".repeat(64),
    sequence,
    status,
    recurring: false,
    sourceProvider: "google_calendar",
    startDate: date,
    startTime: time,
    timeZone: "America/New_York",
    durationMinutes: 30,
    eligibleForPlan,
    planEligibilityReason,
  };
}

test("Continuity carries a synthetic Calendar revision through Today and Week, then withdraws cancellation", async () => {
  const dom = new Window({ url: "http://localhost/continuity/?view=workbench" });
  const originalDescriptors = new Map();
  const fetchCalls = [];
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
    fetch: async (url) => {
      fetchCalls.push(String(url));
      if (String(url) === "/api/v1/traffic/nyc/sample-segment") {
        return {
          ok: true,
          status: 200,
          json: async () => ({
            provider: "Synthetic test fixture",
            sourceUrl: "https://example.test/synthetic-traffic",
            linkId: "synthetic-link",
            segment: "Synthetic segment",
            borough: "Synthetic borough",
            sourceUpdatedAt: "2026-11-16T12:00:00Z",
            retrievedAt: "2026-11-16T12:01:00Z",
            stale: false,
            disclaimer: "Synthetic test fixture only.",
            receiptSha256: "synthetic-traffic-digest",
          }),
        };
      }
      throw new Error(`Unexpected network request in local Calendar test: ${url}`);
    },
  };
  for (const [key, value] of Object.entries(globalValues)) {
    originalDescriptors.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  let root;
  try {
    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    root = (await import("react-dom/client")).createRoot(container);
    const renderEvents = async (events) => React.act(async () => {
      root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, {
        mode: "plans",
        storageMode: "protected-service",
        calendarEvents: events,
        calendarDisconnectGeneration: 0,
        onOpenConnections() {},
      }));
      await new Promise((resolve) => setTimeout(resolve, 30));
    });
    const click = async (label) => {
      const button = [...container.querySelectorAll("button")].find((candidate) => candidate.textContent.trim() === label);
      assert.ok(button, `missing button ${label}: ${container.textContent.slice(-1600)}`);
      await React.act(async () => { button.click(); await new Promise((resolve) => setTimeout(resolve, 30)); });
    };
    const chooseHorizon = async (label) => {
      const button = [...container.querySelectorAll(".today-horizon-tabs button")].find((candidate) => candidate.textContent.trim() === label);
      assert.ok(button, `missing ${label} horizon`);
      await React.act(async () => { button.click(); });
      return container.querySelector(".today-dated-agenda");
    };

    const now = new Date();
    const eventDate = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
    const eventV1 = syntheticEvent({ date: eventDate, sequence: 0, time: "14:00", endTime: "14:30", digest: "a".repeat(64) });
    await renderEvents([eventV1]);
    const select = container.querySelector('select[aria-label="Select a local calendar event"]');
    assert.ok(select, "Continuity's normal protected-service planner displays the event selector");
    const setSelectValue = Object.getOwnPropertyDescriptor(dom.HTMLSelectElement.prototype, "value").set;
    await React.act(async () => {
      setSelectValue.call(select, eventV1.id);
      select.dispatchEvent(new dom.Event("change", { bubbles: true }));
      await new Promise((resolve) => setTimeout(resolve, 30));
    });
    await click("Add to Today and Week");
    let agenda = container.querySelector(".today-dated-agenda");
    assert.match(agenda?.textContent ?? "", /Synthetic Continuity planning meeting[\s\S]*personal-plan time 14:00/u,
      "the normal Continuity plan includes the owner-selected Calendar event on Today");

    agenda = await chooseHorizon("Week");
    assert.match(agenda?.textContent ?? "", /Synthetic Continuity planning meeting[\s\S]*personal-plan time 14:00/u,
      "the selected event also appears in Continuity's Week agenda");

    const eventV2 = syntheticEvent({ date: eventDate, sequence: 1, time: "15:50", endTime: "16:20", digest: "c".repeat(64) });
    await renderEvents([eventV2]);
    agenda = container.querySelector(".today-dated-agenda");
    assert.match(agenda?.textContent ?? "", /Synthetic Continuity planning meeting[\s\S]*personal-plan time 15:50/u,
      "a higher-sequence source revision updates the Week agenda");
    assert.match(container.querySelector(".today-calendar-plan-list")?.textContent ?? "", /Publisher revision loaded|Current source/u,
      "the changed citation remains available in the Calendar review list");

    const timeInput = container.querySelector('input[aria-label="Proposed personal-plan start"]');
    assert.ok(timeInput);
    const setInputValue = Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value").set;
    await React.act(async () => {
      setInputValue.call(timeInput, "16:15");
      timeInput.dispatchEvent(new dom.Event("input", { bubbles: true }));
    });
    assert.match(container.querySelector(".today-calendar-schedule-review")?.textContent ?? "", /Late arrival: 5 of 30 minutes remain/u,
      "the revised source retains its true 15:50–16:20 interval");
    const partialArrivalButton = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Add partial arrival to Today");
    assert.ok(partialArrivalButton && !partialArrivalButton.disabled,
      "a valid partial arrival remains actionable after the revised source reconciles with the old plan item");
    await click("Add partial arrival to Today");
    agenda = container.querySelector(".today-dated-agenda");
    assert.match(agenda?.textContent ?? "", /Synthetic Continuity planning meeting[\s\S]*personal-plan time 16:15[\s\S]*Late arrival: 5 of 30 minutes remain/u,
      "the owner-selected partial arrival reaches Week without changing the publisher interval");

    agenda = await chooseHorizon("Today");
    assert.match(agenda?.textContent ?? "", /Synthetic Continuity planning meeting[\s\S]*personal-plan time 16:15[\s\S]*Late arrival: 5 of 30 minutes remain/u,
      "the same changed source and partial arrival reach Today");

    const canceled = syntheticEvent({
      sequence: 2,
      date: eventDate,
      time: "15:50",
      endTime: "16:20",
      digest: "d".repeat(64),
      status: "cancelled",
      eligibleForPlan: false,
      planEligibilityReason: "The synthetic calendar source explicitly marked this event cancelled.",
    });
    await renderEvents([canceled]);
    assert.doesNotMatch(container.querySelector(".today-dated-agenda")?.textContent ?? "", /Synthetic Continuity planning meeting/u,
      "the explicit cancellation removes the event from Today before acceptance");
    assert.match(container.querySelector(".today-calendar-plan-list")?.textContent ?? "", /Withdrawn from suggestion/u,
      "the cancelled source stays visible as a withdrawn review record");

    agenda = await chooseHorizon("Week");
    assert.doesNotMatch(agenda?.textContent ?? "", /Synthetic Continuity planning meeting/u,
      "the explicit cancellation also removes the event from Week");
    assert.deepEqual(fetchCalls.filter((url) => url.includes("calendar")), [], "the synthetic path makes no calendar provider request");
  } finally {
    if (root) await React.act(async () => { root.unmount(); });
    for (const [key, descriptor] of originalDescriptors) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    dom.close();
  }
});

test("normal Continuity Workbench routes Life Pulse file replacement into the protected-service plan without writes", async () => {
  const dom = new Window({ url: "http://localhost/continuity/?view=workbench" });
  const originalDescriptors = new Map();
  const fetchCalls = [];
  const jsonResponse = (value, status = 200) => new Response(JSON.stringify(value), {
    status,
    headers: { "Content-Type": "application/json" },
  });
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
    fetch: async (input, init = {}) => {
      const path = String(input);
      const method = init.method ?? "GET";
      fetchCalls.push({ path, method });
      if (/^https?:/iu.test(path)) throw new Error(`External requests are disabled in this synthetic test: ${path}`);
      if (path === "/api/v1/owner-verification/status") return jsonResponse({ service_started_at: "2026-11-21T12:00:00.000Z" });
      if (path === "/api/v1/security-boundary") return jsonResponse({ host_capabilities: {
        host_os: "windows", host_architecture: "amd64", execution_location: "local", core_scope: "shared_local_core",
        same_user_process_isolation: "not_qualified", owner_verification: "not_qualified", protected_storage: "synthetic_only",
        background_execution: "disabled", paired_device_approval: "unavailable", remote_execution: "unavailable",
      } });
      if (path === "/api/v1/continuity/items") return jsonResponse({ error: "synthetic owner list is not qualified" }, 409);
      return jsonResponse({ error: "synthetic endpoint not configured" }, 503);
    },
  };
  for (const [key, value] of Object.entries(globalValues)) {
    originalDescriptors.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  let root;
  try {
    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    root = (await import("react-dom/client")).createRoot(container);
    const flush = async () => React.act(async () => { await new Promise((resolve) => setTimeout(resolve, 80)); });
    const setInputValue = Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value").set;
    await React.act(async () => {
      root.render(React.createElement(workbenchModule.ProtectedContinuityWorkbench));
      await new Promise((resolve) => setTimeout(resolve, 100));
    });

    const now = new Date();
    const eventDate = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
    const eventDateICS = eventDate.replaceAll("-", "");
    const fixtureFile = (sequence, status, start, end, { uid = "synthetic-workbench-event@example.test", summary = "Synthetic Workbench calendar meeting" } = {}) => new File([[
      "BEGIN:VCALENDAR", "VERSION:2.0", "BEGIN:VEVENT", `UID:${uid}`,
      `SEQUENCE:${sequence}`, `STATUS:${status}`, `SUMMARY:${summary}`, "LOCATION:Synthetic room",
      `DTSTART;TZID=America/New_York:${eventDateICS}T${start}`, `DTEND;TZID=America/New_York:${eventDateICS}T${end}`,
      "END:VEVENT", "END:VCALENDAR",
    ].join("\r\n")], `synthetic-revision-${sequence}-${status}.ics`, { type: "text/calendar" });
    const importLifePulseFile = async (replacement, sequence, status, start, end, identity = {}) => {
      await flush();
      const selector = replacement ? '.life-pulse-calendar-import input[aria-label="Replace all loaded calendar files"]' : '.life-pulse-calendar-import input[aria-label="Load local iCalendar files"]';
      const input = container.querySelector(selector);
      assert.ok(input, `Life Pulse exposes ${replacement ? "replacement" : "initial"} local file import`);
      Object.defineProperty(input, "files", { configurable: true, value: [fixtureFile(sequence, status, start, end, identity)] });
      await React.act(async () => { input.dispatchEvent(new dom.Event("change", { bubbles: true })); await new Promise((resolve) => setTimeout(resolve, 100)); });
      await flush();
    };
    const plannerSelectEvent = async (title) => {
      const select = container.querySelector('select[aria-label="Select a local calendar event"]');
      assert.ok(select, "Life Pulse events reach the normal Continuity planning selector");
      const option = [...select.options].find((candidate) => candidate.textContent.includes(title) && !candidate.disabled);
      assert.ok(option, `event is selectable in the plan: ${title}`);
      const setSelectValue = Object.getOwnPropertyDescriptor(dom.HTMLSelectElement.prototype, "value").set;
      await React.act(async () => { setSelectValue.call(select, option.value); select.dispatchEvent(new dom.Event("change", { bubbles: true })); await new Promise((resolve) => setTimeout(resolve, 50)); });
      await flush();
    };
    const click = async (label) => {
      const button = [...container.querySelectorAll("button")].find((candidate) => candidate.textContent.trim() === label);
      assert.ok(button, `missing button ${label}: ${container.textContent.slice(-1800)}`);
      await React.act(async () => { button.click(); await new Promise((resolve) => setTimeout(resolve, 50)); });
      await flush();
    };
    const chooseHorizon = async (label) => {
      const button = [...container.querySelectorAll(".today-horizon-tabs button")].find((candidate) => candidate.textContent.trim() === label);
      assert.ok(button, `missing ${label} horizon`);
      await React.act(async () => { button.click(); });
      await flush();
      return container.querySelector(".today-dated-agenda");
    };
    const agendaRows = (agenda) => [...(agenda?.querySelectorAll(".planning-agenda-list > li") ?? [])];
    const sameTitleRows = (agenda, title) => agendaRows(agenda).filter((row) => row.querySelector(".planning-agenda-entry-main strong")?.textContent.trim() === title);
    const calendarRows = (agenda, title) => sameTitleRows(agenda, title).filter((row) => row.querySelector(".planning-agenda-entry-main small")?.textContent.includes("personal-plan time"));
    const householdRows = (agenda, title) => sameTitleRows(agenda, title).filter((row) => row.querySelector(".planning-agenda-check input[aria-label^='Complete ']"));

    const independentTaskTitle = "Synthetic Workbench calendar meeting";
    const taskInput = container.querySelector('input[aria-label="New dated household task"]');
    assert.ok(taskInput, "the Plans editor provides direct entry for a dated household task");
    const addTaskFromAgenda = [...container.querySelectorAll(".today-dated-agenda button")].find((button) => button.textContent.trim() === "Add a dated household task");
    assert.ok(addTaskFromAgenda, "the blank Continuity Today agenda offers a direct household-task entry action");
    await click("Add a dated household task");
    assert.equal(dom.window.document.activeElement, taskInput, "the agenda action focuses the working Plans task field");
    await React.act(async () => {
      setInputValue.call(taskInput, independentTaskTitle);
      taskInput.dispatchEvent(new dom.Event("input", { bubbles: true }));
    });
    await click("Add household task");
    const savedTaskRow = container.querySelector(".today-household-task-editor .today-household-task-row");
    assert.equal(savedTaskRow?.querySelector('input[type="text"]')?.value, independentTaskTitle,
      "the directly added item is an independently authored household task");
    assert.match(savedTaskRow?.querySelector('input[type="date"]')?.value ?? "", /^\d{4}-\d{2}-\d{2}$/u,
      "the task receives the current plan work date and can be edited in place");
    assert.equal(householdRows(container.querySelector(".today-dated-agenda"), independentTaskTitle).length, 1,
      "the standalone task reaches the normal shared Today agenda");

    await importLifePulseFile(false, 0, "CONFIRMED", "140000", "143000");
    await plannerSelectEvent("Synthetic Workbench calendar meeting");
    await click("Add to Today and Week");
    assert.match(container.querySelector(".today-dated-agenda")?.textContent ?? "", /Synthetic Workbench calendar meeting[\s\S]*personal-plan time 14:00/u,
      "the normal protected-service plan accepts only a personal BHG calendar proposal");
    assert.equal(sameTitleRows(container.querySelector(".today-dated-agenda"), independentTaskTitle).length, 2,
      "a same-title Calendar event and household task remain two distinct agenda entries");
    assert.equal(calendarRows(container.querySelector(".today-dated-agenda"), independentTaskTitle).length, 1);
    assert.equal(householdRows(container.querySelector(".today-dated-agenda"), independentTaskTitle).length, 1);

    const originalWorkDate = container.querySelector("#today-work-date")?.value;
    assert.match(originalWorkDate ?? "", /^\d{4}-\d{2}-\d{2}$/u, "the normal Continuity plan has a work date to preserve while browsing");
    await chooseHorizon("Week");
    await click("Plan next week");
    let browsedWeek = container.querySelector(".today-dated-agenda");
    assert.match(browsedWeek?.textContent ?? "", /Browsing does not change your work date/u);
    const addToBrowsedWeek = [...browsedWeek.querySelectorAll("button")].find((button) => button.textContent.trim() === "Add a dated household task");
    assert.ok(addToBrowsedWeek, "the normal Continuity Week view exposes household task entry for a browsed week");
    await React.act(async () => { addToBrowsedWeek.click(); });
    const weekTaskForm = container.querySelector('form[aria-label="Add a household task to this week"]');
    assert.ok(weekTaskForm, "Continuity opens the entry form in its browsed Week agenda");
    const weekTaskTitle = weekTaskForm.querySelector('input[aria-label="Household task title for this week"]');
    const weekTaskDate = weekTaskForm.querySelector('input[aria-label="Household task date in this week"]');
    assert.ok(weekTaskTitle && weekTaskDate);
    assert.equal(dom.window.document.activeElement, weekTaskTitle, "the Week action focuses the actual Continuity task field");
    assert.ok(weekTaskDate.value >= weekTaskDate.min && weekTaskDate.value <= weekTaskDate.max, "the default Continuity task date belongs to the displayed week");
    const selectedWeekDate = weekTaskDate.max;
    assert.notEqual(selectedWeekDate, weekTaskDate.value, "the regression uses a selected date different from the default Monday");
    await React.act(async () => {
      setInputValue.call(weekTaskDate, "");
      weekTaskDate.dispatchEvent(new dom.Event("input", { bubbles: true }));
      weekTaskDate.dispatchEvent(new dom.Event("change", { bubbles: true }));
    });
    assert.equal(weekTaskDate.value, "", "the date can be cleared through a normal change event");
    // Model a native date picker/autofill path where valid title and date
    // values change without React receiving a synthetic input event.
    setInputValue.call(weekTaskTitle, "Synthetic next-week Continuity task");
    setInputValue.call(weekTaskDate, selectedWeekDate);
    assert.equal(weekTaskDate.value, selectedWeekDate, "the date control visibly retains the selected Sunday before submit");
    const addWeekTask = [...weekTaskForm.querySelectorAll("button")].find((button) => button.textContent.trim() === "Add to this week");
    assert.equal(addWeekTask.disabled, false, "current form controls, not stale component state, determine whether the action is reachable");
    await React.act(async () => { addWeekTask.click(); });
    browsedWeek = container.querySelector(".today-dated-agenda");
    const nextWeekTaskRow = [...browsedWeek.querySelectorAll(".planning-agenda-entry")].find((row) => row.querySelector("strong")?.textContent.trim() === "Synthetic next-week Continuity task");
    assert.ok(nextWeekTaskRow, "the saved Continuity task appears as a row in the browsed Week");
    const selectedWeekLabel = new Intl.DateTimeFormat("en-US", { weekday: "short", month: "short", day: "numeric", year: "numeric", timeZone: "UTC" }).format(new Date(`${selectedWeekDate}T12:00:00.000Z`));
    assert.ok(nextWeekTaskRow.textContent.includes(selectedWeekLabel), "the browsed Continuity row shows its selected date");
    assert.ok(nextWeekTaskRow.querySelector('input[type="checkbox"]'), "the browsed Continuity task retains its completion control");
    await click("Add another household task to this week");
    const unfinishedWeekForm = container.querySelector('form[aria-label="Add a household task to this week"]');
    assert.ok(unfinishedWeekForm);
    await React.act(async () => {
      const unfinishedTitle = unfinishedWeekForm.querySelector('input[aria-label="Household task title for this week"]');
      setInputValue.call(unfinishedTitle, "Unsubmitted next-week Continuity draft");
      unfinishedTitle.dispatchEvent(new dom.Event("input", { bubbles: true }));
    });
    const unfinishedDate = unfinishedWeekForm.querySelector('input[aria-label="Household task date in this week"]');
    const dayAfterWeek = new Date(`${unfinishedDate.max}T12:00:00.000Z`);
    dayAfterWeek.setUTCDate(dayAfterWeek.getUTCDate() + 1);
    const outOfRangeDate = dayAfterWeek.toISOString().slice(0, 10);
    setInputValue.call(unfinishedDate, outOfRangeDate);
    await React.act(async () => { unfinishedWeekForm.dispatchEvent(new dom.Event("submit", { bubbles: true, cancelable: true })); });
    assert.match(container.querySelector('[role="alert"]')?.textContent ?? "", /Choose a valid date/u,
      "Continuity refuses a field value outside the browsed week instead of saving the stale Monday");
    assert.equal(householdRows(browsedWeek, "Unsubmitted next-week Continuity draft").length, 0,
      "an invalid submitted date creates no household task");
    await click("Previous week");
    assert.equal(container.querySelector('form[aria-label="Add a household task to this week"]'), null,
      "changing the Continuity browse week closes and clears unfinished task entry");
    await click("Plan next week");
    assert.match(container.querySelector(".today-dated-agenda")?.textContent ?? "", /Synthetic next-week Continuity task/u,
      "browsing away and back keeps the saved Continuity task");
    await click("This week");
    assert.doesNotMatch(container.querySelector(".today-dated-agenda")?.textContent ?? "", /Synthetic next-week Continuity task/u, "returning to This week keeps the next-week task separated");
    await chooseHorizon("Today");
    assert.equal(container.querySelector("#today-work-date")?.value, originalWorkDate, "adding from a browsed Continuity week leaves the plan work date unchanged");
    await chooseHorizon("Week");
    await importLifePulseFile(true, 1, "CONFIRMED", "155000", "162000");
    let agenda = container.querySelector(".today-dated-agenda");
    assert.match(agenda?.textContent ?? "", /Synthetic Workbench calendar meeting[\s\S]*personal-plan time 15:50/u,
      "Life Pulse replacement carries the higher-sequence publisher time into Week before acceptance");
    await plannerSelectEvent("Synthetic Workbench calendar meeting");
    const timeInput = container.querySelector('input[aria-label="Proposed personal-plan start"]');
    assert.ok(timeInput);
    await React.act(async () => { setInputValue.call(timeInput, "16:15"); timeInput.dispatchEvent(new dom.Event("input", { bubbles: true })); });
    await flush();
    const partialButton = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Add partial arrival to Today");
    assert.ok(partialButton && !partialButton.disabled,
      "the reconciled protected-service source permits the owner-reviewed partial arrival");
    assert.match(container.querySelector(".today-calendar-schedule-review")?.textContent ?? "", /Late arrival: 5 of 30 minutes remain/u);
    await click("Add partial arrival to Today");
    agenda = container.querySelector(".today-dated-agenda");
    assert.match(agenda?.textContent ?? "", /Synthetic Workbench calendar meeting[\s\S]*personal-plan time 16:15[\s\S]*Late arrival: 5 of 30 minutes remain/u,
      "Week preserves the source interval and owner-selected arrival after acceptance");
    await chooseHorizon("Today");
    assert.match(container.querySelector(".today-dated-agenda")?.textContent ?? "", /personal-plan time 16:15[\s\S]*Late arrival: 5 of 30 minutes remain/u,
      "Today shows the same accepted arrival");

    await importLifePulseFile(true, 2, "CANCELLED", "155000", "162000");
    assert.equal(calendarRows(container.querySelector(".today-dated-agenda"), independentTaskTitle).length, 0,
      "a Life Pulse cancellation withdraws attendance from Today before acceptance");
    assert.match(container.querySelector(".today-calendar-plan-list")?.textContent ?? "", /Withdrawn from suggestion/u,
      "the cancelled source remains as an owner-reviewable history row");
    assert.match(container.querySelector(".today-calendar-plan-list")?.textContent ?? "", /Pending your review/u,
      "the withdrawn citation distinguishes its pending plan review from the source fact");
    await click("Accept source changes");
    assert.equal(calendarRows(container.querySelector(".today-dated-agenda"), independentTaskTitle).length, 0,
      "accepting the cancellation cannot restore attendance in Today");
    assert.match(container.querySelector(".today-calendar-plan-list")?.textContent ?? "", /Accepted source status/u,
      "the retained withdrawn citation now says its source status was accepted");
    assert.doesNotMatch(container.querySelector(".today-calendar-plan-list")?.textContent ?? "", /Pending your review|pending owner review/iu,
      "accepted source history no longer claims to be pending review");
    agenda = await chooseHorizon("Week");
    assert.equal(calendarRows(agenda, independentTaskTitle).length, 0,
      "the accepted cancellation removes the event from Week as well");
    assert.equal(householdRows(agenda, independentTaskTitle).length, 1,
      "the accepted cancellation leaves the same-title household task in Week");
    assert.match(container.querySelector(".today-calendar-plan-list")?.textContent ?? "", /Withdrawn from suggestion/u,
      "the source cancellation remains visible after its plan status is accepted");
    assert.match(container.querySelector(".today-calendar-plan-list")?.textContent ?? "", /Accepted source status/u);

    await chooseHorizon("Today");
    await importLifePulseFile(true, 0, "CONFIRMED", "170000", "173000", {
      uid: "synthetic-independent-clear-event@example.test",
    });
    await plannerSelectEvent("Synthetic Workbench calendar meeting");
    await click("Add to Today and Week");
    assert.equal(calendarRows(container.querySelector(".today-dated-agenda"), independentTaskTitle).length, 1,
      "a new imported local event can be added after a prior source cancellation");
    assert.equal(householdRows(container.querySelector(".today-dated-agenda"), independentTaskTitle).length, 1,
      "re-adding a calendar event does not merge or overwrite the household task");

    await click("Clear local calendar files and selections from this tab");
    const todayAfterClear = container.querySelector(".today-dated-agenda");
    assert.equal(calendarRows(todayAfterClear, independentTaskTitle).length, 0,
      "explicitly clearing local calendar files withdraws the accepted event from Today");
    assert.equal(householdRows(todayAfterClear, independentTaskTitle).length, 1,
      "explicitly clearing a same-title event preserves the directly added household task in Today");
    assert.match(container.querySelector(".today-calendar-plan-list")?.textContent ?? "", /Withdrawn from suggestion/u,
      "clearing a local source leaves an owner-reviewable withdrawn citation instead of silently erasing history");
    agenda = await chooseHorizon("Week");
    assert.equal(calendarRows(agenda, independentTaskTitle).length, 0,
      "explicitly clearing the local source also withdraws its event from Week");
    assert.equal(householdRows(agenda, independentTaskTitle).length, 1,
      "the same-title household task remains available in Week after source clearing");
    await click("Accept source changes");
    const weekAfterAccept = container.querySelector(".today-dated-agenda");
    assert.equal(calendarRows(weekAfterAccept, independentTaskTitle).length, 0,
      "accepting the source removal keeps the calendar event out of Week");
    assert.equal(householdRows(weekAfterAccept, independentTaskTitle).length, 1);
    assert.match(container.querySelector(".today-calendar-plan-list")?.textContent ?? "", /Accepted source status/u,
      "accepted source clearing remains visibly distinguished from a pending review");

    assert.equal(fetchCalls.some((call) => call.method !== "GET"), false, "the local-calendar plan flow sends no write to Continuity or storage APIs");
    assert.equal(fetchCalls.some((call) => /^https?:/iu.test(call.path)), false, "the synthetic test uses no external calendar provider or news source");
    assert.equal(fetchCalls.some((call) => /continuity\/items/u.test(call.path) && call.method !== "GET"), false,
      "Calendar source reconciliation does not write to the service-owned store");
  } finally {
    if (root) await React.act(async () => { root.unmount(); });
    for (const [key, descriptor] of originalDescriptors) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    dom.close();
  }
});
