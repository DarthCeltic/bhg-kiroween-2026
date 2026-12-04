import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let preview;

before(async () => {
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent", server: { middlewareMode: true, ws: false } });
  preview = await vite.ssrLoadModule("/src/components/FamilyExactScopeReviewPreview.tsx");
});

after(async () => {
  await vite?.close();
});

const now = new Date("2099-11-07T12:00:00.000Z");

function scope(overrides = {}) {
  return {
    owner: { adultId: "adult-a", deviceId: "device-a", compartmentId: "comp-a" },
    recipient: { adultId: "adult-b", deviceId: "device-b", compartmentId: "comp-b" },
    item: {
      id: "item-a-source-1",
      ownerCompartmentId: "comp-a",
      version: 3,
      contentSha256: "a".repeat(64),
    },
    purpose: "Review one exact synthetic source item",
    operation: "read",
    fields: ["source.citation", "assertion.value"],
    expiresAt: "2099-11-07T12:30:00.000Z",
    ...overrides,
  };
}

function rendered(value) {
  return renderToStaticMarkup(React.createElement(preview.FamilyExactScopeReviewPreview, { scope: value, now }));
}

test("shows exact synthetic owner, recipient, item, version, purpose, field scope and expiry without granting access", () => {
  const html = rendered(scope());
  assert.match(html, /Scope fields are present for review/);
  assert.match(html, /adult-a/);
  assert.match(html, /device-a/);
  assert.match(html, /comp-a/);
  assert.match(html, /adult-b/);
  assert.match(html, /device-b/);
  assert.match(html, /comp-b/);
  assert.match(html, /item-a-source-1/);
  assert.match(html, /v3/);
  assert.match(html, /a{64}/);
  assert.match(html, /Review one exact synthetic source item/);
  assert.match(html, /source\.citation, assertion\.value/);
  assert.match(html, /2099-11-07T12:30:00\.000Z/);
  assert.match(html, /Identity, separate authentication, current authority, trusted time, compartment isolation, and storage readback are not verified here/);
  assert.match(html, /never displays the item body/);
  assert.match(html, /Grant duration policy is unresolved/);
  assert.match(html, /F22 \| SYNTHETIC CONTRACT PREVIEW/);
  assert.match(html, /v3 \| a{64}/);
  assert.doesNotMatch(html, /<button|<form|grant created|access granted|approved/i);
});

test("propose-change is only a previewed verb and still exposes no approval or write action", () => {
  const html = rendered(scope({ operation: "propose-change" }));
  assert.match(html, /Scope fields are present for review/);
  assert.match(html, /<dt>Allowed operation<\/dt><dd>propose-change<\/dd>/);
  assert.match(html, /No permission is established/);
  assert.doesNotMatch(html, /<button|<form|approve|write accepted/i);
});

test("blocks same-adult, same-device and owner-compartment mismatch scopes", () => {
  const sameAdult = rendered(scope({ recipient: { ...scope().recipient, adultId: "adult-a" } }));
  assert.match(sameAdult, /Review blocked/);
  assert.match(sameAdult, /owner and recipient must be distinct adults/);
  assert.doesNotMatch(sameAdult, /Scope fields are present for review/);

  const sameDevice = rendered(scope({ recipient: { ...scope().recipient, deviceId: "device-a" } }));
  assert.match(sameDevice, /owner and recipient device records must be distinct/);

  const wrongItemOwner = rendered(scope({ item: { ...scope().item, ownerCompartmentId: "comp-b" } }));
  assert.match(wrongItemOwner, /item owner compartment does not match the named data owner/);
});

test("blocks malformed item digest/version and wildcard or duplicate field scopes", () => {
  const malformedItem = rendered(scope({ item: { ...scope().item, version: 0, contentSha256: "not-a-digest" } }));
  assert.match(malformedItem, /positive exact item version is required/);
  assert.match(malformedItem, /content digest must be a lowercase 64-character SHA-256/);

  const wildcard = rendered(scope({ fields: ["*"] }));
  assert.match(wildcard, /unique, explicit field names/);

  const duplicate = rendered(scope({ fields: ["source.citation", "source.citation"] }));
  assert.match(duplicate, /unique, explicit field names/);
});

test("blocks missing purpose, unsupported operation, missing expiry and expiry at the preview clock", () => {
  const incomplete = rendered(scope({ purpose: "   ", operation: "export", expiresAt: "not-a-date" }));
  assert.match(incomplete, /specific purpose/);
  assert.match(incomplete, /Only an explicitly named read or propose-change operation/);
  assert.match(incomplete, /parseable expiry is required/);

  const expired = rendered(scope({ expiresAt: "2099-11-07T12:00:00.000Z" }));
  assert.match(expired, /not in the future according to this preview clock/);
  assert.match(expired, /trusted time, compartment isolation, and storage readback are not verified here/);
  assert.match(expired, /preview clock cannot establish trusted expiry/);
});

test("missing or malformed scope remains blocked and never reveals another item body", () => {
  const missing = rendered(null);
  assert.match(missing, /exact scope record is missing or malformed/);
  assert.match(missing, /Not supplied/);
  assert.doesNotMatch(missing, /<button|<form/);

  const malformedFields = rendered(scope({ fields: "source.citation" }));
  assert.match(malformedFields, /No valid fields supplied/);
  assert.match(malformedFields, /unique, explicit field names/);
  assert.doesNotMatch(malformedFields, /SYNTH-B-BRAVO/);
});
