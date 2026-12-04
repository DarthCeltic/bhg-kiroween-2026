package privatepersonal

import "context"

// ProtectorTwinHistoryPersistenceProvider exposes the persistence contract
// backed by the exact privatepersonal store beneath a lifecycle wrapper. The
// returned persistence remains usable only while the wrapped store is open.
type ProtectorTwinHistoryPersistenceProvider interface {
	ProtectorTwinHistoryPersistence(context.Context) (ProtectorTwinHistoryPersistence, error)
}
