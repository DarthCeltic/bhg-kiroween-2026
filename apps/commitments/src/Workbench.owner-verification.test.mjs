import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let workbench;

before(async () => {
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent", server: { middlewareMode: true, ws: false } });
  workbench = await vite.ssrLoadModule("/src/Workbench.tsx");
});

after(async () => {
  await vite?.close();
});

const savedItem = {
  item_id: "passport.synthetic.payment-term.v1",
  saved_at: "2026-11-07T14:31:00.000Z",
};

test("does not call a just-saved synthetic Passport item recovered", () => {
  const status = {
    synthetic_passport_item: savedItem,
    service_started_at: "2026-11-07T14:30:00.000Z",
  };
  assert.equal(workbench.syntheticPassportRecoveryLabel(status), "saved; restart recovery not verified");
  assert.equal(workbench.syntheticPassportItemHeading(status), "Saved synthetic Passport item");
});

test("reports recovery only when the service starts after the saved record", () => {
  const status = {
    synthetic_passport_item: savedItem,
    service_started_at: "2026-11-07T14:32:00.000Z",
  };
  assert.equal(workbench.syntheticPassportRecoveryLabel(status), "recovered after service restart");
  assert.equal(workbench.syntheticPassportItemHeading(status), "Recovered synthetic Passport item");
});

test("keeps recovery unverified when service-start evidence is missing", () => {
  const status = { synthetic_passport_item: savedItem };
  assert.equal(workbench.syntheticPassportRecoveryLabel(status), "saved; restart recovery not verified");
  assert.equal(workbench.syntheticPassportItemHeading(status), "Saved synthetic Passport item");
  assert.equal(workbench.syntheticPassportRecoveryLabel({}), "not saved");
});

test("starts WebAuthn creation synchronously with the prepared click-time challenge", async () => {
  const priorWindow = globalThis.window;
  globalThis.window = { atob: globalThis.atob, btoa: globalThis.btoa };
  try {
    const calls = [];
    const pending = workbench.startOwnerCredentialRegistration({
      create(options) {
        calls.push(options);
        return Promise.resolve(null);
      },
    }, {
      challenge: "AQID",
      rp: { id: "localhost", name: "BHG" },
      user: { id: "BAUG", name: "owner", displayName: "BHG owner" },
      pubKeyCredParams: [{ type: "public-key", alg: -7 }],
      authenticatorSelection: { userVerification: "required" },
      timeout: 60_000,
    });

    assert.equal(calls.length, 1, "credential creation starts before awaiting its result");
    assert.deepEqual([...new Uint8Array(calls[0].publicKey.challenge)], [1, 2, 3]);
    assert.deepEqual([...new Uint8Array(calls[0].publicKey.user.id)], [4, 5, 6]);
    await pending;
  } finally {
    if (priorWindow === undefined) delete globalThis.window;
    else globalThis.window = priorWindow;
  }
});

test("owner enrollment errors preserve the first browser stage and Windows context", () => {
  const summary = workbench.ownerEnrollmentFailureSummary(
    new DOMException("The operation timed out", "NotAllowedError"),
    {
      stage: "BHG system-browser WebAuthn handoff",
      platformAuthenticator: "available",
      clickActivation: "active",
      secureContext: true,
      webAuthnApi: "available",
    },
  );

  assert.match(summary, /BHG system-browser WebAuthn handoff failed \(NotAllowedError: The operation timed out\)/);
  assert.match(summary, /platform authenticator: available; click activation: active; origin context: secure/);
});

test("TLS certificate origin rejection is diagnosed separately from an owner cancellation", () => {
  const certificateFailure = new DOMException(
    "WebAuthn is not supported on sites with TLS certificate errors.",
    "NotAllowedError",
  );
  const message = workbench.ownerVerificationFailure(certificateFailure, "enrollment");
  assert.match(message, /BHG origin has a TLS certificate error/);
  assert.match(message, /No credential was created or saved/);
  assert.match(message, /current origin and system trust policy unchanged/);
  assert.doesNotMatch(message, /canceled or timed out/i);
});

test("a genuine WebAuthn cancellation keeps the concise cancel or timeout guidance", () => {
  const cancellation = new DOMException("The user canceled the operation.", "NotAllowedError");
  const message = workbench.ownerVerificationFailure(cancellation, "enrollment");
  assert.match(message, /Enrollment was canceled or timed out/);
  assert.match(message, /No credential was saved/);

  const brokerAbort = new Error("BHG Windows security handoff failed: AbortError: The owner canceled the prompt.");
  brokerAbort.name = "AbortError";
  const brokerMessage = workbench.ownerVerificationFailure(brokerAbort, "enrollment");
  assert.match(brokerMessage, /Enrollment was canceled or timed out/);
  assert.doesNotMatch(brokerMessage, /BHG Windows security handoff failed/);

  const brokerTimeout = new Error("The one-use BHG Windows security step expired.");
  brokerTimeout.name = "TimeoutError";
  assert.match(workbench.ownerVerificationFailure(brokerTimeout, "enrollment"), /Enrollment was canceled or timed out/);

  const unrelated = new Error("BHG Windows security handoff failed: SecurityError: authenticator unavailable.");
  unrelated.name = "SecurityError";
  const unrelatedMessage = workbench.ownerVerificationFailure(unrelated, "enrollment");
  assert.match(unrelatedMessage, /authenticator unavailable/);
  assert.doesNotMatch(unrelatedMessage, /canceled or timed out/i);
});

test("PayPal draft owner errors keep certificate, cancel, and no-provider boundaries distinct", () => {
  const certificate = new Error("BHG Windows security handoff failed: NotAllowedError: WebAuthn is not supported on sites with TLS certificate errors.");
  certificate.name = "NotAllowedError";
  const certificateMessage = workbench.ownerVerificationFailure(certificate, "action");
  assert.match(certificateMessage, /BHG origin has a TLS certificate error/);
  assert.match(certificateMessage, /PayPal Sandbox draft was not created and no provider request was sent/);
  assert.doesNotMatch(certificateMessage, /canceled or timed out/i);

  const cancellation = new Error("BHG Windows security handoff failed: AbortError: The owner canceled the prompt.");
  cancellation.name = "AbortError";
  const cancellationMessage = workbench.ownerVerificationFailure(cancellation, "action");
  assert.match(cancellationMessage, /PayPal Sandbox draft confirmation was canceled or timed out/);
  assert.match(cancellationMessage, /No invoice draft was created and no provider request was sent/);
  assert.doesNotMatch(cancellationMessage, /Passport save/);

  const unrelated = new Error("BHG Windows security handoff failed: SecurityError: authenticator unavailable.");
  unrelated.name = "SecurityError";
  const unrelatedMessage = workbench.ownerVerificationFailure(unrelated, "action");
  assert.equal(unrelatedMessage, unrelated.message);
  assert.doesNotMatch(unrelatedMessage, /no provider request was sent|canceled or timed out/i);
});

test("preserves the first enrollment failure when protected status readback also fails", () => {
  const cause = new Error("service pipe refused status");
  assert.equal(workbench.ownerStatusRefreshFailureMessage(cause, true), null);
  assert.equal(workbench.ownerStatusRefreshFailureMessage(cause, false), "service pipe refused status");
});
