#!/usr/bin/env python3
"""Render the existing OCE OpenShell profile for this HyperShell-owned gateway."""
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
from urllib.parse import urlsplit

state = Path(os.environ["OCE_KIND_STATE"]).resolve()
oce = Path(os.environ["OCE_REPO"]).resolve()
gateway_namespace = os.environ.get("GATEWAY_NAMESPACE")
kube = ["kubectl", "--kubeconfig", str(state / "kubeconfig"), "--context", "kind-hypershell-oce"]


def get(*args):
    return json.loads(subprocess.check_output([*kube, *args, "-o", "json"]))


def write(name, value):
    (state / name).write_text(json.dumps(value, indent=2) + "\n")


def render(name, strings, objects):
    args = ["jq", "-n"]
    for key, value in strings.items():
        args.extend(["--arg", key, value])
    for key, value in objects.items():
        args.extend(["--argjson", key, json.dumps(value)])
    return json.loads(subprocess.check_output([
        *args, "-f", str(oce / "docs/snippets/openshell-quickstart/kubernetes" / name)
    ]))


if not gateway_namespace:
    gateways = get("get", "deployments", "-A", "--field-selector", "metadata.name=openshell-gateway")["items"]
    if len(gateways) != 1:
        raise SystemExit(f"Expected exactly one OpenShell gateway, found {len(gateways)}; complete gateway setup or set GATEWAY_NAMESPACE explicitly.")
    gateway_namespace = gateways[0]["metadata"]["namespace"]
if not re.fullmatch(r"openshell-[a-f0-9]{16}", gateway_namespace):
    raise SystemExit("GATEWAY_NAMESPACE must be a HyperShell-created openshell-<16 hex digits> namespace")

images = json.loads((state / "images.json").read_text())
service = get("-n", gateway_namespace, "get", "service", "openshell-gateway")
# OCE authenticates to the managed gateway as its openshell-admin service account
# (gateway-identity.sh), with OIDC client credentials from the kind Keycloak.
credential = json.loads((state / "gateway-service-account.json").read_text())["credential"]
token_url = urlsplit(credential["token_endpoint"])
if token_url.scheme != "https" or not token_url.hostname:
    raise SystemExit("The gateway service account token endpoint must be an https URL.")
# In-cluster DNS maps the Keycloak host to the HyperShell Gateway's load balancer.
keycloak_address = get("-n", "hypershell-system", "get", "gateway", "hypershell-gw")["status"]["addresses"][0]["value"]
database = get("-n", "external-cloud-db", "get", "service", "postgres")
database_pods = get("-n", "external-cloud-db", "get", "pods", "-l", "app=postgres")
api = get("-n", "default", "get", "service", "kubernetes")
endpoints = get("-n", "default", "get", "endpointslices", "-l", "kubernetes.io/service-name=kubernetes")
api_addresses = sorted({address for item in endpoints["items"] for endpoint in item["endpoints"] for address in endpoint["addresses"]})
api_ports = {port["port"] for item in endpoints["items"] for port in item["ports"]}
assert len(api_ports) == 1, "expected one Kubernetes API backend port"
database_addresses = [database["spec"]["clusterIP"], *[pod["status"]["podIP"] for pod in database_pods["items"]]]


def cluster_ranges():
    """Return the Pod, Service and node ranges OCE Compute must protect (network.excludedCidrs).

    Mirrors OCE's own discovery in scripts/setup-channel-egress, but stops on an
    incomplete inventory instead of warning: this setup owns the whole cluster.
    """
    ranges = set()
    nodes = get("get", "nodes")["items"]
    services = get("get", "servicecidrs")["items"]
    if not nodes or not services:
        raise SystemExit("Cluster range discovery found no nodes or ServiceCIDRs.")
    for node in nodes:
        pod_cidrs = node.get("spec", {}).get("podCIDRs", [])
        if not pod_cidrs:
            raise SystemExit(f"Node {node['metadata']['name']} has no Pod CIDR.")
        ranges.update(ipaddress.ip_network(cidr, strict=True) for cidr in pod_cidrs)
        for address in node.get("status", {}).get("addresses", []):
            if address.get("type") in ("InternalIP", "ExternalIP"):
                ip = ipaddress.ip_address(address["address"])
                ranges.add(ipaddress.ip_network(f"{ip}/{ip.max_prefixlen}"))
    for item in services:
        cidrs = item.get("spec", {}).get("cidrs", [])
        if not cidrs:
            raise SystemExit(f"ServiceCIDR {item['metadata']['name']} has no ranges.")
        ranges.update(ipaddress.ip_network(cidr, strict=True) for cidr in cidrs)
    return [str(network) for network in sorted(ranges, key=lambda n: (n.version, n))]


hostname = "occ-gateway-362888b35fce.envoy-gateway-system.svc.cluster.local"
# Older OCE templates ignore the unused excludedCidrs argument.
installation = render("installation.jq", {
    "cluster": "hypershell-oce", "runtime": images["runtime"], "storageClass": "standard",
    "hostname": hostname, "openshellIP": service["spec"]["clusterIP"],
}, {"proxyCidrs": ["127.0.0.1/32"], "excludedCidrs": cluster_ranges()})
backend = installation["backend"][0]["configuration"]
backend["endpoint"] = f"https://openshell-gateway.{gateway_namespace}.svc:8080"
# The chart mounts the CA bundle and client secret named in values.json at these paths.
backend["rootCertificatePath"] = "/etc/openclaw/openshell/ca.crt"
backend["auth"] = {
    "mode": "oidcClientCredentials", "tokenUrl": credential["token_endpoint"],
    "clientId": credential["client_id"], "audience": credential["audience"],
    "clientSecretPath": "/run/openclaw-development/openshell-client-secret",
}
# OCE's quickstart sets only readWrite, which also drops OCE's default read-only
# paths. HyperShell's OpenShell supervisor then adds its baseline paths and saves
# the result as a new policy version; OCE sees a live policy that differs from
# the one it admitted and fails the revision (SandboxNetworkPolicyConflictError).
# Restore OCE's defaults (OPENSHELL_DEFAULT_*_PATHS in its OpenShell driver):
# they cover every baseline path, and the runtime needs /app.
filesystem = installation["drivers"]["sandbox"]["configuration"]["policy"]["filesystem"]
filesystem["readOnly"] = sorted({*filesystem.get("readOnly", []), "/bin", "/usr", "/lib", "/proc",
                                 "/dev/urandom", "/etc", "/var/log", "/app", "/opt/devtools"})
filesystem["readWrite"] = sorted({*filesystem.get("readWrite", []), "/tmp", "/dev/null"})
compute = installation["drivers"]["compute"]["configuration"]
compute["network"]["providerHarness"]["namespace"] = gateway_namespace
compute["runtime"]["nodeSelector"] = {"oce-role": "control"}
write("installation.json", installation)
values = render("values.jq", {
    "cluster": "hypershell-oce", "controller": images["controller"],
    "email": "admin@oce.localhost", "hostname": hostname,
}, {
    "databaseCidrs": [ip + "/32" for ip in database_addresses],
    "apiCidrs": [ip + "/32" for ip in [api["spec"]["clusterIP"], *api_addresses]],
})
values["cluster"]["port"] = next(iter(api_ports))
values["backend"]["openshell"] = {"oidcSecretName": "occ-openshell-oidc", "caSecretName": "occ-openshell-ca"}
write("values.json", values)
controller_selector = {
    "matchLabels": {"app.kubernetes.io/name": "openclaw-enterprise", "app.kubernetes.io/instance": "oce"},
    "matchExpressions": [{"key": "app.kubernetes.io/component", "operator": "In", "values": ["api", "worker"]}],
}
write("management-policy.json", {
    "apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy",
    "metadata": {"name": "oce-openshell-management", "namespace": "oce-system"},
    "spec": {"podSelector": controller_selector, "policyTypes": ["Egress"], "egress": [{
        "to": [
            {"ipBlock": {"cidr": service["spec"]["clusterIP"] + "/32"}},
            {"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": gateway_namespace}},
             "podSelector": {"matchLabels": service["spec"]["selector"]}},
        ], "ports": [{"protocol": "TCP", "port": 8080}],
    }, {
        "to": [{"ipBlock": {"cidr": keycloak_address + "/32"}}],
        "ports": [{"protocol": "TCP", "port": token_url.port or 443}],
    }]},
})
write("gateway-ingress.json", {
    "apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy",
    "metadata": {"name": "oce-management-client", "namespace": gateway_namespace},
    "spec": {"podSelector": {"matchLabels": service["spec"]["selector"]},
             "policyTypes": ["Ingress"], "ingress": [{
                 "from": [{"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "oce-system"}},
                           "podSelector": controller_selector}],
                 "ports": [{"protocol": "TCP", "port": 8080}],
             }]},
})
(state / "gateway-namespace").write_text(gateway_namespace + "\n")
