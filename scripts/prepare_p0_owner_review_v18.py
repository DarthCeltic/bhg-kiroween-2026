from __future__ import annotations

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
BASE_COMMIT = "1bb4eaaf2d12b041e57467ddb201145ff6a0c145"
V17_CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v1.7.json"
V17_PACKET = f"{P0}/2026-11-06-owner-review-packet-v1.7.md"
V17_AUDIT = f"{P0}/2026-11-06-p0-executable-target-audit-v1.0.json"
MATRIX = f"{P0}/2026-11-06-p0-row-oracle-test-matrix-v1.5.json"
MANIFEST = "fixtures/p0-manifest.json"
INDEX = f"{P0}/bhg-requirement-index-v0.6-2026-10-19.md"
ORACLE = f"{P0}/2026-11-05-p0-synthetic-oracle-test-drafts-v1.3.md"
OWNER_CHOICES = f"{P0}/2026-11-03-owner-decisions-and-open-choices-v0.9.md"
OVERLAY = f"{P0}/2026-11-06-p0-existing-test-target-overlay-v1.0.json"
CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v1.8.json"
PACKET = f"{P0}/2026-11-06-owner-review-packet-v1.8.md"
CANDIDATE_ID = "bhg.p0-owner-review.v1.8"
OVERLAY_ID = "bhg.p0-existing-test-target-overlay.v1.0"

# These are additive references to existing behavior tests. They do not replace
# the adopted row/oracle contract or qualify any P0 case.
TEST_TARGETS: dict[str, list[dict[str, str]]] = {
    "P0-CONFLICT-004": [
        {
            "package": "./internal/evidence",
            "source_file": "internal/evidence/resolution_test.go",
            "symbol": "TestAssertionResolutionIsExactAppendOnlyAndDateScoped",
            "role": "primary",
            "supports": "Exact version/date binding and append-only resolution history.",
            "limit": "Synthetic evidence only; does not prove Windows authenticator or protected durable-storage acceptance.",
        },
        {
            "package": "./internal/experience/api",
            "source_file": "internal/experience/api/assertion_resolution_test.go",
            "symbol": "TestAssertionResolutionRouteRequiresConfirmationAndExactCurrentClaims",
            "role": "companion-1",
            "supports": "The route requires confirmation against the exact current claim set.",
            "limit": "Component/API behavior only; not installed owner-authenticator evidence.",
        },
        {
            "package": "./internal/experience/api",
            "source_file": "internal/experience/api/assertion_resolution_test.go",
            "symbol": "TestAssertionResolutionRequiresExactActionAuthorizer",
            "role": "companion-2",
            "supports": "The action authorizer must match the exact resolution action.",
            "limit": "Synthetic authorization proof only; not physical authenticator qualification.",
        },
    ],
    "P0-TEMPORAL-001": [
        {
            "package": "./internal/execution",
            "source_file": "internal/execution/draft_review_test.go",
            "symbol": "TestLinkedAmendmentInvalidatesOnlyTheBoundPayPalApproval",
            "role": "primary",
            "supports": "A linked amendment invalidates the exact dependent approval.",
            "limit": "Synthetic ledger behavior; does not prove installed-provider acceptance.",
        },
        {
            "package": "./internal/experience/api",
            "source_file": "internal/experience/api/amendment_watch_draft_scope_integration_test.go",
            "symbol": "TestSyntheticAmendmentQueuesWatchEventAndStalesOnlyExactDraftScope",
            "role": "companion-1",
            "supports": "The API amendment path queues the event and stales only the exact draft scope.",
            "limit": "Synthetic API integration; no provider request is issued.",
        },
        {
            "package": "./internal/execution",
            "source_file": "internal/execution/paypal_amendment_provider_boundary_test.go",
            "symbol": "TestDispatchAfterLinkedAmendmentMakesNoProviderRequests",
            "role": "companion-2",
            "supports": "Stale approval is rejected before provider-adapter entry.",
            "limit": "Fake/recording boundary only; not live PayPal qualification.",
        },
    ],
    "P0-TEMPORAL-005": [
        {
            "package": "./internal/experience/api",
            "source_file": "internal/experience/api/f04_retraction_after_approval_currentness_test.go",
            "symbol": "TestSyntheticAssertionRetractionInvalidatesExactDraftApproval",
            "role": "primary",
            "supports": "Retraction invalidates the exact draft approval through the API journey.",
            "limit": "Requires build tag bhg_synthetic_integration; synthetic SQLite/API acceptance only.",
        },
        {
            "package": "./internal/execution",
            "source_file": "internal/execution/assertion_retraction_test.go",
            "symbol": "TestSyntheticAssertionRetractionInvalidatesOnlyDependentApprovalAndBlocksReuse",
            "role": "companion-1",
            "supports": "Only dependent approval is invalidated and cannot be reused.",
            "limit": "Synthetic execution-ledger behavior only.",
        },
        {
            "package": "./internal/execution",
            "source_file": "internal/execution/assertion_retraction_test.go",
            "symbol": "TestSyntheticAssertionRetractionLedgerFailureRollsBackAndKeepsApprovalCurrent",
            "role": "companion-2",
            "supports": "A failed ledger invalidation rolls back rather than partially mutating state.",
            "limit": "Synthetic SQLite failure injection only.",
        },
    ],
    "P0-RECOVERY-005": [
        {
            "package": "./internal/execution",
            "source_file": "internal/execution/draft_ledger_test.go",
            "symbol": "TestDispatchCreateResponseStorageFailureRemainsUnknownAndDoesNotRetry",
            "role": "primary",
            "supports": "A create response that cannot be persisted remains UNKNOWN and is not re-posted.",
            "limit": "Synthetic provider response and SQLite persistence failure only.",
        },
        {
            "package": "./internal/execution",
            "source_file": "internal/execution/p0_recovery005_readback_persistence_test.go",
            "symbol": "TestReadbackObservationStorageFailureRemainsUnknownAndDoesNotRetry",
            "role": "companion-1",
            "supports": "A failed readback-observation write remains UNKNOWN and is not retried as create.",
            "limit": "Synthetic readback/persistence failure only; not a power-loss or installed-service restart test.",
        },
    ],
}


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


def _git_show(path: str) -> bytes:
    try:
        return read_snapshot_bytes(BASE_COMMIT, path)
    except SnapshotMissingError as error:
        raise ValueError(f"cannot read pinned source {BASE_COMMIT}:{path}: {error}") from error


def _inspect_source(path: str, symbol: str) -> dict[str, Any]:
    raw = _git_show(path)
    text = raw.decode("utf-8")
    declaration = re.search(r"^func\s+" + re.escape(symbol) + r"\s*\(", text, re.MULTILINE)
    if declaration is None:
        raise ValueError(f"{symbol} is absent from pinned source {path}")
    build_constraints: list[str] = []
    for line in text.splitlines()[:20]:
        if line.startswith("//go:build "):
            build_constraints.append(line.removeprefix("//go:build ").strip())
        elif line.startswith("// +build "):
            build_constraints.append(line.removeprefix("// +build ").strip())
    line_number = text.count("\n", 0, declaration.start()) + 1
    command = "go test "
    if build_constraints:
        command += "-tags " + ",".join(build_constraints) + " "
    command += f"{TEST_PACKAGE_BY_FILE[path]} -run '^{symbol}$' -count=1"
    return {
        "source_file": path,
        "source_sha256": sha(raw),
        "symbol": symbol,
        "symbol_line": line_number,
        "go_build_constraints": build_constraints,
        "source_presence": "EXACT_TEST_SYMBOL_PRESENT_IN_PINNED_SOURCE",
        "proposed_command_not_executed": command,
    }


TEST_PACKAGE_BY_FILE = {
    target["source_file"]: target["package"]
    for records in TEST_TARGETS.values()
    for target in records
}


def _protected_inputs(root: Path, candidate: dict[str, Any]) -> dict[str, bytes]:
    paths = {
        "index": INDEX,
        "manifest": MANIFEST,
        "oracle": ORACLE,
        "owner_choices": OWNER_CHOICES,
        "v17_candidate": V17_CANDIDATE,
        "v17_packet": V17_PACKET,
    }
    data = {name: (root / path).read_bytes() for name, path in paths.items()}
    expected = {
        "index": candidate["baseline"]["requirement_index_sha256"],
        "manifest": candidate["baseline"]["manifest_sha256"],
        "oracle": candidate["current_review_artifacts"]["oracle"]["sha256"],
        "owner_choices": candidate["owner_review_boundary"]["owner_choices_sha256"],
    }
    for name, digest in expected.items():
        if sha(data[name]) != digest:
            raise ValueError(f"protected {name} digest differs from v1.7")
    for name, path in (("v17_candidate", V17_CANDIDATE), ("v17_packet", V17_PACKET)):
        if data[name] != _git_show(path):
            raise ValueError(f"v1.7 predecessor changed from pinned base: {path}")
    manifest = json.loads(data["manifest"].decode("utf-8"))
    if len(manifest.get("cases", [])) != 50 or manifest.get("status") != "NOT_TESTED":
        raise ValueError("frozen P0 manifest is not 50 rows in NOT_TESTED state")
    if any(case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None
           for case in manifest.get("cases", [])):
        raise ValueError("frozen P0 manifest contains a changed status or build hash")
    return data


def build_overlay(root: Path = ROOT) -> bytes:
    candidate_raw, candidate = load(root, V17_CANDIDATE)
    audit_raw, audit = load(root, V17_AUDIT)
    matrix_raw, matrix = load(root, MATRIX)
    protected = _protected_inputs(root, candidate)
    if candidate.get("candidate_id") != "bhg.p0-owner-review.v1.7":
        raise ValueError("expected exact v1.7 predecessor")
    if candidate.get("executable_target_audit") != {
        "path": V17_AUDIT,
        "sha256": sha(audit_raw),
        "target_count": audit.get("coverage", {}).get("target_records"),
        "status": "draft_not_adopted",
    }:
        raise ValueError("v1.7 target-audit binding is inconsistent")
    if candidate.get("row_oracle_test_matrix", {}).get("sha256") != sha(matrix_raw):
        raise ValueError("v1.7 matrix digest is inconsistent")

    audit_primary: dict[str, dict[str, Any]] = {}
    for target in audit.get("targets", []):
        if target.get("target_role") == "primary":
            audit_primary[target["case_id"]] = target

    matrix_rows = {row.get("case_id"): row for row in matrix.get("rows", [])}
    resolved_rows = []
    target_count = 0
    for case_id, records in TEST_TARGETS.items():
        row = matrix_rows.get(case_id)
        inherited = audit_primary.get(case_id)
        if row is None or inherited is None:
            raise ValueError(f"selected case is absent from v1.7 mapping/audit: {case_id}")
        classification = row.get("active_spec_review_not_an_index_anchor", {}).get("classification")
        targets = []
        for record in records:
            if TEST_PACKAGE_BY_FILE.get(record["source_file"]) != record["package"]:
                raise ValueError(f"package/file binding is inconsistent for {record['symbol']}")
            targets.append({
                **record,
                **_inspect_source(record["source_file"], record["symbol"]),
                "target_id": f"{case_id}:{record['role']}:existing-behavior-reference",
                "target_kind": "existing_supporting_behavior_test",
                "execution_state": "NOT_RUN",
                "registration_state": "PROPOSED_UNREGISTERED",
            })
            target_count += 1
        resolved_rows.append({
            "case_id": case_id,
            "requirement": row["manifest_expectation_draft"]["requirement"],
            "classification": classification,
            "approved_anchor_ids": row.get("approved_anchor_ids", []),
            "oracle_binding": {
                "oracle_id": row["oracle_id"],
                "oracle_sha256": inherited["oracle_sha256"],
                "matrix_path": MATRIX,
                "matrix_sha256": sha(matrix_raw),
            },
            "inherited_proposed_target": {
                "package": inherited["package"],
                "symbol": inherited["symbol_or_procedure"],
                "focus": inherited["focus"],
            },
            "existing_behavior_targets": targets,
            "coverage_limit": "These source references support review of existing synthetic behavior only. They are not the row's independent acceptance result, do not replace its oracle, and have not been executed.",
            "owner_choice_state": "INHERITED_UNCHANGED",
        })

    baseline = {
        "requirement_index_sha256": sha(protected["index"]),
        "manifest_sha256": sha(protected["manifest"]),
        "oracle_draft_sha256": sha(protected["oracle"]),
        "owner_choices_sha256": sha(protected["owner_choices"]),
        "manifest_case_states": {"NOT_TESTED": 50},
    }
    overlay = {
        "schema_version": "bhg.p0-existing-test-target-overlay.v1",
        "overlay_id": OVERLAY_ID,
        "status": "draft_not_adopted",
        "predecessor": {
            "candidate_id": candidate["candidate_id"],
            "candidate_path": V17_CANDIDATE,
            "candidate_sha256": sha(candidate_raw),
            "packet_path": V17_PACKET,
            "packet_sha256": sha(protected["v17_packet"]),
        },
        "source_snapshot": {
            "commit": BASE_COMMIT,
            "description": "Static `git show` inspection only; no mapped Go test was run.",
        },
        "protected_baseline": baseline,
        "coverage": {
            "selected_rows": len(resolved_rows),
            "existing_test_targets": target_count,
            "classes": {row["classification"]: sum(1 for item in resolved_rows if item["classification"] == row["classification"])
                        for row in resolved_rows},
            "mapped_tests_executed": False,
            "targets_registered": 0,
        },
        "execution_boundary": {
            "mapped_suite_executed": False,
            "provider_calls_made": False,
            "dispatch_enabled": False,
            "case_statuses": {"NOT_TESTED": 50},
        },
        "rows": resolved_rows,
    }
    return dump(overlay)


def build_candidate(root: Path, overlay_raw: bytes) -> bytes:
    candidate_raw, parent = load(root, V17_CANDIDATE)
    packet_raw = (root / V17_PACKET).read_bytes()
    candidate = json.loads(json.dumps(parent))
    candidate["candidate_id"] = CANDIDATE_ID
    candidate["created_at"] = "2026-11-06"
    candidate["supersedes_candidate_id"] = parent["candidate_id"]
    candidate["parent_candidate"] = {
        "candidate_id": parent["candidate_id"],
        "path": V17_CANDIDATE,
        "sha256": sha(candidate_raw),
    }
    candidate["parent_packet"] = {"path": V17_PACKET, "sha256": sha(packet_raw)}
    candidate["current_owner_action"] = {
        "action_id": "ADOPT-P0-V1.8",
        "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.",
        "exact_digest_location": PACKET,
    }
    candidate["source_verified_test_mapping"] = {
        "path": OVERLAY,
        "sha256": sha(overlay_raw),
        "source_snapshot_commit": BASE_COMMIT,
        "selected_rows": 4,
        "existing_test_targets": 11,
        "status": "draft_not_adopted",
    }
    candidate["adoption_boundary"] = (
        "Draft successor to v1.7. It adds exact source-digest and build-tag references for existing synthetic behavior tests on four selected G/P rows. "
        "It does not alter row requirements, approved anchors, oracle expectations, owner choices, or the frozen 50-case manifest. "
        "References are not test execution or acceptance evidence. No mapped test is registered or run, and every case remains NOT_TESTED."
    )
    candidate["artifacts"] = list(parent.get("artifacts", [])) + [
        {"path": V17_CANDIDATE, "sha256": sha(candidate_raw), "role": "Exact v1.7 predecessor candidate; preserved unchanged."},
        {"path": V17_PACKET, "sha256": sha(packet_raw), "role": "Exact v1.7 predecessor packet; preserved unchanged."},
        {"path": OVERLAY, "sha256": sha(overlay_raw), "role": "Four-row source-digest-bound references to existing synthetic behavior tests; not execution evidence."},
    ]
    return dump(candidate)


def build_packet(root: Path, overlay_raw: bytes, candidate_raw: bytes) -> bytes:
    overlay = json.loads(overlay_raw.decode("utf-8"))
    candidate = json.loads(candidate_raw.decode("utf-8"))
    parent_raw = (root / V17_CANDIDATE).read_bytes()
    parent_packet = (root / V17_PACKET).read_bytes()
    lines = [
        "# P0 owner-review packet: candidate v1.8",
        "",
        f"- Candidate: `{CANDIDATE_ID}`",
        f"- Candidate SHA-256: `{sha(candidate_raw)}`",
        f"- Exact predecessor: `{candidate['supersedes_candidate_id']}`, SHA-256 `{sha(parent_raw)}`",
        f"- Predecessor packet SHA-256: `{sha(parent_packet)}`",
        f"- Existing-test target overlay: `{OVERLAY}`, SHA-256 `{sha(overlay_raw)}`",
        f"- Source snapshot: `{BASE_COMMIT}` (static source inspection only)",
        f"- Protected baseline: index `{candidate['baseline']['requirement_index_sha256']}`; manifest `{candidate['baseline']['manifest_sha256']}`; oracle draft `{candidate['current_review_artifacts']['oracle']['sha256']}`; owner choices `{candidate['owner_review_boundary']['owner_choices_sha256']}`.",
        "- Status: draft only; exact-digest adoption remains open.",
        "",
        "## Bounded mapping increment",
        "",
        "This successor adds source-digest and Go build-constraint references for existing tests on four rows: one G row and three P rows. These are supporting synthetic behavior tests, not the rows' independent expected results. The frozen requirement index, manifest, oracle draft, matrix, row mappings, approved-anchor set, and owner choices are inherited unchanged.",
        "",
        f"The overlay records {overlay['coverage']['selected_rows']} rows and {overlay['coverage']['existing_test_targets']} exact test symbols. Source files were read from the pinned Git tree; symbol names, source locations, SHA-256 digests, and build tags were inspected without running tests.",
        "",
        "| Case | Class | Role | Package | Exact symbol | Source SHA-256 | Build constraints | Limit |",
        "| --- | --- | --- | --- | --- | --- | --- | --- |",
    ]
    for row in overlay["rows"]:
        for target in row["existing_behavior_targets"]:
            tags = ",".join(target["go_build_constraints"]) or "none"
            limit = target["limit"].replace("|", "\\|")
            lines.append(
                f"| {row['case_id']} | {row['classification']} | {target['role']} | `{target['package']}` | `^{target['symbol']}$` | `{target['source_sha256']}` | `{tags}` | {limit} |"
            )
    lines.extend([
        "",
        "## Adoption and execution boundary",
        "",
        f"Review and adopt exact candidate SHA-256 `{sha(candidate_raw)}` only if these additional source references are accurate. Adoption would approve the reviewed packet contract and mappings; it would not execute any test, mark a case tested, qualify the product, or authorize provider operations.",
        "",
        "All target references remain proposed and unregistered. No mapped P0 case was run. No provider calls or dispatch were enabled. The manifest remains 50/50 NOT_TESTED with null build hashes. The one open row choice, model-oracle adoption, and all other inherited owner choices remain exactly as recorded in v1.7.",
        "",
        "Run `python scripts/verify_p0_owner_review_v18.py` and `python -m unittest scripts.test_p0_owner_review_v18` to validate packet consistency only. These commands inspect files and hashes; they do not run the mapped suite.",
        "",
        "The source references do not establish installed UI behavior, physical owner authentication, Windows isolation, SQLCipher product qualification, or live PayPal authority. Each remains subject to its existing acceptance procedure.",
        "",
    ])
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
        print("No P0 tests were executed.")
        return 0
    except (OSError, UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        print(f"FAIL: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
