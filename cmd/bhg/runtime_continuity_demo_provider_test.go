package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
)

const continuityDemoTestStoreID = "pp-00000000000000000000000000000071"

type continuityDemoTestProvider struct {
	repository agentcontext.ContinuityRepository
	err        error
	calls      int
}

func (provider *continuityDemoTestProvider) FixedSyntheticContinuityDemoRepository() (agentcontext.ContinuityRepository, error) {
	provider.calls++
	return provider.repository, provider.err
}

type continuityDemoTestRepository struct {
	snapshotCalls int
}

func (repository *continuityDemoTestRepository) Snapshot(context.Context) (agentcontext.ContinuityRepositorySnapshot, error) {
	repository.snapshotCalls++
	return agentcontext.ContinuityRepositorySnapshot{
		StoreID: continuityDemoTestStoreID,
		Items:   []agentcontext.ContinuityItem{fixedContinuityDemoTestItem()},
	}, nil
}

func fixedContinuityDemoTestItem() agentcontext.ContinuityItem {
	const (
		sourceText = "Synthetic workshop note: The community room is booked for Thursday at 4:00 for the planning session."
		quote      = "The community room is booked for Thursday at 4:00 for the planning session."
		messageRef = "synth-continuity-room-booking-record-001"
	)
	source := []byte(sourceText)
	quoted := []byte(quote)
	message := append([]byte(messageRef+"\n"), source...)
	digest := func(content []byte) string {
		sum := sha256.Sum256(content)
		return hex.EncodeToString(sum[:])
	}
	start := bytes.Index(source, quoted)
	return agentcontext.ContinuityItem{
		ID:   "ctx-00000000000000000000000000000071",
		Kind: "note",
		Versions: []agentcontext.ContinuityVersion{{
			Number: 1, Title: "Community room planning note", Body: quote,
			SavedAt: time.Date(2026, time.November, 12, 12, 0, 0, 0, time.UTC),
			Provenance: &agentcontext.ContinuityProvenance{
				SourceID: "synth-continuity-room-booking-001", SourceKind: "synthetic",
				SourceRef: "synth-continuity-room-booking-source-001", MessageRef: messageRef,
				SourceSHA256: digest(source), MessageSHA256: digest(message),
				StartByte: start, EndByte: start + len(quoted), QuoteSHA256: digest(quoted),
				CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
			},
		}},
	}
}

func (*continuityDemoTestRepository) Create(context.Context, string, uint64, agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error) {
	return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
}

func (*continuityDemoTestRepository) Revise(context.Context, string, uint64, string, agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
}

func (*continuityDemoTestRepository) Correct(context.Context, string, uint64, string, int, bool, agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
}

func (*continuityDemoTestRepository) Forget(context.Context, string, uint64, string, int, bool) (agentcontext.ContinuityForgetOutcome, error) {
	return agentcontext.ContinuityForgetOutcome{}, agentcontext.ErrContinuityInvalid
}

type continuityDemoTestAuthorizer struct {
	verified bool
}

func (authorizer *continuityDemoTestAuthorizer) SecurityBoundaryStatus() api.SecurityBoundaryStatus {
	return api.SecurityBoundaryStatus{
		RuntimeMode: "windows-packaged-broker", SameUserProcessIsolation: "qualified",
		OwnerVerification: "qualified", SensitiveAuthorizationAvailable: true,
	}
}

func (authorizer *continuityDemoTestAuthorizer) AuthorizeSensitiveAction(context.Context, *http.Request) error {
	if !authorizer.verified {
		return errors.New("synthetic owner verification is pending")
	}
	return nil
}

func TestFixedSyntheticContinuityDemoProviderIsReadOnlyUntilOwnerVerification(t *testing.T) {
	t.Parallel()
	provider := &continuityDemoTestProvider{repository: &continuityDemoTestRepository{}}
	repository, err := fixedSyntheticContinuityDemoRepositoryFrom(provider)
	if err != nil {
		t.Fatalf("fixedSyntheticContinuityDemoRepositoryFrom(provider) error = %v, want repository", err)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls after protected composition = %d, want 1", provider.calls)
	}

	authorizer := &continuityDemoTestAuthorizer{}
	handler := newContinuityDemoTestHandler(t, authorizer)
	if err := api.ConfigureContinuityRepository(handler, repository); err != nil {
		t.Fatalf("configure provider-backed fixed demo repository: %v", err)
	}

	read := continuityDemoTestRequest(handler)
	if read.Code != http.StatusConflict || !strings.Contains(read.Body.String(), "sensitive owner action could not be verified") {
		t.Fatalf("GET /api/v1/continuity/items before owner verification = %d body %s, want owner-auth 409", read.Code, read.Body.String())
	}
	if got := provider.repository.(*continuityDemoTestRepository).snapshotCalls; got != 0 {
		t.Fatalf("repository Snapshot calls before owner verification = %d, want 0", got)
	}

	authorizer.verified = true
	read = continuityDemoTestRequest(handler)
	if read.Code != http.StatusOK ||
		!strings.Contains(read.Body.String(), "The community room is booked for Thursday at 4:00 for the planning session.") ||
		!strings.Contains(read.Body.String(), `"source_ref":"synth-continuity-room-booking-source-001"`) ||
		!strings.Contains(read.Body.String(), `"review_state":"owner_reviewed"`) {
		t.Fatalf("GET /api/v1/continuity/items after owner verification = %d body %s, want fixed synthetic demo passage", read.Code, read.Body.String())
	}
	if got := provider.repository.(*continuityDemoTestRepository).snapshotCalls; got != 1 {
		t.Fatalf("repository Snapshot calls after owner verification = %d, want 1", got)
	}
}

func TestFixedSyntheticContinuityDemoUnavailableProviderFailsClosed(t *testing.T) {
	t.Parallel()
	repository, err := fixedSyntheticContinuityDemoRepositoryFrom(struct{}{})
	if !errors.Is(err, agentcontext.ErrContinuityRepositoryUnavailable) || repository == nil {
		t.Fatalf("fixedSyntheticContinuityDemoRepositoryFrom(missing provider) error = %v, want unavailable", err)
	}
	providerFailure := &continuityDemoTestProvider{err: errors.New("synthetic provider failure")}
	if _, err := fixedSyntheticContinuityDemoRepositoryFrom(providerFailure); !errors.Is(err, agentcontext.ErrContinuityRepositoryUnavailable) {
		t.Fatalf("fixedSyntheticContinuityDemoRepositoryFrom(failing provider) error = %v, want unavailable", err)
	}
	if _, err := fixedSyntheticContinuityDemoRepositoryFrom(&continuityDemoTestProvider{}); !errors.Is(err, agentcontext.ErrContinuityRepositoryUnavailable) {
		t.Fatalf("fixedSyntheticContinuityDemoRepositoryFrom(provider returning nil) error = %v, want unavailable", err)
	}
	var typedNilProvider *continuityDemoTestProvider
	if _, err := fixedSyntheticContinuityDemoRepositoryFrom(typedNilProvider); !errors.Is(err, agentcontext.ErrContinuityRepositoryUnavailable) {
		t.Fatalf("fixedSyntheticContinuityDemoRepositoryFrom(typed nil provider) error = %v, want unavailable", err)
	}

	authorizer := &continuityDemoTestAuthorizer{}
	handler := newContinuityDemoTestHandler(t, authorizer)
	if err := api.ConfigureContinuityRepository(handler, repository); err != nil {
		t.Fatalf("configure fail-closed unavailable demo repository: %v", err)
	}
	read := continuityDemoTestRequest(handler)
	if read.Code != http.StatusConflict {
		t.Fatalf("GET unavailable repository before owner verification = %d body %s, want owner-auth 409", read.Code, read.Body.String())
	}
	authorizer.verified = true
	read = continuityDemoTestRequest(handler)
	if read.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET unavailable repository after owner verification = %d body %s, want 503", read.Code, read.Body.String())
	}
}

func continuityDemoTestRequest(handler http.Handler) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/continuity/items", nil)
	request.Host = "127.0.0.1:8787"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func newContinuityDemoTestHandler(t *testing.T, authorizer *continuityDemoTestAuthorizer) http.Handler {
	t.Helper()
	handler, err := api.NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizer(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, authorizer,
		"127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("create owner-gated API handler: %v", err)
	}
	return handler
}
