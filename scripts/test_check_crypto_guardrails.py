"""Tests for the SEC-STD-05 cryptographic guardrail check."""

import importlib.util
import unittest
from pathlib import Path


SCRIPT_PATH = Path(__file__).with_name("check_crypto_guardrails.py")
SPEC = importlib.util.spec_from_file_location("check_crypto_guardrails", SCRIPT_PATH)
CHECKER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CHECKER)


class CryptoGuardrailsTest(unittest.TestCase):
    # Verifies: SEC-STD-05.01
    def test_rejects_pinned_go_tls_settings(self):
        content = (
            "cfg := &tls.Config{\n"
            "\tCurvePreferences: []tls.CurveID{tls.X25519},\n"
            "\tCipherSuites: suites,\n"
            "\tMaxVersion: tls.VersionTLS12,\n"
            "}\n"
        )
        self.assertEqual(
            {
                ("pkg/a.go", 2): {"pinned TLS CurvePreferences"},
                ("pkg/a.go", 3): {"pinned TLS CipherSuites"},
                ("pkg/a.go", 4): {"pinned maximum TLS version"},
            },
            CHECKER.find_matches("pkg/a.go", content),
        )

    # Verifies: SEC-STD-05.01
    def test_allows_go_tls_minimum_only(self):
        content = "cfg := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}\n"
        self.assertEqual({}, CHECKER.find_matches("pkg/a.go", content))

    def test_rejects_broken_go_algorithms_and_math_rand(self):
        content = 'import (\n\t"crypto/' + 'md5"\n\t"math/' + 'rand"\n)\n'
        self.assertEqual(
            {
                ("pkg/a.go", 2): {"broken algorithm package"},
                ("pkg/a.go", 3): {"non-CSPRNG random package"},
            },
            CHECKER.find_matches("pkg/a.go", content),
        )

    # Verifies: SEC-STD-05.01
    def test_rejects_pinned_node_tls_settings(self):
        content = "https.request({ ecdhCurve: 'X25519', ciphers: 'X', maxVersion: 'TLSv1.2' })\n"
        self.assertEqual(
            {
                ("src/a.ts", 1): {
                    "pinned TLS ecdhCurve",
                    "pinned TLS ciphers",
                    "pinned maximum TLS version",
                },
            },
            CHECKER.find_matches("src/a.ts", content),
        )

    def test_allows_aes_256_gcm_and_rejects_other_ciphers(self):
        self.assertEqual(
            {}, CHECKER.find_matches("src/a.ts", 'createCipheriv("aes-256-gcm", k, iv)\n')
        )
        self.assertEqual(
            {("src/a.ts", 1): {"cipher other than AES-256-GCM"}},
            CHECKER.find_matches("src/a.ts", 'createCipheriv("aes-128-cbc", k, iv)\n'),
        )

    def test_rejects_weak_hashes_in_js_python_and_shell(self):
        self.assertEqual(
            {("src/a.ts", 1): {"broken hash algorithm"}},
            CHECKER.find_matches("src/a.ts", "createHash('" + "sha1')\n"),
        )
        self.assertEqual(
            {("tools/a.py", 1): {"broken hash algorithm"}},
            CHECKER.find_matches("tools/a.py", "hashlib." + "md5(data)\n"),
        )
        self.assertEqual(
            {("scripts/a.sh", 1): {"broken hash tool"}},
            CHECKER.find_matches("scripts/a.sh", "sha1" + "sum file\n"),
        )

    def test_allows_sha256_tools(self):
        self.assertEqual(
            {}, CHECKER.find_matches("scripts/a.sh", "sha256sum -c SHA256SUMS\n")
        )

    def test_scope_excludes_test_and_generated_code(self):
        for path in (
            "pkg/a_test.go",
            "pkg/gen/a.pb.go",
            "tests/e2e/a.go",
            "src/a.test.ts",
            "components/web-console/e2e-live/a.spec.ts",
            "scripts/test_a.py",
        ):
            self.assertFalse(CHECKER._in_scope(path), path)
        self.assertTrue(CHECKER._in_scope("components/cli/pkg/connection/connection.go"))


if __name__ == "__main__":
    unittest.main()
