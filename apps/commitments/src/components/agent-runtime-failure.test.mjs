import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let AgentRuntimeFailureNotice;
let postRuntimeSessionAction;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  ({ AgentRuntimeFailureNotice, postRuntimeSessionAction } = await vite.ssrLoadModule("/src/components/AgentRuntimePanel.tsx"));
});

after(async () => {
  await vite?.close();
});

test("mounted runtime panel failure notice shows only the redacted terminal code", () => {
  const markup = renderToStaticMarkup(createElement(AgentRuntimeFailureNotice, {
    state: "failed",
    failureCode: "synthetic_step_failed",
  }));
  assert.match(markup, /role="alert"/);
  assert.match(markup, /Session stopped safely: synthetic_step_failed\./);
  assert.doesNotMatch(markup, /adapter-private-error|SYNTHETIC-PRIVATE-EVENT-BODY/);

  const completedMarkup = renderToStaticMarkup(createElement(AgentRuntimeFailureNotice, {
    state: "completed",
    failureCode: "adapter-private-error",
  }));
  assert.equal(completedMarkup, "");
});

test("failed and cancelled terminal sessions cannot issue another runtime action", async () => {
  const priorFetch = globalThis.fetch;
  let calls = 0;
  globalThis.fetch = async () => {
    calls++;
    throw new Error("terminal session action unexpectedly reached fetch");
  };
  const base = {
    id: "session-synthetic-terminal",
    step: 0,
    context_scope: ["wake.reference"],
    tool_scope: ["wake.status.read"],
    grant: { id: "", state: "revoked" },
  };
  try {
    for (const state of ["failed", "cancelled", "completed"]) {
      const session = { ...base, state };
      for (const action of ["start", "advance", "pause", "resume", "cancel", "revoke"]) {
        await assert.rejects(postRuntimeSessionAction(session, action), /session no longer permits that action/i);
      }
    }
    assert.equal(calls, 0);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
