# Owner review: zero-fee local model and one-use synthetic grant

**Decision status: pending Owner.** This paper proposal creates no grant and authorizes no inference. No weights were downloaded; no real model prompt, paid service, Gmail access, or credential was used.

## Proposed model candidate

Evaluate `qwen3.5:9b-q4_K_M` from the local Ollama runtime, pinned to full registry manifest SHA-256 `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`. On Nov 9, 2026, an HTTP 200 metadata request to the official Ollama registry returned 1,088 manifest bytes whose SHA-256 matched that full digest. Ollama's official tag page currently shows short digest `56671c2ab938`, 6.6 GB, Q4_K_M, 8.95B parameters, a 456M BF16 vision projector, 256K advertised context, and text/image capability.

The separately pinned upstream repository is [`Qwen/Qwen3.5-9B`](https://huggingface.co/Qwen/Qwen3.5-9B) at revision `c202236235762e1c871ad0ccb60c8ee5ba337b9a`. That revision and the Ollama artifact both declare Apache-2.0. The Ollama manifest does not identify the upstream revision or quantization procedure, so this packet does not claim a verified conversion chain. See the [Ollama model tag](https://ollama.com/library/qwen3.5%3A9b-q4_K_M), [Ollama tag list](https://ollama.com/library/qwen3.5/tags), and the [pinned upstream revision and license](https://huggingface.co/Qwen/Qwen3.5-9B/tree/c202236235762e1c871ad0ccb60c8ee5ba337b9a).

This avoids an inference API fee because inference would be local. It still uses host disk, compute, electricity, and bandwidth. The 6.6 GB tag size and 256K advertised context do not describe BHG's request budget: BHG sends only text, at most 6 KiB, with `num_ctx=8192` and `num_predict=900`. The prior measured GPU peak of 8,521 MiB is historical evidence from the Nov 1 run, not a current hardware guarantee.

### Fresh local metadata check (2026-11-09)

Ollama `0.40.13` is installed, and local `ollama list` reports this exact tag present at 6.6 GB with digest prefix `56671c2ab938`. With `OLLAMA_HOST` unset, a metadata-only GET to `http://127.0.0.1:11434/api/tags` returned full digest `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`, size 6,550,825,550 bytes, and `modified_at` `2026-10-31T22:11:45.3104953-04:00`; `ollama show` independently reported `qwen35`, 9.0B, GGUF/`llama.cpp`, `Q4_K_M`, context 262,144, and minimum runtime `0.30.0`. This matches the pinned manifest and means the candidate is already installed; no download is needed. No prompt or inference was sent. Full local inventory evidence and limitations are in the [decision packet](2026-11-09-zero-fee-local-model-decision-packet.md).

## Exact proposed source/model/purpose grant

If Owner approves this exact local proposal experiment, the app should show and bind the following fixed synthetic request before offering one-use consent:

| Grant field | Exact proposed value |
|---|---|
| Fixture | `dream-synthetic-agreement-v1` |
| `source_id` | `src-dream-synthetic-001` |
| Source file | `synthetic-dream-agreement.txt` |
| Source bytes | 121 UTF-8 bytes; SHA-256 `f59c2f5ec4190c3830d4cb11fc521b81c0db6106c598489f3b223ca2dd8abf0f` |
| Exact cited sample span | Bytes `[20,73)`: `The monthly service cap is USD 400 per billing month.` |
| `model_name` | `qwen3.5:9b-q4_K_M` |
| `model_digest` | `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90` |
| `destination` | `http://127.0.0.1:11434` |
| `purpose` | `propose_source_grounded_terms` |
| Lifetime and use | Five minutes, one inference use, then consumed; revocation or expiry blocks use. |

The complete fixed input is:

```text
SYNTHETIC AGREEMENT
The monthly service cap is USD 400 per billing month.
This training fixture is not a real agreement.
```

The source/model preview shows this exact text, both identities and digests, the loopback destination, purpose, and `not_qualified` / `review_only` status. The owner must explicitly confirm the exact preview to create a grant. The proposal endpoint then rechecks source, model, purpose, and destination and consumes the grant before invoking the model. A changed or missing binding, expiry, revocation, or replay blocks the call.

## Protected-app request prepared for Owner

The mounted UI's preview action uses the following request to `POST /api/v1/dream/synthetic/model-preview`; this request reads and displays the exact tuple and does not grant access or run inference:

```json
{
  "model_name": "qwen3.5:9b-q4_K_M",
  "model_digest": "56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90"
}
```

After Owner reviews the returned source text, source ID and digest, model name and digest, loopback destination, fixed purpose, and `not_qualified` / `review_only` labels, his explicit confirmation in the protected app would submit this exact body to `POST /api/v1/dream/synthetic/model-grants`:

```json
{
  "source_sha256": "f59c2f5ec4190c3830d4cb11fc521b81c0db6106c598489f3b223ca2dd8abf0f",
  "model_name": "qwen3.5:9b-q4_K_M",
  "model_digest": "56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90",
  "destination_url": "http://127.0.0.1:11434",
  "confirm_exact_request": true
}
```

The server fixes the purpose to `propose_source_grounded_terms` and the grant lifetime to five minutes with one inference use. The grant route is behind the app's sensitive-owner authorization. This packet records request preparation only: neither endpoint was called, no grant ID exists, and no inference was run. Owner must approve the displayed exact tuple in the protected app before either grant creation or proposal execution.

### Owner click path and revocation consequence

The current source-level click path is implemented in [`DreamSyntheticCyclePanel.tsx`](../../../apps/commitments/src/components/DreamSyntheticCyclePanel.tsx): **Check installed local models**, select `qwen3.5:9b-q4_K_M` by its full digest, **Preview exact request**, inspect the full 121-byte synthetic source, quoted bytes `[20,73)`, both digests, loopback destination, purpose, and qualification status, then check the exact-request consent and click **Authorize one run**. BHG validates the returned grant receipt before enabling the separate **Run local model once** action; **Revoke exact one-use grant** is available before or during the request. The owner must start that one use before the five-minute expiry. A failed or uncertain response clears the local grant handle and does not permit blind retry with the same consent.

[`ModelEvaluationPreflightPanel.tsx`](../../../apps/commitments/src/components/ModelEvaluationPreflightPanel.tsx) separately shows this same synthetic tuple as an owner decision card, but its create button is disabled and it has no grant or inference handler. It does not adopt the 52-case oracle. These are source-level code paths; no grant was clicked or created and no interactive owner session was performed for this metadata check.

The owner can click **Revoke exact one-use grant** before or during the run. The owner-verified `DELETE /api/v1/permissions/model-grants/{grantID}` revokes that exact grant; a revoked unconsumed grant and any expired grant cannot be used, and the UI clears the source preview and discards any late response. A local inference request already dispatched may continue computing. BHG rechecks revocation before result retention: if revocation wins, no proposal is retained; if proposal retention commits first, revocation does not retroactively delete that process-session proposal, so the UI requires a read-only refresh to show its exact state. Any retained proposal remains untrusted and needs a separate explicit owner review.

This grants at most one local request against this fixture. Any result remains an untrusted proposal for owner review; it cannot become a trusted assertion, approval, invoice, payment, or provider operation. This grant does not apply to the 52-case evaluation corpus or to Gmail. A Gmail source requires a distinct grant bound to its exact captured transcript, model, destination, and purpose after Owner's separate client/mailbox consent and the installed protected-storage gates.

## Evaluation gate is separate from proposal consent

The code has two different preflights:

1. `GET /api/v1/models/evaluations/preflight` reads installed model inventory, runtime version, and residency metadata. It sets `inference_attempted=false`; it does not require or create a source grant, send a prompt, or unload/load a model.
2. A synthetic corpus evaluation is admitted through `POST /api/v1/models/evaluations` only with a protected owner-adoption receipt bound to the exact corpus digest, oracle digest, full plan, and resource sampling requirements. A missing or invalid receipt returns a conflict before the runtime scan. This evaluation-adoption gate is distinct from the per-source proposal grant above.

The focused guarded race check on code candidate `93319237fc75a50483a18015f55ac6e3eeb60038` used job `builder-b-model-grant-preflight`, run `67a34e54ef9543bc9882f94dfd951b47`, and a 4 GiB expected C: peak. The guard projected 60.93 GiB free on C: against the 50 GiB floor; outputs and Go scratch were routed to T:. Targeted tests passed for `internal/experience/api` (1.520s): all `TestDreamLocalModel.*`, all `TestModelEvaluationPreflight.*`, and `TestModelEvaluationStartFailsClosedWithoutProtectedAdoptionBeforeRuntimeScan`.

These tests use fake local-model providers. They verify that missing or revoked grants and destination drift make zero fake `Propose` calls; the synthetic test grant matches the exact fixture source digest, model identity/digest, destination, and purpose; that grant permits one fake call; and replay makes no second call. Evaluation preflight makes no `Propose` or unload call, and evaluation start without protected oracle adoption makes zero runtime scans/prompts and creates no job. **No local-model inference ran in this verification.**

## Owner's decisions

- [ ] Approve or reject this exact digest as the next **synthetic evaluation candidate**. Approval would not mean the model is qualified.
- [ ] Separately adopt or revise the 52-case v3 synthetic corpus/oracle packet before any qualification run. The historical result remains 36/54 samples, 29/51 expected facts matched, seven unexpected proposals, and two marker mismatches; do not replace these failures with an unrun projection.
- [ ] Approve or reject one source-bound grant for the exact synthetic fixture/model/purpose tuple above. No grant has been created by this proposal.
- [ ] Keep Gmail consent separate: choose the dedicated Google project/mailbox and public Desktop Client ID only after the installed owner/storage, restart, and deletion gates are qualified.

For the full source/evaluation packet, including raw historical outcomes, acceptance thresholds, and detailed pinning limits, see [`2026-11-09-zero-fee-local-model-decision-packet.md`](2026-11-09-zero-fee-local-model-decision-packet.md).
