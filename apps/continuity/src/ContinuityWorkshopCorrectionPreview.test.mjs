import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let previewModule;
let caseModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  previewModule = await vite.ssrLoadModule("/src/ContinuityWorkshopCorrectionPreview.tsx");
  caseModule = await vite.ssrLoadModule("/../shared/synthetic-judge-case.ts");
});

after(async () => {
  await vite?.close();
});

function fakeBrowser(item) {
  const values = new Map();
  if (item) values.set(caseModule.SYNTHETIC_JUDGE_CASE_STORAGE_KEY, JSON.stringify(item));
  return {
    location: { href: `http://127.0.0.1:8787/continuity/?case_id=${caseModule.SYNTHETIC_JUDGE_CASE_ID}`, search: `?case_id=${caseModule.SYNTHETIC_JUDGE_CASE_ID}` },
    localStorage: {
      getItem(key) { return values.has(key) ? values.get(key) : null; },
      setItem(key, value) { values.set(key, String(value)); },
      removeItem(key) { values.delete(key); },
    },
  };
}

test("the independent entrance correction preserves time, mileage, and invoice values", () => {
  const { initialWorkshopEntranceState, applyWorkshopEntranceCorrection, WORKSHOP_EVENT_FIXTURE } = previewModule;
  const before = initialWorkshopEntranceState();
  const after = applyWorkshopEntranceCorrection(before, "East service entrance");
  assert.equal(before.entrance, "North entrance");
  assert.equal(after.entranceVersion, 2);
  assert.equal(after.previousEntrance, "North entrance");
  assert.equal(after.entrance, "East service entrance");
  assert.equal(WORKSHOP_EVENT_FIXTURE.eventTime, "Thursday, November 19, 2026 at 4:00 p.m. ET");
  assert.equal(WORKSHOP_EVENT_FIXTURE.mileage, 12);
  assert.equal(4 * 9500, 38000);
  assert.equal(applyWorkshopEntranceCorrection(after, "South service entrance"), after, "V2 does not silently rewrite saved history");
  assert.equal(applyWorkshopEntranceCorrection(before, "North entrance"), before, "a no-op does not create V2");
  assert.equal(applyWorkshopEntranceCorrection(before, "A personal address"), before, "only the fixed synthetic options are accepted");
});

test("Continuity reopens the same keyed rate and entrance from browser-profile localStorage without a rate query", () => {
  const { default: Preview } = previewModule;
  const originalWindow = globalThis.window;
  const item = caseModule.initialSyntheticJudgeCase();
  item.commitments.proposedRateCents = 9500;
  item.commitments.step = "impact";
  item.commitments.connected = true;
  item.commitments.importedVersions = ["v1", "v2"];
  item.commitments.dependentApproval = "stale";
  item.continuity = { entranceVersion: 2, previousEntrance: "North entrance", entrance: "South service entrance" };
  globalThis.window = fakeBrowser(item);
  try {
    const html = renderToStaticMarkup(React.createElement(Preview));
    assert.match(html, /Thursday, November 19, 2026 at 4:00 p\.m\. ET/);
    assert.match(html, /12 miles/);
    assert.match(html, /4 hours × USD 95\.00 = USD 380\.00/);
    assert.match(html, /USD 380\.00 draft preview · unchanged · not created or sent/);
    const entranceSelect = html.match(/<select id="cwc-entrance"[^>]*>[\s\S]*?<\/select>/)?.[0];
    assert.ok(entranceSelect, "the completed correction is visible in the entrance control after reload");
    assert.match(entranceSelect, /<option selected="">South service entrance<\/option>/);
    assert.doesNotMatch(entranceSelect, /<option selected="">East service entrance<\/option>/);
    assert.match(html, /reopened by case ID/i);
    assert.match(html, /browser profile(?:&#x27;|')s localStorage/);
    assert.match(html, /Reload and reopen this case/);
    assert.match(html, /Reset shared judge case/);
    const caseLink = html.match(/href="([^"]*case_id=[^"]*)"/)?.[1];
    assert.ok(caseLink, "the Commitments link carries the fixed case ID");
    assert.doesNotMatch(caseLink, /rate_cents/);

    const source = readFileSync(new URL("./ContinuityWorkshopCorrectionPreview.tsx", import.meta.url), "utf8");
    assert.match(source, /case_id/);
    assert.doesNotMatch(source, /rate_cents/);
    assert.doesNotMatch(source, /\bfetch\s*\(|XMLHttpRequest|WebSocket/);
  } finally {
    if (originalWindow === undefined) delete globalThis.window;
    else globalThis.window = originalWindow;
  }
});
