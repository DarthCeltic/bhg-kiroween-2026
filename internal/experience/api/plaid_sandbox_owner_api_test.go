package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPlaidSandboxRoutesUsePackagedOwnerSessionBoundary(t *testing.T) {
	want := map[string]apiRoutePolicy{
		"GET /api/v1/finance/plaid/items":                                apiRoutePackagedOwnerSessionRead,
		"GET /api/v1/finance/plaid/sandbox-credentials/status":           apiRoutePackagedOwnerSessionRead,
		"POST /api/v1/finance/plaid/sandbox-credentials/save/options":    apiRoutePackagedExactOwnerAction,
		"POST /api/v1/finance/plaid/sandbox-credentials/save/complete":   apiRoutePackagedExactOwnerAction,
		"POST /api/v1/finance/plaid/sandbox-credentials/delete/options":  apiRoutePackagedExactOwnerAction,
		"POST /api/v1/finance/plaid/sandbox-credentials/delete/complete": apiRoutePackagedExactOwnerAction,
		"POST /api/v1/finance/plaid/link-token":                          apiRoutePackagedOwnerSessionWrite,
		"POST /api/v1/finance/plaid/public-token/exchange":               apiRoutePackagedOwnerSessionWrite,
		"POST /api/v1/finance/plaid/items/{itemID}/sync":                 apiRoutePackagedOwnerSessionWrite,
		"GET /api/v1/finance/plaid/items/{itemID}/transactions":          apiRoutePackagedOwnerSessionRead,
		"POST /api/v1/finance/plaid/items/{itemID}/forget":               apiRoutePackagedOwnerSessionWrite,
	}
	for _, route := range (&Handler{}).apiRoutes() {
		if policy, ok := want[route.pattern]; ok {
			if route.policy != policy {
				t.Errorf("Plaid Sandbox route %q policy = %d, want %d", route.pattern, route.policy, policy)
			}
			delete(want, route.pattern)
		}
	}
	for pattern := range want {
		t.Errorf("Plaid Sandbox route %q is missing", pattern)
	}
}

func TestPlaidSandboxUnavailableOwnerFlowNeverCachesResponse(t *testing.T) {
	response := httptest.NewRecorder()
	(&Handler{}).plaidSandboxItems(response, httptest.NewRequest(http.MethodGet, "/api/v1/finance/plaid/items", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET unavailable Plaid item registry = %d, want 503", response.Code)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
}

func TestPlaidSandboxCredentialSlotStatusAndUnconfirmedSaveNeverCacheOrEchoFields(t *testing.T) {
	t.Parallel()
	statusResponse := httptest.NewRecorder()
	(&Handler{}).plaidSandboxCredentialStatus(statusResponse, httptest.NewRequest(http.MethodGet, "/api/v1/finance/plaid/sandbox-credentials/status", nil))
	if statusResponse.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET unavailable credential slot = %d, want 503", statusResponse.Code)
	}
	if got := statusResponse.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("credential status Cache-Control = %q, want no-store", got)
	}

	const encodedSyntheticID = "c3ludGhldGljLWNsaWVudC1pZA=="
	const encodedSyntheticSecret = "c3ludGhldGljLXNlY3JldA=="
	body := []byte(`{"client_id_base64":"` + encodedSyntheticID + `","secret_base64":"` + encodedSyntheticSecret + `","confirm_exact_sandbox_slot_save":false}`)
	saveResponse := httptest.NewRecorder()
	saveRequest := httptest.NewRequest(http.MethodPost, "/api/v1/finance/plaid/sandbox-credentials/save/options", bytes.NewReader(body))
	saveRequest.Header.Set("Content-Type", "application/json")
	(&Handler{}).beginPlaidSandboxCredentialSave(saveResponse, saveRequest)
	if saveResponse.Code != http.StatusBadRequest {
		t.Fatalf("save without exact-slot confirmation = %d, want 400", saveResponse.Code)
	}
	if got := saveResponse.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("credential save Cache-Control = %q, want no-store", got)
	}
	if strings.Contains(saveResponse.Body.String(), encodedSyntheticID) || strings.Contains(saveResponse.Body.String(), encodedSyntheticSecret) || strings.Contains(saveResponse.Body.String(), "synthetic-secret") {
		t.Fatalf("unconfirmed credential save response echoed input fields: %s", saveResponse.Body.String())
	}
}

func TestPlaidSandboxCredentialSaveAPIRejectsChangedPayloadAndConsumesExactOwnerAction(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ownerID := "bhg-owner:" + strings.Repeat("a", 64)
	vault := &plaidCredentialSlotAPIStore{records: make(map[credentialvault.Binding][]byte)}
	slot, err := execution.NewPlaidSandboxCredentialSlot(vault, ownerID)
	if err != nil {
		t.Fatalf("NewPlaidSandboxCredentialSlot(owner %s) error = %v", ownerID, err)
	}
	ceremony := &plaidCredentialSlotAPICeremony{challenges: authority.NewOwnerChallengeStore()}
	handler := &Handler{ownerVerification: ceremony, plaidSandboxCredentialSlot: slot}
	clientID := []byte("synthetic-plaid-client-id")
	secret := []byte("synthetic-plaid-sandbox-secret")
	defer clear(clientID)
	defer clear(secret)
	optionsRequest := plaidSandboxCredentialSaveOptionsRequest{ClientID: clientID, Secret: secret, Confirm: true}
	optionsBody, err := json.Marshal(optionsRequest)
	if err != nil {
		t.Fatalf("json.Marshal(save options) error = %v", err)
	}
	optionsHTTP := httptest.NewRequest(http.MethodPost, "/api/v1/finance/plaid/sandbox-credentials/save/options", bytes.NewReader(optionsBody))
	optionsHTTP.Header.Set("Content-Type", "application/json")
	optionsResponse := httptest.NewRecorder()
	handler.beginPlaidSandboxCredentialSave(optionsResponse, optionsHTTP)
	if optionsResponse.Code != http.StatusCreated {
		t.Fatalf("beginPlaidSandboxCredentialSave(exact confirmation) = %d, want %d: %s", optionsResponse.Code, http.StatusCreated, optionsResponse.Body.String())
	}
	if got := optionsResponse.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("beginPlaidSandboxCredentialSave Cache-Control = %q, want no-store", got)
	}
	if strings.Contains(optionsResponse.Body.String(), string(clientID)) || strings.Contains(optionsResponse.Body.String(), string(secret)) {
		t.Fatalf("beginPlaidSandboxCredentialSave response echoed credentials: %s", optionsResponse.Body.String())
	}
	var options ownerauth.ActionOptions
	if err := json.Unmarshal(optionsResponse.Body.Bytes(), &options); err != nil {
		t.Fatalf("json.Unmarshal(owner-action options) error = %v", err)
	}
	if options.CeremonyID == "" || options.Action.Operation != "plaid.sandbox.credential_slot.save" || options.Action.PolicyID != "plaid-sandbox-credential-slot-v1" {
		t.Fatalf("beginPlaidSandboxCredentialSave options = %+v, want a fresh exact-slot owner action", options)
	}

	changedSecret := []byte("different-synthetic-sandbox-secret")
	defer clear(changedSecret)
	changedRequest := plaidSandboxCredentialSaveCompleteRequest{
		ActionID: options.Action.ActionID, CeremonyID: options.CeremonyID,
		Assertion: json.RawMessage(`{"type":"synthetic"}`), ClientID: clientID, Secret: changedSecret,
	}
	changedBody, err := json.Marshal(changedRequest)
	if err != nil {
		t.Fatalf("json.Marshal(changed save completion) error = %v", err)
	}
	changedHTTP := httptest.NewRequest(http.MethodPost, "/api/v1/finance/plaid/sandbox-credentials/save/complete", bytes.NewReader(changedBody))
	changedHTTP.Header.Set("Content-Type", "application/json")
	changedResponse := httptest.NewRecorder()
	handler.completePlaidSandboxCredentialSave(changedResponse, changedHTTP)
	if changedResponse.Code != http.StatusConflict {
		t.Fatalf("completePlaidSandboxCredentialSave(changed payload) = %d, want %d", changedResponse.Code, http.StatusConflict)
	}
	status, err := slot.Status(ctx)
	if err != nil || status.Configured {
		t.Fatalf("credential status after changed-payload refusal = %+v, %v; want empty", status, err)
	}

	completeRequest := plaidSandboxCredentialSaveCompleteRequest{
		ActionID: options.Action.ActionID, CeremonyID: options.CeremonyID,
		Assertion: json.RawMessage(`{"type":"synthetic"}`), ClientID: clientID, Secret: secret,
	}
	completeBody, err := json.Marshal(completeRequest)
	if err != nil {
		t.Fatalf("json.Marshal(exact save completion) error = %v", err)
	}
	completeHTTP := httptest.NewRequest(http.MethodPost, "/api/v1/finance/plaid/sandbox-credentials/save/complete", bytes.NewReader(completeBody))
	completeHTTP.Header.Set("Content-Type", "application/json")
	completeResponse := httptest.NewRecorder()
	handler.completePlaidSandboxCredentialSave(completeResponse, completeHTTP)
	if completeResponse.Code != http.StatusCreated {
		t.Fatalf("completePlaidSandboxCredentialSave(exact action) = %d, want %d: %s", completeResponse.Code, http.StatusCreated, completeResponse.Body.String())
	}
	if strings.Contains(completeResponse.Body.String(), string(clientID)) || strings.Contains(completeResponse.Body.String(), string(secret)) {
		t.Fatalf("completePlaidSandboxCredentialSave response echoed credentials: %s", completeResponse.Body.String())
	}
	status, err = slot.Status(ctx)
	if err != nil || !status.Configured {
		t.Fatalf("credential status after exact owner action = %+v, %v; want configured", status, err)
	}
	if ceremony.completeCalls != 1 {
		t.Fatalf("CompleteOwnerActionWithCommit calls = %d, want 1 after changed-payload refusal and exact save", ceremony.completeCalls)
	}

	replayHTTP := httptest.NewRequest(http.MethodPost, "/api/v1/finance/plaid/sandbox-credentials/save/complete", bytes.NewReader(completeBody))
	replayHTTP.Header.Set("Content-Type", "application/json")
	replayResponse := httptest.NewRecorder()
	handler.completePlaidSandboxCredentialSave(replayResponse, replayHTTP)
	if replayResponse.Code != http.StatusConflict {
		t.Fatalf("completePlaidSandboxCredentialSave(replayed ceremony) = %d, want %d", replayResponse.Code, http.StatusConflict)
	}
}

type plaidCredentialSlotAPIStore struct {
	mu      sync.Mutex
	records map[credentialvault.Binding][]byte
}

func (store *plaidCredentialSlotAPIStore) Load(_ context.Context, binding credentialvault.Binding) ([]byte, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	value, ok := store.records[binding]
	if !ok {
		return nil, credentialvault.ErrNotFound
	}
	return append([]byte(nil), value...), nil
}

func (store *plaidCredentialSlotAPIStore) Save(_ context.Context, binding credentialvault.Binding, value []byte) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if existing := store.records[binding]; existing != nil {
		clear(existing)
	}
	store.records[binding] = append([]byte(nil), value...)
	return nil
}

func (store *plaidCredentialSlotAPIStore) Delete(_ context.Context, binding credentialvault.Binding) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	value, ok := store.records[binding]
	if !ok {
		return credentialvault.ErrNotFound
	}
	clear(value)
	delete(store.records, binding)
	return nil
}

type plaidCredentialSlotAPICeremony struct {
	fixedOwnerVerificationWorkflow
	challenges    *authority.OwnerChallengeStore
	completeCalls int
}

func (ceremony *plaidCredentialSlotAPICeremony) BeginOwnerAction(_ context.Context, action authority.OwnerAction) (ownerauth.ActionOptions, error) {
	challenge, err := ceremony.challenges.Issue(action, time.Minute)
	if err != nil {
		return ownerauth.ActionOptions{}, err
	}
	return ownerauth.ActionOptions{
		CeremonyID: challenge.ID, Action: challenge.Action, ActionSHA256: challenge.ActionSHA256, ExpiresAt: challenge.ExpiresAt,
	}, nil
}

func (ceremony *plaidCredentialSlotAPICeremony) CompleteOwnerActionWithCommit(ctx context.Context, ceremonyID string, action authority.OwnerAction, assertion []byte, commit func(authority.VerifiedOwnerAction) error) (authority.VerifiedOwnerAction, error) {
	ceremony.completeCalls++
	proof, err := ceremony.challenges.VerifyAndConsume(ctx, ceremonyID, action, assertion, plaidCredentialSlotAPICeremonyAssertionVerifier{})
	if err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	if err := commit(proof); err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	return proof, nil
}

func (ceremony *plaidCredentialSlotAPICeremony) CancelOwnerAction(_ context.Context, ceremonyID string, action authority.OwnerAction) error {
	return ceremony.challenges.Cancel(ceremonyID, action)
}

type plaidCredentialSlotAPICeremonyAssertionVerifier struct{}

func (plaidCredentialSlotAPICeremonyAssertionVerifier) VerifyOwnerAssertion(_ context.Context, challenge string, assertion []byte) ([]byte, error) {
	if challenge == "" || !bytes.Equal(assertion, []byte(`{"type":"synthetic"}`)) {
		return nil, authority.ErrOwnerChallengeRejected
	}
	return []byte("synthetic-plaid-api-owner-credential"), nil
}
