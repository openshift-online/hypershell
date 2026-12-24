#!/usr/bin/env bash
# Regenerate the hsctl CLI from the API server OpenAPI spec with the rh-trex-ai
# cli-generator, pinned in scripts/rh-trex-ai.ref.
#
# The generator writes a complete CLI project. Only the files listed in
# HAND_MAINTAINED below are ours; every other generated file is copied over
# components/cli. HyperShell never edits generated files; it configures the
# generator instead (--config-name, --oidc-client-id, see DEVELOPMENT.md).
#
# Usage: scripts/generate-cli.sh [--check]
#   --check  fail if any generated file differs from the committed one
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=scripts/lib/trex-checkout.sh
source "$root/scripts/lib/trex-checkout.sh"
trex_checkout "$root"

# Generated files HyperShell replaces with its own implementation.
HAND_MAINTAINED=(
  cmd/hsctl/main.go
  go.mod
  go.sum
  # The generator derives a create command's flags from the resource schema's
  # writable fields. dedicated_route is create-only: it lives on the
  # GatewayCreateRequest schema and is readOnly on the Gateway response schema,
  # so the generator structurally cannot emit a --dedicated-route flag. We
  # hand-maintain this create command until the generator learns to read the
  # create request body schema.
  cmd/hsctl/create/gateway/cmd.go
  # PlatformServiceAccount create returns the client secret once, so it needs
  # --output-file and must send only the create request fields. Its list takes
  # this API's own filters (status, cost_center, sort, order) and not the
  # generic search expression. The generated update and delete are used.
  cmd/hsctl/create/platformServiceAccount/cmd.go
  cmd/hsctl/list/platformServiceAccounts/cmd.go
  # PlatformServiceAccount get prints the same standard output as the generated
  # command, then writes the required-environment line of each federated
  # credential that sets environment to standard error (PLAT-CITR-26,
  # platform-service-accounts.spec.md "Imported accounts.").
  cmd/hsctl/get/platformServiceAccount/cmd.go
  # Gateway get prints the same standard output as the generated command, then
  # writes the source lines of an imported gateway to standard error
  # (CLI-EXT-07, hsctl-extension-commands.spec.md).
  cmd/hsctl/get/gateway/cmd.go
  # The generator's default list columns are name, id, then the first four
  # other fields in alphabetical order, then created_at. additional_ca_bundle
  # (OSG-ACA-01) would print a multi-line PEM in the table, and it and
  # can_manage_services (OSG-SVCX-17) would push cluster_id out of the gateway
  # list, so the list keeps its columns by hand until the generator accepts a
  # column override.
  cmd/hsctl/list/gateways/cmd.go
)

# Resource commands that live beside the generated ones but are written by hand:
# the scoped service account commands (they sit under a gateway) and the
# extension kinds, which are served under /api/hypershell/ext/ and so fall
# outside the single API prefix the generator handles.
HAND_MAINTAINED_COMMANDS=(
  cmd/hsctl/create/serviceAccount/cmd.go
  cmd/hsctl/get/serviceAccount/cmd.go
  cmd/hsctl/list/serviceAccounts/cmd.go
  cmd/hsctl/update/serviceAccount/cmd.go
  cmd/hsctl/delete/serviceAccount/cmd.go
  # gatewayAccess is a scoped sub-collection (/gateways/{id}/access), like
  # service accounts, so it is hand-maintained rather than generator-emitted.
  cmd/hsctl/create/gatewayAccess/cmd.go
  cmd/hsctl/list/gatewayAccess/cmd.go
  cmd/hsctl/update/gatewayAccess/cmd.go
  cmd/hsctl/delete/gatewayAccess/cmd.go
  # A gateway token is not a REST resource: hsctl requests it from the issuer
  # for a platform service account (PLAT-PSA-17).
  cmd/hsctl/create/gatewayToken/cmd.go
  # PlatformServiceAccount owners are a scoped sub-collection
  # (/platform_service_accounts/{id}/owners), so they are hand-written.
  cmd/hsctl/list/platformServiceAccountOwners/cmd.go
  # The account gateways list is the same kind of scoped sub-collection
  # (/platform_service_accounts/{id}/gateways, PLAT-PSA-19).
  cmd/hsctl/list/platformServiceAccountGateways/cmd.go
  cmd/hsctl/create/platformServiceAccountOwner/cmd.go
  cmd/hsctl/delete/platformServiceAccountOwner/cmd.go
  # Repository is a read-only extension kind from the CLI: hand-written get and
  # list only, no create or delete (see hsctl-extension-commands.spec.md).
  cmd/hsctl/get/repository/cmd.go
  cmd/hsctl/list/repositories/cmd.go
  # PlatformGatewayPolicy has every verb including update, plus reads of the
  # platform policy toggle, a gateway's effective policies, and a policy's
  # paginated gateways sub-collection, and a toggle change (CLI-EXT-06 in
  # hsctl-extension-commands.spec.md).
  cmd/hsctl/create/platformGatewayPolicy/cmd.go
  cmd/hsctl/get/platformGatewayPolicy/cmd.go
  cmd/hsctl/list/platformGatewayPolicies/cmd.go
  cmd/hsctl/list/platformGatewayPolicyGateways/cmd.go
  cmd/hsctl/update/platformGatewayPolicy/cmd.go
  cmd/hsctl/delete/platformGatewayPolicy/cmd.go
  cmd/hsctl/get/platformPolicySettings/cmd.go
  cmd/hsctl/update/platformPolicySettings/cmd.go
  cmd/hsctl/get/effectivePolicies/cmd.go
)
for kind in agentRuntime sandboxTemplate providerSpec providerBinding inferenceRoute secretSource ciProvider ciTrust; do
  for verb in create get delete; do
    HAND_MAINTAINED_COMMANDS+=("cmd/hsctl/$verb/$kind/cmd.go")
  done
  HAND_MAINTAINED_COMMANDS+=("cmd/hsctl/list/${kind}s/cmd.go")
done

mode="${1:-}"
cli="$root/components/cli"
scratch="$(mktemp -d)"
tmp="$scratch/out"
mkdir "$tmp"
trap 'rm -rf "$scratch"' EXIT

# A service inventory is read-only and its policy changes are gateway scoped.
# The generic generator assumes top-level lists support create and get by ID.
# Keep the canonical OpenAPI intact and use the hand-written wireServices
# command tree for this collection, including explicit public confirmation.
cp -R "$root/components/api-server/openapi" "$scratch/spec"
sed '/^  \/api\/hypershell\/v1\/services:$/,+1d' "$root/components/api-server/openapi/openapi.yaml" > "$scratch/spec/openapi.yaml"

(cd "$TREX_DIR/scripts/cli-generator" && go run . \
  --spec "$scratch/spec/openapi.yaml" \
  --out "$tmp" \
  --binary hsctl \
  --project hypershell \
  --oidc-client-id hypershell-cli \
  --config-name hypershell \
  --api-prefix /api/hypershell/v1 \
  --module github.com/openshift-online/hypershell/components/cli) >/dev/null
gofmt -w "$tmp"

# The native hsctl and the browser module share one command registration in
# cmd/hsctl/commands (specs/platform/hsctl-browser-build.spec.md, CLI-WASM-01).
# The generator writes its registration into package main, which the browser
# entry point cannot import, so move it into the shared package unchanged except
# for the package clause.
# A generator that stops writing this file would leave the shared registration
# stale while --check reports no drift, so a missing file is an error.
generated_registration="$tmp/cmd/hsctl/generated_commands.go"
if [[ ! -f "$generated_registration" ]]; then
  echo "error: the generator did not write cmd/hsctl/generated_commands.go;" \
    "update the move into cmd/hsctl/commands in $0" >&2
  exit 1
fi
mkdir -p "$tmp/cmd/hsctl/commands"
sed 's/^package main$/package commands/' "$generated_registration" \
  >"$tmp/cmd/hsctl/commands/generated_commands.go"
rm "$generated_registration"

drift=()
while IFS= read -r file; do
  skip=0
  for kept in "${HAND_MAINTAINED[@]}"; do
    [[ "$file" == "${kept%% *}" ]] && skip=1
  done
  [[ $skip == 1 ]] && continue

  if [[ "$mode" == "--check" ]]; then
    cmp -s "$tmp/$file" "$cli/$file" || drift+=("$file")
  else
    mkdir -p "$cli/$(dirname "$file")"
    cp "$tmp/$file" "$cli/$file"
  fi
done < <(cd "$tmp" && find . -type f | sed 's#^\./##' | sort)

# A resource command the generator no longer emits (the resource or operation
# left the OpenAPI spec) stays on disk and compiles, but nothing registers it.
# Report it so it is removed instead of lingering, as a stale "delete role" did.
orphans=()
while IFS= read -r file; do
  [[ -f "$tmp/$file" ]] && continue
  kept=0
  for known in "${HAND_MAINTAINED_COMMANDS[@]}"; do
    [[ "$file" == "$known" ]] && kept=1
  done
  ((kept)) || orphans+=("$file")
done < <(cd "$cli" && git ls-files --cached --others --exclude-standard -- cmd/hsctl |
  grep -E '^cmd/hsctl/(create|get|list|update|delete)/[^/]+/cmd\.go$' || true)

if ((${#orphans[@]})); then
  echo "Resource commands the generator no longer emits (delete them, or list them in HAND_MAINTAINED_COMMANDS in $0 if they are hand-written):" >&2
  printf '    - %s\n' "${orphans[@]}" >&2
fi

if [[ "$mode" == "--check" ]]; then
  if ((${#orphans[@]})); then
    exit 1
  fi
  if ((${#drift[@]})); then
    echo "Generated CLI files differ from the committed ones:" >&2
    printf '    - %s\n' "${drift[@]}" >&2
    echo "Run 'make generate-cli' and commit the result." >&2
    exit 1
  fi
  echo "No drift: generated CLI matches committed code"
fi
