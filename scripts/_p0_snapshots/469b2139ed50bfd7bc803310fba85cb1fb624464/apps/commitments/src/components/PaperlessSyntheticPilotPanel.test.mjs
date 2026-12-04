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
  panelModule = await vite.ssrLoadModule("/src/components/PaperlessSyntheticPilotPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function snapshot(overrides = {}) {
  return {
    connector: {
      id: "paperless-ngx-synthetic",
      display_name: "Synthetic Paperless-ngx fixture",
      state: "connected_synthetic",
      permission: "synthetic_fixture_only",
      session_only: true,
      credentials_loaded: false,
      cursor_available: false,
      accepted_event_count: 0,
      duplicate_event_count: 0,
    },
    checkpoint_persistence: "process-session-only",
    documents: [],
    imported_copies: [],
    approval_previews: [],
    copy_retention: "process_session_only",
    copy_disclosure: "Disconnect blocks future fixture reads but retains imported synthetic document copies in this BHG process session.",
    provider_contacted: false,
    provider_writes_enabled: false,
    ...overrides,
  };
}

function makePreview() {
  const sourceText = "[SYNTHETIC] Café technicians receive $17 per hour.\nThis is not a real document.\n";
  const source = new TextEncoder().encode(sourceText);
  const quote = "Café technicians receive $17 per hour.";
  const quoteBytes = new TextEncoder().encode(quote);
  let passageStartByte = -1;
  for (let index = 0; index <= source.length - quoteBytes.length; index += 1) {
    if (source.slice(index, index + quoteBytes.length).every((byte, offset) => byte === quoteBytes[offset])) {
      passageStartByte = index;
      break;
    }
  }
  assert.notEqual(passageStartByte, -1);
  return {
    document_id: "paperless-synthetic-cafe-policy",
    version_id: "v1",
    title: "Synthetic Café rate policy",
    source_sha256: "a".repeat(64),
    byte_length: source.length,
    source_text: sourceText,
    passage_start_byte: passageStartByte,
    passage_end_byte: passageStartByte + quoteBytes.length,
    passage_quote: quote,
    trust: "untrusted_synthetic_document",
  };
}

test("panel keeps the synthetic-only and retained-copy disclosure", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /fixed in-process Paperless-ngx-shaped fixture/);
  assert.match(html, /no OAuth, credentials, network access, real documents/);
  assert.match(html, /Disconnect blocks further fixture reads but retains those BHG copies/);
  assert.match(html, /Document text is untrusted evidence and never authorizes an action/);
  assert.match(html, /Connect synthetic fixture/);
  assert.match(html, /Change checks require an explicit/);
  assert.match(html, /they do not run an agent or send document text/);
  assert.doesNotMatch(html, /Send to Paperless|Delete Paperless document/);
});

test("review requires a separate owner confirmation before enabling synthetic import", () => {
  const preview = makePreview();
  const unconfirmed = renderToStaticMarkup(React.createElement(panelModule.PaperlessSelectionReview, {
    preview,
    confirmImport: false,
    busy: false,
    canImport: true,
    onConfirmationChange: () => {},
    onImport: () => {},
  }));
  assert.match(unconfirmed, /Exact passage to copy/);
  assert.match(unconfirmed, /I reviewed this exact synthetic source digest and passage/);
  assert.match(unconfirmed, /Import reviewed synthetic passage<\/button>/);
  assert.match(unconfirmed, /<button type="button" disabled="">Import reviewed synthetic passage/);

  const confirmed = renderToStaticMarkup(React.createElement(panelModule.PaperlessSelectionReview, {
    preview,
    confirmImport: true,
    busy: false,
    canImport: true,
    onConfirmationChange: () => {},
    onImport: () => {},
  }));
  assert.match(confirmed, /<button type="button">Import reviewed synthetic passage/);
});

test("connect sends only explicit synthetic fixture consent to the same-origin route", async () => {
  const previousFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ path: String(input), init });
    return jsonResponse(snapshot());
  };
  try {
    const result = await panelModule.connectPaperlessSynthetic();
    assert.equal(result.connector.state, "connected_synthetic");
    assert.equal(requests.length, 1);
    assert.equal(requests[0].path, "/api/v1/connectors/paperless-synthetic/connect");
    assert.equal(requests[0].init.method, "POST");
    assert.equal(requests[0].init.credentials, "same-origin");
    assert.deepEqual(JSON.parse(requests[0].init.body), { synthetic_only_confirmed: true });
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("preview verifies the exact UTF-8 passage bytes, including multibyte characters", async () => {
  const previousFetch = globalThis.fetch;
  const preview = makePreview();
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ path: String(input), init });
    return jsonResponse(preview);
  };
  try {
    const result = await panelModule.previewPaperlessSynthetic(preview.document_id, preview.version_id);
    assert.equal(result.passage_quote, "Café technicians receive $17 per hour.");
    assert.equal(requests[0].path, "/api/v1/connectors/paperless-synthetic/documents/paperless-synthetic-cafe-policy/versions/v1");
    assert.equal(requests[0].init.credentials, "same-origin");
    assert.equal(requests[0].init.method, undefined);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("preview rejects a response whose passage does not match the declared source bytes", async () => {
  const previousFetch = globalThis.fetch;
  const preview = makePreview();
  globalThis.fetch = async () => jsonResponse({ ...preview, passage_quote: "different synthetic passage" });
  try {
    await assert.rejects(panelModule.previewPaperlessSynthetic(preview.document_id, preview.version_id), /does not match its exact synthetic source bytes/);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("import sends only the exact reviewed digest and passage and verifies the returned receipt", async () => {
  const previousFetch = globalThis.fetch;
  const preview = makePreview();
  const receipt = {
    snapshot: snapshot(),
    copy: {
      document_id: preview.document_id,
      version_id: preview.version_id,
      source_sha256: preview.source_sha256,
      synthetic_only: true,
    },
    invalidated_approval_ids: [],
    duplicate: false,
  };
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ path: String(input), init });
    return jsonResponse(receipt);
  };
  try {
    const result = await panelModule.importPaperlessSyntheticSelection(preview);
    assert.equal(result.copy.document_id, preview.document_id);
    assert.equal(requests.length, 1);
    assert.equal(requests[0].path, "/api/v1/connectors/paperless-synthetic/imports");
    assert.equal(requests[0].init.method, "POST");
    assert.equal(requests[0].init.credentials, "same-origin");
    assert.deepEqual(JSON.parse(requests[0].init.body), {
      document_id: preview.document_id,
      version_id: preview.version_id,
      expected_source_sha256: preview.source_sha256,
      passage_start_byte: preview.passage_start_byte,
      passage_end_byte: preview.passage_end_byte,
      passage_quote: preview.passage_quote,
      confirm_synthetic_only: true,
    });
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("import fails closed on contradictory provider or receipt claims", async () => {
  const previousFetch = globalThis.fetch;
  const preview = makePreview();
  globalThis.fetch = async () => jsonResponse({
    snapshot: snapshot({ provider_contacted: true }),
    copy: { document_id: preview.document_id, version_id: preview.version_id, source_sha256: preview.source_sha256, synthetic_only: true },
    invalidated_approval_ids: [],
    duplicate: false,
  });
  try {
    await assert.rejects(panelModule.importPaperlessSyntheticSelection(preview), /valid synthetic-only Paperless session snapshot/);
    globalThis.fetch = async () => jsonResponse({
      snapshot: snapshot(),
      copy: { document_id: "other-document", version_id: preview.version_id, source_sha256: preview.source_sha256, synthetic_only: true },
      invalidated_approval_ids: [],
      duplicate: false,
    });
    await assert.rejects(panelModule.importPaperlessSyntheticSelection(preview), /does not match the reviewed synthetic source version/);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("disconnect uses a same-origin owner API and exposes retained copies", async () => {
  const previousFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ path: String(input), init });
    return jsonResponse(snapshot({
      connector: { ...snapshot().connector, state: "disconnected" },
      imported_copies: [{ document_id: "paperless-synthetic-cafe-policy", version_id: "v1", synthetic_only: true }],
    }));
  };
  try {
    const result = await panelModule.disconnectPaperlessSynthetic();
    assert.equal(result.connector.state, "disconnected");
    assert.equal(result.imported_copies.length, 1);
    assert.equal(requests[0].path, "/api/v1/connectors/paperless-synthetic/disconnect");
    assert.equal(requests[0].init.method, "POST");
    assert.equal(requests[0].init.credentials, "same-origin");
    assert.deepEqual(JSON.parse(requests[0].init.body), {});
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("change sync sends no document selection and accepts only a synthetic metadata receipt", async () => {
  const previousFetch = globalThis.fetch;
  const requests = [];
  const receipt = {
    connector: {
      ...snapshot().connector,
      permission: "granted_synthetic",
      cursor_available: true,
      accepted_event_count: 1,
    },
    mode: "metadata_only_source_change",
    checkpoint_persistence: "process-session-only",
    accepted: 1,
    duplicates: 0,
    events: [{
      event_id: `evt_${"1".repeat(32)}`,
      payload_sha256: "b".repeat(64),
      occurred_at: "2026-11-05T12:00:00Z",
      wake_count: 1,
      duplicate: false,
    }],
  };
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ path: String(input), init });
    return jsonResponse(receipt);
  };
  try {
    const result = await panelModule.syncPaperlessSyntheticChanges();
    assert.equal(result.accepted, 1);
    assert.equal(result.events[0].wake_count, 1);
    assert.equal(result.events[0].event_id, `evt_${"1".repeat(32)}`);
    assert.equal(requests.length, 1);
    assert.equal(requests[0].path, "/api/v1/connectors/paperless-synthetic/sync-changes");
    assert.equal(requests[0].init.method, "POST");
    assert.equal(requests[0].init.credentials, "same-origin");
    assert.deepEqual(JSON.parse(requests[0].init.body), {});
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("change receipt consumer shows exact reference metadata and marks duplicate replay without content", () => {
  const sourceText = "synthetic document body must not be present in wake receipts";
  const receipt = {
    connector: { ...snapshot().connector, cursor_available: true, accepted_event_count: 1 },
    mode: "metadata_only_source_change",
    checkpoint_persistence: "process-session-only",
    accepted: 0,
    duplicates: 1,
    events: [{
      event_id: `evt_${"2".repeat(32)}`,
      payload_sha256: "c".repeat(64),
      occurred_at: "2026-11-05T12:00:00Z",
      wake_count: 1,
      duplicate: true,
    }],
    source_text: sourceText,
  };
  const html = renderToStaticMarkup(React.createElement(panelModule.PaperlessChangeReceiptReview, { receipt }));
  assert.match(html, /Last successful synthetic change check/);
  assert.match(html, new RegExp(`evt_${"2".repeat(32)}`));
  assert.match(html, new RegExp("c".repeat(64)));
  assert.match(html, /2026-11-05T12:00:00Z/);
  assert.match(html, /Original scoped wake count: 1; replay created no second wake/);
  assert.match(html, /process-session-only; the cursor and replay receipts reset when BHG restarts/);
  assert.doesNotMatch(html, /synthetic document body must not be present/);
  assert.doesNotMatch(html, /passage_quote|source_text|document_title/);

  const unspecifiedHTML = renderToStaticMarkup(React.createElement(panelModule.PaperlessChangeReceiptReview, {
    receipt: { ...receipt, checkpoint_persistence: "unspecified" },
  }));
  assert.match(unspecifiedHTML, /persistence is unspecified; restart recovery is not qualified/);
  assert.doesNotMatch(unspecifiedHTML, /reset when BHG restarts/);
});

test("change sync rejects content-bearing event metadata and inconsistent replay counts", async () => {
  const previousFetch = globalThis.fetch;
  const event = {
    event_id: `evt_${"3".repeat(32)}`,
    payload_sha256: "d".repeat(64),
    occurred_at: "2026-11-05T12:00:00Z",
    wake_count: 1,
    duplicate: false,
    source_text: "synthetic document body must not be retained",
  };
  globalThis.fetch = async () => jsonResponse({
    connector: { ...snapshot().connector, cursor_available: true },
    mode: "metadata_only_source_change",
    checkpoint_persistence: "process-session-only",
    accepted: 1,
    duplicates: 0,
    events: [event],
  });
  try {
    await assert.rejects(panelModule.syncPaperlessSyntheticChanges(), /invalid synthetic document-change receipt/);
    globalThis.fetch = async () => jsonResponse({
      connector: { ...snapshot().connector, cursor_available: true },
      mode: "metadata_only_source_change",
      checkpoint_persistence: "process-session-only",
      accepted: 0,
      duplicates: 1,
      events: [{ ...event, source_text: undefined, duplicate: false }],
    });
    await assert.rejects(panelModule.syncPaperlessSyntheticChanges(), /invalid synthetic document-change receipt/);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("change sync fails closed if the server returns a non-session or credential-bearing receipt", async () => {
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async () => jsonResponse({
    connector: { ...snapshot().connector, credentials_loaded: true },
    mode: "metadata_only_source_change",
    checkpoint_persistence: "process-session-only",
    accepted: 1,
    duplicates: 0,
    events: [],
  });
  try {
    await assert.rejects(panelModule.syncPaperlessSyntheticChanges(), /invalid synthetic document-change receipt/);
  } finally {
    globalThis.fetch = previousFetch;
  }
});
