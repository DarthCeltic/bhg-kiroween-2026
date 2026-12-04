# Two-app variable-rate judge journey requirements

## Scope

Provide an account-free synthetic Commitments and Continuity journey that opens by one fixed case ID. All data is fabricated. The case is a browser-profile sample, not protected BHG storage or owner authority.

## Commitments

- Start with four hours at USD 100.00 per hour and USD 400.00.
- Let the judge enter a new positive USD hourly rate with at most two decimal places. Calculate the four-hour total with integer cents and show the exact generated synthetic V2 passage before import.
- Refuse to import an unchanged rate or invalid amount.
- Importing a changed rate shall stale the V1-dependent approval while an unrelated synthetic mileage review remains current.
- The corrected draft shall refuse the old approval, show the new rate passage and total, and keep invoice sending/payment actions unavailable.
- Disconnecting after impact review or a synthetic preview receipt shall close the fixture while preserving its saved source versions, rate, entrance correction, stale V1 approval, and any approved V2 preview state.
- Returning by the fixed case ID shall reopen that disconnected record without clearing browser-profile data. The owner can reconnect to the prior receipt or impact view.
- From a current V2 preview receipt, the owner may try another positive rate. The changed source invalidates the previous V2 preview approval, leaves the original V1 approval stale and the unrelated mileage review current, and requires a new source review and explicit fresh approval.
- Confirmation of a corrected draft shall not carry between rate revisions, including when both revisions occur in the same mounted screen.
- The shared case shall retain the exact rate, source versions, dependent approval state, unrelated approval state, and preview step under a fixed schema.

## Continuity

- Show a separate synthetic arrival-plan source with a bounded entrance correction and immutable event time and mileage.
- Applying the entrance correction shall create a visible V2 while preserving event time, mileage, and the Commitments invoice calculation.
- Show both entrance versions and source references.
- Commitments and Continuity links shall carry the fixed case ID and omit `rate_cents`; Continuity shall read the rate and corrected entrance from the shared case.
- After reload or a clean case link, both apps shall reopen the same rate, stale approval, and corrected entrance by case ID.

## Storage and boundaries

- Store only the one fixed judge case with an exact, versioned schema under browser-profile localStorage shared by the same-origin apps.
- Reject unknown or inconsistent saved fields and leave malformed stored values untouched.
- Accept the disconnected-plus-approved state only when the fixture is disconnected, both V1 and V2 are present, and the V1-dependent approval remains stale.
- Name the actual storage scope in both apps. Do not imply protected service storage, Windows Hello, durable recovery, or clean-machine owner proof.
- Keep the existing fixed cited Continuity note contract and key unchanged and separate from this judge case.
- The journey shall require no user account, Cisco reservation, credential, model, agent wake, network request, or provider action.
- Invoice sending and payment recording remain unavailable.
