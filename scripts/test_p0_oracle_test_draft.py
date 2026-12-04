import re
import shutil
import tempfile
import unittest
from pathlib import Path

from verify_p0_oracle_test_draft import (
    ADOPTION_PATH,
    DRAFT_PATH,
    INDEX_PATH,
    MANIFEST_PATH,
    ROOT,
    validate,
)


class P0OracleTestDraftVerifierTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)
        self._copy_bundle()

    def tearDown(self):
        self.temp.cleanup()

    def _copy_bundle(self):
        for relative in (MANIFEST_PATH, INDEX_PATH, ADOPTION_PATH, DRAFT_PATH):
            source = ROOT / relative
            target = self.root / relative
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(source, target)

    def _draft(self) -> Path:
        return self.root / DRAFT_PATH

    def test_repository_draft_passes_without_running_mapped_cases(self):
        self.assertEqual(validate(ROOT), [])

    def test_manifest_byte_change_is_rejected(self):
        manifest = self.root / MANIFEST_PATH
        manifest.write_bytes(manifest.read_bytes() + b" ")

        problems = validate(self.root)

        self.assertTrue(any("frozen manifest digest changed" in problem for problem in problems))

    def test_duplicate_proposed_target_is_rejected(self):
        path = self._draft()
        source = path.read_text(encoding="utf-8")
        targets = list(re.finditer(r"^- Test function: `([^`]+)`$", source, re.MULTILINE))
        self.assertEqual(len(targets), 50)
        first_name = targets[0].group(1)
        second = targets[1]
        source = source[: second.start(1)] + first_name + source[second.end(1) :]
        path.write_text(source, encoding="utf-8", newline="\n")

        problems = validate(self.root)

        self.assertTrue(any("must be unique" in problem for problem in problems))

    def test_proposed_requirement_cannot_appear_as_an_approved_anchor(self):
        path = self._draft()
        source = path.read_text(encoding="utf-8")
        source = source.replace(
            "**Approved anchor:** R-015 (approved inherited core):",
            "**Approved anchor:** R-017 (proposed):",
            1,
        )
        path.write_text(source, encoding="utf-8", newline="\n")

        problems = validate(self.root)

        self.assertTrue(any("non-approved requirement anchor R-017" in problem for problem in problems))

    def test_deferred_decision_constraint_cannot_appear_as_an_approved_anchor(self):
        path = self._draft()
        source = path.read_text(encoding="utf-8")
        source = source.replace(
            "**Approved anchor:** R-015 (approved inherited core):",
            "**Approved anchor:** DC-05 (deferred):",
            1,
        )
        path.write_text(source, encoding="utf-8", newline="\n")

        problems = validate(self.root)

        self.assertTrue(any("non-accepted inherited decision anchor DC-05" in problem for problem in problems))

    def test_case_heading_order_must_match_manifest(self):
        path = self._draft()
        source = path.read_text(encoding="utf-8")
        first = "### P0-SOURCE-001 | TD-SOURCE-001"
        second = "### P0-SOURCE-002 | TD-SOURCE-002"
        placeholder = "### P0-SOURCE-TEMP | TD-SOURCE-TEMP"
        source = source.replace(first, placeholder, 1).replace(second, first, 1).replace(placeholder, second, 1)
        path.write_text(source, encoding="utf-8", newline="\n")

        problems = validate(self.root)

        self.assertTrue(any("exact order" in problem for problem in problems))


if __name__ == "__main__":
    unittest.main()
