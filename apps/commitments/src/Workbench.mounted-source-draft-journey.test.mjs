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
let reconciliation;
let resultReview;
let accountBinding;
let previousWindow;
let previousDocument;
let previousNavigator;
let previousPublicKeyCredential;
let previousAssertionResponse;
let previousAttestationResponse;

before(async () => {
  previousWindow = globalThis.window;
  previousDocument = globalThis.document;
  previousNavigator = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  previousPublicKeyCredential = globalThis.PublicKeyCredential;
  previousAssertionResponse = globalThis.AuthenticatorAssertionResponse;
  previousAttestationResponse = globalThis.AuthenticatorAttestationResponse;
  globalThis.window = {
    location: { pathname: "/workbench", search: "", hash: "", href: "http://127.0.0.1:5173/workbench" },
    history: { state: null, replaceState() {} },
    setInterval() { return 1; }, clearInterval() {},
    setTimeout() { return 1; }, clearTimeout() {},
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
  if (previousNavigator === undefined) delete globalThis.navigator;
  else Object.defineProperty(globalThis, "navigator", previousNavigator);
  if (previousPublicKeyCredential === undefined) delete globalThis.PublicKeyCredential;
  else globalThis.PublicKeyCredential = previousPublicKeyCredential;
  if (previousAssertionResponse === undefined) delete globalThis.AuthenticatorAssertionResponse;
  else globalThis.AuthenticatorAssertionResponse = previousAssertionResponse;
  if (previousAttestationResponse === undefined) delete globalThis.AuthenticatorAttestationResponse;
  else globalThis.AuthenticatorAttestationResponse = previousAttestationResponse;
});

const operationID = `op_${"a".repeat(32)}`;
const assertionID = "ast_synthetic_workbench_rate";
const sourceID = "src_synthetic_workbench_agreement";
const amendedSourceID = "src_synthetic_workbench_amendment";
const quote = "Synthetic agreement: consulting rate is 150.00 USD per hour.";
const sourceSHA = createHash("sha256").update(quote).digest("hex");
const amendedQuote = "Synthetic amendment: consulting rate is 175.00 USD per hour.";
const amendedSHA = createHash("sha256").update(amendedQuote).digest("hex");
const payloadSHA = "1".repeat(64);
const evidenceSHA = "2".repeat(64);
const receiptSHA = "3".repeat(64);
const accountReference = "acct-0123456789abcdef";
const invoiceNumber = `BHG-${"a".repeat(20)}`;
const approvedAt = new Date(Date.now() - 30_000).toISOString();
const expiresAt = new Date(Date.now() + 5 * 60_000).toISOString();

const source = {
  id: sourceID, filename: "synthetic-agreement.txt", content_type: "text/plain; charset=utf-8",
  byte_length: new TextEncoder().encode(quote).length, sha256: sourceSHA,
  created_at: approvedAt, extraction_state: "extracted",
  project_id: "project-synthetic", agreement_id: "agreement-synthetic",
};
const span = {
  id: "spn_synthetic_workbench_rate", source_id: sourceID,
  start_byte: 0, end_byte: source.byte_length, quote, created_at: approvedAt,
};
const assertion = {
  id: assertionID, version: 1, project_id: source.project_id, agreement_id: source.agreement_id,
  predicate: "Hourly rate", value: "150.00 USD per hour", valid_from: "2026-01-01",
  owner_validation: "accepted_by_owner", evidence_span_id: span.id,
  source_id: sourceID, source_sha256: sourceSHA, recorded_at: approvedAt,
};
const overview = {
  api_contract_version: 38,
  evidence: { sources: [source], spans: [span], assertions: [assertion], conflicts: [], history: [] },
  wakes: { events: [], agents: [], wake_requests: [], runtime: "local_review_only" },
  model_grants: [], security_boundary: { sensitive_authorization_available: true },
};
const form = {
  invoiceDate: "2026-11-01", currencyCode: "USD",
  invoicerGivenName: "Synthetic", invoicerSurname: "Sender", invoicerBusinessName: "Synthetic Services",
  invoicerEmail: "sender@example.test", recipientGivenName: "Synthetic", recipientSurname: "Recipient",
  recipientEmail: "recipient@example.test", memo: "Synthetic consulting invoice",
  items: [{ id: "line-synthetic-1", name: "Consulting", description: "Synthetic service", quantity: "1",
    unitAmount: "150.00", evidenceIDs: [assertionID], supportReviewed: true }],
  evidenceIDs: [assertionID],
};
const payload = {
  detail: { invoice_number: invoiceNumber, invoice_date: form.invoiceDate, currency_code: "USD",
    memo: form.memo, payment_term: { term_type: "DUE_ON_RECEIPT" } },
  invoicer: { name: { given_name: form.invoicerGivenName, surname: form.invoicerSurname },
    email_address: form.invoicerEmail, business_name: form.invoicerBusinessName },
  primary_recipients: [{ billing_info: { name: { given_name: form.recipientGivenName, surname: form.recipientSurname },
    email_address: form.recipientEmail } }],
  items: [{ name: "Consulting", description: "Synthetic service", quantity: "1",
    unit_amount: { currency_code: "USD", value: "150.00" }, unit_of_measure: "QUANTITY" }],
};
const previewEvidence = [{
  assertion_id: assertionID, version: 1, predicate: assertion.predicate, value: assertion.value,
  source_id: sourceID, source_name: source.filename, source_sha256: sourceSHA, quote,
}];
const savedEvidence = [{
  assertion_id: assertionID, version: 1, project_id: source.project_id, agreement_id: source.agreement_id,
  predicate: assertion.predicate, value: assertion.value, valid_from: assertion.valid_from,
  source_id: sourceID, source_sha256: sourceSHA,
  span_start_byte: 0, span_end_byte: source.byte_length, quote,
}];
const preview = {
  preview: {
    candidate_operation_id: operationID, candidate_invoice_number: invoiceNumber,
    account_reference: accountReference, environment: "sandbox", currency_code: "USD",
    currency_exponent: 2, total_minor: "15000", total_amount: "150.00", payload_sha256: payloadSHA,
    payload, generated_at: approvedAt, reserved: false, provider_contacted: false,
  },
  evidence_sha256: evidenceSHA,
  execution_target: { location: "local", host_os: "Windows", host_architecture: "amd64",
    status: "not-qualified", owner_presence_required: true, required_capabilities: [],
    paired_device_approval: "not-configured", remote_execution: "disabled" },
  evidence: previewEvidence,
  line_support: [{ line_item_index: 0, item_name: "Consulting", owner_reviewed: true,
    evidence: [{ assertion_id: assertionID, value_marker_status: "markers_match" }] }],
  source_frontier_status: "checked", blocking_sources: [], blockers: ["This is a session preview only."],
};
const reservation = {
  operation_id: operationID, invoice_number: invoiceNumber, account_reference: accountReference,
  payload_sha256: payloadSHA, evidence_sha256: evidenceSHA, policy_id: "p0_paypal_invoice_draft",
  policy_version: 1, authorization_status: "pending", execution_status: "draft",
  synthetic_only_confirmed: true, reserved_at: approvedAt, approval_created: false, provider_contacted: false,
};
const qualifiedDispatchReadiness = {
  operation: "invoice.draft.create", environment: "sandbox", provider_writes_enabled: true,
  trusted_evaluators_connected: true,
  gates: ["adapter_qualified", "provider_permission", "approver_authority", "user_capability", "exact_action_approved", "durable_reconciliation_ready"]
    .map((code, index) => ({ code, label: code, status: "qualified", reason: "Synthetic mounted-test fixture only.",
      evidence: [{ type: "synthetic_test", label: "Synthetic fixture", summary: "not live provider qualification",
        receipt_id: `synthetic-gate-${index}`, evidence_sha256: (index + 1).toString(16).repeat(64).slice(0, 64) }] })),
};
const preChallengeDispatchReadiness = {
  ...qualifiedDispatchReadiness,
  provider_writes_enabled: false,
  gates: qualifiedDispatchReadiness.gates.map((gate) => ["approver_authority", "exact_action_approved"].includes(gate.code)
    ? { ...gate, status: "not_qualified", reason: "Waiting for fresh exact-action owner verification.", evidence: [] }
    : gate),
};
const review = {
  operation_id: operationID, operation_type: "invoice.draft.create", environment: "sandbox",
  account_reference: accountReference, payload_sha256: payloadSHA, payload, evidence_sha256: evidenceSHA,
  evidence: savedEvidence, policy_id: reservation.policy_id, policy_version: 1,
  authorization_status: "pending", execution_status: "draft", synthetic_only_confirmed: true,
  created_at: approvedAt, approval_status: "not_created", can_approve: false,
  approval_blockers: [],
  dispatch_readiness: preChallengeDispatchReadiness,
  provider_writes_enabled: false, read_only: true,
};
const approvalOptions = {
  ceremony_id: "ceremony-synthetic-1", action_sha256: "4".repeat(64),
  action: { action_id: `paypal-draft-approval:${operationID}`, operation: "invoice.draft.create",
    account_identity: accountReference, payload_sha256: payloadSHA, evidence_sha256: evidenceSHA,
    policy_id: reservation.policy_id, policy_version: 1 },
  payload, evidence: savedEvidence, expires_at: expiresAt,
  options: { publicKey: { challenge: "AQID", timeout: 120000, rpId: "127.0.0.1", allowCredentials: [], userVerification: "required" } },
};
const approval = {
  operation_id: operationID, approval_id: `apr_${"b".repeat(32)}`, account_reference: accountReference,
  authorization_status: "approved", execution_status: "pending", created_at: approvedAt,
  expires_at: expiresAt, provider_contacted: false, dispatch_readiness: review.dispatch_readiness,
};

const workbenchStateIndexes = (() => {
  const source = readFileSync(new URL("./Workbench.tsx", import.meta.url), "utf8");
  const start = source.indexOf("export default function Workbench() {");
  assert.notEqual(start, -1, "the Workbench state fixture resolves the ordinary component");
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
const createReceipt = {
  operation_id: operationID, approval_id: approval.approval_id, account_reference: accountReference,
  provider_invoice_id: "INV2-SYNTHETIC-WORKBENCH-001", invoice_number: reservation.invoice_number,
  provider_status: "DRAFT", payload_sha256: payloadSHA, readback_verified: true,
  provider_contacted: true, completed_at: approvedAt,
};
const receiptID = `rcp_${"c".repeat(32)}`;

function activity(authorization_status, execution_status, extra = {}) {
  return {
    operation_id: operationID, operation_type: "invoice.draft.create", environment: "sandbox",
    currency_code: "USD", currency_exponent: 2, total_minor: "15000",
    authorization_status, execution_status, synthetic_only_confirmed: true,
    payload_sha256: payloadSHA, created_at: approvedAt, updated_at: approvedAt, ...extra,
  };
}

function renderWorkbenchHTML(element) {
  return new Promise((resolve, reject) => {
    const output = new PassThrough();
    let html = "";
    output.on("data", (chunk) => { html += chunk.toString(); });
    output.on("end", () => resolve(html));
    output.on("error", reject);
    const stream = renderToPipeableStream(element, {
      onAllReady() { stream.pipe(output); },
      onError(error) { reject(error); },
    });
  });
}

function makeWorkbenchHarness(overrides = new Map()) {
  const states = new Map(overrides);
  const refs = new Map();
  async function render() {
    const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
    const previousDispatcher = internals.H;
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
      useCallback(callback) { return callback; }, useId() { return ":synthetic-draft-journey:"; },
    };
    let element;
    try { element = workbench.default(); }
    finally { internals.H = previousDispatcher; }
    return { element, html: await renderWorkbenchHTML(element) };
  }
  return { render, get: (index) => states.get(index), set: (index, value) => states.set(index, value), snapshot: () => new Map(states) };
}

function findElement(node, matches) {
  if (Array.isArray(node)) {
    for (const child of node) {
      const found = findElement(child, matches);
      if (found) return found;
    }
    return undefined;
  }
  if (!React.isValidElement(node)) return undefined;
  if (matches(node)) return node;
  return findElement(node.props.children, matches);
}

function textContent(node) {
  if (Array.isArray(node)) return node.map(textContent).join("");
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (!React.isValidElement(node)) return "";
  return textContent(node.props.children);
}

function button(element, label) {
  return findElement(element, (node) => node.type === "button" && textContent(node.props.children).trim() === label);
}

function consent(element, phrase) {
  const label = findElement(element, (node) => node.type === "label" && textContent(node.props.children).includes(phrase));
  return label && findElement(label, (node) => node.type === "input" && node.props.type === "checkbox");
}

function consentStartingWith(element, phrase) {
  const label = findElement(element, (node) => node.type === "label" && textContent(node.props.children).trim().startsWith(phrase));
  return label && findElement(label, (node) => node.type === "input" && node.props.type === "checkbox");
}

function json(body) {
  return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
}

async function waitFor(check) {
  for (let attempt = 0; attempt < 100; attempt++) {
    if (check()) return;
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
  throw new Error("synthetic Workbench action did not settle");
}

function installFakeOwnerAssertion() {
  class FakeAssertionResponse {
    clientDataJSON = Uint8Array.from([1, 2, 3]).buffer;
    authenticatorData = Uint8Array.from([4, 5, 6]).buffer;
    signature = Uint8Array.from([7, 8, 9]).buffer;
    userHandle = null;
  }
  class FakeCredential {
    id = "synthetic-credential";
    rawId = Uint8Array.from([10, 11, 12]).buffer;
    type = "public-key";
    authenticatorAttachment = "platform";
    response = new FakeAssertionResponse();
    getClientExtensionResults() { return {}; }
  }
  globalThis.AuthenticatorAttestationResponse = class {};
  globalThis.AuthenticatorAssertionResponse = FakeAssertionResponse;
  globalThis.PublicKeyCredential = FakeCredential;
  globalThis.window.PublicKeyCredential = FakeCredential;
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: {
    credentials: { async get(options) {
      assert.deepEqual([...new Uint8Array(options.publicKey.challenge)], [1, 2, 3]);
      assert.equal(options.publicKey.userVerification, "required");
      return new FakeCredential();
    } },
  } });
}

test("rendered Workbench drives exact synthetic preview, reservation, owner action, stale denial, and UNKNOWN readback", async () => {
  const states = workbenchStates([
    ["activePanel", "paypal"], ["overview", overview], ["overviewLoading", false],
    ["selectedSourceID", sourceID], ["draftFormState", form],
    ["paypalDraftCapability", { configured: true, linked_account: true, capability: "invoice.draft.create", environment: "sandbox",
      active: true, grant_id: "grant-synthetic", account_reference: accountReference,
      identity_check_id: "identity-synthetic", evidence_sha256: "5".repeat(64), granted_at: approvedAt }],
    ["executionActivityLoaded", true],
  ]);
  const harness = makeWorkbenchHarness(states);
  const calls = [];
  let savedActivity = [];
  let approvalReadiness = "current";
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async (url, init = {}) => {
    const route = String(url);
    const method = init.method ?? "GET";
    const body = typeof init.body === "string" ? JSON.parse(init.body) : undefined;
    calls.push({ route, method, body });
    if (route === "/api/v1/execution/drafts/preview" && method === "POST") {
      assert.deepEqual(body.evidence, [{ assertion_id: assertionID, version: 1 }]);
      assert.deepEqual(body.items[0].evidence, [{ assertion_id: assertionID, version: 1 }]);
      assert.equal(body.items[0].support_reviewed, true);
      return json(preview);
    }
    if (route === "/api/v1/execution/drafts/reserve" && method === "POST") {
      assert.equal(body.expected_payload_sha256, payloadSHA);
      assert.equal(body.expected_evidence_sha256, evidenceSHA);
      assert.equal(body.expected_account_reference, accountReference);
      assert.deepEqual(body.draft.evidence, [{ assertion_id: assertionID, version: 1 }]);
      assert.equal(body.synthetic_only_confirmed, true);
      savedActivity = [activity("pending", "draft")];
      return json(reservation);
    }
    if (route === "/api/v1/execution/operations" && method === "GET") {
      return json({ operations: savedActivity, read_only: true, limit: 50 });
    }
    if (route === "/api/v1/execution/gates" && method === "GET") {
      return json(preChallengeDispatchReadiness);
    }
    if (route === "/api/v1/execution/receipts/verify" && method === "GET") {
      return json({ verified: true, receipts_checked: savedActivity[0]?.receipt_id ? 1 : 0,
        history_events_checked: 5, source_scope_classifications_checked: 0,
        synthetic_session_sources_checked: 1, synthetic_session_assertions_checked: 1,
        source_extraction_events_checked: 0, approvals_checked: savedActivity[0]?.authorization_status === "pending" ? 0 : 1,
        terminal_attempts_without_receipts: 0, read_only: true });
    }
    if (route === `/api/v1/execution/operations/${operationID}/draft-review` && method === "POST") {
      assert.deepEqual(body, { confirm_sensitive_review: true });
      return json(review);
    }
    if (route === `/api/v1/execution/operations/${operationID}/approval/options` && method === "POST") {
      assert.deepEqual(body, { confirm_exact_action: true });
      return json(approvalOptions);
    }
    if (route === `/api/v1/execution/operations/${operationID}/create/complete` && method === "POST") {
      assert.equal(body.ceremony_id, approvalOptions.ceremony_id);
      assert.equal(body.assertion.type, "public-key");
      assert.equal(body.assertion.response.signature, "BwgJ");
      savedActivity = [activity("consumed", "verified", { approval_at: approvedAt, approval_expires_at: expiresAt,
        attempt_status: "verified", receipt_id: receiptID, receipt_sha256: receiptSHA })];
      approvalReadiness = "consumed";
      return json(createReceipt);
    }
    if (route === `/api/v1/execution/operations/${operationID}/approval-readiness` && method === "GET") {
      return json({ operation_id: operationID, account_reference: accountReference,
        status: approvalReadiness, current: approvalReadiness === "current",
        owner_proof_verified: true, approval_id: approval.approval_id, approved_at: approvedAt, expires_at: expiresAt,
        checked_at: new Date().toISOString(),
        blockers: approvalReadiness === "stale" ? ["Approved source evidence was superseded; this approval is stale."] :
          approvalReadiness === "consumed" ? ["The operation is no longer awaiting this approval; the one-use authorization is not current."] : [],
        read_only: true, provider_writes_enabled: false });
    }
    if (route === "/api/v1/execution/paypal/sandbox-account-identity" && method === "GET") {
      return json({ configured: true, ledger_quarantined: false,
        status: { check_id: `pai_${"d".repeat(32)}`, checked_at: new Date().toISOString(),
          evidence_sha256: "4".repeat(64), verified_account: true,
          account_type: "BUSINESS", account_reference: accountReference } });
    }
    if (route === `/api/v1/execution/operations/${operationID}/reconcile` && method === "POST") {
      assert.deepEqual(body, { confirm: true });
      savedActivity = [activity("consumed", "verified", { receipt_id: receiptID, receipt_sha256: receiptSHA })];
      approvalReadiness = "consumed";
      return json({ operation_id: operationID, status: "verified", read_only: true,
        provider_state_change_attempted: false });
    }
    if (route === `/api/v1/execution/operations/${operationID}/result-review` && method === "POST") {
      assert.deepEqual(body, { confirm_sensitive_review: true });
      return json({ operation_id: operationID, operation_type: "invoice.draft.create", environment: "sandbox",
        account_reference: accountReference, payload_sha256: payloadSHA, payload, evidence_sha256: evidenceSHA,
        evidence: savedEvidence, authorization_status: "consumed", execution_status: "verified",
        synthetic_only_confirmed: true, receipt_id: receiptID, receipt_sha256: receiptSHA,
        receipt_created_at: new Date().toISOString(), receipt_chain_verified: true,
        provider_writes_enabled: false, historical_snapshot: true, read_only: true });
    }
    throw new Error(`unexpected synthetic Workbench route ${method} ${route}`);
  };

  try {
    let mounted = await harness.render();
    assert.match(mounted.html, /Prepare an invoice draft/);
    assert.match(mounted.html, /Synthetic agreement: consulting rate is 150\.00 USD per hour/);
    const previewForm = findElement(mounted.element, (node) => node.type === "form" && node.props.className === "wb-form wb-invoice-form");
    assert.ok(previewForm, "the actual Workbench preview form is rendered");
    await previewForm.props.onSubmit({ preventDefault() {} });
    mounted = await harness.render();
    assert.match(mounted.html, /Review the exact invoice/);
    assert.match(mounted.html, new RegExp(sourceSHA));
    assert.equal(button(mounted.element, "Save synthetic draft for local review").props.disabled, true);

    const malformedLineCountPreview = {
      ...preview,
      preview: { ...preview.preview, payload: { ...preview.preview.payload,
        items: [...preview.preview.payload.items, { ...preview.preview.payload.items[0], name: "Unlinked extra line" }] } },
    };
    harness.set(workbenchStateIndex("draftPreview"), malformedLineCountPreview);
    mounted = await harness.render();
    assert.match(mounted.html, /does not match the exact preview item count and ordered line references/);
    assert.equal(button(mounted.element, "Save synthetic draft for local review").props.disabled, true,
      "reservation remains blocked when provider preview items outnumber reviewed line-support rows");
    assert.equal(consent(mounted.element, "I confirm the invoice parties").props.disabled, true,
      "the owner cannot confirm a payload whose exact line review is incomplete");
    const malformedLineReview = findElement(mounted.element, (node) => node.props?.lineSupport &&
      node.props.operationID === operationID);
    assert.equal(malformedLineReview.props.expectedLineCount, 2,
      "the mounted PayPal review receives the exact provider preview item count");
    assert.match(renderToStaticMarkup(malformedLineReview), /data-approval-blocked="true"/);

    harness.set(workbenchStateIndex("draftPreview"), preview);
    mounted = await harness.render();

    const reservationConsent = consent(mounted.element, "I confirm the invoice parties");
    assert.ok(reservationConsent);
    reservationConsent.props.onChange({ target: { checked: true } });
    mounted = await harness.render();
    const reserveButton = button(mounted.element, "Save synthetic draft for local review");
    assert.equal(reserveButton.props.disabled, false);
    reserveButton.props.onClick();
    await waitFor(() => harness.get(workbenchStateIndex("syntheticDraftReservationReceipt"))?.operation_id === operationID &&
      harness.get(workbenchStateIndex("executionReceiptVerification"))?.verified === true);
    mounted = await harness.render();
    assert.match(mounted.html, /approval not created/);
    assert.match(mounted.html, /PayPal not contacted/);

    button(mounted.element, "Review exact local draft").props.onClick();
    await waitFor(() => harness.get(workbenchStateIndex("executionDraftReviewByOperation"))?.[operationID]?.evidence_sha256 === evidenceSHA);
    mounted = await harness.render();
    assert.match(mounted.html, /Synthetic agreement: consulting rate is 150\.00 USD per hour/);
    const selectedDraft = findElement(mounted.element, (node) => node.type === "details" &&
      textContent(node.props.children).trim().startsWith("Exact draft review -"));
    assert.ok(selectedDraft, "the selected synthetic draft is mounted for exact owner review");
    const ownerConsent = consentStartingWith(selectedDraft, "I consent to one Sandbox DRAFT for this exact synthetic action");
    assert.ok(ownerConsent, "the selected draft exposes its exact one-DRAFT consent checkbox");
    ownerConsent.props.onChange({ target: { checked: true } });
    installFakeOwnerAssertion();
    mounted = await harness.render();
    const prepare = button(mounted.element, "Prepare fresh owner verification");
    assert.equal(prepare.props.disabled, false);
    prepare.props.onClick();
    await waitFor(() => harness.get(workbenchStateIndex("draftApprovalOptionsByOperation"))?.[operationID]?.ceremony_id === approvalOptions.ceremony_id);
    mounted = await harness.render();
    assert.match(mounted.html, new RegExp(approvalOptions.action_sha256));
    button(mounted.element, "Verify and create one Sandbox DRAFT").props.onClick();
    await waitFor(() => harness.get(workbenchStateIndex("draftApprovalReceiptByOperation"))?.[operationID]?.provider_invoice_id === createReceipt.provider_invoice_id &&
      harness.get(workbenchStateIndex("executionActivity"))?.[0]?.execution_status === "verified" &&
      harness.get(workbenchStateIndex("executionReceiptVerification"))?.verified === true);
    mounted = await harness.render();
    assert.match(mounted.html, /Sandbox DRAFT created; exact readback verified/);
    assert.equal(calls.filter(({ route }) => route.endsWith("/create/complete")).length, 1);
    assert.equal(calls.some(({ route }) => /\/dispatch|\/send|\/payment/.test(route)), false);
    const createCallsBeforeAmendment = calls.filter(({ route }) => route.endsWith("/create/complete")).length;

    // A Watch comparison alone has no authority effect. This fixture models
    // a separately accepted amendment and the core's resulting stale state.
    const approvedSnapshot = harness.snapshot();
    const amendedSource = { ...source, id: amendedSourceID, sha256: amendedSHA,
      byte_length: new TextEncoder().encode(amendedQuote).length, filename: "synthetic-amendment.txt" };
    const amendedAssertion = { ...assertion, id: "ast_synthetic_workbench_successor", version: 2,
      source_id: amendedSourceID, source_sha256: amendedSHA, evidence_span_id: "spn_synthetic_workbench_successor",
      value: "175.00 USD per hour", supersedes_assertion_id: assertionID };
    harness.set(workbenchStateIndex("overview"), { ...overview, evidence: { ...overview.evidence,
      sources: [source, amendedSource], assertions: [assertion, amendedAssertion],
      spans: [span, { id: amendedAssertion.evidence_span_id, source_id: amendedSourceID,
        start_byte: 0, end_byte: amendedSource.byte_length, quote: amendedQuote, created_at: approvedAt }] } });
    savedActivity = [activity("revoked", "blocked")];
    approvalReadiness = "stale";
    button((await harness.render()).element, "Refresh activity").props.onClick();
    await waitFor(() => harness.get(workbenchStateIndex("executionActivity"))?.[0]?.authorization_status === "revoked");
    mounted = await harness.render();
    assert.match(mounted.html, /Prior approval revoked; operation blocked/);
    button(mounted.element, "Verify saved owner approval").props.onClick();
    await waitFor(() => harness.get(workbenchStateIndex("exactActionApprovalReadinessByOperation"))?.[operationID]?.status === "stale");
    mounted = await harness.render();
    assert.match(mounted.html, /Approved source evidence was superseded/);
    assert.match(mounted.html, /authoritative readback marks this exact approval stale/);
    assert.equal(button(mounted.element, "Verify and create one Sandbox DRAFT"), undefined);
    assert.equal(calls.filter(({ route }) => route.endsWith("/create/complete")).length, createCallsBeforeAmendment,
      "the stale amended approval check does not issue another Create request");

    // A separate synthetic outcome from the pre-amendment approved snapshot
    // models an ambiguous prior create. Workbench has no create control.
    const recovery = makeWorkbenchHarness(approvedSnapshot);
    recovery.set(workbenchStateIndex("executionActivity"), [activity("consumed", "unknown", { attempt_status: "unknown" })]);
    recovery.set(workbenchStateIndex("executionReceiptVerification"), {
      ...harness.get(workbenchStateIndex("executionReceiptVerification")), receipts_checked: 0,
    });
    mounted = await recovery.render();
    assert.match(mounted.html, /Do not create another draft/);
    assert.match(mounted.html, /explicit read-only reconciliation/);
    assert.equal(button(mounted.element, "Verify and create one Sandbox DRAFT"), undefined);
    const unknownOperation = recovery.get(workbenchStateIndex("executionActivity"))[0];
    const reconciled = await reconciliation.requestPayPalDraftReconciliation(unknownOperation, true, { fetcher: globalThis.fetch });
    assert.equal(reconciled.status, "verified");
    button((await recovery.render()).element, "Refresh activity").props.onClick();
    await waitFor(() => recovery.get(workbenchStateIndex("executionActivity"))?.[0]?.execution_status === "verified" &&
      recovery.get(workbenchStateIndex("executionReceiptVerification"))?.receipts_checked === 1);
    mounted = await recovery.render();
    assert.match(mounted.html, /invoice-draft readback and receipt were verified/);
    const resultPanel = findElement(mounted.element, (node) =>
      node.props.operationID === operationID && node.props.receiptChainVerified === true &&
      node.props.expectedPayloadSHA256 === payloadSHA && node.props.expectedReceiptID === receiptID &&
      node.props.expectedReceiptSHA256 === receiptSHA);
    assert.ok(resultPanel, "saved result account review retains the exact operation payload and receipt identities from durable state");
    await assert.rejects(accountBinding.readVerifiedResultAccountBinding({
      operationID, expectedPayloadSHA256: payloadSHA, expectedReceiptID: receiptID, expectedReceiptSHA256: receiptSHA,
    }, { fetcher: globalThis.fetch }), /provider-authoritative merchant account reference is missing/);
    assert.equal(calls.some(({ route }) => route.endsWith("/result-review")), false,
      "a local account alias cannot authorize a historical result review request");
    assert.equal(calls.filter(({ route }) => route.endsWith("/reconcile")).length, 1);
    assert.equal(calls.filter(({ route }) => route.endsWith("/create/complete")).length, createCallsBeforeAmendment,
      "reconciliation and result review do not create another draft");
    assert.equal(calls.some(({ route }) => /\/dispatch|\/send|\/payment/.test(route)), false);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("fresh owner challenge is operation-checked while global readiness keeps final six-gate execution blocked", () => {
  const readiness = structuredClone(qualifiedDispatchReadiness);
  readiness.provider_writes_enabled = false;
  const exactAction = readiness.gates.find((gate) => gate.code === "exact_action_approved");
  exactAction.status = "not_qualified";
  exactAction.evidence = [];
  readiness.gates.find((gate) => gate.code === "approver_authority").status = "not_qualified";
  readiness.gates.find((gate) => gate.code === "approver_authority").evidence = [];
  assert.equal(workbench.syntheticDraftPreChallengeReady(readiness), true);

  for (const code of ["adapter_qualified", "provider_permission", "user_capability", "durable_reconciliation_ready"]) {
    const gate = readiness.gates.find((candidate) => candidate.code === code);
    gate.status = "not_qualified";
    assert.equal(workbench.syntheticDraftPreChallengeReady(readiness), false, `${code} must block the owner challenge`);
    gate.status = "qualified";
  }
  readiness.provider_writes_enabled = true;
  assert.equal(workbench.syntheticDraftPreChallengeReady(readiness), false);
});

test("PayPal identity WebView sends consent only and never receives OAuth state", () => {
  const source = readFileSync(new URL("./Workbench.tsx", import.meta.url), "utf8");
  const start = source.indexOf("async function startPayPalSandboxIdentityCheck()");
  const end = source.indexOf("async function refreshMCPAccessRequests()", start);
  assert.ok(start >= 0 && end > start, "the identity handoff function is present");
  const flow = source.slice(start, end);
  assert.match(flow, /requestJSON<\{ opened: boolean \}>\("\/api\/v1\/_broker\/paypal\/system-browser"/);
  assert.match(flow, /JSON\.stringify\(\{ owner_consented: true \}\)/);
  assert.doesNotMatch(flow, /sandbox-account-identity\/start|authorization_url|callback_url|\bstate\b/);
});
