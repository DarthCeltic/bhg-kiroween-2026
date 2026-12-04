# Pre-runtime agent wake cancellation design

The context `WakeCoordinator` owns the queued request and agent profile state. `CancelWakeRequest` changes a request only while it is queued and its session is still waiting for runtime. It retains the event and request, timestamps cancellation, and restores the agent profile to the newest still-queued request or sleeping. A repeated cancellation returns the retained record without changing its timestamp.

`DELETE /api/v1/wake-requests/{wakeID}` is mounted on the existing same-origin loopback API. It maps unknown IDs to 404 and non-queued requests to 409. The handler does not invoke learning, a runtime, a connector, execution, or a provider.

Commitments shows a Cancel queued wake control only on queued rows. After the API response it refreshes the overview, decrements the pending count, and displays the retained cancelled row and timestamp. The profile card resolves its current request by the profile's current-wake ID, so an older cancelled request cannot remain presented as current. UI copy explicitly limits this action to the pre-runtime queue.

The coordinator remains in-memory. Exact event replay returns its existing requests, preserving cancellation and not rebuilding the queue. No database migration is needed. Tests exercise coordinator state transitions and idempotence, duplicate event replay, API origin protection and status codes, and the live synthetic UI flow.
