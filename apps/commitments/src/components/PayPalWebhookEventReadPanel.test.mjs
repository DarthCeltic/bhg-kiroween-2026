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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalWebhookEventReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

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

function eventReadResult() {
  return {
    synthetic_only: true,
    start_time: "2026-11-01T00:00:00Z",
    end_time: "2026-11-04T23:59:59Z",
    permission: {
      operation: "paypal.webhooks.events.list.read",
      endpoint: "GET /v1/notifications/webhooks-events",
      exact_oauth_scope: "https://uri.paypal.com/services/applications/webhooks",
      access: "synthetic_read_only_only",
      scope_capability: "broader_write_capable_scope",
      synthetic_read_confirmed: true,
      broad_scope_acknowledged: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    events: [
      { synthetic_alias: "SYNTHETIC-EVENT-001", created_at: "2026-11-03T10:15:00Z", event_type: "PAYMENT.CAPTURE.COMPLETED", resource_type: "capture", payload_redacted: true },
      { synthetic_alias: "SYNTHETIC-EVENT-002", created_at: "2026-11-03T14:45:00Z", event_type: "CUSTOMER.DISPUTE.CREATED", resource_type: "dispute", payload_redacted: true },
    ],
    receipt: {
      receipt_id: `pwer_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T12:00:00Z",
      operation: "paypal.webhooks.events.list.read",
      endpoint: "GET /v1/notifications/webhooks-events",
      exact_oauth_scope: "https://uri.paypal.com/services/applications/webhooks",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      start_time: "2026-11-01T00:00:00Z",
      end_time: "2026-11-04T23:59:59Z",
      event_count: 2,
      page_size: 10,
      provider_attempts: 1,
      provider: "deterministic_synthetic_fake",
      payloads_redacted: true,
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

test("panel prominently discloses scope breadth, redaction, and delivery boundary", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic demo only/);
  assert.match(html, /does not read credentials, contact PayPal, resend notifications, deliver events, or verify signatures/);
  assert.match(html, /paypal\.webhooks\.events\.list\.read/);
  assert.match(html, /GET \/v1\/notifications\/webhooks-events/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/applications\/webhooks/);
  assert.match(html, /write-capable scope/);
  assert.match(html, /create, update, delete, and event resend operations/);
  assert.match(html, /does not report delivery status/);
  assert.match(html, /10-row page is bounded to 7 days/);
  assert.match(html, /I acknowledge the exact PayPal scope is broader and write-capable/);
  assert.match(html, /disabled/);
  assert.match(html, /not a delivery receipt or signature verification result/);
});

test("event summary omits provider ids, summaries, resource payload, and links", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalWebhookEventReadSummary, { result: eventReadResult() }));
  assert.match(html, /Deterministic synthetic event metadata/);
  assert.match(html, /SYNTHETIC-EVENT-001/);
  assert.match(html, /PAYMENT\.CAPTURE\.COMPLETED/);
  assert.match(html, /Event ID, summary, links, and payload redacted/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not qualified/);
  assert.match(html, /Response-only; not durably stored/);
  assert.doesNotMatch(html, /SYNTHETICEVENT001|SYNTHETIC-CAPTURE-001|fixture@example\.invalid|Synthetic Customer|access_token/);
});

test("read request validates the bounded query and requires both confirmations", async () => {
  const calls = [];
  const result = eventReadResult();
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(result);
  };
  const valid = { fromDate: "2026-11-01", toDate: "2026-11-04", confirmSyntheticRead: true, acknowledgeBroadWriteCapableScope: true };
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventRead({ ...valid, confirmSyntheticRead: false }, { fetcher }), /Confirm the synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventRead({ ...valid, acknowledgeBroadWriteCapableScope: false }, { fetcher }), /broader and write-capable/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventRead({ ...valid, fromDate: "2026-02-30" }, { fetcher }), /valid start and end dates/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventRead({ ...valid, fromDate: "2026-10-28" }, { fetcher }), /7 days or less/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventRead({ ...valid, fromDate: "2026-11-05" }, { fetcher }), /7 days or less/);
  assert.equal(calls.length, 0);

  const response = await panelModule.requestSyntheticPayPalWebhookEventRead(valid, { fetcher });
  assert.deepEqual(response, result);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/webhooks/events/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    start_time: "2026-11-01T00:00:00Z",
    end_time: "2026-11-04T23:59:59Z",
    confirm_synthetic_read: true,
    acknowledge_broad_write_capable_scope: true,
  });
});

test("expanded event metadata and owner denials stay redacted UNKNOWN", async () => {
  const input = { fromDate: "2026-11-01", toDate: "2026-11-04",
    confirmSyntheticRead: true, acknowledgeBroadWriteCapableScope: true };
  const privateText = "SYNTHETIC PRIVATE EVENT PAYLOAD";
  const base = eventReadResult();
  const invalid = [
    { ...base, events: [{ ...base.events[0], summary: privateText }] },
    { ...base, events: [{ ...base.events[0], resource: { privateText } }] },
    { ...base, events: [{ ...base.events[0], event_type: privateText }] },
    { ...base, events: [{ ...base.events[0], synthetic_alias: "SYNTHETIC-EVENT-002" }] },
    { ...base, events: [{ ...base.events[0], created_at: "2026-11-08T10:15:00Z" }] },
    { ...base, events: Array.from({ length: 11 }, (_, index) => ({ ...base.events[0],
      synthetic_alias: `SYNTHETIC-EVENT-${String(index + 1).padStart(3, "0")}` })) },
    { ...base, permission: { ...base.permission, exact_oauth_scope: "other-scope" } },
    { ...base, receipt: { ...base.receipt, event_count: 1 } },
    { ...base, receipt: { ...base.receipt, payloads_redacted: false } },
    { ...base, receipt: { ...base.receipt, provider_writes_attempted: true } },
    { ...base, receipt: { ...base.receipt, provider_link: privateText } },
  ];
  for (const candidate of invalid) {
    await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventRead(input, {
      fetcher: async () => jsonResponse(candidate),
    }), /UNKNOWN/);
  }
  for (const fetcher of [
    async () => jsonResponse({ error: privateText }, 409),
    async () => { throw new Error(privateText); },
    async () => new Response("not-json"),
  ]) {
    let failure;
    try { await panelModule.requestSyntheticPayPalWebhookEventRead(input, { fetcher }); }
    catch (cause) { failure = cause; }
    assert.ok(failure instanceof Error);
    assert.match(failure.message, /UNKNOWN/);
    assert.doesNotMatch(failure.message, /SYNTHETIC PRIVATE EVENT PAYLOAD/);
  }
});

test("mounted webhook event read recovers UNKNOWN only after fresh exact consent", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  let rejectLostRead;
  globalThis.fetch = (path, init) => {
    calls.push({ path: String(path), method: init.method, credentials: init.credentials,
      cache: init.cache, body: JSON.parse(init.body) });
    if (calls.length === 1) return new Promise((_, reject) => { rejectLostRead = reject; });
    return Promise.resolve(jsonResponse(eventReadResult()));
  };
  try {
    const panel = mountedPanel();
    let shown = panel.render();
    let boxes = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox");
    boxes.forEach((box) => box.props.onChange({ target: { checked: true } }));
    shown = panel.render();
    const oldQueryAction = findElements(shown.element, (node) => node.type === "button" &&
      node.props.children === "Read synthetic event preview")[0];
    const dates = findElements(shown.element, (node) => node.type === "input" && node.props.type === "date");
    dates[1].props.onChange({ target: { value: "2026-11-05" } });
    oldQueryAction.props.onClick();
    assert.equal(calls.length, 0, "a date edit invalidates consent before rerender");
    shown = panel.render();
    boxes = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox");
    assert.deepEqual(boxes.map((box) => box.props.checked), [false, false]);
    const changedDate = findElements(shown.element, (node) => node.type === "input" && node.props.type === "date")[1];
    changedDate.props.onChange({ target: { value: "2026-11-04" } });
    shown = panel.render();
    boxes = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox");
    boxes.forEach((box) => box.props.onChange({ target: { checked: true } }));
    shown = panel.render();
    const action = findElements(shown.element, (node) => node.type === "button" &&
      node.props.children === "Read synthetic event preview")[0];
    action.props.onClick();
    action.props.onClick();
    assert.equal(calls.length, 1, "two clicks before rerender send one local read");
    rejectLostRead(new Error("SYNTHETIC PRIVATE EVENT PAYLOAD"));
    await settle();
    shown = panel.render();
    assert.match(shown.html, /UNKNOWN/);
    assert.doesNotMatch(shown.html, /SYNTHETIC PRIVATE EVENT PAYLOAD|Redacted read receipt/);
    action.props.onClick();
    assert.equal(calls.length, 1, "stale handler cannot replay an uncertain read");
    boxes = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox");
    assert.deepEqual(boxes.map((box) => box.props.checked), [false, false]);
    boxes.forEach((box) => box.props.onChange({ target: { checked: true } }));
    shown = panel.render();
    const retryAction = findElements(shown.element, (node) => node.type === "button" &&
      node.props.children === "Read synthetic event preview")[0];
    retryAction.props.onClick();
    await settle();
    shown = panel.render();
    assert.match(shown.html, /SYNTHETIC-EVENT-001/);
    assert.match(shown.html, /Redacted read receipt/);
    assert.match(shown.html, /pwer_[a]{24}/);
    retryAction.props.onClick();
    assert.equal(calls.length, 2, "recovered receipt does not revive a stale click");
    assert.deepEqual(calls, [1, 2].map(() => ({
      path: "/api/v1/execution/paypal/webhooks/events/read", method: "POST",
      credentials: "same-origin", cache: "no-store",
      body: { start_time: "2026-11-01T00:00:00Z", end_time: "2026-11-04T23:59:59Z",
        confirm_synthetic_read: true, acknowledge_broad_write_capable_scope: true },
    })));
    assert.equal(calls.some(({ path }) => /\/create|\/update|\/delete|\/resend|\/dispatch|\/send|\/payment|\/capture/.test(path)), false);
    assert.doesNotMatch(shown.html, /provider_link|SYNTHETIC PRIVATE EVENT PAYLOAD|SYNTHETICEVENT001/);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
