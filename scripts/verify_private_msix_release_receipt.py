#!/usr/bin/env python3
"""Verify that retained private MSIX inventory files match the exact package."""

from __future__ import annotations

import argparse
import json
import re
import sys
from pathlib import Path
from typing import Any

from verify_private_msix_sbom import (
    QualificationError,
    find_syft_file_sha256,
    load_json,
    sha256_file,
    validate_product_manifest,
)


def _require(condition: bool, message: str) -> None:
    if not condition:
        raise QualificationError(message)


def verify_release_evidence(package_path: Path, evidence_dir: Path, expected_commit: str) -> dict[str, Any]:
    """Bind the package, build manifest, Syft inventory, and CycloneDX BOM."""
    if not re.fullmatch(r"[0-9a-f]{40}", expected_commit):
        raise QualificationError("expected commit must be a full lowercase Git SHA")
    if not package_path.is_file():
        raise QualificationError("private MSIX package is missing")
    if not evidence_dir.is_dir():
        raise QualificationError("private MSIX release-evidence directory is missing")

    package_hash = sha256_file(package_path)
    digest_sidecar = package_path.with_name(package_path.name + ".sha256")
    manifest_sidecar = package_path.with_name(package_path.name + ".bhg-build-manifest.json")
    _require(digest_sidecar.is_file(), "private MSIX SHA-256 sidecar is missing")
    _require(manifest_sidecar.is_file(), "private MSIX build-manifest sidecar is missing")
    digest_match = re.fullmatch(
        r"([0-9a-fA-F]{64})\s+" + re.escape(package_path.name),
        digest_sidecar.read_text(encoding="utf-8-sig").strip(),
    )
    _require(digest_match is not None, "private MSIX SHA-256 sidecar has an invalid format")
    _require(digest_match.group(1).lower() == package_hash, "private MSIX SHA-256 sidecar does not match package bytes")

    manifest = load_json(manifest_sidecar)
    validate_product_manifest(manifest)
    _require(manifest.get("repository_commit") == expected_commit, "package manifest commit differs from the expected build")

    stem = f"bhg-{expected_commit[:7]}"
    raw_path = evidence_dir / f"{stem}.syft.json"
    cdx_path = evidence_dir / f"{stem}.cdx.json"
    receipt_path = evidence_dir / f"{stem}.inventory-receipt.json"
    for path in (raw_path, cdx_path, receipt_path):
        _require(path.is_file() and path.stat().st_size > 0, f"private MSIX inventory evidence is missing: {path.name}")

    raw = load_json(raw_path)
    cdx = load_json(cdx_path)
    receipt = load_json(receipt_path)
    _require(receipt.get("source_commit") == expected_commit, "inventory receipt commit differs from the expected build")
    _require(receipt.get("package_sha256") == package_hash, "inventory receipt package digest differs from package bytes")
    _require(receipt.get("package_file") == package_path.name, "inventory receipt names a different MSIX package")
    _require(receipt.get("build_kind") == manifest.get("build_kind") == "private-product", "inventory receipt is not for the private product build")
    _require(receipt.get("go_build_tags") == ["bhg_sqlcipher"], "inventory receipt does not select the SQLCipher product build")
    _require(receipt.get("broker_sha256") == manifest.get("broker_sha256"), "broker digest differs between receipt and package manifest")
    _require(receipt.get("openssl_runtime_sha256") == manifest.get("openssl_runtime_sha256"), "OpenSSL digest differs between receipt and package manifest")
    _require(receipt.get("sqlcipher_release") == manifest.get("sqlcipher_release") == "v4.20.0", "SQLCipher release differs between receipt and package manifest")
    _require(receipt.get("sqlcipher_source_commit") == manifest.get("sqlcipher_source_commit"), "SQLCipher source commit differs between receipt and package manifest")
    _require(receipt.get("sqlcipher_static_library_sha256") == manifest.get("sqlcipher_static_library_sha256"), "SQLCipher static-library digest differs between receipt and package manifest")
    _require(
        receipt.get("native_static_sqlcipher_provenance") == "build manifest, pinned source commit, and verified static-library SHA-256",
        "receipt does not retain the native static SQLCipher provenance boundary",
    )
    _require(receipt.get("syft_version") == "1.56.0", "inventory receipt does not identify pinned Syft 1.56.0")
    _require(receipt.get("syft_raw_json_file") == raw_path.name, "inventory receipt names a different raw Syft inventory")
    _require(receipt.get("cyclonedx_file") == cdx_path.name, "inventory receipt names a different CycloneDX BOM")
    _require(receipt.get("syft_raw_json_sha256") == sha256_file(raw_path), "raw Syft inventory digest differs from receipt")
    _require(receipt.get("cyclonedx_sha256") == sha256_file(cdx_path), "CycloneDX BOM digest differs from receipt")
    _require(receipt.get("manifest_sidecar_sha256") == sha256_file(manifest_sidecar), "manifest sidecar digest differs from inventory receipt")
    _require(receipt.get("build_manifest_sha256") == sha256_file(manifest_sidecar), "package manifest digest differs from inventory receipt")
    _require(receipt.get("external_license_enrichment") is False, "Syft external license enrichment must remain disabled")
    _require(receipt.get("update_checks") is False, "Syft update checks must remain disabled")
    _require(
        all(isinstance(receipt.get(key), int) and receipt[key] > 0 for key in ("package_inventory_count", "file_inventory_count", "payload_file_match_count")),
        "inventory receipt has an empty package, file, or payload-match count",
    )
    archive_only = receipt.get("archive_only_entries")
    _require(archive_only == ["[Content_Types].xml"], "inventory receipt reports unexpected archive-only MSIX entries")

    _require(raw.get("descriptor", {}).get("version") == "1.56.0", "raw Syft inventory version is not 1.56.0")
    _require(raw.get("source", {}).get("name") == "BHG", "raw Syft inventory source name differs")
    _require(raw.get("source", {}).get("version") == expected_commit, "raw Syft inventory source commit differs")
    _require(find_syft_file_sha256(raw, str(manifest["broker"])) == manifest["broker_sha256"], "Syft broker digest differs from package manifest")
    _require(
        find_syft_file_sha256(raw, str(manifest["openssl_runtime"])) == manifest["openssl_runtime_sha256"],
        "Syft OpenSSL digest differs from package manifest",
    )

    _require(cdx.get("bomFormat") == "CycloneDX" and cdx.get("specVersion") == "1.7", "CycloneDX BOM format or version differs")
    component = cdx.get("metadata", {}).get("component", {})
    _require(component.get("name") == "BHG" and component.get("version") == expected_commit, "CycloneDX BOM source identity differs")

    return {
        "source_commit": expected_commit,
        "package_file": package_path.name,
        "package_sha256": package_hash,
        "broker_sha256": manifest["broker_sha256"],
        "openssl_runtime_sha256": manifest["openssl_runtime_sha256"],
        "sqlcipher_release": manifest["sqlcipher_release"],
        "sqlcipher_source_commit": manifest["sqlcipher_source_commit"],
        "sqlcipher_static_library_sha256": manifest["sqlcipher_static_library_sha256"],
        "syft_version": "1.56.0",
        "syft_raw_json_sha256": receipt["syft_raw_json_sha256"],
        "cyclonedx_sha256": receipt["cyclonedx_sha256"],
        "payload_file_match_count": receipt["payload_file_match_count"],
        "inventory_receipt": receipt_path.name,
    }


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--package", required=True, type=Path)
    parser.add_argument("--evidence-dir", required=True, type=Path)
    parser.add_argument("--expected-commit", required=True)
    arguments = parser.parse_args()
    try:
        result = verify_release_evidence(arguments.package, arguments.evidence_dir, arguments.expected_commit)
        print(json.dumps(result, indent=2))
        return 0
    except (QualificationError, OSError, json.JSONDecodeError) as error:
        print(f"private MSIX release evidence verification failed: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
