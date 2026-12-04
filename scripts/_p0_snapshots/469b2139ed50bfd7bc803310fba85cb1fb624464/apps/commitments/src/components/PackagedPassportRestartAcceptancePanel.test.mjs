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
  source_id: sourceRef,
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
    etag: `"pp-synthetic-restart-owner-01-r${revision}"`,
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
  const effectSlots = new Set();
  let cursor = 0;
  let pendingEffects = [];
  const host = {
    useState(initial) {
      const slot = cursor++;
      if (!(slot in states)) states[slot] = typeof initial === "function" ? initial() : initial;
      return [states[slot], (next) => { states[slot] = typeof next === "function" ? next(states[slot]) : next; }];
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
      for (const effect of effects) effect();
      await flushAsyncWork();
    },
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
  let authenticatorCalls = 0;
  let optionsCalls = 0;
  let completionCalls = 0;
  const calls = [];
  const actionChallenges = [actionOptions("synthetic-save-challenge-1", "BAUG"), actionOptions("synthetic-save-challenge-2", "BwgJ")];
  setGlobal("window", { atob: globalThis.atob.bind(globalThis), btoa: globalThis.btoa.bind(globalThis) }, descriptors.get("window"));
  setGlobal("PublicKeyCredential", SyntheticPublicKeyCredential, descriptors.get("PublicKeyCredential"));
  setGlobal("AuthenticatorAssertionResponse", SyntheticAuthenticatorResponse, descriptors.get("AuthenticatorAssertionResponse"));
  setGlobal("navigator", { credentials: {
    async get(options) {
      authenticatorCalls += 1;
      assert.ok(options?.publicKey?.challenge instanceof ArrayBuffer, "the panel decodes the exact base64url challenge before authenticator use");
      if (authenticatorCalls === 2) throw new DOMException("Synthetic denial", "NotAllowedError");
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
  assert.match(textContent(tree), /exact synthetic wording, source citation, and empty store/);
  assert.ok(textContent(tree).includes(quote), "the exact selected passage is shown before any save challenge");
  assert.ok(textContent(tree).includes(sourceRef) && textContent(tree).includes(messageRef), "both source and message references are visible before the challenge");
  assert.ok(textContent(tree).includes(`${sourceRef} · ${messageRef} · message UTF-8 bytes 26–54`), "the exact UTF-8 byte range is visible before the challenge with clean separators");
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
  assert.match(textContent(tree), /Owner confirmation was canceled or timed out/);
  assert.equal(completionCalls, 0, "a cancelled synthetic authenticator does not complete the owner action");
  assert.equal(calls.filter((call) => call.path === `${basePath}/cancel` && call.method === "POST").length, 1);
  assert.equal(currentSnapshot.items.length, 0, "the denied confirmation leaves the store empty");

  button(tree, "Prepare fresh owner confirmation").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.equal(optionsCalls, 2, "a new challenge is required after cancellation");
  assert.ok(textContent(tree).includes(actionChallenges[1].action_sha256));
  checkboxFor(tree, "I reviewed this exact one-time save action and confirm it with Windows Hello or my FIDO authenticator.").props.onChange({ target: { checked: true } });
  tree = host.render();
  button(tree, "Confirm exact action").props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.equal(completionCalls, 1);
  assert.match(textContent(tree), /The exact synthetic Passport item was saved and read back from the service store/);
  assert.match(textContent(tree), /ctx-synthetic-restart-01/);
  assert.match(textContent(tree), /Service readback/);
  assert.match(textContent(tree), /synth-passport-agreement-001/);
  assert.match(textContent(tree), /synth-passport-message-001/);
  assert.match(textContent(tree), /Source SHA-256/);
  assert.match(textContent(tree), /message SHA-256/);
  assert.match(textContent(tree), /quote SHA-256/);
  assert.ok(textContent(tree).includes(`Source ${sourceRef} · ${sourceRef} · message ${messageRef} · bytes 26–54`), "saved readback presents a clean exact-source citation label");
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
  assert.equal(calls.filter((call) => call.method === "POST" &&
    (call.path === `${basePath}/options` || call.path === `${basePath}/complete`)).length, protectedWritesBeforeExpiry,
  "owner-session recovery performs readback only and never repeats the save");
});
