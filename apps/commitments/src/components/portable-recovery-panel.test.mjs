import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createHash } from "node:crypto";
import React from "react";
import { act } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createRoot } from "react-dom/client";
import { Window } from "happy-dom";
import { createServer } from "vite";

const archiveBytes = new TextEncoder().encode("BHG synthetic portable archive fixture");
const archiveDigest = createHash("sha256").update(archiveBytes).digest("hex");
const metadata = {
  id: "c".repeat(32),
  created_at: "2026-11-16T16:00:00.000Z",
  archive_size_bytes: archiveBytes.byteLength,
  archive_sha256: archiveDigest,
  snapshot_size_bytes: 128,
  snapshot_sha256: "b".repeat(64),
  engine_version: "SQLCipher 4.20.0",
  checkpoint_sequence: 4,
  checkpoint_sha256: "d".repeat(64),
  source_vault_sha256: "e".repeat(64),
  freshness_status: "current-at-export",
  owner_action_required: true,
  owner_confirmation_required: false,
};

let vite;
let componentModule;
let recoveryModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  componentModule = await vite.ssrLoadModule("/../shared/PortableRecoveryPanel.tsx");
  recoveryModule = await vite.ssrLoadModule("/../shared/portable-recovery.ts");
});

after(async () => { await vite?.close(); });

function metadataHeader(value) {
  return Buffer.from(JSON.stringify(value)).toString("base64url");
}

function preparedExport() {
  const archive = {
    ...metadata,
    freshness_status: "awaiting-owner-confirmation",
    owner_confirmation_required: true,
  };
  return {
    archive,
    owner_approval: {
      ceremony_id: "A".repeat(32),
      action: {
        action_id: `portable-export:${archive.id}`,
        operation: "release_portable_recovery_archive",
        account_identity: "synthetic-owner",
        payload_sha256: "f".repeat(64),
        evidence_sha256: archive.checkpoint_sha256,
        policy_id: "portable-recovery-owner-export-v1",
        policy_version: 1,
      },
      action_sha256: "f".repeat(64),
      options: { publicKey: { challenge: "AQIDBAUGBwgJCgsMDQ4PEA", rpId: "localhost", userVerification: "required" } },
      payload: archive,
      evidence: { archive_sha256: archive.archive_sha256 },
      expires_at: new Date(Date.now() + 60_000).toISOString(),
    },
  };
}

function previewResult() {
  const blocker = "Independent freshness checkpoint qualification is pending.";
  return {
    archive: metadata,
    preview: {
      quarantine_id: "d".repeat(32),
      backup: {
        id: metadata.id,
        created_at: metadata.created_at,
        size_bytes: metadata.snapshot_size_bytes,
        sha256: metadata.snapshot_sha256,
        engine_version: metadata.engine_version,
      },
      quarantined_at: "2026-11-16T16:01:00.000Z",
      state: "quarantined",
      database_integrity: "verified-read-only",
      schema_version: 1,
      store_revision: 3,
      item_count: 0,
      deletion_checkpoint_status: "not-qualified",
      activation_allowed: false,
      restored: false,
      synthetic_only: true,
      blockers: [blocker],
    },
    state: "quarantined",
    older_archives_status: "not-invalidated",
    fresh_export_required: false,
    activation_allowed: false,
    blockers: [blocker],
  };
}

function portableCandidate(overrides = {}) {
  return {
    candidate_id: "f".repeat(32),
    role: "quarantined-unactivated",
    database_sha256: "a".repeat(64),
    database_size_bytes: 2048,
    key_envelope_sha256: "b".repeat(64),
    key_envelope_size_bytes: 64,
    quarantine_database_present: true,
    quarantine_database_sha256: "a".repeat(64),
    quarantine_database_size_bytes: 2048,
    quarantine_key_present: true,
    quarantine_key_sha256: "b".repeat(64),
    quarantine_key_size_bytes: 64,
    can_discard: true,
    discard_blockers: [],
    ...overrides,
  };
}

test("portable owner panel states key handling and recovery gates before any action", () => {
  const html = renderToStaticMarkup(React.createElement(componentModule.PortableRecoveryPanel));
  assert.match(html, /synthetic, unqualified storage candidate/);
  assert.match(html, /fresh key that BHG does not retain/);
  assert.match(html, /BHG cannot erase external copies/);
  assert.match(html, /Create an encrypted archive/);
  assert.match(html, /Verify a saved archive in quarantine/);
  assert.match(html, /Review BHG-managed quarantine candidates/);
  assert.doesNotMatch(html, /Discard this unactivated candidate/,
    "a destructive candidate control must not render before the exact inventory is reviewed");
  assert.match(html, /To check a saved copy, choose that file and enter its matching key/);
  assert.match(html, /Recovery key for this archive/);
  assert.match(html, /Activation gated/);
  assert.match(html, /disabled/);
  assert.doesNotMatch(html, /localStorage|sessionStorage|recoveryKey/);
});

test("portable export prepares metadata first, then releases the exact archive and key after owner approval", async () => {
  const originalFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  const originalWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
  const originalNavigator = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  const requests = [];
  const prepared = preparedExport();
  const ownerCredential = {
    id: "AQID",
    rawId: "AQID",
    type: "public-key",
    authenticatorAttachment: "platform",
    clientExtensionResults: {},
    response: { clientDataJSON: "e30", authenticatorData: "BwgJ", signature: "Cgs", userHandle: null },
  };
  globalThis.window = { location: { origin: "http://localhost:8787", search: "?view=workbench" }, atob: globalThis.atob, btoa: globalThis.btoa };
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: { credentials: {} } });
  globalThis.fetch = async (url, init) => {
    requests.push({ url, init });
    if (url === "/api/v1/storage/portable-archives") {
      return new Response(JSON.stringify(prepared), { status: 201, headers: { "Content-Type": "application/json" } });
    }
    if (url === "/api/v1/_broker/owner-webauthn/start") {
      return new Response(JSON.stringify({ handoff_id: "H".repeat(43) }), { status: 202, headers: { "Content-Type": "application/json" } });
    }
    if (url.startsWith("/api/v1/_broker/owner-webauthn/result/")) {
      return new Response(JSON.stringify({ status: "complete", credential: ownerCredential }), { status: 200, headers: { "Content-Type": "application/json" } });
    }
    assert.equal(url, `/api/v1/storage/portable-archives/${metadata.id}/release`);
    return new Response(archiveBytes, {
      status: 201,
      headers: {
        "Content-Type": "application/vnd.bhg.portable-recovery",
        "X-BHG-Recovery-Key-Once": "a".repeat(64),
        "X-BHG-Portable-Metadata": metadataHeader(prepared.archive),
      },
    });
  };
  try {
    const pending = await recoveryModule.preparePortableArchiveExport();
    const prepareRequest = requests[0];
    assert.equal(prepareRequest.url, "/api/v1/storage/portable-archives");
    assert.equal(prepareRequest.init.method, "POST");
    assert.equal(prepareRequest.init.cache, "no-store");
    assert.deepEqual(JSON.parse(prepareRequest.init.body), {
      confirm_synthetic_only: true,
      confirm_portable_export: true,
      confirm_external_copy_limitation: true,
    });
    assert.equal(prepareRequest.init.headers["X-BHG-Recovery-Key"], undefined);
    assert.deepEqual(pending, prepared);
    assert.equal(JSON.stringify(pending).includes("a".repeat(64)), false, "preparation returns no recovery key");
    assert.equal(JSON.stringify(pending).includes(Buffer.from(archiveBytes).toString()), false, "preparation returns no archive bytes");

    const result = await recoveryModule.releasePortableArchiveExport(pending);
    assert.deepEqual(requests.map(({ url }) => url), [
      "/api/v1/storage/portable-archives",
      "/api/v1/_broker/owner-webauthn/start",
      `/api/v1/_broker/owner-webauthn/result/${"H".repeat(43)}`,
      `/api/v1/storage/portable-archives/${metadata.id}/release`,
    ]);
    const challengeRequest = JSON.parse(requests[1].init.body);
    assert.equal(challengeRequest.operation, "get");
    assert.equal(challengeRequest.options.challenge, prepared.owner_approval.options.publicKey.challenge);
    const releaseBody = JSON.parse(requests[3].init.body);
    assert.equal(releaseBody.ceremony_id, prepared.owner_approval.ceremony_id);
    assert.deepEqual(releaseBody.assertion, ownerCredential);
    assert.equal(requests[3].init.cache, "no-store");
    assert.equal(requests[3].init.body.includes("a".repeat(64)), false, "release sends no recovery key before the response");
    assert.equal(result.recoveryKey, "a".repeat(64));
    assert.equal(result.metadata.id, metadata.id);
    assert.equal(result.archive.size, archiveBytes.byteLength);
    assert.equal(await result.archive.text(), Buffer.from(archiveBytes).toString());
  } finally {
    if (originalFetch) Object.defineProperty(globalThis, "fetch", originalFetch);
    else delete globalThis.fetch;
    if (originalWindow) Object.defineProperty(globalThis, "window", originalWindow);
    else delete globalThis.window;
    if (originalNavigator) Object.defineProperty(globalThis, "navigator", originalNavigator);
    else delete globalThis.navigator;
  }
});

test("saved-pair verification reopens the selected file with its separate key and returns only a short-lived proof", async () => {
  const originalFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  let request;
  const pending = {
    ...metadata,
    freshness_status: "awaiting-owner-confirmation",
    owner_confirmation_required: true,
  };
  const file = new File([archiveBytes], "saved-synthetic.bhgpr", { type: "application/vnd.bhg.portable-recovery" });
  const expiresAt = new Date(Date.now() + 60_000).toISOString();
  globalThis.fetch = async (url, init) => {
    request = { url, init };
    if (url.endsWith("/confirm-delivery")) return new Response(null, { status: 204 });
    return new Response(JSON.stringify({ archive: pending, verification_token: "f".repeat(64), expires_at: expiresAt }), {
      status: 200,
      headers: { "Content-Type": "application/json" },
    });
  };
  try {
    const result = await recoveryModule.verifyPortableArchiveDelivery(pending, file, "a".repeat(64));
    assert.equal(request.url, `/api/v1/storage/portable-archives/${metadata.id}/verify-delivery`);
    assert.equal(request.init.method, "POST");
    assert.equal(request.init.cache, "no-store");
    assert.equal(request.init.body, file);
    assert.equal(request.init.headers["X-BHG-Recovery-Key"], "a".repeat(64));
    assert.equal(request.init.headers["X-BHG-Synthetic-Only"], "true");
    assert.equal(request.init.body, file);
    assert.equal(result.verification_token, "f".repeat(64));

    await recoveryModule.confirmPortableArchiveDelivery(pending, result.verification_token);
    assert.equal(request.url, `/api/v1/storage/portable-archives/${metadata.id}/confirm-delivery`);
    assert.equal(request.init.method, "POST");
    assert.equal(request.init.cache, "no-store");
    assert.deepEqual(JSON.parse(request.init.body), {
      archive_sha256: metadata.archive_sha256,
      confirm_saved_archive_and_key: true,
      verification_token: "f".repeat(64),
    });
    assert.equal(request.init.body.includes("a".repeat(64)), false, "confirmation never sends the one-time recovery key");
    assert.equal(request.init.body.includes("recovery_key"), false, "confirmation body has no recovery-key field");
  } finally {
    if (originalFetch) Object.defineProperty(globalThis, "fetch", originalFetch);
    else delete globalThis.fetch;
  }
});

test("mounted owner flow requires saved-pair authentication before confirming and clearing the key", async () => {
  const originalFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  const originalWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
  const originalDocument = Object.getOwnPropertyDescriptor(globalThis, "document");
  const originalActEnvironment = Object.getOwnPropertyDescriptor(globalThis, "IS_REACT_ACT_ENVIRONMENT");
  const originalCreateObjectURL = Object.getOwnPropertyDescriptor(globalThis.URL, "createObjectURL");
  const originalRevokeObjectURL = Object.getOwnPropertyDescriptor(globalThis.URL, "revokeObjectURL");
  const browser = new Window({ url: "http://localhost:8787/?view=workbench" });
  const pendingExport = preparedExport();
  const ownerCredential = {
    id: "AQID",
    rawId: "AQID",
    type: "public-key",
    authenticatorAttachment: "platform",
    clientExtensionResults: {},
    response: { clientDataJSON: "e30", authenticatorData: "BwgJ", signature: "Cgs", userHandle: null },
  };
  let archiveDownloadStartedResolve;
  const archiveDownloadStarted = new Promise((resolve) => { archiveDownloadStartedResolve = resolve; });
  let ownerAssertionStartedResolve;
  const ownerAssertionStarted = new Promise((resolve) => { ownerAssertionStartedResolve = resolve; });
  let archivePreparationStartedResolve;
  const archivePreparationStarted = new Promise((resolve) => { archivePreparationStartedResolve = resolve; });
  let ownerReleaseStartedResolve;
  const ownerReleaseStarted = new Promise((resolve) => { ownerReleaseStartedResolve = resolve; });
  let confirmationRequestStartedResolve;
  const confirmationRequestStarted = new Promise((resolve) => { confirmationRequestStartedResolve = resolve; });
  let verificationRequestStartedResolve;
  const verificationRequestStarted = new Promise((resolve) => { verificationRequestStartedResolve = resolve; });
  let createCount = 0;
  let ownerChallengeCount = 0;
  let releaseCount = 0;
  let downloadCount = 0;
  let confirmCount = 0;
  const confirmationBodies = [];
  const originalDOMGlobals = new Map();
  const domGlobals = {
    window: browser,
    document: browser.document,
    navigator: browser.navigator,
    HTMLElement: browser.HTMLElement,
    Element: browser.Element,
    Node: browser.Node,
    Event: browser.Event,
    CustomEvent: browser.CustomEvent,
    MouseEvent: browser.MouseEvent,
    MutationObserver: browser.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
  };
  for (const [key, value] of Object.entries(domGlobals)) {
    originalDOMGlobals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }
  globalThis.URL.createObjectURL = () => {
    downloadCount += 1;
    archiveDownloadStartedResolve();
    return "blob:synthetic-portable-archive";
  };
  globalThis.URL.revokeObjectURL = () => {};
  browser.HTMLAnchorElement.prototype.click = function () {};
  globalThis.fetch = async (url, init) => {
    if (url === "/api/v1/storage/first-run/status") {
      return new Response(JSON.stringify({ state: "initialized", owner_session_required: true, activation_allowed: false }), {
        status: 200, headers: { "Content-Type": "application/json" },
      });
    }
    if (url === "/api/v1/storage/portable-archives") {
      createCount += 1;
      archivePreparationStartedResolve();
      assert.equal(init.headers["X-BHG-Recovery-Key"], undefined);
      return new Response(JSON.stringify(pendingExport), { status: 201, headers: { "Content-Type": "application/json" } });
    }
    if (url === "/api/v1/_broker/owner-webauthn/start") {
      ownerChallengeCount += 1;
      ownerAssertionStartedResolve();
      const body = JSON.parse(init.body);
      assert.equal(body.operation, "get");
      assert.equal(body.options.challenge, pendingExport.owner_approval.options.publicKey.challenge);
      return new Response(JSON.stringify({ handoff_id: "H".repeat(43) }), { status: 202, headers: { "Content-Type": "application/json" } });
    }
    if (url.startsWith("/api/v1/_broker/owner-webauthn/result/")) {
      return new Response(JSON.stringify({ status: "complete", credential: ownerCredential }), { status: 200, headers: { "Content-Type": "application/json" } });
    }
    if (url.endsWith("/release")) {
      releaseCount += 1;
      ownerReleaseStartedResolve();
      assert.equal(url, `/api/v1/storage/portable-archives/${metadata.id}/release`);
      const body = JSON.parse(init.body);
      assert.equal(body.ceremony_id, pendingExport.owner_approval.ceremony_id);
      assert.deepEqual(body.assertion, ownerCredential);
      return new Response(archiveBytes, {
        status: 201,
        headers: {
          "Content-Type": "application/vnd.bhg.portable-recovery",
          "X-BHG-Recovery-Key-Once": "a".repeat(64),
          "X-BHG-Portable-Metadata": metadataHeader(pendingExport.archive),
        },
      });
    }
    if (url.endsWith("/verify-delivery")) {
      verificationRequestStartedResolve();
      assert.equal(url, `/api/v1/storage/portable-archives/${metadata.id}/verify-delivery`);
      assert.equal(init.headers["X-BHG-Recovery-Key"], "a".repeat(64));
      assert.equal(init.headers["X-BHG-Synthetic-Only"], "true");
      const pending = { ...metadata, freshness_status: "awaiting-owner-confirmation", owner_confirmation_required: true };
      return new Response(JSON.stringify({
        archive: pending,
        verification_token: "f".repeat(64),
        expires_at: new Date(Date.now() + 60_000).toISOString(),
      }), { status: 200, headers: { "Content-Type": "application/json" } });
    }
    confirmCount += 1;
    confirmationRequestStartedResolve();
    assert.equal(url, `/api/v1/storage/portable-archives/${metadata.id}/confirm-delivery`);
    const body = JSON.parse(init.body);
    confirmationBodies.push(body);
    assert.deepEqual(body, {
      archive_sha256: metadata.archive_sha256,
      confirm_saved_archive_and_key: true,
      verification_token: "f".repeat(64),
    });
    assert.equal(init.body.includes("a".repeat(64)), false);
    if (confirmCount === 1) {
      throw new TypeError("synthetic response loss after the server committed");
    }
    return new Response(null, { status: 204 });
  };
  const host = browser.document.createElement("div");
  browser.document.body.append(host);
  const root = createRoot(host);
  const button = (label) => [...host.querySelectorAll("button")].find((entry) => entry.textContent.trim() === label);
  try {
    await act(async () => { root.render(React.createElement(componentModule.PortableRecoveryPanel)); });
    assert.match(host.textContent, /To check a saved copy, choose that file and enter its matching key below/u);
    assert.match(host.textContent, /Neither check authorizes replacing the active vault/u);
    const exportConsent = host.querySelector("input[type=checkbox]");
    assert.ok(exportConsent);
    assert.equal(button("Prepare one synthetic archive").disabled, true);
    await act(async () => { exportConsent.click(); });
    await act(async () => {
      button("Prepare one synthetic archive").click();
      await archivePreparationStarted;
      await Promise.resolve();
    });
    assert.equal(createCount, 1);
    assert.equal(releaseCount, 0, "preparation must not release the archive/key or advance freshness");
    assert.equal(downloadCount, 0, "preparation must not start an archive download");
    assert.equal(host.textContent.includes("a".repeat(64)), false, "the recovery key is absent before exact owner approval");
    assert.match(host.textContent, new RegExp(metadata.id));
    assert.match(host.textContent, new RegExp(metadata.archive_sha256));
    assert.match(host.textContent, new RegExp(metadata.checkpoint_sha256));
    const ownerApprovalButton = button("Approve exact archive and release one-time key");
    assert.ok(ownerApprovalButton);
    await act(async () => {
      ownerApprovalButton.click();
      await ownerAssertionStarted;
      await ownerReleaseStarted;
      await archiveDownloadStarted;
      await Promise.resolve();
    });
    assert.equal(ownerChallengeCount, 1, "the explicit owner button starts an exact WebAuthn challenge");
    assert.equal(releaseCount, 1, "the archive is released only after the assertion response");
    assert.equal(downloadCount, 1, "the exact approved archive is downloaded once");
    assert.match(host.textContent, new RegExp("a".repeat(64)));
    assert.match(host.textContent, /Choose the downloaded archive and re-enter its separately saved key/u);
    const confirmButton = button("Confirm saved archive and key");
    assert.ok(confirmButton);
    assert.equal(confirmButton.disabled, true, "confirmation starts disabled until the saved file and key are authenticated");
    await act(async () => { confirmButton.click(); });
    assert.equal(confirmCount, 0);
    const savedPairConsent = [...host.querySelectorAll("label")]
      .find((label) => label.textContent.includes("I saved this exact archive and its one-time key separately."))
      ?.querySelector("input[type=checkbox]");
    assert.ok(savedPairConsent);
    await act(async () => { savedPairConsent.click(); });

    const file = new File([archiveBytes], "bhg-portable-synthetic.bhgpr", { type: "application/vnd.bhg.portable-recovery" });
    const fileInput = host.querySelector('input[type="file"]');
    Object.defineProperty(fileInput, "files", { configurable: true, value: [file] });
    await act(async () => { fileInput.dispatchEvent(new browser.Event("change", { bubbles: true })); });
    const recoveryKeyInput = host.querySelector('input[type="password"]');
    await act(async () => {
      Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, "value").set.call(recoveryKeyInput, "a".repeat(64));
      recoveryKeyInput.dispatchEvent(new browser.Event("input", { bubbles: true }));
    });
    const syntheticConsent = [...host.querySelectorAll("label")]
      .find((label) => label.textContent.includes("request BHG to authenticate it without changing the active vault."))
      ?.querySelector("input[type=checkbox]");
    assert.ok(syntheticConsent);
    await act(async () => { syntheticConsent.click(); });
    assert.equal(button("Verify saved archive and key").disabled, false,
      `file=${Boolean(fileInput.files?.[0])} keyLength=${recoveryKeyInput.value.length} consent=${syntheticConsent.checked}; selecting these inputs should enable verification`);
    await act(async () => {
      button("Verify saved archive and key").click();
      await verificationRequestStarted;
      await Promise.resolve();
    });
    assert.equal(confirmCount, 0, "saved-pair verification must not itself advance freshness");
    assert.match(host.textContent, /Saved pair authenticated/u);
    assert.equal(button("Confirm saved archive and key").disabled, false, "owner confirmation unlocks only after authenticated readback and explicit saved-pair consent");
    await act(async () => {
      button("Confirm saved archive and key").click();
      await confirmationRequestStarted;
      await Promise.resolve();
    });
    assert.equal(confirmCount, 1);
    assert.match(host.textContent, /Confirmation outcome unknown/u);
    assert.match(host.textContent, /server may have committed the checkpoint/u);
    assert.match(host.textContent, /Retry this same confirmation with the existing proof/u);
    assert.ok(button("Confirm saved archive and key"), "the same proof remains available for a safe retry");
    await act(async () => {
      button("Confirm saved archive and key").click();
      await Promise.resolve();
    });
    assert.equal(confirmCount, 2);
    assert.deepEqual(confirmationBodies[1], confirmationBodies[0], "retry reuses the exact same owner-session proof binding");
    assert.equal(host.textContent.includes("a".repeat(64)), false, "successful owner confirmation clears the one-time key from the panel");
    assert.match(host.textContent, /one-time key has been cleared from this panel/u);
    assert.match(host.textContent, /This archive and key are confirmed\./u);
    assert.equal(button("Confirm saved archive and key"), undefined, "confirmed archive no longer requests owner action");
  } finally {
    await act(async () => { root.unmount(); });
    browser.close();
    if (originalFetch) Object.defineProperty(globalThis, "fetch", originalFetch);
    else delete globalThis.fetch;
    for (const [key, descriptor] of originalDOMGlobals) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    if (originalCreateObjectURL) Object.defineProperty(globalThis.URL, "createObjectURL", originalCreateObjectURL);
    else delete globalThis.URL.createObjectURL;
    if (originalRevokeObjectURL) Object.defineProperty(globalThis.URL, "revokeObjectURL", originalRevokeObjectURL);
    else delete globalThis.URL.revokeObjectURL;
  }
});

test("portable restore preview sends the selected file and key once and requires quarantine-only evidence", async () => {
  const originalFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  let request;
  globalThis.fetch = async (url, init) => {
    request = { url, init };
    return new Response(JSON.stringify(previewResult()), {
      status: 200,
      headers: { "Content-Type": "application/json" },
    });
  };
  try {
    const file = new File([archiveBytes], "synthetic.bhgpr", { type: "application/vnd.bhg.portable-recovery" });
    const result = await recoveryModule.requestPortableRestorePreview(file, "a".repeat(64));
    assert.equal(request.url, "/api/v1/storage/portable-restore/preview");
    assert.equal(request.init.method, "POST");
    assert.equal(request.init.body, file);
    assert.equal(request.init.headers["X-BHG-Recovery-Key"], "a".repeat(64));
    assert.equal(request.init.headers["X-BHG-Synthetic-Only"], "true");
    assert.equal(result.activation_allowed, false);
    assert.equal(result.preview.restored, false);
    assert.equal(result.preview.database_integrity, "verified-read-only");
    assert.match(result.blockers[0], /freshness checkpoint/);
  } finally {
    if (originalFetch) Object.defineProperty(globalThis, "fetch", originalFetch);
    else delete globalThis.fetch;
  }
});

test("portable restore candidate inventory is read-only and validates exact role metadata", async () => {
  const originalFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  let request;
  const inventory = { complete: true, candidates: [portableCandidate()] };
  globalThis.fetch = async (url, init) => {
    request = { url, init };
    return new Response(JSON.stringify(inventory), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  try {
    const result = await recoveryModule.requestPortableRestoreCandidateInventory();
    assert.equal(request.url, "/api/v1/storage/portable-restore/candidates");
    assert.equal(request.init.method, "GET");
    assert.equal(request.init.cache, "no-store");
    assert.deepEqual(result, inventory);
    assert.equal(recoveryModule.isPortableRestoreCandidateInventory({ ...inventory, complete: false }), false);
    assert.equal(recoveryModule.isPortableRestoreCandidateInventory({
      complete: true, candidates: [portableCandidate({ role: "displaced-retained", can_discard: true })],
    }), false, "a retained displaced generation cannot be exposed as discardable");
  } finally {
    if (originalFetch) Object.defineProperty(globalThis, "fetch", originalFetch);
    else delete globalThis.fetch;
  }
});

test("portable restore candidate discard binds exact ID and digests and sends only once", async () => {
  const originalFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  const candidate = portableCandidate();
  let request;
  globalThis.fetch = async (url, init) => {
    request = { url, init };
    return new Response(JSON.stringify({
      scope: "bhg-managed-quarantine-and-generation-copies-only",
      result: {
        candidate_id: candidate.candidate_id,
        database_sha256: candidate.database_sha256,
        quarantine_key_sha256: candidate.quarantine_key_sha256,
        removed: true,
        readback_verified: true,
        active_vault_changed: false,
        secure_erasure: false,
        external_archives_affected: false,
        remaining_candidate_count: 0,
      },
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  try {
    const result = await recoveryModule.discardPortableRestoreCandidate(candidate, candidate.candidate_id);
    assert.equal(request.url, `/api/v1/storage/portable-restore/${candidate.candidate_id}/discard`);
    assert.equal(request.init.method, "POST");
    assert.deepEqual(JSON.parse(request.init.body), {
      candidate_id: candidate.candidate_id,
      database_sha256: candidate.database_sha256,
      quarantine_key_sha256: candidate.quarantine_key_sha256,
      confirmation: `DISCARD ${candidate.candidate_id}`,
      confirm_bhg_managed_copies_only: true,
      confirm_active_vault_unchanged: true,
      confirm_no_secure_erasure: true,
      confirm_external_archives_unaffected: true,
    });
    assert.equal(result.readback_verified, true);
    assert.equal(result.secure_erasure, false);
    await assert.rejects(recoveryModule.discardPortableRestoreCandidate(candidate, "0".repeat(32)), /exact ID/u);
  } finally {
    if (originalFetch) Object.defineProperty(globalThis, "fetch", originalFetch);
    else delete globalThis.fetch;
  }
});

test("mounted candidate discard requires inventory review, explicit approval, and the exact candidate ID", async () => {
  const originalFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  const browser = new Window();
  const candidate = portableCandidate();
  const requests = [];
  const originalDOMGlobals = new Map();
  const domGlobals = {
    window: browser,
    document: browser.document,
    navigator: browser.navigator,
    HTMLElement: browser.HTMLElement,
    Element: browser.Element,
    Node: browser.Node,
    Event: browser.Event,
    CustomEvent: browser.CustomEvent,
    MouseEvent: browser.MouseEvent,
    MutationObserver: browser.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
  };
  for (const [key, value] of Object.entries(domGlobals)) {
    originalDOMGlobals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }
  globalThis.fetch = async (url, init = {}) => {
    requests.push({ url, init });
    if (url === "/api/v1/storage/portable-restore/candidates" && init.method === "GET") {
      const reads = requests.filter((request) => request.url === url && request.init.method === "GET").length;
      return new Response(JSON.stringify({ complete: true, candidates: reads === 1 ? [candidate] : [] }), {
        status: 200, headers: { "Content-Type": "application/json" },
      });
    }
    assert.equal(url, `/api/v1/storage/portable-restore/${candidate.candidate_id}/discard`);
    assert.equal(init.method, "POST");
    assert.equal(init.headers["Content-Type"], "application/json");
    assert.equal(init.cache, "no-store");
    assert.equal(init.headers["X-BHG-Recovery-Key"], undefined);
    const body = JSON.parse(init.body);
    assert.deepEqual(body, {
      candidate_id: candidate.candidate_id,
      database_sha256: candidate.database_sha256,
      quarantine_key_sha256: candidate.quarantine_key_sha256,
      confirmation: `DISCARD ${candidate.candidate_id}`,
      confirm_bhg_managed_copies_only: true,
      confirm_active_vault_unchanged: true,
      confirm_no_secure_erasure: true,
      confirm_external_archives_unaffected: true,
    });
    return new Response(JSON.stringify({
      scope: "bhg-managed-quarantine-and-generation-copies-only",
      result: {
        candidate_id: candidate.candidate_id,
        database_sha256: candidate.database_sha256,
        quarantine_key_sha256: candidate.quarantine_key_sha256,
        removed: true,
        readback_verified: true,
        active_vault_changed: false,
        secure_erasure: false,
        external_archives_affected: false,
        remaining_candidate_count: 0,
      },
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  const host = browser.document.createElement("div");
  browser.document.body.append(host);
  const root = createRoot(host);
  const button = (label) => [...host.querySelectorAll("button")].find((entry) => entry.textContent.trim() === label);
  try {
    await act(async () => { root.render(React.createElement(componentModule.PortableRecoveryPanel)); });
    assert.equal(button("Discard this unactivated candidate"), undefined);
    await act(async () => {
      button("Refresh quarantine inventory").click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.match(host.textContent, new RegExp(candidate.database_sha256));
    const discardButton = button("Discard this unactivated candidate");
    assert.ok(discardButton);
    assert.equal(discardButton.disabled, true);

    const consent = [...host.querySelectorAll("label")]
      .find((label) => label.textContent.includes("I reviewed these exact digests and approve deletion of only the BHG-managed copies."))
      ?.querySelector("input[type=checkbox]");
    assert.ok(consent);
    await act(async () => { consent.click(); });
    assert.equal(discardButton.disabled, true, "approval alone is not enough to enable removal");

    const idInput = host.querySelector('input[type="text"]');
    assert.ok(idInput);
    await act(async () => {
      Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, "value").set.call(idInput, candidate.candidate_id);
      idInput.dispatchEvent(new browser.Event("input", { bubbles: true }));
    });
    assert.equal(discardButton.disabled, false, "the exact reviewed ID enables one request");
    await act(async () => {
      discardButton.click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.equal(requests.filter((request) => request.init.method === "POST").length, 1);
    assert.match(host.textContent, /active vault was unchanged/u);
    assert.match(host.textContent, /not secure erasure/u);
    assert.match(host.textContent, /owner-held archives were not affected/u);
    assert.match(host.textContent, /No portable restore candidates are registered/u);
    assert.equal(button("Discard this unactivated candidate"), undefined);
  } finally {
    await act(async () => { root.unmount(); });
    browser.close();
    if (originalFetch) Object.defineProperty(globalThis, "fetch", originalFetch);
    else delete globalThis.fetch;
    for (const [key, descriptor] of originalDOMGlobals) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
  }
});

test("portable restore review binds displayed sizes and reconciliation reads one exact transaction", async () => {
  const originalFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  const candidateID = "c".repeat(32);
  const transactionID = "1".repeat(32);
  const approvalID = "2".repeat(32);
  const review = {
    candidate_id: candidateID,
    vault_id: "synthetic-vault",
    snapshot_sha256: "a".repeat(64),
    prior_vault_sha256: "b".repeat(64),
    prior_vault_size_bytes: 4096,
    candidate_size_bytes: 2048,
    checkpoint_sequence: 9,
    checkpoint_sha256: "d".repeat(64),
    retention_policy_id: "bhg.portable-restore-retention",
    retention_policy_version: 1,
    retention_choice: "keep-displaced-encrypted-generation",
    retention_policy_sha256: "e".repeat(64),
    action_sha256: "f".repeat(64),
    activation_allowed: false,
    reviewed_at: "2026-11-17T15:00:00.000Z",
  };
  const prepared = {
    review,
    transaction_id: transactionID,
    approval_id: approvalID,
    owner_approval: {
      ceremony_id: "R".repeat(32),
      action: {
        action_id: `portable-restore:${transactionID}`,
        operation: "activate_portable_restore",
        account_identity: "synthetic-owner",
        payload_sha256: review.action_sha256,
        evidence_sha256: "9".repeat(64),
        policy_id: "portable-recovery-owner-restore-v1",
        policy_version: 1,
      },
      action_sha256: "8".repeat(64),
      options: { publicKey: { challenge: "AQIDBAUGBwgJCgsMDQ4PEA", rpId: "localhost", userVerification: "required" } },
      payload: review,
      evidence: { checkpoint_sha256: review.checkpoint_sha256 },
      expires_at: new Date(Date.now() + 60_000).toISOString(),
    },
  };
  const activation = {
    state: "committed",
    vault_id: review.vault_id,
    candidate_id: candidateID,
    snapshot_sha256: review.snapshot_sha256,
    fresh_export_required: true,
    older_archives_invalidated: false,
    older_archives_status: "not-invalidated",
    retention_choice: review.retention_choice,
    retention_policy_sha256: review.retention_policy_sha256,
    displaced_generation_retained: true,
    activation_available_in_product: false,
  };
  const requests = [];
  globalThis.fetch = async (url, init) => {
    requests.push({ url, init });
    if (url.endsWith("/review")) return new Response(JSON.stringify(prepared), { status: 201 });
    if (url.endsWith("/status")) return new Response(JSON.stringify({
      candidate_id: candidateID, transaction_id: transactionID, approval_id: approvalID,
      state: "authorization-pending-no-journal", action_sha256: review.action_sha256,
    }), { status: 200 });
    assert.equal(url, "/api/v1/storage/portable-restore/reconcile");
    return new Response(JSON.stringify({
      candidate_id: candidateID, transaction_id: transactionID, approval_id: approvalID,
      state: "committed", action_sha256: review.action_sha256, activation,
    }), { status: 200 });
  };
  try {
    const result = await recoveryModule.preparePortableRestoreOwnerAction(candidateID);
    assert.deepEqual(result, prepared);
    assert.deepEqual(JSON.parse(requests[0].init.body), {
      confirm_exact_restore: true,
      retention_choice: "keep-displaced-encrypted-generation",
    });
    assert.equal(requests[0].init.cache, "no-store");

    const pending = await recoveryModule.readPortableRestoreOwnerActionStatus(result);
    assert.equal(pending.state, "authorization-pending-no-journal");
    assert.deepEqual(JSON.parse(requests[1].init.body), {
      candidate_id: candidateID, transaction_id: transactionID, approval_id: approvalID,
      retention_choice: review.retention_choice,
    });
    assert.equal(requests[1].init.cache, "no-store");

    const reconciled = await recoveryModule.reconcilePortableRestoreOwnerAction(result);
    assert.equal(reconciled.state, "committed");
    assert.equal(reconciled.activation.displaced_generation_retained, true);
    assert.deepEqual(JSON.parse(requests[2].init.body), {
      candidate_id: candidateID, transaction_id: transactionID, approval_id: approvalID,
      retention_choice: review.retention_choice, confirm_continue_exact_transaction: true,
    });
  } finally {
    if (originalFetch) Object.defineProperty(globalThis, "fetch", originalFetch);
    else delete globalThis.fetch;
  }
});

test("portable restore rejects malformed evidence that would imply activation", async () => {
  const originalFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  globalThis.fetch = async () => new Response(JSON.stringify({ ...previewResult(), activation_allowed: true }), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });
  try {
    const file = new File([archiveBytes], "synthetic.bhgpr", { type: "application/vnd.bhg.portable-recovery" });
    await assert.rejects(recoveryModule.requestPortableRestorePreview(file, "a".repeat(64)), /incomplete quarantine evidence/u);
  } finally {
    if (originalFetch) Object.defineProperty(globalThis, "fetch", originalFetch);
    else delete globalThis.fetch;
  }
});

test("stale saved archives are shown as not opened and never described as quarantined", async () => {
  const originalFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  const browser = new Window();
  const stale = {
    ...previewResult(),
    preview: null,
    state: "stale",
    older_archives_status: "rejected-by-independent-checkpoint",
    blockers: ["The independently verified checkpoint is newer than this archive."],
  };
  let previewRequestStartedResolve;
  const previewRequestStarted = new Promise((resolve) => { previewRequestStartedResolve = resolve; });
  const originalDOMGlobals = new Map();
  const domGlobals = {
    window: browser,
    document: browser.document,
    navigator: browser.navigator,
    HTMLElement: browser.HTMLElement,
    Element: browser.Element,
    Node: browser.Node,
    Event: browser.Event,
    CustomEvent: browser.CustomEvent,
    MouseEvent: browser.MouseEvent,
    MutationObserver: browser.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
  };
  for (const [key, value] of Object.entries(domGlobals)) {
    originalDOMGlobals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }
  globalThis.fetch = async () => {
    previewRequestStartedResolve();
    return new Response(JSON.stringify(stale), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  const host = browser.document.createElement("div");
  browser.document.body.append(host);
  const root = createRoot(host);
  const button = (label) => [...host.querySelectorAll("button")].find((entry) => entry.textContent.trim() === label);
  try {
    await act(async () => { root.render(React.createElement(componentModule.PortableRecoveryPanel)); });
    const file = new File([archiveBytes], "stale-synthetic.bhgpr", { type: "application/vnd.bhg.portable-recovery" });
    const fileInput = host.querySelector('input[type="file"]');
    Object.defineProperty(fileInput, "files", { configurable: true, value: [file] });
    await act(async () => { fileInput.dispatchEvent(new browser.Event("change", { bubbles: true })); });
    const recoveryKeyInput = host.querySelector('input[type="password"]');
    await act(async () => {
      Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, "value").set.call(recoveryKeyInput, "a".repeat(64));
      recoveryKeyInput.dispatchEvent(new browser.Event("input", { bubbles: true }));
    });
    const consent = [...host.querySelectorAll("label")]
      .find((label) => label.textContent.includes("request BHG to authenticate it without changing the active vault."))
      ?.querySelector("input[type=checkbox]");
    assert.ok(consent);
    await act(async () => { consent.click(); });
    assert.equal(button("Preview archive in quarantine").disabled, false,
      `file=${Boolean(fileInput.files?.[0])} keyLength=${recoveryKeyInput.value.length} consent=${consent.checked}; selected file, key, and consent should enable the preview request`);
    await act(async () => {
      button("Preview archive in quarantine").click();
      await previewRequestStarted;
      await Promise.resolve();
    });
    assert.match(host.textContent, /Stale archive · not opened/u);
    assert.doesNotMatch(host.textContent, /Stale archive · quarantined/u);
    assert.match(host.textContent, /not opened; archive is stale/u);
    assert.equal(host.querySelector('[aria-label="Portable restore stale result"]') !== null, true);
    assert.equal(host.querySelector('[aria-label="Portable restore quarantine preview"]'), null);
  } finally {
    await act(async () => { root.unmount(); });
    browser.close();
    if (originalFetch) Object.defineProperty(globalThis, "fetch", originalFetch);
    else delete globalThis.fetch;
    for (const [key, descriptor] of originalDOMGlobals) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
  }
});

test("a stale archive is reported without fabricated quarantine details", () => {
  const stale = {
    ...previewResult(),
    preview: null,
    state: "stale",
    older_archives_status: "rejected-by-independent-checkpoint",
  };
  assert.equal(recoveryModule.isPortableRestorePreview(stale), true);
  assert.equal(recoveryModule.isPortableRestorePreview({ ...stale, preview: previewResult().preview }), false);
});
