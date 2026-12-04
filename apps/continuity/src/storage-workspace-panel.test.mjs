import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

const appRoot = fileURLToPath(new URL("../", import.meta.url));
const appViteConfig = fileURLToPath(new URL("../vite.config.ts", import.meta.url));
const backup = {
  id: "00112233445566778899aabbccddeeff",
  created_at: "2026-11-19T15:00:00.000Z",
  size_bytes: 1536,
  sha256: "a".repeat(64),
  engine_version: "synthetic-sqlcipher-4",
  availability: "verified",
};
backup.receipt = {
  version: 1, receipt_id: "f".repeat(64), backup_id: backup.id, created_at: backup.created_at,
  size_bytes: backup.size_bytes, sha256: backup.sha256, engine_version: backup.engine_version,
  status: "verified", recorded_at: "2026-11-19T15:00:01.000Z", retention_policy_id: "managed-local-7-4-3-v1",
  retention_max_entries: 64, retention_max_backup_bytes: 128 << 20, retention_max_total_bytes: 512 << 20,
  retention_entry_count: 1, retention_payload_bytes: backup.size_bytes,
};
const retention = {
  policy_id: "managed-local-7-4-3-v1", automatic_deletion: true, max_entries: 64,
  max_backup_bytes: 128 << 20, max_total_bytes: 512 << 20, entry_count: 1,
  payload_bytes: backup.size_bytes, remaining_bytes: (512 << 20) - backup.size_bytes, can_create: true,
};
const inventory = (backups = [backup], overrides = {}) => {
  const { retention: retentionOverrides, pending_stages: stageOverrides, ...inventoryOverrides } = overrides;
  const payloadBytes = backups.reduce((total, item) => total + (item.availability === "verified" ? item.size_bytes : 0), 0);
  const inventoryComplete = inventoryOverrides.inventory_complete ?? true;
  const pendingStages = stageOverrides ?? [];
  const entryCount = new Set([...backups.map((item) => item.id), ...pendingStages.map((stage) => stage.backup_id)]).size;
  return {
    synthetic_only: true, activation_allowed: false, inventory_complete: inventoryComplete, unavailable_count: 0,
    backups, pending_stages: pendingStages, retention: {
      ...retention, entry_count: entryCount, payload_bytes: payloadBytes,
      remaining_bytes: Math.max(0, retention.max_total_bytes - payloadBytes),
      can_create: inventoryComplete && entryCount < retention.max_entries && payloadBytes < retention.max_total_bytes,
      ...retentionOverrides,
    }, ...inventoryOverrides,
  };
};

let vite;
let StorageWorkspacePanel;
let LegacyPortableZipPreviewPanel;
let FullForgetReviewPanel;

before(async () => {
  vite = await createServer({
    root: appRoot,
    configFile: appViteConfig,
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  ({ StorageWorkspacePanel } = await vite.ssrLoadModule("/src/../../shared/StorageWorkspacePanel.tsx"));
  ({ FullForgetReviewPanel } = await vite.ssrLoadModule("/src/../../shared/FullForgetReviewPanel.tsx"));
  ({ LegacyPortableZipPreviewPanel } = await vite.ssrLoadModule("/src/../../shared/LegacyPortableZipPreviewPanel.tsx"));
});

after(async () => {
  await vite?.close();
});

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

function findButton(tree, text) {
  return findElement(tree, (item) => item.type === "button" && textContent(item).includes(text));
}

function findCheckbox(tree, labelText) {
  const label = findElement(tree, (item) => item.type === "label" && textContent(item).includes(labelText));
  return label && findElement(label.props.children, (item) => item.type === "input" && item.props.type === "checkbox");
}

function mount(component = StorageWorkspacePanel, props = {}) {
  const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
  const hooks = [];
  let cursor = 0;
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
  };
  return {
    render() {
      cursor = 0;
      const previous = internals.H;
      internals.H = dispatcher;
      try {
        const tree = component(props);
        return { tree, html: renderToStaticMarkup(tree) };
      } finally {
        internals.H = previous;
      }
    },
  };
}

test("full-forget item picker fails closed when the owner authority is unavailable", async () => {
  const originalFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return json({
      available: false,
      storage_qualified: false,
      owner_approval_qualified: false,
      synthetic_only: false,
      blockers: ["protected full-forget coordinator is not configured", "exact production owner-approval authority is not qualified"],
    });
  };
  try {
    const candidate = { id: "11223344556677889900aabbccddeeff", title: "Synthetic tax note", version: 2, body: "private item body" };
    const view = mount(FullForgetReviewPanel, { candidates: [candidate] });
    let result = view.render();
    assert.match(result.html, /Full removal from managed storage/);
    assert.match(result.html, /Synthetic tax note · version 2/);
    assert.doesNotMatch(result.html, /private item body/);
    assert.equal(calls.length, 0, "qualification reads are user initiated");

    findButton(result.tree, "Check full-removal availability").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /Full removal is unavailable/);
    assert.match(result.html, /owner-approval authority is not qualified/);
    assert.equal(findButton(result.tree, "Review selected full-removal scope"), null);
    assert.equal(calls.length, 1);
    assert.equal(calls[0].path, "/api/v1/storage/full-forget/status");
    assert.equal(calls[0].init.cache, "no-store");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("full-forget configured synthetic review binds the selected item metadata only", async () => {
  const originalFetch = globalThis.fetch;
  const calls = [];
  const review = {
    operation_id: "0123456789abcdef0123456789abcdef",
    store_id: "synthetic-store-001",
    store_revision: 9,
    item_id: "11223344556677889900aabbccddeeff",
    item_version: 2,
    item_sha256: "a".repeat(64),
    inventory_sha256: "b".repeat(64),
    backup_count: 3,
    retained_generation_count: 2,
    retained_generation_target_count: 1,
    action_sha256: "c".repeat(64),
    scope: "one-active-continuity-item-and-all-bhg-managed-backup-and-retained-generation-copies",
  };
  globalThis.fetch = async (input, init = {}) => {
    const path = String(input);
    calls.push({ path, init });
    if (path.endsWith("/status")) return json({
      available: true, storage_qualified: true, owner_approval_qualified: true, synthetic_only: true, blockers: [],
    });
    if (path.endsWith("/review")) return json({ review }, 201);
    throw new Error(`Unexpected full-forget request: ${init.method ?? "GET"} ${path}`);
  };
  try {
    const candidate = { id: review.item_id, title: "Synthetic tax note", version: 2, body: "private item body" };
    const view = mount(FullForgetReviewPanel, { candidates: [candidate] });
    let result = view.render();
    findButton(result.tree, "Check full-removal availability").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /Synthetic coordinator review is available/);
    findButton(result.tree, "Review selected full-removal scope").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /Exact scope for Synthetic tax note/);
    assert.match(result.html, new RegExp(review.item_id));
    assert.match(result.html, /Managed backups/);
    assert.match(result.html, />3</);
    assert.match(result.html, /2 total · 1 contain this item/);
    assert.match(result.html, /does not erase external copies/);
    assert.doesNotMatch(result.html, /private item body/);
    assert.equal(findCheckbox(result.tree, "I approve removing this exact item").props.checked, false);
    assert.equal(findButton(result.tree, "Verify and remove this exact item"), null);
    assert.equal(findButton(result.tree, "Prepare fresh owner verification").props.disabled, true);
    assert.equal(calls[1].path, "/api/v1/storage/full-forget/review");
    assert.deepEqual(JSON.parse(calls[1].init.body), {
      item_id: candidate.id, expected_version: candidate.version, confirm_exact_scope: true,
    });
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("an exact missing operation never falls back to a newer journal entry", async () => {
  const originalFetch = globalThis.fetch;
  const originalWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
  const calls = [];
  const operationID = "0123456789abcdef0123456789abcdef";
  const newerReview = {
    operation_id: "abcdef0123456789abcdef0123456789",
    store_id: "synthetic-store-newer",
    store_revision: 19,
    item_id: "99887766554433221100ffeeddccbbaa",
    item_version: 7,
    item_sha256: "a".repeat(64),
    inventory_sha256: "b".repeat(64),
    backup_count: 1,
    retained_generation_count: 0,
    retained_generation_target_count: 0,
    action_sha256: "c".repeat(64),
    scope: "one-active-continuity-item-and-all-bhg-managed-backup-and-retained-generation-copies",
  };
  const session = new Map([["bhg.full-forget.operation-id.v1", operationID]]);
  Object.defineProperty(globalThis, "window", {
    configurable: true,
    value: {
      sessionStorage: {
        getItem(key) { return session.get(key) ?? null; },
        setItem(key, value) { session.set(key, value); },
        removeItem(key) { session.delete(key); },
      },
    },
  });
  globalThis.fetch = async (input, init = {}) => {
    const path = String(input);
    calls.push({ path, init });
    if (path === `/api/v1/storage/full-forget/operation?operation_id=${operationID}`) return json({ error: "not retained" }, 404);
    if (path === "/api/v1/storage/full-forget/operation") return json({ state: "active-removed", review: newerReview });
    throw new Error(`Unexpected exact full-forget request: ${init.method ?? "GET"} ${path}`);
  };
  try {
    const view = mount(FullForgetReviewPanel, {
      candidates: [{ id: newerReview.item_id, title: "Synthetic newer item", version: newerReview.item_version }],
    });
    let result = view.render();
    findButton(result.tree, "Check saved operation status").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, new RegExp(operationID));
    assert.match(result.html, /did not substitute a newer operation/);
    assert.match(result.html, /original result remains unknown/u);
    assert.doesNotMatch(result.html, /Saved full-removal operation needs reconciliation/);
    assert.doesNotMatch(result.html, new RegExp(newerReview.operation_id));
    assert.deepEqual(calls.map((call) => call.path), [`/api/v1/storage/full-forget/operation?operation_id=${operationID}`]);
    assert.equal(session.get("bhg.full-forget.operation-id.v1"), operationID, "the exact lookup ID remains available for a later read");
    assert.equal(findButton(result.tree, "Check full-removal availability").props.disabled, true,
      "the panel does not unlock a new destructive review after the exact result is missing");
  } finally {
    globalThis.fetch = originalFetch;
    if (originalWindow) Object.defineProperty(globalThis, "window", originalWindow);
    else delete globalThis.window;
  }
});

test("full-forget synthetic owner flow confirms exact scope, verifies once, and returns a bounded receipt", async () => {
  const originalFetch = globalThis.fetch;
  const originalWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
  const originalNavigator = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  const originalPublicKeyCredential = Object.getOwnPropertyDescriptor(globalThis, "PublicKeyCredential");
  const originalAssertionResponse = Object.getOwnPropertyDescriptor(globalThis, "AuthenticatorAssertionResponse");
  const calls = [];
  const ownerTab = new Map();
  let ownerAssertionReads = 0;
  let refreshed = 0;
  const review = {
    operation_id: "0123456789abcdef0123456789abcdef",
    store_id: "synthetic-store-001",
    store_revision: 9,
    item_id: "11223344556677889900aabbccddeeff",
    item_version: 2,
    item_sha256: "a".repeat(64),
    inventory_sha256: "b".repeat(64),
    backup_count: 3,
    retained_generation_count: 2,
    retained_generation_target_count: 1,
    action_sha256: "c".repeat(64),
    scope: "one-active-continuity-item-and-all-bhg-managed-backup-and-retained-generation-copies",
  };
  const payload = { ...review };
  const evidence = {
    inventory_sha256: review.inventory_sha256,
    backup_count: review.backup_count,
    retained_generation_count: review.retained_generation_count,
    scope: review.scope,
  };
  const action = {
    action_id: "bhg.storage.full-forget.v1",
    operation: "storage.full_forget_exact_scope",
    account_identity: `bhg-protected-vault:${review.store_id}`,
    payload_sha256: review.action_sha256,
    evidence_sha256: review.inventory_sha256,
    policy_id: "bhg.storage.full-forget.exact-scope.v1",
    policy_version: 1,
  };
  const ownerOptions = {
    ceremony_id: "ffeeddccbbaa99887766554433221100",
    action,
    action_sha256: "e".repeat(64),
    options: { publicKey: { challenge: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", userVerification: "required" } },
    payload,
    evidence,
    expires_at: new Date(Date.now() + 120_000).toISOString(),
  };
  class SyntheticAssertionResponse {
    clientDataJSON = Uint8Array.from([1, 2, 3]).buffer;
    authenticatorData = Uint8Array.from([4, 5, 6]).buffer;
    signature = Uint8Array.from([7, 8, 9]).buffer;
    userHandle = null;
  }
  class SyntheticPublicKeyCredential {
    id = "synthetic-owner-credential";
    rawId = Uint8Array.from([10, 11, 12]).buffer;
    type = "public-key";
    authenticatorAttachment = "platform";
    response = new SyntheticAssertionResponse();
    getClientExtensionResults() { return {}; }
  }
  const receipt = {
    version: 3,
    operation_id: review.operation_id,
    scope: review.scope,
    store_id: review.store_id,
    store_revision_before: review.store_revision,
    store_revision_after: 10,
    item_id: review.item_id,
    item_sha256: review.item_sha256,
    inventory_sha256_before: review.inventory_sha256,
    inventory_sha256_after: "d".repeat(64),
    backup_copies_reviewed: 3,
    backup_copies_rewritten: 2,
    retained_generations_reviewed: 2,
    retained_generations_rewritten: 1,
    active_item_absent: true,
    target_absent_from_every_backup: true,
    target_absent_from_every_retained_generation: true,
    inventory_complete: true,
    external_copies_affected: false,
    secure_erasure: false,
    rollback_protection: false,
    independent_freshness_qualified: false,
    completed_at: "2026-11-20T20:00:00.000Z",
    receipt_sha256: "f".repeat(64),
  };
  globalThis.fetch = async (input, init = {}) => {
    const path = String(input);
    calls.push({ path, init });
    if (path.endsWith("/status")) return json({ available: true, storage_qualified: true, owner_approval_qualified: true, synthetic_only: true, blockers: [] });
    if (path.endsWith("/review")) return json({ review }, 201);
    if (path.endsWith("/options")) return json(ownerOptions, 201);
    if (path.endsWith("/complete")) return json({ receipt });
    throw new Error(`Unexpected full-forget request: ${init.method ?? "GET"} ${path}`);
  };
  Object.defineProperty(globalThis, "window", {
    configurable: true,
    value: { location: { origin: "http://localhost:8898", search: "" }, atob: globalThis.atob, btoa: globalThis.btoa,
      sessionStorage: {
        getItem(key) { return ownerTab.get(key) ?? null; },
        setItem(key, value) { ownerTab.set(key, value); },
        removeItem(key) { ownerTab.delete(key); },
      } },
  });
  Object.defineProperty(globalThis, "PublicKeyCredential", { configurable: true, value: SyntheticPublicKeyCredential });
  Object.defineProperty(globalThis, "AuthenticatorAssertionResponse", { configurable: true, value: SyntheticAssertionResponse });
  Object.defineProperty(globalThis, "navigator", {
    configurable: true,
    value: { credentials: { get: () => { ownerAssertionReads++; return Promise.resolve(new SyntheticPublicKeyCredential()); } } },
  });
  try {
    const candidate = { id: review.item_id, title: "Synthetic tax note", version: 2, body: "private item body" };
    const view = mount(FullForgetReviewPanel, { candidates: [candidate], onCompleted: () => { refreshed++; } });
    let result = view.render();
    findButton(result.tree, "Check full-removal availability").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    findButton(result.tree, "Review selected full-removal scope").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    findCheckbox(result.tree, "I approve removing this exact item").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findButton(result.tree, "Prepare fresh owner verification").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /Owner verification is bound to this reviewed scope/);
    assert.match(result.html, new RegExp(ownerOptions.action_sha256));
    assert.equal(ownerAssertionReads, 0, "preparing a challenge does not invoke the authenticator");
    assert.equal(calls.filter((call) => call.path.endsWith("/complete")).length, 0, "no removal request precedes explicit owner confirmation");

    findButton(result.tree, "Verify and remove this exact item").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.equal(ownerAssertionReads, 1, "one explicit click starts one owner assertion");
    assert.match(result.html, /Full removal verified for this exact scope/);
    assert.match(result.html, new RegExp(receipt.receipt_sha256));
    assert.match(result.html, /does not erase external copies/);
    assert.doesNotMatch(result.html, /private item body/);
    assert.equal(refreshed, 1, "the current Continuity list is refreshed after a verified receipt");
    const completeCall = calls.find((call) => call.path.endsWith("/complete"));
    const completeBody = JSON.parse(completeCall.init.body);
    assert.equal(completeBody.operation_id, review.operation_id);
    assert.equal(completeBody.ceremony_id, ownerOptions.ceremony_id);
    assert.equal(completeBody.confirm_exact_scope, true);
    assert.equal(completeBody.assertion.id, "synthetic-owner-credential");
    assert.equal(completeBody.assertion.type, "public-key");
    assert.equal(typeof completeBody.assertion.response.signature, "string");
  } finally {
    globalThis.fetch = originalFetch;
    if (originalWindow) Object.defineProperty(globalThis, "window", originalWindow);
    else delete globalThis.window;
    if (originalNavigator) Object.defineProperty(globalThis, "navigator", originalNavigator);
    else delete globalThis.navigator;
    if (originalPublicKeyCredential) Object.defineProperty(globalThis, "PublicKeyCredential", originalPublicKeyCredential);
    else delete globalThis.PublicKeyCredential;
    if (originalAssertionResponse) Object.defineProperty(globalThis, "AuthenticatorAssertionResponse", originalAssertionResponse);
    else delete globalThis.AuthenticatorAssertionResponse;
  }
});

test("full-forget recovers one saved operation and requires a fresh owner challenge before resuming", async () => {
  const originalFetch = globalThis.fetch;
  const originalWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
  const originalNavigator = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  const originalPublicKeyCredential = Object.getOwnPropertyDescriptor(globalThis, "PublicKeyCredential");
  const originalAssertionResponse = Object.getOwnPropertyDescriptor(globalThis, "AuthenticatorAssertionResponse");
  const calls = [];
  const ownerTab = new Map();
  let ownerAssertionReads = 0;
  let refreshed = 0;
  const review = {
    operation_id: "abcdef0123456789abcdef0123456789",
    store_id: "synthetic-store-002",
    store_revision: 14,
    item_id: "99887766554433221100ffeeddccbbaa",
    item_version: 4,
    item_sha256: "1".repeat(64),
    inventory_sha256: "2".repeat(64),
    backup_count: 2,
    retained_generation_count: 3,
    retained_generation_target_count: 2,
    action_sha256: "3".repeat(64),
    scope: "one-active-continuity-item-and-all-bhg-managed-backup-and-retained-generation-copies",
  };
  const action = {
    action_id: "bhg.storage.full-forget.v1",
    operation: "storage.full_forget_exact_scope",
    account_identity: `bhg-protected-vault:${review.store_id}`,
    payload_sha256: review.action_sha256,
    evidence_sha256: review.inventory_sha256,
    policy_id: "bhg.storage.full-forget.exact-scope.v1",
    policy_version: 1,
  };
  const ownerOptions = {
    ceremony_id: "00112233445566778899aabbccddeeff",
    action,
    action_sha256: "4".repeat(64),
    options: { publicKey: { challenge: "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB", userVerification: "required" } },
    payload: { ...review },
    evidence: { inventory_sha256: review.inventory_sha256, backup_count: review.backup_count,
      retained_generation_count: review.retained_generation_count, scope: review.scope },
    expires_at: new Date(Date.now() + 120_000).toISOString(),
  };
  const receipt = {
    version: 3, operation_id: review.operation_id, scope: review.scope, store_id: review.store_id,
    store_revision_before: review.store_revision, store_revision_after: 15, item_id: review.item_id,
    item_sha256: review.item_sha256, inventory_sha256_before: review.inventory_sha256,
    inventory_sha256_after: "5".repeat(64), backup_copies_reviewed: 2, backup_copies_rewritten: 1,
    retained_generations_reviewed: 3, retained_generations_rewritten: 2, active_item_absent: true,
    target_absent_from_every_backup: true, target_absent_from_every_retained_generation: true,
    inventory_complete: true, external_copies_affected: false, secure_erasure: false,
    rollback_protection: false, independent_freshness_qualified: false,
    completed_at: "2026-11-20T21:00:00.000Z", receipt_sha256: "6".repeat(64),
  };
  class SyntheticAssertionResponse {
    clientDataJSON = Uint8Array.from([1, 2, 3]).buffer;
    authenticatorData = Uint8Array.from([4, 5, 6]).buffer;
    signature = Uint8Array.from([7, 8, 9]).buffer;
    userHandle = null;
  }
  class SyntheticPublicKeyCredential {
    id = "synthetic-recovery-owner-credential";
    rawId = Uint8Array.from([10, 11, 12]).buffer;
    type = "public-key";
    authenticatorAttachment = "platform";
    response = new SyntheticAssertionResponse();
    getClientExtensionResults() { return {}; }
  }
  globalThis.fetch = async (input, init = {}) => {
    const path = String(input);
    calls.push({ path, init });
    if (path.endsWith("/operation")) return json({ state: "active-removed", review });
    if (path.endsWith("/reconcile/options")) return json(ownerOptions, 201);
    if (path.endsWith("/reconcile/complete")) return json({ receipt });
    throw new Error(`Unexpected recovery request: ${init.method ?? "GET"} ${path}`);
  };
  Object.defineProperty(globalThis, "window", {
    configurable: true,
    value: { location: { origin: "http://localhost:8898", search: "" }, atob: globalThis.atob, btoa: globalThis.btoa,
      sessionStorage: {
        getItem(key) { return ownerTab.get(key) ?? null; },
        setItem(key, value) { ownerTab.set(key, value); },
        removeItem(key) { ownerTab.delete(key); },
      } },
  });
  Object.defineProperty(globalThis, "PublicKeyCredential", { configurable: true, value: SyntheticPublicKeyCredential });
  Object.defineProperty(globalThis, "AuthenticatorAssertionResponse", { configurable: true, value: SyntheticAssertionResponse });
  Object.defineProperty(globalThis, "navigator", {
    configurable: true,
    value: { credentials: { get: () => { ownerAssertionReads++; return Promise.resolve(new SyntheticPublicKeyCredential()); } } },
  });
  try {
    const view = mount(FullForgetReviewPanel, {
      candidates: [{ id: review.item_id, title: "Synthetic tax note", version: review.item_version }],
      onCompleted: () => { refreshed++; },
    });
    let result = view.render();
    findButton(result.tree, "Check saved operation status").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /Saved full-removal operation needs reconciliation/);
    assert.match(result.html, /active-removed/);
    assert.match(result.html, new RegExp(review.inventory_sha256));
    assert.equal(findButton(result.tree, "Check full-removal availability").props.disabled, true, "a pending saved operation blocks a new removal review");
    findCheckbox(result.tree, "I approve resuming this exact saved operation after fresh owner verification").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findButton(result.tree, "Prepare fresh owner verification to resume").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /Fresh owner verification is bound to this saved scope/);
    assert.equal(ownerAssertionReads, 0, "preparing reconciliation does not invoke the authenticator");
    findButton(result.tree, "Verify and resume this exact operation").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.equal(ownerAssertionReads, 1);
    assert.match(result.html, /Full removal verified for this exact scope/);
    assert.match(result.html, new RegExp(receipt.receipt_sha256));
    assert.equal(refreshed, 1);
    const reconcileOptions = calls.find((call) => call.path.endsWith("/reconcile/options"));
    assert.deepEqual(JSON.parse(reconcileOptions.init.body), { operation_id: review.operation_id, confirm_exact_scope: true });
    const reconcileComplete = calls.find((call) => call.path.endsWith("/reconcile/complete"));
    const completeBody = JSON.parse(reconcileComplete.init.body);
    assert.equal(completeBody.operation_id, review.operation_id);
    assert.equal(completeBody.ceremony_id, ownerOptions.ceremony_id);
    assert.equal(completeBody.confirm_exact_scope, true);
    assert.equal(calls.some((call) => call.path === "/api/v1/storage/full-forget/complete"), false, "reconciliation uses its separate route");
  } finally {
    globalThis.fetch = originalFetch;
    if (originalWindow) Object.defineProperty(globalThis, "window", originalWindow);
    else delete globalThis.window;
    if (originalNavigator) Object.defineProperty(globalThis, "navigator", originalNavigator);
    else delete globalThis.navigator;
    if (originalPublicKeyCredential) Object.defineProperty(globalThis, "PublicKeyCredential", originalPublicKeyCredential);
    else delete globalThis.PublicKeyCredential;
    if (originalAssertionResponse) Object.defineProperty(globalThis, "AuthenticatorAssertionResponse", originalAssertionResponse);
    else delete globalThis.AuthenticatorAssertionResponse;
  }
});

function json(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

test("storage workspace requires confirmations and validates a read-only quarantine preview", async () => {
  const originalFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (input, init = {}) => {
    const path = String(input);
    calls.push({ path, init });
    if (path === "/api/v1/storage/managed-backups" && !init.method) {
      return json(inventory());
    }
    if (path.endsWith(`/managed-backups/${backup.id}/restore-preview`)) {
      return json({
        quarantine_id: backup.id,
        backup,
        quarantined_at: "2026-11-19T15:01:00.000Z",
        state: "quarantined",
        database_integrity: "verified-read-only",
        schema_version: 1,
        store_revision: 0,
        item_count: 2,
        deletion_checkpoint_status: "not-qualified",
        activation_allowed: false,
        restored: false,
        synthetic_only: true,
        blockers: ["freshness checkpoint is not qualified"],
      });
    }
    throw new Error(`Unexpected storage request: ${init.method ?? "GET"} ${path}`);
  };

  try {
    const view = mount();
    let result = view.render();
    assert.match(result.html, /Backups and recovery/);
    assert.equal(calls.length, 0, "inventory reads are user initiated");
    assert.equal(findButton(result.tree, "Create synthetic snapshot").props.disabled, true);

    findCheckbox(result.tree, "synthetic test data only").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findCheckbox(result.tree, "stays in BHG’s protected local vault").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    assert.equal(findButton(result.tree, "Create synthetic snapshot").props.disabled, true,
      "a verified inventory is required before creation is enabled");

    findButton(result.tree, "Load local snapshot inventory").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /Verified 1 synthetic local snapshot/);
    assert.match(result.html, new RegExp(backup.id));
    assert.match(result.html, /1.5 KiB/);
    assert.match(result.html, /Current inventory: 1 of 64 snapshots/);
    assert.match(result.html, /1.5 KiB used · 512 MiB remaining/);
    assert.match(result.html, /New snapshot: available/);
    assert.equal(calls[0].init.cache, "no-store");
    assert.equal(calls[0].init.credentials, "same-origin");

    findButton(result.tree, "Preview in quarantine").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /Quarantine preview verified/);
    assert.match(result.html, /Deletion freshness/);
    assert.match(result.html, /Not qualified/);
    assert.match(result.html, /nothing restored/);
    assert.match(result.html, /freshness checkpoint is not qualified/);
    const previewCall = calls.find((call) => call.path.endsWith("/restore-preview"));
    assert.equal(previewCall.init.method, "POST");
    assert.deepEqual(JSON.parse(previewCall.init.body), { confirm_synthetic_only: true });
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("storage workspace rejects activation-capable and inconsistent retention inventories", async () => {
  const originalFetch = globalThis.fetch;
  try {
    const invalidInventories = [
      { synthetic_only: true, activation_allowed: true, backups: [backup] },
      inventory([{ ...backup, receipt: { ...backup.receipt, retention_payload_bytes: 1 } }]),
      inventory([], { retention: { remaining_bytes: -1 } }),
      inventory([], { retention: { payload_bytes: 1, remaining_bytes: retention.max_total_bytes - 1 } }),
      inventory([], { inventory_complete: false, retention: { can_create: true } }),
      inventory([backup], { inventory_complete: true, inventory_issue: "pending_backup_stage" }),
      inventory([{ id: backup.id, availability: "unavailable", availability_reason: "durable_receipt_missing" }], {
        inventory_complete: false, inventory_issue: "durable_receipt_missing", unavailable_count: 0,
        retention: { can_create: false },
      }),
      inventory([], { inventory_complete: false, inventory_issue: "pending_backup_stage", pending_stages: [
        { backup_id: "34343434343434343434343434343434", snapshot_present: false, snapshot_size_bytes: 0,
          snapshot_sha256: "", receipt_present: true, receipt_size_bytes: 1, receipt_sha256: "b".repeat(64) },
        { backup_id: "34343434343434343434343434343434", snapshot_present: false, snapshot_size_bytes: 0,
          snapshot_sha256: "", receipt_present: true, receipt_size_bytes: 1, receipt_sha256: "c".repeat(64) },
      ] }),
      inventory([], { inventory_complete: false, inventory_issue: "retention_scope_exceeded", retention: { entry_count: 65, can_create: false } }),
      inventory([], { inventory_complete: false, inventory_issue: "retention_scope_exceeded", retention: { payload_bytes: retention.max_total_bytes + 1, remaining_bytes: 0, can_create: false } }),
      inventory([backup], { inventory_complete: false, inventory_issue: "durable_receipt_missing", retention: { payload_bytes: 0, can_create: false } }),
      inventory([], { inventory_complete: false, inventory_issue: "pending_backup_stage", pending_stages: [
        { backup_id: "34343434343434343434343434343434", snapshot_present: false, snapshot_size_bytes: 0,
          snapshot_sha256: "", receipt_present: true, receipt_size_bytes: 0, receipt_sha256: "a".repeat(64) },
      ] }),
    ];
    for (const invalid of invalidInventories) {
      globalThis.fetch = async () => json(invalid);
      const view = mount();
      let result = view.render();
      findButton(result.tree, "Load local snapshot inventory").props.onClick();
      await new Promise((resolve) => setImmediate(resolve));
      result = view.render();
      assert.match(result.html, /invalid or non-synthetic backup inventory/);
      assert.doesNotMatch(result.html, new RegExp(backup.id));
    }
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("storage workspace shows incomplete inventory and blocks creation and preview", async () => {
  const originalFetch = globalThis.fetch;
  const unavailable = { id: backup.id, availability: "unavailable", availability_reason: "backup_media_missing" };
  globalThis.fetch = async () => json(inventory([unavailable], {
    inventory_complete: false,
    inventory_issue: "backup_media_missing",
    unavailable_count: 1,
    retention: { ...retention, can_create: false },
  }));
  try {
    const view = mount();
    let result = view.render();
    findCheckbox(result.tree, "synthetic test data only").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findCheckbox(result.tree, "stays in BHG’s protected local vault").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findButton(result.tree, "Load local snapshot inventory").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /Inventory incomplete/);
    assert.match(result.html, /backup media missing/);
    assert.match(result.html, /1 unavailable backup/);
    assert.match(result.html, /Exact remaining capacity is unavailable/);
    assert.equal(findButton(result.tree, "Create synthetic snapshot").props.disabled, true);
    assert.equal(findButton(result.tree, "Preview in quarantine").props.disabled, true);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("storage workspace discards only owner-confirmed digest-bound pending artifacts", async () => {
  const originalFetch = globalThis.fetch;
  const stage = {
    backup_id: "34343434343434343434343434343434",
    snapshot_present: true,
    snapshot_size_bytes: 4096,
    snapshot_sha256: "b".repeat(64),
    receipt_present: false,
    receipt_size_bytes: 0,
    receipt_sha256: "",
  };
  const incomplete = inventory([], { inventory_complete: false, inventory_issue: "pending_backup_stage", pending_stages: [stage] });
  const calls = [];
  globalThis.fetch = async (input, init = {}) => {
    const path = String(input);
    calls.push({ path, init });
    if (path === "/api/v1/storage/managed-backups" && !init.method) return json(calls.filter((call) => call.path === path).length === 1 ? incomplete : inventory([]));
    if (path.endsWith(`/stages/${stage.backup_id}/discard`)) {
      assert.deepEqual(JSON.parse(init.body), {
        confirm_synthetic_only: true, confirm_exact_stage: true,
        expected_snapshot_sha256: stage.snapshot_sha256, expected_receipt_sha256: "",
      });
      return json({
        synthetic_only: true, activation_allowed: false, backup_id: stage.backup_id,
        snapshot_sha256: stage.snapshot_sha256, receipt_sha256: "", snapshot_removed: true,
        receipt_removed: false, readback_verified: true, remaining_stage_count: 0,
      });
    }
    throw new Error(`Unexpected storage request: ${init.method ?? "GET"} ${path}`);
  };
  try {
    const view = mount();
    let result = view.render();
    findCheckbox(result.tree, "synthetic test data only").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findButton(result.tree, "Load local snapshot inventory").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /Incomplete backup stage/);
    assert.match(result.html, /Exact remaining capacity is unavailable/);
    findCheckbox(result.tree, "Confirm discard of only these exact staged artifacts").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findButton(result.tree, "Discard exact stage").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /exact incomplete stage was removed and its absence was verified/);
    assert.equal(calls.length, 3);
    assert.equal(calls[1].init.method, "POST");
    assert.equal(calls[1].init.cache, "no-store");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("storage workspace invalidates a stage confirmation when same-ID artifact digests change", async () => {
  const originalFetch = globalThis.fetch;
  const stageA = {
    backup_id: "67676767676767676767676767676767",
    snapshot_present: true, snapshot_size_bytes: 1, snapshot_sha256: "a".repeat(64),
    receipt_present: false, receipt_size_bytes: 0, receipt_sha256: "",
  };
  const stageB = {
    backup_id: stageA.backup_id,
    snapshot_present: true, snapshot_size_bytes: 1, snapshot_sha256: "b".repeat(64),
    receipt_present: true, receipt_size_bytes: 1, receipt_sha256: "c".repeat(64),
  };
  let inventoryReads = 0;
  const calls = [];
  globalThis.fetch = async (input, init = {}) => {
    const path = String(input);
    calls.push({ path, init });
    if (path === "/api/v1/storage/managed-backups" && !init.method) {
      inventoryReads += 1;
      if (inventoryReads === 1) return json(inventory([], { inventory_complete: false, inventory_issue: "pending_backup_stage", pending_stages: [stageA] }));
      if (inventoryReads === 2) return json(inventory([], { inventory_complete: false, inventory_issue: "pending_backup_stage", pending_stages: [stageB] }));
      return json(inventory([]));
    }
    if (path.endsWith(`/stages/${stageA.backup_id}/discard`)) {
      assert.deepEqual(JSON.parse(init.body), {
        confirm_synthetic_only: true, confirm_exact_stage: true,
        expected_snapshot_sha256: stageB.snapshot_sha256, expected_receipt_sha256: stageB.receipt_sha256,
      });
      return json({
        synthetic_only: true, activation_allowed: false, backup_id: stageB.backup_id,
        snapshot_sha256: stageB.snapshot_sha256, receipt_sha256: stageB.receipt_sha256,
        snapshot_removed: true, receipt_removed: true, readback_verified: true, remaining_stage_count: 0,
      });
    }
    throw new Error(`Unexpected storage request: ${init.method ?? "GET"} ${path}`);
  };

  try {
    const view = mount();
    let result = view.render();
    findCheckbox(result.tree, "synthetic test data only").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findButton(result.tree, "Load local snapshot inventory").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    const stageConfirmation = findCheckbox(result.tree, "Confirm discard of only these exact staged artifacts");
    stageConfirmation.props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    assert.equal(findCheckbox(result.tree, "Confirm discard of only these exact staged artifacts").props.checked, true);

    findButton(result.tree, "Load local snapshot inventory").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.equal(findCheckbox(result.tree, "Confirm discard of only these exact staged artifacts").props.checked, false,
      "a fresh inventory invalidates the earlier digest confirmation");
    assert.equal(findButton(result.tree, "Discard exact stage").props.disabled, true);
    await findButton(result.tree, "Discard exact stage").props.onClick();
    assert.equal(calls.filter((call) => call.init.method === "POST").length, 0,
      "changed same-ID artifacts cannot be discarded before fresh confirmation");

    findCheckbox(result.tree, "Confirm discard of only these exact staged artifacts").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findButton(result.tree, "Discard exact stage").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    assert.equal(calls.filter((call) => call.init.method === "POST").length, 1);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("storage workspace can review and discard an empty receipt stage left by an interrupted write", async () => {
  const originalFetch = globalThis.fetch;
  const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855";
  const stage = {
    backup_id: "45454545454545454545454545454545",
    snapshot_present: false,
    snapshot_size_bytes: 0,
    snapshot_sha256: "",
    receipt_present: true,
    receipt_size_bytes: 0,
    receipt_sha256: emptySHA256,
  };
  let inventoryReads = 0;
  const calls = [];
  globalThis.fetch = async (input, init = {}) => {
    const path = String(input);
    calls.push({ path, init });
    if (path === "/api/v1/storage/managed-backups" && !init.method) {
      inventoryReads += 1;
      return json(inventory([], inventoryReads === 1
        ? { inventory_complete: false, inventory_issue: "pending_backup_stage", pending_stages: [stage] }
        : {}));
    }
    if (path.endsWith(`/stages/${stage.backup_id}/discard`)) {
      assert.deepEqual(JSON.parse(init.body), {
        confirm_synthetic_only: true, confirm_exact_stage: true,
        expected_snapshot_sha256: "", expected_receipt_sha256: emptySHA256,
      });
      return json({
        synthetic_only: true, activation_allowed: false, backup_id: stage.backup_id,
        snapshot_sha256: "", receipt_sha256: emptySHA256, snapshot_removed: false,
        receipt_removed: true, readback_verified: true, remaining_stage_count: 0,
      });
    }
    throw new Error(`Unexpected storage request: ${init.method ?? "GET"} ${path}`);
  };

  try {
    const view = mount();
    let result = view.render();
    findCheckbox(result.tree, "synthetic test data only").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findButton(result.tree, "Load local snapshot inventory").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /Receipt 0 bytes/);
    assert.match(result.html, new RegExp(emptySHA256));
    findCheckbox(result.tree, "Confirm discard of only these exact staged artifacts").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findButton(result.tree, "Discard exact stage").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /exact incomplete stage was removed and its absence was verified/);
    assert.equal(calls.length, 3);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("storage workspace creates only after both confirmations and verifies the exact local snapshot", async () => {
  const originalFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (input, init = {}) => {
    const path = String(input);
    calls.push({ path, init });
    if (path === "/api/v1/storage/managed-backups" && init.method === "POST") {
      assert.deepEqual(JSON.parse(init.body), { confirm_synthetic_only: true, confirm_local_snapshot: true });
      return json({ synthetic_only: true, activation_allowed: false, location: "service-owned-local-vault", backup });
    }
    if (path === "/api/v1/storage/managed-backups" && !init.method) {
      return json(inventory());
    }
    throw new Error(`Unexpected storage request: ${init.method ?? "GET"} ${path}`);
  };

  try {
    const view = mount();
    let result = view.render();
    findCheckbox(result.tree, "synthetic test data only").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    assert.equal(findButton(result.tree, "Create synthetic snapshot").props.disabled, true,
      "the local-vault confirmation is required independently");
    findCheckbox(result.tree, "stays in BHG’s protected local vault").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    assert.equal(findButton(result.tree, "Create synthetic snapshot").props.disabled, true,
      "creation remains blocked until a complete inventory verifies retention headroom");
    findButton(result.tree, "Load local snapshot inventory").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.equal(findButton(result.tree, "Create synthetic snapshot").props.disabled, false);
    findButton(result.tree, "Create synthetic snapshot").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /created and matched the fresh verified inventory/);
    assert.match(result.html, new RegExp(backup.id));
    assert.doesNotMatch(result.html, /service-owned-local-vault|recovery_key|A{43}/,
      "the UI does not expose the service path or an actual recovery-key value");
    assert.deepEqual(calls.map((call) => call.init.method ?? "GET"), ["GET", "POST", "GET"]);
    assert.equal(calls.every((call) => call.init.cache === "no-store"), true);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("storage workspace blocks exhausted retention and requires inventory reconciliation after an uncertain create", async () => {
  const originalFetch = globalThis.fetch;
  const fullBackups = Array.from({ length: 64 }, (_, index) => {
    const id = index.toString(16).padStart(32, "0");
    const item = {
      ...backup,
      id,
      created_at: `2026-11-${String((index % 20) + 1).padStart(2, "0")}T15:00:00.000Z`,
      sha256: index.toString(16).padStart(64, "a"),
    };
    item.receipt = {
      ...backup.receipt, backup_id: id, created_at: item.created_at, sha256: item.sha256,
      receipt_id: (index + 1).toString(16).padStart(64, "f"), retention_entry_count: 64,
      retention_payload_bytes: item.size_bytes * 64,
    };
    return item;
  });
  const exhausted = inventory(fullBackups, {
    retention: { entry_count: 64, can_create: false, payload_bytes: backup.size_bytes * 64,
      remaining_bytes: retention.max_total_bytes - backup.size_bytes * 64 },
  });
  const calls = [];
  let failCreate = true;
  globalThis.fetch = async (input, init = {}) => {
    const path = String(input);
    calls.push({ path, init });
    if (path === "/api/v1/storage/managed-backups" && !init.method) return json(inventory());
    if (path === "/api/v1/storage/managed-backups" && init.method === "POST") {
      if (failCreate) return json({ error: "synthetic transport outcome unknown" }, 503);
      return json({ synthetic_only: true, activation_allowed: false, location: "service-owned-local-vault", backup });
    }
    throw new Error(`Unexpected storage request: ${init.method ?? "GET"} ${path}`);
  };

  try {
    const fullView = mount();
    findCheckbox(fullView.render().tree, "synthetic test data only").props.onChange({ currentTarget: { checked: true } });
    let result = fullView.render();
    findCheckbox(result.tree, "stays in BHG’s protected local vault").props.onChange({ currentTarget: { checked: true } });
    result = fullView.render();
    globalThis.fetch = async () => json(exhausted);
    findButton(result.tree, "Load local snapshot inventory").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = fullView.render();
    assert.match(result.html, /New snapshot: blocked/);
    assert.equal(findButton(result.tree, "Create synthetic snapshot").props.disabled, true);
    await findButton(result.tree, "Create synthetic snapshot").props.onClick();
    assert.equal(calls.length, 0, "a full retention inventory never reaches the create endpoint");

    globalThis.fetch = async (input, init = {}) => {
      calls.push({ path: String(input), init });
      if (!init.method) return json(inventory());
      if (init.method === "POST" && failCreate) return json({ error: "synthetic transport outcome unknown" }, 503);
      if (init.method === "POST") return json({ synthetic_only: true, activation_allowed: false, location: "service-owned-local-vault", backup });
      throw new Error(`Unexpected storage request: ${init.method} ${String(input)}`);
    };
    const view = mount();
    result = view.render();
    findCheckbox(result.tree, "synthetic test data only").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findCheckbox(result.tree, "stays in BHG’s protected local vault").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findButton(result.tree, "Load local snapshot inventory").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    findButton(result.tree, "Create synthetic snapshot").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /Refresh the inventory to reconcile this attempt/);
    assert.equal(findButton(result.tree, "Create synthetic snapshot").props.disabled, true);
    await findButton(result.tree, "Create synthetic snapshot").props.onClick();
    assert.equal(calls.filter((call) => call.init.method === "POST").length, 1,
      "a second create cannot run before reconciliation or explicit owner choice");

    failCreate = false;
    findButton(result.tree, "Load local snapshot inventory").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /earlier create response was lost/);
    assert.equal(findButton(result.tree, "Create synthetic snapshot").props.disabled, true,
      "a valid but unattributable inventory does not resolve a lost create response");
    const allowDuplicate = findCheckbox(result.tree, "deliberately choose one new snapshot");
    assert.equal(allowDuplicate.props.checked, false);
    allowDuplicate.props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    assert.equal(findButton(result.tree, "Create synthetic snapshot").props.disabled, false,
      "a second create requires a deliberate owner choice after reviewing a complete inventory");
    findButton(result.tree, "Create synthetic snapshot").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /duplicate snapshot may exist/);
    assert.equal(calls.filter((call) => call.init.method === "POST").length, 2,
      "only the deliberate owner choice permits the second create");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("storage workspace preserves a returned create identity until an exact ID, digest, and receipt match appears", async () => {
  const originalFetch = globalThis.fetch;
  const calls = [];
  let inventoryReads = 0;
  globalThis.fetch = async (input, init = {}) => {
    const path = String(input);
    calls.push({ path, init });
    if (path === "/api/v1/storage/managed-backups" && !init.method) {
      inventoryReads += 1;
      if (inventoryReads < 4) return json(inventory([]));
      return json(inventory([backup]));
    }
    if (path === "/api/v1/storage/managed-backups" && init.method === "POST") {
      return json({ synthetic_only: true, activation_allowed: false, location: "service-owned-local-vault", backup });
    }
    throw new Error(`Unexpected storage request: ${init.method ?? "GET"} ${path}`);
  };

  try {
    const view = mount();
    let result = view.render();
    findCheckbox(result.tree, "synthetic test data only").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findCheckbox(result.tree, "stays in BHG’s protected local vault").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findButton(result.tree, "Load local snapshot inventory").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();

    findButton(result.tree, "Create synthetic snapshot").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, new RegExp(backup.id));
    assert.match(result.html, /Earlier create attempt\(s\) remain unresolved/);
    assert.match(result.html, /Exact snapshot ID\(s\):/);
    assert.equal(findButton(result.tree, "Create synthetic snapshot").props.disabled, true);
    await findButton(result.tree, "Create synthetic snapshot").props.onClick();
    assert.equal(calls.filter((call) => call.init.method === "POST").length, 1,
      "the identified create is not repeated when its first readback omitted it");

    findButton(result.tree, "Load local snapshot inventory").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, new RegExp(backup.id));
    assert.match(result.html, /recorded digest and receipt/);
    assert.equal(findButton(result.tree, "Create synthetic snapshot").props.disabled, true,
      "a complete list without the exact identity leaves the attempt unresolved");

    findButton(result.tree, "Load local snapshot inventory").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /exact snapshot from the earlier create attempt is now present/);
    assert.equal(findButton(result.tree, "Create synthetic snapshot").props.disabled, false,
      "the exact identity match resolves the earlier attempt");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("storage workspace keeps local backup controls and exposes legacy ZIP as read-only preview only", () => {
  const view = mount();
  const result = view.render();
  assert.match(result.html, /Backups and recovery/);
  assert.match(result.html, /Load local snapshot inventory/);
  assert.match(result.html, /LOCAL RETENTION POLICY/);
  assert.match(result.html, /Create synthetic snapshot/);
  assert.match(result.html, /EARLIER FORMAT · READ-ONLY PREVIEW/);
  assert.match(result.html, /Inspect an existing BHG ZIP export/);
  assert.match(result.html, /cannot activate the ZIP/);
  assert.match(result.html, /BHGPR001 owner panel|\.bhgpr/);
  assert.doesNotMatch(result.html, /portable-exports|portable-import-preview|Restore this ZIP|Activate legacy ZIP/,
    "legacy archives can only be authenticated and inspected in quarantine");
});

test("legacy ZIP panel binds metadata to the uploaded digest and clears the one-time key", async () => {
  const originalFetch = globalThis.fetch;
  const originalCrypto = Object.getOwnPropertyDescriptor(globalThis, "crypto");
  const bytes = new TextEncoder().encode("synthetic legacy ZIP fixture bytes");
  const archiveDigest = createHash("sha256").update(bytes).digest("hex");
  const recoveryKey = "A".repeat(43);
  const archive = {
    name: "BHG-portable-synthetic.zip",
    size: bytes.byteLength,
    arrayBuffer: async () => bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength),
  };
  const calls = [];
  Object.defineProperty(globalThis, "crypto", { configurable: true, value: (await import("node:crypto")).webcrypto });
  globalThis.fetch = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return json({
      archive_id: "00112233445566778899aabbccddeeff",
      vault_id: "synthetic-vault",
      generation: 2,
      archive_sha256: archiveDigest,
      vault_payload_sha256: "b".repeat(64),
      quarantine_id: "00112233445566778899aabbccddeeff",
      quarantined_at: "2026-11-20T12:00:00.000Z",
      state: "quarantined",
      database_integrity: "verified-read-only",
      engine_version: "synthetic-sqlcipher-4",
      schema_version: 1,
      store_revision: 4,
      item_count: 2,
      content_classification: "unverified",
      deletion_checkpoint_status: "not-qualified",
      activation_allowed: false,
      blockers: ["legacy ZIP has no qualified deletion-freshness checkpoint"],
    });
  };

  try {
    const view = mount(LegacyPortableZipPreviewPanel);
    let result = view.render();
    assert.match(result.html, /inspect it in protected quarantine on this device/);
    assert.match(result.html, /synthetic test data only/);
    assert.doesNotMatch(result.html, /Activate|Restore ZIP/);
    findElement(result.tree, (item) => item.type === "input" && item.props.type === "file").props.onChange({
      currentTarget: { files: { item: () => archive } },
    });
    result = view.render();
    findElement(result.tree, (item) => item.type === "input" && item.props.type === "password").props.onChange({
      currentTarget: { value: recoveryKey },
    });
    result = view.render();
    findCheckbox(result.tree, "synthetic test data only").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findButton(result.tree, "Verify legacy ZIP in read-only quarantine").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();

    assert.match(result.html, /Legacy ZIP authenticated · read-only quarantine/);
    assert.match(result.html, /Freshness/);
    assert.match(result.html, /Not qualified/);
    assert.match(result.html, /Activation/);
    assert.match(result.html, /nothing restored/);
    assert.match(result.html, /legacy ZIP has no qualified deletion-freshness checkpoint/);
    assert.equal(calls.length, 1);
    assert.equal(calls[0].path, "/api/v1/storage/legacy-zip/preview");
    assert.equal(calls[0].init.method, "POST");
    assert.equal(calls[0].init.body, archive);
    assert.equal(calls[0].init.cache, "no-store");
    assert.equal(calls[0].init.credentials, "same-origin");
    assert.equal(calls[0].init.redirect, "error");
    assert.equal(calls[0].init.headers["Content-Type"], "application/zip");
    assert.equal(calls[0].init.headers["X-BHG-Recovery-Key"], recoveryKey);
    assert.equal(calls[0].init.headers["X-BHG-Synthetic-Only"], "true");
    assert.doesNotMatch(result.html, new RegExp(recoveryKey));
    assert.equal(findElement(result.tree, (item) => item.type === "input" && item.props.type === "password").props.value, "");
  } finally {
    globalThis.fetch = originalFetch;
    if (originalCrypto) Object.defineProperty(globalThis, "crypto", originalCrypto);
    else delete globalThis.crypto;
  }
});

test("legacy ZIP panel rejects mismatched archive metadata", async () => {
  const originalFetch = globalThis.fetch;
  const originalCrypto = Object.getOwnPropertyDescriptor(globalThis, "crypto");
  const bytes = new TextEncoder().encode("synthetic legacy ZIP fixture bytes");
  const archive = {
    name: "BHG-portable-synthetic.zip",
    size: bytes.byteLength,
    arrayBuffer: async () => bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength),
  };
  Object.defineProperty(globalThis, "crypto", { configurable: true, value: (await import("node:crypto")).webcrypto });
  globalThis.fetch = async () => json({
    archive_id: "00112233445566778899aabbccddeeff", vault_id: "synthetic-vault", generation: 2,
    archive_sha256: "c".repeat(64), vault_payload_sha256: "b".repeat(64),
    quarantine_id: "00112233445566778899aabbccddeeff", quarantined_at: "2026-11-20T12:00:00.000Z",
    state: "quarantined", database_integrity: "verified-read-only", engine_version: "synthetic-sqlcipher-4",
    schema_version: 1, store_revision: 4, item_count: 2, content_classification: "unverified",
    deletion_checkpoint_status: "not-qualified", activation_allowed: false, blockers: ["preview only"],
  });

  try {
    const view = mount(LegacyPortableZipPreviewPanel);
    let result = view.render();
    findElement(result.tree, (item) => item.type === "input" && item.props.type === "file").props.onChange({ currentTarget: { files: { item: () => archive } } });
    result = view.render();
    findElement(result.tree, (item) => item.type === "input" && item.props.type === "password").props.onChange({ currentTarget: { value: "A".repeat(43) } });
    result = view.render();
    findCheckbox(result.tree, "synthetic test data only").props.onChange({ currentTarget: { checked: true } });
    result = view.render();
    findButton(result.tree, "Verify legacy ZIP in read-only quarantine").props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    result = view.render();
    assert.match(result.html, /matching, read-only preview for this exact legacy ZIP file/);
    assert.doesNotMatch(result.html, /Legacy ZIP authenticated/);
  } finally {
    globalThis.fetch = originalFetch;
    if (originalCrypto) Object.defineProperty(globalThis, "crypto", originalCrypto);
    else delete globalThis.crypto;
  }
});
