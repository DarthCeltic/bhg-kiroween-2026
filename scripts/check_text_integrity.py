#!/usr/bin/env python3
"""Reject broken text encoding, line endings, and common mojibake in the repo."""

from __future__ import annotations

import re
import subprocess
import sys
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
BINARY_SUFFIXES = {
    ".7z",
    ".db",
    ".dll",
    ".exe",
    ".gif",
    ".ico",
    ".jpeg",
    ".jpg",
    ".pdf",
    ".png",
    ".sqlite",
    ".woff",
    ".woff2",
    ".zip",
}
TEXT_NAMES = {".editorconfig", ".gitattributes", ".gitignore", "AGENTS.md"}
MOJIBAKE = re.compile(
    r"(?:\u00c3[\u0080-\u00ff\u2000-\u206f]|\u00c2[^\s]|\u00e2\u20ac|\u00e2\u201a|"
    r"\u00e2\u201e|\u00e2\u2020|\u00e2\u2021|\u00ef\u00bf\u00bd|\u00f0\u0178|\ufffd)"
)


def inspect_text(path: str, content: bytes, require_final_newline: bool = True) -> list[str]:
    """Return line-specific violations for one text file without echoing contents."""
    errors: list[str] = []
    if b"\x00" in content:
        return ["NUL byte in text file"]
    if b"\r" in content:
        first = content.index(b"\r")
        line = content[:first].count(b"\n") + 1
        kind = "CRLF" if content[first : first + 2] == b"\r\n" else "bare CR"
        errors.append(f"line {line}: {kind} line ending; use LF")
    if content.startswith(b"\xef\xbb\xbf"):
        errors.append("UTF-8 BOM found; use UTF-8 without BOM")
    if require_final_newline and content and not content.endswith(b"\n"):
        errors.append("missing final LF newline")
    try:
        text = content.decode("utf-8")
    except UnicodeDecodeError as exc:
        errors.append(f"invalid UTF-8 at byte {exc.start}")
        return errors
    for index, character in enumerate(text):
        if (ord(character) < 32 and character not in "\n\t") or 127 <= ord(character) <= 159:
            line = text.count("\n", 0, index) + 1
            errors.append(f"line {line}: unexpected control character")
    for match in MOJIBAKE.finditer(text):
        line = text.count("\n", 0, match.start()) + 1
        errors.append(f"line {line}: suspicious mojibake or replacement character")
    return errors


def repository_paths() -> list[str]:
    result = subprocess.run(
        ["git", "ls-files", "--cached", "--others", "--exclude-standard", "-z"],
        cwd=ROOT,
        check=True,
        capture_output=True,
    )
    return sorted({entry.decode("utf-8", errors="surrogateescape") for entry in result.stdout.split(b"\x00") if entry})


def is_text_path(path: str, content: bytes) -> bool:
    suffix = Path(path).suffix.lower()
    if suffix in BINARY_SUFFIXES:
        return False
    if Path(path).name in TEXT_NAMES or suffix in {".c", ".css", ".csv", ".example", ".go", ".h", ".html", ".js", ".json", ".jsonc", ".lock", ".md", ".mod", ".ps1", ".py", ".sh", ".sql", ".sum", ".toml", ".ts", ".tsx", ".txt", ".xml", ".yaml", ".yml"}:
        return True
    return b"\x00" not in content


def is_sensitive_environment_file(path: str) -> bool:
    """Keep the integrity gate from opening a repository-local secret file."""
    return Path(path).name == ".env"


def requires_final_newline(path: str) -> bool:
    """Vite minified JavaScript chunks omit LF, including lazy-loaded chunks."""
    relative = Path(path)
    parts = relative.parts
    is_vite_asset = (
        len(parts) >= 6
        and parts[:4] == ("internal", "experience", "ui", "static")
        and parts[-2] == "assets"
        and re.fullmatch(r".+-[A-Za-z0-9_-]{8}\.js", parts[-1]) is not None
    )
    return not is_vite_asset


def main() -> int:
    failures = 0
    checked = 0
    try:
        paths = repository_paths()
    except (OSError, subprocess.CalledProcessError) as exc:
        print(f"text integrity gate could not list repository files: {exc}", file=sys.stderr)
        return 2

    for relative in paths:
        if is_sensitive_environment_file(relative):
            continue
        file_path = ROOT / relative
        try:
            content = file_path.read_bytes()
        except FileNotFoundError:
            continue  # A tracked deletion is valid and will be recorded by Git.
        except OSError as exc:
            print(f"{relative}: could not read file ({exc})", file=sys.stderr)
            failures += 1
            continue
        if not is_text_path(relative, content):
            continue
        checked += 1
        for error in inspect_text(relative, content, require_final_newline=requires_final_newline(relative)):
            print(f"{relative}: {error}", file=sys.stderr)
            failures += 1

    if failures:
        print(f"Text integrity gate failed: {failures} issue(s) across {checked} text file(s).", file=sys.stderr)
        return 1
    print(f"Text integrity gate passed: {checked} UTF-8/LF text files checked.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
