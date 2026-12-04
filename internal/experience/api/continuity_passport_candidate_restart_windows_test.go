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

// This API-level regression exercises the same single-row repository that the
// installed synthetic runtime wires into the protected Continuity routes. The
// test authorizer is a fixture; it does not qualify the package owner boundary.
func TestOwnerGatedFixedSyntheticContinuityDemoRoutesSurviveSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "fixed-synthetic-continuity-api.sqlcipher")
	key := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	firstStore, firstConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, firstStore)
	firstRepository, err := privatepersonal.NewSyntheticContinuityDemoRepository(firstStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityDemoRepository(first) error = %v", err)
	}
	firstMux := newSyntheticContinuityOwnerAPIMux(firstRepository, continuityLifecycleTestAuthorizer{})
	initial := continuityAPICall(firstMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var initialItems continuityItemsResponse
	if initial.Code != http.StatusOK || initial.Header().Get("ETag") == "" ||
		json.Unmarshal(initial.Body.Bytes(), &initialItems) != nil || len(initialItems.Items) != 0 ||
		initialItems.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		initialItems.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || initialItems.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("initial fixed-demo API list = %d body %s; want empty identified unqualified candidate", initial.Code, initial.Body.String())
	}

	fixture := fixedSyntheticContinuityDemoInput(t)
	encodedFixture, err := json.Marshal(fixture)
	if err != nil {
		t.Fatalf("json.Marshal(fixed synthetic fixture) error = %v", err)
	}
	privateNote, err := json.Marshal(agentcontext.ContinuityInput{Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{
		Title: "Unapproved arbitrary note", Body: "This text must never enter the fixed demo row.",
	}})
	if err != nil {
		t.Fatalf("json.Marshal(arbitrary note) error = %v", err)
	}
	rejected := continuityAPICall(firstMux, http.MethodPost, "/api/v1/continuity/items", initial.Header().Get("ETag"), string(privateNote))
	unchanged := continuityAPICall(firstMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var unchangedItems continuityItemsResponse
	if rejected.Code != http.StatusBadRequest || unchanged.Code != http.StatusOK ||
		unchanged.Header().Get("ETag") != initial.Header().Get("ETag") ||
		json.Unmarshal(unchanged.Body.Bytes(), &unchangedItems) != nil || len(unchangedItems.Items) != 0 {
		t.Fatalf("arbitrary fixed-demo create = %d then list %d ETag %q; want rejection and unchanged empty row", rejected.Code, unchanged.Code, unchanged.Header().Get("ETag"))
	}

	saved := continuityAPICall(firstMux, http.MethodPost, "/api/v1/continuity/items", unchanged.Header().Get("ETag"), string(encodedFixture))
	var savedItem agentcontext.ContinuityItem
	if saved.Code != http.StatusCreated || saved.Header().Get("ETag") == unchanged.Header().Get("ETag") ||
		json.Unmarshal(saved.Body.Bytes(), &savedItem) != nil || savedItem.ID == "" || !sameSyntheticContinuityInput(savedItem, fixture) {
		t.Fatalf("fixed V1 API save = %d ETag %q body %s; want exact cited note at revision 1", saved.Code, saved.Header().Get("ETag"), saved.Body.String())
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first fixed-demo store: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first fixed-demo SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	reopenedRepository, err := privatepersonal.NewSyntheticContinuityDemoRepository(reopenedStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityDemoRepository(reopen) error = %v", err)
	}
	reopenedMux := newSyntheticContinuityOwnerAPIMux(reopenedRepository, continuityLifecycleTestAuthorizer{})
	readback := continuityAPICall(reopenedMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var recovered continuityItemsResponse
	if readback.Code != http.StatusOK || readback.Header().Get("ETag") != saved.Header().Get("ETag") ||
		json.Unmarshal(readback.Body.Bytes(), &recovered) != nil || len(recovered.Items) != 1 ||
		recovered.Items[0].ID != savedItem.ID || !sameSyntheticContinuityInput(recovered.Items[0], fixture) ||
		recovered.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		recovered.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || recovered.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("fixed V1 API read after SQLCipher reopen = %d ETag %q body %s; want same item/citation and unqualified labels", readback.Code, readback.Header().Get("ETag"), readback.Body.String())
	}

	correctionBody := `{"expected_version":1,"confirm_exact_version":true,"title":"Community room planning note","body":"The planning session remains Thursday at 4:00. Recheck room access with the organizer on Wednesday."}`
	corrected := continuityAPICall(reopenedMux, http.MethodPost, "/api/v1/continuity/items/"+savedItem.ID+"/correction", readback.Header().Get("ETag"), correctionBody)
	var correction continuityCorrectionResponse
	if corrected.Code != http.StatusOK || corrected.Header().Get("ETag") == readback.Header().Get("ETag") ||
		json.Unmarshal(corrected.Body.Bytes(), &correction) != nil || correction.ItemID != savedItem.ID || correction.Current.Number != 2 ||
		correction.Current.Title != continuityFixedDemoTitle || correction.Current.Body != continuityFixedDemoV2 ||
		correction.Current.Provenance == nil || correction.Current.Provenance.ReviewState != "owner_corrected" ||
		correction.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		correction.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || correction.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("fixed V2 API correction = %d ETag %q body %s; want exact corrected version and unqualified labels", corrected.Code, corrected.Header().Get("ETag"), corrected.Body.String())
	}
	wantCorrectedProvenance := *fixture.Provenance
	wantCorrectedProvenance.ReviewState = "owner_corrected"
	if *correction.Current.Provenance != wantCorrectedProvenance {
		t.Fatalf("corrected API citation = %+v; want exact V1 source hashes/span and owner_corrected state", correction.Current.Provenance)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("close corrected fixed-demo store: %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("close corrected fixed-demo SQLCipher connector: %v", err)
	}

	correctedKey := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	defer clear(correctedKey)
	correctedStore, correctedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, correctedKey, true)
	assertAPIPassportCandidateStatus(t, ctx, correctedStore)
	correctedRepository, err := privatepersonal.NewSyntheticContinuityDemoRepository(correctedStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityDemoRepository(corrected reopen) error = %v", err)
	}
	correctedMux := newSyntheticContinuityOwnerAPIMux(correctedRepository, continuityLifecycleTestAuthorizer{})
	correctedReadback := continuityAPICall(correctedMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var correctedItems continuityItemsResponse
	if correctedReadback.Code != http.StatusOK || correctedReadback.Header().Get("ETag") != corrected.Header().Get("ETag") ||
		json.Unmarshal(correctedReadback.Body.Bytes(), &correctedItems) != nil || len(correctedItems.Items) != 1 ||
		correctedItems.Items[0].ID != savedItem.ID || len(correctedItems.Items[0].Versions) != 2 {
		t.Fatalf("fixed V1/V2 API read after correction reopen = %d ETag %q body %s; want one item with both versions", correctedReadback.Code, correctedReadback.Header().Get("ETag"), correctedReadback.Body.String())
	}
	versions := correctedItems.Items[0].Versions
	if versions[0].Number != 1 || versions[0].Title != fixture.Title || versions[0].Body != fixture.Body ||
		versions[0].Provenance == nil || *versions[0].Provenance != *fixture.Provenance ||
		versions[1].Number != 2 || versions[1].Title != continuityFixedDemoTitle || versions[1].Body != continuityFixedDemoV2 ||
		versions[1].Provenance == nil || *versions[1].Provenance != wantCorrectedProvenance {
		t.Fatalf("fixed correction history after reopen = %+v; want exact V1 citation and fixed V2 correction", versions)
	}
	forgotten := continuityAPICall(correctedMux, http.MethodPost, "/api/v1/continuity/items/"+savedItem.ID+"/forget", correctedReadback.Header().Get("ETag"), `{"expected_version":2,"confirm_exact_item":true}`)
	var forgetOutcome agentcontext.ContinuityForgetOutcome
	if forgotten.Code != http.StatusOK || forgotten.Header().Get("ETag") == correctedReadback.Header().Get("ETag") ||
		json.Unmarshal(forgotten.Body.Bytes(), &forgetOutcome) != nil || !forgetOutcome.Removed || !forgetOutcome.AbsentFromStore ||
		forgetOutcome.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		forgetOutcome.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || forgetOutcome.Vault != agentcontext.ContinuityVaultUnqualified ||
		forgetOutcome.Erasure != agentcontext.ContinuityForgetErasure {
		t.Fatalf("fixed V2 API forget = %d ETag %q body %s; want active-store absence without secure-erasure claim", forgotten.Code, forgotten.Header().Get("ETag"), forgotten.Body.String())
	}
	if err := correctedStore.Close(); err != nil {
		t.Fatalf("close forgotten fixed-demo store: %v", err)
	}
	if err := correctedConnector.Close(); err != nil {
		t.Fatalf("close forgotten fixed-demo SQLCipher connector: %v", err)
	}

	finalKey := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	defer clear(finalKey)
	finalStore, finalConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, finalKey, true)
	assertAPIPassportCandidateStatus(t, ctx, finalStore)
	defer func() {
		if err := finalStore.Close(); err != nil {
			t.Errorf("close final fixed-demo store: %v", err)
		}
		if err := finalConnector.Close(); err != nil {
			t.Errorf("close final fixed-demo SQLCipher connector: %v", err)
		}
	}()
	finalRepository, err := privatepersonal.NewSyntheticContinuityDemoRepository(finalStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityDemoRepository(final reopen) error = %v", err)
	}
	finalMux := newSyntheticContinuityOwnerAPIMux(finalRepository, continuityLifecycleTestAuthorizer{})
	finalReadback := continuityAPICall(finalMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var finalItems continuityItemsResponse
	if finalReadback.Code != http.StatusOK || finalReadback.Header().Get("ETag") != forgotten.Header().Get("ETag") ||
		json.Unmarshal(finalReadback.Body.Bytes(), &finalItems) != nil || len(finalItems.Items) != 0 ||
		finalItems.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		finalItems.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || finalItems.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("fixed-demo API after forget and reopen = %d ETag %q body %s; want absent item at retained revision", finalReadback.Code, finalReadback.Header().Get("ETag"), finalReadback.Body.String())
	}
}

const (
	continuityFixedDemoTitle = "Community room planning note"
	continuityFixedDemoV2    = "The planning session remains Thursday at 4:00. Recheck room access with the organizer on Wednesday."
)

func fixedSyntheticContinuityDemoInput(t *testing.T) agentcontext.ContinuityInput {
	t.Helper()
	const (
		sourceText = "Synthetic workshop note: The community room is booked for Thursday at 4:00 for the planning session."
		quote      = "The community room is booked for Thursday at 4:00 for the planning session."
		sourceID   = "synth-continuity-room-booking-001"
		sourceRef  = "synth-continuity-room-booking-source-001"
		messageRef = "synth-continuity-room-booking-record-001"
	)
	sourceBytes := []byte(sourceText)
	quoteBytes := []byte(quote)
	start := bytes.Index(sourceBytes, quoteBytes)
	if start < 0 {
		t.Fatal("fixed synthetic quote was not found in its bundled source")
	}
	messageBytes := append([]byte(messageRef+"\n"), sourceBytes...)
	return agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: continuityFixedDemoTitle, Body: quote,
			Provenance: &agentcontext.ContinuityProvenance{
				SourceID: sourceID, SourceKind: "synthetic", SourceRef: sourceRef, MessageRef: messageRef,
				SourceSHA256: syntheticContinuityDigest(sourceBytes), MessageSHA256: syntheticContinuityDigest(messageBytes),
				StartByte: start, EndByte: start + len(quoteBytes), QuoteSHA256: syntheticContinuityDigest(quoteBytes),
				CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
			},
		},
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
