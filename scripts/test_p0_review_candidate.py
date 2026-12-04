import hashlib
import json
import re
import tempfile
import unittest
from pathlib import Path

from verify_p0_review_candidate import (
    DEFAULT_CANDIDATE,
    DEFAULT_V1_2_CANDIDATE,
    DEFAULT_V1_2_PACKET,
    DEFAULT_V1_1_CANDIDATE,
    DEFAULT_V1_1_PACKET,
    DEFAULT_V1_3_CANDIDATE,
    DEFAULT_V1_3_PACKET,
    DEFAULT_PACKET,
    CURRENT_CANDIDATE,
    CURRENT_PACKET,
    ROOT,
    _check_draft_coverage,
    _check_v1_1_review_boundary,
    _check_v1_2_reference_integrity,
    _check_v1_2_review_boundary,
    _check_component_evidence_field,
    _check_workbench_candidate_status,
    validate_candidate,
)


def write_json(path: Path, value: object) -> bytes:
    encoded = (json.dumps(value, ensure_ascii=False, indent=2) + "\n").encode("utf-8")
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(encoded)
    return encoded


def replace_case_section(artifact: bytes, case_id: str, current: bytes, replacement: bytes) -> bytes:
    marker = f"### {case_id} | ".encode("ascii")
    start = artifact.index(marker)
    following_case = artifact.find(b"\n### P0-", start + len(marker))
    following_section = artifact.find(b"\n## ", start + len(marker))
    ends = [value for value in (following_case, following_section) if value >= 0]
    end = min(ends) if ends else len(artifact)
    section = artifact[start:end]
    if current not in section:
        raise AssertionError(f"{case_id} does not contain the expected draft text")
    return artifact[:start] + section.replace(current, replacement) + artifact[end:]


class P0ReviewCandidateTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)
        self.p0 = self.root / "docs" / "evidence" / "p0"
        self.p0.mkdir(parents=True)
        self.candidate_path = "docs/evidence/p0/candidate.json"
        self.packet_path = "docs/evidence/p0/packet.md"
        self._prepare_candidate()

    def tearDown(self):
        self.temp.cleanup()

    def test_legacy_verifier_default_is_v1_3_reference_candidate(self):
        problems, candidate = validate_candidate(ROOT)
        self.assertEqual(problems, [])
        self.assertEqual(candidate["candidate_id"], "bhg.p0-owner-review.v1.3")
        self.assertEqual(CURRENT_CANDIDATE, DEFAULT_V1_3_CANDIDATE)
        self.assertEqual(CURRENT_PACKET, DEFAULT_V1_3_PACKET)

    def test_v1_0_candidate_remains_verifiable_as_historical_review(self):
        problems, candidate = validate_candidate(ROOT, DEFAULT_CANDIDATE, DEFAULT_PACKET)
        self.assertEqual(problems, [])
        self.assertEqual(candidate["candidate_id"], "bhg.p0-owner-review.v1.0")

    def test_v1_1_review_packet_passes_with_pinned_inputs_and_open_owner_actions(self):
        problems, candidate = validate_candidate(ROOT, DEFAULT_V1_1_CANDIDATE, DEFAULT_V1_1_PACKET)
        self.assertEqual(problems, [])
        self.assertEqual(candidate["candidate_id"], "bhg.p0-owner-review.v1.1")
        self.assertEqual(candidate["review_scope"]["manifest_status"], "NOT_TESTED")
        self.assertFalse(candidate["review_scope"]["mapped_tests_executed"])

    def _v1_2_reference_inputs(self):
        candidate = json.loads((ROOT / DEFAULT_V1_2_CANDIDATE).read_text(encoding="utf-8"))
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        return candidate, artifacts, {case["case_id"] for case in manifest["cases"]}

    def test_v1_2_reference_packet_passes_without_adopting_or_running_cases(self):
        problems, candidate = validate_candidate(ROOT, DEFAULT_V1_2_CANDIDATE, DEFAULT_V1_2_PACKET)
        self.assertEqual(problems, [])
        self.assertEqual(candidate["candidate_id"], "bhg.p0-owner-review.v1.2")
        self.assertEqual(candidate["review_scope"]["manifest_status"], "NOT_TESTED")
        self.assertFalse(candidate["review_scope"]["mapped_tests_executed"])
        self.assertFalse(candidate["review_scope"]["provider_calls_made"])

    def test_live_component_evidence_still_rejects_an_absent_test_symbol(self):
        test_file = self.root / "internal" / "execution" / "evidence_test.go"
        test_file.parent.mkdir(parents=True, exist_ok=True)
        test_file.write_text("package execution\n\nfunc TestPresent(t *testing.T) {}\n", encoding="utf-8")
        problems = []

        _check_component_evidence_field(
            self.root,
            "P0-SOURCE-009",
            "`internal/execution/evidence_test.go` — `TestMissing`",
            "current component evidence",
            problems,
        )

        self.assertTrue(any("test symbol TestMissing is absent" in problem for problem in problems), problems)

    def test_v1_2_reference_audit_cannot_rebind_the_protected_manifest_or_index(self):
        candidate, artifacts, manifest_ids = self._v1_2_reference_inputs()
        audit_path = next(path for path in artifacts if "engineering-reference-audit" in path)
        audit = json.loads(artifacts[audit_path].decode("utf-8"))
        audit["protected_inputs"]["manifest_sha256"] = "0" * 64
        artifacts[audit_path] = (json.dumps(audit, indent=2) + "\n").encode("utf-8")
        problems = []

        _check_v1_2_reference_integrity(ROOT, artifacts, manifest_ids, problems)

        self.assertTrue(
            any("cannot rebind protected manifest or adopted index" in problem for problem in problems),
            problems,
        )

    def test_v1_2_reference_audit_requires_owner_actions_to_remain_open(self):
        _, artifacts, manifest_ids = self._v1_2_reference_inputs()
        audit_path = next(path for path in artifacts if "engineering-reference-audit" in path)
        audit = json.loads(artifacts[audit_path].decode("utf-8"))
        audit["owner_review_boundary"]["p0_packet_adoption"] = "ADOPTED"
        artifacts[audit_path] = (json.dumps(audit, indent=2) + "\n").encode("utf-8")
        problems = []

        _check_v1_2_reference_integrity(ROOT, artifacts, manifest_ids, problems)

        self.assertTrue(any("cannot close owner adoption" in problem for problem in problems), problems)

    def test_v1_2_rejects_missing_component_reference(self):
        _, artifacts, manifest_ids = self._v1_2_reference_inputs()
        crosswalk_path = next(path for path in artifacts if "case-mapping-review" in path)
        artifacts[crosswalk_path] = artifacts[crosswalk_path].replace(
            b"internal/evidence/store_test.go",
            b"internal/evidence/missing_component_test.go",
            1,
        )
        problems = []

        _check_v1_2_reference_integrity(ROOT, artifacts, manifest_ids, problems)

        self.assertTrue(any("references a missing or unsafe file" in problem for problem in problems), problems)

    def test_v1_2_rejects_stale_active_spec_locator(self):
        _, artifacts, manifest_ids = self._v1_2_reference_inputs()
        audit_path = next(path for path in artifacts if "active-p0-spec-mapping-audit" in path)
        artifacts[audit_path] = artifacts[audit_path].replace(
            b"PP Sandbox adapter b3",
            b"PP Sandbox adapter b999",
            1,
        )
        problems = []

        _check_v1_2_reference_integrity(ROOT, artifacts, manifest_ids, problems)

        self.assertTrue(any("exceeds" in problem and "bullets" in problem for problem in problems), problems)

    def test_v1_2_rejects_mismatched_row_local_test_target(self):
        _, artifacts, manifest_ids = self._v1_2_reference_inputs()
        oracle_path = next(path for path in artifacts if "p0-synthetic-oracle-test-drafts" in path)
        artifacts[oracle_path] = replace_case_section(
            artifacts[oracle_path],
            "P0-APPROVAL-007",
            b"- Package: `./internal/execution`",
            b"- Package: `./internal/experience/api`",
        )
        problems = []

        _check_v1_2_reference_integrity(ROOT, artifacts, manifest_ids, problems)

        self.assertTrue(
            any("P0-APPROVAL-007 proposed-test target differs from the test map" in problem for problem in problems),
            problems,
        )

    def test_v1_2_candidate_boundary_preserves_owner_choice_snapshot(self):
        candidate = json.loads((ROOT / DEFAULT_V1_2_CANDIDATE).read_text(encoding="utf-8"))
        candidate["owner_review_boundary"]["settled_owner_choices"] = "CHANGED"
        problems = []

        _check_v1_2_review_boundary(ROOT, candidate, problems)

        self.assertTrue(
            any("owner review boundary settled_owner_choices differs" in problem for problem in problems),
            problems,
        )

    def test_v1_1_candidate_cannot_rebind_frozen_manifest_or_adopted_index(self):
        candidate = json.loads((ROOT / DEFAULT_V1_1_CANDIDATE).read_text(encoding="utf-8"))
        candidate["baseline"]["manifest_sha256"] = "0" * 64
        candidate["baseline"]["requirement_index_sha256"] = "1" * 64
        problems = []

        _check_v1_1_review_boundary(ROOT, candidate, problems)

        self.assertTrue(any("frozen manifest digest differs" in problem for problem in problems), problems)
        self.assertTrue(any("adopted requirement-index digest differs" in problem for problem in problems), problems)

    def test_v1_1_owner_review_actions_cannot_be_closed_by_candidate_metadata(self):
        candidate = json.loads((ROOT / DEFAULT_V1_1_CANDIDATE).read_text(encoding="utf-8"))
        candidate["owner_review_boundary"]["p0_packet_adoption"] = "ADOPTED"
        candidate["owner_review_boundary"]["model_oracle_adoption"] = "ADOPTED"
        candidate["owner_review_boundary"]["settled_owner_choices"] = "CHANGED"
        problems = []

        _check_v1_1_review_boundary(ROOT, candidate, problems)

        self.assertTrue(any("p0_packet_adoption differs" in problem for problem in problems), problems)
        self.assertTrue(any("model_oracle_adoption differs" in problem for problem in problems), problems)
        self.assertTrue(any("settled_owner_choices differs" in problem for problem in problems), problems)

    def test_v1_1_protected_owner_choice_snapshot_is_digest_checked(self):
        candidate = json.loads((ROOT / DEFAULT_V1_1_CANDIDATE).read_text(encoding="utf-8"))
        boundary = candidate["owner_review_boundary"]
        with tempfile.TemporaryDirectory() as directory:
            temp_root = Path(directory)
            for key in (
                "owner_choices_path",
                "model_oracle_corpus_path",
                "model_oracle_packet_path",
            ):
                relative = boundary[key]
                path = temp_root / relative
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_bytes((ROOT / relative).read_bytes())
            choices = temp_root / boundary["owner_choices_path"]
            choices.write_bytes(choices.read_bytes() + b"\nchanged owner choice\n")
            problems = []

            _check_v1_1_review_boundary(temp_root, candidate, problems)

        self.assertTrue(any("protected owner choices input SHA-256 mismatch" in problem for problem in problems), problems)

    def test_v1_1_protected_model_corpus_bytes_are_digest_checked(self):
        candidate = json.loads((ROOT / DEFAULT_V1_1_CANDIDATE).read_text(encoding="utf-8"))
        boundary = candidate["owner_review_boundary"]
        with tempfile.TemporaryDirectory() as directory:
            temp_root = Path(directory)
            for key in (
                "owner_choices_path",
                "model_oracle_corpus_path",
                "model_oracle_packet_path",
            ):
                relative = boundary[key]
                path = temp_root / relative
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_bytes((ROOT / relative).read_bytes())
            corpus = temp_root / boundary["model_oracle_corpus_path"]
            corpus.write_bytes(corpus.read_bytes() + b" ")
            problems = []

            _check_v1_1_review_boundary(temp_root, candidate, problems)

        self.assertTrue(any("protected model-oracle corpus input SHA-256 mismatch" in problem for problem in problems), problems)

    def test_workbench_owner_review_matches_the_current_candidate(self):
        digest = "a" * 64
        source = f'''const roadmapReviewDetails = {{
  "p0-acceptance": {{
    artifact: "docs/evidence/p0/2026-11-02-owner-review-packet-v0.9.md",
    digest: "{digest}",
    state: "OWNER REVIEW OPEN · NOT ADOPTED",
  }},
}};
const roadmapReviewQueue = [{{
  title: "P0 acceptance packet · candidate v0.9",
  detail: "SHA-256 {digest}",
}}];
const roadmapTracks = [{{
  id: "p0-acceptance",
  status: "owner_action",
  summary: "candidate v0.9 is unadopted",
}},];
'''.encode("utf-8")
        problems = []

        _check_workbench_candidate_status(
            source,
            "bhg.p0-owner-review.v0.9",
            digest,
            "docs/evidence/p0/2026-11-02-owner-review-packet-v0.9.md",
            problems,
        )

        self.assertEqual(problems, [])

    def test_workbench_owner_review_rejects_a_stale_digest(self):
        digest = "a" * 64
        stale_digest = "b" * 64
        source = f'''const roadmapReviewDetails = {{
  "p0-acceptance": {{
    artifact: "docs/evidence/p0/2026-11-02-owner-review-packet-v0.9.md",
    digest: "{stale_digest}",
    state: "OWNER REVIEW OPEN · NOT ADOPTED",
  }},
}};
const roadmapReviewQueue = [{{
  title: "P0 acceptance packet · candidate v0.9",
  detail: "SHA-256 {stale_digest}",
}}];
const roadmapTracks = [{{
  id: "p0-acceptance",
  status: "owner_action",
  summary: "candidate v0.9 is unadopted",
}}];
'''.encode("utf-8")
        problems = []

        _check_workbench_candidate_status(
            source,
            "bhg.p0-owner-review.v0.9",
            digest,
            "docs/evidence/p0/2026-11-02-owner-review-packet-v0.9.md",
            problems,
        )

        self.assertTrue(any("review digest is stale" in problem for problem in problems), problems)

    def test_workbench_owner_review_rejects_a_stale_candidate_queue_title(self):
        digest = "a" * 64
        source = f'''const roadmapReviewDetails = {{
  "p0-acceptance": {{
    artifact: "docs/evidence/p0/2026-11-02-owner-review-packet-v0.9.md",
    digest: "{digest}",
    state: "OWNER REVIEW OPEN · NOT ADOPTED",
  }},
}};
const roadmapReviewQueue = [{{
  title: "P0 acceptance packet · candidate v0.8",
  detail: "SHA-256 {digest}",
}}];
const roadmapTracks = [{{
  id: "p0-acceptance",
  status: "owner_action",
  summary: "candidate v0.9 is unadopted",
}},];
'''.encode("utf-8")
        problems = []

        _check_workbench_candidate_status(
            source,
            "bhg.p0-owner-review.v0.9",
            digest,
            "docs/evidence/p0/2026-11-02-owner-review-packet-v0.9.md",
            problems,
        )

        self.assertTrue(any("queue title does not uniquely match" in problem for problem in problems), problems)

    def test_historical_v08_candidate_flags_proposed_requirement_anchor(self):
        problems, candidate = validate_candidate(
            ROOT,
            "docs/evidence/p0/2026-11-02-owner-review-candidate-v0.8.json",
            "docs/evidence/p0/2026-11-02-owner-review-packet-v0.8.md",
        )
        self.assertEqual(candidate["candidate_id"], "bhg.p0-owner-review.v0.8")
        self.assertTrue(
            any(
                "P0-PRIVACY-001 Approved anchor contains unapproved or unknown reference R-033"
                in problem
                for problem in problems
            ),
            problems,
        )

    def test_proposed_requirement_is_rejected_from_approved_anchor_field(self):
        candidate = json.loads((ROOT / DEFAULT_CANDIDATE).read_text(encoding="utf-8"))
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        oracle_path = next(path for path in artifacts if "p0-synthetic-oracle-test-drafts" in path)
        artifacts[oracle_path] = replace_case_section(
            artifacts[oracle_path],
            "P0-PRIVACY-001",
            b"**Approved anchor:** None directly applicable to same-user process isolation.",
            b"**Approved anchor:** R-033 for same-user process isolation.",
        )
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        index_path = "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md"
        problems = []
        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
            (ROOT / index_path).read_bytes(),
        )
        self.assertTrue(
            any(
                "P0-PRIVACY-001 Approved anchor contains unapproved or unknown reference R-033"
                in problem
                for problem in problems
            ),
            problems,
        )

    def test_approved_non_p0_requirement_is_rejected_as_anchor(self):
        candidate = json.loads((ROOT / DEFAULT_CANDIDATE).read_text(encoding="utf-8"))
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        oracle_path = next(path for path in artifacts if "p0-synthetic-oracle-test-drafts" in path)
        artifacts[oracle_path] = replace_case_section(
            artifacts[oracle_path],
            "P0-PRIVACY-001",
            b"**Approved anchor:** None directly applicable to same-user process isolation.",
            b"**Approved anchor:** R-099 covers no P0 behavior.",
        )
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        index = (
            b"### R-099 - Approved but outside P0\n"
            b"- **Status:** approved. **P0:** no.\n"
        )
        problems = []
        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
            index,
        )
        self.assertTrue(
            any(
                "P0-PRIVACY-001 Approved anchor contains unapproved or unknown reference R-099"
                in problem
                for problem in problems
            ),
            problems,
        )

    def test_deferred_decision_cannot_be_an_approved_anchor(self):
        candidate = json.loads((ROOT / DEFAULT_CANDIDATE).read_text(encoding="utf-8"))
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        oracle_path = next(path for path in artifacts if "p0-synthetic-oracle-test-drafts" in path)
        artifacts[oracle_path] = replace_case_section(
            artifacts[oracle_path],
            "P0-PRIVACY-002",
            b"**Approved anchor:** None directly applicable to rollback-resistant deletion.",
            b"**Approved anchor:** DC-05 for rollback-resistant deletion.",
        )
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        index_path = "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md"
        problems = []
        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
            (ROOT / index_path).read_bytes(),
        )
        self.assertTrue(
            any(
                "P0-PRIVACY-002 Approved anchor contains unapproved or unknown reference DC-05"
                in problem
                for problem in problems
            ),
            problems,
        )

    def test_historical_v06_candidate_flags_proposed_requirement_anchor(self):
        problems, candidate = validate_candidate(
            ROOT,
            "docs/evidence/p0/2026-11-02-owner-review-candidate-v0.6.json",
            "docs/evidence/p0/2026-11-02-owner-review-packet-v0.6.md",
        )
        self.assertEqual(candidate["candidate_id"], "bhg.p0-owner-review.v0.6")
        self.assertTrue(any("unapproved or unknown reference R-033" in problem for problem in problems), problems)

    def test_historical_v07_candidate_flags_proposed_requirement_anchor(self):
        problems, candidate = validate_candidate(
            ROOT,
            "docs/evidence/p0/2026-11-02-owner-review-candidate-v0.7.json",
            "docs/evidence/p0/2026-11-02-owner-review-packet-v0.7.md",
        )
        self.assertEqual(candidate["candidate_id"], "bhg.p0-owner-review.v0.7")
        self.assertTrue(any("unapproved or unknown reference R-033" in problem for problem in problems), problems)

    def test_current_draft_closes_stale_claims_and_owner_questions(self):
        candidate = json.loads((ROOT / DEFAULT_CANDIDATE).read_text(encoding="utf-8"))
        source_artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        oracle_path = next(path for path in source_artifacts if "p0-synthetic-oracle-test-drafts" in path)
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        cases = {case["case_id"] for case in manifest["cases"]}
        regressions = (
            (
                "P0-TEMPORAL-002",
                b"component evidence, not P0 acceptance",
                b"not two-axis as-known reconstruction",
                "P0-TEMPORAL-002 retains stale review statement",
            ),
            (
                "P0-CONFLICT-002",
                b"identity choice is settled",
                b"Decide whether project identity is distinct",
                "P0-CONFLICT-002 retains stale review statement",
            ),
            (
                "P0-RECOVERY-006",
                b"two independent HTTP clients",
                b"two concurrent clients",
                "P0-RECOVERY-006 is missing current review statement",
            ),
            (
                "P0-PRIVACY-001",
                b"component-only evidence",
                b"component evidence",
                "P0-PRIVACY-001 is missing owner-selected isolation phrase",
            ),
            (
                "P0-CONFLICT-004",
                b"credential fingerprint",
                b"credential fingerpring",
                "P0-CONFLICT-004 is missing current review statement",
            ),
            (
                "P0-CONFLICT-005",
                b"Current component tests do not connect",
                b"Component tests connect",
                "P0-CONFLICT-005 is missing current review statement",
            ),
        )
        for case_id, current, regression, expected in regressions:
            with self.subTest(expected=expected):
                artifacts = dict(source_artifacts)
                artifacts[oracle_path] = replace_case_section(
                    artifacts[oracle_path], case_id, current, regression
                )
                problems = []
                _check_draft_coverage(artifacts, cases, problems)
                self.assertTrue(any(expected in problem for problem in problems), problems)

    def test_privacy_oracle_must_retain_same_user_isolation_cases(self):
        candidate = json.loads(
            (ROOT / DEFAULT_CANDIDATE).read_text(
                encoding="utf-8"
            )
        )
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        oracle_path = next(path for path in artifacts if "p0-synthetic-oracle-test-drafts" in path)
        artifacts[oracle_path] = replace_case_section(
            artifacts[oracle_path],
            "P0-PRIVACY-001",
            b"same package identity",
            b"same process label",
        )
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        problems = []
        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
        )
        self.assertTrue(
            any(
                "P0-PRIVACY-001 is missing owner-selected isolation phrase: same package identity" in problem
                for problem in problems
            ),
            problems,
        )

    def test_privacy_mapping_must_target_the_windows_isolation_harness(self):
        candidate = json.loads(
            (ROOT / DEFAULT_CANDIDATE).read_text(
                encoding="utf-8"
            )
        )
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        mapping_path = next(path for path in artifacts if "test-mapping-draft" in path)
        artifacts[mapping_path] = artifacts[mapping_path].replace(
            b"./internal/platform/windowsisolation", b"./internal/experience/api", 1
        )
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        problems = []
        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
        )
        self.assertTrue(
            any("P0-PRIVACY-001 must map to" in problem for problem in problems),
            problems,
        )

    def test_case_mapping_review_must_cover_exact_manifest_rows(self):
        candidate = json.loads((ROOT / DEFAULT_CANDIDATE).read_text(encoding="utf-8"))
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        crosswalk_path = next(path for path in artifacts if "case-mapping-review" in path)
        artifacts[crosswalk_path] = artifacts[crosswalk_path].replace(
            b"| P0-SOURCE-001 |", b"| P0-SOURCE-999 |", 1
        )
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        problems = []

        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
            (ROOT / "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md").read_bytes(),
        )

        self.assertTrue(
            any("case mapping review: rows do not exactly cover" in problem for problem in problems),
            problems,
        )

    def test_case_mapping_review_cannot_mark_proposed_anchor_approved(self):
        candidate = json.loads((ROOT / DEFAULT_CANDIDATE).read_text(encoding="utf-8"))
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        crosswalk_path = next(path for path in artifacts if "case-mapping-review" in path)
        artifacts[crosswalk_path] = artifacts[crosswalk_path].replace(
            b"R-033 (P candidate, not adopted)", b"R-033 (A candidate, not adopted)", 1
        )
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        problems = []

        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
            (ROOT / "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md").read_bytes(),
        )

        self.assertTrue(
            any(
                "P0-PRIVACY-001 marks unapproved or unknown reference R-033 as approved" in problem
                for problem in problems
            ),
            problems,
        )

    def test_direct_anchor_crosswalk_must_match_the_oracle_anchor_field(self):
        candidate = json.loads((ROOT / DEFAULT_V1_1_CANDIDATE).read_text(encoding="utf-8"))
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        crosswalk_path = next(path for path in artifacts if "case-mapping-review" in path)
        original = b"| P0-SOURCE-001 | R-015 (A) | R-015 (approved inherited core):"
        replacement = b"| P0-SOURCE-001 | R-015 (A) | None directly applicable |"
        self.assertIn(original, artifacts[crosswalk_path])
        artifacts[crosswalk_path] = artifacts[crosswalk_path].replace(original, replacement, 1)
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        problems = []

        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
            (ROOT / "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md").read_bytes(),
        )

        self.assertTrue(
            any(
                "P0-SOURCE-001 direct-anchor set differs from oracle draft "
                "(crosswalk=none; oracle=R-015)" in problem
                for problem in problems
            ),
            problems,
        )

    def test_active_spec_audit_test_name_must_match_the_proposed_test_map(self):
        candidate = json.loads((ROOT / DEFAULT_V1_1_CANDIDATE).read_text(encoding="utf-8"))
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        audit_path = next(path for path in artifacts if "active-p0-spec-mapping-audit" in path)
        artifacts[audit_path] = artifacts[audit_path].replace(
            b"TestP0Source001 / TD-SOURCE-001",
            b"TestP0Source099 / TD-SOURCE-001",
            1,
        )
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        problems = []

        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
            (ROOT / "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md").read_bytes(),
        )

        self.assertTrue(
            any("active-spec audit: P0-SOURCE-001 test name differs from the proposed test map" in problem for problem in problems),
            problems,
        )

    def test_active_spec_audit_oracle_id_must_match_the_oracle_draft(self):
        candidate = json.loads((ROOT / DEFAULT_V1_1_CANDIDATE).read_text(encoding="utf-8"))
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        audit_path = next(path for path in artifacts if "active-p0-spec-mapping-audit" in path)
        artifacts[audit_path] = artifacts[audit_path].replace(
            b"TestP0Source001 / TD-SOURCE-001",
            b"TestP0Source001 / TD-SOURCE-002",
            1,
        )
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        problems = []

        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
            (ROOT / "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md").read_bytes(),
        )

        self.assertTrue(
            any("active-spec audit: P0-SOURCE-001 oracle ID differs from the oracle draft" in problem for problem in problems),
            problems,
        )

    def test_v1_1_oracle_id_must_match_its_case_id(self):
        candidate = json.loads((ROOT / DEFAULT_V1_1_CANDIDATE).read_text(encoding="utf-8"))
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        oracle_path = next(path for path in artifacts if "p0-synthetic-oracle-test-drafts" in path)
        artifacts[oracle_path] = artifacts[oracle_path].replace(
            b"### P0-SOURCE-001 | TD-SOURCE-001",
            b"### P0-SOURCE-001 | TD-SOURCE-002",
            1,
        )
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        problems = []

        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
            (ROOT / "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md").read_bytes(),
            audit_required=True,
        )

        self.assertTrue(
            any(
                "oracle draft: P0-SOURCE-001 oracle ID must be TD-SOURCE-001" in problem
                for problem in problems
            ),
            problems,
        )

    def test_v1_1_test_name_must_be_derived_from_its_case_id(self):
        candidate = json.loads((ROOT / DEFAULT_V1_1_CANDIDATE).read_text(encoding="utf-8"))
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        mapping_path = next(path for path in artifacts if "test-mapping-draft" in path)
        artifacts[mapping_path] = artifacts[mapping_path].replace(
            b"| P0-SOURCE-001 | `./internal/evidence` | `TestP0Source001` |",
            b"| P0-SOURCE-001 | `./internal/evidence` | `TestP0Source099` |",
            1,
        )
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        problems = []

        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
            (ROOT / "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md").read_bytes(),
            audit_required=True,
        )

        self.assertTrue(
            any(
                "test mapping draft: P0-SOURCE-001 test name must be TestP0Source001" in problem
                for problem in problems
            ),
            problems,
        )

    def test_v1_1_requires_the_bound_active_spec_audit(self):
        candidate = json.loads((ROOT / DEFAULT_V1_1_CANDIDATE).read_text(encoding="utf-8"))
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
            if "active-p0-spec-mapping-audit" not in item["path"]
        }
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        problems = []

        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
            (ROOT / "docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md").read_bytes(),
            audit_required=True,
        )

        self.assertTrue(any("active-spec mapping audit artifact is missing" in problem for problem in problems), problems)

    def test_candidate_rejects_ambiguous_duplicate_crosswalk_artifacts(self):
        candidate = json.loads((ROOT / DEFAULT_CANDIDATE).read_text(encoding="utf-8"))
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        crosswalk_path = next(path for path in artifacts if "case-mapping-review" in path)
        artifacts["docs/evidence/p0/older-case-mapping-review.md"] = artifacts[crosswalk_path]
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        problems = []

        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
        )

        self.assertTrue(
            any("multiple row-level case mapping review artifacts" in problem for problem in problems),
            problems,
        )

    def test_oracle_draft_rejects_an_empty_required_field(self):
        candidate = json.loads((ROOT / DEFAULT_CANDIDATE).read_text(encoding="utf-8"))
        artifacts = {
            item["path"]: (ROOT / item["path"]).read_bytes()
            for item in candidate["artifacts"]
        }
        oracle_path = next(path for path in artifacts if "p0-synthetic-oracle-test-drafts" in path)
        artifacts[oracle_path] = artifacts[oracle_path].replace(
            b"**Synthetic test draft:** Record fixture",
            b"**Synthetic test draft:** \nRecord fixture",
            1,
        )
        manifest = json.loads((ROOT / "fixtures/p0-manifest.json").read_text(encoding="utf-8"))
        problems = []

        _check_draft_coverage(
            artifacts,
            {case["case_id"] for case in manifest["cases"]},
            problems,
        )

        self.assertTrue(
            any("P0-SOURCE-001 has an empty Synthetic test draft field" in problem for problem in problems),
            problems,
        )

    def _prepare_candidate(self):
        index_path = "docs/evidence/p0/requirements.md"
        index_bytes = b"# Synthetic adopted index v0.6\n"
        (self.root / index_path).parent.mkdir(parents=True, exist_ok=True)
        (self.root / index_path).write_bytes(index_bytes)
        manifest = {
            "manifest_version": "candidate-0.1",
            "status": "NOT_TESTED",
            "requirement_index_adoption": {
                "status": "ADOPTED",
                "version": "v0.6",
                "path": index_path,
                "sha256": hashlib.sha256(index_bytes).hexdigest(),
            },
            "cases": [
                {
                    "case_id": f"P0-SYNTHETIC-{index:03}",
                    "status": "NOT_TESTED",
                    "build_hash": None,
                    "requirement_ref": None,
                }
                for index in range(1, 51)
            ],
        }
        manifest_bytes = write_json(self.root / "fixtures" / "p0-manifest.json", manifest)
        preflight = {
            "ready_for_mapped_test_execution": False,
            "mapped_tests_executed": False,
            "provider_calls_made": False,
            "case_count": 50,
            "manifest_statuses": {"NOT_TESTED": 50},
            "manifest_sha256": hashlib.sha256(manifest_bytes).hexdigest(),
            "requirement_index_sha256": hashlib.sha256(index_bytes).hexdigest(),
        }
        preflight_bytes = write_json(self.p0 / "preflight.json", preflight)
        case_ids = [case["case_id"] for case in manifest["cases"]]
        oracle_path = "docs/evidence/p0/2026-11-01-p0-synthetic-oracle-test-drafts-v0.4.md"
        oracle_text = ["# Synthetic oracle draft", ""]
        for index, case_id in enumerate(case_ids, start=1):
            category, number = case_id.removeprefix("P0-").rsplit("-", 1)
            oracle_text.extend(
                [
                    f"### {case_id} | TD-{category}-{number}",
                    "**Approved anchor:** synthetic fixture",
                    "**Synthetic test draft:** use bounded synthetic input",
                    "**Independent oracle:** independently compare exact expected state",
                    "",
                ]
            )
        oracle_bytes = ("\n".join(oracle_text) + "\n").encode("utf-8")
        (self.root / oracle_path).write_bytes(oracle_bytes)

        mapping_path = "docs/evidence/p0/2026-11-01-test-mapping-draft-v0.4.md"
        mapping_lines = ["# Proposed test mapping", ""]
        for index, case_id in enumerate(case_ids, start=1):
            mapping_lines.append(f"| {case_id} | `./internal/evidence` | `TestP0Case{index:03d}` | synthetic |")
        mapping_lines.append("")
        for index in range(1, 9):
            mapping_lines.append(f"| MCP-P0-{index:03d} | `./internal/mcp` | `TestMCPP{index:04d}` | synthetic |")
        mapping_bytes = ("\n".join(mapping_lines) + "\n").encode("utf-8")
        (self.root / mapping_path).write_bytes(mapping_bytes)
        case_mapping_path = "docs/evidence/p0/2026-11-01-case-mapping-review-draft-v0.4.md"
        case_mapping_lines = ["# Proposed case mapping review", ""]
        for case_id in case_ids:
            case_mapping_lines.append(f"| {case_id} | synthetic mapping draft | pending |")
        case_mapping_bytes = ("\n".join(case_mapping_lines) + "\n").encode("utf-8")
        (self.root / case_mapping_path).write_bytes(case_mapping_bytes)
        mcp_path = "docs/evidence/p0/2026-11-01-mcp-p0-semantic-drafts-v0.4.md"
        mcp_lines = ["# MCP semantic drafts", ""]
        for index in range(1, 9):
            mcp_lines.extend(
                [
                    f"### MCP-P0-{index:03d} - synthetic candidate {index}",
                    "- **Reference:** pinned protocol",
                    "- **Synthetic setup:** fake request",
                    "- **Expected behavior:** fail closed",
                    "- **Independent oracle:** inspect fixture ledger",
                    "- **Forbidden behavior:** authority bypass",
                    "",
                ]
            )
        mcp_bytes = ("\n".join(mcp_lines) + "\n").encode("utf-8")
        (self.root / mcp_path).write_bytes(mcp_bytes)
        candidate = {
            "schema_version": "bhg.p0-owner-review-candidate.v1",
            "candidate_id": "bhg.p0-owner-review.v0.test",
            "created_at": "2026-11-01",
            "status": "draft_not_adopted",
            "review_scope": {
                "existing_manifest_case_count": 50,
                "mcp_candidate_case_count": 8,
                "manifest_status": "NOT_TESTED",
                "mapped_tests_executed": False,
                "provider_calls_made": False,
            },
            "baseline": {
                "manifest_path": "fixtures/p0-manifest.json",
                "manifest_version": "candidate-0.1",
                "manifest_sha256": hashlib.sha256(manifest_bytes).hexdigest(),
                "requirement_index_path": index_path,
                "requirement_index_sha256": hashlib.sha256(index_bytes).hexdigest(),
            },
            "artifacts": [
                {
                    "path": oracle_path,
                    "sha256": hashlib.sha256(oracle_bytes).hexdigest(),
                    "role": "synthetic oracle draft",
                },
                {
                    "path": mapping_path,
                    "sha256": hashlib.sha256(mapping_bytes).hexdigest(),
                    "role": "proposed test mapping draft",
                },
                {
                    "path": case_mapping_path,
                    "sha256": hashlib.sha256(case_mapping_bytes).hexdigest(),
                    "role": "proposed row-level requirement mapping draft",
                },
                {
                    "path": mcp_path,
                    "sha256": hashlib.sha256(mcp_bytes).hexdigest(),
                    "role": "eight MCP synthetic semantic drafts",
                }
            ],
            "current_preflight": {
                "path": "docs/evidence/p0/preflight.json",
                "sha256": hashlib.sha256(preflight_bytes).hexdigest(),
                "mapped_execution_ready": False,
                "mapped_tests_executed": False,
                "provider_calls_made": False,
                "not_tested_rows": 50,
            },
        }
        candidate_bytes = write_json(self.root / self.candidate_path, candidate)
        candidate_digest = hashlib.sha256(candidate_bytes).hexdigest()
        bt = chr(96)
        packet = (
            f"Candidate: {bt}{candidate['candidate_id']}{bt}\n"
            f"Candidate SHA-256: {bt}{candidate_digest}{bt}\n\n"
            f"| Requirement index | v0.6, SHA-256 {bt}{candidate['baseline']['requirement_index_sha256']}{bt} |\n"
            f"| Existing manifest | {bt}fixtures/p0-manifest.json{bt}, candidate-0.1, SHA-256 {bt}{candidate['baseline']['manifest_sha256']}{bt} |\n"
            f"| Current preflight | {bt}docs/evidence/p0/preflight.json{bt}, SHA-256 {bt}{candidate['current_preflight']['sha256']}{bt} |\n"
        )
        packet += "".join(
            f"| {bt}{Path(artifact['path']).name}{bt} | {bt}{artifact['sha256']}{bt} |\n"
            for artifact in candidate["artifacts"]
        )
        (self.root / self.packet_path).write_text(packet, encoding="utf-8", newline="\n")

    def test_current_candidate_and_frozen_manifest_pass_integrity_check(self):
        problems, candidate = validate_candidate(self.root, self.candidate_path, self.packet_path)
        self.assertEqual(problems, [])
        self.assertEqual(candidate["candidate_id"], "bhg.p0-owner-review.v0.test")

    def test_candidate_cannot_rebind_requirement_index_away_from_manifest_adoption(self):
        candidate_path = self.root / self.candidate_path
        candidate = json.loads(candidate_path.read_text(encoding="utf-8"))
        alternate_index_path = "docs/evidence/p0/alternate-requirements.md"
        (self.root / alternate_index_path).write_bytes(
            (self.root / "docs/evidence/p0/requirements.md").read_bytes()
        )
        candidate["baseline"]["requirement_index_path"] = alternate_index_path
        candidate_bytes = write_json(candidate_path, candidate)

        packet_path = self.root / self.packet_path
        packet = packet_path.read_text(encoding="utf-8")
        packet = re.sub(
            r"(?m)^Candidate SHA-256: `[^`]+`$",
            f"Candidate SHA-256: `{hashlib.sha256(candidate_bytes).hexdigest()}`",
            packet,
        )
        packet_path.write_text(packet, encoding="utf-8", newline="\n")

        problems, _ = validate_candidate(self.root, self.candidate_path, self.packet_path)

        self.assertTrue(
            any("requirement-index path differs from frozen manifest adoption" in problem for problem in problems),
            problems,
        )

    def test_changed_bound_artifact_is_detected(self):
        (self.p0 / "2026-11-01-p0-synthetic-oracle-test-drafts-v0.4.md").write_text("# changed\n", encoding="utf-8", newline="\n")
        problems, _ = validate_candidate(self.root, self.candidate_path, self.packet_path)
        self.assertTrue(any("SHA-256 mismatch" in problem for problem in problems), problems)

    def test_oracle_draft_must_cover_exact_manifest_rows(self):
        oracle_path = self.p0 / "2026-11-01-p0-synthetic-oracle-test-drafts-v0.4.md"
        oracle = oracle_path.read_text(encoding="utf-8")
        oracle_path.write_text(
            oracle.replace("P0-SYNTHETIC-001 | TD-SYNTHETIC-001", "P0-SYNTHETIC-999 | TD-SYNTHETIC-001", 1),
            encoding="utf-8",
            newline="\n",
        )
        problems, _ = validate_candidate(self.root, self.candidate_path, self.packet_path)
        self.assertTrue(any("oracle draft: headings do not exactly cover" in problem for problem in problems), problems)

    def test_test_mapping_must_have_unique_names(self):
        mapping_path = self.p0 / "2026-11-01-test-mapping-draft-v0.4.md"
        mapping = mapping_path.read_text(encoding="utf-8")
        mapping_path.write_text(
            mapping.replace("TestP0Case002", "TestP0Case001", 1),
            encoding="utf-8",
            newline="\n",
        )
        problems, _ = validate_candidate(self.root, self.candidate_path, self.packet_path)
        self.assertTrue(any("proposed P0 test names are not unique" in problem for problem in problems), problems)

    def test_mcp_semantic_draft_must_cover_all_candidate_rows(self):
        mcp_path = self.p0 / "2026-11-01-mcp-p0-semantic-drafts-v0.4.md"
        mcp_text = mcp_path.read_text(encoding="utf-8")
        mcp_path.write_text(
            mcp_text.replace("MCP-P0-001 -", "MCP-P0-009 -", 1),
            encoding="utf-8",
            newline="\n",
        )
        problems, _ = validate_candidate(self.root, self.candidate_path, self.packet_path)
        self.assertTrue(any("MCP semantic draft: eight unique candidate headings" in problem for problem in problems), problems)

    def test_manifest_change_is_detected_without_promoting_any_case(self):
        manifest_path = self.root / "fixtures" / "p0-manifest.json"
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        manifest["cases"][0]["status"] = "PASS"
        write_json(manifest_path, manifest)
        problems, _ = validate_candidate(self.root, self.candidate_path, self.packet_path)
        self.assertTrue(any("manifest: SHA-256 mismatch" in problem for problem in problems), problems)
        self.assertTrue(any("case status/build identity was changed" in problem for problem in problems), problems)

    def test_preflight_claiming_provider_calls_is_rejected(self):
        preflight_path = self.p0 / "preflight.json"
        preflight = json.loads(preflight_path.read_text(encoding="utf-8"))
        preflight["provider_calls_made"] = True
        write_json(preflight_path, preflight)
        problems, _ = validate_candidate(self.root, self.candidate_path, self.packet_path)
        self.assertTrue(any("current preflight: SHA-256 mismatch" in problem for problem in problems), problems)
        self.assertTrue(any("preflight: expected zero mapped tests and provider calls" in problem for problem in problems), problems)

    def test_owner_packet_stale_candidate_digest_is_rejected(self):
        bt = chr(96)
        packet = (
            f"Candidate: {bt}bhg.p0-owner-review.v0.test{bt}\n"
            f"Candidate SHA-256: {bt}{'0' * 64}{bt}\n"
        )
        (self.root / self.packet_path).write_text(packet, encoding="utf-8", newline="\n")
        problems, _ = validate_candidate(self.root, self.candidate_path, self.packet_path)
        self.assertTrue(any("candidate SHA-256 is stale" in problem for problem in problems), problems)

    def test_owner_packet_stale_preflight_digest_is_rejected(self):
        packet_path = self.root / self.packet_path
        packet = packet_path.read_text(encoding="utf-8")
        preflight_digest = json.loads(
            (self.p0 / "candidate.json").read_text(encoding="utf-8")
        )["current_preflight"]["sha256"]
        packet_path.write_text(packet.replace(preflight_digest, "0" * 64), encoding="utf-8", newline="\n")
        problems, _ = validate_candidate(self.root, self.candidate_path, self.packet_path)
        self.assertTrue(any("digest row is missing or stale for Current preflight" in problem for problem in problems), problems)

    def test_candidate_cannot_read_outside_allowlisted_paths(self):
        candidate_path = self.p0 / "candidate.json"
        candidate = json.loads(candidate_path.read_text(encoding="utf-8"))
        candidate["baseline"]["manifest_path"] = ".env"
        write_json(candidate_path, candidate)
        problems, _ = validate_candidate(self.root, self.candidate_path, self.packet_path)
        self.assertTrue(any("baseline must bind the frozen P0 manifest path" in problem for problem in problems), problems)
        self.assertTrue(any("artifact path is outside the P0 review allowlist" in problem for problem in problems), problems)


if __name__ == "__main__":
    unittest.main()
