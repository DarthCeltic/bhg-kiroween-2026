from __future__ import annotations

import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from scripts import prepare_p0_owner_review_v24 as v24
from scripts import prepare_p0_owner_review_v25 as prep
from scripts import verify_p0_owner_review_v24 as verify_v24


def verify(root: Path = ROOT, validate_parent: bool = True) -> list[str]:
    problems: list[str] = []
    if validate_parent:
        problems.extend(verify_v24.verify(root))
    try:
        candidate_raw, candidate = prep.v24.load(root, prep.CANDIDATE)
        overlay_raw, overlay = prep.v24.load(root, prep.OVERLAY)
        packet = (root / prep.PACKET).read_text(encoding="utf-8")
        parent_raw, parent = prep.v24.load(root, v24.CANDIDATE)
        parent_packet = (root / v24.PACKET).read_bytes()
        prior_overlay = (root / v24.OVERLAY).read_bytes()
        matrix_raw, matrix = prep.v24.load(root, v24.v23.v22.MATRIX)
        manifest = prep.v24.parse((root / v24.v23.v22.MANIFEST).read_bytes(), "frozen manifest")
        generated = prep.build_outputs(root, validate_parent=False)
    except (OSError, UnicodeDecodeError, ValueError) as error:
        return problems + [f"v2.5 review input is missing or invalid: {error}"]

    for relative, expected in generated.items():
        try:
            actual = (root / relative).read_bytes()
        except OSError:
            problems.append(f"v2.5 artifact is missing: {relative}")
            continue
        if actual != expected:
            problems.append(f"v2.5 artifact differs from exact pinned inputs: {relative}")

    if candidate.get("candidate_id") != prep.CANDIDATE_ID or candidate.get("status") != "draft_not_adopted":
        problems.append("v2.5 candidate identity or draft-only status differs")
    if candidate.get("supersedes_candidate_id") != parent.get("candidate_id") or candidate.get("parent_candidate") != {
        "candidate_id": parent.get("candidate_id"),
        "path": v24.CANDIDATE,
        "sha256": v24.sha(parent_raw),
    }:
        problems.append("v2.5 does not bind the exact v2.4 predecessor candidate")
    if candidate.get("parent_packet") != {"path": v24.PACKET, "sha256": v24.sha(parent_packet)}:
        problems.append("v2.5 does not bind the exact v2.4 predecessor packet")

    changed_fields = {
        "candidate_id",
        "created_at",
        "supersedes_candidate_id",
        "parent_candidate",
        "parent_packet",
        "current_owner_action",
        "source_verified_test_mapping_increment_v1_7",
        "adoption_boundary",
        "artifacts",
    }
    for field, value in parent.items():
        if field not in changed_fields and candidate.get(field) != value:
            problems.append(f"v2.5 changed inherited field {field}")
    if set(candidate) != (set(parent) | changed_fields):
        problems.append("v2.5 contains missing or unexpected top-level fields")

    if candidate.get("current_owner_action") != {
        "action_id": "ADOPT-P0-V2.5",
        "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.",
        "exact_digest_location": prep.PACKET,
    }:
        problems.append("v2.5 exact-digest owner adoption remains open")
    overlay_increment = candidate.get("source_verified_test_mapping_increment_v1_7", {})
    expected_increment = {
        "path": prep.OVERLAY,
        "sha256": v24.sha(overlay_raw),
        "source_snapshot_commit": prep.SOURCE_SNAPSHOT_COMMIT,
        "selected_rows": 1,
        "existing_supporting_tests": 1,
        "complete_row_oracles": 0,
        "status": "draft_not_adopted",
        "approved_anchor_ids_only": ["R-005", "R-010"],
    }
    if overlay_increment != expected_increment:
        problems.append("v2.5 mapping increment is not bound to exact v1.7 overlay or frozen anchors")

    row = overlay.get("row", {})
    matrix_row = next((item for item in matrix.get("rows", []) if item.get("case_id") == prep.CASE_ID), {})
    if v24.sha(matrix_raw) != parent.get("row_oracle_test_matrix", {}).get("sha256"):
        problems.append("v2.5 changed the frozen row/oracle/test matrix")
    if overlay.get("source_snapshot", {}).get("commit") != prep.SOURCE_SNAPSHOT_COMMIT:
        problems.append("v1.7 source snapshot does not identify the exact pinned commit")
    if overlay.get("row_oracle_test_matrix") != {"path": v24.v23.v22.MATRIX, "sha256": v24.sha(matrix_raw)}:
        problems.append("v1.7 matrix binding differs from the frozen predecessor matrix")
    if row.get("case_id") != prep.CASE_ID or row.get("approved_anchor_ids") != ["R-005", "R-010"] or \
        row.get("approved_anchor_ids") != matrix_row.get("approved_anchor_ids") or \
        row.get("anchor_state") != "FROZEN_MATRIX_APPROVED_ANCHORS_REFERENCED; NO_ANCHOR_ADDED_OR_PROMOTED":
        problems.append("v1.7 changes or promotes the row's frozen approved anchors")
    if row.get("requirement") != matrix_row.get("manifest_expectation_draft", {}).get("requirement") or \
        row.get("oracle_binding", {}).get("oracle_id") != matrix_row.get("oracle_id") or \
        row.get("oracle_binding", {}).get("oracle_sha256") != parent.get("current_review_artifacts", {}).get("oracle", {}).get("sha256") or \
        row.get("oracle_binding", {}).get("matrix_row_sha256") != v24.sha(v24.dump(matrix_row)):
        problems.append("v1.7 row requirement or oracle binding differs from the frozen matrix/oracle")
    if row.get("owner_choice_state") != "INHERITED_UNCHANGED" or \
        row.get("owner_action_state") != matrix_row.get("owner_action_state") or \
        not row.get("independent_oracle_gap") or not row.get("remaining_acceptance_gap"):
        problems.append("v1.7 changed owner choice or omitted the explicit incomplete-oracle gap")

    target = row.get("supporting_behavior_test", {})
    try:
        expected_source = prep.inspect_source()
    except (OSError, UnicodeDecodeError, ValueError) as error:
        problems.append(f"v1.7 pinned SQLCipher test source is invalid: {error}")
        expected_source = {}
    for field, value in expected_source.items():
        if target.get(field) != value:
            problems.append(f"v1.7 target {prep.SYMBOL} {field} differs from pinned source")
    for field, value in prep.TARGET.items():
        if target.get(field) != value:
            problems.append(f"v1.7 target {prep.SYMBOL} {field} differs from reviewed test contract")
    if target.get("execution_state") != "NOT_RUN_AS_MAPPED_P0" or \
        target.get("registration_state") != "PROPOSED_UNREGISTERED":
        problems.append("v1.7 registered or claims mapped execution of the P0 test")

    expected_coverage = {
        "selected_rows": 1,
        "existing_supporting_tests": 1,
        "complete_row_oracles": 0,
        "direct_approved_anchor_rows": 1,
        "approved_anchor_ids": ["R-005", "R-010"],
        "mapped_tests_executed": False,
        "targets_registered": 0,
    }
    if overlay.get("coverage") != expected_coverage or overlay.get("execution_boundary") != {
        "mapped_suite_executed": False,
        "provider_calls_made": False,
        "dispatch_enabled": False,
        "case_statuses": {"NOT_TESTED": 50},
    }:
        problems.append("v1.7 coverage or execution boundary exceeds packet-preparation scope")

    if len(manifest.get("cases", [])) != 50 or manifest.get("status") != "NOT_TESTED" or \
        any(case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None for case in manifest.get("cases", [])):
        problems.append("v2.5 changed the frozen 50-row manifest status/build hashes")
    baseline = parent.get("baseline", {})
    owner_choices = parent.get("owner_review_boundary", {}).get("owner_choices_path")
    owner_choices_digest = parent.get("owner_review_boundary", {}).get("owner_choices_sha256")
    oracle_path = parent.get("current_review_artifacts", {}).get("oracle", {}).get("path")
    oracle_digest = parent.get("current_review_artifacts", {}).get("oracle", {}).get("sha256")
    protected_files = (
        (v24.v23.v22.INDEX, baseline.get("requirement_index_sha256"), "adopted index"),
        (v24.v23.v22.MANIFEST, baseline.get("manifest_sha256"), "frozen manifest"),
        (owner_choices, owner_choices_digest, "owner choices"),
        (oracle_path, oracle_digest, "oracle corpus"),
    )
    for relative, expected_digest, label in protected_files:
        if not relative or not expected_digest:
            problems.append(f"v2.5 protected {label} binding is absent")
            continue
        try:
            actual_digest = v24.sha((root / relative).read_bytes())
        except OSError:
            problems.append(f"v2.5 protected {label} is missing: {relative}")
            continue
        if actual_digest != expected_digest:
            problems.append(f"v2.5 changed the frozen {label} digest")

    if packet is None or any(
        value.lower() not in packet.lower()
        for value in (
            prep.CANDIDATE_ID,
            v24.sha(candidate_raw),
            prep.OVERLAY,
            v24.sha(overlay_raw),
            prep.SOURCE_SNAPSHOT_COMMIT,
            prep.SYMBOL,
            "R-005",
            "R-010",
            "All 50 cases remain NOT_TESTED",
            "not run as mapped P0",
            "ADOPT-P0-V2.5",
        )
    ):
        problems.append("v2.5 packet omits exact digests, anchors, owner action, or protected execution boundary")
    if not problems:
        print("PASS: v2.5 binds one current-source SQLCipher amendment regression to P0-TEMPORAL-001 as partial support only; anchors and protected packet inputs are unchanged; all 50 cases remain NOT_TESTED and no mapped suite ran.")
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
