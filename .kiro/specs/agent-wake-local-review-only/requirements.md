# Local wake review-only analysis

## Scope

Add a first bounded step between the local wake queue and a future resumable agent runtime. The owner may ask one installed local model to classify a single queued event into review suggestions tied to exact quotes. This is a synchronous, session-only proposal pass; it is not general agent execution and creates no trusted state.

## Requirements

- BHG shall keep the event body in the session event record and expose only the event reference to each queued wake until the owner explicitly opens its analysis preview.
- The analysis preview shall disclose the exact event kind, subject, bounded text packet, packet SHA-256, selected model name and digest, purpose, and fixed local destination before a grant or prompt is sent.
- The packet shall contain only the selected event kind, subject, and body. It shall be at most 6 KiB. No other event, source, profile text, continuity item, or session context may be attached.
- The owner shall separately select an installed local model and create a process-session grant bound to the exact packet digest, model digest, event identity, and purpose `classify_untrusted_agent_event`.
- BHG shall recheck the event packet, model inventory, and active grant immediately before each inference call. The local runtime adapter shall check the selected model digest again after the response and discard output if the installed digest changed during the request. Source-term grants shall not authorize event review, and event-review grants shall not authorize source-term extraction.
- The unpackaged web development runtime shall fail closed before reading the event packet or scanning/invoking a model. The operation requires the qualified Windows package boundary, same-user process isolation, and OS-backed owner verification described by the P0 local-isolation decision.
- Inference shall use only the fixed loopback Ollama runtime, with a 6 KiB source limit, an 8,192-token context, `think: false`, a non-streaming bounded response, and a maximum two-minute request. No hosted model fallback is allowed.
- A model response shall contain at most five category/quote pairs. Go shall accept only the fixed category set and calculate byte offsets from the exact packet bytes. Missing, repeated, ambiguous, malformed, or mismatched quotes shall not be retained.
- The UI shall label every returned item as an untrusted proposal and show its exact quote and byte offsets. Clean abstention, timeout, unavailable runtime, schema failure, cancellation, and revoked grant shall remain distinguishable.
- The owner shall be able to cancel an in-flight request by pressing Cancel, closing the agent workspace, or revoking its grant. Revocation shall cancel any request using that grant; output arriving after revocation shall be discarded.
- Completed output shall remain attached to the wake for owner review only. It shall not create a Continuity item, source, evidence span, assertion, approval, capability, provider operation, connector call, or external write.
- Results, grants, and execution status shall remain in process memory and disappear when the core exits. This feature shall not claim durable sessions, pause/resume, retry-after-crash, or broad agent execution.

## Deferred requirements

General agent runtimes, multi-step tools, approved context assembly from other sources, durable Continuity writes, task scheduling, durable grants, cross-device wake delivery, and independent Windows package qualification remain separate work.
