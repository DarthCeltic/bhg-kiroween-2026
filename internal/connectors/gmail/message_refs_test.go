package gmail

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBindMessageRefsIsStableOrderedAndBodyBound(t *testing.T) {
	source := messageRefFixture()
	if err := BindMessageRefs(&source); err != nil {
		t.Fatalf("BindMessageRefs(valid source) error = %v, want nil", err)
	}
	wantRefs := []string{source.DisplayMessages[0].MessageRef, source.DisplayMessages[1].MessageRef}
	if err := ValidateMessageRefs(source); err != nil {
		t.Fatalf("ValidateMessageRefs(bound source) error = %v, want nil", err)
	}
	if err := BindMessageRefs(&source); err != nil {
		t.Fatalf("BindMessageRefs(retry) error = %v, want nil", err)
	}
	if got := []string{source.DisplayMessages[0].MessageRef, source.DisplayMessages[1].MessageRef}; !reflect.DeepEqual(got, wantRefs) {
		t.Fatalf("BindMessageRefs(retry) refs = %v, want stable ordered refs %v", got, wantRefs)
	}
	for index, message := range source.DisplayMessages {
		if !strings.HasPrefix(message.MessageRef, "gm-msg-") || message.MessageRef == source.ProviderMessageIDs[index] {
			t.Errorf("message %d ref %q is not an opaque reference", index, message.MessageRef)
		}
	}

	bodyChanged := cloneSourceForReferenceTest(source)
	bodyChanged.DisplayMessages[0].BodyText = "corrected body"
	if err := BindMessageRefs(&bodyChanged); err != nil {
		t.Fatalf("BindMessageRefs(body change) error = %v, want nil", err)
	}
	if bodyChanged.DisplayMessages[0].MessageRef == wantRefs[0] || bodyChanged.DisplayMessages[1].MessageRef != wantRefs[1] {
		t.Fatalf("body change refs = [%s %s], want only first reference to change from %v", bodyChanged.DisplayMessages[0].MessageRef, bodyChanged.DisplayMessages[1].MessageRef, wantRefs)
	}
	if err := ValidateMessageRefs(bodyChanged); err != nil {
		t.Fatalf("ValidateMessageRefs(rebound changed body) error = %v, want nil", err)
	}
	unrebound := cloneSourceForReferenceTest(source)
	unrebound.DisplayMessages[0].BodyText = "corrected body"
	if err := ValidateMessageRefs(unrebound); err == nil {
		t.Fatal("ValidateMessageRefs(stale reference after body change) = nil, want mismatch failure")
	}
	if unrebound.DisplayMessages[0].MessageRef != wantRefs[0] {
		t.Fatalf("ValidateMessageRefs(mutated input ref to %q), want validation to be read-only", unrebound.DisplayMessages[0].MessageRef)
	}

	reordered := cloneSourceForReferenceTest(source)
	reordered.ProviderMessageIDs[0], reordered.ProviderMessageIDs[1] = reordered.ProviderMessageIDs[1], reordered.ProviderMessageIDs[0]
	reordered.DisplayMessages[0], reordered.DisplayMessages[1] = reordered.DisplayMessages[1], reordered.DisplayMessages[0]
	reordered.RawResponse = []byte(`{"messages":["provider-message-b","provider-message-a"]}`)
	digest := sha256.Sum256(reordered.RawResponse)
	reordered.SHA256 = hex.EncodeToString(digest[:])
	if err := BindMessageRefs(&reordered); err != nil {
		t.Fatalf("BindMessageRefs(reordered source) error = %v, want nil", err)
	}
	if reordered.DisplayMessages[0].MessageRef == wantRefs[1] || reordered.DisplayMessages[1].MessageRef == wantRefs[0] {
		t.Fatalf("reordered refs = [%s %s], want order-sensitive refs distinct from the original positions", reordered.DisplayMessages[0].MessageRef, reordered.DisplayMessages[1].MessageRef)
	}
}

func TestBindMessageRefsAllowsLargeSingleMessageWithinThreadByteBound(t *testing.T) {
	body := strings.Repeat("x", (1<<20)+1)
	raw := []byte(`{"messages":[{"body_base64":"` + base64.StdEncoding.EncodeToString([]byte(body)) + `"}]}`)
	if len(raw) >= MaxThreadBytes {
		t.Fatalf("synthetic base64 source size = %d, want less than %d", len(raw), MaxThreadBytes)
	}
	digest := sha256.Sum256(raw)
	source := SourceRecord{
		ProviderID: ProviderID, AccountFingerprint: strings.Repeat("d", 64), ProviderThreadID: "thread-large-synthetic",
		ProviderMessageIDs: []string{"message-large-synthetic"}, RetrievedAt: time.Date(2026, 11, 3, 12, 1, 0, 0, time.UTC),
		SHA256: hex.EncodeToString(digest[:]), RawResponse: raw,
		DisplayMessages: []MessageView{{BodyText: body}},
	}
	if err := BindMessageRefs(&source); err != nil {
		t.Fatalf("BindMessageRefs(1 MiB + 1 byte body in bounded base64 thread) error = %v, want nil", err)
	}
	if source.DisplayMessages[0].MessageRef == "" {
		t.Fatal("BindMessageRefs(large single message) returned no stable reference")
	}
	if err := ValidateMessageRefs(source); err != nil {
		t.Fatalf("ValidateMessageRefs(large single message after persistence) error = %v, want nil", err)
	}
}

func TestBindMessageRefsRejectsAggregateBodyOverThreadByteBound(t *testing.T) {
	body := strings.Repeat("x", (MaxThreadBytes/2)+1)
	raw := []byte(`{"messages":["synthetic-a","synthetic-b"]}`)
	digest := sha256.Sum256(raw)
	source := SourceRecord{
		ProviderID: ProviderID, AccountFingerprint: strings.Repeat("c", 64), ProviderThreadID: "thread-aggregate-synthetic",
		ProviderMessageIDs: []string{"message-aggregate-a", "message-aggregate-b"},
		RetrievedAt:        time.Date(2026, 11, 3, 12, 1, 0, 0, time.UTC),
		SHA256:             hex.EncodeToString(digest[:]), RawResponse: raw,
		DisplayMessages: []MessageView{{BodyText: body}, {BodyText: body}},
	}
	if err := BindMessageRefs(&source); err != ErrSourceTooLarge {
		t.Fatalf("BindMessageRefs(aggregate body over thread limit) error = %v, want ErrSourceTooLarge", err)
	}
}

func TestEnsureMessageRefsBindsOnlyEntirelyLegacyReferences(t *testing.T) {
	source := messageRefFixture()
	if err := BindMessageRefs(&source); err != nil {
		t.Fatalf("BindMessageRefs(valid source) error = %v", err)
	}
	want := []string{source.DisplayMessages[0].MessageRef, source.DisplayMessages[1].MessageRef}

	legacy := cloneSourceForReferenceTest(source)
	for index := range legacy.DisplayMessages {
		legacy.DisplayMessages[index].MessageRef = ""
	}
	if err := EnsureMessageRefs(&legacy); err != nil {
		t.Fatalf("EnsureMessageRefs(legacy source) error = %v", err)
	}
	if got := []string{legacy.DisplayMessages[0].MessageRef, legacy.DisplayMessages[1].MessageRef}; !reflect.DeepEqual(got, want) {
		t.Fatalf("EnsureMessageRefs(legacy source) refs = %v, want %v", got, want)
	}

	partial := cloneSourceForReferenceTest(source)
	partial.DisplayMessages[0].MessageRef = ""
	if err := EnsureMessageRefs(&partial); err != ErrProviderResponseInvalid {
		t.Fatalf("EnsureMessageRefs(partial reference set) error = %v, want ErrProviderResponseInvalid", err)
	}
	tampered := cloneSourceForReferenceTest(source)
	tampered.DisplayMessages[0].MessageRef = "gm-msg-" + strings.Repeat("0", 64)
	if err := EnsureMessageRefs(&tampered); err != ErrProviderResponseInvalid {
		t.Fatalf("EnsureMessageRefs(tampered reference) error = %v, want ErrProviderResponseInvalid", err)
	}
}

func TestCapturedThreadDTOContainsNoRawProviderIdentifiers(t *testing.T) {
	source := messageRefFixture()
	if err := BindMessageRefs(&source); err != nil {
		t.Fatalf("BindMessageRefs(valid source) error = %v", err)
	}
	dto := CapturedThread{
		SourceRef: "synthetic-source-reference", SHA256: source.SHA256,
		RetrievedAt: source.RetrievedAt, Messages: source.DisplayMessages,
	}
	encoded, err := json.Marshal(dto)
	if err != nil {
		t.Fatalf("marshal CapturedThread DTO: %v", err)
	}
	for _, providerID := range append([]string{source.ProviderThreadID}, source.ProviderMessageIDs...) {
		if bytes.Contains(encoded, []byte(providerID)) {
			t.Errorf("CapturedThread DTO exposed raw provider ID %q: %s", providerID, encoded)
		}
	}
	for _, message := range dto.Messages {
		if message.MessageRef == "" {
			t.Errorf("CapturedThread DTO message has no message_ref: %+v", message)
		}
	}
}

func messageRefFixture() SourceRecord {
	raw := []byte(`{"messages":["provider-message-a","provider-message-b"]}`)
	digest := sha256.Sum256(raw)
	return SourceRecord{
		ProviderID: ProviderID, AccountFingerprint: strings.Repeat("d", 64),
		ProviderThreadID:   "provider-thread-opaque",
		ProviderMessageIDs: []string{"provider-message-a", "provider-message-b"},
		RetrievedAt:        time.Date(2026, 11, 3, 12, 1, 0, 0, time.UTC),
		SHA256:             hex.EncodeToString(digest[:]), RawResponse: raw,
		DisplayMessages: []MessageView{
			{From: "synthetic sender A", Subject: "Synthetic A", BodyText: "exact first body"},
			{From: "synthetic sender B", Subject: "Synthetic B", BodyText: "exact second body"},
		},
	}
}

func cloneSourceForReferenceTest(source SourceRecord) SourceRecord {
	source.ProviderMessageIDs = append([]string(nil), source.ProviderMessageIDs...)
	source.RawResponse = append([]byte(nil), source.RawResponse...)
	source.DisplayMessages = append([]MessageView(nil), source.DisplayMessages...)
	return source
}
