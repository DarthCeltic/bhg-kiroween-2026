# Continuity protected synthetic candidate and private judge runbook

Status: private source and judge review pinned to source candidate `12ef33b4127e95d2fd71344c5c2b5cfe8df24fcb`. The shared app map now imports five newly authored geometric SVGs listed in `docs/evidence/rights/2026-11-12-c-original-svg-disposition-12ef33b4.md`; the November 11 scene set, PNGs, and historical SVG alternatives remain preserved but are no longer imported by app source. The checked-in embedded UI entries remain the older `0f08508e` bundles and do not include the new scenes. Source authorship is documented, but independent originality, redistribution, brand, and public-release decisions remain open. This is source/static-asset review only: no matching package, rendered visual, live service response, browser run, or fresh-machine rehearsal was inspected. The protected Continuity regression, owner isolation, Hello/FIDO, service restart, and deletion remain **NOT RUN**. No provider call or public action occurred; fixtures are synthetic.

## No-credential source-preview quickstart

This is a source-defined local preview path, not an installed-package or service-acceptance path. It uses fixed fabricated fixtures and needs no Owner mailbox, owner credential, Google or PayPal account, paid AI, or private data. These commands and routes were checked in source but **NOT RUN or browser-rehearsed** on this worktree. A second tester can use a clean checkout of the product source SHA above with Node/npm and the pinned workspace packages; if dependencies are absent, run `npm ci` at the repository root. Start each app in its own terminal from the repository root:

```powershell
npm run dev:commitments
npm run dev:continuity
```

Open the first URL for Commitments Documents & Watch. The route opens the synthetic Watch card. Follow the buttons in order: **Open synthetic document** → **Review this exact passage** → check the exact-passage box → **Add V1 to this page preview** → **Review the V2 change** → check the changed-passage box → **Add V2 to this page preview** → **Review the corrected draft preview** → check the fresh-approval box → **Record fresh synthetic approval** → **Show synthetic preview receipt**. This fixture is the source-defined 4 hours × USD 100 = USD 400 to 4 hours × USD 90 = USD 360 example. Its approval changes are page-memory preview state; the old V1 example is shown stale/refused and the V2 approval is synthetic. The final card explicitly says no PayPal invoice or provider receipt exists and provider calls/writes are none. Reloading clears the walkthrough.

Open the second URL for Continuity's separate fixed-note walkthrough. Click **Save cited note to this browser profile**, **Correct this note**, **Reload and reopen browser-profile sample**, inspect both versions and the displayed citation, then **Forget browser-profile sample**. The V1 passage is `The community room is booked for Thursday at 4:00 for the planning session.` and the one fixed V2 wording is `The planning session remains Thursday at 4:00. Recheck room access with the organizer on Wednesday.` This path uses only the fixed fixture and browser `localStorage`; page reload reopens that browser-profile sample. It does not call the protected API, persist through a Go service restart, or prove secure erasure.

| App | Local Vite URL | Packaged path (host not qualified) | State boundary |
|---|---|---|---|
| Commitments Documents & Watch | `http://127.0.0.1:5173/?view=workbench&mode=synthetic-preview&demo=documents-watch` | `/commitments/?view=workbench&mode=synthetic-preview&demo=documents-watch` | Fixed synthetic data in page memory; no private API, model, connector, agent wake, PayPal call, or provider write. |
| Continuity fixed cited note | `http://127.0.0.1:5174/?view=workbench&mode=synthetic-preview` | `/continuity/?view=workbench&mode=synthetic-preview` | One fixed synthetic note in browser-profile `localStorage`; not service storage or owner authority. |

The standard Vite app scripts bind to loopback ports 5173 and 5174. Although each dev config declares a `/api` proxy to `127.0.0.1:8787`, these two preview components are source-defined not to call private APIs. Do not start the core just for these previews. The package-host paths are route mappings from source only; no installed package with those routes was inspected or exercised here.


## Independent clean-checkout judge route (NOT RUN)

This account-free route uses only the two source-defined synthetic previews. It does not require Owner's mailbox, Windows Hello, Google or PayPal accounts, paid AI, provider access, or private data. It is a source rehearsal recipe, not evidence that a clean machine, installed package, protected service, or current UI has been run. No rehearsal was performed in this worktree.

On a clean machine with Node.js and npm installed, check out private integration source commit `12ef33b4127e95d2fd71344c5c2b5cfe8df24fcb` (or a later reviewed candidate that includes it). From the repository root, run `npm ci` if the workspace dependencies are not present. Open two terminals at the repository root:

```powershell
npm run dev:commitments
npm run dev:continuity
```

In the first browser tab, open `http://127.0.0.1:5173/?view=workbench&mode=synthetic-preview&demo=documents-watch`. Follow **Open synthetic document** → **Review this exact passage** → confirm the passage → **Add V1 to this page preview** → **Review the V2 change** → confirm the changed passage → **Add V2 to this page preview** → **Review the corrected draft preview** → confirm fresh approval → **Record fresh synthetic approval** → **Show synthetic preview receipt**. The supported fixture is USD 400 → USD 360. The approval and receipt are page-memory synthetic preview state; no provider or PayPal call occurs, and reload clears it.

In a second tab, open `http://127.0.0.1:5174/?view=workbench&mode=synthetic-preview`. Click **Save cited note to this browser profile**, inspect the fixed passage and citation, **Correct this note**, inspect V1 and V2 history, click **Reload and reopen browser-profile sample**, then **Forget browser-profile sample**. The exact V1/V2 text is listed above. This route stores only the fixed sample in that browser profile's localStorage. It proves neither shared-core storage nor Go-service restart recovery.

Do not use `/continuity/?view=workbench` as the no-account path. That is the owner-protected service route; its current live status is unobserved on this source. If access is blocked by 409, 502, owner verification, or another error, record the exact first response and stop without saving or retrying. The package-host paths remain source mappings and are not qualified here.

For a second-person record, retain the source commit, OS and Node/npm versions, both exact URLs, browser version/profile boundary, each visible synthetic action/result, and screenshot file hashes if the owner authorizes capture. Label all captures `synthetic browser preview`; do not describe reload as service restart or the preview receipt as a PayPal receipt. Mark the rehearsal **NOT RUN** until another person completes it on a clean machine.

## Evidence classes and clean-machine capture checklist

Keep these paths separate in any judge notes or recording. The account-free source previews are not service or provider evidence; a protected readback is not a PayPal receipt.

| Path | Exact entry | What it can demonstrate | What it cannot demonstrate |
|---|---|---|---|
| Commitments synthetic preview | `http://127.0.0.1:5173/?view=workbench&mode=synthetic-preview&demo=documents-watch` | Fixed local USD 400 to USD 360 amendment, stale V1 preview refusal, fresh synthetic approval and preview receipt; page-memory journey only. | No API model call, execution action, PayPal Sandbox request, invoice, provider receipt, or money movement. |
| Continuity browser preview | `http://127.0.0.1:5174/?view=workbench&mode=synthetic-preview` | One fabricated cited note, fixed correction/history, reload within the same browser profile, and local preview forget. | No protected API, service-owned storage, owner authentication, service restart recovery, or secure erasure. |
| Continuity protected route | `http://127.0.0.1:5174/?view=workbench` | Only after an approved matching package/core and owner verification: the exact fixed synthetic V1 save, V2 correction, protected list readback, restart observation, and forget. | It is not an account-free preview. No current installed route result is recorded here. A 409/502 or other first read error stops this rehearsal; record it and do not write. Start a later attempt only after the owner-authentication or candidate issue is addressed. |
| PayPal Sandbox | Separate authenticated Commitments execution-plane path, outside both preview URLs above. | Only a separately authorized Sandbox run with its own captured provider-origin DRAFT and same-ID readback could support a PayPal claim. | These browser previews make no PayPal call and provide no PayPal-origin proof. |

### Evidence to retain after a matching build exists

The clean-machine rehearsal remains **NOT RUN** until a second tester completes it on a clean Windows machine using a package and service from the same reviewed source SHA. Keep credentials, tokens, private mailbox data, and unrelated local files out of captures. Record these items with secrets redacted:

1. **Candidate identity:** OS/build, tester's clean account/profile boundary, source SHA, build manifest SHA, package identity/version/SHA, signer and signature result, application host/broker SHA, service executable SHA, service start identity, app URL, service port, and `RealDataImportAllowed` state.
2. **Account-free previews:** exact URL and browser version for each app; the visible click sequence and result; screenshot filenames and SHA-256 hashes if capture is authorized. Label Commitments `$400 -> $360` and its receipt as page-memory synthetic preview. Label Continuity save/reload/forget as browser-profile localStorage. Note that neither used the core, model, mailbox, or provider.
3. **Protected Continuity first read:** after approved owner login, capture the first `GET /api/v1/continuity/items` status and redacted response fields (`retention`, `recovery`, vault qualification, ETag/revision). If it fails, record the exact response and stop this rehearsal before a write. Do not substitute the browser preview or retry to hide the first result.
4. **Protected save and correction:** for the fixed V1 only, retain item ID, version, fixed citation source/quote hashes and offsets, owner-reviewed state, write status, and resulting ETag/revision. For the fixed V2 correction, record expected version 1, the same item ID, correction result, and a fresh list showing V1 and V2 with the same citation lineage. The ETag is a state token, not a signed receipt.
5. **Service restart readback:** record the service identity and process start time before and after the approved restart. After fresh owner login, capture the new protected GET with the same item ID, exact V1/V2 bodies, versions, citation hashes/offsets, and current retention/recovery labels. A browser page reload alone is not a service restart.
6. **Forget:** capture the exact version-2 confirmation, forget response, fresh list showing absence, and advanced revision/ETag. Describe this as active-store absence only; do not claim secure erasure.
7. **Separate PayPal evidence:** unless a different owner-approved execution-plane run is performed, mark PayPal as **NOT RUN**. A browser preview receipt or screenshot is never a PayPal provider receipt. Do not record, send, or pay an invoice as part of this judge path.

All service-backed steps, package identity fields, and screenshots above are required capture instructions, not evidence that any step has happened. Artwork, BHG brand use, dependency notice closure, contest eligibility, and public release remain open owner decisions; source-authored SVGs are not thereby cleared.

## Protected fixed-note path

The normal product route is `/continuity/?view=workbench`; in the source Vite app it is `http://127.0.0.1:5174/?view=workbench`, with `/api` proxied to the shared core (default `127.0.0.1:8787`). The separate `/continuity/?view=workbench&mode=synthetic-preview` route is a browser-profile preview and is not service persistence evidence.

`cmd/bhg/runtime.go` wires the normal protected routes to `NewSyntheticContinuityDemoRepository` only in the synthetic packaged acceptance runtime. The repository targets a distinct SQLCipher candidate row with `synthetic_only=1`; the normal general Continuity store remains process-memory-only. `RealDataImportAllowed` is required to stay false. Only the exact fixed cited record below and one correction are accepted; arbitrary notes/plans are refused. Storage, same-user isolation, and recovery remain unqualified.

The visible protected journey in `apps/continuity/src/ContinuityWorkbench.tsx` is:

1. Open `/continuity/?view=workbench` in the approved installed candidate and sign in through the owner-authenticated flow. Inspect the exact synthetic passage: "The community room is booked for Thursday at 4:00 for the planning session." The fixed title is `Community room planning note`.
2. Click **Save fixed cited note**, confirm the exact passage checkbox, then **Save fixed V1 note**. Verify the protected-list readback reference and item/version/citation fields. The only accepted correction is "The planning session remains Thursday at 4:00. Recheck room access with the organizer on Wednesday."
3. Open **Inspect citation and history**. Click **Correct this exact version**, confirm the displayed version, and save the one allowed V2 wording. Verify a fresh protected list read shows V2 and retains V1 with the same citation lineage.
4. For a same-process restart observation, keep the UI open and compare the exact protected readback when the core start time changes. For a cold restart, separately record the package/core identity and item/version/citation hashes before stopping; after the approved restart and fresh owner login, reload `/continuity/?view=workbench` and inspect the fresh protected GET. Do not use browser reload alone as service-restart proof.
5. Optionally select the item in **Build a share preview**. This creates a local preview only; it does not send or upload it. Then open the exact item, choose **Forget exact item**, confirm its current version, and verify absence through a new protected list GET. This proves active-store absence only, not secure erasure.

If the first protected list request returns 409, 502, or another error, stop before saving. The normal route hides protected items and does not fall back to browser storage. The browser-only preview is a separate synthetic path. The last retained 409 is from old runtime `6f52ccccdac2a353a466151f6dec990bd37599a6`; there is no current runtime response tied to integration candidate `12ef33b4127e95d2fd71344c5c2b5cfe8df24fcb`. Thus the first current live result is **not yet observed**; first missing prerequisite is a package and service bound to that reviewed source SHA plus Owner/admin-approved owner authentication. Same-user denial, Windows Hello/FIDO, service restart recovery, fresh-machine rehearsal, and deletion remain NOT RUN.

## Integration candidate 12ef33b4 API trace (source review only)

The normal workbench route is distinct from the account-free preview. In candidate `12ef33b4127e95d2fd71344c5c2b5cfe8df24fcb`, the code-level Continuity flow is:

| Click or recovery step | Source API request | Source authorization and binding |
|---|---|---|
| Load or reopen the protected list | `GET /api/v1/continuity/items` | Registered `apiRouteOwnerVerified`; the UI requests a no-store list and uses the current ETag for conditional reads. A cold page open makes a fresh list request. |
| Save the fixed V1 citation | `POST /api/v1/continuity/items` | Registered `apiRouteOwnerVerified`; the UI sends `If-Match` and only the fixed synthetic V1 with `owner_reviewed` provenance when candidate retention labels are present. |
| Correct V1 to fixed V2 | `POST /api/v1/continuity/items/{itemID}/correction` | Mounted by `registerContinuityLifecycleRoutes`; `continuityLifecycleProtected` checks sensitive owner authorization. The UI binds `If-Match`, `expected_version: 1`, and explicit exact-version confirmation. |
| Forget V2 | `POST /api/v1/continuity/items/{itemID}/forget` | Same sensitive-owner lifecycle boundary; the UI binds `If-Match`, exact current version, and explicit item confirmation, then requests a fresh list. |

After a successful write the UI issues a fresh protected list read and checks the current item, version, and preserved citation history. If a write result is ambiguous or readback does not match, it hides the item, labels the outcome unknown, and sends no retry. The normal route has no browser-storage fallback. The separate `mode=synthetic-preview` component uses browser-profile `localStorage` and is not evidence for any request above.

`api_routes.go` registers the list/create requests as owner-verified; `api_routes.go` also mounts the correction/forget lifecycle routes from `continuity_forget.go`. `cmd/bhg/runtime.go` composes `NewSyntheticContinuityDemoRepository` over the service-owned private store for the fixed synthetic acceptance runtime. That repository writes only the fixed cited V1 and one V2 correction into its separate `synthetic_only=1` row; it rejects arbitrary notes. The qualification test asserts real-data import remains disabled. This is the intended service-owned persistence boundary in source, not proof that a packaged service accepted it or recovered it after restart.

The API and lifecycle route source in this candidate contains the Continuity endpoints above. Candidate `api_routes.go` also has additional model-qualification and PayPal dashboard-review routes; those are separate from this no-account judge path. The checked-in embedded UI entries remain at the recorded `0f08508e` hashes and still contain the older inline artwork. No packaged MSIX, installed service identity, or running endpoint was inspected in this source audit.
## New focused regression definition

`internal/experience/api/continuity_passport_candidate_restart_windows_test.go` now defines `TestOwnerGatedFixedSyntheticContinuityDemoRoutesSurviveSQLCipherReopen` behind its existing `windows && cgo && bhg_sqlcipher` build constraint. Through the existing protected route registry and a test-only authorizer, it covers:

- empty fixed-demo list and candidate/unqualified labels;
- refusal of arbitrary note text without changing the list/ETag;
- exact synthetic V1 save, SQLCipher close/reopen, and protected GET of the same item and citation;
- exact version-1 V2 correction, retaining V1 provenance and labeling V2 `owner_corrected`;
- a second close/reopen with both versions and their citation lineage read back;
- exact version-2 forget and a further close/reopen with an empty list at the advanced revision.

The store status assertion requires `RealDataImportAllowed=false` at each open. The older API SQLCipher reopen test in this file used the general `SyntheticContinuityRepositoryAdapter`; this new regression specifically wires the fixed-demo repository used by runtime. The test authorizer is a test fixture; this does not qualify Windows owner verification or a package/service restart. This regression opens SQLCipher with an in-test key directly through the `openAPIPassportSQLCipherStore` helper (a fixed byte pattern passed to `sqlcipher.NewConnector`/`OpenExistingConnector`); it does not exercise or qualify broker or current-user DPAPI key custody, Windows Hello/owner authentication, or installed service restart/recovery, only same-process close/reopen under that in-test key. The test was formatted and reviewed statically, **not run**. No API contract offers a signed receipt: the UI calls its item/version/citation/ETag view a protected readback reference; the ETag is a state token, not an authority or receipt.

## Fresh-machine judge rehearsal card

The source-only synthetic preview route above is available to an independent tester without Owner's credentials, but it has **NOT RUN** or been rehearsed from this worktree. No installed/service-backed judge path has been rehearsed on a fresh machine. That separate path needs an approved Windows 11 test account/machine, a package and core bound to one SHA, the matching local service, and the permitted owner-authentication method. Do not substitute either browser preview or the test authorizer for installed authentication or service recovery.

Before the rehearsal, record OS/build, package SHA and signer, core service image SHA/start identity, app URL, service port, `RealDataImportAllowed`, and the initial protected GET status/body/ETag with sensitive values redacted. Then capture the V1 item ID/version and citation hashes, correction request/response version and revision, V1+V2 fresh-list history, service stop/start identities, post-restart fresh-login list, exact forget outcome, and final fresh-list absence/revision. Keep an HTTP 409/502 as the stop point; do not retry an ambiguous write. Mark screenshots and the rehearsal **NOT RUN** until captured from that exact package and machine.

## Artwork and notice disposition

Both app sources use the same `apps/shared/SeasonalExperience.tsx` and `apps/shared/seasonal-artwork.ts`. The current source map imports five local SVG assets from `apps/shared/artwork/`; their individual hashes and authorship boundary are recorded in `docs/evidence/rights/2026-11-12-c-original-svg-disposition-12ef33b4.md`. The checked-in embedded static entries are still the outputs from base `0f08508e6c0c55c69b7ed74a7655ed48c5e2c884`: Commitments `assets/index-YVdj8SSw.js` (SHA-256 `8CC50CA87E6DE3F7A50E03B8A81FBD4A0DCA5DD6A1E58E84283736C7A92D6B70`) and Continuity `assets/index-CY06Pn4I.js` (SHA-256 `042EEEA3B4C8355DB1E13744661466E8A43F18DA2CE31A5F71FC615817099A68`). They contain the prior inline SVG scene set and no legacy PNG names; they do not contain the five new SVG files. This is file inspection only, not a build, package, browser render, or visual review.

Both app sources import the same `BrandIdentity` implementation and brand CSS. The shared mark is inline SVG; the font tokens use local system fallbacks. At this base, `BrandIdentity.tsx` SHA-256 is `BE7E51EEE14C2913E594C0B04A7B19FBD74FF6647B51815B18A88C5EBC0BAA6F`, `brand-identity.css` is `DC4819324DCFF1937477E0BE8FF667C65A52438C4E0E4E3EA1230A18A2AE9F90`. The checked-in Commitments and Continuity CSS entries contain `.bhg-brand-identity` and `--bhg-font` with no remote-font host. Shared source/bundle parity has not been visually rendered here.

Five old PNG files remain tracked as historical source inputs under `assets/brand/seasons/`, and five earlier SVG alternatives remain under `assets/brand/seasons/svg-replacements/`; neither set is imported by current app source. The PNG hashes are:

| File | SHA-256 |
|---|---|
| `bhg-classic.png` | `0D87A114F8A0280F7FEF97BD2CB4197913F3D2ECB1A619AE21C313C3C152D2BC` |
| `bhg-halloween-mist.png` | `4423BFC9B5556796A3B17F8A38E7051624E9DC05C5BD77AC680A2940CF77C67D` |
| `bhg-veterans-bolt.png` | `DDA0F22BCA4D31FF3C4070B186A5D113B4193CBC92674AAD18E767594D859724` |
| `bhg-thanksgiving-autumn.png` | `34A049AB3C55C33CAEE4A621B4ECB00604D9F21C78E583FC7C9CE3003920ADE9` |
| `bhg-christmas-evergreen.png` | `BBED6E95E7F53F9F497D160AF5FBA29416DD59A82EBBCE8E07AF7EDFEBE72ECA` |

Provenance remains unresolved: `THIRD_PARTY.md` describes the present PNG bytes as outputs of a local System.Drawing generator and also records older OpenArt hashes; `assets/brand/README.md` describes the images as owner-supplied from an OpenArt archive. Hash differences and code authorship do not settle source history, independent originality, brand permission, redistribution, or contest treatment. The old SVG set is likewise repository history, not independently cleared artwork. Keep it and historical screenshots private until Owner resolves the rights decision.

The source inventory is not a package-license closure. `THIRD_PARTY.md` contains direct dependency metadata and notes that full transitive license/notice review and package notice staging remain required. No package artifact was inspected here. Public art/brand clearance, dependency notices, eligibility/prior-work treatment, and publication/submission approval remain open owner decisions.

### Exact unresolved seasonal-art inventory

The five PNGs above and five earlier standalone SVG alternatives below are historical source files, not current application imports. Hashes identify the exact bytes in this worktree; neither their history nor their redistribution rights are cleared by hashing. They are not required by the current source routes or current checked-in static bundle trees, so a source-only demo need not load them. Keep these files out of release archives unless Owner resolves their provenance and rights; if an asset must remain in a release, replace it with an approved asset and update the package/capture manifest.

| Historical unverified SVG | SHA-256 | Current use / replacement need |
|---|---|---|
| `assets/brand/seasons/svg-replacements/bhg-classic.svg` | `BB8F8CE27120EB40B069FDE1FC4F8D505C1451783CA3B1988EF7D3486BB97B16` | Not imported; keep private or replace before redistribution. |
| `assets/brand/seasons/svg-replacements/bhg-halloween-mist.svg` | `E755C3DE22983FD3B46A67A18FB7AA8F672E622FA3E57518C185F6D48A489B84` | Not imported; keep private or replace before redistribution. |
| `assets/brand/seasons/svg-replacements/bhg-veterans-bolt.svg` | `BC967515939250AFD0F08C68C1C13F4ACC448CB5872168F0F6E68A7F374F5900` | Not imported; keep private or replace before redistribution. |
| `assets/brand/seasons/svg-replacements/bhg-thanksgiving-autumn.svg` | `67A2A708835C6ED4EF0C3E7691C652CECFF4F7B0D177DF70FD4C594BAA2CE1AE` | Not imported; keep private or replace before redistribution. |
| `assets/brand/seasons/svg-replacements/bhg-christmas-evergreen.svg` | `B5716791EA9C8D6A1C557089233AC461219FD4A86BBF93B0F519575D51CF74FB` | Not imported; keep private or replace before redistribution. |

Current app source imports `record-tiles.svg`, `night-window.svg`, `steady-bridge.svg`, `shared-table.svg`, and `ice-index.svg` via the shared `apps/shared/seasonal-artwork.ts` map. The previous November 11 standalone scenes remain tracked but are no longer imported. The checked-in static entries remain the base `0f08508e` files above and do not contain these new source files. This is checked-in source/bundle inspection only; no rendering, package inspection, or new build was done.

The five new SVG files have traceable in-repository authorship from this source change and use no external image/font resource, but there is no independent originality opinion, art-license record, trademark review, or Owner brand/contest clearance. They are not release-cleared. Keep the existing shared `BrandIdentity` mark and local system-font tokens consistent; their presence is not by itself brand approval. The bundle remains stale relative to this source change and requires guarded regeneration plus private visual review. Rights, notices, eligibility, and publication remain open.

## Kiro evidence

Genuine Kiro use for the Continuity boundary documentation is **CAPTURED** in `docs/evidence/contest/2026-11-11-c-genuine-kiro-action.md`. Kiro was opened on this exact T: worktree in a separate window and inserted one sentence into the “New focused regression definition” paragraph. The record retains the exact prompt, the before/after runbook hashes and diff, the commit retaining the Kiro edit, and Kiro's observed spec-boundary response. The workspace remained in Restricted Mode; trust was not changed. No screenshot was saved. This was a doc-only Kiro action, not Kiro-authored product code, test execution, acceptance, or a qualified-storage claim. The earlier November 10 note saying Kiro was not captured describes the prior state and is superseded by this record.

## 2026-11-12 guarded bundle refresh checkpoint

This dated entry supersedes the earlier statement above that the checked-in bundles were still the `0f08508e` outputs. It records a frontend build only; it is not a final candidate, combined-suite result, package, or installed acceptance.

- **Build input:** product code SHA `c486c60fbb8b8a80f9c7ecb8ef98522f1f890009`. Through the guarded build job, `npm ci` succeeded with 29 packages installed and 0 reported vulnerabilities, then both Commitments and Continuity `npm run build` commands succeeded.
- **Generated output:** bundle commit `2103ffbec52bf8d9199a997c58a6e71d83553559`. Commitments `internal/experience/ui/static/commitments/assets/index-DS3_0Oxj.js` SHA-256 `2C1B2FD3AE84BB3B02A9897118B0AA29CDB65EF83FBE5154FEF5115D4BC60456`; Continuity `internal/experience/ui/static/continuity/assets/index-_tWwiHV2.js` SHA-256 `A3D836D5011EC48BB1ABDBCB3AB56805CA9D352DA4C73FC8FD351915BF6432F8`. Vite emitted nonfatal warnings for the 770 KB main chunk and the PayPal invoice panel being both statically and dynamically imported.
- **Combined-suite stop:** no test stage ran. The guarded 12 GiB reservation was refused before suite start: two preserved previews reserve 5 GiB, leaving projected C: free space of 48.48 GiB, below the 50 GiB floor. This is a capacity refusal, not a test result. Do not stop the preserved previews to free capacity.
- **Runner and release boundary:** runner hardening commit `7165e8ed15a4114fc5bf8f08b67c3d918347e4d9` adds clearing/restoration and summary reporting for provider, AWS, and Scroll Research environment variables, including `NEBIUS_API_KEY`, `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SHARED_CREDENTIALS_FILE`, `BHG_RESEARCH_COMMAND_TOKEN_FILE`, `BHG_RESEARCH_READ_URL`, and `BHG_RESEARCH_PLAN_URL`. The combined runner remains unexecuted. No package, installed UI, protected API call, service restart, or fresh-machine rehearsal has been verified. Owner Hello/FIDO, public rights/brand review, and release approval remain open.
- **Acceptance:** F01-F28 remain assigned; **0/28 accepted**. P0 remains **50/50 `NOT_TESTED`**. Any later docs-only commit changes the repository HEAD and is not covered by this frontend build.
