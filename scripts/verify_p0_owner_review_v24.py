from __future__ import annotations

from contextlib import redirect_stdout
from io import StringIO
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from scripts import prepare_p0_owner_review_v23 as v23
from scripts import prepare_p0_owner_review_v24 as prep
from scripts import verify_p0_owner_review_v23 as verify_v23


def verify(root: Path = ROOT, validate_parent: bool = True) -> list[str]:
    if validate_parent:
        with redirect_stdout(StringIO()):
            problems = verify_v23.verify(root)
    else:
        problems = []
    try:
        candidate_raw, candidate = prep.load(root, prep.CANDIDATE)
        overlay_raw, overlay = prep.load(root, prep.OVERLAY)
        packet = (root / prep.PACKET).read_text(encoding="utf-8")
        parent_raw, parent = prep.load(root, prep.V23_CANDIDATE)
        parent_packet = (root / prep.V23_PACKET).read_bytes()
        prior_overlay = (root / prep.V15_OVERLAY).read_bytes()
        matrix_raw, matrix = prep.load(root, v23.v22.MATRIX)
        manifest = prep.parse((root / v23.v22.MANIFEST).read_bytes(), "frozen manifest")
        generated = prep.build_outputs(root, validate_parent=False)
    except (OSError, UnicodeDecodeError, ValueError) as error:
        return problems + [f"v2.4 review input is missing or invalid: {error}"]

    for relative, expected in generated.items():
        try:
            actual = (root / relative).read_bytes()
        except OSError:
            problems.append(f"v2.4 artifact is missing: {relative}")
            continue
        if actual != expected:
            problems.append(f"v2.4 artifact differs from exact pinned inputs: {relative}")

    if candidate.get("candidate_id") != prep.CANDIDATE_ID or candidate.get("status") != "draft_not_adopted":
        problems.append("v2.4 candidate identity or draft-only status differs")
    if candidate.get("supersedes_candidate_id") != parent.get("candidate_id") or candidate.get("parent_candidate") != {
        "candidate_id": parent.get("candidate_id"),
        "path": prep.V23_CANDIDATE,
        "sha256": prep.sha(parent_raw),
    }:
        problems.append("v2.4 does not bind the exact v2.3 predecessor candidate")
    if candidate.get("parent_packet") != {"path": prep.V23_PACKET, "sha256": prep.sha(parent_packet)}:
        problems.append("v2.4 does not bind the exact v2.3 predecessor packet")
    if candidate.get("baseline") != parent.get("baseline") or \
        candidate.get("owner_review_boundary") != parent.get("owner_review_boundary"):
        problems.append("v2.4 changed the protected baseline or open owner choices")

    inherited = (
        "review_scope", "row_oracle_test_matrix", "current_review_artifacts", "current_preflight",
        "row_mapping_preflight", "executable_target_audit", "source_verified_test_mapping",
        "source_verified_test_mapping_increment", "source_verified_test_mapping_increment_v1_2",
        "source_verified_test_mapping_increment_v1_3", "source_verified_test_mapping_increment_v1_4",
        "source_verified_test_mapping_increment_v1_5", "source_text_corrections",
    )
    for field in inherited:
        if candidate.get(field) != parent.get(field):
            problems.append(f"v2.4 changed inherited field {field}")

    expected_increment = {
        "path": prep.OVERLAY,
        "sha256": prep.sha(overlay_raw),
        "source_snapshot_commit": prep.SOURCE_SNAPSHOT_COMMIT,
        "selected_rows": 1,
        "existing_supporting_tests": 1,
        "complete_row_oracles": 0,
        "status": "draft_not_adopted",
        "approved_anchor_ids_only": [],
    }
    if candidate.get("source_verified_test_mapping_increment_v1_6") != expected_increment:
        problems.append("v2.4 increment is not digest-bound to the partial P0-TEMPORAL-005 evidence overlay")
    if candidate.get("current_owner_action") != {
        "action_id": "ADOPT-P0-V2.4",
        "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.",
        "exact_digest_location": prep.PACKET,
    }:
        problems.append("v2.4 exact-digest adoption remains open")

    predecessor = overlay.get("predecessor", {})
    if predecessor.get("candidate_id") != parent.get("candidate_id") or \
        predecessor.get("candidate_path") != prep.V23_CANDIDATE or \
        predecessor.get("candidate_sha256") != prep.sha(parent_raw) or \
        predecessor.get("packet_path") != prep.V23_PACKET or \
        predecessor.get("packet_sha256") != prep.sha(parent_packet) or \
        predecessor.get("prior_overlay_path") != prep.V15_OVERLAY or \
        predecessor.get("prior_overlay_sha256") != prep.sha(prior_overlay):
        problems.append("v1.6 overlay does not bind exact v2.3 candidate, packet, and v1.5 predecessor overlay")

    row = overlay.get("row", {})
    matrix_row = next((item for item in matrix.get("rows", []) if item.get("case_id") == prep.CASE_ID), {})
    if overlay.get("source_snapshot", {}).get("commit") != prep.SOURCE_SNAPSHOT_COMMIT or \
        overlay.get("row_oracle_test_matrix") != {"path": v23.v22.MATRIX, "sha256": prep.sha(matrix_raw)}:
        problems.append("v1.6 overlay source snapshot or matrix binding differs")
    if row.get("case_id") != prep.CASE_ID or row.get("approved_anchor_ids") != [] or \
        row.get("anchor_state") != "NO_DIRECT_APPROVED_ANCHOR_IN_FROZEN_MATRIX; NONE_PROMOTED":
        problems.append("v1.6 promoted or changed the row's frozen direct-anchor state")
    if row.get("requirement") != matrix_row.get("manifest_expectation_draft", {}).get("requirement") or \
        row.get("oracle_binding", {}).get("oracle_id") != matrix_row.get("oracle_id") or \
        row.get("oracle_binding", {}).get("oracle_sha256") != parent.get("current_review_artifacts", {}).get("oracle", {}).get("sha256"):
        problems.append("v1.6 row requirement or oracle binding differs from the frozen matrix and inherited oracle")
    if row.get("owner_choice_state") != "INHERITED_UNCHANGED" or row.get("independent_oracle_gap", "").strip() == "":
        problems.append("v1.6 omits the open owner-choice state or incomplete independent oracle gap")

    target = row.get("existing_supporting_behavior_test", {})
    try:
        expected_source = prep.inspect_source()
        expected_record = prep.inspect_recorded_run()
    except (OSError, UnicodeDecodeError, ValueError) as error:
        problems.append(f"v1.6 pinned source/evidence is invalid: {error}")
        expected_source, expected_record = {}, {}
    for field, value in expected_source.items():
        if target.get(field) != value:
            problems.append(f"v1.6 target {prep.SYMBOL} {field} differs from the pinned source")
    for field, value in expected_record.items():
        if target.get("engineering_run_record", {}).get(field) != value:
            problems.append(f"v1.6 target {prep.SYMBOL} recorded evidence {field} differs")
    for field, value in prep.TARGET.items():
        if target.get(field) != value:
            problems.append(f"v1.6 target {prep.SYMBOL} {field} differs from reviewed target contract")

    if overlay.get("coverage", {}).get("approved_anchor_ids") != [] or \
        overlay.get("coverage", {}).get("complete_row_oracles") != 0 or \
        overlay.get("execution_boundary") != {
            "mapped_suite_executed": False,
            "provider_calls_made": False,
            "dispatch_enabled": False,
            "case_statuses": {"NOT_TESTED": 50},
        }:
        problems.append("v1.6 overlay changed anchors, claims a complete oracle, or exceeds packet-preparation boundary")
    if len(manifest.get("cases", [])) != 50 or manifest.get("status") != "NOT_TESTED" or \
        any(case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None for case in manifest.get("cases", [])):
        problems.append("v2.4 changed the frozen 50-row manifest status/build hashes")
    if prep.sha((root / v23.v22.INDEX).read_bytes()) != parent["baseline"]["requirement_index_sha256"] or \
        prep.sha((root / v23.v22.MANIFEST).read_bytes()) != parent["baseline"]["manifest_sha256"] or \
        prep.sha((root / v23.v22.OWNER_CHOICES).read_bytes()) != parent["owner_review_boundary"]["owner_choices_sha256"]:
        problems.append("v2.4 changed the frozen adopted index, manifest, or owner-choice digest")
    oracle_path = parent.get("current_review_artifacts", {}).get("oracle", {}).get("path")
    oracle_digest = parent.get("current_review_artifacts", {}).get("oracle", {}).get("sha256")
    if not oracle_path or prep.sha((root / oracle_path).read_bytes()) != oracle_digest:
        problems.append("v2.4 changed the frozen oracle corpus digest")

    required_packet_values = (
        prep.CANDIDATE_ID,
        prep.sha(candidate_raw),
        prep.OVERLAY,
        prep.sha(overlay_raw),
        prep.SOURCE_SNAPSHOT_COMMIT,
        prep.SYMBOL,
        "aceb8bff",
        "6f951663",
        "All 50 cases remain NOT_TESTED with null build hashes",
        "no mapped P0 suite or provider operation was run",
        "no direct approved anchor",
        "ADOPT-P0-V2.4",
    )
    if any(value.lower() not in packet.lower() for value in required_packet_values):
        problems.append("v2.4 packet omits exact digest, source evidence, protected status, or adoption limits")
    if not problems:
        print("PASS: v2.4 binds one current-source retraction regression as partial support only; frozen index/manifest/oracle/owner choices are unchanged; no P0 target was registered or run.")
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
