# P0 product scope

## Product

Brain Housing Group is a user-owned context and authority plane. Separate applications use one local core. AI can propose interpretations; deterministic code and owner decisions control trusted state and outward actions.

## Defining scenario

Use only synthetic fixtures. Import an agreement and invoice request, preserve bytes, validate extracted spans, and let the owner accept terms. A side-letter amendment changes a date-bounded rate while an approval is queued. The old approval must be invalidated before dispatch, and the conflict must show both source passages. A separate project for the same client must not false-conflict. After re-approval, the system may create a PayPal sandbox invoice draft with send disabled. Ambiguous provider outcomes remain UNKNOWN and reconcile without a blind retry.

## P0 operation

P0 is limited to creating an unsent sandbox invoice draft. Sending an invoice and recording payment require separate future qualification and separate approval envelopes. No real funds move in P0.

## Non-negotiable behavior

- Evidence bytes and exact spans stay distinct from interpretations.
- Structured accepted assertions are authority; search results are discovery only.
- Amendments, corrections, conflicts, and pending relevant imports invalidate or block dependent operations.
- The approval envelope binds the action, account, environment, recipient, currency, amount, payload digest, evidence versions, expiry, and nonce.
- The entry decision is durable before network I/O. A failed commit prevents the call.
- A post-commit crash, timeout, or lost response becomes UNKNOWN and reconciliation-only.
- A zero-result search does not prove that a remote object was not created.
- The owner can retract one exact accepted assertion version; the source, assertion, and hash-linked history remain, while the claim leaves current conflicts and invoice previews. Retraction is not secure erasure or recall of prior sharing.
- Six determinence measures are reported separately; no aggregate grants authority.

## Current status

The first session-only source-and-wake workbench is implemented: it imports bounded UTF-8 text into memory, validates exact byte spans, records owner-accepted assertions, and routes synthetic events into a deduplicated agent wake queue. A separate opt-in local-model proposal path is implemented with session grants bound to source digest, model digest, and proposal purpose. The model path has unit coverage for grant checks and exact quote validation, but has no retained live-inference or task-accuracy result yet.

The PayPal vertical slice is not complete. The sandbox-only OAuth/create/read/search client and its synthetic HTTP contract tests exist. The workbench builds a session-only exact invoice payload preview with integer minor-unit money, selected source-span/date checks, and same-scope temporal conflict detection. Every invoice line must link selected assertion versions and include an explicit owner passage-review choice; a deterministic literal amount/currency marker check reports whether markers occur together in its exact linked quote/span. This check does not establish semantic support, units, authorization, owner identity, or durable approval. The preview blocks overlapping claims with different values until the owner records explicit supersession; version order alone never chooses a winner. It does not reserve an operation, verify semantic support for invoice fields, or contact PayPal. The initial SQLite execution schema, process lock, startup epoch, conservative restart recovery, rollback high-water marker and quarantine, draft reservation, payload/evidence binding, one-use approval, atomic `BEGIN IMMEDIATE` entry, fake-transport ordering, exact readback comparison, zero/multiple/unique search reconciliation, and observation-state handling have focused tests. Migration 0002 and the workbench now support an append-only local receipt for future explicit Sandbox app-scope checks, without credentials, tokens, or raw scopes; the November 1 observation predates this receipt flow and is not in the current ledger. App scopes do not establish connected merchant identity. Durable evidence persistence and conflict/frontier evaluation, trusted six-gate evaluators, approval caller, provider-outcome and execution-receipt UI, owner-authorized quarantine release, full restore qualification, and the P0 acceptance campaign remain open. The November 1 OAuth-only probe reported invoice-read and draft-create app scopes; no invoice endpoint was called. This observation does not pass the provider-permission gate, so invoice calls still fail closed. All 50 candidate manifest rows remain `NOT_TESTED`. A provisional candidate requirement crosswalk is in `docs/P0-REQUIREMENT-MAP.md`; the owner adopted the exact v0.6 index on 2026-11-01, while final row mapping and independent oracle review remain open.
