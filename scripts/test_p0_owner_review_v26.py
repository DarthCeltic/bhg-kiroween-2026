from __future__ import annotations

import json
import shutil
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from scripts import prepare_p0_owner_review_v25 as v25
from scripts import prepare_p0_owner_review_v26 as preparer
from scripts import verify_p0_owner_review_v26 as verifier

REPO_ROOT = Path(__file__).resolve().parents[1]
v24 = v25.v24


class P0OwnerReviewV26Tests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory(prefix="bhg-p0-v26-")
        self.root = Path(self.temp.name)
        shutil.copytree(REPO_ROOT / "docs" / "evidence" / "p0", self.root / "docs" / "evidence" / "p0")
        shutil.copytree(REPO_ROOT / "fixtures", self.root / "fixtures")
        workbench = self.root / "apps" / "commitments" / "src" / "Workbench.tsx"
        workbench.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(REPO_ROOT / "apps" / "commitments" / "src" / "Workbench.tsx", workbench)
        for relative, raw in preparer.build_outputs(REPO_ROOT, validate_parent=False).items():
            path = self.root / relative
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(raw)

    def tearDown(self) -> None:
        self.temp.cleanup()

    def rewrite_json(self, relative: str, edit) -> None:
        path = self.root / relative
        value = json.loads(path.read_text(encoding="utf-8"))
        edit(value)
        path.write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")

    def test_exact_v26_packet_verifies_without_mapped_execution(self) -> None:
        self.assertEqual([], verifier.verify(REPO_ROOT))
        self.assertEqual([], verifier.verify(self.root, validate_parent=False))
        overlay = json.loads((REPO_ROOT / preparer.OVERLAY).read_text(encoding="utf-8"))
        self.assertEqual(["R-007"], overlay["row"]["approved_anchor_ids"])
        self.assertEqual("NOT_RUN_AS_MAPPED_P0", overlay["row"]["supporting_behavior_test"]["execution_state"])
        self.assertEqual({"NOT_TESTED": 50}, overlay["execution_boundary"]["case_statuses"])

    def test_generator_reproduces_only_three_successor_artifacts(self) -> None:
        generated = preparer.build_outputs(REPO_ROOT, validate_parent=False)
        self.assertEqual({preparer.OVERLAY, preparer.CANDIDATE, preparer.PACKET}, set(generated))
        for relative, raw in generated.items():
            self.assertEqual(raw, (REPO_ROOT / relative).read_bytes(), relative)

    def test_workbench_must_surface_current_v26_packet_not_v14_predecessor(self) -> None:
        path = self.root / "apps" / "commitments" / "src" / "Workbench.tsx"
        source = path.read_text(encoding="utf-8")
        source = source.replace(preparer.PACKET, "docs/evidence/p0/2026-11-05-owner-review-packet-v1.4.md", 1)
        path.write_text(source, encoding="utf-8")
        issues = verifier.verify(self.root, validate_parent=False)
        self.assertTrue(any("current v2.6 packet path" in issue for issue in issues), issues)

    def test_unapproved_or_missing_anchor_is_rejected(self) -> None:
        for anchors in (["R-007", "R-018"], ["R-036"], []):
            with self.subTest(anchors=anchors):
                original = (self.root / preparer.OVERLAY).read_bytes()
                try:
                    self.rewrite_json(preparer.OVERLAY, lambda value: value["row"].update(approved_anchor_ids=anchors))
                    issues = verifier.verify(self.root, validate_parent=False)
                finally:
                    (self.root / preparer.OVERLAY).write_bytes(original)
                self.assertTrue(any("anchor" in issue.lower() or "exact pinned inputs" in issue.lower() for issue in issues), issues)

    def test_source_digest_and_exact_function_markers_are_rejected_when_changed(self) -> None:
        self.rewrite_json(preparer.OVERLAY, lambda value: value["row"]["supporting_behavior_test"].update(source_sha256="0" * 64))
        issues = verifier.verify(self.root, validate_parent=False)
        self.assertTrue(any("source_sha256" in issue or "exact pinned inputs" in issue for issue in issues), issues)

        pinned = v24.git_show(preparer.SOURCE_SNAPSHOT_COMMIT, preparer.SOURCE_FILE)
        altered = pinned.replace(b"gotCreateCalls != 1", b"gotCreateCalls != 2", 1)
        self.assertNotEqual(pinned, altered)
        with mock.patch.object(preparer.v24, "git_show", return_value=altered):
            with self.assertRaisesRegex(ValueError, "missing required behavior markers within the exact test"):
                preparer.inspect_source()

    def test_manifest_index_oracle_and_owner_choice_digest_drift_is_rejected(self) -> None:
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
                    path.write_bytes(original + b"\n")
                    issues = verifier.verify(self.root, validate_parent=False)
                finally:
                    path.write_bytes(original)
                self.assertTrue(any(expected in issue.lower() for issue in issues), issues)

    def test_status_promotion_registration_and_adoption_are_rejected(self) -> None:
        manifest_path = self.root / v24.v23.v22.MANIFEST
        manifest_original = manifest_path.read_bytes()
        try:
            self.rewrite_json(v24.v23.v22.MANIFEST, lambda value: value["cases"][0].update(status="PASS"))
            issues = verifier.verify(self.root, validate_parent=False)
        finally:
            manifest_path.write_bytes(manifest_original)
        self.assertTrue(any("manifest" in issue.lower() for issue in issues), issues)

        self.rewrite_json(preparer.OVERLAY, lambda value: (
            value["coverage"].update(targets_registered=1),
            value["execution_boundary"].update(mapped_suite_executed=True),
            value["row"]["supporting_behavior_test"].update(execution_state="PASS"),
        ))
        issues = verifier.verify(self.root, validate_parent=False)
        self.assertTrue(any("execution boundary" in issue or "registered" in issue or "exact pinned inputs" in issue for issue in issues), issues)

        self.rewrite_json(preparer.CANDIDATE, lambda value: value["current_owner_action"].update(state="OWNER_ADOPTED"))
        issues = verifier.verify(self.root, validate_parent=False)
        self.assertTrue(any("adoption remains open" in issue or "exact pinned inputs" in issue for issue in issues), issues)


if __name__ == "__main__":
    unittest.main()
