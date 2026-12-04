#!/usr/bin/env python3
"""Verify structure and anchor-status boundaries of the P0 review draft.

This check does not execute, register, or adopt any mapped P0 test.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from pathlib import Path, PurePosixPath
from typing import Any


ROOT = Path(__file__).resolve().parents[1]
MANIFEST_PATH = "fixtures/p0-manifest.json"
INDEX_PATH = "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md"
ADOPTION_PATH = "docs/evidence/p0/2026-11-01-requirement-index-adoption.md"
DRAFT_PATH = "docs/evidence/p0/2026-11-02-p0-oracle-test-consolidated-draft-v1.0.md"
FROZEN_MANIFEST_SHA256 = "adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d"
ADOPTED_INDEX_SHA256 = "9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788"
ADOPTION_RECORD_SHA256 = "4338c9787d74651d691c0245a55907c113fd3f515a8ecb85808f97f74ab2e0e2"
ACCEPTED_INHERITED_DECISIONS = frozenset({"DC-01", "DC-02", "DC-03", "DC-07"})
MAX_FILE_BYTES = 2 * 1024 * 1024
CASE_HEADING_RE = re.compile(r"^### (P0-[A-Z]+-\d{3}) \| TD-[A-Z]+-\d{3}$", re.MULTILINE)
REQUIREMENT_ID_RE = re.compile(r"\bR-\d{3}[a-z]?\b", re.IGNORECASE)
DECISION_ID_RE = re.compile(r"\bDC-\d{2}\b")
BACKTICK = chr(96)


class DraftVerificationError(ValueError):
    """The consolidated P0 oracle/test draft fails a structural gate."""


def _reject_duplicate_keys(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    value: dict[str, Any] = {}
    for key, item in pairs:
        if key in value:
            raise DraftVerificationError(f"duplicate JSON key: {key}")
        value[key] = item
    return value


def _safe_file(root: Path, relative_path: str) -> Path:
    pure_path = PurePosixPath(relative_path)
    if pure_path.is_absolute() or "\\" in relative_path or any(
        part in {"", ".", ".."} for part in pure_path.parts
    ):
        raise DraftVerificationError(f"unsafe repository path: {relative_path}")
    resolved_root = root.resolve()
    try:
        resolved = resolved_root.joinpath(*pure_path.parts).resolve(strict=True)
    except OSError as error:
        raise DraftVerificationError(f"required artifact is missing: {relative_path}") from error
    if not resolved.is_relative_to(resolved_root):
        raise DraftVerificationError(f"artifact escapes repository root: {relative_path}")
    if resolved.stat().st_size > MAX_FILE_BYTES:
        raise DraftVerificationError(f"artifact exceeds {MAX_FILE_BYTES} bytes: {relative_path}")
    return resolved


def _read_bytes(root: Path, relative_path: str) -> bytes:
    path = _safe_file(root, relative_path)
    try:
        return path.read_bytes()
    except OSError as error:
        raise DraftVerificationError(f"artifact is unreadable: {relative_path}") from error


def _decode_utf8(raw: bytes, label: str) -> str:
    try:
        return raw.decode("utf-8")
    except UnicodeDecodeError as error:
        raise DraftVerificationError(f"{label} is not UTF-8") from error


def _load_manifest(raw: bytes) -> dict[str, Any]:
    try:
        value = json.loads(raw.decode("utf-8"), object_pairs_hook=_reject_duplicate_keys)
    except (UnicodeDecodeError, json.JSONDecodeError, DraftVerificationError) as error:
        raise DraftVerificationError(f"manifest is not strict UTF-8 JSON: {error}") from error
    if not isinstance(value, dict):
        raise DraftVerificationError("manifest must be a JSON object")
    return value


def _approved_requirement_statuses(index: str) -> dict[str, str]:
    matches = list(re.finditer(r"^### (R-\d{3}[a-z]?)\b.*$", index, re.MULTILINE))
    statuses: dict[str, str] = {}
    for position, match in enumerate(matches):
        end = matches[position + 1].start() if position + 1 < len(matches) else len(index)
        section = index[match.start() : end]
        status_match = re.search(r"^- \*\*Status:\*\* ([^\n]+)", section, re.MULTILINE)
        if status_match:
            statuses[match.group(1).upper()] = status_match.group(1).split(". **Provenance:", 1)[0].strip()
    return statuses


def _validate_adoption(index: bytes, adoption: str) -> None:
    index_digest = hashlib.sha256(index).hexdigest()
    if index_digest != ADOPTED_INDEX_SHA256:
        raise DraftVerificationError(
            f"adopted requirement-index digest changed: got {index_digest}, expected {ADOPTED_INDEX_SHA256}"
        )
    if "Status: ADOPTED" not in adoption or "Version: v0.6" not in adoption:
        raise DraftVerificationError("requirement-index adoption record does not adopt v0.6")
    if INDEX_PATH not in adoption or f"{BACKTICK}{index_digest}{BACKTICK}" not in adoption:
        raise DraftVerificationError("adoption record is not bound to the exact v0.6 index digest")


def validate(root: Path = ROOT) -> list[str]:
    """Return structural problems for the consolidated P0 review draft."""
    root = root.resolve()
    problems: list[str] = []
    try:
        manifest_bytes = _read_bytes(root, MANIFEST_PATH)
        index_bytes = _read_bytes(root, INDEX_PATH)
        adoption_bytes = _read_bytes(root, ADOPTION_PATH)
        draft_bytes = _read_bytes(root, DRAFT_PATH)
        manifest = _load_manifest(manifest_bytes)
        index = _decode_utf8(index_bytes, INDEX_PATH)
        adoption = _decode_utf8(adoption_bytes, ADOPTION_PATH)
        draft = _decode_utf8(draft_bytes, DRAFT_PATH)
    except DraftVerificationError as error:
        return [str(error)]

    manifest_digest = hashlib.sha256(manifest_bytes).hexdigest()
    if manifest_digest != FROZEN_MANIFEST_SHA256:
        problems.append(
            f"frozen manifest digest changed: got {manifest_digest}, expected {FROZEN_MANIFEST_SHA256}"
        )
    adoption_digest = hashlib.sha256(adoption_bytes).hexdigest()
    if adoption_digest != ADOPTION_RECORD_SHA256:
        problems.append(
            f"index adoption record digest changed: got {adoption_digest}, expected {ADOPTION_RECORD_SHA256}"
        )
    try:
        _validate_adoption(index_bytes, adoption)
    except DraftVerificationError as error:
        problems.append(str(error))

    cases = manifest.get("cases")
    if not isinstance(cases, list) or len(cases) != 50:
        problems.append("frozen manifest must contain exactly 50 case rows")
        cases = []
    manifest_ids: list[str] = []
    for row_number, case in enumerate(cases, start=1):
        if not isinstance(case, dict):
            problems.append(f"manifest row {row_number} must be an object")
            continue
        case_id = case.get("case_id")
        if not isinstance(case_id, str) or re.fullmatch(r"P0-[A-Z]+-\d{3}", case_id) is None:
            problems.append(f"manifest row {row_number} has an invalid case_id")
            continue
        manifest_ids.append(case_id)
        if case.get("status") != "NOT_TESTED":
            problems.append(f"{case_id} must remain NOT_TESTED")
    if len(set(manifest_ids)) != 50:
        problems.append("manifest case IDs must be unique")

    heading_matches = list(CASE_HEADING_RE.finditer(draft))
    draft_ids = [match.group(1) for match in heading_matches]
    if draft_ids != manifest_ids:
        problems.append("draft case headings must match the 50 manifest IDs in exact order")

    requirement_statuses = _approved_requirement_statuses(index)
    annex_header_present = "These are accepted in MASTER v1.4 and carried here" in index
    indexed_decisions = set(re.findall(r"^### (DC-\d{2})\b", index, re.MULTILINE))
    if not annex_header_present:
        problems.append("adopted index no longer identifies Annex H decision constraints as inherited accepted")
    if not ACCEPTED_INHERITED_DECISIONS.issubset(indexed_decisions):
        problems.append("one or more accepted inherited DC anchors are missing from the adopted index")

    targets: list[tuple[str, str]] = []
    target_names: list[str] = []
    for position, heading in enumerate(heading_matches):
        case_id = heading.group(1)
        end = (
            heading_matches[position + 1].start()
            if position + 1 < len(heading_matches)
            else draft.find("\n## Adoption and run gates", heading.end())
        )
        if end < 0:
            end = len(draft)
        block = draft[heading.start() : end]

        anchor_matches = re.findall(r"^\*\*Approved anchor:\*\* ([^\n]+)$", block, re.MULTILINE)
        if len(anchor_matches) != 1:
            problems.append(f"{case_id} must contain exactly one Approved anchor field")
            continue
        anchor = anchor_matches[0]
        for reference in REQUIREMENT_ID_RE.findall(anchor):
            requirement_id = reference.upper()
            status = requirement_statuses.get(requirement_id)
            if status is None:
                problems.append(f"{case_id} uses unknown requirement anchor {requirement_id}")
                continue
            status_lower = status.lower()
            if not status_lower.startswith("approved") or any(
                marker in status_lower for marker in ("proposed", "deferred", "unresolved")
            ):
                problems.append(f"{case_id} uses non-approved requirement anchor {requirement_id}: {status}")
        for decision_id in DECISION_ID_RE.findall(anchor):
            if decision_id not in ACCEPTED_INHERITED_DECISIONS:
                problems.append(f"{case_id} uses non-accepted inherited decision anchor {decision_id}")
        package_matches = re.findall(
            r"^- Package: " + re.escape(BACKTICK) + r"([^" + re.escape(BACKTICK) + r"]+)" + re.escape(BACKTICK) + r"$",
            block,
            re.MULTILINE,
        )
        test_matches = re.findall(
            r"^- Test function: " + re.escape(BACKTICK) + r"([^" + re.escape(BACKTICK) + r"]+)" + re.escape(BACKTICK) + r"$",
            block,
            re.MULTILINE,
        )
        if len(package_matches) != 1 or len(test_matches) != 1:
            problems.append(f"{case_id} must have exactly one proposed package and test target")
            continue
        package, test_name = package_matches[0], test_matches[0]
        if not package.startswith("./") or re.fullmatch(r"TestP0[A-Za-z0-9]+", test_name) is None:
            problems.append(f"{case_id} has a malformed proposed test target")
        targets.append((package, test_name))
        target_names.append(test_name)

    if len(set(targets)) != len(targets) or len(set(target_names)) != len(target_names):
        problems.append("proposed package/test targets must be unique across all cases")
    if len(targets) != 50:
        problems.append(f"expected 50 proposed test targets, found {len(targets)}")
    if "not adopted" not in draft.lower() or "not implemented or registered" not in draft.lower():
        problems.append("draft must keep owner adoption and test registration explicitly open")
    if "No mapped P0 suite was run" not in draft:
        problems.append("draft must state that the mapped P0 suite has not been run")
    return problems


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=ROOT, help="repository root")
    args = parser.parse_args()
    problems = validate(args.root)
    if problems:
        for problem in problems:
            print(f"P0 oracle/test draft verification failed: {problem}", file=sys.stderr)
        return 1
    print(
        "P0 oracle/test draft verified: 50 manifest IDs/order, frozen digest, unique proposed targets, "
        "approved anchors, and NOT_TESTED/unadopted boundaries. Mapped tests executed: 0."
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
