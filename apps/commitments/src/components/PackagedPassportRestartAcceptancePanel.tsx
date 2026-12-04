import { useCallback, useEffect, useRef, useState } from "react";
import { getOwnerWebAuthnCredential, isSerializedOwnerWebAuthnCredential, isWebAuthnCancellationOrTimeoutError, isWebAuthnOriginCertificateError, type SerializedOwnerWebAuthnCredential } from "../ownerWebAuthn";
import "./packaged-passport-restart-acceptance.css";

const basePath = "/api/v1/acceptance/passport/restart";
const saveAttemptMarkerKey = "bhg.synthetic.passport.restart.save-attempted.v1";
const sample = {
  title: "BHG synthetic Passport restart acceptance",
  body: "Owner-reviewed synthetic wording retained across the packaged service restart.",
  sourceText: "Synthetic agreement excerpt: The service term is 30 days, with a written notice requirement.",
  messageText: "Synthetic review message: The service term is 30 days, with a written notice requirement.",
  quote: "The service term is 30 days,",
  sourceRef: "synth-passport-agreement-001",
  messageRef: "synth-passport-message-001",
} as const;
const exactProvenance = {
  source_id: "synth-passport-source-001",
  source_kind: "synthetic",
  source_ref: sample.sourceRef,
  message_ref: sample.messageRef,
  source_sha256: "17dca9c31c7ad3798e8d1792088007214e64867dbdf0f924e189b08d2e752315",
  message_sha256: "b9e8b80d22edd88eb00c296c757b6281845c5d16cae956fb9209c8a0174e6da3",
  start_byte: 26,
  end_byte: 54,
  quote_sha256: "18b89ce9eb147be668e3f0316271ec1a138b8ac26e8cea2c44ca048ec4f40262",
  capture_mode: "owner_selected",
  review_state: "owner_reviewed",
} as const;

type AcceptanceStatus = {
  available: boolean;
  owner_session_required: boolean;
  data_class: string;
  qualification: string;
};
type Provenance = {
  source_id: string;
  source_kind: string;
  source_ref: string;
  message_ref: string;
  source_sha256: string;
  message_sha256: string;
  start_byte: number;
  end_byte: number;
  quote_sha256: string;
  capture_mode: string;
  review_state: string;
};
type PassportItem = {
  id: string;
  kind: string;
  versions: Array<{
    number: number;
    title: string;
    body: string;
    topic?: string;
    valid_from?: string;
    valid_until?: string;
    saved_at: string;
    provenance?: Provenance;
  }>;
};
type Snapshot = {
  store_id: string;
  revision: number;
  items: PassportItem[];
  etag: string;
  retention: string;
  recovery: string;
  vault_qualification: string;
};
type ActionOptions = {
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
  payload: {
    kind: string;
    title: string;
    body: string;
    store_id: string;
    expected_revision: number;
    provenance: Provenance;
  };
  evidence: { source_text: string; message_text: string; provenance: Provenance };
  expires_at: string;
};
type OwnerActionEvidence = {
  action_sha256: string;
  challenge_id: string;
  credential_sha256: string;
  verified_at: string;
  expires_at: string;
};
type WebAuthnRequestOptionsJSON = Omit<PublicKeyCredentialRequestOptions, "challenge" | "allowCredentials"> & {
  challenge: string;
  allowCredentials?: Array<Omit<PublicKeyCredentialDescriptor, "id"> & { id: string }>;
};
type OwnerSessionOptions = { ceremony_id: string; options: { publicKey: WebAuthnRequestOptionsJSON } };
type SerializedCredential = {
  id: string;
  rawId: string;
  type: string;
  authenticatorAttachment: string | null;
  clientExtensionResults: AuthenticationExtensionsClientOutputs;
  response: Record<string, unknown>;
};

async function requestJSON<T>(path: string, init?: RequestInit): Promise<T> {
  let response: Response;
  try {
    response = await fetch(path, { ...init, credentials: "same-origin", cache: "no-store" });
  } catch {
    throw new Error("BHG could not reach the installed service. No retry was attempted.");
  }
  if (!response.ok) {
    if (response.status === 401 || response.status === 403) throw new Error("Verify the BHG owner through the installed package before continuing.");
    if (response.status === 409 || response.status === 412) throw new Error("The challenge or store changed. Refresh the exact state before a new action.");
    if (response.status === 410) {
      const error = new Error("The current owner/action challenge expired or is no longer active. No second save was submitted. Review the current service readback, then prepare a fresh owner confirmation if the item is absent.") as Error & { status: number };
      error.status = response.status;
      throw error;
    }
    if (response.status === 503) throw new Error("The synthetic store is unavailable or has unexpected state. BHG did not use a memory fallback.");
    throw new Error(`The installed BHG service returned HTTP ${response.status}.`);
  }
  try {
    return await response.json() as T;
  } catch {
    throw new Error("The installed BHG service returned an unreadable response. Refresh before continuing.");
  }
}

function ensureRequestActive(signal?: AbortSignal): void {
  if (signal?.aborted) throw new DOMException("The Passport request is no longer active.", "AbortError");
}

function decodeBase64URL(value: string): ArrayBuffer {
  const base64 = value.replaceAll("-", "+").replaceAll("_", "/");
  const padded = base64.padEnd(Math.ceil(base64.length / 4) * 4, "=");
  const binary = window.atob(padded);
  const bytes = Uint8Array.from(binary, (character) => character.charCodeAt(0));
  return bytes.buffer;
}

function prepareRequestOptions(value: WebAuthnRequestOptionsJSON): PublicKeyCredentialRequestOptions {
  return {
    ...value,
    challenge: decodeBase64URL(value.challenge),
    allowCredentials: value.allowCredentials?.map((credential) => ({ ...credential, id: decodeBase64URL(credential.id) })),
  };
}

function encodeBase64URL(value: ArrayBuffer): string {
  const bytes = new Uint8Array(value);
  let binary = "";
  for (let offset = 0; offset < bytes.length; offset += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(offset, Math.min(offset + 0x8000, bytes.length)));
  }
  return window.btoa(binary).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/u, "");
}

function serializeCredential(credential: PublicKeyCredential | SerializedOwnerWebAuthnCredential): SerializedCredential {
  if (isSerializedOwnerWebAuthnCredential(credential)) return credential as SerializedCredential;
  const response = credential.response;
  if (!(response instanceof AuthenticatorAssertionResponse)) throw new Error("The authenticator did not return a public-key assertion.");
  return {
    id: credential.id,
    rawId: encodeBase64URL(credential.rawId),
    type: credential.type,
    authenticatorAttachment: credential.authenticatorAttachment,
    clientExtensionResults: credential.getClientExtensionResults(),
    response: {
      clientDataJSON: encodeBase64URL(response.clientDataJSON),
      authenticatorData: encodeBase64URL(response.authenticatorData),
      signature: encodeBase64URL(response.signature),
      userHandle: response.userHandle ? encodeBase64URL(response.userHandle) : null,
    },
  };
}

function isExactOptions(value: ActionOptions): boolean {
  const p = value.payload;
  const e = value.evidence;
  return value.action.action_id === "bhg.synthetic.passport.restart.v1" &&
    value.action.operation === "passport.synthetic_item.save" &&
    value.action.policy_id === "bhg.passport_restart_acceptance.v1" &&
    value.action.policy_version === 1 && p.kind === "note" && p.title === sample.title && p.body === sample.body &&
    p.expected_revision === 0 && p.store_id.length > 0 && e.source_text === sample.sourceText &&
    e.message_text === sample.messageText && isExactProvenance(p.provenance) && isExactProvenance(e.provenance);
}

function isExactProvenance(value: unknown): value is Provenance {
  if (!value || typeof value !== "object") return false;
  const provenance = value as Record<string, unknown>;
  return provenance.source_id === exactProvenance.source_id && provenance.source_kind === exactProvenance.source_kind &&
    provenance.source_ref === exactProvenance.source_ref && provenance.message_ref === exactProvenance.message_ref &&
    typeof provenance.source_sha256 === "string" && /^[a-f0-9]{64}$/u.test(provenance.source_sha256) &&
    provenance.source_sha256 === exactProvenance.source_sha256 &&
    typeof provenance.message_sha256 === "string" && /^[a-f0-9]{64}$/u.test(provenance.message_sha256) &&
    provenance.message_sha256 === exactProvenance.message_sha256 &&
    provenance.start_byte === exactProvenance.start_byte && provenance.end_byte === exactProvenance.end_byte &&
    typeof provenance.quote_sha256 === "string" && /^[a-f0-9]{64}$/u.test(provenance.quote_sha256) &&
    provenance.quote_sha256 === exactProvenance.quote_sha256 &&
    provenance.capture_mode === exactProvenance.capture_mode && provenance.review_state === exactProvenance.review_state;
}

function highlightExactPassage(text: string) {
  const start = text.indexOf(sample.quote);
  if (start < 0 || text.indexOf(sample.quote, start + sample.quote.length) >= 0) return text;
  const end = start + sample.quote.length;
  return <>{text.slice(0, start)}<mark>{sample.quote}</mark>{text.slice(end)}</>;
}

function validSavedItem(value: unknown): value is PassportItem {
  if (!value || typeof value !== "object") return false;
  const item = value as Record<string, unknown>;
  if (typeof item.id !== "string" || item.id.length === 0 || item.kind !== "note" || !Array.isArray(item.versions) || item.versions.length !== 1) {
    return false;
  }
  const version = item.versions[0];
  if (!version || typeof version !== "object") return false;
  const savedVersion = version as Record<string, unknown>;
  return savedVersion.number === 1 && savedVersion.title === sample.title && savedVersion.body === sample.body &&
    (savedVersion.topic === undefined || savedVersion.topic === "") &&
    (savedVersion.valid_from === undefined || savedVersion.valid_from === "") &&
    (savedVersion.valid_until === undefined || savedVersion.valid_until === "") &&
    typeof savedVersion.saved_at === "string" && Number.isFinite(Date.parse(savedVersion.saved_at)) &&
    isExactProvenance(savedVersion.provenance);
}

function validSnapshot(value: unknown, allowInitialEmpty: boolean): value is Snapshot {
  if (!value || typeof value !== "object") return false;
  const snapshot = value as Record<string, unknown>;
  if (typeof snapshot.store_id !== "string" || !snapshot.store_id || !Number.isSafeInteger(snapshot.revision) ||
      !Array.isArray(snapshot.items) || typeof snapshot.etag !== "string" || typeof snapshot.retention !== "string" ||
      typeof snapshot.recovery !== "string" || typeof snapshot.vault_qualification !== "string" ||
      (snapshot.revision as number) < 0 || snapshot.etag !== `"passport-${snapshot.store_id}-${snapshot.revision}"`) return false;
  if (snapshot.items.length === 0) return allowInitialEmpty && snapshot.revision === 0;
  return snapshot.revision === 1 && snapshot.items.length === 1 && validSavedItem(snapshot.items[0]);
}

function readSaveAttemptMarker(): boolean {
  try {
    return window.sessionStorage.getItem(saveAttemptMarkerKey) === "1";
  } catch {
    return true;
  }
}

function writeSaveAttemptMarker(): void {
  try {
    window.sessionStorage.setItem(saveAttemptMarkerKey, "1");
  } catch { /* The marker contains no authority; exact readback validation still applies. */ }
}

function clearSaveAttemptMarker(): void {
  try {
    window.sessionStorage.removeItem(saveAttemptMarkerKey);
  } catch { /* The marker contains no authority; exact readback validation still applies. */ }
}

function readbackRecoveryMessage(cause: unknown): string {
  if (isWebAuthnOriginCertificateError(cause)) {
    return "Windows refused WebAuthn because the BHG origin has a TLS certificate error. No authenticator assertion was sent, no owner session was established, and no protected action ran. Repair the local BHG origin/certificate on this host, then verify the owner again. Keep the current origin and system trust policy unchanged.";
  }
  if (isWebAuthnCancellationOrTimeoutError(cause)) {
    return "Owner verification was canceled or timed out. No owner session was established and no protected item changed. Start a fresh owner verification when ready; BHG did not repeat a protected action.";
  }
  const detail = cause instanceof Error ? cause.message : "Passport readback failed.";
  return `${detail} The previous Passport readback was cleared. Verify the owner again, then refresh service readback. No protected write was repeated.`;
}

export function PackagedPassportRestartAcceptancePanel() {
  const [availability, setAvailability] = useState<"checking" | "locked" | "ready">("checking");
  const [availabilityError, setAvailabilityError] = useState("");
  const [ownerVerified, setOwnerVerified] = useState(false);
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [savedActionID, setSavedActionID] = useState("");
  const [savedActionEvidence, setSavedActionEvidence] = useState<OwnerActionEvidence | null>(null);
  const [action, setAction] = useState<ActionOptions | null>(null);
  const [reviewedSource, setReviewedSource] = useState(false);
  const [reviewedAction, setReviewedAction] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const saveAttemptedRef = useRef(false);
  if (readSaveAttemptMarker()) saveAttemptedRef.current = true;

  const clearReadbackState = useCallback(() => {
    setOwnerVerified(false);
    setSnapshot(null);
    setSavedActionID("");
    setSavedActionEvidence(null);
    setAction(null);
    setReviewedSource(false);
    setReviewedAction(false);
    setNotice("");
  }, []);

  const loadReadback = useCallback(async (signal?: AbortSignal) => {
    try {
      const current = await requestJSON<Snapshot>(`${basePath}/readback`, { signal });
      ensureRequestActive(signal);
      if (!validSnapshot(current, !saveAttemptedRef.current) || current.vault_qualification !== "not_qualified" ||
          current.retention !== "persistent_database_candidate_unqualified" || current.recovery !== "restart_readback_unqualified") {
        throw new Error("The service readback did not match the fixed synthetic Passport item and exact citation, or the initial store was not empty. BHG cleared the display and left the workflow locked.");
      }
      if (current.items.length === 1) {
        saveAttemptedRef.current = true;
        writeSaveAttemptMarker();
      }
      setSnapshot(current);
      setOwnerVerified(true);
      return current;
    } catch (cause) {
      if (!signal?.aborted) clearReadbackState();
      throw cause;
    }
  }, [clearReadbackState]);

  const refreshOwnerSession = useCallback(async (signal?: AbortSignal) => {
    try {
      const result = await requestJSON<{ verified: boolean }>("/api/v1/owner-session/status", { signal });
      ensureRequestActive(signal);
      if (!result.verified) {
        clearReadbackState();
        return false;
      }
      await loadReadback(signal);
      ensureRequestActive(signal);
      return result.verified;
    } catch (cause) {
      if (signal?.aborted) return false;
      clearReadbackState();
      setError(readbackRecoveryMessage(cause));
      return false;
    }
  }, [clearReadbackState, loadReadback]);

  const availabilityRequestRef = useRef<AbortController | null>(null);

  const checkAvailability = useCallback(async (signal: AbortSignal) => {
    clearReadbackState();
    setAvailability("checking");
    setAvailabilityError("");
    setError("");
    setNotice("");
    try {
      const response = await fetch(`${basePath}/status`, { credentials: "same-origin", cache: "no-store", signal });
      ensureRequestActive(signal);
      if (!response.ok) {
        setAvailability("locked");
        setAvailabilityError(`The installed synthetic Passport status is unavailable (HTTP ${response.status}). No Passport content was read. Check the installed service and retry.`);
        return;
      }
      const status = await response.json() as AcceptanceStatus;
      ensureRequestActive(signal);
      if (status?.available !== true || status.owner_session_required !== true ||
          status.data_class !== "fixed_synthetic_fixture" || status.qualification !== "synthetic_only_unqualified") {
        setAvailability("locked");
        setAvailabilityError("The installed package did not confirm the fixed synthetic-only workflow. No Passport content was read and owner controls remain locked.");
        return;
      }
      setAvailability("ready");
      await refreshOwnerSession(signal);
    } catch {
      if (signal.aborted) return;
      clearReadbackState();
      setAvailability("locked");
      setAvailabilityError("The installed synthetic Passport status could not be verified. No Passport content was read. Check the installed service and retry.");
    }
  }, [clearReadbackState, refreshOwnerSession]);

  const runAvailabilityCheck = useCallback(() => {
    availabilityRequestRef.current?.abort();
    const controller = new AbortController();
    availabilityRequestRef.current = controller;
    void checkAvailability(controller.signal).finally(() => {
      if (availabilityRequestRef.current === controller) availabilityRequestRef.current = null;
    });
  }, [checkAvailability]);

  useEffect(() => {
    runAvailabilityCheck();
    return () => {
      availabilityRequestRef.current?.abort();
      availabilityRequestRef.current = null;
    };
  }, [runAvailabilityCheck]);

  async function verifyOwnerSession() {
    setBusy(true); setError(""); setNotice("");
    try {
      const options = await requestJSON<OwnerSessionOptions>("/api/v1/owner-session/options", { method: "POST" });
      const credential = await getOwnerWebAuthnCredential(navigator.credentials, prepareRequestOptions(options.options.publicKey));
      await requestJSON("/api/v1/owner-session/complete", {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ceremony_id: options.ceremony_id, assertion: serializeCredential(credential) }),
      });
      await loadReadback();
      setNotice("Owner session verified. The service read the current Passport store.");
    } catch (cause) {
      clearReadbackState();
      setError(readbackRecoveryMessage(cause));
    } finally { setBusy(false); }
  }

  async function prepareAction() {
    setBusy(true); setError(""); setNotice(""); setAction(null); setReviewedAction(false);
    try {
      const options = await requestJSON<ActionOptions>(`${basePath}/options`, {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ confirm_exact_action: reviewedSource }),
      });
      if (!isExactOptions(options) || !snapshot || options.payload.store_id !== snapshot.store_id || options.payload.expected_revision !== snapshot.revision) {
        throw new Error("The service action does not match the displayed synthetic item or current store revision. Nothing was authorized.");
      }
      setAction(options);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The exact Passport action could not be prepared.");
      await loadReadback().catch((readbackCause: unknown) => setError(readbackRecoveryMessage(readbackCause)));
    } finally { setBusy(false); }
  }

  async function cancelAction(challenge: ActionOptions) {
    try {
      await fetch(`${basePath}/cancel`, {
        method: "POST", credentials: "same-origin", cache: "no-store",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ceremony_id: challenge.ceremony_id, store_id: challenge.payload.store_id, expected_revision: challenge.payload.expected_revision }),
      });
    } catch { /* The bounded service challenge expires automatically. */ }
  }

  async function confirmAction() {
    if (!action || !reviewedAction) return;
    let completionAttempted = false;
    setBusy(true); setError(""); setNotice("");
    try {
      const credential = await getOwnerWebAuthnCredential(navigator.credentials, prepareRequestOptions(action.options.publicKey));
      completionAttempted = true;
      saveAttemptedRef.current = true;
      writeSaveAttemptMarker();
      const result = await requestJSON<{ snapshot: Snapshot; passport_action_id: string; passport_action_evidence: OwnerActionEvidence }>(`${basePath}/complete`, {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          ceremony_id: action.ceremony_id, store_id: action.payload.store_id,
          expected_revision: action.payload.expected_revision, confirm_exact_action: true,
          assertion: serializeCredential(credential),
        }),
      });
      if (!validSnapshot(result.snapshot, false) || result.passport_action_id !== "bhg.synthetic.passport.restart.v1" ||
          result.passport_action_evidence.action_sha256 !== action.action_sha256 || !result.passport_action_evidence.challenge_id ||
          !/^[a-f0-9]{64}$/u.test(result.passport_action_evidence.credential_sha256)) throw new Error("The owner action returned no exact Passport readback and redacted verification evidence.");
      setSnapshot(result.snapshot); setSavedActionID(result.passport_action_id); setSavedActionEvidence(result.passport_action_evidence);
      setAction(null); setNotice("The exact synthetic Passport item was saved and read back from the service store.");
    } catch (cause) {
      if (!completionAttempted) await cancelAction(action);
      if (completionAttempted && cause instanceof Error && (cause as Error & { status?: number }).status === 410) {
        saveAttemptedRef.current = false;
        clearSaveAttemptMarker();
      }
      setAction(null); setReviewedAction(false);
      const message = isWebAuthnOriginCertificateError(cause)
        ? "Windows refused WebAuthn because the BHG origin has a TLS certificate error. No authenticator assertion was sent and the protected save did not run. Repair the local BHG origin/certificate on this host, then prepare a fresh action. Keep the current origin and system trust policy unchanged."
        : isWebAuthnCancellationOrTimeoutError(cause)
          ? "Owner confirmation was canceled or timed out. No retry was sent; refresh the service readback before preparing another action."
        : cause instanceof Error ? cause.message : "The owner action outcome is uncertain. No retry was sent; refresh the service readback.";
      setError(message);
      try {
        const current = await loadReadback();
        if (current.items.length === 1) {
          setError("");
          setNotice("Fresh service readback found the saved item. BHG did not repeat the owner action.");
        }
      } catch (readbackCause) {
        setError(`${message} ${readbackRecoveryMessage(readbackCause)}`);
      }
    } finally { setBusy(false); }
  }

  if (availability === "checking") return null;
  if (availability === "locked") return <section className="packaged-passport-acceptance" aria-label="Installed synthetic Passport restart acceptance unavailable">
    <header>
      <span className="packaged-passport-acceptance__eyebrow">PRIVATE SYNTHETIC WORKFLOW · STORE UNQUALIFIED</span>
      <h3>Passport acceptance is locked</h3>
    </header>
    <p className="packaged-passport-acceptance__error" role="alert">{availabilityError}</p>
    <p className="packaged-passport-acceptance__disclosure">This panel reads only the fixed synthetic fixture. Real Passport data and Gmail access remain disabled; status must be verified before the sample or any owner action is shown.</p>
    <button className="is-secondary" type="button" onClick={runAvailabilityCheck}>Retry service status</button>
  </section>;
  const saved = snapshot?.items[0];
  const savedVersion = saved?.versions[0];
  return <section className="packaged-passport-acceptance" aria-label="Installed synthetic Passport restart acceptance">
    <header>
      <span className="packaged-passport-acceptance__eyebrow">PRIVATE SYNTHETIC WORKFLOW · STORE UNQUALIFIED</span>
      <h3>Save once, restart the service, recover the same Passport item</h3>
    </header>
    <p>Use the ordinary installed BHG app to save one fixed synthetic note through the verified package pipe and a fresh owner-bound confirmation. This remains a synthetic-only exercise; Gmail, real Passport data, PayPal, and provider writes stay gated.</p>
    <div className="packaged-passport-acceptance__fixture">
      <strong>{sample.title}</strong>
      <p>{sample.body}</p>
      <div className="packaged-passport-acceptance__passages" aria-label="Exact synthetic source and message passage">
        <div>
          <strong>Agreement source</strong>
          <blockquote>{highlightExactPassage(sample.sourceText)}</blockquote>
          <small>Source {sample.sourceRef} · SHA-256 {exactProvenance.source_sha256}</small>
        </div>
        <div>
          <strong>Reviewed message</strong>
          <blockquote>{highlightExactPassage(sample.messageText)}</blockquote>
          <small>Message {sample.messageRef} · selected quote · UTF-8 bytes {exactProvenance.start_byte}–{exactProvenance.end_byte} · SHA-256 {exactProvenance.message_sha256}</small>
        </div>
      </div>
      <small>Selected passage SHA-256 {exactProvenance.quote_sha256}. The citation binds the highlighted quote to the exact reviewed message bytes.</small>
    </div>
    {!ownerVerified && <button type="button" disabled={busy} onClick={() => void verifyOwnerSession()}>
      {busy ? "Verifying…" : "Verify owner to recover Passport"}
    </button>}
    {ownerVerified && !saved && !action && <>
      <label><input type="checkbox" checked={reviewedSource} disabled={busy} onChange={(event) => setReviewedSource(event.target.checked)} /> I reviewed the exact synthetic wording, source citation, and empty store.</label>
      <button type="button" disabled={busy || !reviewedSource} onClick={() => void prepareAction()}>
        {busy ? "Preparing…" : "Prepare fresh owner confirmation"}
      </button>
    </>}
    {action && <div className="packaged-passport-acceptance__action">
      <h4>Exact action BHG will request</h4>
      <dl>
        <dt>Operation</dt><dd>{action.action.operation}</dd>
        <dt>Action digest</dt><dd><code>{action.action_sha256}</code></dd>
        <dt>Payload digest</dt><dd><code>{action.action.payload_sha256}</code></dd>
        <dt>Evidence digest</dt><dd><code>{action.action.evidence_sha256}</code></dd>
        <dt>Store revision</dt><dd><code>{action.payload.store_id} · {action.payload.expected_revision}</code></dd>
      </dl>
      <label><input type="checkbox" checked={reviewedAction} disabled={busy} onChange={(event) => setReviewedAction(event.target.checked)} /> I reviewed this exact one-time save action and confirm it with Windows Hello or my FIDO authenticator.</label>
      <button type="button" disabled={busy || !reviewedAction} onClick={() => void confirmAction()}>{busy ? "Waiting for authenticator…" : "Confirm exact action"}</button>
      <button className="is-secondary" type="button" disabled={busy} onClick={() => { void cancelAction(action); setAction(null); setReviewedAction(false); }}>Cancel</button>
    </div>}
    {savedVersion && <div className="packaged-passport-acceptance__saved" role="status" data-owner-action-id={savedActionID} data-owner-action-evidence={savedActionEvidence ? JSON.stringify(savedActionEvidence) : ""}>
      <strong>Service readback · item {saved?.id} · version {savedVersion.number}</strong>
      <p>{savedVersion.title}</p><p>{savedVersion.body}</p>
      {savedVersion.provenance && <small>Source {savedVersion.provenance.source_id} · {savedVersion.provenance.source_ref} · message {savedVersion.provenance.message_ref} · bytes {savedVersion.provenance.start_byte}–{savedVersion.provenance.end_byte}</small>}
      {savedVersion.provenance && <small>Source SHA-256 {savedVersion.provenance.source_sha256} · message SHA-256 {savedVersion.provenance.message_sha256} · quote SHA-256 {savedVersion.provenance.quote_sha256}</small>}
      {savedVersion.provenance && <small>The stored citation matches the current synthetic source and exact byte range.</small>}
      {savedActionEvidence && <small>Owner verification receipt: challenge {savedActionEvidence.challenge_id} · credential fingerprint {savedActionEvidence.credential_sha256} · verified {savedActionEvidence.verified_at}</small>}
      <small>Revision {snapshot?.revision} · {snapshot?.retention} · {snapshot?.recovery} · vault {snapshot?.vault_qualification}</small>
    </div>}
    {error && <p className="packaged-passport-acceptance__error" role="alert">{error}</p>}
    {notice && <p className="packaged-passport-acceptance__notice" role="status">{notice}</p>}
    <button className="is-secondary" type="button" disabled={busy || !ownerVerified} onClick={() => {
      setError(""); setNotice("");
      void loadReadback().then(() => setNotice("Fresh readback completed. No write was repeated.")).catch((cause: unknown) => setError(readbackRecoveryMessage(cause)));
    }}>Refresh service readback</button>
    <p className="packaged-passport-acceptance__disclosure">The same service-owned SQLCipher candidate retains this fixed synthetic item after restart. This proves the bounded workflow only; it does not qualify the vault or unlock real data.</p>
  </section>;
}
