import assert from "node:assert/strict";
import test, { after } from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";
import { fileURLToPath } from "node:url";

const appRoot = fileURLToPath(new URL("../../", import.meta.url));
let viteServer;
let ProtectorTwinBeliefPanel;
let ProtectorTwinBeliefWorkspace;
let ProtectorTwinBeliefReadout;
let ProtectorTwinRetirementControls;
let protectorTwinLookupURL;
let protectorTwinFailureState;
let protectorTwinResponseMatchesSelection;
let protectorTwinRetractionURL;
let protectorTwinRetractionResponseMatches;
let protectorTwinRetirementNotice;
let protectorTwinRetirementConfirmation;
let submitProtectorTwinRetraction;
let protectorTwinSelectionKey;
let protectorTwinAssertionSetKey;
let protectorTwinVisibleLookup;
let protectorTwinRequestIsCurrent;
let readProtectorTwinLookup;
let protectorTwinRetractionReviewKey;

async function loadComponent() {
  if (!viteServer) {
    viteServer = await createServer({
      root: appRoot,
      configFile: fileURLToPath(new URL("../../vite.config.ts", import.meta.url)),
      appType: "custom",
      server: { middlewareMode: true, ws: false },
    });
    ({ default: ProtectorTwinBeliefPanel, ProtectorTwinBeliefWorkspace, ProtectorTwinBeliefReadout, ProtectorTwinRetirementControls, protectorTwinLookupURL, protectorTwinFailureState, protectorTwinResponseMatchesSelection, protectorTwinRetractionURL, protectorTwinRetractionResponseMatches, protectorTwinRetirementNotice, protectorTwinRetirementConfirmation, submitProtectorTwinRetraction, protectorTwinSelectionKey, protectorTwinAssertionSetKey, protectorTwinVisibleLookup, protectorTwinRequestIsCurrent, readProtectorTwinLookup, protectorTwinRetractionReviewKey } =
      await viteServer.ssrLoadModule("/src/components/ProtectorTwinBeliefPanel.tsx"));
  }
}

async function renderPanel(assertion) {
  await loadComponent();
  return renderToStaticMarkup(createElement(ProtectorTwinBeliefPanel, {
    assertion, assertionSetKey: protectorTwinAssertionSetKey(assertion ? [assertion] : []),
  }));
}

async function renderReadout(props) {
  await loadComponent();
  return renderToStaticMarkup(createElement(ProtectorTwinBeliefReadout, props));
}

async function renderRetirementControls(props) {
  await loadComponent();
  return renderToStaticMarkup(createElement(ProtectorTwinRetirementControls, props));
}

after(async () => {
  await viteServer?.close();
});

const selection = {
  id: "assertion-synthetic-4",
  version: 2,
  predicate: "Synthetic monthly cap",
  effectiveDate: "2026-11-03",
};

function result(overrides = {}) {
  return {
    data_boundary: "process_session_only",
    effective_date: "2026-11-03",
    current_for_effective_date: true,
    conflict: false,
    assertion: {
      id: "assertion-synthetic-4",
      version: 2,
      predicate: "Synthetic monthly cap",
      value: "$125.00",
      owner_validation: "accepted_by_owner",
      valid_from: "2026-11-01",
      valid_until: "2026-12-01",
      recorded_at: "2026-11-02T12:30:00Z",
      evidence_span_id: "span-synthetic-9",
      assertion_sha256: "a".repeat(64),
    },
    source: {
      source_id: "source-synthetic-3",
      filename: "synthetic-agreement.txt",
      content_type: "text/plain",
      byte_length: 800,
      source_sha256: "b".repeat(64),
      extraction_state: "extracted",
    },
    evidence_span: {
      span_id: "span-synthetic-9",
      source_id: "source-synthetic-3",
      start_byte: 210,
      end_byte: 258,
      quote_sha256: "c".repeat(64),
      quote_included: false,
    },
    assertion_trust_boundary: "Owner-recorded interpretation; not independent proof or permission.",
    quote_trust_boundary: "Untrusted imported source text.",
    no_external_send: true,
    ...overrides,
  };
}

test("Twin lookup is bound to the exact assertion and required date, with quote opt-in only", async () => {
  await loadComponent();
  const html = await renderPanel(selection);

  assert.match(html, /Why BHG holds this belief/);
  assert.match(html, /Inspect Twin history/);
  assert.match(html, /not recovered after restart/);
  assert.match(html, /assertion-synthetic-4 · v2/);
  assert.match(html, /Effective on 2026-11-03/);
  assert.match(html, /current process session/);
  assert.match(html, /protected storage and deletion qualification remain open/);
  assert.match(html, /<input type="checkbox"/);
  assert.doesNotMatch(html, /<input type="checkbox" checked=/);
  assert.match(html, /<button type="button">Inspect current evidence<\/button>/);
  assert.equal(protectorTwinLookupURL(selection, false), "/api/v1/context/assertions/assertion-synthetic-4?effective_date=2026-11-03");
  assert.equal(protectorTwinLookupURL(selection, true), "/api/v1/context/assertions/assertion-synthetic-4?effective_date=2026-11-03&include_quote=true");
});

test("cancelled retirement makes no request and the exact confirmation includes source-preservation language", async () => {
  await loadComponent();
  const confirming = protectorTwinRetirementConfirmation("begin");
  const confirmationHTML = await renderRetirementControls({
    assertion: { id: selection.id, version: selection.version, predicate: selection.predicate, value: "$125.00" },
    assertionSHA256: "a".repeat(64),
    sourceSHA256: "b".repeat(64),
    confirmationOpen: confirming.open,
    confirmed: confirming.confirmed,
    busy: false,
    onBegin() {},
    onConfirmed() {},
    onConfirm() {},
    onCancel() {},
  });
  assert.match(confirmationHTML, /Exact action: retire <strong>assertion-synthetic-4 v2<\/strong>/);
  assert.match(confirmationHTML, /Reviewed assertion digest: <code>a{64}<\/code>/);
  assert.match(confirmationHTML, /Reviewed source digest: <code>b{64}<\/code>/);
  assert.match(confirmationHTML, /source, assertion, and prior history will remain/);
  assert.match(confirmationHTML, /does not erase them or undo anything already shared/);
  assert.match(confirmationHTML, /<button[^>]*disabled="">Confirm retirement<\/button>/);
  assert.match(confirmationHTML, />Cancel<\/button>/);

  const cancelled = protectorTwinRetirementConfirmation("cancel");
  let requestCount = 0;
  const outcome = await submitProtectorTwinRetraction(selection, result(), cancelled.confirmed, async () => {
    requestCount += 1;
    throw new Error("cancel must never reach the owner-gated route");
  });

  assert.deepEqual(cancelled, { open: false, confirmed: false });
  assert.deepEqual(outcome, { status: "cancelled" });
  assert.equal(requestCount, 0);
  const html = await renderPanel(selection);
  assert.match(html, /Owner-gated/);
  assert.match(html, /retire that exact version from current use/);
  assert.match(html, /source and historical claim remain/);
  assert.match(html, /not erasure or recall/);
});

test("retirement rechecks exact ID, version, and reviewed digests before the confirmed request", async () => {
  await loadComponent();
  let captured;
  const receipt = {
    assertion_id: selection.id,
    assertion_version: selection.version,
    retracted_at: "2026-11-04T15:20:00Z",
  };
  let call = 0;
  const outcome = await submitProtectorTwinRetraction(selection, result(), true, async (url, init) => {
    call += 1;
    if (call === 1) {
      captured = { preflightURL: url, preflightInit: init };
      return { ok: true, status: 200, json: async () => result() };
    }
    captured = { ...captured, url, init };
    return { ok: true, status: 200, json: async () => receipt };
  });

  assert.deepEqual(outcome, { status: "retired", receipt });
  assert.equal(captured.preflightURL, "/api/v1/context/assertions/assertion-synthetic-4?effective_date=2026-11-03");
  assert.equal(captured.preflightInit.method, "GET");
  assert.equal(captured.preflightInit.credentials, "same-origin");
  assert.equal(captured.preflightInit.cache, "no-store");
  assert.deepEqual(captured.preflightInit.headers, { Accept: "application/json" });
  assert.equal(captured.url, "/api/v1/assertions/assertion-synthetic-4/retraction");
  assert.equal(captured.init.method, "POST");
  assert.equal(captured.init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(captured.init.body), {
    version: selection.version,
    confirm: true,
    assertion_sha256: "a".repeat(64),
    source_sha256: "b".repeat(64),
  });
  assert.doesNotMatch(captured.init.body, /effectiveDate|predicate|value|quote/);
  assert.deepEqual(protectorTwinRetirementNotice(receipt),
    "Retired assertion-synthetic-4 v2 from current use at 2026-11-04T15:20:00Z. The source, assertion, and prior session history remain; this append-only event is not erasure or recall of anything already shared.");
});

test("retirement refuses a changed source or assertion digest without issuing the retraction request", async () => {
  await loadComponent();
  for (const [label, changed] of [
    ["source digest", result({ source: { ...result().source, source_sha256: "d".repeat(64) } })],
    ["assertion digest", result({ assertion: { ...result().assertion, assertion_sha256: "e".repeat(64) } })],
    ["assertion version", result({ assertion: { ...result().assertion, version: selection.version + 1 } })],
  ]) {
    let calls = 0;
    const outcome = await submitProtectorTwinRetraction(selection, result(), true, async () => {
      calls += 1;
      return { ok: true, status: 200, json: async () => changed };
    });
    assert.equal(outcome.status, "stale", label);
    assert.match(outcome.message, /changed since review|could not re-confirm/);
    assert.equal(calls, 1, `${label} must stop before the retraction POST`);
  }
});

test("retirement refuses changed span provenance without issuing the retraction request", async () => {
  await loadComponent();
  for (const [label, changed] of [
    ["span start", result({ evidence_span: { ...result().evidence_span, start_byte: 211 } })],
    ["span end", result({ evidence_span: { ...result().evidence_span, end_byte: 257 } })],
    ["quote digest", result({ evidence_span: { ...result().evidence_span, quote_sha256: "d".repeat(64) } })],
  ]) {
    let calls = 0;
    const outcome = await submitProtectorTwinRetraction(selection, result(), true, async (_url, init) => {
      calls += 1;
      assert.equal(init.method, "GET", `${label} must fail at the fresh read`);
      return { ok: true, status: 200, json: async () => changed };
    });
    assert.equal(outcome.status, "stale", label);
    assert.match(outcome.message, /changed since review/);
    assert.equal(calls, 1, `${label} must stop before the retraction POST`);
  }
});

test("server digest-precondition conflict is shown as a stale review with no retirement recorded", async () => {
  await loadComponent();
  let call = 0;
  const outcome = await submitProtectorTwinRetraction(selection, result(), true, async (_url, init) => {
    call += 1;
    if (init.method === "GET") return { ok: true, status: 200, json: async () => result() };
    return { ok: false, status: 409, json: async () => ({ error: "assertion or source digest changed since review" }) };
  });
  assert.equal(call, 2);
  assert.equal(outcome.status, "stale");
  assert.match(outcome.message, /BHG recorded no retirement/);
  assert.match(outcome.message, /refresh and review the current evidence/);
});

test("retirement recheck omits quote content and abandons a confirmation invalidated during the read", async () => {
  await loadComponent();
  const quotedReview = result({ evidence_span: { ...result().evidence_span, quote_included: true, quote: "Synthetic private passage" } });
  let calls = 0;
  const abandoned = await submitProtectorTwinRetraction(selection, quotedReview, true, async (url, init) => {
    calls += 1;
    assert.equal(url, "/api/v1/context/assertions/assertion-synthetic-4?effective_date=2026-11-03");
    assert.equal(init.method, "GET");
    assert.equal(init.cache, "no-store");
    assert.equal("body" in init, false);
    return { ok: true, status: 200, json: async () => result() };
  }, () => false);
  assert.equal(abandoned.status, "stale");
  assert.match(abandoned.message, /confirmation changed during the evidence check/);
  assert.equal(calls, 1, "invalidated confirmation must stop before POST");
});

test("retirement confirmation key binds exact assertion and source provenance", async () => {
  await loadComponent();
  const initial = protectorTwinRetractionReviewKey(result());
  assert.notEqual(initial, protectorTwinRetractionReviewKey(result({ source: { ...result().source, source_sha256: "d".repeat(64) } })));
  assert.notEqual(initial, protectorTwinRetractionReviewKey(result({ assertion: { ...result().assertion, assertion_sha256: "e".repeat(64) } })));
  assert.notEqual(initial, protectorTwinRetractionReviewKey(result({ assertion: { ...result().assertion, version: selection.version + 1 } })));
  assert.notEqual(initial, protectorTwinRetractionReviewKey(result({ evidence_span: { ...result().evidence_span, start_byte: 211 } })));
  assert.notEqual(initial, protectorTwinRetractionReviewKey(result({ evidence_span: { ...result().evidence_span, end_byte: 257 } })));
  assert.notEqual(initial, protectorTwinRetractionReviewKey(result({ evidence_span: { ...result().evidence_span, quote_sha256: "d".repeat(64) } })));
});

test("retirement refuses an unavailable or malformed preflight without mutating history", async () => {
  await loadComponent();
  let postCount = 0;
  const unavailable = await submitProtectorTwinRetraction(selection, result(), true, async (_url, init) => {
    if (init.method === "POST") postCount += 1;
    return { ok: false, status: 409, json: async () => ({ error: "assertion source changed" }) };
  });
  assert.equal(unavailable.status, "stale");
  assert.match(unavailable.message, /No retirement was requested/);

  const serviceUnavailable = await submitProtectorTwinRetraction(selection, result(), true, async (_url, init) => {
    if (init.method === "POST") postCount += 1;
    return { ok: false, status: 503, json: async () => ({ error: "synthetic service unavailable" }) };
  });
  assert.equal(serviceUnavailable.status, "error");
  assert.match(serviceUnavailable.message, /No retirement request was sent/);

  const malformed = await submitProtectorTwinRetraction(selection, result(), true, async (_url, init) => {
    if (init.method === "POST") postCount += 1;
    return { ok: true, status: 200, json: async () => ({ assertion: { id: selection.id, version: selection.version } }) };
  });
  assert.equal(malformed.status, "stale");
  assert.match(malformed.message, /No retirement was requested/);

  const failedPreflight = await submitProtectorTwinRetraction(selection, result(), true, async () => {
    throw new Error("synthetic source digest unavailable");
  });
  assert.equal(failedPreflight.status, "error");
  assert.match(failedPreflight.message, /No retirement request was sent/);
  assert.equal(postCount, 0);
});

test("retirement response must match the selected assertion version and exact response contract", async () => {
  await loadComponent();
  const receipt = {
    assertion_id: selection.id,
    assertion_version: selection.version,
    retracted_at: "2026-11-04T15:20:00Z",
  };
  assert.equal(protectorTwinRetractionURL(selection.id), "/api/v1/assertions/assertion-synthetic-4/retraction");
  assert.equal(protectorTwinRetractionResponseMatches(receipt, selection), true);
  assert.equal(protectorTwinRetractionResponseMatches({ ...receipt, assertion_id: "assertion-other" }, selection), false);
  assert.equal(protectorTwinRetractionResponseMatches({ ...receipt, assertion_version: 1 }, selection), false);
  assert.equal(protectorTwinRetractionResponseMatches({ ...receipt, retracted_at: "not-a-time" }, selection), false);
  assert.equal(protectorTwinRetractionResponseMatches({ ...receipt, unexpected: "extra" }, selection), false);
});

test("retirement stale and denied responses are clear without echoing server details", async () => {
  await loadComponent();
  const stale = await submitProtectorTwinRetraction(selection, result(), true, async (_url, init) => {
    assert.equal(init.method, "GET");
    return ({
      ok: false,
      status: 409,
      json: async () => ({ error: "assertion version changed after selection" }),
    });
  });
  assert.equal(stale.status, "stale");
  assert.match(stale.message, /could not re-confirm this exact assertion and source digest/);
  assert.match(stale.message, /No retirement was requested/);
  assert.doesNotMatch(stale.message, /changed after selection/);

  const denied = await submitProtectorTwinRetraction(selection, result(), true, async () => ({
    ok: false,
    status: 403,
    json: async () => ({ error: "same-user owner verification required" }),
  }));
  assert.equal(denied.status, "denied");
  assert.match(denied.message, /Owner verification/);

  const ownerGateConflict = await submitProtectorTwinRetraction(selection, result(), true, async () => ({
    ok: false,
    status: 409,
    json: async () => ({ error: "sensitive owner action could not be verified" }),
  }));
  assert.equal(ownerGateConflict.status, "denied");
  assert.match(ownerGateConflict.message, /same-user security boundary denied/);
});

test("malformed receipt and transport failure require refresh before retry", async () => {
  await loadComponent();
  const malformed = await submitProtectorTwinRetraction(selection, result(), true, async (_url, init) => {
    if (init.method === "GET") return { ok: true, status: 200, json: async () => result() };
    return { ok: true, status: 200, json: async () => ({ assertion_id: "assertion-other", assertion_version: 1, retracted_at: "2026-11-04T15:20:00Z" }) };
  });
  assert.equal(malformed.status, "error");
  assert.match(malformed.message, /different assertion or version/);

  const secret = "synthetic-private-source-quote";
  const failed = await submitProtectorTwinRetraction(selection, result(), true, async (_url, init) => {
    assert.equal(init.method, "GET");
    throw new Error(secret);
  });
  assert.equal(failed.status, "error");
  assert.match(failed.message, /No retirement request was sent/);
  assert.match(failed.message, /refresh and review the exact belief before trying again/);
  assert.doesNotMatch(failed.message, new RegExp(secret));
});

test("current readout presents exact value, date, source digest, and byte-span provenance", async () => {
  const html = await renderReadout({ state: "ready", result: result() });

  assert.match(html, /\$125\.00/);
  assert.match(html, /2026-11-03/);
  assert.match(html, /Current for this selected effective date/);
  assert.match(html, /Applies from 2026-11-01 until 2026-12-01 \(end excluded\); BHG checked it for 2026-11-03/);
  assert.match(html, /No unresolved conflict for this effective date/);
  assert.match(html, /No retraction recorded for this exact assertion version/);
  assert.match(html, /No active owner-review hold for this exact assertion version/);
  assert.match(html, /Valid time/);
  assert.match(html, /Conflict status/);
  assert.match(html, /Retraction status/);
  assert.match(html, /Review hold status/);
  assert.match(html, /Owner interpretation/);
  assert.match(html, /Imported source text/);
  assert.match(html, /synthetic-agreement\.txt · source-synthetic-3/);
  assert.match(html, /Recorded in BHG at/);
  assert.match(html, /800 bytes · text\/plain/);
  assert.match(html, /span-synthetic-9 · bytes 210–258/);
  assert.match(html, new RegExp("b".repeat(64)));
  assert.match(html, /accepted_by_owner/);
  assert.match(html, /not independent proof/);
  assert.match(html, /does not endorse the source as true or grant authority to act/);
  assert.match(html, /process session/);
  assert.match(html, /F13/);
});

test("re-inspection renders no cached belief after source change, retraction, or owner hold", async () => {
  await loadComponent();
  for (const [label, serverError, visibleStatus] of [
    ["source changed", "assertion source version is unavailable, not extracted, or changed", /source version or evidence span is unavailable or changed/],
    ["retracted", "assertion is retracted and is unavailable for current context", /exact assertion version has been retracted/],
    ["owner hold", "assertion is held for owner review", /held for owner review/],
  ]) {
    const calls = [];
    const outcome = await readProtectorTwinLookup(selection, false, async (url, init) => {
      calls.push({ url, method: init.method, cache: init.cache });
      return init.cache === "no-store"
        ? { ok: false, status: 409, json: async () => ({ error: serverError }) }
        : { ok: true, status: 200, json: async () => result() }; // Synthetic stale browser cache.
    }, () => true);
    assert.equal(outcome.state, "blocked", label);
    const html = await renderReadout(outcome);
    assert.match(html, visibleStatus, label);
    assert.doesNotMatch(html, /\$125\.00|Current for this selected effective date|source-synthetic-3/, label);
    assert.deepEqual(calls, [{ url: protectorTwinLookupURL(selection, false), method: "GET", cache: "no-store" }], label);
  }
});

test("lookup response must match the exact current assertion, source span, date, and quote scope", async () => {
  await loadComponent();
  const valid = result();
  assert.equal(protectorTwinResponseMatchesSelection(valid, selection, false), true);
  assert.equal(protectorTwinResponseMatchesSelection({ ...valid, assertion: { ...valid.assertion, valid_from: "2026-11-04" } }, selection, false), false);
  assert.equal(protectorTwinResponseMatchesSelection({ ...valid, assertion: { ...valid.assertion, valid_until: "2026-11-03" } }, selection, false), false);
  assert.equal(protectorTwinResponseMatchesSelection({ ...valid, assertion: { ...valid.assertion, valid_until: "2026-11-01" } }, selection, false), false);
  assert.equal(protectorTwinResponseMatchesSelection({ ...valid, assertion: { ...valid.assertion, valid_from: "not-a-date" } }, selection, false), false);
  assert.equal(protectorTwinResponseMatchesSelection({ ...valid, effective_date: "2026-11-04" }, selection, false), false);
  assert.equal(protectorTwinResponseMatchesSelection({ ...valid, current_for_effective_date: false }, selection, false), false);
  assert.equal(protectorTwinResponseMatchesSelection({ ...valid, conflict: true }, selection, false), false);
  assert.equal(protectorTwinResponseMatchesSelection({ ...valid, assertion: { ...valid.assertion, version: 1 } }, selection, false), false);
  assert.equal(protectorTwinResponseMatchesSelection({ ...valid, evidence_span: { ...valid.evidence_span, source_id: "source-other" } }, selection, false), false);
  assert.equal(protectorTwinResponseMatchesSelection({ ...valid, evidence_span: { ...valid.evidence_span, end_byte: 801 } }, selection, false), false);
  assert.equal(protectorTwinResponseMatchesSelection({ ...valid, source: { ...valid.source, source_sha256: "bad-digest" } }, selection, false), false);
  assert.equal(protectorTwinResponseMatchesSelection({ ...valid, evidence_span: { ...valid.evidence_span, quote_included: true, quote: "unexpected" } }, selection, false), false);
});

test("source quote stays absent by default and an opted-in hostile quote renders as text", async () => {
  const defaultHtml = await renderReadout({ state: "ready", result: result() });
  assert.match(defaultHtml, /The source quote is hidden/);
  assert.doesNotMatch(defaultHtml, /synthetic private clause text/);

  const hostileQuote = "<img src=x onerror=alert(1)> synthetic private clause text";
  const optedInHtml = await renderReadout({
    state: "ready",
    result: result({ evidence_span: { ...result().evidence_span, quote_included: true, quote: hostileQuote } }),
  });
  assert.match(optedInHtml, /Untrusted imported source text/);
  assert.match(optedInHtml, /&lt;img src=x onerror=alert\(1\)&gt; synthetic private clause text/);
  assert.doesNotMatch(optedInHtml, /<img src=x/);
});

test("unavailable and conflict states are explicit and contain no assertion details", async () => {
  await loadComponent();
  const unavailable = await renderReadout({ state: "unavailable", message: "This exact assertion is unavailable in the current session." });
  assert.match(unavailable, /role="status"/);
  assert.match(unavailable, /unavailable in the current session/);

  const conflict = await renderReadout({ state: "blocked", message: "BHG could not confirm the exact assertion as current and conflict-free." });
  assert.match(conflict, /role="alert"/);
  assert.match(conflict, /current and conflict-free/);
  assert.doesNotMatch(conflict, /synthetic-agreement/);
  assert.doesNotMatch(conflict, /\$125\.00/);

  const ownerGate = protectorTwinFailureState(409, "same-user process isolation and OS-backed user verification are not qualified");
  assert.equal(ownerGate.state, "blocked");
  assert.match(ownerGate.message, /Owner verification or same-user isolation is not qualified/);
  const assertionConflict = protectorTwinFailureState(409, "assertion has an unresolved conflict on the effective date");
  assert.match(assertionConflict.message, /unresolved conflict for the selected effective date/);
  const retracted = protectorTwinFailureState(409, "assertion is retracted and is unavailable for current context");
  assert.match(retracted.message, /exact assertion version has been retracted/);
  const reviewHold = protectorTwinFailureState(409, "assertion is held for owner review");
  assert.match(reviewHold.message, /held for owner review/);
  const stale = protectorTwinFailureState(409, "assertion is not current on the effective date");
  assert.match(stale.message, /not current for the selected effective date/);
  const sourceDrift = protectorTwinFailureState(409, "assertion source version is unavailable, not extracted, or changed");
  assert.match(sourceDrift.message, /source version or evidence span is unavailable or changed/);
  const ownerNotAccepted = protectorTwinFailureState(409, "only an owner-accepted interpretation can be looked up");
  assert.match(ownerNotAccepted.message, /has not been accepted by the owner/);
  const changedDuringLookup = protectorTwinFailureState(409, "assertion or evidence changed during lookup; refresh and review the exact current version");
  assert.match(changedDuringLookup.message, /changed while BHG checked it/);
});

test("unselected or malformed belief state gives an understandable disabled path", async () => {
  const html = await renderPanel(null);
  assert.match(html, /No valid exact assertion and effective date are selected/);
  assert.match(html, /Inspect current evidence<\/button>/);
  assert.match(html, /<button[^>]*disabled=""/);
});

test("a delayed quote-bearing lookup is hidden as soon as the host changes assertion or effective date", async () => {
  await loadComponent();
  const oldQuote = "Old synthetic source quote marker";
  const oldSelection = selection;
  const nextSelection = {
    id: "assertion-synthetic-5",
    version: 1,
    predicate: "Synthetic notice period",
    effectiveDate: "2026-11-04",
  };
  const requestKey = protectorTwinSelectionKey(oldSelection, true);
  const nextKey = protectorTwinSelectionKey(nextSelection, true);

  assert.notEqual(requestKey, nextKey);
  assert.notEqual(protectorTwinSelectionKey(oldSelection, false), requestKey);
  const pending = protectorTwinVisibleLookup(requestKey, { selectionKey: requestKey, state: "loading", busy: true });
  assert.equal(pending.state, "loading");
  const pendingAfterSwitch = protectorTwinVisibleLookup(nextKey, { selectionKey: requestKey, state: "loading", busy: true });
  assert.equal(pendingAfterSwitch.state, "idle");
  assert.equal(pendingAfterSwitch.busy, false);

  const delayedOldResult = result({
    evidence_span: { ...result().evidence_span, quote_included: true, quote: oldQuote },
  });
  const visibleAfterSwitch = protectorTwinVisibleLookup(nextKey, {
    selectionKey: requestKey,
    state: "ready",
    result: delayedOldResult,
    busy: false,
  });
  const html = await renderReadout(visibleAfterSwitch);

  assert.equal(visibleAfterSwitch.state, "idle");
  assert.equal(visibleAfterSwitch.result, undefined);
  assert.doesNotMatch(html, /\$125\.00/);
  assert.doesNotMatch(html, /Old synthetic source quote marker/);
  assert.doesNotMatch(html, /source-synthetic-3|synthetic-agreement\.txt|span-synthetic-9/);
  assert.match(html, /Select one exact accepted assertion/);
});

test("a changed accepted assertion set discards a pending belief even when the selected version stays the same", async () => {
  await loadComponent();
  const accepted = [{ id: selection.id, version: selection.version, predicate: selection.predicate }];
  const withConflict = [...accepted, { id: "assertion-synthetic-conflict", version: 1, predicate: selection.predicate }];
  assert.equal(protectorTwinAssertionSetKey(withConflict), protectorTwinAssertionSetKey([...withConflict].reverse()),
    "list ordering alone does not invalidate a reviewed belief");
  const requestKey = protectorTwinSelectionKey(selection, false, protectorTwinAssertionSetKey(accepted));
  const changedKey = protectorTwinSelectionKey(selection, false, protectorTwinAssertionSetKey(withConflict));
  assert.notEqual(requestKey, changedKey, "a new accepted sibling can invalidate the prior conflict-free belief");

  let activeKey = requestKey;
  let releaseBody;
  let announceBody;
  const bodyStarted = new Promise((resolve) => { announceBody = resolve; });
  const pending = readProtectorTwinLookup(selection, false, async (_url, init) => {
    assert.equal(init.method, "GET");
    return { ok: true, status: 200, json: () => {
      announceBody();
      return new Promise((resolve) => { releaseBody = resolve; });
    } };
  }, () => protectorTwinRequestIsCurrent(requestKey, activeKey, 7, 7));
  await bodyStarted;
  activeKey = changedKey;
  releaseBody(result());
  const late = await pending;
  assert.equal(late, null, "the stale conflict-free response must not enter the Twin readout or retirement review");
  const visible = protectorTwinVisibleLookup(changedKey, { selectionKey: requestKey, state: "ready", result: result(), busy: false });
  assert.equal(visible.state, "idle");
  assert.equal(visible.result, undefined);
});

test("a delayed response is discarded after selection, date, quote scope, or request generation changes", async () => {
  await loadComponent();
  const requestKey = protectorTwinSelectionKey(selection, false);
  const changedDateKey = protectorTwinSelectionKey({ ...selection, effectiveDate: "2026-11-04" }, false);
  const changedSelectionKey = protectorTwinSelectionKey({ ...selection, id: "assertion-synthetic-5" }, false);
  const optedInKey = protectorTwinSelectionKey(selection, true);

  assert.equal(protectorTwinRequestIsCurrent(requestKey, requestKey, 7, 7), true);
  assert.equal(protectorTwinRequestIsCurrent(requestKey, changedDateKey, 7, 7), false);
  assert.equal(protectorTwinRequestIsCurrent(requestKey, changedSelectionKey, 7, 7), false);
  assert.equal(protectorTwinRequestIsCurrent(requestKey, optedInKey, 7, 7), false);
  assert.equal(protectorTwinRequestIsCurrent(requestKey, requestKey, 7, 8), false);
});

test("the awaited lookup discards a synthetic result when Twin selection changes before JSON completes", async () => {
  await loadComponent();
  const requestKey = protectorTwinSelectionKey(selection, false);
  const changedContext = { ...selection, effectiveDate: "2026-11-04" };
  let activeSelectionKey = requestKey;
  let activeGeneration = 3;
  const generation = 3;
  let resolveBody;
  let markBodyStarted;
  const bodyStarted = new Promise((resolve) => { markBodyStarted = resolve; });
  const body = new Promise((resolve) => { resolveBody = resolve; });
  let publishableOutcome;
  let postCount = 0;

  const pending = readProtectorTwinLookup(
    selection,
    false,
    async (url, init) => {
      assert.equal(url, protectorTwinLookupURL(selection, false));
      assert.equal(init.method, "GET");
      return {
        ok: true,
        status: 200,
        json: () => {
          markBodyStarted();
          return body;
        },
      };
    },
    () => protectorTwinRequestIsCurrent(
      requestKey,
      activeSelectionKey,
      generation,
      activeGeneration,
    ),
  );

  await bodyStarted;
  activeSelectionKey = protectorTwinSelectionKey(changedContext, false);
  activeGeneration += 1;
  resolveBody(result());
  publishableOutcome = await pending;

  assert.equal(publishableOutcome, null, "stale response must not be publishable to the panel state");
  assert.equal(publishableOutcome?.state, undefined, "stale payload cannot become a ready Twin readout");
  assert.equal(publishableOutcome?.result, undefined, "stale payload cannot reach retirement review");
  if (publishableOutcome?.state === "ready") postCount += 1;
  assert.equal(postCount, 0, "no stale result can enable a retirement write");
});

test("mounted Twin workspace requires an exact accepted assertion and effective date", async () => {
  await loadComponent();
  const html = renderToStaticMarkup(createElement(ProtectorTwinBeliefWorkspace, {
    assertions: [
      { id: "assertion-synthetic-4", version: 2, predicate: "Synthetic monthly cap" },
      { id: "assertion-synthetic-5", version: 1, predicate: "Synthetic notice period" },
    ],
  }));
  assert.match(html, /Exact owner-accepted assertion/);
  assert.match(html, /Choose one exact assertion/);
  assert.match(html, /Synthetic monthly cap · v2 · assertion-synthetic-4/);
  assert.match(html, /Effective on/);
  assert.match(html, /<input[^>]*type="date"[^>]*disabled=""/);
  assert.match(html, /No valid exact assertion and effective date are selected/);
  assert.match(html, /<button[^>]*disabled=""/);
});
