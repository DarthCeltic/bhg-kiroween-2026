# Watch potential-impact matrix tasks

- [x] Add a bounded read-only ledger query for synthetic Sandbox draft-to-assertion/source references, with history, source-digest, and tombstone checks.
- [x] Add an owner-verified changed-pair API composing source comparison, owner-declared lineage, and persisted operation evidence.
- [x] Add an explicit, compact Workbench review surface with incomplete-state disclosure and navigation to draft/result review.
- [x] Add independent expected-set, redaction, unchanged-pair, truncation, quarantine, and unauthorized-reader tests.
- [x] Recheck the exact source comparison and owner-declared lineage after the operation-reference read; fail closed if either changed while the preview was assembled.
- [x] Bind session correction proposals to the relevant lineage event history so a retracted and reinstated path still marks the earlier proposal stale; retain only its digest and explain the stale state in the owner UI.
- [x] Exercise the matrix after a completed synthetic draft in the separate-process source-to-result integration scenario.
- [ ] Pass the tagged journey and full acceptance checks on the pushed commit; retain Windows and Linux artifacts.
- [ ] Continue full F20: durable source registry, cross-artifact impact graph, selective reevaluation, authoritative stale-approval invalidation, owner-reviewed correction drafts, recipient look-back, and separate send authorization.
