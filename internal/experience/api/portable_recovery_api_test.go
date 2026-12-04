package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

type fakePortableRecoveryOwner struct {
	export                         privatepersonal.PortableArchiveExport
	exportErr                      error
	preview                        privatepersonal.PortableRestorePreview
	previewErr                     error
	createCalls                    int
	verifyCalls                    int
	confirmCalls                   int
	previewCalls                   int
	verifyErr                      error
	confirmErr                     error
	confirmedID                    string
	confirmedSHA                   string
	confirmed                      privatepersonal.PortableArchiveDeliveryProof
	verification                   privatepersonal.PortableArchiveDeliveryProof
	archive                        []byte
	recoveryKey                    []byte
	checkpointStatus               privatepersonal.PortableRecoveryCheckpointStatus
	checkpointStatusErr            error
	candidateInventory             privatepersonal.PortableRestoreCandidateInventory
	candidateInventoryErr          error
	candidateInventoryCalls        int
	candidateDiscardResult         privatepersonal.PortableRestoreCandidateDiscardResult
	candidateDiscardErr            error
	candidateDiscardCalls          int
	candidateDiscardID             string
	candidateDiscardDatabaseSHA256 string
	candidateDiscardKeySHA256      string
}

type fakePortableRecoveryStatusStore struct {
	privatepersonal.Store
	status privatepersonal.Status
}

func (store fakePortableRecoveryStatusStore) Status(context.Context) (privatepersonal.Status, error) {
	return store.status, nil
}

func TestConfigureSyntheticPortableRecoveryOwnerDoesNotExposeGeneralPassportStore(t *testing.T) {
	ownerSession := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	sessions := &fakeGmailOwnerSessionResolver{owner: ownerSession}
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
	ceremony := &passportRestartAcceptanceTestCeremony{acceptValidSyntheticProof: true}
	handler.(*closeableHandler).api.ownerVerification = ceremony
	store := fakePortableRecoveryStatusStore{status: syntheticRestoreTestStoreStatus()}
	workflow := &fakePortableRecoveryOwner{exportErr: privatepersonal.ErrUnavailable}
	if err := ConfigureSyntheticPortableRecoveryOwner(handler, store, workflow); err != nil {
		t.Fatalf("ConfigureSyntheticPortableRecoveryOwner(): %v", err)
	}
	if handler.(*closeableHandler).api.passportStore != nil {
		t.Fatal("ConfigureSyntheticPortableRecoveryOwner() enabled the general Passport store surface")
	}

	request := localWriteRequest(http.MethodPost, "/api/v1/storage/portable-archives", `{"confirm_synthetic_only":true,"confirm_portable_export":true,"confirm_external_copy_limitation":true}`)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable || workflow.createCalls != 1 ||
		!strings.Contains(response.Body.String(), "BHG could not create and verify a portable synthetic archive") {
		t.Fatalf("synthetic portable archive create = status %d, owner calls %d, body %q; want configured owner called and its unavailable result returned", response.Code, workflow.createCalls, response.Body.String())
	}

	statusResponse := httptest.NewRecorder()
	handler.ServeHTTP(statusResponse, localWriteRequest(http.MethodGet, "/api/v1/passport/data/status", ""))
	if statusResponse.Code != http.StatusOK || !strings.Contains(statusResponse.Body.String(), `"configured":false`) {
		t.Fatalf("general Passport status after synthetic recovery configuration = %d %s; want unconfigured", statusResponse.Code, statusResponse.Body.String())
	}
}

func TestConfigureSyntheticPortableRecoveryOwnerRejectsTypedNilStore(t *testing.T) {
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, &fakeGmailOwnerSessionResolver{})
	var store *fakePortableRecoveryStatusStore
	workflow := &fakePortableRecoveryOwner{}
	if err := ConfigureSyntheticPortableRecoveryOwner(handler, store, workflow); err == nil {
		t.Fatal("ConfigureSyntheticPortableRecoveryOwner() accepted a typed-nil status store")
	}
	api := handler.(*closeableHandler).api
	if !nilPortableRecoveryOwner(api.portableRecoveryOwner) || !nilPortableRecoveryStatusReader(api.portableRecoveryStatusStore) {
		t.Fatal("failed configuration partially attached a synthetic portable recovery workflow")
	}
}

func TestPortableRestoreOwnerFlowPersistsVerifiedExactActionBeforeActivation(t *testing.T) {
	ownerSession := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	candidateID := strings.Repeat("c", 32)
	workflow := &portableRestoreOwnerFlowFake{review: privatepersonal.PortableRestoreReview{
		CandidateID: candidateID, VaultID: "synthetic-vault", SnapshotSHA256: strings.Repeat("a", 64),
		PriorVaultSHA256: strings.Repeat("b", 64), PriorVaultSizeBytes: 4096, CandidateSizeBytes: 2048,
		CheckpointSequence: 9, CheckpointSHA256: strings.Repeat("d", 64),
		RetentionPolicyID: "bhg.portable-restore-retention", RetentionPolicyVersion: 1,
		RetentionChoice: "keep-displaced-encrypted-generation", RetentionPolicySHA256: strings.Repeat("e", 64),
		ActionSHA256: strings.Repeat("f", 64), ActivationAllowed: false, ReviewedAt: time.Now().UTC(),
	}, activation: privatepersonal.PortableRestoreActivation{
		State: "committed", VaultID: "synthetic-vault", CandidateID: candidateID,
		SnapshotSHA256: strings.Repeat("a", 64), FreshExportRequired: true,
		RetentionChoice: "keep-displaced-encrypted-generation", RetentionPolicySHA256: strings.Repeat("e", 64),
		DisplacedGenerationRetained: true, ActivationAvailableInProduct: false,
	}}
	sessions := &fakeGmailOwnerSessionResolver{owner: ownerSession}
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
	ceremony := &passportRestartAcceptanceTestCeremony{acceptValidSyntheticProof: true}
	wrapped := handler.(*closeableHandler)
	wrapped.api.ownerVerification = ceremony
	store := &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus()}
	if err := ConfigurePassportAPI(handler, store, ownerSession.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(): %v", err)
	}
	if err := ConfigurePortableRecoveryOwner(handler, workflow); err != nil {
		t.Fatalf("ConfigurePortableRecoveryOwner(): %v", err)
	}

	reviewRequest := localWriteRequest(http.MethodPost, "/api/v1/storage/portable-restore/"+candidateID+"/review",
		`{"confirm_exact_restore":true,"retention_choice":"keep-displaced-encrypted-generation"}`)
	reviewResponse := httptest.NewRecorder()
	handler.ServeHTTP(reviewResponse, reviewRequest)
	var prepared portableRestoreReviewResponse
	if err := json.Unmarshal(reviewResponse.Body.Bytes(), &prepared); reviewResponse.Code != http.StatusCreated || err != nil ||
		prepared.Review.ActionSHA256 != workflow.review.ActionSHA256 || prepared.Review.CheckpointSHA256 != workflow.review.CheckpointSHA256 ||
		prepared.OwnerApproval.CeremonyID == "" || prepared.TransactionID == "" || prepared.ApprovalID == "" || workflow.activationCalls != 0 {
		t.Fatalf("portable restore review = %d %s error=%v calls=%d; want exact challenge and no activation", reviewResponse.Code, reviewResponse.Body.String(), err, workflow.activationCalls)
	}
	expectedAction, err := privatepersonal.PortableRestoreOwnerAction(ownerSession.OwnerID, prepared.TransactionID, prepared.Review)
	if err != nil || ceremony.begun[0] != expectedAction || expectedAction.PayloadSHA256 != prepared.Review.ActionSHA256 ||
		expectedAction.EvidenceSHA256 == "" {
		t.Fatalf("review owner action = %+v, error %v; want owner-bound restore and checkpoint digest", ceremony.begun, err)
	}

	activationBody, err := json.Marshal(portableRestoreActivationRequest{
		CeremonyID: prepared.OwnerApproval.CeremonyID, Assertion: json.RawMessage(`{"test":true}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	activateRequest := localWriteRequest(http.MethodPost, "/api/v1/storage/portable-restore/"+candidateID+"/activate", string(activationBody))
	activateResponse := httptest.NewRecorder()
	handler.ServeHTTP(activateResponse, activateRequest)
	var activated struct {
		TransactionID string                                    `json:"transaction_id"`
		ApprovalID    string                                    `json:"approval_id"`
		Activation    privatepersonal.PortableRestoreActivation `json:"activation"`
	}
	if err := json.Unmarshal(activateResponse.Body.Bytes(), &activated); activateResponse.Code != http.StatusOK || err != nil ||
		workflow.recordedCalls != 1 || workflow.activationCalls != 1 || !workflow.lastProof.Matches(workflow.lastAction) ||
		workflow.lastAction != expectedAction || activated.TransactionID != prepared.TransactionID ||
		activated.ApprovalID != prepared.ApprovalID || activated.Activation.State != "committed" {
		t.Fatalf("portable restore activation = %d %s error=%v record=%d activate=%d; want persisted exact proof before committed result", activateResponse.Code, activateResponse.Body.String(), err, workflow.recordedCalls, workflow.activationCalls)
	}
	statusBody, err := json.Marshal(portableRestoreStatusRequest{
		CandidateID: candidateID, TransactionID: prepared.TransactionID, ApprovalID: prepared.ApprovalID,
		Retention: prepared.Review.RetentionChoice,
	})
	if err != nil {
		t.Fatal(err)
	}
	statusResponse := httptest.NewRecorder()
	handler.ServeHTTP(statusResponse, localWriteRequest(http.MethodPost, "/api/v1/storage/portable-restore/status", string(statusBody)))
	var status privatepersonal.PortableRestoreOwnerActionStatus
	if err := json.Unmarshal(statusResponse.Body.Bytes(), &status); statusResponse.Code != http.StatusOK || err != nil ||
		status.State != "committed" || status.TransactionID != prepared.TransactionID || status.ApprovalID != prepared.ApprovalID {
		t.Fatalf("read exact restore status = %d %s error=%v; want committed exact transaction", statusResponse.Code, statusResponse.Body.String(), err)
	}
	replay := httptest.NewRecorder()
	handler.ServeHTTP(replay, localWriteRequest(http.MethodPost,
		"/api/v1/storage/portable-restore/"+candidateID+"/activate", string(activationBody)))
	if replay.Code != http.StatusConflict || workflow.recordedCalls != 1 || workflow.activationCalls != 1 {
		t.Fatalf("portable restore approval replay = %d records=%d activations=%d; want conflict without another use", replay.Code, workflow.recordedCalls, workflow.activationCalls)
	}
}

func TestPortableRestoreOwnerFlowReconcilesTheSamePersistedActionAfterUnknownOutcome(t *testing.T) {
	ownerSession := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	candidateID := strings.Repeat("c", 32)
	workflow := &portableRestoreOwnerFlowFake{
		review: privatepersonal.PortableRestoreReview{
			CandidateID: candidateID, VaultID: "synthetic-vault", SnapshotSHA256: strings.Repeat("a", 64),
			PriorVaultSHA256: strings.Repeat("b", 64), PriorVaultSizeBytes: 4096, CandidateSizeBytes: 2048,
			CheckpointSequence: 9, CheckpointSHA256: strings.Repeat("d", 64),
			RetentionPolicyID: "bhg.portable-restore-retention", RetentionPolicyVersion: 1,
			RetentionChoice: "keep-displaced-encrypted-generation", RetentionPolicySHA256: strings.Repeat("e", 64),
			ActionSHA256: strings.Repeat("f", 64), ReviewedAt: time.Now().UTC(),
		},
		activation: privatepersonal.PortableRestoreActivation{
			State: "committed", VaultID: "synthetic-vault", CandidateID: candidateID,
			SnapshotSHA256: strings.Repeat("a", 64), FreshExportRequired: true,
			RetentionChoice: "keep-displaced-encrypted-generation", RetentionPolicySHA256: strings.Repeat("e", 64),
			DisplacedGenerationRetained: true, ActivationAvailableInProduct: false,
		}, activationErr: errors.New("synthetic response loss after durable authorization"),
	}
	sessions := &fakeGmailOwnerSessionResolver{owner: ownerSession}
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
	ceremony := &passportRestartAcceptanceTestCeremony{acceptValidSyntheticProof: true}
	wrapped := handler.(*closeableHandler)
	wrapped.api.ownerVerification = ceremony
	if err := ConfigurePassportAPI(handler, &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus()}, ownerSession.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(): %v", err)
	}
	if err := ConfigurePortableRecoveryOwner(handler, workflow); err != nil {
		t.Fatalf("ConfigurePortableRecoveryOwner(): %v", err)
	}

	reviewResponse := httptest.NewRecorder()
	handler.ServeHTTP(reviewResponse, localWriteRequest(http.MethodPost,
		"/api/v1/storage/portable-restore/"+candidateID+"/review",
		`{"confirm_exact_restore":true,"retention_choice":"keep-displaced-encrypted-generation"}`))
	var prepared portableRestoreReviewResponse
	if err := json.Unmarshal(reviewResponse.Body.Bytes(), &prepared); reviewResponse.Code != http.StatusCreated || err != nil {
		t.Fatalf("portable restore review = %d %s error=%v", reviewResponse.Code, reviewResponse.Body.String(), err)
	}
	activationBody, err := json.Marshal(portableRestoreActivationRequest{
		CeremonyID: prepared.OwnerApproval.CeremonyID, Assertion: json.RawMessage(`{"test":true}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	activateResponse := httptest.NewRecorder()
	handler.ServeHTTP(activateResponse, localWriteRequest(http.MethodPost,
		"/api/v1/storage/portable-restore/"+candidateID+"/activate", string(activationBody)))
	if activateResponse.Code != http.StatusConflict || workflow.recordedCalls != 1 || workflow.activationCalls != 1 ||
		!strings.Contains(activateResponse.Body.String(), `"outcome":"unknown"`) {
		t.Fatalf("unknown activation response = %d %s record=%d activate=%d; want one durable proof and no automatic retry",
			activateResponse.Code, activateResponse.Body.String(), workflow.recordedCalls, workflow.activationCalls)
	}

	statusBody, err := json.Marshal(portableRestoreStatusRequest{
		CandidateID: candidateID, TransactionID: prepared.TransactionID, ApprovalID: prepared.ApprovalID,
		Retention: prepared.Review.RetentionChoice,
	})
	if err != nil {
		t.Fatal(err)
	}
	statusResponse := httptest.NewRecorder()
	handler.ServeHTTP(statusResponse, localWriteRequest(http.MethodPost,
		"/api/v1/storage/portable-restore/status", string(statusBody)))
	var pending privatepersonal.PortableRestoreOwnerActionStatus
	if err := json.Unmarshal(statusResponse.Body.Bytes(), &pending); statusResponse.Code != http.StatusOK || err != nil ||
		pending.State != "authorization-pending-no-journal" || pending.TransactionID != prepared.TransactionID {
		t.Fatalf("status after response loss = %d %s error=%v; want exact pending authorization", statusResponse.Code, statusResponse.Body.String(), err)
	}

	reconcileBody := `{"candidate_id":"` + candidateID + `","transaction_id":"` + prepared.TransactionID +
		`","approval_id":"` + prepared.ApprovalID + `","retention_choice":"keep-displaced-encrypted-generation","confirm_continue_exact_transaction":false}`
	refused := httptest.NewRecorder()
	handler.ServeHTTP(refused, localWriteRequest(http.MethodPost, "/api/v1/storage/portable-restore/reconcile", reconcileBody))
	if refused.Code != http.StatusBadRequest || workflow.reconcileCalls != 0 {
		t.Fatalf("unconfirmed reconciliation = %d %s calls=%d; want refusal without continuation", refused.Code, refused.Body.String(), workflow.reconcileCalls)
	}

	reconcileBody = strings.Replace(reconcileBody, `"confirm_continue_exact_transaction":false`, `"confirm_continue_exact_transaction":true`, 1)
	reconciled := httptest.NewRecorder()
	handler.ServeHTTP(reconciled, localWriteRequest(http.MethodPost, "/api/v1/storage/portable-restore/reconcile", reconcileBody))
	var result privatepersonal.PortableRestoreOwnerActionStatus
	if err := json.Unmarshal(reconciled.Body.Bytes(), &result); reconciled.Code != http.StatusOK || err != nil ||
		result.State != "committed" || result.Activation == nil || workflow.reconcileCalls != 1 ||
		workflow.recordedCalls != 1 || workflow.activationCalls != 1 {
		t.Fatalf("explicit exact reconciliation = %d %s error=%v reconcile=%d record=%d activate=%d; want one explicit continuation of the stored authorization",
			reconciled.Code, reconciled.Body.String(), err, workflow.reconcileCalls, workflow.recordedCalls, workflow.activationCalls)
	}
}

func (owner *fakePortableRecoveryOwner) CreatePortableArchive(context.Context) (privatepersonal.PortableArchiveExport, error) {
	owner.createCalls++
	result := owner.export
	result.Archive = append([]byte(nil), result.Archive...)
	result.RecoveryKey = append([]byte(nil), result.RecoveryKey...)
	return result, owner.exportErr
}

func (owner *fakePortableRecoveryOwner) VerifyPortableArchiveDelivery(_ context.Context, archiveID, archiveSHA256 string, archive, recoveryKey []byte) (privatepersonal.PortableArchiveDeliveryProof, error) {
	owner.verifyCalls++
	owner.archive = append([]byte(nil), archive...)
	owner.recoveryKey = append([]byte(nil), recoveryKey...)
	if owner.verifyErr != nil {
		return privatepersonal.PortableArchiveDeliveryProof{}, owner.verifyErr
	}
	proof := owner.verification
	if proof.Metadata.ID != "" && (proof.Metadata.ID != archiveID || proof.Metadata.ArchiveSHA256 != archiveSHA256) {
		return privatepersonal.PortableArchiveDeliveryProof{}, errors.New("verification proof does not match request")
	}
	return proof, nil
}

func (owner *fakePortableRecoveryOwner) ConfirmPortableArchiveExport(_ context.Context, proof privatepersonal.PortableArchiveDeliveryProof) error {
	owner.confirmCalls++
	owner.confirmed = proof
	owner.confirmedID = proof.Metadata.ID
	owner.confirmedSHA = proof.Metadata.ArchiveSHA256
	return owner.confirmErr
}

func (owner *fakePortableRecoveryOwner) PreviewPortableArchive(_ context.Context, archive, recoveryKey []byte) (privatepersonal.PortableRestorePreview, error) {
	owner.previewCalls++
	owner.archive = append([]byte(nil), archive...)
	owner.recoveryKey = append([]byte(nil), recoveryKey...)
	return owner.preview, owner.previewErr
}

func (*fakePortableRecoveryOwner) ReviewPortableRestore(context.Context, string, string, string, string, string) (privatepersonal.PortableRestoreReview, error) {
	return privatepersonal.PortableRestoreReview{}, errors.New("unexpected synthetic review call")
}

func (*fakePortableRecoveryOwner) ActivatePortableRestore(context.Context, string, string, string, string, string) (privatepersonal.PortableRestoreActivation, error) {
	return privatepersonal.PortableRestoreActivation{}, errors.New("unexpected synthetic activation call")
}

func (owner *fakePortableRecoveryOwner) ReadPortableRestoreCandidateInventory(context.Context) (privatepersonal.PortableRestoreCandidateInventory, error) {
	owner.candidateInventoryCalls++
	return owner.candidateInventory, owner.candidateInventoryErr
}

func (owner *fakePortableRecoveryOwner) DiscardPortableRestoreCandidate(_ context.Context, candidateID, databaseSHA256, quarantineKeySHA256 string) (privatepersonal.PortableRestoreCandidateDiscardResult, error) {
	owner.candidateDiscardCalls++
	owner.candidateDiscardID = candidateID
	owner.candidateDiscardDatabaseSHA256 = databaseSHA256
	owner.candidateDiscardKeySHA256 = quarantineKeySHA256
	return owner.candidateDiscardResult, owner.candidateDiscardErr
}

type portableRestoreOwnerFlowFake struct {
	fakePortableRecoveryOwner
	review            privatepersonal.PortableRestoreReview
	reviewCalls       int
	recordedCalls     int
	activationCalls   int
	lastCandidateID   string
	lastOwnerID       string
	lastTransactionID string
	lastApprovalID    string
	lastRetention     string
	lastAction        authority.OwnerAction
	lastProof         authority.VerifiedOwnerAction
	activation        privatepersonal.PortableRestoreActivation
	activationErr     error
	reconciled        bool
	reconcileCalls    int
}

func (owner *portableRestoreOwnerFlowFake) ReviewPortableRestore(_ context.Context, candidateID, ownerID, transactionID, approvalID, retention string) (privatepersonal.PortableRestoreReview, error) {
	owner.reviewCalls++
	owner.lastCandidateID, owner.lastOwnerID = candidateID, ownerID
	owner.lastTransactionID, owner.lastApprovalID, owner.lastRetention = transactionID, approvalID, retention
	return owner.review, nil
}

func (owner *portableRestoreOwnerFlowFake) RecordPortableRestoreOwnerAuthorization(_ context.Context, candidateID, ownerID, transactionID, approvalID, retention string, action authority.OwnerAction, proof authority.VerifiedOwnerAction) error {
	owner.recordedCalls++
	owner.lastCandidateID, owner.lastOwnerID = candidateID, ownerID
	owner.lastTransactionID, owner.lastApprovalID, owner.lastRetention = transactionID, approvalID, retention
	owner.lastAction, owner.lastProof = action, proof
	if !proof.Matches(action) || action.PayloadSHA256 != owner.review.ActionSHA256 {
		return errors.New("proof did not match exact synthetic restore review")
	}
	return nil
}

func (owner *portableRestoreOwnerFlowFake) ActivatePortableRestore(_ context.Context, candidateID, ownerID, transactionID, approvalID, retention string) (privatepersonal.PortableRestoreActivation, error) {
	owner.activationCalls++
	owner.lastCandidateID, owner.lastOwnerID = candidateID, ownerID
	owner.lastTransactionID, owner.lastApprovalID, owner.lastRetention = transactionID, approvalID, retention
	return owner.activation, owner.activationErr
}

func (owner *portableRestoreOwnerFlowFake) ReadPortableRestoreOwnerActionStatus(_ context.Context, candidateID, ownerID, transactionID, approvalID, _ string) (privatepersonal.PortableRestoreOwnerActionStatus, error) {
	if ownerID != owner.lastOwnerID || candidateID != owner.lastCandidateID || transactionID != owner.lastTransactionID || approvalID != owner.lastApprovalID {
		return privatepersonal.PortableRestoreOwnerActionStatus{
			CandidateID: candidateID, TransactionID: transactionID, ApprovalID: approvalID, State: "not-found",
		}, nil
	}
	state := "authorization-pending-no-journal"
	var activation *privatepersonal.PortableRestoreActivation
	if owner.activationCalls > 0 && owner.activationErr == nil || owner.reconciled {
		state = "committed"
		copy := owner.activation
		activation = &copy
	}
	return privatepersonal.PortableRestoreOwnerActionStatus{
		CandidateID: candidateID, TransactionID: transactionID, ApprovalID: approvalID,
		State: state, ActionSHA256: owner.review.ActionSHA256, Activation: activation,
	}, nil
}

func (owner *portableRestoreOwnerFlowFake) ReconcilePortableRestoreOwnerAction(_ context.Context, candidateID, ownerID, transactionID, approvalID, retention string) (privatepersonal.PortableRestoreActivation, error) {
	owner.reconcileCalls++
	if candidateID != owner.lastCandidateID || ownerID != owner.lastOwnerID || transactionID != owner.lastTransactionID ||
		approvalID != owner.lastApprovalID || retention != owner.lastRetention || !owner.lastProof.Matches(owner.lastAction) {
		return privatepersonal.PortableRestoreActivation{}, errors.New("synthetic exact stored authorization mismatch")
	}
	owner.reconciled = true
	return owner.activation, nil
}

func (owner *fakePortableRecoveryOwner) ReadPortableRecoveryCheckpointStatus(context.Context) (privatepersonal.PortableRecoveryCheckpointStatus, error) {
	if owner.checkpointStatus.State == "" {
		return privatepersonal.PortableRecoveryCheckpointStatus{State: "unverified"}, owner.checkpointStatusErr
	}
	return owner.checkpointStatus, owner.checkpointStatusErr
}

func TestPortableArchiveExportRequiresOwnerConsentAndDeliversOneTimeKeyWithoutJSONEncodingArchive(t *testing.T) {
	ownerSession := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	archive := []byte("BHG synthetic portable archive fixture")
	key := []byte(strings.Repeat("k", 32))
	archiveDigest := sha256.Sum256(archive)
	snapshotDigest := sha256.Sum256([]byte("synthetic database snapshot"))
	createdAt := time.Date(2026, time.November, 16, 16, 0, 0, 0, time.UTC)
	metadata := privatepersonal.PortableArchiveMetadata{
		ID: strings.Repeat("c", 32), CreatedAt: createdAt, ArchiveSizeBytes: int64(len(archive)),
		ArchiveSHA256: hex.EncodeToString(archiveDigest[:]), SnapshotSizeBytes: 128,
		SnapshotSHA256: hex.EncodeToString(snapshotDigest[:]), EngineVersion: "SQLCipher 4.20.0",
		CheckpointSequence: 4, CheckpointSHA256: strings.Repeat("e", 64), SourceVaultSHA256: strings.Repeat("f", 64),
		FreshnessStatus: "awaiting-owner-confirmation", OwnerActionRequired: true, OwnerConfirmationRequired: true,
	}
	export := privatepersonal.PortableArchiveExport{
		Metadata: metadata, Archive: archive, RecoveryKey: key,
	}
	for _, testCase := range []struct {
		name      string
		session   gmail.OwnerSession
		body      string
		status    privatepersonal.Status
		createErr error
		wantCode  int
		calls     int
	}{
		{name: "owner consent required", session: ownerSession, body: `{"confirm_synthetic_only":true}`, status: syntheticRestoreTestStoreStatus(), wantCode: http.StatusBadRequest},
		{name: "owner session required", body: `{"confirm_synthetic_only":true,"confirm_portable_export":true,"confirm_external_copy_limitation":true}`, status: syntheticRestoreTestStoreStatus(), wantCode: http.StatusUnauthorized},
		{name: "qualified real data remains gated", session: ownerSession, body: `{"confirm_synthetic_only":true,"confirm_portable_export":true,"confirm_external_copy_limitation":true}`, status: privatepersonal.Status{State: "encrypted-on-device", RealDataImportAllowed: true}, wantCode: http.StatusServiceUnavailable},
		{name: "checkpoint preparation failure releases no key or archive", session: ownerSession, body: `{"confirm_synthetic_only":true,"confirm_portable_export":true,"confirm_external_copy_limitation":true}`, status: syntheticRestoreTestStoreStatus(), createErr: errors.New("synthetic checkpoint preparation unavailable"), wantCode: http.StatusServiceUnavailable, calls: 1},
		{name: "synthetic export", session: ownerSession, body: `{"confirm_synthetic_only":true,"confirm_portable_export":true,"confirm_external_copy_limitation":true}`, status: syntheticRestoreTestStoreStatus(), wantCode: http.StatusCreated, calls: 1},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			workflow := &fakePortableRecoveryOwner{export: export, exportErr: testCase.createErr}
			sessions := &fakeGmailOwnerSessionResolver{owner: testCase.session}
			if testCase.session.OwnerID == "" {
				sessions.err = errors.New("owner session unavailable")
			}
			handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
			ceremony := &passportRestartAcceptanceTestCeremony{acceptValidSyntheticProof: true}
			if wrapped, ok := handler.(*closeableHandler); ok {
				wrapped.api.ownerVerification = ceremony
			} else {
				t.Fatalf("newGmailAPITestHandler() type = %T, want closeableHandler", handler)
			}
			store := &fakeManagedLocalBackupStore{status: testCase.status}
			if err := ConfigurePassportAPI(handler, store, ownerSession.OwnerID); err != nil {
				t.Fatalf("ConfigurePassportAPI(): %v", err)
			}
			if err := ConfigurePortableRecoveryOwner(handler, workflow); err != nil {
				t.Fatalf("ConfigurePortableRecoveryOwner(): %v", err)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/storage/portable-archives", testCase.body))
			if response.Code != testCase.wantCode || response.Header().Get("Cache-Control") != "no-store, no-cache, must-revalidate" {
				t.Fatalf("POST portable archive = %d %s, Cache-Control %q; want %d and no-store", response.Code, response.Body.String(), response.Header().Get("Cache-Control"), testCase.wantCode)
			}
			if workflow.createCalls != testCase.calls {
				t.Fatalf("CreatePortableArchive() calls = %d, want %d", workflow.createCalls, testCase.calls)
			}
			if testCase.wantCode != http.StatusCreated {
				if response.Header().Get(portableRecoveryKeyOnceHeader) != "" ||
					bytes.Contains(response.Body.Bytes(), key) || bytes.Contains(response.Body.Bytes(), archive) {
					t.Fatalf("failed portable export exposed its key or archive: headers=%v body=%q", response.Header(), response.Body.String())
				}
				return
			}
			if !strings.HasPrefix(response.Header().Get("Content-Type"), "application/json") ||
				response.Header().Get(portableRecoveryKeyOnceHeader) != "" || bytes.Contains(response.Body.Bytes(), key) || bytes.Contains(response.Body.Bytes(), archive) {
				t.Fatalf("portable archive preparation exposed key/archive or returned a non-JSON response: headers=%v body=%q", response.Header(), response.Body.String())
			}
			var prepared portableArchiveCreateResponse
			if err := json.Unmarshal(response.Body.Bytes(), &prepared); err != nil ||
				!samePortableArchiveMetadata(prepared.Archive, metadata) || prepared.OwnerApproval.CeremonyID == "" ||
				prepared.OwnerApproval.Action.Operation != "release_portable_recovery_archive" ||
				prepared.OwnerApproval.Action.PayloadSHA256 == "" || prepared.OwnerApproval.Options == nil ||
				prepared.OwnerApproval.Options.Response.Challenge.String() == "" {
				t.Fatalf("portable archive preparation = %+v, error %v; want exact archive metadata and owner challenge", prepared, err)
			}
			releaseBody, err := json.Marshal(portableArchiveReleaseRequest{
				CeremonyID: prepared.OwnerApproval.CeremonyID,
				Assertion:  json.RawMessage(`{"test":true}`),
			})
			if err != nil {
				t.Fatalf("marshal synthetic owner assertion: %v", err)
			}
			releaseRequest := localWriteRequest(http.MethodPost, "/api/v1/storage/portable-archives/"+metadata.ID+"/release", string(releaseBody))
			releaseResponse := httptest.NewRecorder()
			handler.ServeHTTP(releaseResponse, releaseRequest)
			if releaseResponse.Code != http.StatusCreated || releaseResponse.Header().Get("Content-Type") != portableRecoveryArchiveMIME ||
				releaseResponse.Header().Get(portableRecoveryKeyOnceHeader) != hex.EncodeToString(key) ||
				!strings.Contains(releaseResponse.Header().Get("Content-Disposition"), metadata.ID) ||
				!strings.Contains(releaseResponse.Header().Get("X-Content-Type-Options"), "nosniff") ||
				!bytes.Equal(releaseResponse.Body.Bytes(), archive) {
				t.Fatalf("exact owner release = %d headers=%v body=%q; want one-time binary archive and key", releaseResponse.Code, releaseResponse.Header(), releaseResponse.Body.String())
			}
			replayResponse := httptest.NewRecorder()
			handler.ServeHTTP(replayResponse, localWriteRequest(http.MethodPost,
				"/api/v1/storage/portable-archives/"+metadata.ID+"/release", string(releaseBody)))
			if replayResponse.Code != http.StatusConflict || replayResponse.Header().Get(portableRecoveryKeyOnceHeader) != "" {
				t.Fatalf("replay exact owner release = %d headers=%v body=%q; want refusal without key", replayResponse.Code, replayResponse.Header(), replayResponse.Body.String())
			}
		})
	}
}

func TestPortableRestorePreviewAuthenticatesOwnerAndReturnsOnlyQuarantineEvidence(t *testing.T) {
	ownerSession := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	archive := []byte("BHG synthetic portable archive fixture")
	archiveDigest := sha256.Sum256(archive)
	snapshotDigest := sha256.Sum256([]byte("synthetic database snapshot"))
	metadata := privatepersonal.PortableArchiveMetadata{
		ID: strings.Repeat("c", 32), CreatedAt: time.Date(2026, time.November, 16, 16, 0, 0, 0, time.UTC),
		ArchiveSizeBytes: int64(len(archive)), ArchiveSHA256: hex.EncodeToString(archiveDigest[:]),
		SnapshotSizeBytes: 128, SnapshotSHA256: hex.EncodeToString(snapshotDigest[:]),
		EngineVersion: "SQLCipher 4.20.0", CheckpointSequence: 4, FreshnessStatus: "current-at-export",
		OwnerActionRequired: true,
	}
	blocker := "Independent freshness checkpoint qualification is pending."
	workflow := &fakePortableRecoveryOwner{preview: privatepersonal.PortableRestorePreview{
		Archive: metadata,
		Preview: privatepersonal.LocalRestorePreview{
			QuarantineID: strings.Repeat("d", 32),
			Backup: privatepersonal.ManagedLocalBackup{
				ID: metadata.ID, CreatedAt: metadata.CreatedAt, SizeBytes: metadata.SnapshotSizeBytes,
				SHA256: metadata.SnapshotSHA256, EngineVersion: metadata.EngineVersion,
			},
			QuarantinedAt: time.Date(2026, time.November, 16, 16, 1, 0, 0, time.UTC),
			State:         "quarantined", DatabaseIntegrity: "verified-read-only", SchemaVersion: 1,
			StoreRevision: 3, ItemCount: 0, DeletionCheckpointStatus: "not-qualified",
			SyntheticOnly: true, Blockers: []string{blocker},
		},
		State: "quarantined", OlderArchivesStatus: "not-invalidated", Blockers: []string{blocker},
	}}
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, &fakeGmailOwnerSessionResolver{owner: ownerSession})
	store := &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus()}
	if err := ConfigurePassportAPI(handler, store, ownerSession.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(): %v", err)
	}
	if err := ConfigurePortableRecoveryOwner(handler, workflow); err != nil {
		t.Fatalf("ConfigurePortableRecoveryOwner(): %v", err)
	}
	request := localWriteRequest(http.MethodPost, "/api/v1/storage/portable-restore/preview", string(archive))
	request.Header.Set("Content-Type", portableRecoveryArchiveMIME)
	request.Header.Set(portableRecoveryKeyHeader, hex.EncodeToString([]byte(strings.Repeat("k", 32))))
	request.Header.Set(portableSyntheticConsentHeader, "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || workflow.previewCalls != 1 ||
		string(workflow.archive) != string(archive) || string(workflow.recoveryKey) != strings.Repeat("k", 32) ||
		response.Header().Get("Cache-Control") != "no-store, no-cache, must-revalidate" {
		t.Fatalf("POST portable restore preview = %d %s; owner calls %d, archive %q, key length %d; want one exact synthetic quarantined read", response.Code, response.Body.String(), workflow.previewCalls, workflow.archive, len(workflow.recoveryKey))
	}
	if !strings.Contains(response.Body.String(), `"activation_allowed":false`) ||
		!strings.Contains(response.Body.String(), `"database_integrity":"verified-read-only"`) ||
		strings.Contains(response.Body.String(), strings.Repeat("k", 32)) || strings.Contains(response.Body.String(), string(archive)) {
		t.Fatalf("portable restore preview disclosed key/archive or omitted quarantine gates: %s", response.Body.String())
	}
}

func samePortableArchiveMetadata(left, right privatepersonal.PortableArchiveMetadata) bool {
	return left.ID == right.ID && left.CreatedAt.Equal(right.CreatedAt) &&
		left.ArchiveSizeBytes == right.ArchiveSizeBytes && left.ArchiveSHA256 == right.ArchiveSHA256 &&
		left.SnapshotSizeBytes == right.SnapshotSizeBytes && left.SnapshotSHA256 == right.SnapshotSHA256 &&
		left.EngineVersion == right.EngineVersion && left.CheckpointSequence == right.CheckpointSequence &&
		left.CheckpointSHA256 == right.CheckpointSHA256 && left.SourceVaultSHA256 == right.SourceVaultSHA256 &&
		left.FreshnessStatus == right.FreshnessStatus && left.OwnerActionRequired == right.OwnerActionRequired &&
		left.OwnerConfirmationRequired == right.OwnerConfirmationRequired
}

func TestPortableArchiveDeliveryMustAuthenticateSavedFileAndKeyBeforeCheckpointCommit(t *testing.T) {
	ownerSession := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	archiveID := strings.Repeat("c", 32)
	archive := []byte("BHG synthetic saved portable archive fixture")
	archiveDigest := sha256.Sum256(archive)
	archiveSHA256 := hex.EncodeToString(archiveDigest[:])
	snapshotDigest := sha256.Sum256([]byte("synthetic snapshot bytes"))
	metadata := privatepersonal.PortableArchiveMetadata{
		ID: archiveID, CreatedAt: time.Date(2026, time.November, 16, 16, 0, 0, 0, time.UTC),
		ArchiveSizeBytes: int64(len(archive)), ArchiveSHA256: archiveSHA256,
		SnapshotSizeBytes: 128, SnapshotSHA256: hex.EncodeToString(snapshotDigest[:]),
		EngineVersion: "SQLCipher 4.20.0", CheckpointSequence: 5,
		FreshnessStatus: "awaiting-owner-confirmation", OwnerActionRequired: true, OwnerConfirmationRequired: true,
	}
	workflow := &fakePortableRecoveryOwner{verification: privatepersonal.PortableArchiveDeliveryProof{
		Metadata: metadata, CheckpointSHA256: strings.Repeat("e", 64), SourceVaultSHA256: strings.Repeat("f", 64),
	}}
	sessions := &fakeGmailOwnerSessionResolver{owner: ownerSession}
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
	store := &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus()}
	if err := ConfigurePassportAPI(handler, store, ownerSession.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(): %v", err)
	}
	if err := ConfigurePortableRecoveryOwner(handler, workflow); err != nil {
		t.Fatalf("ConfigurePortableRecoveryOwner(): %v", err)
	}

	verifyRequest := localWriteRequest(http.MethodPost, "/api/v1/storage/portable-archives/"+archiveID+"/verify-delivery", string(archive))
	verifyRequest.Header.Set("Content-Type", portableRecoveryArchiveMIME)
	verifyRequest.Header.Set(portableRecoveryKeyHeader, strings.Repeat("a", 64))
	verifyRequest.Header.Set(portableSyntheticConsentHeader, "true")
	verifyResponse := httptest.NewRecorder()
	handler.ServeHTTP(verifyResponse, verifyRequest)
	var verification portableArchiveDeliveryVerificationResponse
	if err := json.Unmarshal(verifyResponse.Body.Bytes(), &verification); verifyResponse.Code != http.StatusOK || err != nil ||
		verifyResponse.Header().Get("Cache-Control") != "no-store, no-cache, must-revalidate" || !samePortableArchiveMetadata(verification.Archive, metadata) ||
		!validPortableDeliveryToken(verification.VerificationToken) || !verification.ExpiresAt.After(time.Now()) {
		t.Fatalf("verify saved archive = %d %s, error %v; want exact short-lived owner-session proof", verifyResponse.Code, verifyResponse.Body.String(), err)
	}
	if workflow.verifyCalls != 1 || string(workflow.archive) != string(archive) || !bytes.Equal(workflow.recoveryKey, bytes.Repeat([]byte{0xaa}, 32)) {
		t.Fatalf("VerifyPortableArchiveDelivery() calls=%d, archive=%q, key length=%d; want exact selected bytes and re-entered key", workflow.verifyCalls, workflow.archive, len(workflow.recoveryKey))
	}

	confirmBody, err := json.Marshal(portableArchiveDeliveryConfirmationRequest{
		ArchiveSHA256: archiveSHA256, ConfirmSavedArchiveAndKey: true, VerificationToken: verification.VerificationToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	confirmBodyText := string(confirmBody)
	confirmRequest := localWriteRequest(http.MethodPost, "/api/v1/storage/portable-archives/"+archiveID+"/confirm-delivery", confirmBodyText)
	workflow.confirmErr = errors.New("synthetic checkpoint temporarily unavailable")
	workflow.checkpointStatus = privatepersonal.PortableRecoveryCheckpointStatus{
		State: "verified-current", Sequence: 12, SHA256: strings.Repeat("a", 64),
	}
	confirmResponse := httptest.NewRecorder()
	handler.ServeHTTP(confirmResponse, confirmRequest)
	if confirmResponse.Code != http.StatusServiceUnavailable || workflow.confirmCalls != 1 {
		t.Fatalf("transient confirmation error = %d calls=%d, want retryable 503 and prior checkpoint unchanged", confirmResponse.Code, workflow.confirmCalls)
	}
	var checkpointError portableRecoveryOperationError
	if err := json.Unmarshal(confirmResponse.Body.Bytes(), &checkpointError); err != nil ||
		checkpointError.CheckpointStatus.State != "verified-current" || checkpointError.CheckpointStatus.Sequence != 12 ||
		checkpointError.CheckpointStatus.SHA256 != strings.Repeat("a", 64) ||
		strings.Contains(checkpointError.Error, "previous checkpoint remains current") {
		t.Fatalf("transient confirmation response = %s, error %v; want freshly read checkpoint status", confirmResponse.Body.String(), err)
	}
	workflow.confirmErr = nil
	retryResponse := httptest.NewRecorder()
	retryRequest := localWriteRequest(http.MethodPost, "/api/v1/storage/portable-archives/"+archiveID+"/confirm-delivery", confirmBodyText)
	handler.ServeHTTP(retryResponse, retryRequest)
	if retryResponse.Code != http.StatusNoContent || workflow.confirmCalls != 2 ||
		!samePortableArchiveMetadata(workflow.confirmed.Metadata, metadata) ||
		workflow.confirmed.CheckpointSHA256 != strings.Repeat("e", 64) ||
		workflow.confirmed.SourceVaultSHA256 != strings.Repeat("f", 64) {
		t.Fatalf("retry exact verified archive = %d %s, calls=%d, proof=%+v; want exact bound proof", retryResponse.Code, retryResponse.Body.String(), workflow.confirmCalls, workflow.confirmed)
	}
	if retryResponse.Body.Len() != 0 {
		t.Fatalf("successful portable archive confirmation body = %q, want empty 204", retryResponse.Body.String())
	}

	// Retain an exact short-lived tombstone so a lost 204 can be retried without
	// calling the checkpoint authority twice.
	replayResponse := httptest.NewRecorder()
	replayRequest := localWriteRequest(http.MethodPost, "/api/v1/storage/portable-archives/"+archiveID+"/confirm-delivery", confirmBodyText)
	handler.ServeHTTP(replayResponse, replayRequest)
	if replayResponse.Code != http.StatusNoContent || workflow.confirmCalls != 2 {
		t.Fatalf("replayed saved-pair proof = %d, confirmation calls %d; want idempotent 204 and no second commit", replayResponse.Code, workflow.confirmCalls)
	}
}

func TestPortableArchiveDeliveryRejectsWrongKeyAndOwnerSessionBeforeCheckpointCommit(t *testing.T) {
	ownerSession := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	archiveID := strings.Repeat("c", 32)
	archive := []byte("BHG synthetic saved archive fixture")
	archiveDigest := sha256.Sum256(archive)
	metadata := privatepersonal.PortableArchiveMetadata{
		ID: archiveID, CreatedAt: time.Date(2026, time.November, 16, 16, 0, 0, 0, time.UTC),
		ArchiveSizeBytes: int64(len(archive)), ArchiveSHA256: hex.EncodeToString(archiveDigest[:]),
		SnapshotSizeBytes: 128, SnapshotSHA256: strings.Repeat("b", 64), EngineVersion: "SQLCipher 4.20.0",
		CheckpointSequence: 5, FreshnessStatus: "awaiting-owner-confirmation", OwnerActionRequired: true, OwnerConfirmationRequired: true,
	}
	for _, testCase := range []struct {
		name           string
		verifyErr      error
		wrongSession   bool
		expiredProof   bool
		wantVerifyCode int
		wantConfirm    int
	}{
		{name: "wrong key leaves checkpoint status unclaimed", verifyErr: errors.New("wrong synthetic recovery key"), wantVerifyCode: http.StatusUnprocessableEntity},
		{name: "proof belongs only to the verifying owner session", wrongSession: true, wantVerifyCode: http.StatusOK},
		{name: "expired proof cannot advance freshness", expiredProof: true, wantVerifyCode: http.StatusOK},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			workflow := &fakePortableRecoveryOwner{verifyErr: testCase.verifyErr, verification: privatepersonal.PortableArchiveDeliveryProof{
				Metadata: metadata, CheckpointSHA256: strings.Repeat("e", 64), SourceVaultSHA256: strings.Repeat("f", 64),
			}}
			sessions := &fakeGmailOwnerSessionResolver{owner: ownerSession}
			handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
			if err := ConfigurePassportAPI(handler, &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus()}, ownerSession.OwnerID); err != nil {
				t.Fatal(err)
			}
			if err := ConfigurePortableRecoveryOwner(handler, workflow); err != nil {
				t.Fatal(err)
			}
			request := localWriteRequest(http.MethodPost, "/api/v1/storage/portable-archives/"+archiveID+"/verify-delivery", string(archive))
			request.Header.Set("Content-Type", portableRecoveryArchiveMIME)
			request.Header.Set(portableRecoveryKeyHeader, strings.Repeat("a", 64))
			request.Header.Set(portableSyntheticConsentHeader, "true")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != testCase.wantVerifyCode {
				t.Fatalf("verify saved pair = %d %s, want %d", response.Code, response.Body.String(), testCase.wantVerifyCode)
			}
			if response.Code != http.StatusOK {
				if strings.Contains(response.Body.String(), "previous checkpoint remains current") {
					t.Fatalf("failed verification made an unsupported checkpoint claim: %s", response.Body.String())
				}
				var operationError portableRecoveryOperationError
				if err := json.Unmarshal(response.Body.Bytes(), &operationError); err != nil || operationError.CheckpointStatus.State != "unverified" {
					t.Fatalf("failed verification response = %s, error %v; want checkpoint status unverified", response.Body.String(), err)
				}
				confirm := localWriteRequest(http.MethodPost, "/api/v1/storage/portable-archives/"+archiveID+"/confirm-delivery", `{"archive_sha256":"`+metadata.ArchiveSHA256+`","confirm_saved_archive_and_key":true,"verification_token":"`+strings.Repeat("0", 64)+`"}`)
				confirmResponse := httptest.NewRecorder()
				handler.ServeHTTP(confirmResponse, confirm)
				if confirmResponse.Code != http.StatusConflict || workflow.confirmCalls != 0 {
					t.Fatalf("confirmation without successful saved-pair verification = %d calls=%d; want conflict and no commit", confirmResponse.Code, workflow.confirmCalls)
				}
				return
			}
			var verification portableArchiveDeliveryVerificationResponse
			if err := json.Unmarshal(response.Body.Bytes(), &verification); err != nil {
				t.Fatal(err)
			}
			if testCase.wrongSession {
				sessions.owner = gmail.OwnerSession{OwnerID: ownerSession.OwnerID, SessionID: "different-session"}
			}
			if testCase.expiredProof {
				tokenBytes, err := hex.DecodeString(verification.VerificationToken)
				if err != nil {
					t.Fatal(err)
				}
				tokenDigest := sha256.Sum256(tokenBytes)
				wipePortableRecoveryBytes(tokenBytes)
				handler.(*closeableHandler).api.portableDeliveryProofMu.Lock()
				handler.(*closeableHandler).api.portableDeliveryProofs[hex.EncodeToString(tokenDigest[:])].expiresAt = time.Now().Add(-time.Second)
				handler.(*closeableHandler).api.portableDeliveryProofMu.Unlock()
			}
			body := `{"archive_sha256":"` + metadata.ArchiveSHA256 + `","confirm_saved_archive_and_key":true,"verification_token":"` + verification.VerificationToken + `"}`
			confirm := localWriteRequest(http.MethodPost, "/api/v1/storage/portable-archives/"+archiveID+"/confirm-delivery", body)
			confirmResponse := httptest.NewRecorder()
			handler.ServeHTTP(confirmResponse, confirm)
			wantStatus := http.StatusNoContent
			if testCase.wrongSession || testCase.expiredProof {
				wantStatus = http.StatusConflict
			}
			if confirmResponse.Code != wantStatus || workflow.confirmCalls != testCase.wantConfirm {
				t.Fatalf("confirmation with changed owner session = %d calls=%d, want %d calls=%d", confirmResponse.Code, workflow.confirmCalls, wantStatus, testCase.wantConfirm)
			}
		})
	}
}

func TestPortableRestorePreviewReturnsStaleArchiveWithoutInventingQuarantineEvidence(t *testing.T) {
	ownerSession := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	archive := []byte("BHG synthetic stale archive fixture")
	archiveDigest := sha256.Sum256(archive)
	snapshotDigest := sha256.Sum256([]byte("older synthetic snapshot"))
	metadata := privatepersonal.PortableArchiveMetadata{
		ID: strings.Repeat("e", 32), CreatedAt: time.Date(2026, time.November, 15, 16, 0, 0, 0, time.UTC),
		ArchiveSizeBytes: int64(len(archive)), ArchiveSHA256: hex.EncodeToString(archiveDigest[:]),
		SnapshotSizeBytes: 128, SnapshotSHA256: hex.EncodeToString(snapshotDigest[:]),
		EngineVersion: "SQLCipher 4.20.0", CheckpointSequence: 2, FreshnessStatus: "stale",
	}
	workflow := &fakePortableRecoveryOwner{preview: privatepersonal.PortableRestorePreview{
		Archive: metadata, State: "stale", OlderArchivesStatus: "rejected-by-independent-checkpoint",
		Blockers: []string{"The independent freshness checkpoint is newer than this archive."},
	}}
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, &fakeGmailOwnerSessionResolver{owner: ownerSession})
	store := &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus()}
	if err := ConfigurePassportAPI(handler, store, ownerSession.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(): %v", err)
	}
	if err := ConfigurePortableRecoveryOwner(handler, workflow); err != nil {
		t.Fatalf("ConfigurePortableRecoveryOwner(): %v", err)
	}
	request := localWriteRequest(http.MethodPost, "/api/v1/storage/portable-restore/preview", string(archive))
	request.Header.Set("Content-Type", portableRecoveryArchiveMIME)
	request.Header.Set(portableRecoveryKeyHeader, hex.EncodeToString([]byte(strings.Repeat("k", 32))))
	request.Header.Set(portableSyntheticConsentHeader, "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var result portableRecoveryRestorePreviewResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); response.Code != http.StatusOK || err != nil ||
		result.State != "stale" || result.Preview != nil || result.ActivationAllowed || len(result.Blockers) == 0 {
		t.Fatalf("stale portable preview = %d %+v, error %v; want stale status, no fabricated preview, and activation closed", response.Code, result, err)
	}
}

func TestPortableRestoreCandidateLifecycleAPIRequiresExactOwnerConfirmationAndReportsScope(t *testing.T) {
	ownerSession := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	candidateID := strings.Repeat("f", 32)
	candidate := privatepersonal.PortableRestoreCandidate{
		CandidateID: candidateID, Role: "quarantined-unactivated",
		DatabaseSHA256: strings.Repeat("a", 64), DatabaseSizeBytes: 2048,
		KeyEnvelopeSHA256: strings.Repeat("b", 64), KeyEnvelopeSizeBytes: 64,
		QuarantineDatabasePresent: true, QuarantineDatabaseSHA256: strings.Repeat("a", 64),
		QuarantineDatabaseSizeBytes: 2048, QuarantineKeyPresent: true,
		QuarantineKeySHA256: strings.Repeat("b", 64), QuarantineKeySizeBytes: 64,
		CanDiscard: true, DiscardBlockers: []string{},
	}
	workflow := &fakePortableRecoveryOwner{
		candidateInventory: privatepersonal.PortableRestoreCandidateInventory{Complete: true, Candidates: []privatepersonal.PortableRestoreCandidate{candidate}},
		candidateDiscardResult: privatepersonal.PortableRestoreCandidateDiscardResult{
			CandidateID: candidateID, DatabaseSHA256: candidate.DatabaseSHA256, QuarantineKeySHA256: candidate.QuarantineKeySHA256,
			Removed: true, ReadbackVerified: true, ActiveVaultChanged: false, SecureErasure: false,
			ExternalArchivesAffected: false, RemainingCandidateCount: 0,
		},
	}
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, &fakeGmailOwnerSessionResolver{owner: ownerSession})
	store := &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus()}
	if err := ConfigurePassportAPI(handler, store, ownerSession.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(): %v", err)
	}
	if err := ConfigurePortableRecoveryOwner(handler, workflow); err != nil {
		t.Fatalf("ConfigurePortableRecoveryOwner(): %v", err)
	}

	inventoryResponse := httptest.NewRecorder()
	handler.ServeHTTP(inventoryResponse, localWriteRequest(http.MethodGet, "/api/v1/storage/portable-restore/candidates", ""))
	var inventory privatepersonal.PortableRestoreCandidateInventory
	if err := json.Unmarshal(inventoryResponse.Body.Bytes(), &inventory); inventoryResponse.Code != http.StatusOK || err != nil ||
		!inventory.Complete || len(inventory.Candidates) != 1 || workflow.candidateInventoryCalls != 1 {
		t.Fatalf("candidate inventory = %d %+v error=%v calls=%d; want complete owner-verified inventory", inventoryResponse.Code, inventory, err, workflow.candidateInventoryCalls)
	}

	requestBody := portableRestoreCandidateDiscardRequest{
		CandidateID: candidateID, DatabaseSHA256: candidate.DatabaseSHA256, QuarantineKeySHA256: candidate.QuarantineKeySHA256,
		Confirmation: "DISCARD " + candidateID, ConfirmBHGManagedCopiesOnly: true, ConfirmActiveVaultUnchanged: true,
		ConfirmNoSecureErasure: true, ConfirmExternalArchivesUnaffected: true,
	}
	encodedBody, err := json.Marshal(requestBody)
	if err != nil {
		t.Fatal(err)
	}
	wrongID := localWriteRequest(http.MethodPost, "/api/v1/storage/portable-restore/"+candidateID+"/discard", strings.ReplaceAll(string(encodedBody), candidateID, strings.Repeat("0", 32)))
	wrongIDResponse := httptest.NewRecorder()
	handler.ServeHTTP(wrongIDResponse, wrongID)
	if wrongIDResponse.Code != http.StatusBadRequest || workflow.candidateDiscardCalls != 0 {
		t.Fatalf("mismatched candidate confirmation = %d calls=%d; want 400 and no discard", wrongIDResponse.Code, workflow.candidateDiscardCalls)
	}

	discardResponse := httptest.NewRecorder()
	handler.ServeHTTP(discardResponse, localWriteRequest(http.MethodPost, "/api/v1/storage/portable-restore/"+candidateID+"/discard", string(encodedBody)))
	var discarded portableRestoreCandidateDiscardResponse
	if err := json.Unmarshal(discardResponse.Body.Bytes(), &discarded); discardResponse.Code != http.StatusOK || err != nil ||
		discarded.Scope != "bhg-managed-quarantine-and-generation-copies-only" || !discarded.Result.Removed ||
		!discarded.Result.ReadbackVerified || discarded.Result.ActiveVaultChanged || discarded.Result.SecureErasure ||
		discarded.Result.ExternalArchivesAffected || workflow.candidateDiscardCalls != 1 ||
		workflow.candidateDiscardID != candidateID || workflow.candidateDiscardDatabaseSHA256 != candidate.DatabaseSHA256 ||
		workflow.candidateDiscardKeySHA256 != candidate.QuarantineKeySHA256 {
		t.Fatalf("exact candidate discard = %d %+v error=%v call=%d binding=%q/%q/%q", discardResponse.Code, discarded, err,
			workflow.candidateDiscardCalls, workflow.candidateDiscardID, workflow.candidateDiscardDatabaseSHA256, workflow.candidateDiscardKeySHA256)
	}
}
