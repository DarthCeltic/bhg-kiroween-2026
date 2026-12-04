package com.bhg.syntheticapproval;

import java.util.HashMap;
import java.util.Map;

/** Local fixture adapter. It performs no network, authentication, pairing, or write operation. */
public final class SyntheticApprovalAdapter {
    public enum Scenario {
        CONSUMED,
        REVOKED,
        EXPIRED
    }

    private final Scenario scenario;

    public SyntheticApprovalAdapter(Scenario scenario) {
        if (scenario == null) throw new IllegalArgumentException("scenario is required");
        this.scenario = scenario;
    }

    public DeviceApprovalContract.Approval readApproval() throws DeviceApprovalContract.ContractException {
        return DeviceApprovalContract.readApprovalEnvelope(approvalEnvelope());
    }

    public DeviceApprovalContract.RecoveredResult recoverExistingResult(
            DeviceApprovalContract.Approval approval, boolean confirmed)
            throws DeviceApprovalContract.ContractException {
        return DeviceApprovalContract.readRecoveryEnvelope(approval, confirmed, recoveryEnvelope());
    }

    private Map<String, Object> approvalEnvelope() {
        Map<String, Object> approval = new HashMap<String, Object>();
        approval.put("id", "fapproval_00000000000000000000000000000071");
        approval.put("adult_id", "adult-synth-companion");
        approval.put("requester_device_id", "fdevice_00000000000000000000000000000071");
        approval.put("approver_device_id", "fdevice_00000000000000000000000000000072");
        approval.put("operation_id", "fsyncop_00000000000000000000000000000071");
        approval.put("item_id", "fitem_00000000000000000000000000000071");
        approval.put("base_version", Integer.valueOf(4));
        approval.put("expected_content_sha256", repeat('a', 64));
        approval.put("proposed_title", "SYNTHETIC_COMPANION_APPROVAL");
        approval.put("proposed_body", "Synthetic exact replacement shown for companion review.");
        approval.put("action_sha256", "16b2b14d77612ac168f568526fcf85c1c701c7b1fa07a7700af03ddd8d82231d");
        approval.put("state", scenario == Scenario.CONSUMED ? "consumed" :
                scenario == Scenario.REVOKED ? "revoked" : "expired");
        approval.put("created_at", "2026-11-05T12:00:00Z");
        approval.put("expires_at", "2026-11-05T12:02:00Z");
        if (scenario == Scenario.CONSUMED) {
            approval.put("approved_at", "2026-11-05T12:00:45Z");
            approval.put("consumed_at", "2026-11-05T12:01:20Z");
        } else if (scenario == Scenario.REVOKED) {
            approval.put("revoked_at", "2026-11-05T12:01:00Z");
        }
        Map<String, Object> envelope = new HashMap<String, Object>();
        envelope.put("contract_version", DeviceApprovalContract.APPROVAL_CONTRACT);
        envelope.put("approval", approval);
        return envelope;
    }

    private Map<String, Object> recoveryEnvelope() {
        Map<String, Object> item = new HashMap<String, Object>();
        item.put("id", "fitem_00000000000000000000000000000071");
        item.put("version", Integer.valueOf(5));
        item.put("title", "SYNTHETIC_COMPANION_APPROVAL");
        item.put("body", "Synthetic exact replacement shown for companion review.");
        item.put("content_sha256", "0ac85f081386fde7ff5ee4c8830d0e18a88f34d95eee941fc0e45d5d5fb4dfcf");

        Map<String, Object> result = new HashMap<String, Object>();
        result.put("contract_version", DeviceApprovalContract.SYNC_CONTRACT);
        result.put("item", item);
        result.put("cursor", Long.valueOf(19));
        result.put("replayed", Boolean.TRUE);

        Map<String, Object> envelope = new HashMap<String, Object>();
        envelope.put("contract_version", DeviceApprovalContract.APPROVAL_CONTRACT);
        envelope.put("result", result);
        return envelope;
    }

    private static String repeat(char value, int length) {
        StringBuilder result = new StringBuilder(length);
        for (int index = 0; index < length; index++) result.append(value);
        return result.toString();
    }
}
