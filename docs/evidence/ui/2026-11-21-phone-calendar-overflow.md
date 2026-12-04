# Phone calendar review and fix — 2026-11-21

## Before evidence

The supplied rendered-DOM capture `<private-build-root>\handbacks\2026-11-20-overnight-review\final-phone-calendar-overflow-before.json` records a 390 CSS-pixel viewport. Its SHA-256 is `B49D15B5788F192102707B2A0A79B22A4ADC02B87E5C9B662F66B45EBFC042CD`; the paired screenshot is `final-phone-calendar-overflow-before.png`, SHA-256 `80301355F08FCCF80A05CA2AF7F46B33E1C4904A5B47BEE62FD43D5831E14EAA`.

The calendar section began at x=25 and ended at x=348 (321 px wide), but its scroll width was 401 px. The heading and calendar import actions reached x=427; the local file input reached x=359; the event selector and history card reached x=427; the proposed date/time fields reached x=414; and the “Decline proposal” action reached x=372. The history event title, plan time, source time, and location were rendered inline inside one block.

## Change

In `apps/shared/today-planning-partner.css`, calendar descendants and nested grid items can now shrink below intrinsic content width. File, date, time, and event controls are limited to their container width. At 420 CSS px and below, the import controls and decision buttons stack in one column. Calendar history facts now stack as separate rows, long provenance values wrap, and source status is shown as a distinct label. The source data, provenance, and proposal approval/cancellation logic are unchanged.

## Verification

- Guarded Commitments and Continuity TypeScript/Vite production build passed at run `f92629c3ffca448fbbf5073866e51f53`. Vite retained the existing large-chunk and ineffective dynamic-import warnings.
- The focused mounted planning suite passed **6/6** at run `97e870beb3694d2194e0e67c5ffb943a`, covering imported meeting review, local plan-time acceptance, publisher revision, and cancellation withdrawal.
- Guarded embedded artwork/source parity passed with no errors at run `80ea8d22e7a64c849d0f0b68a97765c3`.
- A distinct synthetic QA executable was built at run `282c3ca748a740f3920498ad71346867`: `<private-build-root>\outputs\nov12-luna-phonefix-qa-20261121-a64e453f\bhg-luna-phonefix-qa.exe`, size 48,675,840 bytes, SHA-256 `713A9ED490EB3C2EEF9B7581B56963BE790A75A0D77CDB2256FC9793DB4A3A5F`. It embeds Commitments `index-pO6Y6Law.js` (`A69FA5143543252FFCEEC18536F720E3D3793740D836818B462E7FF87349BF4B`) and `index-It_5UW62.css` (`EF4516A6E2B27A3E64D1B3DD06651E1A99105BCD7B84DB159CF30419C5CF6DFC`), plus Continuity `index-BMNGw93Y.js` (`085F659FAA99BEAAC333C64387C268A60B6928E5BE7C4B15431FEAAFBC536DA1`) and `index-DNubwsGr.css` (`1D0235A33262BFE60BBEF88837054F6EEDC7CF0A1AF390AFF3803C578928D8A8`).
- The final binary is serving the guarded local QA routes on `127.0.0.1:18973` with provider credentials cleared and provider dispatch disabled. `verify-local-qa.ps1` passed at guard run `4620ac8f326a47b0b393740297c4305a`: exact length/SHA checks for 172 Commitments and 7 Continuity assets, health/build identity, and fail-closed private and provider routes. No provider request was made. The service uses a new isolated T: data root and remains available for retest. Existing listener on port 18972 was left untouched.
- An independent browser retest of the exact executable SHA-256 above passed at both target widths. The calendar card/content measured 321 px at 390 CSS px and 268 px at 320 CSS px; no control overflow remained. The reviewer reported that the history visibly separated plan and publisher times and repeated synthetic import, move, accept, cancellation/reload, budget, and Continuity checks. This report arrived through the linked review task; no after-fix screenshot was retained in this workspace.

This is a synthetic development candidate, not an installed-product acceptance result. No product package was installed. This session had no approved browser-control capability; rendered after-fix measurements are from the independent reviewer. The local browser entry remains `http://127.0.0.1:18973/commitments/?view=workbench`.
