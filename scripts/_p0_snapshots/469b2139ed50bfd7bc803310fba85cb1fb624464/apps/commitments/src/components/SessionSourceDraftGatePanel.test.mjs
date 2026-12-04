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
  panelModule = await vite.ssrLoadModule("/src/components/SessionSourceDraftGatePanel.tsx");
});

after(async () => {
  await vite?.close();
});

function source(state = "pending") {
  return {
    id: "src-session-synthetic-01",
    filename: "synthetic-scope-packet.txt",
    content_type: "text/plain",
    byte_length: 118,
    sha256: "a".repeat(64),
    created_at: "2026-11-06T12:00:00Z",
    extraction_state: state,
    counterparty_hint: "Synthetic Client",
    project_id: "project-alpha",
    agreement_id: "agreement-alpha",
    accepted_assertions: [{ assertion_id: "ast-session-01", version: 1 }],
  };
}

const accepted = {
  assertion_id: "ast-session-01",
  version: 1,
  project_id: "project-alpha",
  agreement_id: "agreement-alpha",
  owner_validation: "accepted_by_owner",
};

const draftRequest = {
  invoice_date: "2026-11-06",
  currency_code: "USD",
  invoicer_given_name: "Synthetic",
  invoicer_surname: "Sender",
  invoicer_business_name: "Synthetic BHG",
  invoicer_email: "sender@example.invalid",
  recipient_given_name: "Synthetic",
  recipient_surname: "Client",
  recipient_email: "client@example.invalid",
  memo: "Synthetic draft review",
  items: [{ name: "Synthetic service", description: "Synthetic work", quantity: 1, unit_amount: "75.00", evidence: [{ assertion_id: "ast-session-01", version: 1 }], support_reviewed: true }],
  evidence: [{ assertion_id: "ast-session-01", version: 1 }],
};

function importedReply(extractionState = "pending") {
  return {
    source: {
      source_id: "src-session-synthetic-01",
      filename: "synthetic-scope-packet.txt",
      extraction_state: extractionState,
      session_imported: true,
    },
    assertion_versions_linked: 1,
    assertion_evidence_sha256: "c".repeat(64),
  };
}

function previewReply(extractionState = "pending", operationID = "op_synthetic_01") {
  return {
    preview: { candidate_operation_id: operationID, payload_sha256: "d".repeat(64) },
    source_frontier_status: "checked",
    blocking_sources: [{ source_id: "src-session-synthetic-01", extraction_state: extractionState }],
    can_approve: false,
  };
}

function classificationReply(extractionState = "pending") {
  return {
    source: {
      source_id: "src-session-synthetic-01",
      extraction_state: extractionState,
      project_id: "project-alpha",
      agreement_id: "agreement-alpha",
      classification_version: 1,
      session_imported: true,
    },
    scope_proof: {
      basis: "current_owner_accepted_assertion_scope",
      assertion_id: "ast-session-01",
      assertion_version: 1,
      assertion_sha256: "b".repeat(64),
      project_id: "project-alpha",
      agreement_id: "agreement-alpha",
      evidence_source_id: "src-session-synthetic-01",
      evidence_source_sha256: "a".repeat(64),
      evidence_span_id: "span-session-01",
      checked_at: "2026-11-06T12:00:00Z",
      proof_sha256: "e".repeat(64),
    },
  };
}

function response(body, status = 200) {
  return { ok: status >= 200 && status < 300, status, json: async () => body };
}

test("import request preserves exact source metadata but classification body cannot supply scope IDs", () => {
  const builtImport = panelModule.buildSessionSourceImportRequest(source(), true);
  assert.equal(panelModule.SESSION_SOURCE_IMPORT_ROUTE, "/api/v1/execution/source-frontier/import-unscoped");
  assert.equal(builtImport.source_id, "src-session-synthetic-01");
  assert.equal(builtImport.expected_project_id, "project-alpha");
  assert.equal(builtImport.expected_agreement_id, "agreement-alpha");
  assert.equal(builtImport.extraction_state, "pending");
  assert.deepEqual(builtImport.expected_accepted_assertions, [{ assertion_id: "ast-session-01", version: 1 }]);
  assert.equal("content" in builtImport, false);
  assert.throws(() => panelModule.buildSessionSourceImportRequest(source(), false), /Confirm that this exact synthetic source/);

  const builtScope = panelModule.buildVerifiedScopeClassificationRequest(accepted, true);
  assert.deepEqual(builtScope, {
    assertion_id: "ast-session-01",
    assertion_version: 1,
    confirm_exact_assertion_scope: true,
  });
  assert.equal("project_id" in builtScope, false);
  assert.equal("agreement_id" in builtScope, false);
  assert.throws(() => panelModule.buildVerifiedScopeClassificationRequest({ ...accepted, owner_validation: "proposed" }, true), /owner-accepted assertion/);
});

test("pending source import narrows only from proof and re-previews the identical blocked operation", async () => {
  const calls = [];
  const replies = [
    importedReply("pending"),
    previewReply("pending"),
    classificationReply("pending"),
    previewReply("pending"),
  ];
  const fetcher = async (path, init) => {
    calls.push({ path, init, body: JSON.parse(init.body) });
    return response(replies.shift());
  };
  const sessionSource = source("pending");
  const imported = await panelModule.importSessionSourceForDraft(sessionSource, true, fetcher);
  assert.equal(imported.source_id, sessionSource.id);
  assert.equal(calls[0].path, panelModule.SESSION_SOURCE_IMPORT_ROUTE);
  assert.equal(calls[0].body.expected_project_id, "project-alpha");

  const before = await panelModule.previewSameDraft(draftRequest, undefined, sessionSource, fetcher);
  const operationID = before.preview.candidate_operation_id;
  assert.equal(operationID, "op_synthetic_01");
  assert.deepEqual(before.blocking_sources, [{ source_id: sessionSource.id, extraction_state: "pending" }]);

  const result = await panelModule.classifyScopeAndPreviewSameDraft(sessionSource, accepted, true, draftRequest, operationID, fetcher);
  assert.equal(result.classification.scope_proof.project_id, "project-alpha");
  assert.equal(result.preview.preview.candidate_operation_id, operationID);
  assert.deepEqual(result.preview.blocking_sources, [{ source_id: sessionSource.id, extraction_state: "pending" }]);
  assert.equal(result.preview.can_approve, false);
  assert.equal(calls[2].path, panelModule.VERIFIED_SCOPE_CLASSIFICATION_ROUTE(sessionSource.id));
  assert.deepEqual(calls[2].body, {
    assertion_id: "ast-session-01", assertion_version: 1, confirm_exact_assertion_scope: true,
  });
  assert.equal(calls[3].body.operation_id, operationID);
  assert.equal(calls.length, 4);
});

test("failed extraction remains failed after proof-backed classification", async () => {
  const calls = [];
  const replies = [classificationReply("failed"), previewReply("failed")];
  const fetcher = async (path, init) => {
    calls.push({ path, body: JSON.parse(init.body) });
    return response(replies.shift());
  };
  const sessionSource = source("failed");
  const result = await panelModule.classifyScopeAndPreviewSameDraft(sessionSource, accepted, true, draftRequest, "op_synthetic_01", fetcher);
  assert.equal(result.classification.source.extraction_state, "failed");
  assert.equal(result.preview.blocking_sources[0].extraction_state, "failed");
  assert.equal(result.preview.can_approve, false);
  assert.equal(calls.length, 2);
});

test("malformed or mismatched proof and uncertain responses fail closed without automatic retry", async () => {
  let calls = 0;
  await assert.rejects(panelModule.classifyScopeAndPreviewSameDraft(source(), accepted, true, draftRequest, "op_synthetic_01", async () => {
    calls += 1;
    return response({ source: { source_id: "other-source" }, scope_proof: {} });
  }), /UNKNOWN/);
  assert.equal(calls, 1);

  calls = 0;
  await assert.rejects(panelModule.importSessionSourceForDraft(source(), true, async () => {
    calls += 1;
    return response({ error: "temporarily unavailable" }, 503);
  }), /UNKNOWN/);
  assert.equal(calls, 1);
});

test("panel explains unscoped import and exposes no extraction, approval, reservation, or provider-write action", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default, {
    source: source("pending"), acceptedScopeAssertions: [accepted], draftRequest,
  }));
  assert.match(html, /source scope left blank/);
  assert.match(html, /Owner-entered source tags do not narrow blockers/);
  assert.match(html, /pending/i);
  assert.match(html, /Copy source and preview this draft/);
  assert.match(html, /Use an exact current accepted assertion to identify scope/);
  assert.match(html, /I confirm this pending\/failed source belongs to the selected assertion&#x27;s exact project\/agreement scope/);
  assert.match(html, /Record proven scope and re-preview same draft/);
  assert.match(html, /No extraction state change, reservation, approval, PayPal request, or provider write occurs here/);
  assert.doesNotMatch(html, />\s*(Mark extracted|Approve|Reserve|Send|Dispatch)\s*</);
});
