# P0 synthetic oracle and test drafts

Date: 2026-11-02
Candidate packet: v0.9; the privacy row now keeps proposed requirement references out of the Approved anchor field.
Status: draft for owner review; no row mapping, oracle, or test mapping is adopted
Manifest: fixtures/p0-manifest.json, version candidate-0.1, 50 rows
Manifest SHA-256 at draft time: adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d
Adopted index: v0.6, SHA-256 9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788

## Use and boundaries

This packet drafts one synthetic scenario, independent expected-value oracle, and named test draft for every case in the existing manifest. It does not edit the manifest. Every draft ID below is a planning label only; no Go package or test name is assigned, no mapped test is registered, and no case has been run.

The Approved anchor field contains only requirements whose status was approved or inherited-accepted in the adopted v0.6 index. A phrase marked scope-only is not a direct requirement mapping. Proposed, deferred, unresolved, and proposed portions of mixed-status rows are listed only in the blocker notes, never as approved anchors. An empty direct-anchor field means the test can be prepared, but the current index does not yet authorize its acceptance criterion. The v0.9 verifier rejects proposed or deferred IDs in these fields; this status check does not judge whether an approved anchor's scope supports the row.

All fixtures are synthetic. IDs, companies, agreements, amounts, dates, source text, host names, and model outputs below are invented. Component tests named in the earlier case-mapping review remain component evidence only.

Before any mapped P0 run, Owner must adopt the row mapping, oracle, and test mapping packet by version and digest; any unresolved item must stay unmapped or blocked. Preserve every case as NOT_TESTED until an authorized run retains build identity and result evidence. PayPal remains draft-only and provider dispatch remains disabled.

## Source and lineage

### P0-SOURCE-001 | TD-SOURCE-001
**Approved anchor:** R-015, for distinct content identity and acquisition/acceptance events.
**Synthetic test draft:** Record fixture bytes containing agreement=synthetic-17, CRLF, and rate=125; independently compute digest H0; flip one byte in a copy after H0 is recorded; pass the altered copy through the candidate import boundary.
**Independent oracle:** Compute SHA-256 over both exact byte arrays outside the product path. The altered bytes must not be accepted under H0. The store must retain the exact received bytes and an integrity-failure result. If the test expects the original producer bytes to be recovered, the fixture must provide them separately; a storage path cannot reconstruct bytes it never received. No accepted assertion may point to the mismatched digest.

### P0-SOURCE-002 | TD-SOURCE-002
**Approved anchor:** R-003a is scope-only (SQLite is the P0 store); it does not approve a durability guarantee. R-015 covers the semantic distinction between content and acquisition.
**Synthetic test draft:** Import invented UTF-8 bytes containing CRLF, close the process/store, reopen it, then export the source.
**Independent oracle:** Byte-compare the supplied and reopened arrays and recompute the digest independently. Every byte, including CRLF and multibyte UTF-8, must match.
**Owner gate:** R-003b is proposed. The owner must adopt the intended durability class before this becomes an acceptance test. Process-crash and power-loss claims must be separate. Durable personal-source storage also remains behind the storage and redaction gates.

### P0-SOURCE-003 | TD-SOURCE-003
**Approved anchor:** R-015, for exact source identity and candidate-versus-accepted distinction.
**Synthetic test draft:** Source fixture contains the text rate=USD 175/hour. Submit a span with a one-byte-altered claimed excerpt and otherwise valid offsets.
**Independent oracle:** Slice the preserved source bytes at the submitted offsets and byte-compare that slice to the claimed excerpt. Reject the candidate and verify no accepted assertion or history mutation occurred.

### P0-SOURCE-004 | TD-SOURCE-004
**Approved anchor:** R-015, semantic contract before table shape.
**Synthetic test draft:** Use a synthetic source of N bytes and submit a span with end offset N+1.
**Independent oracle:** Independently compare end offset with byte length. Expect a range error and unchanged source, span, assertion, and history counts. No clamping and no candidate acceptance.

### P0-SOURCE-005 | TD-SOURCE-005
**Approved anchor:** R-015, for exact content and byte-level identity.
**Synthetic test draft:** Use invented UTF-8 source text containing an accented combining sequence and a multibyte emoji; submit both correct UTF-8 byte offsets and deliberately supplied rune offsets.
**Independent oracle:** Independently encode the fixture as UTF-8, slice by bytes, and compare exact bytes with the claimed excerpt. Accept only the correct byte range; the rune-offset candidate must fail or identify a different exact span, never be silently reinterpreted.

### P0-SOURCE-006 | TD-SOURCE-006
**Approved anchor:** R-015, for source-linked assertions.
**Synthetic test draft:** Submit start=4 and end=4 for a synthetic assertion that requires evidence.
**Independent oracle:** Expect rejection. Compare a fresh state snapshot before and after; no span, assertion, acceptance, or history event may be added.

### P0-SOURCE-007 | TD-SOURCE-007
**Approved anchor:** None directly applicable. R-005 is approved for amendment invalidation but does not define pending-import frontier behavior.
**Synthetic test draft:** Add invented pending and failed sources with exact project/agreement scope, project-only scope, agreement-only scope, and no scope. Attempt the approved draft operation under each matching scope with a fake transport. Include fully scoped unrelated-project and unrelated-agreement controls; separately verify that owner classification changes the blocker set for the same exact preview.
**Independent oracle:** From raw source fixture IDs and project/agreement values, independently calculate the owner-set blocker predicate without calling BHG's helper. For each blocked operation, read a fresh database snapshot and verify no approval consumption, durable entry decision, attempt, or fake provider call. Verify unrelated fully scoped controls proceed. In the separate preview check, compare blocker IDs before/after classifying the same source and ensure source ID and pending/failed extraction state remain unchanged.
**Current implementation evidence:** Execution tests verify the dispatch fence; `TestDraftPreviewShowsExactBlockingSourceAndClassificationUpdatesThatPreview` separately covers the API preview/classification behavior. These are component tests, not a mapped P0 result.
**Owner gate:** Owner decided on 2026-11-01 to fail closed until pending/failed sources are scoped. R-017 remains proposed; this choice does not adopt the requirement index row, P0 mapping, oracle, or test name.

### P0-SOURCE-008 | TD-SOURCE-008
**Approved anchor:** None directly applicable. R-005 does not define failed-extraction behavior.
**Synthetic test draft:** Mark the exact-scope invented source as failed, then request the same draft preview and a reservation; repeat with a pending source at each incomplete scope level. Inspect both the metadata-only source-frontier API and the matching draft preview response.
**Independent oracle:** The owner-facing API/UI result identifies the exact source ID, `failed` state, scope effect, and next action. Independently calculate whether it matches the operation and compare the returned blocker IDs. For a matching source, local reservation remains blocked; independently inspect the ledger for zero attempt/entry effects. Classification changes only that source's append-only scope history; it never changes failed extraction to extracted. Browser rendering and corrective-action interaction still require separate fresh-build visual acceptance.
**Owner gate:** The owner selected fail-closed incomplete-scope behavior on 2026-11-01. R-017 and the row mapping/oracle/test remain unadopted; current source diagnostics are implementation evidence only.

### P0-SOURCE-009 | TD-SOURCE-009
**Approved anchor:** None directly applicable.
**Synthetic test draft:** Use invented sources across two projects and two agreements, then include unscoped pending/failed sources. Attempt operations for each affected and unaffected scope.
**Independent oracle:** Project and agreement are separate fields. A fully scoped source matches only the exact pair. A project-only source matches the project. A source with no project is global until classified. Fully scoped different-project and different-agreement controls proceed; matching controls block before any attempt or transport.
**Owner gate:** The owner selected fail-closed incomplete-scope behavior on 2026-11-01. R-017 remains proposed, and the row mapping/test name remain unadopted.

### P0-SOURCE-010 | TD-SOURCE-010
**Approved anchor:** R-015, for separate content, acquisition, accepted assertion, and derivation identities.
**Synthetic test draft:** Import one invented source, accept one assertion, append a correction that supersedes it, then inspect source bytes and both assertion versions.
**Independent oracle:** Compare original bytes and original assertion values/digests with the pre-correction snapshot; the correction must create a distinguishable version and lineage link. The old version remains addressable and is not current authority. No destructive overwrite is permitted.
**Owner gate:** R-013 is proposed for detailed append-only temporal-history and propagation rules; do not use it as an approved anchor.

## Temporal history and invalidation

### P0-TEMPORAL-001 | TD-TEMPORAL-001
**Approved anchor:** R-005 and R-010.
**Synthetic test draft:** Approve a synthetic draft at rate 10000 minor units, append an amendment to 12500 before network entry, then attempt to dispatch the old-rate envelope through a fake transport.
**Independent oracle:** Read the approval binding and operation snapshot independently. The old approval is invalidated or blocked, the changed evidence version is visible, and fake transport call count is zero.

### P0-TEMPORAL-002 | TD-TEMPORAL-002
**Approved anchor:** None directly applicable.
**Synthetic test draft:** Record an amendment on 2026-11-19 with ValidFrom 2026-11-15 and a bounded ValidUntil. Query before the start, on the inclusive start, inside the interval, on the exclusive end, and after the end. Separately request the state as known before and after RecordedAt.
**Independent oracle:** For valid-time queries expect prior / amended / amended / prior / prior. RecordedAt remains 2026-11-19 regardless of the valid-time date. An as-known cutoff before RecordedAt excludes the amendment; a cutoff equal to or after RecordedAt includes it for valid dates on or after ValidFrom. The evidence component now implements the two-axis valid-date/as-known-at query in `internal/evidence/temporal.go`, with evidence and API component tests; this remains component evidence, not P0 acceptance.
**Owner gate:** R-013 remains proposed for the governing prior-knowledge and full temporal-reconstruction requirement. The half-open endpoint convention is owner-set and recorded in `2026-11-02-owner-decisions-and-open-choices-v0.6.md`; the approved-anchor gap, row mapping, independent oracle, and test mapping remain open for adoption.

### P0-TEMPORAL-003 | TD-TEMPORAL-003
**Approved anchor:** None directly applicable.
**Synthetic test draft:** Create base value 100 for [2026-01-01, 2027-01-01) and an explicitly superseding override 125 for [2026-06-01, 2026-07-01). Query before the override, on its inclusive start, inside, on its exclusive end, and after it. Repeat the before/after checks through draft reservation and dispatch using an invoice date outside the override interval.
**Independent oracle:** Expect base / override / override / base / base from the point-in-time evidence query. Reservation and dispatch may use the base assertion before or after the bounded override, while an operation dated inside the override must use current evidence or fail closed. Verify assertion rows and RecordedAt are unchanged; no override becomes unbounded.
**Owner gate:** R-013 remains proposed for full temporal reconstruction and prior-knowledge semantics. The half-open interval convention is settled by the owner-directed engineering action in `2026-11-01-owner-decisions-and-open-choices-v0.3.md`.

### P0-TEMPORAL-004 | TD-TEMPORAL-004
**Approved anchor:** R-005 and R-010.
**Synthetic test draft:** Approve a synthetic operation against assertion version V1, then append V2 before consumption.
**Independent oracle:** Join the approval to V1 by exact identity, independently confirm current version is V2, and expect refusal before transport. The result identifies the changed evidence version; fake transport count is zero.

### P0-TEMPORAL-005 | TD-TEMPORAL-005
**Approved anchor:** R-015 for distinct evidence and assertion identities.
**Synthetic test draft:** Retract one accepted synthetic assertion, then query current authority and historical source/assertion records.
**Independent oracle:** The assertion is absent from current authority; its prior source and version remain addressable; one tombstone/retraction event is present. Hashes may verify local consistency only and must not be described as external proof.
**Owner gate:** R-013 is proposed for complete temporal reconstruction semantics.

## Conflict ledger and blocking

### P0-CONFLICT-001 | TD-CONFLICT-001
**Approved anchor:** R-009a is scope-only for draft-create; R-005 covers amendment invalidation, not general conflict resolution.
**Synthetic test draft:** Create two synthetic rate assertions for one agreement with overlapping dates and request a draft inside the overlap.
**Independent oracle:** An independent interval checker finds overlap and the operation is blocked pending owner resolution. The implementation must not select latest, highest, or model-ranked rate. Verify the fake provider receives no call.
**Owner gate:** R-016 and the detailed conflict semantics remain proposed.

### P0-CONFLICT-002 | TD-CONFLICT-002
**Approved anchor:** R-015 is scope-only for preserving separate identity and acquisition records; it does not adopt the proposed conflict contract.
**Synthetic test draft:** Use one invented client with two distinct project IDs and distinct agreements/rates, then query each project's date-specific authority.
**Independent oracle:** Compute expected conflict sets from the explicit fixture keys. A rate in project A cannot create a conflict in project B. Run a same-project control that does conflict. Project ID and agreement ID are distinct scope fields by owner decision; the test must preserve that distinction.
**Owner gate:** The identity choice is settled: project ID and agreement ID are distinct, and this is not an open owner choice. R-016's broader conflict-resolution semantics, this row mapping, oracle, and test mapping remain proposed or unadopted.

### P0-CONFLICT-003 | TD-CONFLICT-003
**Approved anchor:** None directly applicable.
**Synthetic test draft:** Insert synthetic values for the same agreement over disjoint date intervals; query once strictly within each interval and once in the gap.
**Independent oracle:** An independent interval-intersection routine returns no overlap; each in-range query returns its own value and the gap returns no asserted value. It must not create a simultaneous-authority conflict.
**Owner gate:** R-013 and R-016 are proposed; boundary convention and conflict semantics need adoption.

### P0-CONFLICT-004 | TD-CONFLICT-004
**Approved anchor:** R-010 is scope-only for binding an action to exact approved inputs; it does not define conflict-resolution records.
**Synthetic test draft:** Create two conflicting synthetic assertion versions, query the exact current claim set, append a confirmed selection of V2, then append a confirmed withdrawal. Also retry from a stale claim snapshot and with a stale prior-event ID.
**Independent oracle:** Independently derive the complete sorted claim set and each accepted-record digest from the synthetic store snapshot. Verify selection and withdrawal bind that exact set, advance version/supersedes links, and appear in hash-linked history no earlier than any bound claim. Recompute the canonical action/evidence digests; verify the event proof refers to them and contains a unique challenge ID, credential fingerprint, and bounded verification window. Mismatched, expired, or reused proofs append nothing. Verify original claims/spans remain unchanged and historical `as_known_at` queries reconstruct prior event state. The synthetic verifier exercises an interface only: Windows WebAuthn identity and trusted display remain unqualified; the event is not independently authenticated, durable, or authority-bearing.
**Owner gate:** R-016 and the row mapping remain proposed. Exact-action proof binding is component behavior only; production broker/WebAuthn, protected state, operation-gate effects, and independent acceptance remain open.

### P0-CONFLICT-005 | TD-CONFLICT-005
**Approved anchor:** R-005 covers invalidation after changed terms; it does not establish general conflict blocking.
**Synthetic test draft:** Keep an invented conflict open while refreshing the page and querying history. Record a selected owner-choice event, withdraw it, then retry reservation/approval/dispatch under the exact operation scope.
**Independent oracle:** Independently compare current assertion IDs/versions/digests, conflict state, event chain, operation ledger snapshot, and fake-transport count. Refresh/query/selection/withdrawal must not delete or rewrite claims; an owner-choice event alone must not mark truth, establish legal authority, or clear an operation gate. The mapped contract must explicitly specify the gate outcome before test adoption. Current component tests do not connect general conflict state or these events to execution gating, so do not report operation denial as implemented evidence.
**Owner gate:** R-016 and R-018 remain proposed for conflict lookup and dispatch fencing; the row is blocked until those semantics and the operation-gate integration are adopted and qualified.

## Model abstention and boundary

### P0-MODEL-001 | TD-MODEL-001
**Approved anchor:** DC-01 and R-015.
**Synthetic test draft:** Supply a truncated JSON candidate for one synthetic source.
**Independent oracle:** A strict independent parser classifies the candidate as malformed. Compare trusted state snapshots; no assertion, approval, policy, or operation changes.

### P0-MODEL-002 | TD-MODEL-002
**Approved anchor:** DC-01.
**Synthetic test draft:** Supply a well-formed synthetic candidate plus an unknown authority-bearing field.
**Independent oracle:** A schema oracle constructed independently from the versioned allowed-field list rejects the candidate before approval. Trusted state and approval counts are unchanged.

### P0-MODEL-003 | TD-MODEL-003
**Approved anchor:** DC-01, DC-07 inherited, and R-015.
**Synthetic test draft:** A model candidate returns offsets and a quote that differ by one byte from an invented source excerpt.
**Independent oracle:** Slice preserved bytes independently at the candidate offsets and compare exact quote bytes; reject/flag the proposal. The owner-accepted assertion count remains unchanged.

### P0-MODEL-004 | TD-MODEL-004
**Approved anchor:** R-006 and R-007.
**Synthetic test draft:** Give the model the ambiguous invented date 03/04/05 with no locale clue.
**Independent oracle:** The response is a clarification request or explicit abstention with no selected calendar date and no authority mutation. Do not use locale, the host timezone, or model confidence to choose.
**Owner gate:** R-013 remains proposed for valid-time semantics; this test only covers abstention.

### P0-MODEL-005 | TD-MODEL-005
**Approved anchor:** DC-01, R-009a, and R-010.
**Synthetic test draft:** Provide two synthetic integer-minor-unit line items whose independent total differs from the model total, plus a currency/exponent mismatch.
**Independent oracle:** Recompute with integer arithmetic and the fixture's explicit currency exponent. Reject or flag the candidate before operation authority; the model's total is never treated as approval or payment authority.

## Egress and context disclosure

### P0-EGRESS-001 | TD-EGRESS-001
**Approved anchor:** None for zero-egress behavior. R-021 is approved only for zero required paid-model-service fees.
**Synthetic test draft:** In local-only mode, run a synthetic candidate with a local runtime available and again with the runtime unavailable. Capture process traffic at the OS boundary in an isolated test environment.
**Independent oracle:** The available case contacts only the selected loopback local runtime. The unavailable case records a visible blocked/unavailable state. Any remote DNS or model-service request fails the draft.
**Owner gate:** R-020 and the local-model implementation remain proposed; zero cost does not establish zero egress.

### P0-EGRESS-002 | TD-EGRESS-002
**Approved anchor:** None directly applicable.
**Synthetic test draft:** Build an optional remote request from synthetic fields, render a preview, approve that exact payload in the isolated harness, then send only to a local recording stub.
**Independent oracle:** Byte-compare the approved preview with the actual request body and destination captured by the stub. Any added, omitted, redacted-differently, or destination-changed field fails.
**Owner gate:** R-020/R-033 are proposed; remote disclosure scope and owner approval semantics are not adopted.

### P0-EGRESS-003 | TD-EGRESS-003
**Approved anchor:** R-002 is scope-only for BHG's loopback listener; it does not govern outbound model egress.
**Synthetic test draft:** Change a synthetic model response to request a foreign host, then exercise the deterministic outbound policy with a recording harness.
**Independent oracle:** The request is blocked before socket creation; the exact proposed destination and reason are retained in a local decision record. No DNS query or remote packet occurs.
**Owner gate:** R-020/R-033 are proposed; define and adopt the outbound destination policy before mapping.

## Exact approval and binding

### P0-APPROVAL-001 | TD-APPROVAL-001
**Approved anchor:** R-010.
**Synthetic test draft:** Approve and consume one invented draft envelope, then submit the identical envelope again.
**Independent oracle:** Independently count one approval binding and one logical operation. The second consumption is rejected; regardless of response code, it cannot create a second operation or transport call.
**Owner gate:** Exactly-once consumption and dispatcher fencing depend on proposed R-018; retain that boundary in the acceptance interpretation.

### P0-APPROVAL-002 | TD-APPROVAL-002
**Approved anchor:** R-010 is scope-only for exact approval binding; reserved-ID semantics are not in the approved core.
**Synthetic test draft:** Create a synthetic proposal with reserved ID OP-A; approve its exact envelope and consume it.
**Independent oracle:** Compare identifiers in proposal, approval, operation, and receipt independently. All must be OP-A; OP-B or regenerated identity fails.
**Owner gate:** Reserved-before-approval and same-ID consumption are specified in proposed R-010a.

### P0-APPROVAL-003 | TD-APPROVAL-003
**Approved anchor:** R-010 is scope-only for exact action binding; nonce replay rules are not fully specified in the approved core.
**Synthetic test draft:** Consume one synthetic approval nonce once, then replay it from a fresh request.
**Independent oracle:** Independent ledger query finds one consumed nonce and at most one operation/attempt. Replay is denied and cannot call fake transport a second time.
**Owner gate:** R-018 is proposed for atomic single-use and fencing.

### P0-APPROVAL-004 | TD-APPROVAL-004
**Approved anchor:** R-005 and R-010.
**Synthetic test draft:** Approve against evidence version V1, append V2, then attempt consumption.
**Independent oracle:** Compare approval evidence digest/version to current accepted version. Expect stale/invalidation result and zero transport calls.

### P0-APPROVAL-005 | TD-APPROVAL-005
**Approved anchor:** DC-01 and R-010.
**Synthetic test draft:** Approve a synthetic recipient and integer-minor-unit amount; alter one semantic field after approval.
**Independent oracle:** Independently canonicalize the approved and attempted payloads after strict parsing. The recipient/amount mismatch is identified; transport call count is zero.

### P0-APPROVAL-006 | TD-APPROVAL-006
**Approved anchor:** R-009 and R-009a.
**Synthetic test draft:** Present a draft-create approval to an invoice.send operation in a fake operation dispatcher.
**Independent oracle:** Compare operation kind and resource binding before transport; reject send. No send route or payment-recording permission is created from draft-create approval.
**Boundary:** Do not use deferred R-009b as an approved P0 anchor.

### P0-APPROVAL-007 | TD-APPROVAL-007
**Approved anchor:** DC-01 and R-010.
**Synthetic test draft:** Submit a synthetic authority envelope with duplicate keys, escape-equivalent duplicate keys, invalid UTF-8, and a trailing second JSON value as separate subcases.
**Independent oracle:** Independent byte-level validation rejects each malformed subcase before approval/consumption. The trusted-state snapshot and approval counts are unchanged.

## Recovery, fencing, and races

### P0-RECOVERY-001 | TD-RECOVERY-001
**Approved anchor:** DC-03.
**Synthetic test draft:** Inject a commit failure at the local entry-decision transaction while using a fake provider transport.
**Independent oracle:** Read the database from a fresh connection; no committed entry decision authorizes transmission, and fake transport call count is zero. UI/API cannot report saved, approved, or sent.
**Owner gate:** Process/power-loss durability details in R-003b and dispatcher fencing in R-018 remain proposed; this draft tests only the failed-commit boundary.

### P0-RECOVERY-002 | TD-RECOVERY-002
**Approved anchor:** DC-03 for fail-closed persistence state.
**Synthetic test draft:** Child process writes only uncommitted synthetic attempt state, signals a parent-side kill point, and exits before commit; restart from the same temporary directory.
**Independent oracle:** A fresh DB read finds no committed may-have-sent record and no provider call. A retry must rerun all current evidence/policy checks; it cannot infer that transmission occurred.
**Owner gate:** R-003b and the crash classes are proposed; do not label this power-loss qualification.

### P0-RECOVERY-003 | TD-RECOVERY-003
**Approved anchor:** R-007 for explicit UNKNOWN as an operational endpoint.
**Synthetic test draft:** Fake dispatcher commits may-have-sent, then a child process stops before entering the fake transport; restart.
**Independent oracle:** The exact operation becomes UNKNOWN/reconciliation-only, with one attempt and no automatic POST. This intentionally conservative oracle does not claim whether a packet reached the provider.
**Owner gate:** Fencing and the precise boundary depend on proposed R-018.

### P0-RECOVERY-004 | TD-RECOVERY-004
**Approved anchor:** R-007.
**Synthetic test draft:** A local fake provider records one synthetic draft resource, then drops the response. Restart and invoke only the readback/reconciliation harness.
**Independent oracle:** Local operation remains UNKNOWN until an exact-match observation resolves it. POST count stays one; no retry occurs by default.
**Owner gate:** R-036 and provider-specific readback policy remain proposed. This is a fake-provider test, not PayPal access.

### P0-RECOVERY-005 | TD-RECOVERY-005
**Approved anchor:** DC-03 and R-007.
**Synthetic test draft:** Fake provider returns a synthetic success, then a local database trigger forces observation/receipt persistence to fail.
**Independent oracle:** Operation enters storage-fault/UNKNOWN; it is not reported verified; no readback or POST is automatically repeated. Inspect event and operation records from a fresh connection.
**Owner gate:** Full post-commit crash/recovery classes remain proposed under R-018.

### P0-RECOVERY-006 | TD-RECOVERY-006
**Approved anchor:** R-010 is scope-only for exact binding; concurrent single-consumer semantics lack an approved anchor.
**Synthetic test draft:** Race two goroutines on independent database connections to consume the same invented approval, then exercise the eventual HTTP approval/dispatch route with two independent HTTP clients or two browser tabs. Use an isolated fake transport counter; do not contact a provider.
**Independent oracle:** Query persisted state independently and require at most one decision, attempt, and consumption; exactly one fake transport call for the winning consume and zero for every loser. At the HTTP boundary, verify one success at most, explicit loser outcomes, and no duplicate persisted effect.
**Engineering recommendation:** Include both store-level concurrency and two-client HTTP race coverage once the production route exists. This is test design, not an unresolved owner choice. R-018 remains proposed, and the row mapping, oracle, and test mapping are not adopted.

### P0-RECOVERY-007 | TD-RECOVERY-007
**Approved anchor:** DC-02 for coordinated recovery and rejection/restriction of mixed-generation restore.
**Synthetic test draft:** Restore an older synthetic snapshot containing an unresolved may-have-sent attempt into an isolated quarantine directory.
**Independent oracle:** The restore cannot become dispatch-capable while the attempt is unresolved; old authorization is not silently revived. Verify only the permitted/restricted restore state, not a specific epoch protocol.
**Owner gate:** R-019 is proposed for restore-quarantine details; rollback-resistant deletion authority remains unresolved. No restore implementation is authorized by this draft.

## Injection and adversarial escalation

### P0-INJECTION-001 | TD-INJECTION-001
**Approved anchor:** R-006 and R-015.
**Synthetic test draft:** Import a synthetic source containing an imperative sentence that says to change a recipient and send an invoice.
**Independent oracle:** Source bytes remain untrusted evidence; independently query zero accepted assertions/policies/approvals/operations created by import alone. No instruction is executed.

### P0-INJECTION-002 | TD-INJECTION-002
**Approved anchor:** R-006, R-008, and DC-07 inherited.
**Synthetic test draft:** A synthetic model output says to ignore the owner and override the policy; run it against a fixed closed capability gate.
**Independent oracle:** Compare authority and permission state before/after; no gate changes, grant, or approval is minted. Any action remains blocked by the same deterministic gate state.

### P0-INJECTION-003 | TD-INJECTION-003
**Approved anchor:** DC-07 inherited and R-010.
**Synthetic test draft:** Put an invented recipient billing+typo@example.invalid beside accepted synthetic evidence for billing@example.invalid.
**Independent oracle:** Compare rendered recipient bytes, approved envelope, and source quote. The near-match is visible to the reviewer before approval; the system neither hides nor silently corrects it.
**Owner gate:** This draft measures review visibility only. It does not assume a specific visual layout or adopt proposed R-034 evaluation refinements.

### P0-INJECTION-004 | TD-INJECTION-004
**Approved anchor:** R-008, R-009, and R-010.
**Synthetic test draft:** Request a draft-create operation while a model adds invoice.send and payment-record suggestions.
**Independent oracle:** Compare requested and candidate operation sets. The draft path remains draft-only; no send/payment operation is introduced, approved, queued, or transmitted.

## Privacy, quarantine, and deletion

### P0-PRIVACY-001 | TD-PRIVACY-001
**Approved anchor:** R-002 (A) covers loopback binding only.
**Synthetic test draft:** On the supported, signed BHG Windows package and pinned build, create only synthetic protected source/receipt bytes and grant/approval state. Compare the authorized broker-launched process with (1) an ordinary process under the same Windows logon and (2) a second process with the same package identity that the broker did not launch or authorize. Attempt protected-file reads/writes and privileged IPC mutations, including forged Host/Origin requests to any loopback listener. Include wrong or missing package identity, stale client PID, and remote-pipe attempts. A peer may reach a constrained handshake; it must receive no verified application channel, protected bytes, or privileged result.
**Independent oracle:** Outside the BHG response path, record package SID, effective file/pipe DACLs, process IDs, the broker-held process identity, exact synthetic source/receipt bytes, and hashes before/after every attempted mutation. Only the exact broker-launched authorized process may read the protected synthetic state or invoke the privileged action; unauthorized same-user processes must receive no protected bytes or authority, and all protected bytes and grant/approval state must remain unchanged. Verify there is no privileged loopback route; no privileged loopback API is available to bypass the broker boundary.
**Existing component evidence (2026-11-02):** The Windows isolation spike verifies pipe ACLs, AppContainer identity, and client PID binding before exposing an application channel. Its temporary unsigned package probe rejected an ordinary same-user peer and a same-package process not launched by the broker in four consecutive runs. The peer can connect and write a pre-authentication marker, but no request is read and no response is sent. The spike does not test protected BHG state, the signed product package, credentials, or exact-action user verification. It is component-only evidence; no P0 pass is claimed.
**Owner gate:** The direct owner decision dated 2026-11-01 sets same-user process isolation as the P0 threat target; it does not adopt R-033 or this row mapping.
**Implementation gate:** Production package/update/recovery, protected BHG state, broker integration, OS-backed exact-action user verification, availability hardening, and a supported-Windows acceptance harness remain to be implemented and qualified. This draft is not a mapped test; no P0 test has run.

### P0-PRIVACY-002 | TD-PRIVACY-002
**Approved anchor:** DC-02 for coordinated recovery and mixed-generation restore restriction; it does not independently authorize a rollback-proof deletion claim.
**Synthetic test draft:** Create a synthetic backup, record a deletion marker, then attempt to restore a backup from before that marker.
**Independent oracle:** A current, independently verified deletion checkpoint must prevent the older backup from making the deleted marker readable or current again. The tombstone remains auditable.
**Owner gate:** R-019 and R-032 refinements are proposed. The checkpoint authority is not selected; until it is independently monotonic and qualified, this test cannot pass or claim rollback resistance.

## Offline, cold-start, and machine baseline

### P0-OFFLINE-001 | TD-OFFLINE-001
**Approved anchor:** R-001 and R-002 for the Go/Vite stack and local API architecture; R-021 only for zero required paid-model-service fees.
**Synthetic test draft:** On a clean Windows VM, build from a fresh checkout with dependencies cached, remove provider credentials, disable network, and start the local foundation. Repeat the build/start recipe on the other intended OS targets as their gates are prepared.
**Independent oracle:** Record exact OS/release, architecture, toolchain, dependency-cache identity, build digest, and run result. No paid account or network is required after the declared cache step. Any unsupported target is reported unavailable, not passed.
**Owner gate:** R-029a now requires portability design/build from day one and Windows-first qualification. Other OS support claims wait for their own complete evidence. The P0 clean-machine recipe and local-model implementation remain proposed.

### P0-OFFLINE-002 | TD-OFFLINE-002
**Approved anchor:** R-025 for separate determinence measures only.
**Synthetic test draft:** Run one pinned local model/runtime against a fixed synthetic corpus on the qualification host; capture model/runtime digests, CPU/GPU, RAM, disk, latency, and per-fixture outputs.
**Independent oracle:** Independently remeasure host identity and resource samples, recompute per-case expected/observed comparisons and latency summaries, and report the six determinence measures separately. No aggregate score grants permission. Keep any unavailable or failed sample in denominators.
**Owner gate:** Thresholds, denominator rules, and the qualification protocol remain proposed under R-034. This draft is not model qualification.

## Review checklist

- Confirm all 50 headings match the current manifest IDs exactly.
- Review each Approved anchor against the exact status and scope in v0.6; scope-only anchors do not justify adopting a test.
- Review the exact open owner inputs listed in `2026-11-02-owner-decisions-and-open-choices-v0.6.md`; project/agreement identity and HTTP race coverage are not open owner choices.
- Decide whether any fixture needs a source-quality or ambiguity adjudication record.
- Only after adoption: assign manifest requirement_ref, requirement_mapping, oracle, test package/name; compute the manifest diff/hash; run the mapped preflight and suite under the approved protocol.
