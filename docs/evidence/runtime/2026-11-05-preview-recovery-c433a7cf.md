# c433a7cf synthetic preview and recovery checkpoint

Date: 2026-11-05 14:50 EST. Code commit: `c433a7cfc8e31d5985fb0379622545aee3c58bb9`, pushed to `codex/gmail-adapter-integration-20261104`.

## Review build

The exact c433a7cf checkout is serving an isolated QA preview at:

`http://127.0.0.1:9011/commitments/?view=workbench&mode=synthetic-preview`

Launch it from the integration worktree with `npm.cmd run qa:embedded -- -Port 9011`. The QA launcher uses temporary process-only state, clears inherited PayPal settings, does not read `.env`, and does not contact PayPal. Keep the process running while reviewing.

The visible `Documents & Watch` card opens a fixed, local walkthrough. Open the synthetic document; inspect V1; review and confirm its exact passage; add the V1 preview item; inspect and confirm V2; then review the impact showing only the V1-dependent approval as stale while an unrelated example stays current. Disconnect shows the page-memory copies that remain; reset clears the walkthrough. Reloading clears all preview state. This surface does not call the Paperless API, create connector events, queue or wake an agent, or write to Passport.

`qa:verify` passed for exact runtime revision `c433a7cfc8e31d5985fb0379622545aee3c58bb9`, `modified=false`, Go 1.27.2. It verified embedded Commitments and Continuity assets, protected API denial, and disabled provider dispatch. A separate HTTP read returned 200 for the synthetic-preview route and its embedded JavaScript, whose bundle contains the walkthrough. This is HTTP and asset evidence; the browser host was unavailable, so no screenshot or rendered-browser acceptance is claimed.

## Tested recovery and connector behavior

The exact-candidate tagged tests passed on Windows/amd64:

- Source-to-result: the second process recovered a nonempty verified synthetic result, exact source/assertion binding, and receipt. One fake create and one readback occurred. The report explicitly says `service_restart_qualified=false`.
- PayPal UNKNOWN: a second process recovered the ambiguous result using one search and one readback after one fake create; the receipt chain verified and reconciliation made no second create.
- Amendment: the old approval was stale/revoked and rejected with HTTP 409 before the fake provider; the refreshed synthetic approval produced the separate verified result.
- Paperless: owner verification remained required on connector routes; V1/V2 import review, stale-source and missing-confirmation rejection, unavailable initialization, and disconnect/copy disclosure passed. The fixture used no account, token, or real document.

Retained outside Git under `<local-dev-root>\BHG-research\open-source-fit-2026-11-05\morning-integration\c433a7cf`:

- `source-to-result.json` SHA-256 `a96e41d7bed90df2e6f449db2a525053b9dea241bc544881b7e84f538203da24`
- `unknown-recovery.json` SHA-256 `821ba90a3edc950708eca9e32789f95c8f8220108934235d79b2a14fbff84926`
- `amendment-invalidation.json` SHA-256 `3f8f190288ed425f0474343fc5decafc0fe2420a4654648ea564025ae3c96c2a`
- `synthetic-integration.log` SHA-256 `9bf61f4b4f540381b7b74deda307112712a9137bfdbf5267dac643f54a0c536c`

The Commitments UI suite passed **599/599**; TypeScript and Vite production builds passed. The current Vite build still reports its existing entry chunk above 500 kB. The UTF-8/LF gate passed **1,320** files. The component tests assert that the local Paperless preview makes no fetch, XHR, or WebSocket request. The existing Dream regression separately checks the measured synthetic counterexample: a byte-exact citation does not support the added word “staff” or dropping the `$17` rate; the proposal remains owner-reviewable. No local model was run.

The release-receipt unit tests passed **3/3**, and SBOM tests passed **4/4**. The independent receipt verifier passed against the available earlier private-product MSIX from code commit `a61cb83d29942e179fb9c9825108b435e7c4a31c`: `%TEMP%\BHG-MSIX-a61cb83-private-product-20261105\BHG-1.0.0.3-unsigned.msix`, SHA-256 `2dc8dfafba50369b7a3347e61a6db85a7ddf3a2ba850c10b1320bccd9c70ff80`. Its pinned Syft 1.56.0 receipt reports 109 package records, 277 file records, and 286/286 payload matches. This unsigned, uninstalled a61 package predates the c433 preview change and does not contain the new Documents & Watch walkthrough. No c433 MSIX was built in this checkpoint.

## Installed owner milestone remains open

The c433a7cf packaged Passport preflight stopped before any package or service mutation. It recorded:

- `authorized_disposable_windows_host_not_confirmed`
- `real_owner_hello_or_fido_ceremony_unavailable`
- `isolated_runner_temp_directory_unavailable`

Report outside Git: `<local-dev-root>\BHG-research\open-source-fit-2026-11-05\morning-integration\passport-preflight-c433a7cf\passport-restart-acceptance.json`, SHA-256 `f55608c0e9ac172f9e824b306f7d80ccb8e249ac129b9cdbc9feab7d36fcbd01`. No installed LocalService save, full UI/broker/service stop and restart, same-item recovery, same-user denial, wrong-key/tamper refusal, or physical owner ceremony is proven.

The prepared harness is `scripts/test-windows-packaged-product.ps1 -EvidenceDirectory <private-evidence-dir> -PassportRestartAcceptance -AuthorizedDisposableWindowsHost -OwnerAvailableForRealCeremony`. On an authorized elevated interactive disposable Windows host with isolated `RUNNER_TEMP` and the pinned SQLCipher build inputs, the visible UI asks Owner to complete real Windows Hello/FIDO enrollment and the built-in synthetic action, then save the exact source-linked item. After the harness restarts the service, the owner reopens the same item and citation. The harness rejects recovery if its item, source reference, quoted byte span, digest, or store revision differs. The current host was not authorized for installation; the harness was not run past preflight.

## Hosted status and scope

For c433a7cf, GitHub Build and Test run [42097125813](https://github.com/DarthCeltic/brain-housing-group/actions/runs/42097125813) and Text Integrity run [42097126353](https://github.com/DarthCeltic/brain-housing-group/actions/runs/42097126353) failed before any job step; all job step lists were empty and owner-bundle qualification was skipped. GitHub exposed no cause or logs, so this is not a hosted test result. Local evidence above remains separate.

All 28 workstreams remain selected and accepted remains **0/28**. The 50 P0 cases remain `NOT_TESTED`. Provider dispatch, invoice sending, and payment recording remain disabled. No real Gmail, Paperless, model, PayPal, or owner-authenticator action occurred.
