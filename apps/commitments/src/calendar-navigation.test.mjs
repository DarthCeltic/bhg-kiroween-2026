import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { createServer } from "vite";
import { Window } from "happy-dom";

let vite;
let navigationModule;
let calendarPanelModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  navigationModule = await vite.ssrLoadModule("/../shared/connection-navigation.ts");
  calendarPanelModule = await vite.ssrLoadModule("/../shared/GoogleCalendarSourcePanel.tsx");
});

after(async () => { await vite?.close(); });

test("Commitments Calendar route carries its Connections return through refresh and remount", () => {
  const currentHref = "http://127.0.0.1:18976/commitments/?view=workbench&panel=connections&case=review";
  const destinationHref = navigationModule.calendarFocusedHref("commitments", currentHref);
  const destination = new URL(destinationHref, currentHref);
  assert.equal(destination.pathname, "/commitments/");
  assert.equal(destination.searchParams.get("panel"), "pulse");
  assert.equal(destination.searchParams.get("focus"), "google-calendar");
  const returnTo = destination.searchParams.get("return_to");
  assert.equal(returnTo, "/commitments/?view=workbench&panel=connections&case=review");
  assert.equal(destination.searchParams.get("case"), "review");
  assert.equal(navigationModule.calendarFocusRequested(destinationHref), true);

  const refreshedDestination = new URL(destinationHref, currentHref);
  assert.equal(refreshedDestination.searchParams.get("panel"), "pulse");
  assert.equal(refreshedDestination.searchParams.get("focus"), "google-calendar");
  assert.equal(refreshedDestination.searchParams.get("return_to"), returnTo, "the return route does not depend on an in-memory React ref");
  assert.equal(navigationModule.connectionsPanelRequested(returnTo), true, "following Return after remount opens the same app Connections panel");
});

test("Calendar route asks the shared Commitments Life Pulse to focus Google Calendar", async () => {
  const browser = new Window({ url: "http://127.0.0.1:18976/commitments/?view=workbench&panel=pulse&focus=google-calendar" });
  const globals = ["window", "document", "navigator", "HTMLElement", "Element", "Node", "Event", "MouseEvent", "MutationObserver", "IS_REACT_ACT_ENVIRONMENT"];
  const previousGlobals = new Map(globals.map((key) => [key, Object.getOwnPropertyDescriptor(globalThis, key)]));
  const previousFetch = globalThis.fetch;
  const requests = [];
  const coverageUpdates = [];
  globalThis.fetch = async (path) => {
    requests.push(String(path));
    return new Response(JSON.stringify({
      state: "blocked",
      ready_to_connect: false,
      first_blocker: "protected_storage_qualification",
      steps: [
        { id: "protected_storage", state: "blocked", detail: "Synthetic qualification fixture." },
        { id: "desktop_oauth_client", state: "not_started", detail: "Synthetic setup fixture." },
        { id: "owner_consent", state: "blocked", detail: "Synthetic consent fixture." },
      ],
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  for (const key of globals) {
    Object.defineProperty(globalThis, key, {
      configurable: true,
      writable: true,
      value: key === "IS_REACT_ACT_ENVIRONMENT" ? true : key === "window" ? browser : key === "document" ? browser.document : key === "navigator" ? browser.navigator : browser[key],
    });
  }

  let root;
  try {
    const { createRoot } = await import("react-dom/client");
    const container = browser.document.createElement("div");
    browser.document.body.append(container);
    await React.act(async () => {
      root = createRoot(container);
      root.render(React.createElement(calendarPanelModule.GoogleCalendarSourcePanel, {
        focusOnMount: true,
        onEventsChange() {},
        onCoverageChange(coverage) { coverageUpdates.push(coverage); },
        contextDomains: [],
      }));
    });
    await React.act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });

    const calendarSection = container.querySelector('section[aria-label="Google Calendar connection"]');
    assert.ok(calendarSection);
    assert.equal(browser.document.activeElement, calendarSection, "focus lands on the named Calendar section");
    assert.deepEqual(requests, ["/api/v1/google-calendar/readiness"], "focus does not start an account, consent, or event request");
    assert.deepEqual(coverageUpdates, [
      { state: "checking" },
      { state: "blocked", blocker: "protected_storage_qualification" },
    ], "the parent receives bounded Calendar availability without account or event data");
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
