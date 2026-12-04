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

from scripts import verify_p0_owner_review_v20 as v20
from scripts.p0_snapshot_reader import SnapshotMissingError, read_snapshot_bytes

P0 = "docs/evidence/p0"
BASE_COMMIT = "6d0260758c816bf534ad685c53d017ff4f843170"
V20_CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v2.0.json"
V20_PACKET = f"{P0}/2026-11-06-owner-review-packet-v2.0.md"
V12_OVERLAY = f"{P0}/2026-11-06-p0-existing-test-target-overlay-v1.2.json"
MATRIX = f"{P0}/2026-11-06-p0-row-oracle-test-matrix-v1.5.json"
MANIFEST = "fixtures/p0-manifest.json"
INDEX = f"{P0}/bhg-requirement-index-v0.6-2026-10-19.md"
ORACLE = f"{P0}/2026-11-05-p0-synthetic-oracle-test-drafts-v1.3.md"
OWNER_CHOICES = f"{P0}/2026-11-03-owner-decisions-and-open-choices-v0.9.md"
OVERLAY = f"{P0}/2026-11-06-p0-existing-test-target-overlay-v1.3.json"
CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v2.1.json"
PACKET = f"{P0}/2026-11-06-owner-review-packet-v2.1.md"
CANDIDATE_ID = "bhg.p0-owner-review.v2.1"
OVERLAY_ID = "bhg.p0-existing-test-target-overlay.v1.3"
CASE_ID = "P0-SOURCE-001"
TEST_TARGET = {
    "package": "./internal/evidence",
    "source_file": "internal/evidence/store_test.go",
    "symbol": "TestImportPreservesUTF8BytesAndValidatesExactSpan",
    "role": "exact-import-byte-and-span-support",
    "supports": "The synthetic store test independently hashes the imported byte array, reads back the exact source content, checks byte length/digest, and verifies the accepted quote is exactly the selected byte slice with UTF-8 boundary rejection.",
    "limit": "Does not submit an altered copy under a previously recorded digest or separately prove producer-original bytes when the submitted input is already altered; the P0-SOURCE-001 independent corruption oracle remains open.",
}


def sha(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def dump(value: Any) -> bytes:
    return (json.dumps(value, ensure_ascii=False, indent=2) + "\n").encode("utf-8")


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


def load(root: Path, relative: str) -> tuple[bytes, dict[str, Any]]:
    raw = (root / relative).read_bytes()
    return raw, parse(raw, relative)


def git_show(path: str) -> bytes:
    try:
        return read_snapshot_bytes(BASE_COMMIT, path)
    except SnapshotMissingError as error:
        raise ValueError(f"cannot read pinned source {BASE_COMMIT}:{path}: {error}") from error


def inspect_source(path: str, symbol: str, package: str) -> dict[str, Any]:
    raw = git_show(path)
    source = raw.decode("utf-8")
    declaration = re.search(r"^func\s+" + re.escape(symbol) + r"\s*\(", source, re.MULTILINE)
    if declaration is None:
        raise ValueError(f"{symbol} is absent from pinned source {path}")
    constraints: list[str] = []
    for line in source.splitlines()[:20]:
        if line.startswith("//go:build "):
            constraints.append(line.removeprefix("//go:build ").strip())
        elif line.startswith("// +build "):
            constraints.append(line.removeprefix("// +build ").strip())
    line_number = source.count("\n", 0, declaration.start()) + 1
    command = "go test "
    if constraints:
        command += "-tags " + ",".join(constraints) + " "
    command += f"{package} -run '^{symbol}$' -count=1"
    return {
        "source_sha256": sha(raw),
        "symbol": symbol,
        "symbol_line": line_number,
        "go_build_constraints": constraints,
        "source_presence": "EXACT_TEST_SYMBOL_PRESENT_IN_PINNED_SOURCE",
        "proposed_command_not_executed": command,
    }


def protected_inputs(root: Path, parent: dict[str, Any]) -> dict[str, bytes]:
    paths = {
        "index": INDEX,
        "manifest": MANIFEST,
        "oracle": ORACLE,
        "owner_choices": OWNER_CHOICES,
        "v20_candidate": V20_CANDIDATE,
        "v20_packet": V20_PACKET,
        "v12_overlay": V12_OVERLAY,
    }
    data = {name: (root / path).read_bytes() for name, path in paths.items()}
    expected = {
        "index": parent["baseline"]["requirement_index_sha256"],
        "manifest": parent["baseline"]["manifest_sha256"],
        "oracle": parent["current_review_artifacts"]["oracle"]["sha256"],
        "owner_choices": parent["owner_review_boundary"]["owner_choices_sha256"],
        "v12_overlay": parent["source_verified_test_mapping_increment_v1_2"]["sha256"],
    }
    for name, digest in expected.items():
        if sha(data[name]) != digest:
            raise ValueError(f"protected {name} digest differs from v2.0")
    for name, path in (("v20_candidate", V20_CANDIDATE), ("v20_packet", V20_PACKET), ("v12_overlay", V12_OVERLAY)):
        if data[name] != git_show(path):
            raise ValueError(f"v2.0 predecessor artifact changed from pinned base: {path}")
    manifest = parse(data["manifest"], "frozen P0 manifest")
    if len(manifest.get("cases", [])) != 50 or manifest.get("status") != "NOT_TESTED" or \
        any(case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None
            for case in manifest.get("cases", [])):
        raise ValueError("frozen P0 manifest is not 50 rows in NOT_TESTED state with null build hashes")
    return data


def build_overlay(root: Path = ROOT) -> bytes:
    parent_problems = v20.verify(root)
    if parent_problems:
        raise ValueError("v2.0 predecessor does not verify: " + "; ".join(parent_problems))
    parent_raw, parent = load(root, V20_CANDIDATE)
    parent_packet = (root / V20_PACKET).read_bytes()
    v12_raw, v12 = load(root, V12_OVERLAY)
    matrix_raw, matrix = load(root, MATRIX)
    protected = protected_inputs(root, parent)
    if parent.get("candidate_id") != "bhg.p0-owner-review.v2.0":
        raise ValueError("expected exact v2.0 predecessor")
    if parent.get("row_oracle_test_matrix", {}).get("sha256") != sha(matrix_raw):
        raise ValueError("v2.0 matrix digest differs")
    row = next((item for item in matrix.get("rows", []) if item.get("case_id") == CASE_ID), None)
    if row is None:
        raise ValueError(f"{CASE_ID} is absent from the inherited matrix")
    classification = row.get("active_spec_review_not_an_index_anchor", {}).get("classification")
    if classification != "A" or row.get("approved_anchor_ids") != ["R-015"]:
        raise ValueError("P0-SOURCE-001 no longer has its exact approved-anchor R-015 mapping/classification")
    if row.get("manifest_expectation_draft", {}).get("status") != "NOT_TESTED" or \
        row.get("manifest_expectation_draft", {}).get("build_hash") is not None:
        raise ValueError("P0-SOURCE-001 matrix case state or build hash changed")

    target = {
        **TEST_TARGET,
        **inspect_source(TEST_TARGET["source_file"], TEST_TARGET["symbol"], TEST_TARGET["package"]),
        "target_id": f"{CASE_ID}:exact-import-byte-and-span:existing-support-test",
        "target_kind": "existing_synthetic_behavior_test",
        "execution_state": "NOT_RUN",
        "registration_state": "PROPOSED_UNREGISTERED",
    }
    overlay = {
        "schema_version": "bhg.p0-existing-test-target-overlay.v1",
        "overlay_id": OVERLAY_ID,
        "status": "draft_not_adopted",
        "predecessor": {
            "candidate_id": parent["candidate_id"],
            "candidate_path": V20_CANDIDATE,
            "candidate_sha256": sha(parent_raw),
            "packet_path": V20_PACKET,
            "packet_sha256": sha(parent_packet),
            "prior_overlay_path": V12_OVERLAY,
            "prior_overlay_sha256": sha(v12_raw),
            "prior_overlay_id": v12.get("overlay_id"),
        },
        "source_snapshot": {
            "commit": BASE_COMMIT,
            "description": "Static git-show inspection only; no mapped test was executed.",
        },
        "row_oracle_test_matrix": {"path": MATRIX, "sha256": sha(matrix_raw)},
        "protected_baseline": {
            "requirement_index_sha256": sha(protected["index"]),
            "manifest_sha256": sha(protected["manifest"]),
            "oracle_draft_sha256": sha(protected["oracle"]),
            "owner_choices_sha256": sha(protected["owner_choices"]),
            "manifest_case_states": {"NOT_TESTED": 50},
        },
        "coverage": {
            "selected_rows": 1,
            "existing_test_targets": 1,
            "classification": classification,
            "approved_anchor_ids": ["R-015"],
            "mapped_tests_executed": False,
            "targets_registered": 0,
        },
        "execution_boundary": {
            "mapped_suite_executed": False,
            "provider_calls_made": False,
            "dispatch_enabled": False,
            "case_statuses": {"NOT_TESTED": 50},
        },
        "row": {
            "case_id": CASE_ID,
            "requirement": row["manifest_expectation_draft"]["requirement"],
            "classification": classification,
            "approved_anchor_ids": ["R-015"],
            "oracle_binding": {
                "oracle_id": row["oracle_id"],
                "oracle_sha256": parent["current_review_artifacts"]["oracle"]["sha256"],
            },
            "existing_behavior_target": target,
            "support_scope": "This target supports exact identity/readback and exact source-span behavior only; it is not a complete independent corrupted-byte acceptance oracle.",
            "remaining_acceptance_gap": row["row_specific_open_question"],
            "owner_choice_state": "INHERITED_UNCHANGED",
        },
        "exclusion_note": "This target is source-reference evidence only, remains unregistered/unrun, and leaves P0-SOURCE-001 NOT_TESTED.",
    }
    return dump(overlay)


def build_candidate(root: Path, overlay_raw: bytes) -> bytes:
    parent_raw, parent = load(root, V20_CANDIDATE)
    parent_packet = (root / V20_PACKET).read_bytes()
    v12_raw = (root / V12_OVERLAY).read_bytes()
    candidate = copy.deepcopy(parent)
    candidate["candidate_id"] = CANDIDATE_ID
    candidate["created_at"] = "2026-11-06"
    candidate["supersedes_candidate_id"] = parent["candidate_id"]
    candidate["parent_candidate"] = {
        "candidate_id": parent["candidate_id"],
        "path": V20_CANDIDATE,
        "sha256": sha(parent_raw),
    }
    candidate["parent_packet"] = {"path": V20_PACKET, "sha256": sha(parent_packet)}
    candidate["current_owner_action"] = {
        "action_id": "ADOPT-P0-V2.1",
        "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.",
        "exact_digest_location": PACKET,
    }
    candidate["source_verified_test_mapping_increment_v1_3"] = {
        "path": OVERLAY,
        "sha256": sha(overlay_raw),
        "source_snapshot_commit": BASE_COMMIT,
        "selected_rows": 1,
        "existing_test_targets": 1,
        "status": "draft_not_adopted",
        "approved_anchor_ids_only": ["R-015"],
    }
    candidate["adoption_boundary"] = (
        "Draft successor to v2.0. It adds one exact source-digest-bound reference for P0-SOURCE-001 under its approved anchor R-015, documenting existing synthetic exact-import-byte/source-span behavior and its limit. "
        "The v2.0 candidate/packet, v1.5 matrix/oracle, prior overlays, adopted index, frozen manifest, and owner choices remain unchanged. The target is not registered or run; all 50 cases remain NOT_TESTED, and the corrupted-byte oracle gap remains open."
    )
    candidate["artifacts"] = list(parent.get("artifacts", [])) + [
        {"path": V20_CANDIDATE, "sha256": sha(parent_raw), "role": "Exact v2.0 predecessor candidate; preserved unchanged."},
        {"path": V20_PACKET, "sha256": sha(parent_packet), "role": "Exact v2.0 predecessor packet; preserved unchanged."},
        {"path": V12_OVERLAY, "sha256": sha(v12_raw), "role": "Exact v1.2 predecessor source-target overlay; preserved unchanged."},
        {"path": OVERLAY, "sha256": sha(overlay_raw), "role": "One-row R-015 source reference for P0-SOURCE-001; not execution evidence."},
    ]
    return dump(candidate)


def build_packet(root: Path, overlay_raw: bytes, candidate_raw: bytes) -> bytes:
    parent_raw = (root / V20_CANDIDATE).read_bytes()
    parent_packet = (root / V20_PACKET).read_bytes()
    v12_raw = (root / V12_OVERLAY).read_bytes()
    overlay = parse(overlay_raw, "v1.3 overlay")
    candidate = parse(candidate_raw, "v2.1 candidate")
    target = overlay["row"]["existing_behavior_target"]
    constraints = ",".join(target["go_build_constraints"]) or "none"
    lines = [
        "# P0 owner-review packet: candidate v2.1",
        "",
        f"- Candidate: `{CANDIDATE_ID}`",
        f"- Candidate SHA-256: `{sha(candidate_raw)}`",
        f"- Exact predecessor: `{candidate['supersedes_candidate_id']}`, SHA-256 `{sha(parent_raw)}`",
        f"- Predecessor packet SHA-256: `{sha(parent_packet)}`",
        f"- v1.2 source-target overlay SHA-256: `{sha(v12_raw)}`",
        f"- Source-target overlay: `{OVERLAY}`, SHA-256 `{sha(overlay_raw)}`",
        f"- Pinned source snapshot: `{BASE_COMMIT}` (static source/hash/symbol inspection only; no mapped test run)",
        f"- Protected baseline: adopted index `{candidate['baseline']['requirement_index_sha256']}`; frozen manifest `{candidate['baseline']['manifest_sha256']}`; oracle `{candidate['current_review_artifacts']['oracle']['sha256']}`; owner choices `{candidate['owner_review_boundary']['owner_choices_sha256']}`.",
        "- Status: draft only; exact-digest adoption remains open.",
        "",
        "## One-row exact-byte source-reference increment",
        "",
        "This increment adds one existing synthetic behavior target for P0-SOURCE-001 (class A), using only its inherited approved anchor R-015. It preserves the v2.0 packet/candidate, previous overlays, adopted v0.6 index, frozen manifest, v1.5 matrix/oracle, and owner-choice record byte-for-byte.",
        "",
        "| Package | Exact symbol | Source file | Source SHA-256 | Line | Build constraints | Supports | Limit |",
        "| --- | --- | --- | --- | ---: | --- | --- | --- |",
        f"| `{target['package']}` | `^{target['symbol']}$` | `{target['source_file']}` | `{target['source_sha256']}` | {target['symbol_line']} | `{constraints}` | {target['supports']} | {target['limit']} |",
        "",
        "The reference documents imported-byte digest/readback and exact span behavior only. It does not cover altered bytes submitted after an earlier digest or prove recovery of unsubmitted producer-original bytes. The P0-SOURCE-001 corruption oracle remains open, and the row remains NOT_TESTED.",
        "",
        "Only R-015 is used; no proposed or adjacent anchor is promoted. No owner choice is added, settled, or inferred. P0 packet adoption and separate model-oracle adoption remain open.",
        "",
        f"Adopt exact candidate digest `{sha(candidate_raw)}` only if this source reference and its limit are accurate. Adoption approves this packet mapping/oracle contract only; it does not register or run tests, change case status, qualify the product, or authorize provider operations.",
        "",
        "All 50 cases remain NOT_TESTED with null build hashes. No mapped P0 suite ran, no provider call occurred, and dispatch remains disabled.",
        "",
        "Packet-only validation: `python scripts/verify_p0_owner_review_v21.py` and `python -m unittest scripts.test_p0_owner_review_v21`. These do not execute the mapped Go target.",
        "",
    ]
    return "\n".join(lines).encode("utf-8")


def build_outputs(root: Path = ROOT) -> dict[str, bytes]:
    overlay = build_overlay(root)
    candidate = build_candidate(root, overlay)
    packet = build_packet(root, overlay, candidate)
    return {OVERLAY: overlay, CANDIDATE: candidate, PACKET: packet}


def main() -> int:
    try:
        for relative, raw in build_outputs().items():
            path = ROOT / relative
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(raw)
            print(f"WROTE {relative} sha256={sha(raw)}")
        print("No mapped P0 tests were executed.")
        return 0
    except (OSError, UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        print(f"FAIL: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
