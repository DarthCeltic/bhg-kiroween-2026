//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import "github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"

var _ privatepersonal.FamilySharingRepositoryProvider = (*managedStore)(nil)

// FamilySharingRepository exposes a synthetic-only family repository backed
// by this wrapper's existing privatepersonal store. It opens no database,
// copies no key, and does not extend the LocalService lease lifetime.
func (store *managedStore) FamilySharingRepository() (privatepersonal.FamilySharingRepository, error) {
	if store == nil || store.Store == nil {
		return nil, privatepersonal.ErrUnavailable
	}
	return privatepersonal.NewFamilySharingRepository(store.Store)
}
