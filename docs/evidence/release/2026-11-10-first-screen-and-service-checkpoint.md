# First-screen and installed-service checkpoint

- **Observed:** 2026-11-10, private Windows host
- **Product-source baseline before this evidence update:** c759a6e4a1b9e00ec9a75528486a9fc3f17f5228 (source base 7eb55c50b9f76ad7e913e958a29877bb31776c3b)

**All 28 roadmap rows remain assigned; 0/28 are accepted.**

## Openable screens

The integrated private QA core at 6f52ccccdac2a353a466151f6dec990bd37599a6 serves both routes directly. Each route returned HTTP 200. These links are synthetic previews, not the running delivery backend or installed package.

- [Commitments - contractor amendment walkthrough](http://127.0.0.1:18983/commitments/?view=workbench&mode=synthetic-preview&demo=documents-watch)
- [Continuity - cited-note browser-profile walkthrough](http://127.0.0.1:18983/continuity/?view=workbench&mode=synthetic-preview)

From the normal first screens, the shortest paths are:

- Commitments: open the default workbench, choose Explore the synthetic BHG preview, choose the Documents & Watch card, then Open overview. The direct link above opens that walkthrough immediately.
- Continuity: open the default workbench, then choose Open browser-only preview beside Start from one exact passage.

### Exact Commitments clicks

The first link opens the Documents & Watch walkthrough. Follow these controls in order:

1. Open synthetic document
2. Review this exact passage
3. Check: I reviewed this exact synthetic passage and source reference.
4. Add V1 to this page preview
5. Review the V2 change
6. Check: I reviewed the changed passage. Importing it does not approve an external action.
7. Add V2 to this page preview
8. Review the corrected draft preview
9. Check: I approve only this corrected synthetic example for a page-memory receipt.
10. Record fresh synthetic approval
11. Show synthetic preview receipt

V1 is 4 hours at USD 100 (USD 400). V2 changes the rate to USD 90 (USD 360); the V1-dependent approval becomes stale while the unrelated mileage review stays current. The old approval is displayed as refused before the corrected-draft example. This is all browser page memory: the receipt says SYNTHETIC-PREVIEW-RECEIPT-001, DRAFT PREVIEW - NOT CREATED OR SENT, and no provider calls. It is not a PayPal draft or provider receipt; reloading clears it.

### Exact Continuity clicks

The second link uses one fixed fabricated source and note. Click Save this cited sample, then Correct this note, then Reload and recover sample. The page code reads the same item from this browser profile's localStorage and retains V1 in version history. Forget synthetic sample clears that fixed item from this browser profile. No arbitrary note text is accepted, and this path does not use the BHG protected service. The reload/recovery journey is present in the served bundle, but I could not operate the visible browser this turn; no click or restart was observed. A Windows service restart has not been tested.

The direct routes serve JS bundles that exactly match the current private delivery worktree's embedded files: Commitments 70D085664A8A711A7EB21CDAF13FF2B13D17569C6533105A5270C3533B5BB7D3; Continuity DF8063A2208B5844770C564A6750238912542BDE021CA4CA2B1065FD14C04211. The integrated core's /healthz still reports build revision 6f52ccccdac2a353a466151f6dec990bd37599a6, session-memory evidence, and disabled provider dispatch. Thus the UI files match, but this is not a single-build UI/backend/package qualification. The product-source baseline before this evidence update was clean at c759a6e4. No delivery package or combined suite has been produced from the resulting revision. Both source apps use the shared inline-SVG BrandIdentity mark, action icons, and offline system-font tokens; packaged rendering remains unverified.

The existing Chrome window was on the Continuity browser preview at 127.0.0.1:5174 and its accessibility snapshot showed the fixed note at version 2 with version 1 in history, recovered from that browser profile. No button was clicked in this observation. A GET for /commitments/?view=workbench&mode=synthetic-preview&demo=documents-watch on port 5174 returned the Continuity HTML shell, and /api/v1/continuity/items on that port returned HTTP 502. Use the port 18983 direct links above for the two-app integrated preview. The Computer Use native input pipe and browser-access host were unavailable, so no click-through or screenshot is retained. See the C judge card for rights and asset details.

## First runtime failure, owner, and next action

Both shells load, but GET http://127.0.0.1:18983/api/v1/continuity/items returns HTTP 409. The same runtime's /healthz returns 200 and reports evidence_storage=session-memory-only and provider_dispatch=disabled. The first failure is the protected owner-data boundary; the browser-profile preview above does not exercise that service. Owner: Luna, protected-service integration. Next: align the already installed .69 app broker with the .67 protected service, repeat the protected read, and prepare the real synthetic save/restart/relogin recovery before asking Owner for Hello/FIDO. The installed route has no restart-recovery receipt yet. The old 5174/Vite proxy's 502 was from its separate route and is not the current direct-core result.

Installed package evidence: version `1.0.0.69`, manifest commit `e80be7ac7d2b8829edd1b8096b33a4e4e4812293`, package family `DarthCeltic.BHG_vh8knkbzd4zjp`. The exact signed private package at `<private-build-root>/outputs/owner-signing-e80be7ac-20261109/BHG-1.0.0.69-private-local-signed.msix` has SHA-256 `CC36F6B7452A0D15887A5D00765D458CB4EBBA121FDA45D3FFBF25E7ED7A7EDA`, valid package signature, publisher `CN=BHG Private Local Candidate`, signer thumbprint `68A8983A48D1282FC872BD47D3300255B6BF4295`.

Read-only service-registry inspection confirms LocalService and restricted SID type `3`. Its `--broker-image-path` is `C:\Program Files\WindowsApps\DarthCeltic.BHG_1.0.0.67_x64__vh8knkbzd4zjp\bhg.exe`, while the installed owner package is `.69`. The current service code compares the OS-reported client executable path with this exact configured path and rejects a mismatch at `image_mismatch` (`internal/platform/windowsisolation/product_service_windows.go:651-659`). Existing `.67` event 200 entries report only the earlier generic `pipe_request` stage, so they do not prove that this identity check produced those specific events. The version mismatch is independently verified and remains the first concrete boundary defect to repair. Direct HTTP probes returned 200 for both 18983 app routes; no server restart was performed.

The service update’s default mode remains read-only. A non-elevated preflight stopped at its explicit administrator check: `A Windows administrator must run this explicit BHG service repair.` It made no service, file, trust, or data changes. No UAC prompt was launched by Luna. The exact candidate-bound update script is `scripts/update-bhg-protected-service.ps1`; its `-Apply` path stages only the verified broker and SQLCipher runtime, changes only the existing service image path, restarts the service, and reads back the process image and restricted SID. It preserves the LocalService identity and state directories. The current code now ignores unrelated guarded QA `bhg.exe` processes under T: and still blocks installed WindowsApps broker/service images. PowerShell parsing returned zero errors, and a read-only probe classified all four live guarded QA binaries outside the block set.

The owner-visible next step is to run this command from a visible elevated Windows session on the approved existing account. The private package path, version, commit, archive hash, publisher, and signer thumbprint above bind the operation. The step remains pending; the packaged UI must be closed before the script proceeds. The automated UAC retry remains stopped.

```powershell
& '<private-build-root>\worktrees\delivery-synthetic-20261110\scripts\update-bhg-protected-service.ps1' -PackageFamilyName 'DarthCeltic.BHG_vh8knkbzd4zjp' -ExpectedRepositoryCommit 'e80be7ac7d2b8829edd1b8096b33a4e4e4812293' -ExpectedPackageVersion '1.0.0.69' -SignedPackagePath '<private-build-root>\outputs\owner-signing-e80be7ac-20261109\BHG-1.0.0.69-private-local-signed.msix' -ExpectedPackageSHA256 'CC36F6B7452A0D15887A5D00765D458CB4EBBA121FDA45D3FFBF25E7ED7A7EDA' -ExpectedSignerThumbprint '68A8983A48D1282FC872BD47D3300255B6BF4295' -Apply
```

## Other lanes and remaining gates

- **A - PayPal:** all six gates remain not_qualified; provider writes remain unreachable. Static source review confirms the amended V1 approval is invalidated before fake creator entry and the exact DRAFT comparator checks the reviewed payload, while merchant role is not independently bound to the seller before create. A new PayPal-source review identifies a Dashboard path to inspect the Sandbox Merchant app and selected business account, but this does not prove Invoicing authority and has no trusted BHG receipt producer/consumer yet. A separate retained synthetic fault-injection run at 4ce0ccf5 records one fake DRAFT, lost reply, durable UNKNOWN, and read-only reconciliation without a blind retry; it is not PayPal network evidence. The broader F21 review leaves Disputes scope and Referenced Payouts read contract unresolved. See [six-gate owner card](../paypal/2026-11-10-six-gate-owner-decision-card-6411a8a6.md), [source review](../paypal/2026-11-10-f05-dispatch-readback-source-review-6411.md), [Dashboard authority path](../paypal/2026-11-10-f05-dashboard-app-authority-evidence-path-91f8f63c.md), [UNKNOWN fault-injection review](../paypal/2026-11-10-f06-synthetic-fault-injection-review-6411.md), and [portfolio gap map](../paypal/2026-11-10-f21-portfolio-reference-owner-gaps-94dd37e8.md). Exact Sandbox seller/app, Invoicing enablement, callback, execution-only credentials, and separate one-DRAFT consent remain owner inputs.
- **B - model and Gmail:** the pinned zero-fee model remains NOT QUALIFIED; historical evaluation is 29/51 with seven unexpected candidates. The exact source/model/purpose proposal grant is implemented as one-use and five-minute, but no inference occurred. Gmail lifecycle source paths exist, but RealDataImportAllowed=false stops before Google client setup; no OAuth or mailbox access occurred, and the flag remains false. The MCP catalog is 17 tools (6 bounded, 9 Scroll Research, 2 inert synthetic proposals); its spec and description now accurately distinguish read-only GET /registry from POST /plan. The reviewed MCP wording/spec patch and B owner evidence are selectively integrated in this private worktree but are not candidate-qualified; the one combined suite has not run. See the [model/oracle delta](../model-evaluation/2026-11-10-builder-b-model-grant-and-oracle-adoption-delta-plan.md), [Gmail lifecycle audit](../connectors/2026-11-10-builder-b-gmail-end-to-end-evidence-audit.md), [Gmail owner card](../connectors/2026-11-10-builder-b-gmail-pilot-owner-decision-card.md), and [MCP implementation guide](../../MCP-IMPLEMENTATION.md).
- **C - Continuity and judge setup:** the private quickstart now gives both app routes and exact synthetic clicks, but fresh-machine rehearsal remains NOT RUN and Kiro evidence remains NOT CAPTURED. Current source imports the five code-authored SVG alternatives; their rights remain unconfirmed and the embedded bundles still use old PNGs. See the [private judge quickstart](../../KIROWEEN-PRIVATE-JUDGE-QUICKSTART.md), [source/art/brand audit](../rights/2026-11-10-c-source-art-brand-static-audit.md), [SVG rights disposition](../rights/2026-11-10-c-svg-rights-disposition.md), and [judge card](../contest/2026-11-10-b91a-fresh-machine-judge-card.md).
- `RealDataImportAllowed=false`; no private source, provider credential, external write, mailbox, paid service, or production money was used.

The current app preview is a usable synthetic journey, but no visible click-through was captured this turn. It does not establish the installed owner session, service-backed citation recovery, live model proposal, or PayPal Sandbox DRAFT. On 2026-11-10 at 11:53 UTC, a single guarded dry-run for `delivery-full-candidate-suite` (`ExpectedCUseGiB=4`, run ID `f3b3cbd096af4385957ae3e5952a42e2`) observed 66.55 GiB free on C: and 18 GiB reserved by four `run-local-qa` jobs and two previews. The six reservation PIDs were live PowerShell processes with matching recorded start times. The run projected 44.55 GiB against the 50 GiB floor (`CanStart=false`); no reservation was acquired and no suite started. Leave those processes untouched. Recheck capacity only after their reservations end, then run the combined suite once on the final clean source SHA and retain T: outputs.

## Update after Owner's elevated service-repair attempt - 2026-11-10

Owner ran the exact `.69` `-Apply` command above from an elevated PowerShell window. Administrator validation passed, then the preflight stopped at `Assert-ServiceInstallDirectoryAcl` with `Protected service install ACL is missing an exact access rule at 'C:\Program Files\BHG\ProtectedService'.` This check precedes package staging and all service, file, and ACL mutations. Current independent readback still shows app `.69`, service broker path `.67`, service running, `/healthz` build `6f52ccccdac2a353a466151f6dec990bd37599a6` with session-memory-only storage and dispatch disabled, and protected items HTTP 409. No ACL, package, service, trust, or data state changed. The next action is an elevated **read-only** ACL display and review; do not rerun `-Apply` until the exact current rules are understood. The separate signed `.70` artifact is bound to older core `6f52cccc` and remains uninstalled; it is not the current `d580acd5` delivery candidate.

The owner screenshot confirms the elevated command reached this same fail-closed preflight. To expose the exact live rules without changing them, run this read-only block in the already-open elevated PowerShell window and return its output:

```powershell
$serviceRoot = 'C:\Program Files\BHG\ProtectedService'
$serviceAcl = Get-Acl -LiteralPath $serviceRoot
[pscustomobject]@{
  Path = $serviceRoot
  Owner = $serviceAcl.GetOwner([System.Security.Principal.NTAccount]).Value
  Protected = $serviceAcl.AreAccessRulesProtected
}
$serviceAcl.GetAccessRules($true, $true, [System.Security.Principal.NTAccount]) |
  Select-Object IdentityReference, FileSystemRights, AccessControlType, IsInherited, InheritanceFlags, PropagationFlags |
  Format-Table -AutoSize
```

This did not rerun the updater, start UAC, or change an ACL. The source installer initially stages the directory with SYSTEM and Administrators, then `enable-bhg-protected-service.ps1` is expected to set the protected three-rule ACL: SYSTEM and Administrators FullControl plus the service SID ReadAndExecute. The updater expects that final shape. Owner later supplied the live ACL rows in the screenshot analyzed below.

## ACL screenshot diagnosis and updater correction - 2026-11-10

Owner's screenshot shows three explicit Allow entries: SYSTEM FullControl, Administrators FullControl, and the expected `NT SERVICE\BHGProtectedState` SID `S-1-5-80-937111262-832943990-311266117-4071594919-651025807` with `ReadAndExecute, Synchronize`. The updater compared the raw `FileSystemRights` integer to `ReadAndExecute` alone, so this Windows-canonical `Synchronize` bit was treated as unexpected. The screenshot's inheritance columns are clipped; the later package-bound preflight passed the complete ACL checks.

## Package-bound preflight and apply result - 2026-11-10

Owner ran the exact `.69` read-only preflight from the already elevated PowerShell session. It passed the package signature/hash, owner and protected-ACL checks and stated that LocalService data/runtime directories would not be modified. The preflight made no changes.

The first `-Apply` staged or verified the exact `.69` service payload and reached the service-path update. Windows returned `sc.exe` exit `1639`; the updater reports that the prior `.67` registration was retained and the previous service restarted. The LocalService data/runtime directories were not modified. Commit `57e975676a25b9a537154579d27670f7d6b2b192` changed the argument split, but Owner's retry returned the same `1639`; that first diagnosis was incomplete. Current commit `1b8145f30db7bd747816f44e4f2ac085f08c7203` removes `sc.exe config` from the update and rollback paths and calls `ChangeServiceConfigW` directly with only the image-path field changed. PowerShell parse and C# interop compilation passed. A safe smoke call reached `OpenServiceW` and returned the expected 1060 for a unique nonexistent service; it made no service change. At the time this update was first recorded, the direct API had not yet run against the installed service.

**Next action:** with the installed BHG app closed, rerun the exact command above with `-Apply` from the same visible elevated session, using the current direct-API script. No new UAC prompt is needed or will be launched. Luna will then read back the service registry path, running process image, LocalService identity and restricted SID. Hello/FIDO remains pending until that readback succeeds and the protected synthetic save/restart/relogin route is staged.

Commit `04830b2813065c461608ad57d37985f6a3602508` updates `scripts/update-bhg-protected-service.ps1` to ignore only `Synchronize` when comparing service directory, file, and protected-state rights. Principal, allow/deny type, protected DACL, owner, rule count, inheritance, and every other rights bit remain exact. PowerShell parsing returned zero errors; a read-only bit check accepted the screenshot's `ReadAndExecute | Synchronize` value and rejected an added write bit. The later apply result and current next step are recorded above.

The earlier preflight-only instruction is superseded: Owner ran that preflight successfully and then ran the two `sc.exe`-based `-Apply` attempts recorded above. The current next step is the direct-API `-Apply` rerun in the already-open elevated session.

## Installed service repair completed - 2026-11-10

Owner ran the direct-API package-bound updater in the visible elevated PowerShell session. Its final output reports: `BHGProtectedState is running with the exact target package/broker binding. LocalService state was not migrated or changed.` The script returns this success only after reading back the exact `.69` service path, running process image, and restricted service SID. The package remains `DarthCeltic.BHG_1.0.0.69_x64__vh8knkbzd4zjp`, SHA-256 `CC36F6B7452A0D15887A5D00765D458CB4EBBA121FDA45D3FFBF25E7ED7A7EDA`. The two earlier `sc.exe` attempts left the `.67` registration in place; the direct SCM API repair succeeded.

A separate non-elevated read-only query sees the service running but cannot read its protected image path or SID type (`sc.exe qsidtype` returns access denied). The elevated updater readback is the qualified service evidence. The unrelated localhost preview at port 18983 still reports build `6f52ccccdac2a353a466151f6dec990bd37599a6`, `evidence_storage=session-memory-only`, and HTTP 409 for `/api/v1/continuity/items`; it is not the installed `.69` app and does not prove the repaired installed route fails. No owner item has been saved yet.

**Next owner action:** from Start, search `BHG`, open the installed app, and sign in with Windows Hello/FIDO. Use only the synthetic cited sample. The current source code still needs its combined guarded suite and a package rebuild from one final SHA before it qualifies as the single-build demo.
