# F09 bounded Ollama decision-classifier adapter

Integration commit: `a5895716` (Builder B source commit `87abbf78`).

The new adapter implements the separate typed decision-classification contract introduced in `83427a1a`. It uses the existing pinned Ollama client and fixed loopback destination, checks the selected model name and digest before and after generation, sends one bounded non-streaming JSON-schema request, limits response size, propagates cancellation, and returns bytes to the existing grant-bound proposal validator. The prompt includes only the exact bounded context string and fixed opaque choice IDs; identifiers and grant bindings stay in the BHG validator path.

Synthetic `httptest` cases cover request/schema bounds, exact model identity, digest drift before and during generation, cancellation, malformed and duplicate-key envelopes, wrong model, incomplete and oversized responses, and HTTP 503. The full `internal/learning` package tests, focused race tests, `go vet ./internal/learning`, and UTF-8/LF integrity over 1,586 text files passed on `a5895716`.

Commit `a5895716` was pushed to the private integration branch. Its hosted Build and test (`42262890620`) and Text integrity (`42262890902`) jobs failed before executing any job steps; the owner-bundle job was skipped. These runs did not execute tests and expose no failure cause.

This is an adapter and conformance-test slice. No Ollama process or model was called; no real inference, benchmark, API/UI consumer, model qualification, owner grant, or accepted F09 workflow is established. The resulting classifier output remains an untrusted, session-only proposal and cannot write memory, scope an agreement, clear an extraction frontier, approve an operation, or dispatch a provider request.
