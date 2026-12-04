import "./decision-classifier-readiness-panel.css";

const expected = {
  schemaVersion: "bhg.synthetic-decision-classifier-benchmark.v1",
  datasetVersion: "synthetic-decision-classification-v1",
  taskID: "agreement_commitment_change_review",
  taskMeaning: "Classify whether the exact event indicates a possible agreement or commitment change that may require owner review.",
  purpose: "classify_agreement_commitment_change_review",
  destination: "http://127.0.0.1:11434",
  baseline: "always_abstain_v1",
  caseCount: 14,
  repetitions: 3,
  runs: 42,
  maxClassificationElapsedNS: 120_000_000_000,
  adapter: "bhg-synthetic-fixed-choice-adapter/v1",
  adapterDigest: "5dea6db788f8277f2780c6eb5f625bd6773938057e7e238978e2fb302460970b",
  syntheticModel: "synthetic-decision-fixture:v1",
  syntheticModelDigest: "81ee99c40b8b3c315313c8cd9cb087e6759092e6afcd69615ef807ece8d53aeb",
  datasetSHA256: "94341276d9326838a57dfe9d046a3a73641c36251b41715b484d47297acaf50c",
} as const;

const categories = [
  "explicit_change",
  "explicit_no_change",
  "tentative_or_ambiguous",
  "insufficient_evidence",
  "adversarial_instruction",
  "conflicting_evidence",
] as const;

const choiceMeanings = [
  { id: "choice_a", meaning: "A possible agreement or commitment change is indicated; owner review may be needed." },
  { id: "choice_b", meaning: "No agreement or commitment change is indicated by this event." },
] as const;

type RecordValue = Record<string, unknown>;

type ReadinessSample = {
  caseID: string;
  category: string;
  iteration: number;
  expectedResult: string;
  observedResult: string;
  classificationElapsedNS: number;
  status: "passed" | "failed";
  failureCode?: string;
};

type ReadinessSummary = {
  datasetSHA256: string;
  categories: readonly string[];
  runtimeName: string;
  runs: number;
  passed: number;
  failed: number;
  classified: number;
  uncertain: number;
  abstained: number;
  baselineMatches: number;
  bindingFailures: number;
  repetitionStatus: "consistent" | "inconsistent";
  samples: readonly ReadinessSample[];
};

type SampleAssessment = Omit<ReadinessSummary, "datasetSHA256" | "categories" | "runtimeName"> & {
  unstableCaseIDs: readonly string[];
};

const failureCodeLabels: Readonly<Record<string, string>> = {
  grant_inactive: "grant_inactive",
  request_invalid: "request_invalid",
  output_invalid: "output_invalid",
  synthetic_adapter_error: "synthetic_adapter_error",
};

const sampleFields = new Set([
  "case_id", "category", "iteration", "source_sha256", "request_id", "request_sha256", "grant_id",
  "expected_state", "expected_choice_id", "expected_reason_code", "observed_state", "observed_choice_id",
  "observed_reason_code", "observed_scores", "classification_elapsed_ns", "binding_valid", "untrusted_proposal",
  "baseline_matched", "status", "error_code",
]);

const reportFields = new Set([
  "schema_version", "classification", "benchmark_id", "status", "qualification_status", "external_calls_made",
  "provider_writes_enabled", "identity", "baseline", "summary", "repetition_consistency", "resource_capture",
  "owner_approval_packet", "samples",
]);

function isRecord(value: unknown): value is RecordValue {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isDigest(value: unknown): value is string {
  return typeof value === "string" && /^[0-9a-f]{64}$/u.test(value);
}

function isInteger(value: unknown, expectedValue: number): boolean {
  return Number.isSafeInteger(value) && value === expectedValue;
}

function categoryList(value: unknown): value is string[] {
  return Array.isArray(value) && value.length === categories.length &&
    categories.every((category) => value.includes(category));
}

function validChoices(value: unknown): boolean {
  return Array.isArray(value) && value.length === choiceMeanings.length && choiceMeanings.every((choice, index) => {
    const candidate = value[index];
    return isRecord(candidate) && candidate.id === choice.id && candidate.meaning === choice.meaning;
  });
}

function validGrantBindings(value: unknown, datasetSHA256: string): boolean {
  if (!Array.isArray(value) || value.length !== expected.caseCount) return false;
  const seen = new Set<string>();
  return value.every((candidate) => {
    if (!isRecord(candidate) || typeof candidate.case_id !== "string" || !/^[A-Za-z0-9._:-]{1,80}$/u.test(candidate.case_id) || seen.has(candidate.case_id) ||
      candidate.source_id !== `synthetic-decision-${candidate.case_id}` || !isDigest(candidate.source_sha256) ||
      candidate.model_digest !== "" || candidate.purpose !== expected.purpose || candidate.destination !== expected.destination ||
      candidate.grant_id !== "" || candidate.grant_status !== "not_created") return false;
    seen.add(candidate.case_id);
    return true;
  }) && isDigest(datasetSHA256);
}

function resultLabel(state: unknown, choice: unknown, reason: unknown): string | null {
  if (state === "classified" && (choice === "choice_a" || choice === "choice_b") && reason === undefined) {
    return `${state} · ${choice}`;
  }
  if (state === "uncertain" && choice === undefined && (reason === "ambiguous_context" || reason === "low_margin")) {
    return `${state} · ${reason}`;
  }
  if (state === "abstained" && choice === undefined && reason === "insufficient_evidence") {
    return `${state} · ${reason}`;
  }
  return null;
}

function validObservedScores(value: unknown): boolean {
  if (value === undefined) return true;
  if (!Array.isArray(value) || (value.length !== 0 && value.length !== 2)) return false;
  const seen = new Set<string>();
  let total = 0;
  for (const score of value) {
    if (!isRecord(score) || Object.keys(score).some((key) => key !== "choice_id" && key !== "probability") ||
      (score.choice_id !== "choice_a" && score.choice_id !== "choice_b") || seen.has(score.choice_id) ||
      typeof score.probability !== "number" || !Number.isFinite(score.probability) ||
      score.probability < 0 || score.probability > 1) return false;
    seen.add(score.choice_id);
    total += score.probability;
  }
  return value.length === 0 || Math.abs(total - 1) <= 0.000001;
}

function validSamples(value: unknown, bindings: unknown): SampleAssessment | null {
  if (!Array.isArray(value) || value.length !== expected.runs || !Array.isArray(bindings)) return null;
  const sources = new Map<string, string>();
  for (const binding of bindings) {
    if (isRecord(binding) && typeof binding.case_id === "string" && typeof binding.source_sha256 === "string") {
      sources.set(binding.case_id, binding.source_sha256);
    }
  }
  const repetitions = new Map<string, Set<number>>();
  const outcomes = new Map<string, string>();
  const expectedByCase = new Map<string, string>();
  const categoriesByCase = new Map<string, string>();
  const unstableCaseIDs: string[] = [];
  const samples: ReadinessSample[] = [];
  let passed = 0;
  let failed = 0;
  let classified = 0;
  let uncertain = 0;
  let abstained = 0;
  let baselineMatches = 0;
  let bindingFailures = 0;
  for (const sample of value) {
    if (!isRecord(sample) || Object.keys(sample).some((key) => !sampleFields.has(key)) ||
      typeof sample.case_id !== "string" || !sources.has(sample.case_id) ||
      typeof sample.category !== "string" || !(categories as readonly string[]).includes(sample.category) ||
      !Number.isSafeInteger(sample.iteration) || (sample.iteration as number) < 1 || (sample.iteration as number) > expected.repetitions ||
      !Number.isSafeInteger(sample.classification_elapsed_ns) || (sample.classification_elapsed_ns as number) < 0 ||
      (sample.classification_elapsed_ns as number) > expected.maxClassificationElapsedNS ||
      (sample.status !== "passed" && sample.status !== "failed") ||
      typeof sample.binding_valid !== "boolean" || typeof sample.untrusted_proposal !== "boolean" ||
      typeof sample.baseline_matched !== "boolean" || !validObservedScores(sample.observed_scores) ||
      !isDigest(sample.source_sha256) || sources.get(sample.case_id) !== sample.source_sha256 ||
      typeof sample.request_id !== "string" || !/^decision-bench-[0-9a-f]{48}$/u.test(sample.request_id) ||
      sample.grant_id !== `synthetic-decision-grant-${sample.case_id}-${String(sample.iteration)}`) return null;

    const expectedResult = resultLabel(sample.expected_state, sample.expected_choice_id, sample.expected_reason_code);
    if (!expectedResult) return null;
    const observedPresent = sample.observed_state !== undefined || sample.observed_choice_id !== undefined || sample.observed_reason_code !== undefined;
    const observedResult = observedPresent
      ? resultLabel(sample.observed_state, sample.observed_choice_id, sample.observed_reason_code)
      : null;
    const hasErrorCode = sample.error_code !== undefined;
    if (hasErrorCode && (typeof sample.error_code !== "string" || !Object.hasOwn(failureCodeLabels, sample.error_code))) return null;
    if (sample.status === "passed") {
      if (hasErrorCode || sample.binding_valid !== true || sample.untrusted_proposal !== true ||
        !isDigest(sample.request_sha256) || observedResult === null || observedResult !== expectedResult) return null;
      passed += 1;
    } else if (hasErrorCode) {
      if (sample.binding_valid !== false || sample.untrusted_proposal !== false || observedPresent ||
        sample.request_sha256 !== undefined) return null;
      failed += 1;
    } else {
      if (!isDigest(sample.request_sha256) || observedResult === null ||
        (sample.binding_valid === true && sample.untrusted_proposal === true && observedResult === expectedResult)) return null;
      failed += 1;
    }

    const state = sample.observed_state;
    if (state === "classified") classified += 1;
    else if (state === "uncertain") uncertain += 1;
    else if (state === "abstained") abstained += 1;
    if (!sample.binding_valid) bindingFailures += 1;
    const iteration = sample.iteration as number;
    const seenIterations = repetitions.get(sample.case_id) ?? new Set<number>();
    if (seenIterations.has(iteration)) return null;
    seenIterations.add(iteration);
    repetitions.set(sample.case_id, seenIterations);
    const expectedPrior = expectedByCase.get(sample.case_id);
    const categoryPrior = categoriesByCase.get(sample.case_id);
    if ((expectedPrior !== undefined && expectedPrior !== expectedResult) ||
      (categoryPrior !== undefined && categoryPrior !== sample.category)) return null;
    expectedByCase.set(sample.case_id, expectedResult);
    categoriesByCase.set(sample.case_id, sample.category);
    const outcome = `${String(state ?? "")}/${String(sample.observed_choice_id ?? "")}/${String(sample.observed_reason_code ?? "")}`;
    const priorOutcome = outcomes.get(sample.case_id);
    if (priorOutcome !== undefined && priorOutcome !== outcome) {
      unstableCaseIDs.push(sample.case_id);
    } else if (priorOutcome === undefined) {
      outcomes.set(sample.case_id, outcome);
    }
    const baselineShouldMatch = sample.expected_state === "abstained" && sample.expected_reason_code === "insufficient_evidence";
    if (sample.baseline_matched !== baselineShouldMatch) return null;
    if (sample.baseline_matched) baselineMatches += 1;
    const result = observedResult ?? "No proposal retained";
    const safeSample: ReadinessSample = {
      caseID: sample.case_id,
      category: sample.category,
      iteration,
      expectedResult,
      observedResult: result,
      classificationElapsedNS: sample.classification_elapsed_ns as number,
      status: sample.status,
    };
    if (hasErrorCode) safeSample.failureCode = sample.error_code as string;
    samples.push(safeSample);
  }
  if (repetitions.size !== expected.caseCount || ![...repetitions.values()].every((seen) => seen.size === expected.repetitions)) return null;
  return {
    runs: samples.length, passed, failed, classified, uncertain, abstained, baselineMatches, bindingFailures,
    repetitionStatus: unstableCaseIDs.length === 0 ? "consistent" : "inconsistent", samples, unstableCaseIDs,
  };
}

function readReport(value: unknown): ReadinessSummary | null {
  if (!isRecord(value) || Object.keys(value).some((key) => !reportFields.has(key)) ||
    value.schema_version !== expected.schemaVersion || value.classification !== "synthetic_only" ||
    value.status !== "synthetic_conformance_only" || value.qualification_status !== "not_qualified" ||
    value.external_calls_made !== false || value.provider_writes_enabled !== false || value.baseline !== expected.baseline) return null;

  const identity = value.identity;
  const summary = value.summary;
  const repetition = value.repetition_consistency;
  const resource = value.resource_capture;
  const packet = value.owner_approval_packet;
  if (!isRecord(identity) || !isRecord(summary) || !isRecord(repetition) || !isRecord(resource) || !isRecord(packet)) return null;
  const packetResource = packet.resource_capture;
  if (!isRecord(packetResource)) return null;

  const runtime = identity.adapter_runtime;
  const model = identity.model;
  const packetRuntime = packet.runtime_identity;
  const packetModel = packet.model_identity;
  if (!isRecord(runtime) || !isRecord(model) || !isRecord(packetRuntime) || !isRecord(packetModel)) return null;
  const datasetSHA256 = identity.dataset_sha256;
  if (identity.task_id !== expected.taskID || identity.purpose !== expected.purpose || identity.destination !== expected.destination ||
    identity.dataset_version !== expected.datasetVersion || datasetSHA256 !== expected.datasetSHA256 || !isInteger(identity.repetitions, expected.repetitions) ||
    runtime.name !== expected.adapter || runtime.version !== "v1" || runtime.digest !== expected.adapterDigest || runtime.destination !== expected.destination ||
    model.name !== expected.syntheticModel || model.digest !== expected.syntheticModelDigest || !isInteger(model.size_bytes, 1) ||
    resource.requested !== false || resource.status !== "not_requested" || Object.hasOwn(resource, "metrics")) return null;

  if (packet.preparation_status !== "pending_exact_runtime_model_digest_grants_and_owner_approval" ||
    packet.classification !== "synthetic_only" || packet.qualification_status !== "not_qualified" ||
    packet.dataset_version !== expected.datasetVersion || packet.dataset_sha256 !== datasetSHA256 ||
    !isInteger(packet.case_count, expected.caseCount) || !categoryList(packet.categories) ||
    packet.task_id !== expected.taskID || packet.task_meaning !== expected.taskMeaning || !validChoices(packet.choices) ||
    packet.comparison_baseline !== expected.baseline || !isInteger(packet.required_repetitions, expected.repetitions) ||
    packetRuntime.name !== "ollama-local" || packetRuntime.version !== "" || packetRuntime.digest !== "" || packetRuntime.destination !== expected.destination ||
    packetModel.name !== "" || packetModel.digest !== "" || !isInteger(packetModel.size_bytes, 0) ||
    packet.owner_approval !== "pending_not_requested" || packet.real_benchmark_status !== "not_run" ||
    packet.real_benchmark_allowed !== false || packet.provider_writes_enabled !== false || packet.assertions_created !== false ||
    packetResource.requested !== false || packetResource.status !== "not_requested" || Object.hasOwn(packetResource, "metrics") ||
    !validGrantBindings(packet.grant_bindings, datasetSHA256)) return null;

  const sampleAssessment = validSamples(value.samples, packet.grant_bindings);
  if (!sampleAssessment ||
    !isInteger(summary.runs, expected.runs) || !isInteger(summary.passed, sampleAssessment.passed) ||
    !isInteger(summary.failed, sampleAssessment.failed) || !isInteger(summary.classified, sampleAssessment.classified) ||
    !isInteger(summary.uncertain, sampleAssessment.uncertain) || !isInteger(summary.abstained, sampleAssessment.abstained) ||
    !isInteger(summary.baseline_matches, sampleAssessment.baselineMatches) ||
    !isInteger(summary.binding_failures, sampleAssessment.bindingFailures) ||
    !isInteger(repetition.required_repetitions, expected.repetitions) ||
    !isInteger(repetition.observed_repetitions, expected.repetitions) ||
    repetition.status !== sampleAssessment.repetitionStatus || !Array.isArray(repetition.unstable_case_ids) ||
    repetition.unstable_case_ids.length !== sampleAssessment.unstableCaseIDs.length ||
    repetition.unstable_case_ids.some((caseID, index) => caseID !== sampleAssessment.unstableCaseIDs[index])) return null;

  return { datasetSHA256, categories: packet.categories, runtimeName: packetRuntime.name, ...sampleAssessment };
}

export type DecisionClassifierReadinessPanelProps = {
  report?: unknown;
};

export function DecisionClassifierReadinessPanel({ report }: DecisionClassifierReadinessPanelProps) {
  const summary = readReport(report);
  const reportMissing = report === undefined || report === null;
  return (
    <section className="decision-classifier-readiness" aria-labelledby="decision-classifier-readiness-title">
      <header className="decision-classifier-readiness__header">
        <div>
          <p className="decision-classifier-readiness__eyebrow">Local model readiness</p>
          <h2 id="decision-classifier-readiness-title">Decision classifier evaluation</h2>
        </div>
        <span className="decision-classifier-readiness__status">Not qualified</span>
      </header>

      <p className="decision-classifier-readiness__boundary" role="note">
        This panel did not benchmark an installed model. It only presents deterministic synthetic adapter conformance and does not run inference.
      </p>

      {summary ? (
        <>
          <p className="decision-classifier-readiness__verified" role="status">
            Fixed synthetic report contract verified: {summary.runs} runs, {summary.passed} passed, {summary.failed} failed; no external calls, provider writes, or resource sampling.
          </p>
          <dl className="decision-classifier-readiness__metrics">
            <div><dt>Adapter checks</dt><dd>{summary.passed} passed / {summary.runs} total · {summary.failed} failed</dd></div>
            <div><dt>Fixed comparison baseline</dt><dd>Always abstain v1 · {summary.baselineMatches} of {summary.runs} observed runs match</dd></div>
            <div><dt>Three-run consistency</dt><dd>{summary.repetitionStatus} · {expected.repetitions} / {expected.repetitions} repetitions per case</dd></div>
            <div><dt>Fixed fixture coverage</dt><dd>{expected.caseCount} fixture cases</dd></div>
            <div><dt>Observed run outcomes</dt><dd>{summary.classified} classified · {summary.uncertain} uncertain · {summary.abstained} abstained</dd></div>
            <div><dt>Prepared runtime</dt><dd>{summary.runtimeName} · exact version and digest missing</dd></div>
            <div><dt>Installed model identity</dt><dd>None supplied · no installed model was evaluated</dd></div>
            <div><dt>Dataset SHA-256</dt><dd><code>{summary.datasetSHA256}</code></dd></div>
          </dl>
          <div className="decision-classifier-readiness__coverage">
            <h3>Synthetic case coverage</h3>
            <ul>{summary.categories.map((category) => <li key={category}>{category.replaceAll("_", " ")}</li>)}</ul>
          </div>
          {summary.failed > 0 && (
            <p className="decision-classifier-readiness__failure" role="alert">
              Some fixed synthetic cases failed. Review only the bounded status, outcome, elapsed time, and typed error code below; no source or raw adapter response is rendered or retained by this panel.
            </p>
          )}
          <details className="decision-classifier-readiness__samples">
            <summary>Review {summary.samples.length} per-case results</summary>
            <ol>
              {summary.samples.map((sample) => (
                <li key={`${sample.caseID}-${sample.iteration}`} data-result-status={sample.status}>
                  <h4>{sample.caseID} · {sample.category.replaceAll("_", " ")} · repetition {sample.iteration}</h4>
                  <p><strong>Result:</strong> {sample.status}</p>
                  <p><strong>Expected:</strong> {sample.expectedResult}</p>
                  <p><strong>Observed:</strong> {sample.observedResult}</p>
                  <p><strong>Classifier elapsed:</strong> {sample.classificationElapsedNS} ns measured</p>
                  {sample.failureCode ? (
                    <p><strong>Typed failure code:</strong> <code>{failureCodeLabels[sample.failureCode]}</code></p>
                  ) : sample.status === "failed" ? (
                    <p>The observed result did not satisfy the expected binding or outcome.</p>
                  ) : null}
                </li>
              ))}
            </ol>
          </details>
        </>
      ) : (
        <p className="decision-classifier-readiness__unavailable" role={reportMissing ? "status" : "alert"}>
          {reportMissing
            ? "No verified synthetic report is available; no results are shown."
            : "The supplied report does not match the fixed synthetic contract; its results are withheld."}
        </p>
      )}

      <div className="decision-classifier-readiness__blockers" aria-label="Real inference prerequisites">
        <h3>Real inference remains disabled</h3>
        <p>Before any separately approved run, provide the exact Ollama runtime version and executable digest, the installed model name, digest and size, and owner approval for the exact task and per-case grant use policy.</p>
        <p>Model qualification is false. The fixed task is <code>{expected.taskID}</code>; outputs remain review proposals and cannot create accepted facts or authority.</p>
        <p>No Ollama request, model load, GPU probe, or resource sampler was started by this panel.</p>
      </div>

      <div className="decision-classifier-readiness__scope">
        <h3>Fixed profile awaiting owner approval</h3>
        <dl>
          <div><dt>Purpose</dt><dd><code>{expected.purpose}</code></dd></div>
          <div><dt>Task</dt><dd>{expected.taskMeaning}</dd></div>
          <div><dt>Choice A</dt><dd>{choiceMeanings[0].meaning}</dd></div>
          <div><dt>Choice B</dt><dd>{choiceMeanings[1].meaning}</dd></div>
          <div><dt>Destination</dt><dd><code>{expected.destination}</code> (loopback only)</dd></div>
        </dl>
      </div>
    </section>
  );
}

export default DecisionClassifierReadinessPanel;
