# F20 Commitments amendment to corrected preview: static review

**A branch reviewed:** `codex/20261110-a-six-gate-owner-card-6411`, before this note and the adjacent UI change at `da095aa516145b58a8240f6cf4afd9fd1cedd219`. **Method:** source and retained-test inspection only. No build, test, provider request, credential, or account action was used. The six normal PayPal write gates remain closed.

## Current owner path

There are two separate amendment paths in the product:

1. **Watch correction proposal.** `WatchCorrectionDraftPanel` creates a process-session, proposal-only draft. Its review API accepts only `decision: "reject"`; any acceptance request returns 409 from `writeCorrectionAcceptanceBlocked`. The response says no accepted fact or provider state changed. This panel cannot apply corrected terms to an agreement.
2. **Evidence assertion.** The current supported Commitments mutation is to select and save an exact source span, then use the Evidence panel's "Record an accepted assertion" form. It posts `/api/v1/assertions` with the exact span, project/agreement, predicate/value, dates, and explicit superseded assertion. The API calls `AcceptAssertionWithBeforeRecord`; for a superseding agreement assertion it first routes a privacy-minimal `agreement.amended` wake. The assertion Store and wake coordinator are separate in-memory stores without a shared durable transaction/outbox. This is synthetic product flow evidence, not a durable installed-owner ceremony.

After recording the assertion, the owner must explicitly link the exact source and accepted assertion versions to the synthetic execution ledger. The UI requires the synthetic-only consent and posts `/api/v1/execution/source-frontier/import` with the source digest, metadata, extraction rehearsal state, and accepted assertion version list. The API rechecks those values against the current Evidence Store. `Ledger.ImportSyntheticSessionSourceWithAssertions` writes the source/assertion links, verifies them, and runs `invalidateStaleApprovedDraftsTx` in the same ledger transaction before commit. That invalidator checks each pending, unconsumed approval against its own current evidence bindings, scope/date coverage, conflicts, supersession, and source frontier. It revokes only the exact stale operation; unrelated current approvals remain usable.

The UI then needs a fresh execution activity read and the per-operation **Verify saved owner approval** read at `/api/v1/execution/operations/{id}/approval-readiness`. A stale result blocks reuse. The adjusted status panel now shows **Review a new exact draft from current evidence** for any authoritative stale result, including one reached through the manual Evidence path without a current Watch impact card. The link opens `#paypal-draft-form`, a local preview form. The owner still selects/reviews the current accepted assertion and requests the new preview; nothing is auto-accepted or sent.

The preview uses `POST /api/v1/execution/drafts/preview`; an optional "Save synthetic draft for local review" uses `/api/v1/execution/drafts/reserve` and stores a pending local record. `api_routes.go` has no ordinary provider-dispatch route. Preview/reservation cannot create a PayPal invoice, send an invoice, or record payment. The adjacent UI change adds only a local-preview disclosure and loosens a visibility condition; it does not call or enable the provider path.

## Retained evidence boundary

The source tree contains `TestAmendedSourceRevokesOnlyOverlappingDraftAfterLedgerReopen`, `TestAmendmentStalesOnlyDependentRowOfMultiEvidenceApprovalAfterReopen`, `TestSQLCipherAPISuccessorAmendmentStalesOnlyDependentApprovalAfterReopen`, and product-service SQLCipher reopen coverage. Those test sources assert selective stale behavior and corrected successor re-review at their respective store/API/product boundaries. They were not run for this review, and none is a rendered installed-package walkthrough or PayPal qualification.

## Visible synthetic walkthrough after a guarded build

1. In Evidence, import a fabricated amendment, inspect and save its exact changed passage, and record a successor assertion with the prior assertion explicitly selected under "Explicitly supersedes."
2. On that source, select the synthetic extraction rehearsal state and explicitly confirm/link the source plus its current accepted assertions to the local execution ledger.
3. In PayPal activity, refresh the saved rows and verify the old operation's exact approval status. The dependent operation reports stale; a separate unaffected operation remains current. The stale card links to the local draft preview form.
4. In the preview form, select the corrected current assertion, inspect the exact payload and source support, then optionally save the corrected draft for local review. This yields a new pending operation with no transferred approval and no provider request.

This sequence requires explicit owner interpretation, supersession, and synthetic-ledger consent. If the owner instead tries to accept a Watch correction proposal directly, the first failure is the documented 409 acceptance block. A one-step Watch acceptance would need a service-owned durable contract that binds exact owner proof, appends the new assertion/history, and coordinates selective execution-ledger invalidation and amendment wake delivery. Do not bypass that contract by wiring the proposal button to `/api/v1/assertions`.

Before any provider draft, the independent first-party merchant-role/app-to-seller evidence and all other PayPal gates remain unqualified. Owner's Sandbox seller/app, callback, buyer fixture, and separate one-DRAFT consent are still owner inputs; the adapter qualification path is separate and may create up to two DRAFTs. No provider write was performed or enabled here.
