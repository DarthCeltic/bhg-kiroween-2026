# Owner decision card: one synthetic local-model proposal

**Status: pending Owner.** This card creates no grant and authorizes no inference. It is limited to one synthetic source proposal. No Gmail, mailbox, OAuth, private data, paid API, model download, or model call was used to prepare it.

> **Oracle status update (2026-11-12):** Owner has approved the exact 52-case corpus/oracle packet; do not request that decision again. Its protected-service receipt/readback and model qualification remain separate gates. This card's Northstar V1 source example is historical; use the current Northstar V2 card for source-grant values.

## Candidate and readiness

- **Model:** Ollama `qwen3.5:9b-q4_K_M`
- **Pinned manifest SHA-256:** `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`
- **Local metadata readback, 2026-11-10:** Ollama `0.40.13`; `ollama list` reports the tag present with digest prefix `56671c2ab938`; `GET http://127.0.0.1:11434/api/tags` reports the full pinned digest, size `6,550,825,550` bytes, modified `2026-10-31T22:11:45.3104953-04:00`. `GET /api/version` reports `0.40.13`.
- **Metadata-file verification, 2026-11-10:** the installed tag wrapper is 1,252 bytes and hashes to `7dd7bb310c1f18ad132c7fd72e73d4f6cff2e916c596a818701d2a1269037c7f` (the wrapper hash is not the model digest). Its 1,088-byte nested Docker schema-v2 manifest hashes to the pinned `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`; the 177-byte config blob matches its declared digest `08f9698c1116d2ba3d2c1751f6e98919823e13bb28ff5eb7451c7bc9b40907c5`. Weight-layer sizes and digests were read from manifest metadata; no weight-layer file was opened or hashed. This establishes the installed manifest identity only, not upstream conversion provenance, runtime acceptance of `think:false`, inference readiness, or qualification.
- These were metadata-only checks. They did not load the model or send a prompt. A locally installed tag proves availability, not qualification or inference readiness.
- **Qualification:** `NOT_QUALIFIED`. The retained exploratory v3 run remains 29/51 expected facts matched, seven unexpected candidates, two value-marker mismatches, and zero runtime errors. Keep those historical failures unchanged; they predate the current scorer hardening.
- Upstream repo/revision and license, plus the unverified relationship between the upstream source and Ollama quantization, are recorded in the [pinned model decision packet](2026-11-09-zero-fee-local-model-decision-packet.md). Local inference avoids a hosted inference fee, but still uses host compute, disk, electricity, and bandwidth.

## Exact synthetic source loaded by the current Workbench

The current built-in Workbench action is **Load Northstar V1 · USD 400**. It imports the Northstar synthetic agreement below through the session source-import route. The source ID is generated for that import and must be read from the current UI; do not reuse any historical reference ID.

```text
[SYNTHETIC] Northstar Demo Services approved 4 hours at USD 100 per hour, for a total of USD 400.
This agreement is fabricated for the BHG preview.
```

- UTF-8 source length: **148 bytes**, including the final LF
- Source SHA-256: `0f9b9faf28e4766769629e89a06faa6193f2a55556cfc250da26455a6c98c01a`
- Selected passage for this card: `USD 100 per hour` at UTF-8 byte span `[56,72)`

Save that exact passage from the loaded source in Evidence before consenting. The live grant card must show the fresh source ID, this SHA-256, and the saved quote/byte span. The grant remains bound to the full source ID and digest, and proposal analysis sends the full exact source text above; saving a passage does not narrow the request to only those bytes. Stop if the loaded source digest or visible quote differs. The former `rate-and-scope` source details below are a separate evaluation benchmark and are not this Workbench input.

## Separate benchmark context — not this one-source grant

The `rate-and-scope` case in [`internal/modelqual/testdata/cases.json`](../../../internal/modelqual/testdata/cases.json) is a different 80-byte synthetic addendum. The current Workbench's Northstar V1 button does not load it, and its digest must not be used for a Northstar grant.

```text
Synthetic service addendum
Rate: USD 150 per hour.
Scope: accessibility review.
```

- UTF-8 source length: **80 bytes**
- Source SHA-256: `73dbff131a1dc339af21fa63ddc0d8443d6e96448b8aff871ab4b28a3330852d`

The current `cases.json` bytes hash to corpus SHA-256 `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6`. It contains 52 synthetic cases and 47 expected facts (27 positive and 25 abstention cases). The separately generated oracle-packet digest is `bcaed89d801bd7c97e32239e04f7a8f3b243524ab4593299cdffefd7485c8624`. Owner has not adopted either digest. The two benchmark facts below are expected-review targets, not a promise that the model will return them:

| Reference fact | Expected value | Exact quote | UTF-8 byte span |
| --- | --- | --- | --- |
| Hourly rate | `USD 150 per hour` | `USD 150 per hour.` | `[33,50)` |
| Scope | `accessibility review` | `accessibility review` | `[58,78)` |

Historically, this benchmark case returned no candidates in the retained cold-start, warm-pair, and warm-suite samples. A zero-candidate or error result must not be treated as acceptance. This separate benchmark evaluation is still blocked on Owner's corpus/oracle decision and a qualified service-owned adoption path.

## Proposed one-use grant

| Field | Exact request |
| --- | --- |
| Source ID | Fresh ID returned by the current Workbench import of Northstar V1; review it in the source preview |
| Source SHA-256 | `0f9b9faf28e4766769629e89a06faa6193f2a55556cfc250da26455a6c98c01a` |
| Model name | `qwen3.5:9b-q4_K_M` |
| Model digest | `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90` |
| Purpose | `propose_source_grounded_terms` |
| Destination | `http://127.0.0.1:11434` |
| Expiry and use | Expires five minutes after owner consent; one inference use, then consumed. Expiry, revocation, or any source/model/purpose/destination mismatch blocks use. An uncertain response requires exact grant readback; no blind retry. |

BHG's text route caps input at 6 KiB, sets `num_ctx=8192` and `num_predict=900`, and times out after two minutes. The Northstar V1 source is 148 bytes. The only allowed recipient for this request is the loopback Ollama service. Any result stays untrusted and requires a separate owner review; it cannot create an assertion, approval, invoice, payment, or provider action by itself.

## One-source run sequence after owner gates — not run

This is one exploratory, zero-hosted-fee local inference request; local compute, disk, electricity, and runtime risks still apply. The sequence below is source-verified, not a rendered or installed acceptance result. Do not proceed until the installed sensitive-owner boundary is qualified and the exact grant route is available. Keep `RealDataImportAllowed=false` for this synthetic-only run; that flag is not a substitute for owner qualification and must not be flipped as a shortcut. Gmail and personal-data import remain separate.

1. Owner approves the exact signed package and completes the physical Windows Hello/FIDO owner step after engineering qualifies protected storage, same-user denial, and restart recovery. Sign into that exact build with the dedicated synthetic profile.
2. In Workbench Evidence, choose **Load Northstar V1 · USD 400**. Read the returned fresh source ID and confirm SHA-256 `0f9b9faf28e4766769629e89a06faa6193f2a55556cfc250da26455a6c98c01a`. Confirm the source is the 148-byte Northstar V1 text above; the action creates no model grant, makes no model call, and does not link to PayPal.
3. Inspect that loaded source. Select `USD 100 per hour` at bytes `[56,72)` and choose **Save exact passage**. In Models & access, confirm the one-use card shows this quote with the same fresh source ID and SHA-256. The upcoming grant is bound to the whole 148-byte source, not just the selected quote. The unrelated `rate-and-scope` benchmark remains unadopted and is not substituted.
4. In Models & access, choose **Check onboard models** and verify the selected model name and full digest above. This metadata check sends no prompt. Stop if the digest differs or the candidate is absent; do not download weights.
5. Review the exact source ID/SHA and saved quote/byte span, model name/SHA, purpose `propose_source_grounded_terms`, destination `http://127.0.0.1:11434`, five-minute expiry, one-use limit, and untrusted-result notice. Owner separately approves this exact Northstar V1 grant; choose **Create exact one-use grant** and wait for the service grant readback.
6. Only after the active grant readback, Owner explicitly chooses **Use one-time grant for local proposal**. That sends the full exact 148-byte source text to the already-installed loopback Ollama model once. No hosted model or paid inference API is called. The visible `USD 100 per hour` citation is a review reference; it does not predict model output. A zero-candidate or typed error result is possible.
7. Review any returned untrusted quote, source SHA, and byte span. **Review/edit as owner draft** opens an editable form; only the separate **Accept and record** action saves an owner assertion. No model response automatically becomes trusted, and no invoice or provider action follows.
8. Read back the grant state as consumed. If the response or status is ambiguous, choose **Refresh exact grant status** and do not retry or create another grant until the readback resolves it. Any second inference requires a new explicit one-use owner decision. The grant-readback lock fix (`06470bc6`, integrated in the current source line) has not been verified in a rebuilt package; confirm it in the exact candidate before relying on that UI lock.

This one-source proposal is separate from model qualification. Before any 52-case evaluation, Owner must independently adopt or revise the exact corpus and oracle digests above, and engineering must provide a qualified service-owned adoption write/readback path. The current verifier path fails closed when that record is absent. One-source consent does not adopt the oracle, qualify the model, or authorize Gmail.

## Owner's separate decisions

- [ ] Approve or reject the exact loaded Northstar V1 source `0f9b9faf28e4766769629e89a06faa6193f2a55556cfc250da26455a6c98c01a` with the saved quote `USD 100 per hour` at `[56,72)`. The live source ID must be read from the current Workbench session; this card does not invent or reuse one.
- [ ] Approve or reject this exact installed model digest for one synthetic source proposal. Approval does not qualify the model.
- [ ] Approve or reject one fresh five-minute grant for the exact source ID shown at preview, Northstar V1 source digest, saved quote, model digest, purpose, and destination above. No grant has been created.
- The 52-case corpus/oracle decision is complete: Owner approved the exact packet. Evaluation still needs the service-authenticated durable receipt; this one-source grant remains a separate, later owner decision.
- [ ] Do not proceed until the protected installed owner/storage gate makes the exact grant action available. Keep `RealDataImportAllowed` unchanged. The current Gmail owner checklist separately records that protected storage, owner verification, and same-user isolation must qualify before any real mailbox pilot.

The [52-case oracle review packet](V3-ORACLE-REVIEW-PACKET.md) and [one-use local model grant proposal](2026-11-09-zero-fee-local-model-grant-proposal.md) describe separate decisions and fixtures. This card is the Northstar V1 request; it does not authorize the distinct `rate-and-scope` benchmark, the Dream fixture, or Gmail. The [Gmail pilot readiness checklist](../connectors/2026-11-09-gmail-pilot-readiness-checklist.md) remains separate and no mailbox or OAuth flow was accessed.
