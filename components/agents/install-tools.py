#!/usr/bin/env python3
"""Download only reviewed, SHA-256 locked inputs; never run vendor installers."""
import concurrent.futures
import hashlib
import json
import os
from pathlib import Path
import shutil
import stat
import sys
import tarfile
import tempfile
import time
import urllib.error
import urllib.request
import zipfile


def download(item, directory):
    target = directory / item['url'].rsplit('/', 1)[-1]
    for attempt in range(3):
        digest = hashlib.sha256()
        try:
            with urllib.request.urlopen(item['url'], timeout=60) as response, target.open('wb') as output:
                while chunk := response.read(1024 * 1024):
                    output.write(chunk)
                    digest.update(chunk)
            break
        except (urllib.error.URLError, TimeoutError, ConnectionError) as error:
            if isinstance(error, urllib.error.HTTPError) and error.code != 429 and error.code < 500:
                raise
            if attempt == 2:
                raise RuntimeError('Download failed: ' + item['url']) from error
            print(f'Retrying {target.name}: {error}', flush=True)
            time.sleep(2 ** attempt)
    if digest.hexdigest() != item['sha256']:
        target.unlink()
        raise ValueError('SHA-256 mismatch: ' + item['url'])
    print('Verified ' + target.name, flush=True)
    return target


def extract_zip(archive, target):
    """Extract regular files and directories only; reject links and escaping paths."""
    root = target.resolve()
    with zipfile.ZipFile(archive) as bundle:
        for member in bundle.infolist():
            mode = member.external_attr >> 16
            path = (root / member.filename).resolve()
            if not path.is_relative_to(root) or stat.S_ISLNK(mode):
                raise ValueError('Unsafe archive member: ' + member.filename)
            if member.is_dir():
                path.mkdir(parents=True, exist_ok=True)
                continue
            path.parent.mkdir(parents=True, exist_ok=True)
            with bundle.open(member) as source, path.open('wb') as output:
                shutil.copyfileobj(source, output, 1024 * 1024)
            # Keep only the executable bit from the archive; never setuid/setgid.
            os.chmod(path, 0o755 if mode & 0o111 else 0o644)


def main():
    mode, lock, destination = sys.argv[1:]
    items = json.loads(Path(lock).read_text())
    destination = Path(destination)
    destination.mkdir(parents=True, exist_ok=True)
    if mode == 'rpms':
        with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
            list(pool.map(lambda item: download(item, destination), items))
        return
    if mode != 'tools':
        raise ValueError('Expected rpms or tools mode')
    for item in items:
        with tempfile.TemporaryDirectory() as temporary:
            archive = download(item, Path(temporary))
            output = destination / item['name']
            if item.get('directory'):
                if archive.suffix == '.zip':
                    extract_zip(archive, destination / item['directory'])
                    continue
                with tarfile.open(archive) as tar:
                    tar.extractall(destination / item['directory'], filter='data')
                continue
            if item.get('member'):
                with tarfile.open(archive) as tar:
                    member = tar.getmember(item['member'])
                    if not member.isfile():
                        raise ValueError('Expected regular executable: ' + member.name)
                    with tar.extractfile(member) as source, output.open('wb') as target:
                        while chunk := source.read(1024 * 1024):
                            target.write(chunk)
            else:
                archive.replace(output)
            os.chmod(output, 0o644 if item.get('data') else 0o755)


if __name__ == '__main__':
    main()
