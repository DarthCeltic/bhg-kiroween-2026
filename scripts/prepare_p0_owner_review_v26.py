from __future__ import annotations

import copy
import re
import sys
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from scripts import prepare_p0_owner_review_v25 as v25
from scripts import verify_p0_owner_review_v25 as verify_v25

v24 = v25.v24
P0 = "docs/evidence/p0"
SOURCE_SNAPSHOT_COMMIT = "9c2332d8b6a266718d96b6897ec28564a67ff0e9"
OVERLAY = f"{P0}/2026-11-08-p0-existing-test-target-overlay-v1.8.json"
CANDIDATE = f"{P0}/2026-11-08-owner-review-candidate-v2.6.json"
PACKET = f"{P0}/2026-11-08-owner-review-packet-v2.6.md"
OVERLAY_ID = "bhg.p0-existing-test-target-overlay.v1.8"
CANDIDATE_ID = "bhg.p0-owner-review.v2.6"
CASE_ID = "P0-RECOVERY-004"
SOURCE_FILE = "internal/execution/paypal_reconciliation_test.go"
SYMBOL = "TestPayPalCreateTimeoutBecomesUnknownAndReconcilesWithoutAnotherCreate"
REQUIRED_BEHAVIOR_MARKERS = (
    "providerInvoiceExists = true",
    "// Simulate PayPal accepting the exact draft while its response is lost.",
    'assertDraftState(t, ledger, reserved.OperationID, "unknown")',
    "restartedLedger, err := openSyntheticLedger(ledgerPath)",
    "linker.ReconcileUnknownPayPalDraft(context.Background(), reserved.OperationID)",
    "gotCreateCalls != 1",
    '"POST " + paypalSearchInvoicesPath',
    '"GET " + paypalInvoicesPath + "/INV2-SYNTHETIC-001"',
    "ledger.VerifyExecutionReceiptChain(context.Background())",
)

TARGET = {
    "package": "./internal/execution",
    "source_file": SOURCE_FILE,
    "symbol": SYMBOL,
    "target_id": f"{CASE_ID}:lost-create-response-read-only-reconciliation:supporting-test",
    "target_kind": "existing_supporting_behavior_test",
    "role": "fake HTTP provider timeout and reopened-ledger regression",
    "supports": (
        "A local fake HTTP server records one exact synthetic invoice DRAFT create before its response is lost. "
        "The local operation stays UNKNOWN across ledger close/reopen; explicit reconciliation uses only invoice "
        "search and GET, verifies one exact result receipt, and never issues a second create."
    ),
    "limit": (
        "Supporting implementation evidence only. The fake server is local, the execution ledger is a synthetic "
        "test ledger rather than qualified protected product storage, and the test does not independently qualify "
        "installed-service recovery, live Sandbox/account permission, or the complete row oracle."
    ),
    "proposed_command_not_executed_as_mapped_p0": (
        "go test ./internal/execution "
        "-run '^TestPayPalCreateTimeoutBecomesUnknownAndReconcilesWithoutAnotherCreate$' -count=1"
    ),
    "runner_requirements": {"platform": "windows/amd64", "provider": "local synthetic HTTP server", "build_constraints": []},
    "execution_state": "NOT_RUN_AS_MAPPED_P0",
    "registration_state": "PROPOSED_UNREGISTERED",
}


def inspect_source() -> dict[str, Any]:
    raw = v24.git_show(SOURCE_SNAPSHOT_COMMIT, SOURCE_FILE)
    source = raw.decode("utf-8")
    declaration = re.search(r"^func\s+" + re.escape(SYMBOL) + r"\s*\(", source, re.MULTILINE)
    if declaration is None:
        raise ValueError(f"{SYMBOL} is absent from pinned source {SOURCE_FILE}")
    next_function = re.search(r"^func\s+", source[declaration.end():], re.MULTILINE)
    end = declaration.end() + next_function.start() if next_function else len(source)
    body = source[declaration.start():end]
    missing = [marker for marker in REQUIRED_BEHAVIOR_MARKERS if marker not in body]
    if missing:
        raise ValueError(f"{SYMBOL} is missing required behavior markers within the exact test: {missing}")
    constraints = re.findall(r"^//go:build\s+(.+)$", source, re.MULTILINE)
    if constraints:
        raise ValueError(f"{SOURCE_FILE} acquired unexpected build constraints: {constraints}")
    return {
        "source_sha256": v24.sha(raw),
        "symbol_line": source.count("\n", 0, declaration.start()) + 1,
        "source_presence": "EXACT_TEST_SYMBOL_PRESENT_IN_PINNED_SOURCE",
        "source_build_constraints": [],
        "required_behavior_markers": list(REQUIRED_BEHAVIOR_MARKERS),
    }


def build_overlay(root: Path = ROOT, validate_parent: bool = True) -> bytes:
    if validate_parent:
        problems = verify_v25.verify(root)
        if problems:
            raise ValueError("v2.5 predecessor does not verify: " + "; ".join(problems))
    parent_raw, parent = v24.load(root, v25.CANDIDATE)
    parent_packet = (root / v25.PACKET).read_bytes()
    prior_overlay = (root / v25.OVERLAY).read_bytes()
    matrix_path = v24.v23.v22.MATRIX
    matrix_raw, matrix = v24.load(root, matrix_path)
    row = next((item for item in matrix.get("rows", []) if item.get("case_id") == CASE_ID), None)
    if row is None or row.get("approved_anchor_ids") != ["R-007"]:
        raise ValueError(f"{CASE_ID} frozen direct approved anchor must be R-007 only")
    expectation = row.get("manifest_expectation_draft", {})
    if expectation.get("status") != "NOT_TESTED" or expectation.get("build_hash") is not None:
        raise ValueError(f"{CASE_ID} frozen case state changed")
    target = {**TARGET, **inspect_source()}
    overlay = {
        "schema_version": "bhg.p0-existing-test-target-overlay.v1",
        "overlay_id": OVERLAY_ID,
        "status": "draft_not_adopted",
        "predecessor": {
            "candidate_id": parent["candidate_id"], "candidate_path": v25.CANDIDATE,
            "candidate_sha256": v24.sha(parent_raw), "packet_path": v25.PACKET,
            "packet_sha256": v24.sha(parent_packet), "prior_overlay_path": v25.OVERLAY,
            "prior_overlay_sha256": v24.sha(prior_overlay), "prior_overlay_id": v25.OVERLAY_ID,
        },
        "source_snapshot": {
            "commit": SOURCE_SNAPSHOT_COMMIT,
            "description": "Exact integrated source containing the local fake-provider lost-response and read-only recovery test.",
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
            "selected_rows": 1, "existing_supporting_tests": 1, "complete_row_oracles": 0,
            "direct_approved_anchor_rows": 1, "approved_anchor_ids": ["R-007"],
            "mapped_tests_executed": False, "targets_registered": 0,
        },
        "execution_boundary": {
            "mapped_suite_executed": False, "provider_calls_made": False,
            "dispatch_enabled": False, "case_statuses": {"NOT_TESTED": 50},
        },
        "row": {
            "case_id": CASE_ID, "requirement": expectation.get("requirement"),
            "classification": row.get("active_spec_review_not_an_index_anchor", {}).get("classification"),
            "approved_anchor_ids": ["R-007"], "approved_anchor_statement": row.get("approved_anchor_statement"),
            "anchor_state": "FROZEN_MATRIX_APPROVED_ANCHOR_REFERENCED; NO_ANCHOR_ADDED_OR_PROMOTED",
            "oracle_binding": {
                "oracle_id": row.get("oracle_id"),
                "oracle_sha256": parent["current_review_artifacts"]["oracle"]["sha256"],
                "matrix_row_sha256": v24.sha(v24.dump(row)),
            },
            "supporting_behavior_test": target,
            "synthetic_expected_facts": [
                "The local fake provider observes one exact synthetic draft create before its response is lost.",
                "The reopened ledger still reports UNKNOWN before explicit read-only reconciliation.",
                "Reconciliation performs invoice search and one GET, verifies one receipt, and never repeats create.",
            ],
            "independent_oracle_gap": (
                "The test asserts its own fake-server routes and ledger state; it is not a separately retained "
                "independent full-row oracle over installed product evidence and exact build identity."
            ),
            "remaining_acceptance_gap": (
                "P0-RECOVERY-004 remains NOT_TESTED. The proposed target is unregistered until exact packet adoption "
                "and later row-mapping review; local fake HTTP evidence does not qualify live Sandbox recovery."
            ),
            "owner_choice_state": "INHERITED_UNCHANGED",
            "owner_action_state": row.get("owner_action_state"),
        },
        "exclusion_note": (
            "This overlay adds one source-digest-bound supporting test reference for P0-RECOVERY-004 under the "
            "row's sole R-007 approved anchor. Proposed R-018/R-036 are not promoted. It does not change the "
            "frozen matrix, oracle, owner choices, index, or manifest. All 50 cases remain NOT_TESTED."
        ),
    }
    return v24.dump(overlay)


def build_candidate(root: Path, overlay_raw: bytes) -> bytes:
    parent_raw, parent = v24.load(root, v25.CANDIDATE)
    parent_packet = (root / v25.PACKET).read_bytes()
    candidate = copy.deepcopy(parent)
    candidate["candidate_id"] = CANDIDATE_ID
    candidate["created_at"] = "2026-11-08"
    candidate["supersedes_candidate_id"] = parent["candidate_id"]
    candidate["parent_candidate"] = {
        "candidate_id": parent["candidate_id"], "path": v25.CANDIDATE, "sha256": v24.sha(parent_raw),
    }
    candidate["parent_packet"] = {"path": v25.PACKET, "sha256": v24.sha(parent_packet)}
    candidate["current_owner_action"] = {
        "action_id": "ADOPT-P0-V2.6", "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.", "exact_digest_location": PACKET,
    }
    candidate["source_verified_test_mapping_increment_v1_8"] = {
        "path": OVERLAY, "sha256": v24.sha(overlay_raw),
        "source_snapshot_commit": SOURCE_SNAPSHOT_COMMIT, "selected_rows": 1,
        "existing_supporting_tests": 1, "complete_row_oracles": 0,
        "status": "draft_not_adopted", "approved_anchor_ids_only": ["R-007"],
    }
    candidate["adoption_boundary"] = (
        "Draft successor to v2.5. One exact fake-provider lost-response/reopen/reconciliation regression is "
        "partial supporting evidence for P0-RECOVERY-004 under the existing R-007 anchor. It does not complete "
        "the independent row oracle or qualify installed product storage or live Sandbox. No protected index, "
        "manifest, matrix, oracle, or owner choices changed. All 50 cases remain NOT_TESTED; the target is "
        "unregistered and no mapped P0 suite was run during packet preparation."
    )
    candidate["artifacts"] = list(parent.get("artifacts", [])) + [
        {"path": v25.CANDIDATE, "sha256": v24.sha(parent_raw), "role": "Exact v2.5 predecessor candidate; preserved unchanged."},
        {"path": v25.PACKET, "sha256": v24.sha(parent_packet), "role": "Exact v2.5 predecessor packet; preserved unchanged."},
        {"path": OVERLAY, "sha256": v24.sha(overlay_raw), "role": "Partial R-007 fake-provider recovery reference; no P0 qualification."},
    ]
    return v24.dump(candidate)


def build_packet(root: Path, overlay_raw: bytes, candidate_raw: bytes) -> bytes:
    parent_raw = (root / v25.CANDIDATE).read_bytes()
    parent_packet = (root / v25.PACKET).read_bytes()
    overlay = v24.parse(overlay_raw, "v1.8 overlay")
    target = overlay["row"]["supporting_behavior_test"]
    lines = [
        "# P0 owner-review packet: candidate v2.6", "",
        f"- Candidate: {CANDIDATE_ID}", f"- Candidate SHA-256: {v24.sha(candidate_raw)}",
        f"- Exact predecessor: {overlay['predecessor']['candidate_id']}, SHA-256 {v24.sha(parent_raw)}",
        f"- Predecessor packet SHA-256: {v24.sha(parent_packet)}",
        f"- Evidence overlay: {OVERLAY}, SHA-256 {v24.sha(overlay_raw)}",
        f"- Pinned source snapshot: {SOURCE_SNAPSHOT_COMMIT}",
        f"- Protected baseline: adopted index {overlay['protected_baseline']['requirement_index_sha256']}; "
        f"frozen manifest {overlay['protected_baseline']['manifest_sha256']}; oracle "
        f"{overlay['protected_baseline']['oracle_draft_sha256']}; owner choices {overlay['protected_baseline']['owner_choices_sha256']}.",
        "- Status: draft only; exact-digest adoption remains open.",
        "- Owner action: `ADOPT-P0-V2.6` remains open before any mapped registration or execution.", "",
        "## P0-RECOVERY-004 lost-response evidence", "",
        f"- Frozen matrix row/oracle: `{CASE_ID}` / `{overlay['row']['oracle_binding']['oracle_id']}`; "
        f"matrix digest `{overlay['row_oracle_test_matrix']['sha256']}`.",
        "- Existing direct approved anchor only: `R-007`. Proposed R-018/R-036 are not promoted.",
        f"- Supporting test: `{target['package']}` `{target['symbol']}` in `{target['source_file']}`, "
        f"source SHA-256 `{target['source_sha256']}`, line `{target['symbol_line']}`.",
        f"- Proposed target command, not run as mapped P0: `{target['proposed_command_not_executed_as_mapped_p0']}`.", "",
        "### Synthetic behavior supported by the reference", "",
    ]
    lines.extend(f"- {fact}" for fact in overlay["row"]["synthetic_expected_facts"])
    lines += [
        "", "### Limits and unresolved acceptance work", "",
        f"- {target['limit']}", f"- Independent oracle gap: {overlay['row']['independent_oracle_gap']}",
        "- This is partial support, not a complete P0 row oracle. The target is unregistered and was not run as mapped P0 during packet preparation.",
        "- The adopted v0.6 index, frozen 50-row manifest, oracle corpus, matrix v1.5, and owner choices remain unchanged. All 50 cases remain NOT_TESTED with null build hashes. No mapped-suite or external provider call is represented here.",
        "- P0-PRIVACY-001 remains without a direct approved anchor; this packet does not infer one. Model-oracle adoption is separate.", "",
        f"Owner action `ADOPT-P0-V2.6`: review this exact packet and candidate digest `{v24.sha(candidate_raw)}`. "
        "Adoption would only permit later review of the proposed mapping; it would not mark the row tested or qualify live Sandbox or installed-service recovery.", "",
        "Packet-only validation: `python -B scripts/verify_p0_owner_review_v26.py`; "
        "`python -B -m unittest scripts.test_p0_owner_review_v26`. These checks do not invoke the proposed Go target or mapped P0 suite.", "",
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
