#!/usr/bin/env bash
# Verifies: SDLC-HOST-10
# jira-request.mjs credential modes (no network).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
node jira_request_test.mjs
