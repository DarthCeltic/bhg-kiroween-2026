# Private judge packet: Commitments and Continuity

Status: internal storyboard and evidence index only. Not an official Devpost draft, public release, eligibility decision, package approval, or report of a successful live end-to-end demo. Base C source SHA before this document: `6edffd705e72b9fae43fffd3b5f6b4c2820c0da4`.

## Short positioning draft

**Working title:** BHG: Review the source, understand the change

**One-line summary:** A private prototype with two synthetic journeys for reviewing an exact document change and testing a citation-based note revision with visible boundaries.

**Problem:** People need to see what a source passage says and which decisions depend on it before treating a changed draft as approved.

**Solution shown here:** Commitments previews a fabricated $17-to-$19 policy change and marks only the dependent approval example stale. Continuity is a distinct reviewer UI for a cited note, wording correction, history, local share preview, and forget. Its successful journey is covered by a synthetic mocked transport; the current live product route is blocked by the owner-verification boundary.

These paragraphs are draft copy for private review. Do not present the two source previews as an installed or fully authenticated application.

## 90-second storyboard, with the current boundary visible

### 0:00-0:08 - Set expectations

Show the private source preview and say the fixtures are fabricated. This is a local review demonstration; no provider account, model, payment, email send, or real business record is involved.

### 0:08-0:45 - Commitments Documents & Watch

1. Open the source app at `http://127.0.0.1:5173/?view=workbench&mode=synthetic-preview`.
2. Open **Documents & Watch**, then the synthetic document. Inspect the exact V1 passage showing `$17 per hour`.
3. Review the V2 passage showing `$19 per hour` and compare the change.
4. Show that the V1-dependent approval example is stale while the unrelated synthetic mileage example remains current.
5. Point out that this preview is page-memory only. Reset/reload it; do not suggest that this creates a durable BHG source record or provider action.

This is the only full source-preview storyboard currently available without the protected Continuity core. It has not been browser-rehearsed again on base SHA `6edffd70` in this task.

### 0:45-1:05 - Continuity boundary

1. Open `http://127.0.0.1:5174/?view=workbench`.
2. If the shared core is absent, the first protected request is `GET /api/v1/continuity/items` and returns HTTP 502 (`ECONNREFUSED 127.0.0.1:8787`). If an unqualified core is running, it returns HTTP 409 with `sensitive owner actions are unavailable until same-user process isolation and OS-backed user verification are qualified`.
3. Stop at that response and state that owner-protected Continuity actions did not run. Do not show a synthetic test as if it were this browser session.

### 1:05-1:30 - Identify the separate synthetic evidence

Show the Continuity UI test file and its documented prior run record. Explain that the mocked test covers citation review, save/readback, correction/history, simulated process-start disclosure, selected local preview, and forget/absence. It is UI behavior evidence only; it does not prove a live core save, real service restart, durable storage, secure erasure, or a sent export.

A success-story video for the Continuity product journey is blocked. The live owner boundary must be qualified and the same item must be observed after an actual Go service restart before this storyboard can claim that journey worked.

## Exact private setup and URLs

Read [the private judge quickstart](../../KIROWEEN-PRIVATE-JUDGE-QUICKSTART.md) and [the fresh-machine checklist](../../KIROWEEN-FRESH-MACHINE-CHECKLIST.md) before a private rehearsal. Continuity-specific evidence and owner gates are in [the Continuity judge setup](../../CONTINUITY-JUDGE-SETUP.md); current source/art and package limits are in [the private rights and notice map](../rights/2026-11-09-private-rights-and-notice-map.md).

From an owner-approved private checkout at one full, recorded SHA, prepare the T: build root and keep at least 50 GiB free on C:. Run each job through `scripts/bhg-build.ps1`, dry-run first, and stop preview servers with Ctrl+C before opening the next app. Do not use the stale generated static outputs.

| Journey | Guarded source command | Local URL |
|---|---|---|
| Commitments Documents & Watch | `npm run dev:commitments` | `http://127.0.0.1:5173/?view=workbench&mode=synthetic-preview` |
| Continuity F14 | `npm run dev:continuity` | `http://127.0.0.1:5174/?view=workbench` |

For the current protected API boundary, the Continuity UI proxies to `127.0.0.1:8787`. The source-only success test commands, each run as a separate named guarded job after a dry-run, are:

```powershell
.\scripts\bhg-build.ps1 -DryRun -JobName private-commitments-paperless-test -ExpectedCUseGiB 2
.\scripts\bhg-build.ps1 -JobName private-commitments-paperless-test -ExpectedCUseGiB 2 `
  -CommandPath node.exe -CommandArguments @('--experimental-strip-types','--test','apps/commitments/src/SyntheticPaperlessPreview.test.mjs')

.\scripts\bhg-build.ps1 -DryRun -JobName private-continuity-workbench-test -ExpectedCUseGiB 2
.\scripts\bhg-build.ps1 -JobName private-continuity-workbench-test -ExpectedCUseGiB 2 `
  -CommandPath node.exe -CommandArguments @('--experimental-strip-types','--test','apps/continuity/src/continuity-workbench-ui.test.mjs')
```

These are rerun instructions, not test results on base SHA `6edffd70`. This task ran no tests, build, package, or browser rehearsal.

## Private shot list and recording gate

- Planned Commitments source captures: the exact V1 passage; the V1/V2 `$17 -> $19` comparison; the dependent-approval stale state beside the unchanged unrelated example. Capture only from a reviewed source SHA and label the preview as page-memory synthetic. No current-SHA screenshot was captured here.
- Planned Continuity capture before owner qualification: the live 409 boundary (or 502 if the core is absent) with the no-action explanation. Do not use screenshots from the mocked test transport as a live success image. Existing private Continuity screenshots are from `dedad696`, not this packet baseline.
- A successful Continuity demo recording is blocked until a qualified installed core can save the cited synthetic item, correct it, expose history, survive an actual service restart/readback, offer the selected local preview, and forget the exact item. Keep any fault injection labeled separately.
- No public video, new screenshots, or package capture was made for this packet.

## Evidence pointers and evidence class

- `apps/commitments/src/SyntheticPaperlessPreview.test.mjs` - deterministic component/state test for the local V1/V2 synthetic preview; not source persistence, connector, external approval, or provider action evidence.
- `apps/continuity/src/continuity-workbench-ui.test.mjs` - synthetic mocked UI path; not a live authenticated session or durable core evidence.
- `docs/CONTINUITY-JUDGE-SETUP.md` - prior API, mounted UI, typecheck/build, host blocker, Kiro gap, and screenshot records. Its successful tests and screenshots are tied to earlier SHAs, including `fc4544bf` and `dedad696`; do not attribute them to this base SHA without rerunning.
- Prior private UI test log: `<private-build-root>\builder-c-continuity-share-preview-ui-final-20261109-fc4544bf\guarded-test.log` (2/2 on that earlier worktree SHA only).
- Prior private Continuity source screenshots: `<private-build-root>\evidence\continuity-source-20261109-dedad696\continuity-workbench-source.png` and `continuity-seasonal-core-source.png`; these are source renders from `dedad696`, not current bundle or package screenshots.
- `docs/evidence/contest/2026-11-01-kiroween-eligibility-preflight.md` - dated local preflight. Its eligibility/rule assessment is not revalidated live by this task.
- `docs/evidence/rights/2026-11-09-private-rights-and-notice-map.md` - source art hashes, stale bundle hashes, local notice sources, and unresolved public clearance.
- No Commitments screenshot, Continuity interactive clickthrough, current-package screenshot, fresh-machine run, or current-SHA test result was created or verified here.

## AI, Kiro, and current feature claims

**AI in these two journeys:** none. The demo fixtures are synthetic and deterministic. The source-preview and mocked-transport paths do not call a paid AI service or model.

**Kiro in the build:** pending evidence. The current C documentation records no attributable Kiro edit/model/tool action tied to this worktree and a resulting SHA. Do not claim Kiro use until a visible Kiro session is verified against this worktree and a retained action record is tied to a before/after diff and commit.

### Claims safe for this private draft

- The Commitments source preview compares fabricated `$17` and `$19` passages and marks a dependent approval example stale in page memory.
- The Continuity source UI and its synthetic test are distinct from Commitments.
- The Continuity mocked UI test covers citation, note correction/history, simulated-start disclosure, local share preview, and exact-item forget behavior within its test transport.
- The current live Continuity route fails closed at the owner boundary; an absent core instead produces a proxy 502.

### Claims to withhold

- A reviewer can sign in to the current Continuity candidate, complete real Windows Hello/FIDO, or pass same-user denial.
- Continuity has proven real Go service restart recovery, durable owner storage, or secure erasure.
- A real Gmail message, real business record, provider write, invoice send, payment record, or external share is used by either journey.
- The current generated bundles or a Windows package contain cleared seasonal art or a complete third-party notice bundle.
- Kiro was used for the C implementation, the project is eligible, or any source/assets are cleared for public release.

## Owner decisions and remaining gates

| Gate | Current status | Owner/next action |
|---|---|---|
| Live Continuity core | First absent-core request returns 502; with an unqualified core the protected GET returns 409. | Root: start the shared core on the reviewed candidate and rerender the same route. If it returns 409, stop at the owner boundary. |
| Real login and storage | No qualified installed package/readback tied to this C SHA. | Owner: approve signer/install route and an isolated machine; perform real Hello/FIDO and same-user denial. Owner/root: verify the same cited item after a real service restart before claiming recovery. |
| Fresh-machine rehearsal | Not performed. The recorded developer host did not establish a clean VM. | Owner: supply/approve a separate disposable Windows 11 machine/VM. |
| Eligibility | The local preflight is dated 2026-11-01 and identifies uncertainty about pre-period planning. | Owner: confirm project eligibility and registration from current official event requirements before any public action. |
| Rights and notices | Current source art is authored; both dirty app bundles still contain former ImageGen bytes; package notice staging is incomplete. | Owner/root: approve brand/contest rights; regenerate under guard, hash-review bundles, and verify notice files in the actual package. |
| Genuine Kiro evidence | Pending and not attributable to this C worktree. | Owner: capture a real edit/action in a verified visible Kiro C-worktree session with before/after diff and resulting SHA. |
| Public materials | No public repo, demo URL, or video is ready or authorized. | Owner: decide whether to clear and publish after the gates above; no public action was taken. |

## Draft placeholders and readiness

- Public repository URL: `Not available; publication is not authorized.`
- Public demo URL: `Not available; no hosted demo exists.`
- Demo video URL: `Not recorded; successful Continuity live journey is blocked.`
- Current readiness: private storyboard prepared; not a final Devpost form draft or publishable submission.

The Devpost `prepare-submission` workflow requires a local `.devpost-hackathon-state.json`; that file is absent from this C worktree. This packet therefore remains a private judge-storyboard document, and no Devpost state, registration, public repository, or submission action was created.
