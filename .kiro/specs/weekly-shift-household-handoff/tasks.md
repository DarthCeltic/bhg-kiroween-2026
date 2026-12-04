# Weekly shift and household handoff tasks

- [x] Add the spec and map it from the `.kiro/bhg/` index.
- [x] Add strict shift/handoff types and safe v1/v2/v3 tab-state migration, including v3 plans with and without a date-scoped agreement.
- [x] Add half-open interval checks, feasible alternatives, and explicit overnight handling.
- [x] Add the shared Commitments/Continuity editor, owner responsibility status, and unsent narrow local draft.
- [x] Surface shift and handoff in Today and Week while preserving unrelated plan values.
- [x] Add fresh-sample start/dismiss actions that do not overwrite accepted/history records.
- [x] Run the focused guarded tests, rebuild both embedded apps, and review the rendered mobile/desktop flow, including saved-state recovery.
- [x] Wire the shared Commitments/Continuity planner to the broker household-plan read/write API behind the qualified-store gate; keep reopened household values in owner-session memory, strip them from tab-session writes, clear them when the owner session expires or cannot be verified, and distinguish stale-plan conflicts from unavailable write capability.
- [x] Add the typed household-plan contract, separate owner-keyed synthetic persistence candidate, and packaged broker read/write API. Writes bind the authenticated owner, store ID, latest global store revision, plan-row commit revision, plan revision, and canonical digest; success requires a post-write readback receipt. Renderer-supplied owner identity is rejected, and the plan is not stored in a generic note body. Focused synthetic persistence checks cover close/reopen, owner isolation, stale revisions, corruption, and exact readback.
- [ ] Production dependency: connect the planning UI through a qualified broker-owned key-custody/IPC interface, then qualify the installed host's SQLCipher engine, same-user isolation, backup/restore quarantine, recovery, and deletion behavior. Installed-owner acceptance must explicitly lock and relogin, then verify the same owner session and confirm protected household fields clear on lock/sign-out; the frontend sanitizer test alone does not establish this. The current candidate still reports `synthetic-only-unqualified` and `RealDataImportAllowed=false`; the unpackaged runtime remains unconfigured and has no qualified protected Continuity path.
