# Owner to Passport Journey Candidate - 2026-11-06

## Candidate identity

- Integration branch: `codex/gmail-adapter-integration-20261104`.
- Integration HEAD when this record was prepared: `dfbbd5976316a6803179be0287c1a045e5682cc0` (F22, F19, F25, and F24 test-only commits follow the packaged product source).
- Runnable product package source: `c5b1f8a84244049fa6ebfe501e7ccd0fd27488a5`; later integration commits through `dfbbd5976316a6803179be0287c1a045e5682cc0` add tests and do not change the packaged product code.
- Package: `<local-dev-root>\BHG-research\overnight-2026-11-06\private-product-c5b1f8a8-v1.0.0.50\BHG-1.0.0.50-unsigned.msix`.
- Package SHA-256: `fbe4d234d94a777697b233003e13c8100669019462150c9c11659525d9c2d6bb`.
- Extracted broker `bhg.exe` SHA-256: `77871f9b9e37a5068d310a79afb087a254cf56df797728180db0f2a0259a9be9`.
- App host `BHG.AppHost.exe` SHA-256: `EF17E15E9C57115C740BC4E9DB2F3C1222AA5338F4C76151024ACAF0738169C6`.
- `go version -m` on the independently unpacked broker identifies Go 1.27.2, Windows amd64, tag `bhg_sqlcipher`, VCS revision `c5b1f8a84244049fa6ebfe501e7ccd0fd27488a5`, and `vcs.modified=false`.
- The embedded build manifest selects `internal/platform/windowsprotectedstore.OpenProtectedStore`, SQLCipher v4.20.0, and reports its runtime test passed. The inventory receipt verifies 286/286 payload files; Syft 1.56.0 and CycloneDX inventories are retained beside the package.
- Authenticode status is `NotSigned`. The package is uninstalled and synthetic-only. It is not safe or qualified for real data.

## Implemented normal-startup path

The packaged Workbench now shows an enrolled owner a direct **Continue to synthetic Passport save** action. It opens a dedicated `passport-acceptance` route, separate from the read-only synthetic preview, while the general protected workspace remains locked. The focused screen uses the package-bound fixed synthetic item and the existing service-backed owner session, fresh action-bound confirmation, save, and exact source/citation readback APIs.

The AppHost observer now recognizes actual owner credential enrollment rather than an unrelated protected-action record and is reinjected after route navigation. The packaged-product harness and owner runbook now follow this same journey instead of requiring the unrelated action or read-only preview.

The formerly identified product-code gap was the missing direct route from the locked owner screen to the existing Passport acceptance surface, plus an observer/harness coupled to a different action. Those changes are integrated in commit `c5b1f8a8`. No additional missing route or handler was found in the current source review. This is code and component evidence; it is not an installed owner journey.

## Verification evidence

- Full Commitments UI suite: 951/951 passed after the substantive owner CTA/route changes. The later visual class adjustment passed the focused discoverability suite, 3/3.
- Packaged Passport component and route tests: 10/10 passed.
- TypeScript check, Commitments production build, and `BHG.AppHost` Debug build passed; the AppHost build reported zero warnings and errors.
- PowerShell parser accepted `scripts/test-windows-packaged-product.ps1`.
- At integration HEAD `37707efd`, this focused pinned-SQLCipher Windows test passed:
  `go test -tags=bhg_sqlcipher -count=1 -run '^TestSyntheticFamilySharingLostRevokeResponseRecoversAfterSQLCipherReopen$' ./internal/experience/api`
  It models a lost revoke response, closes and reopens the SQLCipher store, then verifies GET-only recovery, recipient denial, and owner-item preservation using synthetic data.
- At integration HEAD `dfbbd597`, focused pinned-SQLCipher tests also passed for F19 Watch wake replay, F25 selected-capsule reopen/preview, and the F24 family-device sync acknowledgement sequence. The F19, F25, and F24 builders separately report focused race tests and tagged vet passing on their source commits; no full row is closed by these test slices.
- The full text-integrity gate and `git diff --check` are rerun for the ledger update before commit.

## Acceptance boundary and next steps

No installed-package launch, restricted `LocalService` open, real WebView2 rendering, physical Windows Hello/FIDO ceremony, full UI/broker/service restart, or packaged same-user denial has been performed. The positive save-and-recover workflow therefore remains unaccepted. Missing evidence is separated from implementation: the UI path and service/API contract exist, while installation trust, restricted-service qualification, and owner-presence evidence are still outstanding.

The exact owner runbook is [the private owner-ceremony bundle](../release/2026-11-03-private-owner-ceremony-bundle.md). Its install step is currently gated: first restore GitHub Actions spending availability, then obtain passing exact-head Windows/Ubuntu/race checks and a same-run owner bundle. Run the dedicated trust diagnostic before any certificate-store changes; follow only trust commands from a successful exact-run summary. On an authorized disposable Windows host, verify that summary's commit, hashes, and thumbprint; stage and launch only its signed installer using the provided `AllSigned` command. Then enroll with the owner's physical Hello/FIDO, verify the owner, inspect and save the exact synthetic item with separate fresh action confirmation, close BHG, stop/start `BHGProtectedState`, reopen, and verify the same nonempty item and citation without resubmitting the action.

The package is unsigned and must not be installed. Do not use the active desktop, real personal data, a software authenticator in place of the owner's physical authenticator, or an unqualified local package for this ceremony.
