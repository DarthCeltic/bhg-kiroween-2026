import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

const itemID = "synthetic-continuity-item-27";
const requestID = "synthetic-access-request-27";
const itemTitle = "Synthetic lease note heading";
const itemBody = "SYNTHETIC_PRIVATE_NOTE_BODY_42d8f1";
const purpose = "Review this exact synthetic note for a summary.";
const principal = "synthetic-review-client 1.0";

let vite;
let workbenchModule;
let previousWindow;
let previousDocument;

const workbenchStateIndexes = (() => {
  const source = readFileSync(new URL("./Workbench.tsx", import.meta.url), "utf8");
  const start = source.indexOf("export default function Workbench() {");
  assert.notEqual(start, -1, "the MCP fixture resolves the ordinary Workbench component");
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

before(async () => {
  previousWindow = globalThis.window;
  previousDocument = globalThis.document;
  globalThis.window = {
    location: { pathname: "/workbench", search: "", hash: "", href: "http://127.0.0.1:5173/workbench" },
    history: { state: null, replaceState() {} },
    setInterval() { return 1; },
    clearInterval() {},
    setTimeout() { return 1; },
    clearTimeout() {},
    atob: globalThis.atob,
    btoa: globalThis.btoa,
  };
  globalThis.document = {
    visibilityState: "visible",
    body: { style: { overflow: "" } },
    getElementById() { return null; },
    addEventListener() {},
    removeEventListener() {},
  };
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  workbenchModule = await vite.ssrLoadModule("/src/Workbench.tsx");
});

after(async () => {
  await vite?.close();
  if (previousWindow === undefined) delete globalThis.window;
  else globalThis.window = previousWindow;
  if (previousDocument === undefined) delete globalThis.document;
  else globalThis.document = previousDocument;
});

test("rendered Workbench MCP review binds the request and keeps note text out of receipts", () => {
  const { element, html } = renderWorkbench("pending");

  assert.match(html, /Assistant access requests/);
  assert.match(html, /Purpose<\/dt><dd>Review this exact synthetic note for a summary\.<\/dd>/);
  assert.match(html, /Requested by<\/dt><dd>synthetic-review-client 1\.0/);
  assert.match(html, /identity is self-reported/);
  assert.match(html, /Kiro MCP session<\/small><strong>Not verified in this workspace<\/strong>/);
  assert.match(html, /Self-reported MCP host synthetic-review-client 1\.0; configured provider is not visible to BHG\./);
  assert.match(html, /Exact note fields<\/dt><dd>title, body<\/dd>/);
  assert.match(html, /Read exactly synthetic-continuity-item-27 version 1; fields title and body only\./);
  assert.match(html, /EXACT CURRENT PREVIEW \/ NOTE V1/);
  assert.match(html, /Approved content SHA-256 · a{16}…/);
  assert.equal(countOccurrences(html, itemBody), 1, "the synthetic note body appears only in the explicit source preview");
  assert.equal(countOccurrences(html, itemTitle), 1, "the synthetic note title appears only in the explicit source preview");

  const factsStart = html.indexOf('<dl class="wb-mcp-request-facts">');
  const factsEnd = html.indexOf("</dl>", factsStart);
  assert.ok(factsStart >= 0 && factsEnd > factsStart, "the owner-facing request facts are rendered");
  const factsMarkup = html.slice(factsStart, factsEnd);
  assert.doesNotMatch(factsMarkup, new RegExp(itemBody));
  assert.doesNotMatch(factsMarkup, new RegExp(itemTitle));

  const receiptStart = html.indexOf("<summary>Approval receipt fields returned with a one-use read</summary>");
  const receiptEnd = html.indexOf("</details>", receiptStart);
  assert.ok(receiptStart >= 0 && receiptEnd > receiptStart, "the owner can inspect the redacted read receipt fields");
  const receiptMarkup = html.slice(receiptStart, receiptEnd);
  assert.match(receiptMarkup, /request_id, item_id, purpose, content_sha256, fields, expires_at, status/);
  assert.doesNotMatch(receiptMarkup, new RegExp(itemBody));
  assert.doesNotMatch(receiptMarkup, new RegExp(itemTitle));

  assert.ok(findButton(element, "Approve once"), "the current pending request has an explicit approve action");
  assert.ok(findButton(element, "Deny"), "the current pending request has an explicit deny action");
});

test("approve, deny, and revoke call same-origin MCP endpoints only after the matching owner action", async () => {
  const scenarios = [
    { status: "pending", action: "Approve once", decision: "approve" },
    { status: "pending", action: "Deny", decision: "deny" },
    { status: "approved", action: "Revoke unused approval", decision: "revoke" },
  ];

  for (const scenario of scenarios) {
    const { element } = renderWorkbench(scenario.status);
    const calls = [];
    let completeRefresh;
    const refreshed = new Promise((resolve) => { completeRefresh = resolve; });
    const originalFetch = globalThis.fetch;
    globalThis.fetch = async (input, init = {}) => {
      const url = String(input);
      const method = init.method ?? "GET";
      calls.push({ url, method, body: init.body });
      if (method === "POST") {
        return new Response(JSON.stringify({ request: { ...accessRequest(scenario.status), status: scenario.decision } }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      }
      completeRefresh();
      return new Response(JSON.stringify({ requests: [], read_only: true, sensitive_preview_available: true }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    };

    try {
      assert.deepEqual(calls, [], `${scenario.decision} must not dispatch while the request is only rendered`);
      const button = findButton(element, scenario.action);
      assert.ok(button, `rendered ${scenario.action} control exists`);
      assert.notEqual(button.props.disabled, true, `${scenario.action} is enabled only for this exact synthetic review state`);
      button.props.onClick();
      await Promise.race([
        refreshed,
        new Promise((_, reject) => setTimeout(() => reject(new Error("owner decision did not finish its same-origin refresh")), 2000)),
      ]);

      assert.deepEqual(calls, [
        {
          url: `/api/v1/mcp/access-requests/${encodeURIComponent(requestID)}/decision`,
          method: "POST",
          body: JSON.stringify({ decision: scenario.decision }),
        },
        { url: "/api/v1/mcp/access-requests", method: "GET", body: undefined },
      ]);
      assert.ok(calls.every(({ url }) => url.startsWith("/api/v1/")), "all Workbench calls remain relative same-origin API paths");
    } finally {
      globalThis.fetch = originalFetch;
    }
  }
});

test("stale source review hides old content and blocks approval without inventing a receipt", () => {
  const calls = [];
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (...args) => {
    calls.push(args);
    throw new Error("stale render must not issue a decision or read request");
  };
  try {
    const { element, html } = renderWorkbench("pending", false);
    const approve = findButton(element, "Approve once");

    assert.ok(approve, "the stale pending request remains visible for review");
    assert.equal(approve.props.disabled, true, "stale source disables the only approval action");
    assert.match(html, /The source session or item version changed after this request\. BHG will block access; request a fresh preview\./);
    assert.doesNotMatch(html, /EXACT CURRENT PREVIEW/);
    assert.doesNotMatch(html, /Approved content SHA-256/);
    assert.doesNotMatch(html, /One-time access approved\./);
    assert.doesNotMatch(html, /SYNTHETIC_PRIVATE_NOTE_BODY_42d8f1/);
    assert.doesNotMatch(html, /Synthetic lease note heading/);
    assert.deepEqual(calls, [], "stale rendering does not create an approval or read receipt request");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("expired MCP consent has no review action or fabricated approval/read receipt", () => {
  const calls = [];
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (...args) => {
    calls.push(args);
    throw new Error("expired render must not request an approval or read");
  };
  try {
    const { element, html } = renderWorkbench("expired");
    assert.match(html, /<strong>EXPIRED<\/strong>/);
    assert.equal(findButton(element, "Approve once"), undefined);
    assert.equal(findButton(element, "Deny"), undefined);
    assert.equal(findButton(element, "Revoke unused approval"), undefined);
    assert.doesNotMatch(html, /One-time access approved\./);
    assert.doesNotMatch(html, /status: consumed|CONSUMED/);

    const receiptStart = html.indexOf("<summary>Approval receipt fields returned with a one-use read</summary>");
    const receiptEnd = html.indexOf("</details>", receiptStart);
    assert.ok(receiptStart >= 0 && receiptEnd > receiptStart, "only the static receipt-field disclosure is shown");
    const receiptMarkup = html.slice(receiptStart, receiptEnd);
    assert.match(receiptMarkup, /request_id, item_id, purpose, content_sha256, fields, expires_at, status/);
    assert.doesNotMatch(receiptMarkup, /SYNTHETIC_PRIVATE_NOTE_BODY_42d8f1|Synthetic lease note heading/);
    assert.deepEqual(calls, [], "expired state does not send an approval or read request");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

function renderWorkbench(status, sourceCurrent = true) {
  const view = accessRequestView(status, sourceCurrent);
  const emptyOverview = {
    api_contract_version: 38,
    evidence: { sources: [], spans: [], assertions: [], history: [] },
    wakes: { events: [], agents: [], wake_requests: [], runtime: "local_review_only" },
    model_grants: [],
    security_boundary: { sensitive_authorization_available: true },
  };
  // This fake qualified status is synthetic test data, not installed owner
  // verification. Workbench is a monolithic route with no fixture prop, so seed
  // only its exact top-level state slots to render the real MCP branch/controls.
  const overrides = new Map([
    [workbenchStateIndex("activePanel"), "mcp"],
    [workbenchStateIndex("mcpAccessRequests"), [view]],
    [workbenchStateIndex("mcpAccessRequestsLoaded"), true],
    [workbenchStateIndex("mcpAccessRequestsBusy"), false],
    [workbenchStateIndex("mcpAccessRequestsError"), ""],
    [workbenchStateIndex("mcpAccessDecisionBusyID"), ""],
    [workbenchStateIndex("mcpAccessDecisionNotice"), ""],
    [workbenchStateIndex("overview"), emptyOverview],
    [workbenchStateIndex("overviewLoading"), false],
  ]);
  const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
  const previousDispatcher = internals.H;
  let stateIndex = 0;
  internals.H = {
    useState(initial) {
      const index = stateIndex++;
      let value = overrides.has(index) ? overrides.get(index) : typeof initial === "function" ? initial() : initial;
      return [value, (next) => { value = typeof next === "function" ? next(value) : next; }];
    },
    useRef(initial) { return { current: initial }; },
    useEffect() {},
    useLayoutEffect() {},
    useMemo(factory) { return factory(); },
    useCallback(callback) { return callback; },
    useId() { return ":mcp-workbench-test:"; },
  };
  try {
    const element = workbenchModule.default();
    return { element, html: renderToStaticMarkup(element) };
  } finally {
    internals.H = previousDispatcher;
  }
}

function accessRequestView(status, sourceCurrent = true) {
  const request = accessRequest(status);
  return {
    request,
    egress_preview: {
      policy_version: "mcp-egress-v2",
      destination: "Self-reported MCP host synthetic-review-client 1.0; configured provider is not visible to BHG.",
      retention: { bhg: "BHG process memory until exit", mcp_host: "Host-controlled after read", model_provider: "Unknown to BHG" },
      purpose,
      fields: ["title", "body"],
      receipt_fields: ["request_id", "item_id", "purpose", "content_sha256", "fields", "expires_at", "status"],
      scope: `Read exactly ${itemID} version 1; fields title and body only.`,
      excluded_fields: ["other items", "prior versions", "MCP credentials"],
      redacted_fields: ["MCP credentials", "prior versions", "other items"],
      execution_target: {
        location: "local",
        host_os: "Windows",
        host_architecture: "amd64",
        status: "not-qualified",
        owner_presence_required: true,
        required_capabilities: [],
        paired_device_approval: "not-configured",
        remote_execution: "disabled",
      },
      release_status: "blocked_owner_approval",
      release_reason: "Awaiting an exact owner decision.",
      provider_dispatch_performed: false,
    },
    preview: {
      item_id: itemID,
      kind: "note",
      version: { number: 1, title: itemTitle, body: itemBody, saved_at: "2026-11-06T12:00:00.000Z" },
    },
    source_current: sourceCurrent,
  };
}

function accessRequest(status) {
  return {
    id: requestID,
    tool: "bhg_read_continuity_item",
    item_id: itemID,
    purpose,
    principal,
    principal_verified: false,
    destination: "synthetic-review-client 1.0",
    retention: { bhg: "BHG process memory until exit", mcp_host: "Host-controlled after read", model_provider: "Unknown to BHG" },
    fields: ["title", "body"],
    source_session_id: "synthetic-session-27",
    source_revision: 3,
    source_version: 1,
    content_sha256: "a".repeat(64),
    status,
    created_at: "2026-11-06T12:00:00.000Z",
    expires_at: "2026-11-06T12:05:00.000Z",
  };
}

function findButton(node, label) {
  if (Array.isArray(node)) {
    for (const child of node) {
      const match = findButton(child, label);
      if (match) return match;
    }
    return undefined;
  }
  if (!React.isValidElement(node)) return undefined;
  if (node.type === "button" && textContent(node.props.children).trim() === label) return node;
  return findButton(node.props.children, label);
}

function textContent(node) {
  if (Array.isArray(node)) return node.map(textContent).join("");
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (!React.isValidElement(node)) return "";
  return textContent(node.props.children);
}

function countOccurrences(value, needle) {
  return value.split(needle).length - 1;
}
