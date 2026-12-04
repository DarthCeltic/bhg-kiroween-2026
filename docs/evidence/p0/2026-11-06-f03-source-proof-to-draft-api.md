# F03 synthetic source-proof-to-draft API evidence

## Claim

The tagged API scenario `TestVerifiedSourceScopeProofCarriesExactCitationToDraftPreview` verifies one exact synthetic source, byte span, owner-accepted assertion version, proof-backed scope classification, explicit extraction completion, and source-backed draft preview. Renderer-supplied scope/digest fields, a wrong assertion version, and a stale target-source digest snapshot are rejected before classification. The final preview preserves the exact source digest, scope, assertion version, and citation; it remains review-only.

The test also verifies zero operation activity, approvals, provider attempts, or result receipts. Classification alone does not clear pending extraction; only the separate explicit extraction completion allows the preview to be unblocked.

## Reproduction

Base commit: `c63f64ffa6873e80231ce1442dfff7825c402da5`.

```powershell
go test ./internal/experience/api -tags bhg_synthetic_integration -run '^(TestVerifiedSourceScopeProofCarriesExactCitationToDraftPreview|TestClassifiedSourceFrontierFeedsExactDraftReservation|TestVerifiedSourceClassificationKeepsFailedAndPendingDraftBlocks|TestVerifiedSourceClassificationRejectsUnavailableOwnerAuthorization|TestVerifiedSourceClassificationBindsTargetAndAssertionEvidenceSeparately|TestRetractionAfterClassificationInvalidatesProofBeforeDraftReservation|TestEvidenceHoldAfterClassificationInvalidatesProofBeforeDraftReservation|TestVerifiedSourceClassificationRejectsRetractedOrHeldAssertion)$' -count=1
```

## Evidence boundary

This is synthetic API/test-authorizer evidence using an in-memory evidence store and an ordinary SQLite execution ledger. The stale-source case supplies a deterministic stale frontier snapshot to the handler while the real ledger rejects its digest mismatch. No real source, owner authenticator, provider, installed service, protected-store recovery, or mapped P0 campaign was used. This evidence does not mark F03 accepted.
