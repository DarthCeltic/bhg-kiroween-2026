// Package outbox persists replay-safe, reference-only Watch change events for
// later delivery to the local wake queue. Its contract accepts only the typed
// Watch change envelope; Gmail notifications remain outside this outbox until
// their separate event contract is adopted. A qualified product repository
// and grant-verifier adapter are still required before product use.
package outbox
