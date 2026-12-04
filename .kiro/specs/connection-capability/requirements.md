# Shared connection capability

Status: proposed cross-product contract with a candidate versioned discovery catalog and shared entry screen in both apps. Existing Gmail and synthetic-mailbox code, Watch source review, model grants, and provider-specific execution gates remain separate implementations. The catalog does not claim they are one working connection system or qualify provider access.

## User outcome

From the normal screen where work happens, the owner can understand what a source or service can do, which data and permissions it needs, how fresh its information is, where its credentials or local access live, what happens while offline, and how to pause, revoke, disconnect, or erase it.

## Scope

The shared contract covers local files and folders; email, calendar, drive, and communications; bank and payment sources; work and engineering systems; local and hosted models; peer, capsule, and device sources; and domain-specific services when their operations are documented and supported. A provider contributes only the capabilities and operations it actually implements.

## Requirements

1. Every connection descriptor shall name a source/provider, source kind, supported capability, allowed operations, data classes and fields, exact purpose, resource/account selection, authentication or OS permission mechanism, credential custodian, freshness signal, retention lifetime, and revoke/erase behavior.
2. Capabilities shall remain distinct: source read, event watch, model inference, data export, peer/device access, and provider mutation shall not be inferred from one another. A write capability requires an execution-plane operation and its own exact authority and receipt.
3. BHG consent and the underlying account, operating-system, device, or provider permission shall be represented and checked separately. Recheck both immediately before use. A missing, expired, denied, or revoked permission blocks that capability without broader fallback.
4. The UI shall show operation, scope, destination or local boundary, purpose, credential custodian, retention, freshness, offline behavior, and present status before connection or use. Synthetic fixtures and planned adapters shall never be labeled connected or verified.
5. Lifecycle states shall distinguish not configured, scope review, permission required, connecting/initial sync, connected, stale/degraded, reconnect required, paused, revoked, disconnected, unavailable, erase pending, and erased. Empty first sync, denied access, unavailable provider, and zero-result reads shall remain distinct outcomes.
6. Pause, revoke, disconnect, and erase shall be separate actions with exact effects. Pause stops future reads while retaining the current authorized connection; revoke removes BHG permission and blocks calls; disconnect ends the external link where the provider supports it; erase removes BHG-managed data under the qualified deletion contract. The UI shall say when provider-side removal or secure erasure is unavailable.
7. Each observed source value shall identify its source, source version or receipt, source-observed time, BHG-received time, and freshness meaning. A webhook is an untrusted update hint; a connection status is not evidence that every source value is current.
8. Connection implementations shall preserve originals or exact provider identity as required for reconciliation inside the appropriate protected boundary. Redacted receipts shall not reveal credentials, tokens, raw source bodies, or unnecessary account identifiers.
9. Imported content and service events remain untrusted data. A connection does not authorize model egress, action, or memory changes. Each later context grant, model call, or external action requires its own exact source, purpose, destination, and authority check.
10. The same app shall support an explicit manual or offline path where the domain permits it. The path shall retain provenance and label its source without pretending a manual import is a live provider connection.
11. Shared UI primitives shall be reusable across source kinds but shall not normalize away provider differences in consent, freshness, custody, deletion, or supported operations.
12. Until the platform and protected storage boundaries qualify, personal connection state, credentials, source data, and sync cursors shall remain synthetic or in-memory. No live account enrollment or spend is implied by this spec.
13. Provider readiness is provider-specific. The directory shall show Google Calendar readiness from the same BHG readiness metadata used by Life Pulse, with the current blocker and next step, while keeping Microsoft Calendar a separate not-enabled capability. A Google status shall never imply Microsoft Graph support; directory status checks shall not read an account, start consent, or call a provider.

## Acceptance boundary

Acceptance is per capability and per source kind. A reusable status card or shared type alone does not qualify a provider. Evidence must cover the actual normal screen, exact capability/permission checks, denial/revocation, freshness and empty states, retention/deletion, offline fallback, exact build, and any provider-specific sandbox or account result. The first deep example is the synthetic bank-to-budget flow in the [financial account activity spec](../financial-account-activity/requirements.md); it must remain explicitly account-free.
