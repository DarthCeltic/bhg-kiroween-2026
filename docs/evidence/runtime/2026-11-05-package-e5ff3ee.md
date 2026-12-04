# Private product package and synthetic review preview - 2026-11-05

## Exact package identity

- Product source commit: `e5ff3ee9b190bea25a4dbbf43b6460467cd62165` on `codex/gmail-adapter-integration-20261104`.
- Package: `%TEMP%\BHG-MSIX-51cb3e06-20261105-private\BHG-1.0.0.0-unsigned.msix`.
- MSIX SHA-256: `7273be75a1528e5ddbbe0fda785eac9b19aa30e56e2b77909e189336c4e11401`.
- Authenticode status: `NotSigned`; package is not installed.
- Broker SHA-256: `9e50b93a60a0b288d48b9d942fca9cbe93839fe649c9316e871d2829a81447fc`.
- OpenSSL runtime SHA-256: `97308feea369b305e562c0098638a1b02a06f52ee9fcc4b8cf3da362ff563cf4`.
- Manifest build kind/tag: `private-product`, `bhg_sqlcipher`.
- Protected-store opener in manifest: `internal/platform/windowsprotectedstore.OpenProtectedStore`.
- SQLCipher: v4.20.0, source commit `355d4db92d3404e71faa8088d071a71d767807f4`, static-library SHA-256 `c87b75127d3ee030c7ee84dd670031f3963e32f8aa9933688e8566c71aa4c14a`.
- Toolchain: Go 1.27.2 windows/amd64; MSYS2 UCRT64 GCC 16.2.0; Windows SDK 10.0.26100.0.

The MSIX was unpacked with Windows SDK `MakeAppx.exe` to `%TEMP%\BHG-Unpack-e5ff3ee-20261105`. The unpacked broker and OpenSSL DLL hashes matched the build manifest. PE import inspection found `libcrypto-3-x64.dll` and no dynamic SQLite/SQLCipher DLL. `go tool nm` found `windowsprotectedstore.(*Opener).OpenProtectedStore` and `sqlcipher_version` in the packaged broker. These checks establish packaged build selection, not runtime execution under LocalService.

## Release inventory

- Pinned Syft: v1.56.0; verified Windows archive SHA-256 `c4cd2846dc0128e29a947bc6f56e1e5ef01707275b0e58590fbe48105198661d`.
- Inventory receipt: `%TEMP%\BHG-MSIX-51cb3e06-20261105-private\release-evidence\bhg-e5ff3ee.inventory-receipt.json`.
- Raw Syft JSON SHA-256: `8c8cdea43b36f56fc8dc3235784b7bfe75897e69b94b6453adaed2191b570883`.
- CycloneDX SHA-256: `96bed4db1ba40fb894fabc99818c6d51c1add07d755cd419ea87525bb0a5c0ff`.
- Inventory: 109 package records, 277 file records, 286 payload files matched. `[Content_Types].xml` is the one archive-only entry.
- The independent `verify_private_msix_release_receipt.py` check passed for this exact package and commit. Receipt mutation/identity tests passed 3/3.

The focused synthetic API regression run at the same source commit passed these tests: `TestSyntheticSourceToResultWorkflowPersistsAndRecovers`, `TestSyntheticSourceToUnknownRecoveryAfterRestart`, `TestSyntheticApprovedDraftIsInvalidatedByAmendmentBeforeFreshResult`, and all `TestPaperlessSyntheticPilot*` tests. The retained output is outside Git at `<local-dev-root>\BHG-research\open-source-fit-2026-11-05\morning-integration\integration-recovery-paperless-e5ff3ee-2026-11-05.log`, SHA-256 `f3e583d6dc2023ab7a7076afe3f98e39a10ff5e56dc8b3f97c32bfeafc68705`. It records separate-process recovery of a nonempty verified synthetic result and receipt; UNKNOWN recovered with one prior fake create, one search and one readback, with no create during reconciliation; amendment invalidation returned HTTP 409 before the fake provider; and the Paperless V1/V2/disconnect lifecycle passed. The recorded claim boundaries explicitly exclude installed-service recovery, real owner authentication, and live provider contact.

## Build and local verification

The clean isolated package build ran `npm ci`, `npm run build`, Windows AppHost restore/publish, and `go test -tags=bhg_sqlcipher -count=1 ./storage/sqlcipher ./internal/platform/windowsprotectedstore`. All passed. The package script reported the pinned SQLCipher engine tests passing before it emitted the unsigned MSIX.

The exact source checkout is also available as a synthetic review preview at:

`http://127.0.0.1:9007/commitments/?view=workbench&mode=synthetic-preview`

It was launched with `npm.cmd run qa:embedded -- -Port 9007`. `npm.cmd run qa:verify -- -BaseUrl http://127.0.0.1:9007` passed and reported commit `e5ff3ee9b190bea25a4dbbf43b6460467cd62165`, `modified=false`, Go 1.27.2; embedded Commitments and Continuity HTML/JS/CSS; fail-closed protected routes; and disabled provider dispatch. The QA core uses temporary/session memory, does not read `.env`, and does not contact PayPal. The browser automation host has not produced a screenshot or click-through artifact; Owner can open this loopback URL in a local browser while the process is running.

The review UI permits inspection of the implemented synthetic screens and controls. It cannot save to the protected Passport vault, preserve data after the preview process exits, connect Gmail or Paperless, run the model, or perform PayPal actions. The Paperless V1-to-V2/disconnect pilot remains synthetic: it invalidates only the dependent synthetic approval and discloses retained copies; no account, token, or real document was used.

## Installed-service recovery remains open

No package installation or LocalService runtime was performed. The current host has not been authorized as a disposable installation target, GitHub Actions has not run the packaged acceptance steps, and the physical Windows Hello/FIDO owner ceremony is still required for the real owner journey. Therefore no evidence yet proves that the installed service saves and recovers the same Passport item after a full UI/broker/service restart. Same-user denial, wrong-key/tamper refusal, backup/restore, deletion, redaction, and installed UI acceptance remain open.

Next acceptance: prepare the exact private test-signed bundle from the current package; use an authorized disposable Windows environment; enroll through Owner's real Hello/FIDO interaction; save the exact synthetic Passport item and source citation in the rendered UI; stop UI, broker, and service; restart the restricted service; recover the same item without resubmitting; then retain same-user denial and state-integrity evidence tied to the package hash. Do not install this unsigned package on the active desktop or use it with real data.

\n
