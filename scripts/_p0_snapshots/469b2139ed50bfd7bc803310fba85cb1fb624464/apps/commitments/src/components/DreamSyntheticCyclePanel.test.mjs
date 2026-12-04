import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createHash } from "node:crypto";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panelModule;
let passportModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/src/components/DreamSyntheticCyclePanel.tsx");
  passportModule = await vite.ssrLoadModule("/src/components/SyntheticPassportContextPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function fixtureProposal(state = "pending_owner_review") {
  return {
    id: "dream-proposal-synthetic-001",
    review_sha256: "c".repeat(64),
    candidate: 'Review whether "Monthly service cap" should remain tracked as "USD 400 per billing month".',
    uncertainty: "Low confidence: this deterministic prompt is based on one synthetic accepted assertion; it does not independently verify that the term is true or current.",
    evidence: {
      fixture_id: "dream-synthetic-agreement-v1",
      source_id: "src-dream-synthetic-001",
      source_filename: "synthetic-dream-agreement.txt",
      source_sha256: "a".repeat(64),
      source_byte_length: 120,
      assertion_id: "ast-dream-synthetic-001",
      assertion_version: 1,
      owner_validation: "accepted_by_owner",
      predicate: "Monthly service cap",
      value: "USD 400 per billing month",
      effective_date: "2026-11-03",
      span_id: "span-dream-synthetic-001",
      start_byte: 20,
      end_byte: 73,
      quote: "The monthly service cap is USD 400 per billing month.",
      recorded_at: "2026-11-03T12:00:00Z",
    },
    state,
    created_at: "2026-11-03T12:00:00Z",
    ...(state === "pending_owner_review" ? {} : { decision_at: "2026-11-03T12:01:00Z" }),
    session_only: true,
    proposal_only: true,
  };
}

const effects = {
  trusted_memory_changed: false,
  policy_changed: false,
  approval_changed: false,
  operation_created: false,
  external_operation_attempted: false,
  model_called: false,
};

const modelEffects = { ...effects, model_called: true };
const sourceText = "SYNTHETIC AGREEMENT\nThe monthly service cap is USD 400 per billing month.\nThis training fixture is not a real agreement.\n";
const sourceDigest = createHash("sha256").update(sourceText).digest("hex");
const model = { name: "qwen2.5:7b", digest: "b".repeat(64), size_bytes: 4_000_000_000 };
const destination = "http://127.0.0.1:11434";
const purpose = "propose_source_grounded_terms";

function goJSONStringify(value) {
  return JSON.stringify(value).replace(/[<>&\u2028\u2029]/g, (character) => ({
    "<": "\\u003c", ">": "\\u003e", "&": "\\u0026", "\u2028": "\\u2028", "\u2029": "\\u2029",
  })[character]);
}

function modelProposalReviewDigest(proposal) {
  return createHash("sha256").update(goJSONStringify({
    id: proposal.id,
    predicate: proposal.predicate,
    value: proposal.value,
    value_check_status: proposal.value_check_status,
    quote: proposal.quote,
    start_byte: proposal.start_byte,
    end_byte: proposal.end_byte,
    source_id: proposal.source_id,
    source_filename: proposal.source_filename,
    source_sha256: proposal.source_sha256,
    source_byte_length: proposal.source_byte_length,
    model_name: proposal.model_name,
    model_digest: proposal.model_digest,
    model_qualification_status: proposal.model_qualification_status,
    created_at: proposal.created_at,
    session_only: proposal.session_only,
    proposal_only: proposal.proposal_only,
  }), "utf8").digest("hex");
}

function localModelProposal(state = "pending_owner_review", patch = {}) {
  const quote = "The monthly service cap is USD 400 per billing month.";
  const start = Buffer.byteLength(sourceText.slice(0, sourceText.indexOf(quote)));
  const proposal = {
    id: "dream-model-proposal-001",
    review_sha256: "d".repeat(64),
    predicate: "Monthly service cap",
    value: "USD 400 per billing month",
    value_check_status: "value_markers_in_source",
    quote,
    start_byte: start,
    end_byte: start + Buffer.byteLength(quote),
    source_id: "src-dream-synthetic-001",
    source_filename: "synthetic-dream-agreement.txt",
    source_sha256: sourceDigest,
    source_byte_length: Buffer.byteLength(sourceText),
    model_name: model.name,
    model_digest: model.digest,
    model_qualification_status: "not_qualified",
    state,
    ...(state === "pending_owner_review" ? {} : { decision_at: "2026-11-04T12:01:00Z" }),
    edit_history: [],
    created_at: "2026-11-04T12:00:00Z",
    session_only: true,
    proposal_only: true,
    ...patch,
  };
  proposal.review_sha256 = modelProposalReviewDigest(proposal);
  return proposal;
}

function reviseLocalModelProposal(proposal, predicate, value, valueCheckStatus = "markers_missing") {
  const revised = {
    ...proposal,
    predicate,
    value,
    value_check_status: valueCheckStatus,
    edit_history: [...(proposal.edit_history ?? [])],
  };
  revised.review_sha256 = modelProposalReviewDigest(revised);
  revised.edit_history.push({
    proposal_id: proposal.id,
    sequence: revised.edit_history.length + 1,
    previous_review_sha256: proposal.review_sha256,
    previous_predicate: proposal.predicate,
    previous_value: proposal.value,
    previous_value_check_status: proposal.value_check_status,
    review_sha256: revised.review_sha256,
    predicate,
    value,
    value_check_status: valueCheckStatus,
    occurred_at: "2026-11-04T12:02:00Z",
    session_only: true,
    proposal_only: true,
  });
  return revised;
}

function measuredCafeRateCounterexample(state = "pending_owner_review") {
  const quote = "[SYNTHETIC] Keep the Café policy at $17 per hour.";
  return localModelProposal(state, {
    id: "dream-model-proposal-measured-cafe-rate",
    predicate: "Suggested wording",
    value: "Maintain the current hourly rate for café staff.",
    value_check_status: "markers_match",
    quote,
    start_byte: 0,
    end_byte: Buffer.byteLength(quote),
    source_id: "src-synthetic-cafe-rate-v1",
    source_filename: "synthetic-cafe-rate.txt",
    source_sha256: "ac816c53068451f340c47e6b872ae444744fd7fb4a118117e6d9013055f047d0",
    source_byte_length: 50,
    model_name: "qwen3.5:9b-q4_K_M",
    model_digest: "56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90",
    state,
  });
}

function previewReply() {
  return {
    fixture_id: "dream-synthetic-agreement-v1",
    source_id: "src-dream-synthetic-001",
    source_filename: "synthetic-dream-agreement.txt",
    source_sha256: sourceDigest,
    source_size_bytes: Buffer.byteLength(sourceText),
    source_text: sourceText,
    model_name: model.name,
    model_digest: model.digest,
    destination: "local Ollama runtime at 127.0.0.1:11434",
    destination_url: destination,
    purpose,
    model_qualification_status: "not_qualified",
    review_only: true,
  };
}

function localGrantReply() {
  const expiresAt = new Date(Date.now() + 4 * 60_000).toISOString();
  return {
    grant: {
      id: "synthetic-one-use-grant",
      source_id: "src-dream-synthetic-001",
      source_sha256: sourceDigest,
      model_name: model.name,
      model_digest: model.digest,
      destination,
      purpose,
      expires_at: expiresAt,
      status: "granted",
    },
    source_id: "src-dream-synthetic-001",
    source_sha256: sourceDigest,
    model_name: model.name,
    model_digest: model.digest,
    destination_url: destination,
    purpose,
    model_qualification_status: "not_qualified",
    review_only: true,
  };
}

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

test("first render states the synthetic and proposal-only boundary before any action", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /DREAM · SYNTHETIC CYCLE/);
  assert.match(html, /built-in synthetic accepted assertion/);
  assert.match(html, /does not read your imported documents, call a model, or contact a provider/);
  assert.match(html, /I understand this is proposal-only synthetic review/);
  assert.match(html, /Accepting records only a proposal decision\./);
  assert.match(html, /Generate synthetic prompt/);
  assert.match(html, /Check installed local models/);
  assert.match(html, /There is no cloud fallback/);
  assert.match(html, /No local model proposal is currently retained/);
});

test("proposal creation requires explicit proposal-only confirmation and displays exact fixture provenance", async () => {
  const calls = [];
  const session = new panelModule.DreamSyntheticCycleSession(async (path, init = {}) => {
    calls.push({ path, init });
    return jsonResponse({ data_boundary: "process_session_only", proposal: fixtureProposal(), effects });
  });

  assert.equal(await session.generate(false), false);
  assert.equal(calls.length, 0, "unconfirmed generation must not call the API");
  assert.match(session.getSnapshot().error, /Confirm proposal-only review/);

  assert.equal(await session.generate(true), true);
  assert.deepEqual(calls.map(({ path, init }) => [path, init.method]), [["/api/v1/dream/synthetic/proposals", "POST"]]);
  assert.deepEqual(JSON.parse(calls[0].init.body), { fixture_id: "dream-synthetic-agreement-v1", confirm_proposal_only: true });
  const snapshot = session.getSnapshot();
  assert.equal(snapshot.proposals.length, 1);
  assert.equal(snapshot.proposals[0].evidence.source_filename, "synthetic-dream-agreement.txt");
  assert.equal(snapshot.proposals[0].evidence.assertion_version, 1);
  assert.equal(snapshot.proposals[0].evidence.quote, "The monthly service cap is USD 400 per billing month.");
  assert.match(snapshot.proposals[0].uncertainty, /Low confidence/);
  assert.equal(panelModule.dreamEffectsAreReadOnly(snapshot.effects), true);
});

test("accept and reject remain explicit proposal decisions and never imply a trusted fact", async () => {
  const calls = [];
  let current = fixtureProposal();
  const session = new panelModule.DreamSyntheticCycleSession(async (path, init = {}) => {
    calls.push({ path, init });
    if (init.method === "POST" && path.endsWith("/decision")) {
      const decision = JSON.parse(init.body).decision;
      current = { ...current, state: decision, decision_at: "2026-11-03T12:01:00Z" };
      return jsonResponse({ data_boundary: "process_session_only", proposal: current, effects });
    }
    return jsonResponse({ data_boundary: "process_session_only", proposal: current, effects });
  });
  assert.equal(await session.generate(true), true);
  assert.equal(await session.decide(current.id, "accepted_as_proposal"), true);
  assert.equal(session.getSnapshot().proposals[0].state, "accepted_as_proposal");
  assert.match(session.getSnapshot().notice, /proposal only.*No trusted memory, policy, approval, operation, or external system changed/);
  assert.equal(await session.decide(current.id, "rejected_as_proposal"), false, "a decided proposal cannot be decided again from stale UI state");
  assert.equal(calls.filter(({ path }) => path.endsWith("/decision")).length, 1);
  assert.deepEqual(JSON.parse(calls.at(-1).init.body), { decision: "accepted_as_proposal", expected_review_sha256: "c".repeat(64) });

  const rejectionSession = new panelModule.DreamSyntheticCycleSession(async (_path, init = {}) => {
    if (init.method === "POST" && String(_path).endsWith("/decision")) {
      const decision = JSON.parse(init.body).decision;
      return jsonResponse({ data_boundary: "process_session_only", proposal: { ...fixtureProposal(), state: decision, decision_at: "2026-11-03T12:02:00Z" }, effects });
    }
    return jsonResponse({ data_boundary: "process_session_only", proposal: fixtureProposal(), effects });
  });
  assert.equal(await rejectionSession.generate(true), true);
  assert.equal(await rejectionSession.decide(fixtureProposal().id, "rejected_as_proposal"), true, rejectionSession.getSnapshot().error);
  assert.equal(rejectionSession.getSnapshot().proposals[0].state, "rejected_as_proposal");
  assert.match(rejectionSession.getSnapshot().notice, /Rejected as a proposal only/);
});

test("stale synthetic evidence decision is refused, refreshed, and requires a fresh owner choice", async () => {
  const calls = [];
  let current = fixtureProposal();
  let decisionPosts = 0;
  let refreshReads = 0;
  const session = new panelModule.DreamSyntheticCycleSession(async (path, init = {}) => {
    calls.push({ path, init });
    if (path.endsWith("/decision")) {
      decisionPosts += 1;
      const request = JSON.parse(init.body);
      if (decisionPosts === 1) {
        current = { ...current, candidate: "Review the changed synthetic assertion version.", review_sha256: "e".repeat(64) };
      }
      if (request.expected_review_sha256 !== current.review_sha256) {
        return jsonResponse({ error: "the proposal review changed; refresh and review the exact current evidence and context before choosing again" }, 409);
      }
      current = { ...current, state: request.decision, decision_at: "2026-11-03T12:03:00Z" };
      return jsonResponse({ data_boundary: "process_session_only", proposal: current, effects });
    }
    if (path.endsWith("/proposals") && init.method === "POST") {
      return jsonResponse({ data_boundary: "process_session_only", proposal: current, effects });
    }
    refreshReads += 1;
    current = { ...current, candidate: "Review the changed synthetic assertion version.", review_sha256: "e".repeat(64) };
    return jsonResponse({ data_boundary: "process_session_only", proposals: [current], effects });
  });

  assert.equal(await session.generate(true), true);
  const oldReview = current.review_sha256;
  assert.equal(await session.decide(current.id, "accepted_as_proposal"), false);
  assert.equal(decisionPosts, 1, "a stale choice is sent once and not automatically repeated");
  assert.equal(refreshReads, 1, "the panel performs one read-only refresh after the stale refusal");
  assert.equal(session.getSnapshot().proposals[0].state, "pending_owner_review");
  assert.equal(session.getSnapshot().proposals[0].review_sha256, "e".repeat(64));
  assert.match(session.getSnapshot().notice, /refused the stale choice and refreshed the current review/);

  assert.equal(await session.decide(current.id, "accepted_as_proposal"), true, session.getSnapshot().error);
  assert.equal(decisionPosts, 2, "a new decision occurs only after the refreshed proposal is reviewed");
  assert.deepEqual(JSON.parse(calls.filter(({ path }) => path.endsWith("/decision"))[0].init.body), {
    decision: "accepted_as_proposal", expected_review_sha256: oldReview,
  });
  assert.deepEqual(JSON.parse(calls.filter(({ path }) => path.endsWith("/decision"))[1].init.body), {
    decision: "accepted_as_proposal", expected_review_sha256: "e".repeat(64),
  });
});

test("failed or write-enabled API responses fail closed and can be retried", async () => {
  let fail = true;
  const session = new panelModule.DreamSyntheticCycleSession(async () => {
    if (fail) return jsonResponse({ error: "same-user process isolation is not qualified" }, 409);
    return jsonResponse({ data_boundary: "process_session_only", proposal: fixtureProposal(), effects });
  });
  assert.equal(await session.generate(true), false);
  assert.match(session.getSnapshot().error, /same-user process isolation/);
  fail = false;
  assert.equal(await session.generate(true), true);
  assert.equal(session.getSnapshot().proposals.length, 1);

  const unsafe = new panelModule.DreamSyntheticCycleSession(async () => jsonResponse({
    data_boundary: "process_session_only",
    proposal: fixtureProposal(),
    effects: { ...effects, trusted_memory_changed: true },
  }));
  assert.equal(await unsafe.generate(true), false);
  assert.match(unsafe.getSnapshot().error, /write-enabled/);
  assert.equal(unsafe.getSnapshot().proposals.length, 0, "write-enabled response must not be rendered");
});

test("Dream local model UI flow binds preview, one-use consent, synthetic inference, and retained review outcomes", async () => {
  const calls = [];
  let retained = [];
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    calls.push({ path, init });
    if (path === "/api/v1/models") return jsonResponse({ runtime: "ollama", available: true, scanned_at: "2026-11-04T12:00:00Z", models: [model, { ...model, name: "cloud:latest" }] });
    if (path.endsWith("/model-preview")) return jsonResponse(previewReply());
    if (path.endsWith("/model-grants")) return jsonResponse(localGrantReply(), 201);
    if (path.endsWith("/model-proposals") && init.method === "POST") {
      assert.deepEqual(JSON.parse(init.body), { grant_id: "synthetic-one-use-grant" });
      retained = [localModelProposal()];
      return jsonResponse({ data_boundary: "process_session_only", proposals: retained, rejected: 0, effects: modelEffects, model_qualification_status: "not_qualified", review_only: true, accepted: false, persisted: false });
    }
    if (path.endsWith("/decision")) {
      const decision = JSON.parse(init.body).decision;
      retained = [localModelProposal(decision)];
      return jsonResponse({ data_boundary: "process_session_only", proposals: retained, effects, model_qualification_status: "not_qualified", review_only: true });
    }
    return jsonResponse({ data_boundary: "process_session_only", proposals: retained, effects, model_qualification_status: "not_qualified", review_only: true });
  });

  assert.equal(await session.analyzeOnce(), false, "inference without a grant must not call the API");
  assert.equal(calls.length, 0);
  assert.equal(await session.loadModels(), true);
  assert.equal(session.getSnapshot().models.length, 1, "cloud entries are excluded from the local inventory");
  assert.equal(session.selectModel(model.name, model.digest), true);
  assert.equal(await session.previewSelectedModel(), true);
  assert.equal(calls.some(({ path }) => path.endsWith("/model-proposals") && path !== "/api/v1/dream/synthetic/model-proposals"), false, "preview does not invoke inference");
  assert.equal(await session.grantOneRun(), false, "grant requires explicit exact-request consent");
  session.setExactRequestConfirmed(true);
  assert.equal(await session.grantOneRun(), true);
  assert.equal(session.getSnapshot().grantID, "synthetic-one-use-grant");
  assert.equal(await session.analyzeOnce(), true, session.getSnapshot().error);
  assert.equal(session.getSnapshot().grantID, "", "the grant is one use");
  assert.equal(session.getSnapshot().proposals.length, 1);
  assert.equal(session.getSnapshot().proposals[0].model_qualification_status, "not_qualified");
  assert.equal(session.getSnapshot().proposals[0].quote, "The monthly service cap is USD 400 per billing month.");
  assert.match(session.getSnapshot().notice, /untrusted and unqualified/);
  const runRequest = calls.find(({ path, init }) => path.endsWith("/model-proposals") && init.method === "POST");
  assert.equal(runRequest.init.credentials, "same-origin");
  assert.equal(runRequest.init.method, "POST");
  assert.deepEqual(JSON.parse(runRequest.init.body), { grant_id: "synthetic-one-use-grant" });
  const proposalReviewSHA256 = session.getSnapshot().proposals[0].review_sha256;
  assert.equal(await session.decide("dream-model-proposal-001", "accepted_as_proposal"), true);
  assert.equal(session.getSnapshot().proposals[0].state, "accepted_as_proposal");
  assert.match(session.getSnapshot().notice, /does not establish a trusted fact|No trusted fact/);
  assert.equal(await session.refresh(), true);
  assert.equal(session.getSnapshot().proposals[0].state, "accepted_as_proposal", "session review outcome survives refresh");
  assert.deepEqual(calls.map(({ path }) => path), [
    "/api/v1/models",
    "/api/v1/dream/synthetic/model-preview",
    "/api/v1/dream/synthetic/model-grants",
    "/api/v1/dream/synthetic/model-proposals",
    "/api/v1/dream/synthetic/model-proposals/dream-model-proposal-001/decision",
    "/api/v1/dream/synthetic/model-proposals",
  ]);
  assert.deepEqual(JSON.parse(calls[0].init.body ?? "{}"), {});
  assert.deepEqual(JSON.parse(calls[1].init.body), { model_name: model.name, model_digest: model.digest });
  assert.deepEqual(JSON.parse(calls[2].init.body), { source_sha256: sourceDigest, model_name: model.name, model_digest: model.digest, destination_url: destination, confirm_exact_request: true });
  assert.deepEqual(JSON.parse(calls[4].init.body), { decision: "accepted_as_proposal", expected_review_sha256: proposalReviewSHA256 });
});

test("owner revision is source-bound, visibly refreshed, and followed by a separate decision", async () => {
  const calls = [];
  let current = localModelProposal();
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    calls.push({ path, init });
    if (path === "/api/v1/dream/synthetic/model-proposals" && init.method !== "POST") {
      return jsonResponse({ data_boundary: "process_session_only", proposals: [current], effects, model_qualification_status: "not_qualified", review_only: true });
    }
    if (path.endsWith("/edit")) {
      const request = JSON.parse(init.body);
      assert.deepEqual(request, {
        expected_review_sha256: current.review_sha256,
        predicate: "Owner-reviewed monthly service cap",
        value: "USD 900 per billing month",
      });
      current = reviseLocalModelProposal(current, request.predicate, request.value);
      return jsonResponse({ data_boundary: "process_session_only", proposals: [current], effects, model_qualification_status: "not_qualified", review_only: true });
    }
    if (path.endsWith("/decision")) {
      const request = JSON.parse(init.body);
      assert.equal(request.expected_review_sha256, current.review_sha256);
      current = {
        ...current,
        state: request.decision,
        decision_at: "2026-11-04T12:03:00Z",
        decision_history: [{
          proposal_id: current.id,
          sequence: 1,
          decision: request.decision,
          review_sha256: current.review_sha256,
          occurred_at: "2026-11-04T12:03:00Z",
          session_only: true,
          proposal_only: true,
        }],
      };
      return jsonResponse({ data_boundary: "process_session_only", proposals: [current], effects, model_qualification_status: "not_qualified", review_only: true });
    }
    throw new Error(`unexpected Dream request ${init.method} ${path}`);
  });

  assert.equal(await session.refresh(), true);
  const original = session.getSnapshot().proposals[0];
  assert.equal(await session.edit(original.id, original.review_sha256, "Owner-reviewed monthly service cap", "USD 900 per billing month"), true);
  const revised = session.getSnapshot().proposals[0];
  assert.notEqual(revised.review_sha256, original.review_sha256);
  assert.equal(revised.predicate, "Owner-reviewed monthly service cap");
  assert.equal(revised.value, "USD 900 per billing month");
  assert.equal(revised.value_check_status, "markers_missing");
  assert.equal(revised.quote, original.quote, "owner wording does not replace the exact fixed source citation");
  assert.equal(revised.source_id, original.source_id);
  assert.equal(revised.source_sha256, original.source_sha256);
  assert.equal(revised.model_name, original.model_name);
  assert.equal(revised.model_digest, original.model_digest);
  assert.equal(revised.model_qualification_status, "not_qualified");
  assert.equal(revised.edit_history.length, 1);
  assert.equal(revised.edit_history[0].previous_review_sha256, original.review_sha256);
  assert.equal(revised.edit_history[0].review_sha256, revised.review_sha256);
  assert.equal(session.getSnapshot().uncertainEdits.length, 0);
  assert.equal(session.getSnapshot().uncertainDecisions.length, 0);
  assert.equal(session.getSnapshot().notice, "Revised wording is ready for a fresh owner review. Check the exact source citation and new review digest, then accept or reject in a separate action.");
  assert.deepEqual(calls.map(({ path, init }) => [path, init.method ?? "GET"]), [
    ["/api/v1/dream/synthetic/model-proposals", "GET"],
    ["/api/v1/dream/synthetic/model-proposals/dream-model-proposal-001/edit", "POST"],
  ]);
  assert.equal(panelModule.dreamModelDraftMatchesReviewedProposal(revised, revised.predicate, revised.value), true);
  assert.equal(panelModule.dreamModelDraftMatchesReviewedProposal(revised, revised.predicate, "unsaved wording"), false);

  const html = renderToStaticMarkup(React.createElement(panelModule.DreamModelProposalCard, {
    proposal: revised,
    busy: false,
    onEdit() {},
    onDecision() {},
    onOpenPassport() {},
  }));
  assert.match(html, /Owner-reviewed monthly service cap: USD 900 per billing month/);
  assert.match(html, /The monthly service cap is USD 400 per billing month\./);
  assert.match(html, /UTF-8 bytes 20–73/);
  assert.match(html, /Owner revision history · process-session only · 1 edit/);
  assert.match(html, /Save revised wording for fresh review/);
  assert.match(html, /Accept as proposal/);
  assert.match(html, /Reject proposal/);
  assert.match(html, /markers_missing/);

  assert.equal(await session.decide(original.id, "accepted_as_proposal"), true, session.getSnapshot().error);
  assert.equal(calls.filter(({ path }) => path.endsWith("/decision")).length, 1, "decision is a separate owner request after the revised review");
  assert.deepEqual(JSON.parse(calls.find(({ path }) => path.endsWith("/decision")).init.body), {
    decision: "accepted_as_proposal", expected_review_sha256: revised.review_sha256,
  });
  assert.equal(session.getSnapshot().proposals[0].edit_history.length, 1);
  assert.equal(session.getSnapshot().proposals[0].decision_history?.[0].review_sha256, revised.review_sha256);
  assert.equal(calls.some(({ path }) => path.endsWith("/model-proposals") && calls.find((call) => call.path === path)?.init.method === "POST"), false, "editing and deciding do not call the model again");
});

test("lost edit response is resolved by exact readback without repeating the edit", async () => {
  const calls = [];
  let current = localModelProposal();
  let editPosts = 0;
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    calls.push({ path, init });
    if (path === "/api/v1/dream/synthetic/model-proposals" && init.method !== "POST") {
      return jsonResponse({ data_boundary: "process_session_only", proposals: [current], effects, model_qualification_status: "not_qualified", review_only: true });
    }
    if (path.endsWith("/edit")) {
      editPosts += 1;
      const request = JSON.parse(init.body);
      current = reviseLocalModelProposal(current, request.predicate, request.value);
      throw new Error("synthetic edit response was lost");
    }
    throw new Error(`unexpected Dream request ${init.method} ${path}`);
  });
  assert.equal(await session.refresh(), true);
  const original = session.getSnapshot().proposals[0];
  assert.equal(await session.edit(original.id, original.review_sha256, "Owner-reviewed cap", "USD 400"), true, session.getSnapshot().error);
  assert.equal(editPosts, 1, "lost edit response is never replayed");
  assert.equal(session.getSnapshot().uncertainEdits.length, 0, "readback resolves exact applied edit");
  assert.equal(session.getSnapshot().proposals[0].predicate, "Owner-reviewed cap");
  assert.equal(session.getSnapshot().proposals[0].edit_history.length, 1);
  assert.match(session.getSnapshot().notice, /confirmed the exact owner wording revision/);
  assert.deepEqual(calls.map(({ path, init }) => [path, init.method ?? "GET"]), [
    ["/api/v1/dream/synthetic/model-proposals", "GET"],
    ["/api/v1/dream/synthetic/model-proposals/dream-model-proposal-001/edit", "POST"],
    ["/api/v1/dream/synthetic/model-proposals", "GET"],
  ]);
});

test("stale and mismatched owner edits refresh or fail closed without replay", async () => {
  const calls = [];
  let current = localModelProposal();
  let editPosts = 0;
  let responseMode = "stale";
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    calls.push({ path, init });
    if (path === "/api/v1/dream/synthetic/model-proposals" && init.method !== "POST") {
      return jsonResponse({ data_boundary: "process_session_only", proposals: [current], effects, model_qualification_status: "not_qualified", review_only: true });
    }
    if (path.endsWith("/edit")) {
      editPosts += 1;
      if (responseMode === "stale") {
        current = localModelProposal("pending_owner_review", { model_digest: "e".repeat(64) });
        return jsonResponse({ error: "the proposal review changed; refresh and review the exact current evidence and context before choosing again" }, 409);
      }
      const request = JSON.parse(init.body);
      const tampered = reviseLocalModelProposal(current, request.predicate, request.value);
      tampered.quote = "forged quote bytes";
      tampered.review_sha256 = modelProposalReviewDigest(tampered);
      return jsonResponse({ data_boundary: "process_session_only", proposals: [tampered], effects, model_qualification_status: "not_qualified", review_only: true });
    }
    throw new Error(`unexpected Dream request ${init.method} ${path}`);
  });

  assert.equal(await session.refresh(), true);
  const original = session.getSnapshot().proposals[0];
  assert.equal(await session.edit(original.id, original.review_sha256, "Owner wording", "USD 400"), false);
  assert.equal(editPosts, 1, "stale edit is not replayed");
  assert.equal(session.getSnapshot().proposals[0].model_digest, "e".repeat(64));
  assert.equal(session.getSnapshot().uncertainEdits.length, 0);
  assert.match(session.getSnapshot().notice, /refused the stale wording/);

  responseMode = "mismatch";
  const refreshed = session.getSnapshot().proposals[0];
  assert.equal(await session.edit(refreshed.id, refreshed.review_sha256, "Owner wording", "USD 400"), false);
  assert.equal(editPosts, 2, "mismatched response does not trigger another edit POST");
  assert.equal(session.getSnapshot().uncertainEdits.length, 0, "readback of unchanged current proposal resolves the non-applied mismatch");
  assert.equal(session.getSnapshot().proposals[0].quote, "The monthly service cap is USD 400 per billing month.");
  assert.equal(session.getSnapshot().proposals[0].predicate, refreshed.predicate);
});

test("stale local-model proposal binding is refreshed without replaying the old decision", async () => {
  const calls = [];
  let current = localModelProposal();
  let decisionPosts = 0;
  let refreshedReviewSHA256 = "";
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    calls.push({ path, init });
    if (path === "/api/v1/dream/synthetic/model-proposals" && init.method !== "POST") {
      return jsonResponse({ data_boundary: "process_session_only", proposals: [current], effects, model_qualification_status: "not_qualified", review_only: true });
    }
    if (path.endsWith("/decision")) {
      decisionPosts += 1;
      const request = JSON.parse(init.body);
      if (decisionPosts === 1) {
        current = localModelProposal("pending_owner_review", { model_digest: "e".repeat(64) });
        refreshedReviewSHA256 = current.review_sha256;
        return jsonResponse({ error: "the proposal review changed; refresh and review the exact current evidence and context before choosing again" }, 409);
      }
      assert.equal(request.expected_review_sha256, refreshedReviewSHA256);
      current = { ...current, state: request.decision, decision_at: "2026-11-04T12:03:00Z" };
      return jsonResponse({ data_boundary: "process_session_only", proposals: [current], effects, model_qualification_status: "not_qualified", review_only: true });
    }
    throw new Error(`unexpected Dream request ${init.method} ${path}`);
  });

  assert.equal(await session.refresh(), true);
  const staleDigest = session.getSnapshot().proposals[0].review_sha256;
  assert.equal(await session.decide(current.id, "accepted_as_proposal"), false);
  assert.equal(decisionPosts, 1, "the stale decision is not retried automatically");
  assert.equal(session.getSnapshot().uncertainDecisions.length, 0, "an explicit stale-review rejection is not an unknown outcome");
  assert.equal(session.getSnapshot().proposals[0].model_digest, "e".repeat(64));
  assert.equal(session.getSnapshot().proposals[0].review_sha256, refreshedReviewSHA256);
  assert.match(session.getSnapshot().notice, /refused the stale choice and refreshed the current source\/model binding/);

  assert.equal(await session.decide(current.id, "accepted_as_proposal"), true, session.getSnapshot().error);
  assert.equal(decisionPosts, 2, "the owner must choose again against the refreshed digest");
  assert.deepEqual(JSON.parse(calls.filter(({ path }) => path.endsWith("/decision"))[0].init.body), {
    decision: "accepted_as_proposal", expected_review_sha256: staleDigest,
  });
  assert.deepEqual(JSON.parse(calls.filter(({ path }) => path.endsWith("/decision"))[1].init.body), {
    decision: "accepted_as_proposal", expected_review_sha256: refreshedReviewSHA256,
  });
});

test("uncertain proposal decision stays locked until an exact read-only refresh recovers current state", async () => {
  const calls = [];
  let current = localModelProposal();
  let decisionPosts = 0;
  let failFirstReadbackAfterDecision = false;
  let reconciliationReads = 0;
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    calls.push({ path, init });
    if (path === "/api/v1/dream/synthetic/model-proposals" && init.method !== "POST") {
      if (decisionPosts > 0) {
        reconciliationReads += 1;
        if (failFirstReadbackAfterDecision) {
          failFirstReadbackAfterDecision = false;
          return jsonResponse({ error: "synthetic readback unavailable" }, 503);
        }
        if (reconciliationReads === 2) {
          return jsonResponse({ data_boundary: "process_session_only", proposals: [localModelProposal(current.state, { model_digest: "c".repeat(64) })], effects, model_qualification_status: "not_qualified", review_only: true });
        }
      }
      return jsonResponse({ data_boundary: "process_session_only", proposals: [current], effects, model_qualification_status: "not_qualified", review_only: true });
    }
    if (path.endsWith("/decision") && init.method === "POST") {
      decisionPosts += 1;
      const decision = JSON.parse(init.body).decision;
      current = localModelProposal(decision);
      throw new Error("synthetic decision response was lost");
    }
    throw new Error(`unexpected Dream request ${init.method} ${path}`);
  });

  assert.equal(await session.refresh(), true);
  assert.equal(session.getSnapshot().proposals[0].state, "pending_owner_review");
  failFirstReadbackAfterDecision = true;
  assert.equal(await session.decide(current.id, "accepted_as_proposal"), false, "a dropped response is not reported as a confirmed decision");
  assert.equal(decisionPosts, 1);
  assert.equal(session.getSnapshot().uncertainDecisions.length, 1);
  assert.match(session.getSnapshot().notice, /remains UNKNOWN/);
  assert.match(session.getSnapshot().error, /readback unavailable/);

  assert.equal(await session.decide(current.id, "accepted_as_proposal"), false, "a second decision is blocked while exact readback is unavailable");
  assert.equal(decisionPosts, 1, "blocked retry does not issue another decision POST");
  const lockedCard = renderToStaticMarkup(React.createElement(panelModule.DreamModelProposalCard, {
    proposal: session.getSnapshot().proposals[0],
    busy: false,
    decisionUncertain: true,
    onDecision() {},
    onOpenPassport() {},
  }));
  assert.match(lockedCard, /prior decision outcome is UNKNOWN/);
  assert.doesNotMatch(lockedCard, /Accept as proposal|Reject proposal|Review owner wording/);

  assert.equal(await session.refresh(), true, session.getSnapshot().error);
  assert.equal(session.getSnapshot().uncertainDecisions.length, 1, "a changed model digest does not resolve the exact decision binding");
  assert.equal(session.getSnapshot().proposals[0].model_digest, "c".repeat(64));
  const mismatchedCard = renderToStaticMarkup(React.createElement(panelModule.DreamModelProposalCard, {
    proposal: session.getSnapshot().proposals[0],
    busy: false,
    decisionUncertain: true,
    onDecision() {},
    onOpenPassport() {},
  }));
  assert.match(mismatchedCard, /prior decision outcome is UNKNOWN/);
  assert.doesNotMatch(mismatchedCard, /Review owner wording in synthetic Passport/);
  assert.equal(await session.decide(current.id, "accepted_as_proposal"), false, "a mismatched proposal remains blocked");
  assert.equal(decisionPosts, 1);

  assert.equal(await session.refresh(), true, session.getSnapshot().error);
  assert.equal(decisionPosts, 1, "the recovery request is a GET; the original decision is not replayed");
  assert.equal(session.getSnapshot().uncertainDecisions.length, 0);
  assert.equal(session.getSnapshot().proposals[0].state, "accepted_as_proposal");
  assert.match(session.getSnapshot().notice, /Read-only refresh reconciled the exact proposal state/);
  assert.match(session.getSnapshot().notice, /no decision request was repeated/i);
  assert.deepEqual(calls.map(({ path, init }) => [path, init.method ?? "GET"]), [
    ["/api/v1/dream/synthetic/model-proposals", "GET"],
    ["/api/v1/dream/synthetic/model-proposals/dream-model-proposal-001/decision", "POST"],
    ["/api/v1/dream/synthetic/model-proposals", "GET"],
    ["/api/v1/dream/synthetic/model-proposals", "GET"],
    ["/api/v1/dream/synthetic/model-proposals", "GET"],
  ]);
});

test("Dream local model revoked-grant response clears authorization and retains no candidate", async () => {
  const calls = [];
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    calls.push({ path, init });
    if (path === "/api/v1/models") return jsonResponse({ runtime: "ollama", available: true, scanned_at: "2026-11-04T12:00:00Z", models: [model] });
    if (path.endsWith("/model-preview")) return jsonResponse(previewReply());
    if (path.endsWith("/model-grants")) return jsonResponse(localGrantReply(), 201);
    if (path.endsWith("/model-proposals") && init.method === "POST") return jsonResponse({ error: "this exact Dream local-model grant was revoked before inference" }, 403);
    return jsonResponse({ data_boundary: "process_session_only", proposals: [], effects, model_qualification_status: "not_qualified", review_only: true });
  });
  assert.equal(await session.loadModels(), true);
  assert.equal(session.selectModel(model.name, model.digest), true);
  assert.equal(await session.previewSelectedModel(), true);
  session.setExactRequestConfirmed(true);
  assert.equal(await session.grantOneRun(), true);
  assert.equal(await session.analyzeOnce(), false);
  assert.match(session.getSnapshot().error, /grant was revoked/);
  assert.equal(session.getSnapshot().grantID, "", "uncertain/revoked run cannot reuse the one-use grant");
  assert.equal(session.getSnapshot().proposals.length, 0);
  assert.equal(calls.filter(({ path, init }) => path.endsWith("/model-proposals") && init.method === "POST").length, 1);
});

test("Dream local model UI rejects source, model, destination, and effect mismatches", async () => {
  const session = new panelModule.DreamLocalModelSession(async (path) => {
    if (path === "/api/v1/models") return jsonResponse({ runtime: "ollama", available: true, scanned_at: "2026-11-04T12:00:00Z", models: [model] });
    return jsonResponse({ ...previewReply(), destination_url: "http://127.0.0.1:9999" });
  });
  await session.loadModels();
  session.selectModel(model.name, model.digest);
  assert.equal(await session.previewSelectedModel(), false);
  assert.match(session.getSnapshot().error, /exact Dream source, model, destination, or purpose changed/);
  assert.equal(session.getSnapshot().grantID, "");
  assert.equal(panelModule.dreamModelEffectsHaveNoAuthorityWrites({ ...modelEffects, operation_created: true }, true), false);
  assert.equal(panelModule.dreamModelEffectsHaveNoAuthorityWrites({ ...modelEffects, model_called: false }, true), false);
});

test("Dream proposal review digest binds exact displayed evidence and model while allowing owner decision state", async () => {
  const pending = localModelProposal();
  assert.equal(await panelModule.validDreamModelProposal(pending, sourceDigest), true);

  const accepted = localModelProposal("accepted_as_proposal");
  assert.equal(accepted.review_sha256, pending.review_sha256, "decision state and decision time do not change the immutable review binding");
  assert.equal(await panelModule.validDreamModelProposal(accepted, sourceDigest), true);

  const goEscaped = localModelProposal("pending_owner_review", { predicate: "Fee < cap & caf\u00e9" });
  assert.equal(await panelModule.validDreamModelProposal(goEscaped, sourceDigest), true, "HTML escaping matches Go encoding/json review bytes");

  assert.equal(await panelModule.validDreamModelProposal({ ...pending, id: "dream-model-proposal-other" }, sourceDigest), false);
  assert.equal(await panelModule.validDreamModelProposal({ ...pending, predicate: "Different predicate" }, sourceDigest), false);
  assert.equal(await panelModule.validDreamModelProposal({ ...pending, value: "USD 900 per billing month" }, sourceDigest), false);
  assert.equal(await panelModule.validDreamModelProposal({ ...pending, model_digest: "c".repeat(64) }, sourceDigest), false);
  assert.equal(await panelModule.validDreamModelProposal({ ...pending, created_at: "2026-11-04T12:02:00Z" }, sourceDigest), false);
  assert.equal(await panelModule.validDreamModelProposal({ ...pending, review_sha256: "e".repeat(64) }, sourceDigest), false);
  const edited = reviseLocalModelProposal(pending, "Owner-reviewed cap", "USD 900");
  assert.equal(await panelModule.validDreamModelProposal(edited, sourceDigest), true, "a complete append-only owner edit chain validates against both review digests");
  const tamperedEditHistory = {
    ...edited,
    edit_history: edited.edit_history.map((event) => ({ ...event, previous_value: "USD 999" })),
  };
  assert.equal(await panelModule.validDreamModelProposal(tamperedEditHistory, sourceDigest), false, "a tampered prior value fails the edit-history digest chain");
});

test("Dream queue hides a proposal whose displayed value no longer matches its review digest", async () => {
  const tampered = { ...localModelProposal(), value: "USD 900 per billing month" };
  let calls = 0;
  const session = new panelModule.DreamLocalModelSession(async () => {
    calls += 1;
    return jsonResponse({
      data_boundary: "process_session_only",
      proposals: [tampered],
      effects,
      model_qualification_status: "not_qualified",
      review_only: true,
    });
  });

  assert.equal(await session.refresh(), false);
  assert.equal(calls, 1, "invalid queue data causes no decision or inference request");
  assert.equal(session.getSnapshot().proposals.length, 0, "the mismatched model wording is never retained for rendering");
  assert.match(session.getSnapshot().error, /invalid or write-enabled Dream model review data/);
});

test("measured synthetic cafe counterexample separates byte-exact citation from evidence support", () => {
  const proposal = measuredCafeRateCounterexample();
  assert.equal(Buffer.byteLength(proposal.quote), 50);
  assert.equal(proposal.start_byte, 0);
  assert.equal(proposal.end_byte, 50);
  assert.equal(createHash("sha256").update(proposal.quote).digest("hex"), proposal.source_sha256);
  assert.equal(proposal.value_check_status, "markers_match", "the lexical marker result is not a semantic support result");
  assert.equal(proposal.quote.includes("staff"), false, "the source does not identify staff as the rate's subject");
  assert.equal(proposal.value.includes("staff"), true, "the proposal adds staff as the rate's subject");

  const render = (current) => renderToStaticMarkup(React.createElement(panelModule.DreamModelProposalCard, {
    proposal: current,
    busy: false,
    onDecision() {},
    onOpenPassport() {},
  }));
  const pending = render(proposal);
  assert.match(pending, /Exact source citation · UTF-8 bytes 0–50/);
  assert.match(pending, /\[SYNTHETIC\] Keep the Café policy at \$17 per hour\./);
  assert.match(pending, /Maintain the current hourly rate for café staff\./);
  assert.match(pending, /Evidence support is not established/);
  assert.match(pending, /Lexical markers appear in the quoted span/);
  assert.match(pending, /does not establish meaning, who a rate applies to, or details the proposal omitted/);
  assert.match(pending, /ac816c53068451f340c47e6b872ae444744fd7fb4a118117e6d9013055f047d0/);
  assert.match(pending, /56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90/);
  assert.match(pending, /Accept as proposal/);
  assert.match(pending, /Reject proposal/);
  assert.match(pending, /separate Passport review requires your own wording/);
  assert.match(pending, /model wording is not copied into its fields/);

  const accepted = render(measuredCafeRateCounterexample("accepted_as_proposal"));
  assert.match(accepted, /Review owner wording in synthetic Passport/);
  assert.match(accepted, /separate owner-written action/);
  assert.match(accepted, /model wording is not copied into the owner form/);
});

test("only a current accepted proposal with exact source bytes can open a Passport source binding", async () => {
  const accepted = localModelProposal("accepted_as_proposal");
  const source = await panelModule.buildAcceptedDreamPassportSource(accepted, [accepted]);
  assert.ok(source);
  assert.equal(source.source_id, "synth-dream-src-dream-synthetic-001");
  assert.equal(source.source_ref, "synth-dream-src-dream-synthetic-001");
  assert.equal(source.message_ref, "synth-dream-dream-model-proposal-001");
  assert.equal(source.start_byte, accepted.start_byte);
  assert.equal(source.end_byte, accepted.end_byte);
  assert.equal(source.model_proposal.proposal_id, accepted.id);
  assert.equal(source.model_proposal.proposal_state, "accepted_as_proposal");
  assert.equal(source.model_proposal.proposal_source_id, accepted.source_id);
  assert.equal(source.model_proposal.proposal_source_sha256, sourceDigest);
  assert.equal(source.model_proposal.model_name, model.name);
  assert.equal(source.model_proposal.model_digest, model.digest);

  const provenance = await passportModule.buildSyntheticPassportProvenance(source);
  assert.equal(provenance.source_sha256, sourceDigest);
  assert.equal(provenance.message_sha256, sourceDigest);
  assert.equal(provenance.start_byte, accepted.start_byte);
  assert.equal(provenance.end_byte, accepted.end_byte);
  assert.equal(provenance.capture_mode, "model_reviewed");
  assert.equal(provenance.review_state, "owner_reviewed");
  assert.equal(provenance.model_name, model.name);
  assert.equal(provenance.model_digest, model.digest);
  assert.equal(provenance.model_qualification_status, "not_qualified");

  assert.equal(await panelModule.buildAcceptedDreamPassportSource(localModelProposal(), [localModelProposal()]), null, "pending proposal cannot bind to Passport");
  assert.equal(await panelModule.buildAcceptedDreamPassportSource(accepted, []), null, "proposal removed by refresh is stale");
  assert.equal(await panelModule.buildAcceptedDreamPassportSource(accepted, [{ ...accepted, model_digest: "c".repeat(64) }]), null, "same ID with changed model digest is stale");
  assert.equal(await panelModule.buildAcceptedDreamPassportSource({ ...accepted, quote: "changed quote" }, [{ ...accepted, quote: "changed quote" }]), null, "quote must match exact source bytes");
  await assert.rejects(passportModule.buildSyntheticPassportProvenance({
    ...source,
    model_proposal: { ...source.model_proposal, proposal_state: "accepted_as_proposal", proposal_source_sha256: "c".repeat(64) },
  }), /stale or no longer matches/);
});

test("only accepted proposal cards expose the separate owner-wording Passport review action", () => {
  const card = (proposal) => renderToStaticMarkup(React.createElement(panelModule.DreamModelProposalCard, {
    proposal,
    busy: false,
    onDecision: () => {},
    onOpenPassport: () => {},
  }));
  const pending = card(localModelProposal());
  assert.doesNotMatch(pending, /Review owner wording in synthetic Passport/);
  assert.match(pending, /Accept as proposal/);
  assert.match(pending, /Review binding SHA-256/);
  assert.match(pending, new RegExp(localModelProposal().review_sha256));

  const accepted = card(localModelProposal("accepted_as_proposal"));
  assert.match(accepted, /Review owner wording in synthetic Passport/);
  assert.match(accepted, /still untrusted|Untrusted/);
  assert.match(accepted, new RegExp(model.digest));
  assert.match(accepted, new RegExp(sourceDigest));
  assert.match(accepted, /create a Passport item/);
  assert.doesNotMatch(card(localModelProposal("rejected_as_proposal")), /Review owner wording in synthetic Passport/);
});

test("proposal card shows the exact decision receipt and labels history session-only", () => {
  const proposal = localModelProposal("accepted_as_proposal", {
    decision_history: [{
      proposal_id: "dream-model-proposal-001",
      sequence: 1,
      decision: "accepted_as_proposal",
      review_sha256: "e".repeat(64),
      occurred_at: "2026-11-04T12:01:00Z",
      session_only: true,
      proposal_only: true,
    }],
  });
  const html = renderToStaticMarkup(React.createElement(panelModule.DreamModelProposalCard, {
    proposal,
    busy: false,
    onDecision() {},
    onOpenPassport() {},
  }));

  assert.match(html, /Decision history.*process-session only/);
  assert.match(html, /Accepted as a proposal/);
  assert.match(html, /2026-11-04T12:01:00Z/);
  assert.match(html, new RegExp("e".repeat(64)));
  assert.match(html, /append-only list is held only while this process runs/);
  assert.match(html, /not durable or tamper-resistant audit storage/);
  assert.match(html, /Proposal-only decision; no trusted fact or external action/);
});

test("Dream renders persistent proposal history as an unqualified synthetic-only candidate", async () => {
  const boundary = "privatepersonal_candidate_unqualified";
  const proposal = localModelProposal("accepted_as_proposal", { session_only: false });
  proposal.review_sha256 = modelProposalReviewDigest(proposal);
  proposal.decision_at = "2026-11-06T12:01:00Z";
  proposal.decision_history = [{
    proposal_id: proposal.id,
    sequence: 1,
    decision: "accepted_as_proposal",
    review_sha256: proposal.review_sha256,
    occurred_at: proposal.decision_at,
    session_only: false,
    proposal_only: true,
  }];
  const digest = createHash("sha256").update(sourceText).digest("hex");
  assert.equal(await panelModule.validDreamModelProposal(proposal, digest, boundary), true);
  assert.equal(await panelModule.validDreamModelProposal(proposal, digest, "process_session_only"), false);

  const session = new panelModule.DreamLocalModelSession(async () => jsonResponse({
    data_boundary: boundary,
    proposals: [proposal],
    effects,
    model_qualification_status: "not_qualified",
    review_only: true,
  }));
  assert.equal(await session.refresh(), true);
  assert.equal(session.getSnapshot().boundary, boundary);

  const html = renderToStaticMarkup(React.createElement(panelModule.DreamModelProposalCard, {
    proposal,
    busy: false,
    onDecision() {},
    onOpenPassport() {},
  }));
  assert.match(html, /synthetic-only store candidate/);
  assert.match(html, /may survive service restart/);
  assert.match(panelModule.dreamBoundaryLabel(boundary), /does not enable real personal data/);
});

test("owner-reviewed wording saves exact synthetic model provenance and verifies readback without copying model output", async () => {
  const proposal = localModelProposal("accepted_as_proposal");
  const source = await panelModule.buildAcceptedDreamPassportSource(proposal, [proposal]);
  assert.ok(source);
  const title = "Owner-reviewed synthetic cap note";
  const body = "I wrote this wording after reviewing the source and model suggestion.";
  const baseSnapshot = {
    items: [],
    retention: "process_session_only",
    recovery: "not_recovered_after_restart",
    vault_qualification: "not_qualified",
    etag: '"continuity-session-synthetic-4"',
  };
  const provenance = await passportModule.buildSyntheticPassportProvenance(source);
  const created = {
    id: "ctx-synthetic-dream-001",
    kind: "note",
    versions: [{ number: 1, title, body, saved_at: "2026-11-04T12:05:00Z", provenance }],
  };
  const calls = [];
  const result = await passportModule.saveSyntheticPassportContext(source, title, body, baseSnapshot, true, async (path, init = {}) => {
    calls.push({ path: String(path), init, body: init.body ? JSON.parse(init.body) : undefined });
    if (calls.length === 1) return jsonResponse(created, 201);
    return new Response(JSON.stringify({
      items: [created],
      retention: "process_session_only",
      recovery: "not_recovered_after_restart",
      vault_qualification: "not_qualified",
    }), { status: 200, headers: { "Content-Type": "application/json", ETag: '"continuity-session-synthetic-5"' } });
  });

  assert.equal(calls.length, 2, "owner write is followed by fresh list readback");
  assert.equal(calls[0].path, "/api/v1/continuity/items");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.headers["If-Match"], baseSnapshot.etag);
  assert.equal(calls[0].body.title, title);
  assert.equal(calls[0].body.body, body);
  assert.deepEqual(calls[0].body.provenance, provenance);
  assert.equal(calls[0].body.provenance.capture_mode, "model_reviewed");
  assert.equal(calls[0].body.provenance.review_state, "owner_reviewed");
  assert.equal(calls[0].body.provenance.model_qualification_status, "not_qualified");
  assert.equal(JSON.stringify(calls[0].body).includes(proposal.value), false, "raw model value is not posted as saved wording");
  assert.equal(result.item.id, created.id);
  assert.equal(result.snapshot.etag, '"continuity-session-synthetic-5"');
});

test("owner denial and stale revision fail without automatic save retry; retry requires an explicit fresh call", async () => {
  const proposal = localModelProposal("accepted_as_proposal");
  const source = await panelModule.buildAcceptedDreamPassportSource(proposal, [proposal]);
  assert.ok(source);
  const baseSnapshot = {
    items: [],
    retention: "process_session_only",
    recovery: "not_recovered_after_restart",
    vault_qualification: "not_qualified",
    etag: '"continuity-session-synthetic-6"',
  };
  let deniedCalls = 0;
  await assert.rejects(passportModule.loadSessionPassport(async () => {
    deniedCalls += 1;
    return jsonResponse({ error: "owner required" }, 401);
  }), /Verify the BHG owner/);
  assert.equal(deniedCalls, 1, "owner denial stops before a save request");

  const staleCalls = [];
  await assert.rejects(passportModule.saveSyntheticPassportContext(source, "Owner title", "Owner wording", baseSnapshot, true, async (path, init = {}) => {
    staleCalls.push({ path: String(path), init });
    return jsonResponse({ error: "stale snapshot" }, 412);
  }), (error) => error.status === 412);
  assert.equal(staleCalls.length, 1, "stale revision performs one POST and never retries automatically");
  assert.equal(staleCalls[0].init.headers["If-Match"], baseSnapshot.etag);

  let refreshCalls = 0;
  const freshSnapshot = await passportModule.loadSessionPassport(async (path, init = {}) => {
    refreshCalls += 1;
    assert.equal(String(path), "/api/v1/continuity/items");
    assert.equal(init.method, "GET");
    return new Response(JSON.stringify({ items: [], retention: "process_session_only", recovery: "not_recovered_after_restart", vault_qualification: "not_qualified" }), {
      status: 200, headers: { "Content-Type": "application/json", ETag: '"continuity-session-synthetic-7"' },
    });
  });
  assert.equal(refreshCalls, 1, "owner reloads the current session before an explicit retry");
  const retryCalls = [];
  const title = "Owner title";
  const body = "Owner wording after reviewing the refreshed session.";
  const provenance = await passportModule.buildSyntheticPassportProvenance(source);
  const created = { id: "ctx-synthetic-dream-retry", kind: "note", versions: [{ number: 1, title, body, saved_at: "2026-11-04T12:06:00Z", provenance }] };
  const result = await passportModule.saveSyntheticPassportContext(source, title, body, freshSnapshot, true, async (path, init = {}) => {
    retryCalls.push({ path: String(path), init });
    if (retryCalls.length === 1) return jsonResponse(created, 201);
    return new Response(JSON.stringify({ items: [created], retention: "process_session_only", recovery: "not_recovered_after_restart", vault_qualification: "not_qualified" }), {
      status: 200, headers: { "Content-Type": "application/json", ETag: '"continuity-session-synthetic-8"' },
    });
  });
  assert.equal(retryCalls.length, 2);
  assert.equal(retryCalls[0].init.headers["If-Match"], freshSnapshot.etag, "only a separately invoked retry uses the fresh ETag");
  assert.equal(result.snapshot.etag, '"continuity-session-synthetic-8"');
});
