# F16 synthetic agent boundary and cancellation evidence

## Candidate

- Source commit: `5ab0c00` (includes `ea02735` and `22a30f1`)
- Scope: deterministic synthetic runtime and its wake metadata boundary
- Provider writes: disabled
- Persistence: process-session only

## Behavior verified

The agent runtime now reads a restricted runtime snapshot instead of the full
wake overview. The snapshot contains wake references and event metadata. It
excludes imported subject, body, external ID, timestamp, trust, and analysis
fields. Event kind, source, and payload digest reach an adapter only when both
the context scope and tool scope grant that metadata.

After a synthetic adapter returns, the runtime checks that the wake is still
queued. Immediately before committing a step, it rechecks caller cancellation
while holding the session lock. A cancelled caller or stale wake revokes the
session grant, marks the session cancelled, and discards the returned result and
checkpoint.

## Retained checks

- `go test -race ./internal/agents ./internal/context ./internal/experience/api -count=1 -timeout 180s` passed.
- `go test ./... -count=1 -timeout 240s` passed on Windows.
- `go test -tags bhg_synthetic_integration ./internal/experience/api -count=1 -timeout 240s` passed.
- `go vet ./...` and `go build -buildvcs=false ./...` passed.
- Commitments UI: all 55 tests and the production build passed. The build reports an existing large JavaScript chunk warning.
- Text integrity: 667 UTF-8/LF files checked; all 66 text-gate tests passed.

Relevant regressions cover the restricted snapshot, exact metadata grants,
wake cancellation during adapter execution, and caller cancellation after the
adapter has returned but before the result commit.

## Limits

This is component and synthetic API evidence. It does not prove rendered UI
behavior in a current packaged owner session, real authenticator use, a
production agent engine, durable session recovery, or restart recovery. The
runtime remains deterministic and process-session only. Hosted CI for this
candidate is still required; the latest checked jobs had no executed steps.
