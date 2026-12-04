# Qwen3.5 9B v3 resource-sampled session summary

Date observed: November 1, 2026; classification: synthetic-only, exploratory, raw report retained

This note accompanies the recovered raw report at [`2026-11-01-qwen35-v3-resource-sampled.json`](2026-11-01-qwen35-v3-resource-sampled.json), SHA-256 `7da4c2a2be4dbb5c8dceddadd9a9f39d8267ce54892af7d709a7c3196c8dfa5a`. The raw artifact preserves per-case details, latency, and resource probes. This run remains exploratory and is not a qualification artifact.

## Run identity

- Job: `eval-1ff58345f122a2997aaad9b1f2845f69`
- Result: `completed`, `exploratory_only`; 54 of 54 steps completed
- Model: `qwen3.5:9b-q4_K_M`, digest `56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90`, 6,550,825,550 bytes
- Runtime: Ollama `0.40.13`; Windows amd64; 12 CPUs
- Dataset: `synthetic-contract-proposals-v3-candidate`, 52 cases (27 positive, 25 abstention, 25 adversarial, 18 competing-value), digest `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6`
- Protocol: one representative cold/warm pair and one 52-case warm suite; 54 runs total
- Build revision: `c54989e2f608fc11d11d4e917e2669d94d938bda`; source reported dirty; binary SHA-256 `3d114894cde03595f879da7bda005b953334608850f15076f85deb0a4e64670c`

## Outcomes

- 36 of 54 samples passed; 18 failed; zero runtime errors
- 29 of 51 expected facts matched (56.9%)
- 36 accepted candidates, zero rejected candidates, seven unexpected candidates, and two value-marker mismatches
- The result fails the fixed accuracy and zero-unexpected-candidate thresholds. It does not qualify the model or imported-source inference.

## Opt-in resource sample

The owner had enabled the per-run local resource-sampling checkbox for this run. The sampler reported 113 samples on an NVIDIA GeForce RTX 3060 with 12,288 MiB total VRAM:

- GPU memory: 1,847 MiB before the run; 8,521 MiB sampled peak
- GPU utilization: 100% sampled peak
- System RAM: 34,189,406,208 bytes
- Ollama process working set: 98,906,112 bytes before; 103,403,520 bytes sampled peak
- `llama-server` process working set: 3,534,848 bytes before; 1,243,771,880 bytes sampled peak

Process working sets are aggregate host samples, not model-attributed memory. The job reported `provider_writes_enabled=false` and `assertions_created=false`; it used only the fixed synthetic corpus.

## Qualification boundary

This was one exploratory run, not three independent full-suite repetitions or three cold/warm pairs. The corpus still requires independent review. The report predates one-to-one candidate/oracle assignment and quote-bound, token/numeric-boundary scorer changes, so its scores have not been recomputed under the current evaluator. It is not suitable for a recommendation or a qualification claim. The resource-sampling opt-in is per run and was not repeated after shutdown.
