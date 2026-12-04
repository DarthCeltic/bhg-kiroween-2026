import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let runtime;
let egress;
let lifecycle;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  runtime = await vite.ssrLoadModule("/src/components/AgentRuntimePanel.tsx");
  egress = await vite.ssrLoadModule("/src/components/TaskContextEgressPanel.tsx");
  lifecycle = await vite.ssrLoadModule("/src/components/task-context-egress-lifecycle.ts");
});

after(async () => {
  await vite?.close();
});

function deferred() {
  let resolve;
  const promise = new Promise((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

test("runtime cancel and revoke invalidate exact F11 consent before route dispatch and reject late synthetic output", async () => {
  for (const action of ["cancel", "revoke"]) {
    const session = {
      id: "session-synthetic-" + action + "-egress",
      wake_id: "wake-synthetic-" + action + "-egress",
      event_id: "event-synthetic-" + action + "-egress",
      agent_id: "synthetic-review-agent",
      state: "running",
      step: 1,
      persistence_revision: 5,
      context_scope: ["wake.reference", "event.metadata"],
      tool_scope: ["wake.status.read", "event.metadata.read"],
      grant: {
        id: "runtime-grant-" + action + "-egress",
        state: "active",
        context_scope: ["wake.reference", "event.metadata"],
        tool_scope: ["wake.status.read", "event.metadata.read"],
      },
    };
    const consent = {
      task_id: session.id,
      session_grant_id: session.grant.id,
      packet_sha256: "a".repeat(64),
      grant: { id: "egress-grant-" + action, status: "granted" },
    };
    const guard = new lifecycle.TaskContextEgressLifecycleGuard(session.id, session.grant.id);
    const target = new EventTarget();
    const order = [];
    const revoked = [];
    let invalidation;
    target.addEventListener(lifecycle.TASK_CONTEXT_EGRESS_RUNTIME_INVALIDATION_EVENT, (event) => {
      order.push("f11-invalidation-event");
      assert.deepEqual(event.detail, {
        task_id: session.id,
        session_grant_id: session.grant.id,
        action,
      });
      invalidation = egress.invalidateTaskContextEgressRuntimeBinding(
        event.detail,
        guard,
        { key: "exact-synthetic-binding", value: consent },
        async (grantID) => {
          order.push("f11-revoke-request");
          revoked.push(grantID);
        },
      );
    }, { once: true });

    const fakeFetch = async (path, init = {}) => {
      order.push("runtime-route");
      assert.equal(guard.isInvalidated(), true, "F11 must become unusable before the runtime route dispatches");
      if (action === "cancel") {
        assert.match(String(path), /\/sessions\/session-synthetic-cancel-egress\/cancel$/);
        assert.equal(init.body, undefined);
        return new Response(JSON.stringify({
          ...session,
          state: "cancelled",
          persistence_revision: 6,
          grant: { ...session.grant, state: "revoked" },
        }), { status: 200 });
      }
      assert.match(String(path), /\/sessions\/session-synthetic-revoke-egress\/revoke$/);
      assert.deepEqual(JSON.parse(init.body), { grant_id: session.grant.id });
      return new Response(JSON.stringify({
        ...session,
        grant: { ...session.grant, state: "revoked" },
      }), { status: 200 });
    };
    const performRoute = () => action === "cancel"
      ? runtime.postRuntimeCancellationAndReadback(session, fakeFetch)
      : runtime.postRuntimeSessionAction(session, action, fakeFetch);
    const actionResult = await runtime.runRuntimeActionWithTaskContextInvalidation(session, action, performRoute, target);
    assert.equal(action === "cancel" ? actionResult.status : actionResult.grant.state, action === "cancel" ? "confirmed" : "revoked");
    assert.deepEqual(await invalidation, {
      taskID: session.id,
      runtimeGrantID: session.grant.id,
      egressGrantID: consent.grant.id,
      packetSHA256: consent.packet_sha256,
      reason: action,
      status: "revoked",
    });
    assert.deepEqual(revoked, [consent.grant.id]);
    assert.deepEqual(order, ["f11-invalidation-event", "f11-revoke-request", "runtime-route"]);

    const lateResponse = deferred();
    let retained;
    const late = lateResponse.promise.then((result) => {
      if (egress.taskContextEgressLifecycleAllowsResponse(guard, 9, 9, "exact-synthetic-binding", "exact-synthetic-binding")) {
        retained = result;
      }
      return result;
    });
    const syntheticAdapterResult = { status: "review_only", detail: "synthetic late proposal" };
    lateResponse.resolve(syntheticAdapterResult);
    assert.equal(await late, syntheticAdapterResult, "the fake adapter produced its already-pending result");
    assert.equal(retained, undefined, "revoked/cancelled session state cannot retain the late F11 response");
    assert.equal(guard.mayAcceptResponse(9, 9, "exact-synthetic-binding", "exact-synthetic-binding"), false);
  }
});
