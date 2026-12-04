# F24 exact sync-mismatch recovery UI evidence

## Candidate and behavior

- Source integration commit: `2f85bc523fc73c1107a1867d1ecb7e2f9550d130` (based on product code from `c63f64ffa6873e80231ce1442dfff7825c402da5`).
- The synthetic recovery screen compares the saved exact batch with a fresh read of the current device cursor, batch digest, and redacted event identities.
- A changed batch keeps acknowledgement disabled, including when an old confirmation was already checked. A fresh read of the same saved batch is followed by a new explicit confirmation before the exact acknowledgement request.
- No-op receipt recovery checks current events again and can retrieve only the saved no-op receipt; it cannot acknowledge newer events. Unreadable current state is shown as unknown.

## Verification

- `node --test src/components/FamilyDeviceSyncAckReloadRecovery.test.mjs src/components/FamilySharingPanel.test.mjs` passed **76/76**.
- `npx.cmd tsc --noEmit` passed.
- The full Commitments suite passed **817/817** after F16 and F24 integration.
- `npm.cmd run build` rebuilt the Commitments and Continuity embedded applications successfully. Vite retains its existing Workbench chunk-size advisory.

## Evidence boundary

This uses fixed synthetic devices, batches, and receipts with fake API responses and server-rendered component markup. The current protocol has no separate acknowledgement operation ID; recovery binds the exact saved adult, compartment, device, cursor range, batch digest, and event identities. No real phone, independent adult, qualified encrypted-store workflow, installed application, or browser session was exercised. This evidence does not accept F24.
