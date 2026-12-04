# BHG MCP integration

## What is implemented

`bhg mcp` starts BHG's local stdio MCP server for Kiro and compatible hosts. It expects the BHG core to be running at `127.0.0.1:8787` (or at the address in `BHG_LISTEN_ADDR`) and the working directory to be inside this checkout. The MCP process does not open a network listener, start the core, connect directly to a research service, or receive the research planning token.

The single BHG server exposes seventeen tools: six bounded status, security-boundary, invoice-readiness, project-document, and Continuity tools; nine Scroll Research tools; and two synthetic owner-review proposal tools.

| Tool | Data returned | Effect |
| --- | --- | --- |
| `bhg_status` | Runtime, storage, agent, connector, local-model, and dispatch status | Read-only |
| `bhg_security_boundary` | Owner-verification, same-user-isolation, and provider-write qualification status | Read-only; advisory only, grants no authorization |
| `bhg_invoice_draft_readiness` | Six Sandbox invoice-draft gates and their blockers | Read-only; no credentials, ledger operation, or provider request |
| `bhg_project_document` | One of `docs/BACKLOG.md`, `docs/BUILD-STATUS.md`, or `docs/DECISIONS.md`, with SHA-256 | Read-only; bounded, untrusted text |
| `bhg_request_continuity_item_access` | Pending request ID and expiry only | Creates a volatile owner-review request for one item and a stated purpose; does not return item text |
| `bhg_read_continuity_item` | One latest version of one Continuity note or plan | Consumes a matching, unexpired one-use BHG approval and returns only the approved item version |
| `bhg_research_status` | BHG Scroll Research configuration and fixed tool catalog | Read-only; configuration does not prove service liveness |
| `bhg_research_overview` | Bounded route readiness, blockers, integrity, and scientific ceiling | Read-only; target-level readiness detail is withheld |
| `bhg_research_scrolls` | Route membership and labelled-control status | Read-only; bounded projection |
| `bhg_research_scroll_brief` | One scroll's projected status and finding counts | Read-only; target detail is withheld |
| `bhg_research_findings` | Bounded findings search | Read-only; target-naming excerpts are withheld |
| `bhg_research_jobs` | Bounded job history | Read-only; does not start or control jobs |
| `bhg_research_actions` | Local planning-service action catalog | Read-only; requires the local planning token file |
| `bhg_research_plan` | One action's dry-run plan | Sends only to the local `/plan` route; never submits or executes |
| `bhg_research_open` | BHG-local Workbench navigation link | Read-only; never links to a separate research UI |
| `bhg_request_research_proposal` | Pending owner-review item for the exact synthetic `acquire.dry_run` action, `SYNTHETIC-CONTROL-001` parameters, purpose, and self-reported host; includes destination, retention, digests, and expiry | Expires after five minutes; checks the current catalog through the local read-only `GET /registry` path and creates an inert review item; does not submit `POST /plan`, start work, execute the action, or dispatch to a provider |
| `bhg_read_research_proposal` | One owner-approved synthetic proposal | Rechecks the current catalog through local read-only `GET /registry`, then consumes a matching unexpired one-use decision for the self-reported host; returns the stored proposal without submitting `POST /plan` or executing it |

No arbitrary BHG source text, accepted assertions, Continuity list/history, PayPal account content, invoice reservation, approval of external actions, dispatch, invoice-send, or payment-record tool is exposed. Research proposal parameters are restricted to the synthetic control scroll and remain inert; request, approval, and read checks use only the current action catalog's read-only `GET /registry` route and do not submit a plan to `POST /plan`. The proposals do not authorize a research job or provider request. Their BHG queue metadata and host-supplied synthetic parameters remain in process memory until expiry, bounded pruning, or process exit; the host may retain its copy, and BHG cannot inspect any provider configured by that host. Research data is limited to the fixed projections described below. The owner can approve, deny, or revoke a Continuity access request only through the BHG Workbench. Tool annotations are hints, not permission. Project documents, approved Continuity output, and requested research results may reach the MCP host and the model provider configured by that host; BHG cannot inspect the host's provider identity.

The MCP child uses fixed BHG core routes on canonical `127.0.0.1`, rejects redirects and proxy use, caps response size, and strictly validates JSON. Consent POSTs set the BHG core's own loopback origin. The project reader accepts no path argument and reads only the three named project documents under a verified BHG root. Each document is capped at 168 KiB so even worst-case JSON escaping leaves room inside the 1 MiB MCP stdio frame; the current `BUILD-STATUS.md` is 167,225 bytes.

### BHG Scroll Research

The BHG core owns a Go connector in `internal/scrollresearch`. The browser UI and MCP child both call the same fixed BHG core API. The core reads only explicitly configured loopback research URLs from `BHG_RESEARCH_READ_URL` and `BHG_RESEARCH_PLAN_URL`; these values have no defaults. The token file path comes from `BHG_RESEARCH_COMMAND_TOKEN_FILE`. The BHG core reads the token only for the action catalog and dry-run plan request. It is never returned to the UI or MCP child.

Read routes are fixed to prize boards, surfaces, blockers, findings, scrolls, integrity, command-job history, and one exact transfer-gate file path. `/api/file` cannot read another path. Planning uses only authenticated `GET /registry` and `POST /plan`; `/submit` is not in the route allowlist. Each plan request is generated with `dry_run: true`. BHG uses a no-proxy client, rejects redirects, caps bodies, and validates strict UTF-8 JSON. Target-level readiness detail and target-naming finding excerpts remain withheld. All service output is labeled untrusted data.

The source research service and BHG core must use different loopback ports. The source read service's default is 8787, which is also BHG's default core port; set `BHG_LISTEN_ADDR` to another port (for example `127.0.0.1:8790`) if the read service keeps 8787. The Workbench reports endpoint syntax and local token-file presence only; it says `Configured · not probed` and never claims liveness or data freshness until a tool is run.

### One-item Continuity consent

The host must identify one existing Continuity item ID and give a specific purpose. BHG binds the pending request to the target read tool, normalized item ID and purpose, self-reported MCP client name/version, source session and revision, exact latest item version, returned field list, content digest, destination disclosure, and a five-minute expiry. The MCP request response contains no Continuity text.

The Workbench previews that exact item version, purpose, destination, claimed host, fields, expiry, and digest. Approval is explicit, expires with the request, and can be revoked before use. At read time BHG checks the same claimed host and source session/revision/version/digest, then consumes the approval once before returning the item. A changed item, expired or revoked approval, wrong host claim, replay, or malformed request fails closed. Prior item versions and other Continuity items are not returned.

The MCP client name/version are self-asserted by the protocol and are not proof of Kiro's process identity. BHG cannot inspect the model provider configured by the host; the Workbench says so before approval. This feature relies on the current local OS-user boundary, uses in-memory consent state, and loses requests when the core exits. It is not a substitute for the future protected storage design or a cross-process identity system.

## Configure Kiro manually

Kiro supports workspace-level MCP settings at `.kiro/settings/mcp.json`. Add the single BHG entry to the existing `mcpServers` object, replace the repository path, and keep tool auto-approval empty:

```json
{
  "mcpServers": {
    "bhg": {
      "command": "go",
      "args": ["-C", "<BHG_REPOSITORY_PATH>", "run", "./cmd/bhg", "mcp"],
      "disabled": false,
      "autoApprove": [],
      "disabledTools": []
    }
  }
}
```

The Workbench provides the same BHG-only snippet and does not edit Kiro settings. Configure `BHG_RESEARCH_READ_URL`, `BHG_RESEARCH_PLAN_URL`, and `BHG_RESEARCH_COMMAND_TOKEN_FILE` on the BHG core process, not in the MCP child entry. Start the core first. BHG's status and this snippet do not prove that Kiro connected.

## Verification

The fresh Workbench was opened in Kiro at `127.0.0.1:8978` with isolated temporary development data. The MCP panel visibly showed the connected BHG core, session-only evidence, disabled provider writes, and an unverified Kiro MCP session. A synthetic Continuity request displayed its exact latest-item preview, purpose, self-reported host claim, destination/provider disclosure, requested fields, expiry, and digest. Denying it visibly changed the request to `DENIED`, showed `Access request denied`, and returned the pending count to zero. This verifies the local owner-review UI path; it does not verify a Kiro MCP server connection, identity, or selected provider. No Kiro configuration was changed. The existing previews at `127.0.0.1:8977` and `127.0.0.1:8899` and their process data were left untouched.

On the current BHG Scroll Research integration revision, `go test -count=1 -timeout 240s ./...`, focused race tests for `internal/scrollresearch`, `internal/authority`, `internal/context`, `internal/experience/api`, and `internal/mcp`, `go vet ./...`, `go build -buildvcs=false ./...`, both frontend production builds, `go mod tidy -diff`, `npm.cmd run check:text`, all seven text-gate self-tests, `gofmt -l cmd internal`, and `git diff --check` passed. The text-integrity gate checked 277 UTF-8/LF files. The new Scroll Research Workbench surface was production-built but not visually reviewed in Kiro; the earlier Kiro review above covered only the Continuity consent UI. No live research-service or current Kiro MCP connection was verified. No PayPal or other provider request was made. The frozen P0 manifest is unchanged; all 50 rows remain `NOT_TESTED`, and no mapped suite was run.

On November 1, 2026, the `internal/mcp` stdio component test was tightened to assert that SDK discovery negotiates MCP `2026-07-28` and identifies the server as BHG before listing and calling tools. This is component interoperability evidence, not a mapped P0 result or a live Kiro connection.

## Integration source provenance

BHG's policy adaptation is attributed in `THIRD_PARTY.md`. The source file, pinned revision, SHA-256, and Apache-2.0 license verification are recorded in `docs/evidence/mcp/2026-11-01-bhg-scroll-research-source-provenance.md`. The source checkout remains unchanged and separate from the BHG product. No second server entry or source Python code is shipped.

## Remaining MCP work

The owner-maintained local read and planning services have not been configured or probed in this build. The research tool unit/API/MCP tests use synthetic services; they do not establish live service availability, data freshness, scientific qualification, or Kiro server connection. The current status is therefore `NOT CONFIGURED`/`NOT VERIFIED` until the owner provides explicit loopback endpoints and runs the services.

The frozen 50-case P0 manifest remains unchanged and `NOT_TESTED`; MCP row mappings, independent oracles, test names, and owner adoption remain open. Do not run the mapped suite yet. Follow-on MCP work includes retaining service connection evidence, adding additional source-specific reads only after privacy review, and adding action proposals only through BHG's consent, authority, and execution gates. The BHG MCP process has no provider credentials and cannot call provider writes. PayPal invoice draft creation remains disabled until all six gates qualify; invoice sending and payment recording remain outside P0.
