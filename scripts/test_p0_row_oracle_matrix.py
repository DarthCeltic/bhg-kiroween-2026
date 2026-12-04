from __future__ import annotations

import hashlib
import json
import unittest

from verify_p0_review_candidate import (
    DEFAULT_V1_3_CANDIDATE,
    DEFAULT_V1_3_PACKET,
    _decode_json,
    _read_bytes,
    ROOT,
    validate_candidate,
)
from verify_p0_row_oracle_matrix import (
    ADOPTED_INDEX_SHA256,
    FROZEN_MANIFEST_SHA256,
    MATRIX_PATH,
    PARENT_CANDIDATE_PATH,
    PARENT_CANDIDATE_SHA256,
    REFERENCE_AUDIT_PATH,
    REFERENCE_AUDIT_SHA256,
    validate_candidate_matrix,
)


class P0RowOracleMatrixTests(unittest.TestCase):
    def setUp(self) -> None:
        self.candidate = _decode_json(_read_bytes(ROOT, DEFAULT_V1_3_CANDIDATE), "candidate")
        self.artifacts = {
            artifact["path"]: _read_bytes(ROOT, artifact["path"])
            for artifact in self.candidate["artifacts"]
        }
        self.matrix_bytes = self.artifacts[MATRIX_PATH]
        self.requirement_index = _read_bytes(
            ROOT, "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md"
        )

    def _validate_matrix_mutation(self, change) -> list[str]:
        matrix = json.loads(self.matrix_bytes.decode("utf-8"))
        change(matrix)
        raw_matrix = (json.dumps(matrix, ensure_ascii=False, indent=2) + "\n").encode("utf-8")
        candidate = json.loads(json.dumps(self.candidate))
        candidate["row_oracle_test_matrix"]["sha256"] = hashlib.sha256(raw_matrix).hexdigest()
        artifacts = dict(self.artifacts)
        artifacts[MATRIX_PATH] = raw_matrix
        return validate_candidate_matrix(ROOT, candidate, artifacts, self.requirement_index)

    def test_matrix_passes_and_preserves_exact_v12_candidate_and_reference_audit(self) -> None:
        problems = validate_candidate_matrix(
            ROOT, self.candidate, self.artifacts, self.requirement_index
        )
        self.assertEqual(problems, [])
        self.assertEqual(self.candidate["baseline"]["manifest_sha256"], FROZEN_MANIFEST_SHA256)
        self.assertEqual(self.candidate["baseline"]["requirement_index_sha256"], ADOPTED_INDEX_SHA256)
        self.assertEqual(self.candidate["parent_candidate"]["path"], PARENT_CANDIDATE_PATH)
        self.assertEqual(self.candidate["parent_candidate"]["sha256"], PARENT_CANDIDATE_SHA256)
        self.assertEqual(self.candidate["reference_audit_binding"]["path"], REFERENCE_AUDIT_PATH)
        self.assertEqual(self.candidate["reference_audit_binding"]["sha256"], REFERENCE_AUDIT_SHA256)
        self.assertEqual(hashlib.sha256(self.artifacts[PARENT_CANDIDATE_PATH]).hexdigest(), PARENT_CANDIDATE_SHA256)
        self.assertEqual(hashlib.sha256(self.artifacts[REFERENCE_AUDIT_PATH]).hexdigest(), REFERENCE_AUDIT_SHA256)

    def test_integrated_v13_candidate_verifier_passes(self) -> None:
        problems, candidate = validate_candidate(ROOT, DEFAULT_V1_3_CANDIDATE, DEFAULT_V1_3_PACKET)
        self.assertEqual(problems, [])
        self.assertEqual(candidate["candidate_id"], "bhg.p0-owner-review.v1.3")
        self.assertEqual(candidate["owner_review_boundary"]["p0_packet_adoption"], "OPEN_OWNER_ACTION")

    def test_row_target_cannot_drift_from_parent_test_map(self) -> None:
        def change(matrix):
            row = next(row for row in matrix["rows"] if row["case_id"] == "P0-APPROVAL-007")
            row["proposed_test_target"]["package"] = "./internal/experience/api"

        problems = self._validate_matrix_mutation(change)
        self.assertTrue(any("P0-APPROVAL-007 row test target differs" in item for item in problems), problems)

    def test_p0_approval_007_prose_package_conflict_remains_open(self) -> None:
        matrix = json.loads(self.matrix_bytes.decode("utf-8"))
        finding = matrix["source_text_discrepancies"][0]
        self.assertEqual(finding["case_id"], "P0-APPROVAL-007")
        self.assertEqual(finding["oracle_target_package"], "./internal/execution")
        self.assertEqual(finding["test_map_package"], "./internal/execution")
        self.assertEqual(finding["state"], "OPEN_ENGINEERING_TEXT_RECONCILIATION")

    def test_unapproved_anchor_cannot_enter_matrix(self) -> None:
        def add_anchor(matrix):
            row = matrix["rows"][0]
            row["approved_anchor_statement"] += " R-033"
            row["approved_anchor_ids"].append("R-033")

        problems = self._validate_matrix_mutation(add_anchor)
        self.assertTrue(any("uses unapproved/non-P0 anchor R-033" in item for item in problems), problems)

    def test_privacy_002_remote_witness_choice_must_remain_deferred(self) -> None:
        def choose(matrix):
            row = next(row for row in matrix["rows"] if row["case_id"] == "P0-PRIVACY-002")
            row["owner_action_state"] = "OWNER_SELECTED_REMOTE_WITNESS"
            row["owner_choice_open"] = "Remote witness selected."

        problems = self._validate_matrix_mutation(choose)
        self.assertTrue(any("Privacy-002 witness choice must remain deferred and unselected" in item for item in problems), problems)

    def test_tampered_parent_candidate_binding_is_rejected(self) -> None:
        candidate = json.loads(json.dumps(self.candidate))
        candidate["parent_candidate"]["sha256"] = "0" * 64
        problems = validate_candidate_matrix(ROOT, candidate, self.artifacts, self.requirement_index)
        self.assertTrue(any("exact v1.2 parent candidate binding differs" in item for item in problems), problems)

    def test_changed_adopted_index_bytes_fail_closed(self) -> None:
        tampered_index = self.requirement_index + b"\nchanged requirement\n"
        problems = validate_candidate_matrix(ROOT, self.candidate, self.artifacts, tampered_index)
        self.assertTrue(any("frozen manifest or adopted index digest differs" in item for item in problems), problems)


if __name__ == "__main__":
    unittest.main()
