# Platform service-account identity for imported accounts

This guide describes how to deploy the per-account identity of imported
PlatformServiceAccounts on the hub cluster
(`specs/platform/platform-service-accounts.spec.md`, PLAT-PSA-29).

For each imported account, the control plane keeps two objects:

- the account ServiceAccount `hs-psa-<lowercase account ID>` in the namespace of
  `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE`; and
- the Keycloak service-account client `hs-psa-<account ID>`, which uses the
  `federated-jwt` authenticator and trusts only that ServiceAccount.

No client secret exists for an imported account. The CI token broker
authenticates as the client with a short-lived token of the account
ServiceAccount.

## Control-plane settings

| Setting | Required | Default | Rule |
| --- | --- | --- | --- |
| `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` | No | None | A DNS-1123 label: the namespace of the account ServiceAccounts. |
| `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL` | No | `10m` | A Go duration from `1m` to `1h`, inclusive: the interval of the full pass. |
| `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_API_SERVER_USER` | No | `system:serviceaccount:<HYPERSHELL_NAMESPACE>:hypershell-api-server` | `system:serviceaccount:<namespace>:<name>`: the API server identity that the namespace self-check reviews. Set it only when the API server runs as another ServiceAccount. |
| `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS` | No | `175` | A decimal integer from `1` to `180`, inclusive, with no unit (`175`, not `175s`): the attribute `access.token.lifespan` of the client of every imported account. An empty value is the same as an unset setting. |

- A value that breaks its rule stops the control plane at start, and the error
  names the setting.
- Set the namespace only on the control plane of the hub cluster, and only
  together with `HYPERSHELL_SERVICE_ACCOUNT_PROVISIONER_BIND_ADDRESS`. Without
  the provisioner setting the control plane fails to start and names both
  settings.
- When the namespace setting is unset, the reconciler does not run and does not
  take part in leader election. A provision of an imported account then fails
  with `FailedPrecondition` and makes no Kubernetes or Keycloak write. The
  imported path makes no Keycloak administrator call at all, and the control
  plane that runs the provisioner reports every imported account as
  `IdentityReady` `False` with reason `NotConfigured`.
- Give the API server the same namespace, because the CI token broker requests
  ServiceAccount tokens there.
- The CI token broker refuses a token with `exp - iat` of more than 180
  seconds (PLAT-CITR-24). Keycloak can compute `iat` and `exp` across a second
  boundary, so a token can live one second more than the client lifespan. Keep
  the access token lifespan below `180`; the default `175` leaves room for that
  second. The next full pass writes a changed value to every existing client.

Example patch of the control-plane Deployment on the hub cluster:

```yaml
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
            - name: HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE
              value: hypershell-psa
            - name: HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL
              value: 10m
```

## Deployment configuration (hypershell-gitops)

The deployment configuration creates and owns the namespace and every object in
this section. The control plane never creates, changes, or deletes the
namespace or any object in it, except account ServiceAccounts. A namespace
that is missing, or in which the control plane has no rights (Kubernetes
answers `NotFound` or `Forbidden`), is reported as `NamespaceUnavailable`; the
control plane does not repair it. The examples use the namespace `hypershell-psa` and the base-manifest
namespace `hypershell-system`.

### Namespace

The namespace holds only account ServiceAccounts and the objects below. The
admission policies below select it by the `kubernetes.io/metadata.name` label,
which Kubernetes sets on every namespace.

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: hypershell-psa
  labels:
    app.kubernetes.io/part-of: hypershell
```

### ResourceQuota

`pods: 0`, so that no pod can run as an account ServiceAccount.

```yaml
apiVersion: v1
kind: ResourceQuota
metadata:
  name: no-pods
  namespace: hypershell-psa
spec:
  hard:
    pods: "0"
```

### NetworkPolicy

Default deny: an empty `podSelector`, and `policyTypes` `Ingress` and `Egress`
with no rule.

```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: default-deny
  namespace: hypershell-psa
spec:
  podSelector: {}
  policyTypes:
    - Ingress
    - Egress
```

### No legacy token Secrets

No object of type `kubernetes.io/service-account-token` exists in the
namespace, and the control plane creates none. The account ServiceAccounts set
`automountServiceAccountToken: false`. Check it with:

```shell
kubectl get secrets -n hypershell-psa \
  --field-selector type=kubernetes.io/service-account-token
```

The command must return no object.

### Registry pull secrets (OpenShift)

On OpenShift, the service-account controller gives each new ServiceAccount an
internal image registry pull secret: the annotation
`openshift.io/internal-registry-pull-secret-ref`, one `secrets` entry, one
`imagePullSecrets` entry, and a Secret `<ServiceAccount name>-dockercfg-<suffix>`
of type `kubernetes.io/dockercfg` whose annotation
`openshift.io/internal-registry-auth-token.service-account` names the
ServiceAccount. The control plane writes none of these fields, and accepts an
account ServiceAccount when it has either no entry, or exactly this one pull
secret. It checks the Secret with one metadata-only list (field selectors
`metadata.name=<name>` and `type=kubernetes.io/dockercfg`). It never reads Secret
data. Every other state keeps the account `ServiceAccountPending` (see "Verify
IdentityReady").

The registry token in that Secret has the default audience of the Kubernetes
API server. Keycloak accepts only a client assertion whose audience is the realm
issuer, so the registry token cannot get a token for the account.

Check the pull secret of an account:

```shell
kubectl get serviceaccount -n hypershell-psa hs-psa-<account-id> \
  -o jsonpath='{.metadata.annotations.openshift\.io/internal-registry-pull-secret-ref} {.secrets[*].name} {.imagePullSecrets[*].name}{"\n"}'
kubectl get secrets -n hypershell-psa \
  --field-selector type=kubernetes.io/dockercfg
```

### Admission policies

Two `ValidatingAdmissionPolicy` objects, each with a
`ValidatingAdmissionPolicyBinding` of the same name, harden the namespace. The
control plane checks that each policy and binding exists, that the policy fails
closed (`failurePolicy: Fail`), that the binding names the policy and uses the
action `Deny`, and that both select the namespace, match the requests below
without resource names, and have no `excludeResourceRules` and no object
selector. It does not evaluate the expressions or match conditions; the
deployment configuration owns them. The base ClusterRole lets
the control plane `get` only these four objects.

- `hypershell-psa-no-token-secrets` matches `CREATE` and `UPDATE` of
  `secrets`, and denies a Secret of type `kubernetes.io/service-account-token`
  in the namespace.
- `hypershell-psa-rbac-from-gitops` matches `CREATE`, `UPDATE`, and `DELETE` of
  `roles` and `rolebindings`, and denies them to anyone except the Argo CD
  application controller. It also lets the namespace controller delete them, so
  that a deletion of the namespace can finish.

```yaml
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingAdmissionPolicy
metadata:
  name: hypershell-psa-no-token-secrets
spec:
  failurePolicy: Fail
  matchConstraints:
    namespaceSelector:
      matchLabels:
        kubernetes.io/metadata.name: hypershell-psa
    resourceRules:
      - apiGroups: [""]
        apiVersions: ["v1"]
        operations: ["CREATE", "UPDATE"]
        resources: ["secrets"]
  validations:
    - expression: "!has(object.type) || object.type != 'kubernetes.io/service-account-token'"
      message: "service-account token Secrets are not allowed in the platform service-account namespace"
---
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingAdmissionPolicyBinding
metadata:
  name: hypershell-psa-no-token-secrets
spec:
  policyName: hypershell-psa-no-token-secrets
  validationActions: [Deny]
  matchResources:
    namespaceSelector:
      matchLabels:
        kubernetes.io/metadata.name: hypershell-psa
---
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingAdmissionPolicy
metadata:
  name: hypershell-psa-rbac-from-gitops
spec:
  failurePolicy: Fail
  matchConstraints:
    namespaceSelector:
      matchLabels:
        kubernetes.io/metadata.name: hypershell-psa
    resourceRules:
      - apiGroups: ["rbac.authorization.k8s.io"]
        apiVersions: ["v1"]
        operations: ["CREATE", "UPDATE", "DELETE"]
        resources: ["roles", "rolebindings"]
  validations:
    - expression: >-
        request.userInfo.username == 'system:serviceaccount:openshift-gitops:openshift-gitops-argocd-application-controller' ||
        (request.operation == 'DELETE' && request.userInfo.username == 'system:serviceaccount:kube-system:namespace-controller')
      message: "RBAC in the platform service-account namespace comes only from the deployment configuration"
---
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingAdmissionPolicyBinding
metadata:
  name: hypershell-psa-rbac-from-gitops
spec:
  policyName: hypershell-psa-rbac-from-gitops
  validationActions: [Deny]
  matchResources:
    namespaceSelector:
      matchLabels:
        kubernetes.io/metadata.name: hypershell-psa
```

### Role and RoleBinding of the control plane

For the control-plane ServiceAccount (`hypershell-controller`): `get`, `list`,
`watch`, `create`, `patch`, and `delete` on `serviceaccounts`, `list` on
`secrets` for the metadata-only check of a registry pull secret, and `get` on
`resourcequotas` and `networkpolicies` for the namespace self-check, in this
namespace only. The control plane also has cluster-wide rights from its base
ClusterRole. Those rights are a documented trust root of the hub control plane,
and the self-check does not treat them as drift (see "Namespace self-check").

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: hypershell-controller-psa
  namespace: hypershell-psa
rules:
  - apiGroups: [""]
    resources: ["serviceaccounts"]
    verbs: ["get", "list", "watch", "create", "patch", "delete"]
  - apiGroups: [""]
    resources: ["secrets"]
    verbs: ["list"]
  - apiGroups: [""]
    resources: ["resourcequotas"]
    resourceNames: ["no-pods"]
    verbs: ["get"]
  - apiGroups: ["networking.k8s.io"]
    resources: ["networkpolicies"]
    resourceNames: ["default-deny"]
    verbs: ["get"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: hypershell-controller-psa
  namespace: hypershell-psa
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: hypershell-controller-psa
subjects:
  - kind: ServiceAccount
    name: hypershell-controller
    namespace: hypershell-system
```

### Role and RoleBinding of the API server

For the API server ServiceAccount (`hypershell-api-server`): `create` on
`serviceaccounts/token` in this namespace only, and no other right in it. The
broker's TokenRequest uses the realm issuer as its only audience and a lifetime
of 10 minutes or less.

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: hypershell-api-server-psa-token
  namespace: hypershell-psa
rules:
  - apiGroups: [""]
    resources: ["serviceaccounts/token"]
    verbs: ["create"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: hypershell-api-server-psa-token
  namespace: hypershell-psa
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: hypershell-api-server-psa-token
subjects:
  - kind: ServiceAccount
    name: hypershell-api-server
    namespace: hypershell-system
```

### Realm `kubernetes` identity provider

The platform realm configuration owns the identity provider with the alias
`kubernetes`. It trusts the service-account issuer of the hub cluster. It is a
deployment prerequisite, and the control plane does not read it. The control
plane names the alias as the `jwt.credential.issuer` of each imported client,
and learns about the provider only from the outcomes of its own writes:

- When Keycloak refuses a create or an update of the client with
  `400 Bad Request` and an error that names the `kubernetes` identity provider
  or the `jwt.credential.issuer` attribute, the account reports
  `IdentityProviderMissing`, and the provisioner returns `FailedPrecondition`.
- When Keycloak accepts the client write, a missing or misconfigured provider
  fails closed at the first federated exchange: Keycloak refuses the client
  assertion (`invalid_client` or `unauthorized_client`), and no token is
  issued. Keycloak 26.7 does not validate the issuer alias when it stores a
  `federated-jwt` client, so expect this case: `IdentityReady` stays the
  result of the client convergence. The CI token broker answers
  `502 ci_exchange_failed`, logs the warning event
  `psa.federated_assertion_refused` with the account ID, the requested
  audience, and the Keycloak `error` code, and increments
  `hypershell_psa_federated_assertion_refused_total{error}` (`invalid_client`,
  `unauthorized_client`, or `other`). Alert on that counter, and check the
  provider when it grows for an account that reports `Ready`.

Example realm import excerpt
(replace the issuer and JWKS URL with the values of the hub cluster, from
`kubectl get --raw /.well-known/openid-configuration`):

```json
{
  "identityProviders": [
    {
      "alias": "kubernetes",
      "providerId": "kubernetes",
      "enabled": true,
      "config": {
        "issuer": "https://kubernetes.default.svc",
        "jwksUrl": "https://hub-api.example.com/openid/v1/jwks"
      }
    }
  ]
}
```

### Keycloak prerequisites

- **Federated client authentication.** Keycloak must accept client assertions
  that the `kubernetes` identity provider validates (the `federated-jwt` client
  authenticator), as for the prober. This needs the Keycloak features
  `client-auth-federated` and `kubernetes-service-accounts`. Both are on by
  default in the Keycloak 26.7 image of this repository; do not disable them
  with `KC_FEATURES_DISABLED`.
- **Control-plane administrator client.** The Keycloak client of the control
  plane (`hypershell-provisioner` in the Secret `hypershell-keycloak-admin`)
  needs the `realm-management` roles `manage-clients`, `manage-users`, and
  `manage-authorization`, with a client scope mapping that puts them in its
  token. Imported accounts need no identity-provider role
  (`view-identity-providers` or `manage-identity-providers`): the control
  plane makes no request to an identity-provider endpoint of the Keycloak
  admin API. The realm of this repository (`deploy/base/keycloak/keycloak.yaml`)
  grants none. A realm that still grants `view-identity-providers` for this
  feature can remove it. Remove the role only after every hub control plane
  runs a release that no longer reads the provider, and grant it again before
  you roll a control plane back to an earlier release. A spoke that runs CI
  federation still needs the roles of PLAT-CITR-14
  (`specs/platform/ci-trust-ext-api.spec.md`) for that feature.

## Test against a real Keycloak

`make kind-psa-identity-it` runs the integration test of PLAT-PSA-29.02,
PLAT-PSA-29.03, and PLAT-PSA-29.21 against the Kind Keycloak and the Kind API
server (`scripts/kind/psa-identity-it.sh`). It creates the namespace
`hypershell-psa-it` and the realm's `kubernetes` identity provider with the
Kind service-account issuer, checks that the control-plane administrator
client has no identity-provider role, then shows that:

- a Client Credentials grant with a client secret fails;
- a grant for one account's client with the token of another account's
  ServiceAccount, or of the API server's ServiceAccount, fails; and
- each of two accounts authenticates as its own client with the token of its
  own ServiceAccount.

The Kind E2E job runs this target on every pull request through
`make kind-realm-it`, as its own step. That step finishes before the Go and
console suites start, because the test changes the platform's Keycloak realm
(E2E-CORE-25.20). `make e2e` does not run it. The test fails, and does not skip, when
`HYPERSHELL_REQUIRE_PSA_IDENTITY_IT=1` is set and its environment is missing.

`make kind-ci-broker-it` runs the CI token broker test of PLAT-CITR-23.02
against the Kind API server (`scripts/kind/ci-broker-it.sh`). Kind turns the
broker's account path on with the namespace `hypershell-psa` and the API server
Role from `deploy/kind/ci-broker.yaml`. The script creates a disposable realm
that publishes a test signing key, so the Go test signs its own CI tokens. The
test then shows that:

- two imported accounts with credentials for one CIProvider each get a token
  with the `azp` and `sub` of their own client and service-account user;
- a CI token with another `repository_id` or `repository_owner_id` gets 403;
- a replayed CI token gets 403; and
- `expires_in` is 180 or less.

The broker's Client Credentials grant carries no `client_id` form field:
Keycloak selects the client from the assertion issuer and subject. The test
also changes the platform's Keycloak realm, so `make kind-realm-it` runs this
target after `kind-psa-identity-it`, and `make e2e` does not run it. The test
fails, and does not skip, when `HYPERSHELL_REQUIRE_CI_BROKER_IT=1` is set and
its environment is missing.

## Leader election

Only the leader replica of the hub control plane runs the reconciler. It holds
the `coordination.k8s.io/v1` Lease `hypershell-platform-service-account-identity`
in its own namespace (`HYPERSHELL_NAMESPACE`), with a lease duration of 15
seconds, a renew deadline of 10 seconds, and a retry period of 2 seconds. The
base manifests of this repository grant the control-plane ServiceAccount `get`,
`create`, and `update` on that Lease (Role and RoleBinding
`hypershell-controller-psa-identity-lease` in
`deploy/base/platform-resources/controller-rbac.yaml`). The provisioner serves
on every replica and collects no orphan.

Check the current holder:

```shell
kubectl get lease -n hypershell-system hypershell-platform-service-account-identity \
  -o jsonpath='{.spec.holderIdentity}{"\n"}'
```

## Namespace self-check

At the start of each full pass (at start and at least once an hour) the leader
checks the namespace:

- **Namespace** (`namespace`): a `get` of the namespace finds it. When that
  `get` is `Forbidden`, a `list` of its ServiceAccounts must succeed. A
  `NotFound` or `Forbidden` answer reports `NamespaceUnavailable`, and the other
  checks do not run.
- **Own rights** (`self_rules`): a `SelfSubjectRulesReview` must show the
  rights that the control plane needs: `get`, `list`, `watch`, `create`,
  `patch`, and `delete` on `serviceaccounts`, `list` on `secrets`, `get` on the
  `ResourceQuota` `no-pods`, and `get` on `networkpolicies`. Only a missing right is drift.
  Extra rights, including the cluster-wide rights of the base ClusterRole, are
  not.
- **API server rights** (`api_server_rights`): `SubjectAccessReviews` for the
  API server identity (`HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_API_SERVER_USER`)
  must show that it can `create` `serviceaccounts/token`, and that it cannot
  `create` `pods`, `secrets`, `roles`, or `rolebindings`, cannot `get` or `list`
  `secrets`, and cannot `update` or `patch` `serviceaccounts`.
- **Broad groups** (`group_access`): a `SubjectAccessReview` for each of
  `system:authenticated`, `system:unauthenticated`, and
  `system:serviceaccounts` must show that the group cannot `create`
  `serviceaccounts/token`, cannot `create` or `patch` `serviceaccounts`, and
  cannot `create` `secrets`. The base ClusterRole grants `create` on
  `subjectaccessreviews` for this check and the previous one.
- **Named grants** (part of `api_server_rights` and `group_access`): a review
  without an object name does not see a grant limited to `resourceNames`. The
  control plane lists the ClusterRoleBindings and ClusterRoles, and the
  RoleBindings and Roles of the namespace. It reports any rule limited to an
  `hs-psa-` name that lets a broad group mint a token or patch a
  ServiceAccount, or lets the API server update or patch one. The base
  ClusterRole already grants these reads.
- **Hardening** (`resource_quota`, `network_policy`): the `ResourceQuota`
  `no-pods` must set `pods: 0`, and the `NetworkPolicy` `default-deny` must be
  default deny.
- **Admission policies** (`admission_policies`): both policies and their
  bindings (see "Admission policies") must exist, fail closed, deny, and select
  the namespace.

A `Forbidden` answer counts as drift. On drift every imported account reports
`RBACDrift` or `NamespaceHardeningDrift`, the control plane logs the event
`psa.namespace_drift` with the failing `check`, and the gauge
`hypershell_psa_namespace_drift{check}` is `1` for that check. Drift only sets
`IdentityReady` to `False`: the control plane keeps the clients enabled, and the
CI token broker refuses tokens until the condition is `True` again. Fix the
namespace; the next full pass reports `Ready` again.

## Verify IdentityReady

Each imported account carries the `IdentityReady` condition. Read it from the
API (`GET /api/hypershell/v1/platform_service_accounts/{id}`, field
`conditions`). The reason is the first row that holds:

| `status` | `reason` | Meaning |
| --- | --- | --- |
| `False` | `NotConfigured` | `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` is unset on the control plane. |
| `False` | `NamespaceUnavailable` | The namespace does not exist, or the control plane has no rights in it. Create it, and the control-plane Role, from the deployment configuration. |
| `False` | `RBACDrift` | The namespace self-check found a missing control-plane right, an API server right that is missing or forbidden, or a broad group that can mint a token, write a ServiceAccount, or create a Secret. |
| `False` | `NamespaceHardeningDrift` | The `ResourceQuota` `no-pods`, the `NetworkPolicy` `default-deny`, or an admission policy or binding is missing or changed. |
| `False` | `ServiceAccountConflict` | An object named `hs-psa-<lowercase ID>` names another account ID. Remove or rename that object. |
| `False` | `ServiceAccountPending` | The ServiceAccount does not exist or does not match yet, or the metadata-only list of its registry pull secret is `Forbidden`. The message names the ServiceAccount and each failing check, such as a second `imagePullSecrets` entry, a missing or other `openshift.io/internal-registry-pull-secret-ref`, a missing `kubernetes.io/dockercfg` Secret, or a Secret annotation that names another ServiceAccount. Check the control-plane Role, including `list` on `secrets`. A field that another field manager owns, such as a `secrets` entry added out of band, keeps the account here, because server-side apply cannot remove it; remove the field by hand. |
| `False` | `IdentityProviderMissing` | Keycloak refused the last create or update of the client with an error that names the `kubernetes` identity provider or the `jwt.credential.issuer` attribute. Create the realm `kubernetes` identity provider. |
| `False` | `KeycloakClientPending` | The client does not exist or does not match yet. |
| `False` | `Disabled` | The account is disabled; its client is disabled and its ServiceAccount exists. |
| `True` | `Ready` | The ServiceAccount and the client exist and match. |

The message names the object that does not match, or the failed step. Check the
ServiceAccount directly:

```shell
kubectl get serviceaccounts -n hypershell-psa \
  -l app.kubernetes.io/managed-by=hypershell-control-plane \
  -L hypershell.redhat.io/platform-service-account-id
```

## Rollback

1. Remove `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` from the control plane
   and the API server. The reconciler stops and releases the Lease; new imported
   provisions fail with `FailedPrecondition`. Existing clients and
   ServiceAccounts stay, and the CI token broker issues no federated token for
   an account whose `IdentityReady` condition is not `True`.
2. To remove the identities as well, delete the imported accounts through the
   API while the setting is still present. The control plane deletes each client,
   confirms that it is absent, and only then deletes the ServiceAccount.
3. Remove the namespace and the objects of the deployment configuration only
   after no account ServiceAccount remains in it.
