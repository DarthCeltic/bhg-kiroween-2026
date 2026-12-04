# Private Continuity judge setup

For the latest installed owner-screen state, F14 mock-test result, and exact evidence limits, see the [C Continuity and owner-session judge checkpoint](evidence/contest/2026-11-10-c-continuity-owner-session-judge-checkpoint-9235d2ee.md). The `.69` and `83614c3` details below are historical snapshots; ask root for the current approved package/source identity before a rehearsal.

For the two-app source-only judge recipe (Commitments Documents & Watch and this Continuity F14 flow), see [Kiroween private judge quickstart](KIROWEEN-PRIVATE-JUDGE-QUICKSTART.md).

## Historical delivery and judge boundary - 2026-11-10 (.69 checkpoint)

- At that earlier checkpoint, the private delivery source tip was d5e44a277e481339f9a6ed06a6ce66b37950c99c on codex/delivery-synthetic-20261110. It was not tested, packaged, or installed. The route review and artwork audit cited there were static reviews of parent source; the latest C mock test and installed-window observation are linked above. This checkpoint is historical, not the current delivery identity.
- At that checkpoint, the elevated .69 repair readback confirmed service binding only. An ordinary activation exited before a window; the service logged pipe_request and the owner-context probe failed to establish the required process-token access. The later owner-window observation linked above showed no enrolled credential but did not display a source or package hash.
- At that checkpoint, the loopback browser journeys were synthetic: Commitments Documents & Watch was page-memory-only, and Continuity mode=synthetic-preview used browser-profile storage. The normal Continuity workbench calls the protected API and has no storage fallback. Neither preview proved a service-backed save, correction, restart readback, fresh login, or receipt.
- F14 boundary at that checkpoint: the retained 409 belonged to the old 6f52 host; the later .69 repair/startup report did not establish a protected list read. The latest installed-window observation linked above showed no Continuity item or protected GET, so it provides no GET result. A qualified owner session and a hash-bound package/core remain prerequisites for live save or restart evidence.
- F27 status: clean-machine/second-tester rehearsal remains NOT RUN. It requires an exact approved package and runtime identity, an owner-approved signer/install route, and a separate test machine/person. Kiro evidence remains NOT CAPTURED; artwork rights, contest eligibility, notice closure, and public release remain unresolved owner gates.

## Historical protected-route failure-path audit - 2026-11-10

Static source review at C tip `34f47fb937b49137b1a7b6038669b8ba73c7e337` confirms the normal route `/continuity/?view=workbench` uses protected API calls and has no `localStorage` or `sessionStorage` fallback. Browser `localStorage` is limited to the separate `ContinuitySyntheticPreview.tsx` route (`?view=workbench&mode=synthetic-preview`), which is explicitly profile-only.

On a failed protected list read, the workbench clears its in-memory item list and ETag, enters an error state, and blocks the protected sample panel until a fresh list succeeds. The fixed synthetic readback reference therefore disappears after a failed refresh instead of remaining visible as current. The last retained HTTP 409 was on the old 6f52 host; no protected GET on the repaired .69 or the later installed window is recorded. The 502 state was inspected in source only and was not induced in this review.

For writes, HTTP 409/412 is treated as a definitive rejection: the ETag is cleared, the UI refreshes the list with a read only, and it does not resubmit. The notice now allows both owner-access and list/version causes. If a write may have reached the core but its response/readback is unavailable, the UI marks the result unknown, disables further writes, and asks for reload-and-inspect; it does not blindly retry. These are static source findings, not a new runtime or acceptance result. No tests or builds were run for this review.

The following dated build/test notes are historical evidence for their exact source revisions; they are not acceptance evidence for the current integrated candidate or this C source/test branch.

Historical source snapshot (2026-11-09, builder C lane): documentation tip before this judge-kit update was `f1cf5ecf63ab3b8f0f31f4dfedb6c57f71607d22`; Continuity app source files are unchanged from screenshot candidate `dedad696c3d9414487fdb10692f127e036ee215f` except the focused test file. Headless Chrome rendered that source workbench and one authored seasonal SVG route to private T: screenshots. C produced no current static bundle or package. Its 198 dirty generated static-output rows were not changed and are not the judge candidate.

Historical delivery-candidate check: `fd6f2b24face878470d0a1201b408ec97634406c` rebuilt both apps into committed embedded bundles. The guarded loopback check passed exact asset-byte comparisons (167 Commitments assets, 7 Continuity assets), identified `modified=false`, and confirmed provider writes disabled. `GET /api/v1/continuity/items` still returned 409 at the unqualified same-user/owner boundary. The Continuity synthetic preview saves to browser `localStorage`; it does not establish service-owned storage, installed login, or protected restart recovery. No package or fresh-machine rehearsal has been produced for this candidate.

## What the judge can review

Continuity is a distinct app on the shared local BHG core. The current source prepares one visibly fabricated passage with reference hashes and byte offsets, then offers a note or plan draft; it asks the user to review the citation, supports an exact version-bound correction with preserved history, detects a core restart and compares a fresh full-history readback, offers selected local export, and forgets one confirmed exact item with a fresh absence read. Date/topic prompts remain deterministic and owner-reviewed. This flow is local and uses no Gmail, model, recipient, or provider. Focused API and mounted UI evidence is recorded below. The success UI test uses synthetic fetch responses; no browser, installed service, or real authenticated session has been exercised.

The last retained 18983 / 6f52 host run returned HTTP 200 for /continuity/, then HTTP 409 for the owner-protected GET /api/v1/continuity/items, before any item action or write. This is historical. The latest installed-window observation linked above showed no Continuity request or item, so do not describe 409 as the current installed result.

## Focused API evidence

On C worktree `01a9ad99f17f3b206cda78c6f9e5f3e2887c237c` plus the reviewed uncommitted test change, the focused guarded API selection passed: `TestSyntheticContinuityRepositoryAPIReturnsExactOwnerBoundary409WithoutMutation` and `TestSyntheticContinuityRepositoryAPIClosesReopensListsCorrectsAndForgets` (`ok .../internal/experience/api 1.953s`). Job `builder-c-continuity-protected-journey` used the shared guard with Go cache, scratch, and output on T:, projected 63 GiB free on C:, and preserved the 50 GiB floor. The first invocation did not start Go because PowerShell consumed `-run` as a script parameter; the corrected guarded invocation passed.

The 409 case uses the production route registry with the default unqualified handler and proves that list/create are rejected without changing the synthetic repository. The source-linked journey uses that same route registry and a test-only qualified-boundary fixture to cover revision-bound create, close/reopen, exact correction with original passage/provenance history preserved, exact forget, and fresh absence. The fixture simulates the route gate only; it is not evidence of an installed login, Windows Hello/FIDO, or production owner verification. No provider route or real-data path is introduced, and `RealDataImportAllowed` stays false. These are API contract tests, not UI or host acceptance.

## Focused reviewer UI evidence

The focused guarded `@bhg/continuity` `test:workbench` selection passed **2/2** in `0.606s` on the older source content committed as `0e3cd9d4011dd06b7efbf6391248d8cd7e1e79f2`. Job `builder-c-continuity-ui-final` used T: Go/npm cache, temp, and output; projected C: free space was 62.75 GiB against the 50 GiB floor. That historical mock run covered owner 409, citation review, create/read, simulated restart, correction/history, and forget/absence. New tests for hidden stale readbacks, neutral write-409 wording, and no browser-storage fallback were added in `07803b5276cc1f5ece2bcf6abf67904c3d301e60` and have not been run; they are reserved for the next combined suite. Mock transport does not prove OS authentication or service persistence.

The guarded TypeScript/Vite build passed with 33 modules and wrote under `<private-build-root>\outputs\a5357be75bc34fe8a6645aa2056077e6\continuity-vite`; its main JavaScript SHA-256 is `D676E37F5A5957B976615A1DC1955F77438506E2EA6ACBDD8D869DB79BB69045`. C: projected free was 60.76 GiB, above the 50 GiB floor. The first build attempt found an `APOwnerVerificationStatus` / `APIOwnerVerificationStatus` type-name mismatch; the declaration was corrected and the build passed. The first mounted UI test also exposed a presentation bug where the 409's "same-user" wording selected a generic privacy-lock branch. The UI now prioritizes HTTP 409, shows "Protected item access is blocked," includes the exact error, and says the owner-protected list read stopped before any item action. No Vite output was written to the checked-in static directories.

## Fresh Windows source-run checklist

1. Use a clean Windows 11 machine or disposable standard account, a private checkout pinned to the candidate SHA supplied by the owner, Git, Go 1.26 or newer, Node.js 20.19 or newer with npm, and a local browser. Do not clone or publish a public repository for this rehearsal.
2. Before any dependency install or build, check that the machine has the configured BHG private build root. If it is missing, choose an approved private T: NTFS directory outside the checkout and initialize it with the shared 50 GiB C: floor. If T: is unavailable or the guard rejects capacity, stop and resolve the storage setup before starting the job. The path is machine-local and must not be copied into tracked project files:

   ```powershell
   $bhgJudgeBuildRoot = Read-Host 'Private local T: NTFS build directory outside this checkout'
   .\scripts\setup-bhg-build.ps1 -BuildRoot $bhgJudgeBuildRoot -MinCFreeGiB 50 -ReclaimBelowCFreeGiB 65
   ```

3. Install the locked frontend dependencies inside the shared capacity guard. If capacity is insufficient, leave the job queued; do not run npm directly around the guard.

   ```powershell
   powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\bhg-build.ps1 `
     -JobName continuity-judge-dependencies `
     -ExpectedCUseGiB 4 `
     -CommandPath npm.cmd `
     -CommandArguments @('ci')
   ```

4. Start the embedded local app through the integrated guarded entry point:

   ```powershell
   npm.cmd run dev:embedded
   ```

   Keep the terminal running. Open the printed loopback address with `/continuity/` appended. The default port is 8787; the launcher may select another free loopback port.
5. Before any item action, record the first protected list GET against the exact approved candidate and identity. The old 18983 / 6f52 host returned HTTP 409; that result is historical. The latest installed-window observation linked above did not perform or display this GET. If a current GET is 409 or 502, stop; do not bypass verification or retry a possibly accepted write blindly.
6. Once the authorized identity can load the list, click **Use passage for a note**. Confirm that the exact synthetic quote and citation hashes appear, review the source checkbox, and save. Reopen the item, change the time in the wording to a fabricated alternative, confirm the exact version correction, and verify a fresh read shows the new version while preserving the original wording and citation history.
7. Keep the tab open while the owner restarts the core through the approved process. After fresh owner login and protected access return, choose Read again from protected core to request a fresh list. Inspect the exact citation and version history. This is a current-list readback reference, not a signed receipt; do not call it qualified recovery unless the approved persistent candidate and restart test pass.
8. Select only the demo item for a local JSON share preview. Inspect the exact selected wording and reference metadata before optionally downloading to the disposable machine; do not send the file. Open the item, choose **Forget exact item**, confirm its current version, then verify a fresh list no longer contains it. This is current-list absence, not secure erasure.
9. Record the actual retention, recovery, and vault qualification values shown by the core. Process-session-only state is expected to clear on process exit; a persistent database candidate remains unqualified until owner-approved restart and storage tests pass.

## Historical install inventory and latest owner-session evidence

The 2026-11-09 inventory recorded installed DarthCeltic.BHG version 1.0.0.68; a later read-only check reported 1.0.0.69, publisher CN=BHG Private Local Candidate, and a running BHGProtectedState service. Root reported that the .69 service repair/startup succeeded. These are historical package observations and do not identify the package shown in the later owner window. That window did not display a source or package hash; see the linked checkpoint.

The November 9 host inventory identified an <owner-host-hardware>. Windows reported HypervisorPresent=true, while the processor query reported VirtualizationFirmwareEnabled=false, VMMonitorModeExtensions=false, and SecondLevelAddressTranslationExtensions=false. Get-VM was unavailable, so there was no disposable VM inventory or second-tester rehearsal.

Genuine Kiro evidence for builder C remains NOT CAPTURED. The latest retained read-only window check found Kiro Explorer rooted at <local-dev-root>\BHG-integration-20261107, not the C worktree; its visible assistant pane identified itself as OpenAI Codex. A Kiro workspace-registration marker does not establish a C-worktree edit. See the linked owner-session checkpoint.

Keep evidence classes separate: API tests use a test-only authorizer; the older reviewer UI run uses a synthetic mocked fetch transport; the latest C mounted UI test uses makeSyntheticCore() and simulates a process change; the TypeScript/Vite build is a private T: artifact; and root reported .69 repair/startup only. None establishes a real protected GET, SQLCipher reopen, installed owner login, fresh-machine rehearsal, or provider acceptance.

## Current limits and owner gates

- This C source review has no verified installed login, qualified Windows Hello/FIDO owner verification, same-user denial evidence, or service-owned Continuity recovery result. The clean-machine checklist is not proof of those gates.
- No Gmail account, Owner mailbox, PayPal merchant, provider credentials, or paid AI is needed. Local Ollama is optional and is not part of this Continuity journey.
- Genuine Kiro usage evidence is unqualified. Capture it only after confirming the Kiro session is attached to this builder C worktree and records a real edit/model action; do not use the unrelated or unverified Kiro window as proof.
- At C source snapshot 9235d2e, both app entry points use shared SeasonalExperience, inline geometric scene data in apps/shared/seasonal-artwork.ts, and shared BrandIdentity tokens. The checked-in embedded static trees contain the BHG mark/font code, no tracked PNG files, and no references to the five legacy seasonal PNG filenames. This is static source/bundle inspection, not rendered or installed-package parity. Historical PNG and earlier SVG files remain tracked; provenance and public redistribution status are unresolved. Obtain a hash-bound current package before judging its embedded assets.
- The recorded private-test choices are signer `CN=BHG Private Local Candidate`, this ROG host, and Owner's existing sign-in exception. Do not ask for those decisions again or alter machine trust. Automated UAC attempts are stopped; do not retry them. Prepare and hash-bind the package and service first, then ask Owner to be physically present for the exact Hello/FIDO ceremony. A separate fresh-machine judge run remains unqualified.
- A future public judge package must be pinned by SHA-256, rebuilt from reviewed assets, signed, and audited for notices and redistribution rights. Public release, submission, and external distribution remain owner decisions.
