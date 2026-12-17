#!/usr/bin/env python3
"""Application-path probes of the OpenShell upgrade qualification (CICD-UPQ-08,
-09, -10).

Usage:
  app_probe.py anonymous <url>
      One request with no credentials and no redirects. Prints
      "status=<code> location=<host and path of the Location header>
      signin=<yes|no> pending=<yes|no>" or "unreachable: <reason>".
      signin=yes means the redirect leads to sign-in: the OAuth2 Proxy's
      /oauth2/ path or another host (the identity provider), never back to the
      requested resource. pending=yes means a response without a redirect that
      says sign-in is being prepared (OSG-SVCX-11).
  app_probe.py client <url>
      Follows the sign-in redirects of <url> until they leave the service host.
      Prints "client=<client_id> idp=<host> redirect=<host and path of
      redirect_uri>" or "client=none ...".
  app_probe.py signin <url> <expected value>
      Signs in through the service's OAuth2 Proxy and the identity provider's
      login form with UPGRADE_TEST_USER and UPGRADE_TEST_PASSWORD from the
      environment, then fetches <url>. Prints
      "status=<code> marker=<found|absent> http=<version> body=<first bytes>",
      "unreachable: <reason>" when the listener cannot be reached, or
      "signin: <reason>" when sign-in could not be completed.
  app_probe.py session <url> <expected value> <cookie file>
      Signs in like "signin" and also prints "final=<same|other:host/path>",
      whether the browser landed on <url> itself, and one field set
      "cookie=<name> secure=<y|n> httponly=<y|n> path=<path>
      domain=<set|unset> samesite=<value>" per cookie the service host set.
      The session is saved to <cookie file> (Netscape format, mode 600) for
      "get", "ws", "sni" and curl. Cookie values are never printed.
  app_probe.py get <url> <expected value> [<cookie file>|-] [<header: value>...]
      One request with the saved session (or none with "-") and the extra
      headers, without following redirects. Prints "status=<code>
      marker=<found|absent> signin=<yes|no> body=<first bytes>"; the
      workload's /headers endpoint answers JSON in the body field. A header
      "Cookie+: <name>=<value>" adds that cookie next to the session cookies.
  app_probe.py replay <from url> <cookie file> <to url> <expected value> [<name>]
      Sends the session cookies saved for <from url>'s host to <to url>, also
      renamed to <name> (the other gateway's session cookie) when given. One
      request, no redirects. Prints "status=<code> marker=<found|absent>
      signin=<yes|no> cookies=<names sent>".
  app_probe.py ws <url> <cookie file>
      A WebSocket handshake to <url> (https) with the saved session, one text
      message and its echo. Prints "ws=echo status=101",
      "ws=<reason> status=<code>" or "unreachable: <reason>".
  app_probe.py sni <url> <host header> <cookie file>
      Connects with the SNI of <url> and sends <host header> as Host, with
      the session saved for <host header>. Prints "status=<code> body=<first
      bytes>", or "rejected: <reason>" when TLS or the connection refuses.

Set UPGRADE_TEST_INSECURE_TLS=true to accept self-signed endpoints. Nothing
this prints contains a cookie value, token or password: run.sh redacts it
again. The workload's /headers endpoint reports credential headers by name
only.
"""
import base64
import html.parser
import http.client
import http.cookiejar
import os
import re
import socket
import ssl
import sys
import urllib.error
import urllib.parse
import urllib.request

TIMEOUT = 20


def context():
    ctx = ssl.create_default_context()
    if os.environ.get("UPGRADE_TEST_INSECURE_TLS") == "true":
        ctx.check_hostname = False
        ctx.verify_mode = ssl.CERT_NONE
    return ctx


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


class LoginForm(html.parser.HTMLParser):
    """The first form with a password field, with its action and fields."""

    def __init__(self):
        super().__init__()
        self.forms = []
        self._current = None

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if tag == "form":
            self._current = {"action": a.get("action") or "", "fields": {}, "password": False}
        elif tag == "input" and self._current is not None:
            if (a.get("type") or "").lower() == "password":
                self._current["password"] = True
            if a.get("name"):
                self._current["fields"][a["name"]] = a.get("value") or ""

    def handle_endtag(self, tag):
        if tag == "form" and self._current is not None:
            self.forms.append(self._current)
            self._current = None


class CookieRecorder(urllib.request.HTTPCookieProcessor):
    """Stores cookies like its parent and keeps the attributes, never the
    values, of every Set-Cookie header the service host sent."""

    def __init__(self, jar, host):
        super().__init__(jar)
        self.host = host
        self.seen = {}

    def http_response(self, request, response):
        if urllib.parse.urlsplit(request.full_url).hostname == self.host:
            for header in response.headers.get_all("Set-Cookie") or []:
                parts = [p.strip() for p in header.split(";")]
                name = parts[0].split("=", 1)[0]
                attrs = {}
                for part in parts[1:]:
                    key, _, value = part.partition("=")
                    attrs[key.strip().lower()] = value.strip()
                self.seen[name] = attrs
        return super().http_response(request, response)

    https_response = http_response


def cookie_fields(seen):
    out = []
    for name in sorted(seen):
        a = seen[name]
        out.append(f"cookie={name} secure={'y' if 'secure' in a else 'n'} "
                   f"httponly={'y' if 'httponly' in a else 'n'} path={a.get('path') or '-'} "
                   f"domain={'set' if a.get('domain') else 'unset'} samesite={a.get('samesite') or '-'}")
    return " ".join(out) or "cookie=none"


def to_signin(url, location):
    if not location:
        return False
    target = urllib.parse.urlsplit(urllib.parse.urljoin(url, location))
    return target.hostname != urllib.parse.urlsplit(url).hostname or target.path.startswith("/oauth2/")


def anonymous(url):
    opener = urllib.request.build_opener(urllib.request.HTTPSHandler(context=context()), NoRedirect)
    try:
        resp = opener.open(urllib.request.Request(url, method="GET"), timeout=TIMEOUT)
        code, location, body = resp.status, resp.headers.get("Location", ""), resp.read(8192)
    except urllib.error.HTTPError as e:
        code, location, body = e.code, e.headers.get("Location", ""), e.read(8192)
    except (urllib.error.URLError, OSError) as e:
        print(f"unreachable: {getattr(e, 'reason', e)}")
        return 0
    target = urllib.parse.urlsplit(urllib.parse.urljoin(url, location)) if location else None
    where = f"{target.hostname}{target.path}" if target is not None else "-"
    # OSG-SVCX-11: before sign-in is ready the host answers a pending response
    # that says sign-in is being prepared, never the workload.
    pending = "yes" if not location and "prepar" in body.decode("utf-8", "replace").lower() else "no"
    print(f"status={code} location={where} signin={'yes' if to_signin(url, location) else 'no'} pending={pending}")
    return 0


def client(url):
    """Follows the sign-in redirects of <url> until they leave the service
    host, and names the identity-provider client the OAuth2 Proxy uses."""
    opener = urllib.request.build_opener(urllib.request.HTTPSHandler(context=context()), NoRedirect)
    host = urllib.parse.urlsplit(url).hostname
    current = url
    for _ in range(5):
        try:
            resp = opener.open(urllib.request.Request(current, method="GET"), timeout=TIMEOUT)
            code, location = resp.status, resp.headers.get("Location", "")
        except urllib.error.HTTPError as e:
            code, location = e.code, e.headers.get("Location", "")
        except (urllib.error.URLError, OSError) as e:
            print(f"unreachable: {getattr(e, 'reason', e)}")
            return 0
        if not location:
            print(f"client=none status={code} at={urllib.parse.urlsplit(current).path}")
            return 0
        current = urllib.parse.urljoin(current, location)
        target = urllib.parse.urlsplit(current)
        if target.hostname != host:
            query = urllib.parse.parse_qs(target.query)
            redirect = urllib.parse.urlsplit((query.get("redirect_uri") or [""])[0])
            print(f"client={(query.get('client_id') or ['none'])[0]} idp={target.hostname} "
                  f"redirect={redirect.hostname or '-'}{redirect.path}")
            return 0
    print("client=none too many redirects on the service host")
    return 0


def signin(url, expected, cookie_file=None):
    user, password = os.environ.get("UPGRADE_TEST_USER", ""), os.environ.get("UPGRADE_TEST_PASSWORD", "")
    if not user or not password:
        print("signin: UPGRADE_TEST_USER and UPGRADE_TEST_PASSWORD are needed to sign in through the login form")
        return 0
    jar = http.cookiejar.MozillaCookieJar(cookie_file) if cookie_file else http.cookiejar.CookieJar()
    recorder = CookieRecorder(jar, urllib.parse.urlsplit(url).hostname)
    opener = urllib.request.build_opener(urllib.request.HTTPSHandler(context=context()), recorder)
    try:
        resp = opener.open(url, timeout=TIMEOUT)
    except urllib.error.HTTPError as e:
        print(f"status={e.code} marker=absent http=- body=-")
        return 0
    except (urllib.error.URLError, OSError) as e:
        print(f"unreachable: {getattr(e, 'reason', e)}")
        return 0
    body = resp.read(65536).decode("utf-8", "replace")
    form = next((f for f in _forms(body) if f["password"]), None)
    if form is not None:
        fields = dict(form["fields"])
        fields.update({"username": user, "password": password})
        action = urllib.parse.urljoin(resp.geturl(), form["action"])
        try:
            resp = opener.open(urllib.request.Request(action, data=urllib.parse.urlencode(fields).encode(),
                                                      method="POST"), timeout=TIMEOUT)
        except urllib.error.HTTPError as e:
            if urllib.parse.urlsplit(e.geturl() or "").hostname == urllib.parse.urlsplit(url).hostname:
                # Sign-in completed and the service host itself refused.
                print(f"status={e.code} marker=absent http=- body=-")
            else:
                print(f"signin: the login form answered {e.code}")
            return 0
        except (urllib.error.URLError, OSError) as e:
            print(f"signin: cannot submit the login form: {getattr(e, 'reason', e)}")
            return 0
        if urllib.parse.urlsplit(resp.geturl()).hostname != urllib.parse.urlsplit(url).hostname:
            print(f"signin: sign-in ended on {urllib.parse.urlsplit(resp.geturl()).hostname}, not the service host")
            return 0
        body = resp.read(65536).decode("utf-8", "replace")
    elif urllib.parse.urlsplit(resp.geturl()).hostname != urllib.parse.urlsplit(url).hostname:
        print(f"signin: no login form at {urllib.parse.urlsplit(resp.geturl()).hostname}")
        return 0
    version = {10: "HTTP/1.0", 11: "HTTP/1.1"}.get(getattr(resp, "version", 0), "-")
    found = "found" if expected in body else "absent"
    snippet = " ".join(body[:80].split())
    line = f"status={resp.status} marker={found} http={version} body={snippet or '-'}"
    if cookie_file:
        final = urllib.parse.urlsplit(resp.geturl())
        asked = urllib.parse.urlsplit(url)
        same = (final.hostname, final.path, final.query) == (asked.hostname, asked.path, asked.query)
        line += f" final={'same' if same else 'other:' + str(final.hostname) + final.path} {cookie_fields(recorder.seen)}"
        old = os.umask(0o077)
        try:
            jar.save(ignore_discard=True, ignore_expires=True)
        finally:
            os.umask(old)
        os.chmod(cookie_file, 0o600)
    print(line)
    return 0


def _forms(body):
    p = LoginForm()
    p.feed(body)
    return p.forms


def load_jar(cookie_file):
    jar = http.cookiejar.MozillaCookieJar()
    if cookie_file and cookie_file != "-":
        jar.load(cookie_file, ignore_discard=True, ignore_expires=True)
    return jar


def cookie_header(jar, url):
    req = urllib.request.Request(url)
    jar.add_cookie_header(req)
    return req.get_header("Cookie")


def get(url, expected, cookie_file="-", headers=()):
    try:
        jar = load_jar(cookie_file)
    except OSError as e:
        print(f"signin: no saved session: {e}")
        return 0
    opener = urllib.request.build_opener(urllib.request.HTTPSHandler(context=context()), NoRedirect)
    req = urllib.request.Request(url, method="GET")
    # The session cookies are sent by hand, so "Cookie+: <name>=<value>" can
    # add a cookie next to them (a spoofed platform cookie, CICD-UPQ-10).
    cookies = [c for c in [cookie_header(jar, url)] if c]
    for h in headers:
        name, _, value = h.partition(":")
        if name.strip().lower() == "cookie+":
            cookies.append(value.strip())
        else:
            req.add_header(name.strip(), value.strip())
    if cookies:
        req.add_header("Cookie", "; ".join(cookies))
    try:
        resp = opener.open(req, timeout=TIMEOUT)
        code, location, body = resp.status, resp.headers.get("Location", ""), resp.read(65536)
    except urllib.error.HTTPError as e:
        code, location, body = e.code, e.headers.get("Location", ""), e.read(65536)
    except (urllib.error.URLError, OSError) as e:
        print(f"unreachable: {getattr(e, 'reason', e)}")
        return 0
    text = body.decode("utf-8", "replace")
    found = "found" if expected and expected in text else "absent"
    print(f"status={code} marker={found} signin={'yes' if to_signin(url, location) else 'no'} "
          f"body={' '.join(text[:4000].split()) or '-'}")
    return 0


def _recv_until(sock, done, limit=65536):
    data = b""
    while not done(data) and len(data) < limit:
        chunk = sock.recv(4096)
        if not chunk:
            break
        data += chunk
    return data


def ws(url, cookie_file):
    u = urllib.parse.urlsplit(url)
    try:
        cookie = cookie_header(load_jar(cookie_file), urllib.parse.urlunsplit(("https", u.netloc, u.path, u.query, "")))
    except OSError as e:
        print(f"ws=no saved session status=- ({e})")
        return 0
    key = base64.b64encode(os.urandom(16)).decode()
    payload = ("echo-" + base64.b16encode(os.urandom(6)).decode().lower()).encode()
    lines = [f"GET {u.path or '/'} HTTP/1.1", f"Host: {u.hostname}", "Upgrade: websocket", "Connection: Upgrade",
             f"Sec-WebSocket-Key: {key}", "Sec-WebSocket-Version: 13"]
    if cookie:
        lines.append(f"Cookie: {cookie}")
    try:
        raw = socket.create_connection((u.hostname, u.port or 443), timeout=TIMEOUT)
        s = context().wrap_socket(raw, server_hostname=u.hostname)
        s.sendall(("\r\n".join(lines) + "\r\n\r\n").encode())
        head = _recv_until(s, lambda d: b"\r\n\r\n" in d)
        parts = head.split(b" ", 2)
        status = parts[1].decode("ascii", "replace") if len(parts) > 2 else "-"
        if status != "101":
            print(f"ws=no upgrade status={status}")
            s.close()
            return 0
        rest = head.split(b"\r\n\r\n", 1)[1]
        mask = os.urandom(4)
        s.sendall(bytes([0x81, 0x80 | len(payload)]) + mask + bytes(b ^ mask[i % 4] for i, b in enumerate(payload)))
        rest += _recv_until(s, lambda d: len(rest) + len(d) >= 2 + len(payload))
        s.close()
    except (OSError, ssl.SSLError) as e:
        print(f"unreachable: {e}")
        return 0
    echoed = len(rest) >= 2 and rest[0] & 0x0F == 1 and rest[2:2 + (rest[1] & 0x7F)] == payload
    print(f"ws={'echo' if echoed else 'no echo'} status=101")
    return 0


def sni(url, host_header, cookie_file):
    u = urllib.parse.urlsplit(url)
    try:
        cookie = cookie_header(load_jar(cookie_file), "https://" + host_header + "/")
    except OSError as e:
        print(f"unobserved: no saved session: {e}")
        return 0
    try:
        conn = http.client.HTTPSConnection(u.hostname, u.port or 443, timeout=TIMEOUT, context=context())
        conn.putrequest("GET", u.path or "/", skip_host=True)
        conn.putheader("Host", host_header)
        if cookie:
            conn.putheader("Cookie", cookie)
        conn.endheaders()
        resp = conn.getresponse()
        body = resp.read(4096).decode("utf-8", "replace")
        conn.close()
    except ssl.SSLError as e:
        print(f"rejected: tls: {e}")
        return 0
    except http.client.HTTPException as e:
        # The TLS session was up and the gateway closed it without answering.
        print(f"rejected: closed: {type(e).__name__}")
        return 0
    except OSError as e:
        print(f"unreachable: {e}")
        return 0
    print(f"status={resp.status} body={' '.join(body[:200].split()) or '-'}")
    return 0


def replay(from_url, cookie_file, to_url, expected, rename=""):
    """Sends the session cookies saved for <from_url> to <to_url>, as they are
    and, with <rename>, also under the other gateway's cookie name. One request,
    no redirects."""
    try:
        jar = load_jar(cookie_file)
    except OSError as e:
        print(f"signin: no saved session: {e}")
        return 0
    host = urllib.parse.urlsplit(from_url).hostname
    pairs = [(c.name, c.value) for c in jar if c.domain.lstrip(".") == host]
    if not pairs:
        print(f"signin: no cookie saved for {host}")
        return 0
    sent = list(pairs)
    if rename:
        for name, value in pairs:
            m = re.match(r"^(__Host-hs-[a-z0-9-]+?)((?:_\d+)?)$", name)
            if m:
                sent.append((rename + m.group(2), value))
    req = urllib.request.Request(to_url, method="GET")
    req.add_header("Cookie", "; ".join(f"{n}={v}" for n, v in sent))
    opener = urllib.request.build_opener(urllib.request.HTTPSHandler(context=context()), NoRedirect)
    try:
        resp = opener.open(req, timeout=TIMEOUT)
        code, location, body = resp.status, resp.headers.get("Location", ""), resp.read(65536)
    except urllib.error.HTTPError as e:
        code, location, body = e.code, e.headers.get("Location", ""), e.read(65536)
    except (urllib.error.URLError, OSError) as e:
        print(f"unreachable: {getattr(e, 'reason', e)}")
        return 0
    found = "found" if expected and expected in body.decode("utf-8", "replace") else "absent"
    print(f"status={code} marker={found} signin={'yes' if to_signin(to_url, location) else 'no'} "
          f"cookies={','.join(sorted({n for n, _ in sent}))}")
    return 0


def main(argv):
    if len(argv) == 3 and argv[1] == "anonymous":
        return anonymous(argv[2])
    if len(argv) == 3 and argv[1] == "client":
        return client(argv[2])
    if len(argv) in (6, 7) and argv[1] == "replay":
        return replay(*argv[2:])
    if len(argv) == 4 and argv[1] == "signin":
        return signin(argv[2], argv[3])
    if len(argv) == 5 and argv[1] == "session":
        return signin(argv[2], argv[3], argv[4])
    if len(argv) >= 4 and argv[1] == "get":
        return get(argv[2], argv[3], argv[4] if len(argv) > 4 else "-", argv[5:])
    if len(argv) == 4 and argv[1] == "ws":
        return ws(argv[2], argv[3])
    if len(argv) == 5 and argv[1] == "sni":
        return sni(argv[2], argv[3], argv[4])
    print(__doc__, file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv))
