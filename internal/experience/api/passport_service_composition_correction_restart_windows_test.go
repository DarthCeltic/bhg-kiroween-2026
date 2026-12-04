//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This exercises the normal API handler/repository composition through a
// source-linked correction and two SQLCipher reopen boundaries. Its authorizer
// and source fixture are synthetic test evidence, not physical owner or
// installed-service qualification.
func TestSyntheticPassportServiceCompositionRecoversCorrectionHistoryAfterRestart(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-passport-composition-correction.sqlcipher")
	firstKey := bytes.Repeat([]byte{0x64}, sqlcipher.RequiredKeyBytes)
	defer clear(firstKey)

	firstStore, firstConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, firstKey, false)
	assertAPIPassportCandidateStatus(t, ctx, firstStore)
	firstRepository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(firstStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(first) error = %v", err)
	}
	firstService := newSyntheticPassportCompositionService(t, firstRepository, continuityLifecycleTestAuthorizer{})
	var firstRequests []string
	firstCall := func(method, path, ifMatch, body string) *httptest.ResponseRecorder {
		return passportServiceCompositionRequest(firstService, method, path, ifMatch, body, &firstRequests)
	}
	initial := firstCall(http.MethodGet, "/api/v1/continuity/items", "", "")
	var initialSnapshot continuityItemsResponse
	if initial.Code != http.StatusOK || initial.Header().Get("ETag") == "" || json.Unmarshal(initial.Body.Bytes(), &initialSnapshot) != nil ||
		len(initialSnapshot.Items) != 0 || initialSnapshot.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("initial product-composition snapshot = %d %s; want empty synthetic candidate with an ETag", initial.Code, initial.Body.String())
	}

	input := syntheticSourceLinkedContinuityInput(t)
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal synthetic source-cited item: %v", err)
	}
	saved := firstCall(http.MethodPost, "/api/v1/continuity/items", initial.Header().Get("ETag"), string(encoded))
	var savedItem agentcontext.ContinuityItem
	if saved.Code != http.StatusCreated || saved.Header().Get("ETag") == "" || json.Unmarshal(saved.Body.Bytes(), &savedItem) != nil ||
		!sameSyntheticContinuityInput(savedItem, input) || len(savedItem.Versions) != 1 || savedItem.Versions[0].Number != 1 {
		t.Fatalf("first composed save = %d ETag %q body %s; want one source-linked version", saved.Code, saved.Header().Get("ETag"), saved.Body.String())
	}
	if strings.Contains(saved.Body.String(), "Synthetic source record:") || strings.Contains(saved.Body.String(), "Synthetic message body:") {
		t.Fatalf("first save response exposed source/message bytes: %s", saved.Body.String())
	}

	firstService.Close()
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first synthetic store: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	secondKey := bytes.Repeat([]byte{0x64}, sqlcipher.RequiredKeyBytes)
	defer clear(secondKey)
	secondStore, secondConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, secondKey, true)
	assertAPIPassportCandidateStatus(t, ctx, secondStore)
	secondRepository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(secondStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(second) error = %v", err)
	}
	secondService := newSyntheticPassportCompositionService(t, secondRepository, continuityLifecycleTestAuthorizer{})
	var secondRequests []string
	secondCall := func(method, path, ifMatch, body string) *httptest.ResponseRecorder {
		return passportServiceCompositionRequest(secondService, method, path, ifMatch, body, &secondRequests)
	}
	afterFirstRestart := secondCall(http.MethodGet, "/api/v1/continuity/items", "", "")
	var firstReadback continuityItemsResponse
	if afterFirstRestart.Code != http.StatusOK || afterFirstRestart.Header().Get("ETag") != saved.Header().Get("ETag") ||
		json.Unmarshal(afterFirstRestart.Body.Bytes(), &firstReadback) != nil || len(firstReadback.Items) != 1 ||
		firstReadback.Items[0].ID != savedItem.ID || !sameSyntheticContinuityInput(firstReadback.Items[0], input) ||
		len(firstReadback.Items[0].Versions) != 1 || firstReadback.Items[0].Versions[0].Provenance == nil ||
		*firstReadback.Items[0].Versions[0].Provenance != *input.Provenance {
		t.Fatalf("first-restart readback = %d ETag %q body %s; want exact version 1 and citation", afterFirstRestart.Code, afterFirstRestart.Header().Get("ETag"), afterFirstRestart.Body.String())
	}

	correctionRequest := struct {
		ExpectedVersion     int    `json:"expected_version"`
		ConfirmExactVersion bool   `json:"confirm_exact_version"`
		Title               string `json:"title"`
		Body                string `json:"body"`
	}{
		ExpectedVersion: 1, ConfirmExactVersion: true,
		Title: "SYNTHETIC_CORRECTED_PRIVATE_TITLE",
		Body:  "SYNTHETIC_CORRECTED_PRIVATE_BODY: owner reviewed the exact persisted source-linked version.",
	}
	correctionBody, err := json.Marshal(correctionRequest)
	if err != nil {
		t.Fatalf("marshal exact synthetic correction: %v", err)
	}
	corrected := secondCall(
		http.MethodPost,
		"/api/v1/continuity/items/"+savedItem.ID+"/correction",
		afterFirstRestart.Header().Get("ETag"),
		string(correctionBody),
	)
	var correction continuityCorrectionResponse
	wantCorrectedProvenance := *input.Provenance
	wantCorrectedProvenance.ReviewState = "owner_corrected"
	if corrected.Code != http.StatusOK || corrected.Header().Get("ETag") == afterFirstRestart.Header().Get("ETag") ||
		json.Unmarshal(corrected.Body.Bytes(), &correction) != nil || correction.ItemID != savedItem.ID || correction.Revision != 2 ||
		correction.Current.Number != 2 || correction.Current.Title != correctionRequest.Title || correction.Current.Body != correctionRequest.Body ||
		correction.Current.Provenance == nil || *correction.Current.Provenance != wantCorrectedProvenance ||
		correction.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		correction.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || correction.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("composed correction = %d ETag %q body %s; want exact version 2 with owner-corrected citation and unqualified labels", corrected.Code, corrected.Header().Get("ETag"), corrected.Body.String())
	}
	if strings.Contains(corrected.Body.String(), "Synthetic source record:") || strings.Contains(corrected.Body.String(), "Synthetic message body:") {
		t.Fatalf("correction response exposed source/message bytes: %s", corrected.Body.String())
	}

	secondService.Close()
	if err := secondStore.Close(); err != nil {
		t.Fatalf("close corrected synthetic store: %v", err)
	}
	if err := secondConnector.Close(); err != nil {
		t.Fatalf("close corrected SQLCipher connector: %v", err)
	}

	thirdKey := bytes.Repeat([]byte{0x64}, sqlcipher.RequiredKeyBytes)
	defer clear(thirdKey)
	thirdStore, thirdConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, thirdKey, true)
	assertAPIPassportCandidateStatus(t, ctx, thirdStore)
	thirdRepository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(thirdStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(third) error = %v", err)
	}
	thirdService := newSyntheticPassportCompositionService(t, thirdRepository, continuityLifecycleTestAuthorizer{})
	defer func() {
		thirdService.Close()
		if err := thirdStore.Close(); err != nil {
			t.Errorf("close final synthetic store: %v", err)
		}
		if err := thirdConnector.Close(); err != nil {
			t.Errorf("close final SQLCipher connector: %v", err)
		}
	}()
	var thirdRequests []string
	thirdReadback := passportServiceCompositionRequest(thirdService, http.MethodGet, "/api/v1/continuity/items", "", "", &thirdRequests)
	var finalSnapshot continuityItemsResponse
	if thirdReadback.Code != http.StatusOK || thirdReadback.Header().Get("ETag") != corrected.Header().Get("ETag") ||
		json.Unmarshal(thirdReadback.Body.Bytes(), &finalSnapshot) != nil || len(finalSnapshot.Items) != 1 ||
		finalSnapshot.Items[0].ID != savedItem.ID || len(finalSnapshot.Items[0].Versions) != 2 {
		t.Fatalf("second-restart composed readback = %d ETag %q body %s; want both exact source-linked versions", thirdReadback.Code, thirdReadback.Header().Get("ETag"), thirdReadback.Body.String())
	}
	versions := finalSnapshot.Items[0].Versions
	if versions[0].Number != 1 || versions[0].Title != input.Title || versions[0].Body != input.Body ||
		versions[0].Provenance == nil || *versions[0].Provenance != *input.Provenance ||
		versions[1].Number != 2 || versions[1].Title != correctionRequest.Title || versions[1].Body != correctionRequest.Body ||
		versions[1].Provenance == nil || *versions[1].Provenance != wantCorrectedProvenance ||
		finalSnapshot.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		finalSnapshot.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || finalSnapshot.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("recovered version history = %+v; want exact original and corrected citations with unqualified candidate labels", versions)
	}
	if strings.Contains(thirdReadback.Body.String(), "Synthetic source record:") || strings.Contains(thirdReadback.Body.String(), "Synthetic message body:") {
		t.Fatalf("second-restart readback exposed source/message bytes: %s", thirdReadback.Body.String())
	}
	staleReplay := passportServiceCompositionRequest(
		thirdService,
		http.MethodPost,
		"/api/v1/continuity/items/"+savedItem.ID+"/correction",
		afterFirstRestart.Header().Get("ETag"),
		string(correctionBody),
		&thirdRequests,
	)
	if staleReplay.Code != http.StatusPreconditionFailed || strings.Contains(staleReplay.Body.String(), correctionRequest.Body) ||
		strings.Contains(staleReplay.Body.String(), "Synthetic message body:") {
		t.Fatalf("stale correction replay after second reopen = %d body %s; want content-free 412 using the pre-correction revision", staleReplay.Code, staleReplay.Body.String())
	}
	afterStaleReplayResponse := passportServiceCompositionRequest(
		thirdService, http.MethodGet, "/api/v1/continuity/items", "", "", &thirdRequests,
	)
	var afterStaleReplay continuityItemsResponse
	if afterStaleReplayResponse.Code != http.StatusOK || afterStaleReplayResponse.Header().Get("ETag") != thirdReadback.Header().Get("ETag") ||
		json.Unmarshal(afterStaleReplayResponse.Body.Bytes(), &afterStaleReplay) != nil ||
		len(afterStaleReplay.Items) != 1 || afterStaleReplay.Items[0].ID != savedItem.ID ||
		len(afterStaleReplay.Items[0].Versions) != 2 {
		t.Fatalf("readback after stale correction replay = %d ETag %q body %s; want unchanged ETag and two-version history",
			afterStaleReplayResponse.Code, afterStaleReplayResponse.Header().Get("ETag"), afterStaleReplayResponse.Body.String())
	}
	afterStaleVersions := afterStaleReplay.Items[0].Versions
	if afterStaleVersions[0].Number != 1 || afterStaleVersions[0].Title != input.Title || afterStaleVersions[0].Body != input.Body ||
		afterStaleVersions[0].Provenance == nil || *afterStaleVersions[0].Provenance != *input.Provenance ||
		afterStaleVersions[1].Number != 2 || afterStaleVersions[1].Title != correctionRequest.Title ||
		afterStaleVersions[1].Body != correctionRequest.Body || afterStaleVersions[1].Provenance == nil ||
		*afterStaleVersions[1].Provenance != wantCorrectedProvenance {
		t.Fatalf("version history after stale correction replay = %+v; want unchanged original and corrected source citation", afterStaleVersions)
	}

	countRequest := func(requests []string, target string) int {
		count := 0
		for _, request := range requests {
			if request == target {
				count++
			}
		}
		return count
	}
	if countRequest(firstRequests, "POST /api/v1/continuity/items") != 1 ||
		countRequest(secondRequests, "POST /api/v1/continuity/items/"+savedItem.ID+"/correction") != 1 ||
		len(thirdRequests) != 3 || thirdRequests[0] != "GET /api/v1/continuity/items" ||
		thirdRequests[1] != "POST /api/v1/continuity/items/"+savedItem.ID+"/correction" ||
		thirdRequests[2] != "GET /api/v1/continuity/items" {
		t.Fatalf("save/correction/readback requests = first %v, second %v, third %v; want one save/correction, then one denied stale replay bracketed by read-only GETs", firstRequests, secondRequests, thirdRequests)
	}
}
