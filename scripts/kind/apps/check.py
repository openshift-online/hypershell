# Verifies: OSG-ROUT-18.01
"""Smoke tests against the disposable Kind ingress. Keep credentials in memory."""

import base64
import hashlib
from http import cookies
import json
from pathlib import Path
import subprocess
import sys
import time
from urllib.parse import urljoin, urlparse, urlencode

from bs4 import BeautifulSoup

root = Path(sys.argv[1])
node = (
    subprocess.check_output(
        [
            "docker",
            "inspect",
            "hsapps-control-plane",
            "--format",
            '{{(index .NetworkSettings.Networks "kind").IPAddress}}',
        ]
    )
    .decode()
    .strip()
)
issuer = "https://sso.hypershell.localhost:8444/realms/local"
password = (root / "test-password").read_text()


def host(g, service):
    raw = "\0".join([g, "default", "demo", service]).encode()
    return (
        base64.b32encode(hashlib.sha256(raw).digest()[:10]).decode().lower()
        + ".apps.hypershell.localhost"
    )


def request(url, headers=(), data=None):
    parsed = urlparse(url)
    assert parsed.scheme == "https" and (
        parsed.hostname == "sso.hypershell.localhost"
        or parsed.hostname.endswith(".apps.hypershell.localhost")
    )
    args = [
        "curl",
        "-q",
        "--noproxy",
        "*",
        "--max-time",
        "10",
        "-s",
        "-i",
        "--cacert",
        str(root / "edge.crt"),
        "--connect-to",
        "::" + node + ":" + ("30444" if parsed.port == 8444 else "30443"),
        "-K",
        "-",
    ]
    options = ["url = " + json.dumps(url)] + [
        "header = " + json.dumps(x) for x in headers
    ]
    if data:
        options.append("data = " + json.dumps(urlencode(data)))
    raw = subprocess.run(
        args,
        input=("\n".join(options) + "\n").encode(),
        capture_output=True,
        check=True,
    ).stdout
    head, _, body = raw.partition(b"\r\n\r\n")
    from email.parser import BytesParser

    status, _, head = head.partition(b"\r\n")
    return int(status.split()[1]), BytesParser().parsebytes(head), body


def access(g):
    status, _, body = request(
        issuer + "/protocol/openid-connect/token",
        data=dict(
            grant_type="password",
            client_id="apps-" + g,
            client_secret=(root / (g + ".oidc")).read_text(),
            username="tester",
            password=password,
            scope="openid email profile",
        ),
    )
    assert status == 200, status
    return json.loads(body)["access_token"]


def login(g, service="web"):
    url = "https://" + host(g, service) + "/"
    jar = {}
    data = None
    for _ in range(12):
        current = urlparse(url).hostname
        store = jar.setdefault(current, {})
        code, h, body = request(
            url, ["Cookie: " + "; ".join(k + "=" + v for k, v in store.items())], data
        )
        data = None
        for cookie in h.get_all("set-cookie", []):
            parsed = cookies.SimpleCookie()
            parsed.load(cookie)
            for k, v in parsed.items():
                if current == host(g, service):
                    assert (
                        k.startswith("__Host-")
                        and v["secure"]
                        and v["httponly"]
                        and not v["domain"]
                        and v["path"] == "/"
                    )
                store[k] = v.value
        if code in (302, 303, 307):
            url = urljoin(url, h["location"])
        elif code == 200 and current == "sso.hypershell.localhost":
            form = BeautifulSoup(body, "html.parser").find("form")
            assert form
            url = form["action"]
            data = dict(username="tester", password=password)
        else:
            assert code == 200 and b"profile=Test User credentials=false" in body, (
                code,
                current,
            )
            print(g, "browser flow and host-only cookie passed")
            return
    raise AssertionError("login redirect loop")


def verify_tls():
    for group, expected in [("X25519MLKEM768", True), ("X25519", False)]:
        name = host("blue", "web")
        probe = subprocess.run(
            [
                "openssl",
                "s_client",
                "-connect",
                node + ":30443",
                "-servername",
                name,
                "-CAfile",
                str(root / "edge.crt"),
                "-verify_hostname",
                name,
                "-verify_return_error",
                "-groups",
                group,
                "-tls1_3",
                "-brief",
            ],
            input=b"",
            capture_output=True,
            timeout=5,
        )
        assert (probe.returncode == 0) == expected, group
        if expected:
            assert b"X25519MLKEM768" in probe.stderr
        else:
            assert b"handshake failure" in probe.stderr
    print("verified hybrid TLS 1.3, rejected classical-only client")


def ready():
    for _ in range(60):
        try:
            if request(issuer + "/.well-known/openid-configuration")[0] == 200 and all(
                request("https://" + host(g, service) + "/")[0] == 302
                for g in ("blue", "green")
                for service in ("web", "rpc")
            ):
                time.sleep(3)
                return
        except subprocess.CalledProcessError:
            pass
        time.sleep(1)
    raise AssertionError("discovery or Keycloak did not become ready")


if __name__ == "__main__":
    ready()
    verify_tls()
    for g in ["blue", "green"]:
        url = "https://" + host(g, "web") + "/"
        token = access(g)
        headers = [
            "Authorization: Bearer " + token,
            "X-HyperShell-User-ID: forged",
            "Cookie: session=client",
        ]
        status, h, body = request(url, headers)
        print(
            g,
            "authenticated HTTP",
            status,
            "profile",
            b"profile=Test User" in body,
            "stripped",
            b"credentials=false" in body,
        )
        assert (
            status == 200
            and ("gateway=" + g).encode() in body
            and b"uid= " not in body
            and b"forged" not in body
            and b"credentials=false" in body
        )
        assert request(url)[0] == 302
        assert request(url + "oauth2/auth")[0] in (403, 404)
        assert request(url, ["Host: " + host(g, "rpc")])[0] == 421
        assert request(url, headers + ["Origin: https://" + host(g, "rpc")])[0] == 403
        other = "green" if g == "blue" else "blue"
        assert request("https://" + host(other, "web") + "/", headers)[0] == 401
        print(g, "denied wrong audience, redirected anonymous browser")
        subprocess.run(
            [
                str(root / "probe"),
                str(root / "edge.crt"),
                host(g, "rpc"),
                host(g, "web"),
                g,
                node + ":30443",
            ],
            input=token.encode(),
            check=True,
        )
        login(g)
