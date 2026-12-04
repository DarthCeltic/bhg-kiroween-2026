# Private product MSIX 1.0.0.61

Built on 2026-11-08 from clean source commit `c6a3eacdd16de3f26a9394d21b83f58768fef1b6`. All data used during verification was synthetic.

- Package: `<private-build-root>/outputs/private-product-c6a3eacd-v1.0.0.61/BHG-1.0.0.61-unsigned.msix`
- Package SHA-256: `9a4776998a69ab786d36b95641856bc2206cc5e10a7390b9a1e3b30d43c0e1b4`
- Broker SHA-256: `c9995f545e01e4508f37faed9abb9d5bb6dd747a1f36a52888b45a3e9845c911`
- Build kind: `private-product`; product build tag: `bhg_sqlcipher` only; Go 1.27.2 Windows/amd64; GCC 16.2.0 UCRT64.
- Protected opener: `internal/platform/windowsprotectedstore.OpenProtectedStore`; SQLCipher v4.20.0 source commit `355d4db92d3404e71faa8088d071a71d767807f4`.
- `vcs.modified=false`. Pinned header SHA-256 `213d3a43c1cd5eebe43c8c6a56d8b7b9f54c346f34e351f4b562b2c08f8ea1e1`; static library SHA-256 `c87b75127d3ee030c7ee84dd670031f3963e32f8aa9933688e8566c71aa4c14a`.

## Verification

- The product builder passed `go test -tags=bhg_sqlcipher -count=1 ./storage/sqlcipher ./internal/platform/windowsprotectedstore ./internal/storage/privatepersonal ./internal/experience/api ./cmd/bhg` on the exact source. The API group includes the Family cited-source status SQLCipher close/reopen test.
- Separate synthetic owner-path test passed: `go test -tags=bhg_sqlcipher,bhgproductacceptance -count=1 -run '^TestProductServicePackagedPassportCitationSurvivesSQLCipherRestart$' ./cmd/bhg`. It exercises one fixed synthetic save, service-composition reopen, exact citation recovery, stale-session denial, and replay denial. Authenticator and opener are injected test components.
- Full Commitments Node suite and `tsc --noEmit` passed on the integrated UI source. Commitment and Continuity production bundles built for this package; Vite warned that the main Commitment chunk is 663 kB before gzip and 176 kB after gzip.
- `scripts/check_text_integrity.py` passed for 1,824 UTF-8/LF files. Independent `MakeAppx unpack` succeeded and verified source revision, clean VCS metadata, product tag, opener, SQLCipher pin, broker hash, and package hash sidecar.

## Qualification boundary

- Output directory ACL is inherited and limited to `<owner-host>\<owner>`, `SYSTEM`, and `BUILTIN\Administrators`.
- The MSIX and broker are `NotSigned`; the package is uninstalled and is not a qualified installer.
- No installed UI, LocalService runtime, real OS authenticator, same-user installed-service denial, or installed restart recovery was exercised.
- No real mailbox, model inference, PayPal service, provider write, or family/device identity was used.
- Hosted owner-bundle signing/qualification still requires GitHub Actions availability. Physical Hello/FIDO is required after a signed exact-source owner bundle exists.
