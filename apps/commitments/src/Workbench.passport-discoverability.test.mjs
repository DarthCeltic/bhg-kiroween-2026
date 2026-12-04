import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let workbenchModule;
let appModule;
let passportSurfaceModule;
let sourceRecoveryHomeModule;
let twinBeliefModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  workbenchModule = await vite.ssrLoadModule("/src/Workbench.tsx");
  appModule = await vite.ssrLoadModule("/src/App.tsx");
  passportSurfaceModule = await vite.ssrLoadModule("/src/components/PassportRestartAcceptanceSurface.tsx");
  sourceRecoveryHomeModule = await vite.ssrLoadModule("/src/components/SourceRecoveryHome.tsx");
  twinBeliefModule = await vite.ssrLoadModule("/src/components/ProtectorTwinBeliefPanel.tsx");
});

test("the enrolled packaged owner gets a direct route to the service-backed Passport journey", () => {
  const status = { available: true, enrolled: true, synthetic_action_completed: false };
  assert.equal(workbenchModule.packageBoundPassportAcceptanceHref(status, "/workbench"), "/workbench?view=workbench&mode=passport-acceptance");
  assert.equal(workbenchModule.packageBoundPassportAcceptanceHref({ ...status, enrolled: false }, "/workbench"), null);
  assert.equal(workbenchModule.packageBoundPassportAcceptanceHref({ ...status, available: false }, "/workbench"), null);
  assert.equal(workbenchModule.packageBoundPassportAcceptanceHref(status, ""), null);

  const link = renderToStaticMarkup(React.createElement(workbenchModule.OwnerPassportAcceptanceLink, { status, pathname: "/workbench" }));
  assert.match(link, /Continue to synthetic Passport save/);
  assert.match(link, /mode=passport-acceptance/);
  assert.match(link, /rest of the workspace stays locked/);
  assert.equal(renderToStaticMarkup(React.createElement(workbenchModule.OwnerPassportAcceptanceLink, {
    status: { ...status, enrolled: false }, pathname: "/workbench",
  })), "");
});

test("the Passport acceptance route is distinct from the read-only synthetic preview", () => {
  assert.equal(appModule.resolveAppRoute(""), "workbench");
  assert.equal(appModule.resolveAppRoute("?view=seasonal"), "seasonal");
  assert.equal(appModule.resolveAppRoute("?view=workbench&mode=passport-acceptance"), "passport-acceptance");
  assert.equal(appModule.resolveAppRoute("?view=workbench&mode=synthetic-preview"), "synthetic-preview");
  assert.equal(appModule.resolveAppRoute("?view=workbench"), "workbench");
  assert.equal(appModule.resolveSyntheticPreviewDemo("?view=workbench&mode=synthetic-preview&demo=documents-watch"), "documents-watch");
  assert.equal(appModule.resolveSyntheticPreviewDemo("?view=workbench&mode=synthetic-preview&demo=unknown"), null);

  const html = renderToStaticMarkup(React.createElement(passportSurfaceModule.PassportRestartAcceptanceSurface, { pathname: "/workbench" }));
  assert.match(html, /Save one cited item\. Recover the same item after restart/);
  assert.match(html, /Fresh owner verification/);
  assert.match(html, /General workspace stays locked/);
  assert.match(html, /Return to BHG owner verification/);
  assert.doesNotMatch(html, /Gmail source review|PayPal Sandbox draft|AGENT ORBIT/);
});

after(async () => {
  await vite?.close();
});

test("Passport workspace shows the fixed package-bound flow before the locked session-only Continuity disclosure", () => {
  const html = renderToStaticMarkup(React.createElement(workbenchModule.PassportPrimaryWorkflows, {
    gmailModelReviewDraft: null,
    onOpenGmail() {},
    onModelReviewDraftConsumed() {},
  }));

  const fixedFlow = html.indexOf("aria-label=\"Fixed package-bound synthetic Passport workflow\"");
  const ownerActionHeading = html.indexOf("Save one exact source-linked item and recover it after a service restart");
  const fixedPanelFallback = html.indexOf("Loading fixed package-bound Passport acceptance");
  const genericRoute = html.indexOf("F14 · GENERAL CONTINUITY ROUTE");
  assert.ok(fixedFlow >= 0 && ownerActionHeading > fixedFlow, "the fixed synthetic workflow is the first visible Passport section");
  assert.ok(fixedPanelFallback > ownerActionHeading && fixedPanelFallback < genericRoute,
    "the package-bound panel mounts directly in the workspace before any disclosure is opened");
  assert.match(html, /The ordinary <code>\/api\/v1\/continuity\/items<\/code> route is process-session only and unqualified/);
  assert.match(html, /SESSION ONLY · LOCKED/);
  assert.match(html, /Protected reads and writes remain locked/);
  assert.match(html, /never falls back to memory/);
  assert.doesNotMatch(html, /F14 · PERSISTENT STORE CANDIDATE/,
    "the fixed workflow is not hidden inside a persistent-candidate accordion");
});

test("the first locked screen shows a synthetic exact passage, an undecided status, and the owner next step", (t) => {
  const previousWindow = globalThis.window;
  globalThis.window = { location: {
    pathname: "/commitments/",
    href: "http://127.0.0.1/commitments/",
    search: "?view=workbench",
  } };
  t.after(() => {
    if (previousWindow === undefined) delete globalThis.window;
    else globalThis.window = previousWindow;
  });
  const html = renderToStaticMarkup(React.createElement(sourceRecoveryHomeModule.SourceRecoveryHome, {
    status: "locked",
    source: null,
    sourceText: null,
    citation: null,
    decision: null,
    onOpenSourceReview() {},
    onOpenDraftReview() {},
  }));

  assert.match(html, /id="wb-source-recovery-title">Passport<\/h2>/);
  assert.match(html, /Synthetic service agreement excerpt/);
  assert.match(html, /The service term is 30 days,/);
  assert.match(html, /UTF-8 bytes 29–57/);
  assert.match(html, /Not accepted yet/);
  assert.match(html, /This is an illustrative synthetic source, not a Passport record/);
  assert.match(html, /Go to the Windows Hello setup button/);
  assert.match(html, /The link below only moves to that button/);
  assert.match(html, /href="#owner-verification"/);
  assert.match(html, /Review corrected draft/);
  assert.match(html, /disabled/);
  assert.doesNotMatch(html, /OWNER-VERIFIED SERVICE READBACK/);

  const walkthroughHref = sourceRecoveryHomeModule.syntheticDocumentsWatchWalkthroughHref("/commitments/");
  assert.equal(walkthroughHref, "/commitments/?view=workbench&mode=synthetic-preview&demo=documents-watch");
  assert.equal(sourceRecoveryHomeModule.syntheticDocumentsWatchWalkthroughHref("https://example.test"), null);
  const linkedHome = renderToStaticMarkup(React.createElement(sourceRecoveryHomeModule.SourceRecoveryHome, {
    status: "locked", source: null, sourceText: null, citation: null, decision: null,
    syntheticWalkthroughHref: walkthroughHref,
    onOpenSourceReview() {}, onOpenDraftReview() {},
  }));
  assert.match(linkedHome, /Try synthetic Documents &amp; Watch walkthrough/);
  assert.match(linkedHome, /href="\/commitments\/\?view=workbench&amp;mode=synthetic-preview&amp;demo=documents-watch"/);

  const demoPreviousWindow = globalThis.window;
  globalThis.window = { location: {
    pathname: "/commitments/",
    href: "http://127.0.0.1/commitments/?view=workbench&mode=synthetic-preview&demo=documents-watch",
    search: "?view=workbench&mode=synthetic-preview&demo=documents-watch",
  }, localStorage: { getItem() { return null; }, setItem() {}, removeItem() {} } };
  try {
    const directDemo = renderToStaticMarkup(React.createElement(appModule.default));
    assert.match(directDemo, /role="dialog"/);
    assert.match(directDemo, /DOCUMENTS &amp; WATCH/);
    assert.match(directDemo, /Review a source change/);
    assert.match(directDemo, /Open synthetic document/);
    assert.match(directDemo, /No private API calls/);
  } finally {
    if (demoPreviousWindow === undefined) delete globalThis.window;
    else globalThis.window = demoPreviousWindow;
  }

  const ownerPanel = renderToStaticMarkup(React.createElement(workbenchModule.OwnerVerificationPanel));
  assert.match(ownerPanel, /<section id="owner-verification"/,
    "the locked-screen anchor resolves to the owner-verification component");
  assert.match(ownerPanel, /illustrative synthetic sample/);
  assert.match(ownerPanel, /cannot be recovered after restart/);
  assert.doesNotMatch(ownerPanel, /stored under its restricted LocalService data root/);
});

test("the Workbench opens on Today before the workspace introduction", () => {
  const previousWindow = globalThis.window;
  globalThis.window = { location: {
    pathname: "/commitments/",
    href: "http://127.0.0.1/commitments/?view=workbench",
    search: "?view=workbench",
  } };
  try {
    const html = renderToStaticMarkup(React.createElement(workbenchModule.default));
    const todayView = html.indexOf('class="today-partner today-overview"');
    const introduction = html.indexOf('class="wb-intro"');
    assert.ok(todayView >= 0 && todayView < introduction, "Today and its next action lead the Workbench screen");
    assert.match(html, /Your next useful step/);
    assert.match(html, /Pickup needs a plan/);
    assert.doesNotMatch(html, /class="wb-card wb-source-recovery-home"/, "Passport source recovery is not the default Today screen");
  } finally {
    if (previousWindow === undefined) delete globalThis.window;
    else globalThis.window = previousWindow;
  }
});

test("Twin choices exclude retracted, held, and stale-source assertions and key the exact source citation", () => {
  const accepted = (id, sourceID, sourceSHA256, evidenceSpanID) => ({
    id, version: 2, predicate: `Predicate ${id}`, owner_validation: "accepted_by_owner",
    source_id: sourceID, source_sha256: sourceSHA256, evidence_span_id: evidenceSpanID,
  });
  const overview = { evidence: {
    sources: [{ id: "source-a", sha256: "a".repeat(64) }, { id: "source-b", sha256: "b".repeat(64) }],
    spans: [{ id: "span-a", source_id: "source-a" }, { id: "span-b", source_id: "source-b" }],
    assertions: [
      accepted("current", "source-a", "a".repeat(64), "span-a"),
      accepted("retracted", "source-a", "a".repeat(64), "span-a"),
      accepted("held", "source-a", "a".repeat(64), "span-a"),
      accepted("stale", "source-b", "a".repeat(64), "span-b"),
    ],
    assertion_retractions: [{ assertion_id: "retracted", assertion_version: 2 }],
    assertion_review_holds: [{ assertion_id: "held", assertion_version: 2, status: "active" }],
  } };
  const options = workbenchModule.currentProtectorTwinAssertionOptions(overview);
  assert.deepEqual(options.map(({ id }) => id), ["current"]);
  const changedSource = [{ ...options[0], sourceSHA256: "c".repeat(64) }];
  const currentKey = twinBeliefModule.protectorTwinAssertionSetKey(options);
  const changedKey = twinBeliefModule.protectorTwinAssertionSetKey(changedSource);
  assert.notEqual(currentKey, changedKey, "a source amendment changes the Workspace selection key immediately");
});

test("the home card verifies UTF-8 byte ranges before presenting a citation", () => {
  const citation = { quote: "The service term is 30 days,", startByte: 29, endByte: 57 };
  const source = "Synthetic agreement excerpt: The service term is 30 days, with a written notice requirement.";
  assert.equal(sourceRecoveryHomeModule.exactSourceCitationMatchesText(source, citation), true);
  assert.equal(sourceRecoveryHomeModule.exactSourceCitationMatchesText(source, { ...citation, startByte: 28, endByte: 56 }), false);
  assert.equal(sourceRecoveryHomeModule.exactSourceCitationMatchesText(source, { ...citation, endByte: source.length + 1 }), false);
});

test("an empty connected service points to synthetic source import instead of owner setup", () => {
  const html = renderToStaticMarkup(React.createElement(sourceRecoveryHomeModule.SourceRecoveryHome, {
    status: "empty",
    source: null,
    sourceText: null,
    citation: null,
    decision: null,
    onOpenSourceReview() {},
    onOpenDraftReview() {},
  }));
  assert.match(html, /NO SOURCE IN SERVICE YET/);
  assert.match(html, /Next: import a synthetic source/);
  assert.match(html, /Open source review/);
  assert.doesNotMatch(html, /Open owner verification steps/);
  assert.match(html, /The service term is 30 days,/);
});
