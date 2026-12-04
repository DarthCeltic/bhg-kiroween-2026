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
  panelModule = await vite.ssrLoadModule("/src/components/PlaidSandboxOwnerFlowPanel.tsx");
});

after(async () => { await vite?.close(); });

test("Plaid Sandbox owner panel reads protected connections only after an owner action", async () => {
  const dom = new Window({ url: "http://localhost/" });
  const globalValues = {
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    MutationObserver: dom.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
  };
  const originals = new Map();
  for (const [key, value] of Object.entries(globalValues)) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  let root;
  const calls = [];
  const fetcher = async (input, init) => {
    const path = String(input);
    calls.push({ path, init });
    if (path === "/api/v1/finance/plaid/items") {
      return new Response(JSON.stringify({ items: [{
        item_id: "AbC123Qw9", token_generation: 1, sync_revision: 0, page_count: 0,
      }] }), { status: 200, headers: { "Content-Type": "application/json" } });
    }
    if (path === "/api/v1/finance/plaid/items/AbC123Qw9/transactions") {
      return new Response(JSON.stringify({ item_id: "AbC123Qw9", sync_revision: 0, transactions: [] }), {
        status: 200, headers: { "Content-Type": "application/json" },
      });
    }
    throw new Error(`unexpected synthetic request: ${path}`);
  };

  try {
    const { createRoot } = await import("react-dom/client");
    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    root = createRoot(container);
    await React.act(async () => {
      root.render(React.createElement(panelModule.PlaidSandboxOwnerFlowPanel, { fetcher }));
    });
    assert.equal(calls.length, 0, "mounting the page must not read a protected financial account");
    assert.match(container.textContent, /TEST DATA ONLY/u);
    assert.match(container.textContent, /does not connect a real bank or Chime account/u);

    const button = [...container.querySelectorAll("button")].find((item) => item.textContent.includes("Load saved test connections"));
    assert.ok(button, "owner can explicitly load saved test connections");
    await React.act(async () => { button.click(); });

    assert.equal(calls.length, 2, "the explicit read lists Items then loads the selected Item's sanitized transactions");
    assert.equal(calls[0].path, "/api/v1/finance/plaid/items");
    assert.equal(calls[1].path, "/api/v1/finance/plaid/items/AbC123Qw9/transactions");
    for (const call of calls) {
      assert.equal(call.init.credentials, "same-origin");
      assert.equal(call.init.cache, "no-store");
    }
    assert.match(container.textContent, /Saved connection/u);
    assert.match(container.textContent, /Saved Plaid Sandbox connections were loaded/u);
  } finally {
    if (root) await React.act(async () => { root.unmount(); });
    for (const [key, descriptor] of originals) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    dom.close();
  }
});

test("Plaid Sandbox credential setup is explicit, no-store, and sends only encoded fields to the fixed slot", async () => {
  const dom = new Window({ url: "http://localhost/" });
  const globalValues = {
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    MutationObserver: dom.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
  };
  const originals = new Map();
  for (const [key, value] of Object.entries(globalValues)) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  let root;
  const calls = [];
  const fetcher = async (input, init) => {
    const path = String(input);
    calls.push({ path, init });
    if (path === "/api/v1/finance/plaid/sandbox-credentials/status") {
      return new Response(JSON.stringify({ configured: false, slot: "fixed Plaid Sandbox app" }), {
        status: 200, headers: { "Content-Type": "application/json", "Cache-Control": "no-store" },
      });
    }
    if (path === "/api/v1/finance/plaid/sandbox-credentials/save/options") {
      return new Response(JSON.stringify({
        ceremony_id: "synthetic-ceremony",
        action: { action_id: "synthetic-action", operation: "plaid.sandbox.credential_slot.save", policy_id: "plaid-sandbox-credential-slot-v1", policy_version: 1 },
        options: { publicKey: { challenge: "AQID" } },
        expires_at: new Date(Date.now() + 60_000).toISOString(),
      }), { status: 201, headers: { "Content-Type": "application/json", "Cache-Control": "no-store" } });
    }
    throw new Error(`unexpected synthetic request: ${path}`);
  };

  try {
    const { createRoot } = await import("react-dom/client");
    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    root = createRoot(container);
    await React.act(async () => {
      root.render(React.createElement(panelModule.PlaidSandboxOwnerFlowPanel, { fetcher }));
    });
    assert.equal(calls.length, 0, "mounting the form must not read credential status");

    const statusButton = [...container.querySelectorAll("button")].find((button) => button.textContent.includes("Check saved Sandbox credential status"));
    assert.ok(statusButton);
    await React.act(async () => { statusButton.click(); });
    assert.equal(calls[0].path, "/api/v1/finance/plaid/sandbox-credentials/status");
    assert.equal(calls[0].init.credentials, "same-origin");
    assert.equal(calls[0].init.cache, "no-store");

    const credentialInputs = [...container.querySelectorAll('input[type="password"]')];
    assert.equal(credentialInputs.length, 2);
    await React.act(async () => {
      const setNativeValue = Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value").set;
      setNativeValue.call(credentialInputs[0], "synthetic-client-01");
      credentialInputs[0].dispatchEvent(new dom.Event("input", { bubbles: true }));
      setNativeValue.call(credentialInputs[1], "synthetic-sandbox-secret");
      credentialInputs[1].dispatchEvent(new dom.Event("input", { bubbles: true }));
    });
    const confirm = container.querySelector('input[type="checkbox"]');
    await React.act(async () => { confirm.click(); });
    const prepareButton = [...container.querySelectorAll("button")].find((button) => button.textContent.includes("Prepare protected save"));
    assert.ok(prepareButton);
    assert.equal(prepareButton.disabled, false, "owner confirmation and both credential fields enable the exact save preparation action");
    await React.act(async () => { prepareButton.click(); });

    const saveCall = calls.find((call) => call.path.endsWith("/save/options"));
    assert.ok(saveCall, `expected explicit save/options request; calls were ${calls.map((call) => call.path).join(", ")}`);
    assert.equal(saveCall.init.credentials, "same-origin");
    assert.equal(saveCall.init.cache, "no-store");
    const body = JSON.parse(saveCall.init.body);
    assert.equal(body.client_id_base64, "c3ludGhldGljLWNsaWVudC0wMQ==");
    assert.equal(body.secret_base64, "c3ludGhldGljLXNhbmRib3gtc2VjcmV0");
    assert.equal(body.confirm_exact_sandbox_slot_save, true);
    assert.equal(JSON.stringify(body).includes("synthetic-sandbox-secret"), false);
    assert.match(container.textContent, /Verify and save with Windows Security/u);
    assert.equal(calls.some((call) => call.path.includes("link-token")), false, "credential setup makes no Plaid provider request");
  } finally {
    if (root) await React.act(async () => { root.unmount(); });
    for (const [key, descriptor] of originals) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    dom.close();
  }
});
