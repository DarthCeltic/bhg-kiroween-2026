from __future__ import annotations

import json
import shutil
import tempfile
import unittest
from pathlib import Path

from scripts import prepare_p0_owner_review_v19 as preparer
from scripts import prepare_p0_owner_review_v15 as v15
from scripts import verify_p0_owner_review_v19 as verifier

REPO_ROOT = Path(__file__).resolve().parents[1]


class P0OwnerReviewV19Tests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory(prefix="bhg-p0-v19-")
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

    def tearDown(self) -> None:
        self.temp.cleanup()

    def test_exact_v19_packet_verifies(self) -> None:
        self.assertEqual([], verifier.verify(REPO_ROOT))

    def test_generator_reproduces_only_three_v19_artifacts(self) -> None:
        generated = preparer.build_outputs(REPO_ROOT)
        self.assertEqual({preparer.OVERLAY, preparer.CANDIDATE, preparer.PACKET}, set(generated))
        for relative, raw in generated.items():
            self.assertEqual(raw, (REPO_ROOT / relative).read_bytes(), relative)

    def test_only_approved_anchor_source010_targets_are_mapped_and_unrun(self) -> None:
        overlay = json.loads((REPO_ROOT / preparer.OVERLAY).read_text(encoding="utf-8"))
        self.assertEqual("P0-SOURCE-010", overlay["row"]["case_id"])
        self.assertEqual("P", overlay["row"]["classification"])
        self.assertEqual(["R-015"], overlay["row"]["approved_anchor_ids"])
        targets = overlay["row"]["existing_behavior_targets"]
        self.assertEqual({item["symbol"] for item in preparer.TEST_TARGETS},
                         {item["symbol"] for item in targets})
        self.assertTrue(all(item["go_build_constraints"] == [] for item in targets))
        self.assertTrue(all(item["execution_state"] == "NOT_RUN" and
                            item["registration_state"] == "PROPOSED_UNREGISTERED" for item in targets))
        self.assertEqual({"NOT_TESTED": 50}, overlay["execution_boundary"]["case_statuses"])
        self.assertTrue(overlay["row"]["unresolved_acceptance_gap"])

    def test_source_digest_tampering_is_rejected(self) -> None:
        path = self.root / preparer.OVERLAY
        overlay = json.loads((REPO_ROOT / preparer.OVERLAY).read_text(encoding="utf-8"))
        overlay["row"]["existing_behavior_targets"][0]["source_sha256"] = "0" * 64
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any(preparer.OVERLAY in issue for issue in verifier.verify(self.root)))

    def test_unapproved_or_extra_anchor_is_rejected(self) -> None:
        path = self.root / preparer.OVERLAY
        overlay = json.loads((REPO_ROOT / preparer.OVERLAY).read_text(encoding="utf-8"))
        overlay["row"]["approved_anchor_ids"].append("R-018")
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any("approved anchor" in issue.lower() or "anchor" in issue.lower()
                            for issue in verifier.verify(self.root)))

    def test_v18_predecessor_bytes_are_pinned(self) -> None:
        path = self.root / preparer.V18_PACKET
        path.write_text(path.read_text(encoding="utf-8") + "\nchanged\n", encoding="utf-8")
        self.assertTrue(any("v1.8 predecessor artifact changed from pinned base" in issue
                            for issue in verifier.verify(self.root)))

    def test_frozen_manifest_status_change_is_rejected(self) -> None:
        path = self.root / preparer.MANIFEST
        manifest = json.loads(path.read_text(encoding="utf-8"))
        manifest["cases"][0]["status"] = "PASS"
        path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any("manifest" in issue.lower() for issue in verifier.verify(self.root)))


if __name__ == "__main__":
    unittest.main()
