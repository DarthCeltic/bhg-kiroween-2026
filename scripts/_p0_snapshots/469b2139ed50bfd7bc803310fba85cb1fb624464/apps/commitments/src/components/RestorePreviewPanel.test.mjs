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
  panelModule = await vite.ssrLoadModule("/src/components/RestorePreviewPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function syntheticPreviewResult(overrides = {}) {
  return {
    synthetic_only: true,
    restored: false,
    activation_allowed: false,
    authentication_status: "not_authenticated",
    deletion_checkpoint_status: "not_qualified",
    preview: {
      state: "quarantined",
      schema_version: 1,
      archive_bytes: 512,
      archive_sha256: "a".repeat(64),
      payload_digests_verified: true,
      payload_entry_count: 1,
      payload_bytes: 43,
      entries: [{ path: "payload/synthetic-state.bin", size: 43, sha256: "b".repeat(64) }],
    },
    restore_blockers: [
      "This is a generated synthetic fixture, not a selected owner backup.",
      "Member digests check byte consistency only; archive origin is not authenticated.",
      "This preview does not open or verify an encrypted database, recovery key, or history chain.",
      "An independent rollback-resistant deletion checkpoint and crash-safe product activation are not qualified.",
    ],
    ...overrides,
  };
}

test("panel explains the synthetic-only, preview-only boundary before consent", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /built-in in-memory synthetic archive/);
  assert.match(html, /does not select or read a backup file/);
  assert.match(html, /I confirm this preview uses only the synthetic fixture/);
  assert.match(html, /Preview synthetic backup/);
  assert.match(html, /Check protected local backups/);
  assert.match(html, /isolated read-only quarantine/);
  assert.match(html, /disabled/);
  assert.doesNotMatch(html, /type="file"|Activate restore|Restore selected backup/);
});

test("summary shows quarantine metadata and explains why the fixture is not restored", () => {
  const result = syntheticPreviewResult();
  const html = renderToStaticMarkup(React.createElement(panelModule.RestorePreviewSummary, { result }));
  assert.match(html, /Quarantine preview only/);
  assert.match(html, /Built-in synthetic fixture/);
  assert.match(html, /Archive origin/);
  assert.match(html, /not authenticated/);
  assert.match(html, /not qualified/);
  assert.match(html, /payload\/synthetic-state\.bin/);
  assert.match(html, /archive origin is not authenticated/);
  assert.match(html, /deletion checkpoint and crash-safe product activation are not qualified/);
  assert.match(html, /No file was extracted or written, no database was opened, and activation is disabled/);
  assert.doesNotMatch(html, /BHG-F13-SYNTHETIC-RESTORE-PREVIEW-PAYLOAD-v1/);
  assert.doesNotMatch(html, /Restore now|Activate restore/);
});

test("the existing preview response renders missing participant evidence as blocked", async () => {
  const previousFetch = globalThis.fetch;
  const result = syntheticPreviewResult();
  globalThis.fetch = async () => jsonResponse(result);
  try {
    const response = await panelModule.requestSyntheticRestorePreview();
    const html = renderToStaticMarkup(React.createElement(panelModule.RestorePreviewSummary, { result: response }));
    assert.match(html, /Participant family restore assessment/);
    assert.match(html, /Blocked.*participant backup remains quarantined/);
    assert.match(html, /Participant reference<\/dt><dd>Unavailable/);
    assert.match(html, /Compartment reference<\/dt><dd>Unavailable/);
    assert.match(html, /Provenance fields<\/dt><dd>incomplete/);
    assert.match(html, /Deletion checkpoint<\/dt><dd>missing/);
    assert.match(html, /Activation<\/dt><dd>Disabled/);
    assert.match(html, /Deletion checkpoint<\/dt><dd>not qualified/);
    assert.doesNotMatch(html, /Restore now|Activate restore/);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("the preview renders only exact participant evidence supplied by its response", async () => {
  const previousFetch = globalThis.fetch;
  const participantDigest = "c".repeat(64);
  const itemDigest = "d".repeat(64);
  const sourceDigest = "e".repeat(64);
  const result = syntheticPreviewResult({
    participant_restore_candidate: {
      participant_id: "adult-synth-recipient-a",
      compartment_id: "fcomp-synth-recipient-a",
      revision: 12,
      backup_reference: "backup-synth-family-12",
      manifest_sha256: participantDigest,
      history_chain_reference: "history-synth-checkpoint-12",
      history_chain_status: "complete",
      items: [{
        item_reference: "fitem-synth-appointment-1",
        version: 3,
        content_sha256: itemDigest,
        source_reference: "source-synth-record-1",
        source_sha256: sourceDigest,
      }],
    },
    participant_restore_checkpoint: {
      participant_id: "adult-synth-recipient-a",
      compartment_id: "fcomp-synth-recipient-a",
      revision: 12,
      deletion_checkpoint_status: "current",
      deleted_item_references: [],
    },
  });
  globalThis.fetch = async () => jsonResponse(result);
  try {
    const response = await panelModule.requestSyntheticRestorePreview();
    const html = renderToStaticMarkup(React.createElement(panelModule.RestorePreviewSummary, { result: response }));
    assert.match(html, /Synthetic evidence fields complete.*candidate remains quarantined/);
    assert.match(html, /adult-synth-recipient-a/);
    assert.match(html, /fcomp-synth-recipient-a/);
    assert.match(html, /backup-synth-family-12/);
    assert.match(html, /Provenance fields<\/dt><dd>complete/);
    assert.match(html, /Source relationship<\/dt><dd>unverified/);
    assert.match(html, /source-synth-record-1/);
    assert.match(html, /relationship is unverified/);
    assert.match(html, /Deletion checkpoint<\/dt><dd>current/);
    assert.match(html, /Activation<\/dt><dd>Disabled/);
    assert.doesNotMatch(html, /Restore now|Activate restore/);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("component request posts only the synthetic confirmation and receives preview metadata", async () => {
  const previousFetch = globalThis.fetch;
  const calls = [];
  const result = syntheticPreviewResult();
  globalThis.fetch = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(result);
  };
  try {
    const preview = await panelModule.requestSyntheticRestorePreview();
    assert.deepEqual(preview, result);
    assert.equal(calls.length, 1);
    assert.equal(calls[0].path, "/api/v1/storage/restore-preview");
    assert.equal(calls[0].init.method, "POST");
    assert.equal(calls[0].init.credentials, "same-origin");
    assert.deepEqual(JSON.parse(calls[0].init.body), { synthetic_only_confirmed: true });
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("unauthorized preview request returns the API error", async () => {
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async () => jsonResponse({ error: "verify the BHG owner session before opening Passport data" }, 401);
  try {
    await assert.rejects(panelModule.requestSyntheticRestorePreview(), /verify the BHG owner session/);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("managed backup inventory and restore preview remain owner-scoped and synthetic-only", async () => {
  const previousFetch = globalThis.fetch;
  const calls = [];
  const backup = {
    id: "12121212121212121212121212121212",
    created_at: "2026-11-04T21:00:00Z",
    size_bytes: 4096,
    sha256: "a".repeat(64),
    engine_version: "SQLCipher 4.20.0",
  };
  const preview = {
    quarantine_id: backup.id,
    backup,
    quarantined_at: "2026-11-04T21:02:00Z",
    state: "quarantined",
    database_integrity: "verified-read-only",
    schema_version: 1,
    store_revision: 3,
    item_count: 2,
    deletion_checkpoint_status: "not-qualified",
    activation_allowed: false,
    restored: false,
    synthetic_only: true,
    blockers: ["synthetic candidate"],
  };
  globalThis.fetch = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return String(input) === "/api/v1/storage/managed-backups"
      ? jsonResponse({ synthetic_only: true, activation_allowed: false, backups: [backup] })
      : jsonResponse(preview);
  };
  try {
    assert.deepEqual(await panelModule.listManagedLocalBackups(), {
      synthetic_only: true,
      activation_allowed: false,
      backups: [backup],
    });
    assert.deepEqual(await panelModule.requestManagedLocalRestorePreview(backup.id), preview);
    assert.equal(calls.length, 2);
    assert.equal(calls[0].path, "/api/v1/storage/managed-backups");
    assert.equal(calls[0].init.method, "GET");
    assert.equal(calls[0].init.credentials, "same-origin");
    assert.equal(calls[0].init.cache, "no-store");
    assert.equal(calls[1].path, `/api/v1/storage/managed-backups/${backup.id}/restore-preview`);
    assert.equal(calls[1].init.method, "POST");
    assert.equal(calls[1].init.credentials, "same-origin");
    assert.equal(calls[1].init.cache, "no-store");
    assert.deepEqual(JSON.parse(calls[1].init.body), { confirm_synthetic_only: true });
    assert.equal(panelModule.isManagedLocalBackupMetadata(backup), true);
    assert.equal(panelModule.managedLocalRestorePreviewMatchesSelection(preview, backup), true);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("managed restore preview must match the exact selected inventory identity and complete quarantine evidence", () => {
  const backup = {
    id: "12121212121212121212121212121212",
    created_at: "2026-11-04T21:00:00Z",
    size_bytes: 4096,
    sha256: "a".repeat(64),
    engine_version: "SQLCipher 4.20.0",
  };
  const preview = {
    quarantine_id: backup.id,
    backup,
    quarantined_at: "2026-11-04T21:02:00Z",
    state: "quarantined",
    database_integrity: "verified-read-only",
    schema_version: 1,
    store_revision: 3,
    item_count: 2,
    deletion_checkpoint_status: "not-qualified",
    activation_allowed: false,
    restored: false,
    synthetic_only: true,
    blockers: ["synthetic candidate"],
  };
  assert.equal(panelModule.managedLocalRestorePreviewMatchesSelection(preview, backup), true);

  const mismatches = [
    { name: "different quarantine ID", response: { ...preview, quarantine_id: "34343434343434343434343434343434" } },
    { name: "different backup ID", response: { ...preview, backup: { ...backup, id: "34343434343434343434343434343434" } } },
    { name: "changed backup digest", response: { ...preview, backup: { ...backup, sha256: "b".repeat(64) } } },
    { name: "changed inventory timestamp", response: { ...preview, backup: { ...backup, created_at: "2026-11-04T21:01:00Z" } } },
    { name: "changed backup size", response: { ...preview, backup: { ...backup, size_bytes: 4097 } } },
    { name: "activation allowed", response: { ...preview, activation_allowed: true } },
    { name: "missing deletion checkpoint", response: { ...preview, deletion_checkpoint_status: undefined } },
    { name: "missing blockers", response: { ...preview, blockers: [] } },
  ];
  for (const testCase of mismatches) {
    assert.equal(panelModule.managedLocalRestorePreviewMatchesSelection(testCase.response, backup), false, testCase.name);
  }

  for (const malformed of [
    { ...backup, id: "../../outside.db" },
    { ...backup, created_at: "not-a-date" },
    { ...backup, size_bytes: -1 },
    { ...backup, sha256: "not-a-digest" },
    { ...backup, engine_version: " " },
  ]) {
    assert.equal(panelModule.isManagedLocalBackupMetadata(malformed), false);
  }
});

test("managed backup inventory is exact, metadata-only, unique, and bounded to the service candidate limit", () => {
  const makeBackup = (index) => ({
    id: index.toString(16).padStart(32, "0"),
    created_at: "2026-11-04T21:00:00Z",
    size_bytes: 4096,
    sha256: "a".repeat(64),
    engine_version: "SQLCipher 4.20.0",
  });
  const inventory = (backups, overrides = {}) => ({ synthetic_only: true, activation_allowed: false, backups, ...overrides });
  const maximum = Array.from({ length: panelModule.maxManagedLocalBackupInventoryEntries }, (_, index) => makeBackup(index + 1));

  assert.equal(panelModule.isManagedLocalBackupsResult(inventory(maximum)), true);
  assert.equal(panelModule.isManagedLocalBackupsResult(inventory([...maximum, makeBackup(33)])), false);
  assert.equal(panelModule.isManagedLocalBackupsResult(inventory([makeBackup(1), makeBackup(1)])), false);
  assert.equal(panelModule.isManagedLocalBackupsResult(inventory([{ ...makeBackup(1), source_excerpt: "synthetic private content" }])), false);
  assert.equal(panelModule.isManagedLocalBackupsResult(inventory([makeBackup(1)], { unexpected: "content" })), false);
  assert.equal(panelModule.isManagedLocalBackupsResult(inventory([makeBackup(1)], { synthetic_only: false })), false);
  assert.equal(panelModule.isManagedLocalBackupsResult(inventory([makeBackup(1)], { activation_allowed: true })), false);
});
