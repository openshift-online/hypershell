"""Disposable HTTP and WebSocket workload. Never echo or log header values."""
import base64
import hashlib
import http.server
import json
import secrets
import struct
import sys
import threading
import time


process = secrets.token_hex(12)
counter = 0
lock = threading.Lock()
expected, marker, domain, namespace = sys.argv[1:5]


class Probe(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *_args):
        pass

    def report(self):
        global counter
        h = self.headers
        auth = h.get_all("Authorization", [])
        cookie = "; ".join(h.get_all("Cookie", []))
        with lock:
            if h.get("X-Matrix-Probe") == marker:
                counter += 1
            seq = counter
        state = "none"
        if auth:
            state = "exact" if len(auth) == 1 and hashlib.sha256(
                auth[0].encode("latin-1")
            ).hexdigest() == expected else "other"
        forbidden = any(
            name.lower().startswith("x-auth-request-")
            or name.lower() in (
                "x-hypershell-spoof", "proxy-authorization", "x-forwarded-user",
                "x-forwarded-email", "x-forwarded-access-token", "x-forwarded-groups",
                "x-forwarded-preferred-username",
            )
            or (name.lower().startswith("x-hypershell-") and value == "forged")
            for name, value in h.items()
        )
        return json.dumps({
            "process": process, "seq": seq, "port": self.server.server_port,
            "authorization": state,
            "identity": bool(h.get("X-HyperShell-User-ID")),
            "profile": any(h.get(k) for k in ("X-HyperShell-Name", "X-HyperShell-Email")),
            "spoof": forbidden,
            "cookies": "none" if not cookie else (
                "app" if cookie == "app_session=trial" else "unexpected"
            ),
        }).encode()

    def do_GET(self):
        data = self.report()
        ws = self.headers.get("Upgrade", "").lower() == "websocket"
        self.send_response(101 if ws else 200)
        self.send_header("Cache-Control", "no-store")
        if self.path == "/check":
            for value in (
                "safe_a=one; Path=/; Secure; HttpOnly",
                f"__Host-hs-{namespace}=forged; Path=/; Secure",
                "hypershell_session=forged; Path=/",
                "_oauth2_proxy=forged; Path=/",
                f"domain=forged; Domain={domain}; Path=/",
                "safe_b=two; Path=/; Secure",
            ):
                self.send_header("Set-Cookie", value)
        if not ws:
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
            return
        # RFC 6455 mandates SHA-1 here for the protocol challenge.
        raw = self.headers["Sec-WebSocket-Key"] + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
        challenge = hashlib.sha1(raw.encode(), usedforsecurity=False).digest()
        self.send_header("Connection", "Upgrade")
        self.send_header("Upgrade", "websocket")
        self.send_header("Sec-WebSocket-Accept", base64.b64encode(challenge).decode())
        self.end_headers()
        self.close_connection = True
        self.connection.settimeout(90)
        # A bounded echo loop for short masked "probe" frames only.
        for _ in range(12):
            if self.rfile.read(2) != b"\x81\x85":
                return
            mask, chunk = self.rfile.read(4), self.rfile.read(5)
            if len(mask) != 4 or bytes(b ^ mask[i % 4] for i, b in enumerate(chunk)) != b"probe":
                return
            self.wfile.write(b"\x81\x7e" + struct.pack("!H", len(data)) + data)


class Server(http.server.ThreadingHTTPServer):
    def handle_error(self, *_args):
        # Disconnections are expected during revocation.
        pass


servers = [Server(("127.0.0.1", int(port)), Probe) for port in sys.argv[5:]]
for server in servers:
    threading.Thread(target=server.serve_forever, daemon=True).start()
# Bound even an interrupted test's workload lifetime.
time.sleep(1200)
