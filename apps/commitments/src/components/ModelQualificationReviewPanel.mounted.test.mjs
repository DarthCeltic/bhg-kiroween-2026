import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panelModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/src/components/ModelQualificationReviewPanel.tsx");
});

after(async () => { await vite?.close(); });

const digest = (digit) => digit.repeat(64);
const job = {
  id: "eval_synthetic_01", status: "completed", progress: { completed: true },
  model: { name: "qwen3.5:9b-q4_K_M", digest: digest("a") },
  evaluation: { summary: { runs: 1 } },
};
const policy = {
  dataset: { version: "synthetic-contract-proposals-v3-candidate", sha256: digest("b") },
  oracle_sha256: digest("c"), acceptance_policy: "bhg.local-model-acceptance.v1",
};
const eligible = {
  qualification_status: "NOT_QUALIFIED", service_qualification_status: "NOT_QUALIFIED", eligible_for_owner_review: true,
  job_id: job.id, evaluation_report_sha256: digest("d"), model_name: job.model.name, model_digest: job.model.digest,
  corpus_version: policy.dataset.version, corpus_sha256: policy.dataset.sha256,
  oracle_sha256: policy.oracle_sha256, acceptance_policy: policy.acceptance_policy,
  assessment_passed: true, blockers: [], receipt_matches_current_job: false,
};

function markup(overrides = {}) {
  const props = {
    job, policy, readiness: eligible, readinessLoading: false, readinessError: "", challenge: null,
    busy: false, reviewConfirmed: true, qualificationConfirmed: false, error: "", notice: "",
    onReviewConfirmedChange() {}, onQualificationConfirmedChange() {}, onPrepareChallenge() {},
    onComplete() {}, onCancel() {}, ...overrides,
  };
  return renderToStaticMarkup(React.createElement(panelModule.ModelQualificationReviewPanel, props));
}

test("incomplete evaluation report hides the fresh owner challenge", () => {
  const html = markup({ job: { ...job, status: "running", progress: { completed: false }, evaluation: undefined } });
  assert.match(html, /Incomplete, cancelled, failed, or missing reports remain NOT QUALIFIED/);
  assert.doesNotMatch(html, /Prepare fresh owner challenge/);
  assert.doesNotMatch(html, /Verify and record qualification/);
});

test("failed or ineligible exact assessment keeps challenge hidden and reports blockers", () => {
  const html = markup({ readiness: { ...eligible, assessment_passed: false, eligible_for_owner_review: false,
    blockers: ["matched_fact_threshold_not_met"] } });
  assert.match(html, /NOT QUALIFIED/);
  assert.match(html, /matched_fact_threshold_not_met/);
  assert.doesNotMatch(html, /Prepare fresh owner challenge/);
  assert.doesNotMatch(html, /Verify and record qualification/);
});

test("eligible successful report shows review with exact job, report, model, corpus, and oracle digests", () => {
  const html = markup();
  assert.match(html, /eval_synthetic_01/);
  assert.match(html, new RegExp(digest("d")));
  assert.match(html, new RegExp(digest("a")));
  assert.match(html, new RegExp(digest("b")));
  assert.match(html, new RegExp(digest("c")));
  assert.match(html, /Prepare fresh owner challenge/);
  assert.match(html, /I reviewed these exact synthetic evaluation, model, corpus, and oracle digests/);
});

test("challenge review is shown only when its payload and evidence bind the exact eligible report", () => {
  const challenge = {
    ceremony_id: "ceremony_synthetic_01",
    action: { action_id: `model-qualification:${digest("e")}:${digest("f")}`,
      operation: "model.qualification.qualified", account_identity: "bhg-local:model-qualification",
      payload_sha256: digest("e"), evidence_sha256: digest("f"), policy_id: "bhg.model-qualification.v1", policy_version: 1 },
    payload: { decision: "qualified", model_name: eligible.model_name, model_digest: eligible.model_digest,
      evaluation_job_id: eligible.job_id, evaluation_report_sha256: eligible.evaluation_report_sha256, confirm_exact_evidence: true },
    evidence: { corpus_version: eligible.corpus_version, corpus_sha256: eligible.corpus_sha256,
      oracle_sha256: eligible.oracle_sha256, acceptance_policy: eligible.acceptance_policy },
    expires_at: new Date(Date.now() + 60_000).toISOString(),
  };
  const html = markup({ challenge, qualificationConfirmed: true });
  assert.match(html, /Fresh challenge for this exact report/);
  assert.match(html, /Verify and record qualification/);
  assert.doesNotMatch(html, /Prepare fresh owner challenge/);
  const mismatched = markup({ challenge: { ...challenge, payload: { ...challenge.payload, evaluation_report_sha256: digest("9") } } });
  assert.doesNotMatch(mismatched, /Verify and record qualification/);
});

test("qualified state appears only after exact service receipt readback", () => {
  const receipt = {
    state: "qualified", model_name: eligible.model_name, model_digest: eligible.model_digest,
    corpus_version: eligible.corpus_version, corpus_sha256: eligible.corpus_sha256,
    oracle_sha256: eligible.oracle_sha256, acceptance_policy: eligible.acceptance_policy,
    evaluation_job_id: eligible.job_id, evaluation_report_sha256: eligible.evaluation_report_sha256,
    owner_verified: true, receipt_id: "mq_synthetic_01", receipt_sha256: digest("7"),
    recorded_at: "2026-11-12T15:00:00Z",
  };
  const html = markup({ readiness: { ...eligible, qualification_status: "qualified", service_qualification_status: "qualified", eligible_for_owner_review: false,
    receipt, receipt_matches_current_job: true } });
  assert.match(html, /Service readback confirms qualification of this exact report/);
  assert.match(html, /mq_synthetic_01/);
  assert.match(html, new RegExp(digest("7")));
  assert.doesNotMatch(html, /Prepare fresh owner challenge/);
  const mismatched = markup({ readiness: { ...eligible, qualification_status: "NOT_QUALIFIED", service_qualification_status: "qualified", eligible_for_owner_review: false,
    receipt: { ...receipt, evaluation_report_sha256: digest("8") }, receipt_matches_current_job: false } });
  assert.doesNotMatch(mismatched, /Service readback confirms qualification of this exact report/);
  assert.match(mismatched, /Service readback shows qualification from a different retained report/);
});
