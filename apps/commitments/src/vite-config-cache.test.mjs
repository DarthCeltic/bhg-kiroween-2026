import assert from "node:assert/strict";
import { dirname, join } from "node:path";
import { tmpdir } from "node:os";
import { fileURLToPath } from "node:url";
import { test } from "node:test";
import { loadConfigFromFile } from "vite";

const configs = [
  {
    app: "commitments",
    path: fileURLToPath(new URL("../vite.config.ts", import.meta.url)),
  },
  {
    app: "continuity",
    path: fileURLToPath(new URL("../../continuity/vite.config.ts", import.meta.url)),
  },
];

async function withBuildEnvironment({ active, temp }, action) {
  const keys = ["BHG_BUILD_SCOPE_ACTIVE", "BHG_CORE_TARGET", "TEMP"];
  const original = new Map(keys.map((key) => [key, process.env[key]]));
  process.env.BHG_CORE_TARGET = "http://127.0.0.1:8787";
  if (active) process.env.BHG_BUILD_SCOPE_ACTIVE = "1";
  else delete process.env.BHG_BUILD_SCOPE_ACTIVE;
  if (temp === undefined) delete process.env.TEMP;
  else process.env.TEMP = temp;

  try {
    return await action();
  } finally {
    for (const [key, value] of original) {
      if (value === undefined) delete process.env[key];
      else process.env[key] = value;
    }
  }
}

async function loadConfig(configPath) {
  const loaded = await loadConfigFromFile(
    { command: "serve", mode: "test" },
    configPath,
    dirname(configPath),
    "silent",
  );
  assert.ok(loaded, `expected Vite to load ${configPath}`);
  return loaded.config;
}

test("Vite optimizer caches stay outside the checkout during guarded builds", async () => {
  await withBuildEnvironment({ active: false }, async () => {
    for (const { app, path } of configs) {
      const config = await loadConfig(path);
      assert.equal(config.cacheDir, undefined, `${app} should keep Vite's default cache when unguarded`);
    }
  });

  const tempRoot = join(tmpdir(), "bhg-vite-cache-regression", "guarded-run-001");
  const guardedConfigs = await withBuildEnvironment({ active: true, temp: tempRoot }, async () => {
    const loaded = [];
    for (const { app, path } of configs) {
      loaded.push([app, await loadConfig(path)]);
    }
    return loaded;
  });

  for (const [app, config] of guardedConfigs) {
    assert.equal(
      config.cacheDir,
      join(tempRoot, "vite-optimizer-cache", app),
      `${app} should use its dedicated cache beneath the guarded TEMP`,
    );
  }
  assert.notEqual(guardedConfigs[0][1].cacheDir, guardedConfigs[1][1].cacheDir);

  await withBuildEnvironment({ active: true }, async () => {
    for (const { app, path } of configs) {
      await assert.rejects(
        () => loadConfig(path),
        /BHG_BUILD_SCOPE_ACTIVE=1 requires TEMP for the per-run Vite optimizer cache/,
        `${app} should reject an active build scope without TEMP`,
      );
    }
  });
});
