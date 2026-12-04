# Owner AllSigned trust diagnostic

## Current evidence

The latest private owner-bundle qualification attempt, [run 41776556316](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41776556316), stopped in the synthetic PowerShell `AllSigned` trust probe. Adding the unique test certificate to `CurrentUser\AddressBook` completed and its exact thumbprint was read back. The bounded `certutil.exe -user -addstore Root` worker did not report completion before its 20-second deadline; its retained output ended after `Signature matches Public Key`. Cleanup checked the exact thumbprint in the physical and logical `CurrentUser\Root` views and confirmed it absent. The workflow withheld bundle creation.

An earlier attempt using .NET `X509Store` to add the test signer to `CurrentUser\Root` also timed out. These are two different supported Root-store write paths; neither justifies retrying the mutation on the interactive host.

This is a **PowerShell script-trust** issue. The separate MSIX path uses machine `LocalMachine\TrustedPeople`; earlier package/service qualification reached and passed package install and signature verification. Microsoft documents the MSIX test-certificate trust path in the machine Trusted People store, while its PowerShell signing guidance says a self-signed script signer must be in Trusted Root. These are different trust consumers and stores: [PowerShell `about_Signing`](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.core/about/about_signing?view=powershell-7.2), [MSIX package trust troubleshooting](https://learn.microsoft.com/en-us/windows/msix/msix-troubleshooting-guide), and [SignTool package-signing guidance](https://learn.microsoft.com/en-us/windows/win32/appxpkg/how-to-sign-a-package-using-signtool).

No installer change is supported by the evidence. The owner pre-stage hash checks, publisher signature checks, package trust, and `AllSigned` policy serve different purposes; this diagnostic does not remove or weaken any of them.

## Bounded diagnostic

Run the manual **BHG owner AllSigned trust diagnostic** workflow on `main` with `confirm_synthetic_only=true`. It uses a disposable `windows-2022` runner and:

1. Creates a unique, one-day, non-exportable self-signed code-signing certificate and marker script; creates the second signer only if the control result is attributable to `AllSigned`.
2. Reads back each Authenticode signer thumbprint and records its signature status (including an untrusted-chain status), then launches each script in native 64-bit Windows PowerShell 5.1 with `-ExecutionPolicy AllSigned -NonInteractive`.
3. Runs one control with no publisher trust and one test with only the exact public certificate temporarily added to `CurrentUser\TrustedPublisher`.
4. Inspects each exact certificate in `CurrentUser\Root` before and after the test. The store worker rejects every Root action except read-only inspection.
5. Bounds store workers and child PowerShell execution, retains the stage, process result, stdout/stderr, HRESULT and any parseable Win32 error, then verifies exact certificate cleanup.

The workflow produces a JSON report for diagnostic use only. It does not install or sign an MSIX, create an owner bundle, or qualify a release. The private owner-bundle workflow remains the qualification path.

## Interpret the report

- `TrustedPublisherOnlyDeniedOnThisRunner`: the no-publisher control was denied with a recognized PowerShell execution-policy trust message, the TrustedPublisher-only test was denied with a recognized policy trust message, the signer was absent from Root, effective policy allowed attribution to `AllSigned`, and cleanup was verified. This supports the existing Root prerequisite; it does not itself fix the timed-out Root writer.
- `TrustedPublisherOnlyAcceptedOnThisRunner`: the same controls show the publisher-only script executed while its signer was absent from Root. This is an environment observation that requires review against the Microsoft contract before changing the owner workflow.
- `Inconclusive`: a Group Policy override, unexpected control result, timeout, ambiguous child result, unclassified process failure, or missing stage prevents attribution.
- `Failed`: a bounded operation, exact certificate cleanup, report retention, or safety check failed. Inspect the retained stage/exit/HRESULT and worker output before planning another experiment.

A Root read timeout is a read-only diagnostic failure, not permission to retry a Root write. A timed-out store worker is never overlapped with cleanup; the report marks cleanup unverified and preserves synthetic diagnostic files on the disposable runner.

## Invocation boundary

Run the diagnostic only through the manual GitHub Actions workflow. The script requires the Windows Actions runner environment, full candidate commit SHA, `RUNNER_TEMP`, and explicit `-ConfirmSyntheticOnly`; it refuses direct desktop execution. The workflow starts the wrapper with `-ExecutionPolicy Bypass`, but each synthetic marker is a separately signed file launched by child Windows PowerShell with `-ExecutionPolicy AllSigned -NonInteractive`. No execution-policy setting is changed in the registry.

## Current blocker and next action

The previous timeout did not establish whether `TrustedPublisher` alone satisfies PowerShell's trust check in this exact hosted environment, nor did it retain a Windows error code from the Root provider. The manual diagnostic tests the first question without modifying Root and records the precise failing stage for the second. GitHub Actions must be runnable again before the hosted result can be retained; recent workflow attempts were blocked before job startup by the account payment/spending-limit notice. After that account-level issue is resolved, run this diagnostic first. Do not retry `CurrentUser\Root` mutation unless the diagnostic evidence and Windows contract identify a specific supported alternative.
