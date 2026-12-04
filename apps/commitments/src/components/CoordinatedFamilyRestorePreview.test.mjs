import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let restore;
let familyPanel;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  restore = await vite.ssrLoadModule("/src/components/CoordinatedFamilyRestorePreview.tsx");
  familyPanel = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function response(payload, status = 200) {
  return new Response(JSON.stringify(payload), { status, headers: { "Content-Type": "application/json" } });
}

function syntheticSnapshot() {
  return {
    revision: 8,
    compartments: [
      { id: "fcomp-a-synthetic", items: [{ id: "fitem-a-01", version: 3, content_sha256: "a".repeat(64) }] },
      { id: "fcomp-b-synthetic", items: [{ id: "fitem-b-01", version: 2, content_sha256: "b".repeat(64) }] },
    ],
    grants: [
      { id: "fgrant-a-synthetic", compartment_id: "fcomp-a-synthetic", state: "active" },
      { id: "fgrant-b-synthetic", compartment_id: "fcomp-b-synthetic", state: "active" },
    ],
    devices: [
      { id: "fdevice-a-synthetic", compartment_id: "fcomp-a-synthetic", state: "active" },
      { id: "fdevice-b-synthetic", compartment_id: "fcomp-b-synthetic", state: "active" },
    ],
  };
}

function syntheticCheckpoint(overrides = {}) {
  return {
    ...syntheticSnapshot(),
    deletion_checkpoint_status: "current",
    deleted_item_ids: [],
    compartment_deletion_checkpoints: [
      { compartment_id: "fcomp-a-synthetic", status: "current", deleted_item_ids: [] },
      { compartment_id: "fcomp-b-synthetic", status: "current", deleted_item_ids: [] },
    ],
    ...overrides,
  };
}

function rememberedSyncOperation(overrides = {}) {
  return {
    adultID: "adult-synth-recovery",
    deviceID: `fdevice_${"1".repeat(32)}`,
    compartmentID: `fcomp_${"2".repeat(32)}`,
    operationID: `fsyncop_${"3".repeat(32)}`,
    itemID: `fitem_${"4".repeat(32)}`,
    baseVersion: 5,
    title: "SECRET_SYNTHETIC_RETRY_TITLE",
    body: "SECRET_SYNTHETIC_RETRY_BODY",
    draftAvailable: true,
    ...overrides,
  };
}

function familyItemDigest(title, body) {
  return createHash("sha256").update(`${title}\0${body}`, "utf8").digest("hex");
}

function currentSyncOverview(operation = rememberedSyncOperation(), overrides = {}) {
  const compartmentID = operation.compartmentID || `fcomp_${"2".repeat(32)}`;
  return {
    contract_version: "bhg.family-sharing.v1",
    adult_id: operation.adultID,
    compartment_id: compartmentID,
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified",
    device_pairing: "synthetic_records_only",
    revision: 14,
    sync_cursor: 30,
    items: [{
      id: operation.itemID,
      compartment_id: compartmentID,
      title: "Synthetic current item",
      content_sha256: "a".repeat(64),
      version: operation.baseVersion,
      created_at: "2026-11-04T15:00:00Z",
    }],
    devices: [{
      id: operation.deviceID,
      adult_id: operation.adultID,
      compartment_id: compartmentID,
      label: "Synthetic device",
      state: "active",
      cursor: 24,
      created_at: "2026-11-04T15:00:00Z",
    }],
    incoming_invitations: [],
    outgoing_invitations: [],
    incoming_grants: [],
    outgoing_grants: [],
    ...overrides,
  };
}

function committedSyncReceipt(operation = rememberedSyncOperation(), overrides = {}) {
  return {
    contract_version: "bhg.family-device-sync.v2",
    operation_id: operation.operationID,
    device_id: operation.deviceID,
    item_id: operation.itemID,
    base_version: operation.baseVersion,
    item_version: operation.baseVersion + 1,
    cursor: 27,
    content_sha256: familyItemDigest(operation.title, operation.body),
    committed_at: "2026-11-04T15:01:00Z",
    ...overrides,
  };
}

test("matching two-compartment state is reviewable but never activated", async () => {
  const calls = [];
  const adapter = {
    async readCandidate() { calls.push("candidate"); return syntheticSnapshot(); },
    async readCurrentCheckpoint() { calls.push("current"); return syntheticCheckpoint(); },
  };

  const assessment = await restore.previewCoordinatedFamilyRestore(adapter);
  assert.deepEqual(calls, ["candidate", "current"], "the preview reads the candidate and current checkpoint in order");
  assert.equal(assessment.state, "matches_current");
  assert.equal(assessment.compartment_count, 2);
  assert.equal(assessment.candidate_item_count, 2);
  assert.equal(assessment.deletion_checkpoint_status, "current");
  assert.deepEqual(assessment.compartment_checkpoints, [
    { compartment_id: "fcomp-a-synthetic", status: "current", deleted_item_count: 0 },
    { compartment_id: "fcomp-b-synthetic", status: "current", deleted_item_count: 0 },
  ]);
  assert.deepEqual(assessment.blockers, []);
  assert.equal(assessment.activation_allowed, false, "matching synthetic state never authorizes restore activation");

  const markup = renderToStaticMarkup(React.createElement(restore.CoordinatedFamilyRestoreAssessmentView, { assessment }));
  assert.match(markup, /Matches synthetic checkpoint/);
  assert.match(markup, /remains quarantined/);
  assert.match(markup, /Activation<\/dt><dd>Disabled/);
  assert.match(markup, /Current deletion checkpoint<\/dt><dd>current/);
  assert.match(markup, /Per-compartment deletion checkpoints/);
  assert.match(markup, /fcomp-a-synthetic.*checkpoint current.*0 deleted-item records/);
  assert.match(markup, /fcomp-b-synthetic.*checkpoint current.*0 deleted-item records/);
  assert.match(markup, /do not establish a qualified witness authority/);
  assert.match(markup, /does not qualify archive authenticity, deletion freshness, native recovery, or activation/);
  assert.doesNotMatch(markup, /item-a-01|SYNTH-A-ALPHA/);
});

test("same item ID with a changed version or content digest blocks the restore candidate", () => {
  const cases = [
    {
      name: "changed version",
      change(item) { item.version += 1; },
      expected: /item fitem-a-01 version differs from the current checkpoint/,
    },
    {
      name: "changed content digest",
      change(item) { item.content_sha256 = "f".repeat(64); },
      expected: /item fitem-a-01 content digest differs from the current checkpoint/,
    },
  ];

  for (const testCase of cases) {
    const candidate = syntheticSnapshot();
    testCase.change(candidate.compartments[0].items[0]);
    const assessment = restore.assessCoordinatedFamilyRestore(candidate, syntheticCheckpoint());
    assert.equal(assessment.state, "blocked", testCase.name);
    assert.equal(assessment.activation_allowed, false, testCase.name);
    assert.ok(assessment.blockers.some((blocker) => testCase.expected.test(blocker)), testCase.name);
    const markup = renderToStaticMarkup(React.createElement(restore.CoordinatedFamilyRestoreAssessmentView, { assessment }));
    assert.match(markup, /Blocked.*remains quarantined/);
    assert.match(markup, /Activation<\/dt><dd>Disabled/);
    assert.doesNotMatch(markup, /Restore now|Activate restore/);
  }
});

test("stale grants, devices, and deleted items block a coordinated restore candidate", () => {
  const candidate = syntheticSnapshot();
  candidate.revision = 7;
  candidate.compartments[0].items.push({ id: "fitem-deleted-synthetic", version: 1, content_sha256: "c".repeat(64) });
  const current = syntheticCheckpoint({
    grants: [
      { id: "fgrant-a-synthetic", compartment_id: "fcomp-a-synthetic", state: "revoked" },
      { id: "fgrant-b-synthetic", compartment_id: "fcomp-b-synthetic", state: "active" },
    ],
    devices: [
      { id: "fdevice-a-synthetic", compartment_id: "fcomp-a-synthetic", state: "revoked" },
      { id: "fdevice-b-synthetic", compartment_id: "fcomp-b-synthetic", state: "active" },
    ],
    deleted_item_ids: ["fitem-deleted-synthetic"],
    compartment_deletion_checkpoints: [
      { compartment_id: "fcomp-a-synthetic", status: "current", deleted_item_ids: ["fitem-deleted-synthetic"] },
      { compartment_id: "fcomp-b-synthetic", status: "current", deleted_item_ids: [] },
    ],
  });

  const assessment = restore.assessCoordinatedFamilyRestore(candidate, current);
  assert.equal(assessment.state, "blocked");
  assert.equal(assessment.activation_allowed, false);
  assert.ok(assessment.blockers.some((blocker) => /revisions differ/.test(blocker)));
  assert.ok(assessment.blockers.some((blocker) => /reintroduces grant .* revoked/.test(blocker)));
  assert.ok(assessment.blockers.some((blocker) => /reintroduces device .* revoked/.test(blocker)));
  assert.ok(assessment.blockers.some((blocker) => /candidate compartment fcomp-a-synthetic contains deleted item fitem-deleted-synthetic listed under current checkpoint for compartment fcomp-a-synthetic/.test(blocker)));
});

test("connected preview blocks grant and device scope moved between compartments", async () => {
  const candidate = syntheticSnapshot();
  candidate.grants[0].compartment_id = "fcomp-b-synthetic";
  candidate.devices[0].compartment_id = "fcomp-b-synthetic";
  const calls = [];
  const assessment = await restore.previewCoordinatedFamilyRestore({
    async readCandidate() { calls.push("candidate"); return candidate; },
    async readCurrentCheckpoint() { calls.push("current"); return syntheticCheckpoint(); },
  });

  assert.deepEqual(calls, ["candidate", "current"]);
  assert.equal(assessment.state, "blocked");
  assert.equal(assessment.activation_allowed, false);
  assert.ok(assessment.blockers.some((blocker) => /grant fgrant-a-synthetic changes compartment scope from fcomp-a-synthetic to fcomp-b-synthetic/.test(blocker)));
  assert.ok(assessment.blockers.some((blocker) => /device fdevice-a-synthetic changes compartment scope from fcomp-a-synthetic to fcomp-b-synthetic/.test(blocker)));

  const markup = renderToStaticMarkup(React.createElement(restore.CoordinatedFamilyRestoreAssessmentView, { assessment }));
  assert.match(markup, /Blocked.*remains quarantined/);
  assert.match(markup, /changes compartment scope/);
  assert.match(markup, /Activation<\/dt><dd>Disabled/);
  assert.doesNotMatch(markup, /Restore now|Activate restore/);
});

test("partial compartment and item manifests remain quarantined", () => {
  const candidate = syntheticSnapshot();
  candidate.compartments.pop();
  candidate.grants = candidate.grants.filter((grant) => grant.compartment_id !== "fcomp-b-synthetic");
  candidate.devices = candidate.devices.filter((device) => device.compartment_id !== "fcomp-b-synthetic");
  const current = syntheticCheckpoint();

  const assessment = restore.assessCoordinatedFamilyRestore(candidate, current);
  assert.equal(assessment.state, "blocked");
  assert.ok(assessment.blockers.some((blocker) => /compartment set is partial/.test(blocker)));
  assert.ok(assessment.blockers.some((blocker) => /candidate omits current grant/.test(blocker)));
});

test("unqualified or missing deletion checkpoint fails closed", () => {
  const unqualified = restore.assessCoordinatedFamilyRestore(syntheticSnapshot(), syntheticCheckpoint({
    deletion_checkpoint_status: "not_qualified",
  }));
  assert.equal(unqualified.state, "blocked");
  assert.equal(unqualified.activation_allowed, false);
  assert.ok(unqualified.blockers.some((blocker) => /freshness is not established/.test(blocker)));

  const malformed = restore.assessCoordinatedFamilyRestore(
    { ...syntheticSnapshot(), compartments: [{ id: "same", items: [] }, { id: "same", items: [] }] },
    syntheticCheckpoint(),
  );
  assert.equal(malformed.state, "blocked");
  assert.ok(malformed.blockers.some((blocker) => /candidate compartment manifest is malformed/.test(blocker)));
});

test("stale or missing per-compartment deletion checkpoint stays visible and blocks restore", async () => {
  const cases = [
    {
      name: "stale compartment witness",
      checkpoint: syntheticCheckpoint({
        deleted_item_ids: ["fitem-a-deleted-synthetic"],
        compartment_deletion_checkpoints: [
          { compartment_id: "fcomp-a-synthetic", status: "stale", deleted_item_ids: ["fitem-a-deleted-synthetic"] },
          { compartment_id: "fcomp-b-synthetic", status: "current", deleted_item_ids: [] },
        ],
      }),
      expectedGlobalStatus: "current",
      expectedRow: /fcomp-a-synthetic.*checkpoint stale.*1 deleted-item record/,
      expectedBlocker: /Deletion checkpoint for compartment fcomp-a-synthetic is stale; freshness is not established/,
    },
    {
      name: "missing compartment witness",
      checkpoint: syntheticCheckpoint({ compartment_deletion_checkpoints: [
        { compartment_id: "fcomp-a-synthetic", status: "current", deleted_item_ids: [] },
      ] }),
      expectedGlobalStatus: "malformed",
      expectedRow: /fcomp-b-synthetic.*checkpoint missing.*0 deleted-item records/,
      expectedBlocker: /Deletion checkpoint for compartment fcomp-b-synthetic is missing; freshness is not established/,
    },
    {
      name: "ambiguous duplicate compartment witness",
      checkpoint: syntheticCheckpoint({ compartment_deletion_checkpoints: [
        { compartment_id: "fcomp-a-synthetic", status: "current", deleted_item_ids: [] },
        { compartment_id: "fcomp-a-synthetic", status: "stale", deleted_item_ids: [] },
        { compartment_id: "fcomp-b-synthetic", status: "current", deleted_item_ids: [] },
      ] }),
      expectedGlobalStatus: "malformed",
      expectedRow: /fcomp-a-synthetic.*checkpoint malformed.*0 deleted-item records/,
      expectedBlocker: /current checkpoint is malformed or incomplete/,
    },
  ];

  for (const testCase of cases) {
    const calls = [];
    const assessment = await restore.previewCoordinatedFamilyRestore({
      async readCandidate() { calls.push("candidate"); return syntheticSnapshot(); },
      async readCurrentCheckpoint() { calls.push("checkpoint"); return testCase.checkpoint; },
    });
    assert.deepEqual(calls, ["candidate", "checkpoint"], `${testCase.name}: the existing preview reads both exact snapshots`);
    assert.equal(assessment.state, "blocked", testCase.name);
    assert.equal(assessment.activation_allowed, false, testCase.name);
    assert.equal(assessment.deletion_checkpoint_status, testCase.expectedGlobalStatus, testCase.name);
    assert.ok(assessment.blockers.some((blocker) => testCase.expectedBlocker.test(blocker)), testCase.name);
    const markup = renderToStaticMarkup(React.createElement(restore.CoordinatedFamilyRestoreAssessmentView, { assessment }));
    assert.ok(markup.includes(`Current deletion checkpoint</dt><dd>${testCase.expectedGlobalStatus}</dd>`), testCase.name);
    assert.match(markup, testCase.expectedRow);
    assert.match(markup, /Activation<\/dt><dd>Disabled/);
    assert.match(markup, /remains quarantined/);
    assert.doesNotMatch(markup, /Restore now|Activate restore/);
  }
});

test("malformed global checkpoint and extra or mismatched compartment rows stay visibly quarantined", async () => {
  const cases = [
    {
      name: "checkpoint response is absent",
      checkpoint: null,
      expectedGlobalStatus: "missing",
      expectedRow: /No per-compartment checkpoint detail is available/,
      expectedBlocker: /Current deletion checkpoint is missing; freshness is not established/,
    },
    {
      name: "checkpoint response has the wrong shape",
      checkpoint: ["not a checkpoint object"],
      expectedGlobalStatus: "malformed",
      expectedRow: /No per-compartment checkpoint detail is available/,
      expectedBlocker: /Current deletion checkpoint is malformed; freshness is not established/,
    },
    {
      name: "unknown global checkpoint status",
      checkpoint: syntheticCheckpoint({ deletion_checkpoint_status: "future-status" }),
      expectedGlobalStatus: "malformed",
      expectedRow: /fcomp-a-synthetic.*checkpoint current.*0 deleted-item records/,
      expectedBlocker: /Current deletion checkpoint is malformed; freshness is not established/,
    },
    {
      name: "malformed global deleted-item list",
      checkpoint: syntheticCheckpoint({ deleted_item_ids: "fitem-not-an-array" }),
      expectedGlobalStatus: "malformed",
      expectedRow: /fcomp-a-synthetic.*checkpoint malformed.*0 deleted-item records/,
      expectedBlocker: /Per-compartment deleted-item records do not match the aggregate deletion checkpoint list/,
    },
    {
      name: "extra compartment row",
      checkpoint: syntheticCheckpoint({ compartment_deletion_checkpoints: [
        { compartment_id: "fcomp-a-synthetic", status: "current", deleted_item_ids: [] },
        { compartment_id: "fcomp-b-synthetic", status: "current", deleted_item_ids: [] },
        { compartment_id: "fcomp-extra-synthetic", status: "current", deleted_item_ids: [] },
      ] }),
      expectedGlobalStatus: "malformed",
      expectedRow: /fcomp-extra-synthetic.*checkpoint malformed.*0 deleted-item records/,
      expectedBlocker: /per-compartment deletion checkpoint inventory is incomplete, duplicated, or includes an unexpected compartment/,
    },
    {
      name: "compartment row is assigned to the wrong compartment",
      checkpoint: syntheticCheckpoint({ compartment_deletion_checkpoints: [
        { compartment_id: "fcomp-a-synthetic", status: "current", deleted_item_ids: [] },
        { compartment_id: "fcomp-moved-synthetic", status: "current", deleted_item_ids: [] },
      ] }),
      expectedGlobalStatus: "malformed",
      expectedRow: /fcomp-moved-synthetic.*checkpoint malformed.*0 deleted-item records/,
      expectedBlocker: /per-compartment deletion checkpoint inventory is incomplete, duplicated, or includes an unexpected compartment/,
    },
    {
      name: "per-compartment deleted IDs disagree with aggregate list",
      checkpoint: syntheticCheckpoint({ compartment_deletion_checkpoints: [
        { compartment_id: "fcomp-a-synthetic", status: "current", deleted_item_ids: ["fitem-a-unbound-synthetic"] },
        { compartment_id: "fcomp-b-synthetic", status: "current", deleted_item_ids: [] },
      ] }),
      expectedGlobalStatus: "malformed",
      expectedRow: /fcomp-a-synthetic.*checkpoint malformed.*1 deleted-item record/,
      expectedBlocker: /Per-compartment deleted-item records do not match the aggregate deletion checkpoint list/,
    },
  ];

  for (const testCase of cases) {
    const calls = [];
    const assessment = await restore.previewCoordinatedFamilyRestore({
      async readCandidate() { calls.push("candidate"); return syntheticSnapshot(); },
      async readCurrentCheckpoint() { calls.push("checkpoint"); return testCase.checkpoint; },
    });
    assert.deepEqual(calls, ["candidate", "checkpoint"], `${testCase.name}: both snapshots are read once`);
    assert.equal(assessment.state, "blocked", testCase.name);
    assert.equal(assessment.activation_allowed, false, testCase.name);
    assert.equal(assessment.deletion_checkpoint_status, testCase.expectedGlobalStatus, testCase.name);
    assert.ok(assessment.blockers.some((blocker) => testCase.expectedBlocker.test(blocker)), testCase.name);
    const markup = renderToStaticMarkup(React.createElement(restore.CoordinatedFamilyRestoreAssessmentView, { assessment }));
    assert.match(markup, /Blocked.*remains quarantined/);
    assert.match(markup, testCase.expectedRow);
    assert.ok(markup.includes(`Current deletion checkpoint</dt><dd>${testCase.expectedGlobalStatus}</dd>`), testCase.name);
    assert.match(markup, /Activation<\/dt><dd>Disabled/);
    assert.doesNotMatch(markup, /Restore now|Activate restore/);
  }
});

test("duplicate item identity across compartments keeps both projections quarantined", () => {
  const candidate = syntheticSnapshot();
  candidate.compartments[1].items[0].id = candidate.compartments[0].items[0].id;

  const candidateAssessment = restore.assessCoordinatedFamilyRestore(candidate, syntheticCheckpoint());
  assert.equal(candidateAssessment.state, "blocked");
  assert.equal(candidateAssessment.activation_allowed, false);
  assert.ok(candidateAssessment.blockers.some((blocker) => /candidate compartment manifest is malformed/.test(blocker)));

  const current = syntheticCheckpoint();
  current.compartments[1].items[0].id = current.compartments[0].items[0].id;
  const currentAssessment = restore.assessCoordinatedFamilyRestore(syntheticSnapshot(), current);
  assert.equal(currentAssessment.state, "blocked");
  assert.equal(currentAssessment.activation_allowed, false);
  assert.ok(currentAssessment.blockers.some((blocker) => /current checkpoint is malformed/.test(blocker)));

  for (const assessment of [candidateAssessment, currentAssessment]) {
    const markup = renderToStaticMarkup(React.createElement(restore.CoordinatedFamilyRestoreAssessmentView, { assessment }));
    assert.match(markup, /Blocked.*remains quarantined/);
    assert.match(markup, /Activation<\/dt><dd>Disabled/);
    assert.doesNotMatch(markup, /Restore now|Activate restore/);
  }
});

test("missing current grant or device inventory stays visibly quarantined", async (t) => {
  for (const field of ["grants", "devices"]) {
    await t.test(`missing ${field} authority snapshot`, async () => {
      const current = syntheticCheckpoint();
      delete current[field];
      const calls = [];
      const assessment = await restore.previewCoordinatedFamilyRestore({
        async readCandidate() { calls.push("candidate"); return syntheticSnapshot(); },
        async readCurrentCheckpoint() { calls.push("current"); return current; },
      });

      assert.deepEqual(calls, ["candidate", "current"]);
      assert.equal(assessment.state, "blocked");
      assert.equal(assessment.activation_allowed, false);
      assert.ok(assessment.blockers.some((blocker) => new RegExp(`current ${field.slice(0, -1)} authority snapshot is missing or malformed`).test(blocker)));
      const markup = renderToStaticMarkup(React.createElement(restore.CoordinatedFamilyRestoreAssessmentView, { assessment }));
      assert.match(markup, /Blocked.*remains quarantined/);
      assert.match(markup, /Current deletion checkpoint<\/dt><dd>current/);
      assert.match(markup, /Activation<\/dt><dd>Disabled/);
      assert.match(markup, /authority snapshot is missing or malformed/);
      assert.doesNotMatch(markup, /Restore now|Activate restore/);
    });
  }
});

test("panel requires synthetic confirmation and exposes only a read-only comparison action", () => {
  const html = renderToStaticMarkup(React.createElement(restore.CoordinatedFamilyRestorePreview, {
    adapter: {
      async readCandidate() { return syntheticSnapshot(); },
      async readCurrentCheckpoint() { return syntheticCheckpoint(); },
    },
  }));
  assert.match(html, /synthetic state only/);
  assert.match(html, /Compare candidate with current checkpoint/);
  assert.match(html, /<button type="button" disabled="">/);
  assert.doesNotMatch(html, /type="file"|Restore now|Activate restore/);
});

test("current checkpoint read failure is not retried or converted into a restore action", async () => {
  const calls = [];
  await assert.rejects(restore.previewCoordinatedFamilyRestore({
    async readCandidate() { calls.push("candidate"); return syntheticSnapshot(); },
    async readCurrentCheckpoint() { calls.push("current"); throw new Error("synthetic adapter unavailable"); },
  }), /synthetic adapter unavailable/);
  assert.deepEqual(calls, ["candidate", "current"]);
});

test("Workbench consumer uses a matching two-compartment synthetic candidate and keeps activation disabled", async () => {
  const adapter = restore.createSyntheticCoordinatedFamilyRestoreAdapter();
  const assessment = await restore.previewCoordinatedFamilyRestore(adapter);
  assert.equal(assessment.state, "matches_current");
  assert.equal(assessment.compartment_count, 2);
  assert.equal(assessment.activation_allowed, false);

  const html = renderToStaticMarkup(React.createElement(restore.SyntheticCoordinatedFamilyRestorePreview));
  assert.match(html, /Compare a family restore candidate/);
  assert.match(html, /synthetic state only/);
  assert.match(html, /disabled/);
  assert.doesNotMatch(html, /Restore now|Activate restore/);
});

test("reload recovery reads current checkpoint and exact receipt with GET only and shows a redacted committed result", async () => {
  const operation = rememberedSyncOperation();
  const overview = currentSyncOverview(operation);
  const receipt = committedSyncReceipt(operation);
  overview.items[0].version = receipt.item_version;
  overview.items[0].content_sha256 = receipt.content_sha256;
  const calls = [];
  const adapter = restore.createFamilyDeviceSyncReloadRecoveryAdapter(async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (String(path) === "/api/v1/family-sharing/v1/me") return response(overview);
    if (String(path) === `/api/v1/family-sharing/v1/devices/${operation.deviceID}/operations/${operation.operationID}`) {
      return response({ contract_version: "bhg.family-device-sync.v2", receipt });
    }
    return response({ error: "unexpected route" }, 404);
  });

  const assessment = await restore.inspectFamilyDeviceSyncAfterReload(operation, adapter);
  assert.deepEqual(calls.map(({ path, init }) => ({ path, method: init.method, body: init.body })), [
    { path: "/api/v1/family-sharing/v1/me", method: "GET", body: undefined },
    { path: `/api/v1/family-sharing/v1/devices/${operation.deviceID}/operations/${operation.operationID}`, method: "GET", body: undefined },
    { path: "/api/v1/family-sharing/v1/me", method: "GET", body: undefined },
  ], "reload recovery reads the current scope, exact receipt, and current scope again without redispatch");
  assert.equal(calls.every(({ init }) => init.credentials === "same-origin" && init.cache === "no-store"), true);
  assert.equal(assessment.state, "receipt_found");
  assert.equal(assessment.receipt_status, "found");
  assert.equal(assessment.service_revision, 14);
  assert.equal(assessment.sync_cursor, 30);
  assert.equal(assessment.device_cursor, 24);
  assert.equal(assessment.current_scope_matches, true);
  assert.equal(assessment.replay_scope_matches, false);
  assert.equal(assessment.request_dispatched, false);

  const markup = renderToStaticMarkup(React.createElement(restore.FamilyDeviceSyncReloadRecoveryAssessmentView, {
    assessment,
    confirmed: false,
    disabled: false,
    onConfirm() {},
    onReviewConfirmed() {},
  }));
  assert.match(markup, /Committed operation receipt recovered.*no sync was resent/);
  assert.match(markup, /Current service revision<\/dt><dd>14/);
  assert.match(markup, /current sync cursor<\/dt><dd>30/i);
  assert.match(markup, /cursor 24/i);
  assert.match(markup, /Device cursor 24 is behind service cursor 30 by 6/);
  assert.match(markup, new RegExp(receipt.content_sha256));
  assert.doesNotMatch(markup, /SECRET_SYNTHETIC_RETRY_TITLE|SECRET_SYNTHETIC_RETRY_BODY/);
  assert.match(markup, /<button type="button" disabled="">Confirm receipt and current-scope review/);
  const confirmedMarkup = renderToStaticMarkup(React.createElement(restore.FamilyDeviceSyncReloadRecoveryAssessmentView, {
    assessment,
    confirmed: true,
    disabled: false,
    onConfirm() {},
    onReviewConfirmed() {},
  }));
  assert.match(confirmedMarkup, /<button type="button">Confirm receipt and current-scope review/);
});

test("missing receipt enables only an explicit exact current-scope re-review and never sends a sync", async () => {
  const operation = rememberedSyncOperation();
  const calls = [];
  const adapter = restore.createFamilyDeviceSyncReloadRecoveryAdapter(async (path, init = {}) => {
    calls.push({ path: String(path), method: init.method, body: init.body });
    if (String(path) === "/api/v1/family-sharing/v1/me") return response(currentSyncOverview(operation));
    if (String(path) === `/api/v1/family-sharing/v1/devices/${operation.deviceID}/operations/${operation.operationID}`) {
      return response({ error: "not found" }, 404);
    }
    return response({ error: "unexpected route" }, 404);
  });

  const assessment = await restore.inspectFamilyDeviceSyncAfterReload(operation, adapter);
  assert.equal(assessment.state, "needs_review");
  assert.equal(assessment.receipt_status, "not_found");
  assert.equal(assessment.replay_scope_matches, true);
  assert.equal(assessment.request_dispatched, false);
  assert.equal(restore.canConfirmFamilyDeviceSyncReloadReview(assessment, false, false), false);
  assert.equal(restore.canConfirmFamilyDeviceSyncReloadReview(assessment, true, false), true);
  assert.deepEqual(calls.map(({ path, method, body }) => ({ path, method, body })), [
    { path: "/api/v1/family-sharing/v1/me", method: "GET", body: undefined },
    { path: `/api/v1/family-sharing/v1/devices/${operation.deviceID}/operations/${operation.operationID}`, method: "GET", body: undefined },
    { path: "/api/v1/family-sharing/v1/me", method: "GET", body: undefined },
  ]);

  const review = renderToStaticMarkup(React.createElement(restore.FamilyDeviceSyncReloadRecoveryAssessmentView, {
    assessment,
    operation,
    confirmed: false,
    disabled: false,
    onConfirm() {},
    onReviewConfirmed() {},
  }));
  assert.match(review, /No receipt found.*review the current exact scope/);
  assert.match(review, /item base version\/digest/);
  assert.match(review, /Exact synthetic action/);
  assert.match(review, /SECRET_SYNTHETIC_RETRY_TITLE/);
  assert.match(review, /SECRET_SYNTHETIC_RETRY_BODY/);
  assert.match(review, /<button type="button" disabled="">Confirm current scope for retry review/);
  assert.doesNotMatch(review, /sync" method="POST/);
  const confirmedReview = renderToStaticMarkup(React.createElement(restore.FamilyDeviceSyncReloadRecoveryAssessmentView, {
    assessment,
    operation,
    confirmed: true,
    disabled: false,
    onConfirm() {},
    onReviewConfirmed() {},
  }));
  assert.match(confirmedReview, /<button type="button">Confirm current scope for retry review/);
});

test("a receipt whose digest differs from the retained action is blocked and hidden", async () => {
  const operation = rememberedSyncOperation();
  const receipt = committedSyncReceipt(operation, { content_sha256: "f".repeat(64) });
  const overview = currentSyncOverview(operation);
  overview.items[0].version = receipt.item_version;
  overview.items[0].content_sha256 = receipt.content_sha256;
  const assessment = await restore.inspectFamilyDeviceSyncAfterReload(operation, {
    async readCurrentOverview() { return overview; },
    async readReceipt() { return receipt; },
  });

  assert.equal(assessment.state, "blocked");
  assert.equal(assessment.receipt, null);
  assert.equal(assessment.replay_scope_matches, false);
  assert.ok(assessment.blockers.some((blocker) => /digest differs from the exact retained action/.test(blocker)));
  assert.equal(restore.canConfirmFamilyDeviceSyncReloadReview(assessment, true, false), false);
});

test("missing retained title or wording never enables same-operation retry review", async () => {
  const operation = rememberedSyncOperation({ title: "", body: "", draftAvailable: false });
  const assessment = await restore.inspectFamilyDeviceSyncAfterReload(operation, {
    async readCurrentOverview() { return currentSyncOverview(operation); },
    async readReceipt() { throw new familyPanel.FamilySharingError(404, "not found"); },
  });

  assert.equal(assessment.state, "blocked");
  assert.equal(assessment.replay_scope_matches, false);
  assert.ok(assessment.blockers.some((blocker) => /title and wording are not retained/.test(blocker)));
  assert.equal(restore.canConfirmFamilyDeviceSyncReloadReview(assessment, true, false), false);
});

test("explicit re-review rereads state and invokes the retry-review callback only for the unchanged operation and checkpoint", async (t) => {
  await t.test("unchecked confirmation performs no reads and invokes no callback", async () => {
    const operation = rememberedSyncOperation();
    const overview = currentSyncOverview(operation);
    let reads = 0;
    let callbacks = 0;
    const adapter = {
      async readCurrentOverview() { reads += 1; return overview; },
      async readReceipt() { throw new familyPanel.FamilySharingError(404, "not found"); },
    };
    const assessment = await restore.inspectFamilyDeviceSyncAfterReload(operation, adapter);
    reads = 0;
    const result = await restore.revalidateFamilyDeviceSyncReloadReview(
      operation, restore.familyDeviceSyncReloadOperationBinding(operation), assessment, false, adapter, () => { callbacks += 1; },
    );

    assert.equal(result.confirmed, false);
    assert.equal(reads, 0);
    assert.equal(callbacks, 0);
  });

  await t.test("changed wording under the same operation ID is rejected before lookup", async () => {
    const operation = rememberedSyncOperation();
    const overview = currentSyncOverview(operation);
    let reads = 0;
    let callbacks = 0;
    const adapter = {
      async readCurrentOverview() { reads += 1; return overview; },
      async readReceipt() { throw new familyPanel.FamilySharingError(404, "not found"); },
    };
    const assessment = await restore.inspectFamilyDeviceSyncAfterReload(operation, adapter);
    reads = 0;
    const changedOperation = { ...operation, body: `${operation.body} changed` };
    const result = await restore.revalidateFamilyDeviceSyncReloadReview(
      changedOperation, restore.familyDeviceSyncReloadOperationBinding(operation), assessment, true, adapter, () => { callbacks += 1; },
    );

    assert.equal(result.confirmed, false);
    assert.match(result.reason, /changed after review/);
    assert.equal(reads, 0);
    assert.equal(callbacks, 0);
  });

  await t.test("changed cursor after review refreshes the assessment but does not invoke callback", async () => {
    const operation = rememberedSyncOperation();
    const overview = currentSyncOverview(operation);
    let reads = 0;
    let callbacks = 0;
    const firstAdapter = {
      async readCurrentOverview() { return overview; },
      async readReceipt() { throw new familyPanel.FamilySharingError(404, "not found"); },
    };
    const assessment = await restore.inspectFamilyDeviceSyncAfterReload(operation, firstAdapter);
    const changed = structuredClone(overview);
    changed.sync_cursor += 1;
    const changedAdapter = {
      async readCurrentOverview() { reads += 1; return changed; },
      async readReceipt() { reads += 1; throw new familyPanel.FamilySharingError(404, "not found"); },
    };
    const result = await restore.revalidateFamilyDeviceSyncReloadReview(
      operation, restore.familyDeviceSyncReloadOperationBinding(operation), assessment, true, changedAdapter, () => { callbacks += 1; },
    );

    assert.equal(result.confirmed, false);
    assert.equal(result.assessment.sync_cursor, overview.sync_cursor + 1);
    assert.match(result.reason, /checkpoint changed after review/);
    assert.equal(reads, 3, "the confirmation re-reads overview, exact operation receipt, and overview again");
    assert.equal(callbacks, 0);
  });

  await t.test("payload mutation during the fresh lookup is rejected", async () => {
    const operation = rememberedSyncOperation();
    const overview = currentSyncOverview(operation);
    let reads = 0;
    let callbacks = 0;
    const firstAdapter = {
      async readCurrentOverview() { return overview; },
      async readReceipt() { throw new familyPanel.FamilySharingError(404, "not found"); },
    };
    const assessment = await restore.inspectFamilyDeviceSyncAfterReload(operation, firstAdapter);
    const adapter = {
      async readCurrentOverview() {
        reads += 1;
        if (reads === 1) operation.body = `${operation.body} changed during lookup`;
        return overview;
      },
      async readReceipt() { reads += 1; throw new familyPanel.FamilySharingError(404, "not found"); },
    };
    const result = await restore.revalidateFamilyDeviceSyncReloadReview(
      operation, restore.familyDeviceSyncReloadOperationBinding(rememberedSyncOperation()), assessment, true, adapter, () => { callbacks += 1; },
    );

    assert.equal(result.confirmed, false);
    assert.match(result.reason, /changed during re-review/);
    assert.equal(reads, 3);
    assert.equal(callbacks, 0);
  });

  await t.test("changed device or exact item checkpoint after review denies callback", async (nested) => {
    const cases = [
      { name: "device cursor", change(overview) { overview.devices[0].cursor += 1; } },
      { name: "item version", change(overview) { overview.items[0].version += 1; } },
      { name: "item digest", change(overview) { overview.items[0].content_sha256 = "f".repeat(64); } },
      { name: "device revocation", change(overview) { overview.devices[0].state = "revoked"; } },
    ];
    for (const testCase of cases) {
      await nested.test(testCase.name, async () => {
        const operation = rememberedSyncOperation();
        const original = currentSyncOverview(operation);
        const assessment = await restore.inspectFamilyDeviceSyncAfterReload(operation, {
          async readCurrentOverview() { return original; },
          async readReceipt() { throw new familyPanel.FamilySharingError(404, "not found"); },
        });
        const changed = structuredClone(original);
        testCase.change(changed);
        let callbacks = 0;
        const result = await restore.revalidateFamilyDeviceSyncReloadReview(
          operation,
          restore.familyDeviceSyncReloadOperationBinding(operation),
          assessment,
          true,
          {
            async readCurrentOverview() { return changed; },
            async readReceipt() { throw new familyPanel.FamilySharingError(404, "not found"); },
          },
          () => { callbacks += 1; },
        );

        assert.equal(result.confirmed, false);
        assert.match(result.reason, /checkpoint changed after review/);
        assert.equal(callbacks, 0);
      });
    }
  });

  await t.test("stable exact action and checkpoint invoke only the parent review callback", async () => {
    const operation = rememberedSyncOperation();
    const overview = currentSyncOverview(operation);
    let calls = 0;
    let callbacks = 0;
    const adapter = {
      async readCurrentOverview() { calls += 1; return overview; },
      async readReceipt() { calls += 1; throw new familyPanel.FamilySharingError(404, "not found"); },
    };
    const assessment = await restore.inspectFamilyDeviceSyncAfterReload(operation, adapter);
    calls = 0;
    const result = await restore.revalidateFamilyDeviceSyncReloadReview(
      operation, restore.familyDeviceSyncReloadOperationBinding(operation), assessment, true, adapter, (fresh) => {
        callbacks += 1;
        assert.equal(fresh.request_dispatched, false);
        assert.equal(fresh.operation_id, operation.operationID);
      },
    );

    assert.equal(result.confirmed, true);
    assert.equal(result.assessment.state, "needs_review");
    assert.equal(calls, 3);
    assert.equal(callbacks, 1);
  });
});

test("overview changes during receipt lookup suppress receipts and block retry review", async (t) => {
  const operation = rememberedSyncOperation();
  const cases = [
    { name: "item compartment changes", receiptFound: true, change(overview) { overview.items[0].compartment_id = `fcomp_${"9".repeat(32)}`; } },
    { name: "item version changes", receiptFound: true, change(overview) { overview.items[0].version += 1; } },
    { name: "item digest changes", receiptFound: true, change(overview) { overview.items[0].content_sha256 = "b".repeat(64); } },
    { name: "service revision changes", receiptFound: false, change(overview) { overview.revision += 1; } },
    { name: "sync cursor changes", receiptFound: false, change(overview) { overview.sync_cursor += 1; } },
    { name: "device cursor changes", receiptFound: false, change(overview) { overview.devices[0].cursor += 1; } },
    { name: "device is revoked", receiptFound: true, change(overview) { overview.devices[0].state = "revoked"; } },
    { name: "device compartment changes", receiptFound: false, change(overview) { overview.devices[0].compartment_id = `fcomp_${"9".repeat(32)}`; } },
    { name: "owner adult changes", receiptFound: false, change(overview) { overview.adult_id = "adult-synth-other"; } },
    { name: "owner compartment changes", receiptFound: false, change(overview) { overview.compartment_id = `fcomp_${"9".repeat(32)}`; } },
  ];

  for (const testCase of cases) {
    await t.test(testCase.name, async () => {
      const firstOverview = currentSyncOverview(operation);
      const secondOverview = structuredClone(firstOverview);
      testCase.change(secondOverview);
      const calls = [];
      let overviewReads = 0;
      const assessment = await restore.inspectFamilyDeviceSyncAfterReload(operation, {
        async readCurrentOverview() {
          calls.push("overview");
          overviewReads += 1;
          return overviewReads === 1 ? firstOverview : secondOverview;
        },
        async readReceipt() {
          calls.push("receipt");
          if (testCase.receiptFound) return committedSyncReceipt(operation);
          throw new familyPanel.FamilySharingError(404, "not found");
        },
      });

      assert.equal(assessment.state, "blocked");
      assert.equal(assessment.receipt, null, "a receipt cannot be presented against a changed overview");
      assert.equal(assessment.replay_scope_matches, false);
      assert.equal(assessment.request_dispatched, false);
      assert.equal(restore.canConfirmFamilyDeviceSyncReloadReview(assessment, true, false), false);
      assert.ok(assessment.blockers.some((blocker) => /changed during receipt lookup|incomplete before or after receipt lookup/.test(blocker)));
      assert.deepEqual(calls, ["overview", "receipt", "overview"]);
    });
  }
});

test("unavailable second overview blocks recovery and suppresses a receipt already read", async () => {
  const operation = rememberedSyncOperation();
  let overviewReads = 0;
  const assessment = await restore.inspectFamilyDeviceSyncAfterReload(operation, {
    async readCurrentOverview() {
      overviewReads += 1;
      if (overviewReads === 1) return currentSyncOverview(operation);
      throw new Error("synthetic overview unavailable");
    },
    async readReceipt() { return committedSyncReceipt(operation); },
  });

  assert.equal(overviewReads, 2);
  assert.equal(assessment.state, "blocked");
  assert.equal(assessment.receipt, null);
  assert.equal(assessment.replay_scope_matches, false);
  assert.equal(assessment.request_dispatched, false);
  assert.equal(restore.canConfirmFamilyDeviceSyncReloadReview(assessment, true, false), false);
  assert.ok(assessment.blockers.some((blocker) => /could not be re-read after receipt lookup/.test(blocker)));
});

test("changed or incomplete current device/item scope blocks reload retry review", async (t) => {
  const operation = rememberedSyncOperation();
  const cases = [
    {
      name: "revoked device",
      overview: currentSyncOverview(operation, { devices: [{ ...currentSyncOverview(operation).devices[0], state: "revoked" }] }),
      expected: /no longer active/,
    },
    {
      name: "moved device compartment",
      overview: currentSyncOverview(operation, { devices: [{ ...currentSyncOverview(operation).devices[0], compartment_id: `fcomp_${"9".repeat(32)}` }] }),
      expected: /owner, device, or item compartment differs/,
    },
    {
      name: "moved item compartment",
      overview: currentSyncOverview(operation, { items: [{ ...currentSyncOverview(operation).items[0], compartment_id: `fcomp_${"9".repeat(32)}` }] }),
      expected: /owner, device, or item compartment differs/,
    },
    {
      name: "stale item base",
      overview: currentSyncOverview(operation, { items: [{ ...currentSyncOverview(operation).items[0], version: operation.baseVersion + 1 }] }),
      expected: /current item version differs from the remembered base/,
    },
    {
      name: "missing service revision",
      overview: (() => { const current = currentSyncOverview(operation); delete current.revision; return current; })(),
      expected: /service overview revision is missing or invalid/,
    },
  ];

  for (const testCase of cases) {
    await t.test(testCase.name, async () => {
      let receiptCalls = 0;
      const assessment = await restore.inspectFamilyDeviceSyncAfterReload(operation, {
        async readCurrentOverview() { return testCase.overview; },
        async readReceipt() { receiptCalls += 1; throw new familyPanel.FamilySharingError(404, "not found"); },
      });
      assert.equal(assessment.state, "blocked");
      assert.equal(assessment.replay_scope_matches, false);
      assert.equal(assessment.request_dispatched, false);
      assert.ok(assessment.blockers.some((blocker) => testCase.expected.test(blocker)));
      assert.equal(restore.canConfirmFamilyDeviceSyncReloadReview(assessment, true, false), false);
      assert.equal(receiptCalls, 1, "the adapter performs one status GET; it cannot submit a sync");
    });
  }
});

test("reload recovery preview exposes only the opaque operation reference before readback", () => {
  const operation = rememberedSyncOperation();
  const html = renderToStaticMarkup(React.createElement(restore.FamilyDeviceSyncReloadRecoveryPreview, {
    operation,
    adapter: {
      async readCurrentOverview() { return currentSyncOverview(operation); },
      async readReceipt() { throw new familyPanel.FamilySharingError(404, "not found"); },
    },
  }));
  assert.match(html, /Check the earlier sync without resending it/);
  assert.match(html, new RegExp(operation.operationID));
  assert.match(html, /Read current checkpoint and operation receipt/);
  assert.doesNotMatch(html, /SECRET_SYNTHETIC_RETRY_TITLE|SECRET_SYNTHETIC_RETRY_BODY|Retry same operation|POST/);
});
