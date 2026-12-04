# Financial account activity

Status: proposed integration scope. The current Commitments cashflow planner remains manual and synthetic; no Plaid, Chime, or live PayPal transaction account is connected. See the dated [provider research](../../../docs/evidence/finance/2026-11-14-provider-integration-research.md) for source-backed API findings and checkout inventory.

## User outcome

The owner can review activity from selected financial accounts alongside household commitments, understand which provider supplied each value and when it was last observed, and choose explicitly whether reviewed activity informs a cashflow plan.

## Scope

- Plaid Transactions is the planned bank and credit account aggregation path. Chime is an institution reached through Plaid where current institution, product, OAuth, and account coverage permit; BHG does not claim a separate direct Chime data API.
- PayPal remains a separate provider integration. BHG already has broad PayPal code and read surfaces, but transaction and balance search currently use synthetic providers and report no external provider contact. The PayPal invoice-draft path remains governed by its separate P0 specification.
- The first connected-data milestone is read-only activity review. Transfers, card funding, payment initiation, invoice sending, payment recording, refunds, and account changes are out of scope.
- Cash App, Venmo, payroll sources, and other providers remain a coverage and permission investigation until their supported APIs, scopes, and terms are documented.

## Requirements

1. The connection flow shall identify the provider, exact institution and selected accounts, requested data products, purpose, retention, and last successful update before the owner authorizes access.
2. Plaid Link shall request only the Transactions product for the selected account activity use case. Link tokens, secrets, access tokens, and provider calls shall remain inside the execution plane and its qualified credential store. The browser shall receive only the short-lived Link token and a redacted connection result needed for the visible flow.
3. BHG shall treat institution support and product coverage as runtime provider evidence. A static coverage list or a Chime help page shall not establish that a particular BHG connection, account, or product is available.
4. Plaid transaction synchronization shall use `/transactions/sync`, retain the opaque cursor only in qualified protected storage, collect all pages before atomically applying an update, and restart a failed paginated update from its original cursor when Plaid reports a mutation during pagination.
5. The normalized activity record shall retain provider, institution/account binding, source transaction identity, amount, currency, pending or posted state, authorized and posted dates when present, source-observed time, and a link to the exact source receipt. Currency and integer minor units shall remain explicit; unsupported currencies shall not be combined into a USD forecast.
6. Added, modified, and removed provider transactions shall be represented as versioned changes. Pending-to-posted replacement, unmatched removals, refunds, and provider corrections shall remain visible and shall not create duplicate spending or erase the prior evidence history.
7. A pending transaction, a planned or expected deposit, or a PayPal invoice draft shall never be counted as cleared funds. Provider balances shall retain the provider's balance type and timestamp; cached or stale balances shall not be described as real-time.
8. Webhooks shall be treated as untrusted update hints. The receiver shall authenticate the provider signature, deduplicate deliveries, bind the event to an authorized Item, and fetch the authoritative change set through the cursor-based sync operation.
9. The owner shall be able to pause and revoke one connection, inspect its last read and scope, and request deletion of the associated token and local activity. Revocation or missing OS/account permission shall stop further reads and prevent a broader-scope fallback.
10. Imported financial data shall not be sent to a model or another service by default. Any later analysis grant shall name the exact source/account, source version, model or destination, purpose, fields, and expiry, and shall be rechecked at use time.
11. Until protected storage, same-user process isolation, owner authorization, and deletion/recovery gates qualify, all activity fixtures and demonstrations shall remain synthetic and session-only. No real account token, transaction, balance, or personal identifier may be retained by this candidate.
12. PayPal reporting reads and invoice operations shall use separate operation and permission records. The P0 flow shall remain draft-only; sending invoices and recording payments stay disabled.

## Acceptance boundary

This specification and official documentation establish an implementation plan only. Acceptance requires a named build, provider Sandbox conformance using synthetic accounts, a qualified protected token/data store, live UI review of account selection and revocation, independent checks for cursor replay and pending/posted transitions, and exact evidence that no provider write route is reachable. No such account-connected acceptance is claimed by this document.
