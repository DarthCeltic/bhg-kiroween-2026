# Integration checkpoint evidence - 2026-11-06 - `d0d32a67`

This report records local, synthetic and source-build evidence for the integrated branch. It is not installed-product or live-provider acceptance.

## Source and branch

- Repository worktree: `<local-dev-root>\BHG-agent-worktrees-20261104\gmail-adapter-integration`
- Branch: `codex/gmail-adapter-integration-20261104`
- Code HEAD: `d0d32a6798e39c7f39bf9891a157d84bf7b92de2`
- F06 negative-case parent commit: `ec0d566c3e59ee0679fb19c766f5a850e848677b`
- F22 recipient-denial integration commit: `d0d32a6798e39c7f39bf9891a157d84bf7b92de2`

## Focused behavior

- F06 synthetic UNKNOWN reconciliation negative case: `go test -tags=bhg_synthetic_integration ./internal/experience/api -run '^TestSyntheticUnknownReconciliationNegativeSearchesStayCreateFree$' -count=1 -timeout=180s` passed. A lost synthetic create response remains UNKNOWN on no match; wrong invoice number and multiple matches require review; replay cannot create a second draft; reconciliation stays read-only; provider IDs and source quote are redacted.
- F22 synthetic household-exit recipient denial: `go test ./internal/experience/api -run '^TestFamilySharingHouseholdExitDeniesRecipientReadAfterOverviewReload$' -count=1 -timeout=120s` passed. After a reviewed adult exit and recipient overview reload, exact-grant and direct-compartment reads are denied without content while the source owner retains the item.

Both tests use synthetic fixtures. They do not qualify provider APIs, independent adult identities, the packaged owner boundary, SQLCipher production persistence, deletion semantics, or custody policy.

## Current-code checks

- `go test ./... -count=1 -timeout=300s` passed all packages at the code HEAD above.
- `go vet ./...` passed.
- `npm.cmd run build` passed for Commitments and Continuity and regenerated the embedded UI assets for this code HEAD.
- `npm.cmd test --workspace @bhg/commitments` passed **827/827** tests.
- `python scripts/check_text_integrity.py` passed with **1,603 UTF-8/LF text files** after this evidence update.
- `git diff --check` passed after the current doc/evidence edits.

## Package provenance finding

The latest observed private MSIX is `1.0.0.32`, from the prior code HEAD `ec0d566c3e59ee0679fb19c766f5a850e848677b`. Package path: `<local-dev-root>\BHG-research\morning-audit-2026-11-06\private-product-ec0d566c-v1.0.0.32\BHG-1.0.0.32-unsigned.msix`.

- MSIX SHA-256: `0c5b125128710dc98cf711d78ea6291247bc7451bcc10c97daf946ea6920c324`
- Unpacked broker SHA-256: `df8a78914126dbab42e94094deb77f2b55493b61f6dc03aff54f3c7eb2b4bc37`
- `go version -m` reports `-tags=bhg_sqlcipher`, SQLCipher opener `internal/platform/windowsprotectedstore.OpenProtectedStore`, and SQLCipher 4.20.0 metadata; it also reports `vcs.modified=true` because the build regenerated tracked frontend assets from the disposable source worktree.
- The package is unsigned and uninstalled. This package is not clean-source provenance evidence and does not establish installed service behavior.

The current branch's regenerated UI assets must be committed and reviewed before creating a new package. No desktop installation or physical Hello/FIDO ceremony occurred. No real Gmail message, model inference, PayPal request, or family/device account was used.

## Acceptance state

All 28 workstreams remain open, accepted **0/28**. All 50 P0 cases remain `NOT_TESTED`; the mapped suite was not run. GitHub Actions billing remains unresolved and no hosted check was run for this exact HEAD. The first-party BHG Sandbox relationship is selected, but there is no provider-authoritative merchant-role evidence source, so the six dispatch gates and provider writes remain closed.
