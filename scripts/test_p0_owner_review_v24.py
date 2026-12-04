from __future__ import annotations

import json
import shutil
import tempfile
import unittest
from pathlib import Path

from scripts import prepare_p0_owner_review_v15 as v15
from scripts import prepare_p0_owner_review_v24 as preparer
from scripts import verify_p0_owner_review_v24 as verifier

REPO_ROOT = Path(__file__).resolve().parents[1]


class P0OwnerReviewV24Tests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory(prefix="bhg-p0-v24-")
        self.root = Path(self.temp.name)
        shutil.copytree(REPO_ROOT / "docs" / "evidence" / "p0", self.root / "docs" / "evidence" / "p0")
        shutil.copytree(REPO_ROOT / "fixtures", self.root / "fixtures")
        for relative in v15.SPECS:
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

    def test_exact_v24_packet_verifies_without_running_mapped_suite(self) -> None:
        self.assertEqual([], verifier.verify(REPO_ROOT))

    def test_generator_reproduces_only_successor_artifacts(self) -> None:
        generated = preparer.build_outputs(REPO_ROOT, validate_parent=False)
        self.assertEqual({preparer.OVERLAY, preparer.CANDIDATE, preparer.PACKET}, set(generated))
        for relative, raw in generated.items():
            self.assertEqual(raw, (REPO_ROOT / relative).read_bytes(), relative)

    def test_test_source_or_record_digest_tampering_is_rejected(self) -> None:
        path = self.root / preparer.OVERLAY
        original = path.read_bytes()
        overlay = json.loads(original.decode("utf-8"))
        overlay["row"]["existing_supporting_behavior_test"]["source_sha256"] = "0" * 64
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any(preparer.OVERLAY in issue for issue in verifier.verify(self.root, validate_parent=False)))

        path.write_bytes(original)
        overlay = json.loads(original.decode("utf-8"))
        overlay["row"]["existing_supporting_behavior_test"]["engineering_run_record"]["record_sha256"] = "f" * 64
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any(preparer.OVERLAY in issue for issue in verifier.verify(self.root, validate_parent=False)))

    def test_direct_anchor_cannot_be_promoted(self) -> None:
        path = self.root / preparer.OVERLAY
        overlay = json.loads(path.read_text(encoding="utf-8"))
        overlay["row"]["approved_anchor_ids"].append("R-015")
        overlay["coverage"]["approved_anchor_ids"].append("R-015")
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        issues = verifier.verify(self.root, validate_parent=False)
        self.assertTrue(any("frozen direct-anchor state" in issue or "exact pinned inputs" in issue for issue in issues), issues)

    def test_privacy_row_cannot_acquire_nondirect_anchor(self) -> None:
        path = self.root / preparer.v23.v22.MATRIX
        original = path.read_bytes()
        for anchor in ("R-002", "R-033"):
            with self.subTest(anchor=anchor):
                matrix = json.loads(original.decode("utf-8"))
                privacy = next(row for row in matrix["rows"] if row["case_id"] == "P0-PRIVACY-001")
                self.assertEqual([], privacy["approved_anchor_ids"])
                privacy["approved_anchor_ids"] = [anchor]
                path.write_text(json.dumps(matrix, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")

                issues = verifier.verify(self.root, validate_parent=False)
                self.assertTrue(any("matrix" in issue.lower() or "pinned inputs" in issue.lower() for issue in issues), issues)
        path.write_bytes(original)

    def test_changed_candidate_baseline_digests_are_rejected(self) -> None:
        path = self.root / preparer.CANDIDATE
        original = path.read_bytes()
        for field in ("manifest_sha256", "requirement_index_sha256"):
            with self.subTest(field=field):
                candidate = json.loads(original.decode("utf-8"))
                candidate["baseline"][field] = "0" * 64
                path.write_text(json.dumps(candidate, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
                issues = verifier.verify(self.root, validate_parent=False)
                self.assertTrue(any("protected baseline" in issue or "exact pinned inputs" in issue for issue in issues), issues)
        path.write_bytes(original)

    def test_single_manifest_case_status_promotion_is_rejected(self) -> None:
        path = self.root / preparer.v23.v22.MANIFEST
        manifest = json.loads(path.read_text(encoding="utf-8"))
        privacy = next(case for case in manifest["cases"] if case["case_id"] == "P0-PRIVACY-001")
        self.assertEqual("NOT_TESTED", privacy["status"])
        privacy["status"] = "PASS"
        path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")

        issues = verifier.verify(self.root, validate_parent=False)
        self.assertTrue(any("manifest" in issue.lower() or "status" in issue.lower() for issue in issues), issues)

    def test_manifest_owner_choices_or_oracle_mutations_are_rejected(self) -> None:
        mutations = (
            (preparer.v23.v22.MANIFEST, "manifest"),
            (preparer.v23.v22.OWNER_CHOICES, "owner"),
            (preparer.v23.v22.ORACLE, "oracle"),
            (preparer.v23.v22.INDEX, "adopted index"),
        )
        for relative, expected in mutations:
            with self.subTest(relative=relative):
                path = self.root / relative
                original = path.read_bytes()
                try:
                    path.write_bytes(original + b"\nchanged\n")
                    issues = verifier.verify(self.root, validate_parent=False)
                finally:
                    path.write_bytes(original)
                self.assertTrue(
                    any(expected in issue.lower() or "review input is missing or invalid" in issue.lower() for issue in issues),
                    issues,
                )

    def test_registration_execution_and_adoption_claims_are_rejected(self) -> None:
        path = self.root / preparer.OVERLAY
        overlay = json.loads(path.read_text(encoding="utf-8"))
        overlay["coverage"]["targets_registered"] = 1
        overlay["execution_boundary"]["mapped_suite_executed"] = True
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any("packet-preparation boundary" in issue for issue in verifier.verify(self.root, validate_parent=False)))

        path.write_bytes((REPO_ROOT / preparer.OVERLAY).read_bytes())
        candidate_path = self.root / preparer.CANDIDATE
        original = candidate_path.read_bytes()
        candidate = json.loads(original.decode("utf-8"))
        candidate["current_owner_action"]["state"] = "OWNER_ADOPTED"
        candidate_path.write_text(json.dumps(candidate, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        try:
            issues = verifier.verify(self.root, validate_parent=False)
        finally:
            candidate_path.write_bytes(original)
        self.assertTrue(any("exact-digest adoption remains open" in issue for issue in issues), issues)


if __name__ == "__main__":
    unittest.main()
