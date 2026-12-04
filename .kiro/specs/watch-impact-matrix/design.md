# Design: Watch potential-impact matrix

The owner chooses two in-session source snapshots and starts the existing digest comparison. For a changed pair, the Commitments UI can request `GET /api/v1/sources/{sourceID}/compare/{comparisonID}/impact`.

The owner-verified handler composes:

1. `evidence.Store.CompareSources` to verify the two immutable imported byte digests and classify changed/unchanged.
2. `evidence.Store.PreviewSourceLineage` to obtain bounded paths and current assertion references reachable from the baseline using owner-declared predecessor links. The comparison snapshot must appear in those descendant paths for the matrix to be complete; a missing or truncated relationship remains explicit.
3. `execution.Ledger.ListSyntheticOperationEvidenceDependencies` to read bounded references from non-tombstoned synthetic Sandbox invoice-draft operations. The ledger checks startup quarantine and the receipt/approval history chain, validates the stored source digest against source bytes, and returns exact assertion/source bindings only.

The endpoint matches operation evidence by assertion identity and reports whether its persisted assertion version equals the current in-session assertion version. This match only describes the stored reference; it does not decide current legal or semantic support. Existing exact draft review remains the authority for current approval readiness.

The Workbench exposes compact counts and collapsed lists under the changed-pair result. It omits source and quote content, labels the matrix potential and incomplete when bounded traversal is truncated, and links to existing draft/result review. No background scheduler, model, agent, connector, provider, hold, revocation, or correction action is invoked.

The tagged positive synthetic source-to-result test exercises the same route using a fake owner ceremony, synthetic gate fixtures, and a local fake provider. Separate execution-ledger tests cover read-only behavior, redaction, integrity checks, quarantine, and unavailability. These checks do not qualify the installed Windows service, real owner authentication, real provider permission, or full F20.
