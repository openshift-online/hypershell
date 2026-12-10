#!/usr/bin/env bash
# Unit tests for scripts/cluster/console-session-db.sh. No cluster or database
# required: a fake kubectl-like function records what would be sent.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
# shellcheck source=output.sh
source "${SCRIPT_DIR}/output.sh"
# shellcheck source=console-session-db.sh
source "${SCRIPT_DIR}/console-session-db.sh"

PASS=0
FAIL=0

assert_eq() {
  local want="$1" got="$2" label="$3"
  if [[ "${want}" == "${got}" ]]; then
    PASS=$((PASS + 1))
  else
    FAIL=$((FAIL + 1))
    printf 'FAIL: %s (want=%q got=%q)\n' "${label}" "${want}" "${got}"
  fi
}

assert_ok() {
  local label="$1"
  shift
  if "$@" >/dev/null 2>&1; then
    PASS=$((PASS + 1))
  else
    FAIL=$((FAIL + 1))
    printf 'FAIL: %s (expected success)\n' "${label}"
  fi
}

assert_fail() {
  local label="$1"
  shift
  if "$@" >/dev/null 2>&1; then
    FAIL=$((FAIL + 1))
    printf 'FAIL: %s (expected failure)\n' "${label}"
  else
    PASS=$((PASS + 1))
  fi
}

assert_contains() {
  local haystack="$1" needle="$2" label="$3"
  if grep -qF -- "${needle}" <<<"${haystack}"; then
    PASS=$((PASS + 1))
  else
    FAIL=$((FAIL + 1))
    printf 'FAIL: %s (missing %q)\n' "${label}" "${needle}"
  fi
}

assert_not_contains() {
  local haystack="$1" needle="$2" label="$3"
  if grep -qF -- "${needle}" <<<"${haystack}"; then
    FAIL=$((FAIL + 1))
    printf 'FAIL: %s (unexpected %q)\n' "${label}" "${needle}"
  else
    PASS=$((PASS + 1))
  fi
}

WORKDIR="$(mktemp -d)"
trap 'rm -rf "${WORKDIR}"' EXIT

# Names come from the naming standard (naming-multitenancy.spec.md): the Secret
# has no suffix and is mounted at /etc/hypershell/session-database.
assert_eq "hypershell-web-console-session-db" "${CONSOLE_SESSION_DB_SECRET}" "Secret name"
assert_eq "/etc/hypershell/session-database" "${CONSOLE_SESSION_DB_MOUNT}" "mount path"
assert_ok "database name is a plain identifier" console_session_db_identifier_ok "${CONSOLE_SESSION_DB_NAME}"
assert_ok "role name is a plain identifier" console_session_db_identifier_ok "${CONSOLE_SESSION_DB_ROLE}"
assert_fail "quoted identifier rejected" console_session_db_identifier_ok 'bad"name'
assert_fail "uppercase identifier rejected" console_session_db_identifier_ok 'Bad'
assert_fail "empty identifier rejected" console_session_db_identifier_ok ''

# Password: reuse an existing generated value, otherwise generate a new one.
existing_pw="0123456789abcdef0123456789abcdef0123456789abcdef"
assert_eq "${existing_pw}" "$(console_session_db_password "${existing_pw}")" "existing password is reused"
new_pw="$(console_session_db_password "")"
assert_ok "generated password is valid" console_session_db_password_ok "${new_pw}"
other_pw="$(console_session_db_password "")"
if [[ "${new_pw}" != "${other_pw}" ]]; then
  PASS=$((PASS + 1))
else
  FAIL=$((FAIL + 1))
  echo 'FAIL: generated passwords are not random'
fi
replaced_pw="$(console_session_db_password "it's not hex" 2>/dev/null)"
assert_ok "non-hex existing password is replaced by a valid one" console_session_db_password_ok "${replaced_pw}"
assert_fail "password with a quote is rejected" console_session_db_password_ok "abc'def0123456789abcdef0123456789"

# SQL: idempotent, owner-only, no privileges elsewhere, fails closed.
# Verifies: SEC-OIDC-14.03
sql="$(console_session_db_sql hypershell_console_sessions hypershell_console_sessions "${existing_pw}" hypershell)"
assert_contains "${sql}" '\set ON_ERROR_STOP on' "SQL stops on the first error"
assert_contains "${sql}" "WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'role') \\gexec" "role is created only when absent"
assert_contains "${sql}" 'NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS' "role has no elevated attributes"
assert_contains "${sql}" "PASSWORD :'password'" "role password is reset to the Secret value"
assert_contains "${sql}" "WHERE NOT EXISTS (SELECT 1 FROM pg_database WHERE datname = :'dbname') \\gexec" "database is created only when absent"
assert_contains "${sql}" 'ALTER DATABASE :"dbname" OWNER TO :"role";' "role owns its database"
assert_contains "${sql}" 'REVOKE ALL ON DATABASE :"dbname" FROM PUBLIC;' "PUBLIC cannot connect to the session database"
assert_contains "${sql}" 'REVOKE ALL ON DATABASE :"platform_db" FROM PUBLIC;' "PUBLIC cannot connect to the platform database"
assert_contains "${sql}" "WHERE d.datname = :'platform_db'" "privilege check covers the platform database"
# Gateway databases keep PUBLIC's default TEMPORARY right; the control plane
# revokes only CONNECT, so the role cannot use it. Checking them would abort
# every redeploy once a gateway exists.
assert_not_contains "${sql}" "gw\\_" "privilege check ignores gateway databases"
assert_contains "${sql}" 'RAISE EXCEPTION USING MESSAGE' "privilege check fails the run"
assert_contains "${sql}" "\\set platform_db 'hypershell'" "platform database is parameterized"
assert_not_contains "${sql}" 'GRANT ' "SQL grants nothing"
assert_not_contains "${sql}" 'SUPERUSER CREATEDB' "SQL never elevates the role"
assert_fail "platform database cannot be the session database" \
  console_session_db_sql hypershell hypershell_console_sessions "${existing_pw}" hypershell
assert_fail "invalid role identifier rejected" \
  console_session_db_sql hypershell_console_sessions 'x; DROP' "${existing_pw}" hypershell
assert_fail "invalid password rejected" \
  console_session_db_sql hypershell_console_sessions hypershell_console_sessions "short" hypershell

# Run the SQL on a real PostgreSQL server when docker or podman works. A gateway
# database that revokes only CONNECT from PUBLIC (as the control plane does) must
# pass; any privilege on the platform database must fail.
# Verifies: SEC-OIDC-14.03
live_cli=""
for candidate in docker podman; do
  if command -v "${candidate}" >/dev/null 2>&1 && "${candidate}" info >/dev/null 2>&1; then
    live_cli="${candidate}"
    break
  fi
done
if [[ -z "${live_cli}" || -n "${CONSOLE_SESSION_DB_SKIP_LIVE:-}" ]]; then
  echo "SKIP: live PostgreSQL checks (no working docker or podman)"
else
  live_cid="$("${live_cli}" run -d --rm -e POSTGRES_PASSWORD=test docker.io/library/postgres:15 2>/dev/null | tail -1)"
  live_psql() { "${live_cli}" exec -i "${live_cid}" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres "$@"; }
  live_ready=""
  for _ in $(seq 1 100); do
    # TCP probe: the image's init-time server listens only on the socket.
    if "${live_cli}" exec "${live_cid}" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1; then
      live_ready=1
      break
    fi
    sleep 0.3
  done
  if [[ -z "${live_ready}" ]]; then
    FAIL=$((FAIL + 1))
    echo 'FAIL: live PostgreSQL did not become ready'
  else
    live_psql >/dev/null <<'LIVE'
CREATE DATABASE hypershell;
CREATE DATABASE gw_2abcdefghijklmnopqrstuvwxyz;
REVOKE CONNECT ON DATABASE gw_2abcdefghijklmnopqrstuvwxyz FROM PUBLIC;
LIVE
    temp_public="$(live_psql -tA -c "SELECT has_database_privilege('public', 'gw_2abcdefghijklmnopqrstuvwxyz', 'TEMPORARY')")"
    assert_eq "t" "${temp_public}" "live: PUBLIC keeps TEMPORARY on the gateway database"
    assert_ok "live: provisioning passes with a gateway database present" \
      live_psql < <(console_session_db_sql hypershell_console_sessions hypershell_console_sessions "${existing_pw}" hypershell)
    assert_ok "live: provisioning is idempotent" \
      live_psql < <(console_session_db_sql hypershell_console_sessions hypershell_console_sessions "${existing_pw}" hypershell)
    connect_gw="$(live_psql -tA -c "SELECT has_database_privilege('hypershell_console_sessions', 'gw_2abcdefghijklmnopqrstuvwxyz', 'CONNECT')")"
    assert_eq "f" "${connect_gw}" "live: console session role cannot connect to the gateway database"
    # The SQL revokes direct grants on the platform database before the check,
    # so use a role membership to prove the check still fails closed.
    live_psql -c 'CREATE ROLE platform_reader; GRANT platform_reader TO hypershell_console_sessions;' >/dev/null
    assert_fail "live: an over-privileged role fails the run" \
      live_psql < <(console_session_db_sql hypershell_console_sessions hypershell_console_sessions "${existing_pw}" hypershell)
  fi
  "${live_cli}" rm -f "${live_cid}" >/dev/null 2>&1 || true
fi

# ensure_console_session_database against a fake kubectl.
CA_FILE="${WORKDIR}/ca.crt"
printf -- '-----BEGIN CERTIFICATE-----\nZmFrZQ==\n-----END CERTIFICATE-----\n' > "${CA_FILE}"
FAKE_CALLS="${WORKDIR}/calls"
FAKE_SQL="${WORKDIR}/sql"
FAKE_CREATE="${WORKDIR}/create"
FAKE_PASSWORD="${WORKDIR}/password"
FAKE_EXISTING=""
FAKE_GET_FAILS=""
FAKE_EXEC_FAILS=""

fake_kube() {
  printf '%s\n' "$*" >> "${FAKE_CALLS}"
  if [[ "$1" == "get" ]]; then
    if [[ -n "${FAKE_GET_FAILS}" ]]; then
      return 1
    fi
    printf '%s' "${FAKE_EXISTING}"
  elif [[ "$1" == "exec" ]]; then
    cat > "${FAKE_SQL}"
    if [[ -n "${FAKE_EXEC_FAILS}" ]]; then
      return 3
    fi
  elif [[ "$1" == "create" ]]; then
    printf '%s\n' "$@" > "${FAKE_CREATE}"
    if [[ " $* " == *" --from-file=password=/dev/stdin "* ]]; then
      cat > "${FAKE_PASSWORD}"
    fi
    printf 'kind: Secret\n'
  elif [[ "$1" == "apply" ]]; then
    cat > /dev/null
  fi
}

reset_fake() {
  : > "${FAKE_CALLS}"
  rm -f "${FAKE_SQL}" "${FAKE_CREATE}" "${FAKE_PASSWORD}"
}

run_ensure() {
  ensure_console_session_database fake_kube hypershell-system external-cloud-db postgres postgres \
    hypershell postgres.external-cloud-db.svc.cluster.local "${CA_FILE}" >/dev/null 2>&1
}

reset_fake
FAKE_EXISTING="${existing_pw}"
assert_ok "provisioning succeeds" run_ensure
calls="$(cat "${FAKE_CALLS}")"
create_args="$(cat "${FAKE_CREATE}")"
assert_contains "${calls}" "get secret hypershell-web-console-session-db -n hypershell-system --ignore-not-found" \
  "existing Secret is read without treating API errors as absence"
assert_contains "${calls}" "exec -i -n external-cloud-db deploy/postgres -- psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres" \
  "SQL runs through psql on the server pod"
assert_contains "$(cat "${FAKE_SQL}")" "\\set password '${existing_pw}'" "existing password is reused in SQL"
assert_not_contains "$(grep -v '^create ' "${FAKE_CALLS}")" "${existing_pw}" \
  "password reaches psql on stdin, not on the exec command line"
assert_contains "${create_args}" "hypershell-web-console-session-db" "Secret is created"
assert_contains "${create_args}" "--from-literal=host=postgres.external-cloud-db.svc.cluster.local" "Secret host"
assert_contains "${create_args}" "--from-literal=port=5432" "Secret port"
assert_contains "${create_args}" "--from-literal=dbname=hypershell_console_sessions" "Secret dbname"
assert_contains "${create_args}" "--from-literal=user=hypershell_console_sessions" "Secret user"
assert_eq "${existing_pw}" "$(cat "${FAKE_PASSWORD}")" "Secret keeps the existing password"
assert_contains "${create_args}" "--from-file=password=/dev/stdin" "Secret password is read from stdin"
assert_not_contains "$(cat "${FAKE_CALLS}")" "${existing_pw}" \
  "password never appears on a kubectl command line"
assert_contains "${create_args}" "--from-literal=sslmode=verify-full" "Secret pins verify-full"
assert_contains "${create_args}" "--from-file=sslrootcert=${CA_FILE}" "Secret carries the CA as sslrootcert"
assert_contains "${create_args}" "--dry-run=client" "Secret is applied, not created-or-skipped"

reset_fake
FAKE_EXISTING=""
assert_ok "first run generates a password" run_ensure
generated="$(cat "${FAKE_PASSWORD}")"
assert_ok "first-run password is a generated value" console_session_db_password_ok "${generated}"
assert_contains "$(cat "${FAKE_SQL}")" "\\set password '${generated}'" "role gets the same password as the Secret"

reset_fake
FAKE_GET_FAILS=1
assert_fail "an API error reading the Secret aborts" run_ensure
if [[ -e "${FAKE_CREATE}" ]]; then
  FAIL=$((FAIL + 1))
  echo 'FAIL: Secret was written after a read error'
else
  PASS=$((PASS + 1))
fi
FAKE_GET_FAILS=""

reset_fake
FAKE_EXEC_FAILS=1
assert_fail "a failed or over-privileged provisioning aborts" run_ensure
if [[ -e "${FAKE_CREATE}" ]]; then
  FAIL=$((FAIL + 1))
  echo 'FAIL: Secret was written after provisioning failed'
else
  PASS=$((PASS + 1))
fi
FAKE_EXEC_FAILS=""

reset_fake
assert_fail "missing CA aborts" ensure_console_session_database fake_kube hypershell-system external-cloud-db \
  postgres postgres hypershell postgres.external-cloud-db.svc.cluster.local "${WORKDIR}/missing.crt"

# Wiring: only the web console Deployment mounts the Secret, read-only at the
# standard path, and both dev drivers create it before the web console starts.
# Verifies: SEC-OIDC-14.03
mounting="$(grep -rl --include='*.yaml' 'secretName: hypershell-web-console-session-db' "${REPO_ROOT}/deploy" | sed "s|${REPO_ROOT}/||" | sort | tr '\n' ' ')"
assert_eq "deploy/base/applications/web-console.yaml " "${mounting}" "only the web console manifest mounts the session database Secret"
web_console="${REPO_ROOT}/deploy/base/applications/web-console.yaml"
if grep -A3 -- '- name: session-database' "${web_console}" | grep -q 'mountPath: /etc/hypershell/session-database' \
  && grep -A3 -- '- name: session-database' "${web_console}" | grep -q 'readOnly: true'; then
  PASS=$((PASS + 1))
else
  FAIL=$((FAIL + 1))
  echo 'FAIL: web console does not mount the session database read-only at /etc/hypershell/session-database'
fi
if grep -A4 -- '- name: session-database' "${web_console}" | grep -q 'optional:'; then
  FAIL=$((FAIL + 1))
  echo 'FAIL: the session database Secret volume must not be optional'
else
  PASS=$((PASS + 1))
fi

up_sh="${REPO_ROOT}/scripts/kind/up.sh"
ensure_line="$(grep -n 'ensure_console_session_database kube' "${up_sh}" | head -1 | cut -d: -f1)"
apply_line="$(grep -n 'kustomize build --load-restrictor=LoadRestrictionsNone "${_kustomize_dir}"' "${up_sh}" | head -1 | cut -d: -f1)"
if [[ -n "${ensure_line}" && -n "${apply_line}" ]] && ((ensure_line < apply_line)); then
  PASS=$((PASS + 1))
else
  FAIL=$((FAIL + 1))
  echo 'FAIL: kind-up does not create the session database Secret before applying the overlay'
fi
if grep -q 'pin_web_console_session_db_hosts' "${up_sh}" \
  && grep -q 'pin_web_console_session_db_hosts' "${REPO_ROOT}/scripts/kind/swap-component.sh"; then
  PASS=$((PASS + 1))
else
  FAIL=$((FAIL + 1))
  echo 'FAIL: web console does not get the stand-in PostgreSQL hostAliases pin in kind-up and swap restores'
fi

openshift_sh="${REPO_ROOT}/scripts/cluster/drivers/openshift.sh"
apply_overlay_fn="$(awk '/^apply_overlay\(\)/,/^}/' "${openshift_sh}")"
ensure_pos="$(grep -n 'ensure_web_console_session_db_secret' <<<"${apply_overlay_fn}" | head -1 | cut -d: -f1)"
fallback_pos="$(grep -n 'apply_postgres_fallback' <<<"${apply_overlay_fn}" | head -1 | cut -d: -f1)"
render_pos="$(grep -n 'render_openshift_manifests' <<<"${apply_overlay_fn}" | tail -1 | cut -d: -f1)"
if [[ -n "${ensure_pos}" && -n "${fallback_pos}" && -n "${render_pos}" ]] \
  && ((fallback_pos < ensure_pos)) && ((ensure_pos < render_pos)); then
  PASS=$((PASS + 1))
else
  FAIL=$((FAIL + 1))
  echo 'FAIL: openshift-up does not create the session database Secret after PostgreSQL and before the web console'
fi
if awk '/^delete_hypershell_resources\(\)/,/^}/' "${openshift_sh}" | grep -q 'hypershell-web-console-session-db'; then
  PASS=$((PASS + 1))
else
  FAIL=$((FAIL + 1))
  echo 'FAIL: openshift-down does not remove the session database Secret'
fi

echo "Console session database tests: ${PASS} passed, ${FAIL} failed"
if ((FAIL > 0)); then
  exit 1
fi
