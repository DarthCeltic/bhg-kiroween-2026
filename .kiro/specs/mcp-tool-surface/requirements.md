# MCP tool surface requirements

## Purpose

Give Kiro and other MCP hosts a useful, auditable way to inspect BHG while keeping MCP calls within BHG's consent, authority, and execution boundaries.

## Current implementation

1. The `bhg mcp` command MUST use stdio and MUST NOT open a network listener.
2. The single BHG server MUST expose the six bounded BHG status, security-boundary, invoice-readiness, project-document, and Continuity tools: `bhg_status`, `bhg_security_boundary`, `bhg_invoice_draft_readiness`, `bhg_project_document`, `bhg_request_continuity_item_access`, and `bhg_read_continuity_item`; the nine BHG Scroll Research tools: `bhg_research_status`, `bhg_research_overview`, `bhg_research_scrolls`, `bhg_research_scroll_brief`, `bhg_research_findings`, `bhg_research_jobs`, `bhg_research_actions`, `bhg_research_plan`, and `bhg_research_open`; and two inert owner-review proposal tools: `bhg_request_research_proposal` and `bhg_read_research_proposal`.
3. BHG MCP MUST call only fixed BHG core routes over canonical `127.0.0.1`, use no proxy, reject redirects, enforce response limits, and strictly validate JSON. The BHG core research connector MUST use only its fixed loopback research-route allowlist; `/api/file` MUST accept only the exact transfer-gate path, command requests MUST use only `/registry` and dry-run `/plan`, and `/submit` MUST NOT be reachable. The MCP child MUST NOT receive the research planning token or call a provider write route.
4. Project document reads MUST accept only `backlog`, `build_status`, or `decisions`; MUST never accept a path; MUST label the returned text as untrusted; and MUST return its SHA-256 and byte count.
5. A Continuity request MUST cover one item, the latest version, a specific purpose, the target read tool, the normalized item ID, the self-reported MCP principal, exact returned fields, source session/revision, content digest, and five-minute expiry. Creating a request MUST NOT return the item's text.
6. The owner-facing queue MUST preview the exact current item version and disclose the purpose, claimed principal, unverified identity status, destination, fields, expiry, and digest. The destination MUST identify the self-reported MCP host and clearly state when its configured model provider is not visible to BHG. The preview MUST describe retention separately for BHG, the MCP host, and the configured provider; it MUST NOT imply BHG can control or verify host/provider retention. Bind those disclosures to the request and read receipt. Approval MUST be one-use and expiring. Denial, revocation, stale source/version, wrong principal, expiry, and replay MUST fail closed.
7. The read tool MUST return only the exact latest item version covered by the approved request and MUST consume the approval once. It MUST NOT return prior versions or other items.
8. The Kiro setup UI MUST show the actual tool scope, report that a Kiro MCP session is not verified by BHG, and provide configuration with an empty `autoApprove` list.
9. Tool annotations are descriptive hints. They do not authorize access or prove behavior.
10. This version MUST NOT expose arbitrary source evidence, accepted assertions, Continuity lists/history, consent approval tools, invoice reservation, approval of external actions, provider dispatch, invoice sending, or payment recording.
11. Scroll Research MUST be integrated under the single BHG UI/API/MCP identity with BHG tool names. Its results MUST be marked untrusted. Target-level readiness detail and target-naming findings MUST remain withheld; action planning MUST remain dry-run only. Attribution and source revision MUST be retained in `THIRD_PARTY.md` and the internal provenance record. The BHG UI MUST distinguish configured endpoints from a verified live connection and MUST surface the 8787 port collision.
12. Research proposal tools MUST accept only the exact synthetic `acquire.dry_run` action and `SYNTHETIC-CONTROL-001` parameters. A proposal MUST bind the exact action and parameters, current research-action catalog digest, purpose, self-reported unverified MCP principal, and five-minute expiry; disclose its destination and retention; and remain inert and owner-review-only. Creating, approving, and reading a proposal MUST use only the existing read-only current-catalog path (`bhg_research_actions` / `GET /registry`) when checking the catalog; they MUST NOT submit a plan to `POST /plan`, start work, or execute the proposed action. Reading a proposal MUST require a matching unexpired one-use owner decision and current catalog and MUST reject denial, revocation, expiry, stale catalog, wrong principal, and replay.

## Full target

1. Add other purpose-specific read tools only after BHG can obtain and recheck a task-scoped consent grant at the point of access.
2. Action tools MUST create a visible BHG request bound to the exact tool, arguments, purpose, principal, evidence versions, destination, expiry, and operation digest.
3. A tool request, protocol session, request ID, tool description, or model output MUST NOT mint or widen BHG authority.
4. Any permitted provider write MUST call the execution plane and recheck every required gate at the network boundary. MCP MUST hold no provider credentials and MUST NOT call provider write endpoints directly.
5. Cancellation before the execution boundary MUST have no external effect. A timeout or lost response after that boundary MUST remain UNKNOWN and reconciliation-only.
6. Add transport, consent, strict input, identity, retry, cancellation, failure, and execution-boundary tests to a versioned P0 candidate. Keep the frozen 50-row manifest unchanged and do not run mapped tests until mappings, independent oracles, and test names are adopted.

## Acceptance boundaries

- Current Go tests qualify the implemented BHG package behavior only; they are not MCP P0 acceptance results.
- The MCP cases remain drafts in `docs/evidence/p0/2026-11-01-mcp-p0-semantic-drafts.md` and are not added to the frozen manifest. The synthetic research-proposal tools are package behavior, not a mapped P0 acceptance result.
- No provider endpoint or live research service is accessed by the current tests; research tests use synthetic loopback fixtures. Live service availability and freshness remain unverified.
- The project-document tool returns project text to the MCP host. An owner-approved Continuity read returns one exact session note/plan version. Either may then be sent to the host's configured model provider; BHG cannot verify that provider identity.
