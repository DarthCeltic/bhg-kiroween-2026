package context

import (
	stdcontext "context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

const (
	LifePulsePreferencesSchemaVersion = 1
	LifePulsePreferenceInterestLimit  = 32
)

var (
	ErrLifePulsePreferencesInvalid          = errors.New("Life Pulse preferences are invalid")
	ErrLifePulsePreferencesUnavailable      = errors.New("Life Pulse preferences are unavailable")
	ErrLifePulsePreferencesCorrupt          = errors.New("Life Pulse preferences are corrupt or unsupported")
	ErrLifePulsePreferencesStale            = errors.New("Life Pulse preference store or revision changed")
	ErrLifePulsePreferencesStoreMismatch    = errors.New("Life Pulse preference store identity changed")
	ErrLifePulsePreferencesOwnerMismatch    = errors.New("Life Pulse preference owner binding changed")
	ErrLifePulsePreferencesReadbackMismatch = errors.New("Life Pulse preference readback did not match the committed write")
)

var lifePulsePreferenceTermPattern = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} .'&/-]{0,79}$`)

var lifePulsePreferenceCategories = map[string]struct{}{
	"sports": {}, "politics": {}, "news": {}, "local": {}, "world": {}, "business": {},
	"technology": {}, "science": {}, "culture": {}, "entertainment": {}, "health": {},
	"food": {}, "arts": {}, "education": {}, "travel": {}, "environment": {},
	"weather": {}, "public-safety": {}, "consumer": {}, "hobbies": {}, "other": {},
}

// LifePulsePreferenceTopic is an owner-approved phrase and category. It has
// no source text, source reference, article history, or inferred attributes.
type LifePulsePreferenceTopic struct {
	Category string `json:"category"`
	Term     string `json:"term"`
}

// LifePulsePreferences contains only explicitly saved interest phrases.
// Context selections and source contents are deliberately excluded.
type LifePulsePreferences struct {
	SchemaVersion int                        `json:"schema_version"`
	Topics        []LifePulsePreferenceTopic `json:"topics"`
}

type LifePulsePreferencesSnapshot struct {
	OwnerBinding       string                `json:"owner_binding"`
	StoreID            string                `json:"store_id"`
	StoreRevision      uint64                `json:"store_revision"`
	PreferenceRevision uint64                `json:"preference_revision"`
	Digest             string                `json:"digest,omitempty"`
	Preferences        *LifePulsePreferences `json:"preferences,omitempty"`
}

type LifePulsePreferencesReadbackReceipt struct {
	OwnerBinding           string `json:"owner_binding"`
	StoreID                string `json:"store_id"`
	CommittedStoreRevision uint64 `json:"committed_store_revision"`
	PreferenceRevision     uint64 `json:"preference_revision"`
	Digest                 string `json:"digest"`
}

type LifePulsePreferencesWriteResult struct {
	Snapshot LifePulsePreferencesSnapshot        `json:"snapshot"`
	Receipt  LifePulsePreferencesReadbackReceipt `json:"receipt"`
}

type LifePulsePreferencesForgetResult struct {
	OwnerBinding     string `json:"owner_binding"`
	StoreID          string `json:"store_id"`
	StoreRevision    uint64 `json:"store_revision"`
	Removed          bool   `json:"removed"`
	AbsentFromStore  bool   `json:"absent_from_store"`
	BackupsInspected bool   `json:"backups_inspected"`
	Complete         bool   `json:"complete"`
}

// LifePulsePreferencesRepository binds one preference record to the current
// authenticated owner and private-store identity. Forget describes current
// store removal only; it makes no backup or secure-erasure claim.
type LifePulsePreferencesRepository interface {
	Snapshot(stdcontext.Context) (LifePulsePreferencesSnapshot, error)
	Save(stdcontext.Context, string, uint64, uint64, LifePulsePreferences) (LifePulsePreferencesWriteResult, error)
	Forget(stdcontext.Context, string, uint64, uint64) (LifePulsePreferencesForgetResult, error)
}

func ValidateLifePulsePreferences(preferences LifePulsePreferences) error {
	if preferences.SchemaVersion != LifePulsePreferencesSchemaVersion ||
		len(preferences.Topics) < 1 || len(preferences.Topics) > LifePulsePreferenceInterestLimit {
		return ErrLifePulsePreferencesInvalid
	}
	seen := make(map[string]struct{}, len(preferences.Topics))
	for _, topic := range preferences.Topics {
		if _, ok := lifePulsePreferenceCategories[topic.Category]; !ok ||
			strings.TrimSpace(topic.Term) != topic.Term || strings.Join(strings.Fields(topic.Term), " ") != topic.Term ||
			!lifePulsePreferenceTermPattern.MatchString(topic.Term) {
			return ErrLifePulsePreferencesInvalid
		}
		key := strings.ToLower(topic.Category) + "\x00" + strings.ToLower(topic.Term)
		if _, duplicate := seen[key]; duplicate {
			return ErrLifePulsePreferencesInvalid
		}
		seen[key] = struct{}{}
	}
	return nil
}

func LifePulsePreferencesDigest(preferences LifePulsePreferences) (string, error) {
	if err := ValidateLifePulsePreferences(preferences); err != nil {
		return "", err
	}
	payload, err := json.Marshal(preferences)
	if err != nil {
		return "", errors.Join(ErrLifePulsePreferencesInvalid, err)
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
}

func LifePulsePreferencesOwnerBinding(ownerID string) string {
	if strings.TrimSpace(ownerID) == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(ownerID))
	return "owner:" + hex.EncodeToString(digest[:])
}
