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
  panelModule = await vite.ssrLoadModule("/src/components/PassportContextCapsuleReview.tsx");
});

after(async () => {
  await vite?.close();
});

async function sha256Text(value) {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

const provenance = {
  source_id: "source-synthetic-1",
  source_kind: "gmail",
  source_ref: "gsrc_synthetic_1",
  message_ref: "gmsg_synthetic_1",
  source_sha256: "a".repeat(64),
  message_sha256: "b".repeat(64),
  start_byte: 12,
  end_byte: 24,
  quote_sha256: "c".repeat(64),
  capture_mode: "owner_selected",
  review_state: "owner_reviewed",
};

const syntheticPlanHistoryProvenance = {
  ...provenance,
  source_id: "source-synthetic-plan-history",
  source_kind: "synthetic",
  source_ref: "synthetic-plan-history",
  message_ref: "synthetic-plan-revision-1",
  source_sha256: "d".repeat(64),
  message_sha256: "e".repeat(64),
  quote_sha256: "f".repeat(64),
  capture_mode: "model_reviewed",
  review_state: "owner_corrected",
  model_name: "synthetic-local-model",
  model_digest: "1".repeat(64),
  model_qualification_status: "not_qualified",
};

const preview = {
  packet: {
    format: "bhg.passport.context",
    version: 2,
    purpose: "personal_context_portability",
    trust: "untrusted_non_authoritative",
    authority: "none",
    permission_metadata: {
      capture_mode_and_review_state_preserved: true,
      provider_account_permission_state_included: false,
      credential_secrets_included: false,
      device_credentials_included: false,
      provider_tokens_included: false,
      active_authority_grants_included: false,
      fresh_owner_authorization_required_on_import: true,
    },
    excluded_fields: ["credential_secrets", "device_credentials", "provider_tokens", "active_authority_grants", "adult_compartment_binding"],
    snapshot: {
      store_id: "pp-synthetic-origin",
      revision: 2,
      items: [{
        id: "ctx-synthetic-1",
        kind: "note",
        versions: [{
          number: 1,
          title: "Synthetic context",
          body: "Review this synthetic line before use.",
          topic: "synthetic",
          valid_from: "2026-11-04",
          saved_at: "2026-11-04T12:00:00Z",
          provenance,
        }],
      }],
    },
    content_sha256: "d".repeat(64),
  },
  review_only: true,
  persisted: false,
  authority_created: false,
  provider_actionable: false,
  notice: "Packet content is untrusted and non-authoritative. This preview changed no Passport records and cannot authorize an operation.",
};

test("packet inspector starts with a clear local, no-write review flow", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PassportContextCapsuleReviewPanel));
  assert.match(html, /Inspect a context packet/);
  assert.match(html, /Download synthetic sample/);
  assert.match(html, /does not export your Passport data/);
  assert.match(html, /Load current protected items/);
  assert.match(html, /No real-data export is available until the owner session and protected store qualify/);
  assert.match(html, /Context packet file/);
  assert.match(html, /Inspect packet/);
  assert.match(html, /does not import or save it/);
  assert.match(html, /not written to Passport/);
  assert.match(html, /or sent to a model or provider/);
});

test("packet preview exposes purpose, exclusions, digest, and unverified provenance without adoption actions", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PassportContextCapsulePreviewCard, {
    preview,
    selectedItemID: "ctx-synthetic-1",
    onSelectItem: () => {},
  }));
  assert.match(html, /untrusted_non_authoritative/);
  assert.match(html, /personal_context_portability/);
  assert.match(html, /Validated content SHA-256/);
  assert.match(html, /credential_secrets/);
  assert.match(html, /Adult compartment binding is explicitly excluded/);
  assert.match(html, /Do not infer a recipient or use this file for cross-adult transfer/);
  assert.match(html, /Fresh owner authorization before any later import: required/);
  assert.match(html, /Synthetic context/);
  assert.match(html, /Review this synthetic line before use/);
  assert.match(html, /Unverified source and review claims/);
  assert.match(html, /cannot verify the cited passage here/);
  assert.match(html, /No data adopted/);
  assert.doesNotMatch(html, /<button/);

  const modelPacket = structuredClone(preview);
  modelPacket.packet.snapshot.items[0].versions[0].provenance = {
    ...provenance,
    capture_mode: "model_reviewed",
    model_name: "synthetic-local-model",
    model_digest: "e".repeat(64),
    model_qualification_status: "not_qualified",
  };
  const modelHTML = renderToStaticMarkup(React.createElement(panelModule.PassportContextCapsulePreviewCard, {
    preview: modelPacket,
    selectedItemID: "ctx-synthetic-1",
    onSelectItem: () => {},
  }));
  assert.match(modelHTML, /synthetic-local-model/);
  assert.match(modelHTML, new RegExp("e".repeat(64)));
  assert.match(modelHTML, /Model qualification claim/);
  assert.match(modelHTML, /not_qualified/);

  const legacyPacket = structuredClone(preview);
  legacyPacket.packet.version = 1;
  legacyPacket.packet.excluded_fields = ["credential_secrets", "device_credentials", "provider_tokens", "active_authority_grants"];
  const legacyHTML = renderToStaticMarkup(React.createElement(panelModule.PassportContextCapsulePreviewCard, {
    preview: legacyPacket,
    selectedItemID: "ctx-synthetic-1",
    onSelectItem: () => {},
  }));
  assert.match(legacyHTML, /Adult compartment binding is not stated in this older capsule/);
});

test("synthetic capsule download uses the owner-scoped no-store route and returns only the fixed sample", async () => {
  const sampleSource = "SYNTHETIC SOURCE\nA sample context capsule demonstrates format and provenance only.\n";
  const sampleQuote = "A sample context capsule demonstrates format and provenance only.";
  const packet = {
    format: "bhg.passport.context",
    version: 2,
    purpose: "personal_context_portability",
    trust: "untrusted_non_authoritative",
    authority: "none",
    permission_metadata: {
      capture_mode_and_review_state_preserved: true,
      provider_account_permission_state_included: false,
      credential_secrets_included: false,
      device_credentials_included: false,
      provider_tokens_included: false,
      active_authority_grants_included: false,
      fresh_owner_authorization_required_on_import: true,
    },
    excluded_fields: ["credential_secrets", "device_credentials", "provider_tokens", "active_authority_grants", "adult_compartment_binding"],
    snapshot: {
      store_id: "pp-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
      revision: 1,
      items: [{
        id: "ctx-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
        kind: "note",
        versions: [{
          number: 1,
          title: "Synthetic portable context sample",
          body: "A sample context capsule demonstrates format and provenance only.",
          topic: "synthetic-demo",
          saved_at: "2026-11-04T12:00:00Z",
          provenance: {
            source_id: "src-passport-capsule-synthetic-001",
            source_sha256: await sha256Text(sampleSource),
            start_byte: 0,
            end_byte: new TextEncoder().encode(sampleQuote).byteLength,
            quote_sha256: await sha256Text(sampleQuote),
            capture_mode: "owner_selected",
            review_state: "owner_reviewed",
          },
        }],
      }],
    },
    content_sha256: "",
  };
  packet.content_sha256 = await panelModule.computePassportContextCapsuleContentSHA256(packet);
  assert.equal(packet.content_sha256, "21545f38750a6148ab07e9d64c0c56cb8b9ad62c6f48cb0d665e1d52f29a5536",
    "the browser projection matches the retained Go encoder vector for its fixed synthetic packet");
  let request;
  const blob = await panelModule.fetchSyntheticPassportContextCapsule(async (url, options) => {
    request = { url, options };
    return new Response(JSON.stringify(packet), { status: 200, headers: { "Content-Type": "application/json" } });
  });
  assert.equal(request.url, "/api/v1/passport/context/items?format=synthetic-capsule");
  assert.deepEqual(request.options, { method: "GET", credentials: "same-origin", cache: "no-store" });
  assert.equal(blob.type, "application/json;charset=utf-8");
  assert.deepEqual(JSON.parse(await blob.text()), packet);

  const downloaded = new File([blob], "bhg-synthetic-passport-context-v2.json", { type: blob.type });
  const inspected = await panelModule.inspectPassportContextCapsuleFile(downloaded, async (url, options) => {
    assert.equal(String(url), "/api/v1/passport/context/import-preview");
    assert.equal(options.body, downloaded, "the selected downloaded file reaches only the local preview route");
    return new Response(JSON.stringify({
      packet, review_only: true, persisted: false, authority_created: false, provider_actionable: false,
      notice: "Synthetic, untrusted, review-only import preview.",
    }), { status: 200 });
  });
  const rendered = renderToStaticMarkup(React.createElement(panelModule.PassportContextCapsulePreviewCard, {
    preview: inspected, selectedItemID: packet.snapshot.items[0].id, onSelectItem: () => {},
  }));
  assert.match(rendered, /bhg.passport.context v2/);
  assert.match(rendered, /personal_context_portability/);
  assert.match(rendered, /Adult compartment binding is explicitly excluded/);
  assert.match(rendered, /Fresh owner authorization before any later import: required/);
  assert.match(rendered, /src-passport-capsule-synthetic-001/);
  assert.match(rendered, /Removing the source or context from BHG does not remove this file/);
  assert.doesNotMatch(rendered, /<button/);

  const corruptDigest = { ...packet, content_sha256: "0".repeat(64) };
  await assert.rejects(panelModule.fetchSyntheticPassportContextCapsule(async () =>
    new Response(JSON.stringify(corruptDigest), { status: 200 })), /fixed synthetic, non-authoritative sample/);
  const changedProvenance = structuredClone(packet);
  changedProvenance.snapshot.items[0].versions[0].provenance.source_sha256 = "0".repeat(64);
  await packetWithValidContentDigest(changedProvenance);
  await assert.rejects(panelModule.fetchSyntheticPassportContextCapsule(async () =>
    new Response(JSON.stringify(changedProvenance), { status: 200 })), /fixed synthetic, non-authoritative sample/,
  "a valid checksum on a changed source claim cannot impersonate the fixed sample");
});

test("synthetic capsule download rejects a response that is not the fixed synthetic sample", async () => {
  const packet = {
    format: "bhg.passport.context",
    version: 2,
    purpose: "personal_context_portability",
    trust: "untrusted_non_authoritative",
    authority: "none",
    permission_metadata: {
      provider_account_permission_state_included: false,
      credential_secrets_included: false,
      device_credentials_included: false,
      provider_tokens_included: false,
      active_authority_grants_included: false,
      fresh_owner_authorization_required_on_import: true,
    },
    snapshot: { items: [{ kind: "note", versions: [{ title: "Real user data" }] }] },
    content_sha256: "e".repeat(64),
  };
  await assert.rejects(
    panelModule.fetchSyntheticPassportContextCapsule(async () => new Response(JSON.stringify(packet))),
    /does not match the fixed synthetic/,
  );
});

const exportSnapshot = {
  store_id: "pp-11111111111111111111111111111111",
  revision: 9,
  items: [
    {
      id: "ctx-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
      kind: "note",
      versions: [{
        number: 1,
        title: "Synthetic first preference",
        body: "Synthetic first context only.",
        topic: "synthetic",
        saved_at: "2026-11-04T12:00:00Z",
        provenance,
      }],
    },
    {
      id: "ctx-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
      kind: "plan",
      versions: [
        {
          number: 1,
          title: "Synthetic original plan",
          body: "Synthetic historical plan text replaced by the later owner correction.",
          topic: "synthetic",
          saved_at: "2026-11-04T12:00:30Z",
          provenance: syntheticPlanHistoryProvenance,
        },
        {
          number: 2,
          title: "Synthetic second plan",
          body: "Synthetic second context only.",
          topic: "synthetic",
          saved_at: "2026-11-04T12:01:00Z",
          provenance: { ...syntheticPlanHistoryProvenance, message_ref: "synthetic-plan-revision-2", capture_mode: "owner_corrected", review_state: "owner_reviewed" },
        },
      ],
    },
  ],
};

function selectedCapsulePacket(itemIDs = [exportSnapshot.items[1].id]) {
  return {
    format: "bhg.passport.context",
    version: 2,
    purpose: "personal_context_portability",
    trust: "untrusted_non_authoritative",
    authority: "none",
    permission_metadata: {
      capture_mode_and_review_state_preserved: true,
      provider_account_permission_state_included: false,
      credential_secrets_included: false,
      device_credentials_included: false,
      provider_tokens_included: false,
      active_authority_grants_included: false,
      fresh_owner_authorization_required_on_import: true,
    },
    excluded_fields: ["credential_secrets", "device_credentials", "provider_tokens", "active_authority_grants", "adult_compartment_binding"],
    snapshot: {
      ...exportSnapshot,
      items: itemIDs.map((id) => exportSnapshot.items.find((item) => item.id === id)),
    },
    content_sha256: "f".repeat(64),
  };
}

async function packetWithValidContentDigest(packet = selectedCapsulePacket()) {
  packet.content_sha256 = await panelModule.computePassportContextCapsuleContentSHA256(packet);
  return packet;
}

function lastExportReceipt(packet = selectedCapsulePacket()) {
  return {
    blob: new Blob([JSON.stringify(packet)], { type: "application/json;charset=utf-8" }),
    filename: "bhg-passport-context-v2-rev-9.json",
    storeID: exportSnapshot.store_id,
    revision: exportSnapshot.revision,
    selectedItems: [structuredClone(exportSnapshot.items[1])],
    quarantined: false,
    quarantineReason: "",
  };
}

test("protected Passport item loading is owner-scoped, read-only, and has no synthetic fallback", async () => {
  let request;
  const snapshot = await panelModule.fetchPassportContextItems(async (url, options) => {
    request = { url, options };
    return new Response(JSON.stringify(exportSnapshot), { status: 200, headers: { "Content-Type": "application/json" } });
  });
  assert.deepEqual(snapshot, exportSnapshot);
  assert.deepEqual(request, {
    url: "/api/v1/passport/context/items",
    options: { method: "GET", credentials: "same-origin", cache: "no-store" },
  });

  const calls = [];
  await assert.rejects(panelModule.fetchPassportContextItems(async (url) => {
    calls.push(url);
    return new Response(JSON.stringify({ error: "protected personal storage is not qualified" }), { status: 503 });
  }), /not qualified/);
  assert.deepEqual(calls, ["/api/v1/passport/context/items"], "failed real snapshot load must not request the synthetic sample");
});

test("capsule comparison loads one fresh Passport snapshot and reports UNKNOWN on failure", async () => {
  let request;
  const snapshot = { store_id: `pp-${"a".repeat(32)}`, revision: 3, items: [] };
  const ready = await panelModule.loadPassportCapsuleComparisonSnapshot(async (url, options) => {
    request = { url, options };
    return new Response(JSON.stringify(snapshot), { status: 200, headers: { "Content-Type": "application/json" } });
  });
  assert.deepEqual(ready, { state: "ready", snapshot });
  assert.deepEqual(request, {
    url: "/api/v1/passport/context/items",
    options: { method: "GET", credentials: "same-origin", cache: "no-store" },
  });

  const unavailable = await panelModule.loadPassportCapsuleComparisonSnapshot(async () => new Response("", { status: 503 }));
  assert.deepEqual(unavailable, { state: "unavailable", snapshot: null }, "the comparison receives no sample or stale snapshot after a failed current-state read");
});

test("capsule decision waits for an explicit read-only choice and refuses changed preview before GET", async () => {
  const packet = await packetWithValidContentDigest();
  const preview = {
    packet, review_only: true, persisted: false, authority_created: false,
    provider_actionable: false, notice: "Synthetic read-only preview.",
  };
  let reads = 0;
  const fetcher = async () => {
    reads += 1;
    return new Response(JSON.stringify(exportSnapshot), { status: 200 });
  };
  await assert.rejects(panelModule.readBackPassportContextCapsuleDecision(preview, false, fetcher), /Choose read-only comparison/);
  assert.equal(reads, 0);
  const tampered = structuredClone(preview);
  tampered.packet.snapshot.items[0].versions[0].body = "Tampered after inspection.";
  await assert.rejects(panelModule.readBackPassportContextCapsuleDecision(tampered, true, fetcher), /readback was refused/);
  const unknown = structuredClone(preview);
  unknown.packet.future_field = "not reviewed";
  await assert.rejects(panelModule.readBackPassportContextCapsuleDecision(unknown, true, fetcher), /readback was refused/);
  const writable = { ...preview, persisted: true };
  await assert.rejects(panelModule.readBackPassportContextCapsuleDecision(writable, true, fetcher), /readback was refused/);
  assert.equal(reads, 0, "no current-state read follows tamper, unknown metadata, or a writable claim");

  const result = await panelModule.readBackPassportContextCapsuleDecision(preview, true, fetcher);
  assert.equal(result.state, "ready");
  assert.equal(result.snapshot.revision, exportSnapshot.revision);
  assert.equal(reads, 1);
  const controls = renderToStaticMarkup(React.createElement(panelModule.PassportContextCapsuleDecisionControls, {
    comparing: false, onCompare() {}, onDiscard() {},
  }));
  assert.match(controls, /Compare with current Passport \(read-only\)/);
  assert.match(controls, /Discard in-page preview/);
  assert.match(controls, /does not erase a downloaded plaintext capsule/);
});

test("selected synthetic capsule round trip preserves provenance through decision and scoped-forget readback", async () => {
  const comparisonModule = await vite.ssrLoadModule("/src/components/PassportCapsuleLocalComparisonPanel.tsx");
  const selectedID = exportSnapshot.items[1].id;
  const packet = await packetWithValidContentDigest(selectedCapsulePacket());
  const calls = [];
  const exported = await panelModule.fetchSelectedPassportContextCapsule(exportSnapshot, [selectedID], async (url, options) => {
    calls.push([String(url), options.method]);
    return new Response(JSON.stringify(packet), { status: 200 });
  });
  const rejectWithoutNetwork = async () => { throw new Error("rejected packet reached the service"); };
  await assert.rejects(panelModule.inspectPassportContextCapsuleBlob(
    new Blob([JSON.stringify({ ...packet, unknown_field: true })]), rejectWithoutNetwork,
  ), /supported, versioned Passport context capsule/);
  const tampered = structuredClone(packet);
  tampered.snapshot.items[0].versions[1].body = "Tampered synthetic text.";
  await assert.rejects(panelModule.inspectPassportContextCapsuleBlob(
    new Blob([JSON.stringify(tampered)]), rejectWithoutNetwork,
  ), /content digest does not match/);
  const preview = await panelModule.inspectPassportContextCapsuleBlob(exported.blob, async (url, options) => {
    calls.push([String(url), options.method]);
    return new Response(JSON.stringify({
      packet, review_only: true, persisted: false, authority_created: false,
      provider_actionable: false, notice: "Synthetic review only.",
    }), { status: 200 });
  });
  assert.equal(preview.packet.content_sha256, packet.content_sha256);
  await assert.rejects(panelModule.readBackPassportContextCapsuleDecision(preview, false, rejectWithoutNetwork), /Choose read-only comparison/);
  const current = await panelModule.readBackPassportContextCapsuleDecision(preview, true, async (url, options) => {
    calls.push([String(url), options.method]);
    return new Response(JSON.stringify(exportSnapshot), { status: 200 });
  });
  const compared = comparisonModule.comparePassportCapsuleWithCurrentSnapshot(preview, current.snapshot, current.state);
  assert.equal(compared.status, "ready");
  assert.equal(compared.packetContentSHA256, packet.content_sha256);
  assert.equal(compared.rows[0].outcome, "identical");
  const latest = packet.snapshot.items[0].versions[1].provenance;
  assert.equal(compared.rows[0].packetSourceSHA256, latest.source_sha256);
  assert.equal(compared.rows[0].currentQuoteSHA256, latest.quote_sha256);

  const afterScopedForget = { ...exportSnapshot, revision: exportSnapshot.revision + 1, items: [exportSnapshot.items[0]] };
  const fresh = await panelModule.readBackPassportContextCapsuleDecision(preview, true, async (url, options) => {
    calls.push([String(url), options.method]);
    return new Response(JSON.stringify(afterScopedForget), { status: 200 });
  });
  const absent = comparisonModule.comparePassportCapsuleWithCurrentSnapshot(preview, fresh.snapshot, fresh.state);
  assert.equal(absent.rows[0].outcome, "candidate");
  assert.equal(afterScopedForget.items[0].id, exportSnapshot.items[0].id, "sibling remains in the fresh current snapshot");
  assert.equal(JSON.parse(await exported.blob.text()).snapshot.items[0].id, selectedID, "downloaded plaintext retains a separate copy");
  const html = renderToStaticMarkup(React.createElement(comparisonModule.default, {
    preview, currentSnapshot: fresh.snapshot, currentState: fresh.state,
  }));
  assert.match(html, /this alone does not prove deletion/);
  assert.match(html, /separate exact scoped-forget review and fresh readback/);
  assert.match(html, /only in this page session/);
  assert.deepEqual(calls.map(([, method]) => method), ["GET", "POST", "GET", "GET"]);
  assert.equal(calls[1][0], "/api/v1/passport/context/import-preview", "the only POST is local read-only validation");
});

test("selected capsule request binds exact store/revision/items and excludes authority metadata", async () => {
  let request;
  const packet = await packetWithValidContentDigest(selectedCapsulePacket());
  const exported = await panelModule.fetchSelectedPassportContextCapsule(exportSnapshot, [exportSnapshot.items[1].id], async (url, options) => {
    request = { url: String(url), options };
    return new Response(JSON.stringify(packet), { status: 200, headers: { "Content-Type": "application/json" } });
  });
  const parsed = new URL(request.url, "http://localhost");
  assert.equal(parsed.pathname, "/api/v1/passport/context/items");
  assert.equal(parsed.searchParams.get("format"), "selected-capsule");
  assert.equal(parsed.searchParams.get("store_id"), exportSnapshot.store_id);
  assert.equal(parsed.searchParams.get("revision"), String(exportSnapshot.revision));
  assert.deepEqual(parsed.searchParams.getAll("item_id"), [exportSnapshot.items[1].id]);
  assert.deepEqual(request.options, { method: "GET", credentials: "same-origin", cache: "no-store" });
  assert.equal(exported.filename, "bhg-passport-context-v2-rev-9.json");
  assert.equal(exported.blob.type, "application/json;charset=utf-8");
  assert.deepEqual(JSON.parse(await exported.blob.text()), packet);
  assert.equal(packet.snapshot.items.length, 1);
  assert.equal(packet.permission_metadata.credential_secrets_included, false);
  assert.equal(packet.permission_metadata.device_credentials_included, false);
  assert.equal(packet.permission_metadata.provider_tokens_included, false);
  assert.equal(packet.permission_metadata.active_authority_grants_included, false);
});

test("selected capsule rejects invalid selection, stale response, and failed export without sample fallback", async () => {
  let calls = 0;
  const forbiddenFetcher = async () => {
    calls += 1;
    throw new Error("invalid selection must fail before fetch");
  };
  await assert.rejects(panelModule.fetchSelectedPassportContextCapsule(exportSnapshot, [], forbiddenFetcher), /one to 50/);
  await assert.rejects(panelModule.fetchSelectedPassportContextCapsule(exportSnapshot, [exportSnapshot.items[0].id, exportSnapshot.items[0].id], forbiddenFetcher), /one to 50/);
  await assert.rejects(panelModule.fetchSelectedPassportContextCapsule(exportSnapshot, ["ctx-cccccccccccccccccccccccccccccccc"], forbiddenFetcher), /one to 50/);
  await assert.rejects(panelModule.fetchSelectedPassportContextCapsule(exportSnapshot, Array.from({ length: 51 }, (_, index) => `ctx-${String(index).padStart(32, "0")}`), forbiddenFetcher), /one to 50/);
  assert.equal(calls, 0, "invalid local selections must be rejected before network access");

  const routes = [];
  await assert.rejects(panelModule.fetchSelectedPassportContextCapsule(exportSnapshot, [exportSnapshot.items[1].id], async (url) => {
    routes.push(String(url));
    return new Response(JSON.stringify({ error: "the protected Passport snapshot changed" }), { status: 409 });
  }), /snapshot changed/);
  const mismatched = selectedCapsulePacket([exportSnapshot.items[0].id]);
  await assert.rejects(panelModule.fetchSelectedPassportContextCapsule(exportSnapshot, [exportSnapshot.items[1].id], async (url) => {
    routes.push(String(url));
    return new Response(JSON.stringify(mismatched), { status: 200 });
  }), /does not match the exact selected items/);
  const changedContent = structuredClone(selectedCapsulePacket());
  changedContent.snapshot.items[0].versions[0].body = "Different content at the same revision.";
  await assert.rejects(panelModule.fetchSelectedPassportContextCapsule(exportSnapshot, [exportSnapshot.items[1].id], async (url) => {
    routes.push(String(url));
    return new Response(JSON.stringify(changedContent), { status: 200 });
  }), /does not match the exact selected items/);
  const missingCompartmentDisclosure = selectedCapsulePacket();
  missingCompartmentDisclosure.excluded_fields = ["credential_secrets", "device_credentials", "provider_tokens", "active_authority_grants"];
  await assert.rejects(panelModule.fetchSelectedPassportContextCapsule(exportSnapshot, [exportSnapshot.items[1].id], async (url) => {
    routes.push(String(url));
    return new Response(JSON.stringify(missingCompartmentDisclosure), { status: 200 });
  }), /does not match the exact selected items/);
  assert.equal(routes.length, 4);
  assert(routes.every((route) => route.includes("format=selected-capsule")));
  assert(routes.every((route) => !route.includes("synthetic-capsule")), "failed real export must never fall back to the sample endpoint");
});

test("selected export refuses a matching item packet with a wrong digest and supports cancellation before download", async () => {
  const wrongDigest = selectedCapsulePacket();
  await assert.rejects(panelModule.fetchSelectedPassportContextCapsule(exportSnapshot, [exportSnapshot.items[1].id], async () =>
    new Response(JSON.stringify(wrongDigest), { status: 200 })), /mismatched content digest; no download was created/);

  const controller = new AbortController();
  let releaseResponse;
  let request;
  const pending = new Promise((resolve) => { releaseResponse = resolve; });
  const exportPromise = panelModule.fetchSelectedPassportContextCapsule(exportSnapshot, [exportSnapshot.items[1].id], async (url, options) => {
    request = { url: String(url), options };
    return pending;
  }, controller.signal);
  assert.equal(request.options.signal, controller.signal);
  assert.equal(request.options.method, "GET");
  controller.abort();
  releaseResponse(new Response(JSON.stringify(await packetWithValidContentDigest(selectedCapsulePacket())), { status: 200 }));
  await assert.rejects(exportPromise, /export was cancelled; no download was created/);

  const html = renderToStaticMarkup(React.createElement(panelModule.PassportContextCapsuleExportReview, {
    snapshot: exportSnapshot, selectedItemIDs: [exportSnapshot.items[1].id], confirmed: true, busy: true,
    exporting: true, onCancelExport: () => {}, onToggleItem: () => {}, onConfirm: () => {},
    onReload: () => {}, onReset: () => {}, onExport: () => {}, lastExport: null,
    onInspectLastExport: () => {}, onClearLastExport: () => {},
  }));
  assert.match(html, /<button[^>]*>Cancel export<\/button>/);
  assert.doesNotMatch(html, /last exported capsule round-trip/i);
});

test("round-trip inspector sends the exact exported Blob to the local owner preview and rejects mismatched or write-enabled responses", async () => {
  const packet = selectedCapsulePacket([exportSnapshot.items[0].id]);
  const modelProvenance = {
    ...provenance,
    capture_mode: "model_reviewed",
    model_name: "synthetic-local-model",
    model_digest: "e".repeat(64),
    model_qualification_status: "not_qualified",
  };
  packet.snapshot.items[0].versions[0].provenance = modelProvenance;
  await packetWithValidContentDigest(packet);
  const blob = new Blob([JSON.stringify(packet)], { type: "application/json;charset=utf-8" });
  let request;
  const result = await panelModule.inspectPassportContextCapsuleBlob(blob, async (url, options) => {
    request = { url: String(url), options };
    return new Response(JSON.stringify({
      packet,
      review_only: true,
      persisted: false,
      authority_created: false,
      provider_actionable: false,
      notice: "Untrusted, read-only preview.",
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  });

  assert.equal(request.url, "/api/v1/passport/context/import-preview");
  assert.equal(request.options.method, "POST");
  assert.equal(request.options.credentials, "same-origin");
  assert.equal(request.options.cache, "no-store");
  assert.equal(request.options.headers["Content-Type"], "application/json");
  assert.equal(request.options.body, blob, "inspection receives the same bytes that were exported");
  assert.equal(result.review_only, true);
  assert.equal(result.persisted, false);
  assert.deepEqual(result.packet.snapshot.items[0].versions[0].provenance, modelProvenance, "source and model provenance survive the round trip");

  const mismatched = structuredClone(packet);
  mismatched.snapshot.items[0].versions[0].body = "Different body";
  await assert.rejects(panelModule.inspectPassportContextCapsuleBlob(blob, async () => new Response(JSON.stringify({
    packet: mismatched, review_only: true, persisted: false, authority_created: false, provider_actionable: false,
  }), { status: 200 })), /required untrusted, read-only review boundary/);
  await assert.rejects(panelModule.inspectPassportContextCapsuleBlob(blob, async () => new Response(JSON.stringify({
    packet, review_only: true, persisted: true, authority_created: false, provider_actionable: false,
  }), { status: 200 })), /required untrusted, read-only review boundary/);

  let calls = 0;
  await assert.rejects(panelModule.inspectPassportContextCapsuleBlob(new Blob(["not-json"]), async () => {
    calls += 1;
    return new Response("{}", { status: 200 });
  }), /not valid JSON/);
  assert.equal(calls, 0, "malformed local data is rejected before the API request");

  const selectedFile = new File([blob], "bhg-passport-context-v2-rev-9.json", { type: blob.type });
  await assert.rejects(panelModule.inspectPassportContextCapsuleFile(selectedFile, async () => new Response(JSON.stringify({
    packet: mismatched, review_only: true, persisted: false, authority_created: false, provider_actionable: false,
    notice: "synthetic response bound to another packet",
  }), { status: 200 })), /required untrusted, read-only review boundary/,
  "the mounted file-input path refuses a response for different content");
});

test("legacy v1 capsule preview preserves unknown compartment scope and rejects unsupported exclusion claims", async () => {
  const packet = selectedCapsulePacket();
  packet.version = 1;
  packet.excluded_fields = ["credential_secrets", "device_credentials", "provider_tokens", "active_authority_grants"];
  await packetWithValidContentDigest(packet);
  const blob = new Blob([JSON.stringify(packet)], { type: "application/json;charset=utf-8" });
  let calls = 0;
  const inspected = await panelModule.inspectPassportContextCapsuleBlob(blob, async () => {
    calls += 1;
    return new Response(JSON.stringify({
      packet,
      review_only: true,
      persisted: false,
      authority_created: false,
      provider_actionable: false,
      notice: "Legacy synthetic packet preview.",
    }), { status: 200 });
  });
  const html = renderToStaticMarkup(React.createElement(panelModule.PassportContextCapsulePreviewCard, {
    preview: inspected,
    selectedItemID: exportSnapshot.items[1].id,
    onSelectItem: () => {},
  }));
  assert.equal(calls, 1, "known legacy v1 exclusion metadata remains inspectable");
  assert.match(html, /Adult compartment binding is not stated in this older capsule/);
  assert.match(html, /Do not infer a recipient or use this file for cross-adult transfer/);

  const unsupported = structuredClone(packet);
  unsupported.excluded_fields.push("unknown_scope_claim");
  let unsupportedCalls = 0;
  await assert.rejects(panelModule.inspectPassportContextCapsuleBlob(new Blob([JSON.stringify(unsupported)]), async () => {
    unsupportedCalls += 1;
    return new Response("{}", { status: 200 });
  }), /supported, versioned Passport context capsule/);
  assert.equal(unsupportedCalls, 0, "unknown scope metadata is rejected before local API inspection");
});

test("capsule import rejects duplicate keys, unknown nested fields, and tampered content before preview", async () => {
  const validPacket = await packetWithValidContentDigest();
  const validJSON = JSON.stringify(validPacket);
  const duplicateKeyPackets = [
    validJSON.replace('"format":"bhg.passport.context"', '"format":"bhg.passport.context","format":"bhg.passport.context"'),
    validJSON.replace(
      `"title":${JSON.stringify(validPacket.snapshot.items[0].versions[0].title)}`,
      `"title":${JSON.stringify(validPacket.snapshot.items[0].versions[0].title)},"title":${JSON.stringify(validPacket.snapshot.items[0].versions[0].title)}`,
    ),
    validJSON.replace(
      `"source_id":${JSON.stringify(validPacket.snapshot.items[0].versions[0].provenance.source_id)}`,
      `"source_id":${JSON.stringify(validPacket.snapshot.items[0].versions[0].provenance.source_id)},"source_id":${JSON.stringify(validPacket.snapshot.items[0].versions[0].provenance.source_id)}`,
    ),
    validJSON.replace('"format":"bhg.passport.context"', '"format":"bhg.passport.context","\\u0066ormat":"bhg.passport.context"'),
  ];
  for (const duplicateJSON of duplicateKeyPackets) {
    assert.notEqual(duplicateJSON, validJSON, "each nested duplicate-key fixture must contain a duplicate property");
    let calls = 0;
    await assert.rejects(panelModule.inspectPassportContextCapsuleBlob(new Blob([duplicateJSON]), async () => {
      calls += 1;
      return new Response("{}", { status: 200 });
    }), /duplicate object keys/u);
    assert.equal(calls, 0, "duplicate packet or nested keys are rejected before the preview API");
  }

  const unknownFieldPackets = [
    { name: "envelope", packet: { ...structuredClone(validPacket), unrecognized_packet_field: true } },
    { name: "snapshot", packet: { ...structuredClone(validPacket), snapshot: { ...structuredClone(validPacket.snapshot), future_snapshot_field: true } } },
    { name: "version", packet: structuredClone(validPacket) },
    { name: "provenance", packet: structuredClone(validPacket) },
  ];
  unknownFieldPackets[2].packet.snapshot.items[0].versions[0].future_version_field = "ignored by no importer";
  unknownFieldPackets[3].packet.snapshot.items[0].versions[0].provenance.future_provenance_field = "ignored by no importer";
  for (const scenario of unknownFieldPackets) {
    let calls = 0;
    await assert.rejects(panelModule.inspectPassportContextCapsuleBlob(
      new Blob([JSON.stringify(scenario.packet)]),
      async () => { calls += 1; return new Response("{}", { status: 200 }); },
    ), /supported, versioned Passport context capsule/u, scenario.name);
    assert.equal(calls, 0, `${scenario.name} fields are rejected before the preview API`);
  }

  const tamperedCases = [
    { name: "digest", packet: { ...structuredClone(validPacket), content_sha256: "0".repeat(64) } },
    { name: "version content", packet: structuredClone(validPacket) },
    { name: "provenance digest", packet: structuredClone(validPacket) },
  ];
  tamperedCases[1].packet.snapshot.items[0].versions[0].body = "Changed after the packet digest was computed.";
  tamperedCases[2].packet.snapshot.items[0].versions[0].provenance.source_sha256 = "0".repeat(64);
  for (const scenario of tamperedCases) {
    let calls = 0;
    await assert.rejects(panelModule.inspectPassportContextCapsuleBlob(
      new Blob([JSON.stringify(scenario.packet)]),
      async () => { calls += 1; return new Response("{}", { status: 200 }); },
    ), /content digest does not match/u, scenario.name);
    assert.equal(calls, 0, `${scenario.name} integrity mismatch is rejected before the preview API`);
  }

  const changedClaims = [
    { name: "exclusion", packet: structuredClone(validPacket) },
    { name: "permission", packet: structuredClone(validPacket) },
  ];
  changedClaims[0].packet.excluded_fields[4] = "provider_mail_write_scope";
  changedClaims[1].packet.permission_metadata.provider_tokens_included = true;
  for (const scenario of changedClaims) {
    await packetWithValidContentDigest(scenario.packet);
    let calls = 0;
    await assert.rejects(panelModule.inspectPassportContextCapsuleFile(
      new File([JSON.stringify(scenario.packet)], "changed-claim-synthetic.json", { type: "application/json" }),
      async () => { calls += 1; return new Response("{}", { status: 200 }); },
    ), /supported, versioned Passport context capsule/u, scenario.name);
    assert.equal(calls, 0, `${scenario.name} drift fails before the local preview API even with a recomputed digest`);
  }
});

test("recomputed capsule digest cannot disguise repeated or skipped version history", async () => {
  for (const number of [1, 3]) {
    const packet = structuredClone(await packetWithValidContentDigest());
    packet.snapshot.items[0].versions[1].number = number;
    await packetWithValidContentDigest(packet);
    let previewCalls = 0;
    await assert.rejects(panelModule.inspectPassportContextCapsuleBlob(
      new Blob([JSON.stringify(packet)]),
      async () => {
        previewCalls += 1;
        return new Response(JSON.stringify({ packet, review_only: true, persisted: false,
          authority_created: false, provider_actionable: false, notice: "Synthetic preview." }), { status: 200 });
      },
    ), /supported, versioned Passport context capsule/u);
    assert.equal(previewCalls, 0, "invalid version history must not reach the preview API");
  }
});

test("round-trip revalidates exact Passport revision and selected items before preview", async () => {
  const packet = await packetWithValidContentDigest();
  const receipt = lastExportReceipt(packet);
  for (const [name, currentSnapshot] of [
    ["selected item forgotten", { ...structuredClone(exportSnapshot), items: [structuredClone(exportSnapshot.items[0])] }],
    ["store revision changed", { ...structuredClone(exportSnapshot), revision: exportSnapshot.revision + 1 }],
  ]) {
    const requests = [];
    await assert.rejects(panelModule.inspectCurrentPassportContextCapsuleExport(receipt, async (url, options) => {
      requests.push({ url: String(url), options });
      return new Response(JSON.stringify(currentSnapshot), { status: 200 });
    }), /UNKNOWN.*quarantined.*no round-trip preview.*authority change/);
    assert.equal(requests.length, 1, `${name} must stop after the read-only freshness check`);
    assert.equal(requests[0].url, "/api/v1/passport/context/items");
    assert.equal(requests[0].options.method, "GET");
    assert.equal(requests.some(({ options }) => options.method !== "GET"), false, `${name} must not submit preview or mutation requests`);
  }

  const requests = [];
  const preview = await panelModule.inspectCurrentPassportContextCapsuleExport(receipt, async (url, options) => {
    requests.push({ url: String(url), options });
    if (String(url) === "/api/v1/passport/context/items") {
      return new Response(JSON.stringify(exportSnapshot), { status: 200 });
    }
    return new Response(JSON.stringify({
      packet,
      review_only: true,
      persisted: false,
      authority_created: false,
      provider_actionable: false,
      notice: "Synthetic read-only preview.",
    }), { status: 200 });
  });
  assert.equal(preview.review_only, true);
  assert.deepEqual(requests.map(({ url }) => url), [
    "/api/v1/passport/context/items",
    "/api/v1/passport/context/import-preview",
    "/api/v1/passport/context/items",
  ]);
  assert.deepEqual(requests.map(({ options }) => options.method), ["GET", "POST", "GET"]);
});

test("round-trip quarantines a selected item forgotten while read-only preview is pending", async () => {
  const packet = await packetWithValidContentDigest();
  const receipt = lastExportReceipt(packet);
  const sibling = structuredClone(exportSnapshot.items[0]);
  let current = exportSnapshot;
  const requests = [];
  let staleError;
  await assert.rejects(panelModule.inspectCurrentPassportContextCapsuleExport(receipt, async (url, options) => {
    requests.push([String(url), options.method]);
    if (String(url) === "/api/v1/passport/context/items") {
      return new Response(JSON.stringify(current), { status: 200 });
    }
    assert.equal(String(url), "/api/v1/passport/context/import-preview");
    current = { ...exportSnapshot, revision: exportSnapshot.revision + 1, items: [sibling] };
    return new Response(JSON.stringify({
      packet, review_only: true, persisted: false, authority_created: false,
      provider_actionable: false, notice: "Synthetic read-only preview.",
    }), { status: 200 });
  }), (error) => {
    staleError = error;
    return /UNKNOWN.*quarantined.*preview response was discarded/.test(error.message);
  });
  assert.deepEqual(requests, [
    ["/api/v1/passport/context/items", "GET"],
    ["/api/v1/passport/context/import-preview", "POST"],
    ["/api/v1/passport/context/items", "GET"],
  ], "only the existing read-only preview POST is followed by exact GET reconciliation");
  assert.deepEqual(current.items.map(({ id }) => id), [sibling.id], "the unrelated sibling remains in the fake current store");
  const quarantined = renderToStaticMarkup(React.createElement(panelModule.PassportContextCapsuleExportReview, {
    snapshot: exportSnapshot, selectedItemIDs: [], confirmed: false, busy: false,
    onToggleItem() {}, onConfirm() {}, onReload() {}, onReset() {}, onExport() {},
    lastExport: { filename: receipt.filename, byteLength: receipt.blob.size, quarantined: true,
      quarantineReason: staleError.message },
    onInspectLastExport() {}, onClearLastExport() {},
  }));
  assert.match(quarantined, /Quarantined \/ UNKNOWN/);
  assert.match(quarantined, /preview response was discarded/);
  assert.match(quarantined, /<button[^>]*disabled=""[^>]*>Inspect last export<\/button>/);
  assert.doesNotMatch(quarantined, /same current Passport record|trusted import/);
});

test("export review names departing items, warns plaintext, and disables export until separate confirmation", () => {
  const props = {
    snapshot: exportSnapshot,
    selectedItemIDs: [exportSnapshot.items[1].id],
    busy: false,
    onToggleItem() {},
    onConfirm() {},
    onReload() {},
    onReset() {},
    onExport() {},
    lastExport: null,
    onInspectLastExport() {},
    onClearLastExport() {},
  };
  const unconfirmed = renderToStaticMarkup(React.createElement(panelModule.PassportContextCapsuleExportReview, { ...props, confirmed: false }));
  assert.match(unconfirmed, /Plaintext JSON/);
  assert.match(unconfirmed, /Compartment boundary/);
  assert.match(unconfirmed, /does not identify an adult(?:&#x27;|&#39;|')s private compartment/);
  assert.match(unconfirmed, /Do not use it to transfer context between adults/);
  assert.match(unconfirmed, /anyone who gets this file can read/);
  assert.match(unconfirmed, /Items that will leave BHG/);
  assert.match(unconfirmed, /Synthetic second plan/);
  assert.match(unconfirmed, /Synthetic second context only/);
  assert.match(unconfirmed, /Inspect all 2 exported versions/);
  assert.match(unconfirmed, /Synthetic historical plan text replaced by the later owner correction/);
  assert.match(unconfirmed, /source-synthetic-plan-history/);
  assert.match(unconfirmed, /Model qualification/);
  assert.match(unconfirmed, /not_qualified/);
  assert.doesNotMatch(unconfirmed, /Synthetic first context only/, "unselected items stay out of the leaving-BHG review");
  assert.match(unconfirmed, /Exact snapshot revision/);
  assert.match(unconfirmed, /I reviewed these exact items and confirm exporting them as readable plaintext JSON/);
  assert.match(unconfirmed, /<button[^>]*disabled=""[^>]*>Export selected items<\/button>/);

  const confirmed = renderToStaticMarkup(React.createElement(panelModule.PassportContextCapsuleExportReview, { ...props, confirmed: true }));
  assert.match(confirmed, /<button[^>]*>Export selected items<\/button>/);
  assert.match(confirmed, /not an encrypted backup/);

  const roundTrip = renderToStaticMarkup(React.createElement(panelModule.PassportContextCapsuleExportReview, {
    ...props,
    confirmed: false,
    lastExport: { filename: "bhg-passport-context-v2-rev-9.json", byteLength: 2048 },
  }));
  assert.match(roundTrip, /Read-only round-trip check/);
  assert.match(roundTrip, /temporary plaintext copy is held in this page/);
  assert.match(roundTrip, /Inspect last export/);
  assert.match(roundTrip, /does not import or save any data/);
  assert.match(roundTrip, /Clear page copy/);

  const quarantined = renderToStaticMarkup(React.createElement(panelModule.PassportContextCapsuleExportReview, {
    ...props,
    lastExport: {
      filename: "bhg-passport-context-v2-rev-9.json",
      byteLength: 2048,
      quarantined: true,
      quarantineReason: "Passport freshness could not be verified (UNKNOWN).",
    },
  }));
  assert.match(quarantined, /Quarantined \/ UNKNOWN/);
  assert.match(quarantined, /Passport freshness could not be verified/);
  assert.match(quarantined, /<button[^>]*disabled=""[^>]*>Inspect last export<\/button>/);
  assert.match(quarantined, /Clear page copy/);
});

test("changing or clearing selection resets the separate export confirmation", () => {
  const selected = panelModule.updatePassportContextExportSelection([], exportSnapshot.items[0].id, true);
  assert.deepEqual(selected, { itemIDs: [exportSnapshot.items[0].id], confirmed: false });
  const changed = panelModule.updatePassportContextExportSelection([exportSnapshot.items[0].id], exportSnapshot.items[1].id, true);
  assert.deepEqual(changed, { itemIDs: [exportSnapshot.items[0].id, exportSnapshot.items[1].id], confirmed: false });
  const cleared = panelModule.resetPassportContextExportSelection();
  assert.deepEqual(cleared, { itemIDs: [], confirmed: false });

  const failure = renderToStaticMarkup(React.createElement(panelModule.PassportContextCapsuleExportFeedback, {
    error: "protected personal storage is not qualified; no sample was substituted",
    notice: "",
  }));
  assert.match(failure, /role="alert"/);
  assert.match(failure, /no sample was substituted/);
});
