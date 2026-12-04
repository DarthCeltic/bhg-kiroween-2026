# Agent wake recipient preview requirements

## Scope

This feature adds a non-mutating view of which registered profiles currently match one supported local event kind. It lets the owner inspect the match set before submitting synthetic event content to local intake.

## Requirements

- The preview request shall contain only an event kind; it shall not accept a source ID, subject, or event body.
- The preview shall return every registered profile in stable ID order with its current sleeping/queued state and whether its current subscriptions match the selected kind.
- An unsupported kind shall be rejected without changing session state.
- A successful preview shall not store an event, generate wake/session IDs, change a profile, or create a wake request.
- The preview endpoint shall use strict JSON and the existing loopback Host/Origin boundary. This is browser cross-origin protection, not authentication against another process under the same OS user.
- The Commitments event form shall show the match set before enabling its route action. Changing event kind or subscriptions shall invalidate the displayed preview.
- The UI shall state that preview creates no records and that routing rechecks current subscriptions; the route receipt remains authoritative for the actual queued count.
- Event preview and routing shall remain synthetic, local, process-memory-only, and disconnected from a runtime, connector, model, or provider.

## Deferred requirements

- Live connectors, source-specific consent, runtime initialization, durable subscriptions, and durable event/session state require separate qualification work.
