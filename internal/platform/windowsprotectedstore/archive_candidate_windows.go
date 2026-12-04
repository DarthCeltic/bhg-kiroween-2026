//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
	"golang.org/x/sys/windows"
)

const archiveVaultDatabaseEntry = "payload/store.db"

// ArchiveVaultCandidatePreview reports the result of opening one exact archive
// payload read-only with the service-owned vault key. It is validation metadata
// only: archive origin, deletion state, owner approval, and activation are not
// established by this preview.
type ArchiveVaultCandidatePreview struct {
	ArchiveSHA256              string    `json:"archive_sha256"`
	QuarantineID               string    `json:"quarantine_id"`
	DatabaseSHA256             string    `json:"database_sha256"`
	DatabaseBytes              int64     `json:"database_bytes"`
	QuarantinedAt              time.Time `json:"quarantined_at"`
	State                      string    `json:"state"`
	DatabaseIntegrity          string    `json:"database_integrity"`
	EngineVersion              string    `json:"engine_version"`
	SchemaVersion              int       `json:"schema_version"`
	StoreRevision              uint64    `json:"store_revision"`
	ItemCount                  int       `json:"item_count"`
	ArchiveOriginAuthenticated bool      `json:"archive_origin_authenticated"`
	ContentClassification      string    `json:"content_classification"`
	DeletionCheckpointStatus   string    `json:"deletion_checkpoint_status"`
	OwnerReviewStatus          string    `json:"owner_review_status"`
	ActivationAllowed          bool      `json:"activation_allowed"`
	Blockers                   []string  `json:"blockers"`
}

type archiveVaultPayload struct {
	archiveSHA256  string
	quarantineID   string
	databaseSHA256 string
	data           []byte
}

// PreviewArchiveVaultCandidate validates a proposed archive payload with the
// LocalService-owned SQLCipher key and keeps the resulting copy in the fixed
// vault restore quarantine. It accepts only one payload at payload/store.db.
// The caller cannot provide a path, key, database handle, or owner identity.
func (opener *Opener) PreviewArchiveVaultCandidate(
	ctx context.Context,
	dataRoot string,
	candidate *protectedarchive.Candidate,
) (preview ArchiveVaultCandidatePreview, resultErr error) {
	if opener == nil || ctx == nil || ctx.Err() != nil {
		return ArchiveVaultCandidatePreview{}, privatepersonal.ErrUnavailable
	}
	payload, err := archiveVaultCandidatePayload(candidate)
	if err != nil {
		return ArchiveVaultCandidatePreview{}, err
	}
	defer wipe(payload.data)

	localBackupOperationMu.Lock()
	defer localBackupOperationMu.Unlock()
	releaseJournalLease, journal, err := acquireProtectedVaultSharedLease(ctx, dataRoot)
	if err != nil {
		return ArchiveVaultCandidatePreview{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, releaseJournalLease()) }()

	connector, vaultPath, err := opener.openVaultForBackup(ctx, dataRoot, journal)
	if err != nil {
		return ArchiveVaultCandidatePreview{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, connector.Close()) }()
	return previewArchiveVaultPayloadInQuarantine(ctx, connector, vaultPath, payload)
}

func archiveVaultCandidatePayload(candidate *protectedarchive.Candidate) (archiveVaultPayload, error) {
	if candidate == nil || candidate.State() != protectedarchive.StateQuarantined {
		return archiveVaultPayload{}, ErrBackupInvalid
	}
	manifest := candidate.Manifest()
	entries := candidate.Entries()
	if manifest.SchemaVersion != protectedarchive.ProposedSchemaVersion || len(manifest.Entries) != 1 || len(entries) != 1 ||
		manifest.Entries[0].Path != archiveVaultDatabaseEntry || entries[0].Path != archiveVaultDatabaseEntry {
		return archiveVaultPayload{}, fmt.Errorf("%w: archive must contain exactly one payload at %q", ErrBackupInvalid, archiveVaultDatabaseEntry)
	}
	data := entries[0].Data
	descriptor := manifest.Entries[0]
	if len(data) == 0 || uint64(len(data)) != descriptor.Size || descriptor.Size > protectedarchive.MaxEntryBytes {
		wipe(data)
		return archiveVaultPayload{}, ErrBackupInvalid
	}
	databaseDigest := sha256.Sum256(data)
	databaseSHA256 := hex.EncodeToString(databaseDigest[:])
	if descriptor.SHA256 != databaseSHA256 {
		wipe(data)
		return archiveVaultPayload{}, ErrBackupInvalid
	}
	archiveSHA256 := candidate.ArchiveSHA256()
	archiveDigest, err := hex.DecodeString(archiveSHA256)
	if err != nil || len(archiveDigest) != sha256.Size || strings.ToLower(archiveSHA256) != archiveSHA256 {
		wipe(data)
		return archiveVaultPayload{}, ErrBackupInvalid
	}
	return archiveVaultPayload{
		archiveSHA256:  archiveSHA256,
		quarantineID:   hex.EncodeToString(archiveDigest[:16]),
		databaseSHA256: databaseSHA256,
		data:           data,
	}, nil
}

func previewArchiveVaultCandidateInQuarantine(
	ctx context.Context,
	active *sqlcipher.Connector,
	vaultPath string,
	candidate *protectedarchive.Candidate,
) (ArchiveVaultCandidatePreview, error) {
	payload, err := archiveVaultCandidatePayload(candidate)
	if err != nil {
		return ArchiveVaultCandidatePreview{}, err
	}
	defer wipe(payload.data)
	return previewArchiveVaultPayloadInQuarantine(ctx, active, vaultPath, payload)
}

func previewArchiveVaultPayloadInQuarantine(
	ctx context.Context,
	active *sqlcipher.Connector,
	vaultPath string,
	payload archiveVaultPayload,
) (ArchiveVaultCandidatePreview, error) {
	if ctx == nil || active == nil {
		return ArchiveVaultCandidatePreview{}, privatepersonal.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return ArchiveVaultCandidatePreview{}, err
	}
	if strings.TrimSpace(vaultPath) != vaultPath || vaultPath == "" || !filepath.IsAbs(vaultPath) || filepath.Clean(vaultPath) != vaultPath {
		return ArchiveVaultCandidatePreview{}, ErrUnsafePath
	}
	if !validLocalBackupID(payload.quarantineID) || !validArchiveSHA256(payload.archiveSHA256) ||
		!validArchiveSHA256(payload.databaseSHA256) || len(payload.data) == 0 {
		return ArchiveVaultCandidatePreview{}, ErrBackupInvalid
	}
	if int64(len(payload.data)) > maxLocalBackupBytes {
		return ArchiveVaultCandidatePreview{}, ErrBackupInvalid
	}
	if err := ensureNormalDirectory(vaultPath); err != nil {
		return ArchiveVaultCandidatePreview{}, err
	}
	quarantineDirectory := filepath.Join(vaultPath, restoreQuarantineDirectoryName)
	if filepath.Dir(quarantineDirectory) != vaultPath || filepath.Base(quarantineDirectory) != restoreQuarantineDirectoryName {
		return ArchiveVaultCandidatePreview{}, ErrUnsafePath
	}
	if _, err := os.Lstat(quarantineDirectory); errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(quarantineDirectory, 0o700); err != nil {
			return ArchiveVaultCandidatePreview{}, fmt.Errorf("create protected restore quarantine: %w", err)
		}
	} else if err != nil {
		return ArchiveVaultCandidatePreview{}, fmt.Errorf("inspect protected restore quarantine: %w", err)
	}
	if err := ensureNormalDirectory(quarantineDirectory); err != nil {
		return ArchiveVaultCandidatePreview{}, err
	}
	if err := validateRestoreQuarantineInventory(quarantineDirectory); err != nil {
		return ArchiveVaultCandidatePreview{}, err
	}
	candidatePath := filepath.Join(quarantineDirectory, restoreCandidatePrefix+payload.quarantineID+".db")
	stagePath := filepath.Join(quarantineDirectory, restoreStagePrefix+payload.quarantineID+".db")
	if filepath.Dir(candidatePath) != quarantineDirectory || filepath.Dir(stagePath) != quarantineDirectory {
		return ArchiveVaultCandidatePreview{}, ErrUnsafePath
	}

	candidateExists, err := archiveCandidateFileMatches(candidatePath, payload)
	if err != nil {
		return ArchiveVaultCandidatePreview{}, err
	}
	if !candidateExists {
		stageExists, err := archiveCandidateFileMatches(stagePath, payload)
		if err != nil {
			return ArchiveVaultCandidatePreview{}, err
		}
		if !stageExists {
			if err := writeArchiveCandidateStage(ctx, stagePath, payload.data); err != nil {
				return ArchiveVaultCandidatePreview{}, err
			}
			if _, err := archiveCandidateFileMatches(stagePath, payload); err != nil {
				return ArchiveVaultCandidatePreview{}, err
			}
		}
		if _, err := inspectArchiveVaultDatabase(ctx, active, stagePath, payload); err != nil {
			return ArchiveVaultCandidatePreview{}, err
		}
		if err := ctx.Err(); err != nil {
			return ArchiveVaultCandidatePreview{}, err
		}
		stagePointer, err := windows.UTF16PtrFromString(stagePath)
		if err != nil {
			return ArchiveVaultCandidatePreview{}, ErrUnsafePath
		}
		candidatePointer, err := windows.UTF16PtrFromString(candidatePath)
		if err != nil {
			return ArchiveVaultCandidatePreview{}, ErrUnsafePath
		}
		if err := windows.MoveFileEx(stagePointer, candidatePointer, windows.MOVEFILE_WRITE_THROUGH); err != nil {
			return ArchiveVaultCandidatePreview{}, fmt.Errorf("publish read-only archive candidate without replacement: %w", err)
		}
	}
	if _, err := archiveCandidateFileMatches(candidatePath, payload); err != nil {
		return ArchiveVaultCandidatePreview{}, err
	}
	verified, err := inspectArchiveVaultDatabase(ctx, active, candidatePath, payload)
	if err != nil {
		return ArchiveVaultCandidatePreview{}, err
	}
	return ArchiveVaultCandidatePreview{
		ArchiveSHA256:              payload.archiveSHA256,
		QuarantineID:               payload.quarantineID,
		DatabaseSHA256:             payload.databaseSHA256,
		DatabaseBytes:              int64(len(payload.data)),
		QuarantinedAt:              time.Now().UTC(),
		State:                      "quarantined",
		DatabaseIntegrity:          "verified-read-only",
		EngineVersion:              verified.engineVersion,
		SchemaVersion:              verified.schemaVersion,
		StoreRevision:              uint64(verified.revision),
		ItemCount:                  int(verified.itemCount),
		ArchiveOriginAuthenticated: false,
		ContentClassification:      "unverified",
		DeletionCheckpointStatus:   "not-qualified",
		OwnerReviewStatus:          "not-approved",
		ActivationAllowed:          false,
		Blockers: []string{
			"Archive member digests verify bytes only; archive origin is not authenticated.",
			"The protected owner key verified this SQLCipher database, but the archive does not establish whether its contents are synthetic.",
			"An independent rollback-resistant deletion checkpoint is not qualified.",
			"The exact owner review and production restore activation path are not qualified.",
		},
	}, nil
}

func writeArchiveCandidateStage(ctx context.Context, path string, data []byte) error {
	if ctx == nil || len(data) == 0 {
		return privatepersonal.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create isolated archive restore candidate without replacement: %w", err)
	}
	written, writeErr := file.Write(data)
	if writeErr == nil && written != len(data) {
		writeErr = errors.New("archive restore candidate write was short")
	}
	if writeErr == nil {
		writeErr = ctx.Err()
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return fmt.Errorf("write isolated archive restore candidate: %w", err)
	}
	return verifyRegularSingleLink(path, false)
}

func archiveCandidateFileMatches(path string, payload archiveVaultPayload) (bool, error) {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("inspect quarantined archive candidate: %w", err)
	}
	if err := verifyRegularSingleLink(path, false); err != nil {
		return false, err
	}
	size, digest, err := hashLocalBackupFile(path)
	if err != nil || size != int64(len(payload.data)) || digest != payload.databaseSHA256 {
		return false, errors.Join(fmt.Errorf("%w: existing archive candidate differs from the exact preview", ErrBackupInvalid), err)
	}
	return true, nil
}

type archiveVaultDatabaseInspection struct {
	engineVersion string
	schemaVersion int
	revision      int64
	itemCount     int64
}

func inspectArchiveVaultDatabase(
	ctx context.Context,
	active *sqlcipher.Connector,
	path string,
	payload archiveVaultPayload,
) (inspection archiveVaultDatabaseInspection, resultErr error) {
	if ctx == nil || active == nil {
		return archiveVaultDatabaseInspection{}, privatepersonal.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return archiveVaultDatabaseInspection{}, err
	}
	if exists, err := archiveCandidateFileMatches(path, payload); err != nil || !exists {
		return archiveVaultDatabaseInspection{}, errors.Join(ErrBackupInvalid, err)
	}
	snapshot, err := active.OpenEncryptedSnapshot(path)
	if err != nil {
		return archiveVaultDatabaseInspection{}, fmt.Errorf("%w: open archive candidate read-only with the service-owned key: %v", ErrBackupInvalid, err)
	}
	database := sql.OpenDB(snapshot)
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	defer func() { resultErr = errors.Join(resultErr, database.Close(), snapshot.Close()) }()
	if _, err := database.ExecContext(ctx, "PRAGMA query_only=ON"); err != nil {
		return archiveVaultDatabaseInspection{}, fmt.Errorf("%w: set archive candidate query-only: %v", ErrBackupInvalid, err)
	}
	var queryOnly int
	if err := database.QueryRowContext(ctx, "PRAGMA query_only").Scan(&queryOnly); err != nil || queryOnly != 1 {
		return archiveVaultDatabaseInspection{}, fmt.Errorf("%w: archive candidate is not query-only: %v", ErrBackupInvalid, err)
	}
	engineVersion, err := verifyPrivatePersonalDatabase(ctx, database)
	if err != nil {
		return archiveVaultDatabaseInspection{}, errors.Join(fmt.Errorf("%w: verify archive candidate engine, schema, and integrity", ErrBackupInvalid), err)
	}
	var schemaVersion int
	var revision int64
	var itemCount int64
	if err := database.QueryRowContext(ctx, `SELECT schema_version, revision FROM bhg_private_personal_meta WHERE singleton = 1`).Scan(&schemaVersion, &revision); err != nil {
		return archiveVaultDatabaseInspection{}, fmt.Errorf("%w: read archive candidate metadata: %v", ErrBackupInvalid, err)
	}
	if err := database.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_continuity`).Scan(&itemCount); err != nil {
		return archiveVaultDatabaseInspection{}, fmt.Errorf("%w: count archive candidate items: %v", ErrBackupInvalid, err)
	}
	if schemaVersion < 1 || revision < 0 || itemCount < 0 || itemCount > maxRestoreItems {
		return archiveVaultDatabaseInspection{}, ErrBackupInvalid
	}
	if err := ctx.Err(); err != nil {
		return archiveVaultDatabaseInspection{}, err
	}
	return archiveVaultDatabaseInspection{
		engineVersion: engineVersion,
		schemaVersion: schemaVersion,
		revision:      revision,
		itemCount:     itemCount,
	}, nil
}

func validArchiveSHA256(value string) bool {
	if len(value) != sha256.Size*2 || strings.ToLower(value) != value {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}
