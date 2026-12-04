import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let ownerWebAuthn;

before(async () => {
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent", server: { middlewareMode: true, ws: false } });
  ownerWebAuthn = await vite.ssrLoadModule("/src/ownerWebAuthn.ts");
});

after(async () => {
  await vite?.close();
});

test("WebAuthn origin certificate refusal is distinct from an owner cancellation", () => {
  assert.equal(ownerWebAuthn.isWebAuthnOriginCertificateError(
    new DOMException("WebAuthn is not supported on sites with TLS certificate errors.", "NotAllowedError"),
  ), true);
  assert.equal(ownerWebAuthn.isWebAuthnOriginCertificateError(new DOMException("The user canceled.", "NotAllowedError")), false);
  assert.equal(ownerWebAuthn.isWebAuthnOriginCertificateError(new Error("Unexpected service error")), false);
});

test("installed owner verification uses the one-use system-browser broker and serialized challenge", async () => {
  const priorWindow = globalThis.window;
  const priorFetch = globalThis.fetch;
  const calls = [];
  const resultCredential = {
    id: "AQID",
    rawId: "AQID",
    type: "public-key",
    authenticatorAttachment: "platform",
    clientExtensionResults: {},
    response: { clientDataJSON: "e30", authenticatorData: "BwgJ", signature: "Cgs", userHandle: null },
  };
  globalThis.window = { location: { origin: "http://localhost:8787", search: "?view=workbench" }, btoa: globalThis.btoa };
  globalThis.fetch = async (input, init) => {
    calls.push({ input, init });
    if (input === "/api/v1/_broker/owner-webauthn/start") {
      return new Response(JSON.stringify({ handoff_id: "A".repeat(43) }), { status: 202, headers: { "Content-Type": "application/json" } });
    }
    return new Response(JSON.stringify({ status: "complete", credential: resultCredential }), { status: 200, headers: { "Content-Type": "application/json" } });
  };

  try {
    const unexpectedCredentials = {
      get() { throw new Error("the installed WebView must not call its AppContainer WebAuthn API"); },
    };
    const result = await ownerWebAuthn.getOwnerWebAuthnCredential(unexpectedCredentials, {
      challenge: new Uint8Array([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16]).buffer,
      rpId: "localhost",
      userVerification: "required",
      allowCredentials: [{ type: "public-key", id: new Uint8Array([1, 2, 3]).buffer }],
    });
    assert.deepEqual(result, resultCredential);
    assert.equal(calls.length, 2);
    const startBody = JSON.parse(calls[0].init.body);
    assert.equal(startBody.operation, "get");
    assert.equal(startBody.options.challenge, "AQIDBAUGBwgJCgsMDQ4PEA");
    assert.equal(startBody.options.allowCredentials[0].id, "AQID");
    assert.match(calls[1].input, /^\/api\/v1\/_broker\/owner-webauthn\/result\//u);
  } finally {
    if (priorWindow === undefined) delete globalThis.window;
    else globalThis.window = priorWindow;
    globalThis.fetch = priorFetch;
  }
});

test("development and packaged acceptance harness preserve their explicit WebView authenticator", async () => {
  const priorWindow = globalThis.window;
  const priorPublicKeyCredential = globalThis.PublicKeyCredential;
  const priorAttestationResponse = globalThis.AuthenticatorAttestationResponse;
  const priorFetch = globalThis.fetch;
  const responseBytes = Uint8Array.from([4, 5, 6]).buffer;
  class FakeAttestationResponse {
    clientDataJSON = Uint8Array.from([1, 2, 3]).buffer;
    attestationObject = responseBytes;
    getTransports() { return ["internal"]; }
  }
  class FakePublicKeyCredential {
    id = "AQID";
    rawId = Uint8Array.from([1, 2, 3]).buffer;
    type = "public-key";
    authenticatorAttachment = "platform";
    response = new FakeAttestationResponse();
    getClientExtensionResults() { return {}; }
  }
  globalThis.PublicKeyCredential = FakePublicKeyCredential;
  globalThis.AuthenticatorAttestationResponse = FakeAttestationResponse;
  globalThis.fetch = async () => { throw new Error("the WebView system-browser broker must not be called in the test harness"); };

  for (const { origin, search } of [
    { origin: "http://127.0.0.1:5173", search: "?mode=workbench" },
    { origin: "http://localhost:8787", search: "?view=workbench&bhg-acceptance-harness=1" },
  ]) {
    let started = false;
    globalThis.window = { location: { origin, search }, btoa: globalThis.btoa };
    const result = await ownerWebAuthn.createOwnerWebAuthnCredential({
      create() {
        started = true;
        return Promise.resolve(new FakePublicKeyCredential());
      },
    }, {
      challenge: new Uint8Array([1, 2, 3]).buffer,
      rp: { id: "localhost", name: "BHG" },
      user: { id: new Uint8Array([4, 5, 6]).buffer, name: "owner", displayName: "BHG owner" },
      pubKeyCredParams: [{ type: "public-key", alg: -7 }],
    });
    assert.equal(started, true);
    assert.equal(result.response.attestationObject, "BAUG");
  }

  if (priorWindow === undefined) delete globalThis.window;
  else globalThis.window = priorWindow;
  if (priorPublicKeyCredential === undefined) delete globalThis.PublicKeyCredential;
  else globalThis.PublicKeyCredential = priorPublicKeyCredential;
  if (priorAttestationResponse === undefined) delete globalThis.AuthenticatorAttestationResponse;
  else globalThis.AuthenticatorAttestationResponse = priorAttestationResponse;
  globalThis.fetch = priorFetch;
});

test("direct assertion serialization tolerates an absent attestation response constructor", async () => {
  const priorWindow = globalThis.window;
  const priorPublicKeyCredential = globalThis.PublicKeyCredential;
  const priorAssertionResponse = globalThis.AuthenticatorAssertionResponse;
  const priorAttestationResponse = globalThis.AuthenticatorAttestationResponse;
  const priorFetch = globalThis.fetch;
  class FakeAssertionResponse {
    clientDataJSON = Uint8Array.from([1, 2, 3]).buffer;
    authenticatorData = Uint8Array.from([4, 5, 6]).buffer;
    signature = Uint8Array.from([7, 8, 9]).buffer;
    userHandle = null;
  }
  class FakePublicKeyCredential {
    id = "AQID";
    rawId = Uint8Array.from([1, 2, 3]).buffer;
    type = "public-key";
    authenticatorAttachment = "platform";
    response = new FakeAssertionResponse();
    getClientExtensionResults() { return {}; }
  }
  globalThis.window = { location: { origin: "http://127.0.0.1:5173", search: "?view=workbench" }, btoa: globalThis.btoa };
  globalThis.PublicKeyCredential = FakePublicKeyCredential;
  globalThis.AuthenticatorAssertionResponse = FakeAssertionResponse;
  delete globalThis.AuthenticatorAttestationResponse;
  globalThis.fetch = priorFetch;

  try {
    const result = await ownerWebAuthn.getOwnerWebAuthnCredential({
      get: () => Promise.resolve(new FakePublicKeyCredential()),
    }, {
      challenge: new Uint8Array([10, 11, 12]).buffer,
      rpId: "localhost",
      userVerification: "required",
    });
    assert.equal(result.response.clientDataJSON, "AQID");
    assert.equal(result.response.authenticatorData, "BAUG");
    assert.equal(result.response.signature, "BwgJ");
  } finally {
    if (priorWindow === undefined) delete globalThis.window;
    else globalThis.window = priorWindow;
    if (priorPublicKeyCredential === undefined) delete globalThis.PublicKeyCredential;
    else globalThis.PublicKeyCredential = priorPublicKeyCredential;
    if (priorAssertionResponse === undefined) delete globalThis.AuthenticatorAssertionResponse;
    else globalThis.AuthenticatorAssertionResponse = priorAssertionResponse;
    if (priorAttestationResponse === undefined) delete globalThis.AuthenticatorAttestationResponse;
    else globalThis.AuthenticatorAttestationResponse = priorAttestationResponse;
    globalThis.fetch = priorFetch;
  }
});
