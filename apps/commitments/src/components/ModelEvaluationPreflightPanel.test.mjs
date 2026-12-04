import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panelModule;
let corpusDigest;
let oraclePacketDigest;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/src/components/ModelEvaluationPreflightPanel.tsx");
  const corpusModule = await vite.ssrLoadModule("/src/generated/modelOracleCorpus.ts");
  corpusDigest = corpusModule.V3_MODEL_ORACLE_CORPUS_SHA256;
  oraclePacketDigest = corpusModule.V3_MODEL_ORACLE_PACKET_SHA256;
});

after(async () => { await vite?.close(); });

const model = { name: "qwen3.5:9b", digest: "a".repeat(64) };
const corpusVersion = "synthetic-contract-proposals-v3-candidate";

function preflight(overrides = {}) {
  return {
    scope: "read_only_metadata_only",
    inference_attempted: false,
    qualification_status: "NOT_QUALIFIED",
    dataset: { classification: "synthetic_only", version: corpusVersion, sha256: corpusDigest, total_cases: 52 },
    oracle_sha256: oraclePacketDigest,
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

function runPlan(overrides = {}) {
  return {
    model_name: model.name,
    model_digest: model.digest,
    corpus_version: corpusVersion,
    corpus_sha256: corpusDigest,
    oracle_sha256: oraclePacketDigest,
    acceptance_policy: "bhg.local-model-acceptance.v1",
    full_suite_repetitions: 3,
    cold_warm_pairs: 3,
    resource_samples: { gpu: true, system_ram: true, runtime_process_memory: true },
    ...overrides,
  };
}

function adoption(overrides = {}) {
  return {
    state: "adopted",
    corpus_version: corpusVersion,
    corpus_sha256: corpusDigest,
    oracle_sha256: oraclePacketDigest,
    acceptance_policy: "bhg.local-model-acceptance.v1",
    reviewed_cases: 52,
    owner_session_sha256: "e".repeat(64),
    owner_verified: true,
    receipt_id: "synthetic-owner-decision-001",
    receipt_sha256: "d".repeat(64),
    ...overrides,
  };
}

function unadoptedStatus() {
  return { state: "unadopted", corpus_version: corpusVersion, corpus_sha256: corpusDigest, oracle_sha256: oraclePacketDigest,
    acceptance_policy: "bhg.local-model-acceptance.v1",
    reviewed_cases: 0, owner_session_sha256: "", owner_verified: false, receipt_id: "", receipt_sha256: "" };
}

function sha256(value) { return createHash("sha256").update(value).digest("hex"); }

function adoptionChallenge(overrides = {}) {
  const payload = { decision: "adopted", confirm_exact_review: true };
  const evidence = {
    corpus_version: corpusVersion,
    corpus_sha256: corpusDigest,
    oracle_sha256: oraclePacketDigest,
    acceptance_policy: "bhg.local-model-acceptance.v1",
    reviewed_cases: 52,
    owner_session_sha256: "e".repeat(64),
  };
  const payloadSHA = sha256(JSON.stringify(payload));
  const evidenceSHA = sha256(JSON.stringify(evidence));
  const action = {
    action_id: `model-oracle-adoption:${payloadSHA}:${evidenceSHA}`,
    operation: "model.oracle_adoption.adopted",
    account_identity: "bhg-local:model-evaluation-oracle",
    payload_sha256: payloadSHA,
    evidence_sha256: evidenceSHA,
    policy_id: "bhg.model-oracle-adoption.v2",
    policy_version: 2,
  };
  return {
    ceremony_id: "synthetic-ceremony-001",
    action,
    action_sha256: sha256(`BHG-OWNER-ACTION-V1\n${JSON.stringify(action)}`),
    options: { publicKey: { challenge: "c3ludGhldGljLWNoYWxsZW5nZQ", rpId: "localhost", userVerification: "required" } },
    payload,
    evidence,
    expires_at: new Date(Date.now() + 60_000).toISOString(),
    ...overrides,
  };
}

function retainedJob(overrides = {}) {
  return {
    id: "eval-synthetic-001",
    status: "completed",
    qualification_status: "exploratory_only",
    provider_writes_enabled: false,
    assertions_created: false,
    updated_at: "2026-11-08T12:00:00Z",
    acceptance_policy: "bhg.local-model-acceptance.v1",
    model,
    dataset: { classification: "synthetic_only", version: corpusVersion, sha256: corpusDigest, total_cases: 52 },
    evaluation: { model, protocol: "controlled_cold_warm_v1", cases: Array.from({ length: 52 }, () => ({})),
      summary: { runs: 52, passed: 29, failed: 23, errors: 0, expected_facts: 51, matched_facts: 29, unexpected_candidates: 7 } },
    ...overrides,
  };
}

test("retained benchmark read is GET-only and never trusts an error body", async () => {
  const calls = [];
  const jobs = await panelModule.readRetainedModelEvaluationJobs(async (input, init) => {
    calls.push([String(input), init]);
    return Response.json([retainedJob()]);
  });
  assert.equal(jobs.length, 1);
  assert.deepEqual(calls.map(([path, init]) => [path, init.method, init.cache]), [["/api/v1/models/evaluations", "GET", "no-store"]]);
  await assert.rejects(panelModule.readRetainedModelEvaluationJobs(async () =>
    Response.json({ error: "private model output must stay hidden" }, { status: 503 })), /could not be verified/);
  await assert.rejects(panelModule.readRetainedModelEvaluationJobs(async () => Response.json({ jobs: [] })), /unsafe shape/);
});

test("selected digest and pinned corpus bind exploratory session evidence; absent and stale reports fail closed", () => {
  const exact = panelModule.reviewRetainedModelEvaluationEvidence(model, [retainedJob()]);
  assert.equal(exact.state, "exploratory");
  assert.match(exact.reason, /does not bind the oracle packet digest/);
  assert.equal(exact.job.id, "eval-synthetic-001");
  assert.equal(panelModule.reviewRetainedModelEvaluationEvidence(model, []).state, "absent");
  assert.equal(panelModule.reviewRetainedModelEvaluationEvidence(model, [retainedJob({ model: { ...model, digest: "b".repeat(64) } })]).state, "stale");
  for (const changed of [
    { dataset: { ...retainedJob().dataset, sha256: "b".repeat(64) } },
    { acceptance_policy: "old-policy" },
    { provider_writes_enabled: true },
    { assertions_created: true },
  ]) {
    const review = panelModule.reviewRetainedModelEvaluationEvidence(model, [retainedJob(changed)]);
    assert.equal(review.state, "stale");
    assert.equal(review.job, null);
  }
  for (const changed of [
    { status: "failed" },
    { status: "cancelled" },
    { status: "running" },
    { evaluation: undefined },
    { evaluation: { ...retainedJob().evaluation, model: { ...model, digest: "b".repeat(64) } } },
    { evaluation: { ...retainedJob().evaluation, cases: [] } },
  ]) {
    const review = panelModule.reviewRetainedModelEvaluationEvidence(model, [retainedJob(changed)]);
    assert.equal(review.state, "incomplete");
    assert.equal(review.job, null);
  }
  const latestFailed = panelModule.reviewRetainedModelEvaluationEvidence(model, [
    retainedJob(), retainedJob({ id: "eval-synthetic-002", status: "failed", updated_at: "2026-11-08T13:00:00Z" }),
  ]);
  assert.equal(latestFailed.state, "incomplete", "a newer failed attempt cannot display the old completed run as current evidence");
});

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
  await assert.rejects(
    panelModule.readModelEvaluationPreflight(model.name, model.digest, async () =>
      new Response(JSON.stringify(preflight({ dataset: { classification: "synthetic_only", version: corpusVersion, sha256: "b".repeat(64), total_cases: 52 } })), { status: 200 })),
    /mismatched model identity/,
  );
  await assert.rejects(
    panelModule.readModelEvaluationPreflight(model.name, model.digest, async () =>
      new Response(JSON.stringify(preflight({ oracle_sha256: "e".repeat(64) })), { status: 200 })),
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

test("oracle adoption status is an owner-protected no-store read and rejects stale service records", async () => {
  let request;
  const status = await panelModule.readModelOracleAdoptionStatus(async (input, init) => {
    request = { input: String(input), init };
    return Response.json(adoption());
  });
  assert.equal(request.input, "/api/v1/models/evaluations/oracle-adoption");
  assert.equal(request.init.method, "GET");
  assert.equal(request.init.credentials, "same-origin");
  assert.equal(request.init.cache, "no-store");
  assert.equal(status.state, "adopted");
  assert.deepEqual(await panelModule.readModelOracleAdoptionStatus(async () => Response.json(unadoptedStatus())), unadoptedStatus());
  await assert.rejects(panelModule.readModelOracleAdoptionStatus(async () =>
    Response.json(adoption({ oracle_sha256: "e".repeat(64) }))), /did not match the pinned corpus and oracle/);
  await assert.rejects(panelModule.readModelOracleAdoptionStatus(async () =>
    Response.json({ ...adoption(), owner_verified: false })), /did not match the pinned corpus and oracle/);
  const { owner_session_sha256: _ownerSession, ...missingSessionBinding } = adoption();
  await assert.rejects(panelModule.readModelOracleAdoptionStatus(async () =>
    Response.json(missingSessionBinding)), /did not match the pinned corpus and oracle/);
  await assert.rejects(panelModule.readModelOracleAdoptionStatus(async () =>
    Response.json(adoption({ owner_session_sha256: "not-a-digest" }))), /did not match the pinned corpus and oracle/);
  await assert.rejects(panelModule.readModelOracleAdoptionStatus(async () =>
    Response.json({ private_receipt: "must-not-be-read" }, { status: 503 })), /could not be verified/);
});

test("oracle adoption options bind a fresh exact owner action and cancellation/readback are explicit", async () => {
  const challenge = adoptionChallenge();
  const calls = [];
  const result = await panelModule.beginModelOracleAdoption(async (input, init) => {
    calls.push({ input: String(input), init });
    return Response.json(challenge, { status: 201 });
  });
  assert.equal(result.ceremony_id, challenge.ceremony_id);
  assert.equal(calls[0].input, "/api/v1/models/evaluations/oracle-adoption/options");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { decision: "adopted", reviewed_cases: 52, confirm_exact_review: true });
  await assert.rejects(panelModule.beginModelOracleAdoption(async () => Response.json({
    ...challenge, action: { ...challenge.action, payload_sha256: "f".repeat(64) },
  })), /did not bind the exact current corpus/);
  await assert.rejects(panelModule.beginModelOracleAdoption(async () => Response.json({
    ...adoptionChallenge({ expires_at: new Date(Date.now() - 1_000).toISOString() }),
  })), /did not bind the exact current corpus/);

  let cancelCall;
  await panelModule.cancelModelOracleAdoption(challenge, async (input, init) => {
    cancelCall = { input: String(input), init };
    return new Response(null, { status: 204 });
  });
  assert.equal(cancelCall.input, "/api/v1/models/evaluations/oracle-adoption/cancel");
  assert.equal(cancelCall.init.method, "POST");
  assert.equal(cancelCall.init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(cancelCall.init.body), {
    ceremony_id: challenge.ceremony_id, decision: "adopted", reviewed_cases: 52, confirm_exact_review: true,
  });
});

test("model-oracle owner errors keep certificate refusal, cancellation, and uncertain completion distinct", () => {
  const certificate = new Error("BHG Windows security handoff failed: NotAllowedError: WebAuthn is not supported on sites with TLS certificate errors.");
  certificate.name = "NotAllowedError";
  const certificateMessage = panelModule.modelOracleAdoptionFailureMessage(certificate, false);
  assert.match(certificateMessage, /BHG origin has a TLS certificate error/);
  assert.match(certificateMessage, /No assertion was sent, no model-oracle adoption was recorded, and no model evaluation started/);
  assert.doesNotMatch(certificateMessage, /Owner confirmation was canceled or timed out/);

  const cancellation = new Error("BHG Windows security handoff failed: AbortError: The owner canceled the prompt.");
  cancellation.name = "AbortError";
  const cancellationMessage = panelModule.modelOracleAdoptionFailureMessage(cancellation, false);
  assert.match(cancellationMessage, /Owner confirmation was canceled or timed out/);
  assert.match(cancellationMessage, /No model-oracle adoption was confirmed and no model evaluation started/);
  assert.doesNotMatch(cancellationMessage, /TLS certificate error/);

  const unrelated = new Error("BHG Windows security handoff failed: SecurityError: authenticator unavailable.");
  unrelated.name = "SecurityError";
  const unrelatedMessage = panelModule.modelOracleAdoptionFailureMessage(unrelated, false);
  assert.match(unrelatedMessage, /SecurityError: authenticator unavailable/);
  assert.doesNotMatch(unrelatedMessage, /certificate error|Owner confirmation was canceled or timed out/i);

  const uncertainCompletion = panelModule.modelOracleAdoptionFailureMessage(new Error("The protected adoption response could not be verified."), true);
  assert.match(uncertainCompletion, /protected adoption response could not be verified/);
  assert.match(uncertainCompletion, /Refresh protected status before preparing another action; no retry was sent/);
  assert.doesNotMatch(uncertainCompletion, /old challenge was canceled|no adoption retry was sent/i);
});

test("oracle adoption completion accepts only a receipt matching the challenged owner-session expectation", async () => {
  const challenge = adoptionChallenge();
  const assertion = { id: "synthetic-credential", rawId: "c3ludGhldGlj", type: "public-key" };
  let completionCall;
  const receipt = adoption({ owner_session_sha256: challenge.evidence.owner_session_sha256 });
  const completed = await panelModule.completeModelOracleAdoption(challenge, assertion, async (input, init) => {
    completionCall = { input: String(input), init };
    return Response.json(receipt, { status: 201 });
  });
  assert.equal(completed.receipt_id, receipt.receipt_id);
  assert.equal(completionCall.input, "/api/v1/models/evaluations/oracle-adoption/complete");
  assert.deepEqual(JSON.parse(completionCall.init.body), {
    ceremony_id: challenge.ceremony_id, assertion, decision: "adopted", reviewed_cases: 52, confirm_exact_review: true,
  });
  await assert.rejects(panelModule.completeModelOracleAdoption(challenge, assertion, async () =>
    Response.json(adoption({ owner_session_sha256: "f".repeat(64) }), { status: 201 })),
  /did not match the exact challenged corpus, oracle, and session binding/);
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
  assert.match(html, /Exploratory resource sampling is optional during a separately requested evaluation/);
  assert.match(html, /aggregate host metrics, not measurements attributed to this model/);
  assert.match(html, /Controlled run readiness: blocked/);
  assert.match(html, /Independent owner adoption/);
  assert.match(html, new RegExp(model.digest));
  assert.match(html, /Selected model request:/);
  assert.match(html, /Service-owned oracle adoption: checking protected service state/);
  assert.match(html, /Durable oracle adoption/);
  assert.match(html, /I reviewed every source, expected fact or abstention, category, and quote/);
  assert.match(html, /exact hashes shown/);
  assert.match(html, /explicitly choose to adopt it/);
  assert.match(html, /Prepare exact adoption challenge/);
  assert.match(html, /Checking protected adoption status…/);
  assert.match(html, /Renderer claims are not used/);
  assert.match(html, /synthetic-contract-proposals-v3-candidate/);
  assert.match(html, /52 cases/);
  assert.match(html, /three full-suite repetitions, three cold\/warm pairs/);
  assert.match(html, new RegExp(corpusDigest));
  assert.match(html, new RegExp(oraclePacketDigest));
  assert.match(html, /Requested run plan: unavailable/);
  assert.match(html, /Retained benchmark status: no verified run evidence/);
  assert.match(html, /Reports remain only in this core session until downloaded/);
  assert.match(html, /Refresh retained reports/);
  assert.match(html, /One-use local proposal grant · review only/);
  assert.match(html, /src-dream-synthetic-001/);
  assert.match(html, /f59c2f5ec4190c3830d4cb11fc521b81c0db6106c598489f3b223ca2dd8abf0f/);
  assert.match(html, /qwen3\.5:9b-q4_K_M/);
  assert.match(html, /56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90/);
  assert.match(html, /propose_source_grounded_terms/);
  assert.match(html, /five-minute lifetime, one inference use/);
  assert.match(html, /<button[^>]*disabled=""[^>]*>Create one-use grant · owner decision required/);
});

test("renderer adoption claims do not enable the mounted surface", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.ModelEvaluationPreflightPanel, {
    model, plan: runPlan(), adoption: adoption(),
  }));
  assert.match(html, /untrusted renderer receipt claim was ignored/);
  assert.match(html, /Controlled run readiness: blocked/);
  assert.doesNotMatch(html, /exact handoff ready|Run approved evaluation samples/);
});

test("requested reproducibility plan shows exact supplied digests, repeat counts and sample gaps without enabling a run", () => {
  const exact = renderToStaticMarkup(React.createElement(panelModule.ModelEvaluationPreflightPanel, {
    model, plan: runPlan(), adoption: null,
  }));
  assert.match(exact, /Requested synthetic evaluation plan/);
  assert.match(exact, /matches selected digest/);
  assert.match(exact, /matches pinned 52-case corpus/);
  assert.match(exact, /matches pinned oracle packet/);
  assert.match(exact, /3 full-suite runs and 3 cold\/warm pairs/);
  assert.match(exact, /GPU yes, system RAM yes, runtime process memory yes/);
  assert.match(exact, /Owner adoption and a current loaded-model preflight are still separate gates/);
  assert.match(exact, /Controlled run readiness: blocked/);
  assert.doesNotMatch(exact, /Run approved evaluation samples|exact handoff ready/);

  const otherModel = "b".repeat(64);
  const otherCorpus = "c".repeat(64);
  const otherOracle = "e".repeat(64);
  const changed = renderToStaticMarkup(React.createElement(panelModule.ModelEvaluationPreflightPanel, {
    model,
    plan: runPlan({ model_digest: otherModel, corpus_sha256: otherCorpus, oracle_sha256: otherOracle,
      full_suite_repetitions: 1, cold_warm_pairs: 2,
      resource_samples: { gpu: false, system_ram: true, runtime_process_memory: false } }),
    adoption: adoption(),
  }));
  for (const value of [otherModel, otherCorpus, otherOracle]) assert.match(changed, new RegExp(value));
  assert.match(changed, /differs from selected model; handoff blocked/);
  assert.match(changed, /differs from pinned corpus; handoff blocked/);
  assert.match(changed, /differs from pinned oracle packet; handoff blocked/);
  assert.match(changed, /1 full-suite runs and 2 cold\/warm pairs: repeat plan incomplete; handoff blocked/);
  assert.match(changed, /GPU no, system RAM yes, runtime process memory no: sample plan incomplete; handoff blocked/);
  assert.match(changed, /Controlled run readiness: blocked/);
  assert.doesNotMatch(changed, /Plan fields match the pinned review requirements|exact handoff ready/);

  const extraField = renderToStaticMarkup(React.createElement(panelModule.ModelEvaluationPreflightPanel, {
    model, plan: runPlan({ unreviewed_effect: "synthetic-only" }), adoption: adoption(),
  }));
  assert.match(extraField, /Requested plan has missing or unreviewed fields; handoff blocked/);
  assert.doesNotMatch(extraField, /Plan fields match the pinned review requirements|exact handoff ready/);
});

test("run handoff stays blocked without exact corpus and oracle adoption", () => {
  const readyMetadata = preflight({ resident: true, blockers: [] });
  const missing = panelModule.assessModelEvaluationRunReadiness(model, readyMetadata, runPlan(), null);
  const unadopted = panelModule.assessModelEvaluationRunReadiness(model, readyMetadata, runPlan(), { state: "unadopted" });
  assert.equal(missing.ready, false);
  assert.equal(unadopted.ready, false);
  assert.match(unadopted.reason, /owner adoption/);
  const calls = [];
  panelModule.notifyModelEvaluationRunReadiness(unadopted, (...args) => calls.push(args));
  assert.deepEqual(calls, [[false, null]]);
});

test("exact synthetic adoption and required repetition/resource plan emits only a bounded ready handoff", () => {
  const readyMetadata = preflight({ resident: true, blockers: [] });
  const plan = runPlan();
  const receipt = adoption();
  const readiness = panelModule.assessModelEvaluationRunReadiness(model, readyMetadata, plan, receipt);
  assert.equal(readiness.ready, true);
  assert.deepEqual(readiness.binding, {
    ...plan, adoption_receipt_id: receipt.receipt_id, adoption_receipt_sha256: receipt.receipt_sha256,
    adoption_owner_session_sha256: receipt.owner_session_sha256,
  });
  assert.match(readiness.reason, /does not qualify the model/);
  const calls = [];
  panelModule.notifyModelEvaluationRunReadiness(readiness, (...args) => calls.push(args));
  panelModule.notifyModelEvaluationRunReadiness(
    panelModule.assessModelEvaluationRunReadiness(model, readyMetadata, plan, null),
    (...args) => calls.push(args),
  );
  assert.deepEqual(calls, [[true, readiness.binding], [false, null]], "withdrawn adoption immediately revokes the handoff");
});

test("changed model, corpus, oracle, receipt, repetitions, or resource requests revoke run readiness", () => {
  const readyMetadata = preflight({ resident: true, blockers: [] });
  const cases = [
    ["changed selected model", { ...model, digest: "e".repeat(64) }, readyMetadata, runPlan(), adoption()],
    ["changed installed digest", model, preflight({ resident: true, blockers: [], installed_model_digest: "e".repeat(64) }), runPlan(), adoption()],
    ["changed corpus", model, readyMetadata, runPlan({ corpus_sha256: "e".repeat(64) }), adoption()],
    ["changed oracle", model, readyMetadata, runPlan({ oracle_sha256: "e".repeat(64) }), adoption()],
    ["self-consistent but unpinned oracle", model, readyMetadata, runPlan({ oracle_sha256: "e".repeat(64) }), adoption({ oracle_sha256: "e".repeat(64) })],
    ["changed adoption corpus", model, readyMetadata, runPlan(), adoption({ corpus_sha256: "e".repeat(64) })],
    ["changed adoption oracle", model, readyMetadata, runPlan(), adoption({ oracle_sha256: "e".repeat(64) })],
    ["missing receipt digest", model, readyMetadata, runPlan(), adoption({ receipt_sha256: "bad" })],
    ["unverified receipt", model, readyMetadata, runPlan(), adoption({ owner_verified: false })],
    ["missing receipt ID", model, readyMetadata, runPlan(), adoption({ receipt_id: "" })],
    ["receipt ID with internal whitespace", model, readyMetadata, runPlan(), adoption({ receipt_id: "synthetic receipt" })],
    ["receipt ID with leading whitespace", model, readyMetadata, runPlan(), adoption({ receipt_id: " synthetic" })],
    ["receipt ID with newline", model, readyMetadata, runPlan(), adoption({ receipt_id: "synthetic\nreceipt" })],
    ["receipt ID with control byte", model, readyMetadata, runPlan(), adoption({ receipt_id: "synthetic\u0000receipt" })],
    ["receipt ID with non-ASCII character", model, readyMetadata, runPlan(), adoption({ receipt_id: "synthetic-é" })],
    ["receipt ID over 128 bytes", model, readyMetadata, runPlan(), adoption({ receipt_id: "x".repeat(129) })],
    ["partial owner review", model, readyMetadata, runPlan(), adoption({ reviewed_cases: 51 })],
    ["one repetition", model, readyMetadata, runPlan({ full_suite_repetitions: 1 }), adoption()],
    ["two cold/warm pairs", model, readyMetadata, runPlan({ cold_warm_pairs: 2 }), adoption()],
    ["missing RAM sample", model, readyMetadata, runPlan({ resource_samples: { gpu: true, system_ram: false, runtime_process_memory: true } }), adoption()],
    ["missing GPU sample", model, readyMetadata, runPlan({ resource_samples: { gpu: false, system_ram: true, runtime_process_memory: true } }), adoption()],
    ["missing runtime-process sample", model, readyMetadata, runPlan({ resource_samples: { gpu: true, system_ram: true, runtime_process_memory: false } }), adoption()],
  ];
  for (const [label, selected, metadata, plan, receipt] of cases) {
    const readiness = panelModule.assessModelEvaluationRunReadiness(selected, metadata, plan, receipt);
    assert.equal(readiness.ready, false, label);
    assert.equal(readiness.binding, null, label);
  }
});
