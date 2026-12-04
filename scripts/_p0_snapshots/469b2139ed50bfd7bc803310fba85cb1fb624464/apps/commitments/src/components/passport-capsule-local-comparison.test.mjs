import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let comparisonModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  comparisonModule = await vite.ssrLoadModule("/src/components/PassportCapsuleLocalComparisonPanel.tsx");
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

function preview(items = [item()]) {
  return {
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
      content_sha256: "d".repeat(64),
    },
    review_only: true,
    persisted: false,
    authority_created: false,
    provider_actionable: false,
    notice: "Packet content is untrusted and non-authoritative.",
  };
}

test("comparison separates exact matches, changed same-ID records, and capsule-only candidates", () => {
  const importedExact = item();
  const importedChanged = item("ctx-00000000000000000000000000000002", "Imported wording.");
  const importedCandidate = item("ctx-00000000000000000000000000000003", "New candidate wording.");
  const importedChangedProvenance = item("ctx-00000000000000000000000000000004", "Same wording.");
  const currentChangedProvenance = item(importedChangedProvenance.id, "Same wording.");
  currentChangedProvenance.versions[0].provenance.source_sha256 = "e".repeat(64);
  const localChanged = item(importedChanged.id, "Current wording.");
  const comparison = comparisonModule.comparePassportCapsuleWithCurrentSnapshot(
    preview([importedExact, importedChanged, importedCandidate, importedChangedProvenance]),
    snapshot([item(), localChanged, currentChangedProvenance]),
    "ready",
  );
  assert.equal(comparison.status, "ready");
  assert.deepEqual(comparison.rows.map((row) => row.outcome), ["identical", "conflict", "candidate", "conflict"]);
  assert.equal(comparison.rows[0].sourceReferences[0], "fixture-plan-7");
  assert.equal(comparison.currentRevision, 4);
  assert.equal(comparison.importedRevision, 2);
});

test("unavailable or loading current state never labels capsule records as new", () => {
  const pending = comparisonModule.comparePassportCapsuleWithCurrentSnapshot(preview(), null, "loading");
  const unavailable = comparisonModule.comparePassportCapsuleWithCurrentSnapshot(preview(), null, "unavailable");
  assert.equal(pending.status, "waiting");
  assert.equal(unavailable.status, "unknown");
  assert.match(unavailable.message, /No match or conflict result can be established/);
});

test("comparison refuses malformed or write-enabled preview claims", () => {
  const writable = preview();
  writable.authority_created = true;
  const result = comparisonModule.comparePassportCapsuleWithCurrentSnapshot(writable, snapshot(), "ready");
  assert.equal(result.status, "invalid");
  assert.match(result.message, /claims writes or authority/);
});

test("duplicate IDs, oversized snapshots, and malformed provenance fail closed", () => {
  const duplicateCurrent = snapshot([item(), item()]);
  assert.equal(comparisonModule.comparePassportCapsuleWithCurrentSnapshot(preview(), duplicateCurrent, "ready").status, "unknown");

  const tooMany = snapshot(Array.from({ length: 201 }, (_, index) => item(`ctx-${index.toString(16).padStart(32, "0")}`)));
  assert.equal(comparisonModule.comparePassportCapsuleWithCurrentSnapshot(preview(), tooMany, "ready").status, "unknown");

  const malformed = preview([item()]);
  malformed.packet.snapshot.items[0].versions[0].provenance.source_sha256 = "bad";
  assert.equal(comparisonModule.comparePassportCapsuleWithCurrentSnapshot(malformed, snapshot(), "ready").status, "invalid");
});

test("rendered panel shows current and capsule revisions plus the untrusted no-write boundary", () => {
  const html = renderToStaticMarkup(React.createElement(comparisonModule.default, {
    preview: preview(),
    currentSnapshot: snapshot(),
    currentState: "ready",
  }));
  assert.match(html, /Compare with current Passport/);
  assert.match(html, /pp-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb · r2/);
  assert.match(html, /pp-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa · r4/);
  assert.match(html, /Same ID and exact record data/);
  assert.match(html, /The capsule remains an untrusted, review-only preview/);
  assert.match(html, /No data was saved, adopted, deleted, or granted authority/);
  assert.doesNotMatch(html, /Synthetic wording\./, "comparison does not repeat imported body text");
});

test("rendered panel reports UNKNOWN rather than showing stale match results", () => {
  const html = renderToStaticMarkup(React.createElement(comparisonModule.default, {
    preview: preview(),
    currentSnapshot: null,
    currentState: "unavailable",
  }));
  assert.match(html, /role="alert"/);
  assert.match(html, /No match or conflict result can be established/);
  assert.doesNotMatch(html, /data-outcome=/);
});
