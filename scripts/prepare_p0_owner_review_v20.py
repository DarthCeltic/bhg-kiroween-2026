from __future__ import annotations

import copy
import hashlib
import json
import re
import sys
from pathlib import Path
from typing import Any

from scripts.p0_snapshot_reader import SnapshotMissingError, read_snapshot_bytes

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

P0 = "docs/evidence/p0"
BASE_COMMIT = "8eefb5d6ea732da6db943bc90f483ae7109d6660"
V19_CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v1.9.json"
V19_PACKET = f"{P0}/2026-11-06-owner-review-packet-v1.9.md"
V11_OVERLAY = f"{P0}/2026-11-06-p0-existing-test-target-overlay-v1.1.json"
MATRIX = f"{P0}/2026-11-06-p0-row-oracle-test-matrix-v1.5.json"
MANIFEST = "fixtures/p0-manifest.json"
INDEX = f"{P0}/bhg-requirement-index-v0.6-2026-10-19.md"
ORACLE = f"{P0}/2026-11-05-p0-synthetic-oracle-test-drafts-v1.3.md"
OWNER_CHOICES = f"{P0}/2026-11-03-owner-decisions-and-open-choices-v0.9.md"
OVERLAY = f"{P0}/2026-11-06-p0-existing-test-target-overlay-v1.2.json"
CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v2.0.json"
PACKET = f"{P0}/2026-11-06-owner-review-packet-v2.0.md"
CANDIDATE_ID = "bhg.p0-owner-review.v2.0"
OVERLAY_ID = "bhg.p0-existing-test-target-overlay.v1.2"
CASE_ID = "P0-SOURCE-010"
TEST_TARGET = {
    "package": "./internal/evidence",
    "source_file": "internal/evidence/p0_source010_correction_history_test.go",
    "symbol": "TestSyntheticSourceCorrectionRetainsExactEvidenceAndHistory",
    "role": "joined-bytes-assertion-history",
    "supports": "One synthetic store test retains exact original and corrected source bytes, independently checks their digests, preserves the old and new linked assertion versions and owner-declared lineage, and recomputes the append-only session history chain.",
    "limit": "In-memory current-process evidence only. The owner-declared predecessor is not authenticated chronology; this test does not prove protected-store/process-restart, installed-product UI, or acceptance-suite behavior.",
}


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


def git_show(path: str) -> bytes:
    try:
        return read_snapshot_bytes(BASE_COMMIT, path)
    except SnapshotMissingError as error:
        raise ValueError(f"cannot read pinned source {BASE_COMMIT}:{path}: {error}") from error


def inspect_source(path: str, symbol: str, package: str) -> dict[str, Any]:
    raw = git_show(path)
    text = raw.decode("utf-8")
    declaration = re.search(r"^func\s+" + re.escape(symbol) + r"\s*\(", text, re.MULTILINE)
    if declaration is None:
        raise ValueError(f"{symbol} is absent from pinned source {path}")
    constraints: list[str] = []
    for line in text.splitlines()[:20]:
        if line.startswith("//go:build "):
            constraints.append(line.removeprefix("//go:build ").strip())
        elif line.startswith("// +build "):
            constraints.append(line.removeprefix("// +build ").strip())
    line_number = text.count("\n", 0, declaration.start()) + 1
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
        "v19_candidate": V19_CANDIDATE,
        "v19_packet": V19_PACKET,
        "v11_overlay": V11_OVERLAY,
    }
    data = {name: (root / path).read_bytes() for name, path in paths.items()}
    expected = {
        "index": parent["baseline"]["requirement_index_sha256"],
        "manifest": parent["baseline"]["manifest_sha256"],
        "oracle": parent["current_review_artifacts"]["oracle"]["sha256"],
        "owner_choices": parent["owner_review_boundary"]["owner_choices_sha256"],
        "v11_overlay": parent["source_verified_test_mapping_increment"]["sha256"],
    }
    for name, digest in expected.items():
        if sha(data[name]) != digest:
            raise ValueError(f"protected {name} digest differs from v1.9")
    for name, path in (("v19_candidate", V19_CANDIDATE), ("v19_packet", V19_PACKET), ("v11_overlay", V11_OVERLAY)):
        if data[name] != git_show(path):
            raise ValueError(f"v1.9 predecessor artifact changed from pinned base: {path}")
    manifest = json.loads(data["manifest"].decode("utf-8"))
    if len(manifest.get("cases", [])) != 50 or manifest.get("status") != "NOT_TESTED" or \
        any(case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None
            for case in manifest.get("cases", [])):
        raise ValueError("frozen P0 manifest is not 50 rows in NOT_TESTED state with null build hashes")
    return data


def build_overlay(root: Path = ROOT) -> bytes:
    parent_raw, parent = load(root, V19_CANDIDATE)
    parent_packet = (root / V19_PACKET).read_bytes()
    v11_raw, v11 = load(root, V11_OVERLAY)
    matrix_raw, matrix = load(root, MATRIX)
    protected = protected_inputs(root, parent)
    if parent.get("candidate_id") != "bhg.p0-owner-review.v1.9":
        raise ValueError("expected exact v1.9 predecessor")
    if parent.get("row_oracle_test_matrix", {}).get("sha256") != sha(matrix_raw):
        raise ValueError("v1.9 matrix digest differs")
    row = next((item for item in matrix.get("rows", []) if item.get("case_id") == CASE_ID), None)
    if row is None or row.get("active_spec_review_not_an_index_anchor", {}).get("classification") != "P":
        raise ValueError("P0-SOURCE-010 is absent or no longer classified P")
    if row.get("approved_anchor_ids") != ["R-015"]:
        raise ValueError("P0-SOURCE-010 no longer has only approved anchor R-015")
    if row.get("manifest_expectation_draft", {}).get("status") != "NOT_TESTED" or \
        row.get("manifest_expectation_draft", {}).get("build_hash") is not None:
        raise ValueError("P0-SOURCE-010 matrix case state or build hash changed")

    target = {
        **TEST_TARGET,
        **inspect_source(TEST_TARGET["source_file"], TEST_TARGET["symbol"], TEST_TARGET["package"]),
        "target_id": f"{CASE_ID}:joined-bytes-assertion-history:existing-support-test",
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
            "candidate_path": V19_CANDIDATE,
            "candidate_sha256": sha(parent_raw),
            "packet_path": V19_PACKET,
            "packet_sha256": sha(parent_packet),
            "prior_overlay_path": V11_OVERLAY,
            "prior_overlay_sha256": sha(v11_raw),
            "prior_overlay_id": v11.get("overlay_id"),
        },
        "source_snapshot": {
            "commit": BASE_COMMIT,
            "description": "Static git-show inspection only; the mapped P0 test was not executed.",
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
            "classification": "P",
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
            "classification": "P",
            "approved_anchor_ids": ["R-015"],
            "oracle_binding": {
                "oracle_id": row["oracle_id"],
                "oracle_sha256": parent["current_review_artifacts"]["oracle"]["sha256"],
            },
            "joined_bytes_assertion_history_target": target,
            "engineering_gap_addressed": "The pinned synthetic store test directly joins exact original/corrected source bytes and independently checked digests with the retained old/new assertion versions, source lineage, and append-only session history chain.",
            "prior_v1_9_gap": row["row_specific_open_question"],
            "remaining_acceptance_limit": "This is in-memory current-process evidence only. It does not establish protected-store or process-restart durability, installed-product UI acceptance, or a P0 result.",
            "owner_choice_state": "INHERITED_UNCHANGED",
        },
        "exclusion_note": "This increment does not change the 50-row oracle/matrix or execute/register TestP0Source010. It adds a source-digest-bound support reference only; P0-SOURCE-010 remains NOT_TESTED.",
    }
    return dump(overlay)


def build_candidate(root: Path, overlay_raw: bytes) -> bytes:
    parent_raw, parent = load(root, V19_CANDIDATE)
    parent_packet = (root / V19_PACKET).read_bytes()
    v11_raw = (root / V11_OVERLAY).read_bytes()
    candidate = copy.deepcopy(parent)
    candidate["candidate_id"] = CANDIDATE_ID
    candidate["created_at"] = "2026-11-06"
    candidate["supersedes_candidate_id"] = parent["candidate_id"]
    candidate["parent_candidate"] = {
        "candidate_id": parent["candidate_id"],
        "path": V19_CANDIDATE,
        "sha256": sha(parent_raw),
    }
    candidate["parent_packet"] = {"path": V19_PACKET, "sha256": sha(parent_packet)}
    candidate["current_owner_action"] = {
        "action_id": "ADOPT-P0-V2.0",
        "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.",
        "exact_digest_location": PACKET,
    }
    candidate["source_verified_test_mapping_increment_v1_2"] = {
        "path": OVERLAY,
        "sha256": sha(overlay_raw),
        "source_snapshot_commit": BASE_COMMIT,
        "selected_rows": 1,
        "existing_test_targets": 1,
        "status": "draft_not_adopted",
        "approved_anchor_ids_only": ["R-015"],
    }
    candidate["adoption_boundary"] = (
        "Draft successor to v1.9. It adds one exact source-digest-bound reference to an existing synthetic P0-SOURCE-010 test that joins original/corrected bytes, old/new assertion versions, owner-declared lineage, and the append-only session history chain, using only the row's approved anchor R-015. "
        "The v1.9 packet, adopted index, frozen manifest, matrix, oracle draft, test map, and owner choices remain unchanged. The target is not registered or run; all 50 cases remain NOT_TESTED. In-memory test behavior does not prove protected storage, restart, or installed-product acceptance."
    )
    candidate["artifacts"] = list(parent.get("artifacts", [])) + [
        {"path": V19_CANDIDATE, "sha256": sha(parent_raw), "role": "Exact v1.9 predecessor candidate; preserved unchanged."},
        {"path": V19_PACKET, "sha256": sha(parent_packet), "role": "Exact v1.9 predecessor packet; preserved unchanged."},
        {"path": V11_OVERLAY, "sha256": sha(v11_raw), "role": "Exact v1.1 predecessor source-target overlay; preserved unchanged."},
        {"path": OVERLAY, "sha256": sha(overlay_raw), "role": "One-row approved-anchor-only reference to the joined synthetic behavior test; not execution evidence."},
    ]
    return dump(candidate)


def build_packet(root: Path, overlay_raw: bytes, candidate_raw: bytes) -> bytes:
    parent_raw = (root / V19_CANDIDATE).read_bytes()
    parent_packet = (root / V19_PACKET).read_bytes()
    v11_raw = (root / V11_OVERLAY).read_bytes()
    overlay = json.loads(overlay_raw.decode("utf-8"))
    candidate = json.loads(candidate_raw.decode("utf-8"))
    target = overlay["row"]["joined_bytes_assertion_history_target"]
    constraints = ",".join(target["go_build_constraints"]) or "none"
    lines = [
        "# P0 owner-review packet: candidate v2.0",
        "",
        f"- Candidate: `{CANDIDATE_ID}`",
        f"- Candidate SHA-256: `{sha(candidate_raw)}`",
        f"- Exact predecessor: `{candidate['supersedes_candidate_id']}`, SHA-256 `{sha(parent_raw)}`",
        f"- Predecessor packet SHA-256: `{sha(parent_packet)}`",
        f"- v1.1 source-target overlay SHA-256: `{sha(v11_raw)}`",
        f"- Joined-behavior overlay: `{OVERLAY}`, SHA-256 `{sha(overlay_raw)}`",
        f"- Pinned source snapshot: `{BASE_COMMIT}` (static file/symbol/build-tag inspection only; no mapped test run)",
        f"- Protected baseline: adopted index `{candidate['baseline']['requirement_index_sha256']}`; frozen manifest `{candidate['baseline']['manifest_sha256']}`; oracle draft `{candidate['current_review_artifacts']['oracle']['sha256']}`; owner choices `{candidate['owner_review_boundary']['owner_choices_sha256']}`.",
        "- Status: draft only; exact-digest adoption remains open.",
        "",
        "## One-row joined-history reference increment",
        "",
        "This increment adds one existing synthetic behavior target for P0-SOURCE-010 (class P), using only its inherited approved anchor R-015. It preserves the v1.9 candidate and packet, the v1.5 matrix/oracle, the v1.1 overlay, frozen manifest, adopted v0.6 index, and owner-choice record byte-for-byte.",
        "",
        "| Package | Exact symbol | Source file | Source SHA-256 | Line | Build constraints | Supports | Limit |",
        "| --- | --- | --- | --- | ---: | --- | --- | --- |",
        f"| `{target['package']}` | `^{target['symbol']}$` | `{target['source_file']}` | `{target['source_sha256']}` | {target['symbol_line']} | `{constraints}` | {target['supports']} | {target['limit']} |",
        "",
        "The source test compares both exact synthetic byte arrays and their independently computed SHA-256 digests after correction, checks the old and new assertion versions and source binding, retains the owner-declared lineage link, and independently recomputes the append-only session-history chain. The declared predecessor is an owner assertion, not verified chronology or source authenticity.",
        "",
        "### Remaining acceptance boundary",
        "",
        "The joined-bytes/assertion-history source-reference gap called out in v1.9 now has a direct existing-test target. This does not turn P0-SOURCE-010 into a pass: the test exercises an in-memory current-process store, not protected storage or process restart, and does not constitute installed UI or acceptance-campaign evidence. The frozen matrix and row oracle remain unchanged; the row remains NOT_TESTED.",
        "",
        "The only approved anchor used is R-015. Proposed R-013/R-032 refinements and other adjacent anchors are not promoted. No owner choice is added, settled, or inferred; P0 packet adoption and separate model-oracle adoption remain open.",
        "",
        f"Adopt exact candidate digest `{sha(candidate_raw)}` only if this source reference and its scope limit are accurate. Adoption approves this draft mapping/oracle contract only; it does not register or run tests, change any case state, qualify the product, or authorize provider operations.",
        "",
        "All 50 cases remain NOT_TESTED with null build hashes. No mapped P0 suite was run, no provider call occurred, and dispatch remains disabled.",
        "",
        "Packet-only validation: `python scripts/verify_p0_owner_review_v20.py` and `python -m unittest scripts.test_p0_owner_review_v20`. These commands validate the candidate and source references without executing the mapped Go test.",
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
        outputs = build_outputs()
        for relative, raw in outputs.items():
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
