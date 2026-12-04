from __future__ import annotations

import json
import sys
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from scripts import prepare_p0_owner_review_v20 as prep
from scripts import verify_p0_owner_review_v19 as v19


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
    problems = v19.verify(root)
    try:
        candidate_raw = (root / prep.CANDIDATE).read_bytes()
        packet_raw = (root / prep.PACKET).read_bytes()
        overlay_raw = (root / prep.OVERLAY).read_bytes()
        candidate = parse(candidate_raw, "v2.0 candidate")
        overlay = parse(overlay_raw, "v1.2 joined-history overlay")
        packet = packet_raw.decode("utf-8")
        parent_raw, parent = prep.load(root, prep.V19_CANDIDATE)
        parent_packet = (root / prep.V19_PACKET).read_bytes()
        v11_raw = (root / prep.V11_OVERLAY).read_bytes()
        matrix_raw, matrix = prep.load(root, prep.MATRIX)
        manifest = parse((root / prep.MANIFEST).read_bytes(), "frozen P0 manifest")
        generated = prep.build_outputs(root)
    except (OSError, UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        return problems + [f"v2.0 review input is missing or invalid: {error}"]

    for relative, expected in generated.items():
        try:
            actual = (root / relative).read_bytes()
        except OSError:
            problems.append(f"v2.0 generated artifact is missing: {relative}")
            continue
        if actual != expected:
            problems.append(f"v2.0 artifact differs from exact pinned inputs: {relative}")

    if candidate.get("candidate_id") != prep.CANDIDATE_ID or candidate.get("status") != "draft_not_adopted":
        problems.append("v2.0 candidate identity or draft-only status differs")
    if candidate.get("supersedes_candidate_id") != parent.get("candidate_id") or candidate.get("parent_candidate") != {
        "candidate_id": parent.get("candidate_id"),
        "path": prep.V19_CANDIDATE,
        "sha256": prep.sha(parent_raw),
    }:
        problems.append("v2.0 does not bind the exact v1.9 predecessor candidate")
    if candidate.get("parent_packet") != {"path": prep.V19_PACKET, "sha256": prep.sha(parent_packet)}:
        problems.append("v2.0 does not bind the exact v1.9 predecessor packet")
    if candidate.get("baseline") != parent.get("baseline") or \
        candidate.get("owner_review_boundary") != parent.get("owner_review_boundary"):
        problems.append("v2.0 changed the protected baseline or owner choices")
    for field in ("row_oracle_test_matrix", "current_review_artifacts", "current_preflight", "row_mapping_preflight",
                  "source_verified_test_mapping", "source_verified_test_mapping_increment"):
        if candidate.get(field) != parent.get(field):
            problems.append(f"v2.0 changed inherited field {field}")
    if candidate.get("source_verified_test_mapping_increment_v1_2") != {
        "path": prep.OVERLAY,
        "sha256": prep.sha(overlay_raw),
        "source_snapshot_commit": prep.BASE_COMMIT,
        "selected_rows": 1,
        "existing_test_targets": 1,
        "status": "draft_not_adopted",
        "approved_anchor_ids_only": ["R-015"],
    }:
        problems.append("v2.0 source-target increment is not digest-bound to the exact one-row overlay")
    if candidate.get("current_owner_action") != {
        "action_id": "ADOPT-P0-V2.0",
        "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.",
        "exact_digest_location": prep.PACKET,
    }:
        problems.append("v2.0 exact-digest owner adoption is not open")
    if candidate.get("owner_review_boundary", {}).get("status") != "OPEN_NOT_ADOPTED" or \
        candidate.get("owner_review_boundary", {}).get("settled_owner_choices") != "PRESERVED_UNCHANGED":
        problems.append("v2.0 changed owner adoption/choice status")

    predecessor = overlay.get("predecessor", {})
    if predecessor.get("candidate_id") != parent.get("candidate_id") or \
        predecessor.get("candidate_path") != prep.V19_CANDIDATE or \
        predecessor.get("candidate_sha256") != prep.sha(parent_raw) or \
        predecessor.get("packet_path") != prep.V19_PACKET or \
        predecessor.get("packet_sha256") != prep.sha(parent_packet) or \
        predecessor.get("prior_overlay_path") != prep.V11_OVERLAY or \
        predecessor.get("prior_overlay_sha256") != prep.sha(v11_raw):
        problems.append("v1.2 overlay does not bind the exact v1.9 candidate, packet, and v1.1 overlay")
    if overlay.get("source_snapshot", {}).get("commit") != prep.BASE_COMMIT:
        problems.append("v1.2 source snapshot differs from the assigned integration head")
    if overlay.get("row_oracle_test_matrix") != {"path": prep.MATRIX, "sha256": prep.sha(matrix_raw)}:
        problems.append("v1.2 overlay changed or misbound the inherited matrix")
    if overlay.get("coverage", {}).get("approved_anchor_ids") != ["R-015"] or \
        overlay.get("row", {}).get("approved_anchor_ids") != ["R-015"]:
        problems.append("v1.2 overlay uses an unapproved or additional anchor")
    if overlay.get("execution_boundary") != {
        "mapped_suite_executed": False,
        "provider_calls_made": False,
        "dispatch_enabled": False,
        "case_statuses": {"NOT_TESTED": 50},
    }:
        problems.append("v1.2 execution boundary is not preparation-only")
    if len(manifest.get("cases", [])) != 50 or manifest.get("status") != "NOT_TESTED" or \
        any(case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None
            for case in manifest.get("cases", [])):
        problems.append("v2.0 changed the frozen 50-case status/build hashes")

    row = overlay.get("row", {})
    matrix_row = next((item for item in matrix.get("rows", []) if item.get("case_id") == prep.CASE_ID), {})
    target = row.get("joined_bytes_assertion_history_target", {})
    expected_source = prep.inspect_source(prep.TEST_TARGET["source_file"], prep.TEST_TARGET["symbol"], prep.TEST_TARGET["package"])
    if row.get("case_id") != prep.CASE_ID or row.get("classification") != "P" or \
        row.get("requirement") != matrix_row.get("manifest_expectation_draft", {}).get("requirement") or \
        row.get("oracle_binding", {}).get("oracle_id") != matrix_row.get("oracle_id"):
        problems.append("v1.2 row mapping differs from the inherited P0-SOURCE-010 matrix row")
    for field, expected in prep.TEST_TARGET.items():
        if target.get(field) != expected:
            problems.append(f"v1.2 joined-history target field {field} differs")
    for field, expected in expected_source.items():
        if target.get(field) != expected:
            problems.append(f"v1.2 target source evidence field {field} differs")
    if target.get("target_id") != f"{prep.CASE_ID}:joined-bytes-assertion-history:existing-support-test" or \
        target.get("target_kind") != "existing_synthetic_behavior_test" or \
        target.get("execution_state") != "NOT_RUN" or \
        target.get("registration_state") != "PROPOSED_UNREGISTERED":
        problems.append("v1.2 target is missing, registered, or claims execution")
    if row.get("engineering_gap_addressed", "").strip() == "" or \
        row.get("remaining_acceptance_limit", "").find("in-memory") < 0 or \
        row.get("owner_choice_state") != "INHERITED_UNCHANGED":
        problems.append("v1.2 lacks the exact gap delta, residual boundary, or inherited owner-choice state")
    if row.get("prior_v1_9_gap") != matrix_row.get("row_specific_open_question"):
        problems.append("v1.2 fails to preserve the exact v1.9/matrix gap text as history")

    if f"Candidate SHA-256: `{prep.sha(candidate_raw)}`" not in packet or \
        f"Joined-behavior overlay: `{prep.OVERLAY}`, SHA-256 `{prep.sha(overlay_raw)}`" not in packet or \
        f"Pinned source snapshot: `{prep.BASE_COMMIT}`" not in packet or \
        "All 50 cases remain NOT_TESTED with null build hashes." not in packet or \
        "No mapped P0 suite was run" not in packet or \
        "P0 packet adoption and separate model-oracle adoption remain open." not in packet:
        problems.append("v2.0 packet omits exact digests or protected status/adoption boundaries")
    for field in ("source_sha256", "symbol", "source_file", "symbol_line"):
        if str(target.get(field)) not in packet:
            problems.append(f"v2.0 packet omits target evidence field {field}")

    if not problems:
        print("PASS: v2.0 adds one approved-anchor R-015 source target for joined synthetic bytes/assertion history; v1.9 and frozen inputs remain unchanged, no mapped P0 test ran, and all 50 cases remain NOT_TESTED.")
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
