from __future__ import annotations

import json
import shutil
import tempfile
import unittest
from pathlib import Path

from scripts import prepare_p0_owner_review_v24 as v24
from scripts import prepare_p0_owner_review_v25 as preparer
from scripts import test_p0_owner_review_v24 as v24_tests
from scripts import verify_p0_owner_review_v25 as verifier

REPO_ROOT = Path(__file__).resolve().parents[1]


class P0OwnerReviewV25Tests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory(prefix="bhg-p0-v25-")
        self.root = Path(self.temp.name)
        shutil.copytree(REPO_ROOT / "docs" / "evidence" / "p0", self.root / "docs" / "evidence" / "p0")
        shutil.copytree(REPO_ROOT / "fixtures", self.root / "fixtures")
        for relative in v24_tests.v15.SPECS:
            source, destination = REPO_ROOT / relative, self.root / relative
            destination.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(source, destination)
        workbench = Path("apps/commitments/src/Workbench.tsx")
        destination = self.root / workbench
        destination.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(REPO_ROOT / workbench, destination)
        for relative, raw in preparer.build_outputs(REPO_ROOT, validate_parent=False).items():
            path = self.root / relative
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(raw)

    def tearDown(self) -> None:
        self.temp.cleanup()

    def test_exact_v25_packet_verifies_without_running_mapped_suite(self) -> None:
        self.assertEqual([], verifier.verify(REPO_ROOT))

    def test_generator_reproduces_only_successor_artifacts(self) -> None:
        generated = preparer.build_outputs(REPO_ROOT, validate_parent=False)
        self.assertEqual({preparer.OVERLAY, preparer.CANDIDATE, preparer.PACKET}, set(generated))
        for relative, raw in generated.items():
            self.assertEqual(raw, (REPO_ROOT / relative).read_bytes(), relative)

    def test_source_digest_or_behavior_reference_tampering_is_rejected(self) -> None:
        path = self.root / preparer.OVERLAY
        original = path.read_bytes()
        overlay = json.loads(original.decode("utf-8"))
        overlay["row"]["supporting_behavior_test"]["source_sha256"] = "0" * 64
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any(preparer.OVERLAY in issue for issue in verifier.verify(self.root, validate_parent=False)))

        path.write_bytes(original)
        overlay = json.loads(original.decode("utf-8"))
        overlay["row"]["supporting_behavior_test"]["required_behavior_markers"].remove(
            "NewSyntheticUnknownDraftReconcilerForIntegrationTest"
        )
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any(preparer.OVERLAY in issue for issue in verifier.verify(self.root, validate_parent=False)))

    def test_only_frozen_approved_anchors_can_be_referenced(self) -> None:
        path = self.root / preparer.OVERLAY
        original = path.read_bytes()
        overlay = json.loads(original.decode("utf-8"))
        overlay["row"]["approved_anchor_ids"].append("R-015")
        overlay["coverage"]["approved_anchor_ids"].append("R-015")
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        issues = verifier.verify(self.root, validate_parent=False)
        self.assertTrue(any("anchors" in issue.lower() or "exact pinned inputs" in issue.lower() for issue in issues), issues)

        path.write_bytes(original)
        overlay = json.loads(original.decode("utf-8"))
        overlay["row"]["approved_anchor_ids"] = ["R-005"]
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        issues = verifier.verify(self.root, validate_parent=False)
        self.assertTrue(any("anchors" in issue.lower() or "exact pinned inputs" in issue.lower() for issue in issues), issues)

    def test_manifest_index_oracle_and_owner_choices_are_protected(self) -> None:
        protected = (
            (v24.v23.v22.MANIFEST, "manifest"),
            (v24.v23.v22.INDEX, "index"),
            (v24.v23.v22.ORACLE, "oracle"),
            (v24.v23.v22.OWNER_CHOICES, "owner choices"),
        )
        for relative, expected in protected:
            with self.subTest(relative=relative):
                path = self.root / relative
                original = path.read_bytes()
                try:
                    # A trailing newline is valid JSON whitespace for the
                    # frozen manifest while still changing its exact digest.
                    path.write_bytes(original + b"\n")
                    issues = verifier.verify(self.root, validate_parent=False)
                finally:
                    path.write_bytes(original)
                self.assertTrue(any(expected in issue.lower() for issue in issues), issues)

    def test_registration_execution_and_owner_adoption_mutations_are_rejected(self) -> None:
        path = self.root / preparer.OVERLAY
        original = path.read_bytes()
        overlay = json.loads(original.decode("utf-8"))
        overlay["coverage"]["targets_registered"] = 1
        overlay["execution_boundary"]["mapped_suite_executed"] = True
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        issues = verifier.verify(self.root, validate_parent=False)
        self.assertTrue(any("execution boundary" in issue or "exact pinned inputs" in issue for issue in issues), issues)

        path.write_bytes(original)
        candidate_path = self.root / preparer.CANDIDATE
        candidate_original = candidate_path.read_bytes()
        candidate = json.loads(candidate_original.decode("utf-8"))
        candidate["current_owner_action"]["state"] = "OWNER_ADOPTED"
        candidate_path.write_text(json.dumps(candidate, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        try:
            issues = verifier.verify(self.root, validate_parent=False)
        finally:
            candidate_path.write_bytes(candidate_original)
        self.assertTrue(any("adoption remains open" in issue.lower() or "exact pinned inputs" in issue.lower() for issue in issues), issues)


if __name__ == "__main__":
    unittest.main()
