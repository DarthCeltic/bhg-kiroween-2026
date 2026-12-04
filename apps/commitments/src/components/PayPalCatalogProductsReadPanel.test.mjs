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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalCatalogProductsReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function permission(operation, providerOperation) {
  return {
    operation,
    provider_operation: providerOperation,
    exact_oauth_scope: "https://uri.paypal.com/services/subscriptions",
    scope_description: "Create and manage products; broader than these fixed read operations",
    access: "read_only",
    owner_confirmed: true,
    local_execution: "deterministic_synthetic_fake",
    provider_permission_state: "not_qualified",
  };
}

function receipt(operation, providerOperation, resultCount = 1, page = 1) {
  return {
    receipt_id: "pcpr_syntheticreceiptid001",
    receipt_sha256: "a".repeat(64),
    created_at: "2026-11-04T15:00:00Z",
    operation,
    provider_operation: providerOperation,
    exact_oauth_scope: "https://uri.paypal.com/services/subscriptions",
    query_sha256: "b".repeat(64),
    result_sha256: "c".repeat(64),
    result_count: resultCount,
    maximum_results: 10,
    page,
    provider_attempts: 1,
    provider: "deterministic_synthetic_fake",
    synthetic_only: true,
    read_only: true,
    external_provider_contacted: false,
    provider_writes_attempted: false,
    has_more: page === 1,
  };
}

function listResponse() {
  return {
    synthetic_only: true,
    page: 1,
    page_size: 10,
    has_more: true,
    permission: permission("paypal.catalog.products.list.read", "GET /v1/catalogs/products"),
    products: [{
      product_id: "SYNTHETIC-PRODUCT-001",
      label: "Product 01",
      type: "PHYSICAL",
      create_time: "2026-10-30T12:00:00Z",
      name: "private synthetic label",
      description: "private synthetic description",
      category: "private synthetic category",
      image_url: "https://example.test/private-product.png",
      home_url: "https://example.test/private-product",
      links: ["https://example.test/paypal/v1/catalogs/products/SYNTHETIC-PRODUCT-001"],
    }],
    receipt: receipt("paypal.catalog.products.list.read", "GET /v1/catalogs/products", 1),
  };
}

function showResponse() {
  return {
    synthetic_only: true,
    permission: permission("paypal.catalog.products.show.read", "GET /v1/catalogs/products/{product_id}"),
    product: {
      product_id: "SYNTHETIC-PRODUCT-001",
      type: "PHYSICAL",
      create_time: "2026-10-30T12:00:00Z",
      update_time: "2026-10-30T13:00:00Z",
      name: "private synthetic label",
      description: "private synthetic description",
      category: "private synthetic category",
      image_url: "https://example.test/private-product.png",
      home_url: "https://example.test/private-product",
      links: ["https://example.test/paypal/v1/catalogs/products/SYNTHETIC-PRODUCT-001"],
    },
    receipt: receipt("paypal.catalog.products.show.read", "GET /v1/catalogs/products/{product_id}", 1, 0),
  };
}

test("panel discloses synthetic-only behavior, exact list/show endpoints, broad scope, and limits", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic rehearsal only/);
  assert.match(html, /does not read credentials, contact PayPal, or change provider state/);
  assert.match(html, /paypal\.catalog\.products\.list\.read/);
  assert.match(html, /paypal\.catalog\.products\.show\.read/);
  assert.match(html, /GET \/v1\/catalogs\/products/);
  assert.match(html, /GET \/v1\/catalogs\/products\/\{product_id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/subscriptions/);
  assert.match(html, /Create and manage products/);
  assert.match(html, /merchant permission is broader/);
  assert.match(html, /at most 10 rows per page and stops at page 5/);
  assert.match(html, /I confirm this synthetic-only read-only product list/);
  assert.match(html, /disabled/);
  assert.match(html, /No product creation, update, deletion, or subscription action/);
  assert.doesNotMatch(html, /create product|update product|delete product/i);
});

test("list and detail summaries render allowlisted fields and omit free text, URLs, categories, and links", () => {
  const listHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalCatalogProductsListSummary, {
    result: listResponse(), onShow: () => {}, showConfirmed: true, showBusy: false,
  }));
  assert.match(listHTML, /Product 01/);
  assert.match(listHTML, /SYNTHETIC-PRODUCT-001/);
  assert.match(listHTML, /PHYSICAL/);
  assert.match(listHTML, /Redacted read receipt/);
  assert.match(listHTML, /External provider contacted/);
  assert.match(listHTML, /Provider writes attempted/);
  assert.doesNotMatch(listHTML, /private synthetic label|private synthetic description|private synthetic category|example\.test|image_url|home_url|links/);

  const showHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalCatalogProductShowSummary, { result: showResponse() }));
  assert.match(showHTML, /Redacted product detail/);
  assert.match(showHTML, /SYNTHETIC-PRODUCT-001/);
  assert.match(showHTML, /PHYSICAL/);
  assert.match(showHTML, /Names, descriptions, categories, URLs, and action links are omitted/);
  assert.doesNotMatch(showHTML, /private synthetic label|private synthetic description|private synthetic category|example\.test/);
});

test("list request sends only a bounded page and explicit consent to the local sub-handler", async () => {
  const calls = [];
  const expected = listResponse();
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(expected);
  };
  const result = await panelModule.requestSyntheticPayPalCatalogProductsList({ page: 2, confirmReadOnlyList: true }, { fetcher });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/catalog/products/list");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { page: 2, confirm_read_only_list: true });
});

test("show request accepts only a listed fixture ID and sends explicit consent", async () => {
  const calls = [];
  const expected = showResponse();
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(expected);
  };
  const result = await panelModule.requestSyntheticPayPalCatalogProductShow({ productID: "SYNTHETIC-PRODUCT-001", confirmReadOnlyShow: true }, { fetcher });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/catalog/products/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { product_id: "SYNTHETIC-PRODUCT-001", confirm_read_only_show: true });
});

test("missing confirmation, out-of-range pages, and arbitrary IDs fail before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(listResponse()); };
  await assert.rejects(panelModule.requestSyntheticPayPalCatalogProductsList({ page: 1, confirmReadOnlyList: false }, { fetcher }), /Confirm this synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalCatalogProductsList({ page: 6, confirmReadOnlyList: true }, { fetcher }), /page from 1 through 5/);
  await assert.rejects(panelModule.requestSyntheticPayPalCatalogProductsList({ page: 1.5, confirmReadOnlyList: true }, { fetcher }), /page from 1 through 5/);
  await assert.rejects(panelModule.requestSyntheticPayPalCatalogProductShow({ productID: "SYNTHETIC-PRODUCT-013", confirmReadOnlyShow: true }, { fetcher }), /Select a product ID returned/);
  await assert.rejects(panelModule.requestSyntheticPayPalCatalogProductShow({ productID: "SYNTHETIC-PRODUCT-001/updates", confirmReadOnlyShow: true }, { fetcher }), /Select a product ID returned/);
  await assert.rejects(panelModule.requestSyntheticPayPalCatalogProductShow({ productID: "SYNTHETIC-PRODUCT-001", confirmReadOnlyShow: false }, { fetcher }), /Confirm this synthetic-only/);
  assert.equal(calls, 0);
});

test("owner boundary and not-found errors are surfaced without substituting data", async () => {
  await assert.rejects(
    panelModule.requestSyntheticPayPalCatalogProductsList({ page: 1, confirmReadOnlyList: true }, {
      fetcher: async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409),
    }),
    /sensitive owner action could not be verified/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalCatalogProductShow({ productID: "SYNTHETIC-PRODUCT-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse({ error: "the synthetic product fixture was not found" }, 404),
    }),
    /synthetic product fixture was not found/,
  );
});
