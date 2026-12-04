package archive

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// Build writes a bounded v1 candidate archive from already-encrypted payloads.
// It does not authenticate the archive or authorize restore. Parse the result
// before any later use, and keep the candidate quarantined until the separate
// owner, key, and freshness checks pass.
func Build(entries []PayloadEntry) ([]byte, error) {
	if len(entries) == 0 {
		return nil, ErrManifestMissing
	}
	if len(entries) > MaxPayloadEntries {
		return nil, ErrTooManyEntries
	}

	snapshot := make([]PayloadEntry, len(entries))
	defer func() {
		for index := range snapshot {
			for byteIndex := range snapshot[index].Data {
				snapshot[index].Data[byteIndex] = 0
			}
		}
	}()
	descriptors := make([]EntryDescriptor, len(entries))
	seen := make(map[string]struct{}, len(entries))
	var totalSize uint64
	for index, entry := range entries {
		if !validPayloadPath(entry.Path) {
			return nil, ErrUnsafePath
		}
		folded := strings.ToLower(entry.Path)
		if _, exists := seen[folded]; exists {
			return nil, ErrDuplicateMember
		}
		seen[folded] = struct{}{}
		if len(entry.Data) == 0 || uint64(len(entry.Data)) > MaxEntryBytes {
			return nil, ErrEntryTooLarge
		}
		if uint64(len(entry.Data)) > MaxTotalPayloadBytes-totalSize {
			return nil, ErrTotalPayloadTooLarge
		}
		snapshot[index] = PayloadEntry{Path: entry.Path, Data: append([]byte(nil), entry.Data...)}
		digest := sha256.Sum256(snapshot[index].Data)
		descriptors[index] = EntryDescriptor{
			Path: entry.Path, Size: uint64(len(entry.Data)), SHA256: hex.EncodeToString(digest[:]),
		}
		totalSize += uint64(len(entry.Data))
	}
	sort.Slice(snapshot, func(left, right int) bool { return snapshot[left].Path < snapshot[right].Path })
	sort.Slice(descriptors, func(left, right int) bool { return descriptors[left].Path < descriptors[right].Path })

	manifest, err := json.Marshal(Manifest{SchemaVersion: ProposedSchemaVersion, Entries: descriptors})
	if err != nil || uint64(len(manifest)) > MaxManifestBytes {
		return nil, ErrManifestTooLarge
	}
	var archiveBytes bytes.Buffer
	writer := zip.NewWriter(&archiveBytes)
	writeMember := func(name string, data []byte) error {
		header := &zip.FileHeader{Name: name, Method: zip.Store}
		header.SetMode(0o600)
		header.SetModTime(time.Date(1980, time.January, 1, 0, 0, 0, 0, time.UTC))
		member, err := writer.CreateHeader(header)
		if err != nil {
			return err
		}
		_, err = member.Write(data)
		return err
	}
	if err := writeMember(ManifestName, manifest); err != nil {
		_ = writer.Close()
		wipeArchiveBytes(archiveBytes.Bytes())
		return nil, ErrInvalidArchive
	}
	for _, entry := range snapshot {
		if err := writeMember(entry.Path, entry.Data); err != nil {
			_ = writer.Close()
			wipeArchiveBytes(archiveBytes.Bytes())
			return nil, ErrInvalidArchive
		}
	}
	if err := writer.Close(); err != nil {
		wipeArchiveBytes(archiveBytes.Bytes())
		return nil, ErrInvalidArchive
	}
	if int64(archiveBytes.Len()) > MaxArchiveBytes {
		wipeArchiveBytes(archiveBytes.Bytes())
		return nil, ErrArchiveTooLarge
	}
	result := append([]byte(nil), archiveBytes.Bytes()...)
	wipeArchiveBytes(archiveBytes.Bytes())
	return result, nil
}

func wipeArchiveBytes(value []byte) {
	for index := range value {
		value[index] = 0
	}
}
