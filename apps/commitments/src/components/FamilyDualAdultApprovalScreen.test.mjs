import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { Window } from "happy-dom";
import { createServer } from "vite";

let vite;
let approvalClient;
let screen;

before(async () => {
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent", server: { middlewareMode: true, ws: false } });
  approvalClient = await vite.ssrLoadModule("/src/components/family-dual-adult-approval-client.ts");
  screen = await vite.ssrLoadModule("/src/components/FamilyDualAdultApprovalScreen.tsx");
});

after(async () => {
  await vite?.close();
});

const contract = "bhg.family-dual-adult-approval.v1";
const basePath = "/api/v1/family-sharing/v1/dual-adult-approvals";
const requesterID = "adult-synth-requester";
const approverID = "adult-synth-owner";
const requesterDeviceID = `fdevice_${"1".repeat(32)}`;
const approverDeviceID = `fdevice_${"2".repeat(32)}`;
const requesterCompartmentID = `fcomp_${"3".repeat(32)}`;
const approverCompartmentID = `fcomp_${"4".repeat(32)}`;
const operationID = `fsyncop_${"5".repeat(32)}`;
const itemID = `fitem_${"6".repeat(32)}`;
const approvalID = `fdualapproval_${"7".repeat(32)}`;
const requesterConsentID = `fdualconsent_${"8".repeat(32)}`;
const approverConsentID = `fdualconsent_${"9".repeat(32)}`;
const contentDigest = "a".repeat(64);
// Keep ordinary lifecycle fixtures active against the client's real wall clock;
// the dedicated expiry case below advances exactly to this fixed boundary.
const createdAt = "2099-11-05T12:00:00.000Z";
const expiresAt = "2099-11-05T12:02:00.000Z";
const now = new Date("2099-11-05T12:01:00.000Z");

function request(overrides = {}) {
  return {
    approver_adult_id: approverID,
    requester_device_id: requesterDeviceID,
    approver_device_id: approverDeviceID,
    item_compartment_id: approverCompartmentID,
    operation_id: operationID,
    item_id: itemID,
    base_version: 4,
    expected_content_sha256: contentDigest,
    purpose: "Review one exact synthetic correction",
    proposed_title: "SYNTHETIC_REVISED_TITLE",
    proposed_body: "Synthetic corrected content, for review only.",
    ...overrides,
  };
}

async function approval(state = "pending", overrides = {}) {
  const value = {
    id: approvalID,
    requester_adult_id: requesterID,
    approver_adult_id: approverID,
    requester_device_id: requesterDeviceID,
    approver_device_id: approverDeviceID,
    requester_compartment_id: requesterCompartmentID,
    approver_compartment_id: approverCompartmentID,
    operation_id: operationID,
    item_id: itemID,
    base_version: 4,
    expected_content_sha256: contentDigest,
    purpose: "Review one exact synthetic correction",
    proposed_title: "SYNTHETIC_REVISED_TITLE",
    proposed_body: "Synthetic corrected content, for review only.",
    action_sha256: "0".repeat(64),
    requester_consent: {
      id: requesterConsentID,
      adult_id: requesterID,
      device_id: requesterDeviceID,
      compartment_id: requesterCompartmentID,
      purpose: "Review one exact synthetic correction",
      action_sha256: "0".repeat(64),
      state: "confirmed",
      confirmed_at: createdAt,
      expires_at: expiresAt,
    },
    state,
    created_at: createdAt,
    expires_at: expiresAt,
    ...(state === "approved" || state === "consumed" ? {
      approved_at: "2099-11-05T12:00:20.000Z",
      approver_consent: {
        id: approverConsentID,
        adult_id: approverID,
        device_id: approverDeviceID,
        compartment_id: approverCompartmentID,
        purpose: "Review one exact synthetic correction",
        action_sha256: "0".repeat(64),
        state: "confirmed",
        confirmed_at: "2099-11-05T12:00:20.000Z",
        expires_at: expiresAt,
      },
    } : {}),
    ...(state === "consumed" ? { consumed_at: "2099-11-05T12:00:30.000Z" } : {}),
    ...(state === "cancelled" ? { cancelled_at: "2099-11-05T12:00:30.000Z", cancelled_by_adult_id: requesterID } : {}),
    ...(state === "revoked" ? { revoked_at: "2099-11-05T12:00:30.000Z" } : {}),
    ...overrides,
  };
  value.action_sha256 = await approvalClient.familyDualAdultApprovalDigest(value);
  value.requester_consent.action_sha256 = value.action_sha256;
  if (value.approver_consent) value.approver_consent.action_sha256 = value.action_sha256;
  return value;
}

function receipt(value) {
  return {
    contract_version: contract,
    approval_id: value.id,
    requester_adult_id: value.requester_adult_id,
    approver_adult_id: value.approver_adult_id,
    requester_device_id: value.requester_device_id,
    approver_device_id: value.approver_device_id,
    requester_compartment_id: value.requester_compartment_id,
    approver_compartment_id: value.approver_compartment_id,
    operation_id: value.operation_id,
    item_id: value.item_id,
    base_version: value.base_version,
    action_sha256: value.action_sha256,
    consumed_at: "2099-11-05T12:01:10.000Z",
  };
}

function response(payload, status = 200) {
  return new Response(JSON.stringify(payload), { status, headers: { "Content-Type": "application/json" } });
}

test("browser action digest matches the Go contract golden vector, including Go JSON escaping", async () => {
  const vector = {
    requester_adult_id: requesterID,
    approver_adult_id: approverID,
    requester_device_id: requesterDeviceID,
    approver_device_id: approverDeviceID,
    requester_compartment_id: requesterCompartmentID,
    approver_compartment_id: approverCompartmentID,
    purpose: "Review <&>\u2028",
    operation_id: operationID,
    item_id: itemID,
    base_version: 4,
    expected_content_sha256: contentDigest,
    proposed_title: "TITLE<&>",
    proposed_body: "Body\nline\tend\u2029",
  };
  assert.equal(await approvalClient.familyDualAdultApprovalDigest(vector), "9555b6537c71110e1a74144117f1bd4d990b785774d530e2a4ace5f75b620006");
});

function rendered(value, initialReceipt = null, nowFn = () => now) {
  return renderToStaticMarkup(React.createElement(screen.FamilyDualAdultApprovalScreen, {
    request: request(),
    client: { requester: {}, approver: {} },
    initialApproval: value,
    initialReceipt,
    now: nowFn,
  }));
}

test("late prepare response cannot attach after the reviewed request changes away and back", async () => {
  const dom = new Window({ url: "http://localhost/" });
  const globalValues = {
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    MutationObserver: dom.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
  };
  const originalDescriptors = new Map();
  for (const [key, value] of Object.entries(globalValues)) {
    originalDescriptors.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  let root;
  try {
    const { createRoot } = await import("react-dom/client");
    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    root = createRoot(container);
    const originalRequest = request();
    const changedRequest = request({ proposed_title: "A different synthetic action" });
    const prepared = await approval("pending");
    let resolvePrepare;
    const pendingPrepare = new Promise((resolve) => { resolvePrepare = resolve; });
    const client = { requester: { prepare: async () => pendingPrepare }, approver: {} };
    const render = (value) => React.createElement(screen.FamilyDualAdultApprovalScreen, {
      request: value, client, now: () => now,
    });

    await React.act(async () => { root.render(render(originalRequest)); });
    const checkbox = container.querySelector('input[type="checkbox"]');
    const prepareButton = [...container.querySelectorAll("button")].find((item) => item.textContent.includes("Prepare exact challenge"));
    assert.ok(checkbox && prepareButton, "the exact-action review and prepare controls render");
    await React.act(async () => { checkbox.click(); });
    assert.equal(prepareButton.disabled, false, "the reviewed synthetic request enables prepare");
    await React.act(async () => { prepareButton.click(); });

    await React.act(async () => { root.render(render(changedRequest)); });
    await React.act(async () => { root.render(render(originalRequest)); });
    resolvePrepare(prepared);
    await React.act(async () => { await pendingPrepare; await new Promise((resolve) => setTimeout(resolve, 0)); });

    assert.doesNotMatch(container.textContent, new RegExp(approvalID), "the stale response is not attached to the returned request");
    assert.equal(container.querySelector('input[type="checkbox"]').checked, false, "the earlier review confirmation does not survive request changes");
    assert.equal([...container.querySelectorAll("button")].find((item) => item.textContent.includes("Prepare exact challenge")).disabled, true,
      "the returned request needs a fresh review");
  } finally {
    if (root) await React.act(async () => { root.unmount(); });
    for (const [key, descriptor] of originalDescriptors) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    dom.close();
  }
});

test("success prepares, approves and consumes one exact action through separate injected sessions", async () => {
  const pending = await approval("pending");
  const approved = await approval("approved");
  const calls = [];
  const requesterFetch = async (path, init = {}) => {
    calls.push({ session: "requester", path: String(path), init });
    if (init.method === "GET") return response({ contract_version: contract, approval: approved });
    if (String(path) === basePath) return response({ contract_version: contract, approval: pending }, 201);
    if (String(path).endsWith("/consume")) return response({ contract_version: contract, receipt: receipt(approved) });
    return response({}, 404);
  };
  const approverFetch = async (path, init = {}) => {
    calls.push({ session: "approver", path: String(path), init });
    if (init.method === "GET") return response({ contract_version: contract, approval: pending });
    if (String(path).endsWith("/approve")) return response({ contract_version: contract, approval: approved });
    return response({}, 404);
  };
  const client = approvalClient.createFamilyDualAdultApprovalClient(requesterFetch, approverFetch);

  const prepared = await client.requester.prepare(request(), true);
  const accepted = await client.approver.approve(prepared.id, approverDeviceID, prepared.action_sha256, true);
  const oneUseReceipt = await client.requester.consume(accepted.id, requesterDeviceID, accepted.action_sha256, true);

  assert.equal(prepared.state, "pending");
  assert.equal(accepted.state, "approved");
  assert.equal(oneUseReceipt.approval_id, approved.id);
  assert.equal(oneUseReceipt.action_sha256, approved.action_sha256);
  assert.deepEqual(calls.map((call) => [call.session, call.path, call.init.method]), [
    ["requester", basePath, "POST"],
    ["approver", `${basePath}/${approvalID}`, "GET"],
    ["approver", `${basePath}/${approvalID}/approve`, "POST"],
    ["requester", `${basePath}/${approvalID}`, "GET"],
    ["requester", `${basePath}/${approvalID}/consume`, "POST"],
  ]);
  const preparePayload = JSON.parse(calls[0].init.body);
  assert.equal(preparePayload.confirm_exact_action, true);
  assert.equal(preparePayload.approver_adult_id, approverID);
  assert.equal(preparePayload.requester_adult_id, undefined, "the requester identity is resolved by its bound session, not a client claim");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");

  const consumed = { ...approved, state: "consumed", consumed_at: oneUseReceipt.consumed_at };
  const html = rendered(consumed, oneUseReceipt);
  assert.match(html, /Synthetic · non-durable/);
  assert.match(html, /Review one exact synthetic correction/);
  assert.match(html, new RegExp(approved.action_sha256));
  assert.match(html, /Requester participant/);
  assert.match(html, /Item owner \/ approver participant/);
  assert.match(html, /One-use synthetic receipt/);
  assert.match(html, /does not prove a Passport change or provider action/);
});

test("mismatched action fields are rejected even when the service returns a valid-looking envelope", async () => {
  const original = await approval("pending");
  const changed = { ...original, proposed_body: "Different content returned by the service" };
  const client = approvalClient.createFamilyDualAdultApprovalClient(async () => response({ contract_version: contract, approval: changed }), async () => response({}));
  await assert.rejects(client.requester.prepare(request(), true), (error) => error.status === 502 && /digest does not match/.test(error.message));
});

test("stale item version blocks the approver transition and reports conflict guidance", async () => {
	const pending = await approval("pending");
	const calls = [];
	const approver = approvalClient.createFamilyDualAdultApprovalSessionClient(async (path, init = {}) => {
		calls.push([String(path), init.method]);
		if (init.method === "GET") return response({ contract_version: contract, approval: pending });
		return response({ error: "stale base version" }, 409);
	});
	await assert.rejects(approver.approve(approvalID, approverDeviceID, pending.action_sha256, true), (error) => {
		assert.equal(error.status, 409);
		assert.match(approvalClient.familyDualAdultApprovalErrorMessage(error), /source version, consent, or replay state changed/);
		return true;
	});
	assert.deepEqual(calls, [[`${basePath}/${approvalID}`, "GET"], [`${basePath}/${approvalID}/approve`, "POST"]]);
});

test("an uncertain owner approval reloads the exact challenge once and never retries the write", async () => {
  const pending = await approval("pending");
  const approved = await approval("approved");
  const calls = [];
  let reads = 0;
  const owner = approvalClient.createFamilyDualAdultApprovalSessionClient(async (path, init = {}) => {
    calls.push([String(path), init.method]);
    if (init.method === "GET") {
      reads += 1;
      return response({ contract_version: contract, approval: reads === 1 ? pending : approved });
    }
    throw new Error("synthetic response lost after service transition");
  });

  const outcome = await screen.familyDualAdultWriteWithReadback(
    pending,
    () => owner.approve(approvalID, approverDeviceID, pending.action_sha256, true),
    () => owner.read(approvalID),
  );

  assert.equal(outcome.kind, "reloaded");
  assert.equal(outcome.current.state, "approved");
  assert.equal(screen.familyDualAdultApprovalSameExactAction(pending, outcome.current), true);
  assert.deepEqual(calls, [
    [`${basePath}/${approvalID}`, "GET"],
    [`${basePath}/${approvalID}/approve`, "POST"],
    [`${basePath}/${approvalID}`, "GET"],
  ]);
  assert.equal(calls.filter(([, method]) => method === "POST").length, 1);
});

test("uncertain action with changed source scope or unavailable readback remains blocked", async () => {
  const pending = await approval("pending");
  const changed = await approval("pending", { base_version: pending.base_version + 1 });
  const calls = [];
  let reads = 0;
  const owner = approvalClient.createFamilyDualAdultApprovalSessionClient(async (path, init = {}) => {
    calls.push([String(path), init.method]);
    if (init.method === "GET") {
      reads += 1;
      return response({ contract_version: contract, approval: reads === 1 ? pending : changed });
    }
    throw new Error("synthetic response lost");
  });
  const changedOutcome = await screen.familyDualAdultWriteWithReadback(
    pending,
    () => owner.approve(approvalID, approverDeviceID, pending.action_sha256, true),
    () => owner.read(approvalID),
  );
  assert.equal(changedOutcome.kind, "blocked");
  assert.deepEqual(calls.map(([, method]) => method), ["GET", "POST", "GET"]);

  const unavailableOutcome = await screen.familyDualAdultWriteWithReadback(
    pending,
    async () => { throw new Error("write uncertain"); },
    async () => { throw new Error("read unavailable"); },
  );
  assert.equal(unavailableOutcome.kind, "blocked");
  assert.equal("current" in unavailableOutcome, false);
});

test("an uncertain one-use consume reloads consumed state without inventing a receipt", async () => {
  const approved = await approval("approved");
  const consumed = await approval("consumed");
  const calls = [];
  let reads = 0;
  const requester = approvalClient.createFamilyDualAdultApprovalSessionClient(async (path, init = {}) => {
    calls.push([String(path), init.method]);
    if (init.method === "GET") {
      reads += 1;
      return response({ contract_version: contract, approval: reads === 1 ? approved : consumed });
    }
    throw new Error("synthetic receipt response lost after consume");
  });

  const outcome = await screen.familyDualAdultWriteWithReadback(
    approved,
    () => requester.consume(approvalID, requesterDeviceID, approved.action_sha256, true),
    () => requester.read(approvalID),
  );

  assert.equal(outcome.kind, "reloaded");
  assert.equal(outcome.current.state, "consumed");
  assert.equal("receipt" in outcome, false);
  assert.deepEqual(calls.map(([, method]) => method), ["GET", "POST", "GET"]);
  assert.equal(calls.filter(([, method]) => method === "POST").length, 1);
  const html = rendered(consumed);
  assert.match(html, /This challenge was consumed\. No receipt is available in this view; replay is denied\./);
  assert.doesNotMatch(html, /One-use synthetic receipt/);
});

test("expiry is rendered as terminal and disables approval, cancel, revoke and consume", async () => {
  const pending = await approval("pending");
  const afterExpiry = new Date(expiresAt);
  const html = rendered(pending, null, () => afterExpiry);
  assert.match(html, /<strong class="is-expired">expired<\/strong>/);
  assert.match(html, /This challenge expired/);
  assert.doesNotMatch(html, /Approve in owner session/);
  assert.doesNotMatch(html, /Consume one-use rehearsal receipt/);
});

test("cancellation returns and renders a terminal challenge state", async () => {
  const pending = await approval("pending");
  const cancelled = await approval("cancelled");
  const calls = [];
  const client = approvalClient.createFamilyDualAdultApprovalClient(async (path, init = {}) => {
    calls.push([String(path), init]);
    if (init.method === "GET") return response({ contract_version: contract, approval: pending });
    if (String(path).endsWith("/cancel")) return response({ contract_version: contract, approval: cancelled });
    return response({}, 404);
  }, async () => response({}));
  const result = await client.requester.cancel(approvalID, requesterDeviceID, pending.action_sha256, true);
  assert.equal(result.state, "cancelled");
  assert.equal(calls[1][0], `${basePath}/${approvalID}/cancel`);
  const html = rendered(cancelled);
  assert.match(html, /<strong class="is-cancelled">cancelled<\/strong>/);
  assert.match(html, /cannot be reused/);
});

test("consent revocation uses the exact consent ID and renders revoked state", async () => {
  const approved = await approval("approved");
  const revoked = await approval("revoked", { requester_consent: { ...approved.requester_consent, state: "revoked" } });
  const calls = [];
  const client = approvalClient.createFamilyDualAdultApprovalClient(async (path, init = {}) => {
    calls.push([String(path), init]);
    if (init.method === "GET") return response({ contract_version: contract, approval: approved });
    return response({ contract_version: contract, approval: revoked });
  }, async () => response({}));
  const result = await client.requester.revokeConsent(approvalID, requesterDeviceID, requesterConsentID, true);
  assert.equal(result.state, "revoked");
  assert.equal(calls[1][0], `${basePath}/${approvalID}/revoke-consent`);
  assert.equal(JSON.parse(calls[1][1].body).consent_id, requesterConsentID);
  assert.match(rendered(revoked), /A participant revoked consent/);
});

test("replay of a consumed action is rejected and never yields a second receipt", async () => {
  const approved = await approval("approved");
  let receiptCount = 0;
  const requester = approvalClient.createFamilyDualAdultApprovalSessionClient(async (path, init = {}) => {
    if (init.method === "GET") return response({ contract_version: contract, approval: approved });
    receiptCount += 1;
    return receiptCount === 1 ? response({ contract_version: contract, receipt: receipt(approved) }) : response({ error: "replay" }, 409);
  });
  assert.equal((await requester.consume(approvalID, requesterDeviceID, approved.action_sha256, true)).approval_id, approvalID);
  await assert.rejects(requester.consume(approvalID, requesterDeviceID, approved.action_sha256, true), (error) => error.status === 409);
  assert.equal(receiptCount, 2);
});

test("a third participant receives no challenge details and gets neutral unavailable guidance", async () => {
  const thirdSession = approvalClient.createFamilyDualAdultApprovalSessionClient(async () => response({ error: "not found" }, 404));
  await assert.rejects(thirdSession.read(approvalID), (error) => {
    assert.equal(error.status, 404);
    assert.match(approvalClient.familyDualAdultApprovalErrorMessage(error), /unavailable to the current participant/);
    assert.match(approvalClient.familyDualAdultApprovalErrorMessage(error), /third participant receives no challenge details/);
    return true;
  });
});
