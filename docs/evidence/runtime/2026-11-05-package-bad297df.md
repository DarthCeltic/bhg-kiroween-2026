# Exact private package and Passport preflight - November 5

## Build identity

- Branch: `codex/gmail-adapter-integration-20261104`.
- Source commit: `bad297dfe906b098212fb4c9038ab5f59e06f832`.
- Private-product MSIX: `<local-dev-root>\BHG-research\open-source-fit-2026-11-05\morning-integration\private-product-bad297df-v1.0.0.9\BHG-1.0.0.9-unsigned.msix`.
- Package version: `1.0.0.9`; package SHA-256: `cb0193038fc37d7feca31eed6013b048718d9b53331a06a58d07893ce1b5f8b2`.
- Broker SHA-256: `df01d570fcee9e0eb7d1699d8b69933540118ad361ffb8463fa5797e486e3ecb`.
- Build kind: `private-product`; build tag: `bhg_sqlcipher`; opener: `internal/platform/windowsprotectedstore.OpenProtectedStore`.
- SQLCipher v4.20.0 source: `355d4db92d3404e71faa8088d071a71d767807f4`; static library SHA-256: `c87b75127d3ee030c7ee84dd670031f3963e32f8aa9933688e8566c71aa4c14a`.
- Build manifest SHA-256: `36dc52e27642e25b26dd4754d9b71a3e1e857c173894cf6989105a62500df997`.
- Package signature: `NotSigned`; installation state: uninstalled. This package is not ready for normal installation or real-data use.

## Release qualification evidence

The exact package build passed the SQLCipher runtime/opener checks, locked WebView2 restore and publish, and both embedded UI production builds. The Workbench entry chunk remains 622.27 kB and triggers Vite's existing size advisory.

Pinned Syft 1.56.0 reported 109 package records and 277 file records; all 286 unpacked package payload files matched their archive bytes. The independent release-receipt verifier passed for this exact source commit and package.

- Syft archive SHA-256: `c4cd2846dc0128e29a947bc6f56e1e5ef01707275b0e58590fbe48105198661d`.
- Raw Syft inventory SHA-256: `87a2ad7f9da179fd6e5dcc7bb1674256dd2b5d03c8518a54efaca0f8bca8f9d7`.
- CycloneDX SHA-256: `6978935890804af90bcf5c59acd18794cd04240c906d1c31198b357cda0ded6a`.
- Inventory receipt SHA-256: `ba74affc6ac2a56265708229112e0a879ffdc1f7cf61c1c6829d0c535b656fb6`.

The ordinary product package excludes the `bhgproductacceptance` test tag. The packaged Passport acceptance runner builds a separate test-only package; it was not reached during this checkpoint.

## Passport evidence binding and owner milestone

Commit `bad297df` updates `scripts/test-windows-packaged-product.ps1` so Passport preflight and result reports contain the source commit, expected source commit, and clean-tree state. The harness blocks a dirty source tree or a commit mismatch before package/service mutation. Its preflight test passed three cases: missing host authorization, missing real owner ceremony, and a mismatched expected commit. This test does not install or mutate the service.

The exact clean-tree preflight report is outside Git at `<local-dev-root>\BHG-research\open-source-fit-2026-11-05\morning-integration\passport-preflight-bad297df\passport-restart-acceptance.json`, SHA-256 `90255b6e26f1bf3fb01ade1abed2c4ef68736c0c744a40d284e53e38430d9af6`. It records `preflight_only`, `source_commit=expected_source_commit=bad297dfe906b098212fb4c9038ab5f59e06f832`, a clean source tree, and `package_or_service_mutation_started=false`. Its blockers are:

- `authorized_disposable_windows_host_not_confirmed`
- `real_owner_hello_or_fido_ceremony_unavailable`
- `isolated_runner_temp_directory_unavailable`

No installed LocalService Passport save, full UI/broker/service stop and restart, same-item/source-citation recovery, same-user denial, wrong-key/tamper refusal, or physical Windows Hello/FIDO ceremony is proven.

## Synthetic preview available now

The exact-checkout QA process is running on loopback. Open:

`http://127.0.0.1:19134/commitments/?view=workbench&mode=synthetic-preview`

It uses an isolated temporary data directory, loads no `.env` or PayPal credentials, and makes no PayPal request. `scripts/verify-local-qa.ps1 -BaseUrl 'http://127.0.0.1:19134'` passed: runtime commit matched exactly, `modified=false`, embedded Commitments and Continuity assets served, protected APIs denied, and provider dispatch disabled. Its retained log is `<local-dev-root>\BHG-research\open-source-fit-2026-11-05\morning-integration\private-product-bad297df-v1.0.0.9\qa-verify.log`, SHA-256 `8d5633f045c3760eb2a7784d5195880b457e1381a02c941cb1962e3c525431fd`.

An isolated headless Edge 156.0.4314.58 profile rendered the actual synthetic preview at 1512x982 without attaching to the user's desktop session. Screenshot: `<local-dev-root>\BHG-research\open-source-fit-2026-11-05\morning-integration\review-bad297df\workbench-synthetic-preview.png`, SHA-256 `758c21154928eed8209e95075246340b8da5bf7b234ae67f35f84bc445bb2c56`. It visibly shows the six-area overview and the explicit locked workspace/dispatch-disabled state. This is rendered preview evidence; no interaction, protected Passport write, installed service, or restart recovery was exercised in the browser.

The Nov 5 supplement's other retained work remains synthetic: PayPal UNKNOWN reconciliation uses one fake create followed by read-only search/readback without a duplicate create; amendment handling rejects stale approval before fake-provider contact; Paperless V1/V2 changes invalidate only the dependent approval and reveal disconnect-copy retention; the measured model fixture distinguishes exact citation from support for the proposed meaning. Those component/API/UI checks do not establish the installed service milestone or any real provider run. No document credentials, real mail, real documents, or provider writes were used.

## Hosted checks and remaining work

For commit `bad297df`, GitHub Build and Test [42132260786](https://github.com/DarthCeltic/brain-housing-group/actions/runs/42132260786) and Text Integrity [42132260809](https://github.com/DarthCeltic/brain-housing-group/actions/runs/42132260809) failed before any job step; the job step lists are empty, and owner-bundle qualification was skipped. These records do not expose the cause. Local checks do not replace hosted CI.

All 28 workstreams remain selected and accepted is `0/28`. P0 remains 50 `NOT_TESTED`; provider dispatch, invoice sending, and payment recording remain disabled. The next owner milestone is to run the source-bound test-only package on an authorized disposable Windows host with isolated `RUNNER_TEMP`, then physically complete the real Hello/FIDO challenge and recover the same synthetic Passport item after the UI, broker, and LocalService restart.
