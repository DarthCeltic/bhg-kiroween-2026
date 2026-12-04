# Owner-managed agent wake subscriptions requirements

## Scope

This feature lets the owner choose which supported local event kinds match each registered agent profile. It configures future event routing only. It does not create profiles, change context scope, edit existing queued wake requests, add a connector, or start a runtime.

## Requirements

- The owner shall be able to inspect and edit the supported subscriptions for a selected registered profile.
- The supported event kinds shall include `email.message.received`, `agreement.amended`, `context.changed`, `agent.handoff.received`, `source.imported`, `source.snapshot_comparison.changed`, and `watch.source.changed`.
- A profile may subscribe to zero through seven unique supported kinds. An empty list is an explicit opt-out; unknown profiles, unsupported kinds, duplicate kinds, and oversized lists shall be rejected without changing the previous subscriptions.
- `watch.source.changed` shall be created only by the dedicated Watch version-change path. Generic event intake shall reject it. Its event reference may contain only opaque Watch/version/source identifiers and SHA-256 digests; it shall not contain source text, quotes, filenames, paths, or model output.
- A successful edit shall affect only subsequent event matching. Existing event records and queued wake requests shall remain unchanged.
- The UI shall disclose that changes are saved only in the running process and do not start an agent runtime. It shall present each option as an accessible checkbox within a collapsed-by-default “Manage wake triggers” disclosure.
- `PUT /api/v1/agents/{agentID}/subscriptions` shall require an explicit JSON array, reject unknown fields, and use the existing loopback Host/Origin boundary. The boundary is a browser cross-origin protection, not authentication against another process under the same OS user.
- Subscription state shall remain process-memory-only and revert to defaults after a core restart.
- The feature shall not read accounts or fetch files, invoke a model/runtime/connector, or perform provider writes. The dedicated Watch path may inspect an already-imported source digest and queue a reference-only wake; it shall not send content to analysis.
- The snapshot-comparison event shall be available only as an explicit owner-prepared local event; see `watch-snapshot-comparison-wake` for its metadata and routing limits.

## Deferred requirements

- Durable profile settings, live source-specific consent, OS/account permission checks, and runtime context gates require their separate storage, authority, connector, and runtime qualification work.
