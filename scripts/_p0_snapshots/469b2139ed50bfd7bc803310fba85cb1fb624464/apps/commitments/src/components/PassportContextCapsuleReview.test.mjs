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
            capture_mode: "owner_selected",
            review_state: "owner_reviewed",
          },
        }],
      }],
    },
    content_sha256: "e".repeat(64),
  };
  let request;
  const blob = await panelModule.fetchSyntheticPassportContextCapsule(async (url, options) => {
    request = { url, options };
    return new Response(JSON.stringify(packet), { status: 200, headers: { "Content-Type": "application/json" } });
  });
  assert.equal(request.url, "/api/v1/passport/context/items?format=synthetic-capsule");
  assert.deepEqual(request.options, { method: "GET", credentials: "same-origin", cache: "no-store" });
  assert.equal(blob.type, "application/json;charset=utf-8");
  assert.deepEqual(JSON.parse(await blob.text()), packet);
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

test("selected capsule request binds exact store/revision/items and excludes authority metadata", async () => {
  let request;
  const packet = selectedCapsulePacket();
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
});

test("legacy v1 capsule preview preserves unknown compartment scope and rejects unsupported exclusion claims", async () => {
  const packet = selectedCapsulePacket();
  packet.version = 1;
  packet.excluded_fields = ["credential_secrets", "device_credentials", "provider_tokens", "active_authority_grants"];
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

test("round-trip revalidates exact Passport revision and selected items before preview", async () => {
  const packet = selectedCapsulePacket();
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
  ]);
  assert.deepEqual(requests.map(({ options }) => options.method), ["GET", "POST"]);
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
