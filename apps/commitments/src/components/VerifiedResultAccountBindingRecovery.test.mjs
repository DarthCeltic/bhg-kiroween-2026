import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panel;
before(async () => {
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false } });
  panel = await vite.ssrLoadModule("/src/components/VerifiedResultAccountBindingPanel.tsx");
});
after(async () => { await vite?.close(); });

const operationID = `op_${"a".repeat(32)}`;
const savedAccount = "acct-0123456789abcdef";
const changedAccount = "acct-fedcba9876543210";
const request = {
  operationID, expectedPayloadSHA256: "1".repeat(64),
  expectedReceiptID: `rcp_${"b".repeat(32)}`, expectedReceiptSHA256: "2".repeat(64),
};

function mountedPanel(initialProps) {
  let props = initialProps;
  const slots = [];
  let cursor = 0;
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
  };
  function render() {
    cursor = 0;
    const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
    const prior = internals.H;
    let element;
    try { internals.H = hooks; element = panel.default(props); }
    finally { internals.H = prior; }
    return { element, html: renderToStaticMarkup(element) };
  }
  async function settle() {
    for (let tick = 0; tick < 8; tick += 1) await new Promise((done) => setImmediate(done));
    return render();
  }
  function update(next) { props = { ...props, ...next }; return render(); }
  return { render, settle, update };
}

function find(node, match) {
  if (Array.isArray(node)) return node.map((child) => find(child, match)).find(Boolean);
  if (!React.isValidElement(node)) return undefined;
  if (match(node)) return node;
  return find(node.props.children, match);
}

function deferred() {
  let resolve;
  const promise = new Promise((res) => { resolve = res; });
  return { promise, resolve };
}

test("matching local account and query/receipt digests cannot reveal a result without authoritative merchant identity", async () => {
  const calls = [];
  const fetcher = async (path, init = {}) => {
    calls.push([init.method, path]);
    if (path === `/api/v1/execution/operations/${operationID}/approval-readiness`) {
      return Response.json({ operation_id: operationID, account_reference: savedAccount,
        status: "consumed", current: false, owner_proof_verified: true,
        read_only: true, provider_writes_enabled: false, checked_at: new Date().toISOString(),
        blockers: ["The operation is no longer awaiting this approval; the one-use authorization is not current."] });
    }
    if (path === "/api/v1/execution/paypal/sandbox-account-identity") {
      return Response.json({ configured: true, ledger_quarantined: false,
        status: { check_id: `pai_${"c".repeat(32)}`, checked_at: new Date().toISOString(),
          account_reference: savedAccount, account_type: "BUSINESS", verified_account: true,
          evidence_sha256: "3".repeat(64), query_sha256: "4".repeat(64) } });
    }
    throw new Error("unexpected route");
  };
  await assert.rejects(panel.readVerifiedResultAccountBinding(request, { fetcher }),
    /provider-authoritative merchant account reference/);
  const host = mountedPanel({ ...request, sensitiveAuthorizationAvailable: true,
    receiptChainVerified: true, fetcher });
  let shown = host.render();
  find(shown.element, (node) => node.type === "button" &&
    node.props.children === "Verify saved Sandbox account").props.onClick();
  shown = await host.settle();
  assert.match(shown.html, /provider-authoritative merchant account reference/);
  assert.match(shown.html, /Result details remain hidden/);
  assert.equal(find(shown.element, (node) => node.props.expectedReceiptID === request.expectedReceiptID), undefined);
  assert.deepEqual(calls, [1, 2].flatMap(() => [
    ["GET", `/api/v1/execution/operations/${operationID}/approval-readiness`],
    ["GET", "/api/v1/execution/paypal/sandbox-account-identity"],
  ]));
});

test("mounted saved-result account check permits one exact read and denies stale replay without merchant proof", async () => {
  const pending = deferred();
  const calls = [];
  let approvalReads = 0;
  let linkedAccount = savedAccount;
  const readiness = () => Response.json({ operation_id: operationID, account_reference: savedAccount,
    status: "consumed", current: false, owner_proof_verified: true,
    read_only: true, provider_writes_enabled: false, checked_at: new Date().toISOString(),
    blockers: ["The operation is no longer awaiting this approval; the one-use authorization is not current."] });
  const fetcher = async (path, init = {}) => {
    calls.push([init.method, path]);
    if (path === `/api/v1/execution/operations/${operationID}/approval-readiness`) {
      approvalReads += 1;
      return approvalReads === 1 ? pending.promise : readiness();
    }
    if (path === "/api/v1/execution/paypal/sandbox-account-identity") {
      return Response.json({ configured: true, ledger_quarantined: false,
        status: { check_id: `pai_${"c".repeat(32)}`, checked_at: new Date().toISOString(),
          account_reference: linkedAccount, account_type: "BUSINESS", verified_account: true,
          evidence_sha256: "3".repeat(64) } });
    }
    throw new Error("unexpected route");
  };
  const host = mountedPanel({ ...request, sensitiveAuthorizationAvailable: true,
    receiptChainVerified: true, fetcher });
  const verifyButton = (tree) => find(tree, (node) => node.type === "button" &&
    node.props.children === "Verify saved Sandbox account");
  const resultPanel = (tree) => find(tree, (node) => node.props.expectedAccountReference === savedAccount &&
    node.props.expectedReceiptID === request.expectedReceiptID);
  let shown = host.render();
  const firstButton = verifyButton(shown.element);
  firstButton.props.onClick();
  firstButton.props.onClick();
  assert.deepEqual(calls, [["GET", `/api/v1/execution/operations/${operationID}/approval-readiness`]],
    "rapid second click must not start another exact owner/account read chain");
  pending.resolve(readiness());
  shown = await host.settle();
  assert.equal(resultPanel(shown.element), undefined);
  assert.match(shown.html, /provider-authoritative merchant account reference is missing/);
  assert.equal(calls.length, 2);
  firstButton.props.onClick();
  assert.equal(calls.length, 2, "old verify handler cannot replay its consumed action");

  linkedAccount = changedAccount;
  verifyButton(shown.element).props.onClick();
  shown = await host.settle();
  assert.equal(resultPanel(shown.element), undefined);
  assert.match(shown.html, /linked Sandbox account differs from this saved operation/);
  linkedAccount = savedAccount;
  verifyButton(shown.element).props.onClick();
  shown = await host.settle();
  assert.equal(resultPanel(shown.element), undefined, "fresh local account agreement still cannot reveal a receipt without merchant proof");
  assert.match(shown.html, /provider-authoritative merchant account reference is missing/);
  assert.equal(calls.length, 6);
  assert.ok(calls.every(([method, path]) => method === "GET" &&
    (path === `/api/v1/execution/operations/${operationID}/approval-readiness` ||
      path === "/api/v1/execution/paypal/sandbox-account-identity")));
});

test("receipt binding A to B to A discards pending owner read before linked-account lookup", async () => {
  const pending = deferred();
  const calls = [];
  const fetcher = async (path, init = {}) => {
    calls.push([init.method, path]);
    if (path.endsWith("/approval-readiness")) {
      if (calls.length === 1) return pending.promise;
      return Response.json({ operation_id: operationID, account_reference: savedAccount,
        status: "consumed", current: false, owner_proof_verified: true,
        read_only: true, provider_writes_enabled: false, checked_at: new Date().toISOString(),
        blockers: ["The operation is no longer awaiting this approval; the one-use authorization is not current."] });
    }
    if (path === "/api/v1/execution/paypal/sandbox-account-identity") {
      return Response.json({ configured: true, ledger_quarantined: false,
        status: { check_id: `pai_${"c".repeat(32)}`, checked_at: new Date().toISOString(),
          account_reference: savedAccount, account_type: "BUSINESS", verified_account: true,
          evidence_sha256: "3".repeat(64) } });
    }
    throw new Error("unexpected route");
  };
  const host = mountedPanel({ ...request, sensitiveAuthorizationAvailable: true,
    receiptChainVerified: true, fetcher });
  const verifyButton = (tree) => find(tree, (node) => node.type === "button" &&
    node.props.children === "Verify saved Sandbox account");
  const resultPanel = (tree) => find(tree, (node) => node.props.expectedAccountReference === savedAccount);
  let shown = host.render();
  verifyButton(shown.element).props.onClick();
  host.update({ expectedReceiptSHA256: "4".repeat(64) });
  shown = host.update({ expectedReceiptSHA256: request.expectedReceiptSHA256 });
  assert.equal(resultPanel(shown.element), undefined);
  pending.resolve(Response.json({ operation_id: operationID, account_reference: savedAccount,
    status: "consumed", current: false, owner_proof_verified: true,
    read_only: true, provider_writes_enabled: false, checked_at: new Date().toISOString(),
    blockers: ["The operation is no longer awaiting this approval; the one-use authorization is not current."] }));
  shown = await host.settle();
  assert.equal(resultPanel(shown.element), undefined, "old account proof cannot reappear after exact receipt A to B to A");
  assert.equal(calls.length, 1, "stale pending read stops before the linked-account GET");
  verifyButton(shown.element).props.onClick();
  shown = await host.settle();
  assert.equal(resultPanel(shown.element), undefined, "a fresh exact-key check cannot replace missing merchant proof");
  assert.match(shown.html, /provider-authoritative merchant account reference is missing/);
  assert.equal(calls.length, 3);
  assert.ok(calls.every(([method]) => method === "GET"));
});

test("saved result metadata check stays blocked across receipt or owner boundary loss", async (t) => {
  for (const boundary of ["receiptChainVerified", "sensitiveAuthorizationAvailable"]) {
    await t.test(boundary, async () => {
      const calls = [];
      let linkedAccount = savedAccount;
      const fetcher = async (path, init = {}) => {
        calls.push([init.method, path]);
        assert.equal(init.method, "GET");
        assert.equal(init.credentials, "same-origin");
        assert.equal(init.cache, "no-store");
        if (path === `/api/v1/execution/operations/${operationID}/approval-readiness`) {
          return Response.json({ operation_id: operationID, account_reference: savedAccount,
            status: "consumed", current: false, owner_proof_verified: true,
            read_only: true, provider_writes_enabled: false, checked_at: new Date().toISOString(),
            blockers: ["The operation is no longer awaiting this approval; the one-use authorization is not current."] });
        }
        if (path === "/api/v1/execution/paypal/sandbox-account-identity") {
          return Response.json({ configured: true, ledger_quarantined: false,
            status: { check_id: `pai_${"c".repeat(32)}`, checked_at: new Date().toISOString(),
              account_reference: linkedAccount, account_type: "BUSINESS", verified_account: true,
              evidence_sha256: "3".repeat(64) } });
        }
        throw new Error("unexpected route");
      };
      const host = mountedPanel({ ...request, sensitiveAuthorizationAvailable: true,
        receiptChainVerified: true, fetcher });
      let shown = host.render();
      const verifyButton = (tree) => find(tree, (node) => node.type === "button" &&
        node.props.children === "Verify saved Sandbox account");
      const resultPanel = (tree) => find(tree, (node) => node.props.expectedAccountReference === savedAccount &&
        node.props.expectedReceiptID === request.expectedReceiptID);
      assert.equal(resultPanel(shown.element), undefined);
      verifyButton(shown.element).props.onClick();
      shown = await host.settle();
      assert.equal(resultPanel(shown.element), undefined, "local metadata alone cannot reveal the result");
      assert.match(shown.html, /provider-authoritative merchant account reference is missing/);
      assert.equal(calls.length, 2);

      shown = host.update({ [boundary]: false });
      assert.equal(resultPanel(shown.element), undefined);
      assert.match(shown.html, /Result details remain hidden/);
      linkedAccount = changedAccount;
      shown = host.update({ [boundary]: true });
      assert.equal(resultPanel(shown.element), undefined,
        "restoring the boundary must not reuse a pre-restart account match");
      assert.equal(calls.length, 2, "availability recovery alone must not make a provider or metadata request");
      verifyButton(shown.element).props.onClick();
      shown = await host.settle();
      assert.equal(resultPanel(shown.element), undefined);
      assert.match(shown.html, /linked Sandbox account differs from this saved operation/);
      assert.equal(calls.length, 4, "fresh owner-gated reads find the changed account");
      assert.ok(calls.every(([method, path]) => method === "GET" &&
        !/\/create|\/dispatch|\/send|\/payment|\/reconcile/.test(path)));
    });
  }
});
