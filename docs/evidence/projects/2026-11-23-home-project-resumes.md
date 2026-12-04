# Home project resume summaries — 2026-11-23

## Candidate

- Source commit: `8ac642ea8c43227b60b75d44511fda72bdf8c697` (clean).
- Windows amd64 private QA runtime SHA-256: `7842A61B0CC375FEF93A37F178966D425C1586FAF001CA88361A6D4C6697075A`.
- Same-host loopback preview: `http://127.0.0.1:61303/commitments/`.
- Runtime health identified the exact clean revision, `session-memory-only`, synthetic readiness, and provider dispatch disabled. This is not an installed owner runtime or a portable release package.

## Guarded checks

- `HomeProjectResumes.test.mjs`: **2/2 passed**, run `84f9414c859b40bcb10a90223cc6bfe0` (0.5 GiB expected; 52.01 GiB projected against the 50 GiB floor).
- Commitments production build passed, run `1505a95249234adcbe476647e97bba39` (1.5 GiB expected; 51.01 GiB projected).
- Continuity production build passed, run `12a8a8e6a3ab4cceb1c94a87310e74bb` (1.5 GiB expected; 50.80 GiB projected).
- Trimmed Go host build passed, run `f1d1d1b94baa437081c22f3891cd1ac0` (1.5 GiB expected; 50.87 GiB projected).
- Google Calendar readiness copy regression passed, run `9dfeff462d3c4ac69012878edfa94c62` (0.5 GiB expected; 50.09 GiB projected).
- These are focused tests and candidate builds; neither full app suite nor installed-owner acceptance is claimed here.

## Normal-browser synthetic replay

In a new in-app browser tab on the same host, Home first showed the empty-state message under **Project decisions**. I explicitly opened the synthetic trip example and accepted it to create a separate browser-tab sample. I then completed the existing synthetic Northstar agreement review through the ordinary rate-change example:

- Northstar V1 was USD 100.00/hour for four hours (USD 400.00). V2 changed it to USD 87.25/hour (USD 349.00). The V1-dependent approval remained stale/refused; a fresh V2 browser-profile approval was recorded. The mileage review stayed current.
- The receipt showed `fixture://paperless/paperless-synthetic-contractor-agreement/v2` and the exact passage: `[SYNTHETIC AMENDMENT] Northstar Demo Services changes the rate to USD 87.25 per hour for the same 4 hours, for a total of USD 349.00.` It stated that no invoice was created or sent and no provider calls occurred.
- The independent New York client meeting trip changed its fare assumption from USD 450 to USD 570 and recalculated the linked goal. Its Plans screen showed about USD 153.34/month over six months. No booking action or provider citation was present.
- Returning Home showed distinct Northstar agreement and New York trip cards with each last decision and change. The Northstar citation expanded from Home. After a real page reload, both cards and their respective values remained visible; Northstar uses the fixed browser-profile sample record, while the trip is accurately labelled a browser-tab sample.

This replay used synthetic data in a same-host in-app browser. It does not establish cross-device or installed persistence, real project/source access, a real Gmail/Calendar connection, or a finished morning-priorities brief. The private-store qualification remains blocked before OAuth setup or owner consent; the VM remained off.
