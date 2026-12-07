# Gateway Backup and Restore Specification

**ID prefix:** GTW-BKP

**Status:** Draft
**Tracks:** [HYPERSHELL-576](https://redhat.atlassian.net/browse/HYPERSHELL-576) (Epic of Feature HYPERSHELL-537)
**Related:** [`data-model.spec.md`](./data-model.spec.md) (PLAT-DATA-37), [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md) (SEC-RBAC-38), [`control-plane.spec.md`](./control-plane.spec.md) (CTRL-CORE-23), [`gateway-deletion-finalization.spec.md`](./gateway-deletion-finalization.spec.md) (GTW-DEL-10, GTW-DEL-12), [`openshell-gateway-database.spec.md`](./openshell-gateway-database.spec.md), [`openshell-gateway-keycloak.spec.md`](./openshell-gateway-keycloak.spec.md), [`openshell-gateway-service-accounts.spec.md`](./openshell-gateway-service-accounts.spec.md), [`openshell-gateway-credentials.spec.md`](./openshell-gateway-credentials.spec.md), [`../web-console/gateway-provision-placement.spec.md`](../web-console/gateway-provision-placement.spec.md)
**GitOps counterpart:** `hypershell-gitops` `specs/openshell-gateway-vault.spec.md` (the `openshell-gateway-backup` Vault role) and `specs/gateway-backup-store.spec.md` (the backup bucket, Key Protect key, and trusted profile per environment).

## Purpose

A platform administrator can take a manual, point-in-time backup of one gateway
and restore it later onto the ManagedCluster it came from or onto another
ManagedCluster of the same hub. A restored gateway keeps its gateway ID, so its
namespace, its Vault mount name, and its gateway and console Keycloak client
IDs, which derive from the gateway ID, are the same as before. Its database,
its role bindings, its service accounts, and its provider secrets come back, so
its users, its sandboxes, and its automation work without being set up again.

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
| | Restore when the source cluster is lost and its deletion can never finalize (rebuild the cluster under the same spoke identity instead) |
| Restore of a deleted gateway under its original ID, onto the source ManagedCluster or another ManagedCluster of the same hub | Restore while the source gateway still exists; restore as a copy under a new ID |
| Gateway database, provider secrets, role bindings, service accounts and their Keycloak clients, record snapshot, release metadata | Running sandbox processes and memory; sandbox volumes in operator workspace mode |
| Sandboxes rebuilt from their backed-up definitions through the gateway API, on request | Resuming running work (process checkpoint) |
| Checks before and after restore, phase history, audit events | Restore across hubs; AWS clusters |
| `hsctl` access through the generated kind commands | Self-service backup for gateway owners; web-console pages |

### Flow

```
Backup:  platform:admin -> GatewayBackup (API) -> owning controller
           -> record, role bindings, service accounts with their client secrets
           -> gw_<id> in one read-only snapshot transaction
           -> backup agent Job in openshell-<id>: read the Vault mount, seal, upload
           -> controller seals its items, uploads them, writes the manifest last
           -> status Succeeded

Restore: platform:admin -> GatewayRestore (API, target resolved)
           -> destination controller: read manifest, unwrap, verify every item
           -> API reactivates the gateway under the same ID; provisioning is held
           -> namespace, Vault mount, backup agent writes secrets
           -> gw_<id> schema, rows, sequences; gateway client (derived ID);
              service-account clients
           -> hold released: normal gateway provisioning adopts all of the above
              and creates the console client with a new secret
           -> service-account workspace grants moved to the new subjects
           -> sandboxes listed from the backup; rebuilt only on request
           -> checks -> status Succeeded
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
| `manifest` | object | control plane | Summary of the stored manifest (GTW-BKP-05): `format_version`, `deployed_bundle`, `openshell_migration`, `object_prefix`, `items` (name, type, plaintext size and `sha256`, ciphertext size and `sha256`, and `entry_count` for `provider-secrets`) |
| `started_at`, `completed_at` | timestamp | control plane | Phase timestamps |

The API server SHALL accept a create only when the named gateway exists, is not
deleted, and has a non-empty `cluster_id`. It SHALL reject a create for an unknown,
deleted, or unplaced gateway with a validation error naming the reason. A new record
SHALL start in phase `Pending`. Fields other than the status fields SHALL be
immutable after create. The API server SHALL accept only these phase changes, under
the record's row lock: `Pending` to `Running` or `Failed`, and `Running` to
`Running` (a run restarted after a controller restart), `Succeeded`, or `Failed`.
`Succeeded` and `Failed` are final. It SHALL refuse any other change with a
failed-precondition error naming both phases. A `GatewayBackup` record SHALL remain readable after its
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
| `target_cluster` | string | creator, optional | Name of the ManagedCluster to restore onto. Omitted: the API server resolves a target from the backup's placement (GTW-BKP-09) |
| `cluster_id` | string | server | The resolved destination ManagedCluster. Selects the controller that runs the restore. Immutable |
| `gateway_id` | string | server | The restored gateway's ID; always the backup's `gateway_id` |
| `created_by` | string | server | Subject of the caller that created the record |
| `phase` | string | control plane | `Pending`, `Verifying`, `Restoring`, `Checking`, `Succeeded`, or `Failed` |
| `message` | string | control plane | Human-readable reason for the current phase. Never contains secret material |
| `checks` | array | control plane | Result of each check after restore (GTW-BKP-14): name, `passed`, detail |
| `provider_secrets_restored` | bool | control plane | `true` when every provider secret in the backup was written to the restored gateway's Vault mount |
| `rebuild_sandboxes` | string | creator, optional | `none` (default) or `all`. With `all`, the controller rebuilds every backed-up sandbox when the restore succeeds (GTW-BKP-13). Immutable |
| `sandboxes` | array | control plane; rebuild action | One entry per sandbox in the backup: workspace, name, and `rebuild_state` (`pending`, `requested`, `rebuilding`, `rebuilt`, or `failed`, with a message) |
| `started_at`, `completed_at` | timestamp | control plane | Phase timestamps |
| `completed_steps` | integer | control plane | How many of the restore steps 1 to 5 (GTW-BKP-11) are complete, 0 to 5; never decreases. A restarted controller resumes from the next step |
| `checking_started_at` | timestamp | control plane | When the restore entered `Checking`; the checks time out 15 minutes after it (GTW-BKP-14) |
| `holds_gateway` | bool | control plane | `true` when the restore failed after its gateway was reactivated, so the gateway's provisioning stays held until the gateway is deleted (GTW-BKP-11). Only a `Failed` restore sets it |

A new record SHALL start in phase `Pending`. Fields other than the status fields
SHALL be immutable after create. The API server SHALL accept only these phase changes,
under the record's row lock: `Pending` to `Verifying` to `Restoring` to `Checking` to
`Succeeded`, any non-terminal phase to `Failed`, and a non-terminal phase to itself (a
progress message). `Failed` is final. A `Succeeded` restore keeps its phase and
accepts only a new `sandboxes` list (GTW-BKP-13). It SHALL refuse any other change
with a failed-precondition error naming both phases.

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
SEC-RBAC-38.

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
| `HYPERSHELL_BACKUP_KEYPROTECT_URL`, `HYPERSHELL_BACKUP_KEYPROTECT_INSTANCE_ID` | required for `keyprotect` | IBM Key Protect endpoint and instance |
| `HYPERSHELL_BACKUP_KEYPROTECT_KEY_ID` | required for `keyprotect` | Root key that wraps and unwraps the data keys of controller-sealed items. Only the controller's trusted profile can use it |
| `HYPERSHELL_BACKUP_AGENT_KEYPROTECT_KEY_ID` | required for `keyprotect` | A separate root key that wraps and unwraps the data keys of the `provider-secrets` item. Only the backup agent's trusted profile can use it; no controller identity has access |
| `HYPERSHELL_BACKUP_IAM_TOKEN_FILE` | optional | Path of the controller's projected ServiceAccount token of audience `iam`, exchanged for an IAM token. Default `/var/run/secrets/hypershell/iam/token` |
| `HYPERSHELL_BACKUP_IAM_TOKEN_URL` | required for `keyprotect` | IAM token endpoint the controller and the backup agent exchange their tokens at, for example `https://private.iam.cloud.ibm.com/identity/token` |
| `HYPERSHELL_BACKUP_CONTROLLER_PROFILE_ID`, `HYPERSHELL_BACKUP_AGENT_PROFILE_ID` | required for `keyprotect` | IBM trusted profiles the controller and the backup agent (GTW-BKP-06) exchange their projected ServiceAccount tokens (audience `iam`) for to call Key Protect. No API key is stored |
| `HYPERSHELL_BACKUP_AGENT_EGRESS_CIDRS` | required when the bucket is set | Comma-separated CIDRs the backup agent may reach besides the in-cluster Vault service and DNS: the backup store, Key Protect, and IAM token endpoints. A NetworkPolicy matches addresses, not host names |
| Secrets `hypershell-backup-kek` and `hypershell-backup-agent-kek` | required for `secret` | Mounted at `/etc/hypershell/backup-kek` and `/etc/hypershell/backup-agent-kek`, file `kek`: 32 random bytes, base64 encoded, one per sealing party; the two keys SHALL differ. For local and test environments only |

The controller SHALL validate these settings at startup and report a configuration
error naming each missing or invalid setting. It SHALL re-read the mounted
credential files for each backup or restore, so a rotated credential is used
without a restart.

Every unit of one hub that has a backup store SHALL be configured with the same
bucket and the same root keys, so a backup taken on any of them can be restored on
any other. A controller with a backup store SHALL advertise the capability label
`purpose/gateway-backup` (`managed-cluster-registration.spec.md` PLAT-CLUS-06), and a
controller without one SHALL NOT; a controller whose settings and label disagree SHALL
report a configuration error at startup. Production backup stores exist only on IBM
units; the local Kind environment has one (GTW-BKP-18).

When a controller without a backup store receives a GatewayBackup or a
GatewayRestore, it SHALL set the record to `Failed` with the message
`backup store not configured on cluster <name>` and SHALL change nothing else.

Backup covers gateways whose credential driver is Vault, the default
(`openshell-gateway-credentials.spec.md`). A backup of a gateway with another
credential driver SHALL fail with a message naming the driver.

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
versioned content of manifest `format_version` `3`. Format version `1` also held
a `jwt-key` item and format version `2` a `keycloak-clients` item; a restore
SHALL reject a version `1` or `2` manifest as an unsupported `format_version`
(GTW-BKP-10 step 1) rather than read it. No version `1` or `2` backup was taken
in production.

| Item | Sealed by | Content |
|---|---|---|
| `record` | controller | The Gateway record: `id`, `name`, `namespace`, placement selector and excluded selector, `target_bundle`, `deployed_bundle`, `oidc`, every user- and admin-writable field, and the gateway's owner |
| `role-bindings` | controller | Every platform RoleBinding scoped to the gateway |
| `service-accounts` | controller | Every OpenShellGatewayServiceAccount record of the gateway that is not revoked or being deleted, with its Keycloak client ID, client secret, and subject |
| `database` | controller | The schema of database `gw_<gatewayID>` (tables, columns, defaults, constraints, indexes, and sequences) as DDL, every row of every table including the OpenShell migration history table, and the current value of every sequence, all read in one `REPEATABLE READ READ ONLY` transaction so the copy is consistent at one point in time |
| `provider-secrets` | backup agent | Every entry under `openshell/provider-credentials/` in the gateway's Vault mount `openshell-gw/<namespace>`: its path and the data of its latest version |

The `database` item copies ordinary tables and sequences of schema `public` only. When
that schema holds any other object (an enum, domain, range, or composite type, a view,
a function or procedure, a trigger, a rule, row security, a partitioned, partition, or
inherited table, an extension, or a column with a non-default collation), the backup
SHALL fail at the `database` step with a message naming each such object, rather than
store a copy that would restore incompletely.

These are not items, because their identity derives from the gateway ID or
provisioning recreates them:

- the gateway Keycloak client, whose client ID derives from the gateway ID
  (the persisted `oidc.client_id` of the `record` item) and which is public, so
  it has no secret; the restore creates it (GTW-BKP-11 step 4);
- the console Keycloak client, whose client ID derives from the gateway client
  ID; normal provisioning creates it with a new secret and writes that secret to
  Secret `openshell-console-oauth2` in the gateway namespace, the only place
  that holds it;
- users' client-role assignments on the gateway's Keycloak clients, derived from the
  restored RoleBindings by the role assignment lifecycle
  (`openshell-gateway-keycloak.spec.md`);
- the clients' redirect URIs, derived from the destination hostname;
- the gateway bootstrap admin (`default-workspace-membership-bootstrap.spec.md`
  GTW-BOOT-01);
- the database credentials Secret, TLS Secrets, Deployment, configuration, routes,
  RBAC, and NetworkPolicies;
- the JWT signing key Secret `openshell-gateway-jwt-keys`, which OpenShell's
  certificate generator creates with a new key when the restored gateway is
  provisioned, as for a new gateway.

The manifest SHALL record: `format_version`, `backup_id`, `gateway_id`,
`namespace`, the source `cluster_id`, `deployed_bundle`, `openshell_migration` (the
highest migration version applied to the gateway database), the creation time, and
for each item its name, type, plaintext size, plaintext `sha256`, ciphertext size,
ciphertext `sha256`, storage key, encryption algorithm, and wrapped data key
(GTW-BKP-07). For `provider-secrets` the backup agent reports these values and an
`entry_count`. The manifest SHALL contain no secret material in plaintext.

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
namespace, from the control-plane image's `hypershell-backup-agent` binary, as
ServiceAccount `openshell-gateway-backup`. The agent SHALL:

1. authenticate to the cluster's gateway-provider Vault through Kubernetes
   authentication with role `openshell-gateway-backup` and a projected
   ServiceAccount token of audience `vault`. The role's policy is templated on the
   token's ServiceAccount namespace, so the agent can reach only
   `openshell-gw/<its own namespace>` (`hypershell-gitops`
   `specs/openshell-gateway-vault.spec.md` section 5.5);
2. on **backup**, list and read every entry under `openshell/provider-credentials/`,
   serialize them, generate a data key, encrypt the serialized entries with
   AES-256-GCM, wrap the data key with the agent root key, and upload the ciphertext
   with a pre-signed URL the controller gives it. It SHALL report only the
   `entry_count`, the plaintext size and `sha256`, the ciphertext size and `sha256`,
   and the wrapped data key;
3. on **restore**, download the ciphertext with a pre-signed URL, check its size and
   `sha256` against the manifest, unwrap the data key with the agent root key,
   decrypt, and check the GCM tag, the plaintext `sha256`, and the `entry_count`
   before writing any entry. On any mismatch it SHALL write nothing and report the
   failed check. Otherwise it SHALL write each entry at its original path in its own
   namespace's mount and report the number of entries written;
4. hold plaintext only in memory, and never write it to disk, logs, events, its
   termination message, or any API.

The controller SHALL give the agent a pre-signed URL for exactly one object key and
one method, valid no longer than the Job's `activeDeadlineSeconds` (600 seconds), so the
agent holds no bucket credential. It
SHALL create the ServiceAccount and the Job for one operation and delete both when
the Job ends. It SHALL apply a NetworkPolicy that lets the agent pod reach only the
cluster DNS pods (`openshift-dns` on OpenShift, `kube-dns` in `kube-system` on Kind),
the Vault service, and `HYPERSHELL_BACKUP_AGENT_EGRESS_CIDRS`. The agent Job SHALL use
the restricted security context (`runAsNonRoot`, all capabilities dropped,
`allowPrivilegeEscalation: false`, `seccompProfile: RuntimeDefault`), a read-only
root filesystem, `automountServiceAccountToken: false` with only the projected
tokens it needs, `backoffLimit` 2, and `activeDeadlineSeconds` 600.

**Agent root key.** The `provider-secrets` item is sealed under its own root key, so
no control-plane identity can unwrap a `provider-secrets` data key:

- `keyprotect`: the agent exchanges a projected ServiceAccount token (audience `iam`)
  for an IAM token through trusted profile `HYPERSHELL_BACKUP_AGENT_PROFILE_ID`, the
  only identity with access to `HYPERSHELL_BACKUP_AGENT_KEYPROTECT_KEY_ID`.
- `secret` (local and test only): the controller copies Secret
  `hypershell-backup-agent-kek` into the gateway namespace for the life of the Job
  and deletes it afterwards. In this mode the KEK is readable by the namespace's
  ServiceAccounts while the Job runs, and by the controller.

**Who can act as the backup agent.** A cluster admission policy (`hypershell-gitops`
`specs/gateway-backup-store.spec.md`) SHALL allow a ServiceAccount named
`openshell-gateway-backup`, and a Job that uses it, to be created only by the
control-plane ServiceAccounts, and a Pod that uses it only by the Kubernetes Job
controller for such a Job. So the identities that can act as the backup agent are
the controller and cluster administrators. The gateway's own ServiceAccount cannot,
even where it may create Pods. A compromised controller could still run code in a
gateway namespace, as it already can through the gateway Deployment; this
requirement does not change that boundary.

The controller SHALL never read, decrypt, or log a provider secret.

#### Scenario: GTW-BKP-06.01 -- The agent cannot reach another gateway's secrets

- GIVEN an agent Job running in namespace `openshell-aaaa`
- WHEN it requests an entry under `openshell-gw/openshell-bbbb/`
- THEN Vault SHALL deny the request

#### Scenario: GTW-BKP-06.02 -- The controller cannot decrypt provider secrets

- GIVEN a `Succeeded` backup with a `provider-secrets` item
- WHEN the controller's trusted profile asks Key Protect to unwrap that item's data key
- THEN Key Protect SHALL deny the request
- AND no controller log, event, record field, or API request SHALL contain a provider secret value

#### Scenario: GTW-BKP-06.03 -- A corrupted provider-secrets object writes nothing

- GIVEN a backup whose `provider-secrets` object was altered in the bucket
- WHEN the agent runs in restore mode
- THEN it SHALL write no entry to the Vault mount
- AND it SHALL report the failed check

#### Scenario: GTW-BKP-06.04 -- A gateway cannot impersonate the backup agent

- GIVEN a gateway ServiceAccount that may create Pods
- WHEN it creates a Pod that runs as ServiceAccount `openshell-gateway-backup`
- THEN the cluster admission policy SHALL reject the Pod

---

### Requirement: GTW-BKP-07 -- Encryption

The controller SHALL encrypt every controller-sealed item with AES-256-GCM under a
data key generated at random for that item of that backup, wrap the data key with the KEK (Key
Protect `wrap` for `keyprotect`; AES-256-GCM with the KEK for `secret`), and store
only the wrapped data key in the manifest. The backup agent seals the
`provider-secrets` item under its own data key and the agent root key (GTW-BKP-06).

Each item's ciphertext and the wrap of its data key SHALL be bound to the item's
context with the additional authenticated data (AAD)
`<format_version>|<gateway_id>|<backup_id>|<item>`: the AES-256-GCM AAD of the item,
the Key Protect `aad` of `wrap` and `unwrap`, and the AES-256-GCM AAD of the `secret`
KEK wrap. An object or a wrapped data key moved to another gateway, backup, or item
name therefore fails to open. Before a restore reads or pre-signs any item object, it
SHALL check that every item's storage key is the key its gateway ID, backup ID, and
item name derive. Plaintext item data and
unwrapped data keys SHALL exist only in process memory: they SHALL NOT be written to
disk, logs, events, record status, metrics, or API responses.

Storage keys SHALL follow `gateways/<gateway_id>/<backup_id>/manifest.json` and
`gateways/<gateway_id>/<backup_id>/items/<item>.enc`.

#### Scenario: GTW-BKP-07.01 -- Stored objects are ciphertext

- GIVEN a `Succeeded` backup
- WHEN its item objects are read from the bucket
- THEN each SHALL be AES-256-GCM ciphertext
- AND none SHALL contain a plaintext client secret, provider secret, or database row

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
controller restart SHALL be run again from the start. When the gateway is deleted
while its backup runs, the controller SHALL set `Failed` with the message
`gateway deleted during backup` and delete the backup's objects.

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

The API server SHALL resolve `cluster_id` at create, with the gateway placement
resolver (`gateway-provision-placement.spec.md`, `data-model.spec.md` PLAT-DATA-31),
applied to the backup's placement intent plus the required label
`purpose/gateway-backup`, so only clusters with a backup store are eligible:

- With `target_cluster` set, the intent is replaced by the identity selector
  `managed-cluster/<target_cluster>` plus `purpose/gateway-backup`. The named cluster
  SHALL be registered, have a connected control plane, and advertise
  `purpose/gateway-backup`.
- Without it, the stored selector and excluded selector are used, including a stored
  `managed-cluster/<name>` token and any `purpose/` label, under their normal
  authorization gates (SEC-RBAC-33, SEC-RBAC-35). A cluster is chosen at random among
  the eligible ones. A gateway that was pinned to a cluster has no stored selector;
  its intent is `managed-cluster/<source cluster name>` plus `purpose/gateway-backup`.

Unlike gateway create, a restore SHALL NOT be late-bound: no eligible cluster is a
validation error naming the selector. Only ManagedClusters registered with this hub's
API server are eligible, so a restore never crosses hubs.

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

#### Scenario: GTW-BKP-09.03 -- A cluster without a backup store is rejected

- GIVEN a backup and a connected ManagedCluster `hyp0-spoke0` that does not advertise `purpose/gateway-backup`
- WHEN a `platform:admin` creates a GatewayRestore with `target_cluster` `hyp0-spoke0`
- THEN the API server SHALL reject it with a validation error naming the selector

---

### Requirement: GTW-BKP-10 -- Verification Before Any Change

The destination controller SHALL verify a `Pending` restore before it changes
anything, in phase `Verifying`. It SHALL:

1. read the manifest and reject an unsupported `format_version`;
2. unwrap the controller data key with the controller root key;
3. read every controller-sealed item, check its ciphertext size and `sha256`,
   decrypt it, and check its plaintext `sha256` against the manifest;
4. check that the `provider-secrets` object exists and that its ciphertext size and
   `sha256` match the manifest;
5. check that the OpenShell release of the controller's own bundle ships a migration
   at least as high as the backup's `openshell_migration`. The restored gateway runs
   the controller's bundle: when the `record` item's `target_bundle` names another
   bundle, the restore SHALL clear it and say so in the restore's `message`
   (`data-model.spec.md` PLAT-DATA-33);
6. check that no leftover of the gateway exists on the destination: its namespace,
   its Vault mount `openshell-gw/<namespace>`, database `gw_<gatewayID>`, the
   gateway and console Keycloak clients with the client IDs derived from the
   gateway ID through the `record` item, every service-account client with a
   backed-up client ID, and the gateway bootstrap admin client, which
   provisioning recreates. A deletion can finalize
   while a namespace or a Keycloak client is handed to a recovery path
   (`gateway-deletion-finalization.spec.md` GTW-DEL-06).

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

#### Scenario: GTW-BKP-10.03 -- A leftover Keycloak client blocks the restore

- GIVEN a gateway whose deletion finalized while its console client was handed to orphan reconciliation and still exists
- WHEN a restore of its backup is verified
- THEN the restore SHALL be `Failed` with a message naming the leftover client

#### Scenario: GTW-BKP-10.04 -- An older format version backup is rejected without change

- GIVEN a backup whose manifest has `format_version` `1` and lists a `jwt-key` item, or `format_version` `2` and lists a `keycloak-clients` item
- WHEN a restore of it is verified
- THEN the restore SHALL be `Failed` with a message naming the unsupported `format_version`
- AND the gateway SHALL remain deleted, with nothing created on the destination

---

### Requirement: GTW-BKP-11 -- Restoring the Gateway

After verification, the destination controller SHALL set `Restoring` and call the
gRPC method `GatewayRestoreService/ReactivateGateway(restore_id)`. The method SHALL
act only on a restore in phase `Restoring` (SEC-RBAC-38), and SHALL be idempotent for
the same `restore_id`. The API server SHALL, in one transaction:

- clear the gateway's deletion so the same gateway ID is live again;
- set its `cluster_id` to the restore's `cluster_id`;
- set its writable fields from the `record` item;
- undelete its RoleBindings from the `role-bindings` item, accepting only
  `gateway:owner`, `gateway:admin`, and `gateway:viewer` bindings of the gateway
  (SEC-RBAC-38);
- undelete each backed-up OpenShellGatewayServiceAccount row under its original ID,
  in status `restoring`, which the service-account reconciler, drift reconciliation,
  and orphan-client cleanup skip (`openshell-gateway-service-accounts.spec.md`); and
- advance its `generation`.

The gateway's namespace is derived from its ID (`data-model.spec.md` PLAT-DATA-03),
so it SHALL be the same as before the deletion.

**Provisioning hold.** While a GatewayRestore of the gateway is in phase `Restoring`
and steps 1-5 below are not complete, gateway reconciliation SHALL hold provisioning
of that gateway: it SHALL NOT create its database, its gateway or console Keycloak
client, or its workload (`gateway-deletion-finalization.spec.md` GTW-DEL-12). Only
the restore steps create resources of the gateway while it is held.

The destination controller SHALL then:

1. create the namespace. It SHALL NOT create Secret `openshell-gateway-jwt-keys`:
   when the hold is released, OpenShell's certificate generator creates a new
   signing key, as for a new gateway;
2. create the Vault mount `openshell-gw/<namespace>` and run the backup agent in
   restore mode (GTW-BKP-06), which SHALL write every provider secret at its
   original path and report a count equal to the manifest's `entry_count`;
3. provision database `gw_<gatewayID>` and its login role on its cluster's gateway
   database server (`openshell-gateway-database.spec.md`), apply the backed-up
   schema, load every row, and set every sequence to its backed-up value;
4. create the gateway Keycloak client, with its client roles and mappers, under
   the client ID derived from the gateway ID (the reactivated gateway's
   `oidc.client_id`). Nothing comes from the backup: the client is public and has
   no secret. It is created before step 5 because the service-account provisioner
   grants each service account the gateway client's roles. The restore SHALL NOT
   create the console client;
5. call `GatewayRestoreService/RestoreServiceAccountClients(restore_id)`. The API
   server SHALL create each restored service account's Keycloak client through its
   service-account provisioner (`openshell-gateway-service-accounts.spec.md`), with
   the HyperShell-managed attributes, the client ID, and the client secret from the
   `service-accounts` item, and record the new client UUID and subject. An account
   whose `expires_at` has passed gets a disabled client and status `expired`. The API
   server's service-account provisioner serves a gateway on any ManagedCluster of the
   hub: creating a client is a realm operation that does not depend on the gateway's
   cluster, and workspace calls follow `default-workspace-membership-bootstrap.spec.md`
   GTW-BOOT-09.

It SHALL then release the hold, and gateway reconciliation SHALL provision the
gateway as for a new gateway, adopting the database, Vault mount, gateway client,
and service-account clients created above rather than creating new ones. It
creates the console client with a new secret and redirect URIs for the
destination hostname, and writes the secret to Secret `openshell-console-oauth2`
in the gateway namespace (`openshell-gateway-console.spec.md`). The OIDC Role Bridge assigns the
users of the undeleted RoleBindings their gateway client roles
(`openshell-gateway-keycloak.spec.md`): reactivation emits a create event for each
binding, and an assignment that finds the gateway client missing is retried until
step 4 creates it. The bindings come back under their original IDs, for which the
destination controller may still hold the delete tombstones the gateway's deletion
left in its RoleBinding reconcile queue; a tombstone drops every later event for its
ID. So, right after the reactivation and before step 1, the destination controller
SHALL supersede the tombstone of each live RoleBinding of the gateway and enqueue
the binding, as GTW-DEL-12 does for the gateway; a binding whose delete is still
being reconciled is retried, and if re-driving still fails after the step timeout the restore fails with the gateway held (GTW-BKP-02). Tombstones of other gateways' bindings stay in place. After the gateway is ready, the controller SHALL apply
GTW-BKP-12 and GTW-BKP-13.

**Restart.** A controller that restarts during a restore SHALL resume it from the
first incomplete step; every step SHALL be idempotent. A step that fails with a
transient error (a network error, an HTTP 5xx, an unavailable API) SHALL be retried
with backoff for up to 5 minutes; an integrity or other permanent error SHALL fail the
step at once. A step that fails SHALL set
the restore `Failed` with a message naming the step, keep the provisioning hold, set
the gateway's status to name the failed restore, and move the restored service
accounts to `error` so normal cleanup reclaims their clients. The gateway stays held
until the administrator deletes it.

**Records that keep the gateway ID.** Records that reference the gateway by ID and
survive its deletion, such as CITrusts, AgentRuntimes, and PlatformGatewayPolicy
targets, apply to the restored gateway again as their own specifications define. On
a destination without CI federation, a CITrust behaves as `ci-trust-ext-api.spec.md`
defines for such a cluster.

#### Scenario: GTW-BKP-11.01 -- Restore onto the source cluster keeps its identity

- GIVEN gateway G on cluster A was backed up, then deleted and finalized
- WHEN G's backup is restored with `target_cluster` A
- THEN G SHALL be live again under its original ID, namespace, and hostname
- AND its gateway and console client IDs SHALL equal those before the deletion, and its service-account client IDs and secrets and provider secrets SHALL equal those in the backup
- AND its JWT `kid` SHALL be a new one, created when it was provisioned

#### Scenario: GTW-BKP-11.02 -- Restore onto another cluster of the same hub

- GIVEN gateway G on cluster A was backed up, then deleted and finalized
- WHEN G's backup is restored with `target_cluster` B
- THEN G SHALL be live on B under its original ID and namespace
- AND its database SHALL be on B's gateway database server and its provider secrets in B's gateway-provider Vault
- AND its hostname and its clients' redirect URIs SHALL use B's gateway domain

#### Scenario: GTW-BKP-11.03 -- Provisioning waits for the restore steps

- GIVEN a reactivated gateway whose restore has not completed step 3
- WHEN the controller receives the gateway's update event
- THEN it SHALL NOT create database `gw_<gatewayID>` or the gateway workload
- AND it SHALL provision the gateway after steps 1-5 complete

#### Scenario: GTW-BKP-11.04 -- Users keep their access through the recreated clients

- GIVEN gateway G whose owner O and developer D hold RoleBindings on it, backed up, then deleted and finalized
- WHEN G's backup is restored
- THEN the gateway client SHALL exist before the service-account clients are created
- AND after provisioning, the gateway client and, where the destination has a console host, the console client SHALL exist under the client IDs derived from G's ID
- AND the console client SHALL have a new secret, held only by Secret `openshell-console-oauth2` in G's namespace
- AND O and D SHALL receive gateway tokens carrying the client roles of their bindings and use G with them

#### Scenario: GTW-BKP-11.05 -- Restored RoleBindings supersede their delete tombstones

- GIVEN a destination controller that reconciled the deletion of G's RoleBindings and holds their delete tombstones
- WHEN G's backup is restored and the API server undeletes the bindings under their original IDs
- THEN the controller SHALL enqueue each of G's live bindings in its RoleBinding reconcile queue despite its tombstone, before step 1
- AND the OIDC Role Bridge SHALL assign their users the gateway client roles once step 4 creates the gateway client
- AND stale events for bindings of a gateway that was not restored SHALL stay blocked

---

### Requirement: GTW-BKP-12 -- Service-Account Workspace Access

A service account's subject is the ID of the service-account user Keycloak creates
with its client, which Keycloak assigns and a restore cannot keep. After the
restored gateway is ready, for each restored service account that is not expired and
whose new subject differs from the backed-up subject, the destination controller
SHALL, through the gateway's workspace API as the gateway bootstrap admin
(`default-workspace-membership-bootstrap.spec.md` GTW-BOOT-01):

1. add the new subject to every workspace the old subject is a member of, with the
   same role;
2. remove the old subject from those workspaces;
3. replace the old subject with the new one in every WorkspaceMembership record that
   names it, so a later realization does not undo the move; and
4. set the service account's status from `restoring` to `ready`.

It SHALL record the number of grants moved in the `service-accounts` check
(GTW-BKP-14). Records that refer to the old subject as history, such as audit events
and policy findings, SHALL NOT be changed.

#### Scenario: GTW-BKP-12.01 -- A restored service account keeps its workspace access

- GIVEN service account S was a `user` member of workspaces `dev` and `ci` under subject U1
- WHEN the gateway is restored and Keycloak assigns S the subject U2
- THEN U2 SHALL be a `user` member of `dev` and `ci` and U1 SHALL be a member of neither
- AND a token obtained with S's restored client ID and secret SHALL be accepted in both workspaces

---

### Requirement: GTW-BKP-13 -- Rebuilding Sandboxes

A restore brings back sandbox definitions, not running sandboxes. A sandbox's compute
(its Kubernetes Sandbox resource, Pod, and workspace namespace) is deleted with the
gateway and is not in the backup, and OpenShell does not recreate compute for a stored
sandbox: on its first sweep the restored gateway marks such a sandbox `Error`
(`ComputeResourceMissing`) or removes its record. HyperShell therefore rebuilds
sandboxes itself, through the gateway's public sandbox API, from the definitions in the
backup.

When the gateway is ready, the destination controller SHALL read every sandbox
definition from the `database` item (its workspace, name, spec, labels, annotations,
workload template, and service exposures) and list each one in the restore's
`sandboxes` field with `rebuild_state` `pending`. No sandbox SHALL be created at this
point, so no agent starts unless requested.

A sandbox is rebuilt when the restore was created with `rebuild_sandboxes` `all`, or
when a `platform:admin` requests it with
`POST /api/hypershell/v1/gateway_restores/{id}/rebuild_sandboxes` on a `Succeeded`
restore, naming sandboxes (`workspace/name`) or `all`. The rebuild action SHALL set
`rebuild_state` `requested` on each named entry that is `pending` or `failed`, and emit
the record's update event; a request that names a `requested`, `rebuilding`, or
`rebuilt` entry, or an unknown name, SHALL be refused with `409 Conflict` naming it.
`all`, in the request or in `rebuild_sandboxes`, selects every entry that is `pending`
or `failed`; a request for `all` SHALL be refused with `409 Conflict` only when no entry
is selectable. The
control plane moves each `requested` entry to `rebuilding` and then to `rebuilt` or
`failed`. When the backup has been deleted, the rebuild SHALL fail with the message
`backup deleted`. The controller SHALL detect a deleted backup by its missing manifest
(GTW-BKP-15), not by reading the backup record, which a destination on another cluster
may not read (GTW-BKP-03). To rebuild one sandbox, the destination controller SHALL, through the
gateway API as the gateway bootstrap admin
(`default-workspace-membership-bootstrap.spec.md` GTW-BOOT-01):

1. delete any sandbox record with the same workspace and name, tolerating its absence;
2. create the sandbox in the same workspace, with the same name, labels, annotations,
   and service exposures, and with the stored, resolved `spec`, leaving out the
   gateway-owned `provider_attachment_epoch`, every `internal.openshell.ai/` annotation,
   and the `workload_template` name, so the sandbox gets exactly its backed-up
   definition rather than a template resolved again;
3. set `rebuild_state` to `rebuilt`, or to `failed` with a message naming the gateway
   API error.

A rebuilt sandbox starts when it is created, because the gateway API has no stopped
create. It is a new sandbox with the same name: its sandbox ID is new, and sessions or
history tied to the old ID do not carry over. The sandbox definitions are read only from
the encrypted backup and are never stored in the API database; the `sandboxes` field
holds only workspace, name, and state.

AgentRuntimes that reference the restored gateway are outside this requirement: they
are desired state declared by their owner, and they resume as declared (GTW-BKP-11),
so they may create their own sandboxes.

#### Scenario: GTW-BKP-13.01 -- Sandboxes are listed, not started

- GIVEN a gateway with two sandboxes when it was backed up
- WHEN the gateway is restored with `rebuild_sandboxes` `none`
- THEN the restore SHALL list both in `sandboxes` with `rebuild_state` `pending`
- AND neither SHALL exist as a running sandbox on the restored gateway

#### Scenario: GTW-BKP-13.02 -- An administrator rebuilds one sandbox

- GIVEN a `Succeeded` restore that lists sandbox `dev/agent-1` as `pending`
- WHEN a `platform:admin` requests a rebuild of `dev/agent-1`
- THEN the gateway SHALL have a sandbox `agent-1` in workspace `dev` with the backed-up spec
- AND the restore SHALL show `dev/agent-1` as `rebuilt`

---

### Requirement: GTW-BKP-14 -- Checks After Restore

After GTW-BKP-12 and the sandbox listing of GTW-BKP-13, the destination controller SHALL set `Checking`
and record each check in `checks`:

| Check | Passes when |
|---|---|
| `deployed` | The gateway's `GatewayDeployed` condition is `True` |
| `healthy` | The gateway's health check passes (`openshell-gateway-health.spec.md`) |
| `database` | The row count of each table, counted in the transaction that loads the rows (GTW-BKP-11 step 3), equals the count in the backup. The count is taken there because the gateway may change its own rows once it runs |
| `gateway-clients` | The gateway client and, when the destination has a console host, the console client exist with the client IDs derived from the gateway ID. Normal provisioning has created the console client by the time the gateway is ready, so this is a lookup |
| `provider-secrets` | The backup agent wrote exactly the manifest's entry count |
| `service-accounts` | Every restored service account's client exists, its workspace grants were moved, and it is `ready` or `expired` (GTW-BKP-12) |
| `sandboxes-listed` | Every sandbox in the backup is listed in `sandboxes`; when `rebuild_sandboxes` is `none`, none of them has been created on the restored gateway |

The restore SHALL be `Succeeded` when every check passes, with
`provider_secrets_restored` `true`, and `Failed` naming the failed checks
otherwise. A check that does not pass within 15 minutes of the restore entering
`Checking` SHALL fail.

#### Scenario: GTW-BKP-14.01 -- All checks pass

- GIVEN a restored gateway that becomes healthy with matching row counts, clients, provider secrets, and service-account grants, with its sandboxes listed and none running
- WHEN the checks run
- THEN every check SHALL be recorded as passed
- AND the restore SHALL be `Succeeded` with `provider_secrets_restored` `true`

---

### Requirement: GTW-BKP-15 -- Deleting a Backup

Deleting a GatewayBackup SHALL soft-delete the record, and the controller of the
backup's cluster SHALL then delete the backup's objects from the backup store,
retrying until they are gone. It SHALL delete the manifest first and the other objects
only after the manifest is gone. After a restart the controller SHALL list its cluster's
deleted backups (gRPC `ListGatewayBackups` with `deleted_only`) and delete their
objects, so a backup deleted while it was down does not leave objects behind. A failed deletion SHALL be logged with the backup ID,
not hidden. When the backup's cluster is no longer registered, no controller receives
the delete; its objects SHALL then be removed by a platform administrator with the
[gateway backup runbook](../../docs/runbooks/gateway-backup-restore.md). The API server SHALL refuse the delete while a GatewayRestore of that
backup is in a non-terminal phase or has a sandbox in `rebuild_state` `requested` or
`rebuilding`. Deleting a GatewayRestore SHALL be allowed only in a terminal phase with
no sandbox `requested` or `rebuilding`, and SHALL soft-delete the record only. The
API server SHALL refuse with `409 Conflict` to delete a `Failed` restore with
`holds_gateway` `true` that is the newest restore of a live gateway: it holds the
gateway (GTW-BKP-11), so it can be deleted only after the gateway is.

#### Scenario: GTW-BKP-15.01 -- Backup in use by a restore cannot be deleted

- GIVEN a GatewayRestore of backup X in phase `Restoring`
- WHEN a `platform:admin` deletes X
- THEN the API server SHALL refuse with 409

#### Scenario: GTW-BKP-15.02 -- A backup deleted while its controller was down is cleaned up

- GIVEN a `Succeeded` GatewayBackup of cluster A whose record is deleted while A's controller is stopped
- WHEN A's controller starts
- THEN it SHALL delete the backup's objects from the backup store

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
| Rebuild restored sandboxes | `hsctl rebuild gatewayRestore <id> --sandbox <workspace>/<name>` (repeatable) or `--all` |

`rebuild` is a hand-written command (like `apply` and `revoke`) that calls the rebuild
action of GTW-BKP-13.

#### Scenario: GTW-BKP-17.01 -- Restore to a named cluster from the command line

- GIVEN a `platform:admin` logged in with `hsctl`
- WHEN the administrator runs `hsctl create gatewayRestore --backup-id X --target-cluster hyp0-spoke2`
- THEN a GatewayRestore SHALL be created with `target_cluster` `hyp0-spoke2`

---

### Requirement: GTW-BKP-18 -- Local and End-to-End Coverage

The local Kind environment SHALL run an S3-compatible object store and configure
every controller with it, with `secret` KEKs, and with the capability label
`purpose/gateway-backup`; its gateway-provider Vault SHALL carry the
`openshell-gateway-backup` role, and its cluster SHALL run the backup agent admission
policy, so backup and restore run there
through the same code paths as on IBM Cloud. The end-to-end suite SHALL cover:
backup, delete, and restore onto the source cluster; restore onto a second cluster
with `target_cluster`; provider secrets and a service account working after
restore; the gateway and console clients recreated under their derived client
IDs, and the gateway's owners using it after restore; rejection of a corrupted backup without change; and denial for a caller
without `platform:admin`.

#### Scenario: GTW-BKP-18.01 -- Backup and restore round trip in end-to-end

- GIVEN a gateway with data in its database, a provider secret, a service account in a workspace, and a role binding
- WHEN the suite backs it up, deletes it, waits for finalization, and restores it
- THEN the restore SHALL be `Succeeded`
- AND the database rows, role binding, and provider secret SHALL equal those before the backup
- AND the gateway SHALL have a new JWT `kid`
- AND the service account SHALL be able to use its workspace with its original client ID and secret
- AND the gateway and console clients SHALL exist under the client IDs derived from the gateway ID, and the gateway's owners SHALL use the gateway with their restored roles

## Configuration Reference

See GTW-BKP-04 and GTW-BKP-06.

## Design Decisions

| Decision | Rationale |
|---|---|
| Two API kinds, not imperative endpoints | Each operation is long-running and must survive restarts; a record gives status, history, audit, RBAC, and `hsctl` support through the existing kind pipeline |
| The owning controller backs up; the destination controller restores | Each controller already holds its cluster's gateway database admin credential and Keycloak admin access; no new standing credential is added |
| Provider secrets move through an in-namespace backup agent with its own root key | Only a gateway's own namespace can read its Vault mount. Running the copy inside that namespace keeps Vault's per-namespace isolation, an admission policy keeps the agent identity to the controller, and a separate root key keeps every control-plane identity from decrypting provider secrets. It needs no OpenShell change |
| Pre-signed URLs for the agent | The agent can write or read exactly one object for a few minutes and holds no bucket credential |
| Restore keeps the original gateway ID | The namespace, Vault mount name, client IDs, and RoleBindings follow from the ID |
| Gateway and console Keycloak clients are not backed up | Their client IDs derive from the gateway ID, the gateway client is public and has no secret, and only Secret `openshell-console-oauth2` in the gateway namespace holds the console secret. The restore creates the gateway client before the service-account clients because service-account provisioning grants each account the gateway client's roles; the console client and its new secret come from normal provisioning, as for a new gateway; users' client roles come back from the undeleted RoleBindings through the OIDC Role Bridge. Service-account clients stay in the backup because callers outside the gateway hold their client IDs and secrets |
| Restore only after deletion is finalized, then check for leftovers | Two live gateways cannot share an ID. Finalization guarantees the database is dropped, but a namespace or a Keycloak client can pass to a recovery path (GTW-DEL-06), so verification checks that none is left |
| Service-account grants are moved to the new subject | Keycloak assigns a new service-account user to a recreated client; moving the grants through the gateway's workspace API keeps callers working without rewriting OpenShell data |
| Sandboxes are rebuilt through the gateway API, on request | OpenShell does not recreate a stored sandbox's missing compute, and has no stopped create. Rebuilding through its public create API from the backed-up definition needs no OpenShell change and no rewrite of OpenShell data, and making it an explicit request keeps agents from repeating actions they already took |
| Backup-store eligibility by `purpose/gateway-backup` | Placement selects clusters by capability; only clusters with a backup store can restore, and the label works the same on IBM and in Kind |
| Provisioning is held during the restore steps | Normal provisioning would otherwise create an empty database or new client secrets before the restored ones exist |
| The JWT signing key is not backed up | A restored gateway gets a new key from OpenShell's certificate generator, because every token the gateway signs is short-lived (an hour at most, from the chart's `server.sandboxJwt.ttlSecs: 3600`, rendered as `ttl_secs`; a change to that default must be reviewed against this decision) and is minted again with the current key, and nothing in the gateway database or Vault is encrypted or signed with it |
| Envelope encryption with Key Protect and trusted profiles | Only wrapped data keys are stored, and no API key is stored on the cluster |
| Restore within one hub | A hub's API database and Keycloak realm hold the gateway's record and clients; crossing hubs would move both |
