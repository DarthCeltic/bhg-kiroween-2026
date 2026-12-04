package privatepersonal

import (
	"context"
	"errors"
	"time"
)

var ErrManagedLocalBackupNotFound = errors.New("protected local backup was not found")

// ManagedLocalBackup contains only non-sensitive inventory metadata for one
// BHG-managed encrypted local snapshot. Its digest is an integrity check, not
// an authenticated origin claim.
type ManagedLocalBackup struct {
	ID            string    `json:"id"`
	CreatedAt     time.Time `json:"created_at"`
	SizeBytes     int64     `json:"size_bytes"`
	SHA256        string    `json:"sha256"`
	EngineVersion string    `json:"engine_version"`
}

// LocalRestorePreview describes a read-only, isolated candidate. It never
// claims the backup is activated or protected from rollback. The product
// store remains synthetic-only and unqualified while those gates are open.
type LocalRestorePreview struct {
	QuarantineID             string             `json:"quarantine_id"`
	Backup                   ManagedLocalBackup `json:"backup"`
	QuarantinedAt            time.Time          `json:"quarantined_at"`
	State                    string             `json:"state"`
	DatabaseIntegrity        string             `json:"database_integrity"`
	SchemaVersion            int                `json:"schema_version"`
	StoreRevision            uint64             `json:"store_revision"`
	ItemCount                int                `json:"item_count"`
	DeletionCheckpointStatus string             `json:"deletion_checkpoint_status"`
	ActivationAllowed        bool               `json:"activation_allowed"`
	Restored                 bool               `json:"restored"`
	SyntheticOnly            bool               `json:"synthetic_only"`
	Blockers                 []string           `json:"blockers"`
}

// LocalBackupRestorePreviewer is an optional service-owned capability. A
// renderer can request metadata and a quarantined read-only preview without
// receiving a database handle, key, or path.
type LocalBackupRestorePreviewer interface {
	ListManagedLocalBackups(context.Context) ([]ManagedLocalBackup, error)
	PreviewManagedLocalBackup(context.Context, string) (LocalRestorePreview, error)
}
