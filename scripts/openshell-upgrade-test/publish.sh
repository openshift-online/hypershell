#!/usr/bin/env bash
# Publish the rendered upgrade report on a pull request.
#
# Usage: publish.sh <pr number>
# Needs: GH_TOKEN and GH_REPO (owner/name), UPGRADE_TEST_DIR with the files
# that `run.sh report` wrote. The token needs issues: write and
# pull-requests: write.
#
# 1. One issue per PR stores report.html as an issue artifact, because a pull
#    request cannot show one. The issue mentions the PR, so the PR timeline
#    links to it, and it is closed: it holds the report and nothing else.
#    Each run updates the same artifact; GitHub keeps earlier runs as versions.
# 2. One comment on the PR carries the summary and a link to that artifact. It
#    is found by its hidden marker and edited in place. The marker also records
#    the issue number, so later runs find the issue without a search.
# Issue artifacts are a GitHub public preview. If they fail, the comment is
# still posted and points at the run's artifact instead.
set -uo pipefail

PR=${1:?usage: publish.sh <pr number>}
: "${GH_REPO:?GH_REPO must be owner/name}"
: "${UPGRADE_TEST_DIR:?}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
D="${UPGRADE_TEST_DIR}"
MARKER='<!-- openshell-upgrade-test -->'
ARTIFACT_NAME='OpenShell upgrade test report'
API_VERSION=(-H 'X-GitHub-Api-Version: 2026-03-10')

log() { printf 'publish: %s\n' "$*" >&2; }

[[ -s "${D}/comment.md" ]] || { log "no comment.md; nothing to publish"; exit 0; }

# The bot's existing report comment, if any.
comment_id="" issue=""
existing=$(gh api --paginate "repos/${GH_REPO}/issues/${PR}/comments" \
  --jq ".[] | select(.user.login == \"github-actions[bot]\") | select(.body | startswith(\"${MARKER}\")) | {id, body}" \
  | tail -1)
if [[ -n "${existing}" ]]; then
  comment_id=$(jq -r .id <<<"${existing}")
  issue=$(jq -r .body <<<"${existing}" | sed -n 's/.*<!-- report-issue: \([0-9][0-9]*\) -->.*/\1/p' | head -1)
fi

# The report issue: reuse it if it is still ours, else create one.
if [[ -n "${issue}" ]] && ! gh api "repos/${GH_REPO}/issues/${issue}" \
    --jq '.user.login == "github-actions[bot]" and (.pull_request == null)' 2>/dev/null | grep -qx true; then
  log "recorded issue #${issue} is gone or not ours; creating a new one"
  issue=""
fi
if [[ -z "${issue}" ]]; then
  body=$(cat <<EOF
HTML report of the OpenShell upgrade test for #${PR}.

Open **${ARTIFACT_NAME}** under Artifacts, then select **Preview**. Each run of the E2E job "OpenShell upgrade (opt-in)" updates the same artifact; earlier runs stay in its version history.

This issue only stores the report, so it is closed. Discuss the results on the pull request.
EOF
)
  issue=$(jq -n --arg t "OpenShell upgrade report for PR #${PR}" --arg b "${body}" '{title:$t, body:$b}' \
    | gh api -X POST "repos/${GH_REPO}/issues" --input - --jq .number) || issue=""
  if [[ -n "${issue}" ]]; then
    gh api -X PATCH "repos/${GH_REPO}/issues/${issue}" -f state=closed -f state_reason=completed >/dev/null \
      || log "could not close issue #${issue}"
    log "created report issue #${issue}"
  else
    log "could not create the report issue"
  fi
fi

# The HTML report as an artifact on that issue, created or updated in place.
report_url=""
if [[ -n "${issue}" && -s "${D}/report.html" ]]; then
  number=$(gh api "${API_VERSION[@]}" "repos/${GH_REPO}/issues/${issue}/artifacts?type=embedded_html&per_page=100" \
    --jq ".[] | select(.name == \"${ARTIFACT_NAME}\") | .number" 2>/dev/null | head -1)
  payload=$(jq -n --arg n "${ARTIFACT_NAME}" --rawfile b "${D}/report.html" '{type:"embedded_html", name:$n, body:$b}')
  if [[ -n "${number}" ]]; then
    report_url=$(jq 'del(.type)' <<<"${payload}" | gh api -X PATCH "${API_VERSION[@]}" \
      "repos/${GH_REPO}/issues/${issue}/artifacts/${number}" --input - --jq '.html_url // empty')
  else
    report_url=$(gh api -X POST "${API_VERSION[@]}" "repos/${GH_REPO}/issues/${issue}/artifacts" \
      --input - --jq '.html_url // empty' <<<"${payload}")
  fi
  # A null html_url still means the artifact is on the issue.
  [[ -n "${report_url}" ]] || report_url="https://github.com/${GH_REPO}/issues/${issue}"
  log "HTML report: ${report_url}"
fi

# Render the comment again with the link, then post or edit it.
if [[ -n "${report_url}" ]]; then
  jq --arg u "${report_url}" '.report_url = $u' "${D}/facts.json" > "${D}/facts.json.tmp" \
    && mv "${D}/facts.json.tmp" "${D}/facts.json"
  python3 "${SCRIPT_DIR}/render.py" "${D}" || log "render.py failed; posting the comment without the link"
fi
comment=$(cat "${D}/comment.md")
[[ -n "${issue}" ]] && comment+=$'\n'"<!-- report-issue: ${issue} -->"
if [[ -n "${comment_id}" ]]; then
  jq -n --arg b "${comment}" '{body:$b}' | gh api -X PATCH "repos/${GH_REPO}/issues/comments/${comment_id}" --input - >/dev/null
else
  jq -n --arg b "${comment}" '{body:$b}' | gh api -X POST "repos/${GH_REPO}/issues/${PR}/comments" --input - >/dev/null
fi
