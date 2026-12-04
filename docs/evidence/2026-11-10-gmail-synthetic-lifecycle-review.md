# Gmail synthetic lifecycle review — 2026-11-10

Reviewed delivery baseline: `e1f111e7703714f08c969cee87ece7c095ae1cb4`.

## Mounted evidence map

- `GmailSourceReviewPanel.journey.mounted.test.mjs` mounts the Gmail panel and drives synthetic read-only connect, bounded thread selection, exact-message capture, UTF-8 passage selection, owner-written Passport wording, source/message/quote digest readback, disconnect, and reopen of the retained BHG source without another Gmail thread read.
- `PassportPersonalDataPanelRemount.test.mjs` mounts the selected-passage review and Passport consumer, checks the saved exact citation, disconnects Gmail, remounts against the retained BHG copy, then forgets only the selected source and derived item. Its lost-reply recovery is GET-only and verifies that the independent source and context sibling remain. It makes no provider-message write.
- `GmailSourceReviewPanel.test.mjs` already covers lost-disconnect UNKNOWN state, fingerprint-only recovery storage, exact account and sibling digest checks, restart/remount at the session layer, and no second DELETE. The rendered recovery panel had only static/session coverage, so the accompanying mounted regression definition closes that UI evidence gap: `mounted Gmail panel resumes a lost disconnect with read-only recovery after remount`.

The route is covered by synthetic test definitions across mounted components. This review did not run tests or build artifacts, and it supplies no live Google, mailbox, installed service, or authenticator evidence.

## First real dependency

Before Gmail consent, the signed installed package and service-owned protected storage must be qualified with Owner physically present: actual Windows Hello/FIDO, same-user denial, service restart and fresh-login recovery of the same item, and scoped BHG-copy deletion readback. `RealDataImportAllowed` remains false until that gate is accepted. Afterward, Gmail still needs Owner's separate choice of a dedicated test mailbox and owner-controlled Google project/client, followed by the exact read-only consent and callback pilot. The existing `docs/GMAIL-PRIVATE-PILOT-OWNER-SETUP.md` remains the owner checklist; no credentials or mailbox data belong in this artifact.
