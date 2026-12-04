import type { PassportContextCapsulePreview, PassportContextItemsSnapshot } from "./PassportContextCapsuleReview";
import "./passport-capsule-local-comparison.css";

type CapsuleItem = PassportContextItemsSnapshot["items"][number];

export type CapsuleLocalComparisonRow = {
  itemID: string;
  outcome: "identical" | "conflict" | "candidate";
  importedVersions: number;
  currentVersions: number | null;
  sourceReferences: string[];
  packetSourceSHA256: string | null;
  packetQuoteSHA256: string | null;
  currentSourceSHA256: string | null;
  currentQuoteSHA256: string | null;
};

export type CapsuleLocalComparison =
  | { status: "waiting"; message: string }
  | { status: "unknown"; message: string }
  | { status: "invalid"; message: string }
  | {
    status: "ready";
    importedStoreID: string;
    importedRevision: number;
    currentStoreID: string;
    currentRevision: number;
    packetContentSHA256: string;
    rows: CapsuleLocalComparisonRow[];
  };

const capsuleFormat = "bhg.passport.context";
const capsulePurpose = "personal_context_portability";
const legacyCapsuleExcludedFields = ["credential_secrets", "device_credentials", "provider_tokens", "active_authority_grants"];
const currentCapsuleExcludedFields = [...legacyCapsuleExcludedFields, "adult_compartment_binding"];
const maximumImportedItems = 50;
const maximumCurrentItems = 200;
const maximumVersions = 50;

function exactKeys(value: Record<string, unknown>, keys: string[]): boolean {
  return Object.keys(value).length === keys.length && keys.every((key) => Object.hasOwn(value, key));
}

function isVersion(value: unknown): value is CapsuleItem["versions"][number] {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const version = value as Record<string, unknown>;
  const allowed = ["number", "title", "body", "topic", "valid_from", "valid_until", "saved_at", "provenance"];
  return Object.keys(version).every((key) => allowed.includes(key)) &&
    Number.isSafeInteger(version.number) && Number(version.number) > 0 &&
    typeof version.title === "string" && version.title.length <= 120 &&
    typeof version.body === "string" && version.body.length <= 8000 &&
    typeof version.saved_at === "string" && Number.isFinite(Date.parse(version.saved_at)) &&
    (version.topic === undefined || (typeof version.topic === "string" && version.topic.length <= 80)) &&
    (version.valid_from === undefined || typeof version.valid_from === "string") &&
    (version.valid_until === undefined || typeof version.valid_until === "string") &&
    (version.provenance === undefined || isProvenance(version.provenance));
}

function isProvenance(value: unknown): boolean {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const provenance = value as Record<string, unknown>;
  const allowed = [
    "source_id", "source_kind", "source_ref", "message_ref", "source_sha256", "message_sha256",
    "start_byte", "end_byte", "quote_sha256", "capture_mode", "review_state", "model_name",
    "model_digest", "model_qualification_status",
  ];
  return Object.keys(provenance).every((key) => allowed.includes(key)) &&
    typeof provenance.source_id === "string" && provenance.source_id.length > 0 && provenance.source_id.length <= 200 &&
    typeof provenance.source_sha256 === "string" && /^[a-f0-9]{64}$/.test(provenance.source_sha256) &&
    Number.isSafeInteger(provenance.start_byte) && Number(provenance.start_byte) >= 0 &&
    Number.isSafeInteger(provenance.end_byte) && Number(provenance.end_byte) >= Number(provenance.start_byte) &&
    typeof provenance.quote_sha256 === "string" && /^[a-f0-9]{64}$/.test(provenance.quote_sha256) &&
    typeof provenance.capture_mode === "string" && provenance.capture_mode.length <= 80 &&
    optionalBoundedString(provenance, "source_kind", 80) && optionalBoundedString(provenance, "source_ref", 200) &&
    optionalBoundedString(provenance, "message_ref", 200) && optionalBoundedDigest(provenance, "message_sha256") &&
    optionalBoundedString(provenance, "review_state", 80) && optionalBoundedString(provenance, "model_name", 120) &&
    optionalBoundedDigest(provenance, "model_digest") && optionalBoundedString(provenance, "model_qualification_status", 80);
}

function optionalBoundedString(value: Record<string, unknown>, key: string, maximumLength: number): boolean {
  return value[key] === undefined || (typeof value[key] === "string" && value[key].length <= maximumLength);
}

function optionalBoundedDigest(value: Record<string, unknown>, key: string): boolean {
  return value[key] === undefined || (typeof value[key] === "string" && /^[a-f0-9]{64}$/.test(value[key] as string));
}

function isCapsuleItem(value: unknown): value is CapsuleItem {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const item = value as Record<string, unknown>;
  return exactKeys(item, ["id", "kind", "versions"]) &&
    typeof item.id === "string" && /^ctx-[a-f0-9]{32}$/.test(item.id) &&
    (item.kind === "note" || item.kind === "plan") && Array.isArray(item.versions) &&
    item.versions.length > 0 && item.versions.length <= maximumVersions &&
    item.versions.every((version, index) => isVersion(version) && version.number === index + 1);
}

function isSnapshot(value: unknown, maxItems: number): value is PassportContextItemsSnapshot {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const snapshot = value as Record<string, unknown>;
  return exactKeys(snapshot, ["store_id", "revision", "items"]) &&
    typeof snapshot.store_id === "string" && /^pp-[a-f0-9]{32}$/.test(snapshot.store_id) &&
    Number.isSafeInteger(snapshot.revision) && Number(snapshot.revision) >= 0 && Array.isArray(snapshot.items) &&
    snapshot.items.length <= maxItems && snapshot.items.every(isCapsuleItem) &&
    new Set(snapshot.items.map((item) => (item as CapsuleItem).id)).size === snapshot.items.length;
}

function isReviewPreview(value: unknown): value is PassportContextCapsulePreview {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const preview = value as Record<string, unknown>;
  if (!exactKeys(preview, ["packet", "review_only", "persisted", "authority_created", "provider_actionable", "notice"]) ||
    preview.review_only !== true || preview.persisted !== false || preview.authority_created !== false ||
    preview.provider_actionable !== false || typeof preview.notice !== "string" || preview.notice.length > 600) return false;
  const packet = preview.packet;
  if (!packet || typeof packet !== "object" || Array.isArray(packet)) return false;
  const data = packet as Record<string, unknown>;
  if (!exactKeys(data, ["format", "version", "purpose", "trust", "authority", "permission_metadata", "excluded_fields", "snapshot", "content_sha256"]) ||
    data.format !== capsuleFormat || (data.version !== 1 && data.version !== 2) || data.purpose !== capsulePurpose ||
    data.trust !== "untrusted_non_authoritative" || data.authority !== "none" ||
    typeof data.content_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(data.content_sha256) ||
    !isSnapshot(data.snapshot, maximumImportedItems)) return false;
  const permission = data.permission_metadata;
  if (!permission || typeof permission !== "object" || Array.isArray(permission)) return false;
  const claims = permission as Record<string, unknown>;
  return exactKeys(claims, [
    "capture_mode_and_review_state_preserved", "provider_account_permission_state_included", "credential_secrets_included",
    "device_credentials_included", "provider_tokens_included", "active_authority_grants_included",
    "fresh_owner_authorization_required_on_import",
  ]) && claims.capture_mode_and_review_state_preserved === true && claims.provider_account_permission_state_included === false &&
    claims.credential_secrets_included === false && claims.device_credentials_included === false &&
    claims.provider_tokens_included === false && claims.active_authority_grants_included === false &&
    claims.fresh_owner_authorization_required_on_import === true && Array.isArray(data.excluded_fields) &&
    data.excluded_fields.length === (data.version === 2 ? currentCapsuleExcludedFields.length : legacyCapsuleExcludedFields.length) &&
    data.excluded_fields.every((field, index) => field === (data.version === 2 ? currentCapsuleExcludedFields[index] : legacyCapsuleExcludedFields[index]));
}

function canonicalJSON(value: unknown): string {
  if (Array.isArray(value)) return `[${value.map(canonicalJSON).join(",")}]`;
  if (value && typeof value === "object") {
    const record = value as Record<string, unknown>;
    return `{${Object.keys(record).sort().map((key) => `${JSON.stringify(key)}:${canonicalJSON(record[key])}`).join(",")}}`;
  }
  return JSON.stringify(value) ?? "null";
}

// Match the capsule export's Go JSON field order and timestamp normalization.
// The comparison is synchronous because the reviewed packet and current snapshot
// are compared during render; the upstream review uses WebCrypto independently.
function canonicalGoTime(value: string): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.(\d{1,9}))?(Z|[+-]\d{2}:\d{2})$/u.exec(value);
  if (!match) throw new Error("Invalid capsule timestamp.");
  const [, year, month, day, hour, minute, second, fractionText, zone] = match;
  const yearNumber = Number(year);
  const leapYear = yearNumber % 4 === 0 && (yearNumber % 100 !== 0 || yearNumber % 400 === 0);
  const days = [31, leapYear ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];
  if (!Number.isFinite(Date.parse(value)) || Number(month) < 1 || Number(month) > 12 ||
    Number(day) < 1 || Number(day) > days[Number(month) - 1] || Number(hour) > 23 ||
    Number(minute) > 59 || Number(second) > 59 ||
    (zone !== "Z" && (Number(zone.slice(1, 3)) > 23 || Number(zone.slice(4, 6)) > 59))) {
    throw new Error("Invalid capsule timestamp.");
  }
  const fraction = (fractionText ?? "").replace(/0+$/u, "");
  return `${year}-${month}-${day}T${hour}:${minute}:${second}${fraction ? `.${fraction}` : ""}${zone}`;
}

function canonicalPacketContent(packet: PassportContextCapsulePreview["packet"]): string {
  const content = {
    format: packet.format,
    version: packet.version,
    purpose: packet.purpose,
    trust: packet.trust,
    authority: packet.authority,
    permission_metadata: {
      capture_mode_and_review_state_preserved: packet.permission_metadata.capture_mode_and_review_state_preserved,
      provider_account_permission_state_included: packet.permission_metadata.provider_account_permission_state_included,
      credential_secrets_included: packet.permission_metadata.credential_secrets_included,
      device_credentials_included: packet.permission_metadata.device_credentials_included,
      provider_tokens_included: packet.permission_metadata.provider_tokens_included,
      active_authority_grants_included: packet.permission_metadata.active_authority_grants_included,
      fresh_owner_authorization_required_on_import: packet.permission_metadata.fresh_owner_authorization_required_on_import,
    },
    excluded_fields: packet.excluded_fields,
    snapshot: {
      store_id: packet.snapshot.store_id,
      revision: packet.snapshot.revision,
      items: packet.snapshot.items.map((item) => ({
        id: item.id,
        kind: item.kind,
        versions: item.versions.map((version) => {
          const entry: Record<string, unknown> = {
            number: version.number, title: version.title, body: version.body,
          };
          if (version.topic) entry.topic = version.topic;
          if (version.valid_from) entry.valid_from = version.valid_from;
          if (version.valid_until) entry.valid_until = version.valid_until;
          entry.saved_at = canonicalGoTime(version.saved_at);
          if (version.provenance) {
            const provenance = version.provenance;
            const exact: Record<string, unknown> = { source_id: provenance.source_id };
            if (provenance.source_kind) exact.source_kind = provenance.source_kind;
            if (provenance.source_ref) exact.source_ref = provenance.source_ref;
            if (provenance.message_ref) exact.message_ref = provenance.message_ref;
            exact.source_sha256 = provenance.source_sha256;
            if (provenance.message_sha256) exact.message_sha256 = provenance.message_sha256;
            exact.start_byte = provenance.start_byte;
            exact.end_byte = provenance.end_byte;
            exact.quote_sha256 = provenance.quote_sha256;
            exact.capture_mode = provenance.capture_mode;
            if (provenance.review_state) exact.review_state = provenance.review_state;
            if (provenance.model_name) exact.model_name = provenance.model_name;
            if (provenance.model_digest) exact.model_digest = provenance.model_digest;
            if (provenance.model_qualification_status) exact.model_qualification_status = provenance.model_qualification_status;
            entry.provenance = exact;
          }
          return entry;
        }),
      })),
    },
  };
  return JSON.stringify(content).replace(/[<>&\u2028\u2029]/gu, (character) =>
    `\\u${character.charCodeAt(0).toString(16).padStart(4, "0")}`);
}

const sha256Initial = [0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19];
const sha256Rounds = [
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
  0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
  0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
  0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
  0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
  0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
  0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
];

function rightRotate(value: number, count: number): number {
  return (value >>> count) | (value << (32 - count));
}

function sha256UTF8(value: string): string {
  const input = new TextEncoder().encode(value);
  const bytes = new Uint8Array(Math.ceil((input.length + 9) / 64) * 64);
  bytes.set(input);
  bytes[input.length] = 0x80;
  const bitLength = BigInt(input.length) * 8n;
  for (let index = 0; index < 8; index++) bytes[bytes.length - 1 - index] = Number((bitLength >> BigInt(index * 8)) & 0xffn);
  const state = sha256Initial.slice();
  const words = new Uint32Array(64);
  for (let offset = 0; offset < bytes.length; offset += 64) {
    for (let index = 0; index < 16; index++) {
      const base = offset + index * 4;
      words[index] = ((bytes[base] << 24) | (bytes[base + 1] << 16) | (bytes[base + 2] << 8) | bytes[base + 3]) >>> 0;
    }
    for (let index = 16; index < 64; index++) {
      const first = rightRotate(words[index - 15], 7) ^ rightRotate(words[index - 15], 18) ^ (words[index - 15] >>> 3);
      const second = rightRotate(words[index - 2], 17) ^ rightRotate(words[index - 2], 19) ^ (words[index - 2] >>> 10);
      words[index] = (words[index - 16] + first + words[index - 7] + second) >>> 0;
    }
    let [a, b, c, d, e, f, g, h] = state;
    for (let index = 0; index < 64; index++) {
      const choice = (e & f) ^ (~e & g);
      const majority = (a & b) ^ (a & c) ^ (b & c);
      const upper = rightRotate(e, 6) ^ rightRotate(e, 11) ^ rightRotate(e, 25);
      const lower = rightRotate(a, 2) ^ rightRotate(a, 13) ^ rightRotate(a, 22);
      const first = (h + upper + choice + sha256Rounds[index] + words[index]) >>> 0;
      const second = (lower + majority) >>> 0;
      h = g; g = f; f = e; e = (d + first) >>> 0;
      d = c; c = b; b = a; a = (first + second) >>> 0;
    }
    state[0] = (state[0] + a) >>> 0; state[1] = (state[1] + b) >>> 0;
    state[2] = (state[2] + c) >>> 0; state[3] = (state[3] + d) >>> 0;
    state[4] = (state[4] + e) >>> 0; state[5] = (state[5] + f) >>> 0;
    state[6] = (state[6] + g) >>> 0; state[7] = (state[7] + h) >>> 0;
  }
  return state.map((word) => word.toString(16).padStart(8, "0")).join("");
}

function sourceReferences(item: CapsuleItem): string[] {
  const references = new Set<string>();
  for (const version of item.versions) {
    const provenance = version.provenance as Record<string, unknown> | undefined;
    if (provenance && typeof provenance.source_ref === "string" && provenance.source_ref.length > 0) {
      references.add(provenance.source_ref);
    } else if (provenance && typeof provenance.source_id === "string") {
      references.add(provenance.source_id);
    }
  }
  return [...references].sort();
}

export function comparePassportCapsuleWithCurrentSnapshot(
  preview: unknown,
  currentSnapshot: unknown,
  currentState: "loading" | "ready" | "unavailable",
): CapsuleLocalComparison {
  if (preview === null || preview === undefined) return { status: "waiting", message: "Inspect a context capsule before comparing it." };
  if (!isReviewPreview(preview)) {
    return { status: "invalid", message: "The capsule preview is malformed or claims writes or authority. Comparison was refused." };
  }
  try {
    if (sha256UTF8(canonicalPacketContent(preview.packet)) !== preview.packet.content_sha256) {
      return { status: "invalid", message: "The capsule content digest does not match the reviewed packet. Comparison was refused." };
    }
  } catch {
    return { status: "invalid", message: "The capsule content digest could not be verified. Comparison was refused." };
  }
  if (currentState === "loading") return { status: "waiting", message: "Loading the exact current Passport snapshot before comparison." };
  if (currentState !== "ready" || !isSnapshot(currentSnapshot, maximumCurrentItems)) {
    return { status: "unknown", message: "The current Passport snapshot is unavailable or invalid. No match or conflict result can be established." };
  }
  const imported = preview.packet.snapshot;
  const currentByID = new Map(currentSnapshot.items.map((item) => [item.id, item]));
  const rows = imported.items.map((item): CapsuleLocalComparisonRow => {
    const current = currentByID.get(item.id);
    const packetProvenance = item.versions[item.versions.length - 1]?.provenance;
    const currentProvenance = current?.versions[current.versions.length - 1]?.provenance;
    return {
      itemID: item.id,
      outcome: !current ? "candidate" : canonicalJSON(item) === canonicalJSON(current) ? "identical" : "conflict",
      importedVersions: item.versions.length,
      currentVersions: current?.versions.length ?? null,
      sourceReferences: sourceReferences(item),
      packetSourceSHA256: packetProvenance?.source_sha256 ?? null,
      packetQuoteSHA256: packetProvenance?.quote_sha256 ?? null,
      currentSourceSHA256: currentProvenance?.source_sha256 ?? null,
      currentQuoteSHA256: currentProvenance?.quote_sha256 ?? null,
    };
  });
  return {
    status: "ready",
    importedStoreID: imported.store_id,
    importedRevision: imported.revision,
    currentStoreID: currentSnapshot.store_id,
    currentRevision: currentSnapshot.revision,
    packetContentSHA256: preview.packet.content_sha256,
    rows,
  };
}

export default function PassportCapsuleLocalComparisonPanel({
  preview,
  currentSnapshot,
  currentState,
}: {
  preview: PassportContextCapsulePreview | null;
  currentSnapshot: PassportContextItemsSnapshot | null;
  currentState: "loading" | "ready" | "unavailable";
}) {
  const comparison = comparePassportCapsuleWithCurrentSnapshot(preview, currentSnapshot, currentState);
  return (
    <section className="passport-capsule-local-comparison" aria-labelledby="passport-capsule-local-comparison-title">
      <header>
        <p className="passport-capsule-local-comparison__eyebrow">F25 · READ-ONLY COMPARISON</p>
        <h3 id="passport-capsule-local-comparison-title">Compare with current Passport</h3>
      </header>
      <p>Compare the reviewed capsule against one current Passport snapshot by item ID and exact version/provenance data. This comparison does not import or merge records.</p>
      {comparison.status === "waiting" && <p className="passport-capsule-local-comparison__state" role="status">{comparison.message}</p>}
      {comparison.status === "unknown" && <p className="passport-capsule-local-comparison__state is-blocked" role="alert">{comparison.message}</p>}
      {comparison.status === "invalid" && <p className="passport-capsule-local-comparison__state is-blocked" role="alert">{comparison.message}</p>}
      {comparison.status === "ready" && <>
        <dl className="passport-capsule-local-comparison__revisions">
          <div><dt>Inspected packet content SHA-256</dt><dd><code>{comparison.packetContentSHA256}</code></dd></div>
          <div><dt>Capsule source snapshot</dt><dd><code>{comparison.importedStoreID} · r{comparison.importedRevision}</code></dd></div>
          <div><dt>Current Passport snapshot</dt><dd><code>{comparison.currentStoreID} · r{comparison.currentRevision}</code></dd></div>
        </dl>
        {comparison.rows.length === 0
          ? <p className="passport-capsule-local-comparison__state">The reviewed capsule contains no records to compare.</p>
          : <ul className="passport-capsule-local-comparison__rows" aria-label="Capsule item comparison results">
            {comparison.rows.map((row) => <li key={row.itemID} data-outcome={row.outcome}>
              <strong><code>{row.itemID}</code></strong>
              <span>{row.outcome === "identical" ? "Same ID and exact record data" : row.outcome === "conflict" ? "Same ID, changed version or provenance" : "ID not found in the current snapshot; this alone does not prove deletion"}</span>
              <small>{row.importedVersions} capsule version{row.importedVersions === 1 ? "" : "s"}; {row.currentVersions === null ? "no current match" : `${row.currentVersions} current version${row.currentVersions === 1 ? "" : "s"}`}</small>
              {row.sourceReferences.length > 0 && <small>Source references: {row.sourceReferences.join(", ")}</small>}
              <small>Packet latest-version source SHA-256 claim: <code>{row.packetSourceSHA256 ?? "not included"}</code></small>
              <small>Packet latest-version quote SHA-256 claim: <code>{row.packetQuoteSHA256 ?? "not included"}</code></small>
              <small>Current latest-version source SHA-256 readback: <code>{row.currentSourceSHA256 ?? (row.currentVersions === null ? "no current match" : "not included")}</code></small>
              <small>Current latest-version quote SHA-256 readback: <code>{row.currentQuoteSHA256 ?? (row.currentVersions === null ? "no current match" : "not included")}</code></small>
            </li>)}
          </ul>}
      </>}
      <p className="passport-capsule-local-comparison__boundary">The capsule remains an untrusted, review-only preview. ID or digest equality does not prove source authenticity or truth. This comparison and decision exist only in this page session. No data was saved, adopted, deleted, or granted authority. To forget one source and exclusively derived context, use the separate exact scoped-forget review and fresh readback; an unavailable readback establishes no deletion. A downloaded plaintext capsule is outside that scope. Secure erasure is not established.</p>
    </section>
  );
}
