#!/usr/bin/env python3
"""Stamp or verify OPENSHELL_VERSION tags in kustomize deployment manifests.

Usage:
    python3 scripts/sync_openshell_version.py          # check mode (CI)
    python3 scripts/sync_openshell_version.py --stamp   # update manifests in-place
"""
import re
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
VERSION_FILE = REPO_ROOT / "OPENSHELL_VERSION"
CHART_VALUES_FILE = REPO_ROOT / "charts" / "openshell" / "values.yaml"

# Manifests that embed OPENSHELL_TAG as an image tag in GATEWAY_IMAGE or
# GATEWAY_SUPERVISOR_IMAGE env var values.  Each entry maps a file to the
# env-var names whose image tags must match OPENSHELL_TAG.
MANAGED_FILES: list[tuple[Path, list[str]]] = [
    (
        REPO_ROOT / "deploy" / "base" / "platform-resources" / "controller.yaml",
        ["GATEWAY_IMAGE", "GATEWAY_SUPERVISOR_IMAGE", "GATEWAY_SANDBOX_RUNTIME_IMAGE"],
    ),
    (
        REPO_ROOT / "deploy" / "base" / "control-plane" / "deployment.yaml",
        ["GATEWAY_IMAGE", "GATEWAY_SUPERVISOR_IMAGE", "GATEWAY_SANDBOX_RUNTIME_IMAGE"],
    ),
]

# Manifest that sets the HYPERSHELL_CONSOLE_IMAGE env var on the controller,
# pinned by digest (image@sha256:...).  OPENSHELL_CONSOLE_IMAGE and
# OPENSHELL_CONSOLE_DIGEST from OPENSHELL_VERSION are the source of truth.
# The control plane has no built-in console image, so this value is required.
CONSOLE_IMAGE_FILE = (
    REPO_ROOT / "deploy" / "base" / "platform-resources" / "controller.yaml"
)
CONSOLE_IMAGE_ENV = "HYPERSHELL_CONSOLE_IMAGE"

_CONSOLE_VALUE_RE = re.compile(r"(value:\s*)(\S+)")

# Konflux pipelines that build the controller image. Each carries an
# OPENSHELL_TAG build arg that sets the app.hypershell.openshell.version label
# (specs/platform/openshell-image-auto-update.spec.md, CICD-IMG-02). The value is
# generated from OPENSHELL_TAG here so OPENSHELL_VERSION stays the single source
# of truth and no second release string is maintained by hand.
TEKTON_CONTROLLER_PIPELINES: list[Path] = [
    REPO_ROOT / ".tekton" / f"hypershell-control-plane-main-{event}.yaml"
    for event in ("push", "pull-request", "merge-queue")
]
TEKTON_BUILD_ARG = "OPENSHELL_TAG"

# Matches the build-arg list entry "- OPENSHELL_TAG=<value>" and captures value.
_TEKTON_BUILD_ARG_RE = re.compile(
    r"(?m)^(\s*-\s*" + re.escape(TEKTON_BUILD_ARG) + r"=)(\S+)[ \t]*$"
)


def parse_openshell_version() -> dict[str, str]:
    variables: dict[str, str] = {}
    for line in VERSION_FILE.read_text().splitlines():
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        if "=" in line:
            key, _, value = line.partition("=")
            variables[key.strip()] = value.strip()
    return variables


def chart_sandbox_image(path: Path) -> str:
    """Read the chart's plain sandbox.image mapping without a YAML dependency.

    Fail on schema or scalar-format changes so an upgrade cannot silently keep
    using the previous workload image. This is deliberately not a YAML parser.
    """
    sandbox = re.search(
        r"(?m)^sandbox:[ \t]*\n((?:[ \t].*\n|\n)*)", path.read_text() + "\n"
    )
    image = (
        re.search(r"(?m)^  image:[ \t]*\n((?: {4}.*\n|\n)*)", sandbox[1])
        if sandbox else None
    )
    if not image:
        raise ValueError(f"{path}: expected sandbox.image mapping; review the chart schema")
    keys = set(re.findall(r"(?m)^    ([\w-]+):", image[1]))
    unexpected = keys - {"repository", "tag", "digest", "pullPolicy"}
    if unexpected:
        raise ValueError(f"{path}: unsupported sandbox.image keys {sorted(unexpected)}; review the chart schema")
    fields: dict[str, str] = {}
    for key in ("repository", "tag", "digest"):
        line = re.search(rf"(?m)^    {key}:([^\n]*)$", image[1])
        if not line:
            continue
        scalar = re.fullmatch(
            r'''[ \t]*(?:"([^"\\]*)"|'([^']*)'|([^\s#'"\[\]{}&*!]+))?[ \t]*(?:#.*)?''',
            line[1],
        )
        if not scalar:
            raise ValueError(f"{path}: unsupported sandbox.image.{key}; review the chart schema")
        value = next((value for value in scalar.groups() if value is not None), "")
        fields[key] = "" if scalar[3] in ("null", "Null", "NULL", "~") else value
    repository = fields.get("repository", "")
    if not repository:
        raise ValueError(f"{path}: sandbox.image.repository must be nonempty")
    digest = fields.get("digest", "")
    if digest:
        return f"{repository}@{digest}"
    return f"{repository}:{fields.get('tag') or 'latest'}"


def sync_sandbox_image(
    version_file: Path, chart_values: Path, *, check_only: bool
) -> list[str]:
    """Keep the explicit e2e/preload image aligned with the vendored chart."""
    expected = f"OPENSHELL_SANDBOX_IMAGE={chart_sandbox_image(chart_values)}"
    text = version_file.read_text()
    pattern = re.compile(r"(?m)^OPENSHELL_SANDBOX_IMAGE=[^\n]*$")
    current = pattern.search(text)
    if current and current[0] == expected:
        return []
    if not check_only:
        if current:
            text = pattern.sub(lambda _: expected, text)
        else:
            text = text.rstrip("\n") + "\n" + expected + "\n"
        version_file.write_text(text)
    previous = current[0] if current else "missing sandbox image"
    return [f"  {version_file.name}: {previous}, expected {expected}"]


# Matches a YAML env-var value line whose image reference ends with a
# :tag (possibly followed by @sha256:...).  Captures the tag group so it
# can be replaced.
def _tag_pattern(tag: str) -> re.Pattern[str]:
    return re.compile(r"(:\s*\S+:)" + re.escape(tag) + r"(\b)")


def stamp_file(
    path: Path, env_names: list[str], tag: str, *, check_only: bool
) -> list[str]:
    lines = path.read_text().splitlines(keepends=True)
    mismatches: list[str] = []
    result: list[str] = []
    i = 0
    while i < len(lines):
        line = lines[i]
        matched_env = False
        for env_name in env_names:
            if re.search(rf"name:\s*{env_name}\s*$", line):
                matched_env = True
                result.append(line)
                i += 1
                if i < len(lines):
                    value_line = lines[i]
                    # Extract the image tag from the value line.
                    # Image refs: registry/image:TAG or
                    # registry:port/image:TAG@sha256:...
                    # The tag is the text after the last colon that
                    # follows the last slash, up to @ or whitespace.
                    m = re.search(r"value:\s*(\S+)", value_line)
                    if m:
                        ref = m.group(1)
                        last_slash = ref.rfind("/")
                        tag_colon = ref.find(":", last_slash + 1)
                        if tag_colon > last_slash:
                            at_pos = ref.find("@", tag_colon)
                            if at_pos == -1:
                                current_tag = ref[tag_colon + 1 :]
                            else:
                                current_tag = ref[tag_colon + 1 : at_pos]
                            if current_tag != tag:
                                try:
                                    rel = path.relative_to(REPO_ROOT)
                                except ValueError:
                                    rel = path
                                mismatches.append(
                                    f"  {rel}: {env_name} has "
                                    f":{current_tag}, expected :{tag}"
                                )
                                if not check_only:
                                    new_ref = ref[: tag_colon + 1] + tag
                                    value_line = value_line.replace(
                                        ref, new_ref
                                    )
                    result.append(value_line)
                    i += 1
                break
        if not matched_env:
            result.append(line)
            i += 1

    if not check_only and mismatches:
        path.write_text("".join(result))

    return mismatches


def stamp_console_image(
    path: Path,
    image: str,
    digest: str,
    *,
    check_only: bool,
) -> list[str]:
    """Stamp or verify the HYPERSHELL_CONSOLE_IMAGE env var value."""
    if not path.exists():
        return []

    try:
        rel = path.relative_to(REPO_ROOT)
    except ValueError:
        rel = path

    lines = path.read_text().splitlines(keepends=True)
    expected = f"{image}@{digest}"
    mismatches: list[str] = []
    found = False
    for i, line in enumerate(lines):
        if not re.search(rf"name:\s*{CONSOLE_IMAGE_ENV}\s*$", line):
            continue
        found = True
        value_line = lines[i + 1] if i + 1 < len(lines) else ""
        m = _CONSOLE_VALUE_RE.search(value_line)
        if not m:
            raise RuntimeError(
                f"{rel}: {CONSOLE_IMAGE_ENV} has no value line - "
                "was it reformatted?"
            )
        current = m.group(2)
        if current == expected:
            continue
        mismatches.append(
            f"  {rel}: {CONSOLE_IMAGE_ENV} has {current}, expected {expected}"
        )
        if not check_only:
            lines[i + 1] = (
                value_line[: m.start(2)] + expected + value_line[m.end(2):]
            )

    if not found:
        raise RuntimeError(
            f"{rel}: {CONSOLE_IMAGE_ENV} env var not found - "
            "the controller has no built-in console image, so it must be set"
        )

    if not check_only and mismatches:
        path.write_text("".join(lines))

    return mismatches


def stamp_tekton_build_arg(
    path: Path, tag: str, *, check_only: bool
) -> list[str]:
    """Stamp or verify the OPENSHELL_TAG build arg in a controller pipeline.

    The build arg feeds the app.hypershell.openshell.version image label, so it
    must equal OPENSHELL_TAG. A missing arg is a hard error: without it the
    controller image would publish an empty label.
    """
    if not path.exists():
        return []

    try:
        rel = path.relative_to(REPO_ROOT)
    except ValueError:
        rel = path

    text = path.read_text()
    matches = _TEKTON_BUILD_ARG_RE.findall(text)
    if not matches:
        raise RuntimeError(
            f"{rel}: {TEKTON_BUILD_ARG} build arg not found - the controller "
            "image would publish an empty app.hypershell.openshell.version label"
        )

    mismatches: list[str] = []
    for _prefix, current in matches:
        if current != tag:
            mismatches.append(
                f"  {rel}: {TEKTON_BUILD_ARG} build arg is {current}, "
                f"expected {tag}"
            )

    if mismatches and not check_only:
        text = _TEKTON_BUILD_ARG_RE.sub(lambda m: m.group(1) + tag, text)
        path.write_text(text)

    return mismatches


# SemVer 2.0.0 (https://semver.org), the form Helm requires for a chart version.
_SEMVER_RE = re.compile(
    r"^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)"
    r"(?:-((?:0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*)"
    r"(?:\.(?:0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*))*))?"
    r"(?:\+([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$"
)


def chart_version(tag: str) -> str:
    """Return the chart version the controller image build stamps for tag.

    The controller Dockerfile runs
    `helm package --version "${OPENSHELL_TAG#v}+hs"` (OSG-HELM-07), so the tag
    without its leading "v" must be SemVer 2: `+hs` is build metadata, which
    only parses onto a valid version, and otherwise the image build fails at
    `helm package`. Catch that here, at `make check`, instead.
    """
    version = tag[1:] if tag.startswith("v") else tag
    if not _SEMVER_RE.fullmatch(version):
        raise ValueError(
            f"OPENSHELL_TAG {tag!r} does not give a SemVer 2 chart version "
            f"({version!r}); the controller image stamps it with helm package "
            '--version "${OPENSHELL_TAG#v}+hs" (OSG-HELM-07)'
        )
    return version


def main() -> int:
    check_only = "--stamp" not in sys.argv

    env = parse_openshell_version()
    tag = env.get("OPENSHELL_TAG", "")
    if not tag:
        print("ERROR: OPENSHELL_TAG not found in", VERSION_FILE)
        return 1
    try:
        chart_version(tag)
    except ValueError as exc:
        print(f"ERROR: {exc}")
        return 1

    all_mismatches: list[str] = []
    try:
        all_mismatches.extend(
            sync_sandbox_image(VERSION_FILE, CHART_VALUES_FILE, check_only=check_only)
        )
    except ValueError as exc:
        print(f"ERROR: {exc}")
        return 1
    for path, env_names in MANAGED_FILES:
        if not path.exists():
            continue
        all_mismatches.extend(
            stamp_file(path, env_names, tag, check_only=check_only)
        )

    try:
        for path in TEKTON_CONTROLLER_PIPELINES:
            all_mismatches.extend(
                stamp_tekton_build_arg(path, tag, check_only=check_only)
            )
    except RuntimeError as exc:
        print(f"ERROR: {exc}")
        return 1

    console_image = env.get("OPENSHELL_CONSOLE_IMAGE", "")
    console_digest = env.get("OPENSHELL_CONSOLE_DIGEST", "")
    if not console_image or not console_digest:
        print(
            "ERROR: OPENSHELL_CONSOLE_IMAGE and OPENSHELL_CONSOLE_DIGEST must "
            f"both be set in {VERSION_FILE}; the control plane has no "
            "built-in console image"
        )
        return 1
    try:
        all_mismatches.extend(
            stamp_console_image(
                CONSOLE_IMAGE_FILE,
                console_image,
                console_digest,
                check_only=check_only,
            )
        )
    except RuntimeError as exc:
        print(f"ERROR: {exc}")
        return 1

    if all_mismatches:
        if check_only:
            print(
                "OpenShell version pins out of sync with OPENSHELL_VERSION or the vendored chart:"
            )
            for m in all_mismatches:
                print(m)
            print(
                "\nRun `make sync-openshell-version` to fix, "
                "or update OPENSHELL_VERSION."
            )
            return 1
        else:
            print(f"Stamped {len(all_mismatches)} OpenShell version value(s):")
            for m in all_mismatches:
                print(m.replace("has", "was").replace(", expected", " ->"))
    else:
        if not check_only:
            print("All OpenShell version pins match OPENSHELL_VERSION and the vendored chart")

    return 0


if __name__ == "__main__":
    sys.exit(main())
