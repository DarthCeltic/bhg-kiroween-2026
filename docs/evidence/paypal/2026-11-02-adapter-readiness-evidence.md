# PayPal adapter evidence in readiness

Date: 2026-11-02

## Change

`GET /api/v1/execution/gates` now reads up to 20 local PayPal Sandbox qualification summaries through the read-only history service. It accepts the first summary only when the history declares itself read-only, the receipt-integrity flag is verified, the run ID and timestamp are valid, the state is allowlisted, normal dispatch remains disabled, and the adapter field remains `not_qualified`. Success and definitive failure states require a terminal receipt. `UNKNOWN` and `incomplete` remain visible without a terminal event so interrupted writes can be reconciled.

The readiness response adds a redacted `paypal_sandbox_adapter_candidate` observation containing the run ID, allowlisted state description, and receipt time. It does not copy the invoice number, account reference, payload digest, or receipt path into this gate response. The payload SHA-256 is not mislabeled as a receipt digest. The Workbench links the next action to the qualification history and renders evidence without an empty SHA-256 label.

Read errors and non-read-only history produce an engineering action without evidence. Integrity failures withhold the run details, report the outcome as `UNKNOWN`, and direct the owner to inspect Sandbox state before a retry. Integrity-verified interrupted writes remain visible as `UNKNOWN` even without a terminal event. Inconsistent records remain unqualified and require engineering review.

## Verification

- Focused readiness tests passed for candidate and interrupted `UNKNOWN` receipts, read errors, non-read-only history, integrity failure, receipt redaction, closed gates, and zero lifecycle calls.
- `go test ./... -count=1` passed.
- `go vet ./...`, `go build -buildvcs=false ./...`, and `go mod tidy -diff` passed.
- `npm.cmd run build` passed for Commitments and Continuity. Vite reports the Commitments JavaScript chunk at 509.03 kB, above its 500 kB advisory threshold.
- `npm.cmd run test:text` passed 31 tests.
- `npm.cmd run check:text` passed for 405 UTF-8/LF text files.
- `npm.cmd run check:p0-review` passed for candidate v0.9; it remains unadopted, all 50 P0 rows remain `NOT_TESTED`, and mapped tests/provider calls remain zero.
- `git diff --check` passed.

## Limits

The readiness read is local-only and does not call `Readiness`, `Prepare`, `Run`, `Cancel`, or PayPal. The candidate receipt does not qualify the adapter, any other gate, or normal dispatch. No live PayPal endpoint was called. No fresh browser visual acceptance was performed; the unpackaged private workspace remains locked pending same-user isolation qualification. The six execution gates remain unqualified and provider dispatch remains disabled.
