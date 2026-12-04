package execution

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"hash/crc32"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	PayPalWebhookVerifyOperation            = "paypal.webhooks.signature.verify.synthetic"
	PayPalWebhookVerifyEndpoint             = "POST /api/v1/execution/paypal/webhooks/signature/verify-synthetic"
	PayPalWebhookVerifyMaxBodyBytes         = 8 * 1024
	PayPalWebhookVerifyDefaultReplayEntries = 128
	PayPalWebhookVerifySyntheticWebhookID   = "SYNTHETIC-WEBHOOK-ID-001"
	PayPalWebhookVerifySyntheticCertURL     = "https://synthetic.invalid/bhg/paypal-webhook-test-cert.pem"
	PayPalWebhookVerifySyntheticClock       = "2026-11-04T12:00:00Z"
	PayPalWebhookVerifySyntheticCertSHA256  = "172461eb21693da5c014d02b5b87601fee8511555aa23fe3d2b5142fbc3a46aa"
)

const payPalWebhookVerifySyntheticCertificatePEM = `-----BEGIN CERTIFICATE-----
MIIDBDCCAeygAwIBAgIBATANBgkqhkiG9w0BAQsFADAsMSowKAYDVQQDEyFCSEcg
U3ludGhldGljIFBheVBhbCBXZWJob29rIFRlc3QwHhcNMjAwMTAxMDAwMDAwWhcN
NDAwMTAxMDAwMDAwWjAsMSowKAYDVQQDEyFCSEcgU3ludGhldGljIFBheVBhbCBX
ZWJob29rIFRlc3QwggEiMA0GCSqGSIb3DQEBAQUAA4IBDwAwggEKAoIBAQC8ACOk
H5m6n8HV3ZD5YzaLBWiGndmOkQZPgoUajVmSZ9McNxlrQfHDpjM12l9NA/B987Gl
sw05Xs5+3i83YQ6j89yiF//K+9VntsXAE2atDL5Mm5pqqjZhyIPU1wXeYEQj329r
3ntoGIOZ1ec6WtXCVU8c4up166mAG3rx0lqEoT1eWhOBU/Vqu9GrAbvuVFgypQhM
HsY5KVm6tLFTkubNCs9Q5OVUlJJJ9zmTltM/UByFgRU/cFsxY1xMXMnI+b4yLvS5
Znkp0DUuB4ASUnuAEfgjmjaIvSRS9/QKSb6Pe4Mfjn5vRcxVm2L6VGNsCiSZMUcW
UaVGiE7qUf2VEWfhAgMBAAGjMTAvMA4GA1UdDwEB/wQEAwIFoDAPBgNVHSUECDAG
BgRVHSUAMAwGA1UdEwEB/wQCMAAwDQYJKoZIhvcNAQELBQADggEBAKQjHAOvtFM9
E6ybPhJD70mo58z3vgLVpbhTntwhEf8FHLRzZ917Ogsct6SpV9A3AbSG4bYZHql+
Sf7TNEfmgAAPw/kXcgWiPZtyauJ8MO24/DO/9irX9xhMxB+R1vZbrzvsk6x3+4/X
Oxjdd4o0D2zQT3YzzNmupyGR5X3v1q87PHcUDc17a1iGdYczI21Q+e2/jF2Tijlj
jGMP8xz+RYLjVwidik07Eugs1kXhw523iNHk9sVm7x0esZtVcL7t22xdn57mfS9E
myW1BXK364aEZdXKUz5JX6PfuKEXXN2OW/1ePdW1l0OXV7+s0cf5tuudnRHWL8m2
lK2IK4hgKOg=
-----END CERTIFICATE-----`

const payPalWebhookVerifySyntheticBody = `{"fixture":"BHG-SYNTHETIC-WEBHOOK-TEST-V1","event_id":"SYNTHETIC-EVENT-001","event_type":"BHG.SYNTHETIC.WEBHOOK.TEST","resource":{"fixture_marker":"SYNTHETIC-ONLY","sequence":1}}`
const payPalWebhookVerifySyntheticSignature = "Bt0stGTEOXQ22wz2LORISMzdDxLQipyb0cVzyFJESmw3ikKlM3BRgg/Lb1OCi/lavYCR3bddeEYL2fjxfp/LrV5LWGCjbcy/RIPiKn0hYIq9aaLYn2brOaG5c8JTb55EjnnqRhLmNyAAjNSwNx4jp8o+COwzDbXrgykoTGeea9on3i7i3oXbSPdmiEBqwU5RBBkeRLqdaMbu7rOFfBj52baNIMATNds2YaKIofKH5ZXpx+wSUzbPrQzKcMs3hJRuhWOZW93wCE4y5aSdFfdVAD+Xeraf3ny6MAbtYMmoFUlP4H/TdXzcD8W8ame7CNiG0iTmFa7yB/tB2Fio4L6NAg=="

var (
	ErrPayPalWebhookVerifyConfig       = errors.New("PayPal webhook verifier configuration is invalid")
	ErrPayPalWebhookVerifyUnqualified  = errors.New("PayPal webhook timestamp policy is unqualified")
	ErrPayPalWebhookVerifyNotSynthetic = errors.New("webhook verifier accepts only its synthetic test fixture")
	ErrPayPalWebhookVerifyUnavailable  = errors.New("PayPal webhook verifier is unavailable")
	payPalWebhookVerifyTransmissionID  = regexp.MustCompile(`^SYNTHETIC-TX-[A-Z0-9-]{1,32}$`)
	payPalWebhookVerifyPolicyName      = regexp.MustCompile(`^[a-z0-9_-]{1,80}$`)
)

type PayPalWebhookTimestampPolicy struct {
	Name          string
	MaxPastAge    time.Duration
	MaxFutureSkew time.Duration
	Qualified     bool
}

type PayPalWebhookReplayPolicy struct {
	Name      string
	Retention time.Duration
	Capacity  int
	Qualified bool
}

// PayPalWebhookSignatureHeaders contains only fields used by self-verification.
// The certificate URL is compared with the pinned synthetic reference and never fetched.
type PayPalWebhookSignatureHeaders struct {
	TransmissionID        string
	TransmissionTime      string
	CertificateURL        string
	AuthAlgorithm         string
	TransmissionSignature string
}

type PayPalWebhookVerificationResult struct {
	Verdict                   string                           `json:"verdict"`
	Reason                    string                           `json:"reason"`
	SyntheticOnly             bool                             `json:"synthetic_only"`
	RawBodyRedacted           bool                             `json:"raw_body_redacted"`
	Certificate               string                           `json:"certificate"`
	CertificateSHA256         string                           `json:"certificate_sha256"`
	SigningAlgorithm          string                           `json:"signing_algorithm"`
	TimestampPolicy           PayPalWebhookTimestampPolicyView `json:"timestamp_policy"`
	ReplayPolicy              PayPalWebhookReplayPolicyView    `json:"replay_policy"`
	ExternalProviderContacted bool                             `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool                             `json:"provider_writes_attempted"`
	EventPersisted            bool                             `json:"event_persisted"`
}

type PayPalWebhookTimestampPolicyView struct {
	Name                 string `json:"name"`
	MaxPastAgeSeconds    int64  `json:"max_past_age_seconds"`
	MaxFutureSkewSeconds int64  `json:"max_future_skew_seconds"`
	Qualified            bool   `json:"qualified"`
}

type PayPalWebhookReplayPolicyView struct {
	Name             string `json:"name"`
	Scope            string `json:"scope"`
	RetentionSeconds int64  `json:"retention_seconds"`
	CapacityEntries  int    `json:"capacity_entries"`
	Qualified        bool   `json:"qualified"`
}

type PayPalWebhookSignatureVerifier struct {
	publicKey       *rsa.PublicKey
	timestampPolicy PayPalWebhookTimestampPolicy
	replayPolicy    PayPalWebhookReplayPolicy
	now             func() time.Time
	mu              sync.Mutex
	transmissions   map[string]time.Time
}

type syntheticPayPalWebhookEnvelope struct {
	Fixture   string `json:"fixture"`
	EventID   string `json:"event_id"`
	EventType string `json:"event_type"`
	Resource  struct {
		FixtureMarker string `json:"fixture_marker"`
		Sequence      int    `json:"sequence"`
	} `json:"resource"`
}

// NewPayPalWebhookSignatureVerifier builds an offline verifier using the
// pinned synthetic certificate. Timestamp acceptance is always caller-injected.
func NewPayPalWebhookSignatureVerifier(policy PayPalWebhookTimestampPolicy, replayPolicy PayPalWebhookReplayPolicy, now func() time.Time) (*PayPalWebhookSignatureVerifier, error) {
	if policy.Qualified || replayPolicy.Qualified {
		return nil, ErrPayPalWebhookVerifyUnqualified
	}
	if !validPayPalWebhookTimestampPolicy(policy) || !validPayPalWebhookReplayPolicy(replayPolicy) || now == nil {
		return nil, ErrPayPalWebhookVerifyConfig
	}
	block, _ := pem.Decode([]byte(payPalWebhookVerifySyntheticCertificatePEM))
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, ErrPayPalWebhookVerifyConfig
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, ErrPayPalWebhookVerifyConfig
	}
	certificateDigest := sha256.Sum256(certificate.Raw)
	if hex.EncodeToString(certificateDigest[:]) != PayPalWebhookVerifySyntheticCertSHA256 {
		return nil, ErrPayPalWebhookVerifyConfig
	}
	publicKey, ok := certificate.PublicKey.(*rsa.PublicKey)
	if !ok || publicKey.N.BitLen() != 2048 {
		return nil, ErrPayPalWebhookVerifyConfig
	}
	certificateTime := now().UTC()
	if certificateTime.Before(certificate.NotBefore) || certificateTime.After(certificate.NotAfter) {
		return nil, ErrPayPalWebhookVerifyConfig
	}
	return &PayPalWebhookSignatureVerifier{
		publicKey: publicKey, timestampPolicy: policy, replayPolicy: replayPolicy, now: now,
		transmissions: make(map[string]time.Time, replayPolicy.Capacity),
	}, nil
}

// NewSyntheticPayPalWebhookSignatureVerifier pins a fixed test clock and an
// explicitly unqualified demonstration window. It is not a production replay policy.
func NewSyntheticPayPalWebhookSignatureVerifier() (*PayPalWebhookSignatureVerifier, error) {
	fixedClock, err := time.Parse(time.RFC3339, PayPalWebhookVerifySyntheticClock)
	if err != nil {
		return nil, ErrPayPalWebhookVerifyConfig
	}
	policy := PayPalWebhookTimestampPolicy{
		Name: "synthetic-fixed-test-window-unqualified", MaxPastAge: 5 * time.Minute,
		MaxFutureSkew: 30 * time.Second, Qualified: false,
	}
	replayPolicy := PayPalWebhookReplayPolicy{
		Name: "synthetic-in-session-replay-demo-unqualified", Retention: 5*time.Minute + 30*time.Second,
		Capacity: PayPalWebhookVerifyDefaultReplayEntries, Qualified: false,
	}
	return NewPayPalWebhookSignatureVerifier(policy, replayPolicy, func() time.Time { return fixedClock })
}

func validPayPalWebhookTimestampPolicy(policy PayPalWebhookTimestampPolicy) bool {
	return payPalWebhookVerifyPolicyName.MatchString(policy.Name) && !policy.Qualified && policy.MaxPastAge > 0 && policy.MaxPastAge <= 24*time.Hour &&
		policy.MaxFutureSkew >= 0 && policy.MaxFutureSkew <= time.Hour && policy.MaxPastAge+policy.MaxFutureSkew <= 25*time.Hour
}

func validPayPalWebhookReplayPolicy(policy PayPalWebhookReplayPolicy) bool {
	return payPalWebhookVerifyPolicyName.MatchString(policy.Name) && !policy.Qualified && policy.Retention > 0 &&
		policy.Retention <= 25*time.Hour && policy.Capacity > 0 && policy.Capacity <= 1024
}

// Verify checks the exact received bytes. It never parses and reserializes the
// message before calculating CRC32 or constructing PayPal's signing string.
func (verifier *PayPalWebhookSignatureVerifier) Verify(ctx context.Context, rawBody []byte, headers PayPalWebhookSignatureHeaders) (PayPalWebhookVerificationResult, error) {
	if verifier == nil || verifier.publicKey == nil || verifier.now == nil || !validPayPalWebhookTimestampPolicy(verifier.timestampPolicy) ||
		!validPayPalWebhookReplayPolicy(verifier.replayPolicy) || verifier.transmissions == nil {
		return PayPalWebhookVerificationResult{}, ErrPayPalWebhookVerifyUnavailable
	}
	if ctx == nil || ctx.Err() != nil {
		return PayPalWebhookVerificationResult{}, ErrPayPalWebhookVerifyUnavailable
	}
	if len(rawBody) == 0 || len(rawBody) > PayPalWebhookVerifyMaxBodyBytes {
		return verifier.invalid("invalid_synthetic_body"), nil
	}
	if !bytes.Contains(rawBody, []byte(`"fixture":"BHG-SYNTHETIC-WEBHOOK-TEST-V1"`)) {
		return PayPalWebhookVerificationResult{}, ErrPayPalWebhookVerifyNotSynthetic
	}
	if reason := validatePayPalWebhookSyntheticBody(rawBody); reason != "" {
		return verifier.invalid(reason), nil
	}
	transmissionTime, signature, reason := verifier.validateHeaders(headers)
	if reason != "" {
		return verifier.invalid(reason), nil
	}
	now := verifier.now().UTC()
	if transmissionTime.Before(now.Add(-verifier.timestampPolicy.MaxPastAge)) || transmissionTime.After(now.Add(verifier.timestampPolicy.MaxFutureSkew)) {
		return verifier.invalid("timestamp_outside_unqualified_synthetic_window"), nil
	}
	crc := crc32.ChecksumIEEE(rawBody)
	// PayPal's official sample constructs this exact separator-delimited string
	// without a trailing semicolon: transmission ID, time, configured webhook ID, decimal CRC32.
	signingString := payPalWebhookSigningString(headers, crc)
	digest := sha256.Sum256([]byte(signingString))
	if err := rsa.VerifyPKCS1v15(verifier.publicKey, crypto.SHA256, digest[:], signature); err != nil {
		return verifier.invalid("signature_or_raw_body_mismatch"), nil
	}
	if ctx.Err() != nil {
		return PayPalWebhookVerificationResult{}, ErrPayPalWebhookVerifyUnavailable
	}
	switch verifier.rememberTransmission(headers.TransmissionID, now) {
	case "duplicate":
		return verifier.invalid("duplicate_transmission_refused"), nil
	case "full":
		return verifier.invalid("in_session_replay_cache_full"), nil
	default:
		return verifier.result("verified", "signature_valid_and_transmission_new"), nil
	}
}

func payPalWebhookSigningString(headers PayPalWebhookSignatureHeaders, rawBodyCRC32 uint32) string {
	return fmt.Sprintf("%s|%s|%s|%s", headers.TransmissionID, headers.TransmissionTime, PayPalWebhookVerifySyntheticWebhookID, strconv.FormatUint(uint64(rawBodyCRC32), 10))
}

// VerifySyntheticFixture supports only fixed local variants. The API never
// accepts event content or signature headers from the caller.
func (verifier *PayPalWebhookSignatureVerifier) VerifySyntheticFixture(ctx context.Context, variant string) (PayPalWebhookVerificationResult, error) {
	body := []byte(payPalWebhookVerifySyntheticBody)
	headers := PayPalWebhookSignatureHeaders{
		TransmissionID: "SYNTHETIC-TX-0001", TransmissionTime: PayPalWebhookVerifySyntheticClock,
		CertificateURL: PayPalWebhookVerifySyntheticCertURL, AuthAlgorithm: "SHA256withRSA",
		TransmissionSignature: payPalWebhookVerifySyntheticSignature,
	}
	switch variant {
	case "valid":
	case "tampered_body":
		body = bytes.Replace(body, []byte(`"sequence":1`), []byte(`"sequence":2`), 1)
	case "malformed_body":
		body = body[:len(body)-1]
	case "tampered_signature":
		signature, err := base64.StdEncoding.Strict().DecodeString(headers.TransmissionSignature)
		if err != nil || len(signature) == 0 {
			return PayPalWebhookVerificationResult{}, ErrPayPalWebhookVerifyConfig
		}
		signature[0] ^= 0x01
		headers.TransmissionSignature = base64.StdEncoding.EncodeToString(signature)
	default:
		return PayPalWebhookVerificationResult{}, ErrPayPalWebhookVerifyNotSynthetic
	}
	return verifier.Verify(ctx, body, headers)
}

func validatePayPalWebhookSyntheticBody(rawBody []byte) string {
	var envelope syntheticPayPalWebhookEnvelope
	if err := strictjson.Decode(rawBody, &envelope); err != nil {
		return "malformed_synthetic_body"
	}
	if envelope.Fixture != "BHG-SYNTHETIC-WEBHOOK-TEST-V1" || envelope.EventID != "SYNTHETIC-EVENT-001" ||
		envelope.EventType != "BHG.SYNTHETIC.WEBHOOK.TEST" || envelope.Resource.FixtureMarker != "SYNTHETIC-ONLY" ||
		envelope.Resource.Sequence < 0 || envelope.Resource.Sequence > 1000000 {
		return "synthetic_fixture_envelope_mismatch"
	}
	return ""
}

func (verifier *PayPalWebhookSignatureVerifier) validateHeaders(headers PayPalWebhookSignatureHeaders) (time.Time, []byte, string) {
	if !payPalWebhookVerifyTransmissionID.MatchString(headers.TransmissionID) || len(headers.TransmissionTime) > 64 ||
		headers.CertificateURL != PayPalWebhookVerifySyntheticCertURL || headers.AuthAlgorithm != "SHA256withRSA" ||
		len(headers.TransmissionSignature) == 0 || len(headers.TransmissionSignature) > 1024 {
		return time.Time{}, nil, "invalid_transmission_header"
	}
	transmissionTime, err := time.Parse(time.RFC3339, headers.TransmissionTime)
	if err != nil || transmissionTime.UTC().Format(time.RFC3339) != headers.TransmissionTime {
		return time.Time{}, nil, "invalid_transmission_time_header"
	}
	signature, err := base64.StdEncoding.Strict().DecodeString(headers.TransmissionSignature)
	if err != nil || len(signature) != verifier.publicKey.Size() {
		return time.Time{}, nil, "invalid_transmission_signature_header"
	}
	return transmissionTime.UTC(), signature, ""
}

func (verifier *PayPalWebhookSignatureVerifier) rememberTransmission(transmissionID string, now time.Time) string {
	verifier.mu.Lock()
	defer verifier.mu.Unlock()
	for existingID, receivedAt := range verifier.transmissions {
		if now.Sub(receivedAt) >= verifier.replayPolicy.Retention {
			delete(verifier.transmissions, existingID)
		}
	}
	if _, duplicate := verifier.transmissions[transmissionID]; duplicate {
		return "duplicate"
	}
	if len(verifier.transmissions) >= verifier.replayPolicy.Capacity {
		return "full"
	}
	verifier.transmissions[transmissionID] = now
	return "accepted"
}

func (verifier *PayPalWebhookSignatureVerifier) invalid(reason string) PayPalWebhookVerificationResult {
	return verifier.result("invalid", reason)
}

func (verifier *PayPalWebhookSignatureVerifier) result(verdict, reason string) PayPalWebhookVerificationResult {
	return PayPalWebhookVerificationResult{
		Verdict: verdict, Reason: reason, SyntheticOnly: true, RawBodyRedacted: true,
		Certificate: "pinned_synthetic_fixture_certificate", CertificateSHA256: PayPalWebhookVerifySyntheticCertSHA256,
		SigningAlgorithm: "SHA256withRSA",
		TimestampPolicy: PayPalWebhookTimestampPolicyView{
			Name:                 verifier.timestampPolicy.Name,
			MaxPastAgeSeconds:    int64(verifier.timestampPolicy.MaxPastAge / time.Second),
			MaxFutureSkewSeconds: int64(verifier.timestampPolicy.MaxFutureSkew / time.Second), Qualified: verifier.timestampPolicy.Qualified,
		},
		ReplayPolicy: PayPalWebhookReplayPolicyView{
			Name: verifier.replayPolicy.Name, Scope: "bounded_in_process_session_memory",
			RetentionSeconds: int64(verifier.replayPolicy.Retention / time.Second),
			CapacityEntries:  verifier.replayPolicy.Capacity, Qualified: verifier.replayPolicy.Qualified,
		},
		ExternalProviderContacted: false, ProviderWritesAttempted: false, EventPersisted: false,
	}
}
