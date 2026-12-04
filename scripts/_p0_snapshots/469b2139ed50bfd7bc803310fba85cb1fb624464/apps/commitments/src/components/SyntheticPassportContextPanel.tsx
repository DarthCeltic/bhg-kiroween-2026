import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import "./synthetic-passport-context-panel.css";

const continuityItemsPath = "/api/v1/continuity/items";
const sessionOnlyRetention = "process_session_only";
const sessionOnlyRecovery = "not_recovered_after_restart";
const unqualifiedVault = "not_qualified";
const maxSyntheticSourceBytes = 1 << 20;

export type SyntheticPassportSource = {
  source_id: string;
  source_ref: string;
  message_ref: string;
  source_text: string;
  message_text: string;
  start_byte: number;
  end_byte: number;
  model_proposal?: SyntheticPassportModelProposalBinding;
};

export type SyntheticPassportModelProposalBinding = {
  proposal_id: string;
  proposal_state: "accepted_as_proposal";
  proposal_source_id: string;
  proposal_source_filename: string;
  proposal_source_sha256: string;
  proposal_source_byte_length: number;
  proposal_quote: string;
  proposal_start_byte: number;
  proposal_end_byte: number;
  model_name: string;
  model_digest: string;
  model_qualification_status: "not_qualified";
};

export type SyntheticPassportProvenance = {
  source_id: string;
  source_kind: "synthetic";
  source_ref: string;
  message_ref: string;
  source_sha256: string;
  message_sha256: string;
  start_byte: number;
  end_byte: number;
  quote_sha256: string;
  capture_mode: "owner_selected" | "model_reviewed";
  review_state: "owner_reviewed";
  model_name?: string;
  model_digest?: string;
  model_qualification_status?: "not_qualified";
};

export type SyntheticPassportVersion = {
  number: number;
  title: string;
  body: string;
  topic?: string;
  valid_from?: string;
  valid_until?: string;
  saved_at: string;
  provenance?: SyntheticPassportProvenance;
};

export type SyntheticPassportItem = {
  id: string;
  kind: "note" | "plan";
  versions: SyntheticPassportVersion[];
};

export type SyntheticPassportSnapshot = {
  items: SyntheticPassportItem[];
  retention: string;
  recovery: string;
  vault_qualification: string;
  etag: string;
};

export type SyntheticPassportForgetReceipt = {
  item_id: string;
  removed: boolean;
  absent_from_current_session: boolean;
  revision: number;
  remaining_items: number;
  retention: string;
  recovery: string;
  vault_qualification: string;
  erasure_guarantee: string;
};

type FetchLike = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export class SyntheticPassportRequestError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "SyntheticPassportRequestError";
    this.status = status;
  }
}

function publicRequestError(status: number): string {
  if (status === 401 || status === 403) return "Verify the BHG owner before opening this Passport session.";
  if (status === 409 || status === 412 || status === 428) return "The Passport session or item changed. Refresh the list and review the exact item before retrying.";
  if (status === 503) return "Session-only Passport is unavailable or unqualified. BHG did not switch to a storage fallback.";
  return `BHG could not complete the Passport request (HTTP ${status}). No source content was added to this error.`;
}

function failForStatus(status: number): SyntheticPassportRequestError {
  return new SyntheticPassportRequestError(status, publicRequestError(status));
}

function isSyntheticReference(value: string): boolean {
  return value.startsWith("synth-") && value.length <= 128 && !/[\s\u0000-\u001f\u007f]/.test(value);
}

function isUtf8Boundary(bytes: Uint8Array, offset: number): boolean {
  return offset === bytes.length || (bytes[offset] & 0xc0) !== 0x80;
}

function bytesToHex(bytes: Uint8Array): string {
  return Array.from(bytes, (value) => value.toString(16).padStart(2, "0")).join("");
}

async function digest(bytes: Uint8Array): Promise<string> {
  if (!globalThis.crypto?.subtle) throw new Error("WebCrypto SHA-256 is unavailable.");
  const stableBytes = new Uint8Array(new ArrayBuffer(bytes.byteLength));
  stableBytes.set(bytes);
  return bytesToHex(new Uint8Array(await globalThis.crypto.subtle.digest("SHA-256", stableBytes.buffer)));
}

export function syntheticPassportQuote(source: SyntheticPassportSource): string {
  if (!isSyntheticReference(source.source_id) || !isSyntheticReference(source.source_ref) || !isSyntheticReference(source.message_ref)) {
    throw new Error("The source must use explicit synthetic-only identifiers.");
  }
  if (typeof source.source_text !== "string" || typeof source.message_text !== "string") {
    throw new Error("Synthetic source text is unavailable.");
  }
  const sourceBytes = new TextEncoder().encode(source.source_text);
  const messageBytes = new TextEncoder().encode(source.message_text);
  if (sourceBytes.length === 0 || sourceBytes.length > maxSyntheticSourceBytes || messageBytes.length === 0 || messageBytes.length > maxSyntheticSourceBytes) {
    throw new Error("The synthetic source exceeds the bounded review size.");
  }
  if (!Number.isSafeInteger(source.start_byte) || !Number.isSafeInteger(source.end_byte) || source.start_byte < 0 || source.end_byte <= source.start_byte || source.end_byte > messageBytes.length ||
    !isUtf8Boundary(messageBytes, source.start_byte) || !isUtf8Boundary(messageBytes, source.end_byte)) {
    throw new Error("The selected source span is not a complete UTF-8 passage.");
  }
  const quoteBytes = messageBytes.slice(source.start_byte, source.end_byte);
  const quote = new TextDecoder("utf-8", { fatal: true }).decode(quoteBytes);
  if (!quote.trim()) throw new Error("Select a non-empty synthetic passage before saving.");
  return quote;
}

export async function buildSyntheticPassportProvenance(source: SyntheticPassportSource): Promise<SyntheticPassportProvenance> {
  const quote = syntheticPassportQuote(source);
  const sourceBytes = new TextEncoder().encode(source.source_text);
  const messageBytes = new TextEncoder().encode(source.message_text);
  const quoteBytes = new TextEncoder().encode(quote);
  const [sourceSHA256, messageSHA256, quoteSHA256] = await Promise.all([
    digest(sourceBytes), digest(messageBytes), digest(quoteBytes),
  ]);
  const modelProposal = source.model_proposal;
  if (modelProposal) {
    const validProposalID = /^dream-model-proposal-[A-Za-z0-9-]{1,64}$/.test(modelProposal.proposal_id);
    const expectedSourceRef = `synth-dream-${modelProposal.proposal_source_id}`;
    const expectedMessageRef = `synth-dream-${modelProposal.proposal_id}`;
    if (!validProposalID || modelProposal.proposal_state !== "accepted_as_proposal" ||
      source.source_id !== expectedSourceRef || source.source_ref !== expectedSourceRef || source.message_ref !== expectedMessageRef ||
      modelProposal.proposal_source_id !== "src-dream-synthetic-001" ||
      modelProposal.proposal_source_filename !== "synthetic-dream-agreement.txt" ||
      modelProposal.proposal_source_sha256 !== sourceSHA256 || modelProposal.proposal_source_byte_length !== sourceBytes.length ||
      messageSHA256 !== sourceSHA256 || modelProposal.proposal_start_byte !== source.start_byte ||
      modelProposal.proposal_end_byte !== source.end_byte || modelProposal.proposal_quote !== quote ||
      !modelProposal.model_name || modelProposal.model_name.length > 128 || modelProposal.model_name.trim() !== modelProposal.model_name || /[\u0000-\u001f\u007f]/.test(modelProposal.model_name) ||
      !/^[0-9a-f]{64}$/.test(modelProposal.model_digest) || modelProposal.model_qualification_status !== "not_qualified") {
      throw new Error("The accepted synthetic Dream proposal is stale or no longer matches its exact source and model.");
    }
  }
  return {
    source_id: source.source_id,
    source_kind: "synthetic",
    source_ref: source.source_ref,
    message_ref: source.message_ref,
    source_sha256: sourceSHA256,
    message_sha256: messageSHA256,
    start_byte: source.start_byte,
    end_byte: source.end_byte,
    quote_sha256: quoteSHA256,
    capture_mode: modelProposal ? "model_reviewed" : "owner_selected",
    review_state: "owner_reviewed",
    ...(modelProposal ? {
      model_name: modelProposal.model_name,
      model_digest: modelProposal.model_digest,
      model_qualification_status: "not_qualified" as const,
    } : {}),
  };
}

function validETag(value: string | null): value is string {
  return value !== null && /^"continuity-.+-(0|[1-9][0-9]*)"$/.test(value);
}

async function responseJSON<T>(response: Response): Promise<T> {
  if (!response.ok) throw failForStatus(response.status);
  try {
    return await response.json() as T;
  } catch {
    throw new SyntheticPassportRequestError(502, "BHG returned an unreadable Passport result. Refresh before retrying.");
  }
}

function validSnapshotShape(body: unknown): body is Omit<SyntheticPassportSnapshot, "etag"> {
  if (!body || typeof body !== "object") return false;
  const value = body as Record<string, unknown>;
  return Array.isArray(value.items) && value.items.every((item) => {
    if (!item || typeof item !== "object") return false;
    const candidate = item as Record<string, unknown>;
    if (typeof candidate.id !== "string" || (candidate.kind !== "note" && candidate.kind !== "plan") || !Array.isArray(candidate.versions)) return false;
    return candidate.versions.every((version) => {
      if (!version || typeof version !== "object") return false;
      const saved = version as Record<string, unknown>;
      return Number.isSafeInteger(saved.number) && typeof saved.title === "string" && typeof saved.body === "string" && typeof saved.saved_at === "string";
    });
  }) && typeof value.retention === "string" && typeof value.recovery === "string" && typeof value.vault_qualification === "string";
}

export async function loadSessionPassport(fetcher: FetchLike = fetch): Promise<SyntheticPassportSnapshot> {
  let response: Response;
  try {
    response = await fetcher(continuityItemsPath, { method: "GET", credentials: "same-origin", cache: "no-store" });
  } catch {
    throw new SyntheticPassportRequestError(0, "Could not reach BHG. No Passport action was attempted.");
  }
  const body = await responseJSON<unknown>(response);
  if (!validSnapshotShape(body)) throw new SyntheticPassportRequestError(502, "BHG returned an incomplete Passport list. Refresh before continuing.");
  const etag = response.headers.get("ETag");
  if (!validETag(etag)) throw new SyntheticPassportRequestError(502, "BHG did not return a current session revision. Reload Passport before making changes.");
  if (body.retention !== sessionOnlyRetention || body.recovery !== sessionOnlyRecovery || body.vault_qualification !== unqualifiedVault) {
    throw new SyntheticPassportRequestError(503, "This panel requires process-session Continuity. Durable storage and restart recovery are not enabled here.");
  }
  return { ...body, etag };
}

function sameProvenance(left: SyntheticPassportProvenance | undefined, right: SyntheticPassportProvenance): boolean {
  if (!left) return false;
  return left.source_id === right.source_id && left.source_kind === right.source_kind && left.source_ref === right.source_ref &&
    left.message_ref === right.message_ref && left.source_sha256 === right.source_sha256 && left.message_sha256 === right.message_sha256 &&
    left.start_byte === right.start_byte && left.end_byte === right.end_byte && left.quote_sha256 === right.quote_sha256 &&
    left.capture_mode === right.capture_mode && left.review_state === right.review_state &&
    left.model_name === right.model_name && left.model_digest === right.model_digest &&
    left.model_qualification_status === right.model_qualification_status;
}

function versionMatches(version: SyntheticPassportVersion | undefined, title: string, body: string, provenance: SyntheticPassportProvenance): boolean {
  return Boolean(version && version.title === title && version.body === body && sameProvenance(version.provenance, provenance));
}

function etagRevision(etag: string): number | null {
  const match = etag.match(/-(0|[1-9][0-9]*)"$/);
  if (!match) return null;
  const revision = Number(match[1]);
  return Number.isSafeInteger(revision) ? revision : null;
}

async function postJSON<T>(fetcher: FetchLike, path: string, etag: string, payload: unknown): Promise<T> {
  if (!validETag(etag)) throw new SyntheticPassportRequestError(428, "Load the current Passport list before changing an item.");
  let response: Response;
  try {
    response = await fetcher(path, {
      method: "POST",
      credentials: "same-origin",
      cache: "no-store",
      headers: { "Content-Type": "application/json", "If-Match": etag },
      body: JSON.stringify(payload),
    });
  } catch {
    throw new SyntheticPassportRequestError(0, "BHG could not be reached. Refresh Passport before retrying this action.");
  }
  return responseJSON<T>(response);
}

export async function saveSyntheticPassportContext(
  source: SyntheticPassportSource,
  titleInput: string,
  bodyInput: string,
  snapshot: SyntheticPassportSnapshot,
  confirmedExactSource: boolean,
  fetcher: FetchLike = fetch,
): Promise<{ item: SyntheticPassportItem; snapshot: SyntheticPassportSnapshot }> {
  const title = titleInput.trim();
  const body = bodyInput.trim();
  if (!confirmedExactSource) throw new SyntheticPassportRequestError(400, "Review the exact synthetic passage and confirm before saving.");
  if (!title || !body || title.length > 120 || body.length > 8000) throw new SyntheticPassportRequestError(400, "Add a valid title and owner-written wording before saving.");
  const provenance = await buildSyntheticPassportProvenance(source);
  const created = await postJSON<SyntheticPassportItem>(fetcher, continuityItemsPath, snapshot.etag, {
    kind: "note",
    title,
    body,
    provenance,
  });
  if (!created?.id || created.kind !== "note" || !versionMatches(created.versions?.[0], title, body, provenance) || created.versions.length !== 1) {
    throw new SyntheticPassportRequestError(502, "BHG did not return the exact item and provenance you reviewed. Refresh before retrying.");
  }
  const readback = await loadSessionPassport(fetcher);
  const recovered = readback.items.find((item) => item.id === created.id);
  const beforeRevision = etagRevision(snapshot.etag);
  const afterRevision = etagRevision(readback.etag);
  const sameSourceItems = readback.items.filter((candidate) => itemMatchesSource(candidate, source));
  if (readback.etag === snapshot.etag || beforeRevision === null || afterRevision === null || afterRevision <= beforeRevision ||
    sameSourceItems.length !== 1 || sameSourceItems[0].id !== created.id || !recovered || recovered.versions.length !== 1 ||
    !versionMatches(recovered.versions[0], title, body, provenance)) {
    throw new SyntheticPassportRequestError(503, "The saved item could not be matched in a fresh session readback. Refresh before retrying.");
  }
  return { item: recovered, snapshot: readback };
}

export async function forgetSyntheticPassportContext(
  item: SyntheticPassportItem,
  snapshot: SyntheticPassportSnapshot,
  confirmedExactItem: boolean,
  fetcher: FetchLike = fetch,
): Promise<{ receipt: SyntheticPassportForgetReceipt; snapshot: SyntheticPassportSnapshot }> {
  if (!confirmedExactItem) throw new SyntheticPassportRequestError(400, "Review the exact saved item and confirm before forgetting it.");
  const current = item.versions[item.versions.length - 1];
  if (!item.id || !current || current.number < 1 || !current.provenance || current.provenance.source_kind !== "synthetic") {
    throw new SyntheticPassportRequestError(409, "Only one current, source-linked synthetic item can be forgotten in this flow.");
  }
  const payload = { expected_version: current.number, confirm_exact_item: true };
  const receipt = await postJSON<SyntheticPassportForgetReceipt>(
    fetcher,
    `${continuityItemsPath}/${encodeURIComponent(item.id)}/forget`,
    snapshot.etag,
    payload,
  );
  if (receipt.item_id !== item.id || receipt.removed !== true || receipt.absent_from_current_session !== true ||
    receipt.retention !== sessionOnlyRetention || receipt.recovery !== sessionOnlyRecovery || receipt.vault_qualification !== unqualifiedVault ||
    receipt.erasure_guarantee !== "not_securely_erased") {
    throw new SyntheticPassportRequestError(502, "BHG did not return a session-only forget receipt. Refresh before making another change.");
  }
  const readback = await loadSessionPassport(fetcher);
  const beforeRevision = etagRevision(snapshot.etag);
  const afterRevision = etagRevision(readback.etag);
  if (beforeRevision === null || afterRevision === null || afterRevision <= beforeRevision ||
    receipt.revision !== afterRevision || readback.items.some((candidate) => candidate.id === item.id)) {
    throw new SyntheticPassportRequestError(503, "BHG could not verify the requested revision and item absence. Refresh before retrying.");
  }
  return { receipt, snapshot: readback };
}

function currentVersion(item: SyntheticPassportItem): SyntheticPassportVersion | undefined {
  return item.versions[item.versions.length - 1];
}

function itemMatchesSource(item: SyntheticPassportItem, source: SyntheticPassportSource): boolean {
  const provenance = currentVersion(item)?.provenance;
  return provenance?.source_kind === "synthetic" && provenance.source_ref === source.source_ref && provenance.message_ref === source.message_ref;
}

function itemHasExactProvenance(item: SyntheticPassportItem, provenance: SyntheticPassportProvenance | null): boolean {
  return Boolean(provenance && sameProvenance(currentVersion(item)?.provenance, provenance));
}

function publicError(cause: unknown): string {
  return cause instanceof SyntheticPassportRequestError ? cause.message : "The synthetic Passport action failed. Refresh the session and review the source again.";
}

function quotePreview(source: SyntheticPassportSource): string {
  try {
    return syntheticPassportQuote(source);
  } catch {
    return "The selected synthetic passage is invalid or unavailable.";
  }
}

export function SyntheticPassportContextPanel({ source }: { source: SyntheticPassportSource }) {
  const [snapshot, setSnapshot] = useState<SyntheticPassportSnapshot | null>(null);
  const [workspace, setWorkspace] = useState<"checking" | "ready" | "blocked">("checking");
  const [provenance, setProvenance] = useState<SyntheticPassportProvenance | null>(null);
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [saveConfirmed, setSaveConfirmed] = useState(false);
  const [forgetConfirmed, setForgetConfirmed] = useState(false);
  const [busy, setBusy] = useState<"refresh" | "save" | "forget" | "">("");
  const busyRef = useRef(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  async function refresh() {
    if (busyRef.current) return null;
    setBusy("refresh");
    busyRef.current = true;
    setError("");
    try {
      const next = await loadSessionPassport();
      setSnapshot(next);
      setWorkspace("ready");
      return next;
    } catch (cause) {
      setSnapshot(null);
      setWorkspace("blocked");
      setError(publicError(cause));
      return null;
    } finally {
      busyRef.current = false;
      setBusy("");
    }
  }

  useEffect(() => {
    let current = true;
    setSnapshot(null);
    setWorkspace("checking");
    setProvenance(null);
    setSaveConfirmed(false);
    setForgetConfirmed(false);
    setError("");
    setNotice("");
    void Promise.all([buildSyntheticPassportProvenance(source), loadSessionPassport()]).then(([nextProvenance, nextSnapshot]) => {
      if (!current) return;
      setProvenance(nextProvenance);
      setSnapshot(nextSnapshot);
      setWorkspace("ready");
    }).catch((cause) => {
      if (!current) return;
      setWorkspace("blocked");
      setError(publicError(cause));
    });
    return () => { current = false; };
  }, [source.source_id, source.source_ref, source.message_ref, source.source_text, source.message_text, source.start_byte, source.end_byte,
    source.model_proposal?.proposal_id, source.model_proposal?.proposal_state, source.model_proposal?.proposal_source_id,
    source.model_proposal?.proposal_source_filename, source.model_proposal?.proposal_source_sha256,
    source.model_proposal?.proposal_source_byte_length, source.model_proposal?.proposal_quote,
    source.model_proposal?.proposal_start_byte, source.model_proposal?.proposal_end_byte,
    source.model_proposal?.model_name, source.model_proposal?.model_digest,
    source.model_proposal?.model_qualification_status]);

  const linkedItems = snapshot?.items.filter((item) => itemMatchesSource(item, source)) ?? [];
  const exactLinkedItems = linkedItems.filter((item) => itemHasExactProvenance(item, provenance));
  const staleLinkedItems = linkedItems.filter((item) => !itemHasExactProvenance(item, provenance));
  const existingItem = linkedItems.length === 1 && exactLinkedItems.length === 1 ? exactLinkedItems[0] : undefined;
  const version = existingItem ? currentVersion(existingItem) : undefined;
  const quote = quotePreview(source);

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busyRef.current || !snapshot || !provenance || !saveConfirmed) return;
    busyRef.current = true;
    setBusy("save");
    setError("");
    setNotice("");
    try {
      const result = await saveSyntheticPassportContext(source, title, body, snapshot, true);
      setSnapshot(result.snapshot);
      setTitle("");
      setBody("");
      setSaveConfirmed(false);
      setNotice("Saved and read back from this BHG process session. The item is not recovered after the core exits.");
    } catch (cause) {
      setError(publicError(cause));
      setSaveConfirmed(false);
      if (cause instanceof SyntheticPassportRequestError && [409, 412, 428].includes(cause.status)) {
        try { setSnapshot(await loadSessionPassport()); setWorkspace("ready"); } catch { setSnapshot(null); setWorkspace("blocked"); }
      } else if (cause instanceof SyntheticPassportRequestError && cause.status === 0) {
        // A lost response can follow a committed session write. Read first so a
        // retry cannot blindly create a duplicate item.
        try { setSnapshot(await loadSessionPassport()); setWorkspace("ready"); } catch { setSnapshot(null); setWorkspace("blocked"); }
      }
    } finally {
      busyRef.current = false;
      setBusy("");
    }
  }

  async function forget() {
    if (busyRef.current || !snapshot || !existingItem || !forgetConfirmed) return;
    busyRef.current = true;
    setBusy("forget");
    setError("");
    setNotice("");
    try {
      const result = await forgetSyntheticPassportContext(existingItem, snapshot, true);
      setSnapshot(result.snapshot);
      setForgetConfirmed(false);
      setNotice("Removed from the active process session and verified absent by readback. This is not a secure-erasure claim.");
    } catch (cause) {
      setError(publicError(cause));
      if (cause instanceof SyntheticPassportRequestError && [409, 412, 428].includes(cause.status)) {
        try { setSnapshot(await loadSessionPassport()); setWorkspace("ready"); } catch { setSnapshot(null); setWorkspace("blocked"); }
      }
    } finally {
      busyRef.current = false;
      setBusy("");
    }
  }

  return (
    <section className="synthetic-passport-context" aria-labelledby="synthetic-passport-context-title">
      <header className="synthetic-passport-context__heading">
        <div>
          <span className="synthetic-passport-context__eyebrow">F14 · SYNTHETIC PASSPORT</span>
          <h2 id="synthetic-passport-context-title">Save reviewed context</h2>
          <p>One synthetic source, owner-written wording, exact provenance, and a separate readback.</p>
        </div>
        <button type="button" onClick={() => void refresh()} disabled={busy !== ""}>Refresh</button>
      </header>

      <div className="synthetic-passport-context__boundary">
        <strong>Process session only</strong>
        <span>Not recovered after restart · vault unqualified · this save does not call a model or provider.</span>
      </div>

      {workspace === "checking" && <p className="synthetic-passport-context__state" role="status">Checking owner authorization and session-only Passport state…</p>}
      {workspace === "blocked" && <div className="synthetic-passport-context__state is-blocked" role="alert"><strong>Passport is unavailable</strong><span>{error || "Verify the owner and refresh before continuing."}</span></div>}
      {workspace === "ready" && snapshot && (
        <>
          <section className="synthetic-passport-context__source" aria-label="Exact synthetic source passage">
            <div><span>{source.model_proposal ? "Synthetic Passport source ref" : "Source"}</span><code>{source.source_ref}</code></div>
            <div><span>{source.model_proposal ? "Proposal link" : "Message"}</span><code>{source.message_ref}</code></div>
            <div><span>Byte span</span><code>{source.start_byte}–{source.end_byte}</code></div>
            <blockquote>{quote}</blockquote>
            {source.model_proposal && <section className="synthetic-passport-context__model" aria-label="Accepted synthetic Dream proposal provenance">
              <strong>Accepted model proposal - still untrusted</strong>
              <p>Proposal output is shown for review only. Nothing is copied into the title or wording fields; enter the words you want to save.</p>
              <dl>
                <div><dt>Proposal</dt><dd><code>{source.model_proposal.proposal_id}</code> - {source.model_proposal.proposal_state}</dd></div>
                <div><dt>Dream source ID</dt><dd><code>{source.model_proposal.proposal_source_id}</code></dd></div>
                <div><dt>Source file</dt><dd>{source.model_proposal.proposal_source_filename} - {source.model_proposal.proposal_source_byte_length} bytes</dd></div>
                <div><dt>Source SHA-256</dt><dd><code>{source.model_proposal.proposal_source_sha256}</code></dd></div>
                <div><dt>Exact proposal quote</dt><dd><code>{source.model_proposal.proposal_start_byte}–{source.model_proposal.proposal_end_byte}</code> - {source.model_proposal.proposal_quote}</dd></div>
                <div><dt>Model</dt><dd>{source.model_proposal.model_name} - <code>{source.model_proposal.model_digest}</code></dd></div>
                <div><dt>Qualification</dt><dd>{source.model_proposal.model_qualification_status}</dd></div>
              </dl>
              <small>Passport stores the exact source digest and passage plus model name, digest, and unqualified status. The model's proposed value is not copied into the saved wording automatically.</small>
            </section>}
            {provenance && <dl>
              <div><dt>Source SHA-256</dt><dd><code>{provenance.source_sha256}</code></dd></div>
              <div><dt>Message SHA-256</dt><dd><code>{provenance.message_sha256}</code></dd></div>
              <div><dt>Quote SHA-256</dt><dd><code>{provenance.quote_sha256}</code></dd></div>
              <div><dt>Capture / review</dt><dd>{provenance.capture_mode} / {provenance.review_state}</dd></div>
              {provenance.model_name && <><div><dt>Saved model</dt><dd>{provenance.model_name} - <code>{provenance.model_digest}</code></dd></div><div><dt>Model qualification</dt><dd>{provenance.model_qualification_status}</dd></div></>}
            </dl>}
            <small>Local hashes bind this fixture and passage. They do not prove that a source is authentic or true.</small>
          </section>

          {linkedItems.length > 1 && <p className="synthetic-passport-context__state is-blocked" role="alert">More than one item points to this exact synthetic source. Refresh and review the items before changing them.</p>}
          {linkedItems.length === 1 && staleLinkedItems.length > 0 && <p className="synthetic-passport-context__state is-blocked" role="alert">A saved item uses this source reference with a different digest or passage. Review the current source and existing item before saving or forgetting anything.</p>}

          {existingItem && version ? (
            <section className="synthetic-passport-context__saved" aria-label="Saved source-linked Passport item">
              <div><span>Saved in this session · version {version.number}</span><h3>{version.title}</h3></div>
              <p>{version.body}</p>
              <dl><div><dt>Source reference</dt><dd><code>{version.provenance?.source_ref}</code></dd></div><div><dt>Review state</dt><dd>{version.provenance?.review_state}</dd></div></dl>
              <label className="synthetic-passport-context__confirm"><input type="checkbox" checked={forgetConfirmed} onChange={(event) => setForgetConfirmed(event.target.checked)} disabled={busy !== ""} /> <span>I reviewed this exact item and want it removed from the active session.</span></label>
              <button className="is-danger" type="button" onClick={() => void forget()} disabled={busy !== "" || !forgetConfirmed}>{busy === "forget" ? "Removing and checking readback…" : "Forget this exact item"}</button>
            </section>
          ) : linkedItems.length === 0 ? (
            <form className="synthetic-passport-context__form" onSubmit={(event) => void save(event)}>
              <label><span>Context title</span><input value={title} onChange={(event) => setTitle(event.target.value)} maxLength={120} required disabled={busy !== ""} /></label>
              <label><span>Your wording</span><textarea value={body} onChange={(event) => setBody(event.target.value)} maxLength={8000} required disabled={busy !== ""} /></label>
              <label className="synthetic-passport-context__confirm"><input type="checkbox" checked={saveConfirmed} onChange={(event) => setSaveConfirmed(event.target.checked)} disabled={busy !== ""} /> <span>{source.model_proposal ? "I reviewed this accepted but untrusted model proposal and its exact source. I wrote the wording above myself; save only my words and the model provenance to this session." : "I reviewed the exact synthetic passage and provenance above. Save only my wording to this session."}</span></label>
              <button type="submit" disabled={busy !== "" || !snapshot.etag || !provenance || !title.trim() || !body.trim() || !saveConfirmed}>{busy === "save" ? "Saving and checking readback…" : "Save to this session"}</button>
            </form>
          ) : null}
        </>
      )}

      {error && workspace === "ready" && <p className="synthetic-passport-context__state is-blocked" role="alert">{error}</p>}
      {notice && <p className="synthetic-passport-context__state is-success" role="status">{notice}</p>}
      <footer>Imported content stays untrusted. This synthetic workflow does not enable Gmail, durable Continuity, model disclosure, sharing, PayPal, or external writes.</footer>
    </section>
  );
}
