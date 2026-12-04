# Local wake review-only analysis design

## Flow

1. The owner opens one queued wake and requests an exact analysis preview. The context coordinator builds a canonical packet from that event's kind, subject, and body, enforces the 6 KiB ceiling, and returns its digest. No model prompt is sent.
2. The UI reads local model metadata from the fixed Ollama loopback endpoint. The owner selects one installed model and confirms a session grant for that exact packet, model digest, and review-only purpose.
3. A separate Analyze action checks the grant, rebuilds the packet, rescans installed models, rechecks the grant after scanning, and atomically claims the still-queued wake. The workbench route is protected by the existing sensitive-owner gate, which remains unavailable in unpackaged development mode.
4. The learning plane receives only the selected packet. Its prompt treats the packet as an escaped JSON string of untrusted data and returns only a bounded category and exact quote list. The local adapter verifies the selected model digest before and after generation; Go validates the response schema, category, unique quote, and byte offsets.
5. The context coordinator stores the result on that wake with status `completed_review_only`. No other profile receives the event body, and no trusted memory or action state changes.
6. Browser abort or grant revocation cancels the request context. Failures retain a redacted status and no proposal content. A later explicit retry requires the packet to remain unchanged and the event-specific grant to remain active.

## Package responsibilities

- `internal/context` owns the event/wake association, canonical packet generation, atomic run claim, and session-only result lifecycle.
- `internal/authority` owns the revocable source/model/purpose grant record.
- `internal/learning` implements the fixed local model call and quote validation; it cannot write trusted state.
- `internal/experience/api` implements explicit preview, grant, run, and revoke operations. Every route uses the sensitive owner-verified policy.
- `apps/commitments` shows the exact packet, destination, model digest, purpose, explicit grant, separate Analyze action, progress/cancel control, and retained review-only quotes.

## State and failure handling

Wake lifecycle and analysis lifecycle remain separate. A queued wake may have no analysis, a running analysis, a failed/cancelled analysis eligible for a deliberate retry, or a completed review-only result. Duplicate concurrent claims conflict. Only one local wake analysis runs per core process at a time. Revoking a grant cancels its registered context; the API rechecks revocation after inference and discards the result if permission ended while the model was running.

Analysis packets and output are immutable snapshots for each request. The packet digest covers exactly the bytes passed to the learning provider. Model output is never interpolated into further prompts and never becomes an instruction source.

## Qualification boundary

Component tests use a fake local model and synthetic events. They demonstrate the local state transition and authorization contract only. They do not qualify the Windows package identity, IPC ACLs, same-user process isolation, WebAuthn implementation, model accuracy, or end-to-end visual behavior in a signed package. Until those independent checks pass, the unpackaged application rejects all protected routes before reading an event body or invoking a model.
