from __future__ import annotations

import copy
import hashlib
import json
import sys
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from scripts import prepare_p0_owner_review_v15 as v15

P0 = "docs/evidence/p0"
V15_CANDIDATE = v15.CANDIDATE
V15_PACKET = v15.PACKET
V15_MATRIX = v15.MATRIX
V15_GAP_CONTRACTS = v15.ADD
PREFLIGHT = f"{P0}/2026-11-06-p0-row-mapping-preflight-v1.0.json"
CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v1.6.json"
PACKET = f"{P0}/2026-11-06-owner-review-packet-v1.6.md"
CANDIDATE_ID = "bhg.p0-owner-review.v1.6"
PREFLIGHT_ID = "bhg.p0-row-mapping-preflight.v1.0"


def sha(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def dump(value: Any) -> bytes:
    return (json.dumps(value, ensure_ascii=False, indent=2) + "\n").encode("utf-8")


def _unique_pairs(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    result: dict[str, Any] = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"duplicate JSON key {key!r}")
        result[key] = value
    return result


def load(root: Path, relative: str) -> tuple[bytes, dict[str, Any]]:
    raw = (root / relative).read_bytes()
    value = json.loads(raw.decode("utf-8"), object_pairs_hook=_unique_pairs)
    if not isinstance(value, dict):
        raise ValueError(f"{relative} must be a JSON object")
    return raw, value


def mapping_for(row: dict[str, Any], overlay: dict[str, Any] | None) -> tuple[dict[str, Any], str]:
    if overlay is not None:
        mapping = overlay.get("proposed_test_mapping")
        return (mapping if isinstance(mapping, dict) else {}), "v1.5_gap_contract_overlay"
    target = row.get("proposed_test_target")
    return {
        "primary": target if isinstance(target, dict) else {},
        "companion": [],
        "registration": "PROPOSED_UNREGISTERED",
        "execution": "BLOCKED_UNTIL_EXACT_PACKET_ADOPTION_AND_PREFLIGHT",
    }, "v1.5_row_matrix"


def build_preflight(root: Path = ROOT) -> bytes:
    v15_candidate_raw, v15_candidate = load(root, V15_CANDIDATE)
    matrix_raw, matrix = load(root, V15_MATRIX)
    gap_raw, gap_contracts = load(root, V15_GAP_CONTRACTS)
    manifest_raw, manifest = load(root, v15.MANIFEST)
    index_raw = (root / v15.INDEX).read_bytes()
    choices_raw = (root / v15.CHOICES).read_bytes()

    overlay_rows = {row.get("case_id"): row for row in gap_contracts.get("rows", []) if isinstance(row, dict)}
    manifest_cases = manifest.get("cases", [])
    manifest_by_id = {case.get("case_id"): case for case in manifest_cases if isinstance(case, dict)}
    rows: list[dict[str, Any]] = []
    for ordinal, matrix_row in enumerate(matrix.get("rows", []), start=1):
        case_id = matrix_row.get("case_id")
        manifest_case = manifest_by_id.get(case_id, {})
        overlay = overlay_rows.get(case_id)
        mapping, mapping_origin = mapping_for(matrix_row, overlay)
        primary = mapping.get("primary") if isinstance(mapping, dict) else None
        companions = mapping.get("companion", []) if isinstance(mapping, dict) else []
        if not isinstance(primary, dict):
            primary = {}
        if not isinstance(companions, list):
            companions = []

        choice = matrix_row.get("owner_choice_open")
        overlay_choice = overlay.get("existing_owner_choice_open") if overlay else None
        if overlay is not None and overlay_choice != choice:
            choice_state = "SOURCE_CONFLICT"
            choice_text = {"matrix": choice, "overlay": overlay_choice}
        elif isinstance(choice, str) and choice.strip():
            choice_state = "OPEN_EXACT_OWNER_CHOICE"
            choice_text = choice
        else:
            choice_state = "NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED"
            choice_text = None

        complete_primary = all(isinstance(primary.get(field), str) and primary[field].strip()
                               for field in ("package", "function", "focus"))
        complete_companions = all(
            isinstance(companion, dict) and all(
                isinstance(companion.get(field), str) and companion[field].strip()
                for field in ("package", "function", "focus")
            )
            for companion in companions
        )
        mapping_complete = complete_primary and complete_companions
        if mapping_complete:
            row_state = "MAPPED_WITH_OPEN_OWNER_CHOICE" if choice_state == "OPEN_EXACT_OWNER_CHOICE" else "MAPPED_AWAITING_PACKET_ADOPTION"
        elif choice_state == "OPEN_EXACT_OWNER_CHOICE":
            row_state = "OWNER_CHOICE_REQUIRED_BEFORE_MAPPING"
        else:
            row_state = "BLOCKED_UNMAPPED_WITHOUT_OWNER_CHOICE"

        active_spec = matrix_row.get("active_spec_review_not_an_index_anchor", {})
        approved_ids = matrix_row.get("approved_anchor_ids", [])
        if not isinstance(approved_ids, list):
            approved_ids = []
        mapping_record = {
            "origin": mapping_origin,
            "primary": primary,
            "companions": companions,
            "complete": mapping_complete,
            "registration": mapping.get("registration") if isinstance(mapping, dict) else None,
            "execution": mapping.get("execution") if isinstance(mapping, dict) else None,
            "state": "PROPOSED_UNREGISTERED" if mapping_complete else "MAPPING_INCOMPLETE",
        }
        rows.append({
            "ordinal": ordinal,
            "case_id": case_id,
            "manifest": {
                "requirement": manifest_case.get("requirement"),
                "status": manifest_case.get("status"),
                "build_hash": manifest_case.get("build_hash"),
            },
            "requirement_and_proof_boundary": {
                "active_spec_classification": active_spec.get("classification"),
                "active_spec_locators": active_spec.get("locators"),
                "active_spec_test_oracle_locator": active_spec.get("test_oracle_locator"),
                "approved_anchor_ids": approved_ids,
                "approved_anchor_statement": matrix_row.get("approved_anchor_statement"),
                "crosswalk_anchor_status": matrix_row.get("crosswalk_anchor_status_not_promoted"),
                "direct_anchor_statement": matrix_row.get("direct_approved_anchor_statement"),
                "boundary": "Anchor/spec references define the proposed obligation; they do not establish implementation or acceptance.",
            },
            "oracle": {
                "oracle_id": matrix_row.get("oracle_id"),
                "synthetic_test_draft": matrix_row.get("synthetic_test_draft"),
                "independent_expected_result": matrix_row.get("independent_expected_oracle"),
                "target_focus": matrix_row.get("oracle_target_focus"),
            },
            "test_mapping": mapping_record,
            "owner": {
                "row_choice_state": choice_state,
                "row_choice_exact_text": choice_text,
                "row_action_state": matrix_row.get("owner_action_state"),
                "row_action_now": matrix_row.get("owner_action_now"),
                "engineering_open_question": matrix_row.get("row_specific_open_question"),
                "gap_overlay_open_action": overlay.get("open_action") if overlay else None,
            },
            "preflight_state": row_state,
        })

    v15_open_actions = [row for row in gap_contracts.get("owner_actions", []) if isinstance(row, dict)]
    privacy_choice = next((row.get("existing_owner_choice_open") for row in gap_contracts.get("rows", [])
                           if isinstance(row, dict) and row.get("case_id") == "P0-PRIVACY-002"), None)
    owner_actions = [
        {
            "action_id": "ADOPT-P0-V1.6",
            "state": "OPEN_OWNER_ACTION",
            "required_before": "Register or run any mapped P0 test.",
            "exact_input": "Review the candidate SHA-256 printed in the bound v1.6 packet and adopt only that exact digest.",
        },
        {
            "action_id": "MODEL-ORACLE-ADOPTION",
            "state": "NOT_REVIEWED",
            "required_before": "Controlled model qualification runs.",
            "artifact_path": v15_candidate.get("owner_review_boundary", {}).get("model_oracle_packet_path"),
            "artifact_sha256": v15_candidate.get("owner_review_boundary", {}).get("model_oracle_packet_sha256"),
            "corpus_path": v15_candidate.get("owner_review_boundary", {}).get("model_oracle_corpus_path"),
            "corpus_sha256": v15_candidate.get("owner_review_boundary", {}).get("model_oracle_corpus_sha256"),
        },
        {
            "action_id": "PRIVACY-002-CHECKPOINT",
            "state": "DEFERRED_OPEN_CHOICE",
            "required_before": "Any remote monotonic checkpoint is connected.",
            "exact_choice_text": privacy_choice,
            "options": ["local-only checkpoint", "device checkpoint plus opt-in remote monotonic witness"],
        },
        {
            "action_id": "OFFLINE-002-THRESHOLDS",
            "state": "POLICY_PACKET_NOT_PREPARED",
            "required_before": "Controlled model qualification repetitions.",
            "exact_input": "Prepare a model-qualification policy naming the accuracy/latency/resource thresholds, denominators, sampling windows, and unavailable-sample handling; present its exact digest for owner adoption before runs.",
        },
    ]
    # Keep existing v1.5 owner actions visible as historical references. The
    # v1.6 preflight adds the new exact adoption action without changing them.
    inherited_actions = [{"action_id": row.get("action_id"), "description": row.get("description"), "required": row.get("required")}
                        for row in v15_open_actions]
    preflight = {
        "schema_version": "bhg.p0-row-mapping-preflight.v1",
        "preflight_id": PREFLIGHT_ID,
        "status": "draft_not_adopted",
        "candidate_context": {
            "candidate_id": v15_candidate.get("candidate_id"),
            "candidate_path": V15_CANDIDATE,
            "candidate_sha256": sha(v15_candidate_raw),
            "matrix_path": V15_MATRIX,
            "matrix_sha256": sha(matrix_raw),
            "gap_contracts_path": V15_GAP_CONTRACTS,
            "gap_contracts_sha256": sha(gap_raw),
        },
        "protected_baseline": {
            "manifest_path": v15.MANIFEST,
            "manifest_sha256": sha(manifest_raw),
            "manifest_case_count": 50,
            "manifest_status": "NOT_TESTED",
            "requirement_index_path": v15.INDEX,
            "requirement_index_sha256": sha(index_raw),
            "requirement_index_status": "ADOPTED",
            "owner_choices_path": v15.CHOICES,
            "owner_choices_sha256": sha(choices_raw),
            "owner_choices_status": "PRESERVED_UNCHANGED",
        },
        "coverage": {
            "manifest_rows": 50,
            "preflight_rows": len(rows),
            "effective_mapping_complete_rows": sum(row["test_mapping"]["complete"] for row in rows),
            "rows_with_exact_open_owner_choice": sum(row["owner"]["row_choice_state"] == "OPEN_EXACT_OWNER_CHOICE" for row in rows),
            "rows_without_direct_approved_anchor": sum(not row["requirement_and_proof_boundary"]["approved_anchor_ids"] for row in rows),
            "row_states": {
                state: sum(row["preflight_state"] == state for row in rows)
                for state in sorted({row["preflight_state"] for row in rows})
            },
        },
        "execution_boundary": {
            "mapped_tests_registered": False,
            "mapped_suite_executed": False,
            "provider_calls_made": False,
            "dispatch_enabled": False,
            "case_statuses": {"NOT_TESTED": 50},
            "preflight_kind": "ROW_MAPPING_AND_OWNER_ACTION_INVENTORY_ONLY",
            "product_acceptance_preflight": "NOT_PERFORMED",
        },
        "owner_actions_inherited_from_v1_5": inherited_actions,
        "owner_actions_open": owner_actions,
        "rows": rows,
        "statement": "Every frozen row has an explicit effective proposed oracle/test target or its exact open row-specific owner choice. Mapping completeness is planning evidence only; no mapped test is registered or run, and no row is qualified.",
    }
    return dump(preflight)


def _cell(value: Any) -> str:
    if value is None:
        return "—"
    text = str(value).replace("|", "\\|").replace("\r", " ").replace("\n", " ")
    return " ".join(text.split())


def build_outputs(root: Path = ROOT) -> dict[str, bytes]:
    v15_candidate_raw, v15_candidate = load(root, V15_CANDIDATE)
    v15_packet_raw = (root / V15_PACKET).read_bytes()
    preflight_raw = build_preflight(root)
    matrix_raw = (root / V15_MATRIX).read_bytes()
    manifest_raw = (root / v15.MANIFEST).read_bytes()
    index_raw = (root / v15.INDEX).read_bytes()
    choices_raw = (root / v15.CHOICES).read_bytes()

    preflight = json.loads(preflight_raw.decode("utf-8"), object_pairs_hook=_unique_pairs)
    candidate = copy.deepcopy(v15_candidate)
    parent = {"candidate_id": v15_candidate["candidate_id"], "path": V15_CANDIDATE, "sha256": sha(v15_candidate_raw)}
    candidate.update({
        "candidate_id": CANDIDATE_ID,
        "created_at": "2026-11-06",
        "supersedes_candidate_id": v15_candidate["candidate_id"],
        "parent_candidate": parent,
        "parent_packet": {"path": V15_PACKET, "sha256": sha(v15_packet_raw)},
        "row_mapping_preflight": {
            "path": PREFLIGHT,
            "sha256": sha(preflight_raw),
            "row_count": 50,
            "mapped_count": preflight["coverage"]["effective_mapping_complete_rows"],
            "status": "draft_not_adopted",
        },
        "adoption_boundary": (
            "Draft successor to exact v1.5. Adds a digest-bound row-mapping preflight that composes the v1.5 gap overlay with the inherited 50-row matrix, "
            "shows every row's oracle/test mapping, proof boundary, and exact row-specific owner choice. The frozen manifest, adopted v0.6 index, owner choices, and v1.5 contracts remain unchanged. "
            "No requirement is adopted, no mapped test is registered or run, and no provider or dispatch gate is enabled. All 50 remain NOT_TESTED."
        ),
    })
    current = dict(candidate.get("current_review_artifacts", {}))
    current["row_mapping_preflight"] = {"path": PREFLIGHT, "sha256": sha(preflight_raw)}
    candidate["current_review_artifacts"] = current
    artifacts = list(candidate.get("artifacts", []))
    known = {item.get("path") for item in artifacts if isinstance(item, dict)}
    for path, raw, role in (
        (V15_CANDIDATE, v15_candidate_raw, "Exact predecessor candidate v1.5; review history preserved."),
        (V15_PACKET, v15_packet_raw, "Exact predecessor packet v1.5; review history preserved."),
        (PREFLIGHT, preflight_raw, "Machine-readable 50-row mapping/proof-boundary inventory; not an acceptance result."),
    ):
        if path not in known:
            artifacts.append({"path": path, "sha256": sha(raw), "role": role})
    candidate["artifacts"] = artifacts
    candidate_raw = dump(candidate)

    rows = preflight["rows"]
    packet_lines = [
        "# P0 owner-review packet: candidate v1.6",
        "",
        f"- Candidate: {CANDIDATE_ID}",
        f"- Candidate SHA-256: `{sha(candidate_raw)}`",
        f"- Supersedes: `{v15_candidate['candidate_id']}`, exact SHA-256 `{sha(v15_candidate_raw)}`",
        f"- Predecessor packet: `{V15_PACKET}`, SHA-256 `{sha(v15_packet_raw)}`",
        f"- Row mapping preflight: `{PREFLIGHT}`, SHA-256 `{sha(preflight_raw)}`",
        f"- Matrix: `{V15_MATRIX}`, SHA-256 `{sha(matrix_raw)}`",
        f"- Protected baseline: adopted v0.6 index `{sha(index_raw)}`; frozen manifest `{sha(manifest_raw)}`; owner choices `{sha(choices_raw)}`.",
        "- Status: draft only; exact-digest adoption remains open.",
        "",
        "## What changed",
        "",
        "Candidate v1.6 adds one machine-readable preflight that resolves the effective test target for each frozen case by using the v1.5 gap overlay where present and the v1.5 matrix otherwise. Each row includes its independent oracle, active-spec classification/locator, approved-anchor boundary, mapping origin, registration/execution state, and exact row owner-choice state.",
        "",
        f"Coverage: {preflight['coverage']['effective_mapping_complete_rows']}/50 rows have complete proposed mappings; {preflight['coverage']['rows_with_exact_open_owner_choice']} row has an exact open owner choice; {preflight['coverage']['rows_without_direct_approved_anchor']} rows have no directly applicable approved anchor. These are packet-coverage counts, not acceptance passes.",
        "",
        "## Row-by-row effective map",
        "",
        "| Case | Spec class | Oracle | Proposed primary target | Row owner-choice state |",
        "| --- | --- | --- | --- | --- |",
    ]
    for row in rows:
        mapping = row["test_mapping"]
        primary = mapping["primary"]
        target = f"{primary.get('package', '')} `{primary.get('function', '')}`"
        choice = row["owner"]["row_choice_exact_text"]
        choice_cell = f"{row['owner']['row_choice_state']}: {_cell(choice)}"
        packet_lines.append(
            f"| {row['case_id']} | {row['requirement_and_proof_boundary']['active_spec_classification']} | "
            f"{row['oracle']['oracle_id']} | {target} | {choice_cell} |"
        )
    packet_lines += [
        "",
        "Every target remains proposed and unregistered. The exact independent expected result and synthetic test draft are in the preflight JSON. No matrix row or manifest case is edited by this candidate.",
        "",
        "## Exact owner actions and open choices",
        "",
        f"1. **P0 packet adoption:** review and adopt this exact v1.6 candidate SHA-256 `{sha(candidate_raw)}` before registering or running any mapped case.",
        f"2. **Model oracle:** the separate v3 corpus remains `{v15_candidate['owner_review_boundary']['model_oracle_corpus_sha256']}` and its review packet `{v15_candidate['owner_review_boundary']['model_oracle_packet_sha256']}` remains NOT_REVIEWED. Adopt it separately after reviewing expected facts, quote evidence, ambiguous cases, and completeness.",
        "3. **PRIVACY-002 checkpoint choice (deferred):** choose local-only checkpoint or device checkpoint plus an opt-in remote monotonic witness only after the storage design supplies exact destination, fields, retention, and consent. Neither route is selected or authorized here.",
        "4. **OFFLINE-002 model policy:** the threshold/denominator policy is not prepared. A digest-bound policy must define accuracy/latency/resource thresholds, denominators, sampling scope, and unavailable-sample handling before controlled repetitions; this candidate selects no thresholds.",
        "",
        "Other row-specific owner choices remain exactly as the v1.5 matrix records them. Settled owner decisions, including same-user isolation, separate project/agreement scope, and inclusion of MCP in P0, are not reopened here.",
        "",
        "## Protected status and execution boundary",
        "",
        "The adopted requirement index, frozen 50-row manifest, owner-choice file, candidate v1.5, v1.5 matrix, and gap contracts are unchanged. Every manifest case remains NOT_TESTED with a null build hash. This is a row-mapping inventory only: no mapped test was registered or run; no provider call, dispatch, requirement adoption, or product qualification is claimed.",
        "",
        f"Verify this packet preparation with `python scripts/verify_p0_owner_review_v16.py` and `python -m unittest scripts.test_p0_owner_review_v16`. These checks validate packet integrity only and do not register or execute the mapped P0 suite.",
        "",
    ]
    packet_raw = "\n".join(packet_lines).encode("utf-8")
    return {PREFLIGHT: preflight_raw, CANDIDATE: candidate_raw, PACKET: packet_raw}


def main() -> int:
    outputs = build_outputs(ROOT)
    for path, raw in outputs.items():
        target = ROOT / path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(raw)
        print(f"{path} {sha(raw)}")
    print(f"candidate_sha256 {sha(outputs[CANDIDATE])}")
    print(f"preflight_sha256 {sha(outputs[PREFLIGHT])}")
    print(f"packet_sha256 {sha(outputs[PACKET])}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
