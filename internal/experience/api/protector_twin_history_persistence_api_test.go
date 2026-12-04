package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

func TestProtectorTwinPersistedHistoryAPIStoresAndReadsOnlyRedactedHistory(t *testing.T) {
	evidenceStore := evidence.NewStore()
	marker := "SYNTHETIC private Twin passage marker: The monthly cap is USD 400."
	quote := "The monthly cap is USD 400."
	source, assertion := createContextPacketTestAssertion(t, evidenceStore, marker, quote, "Monthly cap", "USD 400", "2026-01-01", "2027-01-01", "")
	api := &Handler{evidence: evidenceStore, ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}}
	verifier := newAPIFakeProtectorTwinSyntheticSourceVerifier(source, assertion)
	repository := &apiFakeProtectorTwinHistoryPersistence{snapshot: privatepersonal.ProtectorTwinHistorySnapshot{
		SchemaVersion: 1, StoreID: "pp-" + strings.Repeat("a", 32), Revision: 0,
		Records: []privatepersonal.ProtectorTwinHistoryRecord{},
	}}
	mux := http.NewServeMux()
	api.registerProtectorTwinHistoryPersistenceRoutes(mux, repository, verifier)
	currentRecord, err := api.currentProtectorTwinHistoryRecord(context.Background(), assertion.ID, verifier)
	if err != nil {
		t.Fatalf("currentProtectorTwinHistoryRecord(%q) = %v", assertion.ID, err)
	}
	reviewDigest := protectorTwinHistoryRecordSHA256(currentRecord)
	path := fmt.Sprintf("/api/v1/twin/persisted-history/assertions/%s/versions/%d", assertion.ID, assertion.Version)
	requestBody, err := json.Marshal(protectorTwinHistoryPersistenceRequest{
		ExpectedStoreID: repository.snapshot.StoreID, ExpectedRevision: uint64Pointer(0), ReviewedRecordSHA256: reviewDigest,
	})
	if err != nil {
		t.Fatalf("marshal persistence request: %v", err)
	}
	persist := protectorTwinPersistedHistoryAPIRequest(mux, http.MethodPost, path, string(requestBody))
	if persist.Code != http.StatusCreated {
		t.Fatalf("POST exact Twin history = %d %s, want 201", persist.Code, persist.Body.String())
	}
	if persist.Header().Get("Cache-Control") != "no-store" || persist.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("POST safety headers = Cache-Control %q, X-Content-Type-Options %q; want no-store/nosniff", persist.Header().Get("Cache-Control"), persist.Header().Get("X-Content-Type-Options"))
	}
	var persisted protectorTwinPersistedHistoryResponse
	if err := json.Unmarshal(persist.Body.Bytes(), &persisted); err != nil {
		t.Fatalf("decode persisted Twin history: %v", err)
	}
	if persisted.SchemaVersion != protectorTwinPersistedHistorySchemaVersion || persisted.StoreID != repository.snapshot.StoreID || persisted.Revision != 1 ||
		persisted.DataBoundary != "synthetic_privatepersonal_candidate" || persisted.Retention != "privatepersonal_candidate_unqualified" ||
		persisted.Recovery != "recovered_from_synthetic_privatepersonal_candidate" || persisted.VaultQualification != "not_qualified" ||
		persisted.ErasureGuarantee != "not_securely_erased" || persisted.RealDataImportAllowed || persisted.SourceTextIncluded ||
		persisted.AssertionWordingIncluded || persisted.LiveModelGrantsIncluded || persisted.ProviderWritesEnabled {
		t.Fatalf("POST response boundary = %+v; want redacted, synthetic, unqualified, writes-disabled state", persisted)
	}
	if !reflect.DeepEqual(persisted.Record, currentRecord) || persisted.RecordSHA256 != reviewDigest ||
		strings.Contains(persist.Body.String(), marker) || strings.Contains(persist.Body.String(), quote) || strings.Contains(persist.Body.String(), "USD 400") {
		t.Fatalf("POST response = %s; want exact redacted history without passage or assertion wording", persist.Body.String())
	}
	if persist.Body.String() == "" || !strings.Contains(persist.Body.String(), source.ID) || !strings.Contains(persist.Body.String(), assertion.ID) {
		t.Fatalf("POST response = %s; want exact source and assertion IDs", persist.Body.String())
	}

	get := protectorTwinPersistedHistoryAPIRequest(mux, http.MethodGet, path, "")
	if get.Code != http.StatusOK {
		t.Fatalf("GET persisted Twin history = %d %s, want 200", get.Code, get.Body.String())
	}
	var recovered protectorTwinPersistedHistoryResponse
	if err := json.Unmarshal(get.Body.Bytes(), &recovered); err != nil || !reflect.DeepEqual(recovered.Record, currentRecord) || recovered.Revision != 1 {
		t.Fatalf("GET persisted history = (%+v,%v), want exact record at revision 1", recovered, err)
	}
	if repository.appends != 1 || len(repository.snapshot.Records) != 1 || api.ownerActionAuthorizer.(*fakeSensitiveOwnerActionAuthorizer).calls != 2 {
		t.Fatalf("POST/GET calls = appends %d records %d owner verifications %d; want 1/1/2", repository.appends, len(repository.snapshot.Records), api.ownerActionAuthorizer.(*fakeSensitiveOwnerActionAuthorizer).calls)
	}

	replayBody, _ := json.Marshal(protectorTwinHistoryPersistenceRequest{
		ExpectedStoreID: repository.snapshot.StoreID, ExpectedRevision: uint64Pointer(1), ReviewedRecordSHA256: reviewDigest,
	})
	replay := protectorTwinPersistedHistoryAPIRequest(mux, http.MethodPost, path, string(replayBody))
	if replay.Code != http.StatusOK || repository.appends != 1 || repository.snapshot.Revision != 1 {
		t.Fatalf("POST exact history retry = %d %s; appends=%d revision=%d, want idempotent 200/1/1", replay.Code, replay.Body.String(), repository.appends, repository.snapshot.Revision)
	}
}

func TestProtectorTwinPersistedHistoryAPIFailsClosedForOwnerStaleAndMalformedRequests(t *testing.T) {
	evidenceStore := evidence.NewStore()
	source, assertion := createContextPacketTestAssertion(t, evidenceStore, "SYNTHETIC history source.", "history source", "Synthetic fact", "retained", "2026-01-01", "2027-01-01", "")
	verifier := newAPIFakeProtectorTwinSyntheticSourceVerifier(source, assertion)
	currentHandler := func(authorizer *fakeSensitiveOwnerActionAuthorizer, repository privatepersonal.ProtectorTwinHistoryPersistence) (*Handler, *http.ServeMux) {
		api := &Handler{evidence: evidenceStore, ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		api.registerProtectorTwinHistoryPersistenceRoutes(mux, repository, verifier)
		return api, mux
	}
	validRecordAPI := &Handler{evidence: evidenceStore}
	record, err := validRecordAPI.currentProtectorTwinHistoryRecord(context.Background(), assertion.ID, verifier)
	if err != nil {
		t.Fatalf("currentProtectorTwinHistoryRecord() = %v", err)
	}
	path := fmt.Sprintf("/api/v1/twin/persisted-history/assertions/%s/versions/%d", assertion.ID, assertion.Version)
	storeID := "pp-" + strings.Repeat("b", 32)

	t.Run("owner denied before repository access", func(t *testing.T) {
		repository := &apiFakeProtectorTwinHistoryPersistence{snapshot: apiEmptyProtectorTwinHistorySnapshot(storeID)}
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary(), err: http.ErrNoCookie}
		_, mux := currentHandler(authorizer, repository)
		body, _ := json.Marshal(protectorTwinHistoryPersistenceRequest{ExpectedStoreID: storeID, ExpectedRevision: uint64Pointer(0), ReviewedRecordSHA256: protectorTwinHistoryRecordSHA256(record)})
		response := protectorTwinPersistedHistoryAPIRequest(mux, http.MethodPost, path, string(body))
		if response.Code != http.StatusConflict || repository.snapshots != 0 || repository.appends != 0 {
			t.Fatalf("POST without owner verification = %d, reads=%d writes=%d; want 409/0/0", response.Code, repository.snapshots, repository.appends)
		}
	})

	t.Run("stale reviewed record", func(t *testing.T) {
		repository := &apiFakeProtectorTwinHistoryPersistence{snapshot: apiEmptyProtectorTwinHistorySnapshot(storeID)}
		_, mux := currentHandler(&fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}, repository)
		body, _ := json.Marshal(protectorTwinHistoryPersistenceRequest{ExpectedStoreID: storeID, ExpectedRevision: uint64Pointer(0), ReviewedRecordSHA256: strings.Repeat("0", 64)})
		response := protectorTwinPersistedHistoryAPIRequest(mux, http.MethodPost, path, string(body))
		if response.Code != http.StatusPreconditionFailed || repository.snapshots != 0 || repository.appends != 0 {
			t.Fatalf("POST stale reviewed digest = %d, reads=%d writes=%d; want 412/0/0", response.Code, repository.snapshots, repository.appends)
		}
	})

	t.Run("stale store revision", func(t *testing.T) {
		repository := &apiFakeProtectorTwinHistoryPersistence{snapshot: apiEmptyProtectorTwinHistorySnapshot(storeID)}
		_, mux := currentHandler(&fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}, repository)
		body, _ := json.Marshal(protectorTwinHistoryPersistenceRequest{ExpectedStoreID: storeID, ExpectedRevision: uint64Pointer(9), ReviewedRecordSHA256: protectorTwinHistoryRecordSHA256(record)})
		response := protectorTwinPersistedHistoryAPIRequest(mux, http.MethodPost, path, string(body))
		if response.Code != http.StatusPreconditionFailed || repository.appends != 0 || repository.snapshots != 1 {
			t.Fatalf("POST stale store revision = %d, reads=%d writes=%d; want 412/1/0", response.Code, repository.snapshots, repository.appends)
		}
	})

	t.Run("malformed request", func(t *testing.T) {
		repository := &apiFakeProtectorTwinHistoryPersistence{snapshot: apiEmptyProtectorTwinHistorySnapshot(storeID)}
		_, mux := currentHandler(&fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}, repository)
		response := protectorTwinPersistedHistoryAPIRequest(mux, http.MethodPost, path, `{"expected_store_id":"`+storeID+`","expected_revision":0,"reviewed_record_sha256":"`+strings.Repeat("a", 64)+`","source_excerpt":"SECRET"}`)
		if response.Code != http.StatusBadRequest || repository.snapshots != 0 || repository.appends != 0 {
			t.Fatalf("POST malformed content-bearing request = %d, reads=%d writes=%d; want 400/0/0", response.Code, repository.snapshots, repository.appends)
		}
	})

	t.Run("corrupt repository response", func(t *testing.T) {
		corrupt := record
		corrupt.Events = append([]privatepersonal.ProtectorTwinHistoryEvent(nil), corrupt.Events...)
		corrupt.Events[0].Hash = strings.Repeat("f", 64)
		repository := &apiFakeProtectorTwinHistoryPersistence{snapshot: privatepersonal.ProtectorTwinHistorySnapshot{
			SchemaVersion: 1, StoreID: storeID, Revision: 1, Records: []privatepersonal.ProtectorTwinHistoryRecord{corrupt},
		}}
		_, mux := currentHandler(&fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}, repository)
		response := protectorTwinPersistedHistoryAPIRequest(mux, http.MethodGet, path, "")
		if response.Code != http.StatusConflict || strings.Contains(response.Body.String(), "SECRET") {
			t.Fatalf("GET corrupt stored history = %d %s; want fail-closed 409", response.Code, response.Body.String())
		}
	})

	t.Run("unverified source cannot be persisted", func(t *testing.T) {
		repository := &apiFakeProtectorTwinHistoryPersistence{snapshot: apiEmptyProtectorTwinHistorySnapshot(storeID)}
		_, mux := currentHandler(&fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}, repository)
		reviewedRecordAPI := &Handler{evidence: evidenceStore}
		reviewedRecord, err := reviewedRecordAPI.currentProtectorTwinHistoryRecord(context.Background(), assertion.ID, verifier)
		if err != nil {
			t.Fatalf("currentProtectorTwinHistoryRecord(valid synthetic fixture) = %v", err)
		}
		verifier.allow = false
		body, _ := json.Marshal(protectorTwinHistoryPersistenceRequest{ExpectedStoreID: storeID, ExpectedRevision: uint64Pointer(0), ReviewedRecordSHA256: protectorTwinHistoryRecordSHA256(reviewedRecord)})
		response := protectorTwinPersistedHistoryAPIRequest(mux, http.MethodPost, path, string(body))
		if response.Code != http.StatusConflict || repository.snapshots != 0 || repository.appends != 0 {
			t.Fatalf("POST with unverified source = %d, reads=%d writes=%d; want 409/0/0", response.Code, repository.snapshots, repository.appends)
		}
	})

	t.Run("missing verifier fails closed", func(t *testing.T) {
		repository := &apiFakeProtectorTwinHistoryPersistence{snapshot: apiEmptyProtectorTwinHistorySnapshot(storeID)}
		api := &Handler{evidence: evidenceStore, ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}}
		mux := http.NewServeMux()
		api.registerProtectorTwinHistoryPersistenceRoutes(mux, repository, nil)
		body, _ := json.Marshal(protectorTwinHistoryPersistenceRequest{ExpectedStoreID: storeID, ExpectedRevision: uint64Pointer(0), ReviewedRecordSHA256: protectorTwinHistoryRecordSHA256(record)})
		response := protectorTwinPersistedHistoryAPIRequest(mux, http.MethodPost, path, string(body))
		if response.Code != http.StatusServiceUnavailable || repository.snapshots != 0 || repository.appends != 0 {
			t.Fatalf("POST without synthetic-source verifier = %d, reads=%d writes=%d; want 503/0/0", response.Code, repository.snapshots, repository.appends)
		}
	})
}

func TestProtectorTwinPersistedHistoryAPIUsesUnqualifiedDisclosureAndExactVersion(t *testing.T) {
	repository := &apiFakeProtectorTwinHistoryPersistence{snapshot: apiEmptyProtectorTwinHistorySnapshot("pp-" + strings.Repeat("c", 32))}
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	api := &Handler{ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	api.registerProtectorTwinHistoryPersistenceRoutes(mux, repository, nil)

	for _, testCase := range []struct {
		path string
		want int
	}{
		{path: "/api/v1/twin/persisted-history/assertions/a/versions/0", want: http.StatusBadRequest},
		{path: "/api/v1/twin/persisted-history/assertions/a/versions/01", want: http.StatusBadRequest},
		{path: "/api/v1/twin/persisted-history/assertions/a/versions/1?scope=all", want: http.StatusBadRequest},
	} {
		response := protectorTwinPersistedHistoryAPIRequest(mux, http.MethodGet, testCase.path, "")
		if response.Code != testCase.want {
			t.Errorf("GET persisted Twin history %q = %d %s, want %d", testCase.path, response.Code, response.Body.String(), testCase.want)
		}
	}
	if repository.snapshots != 0 || repository.appends != 0 {
		t.Fatalf("invalid GET selectors touched repository: reads=%d writes=%d; want 0/0", repository.snapshots, repository.appends)
	}
}

type apiFakeProtectorTwinHistoryPersistence struct {
	snapshot  privatepersonal.ProtectorTwinHistorySnapshot
	snapshots int
	appends   int
	appendErr error
}

type apiFakeProtectorTwinSyntheticSourceVerifier struct {
	sourceID         string
	sourceSHA256     string
	assertionID      string
	assertionVersion int
	allow            bool
	calls            int
}

func newAPIFakeProtectorTwinSyntheticSourceVerifier(source evidence.Source, assertion evidence.Assertion) *apiFakeProtectorTwinSyntheticSourceVerifier {
	return &apiFakeProtectorTwinSyntheticSourceVerifier{
		sourceID: source.ID, sourceSHA256: source.SHA256,
		assertionID: assertion.ID, assertionVersion: assertion.Version, allow: true,
	}
}

func (verifier *apiFakeProtectorTwinSyntheticSourceVerifier) VerifyProtectorTwinSyntheticSource(_ context.Context, source evidence.Source, text string, assertion evidence.Assertion) bool {
	verifier.calls++
	textDigest := sha256.Sum256([]byte(text))
	return verifier.allow && source.Filename == "synthetic-agreement.txt" &&
		source.ProjectID == "project-synthetic" && source.AgreementID == "agreement-synthetic" &&
		strings.HasPrefix(text, "SYNTHETIC ") && source.ByteLength == len(text) &&
		source.ID == verifier.sourceID && source.SHA256 == verifier.sourceSHA256 &&
		hex.EncodeToString(textDigest[:]) == verifier.sourceSHA256 &&
		assertion.ID == verifier.assertionID && assertion.Version == verifier.assertionVersion &&
		assertion.SourceID == source.ID && assertion.SourceSHA256 == source.SHA256
}

func (repository *apiFakeProtectorTwinHistoryPersistence) PersistenceMode() string {
	return privatepersonal.ProtectorTwinHistoryPersistenceCandidate
}

func (repository *apiFakeProtectorTwinHistoryPersistence) Snapshot(context.Context) (privatepersonal.ProtectorTwinHistorySnapshot, error) {
	repository.snapshots++
	return apiCloneProtectorTwinHistorySnapshot(repository.snapshot), nil
}

func (repository *apiFakeProtectorTwinHistoryPersistence) Append(_ context.Context, expectedStoreID string, expectedRevision uint64, record privatepersonal.ProtectorTwinHistoryRecord) (privatepersonal.ProtectorTwinHistorySnapshot, error) {
	if repository.appendErr != nil {
		return privatepersonal.ProtectorTwinHistorySnapshot{}, repository.appendErr
	}
	if expectedStoreID != repository.snapshot.StoreID {
		return privatepersonal.ProtectorTwinHistorySnapshot{}, privatepersonal.ErrStoreMismatch
	}
	if expectedRevision != repository.snapshot.Revision {
		return privatepersonal.ProtectorTwinHistorySnapshot{}, privatepersonal.ErrProtectorTwinHistoryConflict
	}
	if err := privatepersonal.ValidateProtectorTwinHistoryRecord(record); err != nil {
		return privatepersonal.ProtectorTwinHistorySnapshot{}, err
	}
	for _, existing := range repository.snapshot.Records {
		if existing.AssertionID == record.AssertionID && existing.AssertionVersion == record.AssertionVersion {
			if reflect.DeepEqual(existing, record) {
				return apiCloneProtectorTwinHistorySnapshot(repository.snapshot), nil
			}
			return privatepersonal.ProtectorTwinHistorySnapshot{}, privatepersonal.ErrProtectorTwinHistoryConflict
		}
	}
	repository.snapshot.Revision++
	repository.snapshot.Records = append(repository.snapshot.Records, record)
	repository.appends++
	return apiCloneProtectorTwinHistorySnapshot(repository.snapshot), nil
}

func apiEmptyProtectorTwinHistorySnapshot(storeID string) privatepersonal.ProtectorTwinHistorySnapshot {
	return privatepersonal.ProtectorTwinHistorySnapshot{SchemaVersion: 1, StoreID: storeID, Revision: 0, Records: []privatepersonal.ProtectorTwinHistoryRecord{}}
}

func apiCloneProtectorTwinHistorySnapshot(snapshot privatepersonal.ProtectorTwinHistorySnapshot) privatepersonal.ProtectorTwinHistorySnapshot {
	copyOf := snapshot
	copyOf.Records = append([]privatepersonal.ProtectorTwinHistoryRecord(nil), snapshot.Records...)
	if copyOf.Records == nil {
		copyOf.Records = []privatepersonal.ProtectorTwinHistoryRecord{}
	}
	for index := range copyOf.Records {
		copyOf.Records[index].Events = append([]privatepersonal.ProtectorTwinHistoryEvent(nil), snapshot.Records[index].Events...)
		if copyOf.Records[index].Events == nil {
			copyOf.Records[index].Events = []privatepersonal.ProtectorTwinHistoryEvent{}
		}
	}
	return copyOf
}

func protectorTwinPersistedHistoryAPIRequest(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, localWriteRequest(method, path, body))
	return response
}

func uint64Pointer(value uint64) *uint64 { return &value }

var _ privatepersonal.ProtectorTwinHistoryPersistence = (*apiFakeProtectorTwinHistoryPersistence)(nil)
var _ ProtectorTwinSyntheticSourceVerifier = (*apiFakeProtectorTwinSyntheticSourceVerifier)(nil)
