//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This acceptance test exercises the persisted-history API over an actual
// synthetic-only SQLCipher privatepersonal candidate. The fake owner verifier
// and fixed source fixture are test-only; real-data import and vault
// qualification remain disabled.
func TestProtectorTwinPersistedHistorySQLCipherAPIReopensExactRedactedRecord(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-twin-history.sqlcipher")
	key := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	firstStore, firstConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, firstStore)
	firstRepository, err := privatepersonal.NewProtectorTwinHistoryRepository(ctx, firstStore)
	if err != nil {
		t.Fatalf("NewProtectorTwinHistoryRepository(first) error = %v", err)
	}
	firstSnapshot, err := firstRepository.Snapshot(ctx)
	if err != nil || firstSnapshot.Revision != 0 || len(firstSnapshot.Records) != 0 {
		t.Fatalf("initial Twin snapshot = (%+v,%v); want empty revision 0", firstSnapshot, err)
	}

	const (
		marker = "SYNTHETIC private Twin passage: The monthly cap is USD 400."
		quote  = "The monthly cap is USD 400."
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
	sessionRead := protectorTwinSQLCipherAPIRequest(firstService, http.MethodGet, sessionPath, "")
	if sessionRead.Code != http.StatusOK {
		t.Fatalf("GET exact source-linked session history = %d %s, want 200", sessionRead.Code, sessionRead.Body.String())
	}
	var sessionRecord protectorTwinHistoryResponse
	if err := json.Unmarshal(sessionRead.Body.Bytes(), &sessionRecord); err != nil {
		t.Fatalf("decode source-linked session history: %v", err)
	}
	record := protectorTwinHistoryRecordFromResponse(sessionRecord)
	reviewDigest := protectorTwinHistoryRecordSHA256(record)
	if record.AssertionID != assertion.ID || record.AssertionVersion != assertion.Version ||
		record.SourceID != source.ID || record.SourceSHA256 != source.SHA256 || !canonicalProtectorTwinSHA256(reviewDigest) {
		t.Fatalf("source-linked record = %+v; want exact assertion/source provenance and record digest", record)
	}

	storeContextRead := protectorTwinSQLCipherAPIRequest(firstService, http.MethodGet, "/api/v1/twin/persisted-history/store", "")
	if storeContextRead.Code != http.StatusOK {
		t.Fatalf("GET candidate history store context = %d %s, want 200", storeContextRead.Code, storeContextRead.Body.String())
	}
	var storeContext protectorTwinPersistedStoreContextResponse
	if err := json.Unmarshal(storeContextRead.Body.Bytes(), &storeContext); err != nil {
		t.Fatalf("decode candidate history store context: %v", err)
	}
	if storeContext.StoreID != firstSnapshot.StoreID || storeContext.Revision != 0 ||
		storeContext.DataBoundary != "synthetic_privatepersonal_candidate" ||
		storeContext.Retention != "privatepersonal_candidate_unqualified" ||
		storeContext.Recovery != "candidate_only_restart_recovery_unqualified" ||
		storeContext.VaultQualification != "not_qualified" || storeContext.RealDataImportAllowed || storeContext.ProviderWritesEnabled {
		t.Fatalf("candidate history store context = %+v; want exact store/revision and unqualified, writes-disabled boundary", storeContext)
	}

	persistPath := fmt.Sprintf("/api/v1/twin/persisted-history/assertions/%s/versions/%d", assertion.ID, assertion.Version)
	persistBody, err := json.Marshal(protectorTwinHistoryPersistenceRequest{
		ExpectedStoreID: storeContext.StoreID, ExpectedRevision: uint64Pointer(storeContext.Revision), ReviewedRecordSHA256: reviewDigest,
	})
	if err != nil {
		t.Fatalf("marshal exact persistence request: %v", err)
	}
	persist := protectorTwinSQLCipherAPIRequest(firstService, http.MethodPost, persistPath, string(persistBody))
	if persist.Code != http.StatusCreated || persist.Header().Get("Cache-Control") != "no-store" ||
		persist.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("POST exact Twin history = %d headers=%v body=%s; want 201 with no-store/nosniff", persist.Code, persist.Header(), persist.Body.String())
	}
	var saved protectorTwinPersistedHistoryResponse
	if err := json.Unmarshal(persist.Body.Bytes(), &saved); err != nil {
		t.Fatalf("decode persisted Twin history: %v", err)
	}
	if saved.StoreID != firstSnapshot.StoreID || saved.Revision != 1 || saved.RecordSHA256 != reviewDigest ||
		!reflect.DeepEqual(saved.Record, record) || saved.DataBoundary != "synthetic_privatepersonal_candidate" ||
		saved.Retention != "privatepersonal_candidate_unqualified" || saved.Recovery != "recovered_from_synthetic_privatepersonal_candidate" ||
		saved.VaultQualification != "not_qualified" || saved.ErasureGuarantee != "not_securely_erased" ||
		saved.RealDataImportAllowed || saved.SourceTextIncluded || saved.AssertionWordingIncluded ||
		saved.LiveModelGrantsIncluded || saved.ProviderWritesEnabled {
		t.Fatalf("persisted response = %+v; want exact redacted history and explicit candidate boundary", saved)
	}
	assertTwinHistoryPersistedResponseRedacted(t, persist.Body.String(), marker, quote, "USD 400", "Monthly cap")

	firstService.Close()
	firstServiceClosed = true
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first candidate store: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	reopenedRepository, err := privatepersonal.NewProtectorTwinHistoryRepository(ctx, reopenedStore)
	if err != nil {
		t.Fatalf("NewProtectorTwinHistoryRepository(reopened) error = %v", err)
	}
	reopenedHandlerEvidence := evidence.NewStore()
	reopenedService := newProtectorTwinSQLCipherAPIService(t, reopenedHandlerEvidence, reopenedRepository, nil)
	defer func() {
		reopenedService.Close()
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened candidate store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()

	readback := protectorTwinSQLCipherAPIRequest(reopenedService, http.MethodGet, persistPath, "")
	if readback.Code != http.StatusOK || readback.Header().Get("Cache-Control") != "no-store" ||
		readback.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("GET persisted history after close/reopen = %d headers=%v body=%s; want 200/no-store/nosniff", readback.Code, readback.Header(), readback.Body.String())
	}
	var recovered protectorTwinPersistedHistoryResponse
	if err := json.Unmarshal(readback.Body.Bytes(), &recovered); err != nil {
		t.Fatalf("decode reopened persisted Twin history: %v", err)
	}
	if recovered.StoreID != saved.StoreID || recovered.Revision != saved.Revision ||
		recovered.RecordSHA256 != saved.RecordSHA256 || !reflect.DeepEqual(recovered.Record, saved.Record) ||
		recovered.DataBoundary != saved.DataBoundary || recovered.Retention != saved.Retention ||
		recovered.Recovery != saved.Recovery || recovered.VaultQualification != saved.VaultQualification ||
		recovered.ErasureGuarantee != saved.ErasureGuarantee || recovered.RealDataImportAllowed ||
		recovered.SourceTextIncluded || recovered.AssertionWordingIncluded || recovered.LiveModelGrantsIncluded ||
		recovered.ProviderWritesEnabled {
		t.Fatalf("readback after reopen = %+v; want the exact persisted record and unqualified disclosure", recovered)
	}
	assertTwinHistoryPersistedResponseRedacted(t, readback.Body.String(), marker, quote, "USD 400", "Monthly cap")

	// The rebuilt handler has an empty process-session evidence store. Durable
	// history still came from the reopened SQLCipher repository, while the
	// separate session-history route remains empty and does not supply fallback.
	sessionFallback := protectorTwinSQLCipherAPIRequest(reopenedService, http.MethodGet, sessionPath, "")
	if sessionFallback.Code != http.StatusNotFound || strings.Contains(sessionFallback.Body.String(), marker) ||
		strings.Contains(sessionFallback.Body.String(), quote) {
		t.Fatalf("session-history route after reopen = %d %s; want empty-process 404 with no quote fallback", sessionFallback.Code, sessionFallback.Body.String())
	}
}

func newProtectorTwinSQLCipherAPIService(
	t *testing.T,
	evidenceStore *evidence.Store,
	repository privatepersonal.ProtectorTwinHistoryPersistence,
	verifier ProtectorTwinSyntheticSourceVerifier,
) *closeableHandler {
	t.Helper()
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	raw := newHandlerWithSensitiveOwnerActionAuthorizer(
		evidenceStore, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), nil, nil, authorizer,
	)
	service, ok := raw.(*closeableHandler)
	if !ok || service.api == nil {
		t.Fatalf("newHandlerWithSensitiveOwnerActionAuthorizer() = %T; want the normal closeable API service", raw)
	}
	if err := ConfigureProtectorTwinHistoryPersistence(service, repository, verifier); err != nil {
		t.Fatalf("ConfigureProtectorTwinHistoryPersistence() error = %v", err)
	}
	return service
}

func protectorTwinSQLCipherAPIRequest(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(method, path, body))
	return response
}

func assertTwinHistoryPersistedResponseRedacted(t *testing.T, body string, forbidden ...string) {
	t.Helper()
	for _, value := range forbidden {
		if strings.Contains(body, value) {
			t.Errorf("persisted Twin response contains forbidden quote/body wording %q: %s", value, body)
		}
	}
}
