from __future__ import annotations

import copy
import hashlib
import json
import re
import sys
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))
from scripts import prepare_p0_owner_review_v15 as prep

G_CASES = {"P0-SOURCE-002", "P0-CONFLICT-004", "P0-EGRESS-002", "P0-RECOVERY-007", "P0-PRIVACY-002"}
P_CASES = {"P0-SOURCE-010", "P0-TEMPORAL-001", "P0-TEMPORAL-005", "P0-CONFLICT-005",
           "P0-EGRESS-001", "P0-RECOVERY-002", "P0-RECOVERY-005", "P0-RECOVERY-006",
           "P0-INJECTION-003", "P0-PRIVACY-001", "P0-OFFLINE-001", "P0-OFFLINE-002"}
FROZEN_MANIFEST_SHA256 = "adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d"
ADOPTED_INDEX_SHA256 = "9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788"
OWNER_CHOICES_SHA256 = "9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce"
HISTORICAL_SOURCE_COMMIT = prep.SOURCE_SNAPSHOT_COMMIT


def sha(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def read(root: Path, path: str) -> bytes:
    return (root / path).read_bytes()


def parse(raw: bytes, label: str) -> Any:
    def unique(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
        result: dict[str, Any] = {}
        for key, value in pairs:
            if key in result:
                raise ValueError(f"{label} has duplicate JSON key {key!r}")
            result[key] = value
        return result
    return json.loads(raw.decode("utf-8"), object_pairs_hook=unique)


def classifications(text: str) -> dict[str, str]:
    result: dict[str, str] = {}
    for line in text.splitlines():
        if not line.startswith("| P0-"):
            continue
        cells = [cell.strip() for cell in line.strip().strip("|").split("|")]
        match = re.search(r"\|\s*([APG])\.\s", line)
        if len(cells) > 1 and match:
            result[cells[0]] = match.group(1)
    return result


def historical_active_spec_digests() -> dict[str, str]:
    return prep.historical_active_spec_digests()


def verify(root: Path = ROOT) -> list[str]:
    problems: list[str] = []
    try:
        v14c_raw, v14p_raw, v14m_raw = (read(root, p) for p in (prep.V14C, prep.V14P, prep.V14M))
        c_raw, m_raw, a_raw, packet_raw = (read(root, p) for p in (prep.CANDIDATE, prep.MATRIX, prep.ADD, prep.PACKET))
        v14c, v14m = parse(v14c_raw, "v1.4 candidate"), parse(v14m_raw, "v1.4 matrix")
        candidate, matrix, addendum = parse(c_raw, "v1.5 candidate"), parse(m_raw, "v1.5 matrix"), parse(a_raw, "v1.5 gap contracts")
        manifest = parse(read(root, prep.MANIFEST), "frozen manifest")
        index_raw, choices_raw = read(root, prep.INDEX), read(root, prep.CHOICES)
        audit_raw = read(root, prep.AUDIT)
        audit = audit_raw.decode("utf-8")
        packet = packet_raw.decode("utf-8")
    except (OSError, UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        return [f"required packet input is missing or invalid: {error}"]

    protected = {
        prep.MANIFEST: FROZEN_MANIFEST_SHA256,
        prep.INDEX: ADOPTED_INDEX_SHA256,
        prep.CHOICES: OWNER_CHOICES_SHA256,
    }
    for path, expected in protected.items():
        try:
            actual = sha(read(root, path))
        except OSError:
            problems.append(f"protected input is missing: {path}")
            continue
        if actual != expected:
            problems.append(f"protected input digest differs: {path}")
    if sha(index_raw) != ADOPTED_INDEX_SHA256 or sha(choices_raw) != OWNER_CHOICES_SHA256:
        problems.append("adopted index or owner-choice bytes changed")
    if sha(audit_raw) != addendum.get("active_spec_audit", {}).get("sha256"):
        problems.append("active-spec audit digest differs from v1.5 binding")
    active_digests = addendum.get("active_spec_digests", {})
    try:
        historical_digests = historical_active_spec_digests()
    except RuntimeError as error:
        problems.append(str(error))
        historical_digests = {}
    if active_digests != historical_digests:
        problems.append(
            f"historical active-spec source digests differ from v1.5 binding at {HISTORICAL_SOURCE_COMMIT}"
        )

    if candidate.get("candidate_id") != "bhg.p0-owner-review.v1.5" or candidate.get("status") != "draft_not_adopted":
        problems.append("candidate ID or draft-only status differs")
    if candidate.get("supersedes_candidate_id") != v14c.get("candidate_id"):
        problems.append("v1.5 does not supersede exact v1.4 candidate")
    expected_parent = {"candidate_id": v14c.get("candidate_id"), "path": prep.V14C, "sha256": sha(v14c_raw)}
    if candidate.get("parent_candidate") != expected_parent:
        problems.append("candidate predecessor binding differs")
    if candidate.get("parent_packet") != {"path": prep.V14P, "sha256": sha(v14p_raw)}:
        problems.append("candidate predecessor packet binding differs")
    if candidate.get("baseline") != v14c.get("baseline"):
        problems.append("candidate changed protected baseline")
    if candidate.get("owner_review_boundary") != v14c.get("owner_review_boundary"):
        problems.append("candidate changed owner choices or adoption state")
    if candidate.get("current_preflight") != v14c.get("current_preflight"):
        problems.append("candidate changed inherited preflight")
    allowed = {"candidate_id", "created_at", "supersedes_candidate_id", "parent_candidate", "parent_packet",
               "row_oracle_test_matrix", "current_review_artifacts", "artifacts", "reference_audit_scope", "adoption_boundary"}
    for key in set(v14c) | set(candidate):
        if key not in allowed and candidate.get(key) != v14c.get(key):
            problems.append(f"candidate changed inherited field outside v1.5 review metadata: {key}")

    matrix_ref = {"path": prep.MATRIX, "sha256": sha(m_raw), "row_count": 50, "status": "draft_not_adopted"}
    if candidate.get("row_oracle_test_matrix") != matrix_ref:
        problems.append("candidate matrix path/digest/count/status differs")
    expected_current = dict(v14c.get("current_review_artifacts", {}))
    expected_current["gap_contracts"] = {"path": prep.ADD, "sha256": sha(a_raw)}
    expected_current["matrix"] = {"path": prep.MATRIX, "sha256": sha(m_raw)}
    if candidate.get("current_review_artifacts") != expected_current:
        problems.append("candidate current artifact digest bindings differ")
    for item in candidate.get("artifacts", []):
        if not isinstance(item, dict) or not isinstance(item.get("path"), str):
            problems.append("candidate has malformed artifact binding")
            continue
        try:
            if sha(read(root, item["path"])) != item.get("sha256"):
                problems.append(f"candidate artifact digest differs: {item['path']}")
        except OSError:
            problems.append(f"candidate artifact is missing: {item['path']}")

    if matrix.get("schema_version") != "bhg.p0-row-oracle-test-matrix.v1" or matrix.get("matrix_id") != "bhg.p0-row-oracle-test-matrix.v1.5":
        problems.append("matrix schema or ID differs")
    if matrix.get("status") != "draft_not_adopted" or matrix.get("parent_candidate") != expected_parent:
        problems.append("matrix status or predecessor binding differs")
    if matrix.get("previous_matrix") != {"path": prep.V14M, "sha256": sha(v14m_raw)}:
        problems.append("matrix does not bind exact v1.4 predecessor")
    if matrix.get("baseline") != v14m.get("baseline") or matrix.get("owner_review_boundary") != v14m.get("owner_review_boundary"):
        problems.append("matrix changed protected baseline or owner boundary")
    if matrix.get("execution_boundary") != v14m.get("execution_boundary"):
        problems.append("matrix changed execution evidence")
    for relative, digest in matrix.get("source_artifacts", {}).items():
        try:
            if sha(read(root, relative)) != digest:
                problems.append("matrix source artifact digest differs: " + relative)
        except OSError:
            problems.append("matrix source artifact is missing: " + relative)
    if matrix.get("rows") != v14m.get("rows"):
        problems.append("v1.5 changed one or more v1.4 row expectations or mappings")
    if matrix.get("gap_contract_review") != {
        "path": prep.ADD, "sha256": sha(a_raw), "rows": 17,
        "classification_counts": {"G": 5, "P": 12}, "status": "proposed_not_adopted"
    }:
        problems.append("matrix gap-contract overlay binding differs")

    row_ids = [row.get("case_id") for row in matrix.get("rows", [])]
    manifest_cases = manifest.get("cases")
    if manifest.get("status") != "NOT_TESTED" or not isinstance(manifest_cases, list) or len(manifest_cases) != 50:
        problems.append("manifest is not the frozen 50-row NOT_TESTED baseline")
        manifest_cases = []
    if [case.get("case_id") for case in manifest_cases] != row_ids:
        problems.append("matrix row IDs/order differ from frozen manifest")
    for case in manifest_cases:
        if case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None:
            problems.append(f"manifest case state changed: {case.get('case_id')}")
    for row in matrix.get("rows", []):
        draft = row.get("manifest_expectation_draft", {})
        if draft.get("status") != "NOT_TESTED" or draft.get("build_hash") is not None:
            problems.append(f"matrix case state changed: {row.get('case_id')}")

    found = classifications(audit)
    if len(found) != 50 or {k for k, v in found.items() if v == "G"} != G_CASES or {k for k, v in found.items() if v == "P"} != P_CASES:
        problems.append("active-spec audit classifications do not match the exact five G and twelve P rows")
    if addendum.get("schema_version") != "bhg.p0-gap-contract-review.v1" or addendum.get("review_id") != "bhg.p0-gap-contract-review.v1.0":
        problems.append("gap review schema or ID differs")
    if addendum.get("status") != "draft_not_adopted" or addendum.get("candidate_id") != candidate.get("candidate_id"):
        problems.append("gap review is not bound to the draft v1.5 candidate")
    if addendum.get("predecessor") != expected_parent:
        problems.append("gap review predecessor binding differs")
    if addendum.get("protected_baseline") != {
        "requirement_index": {"path": prep.INDEX, "sha256": ADOPTED_INDEX_SHA256, "version": "v0.6", "status": "ADOPTED"},
        "manifest": {"path": prep.MANIFEST, "sha256": FROZEN_MANIFEST_SHA256, "case_count": 50, "status": "NOT_TESTED"},
        "owner_choices": {"path": prep.CHOICES, "sha256": OWNER_CHOICES_SHA256, "status": "PRESERVED_UNCHANGED"},
    }:
        problems.append("gap review protected baseline differs")
    expected_rows = G_CASES | P_CASES
    overlay_rows = addendum.get("rows", [])
    overlay_ids = [row.get("case_id") for row in overlay_rows]
    if len(overlay_rows) != 17 or set(overlay_ids) != expected_rows or len(set(overlay_ids)) != 17:
        problems.append("gap review must contain each of the five G and twelve P rows exactly once")
    prior_rows = {row["case_id"]: row for row in v14m.get("rows", [])}
    for row in overlay_rows:
        cid = row.get("case_id")
        if cid not in prior_rows:
            continue
        if row.get("active_spec_classification") != found.get(cid):
            problems.append(f"classification differs from active-spec audit for {cid}")
        if row.get("approved_anchor_ids") != prior_rows[cid].get("approved_anchor_ids", []):
            problems.append(f"approved anchors changed for {cid}")
        if row.get("proposed_test_mapping") != prep.mapping_for(cid, prior_rows[cid]):
            problems.append(f"proposed test mapping differs from declared target for {cid}")
        fixture = row.get("synthetic_fixture", "")
        if not isinstance(fixture, str) or not fixture.startswith("synthetic-only "):
            problems.append(f"fixture is missing or not explicitly synthetic for {cid}")
        if not row.get("observable_contract") or not row.get("independent_expected_result") or not row.get("independent_oracle_observation"):
            problems.append(f"observable contract/oracle is incomplete for {cid}")
        if row.get("proposed_test_mapping", {}).get("registration") != "PROPOSED_UNREGISTERED":
            problems.append(f"mapped test is registered or misstated for {cid}")
        if row.get("proposed_test_mapping", {}).get("execution") != "BLOCKED_UNTIL_EXACT_PACKET_ADOPTION_AND_PREFLIGHT":
            problems.append(f"mapped test execution is not blocked for {cid}")
        if row.get("existing_owner_choice_open") != prior_rows[cid].get("owner_choice_open"):
            problems.append(f"owner-choice state changed for {cid}")
    if addendum.get("classification_counts") != {"A": 33, "P": 12, "G": 5}:
        problems.append("gap review classification counts differ")
    if addendum.get("scope") != {
        "all_manifest_rows_remain_not_tested": True, "mapped_tests_registered": False,
        "mapped_suite_executed": False, "provider_calls_made": False,
        "owner_choices_changed": False, "manifest_or_index_changed": False
    }:
        problems.append("gap review execution/protection boundary differs")

    for fragment in (
        f"Candidate SHA-256: {sha(c_raw)}",
        f"{prep.MATRIX}, SHA-256 {sha(m_raw)}",
        f"{prep.ADD}, SHA-256 {sha(a_raw)}",
        "All 50 manifest rows remain NOT_TESTED",
        "no mapped test is registered or executed",
        "local-only checkpoint, or device checkpoint plus an opt-in remote monotonic witness",
    ):
        if fragment not in packet:
            problems.append(f"packet omits exact digest/status/action text: {fragment}")
    for cid in expected_rows:
        if cid not in packet:
            problems.append(f"packet omits reviewed row {cid}")
    if matrix.get("execution_boundary") != {
        "mapped_suite_executed": False, "mapped_tests_registered": False, "provider_calls_made": False,
        "case_statuses": {"NOT_TESTED": 50}, "preflight_state": "INHERITED_SNAPSHOT_NOT_CURRENT_ACCEPTANCE"
    }:
        problems.append("matrix execution boundary no longer keeps all mapped work open")

    if not problems:
        print("PASS: v1.5 binds five G and twelve P proposals; protected inputs, all 50 NOT_TESTED states, and unregistered/unrun suite boundary are preserved.")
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
