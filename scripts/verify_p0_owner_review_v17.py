from __future__ import annotations

import hashlib
import json
import sys
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from scripts import prepare_p0_owner_review_v17 as prep
from scripts import verify_p0_owner_review_v16 as v16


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


def verify(root: Path = ROOT) -> list[str]:
    problems = v16.verify(root)
    try:
        candidate_raw = (root / prep.CANDIDATE).read_bytes()
        packet_raw = (root / prep.PACKET).read_bytes()
        audit_raw = (root / prep.TARGET_AUDIT).read_bytes()
        candidate = parse(candidate_raw, "v1.7 candidate")
        audit = parse(audit_raw, "v1.7 target audit")
        packet = packet_raw.decode("utf-8")
        parent_raw = (root / prep.V16_CANDIDATE).read_bytes()
        parent_packet_raw = (root / prep.V16_PACKET).read_bytes()
        parent = parse(parent_raw, "v1.6 candidate")
        preflight_raw = (root / prep.V16_PREFLIGHT).read_bytes()
        preflight = parse(preflight_raw, "v1.6 preflight")
    except (OSError, UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        return problems + [f"v1.7 review input is missing or invalid: {error}"]

    expected_outputs = prep.build_outputs(root)
    for relative, expected in expected_outputs.items():
        try:
            actual = (root / relative).read_bytes()
        except OSError:
            problems.append(f"v1.7 generated artifact is missing: {relative}")
            continue
        if actual != expected:
            problems.append(f"v1.7 artifact differs from its exact bound inputs: {relative}")

    if candidate.get("candidate_id") != prep.CANDIDATE_ID or candidate.get("status") != "draft_not_adopted":
        problems.append("v1.7 candidate identity or draft-only status differs")
    if candidate.get("supersedes_candidate_id") != parent.get("candidate_id") or candidate.get("parent_candidate") != {
        "candidate_id": parent.get("candidate_id"), "path": prep.V16_CANDIDATE, "sha256": sha(parent_raw)
    }:
        problems.append("v1.7 candidate does not bind the exact v1.6 parent")
    if candidate.get("parent_packet") != {"path": prep.V16_PACKET, "sha256": sha(parent_packet_raw)}:
        problems.append("v1.7 candidate does not bind the exact v1.6 packet")
    if candidate.get("baseline") != parent.get("baseline") or \
        candidate.get("owner_review_boundary") != parent.get("owner_review_boundary"):
        problems.append("v1.7 changed the inherited protected baseline or owner choices")
    if candidate.get("row_mapping_preflight") != parent.get("row_mapping_preflight") or \
        candidate.get("current_preflight") != parent.get("current_preflight"):
        problems.append("v1.7 changed the inherited row map or product preflight")
    if candidate.get("current_owner_action") != {
        "action_id": "ADOPT-P0-V1.7",
        "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.",
        "exact_digest_location": prep.PACKET,
    }:
        problems.append("v1.7 current owner-adoption action is missing or no longer open")
    if candidate.get("executable_target_audit") != {
        "path": prep.TARGET_AUDIT,
        "sha256": sha(audit_raw),
        "target_count": audit.get("coverage", {}).get("target_records"),
        "status": "draft_not_adopted",
    }:
        problems.append("v1.7 candidate target-audit binding differs")

    parent_rows = preflight.get("rows", [])
    target_rows = audit.get("targets", [])
    target_case_ids = [target.get("case_id") for target in target_rows if isinstance(target, dict)]
    expected_target_count = sum(
        1 + len(row.get("test_mapping", {}).get("companions", []))
        for row in parent_rows if isinstance(row, dict)
    )
    if len(target_rows) != expected_target_count or len(set(target.get("target_id") for target in target_rows if isinstance(target, dict))) != expected_target_count:
        problems.append("v1.7 target audit has missing or duplicate primary/companion target records")
    if set(target_case_ids) != {row.get("case_id") for row in parent_rows if isinstance(row, dict)}:
        problems.append("v1.7 target audit does not cover each mapped row")
    if audit.get("coverage", {}).get("manifest_rows") != 50 or \
        audit.get("coverage", {}).get("mapped_rows") != 50 or \
        audit.get("coverage", {}).get("target_records") != expected_target_count:
        problems.append("v1.7 target audit coverage does not reconcile")
    if audit.get("execution_boundary") != {
        "mapped_tests_registered": False,
        "mapped_suite_executed": False,
        "product_acceptance_preflight": "NOT_PERFORMED",
        "provider_calls_made": False,
        "dispatch_enabled": False,
        "case_statuses": {"NOT_TESTED": 50},
    }:
        problems.append("v1.7 target audit execution boundary is not preparation-only")
    if audit.get("source_snapshot", {}).get("commit") != prep.AUDIT_BASE_COMMIT:
        problems.append("v1.7 target audit source snapshot commit differs")

    rows_by_case = {row.get("case_id"): row for row in parent_rows if isinstance(row, dict)}
    mapped_targets: dict[tuple[str, str], dict[str, Any]] = {}
    for row in parent_rows:
        if not isinstance(row, dict):
            continue
        mapping = row.get("test_mapping", {})
        mapped_targets[(row.get("case_id"), "primary")] = mapping.get("primary", {})
        for index, target in enumerate(mapping.get("companions", []), start=1):
            mapped_targets[(row.get("case_id"), f"companion-{index}")] = target
    for target in target_rows:
        if not isinstance(target, dict):
            problems.append("v1.7 target audit includes a non-object entry")
            continue
        key = (target.get("case_id"), target.get("target_role"))
        source = mapped_targets.get(key)
        row = rows_by_case.get(target.get("case_id"), {})
        if source is None:
            problems.append(f"v1.7 target {target.get('target_id')!r} has no exact parent mapping")
            continue
        if target.get("package") != source.get("package") or \
            target.get("symbol_or_procedure") != source.get("function") or \
            target.get("focus") != source.get("focus"):
            problems.append(f"v1.7 target {target.get('target_id')!r} diverges from its mapped package/symbol/focus")
        if target.get("requirement") != row.get("manifest", {}).get("requirement") or \
            target.get("approved_anchor_ids") != row.get("requirement_and_proof_boundary", {}).get("approved_anchor_ids"):
            problems.append(f"v1.7 target {target.get('target_id')!r} changes the row requirement or approved-anchor set")
        if target.get("oracle_id") != row.get("oracle", {}).get("oracle_id"):
            problems.append(f"v1.7 target {target.get('target_id')!r} is detached from its approved-anchor oracle draft")
        if target.get("registration_state") != "PROPOSED_UNREGISTERED" or \
            target.get("execution_state") != "BLOCKED_UNTIL_OWNER_ADOPTION_TARGET_IMPLEMENTATION_AND_FRESH_PREFLIGHT":
            problems.append(f"v1.7 target {target.get('target_id')!r} is not blocked pending adoption and implementation")

    if f"Candidate SHA-256: `{sha(candidate_raw)}`" not in packet or \
        f"`{prep.TARGET_AUDIT}`, SHA-256 `{sha(audit_raw)}`" not in packet or \
        "All 50 cases remain NOT_TESTED with null build hashes." not in packet or \
        "All targets remain proposed and unregistered." not in packet:
        problems.append("v1.7 packet omits exact digests or protected execution/status boundaries")
    for target in target_rows:
        target_id = target.get("target_id") if isinstance(target, dict) else None
        if not isinstance(target_id, str) or f"| {target.get('case_id')} | {target.get('target_role')} |" not in packet:
            problems.append(f"v1.7 packet omits target {target_id!r}")
    if not problems:
        print("PASS: v1.7 binds 50 inherited requirement/oracle rows and all mapped runner targets; missing target implementations remain blocked, manifest stays NOT_TESTED, and no mapped suite ran.")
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
