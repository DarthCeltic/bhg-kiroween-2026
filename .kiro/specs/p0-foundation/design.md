# P0 foundation design

Status: historical foundation baseline. The follow-on local workbench spec supersedes its statement that the UI only uses `/healthz`. The current process has a synthetic-only SQLite execution ledger and still makes no third-party API call from the local workbench.

## Current slice

The Go entrypoint serves an unauthenticated, non-sensitive health response and two embedded static application paths on IPv4 loopback. The initial frontends are independent Vite workspaces. No database is opened, no user data is stored, and no third-party API is called.

## Build flow

1. Install the pinned npm workspace dependencies from package-lock.json.
2. Build both React applications into internal/experience/ui/static.
3. Build or run the Go entrypoint; the ui package embeds those static folders.
4. Keep the evaluation manifest at NOT_TESTED until a future test run records build identity and an independent oracle result.

## Boundaries

- Migration `0001_initial.sql` exists and implements the owner-authorized synthetic-only P0 schema decisions recorded in `docs/SCHEMA-GATES.md`. Its existence and unit tests do not qualify crash/power-loss behavior or authorize real personal data in durable storage.
- The UI does not connect to an API beyond the separate health route.
- PayPal credentials, AI runtime configuration, and network egress are absent.
- The module path is `github.com/DarthCeltic/brain-housing-group`, matching the private GitHub repository. No external release has been made.
