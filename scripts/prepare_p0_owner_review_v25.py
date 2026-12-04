from __future__ import annotations

import copy
import re
import sys
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from scripts import prepare_p0_owner_review_v24 as v24
from scripts import verify_p0_owner_review_v24 as verify_v24

P0 = "docs/evidence/p0"
SOURCE_SNAPSHOT_COMMIT = "8cda542e7bae5c01fb974e8a0ff82b04017aabf1"
OVERLAY = f"{P0}/2026-11-07-p0-existing-test-target-overlay-v1.7.json"
CANDIDATE = f"{P0}/2026-11-07-owner-review-candidate-v2.5.json"
PACKET = f"{P0}/2026-11-07-owner-review-packet-v2.5.md"
OVERLAY_ID = "bhg.p0-existing-test-target-overlay.v1.7"
CANDIDATE_ID = "bhg.p0-owner-review.v2.5"
CASE_ID = "P0-TEMPORAL-001"
SOURCE_FILE = "internal/experience/api/synthetic_amendment_sqlcipher_currentness_windows_test.go"
SYMBOL = "TestSQLCipherAPISuccessorAmendmentStalesOnlyDependentApprovalAfterReopen"

TARGET = {
    "package": "./internal/experience/api",
    "source_file": SOURCE_FILE,
    "symbol": SYMBOL,
    "target_id": f"{CASE_ID}:sqlcipher-successor-amendment-currentness:supporting-test",
    "target_kind": "existing_supporting_behavior_test",
    "role": "tagged SQLCipher API currentness regression",
    "supports": (
        "The synthetic API flow closes and reopens the SQLCipher execution ledger, then appends a successor "
        "amendment. It proves only the dependent exact approval becomes stale, a same-project different-agreement "
        "approval remains current, and stale approval is denied before fake adapter entry."
    ),
    "limit": (
        "Supporting implementation evidence only. The Evidence store remains in process memory, the fake provider "
        "is synthetic, and the test does not establish installed-service recovery, protected-store recovery, a "
        "complete independent P0 oracle, or live PayPal merchant authority."
    ),
    "proposed_command_not_executed_as_mapped_p0": (
        "go test -tags 'bhg_sqlcipher,bhg_synthetic_integration' ./internal/experience/api "
        "-run '^TestSQLCipherAPISuccessorAmendmentStalesOnlyDependentApprovalAfterReopen$' -count=1"
    ),
    "runner_requirements": {
        "platform": "windows/amd64",
        "cgo": True,
        "build_constraints": ["bhg_sqlcipher", "bhg_synthetic_integration"],
        "sqlcipher": "pinned SQLCipher 4.20.0 build inputs",
    },
    "execution_state": "NOT_RUN_AS_MAPPED_P0",
    "registration_state": "PROPOSED_UNREGISTERED",
}


def inspect_source() -> dict[str, Any]:
    raw = v24.git_show(SOURCE_SNAPSHOT_COMMIT, SOURCE_FILE)
    source = raw.decode("utf-8")
    declaration = re.search(r"^func\s+" + re.escape(SYMBOL) + r"\s*\(", source, re.MULTILINE)
    if declaration is None:
        raise ValueError(f"{SYMBOL} is absent from pinned source {SOURCE_FILE}")
    build_constraints = re.findall(r"^//go:build\s+(.+)$", source, re.MULTILINE)
    if build_constraints != ["windows && cgo && bhg_sqlcipher && bhg_synthetic_integration"]:
        raise ValueError(f"{SOURCE_FILE} build constraints differ from the expected Windows SQLCipher test")
    required_markers = (
        "FailApprovedSyntheticDraftAfterCreateForIntegrationTest",
        "NewSyntheticUnknownDraftReconcilerForIntegrationTest",
        "read-only reconciliation of historical SQLCipher UNKNOWN",
        "replay exact historical UNKNOWN reconciliation",
        'assertNoProviderResult(dependent, "revoked", "blocked")',
        'assertNoProviderResult(sameProjectOtherAgreement, "approved", "pending")',
    )
    absent = [marker for marker in required_markers if marker not in source]
    if absent:
        raise ValueError(f"{SYMBOL} is missing expected test behavior markers: {absent}")
    return {
        "source_sha256": v24.sha(raw),
        "symbol_line": source.count("\n", 0, declaration.start()) + 1,
        "source_presence": "EXACT_TEST_SYMBOL_PRESENT_IN_PINNED_SOURCE",
        "source_build_constraints": build_constraints,
        "required_behavior_markers": list(required_markers),
    }


def build_overlay(root: Path = ROOT, validate_parent: bool = True) -> bytes:
    if validate_parent:
        problems = verify_v24.verify(root)
        if problems:
            raise ValueError("v2.4 predecessor does not verify: " + "; ".join(problems))

    parent_raw, parent = v24.load(root, v24.CANDIDATE)
    parent_packet = (root / v24.PACKET).read_bytes()
    prior_overlay_raw = (root / v24.OVERLAY).read_bytes()
    matrix_path = v24.v23.v22.MATRIX
    matrix_raw, matrix = v24.load(root, matrix_path)
    row = next((item for item in matrix.get("rows", []) if item.get("case_id") == CASE_ID), None)
    if row is None:
        raise ValueError(f"{CASE_ID} is absent from the current P0 matrix")
    anchors = row.get("approved_anchor_ids")
    if anchors != ["R-005", "R-010"]:
        raise ValueError(f"{CASE_ID} frozen approved anchors changed; do not promote or substitute anchors")
    expectation = row.get("manifest_expectation_draft", {})
    if expectation.get("status") != "NOT_TESTED" or expectation.get("build_hash") is not None:
        raise ValueError(f"{CASE_ID} status/build hash changed")

    target = {**TARGET, **inspect_source()}
    overlay = {
        "schema_version": "bhg.p0-existing-test-target-overlay.v1",
        "overlay_id": OVERLAY_ID,
        "status": "draft_not_adopted",
        "predecessor": {
            "candidate_id": parent["candidate_id"],
            "candidate_path": v24.CANDIDATE,
            "candidate_sha256": v24.sha(parent_raw),
            "packet_path": v24.PACKET,
            "packet_sha256": v24.sha(parent_packet),
            "prior_overlay_path": v24.OVERLAY,
            "prior_overlay_sha256": v24.sha(prior_overlay_raw),
            "prior_overlay_id": v24.OVERLAY_ID,
        },
        "source_snapshot": {
            "commit": SOURCE_SNAPSHOT_COMMIT,
            "description": "Exact integration source snapshot containing the synthetic SQLCipher amendment/currentness regression.",
        },
        "row_oracle_test_matrix": {"path": matrix_path, "sha256": v24.sha(matrix_raw)},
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
            "direct_approved_anchor_rows": 1,
            "approved_anchor_ids": anchors,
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
            "approved_anchor_ids": anchors,
            "approved_anchor_statement": row.get("approved_anchor_statement"),
            "anchor_state": "FROZEN_MATRIX_APPROVED_ANCHORS_REFERENCED; NO_ANCHOR_ADDED_OR_PROMOTED",
            "oracle_binding": {
                "oracle_id": row.get("oracle_id"),
                "oracle_sha256": parent["current_review_artifacts"]["oracle"]["sha256"],
                "matrix_row_sha256": v24.sha(v24.dump(row)),
            },
            "supporting_behavior_test": target,
            "synthetic_expected_facts": [
                "An exact synthetic source/assertion-bound draft approval exists before the SQLCipher ledger is closed.",
                "After ledger reopen, a successor amendment makes only the operation bound to the old evidence stale; a different agreement in the same project remains current.",
                "The stale operation is rejected before fake provider create/readback entry and has no provider attempt or result receipt.",
            ],
            "unmapped_behavior_note": (
                "The source test also exercises an unrelated historical UNKNOWN recovery. This overlay does not map or claim that Recovery-row behavior."
            ),
            "independent_oracle_gap": (
                "This tagged API test is supporting behavior evidence, not the independent full-row oracle. The Evidence store remains in memory, and the test does not exercise installed-service identity, protected personal storage, or a separately retained oracle result."
            ),
            "remaining_acceptance_gap": (
                "P0-TEMPORAL-001 remains NOT_TESTED and the test target remains unregistered pending exact packet adoption and later mapping review. The synthetic SQLCipher execution-ledger reopen is not installed-product acceptance or live PayPal evidence."
            ),
            "owner_choice_state": "INHERITED_UNCHANGED",
            "owner_action_state": row.get("owner_action_state"),
        },
        "exclusion_note": (
            "This overlay adds one source-digest-bound supporting test reference for P0-TEMPORAL-001 using only the row's existing R-005 and R-010 anchors. It does not change the frozen matrix, oracle, owner choices, manifest, adoption state, or test registration. All 50 cases remain NOT_TESTED."
        ),
    }
    return v24.dump(overlay)


def build_candidate(root: Path, overlay_raw: bytes) -> bytes:
    parent_raw, parent = v24.load(root, v24.CANDIDATE)
    parent_packet = (root / v24.PACKET).read_bytes()
    overlay = v24.parse(overlay_raw, "v1.7 overlay")
    candidate = copy.deepcopy(parent)
    candidate["candidate_id"] = CANDIDATE_ID
    candidate["created_at"] = "2026-11-07"
    candidate["supersedes_candidate_id"] = parent["candidate_id"]
    candidate["parent_candidate"] = {
        "candidate_id": parent["candidate_id"],
        "path": v24.CANDIDATE,
        "sha256": v24.sha(parent_raw),
    }
    candidate["parent_packet"] = {"path": v24.PACKET, "sha256": v24.sha(parent_packet)}
    candidate["current_owner_action"] = {
        "action_id": "ADOPT-P0-V2.5",
        "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.",
        "exact_digest_location": PACKET,
    }
    candidate["source_verified_test_mapping_increment_v1_7"] = {
        "path": OVERLAY,
        "sha256": v24.sha(overlay_raw),
        "source_snapshot_commit": SOURCE_SNAPSHOT_COMMIT,
        "selected_rows": 1,
        "existing_supporting_tests": 1,
        "complete_row_oracles": 0,
        "status": "draft_not_adopted",
        "approved_anchor_ids_only": ["R-005", "R-010"],
    }
    candidate["adoption_boundary"] = (
        "Draft successor to v2.4. It binds one exact synthetic SQLCipher API regression to P0-TEMPORAL-001 as "
        "supporting behavior evidence under the row's existing R-005 and R-010 anchors. The regression does not "
        "complete the independent row oracle or qualify the installed product. No adopted index, frozen manifest, "
        "matrix, oracle, or owner choices changed. All 50 rows remain NOT_TESTED; the target is unregistered and no "
        "mapped P0 suite was run during packet preparation."
    )
    candidate["artifacts"] = list(parent.get("artifacts", [])) + [
        {"path": v24.CANDIDATE, "sha256": v24.sha(parent_raw), "role": "Exact v2.4 predecessor candidate; preserved unchanged."},
        {"path": v24.PACKET, "sha256": v24.sha(parent_packet), "role": "Exact v2.4 predecessor packet; preserved unchanged."},
        {
            "path": OVERLAY,
            "sha256": v24.sha(overlay_raw),
            "role": "Source-digest-bound supporting SQLCipher amendment/currentness test for P0-TEMPORAL-001; no P0 qualification.",
        },
    ]
    return v24.dump(candidate)


def build_packet(root: Path, overlay_raw: bytes, candidate_raw: bytes) -> bytes:
    parent_raw = (root / v24.CANDIDATE).read_bytes()
    parent_packet = (root / v24.PACKET).read_bytes()
    overlay = v24.parse(overlay_raw, "v1.7 overlay")
    target = overlay["row"]["supporting_behavior_test"]
    lines = [
        "# P0 owner-review packet: candidate v2.5",
        "",
        f"- Candidate: {CANDIDATE_ID}",
        f"- Candidate SHA-256: {v24.sha(candidate_raw)}",
        f"- Exact predecessor: {overlay['predecessor']['candidate_id']}, SHA-256 {v24.sha(parent_raw)}",
        f"- Predecessor packet SHA-256: {v24.sha(parent_packet)}",
        f"- Evidence overlay: {OVERLAY}, SHA-256 {v24.sha(overlay_raw)}",
        f"- Pinned source snapshot: {SOURCE_SNAPSHOT_COMMIT}",
        f"- Protected baseline: adopted index {overlay['protected_baseline']['requirement_index_sha256']}; frozen manifest {overlay['protected_baseline']['manifest_sha256']}; oracle {overlay['protected_baseline']['oracle_draft_sha256']}; owner choices {overlay['protected_baseline']['owner_choices_sha256']}.",
        "- Status: draft only; exact-digest adoption remains open.",
        "- Owner action: `ADOPT-P0-V2.5` remains open; review the exact candidate and packet digests before any mapped P0 registration or execution.",
        "",
        "## P0-TEMPORAL-001 amendment currentness evidence",
        "",
        f"- Frozen matrix row/oracle: `{CASE_ID}` / `{overlay['row']['oracle_binding']['oracle_id']}`; matrix digest `{overlay['row_oracle_test_matrix']['sha256']}`.",
        f"- Existing direct approved anchors only: `{', '.join(overlay['row']['approved_anchor_ids'])}`. These IDs are copied from the frozen matrix; no anchor is added or promoted.",
        f"- Supporting test: `{target['package']}` `{target['symbol']}` in `{target['source_file']}`, source SHA-256 `{target['source_sha256']}`, line `{target['symbol_line']}`.",
        f"- Exact source constraint: `{target['source_build_constraints'][0]}`; requires Windows/amd64, cgo, pinned SQLCipher 4.20.0 inputs, and tags `bhg_sqlcipher,bhg_synthetic_integration`.",
        f"- Proposed target command, not run as mapped P0: `{target['proposed_command_not_executed_as_mapped_p0']}`.",
        "",
        "### Synthetic behavior supported by the reference",
        "",
    ]
    lines.extend(f"- {fact}" for fact in overlay["row"]["synthetic_expected_facts"])
    lines += [
        "",
        "### Limits and unresolved acceptance work",
        "",
        f"- {target['limit']}",
        f"- Independent oracle gap: {overlay['row']['independent_oracle_gap']}",
        f"- Scope note: {overlay['row']['unmapped_behavior_note']}",
        "- This is a proposed supporting reference, not a complete P0 row oracle. The target remains unregistered and was not run as mapped P0 during packet preparation.",
        "- The adopted v0.6 index, frozen 50-row manifest, oracle corpus, matrix v1.5, and owner-choice digest remain unchanged. All 50 cases remain NOT_TESTED with null build hashes. No provider calls or mapped-suite runs are represented by this packet.",
        "- P0 packet adoption and model-oracle adoption are separate open owner actions. No new owner choice is inferred.",
        "",
        f"Owner action `ADOPT-P0-V2.5`: review this exact packet and candidate digest `{v24.sha(candidate_raw)}`. Adoption would permit a later acceptance review of the proposed, still-unregistered reference; it would not mark the row tested or qualify SQLCipher product storage, installed-service restart, or provider permission.",
        "",
        "Packet-only validation: `python -B scripts/verify_p0_owner_review_v25.py`; `python -B -m unittest scripts.test_p0_owner_review_v25`. These commands verify packet consistency and protected inputs; they do not invoke the proposed Go target or the mapped P0 suite.",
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
            print(f"WROTE {relative} sha256={v24.sha(raw)}")
        print("No mapped P0 case was registered or run; all 50 remain NOT_TESTED.")
        return 0
    except (OSError, UnicodeDecodeError, ValueError) as error:
        print(f"FAIL: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
