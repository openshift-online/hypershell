#!/usr/bin/env bash
# Resolve a commit-tagged Konflux image whose build inputs match the base tree.
# Pipeline-only commits may not publish a tag; never cross a source change.

# Succeed when the controller Dockerfile builds Go only from the control-plane
# module, with default build settings. Then every package it compiles is in the
# graph of that module's packages. Comments are dropped and continuations
# joined first, as Docker does.
controller_build_is_plain() {
  local dockerfile=$1 text line go_runs cgo_off
  local go_cmd='(^|[^[:alnum:]_-])go +(build|install|list|run|generate)([^[:alnum:]_-]|$)'
  text=$(grep -v '^[[:space:]]*#' "${dockerfile}" | sed -e ':a' -e '/\\$/{N;s/\\\n/ /;ba' -e '}') || return 1
  while IFS= read -r line; do
    # Settings that can change which files or packages a build selects.
    if grep -Eq -- '-tags|GOFLAGS|GOEXPERIMENT|-overlay|-modfile|CGO_ENABLED=[^0]|go +-C|<<' <<< "${line}"; then
      echo "the controller Dockerfile changes Go build settings: ${line:0:120}" >&2
      return 1
    fi
    # The listing runs with cgo off, so every Go command must too.
    go_runs=$({ grep -Eo "${go_cmd}" <<< "${line}" || true; } | wc -l)
    cgo_off=$({ grep -Eo 'CGO_ENABLED=0( |$)' <<< "${line}" || true; } | wc -l)
    if (( cgo_off < go_runs )); then
      echo "the controller Dockerfile runs Go without CGO_ENABLED=0: ${line:0:120}" >&2
      return 1
    fi
    # Packages of another module, named by path or by import path.
    if grep -Fq '../' <<< "${line}" \
      || grep -Eo 'hypershell/components/[^/ ]*' <<< "${line}" | grep -vqx 'hypershell/components/control-plane'; then
      echo "the controller Dockerfile names another module: ${line:0:120}" >&2
      return 1
    fi
    # A build in the module through make or a script hides its Go commands.
    if grep -Eq 'cd +components/control-plane( |$)' <<< "${line}" \
      && grep -Eq '(^|[ ;&|])(make|sh|bash)( |$)|[^ ]\.sh( |$)' <<< "${line}"; then
      echo "the controller Dockerfile builds through make or a script: ${line:0:120}" >&2
      return 1
    fi
    # A directory change outside the control-plane module.
    if grep -Eo 'cd +[^ ;&|]+' <<< "${line}" | grep -Evq '^cd +components/control-plane(/[^ ]*)?$'; then
      echo "the controller Dockerfile builds outside components/control-plane: ${line:0:120}" >&2
      return 1
    fi
    # A Go build that does not run in the control-plane module.
    if grep -Eq "${go_cmd}" <<< "${line}" \
      && ! grep -Eq 'cd +components/control-plane( |$)' <<< "${line}" \
      && ! grep -Eq 'cd +components/control-plane/tools/helm( |$)' <<< "${line}"; then
      echo "the controller Dockerfile runs Go outside components/control-plane: ${line:0:120}" >&2
      return 1
    fi
  done <<< "${text}"
}

# Print, relative to the worktree, each in-repository package directory outside
# components/control-plane that the controller module's packages import, for
# every architecture the image is built for. Fails when Go cannot list them or
# the Dockerfile is not a plain build of that module. Listing the whole module
# can only list more than the image compiles; nested modules such as
# tools/helm sit under components/control-plane, which is compared whole. Go
# runs without a workspace or module updates, as the image build does. Listing
# the base tree is enough: when those directories (and go.mod) match another
# commit, their imports match too, so that commit has the same graph. The
# worktree must be clean so the listing reads the committed tree.
controller_go_dirs() {
  local wt=$1 root arch out dir all=""
  root=$(cd "${wt}" && pwd -P) || return 1
  command -v go >/dev/null || return 1
  if [[ -n "$(git -C "${root}" status --porcelain)" ]]; then
    echo "${wt} has local changes" >&2
    return 1
  fi
  controller_build_is_plain "${root}/components/control-plane/Dockerfile" || return 1
  for arch in amd64 arm64; do
    out=$(cd "${root}/components/control-plane" && GOWORK=off GOFLAGS=-mod=readonly CGO_ENABLED=0 \
      GOOS=linux GOARCH="${arch}" go list -deps -f '{{.Dir}}' ./...) || return 1
    all+="${out}"$'\n'
  done
  while IFS= read -r dir; do
    case "${dir}" in
      "${root}/components/control-plane" | "${root}/components/control-plane/"*) ;;
      "${root}/"*) printf '%s\n' "${dir#"${root}/"}" ;;
    esac
  done <<< "${all}" | sort -u
}

main_image() {
  local wt=$1 name=$2 sha ref tree grep_status go_dirs
  shift 2
  local -a inputs
  case "${name}" in
    hypershell-control-plane-main)
      # Match the paths COPY'd by components/control-plane/Dockerfile; docs
      # alongside those paths do not change the controller image.
      inputs=(components/control-plane components/api-server/go.mod components/api-server/go.sum
        components/api-server/openapi components/api-server/proto
        components/cli/go.mod components/cli/go.sum components/cli/pkg/kustomize
        charts/openshell OPENSHELL_VERSION Dockerfile)
      # The image copies all API Go code but compiles only the packages the
      # control-plane module imports. A main commit that changes another API package
      # (an API-only fix) publishes no controller image, and the image of
      # the commit before it is still the base's controller.
      if go_dirs=$(controller_go_dirs "${wt}") && [[ -n "${go_dirs}" ]]; then
        mapfile -t -O "${#inputs[@]}" inputs <<< "${go_dirs}"
        echo "comparing the API packages the controller module imports: $(tr '\n' ' ' <<< "${go_dirs}")" >&2
      else
        echo "cannot list the controller's Go packages; comparing all copied API code" >&2
        inputs+=(components/api-server/cmd components/api-server/pkg components/api-server/plugins)
      fi ;;
    hypershell-api-server-main)
      inputs=(components/api-server) ;;
    *) echo "unsupported image ${name}" >&2; return 1 ;;
  esac
  while IFS= read -r sha; do
    [[ -n "${sha}" ]] || continue
    local -a compare_inputs=("${inputs[@]}")
    if [[ "${name}" == hypershell-control-plane-main ]]; then
      # Go excludes test files from production builds. Ignore plugin test
      # changes only when neither tree embeds files in that directory: an
      # embed directive could otherwise make a test file a runtime input.
      local safe_to_ignore_tests=true
      for tree in "${sha}" HEAD; do
        grep_status=0
        git -C "${wt}" grep -q -e '^[[:space:]]*//go:embed[[:space:]]' "${tree}" -- components/api-server/plugins || grep_status=$?
        if [[ "${grep_status}" != 1 ]]; then
          safe_to_ignore_tests=false
        fi
      done
      if [[ "${safe_to_ignore_tests}" == true ]]; then
        compare_inputs+=(':(exclude,glob)components/api-server/plugins/**/*_test.go')
      fi
    fi
    if ! git -C "${wt}" diff --quiet "${sha}" HEAD -- "${compare_inputs[@]}"; then
      echo "no published ${name} image matches the base build inputs (stopped at ${sha})" >&2
      return 1
    fi
    ref="${KONFLUX_REGISTRY}/${name}:${sha}"
    if skopeo inspect --raw "docker://${ref}" >/dev/null 2>&1; then
      echo "resolved ${name} base image to ${sha}" >&2
      printf '%s\n' "${ref}"
      return 0
    fi
    echo "no published ${name} image for ${sha}; checking earlier matching inputs" >&2
  done < <(git -C "${wt}" log --format=%H HEAD -- "$@")
  return 1
}
