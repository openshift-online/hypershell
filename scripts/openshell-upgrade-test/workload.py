#!/usr/bin/env python3
"""Workload of the sandbox service fixtures (CICD-UPQ-08, -09, -10).

Runs inside a fixture sandbox: `python3 workload.py <port> <directory>`.
Standard library only, so it runs on any sandbox image with Python 3.

  GET /marker.txt   the run-unique value the run wrote into <directory>
  GET /headers      JSON: the run-unique value, the HTTP version that reached
                    the workload, and the request headers it received. The
                    values of X-HyperShell-* headers are reported, because the
                    checks compare them with the verified identity. Credential
                    headers are reported by name only, and a Cookie header by
                    its cookie names, so no secret leaves the sandbox.
  GET /ws           a WebSocket upgrade: the workload echoes the first message
                    it receives, then closes. It sends no Sec-WebSocket-Accept
                    value: RFC 6455 derives it with SHA-1, which SEC-STD-05
                    forbids, and the probe (app_probe.py ws) checks the upgrade
                    and the echo through the proxy path, not the client-side
                    accept value. Envoy forwards the 101 response unchanged.
"""
import http.server
import json
import os
import struct
import sys

# The largest WebSocket payload the echo endpoint reads.
MAX_WS_FRAME = 4096

NAME_ONLY = {"authorization", "proxy-authorization", "x-forwarded-access-token", "x-auth-request-access-token",
             "x-forwarded-id-token", "x-auth-request-id-token", "x-id-token", "x-access-token"}


class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        return

    def _send(self, code, body, ctype="text/plain"):
        data = body.encode()
        self.send_response(code)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def _marker(self):
        try:
            with open(os.path.join(ROOT, "marker.txt"), encoding="utf-8") as f:
                return f.read().strip()
        except OSError:
            return ""

    def do_GET(self):
        path = self.path.split("?", 1)[0]
        if path == "/ws" and self.headers.get("Upgrade", "").lower() == "websocket":
            return self._websocket()
        if path == "/marker.txt":
            return self._send(200, self._marker() + "\n")
        if path == "/headers":
            seen = {}
            for name, value in self.headers.items():
                low = name.lower()
                if low in NAME_ONLY:
                    value = "present"
                elif low == "cookie":
                    value = "names:" + ",".join(sorted({c.split("=", 1)[0].strip() for c in value.split(";") if c.strip()}))
                seen.setdefault(low, []).append(value)
            body = {"marker": self._marker(), "protocol": self.request_version, "headers": seen}
            return self._send(200, json.dumps(body, sort_keys=True), "application/json")
        return self._send(404, "not found\n")

    def _websocket(self):
        self.send_response(101, "Switching Protocols")
        self.send_header("Upgrade", "websocket")
        self.send_header("Connection", "Upgrade")
        self.end_headers()
        self.wfile.flush()
        head = self.rfile.read(2)
        if len(head) < 2:
            return
        length = head[1] & 0x7F
        if length == 126:
            length = struct.unpack(">H", self.rfile.read(2))[0]
        elif length == 127:
            length = struct.unpack(">Q", self.rfile.read(8))[0]
        if length > MAX_WS_FRAME:
            # 1009: message too big. The probe sends a few bytes only.
            self.wfile.write(bytes([0x88, 2]) + struct.pack(">H", 1009))
            self.wfile.flush()
            self.close_connection = True
            return
        mask = self.rfile.read(4) if head[1] & 0x80 else b"\0\0\0\0"
        payload = bytes(b ^ mask[i % 4] for i, b in enumerate(self.rfile.read(length)))
        frame = bytes([0x81]) + (bytes([len(payload)]) if len(payload) < 126 else bytes([126]) + struct.pack(">H", len(payload)))
        self.wfile.write(frame + payload + bytes([0x88, 0]))
        self.wfile.flush()
        self.close_connection = True


if __name__ == "__main__":
    ROOT = sys.argv[2] if len(sys.argv) > 2 else "/tmp/www"
    http.server.ThreadingHTTPServer(("0.0.0.0", int(sys.argv[1])), Handler).serve_forever()
