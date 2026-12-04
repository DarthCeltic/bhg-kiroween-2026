package com.bhg.syntheticapproval;

import java.util.HashMap;
import java.util.Map;

/** Small JVM-only contract suite; it needs no Android emulator or network. */
public final class DeviceApprovalContractTest {
    // Golden values from internal/context/family_device_approval.go and family_sharing.go.
    private static final String GO_APPROVAL_DIGEST = "16b2b14d77612ac168f568526fcf85c1c701c7b1fa07a7700af03ddd8d82231d";
    private static final String GO_CONTENT_DIGEST = "0ac85f081386fde7ff5ee4c8830d0e18a88f34d95eee941fc0e45d5d5fb4dfcf";
    private static final String GO_ESCAPED_APPROVAL_DIGEST = "621495fdafb28178c96488fa61e0273f7b3e386688d1d2c6bbb1ad41595f9920";
    private static final String GO_ESCAPED_CONTENT_DIGEST = "8221165ac48fc1e45c3e392d7a102cb69bd85ff28dbcbbb0e87aed9946dbb5c1";

    private DeviceApprovalContractTest() { }

    public static void main(String[] args) throws Exception {
        readsTheExactConsumedChallengeAndExistingResult();
        matchesGoDigestGoldenVectors();
        showsRevocationAndDeniesRecovery();
        readsExpiryStateFromTheContractWithoutOverridingIt();
        projectsExactReviewFieldsAndGatesRecoveryByState();
        requiresConsumedStateAndExplicitConfirmation();
        rejectsAlteredApprovalPayload();
        rejectsChangedOrNonReplayResult();
        rejectsMalformedApprovalContract();
        System.out.println("DeviceApprovalContractTest: 9 cases passed");
    }

    private static void matchesGoDigestGoldenVectors() throws Exception {
        DeviceApprovalContract.Approval approval = DeviceApprovalContract.readApprovalEnvelope(
                approvalEnvelope("pending", false));
        equal(GO_APPROVAL_DIGEST, approval.actionSha256, "Go approval action digest vector");
        equal(GO_CONTENT_DIGEST, DeviceApprovalContract.computeSharingDigest(
                approval.proposedTitle, approval.proposedBody), "Go title-NUL-body digest vector");

        String escapedTitle = "SYNTHETIC <&> \"TITLE\"";
        String escapedBody = "First line\nSecond line " + (char) 0x2028 + "review";
        equal(GO_ESCAPED_APPROVAL_DIGEST, DeviceApprovalContract.computeApprovalDigest(
                approval.adultId, approval.requesterDeviceId, approval.approverDeviceId,
                approval.operationId, approval.itemId, approval.baseVersion, approval.expectedContentSha256,
                escapedTitle, escapedBody), "Go approval vector with HTML, quote, newline, and U+2028 escaping");
        equal(GO_ESCAPED_CONTENT_DIGEST, DeviceApprovalContract.computeSharingDigest(
                escapedTitle, escapedBody), "Go raw UTF-8 title-NUL-body vector with special characters");
    }

    private static void readsTheExactConsumedChallengeAndExistingResult() throws Exception {
        SyntheticApprovalAdapter adapter = new SyntheticApprovalAdapter(SyntheticApprovalAdapter.Scenario.CONSUMED);
        DeviceApprovalContract.Approval approval = adapter.readApproval();
        equal(DeviceApprovalContract.State.CONSUMED, approval.state, "consumed state");
        equal("fitem_00000000000000000000000000000071", approval.itemId, "exact item id");
        equal(4, approval.baseVersion, "base version");
        equal("fdevice_00000000000000000000000000000071", approval.requesterDeviceId, "requester id");
        equal("fdevice_00000000000000000000000000000072", approval.approverDeviceId, "approver id");
        equal("2026-11-05T12:02:00Z", approval.expiresAt, "exact expiry");
        equal(null, approval.revokedAt, "no revocation timestamp");

        DeviceApprovalContract.RecoveredResult result = adapter.recoverExistingResult(approval, true);
        equal(approval.itemId, result.itemId, "recovered exact item");
        equal(5, result.version, "single committed successor version");
        equal(19L, result.cursor, "receipt cursor");
        equal(true, result.replayed, "existing result replay marker");
        equal(approval.proposedBody, result.body, "exact approved action wording");
    }

    private static void showsRevocationAndDeniesRecovery() throws Exception {
        SyntheticApprovalAdapter adapter = new SyntheticApprovalAdapter(SyntheticApprovalAdapter.Scenario.REVOKED);
        DeviceApprovalContract.Approval approval = adapter.readApproval();
        equal(DeviceApprovalContract.State.REVOKED, approval.state, "revoked state");
        equal("2026-11-05T12:01:00Z", approval.revokedAt, "revocation time");
        expectDenied(new CheckedAction() {
            @Override public void run() throws Exception { adapter.recoverExistingResult(approval, true); }
        }, "revoked approval cannot recover a result");
    }

    private static void readsExpiryStateFromTheContractWithoutOverridingIt() throws Exception {
        SyntheticApprovalAdapter adapter = new SyntheticApprovalAdapter(SyntheticApprovalAdapter.Scenario.EXPIRED);
        DeviceApprovalContract.Approval approval = adapter.readApproval();
        equal(DeviceApprovalContract.State.EXPIRED, approval.state, "server-provided expired state");
        equal("2026-11-05T12:02:00Z", approval.expiresAt, "exact recorded expiry");
        equal(null, approval.revokedAt, "expired state does not imply revocation");
        expectDenied(new CheckedAction() {
            @Override public void run() throws Exception { adapter.recoverExistingResult(approval, true); }
        }, "expired approval cannot recover a result");
    }

    private static void projectsExactReviewFieldsAndGatesRecoveryByState() throws Exception {
        DeviceApprovalContract.Approval consumed = new SyntheticApprovalAdapter(
                SyntheticApprovalAdapter.Scenario.CONSUMED).readApproval();
        Map<String, String> fields = new HashMap<String, String>();
        for (ApprovalReviewModel.Field field : ApprovalReviewModel.fields(consumed)) fields.put(field.label, field.value);
        equal("consumed", fields.get("Challenge state"), "visible challenge state");
        equal(consumed.proposedTitle + "\n" + consumed.proposedBody, fields.get("Action"), "exact action display");
        equal(consumed.itemId + "\nVersion 4", fields.get("Item and base version"), "exact item version display");
        equal(consumed.requesterDeviceId, fields.get("Requester device record"), "requester display");
        equal(consumed.approverDeviceId, fields.get("Approver device record"), "approver display");
        equal(true, fields.get("Expires at").contains(consumed.expiresAt), "expiry display");
        equal("No revocation timestamp recorded", fields.get("Revocation"), "non-revoked display");
        equal(true, ApprovalReviewModel.canRecoverExistingResult(consumed), "consumed challenge offers result recovery");

        DeviceApprovalContract.Approval revoked = new SyntheticApprovalAdapter(
                SyntheticApprovalAdapter.Scenario.REVOKED).readApproval();
        Map<String, String> revokedFields = new HashMap<String, String>();
        for (ApprovalReviewModel.Field field : ApprovalReviewModel.fields(revoked)) revokedFields.put(field.label, field.value);
        equal("Revoked at " + revoked.revokedAt, revokedFields.get("Revocation"), "revocation display");
        equal(false, ApprovalReviewModel.canRecoverExistingResult(revoked), "revoked challenge has no recovery action");
        DeviceApprovalContract.Approval expired = new SyntheticApprovalAdapter(
                SyntheticApprovalAdapter.Scenario.EXPIRED).readApproval();
        equal(false, ApprovalReviewModel.canRecoverExistingResult(expired), "expired challenge has no recovery action");
    }

    private static void requiresConsumedStateAndExplicitConfirmation() throws Exception {
        final DeviceApprovalContract.Approval consumed = new SyntheticApprovalAdapter(
                SyntheticApprovalAdapter.Scenario.CONSUMED).readApproval();
        final SyntheticApprovalAdapter adapter = new SyntheticApprovalAdapter(SyntheticApprovalAdapter.Scenario.CONSUMED);
        expectDenied(new CheckedAction() {
            @Override public void run() throws Exception { adapter.recoverExistingResult(consumed, false); }
        }, "recovery needs separate confirmation");

        final DeviceApprovalContract.Approval pending = DeviceApprovalContract.readApprovalEnvelope(approvalEnvelope("pending", false));
        expectDenied(new CheckedAction() {
            @Override public void run() throws Exception {
                DeviceApprovalContract.readRecoveryEnvelope(pending, true, recoveryEnvelope(true, "Synthetic exact replacement shown for companion review."));
            }
        }, "pending approval cannot recover a result");
    }

    private static void rejectsAlteredApprovalPayload() throws Exception {
        final Map<String, Object> alteredBody = approvalEnvelope("pending", false);
        object(alteredBody, "approval").put("proposed_body", "Altered exact approval wording");
        expectDenied(new CheckedAction() {
            @Override public void run() throws Exception { DeviceApprovalContract.readApprovalEnvelope(alteredBody); }
        }, "changed action body is rejected when its bound digest is unchanged");

        final Map<String, Object> alteredDigest = approvalEnvelope("pending", false);
        object(alteredDigest, "approval").put("action_sha256", repeat('0', 64));
        expectDenied(new CheckedAction() {
            @Override public void run() throws Exception { DeviceApprovalContract.readApprovalEnvelope(alteredDigest); }
        }, "changed action digest is rejected");
    }

    private static void rejectsChangedOrNonReplayResult() throws Exception {
        final DeviceApprovalContract.Approval consumed = new SyntheticApprovalAdapter(
                SyntheticApprovalAdapter.Scenario.CONSUMED).readApproval();
        expectDenied(new CheckedAction() {
            @Override public void run() throws Exception {
                DeviceApprovalContract.readRecoveryEnvelope(consumed, true,
                        recoveryEnvelope(true, "Changed synthetic wording"));
            }
        }, "changed result wording is rejected");
        expectDenied(new CheckedAction() {
            @Override public void run() throws Exception {
                DeviceApprovalContract.readRecoveryEnvelope(consumed, true,
                        recoveryEnvelope(false, "Synthetic exact replacement shown for companion review."));
            }
        }, "a non-replay result is rejected");

        final Map<String, Object> alteredDigest = recoveryEnvelope(true,
                "Synthetic exact replacement shown for companion review.");
        object(object(alteredDigest, "result"), "item").put("content_sha256", repeat('d', 64));
        expectDenied(new CheckedAction() {
            @Override public void run() throws Exception {
                DeviceApprovalContract.readRecoveryEnvelope(consumed, true, alteredDigest);
            }
        }, "changed result digest is rejected");
    }

    private static void rejectsMalformedApprovalContract() throws Exception {
        final Map<String, Object> unsupported = approvalEnvelope("consumed", true);
        unsupported.put("contract_version", "bhg.family-device-approval.v0");
        expectDenied(new CheckedAction() {
            @Override public void run() throws Exception { DeviceApprovalContract.readApprovalEnvelope(unsupported); }
        }, "unsupported contract version is rejected");

        final Map<String, Object> sameDevice = approvalEnvelope("pending", false);
        object(sameDevice, "approval").put("approver_device_id", "fdevice_00000000000000000000000000000071");
        expectDenied(new CheckedAction() {
            @Override public void run() throws Exception { DeviceApprovalContract.readApprovalEnvelope(sameDevice); }
        }, "the same device cannot fill both roles");

        final Map<String, Object> badDigest = approvalEnvelope("pending", false);
        object(badDigest, "approval").put("action_sha256", "not-a-digest");
        expectDenied(new CheckedAction() {
            @Override public void run() throws Exception { DeviceApprovalContract.readApprovalEnvelope(badDigest); }
        }, "malformed action digest is rejected");

        final Map<String, Object> unincrementable = approvalEnvelope("pending", false);
        object(unincrementable, "approval").put("base_version", Integer.valueOf(Integer.MAX_VALUE));
        expectDenied(new CheckedAction() {
            @Override public void run() throws Exception { DeviceApprovalContract.readApprovalEnvelope(unincrementable); }
        }, "base version cannot overflow recovery result version");
    }

    private static Map<String, Object> approvalEnvelope(String state, boolean timestamps) {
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
        approval.put("action_sha256", GO_APPROVAL_DIGEST);
        approval.put("state", state);
        approval.put("created_at", "2026-11-05T12:00:00Z");
        approval.put("expires_at", "2026-11-05T12:02:00Z");
        if (timestamps && "consumed".equals(state)) {
            approval.put("approved_at", "2026-11-05T12:00:45Z");
            approval.put("consumed_at", "2026-11-05T12:01:20Z");
        }
        Map<String, Object> envelope = new HashMap<String, Object>();
        envelope.put("contract_version", DeviceApprovalContract.APPROVAL_CONTRACT);
        envelope.put("approval", approval);
        return envelope;
    }

    private static Map<String, Object> recoveryEnvelope(boolean replayed, String body) throws Exception {
        Map<String, Object> item = new HashMap<String, Object>();
        item.put("id", "fitem_00000000000000000000000000000071");
        item.put("version", Integer.valueOf(5));
        item.put("title", "SYNTHETIC_COMPANION_APPROVAL");
        item.put("body", body);
        item.put("content_sha256", DeviceApprovalContract.computeSharingDigest(
                "SYNTHETIC_COMPANION_APPROVAL", body));
        Map<String, Object> result = new HashMap<String, Object>();
        result.put("contract_version", DeviceApprovalContract.SYNC_CONTRACT);
        result.put("item", item);
        result.put("cursor", Long.valueOf(19));
        result.put("replayed", Boolean.valueOf(replayed));
        Map<String, Object> envelope = new HashMap<String, Object>();
        envelope.put("contract_version", DeviceApprovalContract.APPROVAL_CONTRACT);
        envelope.put("result", result);
        return envelope;
    }

    @SuppressWarnings("unchecked")
    private static Map<String, Object> object(Map<String, Object> source, String key) {
        return (Map<String, Object>) source.get(key);
    }

    private static String repeat(char value, int length) {
        StringBuilder result = new StringBuilder(length);
        for (int index = 0; index < length; index++) result.append(value);
        return result.toString();
    }

    private static void equal(Object expected, Object actual, String message) {
        if (expected == null ? actual != null : !expected.equals(actual)) {
            throw new AssertionError(message + ": expected " + expected + ", got " + actual);
        }
    }

    private static void expectDenied(CheckedAction action, String message) throws Exception {
        try {
            action.run();
        } catch (DeviceApprovalContract.ContractException expected) {
            return;
        }
        throw new AssertionError(message);
    }

    private interface CheckedAction {
        void run() throws Exception;
    }
}
