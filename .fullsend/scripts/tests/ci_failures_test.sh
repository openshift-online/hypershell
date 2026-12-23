#!/usr/bin/env bash
# Verifies: SDLC-HOOK-17
# Runs the failed-check report tests. Auto-discovered by
# scripts/run-shell-unit-tests.sh.
set -euo pipefail
python3 "$(dirname "${BASH_SOURCE[0]}")/test_ci_failures.py"
