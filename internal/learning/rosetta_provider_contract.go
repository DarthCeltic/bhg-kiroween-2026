package learning

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"strings"
	"unicode/utf8"
)

const (
	ProviderRouteLocal  ProviderRouteKind = "local"
	ProviderRouteHosted ProviderRouteKind = "hosted"

	SourceTermProposalPurpose = "propose_source_grounded_terms"
)

var (
	ErrInvalidSourceCapsule  = errors.New("source capsule is invalid")
	ErrInvalidProviderRoute  = errors.New("provider route is invalid")
	ErrProviderRouteMismatch = errors.New("provider route does not match the selected adapter")
	ErrProposalGrantMismatch = errors.New("proposal request does not match its exact grant binding")
	ErrInvalidProposalQuote  = errors.New("proposal quote is not one unique exact source span")
)

// ProviderRouteKind makes the disclosure boundary explicit. A route is fixed
// by its adapter; it is never selected from renderer-supplied input.
type ProviderRouteKind string

// ProviderRoute contains only public routing metadata. It deliberately has no
// credential, token, or secret field.
type ProviderRoute struct {
	ProviderID  string            `json:"provider_id"`
	Kind        ProviderRouteKind `json:"kind"`
	Destination string            `json:"destination"`
}

// Validate checks route shape without making a network request. The owning
// adapter must still enforce its exact configured destination at use time.
func (route ProviderRoute) Validate() error {
	if !safeProviderID(route.ProviderID) {
		return ErrInvalidProviderRoute
	}
	parsed, err := url.Parse(route.Destination)
	if err != nil || parsed == nil || parsed.User != nil || parsed.Opaque != "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Hostname() == "" {
		return ErrInvalidProviderRoute
	}

	switch route.Kind {
	case ProviderRouteLocal:
		if parsed.Scheme != "http" || parsed.Path != "" || parsed.Port() == "" {
			return ErrInvalidProviderRoute
		}
		address := net.ParseIP(parsed.Hostname())
		if address == nil || !address.IsLoopback() {
			return ErrInvalidProviderRoute
		}
	case ProviderRouteHosted:
		if parsed.Scheme != "https" {
			return ErrInvalidProviderRoute
		}
		if address := net.ParseIP(parsed.Hostname()); address != nil && address.IsLoopback() {
			return ErrInvalidProviderRoute
		}
	default:
		return ErrInvalidProviderRoute
	}
	return nil
}

// SourceCapsule carries exactly one selected source. Bytes are omitted from
// JSON so the capsule cannot accidentally become a source-disclosure API.
type SourceCapsule struct {
	SourceID    string `json:"source_id"`
	SHA256      string `json:"sha256"`
	ContentType string `json:"content_type"`
	ByteLength  int    `json:"byte_length"`
	Bytes       []byte `json:"-"`
}

// NewSourceCapsule copies the selected text bytes and verifies their digest.
func NewSourceCapsule(sourceID, contentType, expectedSHA256 string, data []byte) (SourceCapsule, error) {
	if strings.TrimSpace(sourceID) == "" || len(sourceID) > 200 || strings.TrimSpace(contentType) == "" || len(contentType) > 120 {
		return SourceCapsule{}, ErrInvalidSourceCapsule
	}
	if len(data) == 0 || len(data) > MaxLocalAnalysisBytes || !utf8.Valid(data) {
		return SourceCapsule{}, ErrSourceTooLarge
	}
	digest := sha256.Sum256(data)
	actualSHA256 := hex.EncodeToString(digest[:])
	if !isSHA256(expectedSHA256) || !strings.EqualFold(actualSHA256, expectedSHA256) {
		return SourceCapsule{}, ErrSourceDigestMismatch
	}
	return SourceCapsule{
		SourceID:    sourceID,
		SHA256:      actualSHA256,
		ContentType: contentType,
		ByteLength:  len(data),
		Bytes:       bytes.Clone(data),
	}, nil
}

// ProposalCandidate is untrusted adapter output before exact-source checks.
type ProposalCandidate struct {
	Predicate string `json:"predicate"`
	Value     string `json:"value"`
	Quote     string `json:"quote"`
}

// ProposalGrantBinding is the non-secret identity covered by a one-use grant.
// It is a comparison value, not a permission receipt or grant issuer.
type ProposalGrantBinding struct {
	SourceID     string
	SourceSHA256 string
	ProviderID   string
	RouteKind    ProviderRouteKind
	Destination  string
	ModelName    string
	ModelDigest  string
	Purpose      string
}

// ProposalRequest binds one source, model, route, destination, and purpose to
// the same identity represented by the caller's grant.
type ProposalRequest struct {
	Source  SourceCapsule
	Model   Model
	Route   ProviderRoute
	Purpose string
	Grant   ProposalGrantBinding
}

// Validate verifies source integrity and exact agreement with the grant
// identity. It does not itself authenticate the grant or grant permission.
func (request ProposalRequest) Validate() error {
	if request.Source.SourceID == "" || request.Source.ByteLength != len(request.Source.Bytes) ||
		strings.TrimSpace(request.Source.ContentType) == "" || request.Source.ByteLength == 0 ||
		request.Source.ByteLength > MaxLocalAnalysisBytes || !utf8.Valid(request.Source.Bytes) || !isSHA256(request.Source.SHA256) {
		return ErrInvalidSourceCapsule
	}
	digest := sha256.Sum256(request.Source.Bytes)
	if !strings.EqualFold(hex.EncodeToString(digest[:]), request.Source.SHA256) {
		return ErrSourceDigestMismatch
	}
	if err := request.Route.Validate(); err != nil {
		return err
	}
	if request.Model.Name == "" || !isSHA256(request.Model.Digest) || strings.TrimSpace(request.Purpose) == "" {
		return ErrProposalGrantMismatch
	}
	grant := request.Grant
	if grant.SourceID != request.Source.SourceID || !strings.EqualFold(grant.SourceSHA256, request.Source.SHA256) ||
		grant.ProviderID != request.Route.ProviderID || grant.RouteKind != request.Route.Kind || grant.Destination != request.Route.Destination ||
		grant.ModelName != request.Model.Name || !strings.EqualFold(grant.ModelDigest, request.Model.Digest) || grant.Purpose != request.Purpose {
		return ErrProposalGrantMismatch
	}
	return nil
}

// SourceValidator converts untrusted provider output into an exact-source,
// still-untrusted proposal. Implementations must be shared by adapters.
type SourceValidator interface {
	Validate(ProposalRequest, ProposalCandidate) (Proposal, error)
}

// ExactSourceValidator checks digest, quote uniqueness, byte offsets, and
// lexical marker status without asserting that the value is semantically true.
type ExactSourceValidator struct{}

func (ExactSourceValidator) Validate(request ProposalRequest, candidate ProposalCandidate) (Proposal, error) {
	if err := request.Validate(); err != nil {
		return Proposal{}, err
	}
	if !safeProposalText(candidate.Predicate, 120) || !safeProposalText(candidate.Value, 1000) || !safeProposalText(candidate.Quote, 2048) {
		return Proposal{}, ErrModelOutputSchema
	}
	quote := []byte(candidate.Quote)
	start := bytes.Index(request.Source.Bytes, quote)
	if start < 0 || bytes.Index(request.Source.Bytes[start+1:], quote) >= 0 {
		return Proposal{}, ErrInvalidProposalQuote
	}
	end := start + len(quote)
	return Proposal{
		Predicate:        strings.TrimSpace(candidate.Predicate),
		Value:            strings.TrimSpace(candidate.Value),
		Quote:            candidate.Quote,
		ValueCheckStatus: CheckProposalValueMarkersInSource(candidate.Value, candidate.Quote, request.Source.Bytes, start, end),
		StartByte:        start,
		EndByte:          end,
		SourceID:         request.Source.SourceID,
		SourceSHA256:     request.Source.SHA256,
		ModelName:        request.Model.Name,
		ModelDigest:      strings.ToLower(request.Model.Digest),
		ProviderID:       request.Route.ProviderID,
		RouteKind:        request.Route.Kind,
		Destination:      request.Route.Destination,
		Purpose:          request.Purpose,
		Status:           "untrusted_proposal",
	}, nil
}

// ModelOnboardingState is a secret-free state label, not proof of permission.
type ModelOnboardingState string

const (
	ModelOnboardingNoModel                 ModelOnboardingState = "no_model"
	ModelOnboardingInstalledUnqualified    ModelOnboardingState = "installed_unqualified"
	ModelOnboardingQualifiedInstalledModel ModelOnboardingState = "qualified_installed_model"
	ModelOnboardingProviderMissing         ModelOnboardingState = "provider_missing"
	ModelOnboardingKeyMissing              ModelOnboardingState = "key_missing"
	ModelOnboardingQuotaExhausted          ModelOnboardingState = "quota_exhausted"
	ModelOnboardingOffline                 ModelOnboardingState = "offline"
	ModelOnboardingRevoked                 ModelOnboardingState = "revoked"
)

type ModelOnboardingReason string

const (
	ModelOnboardingReasonNone                 ModelOnboardingReason = ""
	ModelOnboardingReasonAdapterMissing       ModelOnboardingReason = "adapter_missing"
	ModelOnboardingReasonCredentialMissing    ModelOnboardingReason = "credential_missing"
	ModelOnboardingReasonQuotaExhausted       ModelOnboardingReason = "quota_exhausted"
	ModelOnboardingReasonRouteOffline         ModelOnboardingReason = "route_offline"
	ModelOnboardingReasonAuthorizationRevoked ModelOnboardingReason = "authorization_revoked"
	ModelOnboardingReasonModelUnqualified     ModelOnboardingReason = "model_unqualified"
)

// ProviderOnboardingState is safe UI state; it has no field for raw provider
// errors, access tokens, API keys, or credential material.
type ProviderOnboardingState struct {
	ProviderID  string                `json:"provider_id"`
	RouteKind   ProviderRouteKind     `json:"route_kind"`
	State       ModelOnboardingState  `json:"state"`
	ModelName   string                `json:"model_name,omitempty"`
	ModelDigest string                `json:"model_digest,omitempty"`
	ReasonCode  ModelOnboardingReason `json:"reason_code,omitempty"`
}

func (state ModelOnboardingState) Valid() bool {
	switch state {
	case ModelOnboardingNoModel, ModelOnboardingInstalledUnqualified, ModelOnboardingQualifiedInstalledModel,
		ModelOnboardingProviderMissing, ModelOnboardingKeyMissing, ModelOnboardingQuotaExhausted,
		ModelOnboardingOffline, ModelOnboardingRevoked:
		return true
	default:
		return false
	}
}

func (reason ModelOnboardingReason) Valid() bool {
	switch reason {
	case ModelOnboardingReasonNone, ModelOnboardingReasonAdapterMissing, ModelOnboardingReasonCredentialMissing,
		ModelOnboardingReasonQuotaExhausted, ModelOnboardingReasonRouteOffline,
		ModelOnboardingReasonAuthorizationRevoked, ModelOnboardingReasonModelUnqualified:
		return true
	default:
		return false
	}
}

// Validate keeps the onboarding payload to allowlisted state and reason codes;
// raw provider errors and secret material cannot be used as display copy.
func (status ProviderOnboardingState) Validate() error {
	if !safeProviderID(status.ProviderID) || !status.State.Valid() || !status.ReasonCode.Valid() {
		return ErrInvalidProviderRoute
	}
	switch status.RouteKind {
	case ProviderRouteLocal:
		if status.State == ModelOnboardingKeyMissing || status.State == ModelOnboardingQuotaExhausted {
			return ErrInvalidProviderRoute
		}
	case ProviderRouteHosted:
		if status.State == ModelOnboardingNoModel || status.State == ModelOnboardingInstalledUnqualified ||
			status.State == ModelOnboardingQualifiedInstalledModel {
			return ErrInvalidProviderRoute
		}
	default:
		return ErrInvalidProviderRoute
	}
	if status.ModelDigest != "" && !isSHA256(status.ModelDigest) {
		return ErrInvalidProviderRoute
	}
	if status.State == ModelOnboardingQualifiedInstalledModel && (status.ModelName == "" || status.ModelDigest == "") {
		return ErrInvalidProviderRoute
	}
	return nil
}

func safeProviderID(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	for _, char := range value {
		if !(char >= 'a' && char <= 'z') && !(char >= 'A' && char <= 'Z') &&
			!(char >= '0' && char <= '9') && char != '-' && char != '_' && char != '.' {
			return false
		}
	}
	return true
}

func isSHA256(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
