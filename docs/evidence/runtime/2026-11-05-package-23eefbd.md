# BHG private-product package and recovery evidence — 2026-11-05

## Candidate identity

- Source commit: `23eefbdfdfd1320543ee9d62b7c720e580b76b4a` on private branch `codex/gmail-adapter-integration-20261104`.
- Package: `%TEMP%\BHG-MSIX-23eefbd-20261105\BHG-1.0.0.0-unsigned.msix`.
- Package SHA-256: `b6df659c5541bda42abb381c39097f86991aba054a071bdc999b3e7efd1661b0`.
- Unpacked broker `bhg.exe` SHA-256: `ce2bd4ee0ff8fc9ea97c0937daeb9c3e7444ba2b13c87bbeafcd93a90195aca8`.
- The build manifest identifies `private-product`, the sole Go build tag `bhg_sqlcipher`, and `internal/platform/windowsprotectedstore.OpenProtectedStore`. It identifies SQLCipher v4.20.0 at source commit `355d4db92d3404e71faa8088d071a71d767807f4`, with static-library SHA-256 `c87b75127d3ee030c7ee84dd670031f3963e32f8aa9933688e8566c71aa4c14a`. The independent acceptance-only tag is not present in this product package.
- The package is unsigned and uninstalled. The signature probe reports `NotSigned`; do not install this candidate on the active owner desktop or use it for real data.

## Release inventory

- Pinned Syft v1.56.0 archive SHA-256: `c4cd2846dc0128e29a947bc6f56e1e5ef01707275b0e58590fbe48105198661d`.
- Hash-bound receipt: `%TEMP%\BHG-MSIX-23eefbd-20261105\release-evidence\bhg-23eefbd.inventory-receipt.json`.
- Private raw SBOM and CycloneDX files remain beside the receipt outside Git. Raw SHA-256: `75af288bba37ba926f012ac8ba54fd6cc2dc7276a2ce1bdb1f891bcd1e5ee099`; CycloneDX SHA-256: `7011b970af12bfea35231c80bf1d0b3b03635023a323c0ad7afdf5f501fd2adc`.
- Inventory contains 109 package components and 277 file components. All 286 packaged payload files matched the unpacked MSIX bytes; `[Content_Types].xml` is the only archive-only packaging metadata entry. Syft does not identify the static SQLCipher library as a package; the manifest, pinned source commit, and library hash bind that native input.
- Package build ran the SQLCipher-tagged engine/opener tests successfully. This proves build inputs and package contents; it does not prove that the opener ran under the installed restricted service.

## Synthetic recovery evidence

The tagged command was run on Windows/amd64 against this exact commit:

```powershell
$env:GITHUB_SHA = '23eefbdfdfd1320543ee9d62b7c720e580b76b4a'
$env:BHG_SYNTHETIC_INTEGRATION_REVISION = $env:GITHUB_SHA
go test -tags=bhg_synthetic_integration ./internal/experience/api `
  -run 'TestSyntheticSourceToUnknownRecoveryAfterRestart|TestSyntheticSourceToResultWorkflowPersistsAndRecovers' `
  -count=1 -v
```

Both tests passed. Private retained JSON and console output are in `<local-dev-root>\BHG-research\open-source-fit-2026-11-05\morning-integration\synthetic-source-to-result-23eefbd.json`, `synthetic-unknown-recovery-23eefbd.json`, and `synthetic-recovery-23eefbd.log`.

- Source-to-result evidence records a verified nonempty result, exact quote recovery, a persisted approval and receipt, one fake create, one fake readback, and recovery from a separate test process.
- UNKNOWN recovery evidence records one fake create, one search, one readback, a verified receipt chain, and no create during reconciliation.
- These are synthetic API integration tests with a fake owner ceremony, fixture-only gates, and fake provider. `service_restart_qualified=false`; they are not the installed BHG LocalService/Passport save/full-service-restart acceptance and do not prove real PayPal behavior.

## Preview and remaining qualification

- The isolated current-checkout preview is available at `http://127.0.0.1:9004/commitments/?view=workbench&mode=synthetic-preview`. `qa:verify` reports this exact source commit with `modified=false`, Go 1.27.2, embedded Commitments/Continuity assets, provider dispatch disabled, and all protected/provider-action routes blocked. No browser-rendered screenshot was captured because the IDE browser access host was unavailable.
- The next owner milestone remains open: install a privately trusted package on an authorized disposable Windows environment; verify the restricted service opens SQLCipher; save one synthetic Passport item with its source reference; stop/restart UI, broker, and service; recover the same item; then prove same-user unauthorized denial and required wrong-key/tamper/recovery behavior.
- Current blockers are the unavailable authorized disposable Windows/private signing-trust path, physical owner authentication for the real owner journey, and GitHub Actions spending preventing hosted jobs from starting. Local checks do not replace those acceptance steps.
