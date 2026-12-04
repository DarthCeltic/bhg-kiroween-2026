# C lane Kiro, rights, and judge review

Status: private, documentation-only review. The inspected source base is 6f52ccccdac2a353a466151f6dec990bd37599a6; this document is not evidence of a public release, package, fresh-machine run, Kiro action, or service restart.

## Kiro evidence

No retained evidence currently ties a visible Kiro session to the C worktree and the Continuity edits. Kiro executable/process presence and an old workspace-storage/AgentRegistry marker do not show a Kiro edit or tool action. The prior Computer Use bridge attempt failed with “Computer Use native pipe is unavailable: failed to connect native pipe: The system cannot find the file specified. (os error 2)”. No Kiro window was inspected, no Kiro action was taken, and no screenshot or attributable event record exists. A targeted search did not find retained Kiro session entries bound to the relevant commits/files.

The relevant code/spec history is spread across separate isolated branches:

| Commit | Change | Relevance and limit |
|---|---|---|
| b5d1cf3401f1da79d9cf25eac098991d0d47f479 | Root synthetic Continuity backend slice; edits .kiro/specs/p0-local-workbench/{design,requirements,tasks}.md, .kiro/specs/protected-local-storage/{design,requirements,tasks}.md, .kiro/steering/product.md, and Go storage/API/runtime code. | Spec and code provenance only. It does not prove Kiro authored the edits or that tests passed. |
| c9af19f4dbd1c64330bc9e6b86a50c0a03d81f66 | Binds the fixed sample V1 review state to owner_reviewed. | Follow-up backend contract fix; no Kiro session evidence. |
| 37ae496739b8ce390c72f1b50d57cf4c312f2be9 | C fixed synthetic protected-note UI and fixture changes. | UI branch; no .kiro files changed in this commit. |

Commit b5d1cf34 changed .kiro/specs/p0-local-workbench/design.md, .kiro/specs/p0-local-workbench/requirements.md, .kiro/specs/p0-local-workbench/tasks.md, .kiro/specs/protected-local-storage/design.md, .kiro/specs/protected-local-storage/requirements.md, .kiro/specs/protected-local-storage/tasks.md, .kiro/steering/product.md, cmd/bhg/runtime.go, docs/BACKLOG.md, internal/experience/api/continuity_repository_config.go, internal/storage/privatepersonal/continuity_passport_sqlcipher_windows_test.go, internal/storage/privatepersonal/store.go, and internal/storage/privatepersonal/synthetic_continuity_demo.go. Commit c9af19f4 changed internal/storage/privatepersonal/continuity_passport_sqlcipher_windows_test.go and internal/storage/privatepersonal/synthetic_continuity_demo.go. Commit 37ae4967 changed apps/continuity/src/ContinuitySyntheticPreview.tsx, apps/continuity/src/ContinuityWorkbench.tsx, apps/continuity/src/continuity-synthetic-source.ts, and apps/continuity/src/continuity-workbench-ui.test.mjs. These exact paths identify source provenance, not the editor or model that produced it.

The active .kiro product and protected-storage text still distinguishes synthetic-only execution data from real Continuity personal data, which remains blocked pending protected storage. The task checkboxes for installed service restart, fresh owner login, same-user denial, and deletion remain open. The new backend demo is explicitly fixed synthetic data and unqualified; it does not authorize real imports. These branches are not integrated together at 6f52. No tests/builds were run for this documentation review.

A future genuine Kiro evidence record must be captured from the actual Kiro window rooted at the exact C worktree. Retain the workspace path and source SHA, Kiro-visible edit/action, before/after diff, resulting commit SHA, and any actual test output separately. Do not label Codex edits, workspace markers, planned tests, or mock transport as Kiro use or acceptance.

## Seasonal art and provenance

At delivery base 6f52, apps/shared/SeasonalExperience.tsx imports five PNGs from assets/brand/seasons. SHA-256 was checked for each source and the corresponding embedded PNG in both internal/experience/ui/static/commitments/assets and internal/experience/ui/static/continuity/assets; all ten embedded copies equal their source:

| PNG | Source and embedded SHA-256 |
|---|---|
| bhg-classic.png | 0D87A114F8A0280F7FEF97BD2CB4197913F3D2ECB1A619AE21C313C3C152D2BC |
| bhg-halloween-mist.png | 4423BFC9B5556796A3B17F8A38E7051624E9DC05C5BD77AC680A2940CF77C67D |
| bhg-veterans-bolt.png | DDA0F22BCA4D31FF3C4070B186A5D113B4193CBC92674AAD18E767594D859724 |
| bhg-thanksgiving-autumn.png | 34A049AB3C55C33CAEE4A621B4ECB00604D9F21C78E583FC7C9CE3003920ADE9 |
| bhg-christmas-evergreen.png | BBED6E95E7F53F9F497D160AF5FBA29416DD59A82EBBCE8E07AF7EDFEBE72ECA |

THIRD_PARTY.md describes these PNGs as direct geometric output from the retained generate-bhg-seasonal-art.ps1 script. The old assets/brand/README.md instead claimed an OpenArt archive and owner-supplied source folder existed. Both archive and ignored folder were absent in this worktree; that does not establish whether an archive existed historically. The corrected README now records this gap. Hash matches cannot settle human authorship, brand approval, or redistribution terms.

Five proposed SVG alternatives exist only in separate private C source-swap commit bb0de07218bc4137dc31e8bc4b06589f4b81bd4b. SHA-256 values are recorded in the appended private-review section of THIRD_PARTY.md. A source scan found no raster, font, or external-image resources. The SVGs are not in 6f52, are not included in its bundles, and were not built or package-tested. Treat them as candidate project artwork pending owner review, not as cleared replacements. No final package was available for inspection.

## Notice and release status

The current THIRD_PARTY.md inventory says 29 pinned Go module root license texts were available in cache but still need staging; nested notice applicability remains unresolved. The npm lock's 68 of 70 non-workspace packages declare license metadata; this does not provide complete notice texts. WebView2 and selected .NET runtime notices also need package staging. No package-notice closure or public release clearance is established by this review.

Keep old source art, bundles, and captures private while the owner resolves prior-work, artwork, brand, and contest eligibility. Do not publish or submit.

## Two-app private judge rehearsal card

This is a plan, not a run. No fresh machine, second tester, installed package, or clean-VM rehearsal was observed. Use only an owner-approved private checkout and record its full reviewed SHA. The pre-existing source runbook has exact setup commands and guarded-job examples; maintain the 50 GiB C: floor and stop if the shared guard rejects a named job.

1. Start Commitments at http://127.0.0.1:5173/?view=workbench&mode=synthetic-preview. In Documents & Watch, inspect the fixed fabricated $17 passage, accept its exact review checkbox, inspect the $19 correction, and confirm only the dependent approval example is stale. This is page-memory preview only; reload/reset clears it.
2. Start Continuity at http://127.0.0.1:5174/?view=workbench, with the shared core expected at http://127.0.0.1:8787. The first protected call is GET /api/v1/continuity/items. If the core is absent, record HTTP 502 and stop. If it is the unqualified core, record HTTP 409 and the exact owner-boundary error, and stop. Do not use browser storage as service recovery.
3. Root's separate UI and backend commits must first be reviewed together into a single candidate, with the fixed fixture/API contract and RealDataImportAllowed=false preserved. Only then can an authorized owner run the synthetic save, readback, V2 correction/history, selected local share preview, exact-version forget, service restart, and fresh-login readback. Record browser reload separately from actual service restart; an empty list is not secure-erasure proof.

No mailbox, Google/PayPal credential, real identity, paid AI, or provider write is needed for either synthetic judge journey. Do not make judges depend on Owner's credentials. The first live blocker remains the protected Continuity 409; the next action is for root to provide one combined, reviewed candidate with a qualified owner-authenticated core path. Separate owner decisions still cover actual Hello/FIDO, package signer/install, second-machine availability, and rights/eligibility/public release.

### Result template

    Reviewed source SHA:
    Machine / second tester:
    Fresh checkout verified:
    Commitments URL and observed action/result:
    Continuity URL and first exact request/status:
    Continuity evidence class (browser / mock / live core):
    Browser reload observed:
    Go service restart observed:
    Fresh-login readback observed:
    Forget result and limitation:
    Guard job names, logs, lowest C: free GiB:
    Kiro use evidence (or Not captured):
    Rights/package/public gates:
    Owner follow-up:

## Actual Kiro window check on November 10

This was a read-only observation of the already-open Windows Kiro window. The only returned Kiro window was titled `2026-11-09-owner-decision-card.md - BHG - Kiro`. Its Explorer root showed `<local-dev-root>\BHG`, not the C worktree `<private-build-root>\worktrees\builder-c-judge-refresh-44516afc-20261110`. The active document tab was from the separate `<local-dev-root>\BHG-integration-20261107` checkout. The visible assistant panel identified itself as OpenAI Codex; it was not a Kiro agent conversation or retained Kiro edit action. The Kiro status meter showed `Kiro Free 0.17 / 50`, updated two days earlier, which is not attributable to this C change.

No spec, steering, hook, MCP, or code action by Kiro was observed or retained. No Kiro input was sent, no workspace was switched, no trust setting changed, and no file was changed by Kiro. This confirms the capture blocker; it is not Kiro usage evidence. The prior provenance list still shows that the Continuity implementation and its spec changes have commits, but does not establish which editor or model authored them.

### Next owner action

Owner must open a separate Kiro window rooted at the exact C worktree above, without reusing or modifying the current main/integration window. If Kiro presents a trust or permission prompt, stop and let Owner handle it. For a qualifying record, capture the starting branch and full SHA, a visible Kiro spec/steering/hook/MCP action tied to a concrete implementation edit or defect caught, the before/after diff, and the resulting SHA. Preserve the actual Kiro session/action record separately from the source diff. Until those linked artifacts exist, Kiro use remains **NOT CAPTURED**.
