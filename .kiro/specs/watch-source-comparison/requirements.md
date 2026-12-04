# Watch source comparison requirements

## Scope

This first Watch slice is an owner-triggered, read-only comparison of two UTF-8 source snapshots that have already been imported into the current BHG process. It reports digest-level byte change and reviews exact quotes attached to accepted assertions on the chosen baseline. It does not register or fetch sources, establish lineage, decide semantic support, place claims on hold, or persist data across process restarts.

## Requirements

### Selected source pair

- The owner shall choose two distinct imported source snapshots and explicitly designate the baseline and comparison source.
- The comparison shall fail closed if either source is missing, both identifiers are the same, or the retained bytes do not match their recorded byte length and SHA-256 digest.
- The comparison operation shall not modify source, span, assertion, or history records.
- Comparison output shall not include either source's full text. The UI may load each text separately through the existing source detail route when the owner opens the side-by-side view.

### Byte-change summary

- The comparison shall report `unchanged` only when the SHA-256 digests of the two verified byte sequences match; otherwise it shall report `changed`.
- The summary shall include the selected source identifiers, filenames, digests, and byte lengths so the owner can inspect which snapshots were compared.
- A digest match shall be described as byte equality for the retained snapshots, not proof of origin, authenticity, or truth.

### Baseline assertion quote review

- The comparison shall inspect only accepted assertions that directly cite a span on the selected baseline.
- It shall revalidate each baseline span against the retained source bytes before using its quote.
- For quotes within the configured comparison limit, the result shall distinguish exact lexical presence as `missing`, `unique`, or `repeated`; `unique` may include the byte offset in the comparison source.
- An unavailable/invalid baseline span and a quote exceeding the comparison limit shall have explicit statuses and shall not be treated as a match.
- The result set shall be bounded and shall disclose when baseline assertions were omitted by the row cap.
- Exact quote presence shall not be described as semantic support, continued validity, source lineage, or a reason to hold a claim.

### Local experience and boundary

- The Commitments UI shall make the source pair owner-selectable and show the digest summary, assertion quote observations, and capability limits.
- The UI shall provide access to both full texts only through an explicit, separate detail view.
- The operation shall remain on the loopback BHG service and shall not invoke a model, connector, or provider.
- Source text shall remain untrusted data rendered as text.

## Deferred requirements

- Source registration, approved read scope, purpose, fetch limits, cadence, retention, URL adapters, and immutable version history.
- Provenance graphing across memories, plans, agent context, approvals, operations, and communications.
- Fetch/freshness classifications such as `superseded` and `unassessable`, impact analysis, claim holds, approval invalidation, selective re-evaluation, and correction drafts.
- Durable storage, restart-safe scheduling, live connectors, model-assisted comparison, and automated agent wake.
