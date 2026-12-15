#!/usr/bin/env bash
# Unit tests for deploy/base/keycloak/render-realm-config.py.
# Reproduces the OpenShift "Invalid parameter: redirect_uri" failure: a Keycloak
# pod recycle re-imports the realm, so console redirect URIs must be in the
# rendered JSON (not only patched via the admin API after boot).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RENDER="${SCRIPT_DIR}/render-realm-config.py"
REALM_YAML="${SCRIPT_DIR}/keycloak.yaml"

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

extract_realm() {
  python3 - "$REALM_YAML" <<'PY'
import sys
from pathlib import Path
text = Path(sys.argv[1]).read_text()
marker = "hypershell-realm.json: |"
idx = text.index(marker) + len(marker)
body = []
for line in text[idx:].splitlines():
    if line.startswith("    "):
        body.append(line[4:])
        continue
    if line.strip() == "":
        body.append("")
        continue
    break
print("\n".join(body).strip())
PY
}

WORKDIR="$(mktemp -d)"
trap 'rm -rf "${WORKDIR}"' EXIT
extract_realm >"${WORKDIR}/hypershell-realm.json"
python3 -c 'import json,sys; json.load(open(sys.argv[1]))' "${WORKDIR}/hypershell-realm.json"

# --- Kind / no console host: localhost redirect URIs stay, GitHub IdP off ---
env -i PATH="${PATH}" HOME="${HOME}" python3 "${RENDER}" \
  "${WORKDIR}/hypershell-realm.json" "${WORKDIR}/kind.json"
kind_redirects="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); client=next(c for c in realm["clients"] if c["clientId"]=="hypershell-frontend"); print(json.dumps(client["redirectUris"]))' "${WORKDIR}/kind.json")"
assert_eq '["https://console.hypershell.localhost/*", "https://console.hypershell.localhost:*"]' \
  "${kind_redirects}" "Kind keeps localhost frontend redirect URIs"
kind_idp="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); print(json.dumps(next(i for i in realm["identityProviders"] if i["alias"]=="github")["enabled"]))' "${WORKDIR}/kind.json")"
assert_eq 'false' "${kind_idp}" "Kind leaves GitHub IdP disabled as JSON boolean"
kind_github_roles="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); print(",".join(sorted(m["config"]["role"] for m in realm["identityProviderMappers"])))' "${WORKDIR}/kind.json")"
assert_eq 'gateway:creator,github-identity,platform:admin' \
  "${kind_github_roles}" "Kind omits GitHub Keycloak admin-console impersonation mappers"
kind_viewer_role="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); print(any(r["name"]=="dashboard:viewer" and not r.get("composite") for r in realm["roles"]["realm"]))' "${WORKDIR}/kind.json")"
assert_eq 'True' "${kind_viewer_role}" "Realm defines the dashboard:viewer role (SEC-RBAC-37)"
kind_e2e="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); print(any(c.get("clientId")=="hypershell-e2e" for c in realm["clients"]))' "${WORKDIR}/kind.json")"
assert_eq 'False' "${kind_e2e}" "Kind omits hypershell-e2e from the imported realm"
kind_e2e_user="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); print(any(u.get("serviceAccountClientId")=="hypershell-e2e" or u.get("username")=="service-account-hypershell-e2e" for u in realm["users"]))' "${WORKDIR}/kind.json")"
assert_eq 'False' "${kind_e2e_user}" "Kind omits service-account-hypershell-e2e from the imported realm"
kind_humans="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); print(sorted(u.get("username") for u in realm["users"] if u.get("username") in {"admin","developer","platform-admin"}))' "${WORKDIR}/kind.json")"
assert_eq '[]' "${kind_humans}" "Kind import strips human test-tier principals"
kind_frontend_scopes="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); client=next(c for c in realm["clients"] if c["clientId"]=="hypershell-frontend"); print(",".join(client["defaultClientScopes"]))' "${WORKDIR}/kind.json")"
assert_eq 'openid,email,profile,broker-roles' \
  "${kind_frontend_scopes}" "Kind frontend omits the roles scope so gateway roles and audiences stay out of the console token"

# --- GitHub IdP enables from client_id alone (no PR_ENV_GITHUB_IDP_ENABLED) ---
env -i PATH="${PATH}" HOME="${HOME}" \
  PR_ENV_GITHUB_CLIENT_ID='Iv1.from-eso' \
  python3 "${RENDER}" "${WORKDIR}/hypershell-realm.json" "${WORKDIR}/eso.json"
eso_idp="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); idp=next(i for i in realm["identityProviders"] if i["alias"]=="github"); print(json.dumps({"enabled": idp["enabled"], "clientId": idp["config"]["clientId"]}))' "${WORKDIR}/eso.json")"
assert_eq '{"enabled": true, "clientId": "Iv1.from-eso"}' "${eso_idp}" "GitHub IdP enables when ESO client_id is set"

# --- OpenShift console host: exact callback URIs, no localhost wildcards ---
env -i PATH="${PATH}" HOME="${HOME}" \
  HYPERSHELL_CONSOLE_HOST='web-console-hypershell-ci-pr-267.apps.rosa.example.com' \
  PR_ENV_GITHUB_IDP_ENABLED=true \
  PR_ENV_GITHUB_CLIENT_ID='Iv1.example' \
  PR_ENV_GITHUB_CLIENT_SECRET='s3cr3t' \
  PR_ENV_GITHUB_ORG='openshift-online' \
  HYPERSHELL_E2E_CLIENT_ENABLED=true \
  HYPERSHELL_E2E_CLIENT_SECRET='e2e-secret' \
  python3 "${RENDER}" "${WORKDIR}/hypershell-realm.json" "${WORKDIR}/pr.json"

pr_redirects="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); client=next(c for c in realm["clients"] if c["clientId"]=="hypershell-frontend"); print(json.dumps(client["redirectUris"]))' "${WORKDIR}/pr.json")"
assert_eq '["https://web-console-hypershell-ci-pr-267.apps.rosa.example.com/auth/callback", "https://web-console-hypershell-ci-pr-267.apps.rosa.example.com"]' \
  "${pr_redirects}" "PR env frontend redirect URIs match the console Route"
if printf '%s' "${pr_redirects}" | grep -q localhost; then
  FAIL=$((FAIL + 1))
  echo 'FAIL: PR env frontend redirect URIs still include localhost (Keycloak would reject the BFF redirect_uri)'
else
  PASS=$((PASS + 1))
fi
pr_idp="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); idp=next(i for i in realm["identityProviders"] if i["alias"]=="github"); print(json.dumps({"enabled": idp["enabled"], "clientId": idp["config"]["clientId"]}))' "${WORKDIR}/pr.json")"
assert_eq '{"enabled": true, "clientId": "Iv1.example"}' "${pr_idp}" "PR env GitHub IdP enabled with OAuth client id"
pr_broker="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); idp=next(i for i in realm["identityProviders"] if i["alias"]=="github"); print(json.dumps({"storeToken": idp.get("storeToken"), "addReadTokenRoleOnCreate": idp.get("addReadTokenRoleOnCreate"), "githubJsonFormat": idp["config"].get("githubJsonFormat")}))' "${WORKDIR}/pr.json")"
assert_eq '{"storeToken": true, "addReadTokenRoleOnCreate": true, "githubJsonFormat": "true"}' \
  "${pr_broker}" "GitHub IdP stores a JSON GitHub token and grants broker read-token on first login"
pr_frontend_scopes="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); client=next(c for c in realm["clients"] if c["clientId"]=="hypershell-frontend"); print(",".join(client["defaultClientScopes"]))' "${WORKDIR}/pr.json")"
assert_eq 'openid,email,profile,broker-roles' \
  "${pr_frontend_scopes}" "Frontend access tokens carry broker roles only, so broker.read-token can be presented without gateway roles"
pr_broker_scope="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); scope=next(s for s in realm["clientScopes"] if s["name"]=="broker-roles"); print(json.dumps(sorted((m["protocolMapper"], m["config"].get("usermodel.clientRoleMapping.clientId")) for m in scope["protocolMappers"])))' "${WORKDIR}/pr.json")"
assert_eq '[["oidc-usermodel-client-role-mapper", "broker"]]' \
  "${pr_broker_scope}" "broker-roles emits only broker client roles and no audience-resolve mapper"
# Keycloak stores client scope descriptions in a VARCHAR(255) column; a longer
# value fails the realm import and Keycloak never starts.
long_scope_descriptions="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); print(",".join(s["name"] for s in realm["clientScopes"] if len(s.get("description",""))>255))' "${WORKDIR}/pr.json")"
assert_eq '' "${long_scope_descriptions}" "Client scope descriptions fit Keycloak's 255-character column"
pr_mappers="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); print(",".join(sorted({m["identityProviderMapper"] for m in realm["identityProviderMappers"]})))' "${WORKDIR}/pr.json")"
assert_eq 'oidc-hardcoded-role-idp-mapper' \
  "${pr_mappers}" "GitHub IdP hardcoded-role mapper uses the Keycloak 26 provider id"
pr_github_roles="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); print(",".join(sorted(m["config"]["role"] for m in realm["identityProviderMappers"])))' "${WORKDIR}/pr.json")"
assert_eq 'gateway:creator,github-identity,platform:admin,realm-management.impersonation,realm-management.query-users,realm-management.view-users' \
  "${pr_github_roles}" "GitHub IdP maps HyperShell API roles plus Keycloak admin-console impersonation"
pr_e2e="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); print(json.dumps(next(c for c in realm["clients"] if c["clientId"]=="hypershell-e2e")["enabled"]))' "${WORKDIR}/pr.json")"
assert_eq 'true' "${pr_e2e}" "PR env imports hypershell-e2e enabled"
pr_e2e_user="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); print(json.dumps(next(u["enabled"] for u in realm["users"] if u.get("serviceAccountClientId")=="hypershell-e2e")))' "${WORKDIR}/pr.json")"
assert_eq 'true' "${pr_e2e_user}" "PR env enables service-account-hypershell-e2e"
pr_e2e_mapping="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); print("impersonation" in (realm.get("clientScopeMappings") or {}).get("hypershell-e2e", [{}])[0].get("roles", []))' "${WORKDIR}/pr.json")"
assert_eq 'True' "${pr_e2e_mapping}" "PR env keeps hypershell-e2e impersonation clientScopeMappings"
pr_e2e_pref="$(python3 -c '
import json, sys
realm = json.load(open(sys.argv[1]))
client = next(c for c in realm["clients"] if c["clientId"] == "hypershell-e2e")
hardcoded = [
    m for m in (client.get("protocolMappers") or [])
    if m.get("protocolMapper") == "oidc-hardcoded-claim-mapper"
    and (m.get("config") or {}).get("claim.name") == "preferred_username"
]
print("hardcoded" if hardcoded else "profile")
' "${WORKDIR}/pr.json")"
assert_eq 'profile' "${pr_e2e_pref}" "hypershell-e2e must not hardcode preferred_username=admin"

pr_humans="$(python3 -c 'import json,sys; realm=json.load(open(sys.argv[1])); print(sorted(u.get("username") for u in realm["users"] if u.get("username") in {"admin","developer","platform-admin"}))' "${WORKDIR}/pr.json")"
assert_eq '[]' "${pr_humans}" "PR env import strips human test-tier principals"

# PLAT-PSA-18.02: the realm defines Keycloak's built-in client scopes of a
# deployed (upgrade-migrated) realm, so the Kind tests run against the same
# scope set. They stay out of the realm default lists and out of every client.
builtin_scopes="$(python3 -c '
import json, sys
realm = json.load(open(sys.argv[1]))
names = {s["name"] for s in realm["clientScopes"]}
print(",".join(n for n in ("service_account", "basic", "organization") if n in names))
' "${WORKDIR}/kind.json")"
assert_eq 'service_account,basic,organization' "${builtin_scopes}" \
  "Realm defines the built-in service_account, basic, and organization client scopes (PLAT-PSA-18.02)"
builtin_mappers="$(python3 -c '
import json, sys
realm = json.load(open(sys.argv[1]))
scopes = {s["name"]: s for s in realm["clientScopes"]}
out = []
for name in ("service_account", "basic", "organization"):
    mappers = sorted((m["protocolMapper"], m["config"].get("claim.name", "")) for m in scopes[name]["protocolMappers"])
    out.append(name + "=" + ";".join(p + ":" + c for p, c in mappers))
print(" ".join(out))
' "${WORKDIR}/kind.json")"
assert_eq 'service_account=oidc-usersessionmodel-note-mapper:clientAddress;oidc-usersessionmodel-note-mapper:clientHost;oidc-usersessionmodel-note-mapper:client_id basic=oidc-sub-mapper:;oidc-usersessionmodel-note-mapper:auth_time organization=oidc-organization-membership-mapper:organization' \
  "${builtin_mappers}" "Built-in client scopes carry Keycloak's own protocol mappers"
builtin_linked="$(python3 -c '
import json, sys
realm = json.load(open(sys.argv[1]))
builtin = {"service_account", "basic", "organization"}
linked = []
for key in ("defaultDefaultClientScopes", "defaultOptionalClientScopes"):
    linked += ["realm." + key + ":" + n for n in realm.get(key) or [] if n in builtin]
for client in realm["clients"]:
    for key in ("defaultClientScopes", "optionalClientScopes"):
        linked += [client["clientId"] + "." + key + ":" + n for n in client.get(key) or [] if n in builtin]
print(",".join(linked))
' "${WORKDIR}/kind.json")"
assert_eq '' "${builtin_linked}" \
  "Built-in client scopes are not realm defaults and no realm client lists them (PLAT-PSA-18.02)"

if grep -q 'value: "token-exchange,admin-fine-grained-authz:v1"' "${REALM_YAML}"; then
  PASS=$((PASS + 1))
else
  FAIL=$((FAIL + 1))
  echo 'FAIL: Keycloak Deployment must enable token-exchange and admin-fine-grained-authz:v1'
fi

printf 'render-realm-config tests: %d passed, %d failed\n' "$PASS" "$FAIL"
[[ "${FAIL}" -eq 0 ]]
