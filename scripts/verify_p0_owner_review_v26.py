from __future__ import annotations

import sys
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from scripts import prepare_p0_owner_review_v25 as v25
from scripts import prepare_p0_owner_review_v26 as prep
from scripts import verify_p0_owner_review_v25 as verify_v25

v24 = v25.v24


def verify_current_workbench(root: Path, candidate_raw: bytes) -> list[str]:
    """Bind the live Workbench to the current v2.6 review packet, not a predecessor."""
    path = root / "apps" / "commitments" / "src" / "Workbench.tsx"
    try:
        source = path.read_bytes().decode("utf-8")
    except (OSError, UnicodeDecodeError) as error:
        return [f"current v2.6 Workbench binding is missing or unreadable: {error}"]

    digest = v24.sha(candidate_raw)
    required = {
        "packet path": f'artifact: "{prep.PACKET}"',
        "packet digest": f'digest: "{digest}"',
        "partial review state": 'state: "PARTIAL OWNER REVIEW · NOT ADOPTED"',
        "queue title": 'title: "P0 acceptance packet · partial candidate v2.6"',
    }
    problems = [
        f"Workbench does not surface the exact current v2.6 {label}"
        for label, value in required.items()
        if value not in source
    ]
    if source.count(digest) < 2:
        problems.append("Workbench queue does not repeat the exact current v2.6 candidate digest")

    track = re.search(r'(?ms)\{\s*id: "p0-acceptance",(?P<body>.*?)^\s*\},', source)
    if track is None:
        problems.append("Workbench current P0 roadmap track is missing")
    elif 'status: "active"' not in track.group("body") or "v2.6" not in track.group("body"):
        problems.append("Workbench current P0 roadmap track does not point to active v2.6 review")
    return problems


def verify(root: Path = ROOT, validate_parent: bool = True) -> list[str]:
    problems = verify_v25.verify(root) if validate_parent else []
    try:
        candidate_raw, candidate = v24.load(root, prep.CANDIDATE)
        overlay_raw, overlay = v24.load(root, prep.OVERLAY)
        packet = (root / prep.PACKET).read_text(encoding="utf-8")
        parent_raw, parent = v24.load(root, v25.CANDIDATE)
        parent_packet = (root / v25.PACKET).read_bytes()
        prior_overlay = (root / v25.OVERLAY).read_bytes()
        matrix_raw, matrix = v24.load(root, v24.v23.v22.MATRIX)
        manifest = v24.parse((root / v24.v23.v22.MANIFEST).read_bytes(), "frozen manifest")
        generated = prep.build_outputs(root, validate_parent=False)
    except (OSError, UnicodeDecodeError, ValueError) as error:
        return problems + [f"v2.6 review input is missing or invalid: {error}"]

    problems.extend(verify_current_workbench(root, candidate_raw))

    for relative, expected in generated.items():
        try:
            actual = (root / relative).read_bytes()
        except OSError:
            problems.append(f"v2.6 artifact is missing: {relative}")
            continue
        if actual != expected:
            problems.append(f"v2.6 artifact differs from exact pinned inputs: {relative}")

    changed_fields = {
        "candidate_id", "created_at", "supersedes_candidate_id", "parent_candidate", "parent_packet",
        "current_owner_action", "source_verified_test_mapping_increment_v1_8", "adoption_boundary", "artifacts",
    }
    if candidate.get("candidate_id") != prep.CANDIDATE_ID or candidate.get("status") != "draft_not_adopted":
        problems.append("v2.6 identity or draft-only status differs")
    if set(candidate) != set(parent) | {"source_verified_test_mapping_increment_v1_8"}:
        problems.append("v2.6 contains missing or unexpected top-level fields")
    for field, value in parent.items():
        if field not in changed_fields and candidate.get(field) != value:
            problems.append(f"v2.6 changed inherited field {field}")
    if candidate.get("supersedes_candidate_id") != parent.get("candidate_id") or candidate.get("parent_candidate") != {
        "candidate_id": parent.get("candidate_id"), "path": v25.CANDIDATE, "sha256": v24.sha(parent_raw),
    } or candidate.get("parent_packet") != {"path": v25.PACKET, "sha256": v24.sha(parent_packet)}:
        problems.append("v2.6 exact v2.5 predecessor binding differs")
    if candidate.get("current_owner_action") != {
        "action_id": "ADOPT-P0-V2.6", "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.", "exact_digest_location": prep.PACKET,
    }:
        problems.append("v2.6 exact-digest owner adoption remains open")
    if candidate.get("source_verified_test_mapping_increment_v1_8") != {
        "path": prep.OVERLAY, "sha256": v24.sha(overlay_raw),
        "source_snapshot_commit": prep.SOURCE_SNAPSHOT_COMMIT, "selected_rows": 1,
        "existing_supporting_tests": 1, "complete_row_oracles": 0,
        "status": "draft_not_adopted", "approved_anchor_ids_only": ["R-007"],
    }:
        problems.append("v2.6 mapping increment is not bound to exact v1.8 overlay and R-007")

    row = overlay.get("row", {})
    matrix_row = next((item for item in matrix.get("rows", []) if item.get("case_id") == prep.CASE_ID), {})
    if overlay.get("status") != "draft_not_adopted" or overlay.get("overlay_id") != prep.OVERLAY_ID or \
        overlay.get("predecessor") != {
            "candidate_id": parent.get("candidate_id"), "candidate_path": v25.CANDIDATE,
            "candidate_sha256": v24.sha(parent_raw), "packet_path": v25.PACKET,
            "packet_sha256": v24.sha(parent_packet), "prior_overlay_path": v25.OVERLAY,
            "prior_overlay_sha256": v24.sha(prior_overlay), "prior_overlay_id": v25.OVERLAY_ID,
        }:
        problems.append("v1.8 overlay predecessor or draft-only identity differs")
    if overlay.get("source_snapshot", {}).get("commit") != prep.SOURCE_SNAPSHOT_COMMIT:
        problems.append("v1.8 source snapshot differs")
    if overlay.get("row_oracle_test_matrix") != {
        "path": v24.v23.v22.MATRIX, "sha256": v24.sha(matrix_raw),
    } or v24.sha(matrix_raw) != parent.get("row_oracle_test_matrix", {}).get("sha256"):
        problems.append("v1.8 changed the frozen row/oracle/test matrix")
    if row.get("case_id") != prep.CASE_ID or row.get("approved_anchor_ids") != ["R-007"] or \
        row.get("approved_anchor_ids") != matrix_row.get("approved_anchor_ids") or \
        row.get("anchor_state") != "FROZEN_MATRIX_APPROVED_ANCHOR_REFERENCED; NO_ANCHOR_ADDED_OR_PROMOTED":
        problems.append("v1.8 changes or promotes the row's sole R-007 approved anchor")
    if row.get("requirement") != matrix_row.get("manifest_expectation_draft", {}).get("requirement") or \
        row.get("oracle_binding") != {
            "oracle_id": matrix_row.get("oracle_id"),
            "oracle_sha256": parent.get("current_review_artifacts", {}).get("oracle", {}).get("sha256"),
            "matrix_row_sha256": v24.sha(v24.dump(matrix_row)),
        }:
        problems.append("v1.8 requirement or oracle binding differs from frozen row")
    if row.get("owner_choice_state") != "INHERITED_UNCHANGED" or \
        row.get("owner_action_state") != matrix_row.get("owner_action_state") or \
        not row.get("independent_oracle_gap") or not row.get("remaining_acceptance_gap"):
        problems.append("v1.8 changed owner choice or omitted independent-oracle gap")

    target = row.get("supporting_behavior_test", {})
    try:
        source = prep.inspect_source()
    except (OSError, UnicodeDecodeError, ValueError) as error:
        problems.append(f"v1.8 pinned fake-provider source is invalid: {error}")
        source = {}
    for field, value in {**prep.TARGET, **source}.items():
        if target.get(field) != value:
            problems.append(f"v1.8 target {prep.SYMBOL} {field} differs from pinned source/contract")
    if target.get("execution_state") != "NOT_RUN_AS_MAPPED_P0" or \
        target.get("registration_state") != "PROPOSED_UNREGISTERED":
        problems.append("v1.8 registered or claims mapped execution of the P0 target")
    if overlay.get("coverage") != {
        "selected_rows": 1, "existing_supporting_tests": 1, "complete_row_oracles": 0,
        "direct_approved_anchor_rows": 1, "approved_anchor_ids": ["R-007"],
        "mapped_tests_executed": False, "targets_registered": 0,
    } or overlay.get("execution_boundary") != {
        "mapped_suite_executed": False, "provider_calls_made": False,
        "dispatch_enabled": False, "case_statuses": {"NOT_TESTED": 50},
    }:
        problems.append("v1.8 coverage or execution boundary exceeds packet preparation")

    if len(manifest.get("cases", [])) != 50 or manifest.get("status") != "NOT_TESTED" or any(
        case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None
        for case in manifest.get("cases", [])
    ):
        problems.append("v2.6 changed the frozen 50-row manifest status/build hashes")
    protected = (
        (v24.v23.v22.INDEX, parent.get("baseline", {}).get("requirement_index_sha256"), "adopted index"),
        (v24.v23.v22.MANIFEST, parent.get("baseline", {}).get("manifest_sha256"), "frozen manifest"),
        (parent.get("current_review_artifacts", {}).get("oracle", {}).get("path"),
         parent.get("current_review_artifacts", {}).get("oracle", {}).get("sha256"), "oracle corpus"),
        (parent.get("owner_review_boundary", {}).get("owner_choices_path"),
         parent.get("owner_review_boundary", {}).get("owner_choices_sha256"), "owner choices"),
    )
    for relative, expected, label in protected:
        if not relative or not expected:
            problems.append(f"v2.6 protected {label} binding is absent")
            continue
        try:
            digest = v24.sha((root / relative).read_bytes())
        except OSError:
            problems.append(f"v2.6 protected {label} is missing: {relative}")
            continue
        if digest != expected:
            problems.append(f"v2.6 changed the frozen {label} digest")

    if any(value.lower() not in packet.lower() for value in (
        prep.CANDIDATE_ID, v24.sha(candidate_raw), prep.OVERLAY, v24.sha(overlay_raw),
        prep.SOURCE_SNAPSHOT_COMMIT, prep.SYMBOL, "R-007", "R-018/R-036",
        "All 50 cases remain NOT_TESTED", "not run as mapped P0", "ADOPT-P0-V2.6",
    )):
        problems.append("v2.6 packet omits exact digest, anchor, or execution boundary")
    if not problems:
        print("PASS: v2.6 binds one local fake-provider timeout/reopen regression to P0-RECOVERY-004 as partial R-007 support only; protected inputs are unchanged, all 50 cases remain NOT_TESTED, and no mapped suite ran.")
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
