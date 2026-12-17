#!/usr/bin/env bash
# Resolve a commit-tagged Konflux image whose build inputs match the base tree.
# Pipeline-only commits may not publish a tag; never cross a source change.
main_image() {
  local wt=$1 name=$2 sha ref tree grep_status
  shift 2
  local -a inputs
  case "${name}" in
    hypershell-control-plane-main)
      # Match the API paths COPY'd by components/control-plane/Dockerfile;
      # docs alongside those paths do not change the controller image.
      inputs=(components/control-plane components/api-server/go.mod components/api-server/go.sum
        components/api-server/cmd components/api-server/pkg components/api-server/plugins
        components/api-server/openapi components/api-server/proto
        components/cli/go.mod components/cli/go.sum components/cli/pkg/kustomize
        charts/openshell OPENSHELL_VERSION Dockerfile) ;;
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
