//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This test connects the existing owner-gated Continuity routes to the real
// synthetic privatepersonal repository candidate. Its authorizer is a test
// fixture only; no physical owner verification or vault qualification occurs.
func TestOwnerGatedSyntheticPassportItemSurvivesCandidateStoreReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-passport-api-reopen.sqlcipher")
	key := bytes.Repeat([]byte{0x53}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	firstStore, firstConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, firstStore)
	firstRepository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(firstStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(first) error = %v", err)
	}
	firstMux := newSyntheticContinuityOwnerAPIMux(firstRepository, continuityLifecycleTestAuthorizer{})
	initial := continuityAPICall(firstMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	if initial.Code != http.StatusOK {
		t.Fatalf("initial owner-gated list = %d body %s; want synthetic candidate snapshot", initial.Code, initial.Body.String())
	}
	var initialItems continuityItemsResponse
	if err := json.Unmarshal(initial.Body.Bytes(), &initialItems); err != nil || len(initialItems.Items) != 0 || initialItems.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		initialItems.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || initialItems.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("initial list = %+v, decode error %v; want empty unqualified candidate", initialItems, err)
	}
	input := syntheticSourceLinkedContinuityInput(t)
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal synthetic Passport input: %v", err)
	}
	saved := continuityAPICall(firstMux, http.MethodPost, "/api/v1/continuity/items", initial.Header().Get("ETag"), string(encoded))
	if saved.Code != http.StatusCreated || saved.Header().Get("ETag") == "" || saved.Header().Get("ETag") == initial.Header().Get("ETag") {
		t.Fatalf("owner-gated synthetic save = %d ETag %q body %s; want revision 1", saved.Code, saved.Header().Get("ETag"), saved.Body.String())
	}
	var savedItem agentcontext.ContinuityItem
	if err := json.Unmarshal(saved.Body.Bytes(), &savedItem); err != nil || !sameSyntheticContinuityInput(savedItem, input) {
		t.Fatalf("saved source-linked item = %+v, decode error %v; want exact first version and provenance", savedItem, err)
	}
	if savedItem.Versions[0].Number != 1 || savedItem.Versions[0].Provenance == nil ||
		savedItem.Versions[0].Provenance.SourceRef != input.Provenance.SourceRef ||
		savedItem.Versions[0].Provenance.MessageRef != input.Provenance.MessageRef ||
		savedItem.Versions[0].Provenance.SourceSHA256 != input.Provenance.SourceSHA256 ||
		savedItem.Versions[0].Provenance.MessageSHA256 != input.Provenance.MessageSHA256 ||
		savedItem.Versions[0].Provenance.QuoteSHA256 != input.Provenance.QuoteSHA256 {
		t.Fatalf("saved version/citation = %+v; want exact source-linked item at version 1", savedItem)
	}
	if strings.Contains(saved.Body.String(), "Synthetic source record:") || strings.Contains(saved.Body.String(), "Synthetic message body:") {
		t.Fatalf("save response included source/message bytes instead of source references and digests: %s", saved.Body.String())
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first candidate store: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x53}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened candidate store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()
	reopenedRepository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(reopenedStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(reopened) error = %v", err)
	}
	reopenedMux := newSyntheticContinuityOwnerAPIMux(reopenedRepository, continuityLifecycleTestAuthorizer{})
	readback := continuityAPICall(reopenedMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var recovered continuityItemsResponse
	if readback.Code != http.StatusOK || readback.Header().Get("ETag") != saved.Header().Get("ETag") ||
		json.Unmarshal(readback.Body.Bytes(), &recovered) != nil || len(recovered.Items) != 1 ||
		recovered.Items[0].ID != savedItem.ID || !sameSyntheticContinuityInput(recovered.Items[0], input) {
		t.Fatalf("owner-gated read after close/reopen = %d ETag %q body %s; want same item, version, and source reference", readback.Code, readback.Header().Get("ETag"), readback.Body.String())
	}
	if recovered.Items[0].Versions[0].Number != savedItem.Versions[0].Number || recovered.Items[0].Versions[0].Provenance == nil ||
		recovered.Items[0].Versions[0].Provenance.SourceRef != savedItem.Versions[0].Provenance.SourceRef ||
		recovered.Items[0].Versions[0].Provenance.MessageRef != savedItem.Versions[0].Provenance.MessageRef ||
		recovered.Items[0].Versions[0].Provenance.SourceSHA256 != savedItem.Versions[0].Provenance.SourceSHA256 ||
		recovered.Items[0].Versions[0].Provenance.MessageSHA256 != savedItem.Versions[0].Provenance.MessageSHA256 ||
		recovered.Items[0].Versions[0].Provenance.QuoteSHA256 != savedItem.Versions[0].Provenance.QuoteSHA256 ||
		recovered.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		recovered.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || recovered.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("recovered Passport metadata = %+v; want exact citation at version %d with candidate/unqualified labels", recovered.Items[0], savedItem.Versions[0].Number)
	}
	if strings.Contains(readback.Body.String(), "Synthetic source record:") || strings.Contains(readback.Body.String(), "Synthetic message body:") {
		t.Fatalf("readback response included source/message bytes: %s", readback.Body.String())
	}

	correctionBody := `{"expected_version":1,"confirm_exact_version":true,"title":"SYNTHETIC_CORRECTED_PRIVATE_TITLE","body":"SYNTHETIC_CORRECTED_PRIVATE_BODY: owner reviewed the exact source-linked version."}`
	corrected := continuityAPICall(reopenedMux, http.MethodPost, "/api/v1/continuity/items/"+savedItem.ID+"/correction", readback.Header().Get("ETag"), correctionBody)
	if corrected.Code != http.StatusOK || corrected.Header().Get("ETag") == readback.Header().Get("ETag") {
		t.Fatalf("owner-gated synthetic correction = %d ETag %q body %s; want a new revision after exact-version review", corrected.Code, corrected.Header().Get("ETag"), corrected.Body.String())
	}
	var correction continuityCorrectionResponse
	if err := json.Unmarshal(corrected.Body.Bytes(), &correction); err != nil || correction.ItemID != savedItem.ID || correction.Current.Number != 2 ||
		correction.Current.Title != "SYNTHETIC_CORRECTED_PRIVATE_TITLE" ||
		correction.Current.Body != "SYNTHETIC_CORRECTED_PRIVATE_BODY: owner reviewed the exact source-linked version." ||
		correction.Current.Provenance == nil || correction.Current.Provenance.ReviewState != "owner_corrected" ||
		correction.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		correction.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || correction.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("correction response = %+v, decode error %v; want version 2 with owner-corrected citation and explicit candidate status", correction, err)
	}
	if *correction.Current.Provenance != *savedItem.Versions[0].Provenance {
		wantProvenance := *savedItem.Versions[0].Provenance
		wantProvenance.ReviewState = "owner_corrected"
		if *correction.Current.Provenance != wantProvenance {
			t.Fatalf("corrected provenance = %+v; want original exact citation with review state owner_corrected", *correction.Current.Provenance)
		}
	}
	if strings.Contains(corrected.Body.String(), "Synthetic source record:") || strings.Contains(corrected.Body.String(), "Synthetic message body:") {
		t.Fatalf("correction response included source/message bytes: %s", corrected.Body.String())
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("close corrected candidate store: %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("close corrected SQLCipher connector: %v", err)
	}

	correctionReopenKey := bytes.Repeat([]byte{0x53}, sqlcipher.RequiredKeyBytes)
	defer clear(correctionReopenKey)
	correctedStore, correctedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, correctionReopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, correctedStore)
	defer func() {
		if err := correctedStore.Close(); err != nil {
			t.Errorf("close corrected reopened candidate store: %v", err)
		}
		if err := correctedConnector.Close(); err != nil {
			t.Errorf("close corrected reopened SQLCipher connector: %v", err)
		}
	}()
	correctedRepository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(correctedStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(corrected reopen) error = %v", err)
	}
	correctedMux := newSyntheticContinuityOwnerAPIMux(correctedRepository, continuityLifecycleTestAuthorizer{})
	correctedReadback := continuityAPICall(correctedMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var correctedItems continuityItemsResponse
	if correctedReadback.Code != http.StatusOK || correctedReadback.Header().Get("ETag") != corrected.Header().Get("ETag") ||
		json.Unmarshal(correctedReadback.Body.Bytes(), &correctedItems) != nil || len(correctedItems.Items) != 1 ||
		correctedItems.Items[0].ID != savedItem.ID || len(correctedItems.Items[0].Versions) != 2 {
		t.Fatalf("owner-gated correction readback after second close/reopen = %d ETag %q body %s; want both exact versions", correctedReadback.Code, correctedReadback.Header().Get("ETag"), correctedReadback.Body.String())
	}
	versions := correctedItems.Items[0].Versions
	if versions[0].Number != 1 || versions[0].Title != input.Title || versions[0].Body != input.Body ||
		versions[0].Provenance == nil || *versions[0].Provenance != *input.Provenance ||
		versions[1].Number != 2 || versions[1].Title != "SYNTHETIC_CORRECTED_PRIVATE_TITLE" ||
		versions[1].Body != "SYNTHETIC_CORRECTED_PRIVATE_BODY: owner reviewed the exact source-linked version." ||
		versions[1].Provenance == nil || versions[1].Provenance.ReviewState != "owner_corrected" {
		t.Fatalf("corrected versions after second close/reopen = %+v; want original citation plus corrected lineage", versions)
	}
	correctedProvenance := *versions[1].Provenance
	wantCorrectedProvenance := *input.Provenance
	wantCorrectedProvenance.ReviewState = "owner_corrected"
	if correctedProvenance != wantCorrectedProvenance || correctedItems.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		correctedItems.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || correctedItems.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("corrected readback metadata = %+v; want exact citations and unqualified candidate labels", correctedItems)
	}
	if strings.Contains(correctedReadback.Body.String(), "Synthetic source record:") || strings.Contains(correctedReadback.Body.String(), "Synthetic message body:") {
		t.Fatalf("corrected readback included source/message bytes: %s", correctedReadback.Body.String())
	}
}

func openAPIPassportSQLCipherStore(t *testing.T, ctx context.Context, databasePath string, key []byte, existing bool) (privatepersonal.Store, *sqlcipher.Connector) {
	t.Helper()
	var connector *sqlcipher.Connector
	var err error
	if existing {
		connector, err = sqlcipher.OpenExistingConnector(databasePath, key)
	} else {
		connector, err = sqlcipher.NewConnector(databasePath, key)
	}
	if err != nil {
		t.Fatalf("create SQLCipher connector(existing=%t): %v", existing, err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		_ = database.Close()
		_ = connector.Close()
		t.Fatalf("Open(synthetic-only candidate, existing=%t): %v", existing, err)
	}
	t.Cleanup(func() {
		_ = store.Close()
		_ = connector.Close()
	})
	return store, connector
}

func assertAPIPassportCandidateStatus(t *testing.T, ctx context.Context, store privatepersonal.Store) {
	t.Helper()
	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed || !strings.HasPrefix(status.EngineVersion, privatepersonal.RequiredSQLCipherVersion) {
		t.Fatalf("candidate status = %+v, error %v; want synthetic-only with real-data import disabled", status, err)
	}
}
