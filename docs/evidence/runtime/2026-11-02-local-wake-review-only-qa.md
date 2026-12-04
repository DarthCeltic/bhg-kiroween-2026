# Local wake review-only QA

Date: 2026-11-02

## Build and run

- Code commit: `cb0b7dc562bbf62463363c45db146dc20a53c70e` (`feat(agents): add consented local wake review`), pushed to private `origin/main`.
- UI build: `npm run build` passed for Commitments and Continuity. Vite retains its existing warning that the Commitments JavaScript chunk is slightly over 500 KiB.
- Go verification: `go test ./... -count=1`, focused race tests for learning/context/authority/API, `go vet ./...`, `go build -buildvcs=false ./...`, and `go mod tidy -diff` passed.
- Integrity verification: `npm run check:text` and `npm run test:text` passed; `npm run check:p0-review` verified the v0.8 candidate digest `8e3ffca72b836b91c5784a6b93aeb9586016003dc155be352d842caa05622d8e`; `git diff --check` passed; `fixtures/p0-manifest.json` is unchanged.
- QA command: `scripts/run-local-qa.ps1 -Port 8811`, followed by `scripts/verify-local-qa.ps1 -BaseUrl http://127.0.0.1:8811`.
- QA origin: `http://127.0.0.1:8811`; the isolated core remains available for owner inspection.
- Runtime health reports checkout revision `cb0b7dc562bbf62463363c45db146dc20a53c70e`, Go `go1.27.2`, session-memory-only evidence, no configured external connectors, and provider dispatch disabled. Go reports `build_modified=true` because the two pre-existing private PayPal screenshots remain untracked; neither screenshot was staged or changed.

## QA result

The isolated verifier passed. Both embedded app shells and their current JavaScript/CSS assets were served. The security-boundary response reported unpackaged-development mode, same-user process isolation and owner verification as unqualified, sensitive authorization unavailable, and provider writes disabled. Workbench, Continuity, source/assertion, MCP, model, execution, PayPal, and wake-analysis routes returned HTTP 409. Synthetic checks for PayPal scope, invoice-read, identity, reservation, review, and qualification actions also returned HTTP 409 before request processing.

The added event-analysis path is a single local proposal pass. It previews only the selected event packet, binds a session grant to the packet digest/model/purpose, rechecks the grant and model identity, validates unique exact quotes, and retains output only as an owner-review proposal. The revocation/retention race is serialized and covered by regression tests. No live Ollama prompt or model-accuracy run was performed; tests use synthetic inputs and fake providers.

## Limits

- The owner-selected same-user process isolation target remains a P0/release prerequisite. This feature remains unavailable in the unpackaged development server; this QA does not qualify the signed Windows package, broker IPC, protected storage, or OS-backed owner verification.
- No browser visual, keyboard, or accessibility review was completed. The browser host reported unavailable. Kiro's existing Commitments tab still points to the older `127.0.0.1:8979` instance and was left untouched; it is not evidence for this build.
- No `.env` file or PayPal credential was read. No PayPal endpoint or other external service was contacted. Provider dispatch remains disabled.
- P0 candidate v0.8 remains unadopted. The frozen manifest still has 50 `NOT_TESTED` rows; the mapped suite was not run and this QA is not P0 acceptance evidence.
