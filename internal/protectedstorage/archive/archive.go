// Package archive parses a proposed synthetic v1 restore-archive format.
//
// The format and limits below are engineering candidates for owner review; they
// are not a selected portable-export contract or a qualified product vault.
// Parsing is read-only and bounded. A Candidate stays quarantined, and its
// SHA-256 checks detect accidental mismatch only: they do not authenticate an
// archive, verify its origin, or prove rollback resistance. A future restore
// flow must still verify authenticated metadata, the database, key, schema,
// history, and an independent current deletion checkpoint before activation.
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
	"reflect"
	"sort"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	ProposedSchemaVersion = 1
	ManifestName          = "manifest.json"

	// These conservative candidate limits are not owner-adopted product values.
	MaxArchiveBytes      int64  = 32 << 20
	MaxManifestBytes     uint64 = 64 << 10
	MaxPayloadEntries           = 16
	MaxEntryBytes        uint64 = 8 << 20
	MaxTotalPayloadBytes uint64 = 16 << 20
	MaxPayloadNameBytes         = 128
)

const (
	zipDOSReparsePointAttribute uint32 = 0x00000400
	zipEncryptionFlags          uint16 = 0x2041
	zipDataDescriptorFlag       uint16 = 1 << 3
	zipUTF8Flag                 uint16 = 1 << 11
	zipDeflateOptionFlags       uint16 = 1<<1 | 1<<2

	zipEndRecordSignature               uint32 = 0x06054b50
	zip64EndRecordSignature             uint32 = 0x06064b50
	zip64LocatorSignature               uint32 = 0x07064b50
	zipLocalFileHeaderSignature         uint32 = 0x04034b50
	zipCentralDirectorySignature        uint32 = 0x02014b50
	zipCentralDirectoryDigitalSignature uint32 = 0x05054b50
	zipEndRecordLength                         = 22
	zipEndRecordMaxCommentLength               = 1<<16 - 1
	zip64LocatorLength                         = 20
	zip64EndRecordMinimumLength                = 56
	zipLocalFileHeaderLength                   = 30
	zipCentralDirectoryHeaderLength            = 46
)

type State string

const StateQuarantined State = "quarantined"

var (
	ErrInvalidArchive           = errors.New("archive is invalid")
	ErrArchiveTooLarge          = errors.New("archive exceeds the proposed size limit")
	ErrManifestMissing          = errors.New("archive manifest is missing")
	ErrManifestTooLarge         = errors.New("archive manifest exceeds the proposed size limit")
	ErrInvalidManifest          = errors.New("archive manifest is invalid")
	ErrUnsupportedSchemaVersion = errors.New("archive manifest schema version is unsupported")
	ErrTooManyEntries           = errors.New("archive has too many payload entries")
	ErrEntryTooLarge            = errors.New("archive payload entry exceeds the proposed size limit")
	ErrTotalPayloadTooLarge     = errors.New("archive payload exceeds the proposed total size limit")
	ErrUnsafePath               = errors.New("archive contains an unsafe payload path")
	ErrDuplicateMember          = errors.New("archive contains duplicate member names")
	ErrSpecialMember            = errors.New("archive contains a non-regular member")
	ErrUnsupportedCompression   = errors.New("archive uses unsupported compression or encryption")
	ErrUnlistedMember           = errors.New("archive contains a member not listed in the manifest")
	ErrMissingMember            = errors.New("archive is missing a manifest-listed member")
	ErrMemberMismatch           = errors.New("archive member does not match its manifest descriptor")
)

// Manifest contains only non-sensitive technical names and integrity metadata.
type Manifest struct {
	SchemaVersion int               `json:"schema_version"`
	Entries       []EntryDescriptor `json:"entries"`
}

// EntryDescriptor binds one flat synthetic payload member to its declared size
// and content digest. The digest is not an authentication proof.
type EntryDescriptor struct {
	Path   string `json:"path"`
	Size   uint64 `json:"size"`
	SHA256 string `json:"sha256"`
}

// PayloadEntry is returned as a defensive copy for a later read-only restore
// verifier. It must not be treated as activated or trusted product state.
type PayloadEntry struct {
	Path string
	Data []byte
}

// Candidate is a fully parsed but still quarantined in-memory archive. The
// parser never extracts files or opens a database.
type Candidate struct {
	manifest      Manifest
	entries       []PayloadEntry
	archiveSHA256 string
	closed        bool
}

type zipRecordRange struct {
	start int64
	end   int64
}

// Parse reads and validates a proposed v1 ZIP candidate from a bounded
// ReaderAt. The only root member is manifest.json; all other regular files must
// be flat payload/<opaque-name> members listed in the manifest. It snapshots
// the bounded input first so every validation step observes identical bytes.
// Call Candidate.Close after the payload copies are no longer needed.
func Parse(reader io.ReaderAt, archiveSize int64) (*Candidate, error) {
	if isNilReaderAt(reader) || archiveSize <= 0 {
		return nil, ErrInvalidArchive
	}
	if archiveSize > MaxArchiveBytes {
		return nil, ErrArchiveTooLarge
	}
	archiveBytes, ok := readZIPAt(reader, 0, int(archiveSize))
	if !ok {
		return nil, fmt.Errorf("%w: archive bytes could not be read", ErrInvalidArchive)
	}
	defer wipeArchiveBytes(archiveBytes)
	archiveDigest := sha256.Sum256(archiveBytes)
	snapshot := bytes.NewReader(archiveBytes)
	directoryRecords, err := validateZIPDirectory(snapshot, archiveSize)
	if err != nil {
		return nil, err
	}

	archive, err := zip.NewReader(snapshot, archiveSize)
	if err != nil {
		return nil, fmt.Errorf("%w: ZIP directory could not be read", ErrInvalidArchive)
	}
	if directoryRecords != uint64(len(archive.File)) {
		return nil, fmt.Errorf("%w: ZIP directory record count is inconsistent", ErrInvalidArchive)
	}
	if len(archive.File) == 0 {
		return nil, ErrManifestMissing
	}
	if len(archive.File) > MaxPayloadEntries+1 {
		return nil, ErrTooManyEntries
	}

	files := make(map[string]*zip.File, len(archive.File))
	var manifestFile *zip.File
	for _, file := range archive.File {
		if file == nil {
			return nil, ErrInvalidArchive
		}
		if file.Name != ManifestName && !validPayloadPath(file.Name) {
			return nil, ErrUnsafePath
		}
		folded := strings.ToLower(file.Name)
		if _, exists := files[folded]; exists {
			return nil, ErrDuplicateMember
		}
		if !isRegularMember(file) {
			return nil, ErrSpecialMember
		}
		if file.Flags&zipEncryptionFlags != 0 || !supportedZIPFlags(file.Method, file.Flags) || (file.Method != zip.Store && file.Method != zip.Deflate) {
			return nil, ErrUnsupportedCompression
		}
		if file.CompressedSize64 > uint64(archiveSize) {
			return nil, ErrInvalidArchive
		}
		if file.Name == ManifestName {
			if file.UncompressedSize64 > MaxManifestBytes {
				return nil, ErrManifestTooLarge
			}
			manifestFile = file
		} else if file.UncompressedSize64 > MaxEntryBytes {
			return nil, ErrEntryTooLarge
		}
		files[folded] = file
	}
	if manifestFile == nil {
		return nil, ErrManifestMissing
	}

	manifestBytes, err := readMember(manifestFile, MaxManifestBytes, ErrManifestTooLarge)
	if err != nil {
		return nil, err
	}
	manifest, err := parseManifest(manifestBytes)
	if err != nil {
		return nil, err
	}
	if len(files)-1 > len(manifest.Entries) {
		return nil, ErrUnlistedMember
	}
	if len(files)-1 < len(manifest.Entries) {
		return nil, ErrMissingMember
	}

	entries := make([]PayloadEntry, 0, len(manifest.Entries))
	for _, descriptor := range manifest.Entries {
		file, exists := files[strings.ToLower(descriptor.Path)]
		if !exists {
			return nil, ErrMissingMember
		}
		if file.Name != descriptor.Path || file.UncompressedSize64 != descriptor.Size {
			return nil, ErrMemberMismatch
		}
		data, err := readMember(file, MaxEntryBytes, ErrEntryTooLarge)
		if err != nil {
			return nil, err
		}
		if uint64(len(data)) != descriptor.Size {
			return nil, ErrMemberMismatch
		}
		digest := sha256.Sum256(data)
		if hex.EncodeToString(digest[:]) != descriptor.SHA256 {
			return nil, ErrMemberMismatch
		}
		entries = append(entries, PayloadEntry{Path: descriptor.Path, Data: data})
	}

	return &Candidate{
		manifest:      cloneManifest(manifest),
		entries:       entries,
		archiveSHA256: hex.EncodeToString(archiveDigest[:]),
	}, nil
}

func supportedZIPFlags(method, flags uint16) bool {
	allowed := zipDataDescriptorFlag | zipUTF8Flag
	if method == zip.Deflate {
		allowed |= zipDeflateOptionFlags
	}
	if flags&^allowed != 0 {
		return false
	}
	return true
}

// validateZIPDirectory checks the end record's directory declarations against
// the physical central-directory records. archive/zip tolerates an incorrect
// base offset when it can find a valid header at offset zero; requiring the
// declared region to match its records keeps malformed declarations quarantined.
func validateZIPDirectory(reader io.ReaderAt, archiveSize int64) (uint64, error) {
	const maxEndRecordSearch = zipEndRecordLength + zipEndRecordMaxCommentLength
	searchLength := int64(maxEndRecordSearch)
	if searchLength > archiveSize {
		searchLength = archiveSize
	}
	tail := make([]byte, int(searchLength))
	if n, err := reader.ReadAt(tail, archiveSize-searchLength); err != nil || n != len(tail) {
		return 0, fmt.Errorf("%w: ZIP end record could not be read", ErrInvalidArchive)
	}
	endIndex := findZIPEndRecord(tail)
	if endIndex < 0 {
		return 0, fmt.Errorf("%w: ZIP end record or comment is malformed", ErrInvalidArchive)
	}
	endOffset := archiveSize - searchLength + int64(endIndex)
	end := tail[endIndex:]

	diskNumber := binary.LittleEndian.Uint16(end[4:6])
	directoryDisk := binary.LittleEndian.Uint16(end[6:8])
	if diskNumber != 0 || directoryDisk != 0 {
		return 0, fmt.Errorf("%w: multi-disk ZIP archives are unsupported", ErrInvalidArchive)
	}
	entriesOnDisk := uint64(binary.LittleEndian.Uint16(end[8:10]))
	entryCount := uint64(binary.LittleEndian.Uint16(end[10:12]))
	directorySize := uint64(binary.LittleEndian.Uint32(end[12:16]))
	directoryOffset := uint64(binary.LittleEndian.Uint32(end[16:20]))
	directoryEndOffset := endOffset

	if entryCount == 0xffff || directorySize == 0xffffffff || directoryOffset == 0xffffffff {
		var err error
		entriesOnDisk, entryCount, directorySize, directoryOffset, directoryEndOffset, err = readZIP64Directory(reader, archiveSize, endOffset)
		if err != nil {
			return 0, err
		}
	} else if entriesOnDisk != entryCount {
		return 0, fmt.Errorf("%w: split ZIP directory is unsupported", ErrInvalidArchive)
	}

	if entryCount > uint64(MaxPayloadEntries+1) {
		return 0, ErrTooManyEntries
	}
	if directorySize > uint64(archiveSize) || directoryOffset > uint64(archiveSize) {
		return 0, fmt.Errorf("%w: ZIP directory bounds exceed the archive", ErrInvalidArchive)
	}
	if directoryEndOffset < 0 || directorySize > uint64(directoryEndOffset) {
		return 0, fmt.Errorf("%w: ZIP directory ends before the archive", ErrInvalidArchive)
	}
	directoryStart := directoryEndOffset - int64(directorySize)
	if directoryStart < int64(directoryOffset) {
		return 0, fmt.Errorf("%w: ZIP directory offset is outside the archive", ErrInvalidArchive)
	}
	baseOffset := directoryStart - int64(directoryOffset)
	if baseOffset < 0 || baseOffset > archiveSize {
		return 0, fmt.Errorf("%w: ZIP directory base offset is invalid", ErrInvalidArchive)
	}
	directoryEnd := directoryEndOffset
	cursor := directoryStart
	localRanges := make([]zipRecordRange, 0, entryCount)
	for index := uint64(0); index < entryCount; index++ {
		header, ok := readZIPAt(reader, cursor, zipCentralDirectoryHeaderLength)
		if !ok || binary.LittleEndian.Uint32(header[:4]) != zipCentralDirectorySignature {
			return 0, fmt.Errorf("%w: ZIP central directory record %d is malformed", ErrInvalidArchive, index)
		}
		if binary.LittleEndian.Uint16(header[34:36]) != 0 {
			return 0, fmt.Errorf("%w: multi-disk ZIP members are unsupported", ErrInvalidArchive)
		}
		nameLength := uint64(binary.LittleEndian.Uint16(header[28:30]))
		extraLength := uint64(binary.LittleEndian.Uint16(header[30:32]))
		commentLength := uint64(binary.LittleEndian.Uint16(header[32:34]))
		recordLength := uint64(zipCentralDirectoryHeaderLength) + nameLength + extraLength + commentLength
		if recordLength > uint64(directoryEnd-cursor) {
			return 0, fmt.Errorf("%w: ZIP central directory record %d exceeds its declared region", ErrInvalidArchive, index)
		}
		centralName, ok := readZIPAt(reader, cursor+zipCentralDirectoryHeaderLength, int(nameLength))
		if !ok {
			return 0, fmt.Errorf("%w: ZIP central directory name %d is truncated", ErrInvalidArchive, index)
		}
		centralExtraOffset := cursor + zipCentralDirectoryHeaderLength + int64(nameLength)
		centralExtra, ok := readZIPAt(reader, centralExtraOffset, int(extraLength))
		if !ok {
			return 0, fmt.Errorf("%w: ZIP central directory extra data %d is truncated", ErrInvalidArchive, index)
		}
		localHeaderOffset, ok := zipLocalHeaderOffset(header, centralExtra)
		if !ok {
			return 0, fmt.Errorf("%w: ZIP local header offset %d is malformed", ErrInvalidArchive, index)
		}
		localRange, err := validateLocalZIPHeader(reader, archiveSize, directoryStart, baseOffset, localHeaderOffset, header, centralName)
		if err != nil {
			return 0, err
		}
		localRanges = append(localRanges, localRange)
		cursor += int64(recordLength)
	}
	if cursor < directoryEnd {
		remaining := uint64(directoryEnd - cursor)
		if remaining < 6 {
			return 0, fmt.Errorf("%w: ZIP central directory has an incomplete digital signature", ErrInvalidArchive)
		}
		digitalSignature, ok := readZIPAt(reader, cursor, 6)
		if !ok || binary.LittleEndian.Uint32(digitalSignature[:4]) != zipCentralDirectoryDigitalSignature {
			return 0, fmt.Errorf("%w: ZIP central directory has undeclared trailing bytes", ErrInvalidArchive)
		}
		signatureLength := uint64(binary.LittleEndian.Uint16(digitalSignature[4:6]))
		if signatureLength != remaining-6 {
			return 0, fmt.Errorf("%w: ZIP central directory signature length is malformed", ErrInvalidArchive)
		}
		cursor = directoryEnd
	}
	if cursor != directoryEnd {
		return 0, fmt.Errorf("%w: ZIP central directory size does not match its records", ErrInvalidArchive)
	}
	sort.Slice(localRanges, func(left, right int) bool {
		return localRanges[left].start < localRanges[right].start
	})
	for index := 1; index < len(localRanges); index++ {
		if localRanges[index].start < localRanges[index-1].end {
			return 0, fmt.Errorf("%w: ZIP local member records overlap", ErrInvalidArchive)
		}
	}
	return entryCount, nil
}

// zipLocalHeaderOffset validates all central extra-field boundaries and rejects
// member ZIP64 records. The proposed archive cap keeps member offsets below
// the 32-bit sentinel; ZIP64 is supported only for the archive directory.
func zipLocalHeaderOffset(centralHeader, centralExtra []byte) (uint64, bool) {
	if !validZIPExtra(centralExtra) {
		return 0, false
	}
	localOffset := binary.LittleEndian.Uint32(centralHeader[42:46])
	if localOffset == ^uint32(0) {
		return 0, false
	}
	for offset := 0; offset < len(centralExtra); {
		tag := binary.LittleEndian.Uint16(centralExtra[offset : offset+2])
		fieldSize := int(binary.LittleEndian.Uint16(centralExtra[offset+2 : offset+4]))
		fieldStart := offset + 4
		if tag == 0x0001 {
			return 0, false
		}
		offset = fieldStart + fieldSize
	}
	return uint64(localOffset), true
}

func validateLocalZIPHeader(reader io.ReaderAt, archiveSize, directoryStart, baseOffset int64, localHeaderOffset uint64, centralHeader, centralName []byte) (zipRecordRange, error) {
	invalid := func(reason string) (zipRecordRange, error) {
		return zipRecordRange{}, fmt.Errorf("%w: %s", ErrInvalidArchive, reason)
	}
	if localHeaderOffset > uint64(archiveSize) {
		return invalid("ZIP local header offset exceeds the archive")
	}
	localOffset := baseOffset + int64(localHeaderOffset)
	if localOffset < 0 || localOffset > directoryStart-zipLocalFileHeaderLength {
		return invalid("ZIP local header overlaps the central directory")
	}
	localHeader, ok := readZIPAt(reader, localOffset, zipLocalFileHeaderLength)
	if !ok || binary.LittleEndian.Uint32(localHeader[:4]) != zipLocalFileHeaderSignature {
		return invalid("ZIP local file header is missing or malformed")
	}
	if binary.LittleEndian.Uint16(localHeader[6:8]) != binary.LittleEndian.Uint16(centralHeader[8:10]) || binary.LittleEndian.Uint16(localHeader[8:10]) != binary.LittleEndian.Uint16(centralHeader[10:12]) {
		return invalid("ZIP local and central flags or compression method differ")
	}
	localNameLength := uint64(binary.LittleEndian.Uint16(localHeader[26:28]))
	localExtraLength := uint64(binary.LittleEndian.Uint16(localHeader[28:30]))
	if localNameLength != uint64(len(centralName)) {
		return invalid("ZIP local and central filenames differ")
	}
	localNameOffset := localOffset + zipLocalFileHeaderLength
	localName, ok := readZIPAt(reader, localNameOffset, int(localNameLength))
	if !ok || !bytes.Equal(localName, centralName) {
		return invalid("ZIP local and central filenames differ")
	}
	localExtraOffset := localNameOffset + int64(localNameLength)
	localExtra, ok := readZIPAt(reader, localExtraOffset, int(localExtraLength))
	if !ok || !validZIPExtra(localExtra) {
		return invalid("ZIP local extra data is malformed")
	}
	dataOffset := localExtraOffset + int64(localExtraLength)
	if dataOffset > directoryStart {
		return invalid("ZIP local header data overlaps the central directory")
	}

	centralCompressedSize := binary.LittleEndian.Uint32(centralHeader[20:24])
	centralUncompressedSize := binary.LittleEndian.Uint32(centralHeader[24:28])
	if centralCompressedSize == ^uint32(0) || centralUncompressedSize == ^uint32(0) {
		return invalid("ZIP64 member sizes are not supported by the proposed bounded format")
	}
	localCRC := binary.LittleEndian.Uint32(localHeader[14:18])
	localCompressedSize := binary.LittleEndian.Uint32(localHeader[18:22])
	localUncompressedSize := binary.LittleEndian.Uint32(localHeader[22:26])
	centralCRC := binary.LittleEndian.Uint32(centralHeader[16:20])
	flags := binary.LittleEndian.Uint16(centralHeader[8:10])
	if flags&zipDataDescriptorFlag == 0 {
		if localCRC != centralCRC || localCompressedSize != centralCompressedSize || localUncompressedSize != centralUncompressedSize {
			return invalid("ZIP local and central CRC or sizes differ")
		}
	} else if !allZeroZIPLocalSizes(localCRC, localCompressedSize, localUncompressedSize) &&
		(localCRC != centralCRC || localCompressedSize != centralCompressedSize || localUncompressedSize != centralUncompressedSize) {
		return invalid("ZIP local and central CRC or sizes differ")
	}

	dataEnd := dataOffset + int64(centralCompressedSize)
	if dataEnd < dataOffset || dataEnd > directoryStart {
		return invalid("ZIP member data overlaps the central directory")
	}
	recordEnd := dataEnd
	if flags&zipDataDescriptorFlag != 0 {
		var descriptorErr error
		recordEnd, descriptorErr = validateZIPDataDescriptor(reader, dataEnd, directoryStart, centralCRC, centralCompressedSize, centralUncompressedSize)
		if descriptorErr != nil {
			return invalid("ZIP data descriptor does not match the central directory")
		}
	}
	return zipRecordRange{start: localOffset, end: recordEnd}, nil
}

func validZIPExtra(extra []byte) bool {
	for offset := 0; offset < len(extra); {
		if len(extra)-offset < 4 {
			return false
		}
		fieldSize := int(binary.LittleEndian.Uint16(extra[offset+2 : offset+4]))
		fieldEnd := offset + 4 + fieldSize
		if fieldEnd > len(extra) {
			return false
		}
		offset = fieldEnd
	}
	return true
}

func allZeroZIPLocalSizes(crc, compressedSize, uncompressedSize uint32) bool {
	return crc == 0 && compressedSize == 0 && uncompressedSize == 0
}

func validateZIPDataDescriptor(reader io.ReaderAt, offset, directoryStart int64, crc, compressedSize, uncompressedSize uint32) (int64, error) {
	if offset < 0 || offset > directoryStart-12 {
		return 0, ErrInvalidArchive
	}
	plain, ok := readZIPAt(reader, offset, 12)
	if ok && binary.LittleEndian.Uint32(plain[0:4]) == crc && binary.LittleEndian.Uint32(plain[4:8]) == compressedSize && binary.LittleEndian.Uint32(plain[8:12]) == uncompressedSize {
		return offset + 12, nil
	}
	if offset > directoryStart-16 {
		return 0, ErrInvalidArchive
	}
	signed, ok := readZIPAt(reader, offset, 16)
	if !ok || binary.LittleEndian.Uint32(signed[0:4]) != 0x08074b50 || binary.LittleEndian.Uint32(signed[4:8]) != crc || binary.LittleEndian.Uint32(signed[8:12]) != compressedSize || binary.LittleEndian.Uint32(signed[12:16]) != uncompressedSize {
		return 0, ErrInvalidArchive
	}
	return offset + 16, nil
}

func findZIPEndRecord(data []byte) int {
	for index := len(data) - zipEndRecordLength; index >= 0; index-- {
		if binary.LittleEndian.Uint32(data[index:index+4]) != zipEndRecordSignature {
			continue
		}
		commentLength := int(binary.LittleEndian.Uint16(data[index+20 : index+22]))
		if index+zipEndRecordLength+commentLength == len(data) {
			return index
		}
	}
	return -1
}

func readZIP64Directory(reader io.ReaderAt, archiveSize, endOffset int64) (uint64, uint64, uint64, uint64, int64, error) {
	invalid := func(reason string) (uint64, uint64, uint64, uint64, int64, error) {
		return 0, 0, 0, 0, 0, fmt.Errorf("%w: %s", ErrInvalidArchive, reason)
	}
	locatorOffset := endOffset - zip64LocatorLength
	locator, ok := readZIPAt(reader, locatorOffset, zip64LocatorLength)
	if !ok || binary.LittleEndian.Uint32(locator[:4]) != zip64LocatorSignature {
		return invalid("ZIP64 locator is missing or malformed")
	}
	if binary.LittleEndian.Uint32(locator[4:8]) != 0 || binary.LittleEndian.Uint32(locator[16:20]) != 1 {
		return invalid("multi-disk ZIP64 archives are unsupported")
	}
	zip64Offset := binary.LittleEndian.Uint64(locator[8:16])
	if zip64Offset > uint64(archiveSize) || zip64Offset > uint64(^uint64(0)>>1) {
		return invalid("ZIP64 end record offset is outside the archive")
	}
	zip64EndOffset := int64(zip64Offset)
	header, ok := readZIPAt(reader, zip64EndOffset, zip64EndRecordMinimumLength)
	if !ok || binary.LittleEndian.Uint32(header[:4]) != zip64EndRecordSignature {
		return invalid("ZIP64 end record is missing or malformed")
	}
	recordSize := binary.LittleEndian.Uint64(header[4:12])
	if locatorOffset < 0 || zip64EndOffset > locatorOffset || locatorOffset-zip64EndOffset < 12 || recordSize < uint64(zip64EndRecordMinimumLength-12) || recordSize > uint64(archiveSize) || recordSize+12 != uint64(locatorOffset-zip64EndOffset) {
		return invalid("ZIP64 end record length is malformed")
	}
	if binary.LittleEndian.Uint32(header[16:20]) != 0 || binary.LittleEndian.Uint32(header[20:24]) != 0 {
		return invalid("multi-disk ZIP64 archives are unsupported")
	}
	entriesOnDisk := binary.LittleEndian.Uint64(header[24:32])
	entryCount := binary.LittleEndian.Uint64(header[32:40])
	if entriesOnDisk != entryCount {
		return invalid("split ZIP64 directory is unsupported")
	}
	directorySize := binary.LittleEndian.Uint64(header[40:48])
	directoryOffset := binary.LittleEndian.Uint64(header[48:56])
	return entriesOnDisk, entryCount, directorySize, directoryOffset, zip64EndOffset, nil
}

func readZIPAt(reader io.ReaderAt, offset int64, length int) ([]byte, bool) {
	if offset < 0 || length < 0 {
		return nil, false
	}
	data := make([]byte, length)
	n, err := reader.ReadAt(data, offset)
	return data, err == nil && n == length
}

// State is always StateQuarantined. This package has no activation operation.
func (candidate *Candidate) State() State {
	if candidate == nil || candidate.closed {
		return "unavailable"
	}
	return StateQuarantined
}

// ArchiveSHA256 returns the digest of the exact bounded archive snapshot used
// to build this candidate. It is an identity aid, not an authentication proof.
func (candidate *Candidate) ArchiveSHA256() string {
	if candidate == nil || candidate.closed {
		return ""
	}
	return candidate.archiveSHA256
}

// Manifest returns a defensive copy of the validated, non-sensitive manifest.
func (candidate *Candidate) Manifest() Manifest {
	if candidate == nil || candidate.closed {
		return Manifest{}
	}
	return cloneManifest(candidate.manifest)
}

// Entries returns defensive payload copies for a later read-only quarantine
// verifier. Callers cannot mutate the retained candidate by editing a result.
func (candidate *Candidate) Entries() []PayloadEntry {
	if candidate == nil || candidate.closed {
		return nil
	}
	entries := make([]PayloadEntry, len(candidate.entries))
	for index, entry := range candidate.entries {
		entries[index] = PayloadEntry{Path: entry.Path, Data: append([]byte(nil), entry.Data...)}
	}
	return entries
}

// Close wipes this candidate's retained payload copies and makes its accessors
// return unavailable values. It is safe to call more than once.
func (candidate *Candidate) Close() {
	if candidate == nil || candidate.closed {
		return
	}
	for index := range candidate.entries {
		wipeArchiveBytes(candidate.entries[index].Data)
		candidate.entries[index].Data = nil
	}
	candidate.entries = nil
	candidate.manifest = Manifest{}
	candidate.archiveSHA256 = ""
	candidate.closed = true
}

func parseManifest(data []byte) (Manifest, error) {
	if len(data) == 0 || uint64(len(data)) > MaxManifestBytes {
		return Manifest{}, ErrManifestTooLarge
	}
	root, err := decodeObject(data, "schema_version", "entries")
	if err != nil {
		return Manifest{}, err
	}
	var schemaVersion int
	if err := strictjson.Decode(root["schema_version"], &schemaVersion); err != nil {
		return Manifest{}, fmt.Errorf("%w: schema_version must be an integer", ErrInvalidManifest)
	}
	if schemaVersion != ProposedSchemaVersion {
		return Manifest{}, ErrUnsupportedSchemaVersion
	}

	var rawEntries []json.RawMessage
	if err := strictjson.Decode(root["entries"], &rawEntries); err != nil {
		return Manifest{}, fmt.Errorf("%w: entries must be an array", ErrInvalidManifest)
	}
	if len(rawEntries) == 0 {
		return Manifest{}, fmt.Errorf("%w: entries must not be empty", ErrInvalidManifest)
	}
	if len(rawEntries) > MaxPayloadEntries {
		return Manifest{}, ErrTooManyEntries
	}

	manifest := Manifest{SchemaVersion: schemaVersion, Entries: make([]EntryDescriptor, 0, len(rawEntries))}
	seenPaths := make(map[string]struct{}, len(rawEntries))
	var totalSize uint64
	for _, rawEntry := range rawEntries {
		fields, err := decodeRawObject(rawEntry, "path", "size", "sha256")
		if err != nil {
			return Manifest{}, err
		}
		var descriptor EntryDescriptor
		if err := strictjson.Decode(fields["path"], &descriptor.Path); err != nil {
			return Manifest{}, fmt.Errorf("%w: path must be a string", ErrInvalidManifest)
		}
		if err := strictjson.Decode(fields["size"], &descriptor.Size); err != nil {
			return Manifest{}, fmt.Errorf("%w: size must be an unsigned integer", ErrInvalidManifest)
		}
		if err := strictjson.Decode(fields["sha256"], &descriptor.SHA256); err != nil {
			return Manifest{}, fmt.Errorf("%w: sha256 must be a string", ErrInvalidManifest)
		}
		if !validPayloadPath(descriptor.Path) {
			return Manifest{}, ErrUnsafePath
		}
		if descriptor.Size == 0 || descriptor.Size > MaxEntryBytes {
			return Manifest{}, ErrEntryTooLarge
		}
		if descriptor.Size > MaxTotalPayloadBytes-totalSize {
			return Manifest{}, ErrTotalPayloadTooLarge
		}
		if !validSHA256(descriptor.SHA256) {
			return Manifest{}, fmt.Errorf("%w: sha256 must be lower-case hexadecimal", ErrInvalidManifest)
		}
		foldedPath := strings.ToLower(descriptor.Path)
		if _, exists := seenPaths[foldedPath]; exists {
			return Manifest{}, ErrDuplicateMember
		}
		seenPaths[foldedPath] = struct{}{}
		totalSize += descriptor.Size
		manifest.Entries = append(manifest.Entries, descriptor)
	}
	return manifest, nil
}

func decodeObject(data []byte, fields ...string) (map[string]json.RawMessage, error) {
	var object map[string]json.RawMessage
	if err := strictjson.Decode(data, &object); err != nil || object == nil {
		return nil, fmt.Errorf("%w: expected JSON object", ErrInvalidManifest)
	}
	return validateObjectFields(object, fields...)
}

func decodeRawObject(data json.RawMessage, fields ...string) (map[string]json.RawMessage, error) {
	var object map[string]json.RawMessage
	if err := strictjson.Decode(data, &object); err != nil || object == nil {
		return nil, fmt.Errorf("%w: expected entry object", ErrInvalidManifest)
	}
	return validateObjectFields(object, fields...)
}

func validateObjectFields(object map[string]json.RawMessage, expected ...string) (map[string]json.RawMessage, error) {
	allowed := make(map[string]struct{}, len(expected))
	for _, field := range expected {
		allowed[field] = struct{}{}
	}
	for field := range object {
		if _, exists := allowed[field]; !exists {
			return nil, fmt.Errorf("%w: unknown manifest field", ErrInvalidManifest)
		}
	}
	if len(object) != len(allowed) {
		return nil, fmt.Errorf("%w: required manifest field is missing", ErrInvalidManifest)
	}
	return object, nil
}

func readMember(file *zip.File, maxBytes uint64, tooLarge error) ([]byte, error) {
	if file.UncompressedSize64 > maxBytes {
		return nil, tooLarge
	}
	reader, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("%w: ZIP member could not be opened", ErrInvalidArchive)
	}
	data, readErr := io.ReadAll(io.LimitReader(reader, int64(maxBytes)+1))
	closeErr := reader.Close()
	if readErr != nil || closeErr != nil {
		return nil, fmt.Errorf("%w: ZIP member could not be read", ErrInvalidArchive)
	}
	if uint64(len(data)) > maxBytes {
		return nil, tooLarge
	}
	if uint64(len(data)) != file.UncompressedSize64 {
		return nil, ErrInvalidArchive
	}
	return data, nil
}

func validPayloadPath(value string) bool {
	const prefix = "payload/"
	if len(value) <= len(prefix) || len(value) > len(prefix)+MaxPayloadNameBytes || !strings.HasPrefix(value, prefix) {
		return false
	}
	name := value[len(prefix):]
	if strings.ContainsAny(name, "/\\:") || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return false
	}
	for index, character := range name {
		isAlpha := character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z'
		isDigit := character >= '0' && character <= '9'
		if index == 0 && !isAlpha && !isDigit {
			return false
		}
		if !isAlpha && !isDigit && character != '.' && character != '_' && character != '-' {
			return false
		}
	}
	base := strings.ToUpper(strings.SplitN(name, ".", 2)[0])
	switch base {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return false
	}
	return true
}

func validSHA256(value string) bool {
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func cloneManifest(manifest Manifest) Manifest {
	manifest.Entries = append([]EntryDescriptor(nil), manifest.Entries...)
	return manifest
}

func isNilReaderAt(reader io.ReaderAt) bool {
	if reader == nil {
		return true
	}
	value := reflect.ValueOf(reader)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

func isRegularMember(file *zip.File) bool {
	switch file.CreatorVersion >> 8 {
	case 0, 11, 14: // FAT, NTFS, and VFAT creator systems.
		return file.ExternalAttrs&zipDOSReparsePointAttribute == 0 && file.Mode().IsRegular()
	case 3, 19: // Unix and macOS creator systems.
		return file.Mode().IsRegular()
	default:
		return false
	}
}
