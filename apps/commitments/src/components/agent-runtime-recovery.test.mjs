import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let AgentRuntimePanel;
let AgentRuntimeRecoveryNotice;
let postRuntimeReauthorization;
let runtimePersistenceDisclosure;
let runtimeSessionFailureMessage;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  ({ AgentRuntimePanel, AgentRuntimeRecoveryNotice, postRuntimeReauthorization, runtimePersistenceDisclosure, runtimeSessionFailureMessage } = await vite.ssrLoadModule("/src/components/AgentRuntimePanel.tsx"));
});

after(async () => {
  await vite?.close();
});

test("runtime panel reports stored candidate and keeps LocalService/vault qualification open", () => {
  const markup = renderToStaticMarkup(createElement(AgentRuntimePanel, { wakes: [] }));
  assert.match(markup, /Privatepersonal session candidate \| unqualified/);
  assert.match(markup, /An interrupted step is marked failed and is never replayed/);
  assert.match(markup, /LocalService, protected storage, installed-owner verification, and durable agent qualification remain open/);
  assert.match(markup, /Deterministic session steps never write to providers; an optional local model proposal has its own packet review/);
});

test("persistent overview disclosure retains the unqualified boundary", () => {
  assert.equal(runtimePersistenceDisclosure({ qualification: "synthetic_only_unqualified" }), "Privatepersonal session candidate | synthetic-only, unqualified");
  assert.equal(runtimePersistenceDisclosure({ qualification: "qualified" }), "Privatepersonal session storage is not qualified");
});

test("recovered runtime status is rendered clearly and never implies replay or durable qualification", () => {
  const recoveredPaused = {
    id: "agent-session-synthetic-recovered",
    state: "paused",
    step: 1,
    persistence_revision: 5,
    context_scope: ["wake.reference", "event.metadata"],
    tool_scope: ["wake.status.read", "event.metadata.read"],
    grant: { id: "", state: "revoked", context_scope: ["wake.reference", "event.metadata"], tool_scope: ["wake.status.read", "event.metadata.read"] },
  };
  const markup = renderToStaticMarkup(createElement(AgentRuntimeRecoveryNotice, { session: recoveredPaused }));
  assert.match(markup, /Recovered the stored paused checkpoint at step 1\/2/);
  assert.match(markup, /No adapter step was replayed/);
  assert.match(markup, /Review the exact stored scopes/);
  assert.equal(runtimeSessionFailureMessage("failed", "restart_interrupted_step"), "A runtime step was interrupted by restart. BHG marked the session failed, discarded any uncommitted result, and will not replay the step.");
  assert.match(runtimeSessionFailureMessage("failed", "source_version_changed"), /discarded the late result and revoked the session grant/);
  assert.equal(runtimeSessionFailureMessage("paused", "restart_interrupted_step"), null);
});

test("reauthorization requires explicit confirmation and binds request to the stored session", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  const session = { id: "agent-session-synthetic", state: "paused", context_scope: ["wake.reference"], tool_scope: ["wake.status.read"], grant: { id: "", state: "revoked" } };
  globalThis.fetch = async (path, init) => {
    calls.push({ path: String(path), init });
    return { ok: true, status: 200, json: async () => ({ ...session, grant: { id: "runtime-grant-fresh", state: "active" } }) };
  };
  try {
    await assert.rejects(postRuntimeReauthorization(session, false), /Review and confirm the exact stored scopes/);
    assert.equal(calls.length, 0, "unconfirmed stored scope must not issue a request");
    const result = await postRuntimeReauthorization(session, true);
    assert.equal(result.grant.id, "runtime-grant-fresh");
    assert.equal(calls.length, 1);
    assert.match(calls[0].path, /\/api\/v1\/agent-runtime\/sessions\/agent-session-synthetic\/reauthorize$/);
    assert.equal(calls[0].init.method, "POST");
    assert.deepEqual(JSON.parse(calls[0].init.body), { confirm_exact_scope: true });
  } finally {
    globalThis.fetch = priorFetch;
  }
});
