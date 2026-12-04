package archive

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

type zipMember struct {
	name       string
	data       []byte
	mode       os.FileMode
	dosReparse bool
	stored     bool
}

func TestBuildProducesBoundedQuarantinedArchiveThatParsesBack(t *testing.T) {
	entries := []PayloadEntry{
		{Path: "payload/recovery-envelope.json", Data: []byte(`{"synthetic":true}`)},
		{Path: "payload/store.db", Data: []byte("BHG-F13-SYNTHETIC:encrypted-snapshot")},
	}
	archiveBytes, err := Build(entries)
	if err != nil {
		t.Fatalf("Build(synthetic encrypted payloads) error = %v", err)
	}
	candidate, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		t.Fatalf("Parse(Build(...)) error = %v", err)
	}
	if candidate.State() != StateQuarantined {
		t.Fatalf("candidate state = %q; want %q", candidate.State(), StateQuarantined)
	}
	manifest := candidate.Manifest()
	if manifest.SchemaVersion != ProposedSchemaVersion || len(manifest.Entries) != 2 ||
		manifest.Entries[0].Path != "payload/recovery-envelope.json" || manifest.Entries[1].Path != "payload/store.db" {
		t.Fatalf("Build manifest = %+v; want sorted v1 descriptors", manifest)
	}
	parsedEntries := candidate.Entries()
	if len(parsedEntries) != 2 || parsedEntries[0].Path != "payload/recovery-envelope.json" ||
		!bytes.Equal(parsedEntries[0].Data, entries[0].Data) || parsedEntries[1].Path != "payload/store.db" ||
		!bytes.Equal(parsedEntries[1].Data, entries[1].Data) {
		t.Fatalf("Build entries = %+v; want exact synthetic payload snapshot", parsedEntries)
	}
}

func TestBuildRejectsUnsafeDuplicateAndOversizedPayloads(t *testing.T) {
	testCases := []struct {
		name    string
		entries []PayloadEntry
		wantErr error
	}{
		{name: "unsafe path", entries: []PayloadEntry{{Path: "payload/../store.db", Data: []byte("synthetic")}}, wantErr: ErrUnsafePath},
		{name: "case-folded duplicate", entries: []PayloadEntry{
			{Path: "payload/store.db", Data: []byte("synthetic one")},
			{Path: "payload/STORE.DB", Data: []byte("synthetic two")},
		}, wantErr: ErrDuplicateMember},
		{name: "oversized entry", entries: []PayloadEntry{{Path: "payload/store.db", Data: bytes.Repeat([]byte{'x'}, int(MaxEntryBytes)+1)}}, wantErr: ErrEntryTooLarge},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if archiveBytes, err := Build(testCase.entries); !errors.Is(err, testCase.wantErr) || archiveBytes != nil {
				t.Fatalf("Build(%s) = %d bytes, %v; want nil and %v", testCase.name, len(archiveBytes), err, testCase.wantErr)
			}
		})
	}
}

func TestParseReturnsOnlyQuarantinedDefensiveCandidate(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:archive payload")
	descriptor := descriptorFor("payload/state-0001.bin", data)
	archiveBytes := makeArchive(t, marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor}), []zipMember{{name: descriptor.Path, data: data}})

	candidate, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		t.Fatalf("Parse(valid synthetic archive) error = %v", err)
	}
	if candidate.State() != StateQuarantined {
		t.Fatalf("candidate state = %q, want permanently quarantined", candidate.State())
	}
	archiveDigest := sha256.Sum256(archiveBytes)
	if got, want := candidate.ArchiveSHA256(), hex.EncodeToString(archiveDigest[:]); got != want {
		t.Fatalf("candidate archive digest = %q, want exact input snapshot digest %q", got, want)
	}
	manifest := candidate.Manifest()
	if manifest.SchemaVersion != ProposedSchemaVersion || len(manifest.Entries) != 1 || manifest.Entries[0] != descriptor {
		t.Fatalf("candidate manifest = %#v, want schema %d and descriptor %#v", manifest, ProposedSchemaVersion, descriptor)
	}
	entries := candidate.Entries()
	if len(entries) != 1 || entries[0].Path != descriptor.Path || !bytes.Equal(entries[0].Data, data) {
		t.Fatalf("candidate entries = %#v, want one exact synthetic payload", entries)
	}

	manifest.Entries[0].Path = "payload/changed.bin"
	entries[0].Data[0] ^= 0xff
	if got := candidate.Manifest().Entries[0]; got != descriptor {
		t.Fatalf("mutating returned manifest changed candidate: got %#v, want %#v", got, descriptor)
	}
	if got := candidate.Entries()[0]; got.Path != descriptor.Path || !bytes.Equal(got.Data, data) {
		t.Fatalf("mutating returned payload changed candidate: got %#v", got)
	}
	if got := (*Candidate)(nil).ArchiveSHA256(); got != "" {
		t.Fatalf("nil candidate archive digest = %q, want empty", got)
	}
}

func TestParseUsesOneImmutableReaderAtSnapshot(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:immutable archive snapshot")
	descriptor := descriptorFor("payload/snapshot.bin", data)
	archiveBytes := makeArchive(t, marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor}), []zipMember{{name: descriptor.Path, data: data}})
	changedArchive := append([]byte(nil), archiveBytes...)
	changedArchive[0] ^= 1
	reader := &changingReaderAt{first: archiveBytes, later: changedArchive}

	candidate, err := Parse(reader, int64(len(archiveBytes)))
	if err != nil {
		t.Fatalf("Parse(changing ReaderAt) error = %v, want the first complete snapshot", err)
	}
	if candidate.State() != StateQuarantined {
		t.Fatalf("Parse(changing ReaderAt) state = %q, want %q", candidate.State(), StateQuarantined)
	}
	if reader.calls != 1 {
		t.Fatalf("ReaderAt call count = %d, want exactly one snapshot read", reader.calls)
	}
}

func TestParseRejectsDuplicateUnknownAndMalformedManifestFields(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:strict manifest")
	descriptor := descriptorFor("payload/strict.bin", data)
	entry := fmt.Sprintf(`{"path":%q,"size":%d,"sha256":%q}`, descriptor.Path, descriptor.Size, descriptor.SHA256)
	tests := []struct {
		name     string
		manifest string
	}{
		{
			name:     "duplicate top-level field",
			manifest: fmt.Sprintf(`{"schema_version":1,"schema_version":1,"entries":[%s]}`, entry),
		},
		{
			name:     "duplicate nested field",
			manifest: fmt.Sprintf(`{"schema_version":1,"entries":[{"path":%q,"path":%q,"size":%d,"sha256":%q}]}`, descriptor.Path, descriptor.Path, descriptor.Size, descriptor.SHA256),
		},
		{
			name:     "escaped duplicate key",
			manifest: fmt.Sprintf(`{"schema_version":1,"entries":[%s],"\u0065ntries":[%s]}`, entry, entry),
		},
		{
			name:     "unknown top-level field",
			manifest: fmt.Sprintf(`{"schema_version":1,"entries":[%s],"extra":true}`, entry),
		},
		{
			name:     "unknown entry field",
			manifest: fmt.Sprintf(`{"schema_version":1,"entries":[{"path":%q,"size":%d,"sha256":%q,"extra":false}]}`, descriptor.Path, descriptor.Size, descriptor.SHA256),
		},
		{
			name:     "wrong case field name",
			manifest: fmt.Sprintf(`{"Schema_Version":1,"entries":[%s]}`, entry),
		},
		{
			name:     "trailing JSON value",
			manifest: fmt.Sprintf(`{"schema_version":1,"entries":[%s]} {}`, entry),
		},
		{
			name:     "wrong field type",
			manifest: fmt.Sprintf(`{"schema_version":"1","entries":[%s]}`, entry),
		},
		{
			name:     "empty entry list",
			manifest: `{"schema_version":1,"entries":[]}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			archiveBytes := makeArchive(t, []byte(test.manifest), []zipMember{{name: descriptor.Path, data: data}})
			if _, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes))); !errors.Is(err, ErrInvalidManifest) {
				t.Fatalf("Parse(adversarial manifest) error = %v, want ErrInvalidManifest", err)
			}
		})
	}
}

func TestParseRejectsUnsupportedSchemaAndMalformedArchive(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:versioned")
	descriptor := descriptorFor("payload/versioned.bin", data)
	tests := []struct {
		name    string
		archive []byte
		size    int64
		wantErr error
	}{
		{
			name:    "unsupported version",
			archive: makeArchive(t, marshalManifest(t, ProposedSchemaVersion+1, []EntryDescriptor{descriptor}), []zipMember{{name: descriptor.Path, data: data}}),
			wantErr: ErrUnsupportedSchemaVersion,
		},
		{
			name:    "missing manifest",
			archive: makeArchive(t, nil, []zipMember{{name: descriptor.Path, data: data}}),
			wantErr: ErrManifestMissing,
		},
		{
			name:    "malformed zip",
			archive: []byte("not a zip"),
			wantErr: ErrInvalidArchive,
		},
		{
			name:    "claimed archive size exceeds cap",
			archive: []byte("unused reader data"),
			size:    MaxArchiveBytes + 1,
			wantErr: ErrArchiveTooLarge,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			size := test.size
			if size == 0 {
				size = int64(len(test.archive))
			}
			if _, err := Parse(bytes.NewReader(test.archive), size); !errors.Is(err, test.wantErr) {
				t.Fatalf("Parse() error = %v, want %v", err, test.wantErr)
			}
		})
	}
}

func TestParseRejectsUnsupportedZIPGeneralPurposeFlags(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:unsupported zip flags")
	descriptor := descriptorFor("payload/flags.bin", data)
	manifest := marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor})
	tests := []struct {
		name string
		flag uint16
	}{
		{name: "traditional encryption", flag: 1 << 0},
		{name: "enhanced deflate", flag: 1 << 4},
		{name: "patched data", flag: 1 << 5},
		{name: "strong encryption", flag: 1 << 6},
		{name: "masked header encryption", flag: 1 << 13},
		{name: "reserved bit", flag: 1 << 14},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			archiveBytes := makeArchive(t, manifest, []zipMember{{name: descriptor.Path, data: data}})
			patchMemberFlags(t, archiveBytes, descriptor.Path, test.flag, true, true)
			candidate, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
			if candidate != nil {
				t.Fatalf("Parse(unsupported ZIP flag) returned a candidate in state %q", candidate.State())
			}
			if !errors.Is(err, ErrUnsupportedCompression) {
				t.Fatalf("Parse(unsupported ZIP flag) error = %v, want ErrUnsupportedCompression", err)
			}
		})
	}
}

func TestParseAcceptsSupportedZIPGeneralPurposeFlags(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:supported zip flags")
	descriptor := descriptorFor("payload/flags-allowed.bin", data)
	manifest := marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor})
	archiveBytes := makeArchive(t, manifest, []zipMember{{name: descriptor.Path, data: data}})
	patchMemberFlags(t, archiveBytes, descriptor.Path, 1<<1|1<<2|1<<11, true, true)

	candidate, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		t.Fatalf("Parse(deflate options and UTF-8 flag) error = %v, want a quarantined candidate", err)
	}
	if candidate.State() != StateQuarantined {
		t.Fatalf("Parse(deflate options and UTF-8 flag) state = %q, want %q", candidate.State(), StateQuarantined)
	}
}

func TestParseRejectsDeflateOptionFlagsOnStoredMember(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:stored member flags")
	descriptor := descriptorFor("payload/stored-flags.bin", data)
	manifest := marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor})
	archiveBytes := makeArchive(t, manifest, []zipMember{{name: descriptor.Path, data: data, stored: true}})
	patchMemberFlags(t, archiveBytes, descriptor.Path, 1<<1|1<<2, true, true)

	candidate, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if candidate != nil {
		t.Fatalf("Parse(stored member with Deflate option flags) returned a candidate in state %q", candidate.State())
	}
	if !errors.Is(err, ErrUnsupportedCompression) {
		t.Fatalf("Parse(stored member with Deflate option flags) error = %v, want ErrUnsupportedCompression", err)
	}
}

func TestParseRejectsLocalAndCentralHeaderMismatch(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:local central header mismatch")
	descriptor := descriptorFor("payload/header-mismatch.bin", data)
	manifest := marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor})
	tests := []struct {
		name               string
		mutate             func(*testing.T, []byte)
		skipZIPReaderCheck bool
	}{
		{
			name: "filename",
			mutate: func(t *testing.T, archiveBytes []byte) {
				local := findLocalHeader(t, archiveBytes, descriptor.Path)
				archiveBytes[local+30] ^= 1
			},
		},
		{
			name: "general-purpose flags",
			mutate: func(t *testing.T, archiveBytes []byte) {
				patchMemberFlags(t, archiveBytes, descriptor.Path, 1<<5, true, false)
			},
		},
		{
			name: "compression method",
			mutate: func(t *testing.T, archiveBytes []byte) {
				local := findLocalHeader(t, archiveBytes, descriptor.Path)
				binary.LittleEndian.PutUint16(archiveBytes[local+8:local+10], zip.Store)
			},
		},
		{
			name: "CRC32",
			mutate: func(t *testing.T, archiveBytes []byte) {
				local := findLocalHeader(t, archiveBytes, descriptor.Path)
				archiveBytes[local+14] ^= 1
			},
		},
		{
			name: "compressed size",
			mutate: func(t *testing.T, archiveBytes []byte) {
				local := findLocalHeader(t, archiveBytes, descriptor.Path)
				archiveBytes[local+18] ^= 1
			},
		},
		{
			name: "uncompressed size",
			mutate: func(t *testing.T, archiveBytes []byte) {
				local := findLocalHeader(t, archiveBytes, descriptor.Path)
				archiveBytes[local+22] ^= 1
			},
		},
		{
			name:               "data descriptor CRC32",
			skipZIPReaderCheck: true,
			mutate: func(t *testing.T, archiveBytes []byte) {
				descriptorOffset := findDataDescriptor(t, archiveBytes, descriptor.Path)
				archiveBytes[descriptorOffset] ^= 1
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			archiveBytes := makeArchive(t, manifest, []zipMember{{name: descriptor.Path, data: data}})
			test.mutate(t, archiveBytes)
			if !test.skipZIPReaderCheck {
				assertZIPReaderCanReadPayload(t, archiveBytes, descriptor.Path, data)
			}

			candidate, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
			if candidate != nil {
				t.Fatalf("Parse(local/central %s mismatch) returned a candidate in state %q", test.name, candidate.State())
			}
			if !errors.Is(err, ErrInvalidArchive) {
				t.Fatalf("Parse(local/central %s mismatch) error = %v, want ErrInvalidArchive", test.name, err)
			}
		})
	}
}

func TestParseRejectsOverlappingZIPLocalRecords(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:overlapping local records")
	descriptor := descriptorFor("payload/overlap.bin", data)
	manifest := marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor})
	archiveBytes := makeArchive(t, manifest, []zipMember{{name: descriptor.Path, data: data}, {name: descriptor.Path, data: data}})
	firstCentral := findCentralHeader(t, archiveBytes, descriptor.Path)
	firstNameLength := int(binary.LittleEndian.Uint16(archiveBytes[firstCentral+28 : firstCentral+30]))
	firstExtraLength := int(binary.LittleEndian.Uint16(archiveBytes[firstCentral+30 : firstCentral+32]))
	firstCommentLength := int(binary.LittleEndian.Uint16(archiveBytes[firstCentral+32 : firstCentral+34]))
	secondSearchStart := firstCentral + zipCentralDirectoryHeaderLength + firstNameLength + firstExtraLength + firstCommentLength
	secondRelative := bytes.Index(archiveBytes[secondSearchStart:], []byte{0x50, 0x4b, 0x01, 0x02})
	if secondRelative < 0 {
		t.Fatal("second central directory record was not found")
	}
	secondCentral := secondSearchStart + secondRelative
	firstLocalOffset := binary.LittleEndian.Uint32(archiveBytes[firstCentral+42 : firstCentral+46])
	binary.LittleEndian.PutUint32(archiveBytes[secondCentral+42:secondCentral+46], firstLocalOffset)

	if _, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes))); !errors.Is(err, ErrInvalidArchive) {
		t.Fatalf("Parse(overlapping local member records) error = %v, want ErrInvalidArchive", err)
	}
}

func TestParseRejectsCorruptCRCAndTruncatedMember(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:archive member integrity")
	descriptor := descriptorFor("payload/integrity.bin", data)
	manifest := marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor})
	tests := []struct {
		name   string
		mutate func(*testing.T, []byte)
	}{
		{
			name: "central CRC mismatch",
			mutate: func(t *testing.T, archiveBytes []byte) {
				central := findCentralHeader(t, archiveBytes, descriptor.Path)
				crc := binary.LittleEndian.Uint32(archiveBytes[central+16 : central+20])
				binary.LittleEndian.PutUint32(archiveBytes[central+16:central+20], crc^1)
			},
		},
		{
			name: "member declares shorter compressed stream",
			mutate: func(t *testing.T, archiveBytes []byte) {
				central := findCentralHeader(t, archiveBytes, descriptor.Path)
				compressedSize := binary.LittleEndian.Uint32(archiveBytes[central+20 : central+24])
				if compressedSize < 2 {
					t.Fatalf("compressed size = %d, want at least 2", compressedSize)
				}
				binary.LittleEndian.PutUint32(archiveBytes[central+20:central+24], compressedSize-1)
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			archiveBytes := makeArchive(t, manifest, []zipMember{{name: descriptor.Path, data: data}})
			test.mutate(t, archiveBytes)
			candidate, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
			if candidate != nil {
				t.Fatalf("Parse(damaged member) returned a candidate in state %q", candidate.State())
			}
			if !errors.Is(err, ErrInvalidArchive) {
				t.Fatalf("Parse(damaged member) error = %v, want ErrInvalidArchive", err)
			}
		})
	}
}

func TestParseRejectsMalformedCentralDirectoryDeclarations(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:central directory")
	descriptor := descriptorFor("payload/directory.bin", data)
	manifest := marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor})
	tests := []struct {
		name   string
		mutate func(*testing.T, []byte)
	}{
		{
			name: "entry count exceeds actual records",
			mutate: func(t *testing.T, archiveBytes []byte) {
				end := findEndRecord(t, archiveBytes)
				count := binary.LittleEndian.Uint16(archiveBytes[end+10 : end+12])
				binary.LittleEndian.PutUint16(archiveBytes[end+10:end+12], count+1)
			},
		},
		{
			name: "central directory offset outside archive",
			mutate: func(t *testing.T, archiveBytes []byte) {
				end := findEndRecord(t, archiveBytes)
				binary.LittleEndian.PutUint32(archiveBytes[end+16:end+20], uint32(len(archiveBytes)+1))
			},
		},
		{
			name: "member local header offset outside archive",
			mutate: func(t *testing.T, archiveBytes []byte) {
				central := findCentralHeader(t, archiveBytes, descriptor.Path)
				binary.LittleEndian.PutUint32(archiveBytes[central+42:central+46], uint32(len(archiveBytes)+1))
			},
		},
		{
			name: "member starts on another disk",
			mutate: func(t *testing.T, archiveBytes []byte) {
				central := findCentralHeader(t, archiveBytes, descriptor.Path)
				binary.LittleEndian.PutUint16(archiveBytes[central+34:central+36], 1)
			},
		},
		{
			name: "central directory size is truncated",
			mutate: func(t *testing.T, archiveBytes []byte) {
				end := findEndRecord(t, archiveBytes)
				size := binary.LittleEndian.Uint32(archiveBytes[end+12 : end+16])
				if size == 0 {
					t.Fatal("central directory size is zero")
				}
				binary.LittleEndian.PutUint32(archiveBytes[end+12:end+16], size-1)
			},
		},
		{
			name: "central record extra length exceeds directory",
			mutate: func(t *testing.T, archiveBytes []byte) {
				central := findCentralHeader(t, archiveBytes, descriptor.Path)
				binary.LittleEndian.PutUint16(archiveBytes[central+30:central+32], ^uint16(0))
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			archiveBytes := makeArchive(t, manifest, []zipMember{{name: descriptor.Path, data: data}})
			test.mutate(t, archiveBytes)
			candidate, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
			if candidate != nil {
				t.Fatalf("Parse(malformed central directory) returned a candidate in state %q", candidate.State())
			}
			if !errors.Is(err, ErrInvalidArchive) {
				t.Fatalf("Parse(malformed central directory) error = %v, want ErrInvalidArchive", err)
			}
		})
	}
}

func TestParseRejectsMalformedAndMemberZIP64CentralExtras(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:strict central extras")
	descriptor := descriptorFor("payload/central-extra.bin", data)
	manifest := marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor})
	tests := []struct {
		name         string
		centralExtra []byte
		zip64Offset  bool
	}{
		{
			name:         "malformed central extra length",
			centralExtra: []byte{0x34, 0x12, 0x08, 0x00, 0x01},
		},
		{
			name:        "duplicate member ZIP64 offset fields",
			zip64Offset: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			archiveBytes := makeArchive(t, manifest, []zipMember{{name: descriptor.Path, data: data}})
			if test.zip64Offset {
				central := findCentralHeader(t, archiveBytes, descriptor.Path)
				localOffset := binary.LittleEndian.Uint32(archiveBytes[central+42 : central+46])
				binary.LittleEndian.PutUint32(archiveBytes[central+42:central+46], ^uint32(0))
				extra := makeZIP64LocalOffsetExtra(localOffset)
				test.centralExtra = append(append([]byte(nil), extra...), extra...)
			}
			archiveBytes = addCentralExtra(t, archiveBytes, descriptor.Path, test.centralExtra)
			assertZIPReaderCanReadPayload(t, archiveBytes, descriptor.Path, data)

			candidate, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
			if candidate != nil {
				t.Fatalf("Parse(%s) returned a candidate in state %q", test.name, candidate.State())
			}
			if !errors.Is(err, ErrInvalidArchive) {
				t.Fatalf("Parse(%s) error = %v, want ErrInvalidArchive", test.name, err)
			}
		})
	}
}

func TestParseAcceptsZIP64DirectoryAndRejectsMalformedZIP64Length(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:zip64 directory")
	descriptor := descriptorFor("payload/zip64.bin", data)
	manifest := marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor})
	archiveBytes := makeZIP64Archive(t, makeArchive(t, manifest, []zipMember{{name: descriptor.Path, data: data}}))

	candidate, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		t.Fatalf("Parse(valid ZIP64 synthetic archive) error = %v", err)
	}
	if candidate.State() != StateQuarantined {
		t.Fatalf("Parse(valid ZIP64 synthetic archive) state = %q, want %q", candidate.State(), StateQuarantined)
	}

	end := findEndRecord(t, archiveBytes)
	zip64End := end - 20 - 56
	binary.LittleEndian.PutUint64(archiveBytes[zip64End+4:zip64End+12], 43)
	failedCandidate, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if failedCandidate != nil {
		t.Fatalf("Parse(malformed ZIP64 end record) returned a candidate in state %q", failedCandidate.State())
	}
	if !errors.Is(err, ErrInvalidArchive) {
		t.Fatalf("Parse(malformed ZIP64 end record) error = %v, want ErrInvalidArchive", err)
	}
}

func patchMemberFlags(t *testing.T, archiveBytes []byte, name string, flags uint16, local, central bool) {
	t.Helper()
	if local {
		header := findLocalHeader(t, archiveBytes, name)
		current := binary.LittleEndian.Uint16(archiveBytes[header+6 : header+8])
		binary.LittleEndian.PutUint16(archiveBytes[header+6:header+8], current|flags)
	}
	if central {
		header := findCentralHeader(t, archiveBytes, name)
		current := binary.LittleEndian.Uint16(archiveBytes[header+8 : header+10])
		binary.LittleEndian.PutUint16(archiveBytes[header+8:header+10], current|flags)
	}
}

func addCentralExtra(t *testing.T, archiveBytes []byte, name string, extra []byte) []byte {
	t.Helper()
	central := findCentralHeader(t, archiveBytes, name)
	nameLength := int(binary.LittleEndian.Uint16(archiveBytes[central+28 : central+30]))
	extraLength := int(binary.LittleEndian.Uint16(archiveBytes[central+30 : central+32]))
	insertion := central + zipCentralDirectoryHeaderLength + nameLength + extraLength
	updated := make([]byte, len(archiveBytes)+len(extra))
	copy(updated, archiveBytes[:insertion])
	copy(updated[insertion:], extra)
	copy(updated[insertion+len(extra):], archiveBytes[insertion:])
	binary.LittleEndian.PutUint16(updated[central+30:central+32], uint16(extraLength+len(extra)))
	end := findEndRecord(t, updated)
	directorySize := binary.LittleEndian.Uint32(updated[end+12 : end+16])
	binary.LittleEndian.PutUint32(updated[end+12:end+16], directorySize+uint32(len(extra)))
	return updated
}

func makeZIP64LocalOffsetExtra(offset uint32) []byte {
	extra := make([]byte, 12)
	binary.LittleEndian.PutUint16(extra[0:2], 0x0001)
	binary.LittleEndian.PutUint16(extra[2:4], 8)
	binary.LittleEndian.PutUint64(extra[4:12], uint64(offset))
	return extra
}

func findLocalHeader(t *testing.T, archiveBytes []byte, name string) int {
	t.Helper()
	return findNamedHeader(t, archiveBytes, []byte{0x50, 0x4b, 0x03, 0x04}, 26, 28, 30, name)
}

type changingReaderAt struct {
	first []byte
	later []byte
	calls int
}

func (reader *changingReaderAt) ReadAt(destination []byte, offset int64) (int, error) {
	reader.calls++
	source := reader.first
	if reader.calls > 1 {
		source = reader.later
	}
	if offset < 0 || offset >= int64(len(source)) {
		return 0, io.EOF
	}
	read := copy(destination, source[int(offset):])
	if read != len(destination) {
		return read, io.EOF
	}
	return read, nil
}

func findCentralHeader(t *testing.T, archiveBytes []byte, name string) int {
	t.Helper()
	return findNamedHeader(t, archiveBytes, []byte{0x50, 0x4b, 0x01, 0x02}, 28, 30, 46, name)
}

func findDataDescriptor(t *testing.T, archiveBytes []byte, name string) int {
	t.Helper()
	local := findLocalHeader(t, archiveBytes, name)
	central := findCentralHeader(t, archiveBytes, name)
	flags := binary.LittleEndian.Uint16(archiveBytes[local+6 : local+8])
	if flags&zipDataDescriptorFlag == 0 {
		t.Fatal("ZIP member does not use a data descriptor")
	}
	nameLength := int(binary.LittleEndian.Uint16(archiveBytes[local+26 : local+28]))
	extraLength := int(binary.LittleEndian.Uint16(archiveBytes[local+28 : local+30]))
	compressedSize := int(binary.LittleEndian.Uint32(archiveBytes[central+20 : central+24]))
	descriptorOffset := local + int(zipLocalFileHeaderLength) + nameLength + extraLength + compressedSize
	if descriptorOffset+12 > len(archiveBytes) {
		t.Fatal("ZIP data descriptor is truncated")
	}
	if binary.LittleEndian.Uint32(archiveBytes[descriptorOffset:descriptorOffset+4]) == 0x08074b50 &&
		binary.LittleEndian.Uint32(archiveBytes[descriptorOffset+4:descriptorOffset+8]) == binary.LittleEndian.Uint32(archiveBytes[central+16:central+20]) {
		descriptorOffset += 4
	}
	return descriptorOffset
}

func findNamedHeader(t *testing.T, archiveBytes, signature []byte, nameLengthOffset, extraLengthOffset, fixedLength int, name string) int {
	t.Helper()
	for search := 0; search < len(archiveBytes); {
		relative := bytes.Index(archiveBytes[search:], signature)
		if relative < 0 {
			break
		}
		header := search + relative
		search = header + len(signature)
		if header+fixedLength > len(archiveBytes) {
			continue
		}
		nameLength := int(binary.LittleEndian.Uint16(archiveBytes[header+nameLengthOffset : header+nameLengthOffset+2]))
		extraLength := int(binary.LittleEndian.Uint16(archiveBytes[header+extraLengthOffset : header+extraLengthOffset+2]))
		if nameLength != len(name) || header+fixedLength+nameLength+extraLength > len(archiveBytes) {
			continue
		}
		if string(archiveBytes[header+fixedLength:header+fixedLength+nameLength]) == name {
			return header
		}
	}
	t.Fatalf("ZIP header for %q was not found", name)
	return -1
}

func findEndRecord(t *testing.T, archiveBytes []byte) int {
	t.Helper()
	signature := []byte{0x50, 0x4b, 0x05, 0x06}
	end := bytes.LastIndex(archiveBytes, signature)
	if end < 0 || end+22 > len(archiveBytes) {
		t.Fatal("ZIP end record was not found")
	}
	commentLength := int(binary.LittleEndian.Uint16(archiveBytes[end+20 : end+22]))
	if end+22+commentLength != len(archiveBytes) {
		t.Fatal("ZIP end record comment length does not match archive")
	}
	return end
}

func assertZIPReaderCanReadPayload(t *testing.T, archiveBytes []byte, name string, want []byte) {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		t.Fatalf("zip.NewReader(mismatched local header) error = %v, want accepted central directory", err)
	}
	for _, file := range reader.File {
		if file.Name != name {
			continue
		}
		body, err := file.Open()
		if err != nil {
			t.Fatalf("zip.File.Open(%q) error = %v, want readable payload", name, err)
		}
		got, readErr := io.ReadAll(body)
		closeErr := body.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("reading zip member %q returned read error %v and close error %v, want valid payload", name, readErr, closeErr)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("zip member %q = %q, want %q", name, got, want)
		}
		return
	}
	t.Fatalf("zip.NewReader() did not return member %q", name)
}

func makeZIP64Archive(t *testing.T, archiveBytes []byte) []byte {
	t.Helper()
	end := findEndRecord(t, archiveBytes)
	entries := binary.LittleEndian.Uint16(archiveBytes[end+10 : end+12])
	directorySize := binary.LittleEndian.Uint32(archiveBytes[end+12 : end+16])
	directoryOffset := binary.LittleEndian.Uint32(archiveBytes[end+16 : end+20])
	zip64EndOffset := len(archiveBytes[:end])

	zip64End := make([]byte, 56)
	binary.LittleEndian.PutUint32(zip64End[0:4], 0x06064b50)
	binary.LittleEndian.PutUint64(zip64End[4:12], 44)
	binary.LittleEndian.PutUint16(zip64End[12:14], 45)
	binary.LittleEndian.PutUint16(zip64End[14:16], 45)
	binary.LittleEndian.PutUint64(zip64End[24:32], uint64(entries))
	binary.LittleEndian.PutUint64(zip64End[32:40], uint64(entries))
	binary.LittleEndian.PutUint64(zip64End[40:48], uint64(directorySize))
	binary.LittleEndian.PutUint64(zip64End[48:56], uint64(directoryOffset))

	locator := make([]byte, 20)
	binary.LittleEndian.PutUint32(locator[0:4], 0x07064b50)
	binary.LittleEndian.PutUint64(locator[8:16], uint64(zip64EndOffset))
	binary.LittleEndian.PutUint32(locator[16:20], 1)

	classicEnd := append([]byte(nil), archiveBytes[end:]...)
	binary.LittleEndian.PutUint16(classicEnd[8:10], ^uint16(0))
	binary.LittleEndian.PutUint16(classicEnd[10:12], ^uint16(0))
	binary.LittleEndian.PutUint32(classicEnd[12:16], ^uint32(0))
	binary.LittleEndian.PutUint32(classicEnd[16:20], ^uint32(0))

	result := append([]byte(nil), archiveBytes[:end]...)
	result = append(result, zip64End...)
	result = append(result, locator...)
	result = append(result, classicEnd...)
	return result
}

func TestParseRejectsHostilePaths(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:hostile path")
	unsafePaths := []string{
		"../escape.bin",
		"/payload/escape.bin",
		"payload/../escape.bin",
		`payload\escape.bin`,
		"C:/payload/escape.bin",
		"payload/CON.txt",
		"payload/Lpt9.bin",
		"payload/file:stream.bin",
		"payload/.hidden.bin",
		"payload/trailing.",
		"payload/na\u00efve.bin",
		"payload/a/b.bin",
		"payload/" + strings.Repeat("a", MaxPayloadNameBytes+1),
	}
	for _, path := range unsafePaths {
		t.Run(path, func(t *testing.T) {
			descriptor := descriptorFor(path, data)
			archiveBytes := makeArchive(t, marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor}), []zipMember{{name: "payload/safe.bin", data: data}})
			if _, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes))); !errors.Is(err, ErrUnsafePath) {
				t.Fatalf("Parse(path %q) error = %v, want ErrUnsafePath", path, err)
			}
		})
	}
}

func TestParseRejectsArchiveMemberPathAndTypeAttacks(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:member attack")
	descriptor := descriptorFor("payload/member.bin", data)
	manifest := marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor})
	tests := []struct {
		name    string
		members []zipMember
		wantErr error
	}{
		{
			name:    "zip traversal path",
			members: []zipMember{{name: "../escape.bin", data: data}},
			wantErr: ErrUnsafePath,
		},
		{
			name:    "unlisted member",
			members: []zipMember{{name: descriptor.Path, data: data}, {name: "payload/extra.bin", data: data}},
			wantErr: ErrUnlistedMember,
		},
		{
			name:    "missing member",
			members: nil,
			wantErr: ErrMissingMember,
		},
		{
			name:    "symlink member",
			members: []zipMember{{name: descriptor.Path, data: data, mode: os.ModeSymlink | 0o777}},
			wantErr: ErrSpecialMember,
		},
		{
			name:    "DOS reparse point member",
			members: []zipMember{{name: descriptor.Path, data: data, dosReparse: true}},
			wantErr: ErrSpecialMember,
		},
		{
			name:    "duplicate zip path",
			members: []zipMember{{name: descriptor.Path, data: data}, {name: descriptor.Path, data: data}},
			wantErr: ErrDuplicateMember,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			archiveBytes := makeArchive(t, manifest, test.members)
			if _, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes))); !errors.Is(err, test.wantErr) {
				t.Fatalf("Parse() error = %v, want %v", err, test.wantErr)
			}
		})
	}
}

func TestParseRejectsDuplicateCaseFoldedPathsAndPayloadMismatch(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:payload binding")
	descriptor := descriptorFor("payload/state.bin", data)
	upperDescriptor := descriptorFor("payload/STATE.BIN", data)
	wrongData := []byte("BHG-F13-SYNTHETIC:changed payload")

	tests := []struct {
		name     string
		manifest []byte
		members  []zipMember
		wantErr  error
	}{
		{
			name:     "manifest paths collide on Windows",
			manifest: marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor, upperDescriptor}),
			members:  []zipMember{{name: descriptor.Path, data: data}, {name: upperDescriptor.Path, data: data}},
			wantErr:  ErrDuplicateMember,
		},
		{
			name:     "payload digest mismatch",
			manifest: marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor}),
			members:  []zipMember{{name: descriptor.Path, data: wrongData}},
			wantErr:  ErrMemberMismatch,
		},
		{
			name:     "payload size mismatch",
			manifest: marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor}),
			members:  []zipMember{{name: descriptor.Path, data: wrongData}},
			wantErr:  ErrMemberMismatch,
		},
	}
	// Make the size mismatch distinct from the digest mismatch.
	shortDescriptor := descriptor
	shortDescriptor.Size--
	tests[2].manifest = marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{shortDescriptor})
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			archiveBytes := makeArchive(t, test.manifest, test.members)
			if _, err := Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes))); !errors.Is(err, test.wantErr) {
				t.Fatalf("Parse() error = %v, want %v", err, test.wantErr)
			}
		})
	}
}

func TestParseRejectsProposedArchiveBounds(t *testing.T) {
	data := []byte("BHG-F13-SYNTHETIC:bounded")
	descriptor := descriptorFor("payload/bounded.bin", data)
	manifest := marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{descriptor})
	tests := []struct {
		name    string
		archive []byte
		wantErr error
	}{
		{
			name:    "manifest byte limit",
			archive: makeArchive(t, bytes.Repeat([]byte(" "), int(MaxManifestBytes)+1), nil),
			wantErr: ErrManifestTooLarge,
		},
		{
			name:    "zip entry count limit",
			archive: makeTooManyEntryArchive(t),
			wantErr: ErrTooManyEntries,
		},
		{
			name:    "declared entry limit",
			archive: makeArchive(t, marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{{Path: descriptor.Path, Size: MaxEntryBytes + 1, SHA256: descriptor.SHA256}}), []zipMember{{name: descriptor.Path, data: data}}),
			wantErr: ErrEntryTooLarge,
		},
		{
			name:    "declared total payload limit",
			archive: makeArchive(t, marshalManifest(t, ProposedSchemaVersion, []EntryDescriptor{{Path: "payload/a.bin", Size: MaxEntryBytes, SHA256: descriptor.SHA256}, {Path: "payload/b.bin", Size: MaxEntryBytes, SHA256: descriptor.SHA256}, {Path: "payload/c.bin", Size: 1, SHA256: descriptor.SHA256}}), []zipMember{{name: "payload/a.bin", data: data}, {name: "payload/b.bin", data: data}, {name: "payload/c.bin", data: data}}),
			wantErr: ErrTotalPayloadTooLarge,
		},
		{
			name:    "actual expanded member limit",
			archive: makeArchive(t, manifest, []zipMember{{name: descriptor.Path, data: bytes.Repeat([]byte("x"), int(MaxEntryBytes)+1)}}),
			wantErr: ErrEntryTooLarge,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := Parse(bytes.NewReader(test.archive), int64(len(test.archive))); !errors.Is(err, test.wantErr) {
				t.Fatalf("Parse() error = %v, want %v", err, test.wantErr)
			}
		})
	}
}

func FuzzParseQuarantinesOrRejectsBoundedInput(f *testing.F) {
	f.Add([]byte(nil))
	f.Add([]byte("not a ZIP archive"))
	f.Add([]byte{0x50, 0x4b, 0x03, 0x04})
	f.Add([]byte{0x50, 0x4b, 0x01, 0x02})

	payload := []byte("BHG-F13-SYNTHETIC:fuzz-seed")
	descriptor := descriptorFor("payload/fuzz-seed.bin", payload)
	manifest, err := json.Marshal(Manifest{SchemaVersion: ProposedSchemaVersion, Entries: []EntryDescriptor{descriptor}})
	if err != nil {
		f.Fatalf("json.Marshal(fuzz seed manifest) error = %v", err)
	}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	manifestWriter, err := writer.Create(ManifestName)
	if err != nil {
		f.Fatalf("zip.Writer.Create(%q) error = %v", ManifestName, err)
	}
	if _, err := manifestWriter.Write(manifest); err != nil {
		f.Fatalf("write fuzz seed manifest error = %v", err)
	}
	payloadWriter, err := writer.Create(descriptor.Path)
	if err != nil {
		f.Fatalf("zip.Writer.Create(%q) error = %v", descriptor.Path, err)
	}
	if _, err := payloadWriter.Write(payload); err != nil {
		f.Fatalf("write fuzz seed payload error = %v", err)
	}
	if err := writer.Close(); err != nil {
		f.Fatalf("zip.Writer.Close(fuzz seed) error = %v", err)
	}
	f.Add(buffer.Bytes())

	f.Fuzz(func(t *testing.T, data []byte) {
		if int64(len(data)) > MaxArchiveBytes {
			t.Skip()
		}
		candidate, err := Parse(bytes.NewReader(data), int64(len(data)))
		if err == nil && candidate.State() != StateQuarantined {
			t.Fatalf("Parse(%d-byte fuzz input) state = %q, want %q when parsing succeeds", len(data), candidate.State(), StateQuarantined)
		}
	})
}

func makeTooManyEntryArchive(t *testing.T) []byte {
	t.Helper()
	data := []byte("BHG-F13-SYNTHETIC:many")
	entries := make([]EntryDescriptor, 0, MaxPayloadEntries+1)
	members := make([]zipMember, 0, MaxPayloadEntries+1)
	for index := 0; index < MaxPayloadEntries+1; index++ {
		path := fmt.Sprintf("payload/item-%02d.bin", index)
		entries = append(entries, descriptorFor(path, data))
		members = append(members, zipMember{name: path, data: data})
	}
	return makeArchive(t, marshalManifest(t, ProposedSchemaVersion, entries), members)
}

func makeArchive(t *testing.T, manifest []byte, members []zipMember) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	if manifest != nil {
		writeMember(t, writer, zipMember{name: ManifestName, data: manifest})
	}
	for _, member := range members {
		writeMember(t, writer, member)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("zip.Writer.Close() error = %v", err)
	}
	return buffer.Bytes()
}

func writeMember(t *testing.T, writer *zip.Writer, member zipMember) {
	t.Helper()
	method := uint16(zip.Deflate)
	if member.stored {
		method = zip.Store
	}
	header := &zip.FileHeader{Name: member.name, Method: method}
	mode := member.mode
	if mode == 0 {
		mode = 0o600
	}
	header.SetMode(mode)
	if member.dosReparse {
		header.CreatorVersion = header.CreatorVersion&0xff | 11<<8 // NTFS creator.
		header.ExternalAttrs = header.ExternalAttrs&0xffff0000 | zipDOSReparsePointAttribute
	}
	file, err := writer.CreateHeader(header)
	if err != nil {
		t.Fatalf("zip.Writer.CreateHeader(%q) error = %v", member.name, err)
	}
	if _, err := file.Write(member.data); err != nil {
		t.Fatalf("zip member write %q error = %v", member.name, err)
	}
}

func descriptorFor(path string, data []byte) EntryDescriptor {
	digest := sha256.Sum256(data)
	return EntryDescriptor{Path: path, Size: uint64(len(data)), SHA256: hex.EncodeToString(digest[:])}
}

func marshalManifest(t *testing.T, schemaVersion int, entries []EntryDescriptor) []byte {
	t.Helper()
	data, err := json.Marshal(Manifest{SchemaVersion: schemaVersion, Entries: entries})
	if err != nil {
		t.Fatalf("json.Marshal(manifest) error = %v", err)
	}
	return data
}
