import { useState } from "react";
import type { FormEvent } from "react";
import { selectedTextToUTF8Range, sha256UTF8, type UTF8Selection } from "../personal-context-capture";
import "./gmail-source-review-panel.css";

export type GmailPassportSource = {
  source_ref: string;
  sha256: string;
};

export type GmailPassportMessage = {
  message_ref: string;
  from: string;
  subject: string;
  date: string;
  body_text: string;
};

type PassportStorageStatus = {
  real_data_import_allowed: boolean;
  locked: boolean;
  reason?: string;
};

type PassportStatus = {
  configured: boolean;
  context_available: boolean;
  storage: PassportStorageStatus;
};

type PassportProvenance = {
  source_id: string;
  source_kind?: string;
  source_ref?: string;
  message_ref?: string;
  source_sha256: string;
  message_sha256?: string;
  start_byte: number;
  end_byte: number;
  quote_sha256: string;
  capture_mode: string;
  review_state?: string;
  model_name?: string;
  model_digest?: string;
  model_qualification_status?: string;
};

type PassportItem = {
  id: string;
  kind: string;
  versions: Array<{
    number: number;
    title: string;
    body: string;
    saved_at: string;
    provenance?: PassportProvenance;
  }>;
};

type PassportSnapshot = {
  store_id: string;
  revision: number;
  items: PassportItem[];
};

type PassportMutation = {
  item: PassportItem;
  store_id: string;
  revision: number;
  readback_verified: boolean;
};

export type GmailPassportSaveReceipt = {
  item_id: string;
  store_id: string;
  revision: number;
  source_ref: string;
  source_sha256: string;
  message_ref: string;
  message_sha256: string;
  start_byte: number;
  end_byte: number;
  quote_sha256: string;
};

type JSONFetch = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

class PassportSaveError extends Error {
  constructor(message: string, readonly status = 0) {
    super(message);
    this.name = "PassportSaveError";
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isSHA256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/iu.test(value);
}

async function requestJSON<T>(fetcher: JSONFetch, path: string, init: RequestInit = {}): Promise<{ value: T; response: Response }> {
  const headers = new Headers(init.headers);
  if (typeof init.body === "string" && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  const response = await fetcher(path, {
    credentials: "same-origin",
    cache: "no-store",
    ...init,
    headers,
  });
  const body = await response.json().catch(() => null) as unknown;
  if (!response.ok) {
    const message = isRecord(body) && typeof body.error === "string"
      ? body.error
      : `Passport request failed with HTTP ${response.status}.`;
    throw new PassportSaveError(message, response.status);
  }
  if (!isRecord(body)) throw new PassportSaveError("BHG returned an incomplete Passport response.", response.status);
  return { value: body as T, response };
}

async function loadPassportSnapshot(fetcher: JSONFetch): Promise<{ snapshot: PassportSnapshot; etag: string }> {
  const { value, response } = await requestJSON<PassportSnapshot>(fetcher, "/api/v1/passport/context/items");
  const etag = response.headers.get("ETag") ?? "";
  if (!value.store_id || !Number.isSafeInteger(value.revision) || value.revision < 0 ||
      !Array.isArray(value.items) || !etag) {
    throw new PassportSaveError("BHG did not return a complete protected Passport snapshot and revision.", 503);
  }
  return { snapshot: value, etag };
}

function currentVersion(item: PassportItem | undefined): PassportItem["versions"][number] | undefined {
  return item && Array.isArray(item.versions) ? item.versions[item.versions.length - 1] : undefined;
}

function matchesExactReadback(item: PassportItem | undefined, expected: {
  title: string;
  body: string;
  source: GmailPassportSource;
  message: GmailPassportMessage;
  selection: UTF8Selection;
  sourceSHA256: string;
  messageSHA256: string;
  quoteSHA256: string;
}): boolean {
  const version = currentVersion(item);
  const provenance = version?.provenance;
  return item?.kind === "note" && Array.isArray(item.versions) && item.versions.length === 1 && version?.number === 1 &&
    version.title === expected.title && version.body === expected.body &&
    provenance?.source_kind === "gmail" && provenance.source_id === expected.source.source_ref &&
    provenance.source_ref === expected.source.source_ref && provenance.source_sha256 === expected.sourceSHA256 &&
    provenance.message_ref === expected.message.message_ref && provenance.message_sha256 === expected.messageSHA256 &&
    provenance.start_byte === expected.selection.startByte && provenance.end_byte === expected.selection.endByte &&
    provenance.quote_sha256 === expected.quoteSHA256 && provenance.capture_mode === "owner_selected" &&
    provenance.review_state === "owner_reviewed" && provenance.model_name === undefined &&
    provenance.model_digest === undefined && provenance.model_qualification_status === undefined;
}

export async function saveGmailPassageToPassport(input: {
  source: GmailPassportSource;
  message: GmailPassportMessage;
  selection: UTF8Selection;
  title: string;
  body: string;
  fetcher?: JSONFetch;
}): Promise<GmailPassportSaveReceipt> {
  const fetcher = input.fetcher ?? fetch;
  const title = input.title.trim();
  const body = input.body.trim();
  const { source, message, selection } = input;
  if (!source.source_ref || !isSHA256(source.sha256) || !message.message_ref || typeof message.body_text !== "string" ||
      !title || title.length > 120 || !body || body.length > 8000 ||
      !Number.isSafeInteger(selection.startByte) || !Number.isSafeInteger(selection.endByte) ||
      selection.startByte < 0 || selection.endByte <= selection.startByte || !selection.quote) {
    throw new Error("Choose one exact Gmail passage and enter owner-authored Passport wording first.");
  }

  const messageBytes = new TextEncoder().encode(message.body_text);
  const roundTrippedMessage = new TextDecoder("utf-8", { fatal: true }).decode(messageBytes);
  if (roundTrippedMessage !== message.body_text || selection.endByte > messageBytes.byteLength ||
      new TextDecoder("utf-8", { fatal: true }).decode(messageBytes.slice(selection.startByte, selection.endByte)) !== selection.quote) {
    throw new Error("The selected passage does not match complete UTF-8 bytes in this exact Gmail message.");
  }
  const sourceSHA256 = source.sha256.toLowerCase();
  const messageSHA256 = await sha256UTF8(message.body_text);
  const quoteSHA256 = await sha256UTF8(selection.quote);

  const { value: owner } = await requestJSON<{ verified: boolean }>(fetcher, "/api/v1/owner-session/status");
  if (owner.verified !== true) throw new PassportSaveError("Verify the BHG owner session before saving Gmail context to Passport.", 401);

  const { value: status } = await requestJSON<PassportStatus>(fetcher, "/api/v1/passport/data/status");
  if (!status.configured || !status.context_available || status.storage?.locked !== false ||
      status.storage?.real_data_import_allowed !== true) {
    const reason = status.storage?.reason || "The service-owned protected Passport store is unavailable or not qualified.";
    throw new PassportSaveError(`${reason} BHG did not save personal context.`, 503);
  }

  const before = await loadPassportSnapshot(fetcher);
  const savePath = `/api/v1/passport/context/gmail/${encodeURIComponent(source.source_ref)}/${encodeURIComponent(message.message_ref)}`;
  const { value: mutation } = await requestJSON<PassportMutation>(fetcher, savePath, {
    method: "POST",
    headers: { "If-Match": before.etag },
    body: JSON.stringify({
      title,
      body,
      start_byte: selection.startByte,
      end_byte: selection.endByte,
      quote: selection.quote,
      confirm_exact_passage: true,
    }),
  });
  if (!mutation.readback_verified || !mutation.item?.id || mutation.store_id !== before.snapshot.store_id ||
      mutation.revision !== before.snapshot.revision + 1) {
    throw new PassportSaveError("Passport did not verify the exact save response. Refresh before retrying.", 503);
  }

  const after = await loadPassportSnapshot(fetcher);
  const saved = after.snapshot.items.find((item) => item.id === mutation.item.id);
  const expected = { title, body, source, message, selection, sourceSHA256, messageSHA256, quoteSHA256 };
  if (after.snapshot.store_id !== before.snapshot.store_id || after.snapshot.revision !== mutation.revision ||
      !matchesExactReadback(saved, expected)) {
    throw new PassportSaveError("Fresh Passport readback did not match the exact Gmail passage and wording. Review the saved list before retrying.", 503);
  }
  return {
    item_id: saved!.id,
    store_id: after.snapshot.store_id,
    revision: after.snapshot.revision,
    source_ref: source.source_ref,
    source_sha256: sourceSHA256,
    message_ref: message.message_ref,
    message_sha256: messageSHA256,
    start_byte: selection.startByte,
    end_byte: selection.endByte,
    quote_sha256: quoteSHA256,
  };
}

function errorMessage(cause: unknown): string {
  if (cause instanceof PassportSaveError && cause.status === 401) return cause.message;
  if (cause instanceof PassportSaveError && cause.status === 403) return "This private Passport belongs to a different BHG owner.";
  if (cause instanceof PassportSaveError && cause.status === 503) return cause.message;
  return cause instanceof Error ? cause.message : "BHG could not complete the protected Passport save.";
}

export function GmailPassportPassageReview({
  source,
  message,
  ownerVerified,
  fetcher,
}: {
  source: GmailPassportSource;
  message: GmailPassportMessage;
  ownerVerified: boolean;
  fetcher?: JSONFetch;
}) {
  const [selection, setSelection] = useState<UTF8Selection | null>(null);
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [receipt, setReceipt] = useState<GmailPassportSaveReceipt | null>(null);

  function updateSelection(textarea: HTMLTextAreaElement) {
    const next = selectedTextToUTF8Range(message.body_text, textarea.selectionStart, textarea.selectionEnd);
    setSelection(next);
    setReceipt(null);
    setError(next ? "" : "Select one nonempty complete passage from this message.");
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!ownerVerified || !selection || busy) return;
    setBusy(true);
    setError("");
    setReceipt(null);
    try {
      const saved = await saveGmailPassageToPassport({ source, message, selection, title, body, fetcher });
      setReceipt(saved);
      setSelection(null);
      setTitle("");
      setBody("");
    } catch (cause) {
      setError(errorMessage(cause));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="gmail-source-review__passport" aria-label={`Save a selected passage from ${message.subject || "Gmail message"} to Passport`}>
      <h5>Save reviewed passage to Passport</h5>
      <p>Message {message.message_ref || "reference unavailable"} · select an exact passage below, then enter your own wording. Owner access and the qualified protected store are checked again before saving; there is no memory fallback.</p>
      <textarea
        aria-label={`Select an exact passage from ${message.subject || "Gmail message"}`}
        value={message.body_text}
        readOnly
        onSelect={(event) => updateSelection(event.currentTarget)}
        onKeyUp={(event) => updateSelection(event.currentTarget)}
        onMouseUp={(event) => updateSelection(event.currentTarget)}
      />
      {!ownerVerified && <p className="gmail-source-review__gate" role="status">Verify the BHG owner session before Passport save is available.</p>}
      {!selection && <p className="gmail-source-review__selection-hint">Select one complete passage from the message. Its exact quote and UTF-8 byte range are shown before save; provenance digests are verified in the save readback.</p>}
      {selection && <form onSubmit={(event) => void submit(event)}>
        <blockquote><span>SELECTED MESSAGE BYTES {selection.startByte}–{selection.endByte}</span>{selection.quote}</blockquote>
        <label>Context title<input maxLength={120} value={title} onChange={(event) => setTitle(event.currentTarget.value)} disabled={busy} required /></label>
        <label>Your reviewed context<textarea maxLength={8000} value={body} onChange={(event) => setBody(event.currentTarget.value)} disabled={busy} required /></label>
        <p>This creates an owner-reviewed note linked to the exact Gmail source, message, and selected bytes. The service verifies the source again and reads the item back before the UI reports success.</p>
        <button type="submit" disabled={!ownerVerified || busy || !title.trim() || !body.trim() || !message.message_ref}>
          {busy ? "Saving and verifying readback…" : "Save to protected Passport"}
        </button>
      </form>}
      {error && <p className="gmail-source-review__error" role="alert">{error}</p>}
      {receipt && <div className="gmail-source-review__passport-receipt" role="status" aria-live="polite">
        <strong>Passport save and fresh readback verified.</strong>
        <dl>
          <div><dt>Item</dt><dd><code>{receipt.item_id}</code></dd></div>
          <div><dt>Store revision</dt><dd><code>{receipt.store_id}</code> · {receipt.revision}</dd></div>
          <div><dt>Source</dt><dd><code>{receipt.source_ref}</code> · SHA-256 <code>{receipt.source_sha256}</code></dd></div>
          <div><dt>Message</dt><dd><code>{receipt.message_ref}</code> · SHA-256 <code>{receipt.message_sha256}</code></dd></div>
          <div><dt>Selected bytes</dt><dd>{receipt.start_byte}–{receipt.end_byte} · quote SHA-256 <code>{receipt.quote_sha256}</code></dd></div>
        </dl>
        <p>The source remains untrusted evidence. Saving context does not change the Gmail message, qualify storage outside its reported contract, or authorize another action.</p>
      </div>}
    </section>
  );
}
