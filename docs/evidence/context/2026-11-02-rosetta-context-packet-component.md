# Rosetta exact context packet component evidence

Date: 2026-11-02
Scope: deterministic synthetic/local context preview component
Status: component checks passed; protected product workflow not accepted

## Implemented behavior

- `POST /api/v1/context/preview` accepts a supported purpose and one to fifty source IDs currently present in the Evidence inventory.
- The handler reads the selected source versions from the session evidence store and checks their current ID, filename, content type, byte count, and SHA-256 metadata before compiling.
- The compiler preserves exact UTF-8 source bytes, sorts source records and exclusions deterministically, labels source text as untrusted, emits metadata-only exclusions, hashes the exact canonical payload, and rejects payloads above 64 KiB without truncating them.
- Empty text files are valid exact sources. Unknown IDs, duplicates, tampered content, selection drift, unsupported purposes, and oversized output fail closed.
- The Commitments panel makes purpose, selected versions, exact payload, digest, and exclusions visible. The panel states that the preview is local only and does not share with models, MCP, connectors, or external services.
- The route uses the existing owner-verified route policy. No persistence or outbound call is introduced.

## Checks run

- `go test ./internal/context ./internal/experience/api -count=1` — passed after adding the empty-source case.
- `go test ./... -count=1 -timeout 300s` — passed.
- `go vet ./...` and `go build -buildvcs=false ./...` — passed.
- `npm.cmd --prefix apps/commitments run build` — passed (Vite reports the existing advisory that the main JavaScript chunk exceeds 500 kB).
- `npm.cmd --prefix apps/continuity run build` — passed.
- `npm.cmd run check:text` — passed for 425 UTF-8/LF text files.
- `npm.cmd run test:text` — passed, 31 tests.
- `npm.cmd run check:p0-review` — passed integrity checks; P0 v0.9 remains unadopted and all 50 rows remain `NOT_TESTED`.
- `git diff --check` — passed.

## Acceptance boundary

These checks verify the compiler, handler with the authorized API test boundary, route contract, and production frontend build. They do not prove an owner can reach this panel through the packaged product. F01/F02 remain unqualified: another same-user process can read and write raw AppContainer profile files, and the production owner authenticator plus service-owned state/key are not connected. The route therefore remains locked in the normal runtime. No owner data, PayPal credentials, model invocation, MCP call, connector, persistence write, or network egress was used here.

Next: qualify the real packaged owner boundary and same-user storage isolation, then exercise selected, excluded, empty, changed, and oversized source cases through the rendered UI before expanding Rosetta into structured lookup and opt-in stateful sessions.
