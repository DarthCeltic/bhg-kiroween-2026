# Installed provider-gate inventory — 2026-11-15

## Scope

Read-only check of the installed BHG package and the current private preview to establish whether the first finance-provider implementation gate has qualified. No owner-verification prompt was started. No account data, provider credentials, provider account, or provider API was accessed. The installed package, running service, preview, and provider state were not changed. This follow-up only added this evidence note and its link in the BHG index.

## Candidate identity

- Source checkpoint: `fcda8a4f5946bd1d3f7122dbccb7f1ab0bc4874d` on `codex/money-planning-partner-20261114` in the private worktree `<private-build-root>\worktrees\devnet-watch-offline-20261114`.
- Installed package inventory found `DarthCeltic.BHG` version `1.0.0.73`, status `Ok`, with `SignatureKind=Developer`.
- The `BHGProtectedState` Windows service was `Running`; its process was `bhg`. No TCP listening socket was found for that service. This inventory does not inspect or qualify its IPC boundary.
- The local preview at `http://127.0.0.1:57143/healthz` returned HTTP 200 and reported build revision `825a5baeb5aac3477f1d5e04ac18799c0e8c06a1`, `build_modified=true`, `execution_ledger=ready-synthetic-only`, `external_connectors=not-configured`, and `provider_dispatch=disabled`.
- `GET http://127.0.0.1:57143/api/v1/security-boundary` returned HTTP 200 and reported `runtime_mode=unpackaged-development`, `same_user_process_isolation=not_qualified`, `owner_verification=not_qualified`, `sensitive_authorization_available=false`, `provider_writes_enabled=false`, and host capabilities `data_scope=synthetic-only` and `protected_storage=not-qualified`.

## Result and next gate

The provider-read gate is still closed. The installed-package inventory confirms that a package and service exist; it does not qualify same-user process isolation, owner verification, the storage broker, financial credential custody, backup/restore, recovery, revocation, deletion, or redaction. The preview explicitly reports its unpackaged security boundary as unqualified. The store implementation also reports `synthetic-only-unqualified` with `RealDataImportAllowed=false`; see `internal/storage/privatepersonal/credentials.go` and the open checklist in `.kiro/specs/protected-local-storage/tasks.md`.

Before enabling any provider connection or accepting account data, complete and retain synthetic qualification evidence for the exact installed boundary and storage lifecycle. Then follow `.kiro/specs/finance-provider-read-integrations/tasks.md`: Plaid Transactions Sandbox first, Chime only after runtime institution/product/country/OAuth confirmation, and PayPal transaction and balance reads with separate scopes. No provider-write capability is part of this sequence.
