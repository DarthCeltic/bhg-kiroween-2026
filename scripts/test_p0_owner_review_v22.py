from __future__ import annotations

import json
import shutil
import tempfile
import unittest
from pathlib import Path

from scripts import prepare_p0_owner_review_v15 as v15
from scripts import prepare_p0_owner_review_v22 as preparer
from scripts import verify_p0_owner_review_v22 as verifier

REPO_ROOT = Path(__file__).resolve().parents[1]


class P0OwnerReviewV22Tests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory(prefix="bhg-p0-v22-")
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

    def test_exact_v22_packet_verifies_without_running_mapped_suite(self) -> None:
        self.assertEqual([], verifier.verify(REPO_ROOT))

    def test_generator_reproduces_only_v22_artifacts(self) -> None:
        generated = preparer.build_outputs(REPO_ROOT)
        self.assertEqual({preparer.OVERLAY, preparer.CANDIDATE, preparer.PACKET}, set(generated))
        for relative, raw in generated.items():
            self.assertEqual(raw, (REPO_ROOT / relative).read_bytes(), relative)

    def test_partial_existing_test_and_unimplemented_contract_are_distinguished(self) -> None:
        overlay = json.loads((REPO_ROOT / preparer.OVERLAY).read_text(encoding="utf-8"))
        row = overlay["row"]
        related = row["related_partial_test_audit"]
        draft = row["unimplemented_test_draft"]
        self.assertEqual("P0-SOURCE-001", row["case_id"])
        self.assertEqual(["R-015"], row["approved_anchor_ids"])
        self.assertEqual(preparer.RELATED_TEST, related["symbol"])
        self.assertEqual("EXACT_TEST_SYMBOL_PRESENT_IN_PINNED_SOURCE", related["source_presence"])
        self.assertFalse(row["existing_exact_oracle_found"])
        self.assertEqual(preparer.PROPOSED_TEST, draft["symbol"])
        self.assertEqual("NOT_IMPLEMENTED", draft["implementation_state"])
        self.assertEqual("PROPOSED_UNREGISTERED", draft["registration_state"])
        self.assertEqual("NOT_RUN", draft["execution_state"])
        self.assertEqual({"NOT_TESTED": 50}, overlay["execution_boundary"]["case_statuses"])
        self.assertTrue(("independently compute H0" in " ".join(draft["oracle_contract"])))
        self.assertFalse((REPO_ROOT / draft["planned_source_file"]).exists())

    def test_source_digest_tampering_is_rejected(self) -> None:
        path = self.root / preparer.OVERLAY
        overlay = json.loads(path.read_text(encoding="utf-8"))
        overlay["row"]["related_partial_test_audit"]["source_sha256"] = "0" * 64
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any(preparer.OVERLAY in issue for issue in verifier.verify(self.root)))

    def test_unapproved_anchor_addition_is_rejected(self) -> None:
        path = self.root / preparer.OVERLAY
        overlay = json.loads(path.read_text(encoding="utf-8"))
        overlay["row"]["approved_anchor_ids"].append("R-013")
        overlay["coverage"]["approved_anchor_ids"].append("R-013")
        path.write_text(json.dumps(overlay, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any("unapproved or additional anchor" in issue for issue in verifier.verify(self.root)))

    def test_frozen_manifest_mutation_is_rejected(self) -> None:
        path = self.root / preparer.MANIFEST
        manifest = json.loads(path.read_text(encoding="utf-8"))
        manifest["cases"][0]["status"] = "PASS"
        path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any("manifest" in issue.lower() for issue in verifier.verify(self.root)))

    def test_owner_choice_bytes_are_pinned(self) -> None:
        path = self.root / preparer.OWNER_CHOICES
        path.write_text(path.read_text(encoding="utf-8") + "\nchanged\n", encoding="utf-8")
        self.assertTrue(any("owner_choices" in issue or "owner choices" in issue.lower()
                            for issue in verifier.verify(self.root)))


if __name__ == "__main__":
    unittest.main()
