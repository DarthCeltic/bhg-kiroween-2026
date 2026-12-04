export type ContinuityPacketVersion = {
  number: number;
  title: string;
  body: string;
  topic: string;
  validFrom: string;
  validUntil: string;
  savedAt: number;
  provenance?: ContinuityProvenance;
};

export type ContinuityProvenance = {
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

export type ContinuityPacketItem = {
  id: string;
  kind: "note" | "plan";
  versions: ContinuityPacketVersion[];
};

export type ContinuityPreviewPacketItem = {
  id: string;
  kind: "note" | "plan";
  version: number;
  saved_at: string;
  title: string;
  body: string;
  topic: string;
  valid_from: string;
  valid_until: string;
  provenance: ContinuityProvenance | null;
};

export type ContinuityPreviewPacket = {
  format: "bhg.continuity.preview.v2";
  generated_at: string;
  scope: "selected current version wording and reference metadata only";
  origin: "owner-triggered local download from the Continuity core session";
  redaction: {
    enabled: boolean;
    method: string;
    limitation: string;
    reference_metadata: string;
  };
  items: ContinuityPreviewPacketItem[];
};

export function redactCommonContact(text: string): string {
  return text
    .replace(/[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}/gi, "[email removed]")
    .replace(/(?<!\w)\+?\d[\d\s().-]{7,}\d(?!\w)/g, "[phone number removed]");
}

export function prepareContinuityProvenance(
  provenance: ContinuityProvenance | undefined,
  maskContact: boolean,
): ContinuityProvenance | null {
  if (!provenance || typeof provenance !== "object" || Array.isArray(provenance)) return null;
  const referenceText = (value?: string) => typeof value !== "string" ? undefined : maskContact ? redactCommonContact(value) : value;
  const prepared: ContinuityProvenance = {
    source_id: referenceText(provenance.source_id) ?? "",
    source_sha256: provenance.source_sha256,
    start_byte: provenance.start_byte,
    end_byte: provenance.end_byte,
    quote_sha256: provenance.quote_sha256,
    capture_mode: provenance.capture_mode,
  };
  if (provenance.source_kind !== undefined) prepared.source_kind = referenceText(provenance.source_kind) ?? "";
  if (provenance.source_ref !== undefined) prepared.source_ref = referenceText(provenance.source_ref) ?? "";
  if (provenance.message_ref !== undefined) prepared.message_ref = referenceText(provenance.message_ref) ?? "";
  if (provenance.message_sha256 !== undefined) prepared.message_sha256 = provenance.message_sha256;
  if (provenance.review_state !== undefined) prepared.review_state = provenance.review_state;
  if (provenance.model_name !== undefined) prepared.model_name = referenceText(provenance.model_name) ?? "";
  if (provenance.model_digest !== undefined) prepared.model_digest = provenance.model_digest;
  if (provenance.model_qualification_status !== undefined) prepared.model_qualification_status = provenance.model_qualification_status;
  return prepared;
}

export function buildContinuityPreviewPacket(
  selectedItems: ContinuityPacketItem[],
  maskContact: boolean,
  generatedAt: Date,
): ContinuityPreviewPacket {
  return {
    format: "bhg.continuity.preview.v2",
    generated_at: generatedAt.toISOString(),
    scope: "selected current version wording and reference metadata only",
    origin: "owner-triggered local download from the Continuity core session",
    redaction: {
      enabled: maskContact,
      method: maskContact ? "common email and phone pattern replacement in wording and reference text" : "disabled by owner",
      limitation: "Pattern-based masking can miss sensitive text or mask unrelated text, including in reference fields. Review this packet before sharing.",
      reference_metadata: maskContact ? "common contact patterns masked in references" : "no pattern masking applied to references",
    },
    items: selectedItems.map((item) => {
      const current = item.versions[item.versions.length - 1];
      return {
        id: item.id,
        kind: item.kind,
        version: current.number,
        saved_at: new Date(current.savedAt).toISOString(),
        title: maskContact ? redactCommonContact(current.title) : current.title,
        body: maskContact ? redactCommonContact(current.body) : current.body,
        topic: maskContact ? redactCommonContact(current.topic) : current.topic,
        valid_from: current.validFrom,
        valid_until: current.validUntil,
        provenance: prepareContinuityProvenance(current.provenance, maskContact),
      };
    }),
  };
}
