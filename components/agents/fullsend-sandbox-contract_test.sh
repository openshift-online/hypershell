#!/usr/bin/env bash
# Static checks that the full agent-runtime image definition carries the Fullsend
# sandbox contract (specs/platform/agent-runtime-images.spec.md, ARI-08,
# AGT-IMG-01). Runtime behavior is checked by building the image; this test keeps
# the definition, locks and harnesses from drifting apart. Needs jq.
set -euo pipefail

dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "${dir}/../.." && pwd)"
PASS=0
FAIL=0

check() {
  local name="$1"
  shift
  if "$@"; then
    PASS=$((PASS + 1))
  else
    FAIL=$((FAIL + 1))
    echo "FAIL: ${name}"
  fi
}

# lock_entry LOCK NAME: the entry is present, versioned, and SHA-256 locked.
lock_entry() {
  jq -e --arg name "$2" \
    'any(.[]; (.name == $name or (.name | startswith($name + "-"))) and (.version | length > 0) and (.sha256 | test("^[a-f0-9]{64}$")))' \
    "$1" >/dev/null
}

# only_wheels LOCK: every entry is a PyPI wheel kept as a data file.
only_wheels() {
  jq -e 'all(.[]; (.name | endswith(".whl")) and .data == true and (.url | startswith("https://files.pythonhosted.org/")))' \
    "$1" >/dev/null
}

containerfile="${dir}/Containerfile.agent-runtime"
assemble="${dir}/assemble-rootfs.sh"

# Verifies: AGT-IMG-01.01
check "sandbox user has /sandbox home" grep -q '^    printf "sandbox:x:10003:10003:Fullsend sandbox:/sandbox:/bin/bash\\n"' "${assemble}"
check "supervisor user is declared" grep -q '^    printf "supervisor:x:10002:10002:' "${assemble}"
check "sandbox and supervisor groups are declared" grep -qF 'printf "supervisor:x:10002:\nsandbox:x:10003:\n" >> /rootfs/etc/group' "${assemble}"
check "Claude trust file is seeded" grep -q '/rootfs/sandbox/.claude.json' "${assemble}"
check "Fullsend additions are full-variant only" grep -q '^if \[ "${variant}" = full \]; then' "${assemble}"

# Verifies: AGT-IMG-01.02
for arch in amd64 arm64; do
  for tool in tirith fd shellcheck; do
    check "${tool} locked in full-tools-${arch}" lock_entry "${dir}/locks/full-tools-${arch}.json" "${tool}"
  done
  for wheel in pre_commit gitlint_core jsonschema rpds_py pyyaml; do
    check "${wheel} wheel locked in full-python-${arch}" lock_entry "${dir}/locks/full-python-${arch}.json" "${wheel}"
  done
  check "full-python-${arch} holds only PyPI wheels" only_wheels "${dir}/locks/full-python-${arch}.json"
done
check "gitleaks is built from its tool module" grep -q 'go build .* github.com/zricethezav/gitleaks/v8' <(tr -d '\\\n' <"${containerfile}")
check "gitleaks tool module is prefetched" grep -q '"path": "components/agents/tools/gitleaks"' "${root}/.tekton/hypershell-agent-runtime-main-push.yaml"
check "tirith, fd and shellcheck are copied in" grep -q '^COPY --from=full-tools /full-tools/tirith /full-tools/fd /full-tools/shellcheck /usr/local/bin/$' "${containerfile}"
check "pip installs only local wheels" grep -q 'pip install --no-index --no-deps' "${containerfile}"

# Verifies: AGT-IMG-01.03
check "default user stays 10001:0" grep -q '^USER 10001:0$' "${containerfile}"
check "default HOME stays /home/agent" grep -q '^ENV HOME=/home/agent' "${containerfile}"
check "/home/agent and /sandbox stay 1777" grep -q '^install -d -m 1777 /rootfs/home/agent /rootfs/sandbox$' "${assemble}"

# Verifies: AGT-IMG-01.04
# code-implementation and update-openshell are the harnesses moving to this
# image (ARI-08 Rollout); any other harness pinned to it is checked too.
for harness in "${root}"/.fullsend/harness/*.yaml; do
  case "$(basename "${harness}")" in
    code-implementation.yaml | update-openshell.yaml) ;;
    *) grep -q 'hypershell-agent-runtime-main@' "${harness}" || continue ;;
  esac
  for key in GOPATH GOMODCACHE GOCACHE XDG_CACHE_HOME XDG_CONFIG_HOME CARGO_HOME npm_config_cache npm_config_prefix pnpm_config_store_dir; do
    check "$(basename "${harness}") sets ${key} under /sandbox" grep -qE "^    ${key}: /sandbox(/|$)" "${harness}"
  done
done

echo "fullsend-sandbox-contract: ${PASS} passed, ${FAIL} failed"
[[ "${FAIL}" -eq 0 ]]
