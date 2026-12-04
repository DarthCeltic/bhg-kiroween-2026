# Local rendered synthetic journey on `16db2551`

**Status:** Rendered local preview passed. This is not installed-owner, protected-storage, model, or PayPal qualification.

## Candidate and evidence

- Source revision: `16db2551dea8f9042c56ecc743904eb59c4537a9` on `codex/bhg-delivery-candidate-20261109`.
- The guarded `run-local-qa.ps1 -Port 18984` core reported that exact revision, `build_modified=false`, local-session mode, and `provider_dispatch=disabled`.
- `scripts/verify-local-qa.ps1` passed: 167 Commitments assets and 7 Continuity assets matched their embedded lengths and SHA-256 values; protected routes and provider actions remained fail-closed.
- Rendered screenshots and reports: `<private-build-root>\evidence\ui-journey-16db2551\` (`ui-journey-prepare.json`, `ui-journey-recover.json`, and the PNGs named below).
- The isolated Chromium run recorded no non-GET requests and no provider-write requests. Both apps rendered one BHG mark and the same computed font stack: `Segoe UI Variable, Segoe UI, system-ui, Arial, sans-serif`.

## Clickable walkthrough

Commitments: open `http://127.0.0.1:18984/commitments/?view=workbench&mode=synthetic-preview&demo=documents-watch`, then click **Open synthetic document**, **Review this exact passage**, check the review box, and **Add V1 to this page preview**. Next click **Review the V2 change**, check the review box, and **Add V2 to this page preview**. The page shows the synthetic 4-hour rate changing from USD 100 to USD 90, total USD 400 to USD 360, the dependent V1 approval stale, and the unrelated mileage review current. Continue with **Review the corrected draft preview**, check the review box, **Record fresh synthetic approval**, and **Show synthetic preview receipt**.

The page-memory receipt is `SYNTHETIC-PREVIEW-RECEIPT-001`, USD 360, prior V1 approval `stale - refused`, fresh V2 approval `page-memory example only`, and `DRAFT PREVIEW - NOT CREATED OR SENT`. It is not a PayPal invoice or provider receipt. Reload or restarting the walkthrough clears its approval and receipt state.

Continuity: open `http://127.0.0.1:18984/continuity/?view=workbench&mode=synthetic-preview`, then click **Save this cited sample**, **Correct this note**, and **Reload and recover sample**. The corrected V2, original V1, citation metadata, and two-entry history were visible after page reload and after stopping/restarting the isolated QA core while reusing the same Chromium browser profile. This survives in that browser profile's `localStorage`; the route explicitly does not use the protected service. The item is fixed synthetic text. Do not enter personal data.

## First failure and next action

The ordinary protected routes are still unavailable: `GET /api/v1/workbench` and `GET /api/v1/continuity/items` return HTTP 409 because development mode reports `same_user_process_isolation=not_qualified` and `owner_verification=not_qualified`.

On the installed host, the registered package is version `1.0.0.69`, while the `BHGProtectedState` registry `ImagePath` still names the `1.0.0.67` WindowsApps broker path. The `.67` broker path did not resolve in the read-only check. Access to the protected Program Files service directory was denied to the current unelevated token. No UAC prompt was retried, no service was stopped or changed, and no physical Hello/FIDO ceremony occurred. This mismatch is the first installed-path repair item; it is not yet proven to be the only cause of the prior `pipe_request` failure.

Luna owns the exact service-binding repair and rollback preparation. After a reviewed, exact package and service binding are staged, the next owner action is one physical Hello/FIDO save-and-reopen ceremony. Until then, keep the preview synthetic-only and the service-backed list locked.
