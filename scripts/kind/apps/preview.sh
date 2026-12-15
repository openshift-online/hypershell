#!/usr/bin/env bash
# Run from the repository root with the workspace dependencies installed.
set -euo pipefail
lab=scripts/kind/apps
w="${XDG_RUNTIME_DIR:?}/hsfull"
unit=(systemd-run --user --collect --property="WorkingDirectory=$PWD" --setenv=PATH="$PATH")
dependent=(--property=BindsTo=hsapps-kind.service --property=After=hsapps-kind.service)

case "${1:-full}" in
    stop) systemctl --user stop hsapps-kind.service ;;
    hsctl) shift; exec "$w/bin/hsctl" "$@" ;;
    full|browser|start|proof|lazy|restart)
        test -f "$w/address" || { echo "The full Kind console session is unavailable." >&2; exit 1; }
        options=()
        if [[ ${1:-} == proof ]]; then options+=(--proof); fi
        if [[ ${1:-} == lazy ]]; then options+=(--lazy); fi
        if [[ ${1:-} == restart ]]; then options+=(--restart); fi
        "${unit[@]}" "${dependent[@]}" --setenv=DISPLAY="${DISPLAY:-}" "$(command -v node)" "$lab/browser.cjs" "${options[@]}"
        ;;
    *) echo "Usage: $0 [browser|full|proof|lazy|restart|hsctl|stop]" >&2; exit 2 ;;
esac
