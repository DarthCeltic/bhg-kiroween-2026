# Portable recovery path reconciliation

**Date:** 2026-11-20<br>
**Current candidate:** `<repo-root>` at `a64e453f9fefbd5972db24139e0c72918b168e5a`<br>
**Comparison:** `<repo-root>` at the same base commit, with separate dirty and uncommitted work

## Which normal product path has the richer workflow

The separate `bhg-full-build` worktree's normal Continuity route (`/continuity/?view=workbench`) mounts `ContinuityStorageWorkspace` and `PortableRecoveryPanel` in `apps/continuity/src/ContinuityWorkbench.tsx`. Its Commitments F13 storage card also mounts `PortableRecoveryPanel` from `apps/commitments/src/Workbench.tsx`.

That full-build client preserves the richer owner journey:

- Prepare and release an exact encrypted archive, show its one-time key, and require the owner to save the archive/key pair separately.
- Verify the saved archive and key in memory and require confirmation of that exact pair through the export-delivery endpoints.
- Import the `.bhgpr` archive into a read-only quarantine preview and show the checkpoint result.
- Prepare an exact restore-owner review, show retention choice and checkpoint binding, and present an activation action only as part of the gated owner flow.
- Read the exact durable restore transaction status and reconcile the same transaction after an uncertain response; do not blindly retry it.

The matching client calls in `apps/shared/portable-recovery.ts` are `verifyPortableArchiveDelivery`, `confirmPortableArchiveDelivery`, `requestPortableRestorePreview`, `preparePortableRestoreOwnerAction`, `activatePortableRestoreOwnerAction`, `readPortableRestoreOwnerActionStatus`, and `reconcilePortableRestoreOwnerAction`. Its API route inventory includes `/api/v1/storage/portable-restore/preview`, `/review`, `/activate`, `/status`, and `/reconcile`. The export API has separate `/verify-delivery` and `/confirm-delivery` routes.

This is the only inspected normal product path at this base commit that preserves archive-delivery verification plus restore review and exact outcome reconciliation. Its files and API work are uncommitted in a separate worktree; they are not integrated into the current candidate.

## Current candidate path

The current candidate's normal Continuity page mounts `apps/shared/StorageWorkspacePanel.tsx`. A visible “Storage & recovery” link now jumps from the app navigation to that panel. It supports synthetic managed-backup inventory, a confirmed local snapshot, a bounded ZIP portable export with a fresh 256-bit key and a separate key-recording acknowledgement, and an import preview that authenticates the ZIP/key in the protected storage implementation, writes encrypted bytes into quarantine, opens the database read-only with SQLCipher, and returns metadata only.

Its API uses `/api/v1/storage/portable-exports` and `/api/v1/storage/portable-import-preview`. It does **not** expose delivery-pair verification/confirmation or portable restore review, activation, exact status, or reconciliation. The import response keeps `activation_allowed=false`; no restore was activated. The C candidate's ZIP and 43-character base64url recovery-key format also differs from the separate full-build `.bhgpr` and 64-hex-key client, so the two paths cannot be combined by mounting one React panel alone.

The refreshed QA browser opened the Continuity storage page. Its inventory GET returned HTTP 409 because this unpackaged host has not qualified same-user isolation and OS-backed owner verification; no inventory data was read or changed. Component/API synthetic tests and exact embedded-asset checks passed, but they do not override that owner boundary.

## Keep gated and finish before the Dec 4 target

The current candidate should carry the full-build delivery/restore review/reconciliation behavior onto its ordinary Storage path after reconciling the archive formats and owner-session APIs. Keep activation disabled until the independent freshness authority is qualified. Remaining work includes installed owner verification and same-user isolation, freshness authority outage/disagreement/recovery policy, clean-device recovery, post-restore key replacement state, unavailable-media reporting, quarantine retention/cleanup, crash-safe activation and exact transaction recovery, and backup-wide deletion/forget semantics.

Do not claim the separate full-build working tree is delivered or activation-qualified. No portable restore was activated, no live provider or news request ran, and no F01–F28 acceptance count changes here.

## Nov 20 C-candidate integration addendum

The C integration candidate now carries the staged `BHGPR001` / `.bhgpr` owner flow from the donor implementation. Its normal Continuity surface mounts `PortableRecoveryPanel` next to the preserved local inventory, retention, snapshot-create, and local quarantine-preview workspace; Commitments exposes the same panel under F13. The API route table now includes create, owner-approved release, exact saved-pair verification and confirmation, restore preview/review/activation, exact status, and reconciliation. The former ZIP export and import-preview paths return HTTP 410 and direct owners to BHGPR001.

This is source-integration status only. Product startup currently supplies no `PortableRecoveryOwner`; the API requires the synthetic-only unqualified store, current owner session, and exact owner ceremony, while the Windows workspace constructor requires independently configured freshness and owner-approval authorities. Those dependencies are absent, so archive operations remain unavailable and restore activation remains fail-closed.

### Guarded synthetic validation update

The integrated C candidate has now completed a guarded serial synthetic validation pass:

- API recovery, legacy-route, managed-backup, and Life Pulse tests passed with `go test ./internal/experience/api -run 'Test(Portable|Legacy|ManagedLocalBackup|LifePulse)' -count=1`.
- The complete serial Commitments UI suite passed: 1,714 tests, 0 failures. The broad Life Pulse interest and whole-life context coverage passed within this run.
- The final Commitments restore-preview regression run passed 13 tests, including exact pending-stage discard and receipt-backed managed inventory.
- Continuity storage UI passed 8 tests, including incomplete inventory refusal and exact digest-bound pending-stage discard.
- The Windows `windowsprotectedstore` package passed its full `bhg_sqlcipher,bhg_synthetic_integration` test suite against the configured SQLCipher toolchain.
- The guarded `cmd/bhg` protected-workflow composition regression and embedded UI package tests passed.
- Guarded TypeScript/Vite production builds passed for Commitments and Continuity. Vite reported existing large-chunk warnings; Commitments also reported that `PayPalInvoiceReadPanel.tsx` is both statically and dynamically imported.

Life Pulse now exposes broad owner-selected interests, including sports, politics, current events, culture/pop culture, and custom phrases, with owner-selected life areas for local context matching. Unpromoted context records stay local. An owner can explicitly promote a suggested phrase into interests; the page warns that this may reveal something personal, displays the exact query, and sends it only after Search. Its existing source adapters remain partial and opt-in. No live GDELT/news request, provider request, or real personal/account data was used in this validation.

At this checkpoint, exact-operation full-forget reconciliation after an uncertain response remained open; see the later durable-reconciliation and proof-boundary follow-ups below. Product startup still has no qualified `PortableRecoveryOwner`; no independent freshness or owner-approval authority is configured; archive operations remain unavailable and restore activation remains fail-closed. Installed same-user/package qualification, clean-device recovery, post-restore key lifecycle enforcement, crash-safe activation and transaction recovery, quarantine retention/cleanup, and unavailable-media reporting remain open. The Continuity Storage UI now includes the exact-scope owner confirmation and receipt flow, but normal startup does not configure its optional workflow. No portable restore was activated, and no F01–F28 acceptance count changes here.

### Storage guard and inventory display follow-up

The Storage workspace shows exact used and remaining quota only for a complete verified inventory. For incomplete inventories it shows known published payload bytes and withholds remaining capacity because pending stages may consume uncounted space. The shared availability check gates both the Create button and handler; it requires a complete inventory with headroom, and an uncertain create result clears the inventory so no retry is possible until a fresh read succeeds. Inventory validation checks duplicate published and stage IDs, pending-stage entry counts, unavailable counts, issue state, retention arithmetic and bounds, complete receipt totals, and the no-create rule on incomplete reads. A zero-byte receipt stage is represented by its SHA-256 digest, can be reviewed, and can be explicitly discarded. Final guarded Continuity storage tests passed **10/10** at run `147598be7f64473ca58bb71c4e86ebb3`; the guarded production build passed at run `e45ca5a6a98e426c932f04b8f138b1f9`. Continuity's generated entry bundle is `index-I6cp6sLN.js`, SHA-256 `89057EBF3DAB00103D10C68FDB075E57F590F1258ABAD0CBCB205EEEB8ABF990`. The new bundle was built but not served or browser-reviewed.

The Windows full-forget guard rejects a target-present backup labeled rewritten unless its snapshot, receipt ID, and receipt digest all changed while retaining original receipt lineage. It counts only those verified rewrites and binds the completion receipt to a final inventory digest that must change when content was rewritten and remain stable when nothing was rewritten. Focused guarded Windows regressions passed at run `be742a2cab124dc6880d8c9938d8d3a8`: missing journals allow storage work; staged, corrupt, and prepared journals block it; a falsely unchanged rewrite and a mismatched final inventory digest are rejected; and a matching complete receipt with one rewritten plus one untouched backup allows storage operations. The full tagged Windows `windowsprotectedstore` package then passed at run `ef8f48d4b6b14a5198f09c6144ed3f7a` in 85.658 seconds. The record-producing forget workflow remains unimplemented. No BHG data was deleted or changed by these tests.

### Final Nov 20 synthetic rerun

After the UI reconciliation and journal compatibility changes, the full tagged Windows `windowsprotectedstore` package passed in **82.065 seconds** at guarded run `1cdaecc7b39548c5918c2951eb2c9c97`. Journal format is now v3 because completion receipts bind the verified final inventory digest. A decoded v2 journal returns `ErrFullForgetJournalReverificationRequired` and continues to block storage pending owner review and inventory re-verification; this candidate has no owner-facing journal migration or record-producing forget workflow. Continuity's complete serial `.test.mjs` suite passed **48/48** at `07546da9e4254b3398b47d349f0e561c`, including storage UI **12/12** at `edb6b1b369c748a8a108580a41f64a05`. Both apps built successfully at `9d0813e5c10745dd87ccc858b610b4c0`, and the final embedded UI package check passed at `4db0e2965b454b65932d5f3f898ae422`. The new bundles were not served or browser-reviewed. No BHG data was deleted; all fixture data was synthetic.

### Full-forget coordinator and SQLCipher adapter follow-up

The candidate now includes the synthetic Windows record-producing coordinator and SQLCipher storage adapter. It reviews the exact active item and complete managed-backup/retained-generation inventory, consumes an approval bound to the owner session and action digest, resumes interrupted work from the v3 journal, verifies active-item absence, rewrites staged SQLCipher copies while preserving unrelated rows and receipt lineage, and records the verified final inventory digest before publishing the completion receipt. Legacy v2 records return `ErrFullForgetJournalReverificationRequired` and are not silently rewritten.

- Guarded focused Windows SQLCipher verification passed at run `ad1ecbd34d244ac0b750fc3e33f131ed`: `go test -tags bhg_sqlcipher -count=1 -run '^(TestFullForget|TestSQLCipherFullForget)' ./internal/platform/windowsprotectedstore`, **65.324 seconds**, exit 0. The 3 GiB reservation projected 53.03 GiB free on C: against the 50 GiB reserve.
- This remains storage-package evidence. The API status/review/owner-ceremony facade and routes already exist, but no service-owned adapter is configured and Continuity Storage has no item-selection UI. No qualified production approval authority exists, so normal startup cannot invoke the workflow. No BHG data was deleted or changed; all test data was synthetic.
- The complete tagged `windowsprotectedstore` package then passed at guarded run `1b7a0e87ceeb4c0fa8bacb1c122b3790` in **151.937 seconds**. No owner UI/API path or production authority was added by this verification.

### Exact-item full-forget review UI follow-up — 2026-11-20

Continuity Storage now lets the owner choose one current item by ID, title, and version, checks full-forget availability, and requests a metadata-only review when the optional workflow is configured. It displays the active item digest, store revision, managed-backup and retained-generation counts, complete inventory digest, action digest, and exact deletion scope. It does not send or render item bodies and exposes no delete confirmation.

- Guarded API route/default-unavailable tests passed at run `4efeb5793ba340ce8875aaeddd15ed99`.
- Guarded Continuity Storage UI tests passed **14/14** at run `73c65ad2974445cb8ea9cb236ff61e4a`.
- The workflow remains unavailable in normal startup. `CompleteOwnerActionWithCommit` provides a verified proof, but no durable authority currently converts it into the coordinator's one-time approval ID. The production adapter was not configured, and no BHG data was deleted or changed.

### Exact-item owner confirmation UI follow-up — 2026-11-20

The current Continuity Storage panel now supports an exact-item full-forget owner journey when the optional workflow is configured. The owner reviews the item identity/version, active and managed-backup/retained-generation scope, inventory/action digests, then confirms the exact scope. BHG prepares a fresh challenge and invokes the existing owner WebAuthn helper with required user verification only after that explicit click. The UI accepts completion only when the response matches the expected action, payload, evidence, and complete v3 receipt; a verified receipt refreshes the Continuity item list. An uncertain or malformed completion blocks retries and refreshes the current list. A pending challenge also blocks switching items until an exact 204 cancellation response is received.

- The mounted synthetic Continuity Storage suite passed **15/15** at guarded run `ba05df9410ae43028729bbcd84214401`. It covered one selected synthetic item, exact request scope, owner confirmation, strict receipt acceptance, and refresh after completion.
- The guarded Continuity build passed at `1724e19368f2448f803120af4c60ac28`; embedded asset parity passed at `495c910ad3014cc190428e2a061b0213`. The later overall Continuity build that also includes the custom Life Pulse area passed at `835202ce1f104fcc867c0eaeb9bb20b5`; its current entry is `index-BBWS66YV.js`, SHA-256 `63017d59b015542ee35a8d3c56043d44dc55564723179be140cbf5cb9cd87c69`.
- This is candidate UI evidence against mocked owner-service responses at that checkpoint. No BHG item or backup was deleted. Normal product startup still does not configure the full-forget workflow because owner verification/trusted action display and independent freshness authorities remain unqualified. The exact-operation status/reconciliation route was added in the next follow-up; production API/WebAuthn qualification remains open. Portable restore remains fail-closed pending its owner and freshness authorities.

### Durable operation status and fresh-owner reconciliation follow-up — 2026-11-20

The optional full-forget API now exposes the saved journal operation status and owner-bound reconciliation routes. Reconciliation is derived from the persisted operation and exact scope; it requires a fresh owner challenge and binds the service adapter to a stable owner-binding digest before attempting resume. The Continuity panel asks the owner to reload the saved exact scope, review it, and complete a new owner ceremony. An uncertain completion no longer offers a blind retry.

- The full `internal/experience/api` suite passed at guarded run `0007c65c3a4f43d19bd045e2c19ba4a5`. The mounted Continuity Storage recovery suite passed **16/16** at `3f2e277b55f24cacb6d0d01a240623ce`. The full Continuity suite passed **52/52** at `36e8a1147636456abdf187e1104e2d21`; the full serial Commitments suite passed **1,719/1,719** at `c385a61222664452a8de519c682cc78a`.
- Both guarded app builds and embedded asset parity passed. Latest generated entries are Commitments `index-D0biKY8U.js` SHA-256 `54f1c9505eea88ab1ec50b54903c753ba14ca0608a7fc7b74654d9af3b806401` and Continuity `index-DIXUuBww.js` SHA-256 `428650064166a7d6595b3005c66aac77a44ebc286ed08829daf5378aea9fecd5`.
- An earlier tagged SQLCipher attempt from the ordinary shell lacked the process-local CGo include/link settings and MSYS2 UCRT64 `bin` path; the pinned header, source, and library were available locally. Two separate guarded `go test ./...` attempts timed out in `internal/execution` while SQLite was blocked in Windows `FlushFileBuffers` during migration/checkpoint work; those tagged full-repository attempts remain incomplete.
- Normal product startup remains unconfigured and cannot invoke full-forget: owner/trusted-display and independent freshness authorities are still unqualified. No BHG item or backup was deleted; all UI/API evidence used synthetic records.
- Latest focused reruns also passed: full-forget API status/route cases at guarded run `b116cb390a2a407a90448058bd64332e`, the SQLCipher-tagged API cases at `6336797d3aba4591ad1074d7b2b3e168`, and the complete mounted Continuity Storage workspace at `1fd593a7d3784922ba8a70fcd51ef0f3` (**16/16**). These do not substitute for installed owner qualification.

### Tagged Windows SQLCipher verification — 2026-11-20

The initial tagged compile failed because the test process had no SQLCipher include/link environment. The pinned source and private build prefix were available locally, so the test was retried with process-local CGo settings; no tracked project configuration or global environment was changed. The source checkout matched pinned commit `355d4db92d3404e71faa8088d071a71d767807f4` (`v4.20.0`); its local static library SHA-256 was `B27481C1814570C0E5B89C97FB62E2D84987096A8A0A2BF0AC2FB39B820000C0`.

- Focused full-forget SQLCipher regressions passed in **76.181s** at guarded run `8c1e18b351d5425187213f540781c94a`.
- The complete serial tagged `windowsprotectedstore` package passed in **158.334s** at guarded run `3eab0b6a9a49469e9940ac425c005890`.
- This verifies the synthetic Windows storage-package path, including stable owner-binding status/reconciliation across restart. It does not configure production startup, qualify installed owner verification/trusted display, establish an independent freshness authority, or delete BHG data.

### Fresh-proof boundary and protected journal root — 2026-11-20

The optional reconciliation API now passes the exact `VerifiedOwnerAction`, its exact action, and the operation ID to the storage workflow. The coordinator checks the stable owner binding, exact operation, exact review action, proof freshness, and the initial proof-backed journal record under an exclusive journal lease. It appends redacted reconciliation evidence before resuming and rejects a challenge ID already used for initial approval or reconciliation. Reconciliation evidence is bounded to 32 entries and is append-only. The owner-action adapter no longer exposes a hash-only `Resume`; production construction resolves `NewProductRestoreJournalOperations`, which selects the pre-provisioned product service data root and applies its service-SID ACL instead of accepting a caller-selected journal path. Status reads can discover the current operation, while the UI pins subsequent status and reconciliation requests to that operation ID.

- The first tagged regression run exposed the journal's intentional rejection of every `prepared` to `prepared` transition. The transition rule was narrowed to permit that state only when the sole record change appends fresh reconciliation evidence. The rerun passed in **13.658s** at guarded run `6917f8350ccc413798bfe24916bc2ed2`.
- The full serial tagged `windowsprotectedstore` package passed in **172.253s** at guarded run `6ba6777d7c9e4870804f391a90d0950d`.
- The full `internal/experience/api` package passed at guarded run `526e0ad329424ee990cc7ed39b37c840`. The mounted Continuity storage suite passed **16/16** at `2f95eb09067240b994ccacd20f14dae2`. The tagged `cmd/bhg` package compiled at guarded run `6eea9f9a2b154eb7b825af057aab334d`.
- The opt-in `bhg_synthetic_integration` API test now covers the mounted full-forget routes with a generated local WebAuthn authenticator and SQLCipher fixture, including an interrupted durable prepare, service-owner-manager/handler/coordinator reconstruction, invalidation of the old owner cookie, a fresh challenge, exact-scope reconciliation, and replay rejection. It passed in **17.514s** at guarded run `abc6b9ffce9e462baa52444199f83185`; JSONL log SHA-256 `516abfdcb79e435a67f7c2c43647c67f45b019763debb290180f59b032cf46f4`. This reconstructs service components within one test process; it does not establish an installed Windows-service restart, OS authenticator, broker/SID boundary, or owner/trusted-display qualification. Normal product startup still leaves this optional workflow unconfigured, and the independent freshness authority remains unqualified. All fixture data was synthetic; no BHG item or backup was deleted.

### Complete tagged SQLCipher synthetic sweep — 2026-11-20

The full serial tagged suite passed all five requested Windows SQLCipher targets: `./storage/sqlcipher`, `./internal/platform/windowsprotectedstore`, `./internal/storage/privatepersonal`, `./internal/experience/api`, and `./cmd/bhg`. Guarded run `ab3ecefd4cf4488bac75b82661259328` completed **2,076/2,076 test events**, with zero failures or skips; the retained JSONL log SHA-256 is `82658bc0bbdd08cc61a90df65850becdc82b5c779a6adc4e1d572615d50ba449`.

The compile used the local pinned SQLCipher 4.20.0 prefix and matching MSYS2 UCRT64 libraries. The UCRT64 `bin` directory was added only to the build process `PATH`, allowing its `cc1.exe` dependencies to resolve; no tracked configuration or global environment changed. The selected header SHA-256 is `e36eb6ed4de77e56a633866a8f84ed339785662d0cf79cf099f420b638bf28ec`, and static library SHA-256 is `b27481c1814570c0e5b89c97fb62e2d84987096a8a0a2bf0ac2fb39b820000c0`. The guarded job reserved 3 GiB and projected C: free space above the configured 50 GiB floor.

This is synthetic component evidence. It does not qualify installed-owner verification, trusted display, production startup composition, independent freshness authority, actual restore activation, or deletion of BHG data. No external provider was called and no BHG record or backup was deleted.

### Windows build-tag boundary and complete candidate rerun — 2026-11-20

The ordinary Windows repository run first exposed that the new candidate-discard methods in the Windows-common exchange core referenced helpers compiled only with `cgo && bhg_sqlcipher`. The quarantine inventory validator, shared error values, and platform-independent journal names now live in the Windows-common layer. It uses the restore journal's native regular-directory/file checks. Builds without the SQLCipher tag fail closed if any full-forget operation journal remains, because that build cannot authenticate the completion receipt; the SQLCipher build retains the full operation-and-receipt verifier.

- The focused untagged discard and fallback-guard regressions passed in **101.079s** at guarded run `aa76b23c7f7c4f9ba146aef9aaa6bc1c`.
- The complete untagged `go test -count=1 -p=2 -timeout=15m ./...` suite passed at guarded run `91f467f988cc4398920232fd61a4913d`. The ordinary Windows `windowsprotectedstore` package passed in **101.762s**; `internal/execution` passed in **645.983s**. No package failed.
- `go build -buildvcs=false ./...` passed at guarded run `2b0ce6e787f7490bab3958b30c0561f9`.
- The complete serial tagged sweep passed all five targets at guarded run `ac3f8ddb459e476aa6e2dd4c13a47456`: `storage/sqlcipher` (**9.661s**), `windowsprotectedstore` (**182.153s**), `privatepersonal` (**77.951s**), `experience/api` (**72.931s**), and `cmd/bhg` (**172.700s**). It used the pinned SQLCipher `v4.20.0` source commit `355d4db92d3404e71faa8088d071a71d767807f4`, the local UCRT64 toolchain, and process-local CGo settings. The tested prefix header SHA-256 was `213d3a43c1cd5eebe43c8c6a56d8b7b9f54c346f34e351f4b562b2c08f8ea1e1`, its `libsqlite3.a` SHA-256 was `c87b75127d3ee030c7ee84dd670031f3963e32f8aa9933688e8566c71aa4c14a`, and source `sqlcipher.h` SHA-256 was `a92e678991537074e600e63a87d2a47c1f06ecba5e46ae9d127314621f8121f9`.

No production owner authority or external provider was configured. Candidate discard tests used only temporary synthetic files; no BHG record or backup was deleted.

### Current embedded QA after candidate rebuild — 2026-11-20

The guarded `run-local-qa.ps1 -Port 8979` entry rebuilt both apps and started isolated temporary data. `verify-local-qa.ps1` passed all checks: **172 Commitments** and **7 Continuity** embedded assets matched their exact lengths and hashes; provider dispatch reported disabled; the explicit TMDB and SportsDataIO routes remained unavailable after QA cleared their credentials; and protected/session, source, restore, model, execution, PayPal, reservation, review, and qualification routes failed closed. The source revision reported by the server was `a64e453f9fefbd5972db24139e0c72918b168e5a`, with `modified=true`. The server was stopped after verification and port 8979 was confirmed free.

This was a loopback HTTP/API and embedded-asset check, not browser rendering or installed-owner acceptance. No provider request, live account, real personal data, or BHG record/backup deletion occurred. F01–F28 remains **0/28** and P0 remains **50/50 `NOT_TESTED`**. Vite retained advisory large-chunk warnings and an ineffective dynamic import warning for `PayPalInvoiceReadPanel.tsx`.

### Quarantine inventory interruption-boundary follow-up — 2026-11-21

The Windows quarantine inventory now cross-checks every published candidate file against the durable restore-exchange state and rejects all import stage files. Portable-import preflight runs this check before writing new files, and candidate inventory runs it before returning `Complete`. This keeps key-only publication, complete candidate files left before registration, and leftover stage pairs visible as partial state rather than silently omitting them. Synthetic Windows regression cases were added for those interruption boundaries and byte-tamper refusal; each checks that rejection leaves active and sibling generations unchanged.

The new regression cases were not run because the guarded validation window is queued under the C: capacity floor. No cleanup or activation path was added, production startup authority remains unchanged, and no BHG data was touched. This is source-level work pending the queued guarded verification, not a test-pass claim.
