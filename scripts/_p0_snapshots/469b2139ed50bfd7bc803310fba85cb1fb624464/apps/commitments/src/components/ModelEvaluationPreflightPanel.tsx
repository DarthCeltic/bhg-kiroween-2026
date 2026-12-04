import { useState } from "react";

type FetchLike = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export type ModelEvaluationPreflight = {
  scope: "read_only_metadata_only";
  inference_attempted: false;
  qualification_status: "not_qualified";
  dataset: { version: string; sha256: string; total_cases: number };
  runtime?: string;
  runtime_available: boolean;
  runtime_version?: string;
  model_name: string;
  requested_model_digest: string;
  installed: boolean;
  installed_model_digest?: string;
  residency_known: boolean;
  resident: boolean;
  observed_at: string;
  blockers: string[];
};

export class ModelEvaluationPreflightError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "ModelEvaluationPreflightError";
  }
}

function validDigest(value: string): boolean {
  return /^[a-f0-9]{64}$/i.test(value);
}

function isPreflight(value: unknown, modelName: string, modelDigest: string): value is ModelEvaluationPreflight {
  if (!value || typeof value !== "object") return false;
  const result = value as Record<string, unknown>;
  if (result.scope !== "read_only_metadata_only" || result.inference_attempted !== false ||
      result.qualification_status !== "not_qualified" || result.model_name !== modelName ||
      result.requested_model_digest !== modelDigest || typeof result.runtime_available !== "boolean" ||
      typeof result.installed !== "boolean" || typeof result.residency_known !== "boolean" ||
      typeof result.resident !== "boolean" || typeof result.observed_at !== "string" ||
      !Array.isArray(result.blockers) || !result.blockers.every((item) => typeof item === "string")) return false;
  const dataset = result.dataset;
  if (!dataset || typeof dataset !== "object") return false;
  const datasetValue = dataset as Record<string, unknown>;
  return typeof datasetValue.version === "string" && validDigest(String(datasetValue.sha256 ?? "")) &&
    Number.isSafeInteger(datasetValue.total_cases) && (datasetValue.total_cases as number) > 0;
}

export async function readModelEvaluationPreflight(
  modelName: string,
  modelDigest: string,
  fetcher: FetchLike = fetch,
): Promise<ModelEvaluationPreflight> {
  if (!modelName.trim() || modelName.trim() !== modelName || !validDigest(modelDigest)) {
    throw new ModelEvaluationPreflightError("Choose an installed model with its exact 64-character digest first.");
  }
  const query = new URLSearchParams({ model_name: modelName, model_digest: modelDigest });
  let response: Response;
  try {
    response = await fetcher(`/api/v1/models/evaluations/preflight?${query.toString()}`, {
      method: "GET",
      headers: { Accept: "application/json" },
      cache: "no-store",
    });
  } catch {
    throw new ModelEvaluationPreflightError("BHG could not read local model metadata. No prompt was sent.");
  }
  if (!response.ok) {
    throw new ModelEvaluationPreflightError(response.status === 409 || response.status === 401 || response.status === 403
      ? "Verify the BHG owner before checking the loaded-model status. No prompt was sent."
      : "BHG could not verify the selected model metadata. No prompt was sent.");
  }
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new ModelEvaluationPreflightError("BHG returned an unreadable model preflight result. No prompt was sent.");
  }
  if (!isPreflight(body, modelName, modelDigest)) {
    throw new ModelEvaluationPreflightError("BHG returned a mismatched model identity or unsafe preflight result. No prompt was sent.");
  }
  return body;
}

function blockerText(blocker: string): string {
  const known: Record<string, string> = {
    local_runtime_metadata_unavailable: "Local runtime metadata is unavailable.",
    local_runtime_version_unavailable: "The local runtime version could not be verified.",
    selected_model_name_not_installed: "This model name is not installed.",
    selected_model_digest_changed: "The installed model digest differs from the selected digest.",
    model_residency_probe_unavailable: "The runtime cannot verify whether this model is loaded.",
    resident_model_digest_changed: "A different model digest is currently loaded.",
    model_residency_unverified: "Loaded-model status could not be verified.",
    selected_model_not_loaded: "The selected model is installed but not loaded.",
  };
  return known[blocker] ?? "An additional preflight condition is unresolved.";
}

export function ModelEvaluationPreflightPanel({ model }: { model: { name: string; digest: string } | null }) {
  const [result, setResult] = useState<ModelEvaluationPreflight | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function check() {
    if (!model || busy) return;
    setBusy(true);
    setResult(null);
    setError("");
    try {
      setResult(await readModelEvaluationPreflight(model.name, model.digest));
    } catch (cause) {
      setError(cause instanceof ModelEvaluationPreflightError ? cause.message : "Model preflight failed. No prompt was sent.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="wb-model-preflight" aria-labelledby="wb-model-preflight-title">
      <div className="wb-model-preflight__heading">
        <div><span className="wb-overline">MODEL READINESS</span><h3 id="wb-model-preflight-title">Check loaded-model status</h3></div>
        <span className="wb-evaluation-status">NOT QUALIFIED</span>
      </div>
      <p>Reads the exact installed digest, runtime version, and loaded state. This check sends no prompt, starts or unloads no model, and cannot qualify it.</p>
      <p>Optional resource sampling runs only during a separately requested evaluation. It reports aggregate host metrics, not measurements attributed to this model.</p>
      <button className="wb-button secondary" type="button" onClick={() => void check()} disabled={!model || busy}>
        {busy ? "Checking metadata…" : "Check model status · no inference"}
      </button>
      {!model && <p className="wb-fineprint" role="status">Scan and select an installed local model to check its digest and residency.</p>}
      {error && <p className="wb-analysis-result error" role="alert">{error}</p>}
      {result && (
        <div className="wb-model-preflight__result" role="status" aria-live="polite">
          <p><strong>{result.model_name}</strong> · {result.resident ? "loaded" : result.installed ? "installed, not loaded" : "not installed"}</p>
          <code>Requested SHA-256 {result.requested_model_digest}</code>
          <code>Observed SHA-256 {result.installed_model_digest ?? "unavailable"}</code>
          <p>Runtime {result.runtime ?? "unavailable"} {result.runtime_version ?? "version unavailable"} · {result.dataset.version} ({result.dataset.total_cases} synthetic cases) · {new Date(result.observed_at).toLocaleString()}</p>
          <strong>{result.qualification_status.toUpperCase()} · inference attempted: no</strong>
          {result.blockers.length > 0 && <ul>{result.blockers.map((blocker) => <li key={blocker}>{blockerText(blocker)}</li>)}</ul>}
        </div>
      )}
    </section>
  );
}
