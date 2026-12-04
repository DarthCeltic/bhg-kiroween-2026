import { useCallback, useEffect, useState } from "react";
import "./packaged-passport-restart-acceptance.css";

const basePath = "/api/v1/acceptance/passport/restart";
const sample = {
  title: "BHG synthetic Passport restart acceptance",
  body: "Owner-reviewed synthetic wording retained across the packaged service restart.",
  sourceText: "Synthetic agreement excerpt: The service term is 30 days, with a written notice requirement.",
  messageText: "Synthetic review message: The service term is 30 days, with a written notice requirement.",
  quote: "The service term is 30 days,",
  sourceRef: "synth-passport-agreement-001",
  messageRef: "synth-passport-message-001",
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
  versions: Array<{ number: number; title: string; body: string; saved_at: string; provenance?: Provenance }>;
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
    if (response.status === 503) throw new Error("The synthetic store is unavailable or has unexpected state. BHG did not use a memory fallback.");
    throw new Error(`The installed BHG service returned HTTP ${response.status}.`);
  }
  try {
    return await response.json() as T;
  } catch {
    throw new Error("The installed BHG service returned an unreadable response. Refresh before continuing.");
  }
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

function serializeCredential(credential: PublicKeyCredential): SerializedCredential {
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
  const provenance = p.provenance;
  return value.action.action_id === "bhg.synthetic.passport.restart.v1" &&
    value.action.operation === "passport.synthetic_item.save" &&
    value.action.policy_id === "bhg.passport_restart_acceptance.v1" &&
    value.action.policy_version === 1 && p.kind === "note" && p.title === sample.title && p.body === sample.body &&
    p.expected_revision === 0 && p.store_id.length > 0 && e.source_text === sample.sourceText &&
    e.message_text === sample.messageText && provenance.source_kind === "synthetic" &&
    provenance.source_ref === sample.sourceRef && provenance.message_ref === sample.messageRef &&
    provenance.start_byte === 26 && provenance.end_byte === 54 && provenance.capture_mode === "owner_selected" &&
    provenance.review_state === "owner_reviewed" && e.provenance.source_sha256 === provenance.source_sha256 &&
    e.provenance.message_sha256 === provenance.message_sha256 && e.provenance.quote_sha256 === provenance.quote_sha256;
}

function validSnapshot(value: unknown): value is Snapshot {
  if (!value || typeof value !== "object") return false;
  const snapshot = value as Record<string, unknown>;
  if (typeof snapshot.store_id !== "string" || !snapshot.store_id || !Number.isSafeInteger(snapshot.revision) ||
      !Array.isArray(snapshot.items) || typeof snapshot.etag !== "string" || typeof snapshot.retention !== "string" ||
      typeof snapshot.recovery !== "string" || typeof snapshot.vault_qualification !== "string") return false;
  return snapshot.items.every((candidate) => {
    if (!candidate || typeof candidate !== "object") return false;
    const item = candidate as Record<string, unknown>;
    return typeof item.id === "string" && item.kind === "note" && Array.isArray(item.versions) && item.versions.length === 1;
  });
}

function readbackRecoveryMessage(cause: unknown): string {
  const detail = cause instanceof Error ? cause.message : "Passport readback failed.";
  return `${detail} The previous Passport readback was cleared. Verify the owner again, then refresh service readback. No protected write was repeated.`;
}

export function PackagedPassportRestartAcceptancePanel() {
  const [availability, setAvailability] = useState<"checking" | "hidden" | "ready">("checking");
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

  const loadReadback = useCallback(async () => {
    try {
      const current = await requestJSON<Snapshot>(`${basePath}/readback`);
      if (!validSnapshot(current) || current.vault_qualification !== "not_qualified" ||
          current.retention !== "persistent_database_candidate_unqualified" || current.recovery !== "restart_readback_unqualified") {
        throw new Error("The service returned unexpected or unqualified Passport state. BHG left the workflow locked.");
      }
      setSnapshot(current);
      setOwnerVerified(true);
      return current;
    } catch (cause) {
      clearReadbackState();
      throw cause;
    }
  }, [clearReadbackState]);

  const refreshOwnerSession = useCallback(async () => {
    try {
      const result = await requestJSON<{ verified: boolean }>("/api/v1/owner-session/status");
      if (!result.verified) {
        clearReadbackState();
        return false;
      }
      await loadReadback();
      return result.verified;
    } catch (cause) {
      clearReadbackState();
      setError(readbackRecoveryMessage(cause));
      return false;
    }
  }, [clearReadbackState, loadReadback]);

  useEffect(() => {
    let mounted = true;
    void fetch(`${basePath}/status`, { credentials: "same-origin", cache: "no-store" })
      .then(async (response) => {
        if (!response.ok) return null;
        return await response.json() as AcceptanceStatus;
      })
      .then((status) => {
        if (!mounted) return;
        if (!status?.available || status.data_class !== "fixed_synthetic_fixture" || status.qualification !== "synthetic_only_unqualified") {
          setAvailability("hidden");
          return;
        }
        setAvailability("ready");
        void refreshOwnerSession();
      })
      .catch(() => { if (mounted) setAvailability("hidden"); });
    return () => { mounted = false; };
  }, [refreshOwnerSession]);

  async function verifyOwnerSession() {
    setBusy(true); setError(""); setNotice("");
    try {
      const options = await requestJSON<OwnerSessionOptions>("/api/v1/owner-session/options", { method: "POST" });
      const credential = await navigator.credentials.get({ publicKey: prepareRequestOptions(options.options.publicKey) });
      if (!(credential instanceof PublicKeyCredential)) throw new Error("Windows Hello or the selected FIDO authenticator returned no assertion.");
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
    setBusy(true); setError(""); setNotice("");
    try {
      const credential = await navigator.credentials.get({ publicKey: prepareRequestOptions(action.options.publicKey) });
      if (!(credential instanceof PublicKeyCredential)) throw new Error("The authenticator did not return a public-key assertion.");
      const result = await requestJSON<{ snapshot: Snapshot; passport_action_id: string; passport_action_evidence: OwnerActionEvidence }>(`${basePath}/complete`, {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          ceremony_id: action.ceremony_id, store_id: action.payload.store_id,
          expected_revision: action.payload.expected_revision, confirm_exact_action: true,
          assertion: serializeCredential(credential),
        }),
      });
      if (!validSnapshot(result.snapshot) || result.snapshot.items.length !== 1 || result.passport_action_id !== "bhg.synthetic.passport.restart.v1" ||
          result.passport_action_evidence.action_sha256 !== action.action_sha256 || !result.passport_action_evidence.challenge_id ||
          !/^[a-f0-9]{64}$/u.test(result.passport_action_evidence.credential_sha256)) throw new Error("The owner action returned no exact Passport readback and redacted verification evidence.");
      setSnapshot(result.snapshot); setSavedActionID(result.passport_action_id); setSavedActionEvidence(result.passport_action_evidence);
      setAction(null); setNotice("The exact synthetic Passport item was saved and read back from the service store.");
    } catch (cause) {
      await cancelAction(action);
      setAction(null); setReviewedAction(false);
      const message = cause instanceof Error && cause.name === "NotAllowedError"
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

  if (availability !== "ready") return null;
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
      <blockquote>{sample.quote}</blockquote>
      <small>{sample.sourceRef} · {sample.messageRef} · message UTF-8 bytes 26–54</small>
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
