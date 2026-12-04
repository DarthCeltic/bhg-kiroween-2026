from __future__ import annotations

import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from scripts import prepare_p0_owner_review_v23 as prep
from scripts import prepare_p0_owner_review_v22 as v22
from scripts import verify_p0_owner_review_v22 as verify_v22


def verify(root: Path = ROOT) -> list[str]:
    problems = verify_v22.verify(root)
    try:
        candidate_raw, candidate = prep.load(root, prep.CANDIDATE)
        overlay_raw, overlay = prep.load(root, prep.OVERLAY)
        packet_raw = (root / prep.PACKET).read_bytes()
        parent_raw, parent = prep.load(root, prep.V22_CANDIDATE)
        parent_packet = (root / prep.V22_PACKET).read_bytes()
        parent_overlay = (root / prep.V14_OVERLAY).read_bytes()
        matrix_raw, matrix = prep.load(root, v22.MATRIX)
        manifest = prep.parse((root / v22.MANIFEST).read_bytes(), "frozen manifest")
        generated = prep.build_outputs(root)
    except (OSError, UnicodeDecodeError, ValueError) as error:
        return problems + [f"v2.3 review input is missing or invalid: {error}"]

    for relative, expected in generated.items():
        try:
            actual = (root / relative).read_bytes()
        except OSError:
            problems.append(f"v2.3 artifact is missing: {relative}")
            continue
        if actual != expected:
            problems.append(f"v2.3 artifact differs from exact pinned inputs: {relative}")

    if candidate.get("candidate_id") != prep.CANDIDATE_ID or candidate.get("status") != "draft_not_adopted":
        problems.append("v2.3 candidate identity or draft-only status differs")
    if candidate.get("supersedes_candidate_id") != parent.get("candidate_id") or candidate.get("parent_candidate") != {
        "candidate_id": parent.get("candidate_id"), "path": prep.V22_CANDIDATE, "sha256": prep.sha(parent_raw),
    }:
        problems.append("v2.3 does not bind the exact v2.2 predecessor candidate")
    if candidate.get("parent_packet") != {"path": prep.V22_PACKET, "sha256": prep.sha(parent_packet)}:
        problems.append("v2.3 does not bind the exact v2.2 predecessor packet")
    if candidate.get("baseline") != parent.get("baseline") or \
        candidate.get("owner_review_boundary") != parent.get("owner_review_boundary"):
        problems.append("v2.3 changed the protected baseline or open owner choices")
    inherited = (
        "row_oracle_test_matrix", "current_review_artifacts", "current_preflight", "row_mapping_preflight",
        "source_verified_test_mapping", "source_verified_test_mapping_increment",
        "source_verified_test_mapping_increment_v1_2", "source_verified_test_mapping_increment_v1_3",
        "source_verified_test_mapping_increment_v1_4",
    )
    for field in inherited:
        if candidate.get(field) != parent.get(field):
            problems.append(f"v2.3 changed inherited field {field}")
    if candidate.get("source_verified_test_mapping_increment_v1_5") != {
        "path": prep.OVERLAY,
        "sha256": prep.sha(overlay_raw),
        "source_snapshot_commit": prep.SOURCE_SNAPSHOT_COMMIT,
        "selected_rows": 1,
        "candidate_behavior_tests": 2,
        "related_partial_tests": 3,
        "status": "draft_not_adopted",
        "approved_anchor_ids_only": ["R-015"],
    }:
        problems.append("v2.3 increment is not digest-bound to the exact R-015 joined-byte overlay")
    if candidate.get("current_owner_action") != {
        "action_id": "ADOPT-P0-V2.3", "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.", "exact_digest_location": prep.PACKET,
    }:
        problems.append("v2.3 exact-digest adoption remains open")

    predecessor = overlay.get("predecessor", {})
    if predecessor.get("candidate_id") != parent.get("candidate_id") or \
        predecessor.get("candidate_path") != prep.V22_CANDIDATE or \
        predecessor.get("candidate_sha256") != prep.sha(parent_raw) or \
        predecessor.get("packet_path") != prep.V22_PACKET or \
        predecessor.get("packet_sha256") != prep.sha(parent_packet) or \
        predecessor.get("prior_overlay_path") != prep.V14_OVERLAY or \
        predecessor.get("prior_overlay_sha256") != prep.sha(parent_overlay):
        problems.append("v1.5 overlay does not bind exact v2.2 candidate, packet, and v1.4 overlay")
    if overlay.get("source_snapshot", {}).get("commit") != prep.SOURCE_SNAPSHOT_COMMIT or \
        overlay.get("row_oracle_test_matrix") != {"path": v22.MATRIX, "sha256": prep.sha(matrix_raw)}:
        problems.append("v1.5 overlay source snapshot or matrix binding differs")
    if overlay.get("coverage", {}).get("approved_anchor_ids") != ["R-015"] or \
        overlay.get("row", {}).get("approved_anchor_ids") != ["R-015"]:
        problems.append("v1.5 overlay uses an unapproved or additional anchor")
    if overlay.get("execution_boundary") != {
        "mapped_suite_executed": False, "provider_calls_made": False,
        "dispatch_enabled": False, "case_statuses": {"NOT_TESTED": 50},
    }:
        problems.append("v1.5 overlay is not preparation-only")
    if len(manifest.get("cases", [])) != 50 or manifest.get("status") != "NOT_TESTED" or \
        any(case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None for case in manifest.get("cases", [])):
        problems.append("v2.3 changed the frozen 50-row manifest status/build hashes")

    matrix_row = next((item for item in matrix.get("rows", []) if item.get("case_id") == prep.CASE_ID), {})
    row = overlay.get("row", {})
    targets = row.get("joined_byte_behavior_tests", [])
    if row.get("case_id") != prep.CASE_ID or row.get("classification") != "A" or \
        row.get("requirement") != matrix_row.get("manifest_expectation_draft", {}).get("requirement") or \
        row.get("oracle_binding", {}).get("oracle_id") != matrix_row.get("oracle_id") or \
        row.get("oracle_binding", {}).get("oracle_sha256") != parent.get("current_review_artifacts", {}).get("oracle", {}).get("sha256"):
        problems.append("v1.5 row requirement or oracle binding differs from inherited SOURCE-001 row")
    if row.get("existing_exact_oracle_found") is not False or row.get("owner_choice_state") != "INHERITED_UNCHANGED":
        problems.append("v1.5 falsely claims a P0 oracle or changes owner-choice state")
    if len(targets) != 2 or row.get("mapped_p0_target", {}).get("registration_state") != "PROPOSED_UNREGISTERED" or \
        row.get("mapped_p0_target", {}).get("execution_state") != "NOT_RUN_AS_MAPPED_P0":
        problems.append("v1.5 targets are not exactly two unregistered, unrun engineering references")
    expected_symbols = {target["symbol"] for target in prep.TARGETS}
    if {target.get("symbol") for target in targets} != expected_symbols:
        problems.append("v1.5 joined-byte target symbols differ from the two reviewed tests")
    for spec in prep.TARGETS:
        expected = prep.inspect_source(spec["source_file"], spec["symbol"])
        target = next((item for item in targets if item.get("symbol") == spec["symbol"]), {})
        for field, value in expected.items():
            if target.get(field) != value:
                problems.append(f"v1.5 source target {spec['symbol']} {field} differs from pinned bytes")
        for field in ("package", "source_file", "role", "supports", "limit", "focused_command", "focused_result"):
            if target.get(field) != spec.get(field):
                problems.append(f"v1.5 source target {spec['symbol']} {field} differs")
    if row.get("remaining_acceptance_gap", "").strip() == "":
        problems.append("v1.5 omits the durable/product acceptance gap")

    packet = packet_raw.decode("utf-8")
    required_packet_values = (
        prep.CANDIDATE_ID,
        prep.sha(candidate_raw),
        prep.OVERLAY,
        prep.sha(overlay_raw),
        prep.SOURCE_SNAPSHOT_COMMIT,
        "All 50 cases remain NOT_TESTED with null build hashes",
        "no mapped P0 test was run",
        "R-015 is the only approved anchor.",
        "P0 packet adoption and model-oracle corpus adoption remain separate open owner actions.",
        "durable source-byte storage across close/reopen",
        "ADOPT-P0-V2.3",
    )
    if any(value not in packet for value in required_packet_values):
        problems.append("v2.3 packet omits exact digest, protected status, or adoption limits")
    for target in targets:
        if target.get("symbol", "") not in packet or target.get("source_sha256", "") not in packet:
            problems.append(f"v2.3 packet omits source-bound target {target.get('symbol')!r}")

    if not problems:
        print("PASS: v2.3 binds two R-015 joined-byte engineering tests; v0.6 index, frozen manifest, oracle, and owner choices remain unchanged; mapped P0 cases remain unregistered, unrun, and NOT_TESTED.")
    return problems


def main() -> int:
    problems = verify()
    if problems:
        for problem in problems:
            print(f"FAIL: {problem}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
