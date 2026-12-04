# MCP egress retention preview policy v2

Date: 2026-11-03

## Scope

The one-item Continuity read preview now states the destination boundary and retention separately for BHG, the self-reported MCP host, and the host's model provider. The request carries these disclosures, the read receipt field list names them, and the Commitments Workbench renders them beside the exact purpose, fields, exclusions, redaction state, digest, expiry, and release status.

The destination names the self-reported MCP principal and states that neither that host identity nor its configured model provider is verified by BHG. BHG retains the source only in the current in-memory Continuity session and request metadata/digests in a bounded in-memory queue. An approved read returns the exact one-item fields over MCP stdio. The host may retain that returned copy or pass it to a provider whose identity and retention are not visible to BHG.

The policy remains one current item, one latest version, one read, five-minute expiry, and one-use approval. No grant is created by preview, and no BHG provider request or network egress is performed.

## Verification

- `go test -count=1 ./internal/authority ./internal/experience/api -run '^TestMCP' -timeout 120s` passed on the Windows/amd64 development host.
- `npm run build:commitments` passed TypeScript checking and the Vite production build. Vite reported the existing 500 kB chunk-size advisory; the generated Commitments bundle was 550.55 kB.
- `git diff --check` passed.
- `python scripts/check_text_integrity.py` passed across 529 UTF-8/LF text files.

These are component and production-build checks. The product owner path remains locked until the installed boundary and owner verification qualify; this browser session could not render the updated page. The preview does not enforce or verify retention by an MCP host or model provider. No P0 acceptance case was run or changed; all 50 remain `NOT_TESTED`.
