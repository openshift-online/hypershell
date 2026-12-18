# Application verifier qualification for hyp0

Use this procedure for OSG-SVCX-31 at each promotion. Run it separately
for hyp0 and hyp0-spoke1 on IBM 00, hyp0-spoke0 on AWS 00, and hyp0-spoke2
on IBM 04. Stop if the target, promoted release lock or Argo revision
differs from the approved change. No other installation is in scope.

## Read-only observation

Use a short-lived OpenShift session and an explicit context. Obtain the
expected OpenShift cluster ID from trusted cluster inventory and the two
image references from the promoted release lock. Use the full registry path
and digest of each image. Check the controller promotion and the independent
verifier pin separately. Confirm Argo reports the approved revision synced
and healthy and the release analysis has succeeded.

Use two existing, disposable HTTPS canaries on one managed gateway, one in
the default workspace and the other in a different workspace. Choose
distinct supervisor pod names. The public canary must return 200 on GET /
and the protected canary must redirect an anonymous GET / to sign-in.
Use their 16-character host labels. Never make an existing private service
public for this check. Canary provisioning requires separate authorization.

The observer needs Python 3, oc, curl with HTTP/2, TLS 1.3 and X25519MLKEM768,
permission to read cluster and workload metadata and controller logs, and
permission to impersonate the two service accounts and their groups for
access reviews. The script performs reads and access reviews. It does not
change resources, use a pod tunnel or retrieve Secret objects. It discards
response bodies and omits raw command output and logs from the report.

```sh
python3 scripts/qualify_apps_verifier.py \
  --context "$CONTEXT" --cluster-id "$CLUSTER_ID" --installation "$INSTALLATION" \
  --phase shadow --controller-image "$CONTROLLER_IMAGE" --verifier-image "$VERIFIER_IMAGE" \
  --supervisor "$DEFAULT_WORKSPACE_NAMESPACE/$FIRST_POD" \
  --supervisor "$OTHER_WORKSPACE_NAMESPACE/$SECOND_POD" \
  --protected "$PROTECTED_LABEL" --public "$PUBLIC_LABEL" --seconds 390
```

Record the time, phase, target, release revision, replica range, HTTP/2
sample count and failure count. Keep the canaries active through all phases.

1. In `stage`, verify the Gateway remains ready and each replica has the
   expected verifier container, projected material, token mask and digest.
   Confirm the inventory deployment and all certificates are ready.
2. In `shadow`, allow at least six minutes for scheduled listener probes.
   Require positive matching evidence for both supervisors and every
   current ready replica. Any mismatch, missing comparison, unconfirmed
   client policy, missing backend or probe error blocks promotion.
3. In `enforce`, repeat the observation and check OpenShift audit records
   over the full window for the controller service account. Require zero
   GET or CREATE requests to pods/portforward in the ingress and workspace
   namespaces. Record only the count and time range. Existing rollback
   grants may still be present during this phase.
4. In `retired`, require effective denial of GET and CREATE on
   pods/portforward across ingress and every managed workspace. Require
   denial of bind on the obsolete probe role, its removal, continued
   EndpointSlice writes in the canary gateway and the scoped endpoint
   binding authority. Repeat the audit query and verify the promoted
   controller no longer contains either forwarding path.

The script samples availability and checks deployment state. It cannot
prove uninterrupted streams, successful interactive login, absence of
API calls, or the precise time a mounted certificate became available.
Record the following checks separately before declaring qualification.

## Investigate a shadow mismatch

Keep the entire failed window as a failed result. A later match cannot
clear it. Check the controller and verifier digests, installation namespace,
application domain and replica identities before a new qualification.

Both paths read the same four resource groups from the local Envoy admin
API. They read listeners, clusters, routes and active secret names separately.
A configuration update can occur between reads. The sidecar also checks
workload identities before and after its inspection.

For each mismatch compare the two client policy results and the counts of
routes and upstreams found on only one side. Equal totals can hide different
members. Elapsed milliseconds include transport and identity checks. They do
not identify a configuration revision or establish which read ran first.
Check the timing against route and backend changes. A repeated difference
with no concurrent changes warrants investigation of the installation scope
and parser versions. A comparison error reports which read failed without
printing any response. The first successful comparison after a failure
is logged immediately. Do not attach raw logs or configuration dumps.

## Separately authorized tests

Obtain explicit approval for each intrusive operation and its rollback
scope. Run mutations through the approved deployment process. The observer
options below only watch the result. Keep the second IBM 00 installation
under simultaneous observation during any shared ingress change.

- Keep a signed-in protected request and an established WebSocket active on
  the canary. Verify the correct supervisor receives traffic, the browser
  sees only its host cookie, and the service receives no login credentials.
  Verify the public canary receives no identity headers. Confirm normal
  ingress, health checks and metrics remain reachable.
- During approved canary load, use `--expect-scale up`, then
  `--expect-scale down` during cooldown. Extend `--seconds` past the HPA
  stabilization window. Never set replicas on the managed Deployment.
  Record HPA desired and actual replicas, CPU and memory before and after,
  restart counts, drain duration and any failed requests or dropped streams.
  Confirm a rolling update and a terminating replica fail closed and recover.
  A missed sample or interrupted request requires investigation.
- Use `--expect-rotation apps-verifier-client`, then repeat separately
  for `apps-verifier`, `apps-inventory` and `apps-verifier-root`. Wait for
  the observer to start before the approved renewal. For a CA change,
  distribute both public trust roots first, verify overlap, reissue every
  dependent leaf, check both installations and then retire the old root.
  Stop if the new root cannot be prepublished. Require increased certificate
  revision, unchanged pod and container identities, successful reload events,
  continuous canary traffic and fresh verification. Independently compare
  public leaf fingerprints and verify reload within 30 seconds of use after
  mount projection. Confirm old and expired credentials are rejected.
- On an isolated test installation, reject missing, wrong-installation,
  stale and classical-only client handshakes and attempts to change
  supervisor identity or destination. Deny network access to the verifier
  from an unrelated pod. Interrupt verification, verify no new route
  attaches and verify existing streams stop by the original confirmation
  deadline. Restore access and require fresh evidence before recovery.
- Promote an unrelated controller-only release in the normal release train.
  Verify the release fingerprint, verifier digest and Gateway pod template
  are unchanged. A verifier input or security rebuild change requires new
  provenance and a new verification pass.

If any gate fails, stop promotion. Revert through the deployment repository
to the previous qualified bundle and phase, including compatible certificates
and admission policies. After retirement, reintroducing pod streaming needs
a separately approved privilege change. Never restore legacy sandbox
routing or relax authorization or TLS to recover service.

### Replica-local authorization

Run the same qualification command with `--phase local` after the separate
local authorization promotion. This phase keeps all retired permission
checks. It also checks the live controller flag, the installation's exact
loopback destination, the two gRPC filters and trailer monitoring. No Service
may expose the verifier, authorization loopback port or Envoy admin port.
The Kubernetes filter object records desired configuration. Require fresh
active replica inspection and successful authenticated traffic as well.

Use a sustained canary in each mode. Compare request volume with controller
RPCs and Kubernetes reads. There must be zero per-request authorization
calls to the controller. Stop policy updates on an isolated replica and
check that the backend stops receiving WebSocket data before the authorization
deadline. Reconnect and verify recovery. Rotate the Envoy client leaf and
confirm a reused connection is retired while the other installation's
connection stays up. Check both application domains on IBM 00.

To reproduce the local data path without cluster writes, run from
`components/control-plane` with a trusted Envoy 1.37.4 executable.

```sh
HYPERSHELL_TEST_ENVOY=/path/to/envoy go test -race -count=1 -v -run TestEnvoyLocalAuthorization ./internal/appsverifier
```

The test substitutes inventory for real Kubernetes ownership checks. It
cannot establish OpenShift readiness or qualify live access grants.
