from __future__ import annotations

import json
import shutil
import tempfile
import unittest
from pathlib import Path

from scripts import prepare_p0_owner_review_v17 as preparer
from scripts import prepare_p0_owner_review_v16 as v16
from scripts import prepare_p0_owner_review_v15 as v15
from scripts import verify_p0_owner_review_v17 as verifier

REPO_ROOT = Path(__file__).resolve().parents[1]


class P0OwnerReviewV17Tests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory(prefix="bhg-p0-v17-")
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

    def test_exact_v17_packet_verifies(self) -> None:
        self.assertEqual([], verifier.verify(self.root))

    def test_generator_reproduces_all_three_bound_artifacts(self) -> None:
        generated = preparer.build_outputs(REPO_ROOT)
        self.assertEqual({preparer.TARGET_AUDIT, preparer.CANDIDATE, preparer.PACKET}, set(generated))
        for relative, raw in generated.items():
            self.assertEqual(raw, (REPO_ROOT / relative).read_bytes(), relative)

    def test_target_inventory_separates_mapping_from_implementation(self) -> None:
        audit = json.loads((self.root / preparer.TARGET_AUDIT).read_text(encoding="utf-8"))
        self.assertEqual(50, audit["coverage"]["manifest_rows"])
        self.assertEqual(50, audit["coverage"]["mapped_rows"])
        self.assertEqual(59, audit["coverage"]["target_records"])
        self.assertEqual({
            "go_test": 54,
            "host_acceptance_procedure": 2,
            "node_test_suite": 3,
        }, audit["coverage"]["runner_kinds"])
        self.assertEqual({
            "EXACT_RENDERED_TEST_NOT_IMPLEMENTED": 3,
            "EXACT_SYMBOL_NOT_IMPLEMENTED": 54,
            "HOST_PROCEDURE_NOT_IMPLEMENTED": 2,
        }, audit["coverage"]["target_implementation_states_at_base"])
        self.assertEqual(0, audit["coverage"]["targets_registered"])
        self.assertFalse(audit["coverage"]["mapped_suite_executed"])

    def test_go_command_is_gated_on_exact_symbol_presence(self) -> None:
        audit = json.loads((self.root / preparer.TARGET_AUDIT).read_text(encoding="utf-8"))
        target = next(row for row in audit["targets"] if row["case_id"] == "P0-SOURCE-001")
        self.assertEqual("go_test", target["runner_kind"])
        self.assertEqual("EXACT_SYMBOL_NOT_IMPLEMENTED", target["target_implementation_state_at_base"])
        self.assertEqual("go test ./internal/evidence -run '^TestP0Source001$' -count=1",
                         target["command_after_exact_target_exists"])
        self.assertIn("may exit successfully when -run matches no tests", target["execution_guard"])
        self.assertEqual("BLOCKED_UNTIL_OWNER_ADOPTION_TARGET_IMPLEMENTATION_AND_FRESH_PREFLIGHT",
                         target["execution_state"])

    def test_changed_runner_command_is_rejected(self) -> None:
        path = self.root / preparer.TARGET_AUDIT
        audit = json.loads(path.read_text(encoding="utf-8"))
        audit["targets"][0]["command_after_exact_target_exists"] = "go test ./..."
        path.write_text(json.dumps(audit, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        self.assertTrue(any(preparer.TARGET_AUDIT in issue for issue in verifier.verify(self.root)))

    def test_owner_choice_and_frozen_status_remain_inherited(self) -> None:
        parent = json.loads((self.root / v16.CANDIDATE).read_text(encoding="utf-8"))
        candidate = json.loads((self.root / preparer.CANDIDATE).read_text(encoding="utf-8"))
        preflight = json.loads((self.root / v16.PREFLIGHT).read_text(encoding="utf-8"))
        self.assertEqual(parent["baseline"], candidate["baseline"])
        self.assertEqual(parent["owner_review_boundary"], candidate["owner_review_boundary"])
        self.assertEqual("OPEN_OWNER_ACTION", candidate["current_owner_action"]["state"])
        self.assertEqual("ADOPT-P0-V1.7", candidate["current_owner_action"]["action_id"])
        self.assertEqual("OPEN_EXACT_OWNER_CHOICE",
                         next(row for row in preflight["rows"] if row["case_id"] == "P0-PRIVACY-002")
                         ["owner"]["row_choice_state"])
        self.assertEqual({"NOT_TESTED": 50}, json.loads(
            (self.root / preparer.TARGET_AUDIT).read_text(encoding="utf-8")
        )["execution_boundary"]["case_statuses"])


if __name__ == "__main__":
    unittest.main()
