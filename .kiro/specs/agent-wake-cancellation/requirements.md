# Pre-runtime agent wake cancellation requirements

## Scope

This feature lets the owner cancel a local wake request while it is still queued and before any agent runtime is configured. It does not stop a running agent, create a runtime session, erase the triggering event, or provide durable cancellation state.

## Requirements

- The owner shall be able to cancel a wake only when its state is `queued_for_runtime` and its session state is `initialized_waiting_for_runtime`.
- A successful cancellation shall retain the wake request in process memory with state `cancelled_before_runtime` and a cancellation timestamp.
- Repeating cancellation for the same retained cancelled request shall be idempotent and report that no additional change was made.
- A cancellation request for an unknown wake shall return not found. A request that is no longer queued shall return conflict without changing state.
- Cancelling an agent's current queued wake shall select its most recent remaining queued request, if any; otherwise the profile shall return to sleeping with no current wake.
- Replaying the exact triggering event after cancellation shall not reactivate or duplicate the cancelled wake request.
- The cancellation endpoint shall use the existing IPv4 loopback Host and Origin checks. These checks are browser cross-origin protections, not authentication against another process under the same OS user.
- The workbench shall expose the action only for queued requests, show cancelled state and timestamp, and explain that the event remains in the session and that running work is not interrupted.
- Cancellation records and event data shall remain process-memory-only and disappear when the core process exits.
- This feature shall not call a connector, model, runtime, or provider and shall not enable an external write.

## Deferred requirements

- Runtime pause, resume, cancellation, retry, and durable session recovery require a selected and qualified runtime, scoped context, crash/restart semantics, and separate verification evidence.
