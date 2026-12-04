from __future__ import annotations

import hashlib
import json
import re
from pathlib import Path
from typing import Any

MATRIX_PATH = "docs/evidence/p0/2026-11-05-p0-row-oracle-test-matrix-v1.3.json"
MANIFEST_PATH = "fixtures/p0-manifest.json"
INDEX_PATH = "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md"
PARENT_CANDIDATE_PATH = "docs/evidence/p0/2026-11-04-owner-review-candidate-v1.2.json"
REFERENCE_AUDIT_PATH = "docs/evidence/p0/2026-11-04-p0-engineering-reference-audit-v1.2.json"
CROSSWALK_PATH = "docs/evidence/p0/2026-11-04-case-mapping-review-draft-v1.1.md"
ORACLE_PATH = "docs/evidence/p0/2026-11-04-p0-synthetic-oracle-test-drafts-v1.2.md"
TEST_MAP_PATH = "docs/evidence/p0/2026-11-04-test-mapping-draft-v1.1.md"
AUDIT_PATH = "docs/evidence/p0/2026-11-04-active-p0-spec-mapping-audit-draft-v1.2.md"
OWNER_ACTIONS_PATH = "docs/evidence/p0/2026-11-03-owner-actions-after-mapping-audit.md"
OWNER_CHOICES_PATH = "docs/evidence/p0/2026-11-03-owner-decisions-and-open-choices-v0.9.md"
FROZEN_MANIFEST_SHA256 = "adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d"
ADOPTED_INDEX_SHA256 = "9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788"
PARENT_CANDIDATE_SHA256 = "7b8bb9262bf2f82e2769049c4fe69ee30cfb87dc1c3d12df464db98039ea20c0"
REFERENCE_AUDIT_SHA256 = "0f32a7516d76aca44bd2f304cf82928ea815b57ae29c6ed4df5b1b367f8251ed"
BT = chr(96)
SOURCE_PATHS = {
    PARENT_CANDIDATE_PATH,
    REFERENCE_AUDIT_PATH,
    CROSSWALK_PATH,
    ORACLE_PATH,
    TEST_MAP_PATH,
    AUDIT_PATH,
    OWNER_ACTIONS_PATH,
    OWNER_CHOICES_PATH,
}


def _sha(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def _json(raw: bytes, label: str) -> dict[str, Any]:
    def unique(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
        out: dict[str, Any] = {}
        for key, value in pairs:
            if key in out:
                raise ValueError(f"duplicate JSON key: {key}")
            out[key] = value
        return out

    value = json.loads(raw.decode("utf-8"), object_pairs_hook=unique)
    if not isinstance(value, dict):
        raise ValueError(f"{label} must be an object")
    return value


def _table_cells(line: str) -> list[str]:
    cells = line.strip().strip("|").split("|")
    return [cell.strip().strip(BT) for cell in cells]


def _p0_table_rows(text: str) -> list[list[str]]:
    rows: list[list[str]] = []
    for line in text.splitlines():
        if not line.startswith("|"):
            continue
        cells = _table_cells(line)
        if cells and re.fullmatch(r"P0-[A-Z]+-\d{3}", cells[0]):
            rows.append(cells)
    return rows


def _oracle_sections(text: str) -> dict[str, tuple[str, str]]:
    matches = list(re.finditer(r"(?m)^### (P0-[A-Z]+-\d{3}) \| (TD-[A-Z]+-\d{3})\s*$", text))
    return {
        match.group(1): (
            match.group(2),
            text[match.start():matches[i + 1].start() if i + 1 < len(matches) else len(text)],
        )
        for i, match in enumerate(matches)
    }


def _field(block: str, name: str) -> str | None:
    pattern = (
        r"(?ms)^\*\*"
        + re.escape(name)
        + r":\*\*\s*(.*?)(?=^\*\*[^*\r\n]+:\*\*|^#### Proposed test target|\Z)"
    )
    match = re.search(pattern, block)
    return match.group(1).strip() if match else None


def _owner_action_map(text: str) -> dict[str, str]:
    actions: dict[str, str] = {}
    for cells in _p0_table_rows(text):
        if len(cells) < 3:
            continue
        ids = re.findall(r"P0-[A-Z]+-\d{3}", cells[0])
        for case_id in ids:
            actions[case_id] = cells[2]
    return actions


def _approved_anchors(index: str) -> set[str]:
    headings = list(re.finditer(r"(?m)^### (?:R-\d{3}[a-z]?|DC-\d{2})\b[^\r\n]*$", index))
    eligible: set[str] = set()
    for position, heading in enumerate(headings):
        end = headings[position + 1].start() if position + 1 < len(headings) else len(index)
        section = index[heading.start():end]
        requirement = re.match(r"### (R-\d{3}[a-z]?)\b", heading.group(0))
        if requirement:
            status = re.search(r"(?m)^- \*\*Status:\*\* ([^\r\n]+)$", section)
            p0 = re.search(r"\*\*P0:\*\*\s*([^.;\r\n]+)", section)
            if (
                status
                and p0
                and status.group(1).strip().casefold().startswith(("approved", "inherited-accepted"))
                and p0.group(1).strip().casefold().startswith("yes")
            ):
                eligible.add(requirement.group(1))
            continue
        decision = re.search(r"\bDC-\d{2}\b", heading.group(0))
        if decision and "deferred" not in heading.group(0).casefold():
            eligible.add(decision.group(0))
    return eligible


def _target_fields(block: str) -> tuple[str | None, str | None, str | None]:
    targets = list(re.finditer(r"(?m)^#### Proposed test target \(not implemented or registered\)\s*$", block))
    if len(targets) != 1:
        return None, None, None
    start = targets[0].end()
    end = block.find("\n#### ", start)
    target = block[start:end if end >= 0 else len(block)]
    package = re.search(r"(?m)^- Package: `([^`]+)`$", target)
    function = re.search(r"(?m)^- Test function: `(TestP0[A-Za-z0-9]+)`$", target)
    focus = re.search(r"(?m)^- Draft focus: (.*)$", target)
    return (
        package.group(1) if package else None,
        function.group(1) if function else None,
        focus.group(1).strip() if focus else None,
    )


def validate_candidate_matrix(
    root: Path,
    candidate: dict[str, Any],
    artifacts: dict[str, bytes],
    requirement_index_bytes: bytes | None,
) -> list[str]:
    problems: list[str] = []
    matrix_ref = candidate.get("row_oracle_test_matrix")
    if (
        not isinstance(matrix_ref, dict)
        or matrix_ref.get("path") != MATRIX_PATH
        or matrix_ref.get("status") != "draft_not_adopted"
        or matrix_ref.get("row_count") != 50
    ):
        return ["v1.3 matrix: candidate matrix reference/path/status/count differs"]
    raw_matrix = artifacts.get(MATRIX_PATH)
    if raw_matrix is None:
        return ["v1.3 matrix: matrix is not included in the digest-bound candidate artifacts"]
    if matrix_ref.get("sha256") != _sha(raw_matrix):
        problems.append("v1.3 matrix: candidate matrix digest differs")
    try:
        matrix = _json(raw_matrix, "v1.3 row matrix")
    except (UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        return problems + [f"v1.3 matrix: {error}"]
    if (
        matrix.get("schema_version") != "bhg.p0-row-oracle-test-matrix.v1"
        or matrix.get("matrix_id") != "bhg.p0-row-oracle-test-matrix.v1.3"
        or matrix.get("status") != "draft_not_adopted"
    ):
        problems.append("v1.3 matrix: schema, ID, or draft status differs")

    parent_binding = {
        "candidate_id": "bhg.p0-owner-review.v1.2",
        "path": PARENT_CANDIDATE_PATH,
        "sha256": PARENT_CANDIDATE_SHA256,
    }
    audit_binding = {"path": REFERENCE_AUDIT_PATH, "sha256": REFERENCE_AUDIT_SHA256}
    if candidate.get("parent_candidate") != parent_binding or matrix.get("parent_candidate") != parent_binding:
        problems.append("v1.3 matrix: exact v1.2 parent candidate binding differs")
    if candidate.get("reference_audit_binding") != audit_binding or matrix.get("reference_audit") != audit_binding:
        problems.append("v1.3 matrix: inherited reference-audit binding differs")
    if candidate.get("candidate_id") != "bhg.p0-owner-review.v1.3" or candidate.get("supersedes_candidate_id") != "bhg.p0-owner-review.v1.2":
        problems.append("v1.3 matrix: candidate lineage differs")

    try:
        parent_raw = (root / PARENT_CANDIDATE_PATH).read_bytes()
        audit_raw = (root / REFERENCE_AUDIT_PATH).read_bytes()
        manifest_raw = (root / MANIFEST_PATH).read_bytes()
    except OSError as error:
        return problems + [f"v1.3 matrix: protected input is unavailable: {error}"]
    if _sha(parent_raw) != PARENT_CANDIDATE_SHA256:
        problems.append("v1.3 matrix: prior candidate bytes differ from the pinned v1.2 packet")
    if _sha(audit_raw) != REFERENCE_AUDIT_SHA256:
        problems.append("v1.3 matrix: inherited reference-audit bytes differ")
    if artifacts.get(REFERENCE_AUDIT_PATH) != audit_raw:
        problems.append("v1.3 matrix: candidate does not retain the exact inherited reference audit")
    try:
        parent = _json(parent_raw, "parent candidate")
        audit = _json(audit_raw, "inherited reference audit")
        manifest = _json(manifest_raw, "frozen manifest")
    except (UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        return problems + [f"v1.3 matrix: protected JSON is invalid: {error}"]
    if parent.get("candidate_id") != "bhg.p0-owner-review.v1.2":
        problems.append("v1.3 matrix: pinned parent is not candidate v1.2")
    if candidate.get("baseline") != parent.get("baseline"):
        problems.append("v1.3 matrix: parent baseline was changed")
    if candidate.get("owner_review_boundary") != parent.get("owner_review_boundary"):
        problems.append("v1.3 matrix: parent owner-review boundary was changed")
    if candidate.get("current_preflight") != parent.get("current_preflight"):
        problems.append("v1.3 matrix: parent preflight evidence was replaced or changed")
    if _sha(manifest_raw) != FROZEN_MANIFEST_SHA256 or _sha(requirement_index_bytes or b"") != ADOPTED_INDEX_SHA256:
        problems.append("v1.3 matrix: frozen manifest or adopted index digest differs")
    baseline = candidate.get("baseline", {})
    if (
        baseline.get("manifest_path") != MANIFEST_PATH
        or baseline.get("manifest_sha256") != FROZEN_MANIFEST_SHA256
        or baseline.get("manifest_version") != manifest.get("manifest_version")
        or baseline.get("requirement_index_path") != INDEX_PATH
        or baseline.get("requirement_index_sha256") != ADOPTED_INDEX_SHA256
    ):
        problems.append("v1.3 matrix: protected baseline paths, versions, or digests differ")
    if manifest.get("status") != "NOT_TESTED" or not isinstance(manifest.get("cases"), list) or len(manifest["cases"]) != 50:
        problems.append("v1.3 matrix: frozen manifest is not the 50-row NOT_TESTED baseline")

    matrix_baseline = matrix.get("baseline")
    expected_baseline = {
        "manifest_path": MANIFEST_PATH,
        "manifest_sha256": FROZEN_MANIFEST_SHA256,
        "manifest_status": "NOT_TESTED",
        "manifest_case_count": 50,
        "requirement_index_path": INDEX_PATH,
        "requirement_index_sha256": ADOPTED_INDEX_SHA256,
        "requirement_index_version": "v0.6",
        "requirement_index_status": "ADOPTED",
    }
    if matrix_baseline != expected_baseline:
        problems.append("v1.3 matrix: baseline does not preserve frozen manifest/adopted v0.6 index")

    sources: dict[str, bytes] = {}
    for source_path in SOURCE_PATHS:
        try:
            source_raw = (root / source_path).read_bytes()
        except OSError as error:
            problems.append(f"v1.3 matrix: missing source {source_path}: {error}")
            continue
        sources[source_path] = source_raw
        if source_path in artifacts and artifacts[source_path] != source_raw:
            problems.append(f"v1.3 matrix: candidate source differs from {source_path}")
    expected_sources = {path: _sha(sources[path]) for path in sorted(sources)}
    if matrix.get("source_artifacts") != expected_sources:
        problems.append("v1.3 matrix: bound source-artifact digest set differs")
    if any(path not in sources for path in SOURCE_PATHS - {PARENT_CANDIDATE_PATH, REFERENCE_AUDIT_PATH}):
        return problems

    try:
        source_text = {path: sources[path].decode("utf-8") for path in SOURCE_PATHS if path in sources}
    except UnicodeDecodeError as error:
        return problems + [f"v1.3 matrix: source artifact is not UTF-8: {error}"]

    oracle = _oracle_sections(source_text[ORACLE_PATH])
    test_rows = {row[0]: row for row in _p0_table_rows(source_text[TEST_MAP_PATH]) if len(row) >= 4}
    crosswalk_rows = {row[0]: row for row in _p0_table_rows(source_text[CROSSWALK_PATH]) if len(row) >= 5}
    audit_rows = {row[0]: row for row in _p0_table_rows(source_text[AUDIT_PATH]) if len(row) >= 5}
    owner_actions = _owner_action_map(source_text[OWNER_ACTIONS_PATH])
    cases = manifest.get("cases")
    rows = matrix.get("rows")
    if not isinstance(cases, list) or not isinstance(rows, list) or len(cases) != 50 or len(rows) != 50:
        return problems + ["v1.3 matrix: expected exactly 50 frozen manifest and matrix rows"]
    case_ids = [case.get("case_id") if isinstance(case, dict) else None for case in cases]
    row_ids = [row.get("case_id") if isinstance(row, dict) else None for row in rows]
    if row_ids != case_ids:
        return problems + ["v1.3 matrix: rows must match manifest IDs in exact order"]

    discrepancy = {
        "case_id": "P0-APPROVAL-007",
        "source_path": ORACLE_PATH,
        "source_claim": "It also moves the proposed test package from internal/execution to internal/experience/api",
        "oracle_target_package": "./internal/execution",
        "test_map_package": "./internal/execution",
        "state": "OPEN_ENGINEERING_TEXT_RECONCILIATION",
        "resolution": "Preserve the v1.2 oracle and reference-audit bytes; infer no package change from the stale prose.",
    }
    if matrix.get("source_text_discrepancies") != [discrepancy]:
        problems.append("v1.3 matrix: the P0-APPROVAL-007 prose/package discrepancy must remain explicit and unresolved")
    if candidate.get("source_text_discrepancies") != [discrepancy]:
        problems.append("v1.3 matrix: candidate must disclose the unresolved P0-APPROVAL-007 prose discrepancy")
    approval_oracle = oracle.get("P0-APPROVAL-007", (None, ""))[1]
    approval_package, _, _ = _target_fields(approval_oracle)
    if discrepancy["source_claim"] not in approval_oracle or approval_package != "./internal/execution" or test_rows.get("P0-APPROVAL-007", [None, None])[1] != "./internal/execution":
        problems.append("v1.3 matrix: recorded P0-APPROVAL-007 text discrepancy no longer matches bound sources")

    index_text = requirement_index_bytes.decode("utf-8") if requirement_index_bytes is not None else ""
    approved = _approved_anchors(index_text)
    direct_count = 0
    class_counts = {"A": 0, "P": 0, "G": 0}
    for case, row in zip(cases, rows):
        case_id = case["case_id"]
        oracle_id, oracle_block = oracle.get(case_id, (None, ""))
        expected_oracle = "TD-" + case_id[3:]
        if oracle_id != expected_oracle or row.get("oracle_id") != expected_oracle:
            problems.append(f"v1.3 matrix: {case_id} oracle ID differs")
        for row_field, source_field in (
            ("approved_anchor_statement", "Approved anchor"),
            ("synthetic_test_draft", "Synthetic test draft"),
            ("independent_expected_oracle", "Independent oracle"),
        ):
            if row.get(row_field) != _field(oracle_block, source_field):
                problems.append(f"v1.3 matrix: {case_id} {row_field} differs from the bound oracle")
        anchor_statement = row.get("approved_anchor_statement")
        anchor_ids = re.findall(r"\b(?:R-\d{3}[a-z]?|DC-\d{2})\b", anchor_statement) if isinstance(anchor_statement, str) else []
        if row.get("approved_anchor_ids") != anchor_ids or len(anchor_ids) != len(set(anchor_ids)):
            problems.append(f"v1.3 matrix: {case_id} anchor IDs differ from the approved-anchor field")
        for anchor in anchor_ids:
            if anchor not in approved:
                problems.append(f"v1.3 matrix: {case_id} uses unapproved/non-P0 anchor {anchor}")

        crosswalk = crosswalk_rows.get(case_id)
        if crosswalk is None or (
            row.get("crosswalk_anchor_status_not_promoted") != crosswalk[1]
            or row.get("direct_approved_anchor_statement") != crosswalk[2]
            or row.get("current_local_component_evidence") != crosswalk[3]
            or row.get("row_specific_open_question") != crosswalk[4]
        ):
            problems.append(f"v1.3 matrix: {case_id} crosswalk fields differ")
        direct_statement = crosswalk[2] if crosswalk else ""
        direct_count += "none directly applicable" not in direct_statement.casefold()

        package, function, oracle_focus = _target_fields(oracle_block)
        mapped = test_rows.get(case_id)
        target = row.get("proposed_test_target")
        if mapped is None or not isinstance(target, dict) or (
            target.get("package"), target.get("function"), target.get("focus")
        ) != (mapped[1], mapped[2], mapped[3]):
            problems.append(f"v1.3 matrix: {case_id} row test target differs from the bound test map")
        if not isinstance(target, dict) or (target.get("package"), target.get("function")) != (package, function):
            problems.append(f"v1.3 matrix: {case_id} oracle target differs from its mapped package/function")
        if row.get("oracle_target_focus") != oracle_focus:
            problems.append(f"v1.3 matrix: {case_id} oracle focus differs")

        active = audit_rows.get(case_id)
        active_match = re.match(r"([APG])\.\s*(.*)", active[4], re.S) if active else None
        active_record = row.get("active_spec_review_not_an_index_anchor")
        if active is None or active_match is None or not isinstance(active_record, dict) or (
            active_record.get("adopted_anchor_status_not_promoted") != active[1]
            or active_record.get("locators") != active[2]
            or active_record.get("test_oracle_locator") != active[3]
            or active_record.get("classification") != active_match.group(1)
            or active_record.get("audit_note") != active_match.group(2).strip()
        ):
            problems.append(f"v1.3 matrix: {case_id} active-spec audit differs")
        elif active_match:
            class_counts[active_match.group(1)] += 1

        action = owner_actions.get(case_id)
        if row.get("owner_action_now") != action:
            problems.append(f"v1.3 matrix: {case_id} owner action differs from the bound note")
        if case_id == "P0-PRIVACY-002":
            if row.get("owner_action_state") != "DEFERRED_UNTIL_CONCRETE_PROPOSAL" or not isinstance(row.get("owner_choice_open"), str) or "No external write is authorized" not in row["owner_choice_open"]:
                problems.append("v1.3 matrix: Privacy-002 witness choice must remain deferred and unselected")
        elif action and action.strip().casefold().startswith("none"):
            if row.get("owner_action_state") != "NO_IMMEDIATE_OWNER_ACTION" or row.get("owner_choice_open") is not None:
                problems.append(f"v1.3 matrix: {case_id} no-immediate-owner-action state changed")
        elif action is None and row.get("owner_action_state") != "NO_ADDITIONAL_ROW_SPECIFIC_ACTION_RECORDED":
            problems.append(f"v1.3 matrix: {case_id} invented or closed an owner action")

        expected_manifest = {key: case.get(key) for key in ("requirement", "fixture", "fault_injected", "expected_behavior", "forbidden_failure", "status", "build_hash")}
        if row.get("manifest_expectation_draft") != expected_manifest or case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None:
            problems.append(f"v1.3 matrix: {case_id} altered frozen expectation/status boundary")

    verification = audit.get("verification", {})
    expected_direct = verification.get("direct_approved_anchor_rows")
    expected_classes = verification.get("active_spec_classifications")
    if direct_count != expected_direct or class_counts != expected_classes:
        problems.append(f"v1.3 matrix: anchor/spec coverage differs from inherited reference audit: {direct_count}, {class_counts}")
    if matrix.get("coverage_summary") != {
        "rows": 50,
        "direct_approved_anchor_rows": expected_direct,
        "no_direct_approved_anchor_rows": 50 - expected_direct,
        "active_spec_classifications": expected_classes,
    }:
        problems.append("v1.3 matrix: coverage summary differs from inherited reference audit")
    owner_boundary = candidate.get("owner_review_boundary", {})
    if matrix.get("owner_review_boundary") != owner_boundary:
        problems.append("v1.3 matrix: owner-review boundary differs from preserved candidate")
    if matrix.get("execution_boundary") != {
        "mapped_suite_executed": False,
        "mapped_tests_registered": False,
        "provider_calls_made": False,
        "case_statuses": {"NOT_TESTED": 50},
        "preflight_state": "INHERITED_SNAPSHOT_NOT_CURRENT_ACCEPTANCE",
    }:
        problems.append("v1.3 matrix: execution/preflight boundary changed")
    return problems
