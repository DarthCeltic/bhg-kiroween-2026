# Continuity Calendar revision and cancellation in protected-service mode

## Change

Codex removed the early return that prevented `TodayPlanningPartnerPanel` from reconciling Life Pulse Calendar sources while `storageMode` was `protected-service`. Continuity now updates its page-memory draft when Life Pulse replaces an explicitly loaded calendar source. A higher-sequence source revision reaches the agenda; an explicit cancellation withdraws the item from Today and Week and leaves a review record. This in-memory reconciliation does not call the provider or save to the protected service. The existing explicit owner save remains separate.

## Verification

All fixtures are synthetic. The normal `ProtectedContinuityWorkbench` was mounted with mocked local APIs; its Continuity list returned the expected protected-owner 409, so no saved item or account was read. The test imported `.ics` revisions through Life Pulse's actual local file controls:

1. `SEQUENCE:0`, confirmed, 14:00–14:30; selected and accepted into the BHG plan.
2. Replaced it with the same UID at `SEQUENCE:1`, 15:50–16:20; the Week agenda updated. After selecting the new revision, 16:15 remained actionable as a partial arrival and showed 5 of 30 source minutes.
3. Replaced it with `SEQUENCE:2`, cancelled; the item withdrew from Today before acceptance, stayed withdrawn after accepting source changes, and remained absent from Week.

The test confirmed that no non-GET request, external request, provider write, or Continuity storage write occurred. Continuity's service-owned plan remained unqualified and no real Google account was used.

| Guarded check | Run | Result | Capacity |
|---|---|---|---|
| Commitments rendered planner revisions, partial attendance, and cancellation in Today/Week | `7f585d99cfbf4895be6802afc267fa1a` | 9/9 passed | 1.5 GiB estimate; 50.67 GiB projected free; 50 GiB floor |
| Continuity calendar planning model, changed source/cancelled source in Today and Week | `e8f21bb04b04424f9b51c6a60a31783f` | 15/15 passed | 1.0 GiB estimate; 51.17 GiB projected free; 50 GiB floor |
| Continuity direct protected-service panel and normal Workbench/Life Pulse replacement flow | `7b25681424c04d61bb8c0ab14e753d42` | 2/2 passed | 2.0 GiB estimate; 50.17 GiB projected free; 50 GiB floor |

The regression was first observed before the change: guard run `d57a54d5b79d437c93beae632f23da7e` failed because the source revision remained at the old 09:00 agenda time. Astra also independently reproduced the normal Continuity failure on candidate 18978, including the missing cancellation withdrawal. The fix is embedded in the source-matched candidate at `http://127.0.0.1:18979`, binary SHA-256 `624A59284687699FE3B2D62AFE40762F485D26FF793200A130ACBFF7A1013923`, source delta SHA-256 `74DEFA88232ECB06D8CB70EA2BB5DED192E7C1CDE2E22B0C45491C7AA403289B`. Guarded frontend builds and Go build passed; the HTTP verifier matched all 181 assets. Astra independently replayed the normal Continuity path on this binary: revised source and 5-of-30-minute partial arrival appeared in Today and Week, cancellation removed attendance before and after acceptance, the cancellation remained reviewable, and the unrelated goal, shift, and pickup stayed unchanged. Browser evidence is retained at `<private-build-root>\handbacks\2026-11-21-resumed-independent-review\calendar-revision-18979\browser-result.json` and copied into the candidate handback. No live Google OAuth, provider request, protected owner save, or installed-storage qualification is established.

Source base: `7efe03bdc14bf92565a65735160b01a8a807cc0a` on `codex/bhg-integration-checkpoint-20261121`. This is synthetic code evidence, not real Calendar consent, installed-owner storage qualification, or a public-data/provider claim.
