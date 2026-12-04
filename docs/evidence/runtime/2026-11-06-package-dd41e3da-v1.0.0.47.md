# Private SQLCipher MSIX candidate 1.0.0.47

Status: built from an integrated commit, independently unpacked, and receipt-verified. The package is unsigned and **not installed**. It is a private, synthetic-only product candidate, not owner acceptance or release qualification.

## Artifact identity

- Product source commit: `dd41e3da523203061bad3104f1713ba71f3436c2` on `codex/gmail-adapter-integration-20261104`.
- Package: `<local-dev-root>\BHG-research\passport-owner-candidate-2026-11-06\private-product-head-v1.0.0.47\BHG-1.0.0.47-unsigned.msix`.
- MSIX SHA-256: `40b3b92be3cc5a8f0cb3ea51cdeb71e56fbe93b722d8b76667da84d6d16913c6`.
- Identity: `DarthCeltic.BHG`, publisher `CN=BHG GitHub CI Test`, version `1.0.0.47`.
- Unpacked broker `bhg.exe` SHA-256: `ca6160b3382a79313228f8aacc1d8c3dce11d90870da66401b45b8cc7da2c45f`.
- Unpacked `BHG.AppHost.exe` SHA-256: `8df6ec3a0656d883849ff02d420ee6ab16d2524a2944ba05cf69bfc451db2c24`.
- Authenticode: `NotSigned`. No install or trust-store mutation was performed.
- Independent extraction: `<local-dev-root>\BHG-research\passport-owner-candidate-2026-11-06\private-product-head-v1.0.0.47\independent-unpack`.

## Build and package verification

- Build kind: `private-product` (not `product-acceptance-only`); Go 1.27.2, Windows/amd64, build tag `bhg_sqlcipher`, source revision `dd41e3da`, `vcs.modified=false`.
- `go version -m` and `go tool nm` on the independently unpacked broker confirm the SQLCipher-tagged build, `windowsprotectedstore.(*Opener).OpenProtectedStore`, and `sqlcipher_version` symbols.
- SQLCipher v4.20.0 pinned source commit `355d4db92d3404e71faa8088d071a71d767807f4`; static library SHA-256 `c87b75127d3ee030c7ee84dd670031f3963e32f8aa9933688e8566c71aa4c14a`.
- The package script's SQLCipher, Windows opener, privatepersonal, API, and service tagged test groups passed. `npm ci` reported zero vulnerabilities; both production frontends and the self-contained WebView2 AppHost build passed. Vite retained its existing warning for the 638.89 kB main JavaScript chunk.
- Independent release receipt verification passed: Syft 1.56.0, 109 package records, 277 file records, and all 286 package payload files matched. Raw SBOM SHA-256 `717bd42a25c4f615a9fce2c555c60a0c8f4052fae19980e25b17c97054c6a5b0`; CycloneDX SHA-256 `f99908d7a04712d6bb6ef203f80db2b5bb1b632c9a162840241546bc796ee5a0`.
- Independent verifier: `python scripts/verify_private_msix_release_receipt.py --package <BHG-1.0.0.47-unsigned.msix> --evidence-dir <release-evidence> --expected-commit dd41e3da523203061bad3104f1713ba71f3436c2`.

## Owner and Passport path

The normal Workbench includes the package-bound Passport acceptance panel. Under the product-tagged service, a LocalService-owned SQLCipher store reporting `synthetic-only-unqualified` mounts only the fixed synthetic action. It requires a service-owned WebAuthn owner session plus a separate fresh, action-bound confirmation, then saves and reads back exactly one fixed source-linked synthetic item. Generic Continuity and real-data Gmail remain unavailable while `RealDataImportAllowed=false`.

Integrated UI tests pass **901/901**. The focused F03 source-selection and F14 correction-history tests pass **13/13**, and TypeScript plus both frontend production builds pass. These checks establish component/composition behavior only. They do not prove that the unsigned package installs, runs under restricted LocalService, renders successfully in WebView2, accepts physical Windows Hello/FIDO, or recovers a nonempty item after stopping and restarting the installed UI, broker, and service.

## Remaining qualification

- The fixed synthetic owner workflow has no known missing handler, but its installed positive path, same-user denial, service identity, physical authenticator, and full UI/broker/service restart have not been demonstrated on this candidate.
- Exact-head hosted Build/Test and signed owner-bundle qualification are still required; the previously reported GitHub Actions spending restriction has not been cleared. Use only the successful same-run signed owner bundle on an authorized disposable Windows environment. Do not install this unsigned package on the active desktop.
- F13 remains a synthetic-only, unqualified store. Wrong-key/tamper, full deletion/redaction, backup/restore, rollback-resistant recovery, and same-user boundary acceptance remain open. The F04 evidence and execution-ledger planes still lack a shared SQLCipher-backed product composition.
- Do not connect a real mailbox, use real Passport data, enable provider dispatch, send invoices, or record payments with this candidate.
