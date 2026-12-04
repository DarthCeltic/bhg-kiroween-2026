package com.bhg.syntheticapproval;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Locale;

/** Non-sensitive presentation projection for the exact synthetic approval contract. */
public final class ApprovalReviewModel {
    private ApprovalReviewModel() { }

    public static final class Field {
        public final String label;
        public final String value;

        private Field(String label, String value) {
            this.label = label;
            this.value = value;
        }
    }

    public static List<Field> fields(DeviceApprovalContract.Approval approval) {
        if (approval == null) throw new IllegalArgumentException("approval is required");
        List<Field> fields = new ArrayList<Field>();
        fields.add(new Field("Challenge state", approval.state.name().toLowerCase(Locale.ROOT)));
        fields.add(new Field("Action", approval.proposedTitle + "\n" + approval.proposedBody));
        fields.add(new Field("Item and base version", approval.itemId + "\nVersion " + approval.baseVersion));
        fields.add(new Field("Requester device record", approval.requesterDeviceId));
        fields.add(new Field("Approver device record", approval.approverDeviceId));
        fields.add(new Field("Operation", approval.operationId));
        fields.add(new Field("Exact action SHA-256", approval.actionSha256));
        fields.add(new Field("Expires at", approval.expiresAt + " (server state is displayed as received)"));
        fields.add(new Field("Revocation", approval.revokedAt == null
                ? "No revocation timestamp recorded"
                : "Revoked at " + approval.revokedAt));
        return Collections.unmodifiableList(fields);
    }

    public static boolean canRecoverExistingResult(DeviceApprovalContract.Approval approval) {
        return approval != null && approval.state == DeviceApprovalContract.State.CONSUMED;
    }
}
