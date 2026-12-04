"""Vendored historical source snapshots for P0 owner-review packet generators.

Several owner-review generators intentionally bind a review packet to the exact
content of specific files or directories as they existed at one historical commit,
so the packet records what was reviewed at the time rather than drifting with later
edits. The original implementation read those historical paths with `git show` /
`git ls-tree` / `git archive` against the pinned commit hash directly from this
repository's object database.

That approach only works when the pinned commit is reachable from whatever clone is
running the script. It is NOT reachable from a shallow single-branch checkout (the
default for CI and for most fresh clones), and in several cases here the pinned
commit lives only on an unrelated feature branch that was never merged into main --
so even a full, unbounded clone of just this branch's history would not contain it.

This module replaces those live git calls with a committed, vendored copy of the
exact bytes needed, stored under scripts/p0_snapshots/<commit>/<original/path>.
Each vendored file was produced once with `git cat-file blob <commit>:<path>` and
verified byte-for-byte identical to the original blob via `git hash-object` before
being committed. The commit hash remains part of the path and is still recorded in
each packet's output, preserving the original provenance claim; only the retrieval
mechanism changed from "ask git for history that may not be present" to "read a file
that is always present because it is tracked in this repository like any other".
"""

from __future__ import annotations

from pathlib import Path

SNAPSHOT_ROOT = Path(__file__).resolve().parent / "_p0_snapshots"


class SnapshotMissingError(RuntimeError):
    """A vendored historical snapshot file is missing for a pinned commit/path."""


def read_snapshot_bytes(commit: str, relative_path: str) -> bytes:
    """Read the vendored bytes for `relative_path` as it existed at `commit`.

    Raises SnapshotMissingError with the same style of message the former live
    git-based readers used, so existing error-message assertions keep working.
    """

    snapshot_path = SNAPSHOT_ROOT / commit / relative_path
    try:
        return snapshot_path.read_bytes()
    except FileNotFoundError as error:
        raise SnapshotMissingError(
            f"historical source input is unavailable at {commit}:{relative_path}: "
            f"no vendored snapshot file at {snapshot_path}"
        ) from error


def read_snapshot_text(commit: str, relative_path: str) -> str:
    return read_snapshot_bytes(commit, relative_path).decode("utf-8", errors="replace")


def snapshot_tree_files(commit: str, package_relative: str) -> list[str]:
    """List vendored file paths (relative to the snapshot root) under a package dir.

    Mirrors the former `git ls-tree -r --name-only <commit> -- <package>` behavior:
    returns posix-style relative paths for every file vendored under that prefix.
    """

    package_dir = SNAPSHOT_ROOT / commit / package_relative.removeprefix("./")
    if not package_dir.exists():
        return []
    return sorted(
        str(path.relative_to(SNAPSHOT_ROOT / commit).as_posix())
        for path in package_dir.rglob("*")
        if path.is_file()
    )
