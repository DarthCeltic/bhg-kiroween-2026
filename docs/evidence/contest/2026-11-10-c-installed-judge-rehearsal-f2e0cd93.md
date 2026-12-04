# Private installed-app judge rehearsal card

**Status:** Instructions only. Fresh-machine rehearsal: **NOT RUN**. Kiro-use evidence: **NOT CAPTURED**. No screenshots, test results, package, install, Hello/FIDO ceremony, service restart, or recovery result were produced for this card. Keep it private.

## Source and installed evidence boundary

- Reviewed source base: `f2e0cd93f801321cda9691b5ffed58c5988b7b7b` on `codex/delivery-synthetic-20261110`. Source fix `d5e44a277e481339f9a6ed06a6ce66b37950c99c` is an ancestor; it has not been rebuilt or installed as part of this handback.
- The separately installed private package is BHG `1.0.0.69`, manifest commit `e80be7ac7d2b8829edd1b8096b33a4e4e4812293`, package SHA-256 `CC36F6B7452A0D15887A5D00765D458CB4EBBA121FDA45D3FFBF25E7ED7A7EDA`, signer `CN=BHG Private Local Candidate` (thumbprint `68A8983A48D1282FC872BD47D3300255B6BF4295`). This is an older package identity, not a package built from `f2e0cd93`; do not use it as the judge candidate for this source.
- On the existing owner host, Owner's package-bound service repair succeeded. The subsequent `.69` app activation created and immediately destroyed the app container before a window appeared. Event 200 recorded `reason=pipe_request`; there was no accepted-client Event 202. No Hello/FIDO prompt, protected GET, item save, restart, fresh login, or receipt/readback was observed. The source-side token-query fix is still unqualified in an installed app.
- The old `6f52ccccdac2a353a466151f6dec990bd37599a6` QA host returned HTTP 409 for protected Continuity GET. That is historical evidence for that host, not a result for `.69` or a future package. A fresh Vite route without a core may return 502; either 409 or 502 is a stop before item actions.

The first installed stop remains app activation before the window. The next package must be bound to the exact reviewed source SHA and have its package identity, signature, service image, and installer hashes verified before a second tester starts. This worktree did not run tests, build, or package.

## What an independent tester can do

After Owner approves a disposable Windows 11 x64 machine, an independent tester can inspect only the fixed synthetic journeys. No Owner mailbox, Google or PayPal credentials, provider-write credential, private business data, or paid AI is required. The tester must not use Owner's Windows account or authenticator. Owner must decide whether the second tester uses a separate local account and their own Hello/FIDO enrollment, or only observes Owner's owner-authenticated steps.

The two app journeys stay distinct:

1. **Commitments - Documents & Watch.** In the installed BHG shell, open Commitments, choose Documents & Watch, and use the synthetic route `mode=synthetic-preview&demo=documents-watch`. Click **Open synthetic document**, **Review this exact passage**, check **I reviewed this exact synthetic passage and source reference.**, then click **Add V1 to this page preview**. Click **Review the V2 change**, check **I reviewed the changed passage. Importing it does not approve an external action.**, then click **Add V2 to this page preview**. Confirm the V1-dependent approval is stale/refused. Click **Review the corrected draft preview**, check **I approve only this corrected synthetic example for a page-memory receipt.**, then choose **Record fresh synthetic approval** and **Show synthetic preview receipt**. The fixed example changes 4 hours at USD 100 (USD 400) to 4 hours at USD 90 (USD 360). The receipt `SYNTHETIC-PREVIEW-RECEIPT-001` says `DRAFT PREVIEW - NOT CREATED OR SENT`. This is page-memory evidence, not a PayPal Sandbox DRAFT, provider receipt, or service-persistent approval. Do not send an invoice or record a payment.
2. **Continuity - protected synthetic cited note.** Open the normal Continuity workbench, not the browser-only preview. Confirm that protected access is ready before using any item control. In the fixed synthetic panel, choose **Save fixed cited note**; review the exact passage and citation, check **I reviewed this exact synthetic passage and want its citation attached to the new item.**, then choose **Save fixed V1 note**. Inspect the protected readback reference. Open the item, choose **Correct this exact version**, review the fixed correction `The planning session remains Thursday at 4:00. Recheck room access with the organizer on Wednesday.`, check the exact-correction confirmation, then choose **Save fixed V2 correction**. Inspect citation and V1/V2 history. Choose **Build a share preview** only to review the selected local packet; do not send it. Stop the app for the authorized service restart. After restart, sign in again and choose **Refresh protected list**; verify the same item, citation hashes, current version, and history from the protected API. Finally choose **Forget exact item**, confirm the exact version, choose **Forget this item**, and verify a fresh protected read no longer lists it. This is synthetic-only candidate behavior; absence from a list is not proof of secure erasure.

Continuity's UI calls its item result a **Protected readback reference (not a signed receipt)**. Record the item/version/citation fields, current-list ETag, service revision, and any API receipt fields returned. An ETag is a state token, not a receipt or authority. Do not describe a browser reload, localStorage preview, mocked test, or local share preview as service restart recovery or external delivery.

If the normal Continuity protected GET fails, capture the exact status and redacted response, confirm no write followed, and stop. Do not use browser storage as a fallback and do not retry an ambiguous write. Keep `RealDataImportAllowed=false`; do not enter arbitrary text or private data. This card does not authorize Gmail, model-provider access, PayPal, invoice sending, payment recording, or production money. Any separate local model proposal or Sandbox DRAFT requires its own candidate and owner-approved gates.

## Owner steps and exact order

1. **Owner chooses the rehearsal target.** Approve the separate machine/VM, standard test account, and whether another person may use an independently enrolled test authenticator. Do not reuse Owner's mailbox or give the tester Owner's login or authenticator. The current `.69` activation failure means the second tester must wait for the exact-source replacement package before attempting these clicks.
2. **Root provides the qualified artifact.** Supply the full source SHA, package SHA-256, signed package identity/publisher/thumbprint, package manifest revision, protected installer/bundle hashes, and exact service executable/image hash. The target package must be built from the reviewed source; the existing `.69` hash above is not a substitute. Keep installation to the owner-approved disposable path and the signed, package-bound installer instructions. Do not broaden system trust policy or run an unsigned package.
3. **Owner/admin installs and validates.** Verify the bundle and installer hashes/signature, install using the reviewed owner procedure, and read back the package identity and service binding. Keep the owner a standard account for normal use. If activation exits before a window, stop and retain the exact log/result; do not proceed to Hello or an item write.
4. **Owner is physically present for Hello/FIDO.** Only after the window opens and the protected service binding is verified, complete the actual OS-backed enrollment/login and action confirmation for the fixed synthetic note. Retain the result type and timestamp only; never record a PIN, biometric, recovery secret, or authenticator secret.
5. **Run the synthetic journey.** The tester can observe the non-sensitive Commitments walkthrough and fixed Continuity note. Root/operator performs the approved service stop/start after the first confirmed save, recording service PID, start time, executable path/hash before and after. Owner completes a fresh Hello/FIDO login and the app performs a new protected GET. Do not resubmit the save after a lost/unknown reply; read current state first.
6. **Verify denial and deletion before any private data.** Using only the synthetic record, run the scoped same-user denial check and retain the exact denied result. Then forget the exact current version and verify absence from a fresh protected read, including after a service restart if the owner-approved test plan requires it. Never treat list absence alone as secure erase.

If the app or protected read remains unavailable, record that as the first failure and stop. Do not install the old package, change trust settings, weaken the protected-storage checks, or switch to the browser-only preview to claim the installed journey passed.

## Evidence capture template

Keep the result private and redacted. Do not capture screenshots for this checklist.

```text
Fresh-machine rehearsal: NOT RUN / PASS / FAIL (select only after observed)
Independent tester and approved machine class (no personal account identifiers):
Source SHA / package SHA-256 / package family-version / publisher thumbprint:
Installer and service image hashes / approved install path:
Windows build / account class / WebView2 runtime version:
Start-menu launch time / window opened: yes-no / exact first failure:
Service PID-start-image hash before and after restart:
Hello or FIDO used: yes-no / result and timestamp only (no credential data):
Continuity GET status / redacted body / service revision:
Synthetic item ID / citation source and quote hashes / version-history fields:
Readback label: signed receipt / API receipt / protected readback reference / other:
Fresh-login readback matched exact item and citation: yes-no
Same-user denial result (synthetic only):
Forget result / fresh-list absence / post-restart absence:
Commitments synthetic result / exact preview receipt / provider writes: none:
Screenshots: NOT CAPTURED
Kiro use: NOT CAPTURED
Public release or submission: NOT DONE
Remaining failure, owner, and next action:
```

## Kiro and public status

Kiro use remains **NOT CAPTURED**. Owner must open a visible Kiro session rooted at the exact approved worktree, perform a real Kiro action tied to a specific spec/steering/code change, and retain the actual action record, before/after diff, and resulting SHA. This Codex documentation edit is not Kiro evidence. Do not change workspace trust or infer Kiro use from a repository marker.

Fresh-machine rehearsal remains **NOT RUN**. Artwork/brand redistribution, package-notice closure, eligibility/prior-work disclosure, and public release remain owner decisions. This card authorizes no upload, registration, publication, or submission.
