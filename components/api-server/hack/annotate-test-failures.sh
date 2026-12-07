#!/usr/bin/env bash
# TEMPORARY (debugging PR #1263): run the API server tests and publish the
# output around each failing test as one GitHub annotation.
set -uo pipefail
log="$(mktemp)"
API_ENV=integration_testing go test -p 1 -v ./... -count=1 "$@" >"$log" 2>&1
rc=$?
cat "$log"
if [ "$rc" -ne 0 ]; then
  message="$(grep -E -B25 -- '--- FAIL|^FAIL|panic:' "$log" | grep -v 'level=INFO\|level=DEBUG' | tail -c 30000)"
  message="${message//'%'/'%25'}"
  message="${message//$'\r'/'%0D'}"
  message="${message//$'\n'/'%0A'}"
  echo "::error title=api-server test failures::${message}"
fi
exit "$rc"
