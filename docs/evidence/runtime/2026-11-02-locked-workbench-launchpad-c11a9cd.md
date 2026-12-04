# Locked Workbench launchpad QA at c11a9cd

Date: 2026-11-02

## Change and runtime

- Checkout: `c11a9cd1eda07631764a607cb81aef7475ff5222` (`Improve locked workbench launchpad`).
- The locked Workbench now presents current runtime, isolation, owner-verification, and provider-write status, a read-only synthetic preview action, and a responsive two-column layout.
- Runtime: isolated local QA server at `http://127.0.0.1:55118/` with temporary session data. The QA launcher removed PayPal credentials and did not load `.env`.
- The verifier reported `modified=true` because the checkout contains two untracked private PayPal readiness screenshots. No tracked source changes were present during the check.
- No PayPal endpoint was contacted; provider dispatch remained disabled.

## Verification

- `npm.cmd run build:commitments` passed TypeScript and Vite production build. Vite reports a 508.63 kB minified JavaScript bundle, above its 500 kB advisory threshold.
- `npm.cmd run test:text` passed 28 tests.
- `npm.cmd run check:text` passed for 403 UTF-8/LF files.
- `npm.cmd run check:p0-review` passed for candidate v0.9; all 50 P0 rows remain `NOT_TESTED`, with zero mapped tests and zero provider calls.
- `git diff --check` passed.
- `scripts/verify-local-qa.ps1 -BaseUrl http://127.0.0.1:55118` matched the running revision to `c11a9cd`, confirmed dispatch disabled, verified private/sensitive routes fail closed, and fetched both embedded applications' HTML, JavaScript, and CSS assets.

## Limits and remaining gates

This is isolated HTTP/API and embedded-asset evidence. The browser host was unavailable, so no rendered review or screenshot of the new layout was captured. The app remains unpackaged; same-user process isolation and OS-backed owner verification are not qualified. P0 candidate v0.9 remains unadopted, the 50-case suite remains unrun, and PayPal writes remain disabled. Durable Continuity, connected agent runtime, connector execution, full Watch, protected storage, mobile/sync, broader PayPal operations, and release qualification remain roadmap work.
