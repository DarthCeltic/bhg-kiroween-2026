import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panelModule;
let approvalPanel;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/src/components/WatchSessionRegistryPanel.tsx");
  approvalPanel = await vite.ssrLoadModule("/src/components/WatchStaleApprovalImpactPanel.tsx");
});

after(async () => { await vite?.close(); });

function renderAtTime(now, element) {
  const originalNow = Date.now;
  Date.now = () => now;
  try { return renderToStaticMarkup(element); }
  finally { Date.now = originalNow; }
}

test("first render explains the session-only, imported-snapshot boundary", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.WatchSessionRegistryPanel, {
    sources: [{ id: "src-synthetic-1", filename: "synthetic-agreement.txt", byte_length: 42, sha256: "a".repeat(64), created_at: "2026-11-04T12:00:00Z" }],
    onReviewVersions: () => {},
  }));
  assert.match(html, /F19 · MANUAL SNAPSHOT REGISTRY/);
  assert.match(html, /already imported into this BHG session/);
  assert.match(html, /does not fetch a URL, run on a schedule, or inspect document meaning/);
  assert.match(html, /synthetic-agreement\.txt · a{12}/);
  assert.match(html, /Register imported snapshot/);
  assert.match(html, /Loading this session’s Watch entries…/);
  const mojibakeMarkers = ["\u00c2\u00b7", "\u00e2\u20ac\u00a6", "\u00e2\u20ac\u2122"];
  assert.doesNotMatch(html, new RegExp(mojibakeMarkers.join("|")));
});

test("Watch panel status makes queued wake count and no-execution boundary visible", () => {
  const queued = renderToStaticMarkup(React.createElement(panelModule.WatchWakeQueueStatus, { status: "queued", queuedWakeCount: 2 }));
  assert.match(queued, /2 exact-change wake requests queued/);
  assert.match(queued, /This does not start an agent/);
  assert.match(queued, /role="status"/);

  const noSubscribers = renderToStaticMarkup(React.createElement(panelModule.WatchWakeQueueStatus, { status: "no_subscribers", queuedWakeCount: 0 }));
  assert.match(noSubscribers, /No profile is opted into watch\.source\.changed/);
  assert.match(noSubscribers, /no wake was created/);
});
test("source list shows exact digests but never renders imported source text", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.WatchSessionRegistryPanel, {
    sources: [{ id: "src-synthetic-1", filename: "synthetic-agreement.txt", byte_length: 42, sha256: "a".repeat(64), created_at: "2026-11-04T12:00:00Z" }],
    onReviewVersions: () => {},
  }));
  assert.match(html, /synthetic-agreement\.txt/);
  assert.match(html, /aaaaaaaaaaaa/);
  assert.doesNotMatch(html, /private source contents/);
});

test("session Watch reports baseline and version replay without claiming new work", () => {
  const { watch, sources } = recordedPairFixture();
  const baseline = { ...watch, revision: 1, current_version: 1, last_classification: "baseline", versions: [watch.versions[0]] };
  assert.match(panelModule.watchRegistrationNotice({ retention: "process_session_only", watch: baseline, created: true }, sources[0]), /Registered synthetic-baseline/);
  assert.match(panelModule.watchRegistrationNotice({ retention: "process_session_only", watch: baseline }, sources[0]), /already registered\. No second Watch entry or version/);
  assert.match(panelModule.watchVersionNotice({ retention: "process_session_only", watch, version_added: true }, baseline, sources[1]), /recorded as digest changed/);
  assert.match(panelModule.watchVersionNotice({ retention: "process_session_only", watch: baseline }, baseline, sources[0]), /already recorded\. No second version or change/);
  assert.throws(() => panelModule.watchVersionNotice({ retention: "process_session_only", watch: baseline, version_added: true }, baseline, sources[0]), /version changed during classification/);
  assert.throws(() => panelModule.watchVersionNotice({ retention: "process_session_only", watch: { ...watch, last_classification: "baseline" }, version_added: true }, baseline, sources[1]), /classification did not match/);
  assert.throws(() => panelModule.watchRegistrationNotice({ retention: "process_session_only", watch: baseline, created: "true" }, sources[0]), /registration did not match/);
  assert.equal(panelModule.watchClassificationLabel("unassessable"), "Classification unavailable");
});

test("Watch registration and changed-version success require an exact session GET readback", async () => {
  const { watch } = recordedPairFixture();
  const baseline = { ...watch, revision: 1, current_version: 1, last_classification: "baseline", versions: [watch.versions[0]] };
  const calls = [];
  const read = async (path) => {
    calls.push(path);
    return { retention: "process_session_only", watches: [watch] };
  };
  assert.deepEqual(await panelModule.loadConfirmedWatchRegistryReadback(watch, read), [watch]);
  assert.deepEqual(calls, ["/api/v1/watch/session-sources"]);
  assert.deepEqual(await panelModule.loadConfirmedWatchRegistryReadback(baseline, async () => ({
    retention: "process_session_only", watches: [baseline],
  })), [baseline]);

  for (const [label, saved] of [
    ["missing write", []],
    ["duplicate Watch ID", [watch, watch]],
    ["old revision", [baseline]],
    ["substituted source", [{ ...watch, versions: [watch.versions[0], { ...watch.versions[1], source_id: "src-other" }] }]],
    ["substituted digest", [{ ...watch, versions: [watch.versions[0], { ...watch.versions[1], sha256: "c".repeat(64) }] }]],
    ["paused after mutation", [{ ...watch, state: "paused" }]],
  ]) {
    await assert.rejects(panelModule.loadConfirmedWatchRegistryReadback(watch, async () => ({
      retention: "process_session_only", watches: saved,
    })), /readback no longer matches/, label);
  }
  await assert.rejects(panelModule.loadConfirmedWatchRegistryReadback(watch, async () => {
    throw new Error("session unavailable");
  }), /session unavailable/);
  await assert.rejects(panelModule.loadConfirmedWatchRegistryReadback(watch, async () => ({
    retention: "durable", watches: [watch],
  })), /readback is unavailable/);
  const malformed = { ...watch, versions: [watch.versions[0], { ...watch.versions[1], number: 7 }] };
  await assert.rejects(panelModule.loadConfirmedWatchRegistryReadback(malformed, async () => ({
    retention: "process_session_only", watches: [malformed],
  })), /readback no longer matches/);
});

test("Watch wake and intake action readback binds the selected version, transition, and queue status", async () => {
  const { watch } = recordedPairFixture();
  const pending = { ...watch, wake_status: "pending_retry" };
  const queued = { ...pending, wake_status: "queued", queued_wake_count: 1 };
  const paused = { ...pending, state: "paused", revision: 3, wake_status: "paused" };
  const revoked = { ...pending, state: "revoked", revision: 3, wake_status: "revoked" };
  const read = (saved) => async (path) => {
    assert.equal(path, "/api/v1/watch/session-sources");
    return { retention: "process_session_only", watches: saved };
  };

  assert.deepEqual(await panelModule.loadConfirmedWatchActionReadback(pending, queued, { kind: "wake" }, read([queued])), [queued]);
  assert.deepEqual(await panelModule.loadConfirmedWatchActionReadback(pending, paused, { kind: "state", state: "paused" }, read([paused])), [paused]);
  assert.deepEqual(await panelModule.loadConfirmedWatchActionReadback(pending, revoked, { kind: "state", state: "revoked" }, read([revoked])), [revoked]);
  for (const [name, recorded, action, saved] of [
    ["missing queue", queued, { kind: "wake" }, []],
    ["duplicate queue", queued, { kind: "wake" }, [queued, queued]],
    ["stale queue count", queued, { kind: "wake" }, [{ ...queued, queued_wake_count: 0 }]],
    ["stale queue status", queued, { kind: "wake" }, [{ ...queued, wake_status: "pending_retry" }]],
    ["changed version", queued, { kind: "wake" }, [{ ...queued, versions: [queued.versions[0], { ...queued.versions[1], sha256: "c".repeat(64) }] }]],
    ["stale state", paused, { kind: "state", state: "paused" }, [pending]],
    ["wrong transition", pending, { kind: "state", state: "paused" }, [pending]],
    ["replayed revision", { ...paused, revision: 2 }, { kind: "state", state: "paused" }, [paused]],
    ["empty queued status", { ...queued, queued_wake_count: 0 }, { kind: "wake" }, [queued]],
    ["incoherent active status", { ...queued, wake_status: "paused" }, { kind: "wake" }, [queued]],
    ["unknown status", { ...queued, wake_status: "unexpected" }, { kind: "wake" }, [queued]],
  ]) {
    await assert.rejects(
      panelModule.loadConfirmedWatchActionReadback(pending, recorded, action, read(saved)),
      /readback|action response/i,
      name,
    );
  }
});

test("mounted Watch retry and pause show success only after exact action readback", async () => {
  const { watch, sources } = recordedPairFixture();
  const pending = { ...watch, wake_status: "pending_retry" };
  const queued = { ...pending, wake_status: "queued", queued_wake_count: 1 };
  const paused = { ...pending, state: "paused", revision: 3, wake_status: "paused" };
  const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
  const originalFetch = globalThis.fetch;
  function findButton(node, label) {
    if (Array.isArray(node)) return node.map((child) => findButton(child, label)).find(Boolean);
    if (!React.isValidElement(node)) return undefined;
    if (node.type === "button" && node.props.children === label) return node;
    return findButton(node.props.children, label);
  }
  try {
    for (const [label, response, saved, want, denied] of [
      ["Retry change wake", queued, queued, /1 exact-change wake request queued/, false],
      ["Retry change wake", queued, pending, /action readback no longer matches/, true],
      ["Pause intake", paused, pending, /readback no longer matches/, true],
    ]) {
      const states = new Map([[0, [pending]], [1, null], [2, ""], [3, sources[0].id],
        [4, {}], [5, ""], [6, false], [7, ""], [8, ""], [9, ""]]);
      const calls = [];
      globalThis.fetch = async (path, init = {}) => {
        calls.push({ path, method: init.method ?? "GET" });
        const body = init.method === "POST"
          ? { retention: "process_session_only", watch: response }
          : { retention: "process_session_only", watches: [saved] };
        return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
      };
      function render() {
        const original = internals.H;
        let index = 0;
        internals.H = {
          useState(initial) {
            const key = index++;
            if (!states.has(key)) states.set(key, typeof initial === "function" ? initial() : initial);
            return [states.get(key), (next) => states.set(key, typeof next === "function" ? next(states.get(key)) : next)];
          },
          useRef(initial) { return { current: initial }; },
          useEffect() {}, useCallback(callback) { return callback; },
        };
        try { return panelModule.WatchSessionRegistryPanel({ sources, onReviewVersions() {} }); }
        finally { internals.H = original; }
      }
      const button = findButton(render(), label);
      assert.ok(button, label);
      button.props.onClick();
      for (let retry = 0; retry < 50 && !states.get(8) && !states.get(9); retry++) {
        await new Promise((resolve) => setTimeout(resolve, 10));
      }
      const html = renderToStaticMarkup(render());
      assert.match(html, want, label);
      assert.deepEqual(calls.map(({ method }) => method), denied ? ["POST", "GET", "GET"] : ["POST", "GET"]);
      if (denied) {
        assert.equal(states.get(9), "", "stale action must not leave a success notice");
        assert.doesNotMatch(html, /1 exact-change wake request queued|This Watch entry is paused/);
      } else {
        assert.equal(states.get(8), "");
      }
    }
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("lost version response re-reads the recorded Watch version without duplicate intake", async () => {
  const { watch, sources } = recordedPairFixture();
  const baseline = { ...watch, revision: 1, current_version: 1, last_classification: "baseline", versions: [watch.versions[0]] };
  const states = new Map([[0, [baseline]], [1, null], [2, ""], [3, sources[0].id],
    [4, { [watch.id]: sources[1].id }], [5, ""], [6, false], [7, ""], [8, ""], [9, ""]]);
  const refs = [];
  const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
  const previousFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (path, init = {}) => {
    const method = init.method ?? "GET";
    calls.push({ path: String(path), method });
    if (method === "POST") throw new Error("synthetic response lost after recording");
    return new Response(JSON.stringify({ retention: "process_session_only", watches: [watch] }), {
      status: 200, headers: { "Content-Type": "application/json" },
    });
  };
  function render() {
    const original = internals.H;
    let index = 0;
    let refIndex = 0;
    internals.H = {
      useState(initial) {
        const key = index++;
        if (!states.has(key)) states.set(key, typeof initial === "function" ? initial() : initial);
        return [states.get(key), (next) => states.set(key, typeof next === "function" ? next(states.get(key)) : next)];
      },
      useRef(initial) {
        const key = refIndex++;
        if (!refs[key]) refs[key] = { current: initial };
        return refs[key];
      },
      useEffect() {}, useCallback(callback) { return callback; },
    };
    try { return panelModule.WatchSessionRegistryPanel({ sources, onReviewVersions() {} }); }
    finally { internals.H = original; }
  }
  function findRecordButton(node) {
    if (Array.isArray(node)) return node.map(findRecordButton).find(Boolean);
    if (!React.isValidElement(node)) return undefined;
    if (node.type === "button" && node.props.children === "Record version") return node;
    return findRecordButton(node.props.children);
  }
  try {
    const firstClick = findRecordButton(render()).props.onClick;
    firstClick();
    firstClick();
    assert.equal(calls.filter((call) => call.method === "POST").length, 1,
      "same-render clicks must submit the selected source once");
    for (let retry = 0; retry < 50 && !states.get(8); retry++) {
      await new Promise((resolve) => setTimeout(resolve, 10));
    }
    const current = render();
    const html = renderToStaticMarkup(current);
    assert.match(html, /revision 2.*2 source versions/);
    assert.match(html, /synthetic response lost after recording/);
    assert.doesNotMatch(html, /recorded as digest changed/);
    assert.equal(findRecordButton(current).props.disabled, true,
      "a reread that contains the source must close its stale version action");
    assert.deepEqual(calls.map((call) => call.method), ["POST", "GET"]);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("rendered Watch panel does not announce a changed version when its readback is stale", async () => {
  const { watch, sources } = recordedPairFixture();
  const baseline = { ...watch, revision: 1, current_version: 1, last_classification: "baseline", versions: [watch.versions[0]] };
  const states = new Map([[0, [baseline]], [1, null], [2, ""], [3, sources[0].id],
    [4, { [watch.id]: sources[1].id }], [5, ""], [6, false], [7, ""], [8, ""], [9, ""]]);
  const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
  const previousFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (path, init = {}) => {
    calls.push({ path, method: init.method ?? "GET" });
    const body = String(path).endsWith("/versions")
      ? { retention: "process_session_only", watch, version_added: true }
      : { retention: "process_session_only", watches: [baseline] };
    return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  function render() {
    const original = internals.H;
    let index = 0;
    internals.H = {
      useState(initial) {
        const key = index++;
        if (!states.has(key)) states.set(key, typeof initial === "function" ? initial() : initial);
        return [states.get(key), (next) => states.set(key, typeof next === "function" ? next(states.get(key)) : next)];
      },
      useRef(initial) { return { current: initial }; },
      useEffect() {}, useCallback(callback) { return callback; },
    };
    try { return panelModule.WatchSessionRegistryPanel({ sources, onReviewVersions() {} }); }
    finally { internals.H = original; }
  }
  function findButton(node, label) {
    if (Array.isArray(node)) return node.map((child) => findButton(child, label)).find(Boolean);
    if (!React.isValidElement(node)) return undefined;
    if (node.type === "button" && node.props.children === label) return node;
    return findButton(node.props.children, label);
  }
  try {
    const record = findButton(render(), "Record version");
    assert.ok(record);
    assert.equal(record.props.disabled, false);
    record.props.onClick();
    for (let retry = 0; retry < 50 && !states.get(8); retry++) {
      await new Promise((resolve) => setTimeout(resolve, 10));
    }
    const html = renderToStaticMarkup(render());
    assert.match(html, /session Watch readback no longer matches the recorded version/i);
    assert.doesNotMatch(html, /recorded as digest changed/);
    assert.deepEqual(calls.map(({ method }) => method), ["POST", "GET", "GET"]);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("paused and revoked Watch states block new source reads in the UI", () => {
  assert.equal(panelModule.watchCanRecordVersion("active"), true);
  assert.equal(panelModule.watchCanRecordVersion("paused"), false);
  assert.equal(panelModule.watchCanRecordVersion("revoked"), false);
  const paused = renderToStaticMarkup(React.createElement(panelModule.WatchIntakeStatus, { state: "paused" }));
  const revoked = renderToStaticMarkup(React.createElement(panelModule.WatchIntakeStatus, { state: "revoked" }));
  const active = renderToStaticMarkup(React.createElement(panelModule.WatchIntakeStatus, { state: "active" }));
  assert.match(paused, /No imported source is read until this Watch entry is resumed/);
  assert.match(revoked, /Future source reads are permanently blocked/);
  assert.equal(active, "");
});

function recordedPairFixture() {
  const first = {
    version_id: "version-synthetic-1", number: 1, source_id: "src-synthetic-1", sha256: "a".repeat(64),
    filename: "synthetic-baseline.txt", byte_length: 24, imported_at: "2026-11-04T12:00:00Z", recorded_at: "2026-11-04T12:01:00Z",
  };
  const latest = {
    version_id: "version-synthetic-2", number: 2, source_id: "src-synthetic-2", sha256: "b".repeat(64),
    filename: "synthetic-changed.txt", byte_length: 25, imported_at: "2026-11-04T13:00:00Z", recorded_at: "2026-11-04T13:01:00Z",
  };
  const watch = {
    id: "watch-synthetic", label: "Synthetic agreement", state: "active", revision: 2, current_version: 2,
    last_classification: "changed", versions: [first, latest], retention: "process_session_only",
    wake_status: "no_subscribers", queued_wake_count: 0,
  };
  const sources = [first, latest].map((version) => ({
    id: version.source_id, filename: version.filename, byte_length: version.byte_length,
    sha256: version.sha256, created_at: version.imported_at,
  }));
  const reply = {
    baseline: sources[0], comparison: sources[1], content_status: "changed",
    baseline_assertions: [{ quote_status: "unique", quote: "SYNTHETIC PRIVATE QUOTE" }, { quote_status: "missing" }],
    total_baseline_assertions: 2, baseline_assertions_capped: false,
  };
  return { watch, sources, reply };
}

function recordedImpactFixture(watch) {
  const baseline = watch.versions[0];
  const comparison = watch.versions[1];
  const assertionID = "ast-synthetic-rate";
  return {
    baseline: { id: baseline.source_id, sha256: baseline.sha256 },
    comparison: { id: comparison.source_id, sha256: comparison.sha256 },
    comparison_path: [baseline.source_id, comparison.source_id],
    comparison_lineage_status: "declared", content_status: "changed",
    impact_basis: "changed snapshot digest and current owner-declared predecessor paths; this is a potential-impact list, not a semantic judgment",
    lineage_verified: false, semantic_impact_assessed: false, source_text_included: false,
    provider_writes_enabled: false, proposal_only: true, complete: true,
    blockers: [], coverage: { operation_scope: "synthetic_invoice_draft_operations_only",
      other_artifact_classes_included: false, recipient_lookback_included: false },
    affected_assertions: [{ assertion_id: assertionID, version: 1, source_id: baseline.source_id,
      source_sha256: baseline.sha256, path: [baseline.source_id], quote_status: "missing", potentially_affected: true }],
    affected_operations: [{ operation_id: `op_${"a".repeat(32)}`, authorization_status: "approved", execution_status: "draft",
      evidence: [{ assertion_id: assertionID, assertion_version: 1, current_version: 1,
        current_version_match: true, current_source_match: true,
        source_id: baseline.source_id, source_sha256: baseline.sha256 }] }],
  };
}

test("manual recorded-version review binds the API result and renders only a lexical summary", () => {
  const { watch, sources, reply } = recordedPairFixture();
  const review = panelModule.validateWatchVersionComparison(watch, sources, reply);
  assert.equal(review.baseline.version_id, "version-synthetic-1");
  assert.equal(review.comparison.version_id, "version-synthetic-2");
  assert.equal(review.contentStatus, "changed");
  const html = renderToStaticMarkup(React.createElement(panelModule.WatchRecordedComparison, { review, onOpenDetails: () => {} }));
  assert.match(html, /Reviewed v1 and v2: imported bytes differ/);
  assert.match(html, /Session Watch revision 2/);
  assert.match(html, /Version version-synthetic-1 · source src-synthetic-1/);
  assert.match(html, /Version version-synthetic-2 · source src-synthetic-2/);
  assert.match(html, new RegExp("a{64}"));
  assert.match(html, new RegExp("b{64}"));
  assert.match(html, /1 unique exact quote matches · 1 missing/);
  assert.match(html, /Quote presence is lexical only/);
  assert.match(html, /this review placed no hold/);
  assert.doesNotMatch(html, /SYNTHETIC PRIVATE QUOTE/);
});

test("recorded changed Watch pair reads exact impact and registry before approval review", async () => {
  const { watch, sources, reply } = recordedPairFixture();
  const review = panelModule.validateWatchVersionComparison(watch, sources, reply);
  const impact = { ...recordedImpactFixture(watch), secret_quote: "SYNTHETIC PRIVATE QUOTE" };
  const calls = [];
  const result = await panelModule.loadWatchRecordedImpactReview(watch, review, () => sources, async (path) => {
    calls.push(path);
    if (path.endsWith("/impact")) return impact;
    return { retention: "process_session_only", watches: [watch] };
  });
  assert.deepEqual(calls, [
    "/api/v1/sources/src-synthetic-1/compare/src-synthetic-2/impact",
    "/api/v1/watch/session-sources",
  ]);
  assert.equal(result.impact.watchID, watch.id);
  assert.equal(result.impact.revision, watch.revision);
  assert.equal(result.impact.operations[0].operation_id, `op_${"a".repeat(32)}`);
  assert.equal(result.impact.omittedCount, 0);
  assert.doesNotMatch(JSON.stringify(result.impact.preview), /secret_quote|SYNTHETIC PRIVATE QUOTE/);
  assert.deepEqual(result.watches, [watch]);
});

test("recorded Watch impact refuses a changed pair, stale registry, or malformed references", async () => {
  const { watch, sources, reply } = recordedPairFixture();
  const review = panelModule.validateWatchVersionComparison(watch, sources, reply);
  const impact = recordedImpactFixture(watch);
  const request = (changedImpact = impact, savedWatch = watch) => async (path) => path.endsWith("/impact")
    ? changedImpact : { retention: "process_session_only", watches: [savedWatch] };
  const wrongPair = structuredClone(impact);
  wrongPair.comparison.sha256 = "c".repeat(64);
  await assert.rejects(panelModule.loadWatchRecordedImpactReview(watch, review, () => sources,
    request(wrongPair),
  ), /impact|source pair|malformed/i);
  await assert.rejects(panelModule.loadWatchRecordedImpactReview(watch, review, () => sources,
    request(impact, { ...watch, revision: watch.revision + 1 }),
  ), /readback|changed/i);
  const duplicateOperation = { ...impact, affected_operations: [...impact.affected_operations, impact.affected_operations[0]] };
  await assert.rejects(panelModule.loadWatchRecordedImpactReview(watch, review, () => sources,
    request(duplicateOperation),
  ), /impact|malformed|duplicate/i);
  await assert.rejects(panelModule.loadWatchRecordedImpactReview(watch, review, () => sources,
    request({ ...impact, coverage: { ...impact.coverage, other_artifact_classes_included: true } }),
  ), /impact response is malformed/i);
  await assert.rejects(panelModule.loadWatchRecordedImpactReview(watch, review, () => [{ ...sources[0], sha256: "c".repeat(64) }, sources[1]],
    request(),
  ), /unavailable|changed/i);
  await assert.rejects(panelModule.loadWatchRecordedImpactReview(watch, review, () => sources,
    async () => { throw new Error("SYNTHETIC PRIVATE QUOTE"); },
  ), (cause) => {
    assert.match(cause.message, /impact read is unavailable/);
    assert.doesNotMatch(cause.message, /SYNTHETIC PRIVATE QUOTE/);
    return true;
  });
});

test("mounted session Watch hides a prior matrix on impact integrity 409 until a fresh valid read", async () => {
  const { watch, sources, reply } = recordedPairFixture();
  const review = panelModule.validateWatchVersionComparison(watch, sources, reply);
  const impact = recordedImpactFixture(watch);
  const states = new Map([[0, [watch]], [1, review], [2, ""], [3, sources[0].id],
    [4, {}], [5, ""], [6, false], [7, ""], [8, ""], [9, ""], [10, null]]);
  const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
  const originalFetch = globalThis.fetch;
  const calls = [];
  let impactConflict = false;
  function findButton(node, label) {
    if (Array.isArray(node)) return node.map((child) => findButton(child, label)).find(Boolean);
    if (!React.isValidElement(node)) return undefined;
    if (node.type === "button" && node.props.children === label) return node;
    return findButton(node.props.children, label);
  }
  function render() {
    const original = internals.H;
    let index = 0;
    internals.H = {
      useState(initial) {
        const key = index++;
        if (!states.has(key)) states.set(key, typeof initial === "function" ? initial() : initial);
        return [states.get(key), (next) => states.set(key, typeof next === "function" ? next(states.get(key)) : next)];
      },
      useRef(initial) { return { current: initial }; },
      useEffect() {}, useCallback(callback) { return callback; },
    };
    try { return panelModule.WatchSessionRegistryPanel({ sources, onReviewVersions() {} }); }
    finally { internals.H = original; }
  }
  try {
    globalThis.fetch = async (path, init = {}) => {
      calls.push({ path, method: init.method ?? "GET", cache: init.cache, credentials: init.credentials });
      if (String(path).endsWith("/impact") && impactConflict) {
        return new Response(JSON.stringify({ error: "execution history integrity failed: SYNTHETIC PRIVATE QUOTE" }),
          { status: 409, headers: { "Content-Type": "application/json" } });
      }
      const body = String(path).endsWith("/impact") ? impact
        : String(path).includes("/compare/") ? reply : { retention: "process_session_only", watches: [watch] };
      return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
    };
    const button = findButton(render(), "Map potential impact for recorded pair");
    assert.ok(button);
    button.props.onClick();
    for (let retry = 0; retry < 50 && !states.get(10) && !states.get(8); retry++) {
      await new Promise((resolve) => setTimeout(resolve, 10));
    }
    assert.equal(states.get(8), "");
    const html = renderToStaticMarkup(render());
    assert.match(html, /Recorded Watch potential impact/);
    assert.match(html, /1 assertion references and 1 saved draft operation references/);
    assert.match(html, /Approval status has not been reread/);
    assert.match(html, /The recorded source change alone did not invalidate approval/);
    assert.match(html, /Read approval status for listed operations/);
    assert.doesNotMatch(html, /Readback: current|SYNTHETIC PRIVATE QUOTE|canonical_payload|Send invoice/);
    assert.deepEqual(calls.map(({ path, method }) => [path, method]), [
      ["/api/v1/sources/src-synthetic-1/compare/src-synthetic-2/impact", "GET"],
      ["/api/v1/watch/session-sources", "GET"],
    ]);
    assert.ok(calls.every(({ cache, credentials }) => cache === "no-store" && credentials === "same-origin"));

    impactConflict = true;
    const refreshImpact = findButton(render(), "Refresh potential impact for recorded pair");
    assert.ok(refreshImpact, "a previously complete impact remains explicitly refreshable");
    refreshImpact.props.onClick();
    for (let retry = 0; retry < 50 && !states.get(8); retry++) {
      await new Promise((resolve) => setTimeout(resolve, 10));
    }
    const incomplete = renderToStaticMarkup(render());
    assert.match(incomplete, /impact matrix is incomplete.*HTTP 409/i);
    assert.match(incomplete, /Review the recorded pair and request a fresh impact read/);
    assert.doesNotMatch(incomplete, /Recorded Watch potential impact|Read approval status for listed operations|SYNTHETIC PRIVATE QUOTE/);
    assert.doesNotMatch(incomplete, /<button[^>]*>[^<]*(?:Approve|Create draft|Dispatch|Send invoice|Record payment)<\/button>/i);
    assert.equal(states.get(10), null, "the prior complete impact must be discarded on integrity conflict");

    impactConflict = false;
    const reviewAgain = findButton(render(), "Review latest recorded version pair");
    assert.ok(reviewAgain);
    reviewAgain.props.onClick();
    for (let retry = 0; retry < 50 && !states.get(1); retry++) {
      await new Promise((resolve) => setTimeout(resolve, 10));
    }
    assert.ok(states.get(1), "the exact recorded pair must be reread after the conflict");
    assert.doesNotMatch(renderToStaticMarkup(render()), /Recorded Watch potential impact|Read approval status for listed operations/);
    const freshImpact = findButton(render(), "Map potential impact for recorded pair");
    assert.ok(freshImpact);
    freshImpact.props.onClick();
    for (let retry = 0; retry < 50 && !states.get(10) && !states.get(8); retry++) {
      await new Promise((resolve) => setTimeout(resolve, 10));
    }
    assert.equal(states.get(8), "");
    assert.match(renderToStaticMarkup(render()), /Recorded Watch potential impact/);
    assert.deepEqual(calls.map(({ path, method }) => [path, method]), [
      ["/api/v1/sources/src-synthetic-1/compare/src-synthetic-2/impact", "GET"],
      ["/api/v1/watch/session-sources", "GET"],
      ["/api/v1/sources/src-synthetic-1/compare/src-synthetic-2/impact", "GET"],
      ["/api/v1/watch/session-sources", "GET"],
      ["/api/v1/sources/src-synthetic-1/compare/src-synthetic-2", "GET"],
      ["/api/v1/watch/session-sources", "GET"],
      ["/api/v1/sources/src-synthetic-1/compare/src-synthetic-2/impact", "GET"],
      ["/api/v1/watch/session-sources", "GET"],
    ]);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("manual review fails closed on source, digest, byte length, version, and result drift", () => {
  const { watch, sources, reply } = recordedPairFixture();
  for (const [label, change] of [
    ["baseline source ID", (item) => { item.reply.baseline.id = "src-other"; }],
    ["comparison digest", (item) => { item.reply.comparison.sha256 = "c".repeat(64); }],
    ["comparison byte length", (item) => { item.reply.comparison.byte_length++; }],
    ["classification", (item) => { item.reply.content_status = "unchanged"; }],
    ["current source digest", (item) => { item.sources[1].sha256 = "c".repeat(64); }],
    ["missing source", (item) => { item.sources.pop(); }],
    ["same source", (item) => { item.watch.versions[1].source_id = item.watch.versions[0].source_id; }],
    ["paused intake", (item) => { item.watch.state = "paused"; }],
    ["unknown quote status", (item) => { item.reply.baseline_assertions[0].quote_status = "supported"; }],
    ["omitted row without cap", (item) => { item.reply.total_baseline_assertions++; }],
  ]) {
    const item = structuredClone({ watch, sources, reply });
    change(item);
    assert.throws(() => panelModule.validateWatchVersionComparison(item.watch, item.sources, item.reply), /unavailable or changed|No review result was accepted/, label);
  }
  const changed = structuredClone(watch);
  changed.revision++;
  assert.equal(panelModule.sameRecordedVersionPair(watch, changed), false);
  const replaced = structuredClone(watch);
  replaced.versions[1].version_id = "version-replaced";
  assert.equal(panelModule.sameRecordedVersionPair(watch, replaced), false);
  assert.equal(panelModule.sameRecordedVersionPair(watch, watch), true);
});

test("manual panel consumer reads the exact pair, rechecks registry revision, and never writes", async () => {
  const { watch, sources, reply } = recordedPairFixture();
  const calls = [];
  const request = async (path) => {
    calls.push(path);
    if (path.includes("/compare/")) return reply;
    return { retention: "process_session_only", watches: [watch] };
  };
  const result = await panelModule.loadWatchRecordedVersionReview(watch, () => sources, request);
  assert.deepEqual(calls, [
    "/api/v1/sources/src-synthetic-1/compare/src-synthetic-2",
    "/api/v1/watch/session-sources",
  ]);
  assert.equal(result.review.revision, 2);
  assert.equal(result.review.comparison.version_id, "version-synthetic-2");

  const changedRegistry = structuredClone(watch);
  changedRegistry.revision++;
  await assert.rejects(
    panelModule.loadWatchRecordedVersionReview(watch, () => sources, async (path) =>
      path.includes("/compare/") ? reply : { retention: "process_session_only", watches: [changedRegistry] }),
    /Watch entry changed during review/,
  );

  const staleSources = structuredClone(sources);
  let reads = 0;
  await assert.rejects(panelModule.loadWatchRecordedVersionReview(watch, () => staleSources, async (path) => {
    reads++;
    if (path.includes("/compare/")) return reply;
    staleSources[1].sha256 = "c".repeat(64);
    return { retention: "process_session_only", watches: [watch] };
  }), /unavailable or changed/);
  assert.equal(reads, 2);

  const paused = { ...watch, state: "paused" };
  reads = 0;
  await assert.rejects(panelModule.loadWatchRecordedVersionReview(paused, () => sources, async () => { reads++; return reply; }), /unavailable or changed/);
  assert.equal(reads, 0, "paused Watch must reject before a source comparison read");
});

test("latest changed Watch pair remains visible on digest reversion and hands exact IDs to approval review", async () => {
  const { watch, sources } = recordedPairFixture();
  const reverted = {
    version_id: "version-synthetic-3", number: 3, source_id: "src-synthetic-3", sha256: sources[0].sha256,
    filename: "synthetic-reverted.txt", byte_length: 24,
    imported_at: "2026-11-04T14:00:00Z", recorded_at: "2026-11-04T14:01:00Z",
  };
  const latest = { ...watch, revision: 3, current_version: 3, versions: [...watch.versions, reverted] };
  const imported = [...sources, {
    id: reverted.source_id, filename: reverted.filename, byte_length: reverted.byte_length,
    sha256: reverted.sha256, created_at: reverted.imported_at,
  }];
  const comparison = {
    baseline: imported[1], comparison: imported[2], content_status: "changed",
    baseline_assertions: [], total_baseline_assertions: 0, baseline_assertions_capped: false,
  };
  const calls = [];
  const result = await panelModule.loadWatchRecordedVersionReview(latest, () => imported, async (path) => {
    calls.push(path);
    return path.includes("/compare/") ? comparison : { retention: "process_session_only", watches: [latest] };
  });
  assert.deepEqual(calls, [
    "/api/v1/sources/src-synthetic-2/compare/src-synthetic-3",
    "/api/v1/watch/session-sources",
  ]);
  assert.equal(result.review.baseline.version_id, "version-synthetic-2");
  assert.equal(result.review.comparison.version_id, "version-synthetic-3");
  assert.equal(result.review.contentStatus, "changed");

  const alert = renderToStaticMarkup(React.createElement(panelModule.WatchChangedVersionAlert, { watch: latest }));
  assert.match(alert, /role="alert"/);
  assert.match(alert, /v2.*v3/);
  assert.match(alert, /imported bytes differ/);
  assert.match(alert, /does not.*approval/);
  assert.doesNotMatch(alert, /synthetic source text|approval is stale/i);
  const pausedAlert = renderToStaticMarkup(React.createElement(panelModule.WatchChangedVersionAlert, {
    watch: { ...latest, state: "paused" },
  }));
  assert.match(pausedAlert, /Historical recorded source change/);
  assert.match(pausedAlert, /Intake is paused/);
  const revokedAlert = renderToStaticMarkup(React.createElement(panelModule.WatchChangedVersionAlert, {
    watch: { ...latest, state: "revoked" },
  }));
  assert.match(revokedAlert, /Intake is revoked and cannot resume/);
  const inconsistent = { ...latest, last_classification: "unchanged" };
  assert.match(renderToStaticMarkup(React.createElement(panelModule.WatchChangedVersionAlert, { watch: inconsistent })),
    /classification cannot be bound/);
  let inconsistentReads = 0;
  await assert.rejects(panelModule.loadWatchRecordedVersionReview(inconsistent, () => imported, async () => {
    inconsistentReads++;
    return comparison;
  }), /unavailable or changed/);
  assert.equal(inconsistentReads, 0, "misclassified latest pair must stop before a source comparison read");

  let selected;
  const review = panelModule.WatchRecordedComparison({
    review: result.review,
    onOpenDetails: () => { selected = [result.review.baseline.source_id, result.review.comparison.source_id]; },
  });
  const openDetails = React.Children.toArray(review.props.children).find((child) => child.type === "button");
  assert.ok(openDetails);
  openDetails.props.onClick();
  assert.deepEqual(selected, ["src-synthetic-2", "src-synthetic-3"]);

  const operation = { operation_id: `op_${"a".repeat(32)}`, authorization_status: "approved", execution_status: "draft" };
  const now = Date.parse("2026-11-05T16:00:00Z");
  const approvalCalls = [];
  const readApproval = (body) => approvalPanel.requestWatchApprovalReadiness(operation.operation_id, {
    now,
    fetcher: async (path, init) => {
      approvalCalls.push({ path, method: init.method });
      return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
    },
  });
  const currentReadback = await readApproval({
    operation_id: operation.operation_id, account_reference: "acct-0123456789abcdef",
    status: "current", current: true, owner_proof_verified: true,
    approval_id: `apr_${"b".repeat(32)}`, approved_at: "2026-11-05T15:55:00Z", expires_at: "2026-11-05T16:15:00Z",
    checked_at: "2026-11-05T15:59:00Z", blockers: [], read_only: true, provider_writes_enabled: false,
  });
  const pendingReview = renderAtTime(now, React.createElement(approvalPanel.WatchStaleApprovalImpactRow, {
    operation, record: currentReadback,
  }));
  assert.match(pendingReview, /Readback: current/);
  assert.match(pendingReview, /Watch impact remains unresolved/);
  assert.doesNotMatch(pendingReview, /Readback: stale/);

  // This fake readback represents the separate accepted-amendment path; the
  // tagged API regression tests the ledger's authoritative stale transition.
  const amendedReadback = await readApproval({
    operation_id: operation.operation_id, account_reference: "acct-0123456789abcdef",
    status: "stale", current: false, owner_proof_verified: true,
    approval_id: `apr_${"b".repeat(32)}`, approved_at: "2026-11-05T15:55:00Z", expires_at: "2026-11-05T16:15:00Z",
    checked_at: "2026-11-05T15:59:00Z",
    blockers: ["Approved source evidence was superseded; this approval is stale."],
    read_only: true, provider_writes_enabled: false,
  });
  const staleReview = renderToStaticMarkup(React.createElement(approvalPanel.WatchStaleApprovalImpactRow, {
    operation: { ...operation, authorization_status: "revoked", execution_status: "blocked" },
    record: amendedReadback,
  }));
  assert.match(staleReview, /revoked \/ blocked/);
  assert.match(staleReview, /Readback: stale/);
  assert.match(staleReview, /Approved source evidence was superseded; this approval is stale/);
  assert.deepEqual(approvalCalls, [
    { path: `/api/v1/execution/operations/${operation.operation_id}/approval-readiness`, method: "GET" },
    { path: `/api/v1/execution/operations/${operation.operation_id}/approval-readiness`, method: "GET" },
  ]);
  assert.doesNotMatch(pendingReview + staleReview, /<(?:input|select|textarea)\b|>Approve<|>Dispatch<|>Send invoice</i);
});
