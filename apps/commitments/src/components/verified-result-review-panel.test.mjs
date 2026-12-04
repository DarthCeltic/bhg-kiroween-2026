import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let reviewModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  reviewModule = await vite.ssrLoadModule("/src/components/VerifiedResultReviewPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const operationID = `op_${"a".repeat(32)}`;
const accountReference = "acct-0123456789abcdef";
const sourceQuote = "USD 50.00 per hour";
const expectedDurableIdentity = {
  expectedPayloadSHA256: "a".repeat(64),
  expectedReceiptID: "rcp_synthetic_1",
  expectedReceiptSHA256: "d".repeat(64),
};

function result(overrides = {}) {
  return {
    operation_id: operationID,
    operation_type: "invoice.draft.create",
    environment: "sandbox",
    account_reference: accountReference,
    payload_sha256: "a".repeat(64),
    payload: {
      detail: {
        invoice_number: "INV-SYNTHETIC-0001",
        invoice_date: "2026-11-05",
        currency_code: "USD",
        memo: "Synthetic rehearsal",
        payment_term: { term_type: "DUE_ON_RECEIPT" },
      },
      invoicer: {
        name: { given_name: "Synthetic", surname: "Sender" },
        email_address: "sender@example.test",
        business_name: "Synthetic Services",
      },
      primary_recipients: [{ billing_info: {
        name: { given_name: "Synthetic", surname: "Recipient" },
        email_address: "recipient@example.test",
      } }],
      items: [{
        name: "Consulting",
        description: "Synthetic service",
        quantity: "1",
        unit_amount: { currency_code: "USD", value: "50.00" },
        unit_of_measure: "HOUR",
      }],
    },
    evidence_sha256: "b".repeat(64),
    evidence: [{
      assertion_id: "ast_synthetic_1",
      version: 2,
      project_id: "project-synthetic",
      agreement_id: "agreement-synthetic",
      predicate: "Hourly rate",
      value: "USD 50.00 per hour",
      valid_from: "2026-01-01",
      source_id: "src_synthetic_1",
      source_sha256: "c".repeat(64),
      span_start_byte: 10,
      span_end_byte: 10 + new TextEncoder().encode(sourceQuote).length,
      quote: sourceQuote,
    }],
    authorization_status: "consumed",
    execution_status: "verified",
    synthetic_only_confirmed: true,
    receipt_id: "rcp_synthetic_1",
    receipt_sha256: "d".repeat(64),
    receipt_created_at: "2026-11-05T17:00:00Z",
    receipt_chain_verified: true,
    provider_writes_enabled: false,
    historical_snapshot: true,
    read_only: true,
    ...overrides,
  };
}

function jsonResponse(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

function deferred() {
  let resolve;
  const promise = new Promise((res) => { resolve = res; });
  return { promise, resolve };
}

function findElement(node, matches) {
  if (Array.isArray(node)) return node.map((child) => findElement(child, matches)).find(Boolean);
  if (!React.isValidElement(node)) return undefined;
  if (matches(node)) return node;
  return findElement(node.props.children, matches);
}

function interactivePanel(component, props) {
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
    useReducer(reducer, initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: initial };
      return [slots[index].value, (action) => { slots[index].value = reducer(slots[index].value, action); }];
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
  };
  function render() {
    cursor = 0;
    const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
    const prior = internals.H;
    let element;
    try { internals.H = hooks; element = component(props); }
    finally { internals.H = prior; }
    return { element, html: renderToStaticMarkup(element) };
  }
  async function settle() {
    for (let turn = 0; turn < 4; turn += 1) {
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

test("result response accepts only the exact read-only synthetic receipt contract", () => {
  const checked = reviewModule.validateVerifiedResultReview(operationID, result(), accountReference, expectedDurableIdentity);
  assert.equal(checked.operation_id, operationID);
  assert.equal(checked.account_reference, accountReference);
  assert.equal(checked.receipt_chain_verified, true);
  assert.equal(checked.provider_writes_enabled, false);
  assert.equal(checked.evidence[0].quote, sourceQuote);

  const optionalDescription = result();
  delete optionalDescription.payload.items[0].description;
  assert.equal(reviewModule.validateVerifiedResultReview(operationID, optionalDescription).payload.items[0].description, undefined);
  assert.equal(reviewModule.validateVerifiedResultReview(operationID, result(), undefined, {}).receipt_id, expectedDurableIdentity.expectedReceiptID,
    "omitted durable expectations preserve the existing read-only review contract");

  for (const changed of [
    { expectedPayloadSHA256: "e".repeat(64) },
    { expectedReceiptID: "rcp_another_synthetic_receipt" },
    { expectedReceiptSHA256: "f".repeat(64) },
  ]) {
    assert.throws(() => reviewModule.validateVerifiedResultReview(operationID, result(), accountReference,
      { ...expectedDurableIdentity, ...changed }), /complete, read-only synthetic result/);
  }

  assert.throws(() => reviewModule.validateVerifiedResultReview(`op_${"b".repeat(32)}`, result()), /complete, read-only synthetic result/);
  assert.throws(() => reviewModule.validateVerifiedResultReview(operationID, result({ provider_writes_enabled: true })), /complete, read-only synthetic result/);
  assert.throws(() => reviewModule.validateVerifiedResultReview(operationID, result({ receipt_chain_verified: false })), /complete, read-only synthetic result/);
  assert.throws(() => reviewModule.validateVerifiedResultReview(operationID, result({ execution_status: "unknown" })), /complete, read-only synthetic result/);
  assert.throws(() => reviewModule.validateVerifiedResultReview(operationID, result({ account_reference: "acct-ffffffffffffffff" }), accountReference), /complete, read-only synthetic result/);
  assert.throws(() => reviewModule.validateVerifiedResultReview(operationID, result({ account_reference: "acct_0123456789abcdef" })), /complete, read-only synthetic result/);
  assert.throws(() => reviewModule.validateVerifiedResultReview(operationID, result({ account_reference: undefined })), /complete, read-only synthetic result/);
  assert.throws(() => reviewModule.validateVerifiedResultReview(operationID, { ...result(), raw_provider_response: { id: "leak" } }), /complete, read-only synthetic result/);
  assert.throws(() => reviewModule.validateVerifiedResultReview(operationID,
    { ...result(), raw_provider_response: { id: "leak" } }, accountReference, expectedDurableIdentity),
  /complete, read-only synthetic result/, "expected identity must not weaken exact-key response validation");
  assert.throws(() => reviewModule.validateVerifiedResultReview(operationID, result({ evidence: [{ ...result().evidence[0], span_end_byte: 100 }] })), /malformed or incomplete source evidence/);
});

test("result review request is a same-origin exact-operation POST after explicit UI confirmation", async () => {
  let received;
  const checked = await reviewModule.requestVerifiedResultReview(operationID, async (url, init) => {
    received = { url, init };
    return jsonResponse(result());
  }, undefined, accountReference, expectedDurableIdentity);
  assert.equal(checked.operation_id, operationID);
  assert.equal(received.url, `/api/v1/execution/operations/${operationID}/result-review`);
  assert.equal(received.init.method, "POST");
  assert.equal(received.init.credentials, "same-origin");
  assert.equal(received.init.cache, "no-store");
  assert.equal(received.init.headers["Content-Type"], "application/json");
  assert.deepEqual(JSON.parse(received.init.body), { confirm_sensitive_review: true });
  assert.equal(received.init.signal, undefined);

  let called = false;
  await assert.rejects(reviewModule.requestVerifiedResultReview("operation supplied by untrusted text", async () => {
    called = true;
    return jsonResponse(result());
  }), /exact operation ID is invalid/);
  assert.equal(called, false);
});

test("durable activity mismatch hides the retained result and receipt after response readback", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(result()); };
  for (const changed of [
    { expectedPayloadSHA256: "e".repeat(64) },
    { expectedReceiptID: "rcp_another_synthetic_receipt" },
    { expectedReceiptSHA256: "f".repeat(64) },
  ]) {
    await assert.rejects(reviewModule.requestVerifiedResultReview(operationID, fetcher, undefined,
      accountReference, { ...expectedDurableIdentity, ...changed }),
    /complete, read-only synthetic result/);
  }
  assert.equal(calls, 3);
  assert.equal(reviewModule.matchesVerifiedResultExpectedIdentity(result(), accountReference, expectedDurableIdentity), true);
  assert.equal(reviewModule.matchesVerifiedResultExpectedIdentity(result(), undefined, {}), true);
  assert.equal(reviewModule.matchesVerifiedResultExpectedIdentity(result(), accountReference,
    { ...expectedDurableIdentity, expectedReceiptSHA256: "f".repeat(64) }), false,
  "a changed activity receipt must hide a previously ready result before any effect runs");
});

test("failed, malformed, and unavailable reads return no result data", async () => {
  await assert.rejects(reviewModule.requestVerifiedResultReview(operationID, async () => jsonResponse({ error: "private details" }, 409)), /receipt chain.*hidden/);
  await assert.rejects(reviewModule.requestVerifiedResultReview(operationID, async () => new Response("not json", { status: 200 })), /malformed result data/);
  await assert.rejects(reviewModule.requestVerifiedResultReview(operationID, async () => { throw new Error("network details"); }), /No stored result details are shown/);
});

test("refresh clears prior detail immediately and stale operation results cannot reappear", () => {
  const initial = { operationID, generation: 0, status: "idle", review: null, error: "" };
  const oldReview = reviewModule.validateVerifiedResultReview(operationID, result());
  const ready = reviewModule.reduceVerifiedResultReview(initial, { type: "success", operationID, generation: 0, review: oldReview });
  assert.equal(ready.status, "ready");
  assert.ok(ready.review);

  const refreshing = reviewModule.reduceVerifiedResultReview(ready, { type: "begin", operationID, generation: 1 });
  assert.equal(refreshing.status, "loading");
  assert.equal(refreshing.review, null);
  const failed = reviewModule.reduceVerifiedResultReview(refreshing, { type: "failure", operationID, generation: 1, error: "receipt integrity failed" });
  assert.equal(failed.status, "error");
  assert.equal(failed.review, null);

  const retrying = reviewModule.reduceVerifiedResultReview(failed, { type: "begin", operationID, generation: 2 });
  const recovered = reviewModule.reduceVerifiedResultReview(retrying, { type: "success", operationID, generation: 2, review: oldReview });
  assert.equal(recovered.status, "ready");
  assert.equal(recovered.review, oldReview);
  assert.equal(reviewModule.currentVerifiedResultReview(recovered, operationID, true), oldReview);
  assert.equal(reviewModule.currentVerifiedResultReview(recovered, operationID, false), null);
  assert.equal(reviewModule.currentVerifiedResultReview(recovered, `op_${"b".repeat(32)}`, true), null);
  assert.equal(reviewModule.reduceVerifiedResultReview(recovered, { type: "failure", operationID, generation: 1, error: "late old failure" }), recovered);

  const nextOperation = `op_${"b".repeat(32)}`;
  const selected = reviewModule.reduceVerifiedResultReview(recovered, { type: "select", operationID: nextOperation, generation: 3 });
  assert.equal(selected.review, null);
  assert.equal(reviewModule.reduceVerifiedResultReview(selected, { type: "success", operationID, generation: 2, review: oldReview }), selected);
  assert.equal(reviewModule.canApplyVerifiedResultReviewResponse(operationID, nextOperation, 2, 3), false);
});

test("panel requires owner availability and deliberate confirmation before showing any saved details", () => {
  const locked = renderToStaticMarkup(React.createElement(reviewModule.default, {
    operationID,
    sensitiveAuthorizationAvailable: false,
  }));
  assert.match(locked, /protected owner-review boundary is unavailable/);
  assert.match(locked, /disabled=""/);
  assert.doesNotMatch(locked, /INV-SYNTHETIC|recipient@example\.test|USD 50\.00 per hour/);

  const ready = reviewModule.validateVerifiedResultReview(operationID, result());
  const receipt = renderToStaticMarkup(React.createElement(reviewModule.VerifiedResultReviewReceipt, { review: ready }));
  assert.match(receipt, /Sandbox account<\/dt><dd>acct-0123456789abcdef/);
  assert.match(receipt, /historical, read-only synthetic snapshot/i);
  assert.match(receipt, /not independent proof of a live PayPal result/);
  assert.match(receipt, /<details>/);
  assert.doesNotMatch(receipt, /<button[^>]*>[^<]*(?:Approve|Send|Dispatch)/i);
});

test("mounted exact receipt review permits one reveal and requires fresh consent after uncertain readback", async () => {
  const pending = deferred();
  const calls = [];
  const fetcher = async (path, init) => {
    calls.push({ path, init });
    return calls.length === 1 ? pending.promise : jsonResponse(result());
  };
  const panel = interactivePanel(reviewModule.default, {
    operationID, expectedAccountReference: accountReference,
    ...expectedDurableIdentity, sensitiveAuthorizationAvailable: true, fetcher,
  });
  let mounted = await panel.settle();
  const checkbox = findElement(mounted.element, (node) => node.type === "input" && node.props.type === "checkbox");
  assert.equal(checkbox?.props.checked, false);
  checkbox.props.onChange({ target: { checked: true } });
  mounted = panel.render();
  const reveal = findElement(mounted.element, (node) => node.type === "button");
  reveal.props.onClick();
  reveal.props.onClick();
  assert.equal(calls.length, 1, "rapid second click must not reveal the sensitive result twice");
  assert.equal(calls[0].path, `/api/v1/execution/operations/${operationID}/result-review`);
  assert.deepEqual(JSON.parse(calls[0].init.body), { confirm_sensitive_review: true });

  pending.resolve(new Response("not-json"));
  mounted = await panel.settle();
  assert.match(mounted.html, /malformed result data/);
  assert.doesNotMatch(mounted.html, /USD 50\.00 per hour|rcp_synthetic_1/);
  assert.equal(findElement(mounted.element, (node) => node.type === "input" && node.props.type === "checkbox").props.checked, false);
  assert.equal(findElement(mounted.element, (node) => node.type === "button").props.disabled, true);
  reveal.props.onClick();
  assert.equal(calls.length, 1, "stale pre-error handler cannot reuse the consumed confirmation");
  checkbox.props.onChange({ target: { checked: true } });
  mounted = panel.render();
  assert.equal(findElement(mounted.element, (node) => node.type === "input" && node.props.type === "checkbox").props.checked, false,
    "stale pre-error checkbox handler cannot restore consumed consent");

  const freshCheckbox = findElement(mounted.element, (node) => node.type === "input" && node.props.type === "checkbox");
  freshCheckbox.props.onChange({ target: { checked: true } });
  mounted = panel.render();
  findElement(mounted.element, (node) => node.type === "button").props.onClick();
  mounted = await panel.settle();
  assert.equal(calls.length, 2, "fresh consent permits one exact saved-result read");
  assert.match(mounted.html, /Verified synthetic invoice result/);
  assert.match(mounted.html, /rcp_synthetic_1/);
  assert.match(mounted.html, /USD 50\.00 per hour/);
  assert.match(mounted.html, /historical, read-only synthetic snapshot/);
  assert.ok(calls.every(({ path }) => path === `/api/v1/execution/operations/${operationID}/result-review`));
  assert.equal(calls.some(({ path }) => /\/create|\/reconcile|\/dispatch|\/send|\/payment/.test(path)), false);
});

test("mounted receipt clears immediately when its durable digest expectation disappears", async () => {
  const calls = [];
  const fetcher = async (path, init) => {
    calls.push({ path, method: init.method });
    return jsonResponse(result());
  };
  const props = {
    operationID, expectedAccountReference: accountReference,
    ...expectedDurableIdentity, sensitiveAuthorizationAvailable: true, fetcher,
  };
  const panel = interactivePanel(reviewModule.default, props);
  let mounted = await panel.settle();
  findElement(mounted.element, (node) => node.type === "input" && node.props.type === "checkbox")
    .props.onChange({ target: { checked: true } });
  mounted = panel.render();
  findElement(mounted.element, (node) => node.type === "button").props.onClick();
  mounted = await panel.settle();
  assert.match(mounted.html, /Verified synthetic invoice result/);
  assert.match(mounted.html, /rcp_synthetic_1|USD 50\.00 per hour/);
  assert.equal(calls.length, 1);

  panel.update({ ...props, expectedReceiptSHA256: undefined });
  mounted = panel.render(); // Before the reset effect runs: no old receipt may flash.
  assert.doesNotMatch(mounted.html, /Verified synthetic invoice result|rcp_synthetic_1|USD 50\.00 per hour/);
  assert.equal(findElement(mounted.element, (node) => node.type === "button").props.disabled, true);
  mounted = await panel.settle();
  assert.equal(calls.length, 1, "activity metadata loss must not silently repeat a result read");

  findElement(mounted.element, (node) => node.type === "input" && node.props.type === "checkbox")
    .props.onChange({ target: { checked: true } });
  mounted = panel.render();
  findElement(mounted.element, (node) => node.type === "button").props.onClick();
  mounted = await panel.settle();
  assert.equal(calls.length, 2, "the optional-field contract permits a new read only after fresh consent");
  assert.match(mounted.html, /Verified synthetic invoice result/);
  assert.deepEqual(calls, [1, 2].map(() => ({
    path: `/api/v1/execution/operations/${operationID}/result-review`, method: "POST",
  })));
  assert.equal(calls.some(({ path }) => /\/create|\/reconcile|\/dispatch|\/send|\/payment/.test(path)), false);
});

test("mounted operation, account, or receipt A-B-A change cannot revive a previously revealed result", async (t) => {
  for (const [name, changed] of [
    ["operation", { operationID: `op_${"b".repeat(32)}` }],
    ["account", { expectedAccountReference: "acct-fedcba9876543210" }],
    ["receipt digest", { expectedReceiptSHA256: "e".repeat(64) }],
    ["owner review boundary", { sensitiveAuthorizationAvailable: false }],
  ]) {
    await t.test(name, async () => {
      const calls = [];
      const fetcher = async (path, init) => {
        calls.push({ path, method: init.method });
        return jsonResponse(result());
      };
      const props = {
        operationID, expectedAccountReference: accountReference,
        ...expectedDurableIdentity, sensitiveAuthorizationAvailable: true, fetcher,
      };
      const panel = interactivePanel(reviewModule.default, props);
      let mounted = await panel.settle();
      findElement(mounted.element, (node) => node.type === "input" && node.props.type === "checkbox")
        .props.onChange({ target: { checked: true } });
      mounted = panel.render();
      findElement(mounted.element, (node) => node.type === "button").props.onClick();
      mounted = await panel.settle();
      assert.match(mounted.html, /Verified synthetic invoice result|rcp_synthetic_1/);
      assert.equal(calls.length, 1);
      const staleConsent = findElement(mounted.element, (node) => node.type === "input" && node.props.type === "checkbox");

      // The two renders can occur before the passive reset effect commits.
      panel.update({ ...props, ...changed });
      assert.doesNotMatch(panel.render().html, /Verified synthetic invoice result|rcp_synthetic_1/);
      panel.update(props);
      mounted = panel.render();
      assert.doesNotMatch(mounted.html, /Verified synthetic invoice result|rcp_synthetic_1/);
      staleConsent.props.onChange({ target: { checked: true } });
      mounted = panel.render();
      assert.equal(findElement(mounted.element, (node) => node.type === "input" && node.props.type === "checkbox").props.checked, false);
      assert.equal(findElement(mounted.element, (node) => node.type === "button").props.disabled, true);
      assert.equal(calls.length, 1, "scope changes cannot issue another local reveal or provider request");
      assert.ok(calls.every(({ path, method }) => path === `/api/v1/execution/operations/${operationID}/result-review` && method === "POST"));
    });
  }
});

test("mounted operation A-B-A change discards a late result and captured consent", async () => {
  const pending = deferred();
  const calls = [];
  const fetcher = async (path, init) => {
    calls.push({ path, method: init.method });
    return pending.promise;
  };
  const props = {
    operationID, expectedAccountReference: accountReference,
    ...expectedDurableIdentity, sensitiveAuthorizationAvailable: true, fetcher,
  };
  const panel = interactivePanel(reviewModule.default, props);
  let mounted = await panel.settle();
  findElement(mounted.element, (node) => node.type === "input" && node.props.type === "checkbox")
    .props.onChange({ target: { checked: true } });
  mounted = panel.render();
  findElement(mounted.element, (node) => node.type === "button").props.onClick();
  mounted = panel.render();
  const staleConsent = findElement(mounted.element, (node) => node.type === "input" && node.props.type === "checkbox");
  assert.equal(calls.length, 1);

  panel.update({ ...props, operationID: `op_${"b".repeat(32)}` });
  assert.doesNotMatch(panel.render().html, /Verified synthetic invoice result|rcp_synthetic_1/);
  panel.update(props);
  assert.doesNotMatch(panel.render().html, /Verified synthetic invoice result|rcp_synthetic_1/);
  pending.resolve(jsonResponse(result()));
  for (let tick = 0; tick < 8; tick += 1) await new Promise((done) => setImmediate(done));
  mounted = panel.render(); // The passive reset effects have not run yet.
  assert.doesNotMatch(mounted.html, /Verified synthetic invoice result|rcp_synthetic_1|USD 50\.00 per hour/);
  staleConsent.props.onChange({ target: { checked: true } });
  mounted = await panel.settle();
  assert.doesNotMatch(mounted.html, /Verified synthetic invoice result|rcp_synthetic_1|USD 50\.00 per hour/);
  assert.equal(findElement(mounted.element, (node) => node.type === "input" && node.props.type === "checkbox").props.checked, false);
  assert.equal(findElement(mounted.element, (node) => node.type === "button").props.disabled, true);
  assert.deepEqual(calls, [{ path: `/api/v1/execution/operations/${operationID}/result-review`, method: "POST" }]);
});

test("mounted result hides duplicate assertion evidence until a fresh exact receipt read", async () => {
  const duplicate = result();
  duplicate.evidence.push({ ...duplicate.evidence[0] });
  const calls = [];
  const fetcher = async (path, init) => {
    calls.push({ path, init });
    return jsonResponse(calls.length === 1 ? duplicate : result());
  };
  const panel = interactivePanel(reviewModule.default, {
    operationID, expectedAccountReference: accountReference,
    ...expectedDurableIdentity, sensitiveAuthorizationAvailable: true, fetcher,
  });
  let mounted = await panel.settle();
  findElement(mounted.element, (node) => node.type === "input" && node.props.type === "checkbox")
    .props.onChange({ target: { checked: true } });
  mounted = panel.render();
  findElement(mounted.element, (node) => node.type === "button").props.onClick();
  mounted = await panel.settle();
  assert.match(mounted.html, /malformed or incomplete source evidence/);
  assert.doesNotMatch(mounted.html, /Verified synthetic invoice result|rcp_synthetic_1|USD 50\.00 per hour/);
  assert.equal(findElement(mounted.element, (node) => node.type === "button").props.disabled, true);

  findElement(mounted.element, (node) => node.type === "input" && node.props.type === "checkbox")
    .props.onChange({ target: { checked: true } });
  mounted = panel.render();
  findElement(mounted.element, (node) => node.type === "button").props.onClick();
  mounted = await panel.settle();
  assert.equal(calls.length, 2);
  assert.match(mounted.html, /Verified synthetic invoice result/);
  assert.match(mounted.html, /rcp_synthetic_1/);
  assert.match(mounted.html, /USD 50\.00 per hour/);
  assert.ok(calls.every(({ path, init }) => path === `/api/v1/execution/operations/${operationID}/result-review` &&
    init.method === "POST" && JSON.parse(init.body).confirm_sensitive_review === true));
  assert.equal(calls.some(({ path }) => /\/create|\/reconcile|\/dispatch|\/send|\/payment/.test(path)), false);
});
