import importlib.util
import unittest
from pathlib import Path


SCRIPT_PATH = Path(__file__).with_name("check_forbidden_terms.py")
SPEC = importlib.util.spec_from_file_location("check_forbidden_terms", SCRIPT_PATH)
CHECKER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CHECKER)


class ForbiddenTermsTest(unittest.TestCase):
    def test_rejects_em_dash(self):
        em_dash = chr(0x2014)

        self.assertEqual(
            {("docs/example.md", 2): {"em dash (U+2014)"}},
            CHECKER._find_matches(
                "docs/example.md", f"Allowed punctuation\nNot allowed {em_dash} here"
            ),
        )

    def test_allows_ascii_hyphen(self):
        self.assertEqual(
            {},
            CHECKER._find_matches(
                "docs/example.md", "Allowed punctuation - including a hyphen"
            ),
        )

    def test_allows_em_dash_in_vendored_chart(self):
        em_dash = chr(0x2014)

        self.assertEqual(
            {},
            CHECKER._find_matches(
                "charts/openshell/templates/route.yaml", f"upstream {em_dash} text"
            ),
        )

    def test_rejects_em_dash_outside_vendored_chart(self):
        em_dash = chr(0x2014)

        for path in ("charts/patches/0001-x.patch", "charts/openshell-extra/a.yaml"):
            with self.subTest(path=path):
                self.assertEqual(
                    {(path, 1): {"em dash (U+2014)"}},
                    CHECKER._find_matches(path, f"local {em_dash} text"),
                )

    def test_rejects_other_terms_in_vendored_chart(self):
        term = CHECKER._DISPLAY_TERMS[0]

        self.assertEqual(
            {("charts/openshell/values.yaml", 1): {term}},
            CHECKER._find_matches("charts/openshell/values.yaml", f"uses {term} here"),
        )

    def test_excludes_generated_lockfile(self):
        self.assertFalse(CHECKER._scannable("pnpm-lock.yaml"))
        self.assertTrue(CHECKER._scannable("components/api-server/main.go"))

    def test_excludes_the_whitelist_itself(self):
        self.assertFalse(CHECKER._scannable(CHECKER.WHITELIST_PATH.name))


if __name__ == "__main__":
    unittest.main()
