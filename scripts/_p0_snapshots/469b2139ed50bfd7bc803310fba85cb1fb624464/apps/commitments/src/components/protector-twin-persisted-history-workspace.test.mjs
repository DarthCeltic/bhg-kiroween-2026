import assert from "node:assert/strict";
import test, { after } from "node:test";
import { createServer } from "vite";
import { fileURLToPath } from "node:url";

const appRoot = fileURLToPath(new URL("../../", import.meta.url));
let viteServer;
let parseProtectorTwinStoreContext;
let loadProtectorTwinStoreContext;

async function loadWorkspace() {
  if (viteServer) return;
  viteServer = await createServer({
    root: appRoot,
    configFile: fileURLToPath(new URL("../../vite.config.ts", import.meta.url)),
    appType: "custom",
    server: { middlewareMode: true, ws: false },
  });
  ({ parseProtectorTwinStoreContext, loadProtectorTwinStoreContext } =
    await viteServer.ssrLoadModule("/src/components/ProtectorTwinPersistedHistoryWorkspace.tsx"));
}

after(async () => { await viteServer?.close(); });

const store = (overrides = {}) => ({
  schema_version: "bhg.protector-twin-history-store.v1",
  store_id: `pp-${"a".repeat(32)}`,
  revision: 4,
  data_boundary: "synthetic_privatepersonal_candidate",
  retention: "privatepersonal_candidate_unqualified",
  recovery: "candidate_only_restart_recovery_unqualified",
  vault_qualification: "not_qualified",
  erasure_guarantee: "not_securely_erased",
  real_data_import_allowed: false,
  provider_writes_enabled: false,
  ...overrides,
});

test("store context accepts only the exact unqualified candidate response", async () => {
  await loadWorkspace();
  assert.deepEqual(parseProtectorTwinStoreContext(store()), { status: "ready", storeID: store().store_id, revision: 4 });
  assert.deepEqual(parseProtectorTwinStoreContext(store({ real_data_import_allowed: true })), { status: "unqualified" });
  assert.deepEqual(parseProtectorTwinStoreContext(store({ extra: "personal data" })), { status: "unqualified" });
  assert.deepEqual(parseProtectorTwinStoreContext({ ...store(), store_id: "" }), { status: "unqualified" });
});

test("store context loading is same-origin and maps unavailable or malformed responses closed", async () => {
  await loadWorkspace();
  const requests = [];
  const fetcher = async (url, init) => {
    requests.push({ url, init });
    return new Response(JSON.stringify(store()), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  assert.deepEqual(await loadProtectorTwinStoreContext(fetcher), { status: "ready", storeID: store().store_id, revision: 4 });
  assert.equal(requests[0].url, "/api/v1/twin/persisted-history/store");
  assert.equal(requests[0].init.credentials, "same-origin");
  assert.equal(requests[0].init.cache, "no-store");
  assert.deepEqual(await loadProtectorTwinStoreContext(async () => new Response("", { status: 503 })), { status: "unavailable" });
  assert.deepEqual(await loadProtectorTwinStoreContext(async () => new Response(JSON.stringify(store({ provider_writes_enabled: true })), { status: 200 })), { status: "unqualified" });
});
