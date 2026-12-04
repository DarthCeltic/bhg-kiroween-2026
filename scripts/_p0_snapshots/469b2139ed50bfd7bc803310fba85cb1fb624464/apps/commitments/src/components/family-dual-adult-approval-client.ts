export const familyDualAdultApprovalContractVersion = "bhg.family-dual-adult-approval.v1";
export const familyDualAdultApprovalBasePath = "/api/v1/family-sharing/v1/dual-adult-approvals";
export const familyDualAdultApprovalLifetimeMs = 2 * 60 * 1000;

export type FamilyDualAdultApprovalState = "pending" | "approved" | "consumed" | "cancelled" | "revoked" | "expired";
export type FamilyDualAdultConsentState = "confirmed" | "revoked";

export type FamilyDualAdultApprovalRequest = {
  approver_adult_id: string;
  requester_device_id: string;
  approver_device_id: string;
  item_compartment_id: string;
  operation_id: string;
  item_id: string;
  base_version: number;
  expected_content_sha256: string;
  purpose: string;
  proposed_title: string;
  proposed_body: string;
};

export type FamilyDualAdultApprovalConsent = {
  id: string;
  adult_id: string;
  device_id: string;
  compartment_id: string;
  purpose: string;
  action_sha256: string;
  state: FamilyDualAdultConsentState;
  confirmed_at: string;
  expires_at: string;
};

export type FamilyDualAdultApproval = {
  id: string;
  requester_adult_id: string;
  approver_adult_id: string;
  requester_device_id: string;
  approver_device_id: string;
  requester_compartment_id: string;
  approver_compartment_id: string;
  operation_id: string;
  item_id: string;
  base_version: number;
  expected_content_sha256: string;
  purpose: string;
  proposed_title: string;
  proposed_body: string;
  action_sha256: string;
  requester_consent: FamilyDualAdultApprovalConsent;
  approver_consent?: FamilyDualAdultApprovalConsent;
  state: FamilyDualAdultApprovalState;
  created_at: string;
  expires_at: string;
  approved_at?: string;
  consumed_at?: string;
  cancelled_at?: string;
  cancelled_by_adult_id?: string;
  revoked_at?: string;
};

export type FamilyDualAdultApprovalReceipt = {
  contract_version: typeof familyDualAdultApprovalContractVersion;
  approval_id: string;
  requester_adult_id: string;
  approver_adult_id: string;
  requester_device_id: string;
  approver_device_id: string;
  requester_compartment_id: string;
  approver_compartment_id: string;
  operation_id: string;
  item_id: string;
  base_version: number;
  action_sha256: string;
  consumed_at: string;
};

export type FamilyDualAdultApprovalSessionClient = {
  prepare(request: FamilyDualAdultApprovalRequest, confirmed: boolean): Promise<FamilyDualAdultApproval>;
  read(approvalID: string): Promise<FamilyDualAdultApproval>;
  approve(approvalID: string, deviceID: string, actionSHA256: string, confirmed: boolean): Promise<FamilyDualAdultApproval>;
  cancel(approvalID: string, deviceID: string, actionSHA256: string, confirmed: boolean): Promise<FamilyDualAdultApproval>;
  revokeConsent(approvalID: string, deviceID: string, consentID: string, confirmed: boolean): Promise<FamilyDualAdultApproval>;
  consume(approvalID: string, deviceID: string, actionSHA256: string, confirmed: boolean): Promise<FamilyDualAdultApprovalReceipt>;
};

// The requester and approver clients must be separately session-bound by the
// mounting owner. This UI passes no adult ID as an authentication claim.
export type FamilyDualAdultApprovalClient = {
  requester: FamilyDualAdultApprovalSessionClient;
  approver: FamilyDualAdultApprovalSessionClient;
};

export type FamilyDualAdultApprovalFetch = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export class FamilyDualAdultApprovalHTTPError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "FamilyDualAdultApprovalHTTPError";
    this.status = status;
  }
}

export async function familyDualAdultApprovalDigest(approval: FamilyDualAdultApproval): Promise<string> {
  const action = {
    requester_adult_id: approval.requester_adult_id,
    approver_adult_id: approval.approver_adult_id,
    requester_device_id: approval.requester_device_id,
    approver_device_id: approval.approver_device_id,
    requester_compartment_id: approval.requester_compartment_id,
    approver_compartment_id: approval.approver_compartment_id,
    purpose: approval.purpose,
    operation_id: approval.operation_id,
    item_id: approval.item_id,
    base_version: approval.base_version,
    expected_content_sha256: approval.expected_content_sha256,
    title: approval.proposed_title,
    body: approval.proposed_body,
  };
  const canonicalJSON = JSON.stringify(action).replace(/[<>&\u2028\u2029]/g, (character) => {
    switch (character) {
      case "<": return "\\u003c";
      case ">": return "\\u003e";
      case "&": return "\\u0026";
      case "\u2028": return "\\u2028";
      case "\u2029": return "\\u2029";
      default: return character;
    }
  });
  if (!globalThis.crypto?.subtle || typeof TextEncoder === "undefined") {
    throw new FamilyDualAdultApprovalHTTPError(0, "This browser cannot verify the exact approval digest. The action was blocked.");
  }
  const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(canonicalJSON));
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

export function familyDualAdultApprovalParticipantState(approval: FamilyDualAdultApproval): FamilyDualAdultApprovalState {
  return approval.state;
}

export function familyDualAdultApprovalExpired(approval: FamilyDualAdultApproval, now = new Date()): boolean {
  const expiry = Date.parse(approval.expires_at);
  return !Number.isFinite(expiry) || now.getTime() >= expiry || approval.state === "expired";
}

export function createFamilyDualAdultApprovalSessionClient(fetcher: FamilyDualAdultApprovalFetch): FamilyDualAdultApprovalSessionClient {
  return {
    async prepare(request, confirmed) {
      requireConfirmed(confirmed, "Review the exact synthetic action and confirm before preparing it.");
      const normalizedRequest = normalizeRequest(request);
      const envelope = await approvalRequest<{ contract_version: string; approval: FamilyDualAdultApproval }>(
        familyDualAdultApprovalBasePath,
        "POST",
        { contract_version: familyDualAdultApprovalContractVersion, ...normalizedRequest, confirm_exact_action: true },
        fetcher,
      );
      const approval = await requireApprovalEnvelope(envelope);
      assertMatchesRequest(approval, normalizedRequest);
      if (approval.state !== "pending" || approval.approver_consent !== undefined) {
        throw invalidResponse("The service did not return a new pending dual-adult challenge.");
      }
      return approval;
    },
    async read(approvalID) {
      return readApprovalFromSession(fetcher, approvalID);
    },
    async approve(approvalID, deviceID, actionSHA256, confirmed) {
      requireConfirmed(confirmed, "Review the exact action digest and confirm owner approval.");
      const current = await readApprovalFromSession(fetcher, approvalID);
      requireActionActor(current, "approver", deviceID, actionSHA256);
      if (familyDualAdultApprovalExpired(current)) throw approvalError(410, "This dual-adult challenge expired. No action was authorized.");
      if (current.state !== "pending") throw approvalError(409, "This challenge is already terminal or was already approved. Reload before continuing.");
      const envelope = await approvalRequest<{ contract_version: string; approval: FamilyDualAdultApproval }>(
        approvalPath(approvalID, "approve"), "POST",
        { contract_version: familyDualAdultApprovalContractVersion, approver_device_id: deviceID, action_sha256: actionSHA256, confirm_exact_action: true }, fetcher,
      );
      const approval = await requireApprovalEnvelope(envelope);
      if (approval.id !== approvalID || approval.state !== "approved" || !approval.approver_consent ||
        approval.approver_consent.adult_id !== approval.approver_adult_id || approval.approver_consent.device_id !== approval.approver_device_id ||
        approval.approver_consent.action_sha256 !== approval.action_sha256) {
        throw invalidResponse("The service did not return owner consent for this exact action.");
      }
      return approval;
    },
    async cancel(approvalID, deviceID, actionSHA256, confirmed) {
      requireConfirmed(confirmed, "Review this challenge and confirm cancellation.");
      const current = await readApprovalFromSession(fetcher, approvalID);
      requireParticipantActor(current, deviceID, actionSHA256);
      if (familyDualAdultApprovalExpired(current)) throw approvalError(410, "This challenge has expired and cannot be cancelled as an active request.");
      if (current.state !== "pending" && current.state !== "approved") throw approvalError(409, "This challenge is already terminal and cannot be cancelled again.");
      const envelope = await approvalRequest<{ contract_version: string; approval: FamilyDualAdultApproval }>(
        approvalPath(approvalID, "cancel"), "POST",
        { contract_version: familyDualAdultApprovalContractVersion, actor_device_id: deviceID, action_sha256: actionSHA256, confirm_exact_action: true }, fetcher,
      );
      const approval = await requireApprovalEnvelope(envelope);
      if (approval.id !== approvalID || approval.state !== "cancelled") throw invalidResponse("The service did not return the cancelled challenge.");
      return approval;
    },
    async revokeConsent(approvalID, deviceID, consentID, confirmed) {
      requireConfirmed(confirmed, "Review this participant consent and confirm revocation.");
      const current = await readApprovalFromSession(fetcher, approvalID);
      const consent = consentForDevice(current, deviceID);
      if (!consent || consent.id !== consentID) throw approvalError(403, "This consent does not belong to the current participant device.");
      if (familyDualAdultApprovalExpired(current)) throw approvalError(410, "This challenge has expired. No active consent remains to revoke.");
      if (current.state !== "pending" && current.state !== "approved") throw approvalError(409, "This challenge is already terminal and cannot be revoked again.");
      const envelope = await approvalRequest<{ contract_version: string; approval: FamilyDualAdultApproval }>(
        approvalPath(approvalID, "revoke-consent"), "POST",
        { contract_version: familyDualAdultApprovalContractVersion, actor_device_id: deviceID, consent_id: consentID, confirm_exact_consent: true }, fetcher,
      );
      const approval = await requireApprovalEnvelope(envelope);
      if (approval.id !== approvalID || approval.state !== "revoked") throw invalidResponse("The service did not return the revoked challenge.");
      return approval;
    },
    async consume(approvalID, deviceID, actionSHA256, confirmed) {
      requireConfirmed(confirmed, "Review the exact approved action and confirm its one-use synthetic receipt.");
      const current = await readApprovalFromSession(fetcher, approvalID);
      requireActionActor(current, "requester", deviceID, actionSHA256);
      if (familyDualAdultApprovalExpired(current)) throw approvalError(410, "This dual-adult challenge expired. No receipt was created.");
      if (current.state !== "approved") throw approvalError(409, "Only a current, approved challenge can produce its one-use receipt.");
      const envelope = await approvalRequest<{ contract_version: string; receipt: FamilyDualAdultApprovalReceipt }>(
        approvalPath(approvalID, "consume"), "POST",
        { contract_version: familyDualAdultApprovalContractVersion, requester_device_id: deviceID, action_sha256: actionSHA256, confirm_exact_action: true }, fetcher,
      );
      const receipt = requireReceiptEnvelope(envelope, current);
      return receipt;
    },
  };
}

export function createFamilyDualAdultApprovalClient(
  requesterFetcher: FamilyDualAdultApprovalFetch,
  approverFetcher: FamilyDualAdultApprovalFetch,
): FamilyDualAdultApprovalClient {
  return {
    requester: createFamilyDualAdultApprovalSessionClient(requesterFetcher),
    approver: createFamilyDualAdultApprovalSessionClient(approverFetcher),
  };
}

export function familyDualAdultApprovalErrorMessage(error: unknown): string {
  if (!(error instanceof FamilyDualAdultApprovalHTTPError)) return "The synthetic approval service could not confirm the requested state.";
  switch (error.status) {
    case 0: return "The service could not confirm this request. No automatic retry occurred; reload the exact challenge before continuing.";
    case 401:
    case 403: return "The current participant session cannot perform this action. No identity was inferred from the selected adult or device IDs.";
    case 404: return "This challenge is unavailable to the current participant. A third participant receives no challenge details.";
    case 409: return "The challenge, source version, consent, or replay state changed. Reload and review the exact current record.";
    case 410: return "The challenge expired, was cancelled, or was revoked. No new action or receipt was accepted.";
    case 502: return "The service response did not match the exact dual-adult action. The action was blocked.";
    default: return "The synthetic approval service is unavailable or not mounted. No action was accepted.";
  }
}

function normalizeRequest(request: FamilyDualAdultApprovalRequest): FamilyDualAdultApprovalRequest {
  const normalized = {
    ...request,
    purpose: request.purpose.trim(),
    proposed_title: request.proposed_title.trim(),
    proposed_body: request.proposed_body.trim(),
  };
  if (!/^adult-synth-[A-Za-z0-9._-]{1,84}$/.test(normalized.approver_adult_id) ||
    !/^fdevice_[0-9a-f]{32}$/.test(normalized.requester_device_id) || !/^fdevice_[0-9a-f]{32}$/.test(normalized.approver_device_id) ||
    normalized.requester_device_id === normalized.approver_device_id || !/^fcomp_[0-9a-f]{32}$/.test(normalized.item_compartment_id) ||
    !/^fsyncop_[0-9a-f]{32}$/.test(normalized.operation_id) || !/^fitem_[0-9a-f]{32}$/.test(normalized.item_id) ||
    !Number.isSafeInteger(normalized.base_version) || normalized.base_version < 1 || !isSHA256(normalized.expected_content_sha256) ||
    !normalized.purpose || normalized.purpose.length > 160 || !normalized.proposed_title || normalized.proposed_title.length > 120 ||
    !normalized.proposed_body || normalized.proposed_body.length > 8000) {
    throw approvalError(400, "The proposed synthetic action has invalid IDs, version, digest, or bounded text.");
  }
  return normalized;
}

async function requireApprovalEnvelope(envelope: { contract_version: string; approval: FamilyDualAdultApproval }): Promise<FamilyDualAdultApproval> {
  if (!envelope || envelope.contract_version !== familyDualAdultApprovalContractVersion || !envelope.approval ||
    !isApprovalShape(envelope.approval) || await familyDualAdultApprovalDigest(envelope.approval) !== envelope.approval.action_sha256) {
    throw invalidResponse("The returned challenge is malformed or its action digest does not match its exact fields.");
  }
  return envelope.approval;
}

function isApprovalShape(value: FamilyDualAdultApproval): boolean {
  const expires = Date.parse(value.expires_at);
  const created = Date.parse(value.created_at);
  const approvedAt = value.approved_at === undefined ? Number.NaN : Date.parse(value.approved_at);
  const consumedAt = value.consumed_at === undefined ? Number.NaN : Date.parse(value.consumed_at);
  const cancelledAt = value.cancelled_at === undefined ? Number.NaN : Date.parse(value.cancelled_at);
  const revokedAt = value.revoked_at === undefined ? Number.NaN : Date.parse(value.revoked_at);
  return typeof value.id === "string" && /^fdualapproval_[0-9a-f]{32}$/.test(value.id) &&
    /^adult-synth-[A-Za-z0-9._-]{1,84}$/.test(value.requester_adult_id) && /^adult-synth-[A-Za-z0-9._-]{1,84}$/.test(value.approver_adult_id) &&
    value.requester_adult_id !== value.approver_adult_id && /^fdevice_[0-9a-f]{32}$/.test(value.requester_device_id) &&
    /^fdevice_[0-9a-f]{32}$/.test(value.approver_device_id) && value.requester_device_id !== value.approver_device_id &&
    /^fcomp_[0-9a-f]{32}$/.test(value.requester_compartment_id) && /^fcomp_[0-9a-f]{32}$/.test(value.approver_compartment_id) &&
    value.requester_compartment_id !== value.approver_compartment_id && /^fsyncop_[0-9a-f]{32}$/.test(value.operation_id) &&
    /^fitem_[0-9a-f]{32}$/.test(value.item_id) && Number.isSafeInteger(value.base_version) && value.base_version > 0 &&
    isSHA256(value.expected_content_sha256) && isSHA256(value.action_sha256) && typeof value.purpose === "string" && Boolean(value.purpose.trim()) &&
    typeof value.proposed_title === "string" && Boolean(value.proposed_title.trim()) && typeof value.proposed_body === "string" &&
    Boolean(value.proposed_body.trim()) && Number.isFinite(created) && Number.isFinite(expires) && expires - created === familyDualAdultApprovalLifetimeMs &&
    ["pending", "approved", "consumed", "cancelled", "revoked", "expired"].includes(value.state) &&
    isConsentFor(value.requester_consent, value, "requester") &&
    (value.approver_consent === undefined || isConsentFor(value.approver_consent, value, "approver")) &&
    ((value.state !== "pending" && value.state !== "approved" && value.state !== "consumed") || value.requester_consent.state === "confirmed") &&
    (value.state !== "pending" || value.approver_consent === undefined) &&
    ((value.state !== "approved" && value.state !== "consumed") || value.approver_consent?.state === "confirmed") &&
    (value.state !== "approved" || Number.isFinite(approvedAt)) &&
    (value.state !== "consumed" || Number.isFinite(consumedAt)) &&
    (value.state !== "cancelled" || Number.isFinite(cancelledAt)) &&
    (value.state !== "revoked" || (Number.isFinite(revokedAt) && (value.requester_consent.state === "revoked" || value.approver_consent?.state === "revoked")));
}

function isConsentFor(consent: FamilyDualAdultApprovalConsent, approval: FamilyDualAdultApproval, role: "requester" | "approver"): boolean {
  const created = Date.parse(approval.created_at);
  const expires = Date.parse(approval.expires_at);
  const confirmedAt = Date.parse(consent?.confirmed_at ?? "");
  if (!consent || !/^fdualconsent_[0-9a-f]{32}$/.test(consent.id) || !["confirmed", "revoked"].includes(consent.state) ||
    !isSHA256(consent.action_sha256) || consent.action_sha256 !== approval.action_sha256 || consent.purpose !== approval.purpose ||
    consent.expires_at !== approval.expires_at || !Number.isFinite(confirmedAt) || confirmedAt < created || confirmedAt >= expires) return false;
  return role === "requester"
    ? consent.adult_id === approval.requester_adult_id && consent.device_id === approval.requester_device_id && consent.compartment_id === approval.requester_compartment_id
    : consent.adult_id === approval.approver_adult_id && consent.device_id === approval.approver_device_id && consent.compartment_id === approval.approver_compartment_id;
}

function assertMatchesRequest(approval: FamilyDualAdultApproval, request: FamilyDualAdultApprovalRequest): void {
  if (approval.approver_adult_id !== request.approver_adult_id || approval.requester_device_id !== request.requester_device_id ||
    approval.approver_device_id !== request.approver_device_id || approval.approver_compartment_id !== request.item_compartment_id ||
    approval.operation_id !== request.operation_id || approval.item_id !== request.item_id || approval.base_version !== request.base_version ||
    approval.expected_content_sha256 !== request.expected_content_sha256 || approval.purpose !== request.purpose ||
    approval.proposed_title !== request.proposed_title || approval.proposed_body !== request.proposed_body ||
    approval.requester_consent.adult_id !== approval.requester_adult_id || approval.requester_consent.state !== "confirmed") {
    throw invalidResponse("The service challenge does not match the exact submitted action and consent scope.");
  }
}

function requireReceiptEnvelope(envelope: { contract_version: string; receipt: FamilyDualAdultApprovalReceipt }, approval: FamilyDualAdultApproval): FamilyDualAdultApprovalReceipt {
  const receipt = envelope?.receipt;
  if (envelope?.contract_version !== familyDualAdultApprovalContractVersion || !receipt ||
    receipt.contract_version !== familyDualAdultApprovalContractVersion || receipt.approval_id !== approval.id ||
    receipt.requester_adult_id !== approval.requester_adult_id || receipt.approver_adult_id !== approval.approver_adult_id ||
    receipt.requester_device_id !== approval.requester_device_id || receipt.approver_device_id !== approval.approver_device_id ||
    receipt.requester_compartment_id !== approval.requester_compartment_id || receipt.approver_compartment_id !== approval.approver_compartment_id ||
    receipt.operation_id !== approval.operation_id || receipt.item_id !== approval.item_id || receipt.base_version !== approval.base_version ||
    receipt.action_sha256 !== approval.action_sha256 || !Number.isFinite(Date.parse(receipt.consumed_at))) {
    throw invalidResponse("The returned one-use receipt does not match this exact approved action.");
  }
  return receipt;
}

function requireActionActor(approval: FamilyDualAdultApproval, role: "requester" | "approver", deviceID: string, digest: string): void {
  const expectedDevice = role === "requester" ? approval.requester_device_id : approval.approver_device_id;
  if (deviceID !== expectedDevice || digest !== approval.action_sha256) throw approvalError(403, "The participant device or action digest does not match this exact challenge.");
}

function requireParticipantActor(approval: FamilyDualAdultApproval, deviceID: string, digest: string): void {
  if ((deviceID !== approval.requester_device_id && deviceID !== approval.approver_device_id) || digest !== approval.action_sha256) {
    throw approvalError(403, "The participant device or action digest does not match this exact challenge.");
  }
}

function consentForDevice(approval: FamilyDualAdultApproval, deviceID: string): FamilyDualAdultApprovalConsent | undefined {
  if (deviceID === approval.requester_device_id) return approval.requester_consent;
  if (deviceID === approval.approver_device_id) return approval.approver_consent;
  return undefined;
}

function approvalPath(approvalID: string, action: string): string {
  return `${familyDualAdultApprovalBasePath}/${encodeURIComponent(requireApprovalID(approvalID))}/${action}`;
}

async function readApprovalFromSession(fetcher: FamilyDualAdultApprovalFetch, approvalID: string): Promise<FamilyDualAdultApproval> {
  const path = `${familyDualAdultApprovalBasePath}/${encodeURIComponent(requireApprovalID(approvalID))}`;
  const envelope = await approvalRequest<{ contract_version: string; approval: FamilyDualAdultApproval }>(path, "GET", undefined, fetcher);
  const approval = await requireApprovalEnvelope(envelope);
  if (approval.id !== approvalID) throw invalidResponse("The service returned a different challenge.");
  return approval;
}

function requireApprovalID(value: string): string {
  if (!/^fdualapproval_[0-9a-f]{32}$/.test(value)) throw approvalError(400, "The approval ID is invalid.");
  return value;
}

function requireConfirmed(confirmed: boolean, message: string): void {
  if (!confirmed) throw approvalError(400, message);
}

function isSHA256(value: unknown): value is string {
  return typeof value === "string" && /^[0-9a-f]{64}$/.test(value);
}

async function approvalRequest<T>(path: string, method: string, payload: unknown | undefined, fetcher: FamilyDualAdultApprovalFetch): Promise<T> {
  let response: Response;
  try {
    response = await fetcher(path, {
      method,
      credentials: "same-origin",
      cache: "no-store",
      ...(payload === undefined ? {} : { headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload) }),
    });
  } catch {
    throw approvalError(0, "The service request failed before its result could be confirmed.");
  }
  if (!response.ok) throw approvalError(response.status, "The service rejected or could not complete this exact request.");
  try {
    return await response.json() as T;
  } catch {
    throw invalidResponse("The service returned an unreadable response.");
  }
}

function approvalError(status: number, message: string): FamilyDualAdultApprovalHTTPError {
  return new FamilyDualAdultApprovalHTTPError(status, message);
}

function invalidResponse(message: string): FamilyDualAdultApprovalHTTPError {
  return approvalError(502, message);
}
