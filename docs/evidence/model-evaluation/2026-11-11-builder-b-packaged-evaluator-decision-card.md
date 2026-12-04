# Owner decision card: packaged local-model evaluator

**Source review target:** frozen integration candidate `bb9194207b4f80276e3665602ac18a0055aa79c5`
**State:** evaluator routes are wired in the packaged-service code; no package/runtime acceptance or model qualification is claimed. No Ollama process, model prompt, inference, owner record, or grant was created for this review.

## What the packaged service can reach

The package UI sends verified `/api/` requests through the broker pipe. The service mux forwards `/api/` to the same API handler used by the Workbench. That handler constructs a `modelqual.JobManager` from the runtime's `learning.NewOllama()` provider, so the evaluation and model-inventory routes are present in the packaged-service path. The provider pins its client to `http://127.0.0.1:11434`; it does not start Ollama. The evaluator admission requires the exact model pin and a current service-owned adoption receipt for the exact corpus/oracle before it starts model work.

The MSIX and the separate restricted `BHGProtectedState` LocalService installation do not bundle or launch Ollama or model weights. The service's model API can therefore be reached through the package, but a fresh metadata preflight can still fail when no local Ollama process is listening. Static wiring is not an installed-service connectivity test.

Source trace on the reviewed target: `cmd/bhg/runtime.go` creates the provider and evaluation-capable API; `cmd/bhg/service_windows.go` registers `/api/` against `runtime.api`; `cmd/bhg/packaged_ui_broker_windows.go` forwards verified WebView `/api/` requests; `internal/learning/ollama.go` fixes the loopback address; `internal/experience/api/handler.go` and `model_evaluation_admission.go` gate evaluation on exact pinned identity and verified adoption.

## Candidate and retained evidence

- **Candidate:** `qwen3.5:9b-q4_K_M`, manifest SHA-256 `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`, Ollama catalog size `6,550,825,550` bytes. The retained metadata-only check recorded Ollama `0.40.13`; the nested manifest digest matched the pin, and its config blob matched its declared digest. Weight layers were not opened or hashed by that check. Refresh model inventory and runtime version through the installed package before any run.
- **Qualification:** `NOT_QUALIFIED`. Historical exploratory run `eval-1ff58345f122a2997aaad9b1f2845f69` used one 52-case warm suite plus one cold/warm pair (54 samples), on an earlier dirty source revision and prior scorer. It matched 29/51 expected-fact sample opportunities, emitted seven unexpected candidates, recorded two value-marker mismatches, and passed 36/54 samples. These counts are retained failures, not current-scorer results or a qualification pass.
- **Corpus:** synthetic `synthetic-contract-proposals-v3-candidate`, 52 cases; SHA-256 `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6`.
- **Oracle packet:** SHA-256 `bcaed89d801bd7c97e32239e04f7a8f3b243524ab4593299cdffefd7485c8624`. Owner has approved this exact packet and corpus SHA-256 `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6`; do not ask for that same adoption decision again. This source-only review did not establish a durable protected-service adoption receipt. The current qualification protocol requires three full suites, three cold/warm pairs, and GPU, system-RAM, and runtime-process sampling (162 sample steps). The retained 54-sample exploratory run does not satisfy it.

## Readiness recheck on 2026-11-12

The pinned local model files are present under `<ollama-models-dir>\models`. The small nested manifest is 1,088 bytes and hashes to the pinned model digest above; its 177-byte config blob matches declared SHA-256 `08f9698c1116d2ba3d2c1751f6e98919823e13bb28ff5eb7451c7bc9b40907c5`. All six manifest-referenced blobs were present at their declared lengths, including the 5,629,109,120-byte model layer and 921,704,832-byte projector layer. The large weight layers were inspected for path/size only; they were not opened or hashed. This confirms local artifact presence and manifest identity, not upstream conversion provenance, an active Ollama runtime, or qualification. No Ollama process or API was queried or started during this review.

No documented minimum machine specification is established. The retained exploratory reference run used Windows amd64, 12 CPUs, 32 GiB RAM, an RTX 3060 with 12 GiB VRAM, and sampled 8,521 MiB peak GPU use. Its runtime was Ollama `0.40.13`, model disk size 6,550,825,550 bytes, and the accuracy result failed. Treat this only as a historical reference profile. The current policy requires cold requests within 90 seconds to response start and two minutes total, warm-suite p95 at or below 30 seconds, plus GPU, system-RAM, Ollama, and model-runner samples. It requires a reachable local Ollama listener at the fixed loopback destination; the packaged BHG service does not bundle or start Ollama. A current runtime inventory and approved host are still needed before any qualification job.

The Workbench source-consent panel statically exposes the exact current source ID and SHA-256, saved byte-validated quote and range, model name and full digest, purpose `propose_source_grounded_terms`, destination `http://127.0.0.1:11434`, and the full-source payload disclosure. The exact grant checkbox names that source/model/purpose/destination tuple and states five-minute expiry, one use, revocation, and untrusted output. The source ID is minted when the Northstar V2 fixture is freshly loaded; the card cannot supply a reusable ID. Creating a grant or running the proposal remains disabled until the service reports `qualified` for the exact model digest, owner verification is current, and the exact source quote is present. Selecting the quote does not limit the payload: all 178 synthetic source bytes go to the local model. This is a code review, not a live UI or owner-session verification.

## Approved oracle disposition and later source grant

**Owner decision complete:** Owner approved the exact corpus and oracle above. The next technical gate is a durable, service-authenticated adoption receipt bound to these same digests, read back through the protected owner service after installed owner/storage qualification. This source-only review did not create or verify that receipt. After the receipt exists, the guarded qualification job can run when the combined suite and capacity window clear. The current evidence does not qualify the model; no source grant or source-proposal inference should precede durable exact-model `qualified` readback.

After qualification only, the separate one-use proposal consent is for the freshly imported synthetic Northstar V2 source:

| Field | Exact review value |
|---|---|
| Source | Fresh Workbench source ID; 178 UTF-8 bytes; SHA-256 `273b478b32a1cc71bec3a3741b5d48e8cf5fe98dd544ca0e08c9f99890de49b8` |
| Cited rate passage | `USD 90 per hour`, bytes `[66,81)` |
| Model | `qwen3.5:9b-q4_K_M`, SHA-256 `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90` |
| Purpose | `propose_source_grounded_terms` |
| Destination | `http://127.0.0.1:11434` |
| Grant | One use, five minutes, revocable; exact source ID/digest + model name/digest + purpose + destination |
| Payload | The full 178-byte synthetic source is sent; selecting the quote does not narrow the model input. The returned quote remains an untrusted proposal for explicit owner review. |

This grant does not adopt the oracle, qualify the model, authorize Gmail, or authorize PayPal. The currently visible source citation is not a permission to run inference. The stored source ID must be read from the current Workbench session; do not copy a stale ID.

## Process-scoped Ollama path for the malformed environment value

The prior host note found a user `OLLAMA_MODELS` value containing literal quote characters. If Owner chooses to run the already-installed local Ollama process, a non-elevated interactive PowerShell can pass a clean model path to that process without changing User or Machine environment settings:

```powershell
$env:OLLAMA_MODELS = '<ollama-models-dir>\models'
$ollamaExe = (Get-Command ollama.exe -ErrorAction Stop).Source
& $ollamaExe serve
```

This is a future owner-run command, not executed here. Use it only when no existing Ollama server owns the fixed loopback port; do not stop or reconfigure an existing service to make it work. The Ollama process, not BHG's LocalService process, reads the model files. A fresh metadata-only preflight through the installed app must confirm exact name/digest/runtime before evaluation. If Ollama is installed only as a Windows service, this shell override will not change that service's environment; stop at the owner/service configuration decision rather than changing it implicitly.

**Remaining blockers:** protected service owner-auth adoption receipt for the already approved exact corpus/oracle; qualified protected owner/storage and installed sign-in; completion of the combined suite and approved resource-capacity window for the 162-step synthetic evaluation; Ollama reachable on loopback with fresh exact metadata; and a passing current qualification record. Gmail remains a separate read-only pilot with its own Google client/mailbox consent and storage gate.
