import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panel;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panel = await vite.ssrLoadModule("/src/components/FamilySharingHouseholdExitPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function impact(overrides = {}) {
  return {
    adult_id: "adult-synth-owner-a",
    compartment_id: "fcomp_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
    revision: 19,
    pending_invitations: 2,
    active_grants: 1,
    expired_grants_closed: 1,
    active_devices: 2,
    live_device_actions: 1,
    expired_device_actions: 1,
    completed_device_actions: 1,
    private_items_preserved: 3,
    recipient_copies: "recipient_copies_may_remain_outside_bhg_control",
    deletion_status: "no_copy_deletion_performed",
    secure_erasure_status: "not_claimed",
    ...overrides,
  };
}

function receipt(reviewed = impact(), overrides = {}) {
  return {
    adult_id: reviewed.adult_id,
    compartment_id: reviewed.compartment_id,
    state: "exited",
    reviewed_revision: reviewed.revision,
    revision: reviewed.revision + 7,
    exited_at: "2026-11-06T17:30:00Z",
    pending_invitations_cancelled: reviewed.pending_invitations,
    active_grants_revoked: reviewed.active_grants,
    expired_grants_closed: reviewed.expired_grants_closed,
    devices_revoked: reviewed.active_devices,
    device_actions_revoked: reviewed.live_device_actions,
    expired_device_actions: reviewed.expired_device_actions,
    completed_device_actions_retained: reviewed.completed_device_actions,
    private_items_preserved: reviewed.private_items_preserved,
    recipient_copies: reviewed.recipient_copies,
    deletion_status: reviewed.deletion_status,
    secure_erasure_status: reviewed.secure_erasure_status,
    ...overrides,
  };
}

test("exit preview displays exact counts and discloses retained copies without deletion claims", () => {
  const assessed = panel.assessFamilySharingHouseholdExit(impact());
  assert.equal(assessed.state, "reviewable");
  assert.equal(assessed.impact.adult_id, "adult-synth-owner-a");
  assert.equal(assessed.impact.compartment_id, "fcomp_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa");
  assert.ok(assessed.reviewKey);

  const html = renderToStaticMarkup(React.createElement(panel.FamilySharingHouseholdExitImpactCard, {
    assessment: assessed,
    confirmed: false,
    busy: false,
    onConfirm() {},
    onExit() {},
  }));
  assert.match(html, /adult-synth-owner-a/);
  assert.match(html, /Private compartment/);
  assert.match(html, /Pending invitations to cancel/);
  assert.match(html, /2<\/dd>/);
  assert.match(html, /Active grants to revoke/);
  assert.match(html, /Active synthetic devices to revoke/);
  assert.match(html, /Live device actions to revoke/);
  assert.match(html, /Private items preserved/);
  assert.match(html, /Recipient-side copies may remain/);
  assert.match(html, /No copy deletion is performed/);
  assert.match(html, /Secure erasure is not claimed/);
  assert.match(html, /custody, guardian, or child-account policy/);
  assert.match(html, /Confirm this adult&#x27;s exit/);
  assert.match(html, /<button type="button" disabled="">Confirm this adult&#x27;s exit<\/button>/);
  assert.doesNotMatch(html, /Automatically exit|Securely erase|Delete recipient copies/);
});

test("malformed, missing, or stale impact never becomes a current review", () => {
  for (const candidate of [
    null,
    impact({ revision: 0 }),
    impact({ adult_id: "adult-real-person" }),
    impact({ live_device_actions: undefined }),
    impact({ secure_erasure_status: "verified" }),
    impact({ private_items_preserved: 101 }),
  ]) {
    const assessed = panel.assessFamilySharingHouseholdExit(candidate);
    assert.equal(assessed.state, "blocked");
    assert.equal(assessed.reviewKey, null);
    assert.equal(assessed.impact, null);
    const html = renderToStaticMarkup(React.createElement(panel.FamilySharingHouseholdExitImpactCard, {
      assessment: assessed,
      confirmed: true,
      busy: false,
      onConfirm() {},
      onExit() {},
    }));
    assert.match(html, /Household exit is blocked/);
    assert.doesNotMatch(html, /Confirm this adult&#x27;s exit/);
  }
});

test("unconfirmed exit makes no request; exact confirmed exit sends reviewed revision and verifies readback", async () => {
  const current = impact();
  const assessed = panel.assessFamilySharingHouseholdExit(current);
  const calls = [];
  const expectedReceipt = receipt(current);
  const client = {
    async exit(request) {
      calls.push(["exit", request]);
      return expectedReceipt;
    },
    async readReceipt() {
      calls.push(["read-receipt"]);
      return expectedReceipt;
    },
    async readImpact() {
      calls.push(["read-impact"]);
      return current;
    },
  };

  assert.equal(await panel.confirmFamilySharingHouseholdExit(client, assessed, false), null);
  assert.deepEqual(calls, [], "unchecked confirmation cannot call the service");
  const confirmed = await panel.confirmFamilySharingHouseholdExit(client, assessed, true);
  assert.deepEqual(confirmed, expectedReceipt);
  assert.deepEqual(calls, [
    ["exit", { reviewed_revision: 19, confirmed: true }],
    ["read-receipt"],
  ]);
});

test("stale or changed receipt response remains unverified and cannot report success", async () => {
  const current = impact();
  const assessed = panel.assessFamilySharingHouseholdExit(current);
  const base = receipt(current);
  const cases = [
    { name: "stale revision", response: receipt(current, { reviewed_revision: current.revision - 1 }) },
    { name: "different compartment", response: receipt(current, { compartment_id: "fcomp_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" }) },
    { name: "copy deleted claim", response: receipt(current, { deletion_status: "copies_deleted" }) },
    { name: "missing receipt readback", readback: null },
    { name: "different persisted receipt", readback: receipt(current, { devices_revoked: 1 }) },
  ];
  for (const testCase of cases) {
    const client = {
      async exit() { return testCase.response ?? base; },
      async readReceipt() { return testCase.readback === undefined ? base : testCase.readback; },
      async readImpact() { return current; },
    };
    await assert.rejects(panel.confirmFamilySharingHouseholdExit(client, assessed, true), /unverified/);
  }
});

test("mounted panel is read-only until explicit client action and derives adult from client context", () => {
  const calls = [];
  const client = {
    async readImpact() { calls.push("impact"); return impact(); },
    async readReceipt() { calls.push("receipt"); return null; },
    async exit(request) { calls.push(request); return receipt(); },
  };
  const html = renderToStaticMarkup(React.createElement(panel.FamilySharingHouseholdExitPanel, { client }));
  assert.match(html, /Synthetic household controls/);
  assert.match(html, /Loading the current household state/);
  assert.doesNotMatch(html, /Confirm this adult&#x27;s exit/);
  assert.deepEqual(calls, [], "mounting does not load or execute an exit in server render");
});
