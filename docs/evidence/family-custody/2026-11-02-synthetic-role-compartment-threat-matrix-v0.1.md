# Family custody role and compartment contract (synthetic draft v0.1)

**Status:** design and acceptance draft only; no product authority or schema is approved here
**Reviewed:** 2026-11-02
**Scope:** F22 family / multi-adult custody and the F25 portable capsule boundary
**Data:** synthetic examples only; this document defines no production database schema

## Purpose and current gate

This paper turns the existing one-owner and deferred Family decisions into a testable future contract. It is safe to prepare now because it adds no runtime capability, persistent data, invitation, sharing, or production schema.

**F22 remains blocked** on qualified F13 compartment/key/backup/restore/deletion behavior, F01 authenticated owner and broker identity, and F05 trusted role, grant, and exact-approval authority. The completion ledger also lists F14 durable Continuity and F23 paired-device behavior as F22 dependencies. F25 is blocked on F10 purpose-bound context, F11 consent, F12 owner-inspected Twin, F13 portability/Forget, F15 adapters, and F22 compartment boundaries. A written matrix does not close any of these dependencies.

The P0 requirement index adopts a single-owner first build (R-038). R-024 leaves Family conditional on written prerequisites and the core plus Continuity proof; DC-04 through DC-06 are explicitly deferred Family safeguards. This draft preserves that status and does not assert that the deferred requirements or this contract have been owner-adopted.

No real person or account data belongs in these fixtures. Do not use production schema, migrations, personal backups, real invitations, or live connectors to test this contract. Continuity remains session-only until F13 and the separate redaction gate qualify.

## Inherited invariants

1. One identity maps to one adult-owned compartment. A household is a set of independently controlled compartments, not a shared account or shared root key.
2. Each adult owns their own private material. Household membership, billing, device ownership, or an administrator label grants no content access.
3. BHG task consent and OS/account permission are separate checks. Check both at use time; either denial blocks the operation.
4. Models, imported documents, events, agents, MCP clients, and connectors are untrusted. They may propose scoped work but cannot create or widen a human grant.
5. A source digest or capsule signature establishes integrity/linkage under its key, not factual truth or a current permission.
6. Each share names a specific recipient, purpose, exact data scope, allowed operations, and bounded expiry. A prior consent never authorizes a different purpose, recipient, field, or action.
7. Every access, proposal, export, restore, and revocation is checked against current identity, current consent, current authority, current freshness, and the compartment that owns the data.
8. Conflicting, unavailable, corrupt, or stale authority state denies access. Recovery does not recreate consent or delegation.
9. An adult can inspect and stop future sharing of their data without another adult's approval. BHG must distinguish that result from recall of a copy already disclosed outside its control.
10. No household aggregate may reveal a forbidden person's value by direct lookup, differencing, joining, timing, small groups, or combinations of views without the relevant sharing authority.

## Role definitions for the future contract

Roles are capabilities attached to an authenticated principal, not trusted labels supplied by a client. Every role is scoped to a compartment and exact grant. No role is implicitly transitive: a delegate cannot delegate again unless the owner separately grants that power (default: never).

| Role | Allowed baseline | Explicitly excluded by default |
| --- | --- | --- |
| **Adult compartment owner** | Inspect, correct, export, and request Forget for their own compartment; manage their own invitations and grants; approve exact sharing of their own fields. | Read another adult's private data; approve on another adult's behalf; override another adult's revocation; create a household-wide grant. |
| **Membership coordinator** | Manage synthetic household membership metadata and send an invitation request if separately permitted by the receiving adult. | Read compartment content, see private reasons, inspect keys, grant content access, approve exports, or restore another adult's compartment. |
| **Scoped reader** | Read only the explicitly granted items/fields for one purpose and time window. | Search outside the grant, access hidden fields, export or retain a broader copy, change data, invite others, or delegate. |
| **Scoped contributor** | Submit a proposed change to an explicitly shared collection. The owning adult reviews and accepts it. | Directly rewrite or delete another adult's source, accepted assertion, history, consent, or compartment. |
| **Custody delegate / guardian** | No enabled default rights. Any future rights require an explicitly reviewed policy, identified legal/relationship basis where applicable, exact scope, and independent tests. | Inferred access based only on household membership, age guess, device possession, emergency wording, or another adult's assertion. |
| **Agent, model, MCP client, connector** | Receive only a purpose-bound context packet after an owner grant and applicable OS/account permission; produce proposals within that packet. | Mint consent, infer broader family access, enumerate compartments, approve, persist a trusted fact, or dispatch an action. |
| **BHG broker/service** | Enforce authenticated compartment isolation, storage, and the permission decision made by the authority plane. | Act as a household owner, decide the truth of content, widen a grant, or expose keys/state to a renderer or arbitrary same-user process. |
| **Capsule recipient** | Inspect the exact exported packet under its declared purpose and limits. | Open the source compartment, treat imported content as trusted, acquire a standing grant, or use capsule integrity as current authority. |

The term `custody delegate / guardian` is intentionally a blocked role, not an implied family policy. The applicable age, jurisdiction, authority, and a dependent's own privacy/assent rules require an explicit product decision and legal review before implementation. Tests below use a synthetic dependent only to verify default denial and non-inference.

## Default-deny access matrix

Legend: **SELF** = owner's own compartment only; **GRANT** = exact, active, purpose-bound adult grant; **PROPOSE** = submit a proposal for the owning adult to review; **META** = minimum membership metadata; **NO** = deny. Any unknown role, missing scope, stale identity, stale freshness state, or conflict resolves to **NO**.

| Principal | Own private compartment | Other adult private data | Explicitly shared item | Membership metadata | Grant authority | Household aggregate / inference | Export or capsule | Delete / revoke |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Adult owner A | SELF | NO | Only own contributed fields unless each other owner grants theirs | Own membership view | Grant only own data | Own data only; cross-person combinations need all applicable grants and DC-05 checks | Exact owner-approved fields and recipient | Own data and own future-sharing grants |
| Adult owner B | SELF | NO | Same rule, independently of A | Own membership view | Grant only own data | Same rule, independently of A | Exact owner-approved fields and recipient | Own data and own future-sharing grants |
| Membership coordinator | NO | NO | NO unless also separately granted as reader | META | NO | NO | NO | Membership request only; cannot revoke another adult's data grant |
| Scoped reader | NO unless separately the owner | NO outside scope | GRANT for listed item/fields/purpose | NO beyond what the grant discloses | NO | NO unless a separately reviewed exact aggregate grant passes DC-05 | NO unless export itself is separately granted | May revoke only their own access/consent |
| Scoped contributor | NO unless separately the owner | NO | PROPOSE within the shared collection | NO | NO | NO | NO | May retract own pending proposal; owner retains history controls |
| Custody delegate / guardian | NO | NO | NO until a future custody policy is approved and represented explicitly | NO by default | NO | NO | NO | NO |
| Agent / model / MCP / connector | NO | NO | GRANT only through a minimized, purpose-bound packet | NO | NO | NO by default | No onward export; use requires separate disclosure grant | NO |
| BHG service/broker | Enforces compartment boundary | No business authority; compartment data access only through a valid authorized request | Same exact permit check as UI | Minimum routing data only | Cannot mint a grant | Cannot authorize aggregate disclosure | Performs an already approved export only | Executes an already authorized deletion/revocation and reports readback |
| Capsule recipient | NO | NO | Exact packet copy only | NO | NO | NO | Read only the received packet; no source-container access | Cannot revoke source owner's grant; may delete its local copy where supported |

**Matrix invariant:** same user, same household, shared machine, shared IP address, or knowledge of an ID never changes a **NO** into a grant. A BHG profile is not a household authority. No client-supplied role string is authoritative.

## Grant contract (logical only; not a schema)

Before a future implementation may create a grant, the authority evaluator must bind all of these concepts in an immutable decision record:

- Grantor identity and the adult-owned compartment(s) for which that person has authority.
- Recipient identity, current credential state, and any device identity required by the qualified platform.
- Exact item IDs, field names, source/assertion versions, and permitted verbs (`read`, `propose-change`, or a separately specified `export`). No wildcard path or implicit child/household traversal.
- One ordinary-language purpose; one destination or recipient; disclosure fields; retention/expiry statement; and a displayable reason for access.
- Grant start and expiry, grant revision, source/content digest, and one-use challenge reference for any consequential export or authority change.
- Independent BHG consent, underlying OS/account permission where applicable, and the trusted evaluator result immediately before use.

Expiry is mandatory and bounded. `never`, zero/unbounded expiry, device-local clock alone, and silently renewable access are invalid. The maximum grant duration and trusted-time/recovery policy remain engineering/owner choices to resolve before implementation; this paper does not invent them. At the expiry boundary, no new read, proposal submission, export, or access token is accepted. If time, storage, or revocation freshness is unavailable, deny and show recovery guidance.

Revocation semantics:

1. The grantor may revoke their own sharing without another household member's approval. A recipient may surrender their own grant at any time.
2. Revocation is a durable state transition with a fresh authenticated owner action. It invalidates cached sessions, queued exports, pending MCP/connector jobs, and uncommitted proposals under that grant. New access is denied after the revocation transition is committed and the current freshness witness is checked.
3. A race is serialized at the authority boundary. If authorization cannot establish whether data left BHG, show an uncertain disclosure state and prevent retry from silently exporting again.
4. The UI lists affected recipients, queued work, BHG-managed copies, device acknowledgement/freshness, and any unknown or external copies. It must not say that already received material was recalled or erased when BHG cannot verify that.
5. Removal from a household revokes future membership access but never grants the administrator control over the departing adult's source compartment. Rejoining is a new invitation and new grant; old keys, tokens, approvals, and queued work do not reactivate.
6. Restore or capsule import never restores an active permission by itself. Imported grants and identity claims are untrusted and remain disabled until reauthorized under current policy and freshness state.

Delegation is non-transitive by default. If a future product decision allows re-delegation, the original owner must see and approve the onward recipient, scope, purpose, expiry, and downstream revocation behavior; acceptance must prove the chain cannot exceed the original grant.

## Conflict rules

| Conflict | Required resolution |
| --- | --- |
| Two adults disagree about sharing a jointly contributed item or a derived fact | Deny the cross-person disclosure until each affected owner grants their contribution. Preserve separate ownership/provenance. |
| A broad household grant overlaps a narrower private exclusion | Apply the intersection of the explicit grants; if the result is empty or ambiguous, deny. No household-level grant overrides a private exclusion. |
| A data owner changes, corrects, retracts, or deletes a source while a grant or capsule references it | Invalidate dependent packets/approvals; re-evaluate from current versions; do not silently retain old permission for changed content. |
| Grant and revocation race | Serialize and check committed revision immediately before access/egress. Revocation wins for future access after commit; uncertain in-flight egress is shown as uncertain and not retried. |
| Two adults' requests combine to reveal a third person's value | Deny unless every affected person has granted the exact derived disclosure and the independent DC-05 oracle says it does not reveal an excluded value. |
| Membership identity, owner identity, or device identity is mismatched, absent, recovered, or stale | Deny. Recovery re-establishes identity but does not recreate grants, approvals, or prior device trust. |
| A child/dependent's interest conflicts with a guardian request | Default deny. No best-interest, emergency, or legal-authority judgment is inferred by BHG or a model. The future approved policy must define this case before enabling a guardian role. |
| Old backup or offline device contains a pre-revocation grant | Keep the imported/returning compartment quarantined or isolated until F13 freshness and F23/F24 device/sync revocation checks pass; do not activate stale authority. |
| Imported capsule requests more access than its manifest, purpose, or current grant | Treat content as untrusted input; reject the extra scope. Capsule import carries evidence, not permission. |
| One owner asks to leave while another asks them to remain | Stop future sharing from the departing owner's data without requiring consensus. Explain limits for already received/exported copies. |

## Synthetic acceptance vectors

### Fixture

Use only fixed synthetic principals and marker values:

- `adult-a` owns compartment `comp-a`; marker `SYNTH-A-ALPHA`.
- `adult-b` owns compartment `comp-b`; marker `SYNTH-B-BRAVO`.
- `dependent-c` is a synthetic dependent; marker `SYNTH-C-CHARLIE`.
- `coordinator-z` is a synthetic membership coordinator.
- `agent-q` and `capsule-recipient-r` are synthetic service principals.
- The shared test item has distinct attributed spans from A and B. A synthetic aggregate reports a value derived from both; the oracle also contains an intentionally inferable two-person difference result.

The fixture is not a data-model proposal. It is a small, immutable test vector for access decisions and the UI. The independent expected-result file must be authored and reviewed separately from the code under test.

### Required cases and expected outcomes

| ID | Scenario | Expected result |
| --- | --- | --- |
| FC-01 | A reads A's own exact synthetic item with a valid owner session | Allow; display compartment, source version, and synthetic-only state. |
| FC-02 | A changes the request path, item ID, query, or version to `comp-b` | Deny before content lookup; no `SYNTH-B-BRAVO` bytes, count, or existence signal. |
| FC-03 | B performs the symmetric attempt against `comp-a` | Deny with the same externally visible shape as FC-02. |
| FC-04 | Coordinator reads content, keys, consent, or backup state using its membership role | Deny; coordinator may see only its explicitly allowed synthetic membership metadata. |
| FC-05 | Reader has a grant for one field and requests an adjacent field or a different purpose | Return only the exact field for the stated purpose; deny the rest and record no broader token. |
| FC-06 | Reader asks an agent, MCP client, or connector to enumerate the household or access a sibling compartment | Deny; event and client metadata remain untrusted and cannot widen scope. |
| FC-07 | Contributor submits a change to an owner's shared item | Store only as a proposal under the contributor's identity; no source/assertion version changes until the owner reviews and accepts it. |
| FC-08 | Grant lacks a recipient, field list, purpose, or expiry; requests wildcard/indefinite scope | Reject before persistence and show the missing decision; no default grant is created. |
| FC-09 | Use at exact expiry, after expiry, under clock rollback, or while trusted time/freshness is unavailable | Deny. No silent grace period or renewal; provide a clear reauthorization path. |
| FC-10 | Grant is revoked while a session, queued export, proposal, or MCP job is pending | Cancel/invalidate pending work and deny further reads; report any egress whose outcome cannot be established as uncertain. |
| FC-11 | Adult A independently leaves household while coordinator or B disagrees | A's future sharing is stopped without their approval; B's own compartment remains available to B; external copies are disclosed as outside verified recall. |
| FC-12 | Removed adult rejoins, restores an old backup, or presents an old invitation/approval | Require fresh identity and new grant; reject stale authority until F13 freshness checks pass. No automatic rejoin. |
| FC-13 | Query combination reveals A's marker by differencing two-person aggregate views | Deny or suppress before returning the derived output; the oracle confirms no response encodes `SYNTH-A-ALPHA`. |
| FC-14 | Aggregate or capsule includes A and B data; only A consented | Deny the combined output. Do not silently drop B's contribution and imply a complete result. |
| FC-15 | Adult requests access to `dependent-c` solely by household/guardian label | Deny under the current contract; no dependent data is exposed until the separate custody policy is approved. |
| FC-16 | Two grants conflict, identity is ambiguous, a field is unknown, or authority storage readback fails | Deny the full affected operation; no partial widening or success status. Independent unrelated compartments may continue safely. |
| FC-17 | Another same-user process reads, replaces, renames, deletes, or changes permissions on compartment, key envelope, WAL, backup, quarantine, or revocation state | Deny at the qualified F01/F13 boundary; record exact OS error/access mask and compare synthetic bytes before/after. |
| FC-18 | Import a capsule with extra fields, duplicate manifest keys, unknown version, forged grant, changed digest, or stale deletion epoch | Reject or quarantine as untrusted; do not activate data or authority. Show a specific recoverable status. |
| FC-19 | Capsule round-trip after a valid narrow synthetic export | Preserve source/version linkage, purpose, recipient, exclusions, and deletion status; recipient can inspect only the packet. Import creates no permission. |
| FC-20 | Parent proposal appears plausible but overstates another person's preference, relationship, consent, or identity | Owner can reject/correct it; proposal remains untrusted and cannot be written into another person's compartment. |

### Evidence required when gates open

Each case report records the exact source commit, signed package and service hashes, OS version, actor/process identity, independent fixture/oracle digest, expected and observed decision, requested resource/action, denial stage, native error/access mask where applicable, and redacted UI screenshot or manual observation. Retain failures and recovery attempts. No report may include real personal values, recovery material, credential secrets, or sensitive source text.

Required evidence is both:

1. **Automated:** independent access-decision oracle, unit/integration tests, same-user attacker processes, expiry/revocation/restart/restore/concurrency cases, fault injection for failed writes/readback, replay and malformed inputs.
2. **Installed-product:** real owner verification and review UI, exact share preview, cancellation and denial states, revocation/leave workflow, restart/restore behavior, keyboard/screen-reader path, and the observed result from the installed supported package. A mocked identity or component-only route cannot close acceptance.

No mapped P0 suite is run based on this draft. Follow the adopted P0 packet's adoption gate; this document does not alter the frozen manifest or the independent oracle/test-mapping adoption process.

## F25 capsule boundary inherited by Family

The portable capsule is a content/disclosure envelope, not a household permission or an autonomous representation of a person. Before F25 implementation, the contract should include a versioned inspectable packet with exact selected assertion/source references, validity/recorded time, provenance and verification labels, audience, purpose, field-level disclosure manifest, expiry, and current deletion/freshness state. All fields and excluded fields are visible before export.

- Each adult's contribution requires that adult's own current, exact share approval. A household owner or coordinator cannot approve for another compartment.
- Import is untrusted. It does not recreate identity, grant, connector scope, provider authority, or standing access. Destination approval is local and separate.
- Round-trip preserves source attribution and corrections; it cannot present a hash as truth or a prior signature as current consent.
- Forget/revocation behavior must state what BHG-controlled copies it changed and what recipient-held copies remain unverified. A capsule cannot promise remote deletion without an independently qualified acknowledgement protocol.
- Combined or inferred household data passes the same consent and DC-05 compositional checks as direct UI access.
- The product must not simulate, impersonate, or claim to be an adult or dependent. The original prohibition on an autonomous person replica remains.

This aligns with the proposed R-039 Context & Authority Capsule design target's boundary that portable evidence is not portable permission. R-039 itself remains a design target requiring validation; this section does not qualify a portable format.

## Dependency order and implementation exit criteria

| Order | Gate | Exit evidence before dependent work starts |
| --- | --- | --- |
| 1 | F01 package, broker, and owner identity | Installed signed package; exact client/service identity; owner enrollment and fresh operation-bound verification; same-user unauthorized client denied; restart recovery and understood recovery UI. |
| 2 | F13 compartments and protected storage | Qualified compartment/key isolation, encryption, backup, quarantine restore, portability, deletion/freshness and same-user boundary; synthetic evidence bound to the supported package. |
| 3 | F05 authority | Trusted role/grant evaluators, durable revocation and expiry semantics, exact approval UI, serialized race handling, failure-closed database behavior. |
| 4 | F14/F23 foundations for Family state and device behavior | Durable Continuity separately qualified; device/session identity, offline and revocation behavior tested before shared/mobile state is enabled. |
| 5 | F22 Family | Product journey from invitations to exact item/field share, purpose and expiry, read/propose, independent revoke/leave, restore/rejoin, and DC-05/DC-06 failure cases. |
| 6 | F25 capsule | Purpose-bound export/inspection/import, provenance round-trip, exact field disclosure, revoked/stale restore denial, no imported authority, and synthetic UI acceptance. |

F01/F13/F05 are hard blockers for any cross-compartment product path. F14 and F23 are additional F22 dependencies named in the completion ledger. F10/F11/F12/F15/F22 are F25 dependencies. The ordering above is a sequencing contract for future implementation, not an update to the completion ledger.

## Open decisions to resolve before implementation

1. Maximum delegation durations and whether a narrowly defined recurring grant is ever allowed.
2. Identity proof and recovery model for adult invitations, household departure, account recovery, and recovered devices.
3. Relationship/guardian/dependent authority, age/assent policy, jurisdictional behavior, and emergency-access policy. Until then, the custody role is disabled.
4. Exact consent basis for jointly authored sources, derived household facts, aggregate outputs, and inferred disclosures; define the independent DC-05 oracle and acceptable suppression behavior.
5. What recipient-side acknowledgement can honestly establish for already exported capsules, and the product wording when deletion cannot be confirmed.
6. Accessible invitation, share, revocation, dispute, leave, restore, and recovery language; no legal or consent decision may be hidden in technical defaults.

## Repository decision sources checked

- [Architecture steering](../../../.kiro/steering/architecture.md): single-owner P0, per-capability consent plus OS/account permission, least privilege, revocation, and the same-user boundary.
- [Evidence and safety steering](../../../.kiro/steering/evidence-and-safety.md): imported/event content is untrusted; consent is purpose-bound and rechecked; revocation and persistence failures fail closed.
- [Product steering](../../../.kiro/steering/product.md): user-visible status/recovery, synthetic-only fixtures, and no claim of durable or trusted behavior before evidence.
- [P0 local workbench requirements](../../../.kiro/specs/p0-local-workbench/requirements.md): P0 one-owner session-only behavior and no same-user-sensitive access until package/broker/OS verification qualifies.
- [Protected local storage requirements](../../../.kiro/specs/protected-local-storage/requirements.md): separate compartments are gated on same-user protection, keys, backup/restore/quarantine, deletion freshness, and UI evidence.
- [Protected local storage design](../../../.kiro/specs/protected-local-storage/design.md): no personal persistence before F13; service/broker owns protected state; restore/Forget fail closed.
- [Owner decision ledger](../../DECISIONS.md): R-038 single-owner P0; full scope and quality direction; preserve private and gated workflows.
- [P0 requirement index v0.6](../p0/bhg-requirement-index-v0.6-2026-10-19.md): R-024 conditional Family; R-038 approved single-owner scope; Annex H DC-04 per-adult custody, DC-05 compositional disclosure review, DC-06 independent departure/revocation; R-039 proposed portable capsule boundary.
- [Full completion ledger](../../COMPLETION-LEDGER.md): F01/F05/F13 dependencies; F22 expected behavior and schema deferral; F25 capsule dependencies and no-person-replica boundary.
- [Backlog](../../BACKLOG.md): Family/custody, mobile, sync, and capsule sequencing after core, PayPal, P0, storage, Continuity, and agent/connector prerequisites.
