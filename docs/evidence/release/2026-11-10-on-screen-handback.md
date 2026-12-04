# BHG on-screen handback

## Current owner handback after service repair - 2026-11-10

- **Current untested source/test revision:** `9cc60833`, with product code commit `52c27065` (C's protected Continuity error-state fix) on top of `231e9c2bac3462ee9214dd4b82b38c396ca550d2`, plus C's mounted-UI regression coverage and Continuity/artwork evidence. The fix hides protected readback while the list is loading or unavailable and makes the 409 message cover owner-access and version rejection. The new tests are unrun; no combined suite or package has been produced for this revision.
- **Installed app and service:** Start-menu app `BHG` is installed at version `1.0.0.69`, package SHA-256 `CC36F6B7452A0D15887A5D00765D458CB4EBBA121FDA45D3FFBF25E7ED7A7EDA`. Owner's elevated updater output confirms `BHGProtectedState` is running with the exact `.69` package/broker binding and that LocalService state was not changed. This installed package comes from earlier source `e80be7ac`, so it is an interim service smoke, not the final single-SHA build.
- **Owner's next click:** Start → search `BHG` → open the app → complete Windows Hello/FIDO personally. Use only the synthetic cited sample. The desktop inventory showed BHG registered but not running; the native `@oai/sky` pipe failed to connect. The app has not yet been opened after service repair, and no installed item has been saved. No app screen, Hello prompt, or click-through is claimed here.
- **Openable preview links:** [Commitments amendment walkthrough](http://127.0.0.1:18983/commitments/?view=workbench&mode=synthetic-preview&demo=documents-watch) and [Continuity cited-note walkthrough](http://127.0.0.1:18983/continuity/?view=workbench&mode=synthetic-preview). The routes return HTTP 200, but they are served by the old `6f52cccc` core (`session-memory-only`, provider dispatch disabled). Its protected list GET returns 409; that is not an installed `.69` app request.
- **Exact preview clicks:** Commitments: `Open synthetic document` → `Review this exact passage` and check the passage confirmation → `Add V1 to this page preview` → `Review the V2 change` and check its confirmation → `Add V2 to this page preview` → `Review the corrected draft preview` and check the synthetic approval → `Record fresh synthetic approval` → `Show synthetic preview receipt`. V1 is 4 × USD 100 = USD 400; V2 is 4 × USD 90 = USD 360. The old dependent approval becomes stale before the corrected draft; unrelated mileage stays current. The displayed `SYNTHETIC-PREVIEW-RECEIPT-001` is a page-memory DRAFT PREVIEW, not a PayPal receipt, and clears on reload.
- **Continuity preview clicks:** `Save this cited sample` → `Correct this note` → `Reload and recover sample`. The fixed note V2 and V1 history persist in browser-profile `localStorage` after a page reload; this has not survived a BHG service restart. The protected source UI now displays item/version/history and current-list ETag as a readback reference, explicitly not a signed receipt; it only appears after the protected API succeeds.
- **Current gates:** all 28 rows remain assigned; 0/28 accepted. The guarded combined-suite dry run (10:02 ET, run `62f6e2778f4e449ba9c24bc3b707481e`) projects 44.89 GiB free against the 50 GiB floor, so no suite or package ran. PayPal's six gates remain closed; no live AI inference or Gmail OAuth occurred; fresh-machine judge rehearsal and Kiro evidence remain NOT RUN/NOT CAPTURED.

**Observed:** 2026-11-10, private Windows host
**Prior on-screen snapshot:** delivery worktree `f2fd500aa7ebc52dbd542fb1033f6e61fb1da19b` (documentation-only update over `f3e9331106b35e0370e85f6a779740f9c76e3964`; its latest app-code commit `144a1277` added inline seasonal artwork over source baseline `c759a6e4a1b9e00ec9a75528486a9fc3f17f5228`)
**Running preview core:** `6f52ccccdac2a353a466151f6dec990bd37599a6`
**Roadmap:** all 28 rows remain assigned; 0/28 accepted.

## Earlier source-only snapshot - 2026-11-10

The current private delivery line is `codex/delivery-synthetic-20261110`; before this handback refresh its source/evidence tip was `69e07dff8fe4707055f572d4032cbd09239f202c`. Its app-source changes include C's state-aware Continuity steps and browser-profile labels (`4795f891`), B's lock on model-grant use and revocation after uncertain readback (`06470bc6`), C's shared route helper for both normal workbenches (`295e9661`), C's shared BHG mark/font corrections (`17adab41`), B's F10 excluded-source metadata disclosure (`e6928f0d`), and A's corrected-preview link for any authoritative stale approval (`69e07dff`). The route helper maps the local Vite pairs 5173/5174 and 4173/4174 and uses `/commitments/` and `/continuity/` on the embedded host. Both app sources share the BHG mark, action icons, and offline font tokens. These source changes are not built, rendered, or packaged; generated bundles were left untouched.

The running 18983 core remains `6f52cccc`; its served Commitments and Continuity bundles still contain the old labels, with SHA-256 `70D085664A8A711A7EB21CDAF13FF2B13D17569C6533105A5270C3533B5BB7D3` and `DF8063A2208B5844770C564A6750238912542BDE021CA4CA2B1065FD14C04211`. Both routes return HTTP 200, but the protected items endpoint returns 409. A fresh visual click-through was unavailable this turn: the browser-control host was unavailable and the existing Commitments window was minimized. No new screenshot or UI click is claimed.

A prior Chrome accessibility observation showed the fixed exact passage, note V2, and V1 history under `RECOVERED FROM THIS BROWSER PROFILE`; the tab list at that time contained an inactive `BHG Commitments` tab and the active `BHG Continuity` tab. This verified browser-profile state only. No page control was clicked and no screenshot was captured in that observation. Both 18983 app routes returned HTTP 200; protected `GET /api/v1/continuity/items` returned 409. The current source labels and shared links are visible only after a rebuilt bundle.

## Open the two screens

- [Commitments amendment walkthrough](http://127.0.0.1:18983/commitments/?view=workbench&mode=synthetic-preview&demo=documents-watch)
- [Continuity cited-note walkthrough](http://127.0.0.1:18983/continuity/?view=workbench&mode=synthetic-preview)

Both routes returned HTTP 200 on the latest probe. `/healthz` returned HTTP 200 with build revision `6f52ccccdac2a353a466151f6dec990bd37599a6`, `session-memory-only` evidence, and disabled provider dispatch. The routes above are browser previews on port 18983, not the installed service-backed workbench.

The previous Chrome accessibility snapshot displayed the fixed note at V2, V1 in history, and `RECOVERED FROM THIS BROWSER PROFILE`. That is browser-profile persistence after a page reload, not persistence across a BHG service restart. A fresh UI inspection failed because the browser access host is unavailable; both local HTTP routes remain reachable, so use the direct links above and the manual clicks below.

## Exact synthetic clicks

### Commitments

1. `Open synthetic document`
2. `Review this exact passage`; check `I reviewed this exact synthetic passage and source reference.`
3. `Add V1 to this page preview`
4. `Review the V2 change`; check `I reviewed the changed passage. Importing it does not approve an external action.`
5. `Add V2 to this page preview`
6. `Review the corrected draft preview`; check `I approve only this corrected synthetic example for a page-memory receipt.`
7. `Record fresh synthetic approval`
8. `Show synthetic preview receipt`

V1 is four hours at USD 100 (USD 400). V2 changes the rate to USD 90 (USD 360). Adding V2 marks the dependent V1 approval stale before the corrected draft; the unrelated mileage review stays current. The displayed receipt is `SYNTHETIC-PREVIEW-RECEIPT-001`, labeled `DRAFT PREVIEW - NOT CREATED OR SENT`. It is page memory only, makes no provider call, and is cleared on page reload. This is not the PayPal Sandbox journey.

### Continuity

1. `Save this cited sample`
2. `Correct this note`
3. `Reload and recover sample`

The fixed synthetic note and its V1 history are stored in this browser profile's `localStorage`. The current Chrome screen displayed V2 with V1 in history and the recovery banner. This is browser-profile recovery only; it does not prove recovery after restarting the BHG service. `Forget synthetic sample` clears that fixed browser-profile item. No arbitrary note or private source is used.

The preview page was not clicked through during this observation because the browser navigation host is unavailable. UI state was read from the existing Chrome window, and direct routes were checked by HTTP. No fresh screenshot or click receipt is claimed.

## Initial protected-service failure - resolved after this snapshot

At this snapshot, `GET http://127.0.0.1:18983/api/v1/continuity/items` returned HTTP 409 and the installed `.69` package was bound to the `.67` broker image. The first mismatch is resolved by the elevated direct-API repair recorded in the current owner handback above. The old port-18983 GET remains a different `6f52` session-memory runtime.

`/healthz` reports `evidence_storage=session-memory-only`, `execution_ledger=ready-synthetic-only`, `provider_dispatch=disabled`, and `build_revision=6f52ccccdac2a353a466151f6dec990bd37599a6`. At this snapshot, the installed package was BHG `1.0.0.69` while the running `BHGProtectedState` service pointed at `.67`. The 409 did not prove that changing the path alone would qualify owner storage; that storage journey is still untested.

**Owner:** Luna, service and installed integration.
**Prior next action (superseded by the owner's attempt below):** with the packaged UI closed, run the exact preapproved `-Apply` command from the linked [service checkpoint](2026-11-10-first-screen-and-service-checkpoint.md) in an already elevated PowerShell window.

## Owner's initial elevated repair attempts - 2026-11-10

Owner's screenshot shows the approved `.69` updater running in `Administrator: Windows PowerShell` with `-Apply`. It passed the administrator check and stopped in `Assert-ServiceInstallDirectoryAcl` before package staging or any service, file, or ACL mutation. The exact error was: `Protected service install ACL is missing an exact access rule at 'C:\Program Files\BHG\ProtectedService'.` The updater's read-only preflight requires an exact protected DACL for SYSTEM, Administrators, and the restricted service SID; the screenshot does not identify which rule mismatched.

Static comparison found a likely setup/guard mismatch: the untracked integration `scripts/install-bhg-local-owner-service.ps1` creates the Program Files service root with only SYSTEM and Administrators (lines 120-127), while the updater requires a third `NT SERVICE\BHGProtectedState` ReadAndExecute rule (`scripts/update-bhg-protected-service.ps1`, lines 143-163). The separate `enable-bhg-protected-service.ps1` does create all three rules (lines 369-376). If the untracked installer created this machine's current directory, it would explain the preflight error. The live ACL has not been read back yet, so this is a source-level hypothesis, not a confirmed live-rule diagnosis. The untracked installer remains unchanged.

Independent readback at 2026-11-10 13:36 UTC: package `1.0.0.69` remains installed; `BHGProtectedState` remains running and its registry `ImagePath` still names the `.67` WindowsApps broker. The 18983 `/healthz` route returns build `6f52ccccdac2a353a466151f6dec990bd37599a6`, session-memory storage, and disabled provider dispatch; `/api/v1/continuity/items` still returns 409. A non-elevated ACL read also returns Access Denied. No service repair, package install, trust change, or restart occurred.

**Next action:** do not rerun `-Apply` or change the ACL until its current rules are reviewed. Owner can run the read-only `Get-Acl` display in the already elevated PowerShell window; Luna will compare the exact owner, inheritance state, SIDs, rights, and flags before preparing any further scoped repair. No UAC launch is pending from Luna.

A separate validly signed `1.0.0.70` package exists at `<private-build-root>/outputs/msix-6f52cccc-v1.0.0.70/BHG-1.0.0.70-signed.msix`, SHA-256 `D4EBA60E92668C6F04A913161E2863B00676E49A39EBC150CC9A7F5E0D173BA6`. Its receipt binds it to `6f52ccccdac2a353a466151f6dec990bd37599a6`, not the current delivery source `d580acd5287ed61367825b6ae7a7eca7cfcd6d3a`; it remains uninstalled and is not the current delivery candidate.

## Signer, host, and Hello/FIDO handoff - pre-repair snapshot

- Owner-approved private test identity: publisher `CN=BHG Private Local Candidate`, signer thumbprint `68A8983A48D1282FC872BD47D3300255B6BF4295`.
- Installed package: `DarthCeltic.BHG` 1.0.0.69, family `DarthCeltic.BHG_vh8knkbzd4zjp`; private signed MSIX SHA-256 `CC36F6B7452A0D15887A5D00765D458CB4EBBA121FDA45D3FFBF25E7ED7A7EDA`.
- Current owner-approved host: `<owner-host>`, <owner-host-hardware>, Windows 11 Home build 26200. The existing interactive account is being used under the previously approved private-test exception. Hypervisor presence is reported, but Sandbox/VM isolation has not been qualified.
- No service or trust-store changes had been made at this point in the observation. The later service repair did not alter package trust or LocalService data.

The service update now reports the `.69` broker and restricted-service readback. Owner's next physical step is to open BHG from Start and complete Hello/FIDO for the synthetic source smoke. A fresh login after a service restart remains pending; do not use private data before same-user denial, recovery, and deletion are verified.

## Other lanes and build boundary

- **A - PayPal:** all six execution gates remain closed. Static review found no normal dispatch route; the internal dispatch currentness check is stronger than the other five summary-only gates. F21 Disputes and Referenced Payouts evidence now separates synthetic paths from unverified real scopes/readback. No OAuth or provider call occurred. See [F06 dispatch review](../paypal/2026-11-10-f06-dispatch-amendment-static-review-1c4e377a.md), [Disputes map](../paypal/2026-11-10-f21-disputes-operation-decision-map.md), and [Referenced Payouts map](../paypal/2026-11-10-f21-referenced-payouts-read-contract.md).
- **B - local model and Gmail:** the proposal panel binds source ID/digest/text, model name/digest, purpose, loopback destination, and an untrusted citation. The source fix now blocks model-grant use and revocation after an ambiguous proposal response until exact grant-state refresh succeeds. No inference occurred. The model remains NOT QUALIFIED (29/51 historical cases, seven unexpected candidates). Gmail remains gated by `RealDataImportAllowed=false`; no OAuth or mailbox was used. See [Workbench](../../../apps/commitments/src/Workbench.tsx:6720).
- **C - Continuity and judge setup:** both source apps now have shared workbench navigation and the same BHG mark, action icons, and offline font tokens. Embedded bundles still contain the older app code and ten legacy PNG copies; artwork rights/redistribution are unconfirmed. Fresh-machine rehearsal remains NOT RUN and Kiro-use evidence NOT CAPTURED.
- Current C: free space is 67.18 GiB. The same six guarded PowerShell processes from the earlier capacity receipt are still live, reserving 18 GiB. A 4 GiB combined job would project to about 45.18 GiB, below the 50 GiB floor; no test, build, or package has run on the changed delivery source. No reservation or process was changed.
- No real private data, paid AI, Gmail OAuth, provider credential, external write, invoice send, payment record, or production money was used.
