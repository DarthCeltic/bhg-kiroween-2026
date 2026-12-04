# BHG integration onboarding and conformance

Status: implementation guide for a candidate capability directory. It does not enable provider access or qualify a provider, host, package, account, legal basis, or production deployment.

## Add one operation at a time

1. **Name the owner and scope.** Record a stable provider, operation, adapter and capability version, source kind, deployment environment, supported resource/account types, regions, dependencies, provider terms, and disabled reason. Keep account, workspace, household and profile ownership explicit.
2. **Declare reach before building a connection button.** List provider and OS permission separately from BHG authority. State exact selected resources, returned fields, purpose, recipient, history window, frequency, background behavior, source and fetch times, custody, retention, and offline/manual fallback. Leave default access off. A capability listing is not a grant.
3. **Keep the adapter narrow and isolated.** Add only the named operation to the owning domain or execution adapter. Do not route provider calls through a generic credential field, browser component, model tool description, import parser, or another provider's transport. Keep confidential secrets and provider writes in the execution plane. A read operation does not dispatch a write.
4. **Make provider behavior explicit.** Document pagination, cursor expiry, ordering, duplicate delivery, correction and removal semantics, rate limits, backoff, outages, cancellation, retries, partial batches, and provider-side revoke. Stage complete reads and commit the normalized data and cursor atomically. Treat webhook messages as hints until provider state confirms them.
5. **Make evidence phase accurate.** Record the operation, version, environment, scope, source/as-of time, local fetch time, retained projection, result receipt, and each external phase that actually completed. Keep auth/session setup, data read, provider draft, send, payment, delete, and device-control outcomes separate. After an error, state what was sent, what was not sent, and what remains unknown. Do not infer non-delivery from a later phase failure.
6. **Test the negative path with synthetic inputs.** Add deterministic fixtures and adapter conformance checks for unsupported scope, cancellation, permission expiry/revocation, TLS hostname/chain failure, stale account binding, empty first read, paginated replay, mutation during pagination, duplicates, removals, corrections, partial failure, erase, process restart, and outage. A mock, fixture or passing unit test never counts as live provider evidence.
7. **Keep revocation operations distinct.** Local pause stops BHG work. Provider revocation ends provider access. Disconnect may require a provider acknowledgement. Erase removes the declared BHG copies and derived projections under a qualified deletion policy. Explain prior exports, backups and copies already shared. Fence in-flight work on revoke and prevent older backups from restoring authority.
8. **Qualify before enabling personal data.** Identify the protected execution component, owner/profile binding, same-user isolation, secret store, encrypted data store and backup behavior, recovery, support/incident owner, user export and deletion flow, provider terms, regions and costs. For real account flows, independently qualify the exact installed build and provider environment before setting readiness to available.

## Current candidate map

The shared catalog and entry screens are in `apps/shared/connection-capability.ts` and `apps/shared/ConnectionsWorkspace.tsx`. They are discovery and scope-review UI, not a connector manager. The local selected-file path, synthetic account activity path, and one-read Cisco Watch path keep their own payloads and lifecycles. The synthetic mailbox connector remains email-shaped. PayPal read and invoice operations remain separate. Plaid, Chime, Microsoft Graph, Drive, and calendar provider adapters are not enabled by this guide.

The finance example is defined in `.kiro/specs/financial-account-activity/`. Cisco's one-read example is specified in `.kiro/specs/watch-catalyst-inventory-example/`. Review `.kiro/specs/connection-capability/` for the shared requirements and acceptance boundary.

## Release evidence checklist

- [ ] Exact candidate, adapter/capability version, provider and environment are named.
- [ ] Permission and reach review shows resource, fields, purpose, recipient, history, frequency, cost and retention.
- [ ] Actual UI route and owner actions are recorded from a fresh profile.
- [ ] Initial known input, complete pagination/readback, and source-bound receipt are retained.
- [ ] Cancellation, deny, expiry, TLS failure, partial failure, empty result, replay, correction, pause, revoke, disconnect and erase are independently exercised as applicable.
- [ ] Cross-profile/process access, restart, backup restore and in-flight revoke cases pass for the qualified storage boundary.
- [ ] Provider terms, rights, distribution, accessibility, support and incident response are reviewed.
- [ ] Any provider write has a separate fresh exact approval, idempotency key where supported, and provider readback or explicit unknown result.
- [ ] Synthetic, local, sandbox and production evidence remain labeled separately.
