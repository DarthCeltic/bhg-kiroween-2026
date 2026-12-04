# Shared connection capability design

## Descriptor and lifecycle

The shared layer is a versioned capability descriptor and a small owner-visible lifecycle vocabulary. It is not a universal OAuth client or credential store. A provider adapter supplies its supported operations, permission requirements, local/remote boundary, data projection, freshness signal, retention, and provider-specific revoke behavior. The UI renders those facts in the current domain screen.

The candidate directory in `apps/shared/connection-capability.ts` declares a contract version, capability and catalog adapter versions, operation, OS/provider permission, data fields, purpose, recipient, frequency, history scope, freshness, custody/retention, offline fallback, fixtures, conformance boundary, and phase receipt note. It sets every entry to no default access. The shared `ConnectionsWorkspace` renders the same directory in Commitments and Continuity. These declarations support discovery and review; they do not create BHG grants or call providers.

Calendar capabilities remain provider-specific. The Google Calendar catalog entry refreshes only the public BHG setup-readiness metadata already used in Life Pulse, shows its current first blocker and detail, and links to the separate owner-reviewed Life Pulse flow. It never reads the protected account record or starts OAuth. Microsoft Calendar remains a separate `not-added` entry until its own Graph adapter and tenant-consent path exist; Google readiness is not evidence of Microsoft support.

An operation request binds:

- provider/source identity and capability version;
- one operation and exact resource/account selection;
- requested fields, date/history window, and purpose;
- BHG grant plus separate OS/provider/device permission state;
- credential or source custodian and retention policy;
- source time, BHG receive time, freshness state, and receipt reference;
- expected side effect (`read`, `local change`, or `external write`) and recovery path.

The descriptor is visible and reviewable. It is not itself a grant, provider token, authority proof, or evidence that a call succeeded.

## Reuse existing BHG components

- `internal/connectors` owns bounded connector lifecycle, permission checks, session cursors, deduplication, and untrusted event provenance for its implemented adapters.
- `internal/evidence` and Watch own source identity, versions, citations, comparison, and change review.
- Authority grants own BHG purpose/action consent and revocation. Existing model grants are source/model/purpose-bound.
- The execution plane owns external-write credentials and provider writes, and will own protected provider read credentials where the account data boundary requires it.
- Passport/capsule and Rosetta carry reviewed context or proposal packets; they do not inherit connector permission or provider authority.

The first shared screen path is in-context Money: a reviewed synthetic account scope, a distinct empty first read, two-page correction, separate current-versus-available projection, and a manual plan fallback. A selected local document and the Cisco one-read Watch adapter appear as distinct source families. Existing Gmail/Drive, model, peer/device, and PayPal implementations map to the descriptor only as each source's real supported operations are independently verified.

## Storage and privacy

Credential custody and data lifetime are capability-specific. Provider secrets and tokens stay in the qualified execution credential store. OAuth browser redirects and Link handoff return only short-lived, narrow tokens to the component that needs them. Local file access uses OS file permission and selected paths; local models use local runtime/model identity; peer/device capabilities use their own OS and pairing proofs. Do not place all of these behind a generic credential field.

The current product boundary does not qualify persistent financial-data storage or same-user credential isolation. Until those gates pass, the bank-to-budget flow uses a fixed synthetic update in page memory and no account token. The existing manual plan remains a separate tab-session scenario and clearly states that storage is unencrypted and synthetic-only.

## Status and failure behavior

The UI distinguishes `scope review`, `permission required`, `initial sync pending`, `connected`, `stale`, `reconnect required`, `paused`, `revoked`, `disconnected`, and `unavailable`. Empty initial data is not an empty account. Reconnect always starts a new owner-visible scope review; it never performs an automatic provider call. Pause blocks refresh but preserves visible state. Disconnect/revoke stops access while preserving imported evidence until a separate erase. Erase reports active data and managed backups independently and uses the qualified deletion journal.

No capability is available because another capability succeeded. A Plaid transaction read does not enable money movement; a PayPal invoice draft does not enable sending or payment recording; a file import does not grant model access; a model grant does not make its proposal trusted; a source watch does not authorize an action.

## First vertical

Use the financial account activity spec as the first deep capability. Implement and evaluate only the account-free synthetic lifecycle first. Add Plaid Sandbox transport, Chime institution flow, PayPal reporting, and other providers later behind their exact permission and custody requirements. Record each provider's API operations, scopes, freshness/cost, data fields, and independent oracle before enabling it.
