import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { Window } from "happy-dom";
import { createServer } from "vite";

let vite;
let panelModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/../shared/TodayPlanningPartnerPanel.tsx");
});

after(async () => { await vite?.close(); });

test("an unreadable session plan remains untouched until the owner confirms a blank replacement", async () => {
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
  };
  for (const [key, value] of Object.entries(globalValues)) {
    originalDescriptors.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  const savedRecord = "{broken-json";
  let stored = savedRecord;
  let writes = 0;
  Object.defineProperty(dom, "sessionStorage", {
    configurable: true,
    value: {
      getItem(key) { return key === "bhg.today-planning-partner.v4" ? stored : null; },
      setItem(key, value) { writes += 1; if (key === "bhg.today-planning-partner.v4") stored = String(value); },
    },
  });

  let root;
  try {
    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    root = (await import("react-dom/client")).createRoot(container);
    await React.act(async () => { root.render(React.createElement(panelModule.TodayPlanningPartnerPanel, { mode: "today" })); });

    assert.match(container.querySelector(".today-overview").textContent, /could not be read, and it has not been replaced/u);
    assert.equal(writes, 0, "mounting Today does not overwrite the unreadable session record");
    assert.equal(stored, savedRecord);

    const click = async (label) => {
      const button = [...container.querySelectorAll("button")].find((item) => item.textContent.trim() === label);
      assert.ok(button, `missing button: ${label}`);
      await React.act(async () => { button.click(); });
    };
    await click("Replace unreadable saved plan with a blank one");
    assert.equal(writes, 0, "opening replacement review is non-destructive");
    assert.equal(stored, savedRecord);
    await click("Confirm replacement");

    assert.equal(writes, 1, "only the explicit confirmation replaces the unreadable record");
    const replacement = JSON.parse(stored);
    assert.equal(replacement.accepted, null);
    assert.equal(replacement.draft.origin, "owner-entered");
    assert.equal(replacement.draft.householdTask.title, "");
    assert.equal(replacement.draft.goal.savedCents, 0);
    assert.ok(container.textContent.includes("PERSONAL PLAN · DRAFT"), "Today opens the confirmed blank owner plan");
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
