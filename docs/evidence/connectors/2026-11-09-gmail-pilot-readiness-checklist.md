# Gmail private pilot owner packet

**Status: prepared for review; F17 remains Implementing.** No Google account or mailbox has been accessed. Owner's installed-candidate, protected-storage, Google project, dedicated-mailbox, and consent decisions are still pending. This packet closes setup definition only; it accepts no F17 or other row and authorizes no OAuth, mailbox read, real-data import, or local-model inference.

## First failure record

The earliest production stop is the service-owned protected-store gate, before Google configuration:

1. On Windows service startup, **configureProductServiceProtectedWorkflows** opens the protected store and reads its status in [service_windows.go](../../../cmd/bhg/service_windows.go).
2. When **RealDataImportAllowed** is false and the pinned synthetic-store checks pass, startup attaches only the fixed synthetic Passport restart workflow and returns. It does not read the Google Desktop client ID, create the Gmail client, or configure the Gmail API. A synthetic owner session does not bypass this stop.
3. The BHG product record still describes the SQLCipher store as synthetic-only and unqualified for real data. The focused startup contracts are **TestProductServiceSyntheticOnlyStartupNeverInvokesGmailFactory** and **TestDefaultProductServiceSyntheticOnlyStartupDeniesGmailAfterSyntheticOwnerSession** in [gmail_synthetic_startup_test.go](../../../cmd/bhg/gmail_synthetic_startup_test.go).

**Disposition:** keep RealDataImportAllowed false. Engineering and Owner must complete the installed protected-storage qualification and make the exact adoption decision before the service can expose real Gmail. No environment-specific package or running service was inspected as part of this code review.

After that gate is legitimately qualified, the next configuration stop is the public Google Desktop OAuth client ID. The product service reads only a bounded REG_SZ value at HKLM\SYSTEM\CurrentControlSet\Services\BHGProtectedState\Parameters\GoogleDesktopOAuthClientID. If it is absent or invalid, Gmail remains unconfigured and no OAuth flow or provider request starts. There is no Gmail route or adapter wiring gap found in the source: the routes, service composition, owner-session binding, source capture/read, Passport save, disconnect, and local source-forget path are present. They remain synthetic-contract evidence, not installed acceptance.

## Owner decisions and setup

- [ ] Owner approves the exact signed/verified installed candidate and the one-mailbox pilot purpose. Record its package SHA-256 and source SHA; do not use an unsigned or stale package.
- [ ] Engineering completes the candidate's protected-store, protected-credential, owner identity, same-user isolation, restart-recovery, and deletion-readback qualification. Do not change the store flag to make Gmail available.
- [ ] Owner selects a dedicated test mailbox that contains only fabricated business terms and a single new test message. Do not use or forward from Owner's or another person's working mailbox. Keep the address out of Git, CI, screenshots, and shared receipts.
- [ ] Owner selects the owner-controlled Google Cloud project. Enable the Gmail API and create an OAuth client of type **Desktop app**. Use only its public client ID; desktop clients cannot keep a secret confidential and the BHG flow uses PKCE.
- [ ] Keep the project in Testing for this private pilot. If it is an External project, add only the dedicated test mailbox as a test user. Do not publish the app or submit verification from this packet. Google's current guidance says Testing authorizations expire seven days after consent, including an offline refresh token when issued.
- [ ] Request exactly https://www.googleapis.com/auth/gmail.readonly. Google classifies this as a restricted, mailbox-wide scope. BHG's label/date selection, thread cap, and one-message pilot do not reduce the permission shown by Google.
- [ ] Only after the installed storage gate passes, configure the public client ID in the service Parameters registry key above as REG_SZ. Never store a client secret or token in the registry, repository, environment file, UI, or receipt.

## Pilot run: consent, exact passage, and Passport recovery

1. Confirm the installed package hash and the dedicated test mailbox. Put one synthetic message in the mailbox with no attachment and no real personal data; do not use a thread with unrelated messages.
2. In Gmail source review, select the test label/date window chosen by Owner (proposed bound: the last seven days), set the thread cap to one for this run, and keep attachment policy excluded. Before continuing, verify the target Google account and the single gmail.readonly scope on the external Google consent screen. Cancel if the account or scope differs.
3. The current adapter opens the system browser and listens on 127.0.0.1 at an ephemeral port with /oauth2callback; it uses PKCE S256, random one-use state, owner-session binding, and a bounded timeout. The successful browser return shows a local completion page. Do not replace this with an embedded WebView or fixed callback.
4. Select the single eligible thread and capture it into BHG. Inspect its subject, sender, date, and body. Select exactly one message and one exact UTF-8 passage; compare the quote to the displayed source. The adapter rejects threads with attachments and does not fetch attachment content.
5. Use the manual owner-selected Passport save for this pilot. Review the exact title, body, quote, message reference, and source digest; confirm the save with the required owner action. Save exactly one cited item. Do not use model assistance until Owner separately approves the pinned candidate, oracle, and exact source/model/purpose grant. See the [local-model decision packet](../model-evaluation/2026-11-09-zero-fee-local-model-decision-packet.md).
6. Read the saved item and redacted receipt back. Stop and restart the qualified service, complete a fresh physical Windows Hello/FIDO owner verification, reopen Passport, and confirm the same item, source/message citation, passage digest, and receipt are present without resaving.

## Disconnect and local deletion are separate actions

1. **Disconnect first.** Use BHG's explicit disconnect action. Confirm the account link, OAuth credential, and history cursor are removed. Verify a later sync/read requiring Google access is denied and produces no provider request. The current contract deliberately retains captured BHG sources after disconnect; source listing and local readback are owner-session operations that do not require a live Google connection.
2. **Delete the BHG copy separately.** Open the exact source-forget preview. Review the selected source digest and every linked Passport item. Confirm only that source and wholly derived Passport items are removed. Read back absence from the active source index and Passport after service restart; verify a sibling synthetic source/item remains. If any item has mixed provenance, stop and resolve it instead of deleting.
3. The operation is scoped to BHG's active store. Verify that the receipt's provider_message_deleted field is false, then open the dedicated test mailbox separately and confirm the original message is still present and unchanged. Stop if it is missing or changed. BHG requests read-only Gmail scope and has no mail-delete step in this path.
4. Do not describe the BHG operation as backup cleanup or secure erasure; the implementation makes neither claim.
5. Retain only a redacted receipt: package/source hashes, timestamps, opaque source/item references, digests, counts, restart result, disconnect result, and deletion/readback result. Exclude the mailbox address, message text, OAuth values, tokens, and local secret-store contents.

### Current UI path and evidence boundary

- In Workbench, open **Gmail source review**. In **Captured sources**, use **Refresh source list** and then **Open Passport source deletion review**. That handoff is available only with at least one captured source and a verified owner session; opening it does not disconnect or delete anything.
- In **Passport and personal data**, select the exact imported source and choose **Review source deletion**. Inspect the source SHA-256, Passport checkpoint, every exclusively derived item and its citation, any blocking mixed-provenance items, and the sibling counts. Close and reopen the preview if its source, item citation, or checkpoint changed.
- Choose **Confirm removal from BHG** only when the preview is exact and unblocked. The client performs the scoped forget, then fresh same-origin, no-store reads of the Passport snapshot and active Gmail source index. A confirmed result requires a newer Passport revision, target source/item absence, and the listed sibling sources/items still present. An unavailable, capped, stale, or inconclusive readback stays unresolved; do not retry the deletion.
- The disconnect surface is separate: under **Disconnect Google access**, check **I understand captured sources remain in BHG until separately deleted.**, then choose **Disconnect Gmail**. Its UI explicitly says the local credential and history cursor are removed while captured BHG sources remain. Refresh Passport after disconnect; do not treat the disconnect receipt as a current source list.
- Synthetic UI evidence on this branch exercises these labels, a selected Gmail passage with a rendered citation, local disconnect, scoped source/context deletion, fresh absence reads, sibling preservation, and reopening Passport from a new mounted view. It uses synthetic fixtures and same-origin fake API responses only. It does **not** exercise the rendered disconnect checkbox/button, installed service stop/start, live OAuth, a Google mailbox, or a real deletion receipt; those remain pilot acceptance work after Owner's owner gates.

## Source and test evidence

- [service_windows.go](../../../cmd/bhg/service_windows.go) documents and enforces the first production stop; [gmail_synthetic_startup_test.go](../../../cmd/bhg/gmail_synthetic_startup_test.go) proves the synthetic-only path does not read the client ID or invoke the Gmail factory.
- [runtime.go](../../../cmd/bhg/runtime.go), [oauth.go](../../../internal/connectors/gmail/oauth.go), [sources.go](../../../internal/connectors/gmail/sources.go), and [api_routes.go](../../../internal/experience/api/api_routes.go) contain the existing service composition, Desktop OAuth, exact source, and API paths.
- [GmailSourceReviewPanel.tsx](../../../apps/commitments/src/components/GmailSourceReviewPanel.tsx), [GmailPassportPassageReview.tsx](../../../apps/commitments/src/components/GmailPassportPassageReview.tsx), and [PassportPersonalDataPanel.tsx](../../../apps/commitments/src/components/PassportPersonalDataPanel.tsx) contain the owner-reviewed message/passage, Passport save, disconnect, and local forget surfaces.
- [gmail_product_lifecycle_sqlcipher_windows_test.go](../../../cmd/bhg/gmail_product_lifecycle_sqlcipher_windows_test.go) and [gmail_passport_scoped_journey_sqlcipher_windows_test.go](../../../internal/experience/api/gmail_passport_scoped_journey_sqlcipher_windows_test.go) exercise the synthetic SQLCipher disconnect, deletion, and reopen contracts. [gmail_privatepersonal_restart_windows_test.go](../../../internal/experience/api/gmail_privatepersonal_restart_windows_test.go) explicitly records that Passport save remains blocked on the unqualified synthetic store.
- These are source and synthetic-test results only. No installed package, live OAuth, Google mailbox, production store qualification, physical Hello/FIDO ceremony, or real-data recovery has been accepted.

## Local verification record

The service/source baseline for the earlier focused checks was 11c44999938b3926700c1a160b657f9fa12d541f. The two synthetic-only service startup gate tests passed in guarded run bc4c5623abeb450e9fbda58d96a8e2df (cmd/bhg, 6.993 seconds). Seven focused Gmail/Passport UI contract tests passed in guarded run 9f4b6cdd96b14186a168692fc365d8bf.

The test-only readiness barrier is commit d1e6b4043fe7fe2e62d932c702432acf40aa7e4c. The exact mounted late-create test passed 1/1 in guarded run ac73b78176c4426ab7bde46ba7df324c (362 ms). These jobs routed scratch and outputs to the private T: build root and projected at least 50 GiB free on C:.

On B branch code SHA `e9f8e11fd6f37ec1775de898f6433a0decc0c397`, the Gmail source-review, Passport passage, and mounted passage UI files passed 106/106 synthetic contract tests in guarded job `builder-b-gmail-ui-readiness`, run `6809f7d6753446b8a5f56fd492f53546` (projected C: free 55.78 GiB against the 50 GiB floor; scratch and outputs on T:). This pass includes the late-create readiness barrier. It used test fakes only; no OAuth, account, mailbox, or Gmail API access occurred.

The F17 service-startup consumer contract passed in guarded run 175a30d9ac964c2ab8b5f767e70907ef (cmd/bhg, 5.882 seconds). It uses the synthetic protected-store fixture and fake Gmail adapter; it proves startup composition and replay-safe local-source readback only.

The focused tagged SQLCipher run stopped at compilation with “fatal error: sqlite3.h: No such file or directory” in run ce54ab6e5a6c4f6d843213417f4ddf59; none of its SQLCipher tests executed. This is a local toolchain blocker, not a product test result. The UI tests are synthetic contract tests, not a rendered installed-service or Google acceptance.

At B branch SHA `32ed7ec030fca374dd24f5c2ac1a6f7ed1988bf5`, the disconnect-then-forget contract passed 1/1 in guarded job `builder-b-passport-delete-contract`, run `89736d4c02ac45069b04f7d33de7d2aa`; the mounted selected-passage, disconnect, scoped-forget, and reopen journey passed 1/1 in guarded job `builder-b-passport-delete-mounted`, run `7caeee2cb9344f7b9a963ba05d1fd02b`. Both projected 59.75 GiB free on C: against the 50 GiB reserve and routed scratch/output to T:. Tests used synthetic message/source/context fixtures and fake same-origin responses only. The mounted test simulates an UNKNOWN lost deletion reply and confirms fresh readback without a second write; this is labeled synthetic fault injection, not a provider or installed-service failure. No restart-service claim follows from these UI tests.

Official Google references: [Desktop OAuth and PKCE](https://developers.google.com/identity/protocols/oauth2/native-app), [Gmail scopes and restricted-scope classification](https://developers.google.com/workspace/gmail/api/auth/scopes), [Testing audience and seven-day authorization expiry](https://support.google.com/cloud/answer/15549945), and [restricted-scope verification requirements](https://developers.google.com/identity/protocols/oauth2/production-readiness/restricted-scope-verification).
