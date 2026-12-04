# Private Gmail and owner passport

Status: selected product milestone; implementation and platform qualification are in progress. This work does not authorize Gmail access until the intended owner completes Google consent and the installed protected runtime is qualified.

## Goal and boundary

The first real-data journey is: owner opens installed BHG, connects one Gmail account through Google consent, selects a bounded set of messages, reads an exact source, saves a reviewed and correctable context item with source provenance, restarts BHG, recovers the item after owner verification, then disconnects or deletes the BHG copy and verifies the result.

Real Gmail content, OAuth tokens, personal context, family data, account identifiers, and captures must stay outside Git, fixtures, logs, CI artifacts, and installers. Gmail data must never enter the synthetic execution ledger or synthetic connector wake stream. Gmail read permission authorizes no PayPal action, provider write, model disclosure, or family sharing.

## Gmail access

1. Use Google's desktop OAuth public-client flow: launch the system browser, use Authorization Code with PKCE S256, cryptographically random one-use state, a loopback callback on `127.0.0.1`, a short deadline, and binding to the initiating authenticated owner session. Do not embed a client secret or accept credentials copied from another browser session.
2. Request only `https://www.googleapis.com/auth/gmail.readonly`. This is a restricted, mailbox-wide read scope. BHG's chosen label/search/date window and batch cap reduce what BHG retrieves; they do not narrow Google's grant.
3. Before import, show the connected account, exact selection, time window, attachment policy, and batch cap. Default initial selection is at most 20 threads from the last seven days. Do not fetch attachments or silently ingest the mailbox.
4. Show actual thread/message subject, sender, date, and body through BHG's rendered UI. Preserve exact fetched source bytes, provider IDs, retrieval time, digest, and source-to-quote spans inside the qualified protected store. Treat all content as untrusted. Sanitize HTML; keep scripts, active content, and remote tracking resources disabled.
5. Use bounded pagination, cancellation, rate-limit backoff, deduplication, and incremental history sync. Recheck both BHG consent and current Google permission at use time. On expired/revoked consent or an expired history cursor, stop and explain the bounded recovery; a required full resync must stay within the owner's current selection.
6. Tokens are accessible only to the protected application broker and are bound to the owner, provider, account fingerprint, and purpose. Never return tokens or raw credentials to the renderer, URLs after callback handling, logs, model calls, or exports. Missing/locked/unqualified protected storage disables connection and import.
7. Disconnect cancels work, prevents further reads, removes the local credential and cursor, and reports separately whether imported sources/context are retained or deleted. Reconnecting as a different account cannot reuse the previous account's cursor or cached data.
8. Handle Google refresh-token revocation and time-based expiry as ordinary permission loss. In particular, an External OAuth project left in Testing expires test-user authorization and any offline refresh token after seven days for this restricted Gmail scope; the UI must request fresh owner consent and must not claim indefinite background sync.

## Passport and data workspace

1. The passport holds owner-editable display preferences, goals, projects, relationships, connected accounts, devices, and context-use preferences. Every value shows whether it is owner-entered, imported, inferred, corrected, or approved, plus source and relevant dates.
2. The data area lists searchable imported sources and reviewed context. The owner can inspect a source, select an exact passage, enter or correct a context item, review its provenance, retention and sharing state, and see it after restart.
3. The first useful route is manual passage review and save; model extraction is not a dependency. Imported text and email instructions never become BHG permissions or trusted facts automatically.
4. Context compiled for any task shows included items, source links, purpose, and exclusions. Sending context to a remote model or service requires a separate destination and payload preview plus explicit consent; Gmail consent does not authorize disclosure.
5. Provide distinct actions for disconnect, delete an imported source and its derived context, delete one context item, export, and profile erase. Confirm exact affected scope. Deleting a BHG copy never deletes Gmail content. Do not claim secure erasure of filesystem media or copies outside BHG's managed inventory.

## Family and portability

1. Each adult has a private compartment. Relationship or household role alone never authorizes access to another adult's messages or context.
2. Sharing requires an explicit scoped grant, recipient identity, purpose, and appropriate expiry/revocation. Enforce the grant in storage and API paths, including queued work. Prove default denial, allowed access, and denial after revocation with distinct synthetic identities before enabling real sharing.
3. Revocation blocks future BHG access; it cannot erase a recipient's independently retained copy. Guardian/dependent or custody policy remains a concrete owner decision and does not block the single-owner journey or ordinary adult sharing.
4. Portable export is versioned, inspectable, and provenance-aware. Encrypted backup/recovery uses the qualified storage/key design. Exports never include OAuth tokens, device credentials, or active authority grants; imports are untrusted and require fresh authorization.

## Persistence, failure, and release hygiene

1. Keep real data disabled until the installed runtime proves service-owned encrypted persistence, credential isolation, same-user denial, redacted diagnostics, safe restart recovery, and applicable backup/restore/deletion behavior. Fail closed when any required boundary is unavailable; never use plaintext or a synthetic ledger fallback.
2. Prove save/close/reopen recovery, wrong-owner refusal, locked/corrupt-store refusal, disconnect, deletion readback, and clear recovery guidance on the exact installed candidate.
3. Application updates preserve the owner's separate protected vault. A clean release contains code only; it never wipes the owner's data. Verify package contents with synthetic canaries and a fresh empty profile.
4. Private preview, installed private test, qualified working beta, and final distribution are separate milestones. Google public verification/security-assessment requirements are reviewed for the actual distribution and data-flow model; they are not assumed to block an owner-only private test or assumed to be waived.

## Current Google implementation references

- [Google desktop OAuth](https://developers.google.com/identity/protocols/oauth2/native-app): desktop clients are public clients; use the system browser, loopback redirect, and PKCE; do not rely on a client secret.
- [Gmail API scopes](https://developers.google.com/workspace/gmail/api/auth/scopes): `gmail.readonly` is a restricted scope that views email messages and settings.
- [Gmail synchronization](https://developers.google.com/workspace/gmail/api/guides/sync): use bounded full sync initially and history-based partial sync; an unavailable history cursor requires a full sync.
- [Restricted-scope verification](https://developers.google.com/identity/protocols/oauth2/production-readiness/restricted-scope-verification): review applicable exceptions separately; restricted data handled through a server can require a third-party security assessment for public verification.
