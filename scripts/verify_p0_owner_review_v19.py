from __future__ import annotations

import json
import sys
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from scripts import prepare_p0_owner_review_v19 as prep
from scripts import verify_p0_owner_review_v18 as v18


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
    problems = v18.verify(root)
    try:
        candidate_raw = (root / prep.CANDIDATE).read_bytes()
        packet_raw = (root / prep.PACKET).read_bytes()
        overlay_raw = (root / prep.OVERLAY).read_bytes()
        candidate = parse(candidate_raw, "v1.9 candidate")
        overlay = parse(overlay_raw, "v1.9 source-target overlay")
        packet = packet_raw.decode("utf-8")
        parent_raw, parent = prep.load(root, prep.V18_CANDIDATE)
        parent_packet = (root / prep.V18_PACKET).read_bytes()
        parent_overlay = (root / prep.V18_OVERLAY).read_bytes()
        matrix_raw, matrix = prep.load(root, prep.MATRIX)
        manifest = parse((root / prep.MANIFEST).read_bytes(), "frozen P0 manifest")
        expected_outputs = prep.build_outputs(root)
    except (OSError, UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        return problems + [f"v1.9 review input is missing or invalid: {error}"]

    for relative, expected in expected_outputs.items():
        try:
            actual = (root / relative).read_bytes()
        except OSError:
            problems.append(f"v1.9 generated artifact is missing: {relative}")
            continue
        if actual != expected:
            problems.append(f"v1.9 artifact differs from exact pinned inputs: {relative}")

    if candidate.get("candidate_id") != prep.CANDIDATE_ID or candidate.get("status") != "draft_not_adopted":
        problems.append("v1.9 candidate identity or draft-only status differs")
    if candidate.get("supersedes_candidate_id") != parent.get("candidate_id") or candidate.get("parent_candidate") != {
        "candidate_id": parent.get("candidate_id"),
        "path": prep.V18_CANDIDATE,
        "sha256": prep.sha(parent_raw),
    }:
        problems.append("v1.9 candidate does not bind the exact v1.8 candidate")
    if candidate.get("parent_packet") != {"path": prep.V18_PACKET, "sha256": prep.sha(parent_packet)}:
        problems.append("v1.9 candidate does not bind the exact v1.8 packet")
    if candidate.get("source_verified_test_mapping") != parent.get("source_verified_test_mapping"):
        problems.append("v1.9 changed the inherited v1.8 source-target mapping")
    if candidate.get("baseline") != parent.get("baseline") or \
        candidate.get("owner_review_boundary") != parent.get("owner_review_boundary"):
        problems.append("v1.9 changed the inherited protected baseline or owner choices")
    if candidate.get("row_oracle_test_matrix") != parent.get("row_oracle_test_matrix") or \
        candidate.get("current_review_artifacts", {}).get("oracle") != parent.get("current_review_artifacts", {}).get("oracle") or \
        candidate.get("current_review_artifacts", {}).get("test_map") != parent.get("current_review_artifacts", {}).get("test_map"):
        problems.append("v1.9 changed the inherited matrix, oracle, or test-map digest")
    if candidate.get("current_preflight") != parent.get("current_preflight") or \
        candidate.get("row_mapping_preflight") != parent.get("row_mapping_preflight"):
        problems.append("v1.9 changed the inherited row map or preflight")
    if candidate.get("current_owner_action") != {
        "action_id": "ADOPT-P0-V1.9",
        "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.",
        "exact_digest_location": prep.PACKET,
    }:
        problems.append("v1.9 exact-digest owner adoption is not open")
    if candidate.get("source_verified_test_mapping_increment") != {
        "path": prep.OVERLAY,
        "sha256": prep.sha(overlay_raw),
        "source_snapshot_commit": prep.BASE_COMMIT,
        "selected_rows": 1,
        "existing_test_targets": 4,
        "status": "draft_not_adopted",
        "approved_anchor_ids_only": ["R-015"],
    }:
        problems.append("v1.9 source-target increment binding differs")

    predecessor = overlay.get("predecessor", {})
    if predecessor.get("candidate_id") != parent.get("candidate_id") or \
        predecessor.get("candidate_path") != prep.V18_CANDIDATE or \
        predecessor.get("candidate_sha256") != prep.sha(parent_raw) or \
        predecessor.get("packet_path") != prep.V18_PACKET or \
        predecessor.get("packet_sha256") != prep.sha(parent_packet) or \
        predecessor.get("prior_overlay_path") != prep.V18_OVERLAY or \
        predecessor.get("prior_overlay_sha256") != prep.sha(parent_overlay):
        problems.append("v1.9 overlay does not bind the exact v1.8 candidate, packet, and overlay")
    if overlay.get("source_snapshot", {}).get("commit") != prep.BASE_COMMIT:
        problems.append("v1.9 source snapshot differs from the assigned base")
    if overlay.get("row_oracle_test_matrix") != {"path": prep.MATRIX, "sha256": prep.sha(matrix_raw)}:
        problems.append("v1.9 overlay row-matrix digest differs")
    if overlay.get("protected_baseline") != {
        "requirement_index_sha256": parent["baseline"]["requirement_index_sha256"],
        "manifest_sha256": parent["baseline"]["manifest_sha256"],
        "oracle_draft_sha256": parent["current_review_artifacts"]["oracle"]["sha256"],
        "owner_choices_sha256": parent["owner_review_boundary"]["owner_choices_sha256"],
        "manifest_case_states": {"NOT_TESTED": 50},
    }:
        problems.append("v1.9 overlay protected baseline differs from v1.8")
    if overlay.get("coverage", {}).get("approved_anchor_ids") != ["R-015"] or \
        overlay.get("coverage", {}).get("classification") != "P":
        problems.append("v1.9 selected row does not use only its approved anchor/classification")
    if overlay.get("execution_boundary") != {
        "mapped_suite_executed": False,
        "provider_calls_made": False,
        "dispatch_enabled": False,
        "case_statuses": {"NOT_TESTED": 50},
    }:
        problems.append("v1.9 overlay execution boundary is not preparation-only")
    if len(manifest.get("cases", [])) != 50 or manifest.get("status") != "NOT_TESTED" or \
        any(case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None
            for case in manifest.get("cases", [])):
        problems.append("v1.9 changed the frozen 50-case status/build hashes")

    matrix_row = next((row for row in matrix.get("rows", []) if row.get("case_id") == prep.CASE_ID), {})
    row = overlay.get("row", {})
    if row.get("case_id") != prep.CASE_ID or row.get("classification") != "P" or \
        row.get("requirement") != matrix_row.get("manifest_expectation_draft", {}).get("requirement") or \
        row.get("oracle_binding", {}).get("oracle_id") != matrix_row.get("oracle_id"):
        problems.append("v1.9 SOURCE-010 row mapping differs from the inherited matrix")
    if row.get("approved_anchor_ids") != ["R-015"]:
        problems.append("v1.9 SOURCE-010 must use only the approved anchor R-015")
    if row.get("unresolved_acceptance_gap") != matrix_row.get("row_specific_open_question"):
        problems.append("v1.9 dropped or altered the existing SOURCE-010 acceptance gap")
    targets = row.get("existing_behavior_targets", [])
    expected_symbols = {item["symbol"] for item in prep.TEST_TARGETS}
    if {target.get("symbol") for target in targets if isinstance(target, dict)} != expected_symbols:
        problems.append("v1.9 overlay does not contain exactly the four reviewed SOURCE-010 support tests")
    for target in targets:
        if target.get("execution_state") != "NOT_RUN" or \
            target.get("registration_state") != "PROPOSED_UNREGISTERED" or \
            target.get("source_presence") != "EXACT_TEST_SYMBOL_PRESENT_IN_PINNED_SOURCE" or \
            not target.get("source_sha256") or not target.get("symbol_line"):
            problems.append(f"v1.9 target {target.get('target_id')} lacks exact static source evidence or claims execution")
    if overlay.get("exclusion_note") != "P0-INJECTION-003 is not included: its inherited open gap states that the existing preview test does not assert near-match recipient visibility.":
        problems.append("v1.9 exclusion of the non-covered injection row is missing")

    if f"Candidate SHA-256: `{prep.sha(candidate_raw)}`" not in packet or \
        f"Source-target overlay: `{prep.OVERLAY}`, SHA-256 `{prep.sha(overlay_raw)}`" not in packet or \
        f"Pinned source snapshot: `{prep.BASE_COMMIT}`" not in packet or \
        "All 50 cases remain NOT_TESTED with null build hashes." not in packet or \
        "No mapped suite was executed" not in packet:
        problems.append("v1.9 packet omits exact digests or protected execution/status boundaries")
    for target in targets:
        if f"| {target.get('role')} | `{target.get('package')}` | `^{target.get('symbol')}$` |" not in packet:
            problems.append(f"v1.9 packet omits target {target.get('target_id')}")

    if not problems:
        print("PASS: v1.9 adds four source-bound references for approved-anchor P0-SOURCE-010 only; v1.8 remains unchanged, the joined acceptance gap stays open, and all 50 cases remain NOT_TESTED.")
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
