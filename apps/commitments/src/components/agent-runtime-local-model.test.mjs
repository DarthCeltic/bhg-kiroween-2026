import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let moduleUnderTest;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  moduleUnderTest = await vite.ssrLoadModule("/src/components/AgentRuntimePanel.tsx");
});

after(async () => {
  await vite?.close();
});

const session = {
  id: "session-synthetic-local-model",
  wake_id: "wake-synthetic-local-model",
  event_id: "event-synthetic-local-model",
  agent_id: "event-triage",
  state: "running",
  step: 0,
  context_scope: ["wake.reference", "event.metadata"],
  tool_scope: ["event.metadata.read", "local.model.propose", "wake.status.read"],
  grant: { id: "runtime-grant-synthetic", state: "active" },
};

const model = { name: "qwen3:4b", digest: "a".repeat(64), size_bytes: 4096 };
const packet = {
  schema: "bhg.agent-runtime.context.v1",
  session_id: session.id,
  wake_id: session.wake_id,
  event_id: session.event_id,
  agent_id: session.agent_id,
  step: 1,
  context_scope: [...session.context_scope],
  tool_scope: [...session.tool_scope],
  event_kind: "email.message.received",
  event_source: "synthetic.email",
  payload_sha256: "b".repeat(64),
};
const packetJSON = JSON.stringify(packet);
const review = {
  preview: {
    packet,
    packet_json: packetJSON,
    packet_sha256: "c".repeat(64),
    packet_bytes: new TextEncoder().encode(packetJSON).length,
    purpose: "propose_untrusted_agent_runtime_observation",
    destination: "http://127.0.0.1:11434",
  },
  model,
};
const grant = {
  id: "local-model-grant-synthetic",
  source_id: "agent-runtime:opaque-synthetic-binding",
  source_sha256: review.preview.packet_sha256,
  model_name: model.name,
  model_digest: model.digest,
  destination: review.preview.destination,
  purpose: review.preview.purpose,
  granted_at: "2026-11-04T12:00:00.000Z",
  expires_at: "2026-11-04T12:05:00.000Z",
  status: "granted",
};
const proposal = {
  status: "untrusted_proposal",
  session_id: session.id,
  wake_id: session.wake_id,
  event_id: session.event_id,
  packet_sha256: review.preview.packet_sha256,
  model_name: model.name,
  model_digest: model.digest,
  purpose: review.preview.purpose,
  destination: review.preview.destination,
  text: "<script>untrusted synthetic text</script>",
  proposed_at: "2026-11-04T12:00:30.000Z",
};

function responseJSON(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

test("local proposal requires the exact event metadata and local proposal scopes", () => {
  assert.equal(moduleUnderTest.sessionCanProposeLocalModel(session), true);
  assert.equal(moduleUnderTest.sessionCanProposeLocalModel({ ...session, state: "paused" }), false);
  assert.equal(moduleUnderTest.sessionCanProposeLocalModel({ ...session, context_scope: ["wake.reference"] }), false);
  assert.equal(moduleUnderTest.sessionCanProposeLocalModel({ ...session, tool_scope: ["event.metadata.read"] }), false);
  assert.equal(moduleUnderTest.sessionCanProposeLocalModel({ ...session, grant: { id: "", state: "revoked" } }), false);
  assert.equal(moduleUnderTest.localModelSelectionLocked({ status: "granted", grant }), true);
  assert.equal(moduleUnderTest.localModelSelectionLocked({ status: "proposing", grant }), true);
  assert.equal(moduleUnderTest.localModelSelectionLocked({ status: "revoking", grant }), true);
  assert.equal(moduleUnderTest.localModelSelectionLocked({ status: "revoked", grant: { ...grant, status: "revoked" } }), false);
  assert.equal(moduleUnderTest.localModelSelectionLocked({ status: "proposal", grant: { ...grant, status: "consumed" } }), false);
  assert.equal(moduleUnderTest.localModelGrantMatchesReview(grant, review, model), true);
  assert.equal(moduleUnderTest.localModelGrantMatchesReview(grant, review, { ...model, digest: "d".repeat(64) }), false);
  assert.equal(moduleUnderTest.localModelGrantReady(true, false, true, false), false);
  assert.equal(moduleUnderTest.localModelGrantReady(true, true, false, false), false);
  assert.equal(moduleUnderTest.localModelGrantReady(true, true, true, false), true);
  assert.equal(moduleUnderTest.isExactMetadataOnlyReview(session, review, model), true);

  const withBody = { ...review, preview: { ...review.preview, packet: { ...packet, body: "SYNTHETIC BODY MUST NOT REACH MODEL" }, packet_json: JSON.stringify({ ...packet, body: "SYNTHETIC BODY MUST NOT REACH MODEL" }) } };
  withBody.preview.packet_bytes = new TextEncoder().encode(withBody.preview.packet_json).length;
  assert.equal(moduleUnderTest.isExactMetadataOnlyReview(session, withBody, model), false);
  assert.equal(moduleUnderTest.isExactMetadataOnlyReview(session, review, { ...model, digest: "d".repeat(64) }), false);
});

test("model scan is an explicit metadata-only same-origin read and excludes cloud tags", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (path, init) => {
    calls.push({ path: String(path), init });
    return responseJSON({
      runtime: "ollama-local",
      available: true,
      models: [model, { ...model, name: "hosted:cloud" }, { ...model, digest: "invalid" }],
    });
  };
  try {
    const catalog = await moduleUnderTest.scanAgentRuntimeLocalModels();
    assert.equal(calls.length, 1);
    assert.equal(calls[0].path, "/api/v1/models");
    assert.equal(calls[0].init.credentials, "same-origin");
    assert.deepEqual(catalog.models.map(({ name }) => name), [model.name]);
  } finally {
    globalThis.fetch = priorFetch;
  }
});

test("preview, grant, fresh proposal, and revoke use separate exact API requests", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  const replies = [review, { grant, preview: review.preview, model }, proposal, { ...grant, status: "revoked" }];
  globalThis.fetch = async (path, init) => {
    calls.push({ path: String(path), init, body: init.body ? JSON.parse(init.body) : undefined });
    return responseJSON(replies[calls.length - 1], calls.length === 2 ? 201 : 200);
  };
  try {
    await assert.rejects(moduleUnderTest.postAgentRuntimeLocalModelGrant(session, review, model, false), /Review and confirm/);
    await assert.rejects(moduleUnderTest.postAgentRuntimeLocalModelProposal(session, review, grant, model, false), /fresh confirmation/);
    assert.equal(calls.length, 0, "missing confirmation must not send a request");

    await moduleUnderTest.postAgentRuntimeLocalModelPreview(session, model);
    await moduleUnderTest.postAgentRuntimeLocalModelGrant(session, review, model, true);
    await moduleUnderTest.postAgentRuntimeLocalModelProposal(session, review, grant, model, true);
    await moduleUnderTest.postAgentRuntimeLocalModelGrantRevoke(session, grant);

    assert.deepEqual(calls.map(({ path }) => path), [
      `/api/v1/agent-runtime/sessions/${session.id}/local-model-preview`,
      `/api/v1/agent-runtime/sessions/${session.id}/local-model-grants`,
      `/api/v1/agent-runtime/sessions/${session.id}/local-model-proposals`,
      `/api/v1/agent-runtime/sessions/${session.id}/local-model-grants/${grant.id}/revoke`,
    ]);
    assert.deepEqual(calls.map(({ body }) => body), [
      { session_grant_id: session.grant.id, model_name: model.name, model_digest: model.digest },
      {
        session_grant_id: session.grant.id,
        model_name: model.name,
        model_digest: model.digest,
        packet_sha256: review.preview.packet_sha256,
        destination: review.preview.destination,
        purpose: review.preview.purpose,
        confirm_exact_packet: true,
      },
      {
        session_grant_id: session.grant.id,
        inference_grant_id: grant.id,
        model_name: model.name,
        model_digest: model.digest,
        packet_sha256: review.preview.packet_sha256,
        destination: review.preview.destination,
        purpose: review.preview.purpose,
        confirm_exact_action: true,
      },
      { session_grant_id: session.grant.id },
    ]);
    for (const call of calls) {
      assert.equal(call.init.method, "POST");
      assert.equal(call.init.credentials, "same-origin");
      assert.equal(call.init.headers["Content-Type"], "application/json");
    }
  } finally {
    globalThis.fetch = priorFetch;
  }
});

test("review UI displays the exact metadata packet and labels model output as untrusted and ephemeral", () => {
  const markup = renderToStaticMarkup(createElement(moduleUnderTest.AgentRuntimeLocalModelReceipt, { review, proposal }));
  for (const value of [model.name, model.digest, review.preview.destination, review.preview.packet_sha256, packet.event_id, packet.payload_sha256]) {
    assert.ok(markup.includes(value), `expected reviewed metadata ${value} to be visible`);
  }
  assert.match(markup, /Inspect exact metadata-only packet/);
  assert.match(markup, /Untrusted local model proposal \| ephemeral \| not accepted/);
  assert.match(markup, /not stored or restored after restart/);
  assert.match(markup, /&lt;script&gt;untrusted synthetic text&lt;\/script&gt;/);
  assert.equal(markup.includes("SYNTHETIC PRIVATE BODY"), false);
  assert.equal(markup.includes("subject"), false);
  assert.equal(markup.includes("external_id"), false);
});

test("runtime UI explains scope requirements and leaves local model discovery owner-triggered", () => {
  const sessionMarkup = renderToStaticMarkup(createElement(moduleUnderTest.AgentRuntimeLocalProposalControls, { session }));
  assert.match(sessionMarkup, /Scan installed local models/);
  assert.match(sessionMarkup, /separate one-use grant/);
  assert.match(sessionMarkup, /untrusted, response-only/);
  assert.equal(sessionMarkup.includes("SYNTHETIC BODY MUST NOT REACH MODEL"), false);

  const queueMarkup = renderToStaticMarkup(createElement(moduleUnderTest.AgentRuntimePanel, { wakes: [] }));
  assert.match(queueMarkup, /Allow one separate local model proposal/);
  assert.match(queueMarkup, /event.metadata.read/);
  assert.match(queueMarkup, /not F13-qualified product guarantees/);
  assert.match(queueMarkup, /not restored after restart/);
});
