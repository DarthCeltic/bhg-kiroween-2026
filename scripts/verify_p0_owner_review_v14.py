from __future__ import annotations

import copy
import hashlib
import json
import re
import sys
from pathlib import Path
from typing import Any


ROOT = Path(__file__).resolve().parents[1]
P0 = "docs/evidence/p0"
CANDIDATE = f"{P0}/2026-11-05-owner-review-candidate-v1.4.json"
PACKET = f"{P0}/2026-11-05-owner-review-packet-v1.4.md"
MATRIX = f"{P0}/2026-11-05-p0-row-oracle-test-matrix-v1.4.json"
ORACLE = f"{P0}/2026-11-05-p0-synthetic-oracle-test-drafts-v1.3.md"
TEST_MAP = f"{P0}/2026-11-05-test-mapping-draft-v1.2.md"
CORRECTION = f"{P0}/2026-11-05-p0-approval-007-target-correction-v1.0.md"
V13_CANDIDATE = f"{P0}/2026-11-05-owner-review-candidate-v1.3.json"
V13_PACKET = f"{P0}/2026-11-05-owner-review-packet-v1.3.md"
V13_MATRIX = f"{P0}/2026-11-05-p0-row-oracle-test-matrix-v1.3.json"
MANIFEST = "fixtures/p0-manifest.json"
INDEX = f"{P0}/bhg-requirement-index-v0.6-2026-10-19.md"
OWNER_CHOICES = f"{P0}/2026-11-03-owner-decisions-and-open-choices-v0.9.md"
FROZEN_MANIFEST_SHA256 = "adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d"
ADOPTED_INDEX_SHA256 = "9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788"
OWNER_CHOICES_SHA256 = "9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce"
V13_CANDIDATE_SHA256 = "3682b3636aa371ac1047b9aa480c9a39d790b0e782bfb338bddf024370530411"
V13_PACKET_SHA256 = "b8978c35c71051bfaaee254422d6f673140577afbb4c36157a66f9999c2577a5"
V13_MATRIX_SHA256 = "0f8610e54ff0f3adb8abe560d427cd5e763ef14295d28198a4c4a7c31429cf58"
APPROVAL_007_ORACLE_FOCUS = (
    "Reject duplicate keys (including escape-equivalent duplicates), invalid UTF-8, and trailing JSON "
    "at the exact approval API boundary before approval or consumption; compare trusted-state snapshots."
)
APPROVAL_007_TEST_MAP_FOCUS = (
    "Reject duplicate-key, invalid-UTF-8, trailing-value, and malformed authority envelopes "
    "at the exact approval API boundary before approval consumption."
)
APPROVAL_007_PACKAGE = "./internal/experience/api"


def sha(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def read(root: Path, relative: str) -> bytes:
    return (root / relative).read_bytes()


def parse_json(raw: bytes, label: str) -> dict[str, Any]:
    def unique(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
        result: dict[str, Any] = {}
        for key, value in pairs:
            if key in result:
                raise ValueError(f"{label} contains duplicate key {key!r}")
            result[key] = value
        return result

    value = json.loads(raw.decode("utf-8"), object_pairs_hook=unique)
    if not isinstance(value, dict):
        raise ValueError(f"{label} must be a JSON object")
    return value


def table_targets(text: str) -> dict[str, tuple[str, str, str]]:
    result: dict[str, tuple[str, str, str]] = {}
    for line in text.splitlines():
        if not line.startswith("| P0-"):
            continue
        cells = [cell.strip().strip("`") for cell in line.strip().strip("|").split("|")]
        if len(cells) < 4:
            raise ValueError(f"malformed test-map row: {line}")
        case_id, package, function, focus = cells[:4]
        if case_id in result:
            raise ValueError(f"duplicate test-map row: {case_id}")
        result[case_id] = (package, function, focus)
    return result


def verify_workbench_candidate(root: Path, candidate_raw: bytes) -> list[str]:
    """Keep the active owner-facing Workbench entry tied to the exact v1.4 draft."""
    workbench_path = root / "apps" / "commitments" / "src" / "Workbench.tsx"
    try:
        source = workbench_path.read_bytes().decode("utf-8")
    except (OSError, UnicodeDecodeError) as error:
        return [f"Workbench candidate binding is missing or unreadable: {error}"]

    digest = sha(candidate_raw)
    required = {
        "packet path": f'artifact: "{PACKET}"',
        "packet digest": f'digest: "{digest}"',
        "engineering-first review state": 'state: "ENGINEERING FIRST · NOT ADOPTED"',
        "queue title": 'title: "P0 acceptance packet · candidate v1.4"',
        "engineering-first queue state": 'state: "ENGINEERING FIRST"',
    }
    problems = [
        f"Workbench does not surface the exact v1.4 {label}"
        for label, value in required.items()
        if value not in source
    ]
    if source.count(digest) < 2:
        problems.append("Workbench queue does not repeat the exact v1.4 candidate digest")

    track_match = re.search(r'(?ms)\{\s*id: "p0-acceptance",(?P<body>.*?)^\s*\},', source)
    if track_match is None:
        problems.append("Workbench P0 roadmap track is missing")
    else:
        track = track_match.group("body")
        if 'status: "active"' not in track or "v1.4" not in track:
            problems.append("Workbench P0 roadmap track does not keep v1.4 engineering active before owner adoption")
    return problems


def oracle_targets(text: str) -> dict[str, tuple[str, str, str]]:
    headings = list(re.finditer(r"(?m)^### (P0-[A-Z]+-\d{3}) \| TD-[A-Z]+-\d{3}\s*$", text))
    result: dict[str, tuple[str, str, str]] = {}
    for index, heading in enumerate(headings):
        end = headings[index + 1].start() if index + 1 < len(headings) else len(text)
        block = text[heading.start():end]
        package = re.search(r"(?m)^- Package: `([^`]+)`$", block)
        function = re.search(r"(?m)^- Test function: `(TestP0[A-Za-z0-9]+)`$", block)
        focus = re.search(r"(?m)^- Draft focus: (.+)$", block)
        if not package or not function or not focus:
            raise ValueError(f"oracle target is incomplete for {heading.group(1)}")
        result[heading.group(1)] = (package.group(1), function.group(1), focus.group(1).strip())
    return result


def verify(root: Path = ROOT, *, check_workbench: bool = True) -> list[str]:
    problems: list[str] = []
    try:
        manifest_raw = read(root, MANIFEST)
        index_raw = read(root, INDEX)
        owner_raw = read(root, OWNER_CHOICES)
        candidate_raw = read(root, CANDIDATE)
        packet_raw = read(root, PACKET)
        matrix_raw = read(root, MATRIX)
        oracle_raw = read(root, ORACLE)
        test_map_raw = read(root, TEST_MAP)
        correction_raw = read(root, CORRECTION)
        parent_candidate_raw = read(root, V13_CANDIDATE)
        parent_packet_raw = read(root, V13_PACKET)
        parent_matrix_raw = read(root, V13_MATRIX)
    except OSError as error:
        return [f"required v1.4 artifact is missing: {error}"]

    protected = {
        MANIFEST: (manifest_raw, FROZEN_MANIFEST_SHA256),
        INDEX: (index_raw, ADOPTED_INDEX_SHA256),
        OWNER_CHOICES: (owner_raw, OWNER_CHOICES_SHA256),
        V13_CANDIDATE: (parent_candidate_raw, V13_CANDIDATE_SHA256),
        V13_PACKET: (parent_packet_raw, V13_PACKET_SHA256),
        V13_MATRIX: (parent_matrix_raw, V13_MATRIX_SHA256),
    }
    for label, (raw, expected) in protected.items():
        if sha(raw) != expected:
            problems.append(f"protected input digest differs: {label}")

    try:
        manifest = parse_json(manifest_raw, "frozen manifest")
        candidate = parse_json(candidate_raw, "v1.4 candidate")
        parent = parse_json(parent_candidate_raw, "v1.3 candidate")
        matrix = parse_json(matrix_raw, "v1.4 matrix")
        parent_matrix = parse_json(parent_matrix_raw, "v1.3 matrix")
    except (UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        return problems + [str(error)]

    if candidate.get("candidate_id") != "bhg.p0-owner-review.v1.4" or candidate.get("status") != "draft_not_adopted":
        problems.append("candidate ID or draft-only status differs")
    if candidate.get("supersedes_candidate_id") != parent.get("candidate_id"):
        problems.append("candidate does not identify v1.3 as its immediate predecessor")
    expected_parent = {
        "candidate_id": "bhg.p0-owner-review.v1.3",
        "path": V13_CANDIDATE,
        "sha256": V13_CANDIDATE_SHA256,
    }
    if candidate.get("parent_candidate") != expected_parent:
        problems.append("candidate parent binding differs")
    if candidate.get("parent_packet") != {"path": V13_PACKET, "sha256": V13_PACKET_SHA256}:
        problems.append("candidate predecessor packet binding differs")
    if candidate.get("baseline") != parent.get("baseline"):
        problems.append("candidate changed the v1.3 protected baseline")
    if candidate.get("owner_review_boundary") != parent.get("owner_review_boundary"):
        problems.append("candidate changed owner choices or adoption status")
    if candidate.get("current_preflight") != parent.get("current_preflight"):
        problems.append("candidate changed inherited preflight evidence")
    if candidate.get("reference_audit_binding") != parent.get("reference_audit_binding"):
        problems.append("candidate changed inherited reference-audit binding")
    if candidate.get("source_text_discrepancies"):
        problems.append("candidate still carries the superseded text-discrepancy marker")
    allowed_candidate_changes = {
        "candidate_id",
        "created_at",
        "supersedes_candidate_id",
        "parent_candidate",
        "parent_packet",
        "reference_audit_scope",
        "current_review_artifacts",
        "row_oracle_test_matrix",
        "source_text_discrepancies",
        "source_text_corrections",
        "adoption_boundary",
        "artifacts",
    }
    for key in set(parent) | set(candidate):
        if key not in allowed_candidate_changes and parent.get(key) != candidate.get(key):
            problems.append(f"candidate changed inherited field outside v1.4 review metadata: {key}")

    if candidate.get("row_oracle_test_matrix") != {
        "path": MATRIX,
        "sha256": sha(matrix_raw),
        "row_count": 50,
        "status": "draft_not_adopted",
    }:
        problems.append("candidate matrix path, digest, count, or status differs")
    expected_current_artifacts = {
        "oracle": {"path": ORACLE, "sha256": sha(oracle_raw)},
        "test_map": {"path": TEST_MAP, "sha256": sha(test_map_raw)},
        "correction_note": {"path": CORRECTION, "sha256": sha(correction_raw)},
        "matrix": {"path": MATRIX, "sha256": sha(matrix_raw)},
    }
    if candidate.get("current_review_artifacts") != expected_current_artifacts:
        problems.append("candidate current-review artifact bindings differ")
    for artifact in candidate.get("artifacts", []):
        if not isinstance(artifact, dict) or not isinstance(artifact.get("path"), str):
            problems.append("candidate contains a malformed artifact binding")
            continue
        try:
            artifact_raw = read(root, artifact["path"])
        except OSError:
            problems.append(f"candidate artifact is missing: {artifact['path']}")
            continue
        if sha(artifact_raw) != artifact.get("sha256"):
            problems.append(f"candidate artifact digest differs: {artifact['path']}")

    try:
        packet_text = packet_raw.decode("utf-8")
        oracle_text = oracle_raw.decode("utf-8")
        test_map_text = test_map_raw.decode("utf-8")
        correction_text = correction_raw.decode("utf-8")
    except UnicodeDecodeError as error:
        return problems + [f"review artifact is not UTF-8: {error}"]
    for fragment in (
        f"Candidate SHA-256: `{sha(candidate_raw)}`",
        f"{MATRIX}`, SHA-256 `{sha(matrix_raw)}`",
        f"Supersedes: `bhg.p0-owner-review.v1.3`, exact SHA-256 `{V13_CANDIDATE_SHA256}`",
        f"{V13_PACKET}`, SHA-256 `{V13_PACKET_SHA256}`",
        "Status: draft only; owner adoption remains open.",
    ):
        if fragment not in packet_text:
            problems.append(f"packet is missing digest/boundary text: {fragment}")
    packet_lower = packet_text.casefold()
    if "mapped p0 suite was not run" not in packet_lower or "all 50 manifest rows remain `not_tested`" not in packet_lower:
        problems.append("packet omits the explicit mapped-suite and NOT_TESTED boundary")
    if "P0-APPROVAL-007" not in correction_text or "proposed engineering correction" not in correction_text:
        problems.append("correction note does not preserve the open owner-review boundary")
    if "./internal/execution" not in correction_text or APPROVAL_007_PACKAGE not in correction_text:
        problems.append("correction note does not describe both the prior and proposed target")

    if (
        matrix.get("schema_version") != "bhg.p0-row-oracle-test-matrix.v1"
        or matrix.get("matrix_id") != "bhg.p0-row-oracle-test-matrix.v1.4"
        or matrix.get("status") != "draft_not_adopted"
    ):
        problems.append("matrix schema, ID, or status differs")
    if matrix.get("parent_candidate") != expected_parent:
        problems.append("matrix parent binding differs")
    if matrix.get("previous_matrix") != {"path": V13_MATRIX, "sha256": V13_MATRIX_SHA256}:
        problems.append("matrix predecessor binding differs")
    if matrix.get("baseline") != parent_matrix.get("baseline"):
        problems.append("matrix changed the v1.3 protected baseline")
    if matrix.get("owner_review_boundary") != parent_matrix.get("owner_review_boundary"):
        problems.append("matrix changed owner choices or adoption status")
    if matrix.get("execution_boundary") != parent_matrix.get("execution_boundary"):
        problems.append("matrix changed execution evidence or case statuses")
    if matrix.get("source_text_discrepancies"):
        problems.append("matrix still carries the superseded text-discrepancy marker")
    expected_correction = {
        "case_id": "P0-APPROVAL-007",
        "previous_oracle_package": "./internal/execution",
        "previous_test_map_package": "./internal/execution",
        "corrected_oracle_package": APPROVAL_007_PACKAGE,
        "corrected_test_map_package": APPROVAL_007_PACKAGE,
        "rationale": "The proposed case sends malformed authority JSON through the exact approval endpoint and compares trusted persisted state; the endpoint boundary is in internal/experience/api. The generic strictjson tests remain adjacent component evidence only.",
        "status": "PROPOSED_UNADOPTED_ENGINEERING_CORRECTION",
    }
    if matrix.get("source_text_corrections") != [expected_correction]:
        problems.append("matrix correction record differs")

    expected_sources = dict(parent_matrix.get("source_artifacts", {}))
    expected_sources.pop("docs/evidence/p0/2026-11-04-p0-synthetic-oracle-test-drafts-v1.2.md", None)
    expected_sources.pop("docs/evidence/p0/2026-11-04-test-mapping-draft-v1.1.md", None)
    expected_sources.update(
        {
            ORACLE: sha(oracle_raw),
            TEST_MAP: sha(test_map_raw),
            CORRECTION: sha(correction_raw),
            V13_CANDIDATE: V13_CANDIDATE_SHA256,
            V13_PACKET: V13_PACKET_SHA256,
        }
    )
    if matrix.get("source_artifacts") != dict(sorted(expected_sources.items())):
        problems.append("matrix source artifact inventory differs from predecessor plus v1.4 review files")
    for relative, digest in matrix.get("source_artifacts", {}).items():
        try:
            if sha(read(root, relative)) != digest:
                problems.append(f"matrix source artifact digest differs: {relative}")
        except OSError:
            problems.append(f"matrix source artifact is missing: {relative}")

    manifest_cases = manifest.get("cases")
    matrix_rows = matrix.get("rows")
    parent_rows = parent_matrix.get("rows")
    if manifest.get("status") != "NOT_TESTED" or not isinstance(manifest_cases, list) or len(manifest_cases) != 50:
        problems.append("frozen manifest is not the exact 50-case NOT_TESTED baseline")
    if not isinstance(matrix_rows, list) or not isinstance(parent_rows, list) or len(matrix_rows) != 50 or len(parent_rows) != 50:
        problems.append("matrix or predecessor does not contain exactly 50 rows")
        matrix_rows = matrix_rows if isinstance(matrix_rows, list) else []
        parent_rows = parent_rows if isinstance(parent_rows, list) else []
    manifest_ids = [case.get("case_id") for case in manifest_cases or []]
    matrix_ids = [row.get("case_id") for row in matrix_rows]
    if manifest_ids != matrix_ids:
        problems.append("matrix row order/IDs differ from frozen manifest")
    for case in manifest_cases or []:
        if case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None:
            problems.append(f"manifest case status changed: {case.get('case_id')}")
    for row in matrix_rows:
        draft = row.get("manifest_expectation_draft", {})
        if draft.get("status") != "NOT_TESTED" or draft.get("build_hash") is not None:
            problems.append(f"matrix row status changed: {row.get('case_id')}")

    if len(matrix_rows) == len(parent_rows) == 50:
        expected_rows = copy.deepcopy(parent_rows)
        approval = next(row for row in expected_rows if row.get("case_id") == "P0-APPROVAL-007")
        approval["proposed_test_target"]["package"] = APPROVAL_007_PACKAGE
        approval["proposed_test_target"]["focus"] = APPROVAL_007_TEST_MAP_FOCUS
        approval["oracle_target_focus"] = APPROVAL_007_ORACLE_FOCUS
        if matrix_rows != expected_rows:
            problems.append("matrix changed content outside the single APPROVAL-007 target/focus correction")
        expected_matrix = copy.deepcopy(parent_matrix)
        expected_matrix["matrix_id"] = "bhg.p0-row-oracle-test-matrix.v1.4"
        expected_matrix["parent_candidate"] = expected_parent
        expected_matrix["previous_matrix"] = {"path": V13_MATRIX, "sha256": V13_MATRIX_SHA256}
        expected_matrix["reference_audit_scope"] = (
            "Historical inherited v1.2 reference audit; the v1.4 package correction is separately checked against "
            "the bound source artifacts and is not claimed audited by that prior report."
        )
        expected_matrix.pop("source_text_discrepancies", None)
        expected_matrix["source_text_corrections"] = [expected_correction]
        expected_matrix["source_artifacts"] = dict(sorted(expected_sources.items()))
        expected_matrix["rows"] = expected_rows
        if matrix != expected_matrix:
            problems.append("matrix differs from the exact v1.3 matrix plus the allowlisted v1.4 metadata/target edits")

    try:
        oracle_map = oracle_targets(oracle_text)
        test_map = table_targets(test_map_text)
    except ValueError as error:
        return problems + [f"row-target parsing failed: {error}"]
    if set(oracle_map) != set(matrix_ids) or set(test_map) != set(matrix_ids):
        problems.append("oracle/test-map row IDs do not exactly cover the frozen 50 rows")
    for row in matrix_rows:
        case_id = row.get("case_id")
        proposed = row.get("proposed_test_target", {})
        package = proposed.get("package")
        function = proposed.get("function")
        if test_map.get(case_id) != (package, function, proposed.get("focus")):
            problems.append(f"test-map target differs from matrix for {case_id}")
        if oracle_map.get(case_id) != (package, function, row.get("oracle_target_focus")):
            problems.append(f"oracle/test-map target differs from matrix for {case_id}")
    if not any(row.get("case_id") == "P0-APPROVAL-007" for row in matrix_rows):
        problems.append("matrix omits P0-APPROVAL-007")
    elif oracle_map.get("P0-APPROVAL-007") != (APPROVAL_007_PACKAGE, "TestP0Approval007", APPROVAL_007_ORACLE_FOCUS):
        problems.append("APPROVAL-007 oracle package/function/focus is not the exact proposed target")
    if test_map.get("P0-APPROVAL-007") != (APPROVAL_007_PACKAGE, "TestP0Approval007", APPROVAL_007_TEST_MAP_FOCUS):
        problems.append("APPROVAL-007 test-map package/function/focus is not the exact proposed target")

    if check_workbench:
        problems.extend(verify_workbench_candidate(root, candidate_raw))

    if "mapped_suite_executed" not in matrix.get("execution_boundary", {}):
        problems.append("matrix execution boundary is missing")
    else:
        execution = matrix["execution_boundary"]
        if execution != {
            "mapped_suite_executed": False,
            "mapped_tests_registered": False,
            "provider_calls_made": False,
            "case_statuses": {"NOT_TESTED": 50},
            "preflight_state": "INHERITED_SNAPSHOT_NOT_CURRENT_ACCEPTANCE",
        }:
            problems.append("matrix execution boundary no longer states the required unrun/NOT_TESTED state")
    if not problems:
        print("PASS: candidate v1.4 binds the exact v1.3 predecessor and one proposed APPROVAL-007 API-target correction; 50 rows remain NOT_TESTED.")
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
