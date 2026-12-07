#!/usr/bin/env bash
# Console session database for the web console BFF (oidc-integration.spec.md,
# "Session Store", SEC-OIDC-13 and SEC-OIDC-14). Shared by `make kind-up`
# (scripts/kind/up.sh) and `make openshift-up` (scripts/cluster/drivers/openshift.sh).
# Source this file; do not execute it.
#
# With OIDC enabled the BFF keeps sessions in a dedicated PostgreSQL database and
# refuses to start without the hypershell-web-console-session-db Secret mounted
# at /etc/hypershell/session-database. The BFF creates its own schema; the
# deployment creates the database, the login role, and the Secret. Only the web
# console Deployment mounts the Secret.
#
# The role owns only its database and has no privileges on the API server's
# database or on any gateway database (gw_<id>): it is NOSUPERUSER, NOCREATEDB,
# NOCREATEROLE, NOREPLICATION and NOBYPASSRLS, CONNECT on its database is revoked
# from PUBLIC, and CONNECT/TEMPORARY on the API server's database is revoked from
# PUBLIC (the API server connects as that database's owner). Gateway databases
# already revoke CONNECT from PUBLIC when the control plane creates them. The
# provisioning SQL ends with a check that fails the run if the role holds any
# such privilege.

CONSOLE_SESSION_DB_SECRET="hypershell-web-console-session-db"
CONSOLE_SESSION_DB_NAME="hypershell_console_sessions"
CONSOLE_SESSION_DB_ROLE="hypershell_console_sessions"
CONSOLE_SESSION_DB_MOUNT="/etc/hypershell/session-database"

# console_session_db_identifier_ok NAME: true for an unquoted-safe PostgreSQL
# identifier (lowercase, at most 63 bytes).
console_session_db_identifier_ok() {
  [[ "${1:-}" =~ ^[a-z_][a-z0-9_]{0,62}$ ]]
}

# console_session_db_password_ok VALUE: true for a password this script could
# have generated. Only hex is accepted so the value can be embedded in the psql
# script without quoting rules.
console_session_db_password_ok() {
  [[ "${1:-}" =~ ^[0-9a-f]{32,128}$ ]]
}

# console_session_db_password EXISTING: print EXISTING when it is a reusable
# password (the value already in the Secret), else a new random one. Re-runs
# therefore keep the password, and the role is always reset to what the Secret
# holds.
console_session_db_password() {
  local existing="${1:-}"
  if console_session_db_password_ok "${existing}"; then
    printf '%s' "${existing}"
    return 0
  fi
  if [[ -n "${existing}" ]]; then
    warn "Existing ${CONSOLE_SESSION_DB_SECRET} password is not a generated hex value; generating a new one" >&2
  fi
  openssl rand -hex 24
}

# console_session_db_sql DBNAME ROLE PASSWORD PLATFORM_DB: print an idempotent
# psql script that creates or updates the login role and database, revokes
# PUBLIC access, and fails (ON_ERROR_STOP) if the role is over-privileged. Run it
# as a superuser connected to the maintenance database. The password travels on
# stdin to psql and to kubectl, never on a command line.
console_session_db_sql() {
  local dbname="$1" role="$2" password="$3" platform_db="$4"
  local name
  for name in "${dbname}" "${role}" "${platform_db}"; do
    if ! console_session_db_identifier_ok "${name}"; then
      error "console session database: invalid identifier '${name}'"
      return 1
    fi
  done
  if [[ "${dbname}" == "${platform_db}" ]]; then
    error "console session database must not be the platform database '${platform_db}'"
    return 1
  fi
  if ! console_session_db_password_ok "${password}"; then
    error "console session database: password must be 32-128 lowercase hex characters"
    return 1
  fi
  cat <<SQL
\\set ON_ERROR_STOP on
\\set dbname '${dbname}'
\\set role '${role}'
\\set password '${password}'
\\set platform_db '${platform_db}'
SELECT format('CREATE ROLE %I LOGIN', :'role')
 WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'role') \\gexec
ALTER ROLE :"role" WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'password';
SELECT format('CREATE DATABASE %I OWNER %I', :'dbname', :'role')
 WHERE NOT EXISTS (SELECT 1 FROM pg_database WHERE datname = :'dbname') \\gexec
ALTER DATABASE :"dbname" OWNER TO :"role";
REVOKE ALL ON DATABASE :"dbname" FROM PUBLIC;
REVOKE ALL ON DATABASE :"platform_db" FROM PUBLIC;
REVOKE ALL ON DATABASE :"platform_db" FROM :"role";
-- Trial only (PR 1260): gateway databases keep PUBLIC CONNECT from CREATE
-- DATABASE; each is owned by its gateway role, so PUBLIC needs no access.
SELECT format('REVOKE ALL ON DATABASE %I FROM PUBLIC', datname)
  FROM pg_database WHERE datname LIKE 'gw\\_%' \\gexec
SELECT format('DO \$check\$ BEGIN RAISE EXCEPTION USING MESSAGE = %L; END \$check\$',
              format('console session role %s is over-privileged: %s', :'role', string_agg(problem, '; ')))
  FROM (
    SELECT 'role attributes' AS problem
      FROM pg_roles
     WHERE rolname = :'role'
       AND (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)
    UNION ALL
    SELECT 'member of ' || r.rolname
      FROM pg_auth_members m
      JOIN pg_roles r ON r.oid = m.roleid
      JOIN pg_roles u ON u.oid = m.member
     WHERE u.rolname = :'role'
    UNION ALL
    SELECT 'privileges on database ' || d.datname
      FROM pg_database d
     WHERE (d.datname = :'platform_db' OR d.datname LIKE 'gw\\_%')
       AND (has_database_privilege(:'role', d.oid, 'CONNECT')
         OR has_database_privilege(:'role', d.oid, 'CREATE')
         OR has_database_privilege(:'role', d.oid, 'TEMPORARY'))
  ) problems
HAVING count(*) > 0 \\gexec
SQL
}

# ensure_console_session_database KUBE_FN NAMESPACE PG_NAMESPACE PG_DEPLOYMENT
#   PG_SUPERUSER PLATFORM_DB HOST CA_FILE
#
# Idempotently provision the console session database and role on the
# PostgreSQL server run by deploy/PG_DEPLOYMENT in PG_NAMESPACE (via psql over
# the pod's local socket as PG_SUPERUSER), then create or update the
# hypershell-web-console-session-db Secret in NAMESPACE with HOST, port 5432,
# sslmode=verify-full and CA_FILE as sslrootcert. KUBE_FN is the kubectl-like
# function to call (kube for Kind, oc_cli for OpenShift). The password already
# in the Secret is reused.
ensure_console_session_database() {
  local kube_fn="$1" ns="$2" pg_ns="$3" pg_deploy="$4" pg_user="$5"
  local platform_db="$6" host="$7" ca_file="$8"
  local existing password sql

  if [[ ! -s "${ca_file}" ]]; then
    error "console session database: CA file '${ca_file}' is missing or empty"
    return 1
  fi
  # --ignore-not-found: an absent Secret prints nothing and exits 0, so a real
  # API error is not mistaken for "no password yet" (which would rotate it).
  if ! existing="$("${kube_fn}" get secret "${CONSOLE_SESSION_DB_SECRET}" -n "${ns}" \
    --ignore-not-found -o go-template='{{with index .data "password"}}{{. | base64decode}}{{end}}')"; then
    error "Could not read Secret ${CONSOLE_SESSION_DB_SECRET} in ${ns}"
    return 1
  fi
  if ! password="$(console_session_db_password "${existing}")" || [[ -z "${password}" ]]; then
    error "Could not generate the console session database password"
    return 1
  fi
  if ! sql="$(console_session_db_sql "${CONSOLE_SESSION_DB_NAME}" "${CONSOLE_SESSION_DB_ROLE}" \
    "${password}" "${platform_db}")"; then
    return 1
  fi

  info "Provisioning console session database ${CONSOLE_SESSION_DB_NAME} (role ${CONSOLE_SESSION_DB_ROLE}) on ${host}..."
  if ! printf '%s\n' "${sql}" | "${kube_fn}" exec -i -n "${pg_ns}" "deploy/${pg_deploy}" -- \
    psql -X -q -v ON_ERROR_STOP=1 -U "${pg_user}" -d postgres >/dev/null; then
    error "Failed to provision console session database ${CONSOLE_SESSION_DB_NAME} on ${pg_ns}/${pg_deploy}"
    return 1
  fi

  info "Creating Secret ${CONSOLE_SESSION_DB_SECRET} in ${ns}..."
  # The password reaches kubectl on stdin: a --from-literal value would be
  # visible in the process list, and a temporary file could outlive an
  # interrupted run.
  if ! printf '%s' "${password}" | "${kube_fn}" create secret generic "${CONSOLE_SESSION_DB_SECRET}" \
    -n "${ns}" \
    --from-literal=host="${host}" \
    --from-literal=port="5432" \
    --from-literal=dbname="${CONSOLE_SESSION_DB_NAME}" \
    --from-literal=user="${CONSOLE_SESSION_DB_ROLE}" \
    --from-file=password=/dev/stdin \
    --from-literal=sslmode="verify-full" \
    --from-file=sslrootcert="${ca_file}" \
    --dry-run=client -o yaml | "${kube_fn}" apply -f - >/dev/null; then
    error "Failed to create Secret ${CONSOLE_SESSION_DB_SECRET} in ${ns}"
    return 1
  fi
  success "Console session database ready; Secret ${CONSOLE_SESSION_DB_SECRET} staged (sslmode=verify-full)"
}
