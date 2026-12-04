package archive

import "io"

type DeletionCheckpointState string

const DeletionCheckpointNotChecked DeletionCheckpointState = "not_checked"

// SyntheticRestorePreview is a read-only summary of a parsed synthetic
// archive. It identifies the exact input bytes and lists payload metadata
// without exposing payload contents. It does not authenticate the archive,
// open a database, check key or deletion state, or authorize activation.
type SyntheticRestorePreview struct {
	State         State `json:"state"`
	SchemaVersion int   `json:"schema_version"`
	ArchiveBytes  int64 `json:"archive_bytes"`
	// DeletionCheckpointState stays not_checked because archive parsing has no
	// independent witness provider. A claim carried by the archive is not authority.
	DeletionCheckpointState DeletionCheckpointState `json:"deletion_checkpoint_state"`
	// ActivationAllowed remains false in this quarantine-only package.
	ActivationAllowed bool `json:"activation_allowed"`
	// ArchiveSHA256 fingerprints the exact input bytes, not their origin.
	ArchiveSHA256 string `json:"archive_sha256"`
	// PayloadDigestsVerified means entry bytes matched their manifest hashes;
	// it does not authenticate who created the archive.
	PayloadDigestsVerified bool                           `json:"payload_digests_verified"`
	PayloadEntryCount      int                            `json:"payload_entry_count"`
	PayloadBytes           uint64                         `json:"payload_bytes"`
	Entries                []SyntheticRestorePreviewEntry `json:"entries"`
}

// SyntheticRestorePreviewEntry contains only the manifest path, declared size,
// and payload digest for one synthetic archive member.
type SyntheticRestorePreviewEntry struct {
	Path   string `json:"path"`
	Size   uint64 `json:"size"`
	SHA256 string `json:"sha256"`
}

// BuildSyntheticRestorePreview parses one bounded synthetic archive and
// returns only quarantine metadata. The preview remains quarantined and has
// no activation or filesystem side effect.
func BuildSyntheticRestorePreview(reader io.ReaderAt, archiveSize int64) (*SyntheticRestorePreview, error) {
	candidate, err := Parse(reader, archiveSize)
	if err != nil {
		return nil, err
	}
	defer candidate.Close()

	manifest := candidate.Manifest()
	entries := make([]SyntheticRestorePreviewEntry, 0, len(manifest.Entries))
	var payloadBytes uint64
	for _, descriptor := range manifest.Entries {
		if payloadBytes > MaxTotalPayloadBytes || descriptor.Size > MaxTotalPayloadBytes-payloadBytes {
			return nil, ErrTotalPayloadTooLarge
		}
		payloadBytes += descriptor.Size
		entries = append(entries, SyntheticRestorePreviewEntry{
			Path:   descriptor.Path,
			Size:   descriptor.Size,
			SHA256: descriptor.SHA256,
		})
	}

	return &SyntheticRestorePreview{
		State:                   candidate.State(),
		SchemaVersion:           manifest.SchemaVersion,
		ArchiveBytes:            archiveSize,
		DeletionCheckpointState: DeletionCheckpointNotChecked,
		ActivationAllowed:       false,
		ArchiveSHA256:           candidate.archiveSHA256,
		PayloadDigestsVerified:  true,
		PayloadEntryCount:       len(entries),
		PayloadBytes:            payloadBytes,
		Entries:                 entries,
	}, nil
}
