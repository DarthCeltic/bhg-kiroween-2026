package privatepersonal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	PassportContextExportFormat    = "bhg.passport.context"
	PassportContextExportVersion   = 2
	PassportContextLegacyVersion   = 1
	PassportContextExportPurpose   = "personal_context_portability"
	PassportContextExportTrust     = "untrusted_non_authoritative"
	passportContextExportAuthority = "none"
	MaxPassportContextExportBytes  = 16 << 20
)

var (
	ErrPassportContextExportInvalid            = errors.New("passport context export is malformed or violates its contract")
	ErrPassportContextExportUnsupportedVersion = errors.New("passport context export version is unsupported")
	ErrPassportContextExportContentChanged     = errors.New("passport context export content digest does not match")
)

// PassportContextPermissionMetadata describes what travels with a context
// export. Continuity capture/review labels are preserved in each version's
// provenance. Snapshot has no credential, token, grant, or provider-account
// permission fields. Free-form note text is preserved verbatim and is not
// scanned for secret-looking strings; callers must not store credentials in
// Continuity text.
type PassportContextPermissionMetadata struct {
	CaptureModeAndReviewStatePreserved      bool `json:"capture_mode_and_review_state_preserved"`
	ProviderAccountPermissionStateIncluded  bool `json:"provider_account_permission_state_included"`
	CredentialSecretsIncluded               bool `json:"credential_secrets_included"`
	DeviceCredentialsIncluded               bool `json:"device_credentials_included"`
	ProviderTokensIncluded                  bool `json:"provider_tokens_included"`
	ActiveAuthorityGrantsIncluded           bool `json:"active_authority_grants_included"`
	FreshOwnerAuthorizationRequiredOnImport bool `json:"fresh_owner_authorization_required_on_import"`
}

// PassportContextExport is an inspectable JSON envelope for a privatepersonal
// Snapshot. Its exclusion list states that adult-compartment identity is not
// part of this contract. ContentSHA256 detects accidental edits to the
// canonical content; it is not a signature, authenticity proof, permission,
// or import approval.
type PassportContextExport struct {
	Format             string                            `json:"format"`
	Version            int                               `json:"version"`
	Purpose            string                            `json:"purpose"`
	Trust              string                            `json:"trust"`
	Authority          string                            `json:"authority"`
	PermissionMetadata PassportContextPermissionMetadata `json:"permission_metadata"`
	ExcludedFields     []string                          `json:"excluded_fields"`
	Snapshot           Snapshot                          `json:"snapshot"`
	ContentSHA256      string                            `json:"content_sha256"`
}

// UntrustedPassportContextImport is a decoded packet, not an adopted Store
// snapshot. It carries no operation or authorization interface; a future
// importer must obtain fresh owner authorization before creating new records.
type UntrustedPassportContextImport struct {
	Format             string                            `json:"format"`
	Version            int                               `json:"version"`
	Purpose            string                            `json:"purpose"`
	Trust              string                            `json:"trust"`
	Authority          string                            `json:"authority"`
	PermissionMetadata PassportContextPermissionMetadata `json:"permission_metadata"`
	ExcludedFields     []string                          `json:"excluded_fields"`
	Snapshot           Snapshot                          `json:"snapshot"`
	ContentSHA256      string                            `json:"content_sha256"`
}

type passportContextExportContent struct {
	Format             string                            `json:"format"`
	Version            int                               `json:"version"`
	Purpose            string                            `json:"purpose"`
	Trust              string                            `json:"trust"`
	Authority          string                            `json:"authority"`
	PermissionMetadata PassportContextPermissionMetadata `json:"permission_metadata"`
	ExcludedFields     []string                          `json:"excluded_fields"`
	Snapshot           Snapshot                          `json:"snapshot"`
}

var passportContextExcludedFields = []string{
	"credential_secrets",
	"device_credentials",
	"provider_tokens",
	"active_authority_grants",
	"adult_compartment_binding",
}

// passportContextLegacyExcludedFields is the original v1 list. It remains
// readable so existing capsules can be inspected, but absence of the newer
// adult_compartment_binding exclusion is never treated as a bound scope.
var passportContextLegacyExcludedFields = []string{
	"credential_secrets",
	"device_credentials",
	"provider_tokens",
	"active_authority_grants",
}

var passportContextPermissionMetadata = PassportContextPermissionMetadata{
	CaptureModeAndReviewStatePreserved:      true,
	ProviderAccountPermissionStateIncluded:  false,
	CredentialSecretsIncluded:               false,
	DeviceCredentialsIncluded:               false,
	ProviderTokensIncluded:                  false,
	ActiveAuthorityGrantsIncluded:           false,
	FreshOwnerAuthorizationRequiredOnImport: true,
}

// EncodePassportContextExport creates a versioned, inspectable packet from a
// persisted Continuity snapshot. It does not bind items to an adult
// compartment, read credential, Gmail account permission, grant, or provider
// token state, and it does not create a backup. Free-form Continuity text is
// copied as entered; callers must not place secrets in those fields.
func EncodePassportContextExport(snapshot Snapshot) ([]byte, error) {
	if err := validatePassportContextSnapshot(snapshot); err != nil {
		return nil, err
	}
	content := passportContextExportContent{
		Format: PassportContextExportFormat, Version: PassportContextExportVersion, Purpose: PassportContextExportPurpose,
		Trust: PassportContextExportTrust, Authority: passportContextExportAuthority,
		PermissionMetadata: passportContextPermissionMetadata,
		ExcludedFields:     append([]string(nil), passportContextExcludedFields...),
		Snapshot:           cloneSnapshot(snapshot),
	}
	canonical, err := json.Marshal(content)
	if err != nil {
		return nil, fmt.Errorf("%w: encode canonical content: %v", ErrPassportContextExportInvalid, err)
	}
	digest := sha256.Sum256(canonical)
	envelope := PassportContextExport{
		Format: content.Format, Version: content.Version, Purpose: content.Purpose, Trust: content.Trust, Authority: content.Authority,
		PermissionMetadata: content.PermissionMetadata, ExcludedFields: content.ExcludedFields,
		Snapshot: content.Snapshot, ContentSHA256: hex.EncodeToString(digest[:]),
	}
	encoded, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("%w: encode envelope: %v", ErrPassportContextExportInvalid, err)
	}
	encoded = append(encoded, '\n')
	if len(encoded) > MaxPassportContextExportBytes {
		return nil, fmt.Errorf("%w: encoded packet exceeds %d bytes", ErrPassportContextExportInvalid, MaxPassportContextExportBytes)
	}
	return encoded, nil
}

// SyntheticPassportContextExport creates a fixed sample packet for exercising
// the product export-to-inspection path. It contains no user or provider data.
func SyntheticPassportContextExport() ([]byte, error) {
	source := []byte("SYNTHETIC SOURCE\nA sample context capsule demonstrates format and provenance only.\n")
	quote := "A sample context capsule demonstrates format and provenance only."
	sourceDigest := sha256.Sum256(source)
	quoteDigest := sha256.Sum256([]byte(quote))
	snapshot := Snapshot{
		StoreID:  "pp-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Revision: 1,
		Items: []agentcontext.ContinuityItem{{
			ID: "ctx-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Kind: "note",
			Versions: []agentcontext.ContinuityVersion{{
				Number: 1, Title: "Synthetic portable context sample", Body: quote, Topic: "synthetic-demo",
				SavedAt: time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC),
				Provenance: &agentcontext.ContinuityProvenance{
					SourceID: "src-passport-capsule-synthetic-001", SourceSHA256: hex.EncodeToString(sourceDigest[:]),
					StartByte: 0, EndByte: len([]byte(quote)), QuoteSHA256: hex.EncodeToString(quoteDigest[:]),
					CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
				},
			}},
		}},
	}
	return EncodePassportContextExport(snapshot)
}

// DecodePassportContextExport validates a bounded JSON packet and returns an
// explicitly untrusted, non-authoritative copy. The decoder rejects unknown
// fields—including injected credential/token/grant fields—duplicate keys,
// trailing values, unsupported versions, invalid snapshots, and digest drift.
func DecodePassportContextExport(encoded []byte) (UntrustedPassportContextImport, error) {
	if len(encoded) == 0 || len(encoded) > MaxPassportContextExportBytes {
		return UntrustedPassportContextImport{}, fmt.Errorf("%w: packet size is invalid", ErrPassportContextExportInvalid)
	}
	var envelope PassportContextExport
	if err := strictjson.Decode(encoded, &envelope); err != nil {
		return UntrustedPassportContextImport{}, fmt.Errorf("%w: decode JSON envelope: %v", ErrPassportContextExportInvalid, err)
	}
	if envelope.Version != PassportContextExportVersion && envelope.Version != PassportContextLegacyVersion {
		return UntrustedPassportContextImport{}, fmt.Errorf("%w: got %d, support %d and %d", ErrPassportContextExportUnsupportedVersion, envelope.Version, PassportContextLegacyVersion, PassportContextExportVersion)
	}
	if envelope.Format != PassportContextExportFormat || envelope.Purpose != PassportContextExportPurpose || envelope.Trust != PassportContextExportTrust ||
		envelope.Authority != passportContextExportAuthority || !samePassportPermissionMetadata(envelope.PermissionMetadata, passportContextPermissionMetadata) ||
		!supportedPassportContextExcludedFields(envelope.Version, envelope.ExcludedFields) {
		return UntrustedPassportContextImport{}, fmt.Errorf("%w: fixed trust, authority, permission, or exclusion metadata changed", ErrPassportContextExportInvalid)
	}
	if err := validatePassportContextSnapshot(envelope.Snapshot); err != nil {
		return UntrustedPassportContextImport{}, err
	}
	content := passportContextExportContent{
		Format: envelope.Format, Version: envelope.Version, Purpose: envelope.Purpose, Trust: envelope.Trust, Authority: envelope.Authority,
		PermissionMetadata: envelope.PermissionMetadata,
		ExcludedFields:     append([]string(nil), envelope.ExcludedFields...),
		Snapshot:           cloneSnapshot(envelope.Snapshot),
	}
	canonical, err := json.Marshal(content)
	if err != nil {
		return UntrustedPassportContextImport{}, fmt.Errorf("%w: encode canonical content: %v", ErrPassportContextExportInvalid, err)
	}
	digest := sha256.Sum256(canonical)
	if envelope.ContentSHA256 != hex.EncodeToString(digest[:]) {
		return UntrustedPassportContextImport{}, ErrPassportContextExportContentChanged
	}
	return UntrustedPassportContextImport{
		Format: envelope.Format, Version: envelope.Version, Purpose: envelope.Purpose, Trust: envelope.Trust,
		Authority: envelope.Authority, PermissionMetadata: envelope.PermissionMetadata,
		ExcludedFields: append([]string(nil), envelope.ExcludedFields...), Snapshot: cloneSnapshot(envelope.Snapshot),
		ContentSHA256: envelope.ContentSHA256,
	}, nil
}

func validatePassportContextSnapshot(snapshot Snapshot) error {
	if !validStoreID(snapshot.StoreID) || snapshot.Revision > 1<<63-1 || len(snapshot.Items) > agentcontext.MaxContinuityItems {
		return fmt.Errorf("%w: snapshot identity, revision, or item count is invalid", ErrPassportContextExportInvalid)
	}
	seen := make(map[string]struct{}, len(snapshot.Items))
	var payloadBytes int
	for _, item := range snapshot.Items {
		if _, exists := seen[item.ID]; exists {
			return fmt.Errorf("%w: duplicate Continuity item ID", ErrPassportContextExportInvalid)
		}
		seen[item.ID] = struct{}{}
		if err := validatePersistedItem(item); err != nil {
			return fmt.Errorf("%w: invalid Continuity item: %v", ErrPassportContextExportInvalid, err)
		}
		for _, version := range item.Versions {
			if !validSourceForgetProvenance(version.Provenance) {
				return fmt.Errorf("%w: invalid Continuity provenance", ErrPassportContextExportInvalid)
			}
		}
		encodedItem, err := encodeContinuityItem(item)
		if err != nil {
			return fmt.Errorf("%w: encode Continuity item: %v", ErrPassportContextExportInvalid, err)
		}
		payloadBytes += len(encodedItem)
		if payloadBytes > agentcontext.MaxContinuityStoreBytes {
			return fmt.Errorf("%w: Continuity snapshot exceeds its configured payload limit", ErrPassportContextExportInvalid)
		}
	}
	return nil
}

func samePassportPermissionMetadata(left, right PassportContextPermissionMetadata) bool {
	return left == right
}

func supportedPassportContextExcludedFields(version int, fields []string) bool {
	switch version {
	case PassportContextLegacyVersion:
		return sameStrings(fields, passportContextLegacyExcludedFields)
	case PassportContextExportVersion:
		return sameStrings(fields, passportContextExcludedFields)
	default:
		return false
	}
}

func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func cloneSnapshot(snapshot Snapshot) Snapshot {
	snapshot.Items = append([]agentcontext.ContinuityItem(nil), snapshot.Items...)
	for itemIndex := range snapshot.Items {
		snapshot.Items[itemIndex].Versions = append([]agentcontext.ContinuityVersion(nil), snapshot.Items[itemIndex].Versions...)
		for versionIndex := range snapshot.Items[itemIndex].Versions {
			if provenance := snapshot.Items[itemIndex].Versions[versionIndex].Provenance; provenance != nil {
				copied := *provenance
				snapshot.Items[itemIndex].Versions[versionIndex].Provenance = &copied
			}
		}
	}
	return snapshot
}
