import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let createFamilySharingHouseholdExitClient;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  ({ createFamilySharingHouseholdExitClient } = await vite.ssrLoadModule("/src/components/family-sharing-household-exit-client.ts"));
});

after(async () => { await vite?.close(); });

const impact = {
  adult_id: "adult-synth-owner-a",
  compartment_id: "fcomp_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  revision: 19,
  pending_invitations: 2,
  active_grants: 1,
  expired_grants_closed: 0,
  active_devices: 2,
  live_device_actions: 1,
  expired_device_actions: 0,
  completed_device_actions: 0,
  private_items_preserved: 3,
  recipient_copies: "recipient_copies_may_remain_outside_bhg_control",
  deletion_status: "no_copy_deletion_performed",
  secure_erasure_status: "not_claimed",
};

const receipt = {
  adult_id: impact.adult_id,
  compartment_id: impact.compartment_id,
  state: "exited",
  reviewed_revision: impact.revision,
  revision: 23,
  exited_at: "2026-11-06T09:00:00Z",
  pending_invitations_cancelled: impact.pending_invitations,
  active_grants_revoked: impact.active_grants,
  expired_grants_closed: impact.expired_grants_closed,
  devices_revoked: impact.active_devices,
  device_actions_revoked: impact.live_device_actions,
  expired_device_actions: impact.expired_device_actions,
  completed_device_actions_retained: impact.completed_device_actions,
  private_items_preserved: impact.private_items_preserved,
  recipient_copies: impact.recipient_copies,
  deletion_status: impact.deletion_status,
  secure_erasure_status: impact.secure_erasure_status,
};

function reply(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

test("impact and receipt use exact same-origin, no-store owner endpoints", async () => {
  const calls = [];
  const client = createFamilySharingHouseholdExitClient(async (url, options) => {
    calls.push({ url: String(url), options });
    if (String(url).endsWith("/impact")) return reply({ contract_version: "bhg.family-sharing.household-exit.v1", impact });
    return reply({ contract_version: "bhg.family-sharing.household-exit.v1", receipt: null });
  });

  assert.deepEqual(await client.readImpact(), impact);
  assert.equal(await client.readReceipt(), null);
  assert.equal(calls.length, 2);
  for (const call of calls) {
    assert.equal(call.options.method, "GET");
    assert.equal(call.options.credentials, "same-origin");
    assert.equal(call.options.cache, "no-store");
    assert.deepEqual(call.options.headers, { Accept: "application/json" });
    assert.equal(call.options.body, undefined);
  }
  assert.equal(calls[0].url, "/api/v1/family-sharing/v1/household-exit/impact");
  assert.equal(calls[1].url, "/api/v1/family-sharing/v1/household-exit/receipt");
});

test("exit posts only the reviewed revision and exact confirmation, then returns receipt readback input", async () => {
  const calls = [];
  const client = createFamilySharingHouseholdExitClient(async (url, options) => {
    calls.push({ url: String(url), options });
    return reply({ contract_version: "bhg.family-sharing.household-exit.v1", receipt });
  });

  assert.deepEqual(await client.exit({ reviewed_revision: 19, confirmed: true }), receipt);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].url, "/api/v1/family-sharing/v1/household-exit");
  assert.equal(calls[0].options.method, "POST");
  assert.equal(calls[0].options.credentials, "same-origin");
  assert.equal(calls[0].options.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].options.body), {
    contract_version: "bhg.family-sharing.household-exit.v1",
    reviewed_revision: 19,
    confirm_exact_exit: true,
  });
  assert.equal("adult_id" in JSON.parse(calls[0].options.body), false);
});

test("invalid revision, unknown contract, HTTP failure, and missing receipt never fall back or retry", async () => {
  let calls = 0;
  const noRequest = createFamilySharingHouseholdExitClient(async () => {
    calls += 1;
    return reply({});
  });
  await assert.rejects(noRequest.exit({ reviewed_revision: 0, confirmed: true }), /exact current household-exit revision/);
  assert.equal(calls, 0);

  const wrongContract = createFamilySharingHouseholdExitClient(async () => reply({ contract_version: "bhg.family-sharing.v1", impact }));
  await assert.rejects(wrongContract.readImpact(), /unrecognized response/);

  const failed = createFamilySharingHouseholdExitClient(async () => reply({ error: "synthetic owner boundary locked" }, 409));
  await assert.rejects(failed.readImpact(), /HTTP 409.*no local or session fallback/);

  const missingReceipt = createFamilySharingHouseholdExitClient(async () => reply({ contract_version: "bhg.family-sharing.household-exit.v1", receipt: null }));
  await assert.rejects(missingReceipt.exit({ reviewed_revision: 19, confirmed: true }), /status is UNKNOWN and was not retried/);
});
