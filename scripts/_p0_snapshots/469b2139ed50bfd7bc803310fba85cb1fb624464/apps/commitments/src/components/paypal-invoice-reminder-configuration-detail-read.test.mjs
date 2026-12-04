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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalInvoiceReminderConfigurationDetailReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function readResult() {
  const scopes = [...panelModule.PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_SCOPES];
  const operation = panelModule.PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_OPERATION;
  const providerOperation = panelModule.PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_PROVIDER_OPERATION;
  const configurationID = panelModule.SYNTHETIC_PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_ID;
  return {
    state: "known",
    synthetic_only: true,
    configuration_id: configurationID,
    permission: {
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: scopes,
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    configuration: {
      type: "BEFORE_DUE",
      status: "ACTIVE",
      interval_unit: "DAY",
      interval_value: 2,
      repetition: 1,
      send_to_invoicer: false,
      created_time: "2026-11-01T10:00:00Z",
      updated_time: "2026-11-02T10:00:00Z",
    },
    receipt: {
      receipt_id: `prcd_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-05T22:30:00Z",
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: scopes,
      configuration_id: configurationID,
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

test("panel discloses exact ID, scopes, broad readwrite capability, and no mutation actions", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Review one reminder configuration/);
  assert.match(html, /Exact synthetic configuration ID: <code>RC-SYNTHREMINDER0001<\/code>/);
  assert.match(html, /GET \/v2\/invoicing\/reminders\/\{id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/invoices\/readwrite/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/internal/);
  assert.match(html, /also permits create, update, and delete/);
  assert.match(html, /does not read credentials, contact PayPal/);
  assert.match(html, /I confirm reading this exact local synthetic configuration/);
  assert.match(html, /I acknowledge both exact documented scopes/);
  assert.match(html, /disabled/);
  assert.match(html, /no setup, update, suspend, resume/);
});

test("summary displays the exact redacted configuration and receipt without provider links", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalInvoiceReminderConfigurationDetailSummary, { result: readResult() }));
  assert.match(html, /Exact redacted reminder configuration/);
  assert.match(html, /RC-SYNTHREMINDER0001/);
  assert.match(html, /BEFORE DUE/);
  assert.match(html, /Every 2 days/);
  assert.match(html, /Created \/ updated/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not_qualified/);
  assert.match(html, /Provider contacted<\/dt><dd>No/);
  assert.doesNotMatch(html, /api-m\.sandbox|replace|suspend|resume|href|RC-SYNTHREMINDER0002/i);
});

test("request binds the exact ID and both documented scopes with explicit confirmation", async () => {
  const calls = [];
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(readResult());
  };
  const result = await panelModule.requestSyntheticPayPalInvoiceReminderConfigurationDetailRead(
    panelModule.SYNTHETIC_PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_ID, true, true, { fetcher },
  );
  assert.deepEqual(result, readResult());
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/invoice-reminder-configurations/detail/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    configuration_id: "RC-SYNTHREMINDER0001",
    confirm_exact_read: true,
    acknowledge_documented_scopes: [
      "https://uri.paypal.com/services/invoicing/invoices/readwrite",
      "https://uri.paypal.com/services/invoicing/internal",
    ],
  });
});

test("wrong ID or missing owner/scope acknowledgement stops before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(readResult()); };
  const configurationID = panelModule.SYNTHETIC_PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_ID;
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceReminderConfigurationDetailRead("RC-SYNTHREMINDER0002", true, true, { fetcher }), /exact fixed synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceReminderConfigurationDetailRead(configurationID, false, true, { fetcher }), /Confirm this exact synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceReminderConfigurationDetailRead(configurationID, true, false, { fetcher }), /write-capable invoices\/readwrite/);
  assert.equal(calls, 0);
});

test("wrong identity, omitted scope, added provider data, invalid detail, and failures become UNKNOWN", async () => {
  const cases = [
    ["wrong ID", (value) => { value.configuration_id = "RC-SYNTHREMINDER0002"; }],
    ["wrong scope", (value) => { value.permission.documented_oauth_scopes[0] = "https://uri.paypal.com/services/invoicing/invoices/read"; }],
    ["missing scope in receipt", (value) => { value.receipt.documented_oauth_scopes.pop(); }],
    ["provider contacted", (value) => { value.receipt.external_provider_contacted = true; }],
    ["write attempted", (value) => { value.receipt.provider_writes_attempted = true; }],
    ["added link", (value) => { value.configuration.links = [{ href: "/mutate" }]; }],
    ["invalid repetition", (value) => { value.configuration.repetition = 99; }],
    ["updated before created", (value) => { value.configuration.updated_time = "2026-10-31T10:00:00Z"; }],
    ["extra personal field", (value) => { value.configuration.email = "private@example.test"; }],
  ];
  const configurationID = panelModule.SYNTHETIC_PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_ID;
  for (const [name, mutate] of cases) {
    const value = readResult();
    mutate(value);
    await assert.rejects(
      panelModule.requestSyntheticPayPalInvoiceReminderConfigurationDetailRead(configurationID, true, true, { fetcher: async () => jsonResponse(value) }),
      /UNKNOWN/,
      name,
    );
  }
  await assert.rejects(
    panelModule.requestSyntheticPayPalInvoiceReminderConfigurationDetailRead(configurationID, true, true, { fetcher: async () => jsonResponse({ state: "UNKNOWN", error: "private provider data" }, 503) }),
    (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/private provider data/.test(error.message),
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalInvoiceReminderConfigurationDetailRead(configurationID, true, true, { fetcher: async () => new Response("not-json") }),
    /malformed; current state is UNKNOWN/,
  );
});

test("late reads are discarded after overlap, consent change, or unmount", async () => {
  const sequence = panelModule.createPayPalInvoiceReminderConfigurationDetailReadSequence();
  const configurationID = panelModule.SYNTHETIC_PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_ID;
  const first = deferred();
  const second = deferred();
  const stale = panelModule.loadLatestPayPalInvoiceReminderConfigurationDetailRead(sequence, configurationID, true, true, { fetcher: () => first.promise });
  const current = panelModule.loadLatestPayPalInvoiceReminderConfigurationDetailRead(sequence, configurationID, true, true, { fetcher: () => second.promise });
  first.resolve(jsonResponse(readResult()));
  assert.equal(await stale, null);
  second.resolve(jsonResponse(readResult()));
  assert.deepEqual(await current, { kind: "ready", value: readResult() });

  const consentChanged = deferred();
  const consentRead = panelModule.loadLatestPayPalInvoiceReminderConfigurationDetailRead(sequence, configurationID, true, true, { fetcher: () => consentChanged.promise });
  sequence.invalidate();
  consentChanged.reject(new Error("late private error"));
  assert.equal(await consentRead, null);

  const pending = deferred();
  const afterUnmount = panelModule.loadLatestPayPalInvoiceReminderConfigurationDetailRead(sequence, configurationID, true, true, { fetcher: () => pending.promise });
  sequence.dispose();
  pending.resolve(jsonResponse(readResult()));
  assert.equal(await afterUnmount, null);
});
