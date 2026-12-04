from __future__ import annotations

import json
import shutil
import tempfile
import unittest
from pathlib import Path

from scripts import prepare_p0_owner_review_v15 as v15
from scripts import prepare_p0_owner_review_v23 as preparer
from scripts import verify_p0_owner_review_v23 as verifier

REPO_ROOT = Path(__file__).resolve().parents[1]


class P0OwnerReviewV23Tests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory(prefix="bhg-p0-v23-")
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
        for relative, raw in preparer.build_outputs(REPO_ROOT).items():
            path = self.root / relative
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(raw)

    def tearDown(self) -> None:
        self.temp.cleanup()

    def test_exact_v23_packet_verifies_without_running_mapped_suite(self) -> None:
        self.assertEqual([], verifier.verify(REPO_ROOT))

    def test_generator_reproduces_only_successor_artifacts(self) -> None:
        generated = preparer.build_outputs(REPO_ROOT)
        self.assertEqual({preparer.OVERLAY, preparer.CANDIDATE, preparer.PACKET}, set(generated))
        for relative, raw in generated.items():
            self.assertEqual(raw, (REPO_ROOT / relative).read_bytes(), relative)

    def test_new_target_digest_tampering_is_rejected(self) -> None:
        path = self.root / preparer.OVERLAY
        overlay = json.loads(path.read_text(encoding="utf-8"))
        overlay["row"]["joined_byte_behavior_tests"][1]["source_sha256"] = "0" * 64
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any(preparer.OVERLAY in issue for issue in verifier.verify(self.root)))

    def test_unapproved_anchor_is_rejected(self) -> None:
        path = self.root / preparer.OVERLAY
        overlay = json.loads(path.read_text(encoding="utf-8"))
        overlay["row"]["approved_anchor_ids"].append("R-013")
        overlay["coverage"]["approved_anchor_ids"].append("R-013")
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any("unapproved or additional anchor" in issue for issue in verifier.verify(self.root)))

    def test_manifest_owner_choice_and_oracle_mutations_are_rejected(self) -> None:
        mutations = (
            (preparer.v22.MANIFEST, lambda value: value["cases"][0].update(status="PASS"), "manifest"),
            (preparer.v22.OWNER_CHOICES, None, "owner"),
            (preparer.v22.ORACLE, None, "oracle"),
        )
        for relative, mutate, expected in mutations:
            with self.subTest(relative=relative):
                path = self.root / relative
                if mutate is None:
                    path.write_bytes(path.read_bytes() + b"\nchanged\n")
                else:
                    value = json.loads(path.read_text(encoding="utf-8"))
                    mutate(value)
                    path.write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
                issues = verifier.verify(self.root)
                self.assertTrue(any(expected in issue.lower() for issue in issues), issues)
                shutil.copyfile(REPO_ROOT / relative, path)

    def test_target_registration_or_mapped_execution_claim_is_rejected(self) -> None:
        path = self.root / preparer.OVERLAY
        overlay = json.loads(path.read_text(encoding="utf-8"))
        overlay["coverage"]["targets_registered"] = 1
        overlay["execution_boundary"]["mapped_suite_executed"] = True
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        issues = verifier.verify(self.root)
        self.assertTrue(any("preparation-only" in issue for issue in issues), issues)


if __name__ == "__main__":
    unittest.main()
