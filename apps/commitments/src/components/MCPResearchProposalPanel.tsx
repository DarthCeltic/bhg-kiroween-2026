import { useCallback, useEffect, useRef, useState } from "react";
import "./mcp-research-proposal-panel.css";

export type MCPResearchProposal = {
  id: string;
  tool: "bhg_research_plan";
  action: "acquire.dry_run";
  parameters_json: string;
  purpose: string;
  principal: string;
  principal_verified: false;
  destination: string;
  retention: string;
  catalog_sha256: string;
  arguments_sha256: string;
  proposal_sha256: string;
  status: "pending" | "approved" | "denied" | "revoked" | "consumed" | "expired" | "stale";
  created_at: string;
  expires_at: string;
  approved_at?: string;
  consumed_at?: string;
  revoked_at?: string;
};

export type MCPResearchProposalQueueState = {
  requests: MCPResearchProposal[];
  loading: boolean;
  error: MCPResearchQueueFailure | "";
  confirmedID: string;
  uncertainDecision?: {
    id: string;
    proposalSHA256: string;
    argumentsSHA256: string;
    createdAt: string;
    expiresAt: string;
    expectedStatus: "approved" | "denied" | "revoked";
  };
};

export type MCPResearchQueueFailure = "unavailable" | "timeout" | "invalid" | "oversized" | "expired" | "decision_unknown";

export function isMCPResearchProposalQueueRequestCurrent(requestGeneration: number, activeGeneration: number, mounted: boolean): boolean {
  return mounted && requestGeneration === activeGeneration;
}

export function beginMCPResearchProposalQueueRefresh(
  state: MCPResearchProposalQueueState,
  pendingDecision?: { request: MCPResearchProposal; decision: "approve" | "deny" | "revoke" },
): MCPResearchProposalQueueState {
  const prior = pendingDecision ? markMCPResearchProposalDecisionUnknown(state, pendingDecision.request, pendingDecision.decision) : state;
  return { ...prior, requests: [], loading: true, error: "", confirmedID: "" };
}

function hasValidMCPResearchProposalApprovalBeforeExpiry(request: MCPResearchProposal): boolean {
  const createdAt = Date.parse(request.created_at);
  const expiresAt = Date.parse(request.expires_at);
  const approvedAt = Date.parse(request.approved_at ?? "");
  return Number.isFinite(createdAt) && Number.isFinite(expiresAt) && Number.isFinite(approvedAt) &&
    createdAt <= approvedAt && approvedAt < expiresAt;
}

export function completeMCPResearchProposalQueueRefresh(
  state: MCPResearchProposalQueueState,
  requestGeneration: number,
  activeGeneration: number,
  requests: MCPResearchProposal[],
): MCPResearchProposalQueueState {
  if (requestGeneration !== activeGeneration) return state;
  const uncertain = state.uncertainDecision;
  if (uncertain) {
    const current = requests.find((item) => item.id === uncertain.id);
    const statusMatches = current && (current.status === uncertain.expectedStatus ||
      (uncertain.expectedStatus === "approved" && current.status === "expired" &&
        hasValidMCPResearchProposalApprovalBeforeExpiry(current)));
    if (!current || current.proposal_sha256 !== uncertain.proposalSHA256 ||
        current.arguments_sha256 !== uncertain.argumentsSHA256 ||
        current.created_at !== uncertain.createdAt || current.expires_at !== uncertain.expiresAt ||
        !statusMatches) {
      return { ...state, requests: [], loading: false, error: "decision_unknown", confirmedID: "" };
    }
  }
  const next = { ...state, requests: [...requests], loading: false, error: "" as const, confirmedID: "" };
  delete next.uncertainDecision;
  return next;
}

export function failMCPResearchProposalQueueRefresh(
  state: MCPResearchProposalQueueState,
  requestGeneration: number,
  activeGeneration: number,
  error: MCPResearchQueueFailure,
): MCPResearchProposalQueueState {
  if (requestGeneration !== activeGeneration) return state;
  return { ...state, requests: [], loading: false, error: state.uncertainDecision ? "decision_unknown" : error, confirmedID: "" };
}

export function markMCPResearchProposalDecisionUnknown(
  state: MCPResearchProposalQueueState,
  request: MCPResearchProposal,
  decision: "approve" | "deny" | "revoke",
): MCPResearchProposalQueueState {
  return {
    ...state, requests: [], loading: false, error: "decision_unknown", confirmedID: "",
    uncertainDecision: {
      id: request.id,
      proposalSHA256: request.proposal_sha256,
      argumentsSHA256: request.arguments_sha256,
      createdAt: request.created_at,
      expiresAt: request.expires_at,
      expectedStatus: decision === "approve" ? "approved" : decision === "deny" ? "denied" : "revoked",
    },
  };
}

export function sameMCPResearchProposalDecisionBinding(
  reviewed: MCPResearchProposal,
  receipt: MCPResearchProposal,
): boolean {
  return receipt.id === reviewed.id && receipt.proposal_sha256 === reviewed.proposal_sha256 &&
    receipt.arguments_sha256 === reviewed.arguments_sha256 && receipt.created_at === reviewed.created_at &&
    receipt.expires_at === reviewed.expires_at;
}

export function isMCPResearchProposalDecisionScopeCurrent(
  reviewed: MCPResearchProposal,
  queue: MCPResearchProposalQueueState,
  decisionGeneration: number,
  activeGeneration: number,
  mounted: boolean,
): boolean {
  if (!isMCPResearchProposalQueueRequestCurrent(decisionGeneration, activeGeneration, mounted) || queue.loading || queue.error) return false;
  const current = queue.requests.find((item) => item.id === reviewed.id);
  return Boolean(current && current.status === reviewed.status && sameMCPResearchProposalDecisionBinding(reviewed, current));
}

export function confirmMCPResearchProposal(state: MCPResearchProposalQueueState, id: string, confirmed: boolean): MCPResearchProposalQueueState {
  const request = state.requests.find((item) => item.id === id);
  if (!confirmed || !request || request.status !== "pending" || state.loading || state.error) {
    return { ...state, confirmedID: "" };
  }
  return { ...state, confirmedID: id };
}

export function visibleMCPResearchProposals(state: MCPResearchProposalQueueState): MCPResearchProposal[] {
  return state.loading || state.error ? [] : state.requests;
}

type JSONFetch = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

const MAX_MCP_RESEARCH_PROPOSALS = 50;
const MAX_MCP_RESEARCH_RESPONSE_BYTES = 256 * 1024;
const MCP_RESEARCH_QUEUE_TIMEOUT_MS = 8_000;
const MCP_RESEARCH_DECISION_TIMEOUT_MS = 8_000;
const SYNTHETIC_PARAMETERS = { scroll: "SYNTHETIC-CONTROL-001" } as const;
const DESTINATION_DISCLOSURE = (principal: string) =>
  `Self-reported MCP host "${principal}" requested an inert BHG review item. No configured model provider is visible to BHG.`;
const RETENTION_DISCLOSURE =
  "The proposal metadata and synthetic parameters remain in BHG process memory until expiry, bounded pruning, or process exit. The MCP host already supplied these parameters and may retain its copy.";

export class MCPResearchQueueResponseError extends Error {
  constructor(readonly kind: Exclude<MCPResearchQueueFailure, "decision_unknown" | "expired">) {
    super(`MCP research review ${kind}`);
  }
}

async function readResponse<T>(response: Response, signal: AbortSignal): Promise<T> {
  if (!response.ok) {
    try { void response.body?.cancel().catch(() => undefined); } catch { /* Best-effort cleanup must not mask the fixed error. */ }
    throw new MCPResearchQueueResponseError("unavailable");
  }
  if (!response.headers.get("Content-Type")?.toLowerCase().includes("application/json")) {
    throw new MCPResearchQueueResponseError("invalid");
  }
  const declared = response.headers.get("Content-Length");
  if (declared !== null && (!/^\d+$/.test(declared) || Number(declared) > MAX_MCP_RESEARCH_RESPONSE_BYTES)) {
    throw new MCPResearchQueueResponseError("oversized");
  }
  if (!response.body) throw new MCPResearchQueueResponseError("invalid");
  const reader = response.body.getReader();
  const cancelOnAbort = () => { void reader.cancel().catch(() => undefined); };
  signal.addEventListener("abort", cancelOnAbort, { once: true });
  try {
    if (signal.aborted) {
      cancelOnAbort();
      throw new MCPResearchQueueResponseError("timeout");
    }
    const chunks: Uint8Array[] = [];
    let size = 0;
    while (true) {
      const { done, value } = await reader.read();
      if (signal.aborted) throw new MCPResearchQueueResponseError("timeout");
      if (done) break;
      size += value.byteLength;
      if (size > MAX_MCP_RESEARCH_RESPONSE_BYTES) {
        await reader.cancel().catch(() => undefined);
        throw new MCPResearchQueueResponseError("oversized");
      }
      chunks.push(value);
    }
    const bytes = new Uint8Array(size);
    let offset = 0;
    for (const chunk of chunks) { bytes.set(chunk, offset); offset += chunk.byteLength; }
    try {
      const parsed: unknown = JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(bytes));
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error("invalid");
      return parsed as T;
    } catch {
      throw new MCPResearchQueueResponseError("invalid");
    }
  } finally {
    signal.removeEventListener("abort", cancelOnAbort);
  }
}

function isDigest(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/i.test(value);
}

function goJSONStringify(value: unknown): string {
  const encoded = JSON.stringify(value);
  if (encoded === undefined) throw new Error("BHG could not encode the proposal for integrity verification.");
  return encoded.replace(/[<>&\u2028\u2029]/g, (character) => {
    const escaped: Record<string, string> = {
      "<": "\\u003c",
      ">": "\\u003e",
      "&": "\\u0026",
      "\u2028": "\\u2028",
      "\u2029": "\\u2029",
    };
    return escaped[character];
  });
}

async function sha256Hex(value: string): Promise<string> {
  if (!globalThis.crypto?.subtle) throw new Error("This browser cannot verify proposal digests; the queue remains unavailable.");
  const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

async function calculateProposalDigests(value: MCPResearchProposal): Promise<{ proposal: string; arguments: string }> {
  const proposal = await sha256Hex(goJSONStringify({
    tool: value.tool,
    action: value.action,
    parameters: JSON.parse(value.parameters_json),
  }));
  const argumentsDigest = await sha256Hex(goJSONStringify({
    tool: value.tool,
    action: value.action,
    proposal_sha256: proposal,
    purpose: value.purpose,
    principal: value.principal,
    catalog_sha256: value.catalog_sha256.toLowerCase(),
  }));
  return { proposal, arguments: argumentsDigest };
}

export async function validateMCPResearchProposal(value: MCPResearchProposal): Promise<MCPResearchProposal> {
  let parameters: unknown;
  try {
    parameters = JSON.parse(value.parameters_json);
  } catch {
    throw new Error("BHG returned malformed proposal parameters; this request cannot be reviewed.");
  }
  const createdAt = Date.parse(value.created_at);
  const expiresAt = Date.parse(value.expires_at);
  const purposeLength = typeof value.purpose === "string" ? Array.from(value.purpose).length : 0;
  const principalBytes = typeof value.principal === "string" ? new TextEncoder().encode(value.principal).length : 0;
  if (!/^mcpresearch_[a-f0-9]{32}$/i.test(value.id) || value.tool !== "bhg_research_plan" ||
      value.action !== "acquire.dry_run" || !parameters || typeof parameters !== "object" ||
      JSON.stringify(parameters) !== JSON.stringify(SYNTHETIC_PARAMETERS) || Object.keys(parameters).length !== 1 ||
      value.principal_verified !== false || !value.principal || value.principal !== value.principal.trim() || principalBytes > 120 ||
      /[\u0000-\u001f\u007f-\u009f]/.test(value.principal) ||
      !value.purpose || value.purpose !== value.purpose.trim() || purposeLength < 8 || purposeLength > 240 ||
      /[\u0000-\u001f\u007f-\u009f]/.test(value.purpose) ||
      value.destination !== DESTINATION_DISCLOSURE(value.principal) || value.retention !== RETENTION_DISCLOSURE ||
      !isDigest(value.catalog_sha256) || !isDigest(value.arguments_sha256) || !isDigest(value.proposal_sha256) ||
      !Number.isFinite(createdAt) || !Number.isFinite(expiresAt) || expiresAt <= createdAt ||
      !["pending", "approved", "denied", "revoked", "consumed", "expired", "stale"].includes(value.status)) {
    throw new Error("BHG returned a proposal outside the exact synthetic-only review boundary.");
  }
  const digests = await calculateProposalDigests(value);
  if (value.proposal_sha256.toLowerCase() !== digests.proposal || value.arguments_sha256.toLowerCase() !== digests.arguments) {
    throw new Error("BHG returned a proposal whose displayed action, parameters, purpose, principal, or catalog digest does not match its review digests.");
  }
  return value;
}

export function isMCPResearchProposalExpired(request: MCPResearchProposal, nowMillis = Date.now()): boolean {
  const expiresAt = Date.parse(request.expires_at);
  return !Number.isFinite(nowMillis) || !Number.isFinite(expiresAt) || nowMillis >= expiresAt;
}

export function isMCPResearchProposalDecisionAvailable(
  request: MCPResearchProposal,
  decision: "approve" | "deny" | "revoke",
  nowMillis = Date.now(),
): boolean {
  if (isMCPResearchProposalExpired(request, nowMillis)) return false;
  if (decision === "revoke") return request.status === "approved";
  return request.status === "pending";
}

export async function listMCPResearchProposals(fetcher: JSONFetch = fetch, timeoutMs = MCP_RESEARCH_QUEUE_TIMEOUT_MS): Promise<MCPResearchProposal[]> {
  const controller = new AbortController();
  const boundedTimeoutMs = Number.isFinite(timeoutMs) && timeoutMs > 0
    ? Math.min(timeoutMs, MCP_RESEARCH_QUEUE_TIMEOUT_MS) : MCP_RESEARCH_QUEUE_TIMEOUT_MS;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const timeout = new Promise<never>((_, reject) => {
    timer = setTimeout(() => {
      reject(new MCPResearchQueueResponseError("timeout"));
      controller.abort();
    }, boundedTimeoutMs);
  });
  const load = async (): Promise<MCPResearchProposal[]> => {
    try {
      const response = await fetcher("/api/v1/mcp/research-proposals", {
        method: "GET", credentials: "same-origin", cache: "no-store", signal: controller.signal,
        headers: { Accept: "application/json" },
      });
      const body = await readResponse<{ requests: MCPResearchProposal[]; read_only: boolean }>(response, controller.signal);
      if (!body.read_only || !Array.isArray(body.requests)) throw new MCPResearchQueueResponseError("invalid");
      if (body.requests.length > MAX_MCP_RESEARCH_PROPOSALS) throw new MCPResearchQueueResponseError("oversized");
      const ids = new Set<string>();
      for (const request of body.requests) {
        if (!request || typeof request !== "object" || Array.isArray(request) || typeof request.id !== "string" || ids.has(request.id)) {
          throw new MCPResearchQueueResponseError("invalid");
        }
        ids.add(request.id);
      }
      try { return await Promise.all(body.requests.map(validateMCPResearchProposal)); }
      catch { throw new MCPResearchQueueResponseError("invalid"); }
    } catch (reason) {
      if (reason instanceof MCPResearchQueueResponseError) throw reason;
      throw new MCPResearchQueueResponseError("unavailable");
    }
  };
  try { return await Promise.race([load(), timeout]); }
  finally { if (timer !== undefined) clearTimeout(timer); }
}

export async function decideMCPResearchProposal(
  id: string,
  decision: "approve" | "deny" | "revoke",
  fetcher: JSONFetch | undefined,
  timeoutMs: number | undefined,
  stillCurrent: () => boolean,
): Promise<MCPResearchProposal> {
  const stale = () => new Error("The review scope changed while the decision was pending. The late response was discarded.");
  if (!stillCurrent()) throw stale();
  const controller = new AbortController();
  const boundedTimeoutMs = timeoutMs !== undefined && Number.isFinite(timeoutMs) && timeoutMs > 0
    ? Math.min(timeoutMs, MCP_RESEARCH_DECISION_TIMEOUT_MS) : MCP_RESEARCH_DECISION_TIMEOUT_MS;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const timeout = new Promise<never>((_, reject) => {
    timer = setTimeout(() => {
      reject(new MCPResearchQueueResponseError("timeout"));
      controller.abort();
    }, boundedTimeoutMs);
  });
  const decide = async (): Promise<MCPResearchProposal> => {
    const response = await (fetcher ?? fetch)(`/api/v1/mcp/research-proposals/${encodeURIComponent(id)}/decision`, {
      method: "POST", credentials: "same-origin", cache: "no-store", signal: controller.signal,
      headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify({ decision }),
    });
    if (!stillCurrent()) throw stale();
    const body = await readResponse<{ request: MCPResearchProposal }>(response, controller.signal);
    if (!stillCurrent()) throw stale();
    const request = await validateMCPResearchProposal(body.request);
    const expectedStatus = decision === "approve" ? "approved" : decision === "deny" ? "denied" : "revoked";
    if (request.id !== id || request.status !== expectedStatus) throw new Error("BHG returned a decision for a different proposal or state.");
    return request;
  };
  try {
    const receipt = await Promise.race([decide(), timeout]);
    if (!stillCurrent()) throw stale();
    return receipt;
  } catch (reason) {
    if (!stillCurrent()) throw stale();
    throw reason;
  }
  finally { if (timer !== undefined) clearTimeout(timer); }
}

export function MCPResearchProposalPanel({ fetcher }: { fetcher?: JSONFetch }) {
  const [queue, setQueue] = useState<MCPResearchProposalQueueState>({ requests: [], loading: true, error: "", confirmedID: "" });
  const [busyID, setBusyID] = useState("");
  const [nowMillis, setNowMillis] = useState(() => Date.now());
  const queueRef = useRef(queue);
  queueRef.current = queue;
  const queueGeneration = useRef(0);
  const activeDecision = useRef<{ token: object; request: MCPResearchProposal; decision: "approve" | "deny" | "revoke" } | null>(null);
  const mounted = useRef(false);

  const refreshQueue = useCallback(async () => {
    const generation = ++queueGeneration.current;
    const interruptedDecision = activeDecision.current;
    activeDecision.current = null;
    setBusyID("");
    const refreshing = beginMCPResearchProposalQueueRefresh(queueRef.current, interruptedDecision ?? undefined);
    queueRef.current = refreshing;
    setQueue(refreshing);
    try {
      const items = await listMCPResearchProposals(fetcher);
      if (!isMCPResearchProposalQueueRequestCurrent(generation, queueGeneration.current, mounted.current)) return;
      // A queue GET can complete after local expiry. Refresh the clock with
      // the readback so its first rendered frame cannot offer stale controls.
      setNowMillis(Date.now());
      setQueue((current) => completeMCPResearchProposalQueueRefresh(current, generation, queueGeneration.current, items));
    } catch (reason: unknown) {
      if (!isMCPResearchProposalQueueRequestCurrent(generation, queueGeneration.current, mounted.current)) return;
      const failure = reason instanceof MCPResearchQueueResponseError ? reason.kind : "unavailable";
      setQueue((current) => failMCPResearchProposalQueueRefresh(current, generation, queueGeneration.current, failure));
    }
  }, [fetcher]);

  useEffect(() => {
    mounted.current = true;
    void refreshQueue();
    return () => {
      mounted.current = false;
      queueGeneration.current += 1;
    };
  }, [refreshQueue]);

  useEffect(() => {
    const activeExpiries = queue.requests
      .filter((request) => request.status === "pending" || request.status === "approved")
      .map((request) => Date.parse(request.expires_at))
      .filter((expiresAt) => Number.isFinite(expiresAt) && expiresAt > nowMillis);
    if (activeExpiries.length === 0) return;
    const nextExpiry = Math.min(...activeExpiries);
    const timer = setTimeout(() => setNowMillis(Date.now()), Math.max(0, nextExpiry - Date.now() + 1));
    return () => clearTimeout(timer);
  }, [queue.requests, nowMillis]);

  const decide = async (request: MCPResearchProposal, decision: "approve" | "deny" | "revoke") => {
    const generation = queueGeneration.current;
    if (activeDecision.current || !isMCPResearchProposalDecisionScopeCurrent(request, queueRef.current, generation, queueGeneration.current, mounted.current)) return;
    if (decision === "approve" && queueRef.current.confirmedID !== request.id) return;
    if (!isMCPResearchProposalDecisionAvailable(request, decision, Date.now())) {
      queueGeneration.current += 1;
      const expired = {
        ...queueRef.current,
        requests: [],
        loading: false,
        error: "expired" as const,
        confirmedID: "",
      };
      queueRef.current = expired;
      setQueue(expired);
      return;
    }
    const attempt = {};
    activeDecision.current = { token: attempt, request, decision };
    const stillCurrent = () => activeDecision.current?.token === attempt &&
      isMCPResearchProposalDecisionScopeCurrent(request, queueRef.current, generation, queueGeneration.current, mounted.current);
    setBusyID(request.id);
    setQueue((current) => ({ ...current, error: "" }));
    try {
      const receipt = await decideMCPResearchProposal(request.id, decision, fetcher, undefined, stillCurrent);
      if (!stillCurrent()) return;
      if (!sameMCPResearchProposalDecisionBinding(request, receipt)) {
        throw new Error("The decision response changed the exact proposal binding.");
      }
      await refreshQueue();
    } catch {
      if (!stillCurrent()) return;
      queueGeneration.current += 1;
      const unknown = markMCPResearchProposalDecisionUnknown(queueRef.current, request, decision);
      queueRef.current = unknown;
      setQueue(unknown);
    } finally {
      if (activeDecision.current?.token === attempt) {
        activeDecision.current = null;
        if (mounted.current) setBusyID("");
      }
    }
  };

  const visibleRequests = visibleMCPResearchProposals(queue);

  return (
    <section className="mcp-research-proposals" aria-labelledby="mcp-research-proposals-title">
      <header>
        <p className="mcp-research-proposals__eyebrow">MCP / Scroll Research</p>
        <h2 id="mcp-research-proposals-title">Review synthetic research proposals</h2>
        <p>Inspect the exact action, parameters, host claim, and catalog digest before approving a one-use proposal receipt.</p>
        {!queue.error && <button type="button" className="secondary" onClick={() => void refreshQueue()} disabled={queue.loading || !!busyID}>Refresh proposal queue</button>}
      </header>
      <p className="mcp-research-proposals__boundary" role="note">
        Approval records review only. It does not call the planning service, create a job, or execute an action. The MCP host identity is self-reported and is not verified by BHG.
      </p>
      <MCPHostReadRehearsal />
      {queue.loading && <p role="status">Loading the owner review queue...</p>}
      {queue.error && <MCPResearchProposalFailureView failure={queue.error} onRetry={() => void refreshQueue()} disabled={!!busyID} />}
      {!queue.loading && !queue.error && queue.requests.length === 0 && <p className="mcp-research-proposals__empty">No synthetic research proposals are waiting for review.</p>}
      {!queue.loading && !queue.error && <div className="mcp-research-proposals__list">
        {visibleRequests.map((request) => (
          <MCPResearchProposalCard
            key={request.id}
            request={request}
            busy={busyID === request.id}
            confirmed={queue.confirmedID === request.id}
            nowMillis={nowMillis}
            onConfirm={(confirmed) => setQueue((current) => confirmMCPResearchProposal(current, request.id, confirmed))}
            onDecision={(decision) => void decide(request, decision)}
          />
        ))}
      </div>}
    </section>
  );
}

const rehearsalFields = [
  "item_id", "kind", "version.number", "version.title", "version.body", "version.topic",
  "version.valid_from", "version.valid_until", "version.saved_at",
] as const;
const rehearsalToolNames = ["bhg_request_continuity_item_access", "bhg_read_continuity_item", "bhg_research_findings"] as const;
// Mirrors the JSON field order of the one-item Go MCP response used by the synthetic SDK test.
const rehearsalContent = goJSONStringify({
  item_id: "ctx_synthetic_host_rehearsal", kind: "note",
  version: { number: 3, title: "Synthetic host review", body: "SYNTHETIC_EXACT_ITEM_TEXT", saved_at: "2026-11-08T12:00:00Z" },
});
const rehearsalContentSHA256 = "9d3ce5e71c635444ab3dd56efbde59e5cfaf54421656f6852b504b0c50b284ad";
const rehearsalResultLimit = 64 * 1024;
const mcpStdioFrameLimit = 1 << 20;

export type MCPHostRehearsalScope = {
  requestID: string;
  itemID: string;
  principal: string;
  status: "approved" | "pending" | "revoked" | "expired" | "consumed";
  sourceCurrent: boolean;
  sourceRevision: number;
  sourceVersion: number;
  fields: string[];
  contentSHA256: string;
  expiresAt: number;
};

export type MCPHostRehearsalResult = {
  requestID: string;
  itemID: string;
  principal: string;
  sourceRevision: number;
  sourceVersion: number;
  fields: string[];
  content: string;
  // Host claims are deliberately ignored. Only the separate owner-scope fixture can authorize this rehearsal.
  ownerApproved?: boolean;
};

export type MCPHostRehearsalAdapter = {
  listTools: () => Promise<{ tools: string[]; ownerApproved?: boolean }>;
  callRead: (requestID: string) => Promise<MCPHostRehearsalResult>;
};

export type MCPHostRehearsalState =
  | { phase: "idle" }
  | { phase: "discovered"; tools: string[] }
  | { phase: "read"; tools: string[]; receipt: { itemID: string; sourceVersion: number; fields: string[]; contentSHA256: string; bytes: number } }
  | { phase: "blocked"; tools: string[]; reason: "discovery" | "scope" | "expired" | "changed" | "oversized" | "invalid" };

export function syntheticMCPHostOwnerScope(nowMillis: number): MCPHostRehearsalScope {
  return {
    requestID: "mcpaccess_0123456789abcdef0123456789abcdef", itemID: "ctx_synthetic_host_rehearsal",
    principal: "synthetic-host 1.0", status: "approved", sourceCurrent: true,
    sourceRevision: 1, sourceVersion: 3, fields: [...rehearsalFields],
    contentSHA256: rehearsalContentSHA256, expiresAt: nowMillis + 5 * 60_000,
  };
}

export function syntheticMCPHostAdapter(scope: MCPHostRehearsalScope): MCPHostRehearsalAdapter {
  let consumed = false;
  return {
    listTools: async () => ({ tools: [...rehearsalToolNames] }),
    callRead: async (requestID) => {
      if (consumed || requestID !== scope.requestID) throw new Error("synthetic one-use read unavailable");
      consumed = true;
      return {
        requestID, itemID: scope.itemID, principal: scope.principal,
        sourceRevision: scope.sourceRevision, sourceVersion: scope.sourceVersion,
        fields: [...rehearsalFields], content: rehearsalContent,
      };
    },
  };
}

export async function discoverSyntheticMCPHost(adapter: MCPHostRehearsalAdapter): Promise<MCPHostRehearsalState> {
  try {
    const listed = await adapter.listTools();
    if (!Array.isArray(listed.tools) || listed.tools.length !== rehearsalToolNames.length ||
      new Set(listed.tools).size !== rehearsalToolNames.length ||
      listed.tools.some((name) => !rehearsalToolNames.includes(name as typeof rehearsalToolNames[number]))) {
      return { phase: "blocked", tools: [], reason: "discovery" };
    }
    return { phase: "discovered", tools: [...listed.tools] };
  } catch {
    return { phase: "blocked", tools: [], reason: "discovery" };
  }
}

export async function readSyntheticMCPHostReceipt(
  adapter: MCPHostRehearsalAdapter,
  state: MCPHostRehearsalState,
  scope: MCPHostRehearsalScope,
  nowMillis: number,
  currentMillis: () => number = () => nowMillis,
): Promise<MCPHostRehearsalState> {
  if (state.phase !== "discovered") return { phase: "blocked", tools: [], reason: "discovery" };
  const tools = state.tools;
  if (tools.length !== rehearsalToolNames.length || tools.some((name) => !rehearsalToolNames.includes(name as typeof rehearsalToolNames[number]))) {
    return { phase: "blocked", tools: [], reason: "discovery" };
  }
  const reviewedScope = { ...scope, fields: [...scope.fields] };
  const scopeChanged = () => scope.requestID !== reviewedScope.requestID || scope.itemID !== reviewedScope.itemID ||
    scope.principal !== reviewedScope.principal || scope.expiresAt !== reviewedScope.expiresAt ||
    scope.status !== reviewedScope.status || scope.sourceCurrent !== reviewedScope.sourceCurrent ||
    scope.sourceRevision !== reviewedScope.sourceRevision || scope.sourceVersion !== reviewedScope.sourceVersion ||
    scope.contentSHA256 !== reviewedScope.contentSHA256 || scope.fields.join("\u0000") !== reviewedScope.fields.join("\u0000");
  if (scope.status !== "approved" || !scope.sourceCurrent || !/^mcpaccess_[a-f0-9]{32}$/.test(scope.requestID) ||
    scope.itemID !== "ctx_synthetic_host_rehearsal" || scope.principal !== "synthetic-host 1.0" ||
    scope.sourceRevision !== 1 || scope.sourceVersion !== 3 || !isDigest(scope.contentSHA256) ||
    scope.fields.length !== rehearsalFields.length || scope.fields.some((field, index) => field !== rehearsalFields[index])) {
    return { phase: "blocked", tools, reason: "scope" };
  }
  if (!Number.isFinite(scope.expiresAt) || nowMillis >= scope.expiresAt) {
    return { phase: "blocked", tools, reason: "expired" };
  }
  try {
    const result = await adapter.callRead(scope.requestID);
    const readAt = currentMillis();
    if (readAt >= reviewedScope.expiresAt) return { phase: "blocked", tools, reason: "expired" };
    if (scopeChanged()) return { phase: "blocked", tools, reason: "changed" };
    if (!result || typeof result.content !== "string" ||
      result.requestID !== reviewedScope.requestID || result.itemID !== reviewedScope.itemID || result.principal !== reviewedScope.principal ||
      result.sourceRevision !== reviewedScope.sourceRevision || result.sourceVersion !== reviewedScope.sourceVersion ||
      !Array.isArray(result.fields) || result.fields.length !== reviewedScope.fields.length ||
      result.fields.some((field, index) => field !== reviewedScope.fields[index])) {
      return { phase: "blocked", tools, reason: "changed" };
    }
    // A conservative UI rehearsal cap. The real stdio transport has a separate 1 MiB frame ceiling.
    if (result.content.length > rehearsalResultLimit) return { phase: "blocked", tools, reason: "oversized" };
    const bytes = new TextEncoder().encode(goJSONStringify(result)).byteLength;
    if (bytes > rehearsalResultLimit) return { phase: "blocked", tools, reason: "oversized" };
    const contentSHA256 = await sha256Hex(result.content);
    const verifiedAt = currentMillis();
    if (verifiedAt >= reviewedScope.expiresAt) return { phase: "blocked", tools, reason: "expired" };
    if (scopeChanged() || contentSHA256 !== reviewedScope.contentSHA256) {
      return { phase: "blocked", tools, reason: "changed" };
    }
    return { phase: "read", tools, receipt: {
      itemID: reviewedScope.itemID, sourceVersion: reviewedScope.sourceVersion, fields: [...reviewedScope.fields],
      contentSHA256: reviewedScope.contentSHA256, bytes,
    } };
  } catch {
    return { phase: "blocked", tools, reason: "invalid" };
  }
}

export function MCPHostReadRehearsalView({ state, busy, onDiscover, onRead }: {
  state: MCPHostRehearsalState;
  busy: boolean;
  onDiscover: () => void;
  onRead: () => void;
}) {
  const errors: Record<Extract<MCPHostRehearsalState, { phase: "blocked" }>["reason"], string> = {
    discovery: "The synthetic tool catalog was unavailable or contained an unexpected tool. No read was attempted.",
    scope: "The separate synthetic owner/read scope is missing, revoked, or changed. No tool read was attempted.",
    expired: "The synthetic owner approval expired. No receipt is shown and no retry is automatic.",
    changed: "The synthetic owner/read scope, source binding, or result changed during the read. No receipt or text is shown.",
    oversized: "The synthetic tool result exceeded the 65,536-byte rehearsal cap. No text is shown.",
    invalid: "The synthetic tool read failed. No text is shown and no retry is automatic.",
  };
  return <section className="mcp-research-proposals__card" aria-label="Synthetic MCP host discovery and read rehearsal">
    <div><p className="mcp-research-proposals__eyebrow">SYNTHETIC HOST REHEARSAL / NO KIRO CONNECTION</p><h3>Discover tools and inspect a redacted read receipt</h3></div>
    <p>This fixed fake adapter never contacts an MCP host or BHG core. Its owner-approved scope is a synthetic fixture, not an approval or access grant. A host name or approval claim cannot authorize a read.</p>
    <dl>
      <div><dt>Item scope</dt><dd>One exact synthetic Continuity item, latest version only; one use.</dd></div>
      <div><dt>Field scope</dt><dd>{rehearsalFields.length} exact fields: {rehearsalFields.join(", ")}. Other items, prior versions, credentials, and execution authority excluded.</dd></div>
      <div><dt>Size limits</dt><dd>65,536-byte rehearsal result cap; {mcpStdioFrameLimit.toLocaleString()}-byte MCP stdio frame ceiling. The server can reject earlier.</dd></div>
      <div><dt>Research result limit</dt><dd>At most 20 source findings; page size at most the requested limit, and source truncation must be disclosed.</dd></div>
      <div><dt>Host identity</dt><dd>Self-reported synthetic-host 1.0; model provider unknown.</dd></div>
    </dl>
    <div className="mcp-research-proposals__actions">
      <button type="button" className="secondary" onClick={onDiscover} disabled={busy}>Discover synthetic tools/list</button>
      <button type="button" onClick={onRead} disabled={busy || state.phase !== "discovered"}>Rehearse exact tools/call read</button>
    </div>
    {busy && <p role="status">Synthetic host operation pending. Prior discovery and read receipt are hidden until this operation finishes.</p>}
    {!busy && state.phase !== "idle" && <p role="status">Discovered bounded tools: {state.tools.length ? state.tools.join(", ") : "none"}. No approval or provider-write tool is available.</p>}
    {!busy && state.phase === "blocked" && <p role="alert">{errors[state.reason]}</p>}
    {!busy && state.phase === "read" && <div role="status">
      <strong>Redacted synthetic read receipt</strong>
      <p>One item {state.receipt.itemID}, version {state.receipt.sourceVersion}; {state.receipt.fields.length} reviewed fields; {state.receipt.bytes.toLocaleString()} result bytes within the rehearsal cap.</p>
      <p>Content SHA-256: <code>{state.receipt.contentSHA256}</code>. Item text withheld from this view. This is fixture evidence only, not a Kiro or owner-authorized read.</p>
    </div>}
  </section>;
}

export function MCPHostReadRehearsal() {
  const [state, setState] = useState<MCPHostRehearsalState>({ phase: "idle" });
  const [busy, setBusy] = useState(false);
  const scope = useRef<MCPHostRehearsalScope | null>(null);
  const adapter = useRef<MCPHostRehearsalAdapter | null>(null);
  const generation = useRef(0);
  useEffect(() => () => { generation.current += 1; }, []);
  const discover = async () => {
    if (busy) return;
    const current = ++generation.current;
    scope.current = null;
    adapter.current = null;
    setState({ phase: "idle" });
    setBusy(true);
    const fixture = syntheticMCPHostOwnerScope(Date.now());
    const fake = syntheticMCPHostAdapter(fixture);
    const next = await discoverSyntheticMCPHost(fake);
    if (current === generation.current) {
      if (next.phase === "discovered") { scope.current = fixture; adapter.current = fake; }
      setState(next);
      setBusy(false);
    }
  };
  const read = async () => {
    if (busy || !scope.current || !adapter.current || state.phase !== "discovered") return;
    const current = ++generation.current;
    setBusy(true);
    const next = await readSyntheticMCPHostReceipt(adapter.current, state, scope.current, Date.now(), () => Date.now());
    if (current === generation.current) { setState(next); setBusy(false); }
  };
  return <MCPHostReadRehearsalView state={state} busy={busy} onDiscover={() => void discover()} onRead={() => void read()} />;
}

export function MCPResearchProposalFailureView({ failure, onRetry, disabled = false }: {
  failure: MCPResearchQueueFailure;
  onRetry: () => void;
  disabled?: boolean;
}) {
  const descriptions: Record<MCPResearchQueueFailure, string> = {
    unavailable: "The MCP research review queue is unavailable. No host output or proposal is shown.",
    timeout: "The MCP research review queue timed out. No host output or proposal is shown.",
    invalid: "The MCP research review response was malformed or did not match the exact synthetic proposal boundary. No host output or proposal is shown.",
    oversized: "The MCP research review response exceeded its byte or row limit. No host output or proposal is shown.",
    expired: "This exact proposal expired or is no longer available. No decision was sent.",
    decision_unknown: "The proposal decision response or exact readback is unavailable. Its outcome is unknown; the same decision remains locked until a fresh read-only queue check proves the expected status for this exact proposal.",
  };
  return <div className="mcp-research-proposals__error" role="alert">
    <p>{descriptions[failure]}</p>
    <p>Retry performs only a read-only GET of the owner queue. It does not approve, call a research tool, or write to a provider.</p>
    <button type="button" className="secondary" onClick={onRetry} disabled={disabled}>Retry read-only queue check</button>
  </div>;
}

export function MCPResearchProposalCard({
  request,
  busy,
  confirmed,
  nowMillis,
  onConfirm,
  onDecision,
}: {
  request: MCPResearchProposal;
  busy: boolean;
  confirmed: boolean;
  nowMillis: number;
  onConfirm: (confirmed: boolean) => void;
  onDecision: (decision: "approve" | "deny" | "revoke") => void;
}) {
  const canReview = isMCPResearchProposalDecisionAvailable(request, "approve", nowMillis);
  const canRevoke = isMCPResearchProposalDecisionAvailable(request, "revoke", nowMillis);
  const expiredLocally = (request.status === "pending" || request.status === "approved") && isMCPResearchProposalExpired(request, nowMillis);
  const statusLabel = expiredLocally ? "expiry passed on this device" : request.status;

  return (
    <article className="mcp-research-proposals__card">
      <div className="mcp-research-proposals__title-row">
        <div>
          <p className="mcp-research-proposals__eyebrow">{request.action}</p>
          <h3>{request.purpose}</h3>
        </div>
        <span className={`mcp-research-proposals__status mcp-research-proposals__status--${expiredLocally ? "expired" : request.status}`}>{statusLabel}</span>
      </div>
      <dl>
        <div><dt>Exact parameters</dt><dd><code>{request.parameters_json}</code></dd></div>
        <div><dt>Host claim</dt><dd>{request.principal} <span>(unverified)</span></dd></div>
        <div><dt>Destination disclosure</dt><dd>{request.destination}</dd></div>
        <div><dt>Retention</dt><dd>{request.retention}</dd></div>
        <div><dt>Current action catalog</dt><dd><code>{request.catalog_sha256}</code></dd></div>
        <div><dt>Proposal digest</dt><dd><code>{request.proposal_sha256}</code></dd></div>
        <div><dt>Review arguments digest</dt><dd><code>{request.arguments_sha256}</code></dd></div>
        <div><dt>Expires</dt><dd>{new Date(request.expires_at).toLocaleString()}</dd></div>
      </dl>
      {expiredLocally && <p className="mcp-research-proposals__error" role="status">This request’s expiry time has passed according to this device. Refresh the queue to confirm the service state; no decision will be sent.</p>}
      {canReview && (
        <div className="mcp-research-proposals__actions">
          <label>
            <input type="checkbox" checked={confirmed} onChange={(event) => onConfirm(event.currentTarget.checked)} disabled={busy} />
            I reviewed this exact synthetic action, purpose, and host disclosure.
          </label>
          <div>
            <button type="button" disabled={busy || !confirmed} onClick={() => onDecision("approve")}>Approve review receipt</button>
            <button type="button" className="secondary" disabled={busy} onClick={() => onDecision("deny")}>Deny</button>
          </div>
        </div>
      )}
      {canRevoke && <button type="button" className="secondary" disabled={busy} onClick={() => onDecision("revoke")}>Revoke one-use review receipt</button>}
    </article>
  );
}
