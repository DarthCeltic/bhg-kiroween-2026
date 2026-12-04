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
BASE_COMMIT = "cdb2709619077a7b55e733a4c4d183dd66c82b9c"
V18_CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v1.8.json"
V18_PACKET = f"{P0}/2026-11-06-owner-review-packet-v1.8.md"
V18_OVERLAY = f"{P0}/2026-11-06-p0-existing-test-target-overlay-v1.0.json"
V17_AUDIT = f"{P0}/2026-11-06-p0-executable-target-audit-v1.0.json"
MATRIX = f"{P0}/2026-11-06-p0-row-oracle-test-matrix-v1.5.json"
MANIFEST = "fixtures/p0-manifest.json"
INDEX = f"{P0}/bhg-requirement-index-v0.6-2026-10-19.md"
ORACLE = f"{P0}/2026-11-05-p0-synthetic-oracle-test-drafts-v1.3.md"
OWNER_CHOICES = f"{P0}/2026-11-03-owner-decisions-and-open-choices-v0.9.md"
OVERLAY = f"{P0}/2026-11-06-p0-existing-test-target-overlay-v1.1.json"
CANDIDATE = f"{P0}/2026-11-06-owner-review-candidate-v1.9.json"
PACKET = f"{P0}/2026-11-06-owner-review-packet-v1.9.md"
CANDIDATE_ID = "bhg.p0-owner-review.v1.9"
OVERLAY_ID = "bhg.p0-existing-test-target-overlay.v1.1"
CASE_ID = "P0-SOURCE-010"

TEST_TARGETS = [
    {
        "package": "./internal/evidence",
        "source_file": "internal/evidence/store_test.go",
        "symbol": "TestOwnerDeclaredSourcePredecessorsAreAcyclicAndCorrectable",
        "role": "primary",
        "supports": "Source predecessor corrections retain versioned lineage events and reject cyclic replacement.",
        "limit": "Synthetic lineage behavior only; does not join original bytes and old/new assertions in one acceptance oracle.",
    },
    {
        "package": "./internal/evidence",
        "source_file": "internal/evidence/store_test.go",
        "symbol": "TestAcceptAssertionChecksScopeAndRecordsLinkedOwnerHistory",
        "role": "companion-1",
        "supports": "An accepted assertion is scope-bound and records linked append-only history.",
        "limit": "Does not test source correction and assertion-version retention together.",
    },
    {
        "package": "./internal/evidence",
        "source_file": "internal/evidence/store_test.go",
        "symbol": "TestRetractAssertionRetainsHistoryAndExcludesItFromCurrentAuthority",
        "role": "companion-2",
        "supports": "A retracted assertion remains in history and is excluded from current authority.",
        "limit": "Retraction history is adjacent supporting behavior, not source-revision correction coverage.",
    },
    {
        "package": "./internal/experience/api",
        "source_file": "internal/experience/api/source_lineage_test.go",
        "symbol": "TestOwnerDeclaredSourceLineageAPIRequiresLocalExplicitWritesAndRetainsCorrections",
        "role": "companion-3",
        "supports": "The API requires an explicit local lineage write and preserves correction/retraction events.",
        "limit": "Synthetic API test; it does not establish installed UI or durable protected-store acceptance.",
    },
]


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


def _git_show(path: str) -> bytes:
    try:
        return read_snapshot_bytes(BASE_COMMIT, path)
    except SnapshotMissingError as error:
        raise ValueError(f"cannot read pinned source {BASE_COMMIT}:{path}: {error}") from error


def _inspect_source(path: str, symbol: str, package: str) -> dict[str, Any]:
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
    command += f"{package} -run '^{symbol}$' -count=1"
    return {
        "source_sha256": sha(raw),
        "symbol": symbol,
        "symbol_line": line_number,
        "go_build_constraints": build_constraints,
        "source_presence": "EXACT_TEST_SYMBOL_PRESENT_IN_PINNED_SOURCE",
        "proposed_command_not_executed": command,
    }


def _protected_inputs(root: Path, parent: dict[str, Any]) -> dict[str, bytes]:
    paths = {
        "index": INDEX,
        "manifest": MANIFEST,
        "oracle": ORACLE,
        "owner_choices": OWNER_CHOICES,
        "v18_candidate": V18_CANDIDATE,
        "v18_packet": V18_PACKET,
        "v18_overlay": V18_OVERLAY,
    }
    data = {name: (root / path).read_bytes() for name, path in paths.items()}
    expected = {
        "index": parent["baseline"]["requirement_index_sha256"],
        "manifest": parent["baseline"]["manifest_sha256"],
        "oracle": parent["current_review_artifacts"]["oracle"]["sha256"],
        "owner_choices": parent["owner_review_boundary"]["owner_choices_sha256"],
        "v18_overlay": parent["source_verified_test_mapping"]["sha256"],
    }
    for name, digest in expected.items():
        if sha(data[name]) != digest:
            raise ValueError(f"protected {name} digest differs from v1.8")
    for name, path in (("v18_candidate", V18_CANDIDATE), ("v18_packet", V18_PACKET), ("v18_overlay", V18_OVERLAY)):
        if data[name] != _git_show(path):
            raise ValueError(f"v1.8 predecessor artifact changed from pinned base: {path}")
    manifest = json.loads(data["manifest"].decode("utf-8"))
    if len(manifest.get("cases", [])) != 50 or manifest.get("status") != "NOT_TESTED" or \
        any(case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None
            for case in manifest.get("cases", [])):
        raise ValueError("frozen P0 manifest is not 50 rows in NOT_TESTED state with null build hashes")
    return data


def build_overlay(root: Path = ROOT) -> bytes:
    parent_raw, parent = load(root, V18_CANDIDATE)
    parent_packet = (root / V18_PACKET).read_bytes()
    v18_overlay_raw, v18_overlay = load(root, V18_OVERLAY)
    matrix_raw, matrix = load(root, MATRIX)
    audit_raw, audit = load(root, V17_AUDIT)
    protected = _protected_inputs(root, parent)
    if parent.get("candidate_id") != "bhg.p0-owner-review.v1.8":
        raise ValueError("expected exact v1.8 predecessor")
    if parent.get("row_oracle_test_matrix", {}).get("sha256") != sha(matrix_raw):
        raise ValueError("v1.8 matrix digest differs")
    if parent.get("executable_target_audit", {}).get("sha256") != sha(audit_raw):
        raise ValueError("v1.8 inherited executable audit digest differs")
    row = next((item for item in matrix.get("rows", []) if item.get("case_id") == CASE_ID), None)
    inherited = next((item for item in audit.get("targets", [])
                      if item.get("case_id") == CASE_ID and item.get("target_role") == "primary"), None)
    if row is None or inherited is None:
        raise ValueError(f"{CASE_ID} is absent from the inherited row map or target audit")
    if row.get("active_spec_review_not_an_index_anchor", {}).get("classification") != "P":
        raise ValueError("selected row is no longer classified P in the inherited matrix")
    anchors = row.get("approved_anchor_ids", [])
    if anchors != ["R-015"]:
        raise ValueError("selected row no longer has only the reviewed approved anchor R-015")

    targets = []
    for record in TEST_TARGETS:
        targets.append({
            **record,
            **_inspect_source(record["source_file"], record["symbol"], record["package"]),
            "target_id": f"{CASE_ID}:{record['role']}:existing-behavior-reference",
            "target_kind": "existing_supporting_behavior_test",
            "execution_state": "NOT_RUN",
            "registration_state": "PROPOSED_UNREGISTERED",
        })

    overlay = {
        "schema_version": "bhg.p0-existing-test-target-overlay.v1",
        "overlay_id": OVERLAY_ID,
        "status": "draft_not_adopted",
        "predecessor": {
            "candidate_id": parent["candidate_id"],
            "candidate_path": V18_CANDIDATE,
            "candidate_sha256": sha(parent_raw),
            "packet_path": V18_PACKET,
            "packet_sha256": sha(parent_packet),
            "prior_overlay_path": V18_OVERLAY,
            "prior_overlay_sha256": sha(v18_overlay_raw),
            "prior_overlay_id": v18_overlay.get("overlay_id"),
        },
        "source_snapshot": {
            "commit": BASE_COMMIT,
            "description": "Static git-show inspection only; no mapped Go test was run.",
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
            "existing_test_targets": len(targets),
            "classification": "P",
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
            "requirement": row["manifest_expectation_draft"]["requirement"],
            "classification": "P",
            "approved_anchor_ids": anchors,
            "oracle_binding": {
                "oracle_id": row["oracle_id"],
                "oracle_sha256": inherited["oracle_sha256"],
            },
            "inherited_proposed_target": {
                "package": inherited["package"],
                "symbol": inherited["symbol_or_procedure"],
                "focus": inherited["focus"],
            },
            "existing_behavior_targets": targets,
            "unresolved_acceptance_gap": row["row_specific_open_question"],
            "coverage_limit": "These exact source references support review of existing synthetic behavior only. They do not combine original source bytes, pre/post-correction assertion versions, lineage, and the independent oracle into a completed acceptance result.",
            "owner_choice_state": "INHERITED_UNCHANGED",
        },
        "exclusion_note": "P0-INJECTION-003 is not included: its inherited open gap states that the existing preview test does not assert near-match recipient visibility.",
    }
    return dump(overlay)


def build_candidate(root: Path, overlay_raw: bytes) -> bytes:
    parent_raw, parent = load(root, V18_CANDIDATE)
    packet_raw = (root / V18_PACKET).read_bytes()
    candidate = copy.deepcopy(parent)
    candidate["candidate_id"] = CANDIDATE_ID
    candidate["created_at"] = "2026-11-06"
    candidate["supersedes_candidate_id"] = parent["candidate_id"]
    candidate["parent_candidate"] = {
        "candidate_id": parent["candidate_id"],
        "path": V18_CANDIDATE,
        "sha256": sha(parent_raw),
    }
    candidate["parent_packet"] = {"path": V18_PACKET, "sha256": sha(packet_raw)}
    candidate["current_owner_action"] = {
        "action_id": "ADOPT-P0-V1.9",
        "state": "OPEN_OWNER_ACTION",
        "required_before": "Register or run any mapped P0 case.",
        "exact_digest_location": PACKET,
    }
    candidate["source_verified_test_mapping_increment"] = {
        "path": OVERLAY,
        "sha256": sha(overlay_raw),
        "source_snapshot_commit": BASE_COMMIT,
        "selected_rows": 1,
        "existing_test_targets": 4,
        "status": "draft_not_adopted",
        "approved_anchor_ids_only": ["R-015"],
    }
    candidate["adoption_boundary"] = (
        "Draft successor to v1.8. It adds four exact source references for existing synthetic history/lineage tests on P0-SOURCE-010 using only approved anchor R-015. "
        "The prior v1.8 overlay, adopted index, frozen manifest, oracle drafts, row mappings, and owner choices remain unchanged. "
        "The references do not close the row's joined byte/assertion-history acceptance gap. No mapped test is registered or run; all 50 cases remain NOT_TESTED."
    )
    candidate["artifacts"] = list(parent.get("artifacts", [])) + [
        {"path": V18_CANDIDATE, "sha256": sha(parent_raw), "role": "Exact v1.8 predecessor candidate; preserved unchanged."},
        {"path": V18_PACKET, "sha256": sha(packet_raw), "role": "Exact v1.8 predecessor packet; preserved unchanged."},
        {"path": OVERLAY, "sha256": sha(overlay_raw), "role": "One-row approved-anchor-only source mapping increment; not execution evidence."},
    ]
    return dump(candidate)


def build_packet(root: Path, overlay_raw: bytes, candidate_raw: bytes) -> bytes:
    parent_raw = (root / V18_CANDIDATE).read_bytes()
    parent_packet = (root / V18_PACKET).read_bytes()
    overlay = json.loads(overlay_raw.decode("utf-8"))
    candidate = json.loads(candidate_raw.decode("utf-8"))
    lines = [
        "# P0 owner-review packet: candidate v1.9",
        "",
        f"- Candidate: `{CANDIDATE_ID}`",
        f"- Candidate SHA-256: `{sha(candidate_raw)}`",
        f"- Exact predecessor: `{candidate['supersedes_candidate_id']}`, SHA-256 `{sha(parent_raw)}`",
        f"- Predecessor packet SHA-256: `{sha(parent_packet)}`",
        f"- Source-target overlay: `{OVERLAY}`, SHA-256 `{sha(overlay_raw)}`",
        f"- Pinned source snapshot: `{BASE_COMMIT}` (static file/symbol/build-tag inspection only)",
        f"- Protected baseline: adopted index `{candidate['baseline']['requirement_index_sha256']}`; frozen manifest `{candidate['baseline']['manifest_sha256']}`; oracle draft `{candidate['current_review_artifacts']['oracle']['sha256']}`; owner choices `{candidate['owner_review_boundary']['owner_choices_sha256']}`.",
        "- Status: draft only; exact-digest adoption remains open.",
        "",
        "## One-row mapping increment",
        "",
        "This packet adds existing test-source references only for P0-SOURCE-010 (class P), using its inherited approved anchor R-015. It does not modify the v1.5 matrix, row oracle, v1.8 overlay, frozen manifest, or adopted v0.6 index.",
        "",
        "| Role | Package | Exact symbol | Source SHA-256 | Line | Build constraints | What it supports | Limit |",
        "| --- | --- | --- | --- | ---: | --- | --- | --- |",
    ]
    row = overlay["row"]
    for target in row["existing_behavior_targets"]:
        tags = ",".join(target["go_build_constraints"]) or "none"
        support = target["supports"].replace("|", "\\|")
        limit = target["limit"].replace("|", "\\|")
        lines.append(
            f"| {target['role']} | `{target['package']}` | `^{target['symbol']}$` | `{target['source_sha256']}` | {target['symbol_line']} | `{tags}` | {support} | {limit} |"
        )
    lines.extend([
        "",
        "### Remaining boundary",
        "",
        f"The row remains NOT_TESTED. Its existing gap is preserved: {row['unresolved_acceptance_gap']}",
        "",
        "P0-INJECTION-003 is deliberately excluded because its existing preview test is not evidence that a near-match recipient is visible. The four references here do not close P0-SOURCE-010's complete independent acceptance oracle.",
        "",
        f"Adopt exact candidate digest `{sha(candidate_raw)}` only if these source references and their limits are accurate. Adoption approves this packet's mapping/oracle contract only; it does not register or run tests, change any case state, qualify the product, or authorize provider operations.",
        "",
        "All 50 cases remain NOT_TESTED with null build hashes. No mapped suite was executed, no provider call occurred, and dispatch remains disabled. Existing owner choices and separate model-oracle adoption remain open exactly as inherited.",
        "",
        "Verify with `python scripts/verify_p0_owner_review_v19.py` and `python -m unittest scripts.test_p0_owner_review_v19`. These packet-only checks do not execute mapped P0 cases.",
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
        print("No mapped P0 tests were executed.")
        return 0
    except (OSError, UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        print(f"FAIL: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
