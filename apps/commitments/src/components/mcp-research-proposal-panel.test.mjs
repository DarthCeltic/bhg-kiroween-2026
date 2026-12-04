import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let component;
let mountedVite;
let MountedMCPResearchProposalPanel;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  component = await vite.ssrLoadModule("/src/components/MCPResearchProposalPanel.tsx");
});

after(async () => {
  await vite?.close();
  await mountedVite?.close();
});

function goJSONStringify(value) {
  return JSON.stringify(value).replace(/[<>&\u2028\u2029]/g, (character) => ({
    "<": "\\u003c", ">": "\\u003e", "&": "\\u0026", "\u2028": "\\u2028", "\u2029": "\\u2029",
  })[character]);
}

function digest(value) {
  return createHash("sha256").update(goJSONStringify(value), "utf8").digest("hex");
}

function makeProposal(overrides = {}) {
  const value = {
    id: "mcpresearch_0123456789abcdef0123456789abcdef",
    tool: "bhg_research_plan",
    action: "acquire.dry_run",
    parameters_json: "{\"scroll\":\"SYNTHETIC-CONTROL-001\"}",
    purpose: "Review synthetic Scroll Research plan",
    principal: "Kiro test 1.0",
    principal_verified: false,
    destination: "",
    retention: "The proposal metadata and synthetic parameters remain in BHG process memory until expiry, bounded pruning, or process exit. The MCP host already supplied these parameters and may retain its copy.",
    catalog_sha256: "a".repeat(64),
    arguments_sha256: "",
    proposal_sha256: "",
    status: "pending",
    created_at: "2026-11-04T12:00:00Z",
    expires_at: "2026-11-04T12:05:00Z",
    ...overrides,
  };
  value.destination = `Self-reported MCP host "${value.principal}" requested an inert BHG review item. No configured model provider is visible to BHG.`;
  const parameters = JSON.parse(value.parameters_json);
  value.proposal_sha256 = digest({ tool: value.tool, action: value.action, parameters });
  value.arguments_sha256 = digest({
    tool: value.tool,
    action: value.action,
    proposal_sha256: value.proposal_sha256,
    purpose: value.purpose,
    principal: value.principal,
    catalog_sha256: value.catalog_sha256.toLowerCase(),
  });
  return value;
}

const proposal = makeProposal();

function jsonResponse(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

async function loadMountedPanel() {
  if (mountedVite) return;
  const hookPlugin = {
    name: "mcp-proposal-mounted-react",
    enforce: "pre",
    resolveId(id) {
      if (id === "react") return "\0mcp-proposal-mounted-react";
      if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0mcp-proposal-mounted-jsx";
      return null;
    },
    load(id) {
      if (id === "\0mcp-proposal-mounted-react") return [
        "const host = () => globalThis.__mcpProposalHookHost;",
        "export function useState(initial) { return host().useState(initial); }",
        "export function useRef(initial) { return host().useRef(initial); }",
        "export function useCallback(callback, dependencies) { return host().useCallback(callback, dependencies); }",
        "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      ].join("\n");
      if (id === "\0mcp-proposal-mounted-jsx") return [
        "const element = (type, props, key) => ({ type, props: props || {}, key });",
        "export const jsx = element; export const jsxs = element; export const jsxDEV = element;",
      ].join("\n");
      return null;
    },
  };
  mountedVite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    ssr: { noExternal: true }, server: { middlewareMode: true, ws: false }, plugins: [hookPlugin] });
  ({ MCPResearchProposalPanel: MountedMCPResearchProposalPanel } =
    await mountedVite.ssrLoadModule("/src/components/MCPResearchProposalPanel.tsx"));
}

function mountedHost(fetcher) {
  const slots = [];
  let cursor = 0;
  let effects = [];
  const same = (left, right) => Array.isArray(left) && Array.isArray(right) &&
    left.length === right.length && left.every((value, index) => Object.is(value, right[index]));
  const resolveTree = (node) => {
    if (node == null || typeof node !== "object") return node;
    if (Array.isArray(node)) return node.map(resolveTree);
    if (typeof node.type === "function") return resolveTree(node.type(node.props ?? {}));
    return { ...node, props: { ...node.props, children: resolveTree(node.props?.children) } };
  };
  const host = {
    useState(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: typeof initial === "function" ? initial() : initial };
      return [slots[index].value, (next) => { slots[index].value = typeof next === "function" ? next(slots[index].value) : next; }];
    },
    useRef(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: { current: initial } };
      return slots[index].value;
    },
    useCallback(callback, dependencies) {
      const index = cursor++;
      if (!slots[index] || !same(slots[index].dependencies, dependencies)) slots[index] = { value: callback, dependencies };
      return slots[index].value;
    },
    useEffect(effect, dependencies) {
      const index = cursor++;
      if (!slots[index] || !same(slots[index].dependencies, dependencies)) {
        slots[index]?.cleanup?.();
        slots[index] = { dependencies, cleanup: null };
        effects.push(() => { slots[index].cleanup = effect(); });
      }
    },
    render() {
      cursor = 0;
      globalThis.__mcpProposalHookHost = host;
      return resolveTree(MountedMCPResearchProposalPanel({ fetcher }));
    },
    runEffects() {
      const pending = effects;
      effects = [];
      for (const effect of pending) effect();
    },
  };
  return host;
}

function mountedNodes(node, predicate, found = []) {
  if (node == null || typeof node !== "object") return found;
  if (Array.isArray(node)) { node.forEach((child) => mountedNodes(child, predicate, found)); return found; }
  if (predicate(node)) found.push(node);
  mountedNodes(node.props?.children, predicate, found);
  return found;
}

function mountedText(node) {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(mountedText).join("");
  return mountedText(node.props?.children);
}

async function flushMounted() {
  for (let turn = 0; turn < 8; turn += 1) await new Promise((resolve) => setImmediate(resolve));
}

async function waitForMountedText(host, pattern) {
  let visible = "";
  const deadline = performance.now() + 5000;
  do {
    visible = mountedText(host.render());
    if (pattern.test(visible)) return visible;
    await new Promise((resolve) => setTimeout(resolve, 5));
  } while (performance.now() < deadline);
  return visible;
}

test("standalone panel explains review-only boundary and owner confirmation", () => {
  const markup = renderToStaticMarkup(React.createElement(component.MCPResearchProposalPanel, { fetcher: async () => jsonResponse({ requests: [], read_only: true }) }));
  assert.match(markup, /Review synthetic research proposals/);
  assert.match(markup, /Approval records review only/);
  assert.match(markup, /MCP host identity is self-reported/);
  assert.match(markup, /Refresh proposal queue/);
  assert.match(markup, /Loading the owner review queue/);
  assert.match(markup, /SYNTHETIC HOST REHEARSAL \/ NO KIRO CONNECTION/);
  assert.match(markup, /Discover synthetic tools\/list/);
  assert.match(markup, /65,536-byte rehearsal result cap/);
  assert.match(markup, /1,048,576-byte MCP stdio frame ceiling/);
  assert.match(markup, /9 exact fields/);
  assert.doesNotMatch(markup, /Run plan|Execute action|Start job/);
});

test("fake host discovery and exact owner-scoped read render only a redacted bounded receipt", async () => {
  const now = Date.UTC(2026, 10, 8, 12);
  const scope = component.syntheticMCPHostOwnerScope(now);
  const base = component.syntheticMCPHostAdapter(scope);
  const calls = [];
  const adapter = {
    async listTools() { calls.push("tools/list"); return { ...(await base.listTools()), ownerApproved: true }; },
    async callRead(requestID) { calls.push(`tools/call:${requestID}`); return { ...(await base.callRead(requestID)), ownerApproved: true }; },
  };
  const discovered = await component.discoverSyntheticMCPHost(adapter);
  assert.equal(discovered.phase, "discovered");
  assert.deepEqual(discovered.tools, ["bhg_request_continuity_item_access", "bhg_read_continuity_item", "bhg_research_findings"]);
  const beforeRead = renderToStaticMarkup(React.createElement(component.MCPHostReadRehearsalView, {
    state: discovered, busy: false, onDiscover() {}, onRead() {},
  }));
  assert.match(beforeRead, /Self-reported synthetic-host 1.0; model provider unknown/);
  assert.match(beforeRead, /At most 20 source findings/);
  assert.match(beforeRead, /other items, prior versions/i);
  assert.doesNotMatch(beforeRead, /SYNTHETIC_EXACT_ITEM_TEXT/);

  const read = await component.readSyntheticMCPHostReceipt(adapter, discovered, scope, now + 1);
  assert.equal(read.phase, "read");
  assert.deepEqual(calls, ["tools/list", `tools/call:${scope.requestID}`]);
  assert.equal(read.receipt.contentSHA256, scope.contentSHA256);
  assert.equal(read.receipt.fields.length, 9);
  assert.ok(read.receipt.bytes > 0 && read.receipt.bytes <= 65_536);
  const markup = renderToStaticMarkup(React.createElement(component.MCPHostReadRehearsalView, {
    state: read, busy: false, onDiscover() {}, onRead() {},
  }));
  assert.match(markup, /Redacted synthetic read receipt/);
  assert.match(markup, new RegExp(scope.contentSHA256));
  assert.match(markup, /Item text withheld from this view/);
  assert.match(markup, /No approval or provider-write tool is available/);
  assert.doesNotMatch(markup, /SYNTHETIC_EXACT_ITEM_TEXT|ownerApproved|Execute action/);
  const replay = await component.readSyntheticMCPHostReceipt(adapter, read, scope, now + 2);
  assert.equal(replay.phase, "blocked");
  assert.equal(replay.reason, "discovery");
  assert.equal(calls.length, 2, "a read receipt cannot call the fake tool twice");
  await assert.rejects(base.callRead(scope.requestID), /one-use read unavailable/);
});

test("starting another synthetic discovery hides the prior read receipt while tools/list is pending", async () => {
  const now = Date.UTC(2026, 10, 8, 12);
  const scope = component.syntheticMCPHostOwnerScope(now);
  const adapter = component.syntheticMCPHostAdapter(scope);
  const discovered = await component.discoverSyntheticMCPHost(adapter);
  const priorRead = await component.readSyntheticMCPHostReceipt(adapter, discovered, scope, now + 1);
  assert.equal(priorRead.phase, "read");

  const pending = renderToStaticMarkup(React.createElement(component.MCPHostReadRehearsalView, {
    state: priorRead, busy: true, onDiscover() {}, onRead() {},
  }));
  assert.match(pending, /Synthetic host operation pending/);
  assert.doesNotMatch(pending, /Redacted synthetic read receipt|Content SHA-256|Discovered bounded tools/);
  assert.doesNotMatch(pending, new RegExp(scope.contentSHA256));
  assert.match(pending, /<button[^>]*disabled=""[^>]*>Discover synthetic tools\/list<\/button>/);
  assert.match(pending, /<button[^>]*disabled=""[^>]*>Rehearse exact tools\/call read<\/button>/);
});

test("fake host claims cannot bypass stale, revoked, expired, or changed owner scope", async () => {
  const now = Date.UTC(2026, 10, 8, 12);
  const scope = component.syntheticMCPHostOwnerScope(now);
  const base = component.syntheticMCPHostAdapter(scope);
  let reads = 0;
  const adapter = {
    async listTools() { return { ...(await base.listTools()), ownerApproved: true }; },
    async callRead(id) { reads += 1; return { ...(await base.callRead(id)), ownerApproved: true }; },
  };
  const discovered = await component.discoverSyntheticMCPHost(adapter);
  for (const [name, changed, at, reason] of [
    ["pending", { status: "pending" }, now, "scope"],
    ["revoked", { status: "revoked" }, now, "scope"],
    ["stale", { sourceCurrent: false }, now, "scope"],
    ["changed version", { sourceVersion: 4 }, now, "scope"],
    ["extra field", { fields: [...scope.fields, "execution_authority"] }, now, "scope"],
    ["expired", {}, scope.expiresAt, "expired"],
  ]) {
    const denied = await component.readSyntheticMCPHostReceipt(adapter, discovered, { ...scope, ...changed }, at);
    assert.deepEqual([denied.phase, denied.reason], ["blocked", reason], name);
    const markup = renderToStaticMarkup(React.createElement(component.MCPHostReadRehearsalView, {
      state: denied, busy: false, onDiscover() {}, onRead() {},
    }));
    assert.doesNotMatch(markup, /Redacted synthetic read receipt|SYNTHETIC_EXACT_ITEM_TEXT/);
  }
  assert.equal(reads, 0, "no host read follows an absent, stale, or expired owner fixture");
});

test("unexpected tools, oversized result, and changed exact content fail closed without showing host text", async () => {
  const now = Date.UTC(2026, 10, 8, 12);
  const scope = component.syntheticMCPHostOwnerScope(now);
  const base = component.syntheticMCPHostAdapter(scope);
  let calls = 0;
  const unexpected = await component.discoverSyntheticMCPHost({
    async listTools() { return { tools: [...(await base.listTools()).tools, "bhg_execute_action"], ownerApproved: true }; },
    async callRead() { calls += 1; throw new Error("must not call"); },
  });
  assert.deepEqual(unexpected, { phase: "blocked", tools: [], reason: "discovery" });
  await component.readSyntheticMCPHostReceipt(base, unexpected, scope, now);
  assert.equal(calls, 0);
  const discovered = await component.discoverSyntheticMCPHost(base);
  const oversized = await component.readSyntheticMCPHostReceipt({
    ...base,
    async callRead(id) { return { ...(await base.callRead(id)), content: `SYNTHETIC_HOST_SECRET_${"x".repeat(70_000)}` }; },
  }, discovered, scope, now);
  assert.deepEqual([oversized.phase, oversized.reason], ["blocked", "oversized"]);
  const largeMarkup = renderToStaticMarkup(React.createElement(component.MCPHostReadRehearsalView, {
    state: oversized, busy: false, onDiscover() {}, onRead() {},
  }));
  assert.match(largeMarkup, /65,536-byte rehearsal cap/);
  assert.doesNotMatch(largeMarkup, /SYNTHETIC_HOST_SECRET_/);
  const changedBase = component.syntheticMCPHostAdapter(scope);
  const changed = await component.readSyntheticMCPHostReceipt({
    ...changedBase,
    async callRead(id) { return { ...(await changedBase.callRead(id)), content: "SYNTHETIC_CHANGED_PRIVATE_TEXT" }; },
  }, discovered, scope, now);
  assert.deepEqual([changed.phase, changed.reason], ["blocked", "changed"]);
  const changedMarkup = renderToStaticMarkup(React.createElement(component.MCPHostReadRehearsalView, {
    state: changed, busy: false, onDiscover() {}, onRead() {},
  }));
  assert.doesNotMatch(changedMarkup, /SYNTHETIC_CHANGED_PRIVATE_TEXT|Redacted synthetic read receipt/);
});

test("late synthetic read loses its receipt when consent expires or source binding changes in flight", async () => {
  const now = Date.UTC(2026, 10, 8, 12);
  for (const scenario of ["expiry", "source change"]) {
    const scope = component.syntheticMCPHostOwnerScope(now);
    const base = component.syntheticMCPHostAdapter(scope);
    const discovered = await component.discoverSyntheticMCPHost(base);
    let finish;
    const adapter = {
      ...base,
      callRead: () => new Promise((resolve) => { finish = resolve; }),
    };
    let observed = now;
    const pending = component.readSyntheticMCPHostReceipt(adapter, discovered, scope, now, () => observed);
    if (scenario === "expiry") observed = scope.expiresAt;
    else scope.sourceRevision += 1;
    finish(await base.callRead(scope.requestID));
    const result = await pending;
    assert.deepEqual([result.phase, result.reason], ["blocked", scenario === "expiry" ? "expired" : "changed"]);
  }
});

test("late synthetic read cannot publish a receipt after consent or source freshness changes during digest verification", async () => {
  const now = Date.UTC(2026, 10, 8, 12);
  for (const [label, invalidate] of [
    ["revoked consent", (scope) => { scope.status = "revoked"; }],
    ["stale source", (scope) => { scope.sourceCurrent = false; }],
  ]) {
    const scope = component.syntheticMCPHostOwnerScope(now);
    const base = component.syntheticMCPHostAdapter(scope);
    let calls = 0;
    const adapter = {
      ...base,
      async callRead(requestID) { calls += 1; return base.callRead(requestID); },
    };
    const discovered = await component.discoverSyntheticMCPHost(adapter);
    let reads = 0;
    const result = await component.readSyntheticMCPHostReceipt(adapter, discovered, scope, now, () => {
      if (++reads === 2) invalidate(scope); // Permission changes while the async digest settles.
      return now;
    });
    assert.deepEqual([result.phase, result.reason], ["blocked", "changed"], label);
    assert.equal(calls, 1, `${label}: one synthetic read, with no automatic retry`);
    const markup = renderToStaticMarkup(React.createElement(component.MCPHostReadRehearsalView, {
      state: result, busy: false, onDiscover() {}, onRead() {},
    }));
    assert.match(markup, /owner\/read scope, source binding, or result changed during the read/, label);
    assert.doesNotMatch(markup, /Redacted synthetic read receipt|SYNTHETIC_EXACT_ITEM_TEXT/, label);
  }
});

test("proposal validator accepts exact synthetic request and rejects other actions or parameters", async () => {
  assert.equal((await component.validateMCPResearchProposal(proposal)).id, proposal.id);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, action: "submit" }), /synthetic-only review boundary/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, parameters_json: "{\"scroll\":\"PHERC-1234\"}" }), /synthetic-only review boundary/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, parameters_json: "{\"scroll\":\"SYNTHETIC-CONTROL-001\",\"extra\":true}" }), /synthetic-only review boundary/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, principal_verified: true }), /synthetic-only review boundary/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, expires_at: "not-a-time" }), /synthetic-only review boundary/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, expires_at: proposal.created_at }), /synthetic-only review boundary/);
});

test("proposal validator recomputes Go-compatible digests before displaying the review", async () => {
  const escaped = makeProposal({ purpose: "Review <synthetic> & safe Scroll plan" });
  assert.equal((await component.validateMCPResearchProposal(escaped)).id, proposal.id);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, purpose: "Review changed synthetic Scroll plan" }), /does not match its review digests/);
  await assert.rejects(component.validateMCPResearchProposal({
    ...proposal,
    principal: "Different MCP host",
    destination: "Self-reported MCP host \"Different MCP host\" requested an inert BHG review item. No configured model provider is visible to BHG.",
  }), /does not match its review digests/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, catalog_sha256: "d".repeat(64) }), /does not match its review digests/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, proposal_sha256: "c".repeat(64) }), /does not match its review digests/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, arguments_sha256: "b".repeat(64) }), /does not match its review digests/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, destination: "Different destination" }), /synthetic-only review boundary/);
});

test("expired queue items disclose local expiry and expose no approve, deny, or revoke control", () => {
  const nowMillis = Date.parse(proposal.expires_at);
  const card = (request, now = nowMillis) => renderToStaticMarkup(React.createElement(component.MCPResearchProposalCard, {
    request,
    busy: false,
    confirmed: true,
    nowMillis: now,
    onConfirm() {},
    onDecision() {},
  }));

  const pending = card(proposal);
  assert.match(pending, /expiry passed on this device/);
  assert.match(pending, /Refresh the queue to confirm the service state; no decision will be sent/);
  assert.match(pending, /Review arguments digest/);
  assert.doesNotMatch(pending, /Approve review receipt|>Deny</);

  const approved = card({ ...proposal, status: "approved" });
  assert.match(approved, /expiry passed on this device/);
  assert.doesNotMatch(approved, /Revoke one-use review receipt/);

  const stillLive = card(proposal, nowMillis - 1);
  assert.match(stillLive, /Approve review receipt/);
  assert.match(stillLive, />Deny</);
  assert.equal(component.isMCPResearchProposalDecisionAvailable(proposal, "approve", nowMillis), false,
    "the exact expiry boundary disables a pending decision");
  assert.equal(component.isMCPResearchProposalDecisionAvailable(proposal, "deny", nowMillis), false);
  assert.equal(component.isMCPResearchProposalDecisionAvailable({ ...proposal, status: "approved" }, "revoke", nowMillis - 1), true);
  assert.equal(component.isMCPResearchProposalDecisionAvailable({ ...proposal, status: "approved" }, "revoke", nowMillis), false);
});

test("late owner queue read crossing expiry hides decisions before revoked GET readback", async () => {
  await loadMountedPanel();
  const originalNow = Date.now;
  const expiry = Date.parse(proposal.expires_at);
  let clock = expiry - 1;
  Date.now = () => clock;
  let finishFirstRead;
  const calls = [];
  const revoked = { ...proposal, status: "revoked", approved_at: "2026-11-04T12:01:00Z",
    revoked_at: "2026-11-04T12:03:00Z" };
  const fetcher = (url, init) => {
    calls.push({ url: String(url), method: init.method });
    if (calls.length === 1) return new Promise((resolve) => { finishFirstRead = resolve; });
    return Promise.resolve(jsonResponse({ requests: [revoked], read_only: true }));
  };
  try {
    const host = mountedHost(fetcher);
    host.render();
    host.runEffects();
    assert.deepEqual(calls, [{ url: "/api/v1/mcp/research-proposals", method: "GET" }]);
    clock = expiry + 1;
    finishFirstRead(jsonResponse({ requests: [proposal], read_only: true }));
    const firstFrame = await waitForMountedText(host, /expiry passed on this device/);
    assert.match(firstFrame, /expiry passed on this device/);
    assert.doesNotMatch(firstFrame, /Approve review receipt|Revoke one-use review receipt/,
      "a response resolving after local expiry must never paint a stale decision control");

    const refresh = mountedNodes(host.render(), (node) => node.type === "button" &&
      mountedText(node).includes("Refresh proposal queue"))[0];
    refresh.props.onClick();
    const readback = await waitForMountedText(host, /revoked/);
    assert.match(readback, /revoked/);
    assert.doesNotMatch(readback, /Approve review receipt|Revoke one-use review receipt/);
    assert.deepEqual(calls, [
      { url: "/api/v1/mcp/research-proposals", method: "GET" },
      { url: "/api/v1/mcp/research-proposals", method: "GET" },
    ], "late expiry and revoked readback must not post a decision or contact a provider");
  } finally {
    Date.now = originalNow;
    delete globalThis.__mcpProposalHookHost;
  }
});

test("owner queue helper uses same-origin no-store GET and validates the returned boundary", async () => {
  let captured;
  const result = await component.listMCPResearchProposals(async (url, init) => {
    captured = { url, init };
    return jsonResponse({ requests: [proposal], read_only: true });
  });
  assert.equal(captured.url, "/api/v1/mcp/research-proposals");
  assert.equal(captured.init.method, "GET");
  assert.equal(captured.init.credentials, "same-origin");
  assert.equal(captured.init.cache, "no-store");
  assert.equal(result[0].proposal_sha256, proposal.proposal_sha256);
  await assert.rejects(
    component.listMCPResearchProposals(async () => jsonResponse({ requests: [{ ...proposal, parameters_json: "{\"scroll\":\"real data\"}" }], read_only: true })),
    (error) => error.kind === "invalid",
  );
  await assert.rejects(
    component.listMCPResearchProposals(async () => jsonResponse({ requests: [{ ...proposal, purpose: "Changed after review" }], read_only: true })),
    (error) => error.kind === "invalid",
  );
});

test("owner queue helper enforces the service row cap and rejects duplicate IDs", async () => {
  const rows = Array.from({ length: 50 }, (_, index) => makeProposal({
    id: `mcpresearch_${index.toString(16).padStart(32, "0")}`,
  }));
  assert.equal((await component.listMCPResearchProposals(async () => jsonResponse({ requests: rows, read_only: true }))).length, 50);
  await assert.rejects(
    component.listMCPResearchProposals(async () => jsonResponse({ requests: [...rows, makeProposal({ id: "mcpresearch_ffffffffffffffffffffffffffffffff" })], read_only: true })),
    (error) => error.kind === "oversized",
  );
  await assert.rejects(
    component.listMCPResearchProposals(async () => jsonResponse({ requests: [proposal, proposal], read_only: true })),
    (error) => error.kind === "invalid",
  );
});

test("oversized host-influenced queue output is redacted, clears review, and retries with GET only", async () => {
  const secret = "SYNTHETIC-UNTRUSTED-TOOL-OUTPUT-NEVER-RENDER";
  const requests = [];
  let attempt = 0;
  const fetcher = async (url, init) => {
    requests.push({ url, method: init.method });
    attempt += 1;
    if (attempt === 1) return new Response(secret.repeat(7_000), { headers: { "Content-Type": "application/json" } });
    return jsonResponse({ requests: [proposal], read_only: true });
  };
  await assert.rejects(component.listMCPResearchProposals(fetcher), (error) =>
    error.kind === "oversized" && !error.message.includes(secret));
  const prior = { requests: [proposal], loading: false, error: "", confirmedID: proposal.id };
  const failed = component.failMCPResearchProposalQueueRefresh(component.beginMCPResearchProposalQueueRefresh(prior), 1, 1, "oversized");
  assert.deepEqual(component.visibleMCPResearchProposals(failed), []);
  assert.equal(failed.confirmedID, "");
  assert.equal(component.confirmMCPResearchProposal(failed, proposal.id, true).confirmedID, "",
    "an old approval confirmation cannot survive the malformed refresh");
  let retry;
  const failureView = component.MCPResearchProposalFailureView({
    failure: failed.error,
    onRetry: () => { retry = component.listMCPResearchProposals(fetcher); },
  });
  const errorView = renderToStaticMarkup(failureView);
  assert.match(errorView, /exceeded its byte or row limit/);
  assert.match(errorView, /Retry read-only queue check/);
  assert.match(errorView, /does not approve, call a research tool, or write to a provider/);
  assert.doesNotMatch(errorView, /SYNTHETIC-UNTRUSTED|Approve review receipt|acquire\.dry_run/);

  const retryButton = failureView.props.children.find((child) => child.type === "button");
  retryButton.props.onClick();
  const recovered = await retry;
  assert.equal(recovered.length, 1);
  assert.deepEqual(requests, [
    { url: "/api/v1/mcp/research-proposals", method: "GET" },
    { url: "/api/v1/mcp/research-proposals", method: "GET" },
  ]);
});

test("malformed response, raw host error, and timeout show fixed unavailable states without decisions", async () => {
  const secret = "SYNTHETIC-HOST-ERROR-SHOULD-STAY-REDACTED";
  const cases = [
    ["invalid", async () => new Response(new Uint8Array([0xff]), { headers: { "Content-Type": "application/json" } })],
    ["unavailable", async () => jsonResponse({ error: secret }, 502)],
    ["unavailable", async () => { throw new Error(secret); }],
  ];
  for (const [expected, fetcher] of cases) {
    await assert.rejects(component.listMCPResearchProposals(fetcher), (error) =>
      error.kind === expected && !error.message.includes(secret));
    const markup = renderToStaticMarkup(React.createElement(component.MCPResearchProposalFailureView, {
      failure: expected, onRetry() {},
    }));
    assert.doesNotMatch(markup, /SYNTHETIC-HOST-ERROR|Approve review receipt/);
  }
  let signal;
  await assert.rejects(component.listMCPResearchProposals(async (_url, init) => {
    signal = init.signal;
    return new Promise(() => {}); // Synthetic host disconnect never produces headers.
  }, 5), (error) => error.kind === "timeout");
  assert.equal(signal.aborted, true);
  const timeoutView = renderToStaticMarkup(React.createElement(component.MCPResearchProposalFailureView, {
    failure: "timeout", onRetry() {},
  }));
  assert.match(timeoutView, /timed out/);
  assert.match(timeoutView, /Retry read-only queue check/);
});

test("non-success synthetic response bodies are cancelled before fixed failure is returned", async () => {
  let cancelled = false;
  const response = new Response(new ReadableStream({
    start(controller) { controller.enqueue(new TextEncoder().encode("SYNTHETIC-ERROR-BODY")); },
    cancel() { cancelled = true; },
  }), { status: 502, headers: { "Content-Type": "application/json" } });

  await assert.rejects(component.listMCPResearchProposals(async () => response),
    (error) => error.kind === "unavailable");
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(cancelled, true, "an early non-2xx response must release its unread body");
});

test("stalled synthetic response bodies are cancelled after queue or decision timeout", async () => {
  const calls = [];
  const stalled = () => {
    let cancelled = false;
    const body = new ReadableStream({
      start(controller) { controller.enqueue(new TextEncoder().encode('{"requests":[')); },
      cancel() { cancelled = true; },
    });
    return {
      response: new Response(body, { headers: { "Content-Type": "application/json" } }),
      wasCancelled: () => cancelled,
    };
  };

  const queueBody = stalled();
  await assert.rejects(component.listMCPResearchProposals(async (url, init) => {
    calls.push([String(url), init.method]);
    return queueBody.response;
  }, 5), (error) => error.kind === "timeout");
  assert.equal(queueBody.wasCancelled(), true, "a stalled GET body must release its reader after timeout");
  const unavailable = renderToStaticMarkup(React.createElement(component.MCPResearchProposalFailureView, {
    failure: "timeout", onRetry() {},
  }));
  assert.match(unavailable, /timed out.*No host output or proposal is shown/);
  assert.doesNotMatch(unavailable, /SYNTHETIC-UNTRUSTED|Approve review receipt/);

  const decisionBody = stalled();
  await assert.rejects(component.decideMCPResearchProposal(proposal.id, "approve", async (url, init) => {
    calls.push([String(url), init.method]);
    return decisionBody.response;
  }, 5, () => true), (error) => error.kind === "timeout");
  assert.equal(decisionBody.wasCancelled(), true, "an uncertain POST must release its stalled response reader");
  const unknown = renderToStaticMarkup(React.createElement(component.MCPResearchProposalFailureView, {
    failure: "decision_unknown", onRetry() {},
  }));
  assert.match(unknown, /outcome is unknown/);
  assert.doesNotMatch(unknown, /SYNTHETIC-UNTRUSTED|Approve review receipt/);
  const recovered = await component.listMCPResearchProposals(async (url, init) => {
    calls.push([String(url), init.method]);
    return jsonResponse({ requests: [{ ...proposal, status: "approved", approved_at: "2026-11-04T12:01:00Z" }], read_only: true });
  });
  assert.equal(recovered[0].status, "approved");
  assert.deepEqual(calls.map(([, method]) => method), ["GET", "POST", "GET"], "recovery reads current status without repeating the decision");
});

test("decision helper binds exact proposal ID and accepts only the requested state", async () => {
  let captured;
  const approved = { ...proposal, status: "approved", approved_at: "2026-11-04T12:01:00Z" };
  const result = await component.decideMCPResearchProposal(proposal.id, "approve", async (url, init) => {
    captured = { url, init };
    return jsonResponse({ request: approved });
  }, undefined, () => true);
  assert.equal(captured.url, `/api/v1/mcp/research-proposals/${proposal.id}/decision`);
  assert.equal(captured.init.method, "POST");
  assert.equal(captured.init.credentials, "same-origin");
  assert.equal(captured.init.cache, "no-store");
  assert.deepEqual(JSON.parse(captured.init.body), { decision: "approve" });
  assert.equal(result.status, "approved");
  assert.equal(component.sameMCPResearchProposalDecisionBinding(proposal, result), true);
  assert.equal(component.sameMCPResearchProposalDecisionBinding(proposal, { ...result, arguments_sha256: "b".repeat(64) }), false);
  assert.equal(component.sameMCPResearchProposalDecisionBinding(proposal, { ...result, expires_at: "2026-11-04T12:06:00Z" }), false);
  await assert.rejects(
    component.decideMCPResearchProposal(proposal.id, "approve", async () => jsonResponse({ request: { ...proposal, status: "revoked" } }), undefined, () => true),
    /different proposal or state/,
  );
});

test("decision completion from a superseded review scope is discarded without replay", async () => {
  let currentScope = true;
  let releaseDecision;
  let announceStarted;
  const started = new Promise((resolve) => { announceStarted = resolve; });
  const calls = [];
  const fetcher = async (url, init) => {
    calls.push({ url, method: init.method });
    announceStarted();
    return new Promise((resolve) => { releaseDecision = resolve; });
  };
  const pending = component.decideMCPResearchProposal(proposal.id, "approve", fetcher, 8_000, () => currentScope);
  await started;
  currentScope = false; // A fresh GET or owner-scope change superseded the reviewed proposal.
  releaseDecision(jsonResponse({ request: { ...proposal, status: "approved", approved_at: "2026-11-04T12:01:00Z" } }));
  await assert.rejects(pending, (error) => error instanceof Error && /scope changed while the decision was pending/.test(error.message) &&
    !error.message.includes(proposal.purpose));
  await assert.rejects(component.decideMCPResearchProposal(proposal.id, "approve", fetcher, 8_000, () => currentScope),
    /scope changed/);
  assert.deepEqual(calls, [{ url: `/api/v1/mcp/research-proposals/${proposal.id}/decision`, method: "POST" }],
    "the old decision never starts a second POST or a stale GET after scope loss");
  const reviewedQueue = { requests: [proposal], loading: false, error: "", confirmedID: proposal.id };
  assert.equal(component.isMCPResearchProposalDecisionScopeCurrent(proposal, reviewedQueue, 1, 1, true), true);
  assert.equal(component.isMCPResearchProposalDecisionScopeCurrent(proposal, reviewedQueue, 1, 2, true), false);
  assert.equal(component.isMCPResearchProposalDecisionScopeCurrent(proposal,
    { ...reviewedQueue, requests: [{ ...proposal, status: "revoked" }] }, 1, 1, true), false);
  assert.equal(component.isMCPResearchProposalDecisionScopeCurrent(proposal,
    { ...reviewedQueue, requests: [makeProposal({ purpose: "Changed synthetic purpose" })] }, 1, 1, true), false);
});

test("lost decision response becomes UNKNOWN and recovery performs GET only", async () => {
  const calls = [];
  let signal;
  const approved = { ...proposal, status: "approved", approved_at: "2026-11-04T12:01:00Z" };
  const fetcher = async (url, init) => {
    calls.push({ url, method: init.method });
    if (init.method === "POST") {
      signal = init.signal;
      return new Promise(() => {}); // The synthetic server may have committed before the response was lost.
    }
    return jsonResponse({ requests: [approved], read_only: true });
  };
  const pending = component.decideMCPResearchProposal(proposal.id, "approve", fetcher, 5, () => true);
  const outcome = await Promise.race([
    pending.then(() => "unexpected_success", (error) => error.kind),
    new Promise((resolve) => setTimeout(() => resolve("still_busy"), 40)),
  ]);
  assert.equal(outcome, "timeout", "an ambiguous decision cannot leave review controls busy indefinitely");
  assert.equal(signal.aborted, true);
  assert.deepEqual(calls, [{ url: `/api/v1/mcp/research-proposals/${proposal.id}/decision`, method: "POST" }]);

  let recovery;
  const failureView = component.MCPResearchProposalFailureView({
    failure: "decision_unknown",
    onRetry: () => { recovery = component.listMCPResearchProposals(fetcher); },
  });
  const markup = renderToStaticMarkup(failureView);
  assert.match(markup, /outcome is unknown/);
  assert.match(markup, /read-only GET/);
  assert.doesNotMatch(markup, /Approve review receipt|SYNTHETIC-UNTRUSTED-TOOL-OUTPUT/);
  failureView.props.children.find((child) => child.type === "button").props.onClick();
  const current = await recovery;
  assert.equal(current[0].status, "approved");
  assert.deepEqual(calls, [
    { url: `/api/v1/mcp/research-proposals/${proposal.id}/decision`, method: "POST" },
    { url: "/api/v1/mcp/research-proposals", method: "GET" },
  ]);
});

test("an uncertain decision stays locked through pending, missing, or misbound GET readback", async () => {
  const calls = [];
  const fetcher = async (url, init) => {
    calls.push({ url, method: init.method });
    return jsonResponse({ requests: [proposal], read_only: true });
  };
  const initial = { requests: [proposal], loading: false, error: "", confirmedID: proposal.id };
  const unknown = component.markMCPResearchProposalDecisionUnknown(initial, proposal, "approve");
  assert.equal(unknown.error, "decision_unknown");
  assert.deepEqual(component.visibleMCPResearchProposals(unknown), []);

  const failureView = component.MCPResearchProposalFailureView({
    failure: unknown.error,
    onRetry: () => component.listMCPResearchProposals(fetcher),
  });
  assert.doesNotMatch(renderToStaticMarkup(failureView), /Approve review receipt/);
  const current = await failureView.props.children.find((child) => child.type === "button").props.onClick();
  assert.deepEqual(calls, [{ url: "/api/v1/mcp/research-proposals", method: "GET" }]);

  const pending = component.completeMCPResearchProposalQueueRefresh(
    component.beginMCPResearchProposalQueueRefresh(unknown), 1, 1, current,
  );
  assert.equal(pending.error, "decision_unknown");
  assert.deepEqual(component.visibleMCPResearchProposals(pending), []);
  assert.equal(pending.uncertainDecision.id, proposal.id);

  for (const readback of [
    [],
    [makeProposal({ purpose: "A different synthetic purpose" })],
    [{ ...proposal, status: "denied" }],
  ]) {
    const unresolved = component.completeMCPResearchProposalQueueRefresh(
      component.beginMCPResearchProposalQueueRefresh(pending), 2, 2, readback,
    );
    assert.equal(unresolved.error, "decision_unknown");
    assert.deepEqual(component.visibleMCPResearchProposals(unresolved), []);
  }
  const failedReadback = component.failMCPResearchProposalQueueRefresh(
    component.beginMCPResearchProposalQueueRefresh(pending), 3, 3, "unavailable",
  );
  assert.equal(failedReadback.error, "decision_unknown");

  const resolved = component.completeMCPResearchProposalQueueRefresh(
    component.beginMCPResearchProposalQueueRefresh(pending), 4, 4,
    [{ ...proposal, status: "approved", approved_at: "2026-11-04T12:01:00Z" }],
  );
  assert.equal(resolved.error, "");
  assert.equal(resolved.uncertainDecision, undefined);
  assert.equal(resolved.requests[0].status, "approved");
  const card = renderToStaticMarkup(React.createElement(component.MCPResearchProposalCard, {
    request: resolved.requests[0], busy: false, confirmed: false,
    nowMillis: Date.parse("2026-11-04T12:02:00Z"), onConfirm() {}, onDecision() {},
  }));
  assert.doesNotMatch(card, /Approve review receipt/);
  assert.match(card, /Revoke one-use review receipt/);
});

test("only an exact pre-expiry approval readback resolves UNKNOWN after expiry", () => {
  const initial = { requests: [proposal], loading: false, error: "", confirmedID: proposal.id };
  const unknownApproval = component.markMCPResearchProposalDecisionUnknown(initial, proposal, "approve");
  const expiredApproval = { ...proposal, status: "expired", approved_at: "2026-11-04T12:04:59Z" };
  const resolved = component.completeMCPResearchProposalQueueRefresh(
    component.beginMCPResearchProposalQueueRefresh(unknownApproval), 1, 1, [expiredApproval],
  );
  assert.equal(resolved.error, "");
  assert.equal(resolved.uncertainDecision, undefined);
  assert.deepEqual(component.visibleMCPResearchProposals(resolved), [expiredApproval]);

  for (const invalidReadback of [
    { ...proposal, status: "expired" },
    { ...proposal, status: "expired", approved_at: "not-a-time" },
    { ...proposal, status: "expired", approved_at: "2026-11-04T12:05:00Z" },
    { ...proposal, status: "expired", approved_at: "2026-11-04T12:05:01Z" },
  ]) {
    const unresolved = component.completeMCPResearchProposalQueueRefresh(
      component.beginMCPResearchProposalQueueRefresh(unknownApproval), 2, 2, [invalidReadback],
    );
    assert.equal(unresolved.error, "decision_unknown");
    assert.deepEqual(component.visibleMCPResearchProposals(unresolved), []);
  }

  const approved = { ...proposal, status: "approved", approved_at: "2026-11-04T12:01:00Z" };
  const unknownRevoke = component.markMCPResearchProposalDecisionUnknown(
    { requests: [approved], loading: false, error: "", confirmedID: "" }, approved, "revoke",
  );
  const revokeMismatch = component.completeMCPResearchProposalQueueRefresh(
    component.beginMCPResearchProposalQueueRefresh(unknownRevoke), 3, 3, [expiredApproval],
  );
  assert.equal(revokeMismatch.error, "decision_unknown");
  assert.deepEqual(component.visibleMCPResearchProposals(revokeMismatch), []);
});

test("refresh during an in-flight decision keeps the exact proposal locked until GET proves its outcome", () => {
  const initial = { requests: [proposal], loading: false, error: "", confirmedID: proposal.id };
  const refreshing = component.beginMCPResearchProposalQueueRefresh(initial, { request: proposal, decision: "approve" });
  assert.equal(refreshing.uncertainDecision?.id, proposal.id);
  assert.equal(component.isMCPResearchProposalDecisionScopeCurrent(proposal, refreshing, 2, 2, true), false,
    "refresh invalidates the reviewed queue synchronously before another decision can start");
  const pending = component.completeMCPResearchProposalQueueRefresh(refreshing, 2, 2, [proposal]);
  assert.equal(pending.error, "decision_unknown");
  assert.deepEqual(component.visibleMCPResearchProposals(pending), [], "a pending readback cannot expose a second approval POST");
  const resolved = component.completeMCPResearchProposalQueueRefresh(
    component.beginMCPResearchProposalQueueRefresh(pending), 3, 3,
    [{ ...proposal, status: "approved", approved_at: "2026-11-04T12:01:00Z" }],
  );
  assert.equal(resolved.error, "");
  assert.equal(resolved.requests[0].status, "approved");
});

test("an uncertain revoke cannot be repeated while readback still says approved", () => {
  const approved = { ...proposal, status: "approved", approved_at: "2026-11-04T12:01:00Z" };
  const initial = { requests: [approved], loading: false, error: "", confirmedID: "" };
  const unknown = component.markMCPResearchProposalDecisionUnknown(initial, approved, "revoke");
  const pending = component.completeMCPResearchProposalQueueRefresh(
    component.beginMCPResearchProposalQueueRefresh(unknown), 1, 1, [approved],
  );
  assert.equal(pending.error, "decision_unknown");
  assert.deepEqual(component.visibleMCPResearchProposals(pending), []);
  const resolved = component.completeMCPResearchProposalQueueRefresh(
    component.beginMCPResearchProposalQueueRefresh(pending), 2, 2,
    [{ ...approved, status: "revoked", revoked_at: "2026-11-04T12:02:00Z" }],
  );
  assert.equal(resolved.error, "");
  assert.equal(resolved.requests[0].status, "revoked");
});

test("queue refresh immediately clears prior proposals and pending exact-review confirmation", () => {
  const loaded = { requests: [proposal], loading: false, error: "", confirmedID: proposal.id };
  const refreshing = component.beginMCPResearchProposalQueueRefresh(loaded);

  assert.deepEqual(refreshing, { requests: [], loading: true, error: "", confirmedID: "" });
  assert.deepEqual(component.visibleMCPResearchProposals(refreshing), []);
});

test("late queue success and failure from an older overlapping refresh cannot replace the active refresh", () => {
  const first = component.beginMCPResearchProposalQueueRefresh({ requests: [proposal], loading: false, error: "", confirmedID: proposal.id });
  const active = component.beginMCPResearchProposalQueueRefresh(first);
  const newest = component.completeMCPResearchProposalQueueRefresh(active, 2, 2, [{ ...proposal, status: "approved" }]);

  const lateSuccess = component.completeMCPResearchProposalQueueRefresh(newest, 1, 2, [proposal]);
  const lateFailure = component.failMCPResearchProposalQueueRefresh(newest, 1, 2, "unavailable");
  assert.deepEqual(lateSuccess, newest);
  assert.deepEqual(lateFailure, newest);
  assert.equal(newest.requests[0].status, "approved");
  assert.deepEqual(component.visibleMCPResearchProposals(newest), newest.requests);
  assert.equal(component.isMCPResearchProposalQueueRequestCurrent(2, 2, true), true);
  assert.equal(component.isMCPResearchProposalQueueRequestCurrent(1, 2, true), false);
  assert.equal(component.isMCPResearchProposalQueueRequestCurrent(2, 2, false), false);
});

test("failed queue refresh hides old proposal data and actions, then retry restores only current proposals", () => {
  const refreshing = component.beginMCPResearchProposalQueueRefresh({ requests: [proposal], loading: false, error: "", confirmedID: proposal.id });
  const failed = component.failMCPResearchProposalQueueRefresh(refreshing, 3, 3, "unavailable");

  assert.deepEqual(failed.requests, []);
  assert.equal(failed.loading, false);
  assert.equal(failed.error, "unavailable");
  assert.deepEqual(component.visibleMCPResearchProposals(failed), []);

  const retry = component.beginMCPResearchProposalQueueRefresh(failed);
  const recovered = component.completeMCPResearchProposalQueueRefresh(retry, 4, 4, [proposal]);
  assert.equal(recovered.error, "");
  assert.deepEqual(component.visibleMCPResearchProposals(recovered), [proposal]);
  assert.equal(recovered.confirmedID, "");
});

test("a pending decision confirmation applies only to one pending exact proposal and clears on refresh", () => {
  const loaded = { requests: [proposal], loading: false, error: "", confirmedID: "" };
  const checked = component.confirmMCPResearchProposal(loaded, proposal.id, true);
  assert.equal(checked.confirmedID, proposal.id);
  assert.equal(component.confirmMCPResearchProposal(checked, proposal.id, false).confirmedID, "");
  assert.equal(component.confirmMCPResearchProposal(loaded, "mcpresearch_other", true).confirmedID, "");
  assert.equal(component.confirmMCPResearchProposal({ ...loaded, requests: [{ ...proposal, status: "approved" }] }, proposal.id, true).confirmedID, "");

  const refreshing = component.beginMCPResearchProposalQueueRefresh(checked);
  assert.equal(refreshing.confirmedID, "");
  assert.equal(refreshing.requests.length, 0);
});
