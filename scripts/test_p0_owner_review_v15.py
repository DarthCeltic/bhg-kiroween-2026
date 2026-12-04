from __future__ import annotations

import json
import shutil
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from scripts import prepare_p0_owner_review_v15 as preparer
from scripts import verify_p0_owner_review_v15 as verifier

REPO_ROOT = Path(__file__).resolve().parents[1]


class P0OwnerReviewV15Tests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory(prefix="bhg-p0-v15-")
        self.root = Path(self.temp.name)
        shutil.copytree(REPO_ROOT / "docs" / "evidence" / "p0", self.root / "docs" / "evidence" / "p0")
        shutil.copytree(REPO_ROOT / "fixtures", self.root / "fixtures")
        for relative in preparer.SPECS:
            source, destination = REPO_ROOT / relative, self.root / relative
            destination.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(source, destination)

    def tearDown(self) -> None:
        self.temp.cleanup()

    def test_exact_v15_packet_verifies(self) -> None:
        self.assertEqual([], verifier.verify(self.root))

    def test_generator_reproduces_all_four_digest_bound_artifacts(self) -> None:
        generated = preparer.build_outputs(REPO_ROOT)
        self.assertEqual({preparer.ADD, preparer.MATRIX, preparer.CANDIDATE, preparer.PACKET}, set(generated))
        for relative, raw in generated.items():
            self.assertEqual(raw, (REPO_ROOT / relative).read_bytes(), relative)

    def test_contract_change_breaks_exact_digest_binding(self) -> None:
        path = self.root / verifier.prep.ADD
        data = json.loads(path.read_text(encoding="utf-8"))
        data["rows"][0]["independent_expected_result"] += " Changed."
        path.write_text(json.dumps(data, indent=2) + "\n", encoding="utf-8")
        problems = verifier.verify(self.root)
        self.assertTrue(any("artifact digest differs" in item or "gap-contract overlay binding differs" in item
                            for item in problems), problems)

    def test_missing_g_or_p_row_fails_closed(self) -> None:
        path = self.root / verifier.prep.ADD
        data = json.loads(path.read_text(encoding="utf-8"))
        data["rows"] = [row for row in data["rows"] if row["case_id"] != "P0-RECOVERY-007"]
        path.write_text(json.dumps(data, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any("each of the five G and twelve P rows exactly once" in item
                            for item in verifier.verify(self.root)))

    def test_current_spec_edits_do_not_rewrite_historical_v15_inputs(self) -> None:
        path = self.root / preparer.SPECS[0]
        path.write_text(path.read_text(encoding="utf-8") + "\n# unbound change\n", encoding="utf-8")
        self.assertEqual([], verifier.verify(self.root))

    def test_historical_spec_binding_fails_closed_when_git_input_differs(self) -> None:
        changed = verifier.historical_active_spec_digests()
        changed[preparer.SPECS[0]] = "0" * 64
        with mock.patch.object(verifier, "historical_active_spec_digests", return_value=changed):
            problems = verifier.verify(self.root)
        self.assertTrue(any("historical active-spec source digests differ" in item for item in problems), problems)

    def test_manifest_mutation_is_rejected(self) -> None:
        path = self.root / verifier.prep.MANIFEST
        manifest = json.loads(path.read_text(encoding="utf-8"))
        manifest["cases"][0]["status"] = "PASS"
        path.write_text(json.dumps(manifest), encoding="utf-8")
        problems = verifier.verify(self.root)
        self.assertTrue(any("protected input digest differs" in item for item in problems), problems)
        self.assertTrue(any("manifest case state changed" in item for item in problems), problems)

    def test_open_owner_choice_and_execution_boundary_are_preserved(self) -> None:
        candidate = json.loads((self.root / verifier.prep.CANDIDATE).read_text(encoding="utf-8"))
        matrix = json.loads((self.root / verifier.prep.MATRIX).read_text(encoding="utf-8"))
        review = json.loads((self.root / verifier.prep.ADD).read_text(encoding="utf-8"))
        self.assertEqual("OPEN_NOT_ADOPTED", candidate["owner_review_boundary"]["status"])
        self.assertEqual("OPEN_OWNER_ACTION", candidate["owner_review_boundary"]["p0_packet_adoption"])
        self.assertEqual("NOT_REVIEWED", candidate["owner_review_boundary"]["model_oracle_adoption"])
        self.assertEqual({"NOT_TESTED": 50}, matrix["execution_boundary"]["case_statuses"])
        self.assertFalse(matrix["execution_boundary"]["mapped_tests_registered"])
        self.assertFalse(matrix["execution_boundary"]["mapped_suite_executed"])
        self.assertFalse(review["scope"]["owner_choices_changed"])
        self.assertFalse(review["scope"]["provider_calls_made"])
        self.assertIn("PRIVACY-002-CHECKPOINT", {item["action_id"] for item in review["owner_actions"]})
        self.assertEqual(17, len(review["rows"]))
        self.assertTrue(all(row["synthetic_fixture"].startswith("synthetic-only ")
                            for row in review["rows"]))


if __name__ == "__main__":
    unittest.main()
