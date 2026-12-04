# Nov 19 Plaid transaction lifecycle normalization

## Result

The synthetic Plaid Sandbox sync candidate now normalizes pending-to-posted lineage before its atomic commit. A posted transaction that names a pending predecessor retires that predecessor even if the same batch omits the separate removal entry. If the pending and posted rows arrive together, only the posted row remains active. Explicit removals are preserved once, and ambiguous or conflicting lineage fails closed. The protected storage adapter repeats normalization before persistence.

The existing account-activity model continues to keep manual expected income separate from provider transactions and current balance separate from available balance. The UI now shows a clearly labeled synthetic cross-provider transfer-match preview with opposite-sign bank-shaped and PayPal-shaped example rows. The matcher does not automatically drop or net rows, and the preview is not an owner-review workflow for connected providers.

The page-only activity sample now stages balance and manual expected-income changes as explicit proposals. It displays the projected field with the exact sample source and receipt, leaves the plan unchanged until acceptance, and discards a proposal if the source/receipt or exact plan snapshot changes before accept. Rejection is side-effect free. These controls exercise owner review only against the synthetic sample and do not compose a provider connection.

## Verification

Guarded job `plaid-lifecycle-focused` (`b0786c4114f84a92a2bfa438c023a02e`) ran targeted synthetic tests in `internal/finance`, `internal/execution`, and `internal/storage/privatepersonal`; all three package results passed. Coverage includes same-batch normalization, explicit removal deduplication, malformed lineage refusal, coordinator projection, and protected-store active-row/tombstone state for both prior-batch and same-batch replacement. The 2 GiB estimate projected 50.04 GiB free on C: against the 50 GiB reserve; private T: build storage was available. The full `internal/finance` package then passed under guarded job `plaid-lifecycle-finance-suite` (`a5fc8b9e0fbf47ff9dae6f4f55d299ed`), with a 1 GiB estimate and 51.04 GiB projected free.

Documentation integrity checks also passed: project-index references and F01–F28 map consistency passed **3/3** (`synthetic-transfer-project-index`, run `c47fa5187c6145d883584c26e0b49fbe`), and text integrity passed across **2,326 UTF-8/LF files** (`synthetic-transfer-text-integrity`, run `8a7427ed14b942a69d617d2142f2441d`).

The mounted Commitments synthetic account-activity suite passed **22/22** (`finance-proposal-review-ui`, run `e154393a631f4ec7b1377a6c739d4e4c`). It verifies that the transfer preview displays both synthetic rows without changing the plan/forecast, and that balance/expected-income proposals remain preview-only, stale proposals are discarded, and accept/reject actions are explicit. The earlier TypeScript and production Vite build passed under `synthetic-transfer-review-build` (`a3208941d759495a8619afc88314419a`) into the private T: output directory. The build retained the current large-chunk warning and ineffective PayPal dynamic-import advisory; checkout static assets were not overwritten.

## Boundary

These are synthetic unit tests, an in-memory fake-provider response, and a synthetic-only rendered preview/proposal. They do not establish a live Plaid read, Chime support, connected PayPal reporting, real account access, installed owner acceptance, real-money accuracy, or qualification of the protected store for real personal data. No real account data or provider credentials were used.
