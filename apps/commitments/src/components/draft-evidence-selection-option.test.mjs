import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let selection;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  selection = await vite.ssrLoadModule("/src/components/DraftEvidenceSelectionOption.tsx");
});

after(async () => {
  await vite?.close();
});

const sourceText = "Synthetic agreement: Café pays USD 125 per hour.";
const quote = "Café pays USD 125 per hour.";
const quoteStartByte = Buffer.byteLength(sourceText.slice(0, sourceText.indexOf(quote)));
const quoteByteLength = Buffer.byteLength(quote);
const assertion = {
  id: "assertion-synthetic-rate-v1",
  version: 1,
  predicate: "Hourly rate",
  value: "USD 125/hour",
  owner_validation: "accepted_by_owner",
  source_id: "source-synthetic-agreement-v1",
  source_sha256: "a".repeat(64),
};
const source = {
  id: assertion.source_id,
  filename: "synthetic-agreement-v1.txt",
  extraction_state: "extracted",
  sha256: assertion.source_sha256,
  byte_length: Buffer.byteLength(sourceText),
};
const span = {
  id: "span-synthetic-rate-v1",
  source_id: source.id,
  start_byte: quoteStartByte,
  end_byte: quoteStartByte + quoteByteLength,
  quote,
};

function input(overrides = {}) {
  return {
    assertion,
    source,
    span,
    currentness: "current",
    onReviewHold: false,
    retracted: false,
    checked: false,
    selectionLimitReached: false,
    onToggle() {},
    ...overrides,
  };
}

function markup(overrides = {}) {
  return renderToStaticMarkup(React.createElement(selection.DraftEvidenceSelectionOption, input(overrides)));
}

test("exact current owner-accepted source span is shown and selectable", () => {
  const rendered = markup();

  assert.match(rendered, /Current for this date/);
  assert.match(rendered, /exact owner-accepted passage/);
  assert.match(rendered, /synthetic-agreement-v1\.txt/);
  assert.match(rendered, /Café pays USD 125 per hour\./);
  assert.doesNotMatch(rendered, /<input[^>]*disabled/);
  assert.equal(selection.assessDraftEvidenceSelection(input()).selectable, true);
});

test("unaccepted assertion is visible for review but cannot be selected", () => {
  const rendered = markup({ assertion: { ...assertion, owner_validation: "pending" } });

  assert.match(rendered, /Not owner-accepted/);
  assert.match(rendered, /Café pays USD 125 per hour\./);
  assert.match(rendered, /<input[^>]*disabled/);
  assert.equal(selection.assessDraftEvidenceSelection(input({ assertion: { ...assertion, owner_validation: "pending" } })).selectable, false);
});

test("source ID or digest mismatch hides the quote and blocks selection", () => {
  for (const changed of [
    input({ source: { ...source, id: "source-synthetic-other" } }),
    input({ source: { ...source, sha256: "b".repeat(64) } }),
  ]) {
    const assessment = selection.assessDraftEvidenceSelection(changed);
    assert.equal(assessment.selectable, false);
    assert.equal(assessment.showQuote, false);
    assert.match(markup(changed), /<input[^>]*disabled/);
    assert.doesNotMatch(markup(changed), /Café pays USD 125 per hour\./);
  }
});

test("pending extraction and missing, misbound, or invalid UTF-8 span range block selection", () => {
  const cases = [
    input({ source: { ...source, extraction_state: "pending" } }),
    input({ span: undefined }),
    input({ span: { ...span, source_id: "source-synthetic-other" } }),
    input({ span: { ...span, start_byte: span.start_byte + 1 } }),
    input({ span: { ...span, end_byte: source.byte_length + 1 } }),
  ];

  for (const changed of cases) {
    const assessment = selection.assessDraftEvidenceSelection(changed);
    assert.equal(assessment.selectable, false);
    assert.equal(assessment.showQuote, false);
    assert.match(markup(changed), /<input[^>]*disabled/);
  }
});

test("conflict, hold, and retraction remain excluded from draft evidence", () => {
  for (const [changed, reason] of [
    [input({ currentness: "conflict" }), /Conflict/],
    [input({ onReviewHold: true }), /Owner review hold/],
    [input({ retracted: true }), /Retracted from current use/],
  ]) {
    assert.equal(selection.assessDraftEvidenceSelection(changed).selectable, false);
    assert.match(markup(changed), reason);
    assert.match(markup(changed), /<input[^>]*disabled/);
  }
});

test("an invalid already-selected assertion remains removable and the selection cap blocks new rows", () => {
  let toggled = false;
  const invalidSelectedProps = input({
    checked: true,
    source: { ...source, sha256: "c".repeat(64) },
    onToggle() { toggled = true; },
  });
  const invalidSelectedTree = selection.DraftEvidenceSelectionOption(invalidSelectedProps);
  const invalidSelectedCheckbox = invalidSelectedTree.props.children[1];
  const atLimit = markup({ selectionLimitReached: true });

  assert.equal(invalidSelectedCheckbox.props.checked, true);
  assert.equal(invalidSelectedCheckbox.props.disabled, false);
  invalidSelectedCheckbox.props.onChange();
  assert.equal(toggled, true);
  assert.match(atLimit, /<input[^>]*disabled/);
});
