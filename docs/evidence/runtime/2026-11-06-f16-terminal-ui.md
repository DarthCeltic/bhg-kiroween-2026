# F16 terminal runtime UI evidence

## Candidate and scope

- Candidate base: `c63f64ffa6873e80231ce1442dfff7825c402da5`.
- Change scope: the existing AgentRuntimePanel terminal consumer and focused component tests.
- Fixtures: fixed synthetic session IDs, scopes, grants, and fake API responses.
- This note records a UI consumer check. It does not accept F16 or qualify the packaged runtime.

## Behavior checked

- A dropped cancellation response triggers a single exact-session cancellation POST followed by a read-only runtime overview GET.
- A newer terminal checkpoint is bound to the same session, wake, event, agent, grant, context scope, and tool scope. The cancelled session shows its exact context and read-only tool scope and a revoked process-session grant.
- Terminal sessions do not offer dispatch or revoke controls. Further runtime actions fail before another fetch.
- Results are rendered only for a structurally complete completed checkpoint. Failed or cancelled sessions with contradictory result data show an inconsistency notice and withhold the result.
- The runtime consumer continues to disclose that provider writes are disabled and that the privatepersonal storage candidate is not F13-qualified.
- Failure output uses fixed messages for known runtime codes; unknown response codes are not echoed into the panel.

## Verification

- `node --test src/components/agent-runtime-cancel.test.mjs src/components/agent-runtime-lifecycle.test.mjs src/components/agent-runtime-failure.test.mjs src/components/agent-runtime-terminal-ui.test.mjs` passed 14/14.
- `npx.cmd tsc --noEmit` passed. Tests used temporary `node_modules` junctions to the already-installed root Node dependencies; those local junctions remain outside the commit because command policy rejected removal.
- `python scripts/check_text_integrity.py` passed with 1,569 UTF-8/LF text files checked; `git diff --check` passed.

The cancellation scenario used a deterministic fake fetch implementation and server-rendered component markup. It did not start the Go API, invoke an agent or model, contact a provider, or perform a browser session. Durable restart recovery, LocalService identity, installed owner verification, and F13 protected-store qualification remain open.
