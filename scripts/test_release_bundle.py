"""Check release gates and the bundle contents without cluster access."""

import copy
import base64
import hashlib
import io
import urllib.error
import tarfile
import os
import json
from itertools import permutations
import sys
from pathlib import Path
import subprocess
import tempfile
import textwrap
import unittest
from unittest.mock import patch

from scripts import release_bundle as bundle
from scripts import render_release_bundle_pipeline as renderer


def fixtures():
    components, images = [], []
    for index, name in enumerate(bundle.COMPONENTS):
        digest = "sha256:" + str(index + 1) * 64
        components.append({"name": name, "containerImage": bundle.BUILD_PREFIX + name + "@" + digest,
                           "source": {"git": {"url": bundle.SOURCE_URL, "revision": str(index + 1) * 40}}})
        images.append({"name": name, "shasum": digest,
                       "urls": [bundle.RELEASE_PREFIX + name + ":latest"]})
    snapshot = {"metadata": {"name": "snapshot-one", "namespace": bundle.NAMESPACE,
                             "uid": "snapshot-uid", "creationTimestamp": "2026-09-15T12:00:00Z"},
                "spec": {"application": bundle.APPLICATION, "components": components}}
    release = {"metadata": {"name": "release-one", "namespace": bundle.NAMESPACE, "uid": "release-uid"},
               "spec": {"snapshot": "snapshot-one", "releasePlan": "hypershell-releaseplan"},
               "status": {"conditions": [{"type": "ManagedPipelineProcessed", "status": "True",
                                          "reason": "Succeeded"}], "artifacts": {"images": images}}}
    return release, snapshot


class ReleaseBundleTests(unittest.TestCase):
    def test_preserves_each_component_revision_and_released_digest(self):
        release, snapshot = fixtures()
        tag, result = bundle.make_bundle(release, snapshot)
        self.assertTrue(tag.startswith("release-bundle-20260915T120000000000Z-"))
        for item, source in zip(result["components"], snapshot["spec"]["components"]):
            self.assertEqual(item["source"], source["source"])
            self.assertEqual(item["image"], source["containerImage"].replace(bundle.BUILD_PREFIX, bundle.RELEASE_PREFIX))
        self.assertEqual((tag, result), bundle.make_bundle(release, snapshot))

    # Verifies: CLI-REL-04
    def test_failed_pending_and_skipped_releases_cannot_reach_registry(self):
        for status, reason in (("False", "Failed"), ("Unknown", "Progressing"), ("True", "Skipped")):
            release, snapshot = fixtures()
            release["status"]["conditions"][0].update(status=status, reason=reason)
            with self.subTest(status=status, reason=reason), patch.object(bundle, "run") as run:
                with self.assertRaises(ValueError):
                    bundle.publish(release, snapshot, ".", "/unused")
                run.assert_not_called()

    def test_partial_release_preserves_the_complete_snapshot(self):
        release, snapshot = fixtures()
        expected = bundle.make_bundle(release, snapshot)
        release["status"]["artifacts"]["images"] = release["status"]["artifacts"]["images"][:1]
        self.assertEqual(expected, bundle.make_bundle(release, snapshot))

    def test_excluded_components_are_ignored_not_rejected(self):
        # Independently distributed images can occur in a full application
        # Snapshot and its release artifacts without changing the four-image bundle.
        # The agent images occur in hypershell-main Snapshots from before they
        # moved to the hypershell-agents application; the default fixture is the
        # Snapshot after the move.
        release, snapshot = fixtures()
        self.assertEqual(set(bundle.COMPONENTS), {
            "hypershell-api-server-main", "hypershell-control-plane-main",
            "hypershell-web-console-main", "hypershell-cli-main"})
        expected = bundle.make_bundle(release, snapshot)
        for name in ("hypershell-fleet-dashboard-main", "hypershell-agent-runtime-main",
                     "hypershell-agent-runtime-slim-main", "hypershell-fullsend-sandbox-main", "ldap-sync-main"):
            digest = "sha256:" + "f" * 64
            snapshot["spec"]["components"].append({
                "name": name, "containerImage": bundle.BUILD_PREFIX + name + "@" + digest,
                "source": {"git": {"url": bundle.SOURCE_URL, "revision": "f" * 40}}})
            release["status"]["artifacts"]["images"].append({
                "name": name, "shasum": digest, "urls": [bundle.RELEASE_PREFIX + name + ":latest"]})
        self.assertEqual(expected, bundle.make_bundle(release, snapshot))

    # Verifies: CLI-REL-06.01
    def test_excluded_only_release_publishes_from_the_snapshot(self):
        for name in ("hypershell-fleet-dashboard-main", "hypershell-fullsend-sandbox-main", "ldap-sync-main"):
            with self.subTest(component=name):
                release, snapshot = fixtures()
                expected = bundle.make_bundle(release, snapshot)
                digest = "sha256:" + "f" * 64
                snapshot["spec"]["components"].append({
                    "name": name, "containerImage": bundle.BUILD_PREFIX + name + "@" + digest,
                    "source": {"git": {"url": bundle.SOURCE_URL, "revision": "f" * 40}}})
                release["status"]["artifacts"]["images"] = [{
                    "name": name, "shasum": digest, "urls": [bundle.RELEASE_PREFIX + name + ":latest"]}]
                self.assertEqual(expected, bundle.make_bundle(release, snapshot))

    def test_incomplete_snapshot_and_invalid_artifact_lists_fail(self):
        mutations = (
            lambda r, s: s["spec"]["components"].pop(),
            lambda r, s: s["spec"]["components"].append(copy.deepcopy(s["spec"]["components"][0])),
            lambda r, s: r["status"]["artifacts"]["images"].append(copy.deepcopy(r["status"]["artifacts"]["images"][0])),
            lambda r, s: r["status"]["artifacts"]["images"][0].update(name="unexpected-component"),
            lambda r, s: s["spec"]["components"].append({"name": "unexpected-component"}),
        )
        for mutate in mutations:
            release, snapshot = fixtures()
            mutate(release, snapshot)
            with self.assertRaises(ValueError):
                bundle.make_bundle(release, snapshot)

    def test_wrong_image_or_source_fails(self):
        mutations = (
            lambda r, s: r["status"]["artifacts"]["images"][0].update(shasum="sha256:" + "a" * 64),
            lambda r, s: r["status"]["artifacts"]["images"][0].update(urls=["quay.io/other/repo:latest"]),
            lambda r, s: s["spec"]["components"][0]["source"]["git"].update(revision="main"),
            lambda r, s: s["spec"]["components"][0]["source"]["git"].update(url="https://example.com/repo"),
            lambda r, s: s["spec"]["components"][1].update(containerImage="quay.io/other/repo@sha256:" + "2" * 64),
            lambda r, s: s["spec"]["components"][1].update(containerImage=bundle.BUILD_PREFIX + bundle.COMPONENTS[1] + "@invalid"),
            lambda r, s: r["spec"].update(snapshot="other"),
            lambda r, s: s["spec"].update(application="other"),
        )
        for mutate in mutations:
            release, snapshot = fixtures()
            mutate(release, snapshot)
            with self.assertRaises(ValueError):
                bundle.make_bundle(release, snapshot)

    def test_pull_request_and_merge_queue_events_fail(self):
        for field in ("annotations", "labels"):
            for event in ("pull_request", "merge_group"):
                release, snapshot = fixtures()
                snapshot["metadata"][field] = {"pac.test.appstudio.openshift.io/event-type": event}
                with self.subTest(field=field, event=event), self.assertRaises(ValueError):
                    bundle.make_bundle(release, snapshot)

    def test_old_snapshot_does_not_get_a_new_timestamp_on_retry(self):
        release, snapshot = fixtures()
        first, _ = bundle.make_bundle(release, snapshot)
        release["metadata"]["uid"] = "retry-uid"
        retry, _ = bundle.make_bundle(release, snapshot)
        self.assertEqual(first.split("-")[2], retry.split("-")[2])
        snapshot["metadata"]["creationTimestamp"] = "2026-09-16T12:00:00Z"
        newer, _ = bundle.make_bundle(release, snapshot)
        self.assertGreater(newer, retry)

    def test_push_can_retain_merged_pull_request_number(self):
        release, snapshot = fixtures()
        for obj in (release, snapshot):
            obj["metadata"]["annotations"] = {
                "pac.test.appstudio.openshift.io/event-type": "push",
                "pac.test.appstudio.openshift.io/pull-request": "293",
                "pac.test.appstudio.openshift.io/source-branch": "refs/heads/main",
            }
        bundle.make_bundle(release, snapshot)

    def test_pull_request_metadata_requires_matching_push_event(self):
        for event_key in (None, "other.example/event-type"):
            for location in ("release", "snapshot"):
                release, snapshot = fixtures()
                obj = release if location == "release" else snapshot
                obj["metadata"]["annotations"] = {"pac.test.appstudio.openshift.io/pull-request": "293"}
                if event_key:
                    obj["metadata"]["labels"] = {event_key: "push"}
                with self.subTest(event_key=event_key, location=location), self.assertRaises(ValueError):
                    bundle.make_bundle(release, snapshot)


class ManifestSourceTests(unittest.TestCase):
    def setUp(self):
        # Commit hooks export Git paths. Keep fixture operations in the fixture.
        environment = patch.dict(os.environ, {
            key: value for key, value in os.environ.items() if not key.startswith("GIT_")
        }, clear=True)
        environment.start()
        self.addCleanup(environment.stop)
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)
        self.git("init", "--quiet", "--initial-branch=main")
        self.git("config", "core.hooksPath", str(self.root / "empty-hooks"))
        self.git("config", "commit.gpgsign", "false")
        self.git("config", "user.name", "Test")
        self.git("config", "user.email", "test@example.com")
        for path in bundle.MANIFEST_PATHS:
            target = self.root / path / "kustomization.yaml"
            target.parent.mkdir(parents=True)
            target.write_text("resources: []\n")
        self.old = self.commit("initial")
        self.middle = self.commit("middle")
        self.new = self.commit("new")
        self.git("update-ref", "refs/remotes/origin/main", self.new)

    def git(self, *args):
        # Never inherit a hook's index or worktree when constructing the fixture.
        return subprocess.check_output(["git", *args], cwd=self.root, text=True,
                                       env={"PATH": os.environ["PATH"]}).strip()

    def commit(self, message):
        self.git("add", ".")
        self.git("commit", "--quiet", "--allow-empty", "-m", message)
        return self.git("rev-parse", "HEAD")

    def source(self, revisions):
        components = [{"source": {"git": {"revision": revision}}} for revision in revisions]
        return bundle.manifest_source(components, self.root)

    def test_selects_newest_snapshot_commit_not_current_main(self):
        expected = {"git": {"url": bundle.SOURCE_URL, "revision": self.middle}}
        self.assertEqual(self.source([self.old, self.middle, self.old]), expected)
        self.assertEqual(self.source([self.middle, self.old, self.old]), expected)
        later = self.commit("main advances while a release waits")
        self.git("update-ref", "refs/remotes/origin/main", later)
        self.assertEqual(self.source([self.old, self.middle, self.old]), expected)

    def test_manifest_only_commit_can_advance_with_older_other_images(self):
        (self.root / bundle.MANIFEST_PATHS[0] / "kustomization.yaml").write_text("resources: []\n# changed\n")
        manifest_change = self.commit("manifest change")
        self.git("update-ref", "refs/remotes/origin/main", manifest_change)
        self.assertEqual(self.source([manifest_change, self.old, self.middle])["git"]["revision"], manifest_change)

    def test_missing_manifest_base_stops_selection(self):
        (self.root / bundle.MANIFEST_PATHS[1] / "kustomization.yaml").unlink()
        missing = self.commit("remove required manifest base")
        self.git("update-ref", "refs/remotes/origin/main", missing)
        with self.assertRaises(subprocess.CalledProcessError):
            self.source([self.old, missing])

    def test_unmerged_revision_stops_selection(self):
        self.git("checkout", "--quiet", "-b", "unmerged", self.old)
        unmerged = self.commit("unmerged")
        with self.assertRaises(subprocess.CalledProcessError):
            self.source([self.old, unmerged])

    def test_divergent_component_revisions_stop_selection(self):
        self.git("checkout", "--quiet", "-b", "side", self.old)
        side = self.commit("side")
        self.git("checkout", "--quiet", "main")
        self.git("merge", "--quiet", "--no-ff", "side", "-m", "merge side")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        with self.assertRaisesRegex(ValueError, "No Snapshot component commit"):
            self.source([self.new, side])

    def test_common_descendant_is_selected_in_every_candidate_order(self):
        self.git("checkout", "--quiet", "-b", "side", self.old)
        side = self.commit("side")
        self.git("checkout", "--quiet", "main")
        self.git("merge", "--quiet", "--no-ff", "side", "-m", "merge side")
        merged = self.git("rev-parse", "HEAD")
        self.git("update-ref", "refs/remotes/origin/main", merged)
        # Control traversal order so Git-generated SHA values cannot hide the bug.
        for order in permutations([self.new, side, merged]):
            with self.subTest(order=order), patch.object(bundle, "sorted", return_value=list(order), create=True):
                self.assertEqual(self.source(order)["git"]["revision"], merged)

    def test_git_errors_are_not_treated_as_missing_ancestors(self):
        original_run = bundle.run
        def run(*args, **kwargs):
            if args[:3] == ("git", "merge-base", "--is-ancestor") and args[4] != "refs/remotes/origin/main":
                raise subprocess.CalledProcessError(128, args)
            return original_run(*args, **kwargs)
        with patch.object(bundle, "run", side_effect=run), self.assertRaises(subprocess.CalledProcessError) as raised:
            self.source([self.old, self.new])
        self.assertEqual(raised.exception.returncode, 128)


class PipelineBootstrapTests(unittest.TestCase):
    def test_embedded_publisher_matches_source(self):
        pipeline = renderer.PIPELINE.read_text()
        self.assertEqual(pipeline, renderer.render(pipeline, renderer.PUBLISHER.read_text()))

    def run_bootstrap(self, git_status=0, partial_release=False, empty_release=False, unavailable_image="", missing_manifest=False, repeat=False, conflict=False):
        script = textwrap.dedent(renderer.PIPELINE.read_text().split(renderer.SCRIPT_MARKER, 1)[1])
        # Exercise the embedded publisher with a fake GitHub transport, while
        # retaining real asset validation and draft publication logic.
        fake_github = """
def installation_token():
    return "test"
_github_release = None
_github_assets = []
def github(method, path, data=None, *, binary=False):
    global _github_release
    if path.startswith('/git/ref/'):
        return {'object': {'type': 'commit', 'sha': str(len(COMPONENTS)) * 40}}
    if path.startswith('/releases/tags/'):
        return _github_release
    if path.startswith('/releases?'):
        return []
    if method == 'POST' and path == '/releases':
        _github_release = dict(data, id=1)
        return _github_release
    if method == 'GET' and '/assets?' in path:
        return _github_assets
    if binary:
        asset = {'digest': 'sha256:' + hashlib.sha256(data).hexdigest(), 'size': len(data)}
        _github_assets.append(asset)
        return asset
    if method == 'PATCH':
        return {}
    raise AssertionError((method, path))
"""
        script = script.replace('if __name__ == "__main__":', fake_github + '\nif __name__ == "__main__":')
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            with tarfile.open(root / "cli-layer.tar", "w") as archive:
                for name in bundle.CLI_ASSETS:
                    content = ("binary for " + name).encode()
                    member = tarfile.TarInfo("releases/" + name)
                    member.size = len(content)
                    archive.addfile(member, io.BytesIO(content))
            layer_digest = "sha256:" + hashlib.sha256((root / "cli-layer.tar").read_bytes()).hexdigest()
            (root / "manifest.json").write_text(json.dumps({"layers": [{"digest": layer_digest}]}))
            commands = root / "commands"
            release, snapshot = fixtures()
            if partial_release:
                release["status"]["artifacts"]["images"] = release["status"]["artifacts"]["images"][:1]
            if empty_release:
                release["status"]["artifacts"]["images"] = []
            (root / "release.json").write_text(json.dumps(release))
            (root / "snapshot.json").write_text(json.dumps(snapshot))
            stubs = {
                "kubectl": 'case "$2" in releases.appstudio.redhat.com) cat "$FIXTURES/release.json";; '
                           'snapshots.appstudio.redhat.com) cat "$FIXTURES/snapshot.json";; *) exit 1;; esac\n',
                "git": 'if [ "$1" = "merge-base" ] && [ "$4" != "refs/remotes/origin/main" ]; then '
                       r'[ "$3" = "$4" ] || [ "$3" \< "$4" ] || exit 1; fi; '
                       'if [ "$1" = "cat-file" ] && [ "$MISSING_MANIFEST" = "1" ]; then exit 1; fi; exit "$GIT_STATUS"\n',
                "oras": 'case "$1" in resolve) for last; do :; done; '
                        '[ "$last" != "$UNAVAILABLE_IMAGE" ] || exit 1; case "$last" in *@*) '
                        'printf "%s\\n" "${last##*@}";; *:release-bundle-*) '
                        '[ -f "$FIXTURES/published.json" ] || { echo "manifest not found" >&2; exit 1; }; '
                        'printf "{}\\n" | sha256sum | cut -d " " -f 1 | sed "s/^/sha256:/";; '
                        '*) case "$last" in *api-server*) digit=1;; *control-plane*) digit=2;; *web-console*) digit=3;; *cli*) digit=4;; *agent-runtime-slim*) digit=6;; *agent-runtime*) digit=5;; esac; ' +
                        'printf "sha256:"; i=0; while [ $i -lt 64 ]; do printf "%s" "$digit"; i=$((i+1)); done;; esac;; '
                        'pull) cp "$FIXTURES/published.json" "$5/bundle.json";; '
                        'manifest) cat "$FIXTURES/manifest.json";; '
                        'blob) cp "$FIXTURES/cli-layer.tar" "$4";; '
                        'push) cp bundle.json "$FIXTURES/published.json"; printf "{}\\n" > manifest.json;; *) exit 1;; esac\n',
                "select-oci-auth": "printf '%s' '{\"auths\":{\"quay.io\":{\"auth\":\"dGVzdDp0ZXN0\"}}}'\n",
                "python3": 'exec "$TEST_PYTHON" "$@"\n',
            }
            for name, body in stubs.items():
                executable = root / name
                executable.write_text('#!/bin/sh\nprintf "%s %s\\n" "${0##*/}" "$*" >> "$COMMAND_LOG"\n' + body)
                executable.chmod(0o755)
            env = dict(os.environ, PATH=str(root) + os.pathsep + os.environ["PATH"],
                       COMMAND_LOG=str(commands), FIXTURES=str(root), TEST_PYTHON=sys.executable,
                       GIT_STATUS=str(git_status), MISSING_MANIFEST="1" if missing_manifest else "0",
                       UNAVAILABLE_IMAGE=unavailable_image, RELEASE=bundle.NAMESPACE + "/release-one",
                       SNAPSHOT=bundle.NAMESPACE + "/snapshot-one", BUNDLE_RESULT=str(root / "result"))
            result = subprocess.run(["bash", "-c", script], env=env, text=True, capture_output=True)
            if result.returncode == 0 and repeat:
                first_reference = (root / "result").read_text()
                (root / "result").unlink()
                if conflict:
                    (root / "published.json").write_text('{}')
                result = subprocess.run(["bash", "-c", script], env=env, text=True, capture_output=True)
                if result.returncode == 0:
                    self.assertEqual(first_reference, (root / "result").read_text())
            if result.returncode == 0:
                published = json.loads((root / "published.json").read_text())
                self.assertEqual(published["manifests"], {"git": {"url": bundle.SOURCE_URL, "revision": str(len(bundle.COMPONENTS)) * 40}})
            reference = (root / "result").read_text() if (root / "result").exists() else None
            return result, commands.read_text(), reference

    def test_publishes_without_revision_parameter_or_provenance(self):
        result, commands, reference = self.run_bootstrap()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue(reference.startswith(bundle.BUNDLE_REPOSITORY + "@sha256:"))
        self.assertIn("main:refs/remotes/origin/main", commands)
        self.assertNotIn("checkout", commands)
        self.assertNotIn("pipelineruns", commands)
        self.assertIn("python3 - --release", commands)

    # Verifies: CLI-REL-04
    def test_retry_reuses_existing_bundle_without_another_push(self):
        result, commands, reference = self.run_bootstrap(repeat=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIsNotNone(reference)
        self.assertEqual(commands.count("oras push "), 1)
        self.assertIn("oras pull ", commands)

    # Verifies: CLI-REL-04
    def test_retry_rejects_conflicting_existing_bundle(self):
        result, commands, reference = self.run_bootstrap(repeat=True, conflict=True)
        self.assertNotEqual(result.returncode, 0)
        self.assertIsNone(reference)
        self.assertIn("refusing to overwrite", result.stderr)
        self.assertEqual(commands.count("oras push "), 1)

    def test_partial_release_checks_all_required_released_images(self):
        result, commands, reference = self.run_bootstrap(partial_release=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue(reference.startswith(bundle.BUNDLE_REPOSITORY + "@sha256:"))
        for index, name in enumerate(bundle.COMPONENTS):
            self.assertIn("oras resolve " + bundle.RELEASE_PREFIX + name + "@sha256:" + str(index + 1) * 64, commands)

    def test_unavailable_omitted_image_stops_publication(self):
        image = bundle.RELEASE_PREFIX + bundle.COMPONENTS[1] + "@sha256:" + "2" * 64
        result, commands, reference = self.run_bootstrap(partial_release=True, unavailable_image=image)
        self.assertNotEqual(result.returncode, 0)
        self.assertIsNone(reference)
        self.assertIn("oras resolve " + image, commands)
        self.assertNotIn("oras push", commands)
        self.assertNotIn("select-oci-auth", commands)

    # Verifies: CLI-REL-06.01
    def test_empty_release_checks_all_required_released_images(self):
        # A merge that changes only an excluded component mirrors no bundle images,
        # so status.artifacts.images is empty. Publication still resolves every
        # required Snapshot digest in the release registry before publishing.
        result, commands, reference = self.run_bootstrap(empty_release=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue(reference.startswith(bundle.BUNDLE_REPOSITORY + "@sha256:"))
        for index, name in enumerate(bundle.COMPONENTS):
            self.assertIn("oras resolve " + bundle.RELEASE_PREFIX + name + "@sha256:" + str(index + 1) * 64, commands)

    def test_empty_release_still_halts_on_an_unavailable_image(self):
        image = bundle.RELEASE_PREFIX + bundle.COMPONENTS[1] + "@sha256:" + "2" * 64
        result, commands, reference = self.run_bootstrap(empty_release=True, unavailable_image=image)
        self.assertNotEqual(result.returncode, 0)
        self.assertIsNone(reference)
        self.assertIn("oras resolve " + image, commands)
        self.assertNotIn("oras push", commands)
        self.assertNotIn("select-oci-auth", commands)

    def test_missing_manifest_stops_publication_before_registry_access(self):
        result, commands, reference = self.run_bootstrap(missing_manifest=True)
        self.assertNotEqual(result.returncode, 0)
        self.assertIsNone(reference)
        self.assertIn("git cat-file -e", commands)
        self.assertNotIn("oras", commands)
        self.assertNotIn("select-oci-auth", commands)

    def test_failed_source_fetch_stops_publication(self):
        result, commands, reference = self.run_bootstrap(git_status=1)
        self.assertNotEqual(result.returncode, 0)
        self.assertIsNone(reference)
        self.assertNotIn("python3", commands)
        self.assertNotIn("oras", commands)



class GitHubPublicationTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.path = Path(self.directory.name) / 'hsctl-linux-amd64'
        self.path.write_bytes(b'binary')
        release, snapshot = fixtures()
        self.tag, self.record = bundle.make_bundle(release, snapshot)
        self.record['manifests'] = {'git': {'revision': '4' * 40}}
        self.reference = bundle.BUNDLE_REPOSITORY + '@sha256:' + 'a' * 64
        self.ref = None
        self.release = None
        self.assets = []
        self.writes = []
        self.fail_upload = False
        self.api = patch.object(bundle, 'github', side_effect=self.request)
        self.api.start()
        self.addCleanup(self.api.stop)

    def request(self, method, path, data=None, *, binary=False):
        if method != 'GET':
            self.writes.append((method, path))
        if path.startswith('/git/ref/'):
            return self.ref
        if path == '/git/refs':
            self.ref = {'object': {'type': 'commit', 'sha': data['sha']}}
            return self.ref
        if path.startswith('/releases/tags/'):
            return self.release if self.release and not self.release['draft'] else None
        if path.startswith('/releases?'):
            return [self.release] if self.release else []
        if path == '/releases':
            self.release = dict(data, id=1)
            return self.release
        if method == 'GET' and '/assets?' in path:
            return self.assets
        if method == 'DELETE':
            self.assets = [a for a in self.assets if str(a['id']) != path.rsplit('/', 1)[1]]
            return None
        if binary:
            asset = {'id': 10, 'name': self.path.name, 'state': 'uploaded',
                     'size': len(data), 'digest': 'sha256:' + hashlib.sha256(data).hexdigest()}
            self.assets.append(asset)
            if self.fail_upload:
                self.fail_upload = False
                raise TimeoutError('response lost after successful upload')
            return asset
        if method == 'PATCH':
            self.release.update(data)
            return self.release
        raise AssertionError((method, path))

    def publish(self):
        bundle.publish_github(self.tag, self.record, self.reference, [self.path])

    # Verifies: CLI-REL-04
    def test_completed_release_retry_performs_no_writes(self):
        self.publish()
        self.assertFalse(self.release['draft'])
        self.writes.clear()
        self.publish()
        self.assertEqual(self.writes, [])
        self.assertEqual(len(self.assets), 1)

    # Verifies: CLI-REL-04
    def test_lost_upload_response_resumes_same_draft_without_reupload(self):
        self.fail_upload = True
        with self.assertRaises(TimeoutError):
            self.publish()
        self.assertTrue(self.release['draft'])
        self.writes.clear()
        self.publish()
        self.assertEqual(self.writes, [('PATCH', '/releases/1')])
        self.assertFalse(self.release['draft'])

    # Verifies: CLI-REL-04
    def test_conflicting_existing_asset_fails_without_mutation(self):
        self.publish()
        self.path.write_bytes(b'different build')
        self.writes.clear()
        with self.assertRaisesRegex(ValueError, 'asset differs'):
            self.publish()
        self.assertEqual(self.writes, [])

    # Verifies: CLI-REL-04
    def test_conflicting_git_tag_fails_before_release_creation(self):
        self.ref = {'object': {'type': 'commit', 'sha': 'f' * 40}}
        with self.assertRaisesRegex(ValueError, 'different commit'):
            self.publish()
        self.assertEqual(self.writes, [])

    # Verifies: CLI-REL-04
    def test_conflicting_bundle_notes_fail_without_mutation(self):
        self.publish()
        self.reference = bundle.BUNDLE_REPOSITORY + '@sha256:' + 'b' * 64
        self.writes.clear()
        with self.assertRaisesRegex(ValueError, 'different bundle'):
            self.publish()
        self.assertEqual(self.writes, [])

    # Verifies: CLI-REL-04
    def test_failed_starter_upload_can_be_replaced_only_in_draft(self):
        self.fail_upload = True
        with self.assertRaises(TimeoutError):
            self.publish()
        self.assets[0].update(state='starter', size=0, digest=None)
        self.writes.clear()
        self.publish()
        self.assertEqual(self.writes[0], ('DELETE', '/releases/assets/10'))
        self.assertFalse(self.release['draft'])


class CliExtractionTests(unittest.TestCase):
    def check_layer(self, *, missing=False, symlink=False, tamper=False):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            raw = io.BytesIO()
            names = bundle.CLI_ASSETS[:-1] if missing else bundle.CLI_ASSETS
            with tarfile.open(fileobj=raw, mode='w:gz') as archive:
                for name in names:
                    item = tarfile.TarInfo('releases/' + name)
                    data = name.encode()
                    item.size = len(data)
                    if symlink:
                        item.type = tarfile.SYMTYPE
                        item.linkname = '/etc/passwd'
                        item.size = 0
                    archive.addfile(item, io.BytesIO(data))
            content = raw.getvalue()
            digest = 'sha256:' + hashlib.sha256(content).hexdigest()
            def registry(*args, **kwargs):
                if args[1:3] == ('manifest', 'fetch'):
                    return json.dumps({'layers': [{'digest': digest}]})
                Path(args[4]).write_bytes(content + b'tamper' if tamper else content)
                return ''
            release, snapshot = fixtures()
            _, record = bundle.make_bundle(release, snapshot)
            with patch.object(bundle, 'run', side_effect=registry):
                paths = bundle.extract_cli(record, root)
            self.assertEqual([p.name for p in paths], list(bundle.CLI_ASSETS))
            for path in paths:
                self.assertEqual(path.read_bytes(), path.name.encode())

    def test_extracts_exact_binaries(self):
        self.check_layer()

    # Verifies: CLI-REL-01
    def test_rejects_missing_target_symlink_and_corrupted_layer(self):
        for case in ('missing', 'symlink', 'tamper'):
            with self.subTest(case=case), self.assertRaises(ValueError):
                self.check_layer(**{case: True})


class GitHubAppTests(unittest.TestCase):
    # Verifies: CLI-REL-05
    def test_mints_scoped_token_with_valid_signed_jwt(self):
        with tempfile.TemporaryDirectory() as directory:
            key = Path(directory) / "app.pem"
            public = Path(directory) / "public.pem"
            subprocess.run(["openssl", "genpkey", "-algorithm", "RSA", "-pkeyopt",
                            "rsa_keygen_bits:2048", "-out", str(key)],
                           check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            subprocess.run(["openssl", "pkey", "-in", str(key), "-pubout", "-out", str(public)],
                           check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            response = io.BytesIO(b'{"token":"ephemeral-installation-token"}')
            with patch.dict(os.environ, {"GITHUB_APP_ID": "123", "GITHUB_INSTALLATION_ID": "456",
                                         "GITHUB_PRIVATE_KEY_FILE": str(key)}), \
                    patch.object(bundle.time, "time", return_value=1000), \
                    patch.object(bundle.urllib.request, "urlopen", return_value=response) as request:
                self.assertEqual(bundle.installation_token(), "ephemeral-installation-token")
            sent = request.call_args.args[0]
            self.assertEqual(sent.full_url, "https://api.github.com/app/installations/456/access_tokens")
            self.assertEqual(json.loads(sent.data), {
                "repositories": ["hypershell"], "permissions": {"contents": "write", "workflows": "write"}})
            jwt = sent.get_header("Authorization").removeprefix("Bearer ")
            header, claims, signature = jwt.split(".")
            decode = lambda value: base64.urlsafe_b64decode(value + "=" * (-len(value) % 4))
            self.assertEqual(json.loads(decode(header))["alg"], "RS256")
            self.assertEqual(json.loads(decode(claims)), {"iss": "123", "iat": 940, "exp": 1540})
            signature_path = Path(directory) / "signature"
            signature_path.write_bytes(decode(signature))
            subprocess.run(["openssl", "dgst", "-sha256", "-verify", str(public),
                            "-signature", str(signature_path)], input=(header + "." + claims).encode(),
                           check=True, stdout=subprocess.DEVNULL)

    def test_missing_app_configuration_fails_before_network_or_signing(self):
        with patch.dict(os.environ, {}, clear=True), \
                patch.object(bundle.subprocess, "check_output") as signing, \
                patch.object(bundle.urllib.request, "urlopen") as request:
            with self.assertRaisesRegex(ValueError, "GITHUB_APP_ID"):
                bundle.installation_token()
            signing.assert_not_called()
            request.assert_not_called()

    def test_github_errors_name_the_call_and_keep_the_reason(self):
        denied = urllib.error.HTTPError("https://api.github.com/repos/o/r/git/refs", 403, "Forbidden",
                                        {}, io.BytesIO(b'{"message":"Resource not accessible by integration"}'))
        with patch.object(bundle, "_github_token", "t"), \
                patch.object(bundle.urllib.request, "urlopen", side_effect=denied):
            with self.assertRaisesRegex(urllib.error.HTTPError,
                                        "403: POST .*/git/refs: Forbidden: .*not accessible by integration"):
                bundle.github("POST", "/git/refs", {})


# Verifies: CICD-VRF-01.01, CICD-VRF-01.02
class VerifierReleaseTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.git("init", "--quiet")
        self.graph = {"amd64": "a", "arm64": "b"}
        self.platforms = list(self.graph)
        self.corrupt = False
        self.squashed = False
        self.files = 1
        self.image = bundle.RELEASE_PREFIX + "hypershell-control-plane-main@sha256:" + "3" * 64
        self.pipeline = ".tekton/hypershell-control-plane-main-push.yaml"
        self.main = "components/control-plane/cmd/hypershell-controller/main.go"
        self.add(self.main, "func main() {\n if runAppsVerifier() { return }\n}")
        self.add("components/control-plane/cmd/hypershell-controller/apps_verifier.go", "dispatch")
        self.add(bundle.VERIFIER_ROOT + "/verify.go", "verifier")
        self.add("components/control-plane/Dockerfile", "FROM pinned")
        self.add(self.pipeline, "params:\n    - OPENSHELL_TAG=v1.0")
        self.real_run = bundle.run

    def git(self, *args):
        # Never inherit a hook's index or worktree when constructing the fixture.
        return subprocess.check_output(["git", *args], cwd=self.root, text=True,
                                       env={"PATH": os.environ["PATH"]}).strip()

    def add(self, path, value):
        target = self.root / path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(value)

    def registry(self, *args, **kwargs):
        if args[0] == "git":
            return self.real_run(*args, env={"PATH": os.environ["PATH"]}, **kwargs)
        if args[-1] == self.image:
            return json.dumps({"manifests": [
                {"digest": "sha256:" + ("1" if arch == "amd64" else "2") * 64,
                 "platform": {"os": "linux", "architecture": arch}} for arch in self.platforms]})
        if args[1] == "manifest":
            arch = "amd64" if args[-1].endswith("1") else "arm64"
            data = ("github.com/openshift-online/hypershell/" + bundle.VERIFIER_ROOT + " foo/bar\n"
                    "crypto/tls " + self.graph[arch] + "/tls\n").encode()
            content = io.BytesIO()
            with tarfile.open(fileobj=content, mode="w:gz" if self.squashed else "w") as archive:
                if self.squashed:
                    binary = tarfile.TarInfo("usr/local/bin/hypershell-controller")
                    binary.size = 2 * 1024 * 1024
                    archive.addfile(binary, io.BytesIO(os.urandom(binary.size)))
                for _ in range(self.files):
                    member = tarfile.TarInfo(bundle.VERIFIER_INPUT)
                    member.size = len(data)
                    archive.addfile(member, io.BytesIO(data))
            self.layer = content.getvalue()
            return json.dumps({"layers": [{"digest": "sha256:" + hashlib.sha256(self.layer).hexdigest(),
                                           "size": len(self.layer)}]})
        self.assertEqual(args[:4], ("oras", "blob", "fetch", "--output"))
        Path(args[4]).write_bytes(b"bad" if self.corrupt else self.layer)

    def fingerprint(self):
        self.git("add", ".")
        controller = {"name": "hypershell-control-plane-main", "image": self.image,
                      "source": {"git": {"revision": self.git("write-tree")}}}
        with patch.object(bundle, "run", side_effect=self.registry):
            return bundle.verifier_metadata([controller], self.root)

    def test_graph_recipe_and_security_epoch(self):
        before = self.fingerprint()
        self.assertEqual(before["protocol"], "v1")
        self.add(self.main, "func main() {\n if runAppsVerifier() { return }\n controller()\n}")
        self.add("components/control-plane/internal/other/controller.go", "unrelated")
        self.add(self.pipeline, "params:\n    - OPENSHELL_TAG=v2.0")
        self.platforms.reverse()
        self.assertEqual(self.fingerprint(), before)
        self.graph["arm64"] = "changed"
        changed = self.fingerprint()
        self.assertNotEqual(changed, before)
        self.add("components/control-plane/Dockerfile", "FROM security-update")
        rebuilt = self.fingerprint()
        self.assertNotEqual(rebuilt, changed)
        self.add(bundle.VERIFIER_ROOT + "/SECURITY_REBUILD", "1")
        self.assertNotEqual(self.fingerprint(), rebuilt)

    def test_squashed_native_layers_require_one_verifier_graph(self):
        separate = self.fingerprint()
        self.squashed = True
        self.assertEqual(self.fingerprint(), separate)
        for self.files in (0, 2):
            with self.assertRaisesRegex(ValueError, "verifier input"):
                self.fingerprint()

    def test_incomplete_or_tampered_evidence_blocks_publication(self):
        self.corrupt = True
        with self.assertRaisesRegex(ValueError, "digest mismatch"):
            self.fingerprint()
        self.corrupt = False
        self.platforms = ["amd64"]
        with self.assertRaisesRegex(ValueError, "Missing controller architecture"):
            self.fingerprint()
        self.add(self.main, "func main() { controller() }")
        with self.assertRaisesRegex(ValueError, "dispatch"):
            self.fingerprint()


if __name__ == "__main__":
    unittest.main()
