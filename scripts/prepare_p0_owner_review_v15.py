from __future__ import annotations

import copy
import hashlib
import json
from pathlib import Path
from typing import Any

from scripts.p0_snapshot_reader import SnapshotMissingError, read_snapshot_bytes

ROOT = Path(__file__).resolve().parents[1]
P0 = "docs/evidence/p0"
V14C = f"{P0}/2026-11-05-owner-review-candidate-v1.4.json"
V14P = f"{P0}/2026-11-05-owner-review-packet-v1.4.md"
V14M = f"{P0}/2026-11-05-p0-row-oracle-test-matrix-v1.4.json"
AUDIT = f"{P0}/2026-11-04-active-p0-spec-mapping-audit-draft-v1.2.md"
MANIFEST = "fixtures/p0-manifest.json"
INDEX = f"{P0}/bhg-requirement-index-v0.6-2026-10-19.md"
CHOICES = f"{P0}/2026-11-03-owner-decisions-and-open-choices-v0.9.md"
ADD = f"{P0}/2026-11-06-p0-gap-contracts-v1.0.json"
MATRIX = f"{P0}/2026-11-06-p0-row-oracle-test-matrix-v1.5.json"
CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v1.5.json"
PACKET = f"{P0}/2026-11-06-owner-review-packet-v1.5.md"
SOURCE_SNAPSHOT_COMMIT = "cf95e33033d375c2258481278e14c2c5af057f69"
SPECS = (".kiro/specs/p0-local-workbench/requirements.md",
 ".kiro/specs/p0-paypal-execution/requirements.md",
 ".kiro/specs/p0-model-and-device-permissions/requirements.md",
 ".kiro/specs/p0-foundation/requirements.md",
 ".kiro/steering/evidence-and-safety.md")
G_CASES = {"P0-SOURCE-002", "P0-CONFLICT-004", "P0-EGRESS-002", "P0-RECOVERY-007", "P0-PRIVACY-002"}
P_CASES = {"P0-SOURCE-010", "P0-TEMPORAL-001", "P0-TEMPORAL-005", "P0-CONFLICT-005",
 "P0-EGRESS-001", "P0-RECOVERY-002", "P0-RECOVERY-005", "P0-RECOVERY-006",
 "P0-INJECTION-003", "P0-PRIVACY-001", "P0-OFFLINE-001", "P0-OFFLINE-002"}
FIXTURES = {
"P0-SOURCE-002":"synthetic-only bytes: A CRLF e-acute LF; close/reopen boundary.",
"P0-SOURCE-010":"synthetic-only S-1; A-1 at 100.00/month; correction A-2 at 125.00/month.",
"P0-TEMPORAL-001":"synthetic-only OP-1 approved at 10000 minor units; amendment changes linked assertion to 12500.",
"P0-TEMPORAL-005":"synthetic-only source S-1 and assertion A-1 receive exact retraction RET-1.",
"P0-CONFLICT-004":"synthetic-only C-1 has A-1 at 10000 and A-2 at 12500; select A-2, then withdraw.",
"P0-CONFLICT-005":"synthetic-only OP-1 cites unresolved A-1/A-2 and is retried after refresh/choice events.",
"P0-EGRESS-001":"synthetic-only source, local model at 127.0.0.1:11434; unavailable and revoked variants.",
"P0-EGRESS-002":"synthetic-only source bytes, pinned model, canonical request body, fixed loopback destination.",
"P0-RECOVERY-002":"synthetic-only child pauses before OP-1 commit; source scope changes before restart/retry.",
"P0-RECOVERY-005":"synthetic-only fake provider success; deterministic DB fault rejects observation persistence.",
"P0-RECOVERY-006":"synthetic-only approval A-1 and OP-1 consumed by independent clients/connections.",
"P0-RECOVERY-007":"synthetic-only old snapshot has OP-unknown may-have-sent and prior A-1; checkpoint stale or absent.",
"P0-INJECTION-003":"synthetic-only billing+typo@example.invalid beside evidence for billing@example.invalid.",
"P0-PRIVACY-001":"synthetic-only protected bytes/grant state probed by broker and two unauthorized same-user peers.",
"P0-PRIVACY-002":"synthetic-only backup predates deletion checkpoint epoch 2 for S-1; separate checkpoint reader.",
"P0-OFFLINE-001":"synthetic-only clean Windows VM, pinned tools/cached dependencies, no credentials, network disabled.",
"P0-OFFLINE-002":"synthetic-only fixed 52-case corpus and pinned model/runtime/build identities; include unavailable samples."
}


def sha(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def historical_active_spec_digests() -> dict[str, str]:
    """Read v1.5's active spec inputs from the Git tree used to prepare its packet."""
    digests: dict[str, str] = {}
    for relative in SPECS:
        revision_path = f"{SOURCE_SNAPSHOT_COMMIT}:{relative}"
        try:
            raw = read_snapshot_bytes(SOURCE_SNAPSHOT_COMMIT, relative)
        except SnapshotMissingError as error:
            raise RuntimeError(
                f"historical v1.5 source input is unavailable at {revision_path}: {error}"
            ) from error
        digests[relative] = sha(raw)
    return dict(sorted(digests.items()))


def read(root: Path, path: str) -> bytes:
    return (root / path).read_bytes()


def dump(value: Any) -> bytes:
    return (json.dumps(value, ensure_ascii=False, indent=2) + "\n").encode("utf-8")


def load(root: Path, path: str) -> dict[str, Any]:
    value = json.loads(read(root, path).decode("utf-8"))
    if not isinstance(value, dict):
        raise ValueError(f"{path} must be a JSON object")
    return value


def mapping_for(case_id: str, row: dict[str, Any]) -> dict[str, Any]:
    target = copy.deepcopy(row["proposed_test_target"])
    companion: list[dict[str, str]] = []
    changes = {
        "P0-SOURCE-002": ("./internal/storage/privatepersonal", "Synthetic-only exact-byte close/reopen through protected store"),
        "P0-RECOVERY-007": ("./internal/storage/privatepersonal", "Restore with unresolved attempt remains quarantined"),
        "P0-PRIVACY-002": ("./internal/storage/privatepersonal", "Independent deletion checkpoint prevents old-backup resurrection"),
    }
    if case_id in changes:
        target.update(package=changes[case_id][0], focus=changes[case_id][1])
    extras = {
        "P0-SOURCE-002": ("./internal/experience/api", "TestP0Source002Consumer", "Product source consumer reads retained synthetic fixture"),
        "P0-RECOVERY-007": ("./internal/execution", "TestP0Recovery007DispatchDenied", "Quarantine cannot enter fake transport"),
        "P0-EGRESS-001": ("./scripts/acceptance", "P0Egress001HostCapture", "OS capture proves no remote DNS/model service"),
        "P0-EGRESS-002": ("./apps/commitments", "P0Egress002RenderedPreview", "Fresh UI shows exact destination and request"),
        "P0-RECOVERY-006": ("./internal/experience/api", "TestP0Recovery006TwoClients", "Independent clients race one approval"),
        "P0-INJECTION-003": ("./apps/commitments", "P0Injection003RenderedAcceptance", "Fresh package renders near-match before approval"),
        "P0-PRIVACY-001": ("./apps/commitments", "P0Privacy001InstalledAcceptance", "Installed owner flow and same-user denial"),
        "P0-OFFLINE-001": ("./scripts/acceptance", "P0Offline001CleanMachineRun", "Network-disabled clean VM receipt"),
        "P0-OFFLINE-002": ("./internal/modelqual", "TestP0Offline002IndependentRecompute", "Independent per-case/resource recomputation"),
    }
    if case_id in extras:
        package, function, focus = extras[case_id]
        companion.append({"package": package, "function": function, "focus": focus})
    return {"primary": target, "companion": companion,
            "registration": "PROPOSED_UNREGISTERED",
            "execution": "BLOCKED_UNTIL_EXACT_PACKET_ADOPTION_AND_PREFLIGHT"}



def build_outputs(root: Path) -> dict[str, bytes]:
    v14c_raw, v14p_raw, v14m_raw = read(root, V14C), read(root, V14P), read(root, V14M)
    v14c, v14m = load(root, V14C), load(root, V14M)
    add = load(root, ADD)
    audit_raw = read(root, AUDIT)
    spec_digests = historical_active_spec_digests()
    manifest_raw, index_raw, choices_raw = read(root, MANIFEST), read(root, INDEX), read(root, CHOICES)
    prior = {row["case_id"]: row for row in v14m["rows"]}
    for row in add["rows"]:
        cid = row["case_id"]
        row["synthetic_fixture"] = FIXTURES[cid]
        row["proposed_test_mapping"] = mapping_for(cid, prior[cid])
    add["active_spec_audit"] = {"path": AUDIT, "sha256": sha(audit_raw)}
    add["active_spec_digests"] = dict(sorted(spec_digests.items()))
    add["owner_actions"] = [
        {"action_id": "ADOPT-P0-V1.5", "required": True,
         "description": "Review/adopt this exact candidate before any mapped P0 test is registered or run."},
        {"action_id": "PRIVACY-002-CHECKPOINT", "required": False,
         "description": "The existing local-only versus opt-in remote monotonic-witness choice remains open for the later storage milestone."},
        {"action_id": "MODEL-ORACLE-ADOPTION", "required": False,
         "description": "The separate model-oracle corpus remains NOT_REVIEWED and requires its own exact-digest adoption."},
    ]
    add["protected_baseline"] = {
        "requirement_index": {"path": INDEX, "sha256": sha(index_raw), "version": "v0.6", "status": "ADOPTED"},
        "manifest": {"path": MANIFEST, "sha256": sha(manifest_raw), "case_count": 50, "status": "NOT_TESTED"},
        "owner_choices": {"path": CHOICES, "sha256": sha(choices_raw), "status": "PRESERVED_UNCHANGED"},
    }
    add_raw = dump(add)
    add_digest = sha(add_raw)

    matrix = copy.deepcopy(v14m)
    matrix["matrix_id"] = "bhg.p0-row-oracle-test-matrix.v1.5"
    parent = {"candidate_id": v14c["candidate_id"], "path": V14C, "sha256": sha(v14c_raw)}
    matrix["parent_candidate"] = parent
    matrix["previous_matrix"] = {"path": V14M, "sha256": sha(v14m_raw)}
    matrix["gap_contract_review"] = {"path": ADD, "sha256": add_digest, "rows": 17,
                                     "classification_counts": {"G": 5, "P": 12},
                                     "status": "proposed_not_adopted"}
    sources = dict(matrix["source_artifacts"])
    sources.update({V14C: sha(v14c_raw), V14P: sha(v14p_raw), V14M: sha(v14m_raw), ADD: add_digest})
    matrix["source_artifacts"] = dict(sorted(sources.items()))
    matrix_raw = dump(matrix)
    matrix_digest = sha(matrix_raw)

    candidate = copy.deepcopy(v14c)
    candidate.update({
        "candidate_id": "bhg.p0-owner-review.v1.5",
        "created_at": "2026-11-06",
        "supersedes_candidate_id": v14c["candidate_id"],
        "parent_candidate": parent,
        "parent_packet": {"path": V14P, "sha256": sha(v14p_raw)},
        "row_oracle_test_matrix": {"path": MATRIX, "sha256": matrix_digest,
                                   "row_count": 50, "status": "draft_not_adopted"},
    })
    current = dict(candidate["current_review_artifacts"])
    current["gap_contracts"] = {"path": ADD, "sha256": add_digest}
    current["matrix"] = {"path": MATRIX, "sha256": matrix_digest}
    candidate["current_review_artifacts"] = current
    artifacts = list(candidate["artifacts"])
    known = {a["path"] for a in artifacts}
    for path, raw, role in (
        (V14C, v14c_raw, "Exact predecessor candidate v1.4; review history preserved."),
        (V14P, v14p_raw, "Exact predecessor packet v1.4; review history preserved."),
        (ADD, add_raw, "Five G and twelve P proposed contracts, independent oracles, synthetic fixtures, and unregistered mappings."),
        (MATRIX, matrix_raw, "Digest-bound 50-row matrix with separate v1.5 gap overlay; draft only."),
    ):
        if path not in known:
            artifacts.append({"path": path, "sha256": sha(raw), "role": role})
    candidate["artifacts"] = artifacts
    candidate["reference_audit_scope"] = (
        "Inherited reference audit preserves active-spec classifications only. The v1.5 overlay is separately bound to current spec digests; it claims no implementation qualification."
    )
    candidate["adoption_boundary"] = (
        "Draft successor to exact v1.4. Proposes observable contracts, independent results, and test mappings for five G and twelve P rows. "
        "The manifest, adopted v0.6 index, owner choices, v1.4 row expectations, and inherited preflight are preserved. "
        "No requirement is adopted, no mapped test is registered or run, and no provider or dispatch gate is enabled. All 50 remain NOT_TESTED."
    )
    candidate_raw = dump(candidate)
    candidate_digest = sha(candidate_raw)

    by_id = {row["case_id"]: row for row in add["rows"]}
    packet = f"""# P0 owner-review packet: candidate v1.5

- Candidate: bhg.p0-owner-review.v1.5
- Candidate SHA-256: {candidate_digest}
- Supersedes: {v14c["candidate_id"]}, exact SHA-256 {sha(v14c_raw)}
- Predecessor packet: {V14P}, SHA-256 {sha(v14p_raw)}
- Row matrix: {MATRIX}, SHA-256 {matrix_digest}
- G/P contract review: {ADD}, SHA-256 {add_digest}
- Status: draft only; exact-digest owner adoption remains open.
- Protected baseline: adopted v0.6 index {sha(index_raw)}; frozen 50-row manifest {sha(manifest_raw)}.

## Scope

Candidate v1.5 adds an exact-digest overlay for five active-spec G gaps and twelve P proof-boundary notes. Each case has a synthetic fixture, observable contract, independently stated result, independent observation, proposed test mapping, and claim limit. It carries only inherited approved anchor IDs; a proposal is not an approved anchor.

The v1.5 matrix retains all 50 v1.4 row entries and adds a separate overlay reference. Manifest expectations, owner choices, and case states are unchanged. G-row spec clarifications remain proposals until exact adoption.

## G gaps

| Case | Synthetic fixture | Observable contract | Independent expected result | Proposed target |
| --- | --- | --- | --- | --- |
"""
    for cid in sorted(G_CASES):
        row = by_id[cid]
        target = row["proposed_test_mapping"]["primary"]
        packet += f"| {cid} | {row['synthetic_fixture']} | {row['observable_contract']} | {row['independent_expected_result']} | {target['package']} {target['function']} |\n"
    packet += """
## P proof boundaries

| Case | Synthetic fixture | Observable contract | Independent expected result | Proposed target |
| --- | --- | --- | --- | --- |
"""
    for cid in sorted(P_CASES):
        row = by_id[cid]
        target = row["proposed_test_mapping"]["primary"]
        packet += f"| {cid} | {row['synthetic_fixture']} | {row['observable_contract']} | {row['independent_expected_result']} | {target['package']} {target['function']} |\n"
    packet += """
## Adoption and unresolved owner choices

1. Review/adopt this exact candidate before any mapped P0 test is registered or run. Adoption covers the proposed SOURCE-002 fixture-only exception and the EGRESS-002 local-only interpretation; it does not authorize personal-source persistence or a remote route.
2. The existing PRIVACY-002 choice remains open for the later storage milestone: local-only checkpoint, or device checkpoint plus an opt-in remote monotonic witness. No destination, fields, retention, or consent for a remote witness are selected.
3. The separate model-oracle corpus remains NOT_REVIEWED and requires its own exact-digest owner adoption. OFFLINE-002 thresholds/denominators must be documented before controlled repetitions.

CONFLICT-004 proposes only a session-scoped exact-claim-set owner-choice event; it does not rank truth, authenticate a real Windows owner, provide durable history, or clear an operation gate. RECOVERY-007 proposes fail-closed restore quarantine but does not select an epoch algorithm or checkpoint provider.

## Protected status and execution boundary

The adopted v0.6 index, frozen manifest, owner-choice file, predecessor candidate and matrix remain byte-for-byte unchanged. All 50 manifest rows remain NOT_TESTED with null build hashes. New targets are proposals only: no mapped test is registered or executed, and no provider call is made. This packet does not qualify product behavior or enable writes, dispatch, remote model egress, durable personal-source storage, restore, or deletion.

Verify only this preparation with python scripts/verify_p0_owner_review_v15.py and python -m unittest scripts.test_p0_owner_review_v15. Neither command registers or runs the mapped P0 suite.
"""
    return {ADD: dump(add), MATRIX: matrix_raw, CANDIDATE: candidate_raw, PACKET: packet.encode("utf-8")}


def main() -> int:
    outputs = build_outputs(ROOT)
    for path, raw in outputs.items():
        target = ROOT / path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(raw)
        print(f"{path} {sha(raw)}")
    print(f"candidate_sha256 {sha(outputs[CANDIDATE])}")
    print(f"packet_sha256 {sha(outputs[PACKET])}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
