# BHG Operative Requirement Index — v0.6 DRAFT (NOT OPERATIVE)

**Date:** 2026-10-19 (revised). **Drafter:** Muse. **Review input:** Mcteague contradiction/coverage review (v0.1) + focused re-review (v0.2), 2026-10-19.
**Supersedes:** v0.4 (2026-10-19) — IDs preserved, never renumbered. v0.1–v0.4 retained.
**New in v0.6:** dispatch/recovery dossier v1 (the fence protocol, specified on paper — closure outstanding); R-018 cites the dossier; R-005/R-018 no-transmission guarantees marked conditional on the completed fence protocol; D-001 timestamp stands corrected (~17:25 EDT).

> **DRAFT — NOT OPERATIVE.** This index does not control anything yet. After explicit adoption (version + hash + adopter + date, §8), it controls the requirements it explicitly resolves. Unmapped inherited requirements remain open for disposition; no omission authorizes their removal. Unresolved or contradictory requirements block dependent work — they are never permission to invent behavior.

## How to read this index

- **Status:** `approved` = decided by the named decider. `proposed` = recommended, awaiting decision. `unresolved` = open question blocking work. `deferred` = explicitly out of scope for now, with the gate that reopens it.
- **Provenance (every row):** `owner-decided` (Owner said it), `inherited-accepted` (master v1.4 or earlier owner-accepted record), `review-recommended` (Mcteague/Astra review; the owner accepted the review's verdict, not each clause), `owner-reported` (relayed, awaiting verification). A review recommendation is never silently promoted to an owner decision.
- **Phase (every acceptance):** `paper` = specification accepted before construction. `implementation` = qualification evidence after the build gate opens. Tests may be planned now; none are run, none are represented as passed. Current executed acceptance tests: none.
- **Acceptance template:** fixture/precondition → action/fault → expected observable → forbidden effect → oracle → evidence artifact.
- **Dependencies:** `requires` = hard prerequisite (must be closed first). `relates` = informative link. Research register IDs (F01–F26) are `register` links, not build dependencies. Dependency cycles are not permitted; foundational semantics come first.
- **Source identities:** MASTER = BHG master plan v1.4 (2026-10-17). BUILD = BHG build plan v1 (2026-10-18, 42,833 bytes). HANDOFF = BHG full handoff v1.0 + Addenda A–E (2026-10-19). REVIEW = BHG Fresh Independent Review (Mcteague/Astra, 2026-10-19). REGISTER = BHG Research Closure Register (2026-10-19, F01–F26, 27 lines). RECON = build-vs-reuse recon (2026-10-18, 35,426 bytes).
- **Source manifest (immutable identities):** MASTER SHA-256 `e5381cdccae22037fe2684b78675c92bfe449d1b40ad587bf9b320ab2abcb92e` (S1–S5 assembly; S1 `2545750fb9bc618d345befb077e105f36180d99956106d71bcaa9bc07a578e73`, S2 `2926351f539319af7298bc027b4a046f4b6cd13a45e3bbeabf6a1dac00f253c1`, S3 `1dc1209aaa901aa6dd835d7c641816930b622e591a18b5524e30e3fae3bc8f26`, S4 `dfc179fd2c159f26a38ed1b212b45f240ae3085256f899d536302e692e6626ec`, S5 `999b0d0950727510b4d4f91ff949d0099dd6523ba2914fb2e7a45c08e469be40`). BUILD/HANDOFF/REVIEW/REGISTER/RECON: local files `~/workspace/your_files/` — full digests computed at adoption (§8). An abbreviated hash is a visual label, not the artifact identity.

**Scope note (per Mcteague 2026-10-19):** the register identifies work needed to *close* the research — the gaps are not closed. Targeted research is legitimate wherever a requirement lacks evidence or an unresolved API/security/licensing/contest question blocks a decision. Broad competitor hunting is stopped.

---

## A. Architecture

### R-001 — Go core + Vite (React/TypeScript) UI
- **Statement:** BHG is built as a Go core with a Vite/React/TypeScript UI.
- **Source:** BUILD §3; owner decision 2026-10-18.
- **Status:** approved. **Provenance:** owner-decided. **P0:** yes. **Requires:** none. **Relates:** R-002, R-021.
- **Acceptance (paper):** stack named with version pins; no second stack without an index amendment. **(implementation):** `go build` produces one binary; the Vite app builds; a smoke test hits a versioned API route and renders. Presence of a `go.mod` alone is not acceptance.
- **Register:** F21 (adapter/driver/build recipe still open).

### R-002 — Single binary, versioned local API, browser-first desktop
- **Statement:** One Go binary serves the UI via `go:embed` and exposes a versioned local HTTP API (`/v1/…`). Desktop is browser-first localhost. MCP exclusion from P0 is **proposed, pending owner adoption** (see R-037) — it is not an owner decision yet.
- **Source:** BUILD §3; owner decision 2026-10-18 (architecture); REVIEW F15 (MCP deferral proposal).
- **Supersedes:** v0.1's "scoped MCP" in P0; v0.2's owner-decided labeling of the MCP exclusion (corrected v0.3).
- **Status:** approved (architecture). **Provenance:** owner-decided (architecture); the MCP exclusion is proposed, pending owner adoption. **P0:** yes. **Requires:** R-001. **Relates:** R-033, R-037.
- **Acceptance (paper):** route table with auth requirements per route. **(implementation):** authorized callers reach records/receipts/grants; unauthorized origin/session is denied; `/v1/` versioning enforced. "Routes respond" is not acceptance.
- **Register:** F12 (now covered by R-033).

### R-003a — SQLite is the store (inherited)
- **Statement:** SQLite is the P0 store.
- **Source:** MASTER (S3 architecture diff); BUILD §13.
- **Status:** approved. **Provenance:** inherited-accepted. **P0:** yes. **Requires:** none.
- **Acceptance (paper):** store named; the six-table sketch is a proposal, not a completeness proof (see R-015).

### R-003b — Durability settings are pinned; the claim stays narrow (proposed)
- **Statement:** WAL alone does not establish power-loss durability. Exact synchronous settings, journal mode, and storage assumptions are pinned; process-crash and power-loss claims are stated and tested as separate classes.
- **Source:** REVIEW "fresh review adds" #7.
- **Status:** proposed. **Provenance:** review-recommended. **P0:** yes. **Requires:** R-003a. **Relates:** DC-03 (Annex H).
- **Acceptance (paper):** settings table + per-fault-class claim matrix. **(implementation):** fault-injection receipts per class.
- **Register:** F07.

### R-004 — Phones are Phase 4 (deferred)
- **Statement:** Phones reuse the React codebase via Capacitor over home LAN — Phase 4 only, after Dec 4. Gate: core + PayPal app shipped and judged.
- **Source:** BUILD §3; owner build order 2026-10-18.
- **Status:** approved (deferral). **Provenance:** owner-decided. **P0:** no. **Requires:** core + PayPal app. **Relates:** R-038.
- **Acceptance (paper):** phase gate written. **(implementation):** no enabled/supported mobile capability before its gate. (Shared responsive web code supporting mobile viewports does not open Phase 4.)
- **Register:** F16 (per-person custody gate).

### R-037 — MCP exclusion from P0 is proposed, pending owner adoption (deferred)
- **Statement:** Proposed: no MCP endpoint in P0. MCP enters only through an explicit later gate with client/purpose/authority qualification: separate read/propose/disclose/approve authority tests and purpose isolation.
- **Source:** REVIEW F15; IDX-02 correction; v0.2 re-review correction 1.
- **Supersedes:** v0.1's contradictory MCP dispositions; v0.2's review-recommended labeling presented as settled.
- **Status:** proposed (P0 exclusion). **Provenance:** review-recommended; **pending owner adoption — do not assign MCP construction or claim the owner already decided its exclusion.** Owner adoption can approve this proposed exclusion explicitly; no additional technical research is necessary to propose it. **P0:** no. **Requires:** owner adoption decision to confirm. **Relates:** R-002, R-029, R-033.
- **Acceptance (paper):** deferral recorded; reopening requires the F15 qualification set. **(implementation):** no MCP listener in P0 builds.
- **Register:** F15.

### R-038 — First build stays single-owner (inherited)
- **Statement:** The first-build scope stays single-owner. The P0 part of key custody is a per-user secret-storage default and test obligation; multi-adult identity, keys, inference control, and household exit remain Family gates.
- **Source:** MASTER "Current scope, precedence and approval boundaries" #7.
- **Status:** approved. **Provenance:** inherited-accepted. **P0:** yes. **Requires:** none. **Relates:** DC-04 (Annex H).
- **Acceptance (paper):** scope statement in the build assignment. **(implementation):** no multi-user household UI in P0.
- **Note:** v0.1's R-029 wrongly reopened this as wholly undecided. Windows-first, stateless transport, and MCP disposition are separate questions (R-029); single-owner is settled.

---

## B. Authority and evidence

### R-005 — Amendment kills approval (inherited)
- **Statement:** When the terms behind an approval change, the approval is invalidated before any dispatch (law #15). **Queued-revocation stop path (v0.5):** terminal consumption is historical single-use accounting, not permanent current permission — authorization validity and execution eligibility are tracked separately. An amendment or revocation arriving while the operation is *consumed but queued* (or claimed but not yet transmitted) blocks dispatch without making the spent approval reusable. The final invalidation decision is serialized against the dispatch claim. Five cases are distinguished: (1) before consumption — approval revoked/invalidated, no operation; (2) consumed/queued — dispatch blocked, approval stays spent; (3) claimed but not transmitted — claim invalidated, no transmission; (4) potentially transmitted — honest outcome is uncertain, reconciliation only; (5) provider acknowledged — post-dispatch race rules (R-012). Cancellation can guarantee no transmission only in cases 1–3 — **conditional on the completed fence protocol** (dispatch & recovery dossier v1; closure outstanding per R-018).
- **Source:** MASTER; BUILD §16; v0.4 delta review fix 2; v0.5 follow-up (conditional guarantees).
- **Status:** approved. **Provenance:** inherited-accepted. **P0:** yes. **Requires:** R-015 (identity semantics first). **Relates:** R-017, R-018, R-012.
- **Acceptance (paper):** invalidation predicate with scope, effective-time, and race semantics. **(implementation):** matrix — amendment before/after dispatch, effective-date changes, overlapping amendments — each blocks or reconciles correctly; no silent dispatch on stale terms.
- **Register:** F03, F05.

### R-006 — Provenance is not truth
- **Statement:** BHG keeps approvals tied to current, source-linked terms, shows why an action is permitted, and verifies the result — or keeps the uncertainty visible. Provenance/hash/citation alone does not establish a claim's truth; each verification method states what it actually establishes.
- **Source:** HANDOFF Addendum A1 (Mcteague correction, owner-accepted 2026-10-19).
- **Supersedes:** BUILD's "the memory behind it was true" wording.
- **Status:** approved. **Provenance:** owner-decided (accepted correction). **P0:** yes. **Requires:** none. **Relates:** R-025.
- **Acceptance (paper):** no UI copy or doc claims truth from provenance alone. **(implementation):** verification methods labeled with their established facts; uncertainty states reachable. (This does not ban stating verified deterministic facts.)
- **Register:** F19.

### R-007 — Uncertainty is an operational endpoint
- **Statement:** When the provider contract cannot settle an outcome, BHG records durable UNKNOWN with operation identity, what was attempted, last observation, what could resolve it, and safe next steps. The demo is not rewarded for guessing.
- **Source:** BUILD §4 demo-as-spec (owner-reviewed 2026-10-18/19).
- **Status:** approved. **Provenance:** owner-decided. **P0:** yes. **Requires:** R-015. **Relates:** R-036.
- **Acceptance (paper):** UNKNOWN record schema with the five fields. **(implementation):** stuck-UNKNOWN case present with all fields; unresolved-case age tracked; zero/ambiguous invoice matches never trigger blind retry.
- **Register:** F08, F09.

### R-008 — Opt-in doctrine: six gates
- **Statement:** A capability is executable only when ALL hold: (1) adapter + exact operation implemented and qualified; (2) connected account has provider permission; (3) approver has authority over the account/action; (4) capability enabled for that user/workspace (opt-in); (5) the particular action has required approval bound to scope + current evidence; (6) durable execution/reconciliation path ready. Opt-in is not approval of any action. Standing authority is a separate, explicit, bounded policy feature.
- **Source:** HANDOFF Addendum D (owner-adopted 2026-10-19).
- **Status:** approved. **Provenance:** owner-decided. **P0:** yes. **Requires:** none. **Relates:** R-009 series, R-010 series.
- **Acceptance (paper):** per-operation gate matrix. **(implementation):** a disabled gate blocks dispatch in tests.
- **Register:** F06, F11.

### R-009 — Operations are distinct and separately approved (parent)
- **Statement:** Draft-create, send, record-payment, and capture are distinct operations, each needing its own approval. They are **not** a mandatory four-step lifecycle. Naming an operation in this index does not obligate shipping it. Draft-only is the P0 baseline.
- **Source:** HANDOFF Addenda C + D (owner-adopted 2026-10-19); IDX-06 correction.
- **Supersedes:** v0.1's "four states / four approvals" serial framing; BUILD §12.4/ACT-006 payment-shaped test (replaced by C-A draft-create).
- **Status:** approved. **Provenance:** owner-decided. **P0:** yes (draft-create); others gated. **Requires:** R-008. **Relates:** R-009a–d, R-010a–b.
- **Acceptance (paper):** operation matrix (child rows). **(implementation):** each shipped operation independently gated.

### R-009a — Draft-create (baseline, planned P0 inclusion)
- **Statement:** Creating a provider-side draft is a real side effect (a provider resource comes into existence), even though it notifies and charges nothing. Distinguish the **local preview** (no provider contact) from **provider draft creation**. Readback validates provider identity + approved draft fields; terminal states: verified / mismatch / unresolved. Empty search is not proof of failure.
- **Source:** HANDOFF Addendum C-A; PayPal invoicing v2 `POST /v2/invoicing/invoices`.
- **Status:** approved. **Provenance:** owner-decided. **P0:** yes. **Requires:** R-009, R-010a. **Relates:** R-036.
- **Acceptance (paper):** matrix row — purpose, endpoint, local/remote preconditions, approver, binding, expected side effect, readback, unknown-outcome handling; planned P0 inclusion: yes; implemented: no; qualified: no. **(implementation):** draft-create/readback round-trip in sandbox; mismatch → manual review, never false success.
- **Register:** F08.
- **Execution status (whole document):** nothing here has shipped, been implemented, or been qualified. "Planned P0 inclusion" is a scope statement, not a build claim.

### R-009b — Send (gated, not in baseline)
- **Statement:** Sending (`POST /v2/invoicing/invoices/{id}/send`) is an outward act needing its own decision and approval. A signed local approval cannot prevent remote edits between read and send — the provider precondition must be established or the stronger guarantee explicitly withheld.
- **Source:** HANDOFF Addendum D; REVIEW A10.
- **Status:** deferred (optional-send gate). **Provenance:** owner-decided (deferral); review-recommended (precondition). **P0:** no. **Requires:** R-009a, R-010b. **Relates:** F11.
- **Acceptance (paper):** matrix row; planned P0 inclusion: no; implemented: no; qualified: no — until the send gate is qualified. **(implementation):** —
- **Register:** F11.

### R-009c — Record-payment (gated; records against an eligible invoice)
- **Statement:** Recording a payment (`POST /v2/invoicing/invoices/{id}/payments`, per the official endpoint documentation checked 2026-10-19) records a payment against an eligible invoice; the resulting payment status (PAID vs PARTIALLY_PAID) follows the provider contract and the remaining balance. It does not itself establish that BHG charged the payer, and it is not a generic draft-to-paid operation. Exact permitted prior invoice states are part of this optional capability's qualification.
- **Source:** HANDOFF Addendum D; https://developer.paypal.com/api/invoicing/v2/invoices-payments (read 2026-10-19; no endpoint executed); v0.2 re-review correction 4.
- **Supersedes:** v0.2's "marks a draft paid" phrasing.
- **Status:** deferred. **Provenance:** owner-decided. **P0:** no. **Requires:** R-009a.
- **Acceptance (paper):** matrix row; planned P0 inclusion: no; implemented: no; qualified: no.
- **Register:** F11.

### R-009d — Capture (not selected)
- **Statement:** Collecting money is the separate Orders flow (create → payer confirms → capture). A merchant opt-in never replaces payer authorization. Not selected for the contest builds.
- **Source:** HANDOFF Addendum D.
- **Status:** deferred. **Provenance:** owner-decided. **P0:** no. **Requires:** —.
- **Acceptance (paper):** matrix row; planned P0 inclusion: no; implemented: no; qualified: no.

### R-010 — Approval envelopes bind the action (parent, inherited core)
- **Statement:** Immediately before dispatch, the executor verifies the approval binding; stale versions or missing fields are deny (MASTER §10.3 I4). Recipient/account/environment swaps cannot inherit earlier permission even if the total is unchanged (I5).
- **Source:** MASTER §10.3 I4, I5.
- **Status:** approved. **Provenance:** inherited-accepted. **P0:** yes. **Requires:** DC-01 (Annex H). **Relates:** R-010a–b, R-018.
- **Acceptance (paper):** envelope schema per operation type. **(implementation):** swap tests (recipient, currency, account, environment) all deny.

### R-010a — Create envelope (proposed detail)
- **Statement:** the immutable logical operation ID is **reserved when the proposal/envelope is created** — before approval. The approval commits to those exact bytes, including that ID. Consumption atomically creates the operation **reusing the reserved ID**; the approved envelope is never changed or rehashed to insert a later-generated identity. A create approval binds: reserved local logical operation ID, account/environment, recipient, and the exact approved payload, evidence versions, policy versions, expiry, and nonce. It cannot bind a provider-assigned resource ID that does not exist yet (that attaches after provider creation, R-010b). The canonical outbound bytes/fields committed are specified; transport secrets and regenerating auth fields are never bound.
- **Source:** BUILD §20 C-C; IDX-07 correction; v0.4 delta review fix 1.
- **Supersedes:** v0.4's "op_id generated at consumption" (contradicted the binding requirement).
- **Status:** proposed. **Provenance:** review-recommended. **P0:** yes. **Requires:** R-010, DC-01. **Relates:** R-009a, R-018.
- **Acceptance (paper):** field list of the canonical bytes; ID reservation procedure. **(implementation):** byte-level binding demonstrated; propose ID A → approve bytes binding A → consume creates operation A; duplicate consumption returns the same logical outcome or refusal, never a new identity B under the old approval; recipient/currency/account/environment swaps denied.
- **Register:** F06.

### R-010b — Subsequent-operation envelope (proposed detail)
- **Statement:** Send/record-payment/capture approvals additionally bind the provider resource ID returned at creation, plus the same fields as R-010a.
- **Source:** BUILD §20 C-C; IDX-07 correction.
- **Status:** proposed. **Provenance:** review-recommended. **P0:** no (gated ops). **Requires:** R-010a. **Relates:** R-009b–d.
- **Acceptance (paper):** field list. **(implementation):** replaying a create approval as a send is denied.

### R-011 — Idempotency is unestablished, not assumed (proposed)
- **Statement:** `PayPal-Request-Id` is not listed for invoice-create; retry is not a new operation. A durable internal operation ID is required; "single effect" cannot be unconditional.
- **Source:** BUILD §20 C-B.
- **Status:** proposed. **Provenance:** review-recommended. **P0:** yes. **Requires:** R-010a. **Relates:** R-018.
- **Acceptance (paper):** idempotency model per operation. **(implementation):** duplicate submissions collapse to one logical operation or explicit UNKNOWN.
- **Register:** F06, F08.

### R-012 — Revocation race: record, reconcile, compensate separately
- **Statement:** After dispatch, revocation cannot guarantee the provider stopped. Record the race, reconcile the outcome, and approve compensation as its own action. Storage-fault behavior follows DC-03: failed revocation commits are visible failures; dispatch pauses; restart stays paused until authority uncertainty resolves. Build task T4.6 owns the shared storage-fault pause (failed/uncertain approval, revocation, and receipt commits) as inherited scope.
- **Source:** BUILD §20 C-D; MASTER DC-03 (Annex H); v0.4 delta review fix 4.
- **Status:** proposed (review detail); inherited core approved. **Provenance:** review-recommended + inherited-accepted. **P0:** yes. **Requires:** R-007. **Relates:** R-036.
- **Acceptance (paper):** race matrix. **(implementation):** ADV-001 shows post-dispatch revocation → reconciliation, never silent success; no false-success regression.
- **Register:** F09.

### R-013 — Temporal history is reconstructible (proposed)
- **Statement:** Append-only correction events / versioned intervals reconstruct what BHG knew at a prior time. Transitive derivation: every descendant of a corrected assertion gets an explicit outcome — stale, recomputed, still-supported, or unresolved — with a propagation watermark; authority invalidation is immediate. Covers bounded amendments where the original resumes afterward, retractions with independent termination, and "valid then / known then" vs "valid then / known now."
- **Source:** BUILD §20 C-E; REVIEW F05; IDX-09 correction.
- **Status:** proposed. **Provenance:** review-recommended. **P0:** yes. **Requires:** R-015. **Relates:** R-005.
- **Acceptance (paper):** interval + derivation semantics. **(implementation):** prior-knowledge queries; paper diamond trace with independent support and restart between invalidation/recompute; golden before/within/after amendment periods.
- **Register:** F05.

### R-014 — Receipts carry a hash commitment contract (proposed)
- **Statement:** A canonical event/hash commitment contract defines what a receipt proves. An approval links the assertion it was granted on. Verification must reject tampering/forgery and must distinguish local claims from provider observations.
- **Source:** BUILD §20 C-F; IDX-11 correction.
- **Status:** proposed. **Provenance:** review-recommended. **P0:** yes. **Requires:** none. **Relates:** R-036.
- **Acceptance (paper):** commitment contract. **(implementation):** forged/tampered receipts rejected; local-vs-provider provenance labeled.
- **Register:** F09, F17.

### R-015 — Semantic contract before table count (inherited core)
- **Statement:** Content blobs, acquisition events, assertions, qualification events, derivation dependencies, approvals, logical operations, attempts, and observations are specified as queryable distinctions first. Content identity ≠ acquisition ≠ acceptance: identical bytes from different origins, times, or permissions are distinguishable; candidate-vs-accepted promotion is explicit. "Six tables" was a proposal, never a completeness proof.
- **Source:** MASTER §5 (preferred internal entities); BUILD §13; REVIEW "freeze semantic contracts."
- **Status:** approved (core). **Provenance:** inherited-accepted. **P0:** yes. **Requires:** none. **Relates:** R-013, R-032.
- **Acceptance (paper):** entity/field contract. **(implementation):** identical-byte/different-origin truth tables; required-fact and opposition sets survive compression or produce explicit insufficiency (F04 compression completeness).
- **Register:** F02, F04.

### R-016 — Authority lookup is structured, not ranked (proposed)
- **Statement:** Action-eligibility uses explicit scoped agreement/time/actor authority queries. Lexical/semantic search is discovery only. A valid amendment below top-k must still block obsolete terms; a faithfully cited context packet must not drop a date exception, cap, or contrary evidence under compression or budget pressure.
- **Source:** REVIEW #2; IDX-09 correction.
- **Status:** proposed. **Provenance:** review-recommended. **P0:** yes. **Requires:** R-015. **Relates:** R-005.
- **Acceptance (paper):** authority query spec. **(implementation):** distractor/top-k/budget evals cannot hide applicable authority; compression eval keeps required facts or reports insufficiency.
- **Register:** F04.

### R-017 — Evidence frontier and pending-import rule (proposed)
- **Statement:** Dispatch requires a defined evidence frontier: relevant pending import blocks stale dispatch; unrelated import does not. A new amendment cannot bypass an unchanged dependency hash while awaiting extraction.
- **Source:** REVIEW #1.
- **Status:** proposed. **Provenance:** review-recommended. **P0:** yes. **Requires:** R-015. **Relates:** R-005 (informative; the R-005↔R-017 cycle is broken — R-005 requires R-015, R-017 relates to R-005).
- **Acceptance (paper):** frontier + pending-import predicate. **(implementation):** stored-but-unextracted relevant amendment blocks the old approval; unrelated import does not.
- **Register:** F03.

### R-018 — Atomic single-use plus dispatcher ownership and fencing (proposed)
- **Statement:** Consuming an approval and creating the operation is one unbreakable step (linearization point defined), reusing the ID reserved at proposal (R-010a). Exactly one qualified dispatcher exists across tabs, processes, and restarts. **Fencing:** a lease is not a fence. Lease expiry alone never authorizes a second POST: worker exclusion is enforced at a serialized network-entry boundary — only the holder of a live, fenced transmission token may transmit, and the token is invalidated before any replacement is issued. A paused original worker that resumes finds its token dead and must re-qualify; it cannot transmit on the old token. **Recovery classification:** once transmission *may* have happened, the attempt is classified potentially-transmitted and only UNKNOWN/reconciliation applies until provider-specific evidence permits further action — a generic lease or a UNIQUE operation row cannot establish external exactly-once behavior. Crash after provider success but before local save returns unresolved, never a fresh blind POST. Stale snapshots force fresh full evaluation. Locally authorized/in-flight is distinguished from provider acknowledgment.
- **Mechanism (v0.6):** specified in the **dispatch & recovery dossier v1** (`bhg-dispatch-recovery-dossier-2026-10-19.md`): the Gate (`internal/execution/gate`) is the sole network transmitter; monotonic persisted epoch; single-use tokens; the three pause-point A/B trace; the no-transmission/UNKNOWN boundary (attempt log as source of truth); reconcile-before-retry; restart recovery. **Closure is explicitly outstanding:** the dossier is specified-but-unproven until its paper trace is reviewed and its implementation tests pass. No "guaranteed no transmission" claim is made without the conditional below.
- **Source:** REVIEW #3; IDX-09 correction; MASTER DC-02 (Annex H); v0.4 delta review fix 3; v0.5 follow-up (mechanism specified).
- **Status:** proposed. **Provenance:** review-recommended (+ inherited DC-02 core). **P0:** yes. **Requires:** R-010, R-010a, R-011. **Relates:** R-012, R-005.
- **Acceptance (paper):** linearization point + fencing protocol + recovery classification + dossier §3 trace reviewable. **(implementation):** dossier §6 test list: six kill-points, takeover race, invalidation at each pause point, slow-send fencing chaos.
- **Register:** F06.

### R-019 — Restore starts quarantined (proposed)
- **Statement:** Restore begins with dispatch disabled/quarantined. Checksums prove integrity, not freshness: an old valid archive — including a deliberately mixed-generation database/attachment/policy set — must not revive queued, spent, or revoked authority. Missing original evidence cannot appear as verified source evidence.
- **Source:** REVIEW #4; MASTER DC-02 (Annex H).
- **Status:** proposed. **Provenance:** review-recommended. **P0:** yes (restore is a feature gate). **Requires:** R-013. **Relates:** R-032.
- **Acceptance (paper):** quarantine entry/exit rules. **(implementation):** pre-revocation archive cannot dispatch; mixed-generation restore is rejected or opens restricted.
- **Register:** F10.

### R-020 — Effective remote context is purpose-scoped and disclosed (proposed)
- **Statement:** The effective context disclosed to any model is purpose-scoped, and its lineage is disclosed. Reusing a remote conversation handle must not carry information from another purpose.
- **Source:** REVIEW #5 (S03).
- **Status:** proposed. **Provenance:** review-recommended. **P0:** yes. **Requires:** R-021. **Relates:** R-029 (stateless-transport question).
- **Note (IDX-03):** the required outcome is separated from the implementation. "Stateless requests" is the recommended implementation and remains an owner decision under R-029; it is not approved here.
- **Acceptance (paper):** context-lineage disclosure spec. **(implementation):** cross-purpose continuation refused in tests.
- **Register:** F13.

### R-032 — Erasure and searchable projection lifecycle
- **Inherited-accepted core (binding independent of this index's adoption):** MASTER §§5.3–5.4 and §15.3 cases 8–9 establish the source-deletion/tombstone contract and the erasure obligations on the master's side. That source contract remains binding; this row's proposed details refine it, they do not replace it.
- **Proposed refinements:** deletion is a first-class lifecycle — deleting a source removes its marker from source reads, search, summaries, context, and new exports; restore respects deletion manifests; corrected/rebuilt projections preserve permissions and currentness and cannot resurrect deleted text. Index rebuilds are versioned; interrupted rebuilds cannot serve stale-permission results. Synthetic-only and private-vault limitations, and backup/physical/remote-erasure limits, are declared. This explicitly supersedes the older build-plan "never deleted" source rule, which is reversed here.
- **Source:** MASTER §§5.3–5.4, §15.3 cases 8–9 (inherited); REVIEW S06/E08 (proposed refinements); IDX-09 correction (F14 was wholly uncovered).
- **Status:** inherited-accepted core + proposed refinements. **Provenance:** inherited-accepted (core); review-recommended (refinements). **P0:** yes (projection integrity); private-vault erasure is a later gate. **Requires:** R-015. **Relates:** R-019.
- **Acceptance (paper):** deletion/tombstone/index lifecycle contract. **(implementation):** delete-unique-marker test across reads/search/summaries/exports; restore honors manifests.
- **Register:** F14.

### R-033 — Local trust contract (proposed)
- **Statement:** Owner bootstrap, authenticated source reads, server-held sessions, lock/restart invalidation, Host/Origin/CSRF checks (including missing/null Origin), IPv4/IPv6 loopback binding, and sibling-port/cookie isolation are specified. Hostile origin, replayed owner role, absent/expired/stale sessions, and sibling-port access cannot read sources or grant actions. No unsupported listener exposure. Unauthorized *read* is a release failure, not only unauthorized dispatch.
- **Source:** REVIEW S01; MASTER §13.2; IDX-09 correction (F12 had no operative statement).
- **Status:** proposed. **Provenance:** review-recommended. **P0:** yes. **Requires:** R-002. **Relates:** R-037.
- **Acceptance (paper):** trust contract. **(implementation):** positive authorized bootstrap plus rejection cases: replay, forged role, bad sessions, hostile Host, sibling-port/foreign/missing/null Origin on records, receipts, grants, execution.
- **Register:** F12.

### R-036 — Operation vs observation states; readback authority (proposed)
- **Statement:** Historical operation success, current remote resource state, approval validity, and reconciliation access are four distinct things. Confirmed creation followed by later remote editing/deletion is reconciled, never rewritten as safe-to-retry failure. Old cached data restamped as new cannot authorize mutation; late-arriving older observations do not overwrite newer evidence. Expired write approval permits only the authorized readback policy — which is defined here, not assumed: [readback policy to be specified; proposed default = the approver may read the operation they approved, nothing wider].
- **Source:** REVIEW A09/A11; MASTER §10.2; IDX-09 correction.
- **Status:** proposed. **Provenance:** review-recommended. **P0:** yes. **Requires:** R-007, R-014. **Relates:** R-009a, R-012.
- **Acceptance (paper):** state model + readback authority policy. **(implementation):** expire-write/revoke-connector/restore-read cases; out-of-order observation cases.
- **Register:** F09.

---

## C. Delivery, scope, and evaluation

### R-021 — Judge path: zero paid model-service fees, both sides (DECIDED constraint; proposed implementation)
- **Constraint:** no paid model-service account or fee is required of judges, and no inference fee is charged to the owner. "Zero" means zero *required paid model-service fees*. Local hardware, electricity, downloads, and hosting are different costs and are budgeted separately. Free credits alone do not establish durable zero-fee availability through judging.
- **Owner exchange (verbatim, 2026-10-19 ~16:01 EDT):** Muse: "when you say 'no paid API' — do you mean the judges must pay nothing, you must spend nothing, or both?" Owner: "It's both by user preference."
- **Source:** BUILD §9 ("no paid API" — Muse-drafted, ambiguous, now superseded as a constraint source); owner decision above.
- **Status:** approved (constraint). **Provenance:** owner-decided. **P0:** yes. **Requires:** paper — judge bill of materials (REGISTER F20 tracks this research; the register ID is a closure link, not a build dependency). **Relates:** R-020, R-035.
- **Proposed implementation:** pinned local model + documented cold-start recipe, reproducible by an unfamiliar operator on a defined supported machine through Dec 15; deterministic replay supplements, never replaces, the live AI path. The constraint does not by itself select a local model — that selection is proposed, pending F20. Hardware/runtime floor and model-load-failure behavior are specified. Proposed: on model-load failure, degrade to deterministic replay for explanation/inspection with the failure visible — and record model unavailability as a **failed/blocked live-path check**, never as a qualifying demo success.
- **Cut rule (v0.5):** once a qualified zero-fee primary live route is selected and decided, it cannot be cut without a qualified replacement. Optional *additional* models are cuttable; the primary live route is not. Deterministic replay is never the live route.
- **Acceptance (paper):** supported machine/resource/support definition; cost interpretation; cold-start recipe; named primary live route. **(implementation):** unfamiliar-operator run; frozen artifact intact after later-app work (see R-035).
- **Register:** F20, F26.
- **Note (IDX-05):** no paid API calls or spending are authorized by this review or index.

### R-022 — Oct 30 is a rules-and-readiness gate
- **Statement:** October 30 is the Kiroween rules + readiness checkpoint. The date alone does not authorize construction. The go/no-go checklist covers: Oct 29 source/rules refresh, the existing DV2 readiness condition (MASTER precedence #2, restored — v0.1 dropped it), Oct 30 official opening and eligibility/originality review, license clearance, and adoption of this index.
- **Source:** MASTER precedence #2; REVIEW; IDX-12 correction.
- **Status:** approved. **Provenance:** owner-decided + inherited-accepted. **P0:** n/a (gate). **Requires:** the go/no-go decision itself (paper). **Research/closure:** REGISTER F23 tracks the rules/eligibility research. **Relates:** R-030.
- **Acceptance (paper):** signed go/no-go checklist before any build task is assigned.
- **Register:** F23, F01.

### R-023 — Nov 11 internal submission buffer (restored)
- **Statement:** Internal submission target is November 11, holding one buffer day before the PayPal deadline (Nov 12, 3pm ET). Internal freeze Nov 10–11.
- **Source:** original plan (predates the drift); REVIEW D07 regression note.
- **Supersedes:** any schedule placing submission on Nov 12.
- **Status:** approved. **Provenance:** inherited-accepted (restored per IDX-12; v0.1 wrongly downgraded it to proposed). **P0:** yes. **Requires:** paper — capacity plan with cut triggers (REGISTER F24 tracks it; the register ID is a closure link, not a build dependency). **Relates:** R-022.
- **Acceptance (paper):** schedule shows the Nov 11 milestone with cut triggers.
- **Register:** F24.

### R-024 — Family / Dream / Watch are conditional (proposed)
- **Statement:** Family, Dream, and broad Watch enter only after written prerequisites and the second-app proof (Continuity). They are not silent November obligations. DC-05/DC-06 safeguards are retained as deferred rows (Annex H), not P0 functionality.
- **Source:** REVIEW D09.
- **Status:** proposed. **Provenance:** review-recommended. **P0:** no. **Requires:** core + Continuity proven. **Relates:** R-037.
- **Acceptance (paper):** per-app prerequisite checklists. **(implementation):** no Family/Dream/Watch code before gates.
- **Register:** F25, F16.

### R-025 — Determinence is measured separately (adopted measures; eval contract proposed)
- **Statement:** Determinence is evaluated as separate measures — source fidelity, correction propagation, permission compliance, stale-authority refusal, appropriate uncertainty, user effort. No aggregate score acts as permission to act.
- **Source:** HANDOFF Addendum B7 (owner-adopted 2026-10-19).
- **Status:** approved (measures). **Provenance:** owner-decided. **P0:** yes (eval). **Requires:** none. **Relates:** R-034.
- **Acceptance:** see R-034 for the eval contract. Reporting six numbers without datasets, denominators, thresholds, and gates is not acceptance (IDX-11).
- **Register:** F17, F18, F19.

### R-034 — Evaluation contract: manifest annex
- **Inherited-accepted core (binding independent of this index's adoption):** the balanced 50-case P0 selection (retained unless changed with coverage justification), MASTER v1.1 §10 release gates, and DC-07's wrong-proposal/mistaken-approval obligations with UI-review consequences (Annex H). These remain binding; the manifest structure below organizes them, it does not replace them.
- **Proposed refinements:** a controlling requirement-to-hazard-to-case-to-oracle manifest as an operative annex: every retained invariant has an independent expected/observed oracle, tested build identity, mandatory failure outcomes, and disposition; gold labels independent with ambiguity-preserving adjudication; scenario-family holdouts; fixture version freezing; attempted/abstention denominators; paired pressure controls; upkeep effort; simple manual baselines; model-value ablation. Honest NOT_TESTED state throughout. Zero-tolerance release blockers preserved.
- **Source:** MASTER v1.1 §10, DC-07 (inherited); REVIEW E01–E03/E09/E10/E13/E14, A13, D08 (proposed refinements); IDX-09 correction.
- **Status:** inherited-accepted core + proposed refinements. **Provenance:** inherited-accepted (core); review-recommended (refinements). **P0:** yes. **Requires:** R-025. **Relates:** R-014.
- **Acceptance (paper):** manifest annex exists with the above elements; every F17–F19 obligation mapped. **(implementation):** executed per the manifest after the gate.
- **Register:** F17, F18, F19.

### R-035 — Frozen release, profile, dependencies, judge access
- **Inherited-accepted core (binding independent of this index's adoption):** MASTER v1.1 §3 "Frozen contest snapshots" and §19 establish the frozen-release obligation and the public functional-build / judging snapshot requirements. Those remain binding; the contract below implements them.
- **Proposed refinements:** a frozen contest artifact with isolated profile/data, pinned source/artifact/model/runtime/schema/fixtures, retrievable dependencies, and a credential-maintenance contract, preserved through judging (Dec 15). An untouched frozen artifact opens its separate profile after later-app (Kiroween) work; authorized access repair is distinguished from source changes. Release maintainer and honest limits recorded; no implicit paid fallback or substantive release rewrites.
- **Source:** MASTER v1.1 §3, §19 (inherited); REVIEW D10 (proposed refinements); IDX-09 correction.
- **Status:** inherited-accepted core + proposed refinements. **Provenance:** inherited-accepted (core); review-recommended (refinements). **P0:** yes. **Requires:** R-021. **Relates:** R-022.
- **Acceptance (paper):** freeze + maintenance contract. **(implementation):** frozen artifact opens clean after later migrations; dependencies retrievable.
- **Register:** F26.

### R-026 — Paper trail is evidence, not ownership
- **Statement:** Dated records support provenance; they do not grant ownership or patentability of the define/read/declare triple. Copyright protects expression, not ideas; patents need qualified review.
- **Source:** HANDOFF Addendum A2 (owner-accepted 2026-10-19).
- **Status:** approved. **Provenance:** owner-decided. **P0:** n/a (legal posture). **Requires:** none.
- **Acceptance (paper):** no doc claims ownership-by-documentation.

### R-027 — License mechanics evaluated honestly; file-level clearance required
- **Statement:** License choice is evaluated on actual mechanics (AGPL's defense is the §13 source obligation, not a cloning ban; Apache-2.0 has real conditions §§2–6 and no trademark grant). Before any reuse: pinned file-level inventory (URL, immutable commit, exact files, license + notices, dependencies/assets, integration method, contest prior-work status). Repo-level license checks are not clearance.
- **Source:** HANDOFF Addenda A3, A4 (owner-accepted 2026-10-19).
- **Status:** approved (as evaluation criteria). **Provenance:** owner-decided. **P0:** n/a. **Requires:** none. **Relates:** R-028, R-031.
- **Acceptance (paper):** inventory template exists. **(implementation):** completed inventory before intake.
- **Register:** F22. *(IDX-12: v0.1's "F03 (B3/B4)" mapping was a typo — F03 is the evidence-frontier track. Corrected.)*

---

## D. Explicitly undecided

### R-028 — License: AGPL-3.0 vs Apache-2.0 (unresolved)
- **Statement:** which public license BHG ships under. Due before Oct 30.
- **Options under review:** (a) AGPL-3.0 — strongest deterrent to closed capture via §13 source obligation; permits compliant forks and commercial use (it deters *closed* capture, not competition). (b) Apache-2.0 — widest adoption, real conditions (§§2–6), no trademark grant; no network-copyleft protection. Adoption compatibility varies by host/judge policy — verify against the specific deployment and judging hosts' published policies before selecting; no unsupported claim is made here about any host's stance. License choice and contest originality are separate checks; selecting a license does not itself settle originality. Consequences for the pinned inventory (R-027) differ per option.
- **Source:** open since MASTER; HANDOFF §9.
- **Status:** unresolved. **Provenance:** —. **P0:** yes (blocks intake). **Requires:** R-027 inventory. **Decider:** owner.
- **Acceptance:** one license named with rationale; inventory complete.
- **Register:** F22.

### R-029 — Remaining P0 scope questions (unresolved)
- **Statement:** (a) Windows-first for P0, or portable-from-day-one? (b) Stateless model transport, or scoped stateful sessions (see R-020's proposed outcome)? — MCP exclusion is **proposed pending owner adoption** (R-037), not decided. Single-owner is settled: approved (R-038). v0.1 grouped these too broadly; corrected per the coverage review; v0.3 corrects the MCP provenance.
- **Options under review:** each choice changes the F20 judge recipe, the R-033 trust contract surface, and test burden. Exclusions must be explicit and testable.
- **Source:** REVIEW "questions that need Owner's decision."
- **Status:** unresolved. **P0:** yes (defines P0). **Requires:** none. **Decider:** owner.
- **Acceptance:** each question answered in writing (allowed or rejected).
- **Register:** F12, F13.

### R-030 — Contest priority under rule conflict (unresolved)
- **Statement:** if Kiroween's final rules don't clearly permit the intended overlap, which contest path takes priority.
- **Options under review:** (a) Kiroween priority; (b) PayPal priority; (c) dual-track with an explicit cut trigger and date. The contingency itself can and should be written now — only evaluation against the actual Kiroween rules waits for the October 30 external gate. Do not use the rules publication as a prerequisite for writing the contingency.
- **Source:** REVIEW; REGISTER F23; v0.2 re-review adoption-boundary note.
- **Status:** unresolved. **P0:** n/a. **Requires:** owner decision on the contingency (writable now). **Research/closure:** evaluation against actual rules is the external Oct 30 gate (REGISTER F23). **Decider:** owner.
- **Acceptance:** written priority + contingency before construction.
- **Register:** F23.

### R-031 — Competitor implementation code reuse vs pattern study (unresolved)
- **Statement:** whether any competitor *implementation code* (not just patterns) is copied or reused in the build.
- **Options under review:** (a) pattern-study-only rule — no competitor implementation code copied/reused. Ordinary third-party dependencies (Go modules, React, Vite, SQLite, etc.) are unaffected by this option and remain under the R-027 dependency/license inventory. (b) per-candidate code intake with pinned inventory (R-027), license compatibility check, and contest prior-work disposition. Pattern study and code intake need different records either way.
- **Source:** REVIEW; RECON (Tier 1 MIT = first filter only, not clearance); v0.2 re-review correction 6 (v0.2's "no third-party code ingested" was overbroad — it would have banned ordinary dependencies).
- **Status:** unresolved. **P0:** yes (blocks intake). **Requires:** R-027, R-028. **Decider:** owner.
- **Acceptance:** explicit allow/reject per candidate, or a written pattern-only rule.
- **Register:** F22.

---

## E. Annex H — Inherited requirements (carried, not re-decided)

These are accepted in MASTER v1.4 and carried here with their original IDs. They are not open for re-decision; they are open for *design closure and evidence* (status: ACCEPTED FOR PLANNING; implementation evidence pending).

### DC-01 — Strict typed JSON interpretation before approval hashing
Single versioned input schema and decoder policy before any approval digest: exact field names; reject duplicates incl. escape-equivalent; reject invalid Unicode and unknown authority-bearing fields; size limits, exact monetary representation, numeric bounds, null-vs-absent semantics. Canonical serialization alone does not establish strict parsing. (Full text: MASTER lines 1532–1546.) **Maps to:** R-010 (byte binding binds *parsed* intent — binding ambiguous data is not a substitute).

### DC-02 — Coordinated authority transactions and multi-component recovery
Named transaction owner for authorization, dispatch claim, and durable operation identity; documented coordinated capture/recovery boundary across source files, policy state, tombstones, receipts, manifest; mixed-generation restore rejected or restricted. (Full text: MASTER lines 1547–1562.) **Maps to:** R-018, R-019, R-003b.

### DC-03 — Persistence failure pauses authority, never false success
Storage-fault state stops new dispatch when approval/revocation/receipt persistence is uncertain; never show saved/revoked/verified after failed commit; restart stays paused until resolution. (Full text: MASTER lines 1563–1578.) **Maps to:** R-012, R-003b.

### DC-04 — Per-user secrets now; per-adult custody before Family
P0: reject unintended machine-wide protection; per-user secret scope is a test obligation. Family: per-adult key custody/recovery matrix before any shared release. (Full text: MASTER lines 1579–1594.) **Maps to:** R-038, R-033; Family portion deferred with R-024.

### DC-05 — Household aggregates need compositional disclosure review (deferred)
Two-person fixtures; combinations of views must not expose a forbidden individual's value; inferable disclosures need sharing authority first. (Full text: MASTER lines 1595–1610.) **Maps to:** R-024 (deferred, Family gate).

### DC-06 — Independent household departure and bounded revocation (deferred)
Adult can inspect/stop future sharing without another adult's approval; queued exports, offline devices, rejoin, private reasons covered. Applies earlier only if private Continuity sharing ships. (Full text: MASTER lines 1611–1626.) **Maps to:** R-024 (deferred, Family gate).

### DC-07 — Test plausible wrong initial proposals (P0 acceptance)
Unbriefed reviewer rejects/corrects plausible wrong initial rate/recipient proposals; correct controls; assistance logged; mistaken approvals trigger UI review and retest. (Full text: MASTER lines 1627–1645.) **Maps to:** R-034.

### Security invariants (MASTER §10.3, I1–I10, carried)
I1 trusted executor holds external write credentials · I2 no model/import/plugin/Dream can mint or override approval · I3 every external write needs typed allowed op + active user authority + exact digest approval or tightly specified standing policy · I4 executor verifies binding immediately before dispatch · I5 swaps can't inherit permission · I6 one logical request ID, stable idempotency key when supported, durable outbox row, eventual reconciliation · I7 no optimistic retry of uncertain outcomes · I8 receipts with digests, minimal sensitive exposure · I9 partial work continues past unrelated conflicts, never past dependent ones · I10 enforcement independent of model prompts; agent-generated config cannot disable it. **Maps to:** R-008, R-010 series, R-018.

### Negative/failure cases (MASTER §10.5, carried by reference)
$250-approved/$2,500-proposed blocked · wrong payer email blocked · currency change blocked · new message invalidates approval · injected escalation never authorizes · provider timeout → UNKNOWN_EXTERNAL_OUTCOME · repeated click/restart → no duplicate · readback mismatch → manual review · webhook repeats → no impossible transitions · revoked connector → blocked · sandbox-misconfig/production URL → refuse · missing clinical consent → refuse · missing fields → ask, never invent. **Maps to:** R-005, R-007, R-009a, R-012, R-018, R-036.

### Trust levels (MASTER §4.2, T0–T5, carried by reference)
T0 owner-approved policy · T1 owner-confirmed source/fact (no action without fresh approval) · T2 externally attested record · T3 imported untrusted content (candidate only, never authority) · T4 machine observation/inference (labeled, never authority) · T5 model suggestion/dream (never authority). **Maps to:** R-015, R-020.

### Capability contracts (MASTER §§7.1–7.4, carried by reference)
Model-neutral capability contracts, exact critical-field verification, source-linked output handling, controlled egress, purpose/expiry, no silent paid/privacy-changing fallback. **Maps to:** R-008, R-009 series, R-020.

---

## F. F01–F26 disposition

| ID | Disposition | Controlling row(s) | Evidence to close |
|---|---|---|---|
| F01 | partially covered | v0.2 structure + §8 adoption block | reviewer resolves conflicting excerpts against the adopted version |
| F02 | covered | R-015 | truth tables |
| F03 | covered | R-017, R-005 | pending-import truth table |
| F04 | covered | R-016, R-015 | top-k/distractor/budget + compression evals |
| F05 | covered | R-013 | interval + derivation traces, diamond |
| F06 | covered | R-018, R-010a–b, R-011 | double-click/two-tabs/lease-expiry/retry/crash cases |
| F07 | covered | R-003b | settings + per-fault-class claims |
| F08 | covered | R-009a, R-007 | exact-match-or-UNKNOWN; no blind retry |
| F09 | covered | R-036, R-007, R-012, R-014 | state model + readback policy + observation ordering |
| F10 | covered | R-019 | quarantine entry/exit; mixed-generation tests |
| F11 | deferred | R-009b–d | provider preconditions or explicit withholding |
| F12 | covered | R-033 | bootstrap/session/origin/listener rejection cases |
| F13 | covered | R-020, R-029 | lineage disclosure or stateless transport |
| F14 | covered | R-032 | deletion/projection lifecycle tests |
| F15 | deferred | R-037 | explicit deferral; reopening needs qualification set |
| F16 | deferred | R-004, R-024 | per-person custody before Family/mobile — and note: this defers *household sharing*, not credential custody; P0 per-user secret scope stays under R-038 / DC-04 (Annex H) |
| F17 | covered | R-034, R-014 | manifest annex; NOT_TESTED |
| F18 | covered | R-034 | gold labels; holdouts; frozen fixtures |
| F19 | covered | R-025, R-034 | six measures + baselines; no aggregate permission |
| F20 | partially covered | R-021 | model availability/access/cost research (targeted research legitimate) |
| F21 | partially covered | R-001, R-002 | exact adapter/driver/build recipe (targeted research legitimate) |
| F22 | partially covered | R-027, R-028, R-031 | pinned inventory; license decision |
| F23 | partially covered | R-022, R-030 | actual Oct 30 rules; contingency |
| F24 | covered | R-023 | dependency-aware schedule; cut triggers |
| F25 | deferred | R-024 | per-app prerequisite checklists |
| F26 | covered | R-035, R-021 | freeze + maintenance contract through Dec 15 |

"Covered" = a controlling requirement exists; paper closure still needed, implementation evidence pending. Nothing here certifies a closed gap.

## G. Master-to-index coverage manifest

- MASTER precedence #1 (Commitments→Commerce draft first; Continuity second; Family later): R-009a, R-024.
- MASTER precedence #2 (research/planning only before Oct 30; Oct 29 refresh; Oct 30 opening/eligibility; DV2 readiness): R-022.
- MASTER precedence #3 (S1/S2/S3 statuses; not blanket approval): index header (draft-not-operative).
- MASTER precedence #4 (S4 Family direction; unresolved choices kept): R-024, Annex H DC-04–DC-06.
- MASTER precedence #5 (DC-01–DC-07 accepted): Annex H.
- MASTER precedence #6 (conflicts retained as open decisions; no silent latest-wins): index header; R-028–R-031.
- MASTER precedence #7 (single-owner first build): R-038.
- 127-ID decision ledger: **outstanding** — due Oct 29; this index links it (F01) but does not invent it.
- P23–P30 paper artifacts: **outstanding** — due pre-Oct 30; not invented here.
- UX/accessibility obligations (carried, named sections): MASTER "UX requirements to specify as task stories" (12 stories: first-launch model choice with data-sharing implications; distinguish original sources from accepted interpretation; 'I cannot establish that from the records' with inspect/correct; contradiction card with dates/excerpts/reason/resolution; inspectable provider-bound context packet; sandbox draft approval showing merchant/recipient/currency/items/totals/source versions; UNKNOWN interruption/recovery; correct-or-delete memory with affected-inference display; SQL-free export/restore; Watch off/quiet hours; lost-token/expired-grant/offline recovery; keyboard-only/screen-reader/200%-zoom/contrast/reduced-motion density test) + WCAG 2.2 AA as design objective (conformance requires testing; never claimed from a component library) + I16 (MASTER §10.3 area, line 1772: all consent, crisis-support, correction and external-action flows work with keyboard and assistive technology in ordinary language) + E03 P0 accessibility target (WCAG 2.2 AA design target, audited critical keyboard paths, OWNER decision) + declared profile accessibility/contact preferences (MASTER line 247). No P0 row weakens these; they are carried by reference with full text in the master.
- Optional-feature intended-use boundaries: R-009 parent, R-024, R-037.

## §8. Adoption block (PENDING)

| Field | Value |
|---|---|
| Version | v0.6 DRAFT |
| Hash | _to be computed at adoption_ |
| Adopted by | _pending owner_ |
| Date | _pending_ |
| Supersedes | v0.5 (retained), v0.4 (retained), v0.3 (retained), v0.2 (retained), v0.1 (retained) |
| Effect | on adoption, controls the requirements it explicitly resolves; unmapped inherited requirements remain open |

**Adoption must explicitly state which proposed rows it approves and which remain open.** Adoption does not silently promote every proposed row, does not settle the unresolved license/contest/code-reuse choices (R-028–R-031), and does not mark the research register closed. Construction still requires the recorded opening/readiness/eligibility/permission gates (R-022) and closure of the requirements needed for the assigned work. R-036's readback policy, the R-034 evaluation manifest, and the other named paper deliverables are openly tracked paper-closure work — they need not be finished for the index to be adopted as a planning document.

*End of v0.6 draft. Next: owner adoption of a version (planning-adoption review suitable with dispatch-protocol closure explicitly outstanding) → remaining paper deliverables (authority/data contract, risk-to-test manifest annex; dispatch/recovery dossier v1 exists, closure per its §6) reference this index.*

---

## D2. Decision record

### D-001 — Path: BHG v1 → person.ai (DECIDED)
- **Decision (owner, 2026-10-19 ~17:25 EDT):** build BHG itself from v1 all the way to person.ai. BHG *is* the assistant (Max to person.ai) — the whole thing, not the authority plane beneath a bigger assistant. Posture: build fast, build hard, break things; PayPal submitted first, then maximum velocity daily toward person.ai and the Kiroween submission. *(Timestamp corrected v0.5: the owner message was 17:25 EDT; v0.4's ~18:30 was a drafting error. The direction is unaffected.)*
- **Settles:** the Hook question. The original Oct 15 framing (BHG as potential Hook subsystem) is superseded for the product path. Hook remains a separate pre-existing project; no subsystem decision is made here.
- **"Break things" boundary:** speed comes from scope cuts (original cut order), parallel phases, and dropped polish — never from skipping the authority/approval contracts, which are the demo.
- **Status:** approved. **Provenance:** owner-decided. **Affects:** R-039, R-040, R-041, §H (added v0.4).

---

## E2. Platform restoration requirements (v0.4)

### R-039 — Context & Authority Capsule (portable unit; design target)
- **Statement:** the portable unit of BHG's value: (1) context assertions with source digests and as-of validity; (2) an audience-/purpose-specific disclosure manifest naming exactly which spans may leave; (3) typed affordances with separately signed/approved authority scopes; (4) a cryptographic transaction identifier binding the exact proposed action to the later externally observed outcome; (5) a reproducible verifier that independently checks selected hard claims and action authorizations.
- **Source:** Blueprint §18.2 ("the most distinctive longer-term invention candidate" — explicitly a hypothesis; novelty/feasibility unproven; prior art in verifiable credentials, capability security, and provenance must be searched before originality claims).
- **Status:** proposed (design target; validation required). **Provenance:** review-recommended (restoration). **P0:** no — contest builds prove the capsule's *components* (receipts R-014, envelopes R-010a/b, disclosure manifest R-020); the portable capsule itself is post-contest. **Requires:** R-010a, R-014, R-020. **Relates:** D-001.
- **Acceptance (paper):** capsule spec with the five elements; prior-art search recorded. **(implementation):** verifier reproduces selected claims independently — post-contest milestone.
- **Portable evidence ≠ portable permission (v0.5):** importing a capsule does not itself grant executable authority. Destination trust, scope, freshness/revocation, and local authorization are checked independently at import. Integrity and linkage prove the capsule is intact and attributable — they do not prove provider truth or a currently valid permission. Contest receipts, envelopes, and manifests demonstrate *components*; they do not establish a finished portable authority standard. Verifier/interoperability/prior-art work stays at the post-contest gate.
- **Register:** — (new; maps to Blueprint §18.2).

### R-040 — Twin user-facing controls (experience plane)
- **Statement:** the Protector Twin is a user-facing control layer, not just a policy engine.
- **Source:** Blueprint §6 (original); restored v0.4 per D-001; v0.4 delta review fix 7.
- **Status:** proposed. **Provenance:** review-recommended (restoration). **Requires:** R-015, R-033. **Relates:** R-002 (UI), R-006, R-020, R-032.
- **Per-control release matrix (v0.5):**

| Control | Release | Prerequisite | Acceptance |
|---|---|---|---|
| Why does BHG believe this? | P0 | R-015 provenance | source/date/transform/label drill-down works |
| This is wrong/outdated | P0 | R-013 history | correction + effective date + supersession recorded |
| Contradiction card | P0 | R-015 | dates, excerpts, reason, human resolution |
| Approval screen w/ source versions | P0 | R-010a | merchant/recipient/currency/totals/versions shown; no vague buttons |
| UNKNOWN display | P0 | R-007 | five fields present |
| Forget this | P0 | R-032 | deletion + receipt; gone from reads/search/exports |
| Context-packet inspector | P0 | R-020 | shows exactly what would go to the provider, incl. hidden content |
| Export my memory | P0 (minimum owner-readable export) | R-032 | portable format export works offline; coordinated multi-compartment *restore* is a later gate, not this control |
| Use-for-this-request-only (ephemeral) | deferred | — | stays deferred while no do-not-remember behavior is promised |
| Don't send to cloud models | P0 (egress enforcement) | R-020 | local-only policy enforced in the gateway — deferring a convenient *button* must not defer the enforcement |
| Share narrow digest X→Y | Continuity-gated | sharing exists | revocable scope; deferred while sharing is absent |
| Pause proactive / what was observed | ships with proactivity | — | if proactive behavior ships, its pause/opt-out ships with it |
| Month changelog | post-contest | R-013 | human-readable diff of interpretations |
- **Acceptance (paper):** this matrix. **(implementation):** P0 row working in contest UI; nontechnical standard — ≤2 critical decisions on the default surface.
- **Register:** F12 (partial), F14 (partial), F19.

### R-041 — Six planes as the architecture principle
- **Statement:** BHG is organized as six planes with independently testable contracts: evidence, context, learning, consent/authority, execution, experience. Folding them into one agent loop defeats the point. The Go binary may host them as packages, but each plane's contract is specified and tested independently — especially the experience plane (R-040) and the learning plane (Dream, gated). A package tree alone is not an isolation mechanism; six planes do not imply six processes, services, or runtimes.
- **Allowed crossings (v0.5):** context owns the gateway but cannot call providers directly — it submits bounded, disclosure-approved model requests to the authorized provider broker. Experience owns import/correction/approval routes but cannot write the vault or mint approvals — it submits authenticated owner commands to evidence/authority services. Evidence owns validated source/assertion mutations. Authority owns approval/policy decisions. Execution owns external-write credentials and action enforcement. Learning may submit untrusted proposals through the controlled service (I2) but cannot accept them or grant action authority.
- **Source:** Blueprint §4.1 (original); restored v0.4 per D-001; v0.4 delta review fix 8.
- **Status:** proposed (design principle). **Provenance:** review-recommended (restoration). **P0:** yes (as principle). **Requires:** none. **Relates:** all.
- **Acceptance (paper):** per-plane contract + crossing rules listed in the build plan. **(implementation):** plane boundaries enforced in code review and test boundaries (e.g., learning plane cannot write to the vault — I2).

---

## §H. Platform map — contest deliverables pinned to the vision

| Contest deliverable | Blueprint §18 direction | Cartridge / plane |
|---|---|---|
| PayPal sandbox draft + readback + receipts | Freelancer/SMB operations (P0) | Commerce · execution plane |
| Approval screen + contradiction cards | Personal second brain (Core) | Experience plane |
| Twin controls (why-believe, forget, share-digest) | Cross-model personal context (Core) | Experience + consent/authority planes |
| Context-gateway + egress preview | Cross-model personal context (Core) | Context plane |
| Continuity app (Dec 4) | Personal second brain; recovery/peer support (P1) | Continuity cartridge |
| Dream proposal-only experiment | Empirical research program (P2–P3) | Learning plane |
| Science provenance demo | Research and science (P2) | Science cartridge |
| Frozen judge artifact + cold-start | Digital estate / data portability (P4, early slice) | Execution plane |
| Capsule components (envelopes, receipts, manifests) | Open evidence & policy standard (future) | R-039 |
| Export/restore | Standalone personal product (Core) | Evidence plane |

*Every contest deliverable is a vertical slice of the platform. Nothing is built small — everything is built as the first slice of something big.*
