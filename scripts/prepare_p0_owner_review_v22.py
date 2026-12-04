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

from scripts import prepare_p0_owner_review_v21 as v21
from scripts import verify_p0_owner_review_v21 as verify_v21
from scripts.p0_snapshot_reader import SnapshotMissingError, read_snapshot_bytes

P0 = "docs/evidence/p0"
V21_COMMIT = "85c6bcf7ddfb88ca9cbf379177d4e2bbe50e95a7"
V21_CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v2.1.json"
V21_PACKET = f"{P0}/2026-11-06-owner-review-packet-v2.1.md"
V13_OVERLAY = f"{P0}/2026-11-06-p0-existing-test-target-overlay-v1.3.json"
MATRIX = v21.MATRIX
MANIFEST = v21.MANIFEST
INDEX = v21.INDEX
ORACLE = v21.ORACLE
OWNER_CHOICES = v21.OWNER_CHOICES
OVERLAY = f"{P0}/2026-11-06-p0-existing-test-target-overlay-v1.4.json"
CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v2.2.json"
PACKET = f"{P0}/2026-11-06-owner-review-packet-v2.2.md"
CANDIDATE_ID = "bhg.p0-owner-review.v2.2"
OVERLAY_ID = "bhg.p0-existing-test-target-overlay.v1.4"
CASE_ID = "P0-SOURCE-001"
SOURCE_FILE = "internal/evidence/store_test.go"
RELATED_TEST = "TestImportFromEventBodyPreservesOriginAndIsIdempotent"
PROPOSED_TEST = "TestP0Source001"
PROPOSED_FILE = "internal/evidence/p0_source001_corrupted_bytes_test.go"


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


def load(root: Path, path: str) -> tuple[bytes, dict[str, Any]]:
    raw = (root / path).read_bytes()
    return raw, parse(raw, path)


def git_show(commit: str, path: str) -> bytes:
    try:
        return read_snapshot_bytes(commit, path)
    except SnapshotMissingError as error:
        raise ValueError(f"cannot read pinned source {commit}:{path}: {error}") from error


def inspect_source(path: str, symbol: str) -> dict[str, Any]:
    raw = git_show(V21_COMMIT, path)
    source = raw.decode("utf-8")
    declaration = re.search(r"^func\s+" + re.escape(symbol) + r"\s*\(", source, re.MULTILINE)
    if declaration is None:
        raise ValueError(f"{symbol} is absent from pinned source {path}")
    line = source.count("\n", 0, declaration.start()) + 1
    return {"source_sha256": sha(raw), "symbol": symbol, "symbol_line": line,
            "source_presence": "EXACT_TEST_SYMBOL_PRESENT_IN_PINNED_SOURCE"}


def build_overlay(root: Path = ROOT) -> bytes:
    problems = verify_v21.verify(root)
    if problems:
        raise ValueError("v2.1 predecessor does not verify: " + "; ".join(problems))
    v21_raw, parent = load(root, V21_CANDIDATE)
    v21_packet = (root / V21_PACKET).read_bytes()
    v13_raw = (root / V13_OVERLAY).read_bytes()
    matrix_raw, matrix = load(root, MATRIX)
    row = next((item for item in matrix.get("rows", []) if item.get("case_id") == CASE_ID), None)
    if row is None or row.get("approved_anchor_ids") != ["R-015"]:
        raise ValueError("P0-SOURCE-001 must retain only its approved R-015 anchor")
    if row.get("manifest_expectation_draft", {}).get("status") != "NOT_TESTED" or \
        row.get("manifest_expectation_draft", {}).get("build_hash") is not None:
        raise ValueError("P0-SOURCE-001 matrix status/hash changed")

    audit = inspect_source(SOURCE_FILE, RELATED_TEST)
    source_text = git_show(V21_COMMIT, SOURCE_FILE).decode("utf-8")
    if re.search(r"^func\s+" + re.escape(PROPOSED_TEST) + r"\s*\(", source_text, re.MULTILINE):
        raise ValueError(f"{PROPOSED_TEST} now exists in the pinned source; use an implemented-target overlay instead")
    related = {
        "package": "./internal/evidence",
        "source_file": SOURCE_FILE,
        "symbol": RELATED_TEST,
        "role": "related_partial_origin-conflict-and-readback-evidence",
        "supports": "The test reads back the original event body and expects a changed body under the same event identity and payload digest to return ErrSourceOriginConflict.",
        "limit": "It does not independently compute the original and altered byte-array digests, assert byte-for-byte original readback after the rejected altered replay, or model preservation of separately supplied producer-original bytes.",
        **audit,
    }
    draft = {
        "target_id": f"{CASE_ID}:independent-corrupted-byte-oracle:proposed-unimplemented-test",
        "target_kind": "unimplemented_acceptance_test_draft",
        "package": "./internal/evidence",
        "planned_source_file": PROPOSED_FILE,
        "symbol": PROPOSED_TEST,
        "implementation_state": "NOT_IMPLEMENTED",
        "registration_state": "PROPOSED_UNREGISTERED",
        "execution_state": "NOT_RUN",
        "proposed_command_not_executed": f"go test ./internal/evidence -run '^{PROPOSED_TEST}$' -count=1",
        "oracle_contract": [
            "Construct separate synthetic producer-original bytes and a copy; independently compute H0 over the exact original array outside the import path.",
            "After recording H0, alter one byte in a copy and submit the altered array with the expected prior digest H0 through the candidate import boundary.",
            "Reject or mark integrity failure; never accept the altered array under H0, and never create an accepted assertion citing the mismatched digest.",
            "Read back and byte-compare the exact original only when the original array was separately supplied and retained; do not claim recovery of bytes the importer never received.",
            "Independently compute the altered-array digest and prove it differs from H0; assert failed alteration leaves retained original bytes, source digest, and history unchanged.",
        ],
        "implementation_seam_open": "The current Store.Import computes a digest from bytes at arrival and has no input for a previously recorded expected digest plus separately retained producer-original bytes; implementation needs an explicit synthetic candidate-boundary contract before this test can be authored as an executable test.",
    }
    overlay = {
        "schema_version": "bhg.p0-existing-test-target-overlay.v1",
        "overlay_id": OVERLAY_ID,
        "status": "draft_not_adopted",
        "predecessor": {
            "candidate_id": parent["candidate_id"],
            "candidate_path": V21_CANDIDATE,
            "candidate_sha256": sha(v21_raw),
            "packet_path": V21_PACKET,
            "packet_sha256": sha(v21_packet),
            "prior_overlay_path": V13_OVERLAY,
            "prior_overlay_sha256": sha(v13_raw),
            "prior_overlay_id": parse(v13_raw, "v1.3 overlay").get("overlay_id"),
        },
        "source_snapshot": {"commit": V21_COMMIT, "description": "Pinned source audit only; the proposed P0 test is not implemented or run."},
        "row_oracle_test_matrix": {"path": MATRIX, "sha256": sha(matrix_raw)},
        "protected_baseline": {
            "requirement_index_sha256": parent["baseline"]["requirement_index_sha256"],
            "manifest_sha256": parent["baseline"]["manifest_sha256"],
            "oracle_draft_sha256": parent["current_review_artifacts"]["oracle"]["sha256"],
            "owner_choices_sha256": parent["owner_review_boundary"]["owner_choices_sha256"],
            "manifest_case_states": {"NOT_TESTED": 50},
        },
        "coverage": {"selected_rows": 1, "existing_exact_oracles": 0, "related_partial_tests": 1,
                      "unimplemented_test_drafts": 1, "approved_anchor_ids": ["R-015"],
                      "mapped_tests_executed": False, "targets_registered": 0},
        "execution_boundary": {"mapped_suite_executed": False, "provider_calls_made": False,
                               "dispatch_enabled": False, "case_statuses": {"NOT_TESTED": 50}},
        "row": {
            "case_id": CASE_ID,
            "requirement": row["manifest_expectation_draft"]["requirement"],
            "classification": row["active_spec_review_not_an_index_anchor"]["classification"],
            "approved_anchor_ids": ["R-015"],
            "oracle_binding": {"oracle_id": row["oracle_id"],
                               "oracle_sha256": parent["current_review_artifacts"]["oracle"]["sha256"]},
            "related_partial_test_audit": related,
            "unimplemented_test_draft": draft,
            "existing_exact_oracle_found": False,
            "remaining_acceptance_gap": row["row_specific_open_question"],
            "owner_choice_state": "INHERITED_UNCHANGED",
        },
        "exclusion_note": "No existing test fully covers independent original/altered digests and retained-original behavior. The proposed target is an unimplemented contract, not evidence; P0-SOURCE-001 remains NOT_TESTED.",
    }
    return dump(overlay)


def build_candidate(root: Path, overlay_raw: bytes) -> bytes:
    parent_raw, parent = load(root, V21_CANDIDATE)
    parent_packet = (root / V21_PACKET).read_bytes()
    v13_raw = (root / V13_OVERLAY).read_bytes()
    candidate = copy.deepcopy(parent)
    candidate["candidate_id"] = CANDIDATE_ID
    candidate["created_at"] = "2026-11-06"
    candidate["supersedes_candidate_id"] = parent["candidate_id"]
    candidate["parent_candidate"] = {"candidate_id": parent["candidate_id"],
                                      "path": V21_CANDIDATE, "sha256": sha(parent_raw)}
    candidate["parent_packet"] = {"path": V21_PACKET, "sha256": sha(parent_packet)}
    candidate["current_owner_action"] = {
        "action_id": "ADOPT-P0-V2.2", "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.", "exact_digest_location": PACKET,
    }
    candidate["source_verified_test_mapping_increment_v1_4"] = {
        "path": OVERLAY, "sha256": sha(overlay_raw), "source_snapshot_commit": V21_COMMIT,
        "selected_rows": 1, "related_partial_tests": 1, "unimplemented_test_drafts": 1,
        "status": "draft_not_adopted", "approved_anchor_ids_only": ["R-015"],
    }
    candidate["adoption_boundary"] = (
        "Draft successor to v2.1. It records that no existing exact P0-SOURCE-001 corruption/original-byte oracle was found, binds one related partial test by exact source digest, and supplies a clearly unimplemented test contract under the inherited approved anchor R-015. "
        "The unimplemented contract is not executable evidence and leaves the importer seam, adoption, and acceptance open. Frozen index, manifest, matrix, oracle, and owner choices remain unchanged; all 50 rows stay NOT_TESTED."
    )
    candidate["artifacts"] = list(parent.get("artifacts", [])) + [
        {"path": V21_CANDIDATE, "sha256": sha(parent_raw), "role": "Exact v2.1 predecessor candidate; preserved unchanged."},
        {"path": V21_PACKET, "sha256": sha(parent_packet), "role": "Exact v2.1 predecessor packet; preserved unchanged."},
        {"path": V13_OVERLAY, "sha256": sha(v13_raw), "role": "Exact v1.3 predecessor source-target overlay; preserved unchanged."},
        {"path": OVERLAY, "sha256": sha(overlay_raw), "role": "R-015 partial-test audit plus unimplemented corruption/original-byte oracle contract; not execution evidence."},
    ]
    return dump(candidate)


def build_packet(root: Path, overlay_raw: bytes, candidate_raw: bytes) -> bytes:
    parent_raw = (root / V21_CANDIDATE).read_bytes()
    parent_packet = (root / V21_PACKET).read_bytes()
    overlay = parse(overlay_raw, "v1.4 overlay")
    target = overlay["row"]["unimplemented_test_draft"]
    related = overlay["row"]["related_partial_test_audit"]
    lines = [
        "# P0 owner-review packet: candidate v2.2", "",
        f"- Candidate: `{CANDIDATE_ID}`",
        f"- Candidate SHA-256: `{sha(candidate_raw)}`",
        f"- Exact predecessor: `{overlay['predecessor']['candidate_id']}`, SHA-256 `{sha(parent_raw)}`",
        f"- Predecessor packet SHA-256: `{sha(parent_packet)}`",
        f"- Source-target overlay: `{OVERLAY}`, SHA-256 `{sha(overlay_raw)}`",
        f"- Pinned source snapshot: `{V21_COMMIT}` (source audit only; no mapped test executed)",
        f"- Protected baseline: adopted index `{overlay['protected_baseline']['requirement_index_sha256']}`; frozen manifest `{overlay['protected_baseline']['manifest_sha256']}`; oracle `{overlay['protected_baseline']['oracle_draft_sha256']}`; owner choices `{overlay['protected_baseline']['owner_choices_sha256']}`.",
        "- Status: draft only; exact-digest adoption remains open.", "",
        "## P0-SOURCE-001 corruption/original-byte audit", "",
        "No existing test is a complete independent corruption/original-byte oracle. The related partial test is source-digest bound below; it checks exact original event-body readback and rejects a changed body under the same event identity, but does not independently hash the original and altered byte arrays or assert the original remains unchanged after the rejected altered replay.",
        "",
        "| Related partial test | Source file SHA-256 | Line | Classification |",
        "| --- | --- | ---: | --- |",
        f"| `{related['symbol']}` | `{related['source_sha256']}` | {related['symbol_line']} | related evidence only; not the P0 oracle |",
        "",
        "### Proposed test contract (UNIMPLEMENTED; not registered or run)", "",
        f"- Approved anchor: `R-015` only.",
        f"- Proposed package/file/symbol: `{target['package']}` / `{target['planned_source_file']}` / `{target['symbol']}`.",
        f"- Status: `{target['implementation_state']}`, `{target['registration_state']}`, `{target['execution_state']}`.",
        "- Oracle: independently hash separate synthetic original and altered arrays; submit the altered copy against the already recorded original digest; reject/mark integrity failure; read back and compare retained original only when it was separately supplied; prove failed alteration leaves prior source/history unchanged; create no assertion for the mismatch.",
        f"- Missing implementation seam: {target['implementation_seam_open']}",
        f"- Command draft only: `{target['proposed_command_not_executed']}` (not executed).",
        "",
        "R-015 remains the only anchor. This packet does not invent or settle owner choices. The unimplemented contract does not satisfy P0-SOURCE-001 and does not authorize adoption as tested evidence.",
        "",
        "All 50 cases remain NOT_TESTED with null build hashes. The mapped suite was not run; provider calls were not made; dispatch remains disabled. P0 packet and model-oracle adoption remain open.",
        "",
        f"Adopt exact candidate digest `{sha(candidate_raw)}` only if the partial-test assessment and unimplemented contract are accurate. Adoption would approve this draft packet only; it would not implement/register/run the test, change case status, qualify the product, or authorize provider operations.",
        "",
        "Packet-only validation: `python scripts/verify_p0_owner_review_v22.py` and `python -m unittest scripts.test_p0_owner_review_v22`. Neither runs the mapped P0 test.", "",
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
        print("No mapped P0 test was executed or registered.")
        return 0
    except (OSError, UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        print(f"FAIL: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
