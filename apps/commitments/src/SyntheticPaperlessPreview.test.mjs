import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { Window } from "happy-dom";
import { createServer } from "vite";

let vite;
let previewModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  previewModule = await vite.ssrLoadModule("/src/SyntheticPaperlessPreview.tsx");
});

after(async () => {
  await vite?.close();
});

test("synthetic document flow requires V1 before V2 and stales only its dependent approval", () => {
  const advance = previewModule.advanceSyntheticPaperlessPreview;
  let state = previewModule.initialSyntheticPaperlessPreview();
  assert.equal(advance(state, "IMPORT_V1"), state);
  state = advance(state, "OPEN_FIXTURE");
  const v1HTML = renderToStaticMarkup(React.createElement(previewModule.default, { state, onAction() {} }));
  assert.ok(v1HTML.includes(previewModule.syntheticPaperlessFixture.versions.v1.sourceText));
  assert.ok(v1HTML.includes(previewModule.syntheticPaperlessFixture.versions.v1.quote));
  assert.match(v1HTML, /Review this exact passage/);
  state = advance(state, "REVIEW_V1");
  state = advance(state, "IMPORT_V1");
  assert.deepEqual(state.importedVersions, ["v1"]);
  assert.equal(state.dependentApproval, "current");
  state = advance(state, "REVIEW_V2");
  assert.equal(advance(state, "IMPORT_V2"), state, "an unchanged USD 100 rate cannot be imported as an amendment");
  state = advance(state, { type: "SET_RATE", rateCents: 9500 });
  state = advance(state, "IMPORT_V2");
  assert.deepEqual(state.importedVersions, ["v1", "v2"]);
  assert.equal(state.dependentApproval, "stale");
  assert.equal(state.unrelatedApproval, "current");
  assert.equal(state.correctedApproval, "not-approved");
});

test("disconnect retains page-memory examples and reset clears them", () => {
  const advance = previewModule.advanceSyntheticPaperlessPreview;
  let state = previewModule.initialSyntheticPaperlessPreview();
  for (const action of ["OPEN_FIXTURE", "REVIEW_V1", "IMPORT_V1", "REVIEW_V2", { type: "SET_RATE", rateCents: 9500 }, "IMPORT_V2",
    "PREPARE_CORRECTED_DRAFT", "APPROVE_CORRECTED_DRAFT", "SHOW_RECEIPT", "DISCONNECT"]) {
    state = advance(state, action);
  }
  assert.equal(state.connected, false);
  assert.equal(state.step, "disconnected");
  assert.deepEqual(state.importedVersions, ["v1", "v2"]);
  assert.equal(state.dependentApproval, "stale");
  assert.equal(state.correctedApproval, "approved");
  state = advance(state, "RESET");
  assert.deepEqual(state, previewModule.initialSyntheticPaperlessPreview());
});

test("corrected draft needs fresh page-memory approval before its synthetic receipt", () => {
  const { advanceSyntheticPaperlessPreview: advance, initialSyntheticPaperlessPreview: initial } = previewModule;
  let state = initial();
  for (const action of ["OPEN_FIXTURE", "REVIEW_V1", "IMPORT_V1", "REVIEW_V2", { type: "SET_RATE", rateCents: 9500 }, "IMPORT_V2"]) state = advance(state, action);
  assert.equal(state.step, "impact");
  assert.equal(state.dependentApproval, "stale");
  assert.equal(state.unrelatedApproval, "current");
  assert.equal(advance(state, "SHOW_RECEIPT"), state, "cannot skip the corrected draft and fresh approval");

  state = advance(state, "PREPARE_CORRECTED_DRAFT");
  assert.equal(state.step, "corrected-draft");
  assert.equal(state.correctedApproval, "not-approved");
  assert.equal(advance(state, "SHOW_RECEIPT"), state, "cannot show a receipt before fresh approval");
  const pendingHTML = renderToStaticMarkup(React.createElement(previewModule.default, { state, onAction() {} }));
  assert.match(pendingHTML, /Corrected draft preview · USD 380\.00/);
  assert.match(pendingHTML, /STALE · refused for this corrected draft/);
  assert.match(pendingHTML, /Synthetic mileage reimbursement review[\s\S]*current/);
  assert.match(pendingHTML, /4 hours × USD 95\.00 per hour/);
  assert.match(pendingHTML, /Invoice total[\s\S]*USD 380\.00 · 4 × 95\.00/);
  assert.match(pendingHTML, /fixture:\/\/paperless\/paperless-synthetic-contractor-agreement\/v2/);
  assert.match(pendingHTML, /Record fresh synthetic approval/);
  assert.match(pendingHTML, /disabled/);

  state = advance(state, "APPROVE_CORRECTED_DRAFT");
  assert.equal(state.step, "approved-corrected-draft");
  assert.equal(state.dependentApproval, "stale", "fresh V2 review does not revive the V1 approval");
  assert.equal(state.unrelatedApproval, "current");
  state = advance(state, "SHOW_RECEIPT");
  assert.equal(state.step, "receipt");
  const receiptHTML = renderToStaticMarkup(React.createElement(previewModule.default, { state, onAction() {} }));
  assert.match(receiptHTML, /SYNTHETIC PREVIEW RECEIPT/);
  assert.match(receiptHTML, /SYNTHETIC-PREVIEW-RECEIPT-001/);
  assert.match(receiptHTML, /USD 380\.00/);
  assert.match(receiptHTML, /NO PAYPAL INVOICE OR PROVIDER RECEIPT/);
  assert.match(receiptHTML, /DRAFT PREVIEW · NOT CREATED OR SENT/);
  assert.match(receiptHTML, /Provider calls \/ writes[\s\S]*None/);
  assert.match(receiptHTML, /<summary>Open the cited V2 passage<\/summary>/);
  assert.ok(receiptHTML.includes(previewModule.buildSyntheticPaperlessV2(9500).quote), "the reopened receipt exposes the exact cited V2 passage");
  assert.match(receiptHTML, /fixture:\/\/paperless\/paperless-synthetic-contractor-agreement\/v2/);
  assert.match(receiptHTML, /Synthetic mileage reimbursement review[\s\S]*current/);

  const source = readFileSync(new URL("./SyntheticPaperlessPreview.tsx", import.meta.url), "utf8");
  assert.doesNotMatch(source, /\bfetch\s*\(|requestJSON|XMLHttpRequest|WebSocket/);
});

test("a returning preview can reconnect and revise the rate after a receipt without clearing its case", () => {
  const { advanceSyntheticPaperlessPreview: advance, initialSyntheticPaperlessPreview: initial, default: Preview } = previewModule;
  let state = initial();
  for (const action of [
    "OPEN_FIXTURE", "REVIEW_V1", "IMPORT_V1", "REVIEW_V2",
    { type: "SET_RATE", rateCents: 8750 }, "IMPORT_V2", "PREPARE_CORRECTED_DRAFT",
    "APPROVE_CORRECTED_DRAFT", "SHOW_RECEIPT",
  ]) state = advance(state, action);
  assert.equal(state.step, "receipt");
  const receiptHTML = renderToStaticMarkup(React.createElement(Preview, { state, onAction() {} }));
  assert.match(receiptHTML, /Try another rate/u);

  state = advance(state, "DISCONNECT");
  assert.equal(state.step, "disconnected");
  assert.equal(state.connected, false);
  assert.equal(state.correctedApproval, "approved", "disconnect preserves the recorded synthetic preview approval");
  const disconnectedHTML = renderToStaticMarkup(React.createElement(Preview, { state, onAction() {} }));
  assert.match(disconnectedHTML, /Return to this synthetic case/u);
  assert.match(disconnectedHTML, /Restart and clear the shared judge case/u);

  state = advance(state, "RECONNECT");
  assert.equal(state.step, "receipt");
  assert.equal(state.connected, true);
  state = advance(state, "TRY_ANOTHER_RATE");
  assert.equal(state.step, "v2-review");
  assert.equal(state.correctedApproval, "not-approved", "a changed rate revokes the prior preview approval");
  const revisionHTML = renderToStaticMarkup(React.createElement(Preview, { state, onAction() {} }));
  assert.match(revisionHTML, /Review another synthetic rate/u);
  assert.match(revisionHTML, /previous preview approval is no longer current/u);
  state = advance(state, { type: "SET_RATE", rateCents: 8250 });
  state = advance(state, "IMPORT_V2");
  assert.equal(state.proposedRateCents, 8250);
  assert.equal(state.dependentApproval, "stale", "the original V1 approval stays stale");
  assert.equal(state.unrelatedApproval, "current");
  assert.equal(state.correctedApproval, "not-approved");
  state = advance(state, "PREPARE_CORRECTED_DRAFT");
  state = advance(state, "APPROVE_CORRECTED_DRAFT");
  state = advance(state, "SHOW_RECEIPT");
  const revisedReceiptHTML = renderToStaticMarkup(React.createElement(Preview, { state, onAction() {} }));
  assert.match(revisedReceiptHTML, /USD 330\.00/u);
  assert.match(revisedReceiptHTML, /NO PAYPAL INVOICE OR PROVIDER RECEIPT/u);
});

test("a second rate in the same mounted preview requires a fresh corrected-draft confirmation", async () => {
  const dom = new Window({ url: "http://localhost/commitments/" });
  const originalDescriptors = new Map();
  for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    HTMLElement: dom.HTMLElement,
    Event: dom.Event,
    MutationObserver: dom.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
  })) {
    originalDescriptors.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  let root;
  try {
    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    const { createRoot } = await import("react-dom/client");
    root = createRoot(container);
    function Harness() {
      const [state, setState] = React.useState(previewModule.initialSyntheticPaperlessPreview());
      return React.createElement(previewModule.default, {
        state,
        onAction: (action) => setState((current) => previewModule.advanceSyntheticPaperlessPreview(current, action)),
      });
    }
    await React.act(async () => { root.render(React.createElement(Harness)); });
    const clickButton = async (label) => {
      const button = [...container.querySelectorAll("button")].find((candidate) => candidate.textContent.trim() === label);
      assert.ok(button, `missing button ${label}: ${container.textContent.slice(-800)}`);
      await React.act(async () => { button.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    };
    const confirmVisibleCheckbox = async () => {
      const checkbox = container.querySelector('input[type="checkbox"]');
      assert.ok(checkbox, `missing review confirmation: ${container.textContent.slice(-800)}`);
      await React.act(async () => { checkbox.click(); });
      assert.equal(checkbox.checked, true);
    };
    const setRate = async (value) => {
      const input = container.querySelector("#synthetic-paperless-rate");
      assert.ok(input);
      const setter = Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value").set;
      await React.act(async () => {
        setter.call(input, value);
        input.dispatchEvent(new dom.Event("input", { bubbles: true }));
      });
    };
    const approveOneRate = async (rate) => {
      await clickButton("Open synthetic document");
      await clickButton("Review this exact passage");
      await confirmVisibleCheckbox();
      await clickButton("Add V1 to the shared judge case");
      await clickButton("Review the V2 change");
      await setRate(rate);
      await confirmVisibleCheckbox();
      await clickButton("Add this V2 rate to the shared judge case");
      await clickButton("Review the corrected draft preview");
      await confirmVisibleCheckbox();
      await clickButton("Record fresh synthetic approval");
      await clickButton("Show synthetic preview receipt");
    };

    await approveOneRate("87.50");
    await clickButton("Try another rate");
    await setRate("82.50");
    await confirmVisibleCheckbox();
    await clickButton("Add this V2 rate to the shared judge case");
    await clickButton("Review the corrected draft preview");
    const freshConfirmation = container.querySelector('input[type="checkbox"]');
    assert.ok(freshConfirmation);
    const freshApprovalButton = [...container.querySelectorAll("button")].find((button) => button.textContent.trim() === "Record fresh synthetic approval");
    assert.equal(freshConfirmation.checked, false, "the first round's approval cannot carry into the second rate");
    assert.ok(freshApprovalButton?.disabled, "the second rate needs its own fresh confirmation");
    await confirmVisibleCheckbox();
    await clickButton("Record fresh synthetic approval");
    await clickButton("Show synthetic preview receipt");
    assert.match(container.textContent, /USD 330\.00/u);
  } finally {
    if (root) await React.act(async () => { root.unmount(); });
    for (const [key, descriptor] of originalDescriptors) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    dom.close();
  }
});

test("the V2 screen shows the selected rate in its exact synthetic passage and makes no network calls", () => {
  const { advanceSyntheticPaperlessPreview: advance, initialSyntheticPaperlessPreview: initial } = previewModule;
  let state = initial();
  for (const action of ["OPEN_FIXTURE", "REVIEW_V1", "IMPORT_V1", "REVIEW_V2", { type: "SET_RATE", rateCents: 9500 }]) state = advance(state, action);
  const html = renderToStaticMarkup(React.createElement(previewModule.default, { state, onAction() {} }));
  const fixture = previewModule.buildSyntheticPaperlessV2(9500);
  assert.ok(html.includes(fixture.sourceText));
  assert.ok(html.includes(fixture.quote));
  assert.match(html, /4 hours × USD 95\.00 = USD 380\.00/);
  assert.match(html, /UNTRUSTED SYNTHETIC AMENDMENT/);
  assert.match(html, /does not approve an external action/);

  const source = readFileSync(new URL("./SyntheticPaperlessPreview.tsx", import.meta.url), "utf8");
  assert.doesNotMatch(source, /\bfetch\s*\(|requestJSON|XMLHttpRequest|WebSocket/);
});

test("the judge can enter a variable rate and calculations stay in integer cents", () => {
  const { parseSyntheticRateInput, formatSyntheticUSD, buildSyntheticPaperlessV2 } = previewModule;
  assert.equal(parseSyntheticRateInput("95"), 9500);
  assert.equal(parseSyntheticRateInput("95.5"), 9550);
  assert.equal(parseSyntheticRateInput("95.05"), 9505);
  assert.equal(parseSyntheticRateInput("0"), null);
  assert.equal(parseSyntheticRateInput("12.345"), null);
  assert.equal(parseSyntheticRateInput("10000"), null);
  assert.equal(formatSyntheticUSD(38000), "USD 380.00");
  assert.equal(buildSyntheticPaperlessV2(9500).totalCents, 38000);
  assert.equal(buildSyntheticPaperlessV2(9550).totalCents, 38200);
});
