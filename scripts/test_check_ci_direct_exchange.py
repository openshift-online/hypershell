"""Tests for the PLAT-CITR-22 check against a direct Keycloak CI exchange.

Fixture strings are built from parts so this file does not match the check.
"""

import contextlib
import importlib.util
import io
import os
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest import mock


SCRIPT_PATH = Path(__file__).with_name("check_ci_direct_exchange.py")
SPEC = importlib.util.spec_from_file_location("check_ci_direct_exchange", SCRIPT_PATH)
CHECKER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CHECKER)

GRANT = "urn:ietf:params:oauth:grant-type:" + "token-exchange"
GRANT_ENCODED_UPPER = "urn%3Aietf%3Aparams%3Aoauth%3Agrant-type%3A" + "token-exchange"
GRANT_ENCODED_LOWER = "urn%3aietf%3aparams%3aoauth%3agrant-type%3a" + "token-exchange"
REQUEST_URL = "ACTIONS_ID_TOKEN_" + "REQUEST_URL"
REQUEST_TOKEN = "ACTIONS_ID_TOKEN_" + "REQUEST_TOKEN"

DIRECT_WORKFLOW = (
    "jobs:\n"
    "  t:\n"
    "    steps:\n"
    "      - run: |\n"
    f'          GH=$(curl -sH "Authorization: bearer ${REQUEST_TOKEN}" "${{{REQUEST_URL}}}&audience=fleet" | jq -r .value)\n'
    "          curl -s https://keycloak.example.com/realms/r/protocol/openid-connect/token \\\n"
    f'            -d grant_type={GRANT} -d subject_token="$GH"\n'
)

TEST_USER_SCRIPT = (
    "#!/usr/bin/env bash\n"
    "# Exchange a Keycloak test user's token for a gateway token.\n"
    'USER_TOKEN=$(curl -s "$KC/token" -d grant_type=password -d username=alice | jq -r .access_token)\n'
    f'curl -s "$KC/token" -d grant_type={GRANT} -d subject_token="$USER_TOKEN"\n'
)

ENCODED_SCRIPT = (
    "#!/usr/bin/env bash\n"
    f'GH=$(curl -s "${{{REQUEST_URL}}}&audience=fleet" | jq -r .value)\n'
    f'curl -s "$KC/token" --data "grant_type={GRANT_ENCODED_UPPER}&subject_token=$GH"\n'
)

BROKER_SCRIPT = (
    "#!/usr/bin/env bash\n"
    f'GH=$(curl -s "${{{REQUEST_URL}}}&audience=fleet" | jq -r .value)\n'
    "jq -n --arg t \"$GH\" '{provider:\"github-actions\",subject_token:$t,audience:\"hypershell-api\"}' |\n"
    '  curl -s -X POST "$API/api/hypershell/v1/ci/token" -H "Content-Type: application/json" --data @-\n'
)


class FindViolationTest(unittest.TestCase):
    # Verifies: PLAT-CITR-22.01
    def test_workflow_that_exchanges_directly_is_reported(self):
        got = CHECKER.find_violation(".github/workflows/x.yml", DIRECT_WORKFLOW)
        self.assertIsNotNone(got)
        self.assertTrue(got.startswith(".github/workflows/x.yml:7: "), got)

    # Verifies: PLAT-CITR-22.02
    def test_exchange_without_ci_token_passes(self):
        self.assertIsNone(CHECKER.find_violation("scripts/kc-user.sh", TEST_USER_SCRIPT))

    # Verifies: PLAT-CITR-22.03
    def test_url_encoded_grant_is_reported_in_either_case(self):
        self.assertIsNotNone(CHECKER.find_violation(".hypershell/x.sh", ENCODED_SCRIPT))
        lower = ENCODED_SCRIPT.replace(GRANT_ENCODED_UPPER, GRANT_ENCODED_LOWER)
        self.assertIsNotNone(CHECKER.find_violation(".hypershell/x.sh", lower))

    def test_broker_request_passes(self):
        self.assertIsNone(CHECKER.find_violation(".hypershell/broker.sh", BROKER_SCRIPT))

    def test_other_ci_token_sources_are_detected(self):
        get_id_token = f"const t = await core.getID" + f"Token('fleet')\nbody.grant_type = '{GRANT}'\n"
        self.assertIsNotNone(CHECKER.find_violation(".github/actions/x/index.js", get_id_token))
        gitlab = f"job:\n  id_" + f"tokens:\n    FLEET:\n      aud: fleet\n  script: curl -d grant_type={GRANT}\n"
        self.assertIsNotNone(CHECKER.find_violation("scripts/ci/.gitlab-ci.yml", gitlab))
        header_only = f"curl -H \"Authorization: bearer ${REQUEST_TOKEN}\" x\ncurl -d grant_type={GRANT}\n"
        self.assertIsNotNone(CHECKER.find_violation("scripts/x.sh", header_only))

    def test_scope_is_the_three_roots(self):
        for path in (".github/workflows/a.yml", ".hypershell/execute-sdlc/a.py", "scripts/a.sh"):
            self.assertTrue(CHECKER.in_scope(path), path)
        for path in ("components/api-server/a.go", "docs/a.md", "tests/e2e/a.go"):
            self.assertFalse(CHECKER.in_scope(path), path)

    def test_checker_and_test_do_not_match_themselves(self):
        for path in (SCRIPT_PATH, Path(__file__)):
            self.assertIsNone(CHECKER.find_violation(path.name, path.read_text(encoding="utf-8")), path)


class MainTest(unittest.TestCase):
    def _run_main(self, files):
        # A Git hook exports GIT_INDEX_FILE and friends; drop them so git in the
        # temporary repository does not read the caller's index.
        clean = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        with tempfile.TemporaryDirectory() as root, mock.patch.dict(os.environ, clean, clear=True):
            subprocess.run(("git", "init", "-q", root), check=True)
            for relative, content in files.items():
                path = Path(root, relative)
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text(content, encoding="utf-8")
            saved = CHECKER.REPOSITORY_ROOT
            CHECKER.REPOSITORY_ROOT = Path(root)
            out, err = io.StringIO(), io.StringIO()
            try:
                with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
                    code = CHECKER.main()
            finally:
                CHECKER.REPOSITORY_ROOT = saved
            return code, out.getvalue()

    # Verifies: PLAT-CITR-22.01, PLAT-CITR-22.03
    def test_fails_and_names_each_file(self):
        code, out = self._run_main(
            {
                ".github/workflows/direct.yml": DIRECT_WORKFLOW,
                ".hypershell/encoded.sh": ENCODED_SCRIPT,
                "scripts/kc-user.sh": TEST_USER_SCRIPT,
                "docs/example.md": DIRECT_WORKFLOW,
            }
        )
        self.assertEqual(1, code)
        self.assertIn(".github/workflows/direct.yml:", out)
        self.assertIn(".hypershell/encoded.sh:", out)
        self.assertNotIn("kc-user.sh", out)
        self.assertNotIn("docs/example.md", out)

    # Verifies: PLAT-CITR-22.02
    def test_passes_without_direct_exchange(self):
        code, out = self._run_main({"scripts/kc-user.sh": TEST_USER_SCRIPT, ".hypershell/broker.sh": BROKER_SCRIPT})
        self.assertEqual(0, code, out)


if __name__ == "__main__":
    unittest.main()
