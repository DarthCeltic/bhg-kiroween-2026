import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let panel;

const hookPlugin = {
  name: "managed-restore-preview-hook-runtime",
  enforce: "pre",
  resolveId(source) {
    if (source === "react") return "\0managed-restore-preview-react";
    if (source === "react/jsx-runtime" || source === "react/jsx-dev-runtime") return "\0managed-restore-preview-jsx";
    return null;
  },
  load(id) {
    if (id === "\0managed-restore-preview-react") return `
      export function useState(initial) { return globalThis.__managedRestorePreviewHookHost.useState(initial); }
    `;
    if (id === "\0managed-restore-preview-jsx") return `
      export const Fragment = Symbol.for("react.fragment");
      const element = (type, props, key) => ({ type, props: props || {}, key });
      export const jsx = element;
      export const jsxs = element;
      export const jsxDEV = element;
    `;
    return null;
  },
};

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false }, ssr: { noExternal: true }, plugins: [hookPlugin],
  });
  panel = await vite.ssrLoadModule("/src/components/RestorePreviewPanel.tsx");
});

after(async () => { await vite?.close(); });

function mountedPanel() {
  const states = [];
  let cursor = 0;
  const host = {
    useState(initial) {
      const slot = cursor++;
      if (!(slot in states)) states[slot] = typeof initial === "function" ? initial() : initial;
      return [states[slot], (next) => {
        states[slot] = typeof next === "function" ? next(states[slot]) : next;
      }];
    },
    render() {
      cursor = 0;
      globalThis.__managedRestorePreviewHookHost = host;
      return panel.default();
    },
  };
  return host;
}

function text(node) {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(text).join("");
  if (typeof node.type === "function") return text(node.type(node.props));
  return text(node.props?.children);
}

function find(node, predicate) {
  if (node == null || typeof node !== "object") return null;
  if (Array.isArray(node)) {
    for (const child of node) {
      const found = find(child, predicate);
      if (found) return found;
    }
    return null;
  }
  if (typeof node.type === "function") return find(node.type(node.props), predicate);
  if (predicate(node)) return node;
  return find(node.props?.children, predicate);
}

function button(tree, label) {
  const found = find(tree, (node) => node.type === "button" && text(node).includes(label));
  assert.ok(found, `missing ${label} button`);
  return found;
}

function response(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function backup(id, digest) {
  const createdAt = "2026-11-08T12:00:00Z";
  const sha256 = digest.repeat(64);
  const engineVersion = "SQLCipher 4.20.0";
  return {
    id, created_at: "2026-11-08T12:00:00Z", size_bytes: 4096,
    sha256, engine_version: engineVersion, availability: "verified",
    receipt: {
      version: 1, receipt_id: digest.repeat(64), backup_id: id, created_at: createdAt,
      size_bytes: 4096, sha256, engine_version: engineVersion, status: "verified",
      recorded_at: "2026-11-08T12:00:01Z", retention_policy_id: "managed-local-7-4-3-v1",
      retention_max_entries: 64, retention_max_backup_bytes: 128 << 20,
      retention_max_total_bytes: 512 << 20, retention_entry_count: 1, retention_payload_bytes: 4096,
    },
  };
}

function inventory(backups) {
  const payloadBytes = backups.reduce((total, item) => total + item.size_bytes, 0);
  return {
    synthetic_only: true, activation_allowed: false, inventory_complete: true,
    unavailable_count: 0, backups, pending_stages: [],
    retention: {
      policy_id: "managed-local-7-4-3-v1", automatic_deletion: true, max_entries: 64,
      max_backup_bytes: 128 << 20, max_total_bytes: 512 << 20,
      entry_count: backups.length, payload_bytes: payloadBytes,
      remaining_bytes: (512 << 20) - payloadBytes, can_create: true,
    },
  };
}

function preview(selected) {
  return {
    quarantine_id: selected.id, backup: selected, quarantined_at: "2026-11-08T12:01:00Z",
    state: "quarantined", database_integrity: "verified-read-only", schema_version: 1,
    store_revision: 3, item_count: 2, deletion_checkpoint_status: "not-qualified",
    activation_allowed: false, restored: false, synthetic_only: true,
    blockers: ["Synthetic local candidate; deletion authority is not qualified."],
  };
}

async function flush() {
  for (let turn = 0; turn < 8; turn += 1) await new Promise((resolve) => setImmediate(resolve));
}

async function click(host, label) {
  button(host.render(), label).props.onClick();
  await flush();
  return host.render();
}

const first = backup("12121212121212121212121212121212", "a");
const second = backup("34343434343434343434343434343434", "b");

test("managed single-vault preview fails closed, retries manually, and clears the old candidate on selection change", async () => {
  const previousFetch = globalThis.fetch;
  const calls = [];
  let firstAttempts = 0;
  let secondAttempts = 0;
  globalThis.fetch = async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (String(path) === "/api/v1/storage/managed-backups") return response(inventory([first, second]));
    if (String(path).includes(first.id)) {
      firstAttempts += 1;
      return firstAttempts === 1
        ? response({ error: "the selected backup could not be verified in the protected restore quarantine" }, 503)
        : response(preview(first));
    }
    secondAttempts += 1;
    return response(preview(secondAttempts === 1 ? first : second));
  };
  try {
    const host = mountedPanel();
    let tree = host.render();
    assert.match(text(tree), /one local vault candidate/i);
    assert.doesNotMatch(text(tree), /Verified candidate/);
    tree = await click(host, "Check protected local backups");
    assert.equal(calls.length, 1);
    tree = await click(host, "Preview selected backup in quarantine");
    assert.match(text(tree), /could not be verified in the protected restore quarantine/);
    assert.doesNotMatch(text(tree), /Verified candidate/);
    assert.equal(calls.length, 2, "a failed POST is not retried automatically");

    tree = await click(host, "Preview selected backup in quarantine");
    assert.match(text(tree), /Verified candidate; remains quarantined/);
    assert.match(text(tree), new RegExp(first.id));
    assert.equal(calls.length, 3);

    const select = find(tree, (node) => node.type === "select");
    assert.ok(select);
    select.props.onChange({ target: { value: second.id } });
    tree = host.render();
    assert.doesNotMatch(text(tree), /Verified candidate|the selected backup could not be verified/);
    tree = await click(host, "Preview selected backup in quarantine");
    assert.match(text(tree), /exact selected backup.*No candidate was shown/);
    assert.doesNotMatch(text(tree), /Verified candidate/);
    tree = await click(host, "Preview selected backup in quarantine");
    assert.match(text(tree), /Verified candidate; remains quarantined/);
    assert.match(text(tree), new RegExp(second.id));
    assert.equal(calls.length, 5);
    assert.deepEqual(calls.map((call) => [call.path, call.init.method]), [
      ["/api/v1/storage/managed-backups", "GET"],
      [`/api/v1/storage/managed-backups/${first.id}/restore-preview`, "POST"],
      [`/api/v1/storage/managed-backups/${first.id}/restore-preview`, "POST"],
      [`/api/v1/storage/managed-backups/${second.id}/restore-preview`, "POST"],
      [`/api/v1/storage/managed-backups/${second.id}/restore-preview`, "POST"],
    ]);
    for (const call of calls.slice(1)) {
      assert.equal(call.init.credentials, "same-origin");
      assert.deepEqual(JSON.parse(call.init.body), { confirm_synthetic_only: true });
    }
    assert.doesNotMatch(text(tree), /Activate restore|Restore selected backup/);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("page remount drops the old preview and requires a fresh inventory after a failed read", async () => {
  const previousFetch = globalThis.fetch;
  const calls = [];
  let inventoryReads = 0;
  globalThis.fetch = async (path, init = {}) => {
    calls.push({ path: String(path), method: init.method });
    if (String(path) === "/api/v1/storage/managed-backups") {
      inventoryReads += 1;
      if (inventoryReads === 2) return response({ error: "protected local backup inventory unavailable" }, 503);
      return response(inventory(inventoryReads === 1 ? [first] : [second]));
    }
    return response(preview(String(path).includes(first.id) ? first : second));
  };
  try {
    const oldPage = mountedPanel();
    await click(oldPage, "Check protected local backups");
    assert.match(text(await click(oldPage, "Preview selected backup in quarantine")), /Verified candidate; remains quarantined/);

    const freshPage = mountedPanel();
    let tree = freshPage.render();
    assert.doesNotMatch(text(tree), /Verified candidate|Preview selected backup in quarantine/);
    assert.equal(calls.length, 2, "remount does not replay the preview POST");
    tree = await click(freshPage, "Check protected local backups");
    assert.match(text(tree), /protected local backup inventory unavailable/);
    assert.doesNotMatch(text(tree), /Verified candidate|Preview selected backup in quarantine/);
    assert.equal(calls.length, 3);

    tree = await click(freshPage, "Check protected local backups");
    assert.match(text(tree), /Preview selected backup in quarantine/);
    assert.doesNotMatch(text(tree), /Verified candidate|protected local backup inventory unavailable/);
    tree = await click(freshPage, "Preview selected backup in quarantine");
    assert.match(text(tree), /Verified candidate; remains quarantined/);
    assert.match(text(tree), new RegExp(second.id));
    assert.deepEqual(calls.map((call) => [call.path, call.method]), [
      ["/api/v1/storage/managed-backups", "GET"],
      [`/api/v1/storage/managed-backups/${first.id}/restore-preview`, "POST"],
      ["/api/v1/storage/managed-backups", "GET"],
      ["/api/v1/storage/managed-backups", "GET"],
      [`/api/v1/storage/managed-backups/${second.id}/restore-preview`, "POST"],
    ]);
  } finally {
    globalThis.fetch = previousFetch;
  }
});
