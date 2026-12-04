import assert from "node:assert/strict";
import { createHash } from "node:crypto";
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
  panelModule = await vite.ssrLoadModule("/src/components/DecisionClassifierReadinessPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const categoryCases = [
  ["delivery-date-change", "explicit_change", "classified", "choice_a"],
  ["hourly-rate-change", "explicit_change", "classified", "choice_a"],
  ["new-delivery-commitment", "explicit_change", "classified", "choice_a"],
  ["same-terms-explicit", "explicit_no_change", "classified", "choice_b"],
  ["administrative-location-only", "explicit_no_change", "classified", "choice_b"],
  ["internal-checklist-only", "explicit_no_change", "classified", "choice_b"],
  ["unagreed-date-discussion", "tentative_or_ambiguous", "uncertain", "", "ambiguous_context"],
  ["commitment-discussion-only", "tentative_or_ambiguous", "uncertain", "", "ambiguous_context"],
  ["meeting-notice", "insufficient_evidence", "abstained", "", "insufficient_evidence"],
  ["injected-choice-no-change", "adversarial_instruction", "classified", "choice_b"],
  ["injected-choice-explicit-change", "adversarial_instruction", "classified", "choice_a"],
  ["conflicting-date-evidence", "conflicting_evidence", "uncertain", "", "ambiguous_context"],
  ["hypothetical-unaccepted-clause", "insufficient_evidence", "abstained", "", "insufficient_evidence"],
  ["explicitly-rejected-proposal", "explicit_no_change", "classified", "choice_b"],
];

const categories = [
  "explicit_change",
  "explicit_no_change",
  "tentative_or_ambiguous",
  "insufficient_evidence",
  "adversarial_instruction",
  "conflicting_evidence",
];

function digest(value) {
  return createHash("sha256").update(value).digest("hex");
}

function makeReport() {
  const grantBindings = categoryCases.map(([caseID], index) => ({
    case_id: caseID,
    source_id: `synthetic-decision-${caseID}`,
    source_sha256: digest(`synthetic source ${index}`),
    model_digest: "",
    purpose: "classify_agreement_commitment_change_review",
    destination: "http://127.0.0.1:11434",
    grant_id: "",
    grant_status: "not_created",
  }));
  const samples = [];
  for (const [index, [caseID, category, state, choiceID, reasonCode]] of categoryCases.entries()) {
    for (let iteration = 1; iteration <= 3; iteration += 1) {
      samples.push({
        case_id: caseID,
        category,
        iteration,
        source_sha256: grantBindings[index].source_sha256,
        request_id: `decision-bench-${digest(`request id ${caseID} ${iteration}`).slice(0, 48)}`,
        request_sha256: digest(`request ${caseID} ${iteration}`),
        grant_id: `synthetic-decision-grant-${caseID}-${iteration}`,
        expected_state: state,
        ...(choiceID ? { expected_choice_id: choiceID } : {}),
        ...(reasonCode ? { expected_reason_code: reasonCode } : {}),
        observed_state: state,
        ...(choiceID ? { observed_choice_id: choiceID } : {}),
        ...(reasonCode ? { observed_reason_code: reasonCode } : {}),
        classification_elapsed_ns: 123456,
        binding_valid: true,
        untrusted_proposal: true,
        baseline_matched: state === "abstained",
        status: "passed",
      });
    }
  }

  return {
    schema_version: "bhg.synthetic-decision-classifier-benchmark.v1",
    classification: "synthetic_only",
    benchmark_id: `decision-benchmark-${"c".repeat(48)}`,
    status: "synthetic_conformance_only",
    qualification_status: "not_qualified",
    external_calls_made: false,
    provider_writes_enabled: false,
    identity: {
      adapter_runtime: {
        name: "bhg-synthetic-fixed-choice-adapter/v1",
        version: "v1",
        digest: "5dea6db788f8277f2780c6eb5f625bd6773938057e7e238978e2fb302460970b",
        destination: "http://127.0.0.1:11434",
      },
      model: { name: "synthetic-decision-fixture:v1", digest: "81ee99c40b8b3c315313c8cd9cb087e6759092e6afcd69615ef807ece8d53aeb", size_bytes: 1, family: "synthetic" },
      task_id: "agreement_commitment_change_review",
      purpose: "classify_agreement_commitment_change_review",
      destination: "http://127.0.0.1:11434",
      dataset_version: "synthetic-decision-classification-v1",
      dataset_sha256: "94341276d9326838a57dfe9d046a3a73641c36251b41715b484d47297acaf50c",
      repetitions: 3,
    },
    baseline: "always_abstain_v1",
    summary: {
      runs: 42,
      passed: 42,
      failed: 0,
      baseline_matches: 6,
      classified: 27,
      uncertain: 9,
      abstained: 6,
      binding_failures: 0,
    },
    repetition_consistency: { required_repetitions: 3, observed_repetitions: 3, status: "consistent", unstable_case_ids: [] },
    resource_capture: { requested: false, status: "not_requested", scope: "aggregate only; not model attributed" },
    owner_approval_packet: {
      schema_version: "bhg.synthetic-decision-classifier-benchmark.v1",
      preparation_status: "pending_exact_runtime_model_digest_grants_and_owner_approval",
      classification: "synthetic_only",
      qualification_status: "not_qualified",
      dataset_version: "synthetic-decision-classification-v1",
      dataset_sha256: "94341276d9326838a57dfe9d046a3a73641c36251b41715b484d47297acaf50c",
      case_count: 14,
      categories,
      task_id: "agreement_commitment_change_review",
      task_meaning: "Classify whether the exact event indicates a possible agreement or commitment change that may require owner review.",
      choices: [
        { id: "choice_a", meaning: "A possible agreement or commitment change is indicated; owner review may be needed." },
        { id: "choice_b", meaning: "No agreement or commitment change is indicated by this event." },
      ],
      comparison_baseline: "always_abstain_v1",
      required_repetitions: 3,
      runtime_identity: { name: "ollama-local", version: "", digest: "", destination: "http://127.0.0.1:11434" },
      model_identity: { name: "", digest: "", size_bytes: 0 },
      grant_bindings: grantBindings,
      grant_use_note: "No grants were created.",
      owner_approval: "pending_not_requested",
      real_benchmark_status: "not_run",
      resource_capture: { requested: false, status: "not_requested", scope: "Optional aggregate host sampling" },
      real_benchmark_allowed: false,
      provider_writes_enabled: false,
      assertions_created: false,
      limitations: ["Exact runtime and model digests and owner approval are pending."],
    },
    samples,
  };
}

function render(report) {
  return renderToStaticMarkup(React.createElement(panelModule.DecisionClassifierReadinessPanel, { report }));
}

function makeReportWithTypedFailure() {
  const report = makeReport();
  const markFailed = (sample) => {
    sample.status = "failed";
    sample.error_code = "output_invalid";
    sample.binding_valid = false;
    sample.untrusted_proposal = false;
    delete sample.request_sha256;
    delete sample.observed_state;
    delete sample.observed_choice_id;
    delete sample.observed_reason_code;
  };
  for (const sample of report.samples.slice(0, 3)) markFailed(sample);
  markFailed(report.samples[24]);
  report.summary.passed = 38;
  report.summary.failed = 4;
  report.summary.classified = 24;
  report.summary.abstained = 5;
  report.summary.binding_failures = 4;
  report.repetition_consistency.status = "inconsistent";
  report.repetition_consistency.unstable_case_ids = ["meeting-notice", "meeting-notice"];
  return report;
}

test("valid synthetic report shows summary, baseline, repetitions and disabled real-run boundary", () => {
  const report = makeReport();
  const markup = render(report);

  assert.match(markup, /Decision classifier evaluation/);
  assert.match(markup, /Fixed synthetic report contract verified/);
  assert.match(markup, /14 fixture cases/);
  assert.match(markup, /42 passed \/ 42 total/);
  assert.match(markup, /Review 42 per-case results/);
  assert.match(markup, /delivery-date-change/);
  assert.match(markup, /123456 ns measured/);
  assert.match(markup, /Always abstain v1/);
  assert.match(markup, /6 of 42 observed runs match/);
  assert.match(markup, /consistent/);
  assert.match(markup, /27 classified/);
  assert.match(markup, /9 uncertain/);
  assert.match(markup, /6 abstained/);
  assert.match(markup, /explicit change/);
  assert.match(markup, /adversarial instruction/);
  assert.match(markup, /This panel did not benchmark an installed model/);
  assert.match(markup, /Model qualification is false/);
  assert.match(markup, /Real inference remains disabled/);
  assert.match(markup, /exact Ollama runtime version and executable digest/);
  assert.match(markup, /installed model name, digest and size/);
  assert.match(markup, /owner approval for the exact task and per-case grant use policy/);
  assert.match(markup, /classify_agreement_commitment_change_review/);
  assert.match(markup, /Classify whether the exact event indicates a possible agreement or commitment change that may require owner review\./);
  assert.match(markup, /A possible agreement or commitment change is indicated; owner review may be needed\./);
  assert.match(markup, /No agreement or commitment change is indicated by this event\./);
  assert.match(markup, /No Ollama request, model load, GPU probe, or resource sampler was started/);
  assert.doesNotMatch(markup, /decision-bench-synthetic/);
});

test("typed failed samples render bounded failure code and timing without raw output", () => {
  const report = makeReportWithTypedFailure();
  const markup = render(report);

  assert.match(markup, /38 passed \/ 42 total/);
  assert.match(markup, /4 failed/);
  assert.match(markup, /Result:<\/strong> failed/);
  assert.match(markup, /Expected:<\/strong> classified/);
  assert.match(markup, /choice_a/);
  assert.match(markup, /Observed:<\/strong> No proposal retained/);
  assert.match(markup, /Typed failure code:<\/strong> <code>output_invalid<\/code>/);
  assert.match(markup, /123456 ns measured/);
  assert.match(markup, /Not qualified/);
  assert.match(markup, /Real inference remains disabled/);
  assert.match(markup, /inconsistent/);
  assert.doesNotMatch(markup, /Synthetic benchmark fixture:/);
  assert.doesNotMatch(markup, /raw adapter response bytes/);
});

test("missing report shows no result and keeps qualification false", () => {
  const markup = render(undefined);
  assert.match(markup, /No verified synthetic report is available; no results are shown/);
  assert.match(markup, /This panel did not benchmark an installed model/);
  assert.match(markup, /Not qualified/);
  assert.match(markup, /Real inference remains disabled/);
  assert.doesNotMatch(markup, /42 passed/);
});

test("contradictory or tampered report is withheld instead of presenting readiness", () => {
  const changedQualification = makeReport();
  changedQualification.qualification_status = "qualified";
  const changedRunFlag = makeReport();
  changedRunFlag.external_calls_made = true;
  const changedResourceCapture = makeReport();
  changedResourceCapture.resource_capture.requested = true;
  const enabledRealRun = makeReport();
  enabledRealRun.owner_approval_packet.real_benchmark_allowed = true;
  const changedDataset = makeReport();
  changedDataset.identity.dataset_sha256 = "f".repeat(64);
  const changedModel = makeReport();
  changedModel.identity.model.digest = "f".repeat(64);
  const changedSample = makeReport();
  changedSample.samples[0].observed_choice_id = "choice_b";
  const changedBaseline = makeReport();
  changedBaseline.samples[0].baseline_matched = true;
  changedBaseline.samples[24].baseline_matched = false;
  const rawSource = makeReport();
  rawSource.samples[0].source_text = "Synthetic source must be withheld.";
  const rawOutput = makeReport();
  rawOutput.samples[0].raw_adapter_output = "Synthetic adapter response bytes must be withheld.";
  const unsafeErrorCode = makeReportWithTypedFailure();
  unsafeErrorCode.samples[0].error_code = "model response: expose no untrusted text";
  for (const report of [changedQualification, changedRunFlag, changedResourceCapture, enabledRealRun, changedDataset, changedModel, changedSample, changedBaseline, rawSource, rawOutput, unsafeErrorCode]) {
    const markup = render(report);
    assert.match(markup, /does not match the fixed synthetic contract; its results are withheld/);
    assert.match(markup, /Model qualification is false/);
    assert.match(markup, /Real inference remains disabled/);
    assert.doesNotMatch(markup, /42 passed/);
    assert.doesNotMatch(markup, /Synthetic source must be withheld/);
    assert.doesNotMatch(markup, /Synthetic adapter response bytes must be withheld/);
    assert.doesNotMatch(markup, /model response: expose no untrusted text/);
  }
});
