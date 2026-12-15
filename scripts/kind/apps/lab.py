"""Configure the disposable Kind clusters only. Never emit secrets."""

import json
from pathlib import Path
import secrets
import subprocess
import sys

root = Path(sys.argv[1])
managed = sys.argv[3:] == ["--managed"]
target = json.loads((root / "target.json").read_text()) if managed else {}
gateways = ["openshell-gateway"] if managed else ["blue", "green"]
domain = "local-demo.hypershell.localhost" if managed else "hypershell.localhost"
kubectl = [
    "kubectl",
    "--context=kind-hsfull" if managed else "--context=kind-hsapps",
    "--kubeconfig",
    str(root / "config"),
]


def apply(kind, name, ns="apps", api="v1", **data):
    resource = dict(
        apiVersion=api, kind=kind, metadata=dict(name=name, namespace=ns), **data
    )
    result = subprocess.run(
        kubectl + ["apply", "--server-side", "-f", "-"],
        input=json.dumps(resource).encode(),
        capture_output=True,
    )
    if result.returncode:
        raise SystemExit(f"Failed to apply {kind} {ns}/{name}")


sso = "sso." + domain
issuer = "https://" + sso + ":8444/realms/local"
password = root / "test-password"
if not password.exists():
    password.write_text(secrets.token_urlsafe(24))
clients = []
configs = []
containers = []
volumes = []
security = dict(
    runAsNonRoot=True,
    allowPrivilegeEscalation=False,
    capabilities=dict(drop=["ALL"]),
    seccompProfile=dict(type="RuntimeDefault"),
)


def container(name, image, args, mounts, uid=65532, **kwargs):
    containers.append(
        dict(
            name=name,
            image=image,
            args=args,
            imagePullPolicy="IfNotPresent",
            securityContext=dict(security, runAsUser=uid),
            volumeMounts=[
                dict(name=n, mountPath=p, readOnly=n != "access")
                for n, p in mounts.items()
            ],
            **kwargs,
        )
    )


apply("ServiceAccount", "discovery")
for i, g in enumerate(gateways):
    ns = target["namespace"] + "-default" if managed else g
    api = "rbac.authorization.k8s.io/v1"
    apply(
        "Role",
        "observe",
        ns,
        api,
        rules=[dict(apiGroups=[""], resources=["pods"], verbs=["list"])],
    )
    apply(
        "RoleBinding",
        "observe",
        ns,
        api,
        subjects=[dict(kind="ServiceAccount", name="discovery", namespace="apps")],
        roleRef=dict(apiGroup="rbac.authorization.k8s.io", kind="Role", name="observe"),
    )
    selector = (
        {"app.kubernetes.io/component": "supervisor"}
        if i == 0 and not managed
        else {"openshell.ai/boundary-role": "supervisor"}
    )
    source = dict(
        namespaceSelector=dict(matchLabels={"kubernetes.io/metadata.name": "apps"}),
        podSelector=dict(matchLabels={"app": "ingress"}),
    )
    apply(
        "NetworkPolicy",
        "apps",
        ns,
        "networking.k8s.io/v1",
        spec=dict(
            podSelector=dict(matchLabels=selector),
            policyTypes=["Ingress"],
            ingress=[{"from": [source], "ports": [dict(port=9443, protocol="TCP")]}],
        ),
    )
    cid = "apps-" + g
    port = 4180 + i
    configs.append(
        dict(
            Name=g,
            Namespace=ns,
            Workspace="default" if managed else "",
            Endpoint=f"openshell-gateway.{target['namespace']}.svc:8080"
            if managed
            else f"openshell.{g}.svc:8080",
            ClientID=cid,
            AuthPort=port,
            Credentials="/" + g,
            AppCA=f"/trust/{g}.crt",
        )
    )
    secret = root / (g + ".oidc")
    if not secret.exists():
        secret.write_text(secrets.token_urlsafe(32))
    clients.append(
        dict(
            clientId=cid,
            secret=secret.read_text(),
            standardFlowEnabled=True,
            publicClient=False,
            directAccessGrantsEnabled=True,
            redirectUris=[],
            attributes={
                "hypershell.installation": g,
                "pkce.code.challenge.method": "S256",
            },
            protocolMappers=[
                dict(
                    name="audience",
                    protocol="openid-connect",
                    protocolMapper="oidc-audience-mapper",
                    config={
                        "included.client.audience": cid,
                        "access.token.claim": "true",
                    },
                )
            ],
        )
    )
    cookie = root / (g + ".cookie")
    if not cookie.exists():
        cookie.write_text(secrets.token_hex(16))
    apply(
        "Secret",
        cid,
        stringData=dict(client=secret.read_text(), cookie=cookie.read_text()),
    )

    def env(name, key):
        return dict(name=name, valueFrom=dict(secretKeyRef=dict(name=cid, key=key)))

    container(
        "oauth-" + g,
        "quay.io/oauth2-proxy/oauth2-proxy:v7.15.6",
        [
            "--provider=oidc",
            "--oidc-issuer-url=" + issuer,
            "--client-id=" + cid,
            "--provider-ca-file=/trust/edge.crt",
            "--http-address=127.0.0.1:" + str(port),
            "--cookie-name=__Host-hs-" + g,
            "--cookie-samesite=lax",
            "--cookie-secure=true",
            "--cookie-httponly=true",
            "--cookie-path=/",
            "--cookie-expire=5m",
            "--email-domain=*",
            "--code-challenge-method=S256",
            "--set-authorization-header",
            "--scope=openid profile email",
            "--upstream=static://202",
            "--reverse-proxy=true",
            "--trusted-proxy-ip=127.0.0.1/32",
            "--request-logging=false",
            "--skip-oidc-discovery",
            "--login-url=" + issuer + "/protocol/openid-connect/auth",
            "--redeem-url=" + issuer + "/protocol/openid-connect/token",
            "--oidc-jwks-url=" + issuer + "/protocol/openid-connect/certs",
            "--profile-url=" + issuer + "/protocol/openid-connect/userinfo",
            "--auth-logging=false",
            "--standard-logging=false",
        ],
        {"trust": "/trust"},
        env=[
            env("OAUTH2_PROXY_CLIENT_SECRET", "client"),
            env("OAUTH2_PROXY_COOKIE_SECRET", "cookie"),
        ],
    )

user = dict(
    username="tester",
    enabled=True,
    emailVerified=True,
    email="tester@example.test",
    firstName="Test",
    lastName="User",
    credentials=[dict(type="password", value=password.read_text(), temporary=False)],
)
admin = root / "manager.oidc"
if not admin.exists():
    admin.write_text(secrets.token_urlsafe(32))
clients.append(
    dict(
        clientId="manager",
        publicClient=False,
        standardFlowEnabled=False,
        serviceAccountsEnabled=True,
        secret=admin.read_text(),
    )
)
manager = dict(
    username="service-account-manager",
    enabled=True,
    serviceAccountClientId="manager",
    clientRoles={"realm-management": ["manage-clients", "view-clients"]},
)
apply("Secret", "manager", stringData={"client": admin.read_text()})
realm = dict(
    realm="local",
    enabled=True,
    clients=clients,
    users=[user, manager],
    accessTokenLifespan=300,
)
apply("Secret", "realm", stringData={"local-realm.json": json.dumps(realm)})
apply(
    "ConfigMap",
    "config",
    data={
        "envoy.yaml": Path(__file__)
        .with_name("envoy.yaml")
        .read_text()
        .replace("hypershell.localhost", domain),
        "apps.json": json.dumps(
            dict(
                Domain="apps." + domain,
                Issuer=issuer,
                IssuerCA="/trust/edge.crt",
                Gateways=configs,
                AdminID="manager",
                AdminSecretFile="/manager/client",
            )
        ),
    },
)
container(
    "sso",
    "quay.io/keycloak/keycloak:26.7.2",
    [
        "start-dev",
        "--import-realm",
        "--http-host=127.0.0.1",
        "--hostname=https://" + sso + ":8444",
        "--proxy-headers=xforwarded",
    ],
    {"realm": "/opt/keycloak/data/import"},
    1000,
)
container(
    "controller",
    sys.argv[2],
    ["apps", "/config/apps.json"],
    {
        "manager": "/manager",
        "access": "/run/apps",
        **{g: "/" + g for g in gateways},
        "trust": "/trust",
        "config": "/config",
        "api": "/var/run/secrets/kubernetes.io/serviceaccount",
    },
)
container(
    "envoy",
    "envoyproxy/envoy:v1.37.4",
    ["-c", "/config/envoy.yaml", "--concurrency", "2", "--log-level", "warning"],
    {"edge": "/edge", "config": "/config", "trust": "/trust"},
    command=["/usr/local/bin/envoy"],
)
for name in ["manager", *gateways, "edge", "realm"]:
    volumes.append(
        dict(
            name=name,
            secret=dict(secretName=("reader-" + name if name in gateways else name)),
        )
    )
for name in ["config", "trust"]:
    volumes.append(dict(name=name, configMap=dict(name=name)))
volumes.append(
    dict(
        name="api",
        projected=dict(
            sources=[
                dict(serviceAccountToken=dict(path="token", expirationSeconds=3600)),
                dict(
                    configMap=dict(
                        name="kube-root-ca.crt",
                        items=[dict(key="ca.crt", path="ca.crt")],
                    )
                ),
            ]
        ),
    )
)
volumes.append(dict(name="access", emptyDir={"medium": "Memory"}))
spec = dict(
    securityContext={"fsGroup": 65532},
    serviceAccountName="discovery",
    automountServiceAccountToken=False,
    volumes=volumes,
    containers=containers,
    hostAliases=[dict(ip="127.0.0.1", hostnames=[sso])],
    terminationGracePeriodSeconds=3,
)
labels = dict(app="ingress")
apply(
    "Deployment",
    "ingress",
    api="apps/v1",
    spec=dict(
        replicas=1,
        selector=dict(matchLabels=labels),
        template=dict(metadata=dict(labels=labels), spec=spec),
    ),
)
