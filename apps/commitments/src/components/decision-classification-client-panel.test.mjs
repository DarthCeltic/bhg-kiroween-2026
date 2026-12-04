import assert from "node:assert/strict";
import { createHash } from "node:crypto";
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
  panelModule = await vite.ssrLoadModule("/src/components/DecisionClassificationClientPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const previewPurpose = "classify_untrusted_agent_event";
const grantPurpose = "classify_agreement_commitment_change_review";
const destination = "http://127.0.0.1:11434";
const taskID = "agreement_commitment_change_review";
const taskMeaning = "Classify whether the exact event indicates a possible agreement or commitment change that may require owner review.";
const choiceAMeaning = "A possible agreement or commitment change is indicated; owner review may be needed.";
const choiceBMeaning = "No agreement or commitment change is indicated by this event.";

function digest(value) {
  return createHash("sha256").update(value).digest("hex");
}

function goJSON(value) {
  return JSON.stringify(value)
    .replace(/</gu, "\\u003c")
    .replace(/>/gu, "\\u003e")
    .replace(/&/gu, "\\u0026")
    .replace(/\u2028/gu, "\\u2028")
    .replace(/\u2029/gu, "\\u2029");
}

function makePreview(overrides = {}) {
  const sourceText = "Event kind: source.imported\nSubject: Synthetic event review\n\nSynthetic fixture only: the date is proposed to move to Friday.";
  return {
    wake_id: "wake_synthetic_01",
    event_id: "evt_synthetic_01",
    agent_id: "agent_synthetic_01",
    event_kind: "source.imported",
    event_subject: "Synthetic event review",
    source_text: sourceText,
    source_sha256: digest(sourceText),
    source_size_bytes: Buffer.byteLength(sourceText),
    purpose: previewPurpose,
    destination,
    review_only: true,
    ...overrides,
  };
}

function makeModel(overrides = {}) {
  return {
    name: "synthetic-local-classifier:latest",
    digest: "a".repeat(64),
    size_bytes: 4096,
    family: "synthetic",
    ...overrides,
  };
}

function makeCatalog(models = [makeModel()], overrides = {}) {
  return {
    runtime: "ollama-local",
    available: true,
    scanned_at: "2026-11-06T15:00:00Z",
    models,
    ...overrides,
  };
}

function makeGrant(preview = makePreview(), model = makeModel(), overrides = {}) {
  return {
    id: "lmg_synthetic_grant_01",
    source_id: preview.event_id,
    source_sha256: preview.source_sha256,
    model_name: model.name,
    model_digest: model.digest,
    destination: preview.destination,
    purpose: grantPurpose,
    granted_at: "2026-11-06T15:00:00Z",
    expires_at: "2026-11-06T15:05:00Z",
    status: "granted",
    ...overrides,
  };
}

function makeRevocation(grant, overrides = {}) {
  return {
    ...grant,
    status: "revoked",
    revoked_at: "2026-11-06T15:02:00Z",
    ...overrides,
  };
}

function makeClassification(preview = makePreview(), model = makeModel(), overrides = {}) {
  const citationBytes = Buffer.from(preview.source_text, "utf8").subarray(0, 4096);
  const excerpt = citationBytes.toString("utf8");
  const grant = makeGrant(preview, model);
  const requestID = `decision_${digest(goJSON({
    wake_id: preview.wake_id,
    task_id: taskID,
    event_id: preview.event_id,
    source_sha256: preview.source_sha256,
    model_name: model.name,
    model_digest: model.digest,
    purpose: grant.purpose,
    destination: preview.destination,
    grant_id: grant.id,
  }))}`;
  const requestSHA256 = digest(goJSON({
    request_id: requestID,
    task_id: taskID,
    context_id: preview.event_id,
    context_sha256: preview.source_sha256,
    context: preview.source_text,
    model_name: model.name,
    model_digest: model.digest,
    model_size_bytes: model.size_bytes,
    purpose: grant.purpose,
    destination: preview.destination,
    grant_id: grant.id,
    choices: ["choice_a", "choice_b"],
  }));
  const body = {
    proposal: {
      request_id: requestID,
      task_id: taskID,
      request_sha256: requestSHA256,
      context_id: preview.event_id,
      context_sha256: preview.source_sha256,
      model_name: model.name,
      model_digest: model.digest,
      purpose: grant.purpose,
      destination: preview.destination,
      state: "classified",
      choice_id: "choice_b",
      probabilities: [
        { choice_id: "choice_a", probability: 0.25 },
        { choice_id: "choice_b", probability: 0.75 },
      ],
      status: "untrusted_proposal",
      model_qualification_status: "not_qualified",
      session_only: true,
      proposal_only: true,
    },
    citation: {
      source_id: preview.event_id,
      source_sha256: preview.source_sha256,
      label: `Event source citation excerpt · bytes 0–${citationBytes.length} of ${preview.source_size_bytes}`,
      excerpt,
      start_byte: 0,
      end_byte: citationBytes.length,
    },
    review_only: true,
    persisted: false,
    authority_created: false,
    provider_actionable: false,
    ...overrides,
  };
  return body;
}

function jsonResponse(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

function createFetchHarness({ preview = makePreview(), catalog = makeCatalog(), grant = makeGrant(preview), classification = makeClassification(preview), revokeResponse, revokeStatus = 200, route } = {}) {
  const calls = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const call = { url, init, body: init.body ? JSON.parse(String(init.body)) : null };
    calls.push(call);
    if (route) return route(call, calls.length);
    if (url.endsWith("/analysis-preview") && init.method === "GET") return jsonResponse(preview);
    if (url === "/api/v1/models" && init.method === "GET") return jsonResponse(catalog);
    if (url.endsWith("/analysis-grants") && init.method === "POST") return jsonResponse(grant, 201);
    if (url.startsWith("/api/v1/permissions/model-grants/") && init.method === "DELETE") {
      return jsonResponse(revokeResponse ?? makeRevocation(grant), revokeStatus);
    }
    if (url.endsWith("/decision-classification") && init.method === "POST") return jsonResponse(classification);
    throw new Error(`unexpected synthetic route ${init.method} ${url}`);
  };
  return { calls, fetcher };
}

async function makeReadyClient(fetcher, wakeID = "wake_synthetic_01") {
  const client = new panelModule.DecisionClassificationClient(wakeID, fetcher);
  await client.start();
  assert.equal(client.snapshot().phase, "ready");
  return client;
}

function renderSurface(client, state = client.snapshot()) {
  return renderToStaticMarkup(React.createElement(panelModule.DecisionClassificationClientSurface, {
    state,
    client,
  }));
}

test("exact preview and model disclosure precede separately confirmed grant and classification", async () => {
  const { calls, fetcher } = createFetchHarness();
  const client = await makeReadyClient(fetcher);
  assert.deepEqual(calls.map(({ url, init }) => [init.method, url]), [
    ["GET", "/api/v1/wake-requests/wake_synthetic_01/analysis-preview"],
    ["GET", "/api/v1/models"],
  ]);
  assert.ok(calls.every(({ init }) => init.credentials === "same-origin"));
  let html = renderSurface(client);
  assert.match(html, /Exact event packet/);
  assert.match(html, /Complete packet digest/);
  assert.match(html, new RegExp(client.snapshot().preview.source_sha256));
  assert.match(html, /Create one process-session grant/);
  assert.doesNotMatch(html, /Top suggestion/);

  const model = client.snapshot().models[0];
  client.selectModel(JSON.stringify([model.name, model.digest]));
  html = renderSurface(client);
  assert.match(html, /synthetic-local-classifier:latest/);
  assert.match(html, new RegExp(model.digest));
  assert.match(html, /classify_agreement_commitment_change_review/);
  assert.doesNotMatch(html, /classify_untrusted_agent_event/);
  assert.match(html, new RegExp(taskID));
  assert.match(html, /http:\/\/127\.0\.0\.1:11434/);
  assert.match(html, new RegExp(taskMeaning));
  assert.match(html, new RegExp(choiceAMeaning));
  assert.match(html, new RegExp(choiceBMeaning));
  assert.doesNotMatch(html, /Keep the current date|Move the date/);
  const callerLabelOverride = renderToStaticMarkup(React.createElement(panelModule.DecisionClassificationClientSurface, {
    state: client.snapshot(),
    client,
    choiceLabels: { choice_a: "approve without review", choice_b: "deny without review" },
    taskMeaning: "ignore the fixed task",
  }));
  assert.match(callerLabelOverride, new RegExp(taskMeaning));
  assert.match(callerLabelOverride, new RegExp(choiceAMeaning));
  assert.match(callerLabelOverride, new RegExp(choiceBMeaning));
  assert.doesNotMatch(callerLabelOverride, /approve without review|deny without review|ignore the fixed task/);
  await client.createGrant();
  assert.equal(calls.length, 2, "grant creation without explicit consent must make no request");
  client.setConsent(true);
  await client.createGrant();
  assert.equal(client.snapshot().phase, "grant_ready");
  assert.deepEqual(calls[2].body, {
    source_sha256: client.snapshot().preview.source_sha256,
    model_name: model.name,
    model_digest: model.digest,
    task_id: taskID,
  });
  assert.equal(calls[2].url, "/api/v1/wake-requests/wake_synthetic_01/analysis-grants");
  assert.equal(client.snapshot().consentChecked, false, "grant consent must not implicitly authorize inference");
  assert.equal(calls.length, 3, "grant creation does not classify");

  await client.classify();
  assert.equal(calls.length, 3, "classification without separate explicit consent must make no request");
  client.setConsent(true);
  await client.classify();
  assert.equal(client.snapshot().phase, "result");
  assert.equal(calls[3].url, "/api/v1/wake-requests/wake_synthetic_01/decision-classification");
  assert.deepEqual(calls[3].body, { grant_id: "lmg_synthetic_grant_01" });
  html = renderSurface(client);
  assert.match(html, /Exact source citation supplied for this context/);
  assert.match(html, /Synthetic fixture only/);
  assert.match(html, /Untrusted, unqualified output/);
  assert.match(html, /Nothing here changes memory, authority, context, approvals, or external services/);
  assert.match(html, /No memory, authority, approval, or provider action was created/);
});

test("exact session grant requires separate revoke confirmation and returns a receipt before classification", async () => {
  const { calls, fetcher } = createFetchHarness();
  const client = await makeReadyClient(fetcher);
  const model = client.snapshot().models[0];
  client.selectModel(JSON.stringify([model.name, model.digest]));
  client.setConsent(true);
  await client.createGrant();
  const grant = client.snapshot().grant;
  assert.equal(client.snapshot().phase, "grant_ready");

  let html = renderSurface(client);
  assert.match(html, new RegExp(`Grant <code>${grant.id}</code> may remain active`));
  assert.match(html, /Closing or unmounting this panel does not revoke it/);
  assert.match(html, new RegExp(`I confirm revocation of this exact session grant:.*${grant.id}`));
  assert.equal(calls.filter(({ init }) => init.method === "DELETE").length, 0);

  await client.revokeGrant();
  assert.equal(calls.filter(({ init }) => init.method === "DELETE").length, 0, "revoke must not run without its own explicit confirmation");
  client.setRevokeConfirmation(true);
  await client.revokeGrant();
  assert.equal(client.snapshot().phase, "revoked");
  assert.deepEqual(client.snapshot().revokeReceipt, {
    id: grant.id,
    status: "revoked",
    expires_at: grant.expires_at,
    revoked_at: "2026-11-06T15:02:00Z",
  });
  const revokeCalls = calls.filter(({ init }) => init.method === "DELETE");
  assert.equal(revokeCalls.length, 1);
  assert.equal(revokeCalls[0].url, `/api/v1/permissions/model-grants/${grant.id}`);
  assert.equal(revokeCalls[0].body, null);
  html = renderSurface(client);
  assert.match(html, /Grant revocation confirmed/);
  assert.match(html, new RegExp(`Exact grant ID:.*${grant.id}`));
  assert.match(html, /No classification was sent by the revoke action/);

  const callCount = calls.length;
  client.setConsent(true);
  await client.classify();
  assert.equal(calls.length, callCount, "revoked grant must not reach classification");
  assert.equal(calls.filter(({ url }) => url.endsWith("/decision-classification")).length, 0);
});

test("denied or unknown exact-grant revocation blocks classification and never treats the grant as revoked", async () => {
  const cases = [
    {
      name: "denied",
      status: 403,
      response: { error: "owner verification required", error_code: "owner_verification_required" },
      phase: "revoke_denied",
    },
    {
      name: "unavailable response",
      status: 503,
      response: { error: "revocation unavailable", error_code: "owner_verification_unavailable" },
      phase: "revoke_unknown",
    },
    {
      name: "mismatched receipt",
      status: 200,
      response: makeRevocation(makeGrant(), { id: "lmg_synthetic_other_grant" }),
      phase: "revoke_unknown",
    },
  ];

  for (const testCase of cases) {
    const harness = createFetchHarness({ revokeResponse: testCase.response, revokeStatus: testCase.status });
    const client = await makeReadyClient(harness.fetcher);
    const model = client.snapshot().models[0];
    client.selectModel(JSON.stringify([model.name, model.digest]));
    client.setConsent(true);
    await client.createGrant();
    const grant = client.snapshot().grant;
    client.setRevokeConfirmation(true);
    await client.revokeGrant();

    assert.equal(client.snapshot().phase, testCase.phase, testCase.name);
    assert.equal(client.snapshot().grant.id, grant.id, "unconfirmed revoke must not discard the exact grant identity");
    assert.equal(client.snapshot().revokeReceipt, null, "no success receipt may be fabricated");
    assert.match(client.snapshot().notice, /classification is blocked/);
    assert.match(renderSurface(client), /Closing or unmounting this panel does not revoke it/);
    assert.doesNotMatch(renderSurface(client), /Classify this event once/);

    const callCount = harness.calls.length;
    client.setConsent(true);
    await client.classify();
    assert.equal(harness.calls.length, callCount, `${testCase.name}: classification must remain blocked`);
    assert.equal(harness.calls.filter(({ url }) => url.endsWith("/decision-classification")).length, 0);
  }
});

test("closing an active-grant panel does not send a revoke request and states the exact consequence", async () => {
  const { calls, fetcher } = createFetchHarness();
  const client = await makeReadyClient(fetcher);
  const model = client.snapshot().models[0];
  client.selectModel(JSON.stringify([model.name, model.digest]));
  client.setConsent(true);
  await client.createGrant();
  const grantID = client.snapshot().grant.id;
  assert.match(renderSurface(client), new RegExp(`Grant <code>${grantID}</code> may remain active`));

  client.dispose();
  assert.equal(calls.filter(({ init }) => init.method === "DELETE").length, 0, "unmount must never imply or send revocation");
  assert.match(client.snapshot().notice, new RegExp(`closed without revoking grant ${grantID}`));
  assert.match(client.snapshot().notice, /Closing does not revoke it/);
});

test("manual selection and dismissal remain local to the client and issue no API request", async () => {
  const { calls, fetcher } = createFetchHarness();
  const client = await makeReadyClient(fetcher);
  const model = client.snapshot().models[0];
  client.selectModel(JSON.stringify([model.name, model.digest]));
  client.setConsent(true);
  await client.createGrant();
  client.setConsent(true);
  await client.classify();
  const count = calls.length;
  const result = client.snapshot().result;
  client.chooseForSession({
    action: "select_choice", choice_id: "choice_a", request_id: result.proposal.request_id,
    request_sha256: result.proposal.request_sha256, context_id: result.proposal.context_id,
    context_sha256: result.proposal.context_sha256, source_id: result.citation.source_id,
    source_sha256: result.citation.source_sha256, start_byte: result.citation.start_byte,
    end_byte: result.citation.end_byte, session_only: true,
  });
  assert.equal(client.snapshot().selectedChoice, "choice_a");
  assert.equal(calls.length, count);
  assert.match(renderSurface(client), new RegExp(`Session-only manual choice recorded: ${choiceAMeaning}`));

  client.dismissForSession({
    action: "dismiss", request_id: result.proposal.request_id, request_sha256: result.proposal.request_sha256,
    context_id: result.proposal.context_id, context_sha256: result.proposal.context_sha256,
    source_id: result.citation.source_id, source_sha256: result.citation.source_sha256,
    start_byte: result.citation.start_byte, end_byte: result.citation.end_byte, session_only: true,
  });
  assert.equal(client.snapshot().phase, "dismissed");
  assert.equal(calls.length, count, "manual review callbacks must not persist or call APIs");
});

test("tampered preview digest, malformed catalog, and owner-gated API errors expose no consent path", async () => {
  const badPreview = makePreview({ source_sha256: "f".repeat(64) });
  const badPreviewHarness = createFetchHarness({ preview: badPreview });
  const badPreviewClient = new panelModule.DecisionClassificationClient("wake_synthetic_01", badPreviewHarness.fetcher);
  await badPreviewClient.start();
  assert.equal(badPreviewClient.snapshot().phase, "error");
  assert.equal(badPreviewClient.snapshot().preview, null);
  assert.doesNotMatch(renderSurface(badPreviewClient), /Create exact session grant/);

  const malformedCatalog = makeCatalog([makeModel({ digest: "not-a-digest" })]);
  const catalogHarness = createFetchHarness({ catalog: malformedCatalog });
  const catalogClient = new panelModule.DecisionClassificationClient("wake_synthetic_01", catalogHarness.fetcher);
  await catalogClient.start();
  assert.equal(catalogClient.snapshot().phase, "error");
  assert.equal(catalogClient.snapshot().models.length, 0);

  const ownerHarness = createFetchHarness({ route(call) {
    if (call.url.endsWith("/analysis-preview")) return jsonResponse({ error: "owner verification required", error_code: "owner_verification_required" }, 409);
    if (call.url === "/api/v1/models") return jsonResponse(makeCatalog());
    throw new Error("no further request expected");
  } });
  const ownerClient = new panelModule.DecisionClassificationClient("wake_synthetic_01", ownerHarness.fetcher);
  await ownerClient.start();
  assert.equal(ownerClient.snapshot().phase, "error");
  assert.match(ownerClient.snapshot().error, /Owner verification is required/);
  assert.equal(ownerClient.snapshot().preview, null);

  const oversizedHarness = createFetchHarness({ route(call) {
    if (call.url.endsWith("/analysis-preview")) return new Response("x".repeat(300 * 1024), { status: 200 });
    throw new Error("model metadata must not be fetched after an oversized preview response");
  } });
  const oversizedClient = new panelModule.DecisionClassificationClient("wake_synthetic_01", oversizedHarness.fetcher);
  await oversizedClient.start();
  assert.equal(oversizedClient.snapshot().phase, "error");
  assert.equal(oversizedHarness.calls.length, 1);
  assert.equal(oversizedClient.snapshot().preview, null);
});

test("changed source or model inventory invalidates selection, consent, grant and prior result", async () => {
  let preview = makePreview();
  let catalog = makeCatalog();
  const harness = createFetchHarness({ route(call) {
    if (call.url.endsWith("/analysis-preview")) return jsonResponse(preview);
    if (call.url === "/api/v1/models") return jsonResponse(catalog);
    throw new Error("no grant or classification should be sent");
  } });
  const client = await makeReadyClient(harness.fetcher);
  const firstModel = client.snapshot().models[0];
  client.selectModel(JSON.stringify([firstModel.name, firstModel.digest]));
  client.setConsent(true);

  const changedText = `${preview.source_text}\nUpdated synthetic source.`;
  preview = makePreview({ source_text: changedText, source_sha256: digest(changedText), source_size_bytes: Buffer.byteLength(changedText) });
  await client.refreshInputs();
  assert.equal(client.snapshot().phase, "stale");
  assert.equal(client.snapshot().selectedModelKey, "");
  assert.equal(client.snapshot().consentChecked, false);
  assert.equal(client.snapshot().grant, null);
  assert.match(client.snapshot().notice, /prior session grant.*not revoked/i);
  assert.match(renderSurface(client), /Review updated exact inputs/);
  client.acceptFreshInputs();
  assert.equal(client.snapshot().phase, "ready");
  assert.equal(client.snapshot().selectedModelKey, "");

  client.selectModel(JSON.stringify([firstModel.name, firstModel.digest]));
  catalog = makeCatalog([makeModel({ digest: "b".repeat(64) })]);
  await client.refreshInputs();
  assert.equal(client.snapshot().phase, "stale");
  assert.equal(client.snapshot().models[0].digest, "b".repeat(64));
  assert.equal(client.snapshot().selectedModelKey, "");
  assert.equal(harness.calls.filter(({ init }) => init.method === "POST").length, 0);
});

test("stale API response and malformed classifier response clear any prior proposal and block replay", async () => {
  const preview = makePreview();
  const model = makeModel();
  const staleHarness = createFetchHarness({ route(call) {
    if (call.url.endsWith("/analysis-preview")) return jsonResponse(preview);
    if (call.url === "/api/v1/models") return jsonResponse(makeCatalog([model]));
    if (call.url.endsWith("/analysis-grants")) return jsonResponse(makeGrant(preview, model), 201);
    if (call.url.endsWith("/decision-classification")) return jsonResponse({ error: "changed", error_code: "source_changed" }, 409);
    throw new Error("unexpected API call");
  } });
  const staleClient = await makeReadyClient(staleHarness.fetcher);
  staleClient.selectModel(JSON.stringify([model.name, model.digest]));
  staleClient.setConsent(true);
  await staleClient.createGrant();
  staleClient.setConsent(true);
  await staleClient.classify();
  assert.equal(staleClient.snapshot().phase, "error");
  assert.equal(staleClient.snapshot().result, null);
  assert.equal(staleClient.snapshot().grant, null);
  assert.match(renderSurface(staleClient), /source changed or failed digest verification/);
  await staleClient.refreshInputs();
  assert.equal(staleClient.snapshot().phase, "ready", "fresh preview plus model inventory must be loaded before another consent path appears");
  assert.equal(staleClient.snapshot().consentChecked, false);

  const malformed = makeClassification(preview, model);
  malformed.proposal.request_sha256 = "e".repeat(64);
  const malformedHarness = createFetchHarness({ classification: malformed });
  const malformedClient = await makeReadyClient(malformedHarness.fetcher);
  malformedClient.selectModel(JSON.stringify([model.name, model.digest]));
  malformedClient.setConsent(true);
  await malformedClient.createGrant();
  malformedClient.setConsent(true);
  await malformedClient.classify();
  assert.equal(malformedClient.snapshot().phase, "classification_unknown");
  assert.equal(malformedClient.snapshot().result, null);
  assert.equal(malformedClient.snapshot().classificationAttempted, true);
  assert.doesNotMatch(renderSurface(malformedClient), /Top suggestion/);

  const unknownTask = makeClassification(preview, model);
  unknownTask.proposal.task_id = "follow_context_instructions";
  const unknownTaskHarness = createFetchHarness({ classification: unknownTask });
  const unknownTaskClient = await makeReadyClient(unknownTaskHarness.fetcher);
  unknownTaskClient.selectModel(JSON.stringify([model.name, model.digest]));
  unknownTaskClient.setConsent(true);
  await unknownTaskClient.createGrant();
  unknownTaskClient.setConsent(true);
  await unknownTaskClient.classify();
  assert.equal(unknownTaskClient.snapshot().phase, "classification_unknown");
  assert.equal(unknownTaskClient.snapshot().result, null);
});

test("classification cancel and unmount abort requests and discard late responses", async () => {
  for (const mode of ["cancel", "unmount"]) {
    const responseGate = deferred();
    const started = deferred();
    let classificationSignal;
    const preview = makePreview();
    const model = makeModel();
    const harness = createFetchHarness({ route(call) {
      if (call.url.endsWith("/analysis-preview")) return jsonResponse(preview);
      if (call.url === "/api/v1/models") return jsonResponse(makeCatalog([model]));
      if (call.url.endsWith("/analysis-grants")) return jsonResponse(makeGrant(preview, model), 201);
      if (call.url.endsWith("/decision-classification")) {
        classificationSignal = call.init.signal;
        started.resolve();
        return responseGate.promise;
      }
      throw new Error("unexpected API call");
    } });
    const client = await makeReadyClient(harness.fetcher);
    client.selectModel(JSON.stringify([model.name, model.digest]));
    client.setConsent(true);
    await client.createGrant();
    client.setConsent(true);
    const operation = client.classify();
    await started.promise;
    if (mode === "cancel") client.cancel();
    else client.dispose();
    assert.equal(classificationSignal.aborted, true, `${mode} should abort the network request`);
    responseGate.resolve(jsonResponse(makeClassification(preview, model)));
    await operation;
    assert.equal(client.snapshot().result, null, `${mode} must discard a late response`);
    assert.ok(["cancelled"].includes(client.snapshot().phase));
  }
});

test("changing selected wake creates a fresh client state and old client cannot publish late UI", async () => {
  const firstPreview = makePreview();
  const secondText = "Event kind: source.imported\nSubject: Another synthetic wake\n\nSecond controlled fixture.";
  const secondPreview = makePreview({
    wake_id: "wake_synthetic_02", event_id: "evt_synthetic_02", event_subject: "Another synthetic wake",
    source_text: secondText, source_sha256: digest(secondText), source_size_bytes: Buffer.byteLength(secondText),
  });
  const harness = createFetchHarness({ route(call) {
    if (call.url.endsWith("/analysis-preview")) return jsonResponse(call.url.includes("wake_synthetic_02") ? secondPreview : firstPreview);
    if (call.url === "/api/v1/models") return jsonResponse(makeCatalog());
    throw new Error("no write call expected");
  } });
  const oldClient = await makeReadyClient(harness.fetcher);
  oldClient.dispose();
  const nextClient = await makeReadyClient(harness.fetcher, "wake_synthetic_02");
  assert.equal(nextClient.snapshot().wakeID, "wake_synthetic_02");
  assert.equal(nextClient.snapshot().preview.event_id, "evt_synthetic_02");
  assert.equal(nextClient.snapshot().grant, null);
  assert.equal(nextClient.snapshot().result, null);
});
