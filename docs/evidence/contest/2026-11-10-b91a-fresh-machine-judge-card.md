# Private fresh-machine and second-tester rehearsal card

Status: NOT RUN. This card is instructions and evidence fields only. It records no fresh-machine, second-person, built UI route, live API, installed-package, Kiro, service-restart, rights-clearance, or public-submission result.

## Candidate and prerequisites

- Candidate inspected read-only for this refresh: `6411a8a6e51d2e4d24715eeceaed5c3d0fff5218` (`delivery-synthetic`). Before any rehearsal, use the full SHA of the owner-approved private source checkout and verify HEAD equals it and the checkout is clean.
- The current source-to-runtime candidate is **UNBUILT / UNVERIFIED**. Source has the Commitments fixed rate-and-scope button, but its label is absent from the embedded Commitments JavaScript files. The Continuity first-screen 409 message is in source and the existing embedded Continuity JavaScript, but those bundles were not rebuilt from the current source and neither app was served or called during this refresh. Do not treat source inspection or stale embedded files as runtime evidence.
- This refresh is documentation-only on an isolated C branch; it does not modify the inspected candidate source or embedded bundles.
- Owner-approved disposable Windows 11 machine or VM, plus a second person available to follow the steps. The current host is not counted as a clean machine. Owner must supply or approve the machine/person; do not create accounts or change system trust policy.
- Git, Node.js 22.12 or newer with npm, and Chrome or Edge. No mailbox, Google or PayPal account, provider credentials, real identity, paid AI, or external service is needed for the synthetic fixtures. Owner-protected app actions still stop at their authorization boundary without a qualified owner setup.
- For any local dependency or preview job, initialize a private T: NTFS build root outside the checkout, preserve at least 50 GiB free on C:, and dry-run each named job through scripts/bhg-build.ps1. Follow the detailed commands in the private judge quickstart. Do not start a job if the guard rejects it.

## Rehearsal steps

1. Before opening either route, record the approved full source SHA, clean Git status, Windows edition/build/architecture, browser name/version, second tester's owner-approved pseudonym, and timestamp. Record whether this is a guarded source preview or an installed package; they are different evidence classes.

2. Start Commitments using the guarded source-preview command in the quickstart. Open `http://127.0.0.1:5173/?view=workbench&mode=synthetic-preview` for the separate Documents & Watch example. Review the fixed `$17` passage, confirm it, review the fixed `$19` correction, and inspect the impact view. This is page-memory preview only; provider action remains `None`; reload/reset clears it. Do not present this path as the rate-and-scope import or as service persistence.

3. For the distinct fixed rate-and-scope source journey, open `http://127.0.0.1:5173/?view=workbench`, choose the dashboard **Evidence** card, then locate the **Evidence shelf** button **Load fixed rate-and-scope source**. The button is present in current source but not in the embedded Commitments JavaScript; a Vite source preview should use the current component, but that preview was not run. The current embedded route therefore does not expose the button, and the source-preview click journey is UNBUILT / UNVERIFIED. The source intends to import one fixed synthetic file through the session source API; it creates no model grant, model call, or PayPal link. If a later approved preview exposes the button, stop if workbench access is denied or owner authentication blocks access. Do not use Owner's credentials or real records. Capture the actual result; do not infer a successful import from source code or a button label.

   - Fixed filename: `bhg-synthetic-rate-and-scope.txt`
   - Fixed content SHA-256: `73dbff131a1dc339af21fa63ddc0d8443d6e96448b8aff871ab4b28a3330852d`
   - Exact reference quotes: `USD 150 per hour.` at bytes `[33,50)` and `accessibility review` at bytes `[58,78)`.
   - If the import is actually accepted, record the returned source ID and SHA, select and save only the exact synthetic citation(s), and record the actual method/path/status for each API request. The cited terms are not accepted terms or model output; do not invoke a model or create a grant.

4. Start Continuity using the guarded source-preview command. Open `http://127.0.0.1:5174/?view=workbench`; its local core proxy targets `http://127.0.0.1:8787`. The source and existing embedded JavaScript contain a first-screen **Protected item access is blocked** state for HTTP 409, but the current source-to-runtime route remains unverified. The expected first request is `GET /api/v1/continuity/items`. With no core listener, expect HTTP 502. With an unqualified core, expect HTTP 409 and exact error `sensitive owner actions are unavailable until same-user process isolation and OS-backed user verification are qualified`. Capture the actual first request/status/body digest; stop at 502 or 409. Do not bypass owner verification, retry through another route, or use browser storage as service recovery.

5. A live synthetic save, correction/history, forget, Go service restart, and fresh-login readback are NOT RUN. The separate Continuity UI/backend work is not a qualified installed service candidate. Do not claim that browser reload, a mock test, a displayed label, or an empty list proves durable recovery or secure erasure. Root must provide a reviewed build and an owner-qualified service path before this journey is attempted.

## First retained runtime blocker

The latest source candidate `6411a8a6e51d2e4d24715eeceaed5c3d0fff5218` has NOT been run. The last retained same-host runtime record in `docs/CONTINUITY-JUDGE-SETUP.md` is from a prior delivery candidate (`fd6f2b24face878470d0a1201b408ec97634406c`): `GET /continuity/` returned HTTP 200, then the first protected `GET /api/v1/continuity/items` returned HTTP 409 with the exact error above before any item action. This is an owner-verification gate, not a missing route. Owner: root/Owner for the reviewed service candidate and approved owner-authentication setup. Next action: after that candidate and setup are qualified, repeat the exact request on the candidate under review; if the core is absent, record 502 and stop, and if it returns 409, preserve the fail-closed stop.

## Source and embedded-art audit (read-only)

At candidate `6411a8a6e51d2e4d24715eeceaed5c3d0fff5218`, both app sources import the shared `SeasonalExperience`, which imports the five project geometric SVGs. The old PNG source files remain in the repository but are no longer imported by the current seasonal source component. The embedded bundles are stale: each app still contains and references all five PNGs, and none of the ten embedded copies is an SVG replacement.

| Seasonal source | SVG SHA-256 | Old PNG source and each embedded app copy SHA-256 |
|---|---|---|
| Classic | `bb8f8ce27120eb40b069fde1fc4f8d505c1451783ca3b1988ef7d3486bb97b16` | `0d87a114f8a0280f7fef97bd2cb4197913f3d2ecb1a619ae21c313c3c152d2bc` |
| Halloween mist | `e755c3de22983fd3b46a67a18fb7aa8f672e622fa3e57518c185f6d48a489b84` | `4423bfc9b5556796a3b17f8a38e7051624e9dc05c5bd77ac680a2940cf77c67d` |
| Veterans bolt | `bc967515939250afd0f08c68c1c13f4acc448cb5872168f0f6e68a7f374f5900` | `dda0f22bca4d31ff3c4070b186a5d113b4193cbc92674aad18e767594d859724` |
| Thanksgiving autumn | `67a2a708835c6ed4ef0c3e7691c652cecff4f7b0d177df70fd4c594baa2ce1ae` | `34a049ab3c55c33caee4a621b4ecb00604d9f21c78e583fc7c9ce3003920ade9` |
| Christmas evergreen | `b5716791ea9c8d6a1c557089233ac461219fd4a86bbf93b0f519575d51cf74fb` | `bbed6e95e7f53f9f497d160af5fba29416dd59a82ebbce8e07af7edfebe72eca` |

Embedded entry assets as checked in this candidate:

| App | Entry JavaScript SHA-256 | Entry CSS SHA-256 | Asset disposition |
|---|---|---|---|
| Commitments | `70d085664a8a711a7eb21cdaf13ff2b13d17569c6533105a5270c3533b5bb7d3` (`index-BQrdtzv3.js`) | `27d7b8008008bafe146fc41296c24fc1f0ee743ef9226454cffc517d81562510` (`index-B6k-fVhm.css`) | Contains/references five old PNGs; fixed rate-and-scope button text not found in any embedded Commitments JS. |
| Continuity | `df8063a2208b5844770c564a6750238912542bde021ca4ca2b1065fd14c04211` (`index-CPFIGOvZ.js`) | `36c3c1bb08162454e0809c065fffe60b185582705c1a2b4572edf883285817c7` (`index-B2Yvs84s.css`) | Contains/references five old PNGs and the first-screen 409 banner text. This is static-file inspection only, not a served-route check. |

Branding is consistent in source and embedded output: both app entrypoints install the shared `BrandIdentity` tab icon; both apps use `BrandIdentity`; and the shared mark path/data SVG appears in both entry JavaScript bundles. Source `brand-identity.css` and both entry CSS bundles contain `--bhg-font-sans`, `--bhg-font-display`, and `--bhg-font-mono`; the font stack uses local system fonts and no Google font host is referenced in those bundles. Source file SHA-256: `BrandIdentity.tsx` `8b6e78c765baf603569a51c37ec78673230fe6d61fabe3c10ae1760340d32a78`, `brand-identity.css` `80aa7714872757014b70db618765cf7e9b96b62e727c798e090f3814356f68ff`, and `SeasonalExperience.tsx` `3c94a6acf30ee0ee958ef8957f74dd127849550c08c3c2ee28f981876dc60308`.

Rights remain unresolved. `THIRD_PARTY.md` and `assets/brand/README.md` document historical PNG inputs and the private SVG port, but no independent originality, brand, contest eligibility, or redistribution decision is retained. Keep old embedded PNGs, prior captures, and the candidate private until Owner approves the art and public-release disposition. The SVG swap needs a guarded rebuild, regenerated-asset hash review, and new private captures before any candidate can claim the bundled UI uses those replacements.

Kiro evidence remains NOT CAPTURED: no retained Kiro window/action is tied to a C-worktree edit and resulting source SHA. Capture only a genuine Kiro session with the exact worktree path, visible action, before/after diff, resulting commit SHA, and any real test output. Contest eligibility and prior-work overlap are also NOT DECIDED; Owner owns those disclosures and any registration/submission.

## Owner-dependent items: not done

- Second Windows machine/VM and second tester: NOT PROVIDED / NOT RUN. Owner must approve the disposable host and tester.
- Genuine Kiro evidence: NOT CAPTURED. It requires a real Kiro window opened on the exact worktree, a retained Kiro edit/action, before/after diff, resulting source SHA, and attributable session evidence. Codex edits, workspace markers, and this card do not prove Kiro use.
- Public artwork, contest eligibility, prior-work overlap, and redistribution: UNRESOLVED. Do not publish artwork or captures, create a public repository, register, or submit.
- Package signature/install route and actual Windows Hello/FIDO owner ceremony: NOT APPROVED / NOT RUN. Do not change system trust settings.
- Durable service restart recovery and secure deletion: NOT PROVEN. A browser reload, mocked transport, empty list, or UI label is not service restart or secure erase evidence.

## Private evidence record

Retain in an owner-approved private location. Use synthetic data only; redact account names, credentials, personal records, and mailbox content. Hash the evidence files themselves before handoff.

- Source identity: full `git rev-parse HEAD`, branch, `git status --short`, checkout path, timestamp, and the approved candidate SHA. Record whether the source was clean before building.
- Machine/session: machine class (physical or VM), Windows edition/build/architecture, browser/version, second tester present (approved pseudonym only), and whether this is a clean checkout, source preview, or installed-package run.
- Guard record: each named job and dry-run result, retained guard log path and SHA-256, private T: output path, and lowest observed C: free GiB. Record `NOT RUN` if the route was not built.
- Package identity, only if a separately approved package exists: MSIX filename, package identity/version/publisher, package SHA-256, signature verification result and signer subject/thumbprint, build-manifest filename/SHA-256, manifest repository/source SHA and dirty flag, and hashes of the packaged UI/service executables. Do not install or alter trust policy as part of this card.
- Running service identity, only if a qualified service is supplied: service name, PID, process start time, canonical executable path and SHA-256; timestamped raw `GET /healthz` status/body and body SHA-256. Record the returned `build_revision`, `build_modified`, `go_version`, `status`, `evidence_storage`, `execution_ledger`, `provider_dispatch`, `agent_runtime`, `external_connectors`, and `local_model_use` fields exactly as observed. Missing listener/fields are recorded as missing, not inferred.
- Browser/UI identity: exact URL, timestamp, browser version, top-level response status, page title, source/package evidence class, and each loaded HTML/JS/CSS asset URL plus response status and SHA-256. Save private screenshots of the first screen and any result, with screenshot SHA-256. Do not substitute source hashes for served asset hashes.
- Commitments: record the first workbench API request/status and any auth/error boundary; exact clicks to Evidence and the fixed-source button; actual `POST /api/v1/sources` status/body digest if clicked; returned source ID and source SHA if accepted; exact quote and byte offsets reviewed; actual citation request/status; and provider/model activity (expected none for this button). Record `NOT RUN` if blocked or unbuilt.
- Continuity: record the first `GET /api/v1/continuity/items` status and exact error text/body SHA-256, plus a screenshot of the first-screen state. If 409, confirm no item mutation request followed. If 502, record the connection failure and stop. No save/recovery claim is allowed from this boundary.
- Restart/recovery, only after an owner-qualified service candidate exists: capture service PID/start time/executable hash and item/citation/version receipt before shutdown; capture the new PID/start time/executable hash after actual service restart; repeat exact fresh-login GET and record status, item ID, citation, version/history, response-body SHA-256, and receipt comparison. Label browser reload separately. Record forget result and storage limitation; absence is not secure erasure.
- Evidence classification: label each observation `source inspection`, `rendered browser`, `mock test`, `live core`, or `installed package`. Mark fault injection explicitly. Keep Kiro use, rights/eligibility, package signature, Hello/FIDO, second-person acceptance, and public actions `NOT CAPTURED` or `NOT DONE` until independently observed and owner-approved.

See the [private judge quickstart](../../KIROWEEN-PRIVATE-JUDGE-QUICKSTART.md) for guarded command details and the [fresh-machine checklist](../../KIROWEEN-FRESH-MACHINE-CHECKLIST.md) for the longer preflight. This card does not authorize external actions or public release.
