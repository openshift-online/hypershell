#!/usr/bin/env bash
# Assertions are single-quoted strings evaluated later by _check (eval), so
# variables referenced only inside them look unexpanded or unused to shellcheck.
# shellcheck disable=SC2016,SC2034
# issue_images_test.sh - unit tests for scripts/lib/issue-images.sh and its
# pre-lifecycle.sh wiring.
#
# Drives stage_issue_images with stubbed `gh` and `curl` on PATH. Covers poster
# authorization, file-type filtering, the image cap, credential-free downloads,
# signed-URL redaction, stale-file cleanup, and best-effort failure handling.
# Auto-discovered by scripts/run-shell-unit-tests.sh.

set -uo pipefail

_here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
LIB="${_here}/../lib/issue-images.sh"
PRE="${_here}/../pre-lifecycle.sh"

PASS=0
FAIL=0
_ok() { PASS=$((PASS + 1)); printf 'ok   - %s\n' "$1"; }
_no() { FAIL=$((FAIL + 1)); printf 'FAIL - %s\n' "$1"; [[ -n "${2:-}" ]] && printf '       %s\n' "$2"; }
_check() { if eval "$2"; then _ok "$1"; else _no "$1" "${3:-}"; fi; }

command -v jq >/dev/null 2>&1 || { echo "SKIP: jq is required"; exit 0; }

WORK="$(mktemp -d)"
trap 'rm -rf "${WORK}"' EXIT
BIN="${WORK}/bin"
mkdir -p "${BIN}"

# ---- Mock gh ---------------------------------------------------------------
# MOCK_ISSUE / MOCK_COMMENTS: JSON fixture files (html media type responses).
# MOCK_ROLES: lines "login role_name permission"; an absent login fails.
# MOCK_GH_FAIL_LIST=1: the issue fetch fails. Every call is logged.
cat > "${BIN}/gh" <<'MOCK'
#!/usr/bin/env bash
set -uo pipefail
printf '%s\n' "$*" >> "${MOCK_GH_LOG}"
[[ "${1:-}" == "api" ]] || exit 2
shift
path=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --jq|-H) shift 2;;
    repos/*) path="$1"; shift;;
    *) shift;;
  esac
done
case "${path}" in
  */collaborators/*/permission)
    login="${path%/permission}"; login="${login##*/}"
    line="$(grep -E "^${login} " "${MOCK_ROLES:-/dev/null}" | head -1)" || exit 1
    [[ -n "${line}" ]] || exit 1
    read -r _ role perm <<< "${line}"
    printf '%s\t%s\n' "${role}" "${perm}"
    exit 0;;
  */issues/*/comments) cat "${MOCK_COMMENTS}"; exit 0;;
  */issues/*)
    [[ "${MOCK_GH_FAIL_LIST:-}" == 1 ]] && exit 1
    cat "${MOCK_ISSUE}"; exit 0;;
esac
exit 3
MOCK
chmod +x "${BIN}/gh"

# ---- Mock curl -------------------------------------------------------------
# URL path decides the outcome: "fail" exits 22, "page" serves text/html,
# anything else serves image/png. Arguments and env are logged for checks.
cat > "${BIN}/curl" <<'MOCK'
#!/usr/bin/env bash
out=""; url=""
printf 'ARGS %s\n' "$*" >> "${MOCK_CURL_LOG}"
env | grep -E '^(GH_TOKEN|GITHUB_TOKEN)=' >> "${MOCK_CURL_LOG}" || true
while [[ $# -gt 0 ]]; do
  case "$1" in
    --output) out="$2"; shift 2;;
    --write-out|--proto|--max-time|--max-filesize) shift 2;;
    https://*) url="$1"; shift;;
    *) shift;;
  esac
done
case "${url}" in
  *fail*) exit 22;;
  *page*) printf '<html></html>' > "${out}"; printf 'text/html; charset=utf-8';;
  *) printf 'PNGDATA' > "${out}"; printf 'image/png';;
esac
MOCK
chmod +x "${BIN}/curl"

U="https://private-user-images.githubusercontent.com/1/abc"
_img() { printf '<img src="%s/%s?jwt=SECRETJWT&amp;x=1">' "${U}" "$1"; }

# _issue AUTHOR BODY_HTML -> issue fixture
_issue() { jq -nc --arg l "$1" --arg b "$2" '{user:{login:$l}, body_html:$b}' > "${WORK}/issue.json"; }
# _comments '[["login","html"],...]' -> comments fixture
_comments() { jq -c 'map({user:{login:.[0]}, body_html:.[1]})' <<< "$1" > "${WORK}/comments.json"; }

# _stage DIR [env KEY=VAL ...] - run stage_issue_images in a clean env.
_stage() {
  local dir="$1"; shift
  : > "${WORK}/gh.log"; : > "${WORK}/curl.log"
  env -i PATH="${BIN}:/usr/bin:/bin" HOME="${WORK}" LC_ALL=C \
    GH_TOKEN=tok-should-not-leak \
    MOCK_GH_LOG="${WORK}/gh.log" MOCK_CURL_LOG="${WORK}/curl.log" \
    MOCK_ISSUE="${WORK}/issue.json" MOCK_COMMENTS="${WORK}/comments.json" \
    MOCK_ROLES="${WORK}/roles" \
    FULLSEND_ISSUE_IMAGES_DIR="${dir}" "$@" \
    bash -c 'set -euo pipefail; REPO=o/r; NUMBER=7; . "$1"; stage_issue_images' _ "${LIB}" \
    > "${WORK}/out.log" 2>&1
}
_m() { jq -r "$2" "$1/manifest.json"; }

# ---- A: authorization ------------------------------------------------------
printf 'writer write write\nmaint maintain write\nreader read read\nweird write read\ncustom custom-role write\n' > "${WORK}/roles"
_issue author "$(_img a1.png)"
_comments "$(jq -nc --arg w "$(_img w.png)" --arg m "$(_img m.png)" --arg r "$(_img r.png)" \
  --arg x "$(_img x.png)" --arg c "$(_img c.png)" --arg u "$(_img u.png)" --arg a "$(_img a2.png)" \
  '[["writer",$w],["maint",$m],["reader",$r],["weird",$x],["custom",$c],["stranger",$u],["author",$a],["reader",$r]]')"
D="${WORK}/A"
_stage "${D}"
rc=$?
_check "staging exits 0" '[[ ${rc} == 0 ]]' "$(cat "${WORK}/out.log")"
_check "author, writer, maintainer and custom write role images are staged" \
  '[[ "$(_m "${D}" "[.images[].posted_by] | join(\",\")")" == "author,writer,maint,custom,author" ]]' \
  "manifest=$(cat "${D}/manifest.json" 2>/dev/null)"
_check "the issue body image comes first" '[[ "$(_m "${D}" ".images[0].source")" == "issue body" ]]'
_check "read role, role_name write with read permission, and unknown users are omitted" \
  '[[ "$(_m "${D}" ".omitted")" == 4 ]]' "manifest=$(cat "${D}/manifest.json" 2>/dev/null)"
_check "each poster is looked up once and the author never" \
  '[[ $(grep -c "collaborators/reader/" "${WORK}/gh.log") == 1 && $(grep -c "collaborators/author/" "${WORK}/gh.log") == 0 ]]' \
  "$(cat "${WORK}/gh.log")"
_check "staged files exist with the recorded names" '[[ -f "${D}/image-1" && -f "${D}/image-5" && ! -e "${D}/image-6" ]]'
_check "curl gets no token, header or env credential" \
  '! grep -qiE "authorization|tok-should-not-leak|GH_TOKEN" "${WORK}/curl.log"' "$(cat "${WORK}/curl.log")"
_check "curl is limited to https with a timeout and size cap" \
  'grep -q -- "--proto =https --max-time 60 --max-filesize" "${WORK}/curl.log"'
_check "the &amp; entity is decoded in download URLs" 'grep -q "jwt=SECRETJWT&x=1" "${WORK}/curl.log"'
_check "signed URLs never appear in the log or manifest" \
  '! grep -q SECRETJWT "${WORK}/out.log" "${D}/manifest.json"' "$(cat "${WORK}/out.log")"

# ---- B: file-type filtering ------------------------------------------------
: > "${WORK}/roles"
_issue author "$(_img ok.png)$(_img v.svg)$(_img m.mp4)$(_img page.png)$(_img fail.png)"
_comments '[]'
D="${WORK}/B"
_stage "${D}"
_check "SVG and video are never downloaded" '! grep -qE "\.svg|\.mp4" "${WORK}/curl.log"'
_check "html content and failed downloads count as unreadable" \
  '[[ "$(_m "${D}" ".unreadable")" == 2 && "$(_m "${D}" ".images | length")" == 1 ]]' \
  "manifest=$(cat "${D}/manifest.json" 2>/dev/null)"
_check "unreadable files are removed" '[[ -f "${D}/image-1" && ! -e "${D}/image-2" && ! -e "${D}/image-3" ]]'

# ---- C: image cap ----------------------------------------------------------
body=""; for i in $(seq 1 12); do body+="$(_img "n${i}.png")"; done
_issue author "${body}"
D="${WORK}/C"
_stage "${D}"
_check "more than 10 allowed images stage 10 with 10 downloads" \
  '[[ "$(_m "${D}" ".images | length")" == 10 && $(grep -c "^ARGS" "${WORK}/curl.log") == 10 ]]'

# ---- D: stale files are cleared, other files are kept ----------------------
D="${WORK}/D"; mkdir -p "${D}"
printf 'old' > "${D}/image-9"; printf 'keep' > "${D}/unrelated"
_issue author "$(_img only.png)"
_stage "${D}"
_check "earlier run images are removed but unrelated files are kept" \
  '[[ ! -e "${D}/image-9" && -f "${D}/unrelated" && -f "${D}/image-1" ]]'

# ---- E: no images ----------------------------------------------------------
_issue author "<p>no pictures</p>"
D="${WORK}/E"
_stage "${D}"
_check "no images writes an empty manifest" \
  '[[ "$(_m "${D}" ".images | length")" == 0 && "$(_m "${D}" ".omitted")" == 0 ]]'

# ---- F: listing failure ----------------------------------------------------
D="${WORK}/F"
_stage "${D}" MOCK_GH_FAIL_LIST=1
rc=$?
_check "a listing failure exits 0 and writes no manifest" '[[ ${rc} == 0 && ! -e "${D}/manifest.json" ]]'

# ---- G: unset folder -------------------------------------------------------
_stage ""
rc=$?
_check "an unset FULLSEND_ISSUE_IMAGES_DIR stages nothing and calls no API" \
  '[[ ${rc} == 0 && ! -s "${WORK}/gh.log" && ! -s "${WORK}/curl.log" ]]'

# ---- H: pre-lifecycle wiring -----------------------------------------------
_check "pre-lifecycle.sh sources the library and stages best-effort" \
  'grep -q "lib/issue-images.sh" "${PRE}" && grep -q "stage_issue_images ||" "${PRE}"'
for h in triage spec-implementation spec-review code-implementation code-review; do
  f="${_here}/../../harness/${h}.yaml"
  _check "${h} harness mounts the manifest and 10 image slots as optional" \
    '[[ $(grep -cE "src: [$][{]FULLSEND_ISSUE_IMAGES_DIR[}]/(manifest\.json|image-[0-9]+)$" "${f}") == 11 && ! $(grep -c "github-user-images" "${f}") -gt 0 ]]'
done

printf '\n%d passed, %d failed\n' "${PASS}" "${FAIL}"
[[ "${FAIL}" -eq 0 ]]
