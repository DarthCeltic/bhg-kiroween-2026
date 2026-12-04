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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalRefundReadPanel.tsx");
});

after(async () => { await vite?.close(); });

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function mountedPanel() {
  const slots = [];
  let cursor = 0;
  return {
    render() {
      cursor = 0;
      const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
      const prior = internals.H;
      internals.H = {
        useState(initial) {
          const index = cursor++;
          if (!slots[index]) slots[index] = { value: typeof initial === "function" ? initial() : initial };
          return [slots[index].value, (next) => {
            slots[index].value = typeof next === "function" ? next(slots[index].value) : next;
          }];
        },
        useRef(initial) {
          const index = cursor++;
          if (!slots[index]) slots[index] = { value: { current: initial } };
          return slots[index].value;
        },
      };
      let element;
      try { element = panelModule.default(); }
      finally { internals.H = prior; }
      return { element, html: renderToStaticMarkup(element) };
    },
  };
}

function findElements(node, predicate, found = []) {
  if (Array.isArray(node)) node.forEach((child) => findElements(child, predicate, found));
  else if (React.isValidElement(node)) {
    if (predicate(node)) found.push(node);
    findElements(node.props.children, predicate, found);
  }
  return found;
}

async function settle() {
  for (let tick = 0; tick < 5; tick += 1) await new Promise((done) => setImmediate(done));
}

function refundResponse() {
  return {
    synthetic_only: true,
    permission: {
      operation: "paypal.payments.refunds.show.read",
      provider_operation: "GET /v2/payments/refunds/{refund_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/payments/refund",
      scope_description: "Permission to initiate a refund on a capture transaction",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    refund: {
      refund_id: "SYNTHETIC-REFUND-001",
      status: "COMPLETED",
      amount: { currency_code: "USD", value: "12.50" },
      gross_amount: { currency_code: "USD", value: "12.50" },
      paypal_fee: { currency_code: "USD", value: "0.48" },
      net_amount: { currency_code: "USD", value: "12.02" },
      total_refunded_amount: { currency_code: "USD", value: "12.50" },
      create_time: "2026-11-03T14:00:00Z",
      update_time: "2026-11-03T14:01:00Z",
    },
    receipt: {
      receipt_id: `prr_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T15:00:00Z",
      operation: "paypal.payments.refunds.show.read",
      provider_operation: "GET /v2/payments/refunds/{refund_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/payments/refund",
      query_sha256: "467a048ad882ee3c55ae5b058cfebc5aef4129ddceb7e989dfa7f7dc91f9e4c4",
      result_sha256: "c".repeat(64),
      maximum_results: 1,
      provider_attempts: 1,
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

test("panel discloses synthetic-only read, refund-capable scope, and unqualified permission", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic rehearsal only/);
  assert.match(html, /does not read credentials, contact PayPal, store merchant refund data, or change provider state/);
  assert.match(html, /paypal\.payments\.refunds\.show\.read/);
  assert.match(html, /GET \/v2\/payments\/refunds\/\{refund_id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/payments\/refund/);
  assert.match(html, /Permission to initiate a refund on a capture transaction/);
  assert.match(html, /broader than a read-only permission/);
  assert.match(html, /does not create or issue a refund/);
  assert.match(html, /merchant permission remains unqualified/);
  assert.match(html, /Only the fixed synthetic refund ID is accepted/);
  assert.match(html, /I confirm this synthetic-only read-only refund review/);
});

test("summary displays refund amount/status while omitting free text and related identifiers", () => {
  const fixture = refundResponse();
  Object.assign(fixture.refund, {
    note: "synthetic private refund reason", invoice_id: "SYNTHETIC-INVOICE-002",
    custom_id: "SYNTHETIC-CUSTOM-REFUND-002", capture_id: "SYNTHETIC-CAPTURE-001",
    payee_email: "merchant@example.test", links: [{ href: "https://example.test/paypal/refunds/one", rel: "self" }],
  });
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalRefundSummary, { result: fixture }));
  assert.match(html, /COMPLETED/);
  assert.match(html, /USD 12\.50/);
  assert.match(html, /USD 0\.48/);
  assert.match(html, /USD 12\.02/);
  assert.match(html, /Total refunded amount/);
  assert.match(html, /Redacted local read receipt/);
  assert.match(html, /Provider writes attempted/);
  assert.match(html, /not an approval or reconciliation decision/);
  assert.doesNotMatch(html, /synthetic private refund reason|SYNTHETIC-INVOICE|SYNTHETIC-CUSTOM-REFUND|SYNTHETIC-CAPTURE|merchant@example\.test|example\.test|invoice_id|custom_id|capture_id|href=/);
});

test("request posts only fixed synthetic ID and explicit read confirmation", async () => {
  const calls = [];
  const expected = refundResponse();
  const result = await panelModule.requestSyntheticPayPalRefundShow({
    refundID: "SYNTHETIC-REFUND-001",
    confirmReadOnlyShow: true,
  }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/payments/refunds/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    refund_id: "SYNTHETIC-REFUND-001",
    confirm_read_only_show: true,
  });
});

test("missing consent, arbitrary IDs, API refusal, and unsafe provider-write receipt fail closed", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(refundResponse()); };
  await assert.rejects(
    panelModule.requestSyntheticPayPalRefundShow({ refundID: "SYNTHETIC-REFUND-001", confirmReadOnlyShow: false }, { fetcher }),
    /Confirm this synthetic-only/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalRefundShow({ refundID: "REAL-REFUND-001", confirmReadOnlyShow: true }, { fetcher }),
    /Only the fixed synthetic refund/,
  );
  assert.equal(calls, 0);

  await assert.rejects(
    panelModule.requestSyntheticPayPalRefundShow({ refundID: "SYNTHETIC-REFUND-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409),
    }),
    /UNKNOWN/,
  );
  const unsafe = refundResponse();
  unsafe.receipt.provider_writes_attempted = true;
  await assert.rejects(
    panelModule.requestSyntheticPayPalRefundShow({ refundID: "SYNTHETIC-REFUND-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse(unsafe),
    }),
    /UNKNOWN/,
  );
});

test("expanded or mismatched refund replies and owner denials stay redacted UNKNOWN", async () => {
  const input = { refundID: "SYNTHETIC-REFUND-001", confirmReadOnlyShow: true };
  const privateText = "SYNTHETIC PRIVATE REFUND DETAIL";
  const base = refundResponse();
  const invalid = [
    { ...base, refund: { ...base.refund, note: privateText } },
    { ...base, refund: { ...base.refund, status: privateText } },
    { ...base, refund: { ...base.refund, refund_id: "SYNTHETIC-REFUND-002" } },
    { ...base, refund: { ...base.refund, amount: { ...base.refund.amount, value: privateText } } },
    { ...base, refund: { ...base.refund, amount: null } },
    { ...base, refund: { ...base.refund, amount: { ...base.refund.amount, currency_code: "EUR" } } },
    { ...base, permission: { ...base.permission, scope_description: privateText } },
    { ...base, receipt: { ...base.receipt, query_sha256: "b".repeat(64) } },
    { ...base, receipt: { ...base.receipt, receipt_id: "prr_000000000000000000000000" } },
    { ...base, receipt: { ...base.receipt, provider_link: privateText } },
    { ...base, receipt: { ...base.receipt, provider_writes_attempted: true } },
  ];
  for (const candidate of invalid) {
    await assert.rejects(panelModule.requestSyntheticPayPalRefundShow(input, {
      fetcher: async () => jsonResponse(candidate),
    }), /UNKNOWN/);
  }
  for (const fetcher of [
    async () => jsonResponse({ error: privateText }, 409),
    async () => { throw new Error(privateText); },
    async () => new Response("not-json"),
  ]) {
    let failure;
    try { await panelModule.requestSyntheticPayPalRefundShow(input, { fetcher }); }
    catch (cause) { failure = cause; }
    assert.ok(failure instanceof Error);
    assert.match(failure.message, /UNKNOWN/);
    assert.doesNotMatch(failure.message, /SYNTHETIC PRIVATE REFUND DETAIL/);
  }
});

test("mounted refund read consumes consent and recovers UNKNOWN only after fresh consent", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  let rejectLostRead;
  globalThis.fetch = (path, init) => {
    calls.push({ path: String(path), method: init.method, credentials: init.credentials,
      body: JSON.parse(init.body) });
    if (calls.length === 1) return new Promise((_, reject) => { rejectLostRead = reject; });
    return Promise.resolve(jsonResponse(refundResponse()));
  };
  try {
    const panel = mountedPanel();
    let shown = panel.render();
    let consent = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    consent.props.onChange({ target: { checked: true } });
    shown = panel.render();
    const action = findElements(shown.element, (node) => node.type === "form")[0];
    action.props.onSubmit({ preventDefault() {} });
    action.props.onSubmit({ preventDefault() {} });
    assert.equal(calls.length, 1, "double submit before rerender sends one local read");
    rejectLostRead(new Error("SYNTHETIC PRIVATE REFUND DETAIL"));
    await settle();
    shown = panel.render();
    assert.match(shown.html, /UNKNOWN/);
    assert.doesNotMatch(shown.html, /SYNTHETIC PRIVATE REFUND DETAIL|Redacted local read receipt/);
    action.props.onSubmit({ preventDefault() {} });
    assert.equal(calls.length, 1, "stale form handler cannot replay an uncertain read");
    consent = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    assert.equal(consent.props.checked, false);
    consent.props.onChange({ target: { checked: true } });
    shown = panel.render();
    findElements(shown.element, (node) => node.type === "form")[0].props.onSubmit({ preventDefault() {} });
    await settle();
    shown = panel.render();
    assert.match(shown.html, /COMPLETED|Redacted local read receipt/);
    assert.match(shown.html, /prr_[a]{24}/);
    assert.equal(calls.length, 2);
    action.props.onSubmit({ preventDefault() {} });
    assert.equal(calls.length, 2, "a stale form cannot replay a completed read");
    assert.deepEqual(calls, [1, 2].map(() => ({
      path: "/api/v1/execution/paypal/payments/refunds/show", method: "POST", credentials: "same-origin",
      body: { refund_id: "SYNTHETIC-REFUND-001", confirm_read_only_show: true },
    })));
    assert.equal(calls.some(({ path }) => /\/create|\/dispatch|\/send|\/payment\/record|\/refund\/issue/.test(path)), false);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
