export type UTF8Selection = {
  startByte: number;
  endByte: number;
  quote: string;
};

export type GmailModelReviewDraft = {
  sourceRef: string;
  sourceSHA256: string;
  sourceID: string;
  transcriptSHA256: string;
  predicate: string;
  proposedValue: string;
  quote: string;
  startByte: number;
  endByte: number;
  modelName: string;
  modelDigest: string;
  modelQualificationStatus: string;
  grantID: string;
  grantPurpose: string;
  grantDestination: string;
  grantExpiresAt: string;
  grantState: "consumed_for_review";
};

export type ExactMessagePassage = {
  messageRef: string;
  startUTF16: number;
  endUTF16: number;
  selection: UTF8Selection;
};

export type ReviewedContextReadback = {
  title: string;
  body: string;
  provenance?: {
    source_id: string;
    source_sha256: string;
    start_byte: number;
    end_byte: number;
    quote_sha256: string;
    capture_mode: string;
    review_state: string;
    model_name?: string;
    model_digest?: string;
    model_qualification_status?: string;
  };
};

export type ReviewedContextExpectation = {
  title: string;
  body: string;
  sourceID: string;
  sourceSHA256: string;
  startByte: number;
  endByte: number;
  quoteSHA256: string;
  captureMode?: string;
  modelName?: string;
  modelDigest?: string;
};

export function matchesReviewedContextReadback(saved: ReviewedContextReadback | undefined, expected: ReviewedContextExpectation): boolean {
  const citation = saved?.provenance;
  return saved?.title === expected.title && saved.body === expected.body &&
    citation?.source_id === expected.sourceID && citation.source_sha256 === expected.sourceSHA256 &&
    citation.start_byte === expected.startByte && citation.end_byte === expected.endByte &&
    citation.quote_sha256 === expected.quoteSHA256 && citation.capture_mode === (expected.captureMode ?? "owner_selected") &&
    citation.review_state === "owner_reviewed" && citation.model_name === expected.modelName && citation.model_digest === expected.modelDigest;
}

function splitsSurrogatePair(value: string, offset: number): boolean {
  if (offset <= 0 || offset >= value.length) return false;
  const before = value.charCodeAt(offset - 1);
  const after = value.charCodeAt(offset);
  return before >= 0xd800 && before <= 0xdbff && after >= 0xdc00 && after <= 0xdfff;
}

// Converts the browser textarea's UTF-16 selection to exact UTF-8 byte
// offsets used by BHG source evidence. A partial surrogate pair is refused.
export function selectedTextToUTF8Range(value: string, startUTF16: number, endUTF16: number): UTF8Selection | null {
  if (!Number.isInteger(startUTF16) || !Number.isInteger(endUTF16) || startUTF16 < 0 || endUTF16 <= startUTF16 || endUTF16 > value.length) {
    return null;
  }
  if (splitsSurrogatePair(value, startUTF16) || splitsSurrogatePair(value, endUTF16)) return null;
  const encoder = new TextEncoder();
  return {
    startByte: encoder.encode(value.slice(0, startUTF16)).length,
    endByte: encoder.encode(value.slice(0, endUTF16)).length,
    quote: value.slice(startUTF16, endUTF16),
  };
}

// Finds a quote only when it occurs once across the selected source messages.
// Ambiguous model citations require the owner to select the exact passage.
export function findUniqueMessagePassage(
  messages: Array<{ message_ref: string; body_text: string }>,
  quote: string,
): ExactMessagePassage | null {
  if (!quote || messages.length === 0) return null;
  let found: ExactMessagePassage | null = null;
  for (const message of messages) {
    if (!message.message_ref || typeof message.body_text !== "string") continue;
    const startUTF16 = message.body_text.indexOf(quote);
    if (startUTF16 < 0 || message.body_text.indexOf(quote, startUTF16 + 1) >= 0) continue;
    if (found) return null;
    const endUTF16 = startUTF16 + quote.length;
    const selection = selectedTextToUTF8Range(message.body_text, startUTF16, endUTF16);
    if (!selection || selection.quote !== quote) continue;
    found = { messageRef: message.message_ref, startUTF16, endUTF16, selection };
  }
  return found;
}

export async function sha256UTF8(value: string): Promise<string> {
  const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}
