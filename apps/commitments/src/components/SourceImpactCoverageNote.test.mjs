import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let coverageNote;

before(async () => {
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent", server: { middlewareMode: true, ws: false } });
  coverageNote = await vite.ssrLoadModule("/src/components/SourceImpactCoverageNote.tsx");
});

after(async () => {
  await vite?.close();
});

function render(coverage) {
  return renderToStaticMarkup(React.createElement(coverageNote.SourceImpactCoverageNote, { coverage }));
}

const exactCoverage = {
  operation_scope: "synthetic_invoice_draft_operations_only",
  other_artifact_classes_included: false,
  recipient_lookback_included: false,
};

test("shows the exact bounded scope and explicitly marks other artifacts and recipient lookback excluded", () => {
  const html = render(exactCoverage);
  assert.match(html, /<code>synthetic_invoice_draft_operations_only<\/code>/);
  assert.match(html, /<dt>Other artifact classes<\/dt><dd>Excluded from this scan<\/dd>/);
  assert.match(html, /<dt>Recipient lookback<\/dt><dd>Excluded from this scan<\/dd>/);
  assert.match(html, /not a graph-wide F20 impact assessment/);
  assert.match(html, /does not change approvals, create holds, contact providers, or grant write authority/);
  assert.doesNotMatch(html, /<button|<form|provider write|dispatch action/i);
});

test("fails visibly when coverage metadata is missing or malformed", () => {
  for (const coverage of [null, undefined, {}, {
    operation_scope: "synthetic_invoice_draft_operations_only",
    other_artifact_classes_included: false,
  }]) {
    const html = render(coverage);
    assert.match(html, /role="alert"/);
    assert.match(html, /Coverage metadata unavailable/);
    assert.match(html, /Treat it as incomplete/);
    assert.doesNotMatch(html, /Excluded from this scan/);
  }
});

test("reflects expanded coverage flags truthfully instead of retaining stale exclusion copy", () => {
  const html = render({
    operation_scope: "expanded_synthetic_reference_scan",
    other_artifact_classes_included: true,
    recipient_lookback_included: true,
  });
  assert.match(html, /<code>expanded_synthetic_reference_scan<\/code>/);
  assert.match(html, /<dt>Other artifact classes<\/dt><dd>Included in this scan<\/dd>/);
  assert.match(html, /<dt>Recipient lookback<\/dt><dd>Included in this scan<\/dd>/);
  assert.doesNotMatch(html, /Excluded from this scan/);
});
