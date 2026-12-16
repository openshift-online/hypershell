#!/usr/bin/env python3
"""Reject a direct Keycloak exchange of a CI OIDC token (PLAT-CITR-22).

Every workflow, composite action, and script in this repository gets a HyperShell
or gateway token from a CI OIDC token through the CI token broker
(`POST /api/hypershell/v1/ci/token`, PLAT-CITR-17). The check fails, and names
each file, when a file under `.github/`, `.hypershell/`, or `scripts/` both gets
a CI OIDC token and sends the OAuth token-exchange grant type, in its literal or
URL-encoded form (with the percent-encoded hex digits in either case).

The patterns below are written so that this file and its test do not match
themselves.

Verifies: PLAT-CITR-22.01, PLAT-CITR-22.02, PLAT-CITR-22.03
"""

from __future__ import annotations

import os
from pathlib import Path, PurePosixPath
import re
import subprocess
import sys


REPOSITORY_ROOT = Path(__file__).resolve().parent.parent

SCANNED_ROOTS = (".github", ".hypershell", "scripts")

# Ways a file gets a CI OIDC token: the GitHub Actions request variables, the
# actions/core helper, or a GitLab id_tokens declaration.
CI_TOKEN_PATTERNS = (
    ("GitHub Actions OIDC request variable", re.compile(r"ACTIONS_ID_TOKEN_REQUEST_(?:URL|TOKEN)\b")),
    ("GitHub Actions getIDToken call", re.compile(r"\bgetIDToken\s*\(")),
    ("GitLab id_tokens declaration", re.compile(r"^\s*id_tokens\s*:", re.MULTILINE)),
)

# The token-exchange grant type of RFC 8693, literal or URL-encoded. Each `:`
# may appear as `%3A` or `%3a`.
_SEP = r"(?::|%3[aA])"
GRANT_PATTERN = re.compile(
    "urn" + _SEP + "ietf" + _SEP + "params" + _SEP + "oauth" + _SEP + "grant-type" + _SEP + "token-exchange"
)


def _candidate_files() -> list[str]:
    result = subprocess.run(
        ("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", *SCANNED_ROOTS),
        cwd=REPOSITORY_ROOT,
        check=False,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
    if result.returncode != 0:
        detail = result.stderr.decode("utf-8", errors="replace").strip()
        raise RuntimeError(f"could not list repository files: {detail}")
    return [os.fsdecode(raw) for raw in result.stdout.split(b"\0") if raw]


def in_scope(relative_path: str) -> bool:
    """Return whether the check scans the file at this repository path."""
    parts = PurePosixPath(relative_path).parts
    return bool(parts) and parts[0] in SCANNED_ROOTS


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


def _line(content: str, offset: int) -> int:
    return content.count("\n", 0, offset) + 1


def find_violation(relative_path: str, content: str) -> str | None:
    """Return a report line when the file gets a CI OIDC token and sends the grant."""
    grant = GRANT_PATTERN.search(content)
    if grant is None:
        return None
    for name, pattern in CI_TOKEN_PATTERNS:
        token = pattern.search(content)
        if token is not None:
            return (
                f"{relative_path}:{_line(content, grant.start())}: token-exchange grant in a file that "
                f"gets a CI OIDC token ({name} at line {_line(content, token.start())})"
            )
    return None


def main() -> int:
    try:
        violations = []
        for relative_path in _candidate_files():
            if not in_scope(relative_path):
                continue
            content = _read_text(relative_path)
            if content is None:
                continue
            violation = find_violation(relative_path, content)
            if violation is not None:
                violations.append(violation)
    except RuntimeError as error:
        print(f"CI direct exchange check error: {error}", file=sys.stderr)
        return 2

    if violations:
        for violation in sorted(violations):
            print(violation)
        print(
            "Get HyperShell and gateway tokens from a CI OIDC token only from the CI token broker, "
            "POST /api/hypershell/v1/ci/token (specs/platform/ci-trust-ext-api.spec.md PLAT-CITR-22).",
            file=sys.stderr,
        )
        return 1

    print("No direct Keycloak exchange of a CI OIDC token found.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
