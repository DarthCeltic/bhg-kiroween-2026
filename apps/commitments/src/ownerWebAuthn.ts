export type SerializedOwnerWebAuthnCredential = {
  id: string;
  rawId: string;
  type: "public-key";
  authenticatorAttachment: string | null;
  clientExtensionResults: AuthenticationExtensionsClientOutputs;
  response: Record<string, string | string[] | null | undefined>;
};

type OwnerWebAuthnOperation = "create" | "get";

const packagedBHGOrigin = "http://localhost:8787";
const brokerStartPath = "/api/v1/_broker/owner-webauthn/start";
const brokerResultPrefix = "/api/v1/_broker/owner-webauthn/result/";
const handoffWaitLimitMs = 5 * 60 * 1000;
const brokerErrorNames = new Set([
  "NotAllowedError", "AbortError", "SecurityError", "NotSupportedError", "InvalidStateError",
  "OperationError", "UnknownError", "TimeoutError", "TypeError",
]);

function safeBrokerErrorName(value: unknown): string {
  return typeof value === "string" && brokerErrorNames.has(value) ? value : "SecurityPromptError";
}

function namedHandoffError(message: string, name: string): Error {
  const error = new Error(message);
  error.name = name;
  return error;
}

export function isWebAuthnCancellationOrTimeoutError(cause: unknown): boolean {
  return cause instanceof Error && (cause.name === "NotAllowedError" || cause.name === "AbortError" || cause.name === "TimeoutError");
}

export function isWebAuthnOriginCertificateError(cause: unknown): boolean {
  if (!cause || typeof cause !== "object" || !("message" in cause) || typeof cause.message !== "string") return false;
  return /webauthn is not supported on sites with tls certificate errors/i.test(cause.message);
}

function shouldUseSystemBrowserHandoff(): boolean {
  if (window.location?.origin !== packagedBHGOrigin) return false;
  // The signed acceptance host uses a CDP virtual authenticator. Keep that
  // test-only route inside WebView2; installed owner ceremonies use Edge.
  return new URLSearchParams(window.location.search).get("bhg-acceptance-harness") !== "1";
}

function encodeBase64URL(value: BufferSource): string {
  const bytes = value instanceof ArrayBuffer
    ? new Uint8Array(value)
    : new Uint8Array(value.buffer, value.byteOffset, value.byteLength);
  let binary = "";
  for (let offset = 0; offset < bytes.length; offset += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(offset, Math.min(offset + 0x8000, bytes.length)));
  }
  return window.btoa(binary).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/u, "");
}

function serializePublicKeyOptions(operation: OwnerWebAuthnOperation, options: PublicKeyCredentialCreationOptions | PublicKeyCredentialRequestOptions) {
  const serialized: Record<string, unknown> = {
    ...options,
    challenge: encodeBase64URL(options.challenge),
  };
  if (operation === "create") {
    const creation = options as PublicKeyCredentialCreationOptions;
    serialized.user = { ...creation.user, id: encodeBase64URL(creation.user.id) };
    serialized.excludeCredentials = creation.excludeCredentials?.map((credential) => ({
      ...credential,
      id: encodeBase64URL(credential.id),
    }));
  } else {
    const assertion = options as PublicKeyCredentialRequestOptions;
    serialized.allowCredentials = assertion.allowCredentials?.map((credential) => ({
      ...credential,
      id: encodeBase64URL(credential.id),
    }));
  }
  return serialized;
}

export function isSerializedOwnerWebAuthnCredential(value: unknown): value is SerializedOwnerWebAuthnCredential {
  if (!value || typeof value !== "object") return false;
  const credential = value as Partial<SerializedOwnerWebAuthnCredential>;
  return typeof credential.id === "string" && typeof credential.rawId === "string" &&
    credential.type === "public-key" && !!credential.response && typeof credential.response === "object" &&
    typeof credential.response.clientDataJSON === "string";
}

export function serializeOwnerWebAuthnCredential(
  value: PublicKeyCredential | SerializedOwnerWebAuthnCredential,
): SerializedOwnerWebAuthnCredential {
  if (isSerializedOwnerWebAuthnCredential(value)) return value;
  const response = value.response;
  const base = {
    id: value.id,
    rawId: encodeBase64URL(value.rawId),
    type: "public-key" as const,
    authenticatorAttachment: value.authenticatorAttachment,
    clientExtensionResults: value.getClientExtensionResults(),
    response: { clientDataJSON: encodeBase64URL(response.clientDataJSON) } as Record<string, string | string[] | null | undefined>,
  };
  if (typeof AuthenticatorAttestationResponse !== "undefined" && response instanceof AuthenticatorAttestationResponse) {
    base.response.attestationObject = encodeBase64URL(response.attestationObject);
    base.response.transports = response.getTransports?.() ?? [];
    return base;
  }
  if (typeof AuthenticatorAssertionResponse !== "undefined" && response instanceof AuthenticatorAssertionResponse) {
    base.response.authenticatorData = encodeBase64URL(response.authenticatorData);
    base.response.signature = encodeBase64URL(response.signature);
    base.response.userHandle = response.userHandle ? encodeBase64URL(response.userHandle) : null;
    return base;
  }
  throw new Error("The authenticator returned an unsupported public-key credential response.");
}

async function systemBrowserCredential(
  operation: OwnerWebAuthnOperation,
  options: PublicKeyCredentialCreationOptions | PublicKeyCredentialRequestOptions,
): Promise<SerializedOwnerWebAuthnCredential> {
  const start = await fetch(brokerStartPath, {
    method: "POST",
    headers: { "Content-Type": "application/json", Accept: "application/json" },
    body: JSON.stringify({ operation, options: serializePublicKeyOptions(operation, options) }),
    cache: "no-store",
    credentials: "omit",
  });
  if (start.status !== 202) {
    const detail = await start.text().catch(() => "");
    throw new Error(`BHG could not open Windows security in the system browser (HTTP ${start.status}${detail ? `: ${detail.slice(0, 240)}` : ""}).`);
  }
  const startResult = await start.json() as { handoff_id?: unknown };
  if (typeof startResult.handoff_id !== "string" || !/^[A-Za-z0-9_-]{43}$/u.test(startResult.handoff_id)) {
    throw new Error("BHG returned an invalid one-use Windows security handoff.");
  }

  const deadline = Date.now() + handoffWaitLimitMs;
  while (Date.now() < deadline) {
    const response = await fetch(`${brokerResultPrefix}${encodeURIComponent(startResult.handoff_id)}`, {
      method: "GET",
      headers: { Accept: "application/json" },
      cache: "no-store",
      credentials: "omit",
    });
    const result = await response.json().catch(() => ({})) as {
      status?: unknown;
      credential?: unknown;
      error_name?: unknown;
      error?: unknown;
    };
    if (response.status === 202 && result.status === "pending") {
      await new Promise((resolve) => window.setTimeout(resolve, 400));
      continue;
    }
    if (response.status === 200 && result.status === "complete" && isSerializedOwnerWebAuthnCredential(result.credential)) {
      return result.credential;
    }
    const detail = typeof result.error === "string" ? result.error.slice(0, 240) : `HTTP ${response.status}`;
    const name = result.status === "expired" ? "TimeoutError" : safeBrokerErrorName(result.error_name);
    throw namedHandoffError(`BHG Windows security handoff failed: ${detail}`, name);
  }
  throw namedHandoffError("The one-use BHG Windows security step expired. No assertion was sent; start a fresh step.", "TimeoutError");
}

export function createOwnerWebAuthnCredential(
  credentials: Pick<CredentialsContainer, "create">,
  options: PublicKeyCredentialCreationOptions,
): Promise<SerializedOwnerWebAuthnCredential> {
  if (shouldUseSystemBrowserHandoff()) {
    return systemBrowserCredential("create", options);
  }
  // Invoke the authenticator synchronously with the caller's click in the
  // development browser. The installed build uses the system-browser handoff.
  const pending = credentials.create({ publicKey: options });
  return pending.then((credential) => {
    if (!(credential instanceof PublicKeyCredential)) throw new Error("Windows returned no public-key credential.");
    return serializeOwnerWebAuthnCredential(credential);
  });
}

export function getOwnerWebAuthnCredential(
  credentials: Pick<CredentialsContainer, "get">,
  options: PublicKeyCredentialRequestOptions,
): Promise<SerializedOwnerWebAuthnCredential> {
  if (shouldUseSystemBrowserHandoff()) {
    return systemBrowserCredential("get", options);
  }
  const pending = credentials.get({ publicKey: options });
  return pending.then((credential) => {
    if (!(credential instanceof PublicKeyCredential)) throw new Error("Windows returned no public-key assertion.");
    return serializeOwnerWebAuthnCredential(credential);
  });
}
