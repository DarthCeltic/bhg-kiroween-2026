import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panel;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panel = await vite.ssrLoadModule("/src/components/WatchRepositoryRegistryPanel.tsx");
});

after(async () => { await vite?.close(); });

const retention = "synthetic_repository_test_only_unqualified";
const operationID = `op_${"1".repeat(32)}`;
const accountReference = "acct-0123456789abcdef";
const baseline = {
  id: "src-synthetic-baseline", filename: "synthetic-baseline.txt", byte_length: 18,
  sha256: "a".repeat(64), created_at: "2026-11-07T10:00:00Z",
};
const changed = {
  id: "src-synthetic-changed", filename: "synthetic-changed.txt", byte_length: 19,
  sha256: "b".repeat(64), created_at: "2026-11-07T11:00:00Z",
};
const unchanged = {
  id: "src-synthetic-unchanged", filename: "synthetic-unchanged.txt", byte_length: 19,
  sha256: changed.sha256, created_at: "2026-11-07T12:00:00Z",
};

function version(source, number) {
  return {
    version_id: `version-synthetic-${number}`, number, source_id: source.id, sha256: source.sha256,
    byte_length: source.byte_length, imported_at: source.created_at,
    recorded_at: `2026-11-07T${String(12 + number).padStart(2, "0")}:00:00Z`,
  };
}

function impact(first, second, complete = true) {
  return {
    baseline_source_id: first.source_id, baseline_sha256: first.sha256,
    comparison_source_id: second.source_id, comparison_sha256: second.sha256,
    lineage_path: [first.source_id, second.source_id], complete,
    assertions: [{ assertion_id: "ast-synthetic", version: 1, source_id: first.source_id,
      source_sha256: first.sha256, path: [first.source_id], quote_status: "unique", potentially_affected: true }],
    operations: [{ operation_id: operationID, authorization_status: "approved", execution_status: "pending",
      evidence: [{ assertion_id: "ast-synthetic", version: 1, current_version: 1, current_version_match: true,
        current_source_match: true, source_id: first.source_id, source_sha256: first.sha256 }] }],
  };
}

function change(first, second, complete = true) {
  const classification = first.sha256 === second.sha256 ? "unchanged" : "changed";
  return {
    sequence: second.number, classification, baseline: first, comparison: second,
    ...(classification === "changed" ? { impact_references: impact(first, second, complete) } : {}),
    recorded_at: second.recorded_at,
  };
}

function watch(versions = [version(baseline, 1)], changes = [], overrides = {}) {
  return {
    id: "watch-synthetic-repository", label: "Synthetic agreement", state: "active",
    revision: versions.length, current_version: versions.length,
    last_classification: changes.at(-1)?.classification ?? "baseline",
    versions, changes, created_at: "2026-11-07T13:00:00Z",
    updated_at: versions.at(-1).recorded_at, retention,
    ...overrides,
  };
}

function changedWatch(complete = true) {
  const first = version(baseline, 1);
  const second = version(changed, 2);
  return watch([first, second], [change(first, second, complete)]);
}

function unchangedWatch() {
  const prior = changedWatch();
  const third = version(unchanged, 3);
  return watch([...prior.versions, third], [...prior.changes, change(prior.versions[1], third)]);
}

function reply(properties) {
  return { retention, source_text_included: false, provider_writes_enabled: false, ...properties };
}

function renderEntry(record, outcome = null, extra = {}) {
  return renderToStaticMarkup(React.createElement(panel.WatchRepositoryEntry, {
    watch: panel.parseWatchRepositoryRecord(record), sources: [baseline, changed, unchanged],
    selectedSourceID: changed.id, busy: false, available: true, confirmRevoke: false, outcome,
    onSelectSource() {}, onClassify() {}, onState() {}, onConfirmRevoke() {}, ...extra,
  }));
}

function findButton(tree, label) {
  if (Array.isArray(tree)) {
    for (const child of tree) {
      const found = findButton(child, label);
      if (found) return found;
    }
    return null;
  }
  if (!tree || typeof tree !== "object") return null;
  if (tree.type === "button" && tree.props.children === label) return tree;
  return findButton(tree.props?.children, label);
}

function mountImpactReview(props) {
  const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
  const hooks = [];
  let cursor = 0;
  let pendingEffects = [];
  const sameDeps = (left, right) => left && right && left.length === right.length &&
    left.every((value, index) => Object.is(value, right[index]));
  const dispatcher = {
    useState(initial) {
      const index = cursor++;
      if (!hooks[index]) hooks[index] = { value: typeof initial === "function" ? initial() : initial };
      return [hooks[index].value, (next) => {
        hooks[index].value = typeof next === "function" ? next(hooks[index].value) : next;
      }];
    },
    useEffect(effect, deps) {
      const index = cursor++;
      if (!hooks[index] || !sameDeps(hooks[index].deps, deps)) {
        pendingEffects.push(() => {
          hooks[index]?.cleanup?.();
          hooks[index] = { deps, cleanup: effect() };
        });
      }
    },
  };
  return {
    render() {
      cursor = 0;
      pendingEffects = [];
      const previous = internals.H;
      let tree;
      try { internals.H = dispatcher; tree = panel.WatchRepositoryImpactReview(props); }
      finally { internals.H = previous; }
      for (const effect of pendingEffects) effect();
      return tree;
    },
    close() { for (const hook of hooks) hook?.cleanup?.(); },
  };
}

test("first render identifies the unqualified repository and keeps controls closed", () => {
  const html = renderToStaticMarkup(React.createElement(panel.WatchRepositoryRegistryPanel, {
    sources: [baseline],
  }));
  assert.match(html, /F19 - REPOSITORY CONTRACT/);
  assert.match(html, /synthetic repository contract, not qualified durable Watch storage/);
  assert.match(html, /route stays unavailable until the owner store passes F13 qualification/);
  assert.match(html, /Pin baseline version/);
  assert.match(html, /Checking Watch repository qualification/);
  assert.match(html, /type="submit" disabled=""/);
  assert.doesNotMatch(html, /SYNTHETIC PRIVATE BODY/);
});

test("qualified empty GET accepts Go's omitted watches field before baseline registration", async () => {
  const calls = [];
  const empty = await panel.loadWatchRepositoryRecords(async (path) => {
    calls.push(path);
    return reply({});
  });
  assert.deepEqual(empty, []);
  assert.deepEqual(calls, ["/api/v1/watch/repository-registry"]);
  await assert.rejects(panel.loadWatchRepositoryRecords(async () => reply({ watches: null })), /invalid repository list/);
});

test("manual Watch readiness renders the exact retained blocker and rejects stale or invented grants", async () => {
  const retained = panel.parseWatchRepositoryRecord(changedWatch());
  const current = retained.versions.at(-1);
  const exact = {
    watch_id: retained.id, revision: retained.revision, watch_state: retained.state,
    source_id: current.source_id, source_sha256: current.sha256, source_byte_length: current.byte_length,
    source_status: "durable_exact_source_unverified", grant_status: "service_grant_verifier_unavailable",
    grant_scope: "watch.imported_snapshot.read", grant_purpose: "watch.source.classify",
    run_once_enabled: false, read_only: true, source_text_included: false, wake_queued: false,
    provider_writes_enabled: false,
  };
  const requests = [];
  const result = await panel.readWatchRepositoryRunOnceReadiness(retained, async (path, init) => {
    requests.push([path, init?.method]);
    return exact;
  });
  assert.deepEqual(requests, [[`/api/v1/watch/repository-registry/${retained.id}/run-once-readiness`, "GET"]]);
  const entryHTML = renderEntry(changedWatch());
  assert.match(entryHTML, /Check exact source-read blocker/);
  assert.doesNotMatch(entryHTML, /Start run|Queue wake|Fetch source/);
  const statusHTML = renderToStaticMarkup(React.createElement(panel.WatchRepositoryRunOnceReadinessStatus, { status: result }));
  assert.match(statusHTML, /Watch source read and wake blocked/);
  assert.match(statusHTML, new RegExp(retained.id));
  assert.match(statusHTML, new RegExp(current.source_id));
  assert.match(statusHTML, new RegExp(current.sha256.slice(0, 12)));
  assert.match(statusHTML, /Exact durable source availability is unverified/);
  assert.match(statusHTML, /service-owned source-read grant verifier is unavailable/);
  assert.match(statusHTML, /watch\.imported_snapshot\.read/);
  assert.match(statusHTML, /No source read, wake, or provider action was requested/);
  assert.doesNotMatch(statusHTML, /SYNTHETIC PRIVATE BODY|synthetic-changed\.txt|<button|Dispatch|Create draft|Send invoice/);

  const cases = [
    { ...exact, revision: exact.revision + 1 },
    { ...exact, source_sha256: "f".repeat(64) },
    { ...exact, source_byte_length: exact.source_byte_length + 1 },
    { ...exact, watch_state: "paused" },
    { ...exact, grant_status: "verified" },
    { ...exact, run_once_enabled: true },
    { ...exact, private_quote: "SYNTHETIC PRIVATE BODY" },
  ];
  const { source_id: _omitted, ...missingSource } = exact;
  cases.push(missingSource);
  for (const reply of cases) {
    await assert.rejects(panel.readWatchRepositoryRunOnceReadiness(retained, async (path, init) => {
      requests.push([path, init?.method]);
      return reply;
    }), /did not match this exact Watch revision/);
  }
  assert.ok(requests.every(([, method]) => method === "GET"));
});

test("exact baseline registration and replay are distinguished without source text", async () => {
  const calls = [];
  const request = async (path, init) => {
    calls.push({ path, init });
    return reply({ watch: watch(), created: true });
  };
  const result = await panel.registerWatchRepositorySource("Synthetic agreement", baseline, () => [baseline], request);
  assert.equal(result.outcome.kind, "baseline");
  assert.equal(result.watch.versions[0].sha256, baseline.sha256);
  assert.equal(calls[0].path, "/api/v1/watch/repository-registry");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    label: "Synthetic agreement", source_id: baseline.id, expected_sha256: baseline.sha256,
  });
  assert.match(panel.watchRepositoryOutcomeText(result.outcome), /Baseline version pinned/);
  assert.doesNotMatch(JSON.stringify(result), /SYNTHETIC PRIVATE BODY/);

  const replay = await panel.registerWatchRepositorySource("Synthetic agreement", baseline, () => [baseline],
    async () => reply({ watch: watch() }));
  assert.equal(replay.outcome.kind, "replay", "omitted created=false must not claim a new baseline");
  assert.match(panel.watchRepositoryOutcomeText(replay.outcome), /no second version or change/);
});

test("changed and unchanged exact versions render distinct results with pinned digests", async () => {
  const initial = panel.parseWatchRepositoryRecord(watch());
  const calls = [];
  const classified = await panel.classifyWatchRepositorySource(initial, changed, () => [baseline, changed], async (path, init) => {
    calls.push({ path, init });
    return reply({ watch: changedWatch(), version_added: true });
  });
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    expected_revision: 1, source_id: changed.id, expected_sha256: changed.sha256,
  });
  assert.equal(calls[0].path, "/api/v1/watch/repository-registry/watch-synthetic-repository/classify");
  assert.equal(classified.outcome.kind, "changed");
  const changedHTML = renderEntry(changedWatch(), classified.outcome);
  assert.match(changedHTML, /Digest changed; impact references bounded/);
  assert.match(changedHTML, new RegExp(changed.sha256));
  assert.match(changedHTML, /1 assertion and 1 operation references retained/);
  assert.match(changedHTML, /semantic decision/);
  assert.match(changedHTML, new RegExp(operationID));
  assert.match(changedHTML, /Read current exact approval status/);
  assert.match(changedHTML, /A change observation alone does not stale or revoke approval/);
  assert.match(changedHTML, /source matched/);
  assert.doesNotMatch(changedHTML, /SYNTHETIC PRIVATE BODY/);

  const sameDigest = await panel.classifyWatchRepositorySource(classified.watch, unchanged,
    () => [baseline, changed, unchanged], async () => reply({ watch: unchangedWatch(), version_added: true }));
  assert.equal(sameDigest.outcome.kind, "unchanged");
  const unchangedHTML = renderEntry(unchangedWatch(), sameDigest.outcome);
  assert.match(unchangedHTML, /Digest unchanged/);
  assert.match(unchangedHTML, /No changed-source impact read was needed/);
});

test("reopened changed-pair references hand off to GET-only exact approval readback", async () => {
  const restored = panel.parseWatchRepositoryRecord(changedWatch());
  assert.equal(restored.changes[0].impact.operations[0].operation_id, operationID);
  const calls = [];
  const now = new Date();
  const fetcher = async (path, init) => {
    calls.push({ path, init });
    return Response.json({
      operation_id: operationID, account_reference: accountReference,
      status: "current", current: true, owner_proof_verified: true,
      approval_id: `apr_${"2".repeat(32)}`,
      approved_at: new Date(now.getTime() - 60_000).toISOString(),
      expires_at: new Date(now.getTime() + 60_000).toISOString(),
      checked_at: now.toISOString(), blockers: [], read_only: true, provider_writes_enabled: false,
    });
  };
  const provisional = await panel.readWatchRepositoryApproval(restored, operationID, fetcher);
  assert.equal(provisional.status, "current", "source change alone cannot stale an exact approval");
  const currentHTML = renderToStaticMarkup(React.createElement(panel.WatchRepositoryApprovalReadback, {
    operation: restored.changes[0].impact.operations[0], record: provisional,
  }));
  assert.match(currentHTML, /Ledger readback: current/);
  assert.match(currentHTML, /separate owner review/);
  assert.doesNotMatch(currentHTML, /Dispatch|Create draft|Send invoice/);
  assert.deepEqual(calls, [{
    path: `/api/v1/execution/operations/${operationID}/approval-readiness`,
    init: { method: "GET", credentials: "same-origin", cache: "no-store" },
  }]);
  const missingAccountCalls = [];
  await assert.rejects(panel.readWatchRepositoryApproval(restored, operationID, async (path, init) => {
    missingAccountCalls.push({ path, init });
    return Response.json({
      operation_id: operationID, status: "current", current: true, owner_proof_verified: true,
      approval_id: `apr_${"2".repeat(32)}`,
      approved_at: new Date(now.getTime() - 60_000).toISOString(),
      expires_at: new Date(now.getTime() + 60_000).toISOString(),
      checked_at: now.toISOString(), blockers: [], read_only: true, provider_writes_enabled: false,
    });
  }), /malformed, mismatched/);
  assert.deepEqual(missingAccountCalls, [{
    path: `/api/v1/execution/operations/${operationID}/approval-readiness`,
    init: { method: "GET", credentials: "same-origin", cache: "no-store" },
  }]);
  const acceptedAmendment = await panel.readWatchRepositoryApproval(restored, operationID, async (path, init) => {
    calls.push({ path, init });
    return Response.json({
      operation_id: operationID, account_reference: accountReference,
      status: "stale", current: false, owner_proof_verified: true,
      checked_at: new Date().toISOString(),
      blockers: ["Approved source evidence was superseded; this approval is stale."],
      read_only: true, provider_writes_enabled: false,
    });
  });
  assert.equal(acceptedAmendment.status, "stale");
  assert.equal(acceptedAmendment.current, false);
  const staleHTML = renderToStaticMarkup(React.createElement(panel.WatchRepositoryApprovalReadback, {
    operation: restored.changes[0].impact.operations[0], record: acceptedAmendment,
  }));
  assert.match(staleHTML, /Ledger readback: stale/);
  assert.match(staleHTML, /fresh exact owner review and approval/);
  assert.match(staleHTML, /Approved source evidence was superseded/);
  assert.doesNotMatch(staleHTML, /Dispatch|Create draft|Send invoice/);
  assert.equal(calls.length, 2);
  assert.ok(calls.every((call) => call.init.method === "GET"));
  let deniedCalls = 0;
  await assert.rejects(panel.readWatchRepositoryApproval(restored, `op_${"3".repeat(32)}`, async () => {
    deniedCalls++; throw new Error("must not reach ledger");
  }), /absent from the exact retained Watch change/);
  assert.equal(deniedCalls, 0);
});

test("open repository impact review cannot keep an aged exact approval readback current", async () => {
  const restored = panel.parseWatchRepositoryRecord(changedWatch());
  const now = Date.now();
  const calls = [];
  const record = await panel.readWatchRepositoryApproval(restored, operationID, async (path, init) => {
    calls.push([path, init.method]);
    return Response.json({
      operation_id: operationID, account_reference: accountReference,
      status: "current", current: true, owner_proof_verified: true,
      approval_id: `apr_${"2".repeat(32)}`,
      approved_at: new Date(now - 60_000).toISOString(),
      expires_at: new Date(now + 5 * 60_000).toISOString(),
      checked_at: new Date(now).toISOString(), blockers: [],
      read_only: true, provider_writes_enabled: false,
    });
  });
  const operation = restored.changes[0].impact.operations[0];
  const before = renderToStaticMarkup(React.createElement(panel.WatchRepositoryApprovalReadback, {
    operation, record, now: now + 60_000,
  }));
  assert.match(before, /Ledger readback: current/);
  const aged = renderToStaticMarkup(React.createElement(panel.WatchRepositoryApprovalReadback, {
    operation, record, now: now + 120_001,
  }));
  assert.match(aged, /Ledger readback: stale/);
  assert.match(aged, /Refresh.*exact.*approval/i);
  assert.doesNotMatch(aged, /Ledger readback: current|still reports this exact approval current/);
  assert.deepEqual(calls, [[`/api/v1/execution/operations/${operationID}/approval-readiness`, "GET"]]);
  assert.doesNotMatch(aged, /<button|Dispatch|Create draft|Send invoice|Record payment/);
});

test("mounted repository approval readback visibly expires without another request", async () => {
  const originalNow = Date.now;
  const originalSetTimeout = globalThis.setTimeout;
  const originalClearTimeout = globalThis.clearTimeout;
  const clockStart = originalNow();
  let clock = clockStart;
  let timer;
  const calls = [];
  Date.now = () => clock;
  globalThis.setTimeout = (callback, delay) => { timer = { callback, delay }; return 1; };
  globalThis.clearTimeout = () => {};
  const restored = panel.parseWatchRepositoryRecord(changedWatch());
  const mounted = mountImpactReview({
    watch: restored,
    fetcher: async (path, init) => {
      calls.push([path, init.method]);
      return Response.json({
        operation_id: operationID, account_reference: accountReference,
        status: "current", current: true, owner_proof_verified: true,
        approval_id: `apr_${"2".repeat(32)}`,
        approved_at: new Date(clockStart - 60_000).toISOString(),
        expires_at: new Date(clockStart + 5 * 60_000).toISOString(),
        checked_at: new Date(clockStart).toISOString(), blockers: [],
        read_only: true, provider_writes_enabled: false,
      });
    },
  });
  try {
    const button = findButton(mounted.render(), "Read current exact approval status");
    assert.ok(button);
    button.props.onClick();
    await new Promise((resolve) => setImmediate(resolve));
    assert.match(renderToStaticMarkup(mounted.render()), /Ledger readback: current/);
    assert.ok(timer?.delay >= 120_000 && timer.delay <= 120_100);
    clock += 120_001;
    timer.callback();
    const aged = renderToStaticMarkup(mounted.render());
    assert.match(aged, /Ledger readback: stale/);
    assert.doesNotMatch(aged, /Ledger readback: current|still reports this exact approval current/);
    assert.deepEqual(calls, [[`/api/v1/execution/operations/${operationID}/approval-readiness`, "GET"]]);
    assert.doesNotMatch(aged, /Dispatch|Create draft|Send invoice|Record payment/);
  } finally {
    mounted.close();
    Date.now = originalNow;
    globalThis.setTimeout = originalSetTimeout;
    globalThis.clearTimeout = originalClearTimeout;
  }
});

test("retained amended operation refuses a contradictory current approval readback", async () => {
  const amended = changedWatch();
  amended.changes[0].impact_references.operations[0].authorization_status = "revoked";
  amended.changes[0].impact_references.operations[0].execution_status = "blocked";
  const restored = panel.parseWatchRepositoryRecord(amended);
  const now = new Date();
  const calls = [];
  const record = await panel.readWatchRepositoryApproval(restored, operationID, async (path, init) => {
    calls.push([path, init.method]);
    return Response.json({
      operation_id: operationID, account_reference: accountReference,
      status: "current", current: true, owner_proof_verified: true,
      approval_id: `apr_${"2".repeat(32)}`,
      approved_at: new Date(now.getTime() - 60_000).toISOString(),
      expires_at: new Date(now.getTime() + 60_000).toISOString(),
      checked_at: now.toISOString(), blockers: [], read_only: true, provider_writes_enabled: false,
    });
  });
  const html = renderToStaticMarkup(React.createElement(panel.WatchRepositoryApprovalReadback, {
    operation: restored.changes[0].impact.operations[0], record,
  }));
  assert.match(html, /operation activity and approval readback disagree/);
  assert.match(html, /No approval authority was inferred/);
  assert.doesNotMatch(html, /Ledger readback: current|ledger still reports this exact approval current/i);
  assert.deepEqual(calls, [[`/api/v1/execution/operations/${operationID}/approval-readiness`, "GET"]]);
  assert.doesNotMatch(html, /<button|Dispatch|Create draft|Send invoice/);

  const stale = { ...record, status: "stale", current: false,
    blockers: ["Approved source evidence was superseded; this approval is stale."] };
  const staleHTML = renderToStaticMarkup(React.createElement(panel.WatchRepositoryApprovalReadback, {
    operation: restored.changes[0].impact.operations[0], record: stale,
  }));
  assert.match(staleHTML, /Ledger readback: stale/);
  assert.match(staleHTML, /A corrected operation needs its own fresh exact owner review and approval/);
  assert.doesNotMatch(staleHTML, /<button|Dispatch|Create draft|Send invoice/);
});

test("malformed, duplicate, or pair-unrelated persisted impact references fail closed", () => {
  const duplicate = changedWatch();
  duplicate.changes[0].impact_references.operations.push(structuredClone(duplicate.changes[0].impact_references.operations[0]));
  assert.throws(() => panel.parseWatchRepositoryRecord(duplicate), /outside the exact source pair/);
  const unrelated = changedWatch();
  unrelated.changes[0].impact_references.assertions[0].source_id = "src-unrelated";
  assert.throws(() => panel.parseWatchRepositoryRecord(unrelated), /outside the exact source pair/);
  const mismatched = changedWatch();
  mismatched.changes[0].impact_references.operations[0].evidence[0].current_source_match = false;
  assert.throws(() => panel.parseWatchRepositoryRecord(mismatched), /outside the exact source pair/);
  const quote = changedWatch();
  quote.changes[0].impact_references.assertions[0].private_quote = "SYNTHETIC PRIVATE BODY";
  assert.throws(() => panel.parseWatchRepositoryRecord(quote), /outside the exact source pair/);
});

test("incomplete changed-source impact renders unassessable without a complete-result claim", async () => {
  const classified = await panel.classifyWatchRepositorySource(panel.parseWatchRepositoryRecord(watch()), changed,
    () => [baseline, changed], async () => reply({ watch: changedWatch(false), version_added: true }));
  assert.equal(classified.outcome.kind, "unassessable");
  const html = renderEntry(changedWatch(false), classified.outcome);
  assert.match(html, /Digest changed; impact unassessable/);
  assert.match(html, /Omitted items may be affected/);
  assert.doesNotMatch(html, /impact references bounded/);
  assert.doesNotMatch(html, /SYNTHETIC PRIVATE BODY/);
});

test("Go empty slices remain valid zero-reference review results", async () => {
  const baselineRecord = watch();
  baselineRecord.changes = null;
  assert.equal(panel.parseWatchRepositoryRecord(baselineRecord).changes.length, 0);
  const emptyImpact = changedWatch();
  emptyImpact.changes[0].impact_references.assertions = null;
  emptyImpact.changes[0].impact_references.operations = null;
  const classified = await panel.classifyWatchRepositorySource(panel.parseWatchRepositoryRecord(watch()), changed,
    () => [baseline, changed], async () => reply({ watch: emptyImpact, version_added: true }));
  assert.equal(classified.outcome.kind, "changed");
  const html = renderEntry(emptyImpact, classified.outcome);
  assert.match(html, /0 assertion and 0 operation references retained/);
});

test("exact version replay creates no second change and reports replay", async () => {
  const prior = panel.parseWatchRepositoryRecord(changedWatch());
  const replay = await panel.classifyWatchRepositorySource(prior, changed, () => [baseline, changed],
    async () => reply({ watch: changedWatch() }));
  assert.equal(replay.outcome.kind, "replay");
  assert.equal(replay.watch.current_version, 2);
  assert.equal(replay.watch.changes.length, 1);
  assert.match(renderEntry(changedWatch(), replay.outcome), /Replay created no second version or change/);
  await assert.rejects(panel.classifyWatchRepositorySource(prior, unchanged, () => [baseline, changed, unchanged],
    async () => reply({ watch: changedWatch() })), /replay without a matching recorded version/);
});

test("replay reply cannot hide a newer Watch impact or state revision", async (t) => {
  const prior = panel.parseWatchRepositoryRecord(changedWatch());
  const newSource = { ...unchanged, sha256: "c".repeat(64) };
  const newVersion = version(newSource, 3);
  const newerImpact = watch([...changedWatch().versions, newVersion],
    [...changedWatch().changes, change(changedWatch().versions[1], newVersion)]);
  const paused = watch(changedWatch().versions, changedWatch().changes, { state: "paused", revision: 3 });
  for (const [name, returned] of [
    ["new version and impact", newerImpact],
    ["paused intake revision", paused],
  ]) {
    await t.test(name, async () => {
      const requests = [];
      let failure;
      try {
        await panel.classifyWatchRepositorySource(prior, changed, () => [baseline, changed], async (path, init) => {
          requests.push([path, init.method]);
          return reply({ watch: returned }); // Go omits version_added=false.
        });
      } catch (cause) { failure = cause; }
      assert.match(failure?.message ?? "", /replay changed the retained revision or impact/);
      const html = renderToStaticMarkup(React.createElement(panel.WatchRepositoryStatus, {
        outcome: null, error: failure.message,
      }));
      assert.match(html, /Review unassessable/);
      assert.doesNotMatch(html, /Replay created no second version or change|Digest changed; impact references bounded/);
      assert.deepEqual(requests, [["/api/v1/watch/repository-registry/watch-synthetic-repository/classify", "POST"]]);
      assert.doesNotMatch(html, /SYNTHETIC PRIVATE BODY|Dispatch|Create draft|Send invoice/);
    });
  }
});

test("pause, resume, and revoke pin exact revisions and deny source reads while closed", async () => {
  const prior = panel.parseWatchRepositoryRecord(changedWatch());
  const states = [];
  const paused = await panel.setWatchRepositoryState(prior, "paused", async (path, init) => {
    states.push({ path, body: JSON.parse(init.body) });
    return reply({ watch: watch(changedWatch().versions, changedWatch().changes, { state: "paused", revision: 3 }) });
  });
  assert.equal(paused.outcome.kind, "paused");
  assert.equal(states[0].path, "/api/v1/watch/repository-registry/watch-synthetic-repository/state");
  assert.deepEqual(states[0].body, { expected_revision: 2, state: "paused" });
  const pausedHTML = renderEntry(watch(changedWatch().versions, changedWatch().changes, { state: "paused", revision: 3 }));
  assert.doesNotMatch(pausedHTML, /Classify exact imported version/);
  assert.match(pausedHTML, /Resume intake/);
  let reads = 0;
  await assert.rejects(panel.classifyWatchRepositorySource(paused.watch, unchanged, () => [baseline, changed, unchanged],
    async () => { reads++; return reply({ watch: unchangedWatch(), version_added: true }); }), /not active/);
  assert.equal(reads, 0);

  const resumed = await panel.setWatchRepositoryState(paused.watch, "active", async () =>
    reply({ watch: watch(changedWatch().versions, changedWatch().changes, { state: "active", revision: 4 }) }));
  assert.equal(resumed.outcome.kind, "active");
  const revoked = await panel.setWatchRepositoryState(resumed.watch, "revoked", async () =>
    reply({ watch: watch(changedWatch().versions, changedWatch().changes, { state: "revoked", revision: 5 }) }));
  assert.equal(revoked.outcome.kind, "revoked");
  const revokedHTML = renderEntry(watch(changedWatch().versions, changedWatch().changes, { state: "revoked", revision: 5 }));
  assert.match(revokedHTML, /future intake is permanently closed/);
  assert.doesNotMatch(revokedHTML, /Classify exact imported version|Resume intake|Revoke intake/);
  await assert.rejects(panel.classifyWatchRepositorySource(revoked.watch, unchanged, () => [baseline, changed, unchanged],
    async () => { reads++; return reply({ watch: unchangedWatch(), version_added: true }); }), /not active/);
  assert.equal(reads, 0);
});

test("unqualified, changed, and malformed replies fail closed without accepting classification", async () => {
  await assert.rejects(panel.loadWatchRepositoryRecords(async () => reply({ watches: [] , retention: "process_session_only" })), /qualification or redaction/);
  await assert.rejects(panel.loadWatchRepositoryRecords(async () => reply({ watches: [], source_text_included: true })), /qualification or redaction/);
  await assert.rejects(panel.loadWatchRepositoryRecords(async () => reply({ watches: [], provider_writes_enabled: true })), /qualification or redaction/);
  const prior = panel.parseWatchRepositoryRecord(watch());
  const wrongBaseline = watch();
  wrongBaseline.versions[0].byte_length++;
  await assert.rejects(panel.registerWatchRepositorySource("Synthetic agreement", baseline, () => [baseline], async () =>
    reply({ watch: wrongBaseline, created: true })), /baseline did not match/);
  let currentSources = [baseline];
  await assert.rejects(panel.registerWatchRepositorySource("Synthetic agreement", baseline, () => currentSources, async () => {
    currentSources = [{ ...baseline, sha256: "c".repeat(64) }];
    return reply({ watch: watch(), created: true });
  }), /baseline did not match/);
  const wrongLength = changedWatch();
  wrongLength.versions[1].byte_length++;
  wrongLength.changes[0].comparison.byte_length++;
  await assert.rejects(panel.classifyWatchRepositorySource(prior, changed, () => [baseline, changed], async () =>
    reply({ watch: wrongLength, version_added: true })), /version changed during classification/);
  await assert.rejects(panel.classifyWatchRepositorySource(prior, changed, () => [baseline, changed], async () =>
    reply({ watch: watch(changedWatch().versions, changedWatch().changes, { revision: 4 }), version_added: true })), /version changed during classification/);
  await assert.rejects(panel.classifyWatchRepositorySource(prior, changed, () => [baseline, changed], async () =>
    reply({ watch: changedWatch(), version_added: true, provider_invoice_id: "SYNTHETIC PRIVATE BODY" })), /qualification or redaction/);
  const leakedQuote = changedWatch();
  leakedQuote.changes[0].impact_references.assertions[0].private_quote = "SYNTHETIC PRIVATE BODY";
  await assert.rejects(panel.classifyWatchRepositorySource(prior, changed, () => [baseline, changed], async () =>
    reply({ watch: leakedQuote, version_added: true })), /impact references outside the exact source pair/);
  await assert.rejects(panel.classifyWatchRepositorySource(prior, changed, () => [baseline, changed], async () =>
    reply({ watch: changedWatch(false), version_added: true, retention: "process_session_only" })), /qualification or redaction/);
  await assert.rejects(panel.classifyWatchRepositorySource(prior, changed, () => [baseline, changed], async () =>
    reply({ watch: watch(), version_added: false })), /replay without a matching recorded version/);
  await assert.rejects(panel.classifyWatchRepositorySource(prior, changed, () => [baseline, changed], async () => {
    throw new Error("the exact source, impact, or revision changed");
  }), /revision changed/);
  const html = renderToStaticMarkup(React.createElement(panel.WatchRepositoryStatus, {
    outcome: null, error: "The exact source, impact, or revision changed.",
  }));
  assert.match(html, /Review unassessable/);
  assert.match(html, /No version or state change was confirmed/);
  assert.doesNotMatch(html, /Digest changed; impact references bounded/);
});
