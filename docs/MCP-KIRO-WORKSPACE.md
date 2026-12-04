# Kiro workspace MCP configuration

The project-local configuration in .kiro/settings/mcp.json starts BHG's stdio MCP command from the BHG repository root. Open the repository root as the Kiro workspace and ensure go is available on PATH with a toolchain compatible with the go 1.26.0 declaration in go.mod. The command is go run ./cmd/bhg mcp; it builds from this checkout and has no fallback executable. If go is missing or the build fails, Kiro cannot start this server.

The server advertises a fixed 17-tool catalog. This Kiro workspace entry disables the five tools whose server annotations are not read-only: Continuity access request/read, research proposal request/read, and the dry-run research planner. Kiro's disabledTools setting is host-side availability filtering; the BHG server remains responsible for its own consent and authority checks. autoApprove is explicitly empty, so this configuration does not auto-approve calls. No credentials, environment variables, remote MCP endpoint, or provider-write tool is configured.

The remaining 12 Kiro-available tools are bounded status, allowlisted project-document, invoice-readiness, and Scroll Research read/navigation views. Project-document and research results are untrusted and may be sent by Kiro to its configured model provider. The workspace config does not establish that Kiro loaded it or that the MCP server is connected. Kiro may also merge other globally configured servers; inspect the MCP Servers panel and configuration priority before relying on the effective workspace catalog.

The disabledTools setting filters Kiro agent availability; it does not remove those handlers from BHG's underlying MCP protocol catalog or constrain another MCP client that launches the command without this project config. BHG's own consent and authority checks remain in force. Kiro documents agent-level MCP configuration as higher priority than workspace configuration, so inspect the selected agent's effective MCP settings before assuming these five tools are hidden.

BHG's local core must be running on its configured loopback address for core-backed tool calls. The bhg mcp child uses stdio and makes fixed loopback calls only when a tool needs the core. If the core is unavailable, those calls return errors; no remote service or provider fallback is used. Keep the core's port configuration consistent with BHG_LISTEN_ADDR when the default 127.0.0.1:8787 is occupied.

## Deterministic local contract check

From the repository root, run:

    go test -tags integration ./cmd/bhg -run '^TestKiroWorkspaceMCPConfigLaunchesReadOnlyBHGTools$' -count=1

This test starts the exact configured go run ./cmd/bhg mcp command against a temporary synthetic loopback core, lists the server's full catalog, checks the configured Kiro-disabled set, and confirms the effective 12-tool projection. It also calls only the synthetic bhg_status route. It does not start Kiro or prove Kiro's UI discovery; capture that separately in the actual Kiro MCP Servers panel after opening the BHG workspace.
