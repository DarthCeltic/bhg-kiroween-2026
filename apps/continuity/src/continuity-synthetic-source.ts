import type { ContinuityProvenance } from "./continuity-packet";

export const CONTINUITY_SYNTHETIC_SOURCE = {
  sourceText: "Synthetic workshop note: The community room is booked for Thursday at 4:00 for the planning session.",
  quote: "The community room is booked for Thursday at 4:00 for the planning session.",
  sourceID: "synth-continuity-room-booking-001",
  sourceRef: "synth-continuity-room-booking-source-001",
  messageRef: "synth-continuity-room-booking-record-001",
} as const;

export const CONTINUITY_SYNTHETIC_NOTE_TITLE = "Community room planning note";
export const CONTINUITY_SYNTHETIC_NOTE_BODY_V1 = CONTINUITY_SYNTHETIC_SOURCE.quote;
export const CONTINUITY_SYNTHETIC_NOTE_BODY_V2 = "The planning session remains Thursday at 4:00. Recheck room access with the organizer on Wednesday.";

async function digestSHA256(value: string): Promise<string> {
  if (!globalThis.crypto?.subtle) {
    throw new Error("This local browser cannot calculate the synthetic source citation yet.");
  }
  const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

export async function buildSyntheticContinuityProvenance(): Promise<ContinuityProvenance> {
  const quoteStart = CONTINUITY_SYNTHETIC_SOURCE.sourceText.indexOf(CONTINUITY_SYNTHETIC_SOURCE.quote);
  if (quoteStart < 0) throw new Error("The synthetic source quote no longer matches its source text.");
  const encoder = new TextEncoder();
  const startByte = encoder.encode(CONTINUITY_SYNTHETIC_SOURCE.sourceText.slice(0, quoteStart)).length;
  const endByte = startByte + encoder.encode(CONTINUITY_SYNTHETIC_SOURCE.quote).length;
  const sourceSHA256 = await digestSHA256(CONTINUITY_SYNTHETIC_SOURCE.sourceText);
  return {
    source_id: CONTINUITY_SYNTHETIC_SOURCE.sourceID,
    source_kind: "synthetic",
    source_ref: CONTINUITY_SYNTHETIC_SOURCE.sourceRef,
    message_ref: CONTINUITY_SYNTHETIC_SOURCE.messageRef,
    source_sha256: sourceSHA256,
    message_sha256: await digestSHA256(`${CONTINUITY_SYNTHETIC_SOURCE.messageRef}\n${CONTINUITY_SYNTHETIC_SOURCE.sourceText}`),
    start_byte: startByte,
    end_byte: endByte,
    quote_sha256: await digestSHA256(CONTINUITY_SYNTHETIC_SOURCE.quote),
    capture_mode: "owner_selected",
  };
}
