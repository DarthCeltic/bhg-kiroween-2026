#!/usr/bin/env python3
"""Create a private, hash-bound inventory for a verified BHG MSIX."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import subprocess
import sys
import zipfile
from pathlib import Path, PurePosixPath
from typing import Any


ROOT = Path(__file__).resolve().parents[1]
PIN_PATH = Path(__file__).with_name("private-syft-pin.json")
EXPECTED_PRODUCT_TAGS = ["bhg_sqlcipher"]
ARCHIVE_ONLY_ENTRIES = {"[Content_Types].xml"}
REQUIRED_SYFT_FILES = {"bhg.exe", "libcrypto-3-x64.dll"}


class QualificationError(RuntimeError):
    """Raised when package, manifest, and inventory evidence disagree."""


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def sha256_stream(stream: Any) -> str:
    digest = hashlib.sha256()
    for block in iter(lambda: stream.read(1024 * 1024), b""):
        digest.update(block)
    return digest.hexdigest()


def normalized_package_path(value: str) -> str:
    return str(PurePosixPath(value.replace("\\", "/"))).lstrip("./").casefold()


def verify_package_contents(package_path: Path, unpacked_root: Path) -> dict[str, Any]:
    """Require exact bytes for every package entry and a single metadata exception."""
    if not package_path.is_file():
        raise QualificationError(f"MSIX package is missing: {package_path}")
    if not unpacked_root.is_dir():
        raise QualificationError(f"unpacked package directory is missing: {unpacked_root}")

    unpacked_files: dict[str, Path] = {}
    for path in unpacked_root.rglob("*"):
        if path.is_symlink():
            raise QualificationError(f"symlink in unpacked MSIX payload: {path.name}")
        if path.is_file():
            relative = path.relative_to(unpacked_root).as_posix()
            key = normalized_package_path(relative)
            if key in unpacked_files:
                raise QualificationError(f"case-colliding unpacked package entries: {relative}")
            unpacked_files[key] = path

    checked = 0
    package_paths: set[str] = set()
    archive_only: list[str] = []
    with zipfile.ZipFile(package_path, "r") as archive:
        for entry in archive.infolist():
            if entry.is_dir():
                continue
            relative = entry.filename
            key = normalized_package_path(relative)
            if key in package_paths:
                raise QualificationError(f"duplicate package entry: {relative}")
            package_paths.add(key)
            if relative in ARCHIVE_ONLY_ENTRIES:
                archive_only.append(relative)
                continue
            target = unpacked_files.get(key)
            if target is None:
                raise QualificationError(f"package entry is missing after unpack: {relative}")
            with archive.open(entry, "r") as packaged, target.open("rb") as extracted:
                package_digest = sha256_stream(packaged)
                extracted_digest = sha256_stream(extracted)
            if package_digest != extracted_digest:
                raise QualificationError(f"unpacked bytes differ from MSIX entry: {relative}")
            checked += 1

    if archive_only != sorted(ARCHIVE_ONLY_ENTRIES):
        raise QualificationError(
            "unexpected archive-only entries: " + ", ".join(sorted(archive_only))
        )
    if len(package_paths) - len(archive_only) != len(unpacked_files):
        raise QualificationError(
            "unpacked payload contains entries absent from the MSIX archive"
        )
    return {
        "matched_file_count": checked,
        "archive_only_entries": sorted(archive_only),
        "unpacked_file_count": len(unpacked_files),
    }


def load_json(path: Path) -> dict[str, Any]:
    try:
        value = json.loads(path.read_text(encoding="utf-8-sig"))
    except (OSError, json.JSONDecodeError) as error:
        raise QualificationError(f"cannot read JSON evidence {path.name}: {error}") from error
    if not isinstance(value, dict):
        raise QualificationError(f"JSON evidence must be an object: {path.name}")
    return value


def validate_product_manifest(manifest: dict[str, Any]) -> None:
    if manifest.get("build_kind") != "private-product":
        raise QualificationError("SBOM is restricted to a private-product package")
    tags = manifest.get("go_build_tags")
    if isinstance(tags, str):
        tags = [tags]
    if tags != EXPECTED_PRODUCT_TAGS:
        raise QualificationError("package tags differ from the SQLCipher private product build")
    if manifest.get("sqlcipher_release") != "v4.20.0":
        raise QualificationError("package does not identify the pinned SQLCipher release")
    if manifest.get("sqlcipher_source_commit") != "355d4db92d3404e71faa8088d071a71d767807f4":
        raise QualificationError("package SQLCipher source differs from the reviewed pin")
    if manifest.get("protected_store_opener") != "internal/platform/windowsprotectedstore.OpenProtectedStore":
        raise QualificationError("package manifest does not name the protected-store opener")
    for key in ("repository_commit", "broker_sha256", "openssl_runtime_sha256", "sqlcipher_static_library_sha256"):
        if not isinstance(manifest.get(key), str) or not re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", manifest[key]):
            raise QualificationError(f"package manifest has invalid {key}")


def find_syft_file_sha256(document: dict[str, Any], expected_name: str) -> str:
    matches: list[str] = []
    for record in document.get("files", []):
        location = record.get("location", {}).get("path", "")
        if normalized_package_path(location) != expected_name.casefold():
            continue
        for digest in record.get("digests", []):
            if digest.get("algorithm", "").casefold() == "sha256":
                matches.append(str(digest.get("value", "")).lower())
    if len(matches) != 1 or not re.fullmatch(r"[0-9a-f]{64}", matches[0]):
        raise QualificationError(f"Syft file inventory lacks one SHA-256 record for {expected_name}")
    return matches[0]


def verify_syft_archive(syft_archive: Path, pin: dict[str, Any]) -> str:
    if not syft_archive.is_file():
        raise QualificationError("pinned Syft release archive is missing")
    if syft_archive.name.casefold() != str(pin["windows_amd64_archive"]).casefold():
        raise QualificationError("Syft archive filename does not match the checked-in pin")
    actual = sha256_file(syft_archive)
    expected = str(pin["windows_amd64_archive_sha256"]).lower()
    if actual != expected:
        raise QualificationError("Syft release archive hash differs from the checked-in pin")
    return actual


def run_syft(syft_path: Path, unpacked_root: Path, commit: str, raw_path: Path, cdx_path: Path) -> None:
    if not syft_path.is_file():
        raise QualificationError("pinned Syft executable is missing")
    environment = os.environ.copy()
    environment.update(
        {
            "SYFT_CHECK_FOR_APP_UPDATE": "false",
            "SYFT_GOLANG_SEARCH_REMOTE_LICENSES": "false",
            "SYFT_JAVASCRIPT_SEARCH_REMOTE_LICENSES": "false",
            "SYFT_PYTHON_SEARCH_REMOTE_LICENSES": "false",
            "SYFT_ENRICH": "",
        }
    )
    command = [
        str(syft_path),
        "scan",
        f"dir:{unpacked_root}",
        "--source-name",
        "BHG",
        "--source-version",
        commit,
        "--output",
        f"syft-json={raw_path}",
        "--output",
        f"cyclonedx-json={cdx_path}",
        "--quiet",
    ]
    result = subprocess.run(command, check=False, env=environment, capture_output=True, text=True)
    if result.returncode != 0:
        detail = (result.stderr or result.stdout).strip()[-2000:]
        raise QualificationError(f"Syft scan failed with exit code {result.returncode}: {detail}")


def build_receipt(
    *, package_path: Path, unpacked_root: Path, manifest: dict[str, Any], manifest_path: Path,
    sidecar_path: Path, syft_path: Path, syft_archive_hash: str,
    raw_path: Path, cdx_path: Path, raw: dict[str, Any], cdx: dict[str, Any],
    payload_check: dict[str, Any], sqlcipher_library: Path, sqlcipher_source: Path,
) -> dict[str, Any]:
    commit = str(manifest["repository_commit"])
    if raw.get("descriptor", {}).get("version") != "1.56.0":
        raise QualificationError("Syft JSON identifies a version other than the pinned 1.56.0")
    if raw.get("source", {}).get("name") != "BHG" or raw.get("source", {}).get("version") != commit:
        raise QualificationError("Syft JSON source identity does not match the package revision")
    if cdx.get("bomFormat") != "CycloneDX" or cdx.get("specVersion") != "1.7":
        raise QualificationError("CycloneDX output has an unexpected format or schema version")
    component = cdx.get("metadata", {}).get("component", {})
    if component.get("name") != "BHG" or component.get("version") != commit:
        raise QualificationError("CycloneDX source identity does not match the package revision")

    unpacked_broker = unpacked_root / str(manifest["broker"])
    unpacked_openssl = unpacked_root / str(manifest["openssl_runtime"])
    broker_hash = sha256_file(unpacked_broker)
    openssl_hash = sha256_file(unpacked_openssl)
    library_hash = sha256_file(sqlcipher_library)
    source_commit = subprocess.run(
        ["git", "-C", str(sqlcipher_source), "rev-parse", "HEAD"],
        check=True, capture_output=True, text=True,
    ).stdout.strip()
    if source_commit != manifest["sqlcipher_source_commit"]:
        raise QualificationError("checked-out SQLCipher source differs from the package manifest")
    if library_hash != manifest["sqlcipher_static_library_sha256"]:
        raise QualificationError("SQLCipher static library hash differs from the package manifest")
    if broker_hash != manifest["broker_sha256"]:
        raise QualificationError("unpacked broker hash differs from the package manifest")
    if openssl_hash != manifest["openssl_runtime_sha256"]:
        raise QualificationError("unpacked OpenSSL hash differs from the package manifest")
    if find_syft_file_sha256(raw, "bhg.exe") != broker_hash:
        raise QualificationError("Syft broker file digest differs from the unpacked broker")
    if find_syft_file_sha256(raw, "libcrypto-3-x64.dll") != openssl_hash:
        raise QualificationError("Syft OpenSSL file digest differs from the unpacked runtime")

    package_hash = sha256_file(package_path)
    return {
        "schema_version": 1,
        "product": "BHG",
        "source_commit": commit,
        "package_file": package_path.name,
        "package_sha256": package_hash,
        "build_manifest_file": manifest_path.name,
        "build_manifest_sha256": sha256_file(manifest_path),
        "build_kind": manifest["build_kind"],
        "go_build_tags": manifest.get("go_build_tags") if isinstance(manifest.get("go_build_tags"), list) else [manifest["go_build_tags"]],
        "broker_file": manifest["broker"],
        "broker_sha256": broker_hash,
        "openssl_runtime_file": manifest["openssl_runtime"],
        "openssl_runtime_sha256": openssl_hash,
        "sqlcipher_release": manifest["sqlcipher_release"],
        "sqlcipher_source_commit": source_commit,
        "sqlcipher_static_library_sha256": library_hash,
        "syft_version": "1.56.0",
        "syft_archive_sha256": syft_archive_hash,
        "syft_raw_json_file": raw_path.name,
        "syft_raw_json_sha256": sha256_file(raw_path),
        "cyclonedx_file": cdx_path.name,
        "cyclonedx_sha256": sha256_file(cdx_path),
        "package_inventory_count": len(raw.get("artifacts", [])),
        "file_inventory_count": len(raw.get("files", [])),
        "payload_file_match_count": payload_check["matched_file_count"],
        "archive_only_entries": payload_check["archive_only_entries"],
        "static_sqlcipher_detected_as_package": any(
            "sqlcipher" in str(record.get("name", "")).casefold()
            for record in raw.get("artifacts", [])
        ),
        "native_static_sqlcipher_provenance": "build manifest, pinned source commit, and verified static-library SHA-256",
        "external_license_enrichment": False,
        "update_checks": False,
        "manifest_sidecar_sha256": sha256_file(sidecar_path),
    }


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--package", required=True, type=Path)
    parser.add_argument("--unpacked", required=True, type=Path)
    parser.add_argument("--manifest", required=True, type=Path)
    parser.add_argument("--manifest-sidecar", required=True, type=Path)
    parser.add_argument("--syft", required=True, type=Path)
    parser.add_argument("--syft-archive", required=True, type=Path)
    parser.add_argument("--sqlcipher-library", required=True, type=Path)
    parser.add_argument("--sqlcipher-source", required=True, type=Path)
    parser.add_argument("--output-dir", required=True, type=Path)
    arguments = parser.parse_args()

    try:
        pin = load_json(PIN_PATH)
        if pin.get("version") != "1.56.0":
            raise QualificationError("checked-in Syft pin must be version 1.56.0")
        syft_archive_hash = verify_syft_archive(arguments.syft_archive, pin)
        version = subprocess.run(
            [str(arguments.syft), "version"], check=True, capture_output=True, text=True
        ).stdout
        if not re.search(r"(?m)^Version:\s+1\.56\.0\s*$", version):
            raise QualificationError("Syft executable does not report pinned version 1.56.0")

        manifest = load_json(arguments.manifest)
        sidecar = load_json(arguments.manifest_sidecar)
        validate_product_manifest(manifest)
        if sidecar != manifest:
            raise QualificationError("manifest sidecar differs from the unpacked package manifest")
        if manifest.get("repository_commit") != str(manifest["repository_commit"]).lower():
            raise QualificationError("package revision must be lowercase hexadecimal")
        if not re.fullmatch(r"[0-9a-f]{40}", str(manifest["repository_commit"])):
            raise QualificationError("package revision must be a full Git commit SHA")

        payload_check = verify_package_contents(arguments.package, arguments.unpacked)
        output_dir = arguments.output_dir
        output_dir.mkdir(parents=True, exist_ok=True)
        revision = str(manifest["repository_commit"])[:7]
        raw_path = output_dir / f"bhg-{revision}.syft.json"
        cdx_path = output_dir / f"bhg-{revision}.cdx.json"
        receipt_path = output_dir / f"bhg-{revision}.inventory-receipt.json"
        for path in (raw_path, cdx_path, receipt_path):
            if path.exists():
                raise QualificationError(f"refusing to overwrite existing private evidence: {path.name}")

        run_syft(arguments.syft, arguments.unpacked, str(manifest["repository_commit"]), raw_path, cdx_path)
        raw = load_json(raw_path)
        cdx = load_json(cdx_path)
        receipt = build_receipt(
            package_path=arguments.package, unpacked_root=arguments.unpacked, manifest=manifest,
            manifest_path=arguments.manifest, sidecar_path=arguments.manifest_sidecar,
            syft_path=arguments.syft, syft_archive_hash=syft_archive_hash,
            raw_path=raw_path, cdx_path=cdx_path, raw=raw, cdx=cdx,
            payload_check=payload_check, sqlcipher_library=arguments.sqlcipher_library,
            sqlcipher_source=arguments.sqlcipher_source,
        )
        receipt_path.write_text(json.dumps(receipt, indent=2) + "\n", encoding="utf-8", newline="\n")
        print(json.dumps({
            "source_commit": receipt["source_commit"],
            "package_sha256": receipt["package_sha256"],
            "broker_sha256": receipt["broker_sha256"],
            "openssl_runtime_sha256": receipt["openssl_runtime_sha256"],
            "sqlcipher_static_library_sha256": receipt["sqlcipher_static_library_sha256"],
            "syft_version": receipt["syft_version"],
            "package_inventory_count": receipt["package_inventory_count"],
            "file_inventory_count": receipt["file_inventory_count"],
            "payload_file_match_count": receipt["payload_file_match_count"],
            "raw_sbom_sha256": receipt["syft_raw_json_sha256"],
            "cyclonedx_sha256": receipt["cyclonedx_sha256"],
            "receipt": receipt_path.name,
        }, indent=2))
        return 0
    except (QualificationError, OSError, subprocess.CalledProcessError, zipfile.BadZipFile) as error:
        print(f"private MSIX SBOM qualification failed: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
