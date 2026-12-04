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
2. [Path A: a managed gateway (OCE `integrationMode: service`)](#path-a-a-managed-gateway-oce-integrationmode-service)
3. [Path B: an operator gateway (OCE `integrationMode: legacy`)](#path-b-an-operator-gateway-oce-integrationmode-legacy)
4. [Changing the list on a deployment that already runs gateways](#changing-the-list-on-a-deployment-that-already-runs-gateways)
5. [Verifying a gateway](#verifying-a-gateway)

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

## Path A: a managed gateway (OCE `integrationMode: service`)

`managed` is the API default and the mode OCE's `service` integration is built
for. This path needs no RuntimeClass, no API feature flag and no operator
entitlement.

1. **Run a control plane that renders the setting** (OSG-CORE-21, merged in
   `186b32c6`). An older control-plane image ignores the variable, so check the
   controller's revision in the deployed environment's bundle rather than
   trusting a tag.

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

5. **Configure OCE for the `service` integration.** In the OCE Installation
   read by both its API and worker (`legacy` is OCE's default):

   ```yaml
   drivers:
     sandbox:
       id: openshell-sandbox
       configuration:
         integrationMode: service
         gateway: {}
         kubernetes:
           sandboxDataMount:
             subPath: workspace
             mountPath: /sandbox/oce/workspace
             readOnly: false
   ```

   The `service` driver requires `integrationMode: service`, a writable
   `/sandbox` and `/sandbox/oce/workspace`, and rejects operator namespace
   resources and PVC selection. OCE's own documentation still calls this
   integration a prototype "subject to RFC review and cluster qualification", so
   treat the first sandbox on a new gateway as a smoke test.

6. **Verify** the rendered configuration and then run one OCE sandbox. See
   [Verifying a gateway](#verifying-a-gateway).

## Path B: an operator gateway (OCE `integrationMode: legacy`)

`legacy` is OCE's default integration mode. It needs an `operator`-mode gateway
whose namespace selector matches OCE's `operatorNamespaceLabels`, and it carries
its own `allowedPodLabels` copy in the controller's operator JSON, so it does not
depend on the deployment-wide setting.

An operator gateway needs all of the following, and every one is a trust
decision an administrator makes once per deployment:

| Where | Setting | Why |
| --- | --- | --- |
| Controller | `GATEWAY_OPERATOR_WORKSPACE` (JSON with `namespaceLabelKey`, `allowedPodLabels`, `allowDriverConfig`, `disableResourceAdmission`, `mtlsAuth`) | The operator's namespace selector and its Pod label list (OSG-OPWS-08). An invalid or absent value refuses operator provisioning. |
| Controller | `GATEWAY_OPERATOR_NAMESPACE_LABEL_KEY` | Must equal the JSON's `namespaceLabelKey`; scopes namespace discovery to this gateway (OSG-OPWS-02). |
| Controller | `GATEWAY_OPERATOR_SANDBOX_RUNTIME_CLASS` | The RuntimeClass the operator applies to sandbox Pods; it must exist before the gateway provisions. |
| API server | `HYPERSHELL_ENABLE_OPERATOR_WORKSPACE_MODE=true` | Off by default; a create that selects `operator` is rejected while it is unset (OSG-OPWS-01). |
| Cluster | An `openshell-sandbox` RuntimeClass, and the admission policies that constrain the operator's external resources | Operator mode trusts the external operator with resources in the selected namespaces (OSG-OPWS-02, OSG-OPWS-07.02). |
| Caller | The `gateway:operator-workspace-creator` entitlement, then `hsctl create gateway --operator-workspaces` | The per-gateway opt-in surface (OSG-OPWS-01). |
| OCE | Each tenant namespace labelled `<namespaceLabelKey>=<gateway namespace>`, and a namespace pre-provisioned per Workspace (`oce-` plus a 15-character digest) | How the gateway discovers OCE's namespaces, and how OCE's names must match them. |

This repository's only committed operator deployment is the local kind OCE
environment:
[`deploy/oce-kind/hypershell-operator.yaml`](../../deploy/oce-kind/hypershell-operator.yaml)
(controller and API server settings, applied by `deploy/oce-kind/up.sh`),
[`prepare-oce.sh`](../../deploy/oce-kind/prepare-oce.sh) (the RuntimeClass and admission
policies), and the `dev-gateway` created with `--operator-workspaces`. Read them
as the worked example of the table above.

**This runbook does not document a non-kind operator deployment**, and no overlay
outside it sets `HYPERSHELL_ENABLE_OPERATOR_WORKSPACE_MODE`, so OSG-OPWS-01's
statement that only the local OCE kind environment enables the flag remains
true. Enabling operator mode on a shared deployment is the admission-policy work
in OSG-OPWS-02 and OSG-OPWS-07.02, not a one-line patch; until that is done, use
Path A.

The local OCE kind environment also sets the deployment-wide
`GATEWAY_ALLOWED_POD_LABELS` to OCE's list, so a `managed` gateway created there
exercises Path A as well. An operator gateway unions that value with the operator
JSON's own list, which for that environment is the same three patterns, so the
operator gateway renders the same `allowed_pod_labels` as before.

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
