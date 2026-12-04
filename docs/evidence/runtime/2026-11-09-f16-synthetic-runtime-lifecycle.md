# F16 synthetic runtime cancellation, failure, and reconstruction check

## Candidate and scope

- Code candidate tested: `238dbc8ec810063aab28e20bd95fa0f8dcf4ade2` on `codex/20261109-b-gmail-boundary-next`.
- This is a focused Go runtime and API check using fixed synthetic events, fake adapters, and a snapshot repository.
- No live wake source, schedule, provider, Google account, model, or mailbox was used. No real OAuth or provider request occurred.
- No code change was needed: the existing runtime and API tests cover cancellation before dispatch, cancellation/revocation during a blocked adapter call, redacted adapter failure, and reconstruction with an interrupted in-flight step.

## Guarded check

The check ran through `scripts/bhg-build.ps1` as job `builder-b-f16-runtime-cancel-failure-restart`, with an explicit expected C: peak of 4 GiB. Go cache, temp, and job output were routed to the private T: build root. The guard reported 61.08 GiB projected free on C: after existing reservations, above the configured 50 GiB floor. Run ID: `b39b7fdbcd6d4be5ba433db634aa9385`.

Command:

```powershell
go test -race -count=1 -timeout=180s -run '^(TestRuntimeAdapterFailureRetainsOnlyRedactedFailureCode|TestPersistentRuntimeRecoveryClearsCancelledInFlightMarker|TestPersistentRuntimeRejectsInterruptedResultAfterRestartRecovery|TestRuntimeCancellationBeforeAdapterDispatchClearsCheckpointAndCannotRedispatch|TestAgentRuntimeAPIFailedStepIsRedactedAndCannotDispatchAgain|TestAgentRuntimeAPICancelDiscardsLateAdapterResultAndReplayDoesNotRedispatch|TestAgentRuntimeAPIRevocationDiscardsLateAdapterResultAndReplayDoesNotRedispatch)$' ./internal/agents ./internal/experience/api
```

Result:

```text
ok github.com/DarthCeltic/brain-housing-group/internal/agents 2.053s
ok github.com/DarthCeltic/brain-housing-group/internal/experience/api 1.345s
```

## Observed behavior

- `TestRuntimeCancellationBeforeAdapterDispatchClearsCheckpointAndCannotRedispatch` confirms cancellation or revocation before adapter dispatch leaves no dispatched work or reusable checkpoint.
- `TestAgentRuntimeAPICancelDiscardsLateAdapterResultAndReplayDoesNotRedispatch` and `TestAgentRuntimeAPIRevocationDiscardsLateAdapterResultAndReplayDoesNotRedispatch` use blocked fake adapters. Cancel/revoke discards the late result; replay does not dispatch a duplicate step.
- `TestRuntimeAdapterFailureRetainsOnlyRedactedFailureCode` and `TestAgentRuntimeAPIFailedStepIsRedactedAndCannotDispatchAgain` end in a failed session with revoked grant, no result, and the exact generic failure code `synthetic_step_failed`. The API cannot advance it into a second dispatch.
- `TestPersistentRuntimeRecoveryClearsCancelledInFlightMarker` and `TestPersistentRuntimeRejectsInterruptedResultAfterRestartRecovery` reconstruct the runtime from the test snapshot repository. The interrupted step becomes terminal `restart_interrupted_step`; the in-flight marker and grant are cleared, no result is committed, and the reconstructed runtime makes no adapter dispatch. A late result from the pre-reconstruction adapter cannot overwrite the recovered failure.

No test failed. The exact synthetic failure outcomes were `synthetic_step_failed` for the injected adapter error and `restart_interrupted_step` for a step interrupted by reconstruction.

## Limits and next action

This closes the code-level synthetic cancellation/failure/reconstruction audit for the runtime slice; it does not accept F16 or prove an installed service restart. The reconstruction tests use a test snapshot repository rather than a separate Windows process and qualified SQLCipher storage. Package installation, service recovery, and protected-state survival remain for the integration candidate and Owner's owner/physical-authentication ceremony after the approved package is ready. No live schedule or duplicate wake dispatch is part of this check.

Primary test sources: `internal/agents/runtime_test.go`, `internal/experience/api/agent_runtime_failure_api_test.go`, and `internal/experience/api/agent_runtime_late_result_api_test.go`.
