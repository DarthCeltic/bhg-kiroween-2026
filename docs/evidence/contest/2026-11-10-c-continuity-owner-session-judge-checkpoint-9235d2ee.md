# C Continuity and owner-session judge checkpoint

**Evidence class:** private source trace, one guarded mounted-UI test against a mock core, and a read-only observation of the installed BHG window. This does not qualify protected storage, installed recovery, a fresh machine, Kiro use, or public artwork rights.

**C worktree:** `<private-build-root>/worktrees/builder-c-judge-rights-83614c3`, branch `codex/20261110-c-judge-rights-83614c3`, source snapshot before this note `9235d2eeca3d6c29b574bc3f25cd508c5764b8f2`. This is an isolated builder branch, not the delivery candidate. It includes the source copy fix and a C-only Commitments UI build; neither is evidence that the installed package contains those changes.

## Continuity journey in source

The normal Continuity workbench reads `GET /api/v1/continuity/items`; it does not use browser storage. Browser `localStorage` is limited to the separately labeled `ContinuitySyntheticPreview.tsx` browser-profile walkthrough. The protected synthetic mode accepts only the fixed synthetic cited V1 note and one fixed V2 correction while `RealDataImportAllowed=false`.

The current source flow is:

1. Show the exact synthetic passage, source and quote hashes, offsets, and require the exact-passage review checkbox.
2. Save the fixed V1 item with `POST /api/v1/continuity/items` and the current-list `If-Match` ETag, then confirm it with a fresh list read.
3. Open the item, inspect its citation and prior versions, require confirmation of the exact current version, then send the fixed V2 wording to `/api/v1/continuity/items/{id}/correction` with `If-Match` and `expected_version`; confirm with a fresh read.
4. Detect a new core `service_started_at`, clear the old ETag and visible readback, then fetch a fresh protected list. The UI labels a matching result as a readback reference, not a signed receipt.
5. Forget only the exact item/version with `/api/v1/continuity/items/{id}/forget`, `If-Match`, and explicit confirmation; read the list again and show absence. This does not claim secure erase.

No source gap was found in that bounded synthetic journey. The existing mounted test passed with this guarded command:

```powershell
.\scripts\bhg-build.ps1 -JobName c-continuity-f14-node-test -ExpectedCUseGiB 1 `
  -CommandPath node.exe -CommandArguments @('--test','--test-concurrency=1',
    '--test-name-pattern=reviewer can cite a synthetic passage',
    'apps/continuity/src/continuity-workbench-ui.test.mjs')
```

Result: **1 passed, 0 failed**. The test uses `makeSyntheticCore()`; its “restart” is simulated by changing the fake core's `service_started_at` and remounting the UI. It proves the UI/request sequence against the mock only. It is not SQLCipher reopen evidence, a real process restart, an installed service readback, or a fresh login.

## Installed owner-session boundary observed November 10

A read-only view of the open BHG window showed “Connected to the local BHG host. External network requests are blocked.” The owner panel said **credential not enrolled** and **synthetic Passport item not saved**. Its result was: **“Enrollment was canceled or timed out. No credential was saved; start setup again when you are ready.”** The access panel reported same-user isolation `COMPONENT-ONLY`, owner verification `NOT QUALIFIED`, protected storage `SERVICE OWNED SYNTHETIC ONLY UNQUALIFIED`, and provider writes `DISABLED`.

The window did not display a package or source SHA. It did not show a Continuity item, a protected Continuity GET, or save/correct/reopen/forget results. No screenshot artifact was retained from this read-only observation. Do not describe the owner screen as an accepted Hello enrollment or a Continuity journey.

The C source copy fix at `9235d2e` is not present in the observed installed window: it still displays the false “unpackaged build” claim and the ambiguous “Open owner verification steps” link. In the C source, that paragraph now states the unqualified isolation/verification boundary and the link says “Go to Windows Hello setup instructions”; the panel action remains **“Set up Windows Hello or a security key.”** Root must integrate the copy change and rebuild the approved candidate before it can be claimed for the installed package.

## Judge, Kiro, and rights status

- **Fresh-machine/second-tester rehearsal: NOT RUN.** The existing private quickstart contains exact preview URLs and clicks. Those browser previews need no mailbox, provider credentials, or paid AI, but browser-profile storage and page memory do not prove service restart recovery.
- **Service recovery: NOT RUN.** No item is proven to survive service restart and fresh login. The first live owner blocker is the canceled/timed-out enrollment above. Root/Luna need to resolve the owner-verification path and bind the stable installed app/core to the approved source before the synthetic Continuity item can be saved and exercised.
- **Kiro evidence: NOT CAPTURED.** A Kiro process/window was visible, but it was rooted at `<local-dev-root>\BHG-integration-20261107` and its active assistant pane identified itself as Codex. It is not a Kiro action on this C branch. Owner must provide a separate visible Kiro session on the approved C worktree, with an actual edit/action, before/after diff, and resulting SHA; do not change workspace trust to create that evidence.
- **Artwork/rights:** source and checked-in app bundles use the repository's inline geometric SVG scenes and the shared BHG identity. The five historical PNG sources and earlier SVG candidates remain preserved and unresolved. There is no independent originality, mark/brand, redistribution, contest, or current-package clearance. No visual proof of the Continuity journey or seasonal scenes was retained.
- **Public actions:** no publication or submission is authorized by this note. Owner retains artwork, eligibility, and public-release decisions.
