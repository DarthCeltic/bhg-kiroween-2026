package privatepersonal

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"regexp"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const itemPayloadFormatVersion = 1

var storeIDPattern = regexp.MustCompile(`^pp-[0-9a-f]{32}$`)
var itemIDPattern = regexp.MustCompile(`^ctx-[0-9a-f]{32}$`)

type continuityPayload struct {
	FormatVersion int                         `json:"format_version"`
	Item          agentcontext.ContinuityItem `json:"item"`
}

func newStoreID() (string, error) {
	return randomID("pp")
}

func newContinuityID() (string, error) {
	return randomID("ctx")
}

func randomID(prefix string) (string, error) {
	var value [16]byte
	if _, err := io.ReadFull(rand.Reader, value[:]); err != nil {
		return "", err
	}
	return prefix + "-" + hex.EncodeToString(value[:]), nil
}

func validStoreID(value string) bool {
	return storeIDPattern.MatchString(value)
}

func validItemID(value string) bool {
	return itemIDPattern.MatchString(value)
}

func encodeContinuityItem(item agentcontext.ContinuityItem) ([]byte, error) {
	if !validItemID(item.ID) || (item.Kind != "note" && item.Kind != "plan") || len(item.Versions) == 0 || len(item.Versions) > agentcontext.MaxContinuityVersions {
		return nil, fmt.Errorf("%w: invalid continuity item shape", ErrCorruptStore)
	}
	encoded, err := json.Marshal(continuityPayload{FormatVersion: itemPayloadFormatVersion, Item: item})
	if err != nil {
		return nil, fmt.Errorf("%w: encode continuity item: %v", ErrCorruptStore, err)
	}
	if len(encoded) > agentcontext.MaxContinuityStoreBytes {
		return nil, agentcontext.ErrContinuityLimit
	}
	return encoded, nil
}

func decodeContinuityItem(encoded []byte) (agentcontext.ContinuityItem, error) {
	if len(encoded) == 0 || len(encoded) > agentcontext.MaxContinuityStoreBytes {
		return agentcontext.ContinuityItem{}, fmt.Errorf("%w: invalid continuity payload size", ErrCorruptStore)
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	var payload continuityPayload
	if err := decoder.Decode(&payload); err != nil {
		return agentcontext.ContinuityItem{}, fmt.Errorf("%w: decode continuity payload: %v", ErrCorruptStore, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return agentcontext.ContinuityItem{}, fmt.Errorf("%w: continuity payload has trailing data", ErrCorruptStore)
	}
	if payload.FormatVersion != itemPayloadFormatVersion {
		return agentcontext.ContinuityItem{}, fmt.Errorf("%w: unsupported continuity payload version %d", ErrCorruptStore, payload.FormatVersion)
	}
	item := payload.Item
	if err := validatePersistedItem(item); err != nil {
		return agentcontext.ContinuityItem{}, err
	}
	return item, nil
}

func validatePersistedItem(item agentcontext.ContinuityItem) error {
	if !validItemID(item.ID) || (item.Kind != "note" && item.Kind != "plan") || len(item.Versions) == 0 || len(item.Versions) > agentcontext.MaxContinuityVersions {
		return fmt.Errorf("%w: continuity item identity or version count is invalid", ErrCorruptStore)
	}
	for i, version := range item.Versions {
		if version.Number != i+1 || version.SavedAt.IsZero() {
			return fmt.Errorf("%w: continuity version sequence is invalid", ErrCorruptStore)
		}
		if err := agentcontext.ValidateContinuityVersionInput(agentcontext.ContinuityVersionInput{
			Title: version.Title, Body: version.Body, Topic: version.Topic,
			ValidFrom: version.ValidFrom, ValidUntil: version.ValidUntil,
			Provenance: version.Provenance,
		}); err != nil {
			return fmt.Errorf("%w: continuity version fields or provenance are invalid", ErrCorruptStore)
		}
	}
	return nil
}
