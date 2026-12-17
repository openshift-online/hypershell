#!/usr/bin/env bash
# Render the optional OCE sandbox Pod label component over committed overlays,
# without a cluster. Mirrors deploy/oce-kind/*_test.sh: bash wrapper, python
# unittest inside.
set -euo pipefail
python3 - "$(dirname -- "${BASH_SOURCE[0]}")" <<'PY'
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

import yaml

component = Path(sys.argv.pop()).resolve()
repo = component.parents[2]
component_path = component.relative_to(repo)

# OCE's required sandbox Pod label list, from OCE origin/main
# docs/reference/drivers/openshell-sandbox.md ("allowed_pod_labels listing
# openclaw.dev/*, app.kubernetes.io/name, and app.kubernetes.io/managed-by").
OCE_LABELS = 'openclaw.dev/*,app.kubernetes.io/name,app.kubernetes.io/managed-by'

# Entry points a deployment is built from today, and whether each one carries the
# controller. None of them may enable the setting: it is a trust decision an
# environment opts into (OSG-CORE-21).
ENTRY_POINTS = {'base': True, 'kind': True, 'openshift': True, 'hub': True,
                'gitops/platform': True, 'gitops/applications': False}

HAVE_KUSTOMIZE = shutil.which('kustomize') is not None


def render(resource, *, with_component=False, overrides=None):
    """Build a throwaway overlay that composes `deploy/<resource>` and the component.

    The overlay lives in a temporary directory with the repository's deploy tree
    symlinked next to it, so every path inside that tree stays valid.
    """
    with tempfile.TemporaryDirectory() as directory:
        root = Path(directory)
        (root / 'deploy').symlink_to(repo / 'deploy', target_is_directory=True)
        overlay = root / 'overlay'
        overlay.mkdir()
        document = {'apiVersion': 'kustomize.config.k8s.io/v1beta1', 'kind': 'Kustomization',
                    'resources': ['../deploy/' + resource]}
        if with_component:
            document['components'] = ['../' + component_path.as_posix()]
        if overrides:
            document['patches'] = [{'patch': override} for override in overrides]
        (overlay / 'kustomization.yaml').write_text(yaml.safe_dump(document))
        output = subprocess.run(['kustomize', 'build', '--load-restrictor=LoadRestrictionsNone',
                                 str(overlay)],
                                check=True, capture_output=True, text=True).stdout
        return [item for item in yaml.safe_load_all(output) if item]


def controller_env(resources):
    controllers = [item for item in resources
                   if item.get('kind') == 'Deployment'
                   and item['metadata'].get('namespace') == 'hypershell-system'
                   and item['metadata']['name'] == 'hypershell-controller']
    assert len(controllers) == 1, 'expected exactly one controller Deployment'
    containers = [container for container in controllers[0]['spec']['template']['spec']['containers']
                  if container['name'] == 'controller']
    assert len(containers) == 1, 'expected exactly one controller container'
    env = [entry for entry in containers[0].get('env', [])
           if entry['name'] == 'GATEWAY_ALLOWED_POD_LABELS']
    assert len(env) <= 1, 'GATEWAY_ALLOWED_POD_LABELS must be set at most once'
    return env[0]['value'] if env else None


def override(value):
    return f'''apiVersion: apps/v1
kind: Deployment
metadata:
  name: hypershell-controller
  namespace: hypershell-system
spec:
  template:
    spec:
      containers:
        - name: controller
          env:
            - name: GATEWAY_ALLOWED_POD_LABELS
              value: "{value}"
'''


class ComponentDefaultsTest(unittest.TestCase):
    def test_component_carries_oce_required_labels_and_no_other_env(self):
        patch = yaml.safe_load((component / 'controller.yaml').read_text())
        env = patch['spec']['template']['spec']['containers'][0]['env']
        self.assertEqual([entry['name'] for entry in env], ['GATEWAY_ALLOWED_POD_LABELS'])
        self.assertEqual(env[0]['value'], OCE_LABELS)

    def test_component_is_a_kustomize_component_targeting_the_controller(self):
        document = yaml.safe_load((component / 'kustomization.yaml').read_text())
        self.assertEqual(document['kind'], 'Component')
        self.assertEqual(len(document['patches']), 1)
        self.assertEqual(document['patches'][0]['target'],
                         {'kind': 'Deployment', 'name': 'hypershell-controller',
                          'namespace': 'hypershell-system'})

    def test_oce_kind_environment_uses_the_same_list(self):
        # The local OCE environment applies a strategic-merge patch instead of a
        # Kustomize component, so the list appears twice in the tree. Keep the two
        # copies equal: a label missing from either one surfaces as
        # SANDBOX_POD_LABELS_NOT_PERMITTED on the sandbox create, not at startup.
        patches = [item for item in yaml.safe_load_all(
            (repo / 'deploy/oce-kind/hypershell-controller.yaml').read_text()) if item]
        controller = [item for item in patches
                      if item['metadata']['name'] == 'hypershell-controller'][0]
        env = {entry['name']: entry['value']
               for entry in controller['spec']['template']['spec']['containers'][0]['env']}
        self.assertEqual(env['GATEWAY_ALLOWED_POD_LABELS'], OCE_LABELS)


@unittest.skipUnless(HAVE_KUSTOMIZE, 'kustomize is required to render overlays')
class RenderedOverlayTest(unittest.TestCase):
    def test_component_renders_over_the_kind_overlay(self):
        self.assertEqual(controller_env(render(resource='kind', with_component=True)), OCE_LABELS)

    def test_component_renders_over_the_gitops_platform_package(self):
        # A site adds the component to its own environment overlay, which composes
        # this package (deploy/gitops/README.md).
        self.assertEqual(controller_env(render(resource='gitops/platform', with_component=True)),
                         OCE_LABELS)

    def test_committed_entry_points_do_not_enable_the_setting(self):
        for name, has_controller in ENTRY_POINTS.items():
            with self.subTest(entry_point=name):
                resources = render(name)
                if has_controller:
                    self.assertIsNone(controller_env(resources))
                else:
                    # The application package carries no controller; guard the
                    # setting against appearing anywhere in it.
                    self.assertNotIn('GATEWAY_ALLOWED_POD_LABELS',
                                     yaml.safe_dump_all(resources))

    def test_environment_override_replaces_the_committed_default(self):
        resources = render(resource='kind', with_component=True,
                           overrides=[override('openclaw.dev/*')])
        self.assertEqual(controller_env(resources), 'openclaw.dev/*')


unittest.main()
PY
