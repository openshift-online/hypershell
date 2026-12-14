#!/usr/bin/env bash
# shellcheck shell=bash
# issue-images.sh - stage authorized issue images (UI mockups, screenshots) for
# the agent sandbox.
#
# Sourced by pre-lifecycle.sh. Runs on the trusted runner before the sandbox
# exists. Adapted from fullsend-ai/agents scripts/lib/github-triage-images.lib.sh
# (fullsend-ai/agents#2179).
#
# Only images posted by the issue author, or by a user whose role on the
# repository is admin, maintain or write, may reach the model: anyone can
# comment on an issue, and text inside an image is an injection channel no
# sandbox check reads. The sandbox itself has no route to the image hosts.
#
# The allowed images and a manifest.json are written to
# ${FULLSEND_ISSUE_IMAGES_DIR}. Each lifecycle harness copies manifest.json and
# image-1 .. image-10 into /tmp/issue-images/ with optional host_files entries.
# The CI workflow points FULLSEND_ISSUE_IMAGES_DIR under RUNNER_TEMP; the local
# dispatcher gives each worker its own temporary directory. When the variable
# is unset no images are staged and the agent runs without them.
#
# An image is left out when its poster lacks the role or the permission lookup
# fails. The manifest counts those images so the agent can report them.
#
# Expected globals: REPO (owner/repo), NUMBER (issue number).
# Expected env: GH_TOKEN (read the issue and its comments).

[[ -n "${ISSUE_IMAGES_SH_LOADED:-}" ]] && return 0
ISSUE_IMAGES_SH_LOADED=1

# The harnesses mount manifest.json and image-1 .. image-10; keep the names
# and the limit in sync with their host_files entries.
ISSUE_IMAGES_MAX=10

_issue_images_log() { echo "issue-images: $*" >&2; }

# _issue_image_role_allows ROLE_NAME PERMISSION - succeed for admin, maintain
# and write. The collaborator permission endpoint reports maintain as
# permission "write" and triage as "read", so built-in role names are
# cross-checked against permission and a custom role falls back to its base
# permission.
_issue_image_role_allows() {
  local role_name="$1" permission="$2"
  case "${role_name}" in
    admin) [[ "${permission}" == "admin" ]] ;;
    maintain|write) [[ "${permission}" == "write" ]] ;;
    triage|read) return 1 ;;
    *) [[ "${permission}" == "admin" || "${permission}" == "write" ]] ;;
  esac
}

# _issue_image_poster_allowed LOGIN - succeed when LOGIN has the admin,
# maintain or write role on REPO. A login that is not a plain user name (empty
# for a deleted account, or a bot) and a failed lookup both fail.
_issue_image_poster_allowed() {
  local login="$1" fields role_name permission
  [[ "${login}" =~ ^[A-Za-z0-9][A-Za-z0-9-]*$ ]] || return 1
  fields=$(gh api "repos/${REPO}/collaborators/${login}/permission" \
    --jq '[(.role_name // ""), (.permission // "")] | @tsv' 2>/dev/null) || return 1
  IFS=$'\t' read -r role_name permission <<< "${fields}"
  _issue_image_role_allows "${role_name}" "${permission}"
}

# _issue_image_download URL OUT - download URL to OUT without credentials and
# print its content type. Never prints the URL: private image URLs carry a
# signed token.
_issue_image_download() {
  local url="$1" out="$2"
  # The runner env carries GH_TOKEN; keep every token away from the image
  # hosts even though curl does not read these variables itself.
  env -u GH_TOKEN -u GITHUB_TOKEN -u GH_ENTERPRISE_TOKEN \
    curl --fail --silent --proto '=https' --max-time 60 --max-filesize 20000000 \
      --output "${out}" --write-out '%{content_type}' "${url}" 2>/dev/null
}

# stage_issue_images - write the allowed images and manifest.json to
# ${FULLSEND_ISSUE_IMAGES_DIR}. Never fails the run: when the images cannot be
# listed, no manifest is written and the agent runs without images.
stage_issue_images() {
  local dir="${FULLSEND_ISSUE_IMAGES_DIR:-}"
  if [[ -z "${dir}" ]]; then
    _issue_images_log "FULLSEND_ISSUE_IMAGES_DIR is not set; no issue images staged"
    return 0
  fi
  if ! mkdir -p "${dir}"; then
    _issue_images_log "::warning::cannot create the issue image directory; no issue images staged"
    return 0
  fi
  # A reused directory could keep an earlier run's images. Remove only the
  # files this script owns; the directory is operator-supplied.
  local i
  rm -f "${dir}/manifest.json"
  for ((i = 1; i <= ISSUE_IMAGES_MAX; i++)); do rm -f "${dir}/image-${i}"; done

  local work
  if ! work=$(mktemp -d); then
    _issue_images_log "::warning::cannot create a work directory; no issue images staged"
    return 0
  fi
  local issue_json="${work}/issue.json" comments_json="${work}/comments.json"
  # posts.tsv: poster, source, URL, in document order (duplicates dropped,
  # order kept so mockup sequences survive). A deleted account's empty login is
  # written as "-" so the tab-separated fields stay aligned.
  local posts="${work}/posts.tsv" entries="${work}/entries.jsonl"
  # shellcheck disable=SC2016  # jq program: $u is a jq variable, not shell
  local imgs='def imgs: [(.body_html // "") | scan("src=\"(https://(?:private-)?user-images\\.githubusercontent\\.com/[A-Za-z0-9._~%&;=?/:+-]+)\"") | .[0] | gsub("&amp;"; "&")] | reduce .[] as $u ([]; if any(.[]; . == $u) then . else . + [$u] end) | .[];'
  local author
  if ! gh api -H "Accept: application/vnd.github.html+json" \
        "repos/${REPO}/issues/${NUMBER}" > "${issue_json}" 2>/dev/null \
      || ! gh api --paginate -H "Accept: application/vnd.github.html+json" \
        "repos/${REPO}/issues/${NUMBER}/comments" > "${comments_json}" 2>/dev/null \
      || ! author=$(jq -r '.user.login // ""' "${issue_json}" 2>/dev/null) \
      || ! jq -r "${imgs}"' . as $i | ($i | imgs) | [(if ($i.user.login // "") == "" then "-" else $i.user.login end), "issue body", .] | @tsv' \
        "${issue_json}" > "${posts}" 2>/dev/null \
      || ! jq -r "${imgs}"' .[] | . as $c | ($c | imgs) | [(if ($c.user.login // "") == "" then "-" else $c.user.login end), "comment", .] | @tsv' \
        "${comments_json}" >> "${posts}" 2>/dev/null; then
    _issue_images_log "::warning::cannot list the images attached to the issue; no issue images staged"
    rm -rf "${work}"
    return 0
  fi
  : > "${entries}"

  local url_re='^https://(private-)?user-images\.githubusercontent\.com/[A-Za-z0-9._~%&;=?/:+-]+$'
  local allowed_logins=$'\n' denied_logins=$'\n'
  local omitted=0 unreadable=0 attempted=0 staged=0
  local poster source url path ext ctype out
  while IFS=$'\t' read -r poster source url; do
    [[ "${url}" =~ ${url_re} ]] || continue
    path="${url%%\?*}"
    ext="${path##*.}"
    case "$(printf '%s' "${ext}" | tr '[:upper:]' '[:lower:]')" in
      svg|mp4|mov|webm) continue ;;
    esac

    if [[ -z "${author}" || "${poster}" != "${author}" ]]; then
      if [[ "${denied_logins}" == *$'\n'"${poster}"$'\n'* ]]; then
        omitted=$((omitted + 1))
        continue
      fi
      if [[ "${allowed_logins}" != *$'\n'"${poster}"$'\n'* ]]; then
        if _issue_image_poster_allowed "${poster}"; then
          allowed_logins+="${poster}"$'\n'
        else
          denied_logins+="${poster}"$'\n'
          omitted=$((omitted + 1))
          continue
        fi
      fi
    fi

    [[ "${attempted}" -lt "${ISSUE_IMAGES_MAX}" ]] || continue
    attempted=$((attempted + 1))
    out="${dir}/image-${attempted}"
    if ctype=$(_issue_image_download "${url}" "${out}"); then
      ctype="$(printf '%s' "${ctype%%;*}" | tr '[:upper:]' '[:lower:]' | tr -d '[:space:]')"
    else
      ctype=""
    fi
    case "${ctype}" in
      image/png|image/jpeg|image/gif|image/webp)
        jq -nc --arg file "image-${attempted}" --arg source "${source}" \
          --arg posted_by "${poster}" --arg content_type "${ctype}" \
          '{file: $file, source: $source, posted_by: $posted_by, content_type: $content_type}' >> "${entries}"
        staged=$((staged + 1))
        ;;
      *)
        rm -f "${out}"
        unreadable=$((unreadable + 1))
        ;;
    esac
  done < "${posts}"

  if ! jq -n --slurpfile images "${entries}" --argjson omitted "${omitted}" \
      --argjson unreadable "${unreadable}" \
      '{images: $images, omitted: $omitted, unreadable: $unreadable}' > "${dir}/manifest.json"; then
    _issue_images_log "::warning::cannot write the issue image manifest; no issue images staged"
    rm -f "${dir}/manifest.json"
    for ((i = 1; i <= ISSUE_IMAGES_MAX; i++)); do rm -f "${dir}/image-${i}"; done
    rm -rf "${work}"
    return 0
  fi
  rm -rf "${work}"
  _issue_images_log "${staged} staged, ${omitted} left out (poster not authorized), ${unreadable} unreadable"
}
