from __future__ import annotations

import argparse
import json
import re
import sys
from pathlib import Path
from typing import Any


REQUIRED_STAGES = (
    "go-module-diff",
    "p0-candidate-integrity",
    "go-all-packages",
    "owner-workflow-recovery",
    "synthetic-source-and-unknown-recovery",
    "synthetic-amendment-invalidation",
    "synthetic-webauthn-approval",
    "mcp-stdio-integration",
    "windows-appcontainer-package-integration",
    "go-vet",
    "go-build",
    "npm-ci",
    "commitments-ui-tests",
    "continuity-ui-tests",
    "embedded-ui-build",
    "text-integrity",
    "text-integrity-unit-tests",
)

REQUIRED_PASS_SYMBOLS = {
    "owner-workflow-recovery": (
        "TestServiceRuntimeCompletesAndRecoversProtectedSyntheticAction",
    ),
    "synthetic-source-and-unknown-recovery": (
        "TestSyntheticSourceDraftReviewPersistsAcrossLedgerReopen",
        "TestSyntheticSourceToResultWorkflowPersistsAndRecovers",
        "TestSyntheticSourceToUnknownRecoveryAfterRestart",
        "TestSyntheticFaultInjection_WatchAmendmentCorrectedDraftLostReplyRecovery",
    ),
    "synthetic-amendment-invalidation": (
        "TestSyntheticApprovedDraftIsInvalidatedByAmendmentBeforeFreshResult",
        "TestSyntheticV1FourHundredApprovalIsRefusedBeforeTransportAfterV2NinetyRateAmendment",
        "TestPayPalQualificationEvidenceBlocksMissingStaleMismatchedAndUnknown",
        "TestPayPalQualificationEvidenceRequiresCreateAndSameIDReadback",
        "TestListRunsUnreadableNewerReportBlocksOlderCandidate",
        "TestPayPalDraftQualificationGuardFailsClosedBeforeTransport",
        "TestPayPalSandboxQualificationRunsBoundedBaselineAndKeepsReceiptRedacted",
        "TestQualificationBlockPreservesApprovalAndDoesNotReplayAfterReopen",
        "TestQualificationBlockOutcomePersistenceFailureIsReturned",
        "TestPayPalFirstPartyCompositeSellerBindingIsOperationScopedAndFailsClosed",
        "TestPayPalCreateTopLevelHrefResponseUsesExactReadbackContract",
        "TestPayPalCreateLinkOnlyRejectsMalformedOrAmbiguousSelfLinksWithoutRetry",
        "TestSyntheticDraftApprovalRequiresExactConfirmationBeforeReadingDraft",
        "TestExactActionApprovalReadinessAPIIsOperationBoundAndReadOnly",
        "TestExactActionApprovalReadinessAPIRequiresOwnerAuthorizationBeforeReading",
        "TestRecurringDateStartMarkerAndStalePriorDate",
    ),
    "synthetic-webauthn-approval": (
        "TestSyntheticDraftApprovalStopsBeforeChallengeWithoutFourQualifiedPrerequisites",
        "TestSyntheticDraftApprovalUsesServiceWebAuthnManager",
    ),
    "mcp-stdio-integration": (
        "TestMCPCommandStdioIntegration",
    ),
}


def _unique_object(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    value: dict[str, Any] = {}
    for key, item in pairs:
        if key in value:
            raise ValueError(f"duplicate JSON property: {key}")
        value[key] = item
    return value


def load_summary(path: Path) -> dict[str, Any]:
    raw = path.read_text(encoding="utf-8-sig")
    value = json.loads(raw, object_pairs_hook=_unique_object)
    if not isinstance(value, dict):
        raise ValueError("combined summary must be a JSON object")
    return value


def validate_summary(summary: dict[str, Any], expected_revision: str) -> list[str]:
    problems: list[str] = []
    if summary.get("schema_version") != "bhg.combined-suite.v1":
        problems.append("combined summary schema is missing or unsupported")
    if not re.fullmatch(r"[0-9a-f]{40}", expected_revision):
        problems.append("expected revision must be a full lowercase 40-character Git SHA")
    if summary.get("candidate_revision") != expected_revision:
        problems.append("combined summary candidate revision does not match the package revision")
    if summary.get("end_revision") != expected_revision:
        problems.append("combined suite revision changed before the end of the run")
    if summary.get("start_clean") is not True:
        problems.append("combined suite did not start from a clean worktree")
    if summary.get("end_clean") is not True or summary.get("end_status") != []:
        problems.append("combined suite did not end with a clean worktree")
    if summary.get("complete") is not True:
        problems.append("combined suite is incomplete")
    if summary.get("package_authorized") is not True:
        problems.append("combined suite did not authorize packaging")
    if type(summary.get("failed_stage_count")) is not int or summary.get("failed_stage_count") != 0:
        problems.append("combined suite reports failed stages")
    if any(
        type(summary.get(field)) is not int or summary.get(field) != 0
        for field in ("provider_calls", "provider_writes")
    ):
        problems.append("combined suite summary includes provider calls or writes")
    if summary.get("expected_stages") != list(REQUIRED_STAGES):
        problems.append("combined summary expected-stage list differs from the required suite")

    stages = summary.get("stages")
    if not isinstance(stages, list):
        problems.append("combined summary has no completed stage list")
        return problems
    names = [stage.get("name") if isinstance(stage, dict) else None for stage in stages]
    if names != list(REQUIRED_STAGES):
        problems.append("combined summary stage list is missing, duplicated, reordered, or unexpected")
    for stage in stages:
        if not isinstance(stage, dict) or type(stage.get("exit_code")) is not int or stage.get("exit_code") != 0:
            name = stage.get("name", "<unknown>") if isinstance(stage, dict) else "<invalid>"
            problems.append(f"required stage did not exit zero: {name}")
        if not isinstance(stage, dict) or not isinstance(stage.get("name"), str):
            continue
        name = stage["name"]
        expected_passes = list(REQUIRED_PASS_SYMBOLS.get(name, ()))
        if stage.get("required_pass_symbols") != expected_passes:
            problems.append(f"required PASS symbol declaration differs for stage: {name}")
        if stage.get("required_passed_symbols") != expected_passes:
            problems.append(f"required tests did not all emit PASS for stage: {name}")
        if stage.get("required_missing_symbols") != [] or stage.get("required_skipped_symbols") != []:
            problems.append(f"required tests are missing or skipped for stage: {name}")
    return problems


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Fail-closed combined-suite package authorization")
    parser.add_argument("--summary", required=True, type=Path)
    parser.add_argument("--expected-revision", required=True)
    args = parser.parse_args(argv)
    try:
        summary = load_summary(args.summary)
    except (OSError, UnicodeDecodeError, json.JSONDecodeError, ValueError) as error:
        print(f"FAIL: combined suite summary cannot authorize packaging: {error}", file=sys.stderr)
        return 1
    problems = validate_summary(summary, args.expected_revision)
    if problems:
        for problem in problems:
            print(f"FAIL: {problem}", file=sys.stderr)
        return 1
    print(f"PASS: complete zero-failure combined suite authorizes package revision {args.expected_revision}.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
