# Owner decision: Northstar V2 local proposal

**Status: Owner approved the exact 52-case corpus/oracle packet; model qualification and this separate one-source grant remain pending. No grant or inference was created.** This card uses only the fabricated Northstar V2 amendment. No Gmail, mailbox, credentials, paid service, model download, prompt, test, or build was used.

## Installed candidate and qualification

- **Fresh model metadata preflight:** After protected owner sign-in qualifies, run the metadata-only **Check onboard models** scan and confirm the exact full digest above is still present. Stop if the tag is absent or differs; the dated inventory does not prove current runtime readiness.
- **Local runtime:** Ollama `0.40.13`.
- **Installed model:** `qwen3.5:9b-q4_K_M`, full digest `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`, size `6,550,825,550` bytes. The current metadata-only `ollama list`/`/api/tags` readback confirms this exact installed identity; no prompt or inference was sent.
- **Manifest-only confirmation:** On `T:`, the 1,088-byte nested Docker schema-v2 manifest hashes to the same full SHA-256 `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`; its config blob's 177 bytes match the declared `sha256:08f9698c1116d2ba3d2c1751f6e98919823e13bb28ff5eb7451c7bc9b40907c5` digest. The outer local wrapper hash differs. Weight layers were not opened or hashed. This confirms the installed manifest identity only; it does not verify upstream conversion provenance, runtime acceptance, or qualification.
- **Qualification:** `NOT_QUALIFIED`. The retained exploratory v3 run matched 29/51 expected facts and had seven unexpected candidates and two value-marker mismatches. Those historical failures are preserved; no new evaluation was run. Installed availability does not establish runtime behavior or model qualification.

## Exact Workbench source and citation

The current built-in source action is **Load Northstar V2 amendment · USD 360**. It imports the synthetic file `bhg-synthetic-contractor-amendment-v2.txt` through the session source-import path. The fresh source ID is created by that import and must be read from the current Workbench. Do not reuse the V1 source ID or substitute the separate `rate-and-scope` benchmark.

```text
[SYNTHETIC AMENDMENT] Northstar Demo Services changes the rate to USD 90 per hour for the same 4 hours, for a total of USD 360.
This agreement is fabricated for the BHG preview.
```

- UTF-8 source length: **178 bytes**, including the final LF
- Source SHA-256: `273b478b32a1cc71bec3a3741b5d48e8cf5fe98dd544ca0e08c9f99890de49b8`
- Exact rate passage: `USD 90 per hour` at `[66,81)`
- Exact total passage: `USD 360` at `[119,126)`

The one-use grant and proposal request bind to the full source ID and source SHA-256; the model request sends all 178 bytes. Saving either quote in Evidence makes the exact byte-validated passage visible in Models & access, but does not narrow the request to that passage.

## API and safety boundary

- `POST /api/v1/permissions/model-grants` and `POST /api/v1/models/proposals` are both registered as owner-verified routes.
- The grant request contains the current source ID, exact model name, and full model digest. The service re-reads the source SHA-256, scans the installed local model, and binds the grant to purpose `propose_source_grounded_terms` and destination `http://127.0.0.1:11434`.
- A grant lasts five minutes and is consumed once. The proposal route requires the active grant ID, rechecks the source/model/destination, consumes the grant before calling the local model, then re-reads the source after inference. Returned quotes remain untrusted proposals.
- Oracle adoption is separate from source consent. This frozen candidate includes owner-verified `GET /api/v1/models/evaluations/oracle-adoption` plus challenge options/complete/cancel routes. The complete handler binds the durable append to the exact packet and fresh owner-verification proof; evaluation admission reads that service-owned record and rejects renderer-only claims. The panel verifies and displays all 52 pinned cases before it enables the fresh challenge. This is source-level evidence only: this review did not sign in, invoke a challenge, read protected owner storage, or run tests, so it does not establish that a durable receipt is present or that the installed flow is qualified.
- This card creates no grant, and no active grant readback was performed. The V2 source ID is minted only when the source is freshly imported into a Workbench session. The owner checkbox and verified installed owner session are Owner's actions. No change to `RealDataImportAllowed` was made.

The exact request shapes from the current source are:

```http
POST /api/v1/permissions/model-grants
Content-Type: application/json

{
  "source_id": "<fresh Northstar V2 ID from this Workbench session>",
  "model_name": "qwen3.5:9b-q4_K_M",
  "model_digest": "56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90"
}
```

The browser does not choose the source digest, purpose, or destination. The owner-verified handler re-reads the source digest, checks the installed model, then binds the server grant to purpose `propose_source_grounded_terms` and loopback destination `http://127.0.0.1:11434`. Review the resulting grant via owner-verified `GET /api/v1/workbench` (`model_grants`) before a proposal request:

```http
POST /api/v1/models/proposals
Content-Type: application/json

{ "grant_id": "<exact active grant ID from service readback>" }
```

The proposal handler consumes that one-use grant before calling Ollama. Afterward it rechecks the full source bytes/ID/SHA, installed model digest, destination, and exact consumed/unrevoked/unexpired grant binding; it discards results on mismatch. The local adapter accepts only a quote that occurs exactly once in the source, derives its UTF-8 byte offsets, and attaches the service source ID/SHA and model identity; unsupported or ambiguous quotes are rejected. The Workbench filters candidates against the current source/model selection and displays each untrusted quote with filename, exact source ID, SHA-256, and byte span. This establishes the available citation chain in code; it does not prove that this candidate will return a proposal for the V2 amendment. Source review: `internal/experience/api/api_routes.go`, `internal/experience/api/handler.go` (`grantModel`, `proposeTerms`), `internal/authority/local_model_grants.go`, `internal/learning/ollama.go`, and `apps/commitments/src/Workbench.tsx`.

## Required order before any one-use grant

1. **Completed owner decision:** Owner approved corpus SHA-256 `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6` and oracle packet SHA-256 `bcaed89d801bd7c97e32239e04f7a8f3b243524ab4593299cdffefd7485c8624`. Do not request this same decision again. A protected, service-authenticated adoption receipt bound to those exact digests is still required for evaluation admission; conversational approval alone does not create that record or qualify the model.
2. Verify the candidate's protected adoption write/readback path through the qualified installed owner/storage flow, then run the required qualification protocol on an approved zero-fee host after the combined suite and capacity gate clear. The runtime verifier must read a durable qualification record bound to the exact model name and digest and report `qualified`. The current retained result is `NOT_QUALIFIED`; do not issue a grant while the verifier is absent, unavailable, or returns any other status. The candidate's source path has not been exercised through installed storage or owner sign-in in this review.
3. Only after the package, protected owner session, approved host, and exact-model qualification all pass may Owner decide whether to authorize this separate one-use proposal. Then open Workbench Evidence and choose **Load Northstar V2 amendment · USD 360**; read the fresh source ID and confirm the V2 digest above.
4. Select `USD 90 per hour` at bytes `[66,81)` and choose **Save exact passage**. Confirm Models & access shows that quote, the same source ID/SHA, and the model's full digest.
5. After the exact-model verifier reports `qualified`, Owner may give the distinct one-use consent for the displayed source ID/SHA, model name/digest, purpose, and loopback destination. Create the exact grant and wait for its service readback. Without `qualified` status, the UI and server must keep grant creation disabled.
6. Only after exact active grant readback may Owner choose **Use one-time grant for local proposal** once. If a candidate returns, compare its displayed source ID/SHA and byte span to the fresh V2 source; the cited quote must match exactly one source passage. An empty or rejected response is no supported proposal, not a successful extraction. Do not accept or reuse a candidate automatically.

## Remaining owner actions

1. **Protected owner/session:** complete installed protected-storage and owner-session qualification, then record/read back the already approved corpus/oracle decision through the exact service-owned challenge. This worktree did not perform or inspect that protected owner action.
2. **Approved evaluation host:** confirm a zero-fee host/runtime for the fixed loopback destination and enough capacity for the required 162-step qualification protocol. The retained evidence is from a Windows amd64 host with 12 CPUs, 32 GiB RAM, and RTX 3060 12 GiB VRAM; it is historical target evidence, not a guaranteed minimum or a present host approval.
3. **Separate one-source grant:** only after the service verifier reads `qualified` for the exact model name and digest, decide whether to allow one proposal using the fresh V2 source ID, source digest above, model digest above, purpose `propose_source_grounded_terms`, destination `http://127.0.0.1:11434`, five-minute expiry, and one-use limit. This sends the full 178-byte synthetic amendment, not only the selected quote. It does not accept the result or authorize any provider action.

## First blocker and next action

The pinned model's retained result is `NOT_QUALIFIED`. The frozen candidate includes the service-owned owner challenge and durable adoption writer/readback path, but this review did not run the protected challenge or verify owner-storage readback. Owner already approved the exact corpus/oracle, so do not re-ask that decision. Next qualify the installed protected owner store/session, record/read back that approval through the candidate, complete the fresh full evaluation after the combined suite and capacity gate, and require durable exact-model `qualified` readback. Grant creation and inference remain unavailable until then. The V2 source grant is a separate later decision.
