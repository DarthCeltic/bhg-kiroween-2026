# Rosetta structured assertion context component

Date: 2026-11-03
Base revision: `4d69ae42de5f451f8065ae18a38638bbb8938593`
Status: local synthetic component checks passed; current-candidate hosted and rendered-UI acceptance pending

## Behavior implemented

- The Commitments Rosetta panel lets the owner select exact full source versions, current owner-accepted assertion passages, or both, for a stated purpose and effective date.
- The API binds each selection to an exact assertion ID and version. It rejects stale versions, retractions, active review holds, out-of-window and superseded assertions, unresolved conflicts, unavailable or unextracted sources, mismatched source digests, and quotes that do not match the original byte span.
- Assertion packets include valid-time bounds, recorded time, scope, source ID and digest, span ID and byte bounds, the exact quote, and separate trust labels for the owner's interpretation and untrusted imported quote. Full source text is included only when that source version is separately selected.
- Packet records are sorted deterministically, hashed over the exact JSON bytes, and bounded to 64 KiB, 50 full source versions, 100 assertion passages, and 8 KiB per quote. The API contract is version 27.
- This is a local, read-only preview. It performs no persistence, model inference, MCP/connector call, provider call, or egress. No storage, authority, or execution permission is granted by a selected assertion.

## Local checks

- `go test ./internal/context ./internal/experience/api` passed with synthetic exact-quote, deterministic-order, stale-version, retraction, supersession, conflict, review-hold, invalid-date, and source-only compatibility cases.
- `go test -count=1 -timeout 300s ./...`, `go test -race -count=1 -timeout 360s ./...`, `go vet ./...`, and `go build -buildvcs=false ./...` passed. The normal suite first had a single Windows-isolation cancellation timeout while normal and race suites overlapped; that focused test passed alone, and the full normal suite passed when rerun sequentially.
- Commitments and Continuity Vite/TypeScript production builds passed. Commitments emitted a 560.28 KiB main JavaScript chunk and the existing >500 KiB advisory; this remains a performance follow-up.
- The text gate passed for 537 UTF-8/LF files; the Python script suite passed 62 tests. P0 review tests (28) and oracle/test-draft tests (6) passed; both integrity verifiers passed. All 50 P0 manifest rows remain `NOT_TESTED`, no mapped suite ran, and no adoption was made.

## Exact-host evidence and limits

Current exact-candidate run [41611169905](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41611169905) is tied to commit `5ab21fc9ec0dd38a267eae0870b52569cbae82ea`. Ubuntu Go tests, tagged source-to-result and UNKNOWN recovery, MCP stdio, build/vet, frontend build, text integrity, and race tests passed. The Windows build, package installation, broker/service, restart, and text checks also passed; the workflow failed only at the hard AllSigned release gate.

Windows product artifact [13219412909](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41611169905/artifacts/13219412909) has report SHA-256 `86f8ea93f75e939e602d29b1078ad3591e60d895bd03942497a022900eb8a441`, package SHA-256 `dd0a4e4bef57d7bc22fbb622653dcbc918774c37550cb781cc9fb3d25218b8ff`, and service SHA-256 `f34efd5fd9f699d5526fd4ca561924d9f372706313bbc7aae436d55e331be180`. The installed Commitments UI and Veterans bolt loaded; authenticated broker/service requests and service restart succeeded; same-user direct reads of service-owned data were denied before and after restart. Owner verification remained unqualified, no credential or protected action existed, Workbench remained 409, and provider writes were false. This is installed empty-state recovery only; it is not the positive owner journey, nonempty service recovery, or screenshot review of the new context panel.

Windows synthetic artifact [13219470824](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41611169905/artifacts/13219470824) contains positive journey JSON SHA-256 `09960b4b956519c893913688215e9f5ba20de3c12f7a089633a33229260b772e` and UNKNOWN recovery JSON SHA-256 `9ef7f1e02c5fc7e58510f9a0102c0dbb911374f7f2bcc1d650bb3b4488002ec3`. Ubuntu artifact [13218962061](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41611169905/artifacts/13218962061) contains positive SHA-256 `28755ad558f2111b661c2ec030a4bd8d866cfecbbf5cc75157c566430d09a05` and UNKNOWN SHA-256 `ed26b4bee0ac29792196f42eeebedfd1b47f90ac3f7ef48f6a1040d291113327`. Both tests recover the nonempty source/assertion/approval/result/receipt association in a separate process with one fake create and readback. UNKNOWN reconciliation verifies the receipt without a second create. They are tagged synthetic API tests, not installed-service restart, Windows Hello, PayPal contact, or gate qualification.

In the Windows AllSigned step, the non-trust `CurrentUser\AddressBook` add/readback/removal control and exact cleanup passed; the physical Root diagnostic was skipped. The normal `certutil -user -addstore Root` mutation timed out at 30 seconds with exit 124. CurrentUser `My` removal did not return a verified exit/readback within 20 seconds. The final hard gate failed and withheld the owner bundle. The next hosted run will keep the Root mutation probe opt-in and leave the hard gate failing when the probe is skipped; do not repeat trust-store mutation under the current evidence.

The 2026-11-03 browser host reported unavailable. The active Kiro window was left untouched; no coordinator-thread message was sent. The package report confirms its UI root and logo loaded but does not retain a screenshot or verify the new context panel visually. No real owner ceremony is claimed by this component evidence.

## Next acceptance

Run the Linux product smoke and current Windows package acceptance with the Root-store mutation probe disabled by default and the hard gate intact. Review the context panel in a current-build browser only when an isolated browser host is available. Keep the assertion preview local-only. Continue the positive source-to-result owner journey; the real owner action and installed-service nonempty recovery remain blocked on safe package signing and Owner's authenticator presence.
