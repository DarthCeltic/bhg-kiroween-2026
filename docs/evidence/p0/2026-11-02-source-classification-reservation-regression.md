# Source classification and reservation regression

Date: 2026-11-02

## Behavior under test

An owner classification may narrow the scope of an unresolved synthetic source. It must not mark extraction complete, and a pending source matching the selected invoice evidence must still block reservation. Reservation rechecks the source frontier in its own ledger transaction.

`TestSyntheticDraftReservationKeepsMatchingClassificationBlocked` covers two cases: a pending source classified to the same project without an agreement ID, and a pending source classified to the exact project/agreement pair. In both cases the reservation returns `ErrDraftNotReady`; direct SQLite inspection confirms zero operation and approval rows.

The related `TestSessionImportedSourceClassificationUpdatesSameDraftCandidate` API workflow verifies that classification updates the same preview candidate and payload digest, a project-wide scope still blocks that preview, and narrowing to another agreement leaves extraction pending while removing only the unrelated blocker.

## Verification

- GitHub Actions [Build and test run 41437192517](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41437192517) passed for commit `f7dd81c` on Ubuntu and Windows; the Ubuntu Go race suite passed.
- Full `go test ./... -count=1` passed across the repository.
- `go vet ./...`, `go build -buildvcs=false ./...`, and `go mod tidy -diff` passed.
- `go test ./internal/experience/api -run TestSessionImportedSourceClassificationUpdatesSameDraftCandidate -count=1` passed.
- `go test -race ./internal/execution -run TestSyntheticDraftReservationKeepsMatchingClassificationBlocked -count=1` passed.
- `npm run check:text` passed for 395 UTF-8/LF text files; the 24 text-integrity unit tests passed in the preceding QA verification.
- `npm run check:p0-review` passed integrity checks and reported 50 `NOT_TESTED` rows, zero mapped-suite tests, and zero provider calls.
- `git diff --check` passed.

## Limits

This regression and the related workflow are component evidence. They do not qualify a mapped P0 case, establish independent source truth, authenticate the owner, or enable PayPal writes. P0 v0.8 remains unadopted, and the frozen manifest is unchanged.
