"""Verifies: OSG-SVCX-31.04"""

from types import SimpleNamespace
import unittest
from unittest.mock import patch

from scripts import qualify_apps_verifier as check


class Qualification(unittest.TestCase):
    def test_http_route_conditions_are_scoped_to_each_parent(self):
        parent = {
            "parentRef": {"namespace": check.APPS, "name": check.APPS},
            "conditions": [
                {"type": kind, "status": "True", "observedGeneration": 3}
                for kind in ("Accepted", "ResolvedRefs")
            ],
        }
        self.assertTrue(check.active_parent(parent, 3))
        self.assertFalse(check.active_parent(parent, 4))
        parent["parentRef"]["namespace"] = "sibling"
        self.assertFalse(check.active_parent(parent, 3))
        parent["parentRef"]["namespace"] = check.APPS
        parent["conditions"][1]["status"] = "False"
        self.assertFalse(check.active_parent(parent, 3))

    def test_effective_access_requires_real_denial(self):
        cluster = check.Cluster("approved")
        for code, out, answer in [
            (1, "no\n", False),
            (0, "yes", True),
            (1, "", None),
            (1, "forbidden", None),
        ]:
            with patch.object(
                check, "execute", return_value=SimpleNamespace(returncode=code, stdout=out)
            ) as execute:

                def query():
                    return cluster.can(
                        "hyp0", check.CONTROLLER, check.APPS, "create", "pods", "--subresource=portforward"
                    )

                if answer is None:
                    with self.assertRaises(check.Failed):
                        query()
                else:
                    self.assertEqual(query(), answer)
                command = execute.call_args.args[0]
                self.assertEqual(command[:3], ["oc", "--context", "approved"])
                self.assertIn("--as-group=system:serviceaccounts:hyp0", command)
                self.assertIn("--as-group=system:authenticated", command)

    def test_both_workspaces_and_all_replicas(self):
        gateway = "openshell-0123456789abcdef"
        workspaces = {gateway + "-default": "one", gateway + "-other": "two"}
        events = [
            "event=envoy_shadow_match replica=envoy1 client=true routes=2 upstreams=3",
            '{"event":"envoy_shadow_match","replica":"envoy2","client":true,"routes":2,"upstreams":3}',
            f"event=listener_shadow_match gateway={gateway} pod=one",
            f"event=listener_shadow_match gateway={gateway} pod=two",
        ]

        def verify(lines):
            check.shadow_checks("\n".join(lines), {"envoy1", "envoy2"}, workspaces)

        verify(events)
        for i in range(len(events)):
            with self.assertRaises(check.Failed):
                verify(events[:i] + events[i + 1 :])
        for event in (
            "listener_shadow_mismatch",
            "listener_shadow_error",
            "listener_shadow_invalid",
            "envoy_shadow_error",
            "envoy_shadow_mismatch",
        ):
            with self.assertRaises(check.Failed):
                verify(events + ["event=" + event])

        # No recovery can override an earlier mismatch or a matched pair
        # that lacked enforcement. Require all observations to qualify.
        for line in (
            'event=envoy_shadow_mismatch replica=envoy1 legacy_only_routes=1 verifier_only_routes=0',
            '{"event":"envoy_shadow_mismatch","replica":"envoy1","legacy_client":false,"verifier_client":true}',
            'event=envoy_shadow_match replica=envoy1 client=false routes=2 upstreams=3',
            'event=envoy_shadow_match replica=envoy1 client=true routes=0 upstreams=3',
            'event=envoy_shadow_match replica=envoy1 client=true routes=2 upstreams=0',
            'event=unknown_shadow_event replica=envoy1',
        ):
            with self.assertRaises(check.Failed):
                verify(events + [line] + events)

    def test_canary_requires_fixed_target_and_hybrid_http2(self):
        with patch.object(
            check, "execute", return_value=SimpleNamespace(returncode=0, stdout="2 200")
        ) as curl:
            self.assertTrue(check.canary("hyp0", "abcdefghijklmnop", {"200"}))
            command = curl.call_args.args[0]
            self.assertIn("X25519MLKEM768", command)
            self.assertEqual(command[-1], "https://abcdefghijklmnop.apps.hyp0.infra.hypershell.app/")
            with self.assertRaises(check.Failed):
                check.canary("hyp0", "peer.invalid", {"200"})
            self.assertEqual(curl.call_count, 1)
            curl.return_value.stdout = "1.1 200"
            self.assertFalse(check.canary("hyp0", "abcdefghijklmnop", {"200"}))

    def test_scope_and_rotation_gates(self):
        gateway = "openshell-0123456789abcdef"
        image = "example.invalid/repo@sha256:" + "0" * 64
        argv = [
            "qualify",
            "--context",
            "approved",
            "--cluster-id",
            "0" * 36,
            "--installation",
            "hyp0",
            "--verifier-image",
            image,
            "--controller-image",
            image,
            "--phase",
            "shadow",
            "--public",
            "abcdefghijklmnop",
            "--protected",
            "ponmlkjihgfedcba",
            "--supervisor",
            gateway + "-default/one",
            "--supervisor",
            gateway + "-other/two",
        ]
        with patch("sys.argv", argv):
            self.assertEqual(check.arguments().installation, "hyp0")
        for options in [
            argv[:-2],
            argv + ["--seconds", "90"],
            argv + ["--verifier-image", "example.invalid:latest"],
        ]:
            with patch("sys.argv", options), self.assertRaises(check.Failed):
                check.arguments()
