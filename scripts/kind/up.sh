#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
source "${SCRIPT_DIR}/lib.sh"

header "HyperShell Local Development Environment"
echo ""

# --- Early sudo acquisition ---
# Several steps need elevated privileges (cloud-provider-kind, DNS resolver,
# port forwarding). Prompt once now so the rest of the script runs unattended.
if [[ "${KIND_NO_SUDO:-}" == "true" ]]; then
  warn "KIND_NO_SUDO=true - will use kubectl port-forward if cloud-provider-kind needs sudo"
  HAVE_SUDO=false
else
  info "This script may use sudo for cloud-provider-kind, DNS resolver, and port forwarding."
  info "Set KIND_NO_SUDO=true to skip sudo (services will use kubectl port-forward instead)."
  if sudo -v 2>/dev/null; then
    HAVE_SUDO=true
    success "sudo credentials cached"
    # Keep the sudo timestamp fresh for the whole run. make kind-up spends
    # several minutes building images and waiting on rollouts before it reaches
    # the pfctl port-forward and DNS resolver steps; without this the default
    # 5-minute sudo timeout expires first, those sudo calls fail silently (they
    # are guarded with `|| warn`), and port forwarding is left unconfigured.
    # The loop refreshes every 50s and exits on its own once this script ($$)
    # is gone, so it needs no EXIT trap (seed.sh binds its own EXIT trap in its
    # own process, which no longer interferes with this loop).
    ( while kill -0 "$$" 2>/dev/null; do sudo -n -v 2>/dev/null || exit; sleep 50; done ) &
  else
    warn "sudo unavailable - will use kubectl port-forward as fallback"
    HAVE_SUDO=false
  fi
fi
echo ""

# --- Build cloud-provider-kind from fork ---
# The fork (squizzi/cloud-provider-kind branch hypershell) adds BackendTLSPolicy
# support (TLS re-encryption) and HTTP/2 protocol options for GRPCRoute backends.
# Build once into ./bin/ and prepend to PATH so up.sh always finds it.
info "Ensuring cloud-provider-kind is built from fork..."
make -C "${REPO_ROOT}" kind-prereqs
export PATH="${REPO_ROOT}/bin:${PATH}"

# --- Cluster creation (idempotent) ---
header "Cluster"
if cluster_exists; then
  warn "Cluster '${KIND_CLUSTER_NAME}' already exists, reusing"
else
  info "Creating Kind cluster '${KIND_CLUSTER_NAME}'..."
  rendered=$(mktemp /tmp/kind-config-XXXXXX)
  sed "s|__KIND_HOST_MOUNT_PATH__|${KIND_HOST_MOUNT_PATH:-$(git rev-parse --show-toplevel 2>/dev/null || pwd)}|g" \
    "${KIND_CONFIG}" > "${rendered}"
  kind create cluster --name "${KIND_CLUSTER_NAME}" --config "${rendered}"
  rm -f "${rendered}"
  success "Cluster created"
fi

# --- Set kubectl context and wait for API server ---
kube cluster-info >/dev/null 2>&1 || \
  kubectl config use-context "$(kctx)"

info "Waiting for Kubernetes API server..."
for i in $(seq 1 15); do
  if kube get nodes >/dev/null 2>&1; then break; fi
  info "API server not ready, retrying (${i}/15)..."
  sleep 2
done
echo ""

# --- Start Keycloak early ---
# Keycloak is the slowest workload to become ready (two image pulls plus a
# start-dev boot) and depends on nothing below, so apply it now and let it come
# up while cloud-provider-kind, the infrastructure and the stand-in PostgreSQL
# are set up. deploy/kind/keycloak is the same kustomization the full overlay
# includes, so the "Deploying Components" apply renders an identical Deployment
# and does not roll it again. Readiness is waited on further down.
header "Keycloak"
info "Applying Keycloak early so it boots during infrastructure setup..."
kustomize build --load-restrictor=LoadRestrictionsNone deploy/kind/keycloak | kube apply -f -
echo ""

# --- Verify and start cloud-provider-kind ---
header "cloud-provider-kind"
CPK_RUNNING=false

# Returns 0 if a running cloud-provider-kind can still enumerate the kind
# cluster, 1 if it is stuck. A stale runtime connection makes the daemon spin
# on "failed to list clusters" so it never assigns LoadBalancer/Gateway
# addresses - reusing such an instance silently breaks networking.
cpk_healthy() {
  # The daemon lists clusters via the same container engine we use here; if the
  # CLI cannot, neither can the daemon.
  ${CONTAINER_ENGINE} ps -a --filter label=io.x-k8s.kind.cluster >/dev/null 2>&1 || return 1
  # A recent, unrecovered list failure at the tail of the log is the signature.
  if [[ -f "${CPK_LOG}" ]] && tail -n 5 "${CPK_LOG}" 2>/dev/null | grep -q "failed to list clusters"; then
    return 1
  fi
  return 0
}

start_cpk() {
  # Remove orphaned proxy containers before launching. A fresh daemon binds its
  # xDS server to a new port; proxies left over from a prior daemon keep
  # pointing at the dead xDS port and serve stale config (e.g. old Service
  # ClusterIPs), which surfaces as 503s through the Gateway. Deleting them forces
  # a clean rebuild against the current cluster.
  local stale
  stale=$(${CONTAINER_ENGINE} ps -aq --filter "name=kindccm" 2>/dev/null || true)
  if [[ -n "${stale}" ]]; then
    info "Removing stale cloud-provider-kind proxy containers..."
    # shellcheck disable=SC2086
    ${CONTAINER_ENGINE} rm -f ${stale} >/dev/null 2>&1 || true
  fi

  info "Starting cloud-provider-kind..."
  if nohup cloud-provider-kind --enable-lb-port-mapping >"${CPK_LOG}" 2>&1 &
     sleep 2 && pgrep -f "cloud-provider-kind" >/dev/null 2>&1; then
    CPK_RUNNING=true
    record_cpk_sha "$(cpk_expected_sha)"
    success "cloud-provider-kind started (without sudo)"
  elif [[ "${HAVE_SUDO}" == "true" ]]; then
    info "Retrying with sudo..."
    sudo -E nohup cloud-provider-kind --enable-lb-port-mapping >"${CPK_LOG}" 2>&1 &
    sleep 2
    if pgrep -f "cloud-provider-kind" >/dev/null 2>&1; then
      CPK_RUNNING=true
      record_cpk_sha "$(cpk_expected_sha)"
      success "cloud-provider-kind started (with sudo)"
    else
      error "cloud-provider-kind failed to start - check ${CPK_LOG}"
      exit 1
    fi
  else
    warn "cloud-provider-kind requires sudo on this system - will use kubectl port-forward instead"
  fi
}

if ! command -v cloud-provider-kind >/dev/null 2>&1; then
  if [[ "${HAVE_SUDO}" == "true" ]]; then
    error "cloud-provider-kind not found in PATH"
    info "Install via: make kind-prereqs"
    exit 1
  else
    warn "cloud-provider-kind not found - will use kubectl port-forward instead"
  fi
elif pgrep -f "cloud-provider-kind" >/dev/null 2>&1; then
  # A cloud-provider-kind is already running. Restarting it republishes the
  # gateway LoadBalancer on NEW random host ports (docker `--publish 443/tcp`
  # with no fixed host port), which invalidates the pfctl rules, cluster
  # CoreDNS, and in-cluster DNAT pinned to the old ports and breaks access on
  # https://localhost:443. So restart only when we must: the pinned build has
  # changed (the running commit differs from the SHA `make kind-prereqs` just
  # built), the daemon is wedged (cannot list clusters), or the user forces it
  # with KIND_RESTART_CPK=true. Otherwise reuse the instance and keep its ports
  # stable. A missing/unknown running-marker counts as a mismatch, biasing
  # toward a restart so the pinned build is guaranteed.
  EXPECTED_SHA="$(cpk_expected_sha)"
  RUNNING_SHA="$(cpk_running_sha)"
  needs_restart=true
  if [[ "${KIND_RESTART_CPK:-}" == "true" ]]; then
    info "KIND_RESTART_CPK=true - restarting cloud-provider-kind..."
  elif [[ "${RUNNING_SHA}" != "${EXPECTED_SHA}" ]]; then
    info "cloud-provider-kind is ${RUNNING_SHA:-unknown}, pinned build is ${EXPECTED_SHA:-unknown} - restarting to pick it up..."
  elif ! cpk_healthy; then
    warn "cloud-provider-kind already running but unhealthy (cannot list clusters) - restarting"
    info "  See ${CPK_LOG} for the underlying error"
  else
    needs_restart=false
  fi
  if [[ "${needs_restart}" == "true" ]]; then
    pkill -f "cloud-provider-kind" 2>/dev/null || true
    [[ "${HAVE_SUDO}" == "true" ]] && sudo pkill -f "cloud-provider-kind" 2>/dev/null || true
    sleep 2
    start_cpk
  else
    info "Reusing cloud-provider-kind (rev ${RUNNING_SHA:-unknown}) - up to date, keeps LB ports stable"
    info "Set KIND_RESTART_CPK=true to force a restart."
    CPK_RUNNING=true
  fi
else
  start_cpk
fi
echo ""

# --- Install infrastructure prerequisites via kustomize ---
header "Infrastructure"
# Kubernetes 1.33+ may pre-install Gateway API CRDs whose storedVersions
# contain API versions the experimental bundle no longer serves (e.g. v1 for
# TCPRoute/UDPRoute).  Delete them first so the apply can re-create them
# with the correct spec.versions.
for crd in tcproutes.gateway.networking.k8s.io udproutes.gateway.networking.k8s.io; do
  # If deletion is delayed or blocked, force storedVersions to match an
  # existing served version so server-side apply does not fail validation.
  if kube get crd "$crd" >/dev/null 2>&1; then
    served_versions=$(kube get crd "$crd" -o jsonpath='{range .spec.versions[?(@.served==true)]}{.name}{" "}{end}' 2>/dev/null || true)
    first_served_version="${served_versions%% *}"
    if [[ -n "${first_served_version}" ]]; then
      kube patch crd "$crd" --subresource=status --type=merge \
        -p "{\"status\":{\"storedVersions\":[\"${first_served_version}\"]}}" >/dev/null 2>&1 || true
    fi
  fi
  kube delete crd "$crd" --ignore-not-found 2>/dev/null || true
done
for crd in tcproutes.gateway.networking.k8s.io udproutes.gateway.networking.k8s.io; do
  kube wait --for=delete crd/"$crd" --timeout=30s 2>/dev/null || true
done
info "Installing CRDs and controllers (cert-manager, Gateway API, Agent Sandbox)..."
kustomize build --load-restrictor=LoadRestrictionsNone deploy/kind/infrastructure | \
  kube apply --server-side --force-conflicts -f -
info "Waiting for cert-manager..."
kube wait --for=condition=available deployment/cert-manager -n cert-manager --timeout=120s
kube wait --for=condition=available deployment/cert-manager-webhook -n cert-manager --timeout=120s
info "Waiting for agent-sandbox controller..."
kube wait --for=condition=available deployment/agent-sandbox-controller -n agent-sandbox-system --timeout=120s
info "Waiting for Prometheus operator..."
kube wait --for=condition=available deployment/prometheus-operator -n default --timeout=120s
success "Infrastructure ready"
echo ""

# --- Coverage instrumentation (DEV-LOC-18) ---
# Instrumented images exist only as local builds, so KIND_COVERAGE=true implies
# LOCAL_IMAGES=true.
if coverage_enabled && [[ "${LOCAL_IMAGES:-}" != "true" ]]; then
  info "KIND_COVERAGE=true - building images locally (implies LOCAL_IMAGES=true)"
  LOCAL_IMAGES=true
fi

# --- Build and load local images (offline mode) ---
FORCE_ROLLOUT=""
if [[ "${LOCAL_IMAGES:-}" == "true" ]]; then
  "${SCRIPT_DIR}/build-images.sh"
  FORCE_ROLLOUT=true
  echo ""
fi

# --- Preload the tenant sandbox base image ---
header "Sandbox Image"
preload_sandbox_image() (
  # lib.sh sources OPENSHELL_VERSION. This selects the image to cache in Kind;
  # it does not configure the gateway's sandbox workload image.
  sandbox_image="${OPENSHELL_SANDBOX_IMAGE}"
  # crictl prints repository, tag, and digest in separate columns. --no-trunc
  # preserves the complete digest. Consume all output to avoid SIGPIPE.
  if ${CONTAINER_ENGINE} exec "${KIND_CLUSTER_NAME}-control-plane" crictl images --digests --no-trunc | \
    awk -v image="${sandbox_image}" 'NR > 1 && ($1 ":" $2 == image || $1 "@" $3 == image) { found = 1 } END { exit !found }'; then
    success "Sandbox image '${sandbox_image}' already present in Kind - skipping preload"
    return
  fi

  # With :latest, sandbox pods use imagePullPolicy: Always. Kubelet still
  # contacts the registry for a manifest digest, but cached layers avoid the
  # large download. Preloading does not make sandbox creation fully offline;
  # changing sandbox.image.pullPolicy (default null) or pinning a digest is
  # outside this step's scope.
  info "Pulling sandbox image '${sandbox_image}'..."
  if ! ${CONTAINER_ENGINE} pull "${sandbox_image}"; then
    warn "Sandbox image pull failed - continuing; sandbox pods can pull at runtime"
    return
  fi

  if ! tmpdir=$(mktemp -d /tmp/kind-sandbox-image-XXXXXX); then
    warn "Could not create sandbox image archive directory - continuing without preload"
    return
  fi
  # Subshell-scoped trap cleans up on failure without replacing up.sh's traps.
  trap 'rm -rf "${tmpdir}"' EXIT
  archive="${tmpdir}/sandbox-image.tar"
  info "Loading sandbox image into Kind cluster..."
  if ${CONTAINER_ENGINE} save "${sandbox_image}" -o "${archive}" && \
    kind load image-archive "${archive}" --name "${KIND_CLUSTER_NAME}"; then
    success "Sandbox image loaded into Kind"
  else
    warn "Sandbox image preload failed - continuing; sandbox pods can pull at runtime"
  fi
)
if [[ "${KIND_SKIP_SANDBOX_PRELOAD:-}" == "true" ]]; then
  info "KIND_SKIP_SANDBOX_PRELOAD=true - skipping sandbox image preload"
else
  preload_sandbox_image
fi
echo ""

# The per-gateway console images (the OpenShell gateway console,
# quay.io/ai-openshell/console, and its oauth2-proxy sidecar) are public registry
# images -- the console is published to quay.io, pinned by digest in the control
# plane's ImageDefaults -- so console pods pull them at start (imagePullPolicy
# IfNotPresent) with no build or pre-load step.

# --- Apply pull secret (if configured) ---
_pull_secret="$(printf '%s' "${PULL_SECRET:-${KIND_PULL_SECRET:-}}")"
if [[ -n "${_pull_secret}" ]]; then
  header "Pull Secret"
  kube create namespace "${KIND_NAMESPACE}" --dry-run=client -o yaml | \
    kube apply -f -
  info "Applying pull secret from ${_pull_secret}..."
  kube apply -f "${_pull_secret}" -n "${KIND_NAMESPACE}"
  SECRET_NAME=$(kube get -f "${_pull_secret}" -n "${KIND_NAMESPACE}" -o jsonpath='{.metadata.name}')
  if [[ -n "${SECRET_NAME}" ]]; then
    info "Waiting for default ServiceAccount in ${KIND_NAMESPACE}..."
    for i in $(seq 1 30); do
      if kube get serviceaccount default -n "${KIND_NAMESPACE}" >/dev/null 2>&1; then break; fi
      sleep 1
    done
    info "Patching default ServiceAccount with imagePullSecrets..."
    kube patch serviceaccount default -n "${KIND_NAMESPACE}" \
      -p "{\"imagePullSecrets\":[{\"name\":\"${SECRET_NAME}\"}]}"
  fi
  echo ""
fi

# --- OIDC session secret (must exist before kustomize apply) ---
header "OIDC Secrets"
kube create namespace "${KIND_NAMESPACE}" --dry-run=client -o yaml | kube apply -f -
info "Creating OIDC session secret..."
SESSION_SECRET=$(openssl rand -hex 32)
kube create secret generic hypershell-oidc-session \
  -n "${KIND_NAMESPACE}" \
  --from-literal=session-secret="${SESSION_SECRET}" \
  --dry-run=client -o yaml | kube apply -f -
success "OIDC session secret created"
echo ""

# --- Stand-in PostgreSQL server ---
# Provision a standalone PostgreSQL in a dedicated namespace so the control
# plane has a real server to probe and issue per-gateway DDL against. It stands
# in for the cloud-managed server (AWS RDS / IBM Cloud DB) production points at.
#
# The server MUST serve TLS: the control plane connects with sslmode=verify-full
# for both its admin session and every gateway's tenant connection, so it needs
# a certificate whose SAN matches the host in the admin Secret and a CA bundle
# to verify it against. A throwaway CA + server certificate is generated with
# scripts/gen-postgres-tls.sh on the first run and stored in Secret postgres-tls
# (external-cloud-db); later runs reuse it so the CA handed to the controller
# keeps matching the certificate the running server presents.
header "Stand-in PostgreSQL server"
EXTERNAL_PG_NS="external-cloud-db"
EXTERNAL_PG_PASSWORD="hypershell-kind-admin-password"
EXTERNAL_PG_HOST="postgres.${EXTERNAL_PG_NS}.svc.cluster.local"
EXTERNAL_PG_TLS_SECRET="postgres-tls"
# registry.access.redhat.com/hi/postgresql:18.4, multi-arch (amd64 + arm64)
# manifest list digest. Shared by the stand-in server and the verify-full probe
# pod below so the probe reuses the image the node already pulled.
EXTERNAL_PG_IMAGE="registry.access.redhat.com/hi/postgresql@sha256:9b1917bf15a3b3a6a99b94ab75db1bfde3f434990e881c69d527417d2c035a09"
GATEWAY_DB_ADMIN_SECRET="hypershell-gateway-database-admin"
info "Deploying standalone PostgreSQL in namespace '${EXTERNAL_PG_NS}'..."
kube create namespace "${EXTERNAL_PG_NS}" --dry-run=client -o yaml | kube apply -f -

if kube get secret "${EXTERNAL_PG_TLS_SECRET}" -n "${EXTERNAL_PG_NS}" >/dev/null 2>&1; then
  success "TLS Secret '${EXTERNAL_PG_TLS_SECRET}' already exists - reusing its CA"
else
  info "Generating throwaway CA and server certificate for ${EXTERNAL_PG_HOST}..."
  _pg_tls_dir="$(mktemp -d)"
  bash "${REPO_ROOT}/scripts/gen-postgres-tls.sh" "${_pg_tls_dir}" \
    "${EXTERNAL_PG_HOST}" "postgres.${EXTERNAL_PG_NS}.svc" "postgres"
  kube create secret generic "${EXTERNAL_PG_TLS_SECRET}" \
    -n "${EXTERNAL_PG_NS}" \
    --from-file=tls.crt="${_pg_tls_dir}/tls.crt" \
    --from-file=tls.key="${_pg_tls_dir}/tls.key" \
    --from-file=ca.crt="${_pg_tls_dir}/ca.crt" \
    --dry-run=client -o yaml | kube apply -f -
  rm -rf "${_pg_tls_dir}"
  success "TLS Secret '${EXTERNAL_PG_TLS_SECRET}' created"
fi

kube apply -f - <<EXTERNAL_PG_EOF
apiVersion: apps/v1
kind: Deployment
metadata:
  name: postgres
  namespace: external-cloud-db
spec:
  replicas: 1
  strategy:
    type: Recreate
  selector:
    matchLabels:
      app: postgres
  template:
    metadata:
      labels:
        app: postgres
    spec:
      # This stand-in Deployment simulates a cloud-managed external server
      # (AWS RDS / IBM Cloud DB) for CI/dev purposes only; the real external
      # server runs outside the cluster and is never managed by HyperShell.
      # Same hardened image and SecurityContext as deploy/base/postgres.yaml
      # (the OpenShift dev/e2e stand-in): the RH image supports the
      # docker-library entrypoint contract as an arbitrary non-root user, so
      # it needs no root init step and no capabilities.
      securityContext:
        runAsNonRoot: true
        runAsUser: 999
        fsGroup: 999
      containers:
        - name: postgres
          image: ${EXTERNAL_PG_IMAGE}
          securityContext:
            allowPrivilegeEscalation: false
            capabilities:
              drop: ["ALL"]
          args:
            - postgres
            - -c
            - ssl=on
            # The long e2e suite runs multiple gateways concurrently, each
            # with its own pool on this shared development database server.
            - -c
            - max_connections=200
            - -c
            - ssl_cert_file=/tls/tls.crt
            - -c
            - ssl_key_file=/tls/tls.key
            - -c
            - log_connections=on
          env:
            - name: POSTGRES_PASSWORD
              value: hypershell-kind-admin-password
            - name: POSTGRES_DB
              value: hypershell
          ports:
            - containerPort: 5432
          readinessProbe:
            exec:
              command: ["pg_isready", "-U", "postgres"]
            initialDelaySeconds: 5
            periodSeconds: 3
          volumeMounts:
            - name: tls
              mountPath: /tls
              readOnly: true
      volumes:
        - name: tls
          secret:
            secretName: postgres-tls
            # 0640: PostgreSQL refuses a private key readable by others.
            defaultMode: 416
---
apiVersion: v1
kind: Service
metadata:
  name: postgres
  namespace: external-cloud-db
spec:
  selector:
    app: postgres
  ports:
    - port: 5432
      targetPort: 5432
EXTERNAL_PG_EOF
info "Waiting for the stand-in PostgreSQL to be ready..."
kube rollout status deployment/postgres -n "${EXTERNAL_PG_NS}" --timeout=120s
_pg_ssl="$(kube exec -n "${EXTERNAL_PG_NS}" deploy/postgres -- psql -U postgres -tAc 'SHOW ssl' | tr -d '[:space:]')"
if [[ "${_pg_ssl}" != "on" ]]; then
  error "Stand-in PostgreSQL has ssl=${_pg_ssl:-<empty>}; expected on. pg_isready succeeds without TLS, so rollout is not enough."
  kube logs -n "${EXTERNAL_PG_NS}" -l app=postgres --tail=50 || true
  exit 1
fi
success "Stand-in PostgreSQL ready (ssl=on)"

# Stand-in HashiCorp Vault for the gateway provider-credential driver, which is now
# the default (HYPERSHELL-369). Every gateway created in Kind resolves to vault and
# fails closed without a reachable Vault, so the dev/e2e environment must provide one.
# vault.sh stands up the same HashiCorp Vault software the per-cluster production Vault
# runs, configured to the GitOps Contract (KV v2, kubernetes auth, the openshell-gateway
# role + capability-scoped policy, serving CA in Secret openshell-gateway-vault-tls).
# KIND_CLUSTER_NAME is exported by the Makefile, so the child shell resolves the context.
# It also copies the serving CA into ${KIND_NAMESPACE}/hypershell-vault-ca, which the
# controller reads (GATEWAY_VAULT_CA_SECRET in deploy/kind/kustomization.yaml), so the e2e
# fail-closed step P2.7 corrupts only that copy, never the Vault's own TLS Secret.
VAULT_KUBECTL="kubectl --context $(kctx)" VAULT_CA_COPY_NAMESPACE="${KIND_NAMESPACE}" \
  bash "${SCRIPT_DIR}/../cluster/vault.sh"

# The controller reads ONE admin credential Secret, hypershell-gateway-database-admin,
# mounted from its own namespace at /etc/hypershell/gateway-database
# (deploy/base/platform-resources/controller.yaml), and refuses to start without it. It must exist
# BEFORE the kustomize apply below so the controller pod can mount it. Its
# sslrootcert is the CA that signed the stand-in server's certificate, and
# sslmode is pinned to verify-full: the controller rejects anything weaker.
info "Creating admin Secret '${GATEWAY_DB_ADMIN_SECRET}' in ${KIND_NAMESPACE}..."
_pg_ca_file="$(mktemp)"
kube get secret "${EXTERNAL_PG_TLS_SECRET}" -n "${EXTERNAL_PG_NS}" \
  -o go-template='{{index .data "ca.crt" | base64decode}}' > "${_pg_ca_file}"
if [[ ! -s "${_pg_ca_file}" ]]; then
  rm -f "${_pg_ca_file}"
  error "Secret ${EXTERNAL_PG_TLS_SECRET} in ${EXTERNAL_PG_NS} has no ca.crt; delete it and re-run kind-up"
  exit 1
fi
kube create secret generic "${GATEWAY_DB_ADMIN_SECRET}" \
  -n "${KIND_NAMESPACE}" \
  --from-literal=host="${EXTERNAL_PG_HOST}" \
  --from-literal=port="5432" \
  --from-literal=user="postgres" \
  --from-literal=password="${EXTERNAL_PG_PASSWORD}" \
  --from-literal=dbname="postgres" \
  --from-literal=sslmode="verify-full" \
  --from-file=sslrootcert="${_pg_ca_file}" \
  --dry-run=client -o yaml | kube apply -f -
success "Admin Secret '${GATEWAY_DB_ADMIN_SECRET}' created"

# The web console BFF keeps OIDC sessions in a dedicated database on the same
# stand-in server and refuses to start without the
# hypershell-web-console-session-db Secret mounted at
# /etc/hypershell/session-database (deploy/base/applications/web-console.yaml).
# Create the database, its login role (owns only that database, no privileges on
# the API server's database, cannot connect to gateway databases) and the Secret
# BEFORE the kustomize apply below. Same host and CA as the admin Secret so
# verify-full succeeds; re-runs reuse the password already in the Secret
# (scripts/cluster/console-session-db.sh).
if ! ensure_console_session_database kube "${KIND_NAMESPACE}" "${EXTERNAL_PG_NS}" postgres postgres \
  hypershell "${EXTERNAL_PG_HOST}" "${_pg_ca_file}"; then
  rm -f "${_pg_ca_file}"
  exit 1
fi
rm -f "${_pg_ca_file}"

# pg_isready (the readiness probe) does not speak TLS. Fail here with the
# client error rather than five minutes later as DatabaseReady=unreachable.
info "Probing ${EXTERNAL_PG_HOST} with sslmode=verify-full..."
kube delete pod postgres-tls-probe -n "${KIND_NAMESPACE}" --ignore-not-found --wait=true >/dev/null 2>&1 || true
kube apply -f - <<EOF
apiVersion: v1
kind: Pod
metadata:
  name: postgres-tls-probe
  namespace: ${KIND_NAMESPACE}
spec:
  restartPolicy: Never
  # Same image and restricted SecurityContext as the stand-in server above.
  securityContext:
    runAsNonRoot: true
    runAsUser: 999
  containers:
    - name: probe
      image: ${EXTERNAL_PG_IMAGE}
      imagePullPolicy: IfNotPresent
      securityContext:
        allowPrivilegeEscalation: false
        capabilities:
          drop: ["ALL"]
      env:
        - name: PGPASSWORD
          valueFrom:
            secretKeyRef:
              name: ${GATEWAY_DB_ADMIN_SECRET}
              key: password
      command: ["sh", "-c"]
      args:
        - |
          set -eu
          host=\$(tr -d '[:space:]' < /creds/host)
          port=\$(tr -d '[:space:]' < /creds/port)
          user=\$(tr -d '[:space:]' < /creds/user)
          dbname=\$(tr -d '[:space:]' < /creds/dbname)
          exec psql "host=\${host} port=\${port} user=\${user} dbname=\${dbname} sslmode=verify-full sslrootcert=/creds/sslrootcert" -c 'SELECT 1'
      volumeMounts:
        - name: creds
          mountPath: /creds
          readOnly: true
  volumes:
    - name: creds
      secret:
        secretName: ${GATEWAY_DB_ADMIN_SECRET}
EOF
_probe_ok=""
_probe_phase=""
_probe_deadline=$((SECONDS + 60))
while (( SECONDS < _probe_deadline )); do
  _probe_phase="$(kube get pod postgres-tls-probe -n "${KIND_NAMESPACE}" -o jsonpath='{.status.phase}' 2>/dev/null || true)"
  if [[ "${_probe_phase}" == "Succeeded" ]]; then
    _probe_ok=1
    break
  fi
  if [[ "${_probe_phase}" == "Failed" ]]; then
    break
  fi
  sleep 1
done
if [[ -z "${_probe_ok}" ]]; then
  error "verify-full probe against ${EXTERNAL_PG_HOST} failed (phase=${_probe_phase:-unknown})"
  kube logs -n "${KIND_NAMESPACE}" postgres-tls-probe || true
  kube delete pod postgres-tls-probe -n "${KIND_NAMESPACE}" --ignore-not-found --wait=false >/dev/null 2>&1 || true
  exit 1
fi
kube delete pod postgres-tls-probe -n "${KIND_NAMESPACE}" --ignore-not-found --wait=true >/dev/null 2>&1 || true
success "Stand-in PostgreSQL accepts sslmode=verify-full"
echo ""

# --- Deploy all components via kustomize ---
header "Deploying Components"

# The database-external component sets DB_SSLMODE=disable and injects the
# hypershell-db-app Secret pointing at the stand-in server provisioned above.
# The API server and its migrate init container both read from that server;
# gateways use it too, via their per-gateway databases (gw_<id>) that the
# control plane creates with the hypershell-gateway-database-admin credentials
# over sslmode=verify-full.
_db_overlay_extra=$'\ncomponents:\n  - ../kind/database-external'
# KIND_COVERAGE=true mounts the shared coverage volume and points GOCOVERDIR and
# NODE_V8_COVERAGE at it (deploy/kind/code-coverage, DEV-LOC-18).
if coverage_enabled; then
  _db_overlay_extra+=$'\n  - ../kind/code-coverage'
fi

if hold_components; then
  info "KIND_HOLD_COMPONENTS=true - holding API server, control plane and web console at 0 replicas"
fi

if [[ "${LOCAL_IMAGES:-}" == "true" ]]; then
  info "Applying Kind manifests with localhost image refs..."
  _kustomize_dir="deploy/.local-images"
  mkdir -p "${_kustomize_dir}"
  _registry="${IMAGE_REGISTRY:-quay.io/redhat-services-prod/hcm-eng-prod-tenant/hypershell-main}"
  cat > "${_kustomize_dir}/kustomization.yaml" <<EOF
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../kind${_db_overlay_extra}
images:
  - name: ${_registry}/hypershell-api-server-main
    newName: ${api_server_local%%:*}
    newTag: ${api_server_local##*:}
  - name: ${_registry}/hypershell-control-plane-main
    newName: ${control_plane_local%%:*}
    newTag: ${control_plane_local##*:}
  - name: ${_registry}/hypershell-web-console-main
    newName: ${web_console_local%%:*}
    newTag: ${web_console_local##*:}
$(held_replicas_overlay)
EOF
  kustomize build --load-restrictor=LoadRestrictionsNone "${_kustomize_dir}" | kube apply -f -
  rm -rf "${_kustomize_dir}"
else
  info "Applying Kind manifests..."
  _kustomize_dir="deploy/.db-overlay"
  mkdir -p "${_kustomize_dir}"
  cat > "${_kustomize_dir}/kustomization.yaml" <<EOF
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../kind${_db_overlay_extra}
$(held_replicas_overlay)
EOF
  kustomize build --load-restrictor=LoadRestrictionsNone "${_kustomize_dir}" | kube apply -f -
  rm -rf "${_kustomize_dir}"
fi

# The apply above re-renders every Deployment from the overlay baseline,
# which resets any previously swapped component's image. Restore swapped
# images immediately, the same apply-then-restore sequencing the OpenShift
# driver uses (restore_swaps_after_reconcile in
# scripts/cluster/drivers/openshift.sh), so `kind-up` and `openshift-up`
# preserve swap state the same way.
restore_swaps_after_reconcile

# After the overlay apply so hostAliases is not wiped. CI image swap is
# kubectl set image and keeps this pin. The TLS probe above already proved
# the server; this pin is for the controller's later per-reconcile lookups,
# which CI lost to CoreDNS i/o timeouts after the *.hypershell.localhost
# CoreDNS restart.
pin_controller_gateway_db_hosts "${EXTERNAL_PG_NS}" "${EXTERNAL_PG_HOST}"
# The API server's own database is on the same stand-in server.
pin_api_server_db_hosts "${EXTERNAL_PG_NS}" "${EXTERNAL_PG_HOST}"
# The web console BFF connects to its session database on the same server with
# verify-full, so it gets the same pin (and the same reason to run it here).
pin_web_console_session_db_hosts "${EXTERNAL_PG_NS}" "${EXTERNAL_PG_HOST}"

# The stand-in PostgreSQL server was provisioned and waited on above.

# --- Prometheus monitoring stack ---
# Applied after the main components so the hypershell-system namespace and
# ServiceAccount already exist when the Prometheus CR and RBAC are created.
# The Prometheus Operator CRDs were installed in the infrastructure step above.
info "Applying Prometheus monitoring stack..."
kustomize build --load-restrictor=LoadRestrictionsNone deploy/base/prometheus | \
  kube apply -f -
success "Prometheus monitoring stack applied"
echo ""

# --- Jaeger (optional, for OTel trace inspection) ---
# Deploys an all-in-one Jaeger v2 for local trace inspection alongside the API
# server observability work (HYPERSHELL-26). The web console browser and BFF
# export over OTLP/HTTP (4318) because browsers cannot speak OTLP gRPC; the API
# server uses gRPC (4317).
# Renders deploy/kind/jaeger.yaml into the selected namespace with sed, the same
# portable substitution used for the Kind cluster config. Using sed instead of
# GNU envsubst keeps bring-up working on stock macOS, where envsubst is absent.
render_jaeger() {
  sed "s|__KIND_NAMESPACE__|${KIND_NAMESPACE}|g" deploy/kind/jaeger.yaml
}

# Reports whether the named deployment exists, distinguishing a genuine NotFound
# from an API, auth, or authorization error. --ignore-not-found makes kubectl
# exit 0 with empty output when the resource is absent and nonzero for every
# other failure, so absence is read from an empty successful result rather than
# by matching error text: a client-side failure such as "kubectl: command not
# found" no longer masquerades as absence. Any nonzero exit propagates and
# aborts, since reading a swallowed lookup error as "absent" would silently skip
# the tracing-disable reconciliation and leave the BFF exporting to a dead
# collector. Stderr flows to the terminal so a real failure stays diagnosable.
deployment_exists() {
  local name="$1" out
  if ! out=$(kube get "deployment/${name}" -n "${KIND_NAMESPACE}" \
    --ignore-not-found -o name); then
    error "checking for deployment/${name} failed"
    exit 1
  fi
  [[ -n "${out}" ]]
}

# Reports 0 when the web console BFF still carries an OTLP exporter endpoint, so
# the disabled-state reconciliation can verify it actually removed the endpoint
# rather than trusting that the unset command had any effect. A lookup failure is
# propagated rather than read as "endpoint absent", which would let a silent API
# error masquerade as a successful disable.
bff_otel_endpoint_set() {
  local names
  if ! names=$(kube get deployment/hypershell-web-console -n "${KIND_NAMESPACE}" \
    -o jsonpath='{.spec.template.spec.containers[?(@.name=="web-console")].env[*].name}' \
    2>&1); then
    error "verifying OTLP endpoint removal: ${names}"
    exit 1
  fi
  tr ' ' '\n' <<<"${names}" | grep -qx "OTEL_EXPORTER_OTLP_ENDPOINT"
}

# Reports 0 when the API server still carries an OTLP exporter endpoint, so the
# disabled-state reconciliation can verify it actually removed the endpoint
# rather than trusting that the unset command had any effect. A lookup failure is
# propagated rather than read as "endpoint absent", which would let a silent API
# error masquerade as a successful disable.
api_server_otel_endpoint_set() {
  local names
  if ! names=$(kube get deployment/hypershell-api-server -n "${KIND_NAMESPACE}" \
    -o jsonpath='{.spec.template.spec.containers[?(@.name=="api-server")].env[*].name}' \
    2>&1); then
    error "verifying OTLP endpoint removal: ${names}"
    exit 1
  fi
  tr ' ' '\n' <<<"${names}" | grep -qx "OTEL_EXPORTER_OTLP_ENDPOINT"
}

if [[ "${KIND_JAEGER:-}" == "true" ]]; then
  header "Jaeger"
  info "Deploying Jaeger..."
  render_jaeger | kube apply -f -
  info "Patching web console BFF with OTEL_EXPORTER_OTLP_ENDPOINT..."
  kube set env deployment/hypershell-web-console -c web-console -n "${KIND_NAMESPACE}" \
    OTEL_EXPORTER_OTLP_ENDPOINT="http://jaeger.${KIND_NAMESPACE}.svc.cluster.local:4318"
  # The API server exports over OTLP/gRPC (4318 is OTLP/HTTP for the browser and
  # BFF; 4317 is OTLP/gRPC reserved for the API server). Setting the endpoint on
  # the Deployment opts the API server into tracing; a swapped-in working-tree
  # image keeps this env, so browser -> BFF -> API traces join in Jaeger.
  # Jaeger ingests traces only; its OTLP endpoint has no metrics or logs
  # service, so the API server's metric and log exporters would log a periodic
  # "Unimplemented" upload error. Turn metrics and logs off in the dev cluster
  # (OTEL_METRICS_EXPORTER=none, OTEL_LOGS_EXPORTER=none) while keeping trace
  # export on; production points at a full collector that accepts all three.
  info "Patching API server with OTEL_EXPORTER_OTLP_ENDPOINT..."
  kube set env deployment/hypershell-api-server -c api-server -n "${KIND_NAMESPACE}" \
    OTEL_EXPORTER_OTLP_ENDPOINT="http://jaeger.${KIND_NAMESPACE}.svc.cluster.local:4317" \
    OTEL_METRICS_EXPORTER="none" \
    OTEL_LOGS_EXPORTER="none"
  # Control-plane metrics export to the in-cluster OTel Collector (kind
  # kustomization) so Prometheus can serve gateway provision duration. Jaeger is
  # trace-only; do not point the controller at Jaeger here.
  info "Waiting for Jaeger..."
  kube wait --for=condition=available deployment/jaeger -n "${KIND_NAMESPACE}" --timeout=120s
  success "Jaeger ready"
  echo ""
else
  # Reconcile the disabled state, do not create-or-skip: a cluster brought up
  # once with KIND_JAEGER=true keeps the Jaeger workload and the BFF exporter
  # endpoint until they are removed. On a reused cluster with tracing turned
  # off, tear Jaeger down and unset the endpoint so the BFF stops exporting to a
  # collector that is no longer there. Both steps are idempotent on a cluster
  # that never had Jaeger, but a failure other than absence must surface rather
  # than leave the BFF exporting to a collector that is gone.
  info "KIND_JAEGER not enabled - ensuring Jaeger is removed and tracing is off..."
  # --ignore-not-found tolerates the resources being absent; any other kubectl
  # failure propagates through the pipe (pipefail) and aborts the run.
  render_jaeger | kube delete --ignore-not-found -f -
  # Unset the exporter endpoint only when the deployment exists; on a cluster
  # that has it, removing an already-absent variable is a no-op, then verify the
  # variable is actually gone so a silent failure cannot leave tracing enabled.
  # deployment_exists tolerates only a true NotFound; an API, auth, or
  # authorization error aborts rather than being mistaken for absence.
  if deployment_exists hypershell-web-console; then
    kube set env deployment/hypershell-web-console -c web-console -n "${KIND_NAMESPACE}" \
      OTEL_EXPORTER_OTLP_ENDPOINT-
    if bff_otel_endpoint_set; then
      error "OTEL_EXPORTER_OTLP_ENDPOINT is still set after disabling tracing"
      exit 1
    fi
  fi
  if deployment_exists hypershell-api-server; then
    kube set env deployment/hypershell-api-server -c api-server -n "${KIND_NAMESPACE}" \
      OTEL_EXPORTER_OTLP_ENDPOINT- OTEL_METRICS_EXPORTER- OTEL_LOGS_EXPORTER-
    if api_server_otel_endpoint_set; then
      error "OTEL_EXPORTER_OTLP_ENDPOINT is still set after disabling tracing"
      exit 1
    fi
  fi
  # Control-plane metrics export to the in-cluster OTel Collector is configured
  # by deploy/kind/kustomization.yaml and must remain when tracing is off.
  echo ""
fi

# --- Wait for Keycloak ---
# Deliberately after the Prometheus and Jaeger steps: neither needs Keycloak, so
# their applies and the Jaeger rollout overlap its boot instead of queueing
# behind it. Everything from here on (the API server restart for JWKS, the
# controller's OIDC registration) does need it.
if [[ -z "${KIND_KEYCLOAK_URL:-}" ]]; then
  info "Waiting for Keycloak..."
  kube wait --for=condition=available deployment/keycloak -n keycloak --timeout=180s
  success "Keycloak ready"
fi
# Test-tier users are reconciled after DNS/port-forward, not here. The
# Deployment being Available does not mean https://keycloak.hypershell.localhost
# answers yet (seed.sh documents the same gateway-route race).
echo ""

# --- Gateway trusted CA (self-signed CA for OIDC over HTTPS) ---
# The gateway pod validates OIDC tokens against the canonical HTTPS issuer
# (https://keycloak.hypershell.localhost). That endpoint is served by the
# gateway LB using the *.hypershell.localhost cert signed by Kind's self-signed
# cert-manager CA, which the gateway does not trust out of the box. Publish the
# CA as the gateway-trusted-ca ConfigMap in the control-plane namespace BEFORE
# restarting the control plane so the reconciler can apply it when provisioning
# gateways. The reconciler copies it into each gateway's namespace and mounts it
# as SSL_CERT_FILE so OIDC discovery over HTTPS succeeds
# (see specs/platform/openshell-gateway-tls.spec.md).
header "Gateway Trusted CA"
info "Waiting for hypershell-https-tls certificate to be issued..."
CA_PEM=""
for _ in $(seq 1 30); do
  CA_PEM=$(kube get secret hypershell-https-tls -n "${KIND_NAMESPACE}" \
    -o go-template='{{index .data "ca.crt" | base64decode}}' 2>/dev/null || true)
  if [[ -n "${CA_PEM}" ]]; then break; fi
  sleep 2
done
if [[ -n "${CA_PEM}" ]]; then
  printf '%s' "${CA_PEM}" | kube create configmap gateway-trusted-ca \
    -n "${KIND_NAMESPACE}" --from-file=ca-bundle.crt=/dev/stdin \
    --dry-run=client -o yaml | kube apply -f -
  success "gateway-trusted-ca ConfigMap published"
else
  warn "hypershell-https-tls has no ca.crt yet - gateway OIDC over HTTPS may fail"
fi
echo ""

# The API server enforces JWT and loads Keycloak's JWKS at startup. If it
# started before Keycloak was serving keys it is stuck in CrashLoopBackoff;
# restart it now that Keycloak is ready so a fresh pod (with no backoff delay)
# comes up on the first try instead of waiting out the backoff timer.
# Held components have no pods to restart or wait for.
_api_restarted=""
_cp_restarted=""
if ! hold_components && ! is_swapped api-server; then
  info "Restarting API server now that Keycloak serves JWKS..."
  kube rollout restart deployment/hypershell-api-server -n "${KIND_NAMESPACE}"
  _api_restarted=true
fi

# The controller's gRPC watch streams must connect to a running API server.
# With simultaneous deployment the controller may start before the API server
# is ready, fail the first connection, and sit in a 16s backoff -- missing
# any gateway events created during that window.  Wait for the API server
# first, then restart the controller so it connects immediately.
if ! hold_components && ! is_swapped api-server; then
  info "Waiting for API server..."
  kube wait --for=condition=available deployment/hypershell-api-server -n "${KIND_NAMESPACE}" --timeout=120s
fi
if ! hold_components && ! is_swapped control-plane; then
  info "Restarting control plane to establish watch streams..."
  kube rollout restart deployment/hypershell-controller -n "${KIND_NAMESPACE}"
  _cp_restarted=true
  kube wait --for=condition=available deployment/hypershell-controller -n "${KIND_NAMESPACE}" --timeout=120s
fi

if is_swapped web-console && [[ "$(swap_image web-console)" == "hot-reload" ]]; then
  warn "Web console is swapped (hot reload) -- scaling to zero (runs locally via npm)"
  kube scale deployment/hypershell-web-console -n "${KIND_NAMESPACE}" --replicas=0
fi

local_registry="${IMAGE_REGISTRY:-quay.io/redhat-services-prod/hcm-eng-prod-tenant/hypershell-main}"
_api_img="${API_SERVER_IMAGE:-}"
_cp_img="${CONTROL_PLANE_IMAGE:-}"
_wc_img="${WEB_CONSOLE_IMAGE:-}"
if [[ "${IMAGE_TAG:-latest}" != "latest" ]]; then
  : "${_api_img:=${local_registry}/hypershell-api-server-main:${IMAGE_TAG}}"
  : "${_cp_img:=${local_registry}/hypershell-control-plane-main:${IMAGE_TAG}}"
  : "${_wc_img:=${local_registry}/hypershell-web-console-main:${IMAGE_TAG}}"
fi

if [[ -n "${_api_img}" || -n "${_cp_img}" || -n "${_wc_img}" ]]; then
  info "Overriding component images..."
  if [[ -n "${_api_img}" ]] && ! is_swapped api-server; then
    info "  api-server  -> ${_api_img}"
    kube set image "deployment/hypershell-api-server" \
      "api-server=${_api_img}" \
      "migrate=${_api_img}" \
      -n "${KIND_NAMESPACE}"
  fi
  if [[ -n "${_cp_img}" ]] && ! is_swapped control-plane; then
    info "  controller  -> ${_cp_img}"
    kube set image "deployment/hypershell-controller" \
      "controller=${_cp_img}" \
      -n "${KIND_NAMESPACE}"
  fi
  if [[ -n "${_wc_img}" ]] && ! is_swapped web-console; then
    info "  web-console -> ${_wc_img}"
    kube set image "deployment/hypershell-web-console" \
      "web-console=${_wc_img}" \
      -n "${KIND_NAMESPACE}"
  fi
fi


if [[ "${FORCE_ROLLOUT}" == "true" ]] && ! hold_components; then
  info "Rolling out non-swapped deployments to pick up rebuilt images..."
  for pair in "hypershell-api-server:api-server" \
              "hypershell-controller:control-plane" \
              "hypershell-web-console:web-console"; do
    dep="${pair%%:*}"
    comp="${pair##*:}"
    if ! is_swapped "${comp}"; then
      case "${dep}" in
        hypershell-api-server)  [[ -n "${_api_restarted}" ]] && continue ;;
        hypershell-controller)  [[ -n "${_cp_restarted}" ]]  && continue ;;
      esac
      kube rollout restart "deployment/${dep}" -n "${KIND_NAMESPACE}"
    fi
  done
fi
echo ""

# --- Gateway address discovery ---
header "TLS & Networking"

GATEWAY_PORT=""
if [[ "${CPK_RUNNING}" == "true" ]]; then
  info "Waiting for networking Gateway to get an address..."
  for i in $(seq 1 30); do
    GW_ADDR=$(kube get gateway hypershell-gw -n "${KIND_NAMESPACE}" \
      -o jsonpath='{.status.addresses[0].value}' 2>/dev/null || true)
    if [[ -n "${GW_ADDR}" ]]; then break; fi
    if (( i % 5 == 0 )); then
      info "Gateway not ready yet (${i}/30)... is cloud-provider-kind running?"
    fi
    sleep 2
  done

  if [[ -n "${GW_ADDR}" ]]; then
    success "Networking Gateway address: ${GW_ADDR}"

    patch_cluster_coredns "${GW_ADDR}"

    # cloud-provider-kind exposes Gateways via Docker proxy containers.
    # On macOS the container IPs are not routable, so --enable-lb-port-mapping
    # publishes an ephemeral host port.  Discover it for the banner URLs.
    info "Discovering Gateway proxy port..."
    for j in $(seq 1 15); do
      PROXY_CONTAINER=$(${CONTAINER_ENGINE} ps -q --filter "name=kindccm-gw" 2>/dev/null | head -1)
      if [[ -n "${PROXY_CONTAINER}" ]]; then
        GATEWAY_PORT=$(${CONTAINER_ENGINE} port "${PROXY_CONTAINER}" 443 2>/dev/null | head -1 | cut -d: -f2)
        if [[ -n "${GATEWAY_PORT}" ]]; then break; fi
      fi
      sleep 2
    done

    if [[ -n "${GATEWAY_PORT}" ]]; then
      success "Gateway HTTPS on host port ${GATEWAY_PORT}"
      # Flush any stale rules from a previous run (which may have pinned a
      # different ephemeral port) before installing the current mapping, so the
      # port-forward always reflects the live proxy container. Matches the
      # stop-then-start sequence in port-forward.sh (make kind-fix-ports).
      stop_port_forward
      start_port_forward "${GATEWAY_PORT}"
    else
      warn "Could not discover Gateway proxy port - check '${CONTAINER_ENGINE} ps --filter name=kindccm-gw'"
    fi
  else
    warn "Gateway has no address after 60s - cloud-provider-kind is not assigning addresses"
    if [[ -f "${CPK_LOG}" ]]; then
      warn "Recent cloud-provider-kind log (${CPK_LOG}):"
      tail -n 10 "${CPK_LOG}" 2>/dev/null | sed 's/^/      /' || true
    fi
  fi
else
  info "Skipping Gateway address discovery (no cloud-provider-kind)"
  info "Services will be accessible via kubectl port-forward"
fi
echo ""

# --- OIDC port-suffix overrides (only when port forwarding failed) ---
PORT_SUFFIX=""
if [[ -z "${PORT_FORWARD_ACTIVE:-}" ]] && [[ -n "${GATEWAY_PORT:-}" ]]; then
  PORT_SUFFIX=":${GATEWAY_PORT}"
fi

if [[ -n "${GATEWAY_PORT:-}" ]] && [[ -n "${GW_ADDR:-}" ]] && [[ -z "${PORT_FORWARD_ACTIVE:-}" ]]; then
  info "Routing in-cluster port ${GATEWAY_PORT} to gateway port 443..."
  ${CONTAINER_ENGINE} exec "${KIND_CLUSTER_NAME}-control-plane" \
    iptables -t nat -C PREROUTING -p tcp -d "${GW_ADDR}" --dport "${GATEWAY_PORT}" \
      -j DNAT --to-destination "${GW_ADDR}:443" 2>/dev/null || \
  ${CONTAINER_ENGINE} exec "${KIND_CLUSTER_NAME}-control-plane" \
    iptables -t nat -A PREROUTING -p tcp -d "${GW_ADDR}" --dport "${GATEWAY_PORT}" \
      -j DNAT --to-destination "${GW_ADDR}:443"
  success "In-cluster OIDC routing: ${GW_ADDR}:${GATEWAY_PORT} -> ${GW_ADDR}:443"
fi

if [[ -n "${PORT_SUFFIX}" ]]; then
  warn "Port forwarding not active - overriding OIDC URLs with port suffix ${PORT_SUFFIX}"

  if [[ -z "${KIND_KEYCLOAK_URL:-}" ]]; then
    kube set env deployment/keycloak -n keycloak \
      KC_HOSTNAME="https://${KEYCLOAK_HOSTNAME}${PORT_SUFFIX}"
    kube rollout restart deployment/keycloak -n keycloak
    kube wait --for=condition=available deployment/keycloak -n keycloak --timeout=120s
  fi

  # The API must validate the same issuer that Keycloak puts in its tokens.
  issuer_patch=$(kube get deployment/hypershell-api-server -n "${KIND_NAMESPACE}" -o json |
    jq -ce --arg issuer "https://${KEYCLOAK_HOSTNAME}${PORT_SUFFIX}/realms/hypershell" '
      [.spec.template.spec.containers | to_entries[] | select(.value.name == "api-server") |
       .key as $container | .value.command | to_entries[] | select(.value | startswith("--jwt-issuer=")) |
       {op:"replace",path:("/spec/template/spec/containers/"+($container|tostring)+"/command/"+(.key|tostring)),value:("--jwt-issuer="+$issuer)}] |
      select(length==1)')
  kube patch deployment/hypershell-api-server -n "${KIND_NAMESPACE}" --type=json -p "${issuer_patch}"

  if ! is_swapped control-plane; then
    kube set env deployment/hypershell-controller -n "${KIND_NAMESPACE}" \
      GATEWAY_OIDC_ISSUER_URL="https://${KEYCLOAK_HOSTNAME}${PORT_SUFFIX}/realms/hypershell"
  fi

  if ! is_swapped web-console; then
    kube set env deployment/hypershell-web-console -n "${KIND_NAMESPACE}" -c web-console \
      OIDC_ISSUER="https://${KEYCLOAK_HOSTNAME}${PORT_SUFFIX}/realms/hypershell" \
      OIDC_REDIRECT_URI="https://${CONSOLE_HOSTNAME}${PORT_SUFFIX}/auth/callback"
  fi
fi
echo ""

# --- Wait for readiness ---
header "Readiness"
# Use `rollout status`, not `wait --for=condition=available`. With replicas=1
# and the default rolling update the Deployment stays Available throughout a
# rollout (the old pod keeps serving until the new one is Ready), so
# `wait --for=condition=available` returns immediately after the earlier
# `rollout restart`s -- while a rollout is still in flight. The API-server
# port-forward below would then bind to a pod that is being terminated, and the
# seed requests would fail with curl (52) "empty reply from server" (HTTP 000).
# `rollout status` blocks until the new ReplicaSet is fully rolled out and the
# old pods are gone, so the Service endpoints are stable before we port-forward.
if hold_components; then
  info "Components are held at 0 replicas - nothing to wait for"
else
  info "Waiting for API server..."
  kube rollout status deployment/hypershell-api-server -n "${KIND_NAMESPACE}" --timeout=120s
  success "API server ready"

  info "Waiting for control plane..."
  kube rollout status deployment/hypershell-controller -n "${KIND_NAMESPACE}" --timeout=120s
  success "Control plane ready"

  info "Waiting for web console..."
  kube rollout status deployment/hypershell-web-console -n "${KIND_NAMESPACE}" --timeout=120s
  success "Web console ready"
fi
echo ""


# --- Seed platform resources via REST API ---
# Seeding lives in seed.sh so CI can run it AFTER the component image swap
# (see scripts/kind/seed.sh). Local runs seed inline by default; CI sets
# SKIP_SEED=true here and runs `make kind-seed` once the components run.
# Held components also defer it: seeding needs a running API server.
if skip_seed || hold_components; then
  header "Gateway Provisioning"
  info "Deferring platform seeding (run 'make kind-seed')"
  echo ""
else
  "${SCRIPT_DIR}/seed.sh"
fi

# --- kubectl port-forward (no cloud-provider-kind fallback) ---
if [[ "${CPK_RUNNING}" == "false" ]]; then
  header "kubectl Port Forwarding"
  start_kubectl_port_forwards
  if hold_components; then
    warn "The API server and web console are held; run 'make kind-fix-ports' after starting them"
  fi
  echo ""
fi

# --- DNS resolution ---
header "DNS"
start_dns
setup_resolver
success "DNS configured - *.hypershell.localhost resolves to 127.0.0.1"
echo ""

# Seed users after the hostname resolves and the gateway is listening. seed.sh
# also reconciles (idempotent) so SKIP_SEED=false still resets passwords before
# it password-grants. SKIP_SEED=true CI still gets users before the banner.
reconcile_keycloak_seed_users
echo ""

# --- Summary banner ---
if hold_components; then
  header "Environment is ready; HyperShell components are held at 0 replicas"
  info "Start them with: bash scripts/kind/set-component-images.sh"
else
  header "HyperShell is running!"
fi
echo ""

if [[ "${CPK_RUNNING}" == "true" ]]; then
  PORT_SUFFIX=""
  if [[ -z "${PORT_FORWARD_ACTIVE:-}" ]] && [[ -n "${GATEWAY_PORT:-}" ]]; then
    PORT_SUFFIX=":${GATEWAY_PORT}"
  fi

  info "HTTP API:     https://${API_HOSTNAME}${PORT_SUFFIX}"
  info "Web Console:  https://${CONSOLE_HOSTNAME}${PORT_SUFFIX}"
  info "Health:       https://${HEALTH_HOSTNAME}${PORT_SUFFIX}"
  info "Metrics:      https://${METRICS_HOSTNAME}${PORT_SUFFIX}/metrics"

  if [[ -z "${KIND_KEYCLOAK_URL:-}" ]]; then
    info "Keycloak:     https://${KEYCLOAK_HOSTNAME}${PORT_SUFFIX} (admin/admin)"
  else
    info "Keycloak:     ${KIND_KEYCLOAK_URL}"
  fi

  if [[ "${KIND_JAEGER:-}" == "true" ]]; then
    info "Jaeger UI:    https://jaeger.hypershell.localhost${PORT_SUFFIX}"
  fi

  info "Login:        https://${CONSOLE_HOSTNAME}${PORT_SUFFIX}/auth/login"
  info "Test users:   admin/admin (admins + users), developer/developer (users only)"
  info "Grant targets: ${KIND_EXTRA_USERNAMES[*]} (password == username; for gateway access testing)"
else
  info "HTTP API:     http://localhost:8000"
  info "Web Console:  http://localhost:3000"
  info "Health:       http://localhost:8000/healthz"
  info "Metrics:      http://localhost:4433/metrics"

  if [[ -z "${KIND_KEYCLOAK_URL:-}" ]]; then
    info "Keycloak:     http://localhost:8080 (admin/admin)"
  else
    info "Keycloak:     ${KIND_KEYCLOAK_URL}"
  fi

  if [[ "${KIND_JAEGER:-}" == "true" ]]; then
    info "Jaeger UI:    http://localhost:16686"
  fi

  info "Login:        http://localhost:3000/auth/login"
  info "Test users:   admin/admin (admins + users), developer/developer (users only)"
  info "Grant targets: ${KIND_EXTRA_USERNAMES[*]} (password == username; for gateway access testing)"

  echo ""
  warn "Running without cloud-provider-kind - no TLS or hostname-based routing."
  warn "Services are available via kubectl port-forward on the ports above."
  if [[ "${HAVE_SUDO}" == "false" ]]; then
    info "To use full Gateway routing, run: cloud-provider-kind --enable-lb-port-mapping"
    info "Then: make kind-fix-ports"
  fi
fi

echo ""
info "API Server Logs:    kubectl logs -f -l app=hypershell-api-server -n ${KIND_NAMESPACE}"
info "Control Plane Logs: kubectl logs -f -l app=hypershell-controller -n ${KIND_NAMESPACE}"
info "Web Console Logs:   kubectl logs -f -l app=hypershell-web-console -n ${KIND_NAMESPACE}"
