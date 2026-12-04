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

from scripts import prepare_p0_owner_review_v22 as v22
from scripts import verify_p0_owner_review_v22 as verify_v22
from scripts.p0_snapshot_reader import SnapshotMissingError, read_snapshot_bytes

P0 = "docs/evidence/p0"
SOURCE_SNAPSHOT_COMMIT = "22dd50910b2b80fa3420cfff3cdd7dec58425ab0"
V22_CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v2.2.json"
V22_PACKET = f"{P0}/2026-11-06-owner-review-packet-v2.2.md"
V14_OVERLAY = f"{P0}/2026-11-06-p0-existing-test-target-overlay-v1.4.json"
OVERLAY = f"{P0}/2026-11-06-p0-existing-test-target-overlay-v1.5.json"
CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v2.3.json"
PACKET = f"{P0}/2026-11-06-owner-review-packet-v2.3.md"
CANDIDATE_ID = "bhg.p0-owner-review.v2.3"
OVERLAY_ID = "bhg.p0-existing-test-target-overlay.v1.5"
CASE_ID = "P0-SOURCE-001"

TARGETS = [
    {
        "package": "./internal/evidence",
        "source_file": "internal/evidence/store_event_source_assertion_join_test.go",
        "symbol": "TestExpectedEventSourceDigestMismatchPreservesAcceptedAssertionHistory",
        "role": "direct expected-source-digest store boundary",
        "supports": "The synthetic store test independently hashes original and altered byte arrays, imports the original, binds an accepted assertion to its digest/span, submits altered bytes with the original expected digest, and verifies rejection leaves source bytes and accepted history unchanged.",
        "limit": "This uses the session in-memory Evidence store; it is not durable restart, installed-product, or adopted P0 acceptance evidence.",
        "focused_command": "go test ./internal/evidence -run 'TestExpectedEventSourceDigestMismatchPreservesAcceptedAssertionHistory|TestEventBodyImportWithExpectedSourceSHA256RejectsAlteredReplayWithoutMutation' -count=1",
        "focused_result": "PASS",
    },
    {
        "package": "./internal/experience/api",
        "source_file": "internal/experience/api/event_evidence_join_bytes_api_test.go",
        "symbol": "TestEventEvidenceImportRejectsCallerBytesWithoutChangingAcceptedHistory",
        "role": "HTTP event-to-Evidence joined-byte boundary",
        "supports": "The API test imports one server-retained synthetic event, accepts an exact span-bound assertion, rejects an unknown caller body field and a digest for altered bytes, verifies source bytes/digest/assertion history stay unchanged, then verifies exact replay is idempotent.",
        "limit": "This uses the in-memory event queue and Evidence store; it does not prove protected durable source storage or full packaged-product behavior.",
        "focused_command": "go test ./internal/experience/api -run '^TestEventEvidenceImportRejectsCallerBytesWithoutChangingAcceptedHistory$' -count=1",
        "focused_result": "PASS",
    },
]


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


def git_show(commit: str, path: str) -> bytes:
    try:
        return read_snapshot_bytes(commit, path)
    except SnapshotMissingError as error:
        raise ValueError(f"cannot read pinned source {commit}:{path}: {error}") from error


def inspect_source(path: str, symbol: str) -> dict[str, Any]:
    raw = git_show(SOURCE_SNAPSHOT_COMMIT, path)
    source = raw.decode("utf-8")
    declaration = re.search(r"^func\s+" + re.escape(symbol) + r"\s*\(", source, re.MULTILINE)
    if declaration is None:
        raise ValueError(f"{symbol} is absent from pinned source {path}")
    return {
        "source_sha256": sha(raw),
        "symbol": symbol,
        "symbol_line": source.count("\n", 0, declaration.start()) + 1,
        "source_presence": "EXACT_TEST_SYMBOL_PRESENT_IN_PINNED_SOURCE",
    }


def build_overlay(root: Path = ROOT) -> bytes:
    problems = verify_v22.verify(root)
    if problems:
        raise ValueError("v2.2 predecessor does not verify: " + "; ".join(problems))
    v22_raw, parent = load(root, V22_CANDIDATE)
    v22_packet = (root / V22_PACKET).read_bytes()
    v14_raw = (root / V14_OVERLAY).read_bytes()
    previous_overlay = parse(v14_raw, "v1.4 overlay")
    matrix_raw, matrix = load(root, v22.MATRIX)
    row = next((item for item in matrix.get("rows", []) if item.get("case_id") == CASE_ID), None)
    if row is None or row.get("approved_anchor_ids") != ["R-015"]:
        raise ValueError("P0-SOURCE-001 must retain only the approved R-015 anchor")
    draft_status = row.get("manifest_expectation_draft", {})
    if draft_status.get("status") != "NOT_TESTED" or draft_status.get("build_hash") is not None:
        raise ValueError("P0-SOURCE-001 matrix status/hash changed")
    targets = []
    for spec in TARGETS:
        targets.append({
            **spec,
            **inspect_source(spec["source_file"], spec["symbol"]),
        })

    result = {
        "schema_version": "bhg.p0-existing-test-target-overlay.v1",
        "overlay_id": OVERLAY_ID,
        "status": "draft_not_adopted",
        "predecessor": {
            "candidate_id": parent["candidate_id"],
            "candidate_path": V22_CANDIDATE,
            "candidate_sha256": sha(v22_raw),
            "packet_path": V22_PACKET,
            "packet_sha256": sha(v22_packet),
            "prior_overlay_path": V14_OVERLAY,
            "prior_overlay_sha256": sha(v14_raw),
            "prior_overlay_id": previous_overlay.get("overlay_id"),
        },
        "source_snapshot": {
            "commit": SOURCE_SNAPSHOT_COMMIT,
            "description": "Pinned source audit for synthetic store and API byte-binding tests; focused engineering tests passed but no mapped P0 case was registered or run.",
        },
        "row_oracle_test_matrix": {
            "path": v22.MATRIX,
            "sha256": sha(matrix_raw),
        },
        "protected_baseline": {
            "requirement_index_sha256": parent["baseline"]["requirement_index_sha256"],
            "manifest_sha256": parent["baseline"]["manifest_sha256"],
            "oracle_draft_sha256": parent["current_review_artifacts"]["oracle"]["sha256"],
            "owner_choices_sha256": parent["owner_review_boundary"]["owner_choices_sha256"],
            "manifest_case_states": {"NOT_TESTED": 50},
        },
        "coverage": {
            "selected_rows": 1,
            "candidate_behavior_tests": len(targets),
            "existing_exact_oracles": 0,
            "related_partial_tests": len(targets) + 1,
            "unimplemented_acceptance_test_drafts": 0,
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
            "requirement": draft_status.get("requirement"),
            "classification": row["active_spec_review_not_an_index_anchor"]["classification"],
            "approved_anchor_ids": ["R-015"],
            "oracle_binding": {
                "oracle_id": row["oracle_id"],
                "oracle_sha256": parent["current_review_artifacts"]["oracle"]["sha256"],
            },
            "predecessor_partial_test_audit": previous_overlay["row"]["related_partial_test_audit"],
            "joined_byte_behavior_tests": targets,
            "mapped_p0_target": {
                "target_id": f"{CASE_ID}:joined-byte-source-import:proposed-existing-tests",
                "registration_state": "PROPOSED_UNREGISTERED",
                "execution_state": "NOT_RUN_AS_MAPPED_P0",
                "target_symbols": [target["symbol"] for target in targets],
                "source_snapshot_commit": SOURCE_SNAPSHOT_COMMIT,
                "approved_anchor_ids_only": ["R-015"],
            },
            "existing_exact_oracle_found": False,
            "remaining_acceptance_gap": (
                "The focused tests implement and exercise joined-byte protections in the session in-memory event and Evidence stores, but the candidate P0 mapping is not adopted or registered and the 50-case suite has not run. They do not establish protected durable source bytes across installed-service restart or provide packaged owner acceptance. A separate product-storage/restart acceptance boundary remains open."
            ),
            "owner_choice_state": "INHERITED_UNCHANGED",
        },
        "exclusion_note": (
            "The direct-store and HTTP tests are engineering evidence for the joined-byte behavior, not a P0 acceptance result. No P0 row state, matrix, oracle, or owner choice changes; P0-SOURCE-001 remains NOT_TESTED."
        ),
    }
    return dump(result)


def build_candidate(root: Path, overlay_raw: bytes) -> bytes:
    v22_raw, parent = load(root, V22_CANDIDATE)
    v22_packet = (root / V22_PACKET).read_bytes()
    overlay = parse(overlay_raw, "v1.5 overlay")
    candidate = copy.deepcopy(parent)
    candidate["candidate_id"] = CANDIDATE_ID
    candidate["created_at"] = "2026-11-06"
    candidate["supersedes_candidate_id"] = parent["candidate_id"]
    candidate["parent_candidate"] = {
        "candidate_id": parent["candidate_id"],
        "path": V22_CANDIDATE,
        "sha256": sha(v22_raw),
    }
    candidate["parent_packet"] = {
        "path": V22_PACKET,
        "sha256": sha(v22_packet),
    }
    candidate["current_owner_action"] = {
        "action_id": "ADOPT-P0-V2.3",
        "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.",
        "exact_digest_location": PACKET,
    }
    candidate["source_verified_test_mapping_increment_v1_5"] = {
        "path": OVERLAY,
        "sha256": sha(overlay_raw),
        "source_snapshot_commit": SOURCE_SNAPSHOT_COMMIT,
        "selected_rows": 1,
        "candidate_behavior_tests": 2,
        "related_partial_tests": 3,
        "status": "draft_not_adopted",
        "approved_anchor_ids_only": ["R-015"],
    }
    candidate["adoption_boundary"] = (
        "Draft successor to v2.2. It adds source-digest-bound references to the existing direct-store expected-digest/history test and the new joined-byte event API test. Both focused engineering paths pass using session in-memory stores, but neither is registered or run as a mapped P0 case, and neither proves durable Evidence restart or installed-product acceptance. The v0.6 index, frozen manifest, oracle corpus, matrix, approved anchor set, and open owner choices remain unchanged. All 50 P0 rows remain NOT_TESTED."
    )
    candidate["artifacts"] = list(parent.get("artifacts", [])) + [
        {
            "path": V22_CANDIDATE,
            "sha256": sha(v22_raw),
            "role": "Exact v2.2 predecessor candidate; preserved unchanged.",
        },
        {
            "path": V22_PACKET,
            "sha256": sha(v22_packet),
            "role": "Exact v2.2 predecessor packet; preserved unchanged.",
        },
        {
            "path": OVERLAY,
            "sha256": sha(overlay_raw),
            "role": "R-015-bound joined-byte store/API test references and explicit nonqualification boundary; not P0 execution evidence.",
        },
    ]
    return dump(candidate)


def build_packet(root: Path, overlay_raw: bytes, candidate_raw: bytes) -> bytes:
    v22_raw = (root / V22_CANDIDATE).read_bytes()
    v22_packet = (root / V22_PACKET).read_bytes()
    overlay = parse(overlay_raw, "v1.5 overlay")
    row = overlay["row"]
    lines = [
        "# P0 owner-review packet: candidate v2.3",
        "",
        f"- Candidate: {CANDIDATE_ID}",
        f"- Candidate SHA-256: {sha(candidate_raw)}",
        f"- Exact predecessor: {overlay['predecessor']['candidate_id']}, SHA-256 {sha(v22_raw)}",
        f"- Predecessor packet SHA-256: {sha(v22_packet)}",
        f"- Source-target overlay: {OVERLAY}, SHA-256 {sha(overlay_raw)}",
        f"- Pinned source snapshot: {SOURCE_SNAPSHOT_COMMIT}",
        f"- Protected baseline: adopted index {overlay['protected_baseline']['requirement_index_sha256']}; frozen manifest {overlay['protected_baseline']['manifest_sha256']}; oracle {overlay['protected_baseline']['oracle_draft_sha256']}; owner choices {overlay['protected_baseline']['owner_choices_sha256']}.",
        "- Status: draft only; exact-digest adoption remains open.",
        "- Owner action: `ADOPT-P0-V2.3` is open and requires Owner's review of the exact candidate digest below.",
        "",
        "## P0-SOURCE-001 joined-byte evidence",
        "",
        "The v2.2 unimplemented seam is now implemented at the candidate code layer: the event Evidence API uses the previewed body digest in the typed expected-source-digest importer. A focused API regression imports one synthetic event, accepts a span-bound assertion, rejects both an extra caller-supplied body field and an altered-byte digest, then proves source bytes, digest, and accepted assertion history remain unchanged. The exact source is pinned below.",
        "",
        "| Package | Source test | Source SHA-256 | Line | Focused engineering run |",
        "| --- | --- | --- | ---: | --- |",
    ]
    for target in row["joined_byte_behavior_tests"]:
        lines.append(
            f"| {target['package']} | {target['symbol']} | {target['source_sha256']} | {target['symbol_line']} | PASS; not a mapped P0 run |"
        )
    lines += [
        "",
        "### Observable synthetic behavior",
        "",
        "- The direct Evidence store test independently hashes original/altered source bytes, binds an accepted assertion to the original digest/span, rejects altered bytes against the prior digest, preserves byte-identical source readback and full accepted history, and permits idempotent original replay.",
        "- The API test gets event bytes from the server-owned event by exact ID; request bodies accept only event payload/source digests. An injected body field is rejected, the altered digest is denied, and no accepted source/assertion history changes.",
        "- No provider, model, or external service is contacted.",
        "",
        "### Limits and adoption boundary",
        "",
        "- These tests use synthetic in-memory event/Evidence stores. They do not prove durable source-byte storage across close/reopen, installed Windows service behavior, actual owner verification, or complete P0 acceptance.",
        "- The test mapping remains PROPOSED_UNREGISTERED. All 50 cases remain NOT_TESTED with null build hashes; no mapped P0 test was run.",
        "- R-015 is the only approved anchor. The v0.6 index, manifest, oracle corpus, 50-row matrix, and owner choices were not changed.",
        "- P0 packet adoption and model-oracle corpus adoption remain separate open owner actions.",
        "",
        f"Owner action `ADOPT-P0-V2.3`: review this packet and, only if accurate, adopt exact candidate digest {sha(candidate_raw)}. Adoption would authorize the exact draft mapping for a later acceptance run; it does not mark any row tested or qualify durable storage or the installed product.",
        "",
        f"Packet-only checks: python scripts/verify_p0_owner_review_v23.py; python -m unittest scripts.test_p0_owner_review_v23. These checks do not run the mapped P0 suite.",
        "",
    ]
    return ("\n".join(lines)).encode("utf-8")


def build_outputs(root: Path = ROOT) -> dict[str, bytes]:
    overlay = build_overlay(root)
    candidate = build_candidate(root, overlay)
    packet = build_packet(root, overlay, candidate)
    return {
        OVERLAY: overlay,
        CANDIDATE: candidate,
        PACKET: packet,
    }


def main() -> int:
    try:
        for relative, raw in build_outputs().items():
            path = ROOT / relative
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(raw)
            print(f"WROTE {relative} sha256={sha(raw)}")
        print("No mapped P0 test was registered or run.")
        return 0
    except (OSError, UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        print(f"FAIL: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
