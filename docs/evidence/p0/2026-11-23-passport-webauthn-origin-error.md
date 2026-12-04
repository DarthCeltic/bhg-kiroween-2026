# Passport WebAuthn origin-error feedback — 2026-11-23

## Finding and change

The first source fix separated Chromium's known `NotAllowedError` message, `WebAuthn is not supported on sites with TLS certificate errors`, from a person canceling. Astra traced the installed system-browser broker and found that its Windows callback reduced browser exceptions to a formatted string; the packaged client then threw a plain `Error`, losing `NotAllowedError` and `AbortError`. The initial direct-WebAuthn test therefore did not cover the installed handoff.

The follow-up carries a bounded `error_name` in the one-use broker result and preserves it on the packaged client's thrown error. The broker accepts only a small list of standard WebAuthn exception names; unknown names become `SecurityPromptError`, while the sanitized and length-limited browser message remains available for the TLS classifier and generic failure detail. Owner sign-in and exact-save feedback now recognize named `Error` objects from the packaged handoff as well as direct DOMExceptions. The known certificate refusal is checked first, then cancel/abort/timeout, while unrelated errors keep their own generic failure detail and uncertain completion remains separate.

The mounted panel regression now runs at the actual packaged origin (`http://localhost:8787`) and mocks the production-shaped start/result exchange. Both owner-session verification and save confirmation exercise certificate refusal, abort, unrelated failure, and a fresh successful challenge. It verifies no owner-session completion or save-completion POST is sent for a refused attempt, then exactly one completion for the later fresh success. The Go callback test checks certificate and abort names survive, unknown names are bounded, messages remain bounded, and the result is one-use.

Astra traced two other shared-client callers and the source now handles them explicitly. Model-oracle adoption checks the certificate error before cancellation, identifies that no adoption or evaluation began, and keeps unrelated errors and an attempted-completion readback failure distinct. PayPal draft approval gets draft-specific certificate/cancel copy stating that no draft was created and no provider request was sent. Focused checks cover these messages without opening a provider or owner account.

A broader caller audit found the same classification issue in Watch's exact correction rejection. A packaged-origin mounted regression now follows the production-shaped broker start/result exchange with `error_name=NotAllowedError` and the known TLS refusal. The panel reports the certificate problem, posts only the local challenge-cancel, and sends no rejection-completion request or disposition. Cancel/timeout keeps separate wording, and an unrelated failure retains its diagnostic.

## Verification

- Guarded Commitments owner, client, mounted restart-panel, and model-evaluation preflight tests: **36/36 passed**, final run `98d1aa2d8cc54f0e931b754d64a98608`, exit 0. It began with 56.89 GiB free, accounted for 1 GiB of other reservations plus the 3 GiB estimate, and projected 52.9 GiB against the 50 GiB floor.
- Guarded Windows system-browser broker test `TestPackagedOwnerWebAuthnSystemBrowserPreservesBoundedFailureName` passed, final run `cf4cae40ce1348a9bd67b8f509e0a03f`, exit 0; it started with 56.78 GiB free, accounted for 1 GiB of other reservations plus the 3 GiB estimate, and projected 52.78 GiB against the 50 GiB floor.
- Guarded Commitments TypeScript `--noEmit` passed, final run `5cda567ca4b14a48ac43615ace53985b`, exit 0; projected 53.9 GiB after reservation.
- After the 18bdafc6 integrated browser/client candidate was reviewed, the guarded full `WatchCorrectionDraftPanel.test.mjs` file passed **23/23**, run `58f8f1dacedc47bb8240a8d719b79891`, exit 0. It used a 0.5 GiB estimate, 1 GiB of other reservations, and projected 54.94 GiB against the 50 GiB floor. The new packaged-origin case verifies the broker result and absence of a rejection-completion POST.
- An earlier UI attempt `c5cdcab9829f4543bcfab3836ea97900` exposed a missing ninth successful response in the existing readback-recovery fixture. The fixture was corrected; the final 19/19 run above includes that recovery path. The initial direct-callback suite result is historical and is not evidence for the broker path.

## Limits

The callback tests and broker responses are synthetic. They do not prove that Edge/Windows Hello or FIDO responds, the local origin has an accepted certificate, an owner is enrolled, a signed package is installed, or service-owned storage survives restart and fresh login. The changes have not been rebuilt into the retained V9 ZIP. V9 remains immutable and session-memory-only; include these source changes in the next integrated build.
