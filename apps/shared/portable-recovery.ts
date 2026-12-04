import {
  createOwnerWebAuthnCredential,
  getOwnerWebAuthnCredential,
  isSerializedOwnerWebAuthnCredential,
  serializeOwnerWebAuthnCredential,
  type SerializedOwnerWebAuthnCredential,
} from "./ownerWebAuthn";

export const portableRecoveryArchiveMime = "application/vnd.bhg.portable-recovery";
export const portableRecoveryArchiveLimitBytes = 32 * 1024 * 1024;
export const portableRecoveryUploadLimitBytes = portableRecoveryArchiveLimitBytes;

type WebAuthnRequestOptionsJSON = Omit<PublicKeyCredentialRequestOptions, "challenge" | "allowCredentials"> & {
  challenge: string;
  allowCredentials?: Array<Omit<PublicKeyCredentialDescriptor, "id"> & { id: string }>;
};

type WebAuthnCreationOptionsJSON = Omit<PublicKeyCredentialCreationOptions, "challenge" | "user" | "excludeCredentials"> & {
  challenge: string;
  user: Omit<PublicKeyCredentialUserEntity, "id"> & { id: string };
  excludeCredentials?: Array<Omit<PublicKeyCredentialDescriptor, "id"> & { id: string }>;
};

export type PortableArchiveMetadata = {
  id: string;
  created_at: string;
  archive_size_bytes: number;
  archive_sha256: string;
  snapshot_size_bytes: number;
  snapshot_sha256: string;
  engine_version: string;
  checkpoint_sequence: number;
  checkpoint_sha256: string;
  source_vault_sha256: string;
  freshness_status: string;
  owner_action_required: boolean;
  owner_confirmation_required: boolean;
};

export type PortableLocalRestorePreview = {
  quarantine_id: string;
  backup: { id: string; created_at: string; size_bytes: number; sha256: string; engine_version: string };
  quarantined_at: string;
  state: string;
  database_integrity: string;
  schema_version: number;
  store_revision: number;
  item_count: number;
  deletion_checkpoint_status: string;
  activation_allowed: boolean;
  restored: boolean;
  synthetic_only: boolean;
  blockers: string[];
};

export type PortableRestorePreview = {
  archive: PortableArchiveMetadata;
  preview: PortableLocalRestorePreview | null;
  state: "quarantined" | "stale";
  older_archives_status: string;
  fresh_export_required: boolean;
  activation_allowed: false;
  blockers: string[];
};

export type PortableFirstRunStorageStatus = {
  state: "no_vault" | "initialized" | "unavailable";
  owner_session_required: true;
  activation_allowed: false;
};

export type PortableArchivePreflight = {
  archive: PortableArchiveMetadata;
  state: "ephemeral-read-only-preflight";
  database_integrity: string;
  engine_version: string;
  schema_version: number;
  store_revision: number;
  item_count: number;
  content_classification: string;
  deletion_checkpoint_status: string;
  candidate_persisted: false;
  activation_allowed: false;
  blockers: string[];
};

export type PortableOwnerBootstrapStatus = {
  verification: { available: boolean; enrolled: boolean; rp_id?: string };
  session: { verified: boolean; expires_at?: string };
};

export type PortableRestoreCandidate = {
  candidate_id: string;
  role: "quarantined-unactivated" | "displaced-retained" | "legacy-unknown";
  database_sha256: string;
  database_size_bytes: number;
  key_envelope_sha256: string;
  key_envelope_size_bytes: number;
  quarantine_database_present: boolean;
  quarantine_database_sha256: string;
  quarantine_database_size_bytes: number;
  quarantine_key_present: boolean;
  quarantine_key_sha256: string;
  quarantine_key_size_bytes: number;
  can_discard: boolean;
  discard_blockers: string[];
};

export type PortableRestoreCandidateInventory = {
  complete: true;
  candidates: PortableRestoreCandidate[];
};

export type PortableRestoreCandidateDiscardResult = {
  candidate_id: string;
  database_sha256: string;
  quarantine_key_sha256?: string;
  removed: true;
  readback_verified: true;
  active_vault_changed: false;
  secure_erasure: false;
  external_archives_affected: false;
  remaining_candidate_count: number;
};

export type PortableRestoreOwnerReview = {
  candidate_id: string;
  vault_id: string;
  snapshot_sha256: string;
  prior_vault_sha256: string;
  prior_vault_size_bytes: number;
  candidate_size_bytes: number;
  checkpoint_sequence: number;
  checkpoint_sha256: string;
  retention_policy_id: string;
  retention_policy_version: number;
  retention_choice: string;
  retention_policy_sha256: string;
  action_sha256: string;
  activation_allowed: false;
  reviewed_at: string;
};

export type PreparedPortableRestoreOwnerAction = {
  review: PortableRestoreOwnerReview;
  transaction_id: string;
  approval_id: string;
  owner_approval: PortableOwnerActionOptions;
};

export type PortableRestoreActivation = {
  state: string;
  vault_id: string;
  candidate_id: string;
  snapshot_sha256: string;
  fresh_export_required: boolean;
  older_archives_invalidated: boolean;
  older_archives_status: string;
  retention_choice: string;
  retention_policy_sha256: string;
  displaced_generation_retained: boolean;
  activation_available_in_product: boolean;
};

export type PortableRestoreOwnerActionResult = {
  transaction_id: string;
  approval_id: string;
  activation: PortableRestoreActivation;
};

export type PortableRestoreOwnerActionStatus = {
  candidate_id: string;
  transaction_id: string;
  approval_id: string;
  state: string;
  action_sha256?: string;
  active_vault_sha256?: string;
  activation?: PortableRestoreActivation;
};

export type PortableArchiveExport = {
  metadata: PortableArchiveMetadata;
  recoveryKey: string;
  archive: Blob;
};

export type PortableOwnerActionOptions = {
  ceremony_id: string;
  action: {
    action_id: string;
    operation: string;
    account_identity: string;
    payload_sha256: string;
    evidence_sha256: string;
    policy_id: string;
    policy_version: number;
  };
  action_sha256: string;
  options: { publicKey: WebAuthnRequestOptionsJSON };
  payload?: unknown;
  evidence?: unknown;
  expires_at: string;
};

export type PreparedPortableArchiveExport = {
  archive: PortableArchiveMetadata;
  owner_approval: PortableOwnerActionOptions;
};

export type PortableArchiveDeliveryVerification = {
  archive: PortableArchiveMetadata;
  verification_token: string;
  expires_at: string;
};

export async function preparePortableArchiveExport(): Promise<PreparedPortableArchiveExport> {
  const response = await fetch("/api/v1/storage/portable-archives", {
    method: "POST",
    credentials: "same-origin",
    headers: { Accept: "application/json", "Content-Type": "application/json" },
    body: JSON.stringify({
      confirm_synthetic_only: true,
      confirm_portable_export: true,
      confirm_external_copy_limitation: true,
    }),
    cache: "no-store",
  });
  if (!response.ok) throw await responseError(response, "Portable recovery export failed.");
  const result = await response.json() as unknown;
  if (!isPreparedPortableArchiveExport(result)) {
    throw new Error("BHG returned an incomplete archive binding or owner approval. No recovery key or archive was released.");
  }
  return result;
}

// Call directly from the explicit owner approval button so the authenticator
// prompt starts during the user's gesture. Never retry after sending assertion.
export async function releasePortableArchiveExport(
  prepared: PreparedPortableArchiveExport,
): Promise<PortableArchiveExport> {
  if (!isPreparedPortableArchiveExport(prepared)) {
    throw new Error("Prepare and review the exact archive binding before owner approval.");
  }
  const options = prepareRequestOptions(prepared.owner_approval.options.publicKey);
  const assertion: SerializedOwnerWebAuthnCredential = await getOwnerWebAuthnCredential(navigator.credentials, options);
  if (!isSerializedOwnerWebAuthnCredential(assertion)) {
    throw new Error("Windows returned no supported owner assertion. No archive or key was requested.");
  }
  const path = `/api/v1/storage/portable-archives/${encodeURIComponent(prepared.archive.id)}/release`;
  let response: Response;
  try {
    response = await fetch(path, {
      method: "POST",
      credentials: "same-origin",
      headers: { Accept: portableRecoveryArchiveMime, "Content-Type": "application/json" },
      body: JSON.stringify({ ceremony_id: prepared.owner_approval.ceremony_id, assertion }),
      cache: "no-store",
    });
  } catch {
    throw new PortableArchiveReleaseUncertainError(
      "The owner assertion was sent, but the release response did not arrive. BHG may have consumed this approval. Do not retry it; prepare a fresh export and key.",
    );
  }
  if (response.status !== 201) {
    const detail = await responseError(response, "BHG did not return a usable portable archive.");
    throw new PortableArchiveReleaseUncertainError(
      `${detail.message} The one-time approval may be consumed. Do not retry it; prepare a fresh export and key.`,
    );
  }
  try {
    if (response.headers.get("Content-Type")?.split(";")[0].trim() !== portableRecoveryArchiveMime) {
      throw new Error("BHG returned the wrong archive media type.");
    }
  const recoveryKey = response.headers.get("X-BHG-Recovery-Key-Once") ?? "";
  const encodedMetadata = response.headers.get("X-BHG-Portable-Metadata") ?? "";
  const metadata = decodePortableArchiveMetadata(encodedMetadata);
  if (!/^[0-9a-f]{64}$/u.test(recoveryKey) || !isPortableArchiveMetadata(metadata)) {
      throw new Error("BHG did not return a valid one-time recovery key and archive identity.");
    }
    const bytes = await response.arrayBuffer();
    if (bytes.byteLength !== metadata.archive_size_bytes || bytes.byteLength > portableRecoveryArchiveLimitBytes) {
      throw new Error("The delivered archive size does not match its metadata.");
    }
    const digest = await crypto.subtle.digest("SHA-256", bytes);
    if (toHex(new Uint8Array(digest)) !== metadata.archive_sha256 ||
        !samePortableArchiveMetadata(metadata, prepared.archive)) {
      throw new Error("The delivered archive does not match the owner-reviewed binding.");
    }
    return { metadata, recoveryKey, archive: new Blob([bytes], { type: portableRecoveryArchiveMime }) };
  } catch (cause) {
    const detail = cause instanceof Error ? cause.message : "BHG returned invalid archive data.";
    throw new PortableArchiveReleaseUncertainError(
      `${detail} The approval may already be consumed. Do not retry it; prepare a fresh export and key.`,
    );
  }
}

export class PortableArchiveReleaseUncertainError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "PortableArchiveReleaseUncertainError";
  }
}

export async function verifyPortableArchiveDelivery(
  metadata: PortableArchiveMetadata,
  file: File,
  recoveryKey: string,
): Promise<PortableArchiveDeliveryVerification> {
  if (!isPortableArchiveMetadata(metadata) || !metadata.owner_confirmation_required ||
      metadata.freshness_status !== "awaiting-owner-confirmation") {
    throw new Error("BHG has no pending owner-confirmed archive delivery for this archive.");
  }
  if (!(file instanceof Blob) || file.size !== metadata.archive_size_bytes || file.size <= 0 ||
      file.size > portableRecoveryUploadLimitBytes) {
    throw new Error("Choose the exact saved archive within the 32 MiB archive limit.");
  }
  if (!/^[0-9a-fA-F]{64}$/u.test(recoveryKey)) {
    throw new Error("Re-enter the 64-character recovery key saved separately from this archive.");
  }
  const digest = await crypto.subtle.digest("SHA-256", await file.arrayBuffer());
  if (toHex(new Uint8Array(digest)) !== metadata.archive_sha256) {
    throw new Error("The selected file does not match this pending archive.");
  }
  const response = await fetch(`/api/v1/storage/portable-archives/${metadata.id}/verify-delivery`, {
    method: "POST",
    credentials: "same-origin",
    headers: {
      Accept: "application/json",
      "Content-Type": portableRecoveryArchiveMime,
      "X-BHG-Recovery-Key": recoveryKey,
      "X-BHG-Synthetic-Only": "true",
    },
    body: file,
    cache: "no-store",
  });
  if (!response.ok) throw await responseError(response, "BHG could not authenticate this saved archive and key.");
  const result = await response.json() as unknown;
  if (!isPortableArchiveDeliveryVerification(result) || !samePortableArchiveMetadata(result.archive, metadata) ||
      Date.parse(result.expires_at) <= Date.now()) {
    throw new Error("BHG returned incomplete proof for this saved archive and key.");
  }
  return result;
}

export class PortableArchiveConfirmationUncertainError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "PortableArchiveConfirmationUncertainError";
  }
}

export async function confirmPortableArchiveDelivery(metadata: PortableArchiveMetadata, verificationToken: string): Promise<void> {
  if (!isPortableArchiveMetadata(metadata) || !metadata.owner_confirmation_required) {
    throw new Error("BHG has no pending owner-confirmed archive delivery for this archive.");
  }
  if (!/^[0-9a-f]{64}$/u.test(verificationToken)) {
    throw new Error("Verify the saved archive and key before confirming this recovery pair.");
  }
  let response: Response;
  try {
    response = await fetch(`/api/v1/storage/portable-archives/${metadata.id}/confirm-delivery`, {
      method: "POST",
      credentials: "same-origin",
      headers: { Accept: "application/json", "Content-Type": "application/json" },
      body: JSON.stringify({
        archive_sha256: metadata.archive_sha256,
        confirm_saved_archive_and_key: true,
        verification_token: verificationToken,
      }),
      cache: "no-store",
    });
  } catch {
    throw new PortableArchiveConfirmationUncertainError("The connection ended before BHG confirmed the result.");
  }
  if (!response.ok) {
    const error = await responseError(response, "BHG could not confirm this archive delivery.");
    if (response.status >= 500 || response.status === 408 || response.status === 429) {
      throw new PortableArchiveConfirmationUncertainError(error.message);
    }
    throw error;
  }
  if (response.status !== 204) {
    throw new PortableArchiveConfirmationUncertainError("BHG returned an unexpected archive confirmation response.");
  }
}

export async function requestPortableRestorePreview(file: File, recoveryKey: string): Promise<PortableRestorePreview> {
  if (!(file instanceof Blob) || file.size <= 0 || file.size > portableRecoveryUploadLimitBytes) {
    throw new Error("Choose a non-empty portable archive no larger than the 32 MiB archive limit.");
  }
  if (!/^[0-9a-fA-F]{64}$/u.test(recoveryKey)) {
    throw new Error("Enter the 64-character recovery key for this archive.");
  }
  const response = await fetch("/api/v1/storage/portable-restore/preview", {
    method: "POST",
    credentials: "same-origin",
    headers: {
      Accept: "application/json",
      "Content-Type": portableRecoveryArchiveMime,
      "X-BHG-Recovery-Key": recoveryKey,
      "X-BHG-Synthetic-Only": "true",
    },
    body: file,
    cache: "no-store",
  });
  if (!response.ok) throw await responseError(response, "Portable restore preview failed.");
  const result = await response.json() as unknown;
  if (!isPortableRestorePreview(result)) throw new Error("BHG returned incomplete quarantine evidence. No data was activated.");
  return result;
}

export async function loadPortableFirstRunStorageStatus(): Promise<PortableFirstRunStorageStatus> {
  const response = await fetch("/api/v1/storage/first-run/status", {
    method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store",
  });
  if (!response.ok) throw await responseError(response, "BHG could not read first-run storage status.");
  const result = await response.json() as unknown;
  if (!isPortableFirstRunStorageStatus(result)) throw new Error("BHG returned invalid first-run storage status.");
  return result;
}

export async function requestNoVaultPortableArchivePreflight(file: File, recoveryKey: string): Promise<PortableArchivePreflight> {
  if (!(file instanceof Blob) || file.size <= 0 || file.size > portableRecoveryUploadLimitBytes) {
    throw new Error("Choose a non-empty portable archive no larger than the 32 MiB archive limit.");
  }
  if (!/^[0-9a-fA-F]{64}$/u.test(recoveryKey)) throw new Error("Enter the 64-character recovery key for this archive.");
  const response = await fetch("/api/v1/storage/first-run/portable-preflight", {
    method: "POST",
    credentials: "same-origin",
    headers: {
      Accept: "application/json",
      "Content-Type": portableRecoveryArchiveMime,
      "X-BHG-Recovery-Key": recoveryKey,
      "X-BHG-Owner-Started": "true",
    },
    body: file,
    cache: "no-store",
  });
  if (!response.ok) throw await responseError(response, "BHG could not inspect this archive.");
  const result = await response.json() as unknown;
  if (!isPortableArchivePreflight(result)) throw new Error("BHG returned incomplete read-only preflight evidence.");
  return result;
}

export async function initializeNewEmptyVault(): Promise<PortableFirstRunStorageStatus> {
  const response = await fetch("/api/v1/storage/first-run/initialize-empty", {
    method: "POST",
    credentials: "same-origin",
    headers: { Accept: "application/json", "Content-Type": "application/json", "X-BHG-Owner-Started": "true" },
    body: JSON.stringify({ confirmation: "INITIALIZE NEW EMPTY VAULT" }),
    cache: "no-store",
  });
  if (!response.ok) throw await responseError(response, "BHG could not initialize a new empty vault.");
  const result = await response.json() as unknown;
  if (!isPortableFirstRunStorageStatus(result) || result.state !== "initialized") {
    throw new Error("BHG did not confirm the new empty vault state.");
  }
  return result;
}

export async function loadPortableOwnerBootstrapStatus(): Promise<PortableOwnerBootstrapStatus> {
  const [verificationResponse, sessionResponse] = await Promise.all([
    fetch("/api/v1/owner-verification/status", {
      method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store",
    }),
    fetch("/api/v1/owner-session/status", {
      method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store",
    }),
  ]);
  if (!verificationResponse.ok) throw await responseError(verificationResponse, "BHG could not read owner verification status.");
  if (!sessionResponse.ok) throw await responseError(sessionResponse, "BHG could not read owner session status.");
  const verification = await verificationResponse.json() as unknown;
  const session = await sessionResponse.json() as unknown;
  if (!isPortableOwnerVerificationStatus(verification) || !verification.available || !isPortableOwnerSessionStatus(session)) {
    throw new Error("BHG owner verification is unavailable. First-run storage actions remain locked.");
  }
  return {
    verification: { available: verification.available, enrolled: verification.enrolled, rp_id: verification.rp_id },
    session: { verified: session.verified, expires_at: session.expires_at },
  };
}

export async function enrollPortableFirstRunOwner(): Promise<void> {
  if (!window.PublicKeyCredential || !navigator.credentials || typeof navigator.credentials.create !== "function") {
    throw new Error("This packaged browser does not expose Windows owner verification.");
  }
  const optionsResponse = await fetch("/api/v1/owner-verification/enrollment/options", {
    method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json" },
    body: "{}", cache: "no-store",
  });
  if (!optionsResponse.ok) throw await responseError(optionsResponse, "BHG could not prepare owner enrollment.");
  const options = await optionsResponse.json() as unknown;
  if (!isOwnerCreationOptions(options)) throw new Error("BHG returned an invalid owner enrollment challenge.");
  const credential = await createOwnerWebAuthnCredential(navigator.credentials, prepareCreationOptions(options.options.publicKey));
  const completeResponse = await fetch("/api/v1/owner-verification/enrollment/complete", {
    method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json" },
    body: JSON.stringify({ ceremony_id: options.ceremony_id, credential }), cache: "no-store",
  });
  if (!completeResponse.ok) throw await responseError(completeResponse, "BHG did not accept owner enrollment.");
  const completed = await completeResponse.json() as unknown;
  if (!isPortableOwnerVerificationStatus(completed) || !completed.enrolled) {
    throw new Error("BHG did not confirm the enrolled owner credential.");
  }
}

export async function establishPortableFirstRunOwnerSession(): Promise<PortableOwnerBootstrapStatus["session"]> {
  if (!window.PublicKeyCredential || !navigator.credentials || typeof navigator.credentials.get !== "function") {
    throw new Error("This packaged browser does not expose Windows owner verification.");
  }
  const optionsResponse = await fetch("/api/v1/owner-session/options", {
    method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json" },
    body: "{}", cache: "no-store",
  });
  if (!optionsResponse.ok) throw await responseError(optionsResponse, "BHG could not prepare an owner session.");
  const options = await optionsResponse.json() as unknown;
  if (!isOwnerAssertionOptions(options)) throw new Error("BHG returned an invalid owner-session challenge.");
  const credential = await getOwnerWebAuthnCredential(navigator.credentials, prepareRequestOptions(options.options.publicKey));
  const completeResponse = await fetch("/api/v1/owner-session/complete", {
    method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json" },
    body: JSON.stringify({ ceremony_id: options.ceremony_id, assertion: serializeOwnerWebAuthnCredential(credential) }), cache: "no-store",
  });
  if (!completeResponse.ok) throw await responseError(completeResponse, "BHG did not establish the owner session.");
  const session = await completeResponse.json() as unknown;
  if (!isPortableOwnerSessionStatus(session) || !session.verified) throw new Error("BHG did not confirm the owner session.");
  return { verified: session.verified, expires_at: session.expires_at };
}

export async function requestPortableRestoreCandidateInventory(): Promise<PortableRestoreCandidateInventory> {
  const response = await fetch("/api/v1/storage/portable-restore/candidates", {
    method: "GET",
    credentials: "same-origin",
    headers: { Accept: "application/json" },
    cache: "no-store",
  });
  if (!response.ok) throw await responseError(response, "Portable restore candidate inventory failed.");
  const result = await response.json() as unknown;
  if (!isPortableRestoreCandidateInventory(result)) {
    throw new Error("BHG returned an incomplete quarantine inventory. No candidate action was taken.");
  }
  return result;
}

export class PortableRestoreCandidateDiscardUncertainError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "PortableRestoreCandidateDiscardUncertainError";
  }
}

// This one-shot request deletes only the selected BHG-managed candidate
// copies. If the response is lost, read the inventory before taking another
// action; never repeat the destructive POST automatically.
export async function discardPortableRestoreCandidate(
  candidate: PortableRestoreCandidate,
  typedCandidateID: string,
): Promise<PortableRestoreCandidateDiscardResult> {
  if (!isPortableRestoreCandidate(candidate) || !candidate.can_discard || typedCandidateID !== candidate.candidate_id) {
    throw new Error("Select an unactivated candidate and enter its exact ID before discarding BHG-managed copies.");
  }
  const path = `/api/v1/storage/portable-restore/${encodeURIComponent(candidate.candidate_id)}/discard`;
  let response: Response;
  try {
    response = await fetch(path, {
      method: "POST",
      credentials: "same-origin",
      headers: { Accept: "application/json", "Content-Type": "application/json" },
      body: JSON.stringify({
        candidate_id: candidate.candidate_id,
        database_sha256: candidate.database_sha256,
        quarantine_key_sha256: candidate.quarantine_key_sha256,
        confirmation: `DISCARD ${candidate.candidate_id}`,
        confirm_bhg_managed_copies_only: true,
        confirm_active_vault_unchanged: true,
        confirm_no_secure_erasure: true,
        confirm_external_archives_unaffected: true,
      }),
      cache: "no-store",
    });
  } catch {
    throw new PortableRestoreCandidateDiscardUncertainError(
      "The discard request was sent, but its response did not arrive. Do not repeat it; refresh the exact quarantine inventory first.",
    );
  }
  if (!response.ok) {
    const error = await responseError(response, "BHG could not verify this exact candidate discard.");
    throw new PortableRestoreCandidateDiscardUncertainError(
      `${error.message} Refresh the exact quarantine inventory before any further action.`,
    );
  }
  const envelope = await response.json() as unknown;
  if (!isPortableRestoreCandidateDiscardEnvelope(envelope, candidate)) {
    throw new PortableRestoreCandidateDiscardUncertainError(
      "BHG returned no exact readback receipt. Do not repeat the discard; refresh the exact quarantine inventory.",
    );
  }
  return envelope.result;
}

export async function preparePortableRestoreOwnerAction(
  candidateID: string,
): Promise<PreparedPortableRestoreOwnerAction> {
  if (!/^[0-9a-f]{32}$/u.test(candidateID)) {
    throw new Error("Choose the exact authenticated quarantine candidate.");
  }
  const response = await fetch(`/api/v1/storage/portable-restore/${candidateID}/review`, {
    method: "POST",
    credentials: "same-origin",
    headers: { Accept: "application/json", "Content-Type": "application/json" },
    body: JSON.stringify({
      confirm_exact_restore: true,
      retention_choice: "keep-displaced-encrypted-generation",
    }),
    cache: "no-store",
  });
  if (!response.ok) throw await responseError(response, "BHG could not prepare an exact restore owner review.");
  const result = await response.json() as unknown;
  if (!isPreparedPortableRestoreOwnerAction(result, candidateID)) {
    throw new Error("BHG returned an incomplete restore review or owner challenge. No vault was changed.");
  }
  return result;
}

export class PortableRestoreActivationUncertainError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "PortableRestoreActivationUncertainError";
  }
}

// Call directly from the explicit restore button. Never retry an assertion
// after sending it; an unknown response requires exact transaction readback.
export async function activatePortableRestoreOwnerAction(
  prepared: PreparedPortableRestoreOwnerAction,
): Promise<PortableRestoreOwnerActionResult> {
  if (!isPreparedPortableRestoreOwnerAction(prepared, prepared.review.candidate_id)) {
    throw new Error("Prepare and review the exact restore action before owner verification.");
  }
  const options = prepareRequestOptions(prepared.owner_approval.options.publicKey);
  const assertion: SerializedOwnerWebAuthnCredential = await getOwnerWebAuthnCredential(navigator.credentials, options);
  if (!isSerializedOwnerWebAuthnCredential(assertion)) {
    throw new Error("Windows returned no supported owner assertion. No restore was requested.");
  }
  let response: Response;
  try {
    response = await fetch(`/api/v1/storage/portable-restore/${prepared.review.candidate_id}/activate`, {
      method: "POST",
      credentials: "same-origin",
      headers: { Accept: "application/json", "Content-Type": "application/json" },
      body: JSON.stringify({ ceremony_id: prepared.owner_approval.ceremony_id, assertion }),
      cache: "no-store",
    });
  } catch {
    throw new PortableRestoreActivationUncertainError(
      `The assertion was sent for transaction ${prepared.transaction_id}, but its outcome could not be read. Do not retry this challenge; reconcile this exact transaction.`,
    );
  }
  if (!response.ok) {
    let unknownOutcome = false;
    try {
      const body = await response.clone().json() as { outcome?: unknown; transaction_id?: unknown };
      unknownOutcome = body.outcome === "unknown" && body.transaction_id === prepared.transaction_id;
    } catch {
      // The normal response error below retains the service's exact message.
    }
    const detail = await responseError(response, "BHG could not activate the reviewed restore.");
    if (unknownOutcome || response.status >= 500 || response.status === 408 || response.status === 429) {
      throw new PortableRestoreActivationUncertainError(
        `${detail.message} The owner action may be spent. Do not retry it; reconcile transaction ${prepared.transaction_id}.`,
      );
    }
    throw detail;
  }
  const result = await response.json() as unknown;
  if (!isPortableRestoreOwnerActionResult(result) || result.transaction_id !== prepared.transaction_id ||
      result.approval_id !== prepared.approval_id || result.activation.candidate_id !== prepared.review.candidate_id ||
      result.activation.snapshot_sha256 !== prepared.review.snapshot_sha256 ||
      result.activation.retention_choice !== prepared.review.retention_choice ||
      result.activation.retention_policy_sha256 !== prepared.review.retention_policy_sha256 ||
      !result.activation.displaced_generation_retained || !result.activation.fresh_export_required) {
    throw new PortableRestoreActivationUncertainError(
      `BHG returned incomplete restore state for transaction ${prepared.transaction_id}. Reconcile this exact transaction before another action.`,
    );
  }
  return result;
}

export async function readPortableRestoreOwnerActionStatus(
  prepared: PreparedPortableRestoreOwnerAction,
): Promise<PortableRestoreOwnerActionStatus> {
  const response = await fetch("/api/v1/storage/portable-restore/status", {
    method: "POST",
    credentials: "same-origin",
    headers: { Accept: "application/json", "Content-Type": "application/json" },
    body: JSON.stringify(portableRestoreStatusBody(prepared)),
    cache: "no-store",
  });
  if (!response.ok) throw await responseError(response, "BHG could not read the exact restore transaction status.");
  const result = await response.json() as unknown;
  if (!isPortableRestoreOwnerActionStatus(result, prepared)) {
    throw new Error("BHG returned incomplete status for the exact restore transaction.");
  }
  return result;
}

export async function reconcilePortableRestoreOwnerAction(
  prepared: PreparedPortableRestoreOwnerAction,
): Promise<PortableRestoreOwnerActionStatus> {
  const response = await fetch("/api/v1/storage/portable-restore/reconcile", {
    method: "POST",
    credentials: "same-origin",
    headers: { Accept: "application/json", "Content-Type": "application/json" },
    body: JSON.stringify({ ...portableRestoreStatusBody(prepared), confirm_continue_exact_transaction: true }),
    cache: "no-store",
  });
  if (!response.ok) throw await responseError(response, "BHG could not reconcile the exact restore transaction.");
  const result = await response.json() as unknown;
  if (!isPortableRestoreOwnerActionStatus(result, prepared) || result.state !== "committed" || !result.activation) {
    throw new Error("BHG returned incomplete status after exact transaction reconciliation.");
  }
  return result;
}

function portableRestoreStatusBody(prepared: PreparedPortableRestoreOwnerAction) {
  return {
    candidate_id: prepared.review.candidate_id,
    transaction_id: prepared.transaction_id,
    approval_id: prepared.approval_id,
    retention_choice: prepared.review.retention_choice,
  };
}

export function isPortableArchiveMetadata(value: unknown): value is PortableArchiveMetadata {
  if (!value || typeof value !== "object" || Array.isArray(value) || !hasExactKeys(value, [
    "id", "created_at", "archive_size_bytes", "archive_sha256", "snapshot_size_bytes", "snapshot_sha256",
    "engine_version", "checkpoint_sequence", "checkpoint_sha256", "source_vault_sha256", "freshness_status",
    "owner_action_required", "owner_confirmation_required",
  ])) return false;
  const metadata = value as Partial<PortableArchiveMetadata>;
  return typeof metadata.id === "string" && /^[0-9a-f]{32}$/u.test(metadata.id) &&
    typeof metadata.created_at === "string" && Number.isFinite(Date.parse(metadata.created_at)) &&
    Number.isSafeInteger(metadata.archive_size_bytes) && Number(metadata.archive_size_bytes) > 0 &&
    typeof metadata.archive_sha256 === "string" && /^[0-9a-f]{64}$/u.test(metadata.archive_sha256) &&
    Number.isSafeInteger(metadata.snapshot_size_bytes) && Number(metadata.snapshot_size_bytes) > 0 && Number(metadata.snapshot_size_bytes) <= 128 * 1024 * 1024 &&
    typeof metadata.snapshot_sha256 === "string" && /^[0-9a-f]{64}$/u.test(metadata.snapshot_sha256) &&
    typeof metadata.engine_version === "string" && Boolean(metadata.engine_version.trim()) && metadata.engine_version.length <= 128 &&
    Number.isSafeInteger(metadata.checkpoint_sequence) && Number(metadata.checkpoint_sequence) > 0 &&
    typeof metadata.checkpoint_sha256 === "string" && /^[0-9a-f]{64}$/u.test(metadata.checkpoint_sha256) &&
    typeof metadata.source_vault_sha256 === "string" && /^[0-9a-f]{64}$/u.test(metadata.source_vault_sha256) &&
    typeof metadata.freshness_status === "string" && Boolean(metadata.freshness_status.trim()) &&
    typeof metadata.owner_action_required === "boolean" && typeof metadata.owner_confirmation_required === "boolean" &&
    (metadata.owner_confirmation_required ? metadata.freshness_status === "awaiting-owner-confirmation" : metadata.freshness_status !== "awaiting-owner-confirmation");
}

function isPortableFirstRunStorageStatus(value: unknown): value is PortableFirstRunStorageStatus {
  if (!value || typeof value !== "object" || Array.isArray(value) || !hasExactKeys(value, [
    "state", "owner_session_required", "activation_allowed",
  ])) return false;
  const status = value as Partial<PortableFirstRunStorageStatus>;
  return (status.state === "no_vault" || status.state === "initialized" || status.state === "unavailable") &&
    status.owner_session_required === true && status.activation_allowed === false;
}

function isPortableArchivePreflight(value: unknown): value is PortableArchivePreflight {
  if (!value || typeof value !== "object" || Array.isArray(value) || !hasExactKeys(value, [
    "archive", "state", "database_integrity", "engine_version", "schema_version", "store_revision", "item_count",
    "content_classification", "deletion_checkpoint_status", "candidate_persisted", "activation_allowed", "blockers",
  ])) return false;
  const preflight = value as Partial<PortableArchivePreflight>;
  return isPortableArchiveMetadata(preflight.archive) && preflight.state === "ephemeral-read-only-preflight" &&
    preflight.database_integrity === "verified-read-only" && typeof preflight.engine_version === "string" &&
    preflight.engine_version.trim().length > 0 && preflight.engine_version.length <= 128 &&
    Number.isSafeInteger(preflight.schema_version) && Number(preflight.schema_version) > 0 &&
    Number.isSafeInteger(preflight.store_revision) && Number(preflight.store_revision) >= 0 &&
    Number.isSafeInteger(preflight.item_count) && Number(preflight.item_count) >= 0 &&
    typeof preflight.content_classification === "string" && preflight.content_classification.trim().length > 0 &&
    preflight.content_classification.length <= 128 && typeof preflight.deletion_checkpoint_status === "string" &&
    preflight.deletion_checkpoint_status.trim().length > 0 && preflight.deletion_checkpoint_status.length <= 128 &&
    preflight.candidate_persisted === false && preflight.activation_allowed === false && Array.isArray(preflight.blockers) &&
    preflight.blockers.length > 0 && preflight.blockers.length <= 32 &&
    preflight.blockers.every((blocker) => typeof blocker === "string" && blocker.trim().length > 0 && blocker.length <= 512);
}

function isPortableOwnerVerificationStatus(value: unknown): value is { available: boolean; enrolled: boolean; rp_id?: string } {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const status = value as { available?: unknown; enrolled?: unknown; rp_id?: unknown };
  return typeof status.available === "boolean" && typeof status.enrolled === "boolean" &&
    (status.rp_id === undefined || typeof status.rp_id === "string");
}

function isPortableOwnerSessionStatus(value: unknown): value is { verified: boolean; expires_at?: string } {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const status = value as { verified?: unknown; expires_at?: unknown };
  return typeof status.verified === "boolean" && (status.expires_at === undefined ||
    typeof status.expires_at === "string" && Number.isFinite(Date.parse(status.expires_at)));
}

function isOwnerCreationOptions(value: unknown): value is { ceremony_id: string; options: { publicKey: WebAuthnCreationOptionsJSON } } {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const options = value as { ceremony_id?: unknown; options?: { publicKey?: unknown } };
  if (typeof options.ceremony_id !== "string" || options.ceremony_id.length < 16 || options.ceremony_id.length > 256 ||
      !options.options || !options.options.publicKey || typeof options.options.publicKey !== "object") return false;
  const publicKey = options.options.publicKey as Partial<WebAuthnCreationOptionsJSON>;
  return typeof publicKey.challenge === "string" && /^[A-Za-z0-9_-]{20,}$/u.test(publicKey.challenge) &&
    !!publicKey.user && typeof publicKey.user.id === "string" && /^[A-Za-z0-9_-]{1,256}$/u.test(publicKey.user.id) &&
    (publicKey.excludeCredentials === undefined || Array.isArray(publicKey.excludeCredentials) && publicKey.excludeCredentials.every((credential) =>
      !!credential && typeof credential === "object" && typeof (credential as { id?: unknown }).id === "string" &&
      /^[A-Za-z0-9_-]{20,}$/u.test((credential as { id: string }).id)));
}

function isOwnerAssertionOptions(value: unknown): value is { ceremony_id: string; options: { publicKey: WebAuthnRequestOptionsJSON } } {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const options = value as { ceremony_id?: unknown; options?: { publicKey?: unknown } };
  return typeof options.ceremony_id === "string" && options.ceremony_id.length >= 16 && options.ceremony_id.length <= 256 &&
    !!options.options && !!options.options.publicKey && isWebAuthnRequestOptionsJSON(options.options.publicKey);
}

export function isPortableArchiveDeliveryVerification(value: unknown): value is PortableArchiveDeliveryVerification {
  if (!value || typeof value !== "object" || Array.isArray(value) || !hasExactKeys(value, [
    "archive", "verification_token", "expires_at",
  ])) return false;
  const result = value as Partial<PortableArchiveDeliveryVerification>;
  return isPortableArchiveMetadata(result.archive) && typeof result.verification_token === "string" &&
    /^[0-9a-f]{64}$/u.test(result.verification_token) && typeof result.expires_at === "string" &&
    Number.isFinite(Date.parse(result.expires_at));
}

function samePortableArchiveMetadata(left: PortableArchiveMetadata, right: PortableArchiveMetadata): boolean {
  return left.id === right.id && left.created_at === right.created_at &&
    left.archive_size_bytes === right.archive_size_bytes && left.archive_sha256 === right.archive_sha256 &&
    left.snapshot_size_bytes === right.snapshot_size_bytes && left.snapshot_sha256 === right.snapshot_sha256 &&
    left.engine_version === right.engine_version && left.checkpoint_sequence === right.checkpoint_sequence &&
    left.checkpoint_sha256 === right.checkpoint_sha256 && left.source_vault_sha256 === right.source_vault_sha256 &&
    left.freshness_status === right.freshness_status && left.owner_action_required === right.owner_action_required &&
    left.owner_confirmation_required === right.owner_confirmation_required;
}

export function isPortableRestorePreview(value: unknown): value is PortableRestorePreview {
  if (!value || typeof value !== "object" || Array.isArray(value) || !hasExactKeys(value, [
    "archive", "preview", "state", "older_archives_status", "fresh_export_required", "activation_allowed", "blockers",
  ])) return false;
  const result = value as Partial<PortableRestorePreview>;
  if (!isPortableArchiveMetadata(result.archive) || (result.state !== "quarantined" && result.state !== "stale") ||
      typeof result.older_archives_status !== "string" || !result.older_archives_status.trim() ||
      typeof result.fresh_export_required !== "boolean" || result.activation_allowed !== false ||
      !Array.isArray(result.blockers) || result.blockers.length === 0 ||
      !result.blockers.every((blocker) => typeof blocker === "string" && blocker.trim().length > 0 && blocker.length <= 512)) {
    return false;
  }
  if (result.state === "stale") return result.preview === null;
  if (!isPortableLocalRestorePreview(result.preview)) return false;
  return result.preview.backup.id === result.archive.id &&
    result.preview.backup.size_bytes === result.archive.snapshot_size_bytes &&
    result.preview.backup.sha256 === result.archive.snapshot_sha256 &&
    result.preview.backup.engine_version === result.archive.engine_version &&
    result.preview.activation_allowed === false && result.preview.restored === false &&
    result.preview.synthetic_only === true && result.preview.state === "quarantined" &&
    result.preview.database_integrity === "verified-read-only" && result.preview.blockers.length > 0;
}

export function isPortableRestoreCandidateInventory(value: unknown): value is PortableRestoreCandidateInventory {
  if (!value || typeof value !== "object" || Array.isArray(value) ||
      !hasExactKeys(value, ["complete", "candidates"])) return false;
  const inventory = value as Partial<PortableRestoreCandidateInventory>;
  return inventory.complete === true && Array.isArray(inventory.candidates) && inventory.candidates.length <= 32 &&
    inventory.candidates.every(isPortableRestoreCandidate) &&
    new Set(inventory.candidates.map((candidate) => candidate.candidate_id)).size === inventory.candidates.length;
}

function isPortableRestoreCandidate(value: unknown): value is PortableRestoreCandidate {
  if (!value || typeof value !== "object" || Array.isArray(value) || !hasExactKeys(value, [
    "candidate_id", "role", "database_sha256", "database_size_bytes", "key_envelope_sha256", "key_envelope_size_bytes",
    "quarantine_database_present", "quarantine_database_sha256", "quarantine_database_size_bytes", "quarantine_key_present",
    "quarantine_key_sha256", "quarantine_key_size_bytes", "can_discard", "discard_blockers",
  ])) return false;
  const candidate = value as Partial<PortableRestoreCandidate>;
  if (typeof candidate.candidate_id !== "string" || !/^[0-9a-f]{32}$/u.test(candidate.candidate_id) ||
      !["quarantined-unactivated", "displaced-retained", "legacy-unknown"].includes(candidate.role ?? "") ||
      !isSHA256(candidate.database_sha256) || !Number.isSafeInteger(candidate.database_size_bytes) ||
      Number(candidate.database_size_bytes) <= 0 || Number(candidate.database_size_bytes) > 128 * 1024 * 1024 ||
      !isSHA256(candidate.key_envelope_sha256) || !Number.isSafeInteger(candidate.key_envelope_size_bytes) ||
      Number(candidate.key_envelope_size_bytes) <= 0 || Number(candidate.key_envelope_size_bytes) > (64 * 1024) + 12 ||
      typeof candidate.quarantine_database_present !== "boolean" || !isSHAOrEmpty(candidate.quarantine_database_sha256) ||
      !Number.isSafeInteger(candidate.quarantine_database_size_bytes) || Number(candidate.quarantine_database_size_bytes) < 0 ||
      typeof candidate.quarantine_key_present !== "boolean" || !isSHAOrEmpty(candidate.quarantine_key_sha256) ||
      !Number.isSafeInteger(candidate.quarantine_key_size_bytes) || Number(candidate.quarantine_key_size_bytes) < 0 ||
      typeof candidate.can_discard !== "boolean" || !Array.isArray(candidate.discard_blockers) || candidate.discard_blockers.length > 8 ||
      !candidate.discard_blockers.every((blocker) => typeof blocker === "string" && blocker.trim().length > 0 && blocker.length <= 128)) {
    return false;
  }
  if (candidate.quarantine_database_present !== Boolean(candidate.quarantine_database_sha256) ||
      candidate.quarantine_database_present !== (Number(candidate.quarantine_database_size_bytes) > 0) ||
      candidate.quarantine_database_present && Number(candidate.quarantine_database_size_bytes) > 128 * 1024 * 1024 ||
      candidate.quarantine_key_present !== Boolean(candidate.quarantine_key_sha256) ||
      candidate.quarantine_key_present !== (Number(candidate.quarantine_key_size_bytes) > 0) ||
      candidate.quarantine_key_present && Number(candidate.quarantine_key_size_bytes) > (64 * 1024) + 12) {
    return false;
  }
  if (candidate.can_discard && (candidate.role !== "quarantined-unactivated" || candidate.discard_blockers.length !== 0 ||
      !candidate.quarantine_database_present || candidate.database_sha256 !== candidate.quarantine_database_sha256 ||
      candidate.database_size_bytes !== candidate.quarantine_database_size_bytes ||
      candidate.quarantine_key_present && (candidate.key_envelope_sha256 !== candidate.quarantine_key_sha256 ||
        candidate.key_envelope_size_bytes !== candidate.quarantine_key_size_bytes))) return false;
  return true;
}

function isPortableRestoreCandidateDiscardEnvelope(
  value: unknown,
  candidate: PortableRestoreCandidate,
): value is { result: PortableRestoreCandidateDiscardResult; scope: string } {
  if (!value || typeof value !== "object" || Array.isArray(value) || !hasExactKeys(value, ["result", "scope"])) return false;
  const envelope = value as { result?: unknown; scope?: unknown };
  const result = envelope.result;
  if (!result || typeof result !== "object" || Array.isArray(result) || !hasExactKeys(result, [
    "candidate_id", "database_sha256", "quarantine_key_sha256", "removed", "readback_verified", "active_vault_changed",
    "secure_erasure", "external_archives_affected", "remaining_candidate_count",
  ])) return false;
  const typed = result as Partial<PortableRestoreCandidateDiscardResult>;
  return envelope.scope === "bhg-managed-quarantine-and-generation-copies-only" &&
    typed.candidate_id === candidate.candidate_id && typed.database_sha256 === candidate.database_sha256 &&
    typed.quarantine_key_sha256 === candidate.quarantine_key_sha256 && typed.removed === true &&
    typed.readback_verified === true && typed.active_vault_changed === false && typed.secure_erasure === false &&
    typed.external_archives_affected === false && Number.isSafeInteger(typed.remaining_candidate_count) &&
    Number(typed.remaining_candidate_count) >= 0;
}

function isPortableLocalRestorePreview(value: unknown): value is PortableLocalRestorePreview {
  if (!value || typeof value !== "object" || Array.isArray(value) || !hasExactKeys(value, [
    "quarantine_id", "backup", "quarantined_at", "state", "database_integrity", "schema_version", "store_revision",
    "item_count", "deletion_checkpoint_status", "activation_allowed", "restored", "synthetic_only", "blockers",
  ])) return false;
  const preview = value as Partial<PortableLocalRestorePreview>;
  const backup = preview.backup;
  return typeof preview.quarantine_id === "string" && preview.quarantine_id.length > 0 && preview.quarantine_id.length <= 96 &&
    Boolean(backup && typeof backup === "object" && !Array.isArray(backup) &&
      hasExactKeys(backup, ["id", "created_at", "size_bytes", "sha256", "engine_version"]) &&
      typeof backup.id === "string" && /^[0-9a-f]{32}$/u.test(backup.id) &&
      typeof backup.created_at === "string" && Number.isFinite(Date.parse(backup.created_at)) &&
      Number.isSafeInteger(backup.size_bytes) && Number(backup.size_bytes) > 0 &&
      typeof backup.sha256 === "string" && /^[0-9a-f]{64}$/u.test(backup.sha256) &&
      typeof backup.engine_version === "string" && backup.engine_version.trim().length > 0) &&
    typeof preview.quarantined_at === "string" && Number.isFinite(Date.parse(preview.quarantined_at)) &&
    preview.state === "quarantined" && typeof preview.database_integrity === "string" &&
    Number.isSafeInteger(preview.schema_version) && Number(preview.schema_version) >= 1 &&
    Number.isSafeInteger(preview.store_revision) && Number(preview.store_revision) >= 0 &&
    Number.isSafeInteger(preview.item_count) && Number(preview.item_count) >= 0 &&
    typeof preview.deletion_checkpoint_status === "string" && Boolean(preview.deletion_checkpoint_status.trim()) &&
    preview.activation_allowed === false && preview.restored === false && preview.synthetic_only === true &&
    Array.isArray(preview.blockers) && preview.blockers.length > 0 &&
    preview.blockers.every((blocker) => typeof blocker === "string" && blocker.trim().length > 0 && blocker.length <= 512);
}

function decodePortableArchiveMetadata(header: string): unknown {
  if (!/^[A-Za-z0-9_-]+$/u.test(header)) return null;
  try {
    const standard = header.replaceAll("-", "+").replaceAll("_", "/");
    const padded = standard + "=".repeat((4 - standard.length % 4) % 4);
    const binary = atob(padded);
    const bytes = Uint8Array.from(binary, (character) => character.charCodeAt(0));
    return JSON.parse(new TextDecoder().decode(bytes)) as unknown;
  } catch {
    return null;
  }
}

export function isPreparedPortableArchiveExport(value: unknown): value is PreparedPortableArchiveExport {
  if (!value || typeof value !== "object" || Array.isArray(value) ||
      !hasExactKeys(value, ["archive", "owner_approval"])) return false;
  const result = value as Partial<PreparedPortableArchiveExport>;
  const archive = result.archive;
  const approval = result.owner_approval;
  if (!isPortableArchiveMetadata(archive) || !isPortableOwnerActionOptions(approval) ||
      !archive.owner_confirmation_required || archive.freshness_status !== "awaiting-owner-confirmation") return false;
  return approval.action.action_id === `portable-export:${archive.id}` &&
    approval.action.operation === "release_portable_recovery_archive" &&
    approval.action.policy_id === "portable-recovery-owner-export-v1" && approval.action.policy_version === 1 &&
    approval.action.evidence_sha256 === archive.checkpoint_sha256;
}

function isPortableOwnerActionOptions(value: unknown): value is PortableOwnerActionOptions {
  if (!value || typeof value !== "object" || Array.isArray(value) || !hasExactKeys(value, [
    "ceremony_id", "action", "action_sha256", "options", "payload", "evidence", "expires_at",
  ])) return false;
  const approval = value as Partial<PortableOwnerActionOptions>;
  const action = approval.action;
  const options = approval.options;
  if (typeof approval.ceremony_id !== "string" || !/^[A-Za-z0-9_-]{20,}$/u.test(approval.ceremony_id) ||
      !isSHA256(approval.action_sha256) || typeof approval.expires_at !== "string" ||
      !Number.isFinite(Date.parse(approval.expires_at)) || Date.parse(approval.expires_at) <= Date.now() ||
      !action || !hasExactKeys(action, ["action_id", "operation", "account_identity", "payload_sha256", "evidence_sha256", "policy_id", "policy_version"]) ||
      !options || !hasExactKeys(options, ["publicKey"]) || !isWebAuthnRequestOptionsJSON(options.publicKey)) return false;
  return typeof action.action_id === "string" && typeof action.operation === "string" &&
    typeof action.account_identity === "string" && isSHA256(action.payload_sha256) &&
    isSHA256(action.evidence_sha256) && typeof action.policy_id === "string" && action.policy_version === 1;
}

function isPortableRestoreOwnerReview(value: unknown, candidateID: string): value is PortableRestoreOwnerReview {
  if (!value || typeof value !== "object" || Array.isArray(value) || !hasExactKeys(value, [
    "candidate_id", "vault_id", "snapshot_sha256", "prior_vault_sha256", "prior_vault_size_bytes",
    "candidate_size_bytes", "checkpoint_sequence", "checkpoint_sha256", "retention_policy_id",
    "retention_policy_version", "retention_choice", "retention_policy_sha256", "action_sha256",
    "activation_allowed", "reviewed_at",
  ])) return false;
  const review = value as Partial<PortableRestoreOwnerReview>;
  return review.candidate_id === candidateID && /^[0-9a-f]{32}$/u.test(candidateID) &&
    typeof review.vault_id === "string" && review.vault_id.trim().length > 0 && review.vault_id.length <= 128 &&
    isSHA256(review.snapshot_sha256) && isSHA256(review.prior_vault_sha256) &&
    Number.isSafeInteger(review.prior_vault_size_bytes) && Number(review.prior_vault_size_bytes) > 0 &&
    Number.isSafeInteger(review.candidate_size_bytes) && Number(review.candidate_size_bytes) > 0 &&
    Number.isSafeInteger(review.checkpoint_sequence) && Number(review.checkpoint_sequence) > 0 &&
    isSHA256(review.checkpoint_sha256) && review.retention_policy_id === "bhg.portable-restore-retention" &&
    review.retention_policy_version === 1 && review.retention_choice === "keep-displaced-encrypted-generation" &&
    isSHA256(review.retention_policy_sha256) && isSHA256(review.action_sha256) &&
    review.activation_allowed === false && typeof review.reviewed_at === "string" && Number.isFinite(Date.parse(review.reviewed_at));
}

function isPreparedPortableRestoreOwnerAction(value: unknown, candidateID: string): value is PreparedPortableRestoreOwnerAction {
  if (!value || typeof value !== "object" || Array.isArray(value) || !hasExactKeys(value, [
    "review", "transaction_id", "approval_id", "owner_approval",
  ])) return false;
  const prepared = value as Partial<PreparedPortableRestoreOwnerAction>;
  if (!isPortableRestoreOwnerReview(prepared.review, candidateID) ||
      typeof prepared.transaction_id !== "string" || !/^[0-9a-f]{32}$/u.test(prepared.transaction_id) ||
      typeof prepared.approval_id !== "string" || !/^[0-9a-f]{32}$/u.test(prepared.approval_id) ||
      !isPortableOwnerActionOptions(prepared.owner_approval)) return false;
  const approval = prepared.owner_approval;
  return approval.action.action_id === `portable-restore:${prepared.transaction_id}` &&
    approval.action.operation === "activate_portable_restore" && typeof approval.action.account_identity === "string" &&
    approval.action.payload_sha256 === prepared.review.action_sha256 &&
    approval.action.policy_id === "portable-recovery-owner-restore-v1" && approval.action.policy_version === 1;
}

function isPortableRestoreOwnerActionResult(value: unknown): value is PortableRestoreOwnerActionResult {
  if (!value || typeof value !== "object" || Array.isArray(value) || !hasExactKeys(value, [
    "transaction_id", "approval_id", "activation",
  ])) return false;
  const result = value as Partial<PortableRestoreOwnerActionResult>;
  const activation = result.activation;
  if (typeof result.transaction_id !== "string" || typeof result.approval_id !== "string" ||
      !/^[0-9a-f]{32}$/u.test(result.transaction_id) || !/^[0-9a-f]{32}$/u.test(result.approval_id) ||
      !activation || typeof activation !== "object" || Array.isArray(activation) || !hasExactKeys(activation, [
        "state", "vault_id", "candidate_id", "snapshot_sha256", "fresh_export_required",
        "older_archives_invalidated", "older_archives_status", "retention_choice", "retention_policy_sha256",
        "displaced_generation_retained", "activation_available_in_product",
      ])) return false;
  return isPortableRestoreActivation(activation);
}

function isPortableRestoreActivation(value: unknown): value is PortableRestoreActivation {
  return Boolean(value && typeof value === "object" && !Array.isArray(value) && hasExactKeys(value, [
    "state", "vault_id", "candidate_id", "snapshot_sha256", "fresh_export_required",
    "older_archives_invalidated", "older_archives_status", "retention_choice", "retention_policy_sha256",
    "displaced_generation_retained", "activation_available_in_product",
  ])) &&
    (value as PortableRestoreActivation).state === "committed" && typeof (value as PortableRestoreActivation).vault_id === "string" &&
    /^[0-9a-f]{32}$/u.test((value as PortableRestoreActivation).candidate_id) && isSHA256((value as PortableRestoreActivation).snapshot_sha256) &&
    typeof (value as PortableRestoreActivation).fresh_export_required === "boolean" && typeof (value as PortableRestoreActivation).older_archives_invalidated === "boolean" &&
    typeof (value as PortableRestoreActivation).older_archives_status === "string" && typeof (value as PortableRestoreActivation).retention_choice === "string" &&
    isSHA256((value as PortableRestoreActivation).retention_policy_sha256) && typeof (value as PortableRestoreActivation).displaced_generation_retained === "boolean" &&
    (value as PortableRestoreActivation).activation_available_in_product === false;
}

function isPortableRestoreOwnerActionStatus(
  value: unknown,
  prepared: PreparedPortableRestoreOwnerAction,
): value is PortableRestoreOwnerActionStatus {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const status = value as Partial<PortableRestoreOwnerActionStatus>;
  const allowedKeys = new Set([
    "candidate_id", "transaction_id", "approval_id", "state", "action_sha256", "active_vault_sha256", "activation",
  ]);
  if (Object.keys(value).some((key) => !allowedKeys.has(key)) ||
      status.candidate_id !== prepared.review.candidate_id || status.transaction_id !== prepared.transaction_id ||
      status.approval_id !== prepared.approval_id || typeof status.state !== "string") return false;
  if (status.action_sha256 !== undefined && !isSHA256(status.action_sha256)) return false;
  if (status.active_vault_sha256 !== undefined && !isSHA256(status.active_vault_sha256)) return false;
  if (status.activation !== undefined && (!isPortableRestoreActivation(status.activation) ||
      status.activation.candidate_id !== prepared.review.candidate_id ||
      status.activation.snapshot_sha256 !== prepared.review.snapshot_sha256 ||
      status.activation.retention_choice !== prepared.review.retention_choice ||
      status.activation.retention_policy_sha256 !== prepared.review.retention_policy_sha256)) return false;
  return [
    "not-found", "authorization-pending-no-journal", "authorization-expired", "approval-spent-no-journal",
    "recovery-required", "committed",
  ].includes(status.state);
}

function isWebAuthnRequestOptionsJSON(value: unknown): value is WebAuthnRequestOptionsJSON {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const options = value as Partial<WebAuthnRequestOptionsJSON>;
  return typeof options.challenge === "string" && /^[A-Za-z0-9_-]{20,}$/u.test(options.challenge) &&
    (options.allowCredentials === undefined || Array.isArray(options.allowCredentials) && options.allowCredentials.every((credential) =>
      !!credential && typeof credential === "object" && typeof (credential as { id?: unknown }).id === "string" &&
      /^[A-Za-z0-9_-]{20,}$/u.test((credential as { id: string }).id)));
}

function prepareCreationOptions(value: WebAuthnCreationOptionsJSON): PublicKeyCredentialCreationOptions {
  return {
    ...value,
    challenge: decodeBase64URL(value.challenge),
    user: { ...value.user, id: decodeBase64URL(value.user.id) },
    excludeCredentials: value.excludeCredentials?.map((credential) => ({
      ...credential,
      id: decodeBase64URL(credential.id),
    })),
  };
}

function prepareRequestOptions(value: WebAuthnRequestOptionsJSON): PublicKeyCredentialRequestOptions {
  return {
    ...value,
    challenge: decodeBase64URL(value.challenge),
    allowCredentials: value.allowCredentials?.map((credential) => ({
      ...credential,
      id: decodeBase64URL(credential.id),
    })),
  };
}

function decodeBase64URL(value: string): ArrayBuffer {
  if (!/^[A-Za-z0-9_-]+$/u.test(value)) throw new Error("BHG returned an invalid Windows security challenge.");
  const standard = value.replaceAll("-", "+").replaceAll("_", "/");
  const padded = standard.padEnd(Math.ceil(standard.length / 4) * 4, "=");
  const binary = window.atob(padded);
  return Uint8Array.from(binary, (character) => character.charCodeAt(0)).buffer;
}

async function responseError(response: Response, fallback: string): Promise<Error> {
  try {
    const body = await response.json() as { error?: unknown };
    if (typeof body.error === "string" && body.error.trim()) return new Error(body.error);
  } catch { /* Use a bounded generic message for non-JSON error responses. */ }
  return new Error(`${fallback} HTTP ${response.status}.`);
}

function toHex(bytes: Uint8Array): string {
  return [...bytes].map((value) => value.toString(16).padStart(2, "0")).join("");
}

function hasExactKeys(value: object, keys: string[]): boolean {
  const actual = Object.keys(value);
  return actual.length === keys.length && keys.every((key) => Object.hasOwn(value, key));
}

function isSHA256(value: unknown): value is string {
  return typeof value === "string" && /^[0-9a-f]{64}$/u.test(value);
}

function isSHAOrEmpty(value: unknown): value is string {
  return value === "" || isSHA256(value);
}
