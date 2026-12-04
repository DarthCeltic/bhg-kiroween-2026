# Plaid opaque Item ID compatibility — 2026-11-19

## Scope

The Plaid candidate now treats `item_id` as an opaque provider value. It accepts a bounded path-safe set without requiring an `item_` or `item-` prefix and preserves the exact string, including case, through token exchange, sync coordination, SQLCipher-backed storage, owner API/UI reads, and Life Pulse's read-only local context path. This prevents local fixtures and future provider values from being rejected or silently rewritten based on a guessed identifier prefix.

The local `AbC123Qw9` regression value is synthetic. It proves BHG's handling of a mixed-case, prefix-free identifier; it does not claim that a live Plaid response uses that value shape. Existing Item IDs remain case-preserved and continue to validate under the bounded path-safe form.

## Verification

- Guarded job `plaid-opaque-id-full-go`, run `1a073fdb49824c11aeadd2924806f20a`, passed SQLCipher-tagged tests selected by `-run Plaid` across `internal/finance`, `internal/execution`, and `internal/storage/privatepersonal`, including the pinned SQLCipher close/reopen case. The build receipt records exit 0, a 5.5 GiB expected C: peak, 57.66 GiB free at start, 52.16 GiB projected free against the 50 GiB reserve, and cleaned scratch. Coverage includes validation, exact exchange persistence, exact sync commit identity, owner-bound case-sensitive storage, and SQLCipher reopen.
- Guarded job `plaid-opaque-id-ui`, run `4c3f278aa4b04de880afc78698f0416b`, passed **30/30** mounted Plaid owner-panel and Life Pulse tests. It verifies the exact mixed-case path value through open/revalidation and confirms IDs, descriptions, and account details do not enter Life Pulse's outbound search.
- Guarded TypeScript checks passed with `--noEmit` for Commitments (`plaid-opaque-id-typecheck`, run `dff804898bb84051bbe11a03100d010c`) and Continuity (`plaid-opaque-id-continuity-typecheck`, run `48f4a57f9ce24f5cab68ceb18e74cd2d`).
- Production Vite builds passed to private T: output folders for Commitments (`plaid-opaque-id-commitments-build`, run `9aa22a6eda30400f92d16fba7a93e98c`, output `<private-build-root>\outputs\plaid-opaque-id-commitments`) and Continuity (`plaid-opaque-id-continuity-build`, run `e481757e4a564436927efbf0fcb65867`, output `<private-build-root>\outputs\plaid-opaque-id-continuity`). Both keep the existing embedded static asset trees untouched. Vite reported the existing chunk-size advisory; Commitments also reported the existing ineffective PayPal dynamic-import advisory.
- The Go sources were formatted before the passing Go run. The guarded project-index tests passed **3/3** (`plaid-opaque-id-project-index`, run `57b8a98265de420fb113b75d155f4f5c`). The final text-integrity rerun passed for **2,329 UTF-8/LF files** after the evidence edits.
- The guarded repository Python script suite passed **216/216** (`plaid-opaque-id-repository-scripts`, run `5e1688161dd641c7b41bfacade9d250d`). Its P0 verifier tests retained all 50 rows as `NOT_TESTED`; no mapped acceptance campaign was executed.

## Limits

All responses and database contents were synthetic; HTTP was stubbed. No Plaid endpoint, credential, account, Chime institution, or real financial activity was used. The normal candidate remains behind the existing protected-store and installed-owner gates. No live Item ID format, provider permission, or production account coverage is established.
