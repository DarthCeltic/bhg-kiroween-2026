package gmail

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash"
	"strings"
	"unicode/utf8"
)

// BindMessageRefs assigns stable, source-bound opaque locators to each message.
// The domain-separated SHA-256 input binds account, retained thread digest,
// thread/message identity, position, and the exact UTF-8 body bytes. References
// are locators, not secrets or authorization tokens.
func BindMessageRefs(source *SourceRecord) error {
	if source == nil || source.ProviderID != ProviderID || !validReferenceHex(source.AccountFingerprint) ||
		!validReferenceHex(source.SHA256) || !validProviderID(source.ProviderThreadID) ||
		len(source.RawResponse) == 0 || len(source.RawResponse) > MaxThreadBytes ||
		len(source.ProviderMessageIDs) == 0 || len(source.ProviderMessageIDs) > MaxThreadMessages ||
		len(source.DisplayMessages) != len(source.ProviderMessageIDs) {
		return ErrProviderResponseInvalid
	}
	rawDigest := sha256.Sum256(source.RawResponse)
	if hex.EncodeToString(rawDigest[:]) != source.SHA256 {
		return ErrProviderResponseInvalid
	}
	seen := make(map[string]struct{}, len(source.ProviderMessageIDs))
	var bodyBytes int
	for index, providerMessageID := range source.ProviderMessageIDs {
		if !validProviderID(providerMessageID) {
			return ErrProviderResponseInvalid
		}
		if _, exists := seen[providerMessageID]; exists {
			return ErrProviderResponseInvalid
		}
		seen[providerMessageID] = struct{}{}
		body := source.DisplayMessages[index].BodyText
		if !utf8.ValidString(body) {
			return ErrProviderResponseInvalid
		}
		bodyBytes += len(body)
		if bodyBytes > MaxThreadBytes {
			return ErrSourceTooLarge
		}
		source.DisplayMessages[index].MessageRef = deriveMessageRef(*source, index, providerMessageID, body)
	}
	return nil
}

// EnsureMessageRefs derives references for legacy source records whose stored
// display messages predate message references. A partially missing or changed
// reference set remains corrupt; the legacy projection is returned in memory
// and is not rewritten in the immutable source store.
func EnsureMessageRefs(source *SourceRecord) error {
	if source == nil {
		return ErrProviderResponseInvalid
	}
	anyPresent := false
	anyMissing := false
	for _, message := range source.DisplayMessages {
		if message.MessageRef == "" {
			anyMissing = true
		} else {
			anyPresent = true
		}
	}
	if anyMissing && anyPresent {
		return ErrProviderResponseInvalid
	}
	if anyMissing || !anyPresent {
		return BindMessageRefs(source)
	}
	return ValidateMessageRefs(*source)
}

// ValidateMessageRefs checks that each persisted reference still resolves to
// the same ordered provider message and exact body under the retained digest.
func ValidateMessageRefs(source SourceRecord) error {
	source.DisplayMessages = append([]MessageView(nil), source.DisplayMessages...)
	original := make([]string, len(source.DisplayMessages))
	for index := range source.DisplayMessages {
		original[index] = source.DisplayMessages[index].MessageRef
	}
	if err := BindMessageRefs(&source); err != nil {
		return err
	}
	for index := range source.DisplayMessages {
		if original[index] != source.DisplayMessages[index].MessageRef {
			return ErrProviderResponseInvalid
		}
	}
	return nil
}

func deriveMessageRef(source SourceRecord, index int, providerMessageID, body string) string {
	bodyDigest := sha256.Sum256([]byte(body))
	digest := sha256.New()
	writeReferencePart(digest, []byte("bhg.gmail.message-ref.v1"))
	writeReferencePart(digest, []byte(source.AccountFingerprint))
	writeReferencePart(digest, []byte(source.SHA256))
	writeReferencePart(digest, []byte(source.ProviderThreadID))
	var position [8]byte
	binary.BigEndian.PutUint64(position[:], uint64(index+1))
	writeReferencePart(digest, position[:])
	writeReferencePart(digest, []byte(providerMessageID))
	writeReferencePart(digest, bodyDigest[:])
	return "gm-msg-" + hex.EncodeToString(digest.Sum(nil))
}

func writeReferencePart(destination hash.Hash, value []byte) {
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(value)))
	_, _ = destination.Write(length[:])
	_, _ = destination.Write(value)
}

func validReferenceHex(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
