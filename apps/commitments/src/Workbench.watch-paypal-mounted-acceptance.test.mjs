import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { PassThrough } from "node:stream";
import { after, before, test } from "node:test";
import React from "react";
import { renderToPipeableStream, renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let workbench;
let watchRegistry;
let reconciliation;
let resultReview;
let accountBinding;
let previousWindow;
let previousDocument;

before(async () => {
  previousWindow = globalThis.window;
  previousDocument = globalThis.document;
  globalThis.window = {
    location: { pathname: "/workbench", search: "", hash: "", href: "http://127.0.0.1:5173/workbench" },
    history: { state: null, replaceState() {} },
    setInterval() { return 1; }, clearInterval() {}, setTimeout() { return 1; }, clearTimeout() {},
    atob: globalThis.atob, btoa: globalThis.btoa,
  };
  globalThis.document = {
    visibilityState: "visible", body: { style: { overflow: "" } },
    getElementById() { return null; }, addEventListener() {}, removeEventListener() {},
  };
  vite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  workbench = await vite.ssrLoadModule("/src/Workbench.tsx");
  watchRegistry = await vite.ssrLoadModule("/src/components/WatchSessionRegistryPanel.tsx");
  reconciliation = await vite.ssrLoadModule("/src/components/PayPalDraftReconciliationPanel.tsx");
  resultReview = await vite.ssrLoadModule("/src/components/VerifiedResultReviewPanel.tsx");
  accountBinding = await vite.ssrLoadModule("/src/components/VerifiedResultAccountBindingPanel.tsx");
});

after(async () => {
  await vite?.close();
  if (previousWindow === undefined) delete globalThis.window;
  else globalThis.window = previousWindow;
  if (previousDocument === undefined) delete globalThis.document;
  else globalThis.document = previousDocument;
});

const sha256 = (value) => createHash("sha256").update(value).digest("hex");
const sourceQuote = "[SYNTHETIC] Northstar Demo Services approved 4 hours at USD 100 per hour, for a total of USD 400.";
const amendmentQuote = "[SYNTHETIC AMENDMENT] Northstar Demo Services changes the rate to USD 90 per hour for the same 4 hours, for a total of USD 360.";
const sourceID = "src_synthetic_mounted_rate";
const amendmentID = "src_synthetic_mounted_amendment";
const assertionID = "ast_synthetic_mounted_rate";
const operationID = `op_${"a".repeat(32)}`;
const receiptID = `rcp_${"b".repeat(32)}`;
const sourceSHA = sha256(sourceQuote);
const amendmentSHA = sha256(amendmentQuote);
const payloadSHA = "1".repeat(64);
const evidenceSHA = "2".repeat(64);
const receiptSHA = "3".repeat(64);
const accountReference = "acct-0123456789abcdef";
const savedAt = "2026-11-08T12:00:00Z";

const source = {
  id: sourceID, filename: "synthetic-agreement.txt", content_type: "text/plain; charset=utf-8",
  byte_length: Buffer.byteLength(sourceQuote), sha256: sourceSHA, created_at: savedAt,
  extraction_state: "extracted", project_id: "project-synthetic", agreement_id: "agreement-synthetic",
};
const amendedSource = {
  ...source, id: amendmentID, filename: "synthetic-amendment.txt",
  byte_length: Buffer.byteLength(amendmentQuote), sha256: amendmentSHA,
};
const assertion = {
  id: assertionID, version: 1, project_id: source.project_id, agreement_id: source.agreement_id,
  predicate: "Hourly rate and approved hours", value: "4 hours at USD 100 per hour; total USD 400", owner_validation: "accepted_by_owner",
  evidence_span_id: "spn_synthetic_mounted_rate", source_id: sourceID, source_sha256: sourceSHA,
  recorded_at: savedAt,
};
const overview = {
  api_contract_version: 38,
  evidence: { sources: [source, amendedSource], spans: [], assertions: [assertion], conflicts: [], history: [], source_lineage_events: [] },
  wakes: { events: [], agents: [], wake_requests: [], runtime: "local_review_only" },
  model_grants: [], security_boundary: { sensitive_authorization_available: true },
};
const comparison = {
  baseline: source, comparison: amendedSource, content_status: "changed",
  baseline_assertions: [{ assertion_id: assertionID, predicate: assertion.predicate,
    value: assertion.value, version: 1, quote: sourceQuote,
    quote_byte_length: Buffer.byteLength(sourceQuote), quote_status: "missing" }],
  total_baseline_assertions: 1, baseline_assertions_capped: false,
};
const selectionKey = JSON.stringify([sourceID, sourceSHA, amendmentID, amendmentSHA, "[]"]);
const impact = {
  baseline: { id: sourceID, sha256: sourceSHA }, comparison: { id: amendmentID, sha256: amendmentSHA },
  comparison_path: [sourceID, amendmentID], comparison_lineage_status: "declared",
  impact_basis: "changed snapshot digest and current owner-declared predecessor paths; this is a potential-impact list, not a semantic judgment",
  content_status: "changed", complete: true, blockers: [],
  lineage_verified: false, semantic_impact_assessed: false, source_text_included: false,
  provider_writes_enabled: false, proposal_only: true,
  coverage: { operation_scope: "synthetic_invoice_draft_operations_only",
    other_artifact_classes_included: false, recipient_lookback_included: false },
  affected_assertions: [{ assertion_id: assertionID, source_id: sourceID, source_sha256: sourceSHA,
    predicate: assertion.predicate, version: 1, path: [sourceID], quote_status: "missing",
    potentially_affected: true }],
  affected_operations: [{ operation_id: operationID, authorization_status: "approved", execution_status: "pending",
    evidence: [{ assertion_id: assertionID, assertion_version: 1, current_version: 1,
      current_version_match: true, current_source_match: true,
      source_id: sourceID, source_sha256: sourceSHA }] }],
  operation_reference_limit: 5000, selection_key: selectionKey,
};

function activity(authorization_status, execution_status, extra = {}) {
  return {
    operation_id: operationID, operation_type: "invoice.draft.create", environment: "sandbox",
    currency_code: "USD", currency_exponent: 2, total_minor: "40000",
    authorization_status, execution_status, synthetic_only_confirmed: true,
    payload_sha256: payloadSHA, created_at: savedAt, updated_at: savedAt, ...extra,
  };
}

const workbenchStateIndexes = (() => {
  const source = readFileSync(new URL("./Workbench.tsx", import.meta.url), "utf8");
  const start = source.indexOf("export default function Workbench() {");
  assert.notEqual(start, -1, "the Watch fixture resolves the ordinary Workbench component");
  const stateNames = [...source.slice(start).matchAll(
    /const\s+\[\s*([A-Za-z_$][\w$]*)\s*,\s*[A-Za-z_$][\w$]*\s*\]\s*=\s*useState(?:<[^\n]*>)?\s*\(/g,
  )].map((match) => match[1]);
  return new Map(stateNames.map((name, index) => [name, index]));
})();

function workbenchStateIndex(stateName) {
  const index = workbenchStateIndexes.get(stateName);
  assert.ok(index !== undefined, `Workbench state ${stateName} exists`);
  return index;
}

function workbenchStates(entries) {
  return new Map(entries.map(([name, value]) => [
    typeof name === "number" ? name : workbenchStateIndex(name), value,
  ]));
}

function makeHarness(initialStates) {
  const states = new Map(initialStates);
  const refs = new Map();
  async function render() {
    const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
    const prior = internals.H;
    let stateIndex = 0;
    let refIndex = 0;
    internals.H = {
      useState(initial) {
        const index = stateIndex++;
        if (!states.has(index)) states.set(index, typeof initial === "function" ? initial() : initial);
        return [states.get(index), (next) => states.set(index,
          typeof next === "function" ? next(states.get(index)) : next)];
      },
      useRef(initial) {
        const index = refIndex++;
        if (!refs.has(index)) refs.set(index, { current: initial });
        return refs.get(index);
      },
      useEffect() {}, useLayoutEffect() {}, useMemo(factory) { return factory(); },
      useCallback(callback) { return callback; }, useId() { return ":watch-paypal-acceptance:"; },
    };
    let element;
    try { element = workbench.default(); }
    finally { internals.H = prior; }
    const html = await new Promise((resolve, reject) => {
      const output = new PassThrough();
      let value = "";
      output.on("data", (part) => { value += part.toString(); });
      output.on("end", () => resolve(value));
      output.on("error", reject);
      const stream = renderToPipeableStream(element, {
        onAllReady() { stream.pipe(output); }, onError(error) { reject(error); },
      });
    });
    return { element, html };
  }
  return { render, get: (index) => states.get(index), set: (index, value) => states.set(index, value) };
}

function findElement(node, matches) {
  if (Array.isArray(node)) return node.map((child) => findElement(child, matches)).find(Boolean);
  if (!React.isValidElement(node)) return undefined;
  if (matches(node)) return node;
  return findElement(node.props.children, matches);
}

function makeInteractivePanel(component, props) {
  const slots = [];
  let cursor = 0;
  let pendingEffects = [];
  const sameDependencies = (left, right) => Array.isArray(left) && Array.isArray(right) &&
    left.length === right.length && left.every((value, index) => Object.is(value, right[index]));
  const hooks = {
    useState(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: typeof initial === "function" ? initial() : initial };
      return [slots[index].value, (next) => { slots[index].value = typeof next === "function" ? next(slots[index].value) : next; }];
    },
    useReducer(reducer, initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: initial };
      return [slots[index].value, (action) => { slots[index].value = reducer(slots[index].value, action); }];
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
    try { internals.H = hooks; element = component(props); }
    finally { internals.H = prior; }
    return { element, html: renderToStaticMarkup(element) };
  }
  async function settle() {
    for (let turn = 0; turn < 4; turn += 1) {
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

function json(value) {
  return new Response(JSON.stringify(value), { status: 200, headers: { "Content-Type": "application/json" } });
}

function savedResult() {
  return {
    operation_id: operationID, operation_type: "invoice.draft.create", environment: "sandbox",
    account_reference: accountReference, payload_sha256: payloadSHA, evidence_sha256: evidenceSHA,
    payload: {
      detail: { invoice_number: `BHG-${"a".repeat(20)}`, invoice_date: "2026-11-08", currency_code: "USD",
        payment_term: { term_type: "DUE_ON_RECEIPT" } },
      invoicer: { name: { given_name: "Synthetic", surname: "Sender" },
        email_address: "sender@example.test", business_name: "Synthetic Services" },
      primary_recipients: [{ billing_info: { name: { given_name: "Synthetic", surname: "Recipient" },
        email_address: "recipient@example.test" } }],
      items: [{ name: "Accessibility review", quantity: "4", unit_amount: { currency_code: "USD", value: "100.00" },
        unit_of_measure: "HOUR" }],
    },
    evidence: [{ assertion_id: assertionID, version: 1, project_id: source.project_id,
      agreement_id: source.agreement_id, predicate: assertion.predicate, value: assertion.value,
      source_id: sourceID, source_sha256: sourceSHA, span_start_byte: 0,
      span_end_byte: Buffer.byteLength(sourceQuote), quote: sourceQuote }],
    authorization_status: "consumed", execution_status: "verified", synthetic_only_confirmed: true,
    receipt_id: receiptID, receipt_sha256: receiptSHA, receipt_created_at: savedAt,
    receipt_chain_verified: true, provider_writes_enabled: false, historical_snapshot: true, read_only: true,
  };
}

test("normal Watch workspace mounts the synthetic repository review with unavailable controls closed", async () => {
  const mounted = await makeHarness(workbenchStates([
    ["activePanel", "watch"], ["overview", overview], ["overviewLoading", false],
  ])).render();
  assert.match(mounted.html, /Watch source review workspace/);
  assert.match(mounted.html, /Synthetic Watch repository review/);
  assert.match(mounted.html, /F19 - REPOSITORY CONTRACT/);
  assert.match(mounted.html, /Checking Watch repository qualification/);
  assert.match(mounted.html, /synthetic repository contract, not qualified durable Watch storage/);
  assert.match(mounted.html, /Source bytes remain session-only/);
  assert.match(mounted.html, /synthetic-agreement\.txt/);
  assert.match(mounted.html, /Pin baseline version<\/button>/);
  assert.match(mounted.html, /type="submit" disabled=""[^>]*>Pin baseline version/);
  assert.doesNotMatch(mounted.html, /<button[^>]*>[^<]*(?:Dispatch|Send invoice|Record payment)<\/button>/i);
});

test("mounted model onboarding distinguishes an installed unqualified local model from a missing hosted route", async () => {
  const model = {
    name: "qwen3.5:9b-q4_K_M", digest: "a".repeat(64), size_bytes: 6_550_000_000,
    parameter_size: "9B", quantization: "Q4_K_M", proposal_qualification_status: "unqualified",
  };
  const installed = await makeHarness(workbenchStates([
    ["activePanel", "models"], ["overview", overview], ["overviewLoading", false],
    ["modelCatalog", {
      runtime: "ollama-local", available: true, scanned_at: savedAt, models: [model],
      onboarding_states: [
        { provider_id: "ollama", route_kind: "local", state: "installed_unqualified",
          model_name: model.name, model_digest: model.digest, reason_code: "model_unqualified" },
        { provider_id: "hosted", route_kind: "hosted", state: "provider_missing", reason_code: "adapter_missing" },
      ],
    }],
    ["modelCatalogLoadState", "available"],
    ["selectedModelKey", `${model.name}|${model.digest}`],
  ])).render();
  assert.match(installed.html, /Local Ollama · <!-- -->Installed · not qualified/);
  assert.match(installed.html, /exact installed model has no current service-owned qualification; source analysis stays blocked/);
  assert.match(installed.html, /Hosted models · <!-- -->Provider missing/);
  assert.match(installed.html, /No provider adapter is configured for this route\. No source is sent\./);

  const empty = await makeHarness(workbenchStates([
    ["activePanel", "models"], ["overview", overview], ["overviewLoading", false],
    ["modelCatalog", {
      runtime: "ollama-local", available: true, scanned_at: savedAt, models: [],
      onboarding_states: [
        { provider_id: "ollama", route_kind: "local", state: "no_model" },
        { provider_id: "hosted", route_kind: "hosted", state: "provider_missing", reason_code: "adapter_missing" },
      ],
    }],
    ["modelCatalogLoadState", "available"],
  ])).render();
  assert.match(empty.html, /Local Ollama · <!-- -->No model/);
  assert.match(empty.html, /Hosted models · <!-- -->Provider missing/);
});

test("normal Evidence workspace exposes the exact synthetic USD 400 agreement and USD 360 amendment", async () => {
  const mounted = await makeHarness(workbenchStates([
    ["activePanel", "evidence"], ["overview", overview], ["overviewLoading", false],
  ])).render();
  assert.match(mounted.html, /Northstar V1 synthetic contractor agreement/);
  assert.match(mounted.html, /Load Northstar V1 · USD 400/);
  assert.match(mounted.html, /Load Northstar V2 amendment · USD 360/);
  assert.match(mounted.html, /\[SYNTHETIC\] Northstar Demo Services approved 4 hours at USD 100 per hour, for a total of USD 400\./);
  assert.match(mounted.html, /\[SYNTHETIC AMENDMENT\] Northstar Demo Services changes the rate to USD 90 per hour for the same 4 hours, for a total of USD 360\./);
  assert.match(mounted.html, /no model grant, inference, assertion, PayPal link, or approval/);
});

test("Watch comparison opens its exact V2 source in normal Evidence review", async () => {
  const harness = makeHarness(workbenchStates([
    ["activePanel", "watch"], ["overview", overview], ["overviewLoading", false],
    ["selectedSourceID", sourceID], ["comparisonSourceID", amendmentID],
    ["sourceComparison", comparison], ["sourceImpactPreview", null],
  ]));
  const mounted = await harness.render();
  const openEvidence = findElement(mounted.element, (node) => node.type === "button" &&
    renderToStaticMarkup(node).includes("Open exact comparison in Evidence"));
  assert.ok(openEvidence, "a changed comparison offers a direct route to its exact comparison source");
  openEvidence.props.onClick();
  const evidence = await harness.render();
  assert.equal(harness.get(workbenchStateIndex("activePanel")), "evidence");
  assert.equal(harness.get(workbenchStateIndex("selectedSourceID")), amendmentID,
    "the V2 comparison, rather than the prior source selection, opens in Evidence");
  assert.match(evidence.html, /Evidence and commitments/);
});

test("normal Watch workspace keeps prior-approval guidance mounted after an exact impact read fails", async () => {
  const mounted = await makeHarness(workbenchStates([
    ["activePanel", "watch"], ["overview", overview], ["overviewLoading", false],
    ["selectedSourceID", sourceID], ["comparisonSourceID", amendmentID],
    ["sourceComparison", comparison], ["sourceImpactPreview", null],
    ["sourceImpactBusy", false], ["sourceImpactError", "Synthetic impact HTTP 409; refresh this exact source pair."],
  ])).render();
  assert.match(mounted.html, /Synthetic impact HTTP 409/);
  assert.match(mounted.html, /Verify affected approval status/);
  assert.match(mounted.html, /Do not rely on any prior approval from this panel while impact readback is unavailable or incomplete/);
  assert.match(mounted.html, /Refresh the exact source-pair impact, then read current ledger approval status/);
  assert.match(mounted.html, /This notice does not revoke an approval/);
  assert.match(mounted.html, /<button type="button"[^>]*disabled=""[^>]*>Read approval status for listed operations<\/button>/);
  assert.doesNotMatch(mounted.html, /<button[^>]*>[^<]*(?:Dispatch|Send invoice|Record payment)<\/button>/i);
});

test("partial Watch impact and accepted amendment hand off only the stale draft to fresh review", async () => {
  const unrelatedID = `op_${"d".repeat(32)}`;
  const correctedID = `op_${"e".repeat(32)}`;
  const acceptedAmendment = { ...assertion, id: "ast_synthetic_mounted_successor", version: 2,
    source_id: amendmentID, source_sha256: amendmentSHA, value: "4 hours at USD 90 per hour; total USD 360",
    supersedes_assertion_id: assertionID, evidence_span_id: "spn_synthetic_mounted_successor" };
  const currentOverview = { ...overview, evidence: { ...overview.evidence,
    spans: [{ id: acceptedAmendment.evidence_span_id, source_id: amendmentID,
      start_byte: 0, end_byte: Buffer.byteLength(amendmentQuote), quote: amendmentQuote,
      created_at: savedAt }],
    assertions: [assertion, acceptedAmendment] } };
  const partialImpact = { ...impact, complete: false,
    blockers: ["The synthetic source-impact scan did not establish a complete operation set."] };
  const approvalCalls = [];
  const readApproval = (id, status) => workbench.readWorkbenchExactApprovalReadiness(id, {
    now: Date.parse("2026-11-08T12:05:00Z"),
    fetcher: async (route, init) => {
      approvalCalls.push({ route: String(route), method: init.method });
      assert.equal(String(route), `/api/v1/execution/operations/${id}/approval-readiness`);
      assert.equal(init.method, "GET");
      return json({ operation_id: id, account_reference: accountReference,
        status, current: status === "current", owner_proof_verified: true,
        approval_id: `apr_${(id === operationID ? "c" : "d").repeat(32)}`, approved_at: savedAt,
        expires_at: "2026-11-08T12:15:00Z",
        checked_at: "2026-11-08T12:04:00Z",
        blockers: status === "stale" ? ["Approved source evidence was superseded; this approval is stale."] : [],
        read_only: true, provider_writes_enabled: false });
    },
  });
  const stale = await readApproval(operationID, "stale");
  const unrelatedCurrent = await readApproval(unrelatedID, "current");
  const priorResult = savedResult();
  const correctedReview = {
    operation_id: correctedID, operation_type: "invoice.draft.create", environment: "sandbox",
    account_reference: accountReference, payload_sha256: "6".repeat(64), evidence_sha256: "7".repeat(64),
    payload: { ...priorResult.payload,
      detail: { ...priorResult.payload.detail, invoice_number: `BHG-${"e".repeat(20)}` },
      items: [{ ...priorResult.payload.items[0], name: "Accessibility review", quantity: "4",
        unit_amount: { currency_code: "USD", value: "90.00" } }] },
    evidence: [{ ...priorResult.evidence[0], assertion_id: acceptedAmendment.id, version: 2,
      value: acceptedAmendment.value, source_id: amendmentID, source_sha256: amendmentSHA,
      span_end_byte: Buffer.byteLength(amendmentQuote), quote: amendmentQuote }],
    policy_id: "p0_paypal_invoice_draft", policy_version: 1,
    authorization_status: "pending", execution_status: "draft", synthetic_only_confirmed: true,
    created_at: savedAt, approval_status: "not_created", can_approve: false,
    approval_blockers: ["Provider dispatch remains blocked by independent qualification gates."],
    dispatch_readiness: { operation: "invoice.draft.create", environment: "sandbox",
      provider_writes_enabled: false, trusted_evaluators_connected: false, gates: [] },
    provider_writes_enabled: false, read_only: true,
  };
  const correctedPreview = {
    preview: { candidate_operation_id: correctedID,
      candidate_invoice_number: correctedReview.payload.detail.invoice_number,
      account_reference: accountReference, environment: "sandbox", currency_code: "USD",
      currency_exponent: 2, total_minor: "36000", total_amount: "360.00",
      payload_sha256: correctedReview.payload_sha256, payload: correctedReview.payload,
      generated_at: savedAt, reserved: false, provider_contacted: false },
    evidence_sha256: correctedReview.evidence_sha256,
    execution_target: { location: "current_host", host_os: "windows", host_architecture: "amd64",
      status: "unqualified", owner_presence_required: true, required_capabilities: [],
      paired_device_approval: "unavailable", remote_execution: "unavailable" },
    evidence: [{ assertion_id: acceptedAmendment.id, version: acceptedAmendment.version,
      predicate: acceptedAmendment.predicate, value: acceptedAmendment.value,
      source_id: amendmentID, source_name: amendedSource.filename,
      source_sha256: amendmentSHA, quote: amendmentQuote }],
    line_support: [{ line_item_index: 0, item_name: "Accessibility review", owner_reviewed: true,
      evidence: [{ assertion_id: acceptedAmendment.id, value_marker_status: "markers_match" }] }],
    source_frontier_status: "checked", blocking_sources: [], can_approve: false, blockers: [],
  };
  const mounted = await makeHarness(workbenchStates([
    ["activePanel", "paypal"], ["overview", currentOverview], ["overviewLoading", false],
    ["selectedSourceID", sourceID], ["comparisonSourceID", amendmentID],
    ["sourceComparison", comparison], ["sourceImpactPreview", partialImpact],
    ["draftPreview", correctedPreview],
    ["executionDraftReviewByOperation", { [correctedID]: correctedReview }],
    ["exactActionApprovalReadinessByOperation", { [operationID]: stale, [unrelatedID]: unrelatedCurrent }],
    [workbenchStateIndex("executionActivity"), [activity("revoked", "blocked"),
      activity("approved", "pending", { operation_id: unrelatedID }),
      activity("pending", "draft", { operation_id: correctedID, total_minor: "36000", payload_sha256: correctedReview.payload_sha256 })]],
  ])).render();
  assert.match(mounted.html, /This impact list is incomplete; omitted operations may also need review/);
  assert.match(mounted.html, /authoritative readback marks this exact approval stale/);
  assert.match(mounted.html, /Prior approval revoked; operation blocked/);
  assert.match(mounted.html, /Approved source evidence was superseded/);
  assert.match(mounted.html, /href="#paypal-draft-form"[^>]*>Review a new exact draft from current evidence/);
  assert.match(mounted.html, /id="paypal-draft-form"/);
  assert.equal((mounted.html.match(/Review a new exact draft from current evidence/g) ?? []).length, 1);
  assert.match(mounted.html, /Current exact-action owner approval verified/);
  assert.match(mounted.html, new RegExp(unrelatedID));
  assert.equal((mounted.html.match(/authoritative readback marks this exact approval stale/g) ?? []).length, 1);
  assert.match(mounted.html, /This saved synthetic draft is pending exact owner review/);
  assert.match(mounted.html, /Exact draft review[\s\S]{0,50}not created/);
  assert.match(mounted.html, new RegExp(amendmentSHA));
  assert.ok(mounted.html.includes(amendmentQuote));
  assert.equal(correctedReview.payload.items[0].quantity, "4");
  assert.equal(correctedPreview.preview.total_amount, "360.00");
  assert.match(mounted.html, /no prior approval transfers to this operation/);
  const correctedEvidenceReview = findElement(mounted.element, (node) =>
    node.props.operationID === correctedID && Array.isArray(node.props.lineSupport));
  assert.ok(correctedEvidenceReview, "the normal Workbench mounts the corrected exact-evidence preview");
  const correctedEvidenceHTML = renderToStaticMarkup(correctedEvidenceReview);
  assert.match(correctedEvidenceHTML, /data-evidence-current="true" data-approval-blocked="true"/);
  assert.match(correctedEvidenceHTML, /No exact-action approval has been verified for this preview/);
  assert.ok(correctedEvidenceHTML.includes(amendmentQuote));
  assert.equal(correctedEvidenceHTML.includes(sourceQuote), false);
  assert.deepEqual(approvalCalls, [
    { route: `/api/v1/execution/operations/${operationID}/approval-readiness`, method: "GET" },
    { route: `/api/v1/execution/operations/${unrelatedID}/approval-readiness`, method: "GET" },
  ]);
  assert.doesNotMatch(mounted.html, /<button[^>]*>[^<]*(?:Dispatch|Send invoice|Record payment)<\/button>/i);
});

test("mounted Watch amendment hands a corrected exact draft to one fake DRAFT and read-only UNKNOWN receipt recovery", async () => {
  const correctedID = `op_${"e".repeat(32)}`;
  const correctedReceiptID = `rcp_${"f".repeat(32)}`;
  const correctedPayloadSHA = "6".repeat(64);
  const correctedEvidenceSHA = "7".repeat(64);
  const correctedReceiptSHA = "8".repeat(64);
  const watch = {
    id: "watch-synthetic-mounted", label: "Synthetic Northstar contractor", state: "active", revision: 2,
    current_version: 2, last_classification: "changed",
    versions: [
      { version_id: "ver-synthetic-1", number: 1, source_id: sourceID, sha256: sourceSHA,
        filename: source.filename, byte_length: source.byte_length, imported_at: savedAt, recorded_at: savedAt },
      { version_id: "ver-synthetic-2", number: 2, source_id: amendmentID, sha256: amendmentSHA,
        filename: amendedSource.filename, byte_length: amendedSource.byte_length, imported_at: savedAt, recorded_at: savedAt },
    ],
    created_at: savedAt, updated_at: savedAt, retention: "process_session_only",
    wake_status: "no_subscribers", queued_wake_count: 0,
  };
  const alert = renderToStaticMarkup(React.createElement(watchRegistry.WatchChangedVersionAlert, { watch }));
  assert.match(alert, /Latest recorded source change: v1 to v2 imported bytes differ/);
  assert.match(alert, /does not change evidence, hold an assertion, or invalidate approval/);

  const harness = makeHarness(workbenchStates([
    ["activePanel", "watch"], ["overview", overview], ["overviewLoading", false],
    ["selectedSourceID", sourceID], ["comparisonSourceID", amendmentID],
    ["sourceComparison", comparison], ["sourceImpactPreview", impact],
    [workbenchStateIndex("executionActivity"), [activity("approved", "pending")]],
    [workbenchStateIndex("executionReceiptVerification"), { verified: true, receipts_checked: 0, history_events_checked: 5,
      source_scope_classifications_checked: 0, synthetic_session_sources_checked: 1,
      source_extraction_events_checked: 0, terminal_attempts_without_receipts: 0, read_only: true }],
  ]));
  let mounted = await harness.render();
  assert.match(mounted.html, /Potential impact/);
  assert.match(mounted.html, /Exact impact evidence references/);
  assert.match(mounted.html, new RegExp(operationID.slice(0, 16)));
  assert.match(mounted.html, new RegExp(assertionID));
  assert.match(mounted.html, /source SHA-256/);
  const impactPanel = findElement(mounted.element, (node) =>
    node.props.impactPreview?.affected_operations?.[0]?.operation_id === operationID);
  assert.equal(impactPanel?.props.impactPreview, impact);
  assert.doesNotMatch(mounted.html, /<button[^>]*>[^<]*(?:Dispatch|Send invoice|Record payment)<\/button>/i);

  const previewReceipt = { preview: { candidate_operation_id: operationID, candidate_invoice_number: `BHG-${"a".repeat(20)}`,
    account_reference: accountReference, payload_sha256: payloadSHA }, evidence_sha256: evidenceSHA };
  const reservationReceipt = { operation_id: operationID, invoice_number: previewReceipt.preview.candidate_invoice_number,
    account_reference: accountReference, payload_sha256: payloadSHA, evidence_sha256: evidenceSHA,
    policy_id: "p0_paypal_invoice_draft", policy_version: 1, authorization_status: "pending",
    execution_status: "draft", synthetic_only_confirmed: true, reserved_at: savedAt,
    approval_created: false, provider_contacted: false };
  const ownerApproval = { operation_id: operationID, approval_id: `apr_${"c".repeat(32)}`,
    account_reference: accountReference, authorization_status: "approved", execution_status: "pending",
    created_at: savedAt, expires_at: "2026-11-08T12:15:00Z", provider_contacted: false,
    dispatch_readiness: { operation: "invoice.draft.create", environment: "sandbox",
      provider_writes_enabled: false, trusted_evaluators_connected: false, gates: [] } };
  assert.equal(workbench.verifySyntheticDraftReservationReceipt(reservationReceipt, previewReceipt).operation_id, operationID);
  assert.equal(workbench.verifySyntheticDraftApprovalReceipt(ownerApproval,
    { operation_id: operationID, account_reference: accountReference }).approval_id, ownerApproval.approval_id);
  harness.set(workbenchStateIndex("activePanel"), "paypal");
  mounted = await harness.render();
  assert.match(mounted.html, /Exact owner approval is saved locally/);
  assert.match(mounted.html, /provider dispatch remains disabled/);
  assert.match(mounted.html, /Watch found a potential source impact for this exact draft/);
  assert.doesNotMatch(mounted.html, /Review a new exact draft from current evidence/);

  // The accepted amendment is separate from the Watch alert. Its authoritative
  // readback, rather than the comparison, marks the old approval stale.
  const acceptedAmendment = { ...assertion, id: "ast_synthetic_mounted_successor", version: 2,
    source_id: amendmentID, source_sha256: amendmentSHA, value: "4 hours at USD 90 per hour; total USD 360",
    supersedes_assertion_id: assertionID, evidence_span_id: "spn_synthetic_mounted_successor" };
  harness.set(workbenchStateIndex("overview"), { ...overview, evidence: { ...overview.evidence,
    assertions: [assertion, acceptedAmendment] } });
  harness.set(workbenchStateIndex("executionActivity"), [activity("revoked", "blocked")]);
  const stale = await workbench.readWorkbenchExactApprovalReadiness(operationID, {
    now: Date.parse("2026-11-08T12:05:00Z"),
    fetcher: async (route, init) => {
      assert.equal(String(route), `/api/v1/execution/operations/${operationID}/approval-readiness`);
      assert.equal(init.method, "GET");
      return json({ operation_id: operationID, account_reference: accountReference,
        status: "stale", current: false,
        owner_proof_verified: true, approval_id: ownerApproval.approval_id,
        approved_at: savedAt, expires_at: ownerApproval.expires_at, checked_at: "2026-11-08T12:04:00Z",
        blockers: ["Approved source evidence was superseded; this approval is stale."],
        read_only: true, provider_writes_enabled: false });
    },
  });
  harness.set(workbenchStateIndex("exactActionApprovalReadinessByOperation"), { [operationID]: stale });
  mounted = await harness.render();
  assert.ok(mounted.html.includes("authoritative readback marks this exact approval stale"),
    "accepted amendment must show authoritative stale approval before corrected review");
  assert.match(mounted.html, /Approved source evidence was superseded/);
  assert.doesNotMatch(mounted.html, /<button[^>]*>Verify and approve this exact draft<\/button>/);

  const correctedResult = {
    ...savedResult(), operation_id: correctedID, payload_sha256: correctedPayloadSHA,
    evidence_sha256: correctedEvidenceSHA, receipt_id: correctedReceiptID,
    receipt_sha256: correctedReceiptSHA,
    payload: { ...savedResult().payload,
      detail: { ...savedResult().payload.detail, invoice_number: `BHG-${"e".repeat(20)}` },
      items: [{ ...savedResult().payload.items[0], name: "Accessibility review", quantity: "4",
        unit_amount: { currency_code: "USD", value: "90.00" } }] },
    evidence: [{ ...savedResult().evidence[0], assertion_id: acceptedAmendment.id,
      version: acceptedAmendment.version, value: acceptedAmendment.value,
      source_id: amendmentID, source_sha256: amendmentSHA,
      span_end_byte: Buffer.byteLength(amendmentQuote), quote: amendmentQuote }],
  };
  const correctedPreview = {
    preview: { candidate_operation_id: correctedID,
      candidate_invoice_number: correctedResult.payload.detail.invoice_number,
      account_reference: accountReference, payload_sha256: correctedPayloadSHA },
    evidence_sha256: correctedEvidenceSHA,
  };
  const correctedReservation = {
    ...reservationReceipt, operation_id: correctedID,
    invoice_number: correctedResult.payload.detail.invoice_number,
    payload_sha256: correctedPayloadSHA, evidence_sha256: correctedEvidenceSHA,
  };
  assert.equal(workbench.verifySyntheticDraftReservationReceipt(correctedReservation, correctedPreview).operation_id, correctedID);
  harness.set(workbenchStateIndex("executionDraftReviewByOperation"), { [correctedID]: {
    operation_id: correctedID, operation_type: "invoice.draft.create", environment: "sandbox",
    account_reference: accountReference, payload_sha256: correctedPayloadSHA,
    evidence_sha256: correctedEvidenceSHA, payload: correctedResult.payload,
    evidence: correctedResult.evidence, policy_id: "p0_paypal_invoice_draft", policy_version: 1,
    authorization_status: "pending", execution_status: "draft", synthetic_only_confirmed: true,
    created_at: savedAt, approval_status: "not_created", can_approve: false,
    approval_blockers: ["Provider dispatch remains blocked by independent qualification gates."],
    dispatch_readiness: ownerApproval.dispatch_readiness, provider_writes_enabled: false, read_only: true,
  } });
  harness.set(workbenchStateIndex("executionActivity"), [activity("revoked", "blocked"),
    activity("pending", "draft", { operation_id: correctedID, total_minor: "36000", payload_sha256: correctedPayloadSHA })]);
  mounted = await harness.render();
  assert.ok(mounted.html.includes("authoritative readback marks this exact approval stale"),
    "corrected draft review must retain the old operation's stale approval");
  assert.match(mounted.html, /This saved synthetic draft is pending exact owner review/);
  assert.match(mounted.html, /no prior approval transfers to this operation/);
  assert.ok(mounted.html.includes(amendmentQuote));
  // The tagged execution test exercises the real ledger and fake adapter.
  // Here the isolated fake accepts exactly the reviewed DRAFT but loses its
  // create response; the normal mounted UI receives only UNKNOWN activity.
  const provider = { createCalls: 0, searchCalls: 0, readbackCalls: 0, draft: null,
    create(review) {
      this.createCalls += 1;
      assert.equal(this.createCalls, 1);
      assert.equal(review.operation_id, correctedID);
      assert.equal(review.account_reference, accountReference);
      assert.equal(review.payload_sha256, correctedPayloadSHA);
      assert.equal(review.evidence_sha256, correctedEvidenceSHA);
      this.draft = {
        id: "INV2-SYNTHETIC-CORRECTED", status: "DRAFT",
        detail: { invoice_number: `BHG-${"e".repeat(20)}`, invoice_date: "2026-11-08", currency_code: "USD" },
        invoicer: { email_address: "sender@example.test" },
        primary_recipients: [{ billing_info: { email_address: "recipient@example.test" } }],
        items: [{ name: "Accessibility review", quantity: "4", unit_amount: { currency_code: "USD", value: "90.00" } }],
        amount: { currency_code: "USD", value: "360.00" },
      };
      throw new Error("synthetic create response lost");
    },
    search() { this.searchCalls += 1; return [this.draft]; },
    readback() { this.readbackCalls += 1; return this.draft; },
  };
  const createAfterExactApproval = (receipt) => {
    workbench.verifySyntheticDraftApprovalReceipt(receipt,
      { operation_id: correctedID, account_reference: accountReference });
    provider.create(correctedResult);
  };
  assert.throws(() => createAfterExactApproval(ownerApproval), /durable exact approval/,
    "the pre-amendment approval receipt cannot authorize the corrected operation");
  assert.equal(provider.createCalls, 0, "old approval denial must precede fake adapter entry");
  const correctedApproval = { ...ownerApproval, operation_id: correctedID,
    approval_id: `apr_${"e".repeat(32)}` };
  assert.equal(workbench.verifySyntheticDraftApprovalReceipt(correctedApproval,
    { operation_id: correctedID, account_reference: accountReference }).approval_id, correctedApproval.approval_id);
  assert.throws(() => createAfterExactApproval(correctedApproval), /response lost/);
  harness.set(workbenchStateIndex("executionActivity"), [activity("revoked", "blocked"),
    activity("consumed", "unknown", { operation_id: correctedID, total_minor: "36000", payload_sha256: correctedPayloadSHA,
      attempt_status: "unknown" })]);
  mounted = await harness.render();
  assert.match(mounted.html, /Do not create another draft/);
  assert.equal(provider.createCalls, 1);
  // Discard the selected Watch pair, preview, approval readback, and every
  // other session UI state. Reopen from saved evidence and UNKNOWN activity fixtures.
  const reloaded = makeHarness(workbenchStates([
    ["activePanel", "paypal"], ["overview", { ...overview, evidence: { ...overview.evidence,
      assertions: [assertion, acceptedAmendment] } }], ["overviewLoading", false],
    [workbenchStateIndex("executionActivity"), [activity("revoked", "blocked"),
      activity("consumed", "unknown", { operation_id: correctedID, total_minor: "36000",
        payload_sha256: correctedPayloadSHA, attempt_status: "unknown" })]],
  ]));
  mounted = await reloaded.render();
  assert.match(mounted.html, /UNKNOWN: do not retry/);
  assert.match(mounted.html, new RegExp(correctedID));
  assert.doesNotMatch(mounted.html, /Watch found a potential source impact for this exact draft/);
  assert.doesNotMatch(mounted.html, /Saved to local review ledger/);
  assert.equal(mounted.html.includes(amendmentQuote), false,
    "the cold UI does not reuse a preview or reveal the earlier session passage");
  const recoveryPanel = findElement(mounted.element, (node) =>
    node.props.operation?.operation_id === correctedID && node.props.operation?.execution_status === "unknown" &&
    typeof node.props.onReconciled === "function");
  assert.ok(recoveryPanel, "normal Workbench mounts exact UNKNOWN recovery consumer");

  const calls = [];
  const priorFetch = globalThis.fetch;
  const verifiedActivity = activity("consumed", "verified", { operation_id: correctedID, total_minor: "36000",
    payload_sha256: correctedPayloadSHA, receipt_id: correctedReceiptID, receipt_sha256: correctedReceiptSHA });
  const verifiedHistory = { verified: true, receipts_checked: 1, history_events_checked: 7,
    source_scope_classifications_checked: 0, source_scope_proof_receipts_checked: 0,
    source_scope_proof_invalidations_checked: 0, synthetic_session_sources_checked: 1,
    synthetic_session_assertions_checked: 1, source_extraction_events_checked: 0,
    approvals_checked: 1, terminal_attempts_without_receipts: 0, read_only: true };
  const unknownHistory = { ...verifiedHistory, receipts_checked: 0, history_events_checked: 5 };
  const freshAt = new Date().toISOString();
  let reconciliationCompleted = false;
  const fetcher = async (route, init) => {
    calls.push({ route: String(route), method: init.method, body: init.body ? JSON.parse(init.body) : undefined });
    if (String(route) === "/api/v1/execution/receipts/verify") return json(reconciliationCompleted ? verifiedHistory : unknownHistory);
    if (String(route) === `/api/v1/execution/operations/${correctedID}/approval-readiness`) {
      return json({ operation_id: correctedID, account_reference: accountReference,
        status: "consumed", current: false, owner_proof_verified: true, read_only: true,
        provider_writes_enabled: false,
        blockers: ["The operation is no longer awaiting this approval; the one-use authorization is not current."],
        checked_at: freshAt });
    }
    if (String(route) === "/api/v1/execution/paypal/sandbox-account-identity") {
      return json({ configured: true, ledger_quarantined: false,
        status: { check_id: `pai_${"d".repeat(32)}`, checked_at: freshAt,
          evidence_sha256: "4".repeat(64), verified_account: true,
          account_type: "BUSINESS", account_reference: accountReference } });
    }
    if (String(route).endsWith("/reconcile")) {
      assert.equal(String(route), `/api/v1/execution/operations/${correctedID}/reconcile`);
      const matches = provider.search();
      assert.equal(matches.length, 1);
      const draft = provider.readback();
      assert.equal(draft.id, matches[0].id);
      assert.equal(draft.status, "DRAFT");
      assert.equal(draft.detail.invoice_number, correctedResult.payload.detail.invoice_number);
      assert.equal(draft.detail.invoice_date, correctedResult.payload.detail.invoice_date);
      assert.equal(draft.detail.currency_code, correctedResult.payload.detail.currency_code);
      assert.equal(draft.invoicer.email_address, correctedResult.payload.invoicer.email_address);
      assert.equal(draft.primary_recipients[0].billing_info.email_address,
        correctedResult.payload.primary_recipients[0].billing_info.email_address);
      assert.deepEqual(draft.items.map(({ name, quantity, unit_amount }) => ({ name, quantity, unit_amount })),
        correctedResult.payload.items.map(({ name, quantity, unit_amount }) => ({ name, quantity, unit_amount })));
      assert.deepEqual(draft.amount, { currency_code: "USD", value: "360.00" });
      reconciliationCompleted = true;
      return json({ operation_id: correctedID, status: "verified", read_only: true,
        provider_state_change_attempted: false });
    }
    if (String(route).endsWith("/result-review")) {
      assert.equal(String(route), `/api/v1/execution/operations/${correctedID}/result-review`);
      return json(correctedResult);
    }
    throw new Error(`unexpected synthetic read route ${route}`);
  };
  globalThis.fetch = async (route, init = {}) => {
    calls.push({ route: String(route), method: init.method ?? "GET", body: undefined });
    if (String(route) === "/api/v1/execution/operations") {
      return json({ operations: [activity("revoked", "blocked"), verifiedActivity], read_only: true, limit: 50 });
    }
    if (String(route) === "/api/v1/execution/receipts/verify") return json(verifiedHistory);
    if (String(route) === `/api/v1/execution/operations/${operationID}/approval-readiness`) {
      const { freshness: _validatedOnlyFreshness, ...rawReadiness } = stale;
      return json({ ...rawReadiness, checked_at: freshAt });
    }
    throw new Error(`unexpected Workbench activity read ${route}`);
  };
  try {
    // The ordinary unpackaged Workbench keeps this action locked. A synthetic
    // qualified boundary exercises the mounted control without a provider call.
    assert.equal(recoveryPanel.props.available, false);
    const recovery = makeInteractivePanel(reconciliation.default,
      { ...recoveryPanel.props, available: true, fetcher });
    let read = await recovery.settle();
    assert.match(read.html, /Reconcile this UNKNOWN draft/);
    const checkbox = findElement(read.element, (node) => node.type === "input" && node.props.type === "checkbox");
    const reconcileButton = (tree) => findElement(tree, (node) => node.type === "button" &&
      node.props.children === "Reconcile this exact draft");
    assert.equal(checkbox?.props.disabled, false);
    assert.equal(reconcileButton(read.element)?.props.disabled, true);
    assert.equal(calls.some(({ method }) => method === "POST"), false);
    checkbox.props.onChange({ target: { checked: true } });
    read = recovery.render();
    assert.equal(reconcileButton(read.element)?.props.disabled, false);
    reconcileButton(read.element).props.onClick();
    read = await recovery.settle();
    assert.match(read.html, /Sandbox readback matched the stored draft fields/);
    assert.match(read.html, /terminal.*Reconciliation controls are closed/i);
    assert.equal(reconcileButton(read.element)?.props.disabled, true);
    assert.equal(calls.filter(({ route }) => route.endsWith("/reconcile")).length, 1);
    reconcileButton(read.element).props.onClick();
    await recovery.settle();
    assert.equal(calls.filter(({ route }) => route.endsWith("/reconcile")).length, 1,
      "terminal readback cannot replay the local confirmation or provider create");
    assert.deepEqual([provider.createCalls, provider.searchCalls, provider.readbackCalls], [1, 1, 1]);
    mounted = await reloaded.render();
    const staleStatusButton = findElement(mounted.element, (node) => node.type === "button" &&
      node.props.children === "Check approval and blocker status");
    assert.ok(staleStatusButton, "activity refresh leaves the old blocked action requiring fresh proof readback");
    staleStatusButton.props.onClick();
    for (let tick = 0; tick < 8; tick += 1) await new Promise((done) => setImmediate(done));
  } finally {
    globalThis.fetch = priorFetch;
  }
  mounted = await reloaded.render();
  assert.match(mounted.html, /invoice-draft readback and receipt were verified/);
  assert.ok(mounted.html.includes("authoritative readback marks this exact approval stale"),
    "fresh old-operation approval readback must remain stale beside the recovered successor");
  const receiptPanel = findElement(mounted.element, (node) =>
    node.props.operationID === correctedID && node.props.expectedReceiptID === correctedReceiptID);
  assert.equal(receiptPanel?.props.expectedPayloadSHA256, correctedPayloadSHA);
  assert.equal(receiptPanel?.props.expectedReceiptSHA256, correctedReceiptSHA);
  assert.equal(receiptPanel?.props.receiptChainVerified, true);
  const bindingReview = makeInteractivePanel(accountBinding.default, { ...receiptPanel.props, fetcher });
  let binding = await bindingReview.settle();
  assert.match(binding.html, /Verify saved Sandbox account/);
  assert.doesNotMatch(binding.html, /Inspect saved result and evidence/);
  const bindingButton = findElement(binding.element, (node) => node.type === "button" &&
    node.props.children === "Verify saved Sandbox account");
  assert.equal(bindingButton?.props.disabled, false);
  bindingButton.props.onClick();
  binding = await bindingReview.settle();
  assert.match(binding.html, /provider-authoritative merchant account reference is missing/);
  assert.doesNotMatch(binding.html, /Inspect saved result and evidence/);
  const boundReceiptPanel = findElement(binding.element, (node) =>
    node.props.expectedAccountReference === accountReference && node.props.expectedReceiptID === correctedReceiptID);
  assert.equal(boundReceiptPanel, undefined,
    "local account identity and receipt digests do not mount a saved result review without provider-role proof");
  assert.equal(binding.html.includes(amendmentQuote), false);
  assert.deepEqual(calls.filter(({ method }) => method === "POST").map(({ route, body }) => [route, body]), [
    [`/api/v1/execution/operations/${correctedID}/reconcile`, { confirm: true }],
  ]);
  assert.deepEqual(calls.filter(({ route }) => route === "/api/v1/execution/operations").map(({ method }) => method), ["GET"]);
  assert.deepEqual(calls.filter(({ method }) => method === "GET").map(({ route }) => route), [
    "/api/v1/execution/receipts/verify",
    `/api/v1/execution/operations/${correctedID}/approval-readiness`,
    "/api/v1/execution/paypal/sandbox-account-identity",
    `/api/v1/execution/operations/${correctedID}/approval-readiness`,
    "/api/v1/execution/paypal/sandbox-account-identity",
    "/api/v1/execution/receipts/verify",
    "/api/v1/execution/operations",
    "/api/v1/execution/receipts/verify",
    `/api/v1/execution/operations/${operationID}/approval-readiness`,
    `/api/v1/execution/operations/${correctedID}/approval-readiness`,
    "/api/v1/execution/paypal/sandbox-account-identity",
  ]);
  assert.equal(calls.some(({ route }) => /\/create|\/dispatch|\/send|\/payment/.test(route)), false);
  assert.deepEqual([provider.createCalls, provider.searchCalls, provider.readbackCalls], [1, 1, 1],
    "the mounted result review cannot create a second fake DRAFT or replay recovery reads");

  const cold = await makeHarness(workbenchStates([
    ["activePanel", "paypal"], ["overview", { ...overview, evidence: { ...overview.evidence,
      assertions: [assertion, acceptedAmendment] } }],
    [workbenchStateIndex("executionActivity"), [activity("revoked", "blocked"), verifiedActivity]],
    [workbenchStateIndex("executionReceiptVerification"), verifiedHistory],
  ])).render();
  const recoveredReceipt = findElement(cold.element, (node) =>
    node.props.operationID === correctedID && node.props.expectedReceiptID === correctedReceiptID);
  assert.equal(recoveredReceipt?.props.expectedPayloadSHA256, correctedPayloadSHA);
  assert.equal(recoveredReceipt?.props.expectedReceiptSHA256, correctedReceiptSHA);
  assert.equal(cold.html.includes(amendmentQuote), false,
    "cold remount leaves exact source passage behind the fresh owner-gated result review");
});

test("remounted saved receipt requires fresh exact operation and linked Sandbox account reads", async (t) => {
  const verifiedHistory = { verified: true, receipts_checked: 1, history_events_checked: 7,
    source_scope_classifications_checked: 0, synthetic_session_sources_checked: 1,
    source_extraction_events_checked: 0, terminal_attempts_without_receipts: 0, read_only: true };
  const saved = await makeHarness(workbenchStates([
    ["activePanel", "paypal"], ["overview", overview], [workbenchStateIndex("executionActivity"), [activity("consumed", "verified",
      { receipt_id: receiptID, receipt_sha256: receiptSHA })]],
    [workbenchStateIndex("executionReceiptVerification"), verifiedHistory],
  ])).render();
  const accountPanel = findElement(saved.element, (node) =>
    node.props.operationID === operationID && node.props.expectedReceiptID === receiptID &&
    node.props.receiptChainVerified === true);
  assert.ok(accountPanel, "a cold Workbench mount retains the exact result identity from its activity row");
  assert.match(saved.html, /Verify saved Sandbox account/);
  assert.equal(saved.html.includes(sourceQuote), false);

  for (const scenario of [
    { name: "matching local account without merchant-role receipt", linked: accountReference, missing: false,
      error: /provider-authoritative merchant account reference is missing/, reads: 2 },
    { name: "changed linked account", linked: "acct-fedcba9876543210", missing: false,
      error: /linked Sandbox account differs from this saved operation/, reads: 2 },
    { name: "missing operation account", linked: accountReference, missing: true,
      error: /could not be verified/, reads: 1 },
  ]) {
    await t.test(scenario.name, async () => {
      const calls = [];
      const freshAt = new Date().toISOString();
      const fetcher = async (route, init) => {
        calls.push({ route: String(route), method: init.method });
        assert.equal(init.method, "GET");
        assert.equal(init.credentials, "same-origin");
        assert.equal(init.cache, "no-store");
        if (String(route) === `/api/v1/execution/operations/${operationID}/approval-readiness`) {
          return json({ operation_id: operationID,
            ...(scenario.missing ? {} : { account_reference: accountReference }),
            status: "consumed", current: false, owner_proof_verified: true,
            checked_at: freshAt,
            blockers: ["The operation is no longer awaiting this approval; the one-use authorization is not current."],
            read_only: true, provider_writes_enabled: false });
        }
        if (String(route) === "/api/v1/execution/paypal/sandbox-account-identity") {
          return json({ configured: true, ledger_quarantined: false,
            status: { check_id: `pai_${"d".repeat(32)}`, checked_at: freshAt,
              evidence_sha256: "4".repeat(64), verified_account: true,
              account_type: "BUSINESS", account_reference: scenario.linked } });
        }
        throw new Error(`unexpected synthetic account read ${route}`);
      };
      async function verifyFromFreshMount() {
        const host = makeInteractivePanel(accountBinding.default, { ...accountPanel.props, fetcher });
        let rendered = await host.settle();
        assert.doesNotMatch(rendered.html, /Inspect saved result and evidence/);
        const button = findElement(rendered.element, (node) => node.type === "button" &&
          node.props.children === "Verify saved Sandbox account");
        assert.equal(button?.props.disabled, false);
        button.props.onClick();
        rendered = await host.settle();
        const result = findElement(rendered.element, (node) =>
          node.props.expectedAccountReference === accountReference && node.props.expectedReceiptID === receiptID);
        assert.equal(result, undefined);
        assert.match(rendered.html, scenario.error);
        assert.equal(rendered.html.includes(sourceQuote), false,
          "account readback alone never reveals the saved source passage");
      }
      await verifyFromFreshMount();
      await verifyFromFreshMount();
      assert.equal(calls.length, scenario.reads * 2, "remount requires independent owner-gated GETs");
      assert.equal(calls.some(({ method, route }) => method !== "GET" ||
        /\/create|\/dispatch|\/send|\/payment/.test(route)), false);
    });
  }
});
