import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let rehearsal;
let familySharingPanel;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  rehearsal = await vite.ssrLoadModule("/src/components/FamilyDeviceApprovalRehearsal.tsx");
  familySharingPanel = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const contract = "bhg.family-device-approval.v1";
const api = "/api/v1/family-sharing/v1/device-approvals";
const familyAPI = "/api/v1/family-sharing/v1";
const syncContract = "bhg.family-device-sync.v2";
const approval = {
  id: "fapproval_00000000000000000000000000000001",
  adult_id: "adult-synth-a",
  requester_device_id: "fdevice_00000000000000000000000000000001",
  approver_device_id: "fdevice_00000000000000000000000000000002",
  operation_id: "fsyncop_00000000000000000000000000000001",
  item_id: "fitem_00000000000000000000000000000001",
  base_version: 4,
  expected_content_sha256: "a".repeat(64),
  proposed_title: "SYNTHETIC_APPROVED_TITLE",
  proposed_body: "Synthetic exact replacement wording",
  action_sha256: "29f640504b6a3c97860cc6932f255009347c0a6696be0935d9631ab11a8b451d",
  state: "pending",
  created_at: "2026-11-04T20:00:00Z",
  expires_at: "2026-11-04T20:02:00Z",
};

function response(payload, status = 200) {
  return new Response(JSON.stringify(payload), { status, headers: { "Content-Type": "application/json" } });
}

function familyOverview(itemOverrides = {}) {
  return {
    contract_version: "bhg.family-sharing.v1",
    adult_id: approval.adult_id,
    compartment_id: "fcompartment_synth_00000000000000000000000000000001",
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified",
    device_pairing: "synthetic_records_only",
    revision: 3,
    sync_cursor: 9,
    items: [{
      id: approval.item_id,
      compartment_id: "fcompartment_synth_00000000000000000000000000000001",
      title: "Synthetic current item",
      content_sha256: approval.expected_content_sha256,
      version: approval.base_version,
      created_at: "2026-11-04T19:00:00Z",
      ...itemOverrides,
    }],
    devices: [],
    incoming_invitations: [],
    outgoing_invitations: [],
    incoming_grants: [],
    outgoing_grants: [],
  };
}

async function syntheticContentDigest(title, body) {
  const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(`${title}\0${body}`));
  return Array.from(new Uint8Array(digest), (value) => value.toString(16).padStart(2, "0")).join("");
}

test("action digest matches Go canonical JSON golden vectors and detects changed fields", async () => {
  assert.equal(await rehearsal.familyDeviceApprovalActionDigest(approval), "29f640504b6a3c97860cc6932f255009347c0a6696be0935d9631ab11a8b451d");
  assert.equal(await rehearsal.familyDeviceApprovalActionDigestMatches(approval), true);

  const escaped = {
    ...approval,
    proposed_title: "TITLE <&>\u2028",
    proposed_body: "Line 1\nLine 2 <&>\u2029",
    action_sha256: "1b7a403fa31ab45b2f29844cbe63bd66cc45036074b177c3cb5ec6aa06c0b529",
  };
  assert.equal(await rehearsal.familyDeviceApprovalActionDigest(escaped), escaped.action_sha256, "Go encoding/json HTML and line-separator escaping remains byte-for-byte compatible");
  assert.equal(await rehearsal.familyDeviceApprovalActionDigestMatches(escaped), true);
  assert.equal(await rehearsal.familyDeviceApprovalActionDigestMatches({ ...approval, proposed_body: "Changed under the old digest" }), false);
  assert.equal(await rehearsal.familyDeviceApprovalActionDigestMatches({ ...approval, action_sha256: "c".repeat(64) }), false);
});

test("challenge read rejects altered action data and approval refuses a bad local digest before POST", async () => {
  const altered = { ...approval, proposed_body: "Changed after the Go action digest was computed" };
  const alteredFetcher = async () => response({ contract_version: contract, approval: altered });
  await assert.rejects(
    rehearsal.readFamilyDeviceApproval(approval.id, alteredFetcher),
    (error) => error.status === 502 && /digest that does not bind its exact action fields/.test(error.message),
  );
  await assert.rejects(
    rehearsal.readFamilyDeviceApprovalByOperation(approval.operation_id, alteredFetcher),
    (error) => error.status === 502 && /digest that does not bind its exact action fields/.test(error.message),
  );

  let postCalls = 0;
  await assert.rejects(rehearsal.approveFamilyDeviceAction(altered, altered.approver_device_id, true, async () => {
    postCalls += 1;
    return response({ contract_version: contract, approval: { ...altered, state: "approved" } });
  }), (error) => error.status === 502 && /No approval request was sent/.test(error.message));
  assert.equal(postCalls, 0, "a mismatched digest is rejected before the approval write");
});

function familyOverviewWithDevices(itemOverrides = {}, { requester = {}, approver = {}, overview = {} } = {}) {
  const current = familyOverview(itemOverrides);
  return {
    ...current,
    ...overview,
    devices: [
      {
        id: approval.requester_device_id,
        adult_id: approval.adult_id,
        compartment_id: current.compartment_id,
        state: "active",
        ...requester,
      },
      {
        id: approval.approver_device_id,
        adult_id: approval.adult_id,
        compartment_id: current.compartment_id,
        state: "active",
        ...approver,
      },
    ],
  };
}

test("device identity precondition binds one exact synthetic challenge and blocks unpaired, revoked, offline, and stale records", () => {
  const binding = {
    adult_id: approval.adult_id,
    requester_device_id: approval.requester_device_id,
    approver_device_id: approval.approver_device_id,
    item_id: approval.item_id,
    base_version: approval.base_version,
    expected_content_sha256: approval.expected_content_sha256,
  };
  const current = familyOverviewWithDevices();
  const ready = rehearsal.assessFamilyDeviceApprovalIdentityPrecondition(binding, current, true);
  assert.deepEqual(ready, {
    state: "ready",
    ready: true,
    message: "The fresh overview confirms two active synthetic device records and the exact item checkpoint for this adult and compartment.",
  });
  const readyMarkup = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalIdentityPreconditionNotice, {
    binding,
    overview: current,
    overviewCurrent: true,
    challengeID: approval.id,
    actionSHA256: approval.action_sha256,
  }));
  assert.match(readyMarkup, /Synthetic device record check is current/);
  assert.match(readyMarkup, new RegExp(approval.id));
  assert.match(readyMarkup, new RegExp(approval.adult_id));
  assert.match(readyMarkup, new RegExp(approval.requester_device_id));
  assert.match(readyMarkup, new RegExp(approval.approver_device_id));
  assert.match(readyMarkup, new RegExp(approval.action_sha256));
  assert.match(readyMarkup, /does not prove native device pairing/);
  assert.match(readyMarkup, /two separately authenticated adults/);

  const missingRequester = familyOverviewWithDevices();
  missingRequester.devices = missingRequester.devices.filter((device) => device.id !== approval.requester_device_id);
  const cases = [
    { name: "offline or stale overview", overview: current, overviewCurrent: false, state: "offline", text: /unavailable or offline/ },
    { name: "no current device record means unpaired", overview: missingRequester, overviewCurrent: true, state: "unpaired", text: /absent from the current owner overview.*unpaired or unavailable/ },
    { name: "explicit non-active unpaired state", overview: familyOverviewWithDevices({}, { requester: { state: "unpaired" } }), overviewCurrent: true, state: "unpaired", text: /inactive record is treated as unpaired or unavailable/ },
    { name: "revoked approver record", overview: familyOverviewWithDevices({}, { approver: { state: "revoked" } }), overviewCurrent: true, state: "revoked", text: /device record.*revoked/ },
    { name: "approver moved outside the adult compartment", overview: familyOverviewWithDevices({}, { approver: { compartment_id: "fcomp_other_synthetic" } }), overviewCurrent: true, state: "scope_changed", text: /no longer belongs to this adult's current compartment/ },
    { name: "stale exact item version", overview: familyOverviewWithDevices({ version: approval.base_version + 1 }), overviewCurrent: true, state: "stale_item", text: /version or digest no longer matches/ },
    { name: "changed item digest", overview: familyOverviewWithDevices({ content_sha256: "b".repeat(64) }), overviewCurrent: true, state: "stale_item", text: /version or digest no longer matches/ },
  ];

  for (const testCase of cases) {
    const result = rehearsal.assessFamilyDeviceApprovalIdentityPrecondition(binding, testCase.overview, testCase.overviewCurrent);
    assert.equal(result.state, testCase.state, testCase.name);
    assert.equal(result.ready, false, testCase.name);
    assert.match(result.message, testCase.text, testCase.name);
    const markup = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalIdentityPreconditionNotice, {
      binding,
      overview: testCase.overview,
      overviewCurrent: testCase.overviewCurrent,
      challengeID: approval.id,
    }));
    assert.match(markup, /role="alert"/, testCase.name);
    assert.equal(rehearsal.canProceedWithFamilyDeviceApproval({
      state: "pending",
      baseMatches: true,
      participantsActive: result.ready,
      confirmed: true,
      busy: false,
      expiresAt: approval.expires_at,
      actionSHA256: approval.action_sha256,
      now: Date.parse("2026-11-04T20:01:00Z"),
    }), false, `${testCase.name} cannot enter the approve path`);
  }
});

test("exact preparation review is bound to the selected action, devices, compartment, and item checkpoint", () => {
  const overview = familyOverviewWithDevices();
  const base = {
    adultID: approval.adult_id,
    ownerCompartmentID: overview.compartment_id,
    requesterDeviceID: approval.requester_device_id,
    requesterCompartmentID: overview.devices[0].compartment_id,
    approverDeviceID: approval.approver_device_id,
    approverCompartmentID: overview.devices[1].compartment_id,
    itemID: approval.item_id,
    itemCompartmentID: overview.items[0].compartment_id,
    itemVersion: overview.items[0].version,
    itemContentSHA256: overview.items[0].content_sha256,
    title: approval.proposed_title,
    body: approval.proposed_body,
  };
  const reviewedKey = rehearsal.familyDeviceApprovalReviewKey(base);
  assert.equal(rehearsal.familyDeviceApprovalReviewIsCurrent(reviewedKey, rehearsal.familyDeviceApprovalReviewKey({ ...base, title: `${base.title} ` })), true,
    "displayed whitespace that prepare trims does not change the bound action");

  const changes = [
    ["adult", { adultID: "adult-synth-other" }],
    ["owner compartment", { ownerCompartmentID: "fcomp-synthetic-other" }],
    ["requester device", { requesterDeviceID: "fdevice_00000000000000000000000000000003" }],
    ["requester compartment", { requesterCompartmentID: "fcomp-synthetic-other" }],
    ["approver device", { approverDeviceID: "fdevice_00000000000000000000000000000004" }],
    ["approver compartment", { approverCompartmentID: "fcomp-synthetic-other" }],
    ["item", { itemID: "fitem_00000000000000000000000000000002" }],
    ["item compartment", { itemCompartmentID: "fcomp-synthetic-other" }],
    ["base version", { itemVersion: base.itemVersion + 1 }],
    ["base digest", { itemContentSHA256: "c".repeat(64) }],
    ["proposed title", { title: "Different synthetic title" }],
    ["proposed wording", { body: "Different synthetic wording" }],
  ];
  for (const [field, change] of changes) {
    const currentKey = rehearsal.familyDeviceApprovalReviewKey({ ...base, ...change });
    assert.equal(rehearsal.familyDeviceApprovalReviewIsCurrent(reviewedKey, currentKey), false, `${field} change invalidates prior review`);
    assert.equal(rehearsal.canSubmitFamilyDeviceApproval({
      busy: false,
      uncertainPreparation: false,
      challengeInProgress: false,
      exactConfirmed: rehearsal.familyDeviceApprovalReviewIsCurrent(reviewedKey, currentKey),
      devicesCount: 2,
      requesterDeviceID: approval.requester_device_id,
      approverDeviceID: approval.approver_device_id,
      itemID: approval.item_id,
      operationID: "",
      title: base.title,
      body: base.body,
    }), false, `${field} change must disable prepare until the current preview is re-confirmed`);
  }
});

test("prepare requires explicit review and binds the exact two device records and item version", async () => {
  const calls = [];
  const fetcher = async (path, init) => {
    calls.push({ path, init });
    return response({ contract_version: contract, approval });
  };
  await assert.rejects(
    rehearsal.prepareFamilyDeviceApproval({
      requesterDeviceID: approval.requester_device_id,
      approverDeviceID: approval.approver_device_id,
      operationID: approval.operation_id,
      itemID: approval.item_id,
      baseVersion: approval.base_version,
      title: approval.proposed_title,
      body: approval.proposed_body,
      confirmExactAction: false,
    }, fetcher),
    /Review the exact action/,
  );
  assert.equal(calls.length, 0, "unconfirmed preparation must not call the service");

  const result = await rehearsal.prepareFamilyDeviceApproval({
    requesterDeviceID: approval.requester_device_id,
    approverDeviceID: approval.approver_device_id,
    operationID: approval.operation_id,
    itemID: approval.item_id,
    baseVersion: approval.base_version,
    title: approval.proposed_title,
    body: approval.proposed_body,
    confirmExactAction: true,
  }, fetcher);
  assert.equal(result.id, approval.id);
  assert.equal(calls[0].path, api);
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(JSON.parse(calls[0].init.body).contract_version, contract);
  assert.equal(JSON.parse(calls[0].init.body).requester_device_id, approval.requester_device_id);
  assert.equal(JSON.parse(calls[0].init.body).approver_device_id, approval.approver_device_id);
  assert.equal(JSON.parse(calls[0].init.body).item_id, approval.item_id);
  assert.equal(JSON.parse(calls[0].init.body).base_version, approval.base_version);
  assert.equal(JSON.parse(calls[0].init.body).title, approval.proposed_title);
  assert.equal(JSON.parse(calls[0].init.body).body, approval.proposed_body);
});

test("uncertain preparation enables only the same confirmed operation retry", async () => {
  const request = {
    requesterDeviceID: approval.requester_device_id,
    approverDeviceID: approval.approver_device_id,
    operationID: approval.operation_id,
    itemID: approval.item_id,
    baseVersion: approval.base_version,
    title: approval.proposed_title,
    body: approval.proposed_body,
    confirmExactAction: true,
  };
  const initialCalls = [];
  await assert.rejects(rehearsal.prepareFamilyDeviceApproval(request, async (path, init) => {
    initialCalls.push({ path: String(path), body: JSON.parse(init.body) });
    throw new Error("response lost after possible commit");
  }), (error) => error.status === 0 && /may have reached the service/.test(error.message));
  assert.equal(initialCalls.length, 1);
  await assert.rejects(rehearsal.prepareFamilyDeviceApproval(request, async () => response({ unavailable: true }, 503)),
    (error) => error.status === 503 && /may have reached the service/.test(error.message));

  const retry = {
    busy: false,
    uncertainPreparation: true,
    challengeInProgress: false,
    exactConfirmed: true,
    devicesCount: 2,
    requesterDeviceID: request.requesterDeviceID,
    approverDeviceID: request.approverDeviceID,
    itemID: request.itemID,
    operationID: request.operationID,
    title: request.title,
    body: request.body,
  };
  assert.equal(rehearsal.canSubmitFamilyDeviceApproval(retry), true, "the retry action remains enabled for the same locked request");
  assert.equal(rehearsal.familyDeviceApprovalFieldsLocked(retry), true, "action fields stay frozen while the result is uncertain");
  assert.equal(rehearsal.canSubmitFamilyDeviceApproval({ ...retry, operationID: "" }), false);
  assert.equal(rehearsal.canSubmitFamilyDeviceApproval({ ...retry, exactConfirmed: false }), false);
  assert.equal(rehearsal.canSubmitFamilyDeviceApproval({ ...retry, busy: true }), false);

  const replayCalls = [];
  const prepared = await rehearsal.prepareFamilyDeviceApproval(request, async (path, init) => {
    replayCalls.push({ path: String(path), body: JSON.parse(init.body) });
    return response({ contract_version: contract, approval });
  });
  assert.equal(prepared.id, approval.id);
  assert.equal(replayCalls[0].path, api);
  assert.equal(replayCalls[0].body.operation_id, approval.operation_id);
  assert.equal(replayCalls[0].body.item_id, approval.item_id);
  assert.equal(replayCalls[0].body.title, approval.proposed_title);
  assert.equal(replayCalls[0].body.body, approval.proposed_body);
  assert.deepEqual(replayCalls[0], initialCalls[0], "retry must preserve the same operation and action digest inputs");
});

test("tab recovery remembers only opaque owner and operation IDs and performs a read-only lookup", async () => {
  const values = new Map();
  const storage = {
    getItem(key) { return values.get(key) ?? null; },
    setItem(key, value) { values.set(key, value); },
    removeItem(key) { values.delete(key); },
  };
  assert.equal(rehearsal.rememberFamilyDeviceApprovalOperation(storage, approval.adult_id, approval.operation_id), true);
  const saved = JSON.parse(values.values().next().value);
  assert.deepEqual(saved, { version: 1, adult_id: approval.adult_id, operation_id: approval.operation_id });
  assert.equal(JSON.stringify(saved).includes(approval.proposed_body), false, "tab storage must not retain action text");
  assert.equal(rehearsal.readRememberedFamilyDeviceApprovalOperation(storage, approval.adult_id), approval.operation_id);
  assert.equal(rehearsal.readRememberedFamilyDeviceApprovalOperation(storage, "adult-synth-b"), "");
  assert.equal(values.size, 0, "a different authenticated adult clears the remembered operation");

  const calls = [];
  const recovered = await rehearsal.readFamilyDeviceApprovalByOperation(approval.operation_id, async (path, init) => {
    calls.push({ path: String(path), init });
    return response({ contract_version: contract, approval });
  });
  assert.equal(recovered.id, approval.id);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, `${api}/operations/${approval.operation_id}`);
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.body, undefined, "recovery lookup does not retry or resend action text");
  assert.equal(calls[0].init.cache, "no-store");
  await assert.rejects(rehearsal.readFamilyDeviceApprovalByOperation("bad-operation-id", async () => {
    throw new Error("invalid operation must not reach the service");
  }), (error) => error.status === 400 && /operation ID is invalid/.test(error.message));
});

test("remounted panel recovers a revoked challenge with GETs only and no action controls", async () => {
  const values = new Map();
  const storage = {
    getItem(key) { return values.get(key) ?? null; },
    setItem(key, value) { values.set(key, value); },
    removeItem(key) { values.delete(key); },
  };
  assert.equal(rehearsal.rememberFamilyDeviceApprovalOperation(storage, approval.adult_id, approval.operation_id), true);
  const remountedStorage = {
    getItem(key) { return values.get(key) ?? null; },
    setItem(key, value) { values.set(key, value); },
    removeItem(key) { values.delete(key); },
  };
  const currentOverview = {
    ...familyOverview(),
    devices: [
      { id: approval.requester_device_id, adult_id: approval.adult_id, compartment_id: "fcompartment_synth_00000000000000000000000000000001", state: "active", label: "Synthetic requester" },
      { id: approval.approver_device_id, adult_id: approval.adult_id, compartment_id: "fcompartment_synth_00000000000000000000000000000001", state: "active", label: "Synthetic approver" },
    ],
  };
  const revokedChallenge = {
    ...approval,
    expires_at: "2027-11-04T20:02:00Z",
    state: "revoked",
    revoked_at: "2026-11-06T10:00:00Z",
  };
  const calls = [];
  const fetcher = async (path, init = {}) => {
    calls.push({ path: String(path), method: init.method ?? "GET", cache: init.cache, body: init.body });
    if (String(path) === `${familyAPI}/me`) return response(currentOverview);
    if (String(path) === `${api}/operations/${approval.operation_id}`) {
      return response({ contract_version: contract, approval: revokedChallenge });
    }
    return response({ error: "unexpected route" }, 404);
  };

  // A remount first loads the current adult, then resumes only the opaque operation ID.
  const initialOverview = await familySharingPanel.loadFamilySharingOverview(fetcher);
  const rememberedOperation = rehearsal.readRememberedFamilyDeviceApprovalOperation(remountedStorage, initialOverview.adult_id);
  assert.equal(rememberedOperation, approval.operation_id);
  const recovered = await rehearsal.recoverFamilyDeviceApprovalByOperation(rememberedOperation, initialOverview.adult_id, fetcher);

  assert.deepEqual(calls, [
    { path: `${familyAPI}/me`, method: "GET", cache: "no-store", body: undefined },
    { path: `${api}/operations/${approval.operation_id}`, method: "GET", cache: "no-store", body: undefined },
    { path: `${familyAPI}/me`, method: "GET", cache: "no-store", body: undefined },
  ], "remount recovery reads the owner, exact terminal challenge, and current scope without action requests");
  assert.equal(recovered.approval.id, approval.id);
  assert.equal(recovered.approval.operation_id, approval.operation_id);
  assert.equal(recovered.approval.action_sha256, approval.action_sha256);
  assert.equal(recovered.approval.state, "revoked");
  assert.equal(rehearsal.familyDeviceApprovalBaseMatches(recovered.approval, recovered.overview.items[0]), true);
  assert.equal(rehearsal.familyDeviceApprovalParticipantsAreActive(recovered.approval, recovered.overview.devices), true);
  assert.equal(rehearsal.canProceedWithFamilyDeviceApproval({
    state: recovered.approval.state,
    baseMatches: true,
    participantsActive: true,
    confirmed: true,
    busy: false,
    expiresAt: recovered.approval.expires_at,
    actionSHA256: recovered.approval.action_sha256,
    now: Date.parse("2026-11-06T10:01:00Z"),
  }), false, "a current item, active devices, and an unexpired timestamp cannot revive a revoked challenge");

  const markup = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalRevokedChallengeNotice, {
    approval: recovered.approval,
  }));
  assert.match(markup, /role="alert"/);
  assert.match(markup, /exact challenge revoked/i);
  assert.match(markup, /cannot be approved or executed/i);
  assert.doesNotMatch(markup, /<button|Approve exact action|Execute approved action/);
  const actionMarkup = renderToStaticMarkup(React.createElement(
    rehearsal.FamilyDeviceApprovalChallengeActions,
    { approval: recovered.approval },
    React.createElement("button", { type: "button" }, "Approve exact action"),
    React.createElement("button", { type: "button" }, "Execute approved action"),
  ));
  assert.equal(actionMarkup, "", "the mounted challenge view offers no approve or execute controls for a revoked state");
});

test("approve, revoke, reload, and execute use distinct exact challenge routes", async () => {
  const calls = [];
  const resultDigest = await syntheticContentDigest(approval.proposed_title, approval.proposed_body);
  const fetcher = async (path, init) => {
    calls.push({ path, init });
    if (path.endsWith("/approve")) return response({ contract_version: contract, approval: { ...approval, state: "approved" } });
    if (path.endsWith("/revoke")) return response({ contract_version: contract, approval: { ...approval, state: "revoked" } });
    if (path.endsWith("/execute")) return response({
      contract_version: contract,
      result: {
        contract_version: syncContract,
        item: { id: approval.item_id, version: approval.base_version + 1, title: approval.proposed_title, body: approval.proposed_body, content_sha256: resultDigest },
        cursor: 9,
        replayed: false,
      },
    });
    return response({ contract_version: contract, approval });
  };

  await rehearsal.readFamilyDeviceApproval(approval.id, fetcher);
  await rehearsal.approveFamilyDeviceAction(approval, approval.approver_device_id, true, fetcher);
  await rehearsal.revokeFamilyDeviceAction(approval, approval.requester_device_id, true, fetcher);
  const result = await rehearsal.executeFamilyDeviceAction(approval, approval.requester_device_id, true, fetcher);

  assert.deepEqual(calls.map((call) => call.path), [
    `${api}/${approval.id}`,
    `${api}/${approval.id}/approve`,
    `${api}/${approval.id}/revoke`,
    `${api}/${approval.id}/execute`,
  ]);
  assert.equal(JSON.parse(calls[1].init.body).actor_device_id, approval.approver_device_id);
  assert.equal(JSON.parse(calls[1].init.body).action_sha256, approval.action_sha256);
  assert.equal(JSON.parse(calls[2].init.body).actor_device_id, approval.requester_device_id);
  assert.equal(JSON.parse(calls[3].init.body).requester_device_id, approval.requester_device_id);
  assert.equal(result.cursor, 9);
  assert.equal(result.item.body, approval.proposed_body);

  await assert.rejects(rehearsal.approveFamilyDeviceAction(approval, approval.requester_device_id, true, fetcher), /designated synthetic approver/);
  await assert.rejects(rehearsal.executeFamilyDeviceAction(approval, approval.approver_device_id, true, fetcher), /designated synthetic requester/);
});

test("execute refuses an altered result body or a digest that does not match the approved wording", async (t) => {
  const expectedDigest = await syntheticContentDigest(approval.proposed_title, approval.proposed_body);
  const cases = [
    {
      name: "altered body",
      item: { title: approval.proposed_title, body: "Changed after approval", content_sha256: expectedDigest },
      message: /outside the approved item and version/,
    },
    {
      name: "altered result digest",
      item: { title: approval.proposed_title, body: approval.proposed_body, content_sha256: expectedDigest === "f".repeat(64) ? "e".repeat(64) : "f".repeat(64) },
      message: /digest that does not match the exact approved wording/,
    },
  ];

  for (const testCase of cases) {
    await t.test(testCase.name, async () => {
      let executeCalls = 0;
      await assert.rejects(rehearsal.executeFamilyDeviceAction(approval, approval.requester_device_id, true, async (path, init) => {
        assert.equal(String(path), `${api}/${approval.id}/execute`);
        assert.equal(init.method, "POST");
        executeCalls += 1;
        return response({
          contract_version: contract,
          result: {
            contract_version: syncContract,
            item: {
              id: approval.item_id,
              version: approval.base_version + 1,
              ...testCase.item,
            },
            cursor: 9,
            replayed: false,
          },
        });
      }), (error) => error.status === 502 && testCase.message.test(error.message));
      assert.equal(executeCalls, 1, "the client rejects the returned result and does not issue a retry");
    });
  }
});

test("lost execute response reloads by exact operation and reads its receipt only after separate confirmation", async () => {
  const consumed = { ...approval, state: "consumed", consumed_at: "2026-11-04T20:01:00Z" };
  const approved = { ...approval, state: "approved" };
  const resultDigest = await syntheticContentDigest(approval.proposed_title, approval.proposed_body);
  const operationReceipt = {
    contract_version: syncContract,
    operation_id: approval.operation_id,
    device_id: approval.requester_device_id,
    item_id: approval.item_id,
    base_version: approval.base_version,
    item_version: approval.base_version + 1,
    cursor: 9,
    content_sha256: resultDigest,
    committed_at: "2026-11-04T20:01:00Z",
  };
  const sessionValues = new Map();
  const sessionStorage = {
    getItem(key) { return sessionValues.get(key) ?? null; },
    setItem(key, value) { sessionValues.set(key, value); },
    removeItem(key) { sessionValues.delete(key); },
  };
  assert.equal(rehearsal.rememberFamilyDeviceApprovalOperation(sessionStorage, approval.adult_id, approval.operation_id), true);

  const calls = [];
  await assert.rejects(rehearsal.executeFamilyDeviceAction(approved, approval.requester_device_id, true, async (path, init) => {
    calls.push({ path: String(path), method: init.method, body: init.body });
    assert.equal(String(path), `${api}/${approval.id}/execute`);
    assert.equal(init.method, "POST");
    const body = JSON.parse(init.body);
    assert.equal(body.requester_device_id, approval.requester_device_id);
    assert.equal(body.action_sha256, approval.action_sha256);
    throw new Error("response lost after the service committed the synthetic sync");
  }), (error) => error.status === 0 && /may have reached the service/.test(error.message));

  const rememberedOperation = rehearsal.readRememberedFamilyDeviceApprovalOperation(sessionStorage, approval.adult_id);
  assert.equal(rememberedOperation, approval.operation_id);
  const currentOverview = familyOverview({ version: approval.base_version + 1, content_sha256: resultDigest });
  const recoveryFetcher = async (path, init) => {
    const route = String(path);
    calls.push({ path: route, method: init.method, body: init.body });
    if (route === `${api}/operations/${approval.operation_id}`) {
      assert.equal(init.method, "GET");
      assert.equal(init.body, undefined);
      return response({ contract_version: contract, approval: consumed });
    }
    if (route === `${familyAPI}/me`) {
      assert.equal(init.method, "GET");
      return response(currentOverview);
    }
    if (route === `${familyAPI}/devices/${approval.requester_device_id}/operations/${approval.operation_id}`) {
      assert.equal(init.method, "GET");
      assert.equal(init.body, undefined);
      return response({ contract_version: syncContract, receipt: operationReceipt });
    }
    return response({ error: "unexpected route" }, 404);
  };
  const recovered = await rehearsal.readFamilyDeviceApprovalWithCurrentOverview(
    () => rehearsal.readFamilyDeviceApprovalByOperation(rememberedOperation, recoveryFetcher), recoveryFetcher,
  );
  assert.equal(recovered.approval.state, "consumed");
  assert.equal(recovered.approval.operation_id, approval.operation_id);
  assert.equal(recovered.overview.items[0].version, approval.base_version + 1);

  const recoveryMarkup = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalResultRecovery, {
    approval: recovered.approval,
    confirmed: false,
    disabled: false,
    onConfirm() {},
    onReadReceipt() {},
  }));
  assert.match(recoveryMarkup, /already consumed/);
  assert.match(recoveryMarkup, new RegExp(approval.operation_id));
  assert.match(recoveryMarkup, /read only request and will not execute or replay/);
  assert.match(recoveryMarkup, /<button type="button" disabled="">Read existing result receipt<\/button>/);
  const confirmedMarkup = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalResultRecovery, {
    approval: recovered.approval,
    confirmed: true,
    disabled: false,
    onConfirm() {},
    onReadReceipt() {},
  }));
  assert.match(confirmedMarkup, /<button type="button">Read existing result receipt<\/button>/);

  await assert.rejects(rehearsal.readFamilyDeviceApprovalSyncReceipt(recovered.approval, false, recoveryFetcher),
    (error) => error.status === 400 && /confirm the synthetic rehearsal/.test(error.message));
  const receipt = await rehearsal.readFamilyDeviceApprovalSyncReceipt(recovered.approval, true, recoveryFetcher);
  assert.deepEqual(receipt, operationReceipt);
  assert.deepEqual(calls.map(({ method }) => method), ["POST", "GET", "GET", "GET"]);
  assert.equal(calls.filter(({ path }) => path.endsWith("/execute")).length, 1, "recovery must not execute a second time");
  assert.equal(calls.at(-1).path, `${familyAPI}/devices/${approval.requester_device_id}/operations/${approval.operation_id}`);

  const receiptMarkup = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalSyncReceipt, { receipt }));
  assert.match(receiptMarkup, /Read only result receipt/);
  assert.match(receiptMarkup, new RegExp(approval.operation_id));
  assert.match(receiptMarkup, new RegExp(resultDigest));
  assert.doesNotMatch(receiptMarkup, new RegExp(approval.proposed_body));
  assert.doesNotMatch(receiptMarkup, new RegExp(approval.proposed_title));
});

test("sync receipt readback rejects invalid IDs, offline lookup, stale base execution, and mismatched receipts", async () => {
  const consumed = { ...approval, state: "consumed", consumed_at: "2026-11-04T20:01:00Z" };
  let calls = 0;
  await assert.rejects(rehearsal.readFamilyDeviceApprovalSyncReceipt({ ...consumed, operation_id: "bad-operation-id" }, true, async () => {
    calls += 1;
    throw new Error("invalid ID must not reach the service");
  }), (error) => error.status === 400 && /metadata is invalid/.test(error.message));
  assert.equal(calls, 0);
  await assert.rejects(rehearsal.readFamilyDeviceApprovalSyncReceipt(consumed, false, async () => {
    calls += 1;
    throw new Error("unconfirmed readback must not reach the service");
  }), (error) => error.status === 400 && /Review the exact action/.test(error.message));
  assert.equal(calls, 0);
  await assert.rejects(rehearsal.readFamilyDeviceApprovalSyncReceipt(approval, true, async () => {
    calls += 1;
    throw new Error("unconsumed challenge must not reach the receipt service");
  }), (error) => error.status === 409 && /marked consumed/.test(error.message));
  assert.equal(calls, 0);

  await assert.rejects(rehearsal.readFamilyDeviceApprovalSyncReceipt(consumed, true, async () => {
    calls += 1;
    throw new Error("service offline");
  }), (error) => error.status === 0 && /No action request was sent/.test(error.message));
  assert.equal(calls, 1, "an offline receipt GET is not retried");

  const staleMarkup = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalStaleChallengeNotice, {
    approval: { ...approval, state: "approved" },
    baseMatches: false,
  }));
  assert.match(staleMarkup, /cannot be approved or executed/);
  assert.equal(rehearsal.canProceedWithFamilyDeviceApproval({
    state: "approved", baseMatches: false, participantsActive: true, confirmed: true, busy: false,
    expiresAt: approval.expires_at, actionSHA256: approval.action_sha256, now: Date.parse("2026-11-04T20:01:00Z"),
  }), false, "a stale base cannot dispatch another execute request");

  const expectedDigest = await syntheticContentDigest(consumed.proposed_title, consumed.proposed_body);
  const mismatchedReceipt = {
    contract_version: syncContract,
    operation_id: consumed.operation_id,
    device_id: consumed.requester_device_id,
    item_id: consumed.item_id,
    base_version: consumed.base_version,
    item_version: consumed.base_version + 1,
    cursor: 9,
    content_sha256: "f".repeat(64) === expectedDigest ? "e".repeat(64) : "f".repeat(64),
    committed_at: "2026-11-04T20:01:00Z",
  };
  const readbackState = { receipt: null };
  await assert.rejects((async () => {
    readbackState.receipt = await rehearsal.readFamilyDeviceApprovalSyncReceipt(consumed, true, async (path, init) => {
      calls += 1;
      assert.equal(init.method, "GET");
      return response({ contract_version: syncContract, receipt: mismatchedReceipt });
    });
  })(), (error) => error.status === 502 && /does not match the exact approved wording/.test(error.message));
  assert.equal(readbackState.receipt, null, "a mismatched receipt must never reach rendered success state");
  assert.equal(calls, 2);
});

test("offline challenge read is reported without a retry or action request", async () => {
  let calls = 0;
  await assert.rejects(
    rehearsal.readFamilyDeviceApproval(approval.id, async () => {
      calls += 1;
      throw new Error("offline");
    }),
    /No action request was sent.*refresh the challenge when the service is available/i,
  );
  assert.equal(calls, 1, "a read failure must not trigger an automatic retry");
});

test("challenge reload fetches the current item snapshot before stale state can enable approval or execution", async () => {
  const calls = [];
  const currentOverview = familyOverview({ version: approval.base_version + 1, content_sha256: "c".repeat(64) });
  const fetcher = async (path, init) => {
    calls.push({ path: String(path), method: init.method });
    if (String(path) === `${api}/${approval.id}`) return response({ contract_version: contract, approval });
    if (String(path) === "/api/v1/family-sharing/v1/me") return response(currentOverview);
    return response({ error: "unexpected route" }, 404);
  };

  const snapshot = await rehearsal.readFamilyDeviceApprovalWithCurrentOverview(
    () => rehearsal.readFamilyDeviceApproval(approval.id, fetcher), fetcher,
  );
  assert.deepEqual(calls, [
    { path: `${api}/${approval.id}`, method: "GET" },
    { path: "/api/v1/family-sharing/v1/me", method: "GET" },
  ], "reload reads the challenge and then refreshes the exact item snapshot before presentation");
  assert.equal(rehearsal.familyDeviceApprovalBaseMatches(snapshot.approval, snapshot.overview.items[0]), false);
  assert.equal(rehearsal.canProceedWithFamilyDeviceApproval({ state: "pending", baseMatches: false, participantsActive: true, confirmed: true, busy: false, expiresAt: approval.expires_at, actionSHA256: approval.action_sha256, now: Date.parse("2026-11-04T20:01:00Z") }), false);
  assert.equal(rehearsal.canProceedWithFamilyDeviceApproval({ state: "approved", baseMatches: false, participantsActive: true, confirmed: true, busy: false, expiresAt: approval.expires_at, actionSHA256: approval.action_sha256, now: Date.parse("2026-11-04T20:01:00Z") }), false);
  assert.equal(rehearsal.familyDeviceApprovalBaseMatches(approval, familyOverview().items[0]), true);
  assert.equal(rehearsal.familyDeviceApprovalBaseMatches(approval, familyOverview({ content_sha256: "c".repeat(64) }).items[0]), false,
    "a matching version with a different digest is still stale");

  const staleMarkup = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalStaleChallengeNotice, {
    approval,
    baseMatches: false,
  }));
  assert.match(staleMarkup, /role="alert"/);
  assert.match(staleMarkup, /version or digest no longer matches/);
  assert.match(staleMarkup, /cannot be approved or executed/);
  assert.equal(renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalStaleChallengeNotice, {
    approval,
    baseMatches: true,
  })), "", "a current version does not show a stale warning");
});

test("approval revalidates the exact challenge, owner, device scope, and item immediately before posting", async () => {
  const currentApproval = {
    ...approval,
    created_at: "2026-11-04T22:00:00Z",
    expires_at: "2026-11-04T22:02:00Z",
  };
  const currentOverview = familyOverviewWithDevices();
  const calls = [];
  const fetcher = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    calls.push({ path: route, method, body: init.body });
    if (route === `${api}/${approval.id}` && method === "GET") return response({ contract_version: contract, approval: currentApproval });
    if (route === "/api/v1/family-sharing/v1/me" && method === "GET") return response(currentOverview);
    if (route === `${api}/${approval.id}/approve` && method === "POST") {
      return response({ contract_version: contract, approval: { ...currentApproval, state: "approved" } });
    }
    return response({ error: "unexpected route" }, 404);
  };

  const result = await rehearsal.approveFamilyDeviceActionAfterRevalidation(
    currentApproval,
    currentApproval.approver_device_id,
    true,
    fetcher,
    new Date("2026-11-04T22:01:00Z"),
  );
  assert.equal(result.approval.state, "approved");
  assert.equal(rehearsal.familyDeviceApprovalScopeMatches(currentApproval, currentOverview), true);
  assert.deepEqual(calls.map(({ path, method }) => ({ path, method })), [
    { path: `${api}/${approval.id}`, method: "GET" },
    { path: "/api/v1/family-sharing/v1/me", method: "GET" },
    { path: `${api}/${approval.id}/approve`, method: "POST" },
  ], "the approve POST follows a fresh exact challenge and overview read");
  assert.equal(JSON.parse(calls[2].body).action_sha256, currentApproval.action_sha256);
});

test("changed challenge, stale item, revoked device, expired challenge, and moved compartment fail before approve POST", async (t) => {
  const currentApproval = {
    ...approval,
    created_at: "2026-11-04T22:00:00Z",
    expires_at: "2026-11-04T22:02:00Z",
  };
  const cases = [
    {
      name: "revoked challenge",
      challenge: { ...currentApproval, state: "revoked", revoked_at: "2026-11-04T22:00:30Z" },
      expectedStatus: 410,
    },
    {
      name: "changed action digest",
      challenge: { ...currentApproval, action_sha256: "d".repeat(64) },
      expectedStatus: 502,
    },
    {
      name: "stale item digest",
      overview: familyOverviewWithDevices({ content_sha256: "c".repeat(64) }),
      expectedStatus: 409,
    },
    {
      name: "revoked exact device",
      overview: familyOverviewWithDevices({}, { approver: { state: "revoked" } }),
      expectedStatus: 410,
    },
    {
      name: "requester record is absent from current overview and therefore unpaired",
      overview: {
        ...familyOverviewWithDevices(),
        devices: familyOverviewWithDevices().devices.filter((device) => device.id !== currentApproval.requester_device_id),
      },
      expectedStatus: 410,
    },
    {
      name: "owner device overview is offline",
      offlineOverview: true,
      expectedStatus: 0,
    },
    {
      name: "device moved outside the owner compartment",
      overview: familyOverviewWithDevices({}, { approver: { compartment_id: "fcompartment_synth_00000000000000000000000000000002" } }),
      expectedStatus: 409,
    },
    {
      name: "item moved outside the owner compartment",
      overview: familyOverviewWithDevices({ compartment_id: "fcompartment_synth_00000000000000000000000000000002" }),
      expectedStatus: 409,
    },
    {
      name: "owner scope changed",
      overview: familyOverviewWithDevices({}, { overview: { adult_id: "adult-synth-other" } }),
      expectedStatus: 409,
    },
    {
      name: "challenge expired at preflight time",
      expectedStatus: 410,
      now: new Date("2026-11-04T22:02:00Z"),
    },
  ];

  for (const testCase of cases) {
    await t.test(testCase.name, async () => {
      const calls = [];
      const currentOverview = testCase.overview ?? familyOverviewWithDevices();
      const latest = testCase.challenge ?? currentApproval;
      const fetcher = async (path, init = {}) => {
        const route = String(path);
        const method = init.method ?? "GET";
        calls.push({ path: route, method });
        if (route === `${api}/${approval.id}` && method === "GET") return response({ contract_version: contract, approval: latest });
        if (route === "/api/v1/family-sharing/v1/me" && method === "GET" && testCase.offlineOverview) throw new Error("service offline");
        if (route === "/api/v1/family-sharing/v1/me" && method === "GET") return response(currentOverview);
        if (route === `${api}/${approval.id}/approve` && method === "POST") {
          return response({ contract_version: contract, approval: { ...latest, state: "approved" } });
        }
        return response({ error: "unexpected route" }, 404);
      };

      await assert.rejects(
        rehearsal.approveFamilyDeviceActionAfterRevalidation(
          currentApproval,
          currentApproval.approver_device_id,
          true,
          fetcher,
          testCase.now ?? new Date("2026-11-04T22:01:00Z"),
        ),
        (error) => error.status === testCase.expectedStatus,
      );
      assert.deepEqual(calls.map(({ path, method }) => ({ path, method })), [
        { path: `${api}/${approval.id}`, method: "GET" },
        ...(testCase.expectedStatus === 502 ? [] : [{ path: "/api/v1/family-sharing/v1/me", method: "GET" }]),
      ], "a malformed challenge digest is rejected before overview lookup; other preflight failures make no approval request");
    });
  }
});

test("uncertain approval response hides challenge actions until the exact challenge and overview are reloaded", async () => {
  const currentApproval = {
    ...approval,
    created_at: "2026-11-04T22:00:00Z",
    expires_at: "2026-11-04T22:02:00Z",
  };
  const currentOverview = familyOverviewWithDevices();
  let preflightPosts = 0;
  let preflightError;
  try {
    await rehearsal.approveFamilyDeviceActionAfterRevalidation(
      currentApproval,
      currentApproval.approver_device_id,
      true,
      async (path, init = {}) => {
        if (init.method === "GET") throw new Error("preflight read unavailable");
        preflightPosts += 1;
        return response({ error: "unexpected write" }, 500);
      },
      new Date("2026-11-04T22:01:00Z"),
    );
  } catch (error) {
    preflightError = error;
  }
  assert.equal(preflightError.status, 0);
  assert.equal(rehearsal.familyDeviceApprovalResponseNeedsReadback(preflightError), false, "a failed preflight GET did not send an approval request");
  assert.equal(preflightPosts, 0);

  const approvalCalls = [];
  let approvePosts = 0;
  const uncertainFetcher = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    approvalCalls.push({ route, method });
    if (route === `${api}/${approval.id}` && method === "GET") return response({ contract_version: contract, approval: currentApproval });
    if (route === `${familyAPI}/me` && method === "GET") return response(currentOverview);
    if (route === `${api}/${approval.id}/approve` && method === "POST") {
      approvePosts += 1;
      throw new Error("response lost after possible approval");
    }
    return response({ error: "unexpected route" }, 404);
  };

  let uncertainError;
  try {
    await rehearsal.approveFamilyDeviceActionAfterRevalidation(
      currentApproval,
      currentApproval.approver_device_id,
      true,
      uncertainFetcher,
      new Date("2026-11-04T22:01:00Z"),
    );
  } catch (error) {
    uncertainError = error;
  }
  assert.equal(uncertainError.status, 0);
  assert.equal(rehearsal.familyDeviceApprovalResponseNeedsReadback(uncertainError), true);
  assert.equal(rehearsal.familyDeviceApprovalResponseNeedsReadback(new rehearsal.FamilyDeviceApprovalError(503, "read failed")), false);
  assert.equal(rehearsal.familyDeviceApprovalResponseNeedsReadback(new rehearsal.FamilyDeviceApprovalError(503, "write unknown", true)), true);
  assert.equal(rehearsal.familyDeviceApprovalResponseNeedsReadback(new rehearsal.FamilyDeviceApprovalError(409, "stale")), false);
  assert.equal(approvePosts, 1);
  assert.deepEqual(approvalCalls, [
    { route: `${api}/${approval.id}`, method: "GET" },
    { route: `${familyAPI}/me`, method: "GET" },
    { route: `${api}/${approval.id}/approve`, method: "POST" },
  ]);

  const unknownNotice = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalUncertainResponseNotice, {
    approvalID: currentApproval.id,
  }));
  assert.match(unknownNotice, /role="alert"/);
  assert.match(unknownNotice, /response.*unknown/);
  assert.match(unknownNotice, new RegExp(currentApproval.id));
  assert.match(unknownNotice, /reload this exact challenge and read its current owner, device, and item state/);
  assert.match(unknownNotice, /No action is replayed automatically/);
  const hiddenActions = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalChallengeActions, {
    approval: currentApproval,
    uncertainResponse: true,
    children: React.createElement(React.Fragment, null,
      React.createElement("button", null, "Approve exact action"),
      React.createElement("button", null, "Revoke challenge"),
    ),
  }));
  assert.equal(hiddenActions, "", "approval, revocation, and execution controls stay hidden while the result is uncertain");

  const revokedApproval = { ...currentApproval, state: "revoked", revoked_at: "2026-11-04T22:01:30Z" };
  const revokedOverview = familyOverviewWithDevices({}, { approver: { state: "revoked" } });
  const readbackCalls = [];
  const readbackFetcher = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    readbackCalls.push({ route, method });
    if (route === `${api}/${approval.id}` && method === "GET") return response({ contract_version: contract, approval: revokedApproval });
    if (route === `${familyAPI}/me` && method === "GET") return response(revokedOverview);
    return response({ error: "unexpected recovery route" }, 404);
  };
  const recovered = await rehearsal.readFamilyDeviceApprovalWithCurrentOverview(
    () => rehearsal.readFamilyDeviceApproval(currentApproval.id, readbackFetcher), readbackFetcher,
  );
  assert.equal(recovered.approval.state, "revoked");
  assert.equal(rehearsal.familyDeviceApprovalParticipantsAreActive(recovered.approval, recovered.overview.devices), false);
  const revokedNotice = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalRevokedChallengeNotice, {
    approval: recovered.approval,
  }));
  assert.match(revokedNotice, /terminal and cannot be approved or executed/);
  const inactiveNotice = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalUnavailableParticipantsNotice, {
    approval: recovered.approval,
    participantsActive: false,
  }));
  assert.match(inactiveNotice, /participating synthetic device was revoked/);
  assert.equal(renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalChallengeActions, {
    approval: recovered.approval,
    children: React.createElement("button", null, "Approve exact action"),
  })), "", "fresh terminal readback exposes no action controls");
  assert.deepEqual(readbackCalls, [
    { route: `${api}/${approval.id}`, method: "GET" },
    { route: `${familyAPI}/me`, method: "GET" },
  ], "recovery performs only exact challenge and overview GETs; it does not replay approval");
  assert.equal(approvePosts, 1);
});

test("execution revalidates the exact challenge and current owner, item, and devices before POST", async () => {
  const approved = {
    ...approval,
    state: "approved",
    created_at: "2026-11-04T22:00:00Z",
    expires_at: "2026-11-04T22:02:00Z",
  };
  const overview = familyOverviewWithDevices();
  const resultDigest = await syntheticContentDigest(approved.proposed_title, approved.proposed_body);
  const calls = [];
  const fetcher = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    calls.push({ path: route, method, body: init.body });
    if (route === `${api}/${approved.id}` && method === "GET") return response({ contract_version: contract, approval: approved });
    if (route === `${familyAPI}/me` && method === "GET") return response(overview);
    if (route === `${api}/${approved.id}/execute` && method === "POST") {
      return response({
        contract_version: contract,
        result: {
          contract_version: syncContract,
          item: {
            id: approved.item_id,
            version: approved.base_version + 1,
            title: approved.proposed_title,
            body: approved.proposed_body,
            content_sha256: resultDigest,
          },
          cursor: 10,
          replayed: false,
        },
      });
    }
    return response({ error: "unexpected route" }, 404);
  };

  const result = await rehearsal.executeFamilyDeviceActionAfterRevalidation(
    approved,
    approved.requester_device_id,
    true,
    fetcher,
    new Date("2026-11-04T22:01:00Z"),
  );

  assert.deepEqual(calls.map(({ path, method }) => ({ path, method })), [
    { path: `${api}/${approved.id}`, method: "GET" },
    { path: `${familyAPI}/me`, method: "GET" },
    { path: `${api}/${approved.id}/execute`, method: "POST" },
  ], "execution follows a fresh exact challenge and owner overview read");
  assert.deepEqual(JSON.parse(calls[2].body), {
    contract_version: contract,
    requester_device_id: approved.requester_device_id,
    action_sha256: approved.action_sha256,
    confirm_exact_action: true,
  }, "the execute request carries only the exact operation binding, not a new payload");
  assert.equal(result.item.content_sha256, resultDigest);
});

test("changed, stale, revoked, expired, or consumed execution state blocks the execute POST", async (t) => {
  const approved = {
    ...approval,
    state: "approved",
    created_at: "2026-11-04T22:00:00Z",
    expires_at: "2026-11-04T22:02:00Z",
  };
  const cases = [
    { name: "changed action digest", challenge: { ...approved, action_sha256: "d".repeat(64) }, expectedStatus: 502 },
    { name: "revoked challenge", challenge: { ...approved, state: "revoked" }, expectedStatus: 410 },
    { name: "already consumed challenge", challenge: { ...approved, state: "consumed" }, expectedStatus: 409 },
    { name: "stale current item", overview: familyOverviewWithDevices({ version: approved.base_version + 1 }), expectedStatus: 409 },
    { name: "revoked requester device", overview: familyOverviewWithDevices({}, { requester: { state: "revoked" } }), expectedStatus: 410 },
    { name: "moved approver compartment", overview: familyOverviewWithDevices({}, { approver: { compartment_id: "fcompartment_synth_00000000000000000000000000000002" } }), expectedStatus: 409 },
    { name: "expired at preflight time", expectedStatus: 410, now: new Date("2026-11-04T22:02:00Z") },
  ];

  for (const testCase of cases) {
    await t.test(testCase.name, async () => {
      const latest = testCase.challenge ?? approved;
      const overview = testCase.overview ?? familyOverviewWithDevices();
      const calls = [];
      const fetcher = async (path, init = {}) => {
        const route = String(path);
        const method = init.method ?? "GET";
        calls.push({ path: route, method });
        if (route === `${api}/${approved.id}` && method === "GET") return response({ contract_version: contract, approval: latest });
        if (route === `${familyAPI}/me` && method === "GET") return response(overview);
        if (route.endsWith("/execute")) return response({ error: "preflight denial must not execute" }, 500);
        return response({ error: "unexpected route" }, 404);
      };

      await assert.rejects(rehearsal.executeFamilyDeviceActionAfterRevalidation(
        approved,
        approved.requester_device_id,
        true,
        fetcher,
        testCase.now ?? new Date("2026-11-04T22:01:00Z"),
      ), (error) => error.status === testCase.expectedStatus);
      assert.deepEqual(calls.map(({ path, method }) => ({ path, method })), [
        { path: `${api}/${approved.id}`, method: "GET" },
        ...(testCase.expectedStatus === 502 ? [] : [{ path: `${familyAPI}/me`, method: "GET" }]),
      ], "a malformed challenge digest is rejected before overview lookup; other preflight failures make no execute request");
    });
  }
});

test("execution revalidation refuses an unapproved challenge or wrong requester before reading", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return response({}); };
  await assert.rejects(rehearsal.executeFamilyDeviceActionAfterRevalidation(
    approval,
    approval.requester_device_id,
    true,
    fetcher,
  ), (error) => error.status === 409 && /approved challenge/.test(error.message));
  await assert.rejects(rehearsal.executeFamilyDeviceActionAfterRevalidation(
    { ...approval, state: "approved" },
    approval.approver_device_id,
    true,
    fetcher,
  ), (error) => error.status === 400 && /designated synthetic requester/.test(error.message));
  assert.equal(calls, 0, "local state and participant checks happen before service reads or writes");
});

test("scope-change notice blocks a challenge whose exact device or item compartment no longer matches", () => {
  const validOverview = familyOverviewWithDevices();
  const movedDeviceOverview = familyOverviewWithDevices({}, {
    approver: { compartment_id: "fcompartment_synth_00000000000000000000000000000002" },
  });
  assert.equal(rehearsal.familyDeviceApprovalScopeMatches(approval, validOverview), true);
  assert.equal(rehearsal.familyDeviceApprovalScopeMatches(approval, movedDeviceOverview), false);
  const notice = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalChangedScopeNotice, {
    approval,
    scopeMatches: false,
  }));
  assert.match(notice, /role="alert"/);
  assert.match(notice, /owner, device, or item compartment no longer matches/);
  assert.match(notice, /cannot be approved or executed/);
});

test("cached challenge wording and result are hidden after adult change or when the current overview is unverified", () => {
  const currentOverview = familyOverviewWithDevices();
  const otherCompartment = "fcompartment_synth_00000000000000000000000000000002";
  const otherAdultOverview = {
    ...familyOverview({
      id: "fitem_00000000000000000000000000000002",
      compartment_id: otherCompartment,
    }),
    adult_id: "adult-synth-b",
    compartment_id: otherCompartment,
    devices: [
      {
        id: "fdevice_00000000000000000000000000000003",
        adult_id: "adult-synth-b",
        compartment_id: otherCompartment,
        state: "active",
      },
      {
        id: "fdevice_00000000000000000000000000000004",
        adult_id: "adult-synth-b",
        compartment_id: otherCompartment,
        state: "active",
      },
    ],
  };

  assert.equal(rehearsal.familyDeviceApprovalDisclosureState(approval, approval.adult_id, currentOverview, true), "current");
  assert.equal(rehearsal.familyDeviceApprovalAdultChanged(approval.adult_id, otherAdultOverview.adult_id), true);
  assert.equal(rehearsal.familyDeviceApprovalDisclosureState(approval, otherAdultOverview.adult_id, otherAdultOverview, true), "different_adult");
  assert.equal(rehearsal.familyDeviceApprovalAdultChanged(approval.adult_id, approval.adult_id), false);
  assert.equal(rehearsal.familyDeviceApprovalDisclosureState(approval, approval.adult_id, currentOverview, false), "unverified");
  assert.equal(rehearsal.familyDeviceApprovalDisclosureState(approval, approval.adult_id, null, false), "unverified");

  const changedScope = familyOverviewWithDevices({}, {
    approver: { compartment_id: otherCompartment },
  });
  assert.equal(rehearsal.familyDeviceApprovalDisclosureState(approval, approval.adult_id, changedScope, true), "scope_changed");

  const disclosureCases = [
    { state: "different_adult", adultID: otherAdultOverview.adult_id, overview: otherAdultOverview, current: true },
    { state: "scope_changed", adultID: approval.adult_id, overview: changedScope, current: true },
    { state: "unverified", adultID: approval.adult_id, overview: currentOverview, current: false },
  ];
  for (const testCase of disclosureCases) {
    const markup = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalChallengeDisclosure, {
      approval,
      authenticatedAdultID: testCase.adultID,
      overview: testCase.overview,
      overviewCurrent: testCase.current,
    }, React.createElement("section", null, approval.proposed_title, approval.proposed_body, approval.action_sha256)));
    assert.match(markup, /role="alert"/);
    assert.match(markup, /wording and result are hidden|wording is hidden/);
    assert.doesNotMatch(markup, /SYNTHETIC_APPROVED_TITLE|Synthetic exact replacement wording/);
    assert.doesNotMatch(markup, new RegExp(approval.action_sha256));
  }

  const currentMarkup = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalChallengeDisclosure, {
    approval,
    authenticatedAdultID: approval.adult_id,
    overview: currentOverview,
    overviewCurrent: true,
  }, React.createElement("section", null, approval.proposed_title, approval.proposed_body, approval.action_sha256)));
  assert.match(currentMarkup, /SYNTHETIC_APPROVED_TITLE/);
  assert.match(currentMarkup, /Synthetic exact replacement wording/);
});

test("a revoked exact participant is read back from the current overview and blocks challenge actions", async () => {
  const requester = { id: approval.requester_device_id, state: "active" };
  const approver = { id: approval.approver_device_id, state: "revoked" };
  const revokedApproval = { ...approval, state: "revoked", revoked_at: "2026-11-04T20:01:00Z" };
  const currentOverview = { ...familyOverview(), devices: [requester, approver] };
  const calls = [];
  const fetcher = async (path, init) => {
    calls.push({ path: String(path), method: init.method });
    if (String(path) === `${api}/${approval.id}`) return response({ contract_version: contract, approval: revokedApproval });
    if (String(path) === "/api/v1/family-sharing/v1/me") return response(currentOverview);
    return response({ error: "unexpected route" }, 404);
  };

  const snapshot = await rehearsal.readFamilyDeviceApprovalWithCurrentOverview(
    () => rehearsal.readFamilyDeviceApproval(approval.id, fetcher), fetcher,
  );
  assert.deepEqual(calls, [
    { path: `${api}/${approval.id}`, method: "GET" },
    { path: "/api/v1/family-sharing/v1/me", method: "GET" },
  ], "a denial refreshes both the exact challenge and active device overview");
  assert.equal(rehearsal.familyDeviceApprovalParticipantsAreActive(approval, [requester, { ...approver, state: "active" }]), true);
  assert.equal(rehearsal.familyDeviceApprovalParticipantsAreActive(snapshot.approval, snapshot.overview.devices), false);
  const stillOpenChallenge = { ...approval, state: "approved" };
  assert.equal(rehearsal.canProceedWithFamilyDeviceApproval({
    state: stillOpenChallenge.state,
    baseMatches: rehearsal.familyDeviceApprovalBaseMatches(stillOpenChallenge, snapshot.overview.items[0]),
    participantsActive: rehearsal.familyDeviceApprovalParticipantsAreActive(stillOpenChallenge, snapshot.overview.devices),
    confirmed: true,
    busy: false,
    expiresAt: stillOpenChallenge.expires_at,
    actionSHA256: stillOpenChallenge.action_sha256,
    now: Date.parse("2026-11-04T20:01:00Z"),
  }), false, "a matching item cannot enable an action when an exact participant is revoked");

  const unavailableMarkup = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalUnavailableParticipantsNotice, {
    approval: snapshot.approval,
    participantsActive: rehearsal.familyDeviceApprovalParticipantsAreActive(snapshot.approval, snapshot.overview.devices),
  }));
  assert.match(unavailableMarkup, /role="alert"/);
  assert.match(unavailableMarkup, /marked this challenge revoked/);
  assert.match(unavailableMarkup, /current active records/);

  const openMarkup = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalUnavailableParticipantsNotice, {
    approval,
    participantsActive: true,
  }));
  assert.equal(openMarkup, "", "active exact participant records do not show a revocation notice");
});

test("revoked current device blocks a stale pending challenge in the rendered approval path", async () => {
  const now = new Date("2026-11-06T10:01:00Z");
  const currentPending = {
    ...approval,
    created_at: "2026-11-06T10:00:00Z",
    expires_at: "2026-11-06T10:02:00Z",
  };
  const currentOverview = familyOverviewWithDevices({}, { approver: { state: "revoked" } });
  const calls = [];
  const fetcher = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    calls.push({ route, method });
    if (route === `${api}/${currentPending.id}` && method === "GET") {
      return response({ contract_version: contract, approval: currentPending });
    }
    if (route === `${familyAPI}/me` && method === "GET") return response(currentOverview);
    return response({ error: "approval writes must be blocked by the current device state" }, 500);
  };

  const snapshot = await rehearsal.readFamilyDeviceApprovalWithCurrentOverview(
    () => rehearsal.readFamilyDeviceApproval(currentPending.id, fetcher), fetcher,
  );
  const participantsActive = rehearsal.familyDeviceApprovalParticipantsAreActive(snapshot.approval, snapshot.overview.devices);
  assert.equal(snapshot.approval.state, "pending", "the old challenge itself still appears pending");
  assert.equal(participantsActive, false, "the fresh overview shows the exact approver device has been revoked");
  const canApprove = rehearsal.canProceedWithFamilyDeviceApproval({
    state: snapshot.approval.state,
    baseMatches: rehearsal.familyDeviceApprovalBaseMatches(snapshot.approval, snapshot.overview.items[0]),
    participantsActive,
    confirmed: true,
    busy: false,
    expiresAt: snapshot.approval.expires_at,
    actionSHA256: snapshot.approval.action_sha256,
    now: now.getTime(),
  });
  assert.equal(canApprove, false, "a checked stale challenge cannot enable approval");

  const markup = renderToStaticMarkup(React.createElement(React.Fragment, null,
    React.createElement(rehearsal.FamilyDeviceApprovalUnavailableParticipantsNotice, {
      approval: snapshot.approval,
      participantsActive,
    }),
    React.createElement(rehearsal.FamilyDeviceApprovalChallengeActions, { approval: snapshot.approval },
      React.createElement("button", { type: "button", disabled: !canApprove }, "Approve exact action"),
    ),
  ));
  assert.match(markup, /role="alert"/);
  assert.match(markup, /cannot be approved, revoked, or executed/);
  assert.match(markup, /Refresh the current device records and prepare a new exact challenge/);
  assert.match(markup, /<button type="button" disabled="">Approve exact action<\/button>/);

  await assert.rejects(rehearsal.approveFamilyDeviceActionAfterRevalidation(
    currentPending,
    currentPending.approver_device_id,
    true,
    fetcher,
    now,
  ), (error) => error.status === 410 && /participating synthetic device is no longer active/.test(error.message));
  assert.deepEqual(calls, [
    { route: `${api}/${currentPending.id}`, method: "GET" },
    { route: `${familyAPI}/me`, method: "GET" },
    { route: `${api}/${currentPending.id}`, method: "GET" },
    { route: `${familyAPI}/me`, method: "GET" },
  ], "initial readback and final preflight use fresh GETs only; no approval write is sent");
});

test("reloaded expired challenge gives a safe next step and remains unable to approve or execute", async () => {
  const expired = { ...approval, state: "expired" };
  const calls = [];
  const fetcher = async (path, init = {}) => {
    calls.push({ path: String(path), method: init.method ?? "GET" });
    if (String(path) === `${api}/${approval.id}`) return response({ contract_version: contract, approval: expired });
    if (String(path) === "/api/v1/family-sharing/v1/me") return response(familyOverview());
    return response({ error: "unexpected route" }, 404);
  };

  const snapshot = await rehearsal.readFamilyDeviceApprovalWithCurrentOverview(
    () => rehearsal.readFamilyDeviceApproval(approval.id, fetcher), fetcher,
  );
  assert.deepEqual(calls, [
    { path: `${api}/${approval.id}`, method: "GET" },
    { path: "/api/v1/family-sharing/v1/me", method: "GET" },
  ], "reload reads only the exact challenge and current synthetic records");
  assert.equal(snapshot.approval.state, "expired");
  assert.equal(rehearsal.canProceedWithFamilyDeviceApproval({
    state: snapshot.approval.state,
    baseMatches: rehearsal.familyDeviceApprovalBaseMatches(snapshot.approval, snapshot.overview.items[0]),
    participantsActive: true,
    confirmed: true,
    busy: false,
    expiresAt: snapshot.approval.expires_at,
    actionSHA256: snapshot.approval.action_sha256,
    now: Date.parse("2026-11-04T20:01:00Z"),
  }), false, "a matching item, active devices, and confirmation cannot revive an expired challenge");

  const expiredMarkup = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalExpiredChallengeNotice, {
    approval: snapshot.approval,
  }));
  assert.match(expiredMarkup, /role="alert"/);
  assert.match(expiredMarkup, /service marked this challenge expired/i);
  assert.match(expiredMarkup, /expiry did not apply the proposed item change/i);
  assert.match(expiredMarkup, /review the current item version and digest plus both active synthetic device records/i);
  assert.match(expiredMarkup, /prepare a new exact challenge/i);
  assert.doesNotMatch(expiredMarkup, /SYNTHETIC_APPROVED_TITLE|Synthetic exact replacement wording/);
  assert.equal(renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalExpiredChallengeNotice, {
    approval,
    now: Date.parse("2026-11-04T20:01:00Z"),
  })), "", "live challenges do not show expired recovery instructions");
});

test("local expiry closes stale pending controls at the exact deadline and preserves action digest binding", () => {
  const beforeExpiry = Date.parse("2026-11-04T20:01:59.999Z");
  const atExpiry = Date.parse(approval.expires_at);
  assert.notEqual(approval.requester_device_id, approval.approver_device_id);
  assert.match(approval.action_sha256, /^[0-9a-f]{64}$/);
  assert.equal(rehearsal.familyDeviceApprovalTimeWindowOpen(approval, beforeExpiry), true);
  assert.equal(rehearsal.familyDeviceApprovalTimeWindowOpen(approval, atExpiry), false);

  const ready = {
    state: "pending",
    baseMatches: true,
    participantsActive: true,
    confirmed: true,
    busy: false,
    expiresAt: approval.expires_at,
    actionSHA256: approval.action_sha256,
  };
  assert.equal(rehearsal.canProceedWithFamilyDeviceApproval({ ...ready, now: beforeExpiry }), true);
  assert.equal(rehearsal.canProceedWithFamilyDeviceApproval({ ...ready, now: atExpiry }), false);
  assert.equal(rehearsal.canProceedWithFamilyDeviceApproval({ ...ready, actionSHA256: "invalid", now: beforeExpiry }), false);

  const notice = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalExpiredChallengeNotice, {
    approval,
    now: atExpiry,
  }));
  assert.match(notice, /role="alert"/);
  assert.match(notice, /displayed challenge expiry time has passed/);
  assert.match(notice, /will not approve, revoke, or execute it/);
  assert.match(notice, /No action request was sent/);
});

test("standalone panel states the synthetic identity and offline limits", () => {
  const html = renderToStaticMarkup(React.createElement(rehearsal.FamilyDeviceApprovalRehearsal));
  assert.match(html, /Review one exact device action/);
  assert.match(html, /Test records only/);
  assert.match(html, /do not prove two people, phone possession, native pairing/);
  assert.match(html, /no offline queue and does not retry actions automatically/);
});
