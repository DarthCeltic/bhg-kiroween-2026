import importlib.util
import json
import tempfile
import unittest
from pathlib import Path


MODULE_PATH = Path(__file__).with_name("verify_private_msix_release_receipt.py")
SPEC = importlib.util.spec_from_file_location("verify_private_msix_release_receipt", MODULE_PATH)
assert SPEC is not None and SPEC.loader is not None
RECEIPT = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(RECEIPT)


class PrivateMsixReleaseReceiptTests(unittest.TestCase):
    def test_exact_product_package_inventory_and_native_provenance_pass(self):
        with tempfile.TemporaryDirectory() as temporary:
            paths = self._write_candidate(Path(temporary))
            result = RECEIPT.verify_release_evidence(paths["package"], paths["evidence"], paths["commit"])
            self.assertEqual(paths["commit"], result["source_commit"])
            self.assertEqual(3, result["payload_file_match_count"])

    def test_changed_package_bytes_fail_even_when_receipt_is_unchanged(self):
        with tempfile.TemporaryDirectory() as temporary:
            paths = self._write_candidate(Path(temporary))
            paths["package"].write_bytes(b"tampered MSIX")
            with self.assertRaisesRegex(RECEIPT.QualificationError, "SHA-256 sidecar does not match"):
                RECEIPT.verify_release_evidence(paths["package"], paths["evidence"], paths["commit"])

    def test_wrong_commit_and_changed_cyclonedx_bytes_fail(self):
        with tempfile.TemporaryDirectory() as temporary:
            paths = self._write_candidate(Path(temporary))
            with self.assertRaisesRegex(RECEIPT.QualificationError, "manifest commit differs"):
                RECEIPT.verify_release_evidence(paths["package"], paths["evidence"], "e" * 40)
            paths["cdx"].write_text("{}", encoding="utf-8")
            with self.assertRaisesRegex(RECEIPT.QualificationError, "CycloneDX BOM digest differs"):
                RECEIPT.verify_release_evidence(paths["package"], paths["evidence"], paths["commit"])

    def _write_candidate(self, root):
        import hashlib

        root.mkdir(parents=True, exist_ok=True)
        package = root / "BHG-1.0.0.0-unsigned.msix"
        package.write_bytes(b"synthetic private MSIX bytes")
        package_digest = hashlib.sha256(package.read_bytes()).hexdigest()
        (root / (package.name + ".sha256")).write_text(f"{package_digest}  {package.name}\n", encoding="utf-8")
        commit = "a" * 40
        manifest = {
            "build_kind": "private-product",
            "go_build_tags": ["bhg_sqlcipher"],
            "sqlcipher_release": "v4.20.0",
            "sqlcipher_source_commit": "355d4db92d3404e71faa8088d071a71d767807f4",
            "protected_store_opener": "internal/platform/windowsprotectedstore.OpenProtectedStore",
            "repository_commit": commit,
            "broker": "bhg.exe",
            "broker_sha256": "b" * 64,
            "openssl_runtime": "libcrypto-3-x64.dll",
            "openssl_runtime_sha256": "c" * 64,
            "sqlcipher_static_library_sha256": "d" * 64,
        }
        manifest_path = root / (package.name + ".bhg-build-manifest.json")
        manifest_path.write_text(json.dumps(manifest, sort_keys=True) + "\n", encoding="utf-8")
        manifest_digest = hashlib.sha256(manifest_path.read_bytes()).hexdigest()
        evidence = root / "release-evidence"
        evidence.mkdir()
        raw_path = evidence / f"bhg-{commit[:7]}.syft.json"
        raw = {
            "descriptor": {"version": "1.56.0"},
            "source": {"name": "BHG", "version": commit},
            "artifacts": [{"name": "fixture-package"}],
            "files": [
                {"location": {"path": "/bhg.exe"}, "digests": [{"algorithm": "sha256", "value": "b" * 64}]},
                {"location": {"path": "/libcrypto-3-x64.dll"}, "digests": [{"algorithm": "sha256", "value": "c" * 64}]},
            ],
        }
        raw_path.write_text(json.dumps(raw), encoding="utf-8")
        cdx_path = evidence / f"bhg-{commit[:7]}.cdx.json"
        cdx = {"bomFormat": "CycloneDX", "specVersion": "1.7", "metadata": {"component": {"name": "BHG", "version": commit}}}
        cdx_path.write_text(json.dumps(cdx), encoding="utf-8")
        receipt = {
            "source_commit": commit,
            "package_file": package.name,
            "package_sha256": package_digest,
            "build_kind": "private-product",
            "go_build_tags": ["bhg_sqlcipher"],
            "broker_sha256": "b" * 64,
            "openssl_runtime_sha256": "c" * 64,
            "sqlcipher_release": "v4.20.0",
            "sqlcipher_source_commit": manifest["sqlcipher_source_commit"],
            "sqlcipher_static_library_sha256": "d" * 64,
            "native_static_sqlcipher_provenance": "build manifest, pinned source commit, and verified static-library SHA-256",
            "syft_version": "1.56.0",
            "syft_raw_json_file": raw_path.name,
            "cyclonedx_file": cdx_path.name,
            "syft_raw_json_sha256": hashlib.sha256(raw_path.read_bytes()).hexdigest(),
            "cyclonedx_sha256": hashlib.sha256(cdx_path.read_bytes()).hexdigest(),
            "manifest_sidecar_sha256": manifest_digest,
            "build_manifest_sha256": manifest_digest,
            "external_license_enrichment": False,
            "update_checks": False,
            "package_inventory_count": 1,
            "file_inventory_count": 2,
            "payload_file_match_count": 3,
            "archive_only_entries": ["[Content_Types].xml"],
        }
        (evidence / f"bhg-{commit[:7]}.inventory-receipt.json").write_text(json.dumps(receipt), encoding="utf-8")
        return {"package": package, "evidence": evidence, "commit": commit, "cdx": cdx_path}


if __name__ == "__main__":
    unittest.main()
