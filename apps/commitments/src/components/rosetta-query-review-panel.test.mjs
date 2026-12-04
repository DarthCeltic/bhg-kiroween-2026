import assert from "node:assert/strict";
import test, { after } from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";
import { fileURLToPath } from "node:url";

const appRoot = fileURLToPath(new URL("../../", import.meta.url));
let viteServer;
let RosettaQueryReviewPanel;
let ExactAssertionResult;
let ExactLookupFailureNotice;
let ContextDiscoveryResultView;
let exactAssertionLookupURL;
let exactAssertionLookupResponseMatches;
let exactLookupFailure;
let submitExactAssertionLookup;
let submitRankedContextDiscovery;

async function loadComponent() {
  if (!viteServer) {
    viteServer = await createServer({
      root: appRoot,
      configFile: fileURLToPath(new URL("../../vite.config.ts", import.meta.url)),
      appType: "custom",
      server: { middlewareMode: true, ws: false },
    });
    ({ default: RosettaQueryReviewPanel, ExactAssertionResult, ExactLookupFailureNotice, ContextDiscoveryResultView, exactAssertionLookupURL, exactAssertionLookupResponseMatches, exactLookupFailure, submitExactAssertionLookup, submitRankedContextDiscovery } =
      await viteServer.ssrLoadModule("/src/components/RosettaQueryReviewPanel.tsx"));
  }
}

after(async () => {
  await viteServer?.close();
});

const exactQuery = { assertionID: "assertion-synthetic-4", effectiveDate: "2026-11-03", includeQuote: false };

function exactResult(overrides = {}) {
  return {
    data_boundary: "process_session_only",
    effective_date: exactQuery.effectiveDate,
    current_for_effective_date: true,
    conflict: false,
    assertion: {
      id: exactQuery.assertionID,
      version: 2,
      predicate: "Synthetic monthly cap",
      value: "USD 400",
      owner_validation: "accepted_by_owner",
      recorded_at: "2026-11-02T12:30:00Z",
      evidence_span_id: "span-synthetic-9",
      assertion_sha256: "a".repeat(64),
    },
    source: {
      source_id: "source-synthetic-3",
      filename: "synthetic-agreement.txt",
      content_type: "text/plain",
      byte_length: 800,
      source_sha256: "b".repeat(64),
      extraction_state: "extracted",
    },
    evidence_span: {
      span_id: "span-synthetic-9",
      source_id: "source-synthetic-3",
      start_byte: 210,
      end_byte: 258,
      quote_sha256: "c".repeat(64),
      quote_included: false,
    },
    assertion_trust_boundary: "owner interpretation, not independent proof",
    quote_trust_boundary: "untrusted imported source text",
    no_external_send: true,
    ...overrides,
  };
}

function discoveryResult(overrides = {}) {
  return {
    schema_version: "bhg.context-discovery.v1",
    authority: "discovery_only",
    data_boundary: "process_session_only",
    query: "monthly cap",
    ambiguous_top_rank: true,
    scanned_sources: 2,
    scanned_bytes: 140,
    excluded_unextracted_sources: 1,
    no_external_send: true,
    candidates: [
      {
        rank: 1,
        source: {
          source_id: "source-synthetic-a",
          filename: "first-synthetic.txt",
          content_type: "text/plain",
          byte_length: 90,
          version_sha256: "d".repeat(64),
        },
        matched_term_count: 2,
        occurrence_count: 3,
        contiguous_terms_match: true,
        spans: [
          { term: "Monthly", start_byte: 20, end_byte: 27, text: "Monthly" },
          { term: "cap", start_byte: 28, end_byte: 31, text: "cap" },
        ],
      },
      {
        rank: 2,
        source: {
          source_id: "source-synthetic-b",
          filename: "second-synthetic.txt",
          content_type: "text/plain",
          byte_length: 90,
          version_sha256: "e".repeat(64),
        },
        matched_term_count: 2,
        occurrence_count: 3,
        contiguous_terms_match: true,
        spans: [
          { term: "monthly", start_byte: 5, end_byte: 12, text: "monthly" },
          { term: "cap", start_byte: 13, end_byte: 16, text: "cap" },
        ],
      },
    ],
    ...overrides,
  };
}

test("panel makes exact structured lookup and ranked discovery visibly separate", async () => {
  await loadComponent();
  const html = renderToStaticMarkup(createElement(RosettaQueryReviewPanel));

  assert.match(html, /Ask the exact record\. Search for leads\./);
  assert.match(html, /AUTHORITATIVE STRUCTURED LOOKUP/);
  assert.match(html, /RANKED DISCOVERY · SUGGESTIONS ONLY/);
  assert.match(html, /authoritative for the exact owner-accepted assertion BHG recorded for one effective date/);
  assert.match(html, /Find source passages/);
  assert.doesNotMatch(html, /selected assertion from discovery/i);
  assert.equal(exactAssertionLookupURL(exactQuery), "/api/v1/context/assertions/assertion-synthetic-4?effective_date=2026-11-03");
  assert.equal(exactAssertionLookupURL({ ...exactQuery, includeQuote: true }), "/api/v1/context/assertions/assertion-synthetic-4?effective_date=2026-11-03&include_quote=true");
});

test("exact lookup uses one exact ID/date and validates the returned source span", async () => {
  await loadComponent();
  const requests = [];
  const outcome = await submitExactAssertionLookup(exactQuery, async (url, options) => {
    requests.push({ url, options });
    return new Response(JSON.stringify(exactResult()), { status: 200, headers: { "Content-Type": "application/json" } });
  });

  assert.equal(outcome.status, "ready");
  assert.equal(requests.length, 1);
  assert.equal(requests[0].url, exactAssertionLookupURL(exactQuery));
  assert.equal(requests[0].options.method, "GET");
  assert.equal(requests[0].options.credentials, "same-origin");
  assert.equal(requests[0].options.cache, "no-store");
  assert.equal(exactAssertionLookupResponseMatches(exactResult(), exactQuery), true);
  const exactHTML = renderToStaticMarkup(createElement(ExactAssertionResult, { result: exactResult(), currentQuery: exactQuery }));
  assert.match(exactHTML, /Exact evidence span/);
  assert.match(exactHTML, /UTF-8 bytes 210–258/);
  assert.match(exactHTML, /quote is hidden/);
  const mismatch = exactResult({ effective_date: "2026-11-04" });
  assert.equal(exactAssertionLookupResponseMatches(mismatch, exactQuery), false);
});

test("rendered exact result disappears when the reviewed assertion, date, or quote scope changes", async () => {
  await loadComponent();
  for (const [label, currentQuery] of [
    ["assertion", { ...exactQuery, assertionID: "assertion-synthetic-5" }],
    ["effective date", { ...exactQuery, effectiveDate: "2026-11-04" }],
    ["quote scope", { ...exactQuery, includeQuote: true }],
  ]) {
    const html = renderToStaticMarkup(createElement(ExactAssertionResult, { result: exactResult(), currentQuery }));
    assert.doesNotMatch(html, /USD 400|source-synthetic-3|synthetic-agreement\.txt/, label);
    assert.match(html, /fresh exact lookup/, label);
  }
});

test("an exact lookup result arriving after its selection changes is discarded", async () => {
  await loadComponent();
  let finish;
  let current = true;
  const requests = [];
  const pending = submitExactAssertionLookup(exactQuery, (url, options) => {
    requests.push({ url, method: options.method });
    return new Promise((resolve) => { finish = resolve; });
  }, () => current);
  current = false;
  finish(new Response(JSON.stringify(exactResult()), { status: 200 }));
  assert.equal(await pending, null);
  assert.deepEqual(requests, [{ url: exactAssertionLookupURL(exactQuery), method: "GET" }]);
});

test("exact lookup exposes unresolved conflict and never falls back to ranked discovery", async () => {
  await loadComponent();
  const outcome = await submitExactAssertionLookup(exactQuery, async () => new Response(JSON.stringify({ error: "assertion has an unresolved conflict on the effective date" }), { status: 409 }));

  assert.equal(outcome.status, "conflict");
  assert.match(outcome.message, /did not choose a value/);
  const conflictHTML = renderToStaticMarkup(createElement(ExactLookupFailureNotice, { outcome }));
  assert.match(conflictHTML, /Conflicting current assertions exist/);
  assert.match(conflictHTML, /review the exact assertions and source spans/);
  assert.equal(exactLookupFailure(409, "assertion is not current on the effective date").status, "blocked");
});

test("ranked discovery shows a tied suggestion state with only exact lexical spans", async () => {
  await loadComponent();
  const requests = [];
  const outcome = await submitRankedContextDiscovery("monthly cap", async (query, limit) => {
    requests.push({ query, limit });
    return discoveryResult();
  });

  assert.equal(outcome.status, "ready");
  assert.equal(requests.length, 1);
  assert.deepEqual(requests[0], { query: "monthly cap", limit: 10 });
  assert.equal(outcome.result.authority, "discovery_only");
  assert.equal(outcome.result.ambiguous_top_rank, true);
  const html = renderToStaticMarkup(createElement(ContextDiscoveryResultView, { result: outcome.result }));
  assert.match(html, /Top rank is tied · review candidates/);
  assert.match(html, /bytes 20–27/);
  assert.match(html, /bytes 28–31/);
  assert.match(html, /not resolve an assertion or conflict/);
  assert.match(html, /not extracted and were not searched/);
  assert.doesNotMatch(html, /full synthetic source body/);
});

test("discovery rejects malformed claims, invalid spans, and oversized scans", async () => {
  await loadComponent();
  const malformed = await submitRankedContextDiscovery("monthly cap", async () => ({ ...discoveryResult(), authority: "authoritative" }));
  assert.equal(malformed.status, "blocked");

  const invalidSpan = discoveryResult();
  invalidSpan.candidates[0].spans[0].end_byte = 26;
  const invalid = await submitRankedContextDiscovery("monthly cap", async () => invalidSpan);
  assert.equal(invalid.status, "blocked");

  const hiddenAmbiguity = discoveryResult();
  hiddenAmbiguity.ambiguous_top_rank = false;
  const ambiguous = await submitRankedContextDiscovery("monthly cap", async () => hiddenAmbiguity);
  assert.equal(ambiguous.status, "blocked");

  const unavailable = await submitRankedContextDiscovery("monthly cap");
  assert.equal(unavailable.status, "unavailable");
  assert.match(unavailable.message, /Live evidence sources are not searched/);

  const failedFixture = await submitRankedContextDiscovery("monthly cap", async () => { throw new Error("synthetic fixture error"); });
  assert.equal(failedFixture.status, "error");
  assert.match(failedFixture.message, /No live source was searched/);
});
