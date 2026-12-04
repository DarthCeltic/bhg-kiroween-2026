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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalInvoiceTemplateReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function templateList() {
  return {
    synthetic_only: true,
    page: 1,
    page_size: 10,
    permission: {
      operation: "paypal.invoice.template.list.read",
      provider_operation: "GET /v2/invoicing/templates",
      exact_oauth_scope: "https://uri.paypal.com/services/invoicing/invoices/read",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    templates: [
      { label: "Template 01", reference: "pt_0123456789abcdef", default_template: true },
      { label: "Template 02", reference: "pt_fedcba9876543210", default_template: false },
    ],
    receipt: {
      receipt_id: "ptlr_syntheticreceiptid001",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T15:30:00Z",
      operation: "paypal.invoice.template.list.read",
      provider_operation: "GET /v2/invoicing/templates",
      exact_oauth_scope: "https://uri.paypal.com/services/invoicing/invoices/read",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      result_count: 2,
      maximum_results: 10,
      page: 1,
      provider_attempts: 1,
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
      has_more: true,
    },
    merchant_emails: ["private-merchant@example.test"],
    merchant_addresses: ["private synthetic street"],
    merchant_phones: ["+1-555-0199"],
  };
}

test("panel discloses its synthetic boundary, exact scope, limits, and confirmation gate", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic rehearsal only/);
  assert.match(html, /deterministic local fixtures/);
  assert.match(html, /does not read credentials or contact PayPal/);
  assert.match(html, /not connected to a merchant account/);
  assert.match(html, /paypal\.invoice\.template\.list\.read/);
  assert.match(html, /GET \/v2\/invoicing\/templates/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/invoices\/read/);
  assert.match(html, /At most 10 rows per page, up to 5 pages/);
  assert.match(html, /fields=none/);
  assert.match(html, /I confirm this synthetic-only read-only template preview/);
  assert.match(html, /disabled/);
  assert.match(html, /No template create, replace, delete/);
});

test("summary renders generic references and no template names or merchant contact data", () => {
  const listing = templateList();
  listing.templates[0].raw_name = "Private owner template name";
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalInvoiceTemplateListSummary, { listing }));
  assert.match(html, /Deterministic synthetic template sample/);
  assert.match(html, /Template 01/);
  assert.match(html, /pt_0123456789abcdef/);
  assert.match(html, /Default/);
  assert.match(html, /Redacted template-list receipt/);
  assert.match(html, /not qualified/);
  assert.match(html, /Response-only; not durably stored/);
  assert.doesNotMatch(html, /Private owner template name|private-merchant@example\.test|private synthetic street|\+1-555-0199|SYNTHETIC-TEMPLATE/);
});

test("request sends only page and explicit confirmation to the same-origin local sub-handler", async () => {
  const calls = [];
  const listing = templateList();
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(listing);
  };
  const response = await panelModule.requestSyntheticPayPalInvoiceTemplateRead({ page: 2, confirmReadOnlyList: true }, { fetcher });
  assert.deepEqual(response, listing);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/invoice-templates/list");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { page: 2, confirm_read_only_list: true });
});

test("missing confirmation and invalid pages fail before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(templateList()); };
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceTemplateRead({ confirmReadOnlyList: false }, { fetcher }), /Confirm the synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceTemplateRead({ page: 6, confirmReadOnlyList: true }, { fetcher }), /page from 1 through 5/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceTemplateRead({ page: 1.5, confirmReadOnlyList: true }, { fetcher }), /page from 1 through 5/);
  assert.equal(calls, 0);
});

test("owner-boundary errors are surfaced without showing a synthetic result", async () => {
  const fetcher = async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceTemplateRead({ confirmReadOnlyList: true }, { fetcher }), /sensitive owner action could not be verified/);
});
