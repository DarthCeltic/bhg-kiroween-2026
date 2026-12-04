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
  panelModule = await vite.ssrLoadModule("/../shared/PortableRecoveryPanel.tsx");
});

after(async () => { await vite?.close(); });

function response(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function installBrowser(browser) {
  const names = ["window", "document", "navigator", "HTMLElement", "Element", "Node", "Event", "MouseEvent", "MutationObserver", "IS_REACT_ACT_ENVIRONMENT"];
  const previous = new Map(names.map((name) => [name, Object.getOwnPropertyDescriptor(globalThis, name)]));
  for (const name of names) {
    Object.defineProperty(globalThis, name, {
      configurable: true,
      writable: true,
      value: name === "IS_REACT_ACT_ENVIRONMENT" ? true : name === "window" ? browser : name === "document" ? browser.document : name === "navigator" ? browser.navigator : browser[name],
    });
  }
  return () => {
    for (const [name, descriptor] of previous) {
      if (descriptor) Object.defineProperty(globalThis, name, descriptor);
      else delete globalThis[name];
    }
  };
}

async function settleEffects() {
  await React.act(async () => {
    for (let index = 0; index < 8; index += 1) await Promise.resolve();
  });
}

async function mountPanel(browser) {
  const { createRoot } = await import("react-dom/client");
  const container = browser.document.createElement("div");
  browser.document.body.append(container);
  let root;
  await React.act(async () => {
    root = createRoot(container);
    root.render(React.createElement(panelModule.PortableRecoveryPanel));
  });
  await settleEffects();
  for (let attempt = 0; attempt < 20 && !container.textContent.includes("current session: verified"); attempt += 1) {
    await React.act(async () => { await new Promise((resolve) => setTimeout(resolve, 5)); });
  }
  return { container, root };
}

const ownerStatus = { available: true, enrolled: true, rp_id: "localhost" };
const activeSession = { verified: true, expires_at: "2026-11-21T13:00:00Z" };
const firstRunStatus = { state: "no_vault", owner_session_required: true, activation_allowed: false };
const archive = {
  id: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  created_at: "2026-11-21T12:00:00Z",
  archive_size_bytes: 512,
  archive_sha256: "b".repeat(64),
  snapshot_size_bytes: 256,
  snapshot_sha256: "c".repeat(64),
  engine_version: "4.20.0 community",
  checkpoint_sequence: 2,
  checkpoint_sha256: "d".repeat(64),
  source_vault_sha256: "e".repeat(64),
  freshness_status: "current-at-export",
  owner_action_required: false,
  owner_confirmation_required: false,
};
const preflightResult = {
  archive,
  state: "ephemeral-read-only-preflight",
  database_integrity: "verified-read-only",
  engine_version: "4.20.0 community",
  schema_version: 1,
  store_revision: 3,
  item_count: 0,
  content_classification: "synthetic-fixture",
  deletion_checkpoint_status: "not-independently-verified",
  candidate_persisted: false,
  activation_allowed: false,
  blockers: ["Inspection does not bind the archive to a previous owner or independently verify freshness."],
};

test("packaged no-vault UI exposes owner-authenticated read-only inspection and no restore activation", async () => {
  const browser = new Window({ url: "http://localhost:8787/continuity/?view=workbench" });
  const restoreGlobals = installBrowser(browser);
  const previousFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  const calls = [];
  globalThis.fetch = async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (path === "/api/v1/storage/first-run/status") return response(firstRunStatus);
    if (path === "/api/v1/owner-verification/status") return response(ownerStatus);
    if (path === "/api/v1/owner-session/status") return response(activeSession);
    if (path === "/api/v1/storage/first-run/portable-preflight") return response(preflightResult);
    throw new Error(`unexpected synthetic first-run request: ${path}`);
  };
  let root;
  try {
    const mounted = await mountPanel(browser);
    root = mounted.root;
    const { container } = mounted;
    assert.match(container.textContent, /No personal vault is initialized/u);
    assert.doesNotMatch(container.textContent, /Create an encrypted archive/u);
    assert.match(container.textContent, /bind this archive to a previous owner/u);

    const fileInput = container.querySelector('input[type="file"]');
    const keyInput = container.querySelector('input[type="password"]');
    const inspectConsent = [...container.querySelectorAll('input[type="checkbox"]')][0];
    assert.ok(fileInput && keyInput && inspectConsent);
    const file = new Blob(["synthetic test archive bytes"], { type: "application/vnd.bhg.portable-recovery" });
    Object.defineProperty(file, "name", { configurable: true, value: "synthetic-test.bhgpr" });
    Object.defineProperty(fileInput, "files", { configurable: true, value: [file] });
    await React.act(async () => fileInput.dispatchEvent(new browser.Event("change", { bubbles: true })));
    keyInput.value = "a".repeat(64);
    await React.act(async () => keyInput.dispatchEvent(new browser.Event("input", { bubbles: true })));
    await React.act(async () => inspectConsent.click());
    const inspect = [...container.querySelectorAll("button")].find((button) => button.textContent === "Inspect archive without importing it");
    assert.ok(inspect && !inspect.disabled, container.textContent);
    await React.act(async () => { inspect.click(); await Promise.resolve(); });

    assert.match(container.textContent, /Authenticated archive · ephemeral read-only inspection/u);
    assert.match(container.textContent, /not-independently-verified/u);
    assert.match(container.textContent, /Restore candidate persisted\s*No/u);
    assert.match(container.textContent, /Activation\s*Unavailable/u);
    assert.doesNotMatch(container.textContent, /synthetic test archive bytes/u);
    assert.equal(calls.filter((call) => call.path === "/api/v1/storage/first-run/portable-preflight").length, 1);
    assert.equal(calls.some((call) => call.path.includes("activate") || call.path.includes("restore")), false);
    const request = calls.find((call) => call.path === "/api/v1/storage/first-run/portable-preflight");
    assert.equal(request.init.headers["X-BHG-Owner-Started"], "true");
    assert.equal(request.init.headers["X-BHG-Recovery-Key"], "a".repeat(64));
    assert.equal(request.init.cache, "no-store");

    const oversized = new Blob([new Uint8Array((32 * 1024 * 1024) + 1)], { type: "application/vnd.bhg.portable-recovery" });
    Object.defineProperty(fileInput, "files", { configurable: true, value: [oversized] });
    await React.act(async () => fileInput.dispatchEvent(new browser.Event("change", { bubbles: true })));
    assert.match(container.textContent, /archives up to 32 MiB\. No upload was sent/u);
    assert.equal(inspect.disabled, true);
    assert.equal(calls.filter((call) => call.path === "/api/v1/storage/first-run/portable-preflight").length, 1);
  } finally {
    if (root) await React.act(async () => root.unmount());
    browser.happyDOM.abort();
    if (previousFetch) Object.defineProperty(globalThis, "fetch", previousFetch);
    else delete globalThis.fetch;
    restoreGlobals();
  }
});

test("packaged no-vault UI requires an explicit choice before initializing a separate empty vault", async () => {
  const browser = new Window({ url: "http://localhost:8787/continuity/?view=workbench" });
  const restoreGlobals = installBrowser(browser);
  const previousFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  const calls = [];
  globalThis.fetch = async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (path === "/api/v1/storage/first-run/status") return response(firstRunStatus);
    if (path === "/api/v1/owner-verification/status") return response(ownerStatus);
    if (path === "/api/v1/owner-session/status") return response(activeSession);
    if (path === "/api/v1/storage/first-run/initialize-empty") {
      return response({ state: "initialized", owner_session_required: true, activation_allowed: false }, 201);
    }
    throw new Error(`unexpected synthetic first-run request: ${path}`);
  };
  let root;
  try {
    const mounted = await mountPanel(browser);
    root = mounted.root;
    const { container } = mounted;
    const confirmation = [...container.querySelectorAll('input[type="checkbox"]')].find((input) =>
      input.parentElement?.textContent?.includes("creates a separate empty vault"));
    const initialize = [...container.querySelectorAll("button")].find((button) => button.textContent === "Initialize new empty vault");
    assert.ok(confirmation && initialize);
    assert.equal(initialize.disabled, true);
    await React.act(async () => confirmation.click());
    assert.equal(initialize.disabled, false);
    await React.act(async () => { initialize.click(); await Promise.resolve(); });

    const request = calls.find((call) => call.path === "/api/v1/storage/first-run/initialize-empty");
    assert.ok(request);
    assert.equal(request.init.headers["X-BHG-Owner-Started"], "true");
    assert.deepEqual(JSON.parse(request.init.body), { confirmation: "INITIALIZE NEW EMPTY VAULT" });
    assert.match(container.textContent, /Create an encrypted archive/u, "the normal storage workspace appears only after the server confirms initialization");
  } finally {
    if (root) await React.act(async () => root.unmount());
    browser.happyDOM.abort();
    if (previousFetch) Object.defineProperty(globalThis, "fetch", previousFetch);
    else delete globalThis.fetch;
    restoreGlobals();
  }
});
