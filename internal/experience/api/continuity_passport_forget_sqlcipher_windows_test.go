//go:build windows && cgo && bhg_sqlcipher && bhg_synthetic_integration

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

// This test uses synthetic content and a test-only owner authorizer. It proves
// candidate-store readback behavior, not physical owner verification or secure
// erasure from copies, media, or process memory.
func TestOwnerGatedSyntheticPassportForgetSurvivesSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-passport-forget.sqlcipher")
	key := bytes.Repeat([]byte{0x67}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	store, connector := openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, store)
	repository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(store)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter() error = %v", err)
	}
	ownerMux := newSyntheticContinuityOwnerAPIMux(repository, continuityLifecycleTestAuthorizer{})
	initial := continuityAPICall(ownerMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	if initial.Code != http.StatusOK || initial.Header().Get("ETag") == "" {
		t.Fatalf("initial owner-gated list = %d ETag %q body %s; want current empty candidate", initial.Code, initial.Header().Get("ETag"), initial.Body.String())
	}

	input := syntheticSourceLinkedContinuityInput(t)
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal synthetic source-linked Passport item: %v", err)
	}
	saved := continuityAPICall(ownerMux, http.MethodPost, "/api/v1/continuity/items", initial.Header().Get("ETag"), string(encoded))
	if saved.Code != http.StatusCreated || saved.Header().Get("ETag") == "" || saved.Header().Get("ETag") == initial.Header().Get("ETag") {
		t.Fatalf("owner-gated synthetic save = %d ETag %q body %s; want a new candidate revision", saved.Code, saved.Header().Get("ETag"), saved.Body.String())
	}
	var savedItem agentcontext.ContinuityItem
	if err := json.Unmarshal(saved.Body.Bytes(), &savedItem); err != nil || !sameSyntheticContinuityInput(savedItem, input) {
		t.Fatalf("saved source-linked item = %+v, decode error %v; want exact synthetic content and citation", savedItem, err)
	}
	if savedItem.Versions[0].Provenance == nil || savedItem.Versions[0].Provenance.SourceRef != input.Provenance.SourceRef ||
		savedItem.Versions[0].Provenance.MessageRef != input.Provenance.MessageRef ||
		savedItem.Versions[0].Provenance.QuoteSHA256 != input.Provenance.QuoteSHA256 {
		t.Fatalf("saved citation = %+v; want exact synthetic source reference and quote digest", savedItem.Versions[0].Provenance)
	}

	siblingInput := syntheticSiblingSourceLinkedContinuityInput(t)
	siblingEncoded, err := json.Marshal(siblingInput)
	if err != nil {
		t.Fatalf("marshal unrelated synthetic Passport sibling: %v", err)
	}
	siblingSaved := continuityAPICall(ownerMux, http.MethodPost, "/api/v1/continuity/items", saved.Header().Get("ETag"), string(siblingEncoded))
	if siblingSaved.Code != http.StatusCreated || siblingSaved.Header().Get("ETag") == "" || siblingSaved.Header().Get("ETag") == saved.Header().Get("ETag") {
		t.Fatalf("save unrelated source-linked sibling = %d ETag %q body %s; want a distinct next candidate revision", siblingSaved.Code, siblingSaved.Header().Get("ETag"), siblingSaved.Body.String())
	}
	var savedSibling agentcontext.ContinuityItem
	if err := json.Unmarshal(siblingSaved.Body.Bytes(), &savedSibling); err != nil || !sameSyntheticContinuityInput(savedSibling, siblingInput) {
		t.Fatalf("saved sibling = %+v, decode error %v; want exact independent synthetic citation", savedSibling, err)
	}

	forgetPath := "/api/v1/continuity/items/" + savedItem.ID + "/forget"
	forgetBody := `{"expected_version":1,"confirm_exact_item":true}`
	deniedMux := newSyntheticContinuityOwnerAPIMux(repository, syntheticContinuityDenyAuthorizer{})
	denied := continuityAPICall(deniedMux, http.MethodPost, forgetPath, siblingSaved.Header().Get("ETag"), forgetBody)
	if denied.Code != http.StatusConflict {
		t.Fatalf("unauthorized forget = %d body %s; want owner-action denial", denied.Code, denied.Body.String())
	}
	for _, privateValue := range []string{input.Title, input.Body, input.Provenance.SourceRef, input.Provenance.QuoteSHA256} {
		if strings.Contains(denied.Body.String(), privateValue) {
			t.Errorf("unauthorized forget disclosed %q: %s", privateValue, denied.Body.String())
		}
	}
	staleVersion := continuityAPICall(ownerMux, http.MethodPost, forgetPath, siblingSaved.Header().Get("ETag"), `{"expected_version":2,"confirm_exact_item":true}`)
	if staleVersion.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale-version forget = %d body %s; want 412", staleVersion.Code, staleVersion.Body.String())
	}
	for _, privateValue := range []string{input.Title, input.Body, input.Provenance.SourceRef, input.Provenance.QuoteSHA256} {
		if strings.Contains(staleVersion.Body.String(), privateValue) {
			t.Errorf("stale-version forget disclosed %q: %s", privateValue, staleVersion.Body.String())
		}
	}
	beforeForget := continuityAPICall(ownerMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var stillPresent continuityItemsResponse
	if beforeForget.Code != http.StatusOK || beforeForget.Header().Get("ETag") != siblingSaved.Header().Get("ETag") ||
		json.Unmarshal(beforeForget.Body.Bytes(), &stillPresent) != nil || len(stillPresent.Items) != 2 {
		t.Fatalf("readback after denied/stale forget = %d ETag %q body %s; want unchanged revision with both exact items", beforeForget.Code, beforeForget.Header().Get("ETag"), beforeForget.Body.String())
	}
	var foundTarget, foundSibling bool
	for _, current := range stillPresent.Items {
		foundTarget = foundTarget || current.ID == savedItem.ID && sameSyntheticContinuityInput(current, input)
		foundSibling = foundSibling || current.ID == savedSibling.ID && sameSyntheticContinuityInput(current, siblingInput)
	}
	if !foundTarget || !foundSibling {
		t.Fatalf("readback after denied/stale forget did not preserve both exact citations: %+v", stillPresent.Items)
	}

	forgotten := continuityAPICall(ownerMux, http.MethodPost, forgetPath, beforeForget.Header().Get("ETag"), forgetBody)
	if forgotten.Code != http.StatusOK || forgotten.Header().Get("ETag") == beforeForget.Header().Get("ETag") {
		t.Fatalf("owner-gated exact-version forget = %d ETag %q body %s; want a new revision", forgotten.Code, forgotten.Header().Get("ETag"), forgotten.Body.String())
	}
	var outcome agentcontext.ContinuityForgetOutcome
	if err := json.Unmarshal(forgotten.Body.Bytes(), &outcome); err != nil || outcome.ItemID != savedItem.ID || !outcome.Removed ||
		!outcome.AbsentFromStore || outcome.Revision != 3 || outcome.RemainingItems != 1 || outcome.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		outcome.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || outcome.Vault != agentcontext.ContinuityVaultUnqualified ||
		outcome.Erasure != agentcontext.ContinuityForgetErasure {
		t.Fatalf("forget outcome = %+v, decode error %v; want candidate-store absence and explicit not-securely-erased status", outcome, err)
	}
	if strings.Contains(forgotten.Body.String(), `"erasure_guarantee":"securely_erased"`) {
		t.Fatalf("forget response claimed physical erasure: %s", forgotten.Body.String())
	}
	for _, privateValue := range []string{input.Title, input.Body, input.Provenance.SourceRef, input.Provenance.MessageRef, input.Provenance.QuoteSHA256} {
		if strings.Contains(forgotten.Body.String(), privateValue) {
			t.Errorf("forget response disclosed %q: %s", privateValue, forgotten.Body.String())
		}
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close post-forget candidate store: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close post-forget SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x67}, sqlcipher.RequiredKeyBytes)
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
	if readback.Code != http.StatusOK || readback.Header().Get("ETag") != forgotten.Header().Get("ETag") ||
		json.Unmarshal(readback.Body.Bytes(), &recovered) != nil || len(recovered.Items) != 1 ||
		recovered.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		recovered.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || recovered.Vault != agentcontext.ContinuityVaultUnqualified ||
		recovered.Items[0].ID != savedSibling.ID || !sameSyntheticContinuityInput(recovered.Items[0], siblingInput) {
		t.Fatalf("owner-gated read after forget close/reopen = %d ETag %q body %s; want only the exact sibling citation at the forget revision", readback.Code, readback.Header().Get("ETag"), readback.Body.String())
	}
	if recovered.Items[0].Versions[0].Provenance == nil || *recovered.Items[0].Versions[0].Provenance != *siblingInput.Provenance {
		t.Fatalf("post-reopen sibling citation = %+v; want exact independent source/message/digest/span/review state", recovered.Items[0].Versions[0].Provenance)
	}
	for _, privateValue := range []string{savedItem.ID, input.Title, input.Body, input.Provenance.SourceRef, input.Provenance.MessageRef, input.Provenance.QuoteSHA256} {
		if strings.Contains(readback.Body.String(), privateValue) {
			t.Errorf("post-reopen readback disclosed forgotten item/citation %q: %s", privateValue, readback.Body.String())
		}
	}
	for _, siblingValue := range []string{siblingInput.Title, siblingInput.Body, siblingInput.Provenance.SourceRef,
		siblingInput.Provenance.MessageRef, siblingInput.Provenance.SourceSHA256, siblingInput.Provenance.MessageSHA256,
		siblingInput.Provenance.QuoteSHA256} {
		if !strings.Contains(readback.Body.String(), siblingValue) {
			t.Errorf("post-reopen sibling readback omitted exact current citation/content value %q: %s", siblingValue, readback.Body.String())
		}
	}
}

func syntheticSiblingSourceLinkedContinuityInput(t *testing.T) agentcontext.ContinuityInput {
	t.Helper()
	sourceBytes := []byte("Synthetic sibling source record: retain only the linked sibling context.")
	messageBytes := []byte("Synthetic sibling message body: preserve this unrelated context item.")
	quote := []byte("preserve this unrelated context")
	start := bytes.Index(messageBytes, quote)
	if start < 0 {
		t.Fatal("synthetic sibling quote was not found in the synthetic message")
	}
	return agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "SYNTHETIC_SIBLING_TITLE",
			Body:  "SYNTHETIC_SIBLING_BODY: preserve this independent item.",
			Provenance: &agentcontext.ContinuityProvenance{
				SourceID: "synth-source-sibling-002", SourceKind: "synthetic", SourceRef: "synth-source-ref-sibling-002", MessageRef: "synth-message-ref-sibling-002",
				SourceSHA256: syntheticContinuityDigest(sourceBytes), MessageSHA256: syntheticContinuityDigest(messageBytes),
				StartByte: start, EndByte: start + len(quote), QuoteSHA256: syntheticContinuityDigest(quote),
				CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
			},
		},
	}
}
