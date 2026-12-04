from __future__ import annotations

import json
import shutil
import tempfile
import unittest
from pathlib import Path

from scripts import prepare_p0_owner_review_v18 as preparer
from scripts import prepare_p0_owner_review_v15 as v15
from scripts import verify_p0_owner_review_v18 as verifier

REPO_ROOT = Path(__file__).resolve().parents[1]


class P0OwnerReviewV18Tests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory(prefix="bhg-p0-v18-")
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

    def test_exact_v18_packet_verifies(self) -> None:
        self.assertEqual([], verifier.verify(REPO_ROOT))

    def test_generator_reproduces_only_the_three_v18_artifacts(self) -> None:
        generated = preparer.build_outputs(REPO_ROOT)
        self.assertEqual({preparer.OVERLAY, preparer.CANDIDATE, preparer.PACKET}, set(generated))
        for relative, raw in generated.items():
            self.assertEqual(raw, (REPO_ROOT / relative).read_bytes(), relative)

    def test_four_rows_bind_eleven_source_symbols_without_execution(self) -> None:
        overlay = json.loads((REPO_ROOT / preparer.OVERLAY).read_text(encoding="utf-8"))
        self.assertEqual(4, overlay["coverage"]["selected_rows"])
        self.assertEqual(11, overlay["coverage"]["existing_test_targets"])
        self.assertEqual({"NOT_TESTED": 50}, overlay["execution_boundary"]["case_statuses"])
        targets = [target for row in overlay["rows"] for target in row["existing_behavior_targets"]]
        tagged = next(target for target in targets
                      if target["symbol"] == "TestSyntheticAssertionRetractionInvalidatesExactDraftApproval")
        self.assertEqual(["bhg_synthetic_integration"], tagged["go_build_constraints"])
        self.assertEqual("NOT_RUN", tagged["execution_state"])
        self.assertEqual("PROPOSED_UNREGISTERED", tagged["registration_state"])
        self.assertTrue(all(target["source_sha256"] and target["symbol_line"] for target in targets))

    def test_source_digest_tampering_is_rejected(self) -> None:
        path = self.root / preparer.OVERLAY
        overlay = json.loads((REPO_ROOT / preparer.OVERLAY).read_text(encoding="utf-8"))
        overlay["rows"][0]["existing_behavior_targets"][0]["source_sha256"] = "0" * 64
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any(preparer.OVERLAY in issue for issue in verifier.verify(self.root)))

    def test_v17_parent_bytes_are_pinned_and_cannot_be_replaced(self) -> None:
        path = self.root / preparer.V17_PACKET
        path.write_text(path.read_text(encoding="utf-8") + "\nchanged\n", encoding="utf-8")
        self.assertTrue(any("v1.7 predecessor changed from pinned base" in issue
                            for issue in verifier.verify(self.root)))

    def test_manifest_status_change_is_rejected(self) -> None:
        path = self.root / preparer.MANIFEST
        manifest = json.loads(path.read_text(encoding="utf-8"))
        manifest["cases"][0]["status"] = "PASS"
        path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any("frozen P0 manifest" in issue or "manifest" in issue.lower()
                            for issue in verifier.verify(self.root)))


if __name__ == "__main__":
    unittest.main()
