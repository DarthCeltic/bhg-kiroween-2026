# Two-app variable-rate judge journey tasks

- [x] Replace the fixed V2 rate with a bounded editable rate and integer-cent calculation.
- [x] Require a changed rate and explicit passage confirmation before the synthetic V2 import.
- [x] Trace the entered rate through stale-approval refusal, corrected draft, and preview receipt.
- [x] Add a Continuity arrival-plan correction that preserves event time, mileage, and invoice total.
- [x] Link the same synthetic case by fixed case ID with no rate query parameter.
- [x] Persist and reopen the exact rate, stale approval state, and entrance correction in one strict shared browser-profile case.
- [x] Keep the existing fixed browser-profile note sample separate and unchanged.
- [x] Add case schema, reload, rate validation, calculation, source-history, and preservation checks.
- [x] Preserve a receipted case across disconnect/reopen and reconnect without clearing the shared browser-profile record.
- [x] Support another changed rate from the returning receipt, stale the prior V2 approval, require fresh same-screen confirmation, and preserve the unrelated Continuity correction.
- [x] Run the relevant checks through the guarded local entry point and exercise the two-app links in the browser.
- [x] Reopen the saved judge case by ID and verify the displayed browser-profile storage scope in both apps.

## Browser-profile verification note · 2026-11-14

The DevNet Chrome profile displayed the existing `$380.00` / East service entrance case. Astra separately verified `$373.00` / South service entrance in the isolated in-app browser profile. These are independent browser-profile records by design; both were preserved, and neither was reset or overwritten.

## Returning-rate correction · 2026-11-21

The returning `$350.00` case exposed a valid receipted state that the strict saved-case validator rejected after disconnect. The state machine now reopens the existing receipt, supports a second rate without deleting the case, and requires a fresh corrected-draft confirmation in the same mounted view. Guarded focused tests passed 19/19, including the `$330.00` second rate, stale V1 approval, retained unrelated mileage status and Continuity entrance, and no storage removal. The updated binary still needs independent browser review; this test result does not establish service-owned storage or an external provider action.
