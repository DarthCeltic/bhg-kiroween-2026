# Private BHG candidate opener — 8899

**Date:** 2026-11-20<br>
**Source revision:** `a64e453f9fefbd5972db24139e0c72918b168e5a` with an uncommitted working tree<br>
**Scope:** loopback-only, unpackaged development preview with isolated synthetic data

## Open the current candidate

- [Commitments home](http://127.0.0.1:8899/commitments/?view=workbench)
- [Life Pulse](http://127.0.0.1:8899/commitments/?view=workbench&panel=pulse)
- [Continuity home](http://127.0.0.1:8899/continuity/?view=workbench) — use **Storage & recovery** in the app navigation to reach the storage workspace.

The server was started through `scripts/run-local-qa.ps1 -Port 8899`. Its build refreshed the Commitments and Continuity embedded assets. `scripts/verify-local-qa.ps1 -BaseUrl http://127.0.0.1:8899` passed the current asset hashes, source/build identity, local-session health, and fail-closed API checks.

The current `/healthz` identity is revision `a64e453f9fefbd5972db24139e0c72918b168e5a`, `build_modified=true`, Go `go1.27.2`, `evidence_storage=session-memory-only`, `execution_ledger=ready-synthetic-only`, and `provider_dispatch=disabled`. There are no provider credentials in this QA run and the launcher does not load `.env` or contact PayPal.

Commitments embeds `index-BSmgxb5-.js` with SHA-256 `32C5795704226EE71DBA685D667AEA563E1181965D60605BCC2602D3776D7BDC` and `index-C6TlDMBz.css` with SHA-256 `4B269B2CF53CAEB0CF38D03A6EE6126D52D56ECD5567F53FF0A527CEA0C919C2`. Continuity embeds `index-CAEpJmHH.js` with SHA-256 `F8D175DDDA79F5C8BF2648AEE48AC2504A6BA9DE0C169CC24534DD4F4F9D38BD` and `index-CT08vFGp.css` with SHA-256 `8B1E7DCAFB7781F6C0F86F81889B3ECF65729956E13532FF45D88C1EBC9FAB5F`.

## Independent Chrome review

The Astra reviewer completed a fresh synthetic walkthrough on this loopback build and matched all four served JavaScript/CSS hashes to the checkout. On desktop and phone, **Storage & recovery** focused the real workspace without horizontal overflow. Protected inventory returned HTTP 409 with the expected unqualified owner and same-user boundary. No restore ran.

The synthetic Today and Continuity walkthrough changed the rate to $91.25 per hour ($365 total), refused the old $400 approval, preserved mileage, and reopened the corrected East service entrance in a new browser session. A separate travel case moved only the proposed arrival date, flagged a New York client meeting and hotel check-in, prepared two unsent drafts, kept the booked flight/hotel/calendar unchanged, and updated six-month savings from $133.34 to $159.17 for the $605 fare. Both reports show requests only to `127.0.0.1`, no page errors, and the expected fail-closed storage response.

Receipts: `<private-build-root>\handbacks\2026-11-19-astra-judge-review\recovery-integrated-browser.json` (SHA-256 `CFC8C3987B3642199938B1DB62EB57E7BE4E1B9E9DB5257394348ED8FEDC10E3`) and `recovery-integrated-everyday.json` (SHA-256 `4533562B766698CCB5331820A4AF5E8013E8DA3E8288CC14742D486AFF210A9A`).

Do not use this preview with real personal or account data. Owner and same-user isolation are not qualified, provider dispatch is disabled, and the Life Pulse Search action was not used in this build verification.
