//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This API acceptance case uses a synthetic-only SQLCipher adapter and a test
// authorizer. It does not qualify real-data import or physical owner presence.
func TestSyntheticContinuityCorrectionAPIRecoversCitationsAndDeniesStaleReplayPinnedSQLCipher(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-continuity-correction-api.sqlcipher")
	key := bytes.Repeat([]byte{0x6c}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	firstStore, firstConnector := openAPIPassportSQLCipherStore(t, ctx, path, key, false)
	assertAPIPassportCandidateStatus(t, ctx, firstStore)
	firstRepository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(firstStore)
	if err != nil {
		t.Fatal(err)
	}
	firstMux := newSyntheticContinuityOwnerAPIMux(firstRepository, continuityLifecycleTestAuthorizer{})
	initial := continuityAPICall(firstMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var empty continuityItemsResponse
	if initial.Code != http.StatusOK || initial.Header().Get("ETag") == "" ||
		json.Unmarshal(initial.Body.Bytes(), &empty) != nil || len(empty.Items) != 0 ||
		empty.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		empty.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || empty.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("initial synthetic owner API snapshot = %d ETag %q body %s", initial.Code, initial.Header().Get("ETag"), initial.Body.String())
	}

	input := syntheticSourceLinkedContinuityInput(t)
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	saved := continuityAPICall(firstMux, http.MethodPost, "/api/v1/continuity/items", initial.Header().Get("ETag"), string(encoded))
	var savedItem agentcontext.ContinuityItem
	if saved.Code != http.StatusCreated || saved.Header().Get("ETag") == initial.Header().Get("ETag") ||
		json.Unmarshal(saved.Body.Bytes(), &savedItem) != nil || !sameSyntheticContinuityInput(savedItem, input) {
		t.Fatalf("source-cited owner API save = %d ETag %q body %s", saved.Code, saved.Header().Get("ETag"), saved.Body.String())
	}
	firstVersion := savedItem.Versions[0]
	correctionInput := continuityCorrectionRequest{
		ExpectedVersion: 1, ConfirmExactVersion: true,
		Title: "SYNTHETIC_CORRECTED_PRIVATE_TITLE",
		Body:  "SYNTHETIC_CORRECTED_PRIVATE_BODY: exact owner-reviewed correction.",
	}
	correctionBody, err := json.Marshal(correctionInput)
	if err != nil {
		t.Fatal(err)
	}
	correctionPath := "/api/v1/continuity/items/" + savedItem.ID + "/correction"
	corrected := continuityAPICall(firstMux, http.MethodPost, correctionPath, saved.Header().Get("ETag"), string(correctionBody))
	var correction continuityCorrectionResponse
	wantCorrectedCitation := *input.Provenance
	wantCorrectedCitation.ReviewState = "owner_corrected"
	if corrected.Code != http.StatusOK || corrected.Header().Get("ETag") == saved.Header().Get("ETag") ||
		json.Unmarshal(corrected.Body.Bytes(), &correction) != nil || correction.ItemID != savedItem.ID ||
		correction.Revision != 2 || correction.Current.Number != 2 ||
		correction.Current.Title != correctionInput.Title || correction.Current.Body != correctionInput.Body ||
		correction.Current.Provenance == nil || *correction.Current.Provenance != wantCorrectedCitation ||
		correction.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("exact source-cited correction = %d ETag %q body %s", corrected.Code, corrected.Header().Get("ETag"), corrected.Body.String())
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatal(err)
	}

	reopenKey := bytes.Repeat([]byte{0x6c}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, path, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	reopenedRepository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	reopenedMux := newSyntheticContinuityOwnerAPIMux(reopenedRepository, continuityLifecycleTestAuthorizer{})
	readback := continuityAPICall(reopenedMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var recovered continuityItemsResponse
	if readback.Code != http.StatusOK || readback.Header().Get("ETag") != corrected.Header().Get("ETag") ||
		json.Unmarshal(readback.Body.Bytes(), &recovered) != nil || len(recovered.Items) != 1 ||
		recovered.Items[0].ID != savedItem.ID || len(recovered.Items[0].Versions) != 2 ||
		recovered.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		recovered.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || recovered.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("two-version owner API recovery = %d ETag %q body %s", readback.Code, readback.Header().Get("ETag"), readback.Body.String())
	}
	versions := recovered.Items[0].Versions
	if !reflect.DeepEqual(versions[0], firstVersion) || !reflect.DeepEqual(versions[1], correction.Current) ||
		versions[0].Provenance == nil || *versions[0].Provenance != *input.Provenance ||
		versions[1].Provenance == nil || *versions[1].Provenance != wantCorrectedCitation {
		t.Fatalf("immutable cited versions after reopen = %+v", versions)
	}
	for _, response := range []string{saved.Body.String(), corrected.Body.String(), readback.Body.String()} {
		if strings.Contains(response, "Synthetic source record:") || strings.Contains(response, "Synthetic message body:") {
			t.Fatalf("source bytes escaped the citation-only API contract: %s", response)
		}
	}
	deniedMux := newSyntheticContinuityOwnerAPIMux(reopenedRepository, syntheticContinuityDenyAuthorizer{})
	deniedRead := continuityAPICall(deniedMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	deniedCorrection := continuityAPICall(deniedMux, http.MethodPost, correctionPath, readback.Header().Get("ETag"), string(correctionBody))
	for _, denied := range []struct {
		name       string
		code       int
		etag, body string
	}{
		{name: "reopened read", code: deniedRead.Code, etag: deniedRead.Header().Get("ETag"), body: deniedRead.Body.String()},
		{name: "reopened correction", code: deniedCorrection.Code, etag: deniedCorrection.Header().Get("ETag"), body: deniedCorrection.Body.String()},
	} {
		if denied.code != http.StatusConflict || denied.etag != "" ||
			strings.Contains(denied.body, input.Body) || strings.Contains(denied.body, correctionInput.Body) ||
			strings.Contains(denied.body, input.Provenance.SourceRef) {
			t.Fatalf("denied owner %s = %d ETag %q body %s; want content-free refusal", denied.name, denied.code, denied.etag, denied.body)
		}
	}

	staleETag := continuityAPICall(reopenedMux, http.MethodPost, correctionPath, saved.Header().Get("ETag"), string(correctionBody))
	if staleETag.Code != http.StatusPreconditionFailed || staleETag.Header().Get("ETag") != "" ||
		strings.Contains(staleETag.Body.String(), input.Body) || strings.Contains(staleETag.Body.String(), correctionInput.Body) {
		t.Fatalf("stale pre-correction ETag replay = %d body %s; want content-free 412", staleETag.Code, staleETag.Body.String())
	}
	staleVersion := continuityAPICall(reopenedMux, http.MethodPost, correctionPath, readback.Header().Get("ETag"), string(correctionBody))
	if staleVersion.Code != http.StatusPreconditionFailed || staleVersion.Header().Get("ETag") != "" {
		t.Fatalf("stale prior item-version correction = %d body %s; want 412", staleVersion.Code, staleVersion.Body.String())
	}
	final := continuityAPICall(reopenedMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var unchanged continuityItemsResponse
	if final.Code != http.StatusOK || final.Header().Get("ETag") != readback.Header().Get("ETag") ||
		json.Unmarshal(final.Body.Bytes(), &unchanged) != nil || !reflect.DeepEqual(unchanged, recovered) {
		t.Fatalf("revision/history changed after denied stale corrections = %d ETag %q body %s", final.Code, final.Header().Get("ETag"), final.Body.String())
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatal(err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatal(err)
	}
}
