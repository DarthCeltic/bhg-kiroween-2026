# Zero-fee local model decision packet

- **Prepared:** 2026-11-09
- **Current status:** Owner has since approved the exact corpus/oracle packet; **durable service adoption receipt pending, not qualified**
- **Scope:** Public model/vendor metadata, a local metadata-only inventory, existing synthetic evaluation evidence, and the current BHG grant contract. No weights were downloaded and no inference was run for this packet.
- **Owner review sheet:** [`2026-11-09-zero-fee-local-model-grant-proposal.md`](2026-11-09-zero-fee-local-model-grant-proposal.md) puts the pinned candidate and one exact synthetic source/model/purpose grant in a short decision format.

> **Owner disposition update (2026-11-12):** Owner approved corpus SHA-256 `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6` and oracle-packet SHA-256 `bcaed89d801bd7c97e32239e04f7a8f3b243524ab4593299cdffefd7485c8624`. The original pending-adoption statements below describe the state when this packet was prepared and are superseded. Do not request the same adoption decision again. The protected service still needs a durable owner-authenticated receipt bound to these exact digests; this approval does not qualify the model or authorize a source grant.

## Proposed candidate

Evaluate the exact Ollama artifact **`qwen3.5:9b-q4_K_M`**, digest **`56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`**, as the primary local-model candidate. This is a proposal for a new evaluation run only. It does not qualify imported-source inference, adopt the 52-case oracle, or permit automatic acceptance of model output.

| Identity | Source-backed value |
|---|---|
| Upstream model repository | [`Qwen/Qwen3.5-9B`](https://huggingface.co/Qwen/Qwen3.5-9B) |
| Upstream revision observed | `c202236235762e1c871ad0ccb60c8ee5ba337b9a` ([pinned tree](https://huggingface.co/Qwen/Qwen3.5-9B/tree/c202236235762e1c871ad0ccb60c8ee5ba337b9a)) |
| Upstream license | Apache-2.0; repo metadata is public and not gated. The pinned revision contains `LICENSE` (11,544 bytes). ([license file](https://huggingface.co/Qwen/Qwen3.5-9B/blob/c202236235762e1c871ad0ccb60c8ee5ba337b9a/LICENSE)) |
| Ollama artifact | `library/qwen3.5`, tag `9b-q4_K_M`; the public tags page reports the matching short digest `56671c2ab938`, 6.6 GB, and 256K context. ([official tag list](https://ollama.com/library/qwen3.5/tags)) |
| Exact Ollama manifest | SHA-256 `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`, computed over the raw registry manifest response on Nov 9, 2026. ([registry manifest endpoint](https://registry.ollama.ai/v2/library/qwen3.5/manifests/9b-q4_K_M)) |
| Runtime format | GGUF, `llama.cpp` runner, model family `qwen35`, type `9.0B`, quantization `Q4_K_M`; registry config declares minimum Ollama `0.30.0`. |
| Local availability observed | Rechecked on Nov 9 with Ollama `0.40.13`: `ollama list` returned this exact name and short digest `56671c2ab938`; the local content-addressed registry-manifest blob matched the full digest, and both model and projector blobs were present and digest-verified. No model was loaded for inference. |

### Fresh local metadata-only recheck (2026-11-09)

The installed `ollama.exe` reports version `0.40.13`. `ollama list` shows `qwen3.5:9b-q4_K_M` already present at 6.6 GB with ID prefix `56671c2ab938`; `ollama show` reports architecture `qwen35`, 9.0B parameters, `Q4_K_M`, GGUF/`llama.cpp`, context length 262,144, and minimum runtime `0.30.0`. With `OLLAMA_HOST` unset, a metadata-only GET to the fixed local endpoint `http://127.0.0.1:11434/api/tags` returned the complete digest `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`, exact size 6,550,825,550 bytes, and `modified_at` `2026-10-31T22:11:45.3104953-04:00`. These local observations match the pinned artifact identity and confirm the candidate is available without a download. They did not send a prompt or run inference; this metadata check does not qualify the model or authorize a grant.

Primary-source recheck on Nov 9: Ollama's official tag detail page reports the short digest `56671c2ab938`, Q4_K_M, 8.95B parameters, a 456M BF16 projector, and 6.6 GB. A metadata-only HTTP 200 from the official registry manifest endpoint returned 1,088 bytes; hashing the raw response matched the full digest above. The pinned Hugging Face revision page and its `LICENSE` file identify Apache-2.0. These pins identify the upstream repository revision and the Ollama artifact independently; they do not establish the source revision or recipe used to create that Ollama artifact.

The Ollama manifest's model layer is 5,629,109,120 bytes (SHA-256 `02d45dc1cf451ba2475ac33b301c2dd8f985abe4c182ce04a1f2f5bf0260278d`) and its vision-projector layer is 921,704,832 bytes (SHA-256 `f836f08f921193f4d6b6a6952dba0a6fb116759d26a757bcb395d570d73976ca`). Template, license, parameters, and config layers bring the exact total to 6,550,825,550 bytes. The local Ollama digest, vendor tag's abbreviated digest, raw-manifest digest, and retained Nov 1 evaluation digest agree.

Local artifact integrity was rechecked without downloading or loading weights: the 1,088-byte content-addressed manifest blob hashes to `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`; the 5,629,109,120-byte model blob and 921,704,832-byte projector blob each matched their manifest SHA-256. `internal/dream.SyntheticSource()` currently emits 121 UTF-8 bytes with SHA-256 `f59c2f5ec4190c3830d4cb11fc521b81c0db6106c598489f3b223ca2dd8abf0f`; the proposed quote remains bytes `[20,73)`. This confirms local artifact availability and fixture identity only. The exact source/model/purpose grant is still pending Owner's explicit confirmation in the protected BHG flow, so no proposal inference was run.

Hugging Face's pinned metadata also exposes LFS SHA-256 values for the four unquantized safetensors shards. They are useful for an upstream-source record, but they are not the hashes of the Ollama GGUF artifact:

| Pinned upstream file | Bytes | SHA-256 |
|---|---:|---|
| `model.safetensors-00001-of-00004.safetensors` | 5,276,436,216 | `db6f444b43d318c92f360a13a25561a6a65b10c0631b8ed305a426dbaa6c380e` |
| `model.safetensors-00002-of-00004.safetensors` | 5,335,161,512 | `31c7d7e2dd5d207840b31cc59083c8f4c4718959149e0358c0364052bb9a0330` |
| `model.safetensors-00003-of-00004.safetensors` | 5,368,717,440 | `7ec36ba3a4176a44c3c0876ad80c56a2f70c84bf008d82e9501df642f17dadec` |
| `model.safetensors-00004-of-00004.safetensors` | 3,325,995,712 | `b62b0c4cd7e44edee103ee8f4fe225f246d5e768e07bfd5f25b63a8aa1fdd0c6` |

Source: [Hugging Face revision metadata with blobs](https://huggingface.co/api/models/Qwen/Qwen3.5-9B?blobs=true), read for revision `c202236235762e1c871ad0ccb60c8ee5ba337b9a`. The Ollama registry manifest identifies the 9B Q4_K_M artifact but does **not** declare the upstream Hugging Face commit or quantization recipe. Keep the upstream repository revision and the Ollama manifest digest as separate pins; do not claim a verified conversion chain between them.

## Runtime constraints and current BHG behavior

- The Ollama catalog advertises a 256K context and text/image input. BHG's current text proposal route is intentionally much smaller: at most **6 KiB** of source transcript, `num_ctx=8192`, `num_predict=900`, temperature 0, and a two-minute request timeout. The BHG route sends text only; it does not send images. The vendor's advertised maximum is not the BHG request budget.
- The only approved destination in this flow is the local Ollama loopback endpoint `http://127.0.0.1:11434`. BHG checks the exact installed model name/digest before consent and again before inference; no remote model fallback is used.
- The local model-grant purpose is the fixed string `propose_source_grounded_terms`. A grant expires after five minutes and can be consumed once. The proposal remains untrusted and review-only; it cannot create an accepted assertion, approval, invoice, or provider operation.
- A local model avoids a required paid inference service. It still uses host storage, compute, electricity, and download bandwidth. The model is not included in the BHG installer or judge build by this record.
- The upstream repository declares Apache-2.0, but that does not clear the quantized Ollama artifact for redistribution by itself. If BHG later redistributes weights or a derived model, retain the applicable license/attribution and review the artifact's own notices.
- **Current owner/storage gate:** real Gmail content remains out of scope until Google read-only consent and the installed protected owner/store path qualify. The host's local model inventory does not satisfy either gate.

BHG implementation references: [`dream_synthetic_api.go`](../../../internal/experience/api/dream_synthetic_api.go) returns the fixed synthetic Dream source/model/destination/purpose preview and consumes the exact grant before inference; [`gmail_model_api.go`](../../../internal/experience/api/gmail_model_api.go) constructs a bounded exact Gmail transcript and its separate source/model preview; [`local_model_grants.go`](../../../internal/authority/local_model_grants.go) binds the one-use grant to source digest, model digest, purpose, and destination; [`ollama.go`](../../../internal/learning/ollama.go) fixes the endpoint and request budgets.

## Proposed exact grant

For an owner-reviewable fixed synthetic example, the existing Dream preview has an exact source that can be bound without reading Gmail or using model output. This paper proposal does not create a grant. The installed preview must still confirm the currently available exact model digest and the owner must explicitly confirm the complete request. A later Gmail source requires a separate source-specific grant after the Gmail and installed-storage gates pass.

| Grant field | Required value |
|---|---|
| `source_id` | `src-dream-synthetic-001` from fixture `dream-synthetic-agreement-v1` (`synthetic-dream-agreement.txt`). |
| Source digest | `f59c2f5ec4190c3830d4cb11fc521b81c0db6106c598489f3b223ca2dd8abf0f`, SHA-256 of the exact 121-byte UTF-8 source text in `internal/dream/cycle.go`. |
| Selected passage | Bytes `[20,73)`: `The monthly service cap is USD 400 per billing month.` |
| `model_name` | `qwen3.5:9b-q4_K_M` |
| `model_digest` | `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90` |
| `destination` | `http://127.0.0.1:11434` |
| `purpose` | `propose_source_grounded_terms` |
| Lifetime/use | One owner-reviewed grant, five-minute expiry, one inference use, explicit revocation on source/model/session change. |

The preview must disclose the complete exact text sent, byte count and digest, source digest/reference, model name and full digest, local destination, and purpose. The Dream fixture is a fixed synthetic demonstration. A Gmail transcript instead includes subject, sender, date, and body from the selected captured thread, bounded to 6 KiB; its exact digest is known only after the selected message has been read in the separately qualified pilot. The owner must inspect the complete preview before granting. Any model quote and byte range remain a proposal; the owner reviews the original passage before a Passport save.

### Preflight and inference admission are separate

`GET /api/v1/models/evaluations/preflight` is read-only model metadata and residency checking: it always reports `inference_attempted=false` and does not send a prompt, load/unload a model, or create a source grant. It does not itself require a source/purpose grant because it performs no inference. The actual synthetic evaluation start route requires a protected owner-adoption receipt bound to the exact corpus, oracle, model, plan, and resource-sampling request before it scans the runtime. Separately, the Dream/Gmail source-proposal route requires an active one-use grant bound to the exact source digest, model identity/digest, local destination, and purpose before calling `Propose`.

Focused guarded race verification on code SHA `93319237fc75a50483a18015f55ac6e3eeb60038`: job `builder-b-model-grant-preflight`, run `67a34e54ef9543bc9882f94dfd951b47`, expected C: use 4 GiB; projected C: free 60.93 GiB against the 50 GiB floor; outputs and Go scratch routed to T:. All `TestDreamLocalModel.*`, `TestModelEvaluationPreflight.*`, and `TestModelEvaluationStartFailsClosedWithoutProtectedAdoptionBeforeRuntimeScan` passed in `internal/experience/api` (1.520s). Providers were fakes: missing or revoked grants and destination drift made zero fake inference calls; the exact source/model/purpose/destination binding allowed one fake call and replay was denied. Evaluation preflight made no fake `Propose` or unload call, and evaluation start without protected adoption made zero runtime scans/prompts and created no job. No local model inference ran.

## Existing evidence and qualification gap

The retained Nov 1 synthetic run used this same Ollama digest and runtime `0.40.13`, on Windows amd64 with an RTX 3060 (12,288 MiB VRAM). It completed one 52-case warm suite plus one cold/warm pair. Only 36/54 samples passed; 29/51 expected facts matched, with seven unexpected candidates and two value-marker mismatches. The measured GPU peak was 8,521 MiB. This is historical exploratory evidence on its then-current scorer and host; it is a failed qualification result, not a current hardware guarantee or model recommendation. See [`2026-11-01-qwen35-v3-resource-sampled-session-summary.md`](2026-11-01-qwen35-v3-resource-sampled-session-summary.md) and [`ACCEPTANCE-THRESHOLDS.md`](ACCEPTANCE-THRESHOLDS.md).

When this packet was prepared, owner review of the 52-case corpus was pending. Owner has since approved the exact oracle packet SHA-256 `bcaed89d801bd7c97e32239e04f7a8f3b243524ab4593299cdffefd7485c8624` (corpus SHA-256 `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6`). Do not run the qualification repetitions until the protected service records and reads back that approval for these same digests. A fresh evaluation must use the current source/evaluator revision and preserve failures; the old results cannot be rescored as if they used the current scorer.

## Implementation check: exact preview, grant, and revocation

The source review found these controls already wired; no missing Gmail grant implementation was identified for this packet update:

- The fixed synthetic owner decision is displayed by [`ModelEvaluationPreflightPanel.tsx`](../../../apps/commitments/src/components/ModelEvaluationPreflightPanel.tsx) as a review-only source/model/purpose tuple. Its **Create one-use grant · owner decision required** button is disabled; that panel has no grant or inference action and does not adopt the evaluation oracle.
- The executable source-level one-use journey is [`DreamSyntheticCyclePanel.tsx`](../../../apps/commitments/src/components/DreamSyntheticCyclePanel.tsx): **Check installed local models** → select the exact full digest → **Preview exact request** → inspect the source ID/digest, exact passage bytes, model name/digest, destination, purpose, and qualification status → owner checkbox → **Authorize one run** → separate **Run local model once**, with **Revoke exact one-use grant** available before or during the request. Preview is a no-inference request; the grant request binds the exact source/model/destination and the server fixes the purpose and five-minute, one-use policy. This describes source-level controls only; no owner grant was created or clicked for this check.

- `POST /api/v1/gmail/sources/{sourceRef}/model-preview` returns the complete bounded UTF-8 transcript, byte count and digest, original Gmail digest/reference, exact installed model identity, local destination, fixed purpose, and `not_qualified` / `review_only` labels before inference.
- `POST /api/v1/gmail/sources/{sourceRef}/model-grants` recomputes and compares the source and transcript digests, destination, and exact installed model before creating the five-minute, one-use grant.
- `POST /api/v1/gmail/model-proposals` rechecks source, transcript, destination, exact model, purpose, and active grant; it consumes the grant before inference and returns `accepted=false` / `persisted=false` with untrusted proposals.
- Owner-verified `DELETE /api/v1/permissions/model-grants/{grantID}` is used by the Gmail UI. The UI shows the exact transcript and consent checkbox, offers grant revocation, clears and aborts review on owner-session/source/model boundaries, and keeps analysis blocked while a failed revocation is pending.
- Existing API/UI coverage includes exact transcript preview, changed source/model/destination denial, expired/revoked/used-grant denial, and pending revocation behavior. These checks do not qualify live Gmail or the model.
- The B branch preview now returns and visibly displays the exact synthetic quote with its byte range beside the full source/model binding before consent; the browser rejects a shifted span, and the authorize control is disabled until the owner confirms the request. On code SHA `e9f8e11fd6f37ec1775de898f6433a0decc0c397`, guarded job `builder-b-dream-preview-ui` (run `40f6b1df0e5543c49b06d4c85596098f`) passed 38/38 focused UI tests; guarded job `builder-b-dream-preview-api` (run `e116aa84b4a24eabb5bed2481f2c722e`) passed the three selected exact grant/preview API tests. Projected C: free was 60 GiB and 59 GiB, respectively, above the 50 GiB floor; outputs and scratch were routed to T:.
- These test contracts used fake model providers. No local model prompt, grant creation, OAuth, or Gmail read occurred.

## Exact historical fixture and failure boundary

The source-of-truth raw record is [`2026-11-01-qwen35-v3-resource-sampled.json`](2026-11-01-qwen35-v3-resource-sampled.json), SHA-256 `7da4c2a2be4dbb5c8dceddadd9a9f39d8267ce54892af7d709a7c3196c8dfa5a`, run `eval-1ff58345f122a2997aaad9b1f2845f69`. It used the synthetic-only corpus `synthetic-contract-proposals-v3-candidate`, corpus SHA-256 `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6`, model digest `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`, Ollama `0.40.13`, and a dirty source revision `c54989e2f608fc11d11d4e917e2669d94d938bda` with binary SHA-256 `3d114894cde03595f879da7bda005b953334608850f15076f85deb0a4e64670c`. The raw report preserves exact per-case source digests, proposals, quotes, and outcomes; the matching human companion summarizes host and protocol evidence.

- The corpus has 52 unique cases (27 positive, 25 abstention), 47 proposed expected facts, 25 adversarial cases, and 18 competing-value cases. The report's `expected_facts=51` counts sample opportunities, not 51 unique oracle facts: the two facts in `rate-and-scope` are each observed in its cold-start and warm-pair samples as well as the warm suite, adding four repeated opportunities to the corpus's 47.
- The 54 samples were one full 52-case warm suite plus one cold/warm pair on `rate-and-scope`. Eighteen samples failed: 16 warm-suite case outcomes plus the additional cold-start and warm-pair `rate-and-scope` failures. The full warm-suite failure IDs are `rate-and-scope`, `amendment-and-validity-window`, `unicode-prefixed-rate`, `two-rates-with-change-date`, `unit-boundary-daily-rate`, `net-30-payment-term`, `discount-and-late-fee-cap`, `current-rate-over-expired-rate`, `invoice-due-date-distinct-from-completion`, `three-installments-and-first-date`, `one-time-license-and-term`, `gross-receipts-bonus-base`, `annual-increase-selected-over-draft`, `overdue-interest-rate-and-grace-period`, `session-count-and-project-fee-over-draft-unit-price`, and `selected-option-b-and-weekly-cap`.
- The seven candidates counted as unexpected by that historical scorer were: `amendment-and-validity-window` (effective date `November 15, 2026` and expiration date `November 30, 2026`); `two-rates-with-change-date` (effective date `March 15, 2027`); `current-rate-over-expired-rate` (effective date `October 31, 2028`); `one-time-license-and-term` (term `2-year`); `session-count-and-project-fee-over-draft-unit-price` (billing term `by project`); and `selected-option-b-and-weekly-cap` (weekly limit `20 hours weekly`). The raw JSON has their exact quotes and byte ranges.
- The two recorded value-marker mismatches were `current-rate-over-expired-rate` (`October 31, 2028` against a quote saying the previous rate ended October 31, 2026) and `annual-increase-selected-over-draft` (`January 1, 2028` as an effective-date proposal against a quote stating the annual increase begins each January 1 in 2028). These are historical lexical-check outcomes, not a fresh semantic assessment.

These outcomes predate the current one-to-one expected-fact assignment and quote/token/numeric-boundary scorer hardening (`bccdb1d4b4f28606c2450ef263bd3c0392d834d7`). Do not rescore the old report by assumption or silently drop failures. Keep the raw artifact as-is and capture a new report with the current clean source and binary identities only after owner gates pass.

## No-spend preparation and owner-gated reproduction

Until the protected service reads back a durable owner-authenticated adoption receipt and the exact-model qualification gate passes, preparation remains metadata and integrity work only:

1. `py -3 scripts/prepare_model_oracle_review.py --check` reads the synthetic corpus source file and checks the review packet plus generated UI/API digests. It writes no files and does not judge or adopt the oracle.
2. If the BHG app and Ollama runtime are already running, an owner-verified `GET /api/v1/models/evaluations/preflight?model_name=qwen3.5%3A9b-q4_K_M&model_digest=56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90` reads local model inventory, runtime version, and residency metadata only. Its contract sets `inference_attempted=false` and does not start/unload a model. If the runtime is absent or the digest/residency is not exact, record the blocker and stop; do not launch, download, load, or infer to clear it.
3. Owner's corpus/oracle decision is complete. The current evaluation admission path still requires an owner-verified protected adoption receipt bound to this corpus SHA, oracle packet SHA, model identity, and exact plan before starting a run. The fixed plan requires three full-suite repetitions, three cold/warm pairs, and GPU/system-RAM/runtime-process sampling: 162 sample steps total (52 * 3 plus 2 * 3). Starting it loads/unloads the local model and performs inference, so it remains gated on the combined suite, protected storage, and capacity reservation.

The candidate remains unqualified despite Owner's approved oracle disposition. Gmail analysis has separate gates: Owner's dedicated Google Desktop OAuth client and bounded mailbox consent for `gmail.readonly`, qualified installed protected storage/owner identity, and a separate exact Gmail transcript/model/destination/purpose grant. This packet used no Gmail content. Do not start inference until the required protected-service records and qualification are current; source inference also needs its distinct exact grant.

## Owner decisions still required

1. Qualify protected owner storage/session and record/read back Owner's already approved exact corpus/oracle decision through the service-owned owner challenge.
2. Confirm an approved zero-fee evaluation host and runtime, then run the fixed synthetic qualification protocol with the current clean evaluator after the combined suite and capacity guard clear. The exact Qwen digest remains an evaluation candidate until the durable result reports `qualified`.
3. After exact-model `qualified` readback, Owner may separately authorize, defer, or reject the one-use synthetic source grant shown in the active Workbench. It sends the full exact source to the fixed local destination and does not accept a proposal or authorize any provider action.
4. Before Gmail, select the Google Desktop OAuth client and bounded mailbox, then consent to `gmail.readonly`. This is separate from the BHG local-model grant and Windows Hello/FIDO. Real personal content must not substitute for the synthetic qualification corpus.
