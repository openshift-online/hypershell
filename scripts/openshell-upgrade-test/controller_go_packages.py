#!/usr/bin/env python3
"""Print the controller module's Go packages a control-plane Dockerfile builds.

Reads the package arguments of every "go build" and "go list" that runs in
components/control-plane, one per line. Exits non-zero when a Go command cannot
be accounted for, so the upgrade test's image resolver never narrows its input
comparison on a recipe it did not fully read.
"""

import re
import sys

HELM_TOOL = "cd components/control-plane/tools/helm "
CONTROL_PLANE = "cd components/control-plane "


def packages(dockerfile: str) -> list[str]:
    text = re.sub(r"\\\n", " ", dockerfile)
    found_all: list[str] = []
    for line in text.splitlines():
        if not re.match(r"\s*RUN\b", line):
            continue
        commands = len(re.findall(r"\bgo (?:build|list)\b", line))
        # No Go build, or the Helm tool's own module, which the resolver
        # compares whole under components/control-plane.
        if commands == 0 or HELM_TOOL in line:
            continue
        found = re.findall(r"(?<!\S)(\./[\w./-]+)", line)
        if CONTROL_PLANE not in line or len(found) != commands:
            raise ValueError(f"cannot read the Go packages of: {line.strip()[:120]}")
        found_all += found
    if not found_all:
        raise ValueError("found no controller Go packages")
    return list(dict.fromkeys(found_all))


def main() -> int:
    if len(sys.argv) != 2:
        print(f"usage: {sys.argv[0]} <Dockerfile>", file=sys.stderr)
        return 2
    try:
        with open(sys.argv[1], encoding="utf-8") as f:
            print("\n".join(packages(f.read())))
    except (OSError, ValueError) as err:
        print(f"controller packages: {err}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
