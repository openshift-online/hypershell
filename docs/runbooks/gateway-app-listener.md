# Runbook: supervisor application listener

Operator procedure for the OpenShell supervisor application listener: how to turn
it on, what the control plane creates for it, how to check it works, and how to
handle certificate renewal.

The spec is
[`openshell-gateway-app-listener.spec.md`](../../specs/platform/openshell-gateway-app-listener.spec.md).
The shared Gateway, its wildcard certificate and its DNS record are separate
infrastructure (`/cloud-hub-ingress-bootstrap`).

Contents:

1. [What the control plane creates](#what-the-control-plane-creates)
2. [Enable it](#enable-it)
3. [Verify it](#verify-it)
4. [Certificate renewal restarts the supervisor Pod](#certificate-renewal-restarts-the-supervisor-pod)
5. [Disable it](#disable-it)
6. [Known limitation: managed and operator workspace modes](#known-limitation-managed-and-operator-workspace-modes)

## What the control plane creates

With `HYPERSHELL_APP_LISTENER_ENABLED=true`, every gateway the control plane
provisions or upgrades gets, in its own namespace:

| Object | Name | Purpose |
| --- | --- | --- |
| Chart value | `[openshell.supervisor.app_listener]` = `enabled`, `port = 9443`, `base_url = https://<base domain>` | the listener's runtime settings |
| Chart value | `[openshell.drivers.kubernetes.sandbox_runtime.app_listener]` = `tls_secret_name` | the Secret the driver mounts into the supervisor owning a sandbox |
| cert-manager `Certificate` | `openshell-app-tls` | issues the listener certificate from the gateway's own CA (`openshell-gateway-ca-issuer`) with the single-level wildcard `*.<base domain>` |
| `Secret` (issued) | `openshell-app-tls` | the PEM pair the supervisor serves |
| `NetworkPolicy` | `openshell-gateway-app-ingress` | admits the Gateway's namespace to supervisor Pods on TCP 9443 |

The NetworkPolicy is additive. The Kubernetes driver's per-sandbox deny-all
policy stays in force, and without this allowance every route to the listener
fails with a connection timeout.

The chart renders neither the Certificate nor the NetworkPolicy, and it does not
create the Secret. That is the control plane's job.

## Enable it

The listener is off by default and its base domain comes from the shared
Gateway's wildcard domain.

1. **Set the switch on the controller.** Add
   `HYPERSHELL_APP_LISTENER_ENABLED: "true"` to the controller Deployment and
   confirm `GATEWAY_API_BASE_DOMAIN` holds the shared Gateway's wildcard base
   domain (for example `apps.example.com`, not `gw-<namespace>.apps.example.com`).
   An enabled listener with no base domain fails the gateway reconcile closed
   and says so in the `GatewayDeployed` condition.

2. **Roll the gateways that should get it.** A control-plane rollout alone does
   not upgrade a converged gateway; that is deliberate (OSG-HELM-01.08). New
   gateways pick the listener up at provisioning. To roll an existing gateway,
   set its `target_bundle` to the bundle the new controller runs
   (OSG-HELM-01.07), or change its spec so its generation advances.

3. **Wait for the Certificate to issue.** The provisioning pass waits up to a
   minute for `openshell-app-tls`, and reports a failure naming the Certificate
   and cert-manager if it does not appear.

## Verify it

```sh
# The Certificate exists and is ready.
kubectl -n <gateway-namespace> get certificate openshell-app-tls -o wide

# Its SANs are exactly the single-level wildcard, issued by the gateway CA.
kubectl -n <gateway-namespace> get certificate openshell-app-tls \
  -o jsonpath='{.spec.dnsNames}{"\n"}{.spec.issuerRef.name}{"\n"}'

# The Secret the driver mounts exists.
kubectl -n <gateway-namespace> get secret openshell-app-tls

# The ingress allowance exists and names the Gateway's namespace and port 9443.
kubectl -n <gateway-namespace> get networkpolicy openshell-gateway-app-ingress -o yaml

# A supervisor Pod that owns a sandbox serves the listener.
kubectl -n <gateway-namespace> get pod -l openshell.ai/boundary-role=supervisor \
  -o jsonpath='{range .items[*]}{.metadata.name}{" "}{.status.podIP}{" "}{.spec.containers[0].env[?(@.name=="OPENSHELL_APP_LISTEN_ADDRESS")].value}{"\n"}{end}'
```

The listener only exists once a supervisor Pod is running for a sandbox; a
gateway with no sandboxes has the Certificate and the policy but nothing
listening yet.

## Certificate renewal restarts the supervisor Pod

cert-manager renews `openshell-app-tls` like any other Certificate. The
supervisor does **not** reload it: it reads the certificate and key once, when it
binds the listener (`v0.1.11-rhaiv.1`, upstream NVIDIA/OpenShell#5994). Replacing
the Secret's contents therefore changes nothing until the supervisor Pod
restarts. This differs from the gateway's own server certificate, which is
reloaded without a restart (OSG-ROT-03).

**Procedure.**

1. Confirm the Secret carries the new material (the certificate's `notAfter` has
   moved past the previous value):
   ```sh
   kubectl -n <gateway-namespace> get secret openshell-app-tls \
     -o jsonpath='{.data.tls\.crt}' | base64 -d | openssl x509 -noout -dates
   ```
2. Restart the supervisor that serves the traffic. Restart the sandbox rather
   than deleting the supervisor Pod: deleting the Pod alone leaves the sandbox
   `Stopped` and recreates nothing.
   ```sh
   openshell --gateway-endpoint <endpoint> sandbox stop <sandbox>
   openshell --gateway-endpoint <endpoint> sandbox start <sandbox>
   ```
3. Expect the supervisor Pod's IP to change. Any route pointing at the old Pod
   IP hangs, rather than failing fast, until its endpoint is refreshed; check the
   route's endpoint slice has followed the new Pod before calling it recovered.

Until that slice lands, an operator renewing a certificate by hand repeats steps
2 and 3 for every sandbox whose traffic depends on it.

## Disable it

1. Set `HYPERSHELL_APP_LISTENER_ENABLED: "false"` on the controller.
2. Roll the gateways (as in Enable, step 2). Each pass removes the
   `openshell-app-tls` Certificate and the `openshell-gateway-app-ingress`
   policy, and stops rendering the listener values.
3. Existing supervisor Pods keep the listener they started with until they
   restart; the next sandbox stop/start brings up a supervisor without it.

## Known limitation: managed and operator workspace modes

In `shared` workspace mode, which is the platform default, every sandbox and its
supervisor run in the gateway's namespace, so the policy above covers them.

In `managed` and `operator` workspace modes the driver places supervisor Pods in
per-workspace namespaces. A gateway-scoped NetworkPolicy cannot cover them, so
the reconciler logs that gap when it enables the listener for such a gateway, and
routes to those supervisors are not reachable until the ingress reconcile (the
same issue, later slice) adds the equivalent policy in each workspace namespace.
Do not rely on the listener for managed or operator gateways yet.
