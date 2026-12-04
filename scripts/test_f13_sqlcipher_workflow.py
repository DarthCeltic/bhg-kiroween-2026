import re
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]


class F13SqlCipherWorkflowTests(unittest.TestCase):
    def setUp(self):
        self.workflow = (ROOT / ".github/workflows/f13-sqlcipher-420-windows.yml").read_text(encoding="utf-8")
        self.readme = (ROOT / "storage-spikes/sqlcipher-4.20.0/README.md").read_text(encoding="utf-8")

    def test_checkout_credentials_are_not_persisted_before_external_build_code_runs(self):
        checkout_start = self.workflow.index("- name: Check out BHG")
        checkout_end = self.workflow.index("- name:", checkout_start + 1)
        checkout_step = self.workflow[checkout_start:checkout_end]
        configure_position = self.workflow.index("./configure --prefix=")

        self.assertIn("persist-credentials: false", checkout_step)
        self.assertLess(checkout_start, configure_position)
        self.assertIn("persist-credentials: false", self.readme)
        self.assertIn("checkout token is not retained", self.readme)

    def test_workflow_keeps_read_only_manual_synthetic_scope_and_pinned_source(self):
        self.assertIn("workflow_dispatch:", self.workflow)
        self.assertIn("confirm_synthetic_only:", self.workflow)
        self.assertIn("if: inputs.confirm_synthetic_only == true", self.workflow)
        self.assertIn("contents: read", self.workflow)
        self.assertIn("annotated_tag_object", self.workflow)
        self.assertIn("peeled_source_commit", self.workflow)
        self.assertIn("product_driver_selected = $false", self.workflow)

    def test_manifest_retains_each_acceptance_stage_outcome(self):
        step_ids = (
            "checkout",
            "setup_go",
            "msys2_setup",
            "source_pin",
            "toolchain",
            "sqlcipher_build",
            "qualification",
        )
        for step_id in step_ids:
            self.assertIn(f"id: {step_id}", self.workflow)
            self.assertIn(f"steps.{step_id}.outcome", self.workflow)

        self.assertIn("workflow_job_status = $env:WORKFLOW_JOB_STATUS", self.workflow)
        self.assertIn("$pin = if (Test-Path $pinPath)", self.workflow)
        self.assertIn("else { $null }", self.workflow)
        self.assertIn("repository_checkout = $env:CHECKOUT_OUTCOME", self.workflow)
        self.assertIn("go_toolchain_setup = $env:GO_SETUP_OUTCOME", self.workflow)
        self.assertIn("msys2_ucrt64_setup = $env:MSYS2_SETUP_OUTCOME", self.workflow)
        self.assertIn("source_pin_and_license_check = $env:SOURCE_PIN_OUTCOME", self.workflow)
        self.assertIn("toolchain_and_package_capture = $env:TOOLCHAIN_OUTCOME", self.workflow)
        self.assertIn("sqlcipher_static_build = $env:SQLCIPHER_BUILD_OUTCOME", self.workflow)
        self.assertIn("cgo_build_and_synthetic_acceptance = $env:QUALIFICATION_OUTCOME", self.workflow)

    def test_license_comparison_normalizes_line_endings_and_trailing_spaces(self):
        line_ending_normalization = "-replace '\\r\\n?', \"`n\""
        trailing_whitespace_normalization = "-replace '[ \\t]+(?=\\n|$)', ''"
        self.assertEqual(self.workflow.count(line_ending_normalization), 2)
        self.assertEqual(self.workflow.count(trailing_whitespace_normalization), 2)
        self.assertIn(
            "license_texts_match_pinned_upstream_after_lf_and_trailing_horizontal_whitespace_normalization",
            self.workflow,
        )

        upstream = "first line  \r\nsecond line\t\r\n"
        retained = "first line\nsecond line\n"

        def normalize(text):
            normalized = re.sub(r"\r\n?", "\n", text)
            normalized = re.sub(r"[ \t]+(?=\n|$)", "", normalized)
            return normalized if normalized.endswith("\n") else normalized + "\n"

        self.assertEqual(normalize(upstream), normalize(retained))


class F13LocalServiceDPAPIWorkflowTests(unittest.TestCase):
    def setUp(self):
        self.workflow = (ROOT / ".github/workflows/f13-windows-localservice-dpapi.yml").read_text(encoding="utf-8")
        spike = ROOT / "storage-spikes/windows-localservice-dpapi"
        self.token_source = (spike / "internal/winprobe/restricted_token_windows.go").read_text(encoding="utf-8")
        self.token_test = (spike / "internal/winprobe/restricted_token_windows_test.go").read_text(encoding="utf-8")
        self.readme = (spike / "README.md").read_text(encoding="utf-8")

    def test_same_user_token_probe_runs_before_localservice_qualification(self):
        token_probe = self.workflow.index("Compare filtered same-user and LUA-token child startup")
        service_qualification = self.workflow.index("Run deterministic contract tests and build the disposable service")
        self.assertLess(token_probe, service_qualification)
        self.assertIn("go test -count=1 -timeout 60s -run '^TestRestrictedSameUserTokenLaunchesNonElevatedChild$' -v ./internal/winprobe", self.workflow)
        self.assertIn("if: inputs.confirm_synthetic_only == true", self.workflow)
        self.assertIn("retention-days: 30", self.workflow)
        self.assertIn("if: always()", self.workflow)

    def test_missing_linked_token_fallback_keeps_same_user_acceptance_constraints(self):
        for evidence in (
            "SourceTokenAccessMask",
            "SourceTokenElevationType",
            "SourceTokenIntegrityLevelRID",
            "LinkedTokenQueryErrorCode",
            "windows.TOKEN_ADJUST_DEFAULT",
            "windows.TokenElevationType",
            "windows.TokenIntegrityLevel",
            "lowerTokenIntegrityToMedium",
            "mediumIntegrityLevelRID",
            "identity.SameUser",
            "identity.TokenElevated",
            "tokenElevationTypeFull",
            "identity.AdministratorsDenyOnly",
            "validateRestrictedPeerElevationType",
            "assertPeerPrivilegeProfile",
        ):
            self.assertIn(evidence, self.token_source + self.token_test)
        self.assertRegex(self.token_source, r"errorNoSuchLogonSession\s*=\s*1312")
        self.assertIn("linked token", self.readme.lower())
        self.assertIn("no token or ACL requirement is relaxed", self.readme)


if __name__ == "__main__":
    unittest.main()
