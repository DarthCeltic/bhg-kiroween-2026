# Rosetta provider contract

## Scope

Define a provider-neutral contract for source-grounded proposals while preserving the current P0 local-only model path. The first implementation slice covers typed source identity, proposal values, exact-source validation, route labels, and explicit provider onboarding states. Ollama remains the only implemented proposal adapter. Hosted routes are represented as unavailable until a separate service-disclosure, credential, and execution design is approved and implemented.

## Requirements

### Exact source capsule and proposal

- A proposal request shall contain one typed source capsule with the exact selected source ID, UTF-8 bytes, byte length, content type, and SHA-256 digest.
- The source capsule constructor shall copy the selected bytes and recompute the digest. A caller-supplied digest mismatch shall fail before an adapter receives the source.
- A provider shall receive only the selected capsule and exact selected model identity. No other source, profile context, event body, or ambient workspace context may be attached implicitly.
- Provider output shall be an untrusted typed proposal containing a predicate, value, and exact quote. It shall not carry authority, approval, or execution capability.
- A shared source validator shall recompute the source digest, require one unique byte-exact quote, derive byte offsets from the capsule, and compute the existing lexical marker status. Every provider adapter shall use this validator before a proposal is returned to the owner.

### Route and grant boundary

- Every request and proposal shall identify a provider ID, route kind (`local` or `hosted`), destination, exact source ID/digest, exact model name/digest, and purpose.
- The exact grant binding shall match all of those fields. Adapters shall not select or switch route, provider, model, destination, or purpose after the owner grants access.
- The local route shall remain pinned to the approved loopback runtime, with no proxy, redirect, user-supplied endpoint, or hosted fallback.
- A hosted route, when separately implemented, shall be fixed by its adapter, use TLS, disclose its destination and exact payload, and require a separate source/model/destination/purpose grant. Credentials shall remain in the protected service and never appear in UI state, proposal objects, or logs.
- A provider error, missing key, quota exhaustion, outage, or revocation shall return its distinct blocked state. It shall never cause a silent route or model switch.

### Onboarding states

- The provider onboarding contract shall distinguish: `no_model`, `installed_unqualified`, `qualified_installed_model`, `provider_missing`, `key_missing`, `quota_exhausted`, `offline`, and `revoked`.
- `qualified_installed_model` shall be shown only after a service-owned readback qualifies the exact installed model digest under the current policy. Discovery or an installed model alone is not qualification.
- `no_model`, `installed_unqualified`, `provider_missing`, `key_missing`, `quota_exhausted`, `offline`, and `revoked` shall leave proposal access blocked and expose the corresponding next safe action without revealing secrets or raw provider response bodies.
- Revocation and credential loss shall be rechecked before every inference. An unavailable provider may not be replaced by a different route.

### P0 boundary

- The current P0 implementation shall continue to use only the local Ollama route, fixed loopback endpoint, existing service-owned qualification check, and exact session grant.
- This spec does not authorize a hosted model, new credential storage, remote source disclosure, external provider calls, spending, private-source inference, or changed qualification thresholds.
- Synthetic fixtures are the only permitted test data for the first implementation slice. No live-provider verification claim may be made from source-level changes.
