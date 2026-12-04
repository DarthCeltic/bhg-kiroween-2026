# MCP tool surface design

## Boundaries

BHG runs as the MCP server over stdio, launched by the user's MCP host. The process has one fixed BHG identity and exposes a bounded tool catalog. The first implementation uses the official Go MCP SDK and supports the current MCP specification baseline while retaining SDK compatibility for older peers. It does not expose an HTTP MCP endpoint.

The read-only handlers use two BHG core routes: `/healthz` and `/api/v1/execution/gates`. The core client rejects non-loopback addresses, uses no proxy, refuses redirects, uses request timeouts, caps response bytes, and rejects malformed UTF-8, duplicate keys, unknown fields, and trailing JSON. The invoice readiness route is a status view; it reads no credentials and performs no ledger or provider operation.

Project documents use a separate exact-name allowlist. The process can read only the backlog, build status, and decisions files under the verified BHG project root. It rejects path inputs, symlinks, non-UTF-8 content, and documents over the configured byte cap. The result carries a content digest and an explicit untrusted-text label. No `.env`, user source file, or arbitrary path is reachable through this tool.

## User experience

The MCP bridge also creates one-item Continuity access requests. The request tool exposes only the pending request ID and expiry. The Workbench previews the exact latest item version; the request binds the item ID, purpose, MCP client name/version claim, source session/revision, returned fields, content digest, and destination disclosure. Approval is one-use and expires after five minutes. The read route consumes the approval under a lock, then returns the item only if the source session, revision, version, digest, and principal still match. No item history or other Continuity entry is returned.

The MCP client identity is self-asserted. The selected model provider cannot be inspected or enforced. The user-facing panel discloses both facts. Consent state is process-memory-only and relies on the local OS-user boundary; it does not qualify durable privacy controls or cross-process identity.

## BHG Scroll Research integration

The existing BHG core owns the Go research connector. `bhg mcp` and the Workbench call fixed routes on that core; the MCP child does not own service URLs or the planning token. The core uses explicit BHG-owned loopback URLs, a fixed research read allowlist, one exact transfer-gate file path, and only authenticated planning `/registry` and dry-run `/plan` routes. `/submit` is unreachable. Redirects and proxies are disabled, response and request bodies are bounded, and JSON is strict.

The connector adapts the owner-reviewed projection and target-withholding policy. It returns bounded fields only, marks service output untrusted, withholds target readiness detail and target-naming findings, and does not establish scientific results. The Workbench exposes configuration and tool runs while distinguishing syntactically configured endpoints from service liveness. Source revision and Apache-2.0 attribution remain in the third-party inventory and internal provenance note.

The MCP server exposes a fixed 17-tool catalog: six bounded BHG status, security-boundary, invoice-readiness, project-document, and Continuity tools; nine Scroll Research tools; and two synthetic owner-review proposal tools. The Kiro workspace configuration disables the five tools whose server annotations are not read-only (Continuity request/read, research proposal request/read, and the dry-run planner) and leaves `autoApprove` empty. The Workbench's MCP panel explains the tool scope, BHG core status, disclosure to the MCP host's model provider, and provider-action limits. It offers one Kiro workspace configuration entry that launches `go run ./cmd/bhg mcp` and requires the owner to insert it into Kiro's configuration. BHG does not edit Kiro configuration or claim that a Kiro connection is active.

## Expansion path

The current research proposal tools are limited to the synthetic `acquire.dry_run` action for `SYNTHETIC-CONTROL-001`. They bind the exact action and parameters, current catalog digest, purpose, and self-reported unverified principal; disclose destination and retention; expire after five minutes; and require a matching one-use owner decision to read. Request, approval, and read checks obtain the current catalog through the existing read-only `bhg_research_actions` / `GET /registry` path; they do not submit a plan to `POST /plan`, start work, or execute the action. Add other bounded reads and proposals only when the destination can be disclosed, the request is bound to its exact arguments and evidence, and the corresponding BHG consent and authority checks can be repeated at use time. The MCP client cannot approve its own requests. Proposals remain separate from execution and cannot trigger provider calls. The queue must work over stateless MCP requests without trusting transport state or model-supplied handles.

After that, implement only action handlers whose corresponding BHG workflow already has a complete UI, authority decision, execution-plane adapter, durable intent, recovery, and retained evidence. Until the six PayPal gates qualify, invoice draft creation remains unavailable to MCP. Invoice sending and payment recording remain outside P0.

## Reference sources

- MCP specification baseline: `https://modelcontextprotocol.io/specification/2026-07-28`.
- Official Go SDK: `github.com/modelcontextprotocol/go-sdk` v1.8.0.
- Kiro workspace MCP configuration: `https://kiro.dev/docs/mcp/configuration/`.
- Owner-authorized integration source is recorded in `docs/evidence/mcp/2026-11-01-bhg-scroll-research-source-provenance.md` and `THIRD_PARTY.md`.
