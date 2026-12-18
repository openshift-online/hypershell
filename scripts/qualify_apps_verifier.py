#!/usr/bin/env python3
"""Read-only hyp0 application verifier qualification. See deploy/components/sandbox-services/verifier-qualification.md."""

import argparse
from datetime import datetime, timezone
import json
import re
import subprocess
import sys
import time

TARGETS = {"hyp0": "IBM 00", "hyp0-spoke1": "IBM 00", "hyp0-spoke0": "AWS 00", "hyp0-spoke2": "IBM 04"}
APPS = "hypershell-apps"
GATEWAY = "gateway.networking.k8s.io/gateway-name=hypershell-apps"
CONTROLLER = "hypershell-controller"
PROBE = "hypershell-services-supervisor-probe"
PARENT = "hypershell-services-endpoints"
UID = re.compile(r"[a-f0-9-]{36}")
IMAGE = re.compile(r"[a-zA-Z0-9._:/-]+@sha256:[a-f0-9]{64}")
WORKSPACE = re.compile(r"(openshell-[0-9a-f]{16})-([a-z0-9][a-z0-9-]{0,35})")
POD = re.compile(r"[a-z0-9][a-z0-9.-]{0,252}")


class Failed(Exception):
    pass


def require(condition, reason):
    if not condition:
        raise Failed(reason)


def execute(argv):
    # Never forward tool output to the terminal, including on timeouts.
    try:
        return subprocess.run(
            argv,
            stdin=subprocess.DEVNULL,
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
            text=True,
            timeout=24,
            check=False,
        )
    except (OSError, subprocess.TimeoutExpired, UnicodeError) as exc:
        raise Failed("tool unavailable, timed out or returned invalid output") from exc


class Cluster:
    def __init__(self, context):
        require(context and not context.startswith("-"), "explicit context required")
        self.cmd = ["oc", "--context", context, "--request-timeout=18s"]

    def read(self, *args):
        result = execute(self.cmd + list(args))
        require(result.returncode == 0, "OpenShift read failed for " + args[0] + " " + args[1])
        return result.stdout

    def get(self, resource, ns=None, *args):
        flags = ["-n", ns] if ns else []
        return json.loads(self.read("get", resource, *flags, *args, "-o", "json"))

    def can(self, account_ns, account, ns, *args):
        # Include inherited group grants. A denied impersonation or failed API
        # request must not count as proof that a subject lacks permission.
        result = execute(
            self.cmd
            + [
                "auth",
                "can-i",
                *args,
                "-n",
                ns,
                "--as=system:serviceaccount:" + account_ns + ":" + account,
                "--as-group=system:authenticated",
                "--as-group=system:serviceaccounts",
                "--as-group=system:serviceaccounts:" + account_ns,
            ]
        )
        answer = result.stdout.strip()
        if result.returncode == 0 and answer == "yes":
            return True
        require(
            result.returncode == 1 and (answer == "no" or answer.startswith("no - ")),
            "permission check inconclusive",
        )
        return False


def ready(obj, condition="Ready"):
    return any(v["type"] == condition and v["status"] == "True" for v in obj["status"]["conditions"])


def replicas(cluster):
    return [
        p
        for p in cluster.get("pods", APPS, "-l", GATEWAY)["items"]
        if not p["metadata"].get("deletionTimestamp") and ready(p)
    ]


def identity(pod):
    return pod["metadata"]["uid"], tuple(sorted(s["containerID"] for s in pod["status"]["containerStatuses"]))


def local_filter(spec, installation):
    patches = spec["configPatches"]
    clusters = [p["patch"]["value"] for p in patches if p["applyTo"] == "CLUSTER"]
    name = "hypershell-service-authz." + installation
    require(len(clusters) == 1, "expected one local authorization cluster")
    target = clusters[0]
    endpoints = target["load_assignment"]["endpoints"]
    require(
        target["name"] == name
        and target["type"] == "STATIC"
        and len(endpoints) == 1
        and len(endpoints[0]["lb_endpoints"]) == 1,
        "unexpected authorization destination",
    )
    address = endpoints[0]["lb_endpoints"][0]["endpoint"]["address"]["socket_address"]
    require(
        address["address"] == "127.0.0.1"
        and address["port_value"] == 9446
        and target["transport_socket"]["typed_config"]["sni"]
        == "apps-verifier.hypershell-apps.svc.cluster.local",
        "authorization must stay in the Envoy pod",
    )
    filters = [p["patch"]["value"] for p in patches if p["applyTo"] == "HTTP_FILTER"]
    require(
        [f["name"] for f in filters] == ["envoy.filters.http.ext_authz", "envoy.filters.http.ext_proc"]
        and all(f["typed_config"]["grpc_service"]["envoy_grpc"]["cluster_name"] == name for f in filters)
        and filters[0]["typed_config"]["encode_raw_headers"] is True
        and filters[1]["typed_config"]["processing_mode"]["response_trailer_mode"] == "SEND",
        "local authorization or stream monitor missing",
    )


def check_pods(cluster, opt):
    gateway = cluster.get("gateway.gateway.networking.k8s.io/" + APPS, APPS)
    require(all(ready(gateway, c) for c in ("Accepted", "Programmed")), "Gateway unavailable")
    require(
        any(
            listener["hostname"] == "*.apps." + opt.installation + ".infra.hypershell.app"
            for listener in gateway["spec"]["listeners"]
        ),
        "installation listener absent",
    )
    cm = cluster.get("configmap/hypershell-authz-mounts", APPS)
    require(
        cm["metadata"]["annotations"]["hypershell.app/verifier-image"] == opt.verifier_image,
        "incorrect promoted verifier pin",
    )
    pods = replicas(cluster)
    require(len(pods) >= 2, "fewer than two ready ingress replicas")
    for pod in pods:
        spec = pod["spec"]
        sidecars = [c for c in spec["containers"] if c["name"] == "apps-verifier"]
        require(
            len(sidecars) == 1
            and sidecars[0]["image"] == opt.verifier_image
            and sidecars[0]["args"] == ["apps-verifier"],
            "unexpected verifier sidecar",
        )
        volumes = {v["name"]: v for v in spec["volumes"]}
        mounts = sidecars[0]["volumeMounts"]
        require(
            len(mounts) == 2
            and {m["name"] for m in mounts} == {"verifier-material", "verifier-empty"}
            and all(m.get("readOnly") and "subPath" not in m for m in mounts)
            and "emptyDir" in volumes["verifier-empty"]
            and any(
                m["name"] == "verifier-empty"
                and m["mountPath"] == "/var/run/secrets/kubernetes.io/serviceaccount"
                for m in mounts
            )
            and "serviceAccountToken" not in json.dumps(volumes["verifier-material"]),
            "unexpected credentials mounted on sidecar",
        )
        require(
            sidecars[0]["securityContext"]["runAsNonRoot"]
            and "ALL" in sidecars[0]["securityContext"]["capabilities"]["drop"],
            "verifier security context mismatch",
        )
    for svc in cluster.get("services", APPS)["items"]:
        for port in svc["spec"].get("ports", []):
            require(
                not {str(port.get(k)) for k in ("port", "targetPort")} & {"9444", "9446", "15000"},
                "a Service exposes verifier or Envoy admin",
            )
    mode = {
        "stage": None,
        "shadow": "shadow",
        "enforce": "enforce",
        "retired": "enforce",
        "local": "enforce",
    }[opt.phase]
    all_pods = list(pods)
    for ns, name in [(opt.installation, CONTROLLER), (APPS, "apps-inventory")]:
        workload = cluster.get("deployment/" + name, ns)
        status = workload["status"]
        desired = workload["spec"]["replicas"]
        require(
            desired > 0
            and status["observedGeneration"] == workload["metadata"]["generation"]
            and status["updatedReplicas"] == status["availableReplicas"] == desired,
            "deployment rollout incomplete",
        )
        live = cluster.get("pods", ns, "-l", "app=" + name)["items"]
        require(len(live) == desired and all(ready(p) for p in live), "workload pods unready")
        all_pods.extend(live)
        for p in live:
            spec = p["spec"]
            require(spec["serviceAccountName"] == name, "wrong service account")
            container = (
                next(c for c in spec["containers"] if c["name"] == "controller")
                if name == CONTROLLER
                else spec["containers"][0]
            )
            require(container["image"] == opt.controller_image, "controller or inventory image drift")
            if name == CONTROLLER:
                configured = [
                    e.get("value")
                    for e in container.get("env", [])
                    if e["name"] == "HYPERSHELL_APPS_VERIFIER_MODE"
                ]
                require(configured == ([] if mode is None else [mode]), "controller mode drift")
                local = [
                    e.get("value")
                    for e in container.get("env", [])
                    if e["name"] == "HYPERSHELL_APPS_LOCAL_AUTHORIZATION"
                ]
                require(local == (["true"] if opt.phase == "local" else []), "local authorization mode drift")
    if opt.phase == "local":
        name = "envoyfilter.networking.istio.io/hsapp-client-tls-authz-" + opt.installation
        local_filter(cluster.get(name, APPS)["spec"], opt.installation)
    return {p["metadata"]["name"] for p in pods}, {identity(p) for p in all_pods}


def certs(cluster, installation):
    result = {}
    for ns, name in [
        ("cert-manager", "apps-verifier-root"),
        (APPS, "apps-verifier"),
        (APPS, "apps-inventory"),
        (installation, "apps-verifier-client"),
    ]:
        cert = cluster.get("certificate.cert-manager.io/" + name, ns)
        require(ready(cert), "verification certificate unavailable")
        result[name] = cert["status"]["revision"]
    return result


def active_parent(parent, generation):
    ref = parent["parentRef"]
    return (
        ref.get("kind", "Gateway") == "Gateway"
        and ref.get("group", "gateway.networking.k8s.io") == "gateway.networking.k8s.io"
        and ref.get("namespace") == ref["name"] == APPS
        and {"Accepted", "ResolvedRefs"}
        <= {
            condition["type"]
            for condition in parent.get("conditions", [])
            if condition["status"] == "True" and condition.get("observedGeneration") == generation
        }
    )


def permission_checks(cluster, opt):
    ns = opt.installation
    retired = opt.phase in ("retired", "local")
    for role, expected in [(PARENT, True), (PROBE, not retired)]:
        require(
            cluster.can(ns, CONTROLLER, ns, "bind", "clusterroles.rbac.authorization.k8s.io/" + role)
            == expected,
            "role binding privilege mismatch",
        )
    if retired:
        roles = cluster.read("get", "clusterroles", "-o", "name").splitlines()
        require(not any(r.endswith("/" + PROBE) for r in roles), "obsolete probe role remains")
    namespaces = [
        n["metadata"]["name"]
        for n in cluster.get("namespaces", None, "-l", "openshell.ai/managed-by=openshell")["items"]
        if WORKSPACE.fullmatch(n["metadata"]["name"])
    ]
    require(set(opt.workspaces).issubset(namespaces), "workspace not managed")
    for target in [APPS] + namespaces:
        allowed = cluster.can(ns, CONTROLLER, target, "create", "pods", "--subresource=portforward")
        if retired:
            require(not allowed, "controller retains pod streaming privilege")
            require(
                not cluster.can(ns, CONTROLLER, target, "get", "pods", "--subresource=portforward"),
                "controller retains GET stream privilege",
            )
        elif target == APPS or opt.phase == "shadow" and target in opt.workspaces:
            require(allowed, "legacy verification permission absent before cutover")
        require(
            not cluster.can(APPS, "apps-inventory", target, "create", "pods", "--subresource=portforward"),
            "inventory can open a pod stream",
        )
    pod_ips = set()
    for workspace, pod in opt.workspaces.items():
        obj = cluster.get("pod/" + pod, workspace)
        require(
            ready(obj) and obj["metadata"]["labels"]["openshell.ai/boundary-role"] == "supervisor",
            "expected ready managed supervisor",
        )
        pod_ips.add(obj["status"]["podIP"])
        gateway, _ = WORKSPACE.fullmatch(workspace).groups()
        owner = cluster.get("namespace/" + gateway)["metadata"]["labels"]["hypershell.redhat.io/instance"]
        require(owner == ns, "canary gateway belongs to another installation")
        require(
            cluster.can(ns, CONTROLLER, gateway, "create", "endpointslices.discovery.k8s.io"),
            "EndpointSlice grant missing",
        )
    endpoints = set()
    for label in (opt.public, opt.protected):
        route = cluster.get("httproute.gateway.networking.k8s.io/hsapp-" + label, gateway)
        require(
            route["spec"]["hostnames"] == [label + ".apps." + ns + ".infra.hypershell.app"]
            and route["metadata"]["labels"]["hypershell.io/app-controller"] == ns
            and any(
                active_parent(parent, route["metadata"]["generation"])
                for parent in route["status"]["parents"]
            ),
            "unaccepted or unrelated canary HTTPRoute",
        )
        backend = cluster.get("endpointslice.discovery.k8s.io/hsapp-" + label, gateway)
        require(
            len(backend["endpoints"]) == 1 and backend["endpoints"][0]["conditions"]["ready"],
            "invalid canary endpoint",
        )
        endpoints.update(backend["endpoints"][0]["addresses"])
    require(endpoints == pod_ips and len(pod_ips) == 2, "canary endpoints do not match both supervisors")
    print("effective permissions checked across", len(namespaces), "managed workspace namespaces")


def shadow_checks(log, replicas, workspaces):
    seen, checked = set(), set()
    for line in log.splitlines():
        # Accept Go slog text and JSON. Never print a line or its values.
        if "_shadow_" not in line:
            continue
        vals = (
            json.loads(line)
            if line.startswith("{")
            else dict(re.findall(r'([a-z]+)="?([a-zA-Z0-9_.-]+)', line))
        )
        event = vals.get("event")
        require(
            event
            not in {
                "envoy_shadow_error",
                "envoy_shadow_mismatch",
                "listener_shadow_error",
                "listener_shadow_invalid",
                "listener_shadow_mismatch",
            },
            "shadow evidence failed or differed",
        )
        if (
            event == "envoy_shadow_match"
            and str(vals.get("client")).lower() == "true"
            and int(vals["routes"])
            and int(vals["upstreams"]) >= 2
        ):
            seen.add(vals["replica"])
        if event == "listener_shadow_match":
            checked.add((vals["gateway"], vals["pod"]))
    require(replicas <= seen, "missing successful comparison on a current Envoy replica")
    for ns, pod in workspaces.items():
        require((WORKSPACE.fullmatch(ns)[1], pod) in checked, "supervisor comparison missing")


def canary(installation, host, expected):
    require(re.fullmatch(r"[a-z2-7]{16}", host), "invalid canary label")
    result = execute(
        [
            "curl",
            "--disable",
            "--silent",
            "--noproxy",
            "*",
            "--max-time",
            "8",
            "--proto",
            "=https",
            "--tlsv1.3",
            "--tls-max",
            "1.3",
            "--curves",
            "X25519MLKEM768",
            "--http2",
            "--output",
            "/dev/null",
            "--write-out",
            "%{http_version} %{http_code}",
            "https://" + host + ".apps." + installation + ".infra.hypershell.app/",
        ]
    )
    return result.returncode == 0 and result.stdout.strip() in {"2 " + code for code in expected}


def run(opt):
    cluster = Cluster(opt.context)
    require(
        cluster.get("clusterversion/version")["spec"]["clusterID"] == opt.cluster_id,
        "unexpected cluster identity",
    )
    replicas_before, pods_before = check_pods(cluster, opt)
    revisions = certs(cluster, opt.installation)
    permission_checks(cluster, opt)
    since = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    print("watching", opt.installation, TARGETS[opt.installation], opt.phase, "from", since, flush=True)
    counts = [len(replicas_before)]
    failures = samples = 0
    end = time.monotonic() + opt.seconds
    while time.monotonic() < end:
        for host, expected in [(opt.public, {"200"}), (opt.protected, {"302", "303", "307"})]:
            samples += 1
            if not canary(opt.installation, host, expected):
                failures += 1
        counts.append(len(replicas(cluster)))
        time.sleep(3)
    current, pods_after = check_pods(cluster, opt)
    after = certs(cluster, opt.installation)
    print("HTTP/2 checks", samples, "failures", failures, "ready replicas", min(counts), "to", max(counts))
    require(samples > 0 and failures == 0 and min(counts) >= 1, "availability gate failed")
    if opt.expect_scale:
        require(
            any((a < b if opt.expect_scale == "up" else a > b) for a, b in zip(counts, counts[1:])),
            "expected replica change absent",
        )
    if opt.expect_rotation:
        for ns, selector, container in [
            (APPS, GATEWAY, "apps-verifier"),
            (APPS, "app=apps-inventory", "apps-inventory"),
            (opt.installation, "app=" + CONTROLLER, "controller"),
        ]:
            logs = cluster.read(
                "logs",
                "-n",
                ns,
                "-l",
                selector,
                "-c",
                container,
                "--tail=-1",
                "--since-time=" + since,
                "--max-log-requests=50",
            )
            require(
                "verifier_reload" in logs and "verifier_reload_error" not in logs,
                "credential reload absent or failed",
            )
        require(
            pods_before == pods_after and after[opt.expect_rotation] > revisions[opt.expect_rotation],
            "certificate revision unchanged or pod incarnation changed",
        )
    if opt.phase == "shadow":
        log = cluster.read(
            "logs",
            "-n",
            opt.installation,
            "-l",
            "app=" + CONTROLLER,
            "-c",
            "controller",
            "--tail=-1",
            "--since-time=" + since,
        )
        shadow_checks(log, current, opt.workspaces)
    print("PASS for observed checks only")


def arguments():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    for name in ("context", "cluster-id", "controller-image", "verifier-image", "protected", "public"):
        parser.add_argument("--" + name, required=True)
    parser.add_argument("--installation", choices=TARGETS, required=True)
    parser.add_argument("--phase", choices=("stage", "shadow", "enforce", "retired", "local"), required=True)
    parser.add_argument("--supervisor", metavar="NAMESPACE/POD", action="append", required=True)
    parser.add_argument("--seconds", type=int, default=390)
    expectation = parser.add_mutually_exclusive_group()
    expectation.add_argument("--expect-scale", choices=("up", "down"))
    expectation.add_argument(
        "--expect-rotation",
        choices=("apps-verifier", "apps-verifier-client", "apps-verifier-root", "apps-inventory"),
    )
    opt = parser.parse_args()
    require(
        UID.fullmatch(opt.cluster_id)
        and IMAGE.fullmatch(opt.verifier_image)
        and IMAGE.fullmatch(opt.controller_image),
        "expected cluster UUID and two immutable image references",
    )
    require(opt.seconds >= (360 if opt.phase == "shadow" else 60), "observation too short")
    require(
        opt.protected != opt.public
        and all(re.fullmatch(r"[a-z2-7]{16}", label) for label in [opt.public, opt.protected]),
        "two distinct active service labels required",
    )
    require(not opt.expect_rotation or opt.phase != "stage", "rotation requires an active verifier")
    opt.workspaces = {}
    for item in opt.supervisor:
        ns, _, name = item.partition("/")
        require(WORKSPACE.fullmatch(ns) and POD.fullmatch(name), "invalid supervisor reference")
        opt.workspaces[ns] = name
    gateways = {WORKSPACE.fullmatch(ns)[1] for ns in opt.workspaces}
    require(
        len(gateways) == 1
        and next(iter(gateways)) + "-default" in opt.workspaces
        and len(set(opt.workspaces.values())) == len(opt.workspaces) == 2,
        "use distinct default and non-default supervisor pods on the same gateway",
    )
    return opt


if __name__ == "__main__":
    try:
        run(arguments())
    except Failed as exc:
        sys.exit("FAIL " + str(exc))
    except (ValueError, KeyError, TypeError, IndexError, StopIteration):
        sys.exit("FAIL invalid or missing live evidence")
