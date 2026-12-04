import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { PassThrough } from "node:stream";
import { after, before, test } from "node:test";
import React from "react";
import { renderToPipeableStream, renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let registryPanel;
let approvalPanel;
let correctionPanel;
let workbench;

const workbenchStateIndexes = (() => {
  const source = readFileSync(new URL("../Workbench.tsx", import.meta.url), "utf8");
  const start = source.indexOf("export default function Workbench() {");
  assert.notEqual(start, -1, "the Watch fixture resolves the ordinary Workbench component");
  const stateNames = [...source.slice(start).matchAll(
    /const\s+\[\s*([A-Za-z_$][\w$]*)\s*,\s*[A-Za-z_$][\w$]*\s*\]\s*=\s*useState(?:<[^\n]*>)?\s*\(/g,
  )].map((match) => match[1]);
  return new Map(stateNames.map((name, index) => [name, index]));
})();

function workbenchStateIndex(stateName) {
  const index = workbenchStateIndexes.get(stateName);
  assert.ok(index !== undefined, `Workbench state ${stateName} exists`);
  return index;
}

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  registryPanel = await vite.ssrLoadModule("/src/components/WatchSessionRegistryPanel.tsx");
  approvalPanel = await vite.ssrLoadModule("/src/components/WatchStaleApprovalImpactPanel.tsx");
  correctionPanel = await vite.ssrLoadModule("/src/WatchCorrectionDraftPanel.tsx");
  workbench = await vite.ssrLoadModule("/src/Workbench.tsx");
});

after(async () => { await vite?.close(); });

function renderAtTime(now, element) {
  const originalNow = Date.now;
  Date.now = () => now;
  try { return renderToStaticMarkup(element); }
  finally { Date.now = originalNow; }
}

const digest = (value) => createHash("sha256").update(value).digest("hex");
const baselineText = "Synthetic agreement: consulting rate is 150.00 USD per hour.";
const changedText = "Synthetic amendment: consulting rate is 175.00 USD per hour.";
const importedAt = "2026-11-08T12:00:00Z";
const baselineSource = {
  id: "src-synthetic-watch-baseline", filename: "synthetic-agreement.txt",
  sha256: digest(baselineText), byte_length: Buffer.byteLength(baselineText), created_at: importedAt,
};
const changedSource = {
  id: "src-synthetic-watch-amendment", filename: "synthetic-amendment.txt",
  sha256: digest(changedText), byte_length: Buffer.byteLength(changedText), created_at: importedAt,
};
const version = (source, number) => ({
  version_id: `ver-synthetic-${number}`, number, source_id: source.id,
  sha256: source.sha256, filename: source.filename, byte_length: source.byte_length,
  imported_at: importedAt, recorded_at: importedAt,
});
const first = version(baselineSource, 1);
const second = version(changedSource, 2);
const watchID = "watch-synthetic-review";
const baselineWatch = {
  id: watchID, label: "Synthetic consulting", state: "active", revision: 1,
  current_version: 1, last_classification: "baseline", versions: [first],
  created_at: importedAt, updated_at: importedAt, retention: "process_session_only",
  wake_status: "no_subscribers", queued_wake_count: 0,
};
const changedWatch = {
  ...baselineWatch, revision: 2, current_version: 2,
  last_classification: "changed", versions: [first, second],
};
const operationID = `op_${"a".repeat(32)}`;
const assertion = {
  assertion_id: "ast-synthetic-consulting-rate", version: 1,
  source_id: baselineSource.id, source_sha256: baselineSource.sha256,
  predicate: "consulting_rate", path: [baselineSource.id],
  quote_status: "missing", potentially_affected: true,
};
const impact = {
  baseline: { id: baselineSource.id, sha256: baselineSource.sha256 },
  comparison: { id: changedSource.id, sha256: changedSource.sha256 },
  comparison_path: [baselineSource.id, changedSource.id],
  content_status: "changed", comparison_lineage_status: "declared", complete: true,
  impact_basis: "changed snapshot digest and current owner-declared predecessor paths; this is a potential-impact list, not a semantic judgment",
  blockers: [], affected_assertions: [assertion],
  affected_operations: [{ operation_id: operationID, authorization_status: "approved", execution_status: "pending",
    evidence: [{ assertion_id: assertion.assertion_id, assertion_version: 1, current_version: 1,
      current_version_match: true, current_source_match: true,
      source_id: baselineSource.id, source_sha256: baselineSource.sha256 }] }],
  lineage_verified: false, semantic_impact_assessed: false, source_text_included: false,
  provider_writes_enabled: false, proposal_only: true,
};

test("changed imported version reaches exact impact, approval readback, and proposal-only correction review", async () => {
  const calls = [];
  const readRegistry = async (watches) => {
    calls.push("GET /api/v1/watch/session-sources");
    return { retention: "process_session_only", watches };
  };
  assert.match(registryPanel.watchRegistrationNotice({
    retention: "process_session_only", watch: baselineWatch, created: true,
  }, baselineSource), /Registered synthetic-agreement/);
  await registryPanel.loadConfirmedWatchRegistryReadback(baselineWatch, () => readRegistry([baselineWatch]));
  assert.match(registryPanel.watchVersionNotice({
    retention: "process_session_only", watch: changedWatch, version_added: true,
  }, baselineWatch, changedSource), /recorded as digest changed/);
  await registryPanel.loadConfirmedWatchRegistryReadback(changedWatch, () => readRegistry([changedWatch]));

  const alert = renderToStaticMarkup(React.createElement(registryPanel.WatchChangedVersionAlert, { watch: changedWatch }));
  assert.match(alert, /Latest recorded source change: v1 to v2 imported bytes differ/);
  assert.match(alert, /does not change evidence, hold an assertion, or invalidate approval/);

  const reviewed = await registryPanel.loadWatchRecordedVersionReview(changedWatch,
    () => [baselineSource, changedSource], async (path) => {
      calls.push(`GET ${path}`);
      if (path.includes("/compare/")) return {
        baseline: baselineSource, comparison: changedSource, content_status: "changed",
        baseline_assertions: [{ quote_status: "missing" }],
        total_baseline_assertions: 1, baseline_assertions_capped: false,
      };
      return { retention: "process_session_only", watches: [changedWatch] };
    });
  const summary = registryPanel.WatchRecordedComparison({
    review: reviewed.review,
    onOpenDetails() { calls.push(`HANDOFF ${first.source_id} ${second.source_id}`); },
  });
  assert.match(renderToStaticMarkup(summary), /Reviewed v1 and v2: imported bytes differ/);
  React.Children.toArray(summary.props.children).find((child) => child.type === "button").props.onClick();
  assert.equal(calls.at(-1), `HANDOFF ${baselineSource.id} ${changedSource.id}`);

  const impacted = renderToStaticMarkup(React.createElement(approvalPanel.default, {
    impactRevision: JSON.stringify([baselineSource.id, baselineSource.sha256, changedSource.id, changedSource.sha256]),
    impactPreview: impact,
    operations: impact.affected_operations.map(({ operation_id, authorization_status, execution_status }) =>
      ({ operation_id, authorization_status, execution_status })), complete: true,
  }));
  assert.match(impacted, /Verify affected approval status/);
  assert.match(impacted, /Approval status has not been reread/);
  assert.match(impacted, /the alert alone did not invalidate any approval/);
  const now = Date.parse("2026-11-08T12:05:00Z");
  const readApproval = async (body) => approvalPanel.requestWatchApprovalReadiness(operationID, {
    now,
    fetcher: async (path, init) => {
      calls.push(`${init.method} ${path}`);
      assert.equal(init.cache, "no-store");
      assert.equal(init.credentials, "same-origin");
      return new Response(JSON.stringify(body), { status: 200 });
    },
  });
  const current = await readApproval({
    operation_id: operationID, account_reference: "acct-0123456789abcdef",
    status: "current", current: true, owner_proof_verified: true,
    approval_id: `apr_${"b".repeat(32)}`, approved_at: "2026-11-08T12:00:00Z",
    expires_at: "2026-11-08T12:30:00Z", checked_at: "2026-11-08T12:04:00Z",
    blockers: [], read_only: true, provider_writes_enabled: false,
  });
  const currentHTML = renderAtTime(now, React.createElement(approvalPanel.WatchStaleApprovalImpactRow, {
    operation: impact.affected_operations[0], record: current,
  }));
  assert.match(currentHTML, /Watch impact remains unresolved/);
  assert.match(currentHTML, /Readback: current/);

  const watchPair = correctionPanel.latestWatchPairForCorrection({ retention: "process_session_only", watches: [changedWatch] }, impact);
  assert.equal(watchPair?.comparison_version_id, second.version_id);
  const phrase = "175.00 USD per hour";
  const start = changedText.indexOf(phrase);
  const quote = correctionPanel.selectExactQuote(changedText, start, start + phrase.length);
  assert.equal(quote?.unique, true);
  const citation = renderToStaticMarkup(React.createElement(correctionPanel.WatchSelectedCorrectionCitation, {
    source: impact.comparison, quote,
  }));
  assert.match(citation, /175\.00 USD per hour/);
  assert.match(citation, new RegExp(changedSource.sha256));
  assert.match(citation, new RegExp(`UTF-8 byte offset ${quote.startByte} / ${quote.byteLength} bytes`));

  const wording = "Review whether the synthetic consulting rate should be 175.00 USD per hour.";
  const proposal = {
    id: "draft-synthetic-watch-correction", status: "pending_owner_review", created_at: importedAt,
    session_only: true, proposal_only: true, proposed_wording: wording, watch_pair: watchPair,
    baseline: impact.baseline, comparison: impact.comparison, lineage_history_sha256: "c".repeat(64),
    assertion_id: assertion.assertion_id, assertion_version: assertion.version, assertion_sha256: "d".repeat(64),
    assertion_source_id: assertion.source_id, assertion_source_sha256: assertion.source_sha256,
    assertion_path: assertion.path, comparison_path: impact.comparison_path,
    evidence_anchor: { source_id: changedSource.id, source_sha256: changedSource.sha256,
      start_byte: quote.startByte, byte_length: quote.byteLength, quote_sha256: digest(quote.text) },
    source_text_included: false, evidence_quote_included: false, lineage_verified: false,
    semantic_support_assessed: false, accepted_assertion_changed: false, approvals_invalidated: false,
    send_authorized: false, provider_writes_enabled: false,
  };
  const created = await correctionPanel.exactCreatedCorrectionDraft(proposal, impact, assertion, quote, wording, watchPair);
  assert.ok(created);
  // The correction list is process-session-only; this synthetic list reply is
  // validated as readback, not as a durable restart receipt.
  const sessionReadback = correctionPanel.readSafeCorrectionDraft(structuredClone(proposal));
  assert.ok(correctionPanel.draftMatchesCorrectionReview(sessionReadback, impact));
  const card = renderToStaticMarkup(React.createElement(correctionPanel.WatchCorrectionDraftCard, {
    draft: sessionReadback, sensitiveAuthorizationAvailable: true,
  }));
  assert.match(card, /Pending owner review/);
  assert.match(card, /Recorded Watch watch-synthetic-review \/ revision 2/);
  assert.match(card, /Quote content is not returned/);
  assert.match(card, /proposal only \/ session only \/ no accepted assertion change \/ no approval invalidation \/ no send/);
  assert.doesNotMatch(card, /<button[^>]*>Accept/i);

  // Only a separately accepted amendment can make the ledger return stale.
  const stale = await readApproval({
    operation_id: operationID, account_reference: "acct-0123456789abcdef",
    status: "stale", current: false, owner_proof_verified: true,
    approval_id: `apr_${"b".repeat(32)}`, approved_at: "2026-11-08T12:00:00Z",
    expires_at: "2026-11-08T12:30:00Z", checked_at: "2026-11-08T12:04:00Z",
    blockers: ["Approved source evidence was superseded; this approval is stale."],
    read_only: true, provider_writes_enabled: false,
  });
  const staleHTML = renderToStaticMarkup(React.createElement(approvalPanel.WatchStaleApprovalImpactRow, {
    operation: { ...impact.affected_operations[0], authorization_status: "revoked", execution_status: "blocked" }, record: stale,
  }));
  assert.match(staleHTML, /Readback: stale/);
  assert.match(staleHTML, /Approved source evidence was superseded/);
  assert.equal(calls.some((call) => /POST|provider|send|dispatch/.test(call)), false);
});

test("the server-rendered Workbench Watch view shows the exact affected assertion and operation without changing authority", async () => {
  const originalWindow = globalThis.window;
  const originalDocument = globalThis.document;
  globalThis.window = {
    location: { pathname: "/workbench", search: "", hash: "", href: "http://127.0.0.1:5173/workbench" },
    history: { state: null, replaceState() {} },
    setInterval() { return 1; }, clearInterval() {}, setTimeout() { return 1; }, clearTimeout() {},
    atob: globalThis.atob, btoa: globalThis.btoa,
  };
  globalThis.document = {
    visibilityState: "visible", body: { style: { overflow: "" } },
    getElementById() { return null; }, addEventListener() {}, removeEventListener() {},
  };
  const baseline = { ...baselineSource, extraction_state: "extracted", project_id: "project-synthetic", agreement_id: "agreement-synthetic" };
  const comparison = { ...changedSource, extraction_state: "extracted", project_id: "project-synthetic", agreement_id: "agreement-synthetic" };
  const overview = {
    api_contract_version: 38,
    evidence: {
      sources: [baseline, comparison], spans: [], assertions: [], conflicts: [], history: [],
      source_lineage_events: [],
    },
    wakes: { events: [], agents: [], wake_requests: [], runtime: "local_review_only" },
    model_grants: [], security_boundary: { sensitive_authorization_available: true },
  };
  const comparisonResult = {
    baseline, comparison, content_status: "changed",
    baseline_assertions: [{ assertion_id: assertion.assertion_id, predicate: assertion.predicate,
      value: "150.00 USD per hour", version: 1, quote: "150.00 USD per hour",
      quote_byte_length: Buffer.byteLength("150.00 USD per hour"), quote_status: "missing" }],
    total_baseline_assertions: 1, baseline_assertions_capped: false,
  };
  const impactResult = {
    ...impact,
    coverage: { operation_scope: "synthetic_sandbox_invoice_draft", other_artifact_classes_included: false,
      recipient_lookback_included: false },
    operation_reference_limit: 50,
    selection_key: JSON.stringify([baseline.id, baseline.sha256, comparison.id, comparison.sha256, "[]"]),
  };
  const states = new Map([
    [workbenchStateIndex("activePanel"), "watch"],
    [workbenchStateIndex("overview"), overview],
    [workbenchStateIndex("overviewLoading"), false],
    [workbenchStateIndex("selectedSourceID"), baseline.id],
    [workbenchStateIndex("comparisonSourceID"), comparison.id],
    [workbenchStateIndex("sourceComparison"), comparisonResult],
    [workbenchStateIndex("sourceImpactPreview"), impactResult],
  ]);
  const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
  const previousDispatcher = internals.H;
  let stateIndex = 0;
  let refIndex = 0;
  internals.H = {
    useState(initial) {
      const index = stateIndex++;
      if (!states.has(index)) states.set(index, typeof initial === "function" ? initial() : initial);
      return [states.get(index), (next) => states.set(index, typeof next === "function" ? next(states.get(index)) : next)];
    },
    useRef(initial) { refIndex++; return { current: initial }; },
    useEffect() {}, useLayoutEffect() {}, useMemo(factory) { return factory(); },
    useCallback(callback) { return callback; }, useId() { return `:watch-review-${refIndex}:`; },
  };
  try {
    let view;
    try { view = workbench.default(); }
    finally { internals.H = previousDispatcher; }
    const html = await new Promise((resolve, reject) => {
      const output = new PassThrough();
      let value = "";
      output.on("data", (chunk) => { value += chunk.toString(); });
      output.on("end", () => resolve(value));
      output.on("error", reject);
      const stream = renderToPipeableStream(view, {
        onAllReady() { stream.pipe(output); }, onError(error) { reject(error); },
      });
    });
    assert.match(html, /Watch source review workspace/);
    assert.match(html, /Potential impact/);
    assert.match(html, /consulting_rate/);
    assert.match(html, new RegExp(operationID.slice(0, 16)));
    assert.match(html, /Verify affected approval status/);
    assert.match(html, /Prepare a correction proposal/);
    assert.match(html, /No accepted assertion or approval changes/);
    assert.doesNotMatch(html, /Synthetic amendment: consulting rate is 175\.00 USD per hour/);
  } finally {
    if (originalWindow === undefined) delete globalThis.window;
    else globalThis.window = originalWindow;
    if (originalDocument === undefined) delete globalThis.document;
    else globalThis.document = originalDocument;
  }
});
