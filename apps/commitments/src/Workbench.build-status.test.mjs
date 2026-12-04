import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import test from "node:test";

const sourcePath = fileURLToPath(new URL("./Workbench.tsx", import.meta.url));
const stylePath = fileURLToPath(new URL("./workbench.css", import.meta.url));
const sourceText = readFileSync(sourcePath, "utf8");
const styleText = readFileSync(stylePath, "utf8");

test("the ordinary locked preview visibly exposes its current build identity", () => {
  assert.ok(
    sourceText.includes("<span title={buildIdentityTitle}><strong>Build</strong> · {buildRevisionLabel} ({buildModifiedLabel})</span>"),
    "the status exposes the shortened revision and clean/modified state",
  );

  const hiddenRule = styleText.indexOf(".wb-intro .wb-ledger-status { display: none; }");
  const lockedPreviewRule = styleText.indexOf(".wb-shell-private-locked > .wb-intro > .wb-ledger-status {");
  assert.notEqual(hiddenRule, -1, "the compact workspace rule remains accounted for");
  assert.ok(lockedPreviewRule > hiddenRule, "the default locked preview has a later visibility override");
  assert.match(styleText.slice(lockedPreviewRule), /\.wb-shell-private-locked > \.wb-intro > \.wb-ledger-status \{\s*display: flex;[\s\S]*?margin-top: 0;/u);
});
