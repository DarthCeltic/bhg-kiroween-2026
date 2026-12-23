# Brain Housing Group

<p align="center">
  <img src="assets/brand/seasons/bhg-classic.png" alt="Brain Housing Group logo" width="260">
</p>

BHG is an open-source, user-owned context and authority plane. One local core is intended to support separate applications. The product rule is: AI models propose; deterministic code disposes.

This repository has a local workbench slice. The Commitments app can import small UTF-8 text files into process memory, validate exact source passages, record owner-accepted assertions, and show their session lineage. It can also route synthetic events to subscribed agent profiles and queue sleeping profiles for a future runtime. An optional local Ollama path can propose source-grounded terms after an explicit per-source, per-model, proposal-only grant; discovery sends metadata only, and model output remains untrusted until the owner accepts an assertion. The seasonal pages remain presentation previews. A separate durable SQLite execution ledger initializes in the OS user-config directory, but the session evidence store is still memory-only. The workbench can check and retain PayPal Sandbox app-scope receipts, run a separate owner-consented account-identity check, and prepare a local invoice draft preview; provider dispatch remains disabled. Live email, a qualified agent runtime, the approval flow, full reconciliation, and the P0 evaluation remain open.

## Project layout

- cmd/bhg: Go process entrypoint.
- internal/evidence: session-only source bytes, exact spans, owner-accepted assertions, and local history chain.
- internal/context: current synthetic event subscriptions and session-only agent wake queue; planned structured authority lookup and egress preview.
- internal/learning: proposal-only interpretation.
- internal/authority: policy, approval, and consent decisions.
- internal/execution: the sole provider credential and transport boundary; sandbox client and SQLite ledger are implemented, while dispatch remains disabled.
- internal/experience: local HTTP surface and embedded UI.
- apps/commitments: separate agreement and invoice-draft app.
- apps/continuity: separate continuity and selective-sharing app.
- apps/shared: shared visual system, seasonal schedule, and preview controls.
- migrations: ordered, embedded, checksum-checked SQLite schemas for synthetic P0 execution data and PayPal app-scope receipts.
- fixtures: synthetic source examples and the P0 evaluation manifest.
- .kiro: project steering, spec artifacts, and local development hook.

## Local prerequisites

- Go 1.26 or newer (required by the selected pure-Go SQLite driver).
- Node.js 20.19 or newer and npm.
- Git.
- Ollama and a local model are optional; BHG does not install/start them automatically.

The Go module path is `github.com/DarthCeltic/brain-housing-group`.

## Install and run

### Windows local development

Before local dependency, frontend, test, or Go build jobs, make sure the machine-local private build root is configured with `scripts/setup-bhg-build.ps1`. Choose a private NTFS directory outside the checkout; do not use a checkout-local npm cache. The shared guard routes npm's download cache, Go build cache and scratch, `TEMP`/`TMP`, and supported frontend caches to that private root while preserving `GOMODCACHE`.

Install frontend dependencies through a named guarded job:

    .\scripts\bhg-build.ps1 -DryRun -JobName frontend-dependencies -ExpectedCUseGiB 4 -NoWait
    .\scripts\bhg-build.ps1 -JobName frontend-dependencies -ExpectedCUseGiB 4 `
      -CommandPath npm.cmd -CommandArguments @('ci')

Start each Vite app in its own terminal through a guarded job. Keep the guard running for the life of that server; stopping the server releases its reservation and removes its per-run optimizer cache.

    .\scripts\bhg-build.ps1 -DryRun -JobName commitments-vite-dev -ExpectedCUseGiB 1 -NoWait
    .\scripts\bhg-build.ps1 -JobName commitments-vite-dev -ExpectedCUseGiB 1 `
      -CommandPath npm.cmd -CommandArguments @('run','dev:commitments')

    .\scripts\bhg-build.ps1 -DryRun -JobName continuity-vite-dev -ExpectedCUseGiB 1 -NoWait
    .\scripts\bhg-build.ps1 -JobName continuity-vite-dev -ExpectedCUseGiB 1 `
      -CommandPath npm.cmd -CommandArguments @('run','dev:continuity')

Run the core in a third terminal through the guard:

    .\scripts\bhg-build.ps1 -DryRun -JobName bhg-core-dev -ExpectedCUseGiB 3 -NoWait
    .\scripts\bhg-build.ps1 -JobName bhg-core-dev -ExpectedCUseGiB 3 `
      -CommandPath go.exe -CommandArguments @('run','./cmd/bhg')

Commitments opens at `http://127.0.0.1:5173/?view=workbench`; Continuity opens its working app at `http://127.0.0.1:5174/` (or `/?view=workbench`). Both Vite servers proxy `/api` to the same loopback core. The seasonal Continuity presentation preview remains at `/?view=seasonal`. Commitments opens to a compact overview; each card opens a focused, full-screen workspace and returns to the overview on close. Continuity notes and plans use the core's session-only in-memory store and clear when the core process exits. Each wording version can include an owner-entered topic and date window; matching topics with overlapping dates get a bounded review prompt, not a contradiction verdict. The owner can optionally download selected current wording as a local JSON preview packet; it is not sent to a recipient or service.

For a one-command embedded run of the current checkout, use `npm.cmd run dev:embedded`. This integrated entry point enters the shared build reservation, builds both apps, then starts the Go core and prints the URL. If port 8787 is occupied, it selects an available loopback port instead of attaching to or stopping the existing process. Each run uses an isolated temporary execution ledger so it cannot reuse or modify another BHG process's ledger; session data still clears when the core exits. Set `BHG_DEV_CORE_PORT` in the process environment to pin a specific free port. This mode serves the built UI without Vite hot reload; use the three guarded terminal jobs above for hot reload.

For reproducible local QA, run `npm.cmd run qa:embedded`. It pins the core to loopback port 8979, uses a separate temporary ledger, removes inherited PayPal credential variables for that process, and verifies that the unpackaged app reports same-user isolation as unqualified. It prints the stable callback URL without loading `.env` or contacting PayPal. Port 8979 must be free; the launcher leaves any existing process untouched and stops with an actionable error if the port is occupied. After it starts, run `npm.cmd run qa:verify` in another terminal to check the health/workbench/gate endpoints and both embedded app bundles. This check is HTTP/API evidence, not a visual browser review.

Preview an edition without changing the calendar by adding one of these query strings to either app URL: `?edition=halloween`, `?edition=veterans`, `?edition=thanksgiving`, or `?edition=christmas`. Remove the query string or use **Use today's edition** to follow the local calendar again. The year-round mark is `?edition=core`.

The development servers bind to 127.0.0.1 on ports 5173 and 5174. If another local BHG process is already using the default ports, the core and Vite apps can use alternate ports while staying on loopback. Configure both allowed UI origins when both apps will write to one core; set each variable in the terminal that starts the corresponding guarded job:

    # Core terminal
    $env:BHG_LISTEN_ADDR = '127.0.0.1:8788'
    $env:BHG_UI_ORIGINS = 'http://127.0.0.1:5175,http://127.0.0.1:5176'
    .\scripts\bhg-build.ps1 -JobName bhg-core-dev-alt -ExpectedCUseGiB 3 `
      -CommandPath go.exe -CommandArguments @('run','./cmd/bhg')

    # Commitments terminal
    $env:BHG_CORE_TARGET = 'http://127.0.0.1:8788'
    .\scripts\bhg-build.ps1 -JobName commitments-vite-dev-alt -ExpectedCUseGiB 1 `
      -CommandPath npm.cmd -CommandArguments @('run','dev','--workspace','@bhg/commitments','--','--port','5175')

    # Continuity terminal
    $env:BHG_CORE_TARGET = 'http://127.0.0.1:8788'
    .\scripts\bhg-build.ps1 -JobName continuity-vite-dev-alt -ExpectedCUseGiB 1 `
      -CommandPath npm.cmd -CommandArguments @('run','dev','--workspace','@bhg/continuity','--','--port','5176')

Then open the corresponding app on each configured port. `BHG_UI_ORIGINS` accepts a comma-separated list of exact HTTP loopback origins; the legacy singular `BHG_UI_ORIGIN` remains supported. These settings accept only explicit `127.0.0.1` endpoints with valid ports.

Build both frontends into the Go embed folders through a guarded job, then start the local Go process through a separate guarded job:

    .\scripts\bhg-build.ps1 -JobName frontend-build -ExpectedCUseGiB 4 `
      -CommandPath npm.cmd -CommandArguments @('run','build')
    .\scripts\bhg-build.ps1 -JobName bhg-core-embedded -ExpectedCUseGiB 3 `
      -CommandPath go.exe -CommandArguments @('run','./cmd/bhg')

The Go process binds to 127.0.0.1:8787. It serves `/healthz`, `/commitments/`, `/continuity/`, and the local `/api/v1/` workbench routes. Open `http://127.0.0.1:8787/` for the embedded workbench; the root redirects to `/commitments/?view=workbench`. In Vite development, both app servers proxy `/api` to the Go process.

PayPal Sandbox OAuth, account linking, invoice checks, qualification runs, and account-bound grants are disabled in the current unpackaged build. It does not read PayPal credentials from `.env` or inherited environment because this mode does not isolate another process running as the same Windows user. Follow [the PayPal integration status](docs/PAYPAL-INTEGRATION.md) for the qualified Windows broker prerequisites; do not attempt live probes from this build.

The workbench accepts `.txt` and `.md` sources up to 1 MiB. Use synthetic documents only: evidence, assertions, event subscriptions, and wake requests remain in process memory and are lost when BHG exits. The separate execution ledger stores synthetic P0 records under the OS user-config directory; it is not an encrypted vault. Do not place real personal documents or recipient details in the ledger. Synthetic email events are not connected to an email account. A wake creates a scoped in-memory session envelope and queues it for a future runtime; it does not run an agent.

For optional local proposals, use **Check onboard models** to read installed Ollama metadata. BHG does not send a prompt until the owner grants the selected source and model for this session and then presses **Analyze selected source**. Local proposal analysis is limited to 6 KiB, and every quote is checked against the imported source bytes. No model performance claim is made until the synthetic extraction benchmark is run.

Run the Go test suite and build the Go packages through separate guarded jobs:

    .\scripts\bhg-build.ps1 -JobName go-test-suite -ExpectedCUseGiB 8 `
      -CommandPath go.exe -CommandArguments @('test','./...')
    .\scripts\bhg-build.ps1 -JobName go-build-all -ExpectedCUseGiB 4 `
      -CommandPath go.exe -CommandArguments @('build','-buildvcs=false','./...')

These guard commands are for Windows local development. Other operating systems have not completed their storage/key-path qualification; a successful build there is not a platform-support claim. On Windows, do not call the underlying `npm` or `go` commands directly for local dependency, frontend, test, or build jobs.

## Open in an IDE

Open BHG.code-workspace or the repository root in Kiro. Kiro configuration is rooted at .kiro; both app folders stay in the same workspace as the shared Go core. Do not open only an app subfolder if you expect Kiro to load project steering and specs.

A Kiro Go-format hook is configured in `.kiro/hooks/format-go-on-save.json` to run `go fmt ./...` after Kiro saves a Go file. No firing receipt for that hook is retained, so this repository does not claim it has run. IDE tasks for the server and both frontend builds are under .vscode/tasks.json.

## Kiroween 2026 judge demo

The judge build is a static, synthetic, browser-only copy of both apps. It is attached as `bhg-judge.zip` to this repository's GitHub Release. Extract the ZIP, open a terminal in the extracted folder (the one that contains `index.html`, `commitments/` and `continuity/`), and serve it from the same loopback origin:

    python -m http.server 8000 --bind 127.0.0.1    # macOS/Linux
    py -m http.server 8000 --bind 127.0.0.1        # Windows

Then open `http://127.0.0.1:8000/` and choose **Start the walkthrough**. Opening `index.html` directly from disk does not work, because the apps navigate between `/commitments/` and `/continuity/` on one origin. All data is fabricated and stays in that browser profile's storage. The demo makes no model, provider, payment or account call.

## How Kiro was used

The root `.kiro/` directory is the project's working configuration, and Kiro opened it directly from the repository root:

- **Steering:** `.kiro/steering/product.md`, `architecture.md` and `evidence-and-safety.md` hold the standing rules: synthetic data only, separate approvals for draft, send and payment, no model score grants permission, and unknown provider outcomes stay UNKNOWN.
- **Specs:** each feature under `.kiro/specs/` has `requirements.md`, `design.md` and `tasks.md`. For example, `two-app-variable-rate-judge` defines the judge journey, and `everyday-planning-partner` defines Today, Week and Calendar planning.
- **Hook (configured, no firing receipt):** `.kiro/hooks/format-go-on-save.json` (PostFileSave on `*.go`, runs `go fmt ./...`).
- **MCP (configured, no Kiro invocation receipt):** `.kiro/settings/mcp.json` registers the local `bhg` MCP server (`go run ./cmd/bhg mcp`). Its sensitive read and request tools are disabled, and auto-approve is empty. CI checks the MCP command over stdio (`TestMCPCommandStdioIntegration`); that test is not evidence that Kiro called the server.

These supervised Kiro tasks are recorded with the exact prompt, the result, and who verified it:

- **Nov 11, 2026, runbook boundary edit.** In Restricted Mode, Kiro reviewed a Continuity storage regression against the protected-storage spec and steering. It inserted one sentence into `docs/evidence/contest/2026-11-11-c-continuity-0f08508e-runbook.md` stating that the test uses an in-test SQLCipher key and does not qualify broker or DPAPI key custody. Record: [`docs/evidence/contest/2026-11-11-c-genuine-kiro-action.md`](docs/evidence/contest/2026-11-11-c-genuine-kiro-action.md). No test was run for this action.
- **Nov 21, 2026, Calendar disconnect fix: code, regression and spec.** Kiro used the Default chat with Supervised permissions in Restricted Mode. It inspected how reminders are created and found that the generic "Follow-up reminder" gets a fresh ID and carries no Calendar title, UID, digest or provenance marker, so it is an independent, owner-confirmed task rather than a derived one. Kiro then changed `withoutGoogleCalendarPlanItems` in [`apps/shared/today-planning-partner.ts`](apps/shared/today-planning-partner.ts). Disconnect still removes Google Calendar rows from the draft, accepted and previous-accepted plans, and still removes the explicitly prefixed `Google Calendar source decision:` citations. It no longer deletes household tasks whose ID or title matched an event's ID, title or location. That is why a household task with exactly the same display title as a Calendar event now survives disconnect: a matching title is not provenance, so the task's text alone can't mark it as Calendar-derived. Old unmarked tasks that can't be attributed are kept and labeled ambiguous instead of being guessed away. Kiro rewrote the regression in [`apps/commitments/src/components/todayPlanningTripGoal.test.mjs`](apps/commitments/src/components/todayPlanningTripGoal.test.mjs) and aligned [`.kiro/specs/everyday-planning-partner/requirements.md`](.kiro/specs/everyday-planning-partner/requirements.md) and [`design.md`](.kiro/specs/everyday-planning-partner/design.md). Record: [`docs/evidence/life-pulse/2026-11-21-calendar-disconnect-preservation-kiro.md`](docs/evidence/life-pulse/2026-11-21-calendar-disconnect-preservation-kiro.md).
- **Nov 23, 2026, Plans cashflow disclosure.** Kiro changed the Plans navigation label and made the action open and focus the existing 30-day cashflow detail, with a mounted synthetic regression. Codex then added the Week-to-Today follow-up. Record: [`docs/evidence/finance/2026-11-23-plans-cashflow-disclosure-kiro.md`](docs/evidence/finance/2026-11-23-plans-cashflow-disclosure-kiro.md).
- **Dec 4, 2026, release preparation.** Kiro prepared this public release: a privacy audit, removal of machine paths from tracked files, this README section, the release notices, and the judge package. Results of the hosted test run are linked from the GitHub Release.

**Other implementation and test execution.** Kiro was not the main implementation tool. OpenAI Codex did most of the implementation and verification across the Go core and both apps. Terminal and test commands were blocked while Kiro ran in Restricted Mode, so Codex ran the tests for the Kiro changes separately. For example, the Nov 21 regression passed 43/43 under Codex, with complete serial Commitments (1,751/1,751) and Continuity (77/77) suites, as recorded in the evidence file. Commit IDs cited inside the evidence records refer to the private development repository. This public repository starts from one reviewed release commit, so those IDs do not resolve here.

## Release disclosures

- **Chronology:** work before October 30, 2026 was planning only, and implementation began October 31, 2026 (owner clarification recorded in [`docs/evidence/contest/2026-11-01-kiroween-eligibility-preflight.md`](docs/evidence/contest/2026-11-01-kiroween-eligibility-preflight.md)). The private repository's earliest tracked commit is dated 2026-10-31. This public repository does not reproduce the private Git history.
- **Pre-existing code:** the Go Scroll Research connector adapts the route allowlist and boundary design of an owner-maintained, pre-existing Apache-2.0 research connector. No Python source or separate MCP server from that project is bundled. See `THIRD_PARTY.md`.
- **Pre-existing artwork:** the five seasonal PNGs come from an image export dated 2026-10-16, before the submission period. See `THIRD_PARTY.md`.
- **Owner rights confirmation (2026-12-04):** the project owner (GitHub: DarthCeltic) confirms that he created and owns the BHG material and holds the rights to the five seasonal artworks and to the v7 demo narration, march music and shout. He authorizes public use and Apache-2.0 licensing of his work. This is the owner's statement; BHG has not independently verified the image service's plan or terms. Third-party packages keep their own licenses (see `NOTICE` and `THIRD_PARTY.md`).

## Data and trust boundaries

- Sample source documents are fictional and kept under fixtures/scenarios/golden.
- A historical OAuth-only check reached Sandbox before the owner selected same-user process isolation. Its scope result does not authorize another request or establish any execution gate. The current unpackaged app does not read `.env` or PayPal credential environment variables. No email connector or qualified agent runtime is configured. Local model inference is optional and consent-gated.
- PayPal invoice dispatch and all external PayPal checks remain disabled in the current unpackaged build. The local UI identifies the isolation blocker; synthetic contract tests use in-memory fake credentials and local test servers only. The packaged broker, private credential store, OS user verification, and Windows same-user acceptance remain open.
- The initial server binds to IPv4 loopback only.
- Workbench writes require the canonical loopback Host and a configured local Origin; JSON rejects duplicate keys and unknown fields.
- Host/Origin checks help block browser cross-origin writes; they are not authentication against another local process under the same Windows account.
- The session hash chain is an integrity aid, not independent proof.
- The original image bundle is excluded from Git. The five owner-supplied seasonal artworks are used in both apps; their provenance and the owner's 2026-12-04 rights confirmation are recorded in THIRD_PARTY.md.
- Apache-2.0 covers the owner's BHG code and, per the owner's 2026-12-04 authorization, the owner's artwork. It does not grant rights to third-party packages or model weights; check the selected model's license separately.

See docs/BUILD-STATUS.md, docs/P0-SPEC.md, docs/SCHEMA-GATES.md, docs/TESTS.md, and THIRD_PARTY.md for current status and open work.
