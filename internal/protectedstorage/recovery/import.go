package recovery

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"

	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
)

var ErrPortableArchiveInvalid = errors.New("portable archive does not match the authenticated recovery envelope")

// PortableArchiveCandidate holds an authenticated envelope result and an
// encrypted database copy for a later read-only quarantine verifier. It is
// never an activation token. Call Close as soon as verification completes.
type PortableArchiveCandidate struct {
	ArchiveID                string `json:"archive_id"`
	VaultID                  string `json:"vault_id"`
	Generation               uint64 `json:"generation"`
	ArchiveSHA256            string `json:"archive_sha256"`
	VaultPayloadSHA256       string `json:"vault_payload_sha256"`
	State                    string `json:"state"`
	DeletionCheckpointStatus string `json:"deletion_checkpoint_status"`
	ActivationAllowed        bool   `json:"activation_allowed"`
	EncryptedPayload         []byte `json:"-"`
	VaultKey                 []byte `json:"-"`
	closed                   bool
}

// InspectPortableArchive parses one bounded archive, requires exactly the
// portable database and recovery-envelope entries, checks the payload digest,
// and unwraps the vault key in memory. It does not open the database, contact a
// freshness authority, write a quarantine file, or authorize activation.
func InspectPortableArchive(reader io.ReaderAt, archiveSize int64, recoveryKey []byte) (*PortableArchiveCandidate, error) {
	parsed, err := protectedarchive.Parse(reader, archiveSize)
	if err != nil {
		return nil, err
	}
	defer parsed.Close()
	if parsed.State() != protectedarchive.StateQuarantined {
		return nil, ErrPortableArchiveInvalid
	}
	manifest := parsed.Manifest()
	entries := parsed.Entries()
	defer func() {
		for index := range entries {
			wipe(entries[index].Data)
		}
	}()
	if manifest.SchemaVersion != protectedarchive.ProposedSchemaVersion || len(manifest.Entries) != 2 || len(entries) != 2 ||
		entries[0].Path != portableEnvelopeEntry || entries[1].Path != portableDatabaseEntry ||
		manifest.Entries[0].Path != portableEnvelopeEntry || manifest.Entries[1].Path != portableDatabaseEntry ||
		len(entries[0].Data) == 0 || len(entries[1].Data) == 0 {
		return nil, ErrPortableArchiveInvalid
	}

	payloadDigest := sha256.Sum256(entries[1].Data)
	payloadSHA256 := hex.EncodeToString(payloadDigest[:])
	envelope, err := ParseEnvelope(entries[0].Data)
	if err != nil {
		return nil, err
	}
	binding := Binding{
		ArchiveID: envelope.ArchiveID, VaultID: envelope.VaultID,
		Generation: envelope.Generation, VaultPayloadSHA256: payloadSHA256,
	}
	if envelope.VaultPayloadSHA256 != payloadSHA256 {
		return nil, ErrEnvelopeBinding
	}
	vaultKey, err := OpenEnvelope(recoveryKey, envelope, binding)
	if err != nil {
		return nil, err
	}
	defer wipe(vaultKey)
	if len(vaultKey) != VaultKeyBytes {
		return nil, ErrEnvelopeAuthentication
	}

	return &PortableArchiveCandidate{
		ArchiveID: envelope.ArchiveID, VaultID: envelope.VaultID, Generation: envelope.Generation,
		ArchiveSHA256: parsed.ArchiveSHA256(), VaultPayloadSHA256: payloadSHA256,
		State: string(protectedarchive.StateQuarantined), DeletionCheckpointStatus: "not-qualified",
		ActivationAllowed: false, EncryptedPayload: append([]byte(nil), entries[1].Data...),
		VaultKey: append([]byte(nil), vaultKey...),
	}, nil
}

// Close wipes sensitive in-memory copies and makes this candidate unavailable.
func (candidate *PortableArchiveCandidate) Close() {
	if candidate == nil || candidate.closed {
		return
	}
	wipe(candidate.EncryptedPayload)
	wipe(candidate.VaultKey)
	candidate.EncryptedPayload = nil
	candidate.VaultKey = nil
	candidate.State = "unavailable"
	candidate.ActivationAllowed = false
	candidate.closed = true
}
