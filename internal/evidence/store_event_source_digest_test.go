package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"testing"
)

func TestEventBodyImportWithExpectedSourceSHA256RejectsAlteredReplayWithoutMutation(t *testing.T) {
	store := NewStore()
	original := []byte("Synthetic source bytes: rate is USD 125 per hour.\r\n")
	originalDigest := sha256.Sum256(original)
	expectedSourceSHA256 := hex.EncodeToString(originalDigest[:])
	input := EventBodyImportInput{
		Data:                 original,
		EventID:              "evt_synthetic-source-digest-001",
		EventPayloadSHA256:   "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ExpectedSourceSHA256: expectedSourceSHA256,
	}

	source, created, err := store.ImportFromEventBodyWithExpectedSourceSHA256(input)
	if err != nil || !created {
		t.Fatalf("ImportFromEventBodyWithExpectedSourceSHA256(original) = (%+v, %v, %v); want one imported source", source, created, err)
	}
	if source.SHA256 != expectedSourceSHA256 || source.ByteLength != len(original) {
		t.Fatalf("imported source metadata = %+v; want exact expected source digest and byte length", source)
	}
	before := store.Overview()

	altered := append([]byte(nil), original...)
	altered[len(altered)-3] ^= 1
	alteredDigest := sha256.Sum256(altered)
	if hex.EncodeToString(alteredDigest[:]) == expectedSourceSHA256 {
		t.Fatal("synthetic altered bytes unexpectedly retain the original digest")
	}
	input.Data = altered
	got, alteredCreated, err := store.ImportFromEventBodyWithExpectedSourceSHA256(input)
	if !errors.Is(err, ErrSourceDigestMismatch) {
		t.Fatalf("ImportFromEventBodyWithExpectedSourceSHA256(altered) error = %v, want ErrSourceDigestMismatch", err)
	}
	if alteredCreated || got.ID != "" {
		t.Fatalf("mismatched import result = (%+v, created=%v); want no source result and no creation", got, alteredCreated)
	}

	after := store.Overview()
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("rejected altered bytes changed evidence state:\nbefore=%+v\nafter=%+v", before, after)
	}
	if len(after.Sources) != 1 || after.Sources[0].ID != source.ID || after.Sources[0].SHA256 != expectedSourceSHA256 {
		t.Fatalf("sources after rejected alteration = %+v; want only the original digest-bound source", after.Sources)
	}
	detail, err := store.Detail(source.ID)
	if err != nil {
		t.Fatalf("Detail(original source after rejected alteration): %v", err)
	}
	if !bytes.Equal([]byte(detail.Text), original) || detail.Source.SHA256 != expectedSourceSHA256 || detail.Source.ByteLength != len(original) {
		t.Fatalf("original readback = bytes %q, metadata %+v; want exact original bytes and prior digest", detail.Text, detail.Source)
	}
}
