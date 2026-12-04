# Synthetic cashflow, Plaid, and PayPal UI checks

## Scope

Ran one serial mounted/component pass over the account-free cashflow example, the Plaid Sandbox owner panel, and the synthetic PayPal draft readback preview. This used only fixed synthetic fixtures and fake local responses. No real bank/Chime account, credentials, provider request, or payment action was used.

## Result

The guarded command

```text
node --test --test-concurrency=1 src/components/AdaptiveBudgetPlannerPanel.test.mjs src/components/PlaidSandboxOwnerFlowPanel.mounted.test.mjs src/SyntheticPayPalReadbackPreview.test.mjs
```

ran from `apps/commitments` and passed **26/26** at guard run `dda9b7b592c04d1fa789caaa3d68bead`. The guard projected 50.9 GiB free on C: against the 50 GiB floor and released its reservation at completion. The exact guard receipt is retained at `<private-build-root>\handbacks\2026-11-22-calendar-revision-protected-service\v1\guard-receipts\dda9b7b592c04d1fa789caaa3d68bead.json`.

The assertions cover:

- explicit synthetic scope review, a distinct empty first read, later complete account update, and a pending-to-posted correction without double-counting;
- pause, disconnect, reconnect review, erase, a manual $600 expected payday, and moving payday to Monday while preserving the 30-day close and exposing the weekend shortfall;
- Plaid Sandbox account reads only after a user action, plus a fake no-store credential-slot flow;
- exact PayPal draft readback, changed-field review, uncertain result handling, and no retry/payment/write action.

These are synthetic UI and model checks, not live Plaid/Chime/PayPal qualification or protected account-storage evidence. The candidate's normal user path continues to label the bank example synthetic and keeps the production provider flow gated.
