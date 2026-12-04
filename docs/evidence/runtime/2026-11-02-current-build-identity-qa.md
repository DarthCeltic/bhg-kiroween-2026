# Current-build identity QA

- Date: 2026-11-02
- Code commit under test: `f9c2ecb6ae6e42315248e9c11c0896d634575c20`
- QA URL: `http://127.0.0.1:19349/`
- Runtime identity: `/healthz` returned revision `f9c2ecb6ae6e42315248e9c11c0896d634575c20`, `build_modified=true`, and Go `go1.27.2`. The isolated verifier compared the revision with the checkout's `git rev-parse HEAD` and passed.
- UI artifact: the verifier fetched the embedded Commitments JavaScript and confirmed it contains the build-identity status label. Both embedded frontends were rebuilt from this checkout.
- Safety: the isolated QA launcher used temporary development data and cleared PayPal credential environment variables. It did not read `.env` or contact PayPal. The health and readiness checks reported session-memory-only evidence, a synthetic-only ledger, disabled provider dispatch, and all six gates unqualified. The stable callback target was `http://127.0.0.1:19349/api/v1/execution/paypal/sandbox-account-identity/callback`; no callback registration or OAuth flow was attempted.
- Verification command: `powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/verify-local-qa.ps1 -BaseUrl http://127.0.0.1:19349` — passed all health, build identity, API, gate, guard, and embedded-asset checks; no QA execution receipt was created.

## Limits

This is HTTP/API and embedded-asset evidence, not browser-rendered visual acceptance; no screenshot was retained. The running instance was the unpackaged local workbench and does not qualify signed-package same-user isolation, protected storage, P0, or provider writes. The P0 v0.6 candidate and frozen manifest were unchanged; all 50 rows remain `NOT_TESTED`, and no mapped suite ran.
