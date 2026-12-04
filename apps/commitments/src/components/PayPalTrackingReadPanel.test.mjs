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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalTrackingReadPanel.tsx");
});

after(async () => { await vite?.close(); });

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function mountedPanel() {
  const slots = [];
  let cursor = 0;
  return () => {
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
        if (!slots[index]) slots[index] = { current: initial };
        return slots[index];
      },
      useEffect() {},
    };
    let element;
    try { element = panelModule.default(); }
    finally { internals.H = prior; }
    return { element, html: renderToStaticMarkup(element) };
  };
}

function find(node, match) {
  if (Array.isArray(node)) return node.map((child) => find(child, match)).find(Boolean);
  if (!React.isValidElement(node)) return undefined;
  if (match(node)) return node;
  return find(node.props.children, match);
}

async function settle() {
  for (let tick = 0; tick < 20; tick += 1) await new Promise((done) => setTimeout(done, 2));
}

function trackingResponse(withPrivateFields = false) {
  const hash = (value) => createHash("sha256").update(value).digest("hex");
  const tracking = {
    tracker_id: "SYNTHETIC-TRACKER-001",
    status: "IN_TRANSIT",
    tracking_number_type: "CARRIER_PROVIDED",
    shipment_date: "2026-11-03",
    carrier: "UPS",
    quantity: 2,
    tracking_number_validated: true,
    last_updated_time: "2026-11-03T14:15:00Z",
    shipment_direction: "FORWARD",
  };
  if (withPrivateFields) Object.assign(tracking, {
    tracking_number: "SYNTHETICTRACK001",
    account_id: "SYNTHETIC-ACCOUNT-PRIVATE",
    carrier_name_other: "synthetic private free text",
    postage_payment_id: "SYNTHETIC-POSTAGE-PRIVATE",
    notify_buyer: false,
    tracking_url: "https://tracking.example.test/private",
    fulfillment_provider: "private synthetic metadata",
    links: [{ href: "https://example.test/private-tracker", rel: "self" }],
  });
  const idSHA256 = hash("bhg/paypal-tracking-query-id/v1\nSYNTHETICTXN001-SYNTHETICTRACK001");
  const querySHA256 = hash(`bhg/paypal-tracking-show-query/v1\nGET /v1/shipping/trackers/{id}\n${idSHA256}`);
  const resultSHA256 = hash(JSON.stringify(tracking));
  const createdAt = "2026-11-04T15:00:00Z";
  const receiptSHA256 = hash([
    "bhg/paypal-tracking-read-receipt/v1", "paypal.shipping.trackers.show.read",
    "GET /v1/shipping/trackers/{id}", "https://uri.paypal.com/services/shipping/trackers/read",
    querySHA256, resultSHA256, createdAt,
  ].join("\n"));
  return {
    synthetic_only: true,
    permission: {
      operation: "paypal.shipping.trackers.show.read",
      provider_operation: "GET /v1/shipping/trackers/{id}",
      exact_oauth_scope: "https://uri.paypal.com/services/shipping/trackers/read",
      scope_description: "Retrieve tracking information",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    tracking,
    receipt: {
      receipt_id: `ptr_${receiptSHA256.slice(0, 24)}`,
      receipt_sha256: receiptSHA256,
      created_at: createdAt,
      operation: "paypal.shipping.trackers.show.read",
      provider_operation: "GET /v1/shipping/trackers/{id}",
      exact_oauth_scope: "https://uri.paypal.com/services/shipping/trackers/read",
      query_sha256: querySHA256,
      result_sha256: resultSHA256,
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

test("panel discloses the fixed synthetic read and separate readwrite scope", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic rehearsal only/);
  assert.match(html, /does not read credentials, contact PayPal, store merchant tracking data, or change provider state/);
  assert.match(html, /paypal\.shipping\.trackers\.show\.read/);
  assert.match(html, /GET \/v1\/shipping\/trackers\/\{id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/shipping\/trackers\/read/);
  assert.match(html, /Retrieve tracking information/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/shipping\/trackers\/readwrite/);
  assert.match(html, /allows tracking creation and updates/);
  assert.match(html, /merchant permission remains unqualified/);
  assert.match(html, /Only the fixed synthetic tracker SYNTHETIC-TRACKER-001 is accepted/);
  assert.match(html, /I confirm this synthetic-only read-only tracking review/);
});

test("summary shows shipment status but omits tracking, account, and provider-private fields", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalTrackingSummary, { result: trackingResponse(true) }));
  assert.match(html, /IN_TRANSIT/);
  assert.match(html, /UPS/);
  assert.match(html, /2026-11-03/);
  assert.match(html, /Validated by carrier/);
  assert.match(html, /Redacted local read receipt/);
  assert.match(html, /Provider writes attempted/);
  assert.match(html, /SYNTHETIC-TRACKER-001/);
  assert.doesNotMatch(html, /SYNTHETICTXN001|SYNTHETICTRACK001|SYNTHETIC-ACCOUNT-PRIVATE|synthetic private free text|SYNTHETIC-POSTAGE-PRIVATE|tracking\.example\.test|private synthetic metadata|example\.test\/private-tracker|notify_buyer|tracking_number/);
});

test("request posts only the fixed synthetic tracker and explicit read confirmation", async () => {
  const calls = [];
  const expected = trackingResponse();
  const result = await panelModule.requestSyntheticPayPalTrackingShow({
    trackerID: "SYNTHETICTXN001-SYNTHETICTRACK001",
    confirmReadOnlyShow: true,
  }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/shipping/trackers/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    tracker_id: "SYNTHETICTXN001-SYNTHETICTRACK001",
    confirm_read_only_show: true,
  });
});

test("missing consent, arbitrary IDs, API refusal, and unsafe write receipts fail closed", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(trackingResponse()); };
  await assert.rejects(
    panelModule.requestSyntheticPayPalTrackingShow({ trackerID: "SYNTHETICTXN001-SYNTHETICTRACK001", confirmReadOnlyShow: false }, { fetcher }),
    /Confirm this synthetic-only/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalTrackingShow({ trackerID: "REALTXN001-REALTRACK001", confirmReadOnlyShow: true }, { fetcher }),
    /Only the fixed synthetic tracker/,
  );
  assert.equal(calls, 0);

  await assert.rejects(
    panelModule.requestSyntheticPayPalTrackingShow({ trackerID: "SYNTHETICTXN001-SYNTHETICTRACK001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse({ error: "private owner authorization detail" }, 409),
    }),
    (cause) => cause instanceof Error && /UNKNOWN/.test(cause.message) && !/private owner authorization detail/.test(cause.message),
  );
  const unsafe = trackingResponse();
  unsafe.receipt.provider_writes_attempted = true;
  await assert.rejects(
    panelModule.requestSyntheticPayPalTrackingShow({ trackerID: "SYNTHETICTXN001-SYNTHETICTRACK001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse(unsafe),
    }),
    /did not match the synthetic read-only contract/,
  );
});

test("successful tracking read rejects raw fields, changed scope, and unmatched receipt", async () => {
  const input = { trackerID: "SYNTHETICTXN001-SYNTHETICTRACK001", confirmReadOnlyShow: true };
  const variants = [
    () => trackingResponse(true),
    () => { const result = trackingResponse(); result.permission.exact_oauth_scope = "private scope"; return result; },
    () => { const result = trackingResponse(); result.tracking.quantity = 3; return result; },
    () => { const result = trackingResponse(); result.receipt.receipt_sha256 = "f".repeat(64); return result; },
  ];
  for (const variant of variants) {
    await assert.rejects(panelModule.requestSyntheticPayPalTrackingShow(input, {
      fetcher: async () => jsonResponse(variant()),
    }), (cause) => cause instanceof Error && /contract|UNKNOWN/.test(cause.message) && !/private scope/.test(cause.message));
  }
});

test("mounted fixed tracking review blocks duplicate reads and requires fresh consent after UNKNOWN", async () => {
  const render = mountedPanel();
  const calls = [];
  const priorFetch = globalThis.fetch;
  let resolveFirst;
  globalThis.fetch = (path, init) => {
    calls.push({ path: String(path), method: init.method, body: JSON.parse(init.body) });
    if (calls.length === 1) return new Promise((resolve) => { resolveFirst = resolve; });
    return Promise.resolve(jsonResponse(trackingResponse()));
  };
  const consentIn = (tree) => find(tree, (node) => node.type === "input" && node.props.type === "checkbox");
  const actionIn = (tree) => find(tree, (node) => node.type === "button" && node.props.children === "Review synthetic tracker");
  try {
    let shown = render();
    consentIn(shown.element).props.onChange({ target: { checked: true } });
    shown = render();
    const oldAction = actionIn(shown.element);
    oldAction.props.onClick();
    oldAction.props.onClick();
    assert.equal(calls.length, 1, "second click before rerender cannot duplicate a local read");
    resolveFirst(jsonResponse({ error: "PRIVATE TRACKER NOTE" }, 503));
    await settle();
    shown = render();
    assert.match(shown.html, /UNKNOWN/);
    assert.doesNotMatch(shown.html, /PRIVATE TRACKER NOTE|Redacted local read receipt/);
    assert.equal(consentIn(shown.element).props.checked, false);
    oldAction.props.onClick();
    assert.equal(calls.length, 1);

    consentIn(shown.element).props.onChange({ target: { checked: true } });
    shown = render();
    const recoveryAction = actionIn(shown.element);
    recoveryAction.props.onClick();
    await settle();
    shown = render();
    assert.match(shown.html, /Redacted local read receipt/);
    assert.equal(calls.length, 2);
    recoveryAction.props.onClick();
    assert.equal(calls.length, 2, "successful read consumes the same consent");
    assert.ok(calls.every(({ path, method }) => path === "/api/v1/execution/paypal/shipping/trackers/show" && method === "POST"));
    assert.doesNotMatch(shown.html, /<button[^>]*>(?:Create|Dispatch|Send|Record payment|Capture)/i);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
