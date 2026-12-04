# P0 local workbench requirements

## Scope

This feature adds a session-only product slice on top of the local BHG process. It connects exact text evidence to owner-accepted assertions and demonstrates event-driven agent wake routing. The packaged synthetic acceptance path additionally supports one fixed cited Continuity sample in a separate, unqualified SQLCipher candidate table; this exception does not make general Continuity data durable. It does not add AI execution, live email access, approvals for external actions, or a payment adapter.

## Requirements

### Local API boundary

- The process shall continue to bind to IPv4 loopback only.
- The workbench API shall accept writes only from the canonical local app origin or the configured Commitments loopback Vite origin.
- The API shall reject an unexpected Host, cross-site write, duplicate JSON key, or unknown authority field.
- Host/Origin checks shall be described as browser cross-origin protections, not authentication against another process running as the same OS user.
- The current unpackaged development workbench shall be identified as lacking same-user process isolation. Until the qualified production boundary exists, development mode shall remain synthetic-only, session-only, and unable to authorize provider writes.
- A production P0 build shall prevent an unrelated process running as the same Windows user from reading protected workbench/session content or changing grants, approvals, or execution state. Loopback binding, Host/Origin, Fetch Metadata, a bearer token readable by the browser, and current-user DPAPI alone do not satisfy this requirement.
- The production client-to-core boundary shall authenticate the BHG package identity and the exact authorized client process using OS-enforced isolation and access control. For the validated Windows broker layout, the IPC endpoint shall use an explicit DACL that allows the current logon SID for the normal token access check and the exact package SID for the AppContainer restricted-token check, reject remote clients, and verify the OS-reported client PID against the retained broker-launched process handle before exposing a request to application code. A same-logon peer may connect at the pipe layer; it shall not receive application data or cause an operation before exact-process verification. A public loopback listener shall not be the authority boundary.
- The production Windows package shall declare `uap10:SupportsMultipleInstances` or provide an equivalent OS-enforced guarantee that every broker activation receives a fresh process. The broker shall fail closed if activation resolves to an already-authorized live process instead of a new client instance.
- Production PayPal credentials shall be retrieved only by the isolated execution broker from a store inaccessible to unrelated same-user processes. The unpackaged/Kiro runtime shall not open `.env` or read PayPal credential environment variables. Synthetic HTTP-contract tests may construct in-memory clients with fake credentials and a local test server; they shall not enable external PayPal requests.
- Owner-sensitive actions shall require OS-backed user verification over a fresh, single-use challenge bound to the exact operation, merchant/account binding, payload digest, evidence versions, policy version, and expiry. A challenge is invalid after any bound value changes, after expiry, or after first use. OS user verification does not establish PayPal merchant permission.
- Failure or unavailability of package identity, IPC access control, or OS-backed user verification shall keep sensitive reads and mutations unavailable and provider dispatch disabled.
- No route in this feature shall call a third-party service or provider write endpoint.

### Fixed synthetic Continuity restart demonstration

- The unpackaged development workbench shall keep general Continuity notes session-only.
- The packaged synthetic acceptance service may persist only the fixed `Community room planning note` built from the bundled synthetic community-room source and exact quoted passage. The repository shall reject any changed title, body, source reference, hash, byte range, topic, date, item kind, or additional item.
- The only correction shall append the fixed V2 wording to the exact V1 item with an `owner_corrected` review state. Revisions that bypass the exact-version correction route shall fail closed.
- The fixed demo row and its independent store/revision metadata shall each carry an enforced `synthetic_only=1` marker. They shall live outside the general Continuity and credentials tables. Startup shall reject orphaned rows, unknown scope, invalid citations, or unsupported versions.
- The API shall require the current store identity and revision for save, correction, and forget. After service reopen it shall return the exact retained item and citation with explicit `persistent_database_candidate_unqualified` and `restart_readback_unqualified` labels. Those labels shall not imply that general persistence, the key boundary, backup, or recovery is qualified.
- Exact-version forget shall remove the fixed demo row, advance the store revision, and report that it is absent from the current repository while disclosing that secure erasure is not established. An explicit later create may add only the same synthetic V1 sample.
- This demonstration shall not mount the general durable Continuity adapter or change `RealDataImportAllowed`; it shall not accept private source text, external connectors, or provider writes.

### Source and passage

- The owner shall be able to import `.txt` or `.md` files up to 1 MiB.
- The import shall reject empty, malformed UTF-8, unsupported, or oversized sources.
- The process shall hold the original bytes in memory for the current process lifetime and show a SHA-256 digest and byte length.
- A passage shall be stored as a start and end byte offset and accepted only if `0 <= startByte < endByte <= sourceByteLength`, both endpoints land on UTF-8 code-point boundaries, and the stored quote equals the exact imported bytes in that range. Empty passages shall be rejected without changing evidence or history state.
- A selected passage shall match the exact imported bytes; browser character offsets shall not be treated as source byte offsets.
- The owner shall explicitly record a predicate, interpretation, optional agreement scope, and optional valid-time window.
- Assertion valid-time windows shall use half-open ISO calendar-date intervals `[valid_from, valid_until)`: the start date is included and the end date is excluded. An empty bound is open; when both bounds are supplied, `valid_until` shall be later than `valid_from`.
- A bounded successor shall affect date-specific authority only while its validity interval contains the queried date. Outside that interval, an earlier assertion remains eligible unless another effective correction, supersession, or retraction changes it; a competing unresolved assertion shall keep the result ambiguous.
- The resulting assertion shall say that the owner accepted it; the UI and data shall not imply the source or interpretation is objectively true.
- Recorded time shall remain separate from the optional valid-time window.
- A local hash-linked history shall be labeled as an integrity aid, not independent proof.
- The owner shall be able to retract one exact accepted assertion version with an explicit confirmed local action. Retraction shall preserve the assertion and source evidence, append hash-linked history, and exclude the retracted assertion from current conflicts and invoice previews. It shall not be described as secure erasure or recall of information already shared.

### Event-driven agent wake

- The owner shall be able to submit a bounded synthetic/local event with a typed event kind.
- Event content shall remain untrusted data.
- An exact replay of `(source, external_id)` shall not create a second event or duplicate wake request; reuse of that identity with changed content shall be rejected as a conflict.
- Matching sleeping profiles shall transition to `wake_queued` through deterministic subscriptions.
- The owner shall be able to choose zero or more supported event kinds per registered profile; edits affect future matching only and shall not alter existing queue items.
- Each wake request shall initialize an ephemeral session envelope bound to one event reference, agent profile, context policy, and context digest; this slice shall not copy the event body into the wake request.
- The initialized session shall stop at `initialized_waiting_for_runtime`; it shall not be described as a running agent.
- The UI shall disclose when a profile is queued and when no agent runtime is available.
- No event shall reach an email account, model, other agent process, or provider in this slice.
- The owner may separately copy an event's original text body into Evidence after reviewing an exact preview bound to the event-envelope and body digests. The new source shall retain the event ID and payload digest, remain untrusted, session-only, and unclassified, and create no assertion, model grant, operation, or external write. Replays shall reuse the same source; changed content under the same event identity shall fail closed. This explicit handoff shall never copy model output. Snapshot-comparison events contain references and digests only and shall not be imported as source text.

### Session lifecycle

- Sources, spans, assertions, event bodies, and wake requests shall remain in memory only.
- The UI shall disclose that data disappears when the Go process exits.
- The fixed packaged synthetic Continuity sample is the sole exception to process-only lifetime in this spec; it shall be visibly labeled as synthetic and as an unqualified persistence candidate.
- The system shall not describe an in-memory record as durable, a queued request as a running agent, or a local digest as authenticated proof.

## Deferred requirements

- Durable evidence/assertion and Continuity storage of real personal data remains blocked on the unresolved protections in `docs/SCHEMA-GATES.md`, including encryption, key ownership, backup, restore, redaction, and deletion. Migration `0001_initial.sql` is already owner-authorized for synthetic-only P0 execution-ledger data; it does not qualify crash/power-loss guarantees or permit personal documents in the ledger.
- Live email/provider event connectors require separately scoped consent, credential ownership, safe cursor/replay semantics, source provenance, and security review.
- Agent execution requires a selected and pinned runtime, least-privilege context assembly, explicit authority, resumable session state, cancellation/retry rules, and runtime evidence.
