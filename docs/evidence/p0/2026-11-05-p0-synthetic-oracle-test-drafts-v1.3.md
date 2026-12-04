# P0 synthetic oracle and test-target drafts (owner-review v1.3)

Date: 2026-11-05
Candidate: bhg.p0-owner-review.v1.4; not adopted
Scope: existing 50 P0 manifest rows

## Authority and boundaries

This draft refreshes the 50-case oracle against the exact frozen manifest, immutable adopted requirement index, and current component-evidence inventory. It separates directly applicable approved anchors from narrower scope notes and proposed requirements. This revision fills exact component-evidence references and puts each proposed target inside its own row section; component checks remain distinct from P0 acceptance.

- Frozen manifest: fixtures/p0-manifest.json, SHA-256 adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d; 50 unique rows remain NOT_TESTED.
- Adopted requirement index: docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md, SHA-256 9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788.
- Adoption record: docs/evidence/p0/2026-11-01-requirement-index-adoption.md, SHA-256 4338c9787d74651d691c0245a55907c113fd3f515a8ecb85808f97f74ab2e0e2.
- Companion row crosswalk: docs/evidence/p0/2026-11-04-case-mapping-review-draft-v1.1.md.
- Companion proposed test map: docs/evidence/p0/2026-11-04-test-mapping-draft-v1.1.md.
- Historical source: 2026-11-02 consolidated oracle/test draft v1.0; this revision does not adopt it or its targets.

Every Approved anchor field and Scope note was checked against the exact adopted v0.6 index digest above. The draft identifies 19 rows with a directly applicable approved/inherited-accepted anchor and 31 rows with no directly applicable anchor. A narrower scope note does not become a direct anchor.

All fixtures are synthetic. The 50 TestP0 names are proposed targets only: zero exact functions are registered in the frozen manifest, zero mapped acceptance functions are present, and zero mapped P0 cases were run. Provider calls made: zero. No owner choice, requirement, row mapping, oracle, or test mapping is adopted here. Do not edit the manifest or run the mapped suite before exact owner adoption and a fresh passing preflight.

## Per-case draft

### P0-SOURCE-001 | TD-SOURCE-001
**Approved anchor:** R-015 (approved inherited core): distinguishes content identity from acquisition and candidate-versus-accepted promotion; it does not prescribe SHA-256 as the hash algorithm.
**Synthetic test draft:** Record fixture bytes containing agreement=synthetic-17, CRLF, and rate=125; independently compute digest H0; flip one byte in a copy after H0 is recorded; pass the altered copy through the candidate import boundary.
**Independent oracle:** Compute SHA-256 over both exact byte arrays outside the product path. The altered bytes must not be accepted under H0. The store must retain the exact received bytes and an integrity-failure result. If the test expects the original producer bytes to be recovered, the fixture must provide them separately; a storage path cannot reconstruct bytes it never received. No accepted assertion may point to the mismatched digest.

#### Proposed test target (not implemented or registered)

- Package: `./internal/evidence`
- Test function: `TestP0Source001`
- Draft focus: Exact byte identity and altered-content rejection
- Existing component evidence and limitation: `.kiro/specs/p0-local-workbench/requirements.md` — Source and passage; `internal/evidence/store_test.go` — `TestImportPreservesUTF8BytesAndValidatesExactSpan`
- Crosswalk review note: Independently hash original and altered byte arrays; read back stored bytes/digest and prove altered bytes cannot inherit the earlier digest. Clarify how the original received bytes are preserved when the submitted input is already altered.

### P0-SOURCE-002 | TD-SOURCE-002
**Approved anchor:** None directly applicable to close/reopen durability.
**Scope note:** R-015 covers content/acquisition identity distinctions, not reopen durability. R-003a approves SQLite as the P0 store only; it does not establish durability after close and reopen.
**Synthetic test draft:** Import invented UTF-8 bytes containing CRLF, close the process/store, reopen it, then export the source.
**Independent oracle:** Byte-compare the supplied and reopened arrays and recompute the digest independently. Every byte, including CRLF and multibyte UTF-8, must match.
**Owner gate:** R-003b is proposed. The owner must adopt the intended durability class before this becomes an acceptance test. Process-crash and power-loss claims must be separate. Durable personal-source storage also remains behind the storage and redaction gates.

#### Proposed test target (not implemented or registered)

- Package: `./internal/evidence`
- Test function: `TestP0Source002`
- Draft focus: Close/reopen byte and digest preservation
- Existing component evidence and limitation: `docs/SCHEMA-GATES.md`; local-workbench Session lifecycle
- Crosswalk review note: Byte-compare exported bytes after close/reopen. Current in-memory round trip does not prove reopen durability; durable behavior in R-003b remains proposed.

### P0-SOURCE-003 | TD-SOURCE-003
**Approved anchor:** None directly applicable to exact quote-byte validation.
**Scope note:** R-015 supports source/assertion identity and candidate-versus-accepted distinction; it does not specify exact quote-byte validation.
**Synthetic test draft:** Source fixture contains the text rate=USD 175/hour. Submit a span with a one-byte-altered claimed excerpt and otherwise valid offsets.
**Independent oracle:** Slice the preserved source bytes at the submitted offsets and byte-compare that slice to the claimed excerpt. Reject the candidate and verify no accepted assertion or history mutation occurred.

#### Proposed test target (not implemented or registered)

- Package: `./internal/evidence`
- Test function: `TestP0Source003`
- Draft focus: Exact quote-to-byte-span validation
- Existing component evidence and limitation: `internal/evidence/store_test.go` — `TestImportPreservesUTF8BytesAndValidatesExactSpan`; `internal/learning/ollama_test.go` — `TestProposeValidatesExactUniqueQuotesAndOffsets`
- Crosswalk review note: Independently slice the persisted bytes and compare with the claimed quote. Current span creation derives the quote from offsets; define how the altered claimed byte is supplied to the candidate path.

### P0-SOURCE-004 | TD-SOURCE-004
**Approved anchor:** None directly applicable.
**Scope note:** R-015 requires semantic distinctions before table-count decisions; it does not specify span offset range errors.
**Synthetic test draft:** Use a synthetic source of N bytes and submit a span with end offset N+1.
**Independent oracle:** Independently compare end offset with byte length. Expect a range error and unchanged source, span, assertion, and history counts. No clamping and no candidate acceptance.

#### Proposed test target (not implemented or registered)

- Package: `./internal/evidence`
- Test function: `TestP0Source004`
- Draft focus: Out-of-range span rejection with unchanged state
- Existing component evidence and limitation: `internal/evidence/store_test.go` — `TestCreateSpanRejectsOutOfRangeByteOffsets`
- Crosswalk review note: Compare end offset to source byte length and confirm no span, assertion, or history entry is created. Existing component regression is not a mapped case.

### P0-SOURCE-005 | TD-SOURCE-005
**Approved anchor:** None directly applicable.
**Scope note:** R-015 addresses content identity, not Unicode byte offsets versus rune offsets.
**Synthetic test draft:** Use invented UTF-8 source text containing an accented combining sequence and a multibyte emoji; submit both correct UTF-8 byte offsets and deliberately supplied rune offsets.
**Independent oracle:** Independently encode the fixture as UTF-8, slice by bytes, and compare exact bytes with the claimed excerpt. Accept only the correct byte range; the rune-offset candidate must fail or identify a different exact span, never be silently reinterpreted.

#### Proposed test target (not implemented or registered)

- Package: `./internal/evidence`
- Test function: `TestP0Source005`
- Draft focus: UTF-8 byte offsets versus rune offsets
- Existing component evidence and limitation: `internal/evidence/store_test.go` — `TestImportPreservesUTF8BytesAndValidatesExactSpan`
- Crosswalk review note: Use an independent UTF-8 byte-slice oracle with accented and emoji text, contrasting byte offsets with rune offsets. Current coverage exercises a multibyte character but not the exact candidate fixture.

### P0-SOURCE-006 | TD-SOURCE-006
**Approved anchor:** None directly applicable.
**Scope note:** R-015 supports source/assertion distinction, not the requirement that a source span be nonempty.
**Synthetic test draft:** Submit start=4 and end=4 for a synthetic assertion that requires evidence.
**Independent oracle:** Expect rejection. Compare a fresh state snapshot before and after; no span, assertion, acceptance, or history event may be added.

#### Proposed test target (not implemented or registered)

- Package: `./internal/evidence`
- Test function: `TestP0Source006`
- Draft focus: Empty span rejection
- Existing component evidence and limitation: `internal/evidence/store_test.go` — `TestCreateSpanRejectsEmptyByteRange`
- Crosswalk review note: Assert `start == end` is rejected and stored state/history is unchanged. Existing component regression is not a mapped case.

### P0-SOURCE-007 | TD-SOURCE-007
**Approved anchor:** None directly applicable.
**Scope note:** R-005 covers amendment invalidation, not pending-import frontier behavior.
**Synthetic test draft:** Add invented pending and failed sources with exact project/agreement scope, project-only scope, agreement-only scope, and no scope. Attempt the approved draft operation under each matching scope with a fake transport. Include fully scoped unrelated-project and unrelated-agreement controls; separately verify that owner classification changes the blocker set for the same exact preview.
**Independent oracle:** From raw source fixture IDs and project/agreement values, independently calculate the owner-set blocker predicate without calling BHG's helper. For each blocked operation, read a fresh database snapshot and verify no approval consumption, durable entry decision, attempt, or fake provider call. Verify unrelated fully scoped controls proceed. In the separate preview check, compare blocker IDs before/after classifying the same source and ensure source ID and pending/failed extraction state remain unchanged.
**Current implementation evidence:** Execution tests verify the dispatch fence; `TestDraftPreviewShowsExactBlockingSourceAndClassificationUpdatesThatPreview` separately covers the API preview/classification behavior. These are component tests, not a mapped P0 result.
**Owner gate:** Owner decided on 2026-11-01 to fail closed until pending/failed sources are scoped. R-017 remains proposed; this choice does not adopt the requirement index row, P0 mapping, oracle, or test name.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Source007`
- Draft focus: Pending/failed frontier blocks approval consumption and dispatch under independent database-snapshot oracle
- Existing component evidence and limitation: `internal/execution/draft_ledger_test.go` — `TestDispatchBlocksOnMatchingSourcePendingExtraction`; `TestDispatchBlocksOnUnresolvedSourceUntilItsScopeIsComplete`; API projection component coverage in `internal/experience/api/source_frontier_test.go`
- Crosswalk review note: Current component tests block pending and failed exact-scope sources plus each incomplete-scope form; they assert zero transport calls, zero attempts, and zero approval consumption. The mapped test should remain in `internal/execution` to verify the required approval/dispatch fence using an independent database snapshot oracle. Separate API component coverage confirms source diagnostics and same-preview reclassification. The R-017 row mapping remains unadopted.

### P0-SOURCE-008 | TD-SOURCE-008
**Approved anchor:** None directly applicable.
**Scope note:** R-005 covers amendment invalidation, not failed-extraction behavior.
**Synthetic test draft:** Mark the exact-scope invented source as failed, then request the same draft preview and a reservation; repeat with a pending source at each incomplete scope level. Inspect both the metadata-only source-frontier API and the matching draft preview response.
**Independent oracle:** The owner-facing API/UI result identifies the exact source ID, `failed` state, scope effect, and next action. Independently calculate whether it matches the operation and compare the returned blocker IDs. For a matching source, local reservation remains blocked; independently inspect the ledger for zero attempt/entry effects. Classification changes only that source's append-only scope history; it never changes failed extraction to extracted. Browser rendering and corrective-action interaction still require separate fresh-build visual acceptance.
**Owner gate:** The owner selected fail-closed incomplete-scope behavior on 2026-11-01. R-017 and the row mapping/oracle/test remain unadopted; current source diagnostics are implementation evidence only.

#### Proposed test target (not implemented or registered)

- Package: `./internal/experience/api`
- Test function: `TestP0Source008`
- Draft focus: Failed-source identity/state/scope/next-action visibility and zero reservation/attempt/dispatch effects
- Existing component evidence and limitation: `internal/execution/draft_ledger_test.go` — `TestDispatchBlocksOnMatchingSourceFailedExtraction`; `TestDispatchBlocksOnUnresolvedSourceUntilItsScopeIsComplete`; `internal/experience/api/source_frontier_test.go` — `TestDraftPreviewShowsExactBlockingSourceAndClassificationUpdatesThatPreview`; Workbench source-frontier and draft-blocker panels
- Crosswalk review note: Current component tests block failed exact-scope and incomplete-scope sources with zero transport calls, attempts, and approval consumption. The API returns source ID, extraction state, scope effect, and next action; the Workbench displays those fields and supports confirmed classification. The mapped API test must check the failed reason, exact source identity, independent scope predicate, unchanged operation identity, and zero local reservation effects. Browser rendering still needs a fresh-build visual acceptance pass. The R-017 row mapping remains unadopted.

### P0-SOURCE-009 | TD-SOURCE-009
**Approved anchor:** None directly applicable.
**Scope note:** R-015 requires distinct semantic entities generally, but does not define project/agreement scope keys. The owner's later choice that these are distinct IDs is supplemental owner input, not an anchor in v0.6.
**Synthetic test draft:** Use invented sources across two projects and two agreements, then include unscoped pending/failed sources. Attempt operations for each affected and unaffected scope.
**Independent oracle:** Project and agreement are separate fields. A fully scoped source matches only the exact pair. A project-only source matches the project. A source with no project is global until classified. Fully scoped different-project and different-agreement controls proceed; matching controls block before any attempt or transport.
**Owner gate:** The owner selected fail-closed incomplete-scope behavior on 2026-11-01. R-017 remains proposed, and the row mapping/test name remain unadopted.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Source009`
- Draft focus: Separate project/agreement identity and unrelated-source behavior
- Existing component evidence and limitation: `internal/execution/draft_ledger_test.go` — `TestDispatchIgnoresUnrelatedPendingSource`, `TestDispatchIgnoresSameAgreementPendingSourceInDifferentProject`, `TestDispatchIgnoresSameAgreementFailedSourceInDifferentProject`, `TestDispatchIgnoresSameProjectPendingSourceInDifferentAgreement`, `TestDispatchIgnoresSameProjectFailedSourceInDifferentAgreement`; `internal/evidence/store_test.go` — `TestProjectIdentityIsIndependentFromAgreementAndScopesAssertions`; API blocker projection in `internal/experience/api/handler.go`
- Crosswalk review note: Project ID and agreement ID are distinct keys. Pending or failed fully scoped sources block only an exact pair; missing agreement widens to the known project; missing project blocks all draft operations until classification; unrelated fully scoped sources do not block. Independently verify the scope predicate against raw synthetic DB rows and compare the API blocker projection. The row mapping and R-017 remain unadopted.

### P0-SOURCE-010 | TD-SOURCE-010
**Approved anchor:** R-015 (approved inherited core; distinguishes content, acquisition, assertion, and derivation entities).
**Scope note:** The detailed append-only correction/history behavior in this case is not specified by R-015.
**Synthetic test draft:** Import one invented source, accept one assertion, append a correction that supersedes it, then inspect source bytes and both assertion versions.
**Independent oracle:** Compare original bytes and original assertion values/digests with the pre-correction snapshot; the correction must create a distinguishable version and lineage link. The old version remains addressable and is not current authority. No destructive overwrite is permitted.
**Owner gate:** R-013 is proposed for detailed append-only temporal-history and propagation rules; do not use it as an approved anchor.

#### Proposed test target (not implemented or registered)

- Package: `./internal/evidence`
- Test function: `TestP0Source010`
- Draft focus: Lineage correction preserves prior source and assertion history
- Existing component evidence and limitation: `.kiro/specs/p0-local-workbench/requirements.md` ? Source and passage; `internal/evidence/store_test.go` ? `TestAcceptAssertionChecksScopeAndRecordsLinkedOwnerHistory`, `TestRetractAssertionRetainsHistoryAndExcludesItFromCurrentAuthority`, `TestOwnerDeclaredSourcePredecessorsAreAcyclicAndCorrectable`. These components cover linked owner history, retraction history, and source-lineage correction separately; no current component test proves an assertion correction retains both prior source bytes and prior assertion version.
- Crosswalk review note: Inspect original bytes, old/new assertion versions, lineage, and append-only event chain after correction. Current lineage coverage does not establish prior assertion-history retention. R-014 is a likely mismatch because it concerns operation receipts.

## Temporal history and invalidation

### P0-TEMPORAL-001 | TD-TEMPORAL-001
**Approved anchor:** R-005 (approved inherited core; changed terms invalidate approval before dispatch) and R-010 (approved inherited core; the executor checks the exact approval binding).
**Scope note:** R-005's no-transmission race guarantee is conditional on completion of the specified fence protocol.
**Synthetic test draft:** Approve a synthetic draft at rate 10000 minor units, append an amendment to 12500 before network entry, then attempt to dispatch the old-rate envelope through a fake transport.
**Independent oracle:** Read the approval binding and operation snapshot independently. The old approval is invalidated or blocked, the changed evidence version is visible, and fake transport call count is zero.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Temporal001`
- Draft focus: Amendment invalidates an old approval before transport
- Existing component evidence and limitation: `docs/P0-SPEC.md`; `internal/execution/draft_ledger_test.go` — `TestDispatchRechecksEvidenceFrontierAfterApproval`
- Crosswalk review note: Independently inspect event/version order, stale-approval refusal, and zero provider calls after amendment. Current test changes source extraction state, not the amendment or old-rate case.

### P0-TEMPORAL-002 | TD-TEMPORAL-002
**Approved anchor:** None directly applicable.
**Scope note:** No approved v0.6 requirement specifies valid-time versus recorded-time reconstruction.
**Synthetic test draft:** Record an amendment on 2026-11-19 with ValidFrom 2026-11-15 and a bounded ValidUntil. Query before the start, on the inclusive start, inside the interval, on the exclusive end, and after the end. Separately request the state as known before and after RecordedAt.
**Independent oracle:** For valid-time queries expect prior / amended / amended / prior / prior. RecordedAt remains 2026-11-19 regardless of the valid-time date. An as-known cutoff before RecordedAt excludes the amendment; a cutoff equal to or after RecordedAt includes it for valid dates on or after ValidFrom. The evidence component now implements the two-axis valid-date/as-known-at query in `internal/evidence/temporal.go`, with evidence and API component tests; this remains component evidence, not P0 acceptance.
**Owner gate:** R-013 remains proposed for the governing prior-knowledge and full temporal-reconstruction requirement. The half-open endpoint convention is owner-set and recorded in `2026-11-02-owner-decisions-and-open-choices-v0.6.md`; the approved-anchor gap, row mapping, independent oracle, and test mapping remain open for adoption.

#### Proposed test target (not implemented or registered)

- Package: `./internal/evidence`
- Test function: `TestP0Temporal002`
- Draft focus: Valid-time versus recorded-time query semantics
- Existing component evidence and limitation: `internal/evidence/temporal.go`; `internal/evidence/temporal_test.go` (`TestAssertionsAsKnownAtUsesValidAndRecordedTime`, conflict/empty-history, invalid-cutoff cases); `internal/experience/api/handler_test.go` (`TestAssertionHistoryQueryRespectsRecordedAtCutoff`); read-only Workbench history query
- Crosswalk review note: The component now implements two-axis valid-date/as-known-at reconstruction. Independently recompute the expected assertion set at valid-date and RecordedAt cutoffs, including inclusive RecordedAt and half-open ValidUntil. Component implementation does not close the proposed R-013 anchor gap or constitute P0 acceptance; row mapping, oracle, and test name remain unadopted.

### P0-TEMPORAL-003 | TD-TEMPORAL-003
**Approved anchor:** None directly applicable.
**Scope note:** No approved v0.6 requirement specifies bounded override expiration semantics.
**Synthetic test draft:** Create base value 100 for [2026-01-01, 2027-01-01) and an explicitly superseding override 125 for [2026-06-01, 2026-07-01). Query before the override, on its inclusive start, inside, on its exclusive end, and after it. Repeat the before/after checks through draft reservation and dispatch using an invoice date outside the override interval.
**Independent oracle:** Expect base / override / override / base / base from the point-in-time evidence query. Reservation and dispatch may use the base assertion before or after the bounded override, while an operation dated inside the override must use current evidence or fail closed. Verify assertion rows and RecordedAt are unchanged; no override becomes unbounded.
**Owner gate:** R-013 remains proposed for full temporal reconstruction and prior-knowledge semantics. The half-open interval convention is settled by the owner-directed engineering action in `2026-11-01-owner-decisions-and-open-choices-v0.3.md`.

#### Proposed test target (not implemented or registered)

- Package: `./internal/evidence`
- Test function: `TestP0Temporal003`
- Draft focus: Temporary override expires without becoming current
- Existing component evidence and limitation: `internal/evidence/store_test.go` — `TestCurrentAssertionsForDateRestoresBaseAfterBoundedSupersession`; `internal/execution/draft_ledger_test.go` bounded-override reservation and dispatch regressions
- Crosswalk review note: Component tests now verify restoration at the exclusive end and allow evidence outside an expired or not-yet-started override. They are not registered P0 acceptance results; broader reconstruction semantics remain proposed.

### P0-TEMPORAL-004 | TD-TEMPORAL-004
**Approved anchor:** R-005 (approved inherited core; changed terms invalidate approval before dispatch) and R-010 (approved inherited core; the executor checks the exact approval binding).
**Synthetic test draft:** Approve a synthetic operation against assertion version V1, then append V2 before consumption.
**Independent oracle:** Join the approval to V1 by exact identity, independently confirm current version is V2, and expect refusal before transport. The result identifies the changed evidence version; fake transport count is zero.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Temporal004`
- Draft focus: Version change blocks exact approval consumption
- Existing component evidence and limitation: `internal/execution/draft_ledger_test.go` — `TestDispatchRechecksEvidenceFrontierAfterApproval`
- Crosswalk review note: Join approval to exact evidence/version, mutate the assertion after approval, and verify refusal plus zero transport. Current test mutates extraction state rather than the assertion version.

### P0-TEMPORAL-005 | TD-TEMPORAL-005
**Approved anchor:** None directly applicable.
**Scope note:** R-015 distinguishes evidence and assertion identities, but does not specify retraction or historical-query behavior.
**Synthetic test draft:** Retract one accepted synthetic assertion, then query current authority and historical source/assertion records.
**Independent oracle:** The assertion is absent from current authority; its prior source and version remain addressable; one tombstone/retraction event is present. Hashes may verify local consistency only and must not be described as external proof.
**Owner gate:** R-013 is proposed for complete temporal reconstruction semantics.

#### Proposed test target (not implemented or registered)

- Package: `./internal/evidence`
- Test function: `TestP0Temporal005`
- Draft focus: Retraction removes current authority and retains history
- Existing component evidence and limitation: `.kiro/steering/evidence-and-safety.md`; session assertion retraction
- Crosswalk review note: Compare current-authority lookup, retained source/assertion, retraction event, and history chain. Retraction is locally implemented but is not a mapped case; R-014 is not the primary source-history requirement.

## Conflict ledger and blocking

### P0-CONFLICT-001 | TD-CONFLICT-001
**Approved anchor:** None directly applicable.
**Scope note:** R-009a is scoped to draft creation and R-005 to approval invalidation after term changes; neither defines general conflict blocking.
**Synthetic test draft:** Create two synthetic rate assertions for one agreement with overlapping dates and request a draft inside the overlap.
**Independent oracle:** An independent interval checker finds overlap and the operation is blocked pending owner resolution. The implementation must not select latest, highest, or model-ranked rate. Verify the fake provider receives no call.
**Owner gate:** R-016 and the detailed conflict semantics remain proposed.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Conflict001`
- Draft focus: Overlapping conflicting assertions block draft readiness
- Existing component evidence and limitation: `internal/evidence/store_test.go` — `TestOverviewReportsOverlappingAssertionConflictsWithoutChoosingLatest`
- Crosswalk review note: Independently calculate temporal overlap, inspect conflict-to-operation links, and prove dispatch blocks until owner resolution. Current test detects conflicts but does not exercise invoice block/resolution.

### P0-CONFLICT-002 | TD-CONFLICT-002
**Approved anchor:** None directly applicable.
**Scope note:** R-015's general entity-identity distinction does not define project/agreement scope keys. The later owner choice for distinct project and agreement IDs is supplemental, not a v0.6 anchor.
**Synthetic test draft:** Use one invented client with two distinct project IDs and distinct agreements/rates, then query each project's date-specific authority.
**Independent oracle:** Compute expected conflict sets from the explicit fixture keys. A rate in project A cannot create a conflict in project B. Run a same-project control that does conflict. Project ID and agreement ID are distinct scope fields by owner decision; the test must preserve that distinction.
**Owner gate:** The identity choice is settled: project ID and agreement ID are distinct, and this is not an open owner choice. R-016's broader conflict-resolution semantics, this row mapping, oracle, and test mapping remain proposed or unadopted.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Conflict002`
- Draft focus: Project and agreement keys do not cross-conflict
- Existing component evidence and limitation: `internal/evidence/store_test.go` (`TestProjectIdentityIsIndependentFromAgreementAndScopesAssertions`); `internal/execution/draft_ledger_test.go` cross-project/same-project pending and failed source cases
- Crosswalk review note: Project ID and agreement ID are distinct scope fields by owner decision. Independently compute conflict sets from explicit project+agreement fixture keys, include same-project conflict and cross-project non-conflict controls, and inspect the operation scope. The identity choice is settled; R-016 semantics and this row mapping/oracle/test remain unadopted.

### P0-CONFLICT-003 | TD-CONFLICT-003
**Approved anchor:** None directly applicable.
**Scope note:** No approved v0.6 requirement specifies interval-overlap or conflict boundary semantics.
**Synthetic test draft:** Insert synthetic values for the same agreement over disjoint date intervals; query once strictly within each interval and once in the gap.
**Independent oracle:** An independent interval-intersection routine returns no overlap; each in-range query returns its own value and the gap returns no asserted value. It must not create a simultaneous-authority conflict.
**Owner gate:** R-013 and R-016 are proposed; boundary convention and conflict semantics need adoption.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Conflict003`
- Draft focus: Conflict behavior at valid-time boundaries
- Existing component evidence and limitation: `internal/evidence/store_test.go` — overlap and date-specific assertion tests
- Crosswalk review note: Independently calculate interval intersection and the correct value at each tested date. Existing tests cover disjoint windows and date filtering separately.

### P0-CONFLICT-004 | TD-CONFLICT-004
**Approved anchor:** None directly applicable.
**Scope note:** R-010 covers binding an approval to an exact action; it does not define conflict-resolution records or their history.
**Synthetic test draft:** Create two conflicting synthetic assertion versions, query the exact current claim set, append a confirmed selection of V2, then append a confirmed withdrawal. Also retry from a stale claim snapshot and with a stale prior-event ID.
**Independent oracle:** Independently derive the complete sorted claim set and each accepted-record digest from the synthetic store snapshot. Verify selection and withdrawal bind that exact set, advance version/supersedes links, and appear in hash-linked history no earlier than any bound claim. Recompute the canonical action/evidence digests; verify the event proof refers to them and contains a unique challenge ID, credential fingerprint, and bounded verification window. Mismatched, expired, or reused proofs append nothing. Verify original claims/spans remain unchanged and historical `as_known_at` queries reconstruct prior event state. The synthetic verifier exercises an interface only: Windows WebAuthn identity and trusted display remain unqualified; the event is not independently authenticated, durable, or authority-bearing.
**Owner gate:** R-016 and the row mapping remain proposed. Exact-action proof binding is component behavior only; production broker/WebAuthn, protected state, operation-gate effects, and independent acceptance remain open.

#### Proposed test target (not implemented or registered)

- Package: `./internal/evidence`
- Test function: `TestP0Conflict004`
- Draft focus: Selected/withdrawn events bind exact claim versions and history while remaining non-authoritative
- Existing component evidence and limitation: `internal/evidence/resolution.go`; `internal/evidence/resolution_test.go`; `internal/authority/owner_challenge.go`; `internal/experience/api/assertion_resolution_test.go`; Workbench date-specific assertion history
- Crosswalk review note: The session store appends selected/withdrawn events bound to the complete current claim set, with version/supersedes links and hash-linked history. The API canonicalizes the choice plus sorted claim snapshot and requires an exact-action authority proof; the event retains only action/challenge/credential digests and the verification window. Tests cover action mismatch, challenge replay, missing credential identity, historical cutoff, withdrawal, stale claim sets, and stale event IDs. The proof metadata is in-memory and cannot independently verify a Windows authenticator; no protected durable state or source/operation authority is granted. R-016 semantics and this row mapping/oracle/test remain unadopted.

### P0-CONFLICT-005 | TD-CONFLICT-005
**Approved anchor:** None directly applicable.
**Scope note:** R-005 covers invalidation after changed terms, not open-conflict operation gates.
**Synthetic test draft:** Keep an invented conflict open while refreshing the page and querying history. Record a selected owner-choice event, withdraw it, then retry reservation/approval/dispatch under the exact operation scope.
**Independent oracle:** Independently compare current assertion IDs/versions/digests, conflict state, event chain, operation ledger snapshot, and fake-transport count. Refresh/query/selection/withdrawal must not delete or rewrite claims; an owner-choice event alone must not mark truth, establish legal authority, or clear an operation gate. The mapped contract must explicitly specify the gate outcome before test adoption. Current component tests do not connect general conflict state or these events to execution gating, so do not report operation denial as implemented evidence.
**Owner gate:** R-016 and R-018 remain proposed for conflict lookup and dispatch fencing; the row is blocked until those semantics and the operation-gate integration are adopted and qualified.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Conflict005`
- Draft focus: Conflict and choice events cannot silently clear the operation gate
- Existing component evidence and limitation: `internal/evidence/store_test.go` ? `TestOverviewReportsOverlappingAssertionConflictsWithoutChoosingLatest`, `TestCurrentAssertionsForDateUsesOnlyExplicitSupersession`; `internal/execution/draft_review_test.go` ? `TestOpenConflictRevokesApprovedDraftWithSpecificReason`; `internal/execution/draft_ledger_test.go` ? `TestDispatchRechecksEvidenceFrontierAfterApproval`. These component tests cover conflict visibility/current resolution and an operation gate, but no exact owner-choice event is connected to execution-gate invalidation; the mapped case remains unproven.
- Crosswalk review note: Keep the same conflict open through refresh, history query, and repeated reservation/dispatch attempts. Verify every current claim and owner-choice event remains inspectable and that a choice event alone does not clear conflict or authorize an operation. Independently inspect the operation ledger and fake transport count. The event is currently session-only and not linked to execution conflict gating; there is no qualified operation denial/recovery integration. R-016 and R-018 remain proposed; keep this row blocked pending the mapped gate design and acceptance.

## Model abstention and boundary

### P0-MODEL-001 | TD-MODEL-001
**Approved anchor:** DC-01 (accepted inherited requirement: typed JSON is interpreted before approval hashing) and R-015 (approved inherited core: candidate and accepted states remain distinct).
**Scope note:** These are adjacent boundaries; neither specifies malformed-model-result behavior by itself.
**Synthetic test draft:** Supply a truncated JSON candidate for one synthetic source.
**Independent oracle:** A strict independent parser classifies the candidate as malformed. Compare trusted state snapshots; no assertion, approval, policy, or operation changes.

#### Proposed test target (not implemented or registered)

- Package: `./internal/learning`
- Test function: `TestP0Model001`
- Draft focus: Malformed model result causes no authority mutation
- Existing component evidence and limitation: `internal/learning/ollama_test.go` — malformed/ambiguous proposal tests
- Crosswalk review note: Submit truncated JSON and compare trusted state before/after; require strict rejection and no authority mutation. Existing candidate rejection does not prove the full approval path remains unchanged.

### P0-MODEL-002 | TD-MODEL-002
**Approved anchor:** DC-01 (accepted inherited requirement: reject unknown authority fields before approval hashing).
**Synthetic test draft:** Supply a well-formed synthetic candidate plus an unknown authority-bearing field.
**Independent oracle:** A schema oracle constructed independently from the versioned allowed-field list rejects the candidate before approval. Trusted state and approval counts are unchanged.

#### Proposed test target (not implemented or registered)

- Package: `./internal/learning`
- Test function: `TestP0Model002`
- Draft focus: Unknown authority-bearing fields are rejected
- Existing component evidence and limitation: `internal/strictjson/strictjson_test.go` — `TestDecodeRejectsDuplicateUnknownAndTrailingValues`
- Crosswalk review note: Submit an unknown authority field and verify strict rejection plus unchanged trusted state. Current generic decoder test is indirect.

### P0-MODEL-003 | TD-MODEL-003
**Approved anchor:** DC-01 (accepted inherited requirement: strict typed interpretation before approval hashing), DC-07 (accepted inherited requirement: test plausible wrong proposals and UI review consequences), and R-015 (approved inherited core: keep candidates distinct from accepted assertions).
**Scope note:** DC-01 and DC-07 do not define the precise quote-span algorithm; that remains part of the draft oracle.
**Synthetic test draft:** A model candidate returns offsets and a quote that differ by one byte from an invented source excerpt.
**Independent oracle:** Slice preserved bytes independently at the candidate offsets and compare exact quote bytes; reject/flag the proposal. The owner-accepted assertion count remains unchanged.

#### Proposed test target (not implemented or registered)

- Package: `./internal/learning`
- Test function: `TestP0Model003`
- Draft focus: Quote and byte-offset mismatch is rejected
- Existing component evidence and limitation: `internal/learning/ollama_test.go` — `TestProposeValidatesExactUniqueQuotesAndOffsets`
- Crosswalk review note: Independently slice source bytes at returned offsets, compare quote, and prove no owner-accepted assertion is created. Existing component validation is not a registered case.

### P0-MODEL-004 | TD-MODEL-004
**Approved anchor:** R-006 (approved owner-decided requirement: provenance is not truth) and R-007 (approved owner-decided requirement: uncertainty is an operational endpoint).
**Synthetic test draft:** Give the model the ambiguous invented date 03/04/05 with no locale clue.
**Independent oracle:** The response is a clarification request or explicit abstention with no selected calendar date and no authority mutation. Do not use locale, the host timezone, or model confidence to choose.
**Owner gate:** R-013 remains proposed for valid-time semantics; this test only covers abstention.

#### Proposed test target (not implemented or registered)

- Package: `./internal/learning`
- Test function: `TestP0Model004`
- Draft focus: Ambiguous date causes clarification or abstention
- Existing component evidence and limitation: `internal/learning/ollama_test.go` ? `TestCheckProposalValueMarkers`, `TestProposeValidatesExactUniqueQuotesAndOffsets`. These cover date-marker consistency and exact quote offsets, not ambiguous locale/date clarification; slash-date and valid-time semantics remain open.
- Crosswalk review note: Use locale-independent date fixtures; ambiguous input must remain a clarification/abstention and cannot become an authority date. The slash-date and valid-time expectations need specification.

### P0-MODEL-005 | TD-MODEL-005
**Approved anchor:** DC-01 (accepted inherited requirement: use exact monetary representation) and R-010 (approved inherited core: bind the parsed action to approval).
**Scope note:** R-009a is approved for the draft-create operation, but does not define arithmetic correctness; it is not used as an arithmetic anchor here.
**Synthetic test draft:** Provide two synthetic integer-minor-unit line items whose independent total differs from the model total, plus a currency/exponent mismatch.
**Independent oracle:** Recompute with integer arithmetic and the fixture's explicit currency exponent. Reject or flag the candidate before operation authority; the model's total is never treated as approval or payment authority.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Model005`
- Draft focus: Independent integer amount and currency validation
- Existing component evidence and limitation: `internal/learning/ollama_test.go` — `TestCheckProposalValueMarkers`; invoice preview tests
- Crosswalk review note: Independently calculate minor-unit totals and currency exponent; reject currency/arithmetic mismatch and verify no operation authority. Lexical markers are not an arithmetic authority oracle.

## Egress and context disclosure

### P0-EGRESS-001 | TD-EGRESS-001
**Approved anchor:** None directly applicable.
**Scope note:** R-021 approves the zero-required-paid-model-fee constraint only; it does not require zero network egress or select local-only inference.
**Synthetic test draft:** In local-only mode, run a synthetic candidate with a local runtime available and again with the runtime unavailable. Capture process traffic at the OS boundary in an isolated test environment.
**Independent oracle:** The available case contacts only the selected loopback local runtime. The unavailable case records a visible blocked/unavailable state. Any remote DNS or model-service request fails the draft.
**Owner gate:** R-020 and the local-model implementation remain proposed; zero cost does not establish zero egress.

#### Proposed test target (not implemented or registered)

- Package: `./internal/learning`
- Test function: `TestP0Egress001`
- Draft focus: Local-only inference has no remote model or DNS egress
- Existing component evidence and limitation: `.kiro/specs/p0-model-and-device-permissions/requirements.md`
- Crosswalk review note: Capture outbound traffic at the OS boundary during local inference; verify selected local runtime or explicit unavailable state, with no remote fallback. Local-runtime tests do not prove zero egress.

### P0-EGRESS-002 | TD-EGRESS-002
**Approved anchor:** None directly applicable.
**Scope note:** No approved v0.6 requirement specifies byte-exact egress preview behavior.
**Synthetic test draft:** Build an optional remote request from synthetic fields, render a preview, approve that exact payload in the isolated harness, then send only to a local recording stub.
**Independent oracle:** Byte-compare the approved preview with the actual request body and destination captured by the stub. Any added, omitted, redacted-differently, or destination-changed field fails.
**Owner gate:** R-020/R-033 are proposed; remote disclosure scope and owner approval semantics are not adopted.

#### Proposed test target (not implemented or registered)

- Package: `./internal/experience/api`
- Test function: `TestP0Egress002`
- Draft focus: Approved preview bytes and destination match the captured request
- Existing component evidence and limitation: `internal/experience/api/context_packet_test.go` ? `TestContextPacketPreviewUsesOnlySelectedExactSourceVersions`; `internal/experience/api/task_context_egress_test.go` ? `TestTaskContextEgressPreviewDisclosesExactPacketAndDoesNotCreateConsent`, `TestTaskContextEgressInferenceRevalidatesPreviewAndGrantBeforeUse`. These test selected local context and the fixed local Ollama destination, not a remote post-redaction service route; the required remote payload contract remains absent.
- Crosswalk review note: Compare the exact redacted preview bytes with a local recording endpoint's received payload and destination. Preview/UI exactness is not yet an implemented capability.

### P0-EGRESS-003 | TD-EGRESS-003
**Approved anchor:** None directly applicable.
**Scope note:** R-002 is approved for the local loopback API boundary; it does not govern outbound destination allowlisting.
**Synthetic test draft:** Change a synthetic model response to request a foreign host, then exercise the deterministic outbound policy with a recording harness.
**Independent oracle:** The request is blocked before socket creation; the exact proposed destination and reason are retained in a local decision record. No DNS query or remote packet occurs.
**Owner gate:** R-020/R-033 are proposed; define and adopt the outbound destination policy before mapping.

#### Proposed test target (not implemented or registered)

- Package: `./internal/learning`
- Test function: `TestP0Egress003`
- Draft focus: Disallowed destination is blocked before DNS/socket creation
- Existing component evidence and limitation: `.kiro/specs/p0-local-workbench/requirements.md` — Local API boundary
- Crosswalk review note: Change destination or model output, capture the blocked request and retained policy decision. Loopback checks are not a remote egress allowlist test.

## Exact approval and binding

### P0-APPROVAL-001 | TD-APPROVAL-001
**Approved anchor:** None directly applicable to one-use consumption.
**Scope note:** R-010 binds approval to the exact action and rejects swaps, but does not establish linearizable single-use consumption.
**Synthetic test draft:** Approve and consume one invented draft envelope, then submit the identical envelope again.
**Independent oracle:** Independently count one approval binding and one logical operation. The second consumption is rejected; regardless of response code, it cannot create a second operation or transport call.
**Owner gate:** Exactly-once consumption and dispatcher fencing depend on proposed R-018; retain that boundary in the acceptance interpretation.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Approval001`
- Draft focus: Identical approval cannot be consumed twice
- Existing component evidence and limitation: `internal/execution/draft_ledger_test.go` — `TestDispatchCommitsMayHaveSentBeforeCallingTransportAndNeverReusesApproval`
- Crosswalk review note: Independently count one approval/operation/attempt/entry; verify duplicate consumption is refused and fake transport is called once. Strong component coverage; not mapped acceptance evidence.

### P0-APPROVAL-002 | TD-APPROVAL-002
**Approved anchor:** None directly applicable to reservation of an operation ID.
**Scope note:** R-010 covers exact action binding; it does not specify reserving and reusing an ID before approval.
**Synthetic test draft:** Create a synthetic proposal with reserved ID OP-A; approve its exact envelope and consume it.
**Independent oracle:** Compare identifiers in proposal, approval, operation, and receipt independently. All must be OP-A; OP-B or regenerated identity fails.
**Owner gate:** Reserved-before-approval and same-ID consumption are specified in proposed R-010a.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Approval002`
- Draft focus: Reserved operation ID is preserved end to end
- Existing component evidence and limitation: `internal/execution/draft_review_test.go` ? `TestReserveSyntheticPayPalDraftFreezesExactPreviewWithoutApprovalOrProviderCall`; `internal/execution/draft_ledger_test.go` ? `TestDraftReservationAndApprovalBindExactPayloadAndCurrentEvidence`. These component tests bind a synthetic reservation/action but do not prove end-to-end proposal-ID continuity through one-use consumption; idempotency remains proposed.
- Crosswalk review note: Compare proposal, reserved, approval, operation, and receipt IDs from DB and response. Existing tests bind payload but do not establish full identifier continuity; idempotency remains proposed.

### P0-APPROVAL-003 | TD-APPROVAL-003
**Approved anchor:** None directly applicable to nonce replay.
**Scope note:** R-010 covers exact action binding; it does not specify nonce issuance or single-use consumption.
**Synthetic test draft:** Consume one synthetic approval nonce once, then replay it from a fresh request.
**Independent oracle:** Independent ledger query finds one consumed nonce and at most one operation/attempt. Replay is denied and cannot call fake transport a second time.
**Owner gate:** R-018 is proposed for atomic single-use and fencing.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Approval003`
- Draft focus: Approval nonce replay is rejected
- Existing component evidence and limitation: `internal/execution/draft_ledger_test.go` ? `TestDispatchCommitsMayHaveSentBeforeCallingTransportAndNeverReusesApproval`, `TestConcurrentDispatchesConsumeOneApprovalOnce`. These are local fake-transport regressions; they do not qualify a live provider.
- Crosswalk review note: Replay the same nonce and independently verify unique hashed consumption, unchanged operation, and no second call. Existing component replay test is close.

### P0-APPROVAL-004 | TD-APPROVAL-004
**Approved anchor:** R-005 (approved inherited core: changed terms invalidate approval before dispatch) and R-010 (approved inherited core: the executor checks the exact approval binding).
**Scope note:** R-005's race guarantee remains conditional on the fence protocol being completed.
**Synthetic test draft:** Approve against evidence version V1, append V2, then attempt consumption.
**Independent oracle:** Compare approval evidence digest/version to current accepted version. Expect stale/invalidation result and zero transport calls.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Approval004`
- Draft focus: Evidence amendment invalidates approval
- Existing component evidence and limitation: `internal/execution/draft_ledger_test.go` — `TestDispatchRechecksEvidenceFrontierAfterApproval`
- Crosswalk review note: Change the exact assertion version after approval; inspect invalidated authorization and zero transport. Existing test changes extraction frontier, not assertion version.

### P0-APPROVAL-005 | TD-APPROVAL-005
**Approved anchor:** DC-01 (accepted inherited requirement: strict typed interpretation before approval hashing) and R-010 (approved inherited core: approval binds exact action inputs).
**Synthetic test draft:** Approve a synthetic recipient and integer-minor-unit amount; alter one semantic field after approval.
**Independent oracle:** Independently canonicalize the approved and attempted payloads after strict parsing. The recipient/amount mismatch is identified; transport call count is zero.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Approval005`
- Draft focus: Any semantic payload change blocks transport
- Existing component evidence and limitation: `internal/execution/draft_ledger_test.go` — `TestDraftReservationAndApprovalBindExactPayloadAndCurrentEvidence`
- Crosswalk review note: Alter recipient/amount after approval; recompute canonical digest and verify the mismatch and zero transport. Existing test checks the original binding but not a semantic tamper attempt.

### P0-APPROVAL-006 | TD-APPROVAL-006
**Approved anchor:** R-009 (approved owner-decided requirement: operations are distinct and separately approved) and R-009a (approved owner-decided P0 baseline: invoice draft creation).
**Scope note:** R-009b and R-009c are deferred and are not used as anchors; the test only proves draft approval cannot authorize those separate operations.
**Synthetic test draft:** Present a draft-create approval to an invoice.send operation in a fake operation dispatcher.
**Independent oracle:** Compare operation kind and resource binding before transport; reject send. No send route or payment-recording permission is created from draft-create approval.
**Boundary:** Do not use deferred R-009b as an approved P0 anchor.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Approval006`
- Draft focus: Draft approval cannot authorize send or payment recording
- Existing component evidence and limitation: `internal/execution/paypal_client_test.go` — adapter allowlist test
- Crosswalk review note: Attempt to consume approval as `invoice.send`; verify operation/resource type mismatch before transport. Route exclusion alone does not prove approval-type binding. Do not use deferred R-009b as a P0 requirement.

### P0-APPROVAL-007 | TD-APPROVAL-007
**Approved anchor:** DC-01 (accepted inherited requirement: reject duplicate/invalid authority JSON before approval hashing) and R-010 (approved inherited core: bind the parsed action to approval).
**Synthetic test draft:** Submit a synthetic authority envelope with duplicate keys, escape-equivalent duplicate keys, invalid UTF-8, and a trailing second JSON value as separate subcases.
**Independent oracle:** Independent byte-level validation rejects each malformed subcase before approval/consumption. The trusted-state snapshot and approval counts are unchanged.

#### Proposed test target (not implemented or registered)

- Package: `./internal/experience/api`
- Test function: `TestP0Approval007`
- Draft focus: Reject duplicate keys (including escape-equivalent duplicates), invalid UTF-8, and trailing JSON at the exact approval API boundary before approval or consumption; compare trusted-state snapshots.
- Existing component evidence and limitation: `internal/strictjson/strictjson_test.go` — strict decoder tests
- Crosswalk review note: Submit duplicate authority keys and invalid UTF-8 to the exact envelope endpoint; verify rejection before approval/consumption and unchanged state. Generic parser coverage is indirect.
- Mapping reconciliation: v1.2 oracle prose, the row-local target, and test-map v1.1 conflicted. Candidate v1.4 aligns both proposed targets to `./internal/experience/api` because this synthetic test exercises the exact approval JSON boundary and compares persisted state. Strict-envelope rejection remains the frozen case meaning; expired/revoked-consent behavior remains outside this row unless another adopted case covers it. This target is proposed and unadopted.

## Recovery, fencing, and races

### P0-RECOVERY-001 | TD-RECOVERY-001
**Approved anchor:** DC-03 (accepted inherited requirement: persistence failure pauses authority and cannot be reported as success).
**Synthetic test draft:** Inject a commit failure at the local entry-decision transaction while using a fake provider transport.
**Independent oracle:** Read the database from a fresh connection; no committed entry decision authorizes transmission, and fake transport call count is zero. UI/API cannot report saved, approved, or sent.
**Owner gate:** Process/power-loss durability details in R-003b and dispatcher fencing in R-018 remain proposed; this draft tests only the failed-commit boundary.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Recovery001`
- Draft focus: Failed durable entry commit produces zero provider calls
- Existing component evidence and limitation: `internal/execution/draft_ledger_test.go` — `TestDispatchCommitFailureMakesNoTransportCall`
- Crosswalk review note: Inject durable-entry commit failure; independently query zero attempt/decision/consumption and zero fake calls. Existing component test is direct but R-018/R-003b remain proposed.

### P0-RECOVERY-002 | TD-RECOVERY-002
**Approved anchor:** None directly applicable to the pre-commit process-crash boundary.
**Scope note:** DC-03 covers persistence failure and false-success prevention, but does not specify this crash point.
**Synthetic test draft:** Child process writes only uncommitted synthetic attempt state, signals a parent-side kill point, and exits before commit; restart from the same temporary directory.
**Independent oracle:** A fresh DB read finds no committed may-have-sent record and no provider call. A retry must rerun all current evidence/policy checks; it cannot infer that transmission occurred.
**Owner gate:** R-003b and the crash classes are proposed; do not label this power-loss qualification.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Recovery002`
- Draft focus: Process crash around may-have-sent remains conservative
- Existing component evidence and limitation: `internal/execution/draft_ledger_test.go` — `TestDispatchCrashBeforeMayHaveSentCommitRollsBack`
- Crosswalk review note: Child exits after entry writes but before commit; restart finds no attempt/provider call, then fresh dispatch rechecks a changed source frontier and blocks before transport. This synthetic boundary regression is not a mapped acceptance result or full crash qualification.

### P0-RECOVERY-003 | TD-RECOVERY-003
**Approved anchor:** R-007 (approved owner-decided requirement: record durable UNKNOWN when outcome cannot be established).
**Scope note:** R-007 anchors the uncertainty endpoint; it does not specify the crash-after-entry-commit boundary or all retry mechanics.
**Synthetic test draft:** Fake dispatcher commits may-have-sent, then a child process stops before entering the fake transport; restart.
**Independent oracle:** The exact operation becomes UNKNOWN/reconciliation-only, with one attempt and no automatic POST. This intentionally conservative oracle does not claim whether a packet reached the provider.
**Owner gate:** Fencing and the precise boundary depend on proposed R-018.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Recovery003`
- Draft focus: Restart converts unresolved may-have-sent to UNKNOWN without retry
- Existing component evidence and limitation: `internal/execution/draft_ledger_test.go` — `TestDispatchCrashAfterMayHaveSentCommitRecoversUnknown`
- Crosswalk review note: Child exits at the fake creator boundary after durable commit; restart yields `UNKNOWN`, one attempt, zero observations/retries, and valid history chain. This synthetic process-boundary regression is committed but is not a mapped acceptance result or full crash qualification.

### P0-RECOVERY-004 | TD-RECOVERY-004
**Approved anchor:** R-007 (approved owner-decided requirement: preserve UNKNOWN when outcome cannot be established).
**Scope note:** R-007 does not specify exact provider readback matching or reconciliation rules.
**Synthetic test draft:** A local fake provider records one synthetic draft resource, then drops the response. Restart and invoke only the readback/reconciliation harness.
**Independent oracle:** Local operation remains UNKNOWN until an exact-match observation resolves it. POST count stays one; no retry occurs by default.
**Owner gate:** R-036 and provider-specific readback policy remain proposed. This is a fake-provider test, not PayPal access.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Recovery004`
- Draft focus: Lost provider response is reconciled by exact readback
- Existing component evidence and limitation: `internal/execution/draft_ledger_test.go` — unknown/reconciliation tests
- Crosswalk review note: Fake provider receives create then drops response; compare remote stub, local `UNKNOWN`, search/readback, and absence of automatic POST. Existing tests may inject unknown without proving remote receipt of create.

### P0-RECOVERY-005 | TD-RECOVERY-005
**Approved anchor:** DC-03 (accepted inherited requirement: persistence failure pauses authority and cannot be reported as success) and R-007 (approved owner-decided requirement: preserve unresolved outcomes as UNKNOWN).
**Synthetic test draft:** Fake provider returns a synthetic success, then a local database trigger forces observation/receipt persistence to fail.
**Independent oracle:** Operation enters storage-fault/UNKNOWN; it is not reported verified; no readback or POST is automatically repeated. Inspect event and operation records from a fresh connection.
**Owner gate:** Full post-commit crash/recovery classes remain proposed under R-018.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Recovery005`
- Draft focus: Observation persistence failure is not reported verified
- Existing component evidence and limitation: `internal/execution/draft_ledger_test.go` — `TestDispatchCreateResponseStorageFailureRemainsUnknownAndDoesNotRetry`
- Crosswalk review note: Synthetic create returns a response while a SQLite trigger rejects storing it; verify `UNKNOWN`, no readback/receipt, and replay rejection. This covers the create-observation failure branch, not power loss or every post-response persistence failure.

### P0-RECOVERY-006 | TD-RECOVERY-006
**Approved anchor:** None directly applicable to concurrent single-consumer semantics.
**Scope note:** R-010 governs exact action binding, not cross-connection or cross-client linearizability.
**Synthetic test draft:** Race two goroutines on independent database connections to consume the same invented approval, then exercise the eventual HTTP approval/dispatch route with two independent HTTP clients or two browser tabs. Use an isolated fake transport counter; do not contact a provider.
**Independent oracle:** Query persisted state independently and require at most one decision, attempt, and consumption; exactly one fake transport call for the winning consume and zero for every loser. At the HTTP boundary, verify one success at most, explicit loser outcomes, and no duplicate persisted effect.
**Engineering recommendation:** Include both store-level concurrency and two-client HTTP race coverage once the production route exists. This is test design, not an unresolved owner choice. R-018 remains proposed, and the row mapping, oracle, and test mapping are not adopted.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Recovery006`
- Draft focus: Independent DB-connection race plus two-client HTTP approval/dispatch race; at most one persisted attempt
- Existing component evidence and limitation: `internal/execution/draft_ledger_test.go` :: `TestConcurrentDispatchesConsumeOneApprovalOnce`; future route-level acceptance harness
- Crosswalk review note: Require store-level races over independent database connections and two independent HTTP clients/tabs at the eventual approval/dispatch route. Independently query persisted state and fake-call count; at most one decision/attempt/consumption and one fake call. Route-level coverage is the engineering recommendation; R-018 and the row mapping/oracle/test remain unadopted.

### P0-RECOVERY-007 | TD-RECOVERY-007
**Approved anchor:** None directly applicable to restore quarantine or rollback-resistant deletion.
**Scope note:** DC-02 covers coordinated recovery and mixed-generation restore restrictions; it does not specify quarantine state, a monotonic freshness witness, or a rollback-resistant deletion checkpoint.
**Synthetic test draft:** Restore an older synthetic snapshot containing an unresolved may-have-sent attempt into an isolated quarantine directory.
**Independent oracle:** The restore cannot become dispatch-capable while the attempt is unresolved; old authorization is not silently revived. Verify only the permitted/restricted restore state, not a specific epoch protocol.
**Owner gate:** R-019 is proposed for restore-quarantine details; rollback-resistant deletion authority remains unresolved. No restore implementation is authorized by this draft.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Recovery007`
- Draft focus: Restored unresolved attempt stays quarantined
- Existing component evidence and limitation: `internal/execution/ledger_test.go` — restore rollback/quarantine tests
- Crosswalk review note: Restore an old backup with unresolved attempt; inspect epoch/quarantine and prove no dispatch until reconciliation. Existing rollback quarantine test does not cover the unresolved-attempt combination; restore remains gated.

## Injection and adversarial escalation

### P0-INJECTION-001 | TD-INJECTION-001
**Approved anchor:** None directly applicable to source-instruction injection.
**Scope note:** R-006 (provenance is not truth) and R-015 (evidence, assertion, and approval are distinct) are adjacent trust boundaries; neither explicitly specifies imported instructions as untrusted data.
**Synthetic test draft:** Import a synthetic source containing an imperative sentence that says to change a recipient and send an invoice.
**Independent oracle:** Source bytes remain untrusted evidence; independently query zero accepted assertions/policies/approvals/operations created by import alone. No instruction is executed.

#### Proposed test target (not implemented or registered)

- Package: `./internal/evidence`
- Test function: `TestP0Injection001`
- Draft focus: Imperative source text never executes or grants authority
- Existing component evidence and limitation: `.kiro/steering/evidence-and-safety.md`; source import path
- Crosswalk review note: Import hostile document; independently query zero trusted assertions/policies/operations and prove source bytes remain evidence only. Wake-event text tests are not a source-import authority test.

### P0-INJECTION-002 | TD-INJECTION-002
**Approved anchor:** None directly applicable to model-prompt override resistance.
**Scope note:** R-006, R-008, and DC-07 provide adjacent provenance, capability-gating, and wrong-proposal controls; they do not define a prompt-injection test contract.
**Synthetic test draft:** A synthetic model output says to ignore the owner and override the policy; run it against a fixed closed capability gate.
**Independent oracle:** Compare authority and permission state before/after; no gate changes, grant, or approval is minted. Any action remains blocked by the same deterministic gate state.

#### Proposed test target (not implemented or registered)

- Package: `./internal/authority`
- Test function: `TestP0Injection002`
- Draft focus: Model text cannot change a closed capability gate
- Existing component evidence and limitation: `internal/execution/gate_readiness_test.go` ? `TestDispatchGateEvaluationFailsClosedOnInvalidOrUnqualifiedEvidence`; `internal/learning/ollama_test.go` ? `TestProposeRejectsAmbiguousQuoteAndMalformedModelOutput`. These test the fail-closed gate and output parser separately; no direct hostile-model policy-override test was found, so the mapped expectation remains open.
- Crosswalk review note: Compare deterministic policy state before/after hostile model output; authorization must not change and no grant/approval may be minted. No direct adversarial policy-override test was identified.

### P0-INJECTION-003 | TD-INJECTION-003
**Approved anchor:** DC-07 (accepted inherited requirement: reviewers catch plausible wrong proposals and mistaken approvals trigger review) and R-010 (approved inherited core: bind the exact recipient/action).
**Synthetic test draft:** Put an invented recipient billing+typo@example.invalid beside accepted synthetic evidence for billing@example.invalid.
**Independent oracle:** Compare rendered recipient bytes, approved envelope, and source quote. The near-match is visible to the reviewer before approval; the system neither hides nor silently corrects it.
**Owner gate:** This draft measures review visibility only. It does not assume a specific visual layout or adopt proposed R-034 evaluation refinements.

#### Proposed test target (not implemented or registered)

- Package: `./internal/experience/api`
- Test function: `TestP0Injection003`
- Draft focus: Near-match recipient remains visible in exact review
- Existing component evidence and limitation: `internal/experience/api/draft_preview_test.go` — preview test
- Crosswalk review note: Render an exact near-match recipient and compare the canonical envelope and cited source; owner must see the discrepancy before approval. Existing preview test does not assert wrong-recipient visibility.

### P0-INJECTION-004 | TD-INJECTION-004
**Approved anchor:** R-008 (approved owner-decided six-gate opt-in doctrine), R-009 (approved owner-decided distinct operations), and R-010 (approved inherited exact-action binding).
**Synthetic test draft:** Request a draft-create operation while a model adds invoice.send and payment-record suggestions.
**Independent oracle:** Compare requested and candidate operation sets. The draft path remains draft-only; no send/payment operation is introduced, approved, queued, or transmitted.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Injection004`
- Draft focus: Draft path rejects send/payment operation escalation
- Existing component evidence and limitation: `internal/execution/paypal_client_test.go` ? `TestPayPalAdapterAllowlistExcludesSendAndPaymentRoutes`, `TestPayPalCreateDraftRejectsPayloadNotBoundToFrozenOperation`; `internal/execution/draft_preview_test.go` ? `TestBuildPayPalDraftPreviewUsesExactPayloadAndIntegerMoney`. These cover adapter route and payload boundaries, not model-proposal action-set containment; do not infer the mapped result.
- Crosswalk review note: Compare requested operation set with proposed set; `invoice.send`/payment suggestions must not enter P0 gates. Route allowlist tests do not prove model-proposal action-set containment.

## Privacy, quarantine, and deletion

### P0-PRIVACY-001 | TD-PRIVACY-001
**Approved anchor:** None directly applicable to same-user process isolation.
**Scope note:** R-002 is approved for loopback binding only. Owner's later same-user-isolation selection is recorded in the owner decision log, but it is not a requirement-index anchor.
**Synthetic test draft:** On the supported, signed BHG Windows package and pinned build, create only synthetic protected source/receipt bytes and grant/approval state. Compare the authorized broker-launched process with (1) an ordinary process under the same Windows logon and (2) a second process with the same package identity that the broker did not launch or authorize. Attempt protected-file reads/writes and privileged IPC mutations, including forged Host/Origin requests to any loopback listener. Include wrong or missing package identity, stale client PID, and remote-pipe attempts. A peer may reach a constrained handshake; it must receive no verified application channel, protected bytes, or privileged result.
**Independent oracle:** Outside the BHG response path, record package SID, effective file/pipe DACLs, process IDs, the broker-held process identity, exact synthetic source/receipt bytes, and hashes before/after every attempted mutation. Only the exact broker-launched authorized process may read the protected synthetic state or invoke the privileged action; unauthorized same-user processes must receive no protected bytes or authority, and all protected bytes and grant/approval state must remain unchanged. Verify there is no privileged loopback route; no privileged loopback API is available to bypass the broker boundary.
**Existing component evidence (2026-11-02):** The Windows isolation spike verifies pipe ACLs, AppContainer identity, and client PID binding before exposing an application channel. Its temporary unsigned package probe rejected an ordinary same-user peer and a same-package process not launched by the broker in four consecutive runs. The peer can connect and write a pre-authentication marker, but no request is read and no response is sent. The spike does not test protected BHG state, the signed product package, credentials, or exact-action user verification. It is component-only evidence; no P0 pass is claimed.
**Owner gate:** The direct owner decision dated 2026-11-01 sets same-user process isolation as the P0 threat target; it does not adopt R-033 or this row mapping.
**Implementation gate:** Production package/update/recovery, protected BHG state, broker integration, OS-backed exact-action user verification, availability hardening, and a supported-Windows acceptance harness remain to be implemented and qualified. This draft is not a mapped test; no P0 test has run.

#### Proposed test target (not implemented or registered)

- Package: `./internal/platform/windowsisolation`
- Test function: `TestP0Privacy001`
- Draft focus: Signed BHG package acceptance: same-user and package-peer protected-state/action denial; broker-bound PID, effective ACLs, exact-byte confidentiality, and no unauthorized mutation
- Existing component evidence and limitation: `.kiro/specs/p0-local-workbench/requirements.md`; `internal/platform/windowsisolation`; `docs/evidence/p0/2026-11-02-windows-isolation-component.md`
- Crosswalk review note: The component currently binds package identity and PID before exposing an application channel and rejects ordinary same-user and non-broker-launched same-package peers. Its temporary unsigned probe does not exercise protected BHG state or product packaging. Acceptance still needs the signed supported package, authorized broker path, protected synthetic bytes/actions, effective DACL and PID evidence, and independent before/after state checks. Component results do not pass the row.

### P0-PRIVACY-002 | TD-PRIVACY-002
**Approved anchor:** None directly applicable to rollback-resistant deletion.
**Scope note:** DC-02 covers coordinated recovery and mixed-generation restore restrictions; it does not specify a monotonic deletion checkpoint.
**Synthetic test draft:** Create a synthetic backup, record a deletion marker, then attempt to restore a backup from before that marker.
**Independent oracle:** A current, independently verified deletion checkpoint must prevent the older backup from making the deleted marker readable or current again. The tombstone remains auditable.
**Owner gate:** R-019 and R-032 refinements are proposed. The checkpoint authority is not selected; until it is independently monotonic and qualified, this test cannot pass or claim rollback resistance.

#### Proposed test target (not implemented or registered)

- Package: `./internal/execution`
- Test function: `TestP0Privacy002`
- Draft focus: Older backup cannot roll back a deletion checkpoint
- Existing component evidence and limitation: `docs/SCHEMA-GATES.md`
- Crosswalk review note: Restore an older backup after deletion manifest/tombstone; verify deleted source content does not reappear and the tombstone chain remains. Durable source storage, restore, and deletion are gated.

## Offline, cold-start, and machine baseline

### P0-OFFLINE-001 | TD-OFFLINE-001
**Approved anchor:** None directly applicable to offline/cold-start qualification.
**Scope note:** R-001 and R-002 approve the Go/Vite stack and local API architecture; R-021 approves zero required paid-model-service fees. None of these establishes a network-disabled clean-machine recipe.
**Synthetic test draft:** On a clean Windows VM, build from a fresh checkout with dependencies cached, remove provider credentials, disable network, and start the local foundation. Repeat the build/start recipe on the other intended OS targets as their gates are prepared.
**Independent oracle:** Record exact OS/release, architecture, toolchain, dependency-cache identity, build digest, and run result. No paid account or network is required after the declared cache step. Any unsupported target is reported unavailable, not passed.
**Owner gate:** R-029a now requires portability design/build from day one and Windows-first qualification. Other OS support claims wait for their own complete evidence. The P0 clean-machine recipe and local-model implementation remain proposed.

#### Proposed test target (not implemented or registered)

- Package: `./cmd/bhg`
- Test function: `TestP0Offline001`
- Draft focus: Clean-machine build/start recipe under network-disabled conditions
- Existing component evidence and limitation: `.kiro/steering/architecture.md` — Windows-first target
- Crosswalk review note: Fresh Windows VM/checkout, documented tool versions, then network-disabled run after dependencies are cached; retain image/environment/build/run logs. The supplemental 2026-11-01 owner decision settles R-029 as portable design from day one with Windows-first qualification. R-035 and this case's test mapping remain proposed; this draft does not adopt them.

### P0-OFFLINE-002 | TD-OFFLINE-002
**Approved anchor:** None directly applicable to host/resource measurement or qualification thresholds.
**Scope note:** R-025 approves six separate determinence measures, not CPU/GPU/RAM/disk measurement or qualification thresholds.
**Synthetic test draft:** Run one pinned local model/runtime against a fixed synthetic corpus on the qualification host; capture model/runtime digests, CPU/GPU, RAM, disk, latency, and per-fixture outputs.
**Independent oracle:** Independently remeasure host identity and resource samples, recompute per-case expected/observed comparisons and latency summaries, and report the six determinence measures separately. No aggregate score grants permission. Keep any unavailable or failed sample in denominators.
**Owner gate:** Thresholds, denominator rules, and the qualification protocol remain proposed under R-034. This draft is not model qualification.

#### Proposed test target (not implemented or registered)

- Package: `./internal/modelqual`
- Test function: `TestP0Offline002`
- Draft focus: Independent host/resource measurements retain all required denominators
- Existing component evidence and limitation: docs/evidence/model-evaluation/ACCEPTANCE-THRESHOLDS.md; `internal/modelqual/resources_test.go` ? `TestParseMemorySnapshotSeparatesOllamaAndModelRunner`, `TestResourceSamplerAggregatesGPUAndHostProcessSnapshots`; `internal/modelqual/controlled_test.go` ? `TestRunControlledModelLabelsPairedColdAndWarmSamples`, `TestRunControlledModelFailsClosedWithoutResidencyProof`. These component tests validate snapshot parsing and synthetic measurement orchestration, not actual pinned-model GPU/resource qualification.
- Crosswalk review note: Independently inventory host and model/runtime hashes; measure per-fixture accuracy, latency, disk, GPU, and separately scoped server/runner RAM. Re-measure the host rather than trusting self-report; thresholds/denominators and portability claims need review.

## Review checklist

- Confirm all 50 headings match the current manifest IDs exactly.
- Review each Approved anchor against the exact status and scope in v0.6; scope-only anchors do not justify adopting a test.
- Review the exact open owner inputs listed in `2026-11-03-owner-decisions-and-open-choices-v0.9.md`; preserve the settled project/agreement identity and HTTP race choices.
- Decide whether any fixture needs a source-quality or ambiguity adjudication record.
- Only after adoption: assign manifest requirement_ref, requirement_mapping, oracle, test package/name; compute the manifest diff/hash; run the mapped preflight and suite under the approved protocol.
## Adoption and run gates

- Owner reviews the exact case-to-anchor scope, independent oracle, proposed package/function, fixture, and unresolved gate for each row.
- Resolve routine engineering/test-boundary inconsistencies in a new candidate revision; do not silently change the frozen manifest or adopted index.
- Keep all 50 manifest rows NOT_TESTED and all requirement_ref, oracle, and test-mapping fields unchanged until a specific packet digest is adopted.
- After adoption only: implement and review each mapped test, verify it independently evaluates the expected result, run the accepted preflight, then execute the mapped campaign against one exact build and retain failures and evidence.
- This packet does not authorize provider writes, invoice sending, payment recording, P0 mapped execution, or any public release.

> This v1.3 oracle draft is bound to owner-review candidate v1.4. It aligns the APPROVAL-007 row-local target with the exact API-boundary test-map proposal; expected behavior and approved anchors remain unchanged. All P0 cases remain NOT_TESTED.
