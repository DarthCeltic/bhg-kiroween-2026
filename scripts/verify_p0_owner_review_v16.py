from __future__ import annotations

import hashlib
import json
import sys
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from scripts import prepare_p0_owner_review_v16 as prep
from scripts import verify_p0_owner_review_v14 as v14
from scripts import verify_p0_owner_review_v15 as v15


def sha(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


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


def _complete_target(target: Any) -> bool:
    return isinstance(target, dict) and all(
        isinstance(target.get(field), str) and target[field].strip()
        for field in ("package", "function", "focus")
    )


def validate_preflight(
    preflight: dict[str, Any], matrix: dict[str, Any], addendum: dict[str, Any], manifest: dict[str, Any]
) -> list[str]:
    problems: list[str] = []
    manifest_cases = manifest.get("cases")
    matrix_rows = matrix.get("rows")
    preflight_rows = preflight.get("rows")
    if not isinstance(manifest_cases, list) or len(manifest_cases) != 50:
        return ["preflight baseline does not contain the frozen 50-row manifest"]
    if not isinstance(matrix_rows, list) or len(matrix_rows) != 50:
        return ["preflight source matrix does not contain 50 rows"]
    if not isinstance(preflight_rows, list) or len(preflight_rows) != 50:
        return ["preflight must contain exactly one entry for every one of the 50 manifest rows"]

    manifest_ids = [case.get("case_id") for case in manifest_cases if isinstance(case, dict)]
    matrix_ids = [row.get("case_id") for row in matrix_rows if isinstance(row, dict)]
    preflight_ids = [row.get("case_id") for row in preflight_rows if isinstance(row, dict)]
    if matrix_ids != manifest_ids or preflight_ids != manifest_ids:
        problems.append("preflight row IDs/order differ from the frozen manifest and bound matrix")
    if len(set(preflight_ids)) != 50:
        problems.append("preflight contains duplicate or missing case IDs")

    overlays: dict[str, dict[str, Any]] = {}
    overlay_rows = addendum.get("rows", [])
    if not isinstance(overlay_rows, list):
        problems.append("gap-contract overlay rows are malformed")
        overlay_rows = []
    for overlay in overlay_rows:
        if not isinstance(overlay, dict) or not isinstance(overlay.get("case_id"), str):
            problems.append("gap-contract overlay has a malformed row")
            continue
        case_id = overlay["case_id"]
        if case_id in overlays:
            problems.append(f"gap-contract overlay duplicates {case_id}")
        overlays[case_id] = overlay

    matrix_by_id = {row.get("case_id"): row for row in matrix_rows if isinstance(row, dict)}
    manifest_by_id = {case.get("case_id"): case for case in manifest_cases if isinstance(case, dict)}
    calculated_states: dict[str, int] = {}
    complete_count = 0
    open_choice_count = 0
    no_anchor_count = 0
    for item in preflight_rows:
        if not isinstance(item, dict):
            problems.append("preflight contains a non-object row")
            continue
        case_id = item.get("case_id")
        source_row = matrix_by_id.get(case_id)
        manifest_case = manifest_by_id.get(case_id)
        if source_row is None or manifest_case is None:
            problems.append(f"preflight row {case_id!r} has no exact matrix/manifest row")
            continue

        manifest_record = item.get("manifest", {})
        if not isinstance(manifest_record, dict):
            problems.append(f"{case_id} manifest reference is malformed")
            manifest_record = {}
        if manifest_record != {
            "requirement": manifest_case.get("requirement"),
            "status": manifest_case.get("status"),
            "build_hash": manifest_case.get("build_hash"),
        } or manifest_case.get("status") != "NOT_TESTED" or manifest_case.get("build_hash") is not None:
            problems.append(f"{case_id} manifest status/expectation reference changed")

        overlay = overlays.get(case_id)
        expected_mapping, expected_origin = prep.mapping_for(source_row, overlay)
        mapping = item.get("test_mapping", {})
        if not isinstance(mapping, dict):
            problems.append(f"{case_id} test mapping is malformed")
            mapping = {}
        primary = mapping.get("primary")
        companions = mapping.get("companions")
        is_complete = _complete_target(primary) and isinstance(companions, list) and all(_complete_target(value) for value in companions)
        if not is_complete:
            owner = item.get("owner", {})
            if not isinstance(owner, dict):
                owner = {}
            if owner.get("row_choice_state") != "OPEN_EXACT_OWNER_CHOICE" or not isinstance(owner.get("row_choice_exact_text"), str) or not owner["row_choice_exact_text"].strip():
                problems.append(f"{case_id} has neither a complete proposed target nor an exact open owner choice")
        else:
            complete_count += 1
        if mapping.get("origin") != expected_origin or mapping.get("primary") != expected_mapping.get("primary") or \
            companions != expected_mapping.get("companion", []) or mapping.get("registration") != expected_mapping.get("registration") or \
            mapping.get("execution") != expected_mapping.get("execution"):
            problems.append(f"{case_id} effective test mapping differs from the bound matrix/overlay")
        expected_mapping_state = "PROPOSED_UNREGISTERED" if is_complete else "MAPPING_INCOMPLETE"
        if mapping.get("complete") is not is_complete or mapping.get("state") != expected_mapping_state:
            problems.append(f"{case_id} mapping completeness state is inconsistent")
        if mapping.get("registration") != "PROPOSED_UNREGISTERED" or mapping.get("execution") != "BLOCKED_UNTIL_EXACT_PACKET_ADOPTION_AND_PREFLIGHT":
            problems.append(f"{case_id} mapped test is registered or not explicitly blocked")

        owner = item.get("owner", {})
        if not isinstance(owner, dict):
            problems.append(f"{case_id} owner record is malformed")
            owner = {}
        expected_choice = source_row.get("owner_choice_open")
        overlay_choice = overlay.get("existing_owner_choice_open") if overlay else None
        if overlay is not None and overlay_choice != expected_choice:
            problems.append(f"{case_id} owner-choice source differs between matrix and overlay")
        if isinstance(expected_choice, str) and expected_choice.strip():
            open_choice_count += 1
            if owner.get("row_choice_state") != "OPEN_EXACT_OWNER_CHOICE" or owner.get("row_choice_exact_text") != expected_choice:
                problems.append(f"{case_id} exact owner choice was omitted or changed")
            expected_state = "MAPPED_WITH_OPEN_OWNER_CHOICE" if is_complete else "OWNER_CHOICE_REQUIRED_BEFORE_MAPPING"
        else:
            if owner.get("row_choice_state") != "NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED" or owner.get("row_choice_exact_text") is not None:
                problems.append(f"{case_id} invents or misstates a row-specific owner choice")
            expected_state = "MAPPED_AWAITING_PACKET_ADOPTION" if is_complete else "BLOCKED_UNMAPPED_WITHOUT_OWNER_CHOICE"
        if owner.get("row_action_state") != source_row.get("owner_action_state") or owner.get("row_action_now") != source_row.get("owner_action_now"):
            problems.append(f"{case_id} owner action differs from the bound row record")
        if owner.get("engineering_open_question") != source_row.get("row_specific_open_question"):
            problems.append(f"{case_id} engineering open question differs from the bound row record")
        expected_open_action = overlay.get("open_action") if overlay else None
        if owner.get("gap_overlay_open_action") != expected_open_action:
            problems.append(f"{case_id} gap-contract open action differs from the exact overlay")
        if item.get("preflight_state") != expected_state:
            problems.append(f"{case_id} preflight row state differs")
        calculated_states[expected_state] = calculated_states.get(expected_state, 0) + 1

        proof = item.get("requirement_and_proof_boundary", {})
        if not isinstance(proof, dict):
            problems.append(f"{case_id} proof-boundary record is malformed")
            proof = {}
        spec = source_row.get("active_spec_review_not_an_index_anchor", {})
        anchor_ids = source_row.get("approved_anchor_ids", [])
        if proof.get("active_spec_classification") != spec.get("classification") or \
            proof.get("active_spec_locators") != spec.get("locators") or \
            proof.get("active_spec_test_oracle_locator") != spec.get("test_oracle_locator") or \
            proof.get("approved_anchor_ids") != anchor_ids or \
            proof.get("approved_anchor_statement") != source_row.get("approved_anchor_statement") or \
            proof.get("crosswalk_anchor_status") != source_row.get("crosswalk_anchor_status_not_promoted") or \
            proof.get("direct_anchor_statement") != source_row.get("direct_approved_anchor_statement"):
            problems.append(f"{case_id} requirement/proof-boundary references differ from the bound row")
        if proof.get("boundary") != "Anchor/spec references define the proposed obligation; they do not establish implementation or acceptance.":
            problems.append(f"{case_id} proof boundary overstates evidence")
        if not anchor_ids:
            no_anchor_count += 1

        expected_oracle = {
            "oracle_id": source_row.get("oracle_id"),
            "synthetic_test_draft": source_row.get("synthetic_test_draft"),
            "independent_expected_result": source_row.get("independent_expected_oracle"),
            "target_focus": source_row.get("oracle_target_focus"),
        }
        if item.get("oracle") != expected_oracle or not all(expected_oracle.values()):
            problems.append(f"{case_id} independent oracle/test draft mapping is missing or differs")

    expected_coverage = {
        "manifest_rows": 50,
        "preflight_rows": 50,
        "effective_mapping_complete_rows": complete_count,
        "rows_with_exact_open_owner_choice": open_choice_count,
        "rows_without_direct_approved_anchor": no_anchor_count,
        "row_states": dict(sorted(calculated_states.items())),
    }
    if preflight.get("coverage") != expected_coverage:
        problems.append("preflight coverage counts do not reconcile with row entries")
    if preflight.get("execution_boundary") != {
        "mapped_tests_registered": False,
        "mapped_suite_executed": False,
        "provider_calls_made": False,
        "dispatch_enabled": False,
        "case_statuses": {"NOT_TESTED": 50},
        "preflight_kind": "ROW_MAPPING_AND_OWNER_ACTION_INVENTORY_ONLY",
        "product_acceptance_preflight": "NOT_PERFORMED",
    }:
        problems.append("preflight execution boundary is not strictly preparation-only")
    if preflight.get("status") != "draft_not_adopted" or preflight.get("statement") != (
        "Every frozen row has an explicit effective proposed oracle/test target or its exact open row-specific owner choice. "
        "Mapping completeness is planning evidence only; no mapped test is registered or run, and no row is qualified."
    ):
        problems.append("preflight status or claim boundary differs")

    actions = preflight.get("owner_actions_open", [])
    if not isinstance(actions, list):
        problems.append("preflight global owner actions are malformed")
        actions = []
    action_by_id = {action.get("action_id"): action for action in actions if isinstance(action, dict)}
    expected_action_ids = {"ADOPT-P0-V1.6", "MODEL-ORACLE-ADOPTION", "PRIVACY-002-CHECKPOINT", "OFFLINE-002-THRESHOLDS"}
    if len(action_by_id) != len(actions) or set(action_by_id) != expected_action_ids:
        problems.append("preflight omits or invents a global owner action")
    if action_by_id.get("ADOPT-P0-V1.6", {}).get("state") != "OPEN_OWNER_ACTION" or \
        action_by_id.get("MODEL-ORACLE-ADOPTION", {}).get("state") != "NOT_REVIEWED" or \
        action_by_id.get("PRIVACY-002-CHECKPOINT", {}).get("state") != "DEFERRED_OPEN_CHOICE" or \
        action_by_id.get("OFFLINE-002-THRESHOLDS", {}).get("state") != "POLICY_PACKET_NOT_PREPARED":
        problems.append("preflight global owner-action states were closed or promoted")
    return problems


def verify(root: Path = ROOT) -> list[str]:
    # v1.4 artifacts remain verifiable as history; only the current candidate
    # owns the active Workbench binding, which is checked by the current review.
    problems = v14.verify(root, check_workbench=False) + v15.verify(root)
    try:
        candidate_raw = (root / prep.CANDIDATE).read_bytes()
        preflight_raw = (root / prep.PREFLIGHT).read_bytes()
        packet_raw = (root / prep.PACKET).read_bytes()
        v15_candidate_raw, _ = prep.load(root, prep.V15_CANDIDATE)
        matrix_raw, matrix = prep.load(root, prep.V15_MATRIX)
        _, addendum = prep.load(root, prep.V15_GAP_CONTRACTS)
        _, manifest = prep.load(root, v15.prep.MANIFEST)
        candidate = parse(candidate_raw, "v1.6 candidate")
        preflight = parse(preflight_raw, "v1.6 row preflight")
        packet = packet_raw.decode("utf-8")
    except (OSError, UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        return problems + [f"v1.6 review input is missing or invalid: {error}"]

    problems.extend(validate_preflight(preflight, matrix, addendum, manifest))
    expected_outputs = prep.build_outputs(root)
    for relative, expected_raw in expected_outputs.items():
        try:
            actual = (root / relative).read_bytes()
        except OSError:
            problems.append(f"v1.6 generated artifact is missing: {relative}")
            continue
        if actual != expected_raw:
            problems.append(f"v1.6 artifact differs from its exact bound inputs: {relative}")

    v15_candidate = parse(v15_candidate_raw, "v1.5 parent candidate")
    expected_parent = {
        "candidate_id": v15_candidate.get("candidate_id"),
        "path": prep.V15_CANDIDATE,
        "sha256": sha(v15_candidate_raw),
    }
    if candidate.get("candidate_id") != prep.CANDIDATE_ID or candidate.get("status") != "draft_not_adopted":
        problems.append("v1.6 candidate ID or draft-only status differs")
    if candidate.get("parent_candidate") != expected_parent or candidate.get("supersedes_candidate_id") != v15_candidate.get("candidate_id"):
        problems.append("v1.6 candidate does not bind exact v1.5 predecessor")
    if candidate.get("baseline") != v15_candidate.get("baseline") or candidate.get("owner_review_boundary") != v15_candidate.get("owner_review_boundary"):
        problems.append("v1.6 candidate changed the protected baseline or owner choices")
    if candidate.get("current_preflight") != v15_candidate.get("current_preflight"):
        problems.append("v1.6 candidate replaced inherited product-acceptance preflight")
    preflight_coverage = preflight.get("coverage", {})
    if not isinstance(preflight_coverage, dict):
        preflight_coverage = {}
    if candidate.get("row_mapping_preflight") != {
        "path": prep.PREFLIGHT,
        "sha256": sha(preflight_raw),
        "row_count": 50,
        "mapped_count": preflight_coverage.get("effective_mapping_complete_rows"),
        "status": "draft_not_adopted",
    }:
        problems.append("v1.6 candidate row-preflight binding differs")
    if f"Candidate SHA-256: `{sha(candidate_raw)}`" not in packet or \
        f"`{prep.PREFLIGHT}`, SHA-256 `{sha(preflight_raw)}`" not in packet or \
        "Every manifest case remains NOT_TESTED with a null build hash." not in packet or \
        "no mapped test was registered or run" not in packet:
        problems.append("v1.6 packet omits exact hash or non-execution boundary")
    for row in preflight.get("rows", []):
        case_id = row.get("case_id") if isinstance(row, dict) else None
        if not isinstance(case_id, str) or f"| {case_id} |" not in packet:
            problems.append(f"v1.6 packet omits row {case_id!r}")
    if not problems:
        print("PASS: v1.6 binds all 50 effective oracle/test mappings and exact owner-choice states; protected inputs and NOT_TESTED/unregistered/unrun boundaries hold.")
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
