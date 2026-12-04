# Health and build identity freshness

Date: 2026-11-02

Status: implementation and isolated HTTP/asset verification passed; live browser rendering remains unverified.

## Finding

The open Workbench tab displayed build `a758bdb` while `http://127.0.0.1:19479/healthz` reported `ed5becdc33fec053a365ef39d703a3813e0c1ed5`. The health status effect in `Workbench.tsx` fetched once at mount and retained its previous value for the lifetime of that React page. This can leave a long-lived tab showing an earlier core identity after the core is restarted. The captured mismatch is direct observation; attributing it to the one-shot health effect is an implementation-level diagnosis, not a verified browser trace.

## Change

- Refresh health/build identity on initial mount, window focus, return to visible state, and every 30 seconds while visible.
- Use a no-store request, abort a health request after five seconds, and replace a stale identity with `unavailable` if the health endpoint cannot be reached.
- Extend the isolated QA verifier to require the health response's `Cache-Control: no-store` header and the embedded bundle's refresh hooks.

## Verification

- Both frontend production builds passed. The Commitments bundle is 506.78 kB minified and continues to exceed Vite's 500 kB warning threshold.
- `scripts/verify-local-qa.ps1 -BaseUrl http://127.0.0.1:19480` passed against the isolated QA server. It matched runtime revision `44b0477825c7084735cb493e3b9cfb4048a750ee`, `build_modified=true`, and Go `go1.27.2`; it confirmed dispatch disabled, sensitive routes blocked, and the embedded refresh markers served.
- The runtime verifier covers HTTP/API behavior and embedded assets only. Codex's browser provider was unavailable, and the native browser action was stopped because the Windows host could not establish the current browser URL with enough confidence. No reload or fresh screenshot was completed.
- The isolated QA launcher used a temporary data root, cleared PayPal environment configuration, and did not read `.env` or contact PayPal. The adopted P0 manifest was not changed; all 50 rows remain `NOT_TESTED`.
