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
  error: string;
  confirmedID: string;
};

export function isMCPResearchProposalQueueRequestCurrent(requestGeneration: number, activeGeneration: number, mounted: boolean): boolean {
  return mounted && requestGeneration === activeGeneration;
}

export function beginMCPResearchProposalQueueRefresh(state: MCPResearchProposalQueueState): MCPResearchProposalQueueState {
  return { ...state, requests: [], loading: true, error: "", confirmedID: "" };
}

export function completeMCPResearchProposalQueueRefresh(
  state: MCPResearchProposalQueueState,
  requestGeneration: number,
  activeGeneration: number,
  requests: MCPResearchProposal[],
): MCPResearchProposalQueueState {
  if (requestGeneration !== activeGeneration) return state;
  return { ...state, requests: [...requests], loading: false, error: "", confirmedID: "" };
}

export function failMCPResearchProposalQueueRefresh(
  state: MCPResearchProposalQueueState,
  requestGeneration: number,
  activeGeneration: number,
  error: string,
): MCPResearchProposalQueueState {
  if (requestGeneration !== activeGeneration) return state;
  return { ...state, requests: [], loading: false, error, confirmedID: "" };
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
const SYNTHETIC_PARAMETERS = { scroll: "SYNTHETIC-CONTROL-001" } as const;
const DESTINATION_DISCLOSURE = (principal: string) =>
  `Self-reported MCP host "${principal}" requested an inert BHG review item. No configured model provider is visible to BHG.`;
const RETENTION_DISCLOSURE =
  "The proposal metadata and synthetic parameters remain in BHG process memory until expiry, bounded pruning, or process exit. The MCP host already supplied these parameters and may retain its copy.";

function errorMessage(body: unknown, status: number): string {
  if (body && typeof body === "object" && "error" in body && typeof body.error === "string") return body.error;
  return `BHG could not load or update the review request (HTTP ${status}).`;
}

async function readResponse<T>(response: Response): Promise<T> {
  const body = await response.json().catch(() => null) as unknown;
  if (!response.ok) throw new Error(errorMessage(body, response.status));
  if (!body || typeof body !== "object") throw new Error("BHG returned an incomplete proposal response.");
  return body as T;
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

export async function listMCPResearchProposals(fetcher: JSONFetch = fetch): Promise<MCPResearchProposal[]> {
  const response = await fetcher("/api/v1/mcp/research-proposals", {
    method: "GET", credentials: "same-origin", cache: "no-store",
    headers: { Accept: "application/json" },
  });
  const body = await readResponse<{ requests: MCPResearchProposal[]; read_only: boolean }>(response);
  if (!body.read_only || !Array.isArray(body.requests) || body.requests.length > MAX_MCP_RESEARCH_PROPOSALS) {
    throw new Error("BHG returned an incomplete or oversized owner review queue.");
  }
  const ids = new Set<string>();
  for (const request of body.requests) {
    if (!request || typeof request !== "object" || Array.isArray(request) || typeof request.id !== "string" || ids.has(request.id)) {
      throw new Error("BHG returned duplicate or invalid proposal IDs in the owner review queue.");
    }
    ids.add(request.id);
  }
  return Promise.all(body.requests.map(validateMCPResearchProposal));
}

export async function decideMCPResearchProposal(id: string, decision: "approve" | "deny" | "revoke", fetcher: JSONFetch = fetch): Promise<MCPResearchProposal> {
  const response = await fetcher(`/api/v1/mcp/research-proposals/${encodeURIComponent(id)}/decision`, {
    method: "POST", credentials: "same-origin", cache: "no-store",
    headers: { "Content-Type": "application/json", Accept: "application/json" },
    body: JSON.stringify({ decision }),
  });
  const body = await readResponse<{ request: MCPResearchProposal }>(response);
  const request = await validateMCPResearchProposal(body.request);
  const expectedStatus = decision === "approve" ? "approved" : decision === "deny" ? "denied" : "revoked";
  if (request.id !== id || request.status !== expectedStatus) throw new Error("BHG returned a decision for a different proposal or state.");
  return request;
}

export function MCPResearchProposalPanel({ fetcher }: { fetcher?: JSONFetch }) {
  const [queue, setQueue] = useState<MCPResearchProposalQueueState>({ requests: [], loading: true, error: "", confirmedID: "" });
  const [busyID, setBusyID] = useState("");
  const [nowMillis, setNowMillis] = useState(() => Date.now());
  const queueGeneration = useRef(0);
  const mounted = useRef(false);

  const refreshQueue = useCallback(async () => {
    const generation = ++queueGeneration.current;
    setQueue((current) => beginMCPResearchProposalQueueRefresh(current));
    try {
      const items = await listMCPResearchProposals(fetcher);
      if (!isMCPResearchProposalQueueRequestCurrent(generation, queueGeneration.current, mounted.current)) return;
      setQueue((current) => completeMCPResearchProposalQueueRefresh(current, generation, queueGeneration.current, items));
    } catch (reason: unknown) {
      if (!isMCPResearchProposalQueueRequestCurrent(generation, queueGeneration.current, mounted.current)) return;
      const message = reason instanceof Error ? reason.message : "BHG could not load the owner review queue.";
      setQueue((current) => failMCPResearchProposalQueueRefresh(current, generation, queueGeneration.current, message));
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
    if (!isMCPResearchProposalDecisionAvailable(request, decision, Date.now())) {
      queueGeneration.current += 1;
      setQueue((current) => ({
        ...current,
        requests: [],
        loading: false,
        error: "This exact proposal has expired or is no longer available. Refresh the queue to confirm the service state; no decision was sent.",
        confirmedID: "",
      }));
      return;
    }
    setBusyID(request.id);
    setQueue((current) => ({ ...current, error: "" }));
    try {
      await decideMCPResearchProposal(request.id, decision, fetcher);
      if (!mounted.current) return;
      setQueue((current) => ({ ...current, confirmedID: "" }));
      await refreshQueue();
    } catch (reason) {
      if (!mounted.current) return;
      queueGeneration.current += 1;
      const message = reason instanceof Error ? reason.message : "BHG could not update this exact proposal.";
      setQueue((current) => ({ ...current, requests: [], loading: false, error: message, confirmedID: "" }));
    } finally {
      if (mounted.current) setBusyID("");
    }
  };

  const visibleRequests = visibleMCPResearchProposals(queue);

  return (
    <section className="mcp-research-proposals" aria-labelledby="mcp-research-proposals-title">
      <header>
        <p className="mcp-research-proposals__eyebrow">MCP / Scroll Research</p>
        <h2 id="mcp-research-proposals-title">Review synthetic research proposals</h2>
        <p>Inspect the exact action, parameters, host claim, and catalog digest before approving a one-use proposal receipt.</p>
        <button type="button" className="secondary" onClick={() => void refreshQueue()}>Refresh proposal queue</button>
      </header>
      <p className="mcp-research-proposals__boundary" role="note">
        Approval records review only. It does not call the planning service, create a job, or execute an action. The MCP host identity is self-reported and is not verified by BHG.
      </p>
      {queue.loading && <p role="status">Loading the owner review queue...</p>}
      {queue.error && <p className="mcp-research-proposals__error" role="alert">{queue.error}</p>}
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
