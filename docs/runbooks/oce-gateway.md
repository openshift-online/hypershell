# Runbook: an OCE-ready gateway

Operator procedure for giving OpenClaw Enterprise (OCE) a HyperShell gateway its
sandboxes can run on. OCE's own requirement is one setting on the control plane
(`GATEWAY_ALLOWED_POD_LABELS`) plus a gateway it can reach; without the setting,
the first sandbox create fails with `SANDBOX_POD_LABELS_NOT_PERMITTED`.

The requirements are
[`openshell-gateway.spec.md`](../../specs/platform/openshell-gateway.spec.md)
(OSG-CORE-21) and
[`gateway-operator-workspaces.spec.md`](../../specs/platform/gateway-operator-workspaces.spec.md)
(OSG-OPWS, operator mode only).

Contents:

1. [What the gateway must allow](#what-the-gateway-must-allow)
2. [Path A: a managed gateway](#path-a-a-managed-gateway)
3. [Path B: an operator gateway (removed from OCE)](#path-b-an-operator-gateway-removed-from-oce)
4. [Changing the list on a deployment that already runs gateways](#changing-the-list-on-a-deployment-that-already-runs-gateways)
5. [In-place sandbox updates](#in-place-sandbox-updates)
6. [Verifying a gateway](#verifying-a-gateway)

## What the gateway must allow

OCE labels the sandbox Pods it creates, so the gateway's Kubernetes driver must
carry an `allowed_pod_labels` list containing OCE's labels. OCE's own driver
documentation names exactly three:

```text
openclaw.dev/*,app.kubernetes.io/name,app.kubernetes.io/managed-by
```

HyperShell has one deployment-wide source for that value,
`GATEWAY_ALLOWED_POD_LABELS`, read by the controller
([`config.go`](../../components/control-plane/internal/config/config.go)) and
rendered as `allowed_pod_labels` under `[openshell.drivers.kubernetes]` in
`gateway.toml` for every workspace mode
([`values.go`](../../components/control-plane/internal/helm/values.go),
OSG-CORE-21). An `operator` gateway also renders the patterns in its
`GATEWAY_OPERATOR_WORKSPACE.allowedPodLabels`; the effective value is the union.

The grammar is a Kubernetes label key or a `<prefix>/*` pattern. A bare `*` is
rejected, duplicates collapse, and an invalid entry fails controller startup
naming `GATEWAY_ALLOWED_POD_LABELS` - it is never silently dropped.

Two consequences decide the rest of this runbook:

- **The value is deployment-wide.** Until a per-gateway `allowed_pod_labels`
  field exists ([#1215](https://github.com/openshift-online/hypershell/issues/1215),
  slice 3), granting it to OCE grants every gateway on the same control plane
  the same label patterns. Run OCE's gateways on a deployment whose other
  gateways may carry the same permissions.
- **A gateway reads the value at startup.** A running gateway does not see a
  controller restart; it sees a new render (a new gateway, or its own re-render).
  See [Changing the list](#changing-the-list-on-a-deployment-that-already-runs-gateways).

## Path A: a managed gateway

`managed` is the API default and the only mode OCE's OpenShell integration
supports. This path needs no RuntimeClass, no API feature flag and no operator
entitlement.

1. **Run a control plane that renders the setting** (OSG-CORE-21, merged in
   `186b32c6`). An older control-plane image ignores the variable, so check the
   controller's revision in the deployed environment's bundle rather than
   trusting a tag. The control plane must also add `*.openshell.localhost` to
   every gateway's server certificate: OCE reaches its agents as
   `<workspace>--<sandbox>.openshell.localhost` on the gateway's TLS port, and
   an older control plane adds that name only for operator gateways (the
   connection fails with "not in the cert's altnames"). A gateway created
   before that change gets the name only when its certificate is reissued:
   cert-manager reissues it on the next re-render, but the chart's certgen
   hook keeps an existing TLS Secret, so without cert-manager create a new
   gateway for OCE.

2. **Opt the environment into the label list.** Nothing in `deploy/base`,
   `deploy/kind`, `deploy/openshift`, `deploy/hub` or `deploy/gitops*` sets
   `GATEWAY_ALLOWED_POD_LABELS`: the value is a trust decision about what a
   gateway client may label its Pods with, so each environment opts in. Add the
   component to your environment overlay
   ([`deploy/components/oce-sandbox-pod-labels`](../../deploy/components/oce-sandbox-pod-labels/README.md)):

   ```yaml
   # kustomization.yaml of the environment overlay
   components:
     - <path to hypershell>/deploy/components/oce-sandbox-pod-labels
   ```

   Its committed default is OCE's list above. An environment that needs a
   different list patches the same variable after the component; the later
   strategic-merge patch wins:

   ```yaml
   patches:
     - patch: |
         apiVersion: apps/v1
         kind: Deployment
         metadata:
           name: hypershell-controller
           namespace: hypershell-system
         spec:
           template:
             spec:
               containers:
                 - name: controller
                   env:
                     - name: GATEWAY_ALLOWED_POD_LABELS
                       value: "openclaw.dev/*"
   ```

   Applying the rendered overlay restarts the controller (the pod template
   changed). Confirm the variable reached the pod before continuing:

   ```sh
   kubectl -n hypershell-system get deployment hypershell-controller \
     -o jsonpath='{.spec.template.spec.containers[0].env[?(@.name=="GATEWAY_ALLOWED_POD_LABELS")].value}'
   ```

3. **Create the gateway.** No workspace-mode flag, no entitlement:

   ```sh
   hsctl create gateway --name oce-gw --placement-selector <capability>
   ```

   `workspace_mode` defaults to `managed` and is immutable after create.

4. **Give OCE an identity on that gateway.** OCE creates its own Workspaces
   through the gateway API (`ensureNamespace` calls `createWorkspace`), and
   today only the admin tier has gateway-wide workspace creation, so use
   `openshell-admin` on a dedicated gateway:

   ```sh
   hsctl create serviceAccount --gateway-id <gateway id> --name oce \
     --role openshell-admin --output-file oce-service-account.json
   ```

   The client secret is written once, to that file, with mode `0600`. A
   narrower automation-identity grant is
   [#1215](https://github.com/openshift-online/hypershell/issues/1215) slice 5.

5. **Configure OCE to sign in as that service account.** OCE's OpenShell
   Backend authenticates with OIDC client credentials taken from the bundle
   (`token_endpoint`, `client_id`, `audience`; the `client_secret` goes in a
   Secret mounted through the OCE chart's `backend.openshell.oidcSecretName`).
   The sandbox driver takes no gateway-side settings:

   ```yaml
   backend:
     - id: openshell
       type: openshell
       configuration:
         endpoint: https://openshell-gateway.<gateway namespace>.svc:8080
         rootCertificatePath: /etc/openclaw/openshell/ca.crt
         auth:
           mode: oidcClientCredentials
           tokenUrl: <token_endpoint>
           clientId: <client_id>
           audience: <audience>
           clientSecretPath: /run/openclaw-development/openshell-client-secret
   drivers:
     sandbox:
       id: openshell-sandbox
       configuration:
         gateway: {}
   ```

   Mount one CA bundle (`backend.openshell.caSecretName`) that trusts both the
   gateway's server certificate and the token endpoint, and allow OCE's API and
   worker egress to both. OCE rejects the retired `integrationMode` setting and
   every operator-only setting. The local kind environment
   ([`deploy/oce-kind`](../../deploy/oce-kind/README.md)) is the worked example:
   `gateway-identity.sh` creates the service account and `render-oce.py`
   writes this configuration.

6. **Verify** the rendered configuration and then run one OCE sandbox. See
   [Verifying a gateway](#verifying-a-gateway).

## Path B: an operator gateway (removed from OCE)

OCE removed its `legacy` integration, the one that used an `operator`-mode
gateway, in openclaw/openclaw-enterprise#7824 (merged 2026-12-08). Current OCE
rejects `integrationMode`, `operatorNamespaceLabels` and the other operator-only
settings, and no longer creates the workspace ServiceAccount and RBAC an
operator gateway expects in each tenant namespace. Use Path A.

HyperShell's operator workspace mode (OSG-OPWS) is unchanged, and still off
unless `HYPERSHELL_ENABLE_OPERATOR_WORKSPACE_MODE=true`. No environment in this
repository enables it any more: the local kind OCE environment now runs a
`managed` gateway.

## Changing the list on a deployment that already runs gateways

The controller restart from step 2 changes nothing for a gateway that has
already converged: provisioning re-opens for that gateway only when its desired
state changes. Two ways to reach an existing gateway:

| Lever | What it restarts | When to use it |
| --- | --- | --- |
| `hsctl update gateway oce-gw --target-bundle <bundle>#<token>` | That one gateway: a full Helm upgrade, a new pod, one pre-upgrade certgen run | One gateway needs the change now (PLAT-DATA-33.05, "a new token reapplies the same bundle"). Use `current#<date>` to reapply the bundle the gateway runs. |
| Recreate the gateway | A new gateway; destroys the workspaces and sandboxes on it | Only before OCE has tenants on it. |

A re-render also adopts the deployment's images for a gateway that does not pin
them, and it re-renders every vendored chart template, so a chart change nobody
made can land at the same time. Prefer a window where the gateway's sandboxes
can be replaced.

The pre-upgrade certgen hook is safe for running sandboxes: against the pinned
OpenShell release (`OPENSHELL_VERSION`, `v0.1.8-rhaiv.0` at the time of writing)
a second `generate-certs` run against an existing Secret set writes nothing and
logs `PKI secrets already exist, skipping`, so the JWT signing key and the TLS
material are unchanged and tokens the gateway already minted keep validating.
What is not safe is deleting the sandbox JWT signing Secret: that mints a new
key and invalidates every running sandbox token.

## In-place sandbox updates

OCE's managed driver calls the gateway's separate
`openshell.v1.SandboxUpdates/UpdateSandbox` RPC whenever an agent revision
changes a sandbox workload's image, command, or environment. OpenShell gates
that RPC behind `[openshell.gateway] enable_sandbox_updates`, disabled by
default; a disabled gateway answers
`FAILED_PRECONDITION: sandbox updates are disabled; complete the compatible
deployment rollout before activating them`, and OCE falls back to deleting and
recreating the sandbox.

HyperShell carries the opt-in as a per-gateway field
(`enable_sandbox_updates`, PLAT-DATA-48 / OSG-CORE-23): a `platform:admin`
enables it on exactly the gateway OCE runs on:

```sh
hsctl update gateway <gateway id> --enable-sandbox-updates
```

The change advances the gateway's `generation`, re-renders its `gateway.toml`,
and rolls exactly that gateway's pod (the same single-gateway restart as a
`target_bundle` reapply above). `--enable-sandbox-updates=false` disables it
again. Only `platform:admin` may set it; gateway owners, viewers, and
`.hypershell` imports are refused.

Setting it is an operator attestation that the gateway runs an OpenShell build
that supports the sandbox-update protocol (every default HyperShell bundle does
- the protocol landed in `v0.1.6-rhaiv.3` and HyperShell pins `v0.1.11-rhaiv.1`
at the time of writing). Check the bundle of a gateway pinned with
`target_bundle` before opting it in. The RPC keeps its own authorization
(`sandbox:write`, workspace user) and the policy interceptor keeps its
fail-closed binding; enabling the field changes neither.

## Verifying a gateway

The rendered configuration is in the gateway namespace, in the ConfigMap the
gateway mounts as `/etc/openshell/gateway.toml`:

```sh
kubectl -n <gateway namespace> get configmap openshell-gateway-config \
  -o jsonpath='{.data.gateway\.toml}' | sed -n '/^\[openshell.drivers.kubernetes\]/,/^\[/p'
```

Expect:

```toml
[openshell.drivers.kubernetes]
allowed_pod_labels = ["openclaw.dev/*", "app.kubernetes.io/name", "app.kubernetes.io/managed-by"]
```

If the section has no `allowed_pod_labels`, the gateway rendered before the
controller had the variable: re-render that gateway (see above). If the
controller is crash-looping instead, its log names
`GATEWAY_ALLOWED_POD_LABELS` and the offending entry.

A gateway that renders the list is not yet proof that OCE works on it: the
remaining permission is OCE's Workspace creation (step 4), and OCE's `service`
integration is still its own prototype. The real check is one OCE sandbox
created through OCE, with no `SANDBOX_POD_LABELS_NOT_PERMITTED` in its
controller log.

With sandbox updates enabled, the same ConfigMap's `[openshell.gateway]`
section carries the opt-in:

```sh
kubectl -n <gateway namespace> get configmap openshell-gateway-config \
  -o jsonpath='{.data.gateway\.toml}' | sed -n '/^\[openshell.gateway\]/,/\[openshell.drivers/p' | grep enable_sandbox_updates
```

Expect `enable_sandbox_updates = true`. A gateway that never set the field has
no such line, which is correct (OSG-CORE-23.02): the key is rendered only when
the gateway opted in.
