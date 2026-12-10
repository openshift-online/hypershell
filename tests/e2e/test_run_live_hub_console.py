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
                user_id = IDS["member"] if name.startswith("e2e-console-member-") else IDS["owner"]
                users[name] = {"id": user_id, "username": name, "enabled": True}
                return "https://kc/admin/realms/hypershell/users/" + user_id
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
        env["E2E_RECORD_VIDEO"] = "0"
        prompts = ["hyp0"]
        with patch.dict(os.environ, env, clear=True), \
             patch.dict(GLOBALS, {"kubectl": kubectl, "request": request,
                                  "preflight_tools": lambda _: None}), \
             patch("builtins.input", side_effect=prompts), \
             patch.object(GLOBALS["getpass"], "getpass", side_effect=AssertionError("unexpected password prompt")), \
             patch.object(GLOBALS["secrets"], "token_hex", side_effect=["abc123", "def456"]), \
             patch.object(GLOBALS["secrets"], "token_urlsafe", side_effect=["generated-owner", "generated-member"]), \
             patch.object(GLOBALS["subprocess"], "call", return_value=test_result) as call:
            self.assertEqual(RUNNER["main"](), test_result)
            if not existing:
                test_env = call.call_args.kwargs["env"]
                self.assertEqual(test_env["E2E_OIDC_USERNAME"], "e2e-console-abc123")
                self.assertEqual(test_env["E2E_DEV_USERNAME"], "e2e-console-member-def456")
                self.assertEqual(test_env["E2E_OIDC_PASSWORD"], "generated-owner")
                self.assertEqual(test_env["E2E_DEV_PASSWORD"], "generated-member")
        self.assertEqual(deleted, [] if existing else [IDS["member"], IDS["owner"]])

    def test_video_recording_is_enabled_by_default_and_can_be_disabled(self):
        with patch.dict(os.environ, {}, clear=True):
            self.assertTrue(RUNNER["video_recording_enabled"]())
        with patch.dict(os.environ, {"E2E_RECORD_VIDEO": "0"}, clear=True):
            self.assertFalse(RUNNER["video_recording_enabled"]())

    def test_default_recording_is_forwarded_to_playwright(self):
        owner = {"name": "owner", "password": "pw", "user": {"id": "owner"}}
        member = {"name": "member", "password": "pw", "user": {"id": "member"}}
        with patch.dict(os.environ, {}, clear=True), \
             patch.dict(GLOBALS, {"prepare_identity": unittest.mock.Mock(side_effect=[owner, member]),
                                  "create_identity": unittest.mock.Mock(),
                                  "combine_videos": unittest.mock.Mock()}), \
             patch.object(GLOBALS["subprocess"], "call", return_value=0) as call:
            self.assertEqual(RUNNER["run_suite"]("https://kc", "token", "hyp0", "example", True, []), 0)
            self.assertEqual(call.call_args.kwargs["env"]["E2E_RECORD_VIDEO"], "1")

    def test_created_users_are_deleted_after_success(self):
        self.run_scenario(False, 0)

    def test_created_users_are_deleted_after_test_failure(self):
        self.run_scenario(False, 1)

    def test_existing_users_are_preserved(self):
        self.run_scenario(True, 0)

    def test_generated_username_collision_is_not_reused(self):
        with patch.dict(os.environ, {}, clear=True), \
             patch.dict(GLOBALS, {"request": lambda *args, **kwargs: [{"id": "existing"}]}), \
             patch.object(GLOBALS["secrets"], "token_hex", return_value="collision"):
            with self.assertRaisesRegex(RuntimeError, "already exists"):
                RUNNER["prepare_identity"](
                    "https://kc", "token", "https://kc/users",
                    name_variable="E2E_OIDC_USERNAME", password_variable="E2E_OIDC_PASSWORD",
                    default_name="owner", label="Test", required_roles=("hypershell-users",),
                )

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
