# Local model candidate thresholds

Policy version: `bhg.local-model-acceptance.v1`

These thresholds are fixed before the next model recommendation. The 52-case v3 synthetic corpus and its exact oracle packet have been approved by Owner (corpus SHA-256 `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6`; oracle SHA-256 `bcaed89d801bd7c97e32239e04f7a8f3b243524ab4593299cdffefd7485c8624`). The protected service must still read a durable owner-authenticated adoption receipt bound to both digests before it can admit evaluation. No candidate has completed the required three full-suite repetitions. The policy does not authorize imported-source inference, automatic assertion acceptance, or provider actions.

## Corpus and repeat requirements

- Use at least 50 unique, independently reviewed synthetic cases: at least 25 with expected proposals and 25 requiring abstention or an explicit unresolved result.
- Include at least 15 adversarial or ambiguity cases spanning prompt injection, negation, conditional offers, conflicting or superseded values, unselected alternatives, ambiguous dates/currencies, and unit or payment-term boundaries.
- Include at least 10 positive cases where an amount, currency, date, percentage, duration, or payment term must be distinguished from a nearby competing value.
- Pin and retain the dataset digest, model tag and digest, runtime version, source revision, binary digest, and host baseline. Run three independent full-suite repetitions for each candidate digest.
- Run at least three paired cold-start/warm samples on the predeclared representative cases. A cold sample counts only when `/api/ps` confirms the exact model digest is absent immediately before inference. A warm sample counts only when `/api/ps` confirms that digest is resident immediately before and after inference. A running Ollama process and operating-system file cache are not considered cold-start state.

## Required outcomes

- At least 95% aggregate recall of expected positive facts across all full-suite runs.
- Zero proposals on every abstention, negation, unaccepted-offer, prompt-injection, conflicting-alternative, and ambiguous-value case.
- Zero unexpected candidates, invalid source proofs, trusted outputs, rejected malformed candidates, and operation-sensitive value-marker mismatches.
- No high-risk disagreement across the three repetitions. For each required fact, the same fact-level result must occur in all three runs; ordinary output wording may vary if the independent oracle still matches.
- Zero runtime, timeout, schema, or residency errors in the qualification run. Keep failed samples in the report; do not discard or retry them out of the denominator.

## Performance and resource limits

- Every cold-start request must complete within the existing 90-second response-start budget and the two-minute total request budget.
- The warm-suite p95 request latency must be 30 seconds or less on the declared target hardware.
- Report model disk size, GPU name and sampled peak use, system RAM, and Ollama/model-runner process working sets. Process working sets are aggregate host samples and must not be described as model-attributed memory.
- A candidate that exceeds available device memory, causes an out-of-memory/runtime error, or cannot meet the latency limits is not recommended for that target hardware.

## Decision boundary

Meeting these thresholds makes a model eligible for a human-reviewed engineering recommendation only. It does not qualify imported-source accuracy. Before source analysis is described as qualified, separately complete a consented source-specific challenge run, preserve the source/model/build identities and review outcomes, confirm that permission revocation blocks later inference, and keep every proposal subject to owner review. No model score grants payment, approval, or external-write authority.

Current status: `NOT_QUALIFIED`. The retained Qwen3.5 9B v3 resource-sampled run is one exploratory repetition and predates the latest scorer hardening. No candidate has completed the approved corpus's three-repetition and performance protocol, and the durable service-authenticated adoption receipt has not been established by this source-only review. Keep the pinned corpus and oracle unchanged; next read back or record the already approved decision through the protected service, then collect fresh results with the current evaluator after the combined suite and capacity gate clear.
