# P0 owner-review packet: candidate v1.8

- Candidate: `bhg.p0-owner-review.v1.8`
- Candidate SHA-256: `8246d5c065f0124a90fa5991ea6cbfe5ceb9c201f47c66694c55207575cdbca4`
- Exact predecessor: `bhg.p0-owner-review.v1.7`, SHA-256 `79630fb1685fe88c0b4bef0a8813d7485b31de12b942f5d6e6f4ef5fb2b03cb5`
- Predecessor packet SHA-256: `e179116852eb8c54804f162c176c2975c78aedc974f4f3a22aaeb2477211214b`
- Existing-test target overlay: `docs/evidence/p0/2026-11-06-p0-existing-test-target-overlay-v1.0.json`, SHA-256 `b7b9ebbd7c3f32fe5bb1c10ccbbd1df7b246261837924c7a35c48e89ddc9b52b`
- Source snapshot: `1bb4eaaf2d12b041e57467ddb201145ff6a0c145` (static source inspection only)
- Protected baseline: index `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788`; manifest `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d`; oracle draft `e72635251ff096cbc3db0621f2a241f5aca7efef3d441d053cdff986a17be2c4`; owner choices `9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce`.
- Status: draft only; exact-digest adoption remains open.

## Bounded mapping increment

This successor adds source-digest and Go build-constraint references for existing tests on four rows: one G row and three P rows. These are supporting synthetic behavior tests, not the rows' independent expected results. The frozen requirement index, manifest, oracle draft, matrix, row mappings, approved-anchor set, and owner choices are inherited unchanged.

The overlay records 4 rows and 11 exact test symbols. Source files were read from the pinned Git tree; symbol names, source locations, SHA-256 digests, and build tags were inspected without running tests.

| Case | Class | Role | Package | Exact symbol | Source SHA-256 | Build constraints | Limit |
| --- | --- | --- | --- | --- | --- | --- | --- |
| P0-CONFLICT-004 | G | primary | `./internal/evidence` | `^TestAssertionResolutionIsExactAppendOnlyAndDateScoped$` | `feff58463e31ec885c271756348c47136bec55a35abf7fc054ca5c7634aa930f` | `none` | Synthetic evidence only; does not prove Windows authenticator or protected durable-storage acceptance. |
| P0-CONFLICT-004 | G | companion-1 | `./internal/experience/api` | `^TestAssertionResolutionRouteRequiresConfirmationAndExactCurrentClaims$` | `64cead50e929def7859d6efd39d264c962f3f2ed49372c716886337939b3e1d2` | `none` | Component/API behavior only; not installed owner-authenticator evidence. |
| P0-CONFLICT-004 | G | companion-2 | `./internal/experience/api` | `^TestAssertionResolutionRequiresExactActionAuthorizer$` | `64cead50e929def7859d6efd39d264c962f3f2ed49372c716886337939b3e1d2` | `none` | Synthetic authorization proof only; not physical authenticator qualification. |
| P0-TEMPORAL-001 | P | primary | `./internal/execution` | `^TestLinkedAmendmentInvalidatesOnlyTheBoundPayPalApproval$` | `00a9776804ab131dea4dc33cd7fc69faa6b46994f284a523995c2243a8777240` | `none` | Synthetic ledger behavior; does not prove installed-provider acceptance. |
| P0-TEMPORAL-001 | P | companion-1 | `./internal/experience/api` | `^TestSyntheticAmendmentQueuesWatchEventAndStalesOnlyExactDraftScope$` | `6b94ff701cde7f85308c5d714da2d12266c7267f1fc98035befa873a9f6d8054` | `none` | Synthetic API integration; no provider request is issued. |
| P0-TEMPORAL-001 | P | companion-2 | `./internal/execution` | `^TestDispatchAfterLinkedAmendmentMakesNoProviderRequests$` | `943873b98c39e53152d0a62df2d6f3ee33290680f71b7940209c11b4fd30029d` | `none` | Fake/recording boundary only; not live PayPal qualification. |
| P0-TEMPORAL-005 | P | primary | `./internal/experience/api` | `^TestSyntheticAssertionRetractionInvalidatesExactDraftApproval$` | `47d1a4565c2f9e6ac771dbf47ec47fdd8323089c0e849f3aca9d536d2dcd42bd` | `bhg_synthetic_integration` | Requires build tag bhg_synthetic_integration; synthetic SQLite/API acceptance only. |
| P0-TEMPORAL-005 | P | companion-1 | `./internal/execution` | `^TestSyntheticAssertionRetractionInvalidatesOnlyDependentApprovalAndBlocksReuse$` | `da6cb4f80d986781b5da87d98abbd078405dec32ec5d7363e852681007bfa5fa` | `none` | Synthetic execution-ledger behavior only. |
| P0-TEMPORAL-005 | P | companion-2 | `./internal/execution` | `^TestSyntheticAssertionRetractionLedgerFailureRollsBackAndKeepsApprovalCurrent$` | `da6cb4f80d986781b5da87d98abbd078405dec32ec5d7363e852681007bfa5fa` | `none` | Synthetic SQLite failure injection only. |
| P0-RECOVERY-005 | P | primary | `./internal/execution` | `^TestDispatchCreateResponseStorageFailureRemainsUnknownAndDoesNotRetry$` | `3540321b576dbddab842ad154356ef06626577fab74bd0e37ddabea7eac070a0` | `none` | Synthetic provider response and SQLite persistence failure only. |
| P0-RECOVERY-005 | P | companion-1 | `./internal/execution` | `^TestReadbackObservationStorageFailureRemainsUnknownAndDoesNotRetry$` | `e03d156e2d837639821f2b631bc6f2a9d3ab898f3051fc0efc2a7753a706bd69` | `none` | Synthetic readback/persistence failure only; not a power-loss or installed-service restart test. |

## Adoption and execution boundary

Review and adopt exact candidate SHA-256 `8246d5c065f0124a90fa5991ea6cbfe5ceb9c201f47c66694c55207575cdbca4` only if these additional source references are accurate. Adoption would approve the reviewed packet contract and mappings; it would not execute any test, mark a case tested, qualify the product, or authorize provider operations.

All target references remain proposed and unregistered. No mapped P0 case was run. No provider calls or dispatch were enabled. The manifest remains 50/50 NOT_TESTED with null build hashes. The one open row choice, model-oracle adoption, and all other inherited owner choices remain exactly as recorded in v1.7.

Run `python scripts/verify_p0_owner_review_v18.py` and `python -m unittest scripts.test_p0_owner_review_v18` to validate packet consistency only. These commands inspect files and hashes; they do not run the mapped suite.

The source references do not establish installed UI behavior, physical owner authentication, Windows isolation, SQLCipher product qualification, or live PayPal authority. Each remains subject to its existing acceptance procedure.
