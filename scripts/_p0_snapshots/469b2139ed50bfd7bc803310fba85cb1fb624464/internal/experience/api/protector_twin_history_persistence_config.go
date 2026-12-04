package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

// ConfigureProtectorTwinHistoryPersistence attaches an already-open service
// repository before serving. A nil source verifier permits only durable reads;
// appends remain unavailable until exact synthetic source verification is
// configured. This candidate does not qualify the vault or real-data access.
func ConfigureProtectorTwinHistoryPersistence(
	handler http.Handler,
	repository privatepersonal.ProtectorTwinHistoryPersistence,
	verifier ProtectorTwinSyntheticSourceVerifier,
) error {
	wrapped, ok := handler.(*closeableHandler)
	if !ok || wrapped.api == nil || repository == nil ||
		repository.PersistenceMode() != privatepersonal.ProtectorTwinHistoryPersistenceCandidate {
		return errors.New("Protector Twin history requires an open synthetic privatepersonal candidate repository")
	}
	wrapped.api.protectorTwinPersistenceMu.Lock()
	defer wrapped.api.protectorTwinPersistenceMu.Unlock()
	if wrapped.api.protectorTwinPersistence != nil || wrapped.api.protectorTwinSyntheticSourceVerifier != nil {
		return errors.New("Protector Twin history persistence is already configured")
	}
	wrapped.api.protectorTwinPersistence = repository
	wrapped.api.protectorTwinSyntheticSourceVerifier = verifier
	return nil
}
