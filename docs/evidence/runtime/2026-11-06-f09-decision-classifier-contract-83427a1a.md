# F09 typed decision-classifier contract evidence

## Build identity

- Integration branch: `codex/gmail-adapter-integration-20261104`
- Integration commit: `83427a1a` (proposal-only classifier and conformance tests)
- Files: `internal/learning/decision_classifier.go` and `internal/learning/decision_classifier_test.go`

## Observed behavior

The classifier binds a bounded context, digest, local model identity, purpose, destination, grant, and fixed choice keys. It accepts only classified, abstained, or uncertain results with finite normalized scores, rejects malformed/oversized/authority-bearing output, and discards results after cancellation or grant revocation. Results are explicitly untrusted, session-only proposals; no assertion, permission, approval, or operation state is mutated.

Integration-head verification passed:

```powershell
go test ./internal/learning -count=1
go vet ./internal/learning ./internal/authority
```

The isolated builder also passed `go test -race ./internal/learning ./internal/authority`, text integrity, and `git diff --check` on the same classifier code.

## Limits

The adapter is a deterministic in-process fixture. No local model runtime, Gmail content, or external endpoint was called. There is no classifier-specific grant purpose or API/UI consumer yet, and no accuracy/resource benchmark or model qualification. This is F09 engineering evidence, not F09 acceptance.
