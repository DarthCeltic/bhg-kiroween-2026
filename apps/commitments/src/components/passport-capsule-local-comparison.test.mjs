import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let comparisonModule;
let capsuleModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  comparisonModule = await vite.ssrLoadModule("/src/components/PassportCapsuleLocalComparisonPanel.tsx");
  capsuleModule = await vite.ssrLoadModule("/src/components/PassportContextCapsuleReview.tsx");
});

after(async () => {
  await vite?.close();
});

const provenance = {
  source_id: "source-synthetic-1",
  source_kind: "synthetic",
  source_ref: "fixture-plan-7",
  message_ref: "passage-1",
  source_sha256: "a".repeat(64),
  message_sha256: "b".repeat(64),
  start_byte: 0,
  end_byte: 14,
  quote_sha256: "c".repeat(64),
  capture_mode: "owner_selected",
  review_state: "owner_reviewed",
};

function item(id = "ctx-00000000000000000000000000000001", body = "Synthetic wording.") {
  return {
    id,
    kind: "note",
    versions: [{ number: 1, title: "Synthetic title", body, saved_at: "2026-11-05T10:00:00Z", provenance: { ...provenance } }],
  };
}

function snapshot(items = [item()], store_id = "pp-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", revision = 4) {
  return { store_id, revision, items };
}

async function preview(items = [item()]) {
  const result = {
    packet: {
      format: "bhg.passport.context",
      version: 1,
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
      excluded_fields: ["credential_secrets", "device_credentials", "provider_tokens", "active_authority_grants"],
      snapshot: snapshot(items, "pp-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", 2),
      content_sha256: "",
    },
    review_only: true,
    persisted: false,
    authority_created: false,
    provider_actionable: false,
    notice: "Packet content is untrusted and non-authoritative.",
  };
  result.packet.content_sha256 = await capsuleModule.computePassportContextCapsuleContentSHA256(result.packet);
  return result;
}

test("comparison separates exact matches, changed same-ID records, and capsule-only candidates", async () => {
  const importedExact = item();
  const importedChanged = item("ctx-00000000000000000000000000000002", "Imported wording.");
  const importedCandidate = item("ctx-00000000000000000000000000000003", "New candidate wording.");
  const importedChangedProvenance = item("ctx-00000000000000000000000000000004", "Same wording.");
  const currentChangedProvenance = item(importedChangedProvenance.id, "Same wording.");
  currentChangedProvenance.versions[0].provenance.source_sha256 = "e".repeat(64);
  const localChanged = item(importedChanged.id, "Current wording.");
  const comparison = comparisonModule.comparePassportCapsuleWithCurrentSnapshot(
    await preview([importedExact, importedChanged, importedCandidate, importedChangedProvenance]),
    snapshot([item(), localChanged, currentChangedProvenance]),
    "ready",
  );
  assert.equal(comparison.status, "ready");
  assert.deepEqual(comparison.rows.map((row) => row.outcome), ["identical", "conflict", "candidate", "conflict"]);
  assert.equal(comparison.rows[0].sourceReferences[0], "fixture-plan-7");
  assert.equal(comparison.rows[0].packetSourceSHA256, "a".repeat(64));
  assert.equal(comparison.rows[0].currentQuoteSHA256, "c".repeat(64));
  assert.equal(comparison.rows[2].currentSourceSHA256, null, "a packet-only item has no current provenance readback");
  assert.equal(comparison.currentRevision, 4);
  assert.equal(comparison.importedRevision, 2);
});

test("the downloaded v2 capsule reaches read-only comparison with its compartment exclusion intact", async () => {
  const imported = await preview();
  imported.packet.version = 2;
  imported.packet.excluded_fields.push("adult_compartment_binding");
  imported.packet.content_sha256 = await capsuleModule.computePassportContextCapsuleContentSHA256(imported.packet);
  const comparison = comparisonModule.comparePassportCapsuleWithCurrentSnapshot(imported, snapshot(), "ready");
  assert.equal(comparison.status, "ready");
  assert.equal(comparison.rows[0].outcome, "identical");
  const html = renderToStaticMarkup(React.createElement(comparisonModule.default, {
    preview: imported, currentSnapshot: snapshot(), currentState: "ready",
  }));
  assert.match(html, /Same ID and exact record data/);
  assert.match(html, /No data was saved, adopted, deleted, or granted authority/);

  const changedExclusion = structuredClone(imported);
  changedExclusion.packet.excluded_fields[4] = "provider_mail_write_scope";
  assert.equal(comparisonModule.comparePassportCapsuleWithCurrentSnapshot(changedExclusion, snapshot(), "ready").status, "invalid");
  const changedPermission = structuredClone(imported);
  changedPermission.packet.permission_metadata.provider_tokens_included = true;
  assert.equal(comparisonModule.comparePassportCapsuleWithCurrentSnapshot(changedPermission, snapshot(), "ready").status, "invalid");
});

test("unavailable or loading current state never labels capsule records as new", async () => {
  const imported = await preview();
  const pending = comparisonModule.comparePassportCapsuleWithCurrentSnapshot(imported, null, "loading");
  const unavailable = comparisonModule.comparePassportCapsuleWithCurrentSnapshot(imported, null, "unavailable");
  assert.equal(pending.status, "waiting");
  assert.equal(unavailable.status, "unknown");
  assert.match(unavailable.message, /No match or conflict result can be established/);
});

test("comparison refuses malformed or write-enabled preview claims", async () => {
  const writable = await preview();
  writable.authority_created = true;
  const result = comparisonModule.comparePassportCapsuleWithCurrentSnapshot(writable, snapshot(), "ready");
  assert.equal(result.status, "invalid");
  assert.match(result.message, /claims writes or authority/);
});

test("duplicate IDs, oversized snapshots, and malformed provenance fail closed", async () => {
  const imported = await preview();
  const duplicateCurrent = snapshot([item(), item()]);
  assert.equal(comparisonModule.comparePassportCapsuleWithCurrentSnapshot(imported, duplicateCurrent, "ready").status, "unknown");

  const tooMany = snapshot(Array.from({ length: 201 }, (_, index) => item(`ctx-${index.toString(16).padStart(32, "0")}`)));
  assert.equal(comparisonModule.comparePassportCapsuleWithCurrentSnapshot(imported, tooMany, "ready").status, "unknown");

  const malformed = await preview([item()]);
  malformed.packet.snapshot.items[0].versions[0].provenance.source_sha256 = "bad";
  assert.equal(comparisonModule.comparePassportCapsuleWithCurrentSnapshot(malformed, snapshot(), "ready").status, "invalid");
});

test("rendered comparison refuses a digest-valid packet with broken version lineage", async () => {
  const original = item();
  for (const number of [1, 3]) {
    const changed = structuredClone(original);
    changed.versions.push({ ...changed.versions[0], number, body: "Synthetic revised wording." });
    const imported = await preview([changed]);
    const comparison = comparisonModule.comparePassportCapsuleWithCurrentSnapshot(imported, snapshot([original]), "ready");
    assert.equal(comparison.status, "invalid");
    const html = renderToStaticMarkup(React.createElement(comparisonModule.default, {
      preview: imported, currentSnapshot: snapshot([original]), currentState: "ready",
    }));
    assert.match(html, /Comparison was refused/);
    assert.doesNotMatch(html, /data-outcome=|Same ID, changed version or provenance/);
  }
});

test("rendered panel shows current and capsule revisions plus the untrusted no-write boundary", async () => {
  const html = renderToStaticMarkup(React.createElement(comparisonModule.default, {
    preview: await preview(),
    currentSnapshot: snapshot(),
    currentState: "ready",
  }));
  assert.match(html, /Compare with current Passport/);
  assert.match(html, /pp-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb · r2/);
  assert.match(html, /pp-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa · r4/);
  assert.match(html, /Same ID and exact record data/);
  assert.match(html, /The capsule remains an untrusted, review-only preview/);
  assert.match(html, /No data was saved, adopted, deleted, or granted authority/);
  assert.match(html, /Packet latest-version source SHA-256 claim/);
  assert.match(html, /Current latest-version quote SHA-256 readback/);
  assert.match(html, /separate exact scoped-forget review and fresh readback/);
  assert.doesNotMatch(html, /Synthetic wording\./, "comparison does not repeat imported body text");
});

test("rendered panel reports UNKNOWN rather than showing stale match results", async () => {
  const html = renderToStaticMarkup(React.createElement(comparisonModule.default, {
    preview: await preview(),
    currentSnapshot: null,
    currentState: "unavailable",
  }));
  assert.match(html, /role="alert"/);
  assert.match(html, /No match or conflict result can be established/);
  assert.doesNotMatch(html, /data-outcome=/);
});

test("tampered packet content or digest cannot render comparison rows", async () => {
  const imported = await preview();
  const tamperedBody = structuredClone(imported);
  tamperedBody.packet.snapshot.items[0].versions[0].body = "Changed synthetic wording.";
  const alteredDigest = structuredClone(imported);
  alteredDigest.packet.content_sha256 = "d".repeat(64);
  for (const tampered of [tamperedBody, alteredDigest]) {
    const result = comparisonModule.comparePassportCapsuleWithCurrentSnapshot(tampered, snapshot(), "ready");
    assert.equal(result.status, "invalid");
    assert.match(result.message, /content digest does not match/);
    const html = renderToStaticMarkup(React.createElement(comparisonModule.default, {
      preview: tampered, currentSnapshot: snapshot(), currentState: "ready",
    }));
    assert.match(html, /Comparison was refused/);
    assert.doesNotMatch(html, /data-outcome=|Same ID and exact record data/);
  }
});

test("canonical digest verification tolerates JSON key order and Go timestamp normalization", async () => {
  const importedItem = item();
  importedItem.versions[0].body = "Synthetic <ñ> wording.";
  importedItem.versions[0].saved_at = "2026-11-05T10:00:00.123000Z";
  const imported = await preview([importedItem]);
  imported.packet.permission_metadata = Object.fromEntries(Object.entries(imported.packet.permission_metadata).reverse());
  assert.equal(comparisonModule.comparePassportCapsuleWithCurrentSnapshot(imported, snapshot([importedItem]), "ready").status, "ready");
  imported.packet.snapshot.items[0].versions[0].saved_at = "2026-11-05T10:00:00.123001Z";
  assert.equal(comparisonModule.comparePassportCapsuleWithCurrentSnapshot(imported, snapshot([importedItem]), "ready").status, "invalid");
});
