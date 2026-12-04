# MSIX service SID configuration failure

## Attempt identity

- Source revision: `01b56d25efb69dd160d2ed2f375be447569c8d6d`.
- Hosted Windows build/test run: [41502058875](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41502058875).
- Acceptance report artifact: [13169097556](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41502058875/artifacts/13169097556), retained privately until 2026-12-02.
- Ephemeral test package family: `DarthCeltic.BHG_h07t72chj3gsy`.
- Signed package SHA-256: `63ec989d49145113df192e7db9cf92d18103a547ca9aa6757f69d13c27b48e87`.

## Result

The ordinary unsigned package build passed, the acceptance MSIX was signed and installed, and Windows registered the packaged service. Service setup then ran `sc.exe sidtype BHGProtectedState restricted`; Windows returned exit code 5 (access denied). The runner stopped before starting the service or exercising the UI-to-broker-to-service path.

The retained report marks the service state root, service restart, unpackaged same-user denial, and same-package AppContainer denial as false. Owner verification is `unqualified`; provider writes, invoice sending, and payment recording remain disabled. This is a failed product-install experiment, not a product-boundary pass.

Microsoft's [`desktop6:Service` manifest schema](https://learn.microsoft.com/en-us/uwp/schemas/appxpackage/uapmanifestschema/element-desktop6-service) exposes `Name`, `StartupType`, `StartAccount`, and `Arguments`, with no service SID type field. The observed post-install configuration denial means this MSIX-managed-service path cannot currently establish the required restricted service token.

## Engineering disposition

Do not accept an unrestricted token or relax the service boundary. The follow-up candidate keeps the owner-facing app and broker in MSIX and installs a separate, publisher-signed LocalService executable through the privileged service setup path. It must set and read back `SERVICE_SID_TYPE_RESTRICTED`, apply the service SID ACL before startup, and verify the packaged broker's package SID, exact image path, and PID. This remains a candidate pending disposable Windows qualification and comparison with the DPAPI-NG package-bound design; it is not a production architecture selection.

No developer-host service was installed, no personal state was created, and no provider endpoint was called.

## Separate-service follow-up attempt

- Source revision: `7a0d3fc5c2966b46e86383fbc4c565c62fbd2ad4`.
- Hosted Windows build/test run: [41505257015](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41505257015).
- Acceptance report artifact: [13171165925](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41505257015/artifacts/13171165925), retained privately until 2026-12-02.
- Test package family: `DarthCeltic.BHG_h07t72chj3gsy`.
- Signed package SHA-256: `d4cb8dbba4db086763a94c2e6c12c1ae3ea8ffee039c694ec5f9823ad634dde3`.
- Separately signed service executable SHA-256: `e45a4e80e74ff3a62ea5c96774c0b00cc0b53d6c0f5f0b1fff1d96a631243945`.

The Windows job signed and installed the package and verified the copied service executable signature. Service registration then failed with `sc.exe create` exit 1639 (invalid command line), before SCM created the service. The report confirms no service state root, startup/restart, broker-to-service request, peer denial, or owner verification was exercised; all provider writes and PayPal writes remained disabled. This was a harness argument-format failure, not evidence for or against the separate-service boundary.

The setup now passes `sc.exe` option names and values as distinct arguments, preserving the full executable-plus-arguments binary path as one value, and retains native command output on failure. Microsoft documents the required `option= value` spacing in the [`sc.exe create` reference](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/sc-create). The corrected command still requires a fresh disposable-runner result.

## Service-command quoting follow-up

- Source revision: `f3ca647c4924200e5ada5ab6520212e3b41b9c45`.
- Hosted Windows build/test run: [41506456156](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41506456156).
- Acceptance report artifact: [13171152138](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41506456156/artifacts/13171152138), retained privately until 2026-12-02.
- Test package family: `DarthCeltic.BHG_h07t72chj3gsy`.
- Signed package SHA-256: `f197e12524ccf8a2d215e36109933ee40dcf58707403bd3e951280cf4faa43c4`.
- Separately signed service executable SHA-256: `09a188bd66d383b1de12fbe4039c16b6c8e4c5108d8537b142f21ac822987287`.

The package and copied service executable signatures verified, but `sc.exe create` returned 1639 and printed its usage help. A safe local Python `argv` echo reproduced the Windows PowerShell 5.1 behavior: quotes embedded in the binary-path string caused whitespace inside Program Files paths to become separate arguments before `sc.exe` received them. The failure report confirms no service registration, service state, startup/restart, broker request, peer-denial case, or owner verification occurred. All provider and PayPal writes remained disabled.

The next candidate replaces shell-based service creation with the native SCM `CreateServiceW` API, passing the exact binary path as one string and protecting the service-control DACL before startup. This is still only a disposable-runner test candidate.

## Native SCM registration follow-up

The first candidate using native SCM registration was commit `63419f064ee49df82cb9af8b0cfaa8f9d7bc9664`; its hosted run `41508057830` stopped earlier in the registered-package peer test before service setup. Commit `104118910e3e1c3e9928cac03f7b5ce9aeb4e836` fixed that test with the same explicit acknowledgement pattern already used by the package connection test. Hosted run [41508986488](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41508986488) then passed the package-pipe integration but failed when `CreateServiceW` registered `BHGProtectedState`. The test-signed MSIX installed and the external `bhg.exe` signature verified; no service or protected state was created. The runner report is [artifact 13172208696](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41508986488/artifacts/13172208696), retained privately until 2026-12-02. The acceptance JSON records the package SHA-256 as `234c7921cf05da6b5695ece7896b6c75819d1bd45ff09f546392ef52d6be40f1` and service executable SHA-256 as `651e9925d28f2f17a9c763914bfd05073ccbe50bb59eca5181dcc7f521bf6a9b`.

The first PowerShell error output did not include the native `CreateServiceW` error code. After adding that diagnostic, hosted run [41510244169](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41510244169) reproduced service-registration failure with Win32 error 87 (`ERROR_INVALID_PARAMETER`). The installer passed `NULL` for `lpPassword` while selecting `NT AUTHORITY\LocalService`; Microsoft's `CreateService` documentation says to pass an empty string for LocalService. The next candidate passed `""`, but hosted run [41511443459](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41511443459) returned the same error 87. Its retained [acceptance report artifact 13173249140](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41511443459/artifacts/13173249140) records package SHA-256 `1ee83cc629ae868609a1d27ecaef1e329810cf4db7bacf144d9aa36a5a1f8a7e` and service binary SHA-256 `c868507c9745d4b7449e0f242b23620b7a112b9840dddbc449671d4e44e11139`; no service or protected state was created. The call also passed an output pointer for `lpdwTagId` despite having no load-order group; Microsoft's documentation says this pointer should be null when no tag is used. The current candidate passes a null tag pointer. This remains a hypothesis pending another hosted run, not a qualified fix. See [Microsoft CreateService documentation](https://learn.microsoft.com/en-us/windows/win32/api/winsvc/nf-winsvc-createservicew).

The SCM registration design remains unqualified; no owner workflow, service restart, synthetic protected mutation, or WebAuthn verification occurred in the failed run.

## Restricted product service setup reached UI acceptance

Hosted run [41512591422](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41512591422) for commit `0154514893ccb75d6bfa881759e8892e0a4046c9` moved past `CreateServiceW`. Its retained [acceptance report artifact 13173598439](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41512591422/artifacts/13173598439) records package SHA-256 `11848e8e893555a165c42e94c72f745efe8c018652193edd75486ecb75b860ff` and service executable SHA-256 `c7a4647ae0a4bc4091cc57bbc568196b564f77f1729c4398d1ecbcc526f63644`. The product service was registered with `SERVICE_SID_TYPE_RESTRICTED`, its service-owned state root was initialized, and both the unpackaged same-user peer and same-package pipe peer were denied. The service-restart and packaged UI-to-service checks were not reached.

The first packaged UI smoke then exposed a harness interop defect. `GetAppContainerFolderPath` accepts the SID as a Unicode string (`PCWSTR`), but the PowerShell C# helper passed the binary `PSID` pointer returned by `DeriveAppContainerSidFromAppContainerName`. Windows returned `0x80070539` (`ERROR_INVALID_SID`) before the UI launched. The helper now converts the binary SID to its canonical string and passes that string, matching the existing Go implementation and Microsoft's [GetAppContainerFolderPath signature](https://learn.microsoft.com/en-us/windows/win32/api/userenv/nf-userenv-getappcontainerfolderpath). This correction still requires hosted confirmation. No owner authentication or protected synthetic mutation was exercised; owner verification and provider dispatch remain unqualified/disabled.
