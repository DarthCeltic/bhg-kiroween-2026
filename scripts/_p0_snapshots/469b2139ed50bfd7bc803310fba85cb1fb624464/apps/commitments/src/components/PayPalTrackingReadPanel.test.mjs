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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalTrackingReadPanel.tsx");
});

after(async () => { await vite?.close(); });

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function trackingResponse() {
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
    tracking: {
      tracker_id: "SYNTHETIC-TRACKER-001",
      status: "IN_TRANSIT",
      tracking_number_type: "CARRIER_PROVIDED",
      shipment_date: "2026-11-03",
      carrier: "UPS",
      quantity: 2,
      tracking_number_validated: true,
      last_updated_time: "2026-11-03T14:15:00Z",
      shipment_direction: "FORWARD",
      tracking_number: "SYNTHETICTRACK001",
      account_id: "SYNTHETIC-ACCOUNT-PRIVATE",
      carrier_name_other: "synthetic private free text",
      postage_payment_id: "SYNTHETIC-POSTAGE-PRIVATE",
      notify_buyer: false,
      tracking_url: "https://tracking.example.test/private",
      fulfillment_provider: "private synthetic metadata",
      links: [{ href: "https://example.test/private-tracker", rel: "self" }],
    },
    receipt: {
      receipt_id: "ptr_syntheticreceipt001",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T15:00:00Z",
      operation: "paypal.shipping.trackers.show.read",
      provider_operation: "GET /v1/shipping/trackers/{id}",
      exact_oauth_scope: "https://uri.paypal.com/services/shipping/trackers/read",
      query_sha256: "b".repeat(64),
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
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalTrackingSummary, { result: trackingResponse() }));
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
      fetcher: async () => jsonResponse({ error: "owner authorization unavailable" }, 409),
    }),
    /owner authorization unavailable/,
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
