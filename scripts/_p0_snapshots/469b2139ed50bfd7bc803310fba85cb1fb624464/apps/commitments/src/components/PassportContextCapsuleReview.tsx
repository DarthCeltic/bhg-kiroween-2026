import { lazy, Suspense, useEffect, useId, useState, type FormEvent } from "react";
import "./passport-context-capsule-review.css";

const PassportCapsuleLocalComparisonPanel = lazy(() => import("./PassportCapsuleLocalComparisonPanel"));

const MAX_PACKET_BYTES = 16 * 1024 * 1024;
const MAX_EXPORT_ITEMS = 50;

type CapsuleProvenance = {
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

type CapsuleVersion = {
  number: number;
  title: string;
  body: string;
  topic?: string;
  valid_from?: string;
  valid_until?: string;
  saved_at: string;
  provenance?: CapsuleProvenance;
};

type CapsuleItem = { id: string; kind: "note" | "plan"; versions: CapsuleVersion[] };
export type PassportContextItemsSnapshot = { store_id: string; revision: number; items: CapsuleItem[] };

type CapsulePacket = {
  format: string;
  version: number;
  purpose: string;
  trust: string;
  authority: string;
  permission_metadata: {
    capture_mode_and_review_state_preserved: boolean;
    provider_account_permission_state_included: boolean;
    credential_secrets_included: boolean;
    device_credentials_included: boolean;
    provider_tokens_included: boolean;
    active_authority_grants_included: boolean;
    fresh_owner_authorization_required_on_import: boolean;
  };
  excluded_fields: string[];
  snapshot: PassportContextItemsSnapshot;
  content_sha256: string;
};

export type PassportContextCapsulePreview = {
  packet: CapsulePacket;
  review_only: boolean;
  persisted: boolean;
  authority_created: boolean;
  provider_actionable: boolean;
  notice: string;
};

type PassportCapsuleExportReceipt = {
  blob: Blob;
  filename: string;
  storeID: string;
  revision: number;
  selectedItems: CapsuleItem[];
  quarantined: boolean;
  quarantineReason: string;
};

const SYNTHETIC_CAPSULE_FILENAME = "bhg-synthetic-passport-context-v2.json";
const SYNTHETIC_CAPSULE_TITLE = "Synthetic portable context sample";
const SYNTHETIC_CAPSULE_SOURCE_ID = "src-passport-capsule-synthetic-001";
const CAPSULE_LEGACY_EXCLUDED_FIELDS = ["credential_secrets", "device_credentials", "provider_tokens", "active_authority_grants"];
const CAPSULE_EXCLUDED_FIELDS = [...CAPSULE_LEGACY_EXCLUDED_FIELDS, "adult_compartment_binding"];

class PassportCapsuleRequestError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
    this.name = "PassportCapsuleRequestError";
  }
}

class PassportCapsuleStaleExportError extends Error {
  constructor() {
    super("The Passport snapshot changed or could not be verified after export (UNKNOWN). The capsule is quarantined; no round-trip preview, import, mutation, or authority change was requested.");
    this.name = "PassportCapsuleStaleExportError";
  }
}

function isCapsuleItem(value: unknown): value is CapsuleItem {
  if (!value || typeof value !== "object") return false;
  const item = value as Partial<CapsuleItem>;
  return typeof item.id === "string" && /^ctx-[a-f0-9]{32}$/.test(item.id) &&
    (item.kind === "note" || item.kind === "plan") && Array.isArray(item.versions) && item.versions.length > 0 && item.versions.length <= 50 &&
    item.versions.every((version) => Boolean(version) && Number.isSafeInteger(version.number) && version.number > 0 &&
      typeof version.title === "string" && typeof version.body === "string" && typeof version.saved_at === "string" &&
      Number.isFinite(Date.parse(version.saved_at)));
}

function isPassportContextItemsSnapshot(value: unknown): value is PassportContextItemsSnapshot {
  if (!value || typeof value !== "object") return false;
  const snapshot = value as Partial<PassportContextItemsSnapshot>;
  if (typeof snapshot.store_id !== "string" || !/^pp-[a-f0-9]{32}$/.test(snapshot.store_id) ||
    !Number.isSafeInteger(snapshot.revision) || (snapshot.revision ?? -1) < 0 ||
    !Array.isArray(snapshot.items) || snapshot.items.length > 200 || !snapshot.items.every(isCapsuleItem)) return false;
  return new Set(snapshot.items.map((item) => item.id)).size === snapshot.items.length;
}

function isSupportedCapsuleExclusionList(fields: unknown, version: number): fields is string[] {
  if (!Array.isArray(fields)) return false;
  const supported = version === 2 ? CAPSULE_EXCLUDED_FIELDS : version === 1 ? CAPSULE_LEGACY_EXCLUDED_FIELDS : null;
  return supported !== null && fields.length === supported.length && fields.every((field, index) => field === supported[index]);
}

function isPassportContextCapsule(value: unknown): value is CapsulePacket {
  if (!value || typeof value !== "object") return false;
  const packet = value as Partial<CapsulePacket>;
  const permissions = packet.permission_metadata;
  if (!permissions) return false;
  return packet.format === "bhg.passport.context" && (packet.version === 1 || packet.version === 2) &&
    packet.purpose === "personal_context_portability" && packet.trust === "untrusted_non_authoritative" &&
    packet.authority === "none" && typeof packet.content_sha256 === "string" && /^[a-f0-9]{64}$/.test(packet.content_sha256) &&
    isPassportContextItemsSnapshot(packet.snapshot) &&
    permissions.capture_mode_and_review_state_preserved === true &&
    permissions.provider_account_permission_state_included === false && permissions.credential_secrets_included === false &&
    permissions.device_credentials_included === false && permissions.provider_tokens_included === false &&
    permissions.active_authority_grants_included === false && permissions.fresh_owner_authorization_required_on_import === true &&
    isSupportedCapsuleExclusionList(packet.excluded_fields, packet.version);
}

async function readResponseError(response: Response, fallback: string): Promise<PassportCapsuleRequestError> {
  let message = fallback;
  try {
    const body = await response.json() as { error?: unknown };
    if (typeof body.error === "string") message = body.error;
  } catch {
    // Keep the bounded fallback when the local API did not return JSON.
  }
  return new PassportCapsuleRequestError(message, response.status);
}

function canonicalJSON(value: unknown): string {
  if (Array.isArray(value)) return `[${value.map(canonicalJSON).join(",")}]`;
  if (value && typeof value === "object") {
    const record = value as Record<string, unknown>;
    return `{${Object.keys(record).sort().map((key) => `${JSON.stringify(key)}:${canonicalJSON(record[key])}`).join(",")}}`;
  }
  return JSON.stringify(value) ?? "null";
}

export async function fetchPassportContextItems(fetcher: typeof fetch = fetch): Promise<PassportContextItemsSnapshot> {
  const response = await fetcher("/api/v1/passport/context/items", {
    method: "GET",
    credentials: "same-origin",
    cache: "no-store",
  });
  const text = await response.text();
  if (!response.ok) throw await readResponseError(new Response(text, { status: response.status }), `BHG could not load Passport items (HTTP ${response.status}).`);
  if (new TextEncoder().encode(text).byteLength > MAX_PACKET_BYTES) throw new Error("BHG returned an oversized Passport snapshot; nothing was exported.");
  let snapshot: unknown;
  try {
    snapshot = JSON.parse(text);
  } catch {
    throw new Error("BHG returned an invalid Passport snapshot; nothing was exported.");
  }
  if (!isPassportContextItemsSnapshot(snapshot)) throw new Error("BHG returned an incomplete or duplicate Passport snapshot; nothing was exported.");
  return snapshot;
}

export async function loadPassportCapsuleComparisonSnapshot(fetcher: typeof fetch = fetch): Promise<{
  state: "ready" | "unavailable";
  snapshot: PassportContextItemsSnapshot | null;
}> {
  try {
    return { state: "ready", snapshot: await fetchPassportContextItems(fetcher) };
  } catch {
    return { state: "unavailable", snapshot: null };
  }
}

export function updatePassportContextExportSelection(selectedItemIDs: string[], itemID: string, checked: boolean): { itemIDs: string[]; confirmed: false } {
  const withoutItem = selectedItemIDs.filter((selectedID) => selectedID !== itemID);
  const itemIDs = checked ? [...withoutItem, itemID] : withoutItem;
  if (itemIDs.length > MAX_EXPORT_ITEMS) throw new Error(`Select no more than ${MAX_EXPORT_ITEMS} context items at a time.`);
  return { itemIDs, confirmed: false };
}

export function resetPassportContextExportSelection(): { itemIDs: string[]; confirmed: false } {
  return { itemIDs: [], confirmed: false };
}

export async function fetchSelectedPassportContextCapsule(
  snapshot: PassportContextItemsSnapshot,
  selectedItemIDs: string[],
  fetcher: typeof fetch = fetch,
): Promise<{ blob: Blob; filename: string }> {
  if (!isPassportContextItemsSnapshot(snapshot) || selectedItemIDs.length === 0 || selectedItemIDs.length > MAX_EXPORT_ITEMS ||
    new Set(selectedItemIDs).size !== selectedItemIDs.length || selectedItemIDs.some((id) => !snapshot.items.some((item) => item.id === id))) {
    throw new Error("Select one to 50 distinct items from the exact loaded Passport snapshot.");
  }
  const query = new URLSearchParams({ format: "selected-capsule", store_id: snapshot.store_id, revision: String(snapshot.revision) });
  for (const itemID of selectedItemIDs) query.append("item_id", itemID);
  const response = await fetcher(`/api/v1/passport/context/items?${query.toString()}`, {
    method: "GET",
    credentials: "same-origin",
    cache: "no-store",
  });
  const text = await response.text();
  if (!response.ok) throw await readResponseError(new Response(text, { status: response.status }), `BHG could not export the selected items (HTTP ${response.status}).`);
  if (text.length === 0 || new TextEncoder().encode(text).byteLength > MAX_PACKET_BYTES) throw new Error("BHG returned an empty or oversized capsule; no download was created.");
  let packet: unknown;
  try {
    packet = JSON.parse(text);
  } catch {
    throw new Error("BHG returned an invalid capsule; no download was created.");
  }
  const expectedItems = selectedItemIDs.map((id) => snapshot.items.find((item) => item.id === id));
  if (!isPassportContextCapsule(packet) || packet.snapshot.store_id !== snapshot.store_id || packet.snapshot.revision !== snapshot.revision ||
    !packet.excluded_fields.includes("adult_compartment_binding") ||
    packet.snapshot.items.length !== selectedItemIDs.length || packet.snapshot.items.some((item, index) => JSON.stringify(item) !== JSON.stringify(expectedItems[index]))) {
    throw new Error("BHG returned a capsule that does not match the exact selected items and snapshot; no download was created.");
  }
  return { blob: new Blob([text], { type: "application/json;charset=utf-8" }), filename: `bhg-passport-context-v2-rev-${snapshot.revision}.json` };
}

function isSyntheticCapsule(value: unknown): value is CapsulePacket {
  if (!isPassportContextCapsule(value)) return false;
  const packet = value as CapsulePacket;
  const item = packet.snapshot?.items?.[0];
  const version = item?.versions?.[0];
  return packet.snapshot.items.length === 1 && item?.kind === "note" && version?.title === SYNTHETIC_CAPSULE_TITLE &&
    packet.excluded_fields.includes("adult_compartment_binding") &&
    version.body === "A sample context capsule demonstrates format and provenance only." &&
    version.provenance?.source_id === SYNTHETIC_CAPSULE_SOURCE_ID &&
    version.provenance.capture_mode === "owner_selected" && version.provenance.review_state === "owner_reviewed" &&
    packet.snapshot.store_id === "pp-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" && packet.snapshot.revision === 1;
}

export async function fetchSyntheticPassportContextCapsule(fetcher: typeof fetch = fetch): Promise<Blob> {
  const response = await fetcher("/api/v1/passport/context/items?format=synthetic-capsule", {
    method: "GET",
    credentials: "same-origin",
    cache: "no-store",
  });
  const text = await response.text();
  if (!response.ok) {
    let message = `BHG could not prepare the synthetic sample (HTTP ${response.status}).`;
    try {
      const body = JSON.parse(text) as { error?: unknown };
      if (typeof body.error === "string") message = body.error;
    } catch {
      // Keep the bounded status message when the local API returned non-JSON.
    }
    throw new Error(message);
  }
  if (text.length === 0 || new TextEncoder().encode(text).byteLength > MAX_PACKET_BYTES) {
    throw new Error("BHG returned an empty or oversized synthetic context sample.");
  }
  let packet: unknown;
  try {
    packet = JSON.parse(text);
  } catch {
    throw new Error("BHG returned an invalid synthetic context sample.");
  }
  if (!isSyntheticCapsule(packet)) {
    throw new Error("BHG returned data that does not match the fixed synthetic, non-authoritative sample.");
  }
  return new Blob([text], { type: "application/json;charset=utf-8" });
}

async function inspectPassportContextCapsule(
  blob: Blob,
  fetcher: typeof fetch,
  requireExactPacketMatch: boolean,
): Promise<PassportContextCapsulePreview> {
  if (blob.size === 0 || blob.size > MAX_PACKET_BYTES) throw new Error("Choose a non-empty packet no larger than 16 MiB.");
  const packetText = await blob.text();
  let submittedPacket: unknown;
  try {
    submittedPacket = JSON.parse(packetText);
  } catch {
    throw new Error("The selected capsule is not valid JSON; nothing was sent for inspection.");
  }
  if (!isPassportContextCapsule(submittedPacket)) throw new Error("The selected file is not a supported, versioned Passport context capsule.");

  const response = await fetcher("/api/v1/passport/context/import-preview", {
    method: "POST",
    credentials: "same-origin",
    cache: "no-store",
    headers: { "Content-Type": "application/json" },
    body: blob,
  });
  const responseText = await response.text();
  if (new TextEncoder().encode(responseText).byteLength > MAX_PACKET_BYTES) throw new Error("BHG returned an oversized packet review.");
  let body: unknown;
  try {
    body = JSON.parse(responseText);
  } catch {
    body = null;
  }
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `BHG could not inspect this packet (HTTP ${response.status}).`;
    throw new Error(message);
  }
  if (!body || typeof body !== "object" || !("packet" in body)) {
    throw new Error("BHG returned an incomplete packet review.");
  }
  const preview = body as PassportContextCapsulePreview;
  if (!preview.review_only || preview.persisted || preview.authority_created || preview.provider_actionable ||
      !isPassportContextCapsule(preview.packet) ||
      requireExactPacketMatch && canonicalJSON(preview.packet) !== canonicalJSON(submittedPacket)) {
    throw new Error("BHG returned packet data without the required untrusted, read-only review boundary.");
  }
  return preview;
}

export async function inspectPassportContextCapsuleBlob(
  blob: Blob,
  fetcher: typeof fetch = fetch,
): Promise<PassportContextCapsulePreview> {
  return inspectPassportContextCapsule(blob, fetcher, true);
}

export async function inspectCurrentPassportContextCapsuleExport(
  lastExport: PassportCapsuleExportReceipt,
  fetcher: typeof fetch = fetch,
): Promise<PassportContextCapsulePreview> {
  if (lastExport.quarantined) throw new PassportCapsuleStaleExportError();
  let currentSnapshot: PassportContextItemsSnapshot;
  try {
    currentSnapshot = await fetchPassportContextItems(fetcher);
  } catch {
    throw new PassportCapsuleStaleExportError();
  }
  if (currentSnapshot.store_id !== lastExport.storeID || currentSnapshot.revision !== lastExport.revision ||
    lastExport.selectedItems.length === 0 || lastExport.selectedItems.some((expected) => {
      const current = currentSnapshot.items.find((item) => item.id === expected.id);
      return !current || canonicalJSON(current) !== canonicalJSON(expected);
    })) {
    throw new PassportCapsuleStaleExportError();
  }
  return inspectPassportContextCapsuleBlob(lastExport.blob, fetcher);
}

async function inspectPacket(file: File): Promise<PassportContextCapsulePreview> {
  return inspectPassportContextCapsule(file, fetch, false);
}

export function PassportContextCapsulePreviewCard({
  preview,
  selectedItemID,
  onSelectItem,
}: {
  preview: PassportContextCapsulePreview;
  selectedItemID: string;
  onSelectItem: (itemID: string) => void;
}) {
  const { packet } = preview;
  const item = packet.snapshot.items.find((candidate) => candidate.id === selectedItemID);
  const permissionRows = [
    ["Provider account permissions", packet.permission_metadata.provider_account_permission_state_included],
    ["Credential secrets", packet.permission_metadata.credential_secrets_included],
    ["Device credentials", packet.permission_metadata.device_credentials_included],
    ["Provider tokens", packet.permission_metadata.provider_tokens_included],
    ["Active authority grants", packet.permission_metadata.active_authority_grants_included],
  ] as const;

  return (
    <section className="passport-capsule-preview" aria-labelledby="passport-capsule-preview-title">
      <header>
        <div><span className="wb-overline">VALIDATED FILE · STILL UNTRUSTED</span><h4 id="passport-capsule-preview-title">Packet inspection</h4></div>
        <span className="passport-capsule-preview__badge">No data adopted</span>
      </header>
      <p className="passport-capsule-preview__notice">{preview.notice}</p>
      <dl className="passport-capsule-preview__metadata">
        <div><dt>Format</dt><dd>{packet.format} v{packet.version}</dd></div>
        <div><dt>Purpose</dt><dd>{packet.purpose}</dd></div>
        <div><dt>Trust</dt><dd>{packet.trust}</dd></div>
        <div><dt>Authority</dt><dd>{packet.authority}</dd></div>
        <div><dt>Validated content SHA-256</dt><dd><code>{packet.content_sha256}</code></dd></div>
        <div><dt>Imported snapshot</dt><dd>{packet.snapshot.store_id} · revision {packet.snapshot.revision}</dd></div>
        <div><dt>Context items</dt><dd>{packet.snapshot.items.length}</dd></div>
      </dl>
      <p className="passport-capsule-preview__fineprint">The checksum detects edits to packet content. It is not a signature, source-authenticity proof, or rollback protection.</p>
      <section className="passport-capsule-preview__permissions" aria-label="Packet permissions and exclusions">
        <h5>Included permissions and exclusions</h5>
        <p>Capture mode and review labels: {packet.permission_metadata.capture_mode_and_review_state_preserved ? "preserved" : "not included"}. Fresh owner authorization before any later import: {packet.permission_metadata.fresh_owner_authorization_required_on_import ? "required" : "not required"}.</p>
        <ul>{permissionRows.map(([label, included]) => <li key={label}><span>{label}</span><strong>{included ? "included" : "excluded"}</strong></li>)}</ul>
        <p>Excluded fields: {packet.excluded_fields.join(", ") || "none listed"}</p>
      </section>
      <p className="passport-capsule-preview__compartment-warning" role="note">
        <strong>Adult compartment binding {packet.excluded_fields.includes("adult_compartment_binding") ? "is explicitly excluded" : "is not stated in this older capsule"}.</strong>
        This packet does not establish which adult's private compartment owns these items. Do not infer a recipient or use this file for cross-adult transfer.
      </p>
      {packet.snapshot.items.length === 0 ? <p className="passport-capsule-preview__empty">This packet contains no context items.</p> : <>
        <label className="passport-capsule-preview__item-label" htmlFor="passport-capsule-item">Inspect an imported item</label>
        <select id="passport-capsule-item" value={item?.id ?? ""} onChange={(event) => onSelectItem(event.target.value)}>
          {packet.snapshot.items.map((candidate) => {
            const current = candidate.versions[candidate.versions.length - 1];
            return <option key={candidate.id} value={candidate.id}>{candidate.kind} · {current?.title || candidate.id}</option>;
          })}
        </select>
        {item?.versions.map((version) => (
          <article className="passport-capsule-preview__version" key={`${item.id}-${version.number}`}>
            <header><strong>{version.title}</strong><span>Version {version.number} · {new Date(version.saved_at).toLocaleString()}</span></header>
            <p>{version.body}</p>
            {version.topic && <p className="passport-capsule-preview__topic">Topic: {version.topic}</p>}
            {version.provenance && <details>
              <summary>Unverified source and review claims</summary>
              <dl>
                <div><dt>Source</dt><dd>{version.provenance.source_ref || version.provenance.source_id}</dd></div>
                {version.provenance.message_ref && <div><dt>Message</dt><dd>{version.provenance.message_ref}</dd></div>}
                <div><dt>Source SHA-256</dt><dd><code>{version.provenance.source_sha256}</code></dd></div>
                {version.provenance.message_sha256 && <div><dt>Message SHA-256</dt><dd><code>{version.provenance.message_sha256}</code></dd></div>}
                <div><dt>Quoted passage bytes</dt><dd>{version.provenance.start_byte}-{version.provenance.end_byte}</dd></div>
                <div><dt>Quote SHA-256</dt><dd><code>{version.provenance.quote_sha256}</code></dd></div>
                <div><dt>Capture / review</dt><dd>{version.provenance.capture_mode} / {version.provenance.review_state || "not stated"}</dd></div>
                {version.provenance.model_name && <>
                  <div><dt>Model name</dt><dd>{version.provenance.model_name}</dd></div>
                  {version.provenance.model_digest && <div><dt>Model digest</dt><dd><code>{version.provenance.model_digest}</code></dd></div>}
                  <div><dt>Model qualification claim</dt><dd>{version.provenance.model_qualification_status || "not stated"}</dd></div>
                </>}
              </dl>
              <p>These provenance values came from the selected file. The packet does not include source bytes, so BHG cannot verify the cited passage here.</p>
            </details>}
          </article>
        ))}
      </>}
    </section>
  );
}

export function PassportContextCapsuleExportReview({
  snapshot,
  selectedItemIDs,
  confirmed,
  busy,
  onToggleItem,
  onConfirm,
  onReload,
  onReset,
  onExport,
  lastExport,
  onInspectLastExport,
  onClearLastExport,
}: {
  snapshot: PassportContextItemsSnapshot | null;
  selectedItemIDs: string[];
  confirmed: boolean;
  busy: boolean;
  onToggleItem: (itemID: string, checked: boolean) => void;
  onConfirm: (confirmed: boolean) => void;
  onReload: () => void;
  onReset: () => void;
  onExport: () => void;
  lastExport: { filename: string; byteLength: number; quarantined?: boolean; quarantineReason?: string } | null;
  onInspectLastExport: () => void;
  onClearLastExport: () => void;
}) {
  const confirmID = useId();
  const selectedSet = new Set(selectedItemIDs);
  const selectedItems = snapshot?.items.filter((item) => selectedSet.has(item.id)) ?? [];
  return (
    <section className="passport-capsule__export" aria-labelledby="passport-capsule-export-title">
      <header><div><span className="wb-overline">OWNER-SELECTED EXPORT</span><h4 id="passport-capsule-export-title">Export selected Passport items</h4></div></header>
      <p className="passport-capsule__plaintext-warning"><strong>Plaintext JSON:</strong> anyone who gets this file can read the selected context, version history, and provenance. This is an inspectable portable capsule, not an encrypted backup.</p>
      <p className="passport-capsule__compartment-warning" role="note"><strong>Compartment boundary:</strong> this capsule does not identify an adult's private compartment. Do not use it to transfer context between adults or assume recipient ownership.</p>
      <p>Loading items reads only the current owner-authorized Passport snapshot. A failed or unqualified read stops here; the synthetic sample is never substituted for your export.</p>
      <button className="wb-button secondary" type="button" disabled={busy} onClick={onReload}>
        {busy ? "Loading or preparing export…" : snapshot ? "Reload current Passport items" : "Load current protected items"}
      </button>
      {!snapshot ? <p className="passport-capsule__empty">No protected Passport snapshot is loaded. No real-data export is available until the owner session and protected store qualify.</p> : <>
        <dl className="passport-capsule__snapshot">
          <div><dt>Protected store</dt><dd><code>{snapshot.store_id}</code></dd></div>
          <div><dt>Exact snapshot revision</dt><dd>{snapshot.revision}</dd></div>
          <div><dt>Items in snapshot</dt><dd>{snapshot.items.length}</dd></div>
        </dl>
        {snapshot.items.length === 0 ? <p className="passport-capsule__empty">This snapshot has no context items to export.</p> : <fieldset disabled={busy}>
          <legend>Select up to {MAX_EXPORT_ITEMS} items</legend>
          <div className="passport-capsule__item-list">{snapshot.items.map((item) => {
            const current = item.versions[item.versions.length - 1];
            return <label key={item.id} htmlFor={`passport-capsule-export-${item.id}`}>
              <input
                id={`passport-capsule-export-${item.id}`}
                type="checkbox"
                checked={selectedSet.has(item.id)}
                disabled={!selectedSet.has(item.id) && selectedItemIDs.length >= MAX_EXPORT_ITEMS}
                onChange={(event) => onToggleItem(item.id, event.target.checked)}
              />
              <span>{current?.title || item.id}<small>{item.kind} · {item.versions.length} version{item.versions.length === 1 ? "" : "s"} · <code>{item.id}</code></small></span>
            </label>;
          })}</div>
        </fieldset>}
        <section className="passport-capsule__selected" aria-label="Items leaving BHG">
          <h5>Items that will leave BHG</h5>
          {selectedItems.length === 0 ? <p>No items selected.</p> : <ul>{selectedItems.map((item) => {
            const current = item.versions[item.versions.length - 1];
            return <li key={item.id}>
              <strong>{current?.title || item.id}</strong>
              <span>{item.versions.length} version{item.versions.length === 1 ? "" : "s"} and provenance</span>
              <code>{item.id}</code>
              <details className="passport-capsule__export-history" aria-label={`Exported history for ${item.id}`}>
                <summary>Inspect all {item.versions.length} exported version{item.versions.length === 1 ? "" : "s"}</summary>
                <ol>
                  {item.versions.map((version) => <li key={version.number}>
                    <strong>Version {version.number}: {version.title}</strong>
                    <pre>{version.body}</pre>
                    <dl>
                      <div><dt>Saved</dt><dd>{version.saved_at}</dd></div>
                      {version.topic && <div><dt>Topic</dt><dd>{version.topic}</dd></div>}
                      {version.valid_from && <div><dt>Valid from</dt><dd>{version.valid_from}</dd></div>}
                      {version.valid_until && <div><dt>Valid until</dt><dd>{version.valid_until}</dd></div>}
                      {version.provenance && <>
                        <div><dt>Source</dt><dd>{version.provenance.source_id} · {version.provenance.source_kind || "kind not stated"}</dd></div>
                        {version.provenance.source_ref && <div><dt>Source reference</dt><dd>{version.provenance.source_ref}</dd></div>}
                        {version.provenance.message_ref && <div><dt>Message reference</dt><dd>{version.provenance.message_ref}</dd></div>}
                        <div><dt>Source SHA-256</dt><dd><code>{version.provenance.source_sha256}</code></dd></div>
                        {version.provenance.message_sha256 && <div><dt>Message SHA-256</dt><dd><code>{version.provenance.message_sha256}</code></dd></div>}
                        <div><dt>Quote bytes</dt><dd>{version.provenance.start_byte}–{version.provenance.end_byte}</dd></div>
                        <div><dt>Quote SHA-256</dt><dd><code>{version.provenance.quote_sha256}</code></dd></div>
                        <div><dt>Capture and review</dt><dd>{version.provenance.capture_mode} · {version.provenance.review_state || "review state not stated"}</dd></div>
                        {version.provenance.model_name && <div><dt>Model</dt><dd>{version.provenance.model_name}</dd></div>}
                        {version.provenance.model_digest && <div><dt>Model digest</dt><dd><code>{version.provenance.model_digest}</code></dd></div>}
                        {version.provenance.model_qualification_status && <div><dt>Model qualification</dt><dd>{version.provenance.model_qualification_status}</dd></div>}
                      </>}
                    </dl>
                  </li>)}
                </ol>
              </details>
            </li>;
          })}</ul>}
        </section>
        <label className="passport-capsule__confirm" htmlFor={confirmID}>
          <input id={confirmID} type="checkbox" checked={confirmed} disabled={busy || selectedItems.length === 0} onChange={(event) => onConfirm(event.target.checked)} />
          I reviewed these exact items and confirm exporting them as readable plaintext JSON.
        </label>
        <div className="passport-capsule__export-actions">
          <button className="wb-button" type="button" disabled={busy || selectedItems.length === 0 || !confirmed} onClick={onExport}>
            {busy ? "Preparing capsule…" : "Export selected items"}
          </button>
          <button className="wb-button secondary" type="button" disabled={busy || (selectedItems.length === 0 && !confirmed)} onClick={onReset}>Clear selection</button>
        </div>
      </>}
      {lastExport && <section className="passport-capsule__roundtrip" aria-label="Last exported capsule round-trip">
        <h5>Read-only round-trip check</h5>
        {lastExport.quarantined ? <p className="wb-alert error" role="status">Quarantined / UNKNOWN. {lastExport.quarantineReason || "The current Passport snapshot no longer matches this export."} Clear the page copy or reload and export the current items.</p> :
          <p><code>{lastExport.filename}</code> · {lastExport.byteLength.toLocaleString()} bytes. A temporary plaintext copy is held in this page until you inspect or clear it. Before preview, BHG checks that the same Passport store, revision, and selected item versions still exist. The preview does not import or save any data.</p>}
        <div className="passport-capsule__export-actions">
          <button className="wb-button secondary" type="button" disabled={busy || lastExport.quarantined} onClick={onInspectLastExport}>Inspect last export</button>
          <button className="wb-button secondary" type="button" disabled={busy} onClick={onClearLastExport}>Clear page copy</button>
        </div>
      </section>}
    </section>
  );
}

export function PassportContextCapsuleExportFeedback({ error, notice }: { error: string; notice: string }) {
  return <>
    {error && <p className="wb-alert error" role="alert">{error}</p>}
    {notice && <p className="wb-alert success" role="status">{notice}</p>}
  </>;
}

export function PassportContextCapsuleReviewPanel() {
  const inputID = useId();
  const [file, setFile] = useState<File | null>(null);
  const [preview, setPreview] = useState<PassportContextCapsulePreview | null>(null);
  const [comparisonSnapshot, setComparisonSnapshot] = useState<PassportContextItemsSnapshot | null>(null);
  const [comparisonSnapshotState, setComparisonSnapshotState] = useState<"loading" | "ready" | "unavailable">("unavailable");
  const [selectedItemID, setSelectedItemID] = useState("");
  const [busy, setBusy] = useState(false);
  const [downloadBusy, setDownloadBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [exportSnapshot, setExportSnapshot] = useState<PassportContextItemsSnapshot | null>(null);
  const [selectedExportItemIDs, setSelectedExportItemIDs] = useState<string[]>([]);
  const [exportConfirmed, setExportConfirmed] = useState(false);
  const [exportBusy, setExportBusy] = useState(false);
  const [exportError, setExportError] = useState("");
  const [exportNotice, setExportNotice] = useState("");
  const [lastExport, setLastExport] = useState<PassportCapsuleExportReceipt | null>(null);

  useEffect(() => {
    let current = true;
    if (!preview) {
      setComparisonSnapshot(null);
      setComparisonSnapshotState("unavailable");
      return () => { current = false; };
    }
    setComparisonSnapshot(null);
    setComparisonSnapshotState("loading");
    void loadPassportCapsuleComparisonSnapshot().then((result) => {
      if (!current) return;
      setComparisonSnapshot(result.snapshot);
      setComparisonSnapshotState(result.state);
    });
    return () => { current = false; };
  }, [preview]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    setNotice("");
    setPreview(null);
    if (!file) {
      setError("Choose a BHG context packet to inspect.");
      return;
    }
    if (file.size === 0 || file.size > MAX_PACKET_BYTES) {
      setError("Choose a non-empty packet no larger than 16 MiB.");
      return;
    }
    setBusy(true);
    try {
      const result = await inspectPacket(file);
      setPreview(result);
      setSelectedItemID(result.packet.snapshot.items[0]?.id ?? "");
      setNotice("Packet structure and content checksum validated. Nothing was imported or saved.");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "BHG could not inspect this context packet.");
    } finally {
      setBusy(false);
    }
  }

  async function downloadSyntheticSample() {
    setError("");
    setNotice("");
    setDownloadBusy(true);
    try {
      const blob = await fetchSyntheticPassportContextCapsule();
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = SYNTHETIC_CAPSULE_FILENAME;
      document.body.append(link);
      link.click();
      link.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 0);
      setNotice("Downloaded the fixed synthetic sample. It contains no Passport records and grants no authority.");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "BHG could not download the synthetic sample.");
    } finally {
      setDownloadBusy(false);
    }
  }

  function resetExportSelection() {
    const reset = resetPassportContextExportSelection();
    setSelectedExportItemIDs(reset.itemIDs);
    setExportConfirmed(reset.confirmed);
    setExportError("");
    setExportNotice("");
  }

  async function loadProtectedItems() {
    setExportBusy(true);
    setExportSnapshot(null);
    setLastExport(null);
    resetExportSelection();
    try {
      const snapshot = await fetchPassportContextItems();
      setExportSnapshot(snapshot);
      setExportNotice(`Loaded ${snapshot.items.length} Passport items at revision ${snapshot.revision}. Select the exact items to export.`);
    } catch (cause) {
      setExportError(cause instanceof Error ? cause.message : "BHG could not load protected Passport items. No sample was substituted.");
    } finally {
      setExportBusy(false);
    }
  }

  function toggleExportItem(itemID: string, checked: boolean) {
    try {
      const updated = updatePassportContextExportSelection(selectedExportItemIDs, itemID, checked);
      setSelectedExportItemIDs(updated.itemIDs);
      setExportConfirmed(updated.confirmed);
      setExportError("");
      setExportNotice("");
    } catch (cause) {
      setExportConfirmed(false);
      setExportError(cause instanceof Error ? cause.message : "BHG could not update the exact export selection.");
    }
  }

  async function exportSelectedItems() {
    if (!exportSnapshot || selectedExportItemIDs.length === 0 || !exportConfirmed) {
      setExportError("Load the current snapshot, select exact items, and confirm the plaintext export before continuing.");
      return;
    }
    setExportBusy(true);
    setLastExport(null);
    setExportError("");
    setExportNotice("");
    setPreview(null);
    setSelectedItemID("");
    setError("");
    setNotice("");
    try {
      const exported = await fetchSelectedPassportContextCapsule(exportSnapshot, selectedExportItemIDs);
      const selectedItems = selectedExportItemIDs.map((itemID) => exportSnapshot.items.find((item) => item.id === itemID));
      if (selectedItems.some((item) => !item)) throw new Error("The selected Passport items changed in the loaded snapshot; no download was created.");
      const url = URL.createObjectURL(exported.blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = exported.filename;
      document.body.append(link);
      link.click();
      link.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 0);
      setLastExport({
        ...exported,
        storeID: exportSnapshot.store_id,
        revision: exportSnapshot.revision,
        selectedItems: selectedItems as CapsuleItem[],
        quarantined: false,
        quarantineReason: "",
      });
      setSelectedExportItemIDs([]);
      setExportConfirmed(false);
      setExportNotice(`Downloaded ${selectedExportItemIDs.length} selected item(s) as readable plaintext JSON. A temporary in-page copy is ready for an optional read-only round-trip check.`);
    } catch (cause) {
      setExportSnapshot(null);
      setSelectedExportItemIDs([]);
      setExportConfirmed(false);
      setExportError(cause instanceof Error ? `${cause.message} Reload the current snapshot before another export.` : "BHG could not export the selected items; no sample was substituted. Reload the current snapshot.");
    } finally {
      setExportBusy(false);
    }
  }

  async function inspectLastExport() {
    if (!lastExport) return;
    setExportBusy(true);
    setExportError("");
    setExportNotice("");
    setError("");
    setNotice("");
    setPreview(null);
    setSelectedItemID("");
    try {
      const result = await inspectCurrentPassportContextCapsuleExport(lastExport);
      setPreview(result);
      setSelectedItemID(result.packet.snapshot.items[0]?.id ?? "");
      setNotice("The exact exported capsule matched BHG's untrusted, read-only preview. Nothing was imported, saved, or granted authority.");
      setLastExport(null);
      setExportNotice("The temporary in-page copy was released after inspection. The downloaded plaintext file remains outside this review panel.");
    } catch (cause) {
      if (cause instanceof PassportCapsuleStaleExportError) {
        setLastExport({ ...lastExport, quarantined: true, quarantineReason: cause.message });
      }
      setExportError(cause instanceof Error ? `${cause.message} No data was imported.` : "BHG could not inspect the last export; no data was imported.");
    } finally {
      setExportBusy(false);
    }
  }

  function clearLastExport() {
    setLastExport(null);
    setExportNotice("Released the temporary in-page capsule reference. The downloaded file remains outside BHG; this is not a secure-erasure claim.");
  }

  return (
    <section className="passport-capsule" aria-labelledby="passport-capsule-title">
      <header><div><span className="wb-overline">F25 · PORTABLE CONTEXT</span><h3 id="passport-capsule-title">Inspect a context packet</h3></div></header>
      <p>Choose a BHG JSON packet to review its purpose, exclusions, provenance, and contents. BHG validates the packet in memory; inspection does not import or save it.</p>
      <div className="passport-capsule__sample">
        <button className="wb-button secondary" type="button" disabled={downloadBusy} onClick={() => void downloadSyntheticSample()}>
          {downloadBusy ? "Preparing sample…" : "Download synthetic sample"}
        </button>
        <p>This downloads one fixed example packet. It does not export your Passport data. Select the downloaded file below to exercise the review flow.</p>
      </div>
      <PassportContextCapsuleExportReview
        snapshot={exportSnapshot}
        selectedItemIDs={selectedExportItemIDs}
        confirmed={exportConfirmed}
        busy={exportBusy || busy}
        onToggleItem={toggleExportItem}
        onConfirm={setExportConfirmed}
        onReload={() => void loadProtectedItems()}
        onReset={resetExportSelection}
        onExport={() => void exportSelectedItems()}
        lastExport={lastExport ? {
          filename: lastExport.filename,
          byteLength: lastExport.blob.size,
          quarantined: lastExport.quarantined,
          quarantineReason: lastExport.quarantineReason,
        } : null}
        onInspectLastExport={() => void inspectLastExport()}
        onClearLastExport={clearLastExport}
      />
      <PassportContextCapsuleExportFeedback error={exportError} notice={exportNotice} />
      <form onSubmit={(event) => void submit(event)}>
        <label htmlFor={inputID}>Context packet file</label>
        <input id={inputID} type="file" accept=".json,application/json" disabled={busy || exportBusy} onChange={(event) => {
          setFile(event.currentTarget.files?.[0] ?? null);
          setPreview(null);
          setSelectedItemID("");
          setError("");
          setNotice("");
        }} />
        {file && <span className="passport-capsule__file">{file.name} · {file.size.toLocaleString()} bytes</span>}
        <button className="wb-button secondary" type="submit" disabled={busy || exportBusy || !file}>{busy ? "Validating packet…" : "Inspect packet"}</button>
      </form>
      <p className="passport-capsule__boundary">The selected file is sent only to the local BHG core for validation and display. It is not written to Passport, included in an operation, or sent to a model or provider. Imported content and provenance remain untrusted.</p>
      {error && <p className="wb-alert error" role="alert">{error}</p>}
      {notice && <p className="wb-alert success" role="status">{notice}</p>}
      {preview && <>
        <PassportContextCapsulePreviewCard preview={preview} selectedItemID={selectedItemID} onSelectItem={setSelectedItemID} />
        <Suspense fallback={<p className="passport-capsule__notice" role="status">Loading the read-only current Passport comparison…</p>}>
          <PassportCapsuleLocalComparisonPanel preview={preview} currentSnapshot={comparisonSnapshot} currentState={comparisonSnapshotState} />
        </Suspense>
      </>}
    </section>
  );
}
