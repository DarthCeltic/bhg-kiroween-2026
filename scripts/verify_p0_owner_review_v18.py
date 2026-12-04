from __future__ import annotations

import json
import sys
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from scripts import prepare_p0_owner_review_v18 as prep
from scripts import verify_p0_owner_review_v17 as v17


def parse(raw: bytes, label: str) -> dict[str, Any]:
    def unique(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
        result: dict[str, Any] = {}
        for key, value in pairs:
            if key in result:
                raise ValueError(f"{label} has duplicate JSON key {key!r}")
            result[key] = value
        return result

    value = json.loads(raw.decode("utf-8"), object_pairs_hook=unique)
    if not isinstance(value, dict):
        raise ValueError(f"{label} must be a JSON object")
    return value


def verify(root: Path = ROOT) -> list[str]:
    problems: list[str] = []
    problems.extend(v17.verify(root))
    try:
        candidate_raw = (root / prep.CANDIDATE).read_bytes()
        packet_raw = (root / prep.PACKET).read_bytes()
        overlay_raw = (root / prep.OVERLAY).read_bytes()
        candidate = parse(candidate_raw, "v1.8 candidate")
        overlay = parse(overlay_raw, "v1.8 existing-test overlay")
        packet = packet_raw.decode("utf-8")
        parent_raw, parent = prep.load(root, prep.V17_CANDIDATE)
        parent_packet = (root / prep.V17_PACKET).read_bytes()
        matrix_raw, matrix = prep.load(root, prep.MATRIX)
        manifest_raw = (root / prep.MANIFEST).read_bytes()
        manifest = parse(manifest_raw, "frozen P0 manifest")
        expected_outputs = prep.build_outputs(root)
    except (OSError, UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        return problems + [f"v1.8 review input is missing or invalid: {error}"]

    for relative, expected in expected_outputs.items():
        try:
            actual = (root / relative).read_bytes()
        except OSError:
            problems.append(f"v1.8 generated artifact is missing: {relative}")
            continue
        if actual != expected:
            problems.append(f"v1.8 artifact differs from its exact pinned inputs: {relative}")

    if candidate.get("candidate_id") != prep.CANDIDATE_ID or candidate.get("status") != "draft_not_adopted":
        problems.append("v1.8 candidate identity or draft-only status differs")
    if candidate.get("supersedes_candidate_id") != parent.get("candidate_id") or candidate.get("parent_candidate") != {
        "candidate_id": parent.get("candidate_id"),
        "path": prep.V17_CANDIDATE,
        "sha256": prep.sha(parent_raw),
    }:
        problems.append("v1.8 candidate does not bind the exact v1.7 candidate")
    if candidate.get("parent_packet") != {"path": prep.V17_PACKET, "sha256": prep.sha(parent_packet)}:
        problems.append("v1.8 candidate does not bind the exact v1.7 packet")
    if candidate.get("baseline") != parent.get("baseline") or \
        candidate.get("owner_review_boundary") != parent.get("owner_review_boundary"):
        problems.append("v1.8 changed the protected baseline or inherited owner choices")
    if candidate.get("row_oracle_test_matrix") != parent.get("row_oracle_test_matrix") or \
        candidate.get("current_review_artifacts", {}).get("oracle") != parent.get("current_review_artifacts", {}).get("oracle") or \
        candidate.get("current_review_artifacts", {}).get("test_map") != parent.get("current_review_artifacts", {}).get("test_map"):
        problems.append("v1.8 changed the inherited matrix, oracle, or test-map digest")
    if candidate.get("current_preflight") != parent.get("current_preflight") or \
        candidate.get("row_mapping_preflight") != parent.get("row_mapping_preflight"):
        problems.append("v1.8 changed the inherited preflight or 50-row map")
    if candidate.get("current_owner_action") != {
        "action_id": "ADOPT-P0-V1.8",
        "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.",
        "exact_digest_location": prep.PACKET,
    }:
        problems.append("v1.8 exact-digest adoption remains open or is malformed")
    expected_overlay_binding = {
        "path": prep.OVERLAY,
        "sha256": prep.sha(overlay_raw),
        "source_snapshot_commit": prep.BASE_COMMIT,
        "selected_rows": 4,
        "existing_test_targets": 11,
        "status": "draft_not_adopted",
    }
    if candidate.get("source_verified_test_mapping") != expected_overlay_binding:
        problems.append("v1.8 candidate overlay binding differs")
    predecessor = overlay.get("predecessor", {})
    if predecessor.get("candidate_id") != parent.get("candidate_id") or \
        predecessor.get("candidate_path") != prep.V17_CANDIDATE or \
        predecessor.get("candidate_sha256") != prep.sha(parent_raw) or \
        predecessor.get("packet_path") != prep.V17_PACKET or \
        predecessor.get("packet_sha256") != prep.sha(parent_packet):
        problems.append("v1.8 overlay does not bind the exact v1.7 candidate and packet")
    if overlay.get("source_snapshot", {}).get("commit") != prep.BASE_COMMIT:
        problems.append("v1.8 overlay source snapshot differs from the assigned base")
    if overlay.get("protected_baseline") != {
        "requirement_index_sha256": parent["baseline"]["requirement_index_sha256"],
        "manifest_sha256": parent["baseline"]["manifest_sha256"],
        "oracle_draft_sha256": parent["current_review_artifacts"]["oracle"]["sha256"],
        "owner_choices_sha256": parent["owner_review_boundary"]["owner_choices_sha256"],
        "manifest_case_states": {"NOT_TESTED": 50},
    }:
        problems.append("v1.8 overlay protected baseline differs from its v1.7 parent")

    if len(manifest.get("cases", [])) != 50 or manifest.get("status") != "NOT_TESTED" or \
        any(case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None
            for case in manifest.get("cases", [])):
        problems.append("v1.8 changed the frozen 50-row manifest status or build hashes")
    if overlay.get("execution_boundary") != {
        "mapped_suite_executed": False,
        "provider_calls_made": False,
        "dispatch_enabled": False,
        "case_statuses": {"NOT_TESTED": 50},
    }:
        problems.append("v1.8 overlay execution boundary is not preparation-only")

    rows = overlay.get("rows", [])
    expected_ids = set(prep.TEST_TARGETS)
    if {row.get("case_id") for row in rows if isinstance(row, dict)} != expected_ids:
        problems.append("v1.8 overlay does not cover exactly the four selected G/P rows")
    matrix_rows = {row.get("case_id"): row for row in matrix.get("rows", []) if isinstance(row, dict)}
    target_count = 0
    for row in rows:
        if not isinstance(row, dict):
            problems.append("v1.8 overlay contains a non-object row")
            continue
        source_row = matrix_rows.get(row.get("case_id"), {})
        if row.get("requirement") != source_row.get("manifest_expectation_draft", {}).get("requirement") or \
            row.get("classification") != source_row.get("active_spec_review_not_an_index_anchor", {}).get("classification") or \
            row.get("approved_anchor_ids") != source_row.get("approved_anchor_ids") or \
            row.get("oracle_binding", {}).get("oracle_id") != source_row.get("oracle_id"):
            problems.append(f"v1.8 row {row.get('case_id')} changes its inherited requirement/anchor/oracle mapping")
        for target in row.get("existing_behavior_targets", []):
            target_count += 1
            if target.get("execution_state") != "NOT_RUN" or \
                target.get("registration_state") != "PROPOSED_UNREGISTERED" or \
                target.get("source_presence") != "EXACT_TEST_SYMBOL_PRESENT_IN_PINNED_SOURCE":
                problems.append(f"v1.8 target {target.get('target_id')} claims execution or lacks source evidence")
            if not target.get("source_sha256") or not target.get("symbol_line"):
                problems.append(f"v1.8 target {target.get('target_id')} lacks a digest-bound source location")
            if target.get("proposed_command_not_executed") and "go test" not in target["proposed_command_not_executed"]:
                problems.append(f"v1.8 target {target.get('target_id')} has an invalid future command template")
    if target_count != 11 or overlay.get("coverage", {}).get("existing_test_targets") != 11:
        problems.append("v1.8 existing-test target count does not equal 11")
    if overlay.get("coverage", {}).get("mapped_tests_executed") is not False or \
        overlay.get("coverage", {}).get("targets_registered") != 0:
        problems.append("v1.8 overlay implies test execution or registration")

    if f"Candidate SHA-256: `{prep.sha(candidate_raw)}`" not in packet or \
        f"{prep.OVERLAY}`, SHA-256 `{prep.sha(overlay_raw)}`" not in packet or \
        f"Source snapshot: `{prep.BASE_COMMIT}`" not in packet or \
        "All target references remain proposed and unregistered." not in packet or \
        "The manifest remains 50/50 NOT_TESTED with null build hashes." not in packet:
        problems.append("v1.8 packet omits exact digests or execution/status boundaries")
    for row in rows:
        for target in row.get("existing_behavior_targets", []) if isinstance(row, dict) else []:
            if f"| {row.get('case_id')} | {row.get('classification')} | {target.get('role')} |" not in packet:
                problems.append(f"v1.8 packet omits target {target.get('target_id')}")

    if not problems:
        print("PASS: v1.8 binds 11 existing test-source references across four G/P rows; v1.7 and protected P0 artifacts remain unchanged, tests stay unrun, and all 50 cases remain NOT_TESTED.")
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
