import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { webcrypto } from "node:crypto";
import { fileURLToPath } from "node:url";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";
import { CONTINUITY_SYNTHETIC_NOTE_BODY_V1, CONTINUITY_SYNTHETIC_NOTE_BODY_V2, CONTINUITY_SYNTHETIC_NOTE_TITLE, CONTINUITY_SYNTHETIC_SOURCE } from "./continuity-synthetic-source.ts";

const ownerBoundary409 = "sensitive owner actions are unavailable until same-user process isolation and OS-backed user verification are qualified";
const storeID = "synthetic-continuity-ui-journey";
const syntheticRetention = "persistent_database_candidate_unqualified";
const syntheticRecovery = "restart_readback_unqualified";
const syntheticVault = "not_qualified";
const appRoot = fileURLToPath(new URL("../", import.meta.url));
const appViteConfig = fileURLToPath(new URL("../vite.config.ts", import.meta.url));

let vite;
let ContinuityWorkbench;
let ProtectedContinuityWorkbench;
let ContinuitySessionPlanning;

before(async () => {
  vite = await createServer({
    root: appRoot,
    configFile: appViteConfig,
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  ({ default: ContinuityWorkbench, ProtectedContinuityWorkbench } = await vite.ssrLoadModule("/src/ContinuityWorkbench.tsx"));
  ({ ContinuitySessionPlanning } = await vite.ssrLoadModule("/src/ContinuitySessionPlanning.tsx"));
});

after(async () => {
  await vite?.close();
});

function makeTestBrowser() {
  const listeners = new Map();
  let nextInterval = 1;
  const location = { search: "", pathname: "/continuity/", hash: "", href: "http://localhost/continuity/" };
  const window = {
    location,
    history: {
      state: null,
      replaceState(_state, _title, path) {
        const next = new URL(path, location.href);
        location.pathname = next.pathname;
        location.search = next.search;
        location.hash = next.hash;
        location.href = next.toString();
      },
    },
    addEventListener(name, listener) {
      const group = listeners.get(name) ?? new Set();
      group.add(listener);
      listeners.set(name, group);
    },
    removeEventListener(name, listener) {
      listeners.get(name)?.delete(listener);
    },
    setInterval() { return nextInterval++; },
    clearInterval() {},
    setTimeout(callback) { return setImmediate(callback); },
    dispatch(name) {
      for (const listener of listeners.get(name) ?? []) listener();
    },
  };
  const document = {
    hidden: false,
    activeElement: null,
    body: { style: { overflow: "" } },
    addEventListener() {},
    removeEventListener() {},
  };
  const original = {
    window: globalThis.window,
    document: globalThis.document,
    HTMLElement: globalThis.HTMLElement,
    fetch: globalThis.fetch,
    crypto: Object.getOwnPropertyDescriptor(globalThis, "crypto"),
  };
  globalThis.window = window;
  globalThis.document = document;
  globalThis.HTMLElement = class HTMLElementFixture {};
  Object.defineProperty(globalThis, "crypto", { configurable: true, value: webcrypto });
  return {
    window,
    restore() {
      if (original.window === undefined) delete globalThis.window;
      else globalThis.window = original.window;
      if (original.document === undefined) delete globalThis.document;
      else globalThis.document = original.document;
      if (original.HTMLElement === undefined) delete globalThis.HTMLElement;
      else globalThis.HTMLElement = original.HTMLElement;
      globalThis.fetch = original.fetch;
      if (original.crypto) Object.defineProperty(globalThis, "crypto", original.crypto);
      else delete globalThis.crypto;
    },
  };
}

function makeSyntheticCore({ ownerQualified = true, retention = syntheticRetention, recovery = syntheticRecovery } = {}) {
  const state = {
    ownerQualified,
    retention,
    recovery,
    revision: 0,
    items: [],
    serviceStartedAt: "2026-11-09T14:00:00.000Z",
    calls: [],
    listStatusOverride: 0,
    pauseNextListRead: false,
    listReadPending: false,
    resumeListRead: null,
  };
  const etag = () => `"continuity-${storeID}-${state.revision}"`;
  const json = (value, status = 200, headers = {}) => new Response(JSON.stringify(value), {
    status,
    headers: { "Content-Type": "application/json", ...headers },
  });
  const nextVersion = (number, input, provenance = input.provenance) => ({
    number,
    title: input.title,
    body: input.body,
    topic: input.topic ?? "",
    valid_from: input.valid_from ?? "",
    valid_until: input.valid_until ?? "",
    saved_at: `2026-11-09T14:${String(number).padStart(2, "0")}:00.000Z`,
    ...(provenance ? { provenance } : {}),
  });
  const assertCurrent = (init) => new Headers(init?.headers).get("If-Match") === etag();
  globalThis.fetch = async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    state.calls.push({ path, method, headers: new Headers(init.headers), body: init.body });
    if (path === "/api/v1/owner-verification/status" && method === "GET") {
      return json({ service_started_at: state.serviceStartedAt });
    }
    if (path === "/api/v1/security-boundary" && method === "GET") {
      const status = state.ownerQualified ? "qualified" : "not_qualified";
      return json({ host_capabilities: {
        host_os: "windows", host_architecture: "amd64", execution_location: "local",
        core_scope: "shared_local_core", same_user_process_isolation: status,
        owner_verification: status, protected_storage: "synthetic_only", background_execution: "disabled",
        paired_device_approval: "unavailable", remote_execution: "unavailable",
      } });
    }
    if (path === "/api/v1/continuity/items" && method === "GET") {
      if (!state.ownerQualified) return json({ error: ownerBoundary409 }, 409);
      if (state.listStatusOverride) return json({ error: `synthetic list failure ${state.listStatusOverride}` }, state.listStatusOverride);
      if (state.pauseNextListRead) {
        state.pauseNextListRead = false;
        state.listReadPending = true;
        await new Promise((resolve) => {
          state.resumeListRead = () => {
            state.listReadPending = false;
            state.resumeListRead = null;
            resolve();
          };
        });
      }
      if (new Headers(init.headers).get("If-None-Match") === etag()) {
        return new Response(null, { status: 304, headers: { ETag: etag() } });
      }
      return json({
        items: structuredClone(state.items), retention: state.retention,
        recovery: state.recovery, vault_qualification: syntheticVault,
      }, 200, { ETag: etag() });
    }
    if (path === "/api/v1/continuity/items" && method === "POST") {
      if (!state.ownerQualified) return json({ error: ownerBoundary409 }, 409);
      if (!assertCurrent(init)) return json({ error: "stale synthetic test ETag" }, 412);
      const inputData = JSON.parse(init.body);
      const itemID = state.retention === "process_session_only" ? `synthetic-continuity-item-${String(state.items.length + 1).padStart(3, "0")}` : "synthetic-continuity-item-001";
      const item = { id: itemID, kind: inputData.kind, versions: [nextVersion(state.items.length + 1, inputData)] };
      state.revision += 1;
      state.items = state.retention === "process_session_only" ? [...state.items, item] : [item];
      return json(item, 201, { ETag: etag() });
    }
    const correctionMatch = path.match(/^\/api\/v1\/continuity\/items\/([^/]+)\/correction$/);
    if (correctionMatch && method === "POST") {
      if (!state.ownerQualified) return json({ error: ownerBoundary409 }, 409);
      if (!assertCurrent(init)) return json({ error: "stale synthetic test ETag" }, 412);
      const item = state.items.find((candidate) => candidate.id === decodeURIComponent(correctionMatch[1]));
      const inputData = JSON.parse(init.body);
      const latest = item?.versions.at(-1);
      if (!item || !latest || inputData.expected_version !== latest.number || !inputData.confirm_exact_version) {
        return json({ error: "stale synthetic test version" }, 412);
      }
      const provenance = latest.provenance ? { ...latest.provenance, review_state: "owner_corrected" } : undefined;
      const current = nextVersion(latest.number + 1, inputData, provenance);
      item.versions.push(current);
      state.revision += 1;
      return json({ item_id: item.id, kind: item.kind, current_version: current, revision: state.revision,
        retention: syntheticRetention, recovery: syntheticRecovery, vault_qualification: syntheticVault }, 200, { ETag: etag() });
    }
    const forgetMatch = path.match(/^\/api\/v1\/continuity\/items\/([^/]+)\/forget$/);
    if (forgetMatch && method === "POST") {
      if (!state.ownerQualified) return json({ error: ownerBoundary409 }, 409);
      if (!assertCurrent(init)) return json({ error: "stale synthetic test ETag" }, 412);
      const inputData = JSON.parse(init.body);
      const itemID = decodeURIComponent(forgetMatch[1]);
      const item = state.items.find((candidate) => candidate.id === itemID);
      if (!item || inputData.expected_version !== item.versions.at(-1)?.number || !inputData.confirm_exact_item) {
        return json({ error: "stale synthetic test version" }, 412);
      }
      state.revision += 1;
      state.items = state.items.filter((candidate) => candidate.id !== itemID);
      return json({ item_id: itemID, removed: true, absent_from_current_session: true, revision: state.revision,
        retention: syntheticRetention, recovery: syntheticRecovery, vault_qualification: syntheticVault,
        erasure_guarantee: "not_securely_erased" }, 200, { ETag: etag() });
    }
    throw new Error(`Unexpected Continuity UI test request: ${method} ${path}`);
  };
  return state;
}

function mountWorkbench(component = ProtectedContinuityWorkbench) {
  const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
  const hooks = [];
  let cursor = 0;
  let pendingEffects = [];
  const sameDeps = (left, right) => left && right && left.length === right.length &&
    left.every((value, index) => Object.is(value, right[index]));
  const dispatcher = {
    useState(initial) {
      const index = cursor++;
      if (!hooks[index]) hooks[index] = { value: typeof initial === "function" ? initial() : initial };
      return [hooks[index].value, (next) => {
        hooks[index].value = typeof next === "function" ? next(hooks[index].value) : next;
      }];
    },
    useRef(initial) {
      const index = cursor++;
      if (!hooks[index]) hooks[index] = { value: { current: initial } };
      return hooks[index].value;
    },
    useMemo(factory, deps) {
      const index = cursor++;
      if (!hooks[index] || !sameDeps(hooks[index].deps, deps)) hooks[index] = { value: factory(), deps };
      return hooks[index].value;
    },
    useCallback(callback, deps) { return dispatcher.useMemo(() => callback, deps); },
    useId() { return `:test-${cursor++}:`; },
    useEffect(effect, deps) {
      const index = cursor++;
      if (!hooks[index] || !sameDeps(hooks[index].deps, deps)) {
        pendingEffects.push(() => {
          hooks[index]?.cleanup?.();
          hooks[index] = { deps, cleanup: effect() };
        });
      }
    },
    useLayoutEffect(effect, deps) { return dispatcher.useEffect(effect, deps); },
  };
  return {
    render(...componentArgs) {
      cursor = 0;
      pendingEffects = [];
      const previous = internals.H;
      internals.H = dispatcher;
      let tree;
      try { tree = component(...componentArgs); }
      finally { internals.H = previous; }
      for (const effect of pendingEffects) effect();
      return tree;
    },
    close() { for (const hook of hooks) hook?.cleanup?.(); },
  };
}

function textContent(node) {
  if (Array.isArray(node)) return node.map(textContent).join("");
  if (typeof node === "string" || typeof node === "number") return String(node);
  return node && typeof node === "object" ? textContent(node.props?.children) : "";
}

function findElement(tree, predicate) {
  if (Array.isArray(tree)) {
    for (const child of tree) {
      const found = findElement(child, predicate);
      if (found) return found;
    }
    return null;
  }
  if (!tree || typeof tree !== "object") return null;
  if (predicate(tree)) return tree;
  return findElement(tree.props?.children, predicate);
}

function findButton(tree, label) {
  return findElement(tree, (element) => element.type === "button" && textContent(element).includes(label));
}

function findCheckbox(tree, label) {
  const parent = findElement(tree, (element) => element.type === "label" && textContent(element).includes(label));
  return parent ? findElement(parent.props.children, (element) => element.type === "input" && element.props.type === "checkbox") : null;
}

function findField(tree, type, placeholder) {
  return findElement(tree, (element) => element.type === type && element.props.placeholder === placeholder);
}

function itemGridText(tree) {
  return textContent(findElement(tree, (element) => element.type === "div" && element.props.className === "cw-item-grid"));
}

test("one-use session planning removes the fragment before consume and never mounts protected or tab storage", async () => {
  const browser = makeTestBrowser();
  const handoffID = "a".repeat(64);
  browser.window.location.search = "?view=workbench&mode=session-planning";
  browser.window.location.hash = `#handoff=${handoffID}`;
  browser.window.location.href = `http://localhost/continuity/${browser.window.location.search}${browser.window.location.hash}`;
  let localStorageAccesses = 0;
  let sessionStorageAccesses = 0;
  Object.defineProperty(browser.window, "localStorage", { configurable: true, get() { localStorageAccesses += 1; throw new Error("session planning accessed localStorage"); } });
  Object.defineProperty(browser.window, "sessionStorage", { configurable: true, get() { sessionStorageAccesses += 1; throw new Error("session planning accessed sessionStorage"); } });
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ path: String(input), method: init.method ?? "GET", headers: new Headers(init.headers), body: init.body, hashAtRequest: browser.window.location.hash });
    return new Response(JSON.stringify({ handoff: {
      confirmed_nonsensitive: true,
      work_date: "2026-11-26",
      household_tasks: [{ id: "task-synthetic-01", title: "Put recycling out", date: "2026-11-26", done: false }],
      calendar_events: [{
        id: "SYNTHETIC-GOOGLE-ROW-SENTINEL-71A9",
        title: "Synthetic late meeting",
        location: "Synthetic meeting room",
        starts_at: "2026-11-26T15:50:00-05:00",
        ends_at: "2026-11-26T16:20:00-05:00",
        source_digest: "f".repeat(64),
        uid_fingerprint: "e".repeat(64),
        sequence: 4,
        status: "confirmed",
        recurring: false,
        transparent: false,
        source_provider: "google_calendar",
        start_date: "2026-11-26",
        start_time: "15:50",
        time_zone: "America/New_York",
        duration_minutes: 30,
        eligible_for_plan: true,
        plan_eligibility_reason: "",
      }],
      calendar_items: [{
        id: "synthetic-calendar-plan-item-01",
        uid_fingerprint: "e".repeat(64),
        source_digest: "f".repeat(64),
        sequence: 4,
        title: "Synthetic late meeting",
        location: "Synthetic meeting room",
        date: "2026-11-26",
        time: "15:50",
        time_zone: "America/New_York",
        scheduled_date: "2026-11-26",
        scheduled_time: "16:15",
        duration_minutes: 30,
        source_status: "current",
        withdrawal_reason: "",
        source_provider: "google_calendar",
      }],
    } }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  const route = ContinuityWorkbench();
  assert.equal(route.type, ContinuitySessionPlanning, "session-planning route selects its isolated one-use component");
  const mounted = mountWorkbench(ContinuitySessionPlanning);
  try {
    const { tree, html } = await waitForMarkup(mounted, /Put recycling out/);
    assert.match(html, /<h1>Session planning<\/h1>/);
    assert.match(html, /Put recycling out/);
    assert.match(html, /Exit session planning without saving/);
    assert.doesNotMatch(html, /PROTECTED ACCESS BLOCKED|Synthetic continuity emergency reserve|Synthetic continuity conference/);
    assert.equal(browser.window.location.hash, "", "the one-use ID is removed from browser history before network use");
    assert.equal(requests.length, 1);
    assert.equal(requests[0].path, "/api/v1/planning-handoffs/session/consume");
    assert.equal(requests[0].method, "POST");
    assert.equal(requests[0].headers.get("X-BHG-Owner-Started"), "true");
    assert.equal(requests[0].hashAtRequest, "");
    const planner = findElement(tree, (element) => typeof element.type === "function" && element.type.name === "TodayPlanningPartnerPanel");
    assert.ok(planner);
    assert.equal(planner.props.storageMode, "ephemeral-handoff");
    assert.equal(planner.props.calendarEvents[0].endsAt, "2026-11-26T16:20:00-05:00", "the publisher end crosses the one-use handoff unchanged");
    assert.equal(planner.props.sessionHandoff.calendar_items[0].scheduled_time, "16:15", "the reviewed personal arrival time crosses the handoff separately");
    const plannerMount = mountWorkbench(planner.type);
    let plannerTree;
    try { plannerTree = plannerMount.render(planner.props); }
    finally { plannerMount.close(); }
    const sharedAgenda = findElement(plannerTree, (element) => typeof element.type === "function" && element.type.name === "PlanningAgendaPanel");
    assert.ok(sharedAgenda, "Continuity renders the shared calendar-aware agenda");
    const agendaMount = mountWorkbench(sharedAgenda.type);
    let agendaTree;
    try { agendaTree = agendaMount.render(sharedAgenda.props); }
    finally { agendaMount.close(); }
    const agendaText = textContent(agendaTree);
    assert.match(agendaText, /Late arrival: 5 of 30 minutes remain/u);
    assert.match(agendaText, /3:50 PM/u);
    assert.match(agendaText, /4:20 PM/u);
    assert.match(agendaText, /publisher interval is unchanged/u);
    assert.equal(localStorageAccesses, 0);
    assert.equal(sessionStorageAccesses, 0);
    assert.equal(requests.some((request) => request.path.startsWith("/api/v1/continuity/")), false);
  } finally {
    mounted.close();
    browser.restore();
  }
});

async function waitForMarkup(mounted, pattern) {
  let lastMarkup = "";
  for (let attempt = 0; attempt < 60; attempt += 1) {
    const tree = mounted.render();
    const html = renderToStaticMarkup(tree);
    lastMarkup = html;
    if (pattern.test(html)) return { tree, html };
    await new Promise((resolve) => setImmediate(resolve));
  }
  assert.fail(`Continuity UI never rendered ${pattern}; last markup: ${lastMarkup.slice(0, 1600)}`);
}

test("normal Continuity fails closed on protected 409 and keeps shared plan and Life Pulse context bounded", async () => {
  const browser = makeTestBrowser();
  let localStorageAccesses = 0;
  let sessionStorageAccesses = 0;
  Object.defineProperty(browser.window, "localStorage", {
    configurable: true,
    get() {
      localStorageAccesses += 1;
      throw new Error("normal Continuity workbench accessed localStorage");
    },
  });
  Object.defineProperty(browser.window, "sessionStorage", {
    configurable: true,
    get() {
      sessionStorageAccesses += 1;
      return {
        getItem(key) {
          plannerReads.push(key);
          return null;
        },
        setItem(key) {
          plannerWrites.push(key);
        },
      };
    },
  });
  const state = makeSyntheticCore({ ownerQualified: false });
  const mounted = mountWorkbench();
  try {
    const { tree, html } = await waitForMarkup(mounted, /PROTECTED ACCESS BLOCKED/);
    assert.ok(html.includes(ownerBoundary409), "the exact owner-verification explanation remains available in technical details");
    assert.match(html, /<strong>Saved items are locked on this device\.<\/strong>/);
    assert.match(html, /<summary>Technical details<\/summary>/);
    assert.match(html, /This owner-protected list read returned HTTP 409 before any item action/);
    assert.match(html, /FABRICATED SOURCE/, "the optional synthetic source remains explicitly labeled");
    assert.match(html, /<strong>—<\/strong><small>list unavailable<\/small>/, "a denied protected read never looks like an empty store");
    assert.doesNotMatch(html, /00 saved items/);
    assert.match(html, /ONE REVIEWABLE PLAN · SAVINGS · WORKDAY/, "Continuity mounts the shared planning editor");
    assert.match(html, /Owner plan · draft/, "the shared editor starts blank when protected reads are denied");
    assert.doesNotMatch(html, /Synthetic continuity emergency reserve|Synthetic continuity conference|Synthetic continuity credential/,
      "a denied owner read cannot be replaced with example plan data");
    const sharedPlanner = findElement(tree, (element) => typeof element.type === "function" && element.type.name === "TodayPlanningPartnerPanel");
    assert.ok(sharedPlanner, "the normal Continuity home includes the shared planning surface");
    assert.equal(sharedPlanner.props.storageMode, "protected-service");
    assert.ok(findElement(tree, (element) => element.type === "a" && element.props.href === "#continuity-storage-workspace"),
      "the first-screen app navigation includes a direct Storage and recovery jump");
    assert.match(html, /id="continuity-storage-workspace"/, "the Storage jump targets the real workspace section");
    assert.match(html, /Life Pulse connects current events to the parts of life you care about/);
    assert.doesNotMatch(html, /Community room planning note/, "a denied protected read never seeds a sample item into the normal workbench");
    assert.match(html, /Recheck access/);
    assert.match(html, /Try synthetic example/);
    assert.match(html, /href="\/continuity\/\?view=workbench&amp;mode=synthetic-preview"/, "the synthetic example link carries the correct route query");
    assert.equal(state.items.length, 0);
    assert.equal(state.calls.some((call) => call.method !== "GET" && call.path.startsWith("/api/v1/continuity/items")), false);
    assert.equal(localStorageAccesses, 0, "the protected-list failure never falls back to browser-profile storage");
    assert.equal(sessionStorageAccesses, 0, "planning storage is owned by Commitments, not loaded into Continuity");
  } finally {
    mounted.close();
    browser.restore();
  }
});

test("Continuity remains usable when tab-scoped planning storage is unavailable", async () => {
  const browser = makeTestBrowser();
  let localStorageAccesses = 0;
  let sessionStorageAccesses = 0;
  Object.defineProperty(browser.window, "localStorage", {
    configurable: true,
    get() {
      localStorageAccesses += 1;
      throw new Error("unexpected localStorage access");
    },
  });
  Object.defineProperty(browser.window, "sessionStorage", {
    configurable: true,
    get() {
      sessionStorageAccesses += 1;
      throw new Error("synthetic session storage unavailable");
    },
  });
  const state = makeSyntheticCore({ ownerQualified: false });
  const mounted = mountWorkbench();
  try {
    const { html } = await waitForMarkup(mounted, /PROTECTED ACCESS BLOCKED/);
    assert.match(html, /PROTECTED ACCESS BLOCKED/);
    assert.match(html, /ONE REVIEWABLE PLAN · SAVINGS · WORKDAY/);
    assert.match(html, /Owner plan · draft/);
    assert.equal(sessionStorageAccesses, 0, "Continuity does not open the plan's tab storage");
    assert.equal(localStorageAccesses, 0);
    assert.equal(state.items.length, 0);
    assert.equal(state.calls.some((call) => call.method !== "GET" && call.path.startsWith("/api/v1/continuity/items")), false);
  } finally {
    mounted.close();
    browser.restore();
  }
});

test("Continuity opens on recent saved items with search and a distinct successfully-empty state", async () => {
  const browser = makeTestBrowser();
  const state = makeSyntheticCore({ retention: "process_session_only", recovery: "process_session_only" });
  const mounted = mountWorkbench();
  try {
    let view = await waitForMarkup(mounted, /Nothing here yet\./);
    assert.match(view.html, /<strong>00<\/strong><small>saved items<\/small>/, "zero is shown after a successful empty read");
    assert.ok(findField(view.tree, "input", "Search notes, plans, or topics"));
    findButton(view.tree, "Add a note").props.onClick();
    view = mounted.render();
    findField(view, "input", "Something I want to remember").props.onChange({ target: { value: "First saved note" }, currentTarget: { value: "First saved note" } });
    findField(view, "textarea", "Write only what you want to carry forward.").props.onChange({ target: { value: "A detail to keep nearby." }, currentTarget: { value: "A detail to keep nearby." } });
    view = mounted.render();
    await findElement(view, (element) => element.type === "form" && element.props.className === "cw-compose").props.onSubmit({ preventDefault() {} });
    view = await waitForMarkup(mounted, /First saved note/);

    findButton(view.tree, "Add a note").props.onClick();
    view = mounted.render();
    findField(view, "input", "Something I want to remember").props.onChange({ target: { value: "Recent travel note" }, currentTarget: { value: "Recent travel note" } });
    findField(view, "textarea", "Write only what you want to carry forward.").props.onChange({ target: { value: "Check the train time." }, currentTarget: { value: "Check the train time." } });
    view = mounted.render();
    await findElement(view, (element) => element.type === "form" && element.props.className === "cw-compose").props.onSubmit({ preventDefault() {} });
    view = await waitForMarkup(mounted, /Recent travel note/);

    const gridStart = view.html.indexOf('<div class="cw-item-grid">');
    const recentIndex = view.html.indexOf("Recent travel note", gridStart);
    const firstIndex = view.html.indexOf("First saved note", gridStart);
    assert.ok(recentIndex >= gridStart && recentIndex < firstIndex, "the newest saved item appears before earlier items");
    const search = findField(view.tree, "input", "Search notes, plans, or topics");
    search.props.onChange({ target: { value: "train time" }, currentTarget: { value: "train time" } });
    view = mounted.render();
    assert.match(itemGridText(view), /Recent travel note/);
    assert.doesNotMatch(itemGridText(view), /First saved note/, "the note search filters the saved-item list while other page sections may show current item metadata");
    findField(view, "input", "Search notes, plans, or topics").props.onChange({ target: { value: "not present" }, currentTarget: { value: "not present" } });
    view = mounted.render();
    assert.match(renderToStaticMarkup(view), /No matching notes or plans/);
    findButton(view, "Clear search").props.onClick();
    view = mounted.render();
    assert.match(itemGridText(view), /First saved note/);
    assert.equal(state.items.length, 2);
  } finally {
    mounted.close();
    browser.restore();
  }
});

test("owner-verification write 409 uses a cause-neutral rejection notice and never resubmits", async () => {
  const browser = makeTestBrowser();
  const state = makeSyntheticCore();
  const mounted = mountWorkbench();
  try {
    let view = await waitForMarkup(mounted, /No fixed note is in the protected list/);
    findButton(view.tree, "Save fixed cited note").props.onClick();
    view = await waitForMarkup(mounted, /SYNTHETIC SOURCE PASSAGE/);
    const sourceReview = findCheckbox(view.tree, "I reviewed this exact synthetic passage");
    assert.ok(sourceReview);
    sourceReview.props.onChange({ target: { checked: true } });
    view = mounted.render();
    const saveForm = findElement(view, (element) => element.type === "form");
    state.ownerQualified = false;
    await saveForm.props.onSubmit({ preventDefault() {} });

    view = await waitForMarkup(mounted, /owner access or the reviewed list\/item version could not be confirmed/);
    assert.match(view.html, /BHG did not accept this change/);
    assert.doesNotMatch(view.html, /because its reviewed list or item version is no longer current/);
    assert.equal(state.calls.filter((call) => call.path === "/api/v1/continuity/items" && call.method === "POST").length, 1);
    assert.equal(state.items.length, 0, "a rejected owner-gated write did not create a synthetic item");
  } finally {
    mounted.close();
    browser.restore();
  }
});

test("reviewer can cite a synthetic passage, read it after core restart, correct history, and forget the exact item", async () => {
  const browser = makeTestBrowser();
  const state = makeSyntheticCore();
  const mounted = mountWorkbench();
  try {
    let view = await waitForMarkup(mounted, /No fixed note is in the protected list/);
    assert.match(view.html, /Start from one exact passage/);
    assert.match(view.html, /PROTECTED SYNTHETIC CANDIDATE/);
    assert.match(view.html, /Open browser-only preview/);
    assert.doesNotMatch(view.html, /Draft a plan from it/);
    findButton(view.tree, "Save fixed cited note").props.onClick();

    view = await waitForMarkup(mounted, /SYNTHETIC SOURCE PASSAGE/);
    assert.ok(view.html.includes(CONTINUITY_SYNTHETIC_SOURCE.quote));
    assert.match(view.html, /Source SHA-256/);
    assert.match(view.html, /Selected passage SHA-256/);
    assert.equal(findButton(view.tree, "Save fixed V1 note").props.disabled, true, "source citation requires explicit review");
    const sourceReview = findCheckbox(view.tree, "I reviewed this exact synthetic passage");
    assert.ok(sourceReview);
    sourceReview.props.onChange({ target: { checked: true } });
    view = mounted.render();
    const saveForm = findElement(view, (element) => element.type === "form");
    await saveForm.props.onSubmit({ preventDefault() {} });

    view = await waitForMarkup(mounted, /Note added and confirmed by a fresh read/);
    assert.equal(state.items.length, 1);
    const firstVersion = state.items[0].versions[0];
    assert.equal(firstVersion.provenance.source_kind, "synthetic");
    assert.equal(firstVersion.provenance.source_ref, CONTINUITY_SYNTHETIC_SOURCE.sourceRef);
    assert.equal(firstVersion.provenance.review_state, "owner_reviewed");
    assert.equal(firstVersion.title, CONTINUITY_SYNTHETIC_NOTE_TITLE);
    assert.equal(firstVersion.body, CONTINUITY_SYNTHETIC_NOTE_BODY_V1);
    assert.equal(firstVersion.provenance.quote_sha256, await digestForTest(CONTINUITY_SYNTHETIC_SOURCE.quote));
    assert.ok(state.calls.some((call) => call.path === "/api/v1/continuity/items" && call.method === "POST"));

    state.pauseNextListRead = true;
    findButton(view.tree, "Read again from protected core").props.onClick();
    view = await waitForMarkup(mounted, /Connecting to the BHG core/);
    assert.equal(state.listReadPending, true, "the synthetic protected list read remains pending");
    assert.doesNotMatch(view.html, /EXACT PROTECTED LIST READBACK|Protected readback reference/,
      "the prior item and ETag reference are hidden while the protected list refresh is pending");
    state.resumeListRead();
    view = await waitForMarkup(mounted, /EXACT PROTECTED LIST READBACK/);
    assert.match(view.html, /Protected readback reference \(not a signed receipt\)/);
    assert.match(view.html, /After an approved core restart and fresh owner login, choose Read again from protected core/);
    assert.match(view.html, /protected-storage and recovery qualification remain open until their full acceptance gates pass/);

    state.listStatusOverride = 502;
    findButton(view.tree, "Read again from protected core").props.onClick();
    view = await waitForMarkup(mounted, /CORE UNAVAILABLE/);
    assert.doesNotMatch(view.html, /EXACT PROTECTED LIST READBACK|Protected readback reference|Community room planning note/,
      "a failed protected read removes the stale reference and item from the normal workbench");
    state.listStatusOverride = 0;
    findButton(view.tree, "Retry connection").props.onClick();
    view = await waitForMarkup(mounted, /EXACT PROTECTED LIST READBACK/);
    assert.ok(view.html.includes("Protected readback reference (not a signed receipt)"),
      "the protected readback appears again only after a successful fresh list read");

    state.serviceStartedAt = "2026-11-09T14:10:00.000Z";
    browser.window.dispatch("focus");
    view = await waitForMarkup(mounted, /Fresh read after core restart returned the same 1 item and version history/);
    assert.match(view.html, /restart readback remains unqualified/);

    mounted.close();
    const reopened = mountWorkbench();
    try {
      view = await waitForMarkup(reopened, /aria-label="Open Community room planning note"/);
      const openItem = findElement(view.tree, (element) => element.type === "button" && element.props["aria-label"] === "Open Community room planning note");
      assert.ok(openItem, "reopened app reads the synthetic note from the shared API");
      openItem.props.onClick();
      view = await waitForMarkup(reopened, /Current wording/);
      assert.ok(view.html.includes(CONTINUITY_SYNTHETIC_SOURCE.sourceRef));
      assert.ok(view.html.includes("owner_reviewed"));
      findButton(view.tree, "Correct this exact version").props.onClick();

      view = await waitForMarkup(reopened, /I reviewed the current wording, version 1, and confirm this exact correction/);
      const correctedBody = CONTINUITY_SYNTHETIC_NOTE_BODY_V2;
      const correctionField = findField(view.tree, "textarea", "Write only what you want to carry forward.");
      assert.equal(correctionField.props.value, correctedBody);
      assert.equal(correctionField.props.readOnly, true, "the protected route exposes only its fixed V2 correction");
      assert.equal(findButton(view.tree, "Save fixed V2 correction").props.disabled, true, "exact correction needs owner confirmation");
      const exactCorrection = findCheckbox(view.tree, "I reviewed the current wording, version 1, and confirm this exact correction");
      assert.ok(exactCorrection);
      exactCorrection.props.onChange({ target: { checked: true } });
      view = reopened.render();
      const correctionForm = findElement(view, (element) => element.type === "form");
      await correctionForm.props.onSubmit({ preventDefault() {} });

      view = await waitForMarkup(reopened, /Updated and confirmed by a fresh read/);
      assert.equal(state.items[0].versions.length, 2);
      assert.equal(state.items[0].versions[0].body, CONTINUITY_SYNTHETIC_SOURCE.quote);
      assert.equal(state.items[0].versions[1].body, correctedBody);
      assert.equal(state.items[0].versions[1].provenance.review_state, "owner_corrected");
      const openCorrected = findElement(view.tree, (element) => element.type === "button" && element.props["aria-label"] === "Open Community room planning note");
      openCorrected.props.onClick();
      view = await waitForMarkup(reopened, /Earlier versions \(1\)/);
      assert.ok(view.html.includes(CONTINUITY_SYNTHETIC_SOURCE.quote));
      assert.ok(view.html.includes(correctedBody));
      assert.ok(view.html.includes("owner_corrected"));

      findButton(view.tree, "Forget exact item").props.onClick();
      view = await waitForMarkup(reopened, /Forget this item\?/);
      assert.equal(findButton(view.tree, "Forget this item").props.disabled, true, "forget needs confirmation of the current version");
      const exactForget = findCheckbox(view.tree, "I reviewed this exact item and confirm forgetting version 2");
      assert.ok(exactForget);
      exactForget.props.onChange({ target: { checked: true } });
      view = reopened.render();
      const forgetButton = findButton(view, "Forget this item");
      assert.ok(forgetButton, `forget button disappeared: ${renderToStaticMarkup(view.tree).slice(-1200)}`);
      forgetButton.props.onClick();
      view = await waitForMarkup(reopened, /Verified: the fresh read no longer contains this item/);
      assert.equal(state.items.length, 0);
      assert.match(view.html, /Secure erasure is not established/);
    } finally {
      reopened.close();
    }

    const expectedPaths = new Set([
      "/api/v1/owner-verification/status",
      "/api/v1/security-boundary",
      "/api/v1/continuity/items",
      "/api/v1/continuity/items/synthetic-continuity-item-001/correction",
      "/api/v1/continuity/items/synthetic-continuity-item-001/forget",
    ]);
    assert.ok(state.calls.every((call) => expectedPaths.has(call.path)), "journey calls only the shared Continuity/core status routes");
  } finally {
    mounted.close();
    browser.restore();
  }
});

async function digestForTest(value) {
  const digest = await webcrypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}
