export const CATALYST_INVENTORY_SCHEMA_VERSION = "bhg-catalyst-inventory-record/v1" as const;
export const CATALYST_INVENTORY_API_VERSION = "2.3.7.6" as const;
export const CATALYST_INVENTORY_OPERATION = "GET /dna/intent/api/v1/network-device?limit=1" as const;
export const CATALYST_INVENTORY_SOURCE_SCOPE = `${CATALYST_INVENTORY_OPERATION}; fields=family,softwareVersion; read-only` as const;
export const CATALYST_INVENTORY_CITATION_URL = "https://developer.cisco.com/docs/catalyst-center/2-3-7-6/get-device-list/" as const;
export const CATALYST_RECORD_MAX_BYTES = 4096;
export type CatalystInventoryOrigin = "synthetic" | "live";

export type CatalystInventoryRecord = {
  family: string;
  softwareVersion: string;
  observedAt: string;
  sourceScope: typeof CATALYST_INVENTORY_SOURCE_SCOPE;
};

export type CatalystInventoryObservation = CatalystInventoryRecord & {
  revision: "A" | "B";
  origin: CatalystInventoryOrigin;
  apiVersion: typeof CATALYST_INVENTORY_API_VERSION;
  operation: typeof CATALYST_INVENTORY_OPERATION;
  citationURL: typeof CATALYST_INVENTORY_CITATION_URL;
  schemaVersion: typeof CATALYST_INVENTORY_SCHEMA_VERSION;
  source: CatalystImportedSource;
  sourceText: string;
};

export type CatalystInventoryReadReceipt = {
  contract_version: "bhg.catalyst-center.inventory-read.v1";
  provider: "cisco-catalyst-center-always-on";
  documented_api_version: typeof CATALYST_INVENTORY_API_VERSION;
  provider_response_version: string;
  provider_operation: typeof CATALYST_INVENTORY_OPERATION;
  citation_url: typeof CATALYST_INVENTORY_CITATION_URL;
  observed_at: string;
  projection_fields: ["family", "softwareVersion"];
  result_sha256: string;
  inventory_read_requests: 1;
  projected_observations: 0 | 1;
  read_only: true;
  provider_writes_attempted: false;
  credentials_retained: false;
  raw_response_retained: false;
};

export type CatalystCenterInventoryReadResult = {
  observations: CatalystInventoryRecord[];
  receipt: CatalystInventoryReadReceipt;
};

export type ImportedCatalystLiveRead = {
  observation: CatalystInventoryObservation | null;
  receipt: CatalystInventoryReadReceipt;
};

export type CatalystImportedSource = {
  id: string;
  filename: string;
  content_type?: string;
  byte_length: number;
  sha256: string;
  created_at?: string;
  extraction_state?: string;
};

export type CatalystObservationComparison = {
  contentStatus: "changed" | "unchanged";
  changedFields: Array<"family" | "softwareVersion" | "observedAt" | "sourceScope">;
};

export type ImportedCatalystPair = {
  observations: [CatalystInventoryObservation, CatalystInventoryObservation];
  comparison: CatalystObservationComparison;
  origin: CatalystInventoryOrigin;
  liveReceipt?: CatalystInventoryReadReceipt;
};

const familyPattern = /^[A-Za-z][A-Za-z0-9 ()&/._+-]{0,79}$/;
const softwarePattern = /^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$/;
const timestampPattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{3})?Z$/;
const sourceFieldKeys = ["family", "softwareVersion", "observedAt", "sourceScope"] as const;

// Scan object members before JSON.parse so a repeated key cannot be hidden by
// JSON.parse's last-value-wins behavior. JSON.parse remains the syntax check.
function rejectDuplicateObjectKeys(text: string): void {
  function whitespace(index: number): number {
    while (index < text.length && /\s/.test(text[index])) index += 1;
    return index;
  }

  function stringEnd(start: number): number {
    let index = start + 1;
    while (index < text.length) {
      if (text[index] === "\\") index += 2;
      else if (text[index++] === '"') return index;
    }
    return text.length;
  }

  function valueEnd(start: number): number {
    let index = whitespace(start);
    if (text[index] === '"') return stringEnd(index);
    if (text[index] === "{") {
      index = whitespace(index + 1);
      if (text[index] === "}") return index + 1;
      const keys = new Set<string>();
      while (index < text.length) {
        index = whitespace(index);
        if (text[index] !== '"') return index;
        const end = stringEnd(index);
        let key: string;
        try { key = JSON.parse(text.slice(index, end)) as string; } catch { return end; }
        if (keys.has(key)) throw new Error("A selected record repeats a field name.");
        keys.add(key);
        index = whitespace(end);
        if (text[index] !== ":") return index;
        index = whitespace(valueEnd(index + 1));
        if (text[index] === "}") return index + 1;
        if (text[index] !== ",") return index;
        index += 1;
      }
      return index;
    }
    if (text[index] === "[") {
      index = whitespace(index + 1);
      if (text[index] === "]") return index + 1;
      while (index < text.length) {
        index = whitespace(valueEnd(index));
        if (text[index] === "]") return index + 1;
        if (text[index] !== ",") return index;
        index += 1;
      }
      return index;
    }
    while (index < text.length && !/[\s,}\]]/.test(text[index])) index += 1;
    return index;
  }

  valueEnd(0);
}

export function parseCatalystInventoryRecord(value: unknown): CatalystInventoryRecord {
  if (!value || typeof value !== "object" || Array.isArray(value)) {
    throw new Error("Each selected file must contain one JSON object with the four documented fields.");
  }
  const record = value as Record<string, unknown>;
  const actualKeys = Object.keys(record).sort();
  const expectedKeys = [...sourceFieldKeys].sort();
  if (actualKeys.length !== expectedKeys.length || actualKeys.some((key, index) => key !== expectedKeys[index])) {
    throw new Error("A selected record must contain only family, softwareVersion, observedAt, and sourceScope.");
  }
  const timeIsCanonical = typeof record.observedAt === "string" && timestampPattern.test(record.observedAt) &&
    Number.isFinite(Date.parse(record.observedAt)) &&
    (record.observedAt.endsWith(".000Z") ? new Date(record.observedAt).toISOString() === record.observedAt :
      !record.observedAt.includes(".") ? new Date(record.observedAt).toISOString().replace(".000Z", "Z") === record.observedAt :
        new Date(record.observedAt).toISOString() === record.observedAt);
  if (typeof record.family !== "string" || !familyPattern.test(record.family) ||
      typeof record.softwareVersion !== "string" || !softwarePattern.test(record.softwareVersion) ||
      !timeIsCanonical ||
      typeof record.sourceScope !== "string" || record.sourceScope !== CATALYST_INVENTORY_SOURCE_SCOPE) {
    throw new Error("A selected record contains an invalid family, version, UTC time, or source scope.");
  }
  return {
    family: record.family as string,
    softwareVersion: record.softwareVersion as string,
    observedAt: record.observedAt as string,
    sourceScope: CATALYST_INVENTORY_SOURCE_SCOPE,
  };
}

function hasExactKeys(value: unknown, expected: readonly string[]): value is Record<string, unknown> {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const actual = Object.keys(value).sort();
  const sortedExpected = [...expected].sort();
  return actual.length === sortedExpected.length && actual.every((key, index) => key === sortedExpected[index]);
}

export function validateCatalystCenterInventoryReadResult(value: unknown): CatalystCenterInventoryReadResult {
  if (!hasExactKeys(value, ["observations", "receipt"]) || !Array.isArray(value.observations) || value.observations.length > 1) {
    throw new Error("BHG returned an unexpected redacted Catalyst Center read result.");
  }
  const receiptValue = value.receipt;
  const receiptKeys = [
    "contract_version", "provider", "documented_api_version", "provider_response_version", "provider_operation", "citation_url", "observed_at",
    "projection_fields", "result_sha256", "inventory_read_requests", "projected_observations", "read_only", "provider_writes_attempted",
    "credentials_retained", "raw_response_retained",
  ];
  if (!hasExactKeys(receiptValue, receiptKeys)) throw new Error("BHG returned an unexpected Catalyst Center read receipt.");
  const receipt = receiptValue;
  const canonicalTimestamp = typeof receipt.observed_at === "string" && timestampPattern.test(receipt.observed_at) &&
    Number.isFinite(Date.parse(receipt.observed_at)) &&
    (receipt.observed_at.endsWith(".000Z") ? new Date(receipt.observed_at).toISOString() === receipt.observed_at :
      !receipt.observed_at.includes(".") ? new Date(receipt.observed_at).toISOString().replace(".000Z", "Z") === receipt.observed_at :
        new Date(receipt.observed_at).toISOString() === receipt.observed_at);
  if (receipt.contract_version !== "bhg.catalyst-center.inventory-read.v1" ||
      receipt.provider !== "cisco-catalyst-center-always-on" ||
      receipt.documented_api_version !== CATALYST_INVENTORY_API_VERSION ||
      typeof receipt.provider_response_version !== "string" || receipt.provider_response_version.length > 64 ||
      (receipt.provider_response_version !== "" && !/^[A-Za-z0-9._+-]+$/.test(receipt.provider_response_version)) ||
      receipt.provider_operation !== CATALYST_INVENTORY_OPERATION ||
      receipt.citation_url !== CATALYST_INVENTORY_CITATION_URL ||
      !canonicalTimestamp ||
      !Array.isArray(receipt.projection_fields) || receipt.projection_fields.length !== 2 ||
      receipt.projection_fields[0] !== "family" || receipt.projection_fields[1] !== "softwareVersion" ||
      typeof receipt.result_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(receipt.result_sha256) ||
      receipt.inventory_read_requests !== 1 || receipt.read_only !== true || receipt.provider_writes_attempted !== false ||
      (receipt.projected_observations !== 0 && receipt.projected_observations !== 1) ||
      receipt.projected_observations !== value.observations.length ||
      receipt.credentials_retained !== false || receipt.raw_response_retained !== false) {
    throw new Error("BHG returned an invalid or unbounded Catalyst Center read receipt.");
  }
  const observations = value.observations.map(parseCatalystInventoryRecord);
  if (observations.some((observation) => observation.observedAt !== receipt.observed_at)) {
    throw new Error("BHG Catalyst Center observation times do not match the redacted read receipt.");
  }
  return { observations, receipt: receipt as CatalystInventoryReadReceipt };
}

export function parseCatalystInventoryRecordText(text: string): CatalystInventoryRecord {
  if (new TextEncoder().encode(text).byteLength > CATALYST_RECORD_MAX_BYTES) {
    throw new Error("A selected inventory record exceeds the 4 KiB limit.");
  }
  rejectDuplicateObjectKeys(text);
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    throw new Error("A selected file is not valid UTF-8 JSON.");
  }
  return parseCatalystInventoryRecord(parsed);
}

export function buildCatalystInventorySourceText(
  recordValue: unknown,
  origin: CatalystInventoryOrigin = "synthetic",
  receipt?: CatalystInventoryReadReceipt,
): string {
  const record = parseCatalystInventoryRecord(recordValue);
  if (origin === "live" && !receipt) throw new Error("A direct Cisco source requires its redacted BHG read receipt.");
  return [
    origin === "live" ? "# Redacted live Catalyst Center inventory observation" : "# Synthetic Catalyst Center inventory observation",
    `Record schema: ${CATALYST_INVENTORY_SCHEMA_VERSION}`,
    `Product family (family): ${record.family}`,
    `Software version (softwareVersion): ${record.softwareVersion}`,
    `Observed at (UTC): ${record.observedAt}`,
    `Source scope: ${record.sourceScope}`,
    `Documented Catalyst API contract version: ${CATALYST_INVENTORY_API_VERSION}`,
    ...(origin === "live" ? [`Provider response version field: ${receipt?.provider_response_version || "not reported"}`] : []),
    `Catalyst API operation: ${CATALYST_INVENTORY_OPERATION}`,
    `Citation: ${CATALYST_INVENTORY_CITATION_URL}`,
    origin === "live"
      ? `Origin note: direct read by BHG from Cisco Catalyst Center Always On; only family and softwareVersion were retained. Redacted read result SHA-256: ${receipt?.result_sha256}.`
      : "Origin note: owner-selected synthetic record; upstream origin is not verified.",
    "",
  ].join("\n");
}

export function catalystSourceImportRequest(
  record: CatalystInventoryRecord,
  revision: "A" | "B",
  origin: CatalystInventoryOrigin = "synthetic",
  receipt?: CatalystInventoryReadReceipt,
) {
  const sourceText = buildCatalystInventorySourceText(record, origin, receipt);
  const filename = `catalyst-inventory-${origin}-${revision.toLowerCase()}.md`;
  return {
    url: "/api/v1/sources",
    init: {
      method: "POST",
      headers: {
        "Content-Type": "text/markdown; charset=utf-8",
        "X-BHG-Filename": encodeURIComponent(filename),
      },
      body: sourceText,
    } satisfies RequestInit,
    sourceText,
  };
}

function importedSourceReceipt(value: unknown, filename: string, sourceText: string): CatalystImportedSource | null {
  if (!value || typeof value !== "object" || Array.isArray(value)) return null;
  const source = value as Partial<CatalystImportedSource>;
  const allowedKeys = new Set(["id", "filename", "content_type", "byte_length", "sha256", "created_at", "extraction_state"]);
  if (Object.keys(value).some((key) => !allowedKeys.has(key))) return null;
  if (!(typeof source.id === "string" && source.id.length > 0 &&
    source.filename === filename && source.content_type === "text/markdown" &&
    source.byte_length === new TextEncoder().encode(sourceText).byteLength &&
    typeof source.sha256 === "string" && /^[a-f0-9]{64}$/.test(source.sha256))) return null;
  return {
    id: source.id,
    filename,
    content_type: "text/markdown",
    byte_length: source.byte_length,
    sha256: source.sha256,
  };
}

async function readResponseJSON(response: Response, description: string): Promise<unknown> {
  let payload: unknown;
  try { payload = await response.json(); } catch { payload = null; }
  if (!response.ok) throw new Error(`${description} was refused (HTTP ${response.status}); the last good pair remains available.`);
  return payload;
}

export async function importCatalystInventoryPair(
  texts: readonly [string, string],
  fetcher: typeof fetch = fetch,
): Promise<ImportedCatalystPair> {
  const records = texts.map(parseCatalystInventoryRecordText) as [CatalystInventoryRecord, CatalystInventoryRecord];
  return importCatalystInventoryRecords(records, "synthetic", undefined, fetcher);
}

export async function importLiveCatalystInventoryResult(
  value: unknown,
  fetcher: typeof fetch = fetch,
): Promise<ImportedCatalystLiveRead> {
  const result = validateCatalystCenterInventoryReadResult(value);
  if (result.observations.length === 0) return { observation: null, receipt: result.receipt };

  const record = result.observations[0];
  const revision = "A" as const;
  const request = catalystSourceImportRequest(record, revision, "live", result.receipt);
  const response = await fetcher(request.url, request.init);
  const payload = await readResponseJSON(response, "Catalyst live observation session import");
  const filename = "catalyst-inventory-live-a.md";
  const source = importedSourceReceipt(payload, filename, request.sourceText);
  if (!source) throw new Error("Catalyst live observation returned an unexpected source receipt; the last good record remains available.");

  const detailResponse = await fetcher(`/api/v1/sources/${encodeURIComponent(source.id)}`);
  const detailPayload = await readResponseJSON(detailResponse, "Catalyst live observation source readback");
  if (!detailPayload || typeof detailPayload !== "object") throw new Error("Catalyst live source readback was invalid; the last good record remains available.");
  const detail = detailPayload as { source?: unknown; text?: unknown };
  const readback = importedSourceReceipt(detail.source, filename, request.sourceText);
  if (!readback || readback.id !== source.id || readback.sha256 !== source.sha256 || detail.text !== request.sourceText) {
    throw new Error("Catalyst live source did not match the exact normalized import; the last good record remains available.");
  }

  return {
    observation: {
      ...record,
      revision,
      origin: "live",
      apiVersion: CATALYST_INVENTORY_API_VERSION,
      operation: CATALYST_INVENTORY_OPERATION,
      citationURL: CATALYST_INVENTORY_CITATION_URL,
      schemaVersion: CATALYST_INVENTORY_SCHEMA_VERSION,
      source: readback,
      sourceText: request.sourceText,
    },
    receipt: result.receipt,
  };
}

async function importCatalystInventoryRecords(
  records: readonly [CatalystInventoryRecord, CatalystInventoryRecord],
  origin: CatalystInventoryOrigin,
  liveReceipt: CatalystInventoryReadReceipt | undefined,
  fetcher: typeof fetch,
): Promise<ImportedCatalystPair> {
  const imported: Array<{ revision: "A" | "B"; record: CatalystInventoryRecord; source: CatalystImportedSource; sourceText: string }> = [];

  for (const [index, revision] of ["A", "B"].entries() as IterableIterator<[number, "A" | "B"]>) {
    const request = catalystSourceImportRequest(records[index], revision, origin, liveReceipt);
    const response = await fetcher(request.url, request.init);
    const payload = await readResponseJSON(response, `Catalyst observation ${revision} session import`);
    const filename = `catalyst-inventory-${origin}-${revision.toLowerCase()}.md`;
    const receipt = importedSourceReceipt(payload, filename, request.sourceText);
    if (!receipt) {
      throw new Error(`Catalyst observation ${revision} returned an unexpected source receipt; the last good pair remains available.`);
    }
    imported.push({ revision, record: records[index], source: receipt, sourceText: request.sourceText });
  }

  const [baseline, comparison] = imported;
  const compareResponse = await fetcher(`/api/v1/sources/${encodeURIComponent(baseline.source.id)}/compare/${encodeURIComponent(comparison.source.id)}`);
  const comparePayload = await readResponseJSON(compareResponse, "Catalyst source comparison");
  if (!comparePayload || typeof comparePayload !== "object" || !["changed", "unchanged"].includes(String((comparePayload as { content_status?: unknown }).content_status))) {
    throw new Error("Catalyst source comparison returned an unexpected receipt; the last good pair remains available.");
  }

  const detailed = await Promise.all(imported.map(async (item) => {
    const detailResponse = await fetcher(`/api/v1/sources/${encodeURIComponent(item.source.id)}`);
    const detailPayload = await readResponseJSON(detailResponse, `Catalyst observation ${item.revision} source readback`);
    if (!detailPayload || typeof detailPayload !== "object") throw new Error("Catalyst source readback was invalid; the last good pair remains available.");
    const detail = detailPayload as { source?: unknown; text?: unknown };
    const sourceReceipt = importedSourceReceipt(detail.source, item.source.filename, item.sourceText);
    if (!sourceReceipt || sourceReceipt.id !== item.source.id || sourceReceipt.sha256 !== item.source.sha256 || detail.text !== item.sourceText) {
      throw new Error(`Catalyst observation ${item.revision} source did not match the exact normalized import; the last good pair remains available.`);
    }
    return { ...item, source: sourceReceipt, sourceText: detail.text };
  }));

  const observations = detailed.map((item) => ({
    ...item.record,
    revision: item.revision,
    origin,
    apiVersion: CATALYST_INVENTORY_API_VERSION,
    operation: CATALYST_INVENTORY_OPERATION,
    citationURL: CATALYST_INVENTORY_CITATION_URL,
    schemaVersion: CATALYST_INVENTORY_SCHEMA_VERSION,
    source: item.source,
    sourceText: item.sourceText,
  })) as [CatalystInventoryObservation, CatalystInventoryObservation];
  const comparisonResult = compareCatalystInventoryObservations(observations[0], observations[1]);
  if ((comparePayload as { content_status: string }).content_status !== comparisonResult.contentStatus) {
    throw new Error("Catalyst source comparison disagreed with its four retained fields; the last good pair remains available.");
  }
  return { observations, comparison: comparisonResult, origin, ...(liveReceipt ? { liveReceipt } : {}) };
}

export function compareCatalystInventoryObservations(
  baseline: CatalystInventoryRecord,
  comparison: CatalystInventoryRecord,
): CatalystObservationComparison {
  const changedFields: CatalystObservationComparison["changedFields"] = [];
  if (baseline.family !== comparison.family) changedFields.push("family");
  if (baseline.softwareVersion !== comparison.softwareVersion) changedFields.push("softwareVersion");
  if (baseline.observedAt !== comparison.observedAt) changedFields.push("observedAt");
  if (baseline.sourceScope !== comparison.sourceScope) changedFields.push("sourceScope");
  return { contentStatus: changedFields.length === 0 ? "unchanged" : "changed", changedFields };
}

export const SYNTHETIC_CATALYST_INVENTORY_RECORD_TEXTS: readonly [string, string] = [
  JSON.stringify({
    family: "Switches and Hubs",
    softwareVersion: "17.9.4a",
    observedAt: "2026-11-14T19:00:00Z",
    sourceScope: CATALYST_INVENTORY_SOURCE_SCOPE,
  }, null, 2),
  JSON.stringify({
    family: "Switches and Hubs",
    softwareVersion: "17.12.4",
    observedAt: "2026-11-14T20:00:00Z",
    sourceScope: CATALYST_INVENTORY_SOURCE_SCOPE,
  }, null, 2),
];
