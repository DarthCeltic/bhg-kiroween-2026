package main

import (
	"context"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/internal/watch"
)

// productWatchRepositoryQualifier binds the API to the exact registry opened
// from this service's protected store. The store is checked on every request;
// a closed, locked, or unqualified store cannot become an empty replacement.
// Synthetic records keep their unqualified retention label independently.
type productWatchRepositoryQualifier struct {
	store    privatepersonal.Store
	registry *watch.RepositoryRegistry
}

func (qualifier productWatchRepositoryQualifier) WatchRepositoryPersistenceQualified(
	ctx context.Context, registry *watch.RepositoryRegistry,
) (bool, error) {
	if qualifier.store == nil || qualifier.registry == nil || registry != qualifier.registry || ctx == nil {
		return false, nil
	}
	status, err := qualifier.store.Status(ctx)
	if err != nil {
		return false, err
	}
	return !status.Locked && status.RealDataImportAllowed, nil
}
