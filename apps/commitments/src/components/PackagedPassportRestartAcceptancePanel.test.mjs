import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let panelModule;

const virtualReactPlugin = {
  name: "synthetic-passport-panel-test-runtime",
  enforce: "pre",
  resolveId(source) {
    if (source === "react") return "\0synthetic-passport-test-react";
    if (source === "react/jsx-runtime" || source === "react/jsx-dev-runtime") return "\0synthetic-passport-test-jsx";
    return null;
  },
  load(id) {
    if (id === "\0synthetic-passport-test-react") {
      return `
        const host = () => globalThis.__syntheticPassportHookHost;
        export function useState(initial) { return host().useState(initial); }
        export function useRef(initial) { return host().useRef(initial); }
        export function useCallback(callback, dependencies) { return host().useCallback(callback, dependencies); }
        export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }
      `;
    }
    if (id === "\0synthetic-passport-test-jsx") {
      return `
        export const Fragment = Symbol.for("react.fragment");
        const element = (type, props, key) => ({ type, props: props || {}, key });
        export const jsx = element;
        export const jsxs = element;
        export const jsxDEV = element;
      `;
    }
    return null;
  },
};

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    ssr: { noExternal: true },
    server: { middlewareMode: true, ws: false },
    plugins: [virtualReactPlugin],
  });
  panelModule = await vite.ssrLoadModule("/src/components/PackagedPassportRestartAcceptancePanel.tsx");
});

after(async () => {
  await vite?.close();
});

const basePath = "/api/v1/acceptance/passport/restart";
const ownerSessionStatusPath = "/api/v1/owner-session/status";
const sourceText = "Synthetic agreement excerpt: The service term is 30 days, with a written notice requirement.";
const messageText = "Synthetic review message: The service term is 30 days, with a written notice requirement.";
const quote = "The service term is 30 days,";
const sourceRef = "synth-passport-agreement-001";
const messageRef = "synth-passport-message-001";
const savedTitle = "BHG synthetic Passport restart acceptance";
const savedBody = "Owner-reviewed synthetic wording retained across the packaged service restart.";
const sha256 = (value) => createHash("sha256").update(value, "utf8").digest("hex");
const provenance = {
  source_id: "synth-passport-source-001",
  source_kind: "synthetic",
  source_ref: sourceRef,
  message_ref: messageRef,
  source_sha256: sha256(sourceText),
  message_sha256: sha256(messageText),
  start_byte: 26,
  end_byte: 54,
  quote_sha256: sha256(quote),
  capture_mode: "owner_selected",
  review_state: "owner_reviewed",
};

function snapshot(revision, items) {
  return {
    store_id: "pp-synthetic-restart-owner-01",
    revision,
    items,
    etag: `"passport-pp-synthetic-restart-owner-01-${revision}"`,
    retention: "persistent_database_candidate_unqualified",
    recovery: "restart_readback_unqualified",
    vault_qualification: "not_qualified",
  };
}

const emptySnapshot = snapshot(0, []);
const savedSnapshot = snapshot(1, [{
  id: "ctx-synthetic-restart-01",
  kind: "note",
  versions: [{
    number: 1,
    title: savedTitle,
    body: savedBody,
    saved_at: "2026-11-06T12:00:00Z",
    provenance,
  }],
}]);

function publicKeyOptions(challenge) {
  return { challenge, allowCredentials: [], timeout: 60_000, userVerification: "required" };
}

const ownerSessionOptions = { ceremony_id: "synthetic-owner-ceremony", options: { publicKey: publicKeyOptions("AQID") } };

function actionOptions(challengeID, challenge) {
  const digest = sha256(`synthetic action ${challengeID}`);
  return {
    ceremony_id: challengeID,
    action: {
      action_id: "bhg.synthetic.passport.restart.v1",
      operation: "passport.synthetic_item.save",
      account_identity: "synthetic-owner-session-only",
      payload_sha256: sha256("synthetic payload"),
      evidence_sha256: sha256("synthetic exact citation evidence"),
      policy_id: "bhg.passport_restart_acceptance.v1",
      policy_version: 1,
    },
    action_sha256: digest,
    options: { publicKey: publicKeyOptions(challenge) },
    payload: {
      kind: "note",
      title: savedTitle,
      body: savedBody,
      store_id: emptySnapshot.store_id,
      expected_revision: 0,
      provenance,
    },
    evidence: { source_text: sourceText, message_text: messageText, provenance },
    expires_at: "2026-11-06T12:02:00Z",
  };
}

function jsonResponse(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

function syntheticWindow(storage = new Map(), packagedOrigin = false) {
  return {
    atob: globalThis.atob.bind(globalThis),
    btoa: globalThis.btoa.bind(globalThis),
    location: { origin: packagedOrigin ? "http://localhost:8787" : "http://127.0.0.1:5173", search: "?view=workbench" },
    setTimeout(callback) { return setImmediate(callback); },
    sessionStorage: {
      getItem(key) { return storage.has(key) ? storage.get(key) : null; },
      setItem(key, value) { storage.set(key, String(value)); },
      removeItem(key) { storage.delete(key); },
    },
  };
}

function setGlobal(name, value, previousDescriptor) {
  Object.defineProperty(globalThis, name, {
    configurable: true,
    enumerable: previousDescriptor?.enumerable ?? true,
    writable: true,
    value,
  });
}

function createHookHost() {
  const states = [];
  const refs = [];
  const effectSlots = new Set();
  const cleanups = [];
  let cursor = 0;
  let pendingEffects = [];
  let unmounted = false;
  let setterCallsAfterUnmount = 0;
  const host = {
    useState(initial) {
      const slot = cursor++;
      if (!(slot in states)) states[slot] = typeof initial === "function" ? initial() : initial;
      return [states[slot], (next) => {
        if (unmounted) { setterCallsAfterUnmount += 1; return; }
        states[slot] = typeof next === "function" ? next(states[slot]) : next;
      }];
    },
    useRef(initial) {
      const slot = cursor++;
      if (!(slot in refs)) refs[slot] = { current: initial };
      return refs[slot];
    },
    useCallback(callback) {
      cursor += 1;
      return callback;
    },
    useEffect(effect) {
      const slot = cursor++;
      if (!effectSlots.has(slot)) {
        effectSlots.add(slot);
        pendingEffects.push(effect);
      }
    },
    render() {
      cursor = 0;
      globalThis.__syntheticPassportHookHost = host;
      return panelModule.PackagedPassportRestartAcceptancePanel();
    },
    async runEffects() {
      const effects = pendingEffects;
      pendingEffects = [];
      for (const effect of effects) {
        const cleanup = effect();
        if (typeof cleanup === "function") cleanups.push(cleanup);
      }
      await flushAsyncWork();
    },
    unmount() {
      unmounted = true;
      for (const cleanup of cleanups.splice(0).reverse()) cleanup();
    },
    get setterCallsAfterUnmount() { return setterCallsAfterUnmount; },
  };
  return host;
}

async function flushAsyncWork() {
  for (let turn = 0; turn < 8; turn += 1) await new Promise((resolve) => setImmediate(resolve));
}

function textContent(node) {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(textContent).join("");
  if (node.type === Symbol.for("react.fragment")) return textContent(node.props.children);
  return textContent(node.props?.children);
}

function findNode(root, predicate) {
  if (root == null || typeof root !== "object") return null;
  if (Array.isArray(root)) {
    for (const child of root) {
      const result = findNode(child, predicate);
      if (result) return result;
    }
    return null;
  }
  if (predicate(root)) return root;
  return findNode(root.props?.children, predicate);
}

function button(root, label) {
  const found = findNode(root, (node) => node.type === "button" && textContent(node).includes(label));
  assert.ok(found, `expected a button containing ${label}`);
  return found;
}

function checkboxFor(root, labelText) {
  const label = findNode(root, (node) => node.type === "label" && textContent(node).includes(labelText));
  assert.ok(label, `expected a label containing ${labelText}`);
  const input = findNode(label, (node) => node.type === "input" && node.props.type === "checkbox");
  assert.ok(input, `expected a checkbox in ${labelText}`);
  return input;
}

class SyntheticAuthenticatorResponse {
  constructor() {
    this.clientDataJSON = new Uint8Array([1, 2, 3]).buffer;
    this.authenticatorData = new Uint8Array([4, 5, 6]).buffer;
    this.signature = new Uint8Array([7, 8, 9]).buffer;
    this.userHandle = null;
  }
}

class SyntheticPublicKeyCredential {
  constructor() {
    this.id = "synthetic-credential-not-a-device";
    this.rawId = new Uint8Array([10, 11, 12]).buffer;
    this.type = "public-key";
    this.authenticatorAttachment = null;
    this.response = new SyntheticAuthenticatorResponse();
  }
  getClientExtensionResults() { return {}; }
}

test("packaged Passport panel reviews exact citation, requires synthetic confirmation, saves, and recovers by read only reload", async (t) => {
  const descriptors = new Map();
  for (const name of ["fetch", "navigator", "window", "PublicKeyCredential", "AuthenticatorAssertionResponse", "__syntheticPassportHookHost"]) {
    descriptors.set(name, Object.getOwnPropertyDescriptor(globalThis, name));
  }
  t.after(() => {
    for (const [name, descriptor] of descriptors) {
      if (descriptor) Object.defineProperty(globalThis, name, descriptor);
      else delete globalThis[name];
    }
  });

  let ownerVerified = false;
  let currentSnapshot = emptySnapshot;
  let readbackFailureStatus = 0;
  let optionsCalls = 0;
  let ownerSessionCompletionCalls = 0;
  let completionCalls = 0;
  let browserAttempts = 0;
  const calls = [];
  const browserOutcomes = [
    { errorName: "NotAllowedError", message: "WebAuthn is not supported on sites with TLS certificate errors." },
    { errorName: "AbortError", message: "The owner canceled the Windows Security prompt." },
    { errorName: "SecurityError", message: "Windows could not reach the authenticator." },
    { complete: true },
    { errorName: "NotAllowedError", message: "WebAuthn is not supported on sites with TLS certificate errors." },
    { errorName: "AbortError", message: "The owner canceled the Windows Security prompt." },
    { errorName: "OperationError", message: "The authenticator returned an unrelated save failure." },
    { complete: true },
    { complete: true },
  ];
  const savedCitation = `Source synth-passport-source-001 · ${sourceRef} · message ${messageRef} · bytes 26–54`;
  const actionChallenges = [
    actionOptions("synthetic-save-challenge-1", "BAUG"),
    actionOptions("synthetic-save-challenge-2", "BwgJ"),
    actionOptions("synthetic-save-challenge-3", "CQoL"),
    actionOptions("synthetic-save-challenge-4", "DA0O"),
  ];
  setGlobal("window", syntheticWindow(new Map(), true), descriptors.get("window"));
  setGlobal("PublicKeyCredential", SyntheticPublicKeyCredential, descriptors.get("PublicKeyCredential"));
  setGlobal("AuthenticatorAssertionResponse", SyntheticAuthenticatorResponse, descriptors.get("AuthenticatorAssertionResponse"));
  setGlobal("navigator", { credentials: {
    get() { throw new Error("the packaged origin must use the system-browser broker, not WebView credentials"); },
  } }, descriptors.get("navigator"));
  setGlobal("fetch", async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    const body = typeof init.body === "string" ? JSON.parse(init.body) : undefined;
    calls.push({ path, method, body, cache: init.cache });
    if (path === "/api/v1/_broker/owner-webauthn/start" && method === "POST") {
      browserAttempts += 1;
      assert.equal(body?.operation, "get", "owner-session and save confirmation use the ordinary packaged assertion broker");
      return jsonResponse({ handoff_id: `${"A".repeat(42)}${browserAttempts}` }, 202);
    }
    if (path.startsWith("/api/v1/_broker/owner-webauthn/result/") && method === "GET") {
      const outcome = browserOutcomes[browserAttempts - 1];
      assert.ok(outcome, "the test has an explicit result for every fresh broker attempt");
      if (outcome.complete) {
        return jsonResponse({ status: "complete", credential: {
          id: "AQID", rawId: "AQID", type: "public-key", authenticatorAttachment: "platform",
          clientExtensionResults: {}, response: { clientDataJSON: "e30", authenticatorData: "BwgJ", signature: "Cgs", userHandle: null },
        } });
      }
      return jsonResponse({
        status: "failed", error_name: outcome.errorName, error: `${outcome.errorName}: ${outcome.message}`,
      }, 409);
    }
    if (path === `${basePath}/status` && method === "GET") {
      return jsonResponse({ available: true, owner_session_required: true, data_class: "fixed_synthetic_fixture", qualification: "synthetic_only_unqualified" });
    }
    if (path === ownerSessionStatusPath && method === "GET") return jsonResponse({ verified: ownerVerified });
    if (path === "/api/v1/owner-session/options" && method === "POST") return jsonResponse(ownerSessionOptions);
    if (path === "/api/v1/owner-session/complete" && method === "POST") {
      ownerSessionCompletionCalls += 1;
      ownerVerified = true;
      return jsonResponse({ verified: true });
    }
    if (path === `${basePath}/readback` && method === "GET") {
      if (readbackFailureStatus) return jsonResponse({ error: "synthetic owner session expired" }, readbackFailureStatus);
      return jsonResponse(currentSnapshot);
    }
    if (path === `${basePath}/options` && method === "POST") {
      optionsCalls += 1;
      assert.equal(body?.confirm_exact_action, true, "the challenge is prepared only after exact source review");
      assert.ok(currentSnapshot.items.length === 0, "no item is created while preparing a challenge");
      return jsonResponse(actionChallenges[optionsCalls - 1]);
    }
    if (path === `${basePath}/cancel` && method === "POST") return jsonResponse({ cancelled: true });
    if (path === `${basePath}/complete` && method === "POST") {
      completionCalls += 1;
      assert.equal(body?.confirm_exact_action, true);
      assert.equal(body?.store_id, emptySnapshot.store_id);
      assert.equal(body?.expected_revision, 0);
      currentSnapshot = savedSnapshot;
      return jsonResponse({
        snapshot: savedSnapshot,
        passport_action_id: "bhg.synthetic.passport.restart.v1",
        passport_action_evidence: {
          action_sha256: actionChallenges[optionsCalls - 1].action_sha256,
          challenge_id: actionChallenges[optionsCalls - 1].ceremony_id,
          credential_sha256: sha256("synthetic authenticator credential fingerprint"),
          verified_at: "2026-11-06T12:00:00Z",
          expires_at: "2026-11-06T12:02:00Z",
        },
      });
    }
    return jsonResponse({ error: "unexpected synthetic panel request" }, 404);
  }, descriptors.get("fetch"));

  const host = createHookHost();
  let tree = host.render();
  assert.equal(tree, null, "the panel stays hidden until the installed endpoint reports the fixed synthetic fixture available");
  await host.runEffects();
  tree = host.render();
  assert.match(textContent(tree), /Use the ordinary installed BHG app to save one fixed synthetic note/);
  assert.ok(textContent(tree).includes("PRIVATE SYNTHETIC WORKFLOW · STORE UNQUALIFIED"));
  assert.match(textContent(tree), /fixed synthetic note|PRIVATE SYNTHETIC WORKFLOW/);
  assert.doesNotMatch(textContent(tree), /ctx-synthetic-restart-01/);
  assert.equal(calls.filter((call) => call.path === `${basePath}/options`).length, 0);

  button(tree, "Verify owner to recover Passport").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.match(textContent(tree), /BHG origin has a TLS certificate error/);
  assert.match(textContent(tree), /no owner session was established, and no protected action ran/);
  assert.doesNotMatch(textContent(tree), /canceled or timed out/);
  assert.equal(calls.filter((call) => call.path === "/api/v1/owner-session/complete").length, 0,
    "a certificate-origin refusal does not establish an owner session");

  button(tree, "Verify owner to recover Passport").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.match(textContent(tree), /Owner verification was canceled or timed out/);
  assert.match(textContent(tree), /No owner session was established and no protected item changed/);
  assert.doesNotMatch(textContent(tree), /TLS certificate error/);
  assert.equal(calls.filter((call) => call.path === "/api/v1/owner-session/complete").length, 0,
    "a genuine cancellation does not establish an owner session");

  button(tree, "Verify owner to recover Passport").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.match(textContent(tree), /Windows could not reach the authenticator/);
  assert.doesNotMatch(textContent(tree), /canceled or timed out|TLS certificate error/);
  assert.equal(ownerSessionCompletionCalls, 0, "an unrelated authenticator failure does not establish an owner session");

  button(tree, "Verify owner to recover Passport").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.match(textContent(tree), /exact synthetic wording, source citation, and empty store/);
  assert.equal(ownerSessionCompletionCalls, 1, "one fresh successful broker attempt completes owner verification once");
  assert.equal(browserAttempts, 4, "each owner-session retry creates a fresh one-use system-browser handoff");
  assert.ok(textContent(tree).includes(sourceText), "the full synthetic agreement excerpt is shown before any save challenge");
  assert.ok(textContent(tree).includes(messageText), "the full reviewed message is shown before any save challenge");
  const allHighlights = [];
  const collectHighlights = (node) => {
    if (node == null || typeof node !== "object") return;
    if (Array.isArray(node)) { for (const child of node) collectHighlights(child); return; }
    if (node.type === "mark") allHighlights.push(textContent(node));
    collectHighlights(node.props?.children);
  };
  collectHighlights(tree);
  assert.deepEqual(allHighlights, [quote, quote], "the exact selection is highlighted in both the source and message");
  assert.ok(textContent(tree).includes(sourceRef) && textContent(tree).includes(messageRef), "both source and message references are visible before the challenge");
  assert.ok(textContent(tree).includes(`UTF-8 bytes ${provenance.start_byte}–${provenance.end_byte}`), "the exact message UTF-8 byte range is visible before the challenge");
  assert.doesNotMatch(textContent(tree), /(?:\u00c2|\u00e2\u20ac|\u00c3|\ufffd)/u, "citation labels contain no mojibake or replacement characters");
  assert.equal(button(tree, "Prepare fresh owner confirmation").props.disabled, true, "source review is required before the first challenge");
  assert.equal(calls.filter((call) => call.path === `${basePath}/options`).length, 0);

  checkboxFor(tree, "I reviewed the exact synthetic wording, source citation, and empty store.").props.onChange({ target: { checked: true } });
  tree = host.render();
  button(tree, "Prepare fresh owner confirmation").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.equal(optionsCalls, 1);
  assert.ok(textContent(tree).includes(actionChallenges[0].action_sha256), "the exact action digest is displayed for review");
  assert.ok(textContent(tree).includes(actionChallenges[0].action.payload_sha256));
  assert.ok(textContent(tree).includes(actionChallenges[0].action.evidence_sha256));
  assert.equal(button(tree, "Confirm exact action").props.disabled, true, "challenge confirmation requires a separate exact-action review");

  checkboxFor(tree, "I reviewed this exact one-time save action and confirm it with Windows Hello or my FIDO authenticator.").props.onChange({ target: { checked: true } });
  tree = host.render();
  button(tree, "Confirm exact action").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.match(textContent(tree), /BHG origin has a TLS certificate error/);
  assert.match(textContent(tree), /No authenticator assertion was sent and the protected save did not run/);
  assert.doesNotMatch(textContent(tree), /Owner confirmation was canceled or timed out/);
  assert.equal(completionCalls, 0, "a TLS-origin refusal does not complete the owner action");
  assert.equal(calls.filter((call) => call.path === `${basePath}/cancel` && call.method === "POST").length, 1);
  assert.equal(currentSnapshot.items.length, 0, "the refused confirmation leaves the store empty");

  button(tree, "Prepare fresh owner confirmation").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.equal(optionsCalls, 2, "a new challenge is required after a TLS-origin refusal");
  assert.ok(textContent(tree).includes(actionChallenges[1].action_sha256));
  checkboxFor(tree, "I reviewed this exact one-time save action and confirm it with Windows Hello or my FIDO authenticator.").props.onChange({ target: { checked: true } });
  tree = host.render();
  button(tree, "Confirm exact action").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.match(textContent(tree), /Owner confirmation was canceled or timed out/);
  assert.doesNotMatch(textContent(tree), /TLS certificate error/);
  assert.equal(completionCalls, 0, "a genuine cancellation does not complete the owner action");
  assert.equal(calls.filter((call) => call.path === `${basePath}/cancel` && call.method === "POST").length, 2);
  assert.equal(currentSnapshot.items.length, 0, "the canceled confirmation leaves the store empty");

  button(tree, "Prepare fresh owner confirmation").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.equal(optionsCalls, 3, "a separate fresh challenge is required after cancellation");
  assert.ok(textContent(tree).includes(actionChallenges[2].action_sha256));
  checkboxFor(tree, "I reviewed this exact one-time save action and confirm it with Windows Hello or my FIDO authenticator.").props.onChange({ target: { checked: true } });
  tree = host.render();
  button(tree, "Confirm exact action").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.match(textContent(tree), /authenticator returned an unrelated save failure/);
  assert.doesNotMatch(textContent(tree), /Owner confirmation was canceled or timed out|TLS certificate error/);
  assert.equal(completionCalls, 0, "an unrelated broker failure does not complete the save");
  assert.equal(calls.filter((call) => call.path === `${basePath}/cancel` && call.method === "POST").length, 3);
  assert.equal(currentSnapshot.items.length, 0, "the unrelated failure leaves the store empty");

  button(tree, "Prepare fresh owner confirmation").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.equal(optionsCalls, 4, "a new explicit challenge is required after an unrelated failure");
  assert.ok(textContent(tree).includes(actionChallenges[3].action_sha256));
  checkboxFor(tree, "I reviewed this exact one-time save action and confirm it with Windows Hello or my FIDO authenticator.").props.onChange({ target: { checked: true } });
  tree = host.render();
  button(tree, "Confirm exact action").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.equal(completionCalls, 1);
  assert.equal(browserAttempts, 8, "each save retry uses a fresh one-use system-browser handoff");
  assert.match(textContent(tree), /The exact synthetic Passport item was saved and read back from the service store/);
  assert.match(textContent(tree), /ctx-synthetic-restart-01/);
  assert.match(textContent(tree), /Service readback/);
  assert.match(textContent(tree), /synth-passport-agreement-001/);
  assert.match(textContent(tree), /synth-passport-message-001/);
  assert.match(textContent(tree), /Source SHA-256/);
  assert.match(textContent(tree), /message SHA-256/);
  assert.match(textContent(tree), /quote SHA-256/);
  assert.ok(textContent(tree).includes(savedCitation), "saved readback presents the exact source ID, refs, and byte range");
  assert.doesNotMatch(textContent(tree), /(?:\u00c2|\u00e2\u20ac|\u00c3|\ufffd)/u, "saved provenance labels contain no mojibake or replacement characters");
  assert.match(textContent(tree), /restart_readback_unqualified/);
  assert.match(textContent(tree), /vault not_qualified/);
  assert.equal(savedSnapshot.items[0].versions[0].provenance.start_byte, 26);
  assert.equal(savedSnapshot.items[0].versions[0].provenance.end_byte, 54);

  const beforeReload = calls.length;
  ownerVerified = true;
  const reloadHost = createHookHost();
  assert.equal(reloadHost.render(), null);
  await reloadHost.runEffects();
  const recoveredTree = reloadHost.render();
  assert.match(textContent(recoveredTree), /ctx-synthetic-restart-01/);
  assert.match(textContent(recoveredTree), /synth-passport-agreement-001/);
  assert.match(textContent(recoveredTree), /synth-passport-message-001/);
  assert.match(textContent(recoveredTree), /version 1/);
  assert.ok(textContent(recoveredTree).includes(savedCitation), "a fresh panel mount recovers the same exact citation and byte range with the saved item");
  const reloadCalls = calls.slice(beforeReload);
  assert.ok(reloadCalls.length > 0 && reloadCalls.every((call) => call.method === "GET"), "fresh panel mount recovers only through read-only status and store GETs");
  assert.equal(reloadCalls.some((call) => call.path === `${basePath}/options` || call.path === `${basePath}/complete`), false);
  assert.equal(completionCalls, 1, "reload does not repeat the owner action");
  assert.ok(calls.every((call) => call.cache === "no-store" || call.path === `${basePath}/status`), "service reads avoid browser cache reuse");

  const protectedWritesBeforeExpiry = calls.filter((call) => call.method === "POST" &&
    (call.path === `${basePath}/options` || call.path === `${basePath}/complete`)).length;
  ownerVerified = false;
  readbackFailureStatus = 401;
  button(tree, "Refresh service readback").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.match(textContent(tree), /Verify the BHG owner through the installed package/);
  assert.match(textContent(tree), /previous Passport readback was cleared/);
  assert.match(textContent(tree), /No protected write was repeated/);
  assert.doesNotMatch(textContent(tree), /ctx-synthetic-restart-01/, "expired-session readback failure removes the stale item from the panel");
  assert.equal(textContent(tree).includes(savedCitation), false, "failed readback does not leave the previous source citation cached in the panel");
  assert.ok(button(tree, "Verify owner to recover Passport"), "the UI offers owner re-verification as the recovery path");
  assert.equal(findNode(tree, (node) => node.type === "button" && textContent(node).includes("Prepare fresh owner confirmation")), null,
    "the stale revision cannot be used to prepare another action");
  assert.equal(calls.filter((call) => call.method === "POST" &&
    (call.path === `${basePath}/options` || call.path === `${basePath}/complete`)).length, protectedWritesBeforeExpiry,
  "readback failure sends no protected action request");

  readbackFailureStatus = 0;
  button(tree, "Verify owner to recover Passport").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.match(textContent(tree), /ctx-synthetic-restart-01/, "successful re-verification restores the exact item through a fresh GET");
  assert.match(textContent(tree), /synth-passport-agreement-001/);
  assert.ok(textContent(tree).includes(savedCitation), "fresh owner verification restores the exact source citation through readback");
  assert.equal(browserAttempts, 9, "owner re-verification after readback expiry starts another one-use broker flow");
  assert.equal(calls.filter((call) => call.method === "POST" &&
    (call.path === `${basePath}/options` || call.path === `${basePath}/complete`)).length, protectedWritesBeforeExpiry,
  "owner-session recovery performs readback only and never repeats the save");

  const corruptedReadback = JSON.parse(JSON.stringify(savedSnapshot));
  corruptedReadback.items[0].versions[0].provenance.message_sha256 = "0".repeat(64);
  currentSnapshot = corruptedReadback;
  button(tree, "Refresh service readback").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.doesNotMatch(textContent(tree), /ctx-synthetic-restart-01|Service readback/,
    "a newly mismatched citation clears the previously rendered item and receipt");
  assert.equal(textContent(tree).includes(savedCitation), false, "corrupt source readback cannot leave the previous citation visible");
  assert.match(textContent(tree), /previous Passport readback was cleared/);
  assert.equal(findNode(tree, (node) => node.props?.className === "packaged-passport-acceptance__saved"), null);
  assert.equal(calls.filter((call) => call.method === "POST" &&
    (call.path === `${basePath}/options` || call.path === `${basePath}/complete`)).length, protectedWritesBeforeExpiry,
  "rejecting a corrupt refresh performs no action or save replay");
});

test("packaged Passport readback rejects unrelated, malformed, mismatched, or empty-after-save snapshots", async (t) => {
  const descriptors = new Map();
  for (const name of ["fetch", "window", "__syntheticPassportHookHost"]) {
    descriptors.set(name, Object.getOwnPropertyDescriptor(globalThis, name));
  }
  t.after(() => {
    for (const [name, descriptor] of descriptors) {
      if (descriptor) Object.defineProperty(globalThis, name, descriptor);
      else delete globalThis[name];
    }
  });

  const badTitle = JSON.parse(JSON.stringify(savedSnapshot));
  badTitle.items[0].versions[0].title = "Unrelated item";
  const badBody = JSON.parse(JSON.stringify(savedSnapshot));
  badBody.items[0].versions[0].body = "Different saved wording";
  const badTopic = JSON.parse(JSON.stringify(savedSnapshot));
  badTopic.items[0].versions[0].topic = "not part of the fixed fixture";
  const badSourceReference = JSON.parse(JSON.stringify(savedSnapshot));
  badSourceReference.items[0].versions[0].provenance.source_ref = "synth-other-agreement";
  const badReference = JSON.parse(JSON.stringify(savedSnapshot));
  badReference.items[0].versions[0].provenance.message_ref = "synth-other-message";
  const badRange = JSON.parse(JSON.stringify(savedSnapshot));
  badRange.items[0].versions[0].provenance.end_byte = 55;
  const badReviewState = JSON.parse(JSON.stringify(savedSnapshot));
  badReviewState.items[0].versions[0].provenance.review_state = "pending";
  const badDigest = JSON.parse(JSON.stringify(savedSnapshot));
  badDigest.items[0].versions[0].provenance.source_sha256 = "0".repeat(64);
  const malformedDigest = JSON.parse(JSON.stringify(savedSnapshot));
  malformedDigest.items[0].versions[0].provenance.quote_sha256 = "not-a-sha256";
  const extraVersion = JSON.parse(JSON.stringify(savedSnapshot));
  extraVersion.items[0].versions.push({ ...extraVersion.items[0].versions[0], number: 2 });
  const badETag = JSON.parse(JSON.stringify(savedSnapshot));
  badETag.etag = '"passport-wrong-store-1"';

  const cases = [
    { name: "unrelated title", value: badTitle },
    { name: "unrelated body", value: badBody },
    { name: "unexpected topic", value: badTopic },
    { name: "mismatched source reference", value: badSourceReference },
    { name: "mismatched message reference", value: badReference },
    { name: "mismatched byte range", value: badRange },
    { name: "unreviewed citation", value: badReviewState },
    { name: "different but well-formed source digest", value: badDigest },
    { name: "malformed quote digest", value: malformedDigest },
    { name: "multiple versions", value: extraVersion },
    { name: "mismatched store ETag", value: badETag },
    { name: "empty after a save attempt", value: emptySnapshot, saveAttempted: true },
  ];

  for (const scenario of cases) {
    const storage = new Map();
    if (scenario.saveAttempted) storage.set("bhg.synthetic.passport.restart.save-attempted.v1", "1");
    setGlobal("window", syntheticWindow(storage), descriptors.get("window"));
    let protectedWrites = 0;
    setGlobal("fetch", async (input, init = {}) => {
      const path = String(input);
      const method = init.method ?? "GET";
      if (path === `${basePath}/status` && method === "GET") {
        return jsonResponse({ available: true, owner_session_required: true, data_class: "fixed_synthetic_fixture", qualification: "synthetic_only_unqualified" });
      }
      if (path === ownerSessionStatusPath && method === "GET") return jsonResponse({ verified: true });
      if (path === `${basePath}/readback` && method === "GET") return jsonResponse(scenario.value);
      if (method === "POST") protectedWrites += 1;
      return jsonResponse({ error: `unexpected request ${method} ${path}` }, 404);
    }, descriptors.get("fetch"));

    const host = createHookHost();
    assert.equal(host.render(), null, `${scenario.name}: initial render waits for capability status`);
    await host.runEffects();
    const tree = host.render();
    assert.match(textContent(tree), /fixed synthetic Passport item and exact citation/,
      `${scenario.name}: invalid service data is explained as a failed exact readback`);
    assert.doesNotMatch(textContent(tree), /ctx-synthetic-restart-01|Service readback|Owner verification receipt/,
      `${scenario.name}: no unverified item or receipt remains visible`);
    assert.equal(findNode(tree, (node) => node.type === "button" && textContent(node).includes("Prepare fresh owner confirmation")), null,
      `${scenario.name}: the invalid snapshot cannot authorize a new action`);
    assert.equal(protectedWrites, 0, `${scenario.name}: invalid readback causes no protected write`);
    host.unmount();
  }
});

test("lost completion response recovers the saved item by readback without cancel or replay", async (t) => {
  const descriptors = new Map();
  for (const name of ["fetch", "navigator", "window", "PublicKeyCredential", "AuthenticatorAssertionResponse", "__syntheticPassportHookHost"]) {
    descriptors.set(name, Object.getOwnPropertyDescriptor(globalThis, name));
  }
  t.after(() => {
    for (const [name, descriptor] of descriptors) {
      if (descriptor) Object.defineProperty(globalThis, name, descriptor);
      else delete globalThis[name];
    }
  });

  let ownerVerified = false;
  let currentSnapshot = emptySnapshot;
  let completionCalls = 0;
  let cancelCalls = 0;
  let readbackCalls = 0;
  const calls = [];
  const challenge = actionOptions("synthetic-save-response-lost", "BAUG");
  setGlobal("window", syntheticWindow(), descriptors.get("window"));
  setGlobal("PublicKeyCredential", SyntheticPublicKeyCredential, descriptors.get("PublicKeyCredential"));
  setGlobal("AuthenticatorAssertionResponse", SyntheticAuthenticatorResponse, descriptors.get("AuthenticatorAssertionResponse"));
  setGlobal("navigator", { credentials: {
    async get(options) {
      assert.ok(options?.publicKey?.challenge instanceof ArrayBuffer, "owner and action challenges are decoded before synthetic assertions");
      return new SyntheticPublicKeyCredential();
    },
  } }, descriptors.get("navigator"));
  setGlobal("fetch", async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    const body = typeof init.body === "string" ? JSON.parse(init.body) : undefined;
    calls.push({ path, method, body, cache: init.cache });
    if (path === `${basePath}/status` && method === "GET") {
      return jsonResponse({ available: true, owner_session_required: true, data_class: "fixed_synthetic_fixture", qualification: "synthetic_only_unqualified" });
    }
    if (path === ownerSessionStatusPath && method === "GET") return jsonResponse({ verified: ownerVerified });
    if (path === "/api/v1/owner-session/options" && method === "POST") return jsonResponse(ownerSessionOptions);
    if (path === "/api/v1/owner-session/complete" && method === "POST") {
      ownerVerified = true;
      return jsonResponse({ verified: true });
    }
    if (path === `${basePath}/readback` && method === "GET") {
      readbackCalls += 1;
      return jsonResponse(currentSnapshot);
    }
    if (path === `${basePath}/options` && method === "POST") return jsonResponse(challenge);
    if (path === `${basePath}/complete` && method === "POST") {
      completionCalls += 1;
      assert.equal(body?.ceremony_id, challenge.ceremony_id);
      assert.equal(body?.confirm_exact_action, true);
      currentSnapshot = savedSnapshot;
      throw new TypeError("Synthetic transport dropped the successful completion response");
    }
    if (path === `${basePath}/cancel` && method === "POST") {
      cancelCalls += 1;
      return jsonResponse({ cancelled: true });
    }
    return jsonResponse({ error: `unexpected request ${method} ${path}` }, 404);
  }, descriptors.get("fetch"));

  const host = createHookHost();
  assert.equal(host.render(), null);
  await host.runEffects();
  let tree = host.render();
  button(tree, "Verify owner to recover Passport").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  checkboxFor(tree, "I reviewed the exact synthetic wording, source citation, and empty store.").props.onChange({ target: { checked: true } });
  tree = host.render();
  button(tree, "Prepare fresh owner confirmation").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  checkboxFor(tree, "I reviewed this exact one-time save action and confirm it with Windows Hello or my FIDO authenticator.").props.onChange({ target: { checked: true } });
  tree = host.render();
  button(tree, "Confirm exact action").props.onClick();
  await flushAsyncWork();
  tree = host.render();

  assert.equal(completionCalls, 1, "the exact action is submitted exactly once");
  assert.equal(cancelCalls, 0, "an uncertain completion is not followed by a second write to cancel it");
  assert.equal(readbackCalls, 2, "after the lost response, the panel performs one fresh store readback");
  assert.match(textContent(tree), /Fresh service readback found the saved item/);
  assert.match(textContent(tree), /ctx-synthetic-restart-01/);
  assert.ok(textContent(tree).includes(savedTitle));
  assert.ok(textContent(tree).includes(sourceRef), "readback identifies the exact source reference");
  assert.ok(textContent(tree).includes(messageRef), "readback identifies the exact message reference");
  assert.match(textContent(tree), /Source SHA-256/);
  assert.match(textContent(tree), /message SHA-256/);
  assert.match(textContent(tree), /quote SHA-256/);
  const completeIndex = calls.findIndex((call) => call.path === `${basePath}/complete` && call.method === "POST");
  assert.ok(completeIndex >= 0);
  assert.deepEqual(calls.slice(completeIndex + 1).map(({ method, path }) => `${method} ${path}`), [
    `GET ${basePath}/readback`,
  ], "the uncertain result is resolved only by a no-store GET, without cancellation or action replay");
  assert.equal(calls.filter((call) => call.path === `${basePath}/complete` && call.method === "POST").length, 1);
  assert.ok(calls.slice(completeIndex + 1).every((call) => call.method === "GET" && call.cache === "no-store"));
});

test("expired Passport action challenge clears result state and requires an explicitly prepared fresh challenge", async (t) => {
  const descriptors = new Map();
  for (const name of ["fetch", "navigator", "window", "PublicKeyCredential", "AuthenticatorAssertionResponse", "__syntheticPassportHookHost"]) {
    descriptors.set(name, Object.getOwnPropertyDescriptor(globalThis, name));
  }
  t.after(() => {
    for (const [name, descriptor] of descriptors) {
      if (descriptor) Object.defineProperty(globalThis, name, descriptor);
      else delete globalThis[name];
    }
  });

  let currentSnapshot = emptySnapshot;
  let optionsCalls = 0;
  let completionCalls = 0;
  let cancelCalls = 0;
  let readbackCalls = 0;
  const calls = [];
  const challenges = [
    { ...actionOptions("synthetic-expired-save-challenge", "BAUG"), expires_at: "2026-11-05T12:00:00Z" },
    actionOptions("synthetic-fresh-save-challenge", "BwgJ"),
  ];
  setGlobal("window", syntheticWindow(), descriptors.get("window"));
  setGlobal("PublicKeyCredential", SyntheticPublicKeyCredential, descriptors.get("PublicKeyCredential"));
  setGlobal("AuthenticatorAssertionResponse", SyntheticAuthenticatorResponse, descriptors.get("AuthenticatorAssertionResponse"));
  setGlobal("navigator", { credentials: { async get() { return new SyntheticPublicKeyCredential(); } } }, descriptors.get("navigator"));
  setGlobal("fetch", async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    const body = typeof init.body === "string" ? JSON.parse(init.body) : undefined;
    calls.push({ path, method, body });
    if (path === `${basePath}/status` && method === "GET") {
      return jsonResponse({ available: true, owner_session_required: true, data_class: "fixed_synthetic_fixture", qualification: "synthetic_only_unqualified" });
    }
    if (path === ownerSessionStatusPath && method === "GET") return jsonResponse({ verified: true });
    if (path === `${basePath}/readback` && method === "GET") {
      readbackCalls += 1;
      return jsonResponse(currentSnapshot);
    }
    if (path === `${basePath}/options` && method === "POST") {
      optionsCalls += 1;
      assert.equal(body?.confirm_exact_action, true);
      assert.equal(currentSnapshot.items.length, 0, "preparing a challenge never saves an item");
      return jsonResponse(challenges[optionsCalls - 1]);
    }
    if (path === `${basePath}/complete` && method === "POST") {
      completionCalls += 1;
      assert.equal(body?.ceremony_id, challenges[optionsCalls - 1].ceremony_id);
      return jsonResponse({ error: "synthetic challenge expired" }, 410);
    }
    if (path === `${basePath}/cancel` && method === "POST") {
      cancelCalls += 1;
      return jsonResponse({ cancelled: true });
    }
    return jsonResponse({ error: `unexpected synthetic request ${method} ${path}` }, 404);
  }, descriptors.get("fetch"));

  const host = createHookHost();
  assert.equal(host.render(), null);
  await host.runEffects();
  let tree = host.render();
  checkboxFor(tree, "I reviewed the exact synthetic wording, source citation, and empty store.").props.onChange({ target: { checked: true } });
  tree = host.render();
  button(tree, "Prepare fresh owner confirmation").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.ok(textContent(tree).includes(challenges[0].action_sha256), "the first exact challenge is shown for review");
  checkboxFor(tree, "I reviewed this exact one-time save action and confirm it with Windows Hello or my FIDO authenticator.").props.onChange({ target: { checked: true } });
  tree = host.render();
  button(tree, "Confirm exact action").props.onClick();
  await flushAsyncWork();
  tree = host.render();

  assert.equal(completionCalls, 1, "the expired challenge results in exactly one completion request");
  assert.equal(optionsCalls, 1, "the panel does not automatically prepare a replacement challenge");
  assert.equal(cancelCalls, 0, "a completion attempt is not followed by a cancel write");
  assert.equal(readbackCalls, 2, "the failure path checks current service state once after completion");
  assert.equal(currentSnapshot.items.length, 0, "the rejected challenge leaves the synthetic store empty");
  assert.equal(findNode(tree, (node) => node.props?.className === "packaged-passport-acceptance__saved"), null,
    "the failed challenge leaves no optimistic saved-item or receipt panel");
  assert.doesNotMatch(textContent(tree), /Service readback|Owner verification receipt/);
  assert.match(textContent(tree), /expired|no longer active/i, "the owner gets an actionable explanation of the invalid challenge");
  assert.match(textContent(tree), /No second save was submitted/i);
  assert.ok(button(tree, "Prepare fresh owner confirmation"), "a new action must be explicitly prepared after reviewing the current empty readback");

  button(tree, "Prepare fresh owner confirmation").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.equal(optionsCalls, 2, "only the owner's explicit action requests a new challenge");
  assert.ok(textContent(tree).includes(challenges[1].action_sha256), "the replacement challenge has a distinct exact action digest");
  assert.equal(button(tree, "Confirm exact action").props.disabled, true, "the fresh action requires a separate review before submission");
  assert.equal(completionCalls, 1, "preparing the fresh challenge does not resubmit the expired action");
  assert.equal(calls.filter((call) => call.path === `${basePath}/complete`).length, 1);
});

test("fresh mount hides the prior readback until a new owner assertion and does not replay the Passport save", async (t) => {
  const descriptors = new Map();
  for (const name of ["fetch", "navigator", "window", "PublicKeyCredential", "AuthenticatorAssertionResponse", "__syntheticPassportHookHost"]) {
    descriptors.set(name, Object.getOwnPropertyDescriptor(globalThis, name));
  }
  t.after(() => {
    for (const [name, descriptor] of descriptors) {
      if (descriptor) Object.defineProperty(globalThis, name, descriptor);
      else delete globalThis[name];
    }
  });

  const persistedSourceRef = sourceRef;
  const persistedMessageRef = messageRef;
  const persistedItemID = savedSnapshot.items[0].id;
  const persistedTitle = savedTitle;
  const persistedBody = savedBody;
  const persistedSnapshot = savedSnapshot;
  let ownerVerified = false;
  let assertionCalls = 0;
  let ownerOptionsCalls = 0;
  let ownerCompleteCalls = 0;
  let readbackCalls = 0;
  let passportOptionsCalls = 0;
  let passportCompleteCalls = 0;
  const calls = [];
  setGlobal("window", syntheticWindow(), descriptors.get("window"));
  setGlobal("PublicKeyCredential", SyntheticPublicKeyCredential, descriptors.get("PublicKeyCredential"));
  setGlobal("AuthenticatorAssertionResponse", SyntheticAuthenticatorResponse, descriptors.get("AuthenticatorAssertionResponse"));
  setGlobal("navigator", { credentials: {
    async get(options) {
      assertionCalls += 1;
      assert.ok(options?.publicKey?.challenge instanceof ArrayBuffer, "fresh owner ceremony receives the decoded challenge");
      return new SyntheticPublicKeyCredential();
    },
  } }, descriptors.get("navigator"));
  setGlobal("fetch", async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    calls.push({ path, method, cache: init.cache, credentials: init.credentials });
    if (path === `${basePath}/status` && method === "GET") {
      return jsonResponse({ available: true, owner_session_required: true, data_class: "fixed_synthetic_fixture", qualification: "synthetic_only_unqualified" });
    }
    if (path === ownerSessionStatusPath && method === "GET") return jsonResponse({ verified: ownerVerified });
    if (path === "/api/v1/owner-session/options" && method === "POST") {
      ownerOptionsCalls += 1;
      return jsonResponse(ownerSessionOptions);
    }
    if (path === "/api/v1/owner-session/complete" && method === "POST") {
      ownerCompleteCalls += 1;
      ownerVerified = true;
      return jsonResponse({ verified: true });
    }
    if (path === `${basePath}/readback` && method === "GET") {
      readbackCalls += 1;
      return ownerVerified ? jsonResponse(persistedSnapshot) : jsonResponse({ error: "old owner session expired" }, 401);
    }
    if (path === `${basePath}/options` && method === "POST") {
      passportOptionsCalls += 1;
      return jsonResponse({ error: "save challenge must not be requested during recovery" }, 409);
    }
    if (path === `${basePath}/complete` && method === "POST") {
      passportCompleteCalls += 1;
      return jsonResponse({ error: "save must not be replayed during recovery" }, 409);
    }
    return jsonResponse({ error: "unexpected synthetic recovery request" }, 404);
  }, descriptors.get("fetch"));

  const host = createHookHost();
  assert.equal(host.render(), null, "the remounted panel begins without saved-item state");
  await host.runEffects();
  let tree = host.render();
  assert.match(textContent(tree), /Verify owner to recover Passport/);
  assert.doesNotMatch(textContent(tree), new RegExp(persistedItemID));
  assert.doesNotMatch(textContent(tree), /Service readback|Owner verification receipt/);
  assert.equal(findNode(tree, (node) => node.props?.className === "packaged-passport-acceptance__saved"), null,
    "the fixed fixture citation may be reviewed, but prior stored-item readback remains hidden");
  assert.equal(readbackCalls, 0, "an unverified old session does not reach the protected readback endpoint");
  assert.equal(passportOptionsCalls, 0);
  assert.equal(passportCompleteCalls, 0);
  assert.equal(button(tree, "Refresh service readback").props.disabled, true, "readback remains disabled until owner verification");

  const beforeAssertion = calls.length;
  button(tree, "Verify owner to recover Passport").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.equal(ownerOptionsCalls, 1, "a fresh owner-session challenge is required after the old session expires");
  assert.equal(assertionCalls, 1, "a fresh synthetic authenticator assertion occurs before readback");
  assert.equal(ownerCompleteCalls, 1);
  assert.equal(readbackCalls, 1);
  assert.ok(textContent(tree).includes(persistedItemID));
  assert.ok(textContent(tree).includes(persistedTitle));
  assert.ok(textContent(tree).includes(persistedBody));
  assert.ok(textContent(tree).includes("synth-passport-source-001"));
  assert.ok(textContent(tree).includes(persistedSourceRef));
  assert.ok(textContent(tree).includes(persistedMessageRef));
  assert.match(textContent(tree), /Service readback/);
  assert.equal(passportOptionsCalls, 0, "recovery does not prepare a duplicate Passport save challenge");
  assert.equal(passportCompleteCalls, 0, "recovery does not repeat the protected Passport save");
  assert.deepEqual(calls.slice(beforeAssertion).map(({ method, path }) => `${method} ${path}`), [
    "POST /api/v1/owner-session/options",
    "POST /api/v1/owner-session/complete",
    `GET ${basePath}/readback`,
  ], "the exact persisted citation appears only after new owner assertion and GET readback");
  assert.ok(calls.every((call) => call.cache === "no-store" && call.credentials === "same-origin"));
});

test("packaged Passport status denial and failure stay visibly locked until a read-only status retry succeeds", async (t) => {
  const descriptors = new Map();
  for (const name of ["fetch", "navigator", "window", "PublicKeyCredential", "AuthenticatorAssertionResponse", "__syntheticPassportHookHost"]) {
    descriptors.set(name, Object.getOwnPropertyDescriptor(globalThis, name));
  }
  t.after(() => {
    for (const [name, descriptor] of descriptors) {
      if (descriptor) Object.defineProperty(globalThis, name, descriptor);
      else delete globalThis[name];
    }
  });

  let statusMode = "denied";
  let ownerVerified = false;
  const calls = [];
  setGlobal("fetch", async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    calls.push({ path, method, cache: init.cache, credentials: init.credentials });
    if (path === `${basePath}/status` && method === "GET") {
      if (statusMode === "unavailable") return jsonResponse({ error: "synthetic status unavailable" }, 503);
      if (statusMode === "denied") return jsonResponse({ available: true, owner_session_required: false, data_class: "fixed_synthetic_fixture", qualification: "synthetic_only_unqualified" });
      return jsonResponse({ available: true, owner_session_required: true, data_class: "fixed_synthetic_fixture", qualification: "synthetic_only_unqualified" });
    }
    if (path === ownerSessionStatusPath && method === "GET") return jsonResponse({ verified: ownerVerified });
    return jsonResponse({ error: "unexpected synthetic request" }, 404);
  }, descriptors.get("fetch"));

  const host = createHookHost();
  assert.equal(host.render(), null, "initial status checking does not expose the sample before verification");
  await host.runEffects();
  let tree = host.render();
  assert.match(textContent(tree), /Passport acceptance is locked/);
  assert.match(textContent(tree), /did not confirm the fixed synthetic-only workflow/);
  assert.match(textContent(tree), /Real Passport data and Gmail access remain disabled/);
  assert.doesNotMatch(textContent(tree), /Owner-reviewed synthetic wording retained|synth-passport-agreement-001|synth-passport-message-001/,
    "a denied capability cannot expose fixture content or citation");
  assert.ok(button(tree, "Retry service status"));
  assert.equal(findNode(tree, (node) => node.type === "button" && /Verify owner|Prepare fresh owner|Confirm exact action/u.test(textContent(node))), null,
    "owner and action controls remain hidden while the endpoint denies the fixed fixture");
  assert.deepEqual(calls.map(({ path, method }) => `${method} ${path}`), [`GET ${basePath}/status`]);

  statusMode = "unavailable";
  button(tree, "Retry service status").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.match(textContent(tree), /synthetic Passport status is unavailable \(HTTP 503\)/);
  assert.match(textContent(tree), /No Passport content was read/);
  assert.doesNotMatch(textContent(tree), /ctx-synthetic-restart-01|synth-passport-agreement-001/);
  assert.ok(button(tree, "Retry service status"));
  assert.equal(calls.filter((call) => call.path === `${basePath}/readback`).length, 0);
  assert.equal(calls.filter((call) => call.path === ownerSessionStatusPath).length, 0);

  statusMode = "available";
  button(tree, "Retry service status").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.match(textContent(tree), /fixed synthetic note/);
  assert.ok(button(tree, "Verify owner to recover Passport"), "owner verification appears only after the fixed synthetic capability is confirmed");
  assert.equal(calls.filter((call) => call.path === `${basePath}/status`).length, 3);
  assert.equal(calls.filter((call) => call.path === ownerSessionStatusPath).length, 1);
  assert.equal(calls.some((call) => call.path === `${basePath}/readback` || call.path === `${basePath}/options` || call.path === `${basePath}/complete`), false,
    "status retry does not read Passport content or prepare/complete an owner action");
  assert.ok(calls.every((call) => call.method === "GET" && call.cache === "no-store" && call.credentials === "same-origin"),
    "denial recovery performs only no-store same-origin GETs");
  const buttons = [];
  const collectButtons = (node) => {
    if (node == null || typeof node !== "object") return;
    if (Array.isArray(node)) { node.forEach(collectButtons); return; }
    if (node.type === "button") buttons.push(textContent(node));
    collectButtons(node.props?.children);
  };
  collectButtons(tree);
  assert.ok(buttons.every((label) => !/Gmail|real data|import/iu.test(label)), "the synthetic panel has no real-data or Gmail action controls");
});

test("stale status, owner-session, and readback responses cannot update state after unmount", async (t) => {
  const descriptor = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  t.after(() => {
    if (descriptor) Object.defineProperty(globalThis, "fetch", descriptor);
    else delete globalThis.fetch;
  });

  const fixedStatus = { available: true, owner_session_required: true, data_class: "fixed_synthetic_fixture", qualification: "synthetic_only_unqualified" };
  const pendingResponse = () => {
    let resolve;
    const promise = new Promise((complete) => { resolve = complete; });
    return { promise, resolve: (value) => resolve(value) };
  };

  for (const stopAt of ["status", "owner-session", "readback"]) {
    const pending = pendingResponse();
    const calls = [];
    let pendingSignal;
    setGlobal("fetch", async (input, init = {}) => {
      const path = String(input);
      const method = init.method ?? "GET";
      calls.push({ path, method });
      if (path === `${basePath}/status`) {
        if (stopAt === "status") { pendingSignal = init.signal; return pending.promise; }
        return jsonResponse(fixedStatus);
      }
      if (path === ownerSessionStatusPath) {
        if (stopAt === "owner-session") { pendingSignal = init.signal; return pending.promise; }
        return jsonResponse({ verified: true });
      }
      if (path === `${basePath}/readback`) {
        pendingSignal = init.signal;
        return pending.promise;
      }
      throw new Error(`Unexpected synthetic request after ${stopAt}: ${method} ${path}`);
    }, descriptor);

    const host = createHookHost();
    assert.equal(host.render(), null, `${stopAt} check starts without showing the fixture`);
    await host.runEffects();
    assert.ok(pendingSignal, `${stopAt} request should be in flight; calls=${JSON.stringify(calls)}`);
    host.unmount();
    assert.equal(pendingSignal.aborted, true, `${stopAt} request signal is aborted during unmount`);

    if (stopAt === "status") pending.resolve(jsonResponse(fixedStatus));
    else if (stopAt === "owner-session") pending.resolve(jsonResponse({ verified: true }));
    else pending.resolve(jsonResponse(emptySnapshot));
    await flushAsyncWork();

    assert.equal(host.setterCallsAfterUnmount, 0, `${stopAt} response must not invoke state setters after unmount`);
    const expectedPaths = stopAt === "status"
      ? [`${basePath}/status`]
      : stopAt === "owner-session"
        ? [`${basePath}/status`, ownerSessionStatusPath]
        : [`${basePath}/status`, ownerSessionStatusPath, `${basePath}/readback`];
    assert.deepEqual(calls.map((call) => call.path), expectedPaths, `${stopAt} completion must not advance the stale request chain`);
    assert.ok(calls.every((call) => call.method === "GET"), "the stale read chain contains no writes");
  }
});
