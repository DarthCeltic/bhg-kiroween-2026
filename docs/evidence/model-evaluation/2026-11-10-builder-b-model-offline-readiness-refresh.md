# B model lane: offline readiness refresh

> **Status update (2026-11-12):** Owner has since approved the exact corpus SHA-256 `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6` and oracle SHA-256 `bcaed89d801bd7c97e32239e04f7a8f3b243524ab4593299cdffefd7485c8624`; do not re-ask that decision. This snapshot's “open/not adopted” status and rate-and-scope source are historical. The current candidate includes protected adoption options/complete/cancel and durable readback code, but the owner record and installed-storage path have not been verified here. Use the Northstar V2 card for the current source-grant values.

**Reviewed source target:** `1d2eee010cfb038e9696b17ae9667c74d6ff3d36`
**Review method:** read the retained synthetic evaluation artifact, re-hash the corpus and fixed source, inspect the installed tag's small manifest/config metadata, and trace the current import/grant/oracle-admission code. No weight layers were opened or hashed. No inference, GPU work, external model service, grant, oracle adoption, test, or build was run.
**Decision:** `qwen3.5:9b-q4_K_M` remains **NOT QUALIFIED**.

## Retained exploratory result

The 2026-11-01 resource-sampled artifact is one exploratory repetition of the 52-case candidate corpus under `controlled_cold_warm_v1`. It records 54 samples: 36 passed, 18 failed, and 0 runtime errors. There are 51 expected facts, of which 29 matched; the run also records 7 unexpected candidates and 2 value-marker mismatches. Twenty-five abstention samples passed; positive cases had 11 passing and 18 failing samples.

The first specific failure is the `rate-and-scope` case: the cold start, warm pair, and warm-suite sample each returned zero candidates, missing both expected facts each time. The retained record contains the normalized candidate list and counts but no raw model response, so it cannot distinguish generation failure from parser/normalizer rejection. No new inference was made to investigate it. The score is below the policy's 95% recall floor and has nonzero unexpected candidates and value-marker mismatches.

## Exact local metadata and synthetic source

- **Model identity:** Ollama tag `qwen3.5:9b-q4_K_M`, pinned nested manifest SHA-256 `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`.
- **Metadata inspected:** `OLLAMA_MODELS` currently points to `<ollama-models-dir>\models`. Its 1,252-byte tag wrapper hashes to `7dd7bb310c1f18ad132c7fd72e73d4f6cff2e916c596a818701d2a1269037c7f` and references a 1,088-byte manifest blob whose hash matches the pinned digest. The 177-byte config blob hashes to its declared digest `08f9698c1116d2ba3d2c1751f6e98919823e13bb28ff5eb7451c7bc9b40907c5`. The small manifest lists the model layers, but their files were not opened or hashed. This verifies the local manifest metadata identity only; upstream conversion provenance, weight integrity, runtime acceptance, and residency remain unverified.
- **Oracle corpus:** `internal/modelqual/testdata/cases.json` hashes to `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6` and contains 52 synthetic cases (27 positive, 25 abstention; 47 expected facts). The exact `rate-and-scope` source is 80 UTF-8 bytes with SHA-256 `73dbff131a1dc339af21fa63ddc0d8443d6e96448b8aff871ab4b28a3330852d`; its reference spans are `[33,50)` (`USD 150 per hour.`) and `[58,78)` (`accessibility review`). Those references remain unadopted oracle suggestions.
- **Oracle packet:** `V3-ORACLE-REVIEW-PACKET.md` names oracle SHA-256 `bcaed89d801bd7c97e32239e04f7a8f3b243524ab4593299cdffefd7485c8624`; its review state is open and not adopted.

## Current proposal and adoption boundary

Workbench's **Load fixed rate-and-scope source** uses the ordinary session source-import path, then shows the fresh source ID and digest. It creates no grant and performs no inference. The separate one-use proposal grant binds that fresh source ID/digest, exact model name/digest, purpose `propose_source_grounded_terms`, and destination `http://127.0.0.1:11434`; it expires after five minutes, permits one use, and is revocable. Any response remains an untrusted proposal requiring separate owner review/edit/accept. This source grant does not adopt the evaluation oracle.

The evaluation API defines a protected service-owned read/verify seam for an exact adoption receipt, and the Workbench keeps the evaluation run disabled without one. Repository search finds only that interface, its API consumer, and test fakes: no production adoption writer or receipt-recording route exists. Renderer/test fixtures cannot substitute for a protected owner record.

## Decisions and next gate

1. **Oracle gate:** Owner's exact packet approval is complete. The current candidate has a protected service-owned writer/readback path; the next step is to verify that path on the qualified installed owner/storage flow and read back a durable receipt bound to the same digests before evaluation can start.
2. **Single-source proposal decision:** separately, Owner may approve or decline one exploratory proposal for the freshly imported `rate-and-scope` source after reviewing its returned ID/digest and the pinned model digest. The five-minute one-use grant is not model qualification and does not authorize Gmail or provider writes.
3. **Qualification:** after adoption and protected owner/service prerequisites, the policy still requires three full-suite repetitions, three paired cold/warm samples, resource measurements, at least 95% recall, zero unexpected candidates, zero operation-sensitive marker mismatches, and zero runtime/residency errors. The retained 29/51 run fails those thresholds and must remain in the denominator.

Keep `RealDataImportAllowed=false`. No Gmail project, mailbox, OAuth, real source, or paid service is part of this model decision.
