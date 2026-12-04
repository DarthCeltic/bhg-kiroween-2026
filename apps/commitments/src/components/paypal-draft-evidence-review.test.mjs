import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let review;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  review = await vite.ssrLoadModule("/src/components/PayPalDraftEvidenceReview.tsx");
});

after(async () => {
  await vite?.close();
});

const previousEvidence = {
  assertion_id: "assertion-synthetic-v1",
  version: 1,
  predicate: "delivery_date",
  value: "2026-11-20",
  source_id: "source-synthetic-contract-v1",
  source_name: "contract-synthetic-v1.txt",
  source_sha256: "a".repeat(64),
  quote: "The synthetic delivery date is November 20, 2026.",
};
const support = [{
  line_item_index: 0,
  item_name: "Synthetic delivery service",
  owner_reviewed: true,
  evidence: [{ assertion_id: previousEvidence.assertion_id, value_marker_status: "markers_match" }],
}];

function render(currentEvidence, approvalReadiness) {
  return renderToStaticMarkup(React.createElement(review.PayPalDraftEvidenceReview, {
    operationID: "operation-synthetic-draft-01",
    evidence: [previousEvidence],
    lineSupport: support,
    expectedLineCount: 1,
    currentEvidence,
    ...(approvalReadiness === undefined ? {} : { approvalReadiness }),
  }));
}

function renderWithApprovalRefresh(currentEvidence, approvalReadiness, approvalReadinessError = "") {
  return renderToStaticMarkup(React.createElement(review.PayPalDraftEvidenceReview, {
    operationID: "operation-synthetic-draft-01",
    evidence: [previousEvidence],
    lineSupport: support,
    expectedLineCount: 1,
    currentEvidence,
    approvalReadiness,
    approvalReadinessError,
    onRefreshApprovalReadiness: () => {},
  }));
}

function interactiveReview(initialProps) {
  let props = initialProps;
  const slots = [];
  let cursor = 0;
  let effect;
  const hooks = {
    useState(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: typeof initial === "function" ? initial() : initial };
      return [slots[index].value, (next) => { slots[index].value = typeof next === "function" ? next(slots[index].value) : next; }];
    },
    useRef(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: { current: initial } };
      return slots[index].value;
    },
    useEffect(callback) { effect = callback; },
  };
  return {
    render() {
      cursor = 0;
      const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
      const prior = internals.H;
      try { internals.H = hooks; return renderToStaticMarkup(review.PayPalDraftEvidenceReview(props)); }
      finally { internals.H = prior; }
    },
    runEffect() { return effect?.(); },
    update(patch) { props = { ...props, ...patch }; },
  };
}

const staleApprovalAfterRetraction = {
  operation_id: "operation-synthetic-draft-01",
  status: "stale",
  current: false,
  owner_proof_verified: true,
  approval_id: "apr_" + "d".repeat(32),
  approved_at: "2026-11-06T12:00:00Z",
  expires_at: "2026-11-06T12:15:00Z",
  checked_at: "2026-11-06T12:01:00Z",
  blockers: ["The source evidence or its qualification state changed after approval; this approval is stale."],
  read_only: true,
  provider_writes_enabled: false,
};

test("same draft preview renders the exact reviewed passage and citation while current", () => {
  const markup = render([previousEvidence]);

  assert.match(markup, /data-operation-id="operation-synthetic-draft-01"/);
  assert.match(markup, /Line-by-line evidence review/);
  assert.match(markup, /The synthetic delivery date is November 20, 2026\./);
  assert.match(markup, /contract-synthetic-v1\.txt/);
  assert.match(markup, new RegExp(`SHA-256 ${"a".repeat(64)}`));
  assert.doesNotMatch(markup, /role="alert"/);
});

test("an amended successor marks the same operation stale while preserving its reviewed citation", () => {
  const amendedEvidence = {
    ...previousEvidence,
    assertion_id: "assertion-synthetic-v2",
    version: 2,
    value: "2026-11-27",
    source_id: "source-synthetic-contract-v2",
    source_name: "contract-synthetic-v2.txt",
    source_sha256: "b".repeat(64),
    quote: "The amended synthetic delivery date is November 27, 2026.",
  };
  const markup = render([amendedEvidence]);

  assert.match(markup, /role="alert"/);
  assert.match(markup, /Evidence for operation operation-synthetic-draft-01 is stale/);
  assert.match(markup, /Do not save or proceed with this preview/);
  assert.match(markup, /The synthetic delivery date is November 20, 2026\./);
  assert.match(markup, /contract-synthetic-v1\.txt/);
  assert.match(markup, new RegExp(`SHA-256 ${"a".repeat(64)}`));
  assert.doesNotMatch(markup, /The amended synthetic delivery date is November 27, 2026\./);
  assert.doesNotMatch(markup, /<button/);
});

test("corrected preview without its own approval readback stays visibly unapproved", () => {
  const correctedEvidence = {
    ...previousEvidence, assertion_id: "assertion-synthetic-corrected-v2", version: 2,
    source_id: "source-synthetic-contract-v2", source_name: "contract-synthetic-v2.txt",
    source_sha256: "b".repeat(64), quote: "The corrected synthetic delivery date is November 27, 2026.",
  };
  const correctedSupport = [{ ...support[0], evidence: [{
    assertion_id: correctedEvidence.assertion_id, value_marker_status: "markers_match",
  }] }];
  const markup = renderToStaticMarkup(React.createElement(review.PayPalDraftEvidenceReview, {
    operationID: "operation-synthetic-corrected-02", evidence: [correctedEvidence],
    lineSupport: correctedSupport, expectedLineCount: 1, currentEvidence: [correctedEvidence],
  }));

  assert.match(markup, /data-evidence-current="true"/);
  assert.match(markup, /data-approval-blocked="true"/);
  assert.match(markup, /No exact-action approval has been verified for this preview/);
  assert.match(markup, /no approval transfers from another operation/);
  assert.match(markup, /The corrected synthetic delivery date is November 27, 2026\./);
  assert.match(markup, /source-synthetic-contract-v2/);
  assert.doesNotMatch(markup, /The synthetic delivery date is November 20, 2026\.|source-synthetic-contract-v1|apr_d{32}/);
  assert.doesNotMatch(markup, /<button|<form|Dispatch|Send invoice|Record payment/);
});

test("mounted corrected draft requires the exact line count and ordered references before showing current approval", () => {
  const now = Date.now();
  const correctedEvidence = {
    ...previousEvidence, assertion_id: "assertion-synthetic-corrected-v2", version: 2,
    source_id: "source-synthetic-contract-v2", source_name: "contract-synthetic-v2.txt",
    source_sha256: "b".repeat(64), quote: "The corrected synthetic delivery date is November 27, 2026.",
  };
  const correctedOperationID = "operation-synthetic-corrected-02";
  const line = { ...support[0], evidence: [{
    assertion_id: correctedEvidence.assertion_id, value_marker_status: "markers_match",
  }] };
  const approvalReadiness = {
    operation_id: correctedOperationID, status: "current", current: true,
    owner_proof_verified: true, approval_id: `apr_${"e".repeat(32)}`,
    approved_at: new Date(now - 60_000).toISOString(),
    expires_at: new Date(now + 5 * 60_000).toISOString(),
    checked_at: new Date(now).toISOString(), blockers: [],
    read_only: true, provider_writes_enabled: false,
  };
  const props = { operationID: correctedOperationID, evidence: [correctedEvidence],
    currentEvidence: [correctedEvidence], approvalReadiness, expectedLineCount: 2 };

  const secondLine = { ...line, line_item_index: 1, item_name: "Second corrected line" };
  const complete = interactiveReview({ ...props, lineSupport: [line, secondLine] }).render();
  assert.match(complete, /data-approval-blocked="false".*data-approval-status="current"/);
  for (const invalid of [
    [line],
    [line, { ...line, item_name: "Duplicate second line" }],
    [line, { ...line, line_item_index: 2, item_name: "Skipped second line" }],
    [line, secondLine, { ...line, line_item_index: 2, item_name: "Extra third line" }],
  ]) {
    const html = interactiveReview({ ...props, lineSupport: invalid }).render();
    assert.match(html, /data-approval-blocked="true"/);
    assert.match(html, /line review is incomplete/i);
    assert.match(html, /Refresh the corrected draft preview/);
    assert.doesNotMatch(html, /data-approval-status="current"|Exact-action approval .* is current/);
    assert.doesNotMatch(html, /<form|Dispatch|Send invoice|Record payment/);
  }
  const unbound = interactiveReview({ ...props, expectedLineCount: undefined,
    lineSupport: [line, secondLine] }).render();
  assert.match(unbound, /data-approval-blocked="true"/);
  assert.doesNotMatch(unbound, /data-approval-status="current"|Exact-action approval .* is current/);
});

test("mounted incomplete line review cannot present current exact approval for its operation", () => {
  const now = Date.now();
  const currentApproval = {
    operation_id: "operation-synthetic-draft-01", account_reference: "acct-0123456789abcdef",
    status: "current", current: true, owner_proof_verified: true,
    approval_id: `apr_${"e".repeat(32)}`,
    approved_at: new Date(now - 60_000).toISOString(),
    expires_at: new Date(now + 5 * 60_000).toISOString(),
    checked_at: new Date(now).toISOString(), blockers: [],
    read_only: true, provider_writes_enabled: false,
  };
  const complete = interactiveReview({
    operationID: currentApproval.operation_id, evidence: [previousEvidence], lineSupport: support, expectedLineCount: 1,
    currentEvidence: [previousEvidence], approvalReadiness: currentApproval,
  }).render();
  assert.match(complete, /data-evidence-current="true" data-approval-blocked="false"/);
  assert.match(complete, /data-approval-status="current"/);

  for (const incompleteLine of [
    { ...support[0], owner_reviewed: false },
    { ...support[0], evidence: [{ ...support[0].evidence[0], value_marker_status: "markers_missing" }] },
  ]) {
    const mounted = interactiveReview({
      operationID: currentApproval.operation_id, evidence: [previousEvidence], lineSupport: [incompleteLine], expectedLineCount: 1,
      currentEvidence: [previousEvidence], approvalReadiness: currentApproval,
    }).render();
    assert.match(mounted, /data-evidence-current="true" data-approval-blocked="true"/);
    assert.match(mounted, /line review is incomplete/i);
    assert.doesNotMatch(mounted, /data-approval-status="current"|Exact-action approval .* is current/);
    assert.doesNotMatch(mounted, /<form|Dispatch|Send invoice|Record payment/);
  }
});

test("mounted approval refresh hides an old current readback until the exact stale result returns", () => {
  const now = Date.now();
  const currentApproval = {
    operation_id: "operation-synthetic-draft-01", account_reference: "acct-0123456789abcdef",
    status: "current", current: true, owner_proof_verified: true,
    approval_id: `apr_${"e".repeat(32)}`,
    approved_at: new Date(now - 60_000).toISOString(),
    expires_at: new Date(now + 5 * 60_000).toISOString(),
    checked_at: new Date(now).toISOString(), blockers: [],
    read_only: true, provider_writes_enabled: false,
  };
  let requestedReads = 0;
  const mounted = interactiveReview({
    operationID: currentApproval.operation_id, evidence: [previousEvidence], lineSupport: support, expectedLineCount: 1,
    currentEvidence: [previousEvidence], approvalReadiness: currentApproval,
    onRefreshApprovalReadiness: () => { requestedReads += 1; },
  });
  assert.match(mounted.render(), /data-approval-status="current"/);

  mounted.update({ approvalReadinessBusy: true });
  const checking = mounted.render();
  assert.match(checking, /data-approval-blocked="true"/);
  assert.match(checking, /earlier approval readback.*hidden/i);
  assert.doesNotMatch(checking, /data-approval-status="current"|Exact-action approval .* is current/);
  assert.doesNotMatch(checking, /<form|Dispatch|Send invoice|Record payment/);

  mounted.update({ approvalReadinessBusy: false, approvalReadinessError: "The exact owner approval could not be verified." });
  const failed = mounted.render();
  assert.match(failed, /data-approval-blocked="true"/);
  assert.match(failed, /The exact owner approval could not be verified/);
  assert.doesNotMatch(failed, /data-approval-status="current"|Exact-action approval .* is current/);

  mounted.update({ approvalReadinessError: "", approvalReadiness: {
    ...currentApproval, status: "stale", current: false,
    checked_at: new Date(now + 1000).toISOString(),
    blockers: ["The source evidence or its qualification state changed after approval; this approval is stale."],
  } });
  const stale = mounted.render();
  assert.match(stale, /data-approval-status="stale"/);
  assert.match(stale, /The source evidence or its qualification state changed after approval/);
  assert.doesNotMatch(stale, /data-approval-status="current"|Exact-action approval .* is current/);
  assert.equal(requestedReads, 0, "rendering and failure never call an approval or provider endpoint");
});

test("mounted approval request completion cannot revive the cached current result without a newer exact readback", () => {
  const now = Date.now();
  const oldReadback = {
    operation_id: "operation-synthetic-draft-01", status: "current", current: true,
    owner_proof_verified: true, approval_id: `apr_${"e".repeat(32)}`,
    approved_at: new Date(now - 60_000).toISOString(),
    expires_at: new Date(now + 5 * 60_000).toISOString(),
    checked_at: new Date(now).toISOString(), blockers: [],
    read_only: true, provider_writes_enabled: false,
  };
  let requests = 0;
  const panel = interactiveReview({
    operationID: oldReadback.operation_id, evidence: [previousEvidence], lineSupport: support, expectedLineCount: 1,
    currentEvidence: [previousEvidence], approvalReadiness: oldReadback,
    onRefreshApprovalReadiness: () => { requests += 1; },
  });
  assert.match(panel.render(), /data-approval-blocked="false".*data-approval-status="current"/);

  panel.update({ approvalReadinessBusy: true });
  assert.match(panel.render(), /data-approval-blocked="true"/);
  panel.update({ approvalReadinessBusy: false });
  const cached = panel.render();
  assert.match(cached, /data-approval-blocked="true"/,
    "ending a request without a new service checked_at cannot restore the old approval");
  assert.doesNotMatch(cached, /data-approval-status="current"|Exact-action approval .* is current/);
  panel.update({ approvalReadiness: { ...oldReadback } });
  assert.match(panel.render(), /data-approval-blocked="true"/, "cloning the cached result is not a fresh GET");

  panel.update({ approvalReadinessError: "Exact approval readback unavailable." });
  assert.match(panel.render(), /data-approval-blocked="true"/);
  panel.update({ approvalReadinessError: "" });
  assert.match(panel.render(), /data-approval-blocked="true"/, "clearing an error cannot restore stale eligibility");

  panel.update({ approvalReadiness: { ...oldReadback, checked_at: new Date(now + 1_000).toISOString() } });
  assert.match(panel.render(), /data-approval-blocked="false".*data-approval-status="current"/);
  panel.update({ approvalReadiness: oldReadback });
  assert.match(panel.render(), /data-approval-blocked="true"/,
    "a previously cached older response cannot replace the newer exact readback");
  assert.equal(requests, 0, "rendering the review never calls an approval or provider endpoint");
});

test("changed source digest for the same assertion also fails currentness", () => {
  assert.equal(review.isPayPalDraftEvidenceCurrent(
    [previousEvidence],
    support,
    [{ ...previousEvidence, source_sha256: "c".repeat(64) }],
  ), false);
});

test("retracted assertion visibly stales its exact approval and blocks the old preview", () => {
  const markup = render([], staleApprovalAfterRetraction);

  assert.match(markup, /data-operation-id="operation-synthetic-draft-01"/);
  assert.match(markup, /data-evidence-current="false"/);
  assert.match(markup, /data-approval-blocked="true"/);
  assert.match(markup, /data-approval-status="stale"/);
  assert.match(markup, /Evidence for operation operation-synthetic-draft-01 is stale/);
  assert.match(markup, /Approval apr_d{32} is stale for operation operation-synthetic-draft-01/);
  assert.match(markup, /The source evidence or its qualification state changed after approval; this approval is stale\./);
  assert.match(markup, /cannot proceed to approval or execution/);
  assert.match(markup, /The synthetic delivery date is November 20, 2026\./);
  assert.match(markup, /contract-synthetic-v1\.txt/);
  assert.doesNotMatch(markup, /<button|<form/);
});

test("mismatched or write-enabled approval readback fails closed", () => {
  const wrongOperation = render([], {
    ...staleApprovalAfterRetraction,
    operation_id: "operation-synthetic-other",
  });
  assert.match(wrongOperation, /approval readback is malformed or belongs to a different operation/);
  assert.match(wrongOperation, /data-approval-blocked="true"/);
  assert.doesNotMatch(wrongOperation, /data-approval-status=/);

  const writeEnabled = render([], {
    ...staleApprovalAfterRetraction,
    provider_writes_enabled: true,
  });
  assert.match(writeEnabled, /approval readback is malformed or belongs to a different operation/);
  assert.match(writeEnabled, /data-approval-blocked="true"/);
  assert.doesNotMatch(writeEnabled, /data-approval-status=/);
});

test("saved operation readiness refresh is exposed only through an explicit read-only action", () => {
  const markup = renderWithApprovalRefresh([], undefined, "The exact owner approval could not be verified.");

  assert.match(markup, /Check saved approval status/);
  assert.match(markup, /The exact owner approval could not be verified\./);
  assert.match(markup, /Evidence for operation operation-synthetic-draft-01 is stale/);
  assert.doesNotMatch(markup, /<form/);
});

test("expired or aged exact approval readback cannot make an exact draft look approved", () => {
  const now = Date.now();
  const currentReadback = {
    operation_id: "operation-synthetic-draft-01", status: "current", current: true,
    owner_proof_verified: true, approval_id: `apr_${"e".repeat(32)}`,
    approved_at: new Date(now - 5 * 60_000).toISOString(),
    expires_at: new Date(now - 60_000).toISOString(),
    checked_at: new Date(now - 70_000).toISOString(),
    blockers: [], read_only: true, provider_writes_enabled: false,
  };
  const expired = renderWithApprovalRefresh([previousEvidence], currentReadback);
  assert.match(expired, /data-approval-blocked="true"/);
  assert.match(expired, /data-approval-status="expired"/);
  assert.match(expired, /recorded expiry.*Refresh exact approval status/i);
  assert.doesNotMatch(expired, /Exact-action approval .* is current/);

  const aged = renderWithApprovalRefresh([previousEvidence], {
    ...currentReadback,
    expires_at: new Date(now + 10 * 60_000).toISOString(),
    checked_at: new Date(now - 3 * 60_000).toISOString(),
  });
  assert.match(aged, /data-approval-blocked="true"/);
  assert.match(aged, /data-approval-status="unverified"/);
  assert.match(aged, /readback aged.*Refresh exact approval status/i);
  assert.doesNotMatch(aged, /Exact-action approval .* is current/);
});

test("mounted source A-B-A change cannot replay an old exact-approval readback", () => {
  const now = Date.now();
  const currentReadback = {
    operation_id: "operation-synthetic-draft-01", status: "current", current: true,
    owner_proof_verified: true, approval_id: `apr_${"e".repeat(32)}`,
    approved_at: new Date(now - 60_000).toISOString(),
    expires_at: new Date(now + 5 * 60_000).toISOString(),
    checked_at: new Date(now).toISOString(), blockers: [],
    read_only: true, provider_writes_enabled: false,
  };
  const props = {
    operationID: "operation-synthetic-draft-01", evidence: [previousEvidence],
    lineSupport: support, expectedLineCount: 1, currentEvidence: [previousEvidence],
    approvalReadiness: currentReadback, onRefreshApprovalReadiness: () => {},
  };
  const panel = interactiveReview(props);
  assert.match(panel.render(), /data-approval-blocked="false".*data-approval-status="current"/);

  props.currentEvidence = [{ ...previousEvidence, source_sha256: "b".repeat(64) }];
  assert.match(panel.render(), /data-evidence-current="false".*data-approval-blocked="true"/);

  // The visible source digest returns to A while the saved operation's old
  // readiness object is still held by the parent. It is not a fresh GET.
  props.currentEvidence = [previousEvidence];
  const replayed = panel.render();
  assert.match(replayed, /data-evidence-current="true".*data-approval-blocked="true"/);
  assert.doesNotMatch(replayed, /data-approval-status="current"|Exact-action approval .* is current/);
  assert.match(replayed, /Refresh saved approval status/);

  props.approvalReadiness = { ...currentReadback };
  assert.match(panel.render(), /data-approval-blocked="true"/,
    "cloning the old API result does not count as a newer service check");
  props.approvalReadiness = { ...currentReadback, checked_at: new Date(now + 1_000).toISOString() };
  assert.match(panel.render(), /data-approval-blocked="false".*data-approval-status="current"/);
});

test("unrelated current assertion does not invalidate this exact operation's approval display", () => {
  const now = Date.now();
  const props = {
    operationID: "operation-synthetic-draft-01", evidence: [previousEvidence],
    lineSupport: support, expectedLineCount: 1, currentEvidence: [previousEvidence],
    approvalReadiness: {
      operation_id: "operation-synthetic-draft-01", status: "current", current: true,
      owner_proof_verified: true, approval_id: `apr_${"e".repeat(32)}`,
      approved_at: new Date(now - 60_000).toISOString(),
      expires_at: new Date(now + 5 * 60_000).toISOString(),
      checked_at: new Date(now).toISOString(), blockers: [],
      read_only: true, provider_writes_enabled: false,
    },
  };
  const panel = interactiveReview(props);
  assert.match(panel.render(), /data-approval-blocked="false".*data-approval-status="current"/);
  props.currentEvidence = [previousEvidence, {
    ...previousEvidence, assertion_id: "assertion-unrelated-project-01",
    source_id: "source-unrelated-project", source_sha256: "f".repeat(64),
  }];
  assert.match(panel.render(), /data-approval-blocked="false".*data-approval-status="current"/);
});

test("open corrected-draft review stops displaying current approval at its recorded expiry", () => {
  const originalNow = Date.now;
  const originalSetTimeout = globalThis.setTimeout;
  const originalClearTimeout = globalThis.clearTimeout;
  let clock = Date.parse("2026-11-08T12:00:00Z");
  let timer;
  Date.now = () => clock;
  globalThis.setTimeout = (callback, delay) => { timer = { callback, delay }; return 1; };
  globalThis.clearTimeout = () => {};
  try {
    const correctedEvidence = {
      ...previousEvidence, assertion_id: "assertion-synthetic-corrected-v2", version: 2,
      source_id: "source-synthetic-contract-v2", source_name: "contract-synthetic-v2.txt",
      source_sha256: "b".repeat(64), quote: "The corrected synthetic delivery date is November 27, 2026.",
    };
    const correctedSupport = [{ ...support[0], evidence: [{
      assertion_id: correctedEvidence.assertion_id, value_marker_status: "markers_match",
    }] }];
    const correctedOperationID = "operation-synthetic-corrected-02";
    const panel = interactiveReview({
      operationID: correctedOperationID, evidence: [correctedEvidence],
      lineSupport: correctedSupport, expectedLineCount: 1, currentEvidence: [correctedEvidence],
      approvalReadiness: {
        operation_id: correctedOperationID, status: "current", current: true,
        owner_proof_verified: true, approval_id: `apr_${"e".repeat(32)}`,
        approved_at: new Date(clock - 60_000).toISOString(),
        expires_at: new Date(clock + 45_000).toISOString(),
        checked_at: new Date(clock).toISOString(),
        blockers: [], read_only: true, provider_writes_enabled: false,
      },
      onRefreshApprovalReadiness: () => {},
    });
    assert.match(panel.render(), /data-approval-blocked="false".*data-approval-status="current"/);
    panel.runEffect();
    assert.ok(timer?.delay >= 45_000 && timer.delay <= 45_100, "the current display must expire at the recorded deadline");
    clock += 45_001;
    timer.callback();
    const after = panel.render();
    assert.match(after, /data-approval-blocked="true"/);
    assert.match(after, /data-approval-status="expired"/);
    assert.match(after, /The corrected synthetic delivery date is November 27, 2026/);
    assert.doesNotMatch(after, /The synthetic delivery date is November 20, 2026/);
    assert.doesNotMatch(after, /Exact-action approval .* is current|<form|Dispatch|Send invoice|Record payment/);
  } finally {
    Date.now = originalNow;
    globalThis.setTimeout = originalSetTimeout;
    globalThis.clearTimeout = originalClearTimeout;
  }
});

test("rendered conflict review blocks the old reservation and guides a corrected draft to fresh approval", () => {
  const oldOperationID = `op_${"1".repeat(32)}`;
  const correctedOperationID = `op_${"2".repeat(32)}`;
  const now = Date.now();
  const checkedAt = new Date(now).toISOString();
  const currentApproval = {
    operation_id: oldOperationID, status: "current", current: true, owner_proof_verified: true,
    approval_id: `apr_${"3".repeat(32)}`,
    approved_at: new Date(now - 60_000).toISOString(), expires_at: new Date(now + 5 * 60_000).toISOString(),
    checked_at: checkedAt, blockers: [], read_only: true, provider_writes_enabled: false,
  };
  const renderStage = (operationID, evidence, supportRows, currentEvidence, readiness) => renderToStaticMarkup(
    React.createElement(review.PayPalDraftEvidenceReview, {
      operationID, evidence, lineSupport: supportRows, expectedLineCount: supportRows.length,
      currentEvidence, approvalReadiness: readiness,
    }));
  const before = renderStage(oldOperationID, [previousEvidence], support, [previousEvidence], currentApproval);
  assert.match(before, /data-evidence-current="true"/);
  assert.match(before, /data-approval-blocked="false"/);

  // Workbench filters an assertion in unresolved conflict out of currentEvidence.
  assert.equal(review.isPayPalDraftEvidenceCurrent([previousEvidence], support, []), false,
    "the same helper used by local reservation must deny the conflicted source");
  const conflict = renderStage(oldOperationID, [previousEvidence], support, [], {
    ...currentApproval, status: "stale", current: false,
    blockers: ["A source conflict opened after approval; this approval is stale."],
  });
  assert.match(conflict, /data-evidence-current="false"/);
  assert.match(conflict, /data-approval-blocked="true"/);
  assert.match(conflict, /A source conflict opened after approval/);
  assert.match(conflict, /Resolve the conflicting accepted assertions before building a corrected draft preview/);
  assert.doesNotMatch(conflict, /Exact-action approval .* is current/);

  const correctedEvidence = {
    ...previousEvidence, assertion_id: "assertion-synthetic-corrected-v2", version: 2,
    value: "2026-11-27", source_id: "source-synthetic-contract-v2",
    source_name: "contract-synthetic-v2.txt", source_sha256: "b".repeat(64),
    quote: "The corrected synthetic delivery date is November 27, 2026.",
  };
  const correctedSupport = [{ ...support[0], evidence: [{ assertion_id: correctedEvidence.assertion_id,
    value_marker_status: "markers_match" }] }];
  assert.equal(review.isPayPalDraftEvidenceCurrent([correctedEvidence], correctedSupport, [correctedEvidence]), true,
    "the corrected exact source can enter local review after conflict resolution");
  const corrected = renderStage(correctedOperationID, [correctedEvidence], correctedSupport, [correctedEvidence], {
    operation_id: correctedOperationID, status: "missing", current: false, owner_proof_verified: false,
    checked_at: checkedAt, blockers: ["No retained exact-action owner approval exists for this operation."],
    read_only: true, provider_writes_enabled: false,
  });
  assert.match(corrected, /data-evidence-current="true"/);
  assert.match(corrected, /data-approval-blocked="true"/);
  assert.match(corrected, /save this corrected draft for local review, then complete a fresh exact owner approval/);
  assert.match(corrected, /The corrected synthetic delivery date is November 27, 2026\./);
  assert.match(corrected, /source-synthetic-contract-v2/);
  assert.match(corrected, /contract-synthetic-v2\.txt/);
  assert.match(corrected, new RegExp(`SHA-256 ${"b".repeat(64)}`));
  assert.match(corrected, new RegExp(`Approval \\(none\\) is missing for operation ${correctedOperationID}`));
  assert.doesNotMatch(corrected, /apr_3{32}|source-synthetic-contract-v1|contract-synthetic-v1\.txt/);
  assert.doesNotMatch(corrected, /preview cannot proceed to approval/);
  assert.doesNotMatch(corrected, /The synthetic delivery date is November 20, 2026\./);
  assert.doesNotMatch(corrected, /<button|<form|Create draft|Send invoice|Record payment/);
});
