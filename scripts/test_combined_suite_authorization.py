from __future__ import annotations

import copy
import json
import subprocess
import sys
import unittest
from pathlib import Path

from scripts import verify_combined_suite_authorization as verifier


REVISION = "42f1a2ea53c5164473d3503f4aa9e4b27d0772e2"


def passing_summary() -> dict:
    return {
        "schema_version": "bhg.combined-suite.v1",
        "candidate_revision": REVISION,
        "end_revision": REVISION,
        "start_clean": True,
        "end_clean": True,
        "end_status": [],
        "complete": True,
        "package_authorized": True,
        "failed_stage_count": 0,
        "provider_calls": 0,
        "provider_writes": 0,
        "expected_stages": list(verifier.REQUIRED_STAGES),
        "stages": [
            {
                "name": name,
                "exit_code": 0,
                "required_pass_symbols": list(verifier.REQUIRED_PASS_SYMBOLS.get(name, ())),
                "required_passed_symbols": list(verifier.REQUIRED_PASS_SYMBOLS.get(name, ())),
                "required_missing_symbols": [],
                "required_skipped_symbols": [],
            }
            for name in verifier.REQUIRED_STAGES
        ],
    }


class CombinedSuiteAuthorizationTests(unittest.TestCase):
    def test_runner_and_authorization_verifier_share_the_current_required_test_names(self) -> None:
        runner = Path(__file__).resolve().parent / "run-combined-suite.ps1"
        source = runner.read_text(encoding="utf-8")
        for symbols in verifier.REQUIRED_PASS_SYMBOLS.values():
            for symbol in symbols:
                with self.subTest(symbol=symbol):
                    self.assertIn(symbol, source)
        self.assertNotIn("TestSyntheticDraftReviewPersistsAcrossLedgerReopen", source)

    def test_release_runner_discovers_the_full_continuity_test_suite_once(self) -> None:
        runner = Path(__file__).resolve().parent / "run-combined-suite.ps1"
        source = runner.read_text(encoding="utf-8")
        package = json.loads((runner.parent.parent / "apps" / "continuity" / "package.json").read_text(encoding="utf-8"))
        self.assertIn("continuity-ui-tests", verifier.REQUIRED_STAGES)
        self.assertIn("npm.cmd test --workspace @bhg/continuity", source)
        self.assertEqual(package["scripts"]["test"], "node --experimental-strip-types --test --test-concurrency=1")
        for split_stage in ("continuity-route-tests", "continuity-packet-tests", "continuity-temporal-tests", "continuity-workbench-tests"):
            with self.subTest(split_stage=split_stage):
                self.assertNotIn(split_stage, source)
                self.assertNotIn(split_stage, verifier.REQUIRED_STAGES)

    def test_complete_clean_zero_failure_summary_authorizes_matching_revision(self) -> None:
        self.assertEqual([], verifier.validate_summary(passing_summary(), REVISION))

    def test_missing_or_incomplete_stages_cannot_authorize(self) -> None:
        summary = passing_summary()
        summary["stages"] = summary["stages"][:-1]
        summary["complete"] = False
        problems = verifier.validate_summary(summary, REVISION)
        self.assertTrue(any("incomplete" in item for item in problems), problems)
        self.assertTrue(any("stage list" in item for item in problems), problems)

    def test_failed_stage_cannot_authorize(self) -> None:
        summary = passing_summary()
        summary["stages"][3]["exit_code"] = 5
        summary["failed_stage_count"] = 1
        summary["package_authorized"] = False
        problems = verifier.validate_summary(summary, REVISION)
        self.assertTrue(any("failed stages" in item for item in problems), problems)
        self.assertTrue(any("did not exit zero" in item for item in problems), problems)

    def test_missing_required_pass_cannot_authorize(self) -> None:
        summary = passing_summary()
        stage = summary["stages"][summary["expected_stages"].index("synthetic-amendment-invalidation")]
        stage["required_passed_symbols"].pop()
        stage["required_missing_symbols"] = ["TestSyntheticApprovedDraftIsInvalidatedByAmendmentBeforeFreshResult"]
        problems = verifier.validate_summary(summary, REVISION)
        self.assertTrue(any("did not all emit PASS" in item for item in problems), problems)
        self.assertTrue(any("missing or skipped" in item for item in problems), problems)

    def test_skipped_required_test_cannot_authorize(self) -> None:
        summary = passing_summary()
        stage = summary["stages"][summary["expected_stages"].index("synthetic-webauthn-approval")]
        stage["required_passed_symbols"].pop()
        stage["required_skipped_symbols"] = ["TestSyntheticDraftApprovalUsesServiceWebAuthnManager"]
        problems = verifier.validate_summary(summary, REVISION)
        self.assertTrue(any("did not all emit PASS" in item for item in problems), problems)
        self.assertTrue(any("missing or skipped" in item for item in problems), problems)

    def test_dirty_or_wrong_revision_cannot_authorize(self) -> None:
        summary = passing_summary()
        summary["end_clean"] = False
        summary["end_status"] = [" M apps/commitments/src/Workbench.tsx"]
        problems = verifier.validate_summary(summary, "0" * 40)
        self.assertTrue(any("revision" in item for item in problems), problems)
        self.assertTrue(any("clean worktree" in item for item in problems), problems)

    def test_revision_change_during_suite_cannot_authorize(self) -> None:
        summary = passing_summary()
        summary["end_revision"] = "0" * 40
        problems = verifier.validate_summary(summary, REVISION)
        self.assertTrue(any("changed before the end" in item for item in problems), problems)

    def test_provider_write_or_legacy_summary_cannot_authorize(self) -> None:
        summary = passing_summary()
        summary["provider_writes"] = 1
        problems = verifier.validate_summary(summary, REVISION)
        self.assertTrue(any("provider calls or writes" in item for item in problems), problems)

        legacy = copy.deepcopy(summary)
        legacy.pop("schema_version")
        problems = verifier.validate_summary(legacy, REVISION)
        self.assertTrue(any("schema is missing" in item for item in problems), problems)

    @unittest.skipUnless(sys.platform == "win32", "spawns powershell.exe to exercise the Windows MSIX builder")
    def test_private_candidate_builder_requires_the_exact_suite_gate(self) -> None:
        builder = Path(__file__).resolve().parent / "build-windows-msix.ps1"
        source = builder.read_text(encoding="utf-8")
        self.assertIn("CN=BHG Private Local Candidate", source)
        self.assertIn("-RequireCombinedSuiteAuthorization", source)
        self.assertIn("verify_combined_suite_authorization.py", source)

        quoted_builder = str(builder).replace("'", "''")
        command = (
            f"try {{ & '{quoted_builder}' -Publisher 'CN=BHG Private Local Candidate'; "
            "throw 'private package was not rejected' } catch { "
            "if ($_.Exception.Message -like '*Private Local Candidate packages require an exact passing combined-suite summary*') { exit 0 }; "
            "Write-Error $_; exit 1 }"
        )
        result = subprocess.run(
            ["powershell.exe", "-NoProfile", "-Command", command],
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
            check=False,
        )
        self.assertEqual(0, result.returncode, result.stdout)


if __name__ == "__main__":
    unittest.main()
