from __future__ import annotations

import json
import shutil
import tempfile
import unittest
from pathlib import Path

from scripts import prepare_p0_owner_review_v16 as preparer
from scripts import prepare_p0_owner_review_v15 as v15
from scripts import verify_p0_owner_review_v16 as verifier

REPO_ROOT = Path(__file__).resolve().parents[1]


class P0OwnerReviewV16Tests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory(prefix="bhg-p0-v16-")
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

    def test_exact_v16_packet_verifies(self) -> None:
        self.assertEqual([], verifier.verify(self.root))

    def test_generator_reproduces_all_three_bound_artifacts(self) -> None:
        generated = preparer.build_outputs(REPO_ROOT)
        self.assertEqual({preparer.PREFLIGHT, preparer.CANDIDATE, preparer.PACKET}, set(generated))
        for relative, raw in generated.items():
            self.assertEqual(raw, (REPO_ROOT / relative).read_bytes(), relative)

    def test_preflight_maps_all_rows_without_registering_or_running_suite(self) -> None:
        preflight = json.loads((self.root / preparer.PREFLIGHT).read_text(encoding="utf-8"))
        self.assertEqual(50, preflight["coverage"]["manifest_rows"])
        self.assertEqual(50, preflight["coverage"]["preflight_rows"])
        self.assertEqual(50, preflight["coverage"]["effective_mapping_complete_rows"])
        self.assertEqual({"NOT_TESTED": 50}, preflight["execution_boundary"]["case_statuses"])
        self.assertFalse(preflight["execution_boundary"]["mapped_tests_registered"])
        self.assertFalse(preflight["execution_boundary"]["mapped_suite_executed"])
        self.assertFalse(preflight["execution_boundary"]["provider_calls_made"])
        self.assertFalse(preflight["execution_boundary"]["dispatch_enabled"])

    def test_exact_privacy_choice_and_global_owner_actions_remain_open(self) -> None:
        preflight = json.loads((self.root / preparer.PREFLIGHT).read_text(encoding="utf-8"))
        privacy = next(row for row in preflight["rows"] if row["case_id"] == "P0-PRIVACY-002")
        self.assertEqual("OPEN_EXACT_OWNER_CHOICE", privacy["owner"]["row_choice_state"])
        self.assertEqual(
            "A later, prepared choice is needed before any remote checkpoint is connected: **local-only checkpoint** "
            "preserves the no-remote-metadata boundary but leaves portable restore unqualified; **device checkpoint "
            "plus an opt-in remote monotonic witness** supports cross-device rollback detection but discloses a narrowly "
            "defined opaque vault identifier and epoch/deletion digest, adds an online dependency, and must fail closed "
            "when unavailable. Recommended direction: build both capability paths, but keep the remote witness disabled "
            "until the owner reviews the exact destination, fields, retention, and consent flow. No external write is "
            "authorized by this audit.",
            privacy["owner"]["row_choice_exact_text"],
        )
        action_states = {item["action_id"]: item["state"] for item in preflight["owner_actions_open"]}
        self.assertEqual("OPEN_OWNER_ACTION", action_states["ADOPT-P0-V1.6"])
        self.assertEqual("NOT_REVIEWED", action_states["MODEL-ORACLE-ADOPTION"])
        self.assertEqual("DEFERRED_OPEN_CHOICE", action_states["PRIVACY-002-CHECKPOINT"])
        self.assertEqual("POLICY_PACKET_NOT_PREPARED", action_states["OFFLINE-002-THRESHOLDS"])

    def test_mapping_tamper_fails_closed(self) -> None:
        path = self.root / preparer.PREFLIGHT
        preflight = json.loads(path.read_text(encoding="utf-8"))
        preflight["rows"][0]["test_mapping"]["primary"]["function"] = "RendererClaimQualifiesP0"
        path.write_text(json.dumps(preflight, indent=2) + "\n", encoding="utf-8")
        problems = verifier.verify(self.root)
        self.assertTrue(any("preflight artifact differs" in item or "effective test mapping differs" in item
                            for item in problems), problems)

    def test_malformed_row_record_fails_closed_without_crashing(self) -> None:
        path = self.root / preparer.PREFLIGHT
        preflight = json.loads(path.read_text(encoding="utf-8"))
        preflight["rows"][0]["test_mapping"] = ["malformed"]
        preflight["rows"][0]["owner"] = ["malformed"]
        path.write_text(json.dumps(preflight, indent=2) + "\n", encoding="utf-8")
        problems = verifier.verify(self.root)
        self.assertTrue(any("test mapping is malformed" in item for item in problems), problems)
        self.assertTrue(any("owner record is malformed" in item for item in problems), problems)

    def test_packet_hash_and_non_execution_boundary_are_checked(self) -> None:
        path = self.root / preparer.PACKET
        packet = path.read_text(encoding="utf-8").replace("Candidate SHA-256:", "Candidate SHA-256 altered:", 1)
        path.write_text(packet, encoding="utf-8")
        problems = verifier.verify(self.root)
        self.assertTrue(any("packet omits exact hash" in item for item in problems), problems)

    def test_frozen_manifest_and_adopted_index_are_rejected_if_changed(self) -> None:
        manifest_path = self.root / v15.MANIFEST
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        manifest["cases"][0]["status"] = "PASS"
        manifest_path.write_text(json.dumps(manifest), encoding="utf-8")
        self.assertTrue(any("protected input digest differs" in item or "manifest case state changed" in item
                            for item in verifier.verify(self.root)))


if __name__ == "__main__":
    unittest.main()
