# F06 stale-basis refusal and UNKNOWN recovery static audit

**Audited source:** `be5875dfe8a778794c28c168d9fcfca739e68829` on A's isolated branch
**Class:** Static source review. No test/build was run on this SHA, no provider was contacted, and no credentials or account data were used. All PayPal write gates remain closed.

## Stale V1 approval boundary

The current `internal/execution/draft_ledger.go` path enters `dispatchDraft` through `enterDraft`. Before it persists a dispatch decision, approval consumption, or `may_have_sent` attempt, `enterDraft` reloads the exact operation and checks current evidence bindings and the owner-proof envelope. Superseded evidence triggers transactional invalidation and stale-dispatch refusal. It invokes `createDraftPayload` only after the durable entry transaction commits. The exact $400 V1 to $90/hour V2 case is now represented by `TestSyntheticV1FourHundredApprovalIsRefusedBeforeTransportAfterV2NinetyRateAmendment` in `paypal_amendment_provider_boundary_test.go`: it binds four hours at $100/hour ($400) to V1, accepts a superseding $90/hour amendment ($360 for those hours), requires the V1 approval readback to be stale with a supersession blocker, and asserts `ErrApprovalRejected` plus zero routes at a local fake HTTP server. `assertStaleDraftApprovalRevoked` also checks that the original approval row remains retained, the operation and exact-action gate are revoked/blocked, and no attempt, dispatch decision, or consumption exists.

That new exact-case test has **not** run on the audited SHA. The last guarded dry-run for its focused Go job was:

```powershell
scripts/bhg-build.ps1 -JobName a-f06-stale-basis -ExpectedCUseGiB 2 -OutputDirectory <private-build-root>\outputs\a-f06-stale-basis -DryRun
```

It reported C: free `68.18 GiB`, other reservations `18 GiB`, projected free `48.18 GiB`, minimum `50 GiB`, `CanStart=false`. No reservation, queue, test, or build was started. `gofmt` and `git diff --cached --check` passed before the code commit; the commit's UTF-8/LF text-integrity hook passed. These are not Go test results.

## Lost-reply recovery boundary

- `watch_corrected_draft_unknown_integration_test.go` uses the `bhg_synthetic_integration` build tag. Its test name and comment explicitly mark `TestSyntheticFaultInjection_WatchAmendmentCorrectedDraftLostReplyRecovery` as synthetic fault injection after one fake DRAFT create. It checks amendment invalidation before fake transport, fresh approval for the corrected payload, durable `UNKNOWN` after close/reopen, blind retry refusal, then one exact search plus one exact-ID readback and no second create.
- `synthetic_integration_testkit.go` implements the controlled lost-reply fake. It accepts one fabricated DRAFT and deliberately drops the response; it does not call PayPal.
- `reconciliation.go` constrains `reconcileUnknownOperation` to the sole current UNKNOWN attempt for the selected Sandbox account. `reconcileUnknownDraft` verifies the ledger chain and frozen payload, searches by exact invoice number/recipient/currency/total, accepts only a single matching invoice ID, then performs read-only `showInvoice` and exact payload/status/amount comparison. Its `draftReconciliationClient` interface contains only `searchInvoices` and `showInvoice`; there is no create method available during reconciliation.
- The private evidence note `2026-11-09-f06-synthetic-unknown-recovery-4ce0ccf5.md` records the previously passing focused run at source `4ce0ccf5a95eb5e12b24077d75dd859fad203f5b` and its separate-process recovery. That historical result does not establish a pass for current source `be5875df` or for the newly added exact-$400 regression.

## First remaining dependency

The immediate verification dependency is guarded capacity: rerun the named focused test only after a dry-run projects at least `50 GiB` free on C:. No below-floor job should be queued. Live qualification has the separate owner blockers: F01 signed package/installed service and physical Hello/FIDO; F05 PayPal-origin merchant/app/current-role evidence; then the selected Sandbox callback, buyer fixture, and a fresh exact one-DRAFT consent. The one-DRAFT walkthrough consent does not authorize adapter qualification (which may create up to two Sandbox DRAFTs), invoice sending, payment recording, or production activity.
