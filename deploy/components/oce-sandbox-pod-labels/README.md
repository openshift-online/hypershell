# oce-sandbox-pod-labels

Optional Kustomize component: sets the control plane's deployment-wide
`GATEWAY_ALLOWED_POD_LABELS` to the sandbox Pod label list OpenClaw Enterprise
(OCE) requires, so an OCE gateway on a `managed` gateway needs no hand patch of
the controller Deployment.

It belongs in this directory, next to
[`gateway-database-admin-secret`](../gateway-database-admin-secret), because it
patches a controller setting rather than a console setting, and because it must
be added by an environment overlay rather than by any shared package.

## Why it is opt-in

`GATEWAY_ALLOWED_POD_LABELS` is a trust decision about what a gateway client may
label its own sandbox Pods with, and the value is deployment-wide today: every
gateway on the control plane renders it
([`openshell-gateway.spec.md`](../../../specs/platform/openshell-gateway.spec.md),
OSG-CORE-21). A deployment that runs no such integration must not carry the
label patterns, so nothing in `deploy/base`, `deploy/kind`, `deploy/openshift`,
`deploy/hub` or `deploy/gitops*` sets this variable. An environment that runs
OCE adds this component to its own overlay.

Until a per-gateway `allowed_pod_labels` field exists
([#1215](https://github.com/openshift-online/hypershell/issues/1215), slice 3),
the deployment-wide value cannot be aimed at one gateway. Grant it on a
deployment that hosts only gateways that need it, or accept that every gateway
on the deployment accepts the same label patterns.

## Use

From an environment overlay:

```yaml
# kustomization.yaml
components:
  - <path to hypershell>/deploy/components/oce-sandbox-pod-labels
```

The component commits OCE's own required list as its default:

```text
openclaw.dev/*,app.kubernetes.io/name,app.kubernetes.io/managed-by
```

An environment that needs a different list patches the same env var after the
component; the later strategic-merge patch wins per env entry name:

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

The grammar is the controller's own: a Kubernetes label key or a
`<prefix>/*` pattern, no bare `*`, duplicates collapse. An invalid entry fails
controller startup naming the variable, so a typo cannot surface later as
`SANDBOX_POD_LABELS_NOT_PERMITTED`.

## Rollout

A changed controller environment restarts the controller (the Deployment patch
changes the pod template). Gateways read `gateway.toml` at startup, so a running
gateway picks the new value up at its next render, not immediately: a new
gateway gets it at create, and an existing converged gateway needs its own
re-render (`hsctl update gateway <name> --target-bundle <bundle>#<token>`,
PLAT-DATA-33.05). See
[`docs/runbooks/oce-gateway.md`](../../../docs/runbooks/oce-gateway.md).

## Test

```sh
bash deploy/components/oce-sandbox-pod-labels/render_test.sh
```

Renders the component over committed overlays, checks the value reaches the
controller Deployment, checks that no committed entry point enables the setting
on its own, and checks the committed OCE kind environment carries the same list.
