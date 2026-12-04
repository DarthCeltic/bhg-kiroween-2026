import type { ReactNode } from "react";

export type ModelQualificationReceiptSummary = {
  state: string;
  model_name: string;
  model_digest: string;
  corpus_version: string;
  corpus_sha256: string;
  oracle_sha256: string;
  acceptance_policy: string;
  evaluation_job_id: string;
  evaluation_report_sha256: string;
  owner_verified: boolean;
  receipt_id: string;
  receipt_sha256: string;
  recorded_at: string;
};

export type ModelQualificationReadiness = {
  qualification_status: "NOT_QUALIFIED" | "qualified";
  service_qualification_status: "NOT_QUALIFIED" | "qualified";
  eligible_for_owner_review: boolean;
  job_id: string;
  evaluation_report_sha256?: string;
  model_name: string;
  model_digest: string;
  corpus_version: string;
  corpus_sha256: string;
  oracle_sha256: string;
  acceptance_policy: string;
  assessment_passed: boolean;
  blockers: string[];
  receipt?: ModelQualificationReceiptSummary;
  receipt_matches_current_job: boolean;
};

export type ModelQualificationPolicyIdentity = {
  dataset: { version: string; sha256: string };
  oracle_sha256: string;
  acceptance_policy: string;
};

export type ModelQualificationJobIdentity = {
  id: string;
  status: string;
  progress?: { completed: boolean };
  model: { name: string; digest: string };
  evaluation?: unknown;
};

export type ModelQualificationChallengeSummary = {
  ceremony_id: string;
  action: {
    action_id: string;
    operation: string;
    account_identity: string;
    payload_sha256: string;
    evidence_sha256: string;
    policy_id: string;
    policy_version: number;
  };
  payload: Record<string, unknown>;
  evidence: Record<string, unknown>;
  expires_at: string;
};

type ModelQualificationReviewPanelProps = {
  job: ModelQualificationJobIdentity | null;
  policy: ModelQualificationPolicyIdentity | null;
  readiness: ModelQualificationReadiness | null;
  readinessLoading: boolean;
  readinessError: string;
  challenge: ModelQualificationChallengeSummary | null;
  busy: boolean;
  reviewConfirmed: boolean;
  qualificationConfirmed: boolean;
  error: string;
  notice: string;
  onReviewConfirmedChange: (confirmed: boolean) => void;
  onQualificationConfirmedChange: (confirmed: boolean) => void;
  onPrepareChallenge: () => void;
  onComplete: () => void;
  onCancel: () => void;
};

function validDigest(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}

function validReceiptID(value: unknown): value is string {
  return typeof value === "string" && /^[\x21-\x7e]{1,128}$/.test(value);
}

function exactReadinessMatches(
  job: ModelQualificationJobIdentity,
  policy: ModelQualificationPolicyIdentity,
  readiness: ModelQualificationReadiness,
): boolean {
  return readiness.job_id === job.id && readiness.model_name === job.model.name &&
    readiness.model_digest === job.model.digest && validDigest(readiness.model_digest) &&
    readiness.corpus_version === policy.dataset.version && readiness.corpus_sha256 === policy.dataset.sha256 &&
    readiness.oracle_sha256 === policy.oracle_sha256 && readiness.acceptance_policy === policy.acceptance_policy &&
    validDigest(readiness.corpus_sha256) && validDigest(readiness.oracle_sha256) &&
    validDigest(readiness.evaluation_report_sha256);
}

export function isModelQualificationReadinessForJob(
  value: unknown,
  job: ModelQualificationJobIdentity,
  policy: ModelQualificationPolicyIdentity,
): value is ModelQualificationReadiness {
  if (!value || typeof value !== "object") return false;
  const readiness = value as ModelQualificationReadiness;
  return (readiness.qualification_status === "NOT_QUALIFIED" || readiness.qualification_status === "qualified") &&
    (readiness.service_qualification_status === "NOT_QUALIFIED" || readiness.service_qualification_status === "qualified") &&
    typeof readiness.eligible_for_owner_review === "boolean" && typeof readiness.assessment_passed === "boolean" &&
    Array.isArray(readiness.blockers) && readiness.blockers.every((blocker) => typeof blocker === "string") &&
    typeof readiness.receipt_matches_current_job === "boolean" && exactReadinessMatches(job, policy, readiness);
}

function exactChallengeMatches(
  challenge: ModelQualificationChallengeSummary | null,
  readiness: ModelQualificationReadiness,
): boolean {
  if (!challenge || !challenge.ceremony_id || challenge.action.operation !== "model.qualification.qualified" ||
      challenge.action.account_identity !== "bhg-local:model-qualification" ||
      challenge.action.policy_id !== "bhg.model-qualification.v1" || challenge.action.policy_version !== 1 ||
      !validDigest(challenge.action.payload_sha256) || !validDigest(challenge.action.evidence_sha256) ||
      !Number.isFinite(Date.parse(challenge.expires_at)) || Date.parse(challenge.expires_at) <= Date.now()) return false;
  return challenge.payload.decision === "qualified" && challenge.payload.model_name === readiness.model_name &&
    challenge.payload.model_digest === readiness.model_digest && challenge.payload.evaluation_job_id === readiness.job_id &&
    challenge.payload.evaluation_report_sha256 === readiness.evaluation_report_sha256 &&
    challenge.payload.confirm_exact_evidence === true &&
    challenge.evidence.corpus_version === readiness.corpus_version && challenge.evidence.corpus_sha256 === readiness.corpus_sha256 &&
    challenge.evidence.oracle_sha256 === readiness.oracle_sha256 &&
    challenge.evidence.acceptance_policy === readiness.acceptance_policy;
}

function Detail({ label, value }: { label: string; value: string }): ReactNode {
  return <div><dt>{label}</dt><dd><code>{value}</code></dd></div>;
}

export function ModelQualificationReviewPanel(props: ModelQualificationReviewPanelProps) {
  const job = props.job;
  const policy = props.policy;
  const completedReport = Boolean(job && job.status === "completed" && job.progress?.completed === true && job.evaluation);
  const readinessMatches = Boolean(job && policy && props.readiness && exactReadinessMatches(job, policy, props.readiness));
  const readiness = readinessMatches ? props.readiness : null;
  const eligible = Boolean(completedReport && readiness && readiness.assessment_passed && readiness.eligible_for_owner_review &&
    readiness.qualification_status === "NOT_QUALIFIED");
  const challengeMatches = Boolean(eligible && readiness && exactChallengeMatches(props.challenge, readiness));
  const receipt = readiness?.receipt;
  const serviceReceiptValid = Boolean(readiness?.service_qualification_status === "qualified" && readiness.receipt?.state === "qualified" &&
    readiness.receipt.owner_verified && readiness.receipt.model_name === readiness.model_name &&
    readiness.receipt.model_digest === readiness.model_digest && readiness.receipt.corpus_version === readiness.corpus_version &&
    readiness.receipt.corpus_sha256 === readiness.corpus_sha256 && readiness.receipt.oracle_sha256 === readiness.oracle_sha256 &&
    readiness.receipt.acceptance_policy === readiness.acceptance_policy && validDigest(readiness.receipt.evaluation_report_sha256) &&
    validDigest(readiness.receipt.receipt_sha256) && validReceiptID(readiness.receipt.receipt_id));
  const receiptMatchesCurrentReport = Boolean(readiness && receipt && serviceReceiptValid && readiness.qualification_status === "qualified" &&
    readiness.receipt_matches_current_job && receipt.evaluation_job_id === readiness.job_id &&
    receipt.evaluation_report_sha256 === readiness.evaluation_report_sha256);
  const canPrepare = Boolean(eligible && !props.challenge && props.reviewConfirmed && !props.busy);
  const canComplete = Boolean(challengeMatches && props.qualificationConfirmed && !props.busy);

  return (
    <section className="wb-model-qualification" aria-labelledby="wb-model-qualification-title">
      <div className="wb-model-evaluation-heading">
        <div><span className="wb-overline">SERVICE-OWNED MODEL QUALIFICATION</span><h4 id="wb-model-qualification-title">Review exact evaluation</h4></div>
        <span className="wb-evaluation-status">{readiness?.service_qualification_status === "qualified" ? "SERVICE QUALIFIED" : "NOT QUALIFIED"}</span>
      </div>
      {!job || !completedReport ? (
        <p className="wb-fineprint" role="status">A completed, retained evaluation report is required. Incomplete, cancelled, failed, or missing reports remain NOT QUALIFIED; no owner challenge is available.</p>
      ) : props.readinessLoading ? (
        <p className="wb-fineprint" role="status">The protected service is checking this exact report against the adopted corpus, oracle, and frozen qualification policy. No owner challenge is available during the check.</p>
      ) : props.readinessError ? (
        <p className="wb-analysis-result error" role="alert">{props.readinessError} No owner challenge is available.</p>
      ) : !readiness ? (
        <p className="wb-fineprint" role="status">The service did not return matching report and policy identities. This report remains NOT QUALIFIED; no owner challenge is available.</p>
      ) : (
        <>
          <p className="wb-permission-copy">The protected service assessed this retained, synthetic-only report. A passing assessment is only eligibility for a separate fresh owner decision; it does not grant source access or permit inference.</p>
          <dl className="wb-model-qualification-identities">
            <Detail label="Evaluation job" value={readiness.job_id} />
            <Detail label="Evaluation report SHA-256" value={readiness.evaluation_report_sha256 ?? "unavailable"} />
            <Detail label="Model" value={`${readiness.model_name} · ${readiness.model_digest}`} />
            <Detail label="Corpus" value={`${readiness.corpus_version} · ${readiness.corpus_sha256}`} />
            <Detail label="Oracle packet SHA-256" value={readiness.oracle_sha256} />
            <Detail label="Acceptance policy" value={readiness.acceptance_policy} />
          </dl>
          <p className="wb-model-qualification-assessment" role="status">Current report assessment: <strong>{readiness.assessment_passed ? "PASS" : "NOT QUALIFIED"}</strong> · current report status: <strong>{readiness.qualification_status}</strong> · service model status: <strong>{readiness.service_qualification_status}</strong></p>
          {readiness.blockers.length > 0 && <details className="wb-model-qualification-blockers"><summary>Qualification blockers ({readiness.blockers.length})</summary><ul>{readiness.blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}</ul></details>}
          {serviceReceiptValid && readiness.receipt && <div className="wb-model-qualification-receipt" role="status">
            <strong>{receiptMatchesCurrentReport ? "Service readback confirms qualification of this exact report." : "Service readback shows qualification from a different retained report."}</strong>
            <p>Receipt {readiness.receipt.receipt_id} · SHA-256 {readiness.receipt.receipt_sha256}</p>
            <p>Qualified from job {readiness.receipt.evaluation_job_id} · report SHA-256 {readiness.receipt.evaluation_report_sha256} · recorded {readiness.receipt.recorded_at}.</p>
            {!receiptMatchesCurrentReport && <p>The current report remains NOT QUALIFIED by this receipt. No new owner action is offered while the exact model is already qualified under the current policy.</p>}
          </div>}
          {eligible && !props.challenge && <>
            <label className="wb-model-qualification-confirm"><input type="checkbox" checked={props.reviewConfirmed} disabled={props.busy} onChange={(event) => props.onReviewConfirmedChange(event.target.checked)} /><span>I reviewed these exact synthetic evaluation, model, corpus, and oracle digests and want a fresh owner challenge.</span></label>
            <button className="wb-button secondary" type="button" onClick={props.onPrepareChallenge} disabled={!canPrepare}>{props.busy ? "Checking exact report…" : "Prepare fresh owner challenge"}</button>
          </>}
          {challengeMatches && props.challenge && <div className="wb-model-qualification-challenge">
            <p><strong>Fresh challenge for this exact report</strong> · expires {props.challenge.expires_at}</p>
            <code>{props.challenge.action.action_id}</code>
            <label className="wb-model-qualification-confirm"><input type="checkbox" checked={props.qualificationConfirmed} disabled={props.busy} onChange={(event) => props.onQualificationConfirmedChange(event.target.checked)} /><span>I approve recording this exact model as qualified from the report, corpus, and oracle digests shown above.</span></label>
            <div className="wb-model-qualification-actions">
              <button className="wb-button primary" type="button" onClick={props.onComplete} disabled={!canComplete}>{props.busy ? "Waiting for owner verification…" : "Verify and record qualification"}</button>
              <button className="wb-button text-button" type="button" onClick={props.onCancel} disabled={props.busy}>Cancel challenge</button>
            </div>
          </div>}
        </>
      )}
      {props.error && <p className="wb-analysis-result error" role="alert">{props.error}</p>}
      {props.notice && <p className="wb-receipt-integrity" role="status">{props.notice}</p>}
    </section>
  );
}
