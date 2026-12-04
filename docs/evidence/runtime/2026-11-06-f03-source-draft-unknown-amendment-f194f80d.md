# F03/F06 synthetic source-to-result integration evidence

## Build identity

- Integration branch: `codex/gmail-adapter-integration-20261104`
- Integration commit: `f194f80de7536f9e6b512d1be03c4c9129b7081f`
- Worker commit: `fe635b1488c01287bfd13faba2657bcb2747e4dc`
- Test: `internal/experience/api/synthetic_proof_classified_draft_reconcile_amendment_integration_test.go`
- Build tag: `bhg_synthetic_integration`

## Observed behavior

The test joins an unscoped synthetic source and exact quote/span to an owner-accepted assertion, proof-backed classification and extraction completion. It reserves and approves an exact invoice-draft candidate, records one fake DRAFT creation with a deliberately lost response, then performs read-only UNKNOWN search/readback. Replay is refused without another create or reconciliation request. A second approval becomes stale after a superseding source; both draft review and direct dispatch refuse it, and the counted fake adapter observes zero create and readback calls. The previously reconciled result remains in history.

Integration-head verification passed:

```powershell
go test -tags bhg_synthetic_integration ./internal/experience/api -run '^TestSyntheticProofClassifiedDraftReconcileAndAmendment$' -count=1 -v
```

Builder verification at `fe635b14` also passed the four-test API group, its race variant, tagged `go vet`, text integrity, and `git diff --check`.

## Limits

This is synthetic API/ledger evidence using a test authenticator, a fake PayPal adapter, and ordinary SQLite. It is not a SQLCipher product-store run, installed UI/service restart, real owner authentication, live PayPal request, provider permission qualification, or P0 acceptance. P0 remains draft-only; invoice send, payment recording, and normal provider dispatch remain disabled.
