import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";
import { Window } from "happy-dom";

let vite;
let catalogModule;
let workspaceModule;
let navigationModule;
const continuityWorkbenchSource = readFileSync(new URL("./ContinuityWorkbench.tsx", import.meta.url), "utf8");

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  catalogModule = await vite.ssrLoadModule("/../shared/connection-capability.ts");
  workspaceModule = await vite.ssrLoadModule("/../shared/ConnectionsWorkspace.tsx");
  navigationModule = await vite.ssrLoadModule("/../shared/connection-navigation.ts");
});

after(async () => { await vite?.close(); });

test("the shared directory exposes distinct local, bank, payment, communication and device capabilities with no default access", () => {
  const IDs = catalogModule.CONNECTION_CAPABILITIES.map((item) => item.id);
  for (const id of ["local-file", "plaid", "chime", "paypal", "gmail", "google-drive", "microsoft-365", "google-calendar", "microsoft-calendar", "cisco-catalyst", "github", "models", "devices-capsules"]) {
    assert.ok(IDs.includes(id), `missing capability ${id}`);
  }
  assert.ok(catalogModule.CONNECTION_CAPABILITIES.every((item) => item.defaultAccess === "none"));
  const chime = catalogModule.CONNECTION_CAPABILITIES.find((item) => item.id === "chime");
  assert.match(chime.provider, /through Plaid/u);
  assert.match(chime.reason, /not a direct BHG API/u);
  const paypal = catalogModule.CONNECTION_CAPABILITIES.find((item) => item.id === "paypal");
  assert.equal(paypal.readiness, "synthetic");
  assert.match(paypal.reason, /do not establish a live provider connection/u);
  const gmail = catalogModule.CONNECTION_CAPABILITIES.find((item) => item.id === "gmail");
  assert.equal(gmail.readiness, "blocked");
  assert.equal(gmail.route, "gmail");
  assert.match(gmail.providerPermission, /requests Google's gmail\.readonly scope only/u);
  assert.match(gmail.providerPermission, /Gmail send and contacts permissions are not requested/u);
  assert.match(gmail.scope, /1–7 inclusive UTC days.*up to 20 threads.*attachments excluded/u);
  assert.match(gmail.requestedFields, /directory loads no fields/u);
  assert.match(gmail.historyWindow, /at most 20 threads/u);
  assert.match(gmail.custody, /session-only/u);
  const googleCalendar = catalogModule.CONNECTION_CAPABILITIES.find((item) => item.id === "google-calendar");
  const microsoftCalendar = catalogModule.CONNECTION_CAPABILITIES.find((item) => item.id === "microsoft-calendar");
  assert.equal(googleCalendar.readiness, "blocked");
  assert.equal(googleCalendar.route, "calendar");
  assert.match(googleCalendar.provider, /^Google Calendar$/u);
  assert.match(microsoftCalendar.reason, /No Microsoft Graph calendar adapter/u);
  assert.match(microsoftCalendar.reason, /Google Calendar readiness does not describe Microsoft/u);
  assert.equal(microsoftCalendar.readiness, "not-added");
});

test("the same source-selection, scope and provider readiness screen renders in Continuity", () => {
  const html = renderToStaticMarkup(React.createElement(workspaceModule.ConnectionsWorkspace, {
    app: "continuity",
    onClose() {},
  }));
  assert.match(html, /Connections/u);
  assert.match(html, /Choose one source for a specific task/u);
  assert.match(html, /Choose one document/u);
  assert.match(html, /Review account activity before payday/u);
  assert.match(html, /Review Cisco Catalyst inventory/u);
  assert.match(html, /Chime through Plaid/u);
  assert.match(html, /Google Calendar/u);
  assert.match(html, /Microsoft Calendar/u);
  assert.match(html, /Checking current BHG Google Calendar setup readiness/u);
  assert.doesNotMatch(html, /Google or Microsoft calendar/u);
  assert.match(html, /Real bank linking.*not enabled/u);
  assert.doesNotMatch(html, /Connect bank account/u);
  assert.match(html, /Return to this task/u);
});

test("Connections shows current Google readiness and keeps Microsoft Calendar unavailable as a separate provider", async () => {
  const browser = new Window({ url: "http://127.0.0.1:5174/continuity/?view=workbench&panel=connections" });
  const globals = ["window", "document", "navigator", "HTMLElement", "Element", "Node", "Event", "MouseEvent", "MutationObserver", "IS_REACT_ACT_ENVIRONMENT"];
  const previousGlobals = new Map(globals.map((key) => [key, Object.getOwnPropertyDescriptor(globalThis, key)]));
  const previousFetch = globalThis.fetch;
  const readinessRequests = [];
  let openedTask = "";
  for (const key of globals) {
    Object.defineProperty(globalThis, key, {
      configurable: true,
      writable: true,
      value: key === "IS_REACT_ACT_ENVIRONMENT" ? true : key === "window" ? browser : key === "document" ? browser.document : key === "navigator" ? browser.navigator : browser[key],
    });
  }
  globalThis.fetch = async (path, init) => {
    readinessRequests.push({
      path: String(path),
      method: init?.method ?? "GET",
      cache: init?.cache,
      credentials: init?.credentials,
      ownerStarted: new Headers(init?.headers).get("X-BHG-Owner-Started"),
    });
    return {
      ok: true,
      status: 200,
      async json() {
        return {
          state: "blocked",
          ready_to_connect: false,
          first_blocker: "protected_storage_qualification",
          steps: [
            { id: "protected_storage", state: "blocked", detail: "Qualify protected owner storage before starting Google OAuth." },
            { id: "desktop_oauth_client", state: "not_started", detail: "Review an approved Desktop OAuth client after storage qualification." },
            { id: "owner_consent", state: "not_started", detail: "Owner reviews the Google consent screen after setup is ready." },
          ],
        };
      },
    };
  };

  let root;
  try {
    const { createRoot } = await import("react-dom/client");
    const container = browser.document.createElement("div");
    browser.document.body.append(container);
    await React.act(async () => {
      root = createRoot(container);
      root.render(React.createElement(workspaceModule.ConnectionsWorkspace, {
        app: "continuity",
        onClose() {},
        onOpenTask(task) { openedTask = task; },
      }));
    });
    await React.act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });

    const google = container.querySelector('[data-capability-id="google-calendar"]');
    const microsoft = container.querySelector('[data-capability-id="microsoft-calendar"]');
    assert.ok(google);
    assert.ok(microsoft);
    assert.match(google.textContent, /Google Calendar setup is blocked at: protected owner storage/u);
    assert.match(google.textContent, /Qualify protected owner storage before starting Google OAuth/u);
    assert.match(google.textContent, /Open Google Calendar in Life Pulse/u);
    assert.match(microsoft.textContent, /Microsoft Calendar/u);
    assert.match(microsoft.textContent, /Not enabled in this candidate/u);
    const microsoftScope = [...microsoft.querySelectorAll("button")].find((button) => button.textContent === "Review scope");
    assert.ok(microsoftScope);
    await React.act(async () => microsoftScope.click());
    assert.match(microsoft.textContent, /Google Calendar readiness does not describe Microsoft/u);
    assert.match(microsoft.textContent, /distinct Graph adapter/u);
    assert.deepEqual(readinessRequests, [{
      path: "/api/v1/google-calendar/readiness",
      method: "GET",
      cache: "no-store",
      credentials: "same-origin",
      ownerStarted: null,
    }]);
    assert.doesNotMatch(readinessRequests.map((request) => request.path).join(" "), /\/google-calendar\/(account|connect|calendars|events)/u);

    const open = [...google.querySelectorAll("button")].find((button) => button.textContent === "Open Google Calendar in Life Pulse");
    assert.ok(open);
    await React.act(async () => open.click());
    assert.equal(openedTask, "calendar");
    const refresh = [...google.querySelectorAll("button")].find((button) => button.textContent === "Refresh Google status");
    assert.ok(refresh);
    await React.act(async () => refresh.click());
    await React.act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(readinessRequests.length, 2, "refresh repeats only BHG readiness metadata");
  } finally {
    if (root) await React.act(async () => root.unmount());
    browser.happyDOM.abort();
    if (previousFetch) globalThis.fetch = previousFetch;
    else delete globalThis.fetch;
    for (const [key, descriptor] of previousGlobals) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
  }
});

test("Continuity Calendar shortcut opens the focused Life Pulse route and returns to its Connections workspace", () => {
  const continuityHref = "http://127.0.0.1:5174/continuity/?view=workbench";
  const returnTo = navigationModule.connectionsReturnPath("continuity", continuityHref);
  assert.equal(returnTo, "/continuity/?view=workbench&panel=connections");
  assert.equal(navigationModule.connectionsPanelRequested(returnTo), true, "the return route reopens Continuity Connections after refresh");

  const destinationHref = workspaceModule.connectionTaskHref("calendar", returnTo);
  const destination = new URL(destinationHref, continuityHref);
  assert.equal(destination.pathname, "/commitments/");
  assert.equal(destination.searchParams.get("view"), "workbench");
  assert.equal(destination.searchParams.get("panel"), "pulse");
  assert.equal(destination.searchParams.get("focus"), "google-calendar");
  assert.equal(destination.searchParams.get("return_to"), returnTo);
  assert.match(continuityWorkbenchSource, /connectionsPanelRequested\(window\.location\.href\)/u, "the return URL reopens Connections after refresh");
  assert.match(continuityWorkbenchSource, /focusOnMount=\{connectionsOpen\}/u, "returning focus lands on the Connections heading");
});

test("Continuity reads one synthetic local file only after scope acceptance and clears the page preview", async () => {
  const browser = new Window({ url: "http://127.0.0.1:5174/continuity/?view=workbench&panel=connections" });
  const globals = ["window", "document", "navigator", "HTMLElement", "Element", "Node", "Event", "MouseEvent", "MutationObserver", "IS_REACT_ACT_ENVIRONMENT"];
  const previousGlobals = new Map(globals.map((key) => [key, Object.getOwnPropertyDescriptor(globalThis, key)]));
  for (const key of globals) {
    Object.defineProperty(globalThis, key, {
      configurable: true,
      writable: true,
      value: key === "IS_REACT_ACT_ENVIRONMENT" ? true : key === "window" ? browser : key === "document" ? browser.document : key === "navigator" ? browser.navigator : browser[key],
    });
  }

  let root;
  let reads = 0;
  try {
    const { createRoot } = await import("react-dom/client");
    const container = browser.document.createElement("div");
    browser.document.body.append(container);
    await React.act(async () => {
      root = createRoot(container);
      root.render(React.createElement(workspaceModule.ConnectionsWorkspace, { app: "continuity", onClose() {} }));
    });

    const file = {
      name: "synthetic-amendment.md",
      size: 544,
      async arrayBuffer() {
        reads += 1;
        const bytes = new TextEncoder().encode("Synthetic amendment for UI coverage.");
        return bytes.buffer;
      },
    };
    const input = container.querySelector("#bhg-connections-file");
    assert.ok(input);
    Object.defineProperty(input, "files", { configurable: true, value: [file] });
    await React.act(async () => input.dispatchEvent(new browser.Event("change", { bubbles: true })));
    assert.match(container.textContent, /synthetic-amendment\.md/u);
    assert.equal(reads, 0, "selection must not read file bytes");

    await React.act(async () => container.querySelector(".bhg-local-selected button").click());
    assert.match(container.textContent, /Review this exact access/u);
    assert.equal(reads, 0, "scope review must not read file bytes");
    const cancel = [...container.querySelectorAll("button")].find((button) => button.textContent === "Cancel · no read");
    assert.ok(cancel);
    await React.act(async () => cancel.click());
    assert.equal(reads, 0, "cancel must not read file bytes");
    assert.doesNotMatch(container.textContent, /Review this exact access/u);

    Object.defineProperty(input, "files", { configurable: true, value: [file] });
    await React.act(async () => input.dispatchEvent(new browser.Event("change", { bubbles: true })));
    await React.act(async () => container.querySelector(".bhg-local-selected button").click());
    const accept = [...container.querySelectorAll("button")].find((button) => button.textContent === "Read this one file locally");
    assert.ok(accept);
    await React.act(async () => { accept.click(); await Promise.resolve(); });
    assert.equal(reads, 1);
    assert.match(container.textContent, /Synthetic amendment for UI coverage\./u);

    const clear = [...container.querySelectorAll("button")].find((button) => button.textContent === "Clear this page view");
    assert.ok(clear);
    await React.act(async () => clear.click());
    assert.equal(container.querySelector(".bhg-local-result"), null);
    assert.match(container.textContent, /Connections/u);
  } finally {
    if (root) await React.act(async () => root.unmount());
    browser.happyDOM.abort();
    for (const [key, descriptor] of previousGlobals) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
  }
});
