//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"context"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

var _ privatepersonal.ProtectorTwinHistoryPersistenceProvider = (*managedStore)(nil)

// ProtectorTwinHistoryPersistence exposes redacted synthetic history backed
// by this wrapper's already-open privatepersonal store. It opens no database,
// copies no key, and does not extend the LocalService lease lifetime.
func (store *managedStore) ProtectorTwinHistoryPersistence(ctx context.Context) (privatepersonal.ProtectorTwinHistoryPersistence, error) {
	if store == nil || store.Store == nil {
		return nil, privatepersonal.ErrProtectorTwinHistoryUnavailable
	}
	return privatepersonal.NewProtectorTwinHistoryRepository(ctx, store.Store)
}
