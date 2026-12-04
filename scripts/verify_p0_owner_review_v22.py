from __future__ import annotations

import sys
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from scripts import prepare_p0_owner_review_v21 as v21
from scripts import prepare_p0_owner_review_v22 as prep
from scripts import verify_p0_owner_review_v21 as verify_v21


def verify(root: Path = ROOT) -> list[str]:
    problems = verify_v21.verify(root)
    try:
        candidate_raw = (root / prep.CANDIDATE).read_bytes()
        packet_raw = (root / prep.PACKET).read_bytes()
        overlay_raw = (root / prep.OVERLAY).read_bytes()
        candidate = prep.parse(candidate_raw, "v2.2 candidate")
        packet = packet_raw.decode("utf-8")
        overlay = prep.parse(overlay_raw, "v1.4 overlay")
        parent_raw, parent = prep.load(root, prep.V21_CANDIDATE)
        parent_packet = (root / prep.V21_PACKET).read_bytes()
        v13_raw = (root / prep.V13_OVERLAY).read_bytes()
        matrix_raw, matrix = prep.load(root, prep.MATRIX)
        manifest = prep.parse((root / prep.MANIFEST).read_bytes(), "frozen manifest")
        generated = prep.build_outputs(root)
        source_audit = prep.inspect_source(prep.SOURCE_FILE, prep.RELATED_TEST)
    except (OSError, UnicodeDecodeError, ValueError) as error:
        return problems + [f"v2.2 review input is missing or invalid: {error}"]

    for relative, expected in generated.items():
        try:
            actual = (root / relative).read_bytes()
        except OSError:
            problems.append(f"v2.2 artifact is missing: {relative}")
            continue
        if actual != expected:
            problems.append(f"v2.2 artifact differs from exact pinned inputs: {relative}")

    if candidate.get("candidate_id") != prep.CANDIDATE_ID or candidate.get("status") != "draft_not_adopted":
        problems.append("v2.2 candidate identity or draft-only status differs")
    if candidate.get("supersedes_candidate_id") != parent.get("candidate_id") or candidate.get("parent_candidate") != {
        "candidate_id": parent.get("candidate_id"), "path": prep.V21_CANDIDATE, "sha256": prep.sha(parent_raw),
    }:
        problems.append("v2.2 does not bind the exact v2.1 predecessor candidate")
    if candidate.get("parent_packet") != {"path": prep.V21_PACKET, "sha256": prep.sha(parent_packet)}:
        problems.append("v2.2 does not bind the exact v2.1 predecessor packet")
    if candidate.get("baseline") != parent.get("baseline") or \
        candidate.get("owner_review_boundary") != parent.get("owner_review_boundary"):
        problems.append("v2.2 changed the protected baseline or owner choices")
    inherited = ("row_oracle_test_matrix", "current_review_artifacts", "current_preflight", "row_mapping_preflight",
                 "source_verified_test_mapping", "source_verified_test_mapping_increment",
                 "source_verified_test_mapping_increment_v1_2", "source_verified_test_mapping_increment_v1_3")
    for field in inherited:
        if candidate.get(field) != parent.get(field):
            problems.append(f"v2.2 changed inherited field {field}")
    if candidate.get("source_verified_test_mapping_increment_v1_4") != {
        "path": prep.OVERLAY, "sha256": prep.sha(overlay_raw), "source_snapshot_commit": prep.V21_COMMIT,
        "selected_rows": 1, "related_partial_tests": 1, "unimplemented_test_drafts": 1,
        "status": "draft_not_adopted", "approved_anchor_ids_only": ["R-015"],
    }:
        problems.append("v2.2 increment is not digest-bound to the exact R-015 one-row overlay")
    if candidate.get("current_owner_action") != {
        "action_id": "ADOPT-P0-V2.2", "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.", "exact_digest_location": prep.PACKET,
    }:
        problems.append("v2.2 exact-digest adoption remains open")

    predecessor = overlay.get("predecessor", {})
    if predecessor.get("candidate_id") != parent.get("candidate_id") or \
        predecessor.get("candidate_path") != prep.V21_CANDIDATE or \
        predecessor.get("candidate_sha256") != prep.sha(parent_raw) or \
        predecessor.get("packet_path") != prep.V21_PACKET or \
        predecessor.get("packet_sha256") != prep.sha(parent_packet) or \
        predecessor.get("prior_overlay_path") != prep.V13_OVERLAY or \
        predecessor.get("prior_overlay_sha256") != prep.sha(v13_raw):
        problems.append("v1.4 overlay does not bind the exact v2.1 candidate, packet, and v1.3 overlay")
    if overlay.get("source_snapshot", {}).get("commit") != prep.V21_COMMIT or \
        overlay.get("row_oracle_test_matrix") != {"path": prep.MATRIX, "sha256": prep.sha(matrix_raw)}:
        problems.append("v1.4 overlay source snapshot or matrix binding differs")
    if overlay.get("coverage", {}).get("approved_anchor_ids") != ["R-015"] or \
        overlay.get("row", {}).get("approved_anchor_ids") != ["R-015"]:
        problems.append("v1.4 overlay uses an unapproved or additional anchor")
    if overlay.get("execution_boundary") != {
        "mapped_suite_executed": False, "provider_calls_made": False,
        "dispatch_enabled": False, "case_statuses": {"NOT_TESTED": 50},
    }:
        problems.append("v1.4 overlay is not preparation-only")
    if len(manifest.get("cases", [])) != 50 or manifest.get("status") != "NOT_TESTED" or \
        any(case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None for case in manifest.get("cases", [])):
        problems.append("v2.2 changed the frozen 50-row manifest status/build hashes")

    row = overlay.get("row", {})
    matrix_row = next((item for item in matrix.get("rows", []) if item.get("case_id") == prep.CASE_ID), {})
    related = row.get("related_partial_test_audit", {})
    draft = row.get("unimplemented_test_draft", {})
    for field, expected in source_audit.items():
        if related.get(field) != expected:
            problems.append(f"v1.4 related-test source audit field {field} differs")
    if row.get("case_id") != prep.CASE_ID or row.get("classification") != "A" or \
        row.get("requirement") != matrix_row.get("manifest_expectation_draft", {}).get("requirement") or \
        row.get("oracle_binding", {}).get("oracle_id") != matrix_row.get("oracle_id") or \
        row.get("remaining_acceptance_gap") != matrix_row.get("row_specific_open_question"):
        problems.append("v1.4 row mapping or open gap differs from inherited SOURCE-001 matrix")
    if row.get("existing_exact_oracle_found") is not False or row.get("owner_choice_state") != "INHERITED_UNCHANGED":
        problems.append("v1.4 falsely claims an existing full oracle or changes owner-choice state")
    expected_draft = {
        "target_id": f"{prep.CASE_ID}:independent-corrupted-byte-oracle:proposed-unimplemented-test",
        "target_kind": "unimplemented_acceptance_test_draft", "package": "./internal/evidence",
        "planned_source_file": prep.PROPOSED_FILE, "symbol": prep.PROPOSED_TEST,
        "implementation_state": "NOT_IMPLEMENTED", "registration_state": "PROPOSED_UNREGISTERED",
        "execution_state": "NOT_RUN",
        "proposed_command_not_executed": f"go test ./internal/evidence -run '^{prep.PROPOSED_TEST}$' -count=1",
    }
    for field, expected in expected_draft.items():
        if draft.get(field) != expected:
            problems.append(f"v1.4 proposed test draft field {field} differs")
    if (root / prep.PROPOSED_FILE).exists() or draft.get("implementation_seam_open", "").strip() == "":
        problems.append("v1.4 test draft must remain unimplemented and state its missing importer seam")
    contract = " ".join(draft.get("oracle_contract", []))
    for phrase in ("independently compute H0", "altered array with the expected prior digest H0",
                   "byte-compare the exact original", "altered-array digest"):
        if phrase not in contract:
            problems.append(f"v1.4 unimplemented oracle contract omits {phrase!r}")

    packet_checks = (f"Candidate SHA-256: `{prep.sha(candidate_raw)}`",
                     f"Source-target overlay: `{prep.OVERLAY}`, SHA-256 `{prep.sha(overlay_raw)}`",
                     f"Pinned source snapshot: `{prep.V21_COMMIT}`",
                     "UNIMPLEMENTED; not registered or run", "All 50 cases remain NOT_TESTED with null build hashes.",
                     "The mapped suite was not run", "R-015 remains the only anchor.")
    if any(value not in packet for value in packet_checks):
        problems.append("v2.2 packet omits exact digest, unimplemented status, anchor, or P0 boundary")
    for value in (prep.RELATED_TEST, related.get("source_sha256", ""), prep.PROPOSED_TEST,
                  "original and altered byte arrays", "implementation needs an explicit synthetic candidate-boundary contract"):
        if not value or value not in packet:
            problems.append(f"v2.2 packet omits audit/contract detail {value!r}")

    if not problems:
        print("PASS: v2.2 records one R-015-bound partial source test and a clearly unimplemented P0-SOURCE-001 corruption/original-byte oracle draft; frozen inputs stay unchanged and all 50 rows remain NOT_TESTED.")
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
