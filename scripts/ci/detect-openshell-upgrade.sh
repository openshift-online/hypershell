#!/usr/bin/env bash
# Compare the actual version in the PR merge result with its event base.
set -euo pipefail
[[ $# == 2 ]] || { echo "usage: $0 <base> <merge-result>" >&2; exit 2; }
version() {
  git show "$1:OPENSHELL_VERSION" | awk -F= '/^OPENSHELL_TAG=/{count++; value=$2} END {if (count != 1 || value == "") exit 1; print value}'
}
base=$(version "$1")
head=$(version "$2")
if [[ "$base" != "$head" ]]; then
  echo 'changed=true'
else
  echo 'changed=false'
fi
