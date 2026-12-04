import importlib.util
import tempfile
import unittest
import zipfile
from pathlib import Path


MODULE_PATH = Path(__file__).with_name("verify_private_msix_sbom.py")
SPEC = importlib.util.spec_from_file_location("verify_private_msix_sbom", MODULE_PATH)
assert SPEC is not None and SPEC.loader is not None
SBOM = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(SBOM)


class PrivateMsixSbomTests(unittest.TestCase):
    def test_archive_payload_matches_extracted_bytes_and_only_allows_content_types_metadata(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            package = root / "candidate.msix"
            unpacked = root / "unpacked"
            unpacked.mkdir()
            (unpacked / "bhg.exe").write_bytes(b"synthetic broker bytes")
            (unpacked / "Assets").mkdir()
            (unpacked / "Assets" / "StoreLogo.png").write_bytes(b"synthetic logo bytes")
            with zipfile.ZipFile(package, "w") as archive:
                archive.writestr("bhg.exe", b"synthetic broker bytes")
                archive.writestr("Assets/StoreLogo.png", b"synthetic logo bytes")
                archive.writestr("[Content_Types].xml", b"<Types/>")

            result = SBOM.verify_package_contents(package, unpacked)

            self.assertEqual(2, result["matched_file_count"])
            self.assertEqual(["[Content_Types].xml"], result["archive_only_entries"])
            self.assertEqual(2, result["unpacked_file_count"])

    def test_archive_entry_tampering_fails_closed(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            package = root / "candidate.msix"
            unpacked = root / "unpacked"
            unpacked.mkdir()
            (unpacked / "bhg.exe").write_bytes(b"extracted")
            with zipfile.ZipFile(package, "w") as archive:
                archive.writestr("bhg.exe", b"different packaged bytes")
                archive.writestr("[Content_Types].xml", b"<Types/>")

            with self.assertRaisesRegex(SBOM.QualificationError, "differ from MSIX entry"):
                SBOM.verify_package_contents(package, unpacked)

    def test_package_tags_must_select_product_sqlcipher_without_acceptance_test_tag(self):
        valid = {
            "build_kind": "private-product",
            "go_build_tags": ["bhg_sqlcipher"],
            "sqlcipher_release": "v4.20.0",
            "sqlcipher_source_commit": "355d4db92d3404e71faa8088d071a71d767807f4",
            "protected_store_opener": "internal/platform/windowsprotectedstore.OpenProtectedStore",
            "repository_commit": "a" * 40,
            "broker_sha256": "b" * 64,
            "openssl_runtime_sha256": "c" * 64,
            "sqlcipher_static_library_sha256": "d" * 64,
        }
        SBOM.validate_product_manifest(valid)
        scalar_tag_manifest = {**valid, "go_build_tags": "bhg_sqlcipher"}
        SBOM.validate_product_manifest(scalar_tag_manifest)
        invalid = {**valid, "go_build_tags": ["bhg_sqlcipher", "bhgproductacceptance"]}
        with self.assertRaisesRegex(SBOM.QualificationError, "package tags differ"):
            SBOM.validate_product_manifest(invalid)

    def test_syft_file_hash_requires_one_exact_sha256_record(self):
        document = {
            "files": [
                {
                    "location": {"path": "/bhg.exe"},
                    "digests": [{"algorithm": "sha256", "value": "a" * 64}],
                }
            ]
        }
        self.assertEqual("a" * 64, SBOM.find_syft_file_sha256(document, "bhg.exe"))
        document["files"].append(document["files"][0])
        with self.assertRaisesRegex(SBOM.QualificationError, "lacks one SHA-256"):
            SBOM.find_syft_file_sha256(document, "bhg.exe")


if __name__ == "__main__":
    unittest.main()
