//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// passportCapsuleTestStatusOverride exposes the selected-export route only in
// this test. The wrapped SQLCipher candidate still reports
// RealDataImportAllowed=false; production composition continues to fail closed.
type passportCapsuleTestStatusOverride struct {
	privatepersonal.Store
}

func (store passportCapsuleTestStatusOverride) Status(ctx context.Context) (privatepersonal.Status, error) {
	status, err := store.Store.Status(ctx)
	if err != nil {
		return status, err
	}
	status.State = "synthetic-test-contract-only"
	status.RealDataImportAllowed = true
	status.Reason = "test-only status contract; underlying SQLCipher candidate remains unqualified"
	return status, nil
}

// TestPassportSelectedCapsuleSQLCipherReopenPreviewIsReadOnlyAndQuarantinesStaleScope
// exercises the selected-export and import-preview API around an actual
// synthetic SQLCipher-backed Passport item. It proves the candidate's normal
// store status remains unqualified, the exported item preserves its exact
// source citation across reopen, and stale or malformed packets cannot be
// previewed as a current selection or adopted. Import activation remains
// absent; this is not F13/F22 qualification.
func TestPassportSelectedCapsuleSQLCipherReopenPreviewIsReadOnlyAndQuarantinesStaleScope(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-passport-capsule-reopen.sqlcipher")
	key := bytes.Repeat([]byte{0x5a}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	owner := gmail.OwnerSession{OwnerID: "owner-synthetic-capsule", SessionID: "session-synthetic-capsule"}

	firstStore, firstConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, firstStore)
	initial, err := firstStore.Snapshot(ctx)
	if err != nil || initial.StoreID == "" || initial.Revision != 0 || len(initial.Items) != 0 {
		t.Fatalf("initial SQLCipher Passport snapshot = %+v, error %v; want an empty synthetic candidate", initial, err)
	}
	input := syntheticSourceLinkedContinuityInput(t)
	// The source identifiers and message bytes are synthetic fixtures. The
	// `gmail` provenance kind exercises the existing versioned export contract;
	// no Gmail client, account, token, or external service is used.
	input.Provenance.SourceKind = "gmail"
	selectedItem, revision, err := firstStore.CreateBound(ctx, initial.StoreID, initial.Revision, input)
	if err != nil || revision != 1 || selectedItem.ID == "" || len(selectedItem.Versions) != 1 || selectedItem.Versions[0].Provenance == nil {
		t.Fatalf("CreateBound(selected synthetic item) = item=%+v revision=%d error=%v; want one source-linked fixture", selectedItem, revision, err)
	}
	unselected := agentcontext.ContinuityInput{Kind: "plan", ContinuityVersionInput: agentcontext.ContinuityVersionInput{
		Title: "Synthetic unselected capsule item", Body: "This second fixture must not leave BHG in the selected capsule.",
	}}
	if _, revision, err = firstStore.CreateBound(ctx, initial.StoreID, revision, unselected); err != nil || revision != 2 {
		t.Fatalf("CreateBound(unselected synthetic item) revision=%d error=%v; want revision 2", revision, err)
	}
	current, err := firstStore.Snapshot(ctx)
	if err != nil || current.StoreID != initial.StoreID || current.Revision != 2 || len(current.Items) != 2 {
		t.Fatalf("current SQLCipher Passport snapshot = %+v, error %v; want two fixtures at revision 2", current, err)
	}
	exportPath := passportCapsuleSQLCipherSelectionPath(t, current, selectedItem.ID)

	// The real candidate gate remains closed. The positive selected-export API
	// branch below uses only the explicit synthetic test status wrapper.
	deniedHandler := newPassportAPITestHandler(t, &fakeGmailService{}, nil, owner)
	if err := ConfigurePassportAPI(deniedHandler, firstStore, owner.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(raw synthetic candidate) error = %v", err)
	}
	denied := httptestRequest(t, deniedHandler, localWriteRequest(http.MethodGet, exportPath, ""))
	if denied.Code != http.StatusServiceUnavailable || strings.Contains(denied.Body.String(), input.Body) {
		t.Fatalf("selected export from unqualified SQLCipher candidate = %d %s; want fail-closed 503 without item text", denied.Code, denied.Body.String())
	}
	status, err := firstStore.Status(ctx)
	if err != nil || status.RealDataImportAllowed {
		t.Fatalf("underlying candidate status after expected denial = %+v, error %v; want RealDataImportAllowed=false", status, err)
	}

	qualifiedTestHandler := newPassportAPITestHandler(t, &fakeGmailService{}, nil, owner)
	if err := ConfigurePassportAPI(qualifiedTestHandler, passportCapsuleTestStatusOverride{Store: firstStore}, owner.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(test-only selected-export contract) error = %v", err)
	}
	exported := httptestRequest(t, qualifiedTestHandler, localWriteRequest(http.MethodGet, exportPath, ""))
	if exported.Code != http.StatusOK {
		t.Fatalf("test-only selected export from SQLCipher snapshot = %d %s; want 200", exported.Code, exported.Body.String())
	}
	packet, err := privatepersonal.DecodePassportContextExport(exported.Body.Bytes())
	if err != nil {
		t.Fatalf("DecodePassportContextExport(SQLCipher selection): %v", err)
	}
	if packet.Snapshot.StoreID != current.StoreID || packet.Snapshot.Revision != current.Revision || len(packet.Snapshot.Items) != 1 ||
		packet.Snapshot.Items[0].ID != selectedItem.ID || !reflect.DeepEqual(packet.Snapshot.Items[0].Versions, selectedItem.Versions) ||
		packet.Snapshot.Items[0].Versions[0].Provenance == nil || *packet.Snapshot.Items[0].Versions[0].Provenance != *selectedItem.Versions[0].Provenance ||
		packet.Trust != privatepersonal.PassportContextExportTrust || packet.Authority != "none" ||
		!packet.PermissionMetadata.FreshOwnerAuthorizationRequiredOnImport || !containsCapsuleExcludedField(packet.ExcludedFields, "adult_compartment_binding") {
		t.Fatalf("selected SQLCipher capsule = %+v; want exact one-item provenance, untrusted status, and unbound compartment", packet)
	}
	if strings.Contains(exported.Body.String(), "Synthetic source record:") || strings.Contains(exported.Body.String(), "Synthetic message body:") ||
		strings.Contains(exported.Body.String(), "provider-token-canary") || strings.Contains(exported.Body.String(), "active-authority-canary") {
		t.Fatalf("capsule exposed source/message body or authority canary: %s", exported.Body.String())
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first SQLCipher Passport candidate: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x5a}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened SQLCipher Passport candidate: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()
	beforePreview, err := reopenedStore.Snapshot(ctx)
	if err != nil || beforePreview.StoreID != current.StoreID || beforePreview.Revision != current.Revision || len(beforePreview.Items) != 2 {
		t.Fatalf("Snapshot(after reopen, before preview) = %+v, error %v; want exact source item and unselected fixture", beforePreview, err)
	}
	beforeJSON, err := json.Marshal(beforePreview)
	if err != nil {
		t.Fatalf("marshal reopened snapshot before preview: %v", err)
	}
	previewHandler := newPassportAPITestHandler(t, &fakeGmailService{}, nil, owner)
	if err := ConfigurePassportAPI(previewHandler, reopenedStore, owner.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(reopened unqualified store) error = %v", err)
	}
	previewResponse := httptestRequest(t, previewHandler, localWriteRequest(http.MethodPost, "/api/v1/passport/context/import-preview", string(exported.Body.Bytes())))
	var preview passportContextImportPreviewResponse
	if previewResponse.Code != http.StatusOK || json.Unmarshal(previewResponse.Body.Bytes(), &preview) != nil {
		t.Fatalf("owner preview of reopened capsule = %d %s; want read-only preview", previewResponse.Code, previewResponse.Body.String())
	}
	if !preview.ReviewOnly || preview.Persisted || preview.AuthorityCreated || preview.ProviderActionable ||
		preview.Packet.ContentSHA256 != packet.ContentSHA256 || len(preview.Packet.Snapshot.Items) != 1 ||
		preview.Packet.Snapshot.StoreID != current.StoreID || preview.Packet.Snapshot.Revision != current.Revision ||
		preview.Packet.Snapshot.Items[0].ID != selectedItem.ID ||
		!reflect.DeepEqual(preview.Packet.Snapshot.Items[0].Versions, selectedItem.Versions) ||
		preview.Packet.Snapshot.Items[0].Versions[0].Provenance == nil ||
		*preview.Packet.Snapshot.Items[0].Versions[0].Provenance != *selectedItem.Versions[0].Provenance {
		t.Fatalf("reopened capsule preview = %+v; want exact selected citation and no persistence/authority/provider action", preview)
	}
	if !strings.Contains(previewResponse.Body.String(), "changed no Passport records") {
		t.Fatalf("preview notice = %s; want explicit no-write boundary", previewResponse.Body.String())
	}
	afterPreview, err := reopenedStore.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot(after capsule preview): %v", err)
	}
	afterJSON, err := json.Marshal(afterPreview)
	if err != nil || !bytes.Equal(afterJSON, beforeJSON) {
		t.Fatalf("capsule preview changed reopened Passport: before=%s after=%s err=%v", beforeJSON, afterJSON, err)
	}
	status, err = reopenedStore.Status(ctx)
	if err != nil || status.RealDataImportAllowed {
		t.Fatalf("underlying SQLCipher candidate status after preview = %+v, error %v; want real-data import still disabled", status, err)
	}

	tampered := bytes.Replace(exported.Body.Bytes(), []byte(selectedItem.Versions[0].Body), []byte(selectedItem.Versions[0].Body+" tampered"), 1)
	if bytes.Equal(tampered, exported.Body.Bytes()) {
		t.Fatal("test setup did not find the selected synthetic wording to tamper")
	}
	for _, scenario := range []struct {
		name string
		body []byte
	}{
		{name: "changed content digest", body: tampered},
		{name: "unsupported compartment claim", body: addSyntheticCapsuleCompartmentClaim(t, exported.Body.Bytes())},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			response := httptestRequest(t, previewHandler, localWriteRequest(http.MethodPost, "/api/v1/passport/context/import-preview", string(scenario.body)))
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "nothing was imported") {
				t.Fatalf("invalid reopened capsule preview = %d %s; want refusal before import", response.Code, response.Body.String())
			}
			if strings.Contains(response.Body.String(), input.Body) || strings.Contains(response.Body.String(), "adult-other-synthetic") {
				t.Fatalf("invalid capsule response exposed wording or a compartment claim: %s", response.Body.String())
			}
			current, err := reopenedStore.Snapshot(ctx)
			if err != nil || current.Revision != beforePreview.Revision || !reflect.DeepEqual(current, beforePreview) {
				t.Fatalf("invalid capsule changed target Passport: snapshot=%+v error=%v; want unchanged pre-preview state", current, err)
			}
		})
	}

	// Simulate the owner forgetting the exact exported item after export. The
	// normal selected-export route must reject the stale revision before it
	// returns any capsule bytes; the mounted panel's existing stale-review test
	// covers its matching UNKNOWN/quarantine display and no-preview behavior.
	forgotten, err := reopenedStore.Forget(ctx, beforePreview.StoreID, beforePreview.Revision, selectedItem.ID, len(selectedItem.Versions))
	if err != nil || !forgotten.Removed || !forgotten.AbsentFromStore || forgotten.Vault != agentcontext.ContinuityVaultUnqualified || forgotten.Erasure != agentcontext.ContinuityForgetErasure {
		t.Fatalf("Forget(exact synthetic selected item) = %+v, error %v; want logical removal only with erasure unqualified", forgotten, err)
	}
	staleExportHandler := newPassportAPITestHandler(t, &fakeGmailService{}, nil, owner)
	if err := ConfigurePassportAPI(staleExportHandler, passportCapsuleTestStatusOverride{Store: reopenedStore}, owner.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(stale-selection contract) error = %v", err)
	}
	stale := httptestRequest(t, staleExportHandler, localWriteRequest(http.MethodGet, exportPath, ""))
	if stale.Code != http.StatusConflict || strings.Contains(stale.Body.String(), input.Body) {
		t.Fatalf("selected export after exact item was forgotten = %d %s; want 409 with no old item bytes", stale.Code, stale.Body.String())
	}
	status, err = reopenedStore.Status(ctx)
	if err != nil || status.RealDataImportAllowed {
		t.Fatalf("underlying SQLCipher status after stale-selection check = %+v, error %v; want real-data import disabled", status, err)
	}
}

func passportCapsuleSQLCipherSelectionPath(t *testing.T, snapshot privatepersonal.Snapshot, itemID string) string {
	t.Helper()
	query := url.Values{}
	query.Set("format", "selected-capsule")
	query.Set("store_id", snapshot.StoreID)
	query.Set("revision", strconv.FormatUint(snapshot.Revision, 10))
	query.Add("item_id", itemID)
	return "/api/v1/passport/context/items?" + query.Encode()
}

func containsCapsuleExcludedField(fields []string, expected string) bool {
	for _, field := range fields {
		if field == expected {
			return true
		}
	}
	return false
}

func addSyntheticCapsuleCompartmentClaim(t *testing.T, encoded []byte) []byte {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &envelope); err != nil {
		t.Fatalf("unmarshal selected capsule to add compartment claim: %v", err)
	}
	envelope["adult_compartment_binding"] = json.RawMessage(`"adult-other-synthetic"`)
	claimed, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("marshal capsule with unsupported compartment claim: %v", err)
	}
	return claimed
}
