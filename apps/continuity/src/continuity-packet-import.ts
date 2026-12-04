import type { ContinuityPreviewPacket, ContinuityPreviewPacketItem, ContinuityProvenance } from "./continuity-packet";

export const MAX_CONTINUITY_IMPORT_BYTES = 5 * 1024 * 1024;
const MAX_PACKET_ITEMS = 200;
const MAX_JSON_DEPTH = 16;
const MAX_JSON_NODES = 24_000;
const PACKET_SCOPE = "selected current version wording and reference metadata only";
const PACKET_ORIGIN = "owner-triggered local download from the Continuity core session";
const REDACTION_LIMITATION = "Pattern-based masking can miss sensitive text or mask unrelated text, including in reference fields. Review this packet before sharing.";
const REDACTION_ENABLED_METHOD = "common email and phone pattern replacement in wording and reference text";
const REDACTION_DISABLED_METHOD = "disabled by owner";
const REDACTION_ENABLED_REFERENCES = "common contact patterns masked in references";
const REDACTION_DISABLED_REFERENCES = "no pattern masking applied to references";

export class ContinuityPacketImportError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "ContinuityPacketImportError";
  }
}

function reject(message: string): never {
  throw new ContinuityPacketImportError(message);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isValidUnicode(value: string): boolean {
  for (let index = 0; index < value.length; index += 1) {
    const code = value.charCodeAt(index);
    if (code >= 0xd800 && code <= 0xdbff) {
      const next = value.charCodeAt(index + 1);
      if (!(next >= 0xdc00 && next <= 0xdfff)) return false;
      index += 1;
    } else if (code >= 0xdc00 && code <= 0xdfff) {
      return false;
    }
  }
  return true;
}

function exactKeys(value: unknown, required: readonly string[], optional: readonly string[], label: string): Record<string, unknown> {
  if (!isRecord(value)) reject(`${label} must be an object.`);
  const allowed = new Set([...required, ...optional]);
  for (const key of Object.keys(value)) {
    if (!allowed.has(key)) reject(`${label} contains an unsupported field.`);
  }
  for (const key of required) {
    if (!Object.hasOwn(value, key)) reject(`${label} is missing a required field.`);
  }
  return value;
}

function boundedString(value: unknown, label: string, maxRunes: number, maxBytes?: number): string {
  if (typeof value !== "string" || !isValidUnicode(value) || Array.from(value).length > maxRunes ||
      (maxBytes !== undefined && new TextEncoder().encode(value).byteLength > maxBytes)) {
    reject(`${label} is invalid or exceeds its size limit.`);
  }
  return value;
}

function ownerText(value: unknown, label: string, maxRunes: number): string {
  const text = boundedString(value, label, maxRunes);
  if (text.length === 0 || text.trim() !== text || /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/u.test(text)) {
    reject(`${label} is invalid.`);
  }
  return text;
}

function ownerTopic(value: unknown): string {
  const topic = boundedString(value, "Item topic", 80);
  if (topic.trim() !== topic || /[\r\n\t\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/u.test(topic)) {
    reject("Item topic is invalid.");
  }
  return topic;
}

function nonEmptyReference(value: unknown, label: string): string {
  const reference = boundedString(value, label, 128, 128);
  if (reference.length === 0 || reference.trim() !== reference || /[\u0000-\u001f\u007f-\u009f]/u.test(reference)) {
    reject(`${label} is invalid.`);
  }
  return reference;
}

function optionalReference(value: unknown, label: string): string | undefined {
  return value === undefined ? undefined : nonEmptyReference(value, label);
}

function digest(value: unknown, label: string): string {
  const text = boundedString(value, label, 64, 64);
  if (!/^[a-f0-9]{64}$/u.test(text)) reject(`${label} is invalid.`);
  return text;
}

function timestamp(value: unknown, label: string): string {
  const text = boundedString(value, label, 30, 30);
  let canonical = "";
  try {
    canonical = new Date(text).toISOString();
  } catch {
    reject(`${label} is invalid.`);
  }
  if (canonical !== text) reject(`${label} is invalid.`);
  return text;
}

function date(value: unknown, label: string): string {
  const text = boundedString(value, label, 10, 10);
  if (text !== "") {
    let canonical = "";
    try {
      canonical = new Date(`${text}T00:00:00.000Z`).toISOString().slice(0, 10);
    } catch {
      reject(`${label} is invalid.`);
    }
    if (!/^\d{4}-\d{2}-\d{2}$/u.test(text) || canonical !== text) reject(`${label} is invalid.`);
  }
  return text;
}

function parseProvenance(value: unknown): ContinuityProvenance | null {
  if (value === null) return null;
  const object = exactKeys(value,
    ["source_id", "source_sha256", "start_byte", "end_byte", "quote_sha256", "capture_mode"],
    ["source_kind", "source_ref", "message_ref", "message_sha256", "review_state", "model_name", "model_digest", "model_qualification_status"],
    "Provenance");
  const result: ContinuityProvenance = {
    source_id: nonEmptyReference(object.source_id, "Source ID"),
    source_sha256: digest(object.source_sha256, "Source digest"),
    start_byte: object.start_byte as number,
    end_byte: object.end_byte as number,
    quote_sha256: digest(object.quote_sha256, "Selected passage digest"),
    capture_mode: boundedString(object.capture_mode, "Capture mode", 32, 32),
  };
  if (!Number.isSafeInteger(result.start_byte) || result.start_byte < 0 || !Number.isSafeInteger(result.end_byte) || result.end_byte <= result.start_byte) {
    reject("Provenance byte range is invalid.");
  }
  if (result.capture_mode !== "owner_selected" && result.capture_mode !== "model_reviewed") reject("Provenance capture mode is unsupported.");

  const sourceKind = object.source_kind === undefined ? "" : boundedString(object.source_kind, "Source kind", 16, 16);
  if (sourceKind !== "" && sourceKind !== "synthetic" && sourceKind !== "gmail") reject("Provenance source kind is unsupported.");
  if (sourceKind !== "") result.source_kind = sourceKind;
  const sourceRef = optionalReference(object.source_ref, "Source reference");
  const messageRef = optionalReference(object.message_ref, "Message reference");
  if (sourceRef !== undefined) result.source_ref = sourceRef;
  if (messageRef !== undefined) result.message_ref = messageRef;
  if (object.message_sha256 !== undefined) result.message_sha256 = digest(object.message_sha256, "Message digest");

  if (sourceKind === "") {
    if (sourceRef !== undefined || messageRef !== undefined || object.message_sha256 !== undefined) reject("Unclassified provenance cannot contain source references.");
  } else if (sourceRef === undefined || messageRef === undefined || object.message_sha256 === undefined) {
    reject("Source-linked provenance is incomplete.");
  }
  if (sourceKind === "synthetic" && ![result.source_id, sourceRef, messageRef].every((entry) => entry?.startsWith("synth-"))) {
    reject("Synthetic provenance references are invalid.");
  }

  if (object.review_state !== undefined) {
    const reviewState = boundedString(object.review_state, "Review state", 32, 32);
    if (reviewState !== "owner_reviewed" && reviewState !== "owner_corrected") reject("Provenance review state is unsupported.");
    result.review_state = reviewState;
  }

  const modelName = optionalReference(object.model_name, "Model reference");
  const modelDigest = object.model_digest === undefined ? undefined : digest(object.model_digest, "Model digest");
  const qualification = object.model_qualification_status === undefined
    ? undefined
    : boundedString(object.model_qualification_status, "Model qualification", 32, 32);
  if (modelName !== undefined || modelDigest !== undefined || qualification !== undefined) {
    if (result.capture_mode !== "model_reviewed" || modelName === undefined || modelDigest === undefined ||
        (qualification !== "not_qualified" && qualification !== "qualified")) {
      reject("Model provenance is incomplete or unsupported.");
    }
    result.model_name = modelName;
    result.model_digest = modelDigest;
    result.model_qualification_status = qualification;
  }
  return result;
}

function parseItem(value: unknown): ContinuityPreviewPacketItem {
  const object = exactKeys(value,
    ["id", "kind", "version", "saved_at", "title", "body", "topic", "valid_from", "valid_until", "provenance"],
    [], "Packet item");
  const id = nonEmptyReference(object.id, "Item ID");
  if (object.kind !== "note" && object.kind !== "plan") reject("Packet item kind is unsupported.");
  if (!Number.isSafeInteger(object.version) || (object.version as number) < 1 || (object.version as number) > 50) reject("Packet item version is invalid.");
  const validFrom = date(object.valid_from, "Valid-from date");
  const validUntil = date(object.valid_until, "Valid-until date");
  if (validFrom && validUntil && validFrom > validUntil) reject("Packet item date range is invalid.");
  return {
    id,
    kind: object.kind,
    version: object.version as number,
    saved_at: timestamp(object.saved_at, "Saved-at timestamp"),
    title: ownerText(object.title, "Item title", 120),
    body: ownerText(object.body, "Item wording", 8_000),
    topic: ownerTopic(object.topic),
    valid_from: validFrom,
    valid_until: validUntil,
    provenance: parseProvenance(object.provenance),
  };
}

function parsePacket(value: unknown): ContinuityPreviewPacket {
  if (!isRecord(value)) reject("Packet must be a JSON object.");
  if (value.format !== "bhg.continuity.preview.v2") reject("Unsupported Continuity packet version.");
  const object = exactKeys(value, ["format", "generated_at", "scope", "origin", "redaction", "items"], [], "Packet");
  if (object.scope !== PACKET_SCOPE || object.origin !== PACKET_ORIGIN) reject("Packet scope or origin is unsupported.");
  const redaction = exactKeys(object.redaction, ["enabled", "method", "limitation", "reference_metadata"], [], "Redaction metadata");
  if (typeof redaction.enabled !== "boolean") reject("Redaction metadata is invalid.");
  const enabled = redaction.enabled;
  if (redaction.method !== (enabled ? REDACTION_ENABLED_METHOD : REDACTION_DISABLED_METHOD) ||
      redaction.limitation !== REDACTION_LIMITATION ||
      redaction.reference_metadata !== (enabled ? REDACTION_ENABLED_REFERENCES : REDACTION_DISABLED_REFERENCES)) {
    reject("Redaction metadata is unsupported.");
  }
  if (!Array.isArray(object.items) || object.items.length < 1 || object.items.length > MAX_PACKET_ITEMS) reject("Packet item count is outside the supported limit.");
  const items = object.items.map(parseItem);
  if (new Set(items.map((item) => item.id)).size !== items.length) reject("Packet contains duplicate item IDs.");
  return {
    format: "bhg.continuity.preview.v2",
    generated_at: timestamp(object.generated_at, "Generated-at timestamp"),
    scope: PACKET_SCOPE,
    origin: PACKET_ORIGIN,
    redaction: {
      enabled,
      method: enabled ? REDACTION_ENABLED_METHOD : REDACTION_DISABLED_METHOD,
      limitation: REDACTION_LIMITATION,
      reference_metadata: enabled ? REDACTION_ENABLED_REFERENCES : REDACTION_DISABLED_REFERENCES,
    },
    items,
  };
}

function parseStrictJSON(text: string): unknown {
  let offset = 0;
  let nodes = 0;

  function whitespace() {
    while (offset < text.length && /[\u0020\u0009\u000a\u000d]/u.test(text[offset])) offset += 1;
  }

  function stringToken(): string {
    const start = offset;
    offset += 1;
    while (offset < text.length) {
      const character = text[offset];
      if (character === "\\") {
        offset += 2;
        continue;
      }
      offset += 1;
      if (character === '"') return JSON.parse(text.slice(start, offset)) as string;
    }
    throw new SyntaxError("Unterminated string.");
  }

  function value(depth: number): unknown {
    whitespace();
    nodes += 1;
    if (nodes > MAX_JSON_NODES || depth > MAX_JSON_DEPTH) throw new SyntaxError("JSON structure limit exceeded.");
    const character = text[offset];
    if (character === '"') return stringToken();
    if (character === "{") {
      offset += 1;
      whitespace();
      const output: Record<string, unknown> = Object.create(null) as Record<string, unknown>;
      const keys = new Set<string>();
      if (text[offset] === "}") {
        offset += 1;
        return output;
      }
      while (offset < text.length) {
        whitespace();
        if (text[offset] !== '"') throw new SyntaxError("Object key expected.");
        const key = stringToken();
        if (keys.has(key)) throw new SyntaxError("Duplicate object key.");
        keys.add(key);
        whitespace();
        if (text[offset] !== ":") throw new SyntaxError("Object separator expected.");
        offset += 1;
        output[key] = value(depth + 1);
        whitespace();
        if (text[offset] === "}") {
          offset += 1;
          return output;
        }
        if (text[offset] !== ",") throw new SyntaxError("Object delimiter expected.");
        offset += 1;
      }
      throw new SyntaxError("Unterminated object.");
    }
    if (character === "[") {
      offset += 1;
      whitespace();
      const output: unknown[] = [];
      if (text[offset] === "]") {
        offset += 1;
        return output;
      }
      while (offset < text.length) {
        output.push(value(depth + 1));
        whitespace();
        if (text[offset] === "]") {
          offset += 1;
          return output;
        }
        if (text[offset] !== ",") throw new SyntaxError("Array delimiter expected.");
        offset += 1;
      }
      throw new SyntaxError("Unterminated array.");
    }
    for (const [literal, parsed] of [["true", true], ["false", false], ["null", null]] as const) {
      if (text.startsWith(literal, offset)) {
        offset += literal.length;
        return parsed;
      }
    }
    const number = /^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?/u.exec(text.slice(offset));
    if (number) {
      offset += number[0].length;
      const parsed = Number(number[0]);
      if (!Number.isFinite(parsed)) throw new SyntaxError("Invalid number.");
      return parsed;
    }
    throw new SyntaxError("JSON value expected.");
  }

  try {
    const parsed = value(0);
    whitespace();
    if (offset !== text.length) throw new SyntaxError("Trailing JSON data.");
    return parsed;
  } catch {
    reject("File is malformed or truncated. Choose a complete Continuity preview packet.");
  }
}

export function parseContinuityPreviewPacketJSON(text: string): ContinuityPreviewPacket {
  if (typeof text !== "string" || text.length > MAX_CONTINUITY_IMPORT_BYTES ||
      new TextEncoder().encode(text).byteLength > MAX_CONTINUITY_IMPORT_BYTES) {
    reject("Packet exceeds the 5 MiB import limit.");
  }
  return parsePacket(parseStrictJSON(text));
}

export async function readContinuityPreviewPacketFile(file: Pick<File, "size" | "arrayBuffer">): Promise<ContinuityPreviewPacket> {
  if (file.size > MAX_CONTINUITY_IMPORT_BYTES) reject("File exceeds the 5 MiB import limit.");
  let bytes: ArrayBuffer;
  try {
    bytes = await file.arrayBuffer();
  } catch {
    reject("File could not be read. Choose it again or select another packet.");
  }
  if (bytes.byteLength > MAX_CONTINUITY_IMPORT_BYTES) reject("File exceeds the 5 MiB import limit.");
  let text: string;
  try {
    text = new TextDecoder("utf-8", { fatal: true }).decode(bytes);
  } catch {
    reject("File is not valid UTF-8. Choose a complete Continuity preview packet.");
  }
  return parseContinuityPreviewPacketJSON(text);
}
