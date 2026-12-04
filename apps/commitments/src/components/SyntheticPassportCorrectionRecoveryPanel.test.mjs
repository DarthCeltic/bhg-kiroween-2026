import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let recoveryModule;
let interactionVite;
let interactionModule;

const interactionReactPlugin = {
  name: "synthetic-passport-correction-hook-runtime",
  enforce: "pre",
  resolveId(source) {
    if (source === "react") return "\0synthetic-passport-correction-react";
    if (source === "react/jsx-runtime" || source === "react/jsx-dev-runtime") return "\0synthetic-passport-correction-jsx";
    return null;
  },
  load(id) {
    if (id === "\0synthetic-passport-correction-react") {
      return `
        const host = () => globalThis.__syntheticPassportCorrectionHookHost;
        export function useState(initial) { return host().useState(initial); }
        export function useRef(initial) { return host().useRef(initial); }
        export function useEffect(effect) { return host().useEffect(effect); }
      `;
    }
    if (id === "\0synthetic-passport-correction-jsx") {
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
    server: { middlewareMode: true, ws: false },
  });
  recoveryModule = await vite.ssrLoadModule("/src/components/SyntheticPassportCorrectionRecoveryPanel.tsx");
  interactionVite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    ssr: { noExternal: true },
    server: { middlewareMode: true, ws: false },
    plugins: [interactionReactPlugin],
  });
  interactionModule = await interactionVite.ssrLoadModule("/src/components/SyntheticPassportCorrectionRecoveryPanel.tsx");
});

after(async () => {
  await vite?.close();
  await interactionVite?.close();
});

function createCorrectionHookHost(props) {
  const states = [];
  const refs = [];
  const effectSlots = new Set();
  const cleanups = [];
  let cursor = 0;
  let pendingEffects = [];
  let unmounted = false;
  const host = {
    useState(initial) {
      const slot = cursor++;
      if (!(slot in states)) states[slot] = typeof initial === "function" ? initial() : initial;
      return [states[slot], (next) => {
        if (unmounted) return;
        states[slot] = typeof next === "function" ? next(states[slot]) : next;
      }];
    },
    useRef(initial) {
      const slot = cursor++;
      if (!(slot in refs)) refs[slot] = { current: initial };
      return refs[slot];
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
      globalThis.__syntheticPassportCorrectionHookHost = host;
      return interactionModule.SyntheticPassportCorrectionRecoveryPanel(props);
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
  };
  return host;
}

async function flushAsyncWork() {
  for (let turn = 0; turn < 8; turn += 1) await new Promise((resolve) => setImmediate(resolve));
}

function nodeText(node) {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(nodeText).join("");
  if (node.type === Symbol.for("react.fragment")) return nodeText(node.props.children);
  return nodeText(node.props?.children);
}

function findNode(root, predicate) {
  if (root == null || typeof root !== "object") return null;
  if (Array.isArray(root)) {
    for (const child of root) {
      const found = findNode(child, predicate);
      if (found) return found;
    }
    return null;
  }
  if (predicate(root)) return root;
  return findNode(root.props?.children, predicate);
}

function labeledControl(root, label) {
  const labelNode = findNode(root, (node) => node.type === "label" && nodeText(node).includes(label));
  assert.ok(labelNode, `expected a label containing ${label}`);
  const control = findNode(labelNode, (node) => node.type === "input" || node.type === "textarea");
  assert.ok(control, `expected a form control under ${label}`);
  return control;
}

const retention = "persistent_database_candidate_unqualified";
const recovery = "restart_readback_unqualified";
const vault = "not_qualified";

function sha256(value) {
  return createHash("sha256").update(value).digest("hex");
}

function sourceFixture() {
  const sourceText = "Synthetic source fixture only.";
  const messageText = "Before: synthetic selected passage. After.";
  const quote = "synthetic selected passage";
  const start = new TextEncoder().encode(messageText.slice(0, messageText.indexOf(quote))).byteLength;
  const end = start + new TextEncoder().encode(quote).byteLength;
  return {
    source_id: "synth-recovery-source-001",
    source_ref: "synth-recovery-ref-001",
    message_ref: "synth-recovery-message-001",
    source_text: sourceText,
    message_text: messageText,
    start_byte: start,
    end_byte: end,
  };
}

function provenance(source, reviewState = "owner_reviewed", sourceDigest = undefined) {
  const messageBytes = new TextEncoder().encode(source.message_text);
  const quoteBytes = messageBytes.slice(source.start_byte, source.end_byte);
  return {
    source_id: source.source_id,
    source_kind: "synthetic",
    source_ref: source.source_ref,
    message_ref: source.message_ref,
    source_sha256: sourceDigest ?? sha256(source.source_text),
    message_sha256: sha256(messageBytes),
    start_byte: source.start_byte,
    end_byte: source.end_byte,
    quote_sha256: sha256(quoteBytes),
    capture_mode: "owner_selected",
    review_state: reviewState,
  };
}

function item(source, versions = undefined) {
  return {
    id: "ctx-00000000000000000000000000000041",
    kind: "note",
    versions: versions ?? [{
      number: 1,
      title: "SYNTHETIC_ORIGINAL_TITLE",
      body: "Owner-reviewed synthetic wording.",
      saved_at: "2026-11-05T12:00:00Z",
      provenance: provenance(source),
    }],
  };
}

function listResponse(items = [], revision = 0) {
  return new Response(JSON.stringify({
    items,
    retention,
    recovery,
    vault_qualification: vault,
  }), {
    status: 200,
    headers: { "Content-Type": "application/json", ETag: `"continuity-test-store-${revision}"` },
  });
}

function jsonResponse(value, status = 200, revision = null) {
  const headers = { "Content-Type": "application/json" };
  if (revision !== null) headers.ETag = `"continuity-test-store-${revision}"`;
  return new Response(JSON.stringify(value), { status, headers });
}

function concurrentVersion(source, number, body) {
  return {
    number,
    title: `SYNTHETIC_CONCURRENT_TITLE_${number}`,
    body,
    saved_at: `2026-11-05T12:0${number}:00Z`,
    provenance: provenance(source, "owner_corrected"),
  };
}

test("stale correction reloads exact current version, retains draft, and requires a separate confirmed save", async () => {
  const source = sourceFixture();
  const original = item(source);
  const opened = await recoveryModule.openSyntheticPassportCorrectionRecovery(source, async () => listResponse([original], 1));
  const version2 = concurrentVersion(source, 2, "Concurrent synthetic correction retained as history.");
  const concurrent = item(source, [...original.versions, version2]);
  const staleCalls = [];

  const rebased = await recoveryModule.submitSyntheticPassportCorrectionReview(
    opened,
    "SYNTHETIC_OWNER_DRAFT_TITLE",
    "The owner's synthetic draft survives the stale response.",
    true,
    source,
    async (path, init = {}) => {
      staleCalls.push({ path: String(path), init, body: init.body ? JSON.parse(init.body) : undefined });
      if (init.method === "PUT") return jsonResponse({ error: "revision changed" }, 412);
      return listResponse([concurrent], 2);
    },
  );

  assert.equal(rebased.kind, "recovered");
  assert.equal(staleCalls.length, 2, "one rejected write is followed by one read; the pending draft is never auto-retried");
  assert.equal(staleCalls[0].init.method, "PUT");
  assert.equal(staleCalls[0].init.headers["If-Match"], '"continuity-test-store-1"');
  assert.equal(staleCalls[1].path, "/api/v1/continuity/items");
  assert.equal(staleCalls[1].init.method, "GET");
  assert.equal(staleCalls[1].init.cache, "no-store");
  assert.equal(rebased.recovery.baseVersion, 2);
  assert.equal(rebased.recovery.snapshot.etag, '"continuity-test-store-2"');
  assert.equal(rebased.recovery.titleDraft, "SYNTHETIC_OWNER_DRAFT_TITLE");
  assert.equal(rebased.recovery.bodyDraft, "The owner's synthetic draft survives the stale response.");
  assert.match(rebased.message, /not retried/);
  assert.match(rebased.message, /confirm again/);

  const version3 = {
    number: 3,
    title: rebased.recovery.titleDraft,
    body: rebased.recovery.bodyDraft,
    saved_at: "2026-11-05T12:03:00Z",
    provenance: provenance(source, "owner_corrected"),
  };
  const corrected = item(source, [...concurrent.versions, version3]);
  const saveCalls = [];
  const saved = await recoveryModule.submitSyntheticPassportCorrectionReview(
    rebased.recovery,
    rebased.recovery.titleDraft,
    rebased.recovery.bodyDraft,
    true,
    source,
    async (path, init = {}) => {
      saveCalls.push({ path: String(path), init, body: init.body ? JSON.parse(init.body) : undefined });
      if (init.method === "PUT") return jsonResponse(corrected, 200, 3);
      return listResponse([corrected], 3);
    },
  );

  assert.equal(saved.kind, "saved");
  assert.equal(saveCalls.length, 2, "the separately confirmed correction is followed by fresh readback");
  assert.equal(saveCalls[0].init.method, "PUT");
  assert.equal(saveCalls[0].init.headers["If-Match"], '"continuity-test-store-2"');
  assert.equal(saveCalls[0].body.title, "SYNTHETIC_OWNER_DRAFT_TITLE");
  assert.equal(saveCalls[0].body.body, "The owner's synthetic draft survives the stale response.");
  assert.equal(saveCalls[0].body.provenance.review_state, "owner_corrected");
  assert.equal(saved.recovery.baseVersion, 3);
  assert.equal(saved.recovery.item.versions[0].body, original.versions[0].body);
  assert.equal(saved.recovery.item.versions[1].body, version2.body);
  assert.equal(saved.recovery.item.versions[2].body, version3.body);
  assert.match(saved.message, /fresh configured-store readback/);
});

test("a lost correction response recovers only from one fresh exact next-version read, without repeating the write", async () => {
  const source = sourceFixture();
  const original = item(source);
  const opened = await recoveryModule.openSyntheticPassportCorrectionRecovery(source, async () => listResponse([original], 1));
  const title = "SYNTHETIC_OWNER_CORRECTED_TITLE";
  const body = "Synthetic corrected wording whose response was lost after commit.";
  const nextVersion = {
    number: 2,
    title,
    body,
    saved_at: "2026-11-05T12:02:00Z",
    provenance: provenance(source, "owner_corrected"),
  };
  // This fixture simulates the store committing the exact correction before its response is lost.
  const committed = item(source, [...original.versions, nextVersion]);
  const calls = [];
  const recovered = await recoveryModule.submitSyntheticPassportCorrectionReview(
    opened,
    title,
    body,
    true,
    source,
    async (path, init = {}) => {
      calls.push({ path: String(path), init });
      if (init.method === "PUT") throw new Error("synthetic transport lost response after commit");
      return listResponse([committed], 2);
    },
  );

  assert.equal(recovered.kind, "recovered");
  assert.equal(calls.length, 2, "one correction request is followed by one GET; no write retry is sent");
  assert.equal(calls[0].path, "/api/v1/continuity/items/ctx-00000000000000000000000000000041");
  assert.equal(calls[0].init.method, "PUT");
  assert.equal(calls[0].init.headers["If-Match"], '"continuity-test-store-1"');
  assert.equal(calls[1].path, "/api/v1/continuity/items");
  assert.equal(calls[1].init.method, "GET");
  assert.equal(calls[1].init.cache, "no-store");
  assert.equal(recovered.recovery.baseVersion, 2);
  assert.equal(recovered.recovery.item.versions.length, 2);
  assert.deepEqual(recovered.recovery.item.versions[0], original.versions[0]);
  assert.deepEqual(recovered.recovery.item.versions[1], nextVersion);
  assert.deepEqual(recovered.recovery.sourceProvenance, opened.sourceProvenance);
  assert.match(recovered.message, /exact next version and unchanged source citation/);
  assert.match(recovered.message, /request was not repeated/);
});

test("a lost correction response stays blocked when the fresh list is not the exact next version", async () => {
  const source = sourceFixture();
  const original = item(source);
  const opened = await recoveryModule.openSyntheticPassportCorrectionRecovery(source, async () => listResponse([original], 1));
  const calls = [];
  const diverged = item(source, [...original.versions, concurrentVersion(source, 2, "Different synthetic wording was stored.")]);

  await assert.rejects(
    recoveryModule.submitSyntheticPassportCorrectionReview(
      opened,
      "SYNTHETIC_EXPECTED_TITLE",
      "Expected synthetic wording.",
      true,
      source,
      async (path, init = {}) => {
        calls.push({ path: String(path), init });
        if (init.method === "PUT") throw new Error("synthetic transport response unavailable");
        return listResponse([diverged], 2);
      },
    ),
    (error) => error.status === 503 && /did not prove exactly the next version/.test(error.message) && /not repeated/.test(error.message),
  );
  assert.equal(calls.length, 2, "one uncertain mutation and one fresh list are the limit");
  assert.equal(calls.filter(({ init }) => init.method === "PUT").length, 1);
  assert.equal(calls.filter(({ init }) => init.method === "GET").length, 1);

  const wrongCitation = item(source, [...original.versions, {
    number: 2,
    title: "SYNTHETIC_EXPECTED_TITLE",
    body: "Expected synthetic wording.",
    saved_at: "2026-11-05T12:02:00Z",
    provenance: provenance(source, "owner_corrected", "f".repeat(64)),
  }]);
  const citationCalls = [];
  await assert.rejects(
    recoveryModule.submitSyntheticPassportCorrectionReview(
      opened,
      "SYNTHETIC_EXPECTED_TITLE",
      "Expected synthetic wording.",
      true,
      source,
      async (path, init = {}) => {
        citationCalls.push({ path: String(path), init });
        if (init.method === "PUT") throw new Error("synthetic transport response unavailable");
        return listResponse([wrongCitation], 2);
      },
    ),
    (error) => error.status === 503 && /fresh exact list could not verify/.test(error.message) && /not repeated/.test(error.message),
  );
  assert.equal(citationCalls.filter(({ init }) => init.method === "PUT").length, 1);
  assert.equal(citationCalls.filter(({ init }) => init.method === "GET").length, 1);
});

test("confirmation and snapshot identity are required before a correction request", async () => {
  const source = sourceFixture();
  const saved = item(source);
  const opened = await recoveryModule.openSyntheticPassportCorrectionRecovery(source, async () => listResponse([saved], 1));
  let requests = 0;
  await assert.rejects(
    recoveryModule.saveReviewedSyntheticPassportCorrection(opened, false, async () => { requests += 1; return jsonResponse({}); }),
    (error) => error.status === 400 && /confirm before saving/.test(error.message),
  );
  assert.equal(requests, 0);

  const changed = item(source, [...saved.versions, concurrentVersion(source, 2, "Changed after review.")]);
  const staleState = { ...opened, snapshot: { ...opened.snapshot, items: [changed] } };
  await assert.rejects(
    recoveryModule.saveReviewedSyntheticPassportCorrection(staleState, true, async () => { requests += 1; return jsonResponse({}); }),
    (error) => error.status === 409 && /no longer matches/.test(error.message),
  );
  assert.equal(requests, 0, "changed item state is rejected locally before network write");
});

test("missing, changed-source, duplicate, and owner-denied readbacks fail closed", async () => {
  const source = sourceFixture();
  const saved = item(source);
  const opened = await recoveryModule.openSyntheticPassportCorrectionRecovery(source, async () => listResponse([saved], 1));
  const titleDraft = "SYNTHETIC_DRAFT_RETAINED";
  const bodyDraft = "Synthetic wording stays local when refresh is denied.";

  await assert.rejects(
    recoveryModule.refreshSyntheticPassportCorrectionRecovery(
      { ...opened, titleDraft, bodyDraft }, source, async () => listResponse([], 2),
    ),
    (error) => error.status === 409 && /missing or ambiguous/.test(error.message),
  );

  await assert.rejects(
    recoveryModule.refreshSyntheticPassportCorrectionRecovery(
      { ...opened, titleDraft, bodyDraft }, source, async () => listResponse([saved, saved], 2),
    ),
    (error) => error.status === 409 && /missing or ambiguous/.test(error.message),
  );

  await assert.rejects(
    recoveryModule.refreshSyntheticPassportCorrectionRecovery(
      { ...opened, titleDraft, bodyDraft }, source,
      async () => listResponse([{ ...saved, id: "ctx-00000000000000000000000000000042" }], 2),
    ),
    (error) => error.status === 409 && /exact note identity/.test(error.message),
  );

  const changedSource = item(source, [{
    ...saved.versions[0],
    provenance: provenance(source, "owner_reviewed", "f".repeat(64)),
  }]);
  await assert.rejects(
    recoveryModule.refreshSyntheticPassportCorrectionRecovery(
      { ...opened, titleDraft, bodyDraft }, source, async () => listResponse([changedSource], 2),
    ),
    (error) => error.status === 409 && /missing or ambiguous/.test(error.message),
  );
  await assert.rejects(
    recoveryModule.refreshSyntheticPassportCorrectionRecovery(
      { ...opened, titleDraft, bodyDraft }, source,
      async () => jsonResponse({ error: "private" }, 403),
    ),
    (error) => error.status === 403 && /Verify the BHG owner/.test(error.message) && !/private/.test(error.message),
  );
});

test("rendered correction review shows the exact source span, requires confirmation, and recovers history by GET after a lost response", async () => {
  const source = sourceFixture();
  const original = item(source);
  const title = "SYNTHETIC_OWNER_CORRECTED_TITLE";
  const body = "Owner-corrected synthetic wording displayed after exact readback.";
  const corrected = item(source, [...original.versions, {
    number: 2,
    title,
    body,
    saved_at: "2026-11-06T15:00:00Z",
    provenance: provenance(source, "owner_corrected"),
  }]);
  let current = original;
  let revision = 1;
  const calls = [];
  const fetcher = async (path, init = {}) => {
    const method = init.method ?? "GET";
    const call = { path: String(path), init, method, body: init.body ? JSON.parse(init.body) : undefined };
    calls.push(call);
    if (method === "GET") return listResponse([current], revision);
    if (method === "PUT") {
      current = corrected;
      revision = 2;
      throw new TypeError("synthetic response lost after the service committed the correction");
    }
    return jsonResponse({ error: `unexpected synthetic request ${method}` }, 404);
  };

  const host = createCorrectionHookHost({ source, fetcher });
  let tree = host.render();
  assert.match(nodeText(tree), /Loading the exact source-linked note/);
  await host.runEffects();
  tree = host.render();

  assert.match(nodeText(tree), /Current reviewed version/);
  assert.match(nodeText(tree), /Current wording.*SYNTHETIC_ORIGINAL_TITLE/);
  assert.match(nodeText(tree), /Owner-reviewed synthetic wording\./);
  assert.ok(nodeText(tree).includes(source.source_ref));
  assert.ok(nodeText(tree).includes(source.message_ref));
  assert.ok(nodeText(tree).includes(`UTF-8 bytes ${source.start_byte}–${source.end_byte}`));
  assert.ok(nodeText(tree).includes("synthetic selected passage"), "the exact selected source span appears before correction");
  assert.match(nodeText(tree), /Proposed correction/);
  assert.equal(labeledControl(tree, "Proposed correction title").props.value, "SYNTHETIC_ORIGINAL_TITLE");
  assert.equal(labeledControl(tree, "Proposed correction wording").props.value, "Owner-reviewed synthetic wording.");
  const confirmation = labeledControl(tree, "I reviewed this exact current version, source span, and proposed correction");
  assert.equal(confirmation.props.checked, false);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].method, "GET");

  labeledControl(tree, "Proposed correction title").props.onChange({ target: { value: title } });
  labeledControl(tree, "Proposed correction wording").props.onChange({ target: { value: body } });
  tree = host.render();
  const form = findNode(tree, (node) => node.type === "form");
  assert.ok(form, "the reviewed correction is submitted through the existing form");
  const saveButton = findNode(form, (node) => node.type === "button" && nodeText(node).includes("Save reviewed correction"));
  assert.ok(saveButton);
  assert.equal(saveButton.props.disabled, true, "a proposed edit cannot write until separately confirmed");
  form.props.onSubmit({ preventDefault() {} });
  await flushAsyncWork();
  assert.equal(calls.filter((call) => call.method === "PUT").length, 0, "submitting without confirmation sends no correction");

  tree = host.render();
  labeledControl(tree, "I reviewed this exact current version, source span, and proposed correction").props.onChange({ target: { checked: true } });
  tree = host.render();
  const confirmedForm = findNode(tree, (node) => node.type === "form");
  confirmedForm.props.onSubmit({ preventDefault() {} });
  await flushAsyncWork();
  tree = host.render();

  assert.equal(calls.filter((call) => call.method === "PUT").length, 1, "the confirmed correction is sent once despite the lost response");
  assert.equal(calls.filter((call) => call.method === "GET").length, 2, "the lost response is resolved by exactly one fresh list read");
  assert.ok(calls.filter((call) => call.method === "GET").every((call) => call.init.cache === "no-store" && call.init.credentials === "same-origin"),
    "the current item and recovery history are read through uncached same-origin requests");
  const write = calls.find((call) => call.method === "PUT");
  assert.equal(write.path, `/api/v1/continuity/items/${encodeURIComponent(original.id)}`);
  assert.equal(write.init.credentials, "same-origin");
  assert.equal(write.init.cache, "no-store");
  assert.equal(write.init.headers["If-Match"], '"continuity-test-store-1"');
  assert.equal(write.body.title, title);
  assert.equal(write.body.body, body);
  assert.equal(write.body.provenance.review_state, "owner_corrected");
  assert.deepEqual(calls.map((call) => call.method), ["GET", "PUT", "GET"], "readback, one explicit correction, and readback are the complete sequence");

  assert.match(nodeText(tree), /Recovered correction v2/);
  assert.match(nodeText(tree), /request was not repeated/);
  assert.match(nodeText(tree), /Current wording.*SYNTHETIC_OWNER_CORRECTED_TITLE/);
  assert.ok(nodeText(tree).includes(body));
  assert.match(nodeText(tree), /Saved version history/);
  assert.match(nodeText(tree), /Version 1.*owner_reviewed/);
  assert.match(nodeText(tree), /Version 2.*owner_corrected/);
  assert.ok(nodeText(tree).includes("Owner-reviewed synthetic wording."), "the original wording remains in recovered history");
  assert.ok(nodeText(tree).includes(source.source_ref) && nodeText(tree).includes(source.message_ref));
  assert.ok(nodeText(tree).includes(`UTF-8 bytes ${source.start_byte}–${source.end_byte}`));
  assert.equal(labeledControl(tree, "I reviewed this exact current version, source span, and proposed correction").props.checked, false,
    "the explicit confirmation resets after recovery");
  assert.match(nodeText(tree), /persistence, restart recovery, and vault qualification remain unqualified/i);
  host.unmount();
});

test("fresh correction screen recovers original citation and corrected history without repeating the write", async () => {
  const source = sourceFixture();
  const original = item(source);
  const correctedTitle = "SYNTHETIC_REOPENED_CORRECTION";
  const correctedBody = "Synthetic corrected wording recovered on a fresh screen.";
  const corrected = item(source, [...original.versions, {
    number: 2,
    title: correctedTitle,
    body: correctedBody,
    saved_at: "2026-11-08T14:00:00Z",
    provenance: provenance(source, "owner_corrected"),
  }]);
  let persisted = original;
  let revision = 1;
  const calls = [];
  const fetcherFor = (session) => async (path, init = {}) => {
    const method = init.method ?? "GET";
    calls.push({ session, method, path: String(path), init });
    if (method === "GET") return listResponse([persisted], revision);
    if (method === "PUT" && session === "first") {
      persisted = corrected;
      revision = 2;
      return jsonResponse(corrected, 200, revision);
    }
    return jsonResponse({ error: "unexpected synthetic mutation" }, 409);
  };

  const first = createCorrectionHookHost({ source, fetcher: fetcherFor("first") });
  first.render();
  await first.runEffects();
  let tree = first.render();
  labeledControl(tree, "Proposed correction title").props.onChange({ target: { value: correctedTitle } });
  labeledControl(tree, "Proposed correction wording").props.onChange({ target: { value: correctedBody } });
  tree = first.render();
  labeledControl(tree, "I reviewed this exact current version, source span, and proposed correction")
    .props.onChange({ target: { checked: true } });
  tree = first.render();
  findNode(tree, (node) => node.type === "form").props.onSubmit({ preventDefault() {} });
  await flushAsyncWork();
  tree = first.render();
  assert.match(nodeText(tree), /Correction v2 was matched in a fresh configured-store readback/);
  assert.equal(calls.filter((call) => call.method === "PUT").length, 1);
  first.unmount();

  // A new mounted client has no prior component state. The tagged service test
  // independently proves that these API versions survive SQLCipher close/reopen.
  const fresh = createCorrectionHookHost({ source, fetcher: fetcherFor("fresh") });
  tree = fresh.render();
  assert.doesNotMatch(nodeText(tree), /SYNTHETIC_REOPENED_CORRECTION|Owner-reviewed synthetic wording/);
  await fresh.runEffects();
  tree = fresh.render();
  assert.match(nodeText(tree), /Current reviewed version.*v2/);
  assert.match(nodeText(tree), /SYNTHETIC_REOPENED_CORRECTION/);
  assert.match(nodeText(tree), /Saved version history/);
  assert.match(nodeText(tree), /Version 1.*owner_reviewed/);
  assert.match(nodeText(tree), /Version 2.*owner_corrected/);
  assert.ok(nodeText(tree).includes(original.versions[0].body));
  assert.ok(nodeText(tree).includes(correctedBody));
  assert.ok(nodeText(tree).includes(source.source_ref) && nodeText(tree).includes(source.message_ref));
  assert.equal(nodeText(tree).split(`Source ${source.source_ref}`).length - 1, 2,
    "both historical versions show the exact cited source reference after remount");
  assert.ok(nodeText(tree).includes(`UTF-8 bytes ${source.start_byte}–${source.end_byte}`));
  assert.ok(nodeText(tree).includes(provenance(source).quote_sha256));
  assert.equal(labeledControl(tree, "I reviewed this exact current version, source span, and proposed correction").props.checked, false);
  assert.doesNotMatch(nodeText(tree), /Correction v2 was matched in a fresh configured-store readback/,
    "a new screen must not inherit the prior mutation's success notice");
  assert.deepEqual(calls.filter((call) => call.session === "fresh").map((call) => call.method), ["GET"]);
  assert.equal(calls.filter((call) => call.method === "PUT").length, 1);
  fresh.unmount();
});

test("mounted correction recovery hides stale owner revision and rejects a changed historical citation after remount", async () => {
  const source = sourceFixture();
  const original = item(source);
  const corrected = item(source, [...original.versions,
    concurrentVersion(source, 2, "Synthetic corrected wording with a retained original citation.")]);
  let persisted = corrected;
  let revision = 2;
  const methods = [];
  const fetcher = async (_path, init = {}) => {
    methods.push(init.method ?? "GET");
    assert.equal(init.method, "GET", "recheck and remount must never replay the correction");
    return listResponse([persisted], revision);
  };

  const first = createCorrectionHookHost({ source, fetcher });
  first.render();
  await first.runEffects();
  let tree = first.render();
  assert.match(nodeText(tree), /Saved version history/);
  assert.match(nodeText(tree), /Version 1.*owner_reviewed/);
  assert.match(nodeText(tree), /Version 2.*owner_corrected/);
  assert.ok(nodeText(tree).includes(source.source_ref));

  revision = 1;
  const recheck = findNode(tree, (node) => node.type === "button" && nodeText(node).includes("Recheck owner access and exact note"));
  assert.ok(recheck);
  recheck.props.onClick();
  assert.doesNotMatch(nodeText(first.render()), /Synthetic corrected wording with a retained original citation/,
    "the saved history is hidden while the fresh owner revision is checked");
  await flushAsyncWork();
  tree = first.render();
  assert.match(nodeText(tree), /owner store or revision changed behind this review/);
  assert.doesNotMatch(nodeText(tree), /Saved version history|Synthetic corrected wording with a retained original citation/);
  first.unmount();

  revision = 2;
  persisted = item(source, [{
    ...original.versions[0],
    provenance: provenance(source, "owner_reviewed", "f".repeat(64)),
  }, corrected.versions[1]]);
  const fresh = createCorrectionHookHost({ source, fetcher });
  fresh.render();
  await fresh.runEffects();
  tree = fresh.render();
  assert.match(nodeText(tree), /saved version history no longer has one exact source citation/);
  assert.doesNotMatch(nodeText(tree), /Saved version history|Synthetic corrected wording with a retained original citation/);
  assert.deepEqual(methods, ["GET", "GET", "GET"]);
  fresh.unmount();
});

test("read-only owner recheck hides cached history before revoked-session denial and reloads after fresh access", async () => {
  const source = sourceFixture();
  const original = item(source);
  const recovered = item(source, [...original.versions, {
    number: 2,
    title: "SYNTHETIC_RECOVERED_CORRECTION",
    body: "Synthetic corrected history visible only after an authorized read.",
    saved_at: "2026-11-08T12:00:00Z",
    provenance: provenance(source, "owner_corrected"),
  }]);
  let access = "allowed";
  let resolveDenied;
  const methods = [];
  const fetcher = async (_path, init = {}) => {
    methods.push(init.method ?? "GET");
    if (init.method !== "GET") throw new Error("recheck must be read-only");
    if (access === "pending-denial") return new Promise((resolve) => { resolveDenied = resolve; });
    return access === "allowed" ? listResponse([recovered], 2) : jsonResponse({ error: "synthetic private detail" }, 403);
  };
  const host = createCorrectionHookHost({ source, fetcher });
  host.render();
  await host.runEffects();
  let tree = host.render();
  assert.match(nodeText(tree), /Saved version history/);
  assert.match(nodeText(tree), /SYNTHETIC_RECOVERED_CORRECTION/);

  access = "pending-denial";
  const recheck = findNode(tree, (node) => node.type === "button" && nodeText(node).includes("Recheck owner access and exact note"));
  assert.ok(recheck);
  recheck.props.onClick();
  tree = host.render();
  assert.match(nodeText(tree), /Loading the exact source-linked note/);
  assert.doesNotMatch(nodeText(tree), /SYNTHETIC_RECOVERED_CORRECTION|Synthetic corrected history visible/);
  assert.equal(typeof resolveDenied, "function");
  resolveDenied(jsonResponse({ error: "synthetic private detail" }, 403));
  await flushAsyncWork();
  tree = host.render();
  assert.match(nodeText(tree), /Verify the BHG owner/);
  assert.doesNotMatch(nodeText(tree), /SYNTHETIC_RECOVERED_CORRECTION|synthetic private detail/);

  access = "allowed";
  const retry = findNode(tree, (node) => node.type === "button" && nodeText(node).includes("Recheck owner access and exact note"));
  assert.ok(retry);
  retry.props.onClick();
  await flushAsyncWork();
  tree = host.render();
  assert.match(nodeText(tree), /SYNTHETIC_RECOVERED_CORRECTION/);
  assert.match(nodeText(tree), /Saved version history/);
  assert.deepEqual(methods, ["GET", "GET", "GET"], "recovery after denial reads current state without replaying a correction");
  assert.match(nodeText(tree), /does not continuously monitor session revocation/);
  host.unmount();
});

test("fresh correction screen blocks missing or corrupt post-restart history with a read-only next action", async (t) => {
  for (const cause of ["missing exact note", "corrupt version history"]) {
    await t.test(cause, async () => {
      const source = sourceFixture();
      const original = item(source);
      const corrected = item(source, [...original.versions,
        concurrentVersion(source, 2, "SYNTHETIC_RESTORED_HISTORY_AFTER_RECHECK")]);
      let persisted = cause === "missing exact note" ? [] : [item(source, [
        original.versions[0], { ...corrected.versions[1], number: 3 },
      ])];
      let revision = 2;
      const methods = [];
      const fetcher = async (_path, init = {}) => {
        methods.push(init.method ?? "GET");
        assert.equal(init.method, "GET", "post-restart history recovery must not submit another correction");
        return listResponse(persisted, revision);
      };
      const fresh = createCorrectionHookHost({ source, fetcher });
      fresh.render();
      await fresh.runEffects();
      let tree = fresh.render();
      assert.match(nodeText(tree), cause === "missing exact note" ? /missing or ambiguous/ : /malformed Passport state/);
      assert.doesNotMatch(nodeText(tree), /Current reviewed version|Saved version history|SYNTHETIC_RESTORED_HISTORY_AFTER_RECHECK|Owner-reviewed synthetic wording/);
      assert.match(nodeText(tree), /Recheck owner access and exact note/);
      assert.match(nodeText(tree), /reads the configured store only; no cached correction is available/);
      const recheck = findNode(tree, (node) => node.type === "button" && nodeText(node) === "Recheck owner access and exact note");
      assert.ok(recheck && !recheck.props.disabled, "the blocked screen offers one manual read-only recheck");

      persisted = [corrected];
      revision = 3;
      recheck.props.onClick();
      await flushAsyncWork();
      tree = fresh.render();
      assert.match(nodeText(tree), /Saved version history/);
      assert.match(nodeText(tree), /Version 1.*owner_reviewed/);
      assert.match(nodeText(tree), /Version 2.*owner_corrected/);
      assert.match(nodeText(tree), /SYNTHETIC_RESTORED_HISTORY_AFTER_RECHECK/);
      assert.deepEqual(methods, ["GET", "GET"]);
      fresh.unmount();
    });
  }
});

test("the recovery consumer states its synthetic-only and unqualified persistence boundary", () => {
  const html = renderToStaticMarkup(React.createElement(recoveryModule.SyntheticPassportCorrectionRecoveryPanel, {
    source: sourceFixture(),
    fetcher: async () => listResponse([], 0),
  }));
  assert.match(html, /Synthetic review only/);
  assert.match(html, /Recover a source-linked correction/);
  assert.match(html, /persistence, restart recovery, and vault qualification remain unqualified/i);
  assert.match(html, /does not establish a process restart/);
});
