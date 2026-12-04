//go:build windows && cgo && bhg_sqlcipher

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

const (
	productServicePassportTestPackageFamily = "DarthCeltic.BHG_product_service_test"
	productServicePassportSourceText        = "Synthetic agreement excerpt: The service term is 30 days, with a written notice requirement."
	productServicePassportMessageText       = "Synthetic review message: The service term is 30 days, with a written notice requirement."
	productServicePassportQuote             = "The service term is 30 days,"
	productServicePassportTitle             = "BHG synthetic Passport restart acceptance"
	productServicePassportBody              = "Owner-reviewed synthetic wording retained across the packaged service restart."
)

type productServicePassportSnapshot struct {
	StoreID            string                        `json:"store_id"`
	Revision           uint64                        `json:"revision"`
	Items              []agentcontext.ContinuityItem `json:"items"`
	ETag               string                        `json:"etag"`
	Retention          string                        `json:"retention"`
	Recovery           string                        `json:"recovery"`
	VaultQualification string                        `json:"vault_qualification"`
}

type productServicePassportResult struct {
	Snapshot         productServicePassportSnapshot `json:"snapshot"`
	PassportActionID string                         `json:"passport_action_id"`
}

// Test evidence uses the real product-service composition helper and SQLCipher
// store, but injects test-only owner/package identities and a synthetic
// WebAuthn credential. It does not exercise SCM startup, LocalService, an
// installed package pipe, physical Hello/FIDO, or vault qualification.
func TestProductServicePackagedPassportCitationSurvivesSQLCipherRestart(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	serviceRoot := filepath.Join(root, "service")
	markerRoot := filepath.Join(root, "runtime")
	dataRoot := filepath.Join(root, "protected")
	for _, path := range []string{serviceRoot, markerRoot, dataRoot} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatalf("create synthetic service directory: %v", err)
		}
	}
	databasePath := filepath.Join(dataRoot, "private-personal.sqlcipher")
	key := bytes.Repeat([]byte{0x53}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	if got := productServicePassportMessageText[26:54]; got != productServicePassportQuote {
		t.Fatalf("fixed citation span = %q, want %q", got, productServicePassportQuote)
	}

	firstStore, firstConnector := openProductServicePassportSQLCipherStore(t, ctx, databasePath, key, false)
	firstRuntime := newProductServicePassportRuntime(t, serviceRoot, markerRoot)
	firstOpenerCalls := 0
	firstService := productService{
		packageFamily: productServicePassportTestPackageFamily,
		googleClientIDSource: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) {
			t.Fatal("fixed synthetic-only startup must not initialize Gmail or read OAuth configuration")
			return "", nil
		}),
		protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, gotRoot string) (privatepersonal.Store, error) {
			firstOpenerCalls++
			if gotRoot != dataRoot {
				t.Fatalf("service opener data root = %q, want %q", gotRoot, dataRoot)
			}
			return firstStore, nil
		}),
	}
	if err := firstService.configureProtectedWorkflows(ctx, firstRuntime, dataRoot); err != nil {
		t.Fatalf("productService.configureProtectedWorkflows(first): %v", err)
	}
	if firstOpenerCalls != 1 || firstRuntime.syntheticPassportStore != firstStore || firstRuntime.protectedWorkflows != nil {
		t.Fatalf("first startup composition = opener calls %d, synthetic store %T, general workflows %v; want fixed synthetic route only",
			firstOpenerCalls, firstRuntime.syntheticPassportStore, firstRuntime.protectedWorkflows != nil)
	}
	assertProductServicePassportStoreIsSynthetic(t, ctx, firstStore)

	authenticator, userID, firstSessionID := enrollProductServicePassportOwner(t, ctx, firstRuntime)
	var firstRequests []string
	callFirst := func(method, path string, payload any, sessionID string) *httptest.ResponseRecorder {
		return productServicePassportRequest(t, firstRuntime.api, productServicePassportTestPackageFamily, method, path, payload, sessionID, &firstRequests)
	}

	status := callFirst(http.MethodGet, "/api/v1/acceptance/passport/restart/status", nil, "")
	var statusValue struct {
		Available            bool   `json:"available"`
		OwnerSessionRequired bool   `json:"owner_session_required"`
		DataClass            string `json:"data_class"`
		Qualification        string `json:"qualification"`
	}
	if status.Code != http.StatusOK || json.Unmarshal(status.Body.Bytes(), &statusValue) != nil ||
		!statusValue.Available || !statusValue.OwnerSessionRequired || statusValue.DataClass != "fixed_synthetic_fixture" ||
		statusValue.Qualification != "synthetic_only_unqualified" {
		t.Fatalf("product-service fixed Passport status = %d %s; want synthetic-only route and unqualified labels", status.Code, status.Body.String())
	}
	unauthorized := callFirst(http.MethodGet, "/api/v1/acceptance/passport/restart/readback", nil, "")
	assertProductServicePassportReadbackDenied(t, unauthorized, "before save")

	initial := callFirst(http.MethodGet, "/api/v1/acceptance/passport/restart/readback", nil, firstSessionID)
	var initialSnapshot productServicePassportSnapshot
	if initial.Code != http.StatusOK || json.Unmarshal(initial.Body.Bytes(), &initialSnapshot) != nil ||
		initialSnapshot.Revision != 0 || len(initialSnapshot.Items) != 0 || initialSnapshot.StoreID == "" ||
		initialSnapshot.VaultQualification != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("product-service initial readback = %d %s; want empty fixed synthetic store", initial.Code, initial.Body.String())
	}

	optionsResponse := callFirst(http.MethodPost, "/api/v1/acceptance/passport/restart/options", map[string]any{"confirm_exact_action": true}, firstSessionID)
	var options ownerauth.ActionOptions
	if optionsResponse.Code != http.StatusCreated || json.Unmarshal(optionsResponse.Body.Bytes(), &options) != nil ||
		options.CeremonyID == "" || options.Action.ActionID != "bhg.synthetic.passport.restart.v1" || options.Payload == nil {
		t.Fatalf("product-service exact action options = %d %s; want one fixed owner challenge", optionsResponse.Code, optionsResponse.Body.String())
	}
	var actionPayload struct {
		StoreID          string                            `json:"store_id"`
		ExpectedRevision uint64                            `json:"expected_revision"`
		Title            string                            `json:"title"`
		Body             string                            `json:"body"`
		Provenance       agentcontext.ContinuityProvenance `json:"provenance"`
	}
	if err := json.Unmarshal(options.Payload, &actionPayload); err != nil || actionPayload.StoreID != initialSnapshot.StoreID ||
		actionPayload.ExpectedRevision != 0 || actionPayload.Title != productServicePassportTitle ||
		actionPayload.Body != productServicePassportBody || actionPayload.Provenance != productServicePassportProvenance() {
		t.Fatalf("action payload = %+v, decode error %v; want exact fixed note and citation", actionPayload, err)
	}
	assertion, err := authenticator.assertionResponse(
		"localhost", "http://localhost:8787", options.Options.Response.Challenge.String(), userID,
	)
	if err != nil {
		t.Fatalf("make synthetic owner-action assertion: %v", err)
	}
	completePayload := map[string]any{
		"ceremony_id": options.CeremonyID, "store_id": actionPayload.StoreID,
		"expected_revision": uint64(0), "confirm_exact_action": true, "assertion": json.RawMessage(assertion),
	}
	completed := callFirst(http.MethodPost, "/api/v1/acceptance/passport/restart/complete", completePayload, firstSessionID)
	var saved productServicePassportResult
	if completed.Code != http.StatusCreated || json.Unmarshal(completed.Body.Bytes(), &saved) != nil ||
		saved.PassportActionID != options.Action.ActionID || saved.Snapshot.StoreID != initialSnapshot.StoreID ||
		saved.Snapshot.Revision != 1 || len(saved.Snapshot.Items) != 1 ||
		!productServicePassportItemMatches(saved.Snapshot.Items[0]) {
		t.Fatalf("product-service fixed Passport save = %d %s; want one exact source-linked item", completed.Code, completed.Body.String())
	}
	if strings.Contains(completed.Body.String(), productServicePassportSourceText) || strings.Contains(completed.Body.String(), productServicePassportMessageText) {
		t.Fatalf("completion response exposed source/message body bytes: %s", completed.Body.String())
	}
	completeCount := 0
	for _, request := range firstRequests {
		if request == "POST /api/v1/acceptance/passport/restart/complete" {
			completeCount++
		}
	}
	if completeCount != 1 {
		t.Fatalf("fixed Passport action completion requests = %d, want one: %v", completeCount, firstRequests)
	}

	if err := firstRuntime.Close(); err != nil {
		t.Fatalf("close first composed product runtime: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x53}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openProductServicePassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	reopenedRuntime := newProductServicePassportRuntime(t, serviceRoot, markerRoot)
	reopenedOpenerCalls := 0
	reopenedService := productService{
		packageFamily: productServicePassportTestPackageFamily,
		googleClientIDSource: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) {
			t.Fatal("reopened synthetic-only startup must not initialize Gmail or read OAuth configuration")
			return "", nil
		}),
		protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, gotRoot string) (privatepersonal.Store, error) {
			reopenedOpenerCalls++
			if gotRoot != dataRoot {
				t.Fatalf("reopened service opener data root = %q, want %q", gotRoot, dataRoot)
			}
			return reopenedStore, nil
		}),
	}
	if err := reopenedService.configureProtectedWorkflows(ctx, reopenedRuntime, dataRoot); err != nil {
		t.Fatalf("productService.configureProtectedWorkflows(reopened): %v", err)
	}
	if reopenedOpenerCalls != 1 || reopenedRuntime.syntheticPassportStore != reopenedStore || reopenedRuntime.protectedWorkflows != nil {
		t.Fatalf("reopened startup composition = opener calls %d, synthetic store %T, general workflows %v; want fixed synthetic route only",
			reopenedOpenerCalls, reopenedRuntime.syntheticPassportStore, reopenedRuntime.protectedWorkflows != nil)
	}
	assertProductServicePassportStoreIsSynthetic(t, ctx, reopenedStore)
	var reopenedRequests []string
	callReopened := func(method, path string, sessionID string) *httptest.ResponseRecorder {
		return productServicePassportRequest(t, reopenedRuntime.api, productServicePassportTestPackageFamily, method, path, nil, sessionID, &reopenedRequests)
	}
	path := "/api/v1/acceptance/passport/restart/readback"
	oldSessionReadback := callReopened(http.MethodGet, path, firstSessionID)
	assertProductServicePassportReadbackDenied(t, oldSessionReadback, "after restart with expired owner session")
	missingSessionReadback := callReopened(http.MethodGet, path, "")
	assertProductServicePassportReadbackDenied(t, missingSessionReadback, "after restart without owner session")

	restartedSessionID := startProductServicePassportOwnerSession(t, ctx, reopenedRuntime, authenticator, userID)
	recovered := callReopened(http.MethodGet, path, restartedSessionID)
	var recoveredSnapshot productServicePassportSnapshot
	if recovered.Code != http.StatusOK || json.Unmarshal(recovered.Body.Bytes(), &recoveredSnapshot) != nil ||
		recoveredSnapshot.StoreID != saved.Snapshot.StoreID || recoveredSnapshot.Revision != saved.Snapshot.Revision ||
		len(recoveredSnapshot.Items) != 1 || recoveredSnapshot.Items[0].ID != saved.Snapshot.Items[0].ID ||
		!productServicePassportItemMatches(recoveredSnapshot.Items[0]) ||
		recoveredSnapshot.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		recoveredSnapshot.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate ||
		recoveredSnapshot.VaultQualification != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("authorized product-service readback after restart = %d %s; want same exact item/citation and unqualified labels", recovered.Code, recovered.Body.String())
	}
	if strings.Contains(recovered.Body.String(), productServicePassportSourceText) || strings.Contains(recovered.Body.String(), productServicePassportMessageText) {
		t.Fatalf("reopened readback exposed source/message body bytes: %s", recovered.Body.String())
	}
	for _, request := range reopenedRequests {
		if !strings.HasPrefix(request, "GET ") {
			t.Fatalf("restart recovery replayed a protected write: %v", reopenedRequests)
		}
	}
	if len(reopenedRequests) != 3 {
		t.Fatalf("post-restart requests = %v; want old-session denial, missing-session denial, then one authorized read-only recovery", reopenedRequests)
	}
	if err := reopenedRuntime.Close(); err != nil {
		t.Fatalf("close reopened composed product runtime: %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher connector: %v", err)
	}
}

func newProductServicePassportRuntime(t *testing.T, serviceRoot, markerRoot string) *workbenchRuntime {
	t.Helper()
	runtime, err := newWorkbenchRuntimeWithStorageRoots(serviceRoot, markerRoot, "127.0.0.1:8787", "http://127.0.0.1:5173", "http://127.0.0.1:5174")
	if err != nil {
		t.Fatalf("create synthetic product-service runtime: %v", err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("close synthetic product-service runtime: %v", err)
		}
	})
	return runtime
}

func openProductServicePassportSQLCipherStore(t *testing.T, ctx context.Context, databasePath string, key []byte, existing bool) (privatepersonal.Store, *sqlcipher.Connector) {
	t.Helper()
	var connector *sqlcipher.Connector
	var err error
	if existing {
		connector, err = sqlcipher.OpenExistingConnector(databasePath, key)
	} else {
		connector, err = sqlcipher.NewConnector(databasePath, key)
	}
	if err != nil {
		t.Fatalf("open synthetic SQLCipher connector(existing=%t): %v", existing, err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		_ = database.Close()
		_ = connector.Close()
		t.Fatalf("open synthetic-only privatepersonal store(existing=%t): %v", existing, err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close synthetic-only privatepersonal store: %v", err)
		}
		if err := connector.Close(); err != nil {
			t.Errorf("close synthetic SQLCipher connector: %v", err)
		}
	})
	return store, connector
}

func enrollProductServicePassportOwner(t *testing.T, ctx context.Context, runtime *workbenchRuntime) (*syntheticWebAuthnAuthenticator, []byte, string) {
	t.Helper()
	authenticator, err := newSyntheticWebAuthnAuthenticator()
	if err != nil {
		t.Fatalf("create synthetic software authenticator: %v", err)
	}
	registration, err := runtime.ownerAuth.BeginRegistration(ctx)
	if err != nil {
		t.Fatalf("begin synthetic owner registration: %v", err)
	}
	userID, err := base64.RawURLEncoding.DecodeString(fmt.Sprint(registration.Options.Response.User.ID))
	if err != nil {
		t.Fatalf("decode synthetic service owner ID: %v", err)
	}
	registrationResponse, err := authenticator.registrationResponse(
		registration.Options.Response.RelyingParty.ID, "http://localhost:8787", registration.Options.Response.Challenge.String(),
	)
	if err != nil {
		t.Fatalf("create synthetic owner registration response: %v", err)
	}
	if _, err := runtime.ownerAuth.FinishRegistration(ctx, registration.CeremonyID, registrationResponse); err != nil {
		t.Fatalf("complete synthetic owner registration: %v", err)
	}
	return authenticator, userID, startProductServicePassportOwnerSession(t, ctx, runtime, authenticator, userID)
}

func startProductServicePassportOwnerSession(
	t *testing.T,
	ctx context.Context,
	runtime *workbenchRuntime,
	authenticator *syntheticWebAuthnAuthenticator,
	userID []byte,
) string {
	t.Helper()
	options, err := runtime.ownerAuth.BeginOwnerSession(ctx)
	if err != nil {
		t.Fatalf("begin synthetic owner session: %v", err)
	}
	assertion, err := authenticator.assertionResponse("localhost", "http://localhost:8787", options.Options.Response.Challenge.String(), userID)
	if err != nil {
		t.Fatalf("create synthetic owner-session assertion: %v", err)
	}
	session, err := runtime.ownerAuth.CompleteOwnerSession(ctx, options.CeremonyID, assertion)
	if err != nil {
		t.Fatalf("complete synthetic owner session: %v", err)
	}
	return session.SessionID()
}

func productServicePassportRequest(
	t *testing.T,
	handler http.Handler,
	packageFamily, method, path string,
	payload any,
	sessionID string,
	requests *[]string,
) *httptest.ResponseRecorder {
	t.Helper()
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal product-service Passport request: %v", err)
		}
	}
	if requests != nil {
		*requests = append(*requests, method+" "+path)
	}
	request := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, bytes.NewReader(body))
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		request.Header.Set("Origin", "http://127.0.0.1:5173")
	}
	if sessionID != "" {
		request.AddCookie(&http.Cookie{Name: serviceOwnerSessionCookieName, Value: sessionID})
	}
	verifiedPackage := verifiedtransport.PackagedBrokerPipeClient{PID: 4242, PackageFamily: packageFamily}
	request = request.WithContext(verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(request.Context(), verifiedPackage))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func productServicePassportProvenance() agentcontext.ContinuityProvenance {
	quote := []byte(productServicePassportMessageText)[26:54]
	sourceDigest := sha256.Sum256([]byte(productServicePassportSourceText))
	messageDigest := sha256.Sum256([]byte(productServicePassportMessageText))
	quoteDigest := sha256.Sum256(quote)
	return agentcontext.ContinuityProvenance{
		SourceID: "synth-passport-source-001", SourceKind: "synthetic",
		SourceRef: "synth-passport-agreement-001", MessageRef: "synth-passport-message-001",
		SourceSHA256: hex.EncodeToString(sourceDigest[:]), MessageSHA256: hex.EncodeToString(messageDigest[:]),
		StartByte: 26, EndByte: 54, QuoteSHA256: hex.EncodeToString(quoteDigest[:]),
		CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
	}
}

func productServicePassportItemMatches(item agentcontext.ContinuityItem) bool {
	if item.ID == "" || item.Kind != "note" || len(item.Versions) != 1 {
		return false
	}
	version := item.Versions[0]
	return version.Number == 1 && version.Title == productServicePassportTitle && version.Body == productServicePassportBody &&
		version.Topic == "" && version.ValidFrom == "" && version.ValidUntil == "" && !version.SavedAt.IsZero() &&
		version.Provenance != nil && *version.Provenance == productServicePassportProvenance()
}

func assertProductServicePassportReadbackDenied(t *testing.T, response *httptest.ResponseRecorder, step string) {
	t.Helper()
	if response.Code != http.StatusUnauthorized || strings.Contains(response.Body.String(), productServicePassportTitle) ||
		strings.Contains(response.Body.String(), productServicePassportBody) ||
		strings.Contains(response.Body.String(), "synth-passport-agreement-001") ||
		strings.Contains(response.Body.String(), "synth-passport-message-001") {
		t.Fatalf("%s Passport readback = %d %s; want owner denial without item or citation disclosure", step, response.Code, response.Body.String())
	}
}

func assertProductServicePassportStoreIsSynthetic(t *testing.T, ctx context.Context, store privatepersonal.Store) {
	t.Helper()
	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed ||
		!pinnedSyntheticStoreEngine(status.EngineVersion) {
		t.Fatalf("product-service candidate status = %+v, error %v; want pinned synthetic-only and real-data disabled", status, err)
	}
}
