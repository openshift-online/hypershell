# Gateway Backup and Restore Specification

**ID prefix:** GTW-BKP

**Status:** Draft
**Tracks:** [HYPERSHELL-576](https://redhat.atlassian.net/browse/HYPERSHELL-576) (Epic of Feature HYPERSHELL-537)
**Related:** [`data-model.spec.md`](./data-model.spec.md) (PLAT-DATA-35), [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md) (SEC-RBAC-37), [`control-plane.spec.md`](./control-plane.spec.md) (CTRL-CORE-23), [`gateway-deletion-finalization.spec.md`](./gateway-deletion-finalization.spec.md) (GTW-DEL-10, GTW-DEL-11), [`openshell-gateway-database.spec.md`](./openshell-gateway-database.spec.md), [`openshell-gateway-keycloak.spec.md`](./openshell-gateway-keycloak.spec.md), [`openshell-gateway-service-accounts.spec.md`](./openshell-gateway-service-accounts.spec.md), [`openshell-gateway-credentials.spec.md`](./openshell-gateway-credentials.spec.md), [`../web-console/gateway-provision-placement.spec.md`](../web-console/gateway-provision-placement.spec.md)
**GitOps counterpart:** `hypershell-gitops` `specs/openshell-gateway-vault.spec.md` (the `openshell-gateway-backup` Vault role) and `specs/gateway-backup-store.spec.md` (the backup bucket, Key Protect key, and trusted profile per environment).

## Purpose

A platform administrator can take a manual, point-in-time backup of one gateway
and restore it later onto the ManagedCluster it came from or onto another
ManagedCluster of the same hub. A restored gateway keeps its gateway ID, so its
namespace, its Vault mount name, its Keycloak client IDs, and its JWT `kid` are the
same as before. Its database, its role bindings, its service accounts, and its
provider secrets come back, so its users, its sandboxes, and its automation work
without being set up again.

Two API kinds carry the work. `GatewayBackup` requests a backup of one gateway; the
controller that owns the gateway writes the archive. `GatewayRestore` requests a
restore of one backup; the controller of the destination ManagedCluster verifies
and applies it. Both kinds are created only by `platform:admin`.

Provider secrets need special care. Inside a gateway's Vault, only that gateway's
namespace can read its secrets (`openshell-gateway-credentials.spec.md`). A backup
therefore reads and writes provider secrets with a short-lived **backup agent** that
runs inside the gateway's own namespace and seals the values before they leave it.
No control-plane process sees a provider secret in plaintext.

### Scope

| In scope | Out of scope (later work) |
|---|---|
| On-demand backup of one gateway on any IBM hub or spoke unit whose controller has a backup store configured | Scheduled backups and retention policy |
| Restore of a deleted gateway under its original ID, onto the source ManagedCluster or another ManagedCluster of the same hub | Restore while the source gateway still exists; restore as a copy under a new ID |
| Gateway database, provider secrets, JWT signing key, Keycloak clients, role bindings, service accounts, record snapshot, release metadata | Running sandbox processes and memory; sandbox volumes in operator workspace mode |
| Sandbox definitions, restored stopped | Resuming running work (process checkpoint) |
| Checks before and after restore, phase history, audit events | Restore across hubs; AWS clusters |
| `hsctl` access through the generated kind commands | Self-service backup for gateway owners; web-console pages |

### Flow

```
Backup:  platform:admin -> GatewayBackup (API) -> owning controller
           -> record, role bindings, service accounts, Keycloak clients, JWT key
           -> gw_<id> in one read-only snapshot transaction
           -> backup agent Job in openshell-<id>: read the Vault mount, seal, upload
           -> controller seals its items, uploads them, writes the manifest last
           -> status Succeeded

Restore: platform:admin -> GatewayRestore (API, target resolved)
           -> destination controller: read manifest, unwrap, verify every item
           -> API reactivates the gateway under the same ID on the target cluster
           -> namespace, JWT key Secret, Vault mount, backup agent writes secrets
           -> gw_<id> created and loaded; Keycloak clients and service accounts
           -> normal gateway provisioning
           -> service-account workspace grants moved to the new subjects
           -> sandboxes left stopped -> checks -> status Succeeded
```

## Requirements

### Requirement: GTW-BKP-01 -- GatewayBackup Kind

`GatewayBackup` SHALL be a top-level `/v1` API kind that records one request to
back up one gateway and its outcome. It SHALL meet the Kind Completeness Manifest
(`../standards/sdlc/kind-conformance.spec.md` SDLC-CONF-01).

| Field | Type | Writer | Description |
|---|---|---|---|
| `id` | string | server | KSUID |
| `gateway_id` | string | creator, required | The gateway to back up. Immutable |
| `gateway_name` | string | server | The gateway's name when the backup was requested |
| `cluster_id` | string | server | The gateway's ManagedCluster when the backup was requested. Selects the controller that runs the backup. Immutable |
| `created_by` | string | server | Subject of the caller that created the record |
| `phase` | string | control plane | `Pending`, `Running`, `Succeeded`, or `Failed` |
| `message` | string | control plane | Human-readable reason for the current phase. Never contains secret material |
| `manifest` | object | control plane | Summary of the stored manifest (GTW-BKP-05): `format_version`, `deployed_bundle`, `openshell_migration`, `object_prefix`, `items` (name, type, size, `sha256`) |
| `started_at`, `completed_at` | timestamp | control plane | Phase timestamps |

The API server SHALL accept a create only when the named gateway exists, is not
deleted, and has a non-empty `cluster_id`. It SHALL reject a create for an unknown,
deleted, or unplaced gateway with a validation error naming the reason. A new record
SHALL start in phase `Pending`. Fields other than the status fields SHALL be
immutable after create. A `GatewayBackup` record SHALL remain readable after its
gateway is deleted.

#### Scenario: GTW-BKP-01.01 -- Backup requested for a placed gateway

- GIVEN a live gateway assigned to ManagedCluster `hyp0-spoke1`
- WHEN a `platform:admin` creates a GatewayBackup with that `gateway_id`
- THEN the record SHALL be stored with `phase` `Pending`
- AND `cluster_id` SHALL be the gateway's cluster and `created_by` the caller's subject

#### Scenario: GTW-BKP-01.02 -- Backup of an unplaced or deleted gateway is rejected

- GIVEN a gateway that is deleted, or has no `cluster_id`
- WHEN a `platform:admin` creates a GatewayBackup for it
- THEN the API server SHALL reject the request with a validation error naming the reason
- AND no record SHALL be stored

---

### Requirement: GTW-BKP-02 -- GatewayRestore Kind

`GatewayRestore` SHALL be a top-level `/v1` API kind that records one request to
restore one backup and its outcome. It SHALL meet the Kind Completeness Manifest.

| Field | Type | Writer | Description |
|---|---|---|---|
| `id` | string | server | KSUID |
| `backup_id` | string | creator, required | The GatewayBackup to restore. Immutable |
| `target_cluster` | string | creator, optional | Name of the ManagedCluster to restore onto. Omitted: the API server resolves a target from the backup's placement (GTW-BKP-08) |
| `cluster_id` | string | server | The resolved destination ManagedCluster. Selects the controller that runs the restore. Immutable |
| `gateway_id` | string | server | The restored gateway's ID; always the backup's `gateway_id` |
| `created_by` | string | server | Subject of the caller that created the record |
| `phase` | string | control plane | `Pending`, `Verifying`, `Restoring`, `Checking`, `Succeeded`, or `Failed` |
| `message` | string | control plane | Human-readable reason for the current phase. Never contains secret material |
| `checks` | array | control plane | Result of each check after restore (GTW-BKP-11): name, `passed`, detail |
| `provider_secrets_restored` | bool | control plane | `true` when every provider secret in the backup was written to the restored gateway's Vault mount |
| `started_at`, `completed_at` | timestamp | control plane | Phase timestamps |

A new record SHALL start in phase `Pending`. Fields other than the status fields
SHALL be immutable after create.

#### Scenario: GTW-BKP-02.01 -- Restore requested with an explicit target

- GIVEN a `Succeeded` GatewayBackup of a gateway that has been deleted
- WHEN a `platform:admin` creates a GatewayRestore with that `backup_id` and `target_cluster` `hyp0-spoke2`
- THEN the record SHALL be stored with `phase` `Pending`
- AND `cluster_id` SHALL be the ID of `hyp0-spoke2` and `gateway_id` the backup's gateway ID

---

### Requirement: GTW-BKP-03 -- Platform-Admin Only

Only a caller holding `platform:admin` SHALL create, read, list, or delete
`GatewayBackup` and `GatewayRestore` records. Both kinds are authored over REST;
their gRPC read methods are available to `platform:admin`, and their gRPC write
methods only to the control plane. Every other platform and gateway role SHALL be
denied, including `gateway:owner` of the gateway concerned. A control-plane identity
SHALL watch, read, and write the status fields of only those records whose
`cluster_id` is its own cluster, and SHALL NOT create or delete them. The
authorization rules are specified in `../security/rbac-enforcement.spec.md`
SEC-RBAC-37.

#### Scenario: GTW-BKP-03.01 -- Gateway owner cannot back up their gateway

- GIVEN a caller holding `gateway:owner` on gateway G and no `platform:admin`
- WHEN the caller creates a GatewayBackup for G
- THEN the API server SHALL deny the request with 403

#### Scenario: GTW-BKP-03.02 -- A controller sees only its own cluster's records

- GIVEN GatewayBackups for gateways on clusters A and B
- WHEN the controller of cluster A watches GatewayBackups
- THEN it SHALL receive only the records whose `cluster_id` is A

---

### Requirement: GTW-BKP-04 -- Backup Store and Key-Encryption Key Configuration

A controller SHALL read the backup store and key-encryption key (KEK) from the
following settings. Backup and restore are available on a controller only when the
backup store is configured.

| Setting | Required | Description |
|---|---|---|
| `HYPERSHELL_BACKUP_STORE_BUCKET` | optional | S3-compatible bucket name. When omitted, the controller has no backup store |
| `HYPERSHELL_BACKUP_STORE_ENDPOINT` | required when the bucket is set | S3-compatible endpoint URL, for example `https://s3.us-east.cloud-object-storage.appdomain.cloud` |
| `HYPERSHELL_BACKUP_STORE_REGION` | required when the bucket is set | Region the request signer uses |
| Secret `hypershell-backup-store` | required when the bucket is set | Mounted at `/etc/hypershell/backup-store`, files `access_key_id` and `secret_access_key` (HMAC credentials for the bucket) |
| `HYPERSHELL_BACKUP_KEK_PROVIDER` | required when the bucket is set | `keyprotect` or `secret` |
| `HYPERSHELL_BACKUP_KEYPROTECT_URL`, `HYPERSHELL_BACKUP_KEYPROTECT_INSTANCE_ID`, `HYPERSHELL_BACKUP_KEYPROTECT_KEY_ID` | required for `keyprotect` | IBM Key Protect endpoint, instance, and root key that wrap and unwrap data keys |
| `HYPERSHELL_BACKUP_CONTROLLER_PROFILE_ID`, `HYPERSHELL_BACKUP_AGENT_PROFILE_ID` | required for `keyprotect` | IBM trusted profiles the controller and the backup agent (GTW-BKP-06) exchange their projected ServiceAccount tokens (audience `iam`) for to call Key Protect. No API key is stored |
| Secret `hypershell-backup-kek` | required for `secret` | Mounted at `/etc/hypershell/backup-kek`, file `kek`: 32 random bytes, base64 encoded. For local and test environments only |

The controller SHALL validate these settings at startup and report a configuration
error naming each missing or invalid setting. It SHALL re-read the mounted
credential files for each backup or restore, so a rotated credential is used
without a restart.

Every controller of one hub (the hub unit and all its spokes) SHALL be configured
with the same bucket and the same KEK, so a backup taken on any of its clusters can
be restored on any other.

When a controller without a backup store receives a GatewayBackup or a
GatewayRestore, it SHALL set the record to `Failed` with the message
`backup store not configured on cluster <name>` and SHALL change nothing else.

#### Scenario: GTW-BKP-04.01 -- Backup requested on a cluster without a backup store

- GIVEN a controller with no `HYPERSHELL_BACKUP_STORE_BUCKET`
- WHEN it receives a `Pending` GatewayBackup for a gateway it owns
- THEN it SHALL set the backup to `Failed` with the message `backup store not configured on cluster <name>`
- AND it SHALL NOT read the gateway's database

#### Scenario: GTW-BKP-04.02 -- Missing KEK setting is reported at startup

- GIVEN `HYPERSHELL_BACKUP_STORE_BUCKET` is set and `HYPERSHELL_BACKUP_KEK_PROVIDER` is `keyprotect`
- AND `HYPERSHELL_BACKUP_KEYPROTECT_KEY_ID` is not set
- WHEN the controller starts
- THEN it SHALL report a configuration error naming `HYPERSHELL_BACKUP_KEYPROTECT_KEY_ID`

---

### Requirement: GTW-BKP-05 -- Backup Contents and Manifest

A backup SHALL contain exactly the items below. This table is the documented,
versioned content of manifest `format_version` `1`.

| Item | Sealed by | Content |
|---|---|---|
| `record` | controller | The Gateway record: `id`, `name`, `namespace`, placement selector and excluded selector, `target_bundle`, `deployed_bundle`, `oidc`, every user- and admin-writable field, and the gateway's owner |
| `role-bindings` | controller | Every platform RoleBinding scoped to the gateway |
| `service-accounts` | controller | Every OpenShellGatewayServiceAccount record of the gateway that is not revoked or deleted, with its Keycloak client ID, client secret, and subject |
| `keycloak-clients` | controller | The gateway client and the console client: client ID, client secret, and redirect URIs |
| `jwt-key` | controller | The data of Secret `openshell-gateway-jwt-keys`: `signing.pem`, `public.pem`, `kid` |
| `database` | controller | Every row of every table in database `gw_<gatewayID>`, including the OpenShell migration history table, read in one `REPEATABLE READ READ ONLY` transaction so the copy is consistent at one point in time |
| `provider-secrets` | backup agent | Every entry under `openshell/provider-credentials/` in the gateway's Vault mount `openshell-gw/<namespace>`: its path and the data of its latest version |

Users' client-role assignments on the gateway's Keycloak clients are not an item:
they are derived from the restored RoleBindings by the role assignment lifecycle
(`openshell-gateway-keycloak.spec.md`).

The manifest SHALL record: `format_version`, `backup_id`, `gateway_id`,
`namespace`, the source `cluster_id`, `deployed_bundle`, `openshell_migration` (the
highest migration version applied to the gateway database), the creation time, and
for each item its name, type, plaintext size, plaintext `sha256`, storage key,
encryption algorithm, and wrapped data key (GTW-BKP-06). The manifest SHALL contain
no secret material in plaintext. The `provider-secrets` item's size and `sha256` are
reported by the backup agent; its entry count is recorded so the restore can check
it.

#### Scenario: GTW-BKP-05.01 -- A running gateway is backed up consistently

- GIVEN a gateway whose database receives writes while a backup runs
- WHEN the controller reads the database
- THEN every table SHALL be read in one read-only snapshot transaction
- AND the stored rows SHALL reflect a single point in time

#### Scenario: GTW-BKP-05.02 -- Provider secrets are included and sealed

- GIVEN a gateway with three provider secrets in its Vault mount
- WHEN a backup of it succeeds
- THEN the manifest SHALL list a `provider-secrets` item with an entry count of 3
- AND the stored object SHALL be ciphertext that no control-plane component decrypted or encrypted

---

### Requirement: GTW-BKP-06 -- Backup Agent

Provider secrets SHALL be read from and written to a gateway's Vault mount only by
a **backup agent**: a Kubernetes Job that the controller runs in the gateway's own
namespace, from the control-plane image, as ServiceAccount
`openshell-gateway-backup`. The agent SHALL:

1. authenticate to the cluster's gateway-provider Vault through Kubernetes
   authentication with role `openshell-gateway-backup` and a projected
   ServiceAccount token of audience `vault`. The role's policy is templated on the
   token's ServiceAccount namespace, so the agent can reach only
   `openshell-gw/<its own namespace>` (`hypershell-gitops`
   `specs/openshell-gateway-vault.spec.md`);
2. on **backup**, list and read every entry under `openshell/provider-credentials/`,
   serialize them, generate a data key, encrypt the serialized entries with
   AES-256-GCM, wrap the data key with the KEK, and upload the ciphertext and the
   wrapped key with a pre-signed URL the controller gives it; it SHALL report only
   the entry count, plaintext size, `sha256`, and the wrapped key;
3. on **restore**, download the ciphertext with a pre-signed URL, unwrap the data
   key with the KEK, decrypt, and write each entry at its original path in its own
   namespace's mount; it SHALL report the number of entries written;
4. hold plaintext only in memory, and never write it to disk, logs, events, its
   termination message, or any API.

The controller SHALL give the agent a pre-signed URL for exactly one object key,
valid for at most 15 minutes, so the agent holds no bucket credential. It SHALL
create the ServiceAccount and Job for one operation and delete them when the Job
ends. It SHALL apply a NetworkPolicy that lets the agent pod reach only the Vault
service, the backup store endpoint, and the KEK endpoint. The agent Job SHALL use the
restricted security context (`runAsNonRoot`, all capabilities dropped,
`allowPrivilegeEscalation: false`, `seccompProfile: RuntimeDefault`), a read-only
root filesystem, `backoffLimit` 2, and `activeDeadlineSeconds` 600.

KEK access for the agent:

- `keyprotect`: the agent exchanges a projected ServiceAccount token (audience
  `iam`) for an IAM token through the trusted profile
  `HYPERSHELL_BACKUP_AGENT_PROFILE_ID`, which trusts only ServiceAccount
  `openshell-gateway-backup` in managed gateway namespaces of that cluster.
- `secret`: the controller copies Secret `hypershell-backup-kek` into the gateway
  namespace for the life of the Job and deletes it afterwards.

The controller SHALL never read, decrypt, or log a provider secret. The only
identities that can use role `openshell-gateway-backup` are those that can create a
Job in a gateway namespace: the controller and cluster administrators. Both can
already run arbitrary code in that namespace through the gateway Deployment, so the
role adds no capability they did not have.

#### Scenario: GTW-BKP-06.01 -- The agent cannot reach another gateway's secrets

- GIVEN an agent Job running in namespace `openshell-aaaa`
- WHEN it requests an entry under `openshell-gw/openshell-bbbb/`
- THEN Vault SHALL deny the request

#### Scenario: GTW-BKP-06.02 -- The controller never handles plaintext provider secrets

- GIVEN a backup and a restore of a gateway with provider secrets
- WHEN both complete
- THEN no controller log, event, record field, or API request SHALL contain a provider secret value
- AND the controller SHALL have held only the agent's ciphertext object key, entry count, `sha256`, and wrapped data key

---

### Requirement: GTW-BKP-07 -- Encryption

The controller SHALL encrypt every controller-sealed item with AES-256-GCM under a
data key generated at random for that backup, wrap the data key with the KEK (Key
Protect `wrap` for `keyprotect`; AES-256-GCM with the KEK for `secret`), and store
only the wrapped data key in the manifest. The backup agent seals the
`provider-secrets` item under its own data key (GTW-BKP-06). Plaintext item data and
unwrapped data keys SHALL exist only in process memory: they SHALL NOT be written to
disk, logs, events, record status, metrics, or API responses.

Storage keys SHALL follow `gateways/<gateway_id>/<backup_id>/manifest.json` and
`gateways/<gateway_id>/<backup_id>/items/<item>.enc`.

#### Scenario: GTW-BKP-07.01 -- Stored objects are ciphertext

- GIVEN a `Succeeded` backup
- WHEN its item objects are read from the bucket
- THEN each SHALL be AES-256-GCM ciphertext
- AND none SHALL contain a plaintext JWT key, client secret, provider secret, or database row

#### Scenario: GTW-BKP-07.02 -- Reading the bucket alone does not reveal the data

- GIVEN a caller with read access to the bucket and no access to the KEK
- WHEN the caller reads a backup's objects
- THEN the caller SHALL NOT be able to recover any item, because every data key is stored only wrapped

---

### Requirement: GTW-BKP-08 -- Running a Backup

The controller whose cluster matches a `Pending` GatewayBackup's `cluster_id` SHALL
run the backup: set `Running`, run the backup agent, collect and seal the other
items, write every item object, and write the manifest last. It SHALL set
`Succeeded` with the manifest summary only after the manifest is written. A backup
SHALL be considered complete if and only if its manifest exists.

When any step fails, the controller SHALL set `Failed` with a message naming the
failed step, and SHALL delete the backup's objects already written. A deletion
failure SHALL be reported in the message, not hidden. A backup left `Running` by a
controller restart SHALL be run again from the start.

#### Scenario: GTW-BKP-08.01 -- Successful backup

- GIVEN a `Pending` GatewayBackup of a running gateway on the controller's cluster
- WHEN the controller runs it
- THEN every item and then the manifest SHALL be written to the backup store
- AND the record SHALL be `Succeeded` with the manifest summary and `completed_at` set

#### Scenario: GTW-BKP-08.02 -- Failure leaves no complete-looking backup

- GIVEN a backup whose database read fails after two items were written
- WHEN the controller handles the failure
- THEN the record SHALL be `Failed` with a message naming the database step
- AND the controller SHALL delete the two written objects and SHALL NOT write a manifest

---

### Requirement: GTW-BKP-09 -- Restore Preconditions and Target Resolution

The API server SHALL accept a GatewayRestore create only when:

1. the backup exists and is `Succeeded`;
2. the backup's gateway is deleted and its deletion is finalized
   (`gateway-deletion-finalization.spec.md` GTW-DEL-10); and
3. no other GatewayRestore for the same gateway is in a non-terminal phase.

It SHALL reject any other create with `409 Conflict` naming the failed condition.
In particular, a restore of a backup whose gateway still exists SHALL be rejected.

The API server SHALL resolve `cluster_id` at create:

- With `target_cluster` set, to the registered ManagedCluster of that name, which
  SHALL have a connected control plane. An unknown or disconnected name SHALL be
  rejected with a validation error.
- Without it, to a ManagedCluster chosen at random among registered clusters with a
  connected control plane whose capabilities contain every label of the backup's
  placement selector and none of its excluded selector
  (`gateway-provision-placement.spec.md`). No eligible cluster SHALL be rejected
  with a validation error.

Only ManagedClusters registered with this hub's API server are eligible, so a
restore never crosses hubs.

#### Scenario: GTW-BKP-09.01 -- Restore of a backup whose gateway still exists is rejected

- GIVEN a `Succeeded` backup of gateway G, and G is not deleted
- WHEN a `platform:admin` creates a GatewayRestore of that backup
- THEN the API server SHALL reject it with 409 naming that the gateway still exists

#### Scenario: GTW-BKP-09.02 -- Target resolved from the stored placement

- GIVEN a backup of a gateway whose placement selector is `provider/ibm, network/public` with `runtime/kata` excluded
- AND two connected clusters match and one Kata cluster does not
- WHEN a GatewayRestore is created without `target_cluster`
- THEN `cluster_id` SHALL be one of the two matching clusters
- AND it SHALL NOT be the Kata cluster

---

### Requirement: GTW-BKP-10 -- Verification Before Any Change

The destination controller SHALL verify a `Pending` restore before it changes
anything, in phase `Verifying`. It SHALL:

1. read the manifest and reject an unsupported `format_version`;
2. unwrap the controller data key with the KEK;
3. read every controller-sealed item, decrypt it, and check its plaintext `sha256`
   against the manifest;
4. check that the `provider-secrets` object exists and its size matches the
   manifest (its content is verified by the backup agent in GTW-BKP-11);
5. check that its own OpenShell release knows every migration recorded in the
   backup, that is, the backup's `openshell_migration` is not higher than the
   highest migration its OpenShell release ships.

Any failure SHALL set `Failed` with a message naming the check and the item, and
SHALL leave the deleted gateway, the destination cluster, and the API records
unchanged. A missing manifest SHALL be reported as an incomplete backup.

#### Scenario: GTW-BKP-10.01 -- Corrupted backup is rejected without change

- GIVEN a backup whose `database` object was altered in the bucket
- WHEN a restore of it is verified
- THEN the restore SHALL be `Failed` with a message naming the `database` item
- AND the gateway SHALL remain deleted, with no namespace or database created

#### Scenario: GTW-BKP-10.02 -- Backup newer than the destination's OpenShell is rejected

- GIVEN a backup whose `openshell_migration` is 10
- AND the destination controller's OpenShell release ships migrations up to 9
- WHEN the restore is verified
- THEN the restore SHALL be `Failed` with a message naming both migration versions

---

### Requirement: GTW-BKP-11 -- Restoring the Gateway

After verification, the destination controller SHALL set `Restoring` and call the
gRPC method `GatewayRestoreService/ReactivateGateway(restore_id)`. The method SHALL
act only on a restore in phase `Restoring` (SEC-RBAC-37). The API server SHALL, in
one transaction:

- clear the gateway's deletion so the same gateway ID is live again;
- set its `cluster_id` to the restore's `cluster_id`;
- set its writable fields from the `record` item;
- restore its RoleBindings from the `role-bindings` item and its
  OpenShellGatewayServiceAccount records from the `service-accounts` item; and
- advance its `generation` so provisioning runs.

The gateway's namespace is derived from its ID (`data-model.spec.md` PLAT-DATA-03),
so it SHALL be the same as before the deletion.

Before the gateway workload first starts, the destination controller SHALL:

1. create the namespace and the Secret `openshell-gateway-jwt-keys` from the
   `jwt-key` item, so OpenShell's certificate generator keeps the existing key;
2. create the Vault mount `openshell-gw/<namespace>` and run the backup agent in
   restore mode (GTW-BKP-06), which SHALL write every provider secret at its
   original path and report a count equal to the manifest's entry count;
3. provision database `gw_<gatewayID>` on its cluster's gateway database server
   (`openshell-gateway-database.spec.md`) and load every row of the `database`
   item into it;
4. create the gateway and console Keycloak clients with the client IDs, secrets,
   and redirect URIs from the `keycloak-clients` item; and
5. create each service account's Keycloak client with the client ID and client
   secret from the `service-accounts` item, and record the new subject that
   Keycloak assigns.

It SHALL then provision the gateway through normal gateway reconciliation, which
SHALL adopt the database, JWT key Secret, Vault mount, and Keycloak clients created
above rather than create new ones. After the gateway is ready, the controller SHALL
apply GTW-BKP-12 and GTW-BKP-13. A step that fails SHALL set the restore `Failed`
with a message naming the step; the reactivated gateway SHALL remain for the
administrator to inspect or delete.

#### Scenario: GTW-BKP-11.01 -- Restore onto the source cluster keeps its identity

- GIVEN gateway G on cluster A was backed up, then deleted and finalized
- WHEN G's backup is restored with `target_cluster` A
- THEN G SHALL be live again under its original ID, namespace, and hostname
- AND its Keycloak client IDs, service-account client IDs and secrets, JWT `kid`, and provider secrets SHALL equal those in the backup

#### Scenario: GTW-BKP-11.02 -- Restore onto another cluster of the same hub

- GIVEN gateway G on cluster A was backed up, then deleted and finalized
- WHEN G's backup is restored with `target_cluster` B
- THEN G SHALL be live on B under its original ID and namespace
- AND its database SHALL be on B's gateway database server and its provider secrets in B's gateway-provider Vault
- AND its hostname SHALL use B's gateway domain

---

### Requirement: GTW-BKP-12 -- Service-Account Workspace Access

A service account's subject is the ID of the service-account user Keycloak creates
with its client, which Keycloak assigns and a restore cannot keep. After the
restored gateway is ready, for each restored service account whose new subject
differs from the backed-up subject, the destination controller SHALL, through the
gateway's workspace API as the gateway administrator identity:

1. add the new subject to every workspace the old subject is a member of, with the
   same role;
2. remove the old subject from those workspaces; and
3. update the service account's stored subject to the new subject through
   `GatewayRestoreService/UpdateRestoredServiceAccountSubjects(restore_id, ...)`.

It SHALL record the number of grants moved in the `service-accounts` check
(GTW-BKP-14). Records that refer to the old subject as history, such as audit
events and policy findings, SHALL NOT be changed.

#### Scenario: GTW-BKP-12.01 -- A restored service account keeps its workspace access

- GIVEN service account S was a `user` member of workspaces `dev` and `ci` under subject U1
- WHEN the gateway is restored and Keycloak assigns S the subject U2
- THEN U2 SHALL be a `user` member of `dev` and `ci` and U1 SHALL be a member of neither
- AND a token obtained with S's restored client ID and secret SHALL be accepted in both workspaces

---

### Requirement: GTW-BKP-13 -- Restored Sandboxes Are Stopped

A restore brings back sandbox definitions, not running processes. When the restore
succeeds, every sandbox of the restored gateway SHALL be stopped, so no agent runs
before a user chooses to start it. After the gateway is ready, the destination
controller SHALL list the gateway's sandboxes through the gateway's API and stop each
one that is not stopped. A user starts a restored sandbox through the normal
sandbox start, which builds its workload from the restored definition.

#### Scenario: GTW-BKP-13.01 -- Sandboxes come back stopped

- GIVEN a gateway with two running sandboxes when it was backed up
- WHEN the gateway is restored
- THEN both sandboxes SHALL be listed with their definitions
- AND both SHALL be stopped when the restore is `Succeeded`

---

### Requirement: GTW-BKP-14 -- Checks After Restore

After GTW-BKP-12 and GTW-BKP-13, the destination controller SHALL set `Checking`
and record each check in `checks`:

| Check | Passes when |
|---|---|
| `deployed` | The gateway's `GatewayDeployed` condition is `True` |
| `healthy` | The gateway's health check passes (`openshell-gateway-health.spec.md`) |
| `database` | The row count of each table equals the count in the backup |
| `jwt-kid` | After provisioning, the `kid` in Secret `openshell-gateway-jwt-keys` equals the backed-up `kid` |
| `keycloak-clients` | The gateway and console clients exist with the backed-up client IDs |
| `provider-secrets` | The backup agent wrote exactly the manifest's entry count |
| `service-accounts` | Every restored service account's client exists and its workspace grants were moved (GTW-BKP-12) |
| `sandboxes-stopped` | No sandbox of the gateway is running |

The restore SHALL be `Succeeded` when every check passes, with
`provider_secrets_restored` `true`, and `Failed` naming the failed checks
otherwise. A check that does not pass within 15 minutes of the restore entering
`Checking` SHALL fail.

#### Scenario: GTW-BKP-14.01 -- All checks pass

- GIVEN a restored gateway that becomes healthy with matching row counts, `kid`, clients, provider secrets, and service-account grants, and no running sandbox
- WHEN the checks run
- THEN every check SHALL be recorded as passed
- AND the restore SHALL be `Succeeded` with `provider_secrets_restored` `true`

---

### Requirement: GTW-BKP-15 -- Deleting a Backup

Deleting a GatewayBackup SHALL soft-delete the record, and the controller of the
backup's cluster SHALL then delete the backup's objects from the backup store,
retrying until they are gone. A failed deletion SHALL be logged with the backup ID,
not hidden. The API server SHALL refuse the delete while a GatewayRestore of that
backup is in a non-terminal phase. Deleting a GatewayRestore SHALL be allowed only
in a terminal phase and SHALL soft-delete the record only.

#### Scenario: GTW-BKP-15.01 -- Backup in use by a restore cannot be deleted

- GIVEN a GatewayRestore of backup X in phase `Restoring`
- WHEN a `platform:admin` deletes X
- THEN the API server SHALL refuse with 409

---

### Requirement: GTW-BKP-16 -- Audit Trail

Each GatewayBackup and GatewayRestore record, with its `created_by`, phase
timestamps, and final `message`, SHALL be the durable audit record of that
operation. The control plane SHALL emit a structured log event at each phase
change, named `gateway_backup.<phase>` or `gateway_restore.<phase>`, carrying the
record ID, gateway ID, cluster, `created_by`, and outcome, and no secret material.
Each backup agent run SHALL emit `gateway_backup_agent.<mode>` with the same IDs and
its entry count.

#### Scenario: GTW-BKP-16.01 -- Failed restore is attributable

- GIVEN a restore created by subject S that fails verification
- WHEN an auditor reads the GatewayRestore record and the control-plane log
- THEN the record SHALL show `created_by` S, the `Failed` phase with its timestamp, and the reason
- AND the log SHALL contain a `gateway_restore.failed` event with the same record ID

---

### Requirement: GTW-BKP-17 -- Command-Line Access

Both kinds SHALL be available through the generated `hsctl` kind commands
(`create`, `get`, `list`, `delete`, `apply`), so an administrator can run:

| Task | Command |
|---|---|
| Back up a gateway | `hsctl create gatewayBackup --gateway-id <id>` |
| List backups | `hsctl list gatewayBackups` |
| Restore with automatic placement | `hsctl create gatewayRestore --backup-id <id>` |
| Restore onto a named cluster | `hsctl create gatewayRestore --backup-id <id> --target-cluster <name>` |
| Follow a restore | `hsctl get gatewayRestore <id>` |

#### Scenario: GTW-BKP-17.01 -- Restore to a named cluster from the command line

- GIVEN a `platform:admin` logged in with `hsctl`
- WHEN the administrator runs `hsctl create gatewayRestore --backup-id X --target-cluster hyp0-spoke2`
- THEN a GatewayRestore SHALL be created with `target_cluster` `hyp0-spoke2`

---

### Requirement: GTW-BKP-18 -- Local and End-to-End Coverage

The local Kind environment SHALL run an S3-compatible object store and configure
every controller with it and with a `secret` KEK, and its gateway-provider Vault
SHALL carry the `openshell-gateway-backup` role, so backup and restore run there
through the same code paths as on IBM Cloud. The end-to-end suite SHALL cover:
backup, delete, and restore onto the source cluster; restore onto a second cluster
with `target_cluster`; provider secrets and a service account working after
restore; rejection of a corrupted backup without change; and denial for a caller
without `platform:admin`.

#### Scenario: GTW-BKP-18.01 -- Backup and restore round trip in end-to-end

- GIVEN a gateway with data in its database, a provider secret, a service account in a workspace, and a role binding
- WHEN the suite backs it up, deletes it, waits for finalization, and restores it
- THEN the restore SHALL be `Succeeded`
- AND the database rows, role binding, JWT `kid`, and provider secret SHALL equal those before the backup
- AND the service account SHALL be able to use its workspace with its original client ID and secret

## Configuration Reference

See GTW-BKP-04 and GTW-BKP-06.

## Design Decisions

| Decision | Rationale |
|---|---|
| Two API kinds, not imperative endpoints | Each operation is long-running and must survive restarts; a record gives status, history, audit, RBAC, and `hsctl` support through the existing kind pipeline |
| The owning controller backs up; the destination controller restores | Each controller already holds its cluster's gateway database admin credential and Keycloak admin access; no new standing credential is added |
| Provider secrets move through an in-namespace backup agent | Only a gateway's own namespace can read its Vault mount. Running the copy inside that namespace keeps Vault's per-namespace isolation, adds no identity that can read more than one gateway, and keeps plaintext out of the control plane. It needs no OpenShell change |
| Pre-signed URLs for the agent | The agent can write or read exactly one object for a few minutes and holds no bucket credential |
| Restore keeps the original gateway ID | The namespace, Vault mount name, client IDs, and RoleBindings follow from the ID |
| Restore only after deletion is finalized | Two live gateways cannot share an ID; finalization guarantees the old database, namespace, mount, and clients are gone before the restore recreates them |
| Service-account grants are moved to the new subject | Keycloak assigns a new service-account user to a recreated client; moving the grants through the gateway's workspace API keeps callers working without rewriting OpenShell data |
| Sandboxes are restored stopped | Processes cannot be restored; starting agents automatically could repeat actions they already took |
| Envelope encryption with Key Protect and trusted profiles | Only wrapped data keys are stored, and no API key is stored on the cluster |
| Restore within one hub | A hub's API database and Keycloak realm hold the gateway's record and clients; crossing hubs would move both |
