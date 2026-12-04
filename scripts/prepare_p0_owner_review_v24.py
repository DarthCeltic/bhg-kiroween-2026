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

from scripts import prepare_p0_owner_review_v23 as v23
from scripts import verify_p0_owner_review_v23 as verify_v23
from scripts.p0_snapshot_reader import SnapshotMissingError, read_snapshot_bytes

P0 = "docs/evidence/p0"
SOURCE_SNAPSHOT_COMMIT = "47069716eb181bf8fef13b21814a84ca719855d0"
V23_CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v2.3.json"
V23_PACKET = f"{P0}/2026-11-06-owner-review-packet-v2.3.md"
V15_OVERLAY = f"{P0}/2026-11-06-p0-existing-test-target-overlay-v1.5.json"
OVERLAY = f"{P0}/2026-11-07-p0-existing-test-target-overlay-v1.6.json"
CANDIDATE = f"{P0}/2026-11-07-owner-review-candidate-v2.4.json"
PACKET = f"{P0}/2026-11-07-owner-review-packet-v2.4.md"
CANDIDATE_ID = "bhg.p0-owner-review.v2.4"
OVERLAY_ID = "bhg.p0-existing-test-target-overlay.v1.6"
CASE_ID = "P0-TEMPORAL-005"
SOURCE_FILE = "internal/experience/api/f04_retraction_after_approval_currentness_test.go"
SYMBOL = "TestSyntheticAssertionRetractionInvalidatesExactDraftApproval"
LEDGER_FILE = "docs/COMPLETION-LEDGER.md"
LEDGER_PHRASE = "2026-11-07 exact retraction regression"

TARGET = {
    "package": "./internal/experience/api",
    "source_file": SOURCE_FILE,
    "symbol": SYMBOL,
    "target_id": f"{CASE_ID}:assertion-retraction-approval-currentness:supporting-test",
    "target_kind": "existing_supporting_behavior_test",
    "role": "supporting API integration regression",
    "supports": (
        "The tagged synthetic API journey retracts the exact owner-accepted assertion after draft approval, "
        "proves the approval readiness is stale, verifies repeated retraction is idempotent, rejects a fresh "
        "preview using the retracted assertion, verifies the execution receipt chain, and records zero fake "
        "create/readback calls."
    ),
    "limit": (
        "This is supporting evidence, not a complete P0-TEMPORAL-005 oracle: the test does not independently "
        "read back the original source and assertion history after retraction. It uses an in-memory Evidence "
        "store and ordinary SQLite test ledger, not the protected product store or installed service."
    ),
    "proposed_command_not_executed": (
        "go test -tags bhg_synthetic_integration ./internal/experience/api "
        "-run '^TestSyntheticAssertionRetractionInvalidatesExactDraftApproval$' -count=1"
    ),
    "execution_state": "NOT_RUN_AS_MAPPED_P0",
    "registration_state": "PROPOSED_UNREGISTERED",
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


def git_show(commit: str, path: str) -> bytes:
    try:
        return read_snapshot_bytes(commit, path)
    except SnapshotMissingError as error:
        raise ValueError(f"cannot read pinned source {commit}:{path}: {error}") from error


def inspect_source() -> dict[str, Any]:
    raw = git_show(SOURCE_SNAPSHOT_COMMIT, SOURCE_FILE)
    source = raw.decode("utf-8")
    declaration = re.search(r"^func\s+" + re.escape(SYMBOL) + r"\s*\(", source, re.MULTILINE)
    if declaration is None:
        raise ValueError(f"{SYMBOL} is absent from pinned source {SOURCE_FILE}")
    build_tags = re.findall(r"^//go:build\s+(.+)$", source, re.MULTILINE)
    if build_tags != ["bhg_synthetic_integration"]:
        raise ValueError(f"{SOURCE_FILE} build constraints differ from the expected synthetic integration tag")
    return {
        "source_sha256": sha(raw),
        "symbol_line": source.count("\n", 0, declaration.start()) + 1,
        "source_presence": "EXACT_TEST_SYMBOL_PRESENT_IN_PINNED_SOURCE",
        "go_build_constraints": build_tags,
    }


def inspect_recorded_run() -> dict[str, Any]:
    raw = git_show(SOURCE_SNAPSHOT_COMMIT, LEDGER_FILE)
    lines = raw.decode("utf-8").splitlines()
    matching = [
        (index, line)
        for index, line in enumerate(lines, start=1)
        if LEDGER_PHRASE in line
    ]
    if len(matching) != 1:
        raise ValueError("pinned completion ledger must contain one exact retraction regression record")
    line_number, heading = matching[0]
    end = min(len(lines), line_number + 2)
    evidence_text = "\n".join(lines[line_number - 1:end])
    if SYMBOL not in evidence_text or "passes" not in evidence_text or "-race" not in evidence_text:
        raise ValueError("pinned completion ledger does not record the exact tagged regression and race result")
    if "in-memory Evidence store" not in evidence_text or "ordinary SQLite test ledger" not in evidence_text:
        raise ValueError("pinned completion ledger omits the synthetic storage evidence boundary")
    if "aceb8bff" not in evidence_text or "6f951663" not in evidence_text:
        raise ValueError("pinned completion ledger does not bind the regression fix and integration commits")
    return {
        "record_path": LEDGER_FILE,
        "record_sha256": sha(raw),
        "record_line": line_number,
        "recorded_test_symbol": SYMBOL,
        "fix_commit": "aceb8bff",
        "integration_commit": "6f951663",
        "recorded_result": "PASS_RECORDED_IN_COMPLETION_LEDGER; NOT_RERUN_DURING_PACKET_PREPARATION",
        "recorded_scope": "tagged synthetic API regression and race; in-memory Evidence plus ordinary SQLite ledger",
        "record_excerpt_sha256": sha(evidence_text.encode("utf-8")),
    }


def build_overlay(root: Path = ROOT, validate_parent: bool = True) -> bytes:
    if validate_parent:
        problems = verify_v23.verify(root)
        if problems:
            raise ValueError("v2.3 predecessor does not verify: " + "; ".join(problems))

    v23_raw, parent = load(root, V23_CANDIDATE)
    v23_packet = (root / V23_PACKET).read_bytes()
    v15_raw, prior_overlay = load(root, V15_OVERLAY)
    matrix_path = v23.v22.MATRIX
    matrix_raw, matrix = load(root, matrix_path)
    row = next((item for item in matrix.get("rows", []) if item.get("case_id") == CASE_ID), None)
    if row is None:
        raise ValueError(f"{CASE_ID} is absent from the current P0 matrix")
    if row.get("approved_anchor_ids") != []:
        raise ValueError(f"{CASE_ID} direct approved-anchor set changed; do not promote anchors in this overlay")
    expectation = row.get("manifest_expectation_draft", {})
    if expectation.get("status") != "NOT_TESTED" or expectation.get("build_hash") is not None:
        raise ValueError(f"{CASE_ID} status/build hash changed")

    target = {**TARGET, **inspect_source(), "engineering_run_record": inspect_recorded_run()}
    overlay = {
        "schema_version": "bhg.p0-existing-test-target-overlay.v1",
        "overlay_id": OVERLAY_ID,
        "status": "draft_not_adopted",
        "predecessor": {
            "candidate_id": parent["candidate_id"],
            "candidate_path": V23_CANDIDATE,
            "candidate_sha256": sha(v23_raw),
            "packet_path": V23_PACKET,
            "packet_sha256": sha(v23_packet),
            "prior_overlay_path": V15_OVERLAY,
            "prior_overlay_sha256": sha(v15_raw),
            "prior_overlay_id": prior_overlay.get("overlay_id"),
        },
        "source_snapshot": {
            "commit": SOURCE_SNAPSHOT_COMMIT,
            "description": "Exact integration source snapshot with the F04 retraction-to-ledger invalidation repair; source inspected by git object only.",
        },
        "row_oracle_test_matrix": {"path": matrix_path, "sha256": sha(matrix_raw)},
        "protected_baseline": {
            "requirement_index_sha256": parent["baseline"]["requirement_index_sha256"],
            "manifest_sha256": parent["baseline"]["manifest_sha256"],
            "oracle_draft_sha256": parent["current_review_artifacts"]["oracle"]["sha256"],
            "owner_choices_sha256": parent["owner_review_boundary"]["owner_choices_sha256"],
            "manifest_case_states": {"NOT_TESTED": 50},
        },
        "coverage": {
            "selected_rows": 1,
            "existing_supporting_tests": 1,
            "complete_row_oracles": 0,
            "direct_approved_anchor_rows": 0,
            "approved_anchor_ids": [],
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
            "requirement": expectation.get("requirement"),
            "classification": row.get("active_spec_review_not_an_index_anchor", {}).get("classification"),
            "approved_anchor_ids": [],
            "anchor_state": "NO_DIRECT_APPROVED_ANCHOR_IN_FROZEN_MATRIX; NONE_PROMOTED",
            "oracle_binding": {
                "oracle_id": row.get("oracle_id"),
                "oracle_sha256": parent["current_review_artifacts"]["oracle"]["sha256"],
                "matrix_row_sha256": sha(dump(row)),
            },
            "existing_supporting_behavior_test": target,
            "synthetic_expected_facts": [
                "A synthetic accepted source assertion is cited by an exact draft with a fresh owner-confirmed approval.",
                "Retracting that exact assertion makes the bound approval stale before any fake create or readback call.",
                "Repeating the exact retraction returns the same recorded event; a fresh preview using the retracted assertion is rejected.",
                "The execution receipt chain remains verifiable and no provider result receipt is created by this stale-action path.",
            ],
            "independent_oracle_gap": (
                "The frozen row additionally requires an independent current-authority query to show the assertion is absent and a historical source/assertion readback to show the old version remains addressable with a tombstone. The cited regression does not independently read those Evidence history records."
            ),
            "remaining_acceptance_gap": (
                "This exact API regression is supporting synthetic behavior only. It is not a complete P0-TEMPORAL-005 oracle, has no direct approved anchor in the frozen matrix, is not registered as a mapped target, and was not rerun as P0 during this packet preparation. Packaged service, protected durable store, and installed restart acceptance remain open."
            ),
            "owner_choice_state": "INHERITED_UNCHANGED",
        },
        "exclusion_note": (
            "This overlay binds one existing synthetic API regression to the retraction row as partial supporting evidence only. It changes no matrix, oracle, anchor, owner choice, manifest state, or test registration. P0-TEMPORAL-005 remains NOT_TESTED."
        ),
    }
    return dump(overlay)


def build_candidate(root: Path, overlay_raw: bytes) -> bytes:
    v23_raw, parent = load(root, V23_CANDIDATE)
    v23_packet = (root / V23_PACKET).read_bytes()
    overlay = parse(overlay_raw, "v1.6 overlay")
    candidate = copy.deepcopy(parent)
    candidate["candidate_id"] = CANDIDATE_ID
    candidate["created_at"] = "2026-11-07"
    candidate["supersedes_candidate_id"] = parent["candidate_id"]
    candidate["parent_candidate"] = {
        "candidate_id": parent["candidate_id"],
        "path": V23_CANDIDATE,
        "sha256": sha(v23_raw),
    }
    candidate["parent_packet"] = {"path": V23_PACKET, "sha256": sha(v23_packet)}
    candidate["current_owner_action"] = {
        "action_id": "ADOPT-P0-V2.4",
        "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.",
        "exact_digest_location": PACKET,
    }
    candidate["source_verified_test_mapping_increment_v1_6"] = {
        "path": OVERLAY,
        "sha256": sha(overlay_raw),
        "source_snapshot_commit": SOURCE_SNAPSHOT_COMMIT,
        "selected_rows": 1,
        "existing_supporting_tests": 1,
        "complete_row_oracles": 0,
        "status": "draft_not_adopted",
        "approved_anchor_ids_only": [],
    }
    candidate["adoption_boundary"] = (
        "Draft successor to v2.3. It binds the recorded synthetic API retraction regression to P0-TEMPORAL-005 as partial supporting behavior evidence only. The row has no direct approved anchor in the frozen matrix, and the regression does not independently read back the old source/assertion history required by the row oracle. No owner choices, adopted index, manifest, oracle, or matrix changed. All 50 rows remain NOT_TESTED; the exact P0 target is unregistered and was not run as part of this packet preparation."
    )
    candidate["artifacts"] = list(parent.get("artifacts", [])) + [
        {
            "path": V23_CANDIDATE,
            "sha256": sha(v23_raw),
            "role": "Exact v2.3 predecessor candidate; preserved unchanged.",
        },
        {
            "path": V23_PACKET,
            "sha256": sha(v23_packet),
            "role": "Exact v2.3 predecessor packet; preserved unchanged.",
        },
        {
            "path": OVERLAY,
            "sha256": sha(overlay_raw),
            "role": "Current-source-bound partial retraction regression for P0-TEMPORAL-005; no anchor promotion or P0 qualification.",
        },
    ]
    return dump(candidate)


def build_packet(root: Path, overlay_raw: bytes, candidate_raw: bytes) -> bytes:
    v23_raw = (root / V23_CANDIDATE).read_bytes()
    v23_packet = (root / V23_PACKET).read_bytes()
    overlay = parse(overlay_raw, "v1.6 overlay")
    target = overlay["row"]["existing_supporting_behavior_test"]
    recorded = target["engineering_run_record"]
    lines = [
        "# P0 owner-review packet: candidate v2.4",
        "",
        f"- Candidate: {CANDIDATE_ID}",
        f"- Candidate SHA-256: {sha(candidate_raw)}",
        f"- Exact predecessor: {overlay['predecessor']['candidate_id']}, SHA-256 {sha(v23_raw)}",
        f"- Predecessor packet SHA-256: {sha(v23_packet)}",
        f"- Evidence overlay: {OVERLAY}, SHA-256 {sha(overlay_raw)}",
        f"- Pinned source snapshot: {SOURCE_SNAPSHOT_COMMIT}",
        f"- Protected baseline: adopted index {overlay['protected_baseline']['requirement_index_sha256']}; frozen manifest {overlay['protected_baseline']['manifest_sha256']}; oracle {overlay['protected_baseline']['oracle_draft_sha256']}; owner choices {overlay['protected_baseline']['owner_choices_sha256']}.",
        "- Status: draft only; exact-digest adoption remains open.",
        "- Owner action: `ADOPT-P0-V2.4` remains open and requires review of the exact candidate digest below.",
        "",
        "## P0-TEMPORAL-005 retraction evidence",
        "",
        f"- Matrix row and oracle: `{CASE_ID}` / `{overlay['row']['oracle_binding']['oracle_id']}`; matrix v1.5 is bound by SHA-256 `{overlay['row_oracle_test_matrix']['sha256']}`.",
        "- The frozen matrix has no direct approved anchor for this row. This candidate does not promote a related or proposed anchor.",
        f"- Existing test: `{target['package']}` `{target['symbol']}` in `{target['source_file']}`, source SHA-256 `{target['source_sha256']}`, line {target['symbol_line']}, build tag `bhg_synthetic_integration`.",
        f"- Existing engineering run record: `{recorded['record_path']}` SHA-256 `{recorded['record_sha256']}`, line {recorded['record_line']}; it records the tagged regression and race pass for fix `{recorded['fix_commit']}` integrated by `{recorded['integration_commit']}`. Packet preparation inspected source/evidence only and did not rerun this test as mapped P0.",
        f"- Proposed command, not executed as P0: `{target['proposed_command_not_executed']}`.",
        "",
        "### Synthetic facts supported by the test",
        "",
    ]
    lines.extend(f"- {fact}" for fact in overlay["row"]["synthetic_expected_facts"])
    lines += [
        "",
        "### Limits and unresolved acceptance work",
        "",
        f"- {target['limit']}",
        f"- Independent oracle gap: {overlay['row']['independent_oracle_gap']}",
        "- The candidate is supporting evidence only; the row remains NOT_TESTED and no test target is registered.",
        "- The v0.6 adopted index, frozen 50-row manifest, matrix v1.5, oracle corpus, and owner-choice digest remain unchanged. All 50 cases remain NOT_TESTED with null build hashes. No mapped P0 suite or provider operation was run.",
        "- The v1.8 predecessor already carries this test as a proposed support reference; v2.4 refreshes its source and recorded evidence binding to current integration HEAD rather than claiming new test execution.",
        "- P0 packet adoption and model-oracle corpus adoption remain separate open owner actions; inherited owner choices remain unchanged.",
        "",
        f"Owner action `ADOPT-P0-V2.4`: review this exact packet and candidate digest `{sha(candidate_raw)}`. Adoption would authorize only the proposed unregistered test mapping to proceed to a later acceptance review; it would not mark any row tested or qualify source-history durability or the installed product.",
        "",
        f"Packet-only checks: `python -B scripts/verify_p0_owner_review_v24.py`; `python -B -m unittest scripts.test_p0_owner_review_v24`. These checks do not invoke the proposed Go test or mapped P0 suite.",
        "",
    ]
    return "\n".join(lines).encode("utf-8")


def build_outputs(root: Path = ROOT, validate_parent: bool = True) -> dict[str, bytes]:
    overlay = build_overlay(root, validate_parent=validate_parent)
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
        print("No mapped P0 case was registered or run; all 50 remain NOT_TESTED.")
        return 0
    except (OSError, UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        print(f"FAIL: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
