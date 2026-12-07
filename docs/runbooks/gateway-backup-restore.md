# Runbook: gateway backup and restore

Operator procedures for manual gateway backups and restores. Only a caller with
`platform:admin` can do these procedures.

The spec is [`gateway-backup-restore.spec.md`](../../specs/platform/gateway-backup-restore.spec.md).

Contents:

1. [Before you start](#before-you-start)
2. [Taking a backup](#taking-a-backup)
3. [Restoring a gateway](#restoring-a-gateway)
4. [Rebuilding sandboxes](#rebuilding-sandboxes)
5. [Deleting backups and restores](#deleting-backups-and-restores)
6. [Removing the objects of a backup whose cluster is unregistered](#removing-the-objects-of-a-backup-whose-cluster-is-unregistered)
7. [Verifying the access scope after the first apply](#verifying-the-access-scope-after-the-first-apply)
8. [Failure triage](#failure-triage)

## Before you start

- Log in with `hsctl` as a user that has `platform:admin`.
- Make sure the gateway's cluster has a backup store. A cluster with a backup store
  advertises the capability `purpose/gateway-backup`:
  ```sh
  hsctl list managedClusters --columns id,name,capabilities
  ```
- Backup works only for a gateway whose credential driver is Vault (the default).

## Taking a backup

1. Find the gateway ID:
   ```sh
   hsctl list gateways
   ```
2. Create the backup:
   ```sh
   hsctl create gatewayBackup --gateway-id <gateway-id>
   ```
   The API server refuses a gateway that does not exist, is deleted, or has no
   cluster. The error names the reason.
3. Follow the backup until its phase is `Succeeded` or `Failed`:
   ```sh
   hsctl get gatewayBackup <backup-id>
   ```
   The phases are `Pending`, `Running`, and then `Succeeded` or `Failed`.
4. When the phase is `Succeeded`, the `manifest` field shows the items, their sizes,
   and their digests. The `provider-secrets` item shows `entry_count`, the number of
   provider secrets in the backup.

A backup is complete only when its manifest exists. If the phase is `Failed`, the
controller deleted the objects it wrote. The message names the failed step. Refer to
[Failure triage](#failure-triage).

## Restoring a gateway

You can restore a backup only when all of these conditions are true:

- The backup is `Succeeded`.
- The gateway of the backup is deleted, and its deletion is finalized.
- No other restore of the same gateway is in progress.

The restored gateway keeps its gateway ID, namespace, gateway and console
Keycloak client IDs, service-account credentials, and provider secrets. It gets
a new JWT signing key: the backup does not hold the key, because every token the
gateway signs is short-lived and is minted again with the new key.

The backup does not hold the gateway and console Keycloak clients either: their
client IDs derive from the gateway ID. The restore creates the gateway client
before it recreates the service-account clients, which need the gateway
client's roles. Normal provisioning then creates the console client with a new
secret, as for a new gateway. Users get their gateway roles back from their
restored role bindings a short time after the gateway is provisioned.

1. Delete the gateway, if it still exists. Wait until its deletion is finalized. The
   restore create returns `409 Conflict` while the deletion is not finalized.
2. Create the restore. Use one of these commands:
   - Restore onto a cluster that the API server selects from the backup's placement:
     ```sh
     hsctl create gatewayRestore --backup-id <backup-id>
     ```
   - Restore onto a named cluster of the same hub:
     ```sh
     hsctl create gatewayRestore --backup-id <backup-id> --target-cluster <cluster-name>
     ```
   - Rebuild all backed-up sandboxes when the restore succeeds: add
     `--rebuild-sandboxes all`. The default is `none`.

   The selected cluster must advertise `purpose/gateway-backup` and must have a
   connected control plane. If no cluster is eligible, the API server refuses the
   request and names the selector.
3. Follow the restore:
   ```sh
   hsctl get gatewayRestore <restore-id>
   ```
   The phases are `Pending`, `Verifying`, `Restoring`, `Checking`, and then
   `Succeeded` or `Failed`.
   - In `Restoring`, `completed_steps` shows how many of the 5 restore steps are
     complete: namespace, Vault mount and provider secrets, database,
     gateway Keycloak client, and service accounts.
   - In `Checking`, the checks must pass within 15 minutes of
     `checking_started_at`.
4. When the phase is `Succeeded`, examine `checks`. Every check must show
   `passed: true`. `provider_secrets_restored` must be `true`.

A restored service account gets a new subject from Keycloak. The controller moves
the account's workspace grants to the new subject. The `service-accounts` check shows
the number of grants it moved.

## Rebuilding sandboxes

A restore brings back sandbox definitions, not running sandboxes. The restore lists
each backed-up sandbox in `sandboxes` with `rebuild_state` `pending`. No sandbox
starts until you request it.

1. Make sure that the restore is `Succeeded`.
2. Request a rebuild. Use one of these commands:
   - Rebuild named sandboxes (you can repeat `--sandbox`):
     ```sh
     hsctl rebuild gatewayRestore <restore-id> --sandbox <workspace>/<name>
     ```
   - Rebuild every sandbox that is `pending` or `failed`:
     ```sh
     hsctl rebuild gatewayRestore <restore-id> --all
     ```
3. Follow the rebuild with `hsctl get gatewayRestore <restore-id>`. Each requested
   entry goes to `rebuilding`, and then to `rebuilt` or `failed`.

A rebuilt sandbox starts when it is created. It has a new sandbox ID. Sessions and
history of the old sandbox do not carry over. If the backup was deleted, the rebuild
fails with the message `backup deleted`. To retry a `failed` entry, request it again.

## Deleting backups and restores

- Delete a backup:
  ```sh
  hsctl delete gatewayBackup <backup-id>
  ```
  The controller of the backup's cluster then deletes the stored objects. It retries
  until they are gone. The API server refuses the delete (`409`) while a restore of
  the backup is in progress or has a sandbox `requested` or `rebuilding`.
- Delete a restore:
  ```sh
  hsctl delete gatewayRestore <restore-id>
  ```
  You can delete only a `Succeeded` or `Failed` restore with no sandbox `requested`
  or `rebuilding`. The API server also refuses (`409`) to delete a `Failed` restore
  with `holds_gateway` `true` while its gateway is live. Delete the gateway first.

## Removing the objects of a backup whose cluster is unregistered

When the backup's cluster is no longer registered, no controller deletes the objects
of a deleted backup (GTW-BKP-15). Remove them by hand.

1. Record the gateway ID and the backup ID:
   ```sh
   hsctl get gatewayBackup <backup-id>
   ```
2. Delete the record, if it is not deleted yet:
   ```sh
   hsctl delete gatewayBackup <backup-id>
   ```
3. Get the HMAC credentials of the backup bucket (Secret `hypershell-backup-store`,
   files `access_key_id` and `secret_access_key`). Get the bucket name and the
   endpoint from `HYPERSHELL_BACKUP_STORE_BUCKET` and
   `HYPERSHELL_BACKUP_STORE_ENDPOINT` of a controller of the same hub.
4. List the objects of the backup. All of them are under one prefix:
   ```sh
   aws --endpoint-url <endpoint> s3 ls s3://<bucket>/gateways/<gateway-id>/<backup-id>/ --recursive
   ```
5. Delete the manifest first, so that a partial deletion never leaves a complete
   backup:
   ```sh
   aws --endpoint-url <endpoint> s3 rm s3://<bucket>/gateways/<gateway-id>/<backup-id>/manifest.json
   ```
6. Delete the items:
   ```sh
   aws --endpoint-url <endpoint> s3 rm s3://<bucket>/gateways/<gateway-id>/<backup-id>/ --recursive
   ```
7. Do step 4 again. The list must be empty.

Do not change the objects of a backup that you want to keep. Every item is bound to
its gateway, backup, and item name. A changed, moved, or renamed object fails
verification.

## Verifying the access scope after the first apply

Do these checks after you apply the backup store configuration
(`hypershell-gitops` `specs/gateway-backup-store.spec.md`) to an environment for the
first time.

1. **The bucket credential.** The HMAC credentials in `hypershell-backup-store`
   belong to a service ID. Make sure that the service ID has access only to the
   backup bucket:
   ```sh
   ibmcloud iam service-policies <service-id>
   ```
   Each policy must name the backup bucket's Cloud Object Storage instance and
   bucket. A policy on the whole account or on all instances is too wide.
2. **The controller trusted profile.** Make sure that
   `HYPERSHELL_BACKUP_CONTROLLER_PROFILE_ID` can use only the controller root key
   (`HYPERSHELL_BACKUP_KEYPROTECT_KEY_ID`):
   ```sh
   ibmcloud iam trusted-profile-policies <controller-profile-id>
   ```
3. **The agent trusted profile.** Make sure that
   `HYPERSHELL_BACKUP_AGENT_PROFILE_ID` can use only the agent root key
   (`HYPERSHELL_BACKUP_AGENT_KEYPROTECT_KEY_ID`). No controller identity may use the
   agent root key (GTW-BKP-06.02):
   ```sh
   ibmcloud iam trusted-profile-policies <agent-profile-id>
   ```
4. **An end-to-end test.** Back up a test gateway that has one provider secret.
   Delete the gateway, wait until its deletion is finalized, and restore it. The
   restore must be `Succeeded`, and every check must pass.

## Failure triage

The `message` field of the record names the failed step or check. It never contains
secret material. The controller also writes a structured log event at each phase
change: `gateway_backup.<phase>`, `gateway_restore.<phase>`, and
`gateway_backup_agent.<mode>`. Each event has the record ID, the gateway ID, the
cluster, `created_by`, and the outcome. Search the controller log for the record ID.

### Backup failures

| Message | Cause | Action |
|---|---|---|
| `backup store not configured on cluster <name>` | The gateway's controller has no backup store. | Configure the backup store on that cluster, then create a new backup. |
| `gateway deleted during backup` | The gateway was deleted while the backup ran. | Nothing to do. The controller deleted the written objects. |
| `backup failed at provider-secrets: the gateway uses credential driver "<driver>"; ...` | The gateway does not use Vault. | Backup does not support this gateway. |
| `backup failed at database: the gateway database holds objects a backup cannot copy: ...` | Schema `public` of `gw_<gateway-id>` has an object that the dump cannot copy, for example a view, a function, a trigger, or an enum type. The message names each object. | Do not back up this gateway until the object is removed. Report the object to the OpenShell owners. |
| `backup failed at provider-secrets: backup agent backup failed at check "<check>": ...` | The backup agent Job failed. `vault login` means the Vault role `openshell-gateway-backup` refused the agent. `upload` means the pre-signed upload failed. `wrap data key` means the agent root key refused the wrap. | Examine the agent's Job events in the gateway namespace and the Vault role. Then create a new backup. |
| `backup failed at upload: ...` or `backup failed at manifest: ...` | The backup store or the KEK refused a write or a wrap. | Examine the bucket credential and the KEK settings (GTW-BKP-04). Then create a new backup. |
| `...; deleting the objects already written failed: ...` | The cleanup after a failure did not finish. | Remove the objects by hand. Refer to [Removing the objects of a backup whose cluster is unregistered](#removing-the-objects-of-a-backup-whose-cluster-is-unregistered), steps 4 to 7. |

### Restore failures before any change

A message that starts with `verification failed:` means that the controller changed
nothing. The gateway stays deleted.

| Check in the message | Cause | Action |
|---|---|---|
| `manifest: incomplete backup: the manifest does not exist` | The backup has no manifest. | Use another backup. |
| `manifest: unsupported format_version` | The backup was written by a release that this controller cannot read. Format version 1 backups, which held the JWT signing key, and format version 2 backups, which held the gateway and console Keycloak clients, are not supported. | Restore with a controller of a matching release, or take a new backup. |
| `storage key of item <item>` | The manifest points at an object of another gateway, backup, or item. | Treat the bucket as tampered with. Use another backup. |
| `object of item <item>`, `ciphertext of item <item>` | An object is missing or its size or digest is wrong. | Treat the object as corrupted. Use another backup. |
| `unwrap data key of item <item>`, `decrypt of item <item>` | The KEK cannot open the item, or the item belongs to another context. | Make sure that the controller uses the same root keys as the cluster that took the backup. Otherwise use another backup. |
| `OpenShell migration` | The backup is newer than the OpenShell release of the destination. | Restore onto a cluster with a newer release. |
| `leftover` | A namespace, a Vault mount, a database, or a Keycloak client of the gateway still exists on the destination. The message names it. | Remove the leftover, then create a new restore. |

### Restore failures after reactivation

A message that starts with `restore failed at <step>:` means the gateway is live
again but held. `holds_gateway` is `true`. Gateway provisioning stays held, and the
restored service accounts are in `error`.

1. Read the step and the cause in the message. A transient error (network, HTTP 5xx,
   an unavailable API) was retried for up to 5 minutes before the restore failed.
2. Correct the cause.
3. Delete the gateway, and wait until its deletion is finalized.
4. Delete the failed restore.
5. Create a new restore of the same backup.

### Checks that fail

A message that starts with `restore checks failed:` names the checks that did not
pass within 15 minutes. Examine the `detail` of each check in `checks`:

| Check | What to examine |
|---|---|
| `deployed`, `healthy` | The gateway's `GatewayDeployed` condition and its health. |
| `gateway-clients` | The gateway client and, when the cluster deploys a console, the console client in the Keycloak realm. The detail names a missing client. A missing console client means gateway provisioning did not finish: examine the gateway's `IdentityProviderReady` and `GatewayDeployed` conditions and the controller log. |
| `service-accounts` | Each restored account's client and its workspace grants. |
| `sandboxes-listed` | The `sandboxes` list, and running sandboxes on the gateway when `rebuild_sandboxes` is `none`. |
