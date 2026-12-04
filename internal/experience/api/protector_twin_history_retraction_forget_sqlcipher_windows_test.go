//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This candidate acceptance uses only fixed synthetic evidence and a fake
// owner verifier. It proves exact retraction history survives SQLCipher
// close/reopen and can be logically removed from the active Twin-history
// snapshot. It does not qualify the vault or claim physical erasure.
func TestProtectorTwinRetractionHistorySQLCipherReopenAndLogicalForget(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-twin-retraction.sqlcipher")
	key := bytes.Repeat([]byte{0x73}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	firstStore, firstConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, firstStore)
	firstRepository, err := privatepersonal.NewProtectorTwinHistoryRepository(ctx, firstStore)
	if err != nil {
		t.Fatalf("NewProtectorTwinHistoryRepository(first) = %v", err)
	}
	initialSnapshot, err := firstRepository.Snapshot(ctx)
	if err != nil || initialSnapshot.Revision != 0 || len(initialSnapshot.Records) != 0 {
		t.Fatalf("initial candidate snapshot = (%+v,%v); want empty revision 0", initialSnapshot, err)
	}

	const (
		marker = "SYNTHETIC private Twin source: monthly cap is USD 400."
		quote  = "monthly cap is USD 400."
	)
	evidenceStore := evidence.NewStore()
	source, assertion := createContextPacketTestAssertion(t, evidenceStore, marker, quote, "Monthly cap", "USD 400", "2026-01-01", "2027-01-01", "")
	verifier := newAPIFakeProtectorTwinSyntheticSourceVerifier(source, assertion)
	firstService := newProtectorTwinSQLCipherAPIService(t, evidenceStore, firstRepository, verifier)
	firstServiceClosed := false
	t.Cleanup(func() {
		if !firstServiceClosed {
			firstService.Close()
		}
	})

	sessionPath := fmt.Sprintf("/api/v1/twin/assertions/%s/history", assertion.ID)
	persistPath := fmt.Sprintf("/api/v1/twin/persisted-history/assertions/%s/versions/%d", assertion.ID, assertion.Version)
	initialSession := protectorTwinSQLCipherAPIRequest(firstService, http.MethodGet, sessionPath, "")
	if initialSession.Code != http.StatusOK {
		t.Fatalf("GET initial synthetic history = %d %s; want 200", initialSession.Code, initialSession.Body.String())
	}
	var initialResponse protectorTwinHistoryResponse
	if err := json.Unmarshal(initialSession.Body.Bytes(), &initialResponse); err != nil {
		t.Fatalf("decode initial synthetic history: %v", err)
	}
	acceptedRecord := protectorTwinHistoryRecordFromResponse(initialResponse)
	storeContextRead := protectorTwinSQLCipherAPIRequest(firstService, http.MethodGet, "/api/v1/twin/persisted-history/store", "")
	if storeContextRead.Code != http.StatusOK {
		t.Fatalf("GET synthetic Twin store context = %d %s; want 200", storeContextRead.Code, storeContextRead.Body.String())
	}
	var storeContext protectorTwinPersistedStoreContextResponse
	if err := json.Unmarshal(storeContextRead.Body.Bytes(), &storeContext); err != nil {
		t.Fatalf("decode synthetic Twin store context: %v", err)
	}
	initialPersistBody, _ := json.Marshal(protectorTwinHistoryPersistenceRequest{
		ExpectedStoreID: storeContext.StoreID, ExpectedRevision: uint64Pointer(storeContext.Revision), ReviewedRecordSHA256: protectorTwinHistoryRecordSHA256(acceptedRecord),
	})
	initialPersist := protectorTwinSQLCipherAPIRequest(firstService, http.MethodPost, persistPath, string(initialPersistBody))
	if initialPersist.Code != http.StatusCreated {
		t.Fatalf("POST initial synthetic Twin history = %d %s; want 201", initialPersist.Code, initialPersist.Body.String())
	}

	assertionSHA256, err := digestAssertion(assertion)
	if err != nil {
		t.Fatalf("digest exact accepted assertion: %v", err)
	}
	if _, err := evidenceStore.RetractAssertionIfCurrent(assertion.ID, assertion.Version, assertionSHA256, assertion.SourceSHA256); err != nil {
		t.Fatalf("RetractAssertionIfCurrent(exact synthetic assertion) = %v", err)
	}
	retractedSession := protectorTwinSQLCipherAPIRequest(firstService, http.MethodGet, sessionPath, "")
	if retractedSession.Code != http.StatusOK {
		t.Fatalf("GET retracted synthetic history = %d %s; want 200", retractedSession.Code, retractedSession.Body.String())
	}
	var retractedSessionResponse protectorTwinHistoryResponse
	if err := json.Unmarshal(retractedSession.Body.Bytes(), &retractedSessionResponse); err != nil {
		t.Fatalf("decode retracted synthetic history: %v", err)
	}
	retractedRecord := protectorTwinHistoryRecordFromResponse(retractedSessionResponse)
	if len(retractedRecord.Events) != len(acceptedRecord.Events)+1 || retractedRecord.Events[len(retractedRecord.Events)-1].Kind != "assertion.retracted" ||
		retractedRecord.AssertionID != acceptedRecord.AssertionID || retractedRecord.AssertionVersion != acceptedRecord.AssertionVersion ||
		retractedRecord.AssertionSHA256 != acceptedRecord.AssertionSHA256 || retractedRecord.SourceID != acceptedRecord.SourceID ||
		retractedRecord.SourceSHA256 != acceptedRecord.SourceSHA256 || retractedRecord.SourceByteLength != acceptedRecord.SourceByteLength ||
		retractedRecord.SpanID != acceptedRecord.SpanID || retractedRecord.SpanStartByte != acceptedRecord.SpanStartByte ||
		retractedRecord.SpanEndByte != acceptedRecord.SpanEndByte || retractedRecord.QuoteSHA256 != acceptedRecord.QuoteSHA256 {
		t.Fatalf("retracted record = %+v; want exact source/assertion/span digest binding plus one retraction event", retractedRecord)
	}
	updateBody, _ := json.Marshal(protectorTwinHistoryPersistenceRequest{
		ExpectedStoreID: initialSnapshot.StoreID, ExpectedRevision: uint64Pointer(1), ReviewedRecordSHA256: protectorTwinHistoryRecordSHA256(retractedRecord),
	})
	update := protectorTwinSQLCipherAPIRequest(firstService, http.MethodPost, persistPath, string(updateBody))
	if update.Code != http.StatusCreated {
		t.Fatalf("POST exact retracted Twin history = %d %s; want 201", update.Code, update.Body.String())
	}
	var saved protectorTwinPersistedHistoryResponse
	if err := json.Unmarshal(update.Body.Bytes(), &saved); err != nil {
		t.Fatalf("decode persisted retraction: %v", err)
	}
	if saved.Revision != 2 || saved.VaultQualification != "not_qualified" || saved.ErasureGuarantee != "not_securely_erased" ||
		saved.RealDataImportAllowed || saved.SourceTextIncluded || saved.AssertionWordingIncluded || saved.LiveModelGrantsIncluded || saved.ProviderWritesEnabled ||
		!reflect.DeepEqual(saved.Record, retractedRecord) || saved.RecordSHA256 != protectorTwinHistoryRecordSHA256(retractedRecord) {
		t.Fatalf("saved retraction = %+v; want exact redacted record and unqualified boundary", saved)
	}
	assertTwinHistoryPersistedResponseRedacted(t, update.Body.String(), marker, quote, "USD 400", "Monthly cap")

	// Persist an independent accepted assertion before closing the service. The
	// reopened UI must be able to read this sibling at the new store revision
	// after forgetting only the retracted entry.
	const (
		siblingMarker = "SYNTHETIC unrelated Twin source: review period is 30 days."
		siblingQuote  = "review period is 30 days."
	)
	siblingEvidenceStore := evidence.NewStore()
	siblingSource, siblingAssertion := createContextPacketTestAssertion(t, siblingEvidenceStore, siblingMarker, siblingQuote, "Review period", "30 days", "2026-01-01", "2027-01-01", "")
	siblingService := newProtectorTwinSQLCipherAPIService(t, siblingEvidenceStore, firstRepository, newAPIFakeProtectorTwinSyntheticSourceVerifier(siblingSource, siblingAssertion))
	siblingServiceClosed := false
	t.Cleanup(func() {
		if !siblingServiceClosed {
			siblingService.Close()
		}
	})
	siblingSessionPath := fmt.Sprintf("/api/v1/twin/assertions/%s/history", siblingAssertion.ID)
	siblingPath := fmt.Sprintf("/api/v1/twin/persisted-history/assertions/%s/versions/%d", siblingAssertion.ID, siblingAssertion.Version)
	siblingSession := protectorTwinSQLCipherAPIRequest(siblingService, http.MethodGet, siblingSessionPath, "")
	if siblingSession.Code != http.StatusOK {
		t.Fatalf("GET independent synthetic sibling history = %d %s; want 200", siblingSession.Code, siblingSession.Body.String())
	}
	var siblingSessionResponse protectorTwinHistoryResponse
	if err := json.Unmarshal(siblingSession.Body.Bytes(), &siblingSessionResponse); err != nil {
		t.Fatalf("decode independent synthetic sibling history: %v", err)
	}
	siblingRecord := protectorTwinHistoryRecordFromResponse(siblingSessionResponse)
	siblingService.Close()
	siblingServiceClosed = true
	siblingSnapshot, err := firstRepository.Append(ctx, saved.StoreID, saved.Revision, siblingRecord)
	if err != nil || siblingSnapshot.Revision != saved.Revision+1 || len(siblingSnapshot.Records) != 2 {
		t.Fatalf("append independent synthetic sibling = (%+v,%v); want two exact records at next revision", siblingSnapshot, err)
	}

	firstService.Close()
	firstServiceClosed = true
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first synthetic privatepersonal store: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x73}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	reopenedRepository, err := privatepersonal.NewProtectorTwinHistoryRepository(ctx, reopenedStore)
	if err != nil {
		t.Fatalf("NewProtectorTwinHistoryRepository(reopened) = %v", err)
	}
	reopenedService := newProtectorTwinSQLCipherAPIService(t, evidence.NewStore(), reopenedRepository, nil)
	reopenedServiceClosed := false
	t.Cleanup(func() {
		if !reopenedServiceClosed {
			reopenedService.Close()
		}
		_ = reopenedStore.Close()
		_ = reopenedConnector.Close()
	})

	readback := protectorTwinSQLCipherAPIRequest(reopenedService, http.MethodGet, persistPath, "")
	if readback.Code != http.StatusOK {
		t.Fatalf("GET retracted history after SQLCipher reopen = %d %s; want 200", readback.Code, readback.Body.String())
	}
	var recovered protectorTwinPersistedHistoryResponse
	if err := json.Unmarshal(readback.Body.Bytes(), &recovered); err != nil {
		t.Fatalf("decode reopened retraction: %v", err)
	}
	if recovered.StoreID != saved.StoreID || recovered.Revision != siblingSnapshot.Revision || recovered.RecordSHA256 != saved.RecordSHA256 ||
		!reflect.DeepEqual(recovered.Record, saved.Record) || recovered.Record.Events[len(recovered.Record.Events)-1].Kind != "assertion.retracted" ||
		recovered.Record.SourceSHA256 != source.SHA256 || recovered.VaultQualification != "not_qualified" || recovered.RealDataImportAllowed ||
		recovered.ErasureGuarantee != "not_securely_erased" || recovered.SourceTextIncluded || recovered.AssertionWordingIncluded || recovered.ProviderWritesEnabled {
		t.Fatalf("readback after SQLCipher reopen = %+v; want exact source-bound retraction record and candidate boundary", recovered)
	}
	assertTwinHistoryPersistedResponseRedacted(t, readback.Body.String(), marker, quote, "USD 400", "Monthly cap")
	siblingAfterReopen := protectorTwinSQLCipherAPIRequest(reopenedService, http.MethodGet, siblingPath, "")
	var recoveredSibling protectorTwinPersistedHistoryResponse
	if siblingAfterReopen.Code != http.StatusOK || json.Unmarshal(siblingAfterReopen.Body.Bytes(), &recoveredSibling) != nil ||
		recoveredSibling.Revision != recovered.Revision || recoveredSibling.RecordSHA256 != protectorTwinHistoryRecordSHA256(siblingRecord) ||
		recoveredSibling.Record.AssertionID != siblingAssertion.ID || recoveredSibling.Record.SourceID != siblingSource.ID ||
		recoveredSibling.Record.SourceSHA256 != siblingSource.SHA256 || len(recoveredSibling.Record.Events) == 0 ||
		recoveredSibling.Record.Events[len(recoveredSibling.Record.Events)-1].Kind != "assertion.accepted_by_owner" {
		t.Fatalf("GET sibling after SQLCipher reopen = %d %+v; want independent accepted history and exact provenance", siblingAfterReopen.Code, recoveredSibling)
	}
	assertTwinHistoryPersistedResponseRedacted(t, siblingAfterReopen.Body.String(), siblingMarker, siblingQuote, "30 days", "Review period")
	processSessionFallback := protectorTwinSQLCipherAPIRequest(reopenedService, http.MethodGet, sessionPath, "")
	if processSessionFallback.Code != http.StatusNotFound || strings.Contains(processSessionFallback.Body.String(), marker) || strings.Contains(processSessionFallback.Body.String(), quote) {
		t.Fatalf("session history after reopen = %d %s; want empty session 404 and no fallback content", processSessionFallback.Code, processSessionFallback.Body.String())
	}

	forgetMux := http.NewServeMux()
	reopenedService.api.registerProtectorTwinHistoryForgetRoutes(forgetMux, reopenedRepository)
	forgetBody, _ := json.Marshal(protectorTwinHistoryForgetRequest{
		ExpectedStoreID: recovered.StoreID, ExpectedRevision: uint64Pointer(recovered.Revision),
		ReviewedRecordSHA256: recovered.RecordSHA256, Confirmed: true,
	})
	forget := protectorTwinHistoryForgetAPIRequest(forgetMux, http.MethodDelete, persistPath, string(forgetBody))
	if forget.Code != http.StatusOK {
		t.Fatalf("DELETE exact retracted persisted history = %d %s; want logical forget 200", forget.Code, forget.Body.String())
	}
	var forgotten protectorTwinHistoryForgetResponse
	if err := json.Unmarshal(forget.Body.Bytes(), &forgotten); err != nil {
		t.Fatalf("decode exact logical forget receipt: %v", err)
	}
	if !forgotten.AbsentFromActiveStore || forgotten.StoreID != recovered.StoreID || forgotten.Revision != recovered.Revision+1 ||
		forgotten.ForgetScope != "exact_redacted_twin_history_entry_in_active_candidate_only" || forgotten.OtherCopiesAffected ||
		forgotten.VaultQualification != "not_qualified" || forgotten.ErasureGuarantee != "not_securely_erased" || forgotten.RealDataImportAllowed || forgotten.ProviderWritesEnabled ||
		strings.Contains(forget.Body.String(), marker) || strings.Contains(forget.Body.String(), quote) {
		t.Fatalf("logical forget receipt = %+v; want active-entry absence without erasure or qualification claim", forgotten)
	}
	absentAfterForget := protectorTwinSQLCipherAPIRequest(reopenedService, http.MethodGet, persistPath, "")
	if absentAfterForget.Code != http.StatusNotFound || strings.Contains(absentAfterForget.Body.String(), marker) || strings.Contains(absentAfterForget.Body.String(), quote) {
		t.Fatalf("GET exact history after logical forget = %d %s; want 404 and no source content", absentAfterForget.Code, absentAfterForget.Body.String())
	}
	siblingAfterForget := protectorTwinSQLCipherAPIRequest(reopenedService, http.MethodGet, siblingPath, "")
	var survivingSibling protectorTwinPersistedHistoryResponse
	if siblingAfterForget.Code != http.StatusOK || json.Unmarshal(siblingAfterForget.Body.Bytes(), &survivingSibling) != nil ||
		survivingSibling.Revision != forgotten.Revision || survivingSibling.RecordSHA256 != recoveredSibling.RecordSHA256 ||
		!reflect.DeepEqual(survivingSibling.Record, recoveredSibling.Record) {
		t.Fatalf("GET independent sibling after exact forget = %d %+v; want same provenance at advanced revision", siblingAfterForget.Code, survivingSibling)
	}
	assertTwinHistoryPersistedResponseRedacted(t, siblingAfterForget.Body.String(), siblingMarker, siblingQuote)
	storeAfterForget := protectorTwinSQLCipherAPIRequest(reopenedService, http.MethodGet, "/api/v1/twin/persisted-history/store", "")
	var afterForgetContext protectorTwinPersistedStoreContextResponse
	if storeAfterForget.Code != http.StatusOK || json.Unmarshal(storeAfterForget.Body.Bytes(), &afterForgetContext) != nil ||
		afterForgetContext.StoreID != recovered.StoreID || afterForgetContext.Revision != forgotten.Revision ||
		afterForgetContext.VaultQualification != "not_qualified" || afterForgetContext.ErasureGuarantee != "not_securely_erased" || afterForgetContext.RealDataImportAllowed {
		t.Fatalf("store context after logical forget = %d %+v %s; want candidate revision advance and explicit limits", storeAfterForget.Code, afterForgetContext, storeAfterForget.Body.String())
	}

	reopenedService.Close()
	reopenedServiceClosed = true
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("close reopened candidate store: %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher connector: %v", err)
	}
	finalKey := bytes.Repeat([]byte{0x73}, sqlcipher.RequiredKeyBytes)
	defer clear(finalKey)
	finalStore, finalConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, finalKey, true)
	assertAPIPassportCandidateStatus(t, ctx, finalStore)
	finalRepository, err := privatepersonal.NewProtectorTwinHistoryRepository(ctx, finalStore)
	if err != nil {
		t.Fatalf("NewProtectorTwinHistoryRepository(final reopen) = %v", err)
	}
	finalService := newProtectorTwinSQLCipherAPIService(t, evidence.NewStore(), finalRepository, nil)
	defer func() {
		finalService.Close()
		if err := finalStore.Close(); err != nil {
			t.Errorf("close final candidate store: %v", err)
		}
		if err := finalConnector.Close(); err != nil {
			t.Errorf("close final SQLCipher connector: %v", err)
		}
	}()
	finalReadback := protectorTwinSQLCipherAPIRequest(finalService, http.MethodGet, persistPath, "")
	finalSiblingReadback := protectorTwinSQLCipherAPIRequest(finalService, http.MethodGet, siblingPath, "")
	var finalSibling protectorTwinPersistedHistoryResponse
	finalStoreContext := protectorTwinSQLCipherAPIRequest(finalService, http.MethodGet, "/api/v1/twin/persisted-history/store", "")
	var finalContext protectorTwinPersistedStoreContextResponse
	if finalReadback.Code != http.StatusNotFound || strings.Contains(finalReadback.Body.String(), marker) || strings.Contains(finalReadback.Body.String(), quote) ||
		finalStoreContext.Code != http.StatusOK || json.Unmarshal(finalStoreContext.Body.Bytes(), &finalContext) != nil ||
		finalContext.Revision != forgotten.Revision || finalContext.VaultQualification != "not_qualified" ||
		finalContext.ErasureGuarantee != "not_securely_erased" || finalContext.RealDataImportAllowed ||
		finalSiblingReadback.Code != http.StatusOK || json.Unmarshal(finalSiblingReadback.Body.Bytes(), &finalSibling) != nil ||
		finalSibling.Revision != forgotten.Revision || finalSibling.RecordSHA256 != recoveredSibling.RecordSHA256 ||
		!reflect.DeepEqual(finalSibling.Record, recoveredSibling.Record) {
		t.Fatalf("after logical-forget reopen: record=%d %s sibling=%d %+v context=%d %+v; want absent target and surviving sibling", finalReadback.Code, finalReadback.Body.String(), finalSiblingReadback.Code, finalSibling, finalStoreContext.Code, finalContext)
	}
}
