package archive

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildSyntheticRestorePreviewReturnsQuarantinedMetadata(t *testing.T) {
	t.Parallel()

	first := []byte("BHG-F13-SYNTHETIC:first payload")
	second := []byte("BHG-F13-SYNTHETIC:second payload")
	descriptors := []EntryDescriptor{
		descriptorFor("payload/state-0001.bin", first),
		descriptorFor("payload/state-0002.bin", second),
	}
	archiveBytes := makeArchive(t, marshalManifest(t, ProposedSchemaVersion, descriptors), []zipMember{
		{name: descriptors[0].Path, data: first},
		{name: descriptors[1].Path, data: second},
	})

	preview, err := BuildSyntheticRestorePreview(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		t.Fatalf("BuildSyntheticRestorePreview(valid synthetic archive) error = %v, want nil", err)
	}
	archiveDigest := sha256.Sum256(archiveBytes)
	if preview.State != StateQuarantined {
		t.Errorf("BuildSyntheticRestorePreview(valid synthetic archive) state = %q, want %q", preview.State, StateQuarantined)
	}
	if preview.DeletionCheckpointState != DeletionCheckpointNotChecked {
		t.Errorf("BuildSyntheticRestorePreview(valid synthetic archive) deletion checkpoint state = %q, want %q", preview.DeletionCheckpointState, DeletionCheckpointNotChecked)
	}
	if preview.ActivationAllowed {
		t.Error("BuildSyntheticRestorePreview(valid synthetic archive) activation allowed = true, want false without an independent witness and owner approval")
	}
	if preview.SchemaVersion != ProposedSchemaVersion {
		t.Errorf("BuildSyntheticRestorePreview(valid synthetic archive) schema version = %d, want %d", preview.SchemaVersion, ProposedSchemaVersion)
	}
	if preview.ArchiveBytes != int64(len(archiveBytes)) {
		t.Errorf("BuildSyntheticRestorePreview(valid synthetic archive) byte count = %d, want %d", preview.ArchiveBytes, len(archiveBytes))
	}
	if preview.ArchiveSHA256 != hex.EncodeToString(archiveDigest[:]) {
		t.Errorf("BuildSyntheticRestorePreview(valid synthetic archive) digest = %q, want %q", preview.ArchiveSHA256, hex.EncodeToString(archiveDigest[:]))
	}
	if !preview.PayloadDigestsVerified {
		t.Errorf("BuildSyntheticRestorePreview(valid synthetic archive) payload digests verified = %t, want true", preview.PayloadDigestsVerified)
	}
	if preview.PayloadEntryCount != len(descriptors) || preview.PayloadBytes != uint64(len(first)+len(second)) {
		t.Errorf("BuildSyntheticRestorePreview(valid synthetic archive) counts = (%d, %d), want (%d, %d)", preview.PayloadEntryCount, preview.PayloadBytes, len(descriptors), len(first)+len(second))
	}
	if len(preview.Entries) != len(descriptors) {
		t.Fatalf("BuildSyntheticRestorePreview(valid synthetic archive) entry count = %d, want %d", len(preview.Entries), len(descriptors))
	}
	for index, descriptor := range descriptors {
		got := preview.Entries[index]
		want := SyntheticRestorePreviewEntry{Path: descriptor.Path, Size: descriptor.Size, SHA256: descriptor.SHA256}
		if got != want {
			t.Errorf("BuildSyntheticRestorePreview(valid synthetic archive) entry[%d] = %#v, want %#v", index, got, want)
		}
	}
	serialized, err := json.Marshal(preview)
	if err != nil {
		t.Fatalf("json.Marshal(valid synthetic preview) error = %v, want nil", err)
	}
	if strings.Contains(string(serialized), string(first)) || strings.Contains(string(serialized), string(second)) {
		t.Errorf("json.Marshal(valid synthetic preview) = %s, want metadata without payload contents", serialized)
	}
}

func TestSyntheticRestorePreviewKeepsMissingWitnessQuarantinedAcrossRebuild(t *testing.T) {
	t.Parallel()

	payload := []byte("BHG-F13-SYNTHETIC:no independent deletion witness")
	descriptor := descriptorFor("payload/no-witness.bin", payload)
	archiveBytes := makeArchive(t, marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor}), []zipMember{{name: descriptor.Path, data: payload}})

	for reload := 0; reload < 2; reload++ {
		preview, err := BuildSyntheticRestorePreview(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
		if err != nil {
			t.Fatalf("BuildSyntheticRestorePreview(reload %d without witness) error = %v, want nil quarantined preview", reload, err)
		}
		if preview.State != StateQuarantined || preview.DeletionCheckpointState != DeletionCheckpointNotChecked || preview.ActivationAllowed {
			t.Fatalf("BuildSyntheticRestorePreview(reload %d without witness) = {state:%q checkpoint:%q activation:%t}, want quarantined/not_checked/false",
				reload, preview.State, preview.DeletionCheckpointState, preview.ActivationAllowed)
		}

		encoded, err := json.Marshal(preview)
		if err != nil {
			t.Fatalf("json.Marshal(reload %d preview) error = %v", reload, err)
		}
		var readback SyntheticRestorePreview
		if err := json.Unmarshal(encoded, &readback); err != nil {
			t.Fatalf("json.Unmarshal(reload %d preview) error = %v", reload, err)
		}
		if readback.State != StateQuarantined || readback.DeletionCheckpointState != DeletionCheckpointNotChecked || readback.ActivationAllowed {
			t.Fatalf("preview readback after reload %d = {state:%q checkpoint:%q activation:%t}, want quarantined/not_checked/false",
				reload, readback.State, readback.DeletionCheckpointState, readback.ActivationAllowed)
		}
	}
}

func TestSyntheticRestorePreviewRejectsArchiveSuppliedCheckpointClaims(t *testing.T) {
	t.Parallel()

	payload := []byte("BHG-F13-SYNTHETIC:archive claims are not authority")
	descriptor := descriptorFor("payload/untrusted-checkpoint.bin", payload)
	claims := []struct {
		name  string
		claim map[string]any
	}{
		{name: "current archive claim", claim: map[string]any{"state": "current", "sequence": 42}},
		{name: "stale archive claim", claim: map[string]any{"state": "stale", "sequence": 1}},
	}
	for _, claim := range claims {
		t.Run(claim.name, func(t *testing.T) {
			t.Parallel()
			manifest, err := json.Marshal(map[string]any{
				"schema_version":      ProposedSchemaVersion,
				"entries":             []EntryDescriptor{descriptor},
				"deletion_checkpoint": claim.claim,
			})
			if err != nil {
				t.Fatalf("json.Marshal(checkpoint-claim manifest) error = %v", err)
			}
			archiveBytes := makeArchive(t, manifest, []zipMember{{name: descriptor.Path, data: payload}})
			preview, err := BuildSyntheticRestorePreview(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
			if preview != nil || !errors.Is(err, ErrInvalidManifest) {
				t.Fatalf("BuildSyntheticRestorePreview(%s archive claim) = (%#v, %v), want nil and ErrInvalidManifest", claim.name, preview, err)
			}
		})
	}
}

func TestBuildSyntheticRestorePreviewPropagatesArchiveStructureBounds(t *testing.T) {
	t.Parallel()

	data := []byte("BHG-F13-SYNTHETIC:bounds")
	descriptor := descriptorFor("payload/bounds.bin", data)
	tooMuchPayload := []EntryDescriptor{
		{Path: "payload/a.bin", Size: MaxEntryBytes, SHA256: descriptor.SHA256},
		{Path: "payload/b.bin", Size: MaxEntryBytes, SHA256: descriptor.SHA256},
		{Path: "payload/c.bin", Size: 1, SHA256: descriptor.SHA256},
	}
	tests := []struct {
		name    string
		archive []byte
		wantErr error
	}{
		{name: "too many members", archive: makeTooManyEntryArchive(t), wantErr: ErrTooManyEntries},
		{
			name:    "declared aggregate payload cap",
			archive: makeArchive(t, marshalManifest(t, ProposedSchemaVersion, tooMuchPayload), []zipMember{{name: "payload/a.bin", data: data}, {name: "payload/b.bin", data: data}, {name: "payload/c.bin", data: data}}),
			wantErr: ErrTotalPayloadTooLarge,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			preview, err := BuildSyntheticRestorePreview(bytes.NewReader(test.archive), int64(len(test.archive)))
			if preview != nil || !errors.Is(err, test.wantErr) {
				t.Fatalf("BuildSyntheticRestorePreview(%s) = (%#v, %v), want (nil, %v)", test.name, preview, err, test.wantErr)
			}
		})
	}
}

func TestBuildSyntheticRestorePreviewUsesOneImmutableInputSnapshot(t *testing.T) {
	t.Parallel()

	payload := []byte("BHG-F13-SYNTHETIC:snapshot")
	descriptor := descriptorFor("payload/snapshot.bin", payload)
	archiveBytes := makeArchive(t, marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor}), []zipMember{{name: descriptor.Path, data: payload}})
	changedArchive := append([]byte(nil), archiveBytes...)
	changedArchive[0] ^= 1
	reader := &changingReaderAt{first: archiveBytes, later: changedArchive}

	preview, err := BuildSyntheticRestorePreview(reader, int64(len(archiveBytes)))
	if err != nil {
		t.Fatalf("BuildSyntheticRestorePreview(changing ReaderAt) error = %v, want a valid preview from the first snapshot", err)
	}
	if reader.calls != 1 {
		t.Errorf("BuildSyntheticRestorePreview(changing ReaderAt) read calls = %d, want one complete input snapshot", reader.calls)
	}
	digest := sha256.Sum256(archiveBytes)
	if preview.ArchiveSHA256 != hex.EncodeToString(digest[:]) {
		t.Errorf("BuildSyntheticRestorePreview(changing ReaderAt) digest = %q, want first-snapshot digest %q", preview.ArchiveSHA256, hex.EncodeToString(digest[:]))
	}
}

func TestBuildSyntheticRestorePreviewRejectsBoundsBeforeReading(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		size int64
		want error
	}{
		{name: "negative size", size: -1, want: ErrInvalidArchive},
		{name: "zero size", size: 0, want: ErrInvalidArchive},
		{name: "archive limit exceeded", size: MaxArchiveBytes + 1, want: ErrArchiveTooLarge},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			reader := &changingReaderAt{first: []byte("unused"), later: []byte("unused")}
			preview, err := BuildSyntheticRestorePreview(reader, test.size)
			if preview != nil || !errors.Is(err, test.want) {
				t.Fatalf("BuildSyntheticRestorePreview(size=%d) = (%#v, %v), want (nil, %v)", test.size, preview, err, test.want)
			}
			if reader.calls != 0 {
				t.Errorf("BuildSyntheticRestorePreview(size=%d) read calls = %d, want 0 before rejecting bounds", test.size, reader.calls)
			}
		})
	}
}

func TestBuildSyntheticRestorePreviewRejectsDigestMismatch(t *testing.T) {
	t.Parallel()

	payload := []byte("BHG-F13-SYNTHETIC:digest mismatch")
	descriptor := descriptorFor("payload/digest.bin", payload)
	descriptor.SHA256 = strings.Repeat("0", sha256.Size*2)
	archiveBytes := makeArchive(t, marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor}), []zipMember{{name: descriptor.Path, data: payload}})

	preview, err := BuildSyntheticRestorePreview(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if preview != nil || !errors.Is(err, ErrMemberMismatch) {
		t.Fatalf("BuildSyntheticRestorePreview(digest-mismatched synthetic archive) = (%#v, %v), want (nil, ErrMemberMismatch)", preview, err)
	}
}

func TestBuildSyntheticRestorePreviewRejectsTraversalWithoutFilesystemSideEffects(t *testing.T) {
	t.Parallel()

	payload := []byte("BHG-F13-SYNTHETIC:traversal")
	descriptor := descriptorFor("payload/../escape.bin", payload)
	archiveBytes := makeArchive(t, marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor}), []zipMember{{name: descriptor.Path, data: payload}})
	archivePath := filepath.Join(t.TempDir(), "untrusted.zip")
	if err := os.WriteFile(archivePath, archiveBytes, 0o600); err != nil {
		t.Fatalf("os.WriteFile(untrusted archive) error = %v, want nil", err)
	}
	archiveFile, err := os.Open(archivePath)
	if err != nil {
		t.Fatalf("os.Open(untrusted archive) error = %v, want nil", err)
	}
	defer archiveFile.Close()

	preview, err := BuildSyntheticRestorePreview(archiveFile, int64(len(archiveBytes)))
	if preview != nil || !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("BuildSyntheticRestorePreview(traversal archive) = (%#v, %v), want (nil, ErrUnsafePath)", preview, err)
	}
	gotBytes, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("os.ReadFile(untrusted archive after preview) error = %v, want nil", err)
	}
	if !bytes.Equal(gotBytes, archiveBytes) {
		t.Errorf("BuildSyntheticRestorePreview(traversal archive) changed input bytes, want unchanged input")
	}
	entries, err := os.ReadDir(filepath.Dir(archivePath))
	if err != nil {
		t.Fatalf("os.ReadDir(archive directory after preview) error = %v, want nil", err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(archivePath) {
		t.Errorf("BuildSyntheticRestorePreview(traversal archive) directory entries = %v, want only %q", entries, filepath.Base(archivePath))
	}
}
