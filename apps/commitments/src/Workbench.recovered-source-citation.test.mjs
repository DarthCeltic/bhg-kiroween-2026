import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { PassThrough } from "node:stream";
import { after, before, test } from "node:test";
import React from "react";
import { renderToPipeableStream } from "react-dom/server";
import { createServer } from "vite";

let vite;
let workbench;
let priorWindow;
let priorDocument;

before(async () => {
  priorWindow = globalThis.window;
  priorDocument = globalThis.document;
  globalThis.window = {
    location: { pathname: "/workbench", search: "", hash: "", href: "http://127.0.0.1:5173/workbench" },
    history: { state: null, replaceState() {} },
    setInterval() { return 1; }, clearInterval() {}, setTimeout() { return 1; }, clearTimeout() {},
    addEventListener() {}, removeEventListener() {}, atob: globalThis.atob, btoa: globalThis.btoa,
  };
  globalThis.document = {
    visibilityState: "visible", body: { style: { overflow: "" } },
    getElementById() { return null; }, addEventListener() {}, removeEventListener() {},
  };
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false } });
  workbench = await vite.ssrLoadModule("/src/Workbench.tsx");
});

after(async () => {
  await vite?.close();
  if (priorWindow === undefined) delete globalThis.window;
  else globalThis.window = priorWindow;
  if (priorDocument === undefined) delete globalThis.document;
  else globalThis.document = priorDocument;
});

const sha256 = (value) => createHash("sha256").update(value).digest("hex");
const oldText = "[SYNTHETIC] Agreement rate was USD 150 per hour.";
const correctedText = "[SYNTHETIC] Reviewed amendment changes the rate to USD 175 per hour.";
const oldID = "src_synthetic_prior_rate";
const correctedID = "src_synthetic_corrected_rate";
const oldAssertionID = "ast_synthetic_prior_rate";
const correctedAssertionID = "ast_synthetic_corrected_rate";
const recordedAt = "2026-11-08T12:00:00Z";
const source = (id, filename, text) => ({ id, filename, content_type: "text/plain; charset=utf-8",
  byte_length: Buffer.byteLength(text), sha256: sha256(text), created_at: recordedAt,
  extraction_state: "extracted", project_id: "synthetic-project", agreement_id: "synthetic-agreement" });
const oldSource = source(oldID, "synthetic-original.txt", oldText);
const correctedSource = source(correctedID, "synthetic-reviewed-amendment.txt", correctedText);
const oldSpan = { id: "spn_synthetic_prior_rate", source_id: oldID, start_byte: 0,
  end_byte: oldSource.byte_length, quote: oldText, created_at: recordedAt };
const correctedSpan = { id: "spn_synthetic_corrected_rate", source_id: correctedID, start_byte: 0,
  end_byte: correctedSource.byte_length, quote: correctedText, created_at: recordedAt };
const oldAssertion = { id: oldAssertionID, version: 1, project_id: oldSource.project_id,
  agreement_id: oldSource.agreement_id, predicate: "Hourly rate", value: "USD 150 per hour",
  valid_from: "2026-01-01", owner_validation: "accepted_by_owner", evidence_span_id: oldSpan.id,
  source_id: oldID, source_sha256: oldSource.sha256, recorded_at: recordedAt };
const correctedAssertion = { ...oldAssertion, id: correctedAssertionID, version: 2,
  value: "USD 175 per hour", evidence_span_id: correctedSpan.id, source_id: correctedID,
  source_sha256: correctedSource.sha256, supersedes_assertion_id: oldAssertionID };
const recovered = { api_contract_version: 38,
  evidence: { sources: [oldSource, correctedSource], spans: [oldSpan, correctedSpan],
    assertions: [oldAssertion, correctedAssertion], conflicts: [], history: [] },
  wakes: { events: [], agents: [], wake_requests: [], runtime: "local_review_only" },
  model_grants: [], security_boundary: { sensitive_authorization_available: false } };

const sameDependencies = (left, right) => Array.isArray(left) && Array.isArray(right) &&
  left.length === right.length && left.every((value, index) => Object.is(value, right[index]));

function mountedWorkbench() {
  const states = [];
  const refs = [];
  const memos = [];
  const effects = [];
  let stateCursor = 0;
  let refCursor = 0;
  let memoCursor = 0;
  let effectCursor = 0;
  let pending = [];
  const dispatcher = {
    useState(initial) {
      const index = stateCursor++;
      if (!states[index]) states[index] = { value: typeof initial === "function" ? initial() : initial };
      return [states[index].value, (next) => { states[index].value = typeof next === "function" ? next(states[index].value) : next; }];
    },
    useRef(initial) {
      const index = refCursor++;
      if (!refs[index]) refs[index] = { current: initial };
      return refs[index];
    },
    useMemo(factory, dependencies) {
      const index = memoCursor++;
      if (!memos[index] || !sameDependencies(memos[index].dependencies, dependencies))
        memos[index] = { dependencies, value: factory() };
      return memos[index].value;
    },
    useCallback(callback, dependencies) { return dispatcher.useMemo(() => callback, dependencies); },
    useEffect(effect, dependencies) {
      const index = effectCursor++;
      if (!effects[index] || !sameDependencies(effects[index].dependencies, dependencies)) {
        effects[index]?.cleanup?.();
        effects[index] = { dependencies, cleanup: null };
        pending.push(() => { effects[index].cleanup = effect(); });
      }
    },
    useLayoutEffect(effect, dependencies) { dispatcher.useEffect(effect, dependencies); },
  };
  async function render() {
    stateCursor = refCursor = memoCursor = effectCursor = 0;
    const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
    const prior = internals.H;
    let element;
    try { internals.H = dispatcher; element = workbench.default(); }
    finally { internals.H = prior; }
    const html = await new Promise((resolve, reject) => {
      const output = new PassThrough();
      let value = "";
      output.on("data", (part) => { value += part.toString(); });
      output.on("end", () => resolve(value));
      output.on("error", reject);
      const stream = renderToPipeableStream(element, {
        onAllReady() { stream.pipe(output); }, onError(error) { reject(error); },
      });
    });
    return { element, html };
  }
  async function settle() {
    for (let turn = 0; turn < 5; turn++) {
      await render();
      const queued = pending;
      pending = [];
      for (const effect of queued) effect();
      for (let tick = 0; tick < 8; tick++) await new Promise((done) => setImmediate(done));
    }
    return render();
  }
  return { render, settle, dispose() { for (const effect of effects) effect?.cleanup?.(); } };
}

function findElement(node, matches) {
  if (Array.isArray(node)) return node.map((child) => findElement(child, matches)).find(Boolean);
  if (!React.isValidElement(node)) return undefined;
  if (matches(node)) return node;
  return findElement(node.props.children, matches);
}
function textContent(node) {
  if (Array.isArray(node)) return node.map(textContent).join("");
  if (typeof node === "string" || typeof node === "number") return String(node);
  return React.isValidElement(node) ? textContent(node.props.children) : "";
}
function json(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

// This is a mounted consumer of synthetic service readbacks. It does not
// qualify the protected personal Passport store, owner identity, or an install.
test("fresh synthetic Workbench readback opens the corrected exact source and draft-preview handoff without import", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (url, init = {}) => {
    const route = String(url);
    const method = init.method ?? "GET";
    calls.push({ method, route });
    assert.equal(method, "GET", `fresh recovery must remain read-only: ${route}`);
    if (route === "/api/v1/workbench") return json(recovered);
    if (route === `/api/v1/sources/${oldID}`) return json({ source: oldSource, text: oldText });
    if (route === `/api/v1/sources/${correctedID}`) return json({ source: correctedSource, text: correctedText });
    return json({ error: "Synthetic unrelated capability unavailable" }, 503);
  };
  const panel = mountedWorkbench();
  try {
    let view = await panel.settle();
    assert.ok(calls.some((call) => call.route === "/api/v1/workbench"));
    assert.ok(calls.some((call) => call.route === `/api/v1/sources/${correctedID}`),
      "the latest owner-accepted amendment is the first source fetched after reopen");
    assert.equal(calls.some((call) => call.route === `/api/v1/sources/${oldID}`), false,
      "the superseded source is not selected ahead of its accepted amendment");
    assert.match(view.html, /Your next useful step/, "Today is the first Workbench screen");
    assert.doesNotMatch(view.html, /class="wb-card wb-source-recovery-home"/,
      "Passport source recovery stays in its focused workspace rather than displacing Today");
    const passportLaunch = findElement(view.element, (node) => node.type === "button" &&
      node.props.className?.includes("wb-launch-card") && textContent(node.props.children).includes("Passport and personal data"));
    assert.ok(passportLaunch, "the first screen exposes a direct Passport workspace entry point");
    passportLaunch.props.onClick();
    view = await panel.settle();
    assert.match(view.html, /id="wb-source-recovery-title">Passport<\/h2>/,
      "the recovered source is visible when the Passport workspace opens");
    assert.match(view.html, /synthetic-reviewed-amendment\.txt/);
    assert.match(view.html, /Reviewed amendment changes the rate to USD 175 per hour/);
    assert.match(view.html, /Current owner decision/);
    assert.match(view.html, /USD 175 per hour/);
    assert.match(view.html, /SYNTHETIC SESSION ONLY/,
      "the mounted synthetic API response is not presented as protected-service acceptance");
    const passportBack = findElement(view.element, (node) => node.type === "button" &&
      node.props.className?.includes("wb-back-button"));
    assert.ok(passportBack, "the owner can return to Today from Passport");
    passportBack.props.onClick();
    view = await panel.settle();
    const evidenceLaunch = findElement(view.element, (node) => node.type === "button" &&
      textContent(node.props.children).includes("Evidence") && typeof node.props.onClick === "function");
    assert.ok(evidenceLaunch, "the recovered Workbench has an Evidence entry point");
    evidenceLaunch.props.onClick();
    view = await panel.settle();
    const correctedChoice = findElement(view.element, (node) => node.type === "button" &&
      node.props.className?.includes("wb-source-item") && textContent(node.props.children).includes(correctedSource.filename));
    assert.ok(correctedChoice, "the fresh source list includes the owner-approved corrected source");
    correctedChoice.props.onClick();
    view = await panel.settle();
    assert.ok(calls.some((call) => call.route === `/api/v1/sources/${correctedID}`));
    assert.match(view.html, /Reviewed amendment changes the rate to USD 175 per hour/);
    assert.match(view.html, new RegExp(correctedSource.sha256));
    const sourceText = findElement(view.element, (node) => node.type === "textarea" && node.props.id === "source-text");
    assert.equal(sourceText?.props.value, correctedText);
    const back = findElement(view.element, (node) => node.type === "button" &&
      node.props.className?.includes("wb-back-button"));
    assert.ok(back, "the owner can return from the recovered source to the Workbench overview");
    back.props.onClick();
    view = await panel.settle();
    const draftLaunch = findElement(view.element, (node) => node.type === "button" &&
      textContent(node.props.children).includes("PayPal Sandbox") && typeof node.props.onClick === "function");
    assert.ok(draftLaunch, "the recovered Workbench has a draft-preview entry point");
    draftLaunch.props.onClick();
    view = await panel.settle();
    assert.match(view.html, /Source support/);
    assert.match(view.html, /USD 175 per hour/);
    assert.match(view.html, /Current for this date/);
    assert.match(view.html, /Explicitly superseded/);
    const correctedOption = findElement(view.element, (node) => typeof node.type === "function" &&
      node.type.name === "DraftEvidenceSelectionOption" && node.props.assertion?.id === correctedAssertionID);
    assert.equal(correctedOption?.props.currentness, "current");
    assert.equal(correctedOption.props.source?.sha256, correctedSource.sha256);
    assert.equal(correctedOption.props.span?.quote, correctedText);
    assert.match(view.html, /Provider draft creation locked/);
    assert.equal(calls.filter((call) => call.route === "/api/v1/workbench").length, 1);
    assert.equal(calls.filter((call) => call.route === `/api/v1/sources/${correctedID}`).length, 1);
    assert.ok(calls.every((call) => call.method === "GET"));
    assert.equal(calls.some((call) => /import|oauth|gmail|paypal\.com|api\.paypal/.test(call.route)), false);
  } finally {
    panel.dispose();
    globalThis.fetch = priorFetch;
  }
});
