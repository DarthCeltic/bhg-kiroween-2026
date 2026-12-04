import assert from "node:assert/strict";
import { createHash } from "node:crypto";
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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalDisputesReadPanel.tsx");
});

after(async () => { await vite?.close(); });

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function digest(text) { return createHash("sha256").update(text).digest("hex"); }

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
  for (let tick = 0; tick < 15; tick += 1) await new Promise((done) => setImmediate(done));
}

async function settleUntil(panel, pattern) {
  let shown = panel.render();
  for (let attempt = 0; attempt < 50 && !pattern.test(shown.html); attempt += 1) {
    await new Promise((done) => setTimeout(done, 10));
    await settle();
    shown = panel.render();
  }
  return shown;
}

function findShowAction(element) {
  const summary = findElements(element, (node) => node.type === panelModule.PayPalDisputesListSummary)[0];
  return findElements(panelModule.PayPalDisputesListSummary(summary.props), (node) => node.type === "button" &&
    node.props.children === "Review Dispute 01")[0];
}

function permission(operation, providerOperation) {
  return {
    operation,
    provider_operation: providerOperation,
    exact_oauth_scope: "https://uri.paypal.com/services/disputes/read-seller",
    scope_description: "Seller-side dispute read scope shared by list and detail",
    access: "read_only",
    owner_confirmed: true,
    local_execution: "deterministic_synthetic_fake",
    provider_permission_state: "not_qualified",
  };
}

function receipt(operation, providerOperation, resultCount = 1, page = 1) {
  const base = {
    receipt_id: `pdr_${"a".repeat(24)}`,
    receipt_sha256: "a".repeat(64),
    created_at: "2026-11-04T15:00:00Z",
    operation,
    provider_operation: providerOperation,
    exact_oauth_scope: "https://uri.paypal.com/services/disputes/read-seller",
    query_sha256: "b".repeat(64),
    result_sha256: "c".repeat(64),
    result_count: resultCount,
    maximum_results: page === 0 ? 1 : 10,
    provider_attempts: 1,
    provider: "deterministic_synthetic_fake",
    synthetic_only: true,
    read_only: true,
    external_provider_contacted: false,
    provider_writes_attempted: false,
    has_more: page === 1,
  };
  if (page !== 0) base.page = page;
  return base;
}

function dispute(id = "SYNTHETIC-DISPUTE-001") {
  return {
    dispute_id: id,
    label: "Dispute 01",
    reason: "MERCHANDISE_OR_SERVICE_NOT_RECEIVED",
    status: "WAITING_FOR_SELLER_RESPONSE",
    dispute_state: "REQUIRED_ACTION",
    dispute_life_cycle_stage: "INQUIRY",
    dispute_channel: "INTERNAL",
    dispute_amount: { currency_code: "USD", value: "21.07" },
    create_time: "2026-10-30T09:00:00Z",
    update_time: "2026-10-30T09:30:00Z",
    seller_response_due_date: "2026-11-07T09:00:00Z",
  };
}

function listResponse(page = 1) {
  const items = [dispute(page === 1 ? "SYNTHETIC-DISPUTE-001" : "SYNTHETIC-DISPUTE-011")];
  const response = {
    synthetic_only: true,
    page,
    page_size: 10,
    has_more: page === 1,
    permission: permission("paypal.disputes.list.read", "GET /v1/customer/disputes"),
    items,
    receipt: receipt("paypal.disputes.list.read", "GET /v1/customer/disputes", items.length, page),
  };
  response.receipt.query_sha256 = digest(`bhg/paypal-disputes-list-query/v1\nGET /v1/customer/disputes\n${page}\n10`);
  response.receipt.result_sha256 = digest(JSON.stringify({ page, items, has_more: response.has_more }));
  return response;
}

function showResponse() {
  const { label: _label, ...summary } = dispute();
  const response = {
    synthetic_only: true,
    permission: permission("paypal.disputes.show.read", "GET /v1/customer/disputes/{id}"),
    dispute: summary,
    receipt: receipt("paypal.disputes.show.read", "GET /v1/customer/disputes/{id}", 1, 0),
  };
  const idDigest = digest(`bhg/paypal-dispute-query-id/v1\n${summary.dispute_id}`);
  response.receipt.query_sha256 = digest(`bhg/paypal-dispute-show-query/v1\nGET /v1/customer/disputes/{id}\n${idDigest}`);
  response.receipt.result_sha256 = digest(JSON.stringify(summary));
  return response;
}

test("panel discloses synthetic-only scope, exact endpoints, broad data access, and bounded reads", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic rehearsal only/);
  assert.match(html, /does not read credentials, contact PayPal, or change provider state/);
  assert.match(html, /paypal\.disputes\.list\.read/);
  assert.match(html, /paypal\.disputes\.show\.read/);
  assert.match(html, /GET \/v1\/customer\/disputes/);
  assert.match(html, /GET \/v1\/customer\/disputes\/\{id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/disputes\/read-seller/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/disputes\/update-seller/);
  assert.match(html, /shared by list and detail/);
  assert.match(html, /broader dispute case data/);
  assert.match(html, /Seller updates use a separate scope and are unavailable here/);
  assert.match(html, /At most 10 rows per page, page cap 5/);
  assert.match(html, /I confirm this synthetic-only read-only dispute list/);
  assert.match(html, /unqualified/);
  assert.match(html, /cannot submit evidence, message a buyer, respond to a claim, or modify dispute state/);
});

test("list and detail summaries show case metadata while omitting private case content", () => {
  const listFixture = listResponse();
  Object.assign(listFixture.items[0], {
    buyer_name: "Private Name", buyer_email: "buyer@example.test",
    transaction_ids: ["SYNTHETIC-TRANSACTION-001"], messages: ["private message"],
    evidence_notes: ["private evidence"], document_urls: ["https://example.test/private"],
    action_links: ["https://example.test/paypal/provide-evidence"],
  });
  const listHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDisputesListSummary, {
    result: listFixture, onShow: () => {}, showConfirmed: true, showBusy: false,
  }));
  assert.match(listHTML, /Dispute 01/);
  assert.match(listHTML, /WAITING_FOR_SELLER_RESPONSE/);
  assert.match(listHTML, /SYNTHETIC-DISPUTE-001/);
  assert.match(listHTML, /Seller response due/);
  assert.match(listHTML, /Redacted read receipt/);
  assert.match(listHTML, /External provider contacted/);
  assert.match(listHTML, /Provider writes attempted/);
  assert.doesNotMatch(listHTML, /Private Name|buyer@example\.test|private message|private evidence|SYNTHETIC-TRANSACTION|example\.test|action_links/);

  const showFixture = showResponse();
  Object.assign(showFixture.dispute, {
    buyer_name: "Private Name", buyer_email: "buyer@example.test", messages: ["private message"],
    evidence_notes: ["private evidence"], action_links: ["https://example.test/paypal/provide-evidence"],
  });
  const showHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDisputeShowSummary, { result: showFixture }));
  assert.match(showHTML, /Redacted dispute detail/);
  assert.match(showHTML, /SYNTHETIC-DISPUTE-001/);
  assert.match(showHTML, /WAITING_FOR_SELLER_RESPONSE/);
  assert.match(showHTML, /Party and transaction data, messages, evidence, documents, and action links are omitted/);
  assert.doesNotMatch(showHTML, /Private Name|buyer@example\.test|private message|private evidence|example\.test|action_links/);
});

test("list request sends only a bounded page and explicit consent to the same-origin sub-handler", async () => {
  const calls = [];
  const expected = listResponse(2);
  const result = await panelModule.requestSyntheticPayPalDisputesList({ page: 2, confirmReadOnlyList: true }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/disputes/list");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { page: 2, confirm_read_only_list: true });
});

test("detail request accepts only fixed synthetic fixture IDs and explicit consent", async () => {
  const calls = [];
  const expected = showResponse();
  const result = await panelModule.requestSyntheticPayPalDisputeShow({ disputeID: "SYNTHETIC-DISPUTE-001", confirmReadOnlyShow: true }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/disputes/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { dispute_id: "SYNTHETIC-DISPUTE-001", confirm_read_only_show: true });
});

test("missing consent, page overflow, and arbitrary dispute IDs fail before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(listResponse()); };
  await assert.rejects(panelModule.requestSyntheticPayPalDisputesList({ page: 1, confirmReadOnlyList: false }, { fetcher }), /Confirm this synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalDisputesList({ page: 6, confirmReadOnlyList: true }, { fetcher }), /page from 1 through 5/);
  await assert.rejects(panelModule.requestSyntheticPayPalDisputesList({ page: 1.5, confirmReadOnlyList: true }, { fetcher }), /page from 1 through 5/);
  await assert.rejects(panelModule.requestSyntheticPayPalDisputeShow({ disputeID: "SYNTHETIC-DISPUTE-013", confirmReadOnlyShow: true }, { fetcher }), /Select a dispute ID returned/);
  await assert.rejects(panelModule.requestSyntheticPayPalDisputeShow({ disputeID: "SYNTHETIC-DISPUTE-001/provide-evidence", confirmReadOnlyShow: true }, { fetcher }), /Select a dispute ID returned/);
  await assert.rejects(panelModule.requestSyntheticPayPalDisputeShow({ disputeID: "SYNTHETIC-DISPUTE-001", confirmReadOnlyShow: false }, { fetcher }), /Confirm this synthetic-only/);
  assert.equal(calls, 0);
});

test("owner-boundary and missing-fixture errors are surfaced without fallback data", async () => {
  await assert.rejects(
    panelModule.requestSyntheticPayPalDisputesList({ page: 1, confirmReadOnlyList: true }, {
      fetcher: async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409),
    }),
    /UNKNOWN/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalDisputeShow({ disputeID: "SYNTHETIC-DISPUTE-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse({ error: "the synthetic dispute fixture was not found" }, 404),
    }),
    /UNKNOWN/,
  );
});

test("list and detail reject expanded or mismatched private replies as redacted UNKNOWN", async () => {
  const privateText = "SYNTHETIC PRIVATE CASE DATA";
  const baseList = listResponse();
  const invalidLists = [
    { ...baseList, items: [{ ...baseList.items[0], buyer_name: privateText }] },
    { ...baseList, items: [{ ...baseList.items[0], label: privateText }] },
    { ...baseList, items: [{ ...baseList.items[0], status: privateText }] },
    { ...baseList, items: [baseList.items[0], baseList.items[0]] },
    { ...baseList, page: 2 },
    { ...baseList, receipt: { ...baseList.receipt, provider_writes_attempted: true } },
    { ...baseList, receipt: { ...baseList.receipt, query_sha256: "0".repeat(64) } },
  ];
  for (const candidate of invalidLists) {
    await assert.rejects(panelModule.requestSyntheticPayPalDisputesList({ page: 1, confirmReadOnlyList: true }, {
      fetcher: async () => jsonResponse(candidate),
    }), /UNKNOWN/);
  }
  const baseShow = showResponse();
  const invalidShows = [
    { ...baseShow, dispute: { ...baseShow.dispute, buyer_email: privateText } },
    { ...baseShow, dispute: { ...baseShow.dispute, dispute_id: "SYNTHETIC-DISPUTE-002" } },
    { ...baseShow, dispute: { ...baseShow.dispute, dispute_amount: null } },
    { ...baseShow, receipt: { ...baseShow.receipt, page: 1 } },
    { ...baseShow, receipt: { ...baseShow.receipt, result_sha256: "0".repeat(64) } },
  ];
  for (const candidate of invalidShows) {
    await assert.rejects(panelModule.requestSyntheticPayPalDisputeShow({ disputeID: "SYNTHETIC-DISPUTE-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse(candidate),
    }), /UNKNOWN/);
  }
  for (const fetcher of [
    async () => jsonResponse({ error: privateText }, 409),
    async () => { throw new Error(privateText); },
    async () => new Response("not-json"),
  ]) {
    for (const request of [
      () => panelModule.requestSyntheticPayPalDisputesList({ page: 1, confirmReadOnlyList: true }, { fetcher }),
      () => panelModule.requestSyntheticPayPalDisputeShow({ disputeID: "SYNTHETIC-DISPUTE-001", confirmReadOnlyShow: true }, { fetcher }),
    ]) {
      let failure;
      try { await request(); } catch (cause) { failure = cause; }
      assert.ok(failure instanceof Error);
      assert.match(failure.message, /UNKNOWN/);
      assert.doesNotMatch(failure.message, /SYNTHETIC PRIVATE CASE DATA/);
    }
  }
});

test("mounted dispute list and detail consume consent and require fresh confirmation after UNKNOWN", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  let rejectLostList;
  let rejectLostShow;
  globalThis.fetch = (path, init) => {
    calls.push({ path: String(path), method: init.method, credentials: init.credentials, body: JSON.parse(init.body) });
    if (calls.length === 1) return new Promise((_, reject) => { rejectLostList = reject; });
    if (calls.length === 3) return new Promise((_, reject) => { rejectLostShow = reject; });
    return Promise.resolve(jsonResponse(String(path).endsWith("/list") ? listResponse() : showResponse()));
  };
  try {
    const panel = mountedPanel();
    let shown = panel.render();
    let consent = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    consent.props.onChange({ target: { checked: true } });
    shown = panel.render();
    const listAction = findElements(shown.element, (node) => node.type === "button" &&
      node.props.children === "List synthetic disputes")[0];
    listAction.props.onClick(); listAction.props.onClick();
    assert.equal(calls.length, 1, "double list click before rerender sends one local read");
    rejectLostList(new Error("SYNTHETIC PRIVATE CASE DATA"));
    await settle();
    shown = panel.render();
    assert.match(shown.html, /UNKNOWN/);
    assert.doesNotMatch(shown.html, /SYNTHETIC PRIVATE CASE DATA|Redacted read receipt/);
    listAction.props.onClick();
    assert.equal(calls.length, 1, "stale list click cannot replay UNKNOWN");
    consent = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    assert.equal(consent.props.checked, false);
    consent.props.onChange({ target: { checked: true } });
    shown = panel.render();
    findElements(shown.element, (node) => node.type === "button" &&
      node.props.children === "List synthetic disputes")[0].props.onClick();
    shown = await settleUntil(panel, /SYNTHETIC-DISPUTE-001|Redacted read receipt/);
    assert.match(shown.html, /SYNTHETIC-DISPUTE-001|Redacted read receipt/);
    const nextAction = findElements(shown.element, (node) => node.type === "button" &&
      node.props.children === "Next page")[0];
    nextAction.props.onClick();
    assert.equal(calls.length, 2, "page navigation requires a fresh list confirmation");
    const showConsent = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[1];
    showConsent.props.onChange({ target: { checked: true } });
    shown = panel.render();
    const showAction = findShowAction(shown.element);
    showAction.props.onClick(); showAction.props.onClick();
    assert.equal(calls.length, 3, "double detail click before rerender sends one local read");
    rejectLostShow(new Error("SYNTHETIC PRIVATE CASE DATA"));
    await settle();
    shown = panel.render();
    assert.match(shown.html, /UNKNOWN/);
    assert.doesNotMatch(shown.html, /SYNTHETIC PRIVATE CASE DATA|Redacted dispute detail/);
    showAction.props.onClick();
    assert.equal(calls.length, 3, "stale detail click cannot replay UNKNOWN");
    findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[1]
      .props.onChange({ target: { checked: true } });
    shown = panel.render();
    findShowAction(shown.element).props.onClick();
    shown = await settleUntil(panel, /Redacted dispute detail/);
    assert.match(shown.html, /Redacted dispute detail/);
    assert.equal(calls.length, 4);
    assert.deepEqual(calls.map(({ path, method, credentials }) => ({ path, method, credentials })), [
      "/list", "/list", "/show", "/show",
    ].map((suffix) => ({ path: `/api/v1/execution/paypal/disputes${suffix}`, method: "POST", credentials: "same-origin" })));
    assert.equal(calls.some(({ path }) => /\/create|\/dispatch|\/send|\/payment\/record|\/update|\/evidence/.test(path)), false);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
