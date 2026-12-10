#!/usr/bin/env python3
"""Explicit maintainer operation: resolve RPM inputs and write reviewed hash locks.

Requires podman and network access. Does not run as part of image builds.
Set SSL_CERT_FILE to a trusted CA bundle if your network requires one.

Usage: update-rpm-locks.py [slim|full ...]  (default: both variants)

The full variant also resolves from the UBI 10 repositories, at a lower priority
than Hummingbird, so only packages Hummingbird does not ship (the headless
Chromium runtime libraries) come from UBI. Both are Red Hat signed; the image build
installs the locked closure with RPM signature verification against the Red Hat
keys already in the base image's RPM database.
"""
import gzip
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET

ROOT = Path(__file__).resolve().parent
BUILDER = ('registry.access.redhat.com/hi/python@sha256:'
           '10ed0d7bbc96458cd2112e8b4b5ec77bc364a35e7aba4241b38fc75ba7ba4e73')
COMMON = ['bash', 'coreutils', 'git-core', 'curl', 'jq', 'tar', 'gzip', 'unzip',
          'findutils', 'diffutils', 'patch', 'which', 'ca-certificates', 'python3', 'libstdc++',
          'openssl']
FULL = ['rust', 'cargo', 'clippy', 'rustfmt', 'rust-src', 'gcc', 'gcc-c++', 'make',
        'pkgconf-pkg-config', 'python3-devel', 'openssl-devel', 'nodejs24', 'nodejs24-npm',
        # Container-free generation and verification toolchain (agent-runtime-images
        # spec ARI-01): PostgreSQL server binaries at the production major version
        # (initdb, pg_ctl, postgres; createdb comes with the client), a headless JRE
        # for the openapi-generator-cli JAR, perl for the `make generate` Markdown
        # normalization, and the runtime libraries and a font for
        # the locked Playwright Chromium headless shell (full-tools lock).
        'postgresql-server', 'java-21-openjdk-headless', 'perl-interpreter',
        'glib2', 'nss', 'nss-util', 'nspr', 'dbus-libs', 'expat', 'systemd-libs', 'alsa-lib',
        'libX11', 'libxcb', 'libxkbcommon', 'libXcomposite', 'libXext', 'libXdamage',
        'libXfixes', 'libXrandr', 'mesa-libgbm', 'atk', 'at-spi2-atk', 'at-spi2-core',
        'fontconfig', 'google-noto-sans-vf-fonts']
HUMMINGBIRD = 'https://packages.redhat.com/api/pulp-content/public-hummingbird/{arch}/'
# Lower-priority supplemental repositories for the full variant only.
UBI = {'ubi10-baseos': 'https://cdn-ubi.redhat.com/content/public/ubi/dist/ubi10/10/{arch}/baseos/os/',
       'ubi10-appstream': 'https://cdn-ubi.redhat.com/content/public/ubi/dist/ubi10/10/{arch}/appstream/os/'}
NS = {'r': 'http://linux.duke.edu/metadata/repo', 'c': 'http://linux.duke.edu/metadata/common'}


def read(url):
    with urllib.request.urlopen(url, timeout=120) as response:
        return response.read()


def checksums(base, wanted):
    """Map each wanted RPM URL under base to its SHA-256 from verified repo metadata."""
    metadata = ET.fromstring(read(base + 'repodata/repomd.xml'))
    primary = metadata.find("r:data[@type='primary']", NS)
    checksum = primary.find('r:checksum', NS)
    raw = read(urllib.parse.urljoin(base, primary.find('r:location', NS).get('href')))
    if checksum.get('type') != 'sha256' or hashlib.sha256(raw).hexdigest() != checksum.text:
        raise ValueError('Repository metadata checksum mismatch: ' + base)
    found = {}
    for _, element in ET.iterparse(io.BytesIO(gzip.decompress(raw)), events=('end',)):
        if element.tag != '{http://linux.duke.edu/metadata/common}package':
            continue
        url = urllib.parse.urljoin(base, element.find('c:location', NS).get('href'))
        if url in wanted:
            checksum = element.find('c:checksum', NS)
            if checksum.get('type') != 'sha256':
                raise ValueError('Expected SHA-256 RPM checksum')
            found[url] = {'url': url, 'sha256': checksum.text}
        element.clear()
    return found


def main():
    variants = sys.argv[1:] or ['slim', 'full']
    if not set(variants) <= {'slim', 'full'}:
        raise ValueError('Expected slim and/or full')
    for arch, target in [('x86_64', 'amd64'), ('aarch64', 'arm64')]:
        hummingbird = HUMMINGBIRD.format(arch=arch)
        resolved = {}
        for variant in variants:
            args = ['podman', 'run', '--rm', '--user', '0']
            ca_args = []
            repo_args = []
            allowed = [hummingbird]
            if variant == 'full':
                for repo, url in UBI.items():
                    url = url.format(arch=arch)
                    allowed.append(url)
                    repo_args += [f'--repofrompath={repo},{url}', f'--setopt={repo}.priority=90']
            with tempfile.TemporaryDirectory() as directory:
                args += ['-v', f'{directory}:/out:Z']
                if ca := os.environ.get('SSL_CERT_FILE'):
                    bundle = Path(directory) / 'ca.pem'
                    bundle.write_bytes(Path(ca).read_bytes())
                    ca_args = ['--setopt=sslcacert=/out/ca.pem']
                dnf = [*args, '--entrypoint', '/usr/sbin/dnf', BUILDER, f'--forcearch={arch}',
                       *ca_args, *repo_args, '--setopt=install_weak_deps=False']
                packages = COMMON + (FULL if variant == 'full' else [])
                # Resolve the closure as ONE transaction into an empty root, so every
                # package version is mutually installable. Per-package resolution
                # (`download --resolve --alldeps`) can pick a newer library than a
                # requested package pins, producing a lock dnf refuses to install.
                # best=False lets the solver fall back to an older consistent version
                # when the newest build of a package has no matching dependents yet.
                subprocess.run([*dnf, '--installroot=/tmp/root', '--use-host-config',
                                '--releasever=20251124', '--setopt=best=False', '-q', 'install',
                                '-y', '--store=/out/transaction', *packages],
                               check=True, stdout=subprocess.DEVNULL)
                stored = json.loads((Path(directory) / 'transaction' / 'transaction.json').read_text())
                nevras = sorted(r['nevra'] for r in stored['rpms'] if r['action'] == 'Install')
                urls = subprocess.check_output([*dnf, '-q', 'download', '--url', *nevras],
                                               text=True).splitlines()
                if len(urls) != len(nevras):
                    raise ValueError('Expected one RPM URL per resolved package')
            if not urls or any(not u.startswith(tuple(allowed)) for u in urls):
                raise ValueError('Expected Red Hat RPM URLs from dnf')
            resolved[variant] = urls
        wanted = set(sum(resolved.values(), []))
        found = {}
        for base in [hummingbird, *(u.format(arch=arch) for u in UBI.values())]:
            if any(u.startswith(base) for u in wanted):
                found.update(checksums(base, wanted))
        if not wanted <= found.keys():
            raise ValueError('Metadata changed during resolution; retry regeneration')
        for variant, urls in resolved.items():
            path = ROOT / 'locks' / f'{variant}-{target}.json'
            path.write_text(json.dumps([found[u] for u in sorted(urls)], indent=2) + '\n')
            print(f'{path.name}: {len(urls)} pinned packages')


if __name__ == '__main__':
    main()
