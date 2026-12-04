from __future__ import annotations

import copy
import hashlib
import json
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
P0 = "docs/evidence/p0"
V13_CANDIDATE_PATH = f"{P0}/2026-11-05-owner-review-candidate-v1.3.json"
V13_PACKET_PATH = f"{P0}/2026-11-05-owner-review-packet-v1.3.md"
V13_MATRIX_PATH = f"{P0}/2026-11-05-p0-row-oracle-test-matrix-v1.3.json"
V13_CANDIDATE_SHA256 = "3682b3636aa371ac1047b9aa480c9a39d790b0e782bfb338bddf024370530411"
V13_PACKET_SHA256 = "b8978c35c71051bfaaee254422d6f673140577afbb4c36157a66f9999c2577a5"
V13_MATRIX_SHA256 = "0f8610e54ff0f3adb8abe560d427cd5e763ef14295d28198a4c4a7c31429cf58"
V12_ORACLE_PATH = f"{P0}/2026-11-04-p0-synthetic-oracle-test-drafts-v1.2.md"
V11_TEST_MAP_PATH = f"{P0}/2026-11-04-test-mapping-draft-v1.1.md"
V14_ORACLE_PATH = f"{P0}/2026-11-05-p0-synthetic-oracle-test-drafts-v1.3.md"
V12_TEST_MAP_PATH = f"{P0}/2026-11-05-test-mapping-draft-v1.2.md"
CORRECTION_NOTE_PATH = f"{P0}/2026-11-05-p0-approval-007-target-correction-v1.0.md"
V14_MATRIX_PATH = f"{P0}/2026-11-05-p0-row-oracle-test-matrix-v1.4.json"
V14_CANDIDATE_PATH = f"{P0}/2026-11-05-owner-review-candidate-v1.4.json"
V14_PACKET_PATH = f"{P0}/2026-11-05-owner-review-packet-v1.4.md"

MANIFEST_PATH = "fixtures/p0-manifest.json"
INDEX_PATH = f"{P0}/bhg-requirement-index-v0.6-2026-10-19.md"
OWNER_CHOICES_PATH = f"{P0}/2026-11-03-owner-decisions-and-open-choices-v0.9.md"
FROZEN_MANIFEST_SHA256 = "adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d"
ADOPTED_INDEX_SHA256 = "9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788"
OWNER_CHOICES_SHA256 = "9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce"
OLD_PACKAGE = "./internal/execution"
CORRECT_PACKAGE = "./internal/experience/api"
APPROVAL_007_ORACLE_FOCUS = "Reject duplicate keys (including escape-equivalent duplicates), invalid UTF-8, and trailing JSON at the exact approval API boundary before approval or consumption; compare trusted-state snapshots."
APPROVAL_007_TEST_MAP_FOCUS = "Reject duplicate-key, invalid-UTF-8, trailing-value, and malformed authority envelopes at the exact approval API boundary before approval consumption."

CORRECTION = {
    "case_id": "P0-APPROVAL-007",
    "previous_oracle_package": OLD_PACKAGE,
    "previous_test_map_package": OLD_PACKAGE,
    "corrected_oracle_package": CORRECT_PACKAGE,
    "corrected_test_map_package": CORRECT_PACKAGE,
    "rationale": "The proposed case sends malformed authority JSON through the exact approval endpoint and compares trusted persisted state; the endpoint boundary is in internal/experience/api. The generic strictjson tests remain adjacent component evidence only.",
    "status": "PROPOSED_UNADOPTED_ENGINEERING_CORRECTION",
}


def sha256(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def read(root: Path, relative: str) -> bytes:
    return (root / relative).read_bytes()


def encode_json(value: object) -> bytes:
    return (json.dumps(value, ensure_ascii=False, indent=2) + "\n").encode("utf-8")


def correction_note() -> bytes:
    text = f"""# P0-APPROVAL-007 target correction (v1.0 draft)

- Candidate: `bhg.p0-owner-review.v1.4`
- Case: `P0-APPROVAL-007` / `TD-APPROVAL-007`
- Status: proposed engineering correction; owner adoption remains open.

## Correction

The v1.2 oracle's prose described `./internal/experience/api`, while its row-local target and test-map v1.1 specified `./internal/execution`. Candidate v1.4 aligns the oracle and proposed test-map target to `{CORRECT_PACKAGE}`. The draft sends duplicate-key, escape-equivalent duplicate-key, invalid-UTF-8, and trailing-value authority JSON to the exact approval endpoint and compares trusted persisted state. That endpoint boundary belongs to the API package; generic decoder tests in `internal/strictjson` are adjacent component evidence only.

This changes only the proposed package target and makes its already-described exact API-boundary focus explicit. The case meaning, synthetic subcases, expected rejection-before-consumption behavior, approved anchors DC-01 and R-010, and open owner-review boundary are unchanged. It does not implement or register `TestP0Approval007`.

## Protected inputs and execution boundary

- Frozen manifest: `{FROZEN_MANIFEST_SHA256}`; 50 rows remain `NOT_TESTED` with null build hashes.
- Adopted v0.6 requirement index: `{ADOPTED_INDEX_SHA256}`; unchanged.
- Owner choices v0.9: `{OWNER_CHOICES_SHA256}`; unchanged.
- The prior v1.3 candidate, packet, and matrix remain byte-for-byte preserved and digest-bound as predecessor artifacts.
- No mapped P0 suite was run, no acceptance case was registered or marked tested, and no provider call was made.
- The full P0 packet and model-oracle adoption remain owner actions.
"""
    return text.encode("utf-8")


def correct_oracle(source: bytes) -> bytes:
    text = source.decode("utf-8")
    text = text.replace(
        "# P0 synthetic oracle and test-target drafts (owner-review v1.2)",
        "# P0 synthetic oracle and test-target drafts (owner-review v1.3)",
        1,
    )
    text = text.replace("Date: 2026-11-04", "Date: 2026-11-05", 1)
    text = text.replace(
        "Candidate: bhg.p0-owner-review.v1.2; not adopted",
        "Candidate: bhg.p0-owner-review.v1.4; not adopted",
        1,
    )
    marker = "### P0-APPROVAL-007 | TD-APPROVAL-007"
    start = text.index(marker)
    next_heading = text.find("\n### ", start + len(marker))
    if next_heading < 0:
        raise ValueError("P0-APPROVAL-007 oracle section has no next heading")
    block = text[start:next_heading]
    block = block.replace("- Package: `./internal/execution`", f"- Package: `{CORRECT_PACKAGE}`", 1)
    block = block.replace(
        "- Draft focus: Reject duplicate keys (including escape-equivalent duplicates), invalid UTF-8, and trailing JSON before approval or consumption; compare trusted-state snapshots.",
        f"- Draft focus: {APPROVAL_007_ORACLE_FOCUS}",
        1,
    )
    old_note = next((line for line in block.splitlines() if line.startswith("- Mapping reconciliation required:")), None)
    if old_note is None or "internal/execution" not in old_note or "internal/experience/api" not in old_note:
        raise ValueError("P0-APPROVAL-007 legacy mapping note changed from expected v1.2 text")
    new_note = (
        "- Mapping reconciliation: v1.2 oracle prose, the row-local target, and test-map v1.1 conflicted. Candidate v1.4 "
        f"aligns both proposed targets to `{CORRECT_PACKAGE}` because this synthetic test exercises the exact approval "
        "JSON boundary and compares persisted state. Strict-envelope rejection remains the frozen case meaning; "
        "expired/revoked-consent behavior remains outside this row unless another adopted case covers it. This target "
        "is proposed and unadopted."
    )
    block = block.replace(old_note, new_note, 1)
    text = text[:start] + block + text[next_heading:]
    intro = (
        "\n> This v1.3 oracle draft is bound to owner-review candidate v1.4. It aligns the APPROVAL-007 row-local target with the exact API-boundary test-map proposal; expected behavior and approved anchors remain unchanged. All P0 cases remain NOT_TESTED.\n"
    )
    first_heading_end = text.find("\n", text.find("# P0 synthetic oracle test drafts"))
    text = text[:first_heading_end + 1] + intro + text[first_heading_end + 1:]
    return text.encode("utf-8")


def correct_test_map(source: bytes) -> bytes:
    text = source.decode("utf-8")
    text = text.replace("# P0 acceptance test mapping draft (v1.1)", "# P0 acceptance test mapping draft (v1.2)", 1)
    text = text.replace("Date: 2026-11-04", "Date: 2026-11-05", 1)
    text = text.replace("Candidate packet: v1.2", "Candidate packet: v1.4", 1)
    text = text.replace(
        "This revision carries forward one unique proposed package and Go test target per current P0 case; candidate v1.2 checks every row-local oracle target against this table and verifies package directories without registering or running mapped functions.",
        "This v1.2 map is bound by candidate v1.4 and carries one proposed package and Go test target per current P0 case. The v1.4 verifier checks each row-local oracle target against this table without registering or running mapped functions.",
        1,
    )
    old_row = "| P0-APPROVAL-007 | `./internal/execution` | `TestP0Approval007` | Reject duplicate-key, invalid-UTF-8, trailing-value, and malformed authority envelopes before approval consumption. |"
    new_row = f"| P0-APPROVAL-007 | `{CORRECT_PACKAGE}` | `TestP0Approval007` | {APPROVAL_007_TEST_MAP_FOCUS} |"
    if text.count(old_row) != 1:
        raise ValueError("test-map v1.1 APPROVAL-007 row differs from expected source")
    text = text.replace(old_row, new_row, 1)
    text = text.replace(
        "- APPROVAL-007 is strict envelope/duplicate-key parsing, not consent expiry.",
        "- APPROVAL-007 is strict envelope/duplicate-key parsing at the exact API boundary, not consent expiry. Its proposed package is `./internal/experience/api`; the generic decoder test is component evidence only.",
        1,
    )
    return text.encode("utf-8")


def build_outputs(root: Path = ROOT) -> dict[str, bytes]:
    manifest = read(root, MANIFEST_PATH)
    requirement_index = read(root, INDEX_PATH)
    owner_choices = read(root, OWNER_CHOICES_PATH)
    if sha256(manifest) != FROZEN_MANIFEST_SHA256:
        raise ValueError("frozen manifest bytes differ from the pinned digest")
    if sha256(requirement_index) != ADOPTED_INDEX_SHA256:
        raise ValueError("adopted v0.6 index bytes differ from the pinned digest")
    if sha256(owner_choices) != OWNER_CHOICES_SHA256:
        raise ValueError("owner-choice bytes differ from the pinned digest")

    parent_candidate_raw = read(root, V13_CANDIDATE_PATH)
    parent_packet_raw = read(root, V13_PACKET_PATH)
    parent_matrix_raw = read(root, V13_MATRIX_PATH)
    parent = json.loads(parent_candidate_raw.decode("utf-8"))
    parent_matrix = json.loads(parent_matrix_raw.decode("utf-8"))
    if parent.get("candidate_id") != "bhg.p0-owner-review.v1.3":
        raise ValueError("the exact v1.3 candidate is not present")
    if sha256(parent_candidate_raw) != V13_CANDIDATE_SHA256:
        raise ValueError("the exact v1.3 candidate bytes differ from the pinned predecessor")
    if sha256(parent_packet_raw) != V13_PACKET_SHA256:
        raise ValueError("the exact v1.3 packet bytes differ from the pinned predecessor")
    if sha256(parent_matrix_raw) != V13_MATRIX_SHA256:
        raise ValueError("the exact v1.3 matrix bytes differ from the pinned predecessor")
    if parent.get("row_oracle_test_matrix", {}).get("sha256") != sha256(parent_matrix_raw):
        raise ValueError("v1.3 candidate does not bind the exact v1.3 matrix")

    oracle_raw = correct_oracle(read(root, V12_ORACLE_PATH))
    test_map_raw = correct_test_map(read(root, V11_TEST_MAP_PATH))
    correction_raw = correction_note()
    oracle_path = root / V14_ORACLE_PATH
    test_map_path = root / V12_TEST_MAP_PATH
    correction_path = root / CORRECTION_NOTE_PATH

    matrix = copy.deepcopy(parent_matrix)
    matrix["matrix_id"] = "bhg.p0-row-oracle-test-matrix.v1.4"
    matrix["parent_candidate"] = {
        "candidate_id": parent["candidate_id"],
        "path": V13_CANDIDATE_PATH,
        "sha256": sha256(parent_candidate_raw),
    }
    matrix["previous_matrix"] = {"path": V13_MATRIX_PATH, "sha256": sha256(parent_matrix_raw)}
    matrix["reference_audit_scope"] = "Historical inherited v1.2 reference audit; the v1.4 package correction is separately checked against the bound source artifacts and is not claimed audited by that prior report."
    matrix.pop("source_text_discrepancies", None)
    matrix["source_text_corrections"] = [CORRECTION]
    sources = dict(parent_matrix["source_artifacts"])
    sources.pop(V12_ORACLE_PATH, None)
    sources.pop(V11_TEST_MAP_PATH, None)
    sources[V14_ORACLE_PATH] = sha256(oracle_raw)
    sources[V12_TEST_MAP_PATH] = sha256(test_map_raw)
    sources[CORRECTION_NOTE_PATH] = sha256(correction_raw)
    sources[V13_CANDIDATE_PATH] = sha256(parent_candidate_raw)
    sources[V13_PACKET_PATH] = sha256(parent_packet_raw)
    matrix["source_artifacts"] = dict(sorted(sources.items()))
    approval_row = next(row for row in matrix["rows"] if row["case_id"] == "P0-APPROVAL-007")
    approval_row["proposed_test_target"]["package"] = CORRECT_PACKAGE
    approval_row["proposed_test_target"]["focus"] = APPROVAL_007_TEST_MAP_FOCUS
    approval_row["oracle_target_focus"] = APPROVAL_007_ORACLE_FOCUS
    matrix_raw = encode_json(matrix)

    candidate = copy.deepcopy(parent)
    candidate["candidate_id"] = "bhg.p0-owner-review.v1.4"
    candidate["created_at"] = "2026-11-05"
    candidate["supersedes_candidate_id"] = parent["candidate_id"]
    candidate["parent_candidate"] = {
        "candidate_id": parent["candidate_id"],
        "path": V13_CANDIDATE_PATH,
        "sha256": sha256(parent_candidate_raw),
    }
    candidate["parent_packet"] = {"path": V13_PACKET_PATH, "sha256": sha256(parent_packet_raw)}
    candidate["reference_audit_scope"] = matrix["reference_audit_scope"]
    candidate["current_review_artifacts"] = {
        "oracle": {"path": V14_ORACLE_PATH, "sha256": sha256(oracle_raw)},
        "test_map": {"path": V12_TEST_MAP_PATH, "sha256": sha256(test_map_raw)},
        "correction_note": {"path": CORRECTION_NOTE_PATH, "sha256": sha256(correction_raw)},
        "matrix": {"path": V14_MATRIX_PATH, "sha256": sha256(matrix_raw)},
    }
    candidate["row_oracle_test_matrix"] = {
        "path": V14_MATRIX_PATH,
        "sha256": sha256(matrix_raw),
        "row_count": 50,
        "status": "draft_not_adopted",
    }
    candidate.pop("source_text_discrepancies", None)
    candidate["source_text_corrections"] = [CORRECTION]
    candidate["adoption_boundary"] = (
        "Candidate v1.4 is a draft-only successor to the exact v1.3 candidate. It aligns the P0-APPROVAL-007 row-local oracle and test-map target to ./internal/experience/api because the proposed behavior exercises the exact approval API envelope boundary and persisted state. This is an engineering mapping proposal, not owner adoption. It preserves the v1.3 predecessor and all prior audit artifacts, adopted v0.6 index bytes, frozen manifest bytes, all owner-choice bytes, the inherited preflight snapshot, all 50 NOT_TESTED states, and every other row mapping/oracle. It does not register or run the mapped suite, qualify behavior, or authorize provider calls. Owner review and fresh preflight remain open."
    )

    artifacts = [copy.deepcopy(entry) for entry in parent["artifacts"]]
    historical_roles = {
        V12_ORACLE_PATH: "Exact predecessor oracle draft v1.2; preserved unchanged as history.",
        V11_TEST_MAP_PATH: "Exact predecessor test map v1.1; preserved unchanged as history.",
        V13_MATRIX_PATH: "Exact predecessor v1.3 matrix; its former text discrepancy remains visible in predecessor history.",
    }
    for item in artifacts:
        if item["path"] in historical_roles:
            item["role"] = historical_roles[item["path"]]
    artifacts.extend(
        [
            {"path": V13_CANDIDATE_PATH, "sha256": sha256(parent_candidate_raw), "role": "Exact predecessor v1.3 candidate; its open discrepancy and owner boundary are preserved."},
            {"path": V13_PACKET_PATH, "sha256": sha256(parent_packet_raw), "role": "Exact predecessor v1.3 packet; preserved unchanged."},
            {"path": V14_ORACLE_PATH, "sha256": sha256(oracle_raw), "role": "50-row synthetic oracle successor; APPROVAL-007 package aligned to the exact API-boundary test proposal."},
            {"path": V12_TEST_MAP_PATH, "sha256": sha256(test_map_raw), "role": "50-row proposed test-map successor; only APPROVAL-007 package/focus corrected."},
            {"path": CORRECTION_NOTE_PATH, "sha256": sha256(correction_raw), "role": "Concise explanation of the proposed package-target correction and preserved boundaries."},
            {"path": V14_MATRIX_PATH, "sha256": sha256(matrix_raw), "role": "Digest-bound 50-row successor matrix; draft only, not adopted or executed."},
        ]
    )
    candidate["artifacts"] = artifacts
    candidate_raw = encode_json(candidate)

    packet = f"""# P0 owner-review packet: candidate v1.4

- Candidate: `bhg.p0-owner-review.v1.4`
- Candidate SHA-256: `{sha256(candidate_raw)}`
- Supersedes: `bhg.p0-owner-review.v1.3`, exact SHA-256 `{sha256(parent_candidate_raw)}`
- Predecessor packet: `{V13_PACKET_PATH}`, SHA-256 `{sha256(parent_packet_raw)}`
- Current row matrix: `{V14_MATRIX_PATH}`, SHA-256 `{sha256(matrix_raw)}`
- Status: draft only; owner adoption remains open.
- Protected baseline: adopted v0.6 index `{ADOPTED_INDEX_SHA256}`; frozen 50-row manifest `{FROZEN_MANIFEST_SHA256}`.

Candidate v1.4 corrects one engineering mapping discrepancy. The v1.2 oracle prose described an API-package target, while its row-local target and test-map v1.1 used `./internal/execution`. The exact proposed behavior sends malformed authority JSON to the approval API boundary and compares persisted state, so v1.4 aligns both the oracle and test-map proposal to `./internal/experience/api`. The correction is recorded in `{CORRECTION_NOTE_PATH}` (SHA-256 `{sha256(correction_raw)}`). It does not change row meaning, expected rejection behavior, approved anchors, owner choices, or case status.

## Bound correction artifacts

| Artifact | SHA-256 | Review role |
| --- | --- | --- |
| `{V14_ORACLE_PATH}` | `{sha256(oracle_raw)}` | 50 synthetic oracle drafts; APPROVAL-007 target aligned to the exact API boundary. |
| `{V12_TEST_MAP_PATH}` | `{sha256(test_map_raw)}` | Proposed test map; only APPROVAL-007 package/focus corrected. |
| `{CORRECTION_NOTE_PATH}` | `{sha256(correction_raw)}` | Rationale and protected boundaries. |
| `{V14_MATRIX_PATH}` | `{sha256(matrix_raw)}` | Digest-bound 50-row manifest/oracle/test-map matrix, draft only. |

The existing v1.2 engineering reference audit remains preserved as historical evidence. It does not claim to audit the v1.4 correction; the v1.4 verifier directly checks the corrected oracle, test-map, matrix, source digests, and protected baseline.

## Owner actions still open

- Review and adopt or return the exact P0 row mappings, independent expected results, and proposed test targets in candidate v1.4.
- Review the corrected APPROVAL-007 API-package test target; the proposed `TestP0Approval007` remains unimplemented, unregistered, and unrun.
- Close the five active-spec G gaps and review the 12 P proof boundaries before mapped acceptance.
- Review/adopt the model-oracle corpus separately; it remains NOT_REVIEWED.
- After exact-digest adoption, refresh preflight before running mapped acceptance.

## Protected status

The adopted v0.6 index, frozen manifest, existing owner-choice document, all open owner choices, and inherited preflight snapshot are unchanged. All 50 manifest rows remain `NOT_TESTED` with null build hashes. The mapped P0 suite was not run; no test was registered; no provider call was made. This packet is not adopted and does not qualify any product behavior.

Validate this packet with `python scripts/verify_p0_owner_review_v14.py`; run only its dedicated verifier tests with `python -m unittest scripts.test_p0_owner_review_v14`. These commands do not run the mapped P0 suite.
""".encode("utf-8")

    outputs = {
        V14_ORACLE_PATH: oracle_raw,
        V12_TEST_MAP_PATH: test_map_raw,
        CORRECTION_NOTE_PATH: correction_raw,
        V14_MATRIX_PATH: matrix_raw,
        V14_CANDIDATE_PATH: candidate_raw,
        V14_PACKET_PATH: packet,
    }
    for path in outputs:
        if (root / path).exists():
            raise FileExistsError(f"refusing to overwrite existing artifact: {path}")
    return outputs


def main() -> int:
    outputs = build_outputs()
    for relative, content in outputs.items():
        destination = ROOT / relative
        destination.parent.mkdir(parents=True, exist_ok=True)
        destination.write_bytes(content)
        print(f"{relative}  {sha256(content)}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
