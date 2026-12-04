package privatepersonal

import (
	"context"
	"time"
)

// PortableExport carries one freshly generated recovery key only in the
// immediate response path. Callers must never persist the key or archive in
// the BHG vault, settings, logs, or local-backup inventory.
type PortableExport struct {
	ArchiveID     string
	Filename      string
	ArchiveSHA256 string
	CreatedAt     time.Time
	Archive       []byte `json:"-"`
	RecoveryKey   []byte `json:"-"`
}

// PortableExportCreator is an optional service-owned capability. Implementors
// must verify the archive/envelope before returning it so API callers can
// validate metadata without unwrapping the vault key outside the protected
// service. A caller must enforce owner verification and synthetic-only use
// before invoking it.
type PortableExportCreator interface {
	CreateManagedPortableExport(context.Context) (PortableExport, error)
}
