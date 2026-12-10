"""Tests for the live hub runner's identity lifecycle."""

import base64
import json
import os
from pathlib import Path
import runpy
import unittest
from unittest.mock import patch
from urllib.parse import parse_qs, urlsplit

RUNNER = runpy.run_path(str(Path(__file__).with_name("run-live-hub-console.py")))
GLOBALS = RUNNER["main"].__globals__
IDS = {
    "owner": "11111111-1111-4111-8111-111111111111",
    "member": "22222222-2222-4222-8222-222222222222",
}


class RunnerTests(unittest.TestCase):
    def run_scenario(self, existing, test_result):
        users = {
            name: {"id": user_id, "username": name, "enabled": True}
            for name, user_id in IDS.items()
        } if existing else {}
        deleted = []

        def kubectl(*args):
            if args[:2] == ("config", "current-context"):
                return "test"
            if args[:2] == ("get", "namespaces"):
                return json.dumps({"items": [{"metadata": {"name": "hyp0"}}]})
            if "route" in args:
                return "hyp0.infra.hypershell.app"
            if args[:2] == ("auth", "can-i"):
                return "yes"
            if args[:2] == ("get", "--raw=/version"):
                return "{}"
            return json.dumps({"data": {
                "username": base64.b64encode(b"admin").decode(),
                "password": base64.b64encode(b"secret").decode(),
            }})

        def request(url, **kwargs):
            path = urlsplit(url).path
            method = kwargs.get("method")
            if path.endswith("/protocol/openid-connect/token"):
                return {"access_token": "token"}
            if path.endswith("/.well-known/openid-configuration"):
                return {"issuer": "https://keycloak.hyp0.infra.hypershell.app/realms/hypershell"}
            if method == "DELETE":
                deleted.append(path.rsplit("/", 1)[1])
                return None
            if method == "POST" and path.endswith("/users"):
                name = kwargs["data"]["username"]
                users[name] = {"id": IDS[name], "username": name, "enabled": True}
                return "https://kc/admin/realms/hypershell/users/" + IDS[name]
            if method == "POST" and "role-mappings" in path:
                return None
            if "role-mappings" in path:
                return [{"name": "hypershell-users"}, {"name": "gateway:creator"}]
            if "/roles/" in path:
                return {"id": "role-id", "name": path.rsplit("/", 1)[1]}
            if path.endswith("/users"):
                name = parse_qs(urlsplit(url).query)["username"][0]
                return [users[name]] if name in users else []
            raise AssertionError((url, kwargs))

        env = {
            "E2E_OIDC_USERNAME": "owner", "E2E_OIDC_PASSWORD": "owner-password",
            "E2E_DEV_USERNAME": "member", "E2E_DEV_PASSWORD": "member-password",
        } if existing else {}
        prompts = ["hyp0"] if existing else ["hyp0", "owner", "member"]
        passwords = [] if existing else ["pw", "pw", "pw", "pw"]
        with patch.dict(os.environ, env, clear=True), \
             patch.dict(GLOBALS, {"kubectl": kubectl, "request": request,
                                  "preflight_tools": lambda _: None}), \
             patch("builtins.input", side_effect=prompts), \
             patch.object(GLOBALS["getpass"], "getpass", side_effect=passwords), \
             patch.object(GLOBALS["subprocess"], "call", return_value=test_result):
            self.assertEqual(RUNNER["main"](), test_result)
        self.assertEqual(deleted, [] if existing else [IDS["member"], IDS["owner"]])

    def test_created_users_are_deleted_after_success(self):
        self.run_scenario(False, 0)

    def test_created_users_are_deleted_after_test_failure(self):
        self.run_scenario(False, 1)

    def test_existing_users_are_preserved(self):
        self.run_scenario(True, 0)

    def test_missing_environment_user_is_not_created(self):
        with patch.dict(os.environ, {"E2E_OIDC_USERNAME": "missing"}, clear=True), \
             patch.dict(GLOBALS, {"request": lambda *args, **kwargs: []}):
            with self.assertRaisesRegex(RuntimeError, "does not exist"):
                RUNNER["prepare_identity"](
                    "https://kc", "token", "https://kc/users",
                    name_variable="E2E_OIDC_USERNAME", password_variable="E2E_OIDC_PASSWORD",
                    default_name="owner", label="Test", required_roles=("hypershell-users",),
                )


if __name__ == "__main__":
    unittest.main()
