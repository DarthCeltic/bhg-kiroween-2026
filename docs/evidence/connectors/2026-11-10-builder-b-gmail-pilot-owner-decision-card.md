# Owner decision card: one read-only Gmail pilot

**Status:** pending owner decisions. This card creates no Google project, OAuth client, consent, mailbox access, or BHG grant. Do not send passwords, client secrets, OAuth codes, tokens, or mailbox contents here.

## First gate: protected installed service

The current service reports `RealDataImportAllowed=false` and stops before loading Google's client ID or constructing Gmail. Keep that flag false. Owner must first approve the exact signed package for the private pilot; engineering must qualify protected storage and credentials, physical Windows Hello/FIDO owner verification, same-user denial, service restart recovery, and exact BHG-copy deletion readback. The current synthetic tests and code review do not establish those installed properties. No Google setup or consent should begin before this gate passes.

## Owner's Google choices, after the first gate

- **Account:** choose one dedicated test mailbox containing only one newly created fabricated business message. Do not use a working/personal mailbox or include real personal data. Keep its address out of chat, Git, screenshots, and shared receipts. Confirm this exact account on Google's consent screen; cancel if it differs.
- **Project and client:** choose an owner-controlled Google Cloud project, keep it in Testing, enable Gmail API, create a **Desktop app** OAuth client, and add only the dedicated mailbox as a test user if the project uses an External audience. BHG uses the public client ID only; no client secret is needed. After the protected-service gate, engineering configures that public ID as `REG_SZ` at `HKLM\SYSTEM\CurrentControlSet\Services\BHGProtectedState\Parameters\GoogleDesktopOAuthClientID`. Do not place the ID or any credential in this card or chat.
- **Permission:** consent to exactly `https://www.googleapis.com/auth/gmail.readonly`. This is mailbox-wide and restricted. BHG's date/label filters and one-thread pilot do not narrow Google's permission. Stop if the consent screen shows another account or scope.
- **Redirect:** the Desktop flow opens the system browser and generates `http://127.0.0.1:<ephemeral-port>/oauth2callback` for that flow, with PKCE S256 and one-use state. There is no fixed callback port to register. Keep the project in Testing; do not publish it or seek broader verification for this private pilot.

## One-message journey

1. Create one fabricated message with no attachment and no unrelated thread messages. In BHG Gmail source review, set the owner-approved label/date window, cap the run at one thread, and leave attachments excluded.
2. Start the owner-approved system-browser consent flow. Verify the dedicated account and the single `gmail.readonly` scope before approving. BHG captures only the selected thread; inspect its subject, sender, date, and body.
3. Select exactly one message and one exact UTF-8 passage. Compare the quote with the displayed source and check the source/message reference and digest. Save one Passport item manually using your own wording; inspect the exact quote, citation, and redacted receipt.
4. Stop and restart the qualified service. Complete a fresh physical Windows Hello/FIDO owner check, reopen Passport, and verify the same item, message/source citation, passage digest, and receipt without saving again.

## Disconnect and delete are separate

- **BHG disconnect:** choose **Disconnect Gmail** and verify BHG removes the local Gmail credential, account link, and history cursor while retaining captured BHG source copies. BHG disconnect does not revoke the separate Google account authorization. If Owner wants Google to revoke its authorization too, he must do that separately in his Google account. BHG has no provider-write step here.
- **Forget the BHG copy:** in Passport, open the exact source-deletion preview and review its source digest, every derived item, and the store revision. Confirm only the exact source and context items wholly derived from it; mixed-provenance items block deletion. After restart, read back target source/item absence and sibling preservation. Require `provider_message_deleted=false`, then separately verify the original test message remains present and unchanged in Gmail.
- Treat an unavailable or ambiguous readback as `UNKNOWN`; reconcile with read-only reads and do not resend the deletion. This removes data from BHG's active store only; it does not clean backups or prove secure erasure.

## Owner decisions requested

1. Approve or defer the exact signed package and one-mailbox pilot purpose; complete protected storage and owner qualification before Google setup.
2. After that gate, choose the dedicated Google Testing project, test mailbox/user, Desktop client, and the exact read-only scope above. The mailbox address remains owner-controlled and is not requested in this card.
3. At consent time, verify the exact account/scope and use the generated ephemeral loopback redirect. At the end, decide separately whether to revoke Google's account authorization in addition to using BHG's local disconnect.

The detailed source/test boundary is in the [Gmail end-to-end evidence audit](2026-11-10-builder-b-gmail-end-to-end-evidence-audit.md) and the [pilot readiness checklist](2026-11-09-gmail-pilot-readiness-checklist.md). Neither substitutes for the first protected-service gate or claims live acceptance.
