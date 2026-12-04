//go:build windows && cgo && bhg_sqlcipher && bhg_synthetic_integration

package windowsprotectedstore

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/fxamacker/cbor/v2"
)

const (
	fullForgetAPITestOwnerStore = "synthetic-owner-auth.db"
	fullForgetAPITestRPID       = "localhost"
	fullForgetAPITestOrigin     = api.PackagedUIOrigin
	fullForgetAPITestCookie     = "bhg_owner_session"
)

// TestSQLCipherFullForgetAPIReconcilesAcrossServiceRestartWithFreshWebAuthnProof
// exercises the mounted owner routes, service WebAuthn manager, SQLCipher
// coordinator, durable prepared journal, and reconciliation after reopening
// both service-owned stores. The qualified route status below only admits this
// synthetic in-process test; it does not qualify installed owner verification,
// the packaged broker boundary, or the production full-forget workflow.
func TestSQLCipherFullForgetAPIReconcilesAcrossServiceRestartWithFreshWebAuthnProof(t *testing.T) {
	ctx := context.Background()
	fixture := newSQLCipherFullForgetFixture(t)
	authPath := filepath.Join(t.TempDir(), fullForgetAPITestOwnerStore)
	protector := &fullForgetSyntheticKeyProtector{ownerSID: "synthetic-full-forget-api-owner", key: fixture.key}

	manager, err := ownerauth.Open(authPath, fullForgetAPITestRPID, fullForgetAPITestOrigin)
	if err != nil {
		t.Fatalf("open synthetic service owner manager: %v", err)
	}
	var handler interface {
		http.Handler
		Close()
	}
	defer func() {
		if handler != nil {
			handler.Close()
		}
		if manager != nil {
			_ = manager.Close()
		}
	}()

	coordinator := newFullForgetAPITestCoordinator(t, fixture, protector)
	handler = newFullForgetAPITestHandler(t, manager, coordinator)
	authenticator, userHandle := enrollFullForgetAPITestOwner(t, handler)
	firstOwnerSession := beginFullForgetAPITestOwnerSession(t, handler, authenticator, userHandle)

	statusResponse := fullForgetAPITestRequest(t, handler, http.MethodGet, "/api/v1/storage/full-forget/status", nil, firstOwnerSession)
	if statusResponse.Code != http.StatusOK || !jsonFieldIsFullForgetAPITest(t, statusResponse.Body.Bytes(), "synthetic_only", true) {
		t.Fatalf("GET synthetic full-forget status = %d %s; want mounted synthetic-only workflow", statusResponse.Code, statusResponse.Body.String())
	}

	reviewResponse := fullForgetAPITestRequest(t, handler, http.MethodPost, "/api/v1/storage/full-forget/review", map[string]any{
		"item_id": fixture.targetID, "expected_version": 2, "confirm_exact_scope": true,
	}, firstOwnerSession)
	if reviewResponse.Code != http.StatusCreated {
		t.Fatalf("POST exact synthetic full-forget review = %d %s; want 201", reviewResponse.Code, reviewResponse.Body.String())
	}
	var reviewBody struct {
		Review api.ContinuityFullForgetReview `json:"review"`
	}
	if err := json.Unmarshal(reviewResponse.Body.Bytes(), &reviewBody); err != nil {
		t.Fatalf("decode exact synthetic full-forget review: %v", err)
	}
	if reviewBody.Review.ItemID != fixture.targetID || reviewBody.Review.ItemVersion != 2 || !fullForgetAPITestOperationID(reviewBody.Review.OperationID) {
		t.Fatalf("mounted full-forget review = %+v; want exact current synthetic item version", reviewBody.Review)
	}

	firstOptionsResponse := fullForgetAPITestRequest(t, handler, http.MethodPost, "/api/v1/storage/full-forget/options", map[string]any{
		"operation_id": reviewBody.Review.OperationID, "confirm_exact_scope": true,
	}, firstOwnerSession)
	if firstOptionsResponse.Code != http.StatusCreated {
		t.Fatalf("POST exact synthetic full-forget options = %d %s; want 201", firstOptionsResponse.Code, firstOptionsResponse.Body.String())
	}
	var firstOptions ownerauth.ActionOptions
	if err := json.Unmarshal(firstOptionsResponse.Body.Bytes(), &firstOptions); err != nil {
		t.Fatalf("decode first full-forget owner options: %v", err)
	}
	firstAssertion := fullForgetAPITestAssertion(t, authenticator, firstOptions.Options.Response.Challenge.String(), userHandle)
	firstCompletion := map[string]any{
		"operation_id": reviewBody.Review.OperationID, "ceremony_id": firstOptions.CeremonyID,
		"confirm_exact_scope": true, "assertion": json.RawMessage(firstAssertion),
	}

	injected := errors.New("synthetic interruption after durable full-forget prepare")
	coordinator.fault = func(boundary string) error {
		if boundary == "after-prepared" {
			return injected
		}
		return nil
	}
	interrupted := fullForgetAPITestRequest(t, handler, http.MethodPost, "/api/v1/storage/full-forget/complete", firstCompletion, firstOwnerSession)
	if interrupted.Code != http.StatusConflict {
		t.Fatalf("POST full-forget completion at injected prepare boundary = %d %s; want 409", interrupted.Code, interrupted.Body.String())
	}
	prepared, exists, err := readFullForgetOperationRecord(ctx, fixture.root, false)
	if err != nil || !exists || prepared.State != "prepared" || prepared.OwnerActionEvidence == nil {
		t.Fatalf("read durable synthetic full-forget prepare = state %q exists=%t proof=%t err=%v; want prepared owner proof", prepared.State, exists, prepared.OwnerActionEvidence != nil, err)
	}
	beforeRestart, err := inspectFullForgetWithSharedLease(t, ctx, coordinator.journal, coordinator.storage, fixture.targetID)
	if err != nil || !beforeRestart.ActiveItem.Present || beforeRestart.StoreRevision != reviewBody.Review.StoreRevision {
		t.Fatalf("inspect synthetic SQLCipher target before restart = present=%t revision=%d err=%v; want unchanged active item", beforeRestart.ActiveItem.Present, beforeRestart.StoreRevision, err)
	}

	oldSession := *firstOwnerSession
	handler.Close()
	handler = nil
	if err := manager.Close(); err != nil {
		t.Fatalf("close first owner manager for service restart: %v", err)
	}
	manager = nil

	manager, err = ownerauth.Open(authPath, fullForgetAPITestRPID, fullForgetAPITestOrigin)
	if err != nil {
		t.Fatalf("reopen synthetic service owner manager: %v", err)
	}
	coordinator = newFullForgetAPITestCoordinator(t, fixture, protector)
	handler = newFullForgetAPITestHandler(t, manager, coordinator)
	staleSessionStatus := fullForgetAPITestRequest(t, handler, http.MethodGet, "/api/v1/storage/full-forget/status", nil, &oldSession)
	if staleSessionStatus.Code != http.StatusUnauthorized {
		t.Fatalf("GET full-forget status with pre-restart owner cookie = %d %s; want invalidated session", staleSessionStatus.Code, staleSessionStatus.Body.String())
	}

	secondOwnerSession := beginFullForgetAPITestOwnerSession(t, handler, authenticator, userHandle)
	operationPath := "/api/v1/storage/full-forget/operation?operation_id=" + url.QueryEscape(reviewBody.Review.OperationID)
	operationResponse := fullForgetAPITestRequest(t, handler, http.MethodGet, operationPath, nil, secondOwnerSession)
	if operationResponse.Code != http.StatusOK {
		t.Fatalf("GET prepared synthetic full-forget operation after restart = %d %s; want 200", operationResponse.Code, operationResponse.Body.String())
	}
	var operation api.ContinuityFullForgetOperationStatus
	if err := json.Unmarshal(operationResponse.Body.Bytes(), &operation); err != nil {
		t.Fatalf("decode prepared synthetic operation after restart: %v", err)
	}
	if operation.State != "prepared" || operation.Review.OperationID != reviewBody.Review.OperationID || operation.Receipt != nil {
		t.Fatalf("prepared operation after restart = %+v; want exact pending operation without receipt", operation)
	}

	reconcileOptionsResponse := fullForgetAPITestRequest(t, handler, http.MethodPost, "/api/v1/storage/full-forget/reconcile/options", map[string]any{
		"operation_id": reviewBody.Review.OperationID, "confirm_exact_scope": true,
	}, secondOwnerSession)
	if reconcileOptionsResponse.Code != http.StatusCreated {
		t.Fatalf("POST fresh reconciliation owner options = %d %s; want 201", reconcileOptionsResponse.Code, reconcileOptionsResponse.Body.String())
	}
	var reconcileOptions ownerauth.ActionOptions
	if err := json.Unmarshal(reconcileOptionsResponse.Body.Bytes(), &reconcileOptions); err != nil {
		t.Fatalf("decode fresh reconciliation owner options: %v", err)
	}
	if reconcileOptions.Action.PayloadSHA256 != operation.Review.ActionSHA256 || reconcileOptions.Action.EvidenceSHA256 != operation.Review.InventorySHA256 {
		t.Fatalf("fresh reconciliation action = %+v; want exact saved payload and inventory digests", reconcileOptions.Action)
	}
	reconcileAssertion := fullForgetAPITestAssertion(t, authenticator, reconcileOptions.Options.Response.Challenge.String(), userHandle)
	reconcileCompletion := map[string]any{
		"operation_id": reviewBody.Review.OperationID, "ceremony_id": reconcileOptions.CeremonyID,
		"confirm_exact_scope": true, "assertion": json.RawMessage(reconcileAssertion),
	}
	reconciled := fullForgetAPITestRequest(t, handler, http.MethodPost, "/api/v1/storage/full-forget/reconcile/complete", reconcileCompletion, secondOwnerSession)
	if reconciled.Code != http.StatusOK {
		t.Fatalf("POST fresh exact-action reconciliation after restart = %d %s; want 200", reconciled.Code, reconciled.Body.String())
	}
	var receiptBody struct {
		Receipt api.ContinuityFullForgetReceipt `json:"receipt"`
	}
	if err := json.Unmarshal(reconciled.Body.Bytes(), &receiptBody); err != nil {
		t.Fatalf("decode reconciled full-forget receipt: %v", err)
	}
	if receiptBody.Receipt.OperationID != reviewBody.Review.OperationID || !receiptBody.Receipt.ActiveItemAbsent ||
		!receiptBody.Receipt.TargetAbsentFromEveryBackup || !receiptBody.Receipt.InventoryComplete ||
		receiptBody.Receipt.SecureErasure || receiptBody.Receipt.RollbackProtection || receiptBody.Receipt.IndependentFreshnessQualified {
		t.Fatalf("synthetic full-forget receipt = %+v; want exact logical removal with limits retained", receiptBody.Receipt)
	}

	replayed := fullForgetAPITestRequest(t, handler, http.MethodPost, "/api/v1/storage/full-forget/reconcile/complete", reconcileCompletion, secondOwnerSession)
	if replayed.Code != http.StatusConflict {
		t.Fatalf("POST replayed reconciliation assertion = %d %s; want 409", replayed.Code, replayed.Body.String())
	}
	finalStatusResponse := fullForgetAPITestRequest(t, handler, http.MethodGet, operationPath, nil, secondOwnerSession)
	var finalStatus api.ContinuityFullForgetOperationStatus
	if finalStatusResponse.Code != http.StatusOK || json.Unmarshal(finalStatusResponse.Body.Bytes(), &finalStatus) != nil ||
		finalStatus.State != "complete" || finalStatus.Receipt == nil || finalStatus.Receipt.ReceiptSHA256 != receiptBody.Receipt.ReceiptSHA256 {
		t.Fatalf("GET completed operation after replay = %d %+v %s; want the one persisted matching receipt", finalStatusResponse.Code, finalStatus, finalStatusResponse.Body.String())
	}
	finalRecord, exists, err := readFullForgetOperationRecord(ctx, fixture.root, false)
	if err != nil || !exists || finalRecord.State != "complete" || len(finalRecord.ReconciliationActionEvidence) != 1 ||
		finalRecord.OwnerActionEvidence == nil || finalRecord.ReconciliationActionEvidence[0].ActionSHA256 != finalRecord.OwnerActionEvidence.ActionSHA256 {
		t.Fatalf("final synthetic full-forget proof journal = state %q exists=%t initial=%t reconciliation=%d err=%v; want both exact proofs and one reconciliation", finalRecord.State, exists, finalRecord.OwnerActionEvidence != nil, len(finalRecord.ReconciliationActionEvidence), err)
	}
	finalSnapshot, err := inspectFullForgetWithSharedLease(t, ctx, coordinator.journal, coordinator.storage, fixture.targetID)
	if err != nil || finalSnapshot.ActiveItem.Present || !finalSnapshot.InventoryComplete {
		t.Fatalf("inspect SQLCipher target after API reconciliation = present=%t complete=%t err=%v; want exact target absent and complete inventory", finalSnapshot.ActiveItem.Present, finalSnapshot.InventoryComplete, err)
	}
	assertFullForgetBackupRows(t, fixture, finalSnapshot, fixture.targetID)
}

func newFullForgetAPITestCoordinator(t *testing.T, fixture sqlCipherFullForgetFixture, protector *fullForgetSyntheticKeyProtector) *fullForgetCoordinator {
	t.Helper()
	journal, err := newFileRestoreJournalOperations(fixture.root)
	if err != nil {
		t.Fatalf("open synthetic full-forget journal: %v", err)
	}
	storage, err := newSQLCipherFullForgetStorage(&Opener{ownerSID: protector.ownerSID, protector: protector}, fixture.root, journal, false)
	if err != nil {
		t.Fatalf("open synthetic full-forget SQLCipher storage: %v", err)
	}
	coordinator, err := newProofBackedFullForgetCoordinator(storage, journal, false)
	if err != nil {
		t.Fatalf("create synthetic proof-backed full-forget coordinator: %v", err)
	}
	return coordinator
}

func newFullForgetAPITestHandler(t *testing.T, manager *ownerauth.Manager, coordinator *fullForgetCoordinator) interface {
	http.Handler
	Close()
} {
	t.Helper()
	workflow := &fullForgetAPITestWorkflow{coordinator: coordinator}
	handler, err := api.NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizerAndOwnerVerification(
		nil, nil, nil, nil, nil, nil, nil, nil, nil,
		fullForgetAPITestRouteAuthorizer{}, manager, "127.0.0.1:8787", api.PackagedUIOrigin,
	)
	if err != nil {
		t.Fatalf("create mounted synthetic full-forget API handler: %v", err)
	}
	closeable, ok := handler.(interface {
		http.Handler
		Close()
	})
	if !ok {
		t.Fatalf("synthetic API handler type %T does not expose service close", handler)
	}
	if err := api.ConfigureContinuityFullForgetWorkflow(closeable, workflow); err != nil {
		closeable.Close()
		t.Fatalf("configure synthetic-only full-forget workflow: %v", err)
	}
	return closeable
}

func enrollFullForgetAPITestOwner(t *testing.T, handler http.Handler) (*fullForgetAPITestAuthenticator, []byte) {
	t.Helper()
	authenticator, err := newFullForgetAPITestAuthenticator()
	if err != nil {
		t.Fatalf("create synthetic WebAuthn authenticator: %v", err)
	}
	optionsResponse := fullForgetAPITestRequest(t, handler, http.MethodPost, "/api/v1/owner-verification/enrollment/options", map[string]any{}, nil)
	if optionsResponse.Code != http.StatusOK {
		t.Fatalf("POST synthetic owner enrollment options = %d %s; want 200", optionsResponse.Code, optionsResponse.Body.String())
	}
	var options ownerauth.RegistrationOptions
	if err := json.Unmarshal(optionsResponse.Body.Bytes(), &options); err != nil {
		t.Fatalf("decode synthetic owner enrollment options: %v", err)
	}
	encodedUserHandle, ok := options.Options.Response.User.ID.(string)
	if !ok {
		t.Fatalf("synthetic owner user handle type = %T; want base64url string", options.Options.Response.User.ID)
	}
	userHandle, err := base64.RawURLEncoding.DecodeString(encodedUserHandle)
	if err != nil {
		t.Fatalf("decode synthetic owner user handle: %v", err)
	}
	registration, err := authenticator.registrationResponse(options.Options.Response.RelyingParty.ID, fullForgetAPITestOrigin, options.Options.Response.Challenge.String())
	if err != nil {
		t.Fatalf("build synthetic WebAuthn registration response: %v", err)
	}
	completed := fullForgetAPITestRequest(t, handler, http.MethodPost, "/api/v1/owner-verification/enrollment/complete", map[string]any{
		"ceremony_id": options.CeremonyID, "credential": json.RawMessage(registration),
	}, nil)
	if completed.Code != http.StatusOK {
		t.Fatalf("POST synthetic owner enrollment completion = %d %s; want 200", completed.Code, completed.Body.String())
	}
	return authenticator, userHandle
}

func beginFullForgetAPITestOwnerSession(t *testing.T, handler http.Handler, authenticator *fullForgetAPITestAuthenticator, userHandle []byte) *http.Cookie {
	t.Helper()
	optionsResponse := fullForgetAPITestRequest(t, handler, http.MethodPost, "/api/v1/owner-session/options", map[string]any{}, nil)
	if optionsResponse.Code != http.StatusOK {
		t.Fatalf("POST synthetic owner-session options = %d %s; want 200", optionsResponse.Code, optionsResponse.Body.String())
	}
	var options ownerauth.ActionOptions
	if err := json.Unmarshal(optionsResponse.Body.Bytes(), &options); err != nil {
		t.Fatalf("decode synthetic owner-session options: %v", err)
	}
	assertion := fullForgetAPITestAssertion(t, authenticator, options.Options.Response.Challenge.String(), userHandle)
	completed := fullForgetAPITestRequest(t, handler, http.MethodPost, "/api/v1/owner-session/complete", map[string]any{
		"ceremony_id": options.CeremonyID, "assertion": json.RawMessage(assertion),
	}, nil)
	if completed.Code != http.StatusOK {
		t.Fatalf("POST synthetic owner-session completion = %d %s; want 200", completed.Code, completed.Body.String())
	}
	for _, cookie := range completed.Result().Cookies() {
		if cookie.Name == fullForgetAPITestCookie && cookie.Value != "" {
			return cookie
		}
	}
	t.Fatalf("owner-session completion omitted %q cookie", fullForgetAPITestCookie)
	return nil
}

func fullForgetAPITestAssertion(t *testing.T, authenticator *fullForgetAPITestAuthenticator, challenge string, userHandle []byte) []byte {
	t.Helper()
	assertion, err := authenticator.assertionResponse(fullForgetAPITestRPID, fullForgetAPITestOrigin, challenge, userHandle)
	if err != nil {
		t.Fatalf("build synthetic WebAuthn assertion: %v", err)
	}
	return assertion
}

func fullForgetAPITestRequest(t *testing.T, handler http.Handler, method, path string, body any, session *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	encoded := ""
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal synthetic API request: %v", err)
		}
		encoded = string(data)
	}
	request := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, strings.NewReader(encoded))
	request.Header.Set("Origin", api.PackagedUIOrigin)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if session != nil {
		request.AddCookie(session)
	}
	peer := verifiedtransport.PackagedBrokerPipeClient{PID: 4242, PackageFamily: "DarthCeltic.BHG_synthetic"}
	request = request.WithContext(verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(request.Context(), peer))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func jsonFieldIsFullForgetAPITest(t *testing.T, data []byte, field string, expected bool) bool {
	t.Helper()
	var response map[string]json.RawMessage
	if err := json.Unmarshal(data, &response); err != nil {
		t.Fatalf("decode synthetic API response: %v; body=%s", err, data)
	}
	value, ok := response[field]
	if !ok {
		return false
	}
	var actual bool
	if err := json.Unmarshal(value, &actual); err != nil {
		t.Fatalf("decode synthetic API response field %q: %v", field, err)
	}
	return actual == expected
}

type fullForgetAPITestWorkflow struct {
	coordinator *fullForgetCoordinator
}

func (workflow *fullForgetAPITestWorkflow) Status(context.Context) (api.ContinuityFullForgetStatus, error) {
	return api.ContinuityFullForgetStatus{
		Available: true, StorageQualified: true, OwnerApprovalQualified: true, SyntheticOnly: true,
		Blockers: []string{},
	}, nil
}

func (workflow *fullForgetAPITestWorkflow) Review(ctx context.Context, operationID, ownerSessionID, itemID string) (api.ContinuityFullForgetReview, error) {
	review, err := workflow.coordinator.Review(ctx, operationID, ownerSessionID, itemID)
	if err != nil {
		return api.ContinuityFullForgetReview{}, err
	}
	return fullForgetAPITestReviewToAPI(review), nil
}

func (workflow *fullForgetAPITestWorkflow) Confirm(
	ctx context.Context,
	ownerSessionID, ownerBindingSHA256 string,
	apiReview api.ContinuityFullForgetReview,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) (api.ContinuityFullForgetReceipt, error) {
	receipt, err := workflow.coordinator.ConfirmOwnerActionProof(ctx, ownerSessionID, ownerBindingSHA256,
		fullForgetAPITestReviewFromAPI(apiReview), action, proof)
	if err != nil {
		return api.ContinuityFullForgetReceipt{}, err
	}
	return fullForgetAPITestReceiptToAPI(receipt), nil
}

func (workflow *fullForgetAPITestWorkflow) OperationStatus(ctx context.Context, ownerBindingSHA256, operationID string) (api.ContinuityFullForgetOperationStatus, error) {
	status, err := workflow.coordinator.OperationStatus(ctx, ownerBindingSHA256, operationID)
	if err != nil {
		return api.ContinuityFullForgetOperationStatus{}, err
	}
	result := api.ContinuityFullForgetOperationStatus{
		State: status.State, Review: fullForgetAPITestReviewToAPI(status.Review), OwnerBindingSHA256: status.OwnerBindingSHA256,
	}
	if status.Receipt != nil {
		receipt := fullForgetAPITestReceiptToAPI(*status.Receipt)
		result.Receipt = &receipt
	}
	return result, nil
}

func (workflow *fullForgetAPITestWorkflow) Reconcile(ctx context.Context, ownerBindingSHA256, operationID string, action authority.OwnerAction, proof authority.VerifiedOwnerAction) (api.ContinuityFullForgetReceipt, error) {
	receipt, err := workflow.coordinator.Reconcile(ctx, ownerBindingSHA256, operationID, action, proof)
	if err != nil {
		return api.ContinuityFullForgetReceipt{}, err
	}
	return fullForgetAPITestReceiptToAPI(receipt), nil
}

func fullForgetAPITestReviewToAPI(review FullForgetReview) api.ContinuityFullForgetReview {
	return api.ContinuityFullForgetReview{
		OperationID: review.OperationID, OwnerSessionSHA256: review.OwnerSessionSHA256,
		StoreID: review.StoreID, StoreRevision: review.StoreRevision,
		ItemID: review.ItemID, ItemVersion: review.ItemVersion, ItemSHA256: review.ItemSHA256,
		InventorySHA256: review.InventorySHA256, BackupCount: review.BackupCount,
		RetainedGenerationCount:       review.RetainedGenerationCount,
		RetainedGenerationTargetCount: review.RetainedGenerationTargetCount,
		ActionSHA256:                  review.ActionSHA256, Scope: review.Scope,
	}
}

func fullForgetAPITestReviewFromAPI(review api.ContinuityFullForgetReview) FullForgetReview {
	return FullForgetReview{
		OperationID: review.OperationID, OwnerSessionSHA256: review.OwnerSessionSHA256,
		StoreID: review.StoreID, StoreRevision: review.StoreRevision,
		ItemID: review.ItemID, ItemVersion: review.ItemVersion, ItemSHA256: review.ItemSHA256,
		InventorySHA256: review.InventorySHA256, BackupCount: review.BackupCount,
		RetainedGenerationCount:       review.RetainedGenerationCount,
		RetainedGenerationTargetCount: review.RetainedGenerationTargetCount,
		ActionSHA256:                  review.ActionSHA256, Scope: review.Scope,
	}
}

func fullForgetAPITestReceiptToAPI(receipt FullForgetCompletionReceipt) api.ContinuityFullForgetReceipt {
	return api.ContinuityFullForgetReceipt{
		Version: receipt.Version, OperationID: receipt.OperationID, Scope: receipt.Scope,
		StoreID: receipt.StoreID, StoreRevisionBefore: receipt.StoreRevisionBefore,
		StoreRevisionAfter: receipt.StoreRevisionAfter, ItemID: receipt.ItemID,
		ItemSHA256: receipt.ItemSHA256, InventorySHA256Before: receipt.InventorySHA256Before,
		InventorySHA256After: receipt.InventorySHA256After, BackupCopiesReviewed: receipt.BackupCopiesReviewed,
		BackupCopiesRewritten:        receipt.BackupCopiesRewritten,
		RetainedGenerationsReviewed:  receipt.RetainedGenerationsReviewed,
		RetainedGenerationsRewritten: receipt.RetainedGenerationsRewritten,
		ActiveItemAbsent:             receipt.ActiveItemAbsent, TargetAbsentFromEveryBackup: receipt.TargetAbsentFromEveryBackup,
		TargetAbsentFromEveryRetainedGeneration: receipt.TargetAbsentFromEveryRetainedGeneration,
		InventoryComplete:                       receipt.InventoryComplete, ExternalCopiesAffected: receipt.ExternalCopiesAffected,
		SecureErasure: receipt.SecureErasure, RollbackProtection: receipt.RollbackProtection,
		IndependentFreshnessQualified: receipt.IndependentFreshnessQualified,
		CompletedAt:                   receipt.CompletedAt, ReceiptSHA256: receipt.ReceiptSHA256,
	}
}

type fullForgetAPITestRouteAuthorizer struct{}

func (fullForgetAPITestRouteAuthorizer) SecurityBoundaryStatus() api.SecurityBoundaryStatus {
	return api.SecurityBoundaryStatus{
		RuntimeMode: "windows-packaged-broker", SameUserProcessIsolation: "qualified", OwnerVerification: "qualified",
		SensitiveAuthorizationAvailable: true, ProviderWritesEnabled: false,
		Disclosure: "Synthetic route admission fixture only; no installed boundary or owner qualification is implied.",
	}
}

func (fullForgetAPITestRouteAuthorizer) AuthorizeSensitiveAction(context.Context, *http.Request) error {
	return errors.New("generic sensitive authorization is not part of this synthetic route test")
}

type fullForgetAPITestAuthenticator struct {
	privateKey   *ecdsa.PrivateKey
	credentialID []byte
	counter      uint32
}

func newFullForgetAPITestAuthenticator() (*fullForgetAPITestAuthenticator, error) {
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	credentialID := make([]byte, 32)
	if _, err := rand.Read(credentialID); err != nil {
		return nil, err
	}
	return &fullForgetAPITestAuthenticator{privateKey: privateKey, credentialID: credentialID}, nil
}

func (authenticator *fullForgetAPITestAuthenticator) registrationResponse(rpID, origin, challenge string) ([]byte, error) {
	clientData, err := json.Marshal(map[string]any{
		"type": "webauthn.create", "challenge": challenge, "origin": origin, "crossOrigin": false,
	})
	if err != nil {
		return nil, err
	}
	publicKey, err := cbor.Marshal(map[int]any{
		1: 2, 3: -7, -1: 1,
		-2: authenticator.privateKey.PublicKey.X.FillBytes(make([]byte, 32)),
		-3: authenticator.privateKey.PublicKey.Y.FillBytes(make([]byte, 32)),
	})
	if err != nil {
		return nil, err
	}
	attestedCredentialData := append(fullForgetAPITestAuthenticatorData(rpID, 0x45, 0), make([]byte, 16)...)
	attestedCredentialData = append(attestedCredentialData, byte(len(authenticator.credentialID)>>8), byte(len(authenticator.credentialID)))
	attestedCredentialData = append(attestedCredentialData, authenticator.credentialID...)
	attestedCredentialData = append(attestedCredentialData, publicKey...)
	attestationObject, err := cbor.Marshal(map[string]any{
		"fmt": "none", "attStmt": map[string]any{}, "authData": attestedCredentialData,
	})
	if err != nil {
		return nil, err
	}
	encodedID := base64.RawURLEncoding.EncodeToString(authenticator.credentialID)
	return json.Marshal(map[string]any{
		"id": encodedID, "rawId": encodedID, "type": "public-key", "authenticatorAttachment": "platform",
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"attestationObject": base64.RawURLEncoding.EncodeToString(attestationObject),
			"transports":        []string{"internal"},
		},
		"clientExtensionResults": map[string]any{},
	})
}

func (authenticator *fullForgetAPITestAuthenticator) assertionResponse(rpID, origin, challenge string, userHandle []byte) ([]byte, error) {
	clientData, err := json.Marshal(map[string]any{
		"type": "webauthn.get", "challenge": challenge, "origin": origin, "crossOrigin": false,
	})
	if err != nil {
		return nil, err
	}
	authenticator.counter++
	authenticatorData := fullForgetAPITestAuthenticatorData(rpID, 0x05, authenticator.counter)
	clientDataHash := sha256.Sum256(clientData)
	signedData := append(append([]byte(nil), authenticatorData...), clientDataHash[:]...)
	digest := sha256.Sum256(signedData)
	r, s, err := ecdsa.Sign(rand.Reader, authenticator.privateKey, digest[:])
	if err != nil {
		return nil, err
	}
	signature, err := asn1.Marshal(struct {
		R *big.Int
		S *big.Int
	}{R: r, S: s})
	if err != nil {
		return nil, err
	}
	encodedID := base64.RawURLEncoding.EncodeToString(authenticator.credentialID)
	return json.Marshal(map[string]any{
		"id": encodedID, "rawId": encodedID, "type": "public-key", "authenticatorAttachment": "platform",
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"authenticatorData": base64.RawURLEncoding.EncodeToString(authenticatorData),
			"signature":         base64.RawURLEncoding.EncodeToString(signature),
			"userHandle":        base64.RawURLEncoding.EncodeToString(userHandle),
		},
		"clientExtensionResults": map[string]any{},
	})
}

func fullForgetAPITestAuthenticatorData(rpID string, flags byte, counter uint32) []byte {
	data := make([]byte, 37)
	rpIDHash := sha256.Sum256([]byte(rpID))
	copy(data[:32], rpIDHash[:])
	data[32] = flags
	binary.BigEndian.PutUint32(data[33:], counter)
	return data
}

func fullForgetAPITestOperationID(value string) bool {
	if len(value) != 32 || value != strings.ToLower(value) {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 16
}
