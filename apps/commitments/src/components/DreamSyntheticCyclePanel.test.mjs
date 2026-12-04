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

function durableFixtureProposal(state = "pending_owner_review") {
  const proposal = { ...fixtureProposal(state), session_only: false };
  if (state === "pending_owner_review") {
    delete proposal.decision_at;
    proposal.decision_history = [];
  } else {
    proposal.decision_history = [syntheticDecisionEvent(proposal, state)];
  }
  return proposal;
}

function syntheticDecisionEvent(proposal, decision) {
  return {
    proposal_id: proposal.id,
    sequence: 1,
    decision,
    review_sha256: proposal.review_sha256,
    occurred_at: proposal.decision_at ?? "2026-11-03T12:01:00Z",
    session_only: false,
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
const selectedQuote = "The monthly service cap is USD 400 per billing month.";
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
    value_check_status: "markers_match",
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
  if (proposal.decision_history === undefined) {
    proposal.decision_history = state === "pending_owner_review" ? [] : [{
      proposal_id: proposal.id, sequence: 1, decision: state, review_sha256: proposal.review_sha256,
      occurred_at: proposal.decision_at, session_only: proposal.session_only, proposal_only: true,
    }];
  }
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
    session_only: proposal.session_only,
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
    selected_quote: selectedQuote,
    selected_start_byte: 20,
    selected_end_byte: 73,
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

test("a decision response with changed synthetic passage or source stays UNKNOWN and cannot be reused", async () => {
  const reviewed = fixtureProposal();
  const changed = {
    ...reviewed,
    state: "accepted_as_proposal",
    decision_at: "2026-11-03T12:02:00Z",
    evidence: {
      ...reviewed.evidence,
      source_sha256: "e".repeat(64),
      quote: reviewed.evidence.quote.replace("USD", "EUR"),
    },
  };
  assert.equal(changed.review_sha256, reviewed.review_sha256, "the forged response reuses the reviewed digest label");
  assert.equal(new TextEncoder().encode(changed.evidence.quote).length, changed.evidence.end_byte - changed.evidence.start_byte);
  const calls = [];
  const session = new panelModule.DreamSyntheticCycleSession(async (path, init = {}) => {
    calls.push([String(path), init.method ?? "GET"]);
    if (init.method === "POST" && String(path).endsWith("/decision")) {
      return jsonResponse({ data_boundary: "process_session_only", proposal: changed, effects });
    }
    if (init.method === "POST") return jsonResponse({ data_boundary: "process_session_only", proposal: reviewed, effects });
    return jsonResponse({ data_boundary: "process_session_only", proposals: [changed], effects });
  });
  assert.equal(await session.generate(true), true);
  assert.equal(await session.decide(reviewed.id, "accepted_as_proposal"), false,
    "a matching ID and review label cannot approve changed source bytes or passage text");
  const snapshot = session.getSnapshot();
  assert.equal(snapshot.uncertainDecisions.length, 1);
  assert.equal(snapshot.proposals.length, 0, "neither the old nor the changed review text may be shown as current");
  assert.match(snapshot.notice, /UNKNOWN/);
  assert.equal(await session.decide(reviewed.id, "accepted_as_proposal"), false);
  assert.deepEqual(calls.map(([, method]) => method), ["POST", "POST", "GET"],
    "recovery reads once and never repeats the owner decision or invokes a model");
  assert.equal(panelModule.dreamEffectsAreReadOnly(snapshot.effects), true);
});

test("lost or malformed durable decision response is reconciled by exact read-only proposal list without retry", async () => {
  for (const mode of ["lost", "malformed"]) {
    const current = durableFixtureProposal();
    const calls = [];
    const session = new panelModule.DreamSyntheticCycleSession(async (path, init = {}) => {
      calls.push({ path: String(path), init });
      if (path === "/api/v1/dream/synthetic/proposals" && init.method === "POST") {
        return jsonResponse({ data_boundary: "privatepersonal_candidate_unqualified", proposal: current, effects }, 201);
      }
      if (String(path).endsWith("/decision")) {
        const decision = JSON.parse(init.body).decision;
        current.state = decision;
        current.decision_at = "2026-11-03T12:04:00Z";
        current.decision_history = [syntheticDecisionEvent(current, decision)];
        if (mode === "lost") throw new TypeError("synthetic decision response dropped after store commit");
        return jsonResponse({
          data_boundary: "privatepersonal_candidate_unqualified",
          proposal: { ...current, review_sha256: "e".repeat(64) },
          effects,
        });
      }
      return jsonResponse({
        data_boundary: "privatepersonal_candidate_unqualified",
        proposals: [current],
        effects,
      });
    });

    assert.equal(await session.generate(true), true, `${mode}: candidate proposal creation should succeed`);
    assert.equal(await session.decide(current.id, "accepted_as_proposal"), true, `${mode}: exact readback should confirm the committed decision`);
    assert.equal(session.getSnapshot().proposals[0].state, "accepted_as_proposal");
    assert.equal(session.getSnapshot().uncertainDecisions.length, 0);
    assert.match(session.getSnapshot().notice, /Read-only refresh confirmed Accepted as a proposal/);
    assert.deepEqual(calls.map(({ path, init }) => [path, init.method]), [
      ["/api/v1/dream/synthetic/proposals", "POST"],
      [`/api/v1/dream/synthetic/proposals/${current.id}/decision`, "POST"],
      ["/api/v1/dream/synthetic/proposals", undefined],
    ]);
    assert.equal(calls.filter(({ path, init }) => path.endsWith("/decision") && init.method === "POST").length, 1,
      `${mode}: uncertainty recovery must not repeat the decision POST`);
    assert.equal(session.getSnapshot().effects.model_called, false, `${mode}: the synthetic decision path must not invoke a model`);
  }
});

test("mismatched durable decision readback stays UNKNOWN and disables the proposal actions", async () => {
  const current = durableFixtureProposal();
  const calls = [];
  const session = new panelModule.DreamSyntheticCycleSession(async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (path === "/api/v1/dream/synthetic/proposals" && init.method === "POST") {
      return jsonResponse({ data_boundary: "privatepersonal_candidate_unqualified", proposal: current, effects }, 201);
    }
    if (String(path).endsWith("/decision")) {
      current.candidate = "Changed synthetic proposal review";
      current.review_sha256 = "e".repeat(64);
      throw new TypeError("synthetic decision response lost");
    }
    return jsonResponse({ data_boundary: "privatepersonal_candidate_unqualified", proposals: [current], effects });
  });

  assert.equal(await session.generate(true), true);
  assert.equal(await session.decide(current.id, "accepted_as_proposal"), false);
  assert.equal(session.getSnapshot().uncertainDecisions.length, 1);
  assert.match(session.getSnapshot().notice, /UNKNOWN.*source\/review binding did not match/);
  assert.equal(calls.filter(({ path, init }) => path.endsWith("/decision") && init.method === "POST").length, 1);

  assert.equal(session.getSnapshot().proposals.length, 0,
    "the changed review cannot render its candidate, quote, or proposal choice while the outcome is UNKNOWN");
  assert.equal(session.getSnapshot().uncertainDecisions[0].proposal.id, current.id);

  assert.equal(await session.decide(current.id, "rejected_as_proposal"), false, "a second choice remains blocked until exact readback");
  assert.equal(calls.filter(({ path, init }) => path.endsWith("/decision") && init.method === "POST").length, 1,
    "the changed review must not trigger another decision POST");
});

test("unavailable durable decision readback retains UNKNOWN and no retry capability", async () => {
  const current = durableFixtureProposal();
  const calls = [];
  const session = new panelModule.DreamSyntheticCycleSession(async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (path === "/api/v1/dream/synthetic/proposals" && init.method === "POST") {
      return jsonResponse({ data_boundary: "privatepersonal_candidate_unqualified", proposal: current, effects }, 201);
    }
    if (String(path).endsWith("/decision")) throw new TypeError("synthetic decision response lost");
    throw new TypeError("synthetic proposal store unavailable for readback");
  });

  assert.equal(await session.generate(true), true);
  assert.equal(await session.decide(current.id, "accepted_as_proposal"), false);
  assert.equal(session.getSnapshot().boundary, "unavailable");
  assert.equal(session.getSnapshot().uncertainDecisions.length, 1);
  assert.match(session.getSnapshot().error, /proposal store unavailable/);
  assert.match(session.getSnapshot().notice, /Decision result remains UNKNOWN.*No decision request was repeated/);
  assert.equal(session.getSnapshot().proposals.length, 0, "unavailable readback must not keep an actionable stale proposal");
  assert.equal(calls.filter(({ path, init }) => path.endsWith("/decision") && init.method === "POST").length, 1);
  assert.equal(await session.decide(current.id, "accepted_as_proposal"), false);
  assert.equal(calls.filter(({ path, init }) => path.endsWith("/decision") && init.method === "POST").length, 1,
    "a later click cannot replay the uncertain decision");
});

test("Dream review presents an accepted decision recovered from the unqualified synthetic service store", async () => {
  const proposal = {
    ...fixtureProposal("accepted_as_proposal"),
    decision_history: [{
      proposal_id: "dream-proposal-synthetic-001",
      sequence: 1,
      decision: "accepted_as_proposal",
      review_sha256: "c".repeat(64),
      occurred_at: "2026-11-03T12:01:00Z",
      session_only: false,
      proposal_only: true,
    }],
    session_only: false,
  };
  const calls = [];
  const session = new panelModule.DreamSyntheticCycleSession(async (path, init = {}) => {
    calls.push({ path, init });
    return jsonResponse({
      data_boundary: "privatepersonal_candidate_unqualified",
      proposals: [proposal],
      effects,
    });
  });

  assert.equal(await session.refresh(), true);
  assert.deepEqual(calls.map(({ path, init }) => [path, init.method]), [["/api/v1/dream/synthetic/proposals", undefined]]);
  const snapshot = session.getSnapshot();
  assert.equal(snapshot.boundary, "privatepersonal_candidate_unqualified");
  assert.match(panelModule.dreamBoundaryLabel(snapshot.boundary), /unqualified synthetic-only service-store candidate/);
  assert.equal(snapshot.proposals.length, 1);
  assert.equal(snapshot.proposals[0].state, "accepted_as_proposal");
  assert.equal(snapshot.proposals[0].session_only, false);
  assert.deepEqual(snapshot.proposals[0].decision_history, proposal.decision_history);
  assert.equal(panelModule.dreamDecisionLabel(snapshot.proposals[0].state), "Accepted as a proposal");
  assert.equal(panelModule.dreamEffectsAreReadOnly(snapshot.effects), true);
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
  const previewHTML = renderToStaticMarkup(React.createElement(panelModule.DreamLocalModelReview, { session, snapshot: session.getSnapshot() }));
  assert.match(previewHTML, /Exact cited passage · bytes \[20,73\)/);
  assert.match(previewHTML, /<blockquote>The monthly service cap is USD 400 per billing month\.<\/blockquote>/);
  assert.ok(previewHTML.includes(sourceDigest), "the exact source digest is visible before consent");
  assert.ok(previewHTML.includes(model.digest), "the exact model digest is visible before consent");
  assert.ok(previewHTML.includes(purpose), "the exact proposal purpose is visible before consent");
  assert.ok(previewHTML.includes(destination), "the local inference destination is visible before consent");
  assert.match(previewHTML, /One local inference use; the grant expires five minutes after authorization\./,
    "the expiry window and one-use policy are visible before consent");
  assert.match(previewHTML, /revoke before or during a run.*blocks late results if revocation wins/s,
    "revocation and late-result behavior are visible before consent");
  assert.match(previewHTML, /<button[^>]*disabled=""[^>]*>Authorize one run<\/button>/, "a readable preview alone cannot create a grant");
  assert.equal(calls.some(({ path }) => path.endsWith("/model-proposals") && path !== "/api/v1/dream/synthetic/model-proposals"), false, "preview does not invoke inference");
  assert.equal(await session.grantOneRun(), false, "grant requires explicit exact-request consent");
  session.setExactRequestConfirmed(true);
  assert.equal(await session.grantOneRun(), true);
  assert.equal(session.getSnapshot().grantID, "synthetic-one-use-grant");
  const grantedHTML = renderToStaticMarkup(React.createElement(panelModule.DreamLocalModelReview, { session, snapshot: session.getSnapshot() }));
  assert.ok(grantedHTML.includes(session.getSnapshot().grantExpiresAt), "the exact server expiry is visible before inference");
  assert.match(grantedHTML, /One-use grant synthetic-one-use-grant/);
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

test("expired one-use Dream consent blocks the mounted Run control and sends no model request", async () => {
  const previousNow = Date.now;
  let now = previousNow();
  Date.now = () => now;
  const calls = [];
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    calls.push([String(path), init.method ?? "GET"]);
    if (path === "/api/v1/models") return jsonResponse({ runtime: "ollama", available: true, models: [model] });
    if (path.endsWith("/model-preview")) return jsonResponse(previewReply());
    if (path.endsWith("/model-grants")) {
      const reply = localGrantReply();
      reply.grant.expires_at = new Date(now + 1_000).toISOString();
      return jsonResponse(reply, 201);
    }
    if (path === "/api/v1/dream/synthetic/model-proposals" && init.method === "POST") {
      return jsonResponse({ error: "fake model call must not be reached after consent expiry" }, 503);
    }
    throw new Error(`unexpected synthetic Dream route ${init.method ?? "GET"} ${path}`);
  });
  try {
    assert.equal(await session.loadModels(), true);
    assert.equal(session.selectModel(model.name, model.digest), true);
    assert.equal(await session.previewSelectedModel(), true);
    session.setExactRequestConfirmed(true);
    assert.equal(await session.grantOneRun(), true);
    now += 2_000;

    const expiredHTML = renderToStaticMarkup(React.createElement(panelModule.DreamLocalModelReview, {
      session, snapshot: session.getSnapshot(),
    }));
    const runButton = expiredHTML.match(/<button[^>]*>Run local model once<\/button>/)?.[0];
    assert.ok(runButton, "the mounted review still names the exact Run action");
    assert.equal(await session.analyzeOnce(), false);
    assert.equal(calls.filter(([path, method]) => path === "/api/v1/dream/synthetic/model-proposals" && method === "POST").length, 0,
      "expired consent must stop before inference dispatch");
    assert.match(runButton, /disabled=""/, "the mounted Run control is locked after expiry");
    assert.equal(session.getSnapshot().grantID, "");
    assert.equal(session.getSnapshot().preview, null, "a new exact source/model preview is required");
    assert.equal(session.getSnapshot().confirmExactRequest, false, "the old owner confirmation cannot be reused");
    const blockedHTML = renderToStaticMarkup(React.createElement(panelModule.DreamLocalModelReview, {
      session, snapshot: session.getSnapshot(),
    }));
    assert.match(blockedHTML, /one-use grant expired/i);
    assert.doesNotMatch(blockedHTML, /Accept as proposal|Review owner wording in synthetic Passport/);
    assert.deepEqual(calls.map(([, method]) => method), ["GET", "POST", "POST"],
      "the fake path reads inventory, previews, and grants once; no inference, Passport, or provider route runs");
  } finally {
    Date.now = previousNow;
  }
});

test("mounted Dream review retains the exact revoke handle until a granted run is used or revoked", async () => {
  const calls = [];
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    calls.push([String(path), init.method ?? "GET"]);
    if (path === "/api/v1/models") return jsonResponse({ runtime: "ollama", available: true, scanned_at: "2026-11-04T12:00:00Z", models: [model] });
    if (path.endsWith("/model-preview")) return jsonResponse(previewReply());
    if (path.endsWith("/model-grants")) return jsonResponse(localGrantReply(), 201);
    if (path === "/api/v1/permissions/model-grants/synthetic-one-use-grant" && init.method === "DELETE") {
      return jsonResponse({ ...localGrantReply().grant, status: "revoked", revoked_at: "2026-11-04T12:01:00Z" });
    }
    throw new Error(`Unexpected synthetic Dream route ${init.method ?? "GET"} ${path}`);
  });
  const mounted = () => renderToStaticMarkup(React.createElement(panelModule.DreamLocalModelReview, {
    session, snapshot: session.getSnapshot(),
  }));

  assert.equal(await session.loadModels(), true);
  assert.equal(session.selectModel(model.name, model.digest), true);
  assert.equal(await session.previewSelectedModel(), true);
  session.setExactRequestConfirmed(true);
  assert.equal(await session.grantOneRun(), true);
  const beforeChange = calls.length;
  assert.equal(await session.loadModels(), false, "inventory reload cannot silently abandon an active one-use grant");
  assert.equal(session.selectModel(model.name, model.digest), false, "model selection cannot lose the exact revoke handle");
  assert.equal(await session.previewSelectedModel(), false, "a new preview cannot replace the granted request");
  assert.equal(calls.length, beforeChange, "blocked controls make no model or provider request");
  assert.equal(session.getSnapshot().grantID, "synthetic-one-use-grant");
  const granted = mounted();
  assert.match(granted, /One-use grant synthetic-one-use-grant/);
  assert.match(granted, /<button[^>]*disabled=""[^>]*>Check installed local models<\/button>/);
  assert.match(granted, /<select[^>]*disabled=""[^>]*aria-label="Installed local model"|<select[^>]*aria-label="Installed local model"[^>]*disabled=""/);
  assert.match(granted, /<button[^>]*disabled=""[^>]*>Preview exact request<\/button>/);
  assert.equal(await session.revokeOneRun(), true, "explicit revocation still works with the retained exact grant");
  assert.equal(session.getSnapshot().grantID, "");
  assert.equal(await session.loadModels(), true, "inventory can be checked after the grant is revoked");
  assert.deepEqual(calls.map(([, method]) => method), ["GET", "POST", "POST", "DELETE", "GET"]);
  assert.equal(calls.some(([path]) => path.endsWith("/model-proposals")), false, "the synthetic test never dispatches inference");
});

test("mounted Dream model review opens only a freshly accepted decision for separate owner-written Passport readback", async () => {
  const calls = [];
  let retained = [];
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    calls.push({ path, method: init.method ?? "GET", body: init.body ? JSON.parse(init.body) : null });
    if (path === "/api/v1/models") return jsonResponse({ runtime: "ollama", available: true, scanned_at: "2026-11-04T12:00:00Z", models: [model] });
    if (path.endsWith("/model-preview")) return jsonResponse(previewReply());
    if (path.endsWith("/model-grants")) return jsonResponse(localGrantReply(), 201);
    if (path === "/api/v1/dream/synthetic/model-proposals" && init.method === "POST") {
      assert.deepEqual(JSON.parse(init.body), { grant_id: "synthetic-one-use-grant" });
      retained = [localModelProposal()];
      return jsonResponse({ data_boundary: "process_session_only", proposals: retained, rejected: 0, effects: modelEffects, model_qualification_status: "not_qualified", review_only: true, accepted: false, persisted: false });
    }
    if (path.endsWith("/decision")) {
      assert.deepEqual(JSON.parse(init.body), { decision: "accepted_as_proposal", expected_review_sha256: retained[0].review_sha256 });
      retained = [localModelProposal("accepted_as_proposal")];
      return jsonResponse({ data_boundary: "process_session_only", proposals: retained, effects, model_qualification_status: "not_qualified", review_only: true });
    }
    if (path === "/api/v1/dream/synthetic/model-proposals") {
      return jsonResponse({ data_boundary: "process_session_only", proposals: retained, effects, model_qualification_status: "not_qualified", review_only: true });
    }
    throw new Error(`Unexpected synthetic Dream route ${init.method ?? "GET"} ${path}`);
  });
  const mounted = () => renderToStaticMarkup(React.createElement(panelModule.DreamLocalModelReview, {
    session, snapshot: session.getSnapshot(),
  }));
  assert.doesNotMatch(mounted(), /Review owner wording in synthetic Passport/);
  assert.equal(await session.loadModels(), true);
  assert.equal(session.selectModel(model.name, model.digest), true);
  assert.equal(await session.previewSelectedModel(), true);
  assert.match(mounted(), new RegExp(sourceDigest));
  assert.match(mounted(), new RegExp(model.digest));
  assert.match(mounted(), /127\.0\.0\.1:11434/);
  assert.match(mounted(), /propose_source_grounded_terms/);
  assert.equal(await session.grantOneRun(), false, "preview alone cannot authorize inference");
  session.setExactRequestConfirmed(true);
  assert.equal(await session.grantOneRun(), true);
  assert.equal(await session.analyzeOnce(), true);
  assert.equal(session.getSnapshot().grantID, "", "the model grant was consumed once");
  assert.match(mounted(), /Awaiting owner review/);
  assert.doesNotMatch(mounted(), /Review owner wording in synthetic Passport/);
  assert.equal(await session.decide(retained[0].id, "accepted_as_proposal"), true);
  assert.match(mounted(), /Review owner wording in synthetic Passport/);
  assert.match(mounted(), /Accepted as a proposal/);

  const accepted = session.getSnapshot().proposals[0];
  const beforeOpen = calls.length;
  const opened = await panelModule.openAcceptedDreamPassportReview(session, accepted);
  assert.equal(opened.state, "ready");
  assert.deepEqual(calls.slice(beforeOpen), [{ path: "/api/v1/dream/synthetic/model-proposals", method: "GET", body: null }],
    "opening the separate Passport review re-reads the decision and never invokes the model or writes an item");
  assert.equal(panelModule.dreamPassportReviewSelectionIsCurrent(opened.selection, session.getSnapshot()), true);
  const handoff = renderToStaticMarkup(React.createElement(panelModule.DreamPassportReviewGate, {
    selection: opened.selection, snapshot: session.getSnapshot(),
  }));
  assert.match(handoff, /Save reviewed context/);
  assert.match(handoff, /separate owner-written review/);
  assert.match(handoff, new RegExp(accepted.review_sha256));
  assert.match(handoff, new RegExp(sourceDigest));
  assert.match(handoff, new RegExp(model.digest));
  assert.match(handoff, /vault unqualified/);

  const source = opened.selection.source;
  const ownerTitle = "Owner-reviewed cap note";
  const ownerBody = "I wrote this distinct note after checking the synthetic citation.";
  const baseSnapshot = { items: [], retention: "process_session_only", recovery: "not_recovered_after_restart", vault_qualification: "not_qualified", etag: '"continuity-session-synthetic-4"' };
  const provenance = await passportModule.buildSyntheticPassportProvenance(source);
  const item = { id: "ctx-synthetic-dream-handoff", kind: "note", versions: [{ number: 1, title: ownerTitle, body: ownerBody, saved_at: "2026-11-04T12:05:00Z", provenance }] };
  let passportCalls = 0;
  const passportFetcher = async (path, init = {}) => {
    passportCalls += 1;
    if (passportCalls === 1) {
      assert.equal(String(path), "/api/v1/continuity/items");
      assert.equal(init.method, "POST");
      assert.equal(init.headers["If-Match"], baseSnapshot.etag);
      const posted = JSON.parse(init.body);
      assert.equal(posted.title, ownerTitle);
      assert.equal(posted.body, ownerBody);
      assert.deepEqual(posted.provenance, provenance);
      assert.equal(JSON.stringify(posted).includes(accepted.value), false, "model wording is not saved as owner wording");
      return jsonResponse(item, 201);
    }
    assert.equal(String(path), "/api/v1/continuity/items");
    assert.equal(init.method, "GET", "fresh readback is GET only");
    return new Response(JSON.stringify({ items: [item], retention: "process_session_only", recovery: "not_recovered_after_restart", vault_qualification: "not_qualified" }), {
      status: 200, headers: { "Content-Type": "application/json", ETag: '"continuity-session-synthetic-5"' },
    });
  };
  await assert.rejects(passportModule.saveSyntheticPassportContext(source, "", "", baseSnapshot, true, passportFetcher), /owner-written wording/);
  assert.equal(passportCalls, 0, "accepted model output never fills the separate Passport fields or auto-saves");
  const saved = await passportModule.saveSyntheticPassportContext(source, ownerTitle, ownerBody, baseSnapshot, true, passportFetcher);
  assert.equal(saved.item.id, item.id);
  assert.equal(saved.snapshot.etag, '"continuity-session-synthetic-5"');
  assert.equal(passportCalls, 2);
  assert.equal(provenance.source_sha256, sourceDigest);
  assert.equal(provenance.model_digest, model.digest);
  assert.equal(provenance.model_qualification_status, "not_qualified");
  assert.equal(calls.filter(({ path, method }) => path === "/api/v1/dream/synthetic/model-proposals" && method === "POST").length, 1);
  assert.ok(calls.every(({ path }) => path.startsWith("/api/v1/") && !/send|provider|paypal/i.test(path)));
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
      current = {
        ...current, state: request.decision, decision_at: "2026-11-04T12:03:00Z",
        decision_history: [{
          proposal_id: current.id, sequence: 1, decision: request.decision, review_sha256: current.review_sha256,
          occurred_at: "2026-11-04T12:03:00Z", session_only: true, proposal_only: true,
        }],
      };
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

test("lost model-proposal decision stays locked when exact readback is still pending", async () => {
  const calls = [];
  let current = localModelProposal();
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    const method = init.method ?? "GET";
    calls.push([path, method]);
    if (path === "/api/v1/dream/synthetic/model-proposals" && method === "GET") {
      return jsonResponse({ data_boundary: "process_session_only", proposals: [current], effects,
        model_qualification_status: "not_qualified", review_only: true });
    }
    if (path.endsWith("/decision") && method === "POST") {
      throw new Error("synthetic response lost before the decision outcome was known");
    }
    throw new Error(`unexpected Dream request ${method} ${path}`);
  });

  assert.equal(await session.refresh(), true);
  assert.equal(await session.decide(current.id, "accepted_as_proposal"), false);
  assert.equal(session.getSnapshot().uncertainDecisions.length, 1,
    "a still-pending GET cannot prove the late POST will not commit");
  assert.match(session.getSnapshot().notice, /UNKNOWN/);
  assert.equal(await session.decide(current.id, "accepted_as_proposal"), false);
  assert.equal(calls.filter(([, method]) => method === "POST").length, 1,
    "the same owner decision is not sent again after uncertain pending readback");
  const locked = renderToStaticMarkup(React.createElement(panelModule.DreamModelProposalCard, {
    proposal: session.getSnapshot().proposals[0], busy: false, decisionUncertain: true,
    onDecision() {}, onOpenPassport() {},
  }));
  assert.match(locked, /prior decision outcome is UNKNOWN/);
  assert.doesNotMatch(locked, /Accept as proposal|Review owner wording/);

  current = localModelProposal("rejected_as_proposal");
  assert.equal(await session.refresh(), true);
  assert.equal(session.getSnapshot().uncertainDecisions.length, 1,
    "the opposite terminal decision does not prove the attempted acceptance");
  current = localModelProposal("accepted_as_proposal");
  assert.equal(await session.refresh(), true);
  assert.equal(session.getSnapshot().uncertainDecisions.length, 0);
  assert.equal(session.getSnapshot().proposals[0].state, "accepted_as_proposal");
  assert.equal(calls.filter(([, method]) => method === "POST").length, 1);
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
  assert.equal(session.getSnapshot().grantExpiresAt, "", "a revoked grant expiry is not retained as a live authorization signal");
  assert.equal(session.getSnapshot().confirmExactRequest, false, "the prior exact-request consent cannot be reused after revocation");
  assert.equal(session.getSnapshot().proposals.length, 0);
  assert.equal(calls.filter(({ path, init }) => path.endsWith("/model-proposals") && init.method === "POST").length, 1);

  const html = renderToStaticMarkup(React.createElement(panelModule.DreamLocalModelReview, {
    session,
    snapshot: session.getSnapshot(),
  }));
  assert.match(html, /this exact Dream local-model grant was revoked before inference/);
  assert.match(html, /one-use grant and its prior consent were cleared/);
  assert.match(html, /No local model proposal is currently retained/);
  assert.doesNotMatch(html, /Accept as proposal|Reject proposal|Review owner wording in synthetic Passport/);

  const beforeBlockedActions = calls.length;
  assert.equal(await session.grantOneRun(), false, "new authorization requires a fresh exact-request confirmation");
  assert.equal(await session.analyzeOnce(), false, "revocation leaves no grant for a second inference attempt");
  assert.equal(await session.decide("dream-model-proposal-001", "accepted_as_proposal"), false, "missing output cannot be accepted");
  assert.equal(calls.length, beforeBlockedActions, "blocked recovery actions make no further API or persistence requests");
  assert.equal(calls.filter(({ path }) => path.endsWith("/decision") || path.endsWith("/edit") || path.toLowerCase().includes("passport")).length, 0);
});

test("mounted Dream review revokes a pending exact grant and discards a late fake model result", async () => {
  const calls = [];
  let finishModel;
  let modelStarted;
  const started = new Promise((resolve) => { modelStarted = resolve; });
  const pendingModel = new Promise((resolve) => { finishModel = resolve; });
  let revoked = false;
  let retained = [];
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    calls.push({ path, method: init.method ?? "GET" });
    if (path === "/api/v1/models") return jsonResponse({ runtime: "ollama", available: true, scanned_at: "2026-11-04T12:00:00Z", models: [model] });
    if (path.endsWith("/model-preview")) return jsonResponse(previewReply());
    if (path.endsWith("/model-grants")) return jsonResponse(localGrantReply(), 201);
    if (path === "/api/v1/dream/synthetic/model-proposals" && init.method === "POST") {
      assert.deepEqual(JSON.parse(init.body), { grant_id: "synthetic-one-use-grant" });
      modelStarted();
      return pendingModel;
    }
    if (path === "/api/v1/permissions/model-grants/synthetic-one-use-grant" && init.method === "DELETE") {
      revoked = true;
      return jsonResponse({ ...localGrantReply().grant, status: "revoked", revoked_at: "2026-11-04T12:01:00Z" });
    }
    if (path === "/api/v1/dream/synthetic/model-proposals" && !init.method) {
      return jsonResponse({ data_boundary: "process_session_only", proposals: retained, effects, model_qualification_status: "not_qualified", review_only: true });
    }
    throw new Error(`Unexpected synthetic Dream route ${init.method ?? "GET"} ${path}`);
  });
  const mounted = () => renderToStaticMarkup(React.createElement(panelModule.DreamLocalModelReview, {
    session, snapshot: session.getSnapshot(),
  }));

  assert.equal(await session.loadModels(), true);
  assert.equal(session.selectModel(model.name, model.digest), true);
  assert.equal(await session.previewSelectedModel(), true);
  session.setExactRequestConfirmed(true);
  assert.equal(await session.grantOneRun(), true);
  const inFlight = session.analyzeOnce();
  await started;
  const revokeButton = mounted().match(/<button[^>]*>Revoke exact one-use grant<\/button>/)?.[0];
  assert.ok(revokeButton, "the mounted review exposes the exact revoke action during inference");
  assert.doesNotMatch(revokeButton, /disabled/, "revoke remains operable while the model response is pending");
  assert.equal(await session.revokeOneRun(), true);
  assert.equal(revoked, true);
  assert.equal(session.getSnapshot().grantID, "");
  assert.equal(session.getSnapshot().preview, null, "source bytes are cleared from the local review after revocation");
  assert.equal(session.getSnapshot().confirmExactRequest, false);

  const lateProposal = localModelProposal();
  if (!revoked) retained = [lateProposal];
  finishModel(jsonResponse({ data_boundary: "process_session_only", proposals: [lateProposal], rejected: 0, effects: modelEffects, model_qualification_status: "not_qualified", review_only: true, accepted: false, persisted: false }));
  assert.equal(await inFlight, false, "late response is never accepted into the mounted review");
  assert.deepEqual(session.getSnapshot().proposals, []);
  assert.deepEqual(retained, [], "the fake service committed no proposal after revocation");
  assert.doesNotMatch(JSON.stringify(session.getSnapshot()), /The monthly service cap is USD 400 per billing month/,
    "the source quote and late model text are not retained in the UI session");
  assert.doesNotMatch(mounted(), /The monthly service cap is USD 400 per billing month/);
  assert.doesNotMatch(mounted(), /Review owner wording in synthetic Passport|Save reviewed context/);
  const beforeBlockedRetry = calls.length;
  assert.equal(await session.analyzeOnce(), false, "the revoked grant cannot be reused");
  assert.equal(await session.grantOneRun(), false, "fresh preview and explicit confirmation are required");
  assert.equal(calls.length, beforeBlockedRetry, "blocked actions issue no second model, grant, or Passport request");
  assert.equal(await session.refresh(), true, "only a read-only proposal refresh can reopen review");
  assert.deepEqual(session.getSnapshot().proposals, [], "the exact fake store still has no proposal on fresh readback");
  assert.equal(calls.filter(({ path, method }) => path.endsWith("/model-proposals") && method === "POST").length, 1);
  assert.equal(calls.filter(({ path, method }) => path.endsWith("/model-proposals") && method === "GET").length, 1);
  assert.equal(calls.filter(({ path, method }) => path.includes("passport") || method === "PUT").length, 0);
});

test("Dream pending review stays closed when an exact grant revoke receipt is misbound", async () => {
  const calls = [];
  let finishModel;
  const pendingModel = new Promise((resolve) => { finishModel = resolve; });
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    calls.push({ path, method: init.method ?? "GET" });
    if (path === "/api/v1/models") return jsonResponse({ runtime: "ollama", available: true, scanned_at: "2026-11-04T12:00:00Z", models: [model] });
    if (path.endsWith("/model-preview")) return jsonResponse(previewReply());
    if (path.endsWith("/model-grants")) return jsonResponse(localGrantReply(), 201);
    if (path === "/api/v1/dream/synthetic/model-proposals" && init.method === "POST") return pendingModel;
    if (path === "/api/v1/permissions/model-grants/synthetic-one-use-grant" && init.method === "DELETE") {
      return jsonResponse({ ...localGrantReply().grant, status: "revoked", source_sha256: "0".repeat(64) });
    }
    throw new Error(`Unexpected synthetic Dream route ${init.method ?? "GET"} ${path}`);
  });
  assert.equal(await session.loadModels(), true);
  assert.equal(session.selectModel(model.name, model.digest), true);
  assert.equal(await session.previewSelectedModel(), true);
  session.setExactRequestConfirmed(true);
  assert.equal(await session.grantOneRun(), true);
  const inFlight = session.analyzeOnce();
  assert.equal(await session.revokeOneRun(), false, "misbound receipt cannot confirm revocation");
  assert.match(session.getSnapshot().error, /revocation is unconfirmed/);
  finishModel(jsonResponse({ data_boundary: "process_session_only", proposals: [localModelProposal()], rejected: 0, effects: modelEffects, model_qualification_status: "not_qualified", review_only: true, accepted: false, persisted: false }));
  assert.equal(await inFlight, false);
  assert.equal(session.getSnapshot().preview, null);
  assert.deepEqual(session.getSnapshot().proposals, []);
  const html = renderToStaticMarkup(React.createElement(panelModule.DreamLocalModelReview, { session, snapshot: session.getSnapshot() }));
  assert.match(html, /Exact grant revocation is unconfirmed/);
  assert.doesNotMatch(html, /Review owner wording in synthetic Passport|Save reviewed context/);
  const beforeRetry = calls.length;
  assert.equal(await session.analyzeOnce(), false);
  assert.equal(calls.length, beforeRetry, "neither a failed revoke receipt nor a late model result can replay the grant");
});

test("Dream local model unavailable grant requires fresh consent and never reaches inference", async () => {
  const calls = [];
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    calls.push({ path, init });
    if (path === "/api/v1/models") return jsonResponse({ runtime: "ollama", available: true, scanned_at: "2026-11-04T12:00:00Z", models: [model] });
    if (path.endsWith("/model-preview")) return jsonResponse(previewReply());
    if (path.endsWith("/model-grants")) return jsonResponse({ error: "synthetic local grant service unavailable" }, 503);
    throw new Error(`unexpected Dream request ${init.method} ${path}`);
  });

  assert.equal(await session.loadModels(), true);
  assert.equal(session.selectModel(model.name, model.digest), true);
  assert.equal(await session.previewSelectedModel(), true);
  session.setExactRequestConfirmed(true);
  assert.equal(await session.grantOneRun(), false);
  assert.equal(session.getSnapshot().grantID, "");
  assert.equal(session.getSnapshot().grantExpiresAt, "");
  assert.equal(session.getSnapshot().confirmExactRequest, false, "failed authorization clears the prior consent");
  assert.equal(session.getSnapshot().proposals.length, 0);

  const html = renderToStaticMarkup(React.createElement(panelModule.DreamLocalModelReview, {
    session,
    snapshot: session.getSnapshot(),
  }));
  assert.match(html, /synthetic local grant service unavailable/);
  assert.match(html, /No local model proposal is currently retained/);
  assert.doesNotMatch(html, /Accept as proposal|Reject proposal|Review owner wording in synthetic Passport/);

  const beforeBlockedActions = calls.length;
  assert.equal(await session.grantOneRun(), false, "retry requires fresh exact-request consent");
  assert.equal(await session.analyzeOnce(), false, "no grant means inference is unavailable");
  assert.equal(calls.length, beforeBlockedActions, "the blocked retry does not call the grant or inference APIs");
  assert.equal(calls.filter(({ path, init }) => path.endsWith("/model-proposals") && init.method === "POST").length, 0);
  assert.equal(calls.filter(({ path }) => path.endsWith("/decision") || path.endsWith("/edit") || path.toLowerCase().includes("passport")).length, 0);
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

test("Dream local model UI rejects a preview with a shifted synthetic citation span", async () => {
  const calls = [];
  const session = new panelModule.DreamLocalModelSession(async (path) => {
    calls.push(path);
    if (path === "/api/v1/models") return jsonResponse({ runtime: "ollama", available: true, scanned_at: "2026-11-04T12:00:00Z", models: [model] });
    return jsonResponse({ ...previewReply(), selected_start_byte: 19 });
  });

  assert.equal(await session.loadModels(), true);
  assert.equal(session.selectModel(model.name, model.digest), true);
  assert.equal(await session.previewSelectedModel(), false);
  assert.match(session.getSnapshot().error, /exact Dream source, model, destination, or purpose changed/);
  assert.equal(session.getSnapshot().preview, null);
  assert.equal(session.getSnapshot().grantID, "");
  const beforeBlockedActions = calls.length;
  assert.equal(await session.grantOneRun(), false);
  assert.equal(await session.analyzeOnce(), false);
  assert.equal(calls.length, beforeBlockedActions, "tampered span cannot create a grant or call inference");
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
  assert.equal(await panelModule.buildAcceptedDreamPassportSource(accepted, [{ ...accepted, decision_history: [] }]), null, "the exact owner decision receipt must remain bound");
  assert.equal(await panelModule.buildAcceptedDreamPassportSource({ ...accepted, decision_history: [] }, [{ ...accepted, decision_history: [] }]), null, "an accepted label without a decision receipt is not an owner decision");
  assert.equal(await panelModule.buildAcceptedDreamPassportSource({ ...accepted, decision_history: [{ ...accepted.decision_history[0], review_sha256: "f".repeat(64) }] }, [{ ...accepted, decision_history: [{ ...accepted.decision_history[0], review_sha256: "f".repeat(64) }] }]), null, "a forged decision digest cannot open Passport");
  assert.equal(await panelModule.buildAcceptedDreamPassportSource({ ...accepted, quote: "changed quote" }, [{ ...accepted, quote: "changed quote" }]), null, "quote must match exact source bytes");
  await assert.rejects(passportModule.buildSyntheticPassportProvenance({
    ...source,
    model_proposal: { ...source.model_proposal, proposal_state: "accepted_as_proposal", proposal_source_sha256: "c".repeat(64) },
  }), /stale or no longer matches/);
});

test("Dream Passport handoff closes on a changed or unavailable proposal and rejects duplicate IDs", async () => {
  const accepted = localModelProposal("accepted_as_proposal");
  let current = [accepted];
  let unavailable = false;
  const calls = [];
  const session = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    calls.push([path, init.method ?? "GET"]);
    assert.equal(path, "/api/v1/dream/synthetic/model-proposals");
    assert.equal(init.method, undefined, "handoff is read-only");
    if (unavailable) return jsonResponse({ error: "synthetic proposal store unavailable" }, 503);
    return jsonResponse({ data_boundary: "process_session_only", proposals: current, effects, model_qualification_status: "not_qualified", review_only: true });
  });
  const ready = await panelModule.openAcceptedDreamPassportReview(session, accepted);
  assert.equal(ready.state, "ready");
  assert.equal(panelModule.dreamPassportReviewSelectionIsCurrent(ready.selection, session.getSnapshot()), true);

  current = [localModelProposal("accepted_as_proposal", { model_digest: "c".repeat(64) })];
  const stale = await panelModule.openAcceptedDreamPassportReview(session, accepted);
  assert.equal(stale.state, "stale", "a prior accepted card cannot open against a changed model digest");
  assert.equal(panelModule.dreamPassportReviewSelectionIsCurrent(ready.selection, session.getSnapshot()), false);
  const staleHTML = renderToStaticMarkup(React.createElement(panelModule.DreamPassportReviewGate, {
    selection: ready.selection, snapshot: session.getSnapshot(),
  }));
  assert.match(staleHTML, /changed or disappeared after selection/);
  assert.doesNotMatch(staleHTML, /Save reviewed context/);

  current = [{ ...accepted, decision_history: [] }];
  assert.equal(await session.refresh(), false, "an accepted label without its exact owner decision receipt is unreviewable");
  assert.equal((await panelModule.openAcceptedDreamPassportReview(session, accepted)).state, "unavailable");
  current = [accepted, accepted];
  assert.equal(await session.refresh(), false, "duplicate proposal IDs cannot identify one exact accepted decision");
  assert.equal((await panelModule.openAcceptedDreamPassportReview(session, accepted)).state, "unavailable");
  current = [accepted];
  assert.equal(await session.refresh(), true);
  const reopened = await panelModule.openAcceptedDreamPassportReview(session, accepted);
  assert.equal(reopened.state, "ready");
  unavailable = true;
  assert.equal(await session.refresh(), false);
  assert.equal(panelModule.dreamPassportReviewSelectionIsCurrent(reopened.selection, session.getSnapshot()), false,
    "a failed read-only proposal refresh immediately invalidates the mounted Passport review");
  const unavailableHTML = renderToStaticMarkup(React.createElement(panelModule.DreamLocalModelReview, {
    session, snapshot: session.getSnapshot(),
  }));
  assert.match(unavailableHTML, /<button[^>]*disabled=""[^>]*>Review owner wording in synthetic Passport<\/button>/,
    "the retained accepted card cannot offer an actionable Passport opening while Dream readback is unavailable");
  assert.equal((await panelModule.openAcceptedDreamPassportReview(session, accepted)).state, "unavailable");
  assert.ok(calls.every(([, method]) => method === "GET"));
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

test("Dream read-only reopen displays both deterministic marker results and the owner decision", async () => {
  const boundary = "privatepersonal_candidate_unqualified";
  const original = localModelProposal("pending_owner_review", { session_only: false, value_check_status: "markers_match" });
  const revised = reviseLocalModelProposal(original, "Owner-reviewed monthly cap", "USD 900 per billing month");
  const decided = {
    ...revised,
    state: "accepted_as_proposal",
    decision_at: "2026-11-06T12:03:00Z",
    decision_history: [{
      proposal_id: revised.id, sequence: 1, decision: "accepted_as_proposal", review_sha256: revised.review_sha256,
      occurred_at: "2026-11-06T12:03:00Z", session_only: false, proposal_only: true,
    }],
  };
  const requests = [];
  const reopened = new panelModule.DreamLocalModelSession(async (path, init = {}) => {
    requests.push([path, init.method ?? "GET"]);
    assert.equal(path, "/api/v1/dream/synthetic/model-proposals");
    assert.equal(init.method, undefined, "reopen reads the proposal without model or owner-decision writes");
    return jsonResponse({ data_boundary: boundary, proposals: [decided], effects, model_qualification_status: "not_qualified", review_only: true });
  });
  assert.equal(await reopened.refresh(), true, reopened.getSnapshot().error);
  const html = renderToStaticMarkup(React.createElement(panelModule.DreamLocalModelReview, {
    session: reopened, snapshot: reopened.getSnapshot(),
  }));
  assert.match(html, /BHG deterministic lexical marker check/);
  assert.match(html, /not model verification/);
  assert.match(html, /markers_missing/);
  assert.match(html, /Before BHG marker check:.*markers_match/);
  assert.match(html, /After BHG marker check:.*markers_missing/);
  assert.match(html, /Accepted as a proposal/);
  assert.match(html, /synthetic-only store candidate/);
  assert.deepEqual(requests, [["/api/v1/dream/synthetic/model-proposals", "GET"]]);
});

test("Dream read-only queue rejects a legacy model-asserted marker label", async () => {
  const asserted = localModelProposal("pending_owner_review", { value_check_status: "value_markers_in_source" });
  const session = new panelModule.DreamLocalModelSession(async () => jsonResponse({
    data_boundary: "process_session_only", proposals: [asserted], effects,
    model_qualification_status: "not_qualified", review_only: true,
  }));
  assert.equal(await session.refresh(), false);
  assert.equal(session.getSnapshot().proposals.length, 0);
  assert.match(session.getSnapshot().error, /invalid or write-enabled Dream model review data/);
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
