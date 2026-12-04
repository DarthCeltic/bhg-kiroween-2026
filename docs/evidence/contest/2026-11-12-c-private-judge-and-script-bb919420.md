# Private C judge, rights, and short-film handback

**PRIVATE / NOT A RELEASE PACKAGE.** This handback is based on frozen integration reference `bb9194207b4f80276e3665602ac18a0055aa79c5`. C is preparing documentation in a separate worktree; nothing in this file changes product code or qualifies that candidate. Do not publish, submit, upload, or use an owner credential.

## Current build and acceptance boundary

| Evidence | Exact identity | Result and limit |
|---|---|---|
| Product code used by the guarded frontend build | `c486c60fbb8b8a80f9c7ecb8ef98522f1f890009` | Guarded `npm ci` and both Commitments and Continuity `npm run build` commands passed; 29 packages installed, 0 reported vulnerabilities. Vite warnings for the 770 KB main chunk and the PayPal invoice panel's static-plus-dynamic import were nonfatal. |
| Refreshed embedded UI bundle commit | `2103ffbec52bf8d9199a997c58a6e71d83553559` | Commitments entry SHA-256 `2C1B2FD3AE84BB3B02A9897118B0AA29CDB65EF83FBE5154FEF5115D4BC60456`; Continuity entry SHA-256 `A3D836D5011EC48BB1ABDBCB3AB56805CA9D352DA4C73FC8FD351915BF6432F8`. This proves files were generated and committed; it does not prove rendered appearance or package inclusion. |
| Combined runner source hardening | `7165e8ed15a4114fc5bf8f08b67c3d918347e4d9` | The latest `28ab` run summary records cleared PayPal, OpenAI, Anthropic, NEBIUS, AWS, and Scroll Research variables. This is run-environment evidence only. |
| Historical combined suite | `1b67cd13c15d88c4a259d87d02239eb7c4b4a817` | Retained 2026-11-10 run completed all 20 expected stages with exit code 0, clean start/end, 0 provider calls and 0 provider writes. Commitments UI reported 1,560/1,560; Continuity Workbench reported 3/3. Summary SHA-256 `A98F7A2B10E8C2CB2758684CB791FEC85E45984225A3177E1843F3EC9E4EF97D`; transcript SHA-256 `6E957966053A54D5C199B427F0429722BA1BEBF9D7F572870D5F4EB93B1C2070`. This historical source predates `c486`/`2103` and does not test `bb919` or this documentation commit. `package_authorized=true` is runner metadata, not evidence that a package was built. |
| Combined suite on frozen candidate | `bb9194207b4f80276e3665602ac18a0055aa79c5` | Run `<private-build-root>/outputs/7a7952c30b4049fa8d57096aabbae537`; all 20 stages emitted, 13 returned nonzero, `package_authorized=false`, clean start/end, 0 provider calls/writes. Summary SHA-256 `8F7AE37E345AC56F10A106C003A6A3F4367D076FF50ECA95A0DBF0692F9A2C71`; transcript SHA-256 `43593780568CB638CD36A02F548E9D039675806FA772AB2A32DE757408A13AA2`. It failed and is not a package authorization. |
| Combined-suite failure detail | `bb919420...` | Nine Go/platform/API stages were nonzero. The first compile failure is the test-only import cycle from `internal/platform/windowsisolation/pipe_windows_test.go` through API → execution → credentialstore → windowsisolation, plus API type-assertion/unused-import errors. Commitments mounted UI had 6 failures / 1,560 passes; Continuity Workbench had 3 failures / 0 passes, including the three copy assertions repaired in C commit `e6d65616ec12712e15aae7c68f953813f3cc987b`. The embedded UI build and Python text-unit stage were also marked nonzero by PowerShell 5 native-stderr handling (Vite reporter output and Python progress); these are wrapper statuses, not demonstrated assertion failures. |
| Superseded repair candidate | `0e543eb3448c5c22ce5ed46b03384467aaaf2e6f` | No separate result is recorded for this SHA. The later `28ab` run below has its own candidate identity and results. |
| Latest combined suite | `28ab71d553cae774bcc83b2b0b18023354eff5f4` | Run `<private-build-root>/outputs/3450be62bef4484e87833fd53eba6622`; all 20 stages emitted, 6 returned nonzero (`go-all-packages`, `synthetic-source-and-unknown-recovery`, `synthetic-amendment-invalidation`, `synthetic-webauthn-approval`, `go-vet`, `commitments-ui-tests`), `package_authorized=false`, clean start/end, 0 provider calls/writes. All four Continuity stages exited 0; the Continuity Workbench test reported 3/3. Summary SHA-256 `C1F6192D7016AA4FA9B4EB6B4B8A5F5D778CA13A1A89CA79AFBE542CB43E4B9B`; transcript SHA-256 `D5710F751509B0BDB8208B60DAA5FE36ADC7DC68AC0BA23A01E2871693680A99`. This is test evidence only, not package, installed-product, or release proof. |
| Package, installed UI, and protected service | No candidate-matched package/runtime receipt | **NOT PROVED.** No installed sign-in, Hello/FIDO, same-user denial, service restart, fresh-login readback, or live provider operation is recorded here. |
| Assignment and P0 | `docs/COMPLETION-LEDGER.md` | F01-F28 remain assigned; **0/28 accepted**. P0 remains **50/50 `NOT_TESTED`**. These tracker counts are separate from app demos. |

The `28ab` run includes a successful embedded UI build stage and passing Continuity Workbench tests (3/3), but the suite still had six nonzero stages and set `package_authorized=false`. It does not establish package contents, installed sign-in, owner authentication, protected restart recovery, live provider behavior, or release readiness.

The historical 1b67 summary predates the `7165e8ed` runner hardening and records only the earlier nine-name cleared-environment list. The `bb919` and `28ab` summaries additionally record `NEBIUS_API_KEY`, `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SHARED_CREDENTIALS_FILE`, `BHG_RESEARCH_COMMAND_TOKEN_FILE`, `BHG_RESEARCH_READ_URL`, and `BHG_RESEARCH_PLAN_URL`. Neither suite log is live-product footage.

## Independent judge setup path (source previews only; NOT RUN)

The shortest account-free path is the two local synthetic previews. It needs a private checkout, Node.js 22.12 or newer with npm, and a browser. It needs no Owner mailbox, Google account, owner credential, PayPal merchant, provider secret, paid AI, or private data. No current preview URL or fresh-machine run has been verified; the prior `18983` QA host is historical and must not be presented as this candidate.

1. Use only the owner-approved private checkout and record full SHA, `git status`, Windows/browser versions, and machine class. Do not clone a public repository.
2. Ensure the private build root is configured. Dry-run each named job and proceed only if the shared guard admits it while preserving the 50 GiB C: floor. A past successful 4 GiB frontend job does not waive a new machine's capacity check. The one `bb919` combined-suite attempt failed; do not treat it as package authorization or as evidence for `0e543eb`.
3. For locked dependencies, dry-run and then run the guarded job:

   ```powershell
   .\scripts\bhg-build.ps1 -DryRun -JobName c-judge-dependencies -ExpectedCUseGiB 4
   .\scripts\bhg-build.ps1 -JobName c-judge-dependencies -ExpectedCUseGiB 4 `
     -CommandPath npm.cmd -CommandArguments @('ci')
   ```

4. Start one source preview at a time through a named guarded job, and stop it before starting the other app:

   ```powershell
   .\scripts\bhg-build.ps1 -DryRun -JobName c-commitments-preview -ExpectedCUseGiB 1
   .\scripts\bhg-build.ps1 -JobName c-commitments-preview -ExpectedCUseGiB 1 `
     -CommandPath npm.cmd -CommandArguments @('run','dev:commitments')
   ```

   Open `http://127.0.0.1:5173/?view=workbench&mode=synthetic-preview&demo=documents-watch`. Follow **Open synthetic document**, **Review this exact passage**, confirm the V1 synthetic text, review the V2 change from USD 400 to USD 360, observe the stale/refused V1 approval, and record only the fresh synthetic page-memory approval/preview receipt. This is not a PayPal call or invoice receipt; reloading clears the Commitments preview.

5. After stopping that server, start Continuity:

   ```powershell
   .\scripts\bhg-build.ps1 -DryRun -JobName c-continuity-preview -ExpectedCUseGiB 1
   .\scripts\bhg-build.ps1 -JobName c-continuity-preview -ExpectedCUseGiB 1 `
     -CommandPath npm.cmd -CommandArguments @('run','dev:continuity')
   ```

   Open `http://127.0.0.1:5174/?view=workbench&mode=synthetic-preview`. Use the fixed `Community room planning note`, inspect the exact citation, correct V1 to the fixed V2, inspect history, reopen, and forget it. This route stores only in that browser profile's `localStorage`; it is not protected-service or restart-recovery evidence.

The source Vite route is a source preview, not the embedded-package runtime. Do not use old `18983` links as current evidence. The normal protected Continuity route is `/continuity/?view=workbench`; its first protected request is `GET /api/v1/continuity/items`. No status for that request is observed on `bb919`. The last recorded 409 was on the old `6f52` host; a 502 is possible when no core answers the Vite proxy. If a future authorized run gets 409, 502, or any error, stop before item writes and do not bypass the protected API or retry an ambiguous write. Owner authentication, package/service identity, and restart recovery remain unqualified.

Record the exact source SHA, command/job IDs, dry-run admission, guard logs on T:, minimum C: free space, route/URL, served asset hashes, screenshots and hashes, and the evidence class (`source inspection`, `rendered browser`, `mock`, or `live core`). Mark the rehearsal **NOT RUN** until another person actually uses a separate approved machine.

## Product story: one personal context core, separate apps

BHG's full product idea is a user-owned digital brain for work and everyday life. The core should keep selected facts attached to their sources, preserve corrections instead of silently overwriting history, show what changed, and ask the person before a model or connected app uses that context. Commitments gives that pattern a home for agreements and consequential decisions; Continuity gives it a home for personal notes and plans. They are two apps over the shared BHG foundation, not proof that arbitrary private items already synchronize between apps.

For the PayPal deadline, lead with one narrow, judge-visible consequence: a cited agreement changes from four hours at $100 to four hours at $90; BHG identifies the affected $400 approval, refuses it before any provider request, requires a fresh $360 approval, and—only after separate consent—PayPal Sandbox creates and returns the same USD 360 `DRAFT` by invoice ID. This is the first proof slice of the wider product, not a claim that BHG already manages all of a person's life.

### What the retained evidence lets a judge see

| Capability | Evidence class and current status | Safe description |
|---|---|---|
| Installed BHG / live owner session | **LIVE: NOT PROVED** on `5b0514e0`; the combined run did not authorize a package. | No current Start-menu click, sign-in, Hello/FIDO, or installed user journey can be claimed. |
| Cited agreement review and correction | **SYNTHETIC PREVIEW.** Source has a fixed V1/V2 agreement walk-through; the 5b Commitments mounted UI suite passed 1,569/1,569, but no same-SHA installed screen was captured. | A private preview can demonstrate source review and a sample correction. It is page-memory state, not a saved personal agreement or live model analysis. |
| Change monitoring and stale approval | **SYNTHETIC PREVIEW / BOUNDED CODE.** The preview marks the dependent $400 approval stale and leaves unrelated mileage current. The source-impact API explicitly calls its output a potential-impact list based on changed digest and declared source path, not a semantic judgment, and limits coverage to synthetic invoice-draft operations. | Say “BHG highlights which synthetic approval may be affected.” Do not call this comprehensive monitoring or AI understanding. The current tagged approval integrations failed before qualification in the 5b suite. |
| Approval and receipt | **SYNTHETIC PREVIEW.** The browser-only receipt `SYNTHETIC-PREVIEW-RECEIPT-001` describes `DRAFT PREVIEW - NOT CREATED OR SENT`; the preview makes no provider request. | It demonstrates the decision shape, not an execution-ledger approval, PayPal invoice, or durable receipt. |
| Continuity memory, correction, history, reopen, and forget | **AUTOMATED SYNTHETIC UI TEST:** `continuity-workbench-tests` passed 3/3 on `5b0514e0` using a fake in-process core. The source preview separately stores one fixed note in browser `localStorage`. No installed protected-service readback was recorded. | A test or preview can show the intended save/correct/reopen pattern. It does not prove a real personal-data vault, protected storage, or service-restart recovery. |
| Source-backed AI proposal | **LIVE: NOT PROVED.** No model evaluation, exact one-use source/model/purpose grant, or inference receipt exists for this candidate; model API tests require the exact owner-adopted oracle receipt and failed in the suite. | Do not say “the AI found the change” until the pinned model actually returns a cited proposal under a reviewed grant. The target model is local; no paid model subscription is required by the design. |
| PayPal seller, invoice reads, draft execution, and reconciliation | **LIVE: NOT PROVED.** The 5b suite recorded 0 provider calls and 0 writes; the protected-broker scope tests and synthetic execution integration stages failed. | No seller identity, invoice permission, real read, draft, same-ID GET, or retained live receipt is claimed. PayPal remains the first live proof target. |
| Family context, device portability, and real-money app connections | **ROADMAP / NOT PART OF THIS DEMO.** | Keep family sharing, cross-device portability/recovery, and other money apps as future capabilities pending their own consent, storage, identity, provider, and deletion qualification. |

### Wider PayPal Workbench: screen inventory versus usable integration

The Workbench source includes panels and API contracts for Sandbox identity and scope status; read-only seller/app and invoice-access assessment; invoice comparison and exact-action approval readiness; invoice details and templates; reminder configuration; orders, authorizations, captures, balances, transactions, payouts, disputes, and related read-only records; plus draft receipt review and UNKNOWN reconciliation surfaces. These are **source/UI inventory**, not a list of currently usable live PayPal features. The current candidate did not pass its Go or protected-broker suite and made zero provider calls. A judge should use only the one operation that has been qualified on the final installed build, with fresh evidence and the separate consent required for that action.

The target operation sequence remains distinct at each boundary: (1) inspect a selected synthetic source and exact passage; (2) review the local model's source-grounded proposal under an exact one-use grant; (3) let deterministic code compute the changed terms; (4) refuse the old approval and retain the unrelated approval; (5) obtain fresh owner approval; (6) present the separately consented Sandbox qualification action, if still needed; (7) present separate consent for exactly one USD 360 draft; (8) GET the returned invoice ID and compare recipient, lines, currency, amount, and `DRAFT`; (9) reopen the saved receipt. No stage authorizes Send, payment recording, production money, or blind retry.

## Separate product and delivery lanes

| Lane | What the current record supports | What it does not support |
|---|---|---|
| Commitments and PayPal | A guarded static UI build exists; the Documents & Watch route uses fabricated terms and a browser preview. | No candidate-matched installed journey, live local model proposal, six-gate PayPal qualification, Sandbox Create, same-ID provider GET, or Send/Pay. The browser preview receipt is synthetic. |
| Continuity F14 | Source defines the fixed synthetic citation, correction/history, protected API, and forget flow; the separate preview is explicitly browser-profile-only. | No current protected GET, service-owned restart recovery, fresh owner login, secure erasure, or fresh-machine rehearsal. Do not substitute preview persistence or mounted mock evidence. |
| Gmail read-only pilot | `docs/GMAIL-PRIVATE-PILOT-OWNER-SETUP.md` is owner setup guidance and says not to connect yet. | No Google OAuth, mailbox read, selected message/quote, Passport, reopen, disconnect, or delete has been observed. Gmail is not a prerequisite for the judge previews and must not be folded into Continuity claims. |
| F01-F28 / P0 tracking | The completion ledger carries the separate assignment/acceptance counts: 28 assigned, 0 accepted, P0 50/50 `NOT_TESTED`. | The roadmap count is not a product journey or evidence that any row passed. |

The current Kiro record in `docs/evidence/contest/2026-11-11-c-genuine-kiro-action.md` is a retained doc-only Kiro action. It is not product code authored by Kiro, a passing test, or a judge rehearsal. No current screenshot or footage is available from this work.

## Private artwork and source-license disposition

This is an inventory, not rights clearance or a public source archive. The root `LICENSE` applies Apache-2.0 to project code. Root `NOTICE` points to `THIRD_PARTY.md`; it does not prove that an MSIX contains dependency notices.

| Input | Current evidence | Release disposition |
|---|---|---|
| Active seasonal source | The five SVGs in `apps/shared/artwork/` are the locally authored simple-geometry set imported by both app sources and reflected in the `2103` bundle build. Exact Git-blob SHA-256 values are in the [dated SVG rights reconciliation](../rights/2026-11-12-c-original-svg-disposition-12ef33b4.md). | Source provenance is recorded; independent originality, brand/mark permission, redistribution rights, and contest treatment remain open. Do not call this art rights-cleared. |
| Historical seasonal PNGs and earlier SVGs | The five PNGs and prior replacement SVGs remain tracked privately. `THIRD_PARTY.md` and `assets/brand/README.md` conflict about PNG history (generator output vs supplied OpenArt archive). | They are not current app imports; their historical provenance and redistribution rights remain unresolved. Keep out of any public archive pending owner review. |
| Fonts and shared mark | The app source uses local system-font fallbacks and a shared in-repository inline BHG mark. | No remote font dependency is identified; Owner's trademark/brand and public-use decision for the mark remains open. |
| npm dependencies | `package-lock.json` records 73 entries: 70 non-workspace dependencies, 68 with license metadata. React, React DOM, and scheduler form the identified MIT runtime closure. | Complete transitive license/notice staging is not verified. `npm ci` success is not license clearance. |
| Go dependencies | `THIRD_PARTY.md` records 29 pinned modules and cached root license texts; nested notices/import closure still need package treatment. | License texts are not staged into a release package; closure remains open. |
| Windows/package runtime | WebView2 license/notice texts are available from the pinned package cache; selected .NET runtime/notices and OpenSSL package contents require binding to an actual package. | No candidate MSIX or package-bound third-party notice audit exists. |

The source disposition now lists the hashes that match the exact `bb919` Git blobs; the earlier transcription values are retained only as historical errors, and their cause is unknown. That documentation discrepancy does not establish or change ownership. No complete rights-cleared source/license archive is available. Public source scope, package notice closure, eligibility/prior-work disclosure, and release approval remain Owner's decisions.

## PayPal-first 2:45 BHG narration and capture plan (PRIVATE / NOT FILMABLE YET)

This cut keeps the PayPal amendment → approval → Sandbox draft/readback as the first deadline and main proof. The opening frames it as one focused use of BHG's wider personal-context idea; they do not claim cross-app synchronization. All proposed product shots remain **[LIVE CAPTURE REQUIRED]**. There is no candidate-matched authorized package or current footage. Use fabricated terms and test accounts. Keep these lines conditional; do not publish them as present-tense claims until the exact same-SHA run and owner decisions qualify each shot.

| Time | Conditional narration and picture | Required live proof |
|---|---|---|
| 0:00–0:12 | **[LIVE CAPTURE REQUIRED]** “BHG is being built as a personal context core. Commitments is where I review agreements; Continuity is where I keep cited notes and corrections. Today I’ll show one focused decision BHG can check before it reaches PayPal.” Show both app identities, then open Commitments. | Same identified final build serves both apps; actual sign-in; no claim that one app's private records already sync into the other. If the apps cannot be shown on that build, use a title card marked “PRODUCT DIRECTION” or omit the line. |
| 0:12–0:32 | **[LIVE CAPTURE REQUIRED]** “The exact agreement passage says four hours at one hundred dollars: four hundred dollars.” Show the original cited synthetic passage and source identity. | Installed rendered passage matches its retained source bytes, citation offsets and digest; synthetic-only data. |
| 0:32–0:50 | **[LIVE CAPTURE REQUIRED]** “The amendment changes the rate to ninety dollars. BHG shows which approval depends on that passage; unrelated mileage stays current.” Show the changed quote, the $400 approval marked stale, and mileage unchanged. | Same-build version comparison and bounded impact evidence. Describe it as a potential-impact result; do not claim semantic AI monitoring or coverage beyond the shown operation. |
| 0:50–1:06 | **[LIVE CAPTURE REQUIRED]** “Under my one-use grant, the local model proposes four hours at ninety dollars and cites the changed sentence.” Show model output beside source. | The exact source ID/digest, pinned qualified model digest, purpose, destination, expiry and one-use grant are visible in retained evidence; one actual inference and exact quote validation. No paid model API. |
| 1:06–1:22 | **[LIVE CAPTURE REQUIRED]** “The earlier four-hundred-dollar approval is stale. BHG refuses it before a PayPal request.” Show the old approval ID and ledger reason. | Actual saved $400 approval is refused for the changed agreement; provider-request counter is zero for this attempt; unrelated mileage remains current. |
| 1:22–1:40 | **[LIVE CAPTURE REQUIRED]** “I review and freshly approve four hours at ninety dollars: three hundred sixty dollars.” Show exact terms and owner action. | Fresh, owner-authenticated approval bound to the exact source, line items, recipient, currency and amount. |
| 1:40–2:06 | **[LIVE CAPTURE REQUIRED]** “With separate consent, BHG creates one unsent Sandbox draft. I read back this same invoice ID: USD 360, status DRAFT.” Show the response and then the separate GET. | Owner's distinct Sandbox consent; six current execution gates; one Create; no blind retry; exact same invoice ID, recipient, four × $90 lines, USD 360, and `DRAFT` from GET. No Send or payment recording. |
| 2:06–2:23 | **[LIVE CAPTURE REQUIRED only if qualified]** Show Continuity's fixed synthetic note, exact citation, correction and version history. Narration: “Continuity uses the same review pattern for a note: cite it, correct it, and keep its history visible.” | For a live claim, the same final build must save the cited item through the protected service, restart the service, require fresh owner login, and reopen the same item/citation/history. Otherwise omit this live wording. A separate preview may be shown only with a persistent **SYNTHETIC PREVIEW — browser profile only** label and must not be edited to look like service recovery. |
| 2:23–2:45 | **[LIVE CAPTURE REQUIRED]** Reopen the retained PayPal receipt and hold on the matching `DRAFT`. “The decision and receipt remain inspectable. Nothing was sent or paid.” | Reopened receipt binds the approved terms, same PayPal invoice ID and same-ID GET; exact package/build identity; sending and payment recording remain disabled. |

The current unqualified record supplies none of these live shots. The automated 5b UI pass and green Continuity test are not footage; the 5b run failed eight stages and set `package_authorized=false`. Until new retained runtime proof exists, the honest private preview story is narrower: fixed synthetic Commitments V1/V2 and a page-memory receipt; a separate fixed Continuity note preview backed by browser-profile storage; no live model, provider request, owner approval, protected-service recovery, or cross-app record sharing. Keep any preview visibly labeled and do not use its receipt as a PayPal receipt.

The lost-reply case remains a separate clip, never spliced into real PayPal footage: keep the overlay **SYNTHETIC FAULT INJECTION — lost Create reply** visible while showing one fake Create, durable `UNKNOWN` after restart, one read-only reconciliation, and no blind retry. It has not run on `5b0514e0`. No provider or payment evidence is claimed.

## Unfinished steps

1. A qualifying combined-suite reservation above the 50 GiB C: floor and a single run on the final clean candidate.
2. Owner-approved package build/signing, installation, Start-to-window proof, Windows Hello/FIDO, same-user denial, and same-item receipt after service restart and fresh login.
3. Distinct live qualifications for the local model proposal, PayPal merchant/app authority plus one Sandbox DRAFT/readback, and the separate Gmail read-only pilot; none is a prerequisite for the account-free synthetic judge preview.
4. Review the reconciled source hashes; complete package-bound npm/Go/Windows notices; get Owner's art/brand, eligibility, public-source, and release decisions. Hash agreement does not clear art rights.
5. A separate judge/person and machine must perform the rehearsal and retain hash-bound runtime/screenshot evidence. The current record is **NOT RUN** and has no current footage.
