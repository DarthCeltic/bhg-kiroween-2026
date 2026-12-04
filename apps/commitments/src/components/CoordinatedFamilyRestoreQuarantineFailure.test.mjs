import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let restore;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  restore = await vite.ssrLoadModule("/src/components/CoordinatedFamilyRestorePreview.tsx");
});

after(async () => {
  await vite?.close();
});

function candidateSnapshot() {
  return {
    revision: 21,
    compartments: [{
      id: "fcomp-synthetic-restore",
      items: [{ id: "fitem-synthetic-current", version: 1, content_sha256: "a".repeat(64) }],
    }],
    grants: [{ id: "fgrant-synthetic-restore", compartment_id: "fcomp-synthetic-restore", state: "active" }],
    devices: [{ id: "fdevice-synthetic-restore", compartment_id: "fcomp-synthetic-restore", state: "active" }],
  };
}

function currentCheckpoint(overrides = {}) {
  return {
    ...candidateSnapshot(),
    deletion_checkpoint_status: "current",
    deleted_item_ids: [],
    compartment_deletion_checkpoints: [
      { compartment_id: "fcomp-synthetic-restore", status: "current", deleted_item_ids: [] },
    ],
    ...overrides,
  };
}

function assertVisibleQuarantine(candidate, checkpoint, reason) {
  const assessment = restore.assessCoordinatedFamilyRestore(candidate, checkpoint);
  assert.equal(assessment.state, "blocked", reason);
  assert.equal(assessment.activation_allowed, false, reason);
  const markup = renderToStaticMarkup(React.createElement(restore.CoordinatedFamilyRestoreAssessmentView, { assessment }));
  assert.match(markup, /Blocked.*remains quarantined/, reason);
  assert.match(markup, /Activation<\/dt><dd>Disabled/, reason);
  return { assessment, markup };
}

test("missing deletion checkpoint evidence blocks the visible restore preview", () => {
  const incomplete = currentCheckpoint();
  delete incomplete.deletion_checkpoint_status;
  delete incomplete.deleted_item_ids;

  const { assessment, markup } = assertVisibleQuarantine(candidateSnapshot(), incomplete,
    "missing rollback-resistant deletion evidence cannot activate a candidate");
  assert.ok(assessment.blockers.some((blocker) => /current checkpoint is malformed or incomplete/.test(blocker)));
  assert.ok(assessment.blockers.some((blocker) => /deletion checkpoint is missing; freshness is not established/.test(blocker)));
  assert.match(markup, /Current deletion checkpoint is missing/);
  assert.doesNotMatch(markup, /Restore now|Activate restore/);
});

test("stale deletion checkpoint evidence keeps the candidate quarantined", () => {
  const { assessment, markup } = assertVisibleQuarantine(candidateSnapshot(), currentCheckpoint({
    deletion_checkpoint_status: "stale",
  }), "stale deletion evidence cannot activate a candidate");
  assert.ok(assessment.blockers.some((blocker) => /deletion checkpoint is stale; freshness is not established/.test(blocker)));
  assert.match(markup, /Current deletion checkpoint is stale/);
});

test("a current checkpoint contradicting candidate item membership blocks activation", () => {
  const candidate = candidateSnapshot();
  const { assessment, markup } = assertVisibleQuarantine(candidate, currentCheckpoint({
    deleted_item_ids: ["fitem-synthetic-current"],
    compartment_deletion_checkpoints: [
      { compartment_id: "fcomp-synthetic-restore", status: "current", deleted_item_ids: ["fitem-synthetic-current"] },
    ],
  }), "a candidate cannot restore an item recorded as deleted");
  assert.ok(assessment.blockers.some((blocker) => /candidate compartment fcomp-synthetic-restore contains deleted item fitem-synthetic-current listed under current checkpoint for compartment fcomp-synthetic-restore/.test(blocker)));
  assert.match(markup, /candidate compartment fcomp-synthetic-restore contains deleted item fitem-synthetic-current listed under current checkpoint/);
  assert.doesNotMatch(markup, /Restore now|Activate restore/);
});
