import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let caseModule;
let paperlessModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  caseModule = await vite.ssrLoadModule("/../shared/synthetic-judge-case.ts");
  paperlessModule = await vite.ssrLoadModule("/src/SyntheticPaperlessPreview.tsx");
});

after(async () => {
  await vite?.close();
});

function fakeStorage() {
  const values = new Map();
  return {
    values,
    removedKeys: [],
    getItem(key) { return values.has(key) ? values.get(key) : null; },
    setItem(key, value) { values.set(key, String(value)); },
    removeItem(key) { this.removedKeys.push(key); values.delete(key); },
  };
}

test("one fixed browser-profile case reopens the variable rate, stale approval, and corrected entrance by case ID", () => {
  const storage = fakeStorage();
  let caseItem = caseModule.initialSyntheticJudgeCase();
  let state = paperlessModule.initialSyntheticPaperlessPreview();
  for (const action of ["OPEN_FIXTURE", "REVIEW_V1", "IMPORT_V1", "REVIEW_V2", { type: "SET_RATE", rateCents: 9500 }, "IMPORT_V2"]) {
    state = paperlessModule.advanceSyntheticPaperlessPreview(state, action);
  }
  assert.equal(state.step, "impact");
  assert.equal(state.proposedRateCents, 9500);
  assert.equal(state.dependentApproval, "stale");
  caseItem = { ...caseItem, commitments: state };
  caseModule.writeSyntheticJudgeCase(caseItem, storage);

  const entrance = { entranceVersion: 2, previousEntrance: "North entrance", entrance: "East service entrance" };
  caseModule.writeSyntheticJudgeCase({ ...caseModule.readSyntheticJudgeCase(storage), continuity: entrance }, storage);

  const reopened = caseModule.readSyntheticJudgeCase(storage);
  assert.equal(reopened.caseId, "northstar-workshop-001");
  assert.equal(reopened.commitments.proposedRateCents, 9500);
  assert.equal(reopened.commitments.dependentApproval, "stale");
  assert.equal(reopened.commitments.importedVersions.join(","), "v1,v2");
  assert.equal(reopened.continuity.entranceVersion, 2);
  assert.equal(reopened.continuity.previousEntrance, "North entrance");
  assert.equal(reopened.continuity.entrance, "East service entrance");

  const href = new URL(paperlessModule.syntheticContinuityJudgeHref(), "https://bhg.invalid");
  assert.equal(href.searchParams.get("case_id"), reopened.caseId);
  assert.equal(href.searchParams.has("rate_cents"), false, "Continuity reads the rate from the shared case, not the URL");
  assert.equal(caseModule.resolveSyntheticJudgeCaseId(`?case_id=${reopened.caseId}`), reopened.caseId);
  assert.equal(caseModule.resolveSyntheticJudgeCaseId("?case_id=other-case"), null);
});

test("a receipted case can disconnect, reopen, reconnect, and try another rate without clearing browser data", () => {
  const storage = fakeStorage();
  let item = caseModule.initialSyntheticJudgeCase();
  let state = paperlessModule.initialSyntheticPaperlessPreview();
  for (const action of [
    "OPEN_FIXTURE", "REVIEW_V1", "IMPORT_V1", "REVIEW_V2",
    { type: "SET_RATE", rateCents: 8750 }, "IMPORT_V2", "PREPARE_CORRECTED_DRAFT",
    "APPROVE_CORRECTED_DRAFT", "SHOW_RECEIPT",
  ]) state = paperlessModule.advanceSyntheticPaperlessPreview(state, action);
  const correctedEntrance = { entranceVersion: 2, previousEntrance: "North entrance", entrance: "East service entrance" };
  item = { ...item, commitments: state, continuity: correctedEntrance };
  caseModule.writeSyntheticJudgeCase(item, storage);

  state = paperlessModule.advanceSyntheticPaperlessPreview(state, "DISCONNECT");
  item = { ...caseModule.readSyntheticJudgeCase(storage), commitments: state };
  caseModule.writeSyntheticJudgeCase(item, storage);
  const returned = caseModule.readSyntheticJudgeCase(storage);
  assert.equal(returned.commitments.step, "disconnected");
  assert.equal(returned.commitments.connected, false);
  assert.equal(returned.commitments.proposedRateCents, 8750);
  assert.equal(returned.commitments.correctedApproval, "approved");
  assert.deepEqual(returned.commitments.importedVersions, ["v1", "v2"]);
  assert.deepEqual(returned.continuity, correctedEntrance);

  state = paperlessModule.advanceSyntheticPaperlessPreview(returned.commitments, "RECONNECT");
  assert.equal(state.step, "receipt");
  assert.equal(state.connected, true);
  state = paperlessModule.advanceSyntheticPaperlessPreview(state, "TRY_ANOTHER_RATE");
  assert.equal(state.step, "v2-review");
  assert.equal(state.correctedApproval, "not-approved");
  state = paperlessModule.advanceSyntheticPaperlessPreview(state, { type: "SET_RATE", rateCents: 8250 });
  state = paperlessModule.advanceSyntheticPaperlessPreview(state, "IMPORT_V2");
  assert.equal(state.proposedRateCents, 8250);
  assert.equal(state.dependentApproval, "stale");
  assert.equal(state.unrelatedApproval, "current");
  assert.equal(state.correctedApproval, "not-approved");

  state = paperlessModule.advanceSyntheticPaperlessPreview(state, "PREPARE_CORRECTED_DRAFT");
  state = paperlessModule.advanceSyntheticPaperlessPreview(state, "APPROVE_CORRECTED_DRAFT");
  state = paperlessModule.advanceSyntheticPaperlessPreview(state, "SHOW_RECEIPT");
  caseModule.writeSyntheticJudgeCase({ ...returned, commitments: state }, storage);
  const revised = caseModule.readSyntheticJudgeCase(storage);
  assert.equal(revised.commitments.step, "receipt");
  assert.equal(revised.commitments.proposedRateCents, 8250);
  assert.equal(revised.commitments.correctedApproval, "approved");
  assert.equal(revised.continuity.entrance, "East service entrance", "another rate preserves the unrelated Continuity correction");
  assert.deepEqual(storage.removedKeys, [], "the return and rate revision never clear browser storage");
  assert.ok(storage.values.has(caseModule.SYNTHETIC_JUDGE_CASE_STORAGE_KEY));

  const invalidDisconnectedApproval = {
    ...revised,
    commitments: {
      ...revised.commitments,
      step: "disconnected",
      connected: false,
      importedVersions: [],
      dependentApproval: "not-created",
    },
  };
  assert.throws(() => caseModule.validateSyntheticJudgeCase(invalidDisconnectedApproval), /inconsistent with its synthetic approvals/u,
    "approved disconnected state is accepted only for the receipted V1+V2 case with the old approval stale");
});

test("the browser-profile store rejects unknown fields and leaves malformed data untouched", () => {
  const storage = fakeStorage();
  const key = caseModule.SYNTHETIC_JUDGE_CASE_STORAGE_KEY;
  const raw = JSON.stringify({ ...caseModule.initialSyntheticJudgeCase(), extra: "not allowed" });
  storage.setItem(key, raw);
  assert.throws(() => caseModule.readSyntheticJudgeCase(storage), /fixed schema/);
  assert.equal(storage.getItem(key), raw);
  assert.throws(() => caseModule.writeSyntheticJudgeCase({ ...caseModule.initialSyntheticJudgeCase(), commitments: {
    ...caseModule.initialSyntheticJudgeCase().commitments, proposedRateCents: 1_000_000,
  } }, storage), /outside the fixed synthetic judge case/);
  assert.equal(storage.getItem(key), raw, "invalid writes do not replace the previous value");
});
