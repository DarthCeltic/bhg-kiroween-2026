import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { createServer } from "vite";
import { Window } from "happy-dom";

let vite;
let panelModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/../shared/GoogleCalendarSourcePanel.tsx");
});

after(async () => { await vite?.close(); });

test("owner can refresh Google Calendar status and revoke a saved connection without background provider reads", async () => {
  const browser = new Window({ url: "http://127.0.0.1:5174/continuity/?view=workbench" });
  const globalNames = ["window", "document", "navigator", "HTMLElement", "Element", "Node", "Event", "MouseEvent", "MutationObserver", "IS_REACT_ACT_ENVIRONMENT", "fetch"];
  const previous = new Map(globalNames.map((key) => [key, Object.getOwnPropertyDescriptor(globalThis, key)]));
  const requests = [];
  const disconnectNotices = [];
  const connectionEvents = [];
  const digest = "a".repeat(64);
  const readiness = {
    state: "ready_for_owner_consent",
    ready_to_connect: true,
    steps: [
      { id: "protected_storage", state: "qualified", detail: "Synthetic protected storage readiness." },
      { id: "desktop_oauth_client", state: "configured", detail: "Synthetic OAuth client readiness." },
      { id: "owner_consent", state: "required", detail: "Synthetic owner consent step." },
    ],
  };
  const connectedAccount = {
    connected: true,
    scope: "calendar.calendarlist.readonly calendar.events.readonly",
    permission: "reconsent_required",
    connected_at: "2026-11-20T12:00:00Z",
    selected_calendar_handle: digest,
    selected_calendar_summary: "Synthetic family calendar",
  };
  const responses = {
    "/api/v1/google-calendar/readiness": () => Response.json(readiness),
    "/api/v1/google-calendar/account": (init) => init?.method === "DELETE"
      ? Response.json({ disconnected: true, provider_revoked: false, revoke_follow_up: "Review BHG in Google Account security connections." })
      : Response.json({ connected: true, account: connectedAccount }),
  };
  const mockFetch = async (input, init = {}) => {
    const path = String(input);
    requests.push({ path, method: init.method ?? "GET", cache: init.cache, ownerStarted: new Headers(init.headers).get("X-BHG-Owner-Started") });
    const responder = responses[path];
    if (!responder) throw new Error(`unexpected synthetic request ${path}`);
    return responder(init);
  };
  for (const [key, descriptor] of previous) {
    const value = key === "IS_REACT_ACT_ENVIRONMENT" ? true
      : key === "window" ? browser
        : key === "document" ? browser.document
          : key === "navigator" ? browser.navigator
            : key === "fetch" ? mockFetch
              : browser[key];
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }
  browser.confirm = () => true;

  let root;
  try {
    const { createRoot } = await import("react-dom/client");
    const container = browser.document.createElement("div");
    browser.document.body.append(container);
    await React.act(async () => {
      root = createRoot(container);
      root.render(React.createElement(panelModule.GoogleCalendarSourcePanel, {
        contextDomains: [{ id: "other", label: "Other" }],
        onEventsChange: (events) => connectionEvents.push(events),
        onProviderDisconnected: () => disconnectNotices.push("confirmed"),
      }));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });

    assert.match(container.textContent, /Renew consent · Synthetic family calendar/u);
    assert.match(container.textContent, /Google has reported that this saved authorization needs fresh owner consent/u);
    const loadCalendars = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Load calendars");
    const refreshEvents = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Refresh events");
    assert.ok(loadCalendars?.disabled, "Google calendar reads stay paused until new consent");
    assert.ok(refreshEvents?.disabled, "Google event reads stay paused until new consent");

    await React.act(async () => {
      [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Refresh connection status").click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.match(container.textContent, /BHG connection status refreshed/u);
    assert.equal(requests.filter((request) => request.path === "/api/v1/google-calendar/account" && request.method === "GET").length, 2);
    assert.ok(requests.every((request) => request.path.startsWith("/api/v1/google-calendar/")), "status refresh makes only the local owner-bound API requests");

    await React.act(async () => {
      [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Disconnect").click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.match(container.textContent, /Not connected in BHG/u);
    assert.match(container.textContent, /Review BHG in Google Account security connections/u);
    assert.ok(container.querySelector("button")?.textContent.includes("Refresh connection status"));
    assert.deepEqual(disconnectNotices, ["confirmed"], "the application receives only the confirmed disconnect result");
    assert.deepEqual(connectionEvents, [[]], "provider event details are cleared from the page after confirmed disconnect");
    assert.ok(requests.some((request) => request.path === "/api/v1/google-calendar/account" && request.method === "DELETE"));
    const ownerBoundRequests = requests.filter((request) => request.path !== "/api/v1/google-calendar/readiness");
    assert.ok(ownerBoundRequests.length > 0 && ownerBoundRequests.every((request) => request.ownerStarted === "true"),
      "every owner-bound account status or disconnect request carries the owner-started marker");
    const readinessRequests = requests.filter((request) => request.path === "/api/v1/google-calendar/readiness");
    assert.equal(readinessRequests.length, 2, "setup readiness loads once on mount and once on explicit refresh");
    assert.ok(readinessRequests.every((request) => request.method === "GET" && request.cache === "no-store" && request.ownerStarted === null),
      "public setup readiness is a no-store read without claiming an owner-started account action");
    assert.ok(requests.every((request) => !/googleapis\.com|accounts\.google\.com/u.test(request.path)), "the rendered lifecycle test performs no provider request");
  } finally {
    if (root) await React.act(async () => root.unmount());
    browser.happyDOM.abort();
    for (const [key, descriptor] of previous) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
  }
});
