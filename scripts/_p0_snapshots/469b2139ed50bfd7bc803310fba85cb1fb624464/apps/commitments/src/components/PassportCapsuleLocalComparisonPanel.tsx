import type { PassportContextCapsulePreview, PassportContextItemsSnapshot } from "./PassportContextCapsuleReview";
import "./passport-capsule-local-comparison.css";

type CapsuleItem = PassportContextItemsSnapshot["items"][number];

export type CapsuleLocalComparisonRow = {
  itemID: string;
  outcome: "identical" | "conflict" | "candidate";
  importedVersions: number;
  currentVersions: number | null;
  sourceReferences: string[];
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
    rows: CapsuleLocalComparisonRow[];
  };

const capsuleFormat = "bhg.passport.context";
const capsulePurpose = "personal_context_portability";
const capsuleExcludedFields = ["credential_secrets", "device_credentials", "provider_tokens", "active_authority_grants"];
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
    item.versions.length > 0 && item.versions.length <= maximumVersions && item.versions.every(isVersion);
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
  if (data.format !== capsuleFormat || data.version !== 1 || data.purpose !== capsulePurpose ||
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
    data.excluded_fields.length === capsuleExcludedFields.length &&
    data.excluded_fields.every((field, index) => field === capsuleExcludedFields[index]);
}

function canonicalJSON(value: unknown): string {
  if (Array.isArray(value)) return `[${value.map(canonicalJSON).join(",")}]`;
  if (value && typeof value === "object") {
    const record = value as Record<string, unknown>;
    return `{${Object.keys(record).sort().map((key) => `${JSON.stringify(key)}:${canonicalJSON(record[key])}`).join(",")}}`;
  }
  return JSON.stringify(value) ?? "null";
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
  if (currentState === "loading") return { status: "waiting", message: "Loading the exact current Passport snapshot before comparison." };
  if (currentState !== "ready" || !isSnapshot(currentSnapshot, maximumCurrentItems)) {
    return { status: "unknown", message: "The current Passport snapshot is unavailable or invalid. No match or conflict result can be established." };
  }
  const imported = preview.packet.snapshot;
  const currentByID = new Map(currentSnapshot.items.map((item) => [item.id, item]));
  const rows = imported.items.map((item): CapsuleLocalComparisonRow => {
    const current = currentByID.get(item.id);
    return {
      itemID: item.id,
      outcome: !current ? "candidate" : canonicalJSON(item) === canonicalJSON(current) ? "identical" : "conflict",
      importedVersions: item.versions.length,
      currentVersions: current?.versions.length ?? null,
      sourceReferences: sourceReferences(item),
    };
  });
  return {
    status: "ready",
    importedStoreID: imported.store_id,
    importedRevision: imported.revision,
    currentStoreID: currentSnapshot.store_id,
    currentRevision: currentSnapshot.revision,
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
          <div><dt>Capsule source snapshot</dt><dd><code>{comparison.importedStoreID} · r{comparison.importedRevision}</code></dd></div>
          <div><dt>Current Passport snapshot</dt><dd><code>{comparison.currentStoreID} · r{comparison.currentRevision}</code></dd></div>
        </dl>
        {comparison.rows.length === 0
          ? <p className="passport-capsule-local-comparison__state">The reviewed capsule contains no records to compare.</p>
          : <ul className="passport-capsule-local-comparison__rows" aria-label="Capsule item comparison results">
            {comparison.rows.map((row) => <li key={row.itemID} data-outcome={row.outcome}>
              <strong><code>{row.itemID}</code></strong>
              <span>{row.outcome === "identical" ? "Same ID and exact record data" : row.outcome === "conflict" ? "Same ID, changed version or provenance" : "ID not found in the current snapshot"}</span>
              <small>{row.importedVersions} capsule version{row.importedVersions === 1 ? "" : "s"}; {row.currentVersions === null ? "no current match" : `${row.currentVersions} current version${row.currentVersions === 1 ? "" : "s"}`}</small>
              {row.sourceReferences.length > 0 && <small>Source references: {row.sourceReferences.join(", ")}</small>}
            </li>)}
          </ul>}
      </>}
      <p className="passport-capsule-local-comparison__boundary">The capsule remains an untrusted, review-only preview. ID or digest equality does not prove source authenticity or truth. No data was saved, adopted, deleted, or granted authority; secure erasure is not established.</p>
    </section>
  );
}
