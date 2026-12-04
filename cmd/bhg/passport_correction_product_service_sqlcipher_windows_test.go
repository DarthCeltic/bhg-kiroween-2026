//go:build windows && cgo && bhg_sqlcipher

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// The tagged status adapter opens the ordinary productService Continuity route
// for synthetic evidence only. The SQLCipher store remains unqualified for real
// personal data, and the software authenticator is not Windows Hello/FIDO.
type f14ProductContinuityOwnerAuthorizer struct {
	ownerAuth *ownerauth.Manager
}

func (*f14ProductContinuityOwnerAuthorizer) SecurityBoundaryStatus() api.SecurityBoundaryStatus {
	return api.SecurityBoundaryStatus{
		RuntimeMode: "windows-packaged-broker", SameUserProcessIsolation: "qualified",
		OwnerVerification: "qualified", SensitiveAuthorizationAvailable: true,
		ProviderWritesEnabled: false, Disclosure: "Synthetic product composition test only; no owner or vault qualification.",
	}
}

func (a *f14ProductContinuityOwnerAuthorizer) AuthorizeSensitiveAction(ctx context.Context, request *http.Request) error {
	if a == nil || a.ownerAuth == nil || ctx == nil || request == nil {
		return ownerauth.ErrOwnerSessionRejected
	}
	cookie, err := request.Cookie(serviceOwnerSessionCookieName)
	if err != nil || cookie.Value == "" {
		return ownerauth.ErrOwnerSessionRejected
	}
	session, err := a.ownerAuth.ResolveOwnerSession(ctx, cookie.Value)
	if err != nil {
		return err
	}
	ownerID, err := a.ownerAuth.OwnerID()
	if err != nil || session.OwnerID() == "" || session.OwnerID() != ownerID {
		return ownerauth.ErrOwnerSessionRejected
	}
	return nil
}

type f14ProductContinuitySnapshot struct {
	Items     []agentcontext.ContinuityItem `json:"items"`
	Retention string                        `json:"retention"`
	Recovery  string                        `json:"recovery"`
	Vault     string                        `json:"vault_qualification"`
}

type f14ProductContinuityCorrection struct {
	ItemID   string                         `json:"item_id"`
	Current  agentcontext.ContinuityVersion `json:"current_version"`
	Revision uint64                         `json:"revision"`
	Vault    string                         `json:"vault_qualification"`
}

// This is the normal Workbench/productService HTTP route with a retained
// SQLCipher store, not the fixed one-item synthetic Passport acceptance route.
func TestProductServiceContinuityCorrectionHistorySurvivesSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	serviceRoot, markerRoot, dataRoot := filepath.Join(root, "service"), filepath.Join(root, "runtime"), filepath.Join(root, "protected")
	for _, directory := range []string{serviceRoot, markerRoot, dataRoot} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatalf("create synthetic service directory: %v", err)
		}
	}
	path := filepath.Join(dataRoot, "private-personal.sqlcipher")
	key := bytes.Repeat([]byte{0x78}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	open := func(existing bool) (*workbenchRuntime, *sqlcipher.Connector) {
		store, connector := openProductServicePassportSQLCipherStore(t, ctx, path, key, existing)
		assertProductServicePassportStoreIsSynthetic(t, ctx, store)
		authorizer := &f14ProductContinuityOwnerAuthorizer{}
		runtime, err := newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
			serviceRoot, markerRoot, "127.0.0.1:8787", defaultGmailServiceFactory,
			authorizer, "http://127.0.0.1:5173", "http://localhost:8787",
		)
		if err != nil {
			t.Fatalf("start synthetic Workbench service runtime: %v", err)
		}
		t.Cleanup(func() { _ = runtime.Close() })
		authorizer.ownerAuth = runtime.ownerAuth
		service := productService{
			packageFamily: productServicePassportTestPackageFamily,
			protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, gotRoot string) (privatepersonal.Store, error) {
				if gotRoot != dataRoot {
					t.Fatalf("product service data root=%q, want %q", gotRoot, dataRoot)
				}
				return f24ProductTestStore{Store: store}, nil
			}),
		}
		if err := service.configureProtectedWorkflows(ctx, runtime, dataRoot); err != nil {
			t.Fatalf("compose normal productService Continuity route: %v", err)
		}
		if runtime.protectedWorkflows == nil || runtime.syntheticPassportStore != nil ||
			runtime.protectedWorkflows.continuityRepository == nil {
			t.Fatal("product startup did not mount the store-backed Continuity repository")
		}
		return runtime, connector
	}
	closeService := func(runtime *workbenchRuntime, connector *sqlcipher.Connector) {
		if err := runtime.Close(); err != nil {
			t.Fatalf("close product service runtime: %v", err)
		}
		if err := connector.Close(); err != nil {
			t.Fatalf("close SQLCipher connector: %v", err)
		}
	}

	first, firstConnector := open(false)
	authenticator, userID, firstSession := enrollProductServicePassportOwner(t, ctx, first)
	var firstRequests []string
	callFirst := func(method, route, etag string, payload any) *httptest.ResponseRecorder {
		return f14ProductContinuityRequest(t, first.handler, method, route, firstSession, etag, payload, &firstRequests)
	}
	const itemsPath = "/api/v1/continuity/items"
	initial := callFirst(http.MethodGet, itemsPath, "", nil)
	var empty f14ProductContinuitySnapshot
	if initial.Code != http.StatusOK || initial.Header().Get("ETag") == "" ||
		json.Unmarshal(initial.Body.Bytes(), &empty) != nil || len(empty.Items) != 0 ||
		empty.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("initial product Continuity readback = %d ETag %q body %s", initial.Code, initial.Header().Get("ETag"), initial.Body.String())
	}
	sourceCitation := productServicePassportProvenance()
	input := agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: productServicePassportTitle, Body: productServicePassportBody,
			Provenance: &sourceCitation,
		},
	}
	saved := callFirst(http.MethodPost, itemsPath, initial.Header().Get("ETag"), input)
	var savedItem agentcontext.ContinuityItem
	if saved.Code != http.StatusCreated || saved.Header().Get("ETag") == initial.Header().Get("ETag") ||
		json.Unmarshal(saved.Body.Bytes(), &savedItem) != nil || !productServicePassportItemMatches(savedItem) {
		t.Fatalf("source-cited product Continuity save = %d ETag %q body %s", saved.Code, saved.Header().Get("ETag"), saved.Body.String())
	}
	firstVersion := savedItem.Versions[0]
	const correctionTitle = "SYNTHETIC_CORRECTED_PRIVATE_TITLE"
	const correctionBody = "SYNTHETIC_CORRECTED_PRIVATE_BODY: reviewed wording."
	correction := map[string]any{
		"expected_version": 1, "confirm_exact_version": true,
		"title": correctionTitle, "body": correctionBody,
	}
	correctionPath := itemsPath + "/" + savedItem.ID + "/correction"
	corrected := callFirst(http.MethodPost, correctionPath, saved.Header().Get("ETag"), correction)
	var correctionResult f14ProductContinuityCorrection
	wantCorrectedCitation := productServicePassportProvenance()
	wantCorrectedCitation.ReviewState = "owner_corrected"
	if corrected.Code != http.StatusOK || corrected.Header().Get("ETag") == saved.Header().Get("ETag") ||
		json.Unmarshal(corrected.Body.Bytes(), &correctionResult) != nil || correctionResult.ItemID != savedItem.ID ||
		correctionResult.Revision != 2 || correctionResult.Current.Number != 2 ||
		correctionResult.Current.Title != correctionTitle || correctionResult.Current.Body != correctionBody ||
		correctionResult.Current.Provenance == nil || *correctionResult.Current.Provenance != wantCorrectedCitation ||
		correctionResult.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("exact owner-reviewed product correction = %d ETag %q body %s", corrected.Code, corrected.Header().Get("ETag"), corrected.Body.String())
	}
	closeService(first, firstConnector)

	reopened, reopenedConnector := open(true)
	var reopenedRequests []string
	callReopened := func(method, route, session, etag string, payload any) *httptest.ResponseRecorder {
		return f14ProductContinuityRequest(t, reopened.handler, method, route, session, etag, payload, &reopenedRequests)
	}
	staleRead := callReopened(http.MethodGet, itemsPath, firstSession, "", nil)
	staleWrite := callReopened(http.MethodPost, correctionPath, firstSession, corrected.Header().Get("ETag"), correction)
	for _, denied := range []*httptest.ResponseRecorder{staleRead, staleWrite} {
		if denied.Code != http.StatusConflict || denied.Header().Get("ETag") != "" ||
			strings.Contains(denied.Body.String(), productServicePassportTitle) ||
			strings.Contains(denied.Body.String(), productServicePassportBody) ||
			strings.Contains(denied.Body.String(), productServicePassportProvenance().SourceRef) ||
			strings.Contains(denied.Body.String(), correctionBody) {
			t.Fatalf("stale owner session disclosed Continuity state: %d ETag %q body %s", denied.Code, denied.Header().Get("ETag"), denied.Body.String())
		}
	}
	freshSession := startProductServicePassportOwnerSession(t, ctx, reopened, authenticator, userID)
	readback := callReopened(http.MethodGet, itemsPath, freshSession, "", nil)
	var recovered f14ProductContinuitySnapshot
	if readback.Code != http.StatusOK || readback.Header().Get("ETag") != corrected.Header().Get("ETag") ||
		json.Unmarshal(readback.Body.Bytes(), &recovered) != nil || len(recovered.Items) != 1 ||
		recovered.Items[0].ID != savedItem.ID || len(recovered.Items[0].Versions) != 2 ||
		recovered.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		recovered.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate ||
		recovered.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("product Continuity recovery after SQLCipher reopen = %d ETag %q body %s", readback.Code, readback.Header().Get("ETag"), readback.Body.String())
	}
	versions := recovered.Items[0].Versions
	if !reflect.DeepEqual(versions[0], firstVersion) || !reflect.DeepEqual(versions[1], correctionResult.Current) ||
		versions[0].Provenance == nil || *versions[0].Provenance != productServicePassportProvenance() ||
		versions[1].Provenance == nil || *versions[1].Provenance != wantCorrectedCitation {
		t.Fatalf("product Continuity history or exact citation changed after reopen: %+v", versions)
	}
	if len(reopenedRequests) != 3 || reopenedRequests[0] != "GET "+itemsPath ||
		reopenedRequests[1] != "POST "+correctionPath || reopenedRequests[2] != "GET "+itemsPath {
		t.Fatalf("post-restart requests = %v; want denied stale read/write then fresh readback", reopenedRequests)
	}
	closeService(reopened, reopenedConnector)
}

func f14ProductContinuityRequest(
	t *testing.T, handler http.Handler, method, route, session, etag string, payload any, requests *[]string,
) *httptest.ResponseRecorder {
	t.Helper()
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal synthetic Continuity request: %v", err)
		}
	}
	*requests = append(*requests, method+" "+route)
	request := httptest.NewRequest(method, "http://127.0.0.1:8787"+route, bytes.NewReader(body))
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if etag != "" {
		request.Header.Set("If-Match", etag)
	}
	if method != http.MethodGet {
		request.Header.Set("Origin", "http://127.0.0.1:5173")
	}
	if session != "" {
		request.AddCookie(&http.Cookie{Name: serviceOwnerSessionCookieName, Value: session})
	}
	verifiedPackage := verifiedtransport.PackagedBrokerPipeClient{PID: 4242, PackageFamily: productServicePassportTestPackageFamily}
	request = request.WithContext(verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(request.Context(), verifiedPackage))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
