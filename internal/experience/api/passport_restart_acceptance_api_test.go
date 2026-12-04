package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/go-webauthn/webauthn/protocol"
)

const passportRestartAcceptanceTestPackageFamily = "DarthCeltic.BHG_acceptance"

func TestPassportRestartAcceptanceCitationBindsCompleteReviewedMessageBytes(t *testing.T) {
	provenance := passportRestartAcceptanceProvenance()
	message := []byte(passportRestartAcceptanceMessageText)
	if provenance.StartByte < 0 || provenance.EndByte > len(message) || provenance.EndByte <= provenance.StartByte {
		t.Fatalf("passportRestartAcceptanceProvenance() range = %d-%d for %d message bytes; want a valid nonempty range", provenance.StartByte, provenance.EndByte, len(message))
	}
	quote := string(message[provenance.StartByte:provenance.EndByte])
	if quote != passportRestartAcceptanceQuote || provenance.StartByte != 26 || provenance.EndByte != 54 {
		t.Fatalf("passportRestartAcceptanceProvenance() quote/range = %q at %d-%d; want %q at 26-54", quote, provenance.StartByte, provenance.EndByte, passportRestartAcceptanceQuote)
	}
	sourceDigest := sha256.Sum256([]byte(passportRestartAcceptanceSourceText))
	messageDigest := sha256.Sum256(message)
	quoteDigest := sha256.Sum256(message[provenance.StartByte:provenance.EndByte])
	if provenance.SourceSHA256 != hex.EncodeToString(sourceDigest[:]) ||
		provenance.MessageSHA256 != hex.EncodeToString(messageDigest[:]) ||
		provenance.QuoteSHA256 != hex.EncodeToString(quoteDigest[:]) {
		t.Fatalf("passportRestartAcceptanceProvenance() digests = source %s, message %s, quote %s; want hashes of the exact fixture bytes", provenance.SourceSHA256, provenance.MessageSHA256, provenance.QuoteSHA256)
	}
}

func TestPassportRestartAcceptanceRequiresVerifiedPackageAndExactFamily(t *testing.T) {
	repository := newPassportRestartAcceptanceTestRepository()
	handler, _ := newPassportRestartAcceptanceTestHandler(t, repository, &passportRestartAcceptanceTestCeremony{})

	for _, test := range []struct {
		name        string
		packageName string
		wantStatus  int
	}{
		{name: "no verified package context", wantStatus: http.StatusForbidden},
		{name: "wrong package family", packageName: "DarthCeltic.BHG_other", wantStatus: http.StatusForbidden},
		{name: "verified exact package family", packageName: passportRestartAcceptanceTestPackageFamily, wantStatus: http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, passportRestartAcceptanceBasePath+"/status", nil)
			if test.packageName != "" {
				request = withPassportRestartAcceptancePackage(request, test.packageName)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantStatus {
				t.Fatalf("status request = %d %s, want %d", response.Code, response.Body.String(), test.wantStatus)
			}
			if test.wantStatus == http.StatusOK && !strings.Contains(response.Body.String(), `"qualification":"synthetic_only_unqualified"`) {
				t.Fatalf("acceptance status = %s; want explicit unqualified synthetic status", response.Body.String())
			}
		})
	}
	if repository.snapshotCalls != 0 {
		t.Fatalf("package-gated status read the store %d times; want no store read", repository.snapshotCalls)
	}
}

func TestPassportRestartAcceptanceRequiresFreshExactActionAndRejectsInvalidProof(t *testing.T) {
	repository := newPassportRestartAcceptanceTestRepository()
	ceremony := &passportRestartAcceptanceTestCeremony{}
	handler, _ := newPassportRestartAcceptanceTestHandler(t, repository, ceremony)

	optionsRequest := httptest.NewRequest(http.MethodPost, passportRestartAcceptanceBasePath+"/options", strings.NewReader(`{"confirm_exact_action":false}`))
	optionsRequest = withPassportRestartAcceptancePackage(optionsRequest, passportRestartAcceptanceTestPackageFamily)
	optionsRequest.Header.Set("Content-Type", "application/json")
	optionsResponse := httptest.NewRecorder()
	handler.ServeHTTP(optionsResponse, optionsRequest)
	if optionsResponse.Code != http.StatusBadRequest {
		t.Fatalf("unreviewed options = %d %s, want 400", optionsResponse.Code, optionsResponse.Body.String())
	}
	if len(ceremony.begun) != 0 {
		t.Fatal("unreviewed options opened an authenticator challenge")
	}

	optionsRequest = httptest.NewRequest(http.MethodPost, passportRestartAcceptanceBasePath+"/options", strings.NewReader(`{"confirm_exact_action":true}`))
	optionsRequest = withPassportRestartAcceptancePackage(optionsRequest, passportRestartAcceptanceTestPackageFamily)
	optionsRequest.Header.Set("Content-Type", "application/json")
	optionsResponse = httptest.NewRecorder()
	handler.ServeHTTP(optionsResponse, optionsRequest)
	if optionsResponse.Code != http.StatusCreated {
		t.Fatalf("reviewed options = %d %s, want 201", optionsResponse.Code, optionsResponse.Body.String())
	}
	var options ownerauth.ActionOptions
	if err := json.Unmarshal(optionsResponse.Body.Bytes(), &options); err != nil {
		t.Fatalf("decode exact action options: %v", err)
	}
	if options.Action.ActionID != "bhg.synthetic.passport.restart.v1" || options.Action.Operation != "passport.synthetic_item.save" ||
		options.Action.PolicyID != "bhg.passport_restart_acceptance.v1" || options.Action.PolicyVersion != 1 ||
		options.Payload == nil || options.Evidence == nil || options.CeremonyID == "" {
		t.Fatalf("action options = %+v; want fixed action and visible payload/evidence", options)
	}
	if !strings.Contains(string(options.Payload), passportRestartAcceptanceTitle) || !strings.Contains(string(options.Evidence), "synth-passport-message-001") {
		t.Fatalf("challenge did not expose the reviewed item and source citation: %s / %s", options.Payload, options.Evidence)
	}

	var payload passportRestartAcceptancePayload
	if err := json.Unmarshal(options.Payload, &payload); err != nil {
		t.Fatalf("decode action payload: %v", err)
	}
	completeBody, err := json.Marshal(passportRestartAcceptanceCompleteRequest{
		CeremonyID: options.CeremonyID, StoreID: payload.StoreID, ExpectedRevision: payload.ExpectedRevision,
		ConfirmExactAction: true, Assertion: json.RawMessage(`{"test":true}`),
	})
	if err != nil {
		t.Fatalf("encode exact action completion: %v", err)
	}
	completeRequest := httptest.NewRequest(http.MethodPost, passportRestartAcceptanceBasePath+"/complete", strings.NewReader(string(completeBody)))
	completeRequest = withPassportRestartAcceptancePackage(completeRequest, passportRestartAcceptanceTestPackageFamily)
	completeRequest.Header.Set("Content-Type", "application/json")
	completeResponse := httptest.NewRecorder()
	handler.ServeHTTP(completeResponse, completeRequest)
	if completeResponse.Code != http.StatusConflict {
		t.Fatalf("complete exact action with test-only empty proof = %d %s, want 409", completeResponse.Code, completeResponse.Body.String())
	}
	if len(ceremony.completed) != 1 || ceremony.completed[0] != options.Action {
		t.Fatalf("completed actions = %+v; want exact action from options %+v", ceremony.completed, options.Action)
	}
	if repository.snapshot.Revision != 0 || len(repository.snapshot.Items) != 0 {
		t.Fatalf("invalid owner proof changed repository state = %+v; want empty revision 0", repository.snapshot)
	}
}

func TestPassportRestartAcceptancePersistsExactActionAndRejectsReplay(t *testing.T) {
	repository := newPassportRestartAcceptanceTestRepository()
	ceremony := &passportRestartAcceptanceTestCeremony{acceptValidSyntheticProof: true}
	handler, _ := newPassportRestartAcceptanceTestHandler(t, repository, ceremony)

	optionsRequest := httptest.NewRequest(http.MethodPost, passportRestartAcceptanceBasePath+"/options", strings.NewReader(`{"confirm_exact_action":true}`))
	optionsRequest = withPassportRestartAcceptancePackage(optionsRequest, passportRestartAcceptanceTestPackageFamily)
	optionsRequest.Header.Set("Content-Type", "application/json")
	optionsResponse := httptest.NewRecorder()
	handler.ServeHTTP(optionsResponse, optionsRequest)
	if optionsResponse.Code != http.StatusCreated {
		t.Fatalf("reviewed options = %d %s, want 201", optionsResponse.Code, optionsResponse.Body.String())
	}
	var options ownerauth.ActionOptions
	if err := json.Unmarshal(optionsResponse.Body.Bytes(), &options); err != nil {
		t.Fatalf("decode exact action options: %v", err)
	}
	var payload passportRestartAcceptancePayload
	if err := json.Unmarshal(options.Payload, &payload); err != nil {
		t.Fatalf("decode exact action payload: %v", err)
	}

	complete := func() *httptest.ResponseRecorder {
		body, err := json.Marshal(passportRestartAcceptanceCompleteRequest{
			CeremonyID: options.CeremonyID, StoreID: payload.StoreID, ExpectedRevision: payload.ExpectedRevision,
			ConfirmExactAction: true, Assertion: json.RawMessage(`{"test":true}`),
		})
		if err != nil {
			t.Fatalf("encode exact action completion: %v", err)
		}
		request := httptest.NewRequest(http.MethodPost, passportRestartAcceptanceBasePath+"/complete", strings.NewReader(string(body)))
		request = withPassportRestartAcceptancePackage(request, passportRestartAcceptanceTestPackageFamily)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	response := complete()
	if response.Code != http.StatusCreated {
		t.Fatalf("complete exact synthetic action = %d %s, want 201", response.Code, response.Body.String())
	}
	var result passportRestartAcceptanceResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode exact action result: %v", err)
	}
	if result.PassportActionID != "bhg.synthetic.passport.restart.v1" || result.Snapshot.Revision != 1 ||
		len(result.Snapshot.Items) != 1 || !matchesPassportRestartAcceptanceItem(result.Snapshot.Items[0]) ||
		result.ActionEvidence.ActionSHA256 == "" || result.ActionEvidence.ChallengeID != options.CeremonyID ||
		result.ActionEvidence.CredentialSHA256 == "" || result.ActionEvidence.VerifiedAt.IsZero() {
		t.Fatalf("synthetic exact action result = %+v; want one fixed item with matching redacted evidence", result)
	}
	if replay := complete(); replay.Code != http.StatusConflict {
		t.Fatalf("replayed owner challenge = %d %s; want 409", replay.Code, replay.Body.String())
	}
	if repository.snapshot.Revision != 1 || len(repository.snapshot.Items) != 1 ||
		!matchesPassportRestartAcceptanceItem(repository.snapshot.Items[0]) {
		t.Fatalf("replay changed repository state = %+v; want the original single saved item", repository.snapshot)
	}
}

func TestPassportRestartAcceptanceReadbackRejectsMissingOrMismatchedOwnerSession(t *testing.T) {
	repository := newPassportRestartAcceptanceTestRepository()
	item, _, err := repository.Create(context.Background(), "passport-acceptance-test-store", 0, passportRestartAcceptanceInput())
	if err != nil || !matchesPassportRestartAcceptanceItem(item) {
		t.Fatalf("seed exact test item = %+v, %v", item, err)
	}
	handler, _ := newPassportRestartAcceptanceTestHandler(t, repository, &passportRestartAcceptanceTestCeremony{})

	request := httptest.NewRequest(http.MethodGet, passportRestartAcceptanceBasePath+"/readback", nil)
	request = withPassportRestartAcceptancePackage(request, passportRestartAcceptanceTestPackageFamily)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("readback without owner session = %d %s; want 401", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, passportRestartAcceptanceBasePath+"/readback", nil)
	request = withPassportRestartAcceptancePackage(request, passportRestartAcceptanceTestPackageFamily)
	request.AddCookie(&http.Cookie{Name: ownerSessionCookieName, Value: "valid-test-session"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("readback with a mismatched owner identity = %d %s; want 401", response.Code, response.Body.String())
	}
	if repository.snapshotCalls != 0 {
		t.Fatalf("unauthorized readback reached the repository %d times; want no data access", repository.snapshotCalls)
	}
}

func newPassportRestartAcceptanceTestHandler(t *testing.T, repository agentcontext.ContinuityRepository, ceremony *passportRestartAcceptanceTestCeremony) (http.Handler, *Handler) {
	t.Helper()
	h := &Handler{
		ownerVerification: ceremony,
		ownerSessions:     passportRestartAcceptanceTestSessions{},
	}
	mux := http.NewServeMux()
	registerPassportRestartAcceptanceRoutes(mux, h)
	wrapped := &closeableHandler{Handler: mux, api: h}
	if err := ConfigurePassportRestartAcceptance(wrapped, repository, "synthetic-owner", passportRestartAcceptanceTestPackageFamily); err != nil {
		t.Fatalf("ConfigurePassportRestartAcceptance(): %v", err)
	}
	return wrapped, h
}

func withPassportRestartAcceptancePackage(request *http.Request, packageFamily string) *http.Request {
	return request.WithContext(verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(request.Context(), verifiedtransport.PackagedBrokerPipeClient{
		PID: 91, PackageFamily: packageFamily,
	}))
}

type passportRestartAcceptanceTestSessions struct{}

func (passportRestartAcceptanceTestSessions) BeginOwnerSession(context.Context) (ownerauth.ActionOptions, error) {
	return ownerauth.ActionOptions{}, ownerauth.ErrCredentialNotEnrolled
}
func (passportRestartAcceptanceTestSessions) CompleteOwnerSession(context.Context, string, []byte) (ownerauth.OwnerSession, error) {
	return ownerauth.OwnerSession{}, ownerauth.ErrOwnerSessionRejected
}
func (passportRestartAcceptanceTestSessions) ResolveOwnerSession(_ context.Context, sessionID string) (ownerauth.OwnerSession, error) {
	if sessionID == "valid-test-session" {
		return ownerauth.OwnerSession{}, nil
	}
	return ownerauth.OwnerSession{}, ownerauth.ErrOwnerSessionRejected
}
func (passportRestartAcceptanceTestSessions) RevokeOwnerSession(context.Context, string, string) error {
	return ownerauth.ErrOwnerSessionRejected
}

type passportRestartAcceptanceTestCeremony struct {
	fixedOwnerVerificationWorkflow
	mu                        sync.Mutex
	challengeStore            *authority.OwnerChallengeStore
	challengeByID             map[string]authority.OwnerChallenge
	acceptValidSyntheticProof bool
	begun                     []authority.OwnerAction
	completed                 []authority.OwnerAction
}

func (c *passportRestartAcceptanceTestCeremony) BeginOwnerAction(_ context.Context, action authority.OwnerAction) (ownerauth.ActionOptions, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.challengeStore == nil {
		c.challengeStore = authority.NewOwnerChallengeStore()
		c.challengeByID = make(map[string]authority.OwnerChallenge)
	}
	c.begun = append(c.begun, action)
	challenge, err := c.challengeStore.Issue(action, time.Minute)
	if err != nil {
		return ownerauth.ActionOptions{}, err
	}
	challengeBytes, err := base64.RawURLEncoding.DecodeString(challenge.Challenge)
	if err != nil {
		return ownerauth.ActionOptions{}, err
	}
	c.challengeByID[challenge.ID] = challenge
	return ownerauth.ActionOptions{
		CeremonyID: challenge.ID, Action: action, ActionSHA256: challenge.ActionSHA256,
		Options: &protocol.CredentialAssertion{
			Response: protocol.PublicKeyCredentialRequestOptions{Challenge: protocol.URLEncodedBase64(challengeBytes)},
		}, ExpiresAt: challenge.ExpiresAt,
	}, nil
}

func (c *passportRestartAcceptanceTestCeremony) CompleteOwnerActionWithCommit(
	ctx context.Context, ceremonyID string, action authority.OwnerAction, assertion []byte,
	commit func(authority.VerifiedOwnerAction) error,
) (authority.VerifiedOwnerAction, error) {
	c.mu.Lock()
	challenge, challengeOK := c.challengeByID[ceremonyID]
	if !challengeOK || len(c.begun) != 1 || c.begun[0] != action || string(assertion) != `{"test":true}` {
		c.mu.Unlock()
		return authority.VerifiedOwnerAction{}, ownerauth.ErrOwnerActionRejected
	}
	c.completed = append(c.completed, action)
	validProof := c.acceptValidSyntheticProof
	challengeStore := c.challengeStore
	c.mu.Unlock()
	if validProof {
		proof, err := challengeStore.VerifyAndConsume(ctx, ceremonyID, action, assertion, apiOwnerAssertionVerifierFunc(func(_ context.Context, gotChallenge string, gotAssertion []byte) ([]byte, error) {
			if gotChallenge != challenge.Challenge || string(gotAssertion) != `{"test":true}` {
				return nil, ownerauth.ErrOwnerActionRejected
			}
			return []byte("synthetic-test-credential"), nil
		}))
		if err != nil {
			return authority.VerifiedOwnerAction{}, err
		}
		if err := commit(proof); err != nil {
			return authority.VerifiedOwnerAction{}, err
		}
		return proof, nil
	}
	if err := commit(authority.VerifiedOwnerAction{}); err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	return authority.VerifiedOwnerAction{}, nil
}

func (c *passportRestartAcceptanceTestCeremony) CancelOwnerAction(context.Context, string, authority.OwnerAction) error {
	return nil
}

type passportRestartAcceptanceTestRepository struct {
	mu            sync.Mutex
	snapshot      agentcontext.ContinuityRepositorySnapshot
	snapshotCalls int
}

func newPassportRestartAcceptanceTestRepository() *passportRestartAcceptanceTestRepository {
	return &passportRestartAcceptanceTestRepository{snapshot: agentcontext.ContinuityRepositorySnapshot{StoreID: "passport-acceptance-test-store"}}
}

func (r *passportRestartAcceptanceTestRepository) Snapshot(context.Context) (agentcontext.ContinuityRepositorySnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshotCalls++
	snapshot := r.snapshot
	snapshot.Items = append([]agentcontext.ContinuityItem(nil), r.snapshot.Items...)
	return snapshot, nil
}

func (r *passportRestartAcceptanceTestRepository) Create(_ context.Context, storeID string, revision uint64, input agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if storeID != r.snapshot.StoreID || revision != r.snapshot.Revision || len(r.snapshot.Items) != 0 {
		return agentcontext.ContinuityItem{}, r.snapshot.Revision, agentcontext.ErrContinuityStale
	}
	item := agentcontext.ContinuityItem{ID: "passport-restart-acceptance-test-item", Kind: input.Kind, Versions: []agentcontext.ContinuityVersion{{
		Number: 1, Title: input.Title, Body: input.Body, SavedAt: time.Now().UTC(), Provenance: input.Provenance,
	}}}
	r.snapshot.Items = []agentcontext.ContinuityItem{item}
	r.snapshot.Revision++
	return item, r.snapshot.Revision, nil
}

func (r *passportRestartAcceptanceTestRepository) Revise(context.Context, string, uint64, string, agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
}
func (r *passportRestartAcceptanceTestRepository) Correct(context.Context, string, uint64, string, int, bool, agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
}
func (r *passportRestartAcceptanceTestRepository) Forget(context.Context, string, uint64, string, int, bool) (agentcontext.ContinuityForgetOutcome, error) {
	return agentcontext.ContinuityForgetOutcome{}, agentcontext.ErrContinuityInvalid
}
