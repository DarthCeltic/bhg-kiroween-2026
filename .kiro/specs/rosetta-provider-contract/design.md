# Rosetta provider contract design

## Shared contract

`internal/learning` owns the provider-neutral value types because learning may propose interpretations but cannot grant permissions or execute actions. A `SourceCapsule` holds the exact selected bytes in process memory and a recomputed digest. A typed `ProposalRequest` binds that capsule to a model, route, destination, and purpose; a matching grant binding is checked before adapter work. `ProposalCandidate` is the untrusted adapter output. `SourceValidator` creates the returned proposal only after it verifies the exact source, unique quote, byte offsets, and lexical value markers.

The same validator is used by each adapter. Provider-specific transport and response parsing remain behind separate adapter implementations. The validator does not prove that a proposal is semantically true; owner review remains required.

## Route boundaries

`local` and `hosted` are distinct route kinds. The local Ollama adapter is fixed to loopback and must recheck the installed model digest. The hosted route type is a contract only: no hosted adapter is configured or registered in P0. Future hosted adapters must select a fixed service destination internally, obtain a fresh exact grant, keep credentials in the protected service, and disclose the exact payload. No generic endpoint field is accepted from the renderer, and an adapter error cannot trigger fallback.

## Onboarding

The status taxonomy is a safe, secret-free summary rather than a provider response. Local discovery can yield `no_model`, `installed_unqualified`, `qualified_installed_model`, or `offline`; exact model qualification is sourced from the service-owned verifier. An absent adapter yields `provider_missing`. A future hosted adapter may report `key_missing`, `quota_exhausted`, or `revoked` as distinct fail-closed states. Raw credential material and raw provider bodies are never included.

## Current implementation boundary

The initial code slice adds the typed contract, validates Ollama candidates through the shared exact-source validator, and revalidates API candidates against the active local grant before return. The model inventory response and Workbench show per-model service-owned qualification plus `no_model`, `offline`, and `provider_missing` states. Hosted `key_missing`, `quota_exhausted`, `offline`, and `revoked` remain typed, fail-closed states with no configured hosted adapter to produce them.

The slice does not alter local grants, change the local endpoint, start a model service, run inference, or qualify a model. It adds no hosted adapter, credential storage, source disclosure, or model-selection fallback. These remain separate follow-on work requiring their own design, tests, and owner approval.
