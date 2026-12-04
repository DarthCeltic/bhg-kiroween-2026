import { useEffect, useLayoutEffect, useRef, useState } from "react";
import "./session-source-draft-gate-panel.css";

const useIsomorphicLayoutEffect = typeof window === "undefined" ? useEffect : useLayoutEffect;

export const SESSION_SOURCE_IMPORT_ROUTE = "/api/v1/execution/source-frontier/import-unscoped";
export const VERIFIED_SCOPE_CLASSIFICATION_ROUTE = (sourceID: string) =>
  `/api/v1/execution/source-frontier/${encodeURIComponent(sourceID)}/verified-classification`;
export const SAME_DRAFT_PREVIEW_ROUTE = "/api/v1/execution/drafts/preview";

export type SessionDraftGateAssertionRef = { assertion_id: string; version: number };

export type SessionDraftGateSource = {
  id: string;
  filename: string;
  content_type: string;
  byte_length: number;
  sha256: string;
  created_at: string;
  extraction_state: "pending" | "failed";
  counterparty_hint?: string;
  project_id?: string;
  agreement_id?: string;
  accepted_assertions: SessionDraftGateAssertionRef[];
};

export type SessionDraftGateScopeAssertion = {
  assertion_id: string;
  version: number;
  project_id: string;
  agreement_id?: string;
  owner_validation: string;
};

export type SessionDraftGatePreviewRequest = Record<string, unknown> & { operation_id?: string };

export type VerifiedScopeClassification = {
  source: {
    source_id: string;
    extraction_state: "pending" | "failed";
    project_id: string;
    agreement_id?: string;
    classification_version: number;
    session_imported: true;
  };
  scope_proof: {
    basis: "current_owner_accepted_assertion_scope";
    assertion_id: string;
    assertion_version: number;
    assertion_sha256: string;
    project_id: string;
    agreement_id?: string;
    evidence_source_id: string;
    evidence_source_sha256: string;
    evidence_span_id: string;
    checked_at: string;
    proof_sha256: string;
  };
};

export type SameDraftPreview = {
  preview: { candidate_operation_id: string; payload_sha256: string };
  source_frontier_status: string;
  blocking_sources: Array<{ source_id: string; extraction_state: string }>;
  can_approve: boolean;
};

export type SessionSourceDraftGateViewState = {
  syntheticConfirmed: boolean;
  scopeConfirmed: boolean;
  selectedAssertionKey: string;
  busy: boolean;
  error: string;
  imported: boolean;
  operationID: string;
  preview: SameDraftPreview | null;
  classification: VerifiedScopeClassification | null;
};

export function buildSessionSourceDraftGateContextKey(
  source: SessionDraftGateSource,
  acceptedScopeAssertions: SessionDraftGateScopeAssertion[],
  draftRequest: SessionDraftGatePreviewRequest,
): string {
  return JSON.stringify({ source, acceptedScopeAssertions, draftRequest });
}

export function emptySessionSourceDraftGateViewState(): SessionSourceDraftGateViewState {
  return {
    syntheticConfirmed: false,
    scopeConfirmed: false,
    selectedAssertionKey: "",
    busy: false,
    error: "",
    imported: false,
    operationID: "",
    preview: null,
    classification: null,
  };
}

export function sessionSourceDraftGateViewStateForContext(
  stateContextKey: string,
  currentContextKey: string,
  state: SessionSourceDraftGateViewState,
): SessionSourceDraftGateViewState {
  return stateContextKey === currentContextKey ? state : emptySessionSourceDraftGateViewState();
}

export function SessionSourceDraftGateProvenance({
  source,
  operationID,
  preview,
  classification,
}: {
  source: SessionDraftGateSource;
  operationID: string;
  preview: SameDraftPreview;
  classification: VerifiedScopeClassification | null;
}) {
  return <details className="session-source-draft-gate__provenance">
    <summary>Inspect exact source, assertion, and draft binding</summary>
    <dl>
      <div><dt>Source ID</dt><dd><code>{source.id}</code></dd></div>
      <div><dt>Source SHA-256</dt><dd><code>{source.sha256}</code></dd></div>
      <div><dt>Draft operation ID</dt><dd><code>{operationID}</code></dd></div>
      <div><dt>Draft payload SHA-256</dt><dd><code>{preview.preview.payload_sha256}</code></dd></div>
      {classification && <>
        <div><dt>Accepted assertion</dt><dd><code>{classification.scope_proof.assertion_id} v{classification.scope_proof.assertion_version}</code></dd></div>
        <div><dt>Assertion SHA-256</dt><dd><code>{classification.scope_proof.assertion_sha256}</code></dd></div>
        <div><dt>Linked evidence source ID</dt><dd><code>{classification.scope_proof.evidence_source_id}</code></dd></div>
        <div><dt>Linked evidence source SHA-256</dt><dd><code>{classification.scope_proof.evidence_source_sha256}</code></dd></div>
        <div><dt>Exact evidence span ID</dt><dd><code>{classification.scope_proof.evidence_span_id}</code></dd></div>
        <div><dt>Assertion scope</dt><dd><code>{classification.scope_proof.project_id}</code>{classification.scope_proof.agreement_id ? <> / agreement <code>{classification.scope_proof.agreement_id}</code></> : null}</dd></div>
        <div><dt>Proof basis and checked time</dt><dd>{classification.scope_proof.basis} · {classification.scope_proof.checked_at}</dd></div>
        <div><dt>Scope proof SHA-256</dt><dd><code>{classification.scope_proof.proof_sha256}</code></dd></div>
      </>}
    </dl>
    <p>These identifiers and digests bind the local synthetic source, accepted assertion span, and blocked draft preview. The source passage itself is not repeated here.</p>
  </details>;
}

type Fetcher = typeof fetch;

export function buildSessionSourceImportRequest(source: SessionDraftGateSource, confirmed: boolean) {
  if (!confirmed) throw new Error("Confirm that this exact synthetic source may be copied to the local execution ledger.");
  if (!source.id || !isSHA256(source.sha256) || !["pending", "failed"].includes(source.extraction_state)) {
    throw new Error("The selected session source metadata is incomplete or no longer unresolved.");
  }
  return {
    source_id: source.id,
    extraction_state: source.extraction_state,
    confirm_synthetic_only: true,
    expected_source_sha256: source.sha256,
    expected_filename: source.filename,
    expected_content_type: source.content_type,
    expected_counterparty_hint: source.counterparty_hint ?? "",
    expected_project_id: source.project_id ?? "",
    expected_agreement_id: source.agreement_id ?? "",
    expected_accepted_assertions: source.accepted_assertions.map((item) => ({ assertion_id: item.assertion_id, version: item.version })),
  };
}

export function buildVerifiedScopeClassificationRequest(assertion: SessionDraftGateScopeAssertion, confirmed: boolean) {
  if (!confirmed) throw new Error("Confirm the exact assertion scope before classifying this source.");
  if (!assertion.assertion_id || !Number.isInteger(assertion.version) || assertion.version < 1 ||
    assertion.owner_validation !== "accepted_by_owner" || !assertion.project_id) {
    throw new Error("Choose an exact current owner-accepted assertion with a project scope.");
  }
  return {
    assertion_id: assertion.assertion_id,
    assertion_version: assertion.version,
    confirm_exact_assertion_scope: true,
  };
}

export async function importSessionSourceForDraft(
  source: SessionDraftGateSource,
  confirmed: boolean,
  fetcher: Fetcher = fetch,
) {
  const payload = await postJSON<unknown>(fetcher, SESSION_SOURCE_IMPORT_ROUTE, buildSessionSourceImportRequest(source, confirmed));
  if (!isObject(payload) || !isObject(payload.source) || payload.source.source_id !== source.id ||
    payload.source.extraction_state !== source.extraction_state || payload.source.session_imported !== true ||
    (payload.source.project_id !== undefined && payload.source.project_id !== "") ||
    (payload.source.agreement_id !== undefined && payload.source.agreement_id !== "")) {
    throw new Error("The source import response did not preserve the exact unscoped pending/failed source; current state is UNKNOWN.");
  }
  return payload.source;
}

export async function previewSameDraft(
  draftRequest: SessionDraftGatePreviewRequest,
  operationID: string | undefined,
  source: SessionDraftGateSource,
  fetcher: Fetcher = fetch,
) {
  const body = { ...draftRequest, ...(operationID ? { operation_id: operationID } : {}) };
  const payload = await postJSON<unknown>(fetcher, SAME_DRAFT_PREVIEW_ROUTE, body);
  if (!isSameDraftPreview(payload) || !payload.preview.candidate_operation_id ||
    (operationID && payload.preview.candidate_operation_id !== operationID)) {
    throw new Error("The draft preview did not match the exact operation; current state is UNKNOWN.");
  }
  const exactBlocker = payload.blocking_sources.find((item) => item.source_id === source.id);
  if (!exactBlocker || exactBlocker.extraction_state !== source.extraction_state || payload.can_approve) {
    throw new Error("The same draft no longer reports the exact unresolved source blocker; current state is UNKNOWN.");
  }
  return payload;
}

export async function classifyScopeAndPreviewSameDraft(
  source: SessionDraftGateSource,
  assertion: SessionDraftGateScopeAssertion,
  confirmed: boolean,
  draftRequest: SessionDraftGatePreviewRequest,
  operationID: string,
  fetcher: Fetcher = fetch,
) {
  if (!operationID) throw new Error("Preview this exact draft first so its operation identity can be preserved.");
  const classification = await postJSON<unknown>(fetcher, VERIFIED_SCOPE_CLASSIFICATION_ROUTE(source.id),
    buildVerifiedScopeClassificationRequest(assertion, confirmed));
  if (!isVerifiedScopeClassification(classification) || classification.source.source_id !== source.id ||
    classification.source.extraction_state !== source.extraction_state ||
    classification.source.project_id !== assertion.project_id ||
    (classification.source.agreement_id ?? "") !== (assertion.agreement_id ?? "") ||
    classification.scope_proof.assertion_id !== assertion.assertion_id ||
    classification.scope_proof.assertion_version !== assertion.version ||
    classification.scope_proof.project_id !== assertion.project_id ||
    (classification.scope_proof.agreement_id ?? "") !== (assertion.agreement_id ?? "")) {
    throw new Error("The classification response did not match the exact assertion scope or preserve extraction state; current state is UNKNOWN.");
  }
  const preview = await previewSameDraft(draftRequest, operationID, source, fetcher);
  return { classification, preview };
}

async function postJSON<T>(fetcher: Fetcher, path: string, body: unknown): Promise<T> {
  let response: Response;
  try {
    response = await fetcher(path, {
      method: "POST", credentials: "same-origin", cache: "no-store",
      headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local request did not return; current state is UNKNOWN. Refresh the execution frontier before another action.");
  }
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The local response was malformed; current state is UNKNOWN. Refresh the execution frontier before another action.");
  }
  if (!response.ok) {
    const detail = isObject(payload) && typeof payload.error === "string" ? payload.error : `HTTP ${response.status}`;
    throw new Error(`${detail} Current state is UNKNOWN; refresh the execution frontier before continuing.`);
  }
  return payload as T;
}

function isVerifiedScopeClassification(value: unknown): value is VerifiedScopeClassification {
  if (!isObject(value) || !isObject(value.source) || !isObject(value.scope_proof)) return false;
  const source = value.source;
  const proof = value.scope_proof;
  return typeof source.source_id === "string" && ["pending", "failed"].includes(String(source.extraction_state)) &&
    typeof source.project_id === "string" && (source.agreement_id === undefined || typeof source.agreement_id === "string") &&
    Number.isInteger(source.classification_version) && source.classification_version > 0 && source.session_imported === true &&
    proof.basis === "current_owner_accepted_assertion_scope" && typeof proof.assertion_id === "string" &&
    Number.isInteger(proof.assertion_version) && proof.assertion_version > 0 && isSHA256(proof.assertion_sha256) &&
    typeof proof.project_id === "string" && (proof.agreement_id === undefined || typeof proof.agreement_id === "string") &&
    typeof proof.evidence_source_id === "string" && isSHA256(proof.evidence_source_sha256) &&
    typeof proof.evidence_span_id === "string" && isTimestamp(proof.checked_at) && isSHA256(proof.proof_sha256);
}

function isSameDraftPreview(value: unknown): value is SameDraftPreview {
  return isObject(value) && isObject(value.preview) && typeof value.preview.candidate_operation_id === "string" &&
    typeof value.preview.payload_sha256 === "string" && isSHA256(value.preview.payload_sha256) &&
    typeof value.source_frontier_status === "string" && Array.isArray(value.blocking_sources) &&
    value.blocking_sources.every((item) => isObject(item) && typeof item.source_id === "string" && typeof item.extraction_state === "string") &&
    typeof value.can_approve === "boolean";
}

function isObject(value: unknown): value is Record<string, any> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isSHA256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}

function isTimestamp(value: unknown): value is string {
  return typeof value === "string" && Number.isFinite(Date.parse(value));
}

export function SessionSourceDraftGatePanel({
  source,
  acceptedScopeAssertions,
  draftRequest,
  onPreviewOperation,
  onSourceChanged,
}: {
  source: SessionDraftGateSource;
  acceptedScopeAssertions: SessionDraftGateScopeAssertion[];
  draftRequest: SessionDraftGatePreviewRequest;
  onPreviewOperation?: (operationID: string) => void;
  onSourceChanged?: () => void;
}) {
  const [syntheticConfirmed, setSyntheticConfirmed] = useState(false);
  const [scopeConfirmed, setScopeConfirmed] = useState(false);
  const [selectedAssertionKey, setSelectedAssertionKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [imported, setImported] = useState(false);
  const [operationID, setOperationID] = useState("");
  const [preview, setPreview] = useState<SameDraftPreview | null>(null);
  const [classification, setClassification] = useState<VerifiedScopeClassification | null>(null);
  const generation = useRef(0);
  const inFlightGeneration = useRef<number | null>(null);
  const contextKey = buildSessionSourceDraftGateContextKey(source, acceptedScopeAssertions, draftRequest);
  const [stateContextKey, setStateContextKey] = useState(contextKey);
  const viewState = sessionSourceDraftGateViewStateForContext(stateContextKey, contextKey, {
    syntheticConfirmed,
    scopeConfirmed,
    selectedAssertionKey,
    busy,
    error,
    imported,
    operationID,
    preview,
    classification,
  });

  useIsomorphicLayoutEffect(() => {
    generation.current += 1;
    inFlightGeneration.current = null;
    setStateContextKey(contextKey);
    setSyntheticConfirmed(false);
    setScopeConfirmed(false);
    setSelectedAssertionKey("");
    setBusy(false);
    setError("");
    setImported(false);
    setOperationID("");
    setPreview(null);
    setClassification(null);
    return () => { generation.current += 1; };
  }, [contextKey]);

  const selectedAssertion = acceptedScopeAssertions.find((assertion) =>
    `${assertion.assertion_id}:${assertion.version}` === viewState.selectedAssertionKey);

  async function importAndPreview() {
    if (!viewState.syntheticConfirmed || viewState.busy || inFlightGeneration.current !== null) return;
    const token = ++generation.current;
    inFlightGeneration.current = token;
    setBusy(true);
    setError("");
    setPreview(null);
    setClassification(null);
    setScopeConfirmed(false);
    try {
      await importSessionSourceForDraft(source, viewState.syntheticConfirmed);
      if (generation.current !== token) return;
      onSourceChanged?.();
      const result = await previewSameDraft(draftRequest, draftRequest.operation_id, source);
      if (generation.current !== token) return;
      setImported(true);
      setOperationID(result.preview.candidate_operation_id);
      setPreview(result);
      onPreviewOperation?.(result.preview.candidate_operation_id);
    } catch (cause) {
      if (generation.current !== token) return;
      setError(cause instanceof Error ? cause.message : "The source import or preview failed; current state is UNKNOWN.");
    } finally {
      if (inFlightGeneration.current === token) inFlightGeneration.current = null;
      if (generation.current === token) setBusy(false);
    }
  }

  async function classifyAndRefresh() {
    if (!selectedAssertion || !viewState.scopeConfirmed || !viewState.operationID || viewState.busy ||
      inFlightGeneration.current !== null) return;
    const token = ++generation.current;
    inFlightGeneration.current = token;
    setBusy(true);
    setError("");
    setPreview(null);
    setClassification(null);
    try {
      const result = await classifyScopeAndPreviewSameDraft(source, selectedAssertion, viewState.scopeConfirmed, draftRequest, viewState.operationID);
      if (generation.current !== token) return;
      setClassification(result.classification);
      setPreview(result.preview);
      onSourceChanged?.();
      onPreviewOperation?.(result.preview.preview.candidate_operation_id);
    } catch (cause) {
      if (generation.current !== token) return;
      setError(cause instanceof Error ? cause.message : "Classification or same-draft refresh failed; current state is UNKNOWN.");
    } finally {
      if (inFlightGeneration.current === token) inFlightGeneration.current = null;
      if (generation.current === token) setBusy(false);
    }
  }

  function changeScopeSelection(value: string) {
    generation.current += 1;
    setSelectedAssertionKey(value);
    setScopeConfirmed(false);
    setClassification(null);
    setError("");
  }

  return <section className="session-source-draft-gate" aria-labelledby="session-source-draft-gate-title">
    <header className="session-source-draft-gate__heading">
      <div><p className="session-source-draft-gate__eyebrow">F03 SOURCE CLASSIFICATION</p><h3 id="session-source-draft-gate-title">Resolve this draft's source blocker</h3></div>
      <span className={`session-source-draft-gate__state session-source-draft-gate__state--${source.extraction_state}`}>{source.extraction_state.toUpperCase()}</span>
    </header>
    <p className="session-source-draft-gate__summary"><strong>{source.filename}</strong> · <code>{source.id}</code> · SHA-256 <code>{source.sha256.slice(0, 16)}…</code></p>
    <p className="session-source-draft-gate__boundary">This copies the exact synthetic source and its reviewed accepted-assertion links into the local execution ledger with source scope left blank. Owner-entered source tags do not narrow blockers. Classification records scope only; it never extracts text or clears a pending/failed extraction state.</p>
    <label className="session-source-draft-gate__check"><input type="checkbox" checked={viewState.syntheticConfirmed} onChange={(event) => { setSyntheticConfirmed(event.target.checked); setImported(false); setPreview(null); setClassification(null); setOperationID(""); setError(""); }} /> I confirm this source and its identifiers are synthetic and may be copied to the local ledger.</label>
    <button type="button" onClick={() => void importAndPreview()} disabled={viewState.busy || !viewState.syntheticConfirmed}>{viewState.busy && !viewState.imported ? "Copying and previewing…" : "Copy source and preview this draft"}</button>
    {viewState.preview && <div className="session-source-draft-gate__preview" aria-label="Same draft preview status">
      <strong>Same draft operation</strong><code>{viewState.operationID}</code>
      <p role="status">{viewState.preview.blocking_sources.some((item) => item.source_id === source.id)
        ? `This operation remains blocked by this ${source.extraction_state} source.`
        : "The exact source is not listed as a blocker; refresh before relying on this result."}</p>
      {viewState.classification && <p>Scope recorded from assertion <code>{viewState.classification.scope_proof.assertion_id} v{viewState.classification.scope_proof.assertion_version}</code>: project <code>{viewState.classification.scope_proof.project_id}</code>{viewState.classification.scope_proof.agreement_id ? ` / agreement ${viewState.classification.scope_proof.agreement_id}` : ""}. Proof SHA-256 <code>{viewState.classification.scope_proof.proof_sha256.slice(0, 16)}…</code></p>}
      <SessionSourceDraftGateProvenance source={source} operationID={viewState.operationID} preview={viewState.preview} classification={viewState.classification} />
    </div>}
    <div className="session-source-draft-gate__classify">
      <label className="wb-field"><span>Use an exact current accepted assertion to identify scope</span><select value={viewState.selectedAssertionKey} onChange={(event) => changeScopeSelection(event.target.value)} disabled={viewState.busy || !viewState.imported || !viewState.preview}>
        <option value="">Keep this source unscoped</option>
        {acceptedScopeAssertions.filter((assertion) => assertion.owner_validation === "accepted_by_owner" && assertion.project_id).map((assertion) => <option key={`${assertion.assertion_id}:${assertion.version}`} value={`${assertion.assertion_id}:${assertion.version}`}>
          {assertion.assertion_id} v{assertion.version} · {assertion.project_id}{assertion.agreement_id ? ` / ${assertion.agreement_id}` : ""}
        </option>)}
      </select></label>
      <label className="session-source-draft-gate__check"><input type="checkbox" checked={viewState.scopeConfirmed} disabled={viewState.busy || !viewState.imported || !viewState.preview || !selectedAssertion} onChange={(event) => setScopeConfirmed(event.target.checked)} /> I confirm this pending/failed source belongs to the selected assertion's exact project/agreement scope.</label>
      <button type="button" onClick={() => void classifyAndRefresh()} disabled={viewState.busy || !viewState.imported || !viewState.preview || !selectedAssertion || !viewState.scopeConfirmed || !viewState.operationID}>{viewState.busy && viewState.imported ? "Refreshing same draft…" : "Record proven scope and re-preview same draft"}</button>
    </div>
    {viewState.error && <p className="session-source-draft-gate__error" role="alert">{viewState.error}</p>}
    <p className="session-source-draft-gate__limit">No extraction state change, reservation, approval, PayPal request, or provider write occurs here. If any response is missing or malformed, treat the current state as UNKNOWN.</p>
  </section>;
}

export default SessionSourceDraftGatePanel;
