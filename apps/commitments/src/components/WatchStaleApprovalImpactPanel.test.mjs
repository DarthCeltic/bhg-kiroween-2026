import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panel;
let correctionPanel;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panel = await vite.ssrLoadModule("/src/components/WatchStaleApprovalImpactPanel.tsx");
  correctionPanel = await vite.ssrLoadModule("/src/WatchCorrectionDraftPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const now = Date.parse("2026-11-05T16:00:00Z");
const operationID = `op_${"a".repeat(32)}`;
const otherOperationID = `op_${"b".repeat(32)}`;
const accountReference = "acct-0123456789abcdef";
const operations = [{ operation_id: operationID, authorization_status: "revoked", execution_status: "blocked" }];
const sourcePairRevision = JSON.stringify(["src-synthetic-baseline", "c".repeat(64), "src-synthetic-amended", "d".repeat(64)]);
const impactBasis = "changed snapshot digest and current owner-declared predecessor paths; this is a potential-impact list, not a semantic judgment";
const impactPreview = {
  baseline: { id: "src-synthetic-baseline", sha256: "c".repeat(64) },
  comparison: { id: "src-synthetic-amended", sha256: "d".repeat(64) },
  selection_key: JSON.stringify(["src-synthetic-baseline", "c".repeat(64), "src-synthetic-amended", "d".repeat(64), "[]"]),
  comparison_lineage_status: "declared",
  comparison_path: ["src-synthetic-baseline", "src-synthetic-middle", "src-synthetic-amended"],
  impact_basis: impactBasis,
  content_status: "changed", complete: true, lineage_verified: false,
  semantic_impact_assessed: false, source_text_included: false,
  provider_writes_enabled: false, proposal_only: true,
  affected_assertions: [
    { assertion_id: "ast-synthetic-baseline", version: 2, source_id: "src-synthetic-baseline",
      source_sha256: "c".repeat(64), path: ["src-synthetic-baseline"] },
    { assertion_id: "ast-synthetic-descendant", version: 3, source_id: "src-synthetic-descendant",
      source_sha256: "f".repeat(64), path: ["src-synthetic-baseline", "src-synthetic-descendant"] },
  ],
  affected_operations: [{ ...operations[0], evidence: [
    { assertion_id: "ast-synthetic-baseline", assertion_version: 1, current_version: 2,
      current_version_match: false, current_source_match: true,
      source_id: "src-synthetic-baseline", source_sha256: "c".repeat(64) },
    { assertion_id: "ast-synthetic-descendant", assertion_version: 3, current_version: 3,
      current_version_match: true, current_source_match: true,
      source_id: "src-synthetic-descendant", source_sha256: "f".repeat(64) },
  ] }],
};

function readiness(overrides = {}) {
  return {
    operation_id: operationID,
    account_reference: accountReference,
    status: "current",
    current: true,
    owner_proof_verified: true,
    approval_id: `apr_${"c".repeat(32)}`,
    approved_at: "2026-11-05T15:55:00Z",
    expires_at: "2026-11-05T16:15:00Z",
    checked_at: "2026-11-05T15:59:00Z",
    blockers: [],
    read_only: true,
    provider_writes_enabled: false,
    ...overrides,
  };
}

function jsonResponse(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

function mountImpactPanel(initialProps) {
  let props = initialProps;
  const stateSlots = [];
  const refSlots = [];
  const effectSlots = [];
  let stateIndex = 0;
  let refIndex = 0;
  let effectIndex = 0;
  let pendingEffects = [];
  const sameDeps = (left, right) => left && right && left.length === right.length &&
    left.every((value, index) => Object.is(value, right[index]));
  const hooks = {
    useId: () => ":mounted-watch-impact:",
    useState(initial) {
      const index = stateIndex++;
      if (!stateSlots[index]) stateSlots[index] = { value: typeof initial === "function" ? initial() : initial };
      return [stateSlots[index].value, (next) => {
        stateSlots[index].value = typeof next === "function" ? next(stateSlots[index].value) : next;
      }];
    },
    useRef(initial) {
      const index = refIndex++;
      if (!refSlots[index]) refSlots[index] = { current: initial };
      return refSlots[index];
    },
    useEffect(effect, deps) {
      const index = effectIndex++;
      if (!sameDeps(effectSlots[index]?.deps, deps)) pendingEffects.push({ index, effect, deps });
    },
  };
  function render(flushEffects) {
    stateIndex = 0;
    refIndex = 0;
    effectIndex = 0;
    pendingEffects = [];
    const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
    const prior = internals.H;
    let element;
    try { internals.H = hooks; element = panel.default(props); }
    finally { internals.H = prior; }
    const html = renderToStaticMarkup(element);
    if (flushEffects) {
      for (const { index, effect, deps } of pendingEffects) {
        effectSlots[index]?.cleanup?.();
        effectSlots[index] = { deps, cleanup: effect() };
      }
    }
    return { element, html };
  }
  return {
    render: () => render(true),
    renderWithoutEffects: () => render(false),
    update(nextProps) { props = nextProps; },
    close() { for (const slot of effectSlots) slot?.cleanup?.(); },
  };
}

function findElement(node, predicate) {
  if (Array.isArray(node)) return node.map((child) => findElement(child, predicate)).find(Boolean);
  if (!React.isValidElement(node)) return undefined;
  if (predicate(node)) return node;
  return findElement(node.props.children, predicate);
}

test("standalone panel states the old approval is unusable and exposes no approval or execution action", () => {
  const markup = renderToStaticMarkup(React.createElement(panel.default, {
    impactRevision: sourcePairRevision,
    impactPreview,
    operations,
    complete: true,
  }));

  assert.match(markup, /Verify affected approval status/);
  assert.match(markup, /Exact changed source pair/);
  assert.match(markup, /src-synthetic-baseline/);
  assert.match(markup, /src-synthetic-amended/);
  assert.match(markup, /src-synthetic-middle/);
  assert.match(markup, /ast-synthetic-baseline/);
  assert.match(markup, /ast-synthetic-descendant/);
  assert.match(markup, /source SHA-256 <code>c{12}<\/code>/);
  assert.match(markup, /source SHA-256 <code>f{12}<\/code>/);
  assert.match(markup, /version differs/);
  assert.match(markup, /source matches/);
  assert.doesNotMatch(markup, /c{64}|f{64}|source quote|canonical_payload/i);
  assert.match(markup, /Any corrected operation needs its own fresh exact-action owner approval/);
  assert.match(markup, /Prior approval cannot be reused/);
  assert.match(markup, /Read approval status for listed operations/);
  assert.match(markup, /Operation IDs are shortened for display/);
  assert.doesNotMatch(markup, /<button[^>]*>[^<]*(?:Approve|Send invoice|Dispatch)/i);
  assert.doesNotMatch(markup, /source quote/i);
  assert.match(markup, new RegExp(operationID.slice(0, 16)));
  assert.doesNotMatch(markup, new RegExp(operationID.slice(16)));
});

test("two mounted approval impact reviews keep distinct accessible headings", () => {
  const props = { impactRevision: sourcePairRevision, impactPreview, operations, complete: true };
  const markup = renderToStaticMarkup(React.createElement(React.Fragment, null,
    React.createElement(panel.default, props), React.createElement(panel.default, props)));
  const ids = [...markup.matchAll(/aria-labelledby="([^"]+)"/g)].map((match) => match[1]);
  assert.equal(ids.length, 2);
  assert.notEqual(ids[0], ids[1]);
  for (const id of ids) assert.match(markup, new RegExp(`<h3 id="${id}">Verify affected approval status</h3>`));
});

test("exact impact refs bind selected operation, lineage basis, and every evidence row", () => {
  const pair = panel.parseWatchImpactSourcePair(sourcePairRevision);
  const valid = panel.validateWatchStaleApprovalImpactPreview(impactPreview, pair, operations, true, 0);
  assert.equal(valid.operations[0].evidence.length, 2);
  assert.equal(valid.operations[0].evidence[1].source_id, "src-synthetic-descendant",
    "a valid affected descendant need not sit on the selected baseline-to-comparison path");
  assert.match(valid.revision, /src-synthetic-middle/);

  const changedReference = structuredClone(impactPreview);
  changedReference.affected_operations[0].evidence[0].source_sha256 = "e".repeat(64);
  changedReference.affected_operations[0].evidence[0].current_source_match = false;
  const changed = panel.validateWatchStaleApprovalImpactPreview(changedReference, pair, operations, true, 0);
  assert.notEqual(changed.revision, valid.revision, "a changed historical evidence row clears prior approval readback");

  const changedPath = structuredClone(impactPreview);
  changedPath.comparison_path[1] = "src-synthetic-other-middle";
  assert.notEqual(panel.validateWatchStaleApprovalImpactPreview(changedPath, pair, operations, true, 0).revision, valid.revision);
});

test("missing, duplicate, or pair-unrelated impact references deny readback without reflecting content", () => {
  const pair = panel.parseWatchImpactSourcePair(sourcePairRevision);
  const changedCases = [
    undefined,
    { ...impactPreview, baseline: { ...impactPreview.baseline, sha256: "e".repeat(64) } },
    { ...impactPreview, impact_basis: "private source quote" },
    { ...impactPreview, affected_assertions: [...impactPreview.affected_assertions, impactPreview.affected_assertions[0]] },
    { ...impactPreview, affected_assertions: impactPreview.affected_assertions.map((item, index) =>
      index === 0 ? { ...item, path: ["src-unrelated", item.source_id] } : item) },
    { ...impactPreview, affected_operations: [{ ...impactPreview.affected_operations[0],
      evidence: [...impactPreview.affected_operations[0].evidence, impactPreview.affected_operations[0].evidence[0]] }] },
    { ...impactPreview, affected_operations: [{ ...impactPreview.affected_operations[0],
      evidence: [{ ...impactPreview.affected_operations[0].evidence[0], assertion_id: "ast-unrelated" }] }] },
    { ...impactPreview, affected_operations: [{ ...impactPreview.affected_operations[0],
      evidence: [{ ...impactPreview.affected_operations[0].evidence[0], current_version_match: true }] }] },
    { ...impactPreview, affected_operations: [{ ...impactPreview.affected_operations[0],
      evidence: [{ ...impactPreview.affected_operations[0].evidence[0], source_quote: "private source quote" }] }] },
  ];
  for (const candidate of changedCases) {
    assert.throws(() => panel.validateWatchStaleApprovalImpactPreview(candidate, pair, operations, true, 0), /impact/i);
    const markup = renderToStaticMarkup(React.createElement(panel.default, {
      impactRevision: sourcePairRevision, impactPreview: candidate, operations, complete: true,
    }));
    assert.match(markup, /impact.*malformed|impact.*unavailable|impact.*mismatch/i);
    assert.match(markup, /<button[^>]*disabled=""[^>]*>Read approval status for listed operations<\/button>/);
    assert.doesNotMatch(markup, /private source quote|ast-unrelated|src-unrelated/);
  }
  assert.throws(() => panel.validateWatchStaleApprovalImpactPreview(impactPreview, pair,
    [{ ...operations[0], execution_status: "pending" }], true, 0), /impact/i);
  assert.throws(() => panel.validateWatchStaleApprovalImpactPreview(impactPreview, pair, operations,
    true, 1), /impact/i);
});

test("operation input is bounded, exact-keyed, de-duplicated, and status-enumerated", () => {
  assert.deepEqual(panel.validateWatchStaleApprovalImpactOperations(operations), operations);
  assert.throws(() => panel.validateWatchStaleApprovalImpactOperations(Array.from({ length: 7 }, (_, index) => ({
    operation_id: `op_${index.toString(16).padStart(32, "0")}`,
    authorization_status: "pending",
    execution_status: "draft",
  }))), /at most 6/);
  assert.throws(() => panel.validateWatchStaleApprovalImpactOperations([...operations, operations[0]]), /malformed or duplicate/);
  assert.throws(() => panel.validateWatchStaleApprovalImpactOperations([{ ...operations[0], imported_text: "do not render" }]), /malformed or duplicate/);
  assert.throws(() => panel.validateWatchStaleApprovalImpactOperations([{ ...operations[0], execution_status: "send" }]), /malformed or duplicate/);

  const invalidMarkup = renderToStaticMarkup(React.createElement(panel.default, {
    impactRevision: sourcePairRevision,
    operations: [{ ...operations[0], operation_id: "source quote must not appear" }],
    complete: true,
  }));
  assert.match(invalidMarkup, /malformed or duplicate operation reference/);
  assert.doesNotMatch(invalidMarkup, /source quote must not appear/);
});

test("approval readback requires one exact changed source pair and denies malformed context", () => {
  assert.deepEqual(panel.parseWatchImpactSourcePair(sourcePairRevision), {
    baseline: { id: "src-synthetic-baseline", sha256: "c".repeat(64) },
    comparison: { id: "src-synthetic-amended", sha256: "d".repeat(64) },
  });
  for (const invalid of [
    "watch-1", "{}", JSON.stringify(["src-a", "a".repeat(64), "src-b"]),
    JSON.stringify(["src-a", "a".repeat(64), "src-b", "a".repeat(64)]),
    JSON.stringify(["src-a", "a".repeat(64), "src-a", "b".repeat(64)]),
    JSON.stringify(["src-a", "A".repeat(64), "src-b", "b".repeat(64)]),
    JSON.stringify(["src-a\nprivate quote", "a".repeat(64), "src-b", "b".repeat(64)]),
  ]) {
    assert.equal(panel.parseWatchImpactSourcePair(invalid), null);
    const markup = renderToStaticMarkup(React.createElement(panel.default, {
      impactRevision: invalid, operations, complete: true,
    }));
    assert.match(markup, /exact changed Watch source pair is missing or malformed/i);
    assert.match(markup, /<button[^>]*disabled=""[^>]*>Read approval status for listed operations<\/button>/);
    assert.doesNotMatch(markup, /private quote/);
  }
});

test("readiness validator accepts only a fresh exact read-only response", () => {
  const accepted = panel.validateWatchApprovalReadiness(operationID, readiness(), now);
  assert.equal(accepted.status, "current");
  assert.equal(accepted.operation_id, operationID);
  assert.equal(accepted.account_reference, accountReference);
  assert.equal(accepted.freshness, "fresh");
  assert.equal(accepted.read_only, true);
  assert.equal(accepted.provider_writes_enabled, false);

  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ operation_id: otherOperationID }), now), /malformed, mismatched/);
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ provider_writes_enabled: true }), now), /malformed, mismatched/);
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ read_only: false }), now), /malformed, mismatched/);
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ status: "stale" }), now), /malformed, mismatched/);
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ owner_proof_verified: false }), now), /contradicts its current status/);
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ blockers: ["Imported content: secret quote"] }), now), /malformed, mismatched/);
  const withoutAccount = readiness();
  delete withoutAccount.account_reference;
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, withoutAccount, now), /malformed, mismatched/);
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ account_reference: undefined }), now), /malformed, mismatched/);
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ account_reference: "acct-ABCDEF0123456789" }), now), /malformed, mismatched/);
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ source_quote: "private" }), now), /malformed, mismatched/);
});

test("missing and stale readiness fail closed with a blocker", () => {
  const missing = panel.validateWatchApprovalReadiness(operationID, readiness({
    status: "missing",
    current: false,
    owner_proof_verified: false,
    approval_id: undefined,
    approved_at: undefined,
    expires_at: undefined,
    blockers: ["No retained exact-action owner approval exists for this operation."],
  }), now);
  assert.equal(missing.status, "missing");
  assert.equal(missing.current, false);

  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({
    status: "missing", current: false, owner_proof_verified: false,
    approval_id: undefined, approved_at: undefined, expires_at: undefined, blockers: [],
  }), now), /omitted its blocker/);

  const stale = panel.validateWatchApprovalReadiness(operationID, readiness({ checked_at: "2026-11-05T15:56:59Z" }), now);
  assert.equal(stale.status, "unverified");
  assert.equal(stale.current, false);
  assert.match(stale.blockers[0], /stale/);
});

test("amendment-invalidated operation renders stale readiness, exact blocker, and no action controls", () => {
  const exactOperation = { operation_id: operationID, authorization_status: "revoked", execution_status: "blocked" };
  const stale = panel.validateWatchApprovalReadiness(operationID, readiness({
    status: "stale",
    current: false,
    blockers: ["Approved source evidence was superseded; this approval is stale."],
  }), now);
  const html = renderToStaticMarkup(React.createElement(panel.WatchStaleApprovalImpactRow, {
    operation: exactOperation,
    record: stale,
  }));

  assert.match(html, new RegExp(operationID.slice(0, 16)));
  assert.doesNotMatch(html, new RegExp(operationID.slice(16)));
  assert.match(html, /revoked \/ blocked/);
  assert.match(html, /Prior approval cannot be reused/);
  assert.match(html, /Readback: stale/);
  assert.match(html, /Approved source evidence was superseded; this approval is stale\./);
  assert.match(html, /role="alert"/);
  assert.doesNotMatch(html, /<button/i);
});

test("revoked impacted operation shows its exact owner-proof blocker and cannot be reused", () => {
  const exactRevocationBlocker = "The operation's prior exact-action approval has been revoked and cannot be reused.";
  const revoked = panel.validateWatchApprovalReadiness(operationID, readiness({
    status: "revoked",
    current: false,
    blockers: [exactRevocationBlocker],
  }), now);
  const html = renderToStaticMarkup(React.createElement(panel.WatchStaleApprovalImpactRow, {
    operation: { operation_id: operationID, authorization_status: "revoked", execution_status: "blocked" },
    record: revoked,
  }));

  assert.match(html, new RegExp(operationID.slice(0, 16)));
  assert.match(html, /revoked \/ blocked/);
  assert.match(html, /Readback: revoked/);
  assert.match(html, /The operation&#x27;s prior exact-action approval has been revoked and cannot be reused\./);
  assert.match(html, /Prior approval cannot be reused/);
  assert.doesNotMatch(html, /<(?:button|input|select|textarea)\b|>Approve<|>Dispatch<|>Send invoice</i);
});

test("amended operation stays stale while its corrected proposal is visibly missing fresh approval", () => {
  const correctedOperationID = `op_${"d".repeat(32)}`;
  const oldOperation = { operation_id: operationID, authorization_status: "revoked", execution_status: "blocked" };
  const correctedOperation = { operation_id: correctedOperationID, authorization_status: "pending", execution_status: "draft" };
  const oldReadback = panel.validateWatchApprovalReadiness(operationID, readiness({
    status: "stale",
    current: false,
    blockers: ["Approved source evidence was superseded; this approval is stale."],
  }), now);
  const correctedReadback = panel.validateWatchApprovalReadiness(correctedOperationID, readiness({
    operation_id: correctedOperationID,
    status: "missing",
    current: false,
    owner_proof_verified: false,
    approval_id: undefined,
    approved_at: undefined,
    expires_at: undefined,
    blockers: ["No retained exact-action owner approval exists for this operation."],
  }), now);
  const oldHTML = renderToStaticMarkup(React.createElement(panel.WatchStaleApprovalImpactRow, {
    operation: oldOperation,
    record: oldReadback,
  }));
  const correctedHTML = renderToStaticMarkup(React.createElement(panel.WatchStaleApprovalImpactRow, {
    operation: correctedOperation,
    record: correctedReadback,
  }));

  assert.match(oldHTML, /Readback: stale/);
  assert.match(oldHTML, /Prior approval cannot be reused/);
  assert.match(oldHTML, /Approved source evidence was superseded; this approval is stale\./);
  assert.match(correctedHTML, /Readback: missing/);
  assert.match(correctedHTML, /No retained exact-action owner approval exists for this operation\./);
  assert.match(correctedHTML, /needs its own fresh exact-action owner approval/);
  assert.match(correctedHTML, /Prior approval cannot be reused/);
  assert.doesNotMatch(oldHTML + correctedHTML, /<button/i);
  assert.doesNotMatch(oldHTML + correctedHTML, /source quote|80\.00|75\.25/i);
});

test("exact approval readbacks render the amended operation stale and its corrected successor missing fresh approval", async () => {
  const correctedOperationID = `op_${"d".repeat(32)}`;
  const oldOperation = { operation_id: operationID, authorization_status: "revoked", execution_status: "blocked" };
  const correctedOperation = { operation_id: correctedOperationID, authorization_status: "pending", execution_status: "draft" };
  const exactSupersessionBlocker = "Approved source evidence was superseded; this approval is stale.";
  const responses = new Map([
    [
      `/api/v1/execution/operations/${operationID}/approval-readiness`,
      readiness({ status: "stale", current: false, blockers: [exactSupersessionBlocker] }),
    ],
    [
      `/api/v1/execution/operations/${correctedOperationID}/approval-readiness`,
      readiness({
        operation_id: correctedOperationID,
        status: "missing",
        current: false,
        owner_proof_verified: false,
        approval_id: undefined,
        approved_at: undefined,
        expires_at: undefined,
        blockers: ["No retained exact-action owner approval exists for this operation."],
      }),
    ],
  ]);
  const calls = [];
  const fetcher = async (url, init) => {
    const path = String(url);
    calls.push({ url: path, method: init.method, credentials: init.credentials, cache: init.cache });
    return jsonResponse(responses.get(path));
  };

  const oldReadback = await panel.requestWatchApprovalReadiness(operationID, { now, fetcher });
  const correctedReadback = await panel.requestWatchApprovalReadiness(correctedOperationID, { now, fetcher });
  assert.equal(oldReadback.status, "stale");
  assert.deepEqual(oldReadback.blockers, [exactSupersessionBlocker]);
  assert.equal(oldReadback.current, false);
  assert.equal(correctedReadback.status, "missing");
  assert.deepEqual(correctedReadback.blockers, ["No retained exact-action owner approval exists for this operation."]);
  assert.equal(correctedReadback.current, false);

  const rowsHTML = renderToStaticMarkup(React.createElement("ul", null,
    React.createElement(panel.WatchStaleApprovalImpactRow, { operation: oldOperation, record: oldReadback }),
    React.createElement(panel.WatchStaleApprovalImpactRow, { operation: correctedOperation, record: correctedReadback }),
  ));
  assert.match(rowsHTML, new RegExp(operationID.slice(0, 16)));
  assert.match(rowsHTML, new RegExp(correctedOperationID.slice(0, 16)));
  assert.match(rowsHTML, /Readback: stale/);
  assert.match(rowsHTML, /Approved source evidence was superseded; this approval is stale\./);
  assert.match(rowsHTML, /Readback: missing/);
  assert.match(rowsHTML, /No retained exact-action owner approval exists for this operation\./);
  assert.equal((rowsHTML.match(/Prior approval cannot be reused/g) ?? []).length, 2);
  assert.doesNotMatch(rowsHTML, /<(?:button|input|select|textarea)\b|>Approve<|>Dispatch<|>Send invoice</i);

  assert.deepEqual(calls, [
    { url: `/api/v1/execution/operations/${operationID}/approval-readiness`, method: "GET", credentials: "same-origin", cache: "no-store" },
    { url: `/api/v1/execution/operations/${correctedOperationID}/approval-readiness`, method: "GET", credentials: "same-origin", cache: "no-store" },
  ]);
});

test("mounted amendment review binds stale and current approvals to their exact operations beside a proposal-only correction", async () => {
  // The changed source is a review signal. A separately accepted assertion
  // amendment changed only the first operation's evidence binding; the ledger
  // supplies the authoritative, operation-specific approval status below.
  const sibling = { operation_id: otherOperationID, authorization_status: "approved", execution_status: "pending" };
  const amendedImpact = { ...impactPreview,
    affected_assertions: [{ ...impactPreview.affected_assertions[0], potentially_affected: true },
      impactPreview.affected_assertions[1]],
    affected_operations: [impactPreview.affected_operations[0], {
      ...sibling, evidence: [{ assertion_id: "ast-synthetic-descendant", assertion_version: 3,
        current_version: 3, current_version_match: true, current_source_match: true,
        source_id: "src-synthetic-descendant", source_sha256: "f".repeat(64) }],
    }] };
  const validated = panel.validateWatchStaleApprovalImpactPreview(amendedImpact,
    panel.parseWatchImpactSourcePair(sourcePairRevision), [operations[0], sibling], true, 0);
  assert.deepEqual(validated.operations.map(({ operation_id, evidence }) => ({
    operation_id, evidence_current: evidence.every((ref) => ref.current_version_match && ref.current_source_match),
  })), [
    { operation_id: operationID, evidence_current: false },
    { operation_id: otherOperationID, evidence_current: true },
  ]);
  const draft = correctionPanel.readSafeCorrectionDraft({
    id: "draft-synthetic-selective-amendment", status: "rejected",
    created_at: "2026-11-05T15:58:00Z", session_only: true, proposal_only: true,
    proposed_wording: "Review the amended synthetic source before proposing a corrected draft.",
    baseline: amendedImpact.baseline, comparison: amendedImpact.comparison,
    lineage_history_sha256: "a".repeat(64),
    assertion_id: "ast-synthetic-baseline", assertion_version: 2,
    assertion_sha256: "b".repeat(64), assertion_source_id: amendedImpact.baseline.id,
    assertion_source_sha256: amendedImpact.baseline.sha256,
    assertion_path: [amendedImpact.baseline.id], comparison_path: amendedImpact.comparison_path,
    evidence_anchor: { source_id: amendedImpact.comparison.id,
      source_sha256: amendedImpact.comparison.sha256, start_byte: 12,
      byte_length: 16, quote_sha256: "e".repeat(64) },
    source_text_included: false, evidence_quote_included: false,
    lineage_verified: false, semantic_support_assessed: false,
    accepted_assertion_changed: false, approvals_invalidated: false,
    send_authorized: false, provider_writes_enabled: false,
    review_disposition: "rejected", reviewed_at: "2026-11-05T15:59:00Z",
    review_action_sha256: "1".repeat(64),
    review_action_evidence: { action_sha256: "1".repeat(64),
      challenge_id: "synthetic-review-challenge", credential_sha256: "2".repeat(64),
      verified_at: "2026-11-05T15:58:45Z", expires_at: "2026-11-05T16:00:00Z" },
  });
  assert.ok(draft);
  assert.equal(correctionPanel.draftMatchesCorrectionReview(draft, amendedImpact), true);
  const correction = renderToStaticMarkup(React.createElement(correctionPanel.WatchCorrectionDraftCard, {
    draft, sensitiveAuthorizationAvailable: true,
  }));
  assert.match(correction, /Rejected by owner/);
  assert.match(correction, /ast-synthetic-baseline v2/);
  assert.match(correction, /src-synthetic-amended \/ SHA-256 d{64}/);
  assert.match(correction, /no accepted assertion, evidence history, approval, or provider state changed/);
  assert.match(correction, /proposal only \/ session only \/ no accepted assertion change \/ no approval invalidation \/ no send/);
  assert.doesNotMatch(correction, /<button[^>]*>(?:Accept|Approve|Dispatch|Send invoice|Record payment)/i);

  const calls = [];
  const mounted = mountImpactPanel({
    impactRevision: sourcePairRevision, impactPreview: amendedImpact,
    operations: [operations[0], sibling], complete: true,
    fetcher: async (url, init) => {
      calls.push({ url: String(url), method: init.method, cache: init.cache, credentials: init.credentials });
      return jsonResponse(url.includes(otherOperationID)
        ? readiness({ operation_id: otherOperationID })
        : readiness({ status: "stale", current: false,
          blockers: ["Approved source evidence was superseded; this approval is stale."] }));
    },
  });
  const priorNow = Date.now;
  Date.now = () => now;
  try {
    let view = mounted.render();
    assert.doesNotMatch(view.html, /Readback: stale|Readback: current/);
    const button = findElement(view.element, (node) => node.type === "button" &&
      node.props.children === "Read approval status for listed operations");
    assert.equal(button?.props.disabled, false);
    button.props.onClick();
    for (let tick = 0; tick < 10; tick += 1) await new Promise((done) => setImmediate(done));
    view = mounted.render();
    assert.match(view.html, new RegExp(`${operationID.slice(0, 16)}[\\s\\S]*?Readback: stale[\\s\\S]*?${otherOperationID.slice(0, 16)}[\\s\\S]*?Readback: current`));
    assert.match(view.html, /Approved source evidence was superseded; this approval is stale/);
    assert.match(view.html, /Watch impact remains unresolved/);
    assert.doesNotMatch(view.html + correction, /<button[^>]*>(?:Approve|Dispatch|Send invoice|Record payment)/i);
    assert.deepEqual(calls, [operationID, otherOperationID].map((id) => ({
      url: `/api/v1/execution/operations/${id}/approval-readiness`, method: "GET",
      cache: "no-store", credentials: "same-origin",
    })));
  } finally {
    mounted.close();
    Date.now = priorNow;
  }
});

test("contradictory expiry and already expired current approvals cannot appear current", () => {
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({
    approved_at: "2026-11-05T16:01:00Z",
  }), now), /contradictory approval times/);

  const expired = panel.validateWatchApprovalReadiness(operationID, readiness({
    expires_at: "2026-11-05T15:59:30Z",
  }), now);
  assert.equal(expired.status, "expired");
  assert.equal(expired.current, false);
  assert.match(expired.blockers[0], /passed its recorded expiry/);
});

test("rendered Watch approval review expires an old current readback while the panel stays open", () => {
  const operation = { operation_id: operationID, authorization_status: "approved", execution_status: "pending" };
  const renderAt = (record, timestamp) => renderToStaticMarkup(React.createElement(
    panel.WatchStaleApprovalImpactRow, { operation, record, now: timestamp }));
  const checked = panel.validateWatchApprovalReadiness(operationID, readiness(), now);
  assert.match(renderAt(checked, now), /Readback: current/);
  const aged = renderAt(checked, Date.parse("2026-11-05T16:02:01Z"));
  assert.match(aged, /Readback: stale/);
  assert.match(aged, /refresh exact approval status/i);
  assert.doesNotMatch(aged, /Readback: current|The service read this approval as current/);

  const later = panel.validateWatchApprovalReadiness(operationID, readiness({
    checked_at: "2026-11-05T16:14:00Z",
  }), Date.parse("2026-11-05T16:14:30Z"));
  const expired = renderAt(later, Date.parse("2026-11-05T16:15:01Z"));
  assert.match(expired, /Readback: stale/);
  assert.doesNotMatch(expired, /Readback: current|The service read this approval as current/);

  const unrelatedOperation = { operation_id: otherOperationID, authorization_status: "approved", execution_status: "pending" };
  const unrelated = panel.validateWatchApprovalReadiness(otherOperationID, readiness({
    operation_id: otherOperationID, checked_at: "2026-11-05T16:02:00Z",
  }), Date.parse("2026-11-05T16:02:01Z"));
  const independent = renderToStaticMarkup(React.createElement(panel.WatchStaleApprovalImpactRow, {
    operation: unrelatedOperation, record: unrelated, now: Date.parse("2026-11-05T16:02:01Z"),
  }));
  assert.match(independent, /Readback: current/);
  assert.doesNotMatch(independent, /Readback: stale/);
});

test("mounted Watch impact schedules current-readback expiry without a new source or provider request", () => {
  const operation = { operation_id: operationID, authorization_status: "approved", execution_status: "pending" };
  const preview = { ...impactPreview,
    affected_assertions: [{ ...impactPreview.affected_assertions[0], version: 1 }, impactPreview.affected_assertions[1]],
    affected_operations: [{ ...impactPreview.affected_operations[0], ...operation,
      evidence: [{ ...impactPreview.affected_operations[0].evidence[0], current_version: 1, current_version_match: true },
        impactPreview.affected_operations[0].evidence[1]],
    }],
  };
  const validated = panel.validateWatchStaleApprovalImpactPreview(
    preview, panel.parseWatchImpactSourcePair(sourcePairRevision), [operation], true, 0);
  const revisionKey = JSON.stringify([
    JSON.stringify([validated.revision, `${operationID}:approved:pending`, true, 0]), 0,
  ]);
  const slots = [
    { value: { revisionKey, busy: false, records: { [operationID]: panel.validateWatchApprovalReadiness(operationID, readiness(), now) }, errors: {} } },
    { value: 0 },
  ];
  const refs = [];
  let stateIndex = 0;
  let refIndex = 0;
  let effects = [];
  let timer;
  let clock = now;
  const priorNow = Date.now;
  const priorSetTimeout = globalThis.setTimeout;
  const priorClearTimeout = globalThis.clearTimeout;
  Date.now = () => clock;
  globalThis.setTimeout = (callback, delay) => { timer = { callback, delay }; return 1; };
  globalThis.clearTimeout = () => {};
  const hooks = {
    useId: () => ":watch-expiry:",
    useState(initial) {
      const slot = slots[stateIndex++] ?? { value: typeof initial === "function" ? initial() : initial };
      return [slot.value, (next) => { slot.value = typeof next === "function" ? next(slot.value) : next; }];
    },
    useRef(initial) { const index = refIndex++; return refs[index] ?? (refs[index] = { current: initial }); },
    useEffect(effect) { effects.push(effect); },
  };
  const render = () => {
    stateIndex = 0;
    refIndex = 0;
    effects = [];
    const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
    const prior = internals.H;
    let element;
    try { internals.H = hooks; element = panel.default({
      impactRevision: sourcePairRevision, impactPreview: preview, operations: [operation], complete: true,
    }); }
    finally { internals.H = prior; }
    return renderToStaticMarkup(element);
  };
  try {
    assert.match(render(), /Readback: current/);
    effects[0]();
    assert.equal(timer?.delay, 60_001);
    clock = Date.parse("2026-11-05T16:01:01Z");
    timer.callback();
    const aged = render();
    assert.match(aged, /Readback: stale/);
    assert.match(aged, /Refresh exact approval status/);
    assert.doesNotMatch(aged, /Readback: current|The service read this approval as current|<button[^>]*>Dispatch/i);
  } finally {
    Date.now = priorNow;
    globalThis.setTimeout = priorSetTimeout;
    globalThis.clearTimeout = priorClearTimeout;
  }
});

test("readback uses the exact owner-gated same-origin no-store GET", async () => {
  let captured;
  const result = await panel.requestWatchApprovalReadiness(operationID, {
    now,
    fetcher: async (url, init) => {
      captured = { url, init };
      return jsonResponse(readiness());
    },
  });

  assert.equal(captured.url, `/api/v1/execution/operations/${operationID}/approval-readiness`);
  assert.equal(captured.init.method, "GET");
  assert.equal(captured.init.credentials, "same-origin");
  assert.equal(captured.init.cache, "no-store");
  assert.equal(result.operation_id, operationID);
});

test("denials, unavailable records, conflicts, and malformed bodies fail closed without reflecting server text", async () => {
  for (const [status, pattern] of [[401, /Owner verification/], [403, /Owner verification/], [404, /no readable exact-approval record/], [409, /state conflicts/], [503, /unavailable/]]) {
    await assert.rejects(panel.requestWatchApprovalReadiness(operationID, {
      now,
      fetcher: async () => jsonResponse({ error: "private source quote must not be reflected" }, status),
    }), pattern);
  }
  await assert.rejects(panel.requestWatchApprovalReadiness(operationID, {
    now,
    fetcher: async () => new Response("not-json", { status: 200 }),
  }), /malformed data/);
  await assert.rejects(panel.requestWatchApprovalReadiness(operationID, {
    now,
    fetcher: async () => jsonResponse(readiness({ operation_id: otherOperationID })),
  }), /malformed, mismatched/);
});

test("known owner-verification 409 denials render distinctly while an unknown 409 stays generic", async () => {
  const ownerDenials = [
    "sensitive owner actions are unavailable until same-user process isolation and OS-backed user verification are qualified",
    "sensitive owner action could not be verified",
  ];
  const operation = { operation_id: operationID, authorization_status: "approved", execution_status: "draft" };

  for (const denial of ownerDenials) {
    await assert.rejects(panel.requestWatchApprovalReadiness(operationID, {
      now,
      fetcher: async () => jsonResponse({ error: denial }, 409),
    }), (cause) => {
      assert.match(cause.message, /Owner verification is required before approval status can be checked/);
      assert.match(cause.message, /prior approval remains unusable/);
      const html = renderToStaticMarkup(React.createElement(panel.WatchStaleApprovalImpactRow, {
        operation,
        error: cause.message,
      }));
      assert.match(html, /Owner verification is required before approval status can be checked/);
      assert.match(html, /Approval status has not been reread/);
      assert.match(html, /prior approval remains unusable/);
      assert.doesNotMatch(html, /<button/i);
      return true;
    });
  }

  const unknown409 = await panel.requestWatchApprovalReadiness(operationID, {
    now,
    fetcher: async () => jsonResponse({ error: "private source quote must not be reflected" }, 409),
  }).then(() => null, (cause) => cause);
  assert.match(unknown409.message, /operation or ledger state conflicts/);
  assert.doesNotMatch(unknown409.message, /private source quote/);
  const genericHTML = renderToStaticMarkup(React.createElement(panel.WatchStaleApprovalImpactRow, {
    operation,
    error: unknown409.message,
  }));
  assert.match(genericHTML, /Approval status has not been reread/);
  assert.match(genericHTML, /operation or ledger state conflicts/);
  assert.doesNotMatch(genericHTML, /private source quote|<button/i);
});

test("mounted Watch integrity failure stays redacted and never renders a current approval", async () => {
  const approvedOperation = { ...operations[0], authorization_status: "approved", execution_status: "pending" };
  const approvedImpact = { ...impactPreview, affected_operations: [
    { ...impactPreview.affected_operations[0], ...approvedOperation },
  ] };
  const calls = [];
  const mounted = mountImpactPanel({
    impactRevision: sourcePairRevision, impactPreview: approvedImpact,
    operations: [approvedOperation], complete: true,
    fetcher: async (url, init) => {
      calls.push({ url: String(url), method: init.method, credentials: init.credentials, cache: init.cache });
      return jsonResponse({
        error: "the execution ledger or owner-proof history failed integrity verification",
        diagnostic: "synthetic private ledger detail must not be reflected",
      }, 409);
    },
  });
  const priorNow = Date.now;
  Date.now = () => now;
  try {
    const before = mounted.render();
    assert.match(before.html, /Approval status has not been reread/);
    assert.doesNotMatch(before.html, /Readback: current/);
    const button = findElement(before.element, (node) => node.type === "button" &&
      node.props.children === "Read approval status for listed operations");
    assert.equal(button?.props.disabled, false);
    button.props.onClick();
    for (let tick = 0; tick < 10; tick += 1) await new Promise((done) => setImmediate(done));

    const shown = mounted.render().html;
    assert.match(shown, /Approval history integrity could not be verified/);
    assert.match(shown, /Do not rely on prior approval; ask engineering to review the local ledger/);
    assert.match(shown, /Approval status has not been reread/);
    assert.match(shown, /role="alert"/);
    assert.doesNotMatch(shown, /Readback: current|The service read this approval as current/);
    assert.doesNotMatch(shown, /synthetic private ledger detail|failed integrity verification/);
    assert.doesNotMatch(shown, /<button[^>]*>[^<]*(?:Approve|Dispatch|Send invoice|Record payment)|<(?:input|select|textarea)\b/i);
    assert.deepEqual(calls, [{
      url: `/api/v1/execution/operations/${operationID}/approval-readiness`,
      method: "GET", credentials: "same-origin", cache: "no-store",
    }]);
  } finally {
    mounted.close();
    Date.now = priorNow;
  }
});

test("a changed impact revision or unmounted request cannot apply old readback", () => {
  assert.equal(panel.isCurrentWatchApprovalReadback(4, 4), true);
  assert.equal(panel.isCurrentWatchApprovalReadback(4, 5), false);
});

test("provisional Watch impact does not claim a current ledger approval was invalidated", () => {
  const impactedOperation = {
    operation_id: operationID,
    authorization_status: "approved",
    execution_status: "draft",
  };
  const currentReadback = panel.validateWatchApprovalReadiness(operationID, readiness(), now);
  const html = renderToStaticMarkup(React.createElement(panel.WatchStaleApprovalImpactRow, {
    operation: impactedOperation,
    record: currentReadback,
    now,
  }));

  assert.doesNotMatch(html, /data-prior-approval-reusable=/);
  assert.match(html, /approved \/ draft/);
  assert.match(html, /Readback: current/);
  assert.match(html, /Watch impact remains unresolved\. The ledger readback says current; the Watch alert alone did not invalidate this approval\./);
  assert.match(html, /source impact still needs review before further action/);
  assert.doesNotMatch(html, /this approval cannot be reused|prior approval cannot be reused/i);
  assert.doesNotMatch(html, /<(?:button|input|select|textarea)\b|>Approve<|>Dispatch<|>Send invoice</i);
});

test("amended revoked activity cannot display a contradictory current approval readback", () => {
  const approved = { operation_id: operationID, authorization_status: "approved", execution_status: "pending" };
  const amended = { operation_id: operationID, authorization_status: "revoked", execution_status: "blocked" };
  const current = panel.validateWatchApprovalReadiness(operationID, readiness(), now);
  const currentHTML = renderToStaticMarkup(React.createElement(panel.WatchStaleApprovalImpactRow, {
    operation: approved, record: current, now,
  }));
  assert.match(currentHTML, /Readback: current/);
  assert.match(currentHTML, /Watch impact remains unresolved/);

  const conflictHTML = renderToStaticMarkup(React.createElement(panel.WatchStaleApprovalImpactRow, {
    operation: amended, record: current,
  }));
  assert.match(conflictHTML, /revoked \/ blocked/);
  assert.match(conflictHTML, /activity and approval readback disagree/);
  assert.match(conflictHTML, /role="alert"/);
  assert.doesNotMatch(conflictHTML, /Readback: current|ledger readback says current/);
  assert.doesNotMatch(conflictHTML, /<(?:button|input|select|textarea)\b|>Approve<|>Dispatch<|>Send invoice</i);

  const stale = panel.validateWatchApprovalReadiness(operationID, readiness({
    status: "stale", current: false,
    blockers: ["Approved source evidence was superseded; this approval is stale."],
  }), now);
  const staleHTML = renderToStaticMarkup(React.createElement(panel.WatchStaleApprovalImpactRow, {
    operation: amended, record: stale,
  }));
  assert.match(staleHTML, /Readback: stale/);
  assert.match(staleHTML, /Approved source evidence was superseded/);
  assert.doesNotMatch(staleHTML, /activity and approval readback disagree/);
});

test("mounted changed evidence cannot display a current approval while a matching sibling remains current", async () => {
  const old = { operation_id: operationID, authorization_status: "approved", execution_status: "pending" };
  const sibling = { operation_id: otherOperationID, authorization_status: "approved", execution_status: "pending" };
  const changedEvidenceImpact = { ...impactPreview, affected_operations: [
    { ...impactPreview.affected_operations[0], ...old },
    { ...sibling, evidence: [{ assertion_id: "ast-synthetic-descendant", assertion_version: 3,
      current_version: 3, current_version_match: true, current_source_match: true,
      source_id: "src-synthetic-descendant", source_sha256: "f".repeat(64) }] },
  ] };
  const calls = [];
  const mounted = mountImpactPanel({
    impactRevision: sourcePairRevision, impactPreview: changedEvidenceImpact,
    operations: [old, sibling], complete: true,
    fetcher: async (url, init) => {
      calls.push({ path: String(url), method: init.method });
      return jsonResponse(readiness({ operation_id: String(url).includes(otherOperationID) ? otherOperationID : operationID }));
    },
  });
  const priorNow = Date.now;
  Date.now = () => now;
  try {
    const initial = mounted.render();
    const button = findElement(initial.element, (node) => node.type === "button" &&
      node.props.children === "Read approval status for listed operations");
    assert.equal(button?.props.disabled, false);
    button.props.onClick();
    for (let tick = 0; tick < 10; tick += 1) await new Promise((done) => setImmediate(done));
    const html = mounted.render().html;
    const oldIndex = html.indexOf(operationID.slice(0, 16));
    const siblingIndex = html.indexOf(otherOperationID.slice(0, 16));
    assert.ok(oldIndex >= 0 && siblingIndex > oldIndex);
    const oldRow = html.slice(oldIndex, siblingIndex);
    const siblingRow = html.slice(siblingIndex);
    assert.match(oldRow, /impact evidence and approval readback disagree/i);
    assert.match(oldRow, /Refresh impact and re-read exact approval status/);
    assert.doesNotMatch(oldRow, /Readback: current|service read this approval as current/i);
    assert.match(siblingRow, /Readback: current/);
    assert.deepEqual(calls, [operationID, otherOperationID].map((id) => ({
      path: `/api/v1/execution/operations/${id}/approval-readiness`, method: "GET",
    })));
    assert.doesNotMatch(html, /<button[^>]*>(?:Approve|Dispatch|Send invoice|Record payment)/i);
  } finally {
    mounted.close();
    Date.now = priorNow;
  }
});

test("mounted late pre-amendment approval cannot revive after impact A-B-A before reset effects", async () => {
  const oldApproved = { operation_id: operationID, authorization_status: "approved", execution_status: "pending" };
  const sibling = { operation_id: otherOperationID, authorization_status: "approved", execution_status: "pending" };
  const siblingImpact = { ...sibling, evidence: [{ assertion_id: "ast-synthetic-descendant",
    assertion_version: 3, current_version: 3, current_version_match: true, current_source_match: true,
    source_id: "src-synthetic-descendant", source_sha256: "f".repeat(64) }] };
  const priorImpact = { ...impactPreview, affected_operations: [{ ...oldApproved, evidence: [
    { ...impactPreview.affected_operations[0].evidence[0], assertion_version: 2, current_version_match: true },
    impactPreview.affected_operations[0].evidence[1],
  ] }, siblingImpact] };
  // A separately accepted assertion amendment changed only the dependent operation.
  const amendedImpact = { ...impactPreview,
    affected_operations: [impactPreview.affected_operations[0], siblingImpact] };
  const priorProps = { impactRevision: sourcePairRevision, impactPreview: priorImpact,
    operations: [oldApproved, sibling], complete: true };
  const amendedProps = { ...priorProps, impactPreview: amendedImpact,
    operations: [operations[0], sibling] };
  const pending = new Map();
  const calls = [];
  let phase = "old";
  const fetcher = (url, init) => {
    const path = String(url);
    calls.push({ path, method: init.method });
    const id = path.includes(otherOperationID) ? otherOperationID : operationID;
    if (phase === "old") return new Promise((resolve) => { pending.set(id, resolve); });
    return Promise.resolve(jsonResponse(id === operationID
      ? readiness({ status: "stale", current: false,
        blockers: ["Approved source evidence was superseded; this approval is stale."] })
      : readiness({ operation_id: otherOperationID })));
  };
  const mounted = mountImpactPanel({ ...priorProps, fetcher });
  const priorNow = Date.now;
  Date.now = () => now;
  try {
    mounted.render();
    const button = findElement(mounted.render().element, (node) => node.type === "button" &&
      node.props.children === "Read approval status for listed operations");
    button.props.onClick();
    assert.equal(pending.size, 2);

    mounted.update({ ...amendedProps, fetcher });
    assert.doesNotMatch(mounted.renderWithoutEffects().html, /Readback: current/);
    mounted.update({ ...priorProps, fetcher });
    mounted.renderWithoutEffects();
    pending.get(operationID)(jsonResponse(readiness()));
    pending.get(otherOperationID)(jsonResponse(readiness({ operation_id: otherOperationID })));
    for (let tick = 0; tick < 10; tick += 1) await new Promise((done) => setImmediate(done));
    const late = mounted.renderWithoutEffects().html;
    assert.doesNotMatch(late, /Readback: current|service read this approval as current/i,
      "a delayed pre-amendment GET cannot restore either approval after the changed source was observed");
    button.props.onClick();
    assert.equal(calls.length, 2, "a captured pre-amendment action cannot issue another approval read");

    phase = "fresh";
    mounted.update({ ...amendedProps, fetcher });
    mounted.render();
    const current = mounted.render();
    const refresh = findElement(current.element, (node) => node.type === "button" &&
      node.props.children === "Read approval status for listed operations");
    assert.equal(refresh.props.disabled, false);
    refresh.props.onClick();
    for (let tick = 0; tick < 10; tick += 1) await new Promise((done) => setImmediate(done));
    const html = mounted.render().html;
    const oldIndex = html.indexOf(operationID.slice(0, 16));
    const siblingIndex = html.indexOf(otherOperationID.slice(0, 16));
    assert.ok(oldIndex >= 0 && siblingIndex > oldIndex);
    assert.match(html.slice(oldIndex, siblingIndex), /Readback: stale/);
    assert.match(html.slice(siblingIndex), /Readback: current/);
    assert.equal(calls.length, 4);
    assert.ok(calls.every(({ path, method }) => method === "GET" && path.endsWith("/approval-readiness")));
    assert.doesNotMatch(html, /<button[^>]*>(?:Approve|Dispatch|Send invoice|Record payment)/i);
  } finally {
    mounted.close();
    Date.now = priorNow;
  }
});

test("mounted amended impact hides prior matrix on incomplete or failed refresh until a complete fresh read", async () => {
  const sibling = { operation_id: otherOperationID, authorization_status: "approved", execution_status: "pending" };
  const completeImpact = { ...impactPreview, affected_operations: [impactPreview.affected_operations[0], {
    ...sibling, evidence: [{ assertion_id: "ast-synthetic-descendant", assertion_version: 3,
      current_version: 3, current_version_match: true, current_source_match: true,
      source_id: "src-synthetic-descendant", source_sha256: "f".repeat(64) }],
  }] };
  const selected = [operations[0], sibling];
  const calls = [];
  const fetcher = async (url, init) => {
    calls.push({ url: String(url), method: init.method, credentials: init.credentials, cache: init.cache });
    return jsonResponse(url.includes(otherOperationID) ? readiness({ operation_id: otherOperationID }) : readiness({
      status: "stale", current: false,
      blockers: ["Approved source evidence was superseded; this approval is stale."],
    }));
  };
  const completeProps = {
    impactRevision: sourcePairRevision, impactPreview: completeImpact,
    operations: selected, complete: true, fetcher,
  };
  const mounted = mountImpactPanel(completeProps);
  const priorNow = Date.now;
  const priorSetTimeout = globalThis.setTimeout;
  const priorClearTimeout = globalThis.clearTimeout;
  Date.now = () => now;
  globalThis.setTimeout = () => 1;
  globalThis.clearTimeout = () => {};
  const read = async () => {
    const shown = mounted.render();
    const button = findElement(shown.element, (node) => node.type === "button" &&
      node.props.children === "Read approval status for listed operations");
    assert.equal(button?.props.disabled, false);
    button.props.onClick();
    for (let tick = 0; tick < 10; tick += 1) await new Promise((done) => setImmediate(done));
    return mounted.render().html;
  };
  try {
    const initial = await read();
    assert.match(initial, /Readback: stale/);
    assert.match(initial, /Approved source evidence was superseded/);
    assert.match(initial, /Readback: current/);
    assert.match(initial, /Watch impact remains unresolved/);
    assert.equal(calls.length, 2);

    mounted.update({ ...completeProps, impactPreview: { ...completeImpact, complete: false }, complete: false });
    let shown = mounted.render();
    assert.match(shown.html, /impact list is incomplete/);
    assert.doesNotMatch(shown.html, /Exact impact evidence references|Readback: stale|Readback: current|No impacted operation references/);
    assert.equal(findElement(shown.element, (node) => node.type === "button")?.props.disabled, true);
    findElement(shown.element, (node) => node.type === "button")?.props.onClick();
    assert.equal(calls.length, 2, "incomplete impact cannot issue another approval read");

    const overflowOperations = Array.from({ length: 7 }, (_, index) => ({
      ...completeImpact.affected_operations[0], operation_id: `op_${index.toString(16).padStart(32, "0")}`,
    }));
    mounted.update({ ...completeProps,
      impactPreview: { ...completeImpact, affected_operations: overflowOperations },
      operations: overflowOperations.slice(0, 6).map(({ operation_id, authorization_status, execution_status }) =>
        ({ operation_id, authorization_status, execution_status })), omittedCount: 1,
    });
    shown = mounted.render();
    assert.match(shown.html, /1 operation was omitted/);
    assert.doesNotMatch(shown.html, /Exact impact evidence references|No impacted operation references/);
    assert.equal(findElement(shown.element, (node) => node.type === "button")?.props.disabled, true);
    assert.equal(calls.length, 2);

    mounted.update({ ...completeProps, impactPreview: undefined });
    shown = mounted.render();
    assert.match(shown.html, /impact evidence references are unavailable/);
    assert.doesNotMatch(shown.html, /Exact impact evidence references|Readback: stale|Readback: current/);
    assert.equal(findElement(shown.element, (node) => node.type === "button")?.props.disabled, true);
    assert.equal(calls.length, 2);

    mounted.update(completeProps);
    shown = mounted.render();
    assert.doesNotMatch(shown.html, /Readback: stale|Readback: current/,
      "restored impact must not revive an earlier approval readback");
    assert.equal(calls.length, 2);
    const fresh = await read();
    assert.match(fresh, /Readback: stale/);
    assert.match(fresh, /Readback: current/);
    assert.deepEqual(calls, [operationID, otherOperationID, operationID, otherOperationID].map((id) => ({
      url: `/api/v1/execution/operations/${id}/approval-readiness`, method: "GET", credentials: "same-origin", cache: "no-store",
    })));
    assert.doesNotMatch(fresh, /<button[^>]*>(?:Approve|Dispatch|Send invoice|Record payment)/i);
  } finally {
    mounted.close();
    Date.now = priorNow;
    globalThis.setTimeout = priorSetTimeout;
    globalThis.clearTimeout = priorClearTimeout;
  }
});

test("mounted failed impact readback keeps an amended operation locked until fresh impact and ledger status", async () => {
  const calls = [];
  const props = {
    impactRevision: sourcePairRevision, impactPreview, operations, complete: true,
    fetcher: async (url, init) => {
      calls.push({ url: String(url), method: init.method });
      return jsonResponse(readiness({
        status: "stale", current: false,
        blockers: ["Approved source evidence was superseded; this approval is stale."],
      }));
    },
  };
  const mounted = mountImpactPanel(props);
  const priorNow = Date.now;
  Date.now = () => now;
  try {
    assert.match(mounted.render().html, /Prior approval cannot be reused/);
    for (const failedProps of [
      { ...props, impactPreview: { ...impactPreview, complete: false }, complete: false },
      { ...props, impactPreview: undefined },
    ]) {
      mounted.update(failedProps);
      const shown = mounted.render();
      assert.match(shown.html, /Do not rely on any prior approval from this panel/);
      assert.match(shown.html, /Refresh the exact source-pair impact, then read current ledger approval status for each operation/);
      assert.match(shown.html, /This notice does not revoke an approval/);
      assert.doesNotMatch(shown.html, /Readback: current|Readback: stale|Exact impact evidence references/);
      assert.doesNotMatch(shown.html, /<(?:button|input)[^>]*(?:Approve|Dispatch|Send invoice|Record payment)/i);
      const button = findElement(shown.element, (node) => node.type === "button");
      assert.equal(button?.props.disabled, true);
      button.props.onClick();
      assert.equal(calls.length, 0, "failed impact cannot request approval or provider action");
    }
    mounted.update(props);
    const restored = mounted.render();
    assert.doesNotMatch(restored.html, /Readback: current|Readback: stale/);
    assert.equal(calls.length, 0);
    const button = findElement(restored.element, (node) => node.type === "button");
    assert.equal(button?.props.disabled, false);
    button.props.onClick();
    for (let tick = 0; tick < 10; tick += 1) await new Promise((done) => setImmediate(done));
    const reread = mounted.render().html;
    assert.match(reread, /Readback: stale/);
    assert.match(reread, /Approved source evidence was superseded/);
    assert.deepEqual(calls, [{
      url: `/api/v1/execution/operations/${operationID}/approval-readiness`, method: "GET",
    }]);
    assert.doesNotMatch(reread, /<(?:button|input)[^>]*(?:Approve|Dispatch|Send invoice|Record payment)/i);
  } finally {
    mounted.close();
    Date.now = priorNow;
  }
});

test("unchecked approved activity remains provisional until exact ledger readback", () => {
  const html = renderToStaticMarkup(React.createElement(panel.WatchStaleApprovalImpactRow, {
    operation: { operation_id: operationID, authorization_status: "approved", execution_status: "draft" },
  }));
  assert.match(html, /Approval status has not been reread/);
  assert.match(html, /the alert alone did not invalidate any approval/);
  assert.doesNotMatch(html, /data-prior-approval-reusable=|this approval cannot be reused|prior approval cannot be reused/i);
  assert.doesNotMatch(html, /<(?:button|input|select|textarea)\b|>Approve<|>Dispatch<|>Send invoice</i);
});
