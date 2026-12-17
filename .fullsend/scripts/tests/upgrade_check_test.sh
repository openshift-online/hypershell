#!/usr/bin/env bash
# Verifies: SDLC-HOOK-14.06
set -euo pipefail
PYTHONDONTWRITEBYTECODE=1 python3 "$(dirname "${BASH_SOURCE[0]}")/test_upgrade_check.py"
