# BHG Scroll Research source provenance

Date: 2026-11-01

## Source and license

- Repository: private `DarthCeltic/<private-research-archive>`; local checkout `<local-argus-checkout>`.
- Reviewed checkout commit: `9ec1eaf25ef2bcc9096b72b00b566934dedd7bcc` (`archive/argus-root-20261021`).
- `argus/connect/mcp_server.py` SHA-256: `41b12d3be31de1b039dd34e555938c96ced2ec5afd807d9d890be46643aede4d`.
- License: Apache-2.0, verified from the checkout's `LICENSE`.
- The adapter, projection, README, tests, and project metadata were clean relative to the reviewed commit. The working tree has extensive unrelated staged, modified, and untracked work; this review made no changes to that checkout.

## Source capability reviewed

The reviewed source adapter exposes eight fixed research capabilities: overview, scroll list, scroll brief, finding search, job history, action catalog, dry-run action plan, and UI link. The source projection separates endpoint and field policy from transport, withholds target-level readiness details by default, and does not submit, execute, cancel, or resume work from its MCP surface. Tool output may reach the host's configured model provider.

The source connector reads a local command token only for its planning API and does not return the token. BHG carries that planning boundary forward but moves token access into the BHG core process. BHG does not offer an override that exposes target-level readiness details.

## BHG integration

BHG implements the integration in Go in `internal/scrollresearch`. Its Workbench and MCP API use BHG names, and all nine research tools (including status) are exposed by the existing BHG stdio MCP server. The MCP child calls fixed BHG core routes; only the core reads the configured loopback research services and the planning token file. The BHG connector enforces a fixed read-route allowlist, one exact transfer-gate file path, bounded projections, target withholding, untrusted-data labels, a dry-run-only `/plan` route, and no `/submit` route. The BHG UI has a tool explorer for the read workflows and dry-run planning.

No source Python file, separate MCP server, or Kiro settings entry is included. BHG did not modify the source checkout. The adaptation is attributed in `THIRD_PARTY.md` and uses the existing Apache-2.0 project licensing.

The source read service's default port is 8787, which is also BHG's default core port. If both services run on the same machine, BHG must use a different loopback port through `BHG_LISTEN_ADDR`, or the read service must use another port. BHG does not guess or probe default research URLs; all three `BHG_RESEARCH_*` settings are explicit.

## Runtime verification limits

- The owner-maintained source checkout existed during review.
- `<local-argus-dir>\runtime\argus-connect\Scripts\python.exe` was absent. No Python environment was installed.
- No research API service was started. The BHG-to-service handshake and live tool invocation were not tested.
- The ARGUS checkout was on commit `9ec1eaf25ef2bcc9096b72b00b566934dedd7bcc`. A read-only `git ls-remote` observed remote `HEAD` `4e770a83246d98f907e937c24f0383df2290b30f`; it was not fetched or merged because the active checkout contains substantial user work.
- The Python connector environment is not a BHG requirement because BHG uses its Go implementation. The owner-maintained local read/planning services still need to be configured and run. BHG marks them as configured only from endpoint syntax and token-file presence; it does not claim liveness or freshness until a tool is explicitly run.
- No BHG or Kiro configuration was changed outside this repository. The source checkout remains untouched.
