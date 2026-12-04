# Current-build QA at 8e17c50

Date: 2026-11-02

## Build and runtime

- Checkout: `8e17c504ff08867106827c709690a289eb0dad72` (`fix: refresh workbench build identity`).
- Runtime: isolated local QA server at `http://127.0.0.1:55117/`.
- Data: temporary session-only directory; no `.env` or PayPal credentials were loaded. No PayPal endpoint was contacted.
- Stable Sandbox callback advertised for owner registration: `http://127.0.0.1:55117/api/v1/execution/paypal/sandbox-account-identity/callback`.
- The listener is an unpackaged development build. It does not qualify same-user isolation, owner verification, or provider dispatch.

## Verification

- `scripts/verify-local-qa.ps1 -BaseUrl http://127.0.0.1:55117` passed. It matched the running revision to the checkout, confirmed `provider_dispatch=disabled`, confirmed the public security-boundary state remains unqualified, and verified that sensitive routes fail closed.
- The verifier fetched both embedded application shells and their JavaScript/CSS assets.
- `npm.cmd run check:text` passed for 398 UTF-8/LF files after adding this record and the storage-spike readiness note.
- `npm.cmd run test:text` passed 24 tests.
- `npm.cmd run check:p0-review` verified candidate `bhg.p0-owner-review.v0.8`, SHA-256 `8e3ffca72b836b91c5784a6b93aeb9586016003dc155be352d842caa05622d8e`; all 50 rows remain `NOT_TESTED`, mapped tests remain zero, and provider calls remain zero.
- Hosted [Build and test run 41439888476](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41439888476) and [Text integrity run 41439888469](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41439888469) passed for this commit.

## Limits

No browser-rendered visual review or screenshot was captured. The QA server exercises HTTP/API and embedded-asset behavior only. The current package, same-user storage boundary, OS-backed owner verification, P0 packet adoption, mapped acceptance suite, and PayPal provider operations remain unqualified or disabled.
