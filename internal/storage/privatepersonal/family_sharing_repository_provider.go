package privatepersonal

// FamilySharingRepositoryProvider exposes the repository backed by the exact
// privatepersonal store beneath a lifecycle wrapper. Implementations must not
// open another database, and the returned repository remains usable only while
// the wrapped store is open.
type FamilySharingRepositoryProvider interface {
	FamilySharingRepository() (FamilySharingRepository, error)
}
