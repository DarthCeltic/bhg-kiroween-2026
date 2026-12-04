#!/usr/bin/env python3
"""Read-only parity check between active BHG app sources and embedded UI bundles."""

from __future__ import annotations

import hashlib
import json
import re
import subprocess
import sys
from pathlib import Path
from urllib.parse import unquote, urlparse

ROOT = Path(__file__).resolve().parents[1]
SOURCE_FILES = (
    "apps/commitments/src/App.tsx",
    "apps/continuity/src/App.tsx",
    "apps/shared/seasonal.css",
    "apps/shared/seasonal-artwork.ts",
    "apps/shared/SeasonalExperience.tsx",
    "apps/shared/BrandIdentity.tsx",
    "apps/shared/brand-identity.css",
)
APP_ENTRY_SOURCES = {
    "commitments": "apps/commitments/src/App.tsx",
    "continuity": "apps/continuity/src/App.tsx",
}
SCENE_MARKERS = {
    "core": ".bhg-page{",
    "halloween": ".bhg-page[data-theme=halloween]",
    "veterans": ".bhg-page[data-theme=veterans]",
    "thanksgiving": ".bhg-page[data-theme=thanksgiving]",
    "christmas": ".bhg-page[data-theme=christmas]",
}
SOURCE_SCENE_MARKERS = {
    "core": ".bhg-page {",
    "halloween": '.bhg-page[data-theme="halloween"]',
    "veterans": '.bhg-page[data-theme="veterans"]',
    "thanksgiving": '.bhg-page[data-theme="thanksgiving"]',
    "christmas": '.bhg-page[data-theme="christmas"]',
}
BRAND_JS_MARKERS = (
    "bhg-brand-identity",
    "bhg-brand-symbol",
    "bhg-action-icon",
    "Semper Memoria",
)
FONT_CSS_MARKERS = (
    "--bhg-font-sans",
    "--bhg-font-display",
    "--bhg-font-mono",
)
APPS = {
    "commitments": "internal/experience/ui/static/commitments/index.html",
    "continuity": "internal/experience/ui/static/continuity/index.html",
}


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def relative(path: Path) -> str:
    return path.resolve().relative_to(ROOT.resolve()).as_posix()


def linked_assets(index_path: Path) -> tuple[Path | None, Path | None, list[str]]:
    errors: list[str] = []
    html = index_path.read_text(encoding="utf-8")
    js_path: Path | None = None
    css_path: Path | None = None
    tags = re.findall(r"<(?:script|link)\b[^>]*>", html, flags=re.IGNORECASE)
    for tag in tags:
        src_match = re.search(r"\bsrc=[\"']([^\"']+)[\"']", tag, flags=re.IGNORECASE)
        href_match = re.search(r"\bhref=[\"']([^\"']+)[\"']", tag, flags=re.IGNORECASE)
        rel_match = re.search(r"\brel=[\"']([^\"']+)[\"']", tag, flags=re.IGNORECASE)
        if tag.lower().startswith("<script") and src_match:
            js_path = (index_path.parent / unquote(urlparse(src_match.group(1)).path)).resolve()
        if tag.lower().startswith("<link") and href_match and rel_match:
            if "stylesheet" in rel_match.group(1).lower().split():
                css_path = (index_path.parent / unquote(urlparse(href_match.group(1)).path)).resolve()
    validated: list[Path | None] = []
    for label, path in (("entry JavaScript", js_path), ("stylesheet", css_path)):
        if path is None:
            errors.append(f"{label} link not found in {relative(index_path)}")
            validated.append(None)
            continue
        try:
            path.relative_to(ROOT.resolve())
        except ValueError:
            errors.append(f"{label} escapes repository root: {path}")
            validated.append(None)
            continue
        if not path.is_file():
            errors.append(f"{label} file is missing: {path}")
        validated.append(path)
    return validated[0], validated[1], errors


def git_identity() -> dict[str, str | bool]:
    result: dict[str, str | bool] = {"source_sha": "unavailable", "source_dirty": True}
    try:
        sha = subprocess.run(
            ["git", "rev-parse", "HEAD"], cwd=ROOT, check=True,
            capture_output=True, text=True,
        ).stdout.strip()
        status = subprocess.run(
            ["git", "status", "--porcelain"], cwd=ROOT, check=True,
            capture_output=True, text=True,
        ).stdout
        result.update(source_sha=sha, source_dirty=bool(status.strip()))
    except (OSError, subprocess.CalledProcessError):
        pass
    return result


def inspect_app(name: str, index_rel: str, approved_artwork_hashes: set[str]) -> dict[str, object]:
    index_path = ROOT / index_rel
    report: dict[str, object] = {
        "index_html": index_rel,
        "index_sha256": sha256(index_path) if index_path.is_file() else None,
        "errors": [],
    }
    if not index_path.is_file():
        report["errors"] = [f"index missing: {index_rel}"]
        report["status"] = "FAIL"
        return report

    app_entry = ROOT / APP_ENTRY_SOURCES[name]
    shared_entry = ROOT / "apps/shared/SeasonalExperience.tsx"
    app_source = app_entry.read_text(encoding="utf-8") if app_entry.is_file() else ""
    shared_source = shared_entry.read_text(encoding="utf-8") if shared_entry.is_file() else ""
    wiring = {
        "app_entry_imports_shared_seasonal_experience": "SeasonalExperience" in app_source,
        "shared_experience_imports_seasonal_artwork": "from \"./seasonal-artwork\"" in shared_source,
        "shared_experience_uses_seasonal_artwork": "SEASONAL_ARTWORK" in shared_source,
    }
    report["source_wiring"] = {
        "entry": APP_ENTRY_SOURCES[name],
        "checks": wiring,
    }

    js_path, css_path, errors = linked_assets(index_path)
    if not app_entry.is_file():
        errors.append(f"app entry source missing: {APP_ENTRY_SOURCES[name]}")
    if not shared_entry.is_file():
        errors.append("shared seasonal experience source missing")
    js_text = js_path.read_text(encoding="utf-8", errors="replace") if js_path and js_path.is_file() else ""
    css_text = css_path.read_text(encoding="utf-8", errors="replace") if css_path and css_path.is_file() else ""
    asset_dir = index_path.parent / "assets"
    javascript_assets = sorted(asset_dir.glob("*.js"))
    stylesheet_assets = sorted(asset_dir.glob("*.css"))
    bundle_javascript = "\n".join(path.read_text(encoding="utf-8", errors="replace") for path in javascript_assets)
    bundle_stylesheets = "\n".join(path.read_text(encoding="utf-8", errors="replace") for path in stylesheet_assets)

    report["entry_javascript"] = (
        {"path": relative(js_path), "sha256": sha256(js_path)} if js_path and js_path.is_file() else None
    )
    report["stylesheet"] = (
        {"path": relative(css_path), "sha256": sha256(css_path)} if css_path and css_path.is_file() else None
    )

    scene_presence = {scene: marker in bundle_stylesheets for scene, marker in SCENE_MARKERS.items()}
    brand_presence = {marker: marker in bundle_javascript for marker in BRAND_JS_MARKERS}
    font_presence = {marker: marker in bundle_stylesheets for marker in FONT_CSS_MARKERS}
    png_refs = sorted(set(re.findall(r"bhg-[A-Za-z0-9_-]+\.png", bundle_javascript + "\n" + bundle_stylesheets, flags=re.IGNORECASE)))
    stale_png_refs: list[str] = []
    for reference in png_refs:
        asset_path = index_path.parent / "assets" / reference
        if not asset_path.is_file():
            errors.append(f"bundled artwork is missing: {relative(asset_path)}")
            stale_png_refs.append(reference)
        elif sha256(asset_path) not in approved_artwork_hashes:
            stale_png_refs.append(reference)

    report["active_scene_markers_in_bundle"] = scene_presence
    report["shared_brand_markers_in_bundle"] = brand_presence
    report["shared_font_tokens_in_bundle"] = font_presence
    report["bundled_artwork_references"] = png_refs
    report["active_legacy_png_references"] = stale_png_refs
    report["inspected_javascript_asset_count"] = len(javascript_assets)
    report["inspected_stylesheet_asset_count"] = len(stylesheet_assets)
    report["errors"] = errors
    passed = (
        not errors
        and all(wiring.values())
        and all(scene_presence.values())
        and all(brand_presence.values())
        and all(font_presence.values())
        and not stale_png_refs
    )
    report["status"] = "PASS" if passed else "FAIL"
    return report


def main() -> int:
    missing_sources = [path for path in SOURCE_FILES if not (ROOT / path).is_file()]
    source_hashes = {
        path: sha256(ROOT / path)
        for path in SOURCE_FILES
        if (ROOT / path).is_file()
    }
    artwork_path = ROOT / "apps/shared/seasonal-artwork.ts"
    artwork = artwork_path.read_text(encoding="utf-8") if artwork_path.is_file() else ""
    seasonal_source_text = "\n".join(
        (ROOT / path).read_text(encoding="utf-8")
        for path in ("apps/shared/SeasonalExperience.tsx", "apps/shared/seasonal.css")
        if (ROOT / path).is_file()
    )
    source_markers = {scene: marker in seasonal_source_text for scene, marker in SOURCE_SCENE_MARKERS.items()}
    artwork_imports = re.findall(r'import\s+\w+\s+from\s+["\']([^"\']+\.png)["\']', artwork)
    artwork_sources = {
        str((artwork_path.parent / source).resolve()): sha256((artwork_path.parent / source).resolve())
        for source in artwork_imports
        if (artwork_path.parent / source).is_file()
    }
    missing_artwork = [
        source for source in artwork_imports
        if not (artwork_path.parent / source).is_file()
    ]

    result: dict[str, object] = {
        **git_identity(),
        "mode": "read-only source-to-embedded-bundle inspection",
        "source_files_sha256": source_hashes,
        "missing_source_files": missing_sources,
        "missing_approved_artwork_sources": missing_artwork,
        "approved_artwork_source_hashes": artwork_sources,
        "active_scene_markers_in_source": source_markers,
        "apps": {name: inspect_app(name, path, set(artwork_sources.values())) for name, path in APPS.items()},
        "limitations": [
            "A PASS proves static source tokens and bundled artwork bytes match the imported owner masters; it does not prove rendering, runtime behavior, package contents, or rights clearance.",
            "A FAIL with active legacy PNG references identifies bundled artwork that is missing or does not match an imported owner master; historical files are not modified or deleted.",
        ],
    }
    source_ok = not missing_sources and not missing_artwork and all(source_markers.values())
    app_ok = all(app["status"] == "PASS" for app in result["apps"].values())
    result["overall_status"] = "PASS" if source_ok and app_ok else "FAIL"
    print(json.dumps(result, indent=2, sort_keys=True))
    return 0 if result["overall_status"] == "PASS" else 1


if __name__ == "__main__":
    sys.exit(main())
