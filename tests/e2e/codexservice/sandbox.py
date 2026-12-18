"""Ephemeral Codex fixture. Run via the smoke test in a dedicated sandbox."""
import base64
import hashlib
import http.client
import json
import os
import secrets
import signal
import socket
import subprocess
import sys
import tempfile
import time


def denial(port, wrong):
    headers = {
        "Connection": "Upgrade",
        "Upgrade": "websocket",
        "Sec-WebSocket-Key": base64.b64encode(secrets.token_bytes(16)).decode(),
        "Sec-WebSocket-Version": "13",
    }
    if wrong:
        headers["Authorization"] = "Bearer " + secrets.token_urlsafe(32)
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=2)
    try:
        conn.request("GET", "/", headers=headers)
        response = conn.getresponse()
        body = response.read(1025)
        if response.status != 401 or not 0 < len(body) <= 1024:
            raise RuntimeError("unexpected Codex denial")
        return hashlib.sha256(body).hexdigest()
    finally:
        conn.close()


def run():
    port = int(sys.argv[1])
    digest = sys.stdin.readline().strip()
    if len(digest) != 64 or len(bytes.fromhex(digest)) != 32:
        raise ValueError("expected a SHA-256 digest")
    with socket.socket() as check:
        check.bind(("127.0.0.1", port))
        port = check.getsockname()[1]

    managed = sys.argv[2:] == ["managed"]
    binary = "/sandbox/codex" if managed else "codex"
    with tempfile.TemporaryDirectory(dir="/sandbox" if managed else None) as home:
        app = subprocess.Popen(
            [
                binary, "app-server", "--listen", f"ws://127.0.0.1:{port}",
                "--ws-auth", "capability-token", "--ws-token-sha256", digest,
            ],
            cwd=home,
            env={"PATH": os.environ["PATH"], "HOME": home, "CODEX_HOME": home, "SQLITE_TMPDIR": home},
            stdin=subprocess.DEVNULL,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            start_new_session=True,
        )
        try:
            for _ in range(100):
                if app.poll() is not None:
                    raise RuntimeError("Codex did not start")
                try:
                    missing = denial(port, False)
                    break
                except ConnectionRefusedError:
                    time.sleep(0.1)
            else:
                raise TimeoutError("Codex did not listen")
            # Fingerprint actual loopback denials. Never expose the body,
            # headers, user config, or any credential to test output.
            print(json.dumps({"port": port, "missing": missing, "wrong": denial(port, True)}), flush=True)
            signal.alarm(45)
            sys.stdin.readline()
        finally:
            signal.alarm(0)
            if app.poll() is None:
                app.terminate()
                try:
                    app.wait(timeout=2)
                except subprocess.TimeoutExpired:
                    app.kill()
                    app.wait()


def stop(_sig, _frame):
    raise SystemExit(1)


for sig in (signal.SIGALRM, signal.SIGTERM, signal.SIGHUP):
    signal.signal(sig, stop)
run()
