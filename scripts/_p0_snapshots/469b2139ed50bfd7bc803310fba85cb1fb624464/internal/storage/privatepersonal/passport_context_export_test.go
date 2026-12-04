package privatepersonal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestPassportContextExportRoundTripsProvenanceAndPermissionMetadata(t *testing.T) {
	snapshot := syntheticPassportSnapshot()
	encoded, err := EncodePassportContextExport(snapshot)
	if err != nil {
		t.Fatalf("EncodePassportContextExport(synthetic): %v", err)
	}
	if bytes.Contains(encoded, []byte("synthetic-provider-token-canary")) ||
		bytes.Contains(encoded, []byte("synthetic-device-credential-canary")) ||
		bytes.Contains(encoded, []byte("synthetic-authority-grant-canary")) {
		t.Fatalf("export unexpectedly contains a forbidden secret canary: %s", encoded)
	}

	var envelope PassportContextExport
	if err := json.Unmarshal(encoded, &envelope); err != nil {
		t.Fatalf("json.Unmarshal(inspectable export): %v", err)
	}
	if envelope.Format != PassportContextExportFormat || envelope.Version != PassportContextExportVersion || envelope.Purpose != PassportContextExportPurpose ||
		envelope.Trust != PassportContextExportTrust || envelope.Authority != passportContextExportAuthority ||
		envelope.PermissionMetadata != passportContextPermissionMetadata ||
		!sameStrings(envelope.ExcludedFields, passportContextExcludedFields) || !hasPassportContextExclusion(envelope.ExcludedFields, "adult_compartment_binding") {
		t.Fatalf("export trust/permission/exclusion metadata = %+v, %+v, %v", envelope, envelope.PermissionMetadata, envelope.ExcludedFields)
	}

	decoded, err := DecodePassportContextExport(encoded)
	if err != nil {
		t.Fatalf("DecodePassportContextExport(synthetic): %v", err)
	}
	if decoded.Purpose != PassportContextExportPurpose || decoded.ContentSHA256 != envelope.ContentSHA256 ||
		decoded.Trust != PassportContextExportTrust || decoded.Authority != passportContextExportAuthority ||
		decoded.PermissionMetadata != passportContextPermissionMetadata || !reflect.DeepEqual(decoded.Snapshot, snapshot) {
		t.Fatalf("decoded untrusted import = %+v, want exact snapshot and fixed non-authoritative metadata", decoded)
	}

	// Decoding returns a detached value that callers cannot use to mutate the
	// source snapshot passed to Encode.
	decoded.Snapshot.Items[0].Versions[0].Provenance.SourceID = "mutated-import-copy"
	if snapshot.Items[0].Versions[0].Provenance.SourceID != "source-synthetic-1" {
		t.Fatal("decoded import aliases the caller's source snapshot")
	}
}

func TestPassportContextCapsuleRoundTripPreservesSelectionAndReportsLogicalDeletion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "capsule-round-trip.db")))
	repository, err := NewSyntheticContinuityRepositoryAdapter(store)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter() error = %v", err)
	}
	status, err := store.Status(ctx)
	if err != nil || status.RealDataImportAllowed {
		t.Fatalf("synthetic store status = %+v, error %v; want real-data import disabled", status, err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil || initial.StoreID == "" || initial.Revision != 0 {
		t.Fatalf("initial Passport snapshot = %+v, error %v; want an identified empty synthetic store", initial, err)
	}

	selectedInput := syntheticPassportInput(t)
	// Export validation preserves Gmail provenance fields but does not permit
	// a separate synthetic source kind; these identifiers and bytes remain
	// fixed synthetic fixtures with no provider contact.
	selectedInput.Provenance.SourceKind = "gmail"
	selectedItem, revision, err := repository.Create(ctx, initial.StoreID, initial.Revision, selectedInput)
	if err != nil || revision != 1 || len(selectedItem.Versions) != 1 || selectedItem.Versions[0].Provenance == nil {
		t.Fatalf("Create(selected synthetic item) = item=%+v revision=%d error=%v; want revision 1", selectedItem, revision, err)
	}
	unselectedInput := syntheticPassportInput(t)
	unselectedInput.Title = "Unselected synthetic item"
	unselectedInput.Provenance.SourceID = "synth-passport-source-002"
	unselectedInput.Provenance.SourceRef = "synth-passport-ref-002"
	unselectedItem, revision, err := repository.Create(ctx, initial.StoreID, revision, unselectedInput)
	if err != nil || revision != 2 {
		t.Fatalf("Create(unselected synthetic item) = item=%+v revision=%d error=%v; want revision 2", unselectedItem, revision, err)
	}

	current, err := repository.Snapshot(ctx)
	if err != nil || current.StoreID != initial.StoreID || current.Revision != revision || len(current.Items) != 2 {
		t.Fatalf("current Passport snapshot = %+v, error %v; want exact store revision and both fixture items", current, err)
	}
	// The current Passport snapshot exposes store/revision/item scope only. It
	// has no F22 adult-compartment identity to carry or infer in this capsule.
	selected := Snapshot{StoreID: current.StoreID, Revision: current.Revision, Items: []agentcontext.ContinuityItem{selectedItem}}
	encoded, err := EncodePassportContextExport(selected)
	if err != nil {
		t.Fatalf("EncodePassportContextExport(exact synthetic selection): %v", err)
	}
	decoded, err := DecodePassportContextExport(encoded)
	if err != nil {
		t.Fatalf("DecodePassportContextExport(exact synthetic selection): %v", err)
	}
	if decoded.Snapshot.StoreID != selected.StoreID || decoded.Snapshot.Revision != selected.Revision || len(decoded.Snapshot.Items) != 1 ||
		decoded.Snapshot.Items[0].ID != selectedItem.ID || decoded.Snapshot.Items[0].Kind != selectedItem.Kind ||
		!reflect.DeepEqual(decoded.Snapshot.Items[0].Versions, selectedItem.Versions) {
		t.Fatalf("decoded capsule snapshot = %+v; want the exact selected store/revision/item and provenance", decoded.Snapshot)
	}
	wantProvenance := *selectedItem.Versions[0].Provenance
	if got := decoded.Snapshot.Items[0].Versions[0].Provenance; got == nil || *got != wantProvenance {
		t.Fatalf("round-trip source provenance = %+v, want exact %+v", got, wantProvenance)
	}
	if decoded.PermissionMetadata.FreshOwnerAuthorizationRequiredOnImport != true || decoded.Trust != PassportContextExportTrust || decoded.Authority != "none" {
		t.Fatalf("decoded capsule trust/permission metadata = %+v/%q/%q; want untrusted import requiring fresh owner authorization", decoded.PermissionMetadata, decoded.Trust, decoded.Authority)
	}

	tamperedBytes := bytes.Replace(encoded, []byte(selectedItem.Versions[0].Body), []byte(selectedItem.Versions[0].Body+" changed"), 1)
	if bytes.Equal(tamperedBytes, encoded) {
		t.Fatal("test setup did not find the selected synthetic body to tamper")
	}
	if _, err := DecodePassportContextExport(tamperedBytes); !errors.Is(err, ErrPassportContextExportContentChanged) {
		t.Fatalf("DecodePassportContextExport(tampered bytes) error = %v; want ErrPassportContextExportContentChanged", err)
	}
	var changedDigest PassportContextExport
	if err := json.Unmarshal(encoded, &changedDigest); err != nil {
		t.Fatalf("json.Unmarshal(capsule for digest tamper): %v", err)
	}
	changedDigest.ContentSHA256 = strings.Repeat("0", 64)
	if changedDigest.ContentSHA256 == decoded.ContentSHA256 {
		changedDigest.ContentSHA256 = strings.Repeat("1", 64)
	}
	changedDigestBytes, err := json.Marshal(changedDigest)
	if err != nil {
		t.Fatalf("json.Marshal(capsule with tampered digest): %v", err)
	}
	if _, err := DecodePassportContextExport(changedDigestBytes); !errors.Is(err, ErrPassportContextExportContentChanged) {
		t.Fatalf("DecodePassportContextExport(tampered digest) error = %v; want ErrPassportContextExportContentChanged", err)
	}
	unchanged, err := repository.Snapshot(ctx)
	if err != nil || unchanged.Revision != current.Revision || len(unchanged.Items) != 2 {
		t.Fatalf("Snapshot(after read-only capsule preview) = %+v, error %v; want no import mutation", unchanged, err)
	}

	forgotten, err := repository.Forget(ctx, current.StoreID, current.Revision, selectedItem.ID, 1, true)
	if err != nil || !forgotten.Removed || !forgotten.AbsentFromStore || forgotten.RemainingItems != 1 ||
		forgotten.Vault != agentcontext.ContinuityVaultUnqualified || forgotten.Erasure != agentcontext.ContinuityForgetErasure {
		t.Fatalf("Forget(exact selected item) = %+v, error %v; want logical absence only with vault and erasure unqualified", forgotten, err)
	}
	afterForget, err := repository.Snapshot(ctx)
	if err != nil || afterForget.StoreID != current.StoreID || afterForget.Revision != forgotten.Revision || len(afterForget.Items) != 1 || afterForget.Items[0].ID != unselectedItem.ID {
		t.Fatalf("Snapshot(after requested deletion) = %+v, error %v; want only the unselected synthetic item retained", afterForget, err)
	}
	if len(decoded.Snapshot.Items) != 1 || decoded.Snapshot.Items[0].ID != selectedItem.ID {
		t.Fatalf("previously exported capsule after store deletion = %+v; want the independent plaintext copy to remain visible", decoded.Snapshot)
	}
}

func TestPassportContextExportRejectsUnsupportedVersion(t *testing.T) {
	encoded, err := EncodePassportContextExport(syntheticPassportSnapshot())
	if err != nil {
		t.Fatalf("EncodePassportContextExport(synthetic): %v", err)
	}
	var envelope map[string]any
	if err := json.Unmarshal(encoded, &envelope); err != nil {
		t.Fatalf("json.Unmarshal(export): %v", err)
	}
	envelope["version"] = float64(PassportContextExportVersion + 1)
	unsupported, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("json.Marshal(unsupported version): %v", err)
	}
	if _, err := DecodePassportContextExport(unsupported); !errors.Is(err, ErrPassportContextExportUnsupportedVersion) {
		t.Fatalf("DecodePassportContextExport(unsupported version) error = %v, want ErrPassportContextExportUnsupportedVersion", err)
	}
}

func TestPassportContextExportAcceptsLegacyV1ButNeverInfersCompartmentBinding(t *testing.T) {
	encoded, err := EncodePassportContextExport(syntheticPassportSnapshot())
	if err != nil {
		t.Fatalf("EncodePassportContextExport(synthetic): %v", err)
	}
	var envelope PassportContextExport
	if err := json.Unmarshal(encoded, &envelope); err != nil {
		t.Fatalf("json.Unmarshal(current capsule): %v", err)
	}
	envelope.Version = PassportContextLegacyVersion
	envelope.ExcludedFields = append([]string(nil), passportContextLegacyExcludedFields...)
	legacyContent := passportContextExportContent{
		Format: envelope.Format, Version: envelope.Version, Purpose: envelope.Purpose, Trust: envelope.Trust, Authority: envelope.Authority,
		PermissionMetadata: envelope.PermissionMetadata,
		ExcludedFields:     append([]string(nil), envelope.ExcludedFields...),
		Snapshot:           cloneSnapshot(envelope.Snapshot),
	}
	canonical, err := json.Marshal(legacyContent)
	if err != nil {
		t.Fatalf("json.Marshal(legacy canonical content): %v", err)
	}
	digest := sha256.Sum256(canonical)
	envelope.ContentSHA256 = hex.EncodeToString(digest[:])
	legacy, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("json.Marshal(legacy v1 capsule): %v", err)
	}

	decoded, err := DecodePassportContextExport(legacy)
	if err != nil {
		t.Fatalf("DecodePassportContextExport(legacy v1): %v", err)
	}
	if decoded.Version != PassportContextLegacyVersion || !sameStrings(decoded.ExcludedFields, passportContextLegacyExcludedFields) ||
		hasPassportContextExclusion(decoded.ExcludedFields, "adult_compartment_binding") {
		t.Fatalf("decoded legacy exclusion declaration = version %d / %v; want original v1 list without inferred compartment binding", decoded.Version, decoded.ExcludedFields)
	}
}

func TestPassportContextExportV2RequiresCompartmentBindingExclusion(t *testing.T) {
	encoded, err := EncodePassportContextExport(syntheticPassportSnapshot())
	if err != nil {
		t.Fatalf("EncodePassportContextExport(synthetic): %v", err)
	}
	var envelope PassportContextExport
	if err := json.Unmarshal(encoded, &envelope); err != nil {
		t.Fatalf("json.Unmarshal(v2 capsule): %v", err)
	}
	envelope.ExcludedFields = append([]string(nil), passportContextLegacyExcludedFields...)
	content := passportContextExportContent{
		Format: envelope.Format, Version: envelope.Version, Purpose: envelope.Purpose, Trust: envelope.Trust, Authority: envelope.Authority,
		PermissionMetadata: envelope.PermissionMetadata,
		ExcludedFields:     append([]string(nil), envelope.ExcludedFields...),
		Snapshot:           cloneSnapshot(envelope.Snapshot),
	}
	canonical, err := json.Marshal(content)
	if err != nil {
		t.Fatalf("json.Marshal(v2 missing-scope canonical content): %v", err)
	}
	digest := sha256.Sum256(canonical)
	envelope.ContentSHA256 = hex.EncodeToString(digest[:])
	missingScope, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("json.Marshal(v2 missing-scope capsule): %v", err)
	}
	if _, err := DecodePassportContextExport(missingScope); !errors.Is(err, ErrPassportContextExportInvalid) {
		t.Fatalf("DecodePassportContextExport(v2 without compartment exclusion) error = %v, want ErrPassportContextExportInvalid", err)
	}
}

func TestPassportContextExportRejectsMalformedTamperedAndForbiddenFields(t *testing.T) {
	if _, err := DecodePassportContextExport([]byte("{")); !errors.Is(err, ErrPassportContextExportInvalid) {
		t.Fatalf("DecodePassportContextExport(malformed) error = %v, want ErrPassportContextExportInvalid", err)
	}

	encoded, err := EncodePassportContextExport(syntheticPassportSnapshot())
	if err != nil {
		t.Fatalf("EncodePassportContextExport(synthetic): %v", err)
	}
	tampered := bytes.Replace(encoded, []byte("Reviewed synthetic preference."), []byte("Reviewed synthetic preference!"), 1)
	if bytes.Equal(tampered, encoded) {
		t.Fatal("test setup did not find synthetic body to tamper")
	}
	if _, err := DecodePassportContextExport(tampered); !errors.Is(err, ErrPassportContextExportContentChanged) {
		t.Fatalf("DecodePassportContextExport(tampered content) error = %v, want ErrPassportContextExportContentChanged", err)
	}

	for _, field := range []string{
		`"credential_secrets":["synthetic-credential-canary"]`,
		`"device_credentials":["synthetic-device-credential-canary"]`,
		`"provider_tokens":["synthetic-provider-token-canary"]`,
		`"active_authority_grants":["synthetic-authority-grant-canary"]`,
		`"adult_compartment_binding":"adult-synthetic-owner"`,
	} {
		injected := bytes.Replace(encoded, []byte(`"format"`), []byte(field+`,"format"`), 1)
		if bytes.Equal(injected, encoded) {
			t.Fatalf("test setup failed to inject forbidden field %s", field)
		}
		if _, err := DecodePassportContextExport(injected); !errors.Is(err, ErrPassportContextExportInvalid) {
			t.Errorf("DecodePassportContextExport(with %s) error = %v, want ErrPassportContextExportInvalid", field, err)
		}
	}

	// Unknown fields are rejected at nested trust boundaries as well.
	var envelope map[string]any
	if err := json.Unmarshal(encoded, &envelope); err != nil {
		t.Fatalf("json.Unmarshal(export): %v", err)
	}
	snapshot := envelope["snapshot"].(map[string]any)
	items := snapshot["items"].([]any)
	items[0].(map[string]any)["provider_token"] = "synthetic-nested-provider-token-canary"
	nested, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("json.Marshal(nested forbidden field): %v", err)
	}
	if _, err := DecodePassportContextExport(nested); !errors.Is(err, ErrPassportContextExportInvalid) {
		t.Fatalf("DecodePassportContextExport(with nested provider token) error = %v, want ErrPassportContextExportInvalid", err)
	}
}

func TestPassportContextExportRejectsModifiedTrustOrPermissionMetadata(t *testing.T) {
	encoded, err := EncodePassportContextExport(syntheticPassportSnapshot())
	if err != nil {
		t.Fatalf("EncodePassportContextExport(synthetic): %v", err)
	}
	for name, replace := range map[string]func(*PassportContextExport){
		"purpose":   func(envelope *PassportContextExport) { envelope.Purpose = "provider_dispatch" },
		"trust":     func(envelope *PassportContextExport) { envelope.Trust = "trusted" },
		"authority": func(envelope *PassportContextExport) { envelope.Authority = "owner_approved" },
		"permission metadata": func(envelope *PassportContextExport) {
			envelope.PermissionMetadata.ActiveAuthorityGrantsIncluded = true
		},
	} {
		t.Run(name, func(t *testing.T) {
			var envelope PassportContextExport
			if err := json.Unmarshal(encoded, &envelope); err != nil {
				t.Fatalf("json.Unmarshal(export): %v", err)
			}
			replace(&envelope)
			changed, err := json.Marshal(envelope)
			if err != nil {
				t.Fatalf("json.Marshal(changed metadata): %v", err)
			}
			if _, err := DecodePassportContextExport(changed); !errors.Is(err, ErrPassportContextExportInvalid) {
				t.Fatalf("DecodePassportContextExport(changed metadata) error = %v, want ErrPassportContextExportInvalid", err)
			}
		})
	}
}

func syntheticPassportSnapshot() Snapshot {
	return Snapshot{
		StoreID:  "pp-0123456789abcdef0123456789abcdef",
		Revision: 7,
		Items: []agentcontext.ContinuityItem{{
			ID:   "ctx-0123456789abcdef0123456789abcdef",
			Kind: "note",
			Versions: []agentcontext.ContinuityVersion{{
				Number: 1, Title: "Synthetic preference", Body: "Reviewed synthetic preference.", Topic: "synthetic",
				SavedAt: time.Date(2026, time.November, 3, 12, 0, 0, 0, time.UTC),
				Provenance: &agentcontext.ContinuityProvenance{
					SourceID: "source-synthetic-1", SourceKind: "gmail", SourceRef: "gsrc_synthetic_1",
					MessageRef: "gmsg_synthetic_1", SourceSHA256: strings.Repeat("a", 64),
					MessageSHA256: strings.Repeat("b", 64), StartByte: 0, EndByte: len("pref"),
					QuoteSHA256: strings.Repeat("c", 64), CaptureMode: "model_reviewed", ReviewState: "owner_corrected",
				},
			}},
		}},
	}
}

func hasPassportContextExclusion(fields []string, expected string) bool {
	for _, field := range fields {
		if field == expected {
			return true
		}
	}
	return false
}
