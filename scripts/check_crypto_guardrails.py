#!/usr/bin/env python3
"""Reject code that breaks the SEC-STD-05 cryptographic guardrails.

The check scans production Go, TypeScript, JavaScript, Python, and shell files.
It rejects pinned TLS key-exchange groups, cipher suites, and maximum versions,
broken algorithms (MD5, SHA-1, DES, RC4), non-CSPRNG random sources, and
symmetric ciphers other than AES-256-GCM. Test code is out of scope.

Verifies: SEC-STD-05.01
"""

from __future__ import annotations

import os
from pathlib import Path, PurePosixPath
import re
import subprocess
import sys


REPOSITORY_ROOT = Path(__file__).resolve().parent.parent

GO_SUFFIXES = frozenset({".go"})
JS_SUFFIXES = frozenset({".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts"})
PY_SUFFIXES = frozenset({".py"})
SH_SUFFIXES = frozenset({".sh", ".bash"})

GO_PATTERNS = (
    ("pinned TLS CurvePreferences", re.compile(r"\bCurvePreferences\s*[:=]")),
    ("pinned TLS CipherSuites", re.compile(r"\bCipherSuites\s*[:=]")),
    ("pinned maximum TLS version", re.compile(r"\bMaxVersion\s*[:=]")),
    (
        "broken algorithm package",
        re.compile(r'"crypto/(?:md5|sha1|des|rc4)"'),
    ),
    ("non-CSPRNG random package", re.compile(r'"math/rand(?:/v2)?"')),
)

JS_PATTERNS = (
    ("pinned TLS ecdhCurve", re.compile(r"\becdhCurve\s*:")),
    ("pinned TLS ciphers", re.compile(r"\bciphers\s*:")),
    ("pinned maximum TLS version", re.compile(r"\bmaxVersion\s*:")),
    (
        "broken hash algorithm",
        re.compile(r"""\bcreateH(?:ash|mac)\(\s*["'](?:md5|sha1)["']""", re.IGNORECASE),
    ),
    (
        "cipher other than AES-256-GCM",
        re.compile(r"""\bcreateCipheriv\(\s*["'](?!aes-256-gcm["'])""", re.IGNORECASE),
    ),
    ("non-CSPRNG Math.random", re.compile(r"\bMath\.random\s*\(")),
)

PY_PATTERNS = (
    ("broken hash algorithm", re.compile(r"\bhashlib\.(?:md5|sha1)\b")),
    (
        "broken hash algorithm",
        re.compile(r"""\bhashlib\.new\(\s*["'](?:md5|sha1)["']""", re.IGNORECASE),
    ),
)

SH_PATTERNS = (
    ("broken hash tool", re.compile(r"\b(?:md5sum|sha1sum)\b")),
    (
        "broken openssl digest",
        re.compile(r"\bopenssl\s+(?:dgst\s+)?-(?:md5|sha1)\b"),
    ),
)

# Test code, generated code, and vendored code are out of scope (SEC-STD-05).
EXCLUDED_PARTS = frozenset(
    {"node_modules", "vendor", "test", "tests", "testdata", "__tests__", "fixtures", "gen"}
)
EXCLUDED_SUFFIX_MARKERS = (
    "_test.go",
    ".pb.go",
    ".test.ts",
    ".test.tsx",
    ".test.js",
    ".test.mjs",
    ".spec.ts",
    ".spec.tsx",
    ".spec.js",
    ".stories.ts",
    ".stories.tsx",
    "_test.sh",
)


def _candidate_files() -> list[str]:
    result = subprocess.run(
        ("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard"),
        cwd=REPOSITORY_ROOT,
        check=False,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
    if result.returncode != 0:
        detail = result.stderr.decode("utf-8", errors="replace").strip()
        raise RuntimeError(f"could not list repository source files: {detail}")
    return [os.fsdecode(raw) for raw in result.stdout.split(b"\0") if raw]


def _in_scope(relative_path: str) -> bool:
    path = PurePosixPath(relative_path)
    lowered = relative_path.lower()
    if any(lowered.endswith(marker) for marker in EXCLUDED_SUFFIX_MARKERS):
        return False
    if path.name.startswith("test_"):
        return False
    for part in path.parts[:-1]:
        if part in EXCLUDED_PARTS or part.startswith("e2e"):
            return False
    return True


def _patterns_for(relative_path: str):
    suffix = PurePosixPath(relative_path).suffix.lower()
    if suffix in GO_SUFFIXES:
        return GO_PATTERNS
    if suffix in JS_SUFFIXES:
        return JS_PATTERNS
    if suffix in PY_SUFFIXES:
        return PY_PATTERNS
    if suffix in SH_SUFFIXES:
        return SH_PATTERNS
    return ()


def _read_text(relative_path: str) -> str | None:
    path = REPOSITORY_ROOT / relative_path
    if not path.is_file():
        return None
    try:
        data = path.read_bytes()
    except OSError as error:
        raise RuntimeError(f"could not read {relative_path}: {error}") from error
    if b"\0" in data:
        return None
    return data.decode("utf-8", errors="replace")


def find_matches(relative_path: str, content: str) -> dict[tuple[str, int], set[str]]:
    """Return {(path, line): {violation, ...}} for one in-scope file."""
    matches: dict[tuple[str, int], set[str]] = {}
    for display_name, pattern in _patterns_for(relative_path):
        for match in pattern.finditer(content):
            line = content.count("\n", 0, match.start()) + 1
            matches.setdefault((relative_path, line), set()).add(display_name)
    return matches


def main() -> int:
    try:
        matches: dict[tuple[str, int], set[str]] = {}
        for relative_path in _candidate_files():
            if not _in_scope(relative_path) or not _patterns_for(relative_path):
                continue
            content = _read_text(relative_path)
            if content is None:
                continue
            for location, names in find_matches(relative_path, content).items():
                matches.setdefault(location, set()).update(names)
    except RuntimeError as error:
        print(f"crypto guardrail check error: {error}", file=sys.stderr)
        return 2

    if matches:
        for (relative_path, line), names in sorted(matches.items()):
            for name in sorted(names):
                print(f"{relative_path}:{line}: {name}")
        print(
            "These patterns break the cryptographic guardrails in "
            "specs/standards/security/security.spec.md (SEC-STD-05).",
            file=sys.stderr,
        )
        return 1

    print("No cryptographic guardrail violations found.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
