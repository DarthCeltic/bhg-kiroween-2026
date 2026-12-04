package privatepersonal

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

func validateMailboxBinding(ownerID, accountFingerprint string) error {
	return (credentialvault.Binding{
		OwnerID: ownerID, ProviderID: gmail.ProviderID, AccountFingerprint: accountFingerprint, Purpose: gmailMailboxPurpose,
	}).Validate()
}

func validateOwnerID(ownerID string) error {
	return validateMailboxBinding(ownerID, strings.Repeat("0", 64))
}

func validMailboxEmail(email string) bool {
	if len(email) == 0 || len(email) > 320 || !utf8.ValidString(email) || strings.Count(email, "@") != 1 {
		return false
	}
	for _, character := range email {
		if character <= 0x20 || character == 0x7f {
			return false
		}
	}
	return !strings.HasPrefix(email, "@") && !strings.HasSuffix(email, "@")
}

func validPermission(permission gmail.PermissionState) bool {
	switch permission {
	case gmail.PermissionConnected, gmail.PermissionReconsentRequired, gmail.PermissionDisconnected:
		return true
	default:
		return false
	}
}

func validMailboxID(value string, maximum int) bool {
	if value == "" || len(value) > maximum {
		return false
	}
	for _, character := range value {
		if !(character >= 'a' && character <= 'z') && !(character >= 'A' && character <= 'Z') &&
			!(character >= '0' && character <= '9') && character != '.' && character != '_' && character != ':' && character != '-' {
			return false
		}
	}
	return true
}

func validHandle(value string) bool {
	return validMailboxID(value, gmailMaxHandleBytes)
}

func validPageCursor(cursor gmail.PageCursor) bool {
	return validHandle(cursor.Handle) && validMailboxID(cursor.OwnerSessionID, gmailMaxHandleBytes) &&
		validFingerprint(cursor.AccountFingerprint) && validSelection(cursor.Selection) &&
		validOpaqueToken(cursor.ProviderPageToken, gmailMaxPageTokenBytes, true) &&
		cursor.ListedTotal >= 0 && cursor.ListedTotal <= gmail.MaxSelection && !cursor.ExpiresAt.IsZero()
}

func validSelectedThread(selected gmail.SelectedThread) bool {
	return validMailboxID(selected.OwnerSessionID, gmailMaxHandleBytes) &&
		validFingerprint(selected.AccountFingerprint) &&
		validMailboxID(selected.ProviderThreadID, gmailMaxHistoryIDBytes) &&
		validSelection(selected.Selection) && !selected.ExpiresAt.IsZero()
}

func validFingerprint(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && strings.ToLower(value) == value
}

func validDigest(value string) bool {
	return validFingerprint(value)
}

func validOpaqueToken(value string, maximum int, allowEmpty bool) bool {
	if value == "" {
		return allowEmpty
	}
	if len(value) > maximum || !utf8.ValidString(value) {
		return false
	}
	for _, character := range value {
		if character < 0x21 || character > 0x7e {
			return false
		}
	}
	return true
}

func validSelection(selection gmail.Selection) bool {
	if len(selection.Query) > gmail.MaxQueryBytes || !utf8.ValidString(selection.Query) ||
		selection.MaxThreads < 1 || selection.MaxThreads > gmail.MaxSelection ||
		selection.AttachmentPolicy != "excluded" || len(selection.LabelIDs) > gmail.MaxLabelIDs {
		return false
	}
	for _, character := range selection.Query {
		if character < 0x20 || character == 0x7f {
			return false
		}
	}
	if !selection.After.IsZero() && !selection.Before.IsZero() {
		if !selection.After.Before(selection.Before) || selection.Before.Sub(selection.After) > time.Duration(gmail.MaxSelectionDays)*24*time.Hour {
			return false
		}
	}
	seen := make(map[string]struct{}, len(selection.LabelIDs))
	for _, label := range selection.LabelIDs {
		if !validMailboxID(label, 256) {
			return false
		}
		if _, exists := seen[label]; exists {
			return false
		}
		seen[label] = struct{}{}
	}
	return true
}

func validateHistoryState(state gmail.HistoryState) error {
	if state.SelectionSHA256 != "" && !validDigest(state.SelectionSHA256) {
		return gmail.ErrProviderResponseInvalid
	}
	for _, value := range []string{state.StartHistoryID, state.TargetHistoryID} {
		if value != "" && !validOpaqueToken(value, gmailMaxHistoryIDBytes, false) {
			return gmail.ErrProviderResponseInvalid
		}
	}
	for _, value := range []string{state.PageToken, state.NextPageToken} {
		if !validOpaqueToken(value, gmailMaxPageTokenBytes, true) {
			return gmail.ErrProviderResponseInvalid
		}
	}
	if len(state.PendingThreadIDs) > gmail.MaxHistoryThreads {
		return gmail.ErrProviderResponseInvalid
	}
	seen := make(map[string]struct{}, len(state.PendingThreadIDs))
	for _, id := range state.PendingThreadIDs {
		if !validMailboxID(id, gmailMaxHistoryIDBytes) {
			return gmail.ErrProviderResponseInvalid
		}
		if _, exists := seen[id]; exists {
			return gmail.ErrProviderResponseInvalid
		}
		seen[id] = struct{}{}
	}
	return nil
}

func validateGmailSource(source gmail.SourceRecord) error {
	if source.ProviderID != gmail.ProviderID || !validFingerprint(source.AccountFingerprint) ||
		!validMailboxID(source.ProviderThreadID, gmailMaxHistoryIDBytes) ||
		!validStoredUnixTime(source.RetrievedAt) ||
		len(source.RawResponse) == 0 || len(source.RawResponse) > gmail.MaxThreadBytes ||
		len(source.ProviderMessageIDs) == 0 || len(source.ProviderMessageIDs) > gmail.MaxThreadMessages ||
		len(source.DisplayMessages) != len(source.ProviderMessageIDs) || !validDigest(source.SHA256) {
		return gmail.ErrProviderResponseInvalid
	}
	digest := sha256.Sum256(source.RawResponse)
	if hex.EncodeToString(digest[:]) != source.SHA256 {
		return gmail.ErrProviderResponseInvalid
	}
	seen := make(map[string]struct{}, len(source.ProviderMessageIDs))
	for _, id := range source.ProviderMessageIDs {
		if !validMailboxID(id, gmailMaxHistoryIDBytes) {
			return gmail.ErrProviderResponseInvalid
		}
		if _, exists := seen[id]; exists {
			return gmail.ErrProviderResponseInvalid
		}
		seen[id] = struct{}{}
	}
	var displayBytes int
	for _, message := range source.DisplayMessages {
		if !validDisplayText(message.From, 2048) || !validDisplayText(message.Subject, 4096) ||
			!validDisplayText(message.BodyText, gmailMaxDisplayTextBytes) {
			return gmail.ErrProviderResponseInvalid
		}
		displayBytes += len(message.From) + len(message.Subject) + len(message.BodyText)
		if displayBytes > gmail.MaxThreadBytes {
			return gmail.ErrSourceTooLarge
		}
	}
	return nil
}

func validStoredUnixTime(value time.Time) bool {
	if value.Year() < 1970 || value.Year() > 2262 {
		return false
	}
	nanoseconds := value.UnixNano()
	return nanoseconds > 0 && time.Unix(0, nanoseconds).Equal(value)
}

func validDisplayText(value string, maximum int) bool {
	if len(value) > maximum || !utf8.ValidString(value) {
		return false
	}
	for _, character := range value {
		if character == 0 || (character < 0x20 && character != '\n' && character != '\r' && character != '\t') {
			return false
		}
	}
	return true
}

func encodeGmailPayload(value any) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("%w: encode protected Gmail state: %v", ErrUnavailable, err)
	}
	payload := []byte(fmt.Sprintf("{\"format_version\":%d,\"data\":%s}", gmailSchemaVersion, data))
	if len(payload) > gmailMaxMetadataBytes {
		return nil, gmail.ErrSourceTooLarge
	}
	return payload, nil
}

func decodeGmailPayload[T any](payload []byte) (T, error) {
	var value T
	if err := decodeGmailPayloadInto(payload, &value); err != nil {
		return value, err
	}
	return value, nil
}

func decodeGmailPayloadInto(payload []byte, target any) error {
	if len(payload) == 0 || len(payload) > gmailMaxMetadataBytes {
		return fmt.Errorf("%w: protected Gmail payload size is invalid", ErrCorruptStore)
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var envelope map[string]json.RawMessage
	if err := decoder.Decode(&envelope); err != nil {
		return fmt.Errorf("%w: decode protected Gmail payload: %v", ErrCorruptStore, err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: protected Gmail payload has trailing data", ErrCorruptStore)
	}
	if len(envelope) != 2 || envelope["format_version"] == nil || envelope["data"] == nil {
		return fmt.Errorf("%w: protected Gmail payload envelope is invalid", ErrCorruptStore)
	}
	var version int
	if err := json.Unmarshal(envelope["format_version"], &version); err != nil || version != gmailSchemaVersion {
		return fmt.Errorf("%w: protected Gmail payload version is unsupported", ErrCorruptStore)
	}
	valueDecoder := json.NewDecoder(bytes.NewReader(envelope["data"]))
	valueDecoder.DisallowUnknownFields()
	if err := valueDecoder.Decode(target); err != nil {
		return fmt.Errorf("%w: decode protected Gmail payload data: %v", ErrCorruptStore, err)
	}
	if err := valueDecoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: protected Gmail payload data has trailing bytes", ErrCorruptStore)
	}
	return nil
}

func newGmailSourceRef() (string, error) {
	random := make([]byte, 24)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return "gm-src-" + hex.EncodeToString(random), nil
}

func cloneGmailMessages(messages []gmail.MessageView) []gmail.MessageView {
	cloned := make([]gmail.MessageView, len(messages))
	copy(cloned, messages)
	return cloned
}

func cloneGmailSource(source gmail.SourceRecord) gmail.SourceRecord {
	source.ProviderMessageIDs = append([]string(nil), source.ProviderMessageIDs...)
	source.RawResponse = append([]byte(nil), source.RawResponse...)
	source.DisplayMessages = cloneGmailMessages(source.DisplayMessages)
	return source
}

func mailboxError(ctx context.Context, operation string, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("%w: %s: %v", ErrUnavailable, operation, err)
}
