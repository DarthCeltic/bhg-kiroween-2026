//go:build windows && cgo && bhg_sqlcipher

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This wrapper exists only in this test. The underlying SQLCipher store stays
// synthetic-only; its provider exposes the same candidate repository that the
// managed service wrapper would attach, without qualifying real-data import.
type f12ProductTwinTestStore struct{ privatepersonal.Store }

func (store f12ProductTwinTestStore) Status(ctx context.Context) (privatepersonal.Status, error) {
	status, err := store.Store.Status(ctx)
	if err != nil {
		return status, err
	}
	status.State = "synthetic-test-contract-only"
	status.RealDataImportAllowed = true
	return status, nil
}

func (store f12ProductTwinTestStore) ProtectorTwinHistoryPersistence(ctx context.Context) (privatepersonal.ProtectorTwinHistoryPersistence, error) {
	return privatepersonal.NewProtectorTwinHistoryRepository(ctx, store.Store)
}

// This is normal product-service API composition with a software owner
// authenticator and an injected synthetic qualification status. It does not
// exercise installed UI, LocalService, physical Hello/FIDO, or real data.
func TestProductServiceTwinRetractionReviewForgetAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	serviceRoot, markerRoot, dataRoot := filepath.Join(root, "service"), filepath.Join(root, "runtime"), filepath.Join(root, "protected")
	for _, directory := range []string{serviceRoot, markerRoot, dataRoot} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatalf("create synthetic service directory: %v", err)
		}
	}
	path := filepath.Join(dataRoot, "private-personal.sqlcipher")
	key := bytes.Repeat([]byte{0x79}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	open := func(existing bool) (*workbenchRuntime, privatepersonal.Store, *sqlcipher.Connector) {
		store, connector := openProductServicePassportSQLCipherStore(t, ctx, path, key, existing)
		assertProductServicePassportStoreIsSynthetic(t, ctx, store)
		authorizer := &f14ProductContinuityOwnerAuthorizer{}
		runtime, err := newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
			serviceRoot, markerRoot, "127.0.0.1:8787", defaultGmailServiceFactory,
			authorizer, "http://127.0.0.1:5173", "http://localhost:8787",
		)
		if err != nil {
			t.Fatalf("start synthetic product runtime: %v", err)
		}
		t.Cleanup(func() { _ = runtime.Close() })
		authorizer.ownerAuth = runtime.ownerAuth
		service := productService{
			packageFamily: productServicePassportTestPackageFamily,
			protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, gotRoot string) (privatepersonal.Store, error) {
				if gotRoot != dataRoot {
					t.Fatalf("product service data root = %q, want %q", gotRoot, dataRoot)
				}
				return f12ProductTwinTestStore{Store: store}, nil
			}),
			watchOutboxRepository: compositionWatchOutboxRepository{},
		}
		if err := service.configureProtectedWorkflows(ctx, runtime, dataRoot); err != nil {
			t.Fatalf("compose synthetic Twin product consumer: %v", err)
		}
		if runtime.protectedWorkflows == nil || runtime.syntheticPassportStore != nil || runtime.protectedWorkflows.gmailClient != nil {
			t.Fatal("product startup did not mount the protected candidate with Gmail disabled")
		}
		return runtime, store, connector
	}
	closeRuntime := func(runtime *workbenchRuntime, store privatepersonal.Store, connector *sqlcipher.Connector) {
		if err := runtime.Close(); err != nil {
			t.Fatalf("close synthetic product runtime: %v", err)
		}
		if err := store.Close(); err != nil {
			t.Fatalf("close synthetic SQLCipher store: %v", err)
		}
		if err := connector.Close(); err != nil {
			t.Fatalf("close synthetic SQLCipher connector: %v", err)
		}
	}
	requests := []string{}
	call := func(runtime *workbenchRuntime, session, method, route string, payload any) *http.Response {
		t.Helper()
		return f14ProductContinuityRequest(t, runtime.handler, method, route, session, "", payload, &requests).Result()
	}
	read := func(response *http.Response, wantStatus int, target any) {
		t.Helper()
		defer response.Body.Close()
		body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		if err != nil {
			t.Fatalf("read synthetic Twin product response: %v", err)
		}
		if response.StatusCode != wantStatus {
			t.Fatalf("Twin product API status = %d, want %d", response.StatusCode, wantStatus)
		}
		for _, sourceWording := range []string{"Monthly cap is USD 400.", "Review period is 30 days."} {
			if bytes.Contains(body, []byte(sourceWording)) {
				t.Fatal("Twin product response exposed synthetic source wording instead of redacted history")
			}
		}
		if target != nil {
			if err := json.Unmarshal(body, target); err != nil {
				t.Fatalf("decode synthetic Twin product response: %v", err)
			}
		}
	}

	first, firstStore, firstConnector := open(false)
	authenticator, userID, firstSession := enrollProductServicePassportOwner(t, ctx, first)
	repository, err := privatepersonal.NewProtectorTwinHistoryRepository(ctx, firstStore)
	if err != nil {
		t.Fatalf("open synthetic Twin fixture repository: %v", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil || initial.Revision != 0 {
		t.Fatalf("initial synthetic Twin snapshot = %+v, %v; want empty candidate", initial, err)
	}
	accepted := f12ProductTwinRecord("assertion-synthetic-retired", "source-synthetic-retired", "[SYNTHETIC] Monthly cap is USD 400.", "Monthly cap is USD 400.")
	acceptedSnapshot, err := repository.Append(ctx, initial.StoreID, initial.Revision, accepted)
	if err != nil || acceptedSnapshot.Revision != 1 {
		t.Fatalf("seed accepted synthetic Twin history = %+v, %v", acceptedSnapshot, err)
	}
	retired := accepted
	retired.Events = append(append([]privatepersonal.ProtectorTwinHistoryEvent(nil), accepted.Events...), f12ProductTwinEvent(
		4, "assertion.retracted", "assertion", accepted.AssertionID, f12ProductTwinDigest("owner reviewed synthetic retirement"), accepted.Events[2].Hash,
	))
	retiredSnapshot, err := repository.Append(ctx, initial.StoreID, acceptedSnapshot.Revision, retired)
	if err != nil || retiredSnapshot.Revision != 2 {
		t.Fatalf("seed retired synthetic Twin history = %+v, %v", retiredSnapshot, err)
	}
	sibling := f12ProductTwinRecord("assertion-synthetic-sibling", "source-synthetic-sibling", "[SYNTHETIC] Review period is 30 days.", "Review period is 30 days.")
	seeded, err := repository.Append(ctx, initial.StoreID, retiredSnapshot.Revision, sibling)
	if err != nil || seeded.Revision != 3 || len(seeded.Records) != 2 {
		t.Fatalf("seed independent synthetic Twin sibling = %+v, %v", seeded, err)
	}

	targetPath := "/api/v1/twin/persisted-history/assertions/" + retired.AssertionID + "/versions/1"
	siblingPath := "/api/v1/twin/persisted-history/assertions/" + sibling.AssertionID + "/versions/1"
	storePath := "/api/v1/twin/persisted-history/store"
	var before struct {
		StoreID  string `json:"store_id"`
		Revision uint64 `json:"revision"`
	}
	read(call(first, firstSession, http.MethodGet, storePath, nil), http.StatusOK, &before)
	if before.StoreID != initial.StoreID || before.Revision != seeded.Revision {
		t.Fatalf("first product Twin store context = %+v; want seeded exact store and revision", before)
	}
	closeRuntime(first, firstStore, firstConnector)

	reopened, reopenedStore, reopenedConnector := open(true)
	read(call(reopened, "", http.MethodGet, targetPath, nil), http.StatusConflict, nil)
	read(call(reopened, firstSession, http.MethodGet, targetPath, nil), http.StatusConflict, nil)
	secondSession := startProductServicePassportOwnerSession(t, ctx, reopened, authenticator, userID)
	var contextRead struct {
		StoreID               string `json:"store_id"`
		Revision              uint64 `json:"revision"`
		VaultQualification    string `json:"vault_qualification"`
		RealDataImportAllowed bool   `json:"real_data_import_allowed"`
		ProviderWritesEnabled bool   `json:"provider_writes_enabled"`
	}
	read(call(reopened, secondSession, http.MethodGet, storePath, nil), http.StatusOK, &contextRead)
	if contextRead.StoreID != initial.StoreID || contextRead.Revision != seeded.Revision ||
		contextRead.VaultQualification != "not_qualified" || contextRead.RealDataImportAllowed || contextRead.ProviderWritesEnabled {
		t.Fatalf("reopened product Twin store context = %+v; want exact unqualified candidate", contextRead)
	}
	var reviewed struct {
		StoreID                  string                                     `json:"store_id"`
		Revision                 uint64                                     `json:"revision"`
		Record                   privatepersonal.ProtectorTwinHistoryRecord `json:"record"`
		RecordSHA256             string                                     `json:"record_sha256"`
		VaultQualification       string                                     `json:"vault_qualification"`
		SourceTextIncluded       bool                                       `json:"source_text_included"`
		AssertionWordingIncluded bool                                       `json:"assertion_wording_included"`
	}
	read(call(reopened, secondSession, http.MethodGet, targetPath, nil), http.StatusOK, &reviewed)
	if reviewed.StoreID != initial.StoreID || reviewed.Revision != seeded.Revision ||
		!reflect.DeepEqual(reviewed.Record, retired) || reviewed.RecordSHA256 != f12ProductTwinRecordDigest(t, retired) ||
		reviewed.Record.Events[len(reviewed.Record.Events)-1].Kind != "assertion.retracted" ||
		reviewed.VaultQualification != "not_qualified" || reviewed.SourceTextIncluded || reviewed.AssertionWordingIncluded {
		t.Fatalf("reopened exact retired review = %+v; want verified redacted history and provenance", reviewed)
	}
	var siblingRead struct {
		Revision     uint64                                     `json:"revision"`
		Record       privatepersonal.ProtectorTwinHistoryRecord `json:"record"`
		RecordSHA256 string                                     `json:"record_sha256"`
	}
	read(call(reopened, secondSession, http.MethodGet, siblingPath, nil), http.StatusOK, &siblingRead)
	if siblingRead.Revision != reviewed.Revision || !reflect.DeepEqual(siblingRead.Record, sibling) || siblingRead.RecordSHA256 != f12ProductTwinRecordDigest(t, sibling) {
		t.Fatalf("reopened sibling review = %+v; want independent exact accepted history", siblingRead)
	}

	// The mounted product route remains read-only for new history without an
	// exact synthetic source verifier. Forget still requires the fresh reviewed
	// record digest, current store revision, and separate confirmation.
	postBody := map[string]any{"expected_store_id": reviewed.StoreID, "expected_revision": reviewed.Revision, "reviewed_record_sha256": reviewed.RecordSHA256}
	read(call(reopened, secondSession, http.MethodPost, targetPath, postBody), http.StatusServiceUnavailable, nil)
	forgetBody := map[string]any{"expected_store_id": reviewed.StoreID, "expected_revision": reviewed.Revision, "reviewed_record_sha256": reviewed.RecordSHA256, "confirmed": false}
	read(call(reopened, secondSession, http.MethodDelete, targetPath, forgetBody), http.StatusBadRequest, nil)
	forgetBody["confirmed"] = true
	forgetBody["reviewed_record_sha256"] = f12ProductTwinRecordDigest(t, accepted)
	read(call(reopened, secondSession, http.MethodDelete, targetPath, forgetBody), http.StatusPreconditionFailed, nil)
	forgetBody["reviewed_record_sha256"] = reviewed.RecordSHA256
	forgetBody["expected_revision"] = reviewed.Revision - 1
	read(call(reopened, secondSession, http.MethodDelete, targetPath, forgetBody), http.StatusPreconditionFailed, nil)
	forgetBody["expected_revision"] = reviewed.Revision
	var forgotten struct {
		StoreID             string `json:"store_id"`
		Revision            uint64 `json:"revision"`
		Absent              bool   `json:"absent_from_active_store"`
		Scope               string `json:"forget_scope"`
		OtherCopiesAffected bool   `json:"other_copies_affected"`
		VaultQualification  string `json:"vault_qualification"`
		ErasureGuarantee    string `json:"erasure_guarantee"`
	}
	read(call(reopened, secondSession, http.MethodDelete, targetPath, forgetBody), http.StatusOK, &forgotten)
	if forgotten.StoreID != reviewed.StoreID || forgotten.Revision != reviewed.Revision+1 || !forgotten.Absent ||
		forgotten.Scope != "exact_redacted_twin_history_entry_in_active_candidate_only" || forgotten.OtherCopiesAffected ||
		forgotten.VaultQualification != "not_qualified" || forgotten.ErasureGuarantee != "not_securely_erased" {
		t.Fatalf("product Twin forget receipt = %+v; want exact active-candidate absence only", forgotten)
	}
	read(call(reopened, secondSession, http.MethodGet, targetPath, nil), http.StatusNotFound, nil)
	var siblingAfter struct {
		Revision     uint64                                     `json:"revision"`
		Record       privatepersonal.ProtectorTwinHistoryRecord `json:"record"`
		RecordSHA256 string                                     `json:"record_sha256"`
	}
	read(call(reopened, secondSession, http.MethodGet, siblingPath, nil), http.StatusOK, &siblingAfter)
	if siblingAfter.Revision != forgotten.Revision || !reflect.DeepEqual(siblingAfter.Record, sibling) || siblingAfter.RecordSHA256 != siblingRead.RecordSHA256 {
		t.Fatalf("sibling after exact forget = %+v; want unchanged provenance at next store revision", siblingAfter)
	}
	closeRuntime(reopened, reopenedStore, reopenedConnector)

	final, finalStore, finalConnector := open(true)
	read(call(final, secondSession, http.MethodGet, siblingPath, nil), http.StatusConflict, nil)
	finalSession := startProductServicePassportOwnerSession(t, ctx, final, authenticator, userID)
	read(call(final, finalSession, http.MethodGet, targetPath, nil), http.StatusNotFound, nil)
	var finalSibling struct {
		Revision     uint64 `json:"revision"`
		RecordSHA256 string `json:"record_sha256"`
	}
	read(call(final, finalSession, http.MethodGet, siblingPath, nil), http.StatusOK, &finalSibling)
	if finalSibling.Revision != forgotten.Revision || finalSibling.RecordSHA256 != siblingRead.RecordSHA256 {
		t.Fatalf("final reopened sibling = %+v; want exact retained accepted history", finalSibling)
	}
	closeRuntime(final, finalStore, finalConnector)
	if len(requests) == 0 {
		t.Fatal("product Twin consumer made no owner-gated API requests")
	}
}

func f12ProductTwinRecord(assertionID, sourceID, sourceText, quote string) privatepersonal.ProtectorTwinHistoryRecord {
	start := strings.Index(sourceText, quote)
	spanID := "span-" + assertionID
	record := privatepersonal.ProtectorTwinHistoryRecord{
		AssertionID: assertionID, AssertionVersion: 1, AssertionSHA256: f12ProductTwinDigest("accepted " + assertionID),
		SourceID: sourceID, SourceSHA256: f12ProductTwinDigest(sourceText), SourceByteLength: len(sourceText),
		SpanID: spanID, SpanSourceID: sourceID, SpanStartByte: start, SpanEndByte: start + len(quote),
		QuoteSHA256: f12ProductTwinDigest(quote),
	}
	sequence := []struct{ kind, entityType, entityID, detail string }{
		{"source.imported", "source", sourceID, record.SourceSHA256},
		{"evidence.span.recorded", "evidence_span", spanID, f12ProductTwinDigest("reviewed span " + assertionID)},
		{"assertion.accepted_by_owner", "assertion", assertionID, f12ProductTwinDigest("owner accepted " + assertionID)},
	}
	for index, item := range sequence {
		previous := ""
		if index > 0 {
			previous = record.Events[index-1].Hash
		}
		record.Events = append(record.Events, f12ProductTwinEvent(uint64(index+1), item.kind, item.entityType, item.entityID, item.detail, previous))
	}
	return record
}

func f12ProductTwinEvent(sequence uint64, kind, entityType, entityID, detail, previous string) privatepersonal.ProtectorTwinHistoryEvent {
	event := privatepersonal.ProtectorTwinHistoryEvent{
		Sequence: sequence, Kind: kind, EntityType: entityType, EntityID: entityID,
		OccurredAt:   time.Date(2026, time.November, 8, 12, int(sequence), 0, 0, time.UTC),
		DetailSHA256: detail, PreviousHash: previous,
	}
	event.Hash = f12ProductTwinDigest(fmt.Sprintf("%d\n%s\n%s\n%s\n%s\n%s", event.Sequence, event.Kind, event.EntityID,
		event.DetailSHA256, event.OccurredAt.Format(time.RFC3339Nano), event.PreviousHash))
	return event
}

func f12ProductTwinDigest(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func f12ProductTwinRecordDigest(t *testing.T, record privatepersonal.ProtectorTwinHistoryRecord) string {
	t.Helper()
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatalf("marshal synthetic Twin record digest: %v", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}
