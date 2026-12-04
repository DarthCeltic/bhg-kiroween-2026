# P0 model and device permission design

## Local model path

1. The owner presses **Check onboard models**.
2. BHG requests model metadata from the fixed loopback Ollama `/api/tags` endpoint. It does not launch Ollama or invoke inference during discovery.
3. BHG filters to installed model records with a non-zero local size and stable digest; cloud-tagged entries are excluded.
4. The owner selects one imported source and one model. The UI shows source name/hash/size, model name/digest, purpose, and that the request goes to the local runtime.
5. The owner grants the exact source/model pair for proposal-only analysis in this process session.
6. On a separate **Analyze** action, BHG rechecks the grant, source digest, model digest, and local model inventory, then sends only the selected source to Ollama.
7. The model returns structured candidate terms with verbatim quotes. Go validates quote uniqueness and computes byte offsets from the source bytes. Invalid or ambiguous quotes are dropped with an explanation.
8. A proposal can create a saved evidence span; the owner still has to accept the assertion in the normal workbench.
9. Revocation blocks every later inference call. No source or result is persisted.

The Ollama client uses a fixed loopback address, disables proxy use and redirects, applies request/response limits, sets an 8,192-token context, accepts at most 6 KiB of source text, and has bounded discovery and generation budgets. Discovery is capped at 5 seconds; generation may wait up to 90 seconds for a cold model to begin responding, with a 2-minute total request cap. Schema-bound extraction explicitly sends `think: false`; reasoning traces are not stored. Runtime errors are classified without retaining response bodies. There is no remote model endpoint setting in this feature.

The synthetic evaluation runner records per-case expected/observed facts, exact source digests, model/runtime/build identities, latency, model disk size, sampled GPU use, and separate Ollama server and `llama-server` model-runner working sets. It records runner process names and labels those memory values as aggregate host-process samples, not model-attributed RAM. The pilot status is always `exploratory_only`; it cannot create owner-granted model use, accepted assertions, or provider authority. A clean abstention is a measured result, not the same state as a timeout or malformed response. Its controlled protocol verifies exact model name/digest residency through the fixed-loopback `/api/ps` metadata endpoint, requests unload with `keep_alive: 0`, verifies absence before each cold sample, and verifies residency before and after paired warm samples. Cold means absent from Ollama's running-model inventory; it does not mean a fresh Ollama process or a cleared operating-system file cache. Failed residency checks are recorded as errors and do not send the associated prompt. The protocol, case labels, and acceptance-policy version are retained in each report.

The versioned candidate thresholds live in `docs/evidence/model-evaluation/ACCEPTANCE-THRESHOLDS.md`. Passing synthetic thresholds is evidence for a candidate review only; it does not grant source access or qualify imported-source inference.

### Service-owned oracle adoption and model qualification

The service-owned owner-authentication database has a separate append-only metadata path for (1) an explicit adoption, rejection, or revocation of the exact synthetic corpus/oracle/policy digests and (2) qualification or revocation of one exact model name/digest after a completed evaluation passes the frozen policy. Both decisions are challenged through the service owner-action ceremony and committed with the verified proof. Evaluation start and proposal preflight read these records from the service manager; renderer-provided receipts, fixture state, or an in-memory job alone do not establish adoption or qualification. The persisted model record contains an evaluation-report digest and bounded aggregate results/build/runtime/resource metadata, not the report, source passages, quotes, or model output. Model grants and proposal results remain process-session-only.

This source implementation does not create an adoption or qualification record. The metadata tables are initialized inside the pre-provisioned owner-authentication database; their use relies on the qualified service-owned storage boundary and does not qualify that boundary. A passing assessment still requires the exact current corpus and oracle to have an explicit owner adoption, three complete evaluation repetitions, the fixed cold/warm protocol, and required host probes. A second exact owner action records the candidate as qualified only after those checks pass. The source-specific grant and its separate expiry/revocation checks remain required before any proposal. No model is currently qualified and imported-source inference remains blocked.

The Analyze action shows an indeterminate progress bar and elapsed time because Ollama does not stream progress to this feature. It names the 90-second cold-start and 2-minute request limits. The owner can cancel the request or close the model workspace; the browser abort propagates through the API request context into the model call. API error codes preserve timeout, unavailable runtime, incomplete response, oversized response, schema mismatch, and runtime rejection as separate UI states. A cancelled or failed call does not retain proposals.

The Models workspace also offers a separate controlled synthetic evaluation. It accepts only an exact installed model name and digest, reads the Ollama version from the loopback `/api/version` metadata endpoint without sending a prompt, runs the embedded synthetic corpus, reports per-case progress, permits cancellation, and lets the owner download session reports as JSON. If compiler metadata omits the source revision, the runner uses bounded read-only Git commands as a fallback; unavailable identity remains explicit. The runner is capped at three full-suite repetitions and three cold/warm pairs, runs at most one job at a time, and retains the five most recent jobs in process memory; the UI reloads that history after a page refresh. A cold cycle may unload the selected model from Ollama memory; it never deletes model files. The in-app report is always `exploratory_only` and cannot qualify a candidate. An unchecked per-run opt-in starts local NVIDIA `nvidia-smi` and, on Windows, bounded PowerShell probes for total system RAM and aggregate `ollama*`/`llama-server*` working sets. The report displays unsupported probes as unavailable, not as zero; process memory is explicitly not attributed to the selected model. No provider endpoint is contacted by these probes. Independent oracle review, the required repeated runs, resource-limit analysis, and a consented source-specific challenge remain separate gates.

## Permission model

Represent a data action as a capability request containing: requesting feature/agent, data class, selected source or device resource, purpose, recipient, operation, scope, duration, and revocation state. BHG consent is one gate. OS permission and service account authorization are separate gates, both rechecked at use time where applicable.

The current Go + browser shell can use the browser file picker for an owner-selected source, and can call the local Ollama loopback service. It cannot prompt for arbitrary Windows desktop, Android, or Apple system permissions. The UI reports those device capabilities unavailable until a native adapter exists.

## Service disclosure

No external service connectors are present. Future service calls must show a human-readable payload preview, minimize fields, distinguish read from write, record the exact destination and scope, and obtain an explicit grant for that service operation. OAuth/API authorization does not replace BHG consent.

## Current limits

- The model is proposal-only; no assertion, policy, approval, invoice, or provider action is created from model output.
- An exact quote is source-grounded but does not prove the proposed value is entailed by that passage. Owner review remains required; deterministic numeric/date/currency checks and broader semantic-support qualification remain open.
- Real-model inference and task accuracy have not been qualified; the owner must use the explicit grant and Analyze flow before any imported source is submitted.
- The session grant ledger is not durable and is not authentication against another process under the same OS user.
- OS-level permissions have not been implemented. The Windows first-qualified app is still a localhost web app, not a packaged native Windows application.
