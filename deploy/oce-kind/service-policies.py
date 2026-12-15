#!/usr/bin/env python3
"""Run OCE's service-policies.py and point it at this HyperShell gateway.

OCE's helper selects the managed Workspace namespaces of its own quickstart
gateway, whose OpenShell gateway ID is the fixed "openshell-gateway". A
HyperShell managed gateway derives its ID from its namespace instead
(openshell-<16 hex digits> has ID <16 hex digits>), and OpenShell names each
Workspace namespace openshell-<gateway ID>-<workspace>. Without this rewrite the
supervisor-to-gateway grant matches no namespace and sandboxes never start.

The upstream helper is expected next to this file as oce-service-policies.py.
Arguments are passed through unchanged.
"""
import json
from pathlib import Path
import re
import subprocess
import sys

UPSTREAM_ID = "openshell-gateway"
args = sys.argv[1:]
if "--openshell-namespace" not in args:
    raise SystemExit("--openshell-namespace is required to select the HyperShell gateway")
gateway_namespace = args[args.index("--openshell-namespace") + 1]
match = re.fullmatch(r"openshell-([a-f0-9]{16})", gateway_namespace)
if not match:
    raise SystemExit("--openshell-namespace must be a HyperShell-created openshell-<16 hex digits> namespace")
gateway_id = match.group(1)
upstream = Path(__file__).with_name("oce-service-policies.py")
result = subprocess.run([sys.executable, str(upstream), *args], stdout=subprocess.PIPE, text=True)
if result.returncode != 0:
    # Keep the upstream exit status: callers branch on it (for example the
    # activation retry treats a network failure differently from bad input).
    sys.exit(result.returncode)
document = json.loads(result.stdout)


def rewrite(value):
    if isinstance(value, list):
        return [rewrite(item) for item in value]
    if not isinstance(value, dict):
        return value
    labels = {key: rewrite(item) for key, item in value.items()}
    if labels.get("openshell.ai/gateway-id") == UPSTREAM_ID:
        labels["openshell.ai/gateway-id"] = gateway_id
        name = labels.get("kubernetes.io/metadata.name", "")
        prefix = f"openshell-{UPSTREAM_ID}-"
        if name.startswith(prefix):
            labels["kubernetes.io/metadata.name"] = f"openshell-{gateway_id}-" + name[len(prefix):]
    return labels


document = rewrite(document)
print(json.dumps(document, indent=2))
