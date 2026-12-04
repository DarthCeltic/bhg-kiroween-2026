# Offline scorecard: pinned local proposal path

**Reviewed candidate:** `b91a512f01a96599fc41eb50858689f796f9c41b`
**Review type:** offline source and document inspection only. No inference, model load, grant, oracle adoption, network call, OAuth, mailbox access, test, or build was performed.
**Decision:** the candidate remains **NOT QUALIFIED**. This scorecard measures implementation controls and fixture identity only; it is not a model-capability score.

> **Owner disposition update (2026-11-12):** Owner has since approved the exact corpus/oracle packet. Do not re-ask that decision; the durable protected-service receipt and model qualification are still required. The remaining model/source grant decisions in this scorecard are separate.

## Exact proposed path

- **Model:** Ollama `qwen3.5:9b-q4_K_M`
- **Pinned manifest SHA-256:** `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`
- **Request purpose:** `propose_source_grounded_terms`
- **Destination:** `http://127.0.0.1:11434`
- **Synthetic source:** `rate-and-scope`, fresh BHG source ID required at import; do not reuse a historical ID.
- **Source SHA-256:** `73dbff131a1dc339af21fa63ddc0d8443d6e96448b8aff871ab4b28a3330852d` (80 UTF-8 bytes).

The fixture bytes were read from [`cases.json`](../../../internal/modelqual/testdata/cases.json) and hashed locally. The result matches the [one-source consent card](2026-11-10-builder-b-one-source-consent-card.md): hourly-rate quote `USD 150 per hour.` at `[33,50)` and scope quote `accessibility review` at `[58,78)`. These are expected review targets from an **unadopted** oracle, not verified model outputs.

Existing metadata evidence in the consent card records Ollama `0.40.13` and the pinned tag present on 2026-11-10. This scorecard did not refresh that inventory or residency. The [decision packet](2026-11-09-zero-fee-local-model-decision-packet.md) records upstream Qwen repository/revision and Apache-2.0 metadata, while noting that the upstream-to-Ollama-quant relationship is unverified. Local inference avoids a hosted inference fee; it still uses local compute, storage, electricity, and bandwidth.

## Offline implementation-control score

Here, **static pass** means the current source contains the stated control. It does not establish that a runtime exercised the control.

| Criterion | Result | Source evidence |
|---|---|---|
| Exact synthetic fixture identity | **Static pass** — source size, digest, and two quote spans match the card. | [`cases.json`](../../../internal/modelqual/testdata/cases.json); fixture hash recorded above. |
| Grant binding | **Static pass** — the UI names the source digest, model name/digest, fixed purpose, and loopback destination; the API resolves the current source/model and fixes purpose/destination server-side. | [`Workbench.tsx`](../../../apps/commitments/src/Workbench.tsx); [`handler.go`](../../../internal/experience/api/handler.go); [`local_model_grants.go`](../../../internal/authority/local_model_grants.go). |
| Grant lifetime and use | **Static pass** — five-minute expiry, one-use consumption, and revocation are enforced by the session grant store. | [`local_model_grants.go`](../../../internal/authority/local_model_grants.go). |
| Stale-result refusal | **Static pass** — before inference the handler checks the current source, installed model, destination, and active grant; before returning, it re-reads and rechecks exact source bytes, model digest, destination, and consumed/unrevoked/unexpired grant state. | [`handler.go`](../../../internal/experience/api/handler.go). |
| Quote validation | **Static pass** — proposal quotes must be unique exact byte substrings; offsets are computed from source bytes. Value-marker checks are lexical warnings, not semantic entailment. | [`ollama.go`](../../../internal/learning/ollama.go); [`value_support.go`](../../../internal/learning/value_support.go). |
| Owner acceptance boundary | **Static pass** — results are displayed as untrusted proposals; review opens an editable owner form, and only the separate **Accept and record** action saves an assertion. | [`Workbench.tsx`](../../../apps/commitments/src/Workbench.tsx). |
| Oracle-adoption separation | **Static fail-closed pass** — proposal consent is separate from oracle adoption. Evaluation status reads protected service state, and evaluation start requires a matching owner-verified adoption receipt; a missing verifier denies status/start. | [`model_evaluation_admission.go`](../../../internal/experience/api/model_evaluation_admission.go); [`handler.go`](../../../internal/experience/api/handler.go); [`ModelEvaluationPreflightPanel.tsx`](../../../apps/commitments/src/components/ModelEvaluationPreflightPanel.tsx). |

**Offline control result: 7/7 static criteria pass.** This is not test evidence, model accuracy, or qualification. The preflight panel's disabled Dream-fixture example is separate from the pending rate-and-scope card and does not provide a live source ID or grant.

## Not run or not adopted

- **Live inference and proposal response:** **NOT RUN.** No model was loaded or prompted; no grant was issued. The existing card says the rate-and-scope case returned no candidates in earlier exploratory samples. That remains historical evidence only.
- **Accuracy and qualification:** **NOT RUN / NOT QUALIFIED.** Existing exploratory v3 evidence remains 29/51 expected facts matched, seven unexpected candidates, two value-marker mismatches, and zero runtime errors. Those historical results predate current scorer hardening and are not converted into a pass here.
- **52-case oracle adoption:** **NOT RUN / NOT ADOPTED.** The [oracle packet](V3-ORACLE-REVIEW-PACKET.md) remains pending separate owner review. Current code has a protected read/verify seam but no production adoption writer found in the service path inspected; the status endpoint fails closed when the verifier is absent and evaluation start rejects without it.
- **Latency, cold/warm runs, hardware resource samples, and repeated evaluation thresholds:** **NOT RUN.** The [acceptance thresholds](ACCEPTANCE-THRESHOLDS.md) require independent oracle review, three full-suite repetitions, three cold/warm pairs, and resource sampling before a recommendation. No model performance score is assigned.
- **Current model residency or service qualification:** **NOT RECHECKED.** Existing dated model metadata is not a live readiness result. The service owner/storage gate and sensitive authorization remain prerequisites; keep `RealDataImportAllowed` false.

Owner's exact corpus/oracle approval is complete. After protected service readback and exact-model qualification, the separate pending choices are whether to authorize one synthetic source proposal and whether to create its fresh one-use grant for the source ID returned by Workbench. The Gmail project, mailbox, and consent decisions are outside this card. No source grant or inference is implied here.
