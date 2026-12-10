#!/bin/sh
# Install only the OpenShell CLI for a remote HyperShell gateway.
set -eu

fail() {
  printf 'OpenShell CLI installation failed: %s\n' "$*" >&2
  exit 1
}

version=${OPENSHELL_VERSION:?Set OPENSHELL_VERSION to the gateway release, such as v0.0.109 or v0.0.116-rhaiv.6}
# A plain "vX.Y.Z" is a public NVIDIA/OpenShell release, downloaded and
# checksum-verified below. A suffixed version (e.g. "-rhaiv.6") names a
# downstream build that can be ahead of the last tagged public release and is
# not guaranteed proto-compatible with it -- there is no public release to
# download for it. That build is published as an image at
# quay.io/opendatahub/odh-openshell-cli under the exact same tag, so it is
# pulled and the CLI extracted from it instead.
printf '%s\n' "$version" | LC_ALL=C grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9.]+)?$' || fail "Invalid release version: $version"

install_dir=${OPENSHELL_INSTALL_DIR:-"${HOME}/.local/bin"}
mkdir -p "$install_dir"
work_dir=$(mktemp -d)
install_tmp=
trap 'rm -rf "$work_dir"; if [ -n "$install_tmp" ]; then rm -f "$install_tmp"; fi' EXIT
trap 'exit 1' HUP INT TERM

case "$version" in
  v[0-9]*.[0-9]*.[0-9]*-*)
    image="quay.io/opendatahub/odh-openshell-cli:${version}"
    host_os=$(uname -s)
    case "$host_os" in
      Linux | Darwin) ;;
      *)
        fail "This OpenShell build ($version) is only published as the Linux container image $image; supported installer hosts are Linux and macOS."
        ;;
    esac

    engine=
    for candidate in podman docker; do
      if command -v "$candidate" >/dev/null 2>&1 && "$candidate" info >/dev/null 2>&1; then
        engine=$candidate
        break
      fi
    done
    [ -n "$engine" ] || fail "Start podman or docker to install this downstream OpenShell CLI build ($image)."

    case "$host_os" in
      Linux)
        ctr_name="openshell-cli-install-$$"
        "$engine" create --name "$ctr_name" "$image" true >/dev/null 2>&1 || fail "Cannot pull $image."
        "$engine" cp "${ctr_name}:/usr/local/bin/openshell" "${work_dir}/openshell" 2>/dev/null || {
          "$engine" rm "$ctr_name" >/dev/null 2>&1
          fail "Cannot extract the openshell binary from $image."
        }
        "$engine" rm "$ctr_name" >/dev/null 2>&1
        ;;
      Darwin)
        # Downstream builds are published only as Linux container images. Keep
        # the CLI and gateway protobufs at the exact same version on macOS by
        # installing a transparent container-backed command instead of leaving
        # an older native CLI in place. The mounts preserve the state and local
        # files used by gateway login, provider ADC discovery, profile/policy
        # imports, uploads, and downloads. Login-related environment variables
        # are forwarded by name only, so they reach the CLI only when set in
        # the caller's environment and their values never appear in process
        # arguments.
        #
        # Browser login receives its result on a local callback listener in
        # the CLI. Inside a container that listener is only reachable when its
        # port is fixed and published, so for browser-capable "gateway login"
        # and "gateway add" invocations the wrapper pins the
        # port with OPENSHELL_CALLBACK_PORT (default 18080, or the caller's
        # value), publishes it on host loopback only, and binds the listener
        # to 0.0.0.0 inside the container (OPENSHELL_CALLBACK_* need OpenShell
        # v0.1.7 or later; older CLIs ignore them). Other commands publish no
        # port, so a long-running command never blocks a login. OpenShell's
        # browser suppression setting also disables port publication.
        #
        # OPENSHELL_FORWARD_ENV names more caller variables to forward by name,
        # such as a provider credential read by provider create --from-existing.
        cat > "${work_dir}/openshell" <<EOF
#!/bin/sh
set -eu

image='$image'
default_callback_port=18080
engine=
for candidate in podman docker; do
  if command -v "\$candidate" >/dev/null 2>&1 && "\$candidate" info >/dev/null 2>&1; then
    engine=\$candidate
    break
  fi
done
if [ -z "\$engine" ]; then
  printf 'OpenShell CLI requires a running podman or docker engine to run %s.\n' "\$image" >&2
  exit 1
fi

config_root=\${XDG_CONFIG_HOME:-"\${HOME}/.config"}
openshell_config="\${config_root}/openshell"
gcloud_config=\${CLOUDSDK_CONFIG:-"\${HOME}/.config/gcloud"}
mkdir -p "\$openshell_config"

# Follow OpenShell's browser suppression and command selection rules.
needs_callback() {
  case "\${OPENSHELL_NO_BROWSER:-}" in
    1 | [Tt][Rr][Uu][Ee]) return 1 ;;
  esac

  command_level=root
  skip_value=
  endpoint=
  explicit_registration=
  oidc=
  for arg in "\$@"; do
    if [ -n "\$skip_value" ]; then
      skip_value=
      continue
    fi
    case "\$arg" in
      -h | --help | -V | --version) return 1 ;;
      -g | --gateway | --gateway-endpoint | --workspace | --color)
        skip_value=1
        continue
        ;;
      -*) ;;
      *)
        case "\$command_level:\$arg" in
          root:gateway | root:gw) command_level=gateway; continue ;;
          gateway:login) command_level=login; continue ;;
          gateway:add) command_level=add; continue ;;
          root:* | gateway:*) return 1 ;;
        esac
        ;;
    esac
    if [ "\$command_level" = add ]; then
      case "\$arg" in
        --oidc-issuer | --oidc-issuer=*)
          oidc=1
          [ "\$arg" != --oidc-issuer ] || skip_value=1
          ;;
        --remote | --remote=* | --local)
          explicit_registration=1
          [ "\$arg" != --remote ] || skip_value=1
          ;;
        --name | --oidc-client-id | --oidc-audience | --oidc-scopes) skip_value=1 ;;
        -*) ;;
        *) endpoint=\$arg ;;
      esac
    fi
  done

  [ "\$command_level" != login ] || return 0
  [ "\$command_level" = add ] && [ -n "\$endpoint" ] || return 1
  # An explicit OIDC issuer takes precedence over plaintext or local mTLS.
  if [ -n "\$oidc" ]; then
    [ -z "\${OPENSHELL_OIDC_CLIENT_SECRET+x}" ]
    return
  fi
  case "\$endpoint" in
    http://* | ssh://*) return 1 ;;
  esac
  [ -z "\$explicit_registration" ]
}

callback_port=
if needs_callback "\$@"; then
  callback_port=\${OPENSHELL_CALLBACK_PORT:-\$default_callback_port}
  # Limit the number of digits before invoking the shell's integer comparison.
  case "\$callback_port" in
    '' | *[!0-9]* | 0* | ??????*) callback_port=invalid ;;
  esac
  if [ "\$callback_port" = invalid ] || [ "\$callback_port" -gt 65535 ]; then
    printf 'OPENSHELL_CALLBACK_PORT must be a port number from 1 to 65535.\n' >&2
    exit 1
  fi
fi

tty_flags=
if [ -t 0 ] && [ -t 1 ]; then
  tty_flags=-it
fi
userns_flag=
if [ "\$engine" = podman ]; then
  userns_flag=--userns=keep-id
fi

set -- "\$image" "\$@"
# OPENSHELL_FORWARD_ENV lists more caller variables, separated by spaces or
# commas, for the CLI in the container (for example ANTHROPIC_API_KEY for
# provider create --from-existing). Each name is forwarded by name only, so
# its value never appears in process arguments.
set -f
for name in \$(printf '%s' "\${OPENSHELL_FORWARD_ENV:-}" | tr ',' ' '); do
  case "\$name" in
    [!A-Za-z_]* | *[!A-Za-z0-9_]*)
      printf 'OPENSHELL_FORWARD_ENV must list environment variable names only.\n' >&2
      exit 1
      ;;
  esac
  set -- -e "\$name" "\$@"
done
set +f
if [ -d "\$gcloud_config" ]; then
  set -- \
    -e CLOUDSDK_CONFIG=/home/cli/.config/gcloud \
    -v "\${gcloud_config}:/home/cli/.config/gcloud:ro" \
    "\$@"
fi
if [ -n "\$callback_port" ]; then
  set -- \
    -p "127.0.0.1:\${callback_port}:\${callback_port}" \
    -e "OPENSHELL_CALLBACK_PORT=\${callback_port}" \
    -e OPENSHELL_CALLBACK_BIND_ADDRESS=0.0.0.0 \
    "\$@"
fi
set -- run --rm \
  \${tty_flags:+"\$tty_flags"} \${userns_flag:+"\$userns_flag"} \
  -e HOME=/home/cli \
  -e OPENSHELL_GATEWAY \
  -e OPENSHELL_GATEWAY_ENDPOINT \
  -e OPENSHELL_GATEWAY_INSECURE \
  -e OPENSHELL_WORKSPACE \
  -e OPENSHELL_COLOR \
  -e OPENSHELL_NO_BROWSER \
  -e OPENSHELL_OIDC_CLIENT_SECRET \
  -v "\${openshell_config}:/home/cli/.config/openshell" \
  -v "\${PWD}:\${PWD}" \
  -w "\${PWD}" \
  "\$@"

if [ -z "\$callback_port" ]; then
  exec "\$engine" "\$@"
fi
status=0
"\$engine" "\$@" || status=\$?
if [ "\$status" -eq 125 ] || [ "\$status" -eq 126 ]; then
  # The engine could not start the container (docker exits 125; rootless
  # podman with pasta exits 126 when it cannot publish the port), most often
  # because another program, or another OpenShell login, already uses it.
  printf 'OpenShell CLI could not start for browser login. If port %s on 127.0.0.1 is in use, set OPENSHELL_CALLBACK_PORT to a free port. For an OIDC gateway that supports device codes, you can also set OPENSHELL_NO_BROWSER=1.\n' "\$callback_port" >&2
fi
exit "\$status"
EOF
        ;;
    esac
    chmod 755 "${work_dir}/openshell"
    reported=$("${work_dir}/openshell" --version)
    [ "$reported" = "openshell ${version#v}" ] || [ "$reported" = "openshell ${version}" ] || fail "The CLI reports an unexpected version: $reported"
    ;;
  *)
    case "$(uname -s)/$(uname -m)" in
      Linux/x86_64) target=x86_64-unknown-linux-musl ;;
      Linux/aarch64 | Linux/arm64) target=aarch64-unknown-linux-musl ;;
      Darwin/arm64) target=aarch64-apple-darwin ;;
      *) fail 'Supported systems: Linux x86_64, Linux arm64, and macOS arm64.' ;;
    esac

    for command in curl tar mktemp; do
      command -v "$command" >/dev/null 2>&1 || fail "Required command is missing: $command"
    done
    if command -v sha256sum >/dev/null 2>&1; then
      checksum_command=sha256sum
    elif command -v shasum >/dev/null 2>&1; then
      checksum_command=shasum
    else
      fail 'Install sha256sum or shasum to verify the release.'
    fi

    asset="openshell-${target}.tar.gz"
    release_url="https://github.com/NVIDIA/OpenShell/releases/download/${version}"
    for file in "$asset" openshell-checksums-sha256.txt; do
      curl --proto '=https' --tlsv1.2 -fLsS --retry 3 --connect-timeout 15 --max-time 180 \
        "${release_url}/${file}" -o "${work_dir}/${file}" || fail "Cannot download $file from $version."
    done
    expected=$(awk -v asset="$asset" '$2 == asset { print $1 }' "${work_dir}/openshell-checksums-sha256.txt")
    [ "${#expected}" -eq 64 ] || fail "The release has no unique checksum for $asset."
    case "$expected" in *[!0-9a-fA-F]*) fail 'The release checksum is invalid.' ;; esac
    if [ "$checksum_command" = sha256sum ]; then
      actual=$(sha256sum "${work_dir}/${asset}")
    else
      actual=$(shasum -a 256 "${work_dir}/${asset}")
    fi
    [ "${actual%% *}" = "$expected" ] || fail "Checksum mismatch for $asset."

    # Extract only the CLI. Do not install or start a local gateway service.
    tar -xzf "${work_dir}/${asset}" -C "$work_dir" openshell
    [ -f "${work_dir}/openshell" ] && [ ! -L "${work_dir}/openshell" ] || fail 'The release has no regular CLI file.'
    chmod 755 "${work_dir}/openshell"
    reported=$("${work_dir}/openshell" --version)
    [ "$reported" = "openshell ${version#v}" ] || [ "$reported" = "openshell ${version}" ] || fail "The CLI reports an unexpected version: $reported"
    ;;
esac

install_tmp=$(mktemp "${install_dir}/.openshell.XXXXXX")
cat "${work_dir}/openshell" > "$install_tmp"
chmod 755 "$install_tmp"
mv -f "$install_tmp" "${install_dir}/openshell"
install_tmp=
printf 'Installed OpenShell CLI %s in %s\n' "$version" "$install_dir"
