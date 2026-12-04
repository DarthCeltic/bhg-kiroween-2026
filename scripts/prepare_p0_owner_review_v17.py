from __future__ import annotations

import hashlib
import json
import re
import subprocess
import sys
import tarfile
from functools import lru_cache
from io import BytesIO
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from scripts import prepare_p0_owner_review_v16 as v16
from scripts import verify_p0_owner_review_v16 as verify_v16
from scripts.p0_snapshot_reader import read_snapshot_bytes, snapshot_tree_files

P0 = "docs/evidence/p0"
V16_CANDIDATE = v16.CANDIDATE
V16_PACKET = v16.PACKET
V16_PREFLIGHT = v16.PREFLIGHT
TARGET_AUDIT = f"{P0}/2026-11-06-p0-executable-target-audit-v1.0.json"
CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v1.7.json"
PACKET = f"{P0}/2026-11-06-owner-review-packet-v1.7.md"
CANDIDATE_ID = "bhg.p0-owner-review.v1.7"
TARGET_AUDIT_ID = "bhg.p0-executable-target-audit.v1.0"
AUDIT_BASE_COMMIT = "469b2139ed50bfd7bc803310fba85cb1fb624464"


def sha(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def dump(value: Any) -> bytes:
    return (json.dumps(value, ensure_ascii=False, indent=2) + "\n").encode("utf-8")


def load(root: Path, relative: str) -> tuple[bytes, dict[str, Any]]:
    raw = (root / relative).read_bytes()
    value = json.loads(raw.decode("utf-8"), object_pairs_hook=_unique_pairs)
    if not isinstance(value, dict):
        raise ValueError(f"{relative} must be a JSON object")
    return raw, value


def _unique_pairs(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    result: dict[str, Any] = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"duplicate JSON key {key!r}")
        result[key] = value
    return result


@lru_cache(maxsize=None)
def _base_tree_snapshot(package: str) -> dict[str, bytes]:
    package_path = package.removeprefix("./")
    files = snapshot_tree_files(AUDIT_BASE_COMMIT, package_path)
    return {path: read_snapshot_bytes(AUDIT_BASE_COMMIT, path) for path in files}


@lru_cache(maxsize=None)
def _base_tree_files(package: str) -> list[str]:
    return list(_base_tree_snapshot(package))


@lru_cache(maxsize=None)
def _base_tree_text(path: str, package: str) -> str:
    raw = _base_tree_snapshot(package).get(path)
    if raw is None:
        raise ValueError(f"{path} is absent from the audited {AUDIT_BASE_COMMIT} package snapshot")
    return raw.decode("utf-8", errors="replace")


def _runner_kind(package: str) -> str:
    if package.startswith(("./internal/", "./cmd/")):
        return "go_test"
    if package == "./apps/commitments":
        return "node_test_suite"
    if package.startswith("./scripts/acceptance"):
        return "host_acceptance_procedure"
    raise ValueError(f"no reviewed runner contract for package {package!r}")


def _target_record(case_id: str, requirement: str, anchors: list[str], oracle_id: str,
                   oracle_sha256: str, role: str, target: dict[str, Any]) -> dict[str, Any]:
    package = target["package"]
    function = target["function"]
    kind = _runner_kind(package)
    all_paths = _base_tree_files(package)
    if kind == "go_test":
        package_dir = package.removeprefix("./").rstrip("/")
        go_paths = [path for path in all_paths if path.endswith(".go") and Path(path).parent.as_posix() == package_dir]
        pattern = re.compile(rf"(?m)^func\s+{re.escape(function)}\s*\(")
        found = any(pattern.search(_base_tree_text(path, package)) for path in go_paths)
        tags = ["bhg_sqlcipher"] if package == "./internal/storage/privatepersonal" else []
        command = "go test "
        if tags:
            command += "-tags=bhg_sqlcipher "
        command += f"{package} -run '^{function}$' -count=1"
        target_state = "EXACT_SYMBOL_PRESENT" if found else "EXACT_SYMBOL_NOT_IMPLEMENTED"
        safety = (
            "The exact function must exist before this command is eligible. Go test may exit successfully when -run matches no tests; "
            "a separate exact-symbol preflight is mandatory."
        )
        platform = "windows" if package == "./internal/platform/windowsisolation" else "any"
    elif kind == "node_test_suite":
        test_paths = [path for path in all_paths if path.endswith((".test.mjs", ".test.js", ".spec.mjs", ".spec.js"))]
        test_title = re.compile(r"(?m)^\s*(?:test|it)\s*\(\s*(['\"`])([^'\"`\r\n]+)\1")
        found = any(function in [match.group(2) for match in test_title.finditer(_base_tree_text(path, package))] for path in test_paths)
        command = "npm --prefix apps/commitments test"
        target_state = "EXACT_TEST_TITLE_PRESENT" if found else "EXACT_RENDERED_TEST_NOT_IMPLEMENTED"
        safety = "The package command is useful only after an exact named P0 case is added; it is not browser or installed-product evidence."
        platform = "any"
    else:
        procedure_paths = [path for path in all_paths if path.endswith((".ps1", ".py", ".sh", ".go"))]
        found = any(function in Path(path).name or function in _base_tree_text(path, package) for path in procedure_paths)
        command = None
        target_state = "EXACT_HOST_PROCEDURE_PRESENT" if found else "HOST_PROCEDURE_NOT_IMPLEMENTED"
        safety = "No executable host procedure is currently mapped; do not substitute a component/unit test for OS-level or clean-machine evidence."
        platform = "windows"

    return {
        "target_id": f"{case_id}:{role}",
        "case_id": case_id,
        "requirement": requirement,
        "approved_anchor_ids": anchors,
        "oracle_id": oracle_id,
        "oracle_sha256": oracle_sha256,
        "target_role": role,
        "package": package,
        "symbol_or_procedure": function,
        "focus": target["focus"],
        "runner_kind": kind,
        "platform": platform,
        "command_after_exact_target_exists": command,
        "target_implementation_state_at_base": target_state,
        "registration_state": "PROPOSED_UNREGISTERED",
        "execution_state": "BLOCKED_UNTIL_OWNER_ADOPTION_TARGET_IMPLEMENTATION_AND_FRESH_PREFLIGHT",
        "execution_guard": safety,
    }


def build_target_audit(root: Path = ROOT) -> bytes:
    v16_candidate_raw, v16_candidate = load(root, V16_CANDIDATE)
    preflight_raw, preflight = load(root, V16_PREFLIGHT)
    manifest_raw = (root / v16_candidate["baseline"]["manifest_path"]).read_bytes()
    index_raw = (root / v16_candidate["baseline"]["requirement_index_path"]).read_bytes()
    choices_raw = (root / v16_candidate["owner_review_boundary"]["owner_choices_path"]).read_bytes()
    targets: list[dict[str, Any]] = []
    for row in preflight.get("rows", []):
        if not isinstance(row, dict):
            continue
        target_map = row.get("test_mapping", {})
        mapping_targets = [("primary", target_map.get("primary"))]
        mapping_targets.extend((f"companion-{index}", target)
                               for index, target in enumerate(target_map.get("companions", []), start=1))
        oracle = row.get("oracle", {})
        oracle_digest = sha(json.dumps(oracle, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode("utf-8"))
        for role, target in mapping_targets:
            if not isinstance(target, dict) or not all(isinstance(target.get(key), str) and target[key].strip()
                                                        for key in ("package", "function", "focus")):
                raise ValueError(f"{row.get('case_id')} has an incomplete {role} target")
            targets.append(_target_record(
                row["case_id"], row["manifest"]["requirement"],
                row["requirement_and_proof_boundary"]["approved_anchor_ids"],
                oracle["oracle_id"], oracle_digest, role, target,
            ))

    kind_counts: dict[str, int] = {}
    implementation_counts: dict[str, int] = {}
    for target in targets:
        kind = target["runner_kind"]
        state = target["target_implementation_state_at_base"]
        kind_counts[kind] = kind_counts.get(kind, 0) + 1
        implementation_counts[state] = implementation_counts.get(state, 0) + 1

    audit = {
        "schema_version": "bhg.p0-executable-target-audit.v1",
        "audit_id": TARGET_AUDIT_ID,
        "status": "draft_not_adopted",
        "source_snapshot": {
            "commit": AUDIT_BASE_COMMIT,
            "description": "Exact committed source tree inspected for target presence; target code was not modified by this packet slice.",
        },
        "candidate_context": {
            "candidate_id": v16_candidate.get("candidate_id"),
            "candidate_path": V16_CANDIDATE,
            "candidate_sha256": sha(v16_candidate_raw),
            "row_preflight_path": V16_PREFLIGHT,
            "row_preflight_sha256": sha(preflight_raw),
        },
        "protected_baseline": {
            "manifest_path": v16_candidate["baseline"]["manifest_path"],
            "manifest_sha256": sha(manifest_raw),
            "requirement_index_path": v16_candidate["baseline"]["requirement_index_path"],
            "requirement_index_sha256": sha(index_raw),
            "owner_choices_path": v16_candidate["owner_review_boundary"]["owner_choices_path"],
            "owner_choices_sha256": sha(choices_raw),
            "case_states": {"NOT_TESTED": 50},
        },
        "coverage": {
            "manifest_rows": 50,
            "mapped_rows": len(preflight.get("rows", [])),
            "target_records": len(targets),
            "runner_kinds": dict(sorted(kind_counts.items())),
            "target_implementation_states_at_base": dict(sorted(implementation_counts.items())),
            "targets_registered": 0,
            "mapped_suite_executed": False,
        },
        "execution_boundary": {
            "mapped_tests_registered": False,
            "mapped_suite_executed": False,
            "product_acceptance_preflight": "NOT_PERFORMED",
            "provider_calls_made": False,
            "dispatch_enabled": False,
            "case_statuses": {"NOT_TESTED": 50},
        },
        "interpretation": (
            "A row mapping names a proposed target; it does not prove that a test exists or can be executed. "
            "Commands below are future runner contracts. Targets absent from the bound source snapshot remain unimplemented. "
            "Installed/browser/OS acceptance requires its named host procedure and retained evidence."
        ),
        "targets": targets,
    }
    return v16.dump(audit)


def build_outputs(root: Path = ROOT) -> dict[str, bytes]:
    v16_candidate_raw, v16_candidate = load(root, V16_CANDIDATE)
    v16_packet_raw = (root / V16_PACKET).read_bytes()
    audit_raw = build_target_audit(root)
    audit = json.loads(audit_raw.decode("utf-8"), object_pairs_hook=_unique_pairs)

    candidate = dict(v16_candidate)
    candidate.update({
        "candidate_id": CANDIDATE_ID,
        "created_at": "2026-11-06",
        "supersedes_candidate_id": v16_candidate["candidate_id"],
        "parent_candidate": {"candidate_id": v16_candidate["candidate_id"], "path": V16_CANDIDATE,
                             "sha256": sha(v16_candidate_raw)},
        "parent_packet": {"path": V16_PACKET, "sha256": sha(v16_packet_raw)},
        "current_owner_action": {
            "action_id": "ADOPT-P0-V1.7",
            "state": "OPEN_OWNER_ACTION",
            "required_before": "Register or run any mapped P0 case.",
            "exact_digest_location": PACKET,
        },
        "executable_target_audit": {"path": TARGET_AUDIT, "sha256": sha(audit_raw),
                                     "target_count": audit["coverage"]["target_records"],
                                     "status": "draft_not_adopted"},
        "adoption_boundary": (
            "Draft successor to v1.6. Preserves the v1.6 row-to-requirement map, approved-anchor references, oracle drafts, and exact open owner choices. "
            "Adds a digest-bound runner/implementation audit that separates planned target mappings from tests actually present. "
            "Adoption does not register or run the mapped suite; missing targets must be implemented and a fresh product preflight completed afterward. "
            "The frozen manifest and adopted v0.6 index remain unchanged; every case remains NOT_TESTED."
        ),
    })
    artifacts = list(candidate.get("artifacts", []))
    for path, raw, role in (
        (V16_CANDIDATE, v16_candidate_raw, "Exact predecessor candidate v1.6; preserved unchanged."),
        (V16_PACKET, v16_packet_raw, "Exact predecessor packet v1.6; preserved unchanged."),
        (V16_PREFLIGHT, (root / V16_PREFLIGHT).read_bytes(), "Inherited exact 50-row requirement/oracle/test mapping preflight."),
        (TARGET_AUDIT, audit_raw, "Target-by-target runner contract and implementation-state snapshot; not execution evidence."),
    ):
        if not any(isinstance(item, dict) and item.get("path") == path for item in artifacts):
            artifacts.append({"path": path, "sha256": sha(raw), "role": role})
    candidate["artifacts"] = artifacts
    candidate["current_review_artifacts"] = dict(candidate.get("current_review_artifacts", {}))
    candidate["current_review_artifacts"]["executable_target_audit"] = {"path": TARGET_AUDIT, "sha256": sha(audit_raw)}
    candidate_raw = v16.dump(candidate)

    lines = [
        "# P0 owner-review packet: candidate v1.7",
        "",
        f"- Candidate: `{CANDIDATE_ID}`",
        f"- Candidate SHA-256: `{sha(candidate_raw)}`",
        f"- Exact predecessor: `{v16_candidate['candidate_id']}`, SHA-256 `{sha(v16_candidate_raw)}`",
        f"- Inherited row preflight: `{V16_PREFLIGHT}`, SHA-256 `{sha((root / V16_PREFLIGHT).read_bytes())}`",
        f"- Runner audit: `{TARGET_AUDIT}`, SHA-256 `{sha(audit_raw)}`",
        f"- Protected baseline: adopted v0.6 index `{audit['protected_baseline']['requirement_index_sha256']}`; frozen manifest `{audit['protected_baseline']['manifest_sha256']}`; owner choices `{audit['protected_baseline']['owner_choices_sha256']}`.",
        "- Status: draft only; exact-digest adoption remains open.",
        "",
        "## What changed",
        "",
        "Candidate v1.7 preserves every v1.6 row mapping, approved-anchor reference, independent oracle draft, and exact open owner choice. It adds the missing distinction between a proposed test target and an implemented, executable test. The audit binds 50 manifest rows to the same row map and inventories all primary and companion targets against one exact source snapshot.",
        "",
        f"The audit records {audit['coverage']['target_records']} target contracts across {len(audit['coverage']['runner_kinds'])} runner types. Exact target state at the bound source snapshot: `{json.dumps(audit['coverage']['target_implementation_states_at_base'], sort_keys=True)}`. These counts do not mean tests passed.",
        "",
        "## Target mapping and execution boundary",
        "",
        "Go targets receive an exact `go test <package> -run '^<symbol>$' -count=1` command template (with `bhg_sqlcipher` where required). A zero-test Go command can exit 0, so the exact-symbol preflight is mandatory. UI targets use the app test suite only after the exact P0 test is implemented; that suite does not substitute for a fresh rendered/installed acceptance. Host targets remain blocked where no exact host procedure exists.",
        "",
        "All targets remain proposed and unregistered. No mapped suite was run. No provider calls or dispatch were enabled. Product acceptance preflight was not performed. The command templates are not authorization to run the suite; first adopt this exact packet, implement missing target cases, then produce a fresh target-presence and product preflight.",
        "",
        "| Case | Role | Runner | Exact target | State at source snapshot |",
        "| --- | --- | --- | --- | --- |",
    ]
    for target in audit["targets"]:
        lines.append(
            f"| {target['case_id']} | {target['target_role']} | {target['runner_kind']} | "
            f"`{target['package']}` / `{target['symbol_or_procedure']}` | {target['target_implementation_state_at_base']} |"
        )
    lines += [
        "",
        "## Owner adoption action",
        "",
        f"Review and adopt the exact candidate SHA-256 `{sha(candidate_raw)}` as the P0 row mapping/oracle/runner-contract packet. Adoption confirms the reviewed requirements and test contracts only; it does not mark a case tested, register tests, authorize provider operations, or claim that missing target code exists.",
        "",
        "Keep `P0-PRIVACY-002`'s checkpoint choice open exactly as inherited. Keep model-oracle adoption and OFFLINE-002 thresholds open. Do not change any row-specific owner choices.",
        "",
        "## Protected status",
        "",
        "The v0.6 index, frozen 50-case manifest, and owner-choice file are unchanged. All 50 cases remain NOT_TESTED with null build hashes. This packet did not run the mapped suite, perform the product acceptance preflight, contact a provider, or enable dispatch.",
        "",
        "Verify this packet with `python scripts/verify_p0_owner_review_v17.py` and `python -m unittest scripts.test_p0_owner_review_v17`. These validate packet consistency only; neither runs the mapped P0 suite.",
        "",
    ]
    return {TARGET_AUDIT: audit_raw, CANDIDATE: candidate_raw, PACKET: "\n".join(lines).encode("utf-8")}


def main() -> int:
    problems = verify_v16.verify(ROOT)
    if problems:
        for problem in problems:
            print(f"FAIL: v1.6 predecessor: {problem}", file=sys.stderr)
        return 1
    outputs = build_outputs(ROOT)
    for relative, raw in outputs.items():
        target = ROOT / relative
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(raw)
        print(f"{relative} {sha(raw)}")
    print(f"candidate_sha256 {sha(outputs[CANDIDATE])}")
    print(f"target_audit_sha256 {sha(outputs[TARGET_AUDIT])}")
    print(f"packet_sha256 {sha(outputs[PACKET])}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
