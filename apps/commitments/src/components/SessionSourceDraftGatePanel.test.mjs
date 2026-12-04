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

function mountedGate(props) {
  const slots = [];
  let cursor = 0;
  let pendingEffects = [];
  const sameDependencies = (left, right) => Array.isArray(left) && Array.isArray(right) &&
    left.length === right.length && left.every((value, index) => Object.is(value, right[index]));
  const hooks = {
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
    useEffect(effect, dependencies) {
      const index = cursor++;
      if (!slots[index] || !sameDependencies(slots[index].dependencies, dependencies)) {
        slots[index] = { dependencies };
        pendingEffects.push(effect);
      }
    },
    useLayoutEffect(effect, dependencies) { hooks.useEffect(effect, dependencies); },
  };
  function render() {
    cursor = 0;
    const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
    const prior = internals.H;
    let element;
    try { internals.H = hooks; element = panelModule.SessionSourceDraftGatePanel(props); }
    finally { internals.H = prior; }
    return { element, html: renderToStaticMarkup(element) };
  }
  async function settle() {
    for (let turn = 0; turn < 5; turn += 1) {
      render();
      const effects = pendingEffects;
      pendingEffects = [];
      for (const effect of effects) effect();
      for (let tick = 0; tick < 8; tick += 1) await new Promise((done) => setImmediate(done));
    }
    return render();
  }
  return { render, settle };
}

function findElement(node, match) {
  if (Array.isArray(node)) return node.map((child) => findElement(child, match)).find(Boolean);
  if (!React.isValidElement(node)) return undefined;
  if (match(node)) return node;
  return findElement(node.props.children, match);
}

function findElements(node, match) {
  if (Array.isArray(node)) return node.flatMap((child) => findElements(child, match));
  if (!React.isValidElement(node)) return [];
  return [...(match(node) ? [node] : []), ...findElements(node.props.children, match)];
}

test("mounted source-to-scope review admits one local request per rapid double click", async () => {
  const routes = [];
  const previewed = [];
  const priorFetch = globalThis.fetch;
  globalThis.fetch = async (path, init = {}) => {
    routes.push({ path, method: init.method, body: JSON.parse(init.body) });
    if (path === panelModule.SESSION_SOURCE_IMPORT_ROUTE) return response(importedReply());
    if (path === panelModule.SAME_DRAFT_PREVIEW_ROUTE) return response(previewReply());
    if (path === panelModule.VERIFIED_SCOPE_CLASSIFICATION_ROUTE(source().id)) return response(classificationReply());
    throw new Error("unexpected synthetic request");
  };
  try {
    const host = mountedGate({ source: source(), acceptedScopeAssertions: [accepted], draftRequest,
      onPreviewOperation: (id) => previewed.push(id) });
    let shown = await host.settle();
    const checkboxes = () => findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox");
    const button = (label) => findElement(shown.element, (node) => node.type === "button" && node.props.children === label);
    checkboxes()[0].props.onChange({ target: { checked: true } });
    shown = host.render();
    const importButton = button("Copy source and preview this draft");
    importButton.props.onClick();
    importButton.props.onClick();
    assert.equal(routes.filter((call) => call.path === panelModule.SESSION_SOURCE_IMPORT_ROUTE).length, 1,
      "the second captured click must not copy the same source again before rerender");
    shown = await host.settle();
    assert.match(shown.html, /This operation remains blocked by this pending source/);
    assert.match(shown.html, /op_synthetic_01/);

    const assertionSelect = findElement(shown.element, (node) => node.type === "select");
    assertionSelect.props.onChange({ target: { value: "ast-session-01:1" } });
    shown = host.render();
    checkboxes()[1].props.onChange({ target: { checked: true } });
    shown = host.render();
    const classifyButton = button("Record proven scope and re-preview same draft");
    classifyButton.props.onClick();
    classifyButton.props.onClick();
    assert.equal(routes.filter((call) => call.path === panelModule.VERIFIED_SCOPE_CLASSIFICATION_ROUTE(source().id)).length, 1,
      "the second captured click must not create a second scope event before rerender");
    shown = await host.settle();
    assert.match(shown.html, /Scope recorded from assertion/);
    assert.match(shown.html, /This operation remains blocked by this pending source/);
    assert.deepEqual(routes.map(({ path }) => path), [
      panelModule.SESSION_SOURCE_IMPORT_ROUTE, panelModule.SAME_DRAFT_PREVIEW_ROUTE,
      panelModule.VERIFIED_SCOPE_CLASSIFICATION_ROUTE(source().id), panelModule.SAME_DRAFT_PREVIEW_ROUTE,
    ]);
    assert.equal(routes[3].body.operation_id, "op_synthetic_01");
    assert.deepEqual(previewed, ["op_synthetic_01", "op_synthetic_01"]);
    assert.ok(routes.every(({ path }) => !/\/approve|\/reserve|\/dispatch|\/paypal|\/send|\/payment/.test(path)));
  } finally {
    globalThis.fetch = priorFetch;
  }
});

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

test("same-draft refresh that detects stale source scope returns UNKNOWN without retry", async () => {
  const calls = [];
  const fetcher = async (path, init) => {
    calls.push({ path, body: JSON.parse(init.body) });
    if (calls.length === 1) return response(classificationReply("pending"));
    return response({ error: "the source-scope proof became stale; source remains unscoped" }, 409);
  };
  const operationID = "op_synthetic_01";
  await assert.rejects(
    panelModule.classifyScopeAndPreviewSameDraft(source("pending"), accepted, true, draftRequest, operationID, fetcher),
    /stale; source remains unscoped.*UNKNOWN/,
  );
  assert.equal(calls.length, 2, "classification and one same-operation preview are the only requests");
  assert.equal(calls[0].path, panelModule.VERIFIED_SCOPE_CLASSIFICATION_ROUTE("src-session-synthetic-01"));
  assert.deepEqual(calls[0].body, {
    assertion_id: "ast-session-01", assertion_version: 1, confirm_exact_assertion_scope: true,
  });
  assert.equal(calls[1].path, panelModule.SAME_DRAFT_PREVIEW_ROUTE);
  assert.equal(calls[1].body.operation_id, operationID, "stale-source refresh remains bound to the original draft operation");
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

test("source, accepted-assertion, or draft changes immediately hide the prior confirmation and preview snapshot", () => {
  const originalContext = panelModule.buildSessionSourceDraftGateContextKey(source(), [accepted], draftRequest);
  const previousState = {
    syntheticConfirmed: true,
    scopeConfirmed: true,
    selectedAssertionKey: "ast-session-01:1",
    busy: true,
    error: "Previous context failure.",
    imported: true,
    operationID: "op_synthetic_01",
    preview: previewReply("pending"),
    classification: classificationReply("pending"),
  };

  const changedSourceContext = panelModule.buildSessionSourceDraftGateContextKey(
    { ...source(), sha256: "f".repeat(64) },
    [accepted],
    draftRequest,
  );
  const changedAssertionContext = panelModule.buildSessionSourceDraftGateContextKey(
    source(),
    [{ ...accepted, version: 2 }],
    draftRequest,
  );
  const changedDraftContext = panelModule.buildSessionSourceDraftGateContextKey(
    source(),
    [accepted],
    { ...draftRequest, memo: "A different synthetic draft" },
  );

  for (const changedContext of [changedSourceContext, changedAssertionContext, changedDraftContext]) {
    assert.notEqual(changedContext, originalContext);
    const visible = panelModule.sessionSourceDraftGateViewStateForContext(originalContext, changedContext, previousState);
    assert.deepEqual(visible, panelModule.emptySessionSourceDraftGateViewState());
    assert.equal(visible.syntheticConfirmed, false);
    assert.equal(visible.scopeConfirmed, false);
    assert.equal(visible.imported, false);
    assert.equal(visible.operationID, "");
    assert.equal(visible.preview, null);
    assert.equal(visible.classification, null);
    assert.equal(visible.error, "");
    assert.equal(visible.busy, false);
  }

  assert.equal(
    panelModule.sessionSourceDraftGateViewStateForContext(originalContext, originalContext, previousState),
    previousState,
    "the exact unchanged context retains its current view state",
  );
});

test("inspectable provenance renders full source, accepted assertion-span, and same-draft bindings without quote text", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.SessionSourceDraftGateProvenance, {
    source: source(),
    operationID: "op_synthetic_01",
    preview: previewReply(),
    classification: classificationReply(),
  }));

  assert.match(html, /Inspect exact source, assertion, and draft binding/);
  assert.match(html, /src-session-synthetic-01/);
  assert.match(html, new RegExp(`<code>${"a".repeat(64)}</code>`));
  assert.match(html, /op_synthetic_01/);
  assert.match(html, new RegExp(`<code>${"d".repeat(64)}</code>`));
  assert.match(html, /ast-session-01 v1/);
  assert.match(html, new RegExp(`<code>${"b".repeat(64)}</code>`));
  assert.match(html, /span-session-01/);
  assert.match(html, /current_owner_accepted_assertion_scope/);
  assert.match(html, new RegExp(`<code>${"e".repeat(64)}</code>`));
  assert.match(html, /The source passage itself is not repeated here/);
  assert.doesNotMatch(html, /synthetic contract excerpt|recipient@example\.test/i);
});
