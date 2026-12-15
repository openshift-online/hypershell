# Verifies: OSG-ROUT-18.02
"""Exercise an unmodified OpenShell client and a fresh callback URL."""

import json
import os
import subprocess
import time

import check

w = check.root
os.environ["XDG_CONFIG_HOME"] = str(w / "xdg")
cli = [w / "os", "-g", "blue", "service"]
kubectl = [
    "kubectl",
    "--kubeconfig",
    w / "config",
    "--context=kind-hsapps",
    "-n",
    "apps",
]


def expose():
    output = subprocess.check_output(cli + ["expose", "demo", "8000", "fresh"]).decode()
    assert url in output


def wait(status):
    for _ in range(60):
        try:
            code = check.request(url)[0]
        except subprocess.CalledProcessError:
            time.sleep(0.5)
            continue
        if code == status:
            return
        time.sleep(0.5)
    raise AssertionError(f"expected {status}")


host = check.host("blue", "fresh")
url = "https://" + host + "/"
wait(404)
expose()
wait(302)
time.sleep(3)
check.login("blue", "fresh")
prefix = kubectl + ["exec", "deploy/ingress", "-c", "controller", "--", "/controller"]
rows = json.loads(subprocess.check_output(prefix + ["apps-list"]))
version = next(r["version"] for r in rows if r["host"] == host)
subprocess.run(
    kubectl
    + [
        "exec",
        "deploy/ingress",
        "-c",
        "controller",
        "--",
        "/controller",
        "apps-access",
        host,
        "public",
        version,
    ],
    check=True,
)
status, _, body = check.request(
    url,
    [
        "Cookie: session=client",
        "Authorization: Bearer invalid",
        "X-HyperShell-User-ID: spoof",
        "X-HyperShell-Name: fake",
    ],
)
assert (
    status == 200 and body.strip() == b"gateway=blue uid= profile= credentials=false"
), status
print("public override passed, no identity or credentials")
subprocess.run(cli + ["delete", "demo", "fresh"], check=True)
wait(404)
expose()
wait(302)
assert (
    subprocess.run(
        prefix + ["apps-access", host, "public", version], capture_output=True
    ).returncode
    != 0
)
assert check.request(url)[0] == 302
print("withdrawal and secure recreation passed")
subprocess.run(cli + ["delete", "demo", "fresh"], check=True)
wait(404)
