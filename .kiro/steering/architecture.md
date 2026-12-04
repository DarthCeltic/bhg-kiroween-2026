# Architecture steering

The intended stack is a Go 1.23+ single binary, SQLite, and separate React/TypeScript applications built with Vite. Windows is the first qualification target. Do not claim support on another platform until it has been run and qualified.

The six package planes are evidence, context, learning, authority, execution, and experience. They are packages in one binary, not separate services.

Agent wake is a cross-plane capability, not an additional service: evidence records the trigger; context routes it to subscribed profiles and assembles a scoped packet; authority grants any context or action permission; learning may propose; execution handles permitted external writes; experience shows the event, queue, and decision. A queued wake is not a running agent. Until a local or external agent runtime is selected and qualified, wake requests stop in the local queue.

Every data capability has two distinct decisions: BHG's task-scoped consent and the underlying OS/account permission where one exists. Check both immediately before use. Local-model access is bound to a source digest, model digest, and purpose. Remote service disclosure needs a payload preview and service-specific approval; an OS permission or OAuth scope alone does not grant BHG consent.

Invariants:

1. Only execution may hold external-write credentials or call a provider write endpoint.
2. Learning may emit untrusted proposals only; it cannot write trusted memory, policies, or approvals.
3. Authority decides whether an operation is permitted. Execution re-verifies the binding at the network boundary.
4. Context and experience cannot write the vault, mint approvals, or call providers.
5. Structured assertion lookup is authoritative. Ranked search is discovery only.
6. One profile represents one owner in P0.
7. Bind network listeners to loopback only. Add LAN or paired-device support only after its own security design and tests.
8. Treat event delivery as at-least-once input: deduplicate by source identity, keep payloads untrusted, and require explicit scoped context before resuming an agent.
9. Permission is least-privilege and revocable. Denial, revocation, or unavailable OS capability blocks the access path; never fall back to a broader permission.
10. Loopback Host/Origin checks protect browser routes from cross-origin requests; they do not authenticate another process running as the same OS user. Sensitive P0 data and authority require the package-isolated caller path and OS-backed owner verification in `.kiro/specs/p0-local-workbench/` before release or provider writes.

Keep schema changes additive and immutable where required by the P0 specification. Migration `0001_initial.sql` already exists and is immutable; the owner-authorized decisions in `docs/SCHEMA-GATES.md` allow a synthetic-only P0 ledger, not durable storage of real personal documents. Add a new numbered migration only after its applicable schema and data-protection gates are closed.
