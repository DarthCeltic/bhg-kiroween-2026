package com.bhg.syntheticapproval;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.time.Instant;
import java.time.format.DateTimeParseException;
import java.util.Map;
import java.util.regex.Pattern;

/** Strict reader for the existing synthetic approval and result-recovery envelopes. */
public final class DeviceApprovalContract {
    public static final String APPROVAL_CONTRACT = "bhg.family-device-approval.v1";
    public static final String SYNC_CONTRACT = "bhg.family-device-sync.v1";

    private static final Pattern DIGEST = Pattern.compile("[0-9a-f]{64}");
    private static final Pattern APPROVAL_ID = Pattern.compile("fapproval_[0-9a-f]{32}");
    private static final Pattern DEVICE_ID = Pattern.compile("fdevice_[0-9a-f]{32}");
    private static final Pattern ITEM_ID = Pattern.compile("fitem_[0-9a-f]{32}");
    private static final Pattern OPERATION_ID = Pattern.compile("fsyncop_[0-9a-f]{32}");
    private static final Pattern ADULT_ID = Pattern.compile("adult-synth-[a-z0-9-]+");

    private DeviceApprovalContract() { }

    public enum State {
        PENDING,
        APPROVED,
        REVOKED,
        CONSUMED,
        EXPIRED
    }

    public static final class Approval {
        public final String id;
        public final String adultId;
        public final String requesterDeviceId;
        public final String approverDeviceId;
        public final String operationId;
        public final String itemId;
        public final int baseVersion;
        public final String expectedContentSha256;
        public final String proposedTitle;
        public final String proposedBody;
        public final String actionSha256;
        public final State state;
        public final String createdAt;
        public final String expiresAt;
        public final String approvedAt;
        public final String revokedAt;
        public final String consumedAt;

        private Approval(String id, String adultId, String requesterDeviceId, String approverDeviceId,
                String operationId, String itemId, int baseVersion, String expectedContentSha256,
                String proposedTitle, String proposedBody, String actionSha256, State state,
                String createdAt, String expiresAt, String approvedAt, String revokedAt, String consumedAt) {
            this.id = id;
            this.adultId = adultId;
            this.requesterDeviceId = requesterDeviceId;
            this.approverDeviceId = approverDeviceId;
            this.operationId = operationId;
            this.itemId = itemId;
            this.baseVersion = baseVersion;
            this.expectedContentSha256 = expectedContentSha256;
            this.proposedTitle = proposedTitle;
            this.proposedBody = proposedBody;
            this.actionSha256 = actionSha256;
            this.state = state;
            this.createdAt = createdAt;
            this.expiresAt = expiresAt;
            this.approvedAt = approvedAt;
            this.revokedAt = revokedAt;
            this.consumedAt = consumedAt;
        }
    }

    public static final class RecoveredResult {
        public final String itemId;
        public final int version;
        public final String title;
        public final String body;
        public final String contentSha256;
        public final long cursor;
        public final boolean replayed;

        private RecoveredResult(String itemId, int version, String title, String body,
                String contentSha256, long cursor, boolean replayed) {
            this.itemId = itemId;
            this.version = version;
            this.title = title;
            this.body = body;
            this.contentSha256 = contentSha256;
            this.cursor = cursor;
            this.replayed = replayed;
        }
    }

    public static final class ContractException extends Exception {
        public ContractException(String message) {
            super(message);
        }
    }

    public static Approval readApprovalEnvelope(Map<?, ?> envelope) throws ContractException {
        if (!APPROVAL_CONTRACT.equals(requiredString(envelope, "contract_version"))) {
            throw new ContractException("Unsupported synthetic approval contract.");
        }
        Map<?, ?> value = requiredObject(envelope, "approval");
        String id = requiredPattern(value, "id", APPROVAL_ID, "approval id");
        String adultId = requiredPattern(value, "adult_id", ADULT_ID, "synthetic adult id");
        String requesterId = requiredPattern(value, "requester_device_id", DEVICE_ID, "requester device id");
        String approverId = requiredPattern(value, "approver_device_id", DEVICE_ID, "approver device id");
        if (requesterId.equals(approverId)) throw new ContractException("Approval requires two distinct device records.");
        String operationId = requiredPattern(value, "operation_id", OPERATION_ID, "operation id");
        String itemId = requiredPattern(value, "item_id", ITEM_ID, "item id");
        int baseVersion = requiredPositiveInt(value, "base_version");
        if (baseVersion == Integer.MAX_VALUE) throw new ContractException("Approval base version cannot be incremented safely.");
        String expectedDigest = requiredPattern(value, "expected_content_sha256", DIGEST, "expected item digest");
        String title = requiredString(value, "proposed_title");
        String body = requiredString(value, "proposed_body");
        String actionDigest = requiredPattern(value, "action_sha256", DIGEST, "action digest");
        if (!actionDigest.equals(computeApprovalDigest(adultId, requesterId, approverId, operationId,
                itemId, baseVersion, expectedDigest, title, body))) {
            throw new ContractException("Action digest does not match the exact approval fields.");
        }
        State state = state(requiredString(value, "state"));
        String createdAt = requiredTimestamp(value, "created_at");
        String expiresAt = requiredTimestamp(value, "expires_at");
        if (!parseTimestamp(expiresAt).isAfter(parseTimestamp(createdAt))) {
            throw new ContractException("Approval expiry must follow its creation time.");
        }
        String approvedAt = optionalTimestamp(value, "approved_at");
        String revokedAt = optionalTimestamp(value, "revoked_at");
        String consumedAt = optionalTimestamp(value, "consumed_at");
        if (state == State.REVOKED && revokedAt == null) throw new ContractException("Revoked approval is missing its revocation time.");
        if (state != State.REVOKED && revokedAt != null) throw new ContractException("Unexpected revocation time for approval state.");
        if (state == State.CONSUMED && (consumedAt == null || approvedAt == null)) {
            throw new ContractException("Consumed approval is missing its approval or consumption time.");
        }
        if (state != State.CONSUMED && consumedAt != null) throw new ContractException("Unexpected consumption time for approval state.");
        return new Approval(id, adultId, requesterId, approverId, operationId, itemId, baseVersion,
                expectedDigest, title, body, actionDigest, state, createdAt, expiresAt,
                approvedAt, revokedAt, consumedAt);
    }

    public static RecoveredResult readRecoveryEnvelope(Approval approval, boolean confirmed, Map<?, ?> envelope)
            throws ContractException {
        if (approval == null || approval.state != State.CONSUMED) {
            throw new ContractException("Result recovery is available only for a consumed challenge.");
        }
        if (!confirmed) throw new ContractException("Confirm review of the exact consumed challenge first.");
        if (!APPROVAL_CONTRACT.equals(requiredString(envelope, "contract_version"))) {
            throw new ContractException("Unsupported result recovery contract.");
        }
        Map<?, ?> result = requiredObject(envelope, "result");
        if (!SYNC_CONTRACT.equals(requiredString(result, "contract_version"))) {
            throw new ContractException("Unsupported synthetic sync result contract.");
        }
        Map<?, ?> item = requiredObject(result, "item");
        String itemId = requiredPattern(item, "id", ITEM_ID, "result item id");
        int version = requiredPositiveInt(item, "version");
        String title = requiredString(item, "title");
        String body = requiredString(item, "body");
        String digest = requiredPattern(item, "content_sha256", DIGEST, "result item digest");
        if (!digest.equals(computeSharingDigest(title, body))) {
            throw new ContractException("Recovered result digest does not match its exact title and body.");
        }
        long cursor = requiredPositiveLong(result, "cursor");
        Object replayedValue = result.get("replayed");
        if (!(replayedValue instanceof Boolean) || !((Boolean) replayedValue).booleanValue()) {
            throw new ContractException("Service did not identify this as the existing consumed result.");
        }
        if (!itemId.equals(approval.itemId) || version != approval.baseVersion + 1 ||
                !title.equals(approval.proposedTitle) || !body.equals(approval.proposedBody)) {
            throw new ContractException("Recovered result does not match the exact approved item and version.");
        }
        return new RecoveredResult(itemId, version, title, body, digest, cursor, true);
    }

    static String computeApprovalDigest(String adultId, String requesterDeviceId, String approverDeviceId,
            String operationId, String itemId, int baseVersion, String expectedContentSha256,
            String title, String body) throws ContractException {
        StringBuilder payload = new StringBuilder(256);
        payload.append('{');
        appendJsonField(payload, "adult_id", adultId);
        appendJsonField(payload, "requester_device_id", requesterDeviceId);
        appendJsonField(payload, "approver_device_id", approverDeviceId);
        appendJsonField(payload, "operation_id", operationId);
        appendJsonField(payload, "item_id", itemId);
        payload.append(",\"base_version\":").append(baseVersion);
        appendJsonField(payload, "expected_content_sha256", expectedContentSha256);
        appendJsonField(payload, "title", title);
        appendJsonField(payload, "body", body);
        payload.append('}');
        return sha256Hex(payload.toString().getBytes(StandardCharsets.UTF_8));
    }

    static String computeSharingDigest(String title, String body) throws ContractException {
        validateUnicode(title);
        validateUnicode(body);
        byte[] titleBytes = title.getBytes(StandardCharsets.UTF_8);
        byte[] bodyBytes = body.getBytes(StandardCharsets.UTF_8);
        byte[] content = new byte[titleBytes.length + 1 + bodyBytes.length];
        System.arraycopy(titleBytes, 0, content, 0, titleBytes.length);
        System.arraycopy(bodyBytes, 0, content, titleBytes.length + 1, bodyBytes.length);
        return sha256Hex(content);
    }

    private static void appendJsonField(StringBuilder payload, String name, String value) throws ContractException {
        if (payload.length() > 1) payload.append(',');
        appendJsonString(payload, name);
        payload.append(':');
        appendJsonString(payload, value);
    }

    private static void appendJsonString(StringBuilder output, String value) throws ContractException {
        validateUnicode(value);
        output.append('"');
        for (int index = 0; index < value.length(); index++) {
            char character = value.charAt(index);
            switch (character) {
                case '"': output.append("\\\""); break;
                case '\\': output.append("\\\\"); break;
                case '\b': output.append("\\b"); break;
                case '\f': output.append("\\f"); break;
                case '\n': output.append("\\n"); break;
                case '\r': output.append("\\r"); break;
                case '\t': output.append("\\t"); break;
                case '<': output.append("\\u003c"); break;
                case '>': output.append("\\u003e"); break;
                case '&': output.append("\\u0026"); break;
                case '\u2028': output.append("\\u2028"); break;
                case '\u2029': output.append("\\u2029"); break;
                default:
                    if (character < 0x20) {
                        appendUnicodeEscape(output, character);
                    } else {
                        output.append(character);
                        if (Character.isHighSurrogate(character)) output.append(value.charAt(++index));
                    }
            }
        }
        output.append('"');
    }

    private static void validateUnicode(String value) throws ContractException {
        if (value == null) throw new ContractException("Digest input is missing.");
        for (int index = 0; index < value.length(); index++) {
            char character = value.charAt(index);
            if (Character.isHighSurrogate(character)) {
                if (index + 1 >= value.length() || !Character.isLowSurrogate(value.charAt(index + 1))) {
                    throw new ContractException("Digest input contains invalid Unicode.");
                }
                index++;
            } else if (Character.isLowSurrogate(character)) {
                throw new ContractException("Digest input contains invalid Unicode.");
            }
        }
    }

    private static void appendUnicodeEscape(StringBuilder output, char value) {
        final char[] hex = "0123456789abcdef".toCharArray();
        output.append("\\u")
                .append(hex[(value >>> 12) & 0x0f])
                .append(hex[(value >>> 8) & 0x0f])
                .append(hex[(value >>> 4) & 0x0f])
                .append(hex[value & 0x0f]);
    }

    private static String sha256Hex(byte[] value) {
        try {
            byte[] digest = MessageDigest.getInstance("SHA-256").digest(value);
            StringBuilder hex = new StringBuilder(digest.length * 2);
            final char[] digits = "0123456789abcdef".toCharArray();
            for (byte element : digest) {
                hex.append(digits[(element >>> 4) & 0x0f]);
                hex.append(digits[element & 0x0f]);
            }
            return hex.toString();
        } catch (NoSuchAlgorithmException ex) {
            throw new IllegalStateException("SHA-256 is unavailable on Android.", ex);
        }
    }

    private static State state(String value) throws ContractException {
        if ("pending".equals(value)) return State.PENDING;
        if ("approved".equals(value)) return State.APPROVED;
        if ("revoked".equals(value)) return State.REVOKED;
        if ("consumed".equals(value)) return State.CONSUMED;
        if ("expired".equals(value)) return State.EXPIRED;
        throw new ContractException("Unsupported approval state.");
    }

    private static Map<?, ?> requiredObject(Map<?, ?> source, String key) throws ContractException {
        Object value = source == null ? null : source.get(key);
        if (!(value instanceof Map<?, ?>)) throw new ContractException("Missing contract object: " + key + ".");
        return (Map<?, ?>) value;
    }

    private static String requiredString(Map<?, ?> source, String key) throws ContractException {
        Object value = source == null ? null : source.get(key);
        if (!(value instanceof String) || ((String) value).trim().isEmpty()) {
            throw new ContractException("Missing contract string: " + key + ".");
        }
        return (String) value;
    }

    private static String requiredPattern(Map<?, ?> source, String key, Pattern pattern, String label)
            throws ContractException {
        String value = requiredString(source, key);
        if (!pattern.matcher(value).matches()) throw new ContractException("Invalid " + label + ".");
        return value;
    }

    private static int requiredPositiveInt(Map<?, ?> source, String key) throws ContractException {
        long value = requiredPositiveLong(source, key);
        if (value > Integer.MAX_VALUE) throw new ContractException("Contract integer is out of range: " + key + ".");
        return (int) value;
    }

    private static long requiredPositiveLong(Map<?, ?> source, String key) throws ContractException {
        Object value = source == null ? null : source.get(key);
        if (!(value instanceof Number)) throw new ContractException("Missing contract number: " + key + ".");
        Number number = (Number) value;
        long integer = number.longValue();
        if (integer <= 0 || integer > 9007199254740991L || number.doubleValue() != (double) integer) {
            throw new ContractException("Invalid positive contract integer: " + key + ".");
        }
        return integer;
    }

    private static String requiredTimestamp(Map<?, ?> source, String key) throws ContractException {
        String value = requiredString(source, key);
        parseTimestamp(value);
        return value;
    }

    private static String optionalTimestamp(Map<?, ?> source, String key) throws ContractException {
        Object value = source == null ? null : source.get(key);
        if (value == null) return null;
        if (!(value instanceof String) || ((String) value).trim().isEmpty()) {
            throw new ContractException("Invalid optional contract timestamp: " + key + ".");
        }
        String timestamp = (String) value;
        parseTimestamp(timestamp);
        return timestamp;
    }

    private static Instant parseTimestamp(String value) throws ContractException {
        try {
            return Instant.parse(value);
        } catch (DateTimeParseException ex) {
            throw new ContractException("Invalid contract timestamp.");
        }
    }
}
