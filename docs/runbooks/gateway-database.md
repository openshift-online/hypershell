# Runbook: gateway databases

Operator procedures for the PostgreSQL server that hosts one database and role per
gateway. The control plane reaches that server through the
`hypershell-gateway-database-admin` Secret in the HyperShell namespace.

The spec is [`openshell-gateway-database.spec.md`](../../specs/platform/openshell-gateway-database.spec.md).

Contents:

1. [Rotating the server CA](#rotating-the-server-ca)
2. [Changing the admin password](#changing-the-admin-password)
3. [Finding and dropping leftover gateway databases](#finding-and-dropping-leftover-gateway-databases)
4. [Debugging reference](#debugging-reference)

## Rotating the server CA

Use this procedure when the server moves to a certificate signed by a new CA.
Typical causes are a cloud provider CA rollover (AWS RDS, IBM Cloud Databases) or a
self-managed CA change. The spec requirement is OSG-DBS-05.

### Who verifies the CA

- **The control plane verifies the CA.** Its admin connection uses
  `sslmode=verify-full` with the `sslrootcert` bundle from the
  `hypershell-gateway-database-admin` Secret.
- **Gateways verify the CA too.** They connect with `sslmode=verify-full` against
  the `openshell-gateway-db-ca` ConfigMap the control plane keeps in each gateway
  namespace (OSG-DBS-04).

So a CA rotation touches the admin Secret and needs a gateway pod restart after every bundle change (step 3).
You do not need to change the tenant Secrets (`openshell-gateway-db-uri`).

The control plane re-reads the mounted admin files on every database operation, so
its own admin connection needs no restart. Step 3 still restarts the controller, but
only to schedule a reconcile of every converged gateway so the tenant CA ConfigMaps
refresh.

### Steps

1. **Build a bundle with both CAs.** Concatenate the current CA and the new CA into
   one PEM file:
   ```sh
   cat current-ca.pem new-ca.pem > bundle.pem
   ```

2. **Put the bundle in the admin Secret.** Update the `sslrootcert` key of
   `hypershell-gateway-database-admin` in the HyperShell namespace.
   - If the Secret is synced by External Secrets Operator
     (`deploy/components/gateway-database-admin-secret`), update the `sslrootcert`
     field in the secret manager instead.
   - Otherwise, patch the Secret directly:
     ```sh
     kubectl -n <hypershell-namespace> patch secret hypershell-gateway-database-admin \
       --type merge \
       -p "{\"data\":{\"sslrootcert\":\"$(base64 < bundle.pem | tr -d '\n')\"}}"
     ```

3. **Wait for the kubelet to refresh the mounted file.** This usually takes under a
   minute. The controller uses the new bundle on its next database operation.
   The controller copies the bundle into every converged gateway's
   `openshell-gateway-db-ca` ConfigMap on its next reconcile of that gateway. Updating
   the admin Secret does not schedule that reconcile, restart the controller
   (`kubectl -n <hypershell-namespace> rollout restart deploy/hypershell-controller`),
   which re-queues every converged gateway at startup.

   Check the file each gateway pod mounts, not only the ConfigMap (kubelet refresh can lag):
   ```sh
   for ns in $(kubectl get deploy -A -o jsonpath='{range .items[?(@.metadata.name=="openshell-gateway")]}{.metadata.namespace}{"\n"}{end}'); do
     kubectl -n "$ns" exec deploy/openshell-gateway -- cat /etc/openshell-db-ca/ca.pem 2>/dev/null | cmp -s - bundle.pem \
       && echo "$ns ok" || echo "$ns STALE"
   done
   ```
   Do not continue while any namespace reports `STALE`.

   **Restart the gateways.** A running gateway reads the CA file once, when it
   opens its first database connection (SQLx caches the TLS root store in
   `PgConnectOptions`), so it keeps trusting the old chain until the process restarts.
   The bundle holds both CAs, so restarting now is safe:
   ```sh
   kubectl -n <gateway-namespace> rollout restart deploy/openshell-gateway
   kubectl -n <gateway-namespace> rollout status deploy/openshell-gateway
   ```
   Repeat for every gateway namespace. Do not continue until all rollouts finish.

   > **Why a restart is needed (verified 2026-12-15).** Since sqlx 0.9.1, which
   > OpenShell `v0.1.11-rhaiv.1` pins, `PgConnectOptions` holds a
   > `cached_connector` (`OnceLock<TlsConnector>`). The first TLS connection
   > builds the connector, and its root store, from `sslrootcert`. Every later
   > connection, including the pool's reconnects, reuses it and never reads the
   > file again. (sqlx 0.9.0 rebuilt the connector, and re-read the file, on each
   > connection, so do not rely on older source when re-checking this.) We
   > checked this against the real gateway image:
   > - A running gateway, after its mounted CA file was swapped to an unrelated
   >   CA and its database sessions were killed, opened new TLS connections
   >   without errors. It was still trusting the original CA.
   > - A fresh gateway started with the swapped file failed with
   >   `invalid peer certificate: UnknownIssuer`.
   >
   > Re-check this behavior when bumping OpenShell, since a different sqlx version
   > could change it.
   >
   > **Upstream fix proposed.** [ai-openshell/openshell#6626](https://github.com/ai-openshell/openshell/issues/6626)
   > proposes an opt-in gateway setting, `database_tls_reload_interval_seconds`.
   > It re-reads the `sslrootcert` file at that interval and applies a changed
   > bundle to new connections without a restart. Until an OpenShell release with
   > it is pinned here, and the controller sets it on gateways, keep the restarts in
   > this step and in step 6.

   > **Possible automation (not implemented).** The controller could do the restart
   > itself: stamp a hash of the admin CA bundle on the gateway pod template as an
   > annotation, compare it with the deployed Deployment on the converged path, and
   > re-run the Helm update when it differs. Pods then roll whenever the CA changes,
   > and this step and the manual reconcile trigger above go away. It still needs
   > something to schedule the reconcile after an admin Secret change: a periodic
   > sweep or a requeue of all gateways when the mounted file's hash changes.

4. **Switch the server to the new certificate chain.**

5. **Check that provisioning still works.** Create or re-reconcile a gateway. Its
   `DatabaseReady` condition must not go to `Failed`, and the controller log must
   not show a certificate verification error.

6. **Remove the old CA.** Once the server presents only the new chain, build a
   bundle that holds only the new CA and repeat steps 2 and 3 with it: update the
   admin Secret, trigger a reconcile, verify the mounted file in every gateway pod,
   and restart every gateway (the cached TLS root store still holds the old CA until
   the pod restarts). Then repeat step 5.

### Provider specifics

Server certificate renewal under the **same** CA needs no action: the chain still
verifies against the bundle. Only a change of CA needs the steps above. What that
looks like per provider in this deployment (confirm dates and CA names in the
provider's announcements before acting):

- **AWS RDS.** The controller and the gateways get the CA from the
  `sslrootcert` field of `<cluster>/gateways-db` in Secrets Manager, which External
  Secrets syncs into `hypershell-gateway-database-admin`. Other workloads mount the
  `rds-ca` ConfigMap, built from `bases/postgres/rds-ca` in hypershell-gitops (a
  regional bundle, which holds several CAs). Instances pin their CA with
  `ca_cert_identifier` (currently `rds-ca-rsa2048-g1`).

  Terraform writes `<cluster>/gateways-db` as a write-only value, and only when
  its version input changes. Bumping that version also generates a new password.
  So deploying a new bundle file does **not** update `<cluster>/gateways-db`, and
  the gateways stay on the old CA. To move to a new RDS CA:

  1. Refresh the bundle file so it holds the old and the new CA, and deploy it
     (this updates the `rds-ca` ConfigMap).
  2. Write the same bundle into `sslrootcert` of `<cluster>/gateways-db`, keeping
     the login fields as they are. The payload holds the admin password, so it goes
     into a private temporary file (`mktemp` creates it with mode `0600`) that is
     removed on exit, even after a failure. The upload runs only if the read and
     the JSON update both succeed:
     ```sh
     (
       set -euo pipefail
       tmp=$(mktemp)
       trap 'shred -u "$tmp"' EXIT
       aws secretsmanager get-secret-value --secret-id <cluster>/gateways-db \
         --query SecretString --output text \
         | jq -e --rawfile ca bundle.pem '.sslrootcert = $ca' > "$tmp"
       aws secretsmanager put-secret-value --secret-id <cluster>/gateways-db \
         --secret-string "file://$tmp"
     )
     ```
  3. Wait for External Secrets to sync. The `sslrootcert` key of
     `hypershell-gateway-database-admin` must match `bundle.pem`. Then finish step 3
     of the procedure above: restart the controller, check that every gateway pod
     mounts the bundle, and wait for every gateway rollout to finish.
  4. Only then change `ca_cert_identifier` and apply (step 4). RDS restarts the
     instance if the change is not applied online.
  5. Keep both CAs until the server presents the new chain and gateway provisioning
     works (step 5). To see the chain the server presents:
     ```sh
     openssl s_client -starttls postgres -connect <host>:5432 -showcerts </dev/null
     ```
  6. Remove the old CA (step 6). Repeat steps 1 to 3 here with a bundle that holds
     only the new CA.
- **IBM Cloud Databases.** Terraform writes `hypershell-gateway-database-admin`
  directly as a plain Secret in every unit namespace (hub and spokes). Its
  `sslrootcert` is the `ibm-postgres` module output `ca_certificate_base64`. External
  Secrets does not touch this Secret, and restarting the api-server does not
  change it. To move to a new CA:

  1. Build the old-plus-new bundle and patch it into
     `hypershell-gateway-database-admin` in **every** unit namespace, as in step 2:
     ```sh
     for ns in <unit-namespaces>; do
       kubectl -n "$ns" patch secret hypershell-gateway-database-admin --type merge \
         -p "{\"data\":{\"sslrootcert\":\"$(base64 < bundle.pem | tr -d '\n')\"}}"
     done
     ```
     A `terraform apply` of `2-db-and-secrets` rewrites these Secrets from the
     module output. Do not apply that unit during the rotation unless its output
     already holds both CAs.
  2. In every unit, do step 3: restart that unit's controller, check that every
     gateway pod mounts the bundle, and roll out every gateway.
  3. Cut the server over to the new CA (step 4), and check provisioning (step 5).
  4. Remove the old CA (step 6). Patch a bundle that holds only the new CA, or
     apply Terraform once its output holds only the new CA. Then repeat the
     per-unit step 3.

  The api-server connects to the application database, which may be a different
  server from the gateway database, with its own CA. It mounts `db.rootcert` from
  the `hypershell-db-app` Secret, which `2-db-and-secrets` writes directly in the
  hub unit's namespace from the application database CA. External Secrets is not
  involved, so changing Secrets Manager leaves the mounted CA unchanged. When the
  application database's CA changes:

  1. Patch an old-plus-new bundle for **that** server into `db.rootcert` of
     `hypershell-db-app`. The same Terraform warning applies.
  2. `rollout restart` the api-server and wait for it to become ready. It reads
     the CA once at start, and a CA it cannot verify is fatal, not a plaintext
     fallback.
  3. Cut the application database over to the new CA.
  4. Patch a bundle that holds only the new CA and restart the api-server again.

### What an invalid certificate looks like

All of these fail closed. There is no plaintext or unverified fallback.

Where the failure shows depends on whether the controller is provisioning the
gateway or the gateway already exists.

- **Provisioning** (a new gateway, or one being migrated from before verify-full).
  The admin connection or the readiness probe fails. `DatabaseReady` goes to
  `Failed` with a generic message, `Database provisioning failed - unable to
  provision the gateway database`. The certificate detail is only in the controller
  log, on the `Gateway database provisioning failed` line: the `tls_failed` category
  and the x509 error below. The controller retries the reconcile.
- **An existing gateway.** The converged reconcile does not connect to the
  database. It only copies the admin bundle into the `openshell-gateway-db-ca`
  ConfigMap, so the gateway keeps its previous conditions and `DatabaseReady` does
  not change. The failure shows only in the gateway pod: it crash-loops with the
  x509 error in its log.

| Server certificate | Controller log (provisioning) | Gateway pod log (existing gateway) |
|---|---|---|
| Expired | `tls_failed`, `x509: certificate has expired` | same x509 error, `CrashLoopBackOff` |
| Name does not match `host` | `tls_failed`, `x509: certificate is valid for ..., not ...` | same |
| CA missing from the bundle | `tls_failed`, `x509: certificate signed by unknown authority` (the readiness probe accepts a CA that is a system root) | same, unless the CA is a system root |
| Revoked, otherwise valid | Not detected: the driver does not check CRL or OCSP | Connects. Removing the CA from the bundle cuts it off only if the chain does not reach a system root |

The admin connection trusts only the bundle. The readiness probe and the gateway
trust the bundle plus the system roots (OSG-DBS-05.02).

Fix by supplying the correct bundle (keeping old and new CA during a rotation) or
by renewing the server certificate. Recovery then also depends on the path:

- **Provisioning** recovers on the controller's next retry. The controller re-reads
  the admin files, so it needs no restart, and `DatabaseReady` goes to `Complete`.
- **An existing gateway** needs its pod restarted. First get the new bundle into
  its CA ConfigMap and mounted file (step 3 of the rotation procedure: restart
  the controller to trigger the reconcile, then check the mounted file). A
  crash-looping pod picks up the file on its next container restart. A running
  pod keeps its cached root store until `kubectl rollout restart
  deploy/openshell-gateway`.

## Changing the admin password

1. Change the password on the server (`ALTER ROLE hypershell_admin PASSWORD ...`, or
   the cloud provider's console).
2. Update `password` in `hypershell-gateway-database-admin` (or in the secret manager
   when the External Secrets component is used).
3. Wait for the kubelet to refresh the mounted Secret (typically under a minute). No
   controller restart is needed; the next database operation uses the new value.
   Gateway connections are unaffected: they use their own `gw_<id>` roles.

## Finding and dropping leftover gateway databases

Per-gateway cleanup retries while the controller is running, but the retry queue is
in-memory and a failed attempt is recorded as an `IncompleteFinalization` Event
(OSG-DBS-07). Detect and recover leftovers as follows.

1. **Check for recorded failures** in the control-plane namespace:
   ```sh
   kubectl -n <hypershell-namespace> get events \
     --field-selector reason=IncompleteFinalization
   ```
   Each Event names the gateway ID and the `PostgreSQLDatabase gw_<id>` that may
   have been left behind. A later retry may already have removed it; confirm on the
   server.

2. **Identify leftover databases** - connect as the admin user and query:
   ```sql
   SELECT datname FROM pg_database WHERE datname LIKE 'gw\_%';
   ```
   Compare the result to the gateway IDs currently registered in HyperShell
   (`GET /api/hypershell/v1/gateways`). Any `gw_<id>` database whose gateway ID is
   no longer in HyperShell is a leftover. (`_` is a `LIKE` wildcard, hence the
   backslash escape.)

3. **Identify leftover roles** - similarly:
   ```sql
   SELECT rolname FROM pg_roles WHERE rolname LIKE 'gw\_%';
   ```

4. **Terminate, then drop** - for each leftover:
   ```sql
   SELECT pg_terminate_backend(pid)
     FROM pg_stat_activity WHERE datname = 'gw_<id>';
   DROP DATABASE "gw_<id>" WITH (FORCE);
   DROP ROLE "gw_<id>";
   ```

5. **Tenant Secret** - `openshell-gateway-db-uri` in the gateway's tenant
   namespace is removed by the platform's label-based namespace cleanup when the
   gateway namespace is reclaimed. If the namespace was already deleted, the Secret is
   gone. If it persists, delete it manually.

## Debugging reference


| Symptom | Root Cause | Fix |
|---|---|---|
| Controller pod crash-loops; log says a gateway database credential file is missing or empty | `hypershell-gateway-database-admin` is absent, not mounted at `GATEWAY_DATABASE_ADMIN_DIR`, or lacks a required key | Create the Secret with `host`, `port`, `user`, `password`, `sslrootcert`; check the volume mount and env var |
| Controller refuses to start: `sslmode must be verify-full` | The admin Secret sets `sslmode` to `require`, `verify-ca`, `disable` or `prefer` | Remove the key or set it to `verify-full`; there is no downgrade |
| Controller refuses to start: `sslrootcert` is not PEM | The CA was supplied as a path or DER, or the PEM is truncated | Put the full PEM text of the CA bundle in the `sslrootcert` key |
| Controller refuses to start: invalid `port` | `port` is not an integer in `1`-`65535` | Correct the value (usually `5432`) |
| Gateway stuck with `DatabaseReady: Failed` (database service unavailable) | No network path from the control-plane cluster to the server, or DNS failure | Fix VPC peering / security groups / private endpoint; the reconcile retries on its own |
| Gateway `DatabaseReady: Failed`; controller log shows a certificate verification error | The server certificate does not chain to `sslrootcert`, or its hostname does not match `host` | Supply the provider's current CA bundle; connect by the hostname on the certificate, not an IP |
| Gateway `DatabaseReady: Failed`; controller log shows a permission error on `CREATE DATABASE`/`CREATE ROLE` | Admin role lacks `CREATEDB` or `CREATEROLE` | Grant `rds_superuser` (AWS) / admin role (IBM) or the two privileges |
| Gateway `DatabaseReady: Failed`; controller log shows `must be member of role` on `CREATE DATABASE` | The `GRANT gw_<id> TO <admin>` step did not run or was revoked | Check for an older controller image; re-reconcile |
| Gateway pod `CrashLoopBackOff`, log shows a TLS error connecting to PostgreSQL | The server does not accept TLS (the gateway uses `sslmode=verify-full` and never falls back to plaintext), the certificate chain or hostname does not match the CA in `openshell-gateway-db-ca`, or the certificate expired | Enable TLS on the server, or fix the admin Secret `sslrootcert` (keep old and new CA during a rotation) |
| Gateway delete never completes; `IncompleteFinalization` Event with `PostgreSQLDatabase gw_<id>` | Cleanup cannot reach the server or lacks `pg_signal_backend` to terminate sessions | Restore reachability (the retry completes) or grant `pg_signal_backend`; if the controller restarted, follow [Finding and dropping leftover gateway databases](#finding-and-dropping-leftover-gateway-databases) |
| `gw_*` database or role left on the server after gateway deletion | Cleanup failed and the controller restarted before a retry succeeded | Follow [Finding and dropping leftover gateway databases](#finding-and-dropping-leftover-gateway-databases) |
| Admin password changed but the controller still authenticates with the old one | Kubelet has not yet refreshed the mounted Secret, or the Secret was mounted via `subPath` (which is never refreshed) | Wait for the refresh; never mount the admin Secret with `subPath` |
