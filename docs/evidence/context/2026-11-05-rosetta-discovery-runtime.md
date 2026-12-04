# F10 Rosetta synthetic discovery integration evidence

- **Source commit:** `d3d4917b17ec664c86571a63379d50047a43aa75`
- **Branch:** `codex/gmail-adapter-integration-20261104` (private)
- **Scope:** a bounded synthetic lexical-discovery path mounted in the Commitments Rosetta workspace. The existing exact-ID assertion lookup remains separate and owner-gated.

## Behavior implemented

The Workbench calls `GET /api/v1/context/discovery/synthetic` with one query and an optional limit. The handler requires the sensitive-owner authorization boundary, rejects unknown/repeated query fields, prevents caching, and searches only two fixed synthetic agreement excerpts. It never reads the session evidence store, Gmail, a model, or provider data. Results include ranked exact token byte spans and source version digests; full source text and assertion values are omitted. Equal top scores remain visibly ambiguous and have no authority to resolve an assertion or conflict.

In a qualified-owner test fixture, `monthly cap` returns the two synthetic candidates tied at rank 1/2 with `authority=discovery_only`, `data_boundary=process_session_only`, `no_external_send=true`, and only exact lexical spans. In the live unpackaged QA runtime, the sensitive-owner boundary remains unqualified and the route correctly returns HTTP 409.

## Verification

- `go test ./... -count=1 -timeout 240s` — passed.
- `go vet ./...` — passed.
- `npm run build:all` — passed; Vite reports the existing 603.34 KB main-chunk advisory.
- `npm test --workspace @bhg/commitments` — 346/346 passed.
- `node --test src/components/rosetta-query-review-panel.test.mjs` — 5/5 passed.
- `npm run check:text` — 1,085 UTF-8/LF files passed.
- `npm run test:text` — 92/92 passed.
- PowerShell parser for `scripts/verify-local-qa.ps1` — passed.
- `npm run qa:verify -- -BaseUrl http://127.0.0.1:8981` — passed for exact revision `d3d4917b17ec664c86571a63379d50047a43aa75`, `modified=false`, Go `go1.27.2`; embedded Commitments/Continuity assets served; private Workbench and sensitive routes stayed blocked; provider dispatch disabled.
- GitHub Actions runs `41983705955` and `41983705974` failed before any job step with no runner; hosted checks did not evaluate the commit.

## Limits

The browser access host was unavailable, so there is no rendered screenshot or browser click-through. The local QA run is an unpackaged synthetic runtime; its owner boundary is intentionally unqualified. No actual imported evidence, Gmail message, local-model inference, PayPal call, physical authenticator, installed MSIX, or restricted-service vault was used. This increment does not qualify F10 or any of the 28 workstreams.
