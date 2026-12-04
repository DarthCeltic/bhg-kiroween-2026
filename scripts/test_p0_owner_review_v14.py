from __future__ import annotations

import json
import shutil
import tempfile
import unittest
from pathlib import Path

from scripts import prepare_p0_owner_review_v14 as preparer
from scripts import verify_p0_owner_review_v14 as verifier


REPO_ROOT = Path(__file__).resolve().parents[1]


class P0OwnerReviewV14Tests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory(prefix="bhg-p0-v14-")
        self.root = Path(self.temp.name)
        shutil.copytree(REPO_ROOT / "docs" / "evidence" / "p0", self.root / "docs" / "evidence" / "p0")
        shutil.copytree(REPO_ROOT / "fixtures", self.root / "fixtures")
        workbench = self.root / "apps" / "commitments" / "src" / "Workbench.tsx"
        workbench.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(REPO_ROOT / "apps" / "commitments" / "src" / "Workbench.tsx", workbench)

    def tearDown(self) -> None:
        self.temp.cleanup()

    def test_exact_v14_packet_verifies(self) -> None:
        self.assertEqual([], verifier.verify(self.root, check_workbench=False))

    def test_generator_reproduces_the_exact_six_bound_artifacts(self) -> None:
        source_paths = (
            preparer.V13_CANDIDATE_PATH,
            preparer.V13_PACKET_PATH,
            preparer.V13_MATRIX_PATH,
            preparer.V12_ORACLE_PATH,
            preparer.V11_TEST_MAP_PATH,
            preparer.MANIFEST_PATH,
            preparer.INDEX_PATH,
            preparer.OWNER_CHOICES_PATH,
        )
        build_root = self.root / "regenerate"
        for relative in source_paths:
            destination = build_root / relative
            destination.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(REPO_ROOT / relative, destination)
        generated = preparer.build_outputs(build_root)
        self.assertEqual(6, len(generated))
        for relative, data in generated.items():
            self.assertEqual(data, (REPO_ROOT / relative).read_bytes(), relative)

    def test_changed_oracle_target_digest_fails(self) -> None:
        path = self.root / verifier.ORACLE
        path.write_text(path.read_text(encoding="utf-8").replace(
            "- Package: `./internal/experience/api`",
            "- Package: `./internal/execution`",
            1,
        ), encoding="utf-8")
        problems = verifier.verify(self.root)
        self.assertTrue(any("source artifact digest differs" in problem for problem in problems), problems)

    def test_changed_frozen_manifest_fails(self) -> None:
        path = self.root / verifier.MANIFEST
        manifest = json.loads(path.read_text(encoding="utf-8"))
        manifest["cases"][0]["status"] = "PASS"
        path.write_text(json.dumps(manifest), encoding="utf-8")
        problems = verifier.verify(self.root)
        self.assertTrue(any("protected input digest differs" in problem for problem in problems), problems)
        self.assertTrue(any("case status changed" in problem for problem in problems), problems)

    def test_candidate_tamper_breaks_packet_digest_binding(self) -> None:
        path = self.root / verifier.CANDIDATE
        candidate = json.loads(path.read_text(encoding="utf-8"))
        candidate["status"] = "adopted"
        path.write_text(json.dumps(candidate), encoding="utf-8")
        problems = verifier.verify(self.root)
        self.assertTrue(any("Candidate SHA-256" in problem for problem in problems), problems)
        self.assertTrue(any("draft-only status" in problem for problem in problems), problems)

    def test_owner_adoption_and_mapped_execution_remain_open(self) -> None:
        candidate = json.loads((self.root / verifier.CANDIDATE).read_text(encoding="utf-8"))
        matrix = json.loads((self.root / verifier.MATRIX).read_text(encoding="utf-8"))
        self.assertEqual("OPEN_NOT_ADOPTED", candidate["owner_review_boundary"]["status"])
        self.assertEqual("OPEN_OWNER_ACTION", candidate["owner_review_boundary"]["p0_packet_adoption"])
        self.assertEqual("NOT_REVIEWED", candidate["owner_review_boundary"]["model_oracle_adoption"])
        self.assertEqual({"NOT_TESTED": 50}, matrix["execution_boundary"]["case_statuses"])
        self.assertFalse(matrix["execution_boundary"]["mapped_suite_executed"])
        self.assertFalse(matrix["execution_boundary"]["mapped_tests_registered"])
        self.assertFalse(matrix["execution_boundary"]["provider_calls_made"])

    def test_workbench_stays_bound_to_v14_and_engineering_first(self) -> None:
        workbench = self.root / "apps" / "commitments" / "src" / "Workbench.tsx"
        text = workbench.read_text(encoding="utf-8").replace(
            "161a5806b3396fa42119b0491b4f4774b0649f4648ef8a64e3f26caa40999a4f",
            "0" * 64,
            1,
        )
        workbench.write_text(text, encoding="utf-8")
        problems = verifier.verify(self.root)
        self.assertTrue(any("exact v1.4 packet digest" in problem for problem in problems), problems)
        self.assertTrue(any("exact v1.4 candidate digest" in problem for problem in problems), problems)

    def test_package_target_mismatch_between_oracle_and_map_fails(self) -> None:
        path = self.root / verifier.TEST_MAP
        text = path.read_text(encoding="utf-8")
        text = text.replace(
            "| P0-APPROVAL-007 | `./internal/experience/api` |",
            "| P0-APPROVAL-007 | `./internal/execution` |",
            1,
        )
        path.write_text(text, encoding="utf-8")
        problems = verifier.verify(self.root)
        self.assertTrue(any("source artifact digest differs" in problem for problem in problems), problems)
        self.assertTrue(any("APPROVAL-007 test-map package/function/focus" in problem for problem in problems), problems)


if __name__ == "__main__":
    unittest.main()
