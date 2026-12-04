import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panelModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/src/components/PayPalDraftReconciliationPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const operation = {
  operation_id: `op_${"a".repeat(32)}`,
  operation_type: "invoice.draft.create",
  environment: "sandbox",
  authorization_status: "consumed",
  execution_status: "unknown",
  attempt_status: "unknown",
  payload_sha256: "1".repeat(64),
  synthetic_only_confirmed: true,
};

function bindingFor(candidate = operation, available = true) {
  return panelModule.buildPayPalDraftReconciliationOperationBinding(candidate, available);
}

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function reconciliation(status = "verified", operationID = operation.operation_id) {
  return {
    operation_id: operationID,
    status,
    read_only: true,
    provider_state_change_attempted: false,
  };
}

function receiptHistory(overrides = {}) {
  return {
    verified: true, read_only: true, receipts_checked: 0, history_events_checked: 2,
    source_scope_classifications_checked: 0, source_scope_proof_receipts_checked: 0,
    source_scope_proof_invalidations_checked: 0, synthetic_session_sources_checked: 1,
    synthetic_session_assertions_checked: 1, source_extraction_events_checked: 0,
    approvals_checked: 1, terminal_attempts_without_receipts: 0, ...overrides,
  };
}

function makeInteractivePanel(props) {
  const slots = [];
  let cursor = 0;
  let pendingEffects = [];
  const sameDependencies = (left, right) => Array.isArray(left) && Array.isArray(right) &&
    left.length === right.length && left.every((value, index) => Object.is(value, right[index]));
  const hooks = {
    useState(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: typeof initial === "function" ? initial() : initial };
      return [slots[index].value, (next) => { slots[index].value = typeof next === "function" ? next(slots[index].value) : next; }];
    },
    useRef(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: { current: initial } };
      return slots[index].value;
    },
    useEffect(effect, dependencies) {
      const index = cursor++;
      if (!slots[index] || !sameDependencies(slots[index].dependencies, dependencies)) {
        slots[index] = { dependencies };
        pendingEffects.push(effect);
      }
    },
    useLayoutEffect(effect, dependencies) { hooks.useEffect(effect, dependencies); },
  };
  function render() {
    cursor = 0;
    const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
    const prior = internals.H;
    let element;
    try { internals.H = hooks; element = panelModule.default(props); }
    finally { internals.H = prior; }
    return { element, html: renderToStaticMarkup(element) };
  }
  async function settle() {
    for (let turn = 0; turn < 5; turn += 1) {
      render();
      const effects = pendingEffects;
      pendingEffects = [];
      for (const effect of effects) effect();
      for (let tick = 0; tick < 8; tick += 1) await new Promise((done) => setImmediate(done));
    }
    return render();
  }
  return { render, settle, update(nextProps) { props = nextProps; } };
}

function findElement(node, matches) {
  if (Array.isArray(node)) return node.map((child) => findElement(child, matches)).find(Boolean);
  if (!React.isValidElement(node)) return undefined;
  if (matches(node)) return node;
  return findElement(node.props.children, matches);
}

function accountReadiness(status = "consumed") {
  return {
    operation_id: operation.operation_id, account_reference: "acct-0123456789abcdef",
    status, current: false, owner_proof_verified: true, read_only: true,
    provider_writes_enabled: false,
    checked_at: new Date().toISOString(),
    blockers: status === "stale" ? ["Approved source evidence was superseded; this approval is stale."]
      : ["The operation is no longer awaiting this approval; the one-use authorization is not current."],
  };
}

function linkedAccount() {
  return { configured: true, ledger_quarantined: false,
    status: { check_id: `pai_${"d".repeat(32)}`, checked_at: new Date().toISOString(),
      evidence_sha256: "4".repeat(64), verified_account: true, account_type: "BUSINESS",
      account_reference: "acct-0123456789abcdef" } };
}

test("panel presents the exact synthetic operation and stays disabled until integration reports readiness", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { operation }));
  assert.match(html, /Reconcile this UNKNOWN draft/);
  assert.match(html, new RegExp(operation.operation_id));
  assert.match(html, /Saved draft SHA-256/);
  assert.match(html, new RegExp(operation.payload_sha256));
  assert.match(html, /One-use authorization<\/dt><dd>consumed/);
  assert.match(html, /synthetic-only/);
  assert.match(html, /never repeats draft creation, sends an invoice, records payment, or changes provider state/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/invoices\/read/);
  assert.match(html, /packaged credential and same-user boundary qualifies/);
  assert.match(html, /invoice search and exact invoice readback/);
  assert.doesNotMatch(html, /<button[^>]*>create draft|<button[^>]*>create invoice|<button[^>]*>retry create/i);
  assert.match(html, /disabled/);
  assert.doesNotMatch(html, /send invoice|record payment/i);
});

test("only exact synthetic Sandbox draft attempts in UNKNOWN are eligible", () => {
  assert.equal(panelModule.isPayPalDraftReconciliationEligible(operation), true);
  assert.equal(panelModule.isPayPalDraftReconciliationEligible({ ...operation, environment: "live" }), false);
  assert.equal(panelModule.isPayPalDraftReconciliationEligible({ ...operation, operation_type: "invoice.send" }), false);
  assert.equal(panelModule.isPayPalDraftReconciliationEligible({ ...operation, synthetic_only_confirmed: false }), false);
  assert.equal(panelModule.isPayPalDraftReconciliationEligible({ ...operation, execution_status: "verified" }), false);
  assert.equal(panelModule.isPayPalDraftReconciliationEligible({ ...operation, attempt_status: "pending" }), false);
});

test("missing or changed saved draft identity blocks the rendered read-only control", () => {
  assert.equal(panelModule.hasExactPayPalDraftReconciliationIdentity(operation), true);
  for (const changed of [
    { payload_sha256: undefined }, { payload_sha256: "2".repeat(64) + "x" },
    { payload_sha256: "A".repeat(64) }, { authorization_status: "revoked" },
    { authorization_status: undefined },
    { operation_id: "bad/id" }, { receipt_id: `rcp_${"b".repeat(32)}` },
    { receipt_sha256: "3".repeat(64) }, { receipt_id: null },
  ]) {
    const candidate = { ...operation, ...changed };
    assert.equal(panelModule.hasExactPayPalDraftReconciliationIdentity(candidate), false);
    const html = renderToStaticMarkup(React.createElement(panelModule.default, { operation: candidate, available: true }));
    assert.match(html, /exact operation ID, saved draft fingerprint, consumed authorization, or UNKNOWN receipt state is inconsistent/i);
    assert.match(html, /One-use authorization<\/dt><dd>unverified/);
    assert.match(html, /<button[^>]*disabled=""[^>]*>Reconcile this exact draft<\/button>/);
    assert.doesNotMatch(html, /Create another draft|Send invoice|Record payment/);
  }
});

test("request requires exact user confirmation and sends only the operation-bound read flag", async () => {
  let calls = 0;
  const fetcher = async (url, init = {}) => {
    calls += 1;
    assert.equal(url, `/api/v1/execution/operations/${operation.operation_id}/reconcile`);
    assert.equal(init.method, "POST");
    assert.equal(init.credentials, "same-origin");
    assert.deepEqual(JSON.parse(init.body), { confirm: true });
    assert.equal(init.headers["Content-Type"], "application/json");
    return jsonResponse(reconciliation());
  };
  await assert.rejects(panelModule.requestPayPalDraftReconciliation(operation, false, { fetcher }), /Confirm this exact operation/);
  await assert.rejects(panelModule.requestPayPalDraftReconciliation({ ...operation, execution_status: "pending" }, true, { fetcher }), /Only an exact synthetic Sandbox draft/);
  await assert.rejects(panelModule.requestPayPalDraftReconciliation({ ...operation, operation_id: "bad/id" }, true, { fetcher }), /local operation ID is invalid/);
  await assert.rejects(panelModule.requestPayPalDraftReconciliation({ ...operation, payload_sha256: "2".repeat(64), authorization_status: "revoked" }, true, { fetcher }), /saved draft fingerprint or one-use authorization state changed/);
  for (const missingDigest of [undefined, null, ""]) {
    await assert.rejects(
      panelModule.requestPayPalDraftReconciliation({ ...operation, payload_sha256: missingDigest }, true, { fetcher }),
      /saved draft fingerprint or one-use authorization state changed/,
    );
  }
  assert.equal(calls, 0);
  assert.deepEqual(await panelModule.requestPayPalDraftReconciliation(operation, true, { fetcher }), reconciliation());
  assert.equal(calls, 1);
});

test("response validation binds local operation, read-only result, and allowed reconciliation state", () => {
  for (const status of ["verified", "unknown", "review_required"]) {
    assert.deepEqual(panelModule.validatePayPalDraftReconciliationResponse(operation.operation_id, reconciliation(status)), reconciliation(status));
  }
  assert.throws(() => panelModule.validatePayPalDraftReconciliationResponse(operation.operation_id, reconciliation("verified", "op_" + "b".repeat(32))), /does not match this exact/);
  assert.throws(() => panelModule.validatePayPalDraftReconciliationResponse(operation.operation_id, { ...reconciliation(), read_only: false }), /does not match this exact/);
  assert.throws(() => panelModule.validatePayPalDraftReconciliationResponse(operation.operation_id, { ...reconciliation(), provider_state_change_attempted: true }), /does not match this exact/);
  assert.throws(() => panelModule.validatePayPalDraftReconciliationResponse(operation.operation_id, { ...reconciliation(), status: "paid" }), /does not match this exact/);
  for (const status of [["verified"], ["unknown"], ["review_required"], { value: "verified" }]) {
    assert.throws(() => panelModule.validatePayPalDraftReconciliationResponse(operation.operation_id, { ...reconciliation(), status }),
      /does not match this exact/, "only a primitive terminal or UNKNOWN status can become a result");
  }
  assert.throws(() => panelModule.validatePayPalDraftReconciliationResponse(operation.operation_id, {
    ...reconciliation(), provider_invoice_id: "INV2-SYNTHETIC-SECRET",
  }), /does not match this exact/, "provider identity must not enter the redacted UI result");
  assert.throws(() => panelModule.validatePayPalDraftReconciliationResponse(operation.operation_id, null), /does not match this exact/);
});

test("terminal reconciliation closes stale read controls while UNKNOWN allows only a new confirmed read", () => {
  const binding = bindingFor();
  const initial = panelModule.emptyPayPalDraftReconciliationReadState(binding);
  const verified = panelModule.reducePayPalDraftReconciliationReadState(initial, {
    type: "resolved", operationBinding: binding, result: reconciliation("verified"),
  });
  const reviewRequired = panelModule.reducePayPalDraftReconciliationReadState(initial, {
    type: "resolved", operationBinding: binding, result: reconciliation("review_required"),
  });
  const stillUnknown = panelModule.reducePayPalDraftReconciliationReadState(initial, {
    type: "resolved", operationBinding: binding, result: reconciliation("unknown"),
  });
  assert.equal(panelModule.canRequestPayPalDraftReconciliation(true, true, true, true, false, verified.result), false);
  assert.equal(panelModule.canRequestPayPalDraftReconciliation(true, true, true, true, false, reviewRequired.result), false);
  assert.equal(panelModule.canRequestPayPalDraftReconciliation(true, true, true, false, false, stillUnknown.result), false);
  assert.equal(panelModule.canRequestPayPalDraftReconciliation(true, true, true, true, false, stillUnknown.result), true);
  assert.equal(panelModule.canRequestPayPalDraftReconciliation(true, true, false, true, false, stillUnknown.result), false);
  assert.equal(panelModule.canRequestPayPalDraftReconciliation(true, false, true, true, false, stillUnknown.result), false);
  assert.equal(panelModule.canRequestPayPalDraftReconciliation(false, true, true, true, false, stillUnknown.result), false);
  assert.equal(panelModule.canRequestPayPalDraftReconciliation(true, true, true, true, true, stillUnknown.result), false);
  const verifiedHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDraftReconciliationResult, { result: verified.result }));
  assert.match(verifiedHTML, /open saved result and receipt review/i);
  const mismatchHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDraftReconciliationResult, { result: reviewRequired.result }));
  assert.match(mismatchHTML, /inspect saved activity and receipt/i);
});

test("mounted UNKNOWN controls wait for a verified local receipt history", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { operation, available: true }));
  assert.match(html, /<input[^>]*type="checkbox"[^>]*disabled=""/);
  assert.match(html, /<button[^>]*disabled=""[^>]*>Reconcile this exact draft<\/button>/);
  assert.doesNotMatch(html, /Create another draft|Send invoice|Record payment/);
});

test("unavailable or mismatched receipt history denies reconciliation before provider-route entry", async () => {
  for (const response of [
    jsonResponse({ error: "private ledger detail" }, 409),
    jsonResponse(receiptHistory({ verified: false })),
    jsonResponse(receiptHistory({ read_only: false })),
    jsonResponse(receiptHistory({ receipts_checked: -1 })),
    jsonResponse(receiptHistory({ terminal_attempts_without_receipts: 1 })),
    new Response("not json", { status: 200 }),
  ]) {
    const calls = [];
    let refreshed = 0;
    await assert.rejects(panelModule.requestPayPalDraftReconciliationAfterReceiptVerification(operation, true, {
      fetcher: async (url, init = {}) => {
        calls.push({ url, method: init.method });
        assert.equal(url, "/api/v1/execution/receipts/verify");
        return response;
      },
    }, () => { refreshed += 1; }), /receipt|integrity/i);
    assert.deepEqual(calls, [{ url: "/api/v1/execution/receipts/verify", method: "GET" }]);
    assert.equal(refreshed, 1);
  }
});

test("mounted UNKNOWN recovery rejects an expanded receipt-integrity reply before consent", async () => {
  const calls = [];
  const fetcher = async (url, init = {}) => {
    calls.push([init.method, url]);
    if (url === "/api/v1/execution/receipts/verify") {
      return jsonResponse({ ...receiptHistory(), private_quote: "SYNTHETIC PRIVATE BODY", ledger_quarantined: true });
    }
    if (url === `/api/v1/execution/operations/${operation.operation_id}/approval-readiness`) {
      return jsonResponse(accountReadiness());
    }
    if (url === "/api/v1/execution/paypal/sandbox-account-identity") return jsonResponse(linkedAccount());
    throw new Error("a malformed integrity reply must not enter the reconcile route");
  };
  const shown = await makeInteractivePanel({ operation, available: true, fetcher }).settle();
  const consent = findElement(shown.element, (node) => node.type === "input" && node.props.type === "checkbox");
  const reconcile = findElement(shown.element, (node) => node.type === "button" && node.props.children === "Reconcile this exact draft");
  assert.equal(consent.props.disabled, true);
  assert.equal(reconcile.props.disabled, true);
  assert.match(shown.html, /receipt verification did not match the read-only integrity contract/);
  assert.doesNotMatch(shown.html, /SYNTHETIC PRIVATE BODY|ledger_quarantined|Create another draft|Send invoice|Record payment/);
  assert.deepEqual(calls, [
    ["GET", "/api/v1/execution/receipts/verify"],
    ["GET", `/api/v1/execution/operations/${operation.operation_id}/approval-readiness`],
    ["GET", "/api/v1/execution/paypal/sandbox-account-identity"],
  ]);
});

test("fresh receipt integrity permits only exact read-only UNKNOWN reconciliation and refresh", async () => {
  const calls = [];
  let refreshed = 0;
  const result = await panelModule.requestPayPalDraftReconciliationAfterReceiptVerification(operation, true, {
    fetcher: async (url, init = {}) => {
      calls.push({ url, method: init.method, body: init.body });
      if (url === "/api/v1/execution/receipts/verify") {
        assert.equal(init.credentials, "same-origin");
        assert.equal(init.cache, "no-store");
        return jsonResponse(receiptHistory());
      }
      assert.equal(url, `/api/v1/execution/operations/${operation.operation_id}/reconcile`);
      return jsonResponse(reconciliation("unknown"));
    },
  }, () => { refreshed += 1; });
  assert.equal(result.status, "unknown");
  assert.deepEqual(calls, [
    { url: "/api/v1/execution/receipts/verify", method: "GET", body: undefined },
    { url: `/api/v1/execution/operations/${operation.operation_id}/reconcile`, method: "POST", body: '{"confirm":true}' },
  ]);
  assert.equal(refreshed, 1);
  assert.equal(calls.some(({ url }) => /\/create|\/dispatch|\/send|\/payment/.test(url)), false);
});

test("malformed and unavailable responses remain errors without exposing response details", async () => {
  await assert.rejects(panelModule.requestPayPalDraftReconciliation(operation, true, {
    fetcher: async () => new Response("not json", { status: 200 }),
  }), /invalid response/);
  await assert.rejects(panelModule.requestPayPalDraftReconciliation(operation, true, {
    fetcher: async () => jsonResponse({ error: "same-user boundary is not qualified" }, 409),
  }), /account binding, ledger, or current read scope is not eligible/);
  await assert.rejects(panelModule.requestPayPalDraftReconciliation(operation, true, {
    fetcher: async () => jsonResponse({ error: "provider detail must not leak" }, 503),
  }), (error) => error.message.includes("Keep the operation UNKNOWN") && !error.message.includes("provider detail"));
});

test("lost read-only response refreshes saved activity without replaying draft creation", async () => {
  const calls = [];
  const refreshedStates = [];
  let savedStatus = "unknown";
  const fetcher = async (url, init = {}) => {
    calls.push({ url, method: init.method, body: init.body ? JSON.parse(init.body) : undefined });
    if (url === "/api/v1/execution/receipts/verify") return jsonResponse(receiptHistory());
    savedStatus = "verified"; // The synthetic service persisted a readback before its response was lost.
    throw new Error("private provider or transport detail must not reach the panel");
  };
  await assert.rejects(
    panelModule.requestPayPalDraftReconciliationAfterReceiptVerification(operation, true, { fetcher }, () => {
      refreshedStates.push(savedStatus);
    }),
    (error) => error.message.includes("saved outcome may have changed") &&
      error.message.includes("refresh activity before another explicit read-only check") &&
      !error.message.includes("private provider or transport detail"),
  );
  assert.deepEqual(refreshedStates, ["verified"]);
  assert.deepEqual(calls, [
    { url: "/api/v1/execution/receipts/verify", method: "GET", body: undefined },
    { url: `/api/v1/execution/operations/${operation.operation_id}/reconcile`, method: "POST", body: { confirm: true } },
  ]);
  assert.equal(calls.some(({ url }) => /create|dispatch|send|payment/i.test(url)), false);
});

test("result copy keeps UNKNOWN unresolved and verified distinct from payment", () => {
  const unknownHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDraftReconciliationResult, { result: reconciliation("unknown") }));
  assert.match(unknownHTML, /UNKNOWN/);
  assert.match(unknownHTML, /Do not create another draft/);
  assert.match(unknownHTML, /Redacted reconciliation result for operation/);
  const verifiedHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDraftReconciliationResult, { result: reconciliation("verified") }));
  assert.match(verifiedHTML, /does not establish payment/);
  assert.match(verifiedHTML, /no provider state change attempted/);
  const reviewHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDraftReconciliationResult, { result: reconciliation("review_required") }));
  assert.match(reviewHTML, /needs owner review/);
  assert.match(reviewHTML, /Do not create another draft/);
});

test("mismatched returned DRAFT remains review-required and no longer exposes reconciliation controls", () => {
  const mismatchedOperation = { ...operation, execution_status: "mismatch", attempt_status: "mismatch" };
  assert.equal(panelModule.isPayPalDraftReconciliationEligible(mismatchedOperation), false);
  const panelHTML = renderToStaticMarkup(React.createElement(panelModule.default, {
    operation: mismatchedOperation,
    available: true,
  }));
  assert.equal(panelHTML, "", "a terminal mismatch must not offer another reconciliation attempt");

  const resultHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDraftReconciliationResult, {
    result: reconciliation("review_required"),
  }));
  assert.match(resultHTML, /role="alert"/);
  assert.match(resultHTML, /needs owner review/);
  assert.match(resultHTML, /Do not create another draft or take another provider action/);
  assert.match(resultHTML, /no provider state change attempted/);
  assert.doesNotMatch(resultHTML, /<button|INV2-|recipient@example\.test/i);
});

test("an explicit retry after UNKNOWN repeats only read-only search and readback, never draft creation", async () => {
  const calls = [];
  const outcomes = [reconciliation("unknown"), reconciliation("unknown")];
  const fetcher = async (url, init = {}) => {
    calls.push({ url, method: init.method, body: JSON.parse(init.body) });
    return jsonResponse(outcomes.shift());
  };

  const first = await panelModule.requestPayPalDraftReconciliation(operation, true, { fetcher });
  assert.equal(first.status, "unknown");
  const receipt = renderToStaticMarkup(React.createElement(panelModule.PayPalDraftReconciliationResult, { result: first }));
  assert.match(receipt, /UNKNOWN/);
  assert.match(receipt, new RegExp(operation.operation_id));
  assert.match(receipt, /read only/);

  const retry = await panelModule.requestPayPalDraftReconciliation(operation, true, { fetcher });
  assert.equal(retry.status, "unknown");
  const expectedPath = `/api/v1/execution/operations/${operation.operation_id}/reconcile`;
  assert.deepEqual(calls, [
    { url: expectedPath, method: "POST", body: { confirm: true } },
    { url: expectedPath, method: "POST", body: { confirm: true } },
  ]);
  assert.equal(calls.some(({ url }) => /create|dispatch|send|payment/i.test(url)), false);
});

test("UNKNOWN receipt remains visible through a later read failure until a newer result replaces it", () => {
  const unknown = reconciliation("unknown");
  const verified = reconciliation("verified");
  const operationBinding = bindingFor();
  const shown = panelModule.reducePayPalDraftReconciliationReadState(
    panelModule.emptyPayPalDraftReconciliationReadState(operationBinding),
    { type: "resolved", operationBinding, result: unknown },
  );
  const retrying = panelModule.reducePayPalDraftReconciliationReadState(shown, { type: "begin", operationBinding });
  assert.equal(retrying.result, unknown);
  assert.equal(retrying.error, "");

  const failed = panelModule.reducePayPalDraftReconciliationReadState(retrying, {
    type: "failed",
    operationBinding,
    error: "The read-only search is temporarily unavailable; the operation remains UNKNOWN.",
  });
  assert.equal(failed.result, unknown);
  assert.match(failed.error, /remains UNKNOWN/);

  const recovered = panelModule.reducePayPalDraftReconciliationReadState(failed, {
    type: "resolved",
    operationBinding,
    result: verified,
  });
  assert.equal(recovered.result, verified);
  assert.equal(recovered.error, "");
});

test("an unavailable reconciliation keeps UNKNOWN visible and recovers only after an explicit read-only retry", async () => {
  const calls = [];
  const responses = [
    jsonResponse(reconciliation("unknown")),
    jsonResponse({ error: "provider response details must not leak" }, 503),
    jsonResponse(reconciliation("verified")),
  ];
  const fetcher = async (url, init = {}) => {
    calls.push({ url, method: init.method, body: JSON.parse(init.body) });
    return responses.shift();
  };
  const operationBinding = bindingFor();
  let state = panelModule.emptyPayPalDraftReconciliationReadState(operationBinding);

  state = panelModule.reducePayPalDraftReconciliationReadState(state, { type: "begin", operationBinding });
  const unknown = await panelModule.requestPayPalDraftReconciliation(operation, true, { fetcher });
  state = panelModule.reducePayPalDraftReconciliationReadState(state, { type: "resolved", operationBinding, result: unknown });
  assert.equal(state.result.status, "unknown");
  const unknownHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDraftReconciliationResult, { result: state.result }));
  assert.match(unknownHTML, /UNKNOWN/);
  assert.match(unknownHTML, /Do not create another draft/);
  assert.match(unknownHTML, /no provider state change attempted/);
  assert.equal(calls.length, 1);

  state = panelModule.reducePayPalDraftReconciliationReadState(state, { type: "begin", operationBinding });
  let failure;
  try {
    await panelModule.requestPayPalDraftReconciliation(operation, true, { fetcher });
  } catch (error) {
    failure = error;
  }
  assert.ok(failure instanceof Error);
  state = panelModule.reducePayPalDraftReconciliationReadState(state, {
    type: "failed",
    operationBinding,
    error: failure.message,
  });
  assert.equal(calls.length, 2, "an unavailable read must not trigger an automatic retry");
  assert.equal(state.result.status, "unknown", "the last user-visible reconciliation remains available");
  assert.match(state.error, /Keep the operation UNKNOWN and do not create another draft/);
  assert.doesNotMatch(state.error, /provider response details/);
  const failedHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDraftReconciliationResult, { result: state.result }));
  assert.match(failedHTML, /UNKNOWN/);
  assert.match(failedHTML, /Do not create another draft/);

  state = panelModule.reducePayPalDraftReconciliationReadState(state, { type: "begin", operationBinding });
  const recovered = await panelModule.requestPayPalDraftReconciliation(operation, true, { fetcher });
  state = panelModule.reducePayPalDraftReconciliationReadState(state, { type: "resolved", operationBinding, result: recovered });
  assert.equal(state.result.status, "verified");
  assert.equal(state.error, "");
  const recoveredHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDraftReconciliationResult, { result: state.result }));
  assert.match(recoveredHTML, /matched the stored draft fields/);
  assert.match(recoveredHTML, /does not establish payment/);

  const expectedPath = `/api/v1/execution/operations/${operation.operation_id}/reconcile`;
  assert.deepEqual(calls, [
    { url: expectedPath, method: "POST", body: { confirm: true } },
    { url: expectedPath, method: "POST", body: { confirm: true } },
    { url: expectedPath, method: "POST", body: { confirm: true } },
  ]);
  assert.equal(calls.some(({ url }) => /create|dispatch|send|payment/i.test(url)), false);
});

test("confirmation, result, and late events stay bound to one exact operation snapshot", () => {
  const anotherOperation = { ...operation, operation_id: `op_${"b".repeat(32)}` };
  const originalBinding = bindingFor(operation);
  const nextBinding = bindingFor(anotherOperation);
  const changedStateBinding = bindingFor({ ...operation, attempt_status: "pending" });
  const changedPayloadBinding = bindingFor({ ...operation, payload_sha256: "2".repeat(64) });
  const changedAuthorizationBinding = bindingFor({ ...operation, authorization_status: "revoked" });
  const changedReceiptBinding = bindingFor({ ...operation, receipt_sha256: "3".repeat(64) });
  const unavailableBinding = bindingFor(operation, false);

  assert.equal(panelModule.isPayPalDraftReconciliationConfirmationCurrent(originalBinding, originalBinding), true);
  assert.equal(panelModule.isPayPalDraftReconciliationConfirmationCurrent(originalBinding, nextBinding), false);
  assert.equal(panelModule.isPayPalDraftReconciliationConfirmationCurrent(originalBinding, changedStateBinding), false);
  assert.equal(panelModule.isPayPalDraftReconciliationConfirmationCurrent(originalBinding, changedPayloadBinding), false);
  assert.equal(panelModule.isPayPalDraftReconciliationConfirmationCurrent(originalBinding, changedAuthorizationBinding), false);
  assert.equal(panelModule.isPayPalDraftReconciliationConfirmationCurrent(originalBinding, changedReceiptBinding), false);
  assert.equal(panelModule.isPayPalDraftReconciliationConfirmationCurrent(originalBinding, unavailableBinding), false);

  const priorResult = panelModule.reducePayPalDraftReconciliationReadState(
    panelModule.emptyPayPalDraftReconciliationReadState(originalBinding),
    { type: "resolved", operationBinding: originalBinding, result: reconciliation("unknown") },
  );
  assert.equal(panelModule.isPayPalDraftReconciliationReadStateCurrent(priorResult, originalBinding), true);
  assert.equal(panelModule.isPayPalDraftReconciliationReadStateCurrent(priorResult, nextBinding), false);
  assert.equal(panelModule.isPayPalDraftReconciliationReadStateCurrent(priorResult, changedStateBinding), false);
  assert.equal(panelModule.isPayPalDraftReconciliationReadStateCurrent(priorResult, changedPayloadBinding), false);
  assert.equal(panelModule.isPayPalDraftReconciliationReadStateCurrent(priorResult, changedAuthorizationBinding), false);
  const hiddenPriorResult = panelModule.readPayPalDraftReconciliationStateForBinding(priorResult, nextBinding);
  assert.equal(hiddenPriorResult.result, null);
  assert.equal(hiddenPriorResult.error, "");

  const priorError = panelModule.reducePayPalDraftReconciliationReadState(priorResult, {
    type: "failed",
    operationBinding: originalBinding,
    error: "Previous operation read failed.",
  });
  const hiddenPriorError = panelModule.readPayPalDraftReconciliationStateForBinding(priorError, nextBinding);
  assert.equal(hiddenPriorError.result, null);
  assert.equal(hiddenPriorError.error, "");

  const nextState = panelModule.emptyPayPalDraftReconciliationReadState(nextBinding);
  const ignoredLateResult = panelModule.reducePayPalDraftReconciliationReadState(nextState, {
    type: "resolved",
    operationBinding: originalBinding,
    result: reconciliation("verified"),
  });
  assert.equal(ignoredLateResult, nextState, "a late response for the previous operation must not populate the next operation");
  assert.equal(ignoredLateResult.result, null);
  assert.equal(ignoredLateResult.error, "");

  assert.equal(panelModule.isCurrentPayPalDraftReconciliation(2, 2, originalBinding, originalBinding), true);
  assert.equal(panelModule.isCurrentPayPalDraftReconciliation(2, 2, originalBinding, nextBinding), false);
  assert.equal(panelModule.isCurrentPayPalDraftReconciliation(2, 2, originalBinding, changedPayloadBinding), false);
  assert.equal(panelModule.isCurrentPayPalDraftReconciliation(2, 3, originalBinding, originalBinding), false);
});

test("mounted stale amendment denial and UNKNOWN reconcile consume one click before rerender", async () => {
  const readinessPath = `/api/v1/execution/operations/${operation.operation_id}/approval-readiness`;
  const reconcilePath = `/api/v1/execution/operations/${operation.operation_id}/reconcile`;
  const calls = [];
  let readinessStatus = "stale";
  let deferFreshReadiness;
  let readinessCount = 0;
  let activityRefreshes = 0;
  const fetcher = (route, init = {}) => {
    const path = String(route);
    calls.push({ path, method: init.method, body: init.body ? JSON.parse(init.body) : undefined });
    if (path === "/api/v1/execution/receipts/verify") return Promise.resolve(jsonResponse(receiptHistory()));
    if (path === readinessPath) {
      readinessCount += 1;
      if (readinessStatus === "consumed" && readinessCount === 3) {
        return new Promise((resolve) => { deferFreshReadiness = () => resolve(jsonResponse(accountReadiness("consumed"))); });
      }
      return Promise.resolve(jsonResponse(accountReadiness(readinessStatus)));
    }
    if (path === "/api/v1/execution/paypal/sandbox-account-identity") return Promise.resolve(jsonResponse(linkedAccount()));
    if (path === reconcilePath) return Promise.resolve(jsonResponse(reconciliation("unknown")));
    throw new Error("unexpected synthetic route");
  };
  const stalePanel = makeInteractivePanel({ operation, available: true, fetcher,
    onReconciled: () => { activityRefreshes += 1; } });
  let shown = await stalePanel.settle();
  assert.match(shown.html, /approval is missing, stale, mismatched, or not consumed/);
  const reconcileButton = (element) => findElement(element, (node) => node.type === "button" &&
    node.props.children === "Reconcile this exact draft");
  assert.equal(reconcileButton(shown.element).props.disabled, true);
  reconcileButton(shown.element).props.onClick();
  assert.equal(calls.some(({ path }) => path === reconcilePath), false,
    "accepted-amendment stale readiness denies reconciliation before the read route");
  assert.equal(activityRefreshes, 0);

  readinessStatus = "consumed";
  const refreshed = makeInteractivePanel({ operation, available: true, fetcher,
    onReconciled: () => { activityRefreshes += 1; } });
  shown = await refreshed.settle();
  const consent = findElement(shown.element, (node) => node.type === "input" && node.props.type === "checkbox");
  assert.equal(consent.props.disabled, false);
  consent.props.onChange({ target: { checked: true } });
  shown = refreshed.render();
  const capturedButton = reconcileButton(shown.element);
  capturedButton.props.onClick();
  capturedButton.props.onClick();
  assert.equal(calls.filter(({ path }) => path === readinessPath).length, 3,
    "two rapid clicks make only one fresh account preflight");
  assert.equal(calls.some(({ path }) => path === reconcilePath), false);
  deferFreshReadiness();
  shown = await refreshed.settle();
  assert.match(shown.html, /UNKNOWN/);
  assert.match(shown.html, /Do not create another draft/);
  assert.equal(calls.filter(({ path }) => path === reconcilePath).length, 1,
    "the consumed UNKNOWN operation permits one explicit read-only reconcile");
  assert.equal(activityRefreshes, 1, "one saved-activity refresh hands off any retained readback receipt");
  capturedButton.props.onClick();
  assert.equal(calls.filter(({ path }) => path === readinessPath).length, 3,
    "a captured pre-rerender click cannot reuse consent after the read");
  assert.deepEqual(calls.filter(({ path }) => path === reconcilePath), [
    { path: reconcilePath, method: "POST", body: { confirm: true } },
  ]);
  assert.equal(calls.some(({ path }) => /\/create|\/dispatch|\/send|\/payment/.test(path)), false);
});

test("mounted delayed reconciliation cannot revive an A scope after operation, availability, or payload A to B to A", async (t) => {
  const changedScopes = [
    { name: "operation", changed: { ...operation, operation_id: `op_${"b".repeat(32)}` }, available: true },
    { name: "account availability", changed: operation, available: false },
    { name: "payload", changed: { ...operation, payload_sha256: "2".repeat(64) }, available: true },
  ];
  for (const scope of changedScopes) {
    await t.test(scope.name, async () => {
      const reconcilePath = `/api/v1/execution/operations/${operation.operation_id}/reconcile`;
      const calls = [];
      let releaseRead;
      let activityRefreshes = 0;
      const fetcher = (route, init = {}) => {
        const path = String(route);
        calls.push({ path, method: init.method });
        if (path === "/api/v1/execution/receipts/verify") return Promise.resolve(jsonResponse(receiptHistory()));
        if (path === `/api/v1/execution/operations/${operation.operation_id}/approval-readiness`) {
          return Promise.resolve(jsonResponse(accountReadiness()));
        }
        if (path === "/api/v1/execution/paypal/sandbox-account-identity") {
          return Promise.resolve(jsonResponse(linkedAccount()));
        }
        if (path === reconcilePath) {
          return new Promise((resolve) => { releaseRead = () => resolve(jsonResponse(reconciliation())); });
        }
        throw new Error(`unexpected synthetic route ${path}`);
      };
      const props = { operation, available: true, fetcher,
        onReconciled: () => { activityRefreshes += 1; } };
      const panel = makeInteractivePanel(props);
      let shown = await panel.settle();
      const consent = findElement(shown.element, (node) => node.type === "input" && node.props.type === "checkbox");
      assert.equal(consent.props.disabled, false);
      consent.props.onChange({ target: { checked: true } });
      shown = panel.render();
      const reconcile = findElement(shown.element, (node) => node.type === "button" &&
        node.props.children === "Reconcile this exact draft");
      reconcile.props.onClick();
      for (let tick = 0; tick < 12 && !releaseRead; tick += 1) await new Promise((done) => setImmediate(done));
      assert.equal(typeof releaseRead, "function", "the read-only result is delayed after exact preflights");
      panel.update({ ...props, operation: scope.changed, available: scope.available });
      panel.render();
      panel.update(props);
      panel.render();
      releaseRead();
      for (let tick = 0; tick < 8; tick += 1) await new Promise((done) => setImmediate(done));
      shown = panel.render();
      assert.doesNotMatch(shown.html, /<strong>VERIFIED<\/strong>|open saved result and receipt review/,
        "a response from the prior A epoch cannot be revealed after returning to A");
      const freshConsent = findElement(shown.element, (node) => node.type === "input" && node.props.type === "checkbox");
      const freshAction = findElement(shown.element, (node) => node.type === "button" &&
        node.props.children === "Reconcile this exact draft");
      assert.equal(freshConsent.props.checked, false, "returning to A requires a fresh exact consent");
      assert.equal(freshAction.props.disabled, true, "the old response cannot unlock another reconciliation");
      assert.equal(activityRefreshes, 0, "stale response cannot refresh the selected activity as current");
      assert.equal(calls.filter(({ path }) => path === reconcilePath).length, 1);
      assert.equal(calls.some(({ path }) => /\/create|\/dispatch|\/send|\/payment/.test(path)), false);
    });
  }
});

test("malformed terminal status cannot reveal a verified receipt or reuse UNKNOWN reconciliation consent", async () => {
  const reconcilePath = `/api/v1/execution/operations/${operation.operation_id}/reconcile`;
  const calls = [];
  let activityRefreshes = 0;
  const fetcher = async (route, init = {}) => {
    const path = String(route);
    calls.push({ path, method: init.method });
    if (path === "/api/v1/execution/receipts/verify") return jsonResponse(receiptHistory());
    if (path === `/api/v1/execution/operations/${operation.operation_id}/approval-readiness`) {
      return jsonResponse(accountReadiness());
    }
    if (path === "/api/v1/execution/paypal/sandbox-account-identity") return jsonResponse(linkedAccount());
    if (path === reconcilePath) return jsonResponse({ ...reconciliation(), status: ["verified"] });
    throw new Error("unexpected synthetic route");
  };
  const panel = makeInteractivePanel({ operation, available: true, fetcher,
    onReconciled: () => { activityRefreshes += 1; } });
  let shown = await panel.settle();
  const consent = findElement(shown.element, (node) => node.type === "input" && node.props.type === "checkbox");
  assert.equal(consent.props.disabled, false);
  consent.props.onChange({ target: { checked: true } });
  shown = panel.render();
  const action = findElement(shown.element, (node) => node.type === "button" &&
    node.props.children === "Reconcile this exact draft");
  action.props.onClick();
  shown = await panel.settle();
  assert.match(shown.html, /does not match this exact read-only reconciliation/);
  assert.match(shown.html, /UNKNOWN/);
  assert.doesNotMatch(shown.html, /<strong>VERIFIED<\/strong>|open saved result and receipt review/);
  assert.equal(activityRefreshes, 1, "saved activity is reread after an uncertain local response");
  assert.equal(calls.filter(({ path }) => path === reconcilePath).length, 1);
  action.props.onClick();
  assert.equal(calls.filter(({ path }) => path === reconcilePath).length, 1,
    "a malformed terminal result cannot replay the consumed reconciliation consent");
  assert.equal(calls.some(({ path }) => /\/create|\/dispatch|\/send|\/payment/.test(path)), false);
});
