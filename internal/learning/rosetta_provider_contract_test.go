package learning

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestSourceCapsuleCopiesExactBytesAndOmitsContentFromJSON(t *testing.T) {
	data := []byte("The current rate is USD 90 per hour.")
	capsule, err := NewSourceCapsule("source-synthetic-amendment", "text/plain; charset=utf-8", digestSourceCapsule(data), data)
	if err != nil {
		t.Fatalf("NewSourceCapsule() error = %v, want nil", err)
	}
	data[0] = 'X'
	if string(capsule.Bytes) != "The current rate is USD 90 per hour." || capsule.ByteLength != len(capsule.Bytes) {
		t.Fatalf("capsule bytes/length = %q/%d, want copied exact source bytes", capsule.Bytes, capsule.ByteLength)
	}
	encoded, err := json.Marshal(capsule)
	if err != nil {
		t.Fatalf("json.Marshal(capsule) error = %v, want nil", err)
	}
	if strings.Contains(string(encoded), "The current rate") || strings.Contains(string(encoded), "bytes") {
		t.Fatalf("JSON capsule exposed source bytes: %s", encoded)
	}
}

func TestSourceCapsuleRejectsDigestMismatch(t *testing.T) {
	_, err := NewSourceCapsule("source-synthetic", "text/plain", strings.Repeat("a", 64), []byte("synthetic source"))
	if !errors.Is(err, ErrSourceDigestMismatch) {
		t.Fatalf("NewSourceCapsule() error = %v, want ErrSourceDigestMismatch", err)
	}
}

func TestExactSourceValidatorBindsProposalToUniqueQuoteAndGrant(t *testing.T) {
	data := []byte("The current rate is USD 90 per hour.")
	request := validSourceProposalRequest(t, data)
	proposal, err := (ExactSourceValidator{}).Validate(request, ProposalCandidate{
		Predicate: " hourly rate ",
		Value:     " USD 90 per hour ",
		Quote:     "The current rate is USD 90 per hour.",
	})
	if err != nil {
		t.Fatalf("Validate(exact quote) error = %v, want nil", err)
	}
	if proposal.Predicate != "hourly rate" || proposal.Value != "USD 90 per hour" || proposal.StartByte != 0 || proposal.EndByte != len(data) ||
		proposal.SourceID != request.Source.SourceID || proposal.SourceSHA256 != request.Source.SHA256 ||
		proposal.ModelName != request.Model.Name || proposal.ModelDigest != request.Model.Digest ||
		proposal.ProviderID != request.Route.ProviderID || proposal.RouteKind != request.Route.Kind || proposal.Destination != request.Route.Destination ||
		proposal.Purpose != request.Purpose || proposal.Status != "untrusted_proposal" {
		t.Fatalf("validated proposal = %+v, want exact source/model/route/purpose-bound untrusted proposal", proposal)
	}
}

func TestExactSourceValidatorRejectsNonUniqueOrMismatchedGrant(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		data    []byte
		mutate  func(*ProposalRequest)
		wantErr error
	}{
		{
			name:    "ambiguous quote",
			data:    []byte("USD 90 per hour; USD 90 per hour"),
			wantErr: ErrInvalidProposalQuote,
		},
		{
			name:    "source digest is stale",
			data:    []byte("The current rate is USD 90 per hour."),
			mutate:  func(request *ProposalRequest) { request.Source.SHA256 = strings.Repeat("b", 64) },
			wantErr: ErrSourceDigestMismatch,
		},
		{
			name:    "destination differs from grant",
			data:    []byte("The current rate is USD 90 per hour."),
			mutate:  func(request *ProposalRequest) { request.Route.Destination = "http://127.0.0.1:11435" },
			wantErr: ErrProposalGrantMismatch,
		},
		{
			name:    "purpose differs from grant",
			data:    []byte("The current rate is USD 90 per hour."),
			mutate:  func(request *ProposalRequest) { request.Purpose = "summarize_source" },
			wantErr: ErrProposalGrantMismatch,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			request := validSourceProposalRequest(t, testCase.data)
			if testCase.mutate != nil {
				testCase.mutate(&request)
			}
			_, err := (ExactSourceValidator{}).Validate(request, ProposalCandidate{
				Predicate: "hourly rate",
				Value:     "USD 90 per hour",
				Quote:     "USD 90 per hour",
			})
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("Validate() error = %v, want %v", err, testCase.wantErr)
			}
		})
	}
}

func TestProviderRouteSeparatesLocalAndHostedDestinations(t *testing.T) {
	valid := []ProviderRoute{
		{ProviderID: "ollama", Kind: ProviderRouteLocal, Destination: "http://127.0.0.1:11434"},
		{ProviderID: "hosted-example", Kind: ProviderRouteHosted, Destination: "https://models.example.test/v1"},
	}
	for _, route := range valid {
		if err := route.Validate(); err != nil {
			t.Errorf("ProviderRoute(%+v).Validate() error = %v, want nil", route, err)
		}
	}
	invalid := []ProviderRoute{
		{ProviderID: "ollama", Kind: ProviderRouteLocal, Destination: "http://192.0.2.12:11434"},
		{ProviderID: "hosted-example", Kind: ProviderRouteHosted, Destination: "http://models.example.test/v1"},
		{ProviderID: "hosted-example", Kind: ProviderRouteHosted, Destination: "https://127.0.0.1:11434"},
		{ProviderID: "bad/provider", Kind: ProviderRouteHosted, Destination: "https://models.example.test/v1"},
		{ProviderID: "hosted-example", Kind: ProviderRouteHosted, Destination: "https://user:password@models.example.test/v1"},
	}
	for _, route := range invalid {
		if err := route.Validate(); !errors.Is(err, ErrInvalidProviderRoute) {
			t.Errorf("ProviderRoute(%+v).Validate() error = %v, want ErrInvalidProviderRoute", route, err)
		}
	}
}

func TestModelOnboardingStatesAreExplicitAndClosed(t *testing.T) {
	states := []ModelOnboardingState{
		ModelOnboardingNoModel,
		ModelOnboardingInstalledUnqualified,
		ModelOnboardingQualifiedInstalledModel,
		ModelOnboardingProviderMissing,
		ModelOnboardingKeyMissing,
		ModelOnboardingQuotaExhausted,
		ModelOnboardingOffline,
		ModelOnboardingRevoked,
	}
	for _, state := range states {
		if !state.Valid() {
			t.Errorf("ModelOnboardingState(%q).Valid() = false, want true", state)
		}
	}
	if ModelOnboardingState("provider-error-with-body").Valid() {
		t.Fatal("unknown onboarding state was accepted; want a closed vocabulary")
	}
	status := ProviderOnboardingState{
		ProviderID:  "ollama",
		RouteKind:   ProviderRouteLocal,
		State:       ModelOnboardingQualifiedInstalledModel,
		ModelName:   "qwen-local",
		ModelDigest: strings.Repeat("a", 64),
	}
	if err := status.Validate(); err != nil {
		t.Fatalf("Validate(qualified local status) error = %v, want nil", err)
	}
	status.ReasonCode = ModelOnboardingReason("raw-key-or-provider-body")
	if !errors.Is(status.Validate(), ErrInvalidProviderRoute) {
		t.Fatal("onboarding status accepted an unbounded reason code; want closed, secret-free display codes")
	}
}

func validSourceProposalRequest(t *testing.T, data []byte) ProposalRequest {
	t.Helper()
	capsule, err := NewSourceCapsule("source-synthetic-amendment", "text/plain; charset=utf-8", digestSourceCapsule(data), data)
	if err != nil {
		t.Fatalf("NewSourceCapsule() error = %v, want nil", err)
	}
	model := Model{Name: "qwen-local", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	route := ProviderRoute{ProviderID: "ollama", Kind: ProviderRouteLocal, Destination: "http://127.0.0.1:11434"}
	purpose := SourceTermProposalPurpose
	return ProposalRequest{
		Source:  capsule,
		Model:   model,
		Route:   route,
		Purpose: purpose,
		Grant: ProposalGrantBinding{
			SourceID:     capsule.SourceID,
			SourceSHA256: capsule.SHA256,
			ProviderID:   route.ProviderID,
			RouteKind:    route.Kind,
			Destination:  route.Destination,
			ModelName:    model.Name,
			ModelDigest:  model.Digest,
			Purpose:      purpose,
		},
	}
}

func digestSourceCapsule(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}
