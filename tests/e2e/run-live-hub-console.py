#!/usr/bin/env python3
"""Run the browser journey on a confirmed hyp0, hyp1, or hyp2 hub.

Titled video recording is on by default; set E2E_RECORD_VIDEO=0 to disable it.
Set E2E_OIDC_USERNAME and/or E2E_DEV_USERNAME to reuse existing local users;
E2E_OIDC_PASSWORD and E2E_DEV_PASSWORD can supply their passwords.
"""

import base64
import getpass
import json
import os
from pathlib import Path
import secrets
import shutil
import subprocess
import sys
import tempfile
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode
from urllib.parse import urlsplit
from urllib.request import Request, urlopen
from uuid import UUID

ROOT = Path(__file__).resolve().parents[2]
CONSOLE = ROOT / "components" / "web-console"


def combine_videos(manifest, artifact_dir, hub):
    videos = json.loads(manifest.read_text())
    if not videos:
        raise RuntimeError("No executed test videos were recorded")
    paths = [Path(path).resolve(strict=True) for path in videos]
    if any("\n" in str(path) or "\r" in str(path) for path in paths):
        raise RuntimeError("Video paths cannot contain newlines")
    artifact_dir.mkdir(parents=True, exist_ok=True)
    output = artifact_dir / f"{hub}-console-e2e.webm"
    with tempfile.TemporaryDirectory(prefix="console-video-", dir=artifact_dir) as temporary:
        temporary = Path(temporary)
        listing = temporary / "videos.txt"
        listing.write_text("".join(
            "file '" + str(path).replace("'", "'\\''") + "'\n" for path in paths
        ))
        combined = temporary / "combined.webm"
        subprocess.run(["ffmpeg", "-v", "error", "-y", "-f", "concat", "-safe", "0",
                        "-i", str(listing), "-c", "copy", str(combined)], check=True)
        combined.replace(output)
    print(f"Combined video: {output}", flush=True)


def kubectl(*args):
    return subprocess.check_output(
        ["kubectl", "--request-timeout=10s", *args], text=True
    ).strip()


def request(url, *, token=None, data=None, method=None, form=False, return_location=False):
    headers = {}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    if data is not None:
        headers["Content-Type"] = (
            "application/x-www-form-urlencoded" if form else "application/json"
        )
        data = (urlencode(data) if form else json.dumps(data)).encode()
    req = Request(url, data=data, headers=headers, method=method)
    try:
        with urlopen(req, timeout=30) as response:
            if return_location:
                return response.headers.get("Location")
            body = response.read()
            return json.loads(body) if body else None
    except HTTPError as exc:
        raise RuntimeError(f"Keycloak request failed: HTTP {exc.code} ({url})") from exc


def preflight_tools(record_video):
    commands = ["kubectl", "make", "pnpm", "node"] + (["ffmpeg"] if record_video else [])
    missing = [command for command in commands if not shutil.which(command)]
    if missing:
        raise RuntimeError("Missing required commands: " + ", ".join(missing))
    if not (CONSOLE / "node_modules" / ".bin" / "playwright").exists():
        raise RuntimeError("Playwright dependencies are missing; run pnpm install --frozen-lockfile")
    check = subprocess.run(
        ["node", "-e", "const {chromium}=require('@playwright/test'); chromium.launch().then(b => b.close()).catch(e => { console.error(e.message); process.exitCode = 1; })"],
        cwd=CONSOLE, check=False,
    )
    if check.returncode:
        raise RuntimeError("Playwright Chromium could not start; check the browser installation and local permissions")
    mode = os.environ.get("E2E_MODE", "short")
    if mode not in {"short", "long"}:
        raise RuntimeError("E2E_MODE must be short or long")


def video_recording_enabled():
    return os.environ.get("E2E_RECORD_VIDEO", "1") == "1"


def main():
    record_video = video_recording_enabled()
    preflight_tools(record_video)
    context = kubectl("config", "current-context")
    kubectl("get", "--raw=/version")
    namespaces = json.loads(kubectl("get", "namespaces", "-o", "json"))
    hubs = sorted(
        item["metadata"]["name"]
        for item in namespaces["items"]
        if item["metadata"]["name"] in {"hyp0", "hyp1", "hyp2"}
    )
    if len(hubs) != 1:
        raise RuntimeError(f"Expected exactly one hub namespace; found {hubs}")
    hub = hubs[0]
    console_host = kubectl("-n", hub, "get", "route", "hypershell-console", "-o", "jsonpath={.spec.host}")
    kc_host = f"keycloak.{hub}.infra.hypershell.app"
    expected_console = f"{hub}.infra.hypershell.app"
    if console_host != expected_console:
        raise RuntimeError(f"Unexpected console route {console_host!r}; expected {expected_console!r}")
    if kubectl("auth", "can-i", "get", "secret/hypershell-keycloak-bootstrap-admin", "-n", "keycloak-system") != "yes":
        raise RuntimeError("Current Kubernetes identity cannot read the Keycloak bootstrap admin secret")
    print(f"Context: {context}\nHub: {hub}\nConsole: https://{console_host}\nKeycloak: https://{kc_host}")
    print("The test creates and deletes a real gateway and any Keycloak users it creates.")
    if input(f"Type {hub} to confirm this environment: ").strip() != hub:
        raise RuntimeError("Environment not confirmed")

    secret = json.loads(kubectl("-n", "keycloak-system", "get", "secret", "hypershell-keycloak-bootstrap-admin", "-o", "json"))
    admin = base64.b64decode(secret["data"]["username"]).decode()
    password = base64.b64decode(secret["data"]["password"]).decode()
    kc = f"https://{kc_host}"
    token = request(f"{kc}/realms/master/protocol/openid-connect/token", form=True, data={
        "grant_type": "password", "client_id": "admin-cli", "username": admin, "password": password,
    })["access_token"]
    issuer = request(f"{kc}/realms/hypershell/.well-known/openid-configuration")["issuer"]
    if issuer != f"{kc}/realms/hypershell":
        raise RuntimeError(f"Unexpected Keycloak realm issuer: {issuer}")
    del secret

    created_users = []
    try:
        return run_suite(kc, token, hub, console_host, record_video, created_users)
    finally:
        if created_users:
            try:
                # The suite can run longer than an admin access token's lifetime.
                cleanup_token = request(f"{kc}/realms/master/protocol/openid-connect/token", form=True, data={
                    "grant_type": "password", "client_id": "admin-cli", "username": admin, "password": password,
                })["access_token"]
            except (RuntimeError, URLError, OSError, KeyError) as exc:
                names = ", ".join(name for name, _ in created_users)
                raise RuntimeError(f"Could not authenticate to delete temporary users {names}: {exc}") from exc
            failures = []
            for name, user_id in reversed(created_users):
                try:
                    request(f"{kc}/admin/realms/hypershell/users/{user_id}", token=cleanup_token, method="DELETE")
                    print(f"Deleted temporary user {name}.", flush=True)
                except (RuntimeError, URLError, OSError) as exc:
                    failures.append(f"{name}: {exc}")
            if failures:
                raise RuntimeError("Could not delete temporary users: " + "; ".join(failures))


def record_created_user(location, name, created_users):
    try:
        path = urlsplit(location).path
        prefix, user_id = path.rsplit("/", 1)
        if not prefix.endswith("/admin/realms/hypershell/users"):
            raise ValueError("unexpected Location path")
        UUID(user_id)
    except (AttributeError, TypeError, ValueError) as exc:
        raise RuntimeError(f"Created user {name}, but could not identify it for cleanup; inspect Keycloak") from exc
    created_users.append((name, user_id))


def prepare_identity(kc, token, users_url, *, name_variable, password_variable,
                     default_name, label, required_roles):
    supplied_name = os.environ.get(name_variable)
    if supplied_name is not None:
        name = supplied_name.strip()
        if not name:
            raise RuntimeError(f"{name_variable} must not be empty")
    else:
        name = f"{default_name}-{secrets.token_hex(8)}"
        print(f"{name_variable} is not set; generating temporary {label.lower()} user: {name}", flush=True)
    users = request(f"{users_url}?{urlencode({'username': name, 'exact': 'true'})}", token=token)
    if len(users) > 1:
        raise RuntimeError(f"Multiple users matched {name}; refusing to continue")
    if supplied_name is not None:
        if not users:
            raise RuntimeError(f"{name_variable} names a user that does not exist: {name}")
        if not users[0].get("enabled"):
            raise RuntimeError(f"Existing {label.lower()} user {name} is disabled")
        password = os.environ.get(password_variable)
        if password is None:
            password = getpass.getpass(f"{label} password for {name}: ")
        if not password:
            raise RuntimeError(f"{label} password must not be empty")
        effective = request(f"{users_url}/{users[0]['id']}/role-mappings/realm/composite", token=token)
        missing = set(required_roles) - {role["name"] for role in effective}
        if missing:
            raise RuntimeError(f"User {name} is missing required realm roles: {', '.join(sorted(missing))}")
        print(f"Using existing {label.lower()} {name}; its password and roles will not be changed.")
        roles = []
    else:
        if users:
            raise RuntimeError(f"Generated user {name} already exists; retry the run")
        password = secrets.token_urlsafe(32)
        roles = [request(f"{kc}/admin/realms/hypershell/roles/{role}", token=token)
                 for role in required_roles]
    return {"name": name, "password": password, "user": users[0] if users else None, "roles": roles}


def create_identity(plan, label, users_url, token, created_users):
    if plan["user"]:
        return
    name = plan["name"]
    location = request(users_url, token=token, method="POST", return_location=True, data={
        "username": name, "enabled": True,
        "firstName": "Console", "lastName": "Test" if label == "Test" else "Test Member",
        "email": f"{name}@hypershell.local", "emailVerified": True,
        "credentials": [{"type": "password", "value": plan["password"], "temporary": False}],
    })
    record_created_user(location, name, created_users)
    users = request(f"{users_url}?{urlencode({'username': name, 'exact': 'true'})}", token=token)
    if len(users) != 1 or users[0]["id"] != created_users[-1][1]:
        raise RuntimeError(f"Created user {name} does not match the Keycloak response")
    request(f"{users_url}/{users[0]['id']}/role-mappings/realm", token=token, method="POST",
            data=[{"id": role["id"], "name": role["name"]} for role in plan["roles"]])
    print(f"Created temporary {label.lower()} user {name}.")


def run_suite(kc, token, hub, console_host, record_video, created_users):
    users_url = f"{kc}/admin/realms/hypershell/users"
    owner = prepare_identity(kc, token, users_url, name_variable="E2E_OIDC_USERNAME",
                             password_variable="E2E_OIDC_PASSWORD", default_name="e2e-console",
                             label="Test", required_roles=("hypershell-users", "gateway:creator"))
    member = prepare_identity(kc, token, users_url, name_variable="E2E_DEV_USERNAME",
                              password_variable="E2E_DEV_PASSWORD", default_name="e2e-console-member",
                              label="Member", required_roles=("hypershell-users",))
    if member["name"] == owner["name"]:
        raise RuntimeError("The member and gateway owner must be different users")
    # Resolve both identities and their prerequisites before creating either one.
    create_identity(owner, "Test", users_url, token, created_users)
    create_identity(member, "Member", users_url, token, created_users)
    username, test_password = owner["name"], owner["password"]
    member_name, member_password = member["name"], member["password"]
    del token
    env = os.environ.copy()
    env["E2E_RECORD_VIDEO"] = "1" if record_video else "0"
    env.update({"E2E_CONSOLE_URL": f"https://{console_host}", "E2E_INFRA_DRIVER": "openshift",
                "E2E_LOCAL_KEYCLOAK_ORIGIN": kc,
                "E2E_SEED_CLUSTER_NAME": f"{hub}-hub", "E2E_OIDC_USERNAME": username,
                "E2E_OIDC_PASSWORD": test_password, "E2E_DEV_USERNAME": member_name,
                "E2E_DEV_PASSWORD": member_password, "E2E_PLACEMENT_PROVIDER": "ibm",
                "E2E_MODE": env.get("E2E_MODE", "short")})
    if not record_video:
        return subprocess.call(["make", "e2e-console"], cwd=ROOT, env=env)
    artifact_dir = Path(env.get("E2E_CONSOLE_ARTIFACT_DIR", "../../e2e-console-artifacts"))
    if not artifact_dir.is_absolute():
        artifact_dir = (CONSOLE / artifact_dir).resolve()
    with tempfile.TemporaryDirectory(prefix="console-video-manifest-") as temporary:
        manifest = Path(temporary) / "videos.json"
        env["E2E_VIDEO_MANIFEST"] = str(manifest)
        result = subprocess.call(["make", "e2e-console"], cwd=ROOT, env=env)
        try:
            combine_videos(manifest, artifact_dir, hub)
        except (OSError, ValueError, RuntimeError, subprocess.CalledProcessError) as exc:
            print(f"Could not combine test videos: {exc}", file=sys.stderr)
            return result or 1
        return result


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (RuntimeError, URLError, subprocess.CalledProcessError, KeyError, ValueError, OSError) as exc:
        print(f"Error: {exc}", file=sys.stderr)
        sys.exit(1)
