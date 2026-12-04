package execution

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"hash/crc32"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPayPalWebhookVerifierAcceptsPinnedSyntheticSignatureOverExactRawBody(t *testing.T) {
	verifier, now := newTestPayPalWebhookVerifier(t, PayPalWebhookTimestampPolicy{
		Name: "test-unqualified-window", MaxPastAge: 5 * time.Minute, MaxFutureSkew: 30 * time.Second,
	})
	result, err := verifier.Verify(context.Background(), []byte(payPalWebhookVerifySyntheticBody), validPayPalWebhookSignatureHeaders())
	if err != nil {
		t.Fatalf("Verify(exact synthetic bytes) error = %v, want nil", err)
	}
	if result.Verdict != "verified" || result.Reason != "signature_valid_and_transmission_new" || !result.SyntheticOnly || !result.RawBodyRedacted {
		t.Fatalf("Verify(exact synthetic bytes) = %+v at %s, want verified synthetic/redacted result", result, now.Format(time.RFC3339))
	}
	if result.Certificate != "pinned_synthetic_fixture_certificate" || result.CertificateSHA256 != PayPalWebhookVerifySyntheticCertSHA256 ||
		result.SigningAlgorithm != "SHA256withRSA" || result.TimestampPolicy.Qualified || result.ReplayPolicy.Qualified ||
		result.TimestampPolicy.Name != "test-unqualified-window" || result.ReplayPolicy.Scope != "bounded_in_process_session_memory" ||
		result.ExternalProviderContacted || result.ProviderWritesAttempted || result.EventPersisted {
		t.Fatalf("Verify(result metadata) = %+v, want pinned offline signature plus unqualified time/replay policies", result)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal verification result: %v", err)
	}
	for _, private := range []string{"SYNTHETIC-EVENT-001", "BHG.SYNTHETIC.WEBHOOK.TEST", "SYNTHETIC-ONLY", "SYNTHETIC-TX-0001", "transmission-signature", "fixture_marker"} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("verification result disclosed %q: %s", private, encoded)
		}
	}
}

func TestPayPalWebhookSigningStringUsesRawBodyIEEECRCAsUnsignedDecimal(t *testing.T) {
	headers := validPayPalWebhookSignatureHeaders()
	crc := crc32.ChecksumIEEE([]byte(payPalWebhookVerifySyntheticBody))
	got := payPalWebhookSigningString(headers, crc)
	const want = "SYNTHETIC-TX-0001|2026-11-04T12:00:00Z|SYNTHETIC-WEBHOOK-ID-001|884459720"
	if got != want {
		t.Fatalf("payPalWebhookSigningString(raw CRC32 %d) = %q, want %q", crc, got, want)
	}
}

func TestPayPalWebhookVerifierRejectsTamperedAndMalformedRawBodiesWithoutConsumingTransmission(t *testing.T) {
	verifier, _ := newTestPayPalWebhookVerifier(t, defaultTestPayPalWebhookTimestampPolicy())
	header := validPayPalWebhookSignatureHeaders()
	tampered := strings.Replace(payPalWebhookVerifySyntheticBody, `"sequence":1`, `"sequence":2`, 1)
	result, err := verifier.Verify(context.Background(), []byte(tampered), header)
	if err != nil || result.Verdict != "invalid" || result.Reason != "signature_or_raw_body_mismatch" {
		t.Fatalf("Verify(tampered raw body) = %+v, %v, want invalid exact-byte signature result", result, err)
	}
	result, err = verifier.Verify(context.Background(), append([]byte(payPalWebhookVerifySyntheticBody), ' '), header)
	if err != nil || result.Verdict != "invalid" || result.Reason != "signature_or_raw_body_mismatch" {
		t.Fatalf("Verify(reformatted raw body) = %+v, %v, want raw-byte CRC/signature mismatch", result, err)
	}
	result, err = verifier.VerifySyntheticFixture(context.Background(), "malformed_body")
	if err != nil || result.Verdict != "invalid" || result.Reason != "malformed_synthetic_body" {
		t.Fatalf("VerifySyntheticFixture(malformed_body) = %+v, %v, want redacted malformed-body rejection", result, err)
	}
	result, err = verifier.Verify(context.Background(), []byte(`{"private":"not a synthetic fixture"}`), header)
	if !errors.Is(err, ErrPayPalWebhookVerifyNotSynthetic) || result.Verdict != "" {
		t.Fatalf("Verify(non-synthetic body) = %+v, %v, want fixture-only input rejection", result, err)
	}
	result, err = verifier.Verify(context.Background(), []byte(payPalWebhookVerifySyntheticBody), header)
	if err != nil || result.Verdict != "verified" {
		t.Fatalf("Verify(valid fixture after rejected tampering) = %+v, %v, want valid transmission not poisoned by invalid attempts", result, err)
	}
}

func TestPayPalWebhookVerifierValidatesAllRequiredTransmissionHeaders(t *testing.T) {
	tests := []struct {
		name       string
		mutate     func(*PayPalWebhookSignatureHeaders)
		wantReason string
	}{
		{name: "missing transmission ID", mutate: func(headers *PayPalWebhookSignatureHeaders) { headers.TransmissionID = "" }, wantReason: "invalid_transmission_header"},
		{name: "non-synthetic transmission ID", mutate: func(headers *PayPalWebhookSignatureHeaders) { headers.TransmissionID = "LIVE-TRANSMISSION-001" }, wantReason: "invalid_transmission_header"},
		{name: "untrusted certificate URL", mutate: func(headers *PayPalWebhookSignatureHeaders) {
			headers.CertificateURL = "https://attacker.invalid/cert.pem"
		}, wantReason: "invalid_transmission_header"},
		{name: "certificate URL is never fetched", mutate: func(headers *PayPalWebhookSignatureHeaders) { headers.CertificateURL = "file:///C:/private/cert.pem" }, wantReason: "invalid_transmission_header"},
		{name: "wrong algorithm", mutate: func(headers *PayPalWebhookSignatureHeaders) { headers.AuthAlgorithm = "SHA512withRSA" }, wantReason: "invalid_transmission_header"},
		{name: "malformed time", mutate: func(headers *PayPalWebhookSignatureHeaders) { headers.TransmissionTime = "yesterday" }, wantReason: "invalid_transmission_time_header"},
		{name: "non-UTC time representation", mutate: func(headers *PayPalWebhookSignatureHeaders) { headers.TransmissionTime = "2026-11-04T07:00:00-05:00" }, wantReason: "invalid_transmission_time_header"},
		{name: "malformed base64 signature", mutate: func(headers *PayPalWebhookSignatureHeaders) { headers.TransmissionSignature = "%%%" }, wantReason: "invalid_transmission_signature_header"},
		{name: "short decoded signature", mutate: func(headers *PayPalWebhookSignatureHeaders) {
			headers.TransmissionSignature = base64.StdEncoding.EncodeToString([]byte("short"))
		}, wantReason: "invalid_transmission_signature_header"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			verifier, _ := newTestPayPalWebhookVerifier(t, defaultTestPayPalWebhookTimestampPolicy())
			headers := validPayPalWebhookSignatureHeaders()
			testCase.mutate(&headers)
			result, err := verifier.Verify(context.Background(), []byte(payPalWebhookVerifySyntheticBody), headers)
			if err != nil || result.Verdict != "invalid" || result.Reason != testCase.wantReason {
				t.Fatalf("Verify(headers=%+v) = %+v, %v, want invalid reason %q", headers, result, err, testCase.wantReason)
			}
		})
	}
	verifier, _ := newTestPayPalWebhookVerifier(t, defaultTestPayPalWebhookTimestampPolicy())
	result, err := verifier.VerifySyntheticFixture(context.Background(), "tampered_signature")
	if err != nil || result.Verdict != "invalid" || result.Reason != "signature_or_raw_body_mismatch" {
		t.Fatalf("VerifySyntheticFixture(tampered_signature) = %+v, %v, want RSA signature refusal", result, err)
	}
}

func TestPayPalWebhookVerifierUsesInjectedUnqualifiedTimestampWindow(t *testing.T) {
	tests := []struct {
		name   string
		now    time.Time
		policy PayPalWebhookTimestampPolicy
	}{
		{name: "expired", now: time.Date(2026, 11, 4, 12, 6, 0, 0, time.UTC), policy: PayPalWebhookTimestampPolicy{Name: "test-unqualified-window", MaxPastAge: 5 * time.Minute, MaxFutureSkew: 30 * time.Second}},
		{name: "future skew exceeded", now: time.Date(2026, 11, 4, 11, 59, 0, 0, time.UTC), policy: PayPalWebhookTimestampPolicy{Name: "test-unqualified-window", MaxPastAge: 5 * time.Minute, MaxFutureSkew: 30 * time.Second}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			verifier := newTestPayPalWebhookVerifierAt(t, testCase.policy, testCase.now)
			result, err := verifier.Verify(context.Background(), []byte(payPalWebhookVerifySyntheticBody), validPayPalWebhookSignatureHeaders())
			if err != nil || result.Verdict != "invalid" || result.Reason != "timestamp_outside_unqualified_synthetic_window" {
				t.Fatalf("Verify(now=%s, policy=%+v) = %+v, %v, want unqualified test-window rejection", testCase.now.Format(time.RFC3339), testCase.policy, result, err)
			}
		})
	}
	if _, err := NewPayPalWebhookSignatureVerifier(PayPalWebhookTimestampPolicy{Name: "missing-policy"}, PayPalWebhookReplayPolicy{Name: "missing-replay-policy"}, time.Now); !errors.Is(err, ErrPayPalWebhookVerifyConfig) {
		t.Fatalf("NewPayPalWebhookSignatureVerifier(invalid policies) error = %v, want config error", err)
	}
	if _, err := NewPayPalWebhookSignatureVerifier(PayPalWebhookTimestampPolicy{Name: "claimed-qualified", MaxPastAge: time.Minute, Qualified: true}, PayPalWebhookReplayPolicy{Name: "test-unqualified-replay", Retention: time.Minute, Capacity: 1}, time.Now); !errors.Is(err, ErrPayPalWebhookVerifyUnqualified) {
		t.Fatalf("NewPayPalWebhookSignatureVerifier(unadopted qualified window) error = %v, want unqualified-policy refusal", err)
	}
}

func TestPayPalWebhookVerifierRefusesRepeatedTransmissionWithinSession(t *testing.T) {
	verifier, _ := newTestPayPalWebhookVerifier(t, defaultTestPayPalWebhookTimestampPolicy())
	first, err := verifier.VerifySyntheticFixture(context.Background(), "valid")
	if err != nil || first.Verdict != "verified" {
		t.Fatalf("VerifySyntheticFixture(first valid) = %+v, %v, want verified", first, err)
	}
	second, err := verifier.VerifySyntheticFixture(context.Background(), "valid")
	if err != nil || second.Verdict != "invalid" || second.Reason != "duplicate_transmission_refused" {
		t.Fatalf("VerifySyntheticFixture(repeated valid) = %+v, %v, want duplicate refusal", second, err)
	}
}

func TestPayPalWebhookVerifierConcurrentReplayAllowsOneWinner(t *testing.T) {
	verifier, _ := newTestPayPalWebhookVerifier(t, defaultTestPayPalWebhookTimestampPolicy())
	const attempts = 12
	var group sync.WaitGroup
	results := make(chan PayPalWebhookVerificationResult, attempts)
	errorsSeen := make(chan error, attempts)
	for i := 0; i < attempts; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			result, err := verifier.Verify(context.Background(), []byte(payPalWebhookVerifySyntheticBody), validPayPalWebhookSignatureHeaders())
			results <- result
			errorsSeen <- err
		}()
	}
	group.Wait()
	close(results)
	close(errorsSeen)
	verified, duplicate := 0, 0
	for err := range errorsSeen {
		if err != nil {
			t.Errorf("Verify(concurrent replay) error = %v, want nil", err)
		}
	}
	for result := range results {
		switch {
		case result.Verdict == "verified":
			verified++
		case result.Verdict == "invalid" && result.Reason == "duplicate_transmission_refused":
			duplicate++
		default:
			t.Errorf("Verify(concurrent replay) = %+v, want one verified and remaining duplicates", result)
		}
	}
	if verified != 1 || duplicate != attempts-1 {
		t.Fatalf("Verify(concurrent replay) outcomes = %d verified, %d duplicate, want 1 and %d", verified, duplicate, attempts-1)
	}
}

func TestPayPalWebhookVerifierReplayCacheIsBoundedAndExpiresByInjectedPolicy(t *testing.T) {
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	verifier := newTestPayPalWebhookVerifierWithReplayPolicy(t, defaultTestPayPalWebhookTimestampPolicy(), PayPalWebhookReplayPolicy{
		Name: "test-unqualified-replay", Retention: time.Minute, Capacity: 1,
	}, now)
	if got := verifier.rememberTransmission("SYNTHETIC-TX-A", now); got != "accepted" {
		t.Fatalf("rememberTransmission(first) = %q, want accepted", got)
	}
	if got := verifier.rememberTransmission("SYNTHETIC-TX-B", now.Add(59*time.Second)); got != "full" {
		t.Fatalf("rememberTransmission(when cache full) = %q, want full fail-closed", got)
	}
	if got := verifier.rememberTransmission("SYNTHETIC-TX-B", now.Add(time.Minute)); got != "accepted" {
		t.Fatalf("rememberTransmission(after injected retention) = %q, want expired entry removed", got)
	}
	if len(verifier.transmissions) != 1 {
		t.Fatalf("replay cache entries = %d, want configured capacity 1", len(verifier.transmissions))
	}
}

func TestPayPalWebhookVerifierFailsClosedOnCancelledContextAndOversizedBody(t *testing.T) {
	verifier, _ := newTestPayPalWebhookVerifier(t, defaultTestPayPalWebhookTimestampPolicy())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := verifier.Verify(ctx, []byte(payPalWebhookVerifySyntheticBody), validPayPalWebhookSignatureHeaders()); !errors.Is(err, ErrPayPalWebhookVerifyUnavailable) {
		t.Fatalf("Verify(cancelled context) error = %v, want unavailable", err)
	}
	result, err := verifier.Verify(context.Background(), append([]byte(`{"fixture":"BHG-SYNTHETIC-WEBHOOK-TEST-V1"}`), make([]byte, PayPalWebhookVerifyMaxBodyBytes)...), validPayPalWebhookSignatureHeaders())
	if err != nil || result.Verdict != "invalid" || result.Reason != "invalid_synthetic_body" {
		t.Fatalf("Verify(oversized synthetic body) = %+v, %v, want bounded invalid result", result, err)
	}
}

func defaultTestPayPalWebhookTimestampPolicy() PayPalWebhookTimestampPolicy {
	return PayPalWebhookTimestampPolicy{Name: "test-unqualified-window", MaxPastAge: 5 * time.Minute, MaxFutureSkew: 30 * time.Second}
}

func validPayPalWebhookSignatureHeaders() PayPalWebhookSignatureHeaders {
	return PayPalWebhookSignatureHeaders{
		TransmissionID: "SYNTHETIC-TX-0001", TransmissionTime: PayPalWebhookVerifySyntheticClock,
		CertificateURL: PayPalWebhookVerifySyntheticCertURL, AuthAlgorithm: "SHA256withRSA",
		TransmissionSignature: payPalWebhookVerifySyntheticSignature,
	}
}

func newTestPayPalWebhookVerifier(t *testing.T, policy PayPalWebhookTimestampPolicy) (*PayPalWebhookSignatureVerifier, time.Time) {
	t.Helper()
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	return newTestPayPalWebhookVerifierWithReplayPolicy(t, policy, PayPalWebhookReplayPolicy{
		Name: "test-unqualified-replay", Retention: 5*time.Minute + 30*time.Second, Capacity: 4,
	}, now), now
}

func newTestPayPalWebhookVerifierAt(t *testing.T, policy PayPalWebhookTimestampPolicy, now time.Time) *PayPalWebhookSignatureVerifier {
	t.Helper()
	return newTestPayPalWebhookVerifierWithReplayPolicy(t, policy, PayPalWebhookReplayPolicy{
		Name: "test-unqualified-replay", Retention: 5*time.Minute + 30*time.Second, Capacity: 4,
	}, now)
}

func newTestPayPalWebhookVerifierWithReplayPolicy(t *testing.T, policy PayPalWebhookTimestampPolicy, replayPolicy PayPalWebhookReplayPolicy, now time.Time) *PayPalWebhookSignatureVerifier {
	t.Helper()
	verifier, err := NewPayPalWebhookSignatureVerifier(policy, replayPolicy, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewPayPalWebhookSignatureVerifier(policy=%+v, replay=%+v) error = %v, want nil", policy, replayPolicy, err)
	}
	return verifier
}
