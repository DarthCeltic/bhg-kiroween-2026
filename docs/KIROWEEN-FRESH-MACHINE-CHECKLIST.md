# Private fresh-machine judge checklist

Status: instructions only. No fresh-machine, clean-VM, installed-package, Kiro-use, or private judge rehearsal is claimed by this document. The steps below are for an owner-approved private source rehearsal after the source candidate is frozen. For the distinct installed-app journey, use the [f2e0 private installed-app rehearsal card](evidence/contest/2026-11-10-c-installed-judge-rehearsal-f2e0cd93.md); it preserves the same NOT RUN / NOT CAPTURED status and lists the package, install, Hello/FIDO, service-restart, and second-tester owner gates.

## Current evidence and blockers

- The earlier 198 dirty generated-static rows belong to a separate preserved C worktree; they are not part of delivery base 6f52ccccdac2a353a466151f6dec990bd37599a6. In 6f52, each of the five seasonal PNG sources matches its embedded copy in both app bundles (10/10 SHA-256 matches). This is byte-identity evidence only, not rights clearance. The proposed five-SVG replacement branch is separate and not integrated or built. Keep the older dirty output rows untouched and do not treat them as this candidate.
- The recorded host inventory on 2026-11-09 identified the machine as an <owner-host-hardware>. Windows reported `HypervisorPresent=true` but firmware virtualization and second-level address translation were unavailable; `Get-VM` was not available. This does not establish a clean VM. Owner must provide or approve a separate disposable Windows 11 machine/VM before anyone calls a rehearsal fresh-machine.
- No installed package is bound to the C source SHA for this journey. Signer/install path, real Windows Hello/FIDO owner ceremony, and same-user denial remain owner-gated. Do not install or change system trust policy from this checklist.
- Genuine Kiro use evidence for builder C remains pending. A workspace-storage marker or Codex edit is not Kiro evidence. A qualified record needs a visible Kiro window rooted in the C worktree, a real retained Kiro edit/action, before/after diff, and resulting source SHA. Do not claim Kiro use without that evidence.
- Continuity has not completed a live source-to-restart journey through a qualified installed core. With no local core at `127.0.0.1:8787`, the first protected item read returns HTTP 502. With the current unqualified owner boundary, `GET /api/v1/continuity/items` returns HTTP 409: `sensitive owner actions are unavailable until same-user process isolation and OS-backed user verification are qualified`. Stop at either response. Do not bypass the protected route or write directly to storage.

## Free prerequisites for the source-only rehearsal

- An owner-approved, disposable Windows 11 x64 machine or VM with an interactive desktop. A standard local account is sufficient for the source-only UI preview; do not record the account name. Installed-auth acceptance is a separate owner-gated exercise.
- Git, Node.js 22.12 or newer with npm, and Chrome or Edge. These are enough for the two source UI journeys and focused Node tests.
- Go 1.26 or newer only if the owner separately authorizes a local core/API check. Neither source UI journey needs a provider account, Owner's mailbox, Google/PayPal credentials, a real identity/device/recipient, a model, paid AI, or an external service.
- A private T: NTFS build root outside the checkout and at least 50 GiB free on C:. If the root is missing, initialize it on the machine; do not commit its local path.

## Fresh private checkout and storage preflight

Use the exact full source SHA approved by the owner/root through a private remote. Do not use a public clone or guess a SHA. Record the checked-out source SHA before any run.

```powershell
$judgeRemote = Read-Host 'Owner-approved private Git remote'
$judgeSourceSha = Read-Host 'Full reviewed source SHA'
$judgeCheckout = Read-Host 'New disposable checkout path'
git clone --no-checkout $judgeRemote $judgeCheckout
git -C $judgeCheckout fetch origin $judgeSourceSha
git -C $judgeCheckout checkout --detach $judgeSourceSha
$actualSourceSha = (git -C $judgeCheckout rev-parse HEAD).Trim()
if ($actualSourceSha -ne $judgeSourceSha) { throw "Expected $judgeSourceSha; checked out $actualSourceSha" }
Set-Location $judgeCheckout
```

If the checkout lacks `scripts/setup-bhg-build.ps1` or `scripts/bhg-build.ps1`, stop and have root provide the reviewed source. Initialize the machine-local build root, then dry-run every named job. Do not start a job if the guard rejects capacity or projects less than 50 GiB free on C:.

```powershell
$bhgJudgeBuildRoot = Read-Host 'Private T: NTFS build directory outside this checkout'
.\scripts\setup-bhg-build.ps1 -BuildRoot $bhgJudgeBuildRoot -MinCFreeGiB 50 -ReclaimBelowCFreeGiB 65
.\scripts\bhg-build.ps1 -DryRun -JobName judge-npm-install -ExpectedCUseGiB 4
.\scripts\bhg-build.ps1 -JobName judge-npm-install -ExpectedCUseGiB 4 `
  -CommandPath npm.cmd -CommandArguments @('ci')
```

Run one preview server at a time and stop it with Ctrl+C before starting another. Keep each job's guarded log and projected/lowest C: free-space observation private.

## Journey A: Commitments Documents & Watch

Start from the repository root under a named guarded job after its dry-run:

```powershell
.\scripts\bhg-build.ps1 -DryRun -JobName judge-commitments-preview -ExpectedCUseGiB 1
.\scripts\bhg-build.ps1 -JobName judge-commitments-preview -ExpectedCUseGiB 1 `
  -CommandPath npm.cmd -CommandArguments @('run','dev:commitments')
```

Open `http://127.0.0.1:5173/?view=workbench&mode=synthetic-preview`. Use **Documents & Watch** to inspect the two fabricated passages and the local `$17 -> $19` change. Confirm that only the dependent example is marked stale. The copy is page-memory preview only: no BHG source event, provider, model, MCP, agent, external approval, or PayPal call. Use the page reset/reload control to clear the demonstration.

The reproducible focused state test is `apps/commitments/src/SyntheticPaperlessPreview.test.mjs`; it is component/state evidence, not connector, browser, or external-action qualification. Run only as a separately named guarded job after a dry-run.

## Journey B: Continuity F14 note and citation

Start from the repository root under a named guarded job after its dry-run:

```powershell
.\scripts\bhg-build.ps1 -DryRun -JobName judge-continuity-preview -ExpectedCUseGiB 1
.\scripts\bhg-build.ps1 -JobName judge-continuity-preview -ExpectedCUseGiB 1 `
  -CommandPath npm.cmd -CommandArguments @('run','dev:continuity')
```

Open `http://127.0.0.1:5174/?view=workbench`. Inspect the fabricated passage and citation, review/save a note, correct exact wording, inspect version history, choose a local share preview, and forget the exact item only if the route is authorized. On the current unqualified core, item access stops at the HTTP 409 described above; do not continue by bypassing it.

The source UI success sequence is covered by a focused test with an explicitly synthetic mocked transport at `apps/continuity/src/continuity-workbench-ui.test.mjs`. It covers citation, save/readback, correction/history, simulated service-start/readback disclosure, selected local preview, and forget/absence in the test transport. It does not prove live owner authorization, a real Go service restart, durable storage, secure erasure, or actual export delivery.

## Record only observed results

For each attempt, record the full reviewed SHA, machine class, named guard jobs/logs, T: output path, lowest C: free GiB, exact URL, HTTP status/error, and whether evidence was source-rendered, mocked, or live. Mark unperformed items `Not run`; do not infer passes from this checklist.

```text
Reviewed source SHA:
Machine class (approved disposable Win11 machine/VM):
Fresh-machine evidence actually observed:
Guard job names/logs and lowest C: free GiB:
Commitments source URL/result and evidence class:
Continuity source URL/result and exact first HTTP failure:
Installed package SHA and source manifest (owner-gated):
Signer/install path approved (owner-gated):
Fresh Hello/FIDO login and same-user denial (owner-gated):
Durable core restart readback (owner-gated):
Kiro session/action, before/after diff, resulting source SHA:
Remaining owner gates:
```

## What remains blocked

- A fresh Windows machine/VM and physical installed-auth rehearsal have not been supplied or run.
- Owner signer, package installation route, and real Hello/FIDO ceremony are not approved or qualified here.
- Current Continuity protected access fails closed with 409 when the core is running unqualified; absent core yields 502. The successful test path is mocked.
- The older separate C worktree still has 198 dirty generated-static rows with a different asset state; those files remain unreviewed and must not be served or packaged. Base 6f52 has PNG source-to-bundle byte matches, but no new package or capture is bound to this review and public rights remain unresolved. The SVG alternatives are in a separate private branch, not in 6f52.
- Package notice staging, matching .NET runtime notices, nested Go license applicability, public artwork/brand rights, contest eligibility, and public-release approval remain separate open gates. No public action is authorized by this checklist.
