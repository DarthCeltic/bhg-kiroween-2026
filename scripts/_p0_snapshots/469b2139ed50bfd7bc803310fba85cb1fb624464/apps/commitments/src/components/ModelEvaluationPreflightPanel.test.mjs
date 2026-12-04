import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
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
  panelModule = await vite.ssrLoadModule("/src/components/ModelEvaluationPreflightPanel.tsx");
});

after(async () => { await vite?.close(); });

const model = { name: "qwen3.5:9b", digest: "a".repeat(64) };

function preflight(overrides = {}) {
  return {
    scope: "read_only_metadata_only",
    inference_attempted: false,
    qualification_status: "not_qualified",
    dataset: { version: "v3", sha256: "b".repeat(64), total_cases: 52 },
    runtime: "ollama",
    runtime_available: true,
    runtime_version: "0.40.13",
    model_name: model.name,
    requested_model_digest: model.digest,
    installed: true,
    installed_model_digest: model.digest,
    residency_known: true,
    resident: false,
    observed_at: "2026-11-04T15:00:00Z",
    blockers: ["selected_model_not_loaded"],
    ...overrides,
  };
}

test("preflight requests only the selected identity with no inference side effect", async () => {
  let request;
  const response = await panelModule.readModelEvaluationPreflight(model.name, model.digest, async (input, init) => {
    request = { input: String(input), init };
    return new Response(JSON.stringify(preflight()), { status: 200, headers: { "Content-Type": "application/json" } });
  });
  assert.equal(request.init.method, "GET");
  assert.equal(request.init.cache, "no-store");
  assert.match(request.input, /model_name=qwen3\.5%3A9b/);
  assert.match(request.input, new RegExp(`model_digest=${model.digest}`));
  assert.equal(response.inference_attempted, false);
  assert.equal(response.resident, false);
  assert.deepEqual(response.blockers, ["selected_model_not_loaded"]);
});

test("preflight rejects a mismatched model response instead of presenting it", async () => {
  await assert.rejects(
    panelModule.readModelEvaluationPreflight(model.name, model.digest, async () =>
      new Response(JSON.stringify(preflight({ model_name: "other-model" })), { status: 200 })),
    /mismatched model identity/,
  );
});

test("preflight refuses to represent inference or qualification as a metadata result", async () => {
  await assert.rejects(
    panelModule.readModelEvaluationPreflight(model.name, model.digest, async () =>
      new Response(JSON.stringify(preflight({ inference_attempted: true })), { status: 200 })),
    /unsafe preflight result/,
  );
  await assert.rejects(
    panelModule.readModelEvaluationPreflight(model.name, model.digest, async () =>
      new Response(JSON.stringify(preflight({ qualification_status: "qualified" })), { status: 200 })),
    /unsafe preflight result/,
  );
});

test("preflight explains owner denial and never leaks response content", async () => {
  await assert.rejects(
    panelModule.readModelEvaluationPreflight(model.name, model.digest, async () =>
      new Response(JSON.stringify({ message: "private body should not be shown" }), { status: 409 })),
    /Verify the BHG owner/,
  );
});

test("model surface visibly labels the check as metadata-only and unqualified", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.ModelEvaluationPreflightPanel, { model }));
  assert.match(html, /Check model status · no inference/);
  assert.match(html, /NOT QUALIFIED/);
  assert.match(html, /sends no prompt/);
  assert.match(html, /Optional resource sampling runs only during a separately requested evaluation/);
  assert.match(html, /aggregate host metrics, not measurements attributed to this model/);
});
