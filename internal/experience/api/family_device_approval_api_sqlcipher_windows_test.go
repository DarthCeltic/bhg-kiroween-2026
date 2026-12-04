//go:build windows && cgo && bhg_sqlcipher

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
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This is synthetic API/store candidate evidence. The test authenticator does
// not represent owner presence, physical device pairing, or product approval.
func TestSyntheticFamilyDeviceApprovalAPIRecoversLostResultReadOnlyAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-device-approval.sqlcipher")
	key := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	store, connector := openFamilyDeviceApprovalSQLCipherStore(t, ctx, databasePath, key, false)
	assertFamilyDeviceApprovalCandidateStatus(t, ctx, store)
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"synthetic-session-a": "adult-synth-device-approval-a",
		"synthetic-session-b": "adult-synth-device-approval-b",
	}}
	var firstExecutePosts int32
	firstServer := newFamilyDeviceApprovalCandidateServer(t, store, authenticator, &firstExecutePosts)
	firstClient := familySharingTestClient{http: firstServer.Client(), baseURL: firstServer.URL, session: "synthetic-session-a"}
	secondAdultClient := familySharingTestClient{http: firstServer.Client(), baseURL: firstServer.URL, session: "synthetic-session-b"}

	ownerOverview := familySharingGetOverview(t, firstClient)
	otherOverview := familySharingGetOverview(t, secondAdultClient)
	if ownerOverview.AdultID == otherOverview.AdultID || ownerOverview.CompartmentID == otherOverview.CompartmentID ||
		ownerOverview.Retention != agentcontext.FamilySharingRetentionStoreCandidate ||
		ownerOverview.Recovery != agentcontext.FamilySharingRecoveryStoreCandidate ||
		ownerOverview.DevicePairing != agentcontext.FamilySharingDevicePairingStatus {
		t.Fatalf("synthetic owner overviews = %+v / %+v; want distinct compartments, candidate recovery, and unqualified device pairing", ownerOverview, otherOverview)
	}

	const baseTitle = "SYNTHETIC_F23_BASE_TITLE"
	const baseBody = "Synthetic F23 base item; no real family data."
	created := familySharingAPICall(t, firstClient, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  baseTitle,
		"body":                   baseBody,
		"confirm_synthetic_only": true,
	})
	var createdEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &createdEnvelope) != nil ||
		createdEnvelope.Item.CompartmentID != ownerOverview.CompartmentID || createdEnvelope.Item.Version != 1 {
		t.Fatalf("POST synthetic base item = %d body %s; want version 1 in the owner compartment", created.Code, created.Body.String())
	}

	requester := registerFamilyDeviceApprovalCandidateDevice(t, firstClient, "Synthetic requester record")
	approver := registerFamilyDeviceApprovalCandidateDevice(t, firstClient, "Synthetic approver record")
	if requester.ID == approver.ID || requester.CompartmentID != ownerOverview.CompartmentID || approver.CompartmentID != ownerOverview.CompartmentID {
		t.Fatalf("requester/approver records = %+v / %+v; want two distinct records in the exact owner compartment", requester, approver)
	}

	const operationID = "fsyncop_00000000000000000000000000000071"
	const proposedTitle = "SYNTHETIC_F23_APPROVED_TITLE"
	const proposedBody = "Synthetic wording approved by the designated device record."
	prepared := familySharingAPICall(t, firstClient, http.MethodPost, familySharingAPIPrefix+"/device-approvals", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id":  requester.ID,
		"approver_device_id":   approver.ID,
		"operation_id":         operationID,
		"item_id":              createdEnvelope.Item.ID,
		"base_version":         createdEnvelope.Item.Version,
		"title":                proposedTitle,
		"body":                 proposedBody,
		"confirm_exact_action": true,
	})
	var preparedEnvelope familyDeviceApprovalResponse
	if prepared.Code != http.StatusCreated || json.Unmarshal(prepared.Body.Bytes(), &preparedEnvelope) != nil ||
		preparedEnvelope.Approval.State != "pending" || preparedEnvelope.Approval.AdultID != ownerOverview.AdultID ||
		preparedEnvelope.Approval.RequesterDeviceID != requester.ID || preparedEnvelope.Approval.ApproverDeviceID != approver.ID ||
		preparedEnvelope.Approval.OperationID != operationID || preparedEnvelope.Approval.ItemID != createdEnvelope.Item.ID ||
		preparedEnvelope.Approval.BaseVersion != 1 || preparedEnvelope.Approval.ExpectedContentSHA256 != createdEnvelope.Item.ContentSHA256 ||
		preparedEnvelope.Approval.ActionSHA256 == "" || preparedEnvelope.Approval.Result != nil {
		t.Fatalf("POST exact approval challenge = %d body %s; want pending owner/device/item/digest binding with redacted result", prepared.Code, prepared.Body.String())
	}
	approval := preparedEnvelope.Approval

	approved := familySharingAPICall(t, firstClient, http.MethodPost, familySharingAPIPrefix+"/device-approvals/"+approval.ID+"/approve", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"actor_device_id":      approver.ID,
		"action_sha256":        approval.ActionSHA256,
		"confirm_exact_action": true,
	})
	var approvedEnvelope familyDeviceApprovalResponse
	if approved.Code != http.StatusOK || json.Unmarshal(approved.Body.Bytes(), &approvedEnvelope) != nil ||
		approvedEnvelope.Approval.ID != approval.ID || approvedEnvelope.Approval.State != "approved" || approvedEnvelope.Approval.ApprovedAt == nil {
		t.Fatalf("POST approval from designated device = %d body %s; want approved exact challenge", approved.Code, approved.Body.String())
	}

	executePayload, err := json.Marshal(map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id":  requester.ID,
		"action_sha256":        approval.ActionSHA256,
		"confirm_exact_action": true,
	})
	if err != nil {
		t.Fatalf("marshal execute payload: %v", err)
	}
	lostClient := &http.Client{Transport: familyDeviceApprovalDropExecuteResponseTransport{base: firstServer.Client().Transport}}
	executeRequest, err := http.NewRequest(http.MethodPost, firstServer.URL+familySharingAPIPrefix+"/device-approvals/"+approval.ID+"/execute", bytes.NewReader(executePayload))
	if err != nil {
		t.Fatalf("build synthetic execute request: %v", err)
	}
	executeRequest.Header.Set(familySyntheticSessionHeader, firstClient.session)
	executeRequest.Header.Set("Content-Type", "application/json")
	response, executeErr := lostClient.Do(executeRequest)
	if response != nil {
		_ = response.Body.Close()
	}
	if executeErr == nil || !strings.Contains(executeErr.Error(), "intentionally dropped") || atomic.LoadInt32(&firstExecutePosts) != 1 {
		t.Fatalf("lost execute response = (%v, %v), execute POST count %d; want one committed request with unknown client result", response, executeErr, atomic.LoadInt32(&firstExecutePosts))
	}

	firstServer.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close candidate store after uncertain execute: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector after uncertain execute: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openFamilyDeviceApprovalSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertFamilyDeviceApprovalCandidateStatus(t, ctx, reopenedStore)
	var recoveredExecutePosts int32
	reopenedServer := newFamilyDeviceApprovalCandidateServer(t, reopenedStore, authenticator, &recoveredExecutePosts)
	defer reopenedServer.Close()
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened candidate store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()
	reopenedClient := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: firstClient.session}
	reopenedOtherAdultClient := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: secondAdultClient.session}

	operationLookup := familySharingAPICall(t, reopenedClient, http.MethodGet,
		familySharingAPIPrefix+"/device-approvals/operations/"+operationID, nil)
	var recoveredEnvelope familyDeviceApprovalResponse
	if operationLookup.Code != http.StatusOK || json.Unmarshal(operationLookup.Body.Bytes(), &recoveredEnvelope) != nil ||
		recoveredEnvelope.Approval.ID != approval.ID || recoveredEnvelope.Approval.OperationID != operationID ||
		recoveredEnvelope.Approval.ActionSHA256 != approval.ActionSHA256 || recoveredEnvelope.Approval.State != "consumed" ||
		recoveredEnvelope.Approval.Result != nil {
		t.Fatalf("GET consumed challenge after reopen = %d body %s; want exact operation binding and no inline result", operationLookup.Code, operationLookup.Body.String())
	}

	reopenedOverview := familySharingGetOverview(t, reopenedClient)
	if reopenedOverview.AdultID != ownerOverview.AdultID || reopenedOverview.CompartmentID != ownerOverview.CompartmentID ||
		len(reopenedOverview.Items) != 1 || reopenedOverview.Items[0].ID != createdEnvelope.Item.ID ||
		reopenedOverview.Items[0].Version != 2 || len(reopenedOverview.Devices) != 2 {
		t.Fatalf("owner overview after reopen = %+v; want exact compartment, two device records, and one version-2 item", reopenedOverview)
	}
	if reopenedOverviewOther := familySharingGetOverview(t, reopenedOtherAdultClient); reopenedOverviewOther.CompartmentID == reopenedOverview.CompartmentID {
		t.Fatalf("other adult overview after reopen = %+v; compartments must remain distinct", reopenedOverviewOther)
	}
	foreignLookup := familySharingAPICall(t, reopenedOtherAdultClient, http.MethodGet,
		familySharingAPIPrefix+"/device-approvals/operations/"+operationID, nil)
	if foreignLookup.Code != http.StatusNotFound {
		t.Fatalf("GET operation as another adult = %d body %s; want content-neutral not found", foreignLookup.Code, foreignLookup.Body.String())
	}

	receiptReadback := familySharingAPICall(t, reopenedClient, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+requester.ID+"/operations/"+operationID, nil)
	var receiptEnvelope familyDeviceSyncOperationReceiptResponse
	if receiptReadback.Code != http.StatusOK || json.Unmarshal(receiptReadback.Body.Bytes(), &receiptEnvelope) != nil ||
		receiptEnvelope.ContractVersion != agentcontext.FamilyDeviceSyncContractVersion ||
		receiptEnvelope.Receipt.OperationID != operationID || receiptEnvelope.Receipt.DeviceID != requester.ID ||
		receiptEnvelope.Receipt.ItemID != createdEnvelope.Item.ID || receiptEnvelope.Receipt.BaseVersion != 1 ||
		receiptEnvelope.Receipt.ItemVersion != 2 || receiptEnvelope.Receipt.Cursor == 0 || receiptEnvelope.Receipt.CommittedAt.IsZero() {
		t.Fatalf("GET exact operation receipt after reopen = %d body %s; want redacted version/cursor readback", receiptReadback.Code, receiptReadback.Body.String())
	}
	resultDigest := sha256.Sum256([]byte(proposedTitle + "\x00" + proposedBody))
	if receiptEnvelope.Receipt.ContentSHA256 != hex.EncodeToString(resultDigest[:]) ||
		strings.Contains(receiptReadback.Body.String(), proposedTitle) || strings.Contains(receiptReadback.Body.String(), proposedBody) {
		t.Fatalf("operation receipt after reopen = %+v body %s; want exact digest without item wording", receiptEnvelope.Receipt, receiptReadback.Body.String())
	}
	if atomic.LoadInt32(&firstExecutePosts) != 1 || atomic.LoadInt32(&recoveredExecutePosts) != 0 {
		t.Fatalf("execute POST counts before/after recovery = %d/%d; recovery must remain read-only", atomic.LoadInt32(&firstExecutePosts), atomic.LoadInt32(&recoveredExecutePosts))
	}
}

func registerFamilyDeviceApprovalCandidateDevice(t *testing.T, client familySharingTestClient, label string) agentcontext.FamilySharingDevice {
	t.Helper()
	response := familySharingAPICall(t, client, http.MethodPost, familySharingAPIPrefix+"/devices", map[string]any{
		"contract_version":       agentcontext.FamilyDeviceSyncContractVersion,
		"label":                  label,
		"confirm_synthetic_only": true,
	})
	var envelope familySharingDeviceResponse
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &envelope) != nil ||
		envelope.Device.ID == "" || envelope.Device.State != "active" {
		t.Fatalf("POST synthetic device registration = %d body %s; want one active synthetic device record", response.Code, response.Body.String())
	}
	return envelope.Device
}

func openFamilyDeviceApprovalSQLCipherStore(t *testing.T, ctx context.Context, databasePath string, key []byte, existing bool) (privatepersonal.Store, *sqlcipher.Connector) {
	t.Helper()
	var connector *sqlcipher.Connector
	var err error
	if existing {
		connector, err = sqlcipher.OpenExistingConnector(databasePath, key)
	} else {
		connector, err = sqlcipher.NewConnector(databasePath, key)
	}
	if err != nil {
		t.Fatalf("open SQLCipher connector(existing=%t): %v", existing, err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		_ = database.Close()
		_ = connector.Close()
		t.Fatalf("open synthetic-only family candidate store(existing=%t): %v", existing, err)
	}
	t.Cleanup(func() {
		_ = store.Close()
		_ = connector.Close()
	})
	return store, connector
}

func assertFamilyDeviceApprovalCandidateStatus(t *testing.T, ctx context.Context, store privatepersonal.Store) {
	t.Helper()
	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed ||
		!strings.HasPrefix(status.EngineVersion, privatepersonal.RequiredSQLCipherVersion) {
		t.Fatalf("candidate status = %+v, error %v; want pinned SQLCipher, synthetic-only state, and real-data import disabled", status, err)
	}
}

func newFamilyDeviceApprovalCandidateServer(t *testing.T, store privatepersonal.Store, authenticator familySharingTestAuthenticator, executePosts *int32) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	registerFamilySharingRoutes(mux, &Handler{passportStore: store, ownerActionAuthorizer: authenticator})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/execute") {
			atomic.AddInt32(executePosts, 1)
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server
}

type familyDeviceApprovalDropExecuteResponseTransport struct {
	base http.RoundTripper
}

func (transport familyDeviceApprovalDropExecuteResponseTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := transport.base.RoundTrip(request)
	if err != nil {
		return response, err
	}
	if request.Method == http.MethodPost && strings.HasSuffix(request.URL.Path, "/execute") {
		_ = response.Body.Close()
		return nil, errors.New("synthetic execute response intentionally dropped after the server response")
	}
	return response, nil
}
