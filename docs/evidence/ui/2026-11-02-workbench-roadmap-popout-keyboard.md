# Workbench Roadmap popout keyboard QA

- Date: 2026-11-02
- Scope: keyboard navigation and focus return for the compact Workbench Roadmap popout.
- Browser: existing Windows Chrome window at `http://127.0.0.1:8979/commitments/?view=workbench`.
- Runtime: the page returned HTTP 200. `/healthz` reported `local-session-workbench`, `session-memory-only`, `ready-synthetic-only`, and `provider_dispatch: disabled`. The listener was a Windows/amd64 `bhg.exe` from the Go build cache. The runtime did not expose a source revision or build ID, so this evidence is limited to the observed localhost instance and does not prove commit lineage or packaged-release behavior.

## Observed interaction

1. Clicking the Roadmap card opened the large `Roadmap · all BHG workstreams` dialog.
2. Tab and Shift+Tab moved among its controls and wrapped between the first and last focusable controls, including scrolling to the last controls and back to the beginning.
3. Escape closed the dialog. The dashboard heading showed the visible focus outline after close, confirming focus return.
4. The compact dashboard returned with its session-only and provider-write-disabled status visible.

## Result and limits

Focused QA result: pass, 4/5. The live behavior matched the tested keyboard contract. The browser's reported focused-element field remained on the omnibox, so focus evidence comes from the visible focus outline and observed tab sequence. The screenshots used for visual inspection were not saved as separate evidence files. This check does not qualify P0, the signed Windows package, same-user process isolation, production storage, or provider writes. The P0 manifest and owner-review candidate were not changed, and the mapped P0 suite was not run.
