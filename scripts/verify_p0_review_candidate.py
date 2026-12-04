#!/usr/bin/env python3
"""Verify integrity and non-execution boundaries for the P0 owner-review draft."""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from pathlib import Path, PurePosixPath
from typing import Any

from scripts.p0_snapshot_reader import SnapshotMissingError, read_snapshot_bytes


ROOT = Path(__file__).resolve().parents[1]
DEFAULT_CANDIDATE = "docs/evidence/p0/2026-11-03-owner-review-candidate-v1.0.json"
DEFAULT_PACKET = "docs/evidence/p0/2026-11-03-owner-review-packet-v1.0.md"
DEFAULT_V1_1_CANDIDATE = "docs/evidence/p0/2026-11-04-owner-review-candidate-v1.1.json"
DEFAULT_V1_1_PACKET = "docs/evidence/p0/2026-11-04-owner-review-packet-v1.1.md"
DEFAULT_V1_2_CANDIDATE = "docs/evidence/p0/2026-11-04-owner-review-candidate-v1.2.json"
DEFAULT_V1_2_PACKET = "docs/evidence/p0/2026-11-04-owner-review-packet-v1.2.md"
DEFAULT_V1_3_CANDIDATE = "docs/evidence/p0/2026-11-05-owner-review-candidate-v1.3.json"
DEFAULT_V1_3_PACKET = "docs/evidence/p0/2026-11-05-owner-review-packet-v1.3.md"
V1_2_REFERENCE_AUDIT = "docs/evidence/p0/2026-11-04-p0-engineering-reference-audit-v1.2.json"
V1_2_SOURCE_SNAPSHOT_COMMIT = "4190f5ad54554caadeab43f4ec980363930b1e91"
# This validator covers candidate versions through v1.3. The active v1.4
# owner-review artifact has a dedicated verifier that also binds the Workbench.
CURRENT_CANDIDATE = DEFAULT_V1_3_CANDIDATE
CURRENT_PACKET = DEFAULT_V1_3_PACKET
MAX_FILE_BYTES = 5 * 1024 * 1024
SHA256_RE = re.compile(r"^[0-9a-f]{64}$")
REQUIREMENT_ID_RE = re.compile(r"\bR-\d{3}[a-z]?\b")
DECISION_ID_RE = re.compile(r"\bDC-\d{2}\b")
BACKTICK = chr(96)
FROZEN_MANIFEST_SHA256 = "adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d"
ADOPTED_REQUIREMENT_INDEX_SHA256 = "9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788"
OWNER_CHOICES_PATH = "docs/evidence/p0/2026-11-03-owner-decisions-and-open-choices-v0.9.md"
OWNER_CHOICES_SHA256 = "9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce"
MODEL_ORACLE_CORPUS_PATH = "internal/modelqual/testdata/cases.json"
MODEL_ORACLE_CORPUS_SHA256 = "7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6"
MODEL_ORACLE_PACKET_PATH = "docs/evidence/model-evaluation/V3-ORACLE-REVIEW-PACKET.md"
MODEL_ORACLE_PACKET_SHA256 = "bcaed89d801bd7c97e32239e04f7a8f3b243524ab4593299cdffefd7485c8624"
ACTIVE_P0_SPEC_PATHS = {
    "FND": ".kiro/specs/p0-foundation/requirements.md",
    "LW": ".kiro/specs/p0-local-workbench/requirements.md",
    "MD": ".kiro/specs/p0-model-and-device-permissions/requirements.md",
    "PP": ".kiro/specs/p0-paypal-execution/requirements.md",
}
COMPONENT_FILE_REFERENCE_RE = re.compile(
    r"(?<![A-Za-z0-9_.-])((?:\.kiro|docs|internal|apps|cmd|scripts|fixtures)/"
    r"[A-Za-z0-9_./-]+\.(?:go|md|tsx|ts|py|json|css))"
)
TEST_SYMBOL_RE = re.compile(r"\b(Test[A-Za-z0-9_]+)\b")


class CandidateError(ValueError):
    """Raised when a repository-relative candidate artifact is unsafe or invalid."""


def _object_without_duplicate_keys(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    value: dict[str, Any] = {}
    for key, item in pairs:
        if key in value:
            raise CandidateError(f"duplicate JSON object key: {key}")
        value[key] = item
    return value


def _reject_json_constant(value: str) -> None:
    raise CandidateError(f"unsupported JSON constant: {value}")


def _safe_path(root: Path, relative_path: Any) -> Path:
    if not isinstance(relative_path, str) or not relative_path or "\\" in relative_path:
        raise CandidateError("artifact path must be a non-empty repository-relative POSIX path")
    pure_path = PurePosixPath(relative_path)
    if pure_path.is_absolute() or any(part in {"", ".", ".."} for part in pure_path.parts):
        raise CandidateError(f"artifact path is not a safe relative path: {relative_path}")
    if (
        not relative_path.startswith("docs/evidence/p0/")
        and relative_path != "fixtures/p0-manifest.json"
        and relative_path not in {MODEL_ORACLE_CORPUS_PATH, MODEL_ORACLE_PACKET_PATH}
    ):
        raise CandidateError(f"artifact path is outside the P0 review allowlist: {relative_path}")

    root = root.resolve()
    try:
        resolved = root.joinpath(*pure_path.parts).resolve(strict=True)
    except OSError as error:
        raise CandidateError(f"artifact is missing or unreadable: {relative_path}") from error
    if not resolved.is_relative_to(root):
        raise CandidateError(f"artifact path escapes the repository: {relative_path}")
    return resolved


def _read_bytes(root: Path, relative_path: Any) -> bytes:
    path = _safe_path(root, relative_path)
    try:
        data = path.read_bytes()
    except OSError as error:
        raise CandidateError(f"artifact is unreadable: {relative_path}") from error
    if len(data) > MAX_FILE_BYTES:
        raise CandidateError(f"artifact exceeds {MAX_FILE_BYTES} bytes: {relative_path}")
    return data


def _decode_json(raw: bytes, label: str) -> dict[str, Any]:
    try:
        value = json.loads(
            raw.decode("utf-8"),
            object_pairs_hook=_object_without_duplicate_keys,
            parse_constant=_reject_json_constant,
        )
    except (UnicodeDecodeError, json.JSONDecodeError, CandidateError) as error:
        raise CandidateError(f"{label} is not strict UTF-8 JSON: {error}") from error
    if not isinstance(value, dict):
        raise CandidateError(f"{label} must contain a JSON object")
    return value


def _digest(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def _historical_v1_2_active_spec_digests(root: Path) -> dict[str, str]:
    """Read v1.2's cited spec inputs from the Git tree that produced its packet."""
    digests: dict[str, str] = {}
    for relative_path in ACTIVE_P0_SPEC_PATHS.values():
        revision_path = f"{V1_2_SOURCE_SNAPSHOT_COMMIT}:{relative_path}"
        try:
            raw = read_snapshot_bytes(V1_2_SOURCE_SNAPSHOT_COMMIT, relative_path)
        except SnapshotMissingError as error:
            raise RuntimeError(
                f"historical v1.2 source input is unavailable at {revision_path}: {error}"
            ) from error
        digests[relative_path] = _digest(raw)
    return dict(sorted(digests.items()))


def _is_sha256(value: Any) -> bool:
    return isinstance(value, str) and SHA256_RE.fullmatch(value) is not None


def _check_workbench_candidate_status(
    workbench_bytes: bytes,
    candidate_id: Any,
    candidate_digest: str,
    packet_path: str,
    problems: list[str],
) -> None:
    """Keep the owner-facing roadmap card aligned with the current P0 packet."""
    try:
        source = workbench_bytes.decode("utf-8")
    except UnicodeDecodeError:
        problems.append("workbench review status: source is not UTF-8")
        return

    if not isinstance(candidate_id, str):
        problems.append("workbench review status: candidate ID is missing")
        return
    version_match = re.search(r"\.v([0-9]+(?:\.[0-9]+)*)$", candidate_id)
    if version_match is None:
        problems.append("workbench review status: candidate ID has no version")
        return
    version = version_match.group(1)
    expected_title = f'P0 acceptance packet · candidate v{version}'
    required = {
        "review artifact": f'artifact: "{packet_path}"',
        "review digest": f'digest: "{candidate_digest}"',
        "owner review state": 'state: "OWNER REVIEW OPEN · NOT ADOPTED"',
        "queue title": f'title: "{expected_title}"',
    }
    for label, phrase in required.items():
        if phrase not in source:
            problems.append(f"workbench review status: {label} is stale or missing")

    if source.count(candidate_digest) < 2:
        problems.append("workbench review status: queue does not repeat the exact candidate digest")
    bullet = chr(0x00B7)
    queue_title_pattern = (
        r'title: "P0 acceptance packet '
        + re.escape(bullet)
        + r' candidate v([0-9]+(?:\.[0-9]+)*)"'
    )
    queue_versions = re.findall(queue_title_pattern, source)
    if queue_versions != [version]:
        problems.append("workbench review status: queue title does not uniquely match the current candidate")

    track_match = re.search(
        r'(?ms)\{\s*id: "p0-acceptance",(?P<body>.*?)^\s*\},',
        source,
    )
    if track_match is None:
        problems.append("workbench review status: P0 roadmap track is missing")
    else:
        track = track_match.group("body")
        if 'status: "owner_action"' not in track or f"candidate v{version}" not in track:
            problems.append("workbench review status: P0 roadmap track does not surface the current owner action")


def _eligible_anchor_ids(requirement_index_bytes: bytes) -> set[str]:
    """Return index IDs with an approved or inherited-accepted status.

    This is a status check only. It cannot determine whether the cited clause is
    relevant to a particular P0 case or whether a scope-only citation is enough.
    """
    try:
        index_text = requirement_index_bytes.decode("utf-8")
    except UnicodeDecodeError as error:
        raise CandidateError("pinned requirement index is not UTF-8") from error

    headings = list(re.finditer(r"(?m)^### (?:R-\d{3}[a-z]?|DC-\d{2})\b[^\r\n]*$", index_text))
    eligible: set[str] = set()
    for index, heading in enumerate(headings):
        section_end = headings[index + 1].start() if index + 1 < len(headings) else len(index_text)
        section = index_text[heading.start() : section_end]
        requirement_match = re.match(r"### (R-\d{3}[a-z]?)\b", heading.group(0))
        if requirement_match:
            status_match = re.search(r"(?m)^- \*\*Status:\*\* ([^\r\n]+)$", section)
            p0_match = re.search(r"\*\*P0:\*\*\s*([^.;\r\n]+)", section)
            if status_match:
                status = status_match.group(1).strip().casefold()
                p0_scope = p0_match.group(1).strip().casefold() if p0_match else ""
                if (
                    (status.startswith("approved") or status.startswith("inherited-accepted"))
                    and p0_scope.startswith("yes")
                ):
                    eligible.add(requirement_match.group(1))
            continue

        decision_match = DECISION_ID_RE.search(heading.group(0))
        if decision_match and "deferred" not in heading.group(0).casefold():
            eligible.add(decision_match.group(0))
    return eligible


def _check_hash(
    root: Path,
    relative_path: Any,
    expected_hash: Any,
    label: str,
    problems: list[str],
) -> bytes | None:
    if not _is_sha256(expected_hash):
        problems.append(f"{label}: expected SHA-256 is missing or malformed")
        return None
    try:
        raw = _read_bytes(root, relative_path)
    except CandidateError as error:
        problems.append(f"{label}: {error}")
        return None
    if _digest(raw) != expected_hash:
        problems.append(f"{label}: SHA-256 mismatch for {relative_path}")
    return raw


def _check_requirement_index_adoption(
    manifest: dict[str, Any],
    baseline: dict[str, Any],
    problems: list[str],
) -> None:
    """Require the candidate to bind the index adopted by the frozen manifest."""
    adoption = manifest.get("requirement_index_adoption")
    if not isinstance(adoption, dict):
        problems.append("manifest: adopted requirement-index record is missing")
        return
    if adoption.get("status") != "ADOPTED" or adoption.get("version") != "v0.6":
        problems.append("manifest: expected adopted requirement index v0.6")
    if baseline.get("requirement_index_path") != adoption.get("path"):
        problems.append("candidate: requirement-index path differs from frozen manifest adoption")
    if baseline.get("requirement_index_sha256") != adoption.get("sha256"):
        problems.append("candidate: requirement-index digest differs from frozen manifest adoption")


def _check_draft_coverage(
    artifacts: dict[str, bytes],
    manifest_case_ids: set[str],
    problems: list[str],
    requirement_index_bytes: bytes | None = None,
    *,
    audit_required: bool = False,
) -> None:
    """Check that the draft oracle and test-map inventories structurally cover the frozen rows."""
    def select_artifact(fragment: str, label: str, *, required: bool = True) -> str | None:
        matches = [path for path in artifacts if fragment in Path(path).name]
        if not matches:
            if required:
                problems.append(f"candidate: {label} artifact is missing")
            return None
        if len(matches) != 1:
            problems.append(f"candidate: multiple {label} artifacts make the review packet ambiguous")
            return None
        return matches[0]

    oracle_path = select_artifact("p0-synthetic-oracle-test-drafts", "synthetic oracle draft")
    mapping_path = select_artifact("test-mapping-draft", "test mapping draft")
    case_mapping_path = select_artifact("case-mapping-review", "row-level case mapping review")
    mcp_path = select_artifact("mcp-p0-semantic-drafts", "MCP semantic draft")
    audit_path = select_artifact(
        "active-p0-spec-mapping-audit",
        "active-spec mapping audit",
        required=audit_required,
    )
    if oracle_path is None or mapping_path is None or case_mapping_path is None or mcp_path is None:
        return

    try:
        oracle_text = artifacts[oracle_path].decode("utf-8")
    except UnicodeDecodeError:
        problems.append("oracle draft: artifact is not UTF-8")
        oracle_text = ""
    heading_matches = list(
        re.finditer(r"(?m)^### (P0-[A-Z]+-\d{3}) \| (TD-[A-Z]+-\d{3})\s*$", oracle_text)
    )
    oracle_ids = [match.group(1) for match in heading_matches]
    if (
        len(oracle_ids) != len(manifest_case_ids)
        or set(oracle_ids) != manifest_case_ids
        or len(set(oracle_ids)) != len(oracle_ids)
    ):
        problems.append("oracle draft: headings do not exactly cover the frozen manifest case IDs")
    oracle_targets = {match.group(1): match.group(2) for match in heading_matches}
    for index, match in enumerate(heading_matches):
        if audit_required:
            case_parts = re.fullmatch(r"P0-([A-Z]+)-(\d{3})", match.group(1))
            expected_oracle_id = (
                f"TD-{case_parts.group(1)}-{case_parts.group(2)}"
                if case_parts is not None
                else None
            )
            if match.group(2) != expected_oracle_id:
                problems.append(
                    f"oracle draft: {match.group(1)} oracle ID must be {expected_oracle_id}"
                )
        section_end = heading_matches[index + 1].start() if index + 1 < len(heading_matches) else len(oracle_text)
        section = oracle_text[match.end() : section_end]
        for label in ("**Approved anchor:**", "**Synthetic test draft:**", "**Independent oracle:**"):
            if label not in section:
                problems.append(f"oracle draft: {match.group(1)} is missing {label.strip('* :')}")
                continue
            field_value = section.split(label, 1)[1].splitlines()[0].strip()
            if not field_value:
                problems.append(f"oracle draft: {match.group(1)} has an empty {label.strip('* :')} field")

    privacy_heading = next(
        (index for index, match in enumerate(heading_matches) if match.group(1) == "P0-PRIVACY-001"),
        None,
    )
    if privacy_heading is not None:
        match = heading_matches[privacy_heading]
        section_end = (
            heading_matches[privacy_heading + 1].start()
            if privacy_heading + 1 < len(heading_matches)
            else len(oracle_text)
        )
        privacy_section = oracle_text[match.end() : section_end]
        for phrase in (
            "same Windows logon",
            "same package identity",
            "broker-launched authorized process",
            "effective file/pipe DACLs",
            "broker-held process identity",
            "no privileged loopback API",
            "component-only evidence",
            "no P0 pass is claimed",
        ):
            if phrase not in privacy_section:
                problems.append(f"oracle draft: P0-PRIVACY-001 is missing owner-selected isolation phrase: {phrase}")

    section_by_case: dict[str, str] = {}
    for index, match in enumerate(heading_matches):
        section_end = heading_matches[index + 1].start() if index + 1 < len(heading_matches) else len(oracle_text)
        section_by_case[match.group(1)] = oracle_text[match.end() : section_end]

    eligible_anchors: set[str] | None = None
    oracle_anchor_ids: dict[str, set[str]] = {}
    if requirement_index_bytes is not None:
        try:
            eligible_anchors = _eligible_anchor_ids(requirement_index_bytes)
        except CandidateError as error:
            problems.append(f"oracle draft: {error}")
        else:
            for case_id, section in section_by_case.items():
                anchor_lines = re.findall(r"(?m)^\*\*Approved anchor:\*\*(.*)$", section)
                if len(anchor_lines) != 1:
                    problems.append(
                        f"oracle draft: {case_id} must have exactly one Approved anchor field"
                    )
                    continue
                references = REQUIREMENT_ID_RE.findall(anchor_lines[0])
                references.extend(DECISION_ID_RE.findall(anchor_lines[0]))
                oracle_anchor_ids[case_id] = set(references)
                for reference in references:
                    if reference not in eligible_anchors:
                        problems.append(
                            f"oracle draft: {case_id} Approved anchor contains unapproved or unknown reference {reference}"
                        )

    freshness_contracts = {
        "P0-TEMPORAL-002": (
            ("two-axis valid-date/as-known-at query", "component evidence, not P0 acceptance"),
            ("not two-axis as-known reconstruction",),
        ),
        "P0-CONFLICT-002": (
            ("Project ID and agreement ID are distinct scope fields", "identity choice is settled"),
            ("Decide whether project identity is distinct", "Clarify whether project ID is equivalent"),
        ),
        "P0-RECOVERY-006": (
            ("two independent HTTP clients", "Engineering recommendation"),
            ("Owner acceptance should state whether", "Clarify whether HTTP clients"),
        ),
        "P0-PRIVACY-001": (
            ("component-only evidence", "no P0 pass is claimed"),
            (),
        ),
    }
    for case_id, (required_phrases, stale_phrases) in freshness_contracts.items():
        section = section_by_case.get(case_id)
        if section is None:
            continue
        for phrase in required_phrases:
            if phrase not in section:
                problems.append(f"oracle draft: {case_id} is missing current review statement: {phrase}")
        for phrase in stale_phrases:
            if phrase.casefold() in section.casefold():
                problems.append(f"oracle draft: {case_id} retains stale review statement: {phrase}")

    if "Candidate packet: v0.7" in oracle_text:
        conflict_review_contracts = {
            "P0-CONFLICT-004": ("exact set", "no authenticated actor proof", "no authority effect"),
            "P0-CONFLICT-005": (
                "must not mark truth, establish legal authority, or clear an operation gate",
                "Current component tests do not connect",
            ),
        }
        for case_id, phrases in conflict_review_contracts.items():
            section = section_by_case.get(case_id)
            if section is None:
                continue
            for phrase in phrases:
                if phrase not in section:
                    problems.append(f"oracle draft: {case_id} is missing current review statement: {phrase}")

    if (
        "Candidate packet: v0.8" in oracle_text
        or "Candidate packet: v0.9" in oracle_text
        or "Candidate: bhg.p0-owner-review.v1.0" in oracle_text
    ):
        conflict_review_contracts = {
            "P0-CONFLICT-004": (
                "canonical action/evidence digests",
                "credential fingerprint",
                "Windows WebAuthn identity and trusted display remain unqualified",
            ),
            "P0-CONFLICT-005": (
                "must not mark truth, establish legal authority, or clear an operation gate",
                "Current component tests do not connect",
            ),
        }
        for case_id, phrases in conflict_review_contracts.items():
            section = section_by_case.get(case_id)
            if section is None:
                continue
            for phrase in phrases:
                if phrase not in section:
                    problems.append(f"oracle draft: {case_id} is missing current review statement: {phrase}")

    try:
        mapping_text = artifacts[mapping_path].decode("utf-8")
    except UnicodeDecodeError:
        problems.append("test mapping draft: artifact is not UTF-8")
        mapping_text = ""
    case_rows = re.findall(
        r"(?m)^\|\s*(P0-[A-Z]+-\d{3})\s*\|\s*`([^`]+)`\s*\|\s*`(TestP0[A-Za-z0-9]+)`\s*\|",
        mapping_text,
    )
    mapped_ids = [row[0] for row in case_rows]
    mapped_names = [row[2] for row in case_rows]
    mapped_targets = {row[0]: (row[1], row[2]) for row in case_rows}
    if (
        len(case_rows) != len(manifest_case_ids)
        or set(mapped_ids) != manifest_case_ids
        or len(set(mapped_ids)) != len(mapped_ids)
    ):
        problems.append("test mapping draft: proposed rows do not exactly cover the frozen manifest case IDs")
    if len(set(mapped_names)) != len(mapped_names):
        problems.append("test mapping draft: proposed P0 test names are not unique")
    if audit_required:
        for case_id, _, test_name in case_rows:
            case_parts = re.fullmatch(r"P0-([A-Z]+)-(\d{3})", case_id)
            if case_parts is None:
                continue
            expected_test_name = f"TestP0{case_parts.group(1).title()}{case_parts.group(2)}"
            if test_name != expected_test_name:
                problems.append(
                    f"test mapping draft: {case_id} test name must be {expected_test_name}"
                )
    privacy_row = next((row for row in case_rows if row[0] == "P0-PRIVACY-001"), None)
    if privacy_row is not None and privacy_row[1:] != (
        "./internal/platform/windowsisolation",
        "TestP0Privacy001",
    ):
        problems.append(
            "test mapping draft: P0-PRIVACY-001 must map to "
            "./internal/platform/windowsisolation::TestP0Privacy001"
        )
    for case_id, package, _ in case_rows:
        if not package.startswith("./") or ".." in PurePosixPath(package).parts:
            problems.append(f"test mapping draft: {case_id} has an unsafe package path")

    try:
        case_mapping_text = artifacts[case_mapping_path].decode("utf-8")
    except UnicodeDecodeError:
        problems.append("case mapping review: artifact is not UTF-8")
        case_mapping_text = ""
    crosswalk_rows: list[tuple[str, str]] = []
    direct_anchor_ids: dict[str, set[str]] = {}
    for line in case_mapping_text.splitlines():
        match = re.match(r"^\|\s*(P0-[A-Z]+-\d{3})\s*\|", line)
        if match is None:
            continue
        cells = [cell.strip() for cell in line.strip().strip("|").split("|")]
        case_id = match.group(1)
        if len(cells) < 2:
            problems.append(f"case mapping review: {case_id} has no candidate-reference cell")
            continue
        crosswalk_rows.append((case_id, cells[1]))
        if len(cells) < 3:
            problems.append(f"case mapping review: {case_id} has no direct-approved-anchor cell")
            continue
        references = REQUIREMENT_ID_RE.findall(cells[2])
        references.extend(DECISION_ID_RE.findall(cells[2]))
        direct_anchor_ids[case_id] = set(references)

    crosswalk_ids = [row[0] for row in crosswalk_rows]
    if (
        len(crosswalk_rows) != len(manifest_case_ids)
        or set(crosswalk_ids) != manifest_case_ids
        or len(set(crosswalk_ids)) != len(crosswalk_ids)
    ):
        problems.append("case mapping review: rows do not exactly cover the frozen manifest case IDs")
    for case_id, anchor_cell in crosswalk_rows:
        if not anchor_cell.strip():
            problems.append(f"case mapping review: {case_id} has no row-level requirement mapping")
            continue
        if eligible_anchors is None:
            continue
        reference_matches = list(
            re.finditer(r"\b(?:R-\d{3}[a-z]?|DC-\d{2})\b", anchor_cell)
        )
        for index, reference_match in enumerate(reference_matches):
            region_end = (
                reference_matches[index + 1].start()
                if index + 1 < len(reference_matches)
                else len(anchor_cell)
            )
            reference_region = anchor_cell[reference_match.start() : region_end]
            marked_approved = re.search(r"\(\s*A\b", reference_region) is not None
            reference = reference_match.group(0)
            if marked_approved and reference not in eligible_anchors:
                problems.append(
                    f"case mapping review: {case_id} marks unapproved or unknown reference {reference} as approved"
                )

    if requirement_index_bytes is not None:
        for case_id in sorted(manifest_case_ids):
            crosswalk_refs = direct_anchor_ids.get(case_id)
            oracle_refs = oracle_anchor_ids.get(case_id)
            if crosswalk_refs is None or oracle_refs is None:
                continue
            if crosswalk_refs != oracle_refs:
                crosswalk_label = ", ".join(sorted(crosswalk_refs)) or "none"
                oracle_label = ", ".join(sorted(oracle_refs)) or "none"
                problems.append(
                    f"case mapping review: {case_id} direct-anchor set differs from oracle draft "
                    f"(crosswalk={crosswalk_label}; oracle={oracle_label})"
                )

    mcp_rows = re.findall(
        r"(?m)^\|\s*(MCP-P0-\d{3})\s*\|\s*`([^`]+)`\s*\|\s*`(TestMCPP\d{4})`\s*\|",
        mapping_text,
    )
    expected_mcp_ids = {f"MCP-P0-{index:03d}" for index in range(1, 9)}
    mcp_ids = [row[0] for row in mcp_rows]
    mcp_names = [row[2] for row in mcp_rows]
    if (
        len(mcp_rows) != 8
        or set(mcp_ids) != expected_mcp_ids
        or len(set(mcp_ids)) != len(mcp_ids)
    ):
        problems.append("test mapping draft: eight unique MCP candidate rows are required outside the manifest")
    if len(set(mapped_names + mcp_names)) != len(mapped_names + mcp_names):
        problems.append("test mapping draft: proposed P0 and MCP test names are not globally unique")
    if any(package != "./internal/mcp" for _, package, _ in mcp_rows):
        problems.append("test mapping draft: MCP candidate package must be ./internal/mcp")

    if audit_path is not None:
        _check_active_spec_audit_alignment(
            artifacts[audit_path],
            manifest_case_ids,
            oracle_targets,
            mapped_targets,
            problems,
        )

    try:
        mcp_text = artifacts[mcp_path].decode("utf-8")
    except UnicodeDecodeError:
        problems.append("MCP semantic draft: artifact is not UTF-8")
        mcp_text = ""
    mcp_heading_matches = list(re.finditer(r"(?m)^### (MCP-P0-\d{3})\b.*$", mcp_text))
    expected_mcp_ids = {f"MCP-P0-{index:03d}" for index in range(1, 9)}
    mcp_semantic_ids = [match.group(1) for match in mcp_heading_matches]
    if (
        len(mcp_semantic_ids) != 8
        or set(mcp_semantic_ids) != expected_mcp_ids
        or len(set(mcp_semantic_ids)) != len(mcp_semantic_ids)
    ):
        problems.append("MCP semantic draft: eight unique candidate headings are required")
    for index, match in enumerate(mcp_heading_matches):
        section_end = mcp_heading_matches[index + 1].start() if index + 1 < len(mcp_heading_matches) else len(mcp_text)
        section = mcp_text[match.end() : section_end]
        for label in (
            "- **Reference:**",
            "- **Synthetic setup:**",
            "- **Expected behavior:**",
            "- **Independent oracle:**",
            "- **Forbidden behavior:**",
        ):
            if label not in section:
                problems.append(f"MCP semantic draft: {match.group(1)} is missing {label.strip('* -:')}")


def _check_active_spec_audit_alignment(
    audit_bytes: bytes,
    manifest_case_ids: set[str],
    oracle_targets: dict[str, str],
    mapped_targets: dict[str, tuple[str, str]],
    problems: list[str],
) -> None:
    """Bind each active-spec audit row to the same proposed test and oracle IDs."""
    try:
        audit_text = audit_bytes.decode("utf-8")
    except UnicodeDecodeError:
        problems.append("active-spec audit: artifact is not UTF-8")
        return

    rows: dict[str, str] = {}
    for line in audit_text.splitlines():
        match = re.match(r"^\|\s*(P0-[A-Z]+-\d{3})\s*\|", line)
        if match is None:
            continue
        cells = [cell.strip() for cell in line.strip().strip("|").split("|")]
        if len(cells) < 4:
            problems.append(f"active-spec audit: {match.group(1)} has no test/oracle locator")
            continue
        case_id = match.group(1)
        if case_id in rows:
            problems.append(f"active-spec audit: duplicate row for {case_id}")
        rows[case_id] = cells[3]

    if len(rows) != len(manifest_case_ids) or set(rows) != manifest_case_ids:
        problems.append("active-spec audit: rows do not exactly cover the frozen manifest case IDs")

    locator_pattern = re.compile(r"`?(TestP0[A-Za-z0-9]+)`?\s*/\s*`?(TD-[A-Z]+-\d{3})`?")
    for case_id, locator in rows.items():
        match = locator_pattern.fullmatch(locator)
        if match is None:
            problems.append(f"active-spec audit: {case_id} has a malformed test/oracle locator")
            continue
        mapped = mapped_targets.get(case_id)
        if mapped is None or mapped[1] != match.group(1):
            problems.append(f"active-spec audit: {case_id} test name differs from the proposed test map")
        if oracle_targets.get(case_id) != match.group(2):
            problems.append(f"active-spec audit: {case_id} oracle ID differs from the oracle draft")


def _table_cells(line: str) -> list[str]:
    return [cell.strip() for cell in line.strip().strip("|").split("|")]


def _resolve_repository_reference(root: Path, relative_path: str) -> Path | None:
    """Resolve an evidence reference without permitting traversal or symlink escape."""
    if not isinstance(relative_path, str) or "\\" in relative_path:
        return None
    pure_path = PurePosixPath(relative_path)
    if pure_path.is_absolute() or any(part in {"", ".", ".."} for part in pure_path.parts):
        return None
    root = root.resolve()
    try:
        resolved = root.joinpath(*pure_path.parts).resolve(strict=True)
    except OSError:
        return None
    if not resolved.is_relative_to(root) or not resolved.is_file():
        return None
    return resolved


def _check_component_evidence_field(
    root: Path,
    case_id: str,
    field: str,
    label: str,
    problems: list[str],
    *,
    check_test_symbols: bool = True,
) -> dict[str, Any]:
    """Check repository paths and, for live evidence, test symbols.

    The v1.2/v1.3 packets are digest-bound historical snapshots. Their cited
    test names describe component evidence when those packets were prepared;
    later implementation changes may replace those tests. Callers validating
    those snapshots still check every cited path, while current candidates
    must request symbol validation explicitly.
    """
    paths = set(COMPONENT_FILE_REFERENCE_RE.findall(field))
    if not paths:
        problems.append(f"{label}: {case_id} has no exact repository-file reference")
    resolved_paths: dict[str, Path] = {}
    for relative_path in sorted(paths):
        resolved = _resolve_repository_reference(root, relative_path)
        if resolved is None:
            problems.append(f"{label}: {case_id} references a missing or unsafe file {relative_path}")
            continue
        resolved_paths[relative_path] = resolved

    symbols = [symbol for symbol in TEST_SYMBOL_RE.findall(field) if not symbol.startswith("TestP0")]
    test_files = {relative: path for relative, path in resolved_paths.items() if relative.endswith("_test.go")}
    if check_test_symbols and symbols and not test_files:
        problems.append(f"{label}: {case_id} names tests but cites no Go test file")
    if check_test_symbols:
        for symbol in symbols:
            pattern = re.compile(r"(?m)^\s*func\s+" + re.escape(symbol) + r"\s*\(")
            found = False
            for path in test_files.values():
                try:
                    source = path.read_text(encoding="utf-8")
                except (OSError, UnicodeDecodeError):
                    continue
                if pattern.search(source):
                    found = True
                    break
            if not found:
                problems.append(f"{label}: {case_id} test symbol {symbol} is absent from its cited test files")

    return {"paths": paths, "test_mentions": len(symbols), "test_symbols": set(symbols)}


def _check_active_spec_locator_references(
    root: Path,
    audit_text: str,
    problems: list[str],
) -> tuple[int, dict[str, str]]:
    """Resolve every LW/PP/MD/FND section-and-bullet locator in the 50-row audit."""
    spec_text: dict[str, str] = {}
    spec_digests: dict[str, str] = {}
    for alias, relative_path in ACTIVE_P0_SPEC_PATHS.items():
        path = _resolve_repository_reference(root, relative_path)
        if path is None:
            problems.append(f"active-spec audit: missing or unsafe requirement file {relative_path}")
            continue
        try:
            raw = path.read_bytes()
            spec_text[alias] = raw.decode("utf-8")
            spec_digests[relative_path] = _digest(raw)
        except (OSError, UnicodeDecodeError):
            problems.append(f"active-spec audit: requirement file is not readable UTF-8: {relative_path}")

    rows = [
        _table_cells(line)
        for line in audit_text.splitlines()
        if re.match(r"^\|\s*P0-[A-Z]+-\d{3}\s*\|", line)
    ]
    row_ids = [row[0] for row in rows if row]
    if len(row_ids) != 50 or len(set(row_ids)) != 50:
        problems.append("active-spec audit: expected 50 unique rows while checking locators")

    ranges_checked = 0
    alias_pattern = re.compile(r"\b(LW|PP|MD|FND)\s+")
    bullet_pattern = re.compile(r"\bb(\d+)(?:-b(\d+))?\b")
    for row in rows:
        if len(row) < 3:
            continue
        case_id, locator_text = row[0], row[2]
        aliases = list(alias_pattern.finditer(locator_text))
        for index, alias_match in enumerate(aliases):
            alias = alias_match.group(1)
            end = aliases[index + 1].start() if index + 1 < len(aliases) else len(locator_text)
            region = locator_text[alias_match.end():end].split(";", 1)[0].strip()
            bullet_matches = list(bullet_pattern.finditer(region))
            if not bullet_matches:
                problems.append(f"active-spec audit: {case_id} locator for {alias} has no bullet number")
                continue
            section = region[:bullet_matches[0].start()].strip().rstrip(",")
            source = spec_text.get(alias, "")
            headings = list(re.finditer(r"(?m)^### ([^\r\n]+)$", source))
            heading_index = next(
                (i for i, heading in enumerate(headings) if heading.group(1).strip().casefold() == section.casefold()),
                None,
            )
            if heading_index is None:
                problems.append(f"active-spec audit: {case_id} section locator does not exist: {alias} {section}")
                continue
            section_end = headings[heading_index + 1].start() if heading_index + 1 < len(headings) else len(source)
            bullet_count = len(re.findall(r"(?m)^- ", source[headings[heading_index].end():section_end]))
            for bullet_match in bullet_matches:
                start = int(bullet_match.group(1))
                finish = int(bullet_match.group(2) or start)
                ranges_checked += 1
                if start < 1 or finish < start or finish > bullet_count:
                    problems.append(
                        f"active-spec audit: {case_id} locator {alias} {section} b{start}-b{finish} exceeds {bullet_count} bullets"
                    )
    return ranges_checked, spec_digests


def _check_v1_2_reference_integrity(
    root: Path,
    artifacts: dict[str, bytes],
    manifest_case_ids: set[str],
    problems: list[str],
) -> None:
    """Verify exact mapping/oracle/source references without running mapped tests."""
    audit_raw = artifacts.get(V1_2_REFERENCE_AUDIT)
    if audit_raw is None:
        problems.append("v1.2: engineering reference-audit artifact is missing")
        return
    try:
        reference_audit = _decode_json(audit_raw, "v1.2 engineering reference audit")
    except CandidateError as error:
        problems.append(f"v1.2: {error}")
        return
    if (
        reference_audit.get("schema_version") != "bhg.p0-engineering-reference-audit.v1"
        or reference_audit.get("candidate_id") != "bhg.p0-owner-review.v1.2"
        or reference_audit.get("status") != "draft_not_adopted"
    ):
        problems.append("v1.2: reference audit must remain bound to the open draft candidate")

    protected_inputs = {
        "manifest_path": "fixtures/p0-manifest.json",
        "manifest_sha256": FROZEN_MANIFEST_SHA256,
        "requirement_index_path": "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md",
        "requirement_index_sha256": ADOPTED_REQUIREMENT_INDEX_SHA256,
    }
    if reference_audit.get("protected_inputs") != protected_inputs:
        problems.append("v1.2: reference audit cannot rebind protected manifest or adopted index inputs")
    for label, path_key, digest_key in (
        ("manifest", "manifest_path", "manifest_sha256"),
        ("adopted index", "requirement_index_path", "requirement_index_sha256"),
    ):
        try:
            raw = _read_bytes(root, protected_inputs[path_key])
        except CandidateError as error:
            problems.append(f"v1.2: protected {label} input: {error}")
            continue
        if _digest(raw) != protected_inputs[digest_key]:
            problems.append(f"v1.2: protected {label} input digest differs from the adopted baseline")

    def select_artifact(fragment: str, label: str) -> tuple[str, str] | None:
        matches = [path for path in artifacts if fragment in Path(path).name]
        if len(matches) != 1:
            problems.append(f"v1.2: expected one {label} artifact for reference verification")
            return None
        path = matches[0]
        try:
            return path, artifacts[path].decode("utf-8")
        except UnicodeDecodeError:
            problems.append(f"v1.2: {label} artifact is not UTF-8")
            return None

    crosswalk = select_artifact("case-mapping-review", "row crosswalk")
    oracle = select_artifact("p0-synthetic-oracle-test-drafts", "synthetic oracle")
    test_mapping = select_artifact("test-mapping-draft", "proposed test map")
    active_audit = select_artifact("active-p0-spec-mapping-audit", "active-spec audit")
    if not all((crosswalk, oracle, test_mapping, active_audit)):
        return
    assert crosswalk is not None and oracle is not None and test_mapping is not None and active_audit is not None
    _, crosswalk_text = crosswalk
    _, oracle_text = oracle
    _, mapping_text = test_mapping
    _, active_audit_text = active_audit
    expected_bound_artifacts = {
        path: _digest(artifacts[path])
        for path, _ in (crosswalk, oracle, test_mapping, active_audit)
    }
    if reference_audit.get("bound_artifact_sha256") != expected_bound_artifacts:
        problems.append("v1.2: reference audit component-artifact digests are missing, stale, or contradictory")

    crosswalk_rows = [
        _table_cells(line)
        for line in crosswalk_text.splitlines()
        if re.match(r"^\|\s*P0-[A-Z]+-\d{3}\s*\|", line)
    ]
    oracle_headers = list(re.finditer(r"(?m)^### (P0-[A-Z]+-\d{3}) \| (TD-[A-Z]+-\d{3})\s*$", oracle_text))
    mapping_rows = re.findall(
        r"(?m)^\|\s*(P0-[A-Z]+-\d{3})\s*\|\s*`([^`]+)`\s*\|\s*`(TestP0[A-Za-z0-9]+)`\s*\|",
        mapping_text,
    )
    audit_rows = [
        _table_cells(line)
        for line in active_audit_text.splitlines()
        if re.match(r"^\|\s*P0-[A-Z]+-\d{3}\s*\|", line)
    ]
    mapping_by_case = {case: (package, test_name) for case, package, test_name in mapping_rows}
    oracle_by_case = {match.group(1): match.group(2) for match in oracle_headers}
    audit_by_case = {row[0]: row[3] for row in audit_rows if len(row) >= 4}
    mismatches = 0
    for case_id in manifest_case_ids:
        parts = re.fullmatch(r"P0-([A-Z]+)-(\d{3})", case_id)
        expected_test = f"TestP0{parts.group(1).title()}{parts.group(2)}" if parts else ""
        expected_oracle = f"TD-{parts.group(1)}-{parts.group(2)}" if parts else ""
        audit_match = re.fullmatch(r"(TestP0[A-Za-z0-9]+)\s*/\s*(TD-[A-Z]+-\d{3})", audit_by_case.get(case_id, ""))
        if (
            mapping_by_case.get(case_id, ("", ""))[1] != expected_test
            or oracle_by_case.get(case_id) != expected_oracle
            or audit_match is None
            or audit_match.group(1) != expected_test
            or audit_match.group(2) != expected_oracle
        ):
            mismatches += 1
    if mismatches:
        problems.append(f"v1.2: {mismatches} row(s) have mismatched test/oracle/audit references")

    crosswalk_files: set[str] = set()
    crosswalk_mentions = 0
    crosswalk_symbols: set[str] = set()
    crosswalk_reference_errors = 0
    for row in crosswalk_rows:
        if len(row) < 5:
            problems.append("v1.2: row crosswalk contains a malformed row")
            crosswalk_reference_errors += 1
            continue
        before = len(problems)
        refs = _check_component_evidence_field(
            root,
            row[0],
            row[3],
            "crosswalk evidence",
            problems,
            check_test_symbols=False,
        )
        crosswalk_reference_errors += len(problems) - before
        crosswalk_files.update(refs["paths"])
        crosswalk_mentions += refs["test_mentions"]
        crosswalk_symbols.update(refs["test_symbols"])

    oracle_files: set[str] = set()
    oracle_mentions = 0
    oracle_symbols: set[str] = set()
    oracle_reference_errors = 0
    oracle_target_mismatches = 0
    for index, header in enumerate(oracle_headers):
        case_id = header.group(1)
        section_end = oracle_headers[index + 1].start() if index + 1 < len(oracle_headers) else len(oracle_text)
        next_review = oracle_text.find("\n## ", header.end(), section_end)
        if next_review >= 0:
            section_end = next_review
        section = oracle_text[header.end():section_end]
        targets = list(re.finditer(r"(?m)^#### Proposed test target \(not implemented or registered\)\s*$", section))
        if len(targets) != 1:
            oracle_target_mismatches += 1
            problems.append(f"v1.2: {case_id} must contain exactly one row-local proposed-test target")
            continue
        target_start = targets[0].end()
        target_end = section.find("\n#### ", target_start)
        if target_end < 0:
            target_end = len(section)
        target = section[target_start:target_end]
        package_match = re.search(r"(?m)^- Package: `([^`]+)`$", target)
        test_match = re.search(r"(?m)^- Test function: `(TestP0[A-Za-z0-9]+)`$", target)
        mapped = mapping_by_case.get(case_id)
        if package_match is None or test_match is None or mapped is None or (package_match.group(1), test_match.group(1)) != mapped:
            oracle_target_mismatches += 1
            problems.append(f"v1.2: {case_id} proposed-test target differs from the test map")
        evidence = re.search(r"(?m)^- Existing component evidence and limitation: (.*)$", target)
        if evidence is None:
            oracle_reference_errors += 1
            problems.append(f"v1.2: {case_id} proposed-test target has no component-evidence disposition")
            continue
        before = len(problems)
        refs = _check_component_evidence_field(
            root,
            case_id,
            evidence.group(1),
            "oracle evidence",
            problems,
            check_test_symbols=False,
        )
        oracle_reference_errors += len(problems) - before
        oracle_files.update(refs["paths"])
        oracle_mentions += refs["test_mentions"]
        oracle_symbols.update(refs["test_symbols"])

    package_targets = 0
    missing_packages = 0
    registered_targets = 0
    mapping_package_paths: dict[str, Path] = {}
    for case_id, package, test_name in mapping_rows:
        package_targets += 1
        if not package.startswith("./") or "\\" in package:
            missing_packages += 1
            problems.append(f"v1.2: {case_id} mapped package is not a safe relative package path")
            continue
        package_path = PurePosixPath(package[2:])
        if package_path.is_absolute() or any(part in {"", ".", ".."} for part in package_path.parts):
            missing_packages += 1
            problems.append(f"v1.2: {case_id} mapped package path is unsafe")
            continue
        try:
            resolved_package = root.resolve().joinpath(*package_path.parts).resolve(strict=True)
        except OSError:
            missing_packages += 1
            problems.append(f"v1.2: {case_id} mapped package directory is missing: {package}")
            continue
        if not resolved_package.is_relative_to(root.resolve()) or not resolved_package.is_dir():
            missing_packages += 1
            problems.append(f"v1.2: {case_id} mapped package directory is missing or unsafe: {package}")
            continue
        symbol_pattern = re.compile(r"(?m)^\s*func\s+" + re.escape(test_name) + r"\s*\(")
        for test_path in resolved_package.glob("*_test.go"):
            try:
                resolved_test_path = test_path.resolve(strict=True)
            except OSError:
                continue
            if not resolved_test_path.is_relative_to(root.resolve()) or not resolved_test_path.is_file():
                continue
            try:
                source = resolved_test_path.read_text(encoding="utf-8", errors="ignore")
            except OSError:
                continue
            if symbol_pattern.search(source):
                registered_targets += 1
                break
    if registered_targets:
        problems.append("v1.2: proposed mapped P0 test functions must remain unregistered before owner adoption")

    locator_errors_before = len(problems)
    locator_ranges, _ = _check_active_spec_locator_references(root, active_audit_text, problems)
    locator_errors = len(problems) - locator_errors_before
    classification_counts = {key: 0 for key in "APG"}
    for row in audit_rows:
        if row:
            match = re.match(r"([APG])\.", row[-1])
            if match:
                classification_counts[match.group(1)] += 1
    direct_anchor_rows = 0
    for index, header in enumerate(oracle_headers):
        section_end = oracle_headers[index + 1].start() if index + 1 < len(oracle_headers) else len(oracle_text)
        anchor = re.search(r"(?m)^\*\*Approved anchor:\*\*(.*)$", oracle_text[header.end():section_end])
        if anchor and "None directly applicable" not in anchor.group(1):
            direct_anchor_rows += 1

    verification = reference_audit.get("verification")
    if not isinstance(verification, dict):
        problems.append("v1.2: reference-audit verification summary must be an object")
        return
    expected = {
        "manifest_case_count": len(manifest_case_ids),
        "crosswalk_rows": len(crosswalk_rows),
        "oracle_rows": len(oracle_headers),
        "test_mapping_rows": len(mapping_rows),
        "active_spec_audit_rows": len(audit_rows),
        "test_oracle_reference_mismatches": mismatches + oracle_target_mismatches,
        "active_spec_locator_ranges": locator_ranges,
        "active_spec_locator_errors": locator_errors,
        "crosswalk_component_files": len(crosswalk_files),
        "crosswalk_component_test_mentions": crosswalk_mentions,
        "crosswalk_component_test_symbols": len(crosswalk_symbols),
        "crosswalk_component_reference_errors": crosswalk_reference_errors,
        "oracle_component_files": len(oracle_files),
        "oracle_component_test_mentions": oracle_mentions,
        "oracle_component_test_symbols": len(oracle_symbols),
        "oracle_component_reference_errors": oracle_reference_errors,
        "proposed_package_targets": package_targets,
        "missing_packages": missing_packages,
        "registered_mapped_test_functions": registered_targets,
        "active_spec_classifications": classification_counts,
        "direct_approved_anchor_rows": direct_anchor_rows,
        "no_direct_approved_anchor_rows": len(oracle_headers) - direct_anchor_rows,
    }
    for key, actual in expected.items():
        if verification.get(key) != actual:
            problems.append(f"v1.2: reference-audit {key} does not match the current source references")

    try:
        historical_active_spec_digests = _historical_v1_2_active_spec_digests(root)
    except RuntimeError as error:
        problems.append(str(error))
        historical_active_spec_digests = {}
    if reference_audit.get("active_p0_spec_sha256") != historical_active_spec_digests:
        problems.append("v1.2: active P0 spec digest list does not match the packet's historical source tree")
    if reference_audit.get("owner_review_boundary") != {
        "p0_packet_adoption": "OPEN_OWNER_ACTION",
        "model_oracle_adoption": "NOT_REVIEWED",
        "settled_owner_choices": "PRESERVED_UNCHANGED",
        "mapped_suite_run": False,
        "provider_calls": 0,
    }:
        problems.append("v1.2: reference audit cannot close owner adoption or execution boundaries")


def _check_v1_1_review_boundary(
    root: Path,
    candidate: dict[str, Any],
    problems: list[str],
    version_label: str = "v1.1",
) -> None:
    """Pin immutable review inputs and prevent candidate metadata from closing owner actions."""
    baseline = candidate.get("baseline")
    if not isinstance(baseline, dict):
        problems.append(f"{version_label}: baseline must be an object")
        baseline = {}
    if baseline.get("manifest_path") != "fixtures/p0-manifest.json":
        problems.append(f"{version_label}: frozen manifest path differs from the protected input")
    if baseline.get("manifest_sha256") != FROZEN_MANIFEST_SHA256:
        problems.append(f"{version_label}: frozen manifest digest differs from the protected input")
    if baseline.get("requirement_index_path") != "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md":
        problems.append(f"{version_label}: adopted requirement-index path differs from the protected input")
    if baseline.get("requirement_index_sha256") != ADOPTED_REQUIREMENT_INDEX_SHA256:
        problems.append(f"{version_label}: adopted requirement-index digest differs from the protected input")

    boundary = candidate.get("owner_review_boundary")
    if not isinstance(boundary, dict):
        problems.append(f"{version_label}: owner_review_boundary must be an object")
        return
    expected_fields = {
        "status": "OPEN_NOT_ADOPTED",
        "p0_packet_adoption": "OPEN_OWNER_ACTION",
        "model_oracle_adoption": "NOT_REVIEWED",
        "settled_owner_choices": "PRESERVED_UNCHANGED",
        "owner_choices_path": OWNER_CHOICES_PATH,
        "owner_choices_sha256": OWNER_CHOICES_SHA256,
        "model_oracle_corpus_path": MODEL_ORACLE_CORPUS_PATH,
        "model_oracle_corpus_sha256": MODEL_ORACLE_CORPUS_SHA256,
        "model_oracle_packet_path": MODEL_ORACLE_PACKET_PATH,
        "model_oracle_packet_sha256": MODEL_ORACLE_PACKET_SHA256,
    }
    for key, expected in expected_fields.items():
        if boundary.get(key) != expected:
            problems.append(f"{version_label}: owner review boundary {key} differs from the protected value")

    for label, path_value, digest_value, expected_path, expected_digest in (
        ("owner choices", boundary.get("owner_choices_path"), boundary.get("owner_choices_sha256"), OWNER_CHOICES_PATH, OWNER_CHOICES_SHA256),
        ("model-oracle corpus", boundary.get("model_oracle_corpus_path"), boundary.get("model_oracle_corpus_sha256"), MODEL_ORACLE_CORPUS_PATH, MODEL_ORACLE_CORPUS_SHA256),
        ("model-oracle packet", boundary.get("model_oracle_packet_path"), boundary.get("model_oracle_packet_sha256"), MODEL_ORACLE_PACKET_PATH, MODEL_ORACLE_PACKET_SHA256),
    ):
        if path_value != expected_path or digest_value != expected_digest:
            continue
        try:
            raw = _read_bytes(root, path_value)
        except CandidateError as error:
            problems.append(f"{version_label}: protected {label} input: {error}")
            continue
        if _digest(raw) != expected_digest:
            problems.append(f"{version_label}: protected {label} input SHA-256 mismatch")
        if label == "model-oracle packet":
            try:
                packet_text = raw.decode("utf-8")
            except UnicodeDecodeError:
                problems.append(f"{version_label}: model-oracle packet is not UTF-8")
            else:
                if f"Corpus SHA-256 (exact `cases.json` bytes): `{MODEL_ORACLE_CORPUS_SHA256}`" not in packet_text:
                    problems.append(f"{version_label}: model-oracle packet does not bind the protected corpus digest")
                if "Status: prepared for owner review; **not reviewed or adopted**." not in packet_text:
                    problems.append(f"{version_label}: model-oracle owner review must remain open")


def _check_v1_2_review_boundary(
    root: Path,
    candidate: dict[str, Any],
    problems: list[str],
) -> None:
    _check_v1_1_review_boundary(root, candidate, problems, "v1.2")


def validate_candidate(
    root: Path,
    candidate_path: str = CURRENT_CANDIDATE,
    packet_path: str = CURRENT_PACKET,
) -> tuple[list[str], dict[str, Any]]:
    """Validate hashes, frozen-manifest state, and the candidate's non-execution boundary."""
    problems: list[str] = []
    manifest_case_ids: set[str] | None = None
    try:
        candidate_bytes = _read_bytes(root, candidate_path)
    except CandidateError as error:
        return [f"candidate: {error}"], {}
    candidate = _decode_json(candidate_bytes, "candidate")

    is_v1_1_candidate = (
        Path(candidate_path) == Path(DEFAULT_V1_1_CANDIDATE)
        or candidate.get("candidate_id") == "bhg.p0-owner-review.v1.1"
    )
    is_v1_2_candidate = (
        Path(candidate_path) == Path(DEFAULT_V1_2_CANDIDATE)
        or candidate.get("candidate_id") == "bhg.p0-owner-review.v1.2"
    )
    is_v1_3_candidate = (
        Path(candidate_path) == Path(DEFAULT_V1_3_CANDIDATE)
        or candidate.get("candidate_id") == "bhg.p0-owner-review.v1.3"
    )
    if is_v1_1_candidate:
        if candidate.get("candidate_id") != "bhg.p0-owner-review.v1.1":
            problems.append("v1.1: candidate ID must remain bhg.p0-owner-review.v1.1")
        _check_v1_1_review_boundary(root, candidate, problems)
    if is_v1_2_candidate:
        if candidate.get("candidate_id") != "bhg.p0-owner-review.v1.2":
            problems.append("v1.2: candidate ID must remain bhg.p0-owner-review.v1.2")
        _check_v1_2_review_boundary(root, candidate, problems)
    if is_v1_3_candidate:
        if candidate.get("candidate_id") != "bhg.p0-owner-review.v1.3":
            problems.append("v1.3: candidate ID must remain bhg.p0-owner-review.v1.3")
        if candidate.get("supersedes_candidate_id") != "bhg.p0-owner-review.v1.2":
            problems.append("v1.3: predecessor candidate must remain v1.2")
        _check_v1_1_review_boundary(root, candidate, problems, "v1.3")

    if candidate.get("schema_version") != "bhg.p0-owner-review-candidate.v1":
        problems.append("candidate: unsupported schema_version")
    if not isinstance(candidate.get("candidate_id"), str) or not candidate["candidate_id"].strip():
        problems.append("candidate: candidate_id is missing")
    if candidate.get("status") != "draft_not_adopted":
        problems.append("candidate: status must remain draft_not_adopted")
    if not isinstance(candidate.get("created_at"), str) or not candidate["created_at"].strip():
        problems.append("candidate: created_at is missing")

    scope = candidate.get("review_scope")
    if not isinstance(scope, dict):
        problems.append("candidate: review_scope must be an object")
        scope = {}
    if scope.get("existing_manifest_case_count") != 50 or scope.get("mcp_candidate_case_count") != 8:
        problems.append("candidate: expected 50 frozen cases and eight separate MCP candidates")
    if scope.get("manifest_status") != "NOT_TESTED":
        problems.append("candidate: frozen manifest status must remain NOT_TESTED")
    if scope.get("mapped_tests_executed") is not False:
        problems.append("candidate: mapped_tests_executed must remain false")
    if scope.get("provider_calls_made") is not False:
        problems.append("candidate: provider_calls_made must remain false")

    baseline = candidate.get("baseline")
    if not isinstance(baseline, dict):
        problems.append("candidate: baseline must be an object")
        baseline = {}
    manifest_path = baseline.get("manifest_path")
    if manifest_path != "fixtures/p0-manifest.json":
        problems.append("candidate: baseline must bind the frozen P0 manifest path")
    manifest_bytes = _check_hash(root, manifest_path, baseline.get("manifest_sha256"), "manifest", problems)
    if manifest_bytes is not None:
        try:
            manifest = _decode_json(manifest_bytes, "manifest")
            _check_requirement_index_adoption(manifest, baseline, problems)
            cases = manifest.get("cases")
            if manifest.get("manifest_version") != baseline.get("manifest_version"):
                problems.append("manifest: version differs from candidate baseline")
            if manifest.get("status") != "NOT_TESTED":
                problems.append("manifest: status is not NOT_TESTED")
            if not isinstance(cases, list) or len(cases) != 50:
                problems.append("manifest: expected exactly 50 frozen cases")
            else:
                case_ids: set[str] = set()
                for case in cases:
                    if not isinstance(case, dict):
                        problems.append("manifest: case entry must be an object")
                        break
                    if case.get("status") != "NOT_TESTED" or case.get("build_hash") is not None:
                        problems.append("manifest: case status/build identity was changed")
                        break
                    if case.get("requirement_ref") is not None:
                        problems.append("manifest: row mapping must remain outside the frozen baseline")
                        break
                    if case.get("acceptance_test_package") or case.get("acceptance_test_name"):
                        problems.append("manifest: test mapping must remain outside the frozen baseline")
                        break
                    case_id = case.get("case_id")
                    if not isinstance(case_id, str) or not case_id.strip():
                        problems.append("manifest: every case must have a non-empty case_id")
                        break
                    case_ids.add(case_id)
                if len(case_ids) != len(cases):
                    problems.append("manifest: case IDs must be unique")
                else:
                    manifest_case_ids = case_ids
        except CandidateError as error:
            problems.append(f"manifest: {error}")

    index_path = baseline.get("requirement_index_path")
    if not isinstance(index_path, str) or not index_path.startswith("docs/evidence/p0/"):
        problems.append("candidate: requirement index path is outside the P0 evidence directory")
    requirement_index_bytes = _check_hash(
        root,
        index_path,
        baseline.get("requirement_index_sha256"),
        "requirement index",
        problems,
    )

    artifacts = candidate.get("artifacts")
    if not isinstance(artifacts, list) or not artifacts:
        problems.append("candidate: artifacts must be a non-empty list")
        artifacts = []
    seen_artifacts: set[str] = set()
    artifact_contents: dict[str, bytes] = {}
    for index, artifact in enumerate(artifacts):
        if not isinstance(artifact, dict):
            problems.append(f"candidate: artifact {index + 1} must be an object")
            continue
        path = artifact.get("path")
        if not isinstance(path, str) or path in seen_artifacts:
            problems.append(f"candidate: artifact {index + 1} has a missing or repeated path")
            continue
        seen_artifacts.add(path)
        if not isinstance(artifact.get("role"), str) or not artifact["role"].strip():
            problems.append(f"candidate: artifact {path} has no review role")
        raw = _check_hash(root, path, artifact.get("sha256"), f"artifact {path}", problems)
        if raw is not None:
            artifact_contents[path] = raw

    if manifest_case_ids is not None:
        _check_draft_coverage(
            artifact_contents,
            manifest_case_ids,
            problems,
            requirement_index_bytes,
            audit_required=is_v1_1_candidate or is_v1_2_candidate or is_v1_3_candidate,
        )
        if is_v1_2_candidate:
            _check_v1_2_reference_integrity(root, artifact_contents, manifest_case_ids, problems)
        if is_v1_3_candidate:
            _check_v1_2_reference_integrity(root, artifact_contents, manifest_case_ids, problems)
            from verify_p0_row_oracle_matrix import validate_candidate_matrix

            problems.extend(
                validate_candidate_matrix(
                    root,
                    candidate,
                    artifact_contents,
                    requirement_index_bytes,
                )
            )

    preflight = candidate.get("current_preflight")
    if not isinstance(preflight, dict):
        problems.append("candidate: current_preflight must be an object")
        preflight = {}
    preflight_bytes = _check_hash(
        root, preflight.get("path"), preflight.get("sha256"), "current preflight", problems
    )
    if preflight.get("mapped_execution_ready") is not False:
        problems.append("candidate: current preflight must remain blocked")
    if preflight.get("mapped_tests_executed") is not False or preflight.get("provider_calls_made") is not False:
        problems.append("candidate: preflight must record zero mapped tests and provider calls")
    if preflight.get("not_tested_rows") != 50:
        problems.append("candidate: preflight must retain all 50 NOT_TESTED rows")
    if preflight_bytes is not None:
        try:
            current = _decode_json(preflight_bytes, "preflight")
            if current.get("ready_for_mapped_test_execution") is not False:
                problems.append("preflight: mapped execution is not blocked")
            if current.get("mapped_tests_executed") is not False or current.get("provider_calls_made") is not False:
                problems.append("preflight: expected zero mapped tests and provider calls")
            if current.get("case_count") != 50 or current.get("manifest_statuses") != {"NOT_TESTED": 50}:
                problems.append("preflight: expected 50 NOT_TESTED manifest rows")
            if current.get("manifest_sha256") != baseline.get("manifest_sha256"):
                problems.append("preflight: manifest digest differs from candidate baseline")
            if current.get("requirement_index_sha256") != baseline.get("requirement_index_sha256"):
                problems.append("preflight: requirement-index digest differs from candidate baseline")
        except CandidateError as error:
            problems.append(f"preflight: {error}")

    try:
        packet = _read_bytes(root, packet_path).decode("utf-8")
    except (CandidateError, UnicodeDecodeError) as error:
        problems.append(f"owner packet: {error}")
    else:
        candidate_digest = _digest(candidate_bytes)
        expected_id = candidate.get("candidate_id")
        if f"Candidate: {BACKTICK}{expected_id}{BACKTICK}" not in packet:
            problems.append("owner packet: candidate ID does not match the JSON")
        if f"Candidate SHA-256: {BACKTICK}{candidate_digest}{BACKTICK}" not in packet:
            problems.append("owner packet: candidate SHA-256 is stale")
        packet_rows = {
            "Requirement index": baseline.get("requirement_index_sha256"),
            "Existing manifest": baseline.get("manifest_sha256"),
            "Current preflight": preflight.get("sha256"),
        }
        for label, digest in packet_rows.items():
            row = next((line for line in packet.splitlines() if line.startswith(f"| {label} |")), "")
            if not _is_sha256(digest) or f"{BACKTICK}{digest}{BACKTICK}" not in row:
                problems.append(f"owner packet: digest row is missing or stale for {label}")
        for artifact in artifacts:
            if not isinstance(artifact, dict):
                continue
            path = artifact.get("path")
            digest = artifact.get("sha256")
            if isinstance(path, str) and isinstance(digest, str):
                row = f"| {BACKTICK}{Path(path).name}{BACKTICK} | {BACKTICK}{digest}{BACKTICK} |"
                if row not in packet:
                    problems.append(f"owner packet: review digest row is missing or stale for {path}")

    return problems, candidate


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--candidate", default=CURRENT_CANDIDATE, help="P0 owner-review candidate JSON")
    parser.add_argument("--packet", default=CURRENT_PACKET, help="owner-facing review packet Markdown")
    args = parser.parse_args()

    try:
        problems, candidate = validate_candidate(ROOT, args.candidate, args.packet)
    except CandidateError as error:
        print(f"P0 review candidate invalid: {error}", file=sys.stderr)
        return 1
    if problems:
        print("P0 review candidate check failed:", file=sys.stderr)
        for problem in problems:
            print(f"- {problem}", file=sys.stderr)
        return 1

    candidate_bytes = _read_bytes(ROOT, args.candidate)
    is_current_candidate = (
        Path(args.candidate) == Path(CURRENT_CANDIDATE)
        and Path(args.packet) == Path(CURRENT_PACKET)
    )
    workbench_status = (
        "current Workbench owner-review status verified; "
        if is_current_candidate
        else "Workbench sync skipped for non-current candidate; "
    )
    print(
        "P0 review candidate integrity verified; "
        f"id={candidate['candidate_id']}; sha256={_digest(candidate_bytes)}; "
        "approved-anchor eligibility and row-to-oracle alignment; "
        f"{workbench_status}"
        "50 manifest rows remain NOT_TESTED; "
        "mapped tests and provider calls remain zero."
    )
    verified = [
        "hashes",
        "frozen-manifest boundaries",
        "anchor status eligibility",
        "direct-anchor crosswalk/oracle alignment",
        "P0/MCP draft coverage",
        "unique test maps",
    ]
    if candidate.get("candidate_id") in {"bhg.p0-owner-review.v1.1", "bhg.p0-owner-review.v1.2", "bhg.p0-owner-review.v1.3"}:
        verified.extend(
            [
                "active-spec audit/test/oracle alignment",
                "pinned protected inputs",
                "open owner-review boundaries",
            ]
        )
    if candidate.get("candidate_id") == "bhg.p0-owner-review.v1.2":
        verified.extend(
            [
                "component evidence files and test symbols",
                "active-spec section/bullet locators",
                "row-local proposed test targets",
                "unregistered mapped P0 targets",
            ]
        )
    if candidate.get("candidate_id") == "bhg.p0-owner-review.v1.3":
        verified.extend(
            [
                "inherited v1.2 reference audit and protected hashes",
                "digest-bound row/oracle/test matrix",
            ]
        )
    if is_current_candidate:
        verified.append("current owner-review UI references")
    print(
        "This check verifies "
        + ", ".join(verified)
        + ". It does not judge anchor scope, oracle quality, or adopt the candidate."
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
