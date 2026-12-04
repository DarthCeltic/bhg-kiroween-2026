import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panelModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/src/WatchCorrectionDraftPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const assertion = {
  assertion_id: "assertion-current-01",
  source_id: "source-baseline",
  source_sha256: "a".repeat(64),
  predicate: "payment_due_date",
  version: 3,
  path: ["source-baseline", "source-comparison"],
  quote_status: "available",
  potentially_affected: true,
};

function makeImpact(overrides = {}) {
  return {
    baseline: { id: "source-baseline", sha256: "a".repeat(64) },
    comparison: { id: "source-comparison", sha256: "b".repeat(64) },
    comparison_path: ["source-baseline", "source-comparison"],
    content_status: "changed",
    comparison_lineage_status: "declared",
    complete: true,
    blockers: [],
    affected_assertions: [assertion],
    lineage_verified: false,
    semantic_impact_assessed: false,
    source_text_included: false,
    provider_writes_enabled: false,
    proposal_only: true,
    ...overrides,
  };
}

function makeDraft(overrides = {}) {
  return {
    id: "draft-session-01",
    status: "pending_owner_review",
    created_at: "2026-11-03T12:00:00.000Z",
    session_only: true,
    proposal_only: true,
    proposed_wording: "Payment is due within ten days.",
    baseline: { id: "source-baseline", sha256: "a".repeat(64) },
    comparison: { id: "source-comparison", sha256: "b".repeat(64) },
    lineage_history_sha256: "d".repeat(64),
    assertion_id: "assertion-current-01",
    assertion_version: 3,
    assertion_sha256: "f".repeat(64),
    assertion_source_id: "source-baseline",
    assertion_source_sha256: "a".repeat(64),
    assertion_path: ["source-baseline", "source-comparison"],
    comparison_path: ["source-baseline", "source-comparison"],
    evidence_anchor: {
      source_id: "source-comparison",
      source_sha256: "b".repeat(64),
      start_byte: 19,
      byte_length: 21,
      quote_sha256: "c".repeat(64),
    },
    source_text_included: false,
    evidence_quote_included: false,
    lineage_verified: false,
    semantic_support_assessed: false,
    accepted_assertion_changed: false,
    approvals_invalidated: false,
    send_authorized: false,
    provider_writes_enabled: false,
    ...overrides,
  };
}

function renderPanel(props) {
  return renderToStaticMarkup(React.createElement(panelModule.default, props));
}

function mountCorrectionPanel(initialProps, component = panelModule.default) {
  let props = initialProps;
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
    useRef(initial) {
      const index = cursor++;
      if (!hooks[index]) hooks[index] = { value: { current: initial } };
      return hooks[index].value;
    },
    useMemo(factory, deps) {
      const index = cursor++;
      if (!hooks[index] || !sameDeps(hooks[index].deps, deps)) hooks[index] = { value: factory(), deps };
      return hooks[index].value;
    },
    useCallback(callback, deps) { return dispatcher.useMemo(() => callback, deps); },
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
      internals.H = dispatcher;
      let tree;
      try { tree = component(props); }
      finally { internals.H = previous; }
      for (const effect of pendingEffects) effect();
      return tree;
    },
    update(nextProps) { props = nextProps; },
    close() { for (const hook of hooks) hook?.cleanup?.(); },
  };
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

function findElement(tree, type) {
  if (Array.isArray(tree)) {
    for (const child of tree) {
      const found = findElement(child, type);
      if (found) return found;
    }
    return null;
  }
  if (!tree || typeof tree !== "object") return null;
  if (tree.type === type) return tree;
  return findElement(tree.props?.children, type);
}

async function waitForPanel(panel, pattern) {
  for (let attempt = 0; attempt < 30; attempt += 1) {
    const tree = panel.render();
    if (pattern.test(renderToStaticMarkup(tree))) return tree;
    await new Promise((resolve) => setImmediate(resolve));
  }
  assert.fail(`Panel never rendered ${pattern}`);
}

test("redacted draft display omits source and quote content and keeps the proposal-only boundary", () => {
  const safe = panelModule.readSafeCorrectionDraft(makeDraft());
  assert.ok(safe);
  const html = renderToStaticMarkup(React.createElement(panelModule.WatchCorrectionDraftCard, { draft: safe }));
  assert.match(html, /Payment is due within ten days\./);
  assert.match(html, /Quote content is not returned\./);
  assert.match(html, /Owner review required \/ proposal only \/ session only \/ no accepted assertion change \/ no approval invalidation \/ no send/);
  assert.match(html, /Source pair: source-baseline \/ SHA-256 a{64} → source-comparison \/ SHA-256 b{64}/);
  assert.match(html, /Assertion assertion-current-01 v3 \/ source source-baseline \/ SHA-256 a{64}/);
  assert.match(html, /Owner-declared path: source-baseline &gt; source-comparison/);
  assert.match(html, /Lineage history SHA-256 d{64}/);
  assert.match(html, /Quote anchor: source-comparison \/ SHA-256 b{64} \/ byte 19, 21 bytes \/ quote SHA-256 c{64}/);
  assert.doesNotMatch(html, /the exact comparison quote/);
  assert.equal(panelModule.readSafeCorrectionDraft(makeDraft({ quote: "the exact comparison quote" })), null);
  assert.equal(panelModule.readSafeCorrectionDraft(makeDraft({ source_text: "private source material" })), null);
  assert.equal(panelModule.readSafeCorrectionDraft(makeDraft({ status: "unexpected" })), null);
  assert.equal(panelModule.readSafeCorrectionDraft(makeDraft({ lineage_history_sha256: "invalid" })), null);
  assert.equal(panelModule.readSafeCorrectionDraft(makeDraft({ lineage_history_sha256: undefined })), null);
  assert.equal(panelModule.readSafeCorrectionDraft(makeDraft({
    evidence_anchor: { ...makeDraft().evidence_anchor, source_id: "source-other-version" },
  })), null);
  assert.equal(panelModule.readSafeCorrectionDraft(makeDraft({
    evidence_anchor: { ...makeDraft().evidence_anchor, quote_sha256: "invalid" },
  })), null);
  assert.equal(panelModule.readSafeCorrectionDraft(makeDraft({
    evidence_anchor: { ...makeDraft().evidence_anchor, start_byte: 0.5 },
  })), null);
});

test("owner-verification unavailable state hides the protected builder and draft content", () => {
  const html = renderPanel({ impact: makeImpact(), sensitiveAuthorizationAvailable: false });
  assert.match(html, /Session owner authorization is unavailable/);
  assert.match(html, /Complete the configured owner-verification flow/);
  assert.match(html, /protected session proposal list remains hidden until owner verification is available/);
  assert.doesNotMatch(html, /No correction proposals are saved in this BHG session/);
  assert.doesNotMatch(html, /Create session proposal/);
  assert.doesNotMatch(html, /Choose a current impact reference/);

  const controller = new AbortController();
  assert.equal(panelModule.canApplyDraftResponse(controller, controller, false), false);
});

test("incomplete and unavailable lineage states explain the blocker without enabling proposal creation", () => {
  const incomplete = renderPanel({
    impact: makeImpact({ complete: false, blockers: ["comparison text was truncated"] }),
    sensitiveAuthorizationAvailable: true,
  });
  assert.match(incomplete, /impact review is incomplete\. comparison text was truncated/);
  assert.doesNotMatch(incomplete, /Create session proposal/);

  const unlinked = renderPanel({
    impact: makeImpact({ comparison_lineage_status: "not_declared" }),
    sensitiveAuthorizationAvailable: true,
  });
  assert.match(unlinked, /not linked by a complete owner-declared path/);

  const unassessable = renderPanel({
    impact: makeImpact({ comparison_lineage_status: "unassessable" }),
    sensitiveAuthorizationAvailable: true,
  });
  assert.match(unassessable, /could not be assessed from the available source data/);
  assert.doesNotMatch(unassessable, /not linked by a complete owner-declared path/);

  assert.equal(panelModule.eligibleCorrectionAssertions(makeImpact({
    affected_assertions: [{ ...assertion, path: ["source-baseline", "sibling", "leaf"] }],
  })).length, 0);
  assert.equal(panelModule.eligibleCorrectionAssertions(makeImpact({
    affected_assertions: [{ ...assertion, path: ["source-baseline"] }],
  })).length, 1);
  assert.equal(panelModule.eligibleCorrectionAssertions(makeImpact()).length, 1);
  assert.equal(panelModule.hasExactComparisonPath(makeImpact()), true);
  assert.equal(panelModule.hasExactComparisonPath(makeImpact({ comparison_path: undefined })), false);
  assert.equal(panelModule.hasExactComparisonPath(makeImpact({ comparison_path: ["source-baseline", "source-baseline", "source-comparison"] })), false);
});

test("missing exact comparison path fails closed until the current lineage is supplied", () => {
  const html = renderPanel({
    impact: makeImpact({ comparison_path: undefined }),
    sensitiveAuthorizationAvailable: true,
  });
  assert.match(html, /exact owner-declared path for this source pair is unavailable or invalid/);
  assert.doesNotMatch(html, /Create session proposal/);
  assert.match(html, /proposal list stays hidden until an exact, complete source-pair and lineage review is available/);
  assert.doesNotMatch(html, /No correction proposals are saved for this exact source and assertion review/);
  assert.equal(panelModule.draftMatchesCorrectionReview(panelModule.readSafeCorrectionDraft(makeDraft()), makeImpact({ comparison_path: undefined })), false);
});

test("stale draft and conflict errors tell the owner how to recover", () => {
  const stale = panelModule.readSafeCorrectionDraft(makeDraft({
    status: "stale",
    stale_reason: "evidence_anchor_changed_or_ambiguous",
  }));
  assert.ok(stale);
  const html = renderToStaticMarkup(React.createElement(panelModule.WatchCorrectionDraftCard, { draft: stale }));
  assert.match(html, /Needs refreshed review/);
  assert.match(html, /selected quote changed or is no longer unique/);
  assert.match(html, /no accepted assertion change \/ no approval invalidation \/ no send/);

  assert.match(panelModule.correctionDraftErrorMessage("The comparison changed.", 409), /Refresh the Watch registry and impact preview/);
  assert.match(panelModule.readableStaleReason("watch_version_pair_changed"), /newer Watch revision or version/);
  assert.match(panelModule.correctionDraftErrorMessage("The quote was ambiguous.", 422), /Select a unique exact quote/);
  assert.match(panelModule.correctionDraftErrorMessage("Service unavailable.", 503), /no external send was attempted/);

  const lineageStale = panelModule.readSafeCorrectionDraft(makeDraft({
    status: "stale",
    stale_reason: "lineage_history_changed",
  }));
  assert.ok(lineageStale);
  const lineageHtml = renderToStaticMarkup(React.createElement(panelModule.WatchCorrectionDraftCard, { draft: lineageStale }));
  assert.match(lineageHtml, /lineage history changed after this proposal was made/);

  const controller = new AbortController();
  assert.equal(panelModule.canApplyDraftResponse(controller, controller, true), true);
  controller.abort();
  assert.equal(panelModule.canApplyDraftResponse(controller, controller, true), false);
  assert.equal(panelModule.canApplyDraftResponse(new AbortController(), null, true), false);
});

test("correction proposal wording is owner-editable and cannot be accepted or sent from this panel", () => {
  const html = renderPanel({ impact: makeImpact(), sensitiveAuthorizationAvailable: true });
  assert.match(html, /<textarea/);
  assert.match(html, /Write the wording you want reviewed\. BHG will not accept it automatically\./);
  assert.match(html, /Create session proposal/);
  assert.match(html, /No accepted assertion or approval changes\. No provider operation or external message is sent\./);
  assert.doesNotMatch(html, />\s*(Accept|Approve|Send)\s*</);
});

test("correction review identity changes with source, lineage, and assertion revisions", () => {
  const base = makeImpact();
  const key = panelModule.correctionReviewKey(base);
  assert.equal(panelModule.correctionReviewKey(makeImpact()), key);
  assert.notEqual(panelModule.correctionReviewKey(makeImpact({
    comparison: { id: "source-comparison-next", sha256: "d".repeat(64) },
  })), key);
  assert.notEqual(panelModule.correctionReviewKey(makeImpact({ comparison_lineage_status: "unassessable" })), key);
  assert.notEqual(panelModule.correctionReviewKey(makeImpact({ comparison_path: ["source-baseline", "lineage-a", "source-comparison"] })), key);
  assert.notEqual(panelModule.correctionReviewKey(makeImpact({
    affected_assertions: [{ ...assertion, version: assertion.version + 1 }],
  })), key);
  assert.notEqual(panelModule.correctionReviewKey(makeImpact({
    affected_assertions: [{ ...assertion, path: ["source-baseline", "new-link", "source-comparison"] }],
  })), key);
});

test("source and draft responses for lineage A are discarded after the review switches to lineage B", async () => {
  const impactA = makeImpact({ comparison_path: ["source-baseline", "lineage-a", "source-comparison"] });
  const impactB = makeImpact({ comparison_path: ["source-baseline", "lineage-b", "source-comparison"] });
  const keyA = panelModule.correctionReviewKey(impactA);
  const keyB = panelModule.correctionReviewKey(impactB);
  assert.notEqual(keyA, keyB);

  const sourceRequestA = new AbortController();
  const draftRequestA = new AbortController();
  let currentKey = keyA;
  let sourceText = "";
  let draftContent = "";
  let resolveSource;
  let resolveDraft;
  const sourcePending = new Promise((resolve) => { resolveSource = resolve; });
  const draftPending = new Promise((resolve) => { resolveDraft = resolve; });
  const sourceApply = sourcePending.then((value) => {
    if (panelModule.canApplyReviewResponse(sourceRequestA, sourceRequestA, true, keyA, currentKey)) sourceText = value;
  });
  const draftApply = draftPending.then((value) => {
    if (panelModule.canApplyReviewResponse(draftRequestA, draftRequestA, true, keyA, currentKey)) draftContent = value;
  });

  // Changing the selected lineage invalidates the current input identity before
  // either A response settles. Abort is best-effort; the exact-key fence is final.
  currentKey = keyB;
  resolveSource("lineage A private source text");
  resolveDraft("lineage A proposal wording");
  await Promise.all([sourceApply, draftApply]);
  assert.equal(sourceText, "");
  assert.equal(draftContent, "");
  assert.equal(panelModule.hasCurrentCorrectionReviewData(keyA, currentKey), false);
  assert.equal(panelModule.correctionReviewReadyForCreate(keyA, keyA, currentKey), false);
  assert.equal(panelModule.correctionReviewReadyForCreate(keyB, keyA, currentKey), false);
  assert.equal(panelModule.correctionReviewReadyForCreate(keyB, keyB, currentKey), true);

  const sourceRequestB = new AbortController();
  assert.equal(panelModule.canApplyReviewResponse(sourceRequestB, sourceRequestB, true, keyB, currentKey), true);
  assert.equal(panelModule.canApplyDraftResponse(sourceRequestB, sourceRequestB, true), true);
  sourceRequestB.abort();
  assert.equal(panelModule.canApplyReviewResponse(sourceRequestB, sourceRequestB, true, keyB, currentKey), false);
});

test("failed exact comparison-source read offers a GET-only retry and recovers the same Watch pair", async () => {
  const originalFetch = globalThis.fetch;
  const calls = [];
  let sourceReads = 0;
  globalThis.fetch = async (url, init) => {
    calls.push({ url, method: init?.method ?? "GET" });
    if (url === "/api/v1/watch/correction-drafts") return new Response("[]", { status: 200 });
    if (url === "/api/v1/sources/source-comparison") {
      sourceReads += 1;
      if (sourceReads === 1) {
        return new Response(JSON.stringify({ error: "synthetic private comparison text" }), { status: 503 });
      }
      return new Response(JSON.stringify({
        source: { id: "source-comparison", sha256: "b".repeat(64) },
        text: "Synthetic amended payment due date: ten days.",
      }), { status: 200 });
    }
    throw new Error(`Unexpected request: ${url}`);
  };
  const mounted = mountCorrectionPanel({ impact: makeImpact(), sensitiveAuthorizationAvailable: true });
  try {
    const failed = await waitForPanel(mounted, /synthetic private comparison text|comparison source.*could not be read/i);
    const retry = findButton(failed, "Retry exact source read");
    assert.ok(retry, "owner can retry the same exact source review without changing selection");
    assert.notEqual(retry.props.disabled, true);
    const failedHTML = renderToStaticMarkup(failed);
    assert.doesNotMatch(failedHTML, /synthetic private comparison text/);
    assert.equal(findButton(failed, "Create session proposal")?.props.disabled, true);
    retry.props.onClick();
    const recovered = await waitForPanel(mounted, /Synthetic amended payment due date: ten days/);
    const recoveredHTML = renderToStaticMarkup(recovered);
    assert.doesNotMatch(recoveredHTML, /comparison source.*could not be read/i);
    assert.equal(findButton(recovered, "Retry exact source read"), null);
    assert.equal(findButton(recovered, "Create session proposal")?.props.disabled, true);
    assert.equal(sourceReads, 2);
    assert.deepEqual(calls.map(({ url, method }) => ({ url, method })), [
      { url: "/api/v1/watch/correction-drafts", method: "GET" },
      { url: "/api/v1/sources/source-comparison", method: "GET" },
      { url: "/api/v1/sources/source-comparison", method: "GET" },
    ]);
  } finally {
    mounted.close();
    globalThis.fetch = originalFetch;
  }
});

test("A-B-A impact switch while latest Watch pair read is pending cannot post an old correction proposal", async () => {
  const impactA = makeImpact();
  const impactB = makeImpact({
    comparison: { id: "source-comparison-next", sha256: "d".repeat(64) },
    comparison_path: ["source-baseline", "source-comparison-next"],
    affected_assertions: [{ ...assertion, path: ["source-baseline", "source-comparison-next"] }],
  });
  const sourceText = "Synthetic amended payment due date: ten days.";
  const quote = "ten days";
  const start = sourceText.indexOf(quote);
  const originalFetch = globalThis.fetch;
  const originalWindow = globalThis.window;
  const originalDocument = globalThis.document;
  const calls = [];
  let resolveRegistry;
  const pendingRegistry = new Promise((resolve) => { resolveRegistry = resolve; });
  globalThis.fetch = (url, init) => {
    calls.push({ url, method: init?.method ?? "GET" });
    if (url === "/api/v1/watch/correction-drafts") return Promise.resolve(new Response("[]", { status: 200 }));
    if (url === "/api/v1/sources/source-comparison" || url === "/api/v1/sources/source-comparison-next") {
      const comparison = url.endsWith("-next") ? impactB.comparison : impactA.comparison;
      return Promise.resolve(new Response(JSON.stringify({ source: comparison, text: sourceText }), { status: 200 }));
    }
    if (url === "/api/v1/watch/session-sources") return pendingRegistry;
    if (init?.method === "POST") return Promise.resolve(new Response("{}", { status: 200 }));
    throw new Error(`Unexpected request: ${url}`);
  };
  const props = { impact: impactA, sensitiveAuthorizationAvailable: true };
  const mounted = mountCorrectionPanel(props);
  try {
    let tree = await waitForPanel(mounted, /Synthetic amended payment due date: ten days/);
    findElement(tree, "select").props.onChange({ target: { value: JSON.stringify([assertion.assertion_id, assertion.version]) } });
    tree = mounted.render();
    const source = findElement(tree, "pre");
    assert.ok(source);
    const root = { textContent: sourceText, contains: () => true };
    source.props.ref.current = root;
    globalThis.window = { getSelection: () => ({
      rangeCount: 1, isCollapsed: false, toString: () => quote,
      getRangeAt: () => ({ startContainer: root, startOffset: start, endContainer: root, endOffset: start + quote.length }),
    }) };
    globalThis.document = { createRange: () => ({
      selectNodeContents() {},
      setEnd(_target, offset) { this.offset = offset; },
      toString() { return sourceText.slice(0, this.offset); },
    }) };
    source.props.onMouseUp();
    tree = mounted.render();
    findElement(tree, "textarea").props.onChange({ target: { value: "Payment is due within ten days." } });
    tree = mounted.render();
    const create = findButton(tree, "Create session proposal");
    assert.equal(create?.props.disabled, false);
    create.props.onClick();
    assert.equal(calls.filter((call) => call.url === "/api/v1/watch/session-sources").length, 1);

    // The reviewed impact and exact source change, then appear to return to A
    // before the original registry GET settles. The original action is stale.
    props.impact = impactB;
    mounted.render();
    props.impact = impactA;
    mounted.render();
    resolveRegistry(new Response(JSON.stringify({
      retention: "process_session_only",
      watches: [{
        id: "watch-synthetic-01", state: "active", revision: 2, current_version: 2,
        last_classification: "changed",
        versions: [
          { version_id: "version-baseline", number: 1, source_id: impactA.baseline.id, sha256: impactA.baseline.sha256 },
          { version_id: "version-comparison", number: 2, source_id: impactA.comparison.id, sha256: impactA.comparison.sha256 },
        ],
      }],
    }), { status: 200 }));
    await new Promise((resolve) => setImmediate(resolve));
    assert.equal(calls.filter((call) => call.method === "POST").length, 0);
    assert.doesNotMatch(renderToStaticMarkup(mounted.render()), /Proposal .* was created/);
    assert.equal(findButton(mounted.render(), "Create session proposal")?.props.disabled, true);
  } finally {
    mounted.close();
    globalThis.fetch = originalFetch;
    globalThis.window = originalWindow;
    globalThis.document = originalDocument;
  }
});

test("lost correction response cannot double-submit or reuse the exact quote before manual readback", async () => {
  const impact = makeImpact();
  const sourceText = "Synthetic amended payment due date: ten days.";
  const phrase = "ten days";
  const start = sourceText.indexOf(phrase);
  const quote = panelModule.selectExactQuote(sourceText, start, start + phrase.length);
  const wording = "Payment is due within ten days.";
  const watchPair = {
    watch_id: "watch-synthetic-01", revision: 2,
    baseline_version_id: "version-baseline", baseline_source_id: impact.baseline.id, baseline_sha256: impact.baseline.sha256,
    comparison_version_id: "version-comparison", comparison_source_id: impact.comparison.id, comparison_sha256: impact.comparison.sha256,
  };
  const savedDraft = makeDraft({
    watch_pair: watchPair, proposed_wording: wording,
    evidence_anchor: {
      source_id: impact.comparison.id, source_sha256: impact.comparison.sha256,
      start_byte: quote.startByte, byte_length: quote.byteLength, quote_sha256: await sha256Hex(quote.text),
    },
  });
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  const previousDocument = globalThis.document;
  const calls = [];
  let saved = false;
  globalThis.fetch = async (url, init = {}) => {
    const method = init.method ?? "GET";
    calls.push({ url: String(url), method });
    if (url === "/api/v1/watch/correction-drafts" && method === "GET") {
      return new Response(JSON.stringify(saved ? [savedDraft] : []), { status: 200 });
    }
    if (url === "/api/v1/sources/source-comparison" && method === "GET") {
      return new Response(JSON.stringify({ source: impact.comparison, text: sourceText }), { status: 200 });
    }
    if (url === "/api/v1/watch/session-sources" && method === "GET") {
      return new Response(JSON.stringify({ retention: "process_session_only", watches: [{
        id: watchPair.watch_id, state: "active", revision: 2, current_version: 2, last_classification: "changed",
        versions: [
          { version_id: watchPair.baseline_version_id, number: 1, source_id: impact.baseline.id, sha256: impact.baseline.sha256 },
          { version_id: watchPair.comparison_version_id, number: 2, source_id: impact.comparison.id, sha256: impact.comparison.sha256 },
        ],
      }] }), { status: 200 });
    }
    if (method === "POST" && String(url).endsWith("/correction-drafts")) {
      saved = true;
      throw new Error("synthetic proposal response lost");
    }
    throw new Error(`Unexpected request: ${url}`);
  };
  const mounted = mountCorrectionPanel({ impact, sensitiveAuthorizationAvailable: true });
  try {
    let tree = await waitForPanel(mounted, /Synthetic amended payment due date: ten days/);
    findElement(tree, "select").props.onChange({ target: { value: JSON.stringify([assertion.assertion_id, assertion.version]) } });
    tree = mounted.render();
    const root = { textContent: sourceText, contains: () => true };
    findElement(tree, "pre").props.ref.current = root;
    globalThis.window = { getSelection: () => ({
      rangeCount: 1, isCollapsed: false, toString: () => phrase,
      getRangeAt: () => ({ startContainer: root, startOffset: start, endContainer: root, endOffset: start + phrase.length }),
    }) };
    globalThis.document = { createRange: () => ({
      selectNodeContents() {}, setEnd(_target, offset) { this.offset = offset; },
      toString() { return sourceText.slice(0, this.offset); },
    }) };
    findElement(tree, "pre").props.onMouseUp();
    tree = mounted.render();
    findElement(tree, "textarea").props.onChange({ target: { value: wording } });
    tree = mounted.render();
    const create = findButton(tree, "Create session proposal");
    assert.equal(create?.props.disabled, false);
    create.props.onClick();
    create.props.onClick();
    assert.equal(calls.filter((call) => call.url === "/api/v1/watch/session-sources").length, 1,
      "same-render clicks must start one exact Watch-pair read");
    tree = await waitForPanel(mounted, /synthetic proposal response lost/);
    assert.equal(calls.filter((call) => call.method === "POST").length, 1,
      "one ambiguous proposal result must not issue a second create");
    assert.equal(findButton(tree, "Create session proposal")?.props.disabled, true,
      "a lost result consumes the old exact quote and wording");
    findButton(tree, "Refresh status").props.onClick();
    tree = await waitForPanel(mounted, /draft-session-01/);
    const html = renderToStaticMarkup(tree);
    assert.match(html, /Owner review required/);
    assert.match(html, /No accepted assertion or approval changes/);
    assert.equal(calls.filter((call) => call.method === "POST").length, 1);
    assert.ok(calls.every((call) => call.url.startsWith("/api/v1/watch/") || call.url.startsWith("/api/v1/sources/")));
  } finally {
    mounted.close();
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
    globalThis.document = previousDocument;
  }
});

test("pending source and draft responses for comparison A stay hidden after switching to comparison B, then recover on B", async () => {
  const impactA = makeImpact();
  const impactB = makeImpact({
    comparison: { id: "source-comparison-next", sha256: "d".repeat(64) },
    comparison_path: ["source-baseline", "source-comparison-next"],
    affected_assertions: [{ ...assertion, path: ["source-baseline", "source-comparison-next"] }],
  });
  const keyA = panelModule.correctionReviewKey(impactA);
  const keyB = panelModule.correctionReviewKey(impactB);
  assert.notEqual(keyA, keyB);

  const requestA = new AbortController();
  const sourceRequestA = new AbortController();
  let currentImpact = impactA;
  let currentKey = keyA;
  let sourceText = "Comparison A source already shown";
  let sourceDataKey = keyA;
  let sourceError = "";
  const draftA = panelModule.readSafeCorrectionDraft(makeDraft());
  assert.ok(draftA);
  let drafts = [draftA];
  let draftsDataKey = keyA;
  let draftsError = "";
  const formDataKey = keyA;
  let resolveDraftA;
  let rejectSourceA;
  const draftAResponse = new Promise((resolve) => { resolveDraftA = resolve; });
  const sourceAResponse = new Promise((_, reject) => { rejectSourceA = reject; });

  const applyDraftA = draftAResponse.then((payload) => {
    if (!panelModule.canApplyReviewResponse(requestA, requestA, true, keyA, currentKey)) return;
    const safe = panelModule.readSafeCorrectionDraft(payload);
    if (safe && panelModule.draftMatchesCorrectionReview(safe, currentImpact)) drafts = [safe];
  }).catch((cause) => {
    if (panelModule.canApplyReviewResponse(requestA, requestA, true, keyA, currentKey)) draftsError = cause.message;
  });
  const applySourceA = sourceAResponse.then((value) => {
    if (!panelModule.canApplyReviewResponse(sourceRequestA, sourceRequestA, true, keyA, currentKey)) return;
    sourceText = value;
    sourceDataKey = keyA;
  }).catch((cause) => {
    if (panelModule.canApplyReviewResponse(sourceRequestA, sourceRequestA, true, keyA, currentKey)) sourceError = cause.message;
  });

  // A new comparison selection changes the review identity synchronously.
  // Existing A state is hidden before the new source or impact request settles.
  currentImpact = impactB;
  currentKey = keyB;
  const visibleSource = () => panelModule.hasCurrentCorrectionReviewData(sourceDataKey, currentKey) ? sourceText : null;
  const visibleDrafts = () => panelModule.hasCurrentCorrectionReviewData(draftsDataKey, currentKey)
    ? drafts.filter((draft) => panelModule.draftMatchesCorrectionReview(draft, currentImpact))
    : [];
  assert.equal(visibleSource(), null);
  assert.deepEqual(visibleDrafts(), []);
  assert.equal(panelModule.hasCurrentCorrectionReviewData(formDataKey, currentKey), false);
  assert.equal(panelModule.correctionReviewReadyForCreate(formDataKey, sourceDataKey, currentKey), false);

  // Simulate requests that ignore abort: a stale A list success and a stale
  // source error must not replace state or surface against the selected B pair.
  resolveDraftA(makeDraft());
  rejectSourceA(new Error("Comparison A source request failed"));
  await Promise.all([applyDraftA, applySourceA]);
  assert.equal(visibleSource(), null);
  assert.deepEqual(visibleDrafts(), []);
  assert.equal(sourceError, "");
  assert.equal(draftsError, "");
  assert.equal(panelModule.correctionReviewReadyForCreate(formDataKey, sourceDataKey, currentKey), false);

  // Current B responses recover the panel, while the prior A draft remains
  // mismatched by its exact comparison and path binding.
  const requestB = new AbortController();
  const draftB = panelModule.readSafeCorrectionDraft(makeDraft({
    comparison: impactB.comparison,
    comparison_path: impactB.comparison_path,
    assertion_path: impactB.affected_assertions[0].path,
    evidence_anchor: {
      source_id: impactB.comparison.id,
      source_sha256: impactB.comparison.sha256,
      start_byte: 22,
      byte_length: 18,
      quote_sha256: "e".repeat(64),
    },
  }));
  assert.ok(draftB);
  if (panelModule.canApplyReviewResponse(requestB, requestB, true, keyB, currentKey)) {
    sourceText = "Comparison B source is current";
    sourceDataKey = keyB;
    drafts = [draftB];
    draftsDataKey = keyB;
  }
  assert.equal(visibleSource(), "Comparison B source is current");
  assert.deepEqual(visibleDrafts().map((draft) => draft.id), [draftB.id]);
  assert.equal(panelModule.draftMatchesCorrectionReview(draftA, currentImpact), false);
  assert.equal(panelModule.correctionReviewReadyForCreate(keyB, keyB, currentKey), true);
});

test("session drafts display only for the exact current pair and affected assertion version", () => {
  const impact = makeImpact();
  assert.equal(panelModule.draftMatchesCorrectionReview(panelModule.readSafeCorrectionDraft(makeDraft()), impact), true);
  assert.equal(panelModule.draftMatchesCorrectionReview(panelModule.readSafeCorrectionDraft(makeDraft({
    comparison_path: ["source-baseline", "old-lineage", "source-comparison"],
  })), impact), false);
  assert.equal(panelModule.draftMatchesCorrectionReview(panelModule.readSafeCorrectionDraft(makeDraft({
    comparison: { id: "older-comparison", sha256: "e".repeat(64) },
  })), impact), false);
  assert.equal(panelModule.draftMatchesCorrectionReview(panelModule.readSafeCorrectionDraft(makeDraft({ assertion_version: 2 })), impact), false);
  assert.equal(panelModule.draftMatchesCorrectionReview(panelModule.readSafeCorrectionDraft(makeDraft({
    assertion_path: ["source-baseline", "other-source", "source-comparison"],
  })), impact), false);
  assert.equal(panelModule.draftMatchesCorrectionReview({
    ...panelModule.readSafeCorrectionDraft(makeDraft()),
    evidence_anchor: { ...makeDraft().evidence_anchor, source_id: "source-other-version" },
  }, impact), false);
});

async function sha256Hex(value) {
  const bytes = typeof value === "string" ? new TextEncoder().encode(value) : new TextEncoder().encode(JSON.stringify(value));
  const digest = await globalThis.crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

async function makeCorrectionReviewOptions(draft, overrides = {}) {
  const wordingDigest = await sha256Hex(draft.proposed_wording);
  const payload = {
    draft_id: draft.id,
    decision: "reject",
    proposed_wording_sha256: wordingDigest,
    effect: "reject proposal only; accepted assertion, history, approvals, and provider state remain unchanged",
  };
  const evidence = {
    ...(draft.watch_pair ? { watch_pair: draft.watch_pair } : {}),
    baseline: draft.baseline,
    comparison: draft.comparison,
    assertion_id: draft.assertion_id,
    assertion_version: draft.assertion_version,
    assertion_sha256: "f".repeat(64),
    assertion_source_id: draft.assertion_source_id,
    assertion_source_sha256: draft.assertion_source_sha256,
    assertion_path: draft.assertion_path,
    comparison_path: draft.comparison_path,
    lineage_history_sha256: draft.lineage_history_sha256,
    evidence_anchor: draft.evidence_anchor,
  };
  const action = {
    action_id: `watch-correction:${draft.id}:reject`,
    operation: "watch.correction.reject",
    account_identity: `assertion:${draft.assertion_id}`,
    payload_sha256: await sha256Hex(payload),
    evidence_sha256: await sha256Hex(evidence),
    policy_id: "bhg.watch.correction-disposition.v1",
    policy_version: 1,
  };
  return {
    ceremony_id: "challenge-correction-01",
    action,
    action_sha256: await sha256Hex(`BHG-OWNER-ACTION-V1\n${JSON.stringify(action)}`),
    options: { publicKey: { challenge: "AQID" } },
    payload,
    evidence,
    expires_at: new Date(Date.now() + 60_000).toISOString(),
    ...overrides,
  };
}

test("exact rejection options are digest-checked against the source pair, assertion, lineage, anchor and wording", async () => {
  const draft = panelModule.readSafeCorrectionDraft(makeDraft());
  assert.ok(draft);
  const options = await makeCorrectionReviewOptions(draft);
  assert.equal(await panelModule.correctionReviewOptionsMatchDraft(options, draft), true);

  const staleEvidence = structuredClone(options);
  staleEvidence.evidence.evidence_anchor.start_byte += 1;
  assert.equal(await panelModule.correctionReviewOptionsMatchDraft(staleEvidence, draft), false);
  const wrongAction = structuredClone(options);
  wrongAction.action.action_id = "watch-correction:another-draft:reject";
  assert.equal(await panelModule.correctionReviewOptionsMatchDraft(wrongAction, draft), false);
  const expired = await makeCorrectionReviewOptions(draft, { expires_at: new Date(Date.now() - 1_000).toISOString() });
  assert.equal(await panelModule.correctionReviewOptionsMatchDraft(expired, draft), false);
  assert.equal(await panelModule.correctionReviewOptionsMatchDraft(options, { ...draft, proposed_wording: "different proposal" }), false);
});

test("pending proposal offers exact rejection review, blocks acceptance and explains its durable proof gap", () => {
  const draft = panelModule.readSafeCorrectionDraft(makeDraft());
  assert.ok(draft);
  const html = renderToStaticMarkup(React.createElement(panelModule.WatchCorrectionDraftCard, {
    draft,
    sensitiveAuthorizationAvailable: true,
  }));
  assert.match(html, /Review exact rejection/);
  assert.match(html, /Acceptance is unavailable until the evidence service can atomically retain exact owner proof/);
  assert.doesNotMatch(html, />\s*Accept(?: proposal)?\s*</);
  assert.doesNotMatch(html, />\s*Send\s*</);
});

test("packaged Watch rejection keeps certificate refusal distinct from cancellation", () => {
  const certificate = new Error("BHG Windows security handoff failed: WebAuthn is not supported on sites with TLS certificate errors.");
  certificate.name = "NotAllowedError";
  const certificateMessage = panelModule.correctionRejectionFailureMessage(certificate);
  assert.match(certificateMessage, /BHG origin has a TLS certificate error/);
  assert.match(certificateMessage, /No authenticator assertion was sent and no correction disposition was recorded/);
  assert.doesNotMatch(certificateMessage, /canceled or timed out/i);

  const canceled = new Error("BHG Windows security handoff failed: The owner canceled the Windows Security prompt.");
  canceled.name = "AbortError";
  const canceledMessage = panelModule.correctionRejectionFailureMessage(canceled);
  assert.match(canceledMessage, /Authenticator confirmation was canceled or timed out/);
  assert.match(canceledMessage, /No correction disposition was recorded/);
  assert.doesNotMatch(canceledMessage, /TLS certificate error/);

  const unrelated = new Error("Synthetic broker transport failure.");
  assert.equal(panelModule.correctionRejectionFailureMessage(unrelated), unrelated.message,
    "unexpected outcomes retain their specific diagnostic instead of being presented as cancellation");
});

test("packaged Watch rejection reports the broker TLS refusal and never records a disposition", async () => {
  const draft = panelModule.readSafeCorrectionDraft(makeDraft());
  assert.ok(draft);
  const options = await makeCorrectionReviewOptions(draft);
  const originalFetch = globalThis.fetch;
  const originalWindow = globalThis.window;
  const originalNavigator = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  const calls = [];
  const handoffId = "A".repeat(43);
  globalThis.window = {
    PublicKeyCredential: function PublicKeyCredential() {},
    location: { origin: "http://localhost:8787", search: "" },
    atob: globalThis.atob,
    btoa: globalThis.btoa,
    setTimeout,
  };
  Object.defineProperty(globalThis, "navigator", {
    configurable: true,
    value: { credentials: { get: async () => { throw new Error("packaged path must use the broker"); } } },
  });
  globalThis.fetch = async (url, init = {}) => {
    const method = init.method ?? "GET";
    calls.push({ url: String(url), method });
    if (url === `/api/v1/watch/correction-drafts/${draft.id}/review/options`) {
      return new Response(JSON.stringify(options), { status: 200 });
    }
    if (url === "/api/v1/_broker/owner-webauthn/start") {
      return new Response(JSON.stringify({ handoff_id: handoffId }), { status: 202 });
    }
    if (url === `/api/v1/_broker/owner-webauthn/result/${handoffId}`) {
      return new Response(JSON.stringify({
        status: "failed",
        error_name: "NotAllowedError",
        error: "WebAuthn is not supported on sites with TLS certificate errors.",
      }), { status: 200 });
    }
    if (url === `/api/v1/watch/correction-drafts/${draft.id}/review/cancel`) {
      return new Response(JSON.stringify({ status: "cancelled" }), { status: 200 });
    }
    throw new Error(`Unexpected synthetic route: ${url}`);
  };
  const mounted = mountCorrectionPanel({ draft, sensitiveAuthorizationAvailable: true }, panelModule.WatchCorrectionDraftCard);
  try {
    findButton(mounted.render(), "Review exact rejection")?.props.onClick();
    let tree = await waitForPanel(mounted, /Exact action from the service/);
    findElement(tree, "input")?.props.onChange({ target: { checked: true } });
    tree = mounted.render();
    const reject = findButton(tree, "Reject with Windows Hello or FIDO");
    assert.ok(reject, "the exact rejection action is available after checking its confirmation");
    assert.equal(reject.props.disabled, false);
    reject.props.onClick();
    try {
      tree = await waitForPanel(mounted, /BHG origin has a TLS certificate error/);
    } catch {
      assert.fail(`no certificate feedback; calls=${JSON.stringify(calls)}; rendered=${renderToStaticMarkup(mounted.render())}`);
    }
    const html = renderToStaticMarkup(tree);
    assert.match(html, /No authenticator assertion was sent and no correction disposition was recorded/);
    assert.doesNotMatch(html, /canceled or timed out/i);
    assert.deepEqual(calls.map(({ url, method }) => ({ url, method })), [
      { url: `/api/v1/watch/correction-drafts/${draft.id}/review/options`, method: "POST" },
      { url: "/api/v1/_broker/owner-webauthn/start", method: "POST" },
      { url: `/api/v1/_broker/owner-webauthn/result/${handoffId}`, method: "GET" },
      { url: `/api/v1/watch/correction-drafts/${draft.id}/review/cancel`, method: "POST" },
    ]);
    assert.equal(calls.some(({ url }) => /\/review\/complete|\/dispatch|\/send|\/payment|paypal/i.test(url)), false);
  } finally {
    mounted.close();
    globalThis.fetch = originalFetch;
    globalThis.window = originalWindow;
    if (originalNavigator) Object.defineProperty(globalThis, "navigator", originalNavigator);
    else delete globalThis.navigator;
  }
});

test("mounted correction challenge hides an earlier draft's action before changed-proposal effects run", async () => {
  const firstDraft = panelModule.readSafeCorrectionDraft(makeDraft());
  const nextDraft = panelModule.readSafeCorrectionDraft(makeDraft({
    id: "draft-session-02", proposed_wording: "Payment is due within thirty days.",
  }));
  assert.ok(firstDraft && nextDraft);
  const firstOptions = await makeCorrectionReviewOptions(firstDraft);
  const originalFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (url, init = {}) => {
    calls.push({ url: String(url), method: init.method ?? "GET" });
    if (url === `/api/v1/watch/correction-drafts/${firstDraft.id}/review/options`) {
      return new Response(JSON.stringify(firstOptions), { status: 200 });
    }
    if (url === `/api/v1/watch/correction-drafts/${nextDraft.id}/review/options`) {
      return new Response(JSON.stringify({ error: "challenge unavailable" }), { status: 503 });
    }
    throw new Error(`Unexpected synthetic route: ${url}`);
  };
  const mounted = mountCorrectionPanel({ draft: firstDraft, sensitiveAuthorizationAvailable: true },
    panelModule.WatchCorrectionDraftCard);
  try {
    const oldPrepare = findButton(mounted.render(), "Review exact rejection");
    oldPrepare?.props.onClick();
    const first = await waitForPanel(mounted, /Exact action from the service/);
    assert.match(renderToStaticMarkup(first), /watch-correction:draft-session-01:reject/);

    mounted.update({ draft: nextDraft, sensitiveAuthorizationAvailable: true });
    const changed = mounted.render();
    const changedHTML = renderToStaticMarkup(changed);
    assert.match(changedHTML, /draft-session-02/);
    assert.doesNotMatch(changedHTML, /Exact action from the service|watch-correction:draft-session-01:reject/);
    assert.equal(findButton(changed, "Reject with Windows Hello or FIDO"), null);
    assert.equal(findButton(changed, "Review exact rejection")?.props.disabled, true,
      "changed proposal waits for its own review state before preparing another challenge");
    oldPrepare?.props.onClick();
    assert.equal(calls.length, 1, "captured proposal-A handler cannot request another challenge after selection changes");

    const fresh = mounted.render();
    assert.equal(findButton(fresh, "Review exact rejection")?.props.disabled, false);
    findButton(fresh, "Review exact rejection")?.props.onClick();
    const failed = await waitForPanel(mounted, /challenge unavailable/);
    assert.doesNotMatch(renderToStaticMarkup(failed), /Exact action from the service|watch-correction:draft-session-01:reject/);
    assert.deepEqual(calls, [
      { url: `/api/v1/watch/correction-drafts/${firstDraft.id}/review/options`, method: "POST" },
      { url: `/api/v1/watch/correction-drafts/${nextDraft.id}/review/options`, method: "POST" },
    ]);
    assert.equal(calls.some(({ url }) => /\/review\/complete|\/dispatch|\/send|\/payment|paypal/i.test(url)), false);
  } finally {
    mounted.close();
    globalThis.fetch = originalFetch;
  }
});

test("rejected proposal requires a complete exact-action receipt and renders session-only outcome", () => {
  const proof = {
    action_sha256: "1".repeat(64),
    challenge_id: "challenge-correction-01",
    credential_sha256: "2".repeat(64),
    verified_at: "2026-11-05T12:00:00.000Z",
    expires_at: "2026-11-05T12:02:00.000Z",
  };
  const rejectedValue = makeDraft({
    status: "rejected",
    review_disposition: "rejected",
    reviewed_at: "2026-11-05T12:01:00.000Z",
    review_action_sha256: proof.action_sha256,
    review_action_evidence: proof,
  });
  const rejected = panelModule.readSafeCorrectionDraft(rejectedValue);
  assert.ok(rejected);
  const html = renderToStaticMarkup(React.createElement(panelModule.WatchCorrectionDraftCard, {
    draft: rejected,
    sensitiveAuthorizationAvailable: true,
  }));
  assert.match(html, /Rejected by owner/);
  assert.match(html, /no accepted assertion, evidence history, approval, or provider state changed/);
  assert.doesNotMatch(html, /Review exact rejection/);
  assert.equal(panelModule.readSafeCorrectionDraft({ ...rejectedValue, review_action_evidence: { ...proof, action_sha256: "3".repeat(64) } }), null);
  assert.equal(panelModule.readSafeCorrectionDraft({ ...rejectedValue, review_action_evidence: undefined }), null);
});

test("rejection response must match the fresh action challenge and exact proposal", async () => {
  const draft = panelModule.readSafeCorrectionDraft(makeDraft());
  assert.ok(draft);
  const options = await makeCorrectionReviewOptions(draft);
  const rejected = makeDraft({
    status: "rejected",
    review_disposition: "rejected",
    reviewed_at: "2026-11-05T12:01:00.000Z",
    review_action_sha256: options.action_sha256,
    review_action_evidence: {
      action_sha256: options.action_sha256,
      challenge_id: options.ceremony_id,
      credential_sha256: "2".repeat(64),
      verified_at: "2026-11-05T12:00:00.000Z",
      expires_at: "2026-11-05T12:02:00.000Z",
    },
  });
  assert.equal(panelModule.rejectedCorrectionResponseMatches(rejected, draft, options), true);
  assert.equal(panelModule.rejectedCorrectionResponseMatches({ ...rejected, id: "other-draft" }, draft, options), false);
  assert.equal(panelModule.rejectedCorrectionResponseMatches({ ...rejected, provider_writes_enabled: true }, draft, options), false);
});

test("exact quote binding uses UTF-8 offsets and rejects malformed, invalid, or ambiguous selections", () => {
  const text = "Préface 🐝 — exact clause; exact clause";
  const start = text.indexOf("exact clause");
  const selected = panelModule.selectExactQuote(text, start, start + "exact clause".length);
  assert.deepEqual(selected, {
    text: "exact clause",
    startByte: new TextEncoder().encode(text.slice(0, start)).length,
    byteLength: new TextEncoder().encode("exact clause").length,
    unique: false,
  });
  assert.equal(panelModule.selectExactQuote(text, text.lastIndexOf("exact clause"), text.length).unique, false);
  assert.equal(panelModule.selectExactQuote(text, -1, 2), null);
  assert.equal(panelModule.selectExactQuote(text, 4, 4), null);
  assert.equal(panelModule.selectExactQuote("bad\ud800text", 0, 3), null);

  const uniqueText = "Préface 🐝 — unique clause";
  const uniqueStart = uniqueText.indexOf("unique clause");
  assert.equal(panelModule.selectExactQuote(uniqueText, uniqueStart, uniqueText.length).unique, true);
});

test("selected latest-source passage stays visibly cited and a substituted quote digest cannot confirm a proposal", async () => {
  const impact = makeImpact();
  const passage = "Synthetic amendment: USD 60.00 per hour begins June 1.";
  const phrase = "USD 60.00 per hour";
  const start = passage.indexOf(phrase);
  const quote = panelModule.selectExactQuote(passage, start, start + phrase.length);
  assert.ok(quote?.unique);
  const citation = renderToStaticMarkup(React.createElement(panelModule.WatchSelectedCorrectionCitation, {
    source: impact.comparison, quote,
  }));
  assert.match(citation, /Unique exact quote selected/);
  assert.match(citation, /source-comparison/);
  assert.match(citation, new RegExp(`SHA-256 ${"b".repeat(64)}`));
  assert.match(citation, new RegExp(`UTF-8 byte offset ${quote.startByte} \/ ${quote.byteLength} bytes`));
  assert.match(citation, /USD 60\.00 per hour/);
  assert.doesNotMatch(citation, /Synthetic amendment:/);

  const assertionRef = impact.affected_assertions[0];
  const wording = "Payment is due within ten days.";
  const anchor = {
    source_id: impact.comparison.id,
    source_sha256: impact.comparison.sha256,
    start_byte: quote.startByte,
    byte_length: quote.byteLength,
    quote_sha256: await sha256Hex(quote.text),
  };
  const exact = makeDraft({ proposed_wording: wording, evidence_anchor: anchor });
  const accepted = await panelModule.exactCreatedCorrectionDraft(exact, impact, assertionRef, quote, wording);
  assert.equal(accepted?.status, "pending_owner_review");
  assert.equal(accepted?.evidence_anchor.quote_sha256, anchor.quote_sha256);
  assert.equal(await panelModule.exactCreatedCorrectionDraft(makeDraft({
    proposed_wording: wording, evidence_anchor: { ...anchor, quote_sha256: "c".repeat(64) },
  }), impact, assertionRef, quote, wording), null);
  assert.equal(await panelModule.exactCreatedCorrectionDraft(makeDraft({
    proposed_wording: wording, status: "stale", evidence_anchor: anchor,
  }), impact, assertionRef, quote, wording), null);
  assert.equal(await panelModule.exactCreatedCorrectionDraft(makeDraft({
    proposed_wording: wording, evidence_anchor: { ...anchor, source_id: "source-older-version" },
  }), impact, assertionRef, quote, wording), null);
});

test("A-B-A latest Watch pair binds a proposal; missing, duplicate, or advanced pairs deny", async () => {
  const impact = makeImpact();
  const version = (id, number, sourceID, sha256) => ({
    version_id: id, number, source_id: sourceID, sha256,
  });
  const watch = {
    id: "watch-synthetic-01", state: "active", revision: 3, current_version: 3,
    last_classification: "changed",
    versions: [
      version("version-prior-a", 1, "source-prior-a", "b".repeat(64)),
      version("version-b", 2, impact.baseline.id, impact.baseline.sha256),
      version("version-reverted-a", 3, impact.comparison.id, impact.comparison.sha256),
    ],
  };
  const registry = { retention: "process_session_only", watches: [watch] };
  const pair = panelModule.latestWatchPairForCorrection(registry, impact);
  assert.deepEqual(pair, {
    watch_id: watch.id, revision: 3,
    baseline_version_id: "version-b", baseline_source_id: impact.baseline.id,
    baseline_sha256: impact.baseline.sha256,
    comparison_version_id: "version-reverted-a", comparison_source_id: impact.comparison.id,
    comparison_sha256: impact.comparison.sha256,
  });
  assert.equal(panelModule.latestWatchPairForCorrection({ ...registry, watches: [] }, impact), null);
  assert.equal(panelModule.latestWatchPairForCorrection({ ...registry, watches: [watch, { ...watch, id: "watch-synthetic-02" }] }, impact), null);
  assert.equal(panelModule.latestWatchPairForCorrection({ ...registry, watches: [{ ...watch, state: "paused" }] }, impact), null);
  assert.equal(panelModule.latestWatchPairForCorrection({ ...registry, watches: [{
    ...watch, revision: 4, current_version: 4,
    versions: [...watch.versions, version("version-later", 4, "source-later", "d".repeat(64))],
  }] }, impact), null);
  assert.equal(panelModule.latestWatchPairForCorrection({ ...registry, watches: [{ ...watch, revision: 3.5 }] }, impact), null);

  const passage = "Synthetic amendment: USD 60.00 per hour begins June 1.";
  const phrase = "USD 60.00 per hour";
  const start = passage.indexOf(phrase);
  const quote = panelModule.selectExactQuote(passage, start, start + phrase.length);
  assert.ok(quote?.unique);
  const wording = "Payment is due within ten days.";
  const anchor = {
    source_id: impact.comparison.id, source_sha256: impact.comparison.sha256,
    start_byte: quote.startByte, byte_length: quote.byteLength, quote_sha256: await sha256Hex(quote.text),
  };
  const draft = makeDraft({ watch_pair: pair, proposed_wording: wording, evidence_anchor: anchor });
  assert.equal((await panelModule.exactCreatedCorrectionDraft(draft, impact, impact.affected_assertions[0], quote, wording, pair))?.status, "pending_owner_review");
  assert.equal(await panelModule.exactCreatedCorrectionDraft(makeDraft({ ...draft, watch_pair: { ...pair, revision: 4 } }),
    impact, impact.affected_assertions[0], quote, wording, pair), null);
  assert.equal(await panelModule.exactCreatedCorrectionDraft(makeDraft({ ...draft, watch_pair: undefined }),
    impact, impact.affected_assertions[0], quote, wording, pair), null);
  assert.equal(panelModule.readSafeCorrectionDraft(makeDraft({ ...draft, watch_pair: { ...pair, baseline_version_id: "" } })), null);
  const rendered = renderToStaticMarkup(React.createElement(panelModule.WatchCorrectionDraftCard, { draft }));
  assert.match(rendered, /Recorded Watch watch-synthetic-01 \/ revision 3 \/ baseline version version-b \/ comparison version version-reverted-a/);

  const options = await makeCorrectionReviewOptions(draft);
  assert.equal(await panelModule.correctionReviewOptionsMatchDraft(options, draft), true);
  const wrongPairOptions = await makeCorrectionReviewOptions({ ...draft, watch_pair: { ...pair, revision: 4 } });
  assert.equal(await panelModule.correctionReviewOptionsMatchDraft(wrongPairOptions, draft), false);
});
